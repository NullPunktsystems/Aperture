package trace

import (
	"errors"
	"fmt"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	corehw "github.com/NullPunktsystems/Gongjang-core/pkg/hardware"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/mechatronics"
)

// IssueKind classifies a co-design packaging, mounting, or thermal failure.
type IssueKind string

const (
	IssueBayEnvelopeClash   IssueKind = "bay_envelope_clash"
	IssueFuselageProtrusion IssueKind = "fuselage_protrusion"
	IssueHardwareClash      IssueKind = "hardware_clash"
	IssueMountingClearance  IssueKind = "mounting_clearance"
	IssueThermalOverload    IssueKind = "thermal_overload"
	IssueElectricalFault    IssueKind = "electrical_fault"
)

// CoDesignIssue describes one actionable packaging, clearance, or thermal defect.
type CoDesignIssue struct {
	Kind        IssueKind `json:"kind"`
	ComponentID string    `json:"component_id"`
	Message     string    `json:"message"`
}

// CoDesignReport summarizes the full Trace -> Aperture co-design import,
// updated airframe mass/CG/thermal rollup, and 3D packaging & cooling verification.
type CoDesignReport struct {
	Assembly               *ImportedAvionicsAssembly              `json:"assembly"`
	UpdatedAircraft        *model.AircraftModel                   `json:"-"`
	UpdatedHardware        *hardware.HardwareLayout               `json:"updated_hardware"`
	BaselineMassKg         float64                                `json:"baseline_mass_kg"`
	UpdatedMassKg          float64                                `json:"updated_mass_kg"`
	DeltaMassKg            float64                                `json:"delta_mass_kg"`
	BaselineCGCAD          math3d.Vec3                            `json:"baseline_cg_cad_m"`
	UpdatedCGCAD           math3d.Vec3                            `json:"updated_cg_cad_m"`
	DeltaCGCAD             math3d.Vec3                            `json:"delta_cg_cad_m"`
	SteadyPowerDrawW       float64                                `json:"steady_power_draw_w"`
	PeakPowerDrawW         float64                                `json:"peak_power_draw_w"`
	SteadyThermalW         float64                                `json:"steady_thermal_w"`
	PeakThermalW           float64                                `json:"peak_thermal_w"`
	BayCoolingLimitW       float64                                `json:"bay_cooling_limit_w"`
	EvaluatedThermalW      float64                                `json:"evaluated_thermal_w"`
	ThermalMarginW         float64                                `json:"thermal_margin_w"`
	MinBayClearanceM       float64                                `json:"min_bay_clearance_m"`
	MinOMLClearanceM       float64                                `json:"min_oml_clearance_m"`
	MinHoleEdgeClearanceMM float64                                `json:"min_hole_edge_clearance_mm"`
	EnvelopeFitPass        bool                                   `json:"envelope_fit_pass"`
	MountingClearancePass  bool                                   `json:"mounting_clearance_pass"`
	ThermalMarginPass      bool                                   `json:"thermal_margin_pass"`
	OverallPass            bool                                   `json:"overall_pass"`
	PackagingAudit         hardware.PackagingReport               `json:"packaging_audit"`
	ElectricalStep         mechatronics.BoardElectricalStepResult `json:"electrical_step"`
	Issues                 []CoDesignIssue                        `json:"issues,omitempty"`
}

// ImportAndAudit parses a .np-board or TraceExportBundle JSON payload (plus optional
// PCB STEP AP214/AP242 envelope), integrates it into a Copy-on-Write clone of ac,
// and executes 3D bay/OML containment, mounting clearance, and thermal margin checks.
func ImportAndAudit(ac *model.AircraftModel, jsonBytes []byte, opts ImportOptions) (*CoDesignReport, error) {
	asm, err := ImportBoardBytes(jsonBytes, opts)
	if err != nil {
		return nil, err
	}
	return AuditCoDesign(ac, asm, opts)
}

// ImportFileAndAudit safely reads a .np-board / Trace bundle file and runs AuditCoDesign.
func ImportFileAndAudit(ac *model.AircraftModel, boardPath string, opts ImportOptions) (*CoDesignReport, error) {
	asm, err := ImportBoardFile(boardPath, opts)
	if err != nil {
		return nil, err
	}
	return AuditCoDesign(ac, asm, opts)
}

// AuditCoDesign evaluates airframe mass/CG rollup deltas, 3D fuselage & bay
// containment, mounting hole & standoff clearances, pairwise hardware clashes,
// and bay thermal cooling margins for an ImportedAvionicsAssembly.
func AuditCoDesign(ac *model.AircraftModel, asm *ImportedAvionicsAssembly, opts ImportOptions) (*CoDesignReport, error) {
	if ac == nil {
		return nil, errors.New("trace bridge: nil AircraftModel")
	}
	if asm == nil {
		return nil, errors.New("trace bridge: nil ImportedAvionicsAssembly")
	}

	minClearM := opts.Bay.MinClearanceM
	if math.IsNaN(minClearM) || math.IsInf(minClearM, 0) || minClearM < 0 {
		return nil, fmt.Errorf("trace bridge: invalid min_clearance_m %v", minClearM)
	}
	if minClearM == 0 {
		minClearM = DefaultMinBayClearanceM
	}

	minHoleEdgeMM := opts.Bay.MinHoleEdgeClearanceMM
	if math.IsNaN(minHoleEdgeMM) || math.IsInf(minHoleEdgeMM, 0) || minHoleEdgeMM < 0 {
		return nil, fmt.Errorf("trace bridge: invalid min_hole_edge_clearance_mm %v", minHoleEdgeMM)
	}
	if minHoleEdgeMM == 0 {
		minHoleEdgeMM = DefaultMinHoleEdgeMM
	}

	if math.IsNaN(opts.Bay.BayCoolingLimitW) || math.IsInf(opts.Bay.BayCoolingLimitW, 0) || opts.Bay.BayCoolingLimitW < 0 {
		return nil, fmt.Errorf("trace bridge: invalid bay_cooling_limit_w %v", opts.Bay.BayCoolingLimitW)
	}
	ambientC := opts.Bay.AmbientTempC
	if math.IsNaN(ambientC) || math.IsInf(ambientC, 0) {
		return nil, fmt.Errorf("trace bridge: non-finite ambient_temp_c %v", ambientC)
	}
	if ambientC == 0 {
		ambientC = DefaultAmbientTempC
	}

	baseMass, updMass, baseCG, updCG, updAC, updHW, err := ComputeAirframeRollupDelta(ac, opts.ExistingHW, asm)
	if err != nil {
		return nil, err
	}

	rep := &CoDesignReport{
		Assembly:              asm,
		UpdatedAircraft:       updAC,
		UpdatedHardware:       updHW,
		BaselineMassKg:        baseMass,
		UpdatedMassKg:         updMass,
		DeltaMassKg:           updMass - baseMass,
		BaselineCGCAD:         baseCG,
		UpdatedCGCAD:          updCG,
		DeltaCGCAD:            updCG.Sub(baseCG),
		SteadyPowerDrawW:      asm.SteadyPowerDrawW,
		PeakPowerDrawW:        asm.PeakPowerDrawW,
		SteadyThermalW:        asm.SteadyThermalW,
		PeakThermalW:          asm.PeakThermalW,
		BayCoolingLimitW:      opts.Bay.BayCoolingLimitW,
		EnvelopeFitPass:       true,
		MountingClearancePass: true,
		ThermalMarginPass:     true,
	}

	corners := boardOrientedCornersCAD(asm)

	// 1. Explicit 3D rectangular avionics bay Keep-In containment check.
	if opts.Bay.BayBoundsCAD != nil {
		if !opts.Bay.BayBoundsCAD.IsFinite() {
			return nil, errors.New("trace bridge: non-finite bay_bounds_cad")
		}
		b := *opts.Bay.BayBoundsCAD
		minBayClr := math.Inf(1)
		for _, c := range corners {
			cMin := min6(
				c.X-b.Min.X, b.Max.X-c.X,
				c.Y-b.Min.Y, b.Max.Y-c.Y,
				c.Z-b.Min.Z, b.Max.Z-c.Z,
			)
			if cMin < minBayClr {
				minBayClr = cMin
			}
		}
		if asm.Harness.HasWaypoints {
			rBundleM := 0.5 * asm.Harness.MaxBundleDiameterMM * 1e-3
			hb := asm.Harness.BoundsCAD
			hClr := min6(
				(hb.Min.X-rBundleM)-b.Min.X, b.Max.X-(hb.Max.X+rBundleM),
				(hb.Min.Y-rBundleM)-b.Min.Y, b.Max.Y-(hb.Max.Y+rBundleM),
				(hb.Min.Z-rBundleM)-b.Min.Z, b.Max.Z-(hb.Max.Z+rBundleM),
			)
			if hClr < minBayClr {
				minBayClr = hClr
			}
		}
		rep.MinBayClearanceM = minBayClr
		if minBayClr < minClearM-1e-9 {
			rep.EnvelopeFitPass = false
			rep.Issues = append(rep.Issues, CoDesignIssue{
				Kind:        IssueBayEnvelopeClash,
				ComponentID: asm.BoardHardwareItem.ID,
				Message:     fmt.Sprintf("avionics envelope violates bay keep-in clearance (actual %.2f mm < required %.2f mm)", minBayClr*1000.0, minClearM*1000.0),
			})
		}
	}

	// 2. 3D Fuselage OML containment & pairwise internal hardware AABB clash check.
	omlClr, hasFuse := computeFuselageOMLClearance(ac, corners)
	rep.MinOMLClearanceM = omlClr
	if hasFuse && omlClr < minClearM-1e-9 {
		rep.EnvelopeFitPass = false
		rep.Issues = append(rep.Issues, CoDesignIssue{
			Kind:        IssueFuselageProtrusion,
			ComponentID: asm.BoardHardwareItem.ID,
			Message:     fmt.Sprintf("PCB/STEP envelope protrudes past fuselage OML clearance (margin %.2f mm < %.2f mm)", omlClr*1000.0, minClearM*1000.0),
		})
	}

	packAudit := hardware.AuditPackagingWithClearance(updAC, updHW, minClearM)
	rep.PackagingAudit = packAudit
	for _, iss := range packAudit.Issues {
		switch iss.Kind {
		case hardware.IssueProtrusion:
			rep.EnvelopeFitPass = false
			rep.Issues = append(rep.Issues, CoDesignIssue{
				Kind:        IssueFuselageProtrusion,
				ComponentID: iss.ItemID,
				Message:     iss.Message,
			})
		case hardware.IssueClash:
			if isBoardOwnHarnessPair(asm, iss.ItemID, iss.OtherItemID) {
				continue
			}
			rep.EnvelopeFitPass = false
			rep.MountingClearancePass = false
			rep.Issues = append(rep.Issues, CoDesignIssue{
				Kind:        IssueHardwareClash,
				ComponentID: iss.ItemID,
				Message:     iss.Message,
			})
		}
	}

	// 3. PCB Mounting Hole & Standoff Edge/Spacing Clearance Check.
	halfL := 0.5 * asm.Board.LengthMM
	halfW := 0.5 * asm.Board.WidthMM
	minEdgeMM := math.Inf(1)
	for i, h := range asm.Board.MountingHoles {
		rHole := 0.5 * h.DrillDiaMM
		edgeX := halfL - math.Abs(h.LocalXMM) - rHole
		edgeY := halfW - math.Abs(h.LocalYMM) - rHole
		edge := math.Min(edgeX, edgeY)
		if edge < minEdgeMM {
			minEdgeMM = edge
		}
		if edge < minHoleEdgeMM-1e-9 {
			rep.MountingClearancePass = false
			rep.Issues = append(rep.Issues, CoDesignIssue{
				Kind:        IssueMountingClearance,
				ComponentID: h.ID,
				Message:     fmt.Sprintf("mounting hole %q violates PCB edge clearance (%.2f mm < %.2f mm)", h.ID, edge, minHoleEdgeMM),
			})
		}
		for j := i + 1; j < len(asm.Board.MountingHoles); j++ {
			h2 := asm.Board.MountingHoles[j]
			dist := math.Hypot(h.LocalXMM-h2.LocalXMM, h.LocalYMM-h2.LocalYMM)
			minCenterDist := h.DrillDiaMM + h2.DrillDiaMM
			if dist < minCenterDist {
				rep.MountingClearancePass = false
				rep.Issues = append(rep.Issues, CoDesignIssue{
					Kind:        IssueMountingClearance,
					ComponentID: h.ID,
					Message:     fmt.Sprintf("mounting holes %q and %q overlap (center spacing %.2f mm < %.2f mm)", h.ID, h2.ID, dist, minCenterDist),
				})
			}
		}
	}
	if math.IsInf(minEdgeMM, 1) {
		minEdgeMM = 0
	}
	rep.MinHoleEdgeClearanceMM = minEdgeMM

	// 4. Thermal Dissipation & IC Junction Limit Check (W_dissipated <= W_bay_cooling_limit).
	evalHeatW := asm.PeakThermalW
	if opts.Bay.UseSteadyForCooling {
		evalHeatW = asm.SteadyThermalW
	}
	rep.EvaluatedThermalW = evalHeatW
	if opts.Bay.BayCoolingLimitW > 0 {
		rep.ThermalMarginW = opts.Bay.BayCoolingLimitW - evalHeatW
		if evalHeatW > opts.Bay.BayCoolingLimitW+1e-9 {
			rep.ThermalMarginPass = false
			rep.Issues = append(rep.Issues, CoDesignIssue{
				Kind:        IssueThermalOverload,
				ComponentID: asm.Board.ID,
				Message:     fmt.Sprintf("dissipated heat %.2f W exceeds avionics bay cooling limit %.2f W (deficit %.2f W)", evalHeatW, opts.Bay.BayCoolingLimitW, evalHeatW-opts.Bay.BayCoolingLimitW),
			})
		}
	}

	// Steady-state continuous junction equilibrium + transient actuator burst step.
	bpCopy := cloneBoardForSim(asm.Board)
	steadyLoads := make(map[string]float64, len(bpCopy.PowerRails))
	burstLoads := make(map[string]float64, len(bpCopy.PowerRails))
	for _, r := range bpCopy.PowerRails {
		steadyLoads[r.Name] = 0.35 * r.MaxCurrentA
		burstLoads[r.Name] = 0.90 * r.MaxCurrentA
	}
	elecRes := bpCopy.EvaluateElectricalStep(ambientC, 60.0, steadyLoads)
	if !opts.Bay.UseSteadyForCooling && !elecRes.ThermalFault && !elecRes.Brownout {
		elecRes = bpCopy.EvaluateElectricalStep(ambientC, 0.5, burstLoads)
	}
	rep.ElectricalStep = elecRes
	if elecRes.ThermalFault {
		rep.ThermalMarginPass = false
		for _, al := range elecRes.Alerts {
			rep.Issues = append(rep.Issues, CoDesignIssue{
				Kind:        IssueThermalOverload,
				ComponentID: asm.Board.ID,
				Message:     al,
			})
		}
	}
	if elecRes.Brownout {
		rep.Issues = append(rep.Issues, CoDesignIssue{
			Kind:        IssueElectricalFault,
			ComponentID: asm.Board.ID,
			Message:     "power rail brownout or overcurrent detected during electrical step evaluation",
		})
	}

	rep.OverallPass = rep.EnvelopeFitPass && rep.MountingClearancePass && rep.ThermalMarginPass && !elecRes.Brownout
	return rep, nil
}

func boardOrientedCornersCAD(asm *ImportedAvionicsAssembly) [8]math3d.Vec3 {
	hx := 0.5 * asm.BoardHardwareItem.LengthM
	hy := 0.5 * asm.BoardHardwareItem.WidthM
	hz := 0.5 * asm.BoardHardwareItem.HeightM
	c := asm.BoardHardwareItem.PositionCAD
	rot := asm.BoardHardwareItem.RotationDeg
	local := [8]math3d.Vec3{
		{X: -hx, Y: -hy, Z: -hz},
		{X: hx, Y: -hy, Z: -hz},
		{X: hx, Y: hy, Z: -hz},
		{X: -hx, Y: hy, Z: -hz},
		{X: -hx, Y: -hy, Z: hz},
		{X: hx, Y: -hy, Z: hz},
		{X: hx, Y: hy, Z: hz},
		{X: -hx, Y: hy, Z: hz},
	}
	var out [8]math3d.Vec3
	for i, lp := range local {
		out[i] = c.Add(corehw.RotatePointEulerDeg(lp, rot))
	}
	return out
}

func isBoardOwnHarnessPair(asm *ImportedAvionicsAssembly, a, b string) bool {
	if asm == nil || asm.HarnessHardwareItem == nil {
		return false
	}
	bID := asm.BoardHardwareItem.ID
	hID := asm.HarnessHardwareItem.ID
	return (a == bID && b == hID) || (a == hID && b == bID)
}

func computeFuselageOMLClearance(ac *model.AircraftModel, corners [8]math3d.Vec3) (minClrM float64, hasFuse bool) {
	if ac == nil || len(ac.Geometry.Fuselages) == 0 {
		return 0, false
	}
	bestBodyClr := math.Inf(-1)
	anyBodyValid := false

	for _, f := range ac.Geometry.Fuselages {
		if len(f.Sections) < 2 {
			continue
		}
		anyBodyValid = true
		wallM := f.EffectiveWallThicknessMM() * 1e-3
		bodyMin := math.Inf(1)
		for _, pt := range corners {
			clr := pointInsideFuselageClearanceM(f, pt) - wallM
			if clr < bodyMin {
				bodyMin = clr
			}
		}
		if bodyMin > bestBodyClr {
			bestBodyClr = bodyMin
		}
	}
	if !anyBodyValid {
		return 0, false
	}
	return bestBodyClr, true
}

func pointInsideFuselageClearanceM(f model.FuselageSpec, pt math3d.Vec3) float64 {
	secs := f.Sections
	xl := pt.X - f.OriginCAD.X
	xMin := secs[0].StationX
	xMax := secs[len(secs)-1].StationX
	for _, s := range secs {
		if s.StationX < xMin {
			xMin = s.StationX
		}
		if s.StationX > xMax {
			xMax = s.StationX
		}
	}
	if xl < xMin {
		return xl - xMin
	}
	if xl > xMax {
		return xMax - xl
	}

	idx := 0
	for i := 0; i < len(secs)-1; i++ {
		lo, hi := secs[i].StationX, secs[i+1].StationX
		if lo > hi {
			lo, hi = hi, lo
		}
		if xl >= lo-1e-9 && xl <= hi+1e-9 {
			idx = i
			break
		}
	}
	s0, s1 := secs[idx], secs[idx+1]
	t := 0.0
	if dx := s1.StationX - s0.StationX; math.Abs(dx) > 1e-9 {
		t = math.Max(0, math.Min(1, (xl-s0.StationX)/dx))
	}
	hw := 0.5 * math.Abs(s0.Width+t*(s1.Width-s0.Width))
	hh := 0.5 * math.Abs(s0.Height+t*(s1.Height-s0.Height))
	if hw <= 1e-5 || hh <= 1e-5 {
		return -math.Hypot(pt.Y-f.OriginCAD.Y, pt.Z-f.OriginCAD.Z)
	}
	cz := f.OriginCAD.Z + s0.CenterZ + t*(s1.CenterZ-s0.CenterZ)
	cy := f.OriginCAD.Y + s0.OffsetY + t*(s1.OffsetY-s0.OffsetY)
	dy := pt.Y - cy
	dz := pt.Z - cz

	u := math.Hypot(dy/hw, dz/hh)
	if u < 1e-9 {
		return math.Min(math.Min(hw, hh), math.Min(xl-xMin, xMax-xl))
	}
	// Distance along ray from origin to ellipse boundary minus current ray length.
	rPt := math.Hypot(dy, dz)
	rWall := rPt / u
	radialClr := rWall - rPt
	axialClr := math.Min(xl-xMin, xMax-xl)
	return math.Min(radialClr, axialClr)
}

func cloneBoardForSim(bp mechatronics.BoardPackage) mechatronics.BoardPackage {
	cp := bp
	cp.MountingHoles = append([]mechatronics.BoardMountingHole(nil), bp.MountingHoles...)
	cp.PowerRails = append([]mechatronics.PowerRailSpec(nil), bp.PowerRails...)
	cp.Connectors = append([]mechatronics.BoardConnector(nil), bp.Connectors...)
	cp.ThermalNodes = append([]mechatronics.BoardThermalNode(nil), bp.ThermalNodes...)
	return cp
}

func min6(a, b, c, d, e, f float64) float64 {
	return math.Min(math.Min(math.Min(a, b), math.Min(c, d)), math.Min(e, f))
}
