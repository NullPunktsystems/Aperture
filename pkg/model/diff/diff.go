// Package diff implements side-by-side .aperture revision structural diffing,
// exact engineering delta rollups (mass, CG, static margin, cruise CL/CD/L:D,
// wetted area), and 3D ghost overlay mesh/wireframe descriptors (#152).
package diff

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/aero/geombridge"
	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/mass"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	gjscene "github.com/NullPunktsystems/Gongjang-core/pkg/render/scene"
)

const (
	defaultCruiseMach     = 0.50
	defaultCruiseAltM     = 3000.0
	defaultCruiseAlphaDeg = 3.0
	defaultFloatEps       = 1e-6
	maxSnapshotBytes      = 32 << 20 // 32 MiB safety cap
)

// ChangeKind classifies a component-level revision change.
type ChangeKind = gjscene.GhostChangeKind

const (
	ChangeAdded    ChangeKind = gjscene.GhostChangeAdded
	ChangeRemoved  ChangeKind = gjscene.GhostChangeRemoved
	ChangeModified ChangeKind = gjscene.GhostChangeModified
)

// Options configures reference cruise evaluation and hardware layout pairing
// for a baseline-vs-candidate revision comparison.
type Options struct {
	CruiseMach     float64                  `json:"cruise_mach,omitempty"`
	CruiseAltM     float64                  `json:"cruise_alt_m,omitempty"`
	CruiseAlphaDeg float64                  `json:"cruise_alpha_deg,omitempty"`
	FloatTolerance float64                  `json:"float_tolerance,omitempty"`
	HardwareA      *hardware.HardwareLayout `json:"hardware_a,omitempty"`
	HardwareB      *hardware.HardwareLayout `json:"hardware_b,omitempty"`
}

// ParamDelta records a single scalar or string parameter change on a component.
type ParamDelta struct {
	Param         string   `json:"param"`
	Unit          string   `json:"unit,omitempty"`
	Before        string   `json:"before,omitempty"`
	After         string   `json:"after,omitempty"`
	NumericBefore *float64 `json:"numeric_before,omitempty"`
	NumericAfter  *float64 `json:"numeric_after,omitempty"`
	Delta         *float64 `json:"delta,omitempty"`
}

// ComponentChange summarizes added, removed, or modified parameters for one part.
type ComponentChange struct {
	Category string       `json:"category"` // "wing", "fuselage", "tail", "fin", "nacelle", "propulsor", "hardware", "mass_item", "material", "control_surface", "store"
	ID       string       `json:"id"`
	Name     string       `json:"name"`
	Kind     ChangeKind   `json:"kind"`
	Params   []ParamDelta `json:"params,omitempty"`
}

// EngineeringSnapshot holds absolute physical metrics for one revision.
type EngineeringSnapshot struct {
	Revision          model.RevisionID `json:"revision"`
	MassKg            float64          `json:"mass_kg"`
	XCGM              float64          `json:"x_cg_m"`
	YCGM              float64          `json:"y_cg_m"`
	ZCGM              float64          `json:"z_cg_m"`
	XNPM              float64          `json:"x_np_m"`
	StaticMarginFrac  float64          `json:"static_margin_frac"`
	StaticMarginPct   float64          `json:"static_margin_pct_mac"`
	StaticMarginCalib float64          `json:"static_margin_calibers"`
	CL                float64          `json:"cl"`
	CD                float64          `json:"cd"`
	LD                float64          `json:"ld"`
	WettedAreaM2      float64          `json:"wetted_area_m2"`
}

// EngineeringDeltas holds candidate minus baseline (revB - revA) physical deltas.
type EngineeringDeltas struct {
	CruiseMach        float64 `json:"cruise_mach"`
	CruiseAltM        float64 `json:"cruise_alt_m"`
	CruiseAlphaDeg    float64 `json:"cruise_alpha_deg"`
	DMassKg           float64 `json:"d_mass_kg"`
	DXCGM             float64 `json:"d_x_cg_m"`
	DYCGM             float64 `json:"d_y_cg_m"`
	DZCGM             float64 `json:"d_z_cg_m"`
	DStaticMarginFrac float64 `json:"d_static_margin_frac"`
	DStaticMarginPct  float64 `json:"d_static_margin_pct_mac"`
	DStaticMarginCal  float64 `json:"d_static_margin_calibers"`
	DCL               float64 `json:"d_cl"`
	DCD               float64 `json:"d_cd"`
	DLD               float64 `json:"d_ld"`
	DWettedAreaM2     float64 `json:"d_wetted_area_m2"`
}

// DiffReport is the complete revision comparison output ready for UI tables,
// CLI reports, and 3D viewport ghost rendering.
type DiffReport struct {
	BaselineRev  model.RevisionID    `json:"baseline_rev"`
	CandidateRev model.RevisionID    `json:"candidate_rev"`
	Identical    bool                `json:"identical"`
	AddedCount   int                 `json:"added_count"`
	RemovedCount int                 `json:"removed_count"`
	ModifiedCnt  int                 `json:"modified_count"`
	Components   []ComponentChange   `json:"components"`
	Baseline     EngineeringSnapshot `json:"baseline"`
	Candidate    EngineeringSnapshot `json:"candidate"`
	Deltas       EngineeringDeltas   `json:"deltas"`
	Ghost        GhostOverlay        `json:"ghost"`
}

type snapshotEnvelope struct {
	Schema   string                   `json:"schema"`
	Aircraft *model.AircraftModel     `json:"aircraft"`
	Hardware *hardware.HardwareLayout `json:"hardware"`
}

// ParseSnapshotJSON decodes either a standalone AircraftModel JSON snapshot or
// a .aperture ProjectBundle JSON payload containing aircraft + hardware.
func ParseSnapshotJSON(data []byte) (*model.AircraftModel, *hardware.HardwareLayout, error) {
	if len(data) == 0 {
		return nil, nil, errors.New("diff: empty snapshot JSON")
	}
	if len(data) > maxSnapshotBytes {
		return nil, nil, fmt.Errorf("diff: snapshot payload %d exceeds %d byte cap", len(data), maxSnapshotBytes)
	}
	var env snapshotEnvelope
	if err := json.Unmarshal(data, &env); err != nil {
		return nil, nil, fmt.Errorf("diff: invalid snapshot JSON: %w", err)
	}
	if env.Aircraft != nil {
		ac, err := env.Aircraft.Clone()
		if err != nil {
			return nil, nil, err
		}
		if err := ac.Finalize(); err != nil {
			return nil, nil, err
		}
		return ac, env.Hardware, nil
	}
	var ac model.AircraftModel
	if err := json.Unmarshal(data, &ac); err != nil {
		return nil, nil, fmt.Errorf("diff: parse aircraft JSON: %w", err)
	}
	if err := ac.Finalize(); err != nil {
		return nil, nil, err
	}
	return &ac, nil, nil
}

// CompareSnapshotJSON parses two .aperture or AircraftModel JSON snapshots and
// runs a full structural, engineering, and 3D ghost diff.
func CompareSnapshotJSON(ctx context.Context, jsonA, jsonB []byte, opts Options) (*DiffReport, error) {
	acA, hwA, err := ParseSnapshotJSON(jsonA)
	if err != nil {
		return nil, fmt.Errorf("diff baseline: %w", err)
	}
	acB, hwB, err := ParseSnapshotJSON(jsonB)
	if err != nil {
		return nil, fmt.Errorf("diff candidate: %w", err)
	}
	if opts.HardwareA == nil {
		opts.HardwareA = hwA
	}
	if opts.HardwareB == nil {
		opts.HardwareB = hwB
	}
	return CompareModels(ctx, acA, acB, opts)
}

// CompareModels computes the structural parameter diff, exact engineering delta
// rollup, and 3D ghost overlay descriptors between revA (baseline) and revB (candidate).
func CompareModels(ctx context.Context, revA, revB *model.AircraftModel, opts Options) (*DiffReport, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if revA == nil || revB == nil {
		return nil, errors.New("diff: baseline and candidate AircraftModel must be non-nil")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	normOpts, err := normalizeOptions(opts)
	if err != nil {
		return nil, err
	}

	idA, err := revA.ComputeRevision()
	if err != nil {
		return nil, fmt.Errorf("diff: baseline revision: %w", err)
	}
	idB, err := revB.ComputeRevision()
	if err != nil {
		return nil, fmt.Errorf("diff: candidate revision: %w", err)
	}

	changes := diffAllComponents(revA, revB, normOpts.HardwareA, normOpts.HardwareB, normOpts.FloatTolerance)

	snapA, wingsA, fusesA, err := evaluateEngineeringSnapshot(ctx, revA, idA, normOpts.HardwareA, normOpts)
	if err != nil {
		return nil, fmt.Errorf("diff: evaluate baseline: %w", err)
	}
	snapB, wingsB, fusesB, err := evaluateEngineeringSnapshot(ctx, revB, idB, normOpts.HardwareB, normOpts)
	if err != nil {
		return nil, fmt.Errorf("diff: evaluate candidate: %w", err)
	}

	ghost := buildGhostOverlay(revA, revB, normOpts.HardwareA, normOpts.HardwareB, wingsA, fusesA, wingsB, fusesB, changes, normOpts.FloatTolerance)

	added, removed, modified := 0, 0, 0
	for _, c := range changes {
		switch c.Kind {
		case ChangeAdded:
			added++
		case ChangeRemoved:
			removed++
		case ChangeModified:
			modified++
		}
	}

	rep := &DiffReport{
		BaselineRev:  idA,
		CandidateRev: idB,
		Identical:    idA == idB && len(changes) == 0,
		AddedCount:   added,
		RemovedCount: removed,
		ModifiedCnt:  modified,
		Components:   changes,
		Baseline:     snapA,
		Candidate:    snapB,
		Deltas: EngineeringDeltas{
			CruiseMach:        normOpts.CruiseMach,
			CruiseAltM:        normOpts.CruiseAltM,
			CruiseAlphaDeg:    normOpts.CruiseAlphaDeg,
			DMassKg:           snapB.MassKg - snapA.MassKg,
			DXCGM:             snapB.XCGM - snapA.XCGM,
			DYCGM:             snapB.YCGM - snapA.YCGM,
			DZCGM:             snapB.ZCGM - snapA.ZCGM,
			DStaticMarginFrac: snapB.StaticMarginFrac - snapA.StaticMarginFrac,
			DStaticMarginPct:  snapB.StaticMarginPct - snapA.StaticMarginPct,
			DStaticMarginCal:  snapB.StaticMarginCalib - snapA.StaticMarginCalib,
			DCL:               snapB.CL - snapA.CL,
			DCD:               snapB.CD - snapA.CD,
			DLD:               snapB.LD - snapA.LD,
			DWettedAreaM2:     snapB.WettedAreaM2 - snapA.WettedAreaM2,
		},
		Ghost: ghost,
	}
	return rep, nil
}

func normalizeOptions(opts Options) (Options, error) {
	if opts.CruiseMach == 0 {
		opts.CruiseMach = defaultCruiseMach
	}
	if math.IsNaN(opts.CruiseMach) || math.IsInf(opts.CruiseMach, 0) || opts.CruiseMach <= 0 {
		return opts, fmt.Errorf("diff: invalid CruiseMach %v", opts.CruiseMach)
	}
	if math.IsNaN(opts.CruiseAltM) || math.IsInf(opts.CruiseAltM, 0) {
		return opts, fmt.Errorf("diff: non-finite CruiseAltM %v", opts.CruiseAltM)
	}
	if opts.CruiseAltM == 0 && opts.CruiseAlphaDeg == 0 {
		opts.CruiseAltM = defaultCruiseAltM
		opts.CruiseAlphaDeg = defaultCruiseAlphaDeg
	} else if opts.CruiseAlphaDeg == 0 {
		opts.CruiseAlphaDeg = defaultCruiseAlphaDeg
	}
	if math.IsNaN(opts.CruiseAlphaDeg) || math.IsInf(opts.CruiseAlphaDeg, 0) {
		return opts, fmt.Errorf("diff: non-finite CruiseAlphaDeg %v", opts.CruiseAlphaDeg)
	}
	if opts.FloatTolerance <= 0 || math.IsNaN(opts.FloatTolerance) || math.IsInf(opts.FloatTolerance, 0) {
		opts.FloatTolerance = defaultFloatEps
	}
	return opts, nil
}

func evaluateEngineeringSnapshot(
	ctx context.Context,
	m *model.AircraftModel,
	rev model.RevisionID,
	hw *hardware.HardwareLayout,
	opts Options,
) (EngineeringSnapshot, []*component.EvaluatedWing, []*component.EvaluatedFuselage, error) {
	snap := EngineeringSnapshot{Revision: rev}

	rollup := mass.BuildUnifiedMassRollup(m, hw, mass.RollupOptions{
		OML: mass.OMLMassOptions{IncludeDefaultAutoShell: true},
	})
	snap.MassKg = rollup.SAWE.TotalMassKg
	if rollup.HasMass && rollup.SAWE.TotalMassKg > 0 {
		snap.XCGM = rollup.SAWE.CGCAD.X
		snap.YCGM = rollup.SAWE.CGCAD.Y
		snap.ZCGM = rollup.SAWE.CGCAD.Z
	} else {
		snap.XCGM = m.Ref.MRCCAD.X
		snap.YCGM = m.Ref.MRCCAD.Y
		snap.ZCGM = m.Ref.MRCCAD.Z
	}

	wings, fuses, err := geombridge.BuildEvaluatedGeometry(m)
	if err != nil {
		return snap, nil, nil, err
	}

	var wetM2 float64
	for _, ew := range wings {
		wetM2 += ew.Metrics.WetArea
	}
	for _, ef := range fuses {
		wetM2 += ef.WetArea
	}
	for _, nac := range m.Geometry.Nacelles {
		mult := 1.0
		if nac.Symmetric && math.Abs(nac.OriginCAD.Y) > 1e-4 {
			mult = 2.0
		}
		if nac.Length > 0 && nac.MaxDia > 0 {
			wetM2 += mult * math.Pi * nac.MaxDia * nac.Length
		}
	}
	snap.WettedAreaM2 = wetM2

	cRef := m.Ref.CRef
	if cRef <= 0 {
		for _, ew := range wings {
			if ew.Spec.Role == "main_wing" || ew.Spec.Role == "wing" {
				cRef = ew.Metrics.MAC
				break
			}
		}
		if cRef <= 0 && len(wings) > 0 {
			cRef = wings[0].Metrics.MAC
		}
		if cRef <= 0 {
			cRef = 1.0
		}
	}

	refDiaM := 0.0
	for _, ef := range fuses {
		if ef.MaxArea > 0 {
			d := math.Sqrt(4.0 * ef.MaxArea / math.Pi)
			if d > refDiaM {
				refDiaM = d
			}
		}
	}
	if refDiaM <= 0 {
		refDiaM = cRef
	}

	if len(wings) > 0 {
		flow := geombridge.FlowCondition{
			Mach:      opts.CruiseMach,
			AltitudeM: opts.CruiseAltM,
			AlphaRad:  opts.CruiseAlphaDeg * math.Pi / 180.0,
		}
		aeroRep, err := geombridge.EvaluateAircraftAero(ctx, m, flow)
		if err != nil {
			return snap, nil, nil, err
		}
		if aeroRep != nil {
			snap.CL = aeroRep.CL
			snap.CD = aeroRep.CD
			if aeroRep.CD > 1e-9 {
				snap.LD = aeroRep.CL / aeroRep.CD
			}
			xMRC := m.Ref.MRCCAD.X
			snap.XNPM = xMRC
			if aeroRep.L2 != nil && math.Abs(aeroRep.L2.Derivs.CLAlpha) > 1e-4 {
				smAboutMRC := -aeroRep.L2.Derivs.CmAlpha / aeroRep.L2.Derivs.CLAlpha
				snap.XNPM = xMRC + smAboutMRC*cRef
				snap.StaticMarginFrac = (snap.XNPM - snap.XCGM) / cRef
				snap.StaticMarginPct = snap.StaticMarginFrac * 100.0
				snap.StaticMarginCalib = (snap.XNPM - snap.XCGM) / refDiaM
			}
		}
	}
	return snap, wings, fuses, nil
}

func classifyWingCategory(w model.WingSpec) string {
	role := strings.ToLower(strings.TrimSpace(w.Role))
	if w.RadialCount >= 2 || role == "fin" || role == "vstab" {
		return "fin"
	}
	if role == "hstab" || role == "vtail" || role == "tail" {
		return "tail"
	}
	return "wing"
}

type paramRecord struct {
	name  string
	unit  string
	str   string
	num   float64
	isNum bool
}

type partEntry struct {
	category string
	id       string
	name     string
	params   []paramRecord
}

func numParam(name, unit string, v float64) paramRecord {
	return paramRecord{
		name:  name,
		unit:  unit,
		str:   fmt.Sprintf("%.6g", v),
		num:   v,
		isNum: true,
	}
}

func strParam(name, v string) paramRecord {
	return paramRecord{
		name: name,
		str:  v,
	}
}

func boolParam(name string, b bool) paramRecord {
	v := "false"
	if b {
		v = "true"
	}
	return paramRecord{name: name, str: v}
}

func extractPartEntries(m *model.AircraftModel, hw *hardware.HardwareLayout) []partEntry {
	var out []partEntry

	for i, w := range m.Geometry.Wings {
		id := nonEmptyID(w.ID, "wing", i)
		cat := classifyWingCategory(w)
		ps := []paramRecord{
			strParam("role", w.Role),
			boolParam("symmetric", w.Symmetric),
			numParam("origin_x", "m", w.OriginCAD.X),
			numParam("origin_y", "m", w.OriginCAD.Y),
			numParam("origin_z", "m", w.OriginCAD.Z),
			numParam("incidence_deg", "deg", w.Incidence*180.0/math.Pi),
			numParam("skin_thickness_mm", "mm", w.EffectiveSkinThicknessMM()),
			numParam("radial_count", "", float64(w.RadialCount)),
		}
		for j, sec := range w.Sections {
			pfx := fmt.Sprintf("section[%d].", j)
			ps = append(ps,
				numParam(pfx+"span_y", "m", sec.SpanY),
				numParam(pfx+"chord", "m", sec.Chord),
				numParam(pfx+"sweep_deg", "deg", sec.SweepRad*180.0/math.Pi),
				numParam(pfx+"dihedral_deg", "deg", sec.Dihedral*180.0/math.Pi),
				numParam(pfx+"twist_deg", "deg", sec.TwistRad*180.0/math.Pi),
				strParam(pfx+"airfoil", sec.Airfoil.Type+":"+sec.Airfoil.Code),
				numParam(pfx+"thick_max", "", sec.Airfoil.ThickMax),
			)
		}
		out = append(out, partEntry{category: cat, id: id, name: w.Name, params: ps})
	}

	for i, f := range m.Geometry.Fuselages {
		id := nonEmptyID(f.ID, "fuselage", i)
		ps := []paramRecord{
			strParam("role", f.Role),
			numParam("origin_x", "m", f.OriginCAD.X),
			numParam("origin_y", "m", f.OriginCAD.Y),
			numParam("origin_z", "m", f.OriginCAD.Z),
			numParam("wall_thickness_mm", "mm", f.EffectiveWallThicknessMM()),
			strParam("nosecone_law", f.NoseconeLaw),
		}
		for j, sec := range f.Sections {
			pfx := fmt.Sprintf("section[%d].", j)
			ps = append(ps,
				numParam(pfx+"station_x", "m", sec.StationX),
				numParam(pfx+"center_z", "m", sec.CenterZ),
				numParam(pfx+"width", "m", sec.Width),
				numParam(pfx+"height", "m", sec.Height),
				strParam(pfx+"shape", sec.Shape),
			)
			if sec.PanelMaterial != "" && sec.PanelMaterial != "default" {
				out = append(out, partEntry{
					category: "material",
					id:       fmt.Sprintf("%s.section_%d", id, j),
					name:     fmt.Sprintf("%s section %d panel material", id, j),
					params:   []paramRecord{strParam("panel_material", sec.PanelMaterial)},
				})
			}
		}
		out = append(out, partEntry{category: "fuselage", id: id, name: f.Name, params: ps})
	}

	for i, n := range m.Geometry.Nacelles {
		id := nonEmptyID(n.ID, "nacelle", i)
		out = append(out, partEntry{
			category: "nacelle",
			id:       id,
			name:     n.Name,
			params: []paramRecord{
				numParam("origin_x", "m", n.OriginCAD.X),
				numParam("origin_y", "m", n.OriginCAD.Y),
				numParam("origin_z", "m", n.OriginCAD.Z),
				numParam("length", "m", n.Length),
				numParam("inlet_dia", "m", n.InletDia),
				numParam("max_dia", "m", n.MaxDia),
				numParam("exit_dia", "m", n.ExitDia),
				boolParam("symmetric", n.Symmetric),
			},
		})
	}

	for i, p := range m.Propulsion {
		id := nonEmptyID(p.ID, "propulsor", i)
		out = append(out, partEntry{
			category: "propulsor",
			id:       id,
			name:     p.Name,
			params: []paramRecord{
				strParam("type", p.Type),
				numParam("count", "", float64(p.Count)),
				numParam("thrust_x", "m", p.ThrustPointCAD.X),
				numParam("thrust_y", "m", p.ThrustPointCAD.Y),
				numParam("thrust_z", "m", p.ThrustPointCAD.Z),
				numParam("max_thrust_n", "N", p.MaxThrustN),
				numParam("power_w", "W", p.PowerW),
				numParam("prop_diam_m", "m", p.PropDiamM),
				numParam("isp_s", "s", p.IspS),
				numParam("prop_mass_kg", "kg", p.PropMassKg),
			},
		})
	}

	for i, mi := range m.MassItems {
		id := nonEmptyID(mi.ID, "mass", i)
		out = append(out, partEntry{
			category: "mass_item",
			id:       id,
			name:     mi.Name,
			params: []paramRecord{
				strParam("category", mi.Category),
				numParam("mass_kg", "kg", mi.MassKg),
				numParam("fuel_mass_kg", "kg", mi.FuelMassKg),
				numParam("cg_x", "m", mi.CGCAD.X),
				numParam("cg_y", "m", mi.CGCAD.Y),
				numParam("cg_z", "m", mi.CGCAD.Z),
			},
		})
	}

	for i, st := range m.Geometry.Stores {
		id := nonEmptyID(st.ID, "store", i)
		out = append(out, partEntry{
			category: "store",
			id:       id,
			name:     st.Name,
			params: []paramRecord{
				numParam("mount_x", "m", st.MountCAD.X),
				numParam("mount_y", "m", st.MountCAD.Y),
				numParam("mount_z", "m", st.MountCAD.Z),
				numParam("length", "m", st.Length),
				numParam("diameter", "m", st.Diameter),
				numParam("mass_kg", "kg", st.MassKg),
				boolParam("symmetric", st.Symmetric),
			},
		})
	}

	for i, cs := range m.Geometry.Controls {
		id := nonEmptyID(cs.ID, "control", i)
		out = append(out, partEntry{
			category: "control_surface",
			id:       id,
			name:     cs.Type,
			params: []paramRecord{
				strParam("parent_id", cs.ParentID),
				strParam("type", cs.Type),
				numParam("eta_in", "", cs.EtaIn),
				numParam("eta_out", "", cs.EtaOut),
				numParam("hinge_frac_in", "", cs.HingeFracIn),
				numParam("min_defl_deg", "deg", cs.MinDeflRad*180.0/math.Pi),
				numParam("max_defl_deg", "deg", cs.MaxDeflRad*180.0/math.Pi),
			},
		})
	}

	if m.Structure.MaterialSpec != "" || m.Structure.NLimitPos != 0 || m.Structure.SafetyFactor != 0 {
		out = append(out, partEntry{
			category: "material",
			id:       "primary_structure",
			name:     "Primary Airframe Structure Material",
			params: []paramRecord{
				strParam("material_spec", m.Structure.MaterialSpec),
				numParam("n_limit_pos", "g", m.Structure.NLimitPos),
				numParam("safety_factor", "", m.Structure.SafetyFactor),
			},
		})
	}

	if hw != nil {
		for i, it := range hw.Items {
			id := nonEmptyID(it.ID, "hw", i)
			out = append(out, partEntry{
				category: "hardware",
				id:       id,
				name:     it.Name,
				params: []paramRecord{
					strParam("catalog_id", it.CatalogID),
					strParam("category", string(it.Category)),
					strParam("mount", string(it.Mount)),
					numParam("pos_x", "m", it.PositionCAD.X),
					numParam("pos_y", "m", it.PositionCAD.Y),
					numParam("pos_z", "m", it.PositionCAD.Z),
					numParam("length_m", "m", it.LengthM),
					numParam("width_m", "m", it.WidthM),
					numParam("height_m", "m", it.HeightM),
					numParam("dry_mass_kg", "kg", it.DryMassKg),
					numParam("fuel_capacity_kg", "kg", it.FuelCapacityKg),
					numParam("power_draw_kw", "kW", it.PowerDrawKW),
					numParam("heat_reject_kw", "kW", it.HeatRejectKW),
				},
			})
		}
	}
	return out
}

func diffAllComponents(
	revA, revB *model.AircraftModel,
	hwA, hwB *hardware.HardwareLayout,
	eps float64,
) []ComponentChange {
	partsA := extractPartEntries(revA, hwA)
	partsB := extractPartEntries(revB, hwB)

	type key struct {
		cat string
		id  string
	}
	mapA := make(map[key]partEntry, len(partsA))
	mapB := make(map[key]partEntry, len(partsB))
	keys := make(map[key]struct{}, len(partsA)+len(partsB))

	for _, p := range partsA {
		k := key{cat: p.category, id: p.id}
		mapA[k] = p
		keys[k] = struct{}{}
	}
	for _, p := range partsB {
		k := key{cat: p.category, id: p.id}
		mapB[k] = p
		keys[k] = struct{}{}
	}

	var changes []ComponentChange
	for k := range keys {
		pA, okA := mapA[k]
		pB, okB := mapB[k]
		switch {
		case !okA && okB:
			deltas := make([]ParamDelta, 0, len(pB.params))
			for _, pr := range pB.params {
				pd := ParamDelta{Param: pr.name, Unit: pr.unit, After: pr.str}
				if pr.isNum {
					v := pr.num
					pd.NumericAfter = &v
				}
				deltas = append(deltas, pd)
			}
			changes = append(changes, ComponentChange{
				Category: pB.category,
				ID:       pB.id,
				Name:     pB.name,
				Kind:     ChangeAdded,
				Params:   deltas,
			})
		case okA && !okB:
			deltas := make([]ParamDelta, 0, len(pA.params))
			for _, pr := range pA.params {
				pd := ParamDelta{Param: pr.name, Unit: pr.unit, Before: pr.str}
				if pr.isNum {
					v := pr.num
					pd.NumericBefore = &v
				}
				deltas = append(deltas, pd)
			}
			changes = append(changes, ComponentChange{
				Category: pA.category,
				ID:       pA.id,
				Name:     pA.name,
				Kind:     ChangeRemoved,
				Params:   deltas,
			})
		default:
			deltas := diffParams(pA.params, pB.params, eps)
			if pA.name != pB.name {
				deltas = append([]ParamDelta{{
					Param:  "name",
					Before: pA.name,
					After:  pB.name,
				}}, deltas...)
			}
			if len(deltas) > 0 {
				name := pB.name
				if name == "" {
					name = pA.name
				}
				changes = append(changes, ComponentChange{
					Category: pB.category,
					ID:       pB.id,
					Name:     name,
					Kind:     ChangeModified,
					Params:   deltas,
				})
			}
		}
	}

	sort.Slice(changes, func(i, j int) bool {
		oi, oj := categoryOrder(changes[i].Category), categoryOrder(changes[j].Category)
		if oi != oj {
			return oi < oj
		}
		return changes[i].ID < changes[j].ID
	})
	return changes
}

func diffParams(a, b []paramRecord, eps float64) []ParamDelta {
	mA := make(map[string]paramRecord, len(a))
	mB := make(map[string]paramRecord, len(b))
	var order []string
	seen := make(map[string]bool, len(a)+len(b))
	for _, p := range a {
		mA[p.name] = p
		if !seen[p.name] {
			order = append(order, p.name)
			seen[p.name] = true
		}
	}
	for _, p := range b {
		mB[p.name] = p
		if !seen[p.name] {
			order = append(order, p.name)
			seen[p.name] = true
		}
	}

	var out []ParamDelta
	for _, name := range order {
		pa, oka := mA[name]
		pb, okb := mB[name]
		switch {
		case oka && !okb:
			pd := ParamDelta{Param: name, Unit: pa.unit, Before: pa.str}
			if pa.isNum {
				v := pa.num
				pd.NumericBefore = &v
			}
			out = append(out, pd)
		case !oka && okb:
			pd := ParamDelta{Param: name, Unit: pb.unit, After: pb.str}
			if pb.isNum {
				v := pb.num
				pd.NumericAfter = &v
			}
			out = append(out, pd)
		case pa.isNum && pb.isNum:
			d := pb.num - pa.num
			if math.Abs(d) > eps {
				va, vb, vd := pa.num, pb.num, d
				out = append(out, ParamDelta{
					Param:         name,
					Unit:          pb.unit,
					Before:        pa.str,
					After:         pb.str,
					NumericBefore: &va,
					NumericAfter:  &vb,
					Delta:         &vd,
				})
			}
		default:
			if pa.str != pb.str {
				out = append(out, ParamDelta{
					Param:  name,
					Unit:   pb.unit,
					Before: pa.str,
					After:  pb.str,
				})
			}
		}
	}
	return out
}

func categoryOrder(cat string) int {
	switch cat {
	case "wing":
		return 1
	case "fuselage":
		return 2
	case "tail":
		return 3
	case "fin":
		return 4
	case "nacelle":
		return 5
	case "propulsor":
		return 6
	case "hardware":
		return 7
	case "mass_item":
		return 8
	case "material":
		return 9
	case "control_surface":
		return 10
	case "store":
		return 11
	default:
		return 99
	}
}

func nonEmptyID(id, prefix string, idx int) string {
	s := strings.TrimSpace(id)
	if s != "" {
		return s
	}
	return fmt.Sprintf("%s_%d", prefix, idx)
}

func vec3Dist(a, b math3d.Vec3) float64 {
	return a.Sub(b).Norm()
}
