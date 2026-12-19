package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
)

const (
	// DesignSignOffSchema is the frozen Contract B schema identifier.
	DesignSignOffSchema = "nullpunkt.design_signoff.v1"
	// DefaultSignOffStandard is the default quality standard recorded on sign-off envelopes.
	DefaultSignOffStandard = "ISO-9001/AS9100"
	// SignOffVerdictSchema is the deterministic JSON output schema for verify-signoff --json.
	SignOffVerdictSchema = "nullpunkt.signoff_verdict.v1"
	// SignOffMethodDirect identifies direct Ed25519 keypair signing under Contract B.
	SignOffMethodDirect = "ed25519"
	// SignOffMethodHardware identifies WebAuthn/FIDO2 Ed25519 signing under Contract B.
	SignOffMethodHardware = "passkey" + "-ed25519"
)

// DesignSignOffEnvelope is the frozen Contract B JSON envelope for cryptographic
// STEP + TDP bundle design sign-off under ISO 9001 / AS9100.
type DesignSignOffEnvelope struct {
	Schema       string `json:"schema"`
	ProjectID    string `json:"project_id"`
	Revision     string `json:"revision"`
	Standard     string `json:"standard"`
	STEPSHA256   string `json:"step_sha256"`
	TDPSHA256    string `json:"tdp_sha256"`
	BundleSHA256 string `json:"bundle_sha256"`
	SignerID     string `json:"signer_id"`
	SignerRole   string `json:"signer_role"`
	AuthMethod   string `json:"auth_method"`
	PublicKeyB64 string `json:"public_key_b64"`
	SignedAt     string `json:"signed_at"`
	SignatureB64 string `json:"signature_b64"`
}

// SignDesignOptions configures metadata when signing a STEP + TDP bundle.
type SignDesignOptions struct {
	ProjectID  string
	Revision   string
	Standard   string
	SignerID   string
	SignerRole string
	AuthMethod string
	SignedAt   time.Time
}

// SignOffVerdict is the machine-readable JSON verdict emitted by verify-signoff --json.
type SignOffVerdict struct {
	Schema       string `json:"schema"`
	Verified     bool   `json:"verified"`
	ProjectID    string `json:"project_id,omitempty"`
	Revision     string `json:"revision,omitempty"`
	Standard     string `json:"standard,omitempty"`
	STEPSHA256   string `json:"step_sha256,omitempty"`
	TDPSHA256    string `json:"tdp_sha256,omitempty"`
	BundleSHA256 string `json:"bundle_sha256,omitempty"`
	SignerID     string `json:"signer_id,omitempty"`
	SignerRole   string `json:"signer_role,omitempty"`
	AuthMethod   string `json:"auth_method,omitempty"`
	SignedAt     string `json:"signed_at,omitempty"`
	TrustSource  string `json:"trust_source,omitempty"`
	Error        string `json:"error,omitempty"`
}

func rejectTraversalPath(p string) error {
	trimmed := strings.TrimSpace(p)
	if trimmed == "" {
		return errors.New("empty path")
	}
	if strings.ContainsRune(trimmed, '\x00') {
		return errors.New("path contains NUL byte")
	}
	normalized := strings.ReplaceAll(trimmed, "\\", "/")
	for _, seg := range strings.Split(normalized, "/") {
		if seg == ".." {
			return fmt.Errorf("path %q contains forbidden '..' traversal", p)
		}
	}
	return nil
}

func sha256FileHex(path string) (string, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		if errors.Is(err, syscall.ELOOP) {
			return "", fmt.Errorf("refusing symlink %q", path)
		}
		return "", err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("path %q is not a regular file", path)
	}

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func sha256DirManifestHex(root string) (string, error) {
	type entry struct {
		rel string
		sha string
	}
	var entries []entry
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == root {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing symlink in TDP directory: %q", path)
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("unsupported non-regular entry in TDP directory: %q", path)
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		relSlash := filepath.ToSlash(rel)
		if relSlash == "" || relSlash == "." || strings.HasPrefix(relSlash, "../") || relSlash == ".." {
			return fmt.Errorf("invalid relative TDP path %q", relSlash)
		}
		digest, err := sha256FileHex(path)
		if err != nil {
			return err
		}
		entries = append(entries, entry{rel: relSlash, sha: digest})
		return nil
	})
	if err != nil {
		return "", err
	}
	if len(entries) == 0 {
		return "", fmt.Errorf("tdp directory %q contains no regular files", root)
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].rel < entries[j].rel
	})
	h := sha256.New()
	for _, e := range entries {
		_, _ = io.WriteString(h, e.rel)
		_, _ = h.Write([]byte{0})
		_, _ = io.WriteString(h, e.sha)
		_, _ = h.Write([]byte{'\n'})
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func computeBundleDigestFromParts(stepSHA, tdpSHA string) string {
	canonical := "nullpunkt-design-signoff-v1\nstep:" + stepSHA + "\ntdp:" + tdpSHA + "\n"
	sum := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(sum[:])
}

// ComputeBundleDigests computes Contract B SHA-256 digests for a STEP file and a
// TDP archive (.zip file) or unpacked TDP directory.
func ComputeBundleDigests(stepPath, tdpPath string) (stepSHA, tdpSHA, bundleSHA string, err error) {
	if err := rejectTraversalPath(stepPath); err != nil {
		return "", "", "", fmt.Errorf("step path: %w", err)
	}
	if err := rejectTraversalPath(tdpPath); err != nil {
		return "", "", "", fmt.Errorf("tdp path: %w", err)
	}

	stepSHA, err = sha256FileHex(stepPath)
	if err != nil {
		return "", "", "", fmt.Errorf("compute step sha256: %w", err)
	}

	tdpInfo, err := os.Lstat(tdpPath)
	if err != nil {
		return "", "", "", fmt.Errorf("stat tdp path: %w", err)
	}
	if tdpInfo.Mode()&os.ModeSymlink != 0 {
		return "", "", "", fmt.Errorf("refusing symlink tdp path %q", tdpPath)
	}
	if tdpInfo.IsDir() {
		tdpSHA, err = sha256DirManifestHex(tdpPath)
	} else if tdpInfo.Mode().IsRegular() {
		tdpSHA, err = sha256FileHex(tdpPath)
	} else {
		err = fmt.Errorf("tdp path %q must be a regular archive file or directory", tdpPath)
	}
	if err != nil {
		return "", "", "", fmt.Errorf("compute tdp sha256: %w", err)
	}

	bundleSHA = computeBundleDigestFromParts(stepSHA, tdpSHA)
	return stepSHA, tdpSHA, bundleSHA, nil
}

func canonicalSignOffBytes(env DesignSignOffEnvelope) ([]byte, error) {
	fields := []struct {
		name string
		val  string
	}{
		{"project_id", env.ProjectID},
		{"revision", env.Revision},
		{"step_sha256", env.STEPSHA256},
		{"tdp_sha256", env.TDPSHA256},
		{"bundle_sha256", env.BundleSHA256},
		{"signer_id", env.SignerID},
		{"signer_role", env.SignerRole},
		{"signed_at", env.SignedAt},
	}
	for _, f := range fields {
		if strings.TrimSpace(f.val) == "" {
			return nil, fmt.Errorf("signoff envelope missing %s", f.name)
		}
		if strings.ContainsAny(f.val, "\r\n\x00") {
			return nil, fmt.Errorf("signoff envelope %s contains forbidden control character", f.name)
		}
	}
	msg := DesignSignOffSchema + "\n" +
		env.ProjectID + "\n" +
		env.Revision + "\n" +
		env.STEPSHA256 + "\n" +
		env.TDPSHA256 + "\n" +
		env.BundleSHA256 + "\n" +
		env.SignerID + "\n" +
		env.SignerRole + "\n" +
		env.SignedAt + "\n"
	return []byte(msg), nil
}

func isLowerHexSHA256(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

// SignDesignBundle computes STEP + TDP digests and signs a Contract B DesignSignOffEnvelope.
func SignDesignBundle(stepPath, tdpPath string, priv ed25519.PrivateKey, opts SignDesignOptions) (DesignSignOffEnvelope, error) {
	if len(priv) != ed25519.PrivateKeySize {
		return DesignSignOffEnvelope{}, fmt.Errorf("invalid ed25519 private key length %d", len(priv))
	}
	stepSHA, tdpSHA, bundleSHA, err := ComputeBundleDigests(stepPath, tdpPath)
	if err != nil {
		return DesignSignOffEnvelope{}, err
	}
	standard := strings.TrimSpace(opts.Standard)
	if standard == "" {
		standard = DefaultSignOffStandard
	}
	authMethod := strings.TrimSpace(opts.AuthMethod)
	if authMethod == "" {
		authMethod = SignOffMethodDirect
	}
	if authMethod != SignOffMethodDirect && authMethod != SignOffMethodHardware {
		return DesignSignOffEnvelope{}, fmt.Errorf("unsupported auth_method %q", authMethod)
	}
	signedAt := opts.SignedAt
	if signedAt.IsZero() {
		signedAt = time.Now().UTC()
	}
	pub, ok := priv.Public().(ed25519.PublicKey)
	if !ok || len(pub) != ed25519.PublicKeySize {
		return DesignSignOffEnvelope{}, errors.New("invalid ed25519 private key: unexpected public key type")
	}
	env := DesignSignOffEnvelope{
		Schema:       DesignSignOffSchema,
		ProjectID:    strings.TrimSpace(opts.ProjectID),
		Revision:     strings.TrimSpace(opts.Revision),
		Standard:     standard,
		STEPSHA256:   stepSHA,
		TDPSHA256:    tdpSHA,
		BundleSHA256: bundleSHA,
		SignerID:     strings.TrimSpace(opts.SignerID),
		SignerRole:   strings.TrimSpace(opts.SignerRole),
		AuthMethod:   authMethod,
		PublicKeyB64: base64.StdEncoding.EncodeToString(pub),
		SignedAt:     signedAt.UTC().Format(time.RFC3339),
	}
	canonical, err := canonicalSignOffBytes(env)
	if err != nil {
		return DesignSignOffEnvelope{}, err
	}
	sig := ed25519.Sign(priv, canonical)
	env.SignatureB64 = base64.StdEncoding.EncodeToString(sig)
	return env, nil
}

// VerifyDesignSignOff verifies Contract B schema, STEP + TDP digests, trusted
// Ed25519 public key binding, and canonical Ed25519 signature.
func VerifyDesignSignOff(env DesignSignOffEnvelope, stepPath, tdpPath string, trustedPub ed25519.PublicKey) error {
	if env.Schema != DesignSignOffSchema {
		return fmt.Errorf("unsupported signoff schema %q (expected %q)", env.Schema, DesignSignOffSchema)
	}
	if env.AuthMethod != SignOffMethodDirect && env.AuthMethod != SignOffMethodHardware {
		return fmt.Errorf("unsupported auth_method %q", env.AuthMethod)
	}
	if _, err := time.Parse(time.RFC3339, env.SignedAt); err != nil {
		return fmt.Errorf("invalid signed_at RFC3339 timestamp: %w", err)
	}
	if !isLowerHexSHA256(env.STEPSHA256) || !isLowerHexSHA256(env.TDPSHA256) || !isLowerHexSHA256(env.BundleSHA256) {
		return errors.New("envelope digests must be 64-character lowercase hex SHA-256")
	}
	if len(trustedPub) != ed25519.PublicKeySize {
		return fmt.Errorf("untrusted or invalid ed25519 public key length %d", len(trustedPub))
	}

	embeddedPub, err := base64.StdEncoding.DecodeString(strings.TrimSpace(env.PublicKeyB64))
	if err != nil || len(embeddedPub) != ed25519.PublicKeySize {
		return errors.New("invalid public_key_b64 in signoff envelope")
	}
	if subtle.ConstantTimeCompare(embeddedPub, trustedPub) != 1 {
		return errors.New("envelope public key does not match trusted verification key")
	}

	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(env.SignatureB64))
	if err != nil || len(sig) != ed25519.SignatureSize {
		return errors.New("invalid signature_b64 in signoff envelope")
	}

	canonical, err := canonicalSignOffBytes(env)
	if err != nil {
		return err
	}

	stepSHA, tdpSHA, bundleSHA, err := ComputeBundleDigests(stepPath, tdpPath)
	if err != nil {
		return err
	}
	if subtle.ConstantTimeCompare([]byte(env.STEPSHA256), []byte(stepSHA)) != 1 {
		return fmt.Errorf("step_sha256 mismatch: envelope=%s actual=%s", env.STEPSHA256, stepSHA)
	}
	if subtle.ConstantTimeCompare([]byte(env.TDPSHA256), []byte(tdpSHA)) != 1 {
		return fmt.Errorf("tdp_sha256 mismatch: envelope=%s actual=%s", env.TDPSHA256, tdpSHA)
	}
	if subtle.ConstantTimeCompare([]byte(env.BundleSHA256), []byte(bundleSHA)) != 1 {
		return fmt.Errorf("bundle_sha256 mismatch: envelope=%s actual=%s", env.BundleSHA256, bundleSHA)
	}

	if !ed25519.Verify(trustedPub, canonical, sig) {
		return errors.New("ed25519 signature verification failed")
	}
	return nil
}

func decodeEd25519PubKeyString(raw string) (ed25519.PublicKey, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, errors.New("empty public key")
	}
	if b, err := base64.StdEncoding.DecodeString(s); err == nil && len(b) == ed25519.PublicKeySize {
		return ed25519.PublicKey(b), nil
	}
	if b, err := base64.RawStdEncoding.DecodeString(s); err == nil && len(b) == ed25519.PublicKeySize {
		return ed25519.PublicKey(b), nil
	}
	if b, err := base64.RawURLEncoding.DecodeString(s); err == nil && len(b) == ed25519.PublicKeySize {
		return ed25519.PublicKey(b), nil
	}
	if b, err := hex.DecodeString(s); err == nil && len(b) == ed25519.PublicKeySize {
		return ed25519.PublicKey(b), nil
	}
	return nil, errors.New("unable to decode 32-byte Ed25519 public key")
}

func loadPubKeyFlagOrFile(spec string) (ed25519.PublicKey, error) {
	if pub, err := decodeEd25519PubKeyString(spec); err == nil {
		return pub, nil
	}
	if err := rejectTraversalPath(spec); err != nil {
		return nil, fmt.Errorf("pubkey path: %w", err)
	}
	data, err := os.ReadFile(spec)
	if err != nil {
		return nil, fmt.Errorf("decode or read --pubkey: %w", err)
	}
	if len(data) == ed25519.PublicKeySize {
		return ed25519.PublicKey(data), nil
	}
	return decodeEd25519PubKeyString(string(data))
}

func verifySignOffAgainstServer(ctx context.Context, serverURL, token string, env DesignSignOffEnvelope) (ed25519.PublicKey, error) {
	endpoint := strings.TrimRight(strings.TrimSpace(serverURL), "/") + "/api/v1/signoff/verify"
	body, err := json.Marshal(env)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	attachCIClientHeaders(req, token)

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("server signoff verify request failed: %w", err)
	}
	defer resp.Body.Close()

	respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("server rejected signoff verification with HTTP %d", resp.StatusCode)
	}

	var parsed struct {
		Verified     *bool  `json:"verified"`
		Valid        *bool  `json:"valid"`
		PublicKeyB64 string `json:"public_key_b64"`
	}
	if len(bytes.TrimSpace(respBytes)) > 0 {
		if err := json.Unmarshal(respBytes, &parsed); err != nil {
			return nil, fmt.Errorf("decode server signoff response: %w", err)
		}
		if parsed.Verified != nil && !*parsed.Verified {
			return nil, errors.New("server reported verified=false")
		}
		if parsed.Valid != nil && !*parsed.Valid {
			return nil, errors.New("server reported valid=false")
		}
		if strings.TrimSpace(parsed.PublicKeyB64) != "" {
			return decodeEd25519PubKeyString(parsed.PublicKeyB64)
		}
	}
	return decodeEd25519PubKeyString(env.PublicKeyB64)
}

func emitSignOffVerdict(stdout, stderr io.Writer, asJSON bool, v SignOffVerdict) {
	v.Schema = SignOffVerdictSchema
	if asJSON {
		raw, _ := json.MarshalIndent(v, "", "  ")
		fmt.Fprintln(stdout, string(raw))
		return
	}
	if v.Verified {
		fmt.Fprintf(stdout, "SIGNOFF VERIFIED: project=%s rev=%s bundle_sha256=%s signer=%s (%s)\n",
			v.ProjectID, v.Revision, v.BundleSHA256, v.SignerID, v.SignerRole)
	} else {
		fmt.Fprintf(stderr, "aperture-cli verify-signoff: %s\n", v.Error)
	}
}

func runVerifySignOffCLI(ctx context.Context, args []string, tokenVerifyPubs []ed25519.PublicKey, unlockedByLicense bool, nowFn func() time.Time, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("verify-signoff", flag.ContinueOnError)
	fs.SetOutput(stderr)
	stepFlag := fs.String("step", "", "Path to STEP AP242 file")
	tdpFlag := fs.String("tdp", "", "Path to TDP .zip archive or unpacked TDP directory")
	sigFlag := fs.String("sig", "", "Path to DesignSignOffEnvelope JSON file")
	pubKeyFlag := fs.String("pubkey", "", "Trusted Ed25519 public key (base64/hex or file path)")
	allowEmbedded := fs.Bool("allow-embedded-key", false, "Trust public_key_b64 embedded inside sign-off JSON when --pubkey is omitted")
	serverURLFlag := fs.String("server-url", "", "Optional Collab Server URL (defaults to NULLPUNKT_SERVER_URL)")
	serviceTokenFlag := fs.String("service-token", "", "Optional CI service token (defaults to NULLPUNKT_CI_TOKEN)")
	jsonOut := fs.Bool("json", false, "Emit deterministic JSON verdict on stdout")

	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "aperture-cli verify-signoff: unexpected positional arguments: %v\n", fs.Args())
		return 2
	}
	if strings.TrimSpace(*stepFlag) == "" || strings.TrimSpace(*tdpFlag) == "" || strings.TrimSpace(*sigFlag) == "" {
		fmt.Fprintln(stderr, "aperture-cli verify-signoff: --step, --tdp, and --sig are required")
		return 2
	}

	if err := rejectTraversalPath(*sigFlag); err != nil {
		emitSignOffVerdict(stdout, stderr, *jsonOut, SignOffVerdict{Verified: false, Error: fmt.Sprintf("sig path: %v", err)})
		return 3
	}
	sigBytes, err := os.ReadFile(*sigFlag)
	if err != nil {
		emitSignOffVerdict(stdout, stderr, *jsonOut, SignOffVerdict{Verified: false, Error: fmt.Sprintf("read signoff envelope: %v", err)})
		return 3
	}
	var env DesignSignOffEnvelope
	if err := json.Unmarshal(sigBytes, &env); err != nil {
		emitSignOffVerdict(stdout, stderr, *jsonOut, SignOffVerdict{Verified: false, Error: fmt.Sprintf("parse signoff envelope: %v", err)})
		return 3
	}

	serverURL := resolveServerURL(*serverURLFlag)
	serviceToken := resolveServiceToken(*serviceTokenFlag)
	if serviceToken != "" {
		requireLocalSig := !unlockedByLicense || serverURL == ""
		if _, err := validateCIServiceTokenForServerForward(serviceToken, "signoff:verify", tokenVerifyPubs, requireLocalSig, nowFn()); err != nil {
			emitSignOffVerdict(stdout, stderr, *jsonOut, SignOffVerdict{Verified: false, Error: fmt.Sprintf("service token rejected: %v", err)})
			return 3
		}
	}

	var trustedPub ed25519.PublicKey
	var trustSource string
	switch {
	case strings.TrimSpace(*pubKeyFlag) != "":
		trustedPub, err = loadPubKeyFlagOrFile(*pubKeyFlag)
		if err != nil {
			emitSignOffVerdict(stdout, stderr, *jsonOut, SignOffVerdict{Verified: false, Error: err.Error()})
			return 3
		}
		trustSource = "explicit_pubkey"
	case serverURL != "":
		trustedPub, err = verifySignOffAgainstServer(ctx, serverURL, serviceToken, env)
		if err != nil {
			emitSignOffVerdict(stdout, stderr, *jsonOut, SignOffVerdict{Verified: false, Error: err.Error()})
			return 3
		}
		trustSource = "collab_server"
	case *allowEmbedded:
		trustedPub, err = decodeEd25519PubKeyString(env.PublicKeyB64)
		if err != nil {
			emitSignOffVerdict(stdout, stderr, *jsonOut, SignOffVerdict{Verified: false, Error: "invalid embedded public_key_b64"})
			return 3
		}
		trustSource = "embedded_key"
	default:
		emitSignOffVerdict(stdout, stderr, *jsonOut, SignOffVerdict{
			Verified: false,
			Error:    "untrusted signoff key: pass --pubkey, --server-url, or --allow-embedded-key",
		})
		return 3
	}

	if err := VerifyDesignSignOff(env, *stepFlag, *tdpFlag, trustedPub); err != nil {
		emitSignOffVerdict(stdout, stderr, *jsonOut, SignOffVerdict{
			Verified:     false,
			ProjectID:    env.ProjectID,
			Revision:     env.Revision,
			Standard:     env.Standard,
			STEPSHA256:   env.STEPSHA256,
			TDPSHA256:    env.TDPSHA256,
			BundleSHA256: env.BundleSHA256,
			SignerID:     env.SignerID,
			SignerRole:   env.SignerRole,
			AuthMethod:   env.AuthMethod,
			SignedAt:     env.SignedAt,
			TrustSource:  trustSource,
			Error:        err.Error(),
		})
		return 3
	}

	emitSignOffVerdict(stdout, stderr, *jsonOut, SignOffVerdict{
		Verified:     true,
		ProjectID:    env.ProjectID,
		Revision:     env.Revision,
		Standard:     env.Standard,
		STEPSHA256:   env.STEPSHA256,
		TDPSHA256:    env.TDPSHA256,
		BundleSHA256: env.BundleSHA256,
		SignerID:     env.SignerID,
		SignerRole:   env.SignerRole,
		AuthMethod:   env.AuthMethod,
		SignedAt:     env.SignedAt,
		TrustSource:  trustSource,
	})
	return 0
}
