package app

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/blueprint"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/cad"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	coresrv "github.com/NullPunktsystems/Gongjang-core/pkg/server"
	coreclient "github.com/NullPunktsystems/Gongjang-core/pkg/server/client"
)

var (
	// ErrEnterpriseNotConnected indicates no optional Collab Server is attached.
	// Local Solo/Pro workflows remain 100% unrestricted when this is returned.
	ErrEnterpriseNotConnected = coreclient.ErrNotConnected
)

// SignOffDigestBundle holds computed SHA-256 digests for a frozen STEP + TDP bundle (#157).
type SignOffDigestBundle = coreclient.SignOffDigestBundle

func (c *Controller) enterpriseClient() *coreclient.EnterpriseClient {
	if c == nil || c.ServerClient == nil || c.ServerClient.Client == nil {
		return nil
	}
	return coreclient.NewEnterpriseClient(c.ServerClient.Client, coreclient.WithProjectIDResolver(c.EnterpriseProjectID))
}

// EnterpriseAvailable reports whether an optional Collab Server client is attached.
func (c *Controller) EnterpriseAvailable() bool {
	return c.enterpriseClient().Available()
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

func (c *Controller) GetProjectGovernance(ctx context.Context, projectID string) (*coresrv.ProjectGovernanceConfig, error) {
	return c.enterpriseClient().GetProjectGovernance(ctx, projectID)
}

func (c *Controller) SetProjectGovernance(ctx context.Context, projectID string, protectedMain bool) (*coresrv.ProjectGovernanceConfig, error) {
	return c.enterpriseClient().SetProjectGovernance(ctx, projectID, protectedMain)
}

func (c *Controller) ListReviews(ctx context.Context, projectID, statusFilter string) ([]coresrv.ReviewRequest, error) {
	return c.enterpriseClient().ListReviews(ctx, projectID, statusFilter)
}

func (c *Controller) CreateReview(ctx context.Context, projectID string, req coresrv.CreateReviewRequestInput) (*coresrv.ReviewRequest, error) {
	return c.enterpriseClient().CreateReview(ctx, projectID, req)
}

func (c *Controller) DecideReview(ctx context.Context, projectID, reviewID string, req coresrv.ReviewDecisionInput) (*coresrv.ReviewRequest, error) {
	return c.enterpriseClient().DecideReview(ctx, projectID, reviewID, req)
}

func (c *Controller) MergeApprovedReview(ctx context.Context, projectID, reviewID string) (*coresrv.ReviewRequest, error) {
	return c.enterpriseClient().MergeApprovedReview(ctx, projectID, reviewID)
}

func (c *Controller) FetchAuditLog(ctx context.Context, format, projectID string) ([]byte, *coresrv.AuditExportEnvelope, bool, error) {
	return c.enterpriseClient().FetchAuditLog(ctx, format, projectID)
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

func ComputeSignOffDigestsFromBytes(projectID, revision string, stepBytes, tdpBytes []byte) *SignOffDigestBundle {
	return coreclient.ComputeSignOffDigestsFromBytes(projectID, revision, stepBytes, tdpBytes)
}

func (c *Controller) RecordDesignSignOff(ctx context.Context, projectID string, env coresrv.DesignSignOffEnvelope) (*coresrv.DesignSignOffEnvelope, error) {
	return c.enterpriseClient().RecordDesignSignOff(ctx, projectID, env)
}

func (c *Controller) ListDesignSignOffs(ctx context.Context, projectID string) ([]coresrv.DesignSignOffEnvelope, error) {
	return c.enterpriseClient().ListDesignSignOffs(ctx, projectID)
}

func SignDesignBundleLocal(priv ed25519.PrivateKey, in coresrv.SignDesignBundleInput) (coresrv.DesignSignOffEnvelope, error) {
	return coreclient.SignDesignBundleLocal(priv, in)
}

func VerifyDesignSignOffLocal(env coresrv.DesignSignOffEnvelope, expectedStepSHA, expectedTDPSHA string, trustedPub ed25519.PublicKey) error {
	return coreclient.VerifyDesignSignOffLocal(env, expectedStepSHA, expectedTDPSHA, trustedPub)
}

func (c *Controller) ListOrgLibraryItems(ctx context.Context, category coresrv.LibraryCategory) ([]coresrv.OrgLibraryEntry, error) {
	return c.enterpriseClient().ListOrgLibraryItems(ctx, category)
}

func (c *Controller) FetchOrgLibraryItem(ctx context.Context, category coresrv.LibraryCategory, slug, version string) (*coresrv.OrgLibraryEntry, error) {
	return c.enterpriseClient().FetchOrgLibraryItem(ctx, category, slug, version)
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
