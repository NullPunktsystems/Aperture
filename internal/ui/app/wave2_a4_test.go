package app

import (
	"context"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/aero/geombridge"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/dfm"
	"github.com/NullPunktsystems/Aperture/pkg/fcs"
	flightbridge "github.com/NullPunktsystems/Aperture/pkg/flight/bridge"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/mass"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	structbridge "github.com/NullPunktsystems/Aperture/pkg/structures/bridge"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestSuppressFilterExcludesPartsAcrossAeroMassDFM(t *testing.T) {
	m, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}
	hw := hardware.DefaultLayoutForModel(m)

	// Fast path with empty map returns original pointers unchanged.
	sameM, sameHW := FilterSuppressedAircraft(m, hw, nil)
	if sameM != m || sameHW != hw {
		t.Fatalf("expected fast-path pointer identity when suppressed map is empty")
	}

	// Suppress the main wing (wing:0) and first hardware item (if any).
	sup := map[string]bool{"wing:0": true}
	var suppressedHWID string
	if hw != nil && len(hw.Items) > 0 {
		suppressedHWID = hw.Items[0].ID
		sup["hw:"+suppressedHWID] = true
	}

	filtM, filtHW := FilterSuppressedAircraft(m, hw, sup)
	if len(filtM.Geometry.Wings) != len(m.Geometry.Wings)-1 {
		t.Fatalf("expected %d wings after suppressing wing:0, got %d", len(m.Geometry.Wings)-1, len(filtM.Geometry.Wings))
	}
	suppressedWingID := m.Geometry.Wings[0].ID
	for _, cs := range filtM.Geometry.Controls {
		if cs.ParentID == suppressedWingID {
			t.Fatalf("orphaned control surface %q still bound to suppressed wing %q", cs.ID, suppressedWingID)
		}
	}
	if suppressedHWID != "" {
		for _, it := range filtHW.Items {
			if it.ID == suppressedHWID {
				t.Fatalf("suppressed hardware item %q was not filtered out", suppressedHWID)
			}
		}
	}

	// Verify VLM aero changes materially when main wing is suppressed.
	fc := geombridge.FlowCondition{Mach: 0.18, AlphaRad: 4.0 * math.Pi / 180.0}
	baseAero, err := geombridge.EvaluateAircraftAero(context.Background(), m, fc)
	if err != nil {
		t.Fatalf("base EvaluateAircraftAero: %v", err)
	}
	filtAero, err := geombridge.EvaluateAircraftAero(context.Background(), filtM, fc)
	if err != nil {
		t.Fatalf("filtered EvaluateAircraftAero: %v", err)
	}
	if math.Abs(filtAero.CL-baseAero.CL) < 1e-3 && math.Abs(filtM.Ref.SRef-m.Ref.SRef) < 1e-3 {
		t.Fatalf("suppressing main wing had no effect on SRef (%.2f vs %.2f) or CL (%.3f vs %.3f)",
			filtM.Ref.SRef, m.Ref.SRef, filtAero.CL, baseAero.CL)
	}

	// Verify DFM buildability ignores a suppressed detached wing.
	badM, _ := m.Clone()
	badM.Geometry.Wings = append(badM.Geometry.Wings, model.WingSpec{
		ID:        "detached_wing",
		Name:      "Detached Wing",
		Role:      "wing",
		OriginCAD: math3d.Vec3{X: 3.0, Y: 8.0, Z: 0.0},
		Symmetric: true,
		Sections: []model.WingSection{
			{SpanY: 0, Chord: 1.0, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
			{SpanY: 2.0, Chord: 0.8, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
		},
	})
	badRep := dfm.EvaluateBuildability(badM, nil)
	if badRep.BlockerCount == 0 {
		t.Fatalf("expected detached wing to trigger at least 1 buildability blocker")
	}
	detIdx := len(badM.Geometry.Wings) - 1
	cleanM, _ := FilterSuppressedAircraft(badM, nil, map[string]bool{
		"wing:detached_wing": true,
	})
	if len(cleanM.Geometry.Wings) != detIdx {
		t.Fatalf("expected detached wing stripped by ID key")
	}
	cleanRep := dfm.EvaluateBuildability(cleanM, nil)
	if cleanRep.BlockerCount >= badRep.BlockerCount {
		t.Fatalf("expected suppressing detached wing to reduce blockers: before=%d after=%d",
			badRep.BlockerCount, cleanRep.BlockerCount)
	}
}

func TestHonestAutoRepairDFMPreservesRealBlockers(t *testing.T) {
	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	if err := ctrl.LoadReferenceAircraft("c172"); err != nil {
		t.Fatalf("LoadReferenceAircraft(c172): %v", err)
	}

	// Inject a genuine geometric buildability blocker (wing detached 8m outboard).
	cmd := &model.FuncCommand{
		CmdID: "test:detach_wing",
		Desc:  "Detach wing for honest DFM test",
		Paths: []string{"geometry.wings"},
		DoFn: func(m *model.AircraftModel) error {
			m.Geometry.Wings = append(m.Geometry.Wings, model.WingSpec{
				ID:        "floating_tail",
				Name:      "Floating Tail",
				Role:      "hstab",
				OriginCAD: math3d.Vec3{X: 6.0, Y: 9.0, Z: 2.0},
				Symmetric: true,
				Sections: []model.WingSection{
					{SpanY: 0, Chord: 0.8, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
					{SpanY: 1.5, Chord: 0.5, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
				},
			})
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			m.Geometry.Wings = m.Geometry.Wings[:len(m.Geometry.Wings)-1]
			return nil
		},
	}
	if err := ctrl.CommitEdit(cmd); err != nil {
		t.Fatalf("CommitEdit: %v", err)
	}

	if err := ctrl.AutoRepairDFM(); err != nil {
		t.Fatalf("AutoRepairDFM: %v", err)
	}

	findings := ctrl.DFMFindingsSnapshot()
	ctrl.mu.RLock()
	summary := ctrl.LiveBlueprint.DFMSummary
	ctrl.mu.RUnlock()

	if strings.Contains(summary, "RELEASE READY") {
		t.Fatalf("AutoRepairDFM dishonestly claimed RELEASE READY despite detached wing blocker: %q", summary)
	}
	if len(findings) == 0 {
		t.Fatalf("AutoRepairDFM deleted all findings instead of re-evaluating buildability honestly")
	}
	foundBlock := false
	for _, f := range findings {
		if f.Severity == "BLOCK" || f.Severity == "HARD_BLOCK" || f.Severity == "ERROR" {
			foundBlock = true
			break
		}
	}
	if !foundBlock {
		t.Fatalf("expected honest buildability blocker finding to remain after AutoRepairDFM, got %+v", findings)
	}
}

func TestFCSGainsAndTrueOpenLoopBodeMargins(t *testing.T) {
	m, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}
	adb, err := flightbridge.BuildAeroDBForModel(m)
	if err != nil {
		t.Fatalf("BuildAeroDBForModel: %v", err)
	}

	// Verify FCS.Gains wires AoA limit and 3-axis FCSGraph gains cleanly.
	mLow, _ := m.Clone()
	mLow.FCS.Architecture = "fbw_cas"
	mLow.FCS.Gains = map[string]float64{
		"kp_pitch":      0.30,
		"kd_pitch":      0.15,
		"roll_kp":       0.80,
		"yaw_damper_kr": 0.35,
		"aoa_limit_deg": 18.0,
	}
	g := buildFCSGraphFromModel(mLow)
	compiled, err := fcs.Compile(g)
	if err != nil {
		t.Fatalf("fcs.Compile(buildFCSGraphFromModel): %v", err)
	}
	compiled.SetInput("stick_pitch", 1.0)
	compiled.SetInput("q", 0.5)
	compiled.SetInput("stick_roll", 1.0)
	compiled.SetInput("p", 0.0)
	compiled.SetInput("pedal_yaw", 0.0)
	compiled.SetInput("r", 1.0)
	compiled.Step(0.01)
	if math.Abs(compiled.Output("de_cmd")-(0.30-0.15*0.5)) > 1e-6 {
		t.Fatalf("expected de_cmd=%.4f from FCS.Gains, got %.4f", 0.30-0.15*0.5, compiled.Output("de_cmd"))
	}
	if math.Abs(compiled.Output("da_cmd")-0.80) > 1e-6 {
		t.Fatalf("expected da_cmd=0.80 from roll_kp, got %.4f", compiled.Output("da_cmd"))
	}
	if math.Abs(compiled.Output("dr_cmd")+0.35) > 1e-6 {
		t.Fatalf("expected dr_cmd=-0.35 from yaw_damper_kr, got %.4f", compiled.Output("dr_cmd"))
	}

	lfLow, _ := computeLiveFlight(context.Background(), mLow, "c172", nil, adb)
	if math.Abs(lfLow.EnvLimits.AlphaMaxRad-18.0*math.Pi/180.0) > 1e-6 {
		t.Fatalf("expected AlphaMaxRad from aoa_limit_deg=18, got %.3f deg", lfLow.EnvLimits.AlphaMaxRad*180/math.Pi)
	}
	if len(lfLow.Margins.Points) < 50 {
		t.Fatalf("expected populated Bode points, got %d", len(lfLow.Margins.Points))
	}

	// Raising pitch loop gain 10x must genuinely change the open-loop Bode response.
	mHigh, _ := m.Clone()
	mHigh.FCS.Architecture = "fbw_cas"
	mHigh.FCS.Gains = map[string]float64{
		"kp_pitch": 3.00,
		"kd_pitch": 1.50,
	}
	lfHigh, _ := computeLiveFlight(context.Background(), mHigh, "c172", nil, adb)
	if math.Abs(lfHigh.Margins.Points[0].MagDB-lfLow.Margins.Points[0].MagDB) < 15.0 {
		t.Fatalf("expected 10x gain increase to shift Bode magnitude by ~20 dB, got low=%.2f dB high=%.2f dB",
			lfLow.Margins.Points[0].MagDB, lfHigh.Margins.Points[0].MagDB)
	}
}

func TestAsyncStructuresSizingAndEditableParams(t *testing.T) {
	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	if err := ctrl.LoadReferenceAircraft("c172"); err != nil {
		t.Fatalf("LoadReferenceAircraft(c172): %v", err)
	}

	start := time.Now()
	if err := ctrl.UpdateStructuralParams(5.5, -2.5, 0.18, 0.68); err != nil {
		t.Fatalf("UpdateStructuralParams: %v", err)
	}
	if dur := time.Since(start); dur > 500*time.Millisecond {
		t.Fatalf("UpdateStructuralParams blocked UI thread for %v", dur)
	}

	rep, err := ctrl.RunStructuresSizingNow(context.Background())
	if err != nil {
		t.Fatalf("RunStructuresSizingNow: %v", err)
	}
	if rep == nil || rep.Vn.NMax < 5.4 || rep.Vn.NMax > 5.6 {
		t.Fatalf("expected sized Vn.NMax ~5.5, got %+v", rep)
	}
	if rep.Sizing.MinOverallMoS < 0 || math.IsNaN(rep.StaticAero.VDivergenceMS) {
		t.Fatalf("expected valid MoS & finite divergence speed, got MoS=%.2f Vdiv=%.2f",
			rep.Sizing.MinOverallMoS, rep.StaticAero.VDivergenceMS)
	}
	if ctrl.LiveStructSnapshot() == nil {
		t.Fatalf("expected LiveStructSnapshot to be populated")
	}
}

func TestModelHealthChecklistFindings(t *testing.T) {
	m, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}

	// 1. Healthy baseline C172 with positive static margin and valid structures passes.
	healthyAero := LiveAeroState{CLAlpha: 4.6, CmAlpha: -0.55}
	healthyMass := mass.InertiaState{MassKg: 1100}
	healthyStruct := &structbridge.AircraftStructuresReport{}
	healthyStruct.Sizing.MinOverallMoS = 0.25
	healthyStruct.Flutter.MarginPct = 45.0
	healthyStruct.StaticAero.VDivergenceMS = 220.0
	repOK := EvaluateModelHealth(m, nil, healthyMass, healthyAero, healthyStruct)
	if !repOK.Ready || repOK.FailCount != 0 {
		t.Fatalf("expected healthy C172 to pass model health, got %s: %+v", repOK.Summary, repOK.Items)
	}

	// 2. Unmassed model + CG aft of NP + asymmetric main wing + buried radial fin + overlapping wings.
	badM, _ := m.Clone()
	badM.MassItems = nil
	badM.Geometry.Wings[0].Symmetric = false
	badM.Geometry.Wings = append(badM.Geometry.Wings, model.WingSpec{
		ID:          "buried_fin",
		Name:        "Buried Radial Fin",
		Role:        "fin",
		RadialCount: 4,
		OriginCAD:   math3d.Vec3{X: 3.0, Y: 0.05, Z: 0.0},
		Sections: []model.WingSection{
			{SpanY: 0.0, Chord: 0.5, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
			{SpanY: 0.6, Chord: 0.3, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
		},
	})
	// Duplicate main wing to trigger surface overlap.
	dupWing := badM.Geometry.Wings[0]
	dupWing.ID = "overlapping_wing"
	dupWing.Name = "Overlapping Wing"
	badM.Geometry.Wings = append(badM.Geometry.Wings, dupWing)

	unstableAero := LiveAeroState{CLAlpha: 4.5, CmAlpha: 0.25} // SM < 0 (CG aft of NP)
	badStruct := &structbridge.AircraftStructuresReport{}
	badStruct.Sizing.MinOverallMoS = -0.15

	repBad := EvaluateModelHealth(badM, nil, mass.InertiaState{}, unstableAero, badStruct)
	if repBad.Ready {
		t.Fatalf("expected broken model to fail health checklist")
	}
	wantFails := map[string]bool{
		"HEALTH-MASS-001":    false,
		"HEALTH-CG-002":      false,
		"HEALTH-SYM-003":     false,
		"HEALTH-FIN-004":     false,
		"HEALTH-OVERLAP-005": false,
		"HEALTH-STRUCT-006":  false,
	}
	for _, it := range repBad.Items {
		if it.Severity == HealthFail {
			if _, ok := wantFails[it.ID]; ok {
				wantFails[it.ID] = true
			}
		}
	}
	for id, hit := range wantFails {
		if !hit {
			t.Errorf("expected FAIL finding %s in report, items=%+v", id, repBad.Items)
		}
	}
}

func TestModelHealthFormalGuardCatchesViolations(t *testing.T) {
	m, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}
	// Static stability sign inversion: XNP > XCG (SM > 0) yet CmAlpha > 0.
	badAero := LiveAeroState{
		CLAlpha: 4.6,
		CmAlpha: +0.35,
		XNP:     3.2,
		XCG:     2.6,
		MAC:     1.5,
	}
	rep := EvaluateModelHealth(m, nil, mass.InertiaState{MassKg: 1100}, badAero, nil)
	foundFormal := false
	for _, it := range rep.Items {
		if it.ID == "HEALTH-FORMAL-007" && it.Severity == HealthFail {
			foundFormal = true
		}
	}
	if !foundFormal {
		t.Fatalf("expected HEALTH-FORMAL-007 FAIL for static-stability sign inversion, got %+v", rep.Items)
	}

	// NaN mass triggers HEALTH-FORMAL-007 FAIL.
	repNaN := EvaluateModelHealth(m, nil, mass.InertiaState{MassKg: math.NaN()}, LiveAeroState{}, nil)
	foundNaN := false
	for _, it := range repNaN.Items {
		if it.ID == "HEALTH-FORMAL-007" && it.Severity == HealthFail {
			foundNaN = true
		}
	}
	if !foundNaN {
		t.Fatalf("expected HEALTH-FORMAL-007 FAIL for NaN mass, got %+v", repNaN.Items)
	}
}
