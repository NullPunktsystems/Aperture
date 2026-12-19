package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/aero/geombridge"
	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Aperture/pkg/mcp/livebackend"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/storage"
	"github.com/NullPunktsystems/Gongjang-core/pkg/license"
)

const (
	// CIServiceTokenPrefix is the Contract C compact service token prefix.
	CIServiceTokenPrefix = "npsvc"
	// CISweepReportSchema is the deterministic JSON schema for aperture-cli ci-sweep.
	CISweepReportSchema = "nullpunkt.ci_sweep.v1"
	// ciIssuedAtSkewTolerance allows minor CI runner clock drift behind issued_at.
	ciIssuedAtSkewTolerance = 5 * time.Minute
)

// CIServiceTokenPayload holds the Contract C signed claims inside npsvc.<payload>.<sig>.
type CIServiceTokenPayload struct {
	TokenID       string   `json:"token_id"`
	OrgID         string   `json:"org_id"`
	Scopes        []string `json:"scopes"`
	PinnedVersion string   `json:"pinned_version,omitempty"`
	IssuedAt      string   `json:"issued_at"`
	ExpiresAt     string   `json:"expires_at"`
	KID           string   `json:"kid,omitempty"`
}

// CISweepPoint records deterministic aerodynamic metrics for a single (Mach, Alpha) condition.
type CISweepPoint struct {
	Mach      float64 `json:"mach"`
	AlphaDeg  float64 `json:"alpha_deg"`
	CL        float64 `json:"cl"`
	CD        float64 `json:"cd"`
	CD0       float64 `json:"cd0"`
	CDi       float64 `json:"cdi"`
	Cm        float64 `json:"cm"`
	LD        float64 `json:"ld"`
	OswaldE   float64 `json:"oswald_e"`
	Converged bool    `json:"converged"`
}

// CISweepReport is the canonical JSON report emitted by aperture-cli ci-sweep.
type CISweepReport struct {
	Schema         string         `json:"schema"`
	CLIVersion     string         `json:"cli_version"`
	Target         string         `json:"target"`
	RevisionID     string         `json:"revision_id,omitempty"`
	AuthMode       string         `json:"auth_mode"`
	Watertight     bool           `json:"watertight"`
	ShellCount     int            `json:"shell_count"`
	MaxLD          float64        `json:"max_ld"`
	MinLDThreshold float64        `json:"min_ld_threshold,omitempty"`
	GatesPassed    bool           `json:"gates_passed"`
	GateFailures   []string       `json:"gate_failures,omitempty"`
	Points         []CISweepPoint `json:"points"`
}

// MintCIServiceToken creates a signed Contract C npsvc.<payload_rawurl_b64>.<sig_rawurl_b64> token.
func MintCIServiceToken(priv ed25519.PrivateKey, p CIServiceTokenPayload) (string, error) {
	if len(priv) != ed25519.PrivateKeySize {
		return "", fmt.Errorf("invalid ed25519 private key length %d", len(priv))
	}
	if strings.TrimSpace(p.TokenID) == "" || strings.TrimSpace(p.OrgID) == "" {
		return "", errors.New("ci service token requires token_id and org_id")
	}
	if _, err := time.Parse(time.RFC3339, p.IssuedAt); err != nil {
		return "", fmt.Errorf("invalid issued_at RFC3339: %w", err)
	}
	if _, err := time.Parse(time.RFC3339, p.ExpiresAt); err != nil {
		return "", fmt.Errorf("invalid expires_at RFC3339: %w", err)
	}
	rawJSON, err := json.Marshal(p)
	if err != nil {
		return "", err
	}
	payloadB64 := base64.RawURLEncoding.EncodeToString(rawJSON)
	signingInput := CIServiceTokenPrefix + "." + payloadB64
	sig := ed25519.Sign(priv, []byte(signingInput))
	sigB64 := base64.RawURLEncoding.EncodeToString(sig)
	return signingInput + "." + sigB64, nil
}

// ParseCIServiceToken decodes a compact npsvc.<payload_rawurl_b64>.<sig_rawurl_b64> token
// without checking key trust or wall-clock expiry.
func ParseCIServiceToken(raw string) (CIServiceTokenPayload, []byte, []byte, error) {
	trimmed := strings.TrimSpace(raw)
	parts := strings.Split(trimmed, ".")
	if len(parts) != 3 || parts[0] != CIServiceTokenPrefix || parts[1] == "" || parts[2] == "" {
		return CIServiceTokenPayload{}, nil, nil, errors.New("malformed npsvc service token format")
	}
	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return CIServiceTokenPayload{}, nil, nil, fmt.Errorf("decode npsvc payload: %w", err)
	}
	sigBytes, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || len(sigBytes) != ed25519.SignatureSize {
		return CIServiceTokenPayload{}, nil, nil, errors.New("invalid npsvc ed25519 signature encoding")
	}
	var p CIServiceTokenPayload
	if err := json.Unmarshal(payloadBytes, &p); err != nil {
		return CIServiceTokenPayload{}, nil, nil, fmt.Errorf("unmarshal npsvc payload: %w", err)
	}
	if strings.TrimSpace(p.TokenID) == "" || strings.TrimSpace(p.OrgID) == "" {
		return CIServiceTokenPayload{}, nil, nil, errors.New("npsvc payload missing token_id or org_id")
	}
	signingInput := []byte(CIServiceTokenPrefix + "." + parts[1])
	return p, signingInput, sigBytes, nil
}

func validateCIServiceTokenClaims(p CIServiceTokenPayload, requiredScope string, now time.Time) error {
	issuedAt, err := time.Parse(time.RFC3339, p.IssuedAt)
	if err != nil {
		return fmt.Errorf("invalid issued_at timestamp: %w", err)
	}
	expiresAt, err := time.Parse(time.RFC3339, p.ExpiresAt)
	if err != nil {
		return fmt.Errorf("invalid expires_at timestamp: %w", err)
	}
	if !expiresAt.After(issuedAt) && !expiresAt.Equal(issuedAt) {
		return errors.New("expires_at precedes issued_at")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if now.Add(ciIssuedAtSkewTolerance).Before(issuedAt) {
		return fmt.Errorf("service token not yet valid (issued_at %s)", issuedAt.UTC().Format(time.RFC3339))
	}
	if !now.Before(expiresAt) {
		return fmt.Errorf("service token expired at %s", expiresAt.UTC().Format(time.RFC3339))
	}
	if pin := strings.TrimSpace(p.PinnedVersion); pin != "" {
		if cliVersion != pin && !strings.HasPrefix(cliVersion, pin) {
			return fmt.Errorf("service token pinned_version %q does not match cli version %q", pin, cliVersion)
		}
	}
	if req := strings.TrimSpace(requiredScope); req != "" {
		matched := false
		for _, sc := range p.Scopes {
			if strings.TrimSpace(sc) == req {
				matched = true
				break
			}
		}
		if !matched {
			return fmt.Errorf("service token lacks required scope %q", req)
		}
	}
	return nil
}

// ValidateCIServiceToken parses, validates claims/scope/expiry/LTS pin, and verifies
// the Ed25519 signature against trustedPubs. When trustedPubs is empty, signature
// verification fails closed.
func ValidateCIServiceToken(raw, requiredScope string, trustedPubs []ed25519.PublicKey, now time.Time) (CIServiceTokenPayload, error) {
	p, signingInput, sig, err := ParseCIServiceToken(raw)
	if err != nil {
		return CIServiceTokenPayload{}, err
	}
	if len(trustedPubs) == 0 {
		return CIServiceTokenPayload{}, errors.New("no trusted CI verification keys configured")
	}
	sigOK := false
	for _, pub := range trustedPubs {
		if len(pub) == ed25519.PublicKeySize && ed25519.Verify(pub, signingInput, sig) {
			sigOK = true
			break
		}
	}
	if !sigOK {
		return CIServiceTokenPayload{}, errors.New("npsvc ed25519 signature verification failed")
	}
	if err := validateCIServiceTokenClaims(p, requiredScope, now); err != nil {
		return CIServiceTokenPayload{}, err
	}
	return p, nil
}

func validateCIServiceTokenForServerForward(raw, requiredScope string, trustedPubs []ed25519.PublicKey, requireLocalSig bool, now time.Time) (CIServiceTokenPayload, error) {
	if requireLocalSig {
		return ValidateCIServiceToken(raw, requiredScope, trustedPubs, now)
	}
	p, signingInput, sig, err := ParseCIServiceToken(raw)
	if err != nil {
		return CIServiceTokenPayload{}, err
	}
	// If the key happens to be in the local keyring, verify it locally too;
	// otherwise validate claims locally and let the remote Collab Server verify signature.
	for _, pub := range trustedPubs {
		if len(pub) == ed25519.PublicKeySize && ed25519.Verify(pub, signingInput, sig) {
			break
		}
	}
	if err := validateCIServiceTokenClaims(p, requiredScope, now); err != nil {
		return CIServiceTokenPayload{}, err
	}
	return p, nil
}

func trustedPubsFromVerifyOptions(opts *license.VerifyOptions) []ed25519.PublicKey {
	var kr license.Keyring
	if opts != nil && opts.Keyring != nil {
		kr = opts.Keyring
	} else {
		kr = license.DefaultKeyring()
	}
	keys := make([]string, 0, len(kr))
	for k := range kr {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]ed25519.PublicKey, 0, len(keys))
	for _, k := range keys {
		entry := kr[k]
		if len(entry.PubKey) == ed25519.PublicKeySize {
			cp := make(ed25519.PublicKey, ed25519.PublicKeySize)
			copy(cp, entry.PubKey)
			out = append(out, cp)
		}
	}
	return out
}

func nowFuncFromVerifyOptions(opts *license.VerifyOptions) func() time.Time {
	if opts != nil && !opts.Now.IsZero() {
		fixed := opts.Now.UTC()
		return func() time.Time { return fixed }
	}
	return func() time.Time { return time.Now().UTC() }
}

func resolveServiceToken(flagVal string) string {
	if v := strings.TrimSpace(flagVal); v != "" {
		return v
	}
	if v := strings.TrimSpace(os.Getenv("NULLPUNKT_CI_TOKEN")); v != "" {
		return v
	}
	return strings.TrimSpace(os.Getenv("NULLPUNKT_SERVICE_TOKEN"))
}

func peekServiceTokenFromArgsOrEnv(args []string) string {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			break
		}
		if a == "--service-token" || a == "-service-token" {
			if i+1 < len(args) {
				return resolveServiceToken(args[i+1])
			}
			break
		}
		if strings.HasPrefix(a, "--service-token=") {
			return resolveServiceToken(strings.TrimPrefix(a, "--service-token="))
		}
		if strings.HasPrefix(a, "-service-token=") {
			return resolveServiceToken(strings.TrimPrefix(a, "-service-token="))
		}
	}
	return resolveServiceToken("")
}

func requiredCIScopeForSubcommand(sub string) (string, bool) {
	switch sub {
	case "ci-sweep":
		return "ci:sweep", true
	case "verify-signoff":
		return "signoff:verify", true
	default:
		return "", false
	}
}

func resolveServerURL(flagVal string) string {
	if v := strings.TrimSpace(flagVal); v != "" {
		return v
	}
	return strings.TrimSpace(os.Getenv("NULLPUNKT_SERVER_URL"))
}

func validateHTTPServerURL(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return fmt.Errorf("invalid --server-url %q: %w", raw, err)
	}
	if (u.Scheme != "http" && u.Scheme != "https") || strings.TrimSpace(u.Host) == "" {
		return fmt.Errorf("invalid --server-url %q: scheme must be http or https with non-empty host", raw)
	}
	return nil
}

func attachCIClientHeaders(req *http.Request, serviceToken string) {
	req.Header.Set("X-Nullpunkt-CI-Version", cliVersion)
	if tok := strings.TrimSpace(serviceToken); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
}

func verifyCISweepWithServer(ctx context.Context, serverURL, serviceToken string, reportPayload []byte) error {
	endpoint := strings.TrimRight(strings.TrimSpace(serverURL), "/") + "/api/v1/ci/verify"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(reportPayload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	attachCIClientHeaders(req, serviceToken)

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("collab server request failed: %w", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))

	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return fmt.Errorf("collab server rejected CI token with HTTP %d", resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("collab server returned HTTP %d", resp.StatusCode)
	}
	return nil
}

func parseCSVFloats(raw string, minVal, maxVal float64, label string) ([]float64, error) {
	parts := strings.Split(strings.TrimSpace(raw), ",")
	if len(parts) == 0 || strings.TrimSpace(raw) == "" {
		return nil, fmt.Errorf("empty %s list", label)
	}
	vals := make([]float64, 0, len(parts))
	for _, part := range parts {
		tok := strings.TrimSpace(part)
		if tok == "" {
			return nil, fmt.Errorf("empty entry in %s list %q", label, raw)
		}
		v, err := strconv.ParseFloat(tok, 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
			return nil, fmt.Errorf("invalid %s value %q", label, tok)
		}
		if v < minVal || v > maxVal {
			return nil, fmt.Errorf("%s value %v out of range [%v, %v]", label, v, minVal, maxVal)
		}
		if v == 0 {
			v = 0
		}
		vals = append(vals, v)
	}
	sort.Float64s(vals)
	dedup := vals[:0]
	for i, v := range vals {
		if i == 0 || math.Abs(v-dedup[len(dedup)-1]) > 1e-9 {
			dedup = append(dedup, v)
		}
	}
	return dedup, nil
}

func isSupportedCIRefTemplate(ref string) bool {
	switch strings.ToLower(strings.TrimSpace(ref)) {
	case "c172", "ref1", "ref1_c172", "ref1_ga_c172_navion", "cessna172",
		"b747", "b747_100", "ref2", "ref2_b747", "nasa_crm",
		"hale", "hale_uav", "ref4", "ref4_hale":
		return true
	default:
		return false
	}
}

func loadCITargetModel(ctx context.Context, proj, ref string) (*model.AircraftModel, string, error) {
	if strings.TrimSpace(proj) != "" {
		if err := rejectTraversalPath(proj); err != nil {
			return nil, "", fmt.Errorf("invalid --project path: %w", err)
		}
		info, err := os.Stat(proj)
		if err != nil {
			return nil, "", fmt.Errorf("stat --project %s: %w", proj, err)
		}
		if !info.IsDir() {
			bundle, err := storage.LoadProjectBundleFile(proj)
			if err != nil {
				return nil, "", fmt.Errorf("open project bundle %s: %w", proj, err)
			}
			return bundle.Aircraft, proj, nil
		}
		lb := livebackend.New()
		if _, err := lb.OpenProject(ctx, proj); err != nil {
			return nil, "", fmt.Errorf("open project %s: %w", proj, err)
		}
		ac, _, err := lb.CurrentModel(ctx)
		if err != nil {
			return nil, "", fmt.Errorf("load model %s: %w", proj, err)
		}
		return ac, proj, nil
	}

	cleanRef := strings.TrimSpace(ref)
	if !isSupportedCIRefTemplate(cleanRef) {
		return nil, "", fmt.Errorf("unsupported --ref %q (expected c172|b747_100|hale_uav)", ref)
	}
	lb := livebackend.New()
	if _, err := lb.CreateProject(ctx, "", "Ref-"+cleanRef, cleanRef, "", ""); err != nil {
		return nil, "", fmt.Errorf("load reference %s: %w", cleanRef, err)
	}
	ac, _, err := lb.CurrentModel(ctx)
	if err != nil {
		return nil, "", fmt.Errorf("current model %s: %w", cleanRef, err)
	}
	return ac, cleanRef, nil
}

func evaluateAircraftWatertight(ac *model.AircraftModel) (bool, int) {
	if ac == nil {
		return false, 0
	}
	shellCount := 0
	allValid := true
	for i, w := range ac.Geometry.Wings {
		ew, err := component.EvaluateWing(w, 41)
		if err != nil {
			allValid = false
			continue
		}
		pm := mesh.BuildWingMesh(ew, uint32(i+1), uint32(i+1))
		shellCount++
		if !pm.IsWatertight() {
			allValid = false
		}
	}
	for i, f := range ac.Geometry.Fuselages {
		ef, err := component.EvaluateFuselage(f, 24)
		if err != nil {
			allValid = false
			continue
		}
		pm := mesh.BuildFuselageMesh(ef, uint32(100+i+1), uint32(100+i+1))
		if pm == nil {
			allValid = false
			continue
		}
		shellCount++
		if !pm.IsWatertight() {
			allValid = false
		}
	}
	if shellCount == 0 {
		return false, 0
	}
	return allValid, shellCount
}

func roundDeterministic(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || math.Abs(v) < 1e-12 {
		return 0
	}
	return math.Round(v*1e8) / 1e8
}

func runCISweepCLI(ctx context.Context, args []string, tokenVerifyPubs []ed25519.PublicKey, unlockedByLicense bool, nowFn func() time.Time, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("ci-sweep", flag.ContinueOnError)
	fs.SetOutput(stderr)
	projFlag := fs.String("project", "", "Path to .aperture project file or directory")
	refFlag := fs.String("ref", "c172", "Reference aircraft if --project omitted (c172|b747_100|hale_uav)")
	machFlag := fs.String("mach", "0.20,0.25", "Comma-separated Mach numbers")
	alphaFlag := fs.String("alpha", "0,4,8", "Comma-separated angles of attack in degrees")
	minLDFlag := fs.Float64("min-ld", 0, "Optional minimum L/D engineering gate threshold")
	reqWatertightFlag := fs.Bool("require-watertight", false, "Require all evaluated wing and fuselage shells to be watertight")
	outFlag := fs.String("out", "", "Optional file path to write canonical JSON report in addition to stdout")
	serviceTokenFlag := fs.String("service-token", "", "CI service token (defaults to NULLPUNKT_CI_TOKEN)")
	serverURLFlag := fs.String("server-url", "", "Optional Collab Server URL (defaults to NULLPUNKT_SERVER_URL)")
	reqTokenFlag := fs.Bool("require-service-token", false, "Require a valid npsvc CI service token")

	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "aperture-cli ci-sweep: unexpected positional arguments: %v\n", fs.Args())
		return 2
	}
	if math.IsNaN(*minLDFlag) || math.IsInf(*minLDFlag, 0) || *minLDFlag < 0 {
		fmt.Fprintf(stderr, "aperture-cli ci-sweep: invalid --min-ld %v\n", *minLDFlag)
		return 2
	}
	machs, err := parseCSVFloats(*machFlag, 0.01, 4.99, "--mach")
	if err != nil {
		fmt.Fprintf(stderr, "aperture-cli ci-sweep: %v\n", err)
		return 2
	}
	alphas, err := parseCSVFloats(*alphaFlag, -45.0, 45.0, "--alpha")
	if err != nil {
		fmt.Fprintf(stderr, "aperture-cli ci-sweep: %v\n", err)
		return 2
	}
	if strings.TrimSpace(*outFlag) != "" {
		if err := rejectTraversalPath(*outFlag); err != nil {
			fmt.Fprintf(stderr, "aperture-cli ci-sweep: invalid --out path: %v\n", err)
			return 2
		}
	}
	serverURL := resolveServerURL(*serverURLFlag)
	if serverURL != "" {
		if err := validateHTTPServerURL(serverURL); err != nil {
			fmt.Fprintf(stderr, "aperture-cli ci-sweep: %v\n", err)
			return 2
		}
	}

	serviceToken := resolveServiceToken(*serviceTokenFlag)
	if *reqTokenFlag && serviceToken == "" {
		fmt.Fprintln(stderr, "aperture-cli ci-sweep: missing required CI service token (--service-token or NULLPUNKT_CI_TOKEN)")
		return 3
	}

	authMode := "offline_license"
	if serviceToken != "" {
		requireLocalSig := !unlockedByLicense || serverURL == ""
		if _, err := validateCIServiceTokenForServerForward(serviceToken, "ci:sweep", tokenVerifyPubs, requireLocalSig, nowFn()); err != nil {
			fmt.Fprintf(stderr, "aperture-cli ci-sweep: service token rejected: %v\n", err)
			return 3
		}
		authMode = "service_token"
	}

	ac, target, err := loadCITargetModel(ctx, *projFlag, *refFlag)
	if err != nil {
		fmt.Fprintf(stderr, "aperture-cli ci-sweep: %v\n", err)
		return 2
	}

	const maxCISweepPoints = 100000
	if len(machs) > maxCISweepPoints || len(alphas) > maxCISweepPoints || (len(machs) > 0 && len(alphas) > maxCISweepPoints/len(machs)) {
		fmt.Fprintf(stderr, "aperture-cli ci-sweep: sweep grid (%d x %d) exceeds limit of %d points\n", len(machs), len(alphas), maxCISweepPoints)
		return 2
	}
	watertight, shellCount := evaluateAircraftWatertight(ac)
	points := make([]CISweepPoint, 0, len(machs)*len(alphas))
	maxLD := -math.MaxFloat64
	allConverged := true

	for _, mach := range machs {
		for _, alphaDeg := range alphas {
			rep, evalErr := geombridge.EvaluateAircraftAero(ctx, ac, geombridge.FlowCondition{
				Mach:      math.Min(0.84, mach),
				AltitudeM: 1500.0,
				AlphaRad:  alphaDeg * math.Pi / 180.0,
			})
			if evalErr != nil || rep == nil {
				allConverged = false
				points = append(points, CISweepPoint{
					Mach:      roundDeterministic(mach),
					AlphaDeg:  roundDeterministic(alphaDeg),
					Converged: false,
				})
				continue
			}
			converged := true
			if rep.L2 != nil && !rep.L2.Diag.Converged {
				converged = false
				allConverged = false
			}
			ld := 0.0
			if rep.CD > 1e-8 {
				ld = rep.CL / rep.CD
			}
			if converged && ld > maxLD {
				maxLD = ld
			}
			points = append(points, CISweepPoint{
				Mach:      roundDeterministic(mach),
				AlphaDeg:  roundDeterministic(alphaDeg),
				CL:        roundDeterministic(rep.CL),
				CD:        roundDeterministic(rep.CD),
				CD0:       roundDeterministic(rep.CD0),
				CDi:       roundDeterministic(rep.CDi),
				Cm:        roundDeterministic(rep.Cm),
				LD:        roundDeterministic(ld),
				OswaldE:   roundDeterministic(rep.OswaldE),
				Converged: converged,
			})
		}
	}
	if maxLD == -math.MaxFloat64 {
		maxLD = 0
	}
	maxLD = roundDeterministic(maxLD)

	var failures []string
	if !allConverged {
		failures = append(failures, "one or more VLM sweep points failed to converge")
	}
	if *reqWatertightFlag && !watertight {
		failures = append(failures, "geometry watertightness gate failed")
	}
	if *minLDFlag > 0 && maxLD < *minLDFlag {
		failures = append(failures, fmt.Sprintf("max_ld %.4f below min_ld threshold %.4f", maxLD, *minLDFlag))
	}

	report := CISweepReport{
		Schema:         CISweepReportSchema,
		CLIVersion:     cliVersion,
		Target:         target,
		RevisionID:     string(ac.Revision),
		AuthMode:       authMode,
		Watertight:     watertight,
		ShellCount:     shellCount,
		MaxLD:          maxLD,
		MinLDThreshold: roundDeterministic(*minLDFlag),
		GatesPassed:    len(failures) == 0,
		GateFailures:   failures,
		Points:         points,
	}

	canonical, err := model.CanonicalJSON(report)
	if err != nil {
		fmt.Fprintf(stderr, "aperture-cli ci-sweep: marshal canonical report: %v\n", err)
		return 1
	}

	if serverURL != "" {
		if err := verifyCISweepWithServer(ctx, serverURL, serviceToken, canonical); err != nil {
			fmt.Fprintf(stderr, "aperture-cli ci-sweep: %v\n", err)
			return 3
		}
	}

	if outPath := strings.TrimSpace(*outFlag); outPath != "" {
		if dir := filepath.Dir(outPath); dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				fmt.Fprintf(stderr, "aperture-cli ci-sweep: mkdir %s: %v\n", dir, err)
				return 1
			}
		}
		outBytes := append(append([]byte(nil), canonical...), '\n')
		if err := os.WriteFile(outPath, outBytes, 0o644); err != nil {
			fmt.Fprintf(stderr, "aperture-cli ci-sweep: write %s: %v\n", outPath, err)
			return 1
		}
	}

	fmt.Fprintln(stdout, string(canonical))
	if !report.GatesPassed {
		return 1
	}
	return 0
}
