// Package trace implements the Trace -> Aperture Avionics & Wire-Harness
// Co-Design Bridge (#155): validated .np-board / Trace export bundle ingestion,
// optional PCB STEP AP214/AP242 bounding-envelope union, Aperture HardwareItem /
// MountedBoard / MassItem mapping, airframe mass/CG/thermal rollup, and 3D bay
// containment, mounting clearance, and thermal cooling margin checks.
package trace

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/busbridge"
	cadimport "github.com/NullPunktsystems/Aperture/pkg/cad/import"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/mass"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	corehw "github.com/NullPunktsystems/Gongjang-core/pkg/hardware"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/mechatronics"
	"github.com/NullPunktsystems/Gongjang-core/pkg/safeio"
)

const (
	MaxBoardPayloadBytes    = 8 << 20 // 8 MiB JSON safety cap
	MaxBoardDimensionMM     = 5000.0  // 5 m sanity ceiling
	DefaultStandoffMM       = 8.0
	DefaultMinBayClearanceM = 0.005 // 5 mm minimum airframe/bay wall clearance
	DefaultMinHoleEdgeMM    = 1.0   // 1 mm minimum PCB copper/FR4 edge margin past hole radius
	DefaultAmbientTempC     = 35.0
	standoffMassPerMMGrams  = 0.15 // ~1.2 g for an 8 mm M3 hex standoff + screw
	defaultBoardCatalogID   = "np_board_fc_h7"
	defaultHarnessCatalogID = "payload_pod_standard"
)

// MountSpec configures 3D placement of an imported PCB inside an Aperture airframe bay.
type MountSpec struct {
	InstanceID  string      `json:"instance_id,omitempty"`
	BayID       string      `json:"bay_id,omitempty"`
	PositionCAD math3d.Vec3 `json:"position_cad_m"`         // Board geometric center in aircraft CAD meters (+X aft, +Y right, +Z up)
	RotationDeg math3d.Vec3 `json:"rotation_deg,omitempty"` // Euler XYZ (Roll, Pitch, Yaw) in degrees
	StandoffMM  float64     `json:"standoff_mm,omitempty"`  // Standoff height below PCB bottom face (mm)
}

// TraceExportBundle represents a full Trace -> Aperture co-design bundle JSON.
// Raw .np-board JSON files (mechatronics.BoardPackage) are also accepted directly.
type TraceExportBundle struct {
	Schema           string                            `json:"schema,omitempty"`
	Board            *mechatronics.BoardPackage        `json:"board,omitempty"`
	KeepOutHeightMM  float64                           `json:"keep_out_height_mm,omitempty"`
	ComponentMassKg  *float64                          `json:"component_mass_kg,omitempty"`
	LocalCGMM        *math3d.Vec3                      `json:"local_cg_mm,omitempty"`
	SteadyThermalW   *float64                          `json:"steady_thermal_w,omitempty"`
	PeakThermalW     *float64                          `json:"peak_thermal_w,omitempty"`
	SteadyRailLoadsA map[string]float64                `json:"steady_rail_loads_a,omitempty"`
	PeakRailLoadsA   map[string]float64                `json:"peak_rail_loads_a,omitempty"`
	Mount            *MountSpec                        `json:"mount,omitempty"`
	Harness          *busbridge.AirframeHarnessPayload `json:"harness,omitempty"`
}

// BayCoolingAndEnvelope configures host avionics bay geometric keep-in bounds,
// mounting clearances, and thermal cooling limits for co-design verification.
type BayCoolingAndEnvelope struct {
	BayID                  string             `json:"bay_id,omitempty"`
	BayBoundsCAD           *cadimport.Bounds3 `json:"bay_bounds_cad,omitempty"` // Optional explicit rectangular Keep-In bay (SI meters)
	MinClearanceM          float64            `json:"min_clearance_m,omitempty"`
	MinHoleEdgeClearanceMM float64            `json:"min_hole_edge_clearance_mm,omitempty"`
	BayCoolingLimitW       float64            `json:"bay_cooling_limit_w,omitempty"` // Max allowable bay heat dissipation (Watts); <= 0 skips thermal cap check
	AmbientTempC           float64            `json:"ambient_temp_c,omitempty"`
	UseSteadyForCooling    bool               `json:"use_steady_for_cooling,omitempty"` // Default false checks PeakThermalW against BayCoolingLimitW
}

// ImportOptions configures .np-board / Trace export bundle + optional PCB STEP ingestion.
type ImportOptions struct {
	Mount      MountSpec                         `json:"mount"`
	Bay        BayCoolingAndEnvelope             `json:"bay"`
	Harness    *busbridge.AirframeHarnessPayload `json:"harness,omitempty"`
	STEPBytes  []byte                            `json:"-"`
	STEPPath   string                            `json:"step_path,omitempty"`
	ExistingHW *hardware.HardwareLayout          `json:"-"`
}

// HarnessSummary aggregates wire-harness mass, bundle diameter, and 3D CG metrics.
type HarnessSummary struct {
	SystemID            string            `json:"system_id,omitempty"`
	BundleCount         int               `json:"bundle_count"`
	TotalLengthM        float64           `json:"total_length_m"`
	TotalMassKg         float64           `json:"total_mass_kg"`
	MaxBundleDiameterMM float64           `json:"max_bundle_diameter_mm"`
	AircraftCGCAD       math3d.Vec3       `json:"aircraft_cg_cad_m"`
	BoundsCAD           cadimport.Bounds3 `json:"bounds_cad_m"`
	HasWaypoints        bool              `json:"has_waypoints"`
}

// ImportedAvionicsAssembly holds the validated PCB, STEP envelope, standoffs,
// wire harness, and mapped Aperture HardwareItem / MassItem representations.
type ImportedAvionicsAssembly struct {
	Board               mechatronics.BoardPackage       `json:"board"`
	Mounted             mechatronics.MountedBoard       `json:"mounted"`
	Standoffs           []mechatronics.FastenerInstance `json:"standoffs"`
	STEPEnvelope        *cadimport.ReferenceEnvelope    `json:"step_envelope,omitempty"`
	EffectiveLengthMM   float64                         `json:"effective_length_mm"`
	EffectiveWidthMM    float64                         `json:"effective_width_mm"`
	EffectiveHeightMM   float64                         `json:"effective_height_mm"`
	KeepOutHeightMM     float64                         `json:"keep_out_height_mm"`
	BoardMassKg         float64                         `json:"board_mass_kg"`
	StandoffMassKg      float64                         `json:"standoff_mass_kg"`
	HarnessMassKg       float64                         `json:"harness_mass_kg"`
	TotalAddedMassKg    float64                         `json:"total_added_mass_kg"`
	LocalCGM            math3d.Vec3                     `json:"local_cg_m"`
	BoardAircraftCGCAD  math3d.Vec3                     `json:"board_aircraft_cg_cad_m"`
	CombinedAircraftCG  math3d.Vec3                     `json:"combined_aircraft_cg_cad_m"`
	SteadyPowerDrawW    float64                         `json:"steady_power_draw_w"`
	PeakPowerDrawW      float64                         `json:"peak_power_draw_w"`
	SteadyThermalW      float64                         `json:"steady_thermal_w"`
	PeakThermalW        float64                         `json:"peak_thermal_w"`
	Harness             HarnessSummary                  `json:"harness"`
	BoardHardwareItem   hardware.HardwareItem           `json:"board_hardware_item"`
	HarnessHardwareItem *hardware.HardwareItem          `json:"harness_hardware_item,omitempty"`
	MassItems           []model.MassItem                `json:"mass_items"`
}

// validateCleanFilePath strictly rejects empty paths, NUL/control bytes, ".." traversal
// segments, and symlink ancestors before any filesystem access.
func validateCleanFilePath(path string) (string, error) {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return "", errors.New("trace bridge: empty file path")
	}
	if strings.ContainsAny(trimmed, "\x00\r\n") {
		return "", errors.New("trace bridge: control character in file path")
	}
	slashNorm := strings.ReplaceAll(trimmed, "\\", "/")
	for _, seg := range strings.Split(slashNorm, "/") {
		if seg == ".." {
			return "", fmt.Errorf("trace bridge: path traversal '..' rejected in %q", path)
		}
	}
	if err := safeio.ValidateSafePath(trimmed); err != nil {
		return "", fmt.Errorf("trace bridge: unsafe path %q: %w", path, err)
	}
	clean := filepath.Clean(trimmed)
	if err := safeio.RejectSymlinkAncestors(clean); err != nil {
		return "", fmt.Errorf("trace bridge: symlink rejected for %q: %w", clean, err)
	}
	return clean, nil
}

// ImportBoardFile safely reads a .np-board or Trace export bundle JSON file (and
// optional STEP file in opts.STEPPath) with strict path-traversal & size guards.
func ImportBoardFile(boardPath string, opts ImportOptions) (*ImportedAvionicsAssembly, error) {
	cleanPath, err := validateCleanFilePath(boardPath)
	if err != nil {
		return nil, err
	}
	data, err := safeio.ReadFileBounded(cleanPath, MaxBoardPayloadBytes)
	if err != nil {
		return nil, fmt.Errorf("trace bridge: read %q: %w", cleanPath, err)
	}
	return ImportBoardBytes(data, opts)
}

// ImportBoardBytes parses and validates a .np-board JSON or TraceExportBundle JSON
// payload (plus optional PCB STEP AP214/AP242 geometry) into an ImportedAvionicsAssembly.
func ImportBoardBytes(jsonBytes []byte, opts ImportOptions) (*ImportedAvionicsAssembly, error) {
	if len(bytes.TrimSpace(jsonBytes)) == 0 {
		return nil, errors.New("trace bridge: empty .np-board JSON payload")
	}
	if len(jsonBytes) > MaxBoardPayloadBytes {
		return nil, fmt.Errorf("trace bridge: JSON payload %d exceeds %d byte cap", len(jsonBytes), MaxBoardPayloadBytes)
	}
	if hasLiteralNonFiniteToken(jsonBytes) {
		return nil, errors.New("trace bridge: non-finite token (NaN/Inf) in JSON payload")
	}

	bundle, bp, err := decodeBoardOrBundle(jsonBytes)
	if err != nil {
		return nil, err
	}
	if err := validateBoardPackage(&bp); err != nil {
		return nil, err
	}

	keepOutMM := bp.ComponentMaxHeightMM
	if bundle.KeepOutHeightMM != 0 {
		if !isFiniteNonNeg(bundle.KeepOutHeightMM) || bundle.KeepOutHeightMM > MaxBoardDimensionMM {
			return nil, fmt.Errorf("trace bridge: invalid keep_out_height_mm %v", bundle.KeepOutHeightMM)
		}
		if bundle.KeepOutHeightMM > keepOutMM {
			keepOutMM = bundle.KeepOutHeightMM
		}
	}

	boardMassKg := bp.MassG * 1e-3
	if bundle.ComponentMassKg != nil {
		if !isFiniteNonNeg(*bundle.ComponentMassKg) || *bundle.ComponentMassKg > 1e4 {
			return nil, fmt.Errorf("trace bridge: invalid component_mass_kg %v", *bundle.ComponentMassKg)
		}
		boardMassKg = *bundle.ComponentMassKg
		bp.MassG = boardMassKg * 1000.0
	}

	mount := opts.Mount
	if bundle.Mount != nil && mount == (MountSpec{}) {
		mount = *bundle.Mount
	}
	if err := validateMountSpec(&mount, bp.ID); err != nil {
		return nil, err
	}

	// Optional PCB STEP AP214/AP242 envelope import.
	var stepEnv *cadimport.ReferenceEnvelope
	if len(opts.STEPBytes) > 0 {
		stepEnv, err = cadimport.ImportSTEPReferenceBytes(opts.STEPBytes, cadimport.ImportOptions{
			ID:   bp.ID + "_step",
			Name: bp.Name + " STEP Envelope",
			Kind: cadimport.EnvelopeKeepOut,
		})
		if err != nil {
			return nil, fmt.Errorf("trace bridge: import PCB STEP bytes: %w", err)
		}
	} else if strings.TrimSpace(opts.STEPPath) != "" {
		cleanSTEP, err := validateCleanFilePath(opts.STEPPath)
		if err != nil {
			return nil, err
		}
		stepEnv, err = cadimport.ImportReferenceFile(cleanSTEP, cadimport.ImportOptions{
			ID:   bp.ID + "_step",
			Name: bp.Name + " STEP Envelope",
			Kind: cadimport.EnvelopeKeepOut,
		})
		if err != nil {
			return nil, fmt.Errorf("trace bridge: import PCB STEP file: %w", err)
		}
	}

	effLenMM := bp.LengthMM
	effWidMM := bp.WidthMM
	effHgtMM := bp.ThicknessMM + keepOutMM + mount.StandoffMM
	if stepEnv != nil {
		stepDimsM := stepEnv.Bounds.Dimensions()
		effLenMM = math.Max(effLenMM, stepDimsM.X*1000.0)
		effWidMM = math.Max(effWidMM, stepDimsM.Y*1000.0)
		effHgtMM = math.Max(effHgtMM, stepDimsM.Z*1000.0+mount.StandoffMM)
	}

	// Local CG in meters relative to board geometric center on PCB midplane.
	localCGM := math3d.Vec3{
		X: 0,
		Y: 0,
		Z: 0.5 * (bp.ThicknessMM + keepOutMM) * 1e-3,
	}
	if bundle.LocalCGMM != nil {
		if !bundle.LocalCGMM.IsFinite() {
			return nil, errors.New("trace bridge: non-finite local_cg_mm")
		}
		if math.Abs(bundle.LocalCGMM.X) > effLenMM || math.Abs(bundle.LocalCGMM.Y) > effWidMM || math.Abs(bundle.LocalCGMM.Z) > effHgtMM*2 {
			return nil, fmt.Errorf("trace bridge: local_cg_mm %+v lies unreasonably outside board dimensions", *bundle.LocalCGMM)
		}
		localCGM = bundle.LocalCGMM.Scale(1e-3)
	}
	rotLocalCG := corehw.RotatePointEulerDeg(localCGM, mount.RotationDeg)
	boardAircraftCG := mount.PositionCAD.Add(rotLocalCG)

	mb := mechatronics.MountedBoard{
		InstanceID:  mount.InstanceID,
		ParentID:    mount.BayID,
		PositionCAD: mount.PositionCAD,
		StandoffMM:  mount.StandoffMM,
		Board:       bp,
	}
	standoffs := mb.GenerateStandoffFasteners()
	standoffMassKg := float64(len(standoffs)) * (mount.StandoffMM * standoffMassPerMMGrams) * 1e-3

	// Electrical power & steady/peak thermal dissipation rollup.
	steadyPowerW, peakPowerW, steadyThermW, peakThermW, err := computePowerAndThermal(&bp, bundle)
	if err != nil {
		return nil, err
	}

	// Wire-harness co-design payload validation & rollup.
	harnessPayload := opts.Harness
	if harnessPayload == nil {
		harnessPayload = bundle.Harness
	}
	harnessSum, err := summarizeAndValidateHarness(harnessPayload, mount.PositionCAD)
	if err != nil {
		return nil, err
	}

	totalBoardWithStandoffsKg := boardMassKg + standoffMassKg
	totalAddedMassKg := totalBoardWithStandoffsKg + harnessSum.TotalMassKg
	combinedCG := boardAircraftCG
	if totalAddedMassKg > 1e-9 && harnessSum.TotalMassKg > 0 {
		combinedCG = boardAircraftCG.Scale(totalBoardWithStandoffsKg / totalAddedMassKg).
			Add(harnessSum.AircraftCGCAD.Scale(harnessSum.TotalMassKg / totalAddedMassKg))
	}

	// Build Aperture HardwareItem centered vertically on the full [Z - Standoff, Z + Thickness + KeepOut] prism.
	zBottomOffsetM := -mount.StandoffMM * 1e-3
	zTopOffsetM := (effHgtMM - mount.StandoffMM) * 1e-3
	boxCenterLocal := math3d.Vec3{X: 0, Y: 0, Z: 0.5 * (zBottomOffsetM + zTopOffsetM)}
	boxCenterCAD := mount.PositionCAD.Add(corehw.RotatePointEulerDeg(boxCenterLocal, mount.RotationDeg))

	boardHW := hardware.HardwareItem{
		ID:           mount.InstanceID,
		CatalogID:    defaultBoardCatalogID,
		Name:         nonEmptyStr(bp.Name, bp.ID),
		Category:     hardware.CategoryAvionics,
		Mount:        hardware.MountInternal,
		PositionCAD:  boxCenterCAD,
		RotationDeg:  mount.RotationDeg,
		LengthM:      effLenMM * 1e-3,
		WidthM:       effWidMM * 1e-3,
		HeightM:      effHgtMM * 1e-3,
		DryMassKg:    totalBoardWithStandoffsKg,
		PowerDrawKW:  peakPowerW * 1e-3,
		HeatRejectKW: peakThermW * 1e-3,
	}

	massItems := []model.MassItem{
		{
			ID:       mount.InstanceID,
			Name:     nonEmptyStr(bp.Name, bp.ID),
			Category: "systems",
			MassKg:   totalBoardWithStandoffsKg,
			CGCAD:    boardAircraftCG,
		},
	}

	var harnessHW *hardware.HardwareItem
	if harnessSum.BundleCount > 0 || harnessSum.TotalMassKg > 0 {
		hID := nonEmptyStr(harnessSum.SystemID, mount.InstanceID+"_harness")
		dM := math.Max(0.004, harnessSum.MaxBundleDiameterMM*1e-3)
		hwItem := hardware.HardwareItem{
			ID:          hID,
			CatalogID:   defaultHarnessCatalogID,
			Name:        "Wire Harness (" + hID + ")",
			Category:    hardware.CategoryAvionics,
			Mount:       hardware.MountInternal,
			PositionCAD: harnessSum.AircraftCGCAD,
			LengthM:     math.Max(dM, 0.04),
			WidthM:      dM,
			HeightM:     dM,
			DryMassKg:   harnessSum.TotalMassKg,
		}
		harnessHW = &hwItem
		if harnessSum.TotalMassKg > 0 {
			massItems = append(massItems, model.MassItem{
				ID:       hID,
				Name:     hwItem.Name,
				Category: "systems",
				MassKg:   harnessSum.TotalMassKg,
				CGCAD:    harnessSum.AircraftCGCAD,
			})
		}
	}

	return &ImportedAvionicsAssembly{
		Board:               bp,
		Mounted:             mb,
		Standoffs:           standoffs,
		STEPEnvelope:        stepEnv,
		EffectiveLengthMM:   effLenMM,
		EffectiveWidthMM:    effWidMM,
		EffectiveHeightMM:   effHgtMM,
		KeepOutHeightMM:     keepOutMM,
		BoardMassKg:         boardMassKg,
		StandoffMassKg:      standoffMassKg,
		HarnessMassKg:       harnessSum.TotalMassKg,
		TotalAddedMassKg:    totalAddedMassKg,
		LocalCGM:            localCGM,
		BoardAircraftCGCAD:  boardAircraftCG,
		CombinedAircraftCG:  combinedCG,
		SteadyPowerDrawW:    steadyPowerW,
		PeakPowerDrawW:      peakPowerW,
		SteadyThermalW:      steadyThermW,
		PeakThermalW:        peakThermW,
		Harness:             harnessSum,
		BoardHardwareItem:   boardHW,
		HarnessHardwareItem: harnessHW,
		MassItems:           massItems,
	}, nil
}

// ApplyToHardwareLayout returns a Copy-on-Write HardwareLayout upserting the
// imported PCB (and wire harness item when present) by ID.
func (a *ImportedAvionicsAssembly) ApplyToHardwareLayout(base *hardware.HardwareLayout) *hardware.HardwareLayout {
	out := &hardware.HardwareLayout{FuelFraction: 1.0}
	if base != nil {
		out.FuelFraction = base.FuelFraction
		out.Items = make([]hardware.HardwareItem, len(base.Items))
		copy(out.Items, base.Items)
	}
	if a == nil {
		return out
	}
	upsertHW := func(item hardware.HardwareItem) {
		for i := range out.Items {
			if out.Items[i].ID == item.ID {
				out.Items[i] = item
				return
			}
		}
		out.Items = append(out.Items, item)
	}
	upsertHW(a.BoardHardwareItem)
	if a.HarnessHardwareItem != nil {
		upsertHW(*a.HarnessHardwareItem)
	}
	return out
}

func decodeBoardOrBundle(raw []byte) (TraceExportBundle, mechatronics.BoardPackage, error) {
	var bundle TraceExportBundle
	if err := json.Unmarshal(raw, &bundle); err != nil {
		return TraceExportBundle{}, mechatronics.BoardPackage{}, fmt.Errorf("trace bridge: parse JSON: %w", err)
	}
	if bundle.Board != nil && strings.TrimSpace(bundle.Board.ID) != "" {
		return bundle, *bundle.Board, nil
	}
	var bp mechatronics.BoardPackage
	if err := json.Unmarshal(raw, &bp); err != nil {
		return TraceExportBundle{}, mechatronics.BoardPackage{}, fmt.Errorf("trace bridge: parse .np-board JSON: %w", err)
	}
	return bundle, bp, nil
}

func hasLiteralNonFiniteToken(raw []byte) bool {
	// Reject unquoted or stringified NaN / Infinity tokens anywhere in numeric fields.
	lower := bytes.ToLower(raw)
	for _, bad := range [][]byte{[]byte(":nan"), []byte(": nan"), []byte(":inf"), []byte(": inf"), []byte(":-inf"), []byte(": -inf")} {
		if bytes.Contains(lower, bad) {
			return true
		}
	}
	return false
}

func validateBoardPackage(bp *mechatronics.BoardPackage) error {
	if bp == nil {
		return errors.New("trace bridge: nil BoardPackage")
	}
	id := strings.TrimSpace(bp.ID)
	if id == "" {
		return errors.New("trace bridge: board id is required")
	}
	if strings.Contains(id, "..") || strings.ContainsAny(id, "/\\\x00") {
		return fmt.Errorf("trace bridge: unsafe board id %q", bp.ID)
	}
	bp.ID = id

	if !isFinitePos(bp.LengthMM) || bp.LengthMM > MaxBoardDimensionMM {
		return fmt.Errorf("trace bridge: board %q length_mm must be in (0, %g], got %v", id, MaxBoardDimensionMM, bp.LengthMM)
	}
	if !isFinitePos(bp.WidthMM) || bp.WidthMM > MaxBoardDimensionMM {
		return fmt.Errorf("trace bridge: board %q width_mm must be in (0, %g], got %v", id, MaxBoardDimensionMM, bp.WidthMM)
	}
	if !isFinitePos(bp.ThicknessMM) || bp.ThicknessMM > 200.0 {
		return fmt.Errorf("trace bridge: board %q thickness_mm must be in (0, 200], got %v", id, bp.ThicknessMM)
	}
	if !isFiniteNonNeg(bp.ComponentMaxHeightMM) || bp.ComponentMaxHeightMM > MaxBoardDimensionMM {
		return fmt.Errorf("trace bridge: board %q component_max_height_mm must be >= 0, got %v", id, bp.ComponentMaxHeightMM)
	}
	if !isFiniteNonNeg(bp.MassG) || bp.MassG > 1e7 {
		return fmt.Errorf("trace bridge: board %q mass_g must be finite and >= 0, got %v", id, bp.MassG)
	}

	for i, h := range bp.MountingHoles {
		if !isFinite(h.LocalXMM) || !isFinite(h.LocalYMM) || !isFinitePos(h.DrillDiaMM) {
			return fmt.Errorf("trace bridge: board %q mounting_holes[%d] has non-finite or non-positive geometry", id, i)
		}
	}
	for i, r := range bp.PowerRails {
		if strings.TrimSpace(r.Name) == "" {
			return fmt.Errorf("trace bridge: board %q power_rails[%d] missing name", id, i)
		}
		if !isFinitePos(r.NominalVoltV) || !isFiniteNonNeg(r.MaxCurrentA) ||
			!isFiniteNonNeg(r.SeriesOhm) || !isFiniteNonNeg(r.BrownoutVoltV) {
			return fmt.Errorf("trace bridge: board %q power_rails[%d] (%s) has invalid electrical parameters", id, i, r.Name)
		}
	}
	for i, n := range bp.ThermalNodes {
		if !isFiniteNonNeg(n.QuiescentW) || !isFiniteNonNeg(n.RdsOnOhm) ||
			!isFiniteNonNeg(n.ThermalRJaCW) || !isFinite(n.MaxJunctionC) || n.MaxJunctionC <= -273.15 {
			return fmt.Errorf("trace bridge: board %q thermal_nodes[%d] (%s) has invalid thermal parameters", id, i, n.ID)
		}
	}
	return nil
}

func validateMountSpec(m *MountSpec, boardID string) error {
	if !m.PositionCAD.IsFinite() || !m.RotationDeg.IsFinite() {
		return errors.New("trace bridge: non-finite mount position_cad_m or rotation_deg")
	}
	if math.IsNaN(m.StandoffMM) || math.IsInf(m.StandoffMM, 0) || m.StandoffMM < 0 || m.StandoffMM > 500.0 {
		return fmt.Errorf("trace bridge: invalid standoff_mm %v", m.StandoffMM)
	}
	if m.StandoffMM == 0 {
		m.StandoffMM = DefaultStandoffMM
	}
	if strings.TrimSpace(m.InstanceID) == "" {
		m.InstanceID = "avionics_" + boardID
	}
	if strings.Contains(m.InstanceID, "..") || strings.ContainsAny(m.InstanceID, "/\\\x00") {
		return fmt.Errorf("trace bridge: invalid mount instance_id %q", m.InstanceID)
	}
	if strings.TrimSpace(m.BayID) == "" {
		m.BayID = "avionics_bay_fwd"
	}
	return nil
}

func computePowerAndThermal(bp *mechatronics.BoardPackage, bundle TraceExportBundle) (steadyP, peakP, steadyTh, peakTh float64, err error) {
	steadyLoads := make(map[string]float64, len(bp.PowerRails))
	peakLoads := make(map[string]float64, len(bp.PowerRails))
	for _, r := range bp.PowerRails {
		steadyLoads[r.Name] = 0.35 * r.MaxCurrentA
		peakLoads[r.Name] = r.MaxCurrentA
	}
	for k, v := range bundle.SteadyRailLoadsA {
		if !isFiniteNonNeg(v) {
			return 0, 0, 0, 0, fmt.Errorf("trace bridge: invalid steady rail load for %q: %v", k, v)
		}
		steadyLoads[k] = v
	}
	for k, v := range bundle.PeakRailLoadsA {
		if !isFiniteNonNeg(v) {
			return 0, 0, 0, 0, fmt.Errorf("trace bridge: invalid peak rail load for %q: %v", k, v)
		}
		peakLoads[k] = v
	}

	for _, r := range bp.PowerRails {
		is := steadyLoads[r.Name]
		ip := peakLoads[r.Name]
		steadyP += r.NominalVoltV * is
		peakP += r.NominalVoltV * ip
		steadyTh += is * is * r.SeriesOhm
		peakTh += ip * ip * r.SeriesOhm
	}
	for _, n := range bp.ThermalNodes {
		is := steadyLoads[n.RailName]
		ip := peakLoads[n.RailName]
		qSteady := n.QuiescentW + is*is*n.RdsOnOhm
		qPeak := n.QuiescentW + ip*ip*n.RdsOnOhm
		steadyTh += qSteady
		peakTh += qPeak
		if len(bp.PowerRails) == 0 {
			steadyP += qSteady
			peakP += qPeak
		}
	}

	if bundle.SteadyThermalW != nil {
		if !isFiniteNonNeg(*bundle.SteadyThermalW) {
			return 0, 0, 0, 0, fmt.Errorf("trace bridge: invalid steady_thermal_w %v", *bundle.SteadyThermalW)
		}
		steadyTh = *bundle.SteadyThermalW
		if steadyP < steadyTh {
			steadyP = steadyTh
		}
	}
	if bundle.PeakThermalW != nil {
		if !isFiniteNonNeg(*bundle.PeakThermalW) {
			return 0, 0, 0, 0, fmt.Errorf("trace bridge: invalid peak_thermal_w %v", *bundle.PeakThermalW)
		}
		peakTh = *bundle.PeakThermalW
		if peakP < peakTh {
			peakP = peakTh
		}
	}
	if peakTh < steadyTh {
		peakTh = steadyTh
	}
	if peakP < steadyP {
		peakP = steadyP
	}
	return steadyP, peakP, steadyTh, peakTh, nil
}

func summarizeAndValidateHarness(hp *busbridge.AirframeHarnessPayload, defaultCG math3d.Vec3) (HarnessSummary, error) {
	sum := HarnessSummary{
		AircraftCGCAD: defaultCG,
		BoundsCAD:     cadimport.Bounds3{Min: defaultCG, Max: defaultCG},
	}
	if hp == nil {
		return sum, nil
	}
	if !isFiniteNonNeg(hp.TotalHarnessMassG) || !isFiniteNonNeg(hp.TotalSystemMassG) {
		return sum, errors.New("trace bridge: negative or non-finite total_harness_mass_g")
	}
	sum.SystemID = strings.TrimSpace(hp.SystemID)
	if strings.Contains(sum.SystemID, "..") {
		return sum, fmt.Errorf("trace bridge: unsafe harness system_id %q", sum.SystemID)
	}

	var bundleMassSumG float64
	var weightedCG math3d.Vec3
	var totalWeight float64
	firstPt := true

	expandPt := func(pM math3d.Vec3) {
		if firstPt {
			sum.BoundsCAD = cadimport.Bounds3{Min: pM, Max: pM}
			firstPt = false
			sum.HasWaypoints = true
			return
		}
		sum.BoundsCAD.Min.X = math.Min(sum.BoundsCAD.Min.X, pM.X)
		sum.BoundsCAD.Min.Y = math.Min(sum.BoundsCAD.Min.Y, pM.Y)
		sum.BoundsCAD.Min.Z = math.Min(sum.BoundsCAD.Min.Z, pM.Z)
		sum.BoundsCAD.Max.X = math.Max(sum.BoundsCAD.Max.X, pM.X)
		sum.BoundsCAD.Max.Y = math.Max(sum.BoundsCAD.Max.Y, pM.Y)
		sum.BoundsCAD.Max.Z = math.Max(sum.BoundsCAD.Max.Z, pM.Z)
	}

	for i, b := range hp.Bundles {
		if !isFiniteNonNeg(b.MassG) || !isFinitePos(b.OuterDiameterMM) ||
			!isFiniteNonNeg(b.LengthMM) || !isFiniteNonNeg(b.MinBendRadiusMM) {
			return sum, fmt.Errorf("trace bridge: harness bundle[%d] (%s) has negative or non-finite mass/diameter/length", i, b.BundleID)
		}
		sum.BundleCount++
		bundleMassSumG += b.MassG
		sum.TotalLengthM += b.LengthMM * 1e-3
		if b.OuterDiameterMM > sum.MaxBundleDiameterMM {
			sum.MaxBundleDiameterMM = b.OuterDiameterMM
		}

		var bCentroid math3d.Vec3
		if len(b.Waypoints3D) > 0 {
			for j, wp := range b.Waypoints3D {
				if !isFinite(wp.X) || !isFinite(wp.Y) || !isFinite(wp.Z) {
					return sum, fmt.Errorf("trace bridge: harness bundle[%d] waypoint[%d] is non-finite", i, j)
				}
				pM := math3d.Vec3{X: wp.X * 1e-3, Y: wp.Y * 1e-3, Z: wp.Z * 1e-3}
				expandPt(pM)
				bCentroid = bCentroid.Add(pM)
			}
			bCentroid = bCentroid.Scale(1.0 / float64(len(b.Waypoints3D)))
		} else {
			bCentroid = defaultCG
		}
		w := math.Max(1e-3, b.MassG)
		weightedCG = weightedCG.Add(bCentroid.Scale(w))
		totalWeight += w
	}

	massG := bundleMassSumG
	if hp.TotalHarnessMassG > massG {
		massG = hp.TotalHarnessMassG
	}
	sum.TotalMassKg = massG * 1e-3
	if totalWeight > 0 {
		sum.AircraftCGCAD = weightedCG.Scale(1.0 / totalWeight)
	}
	return sum, nil
}

// ComputeAirframeRollupDelta evaluates unified airframe mass and CG before and
// after installing the imported avionics assembly.
func ComputeAirframeRollupDelta(
	ac *model.AircraftModel,
	baseHW *hardware.HardwareLayout,
	asm *ImportedAvionicsAssembly,
) (baseMassKg, updatedMassKg float64, baseCG, updatedCG math3d.Vec3, updatedAC *model.AircraftModel, updatedHW *hardware.HardwareLayout, err error) {
	if ac == nil || asm == nil {
		return 0, 0, math3d.Vec3{}, math3d.Vec3{}, nil, nil, errors.New("trace bridge: aircraft model and imported assembly must be non-nil")
	}
	baseRoll := mass.BuildUnifiedMassRollup(ac, baseHW, mass.RollupOptions{
		OML: mass.OMLMassOptions{IncludeDefaultAutoShell: true},
	})

	updatedAC, err = ac.Clone()
	if err != nil {
		return 0, 0, math3d.Vec3{}, math3d.Vec3{}, nil, nil, err
	}
	updatedHW = asm.ApplyToHardwareLayout(baseHW)
	if err := updatedAC.Finalize(); err != nil {
		return 0, 0, math3d.Vec3{}, math3d.Vec3{}, nil, nil, err
	}

	updRoll := mass.BuildUnifiedMassRollup(updatedAC, updatedHW, mass.RollupOptions{
		OML: mass.OMLMassOptions{IncludeDefaultAutoShell: true},
	})
	return baseRoll.SAWE.TotalMassKg, updRoll.SAWE.TotalMassKg, baseRoll.SAWE.CGCAD, updRoll.SAWE.CGCAD, updatedAC, updatedHW, nil
}

func nonEmptyStr(s, fallback string) string {
	if t := strings.TrimSpace(s); t != "" {
		return t
	}
	return fallback
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func isFinitePos(v float64) bool {
	return isFinite(v) && v > 0
}

func isFiniteNonNeg(v float64) bool {
	return isFinite(v) && v >= 0
}
