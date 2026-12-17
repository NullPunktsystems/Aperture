package app

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/blueprint"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/cad"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	coresrv "github.com/NullPunktsystems/Gongjang-core/pkg/server"
)

const (
	enterpriseHTTPTimeout     = 30 * time.Second
	maxEnterpriseResponseSize = 16 << 20
)

var (
	// ErrEnterpriseNotConnected indicates no optional Collab Server is attached.
	// Local Solo/Pro workflows remain 100% unrestricted when this is returned.
	ErrEnterpriseNotConnected = errors.New("enterprise: collab server not connected")
)

// SignOffDigestBundle holds computed SHA-256 digests for a frozen STEP + TDP bundle (#157).
type SignOffDigestBundle struct {
	ProjectID    string
	Revision     string
	StepSHA256   string
	TDPSHA256    string
	BundleSHA256 string
	StepBytes    int
	TDPBytes     int
}

// EnterpriseAvailable reports whether an optional Collab Server client is attached.
func (c *Controller) EnterpriseAvailable() bool {
	return c != nil && c.ServerClient != nil && c.ServerClient.Client != nil
}

// EnterpriseProjectID returns the active project identifier for Collab Server calls.
func (c *Controller) EnterpriseProjectID() string {
	if c == nil {
		return "default"
	}
	c.mu.RLock()
	refID := strings.TrimSpace(c.ActiveRefID)
	projName := strings.TrimSpace(c.ProjectName)
	c.mu.RUnlock()
	if c.Store != nil {
		if m := c.Store.Snapshot(); m != nil && strings.TrimSpace(m.Meta.ID) != "" {
			return strings.TrimSpace(m.Meta.ID)
		}
	}
	if refID != "" {
		return refID
	}
	if projName != "" {
		return projName
	}
	return "default"
}

func (c *Controller) enterpriseDoJSON(ctx context.Context, method, path string, out any) error {
	if !c.EnterpriseAvailable() {
		return ErrEnterpriseNotConnected
	}
	base := strings.TrimRight(c.ServerClient.BaseURL(), "/")
	if base == "" {
		return ErrEnterpriseNotConnected
	}
	req, err := http.NewRequestWithContext(ctx, method, base+path, nil)
	if err != nil {
		return fmt.Errorf("enterprise: build request: %w", err)
	}
	if tok := c.ServerClient.Token(); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	hc := &http.Client{Timeout: enterpriseHTTPTimeout}
	resp, err := hc.Do(req)
	if err != nil {
		return fmt.Errorf("enterprise: http %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxEnterpriseResponseSize))
	if err != nil {
		return fmt.Errorf("enterprise: read response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var apiErr coresrv.APIError
		if json.Unmarshal(body, &apiErr) == nil && apiErr.Message != "" {
			return fmt.Errorf("enterprise (%d %s): %s", resp.StatusCode, apiErr.Code, apiErr.Message)
		}
		return fmt.Errorf("enterprise: server returned status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	if out != nil && len(body) > 0 {
		if err := json.Unmarshal(body, out); err != nil {
			return fmt.Errorf("enterprise: decode response: %w", err)
		}
	}
	return nil
}

// GetProjectGovernance fetches RBAC branch-protection settings for projectID (#156).
func (c *Controller) GetProjectGovernance(ctx context.Context, projectID string) (*coresrv.ProjectGovernanceConfig, error) {
	if strings.TrimSpace(projectID) == "" {
		projectID = c.EnterpriseProjectID()
	}
	var out coresrv.ProjectGovernanceConfig
	path := "/api/v1/projects/" + url.PathEscape(projectID) + "/governance"
	if err := c.enterpriseDoJSON(ctx, http.MethodGet, path, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SetProjectGovernance updates protected-main branch governance for projectID (#156).
func (c *Controller) SetProjectGovernance(ctx context.Context, projectID string, protectedMain bool) (*coresrv.ProjectGovernanceConfig, error) {
	if !c.EnterpriseAvailable() {
		return nil, ErrEnterpriseNotConnected
	}
	if strings.TrimSpace(projectID) == "" {
		projectID = c.EnterpriseProjectID()
	}
	return c.ServerClient.SetProjectGovernance(ctx, projectID, protectedMain)
}

// ListReviews fetches branch review requests for projectID with optional status filter (#156).
func (c *Controller) ListReviews(ctx context.Context, projectID, statusFilter string) ([]coresrv.ReviewRequest, error) {
	if strings.TrimSpace(projectID) == "" {
		projectID = c.EnterpriseProjectID()
	}
	path := "/api/v1/projects/" + url.PathEscape(projectID) + "/reviews"
	if sf := strings.TrimSpace(statusFilter); sf != "" {
		path += "?status=" + url.QueryEscape(sf)
	}
	var resp struct {
		Reviews []coresrv.ReviewRequest `json:"reviews"`
	}
	if err := c.enterpriseDoJSON(ctx, http.MethodGet, path, &resp); err != nil {
		return nil, err
	}
	return resp.Reviews, nil
}

// CreateReview opens a branch review request on projectID (#156).
func (c *Controller) CreateReview(ctx context.Context, projectID string, req coresrv.CreateReviewRequestInput) (*coresrv.ReviewRequest, error) {
	if !c.EnterpriseAvailable() {
		return nil, ErrEnterpriseNotConnected
	}
	if strings.TrimSpace(projectID) == "" {
		projectID = c.EnterpriseProjectID()
	}
	return c.ServerClient.CreateReview(ctx, projectID, req)
}

// DecideReview submits an approval or rejection decision for reviewID (#156).
func (c *Controller) DecideReview(ctx context.Context, projectID, reviewID string, req coresrv.ReviewDecisionInput) (*coresrv.ReviewRequest, error) {
	if !c.EnterpriseAvailable() {
		return nil, ErrEnterpriseNotConnected
	}
	if strings.TrimSpace(projectID) == "" {
		projectID = c.EnterpriseProjectID()
	}
	return c.ServerClient.DecideReview(ctx, projectID, reviewID, req)
}

// MergeApprovedReview merges an approved review into its target branch (#156).
func (c *Controller) MergeApprovedReview(ctx context.Context, projectID, reviewID string) (*coresrv.ReviewRequest, error) {
	if !c.EnterpriseAvailable() {
		return nil, ErrEnterpriseNotConnected
	}
	if strings.TrimSpace(projectID) == "" {
		projectID = c.EnterpriseProjectID()
	}
	return c.ServerClient.MergeApprovedReview(ctx, projectID, reviewID)
}

// FetchAuditLog downloads the tamper-evident audit log in "json" or "csv" format (#156).
// When format is "json", it also decodes the envelope and verifies the SHA-256 hash chain client-side.
func (c *Controller) FetchAuditLog(ctx context.Context, format, projectID string) ([]byte, *coresrv.AuditExportEnvelope, bool, error) {
	if !c.EnterpriseAvailable() {
		return nil, nil, false, ErrEnterpriseNotConnected
	}
	fmtNorm := strings.ToLower(strings.TrimSpace(format))
	if fmtNorm == "" {
		fmtNorm = "json"
	}
	raw, err := c.ServerClient.ExportAuditLog(ctx, fmtNorm, strings.TrimSpace(projectID))
	if err != nil {
		return nil, nil, false, err
	}
	if fmtNorm != "json" {
		return raw, nil, true, nil
	}
	var env coresrv.AuditExportEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return raw, nil, false, fmt.Errorf("enterprise: decode audit envelope: %w", err)
	}
	chainValid := env.ChainValid && coresrv.VerifyAuditChain(env.Events) == nil
	return raw, &env, chainValid, nil
}

// ComputeActiveBundleDigests exports the active AircraftModel to STEP AP242 and TDP ZIP
// in memory and computes the canonical Contract B SHA-256 digests (#157).
func (c *Controller) ComputeActiveBundleDigests(ctx context.Context) (*SignOffDigestBundle, error) {
	if c == nil || c.Store == nil {
		return nil, errors.New("enterprise: nil controller or model store")
	}
	m := c.Store.Snapshot()
	if m == nil {
		return nil, errors.New("enterprise: no active aircraft model")
	}
	stepBytes, err := cad.ExportSTEPAP242(m, cad.STEPPMIOptions{})
	if err != nil {
		return nil, fmt.Errorf("enterprise: export STEP AP242 for sign-off: %w", err)
	}
	tdpPkg, err := blueprint.ExportTDP(ctx, m, blueprint.TDPConfig{
		AllowPrototypeWaiver: true,
	})
	if err != nil {
		return nil, fmt.Errorf("enterprise: export TDP for sign-off: %w", err)
	}
	var tdpBytes []byte
	if tdpPkg != nil && tdpPkg.Bundle != nil {
		tdpBytes = tdpPkg.Bundle.ArchiveBytes
	}
	if len(tdpBytes) == 0 {
		return nil, errors.New("enterprise: empty TDP archive bytes")
	}
	return ComputeSignOffDigestsFromBytes(c.EnterpriseProjectID(), string(m.Revision), stepBytes, tdpBytes), nil
}

// ComputeSignOffDigestsFromBytes computes canonical Contract B STEP + TDP + bundle SHA-256 digests (#157).
func ComputeSignOffDigestsFromBytes(projectID, revision string, stepBytes, tdpBytes []byte) *SignOffDigestBundle {
	stepSHA, tdpSHA, bundleSHA := coresrv.ComputeBundleDigestsFromBytes(stepBytes, tdpBytes)
	return &SignOffDigestBundle{
		ProjectID:    strings.TrimSpace(projectID),
		Revision:     strings.TrimSpace(revision),
		StepSHA256:   stepSHA,
		TDPSHA256:    tdpSHA,
		BundleSHA256: bundleSHA,
		StepBytes:    len(stepBytes),
		TDPBytes:     len(tdpBytes),
	}
}

// RecordDesignSignOff submits a signed Contract B envelope to the Collab Server (#157).
func (c *Controller) RecordDesignSignOff(ctx context.Context, projectID string, env coresrv.DesignSignOffEnvelope) (*coresrv.DesignSignOffEnvelope, error) {
	if !c.EnterpriseAvailable() {
		return nil, ErrEnterpriseNotConnected
	}
	if strings.TrimSpace(projectID) == "" {
		projectID = c.EnterpriseProjectID()
	}
	return c.ServerClient.RecordDesignSignOff(ctx, projectID, env)
}

// ListDesignSignOffs lists recorded design sign-offs for projectID (#157).
func (c *Controller) ListDesignSignOffs(ctx context.Context, projectID string) ([]coresrv.DesignSignOffEnvelope, error) {
	if !c.EnterpriseAvailable() {
		return nil, ErrEnterpriseNotConnected
	}
	if strings.TrimSpace(projectID) == "" {
		projectID = c.EnterpriseProjectID()
	}
	return c.ServerClient.ListDesignSignOffs(ctx, projectID)
}

// SignDesignBundleLocal signs STEP + TDP digests with an Ed25519 private key (#157).
func SignDesignBundleLocal(priv ed25519.PrivateKey, in coresrv.SignDesignBundleInput) (coresrv.DesignSignOffEnvelope, error) {
	return coresrv.SignDesignBundle(priv, in)
}

// VerifyDesignSignOffLocal verifies a Contract B sign-off envelope against expected digests and trusted key (#157).
func VerifyDesignSignOffLocal(env coresrv.DesignSignOffEnvelope, expectedStepSHA, expectedTDPSHA string, trustedPub ed25519.PublicKey) error {
	return coresrv.VerifyDesignSignOff(env, expectedStepSHA, expectedTDPSHA, trustedPub)
}

// ListOrgLibraryItems lists versioned organization library summaries (#158).
func (c *Controller) ListOrgLibraryItems(ctx context.Context, category coresrv.LibraryCategory) ([]coresrv.OrgLibraryEntry, error) {
	if !c.EnterpriseAvailable() {
		return nil, ErrEnterpriseNotConnected
	}
	return c.ServerClient.ListLibraryItems(ctx, category)
}

// FetchOrgLibraryItem fetches a pinned or latest library entry and verifies its SHA-256 digest (#158).
func (c *Controller) FetchOrgLibraryItem(ctx context.Context, category coresrv.LibraryCategory, slug, version string) (*coresrv.OrgLibraryEntry, error) {
	if !c.EnterpriseAvailable() {
		return nil, ErrEnterpriseNotConnected
	}
	entry, err := c.ServerClient.GetLibraryItem(ctx, category, slug, version)
	if err != nil {
		return nil, err
	}
	if err := coresrv.VerifyLibraryEntrySHA256(*entry); err != nil {
		return nil, err
	}
	return entry, nil
}

// InsertOrgLibraryItemUndoable verifies entry's SHA-256 integrity and inserts the
// airfoil, motor, battery, material, or ASME/ISO template into the active project
// as a single Undo/Redo-safe operation via CommitEditInteractive / CommitCombinedEditInteractive (#158).
func (c *Controller) InsertOrgLibraryItemUndoable(entry *coresrv.OrgLibraryEntry) (string, error) {
	if c == nil || c.Store == nil {
		return "", errors.New("enterprise: nil controller or model store")
	}
	if entry == nil {
		return "", errors.New("enterprise: nil library entry")
	}
	if err := coresrv.VerifyLibraryEntrySHA256(*entry); err != nil {
		return "", fmt.Errorf("enterprise: refuse insert on SHA-256 mismatch: %w", err)
	}
	cur := c.Store.Snapshot()
	if cur == nil {
		return "", errors.New("enterprise: no active aircraft model")
	}

	switch entry.Category {
	case coresrv.LibraryCategoryAirfoil:
		return c.insertOrgAirfoilUndoable(cur, entry)
	case coresrv.LibraryCategoryMotor:
		return c.insertOrgMotorUndoable(entry)
	case coresrv.LibraryCategoryBattery:
		return c.insertOrgBatteryUndoable(entry)
	case coresrv.LibraryCategoryMaterial:
		return c.insertOrgMaterialUndoable(cur, entry)
	case coresrv.LibraryCategoryDrawingTemplate, coresrv.LibraryCategoryReportTemplate:
		return c.insertOrgTemplateUndoable(cur, entry)
	default:
		return "", fmt.Errorf("enterprise: unsupported library category %q", entry.Category)
	}
}

func (c *Controller) insertOrgAirfoilUndoable(cur *model.AircraftModel, entry *coresrv.OrgLibraryEntry) (string, error) {
	if len(cur.Geometry.Wings) == 0 {
		return "", errors.New("enterprise: active aircraft has no wing to assign airfoil")
	}
	prevAirfoils := make([]model.AirfoilSpec, len(cur.Geometry.Wings[0].Sections))
	for i, s := range cur.Geometry.Wings[0].Sections {
		prevAirfoils[i] = s.Airfoil
	}
	newAF := model.AirfoilSpec{
		Type:    "selig",
		Code:    entry.Name,
		FileRef: fmt.Sprintf("orglib/%s@%s.dat", entry.Slug, entry.Version),
	}
	desc := fmt.Sprintf("Insert Org Airfoil %s@%s", entry.Name, entry.Version)
	cmd := &model.FuncCommand{
		CmdID: "orglib:airfoil:" + entry.Slug + ":" + entry.Version,
		Desc:  desc,
		Paths: []string{"geometry.wings.0.sections.airfoil"},
		DoFn: func(m *model.AircraftModel) error {
			if len(m.Geometry.Wings) == 0 {
				return errors.New("enterprise: missing target wing")
			}
			for i := range m.Geometry.Wings[0].Sections {
				m.Geometry.Wings[0].Sections[i].Airfoil = newAF
			}
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if len(m.Geometry.Wings) == 0 {
				return nil
			}
			for i := 0; i < len(m.Geometry.Wings[0].Sections) && i < len(prevAirfoils); i++ {
				m.Geometry.Wings[0].Sections[i].Airfoil = prevAirfoils[i]
			}
			return nil
		},
	}
	if err := c.CommitEditInteractive(cmd); err != nil {
		return "", err
	}
	return desc, nil
}

type orgMotorSpec struct {
	Name       string  `json:"name"`
	MassKg     float64 `json:"mass_kg"`
	ThrustKN   float64 `json:"thrust_kn"`
	PowerW     float64 `json:"power_w"`
	LengthM    float64 `json:"length_m"`
	WidthM     float64 `json:"width_m"`
	HeightM    float64 `json:"height_m"`
	PosX       float64 `json:"pos_x"`
	PosY       float64 `json:"pos_y"`
	PosZ       float64 `json:"pos_z"`
	PropDiamM  float64 `json:"prop_diam_m"`
	PropBlades int     `json:"prop_blades"`
}

func finitePositiveOr(v, fallback float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return fallback
	}
	return v
}

func finiteOr(v, fallback float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return fallback
	}
	return v
}

func (c *Controller) insertOrgMotorUndoable(entry *coresrv.OrgLibraryEntry) (string, error) {
	var spec orgMotorSpec
	if err := json.Unmarshal(entry.Payload, &spec); err != nil {
		return "", fmt.Errorf("enterprise: decode motor payload: %w", err)
	}
	name := strings.TrimSpace(spec.Name)
	if name == "" {
		name = entry.Name
	}
	itemID := fmt.Sprintf("orglib_motor_%s_%s", entry.Slug, entry.Version)
	massKg := finitePositiveOr(spec.MassKg, 1.5)
	thrustKN := finitePositiveOr(spec.ThrustKN, 0.25)
	powerW := finitePositiveOr(spec.PowerW, 4500)
	pos := math3d.Vec3{X: finiteOr(spec.PosX, 1.2), Y: finiteOr(spec.PosY, 0), Z: finiteOr(spec.PosZ, 0)}

	hwItem := hardware.HardwareItem{
		ID:          itemID,
		CatalogID:   "orglib:" + entry.Slug + "@" + entry.Version,
		Name:        name,
		Category:    hardware.CategoryEngine,
		Mount:       hardware.MountInternal,
		PositionCAD: pos,
		LengthM:     finitePositiveOr(spec.LengthM, 0.28),
		WidthM:      finitePositiveOr(spec.WidthM, 0.14),
		HeightM:     finitePositiveOr(spec.HeightM, 0.14),
		DryMassKg:   massKg,
		ThrustSLkN:  thrustKN,
	}
	propSpec := model.PropulsionSpec{
		ID:             itemID,
		Name:           name,
		Type:           "electric",
		Count:          1,
		ThrustPointCAD: pos,
		MaxThrustN:     thrustKN * 1000.0,
		PowerW:         powerW,
		PropDiamM:      finitePositiveOr(spec.PropDiamM, 0.45),
		PropBlades:     max(2, spec.PropBlades),
	}
	desc := fmt.Sprintf("Insert Org Motor %s@%s", name, entry.Version)
	cmd := &model.FuncCommand{
		CmdID: "orglib:motor:" + itemID,
		Desc:  desc,
		Paths: []string{"propulsion"},
		DoFn: func(m *model.AircraftModel) error {
			m.Propulsion = append(m.Propulsion, propSpec)
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			for i := len(m.Propulsion) - 1; i >= 0; i-- {
				if m.Propulsion[i].ID == itemID {
					m.Propulsion = append(m.Propulsion[:i], m.Propulsion[i+1:]...)
					break
				}
			}
			return nil
		},
	}
	err := c.CommitCombinedEditInteractive(cmd, desc, func(layout *hardware.HardwareLayout) bool {
		if layout == nil {
			return false
		}
		layout.Items = append(layout.Items, hwItem)
		return true
	})
	if err != nil {
		return "", err
	}
	return desc, nil
}

type orgBatterySpec struct {
	Name       string  `json:"name"`
	MassKg     float64 `json:"mass_kg"`
	CapacityAh float64 `json:"capacity_ah"`
	CellsS     int     `json:"cells_s"`
	LengthM    float64 `json:"length_m"`
	WidthM     float64 `json:"width_m"`
	HeightM    float64 `json:"height_m"`
	PosX       float64 `json:"pos_x"`
	PosY       float64 `json:"pos_y"`
	PosZ       float64 `json:"pos_z"`
}

func (c *Controller) insertOrgBatteryUndoable(entry *coresrv.OrgLibraryEntry) (string, error) {
	var spec orgBatterySpec
	if err := json.Unmarshal(entry.Payload, &spec); err != nil {
		return "", fmt.Errorf("enterprise: decode battery payload: %w", err)
	}
	name := strings.TrimSpace(spec.Name)
	if name == "" {
		name = entry.Name
	}
	itemID := fmt.Sprintf("orglib_battery_%s_%s", entry.Slug, entry.Version)
	massKg := finitePositiveOr(spec.MassKg, 3.2)
	pos := math3d.Vec3{X: finiteOr(spec.PosX, 0.8), Y: finiteOr(spec.PosY, 0), Z: finiteOr(spec.PosZ, 0)}

	hwItem := hardware.HardwareItem{
		ID:          itemID,
		CatalogID:   "orglib:" + entry.Slug + "@" + entry.Version,
		Name:        name,
		Category:    hardware.CategoryFuel,
		Mount:       hardware.MountInternal,
		PositionCAD: pos,
		LengthM:     finitePositiveOr(spec.LengthM, 0.24),
		WidthM:      finitePositiveOr(spec.WidthM, 0.12),
		HeightM:     finitePositiveOr(spec.HeightM, 0.10),
		DryMassKg:   massKg,
	}
	massItem := model.MassItem{
		ID:       itemID,
		Name:     name,
		Category: "propulsion",
		MassKg:   massKg,
		CGCAD:    pos,
	}
	desc := fmt.Sprintf("Insert Org Battery %s@%s", name, entry.Version)
	cmd := &model.FuncCommand{
		CmdID: "orglib:battery:" + itemID,
		Desc:  desc,
		Paths: []string{"mass_items"},
		DoFn: func(m *model.AircraftModel) error {
			m.MassItems = append(m.MassItems, massItem)
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			for i := len(m.MassItems) - 1; i >= 0; i-- {
				if m.MassItems[i].ID == itemID {
					m.MassItems = append(m.MassItems[:i], m.MassItems[i+1:]...)
					break
				}
			}
			return nil
		},
	}
	err := c.CommitCombinedEditInteractive(cmd, desc, func(layout *hardware.HardwareLayout) bool {
		if layout == nil {
			return false
		}
		layout.Items = append(layout.Items, hwItem)
		return true
	})
	if err != nil {
		return "", err
	}
	return desc, nil
}

type orgMaterialSpec struct {
	Name        string  `json:"name"`
	Spec        string  `json:"spec"`
	DensityKgM3 float64 `json:"density_kg_m3"`
}

func (c *Controller) insertOrgMaterialUndoable(cur *model.AircraftModel, entry *coresrv.OrgLibraryEntry) (string, error) {
	var spec orgMaterialSpec
	if err := json.Unmarshal(entry.Payload, &spec); err != nil {
		return "", fmt.Errorf("enterprise: decode material payload: %w", err)
	}
	matSpec := strings.TrimSpace(spec.Spec)
	if matSpec == "" {
		matSpec = strings.TrimSpace(spec.Name)
	}
	if matSpec == "" {
		matSpec = entry.Name
	}
	prevMat := cur.Structure.MaterialSpec
	desc := fmt.Sprintf("Apply Org Material %s@%s", matSpec, entry.Version)
	cmd := &model.FuncCommand{
		CmdID: "orglib:material:" + entry.Slug + ":" + entry.Version,
		Desc:  desc,
		Paths: []string{"structure.material_spec"},
		DoFn: func(m *model.AircraftModel) error {
			m.Structure.MaterialSpec = matSpec
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			m.Structure.MaterialSpec = prevMat
			return nil
		},
	}
	if err := c.CommitEditInteractive(cmd); err != nil {
		return "", err
	}
	return desc, nil
}

type orgTemplateSpec struct {
	Standard         string `json:"standard"`
	PartNumberPrefix string `json:"part_number_prefix"`
	CageCode         string `json:"cage_code"`
}

func (c *Controller) insertOrgTemplateUndoable(cur *model.AircraftModel, entry *coresrv.OrgLibraryEntry) (string, error) {
	var spec orgTemplateSpec
	if err := json.Unmarshal(entry.Payload, &spec); err != nil {
		return "", fmt.Errorf("enterprise: decode template payload: %w", err)
	}
	std := strings.TrimSpace(spec.Standard)
	if std == "" {
		std = strings.TrimSpace(entry.Standard)
	}
	if std == "" {
		std = coresrv.DefaultDrawingStandard
	}
	if strings.Contains(strings.ToUpper(std), "MIL-DTL") {
		return "", errors.New("enterprise: only civilian ASME Y14.5 / ISO 128 templates are permitted")
	}
	prevMfg := cur.Manufacturing
	desc := fmt.Sprintf("Apply Org Template %s@%s", entry.Name, entry.Version)
	cmd := &model.FuncCommand{
		CmdID: "orglib:template:" + entry.Slug + ":" + entry.Version,
		Desc:  desc,
		Paths: []string{"manufacturing"},
		DoFn: func(m *model.AircraftModel) error {
			m.Manufacturing.Standard = std
			if pfx := strings.TrimSpace(spec.PartNumberPrefix); pfx != "" {
				m.Manufacturing.PartNumberPrefix = pfx
			}
			if cage := strings.TrimSpace(spec.CageCode); cage != "" {
				m.Manufacturing.CageCode = cage
			}
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			m.Manufacturing = prevMfg
			return nil
		},
	}
	if err := c.CommitEditInteractive(cmd); err != nil {
		return "", err
	}
	return desc, nil
}
