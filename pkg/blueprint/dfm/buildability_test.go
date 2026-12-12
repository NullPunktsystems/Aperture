package dfm_test

import (
	"encoding/json"
	"math"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/blueprint/dfm"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	radarbridge "github.com/NullPunktsystems/Aperture/pkg/radar/bridge"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/standards"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func loadAll5RefJets(t *testing.T) map[string]*model.AircraftModel {
	t.Helper()
	out := make(map[string]*model.AircraftModel, 5)
	for _, tc := range []struct {
		name string
		fn   func() (*model.AircraftModel, error)
	}{
		{"c172", refdata.Ref1C172},
		{"b747", refdata.Ref2B747},
		{"f16", refdata.Ref3F16},
		{"hale", refdata.Ref4HALE},
		{"5thgen", radarbridge.Build5thGenStealthFighter},
	} {
		m, err := tc.fn()
		if err != nil {
			t.Fatalf("load %s: %v", tc.name, err)
		}
		out[tc.name] = m
	}
	return out
}

func hasRule(findings []dfm.Finding, ruleID string) bool {
	for _, f := range findings {
		if f.RuleID == ruleID {
			return true
		}
	}
	return false
}

func containsStr(list []string, target string) bool {
	for _, s := range list {
		if s == target {
			return true
		}
	}
	return false
}

func TestEvaluateBuildabilityAll5ReferenceJetsPass(t *testing.T) {
	refs := loadAll5RefJets(t)
	for name, m := range refs {
		rep := dfm.EvaluateBuildability(m, nil)
		if !rep.Buildable || rep.Status != dfm.StatusBuildable || rep.BlockerCount != 0 {
			t.Errorf("%s expected BUILDABLE (0 blockers), got status=%s blockers=%d findings=%+v",
				name, rep.Status, rep.BlockerCount, rep.Findings)
		}
		auditIn := dfm.DefaultCleanAuditInput("AS-"+name, m.Structure.MaterialSpec)
		fullRep := dfm.Audit(m, nil, auditIn, false)
		if !fullRep.Passed || fullRep.HardBlocks != 0 || fullRep.Buildability == nil || !fullRep.Buildability.Buildable {
			t.Errorf("%s dfm.Audit failed: passed=%v hardBlocks=%d findings=%+v",
				name, fullRep.Passed, fullRep.HardBlocks, fullRep.Findings)
		}
	}
}

func TestEvaluateBuildabilityDetachedComponents(t *testing.T) {
	// 1. Detached wing moved 1.0 m away into mid-air.
	m, err := refdata.Ref1C172()
	if err != nil {
		t.Fatal(err)
	}
	m.Geometry.Wings[0].OriginCAD.Y += 1.5
	rep := dfm.EvaluateBuildability(m, nil)
	if rep.Buildable || rep.Status != dfm.StatusUnbuildable {
		t.Fatalf("expected detached wing to be UNBUILDABLE, got %+v", rep)
	}
	if !hasRule(rep.Findings, "BUILD-CONN-001") || !containsStr(rep.FailingComponentIDs, "main_wing") {
		t.Fatalf("expected BUILD-CONN-001 for main_wing, got %+v", rep)
	}

	// 2. Detached tail floating 2.5 m above fuselage (clear of both fuselage and vstab).
	m2, _ := refdata.Ref1C172()
	m2.Geometry.Wings[1].OriginCAD.Z += 2.5
	rep2 := dfm.EvaluateBuildability(m2, nil)
	if rep2.Buildable || !hasRule(rep2.Findings, "BUILD-CONN-001") || !containsStr(rep2.FailingComponentIDs, "hstab") {
		t.Fatalf("expected BUILD-CONN-001 for floating hstab, got %+v", rep2)
	}

	// 3. Insufficient root-chord attachment coverage (<40% supported by fuselage).
	m3, _ := refdata.Ref1C172()
	// Move hstab aft so only the very leading edge touches the tailcone at X=8.35 (<40% of 1.22m chord).
	m3.Geometry.Wings[1].OriginCAD.X = 8.20
	rep3 := dfm.EvaluateBuildability(m3, nil)
	if rep3.Buildable || !hasRule(rep3.Findings, "BUILD-CONN-001") {
		t.Fatalf("expected BUILD-CONN-001 for dangling hstab, got %+v", rep3)
	}
	foundCoverageMsg := false
	for _, f := range rep3.Findings {
		if f.RuleID == "BUILD-CONN-001" && strings.Contains(f.Message, "Insufficient structural root attachment") {
			foundCoverageMsg = true
			break
		}
	}
	if !foundCoverageMsg {
		t.Fatalf("expected root-chord coverage message, got %+v", rep3.Findings)
	}

	// 4. Canopy overhanging nose & floating canopy.
	m4, _ := refdata.Ref3F16()
	m4.Geometry.Fuselages = append(m4.Geometry.Fuselages, model.FuselageSpec{
		ID:        "bubble_canopy",
		Name:      "Bubble Canopy",
		OriginCAD: math3d.Vec3{X: -0.5, Y: 0, Z: 2.5},
		Sections: []model.FuselageSection{
			{StationX: 0.0, CenterZ: 0, Width: 0.4, Height: 0.3},
			{StationX: 2.0, CenterZ: 0, Width: 0.6, Height: 0.4},
		},
	})
	rep4 := dfm.EvaluateBuildability(m4, nil)
	if rep4.Buildable || !hasRule(rep4.Findings, "BUILD-CONN-001") || !hasRule(rep4.Findings, "BUILD-GEOM-003") {
		t.Fatalf("expected BUILD-CONN-001 and BUILD-GEOM-003 for floating overhanging canopy, got %+v", rep4)
	}
}

func TestEvaluateBuildabilityGeometryAndSparSanity(t *testing.T) {
	// 1. Impossibly thin root spar (5 mm root thickness).
	m, _ := refdata.Ref1C172()
	m.Geometry.Wings[0].Sections[0].Chord = 0.10
	m.Geometry.Wings[0].Sections[0].Airfoil = model.AirfoilSpec{Type: "biconvex", ThickMax: 0.05}
	rep := dfm.EvaluateBuildability(m, nil)
	if rep.Buildable || !hasRule(rep.Findings, "BUILD-GEOM-002") {
		t.Fatalf("expected BUILD-GEOM-002 for 5mm root spar, got %+v", rep)
	}

	// 2. NaN chord.
	m2, _ := refdata.Ref1C172()
	m2.Geometry.Wings[0].Sections[0].Chord = math.NaN()
	rep2 := dfm.EvaluateBuildability(m2, nil)
	if rep2.Buildable || !hasRule(rep2.Findings, "BUILD-GEOM-001") {
		t.Fatalf("expected BUILD-GEOM-001 for NaN chord, got %+v", rep2)
	}

	// 3. Extreme aspect ratio > 45.
	m3, _ := refdata.Ref1C172()
	m3.Geometry.Wings[0].Sections[1].SpanY = 60.0
	rep3 := dfm.EvaluateBuildability(m3, nil)
	if rep3.Buildable || !hasRule(rep3.Findings, "BUILD-GEOM-003") {
		t.Fatalf("expected BUILD-GEOM-003 for AR>45, got %+v", rep3)
	}

	// 4. Colliding symmetric tail (OriginCAD.Y < 0).
	m4, _ := refdata.Ref3F16()
	m4.Geometry.Wings[2].OriginCAD.Y = -0.5
	rep4 := dfm.EvaluateBuildability(m4, nil)
	if rep4.Buildable || !hasRule(rep4.Findings, "BUILD-GEOM-004") {
		t.Fatalf("expected BUILD-GEOM-004 for mirrored collision, got %+v", rep4)
	}
}

func TestEvaluateBuildabilityHardwareAndAirworthiness(t *testing.T) {
	m, _ := refdata.Ref1C172()
	hw := &hardware.HardwareLayout{
		FuelFraction: 1.0,
		Items: []hardware.HardwareItem{
			{
				ID:          "protruding_radar",
				Name:        "Oversized Radar",
				Mount:       hardware.MountInternal,
				PositionCAD: math3d.Vec3{X: 3.0, Y: 0, Z: 3.0}, // outside fuselage OML
				LengthM:     0.5, WidthM: 0.5, HeightM: 0.5,
				DryMassKg:    50,
				PowerDrawKW:  20, // exceeds 0 kW generation -> power deficit
				HeatRejectKW: 15, // exceeds 0 kW cooling -> thermal deficit
			},
			{
				ID:          "clashing_box",
				Name:        "Clashing Box",
				Mount:       hardware.MountInternal,
				PositionCAD: math3d.Vec3{X: 3.0, Y: 0, Z: 3.0}, // identical center -> 3D clash
				LengthM:     0.5, WidthM: 0.5, HeightM: 0.5,
				DryMassKg: 20,
			},
		},
	}
	rep := dfm.EvaluateBuildability(m, hw)
	if rep.Buildable {
		t.Fatalf("expected UNBUILDABLE with hardware protrusion/clash/power deficit, got %+v", rep)
	}
	for _, rule := range []string{"BUILD-HW-001", "BUILD-HW-002", "BUILD-SYS-001"} {
		if !hasRule(rep.Findings, rule) {
			t.Errorf("expected rule %s in findings, got %+v", rule, rep.Findings)
		}
	}

	// Missing propulsion on non-glider -> BUILD-AERO-002; glider tag -> BUILDABLE.
	mNoProp, _ := refdata.Ref1C172()
	mNoProp.Propulsion = nil
	repNoProp := dfm.EvaluateBuildability(mNoProp, nil)
	if repNoProp.Buildable || !hasRule(repNoProp.Findings, "BUILD-AERO-002") {
		t.Fatalf("expected BUILD-AERO-002 for missing propulsion, got %+v", repNoProp)
	}
	mNoProp.Meta.Classification = "glider"
	repGlider := dfm.EvaluateBuildability(mNoProp, nil)
	if !repGlider.Buildable {
		t.Fatalf("expected glider without propulsion to be BUILDABLE, got %+v", repGlider)
	}
}

func TestDFMNaNInfFailsClosed(t *testing.T) {
	in := dfm.DefaultCleanAuditInput("AS-CHAOS-B3", "AL 7075-T6")
	in.MinStructuralMoS = math.NaN()
	in.StaticClashMM = math.NaN()
	in.MaxBRepGapM = math.Inf(1)
	in.InsideBendRadiusMM = math.Inf(-1)
	in.DrapingShearDeg = math.NaN()
	in.MaxBuyToFlyRatio = math.NaN()

	rep := dfm.Validate(in, false)
	if rep.Passed || rep.ReleaseStatus == standards.ReleaseProduction || rep.HardBlocks < 6 {
		t.Fatalf("expected NaN/Inf inputs to fail closed with HARD_BLOCKs, got %+v", rep)
	}
	// Report must serialize to JSON cleanly (no NaN/Inf leaked into Finding fields).
	if _, err := json.Marshal(rep); err != nil {
		t.Fatalf("json.Marshal(rep) failed on NaN/Inf findings: %v", err)
	}
}

func TestEvaluateBuildabilityBG1OutOfOrderFuselageStations(t *testing.T) {
	t.Parallel()
	m, err := refdata.Ref3F16()
	if err != nil {
		t.Fatal(err)
	}
	m.Geometry.Fuselages[0].Sections = []model.FuselageSection{
		{StationX: 0.0, Width: 0.2, Height: 0.2},
		{StationX: 2.4, Width: 1.2, Height: 1.1},
		{StationX: 12.0, Width: 1.4, Height: 1.2},
		{StationX: 11.2, Width: 1.1, Height: 1.0}, // out-of-order
		{StationX: 14.8, Width: 0.5, Height: 0.5},
	}
	rep := dfm.EvaluateBuildability(m, nil)
	if rep.Buildable || !hasRule(rep.Findings, "BUILD-GEOM-001") {
		t.Fatalf("BG-1: expected BUILD-GEOM-001 for out-of-order StationX, got %+v", rep)
	}
}

func TestEvaluateBuildabilityBG2WingSweepAndSweepFracBounds(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name      string
		sweepRad  float64
		sweepFrac float64
	}{
		{name: "sweep +89 deg", sweepRad: 89.0 * math.Pi / 180.0, sweepFrac: 0.25},
		{name: "sweep -85 deg", sweepRad: -85.0 * math.Pi / 180.0, sweepFrac: 0.25},
		{name: "sweepFrac negative", sweepRad: 0.2, sweepFrac: -0.1},
		{name: "sweepFrac above 1", sweepRad: 0.2, sweepFrac: 1.05},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m, err := refdata.Ref1C172()
			if err != nil {
				t.Fatal(err)
			}
			m.Geometry.Wings[0].Sections[1].SweepRad = tc.sweepRad
			m.Geometry.Wings[0].Sections[1].SweepFrac = tc.sweepFrac
			rep := dfm.EvaluateBuildability(m, nil)
			if rep.Buildable || !hasRule(rep.Findings, "BUILD-GEOM-001") {
				t.Fatalf("BG-2 (%s): expected BUILD-GEOM-001, got %+v", tc.name, rep)
			}
		})
	}
}

func TestEvaluateBuildabilityBG3PairwiseWingOverlap(t *testing.T) {
	t.Parallel()
	m, err := refdata.Ref1C172()
	if err != nil {
		t.Fatal(err)
	}
	dup := m.Geometry.Wings[0]
	dup.ID = "main_wing_dup"
	m.Geometry.Wings = append(m.Geometry.Wings, dup)

	rep := dfm.EvaluateBuildability(m, nil)
	if rep.Buildable || !hasRule(rep.Findings, "BUILD-GEOM-004") {
		t.Fatalf("BG-3: expected BUILD-GEOM-004 for duplicate overlapping main_wing, got %+v", rep)
	}
}

func TestEvaluateBuildabilityBG4ZeroTotalMassRejected(t *testing.T) {
	t.Parallel()
	m, err := refdata.Ref1C172()
	if err != nil {
		t.Fatal(err)
	}
	m.MassItems = nil
	rep := dfm.EvaluateBuildability(m, nil)
	if rep.Buildable || !hasRule(rep.Findings, "BUILD-AERO-003") {
		t.Fatalf("BG-4: expected BUILD-AERO-003 when totalMass == 0, got %+v", rep)
	}

	// Providing valid internal hardware mass inside fuselage satisfies mass requirement.
	hw := &hardware.HardwareLayout{
		FuelFraction: 0.5,
		Items: []hardware.HardwareItem{
			{
				ID:          "avionics_bay",
				Name:        "Avionics",
				Mount:       hardware.MountInternal,
				PositionCAD: math3d.Vec3{X: 2.5, Y: 0, Z: 0.0},
				LengthM:     0.3,
				WidthM:      0.3,
				HeightM:     0.2,
				DryMassKg:   15.0,
			},
		},
	}
	repWithHW := dfm.EvaluateBuildability(m, hw)
	if !repWithHW.Buildable {
		t.Fatalf("BG-4: expected BUILDABLE when hardware provides positive mass, got %+v", repWithHW)
	}
}

func TestEvaluateBuildabilityBG5SweptWingStripAndVStabMirror(t *testing.T) {
	t.Parallel()
	// 1. Floating hstab positioned inside a swept wing's coarse AABB but 2m away from the actual swept wing strip.
	m, err := refdata.Ref3F16()
	if err != nil {
		t.Fatal(err)
	}
	// Place hstab outboard at Y=3.0 (inside main wing's Y=[0,4.57] and X=[5.4,10.5] AABB)
	// but forward at X=5.6 where the 40-deg swept wing LE is already past X=7.9.
	m.Geometry.Wings[2].OriginCAD = math3d.Vec3{X: 5.6, Y: 3.0, Z: 0.0}
	m.Geometry.Wings[2].Sections[0].Chord = 0.8
	m.Geometry.Wings[2].Sections[1].Chord = 0.5
	rep := dfm.EvaluateBuildability(m, nil)
	if rep.Buildable || !hasRule(rep.Findings, "BUILD-CONN-001") {
		t.Fatalf("BG-5: expected BUILD-CONN-001 for floating hstab inside swept wing AABB, got %+v", rep)
	}

	// 2. Symmetric twin vstab (-Y mirror) supporting a negative-Y attached hstab.
	mTwin, err := refdata.Ref1C172()
	if err != nil {
		t.Fatal(err)
	}
	// Convert vstab into twin symmetric fins at Y=±0.20 (touching tailcone) and mount hstab on left (-Y) fin tip.
	mTwin.Geometry.Wings[2].Symmetric = true
	mTwin.Geometry.Wings[2].OriginCAD = math3d.Vec3{X: 6.75, Y: 0.20, Z: 0.15}
	mTwin.Geometry.Wings[1].Symmetric = false
	mTwin.Geometry.Wings[1].OriginCAD = math3d.Vec3{X: 7.30, Y: -0.20, Z: 1.50}
	mTwin.Geometry.Wings[1].Sections[0].Chord = 0.72
	mTwin.Geometry.Wings[1].Sections[1].Chord = 0.50
	repTwin := dfm.EvaluateBuildability(mTwin, nil)
	if !repTwin.Buildable {
		t.Fatalf("BG-5: expected BUILDABLE for hstab attached to mirrored -Y symmetric vstab, got %+v", repTwin)
	}
}

func TestEvaluateBuildabilityBG6SmallTacticalUAVPasses(t *testing.T) {
	t.Parallel()
	uav := &model.AircraftModel{
		Meta: model.AircraftMetadata{
			Name:           "Tactical UAV 1.8m",
			Classification: "uav",
		},
		Ref: model.ReferenceGeom{
			SRef:   0.324,
			BRef:   1.80,
			CRef:   0.18,
			MRCCAD: math3d.Vec3{X: 0.45, Y: 0, Z: 0},
		},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{
				{
					ID: "uav_fus",
					Sections: []model.FuselageSection{
						{StationX: 0.0, Width: 0.06, Height: 0.06},
						{StationX: 0.35, Width: 0.14, Height: 0.12},
						{StationX: 0.85, Width: 0.10, Height: 0.10},
						{StationX: 1.25, Width: 0.05, Height: 0.05},
					},
				},
			},
			Wings: []model.WingSpec{
				{
					ID:        "main_wing",
					Role:      "main_wing",
					Symmetric: true,
					OriginCAD: math3d.Vec3{X: 0.38, Y: 0, Z: 0.02},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 0.18, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}, SweepFrac: 0.25},
						{SpanY: 0.90, Chord: 0.14, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}, SweepFrac: 0.25},
					},
				},
				{
					ID:        "vtail",
					Role:      "vtail",
					Symmetric: true,
					OriginCAD: math3d.Vec3{X: 1.05, Y: 0, Z: 0.02},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 0.12, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}, SweepFrac: 0.25},
						{SpanY: 0.28, Chord: 0.08, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}, SweepFrac: 0.25},
					},
				},
			},
		},
		Propulsion: []model.PropulsionSpec{
			{ID: "electric_pusher", Count: 1, MaxThrustN: 25.0},
		},
		MassItems: []model.MassItem{
			{ID: "airframe_battery", MassKg: 4.2, CGCAD: math3d.Vec3{X: 0.45, Y: 0, Z: 0}},
		},
	}

	rep := dfm.EvaluateBuildability(uav, nil)
	if !rep.Buildable || rep.Status != dfm.StatusBuildable {
		t.Fatalf("BG-6: expected 1.8m tactical UAV (21.6mm root spar) to be BUILDABLE, got %+v", rep)
	}
}

func TestEvaluateBuildabilityBG7CustomAirfoilCodeNotMisread(t *testing.T) {
	t.Parallel()
	for _, code := range []string{"custom_v01", "af_02"} {
		t.Run(code, func(t *testing.T) {
			t.Parallel()
			m, err := refdata.Ref1C172()
			if err != nil {
				t.Fatal(err)
			}
			m.Geometry.Wings[0].Sections[0].Airfoil = model.AirfoilSpec{
				Type: "custom",
				Code: code,
			}
			rep := dfm.EvaluateBuildability(m, nil)
			if !rep.Buildable {
				t.Fatalf("BG-7: custom airfoil %q should default to safe t/c and be BUILDABLE, got %+v", code, rep)
			}
		})
	}

	// Recognized NACA code with 1% thickness still triggers BUILD-GEOM-002.
	mThin, err := refdata.Ref1C172()
	if err != nil {
		t.Fatal(err)
	}
	mThin.Geometry.Wings[0].Sections[0].Airfoil = model.AirfoilSpec{
		Type: "naca4",
		Code: "0001",
	}
	repThin := dfm.EvaluateBuildability(mThin, nil)
	if repThin.Buildable || !hasRule(repThin.Findings, "BUILD-GEOM-002") {
		t.Fatalf("BG-7: recognized NACA 0001 (1%% t/c) should trigger BUILD-GEOM-002, got %+v", repThin)
	}
}

func TestEvaluateBuildabilityBG8VTailWingParentAndArchetypeTags(t *testing.T) {
	t.Parallel()
	// 1. Wing-mounted vtail attaches cleanly to main_wing via allowWingParent.
	m, err := refdata.Ref1C172()
	if err != nil {
		t.Fatal(err)
	}
	m.Geometry.Wings = []model.WingSpec{
		m.Geometry.Wings[0],
		{
			ID:        "boom_vtail",
			Role:      "vtail",
			Symmetric: true,
			OriginCAD: math3d.Vec3{X: 2.40, Y: 1.50, Z: -0.05}, // attached directly on main_wing at Y=1.50
			Sections: []model.WingSection{
				{SpanY: 0.0, Chord: 1.20, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}, SweepFrac: 0.25},
				{SpanY: 1.60, Chord: 0.70, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}, SweepFrac: 0.25},
			},
		},
	}
	repVTail := dfm.EvaluateBuildability(m, nil)
	if !repVTail.Buildable {
		t.Fatalf("BG-8: wing-mounted vtail should be BUILDABLE, got %+v", repVTail)
	}

	// 2. Flying wing / tailless glider passes without empennage or propulsion blockers.
	for _, tag := range []string{"tailless", "flying_wing", "flying wing"} {
		t.Run(tag, func(t *testing.T) {
			t.Parallel()
			fw, err := refdata.Ref1C172()
			if err != nil {
				t.Fatal(err)
			}
			fw.Geometry.Wings = fw.Geometry.Wings[:1] // main_wing only
			fw.Propulsion = nil
			fw.Meta.Tags = []string{tag, "glider"}
			rep := dfm.EvaluateBuildability(fw, nil)
			if !rep.Buildable {
				t.Fatalf("BG-8 (%s + glider): expected BUILDABLE, got %+v", tag, rep)
			}
		})
	}
}

func TestEvaluateBuildabilityAll5ReferenceJetsWithDefaultHardwarePass(t *testing.T) {
	t.Parallel()
	refs := loadAll5RefJets(t)
	for name, m := range refs {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			hw := hardware.DefaultLayoutForModel(m)
			rep := dfm.EvaluateBuildability(m, hw)
			if !rep.Buildable || rep.BlockerCount != 0 {
				t.Fatalf("%s with default hardware expected BUILDABLE (0 blockers), got status=%s blockers=%d findings=%+v",
					name, rep.Status, rep.BlockerCount, rep.Findings)
			}
		})
	}
}

func TestEvaluateBuildabilityPropulsionPlumbingRules(t *testing.T) {
	t.Parallel()

	// 1. BUILD-PROP-001: Internal engine without air intake tunnel.
	t.Run("BUILD-PROP-001 missing intake", func(t *testing.T) {
		t.Parallel()
		m, err := refdata.Ref3F16()
		if err != nil {
			t.Fatal(err)
		}
		hw := hardware.DefaultLayoutForModel(m)
		if !hw.Remove("chin_intake_duct") {
			t.Fatal("failed to remove chin_intake_duct")
		}
		rep := dfm.EvaluateBuildability(m, hw)
		if rep.Buildable || !hasRule(rep.Findings, "BUILD-PROP-001") {
			t.Fatalf("expected UNBUILDABLE with BUILD-PROP-001, got %+v", rep)
		}
	})

	// 2. BUILD-PROP-002: Internal jet engine buried >1.5m forward of tail with no exhaust shroud.
	t.Run("BUILD-PROP-002 trapped exhaust", func(t *testing.T) {
		t.Parallel()
		m, err := refdata.Ref3F16()
		if err != nil {
			t.Fatal(err)
		}
		hw := hardware.DefaultLayoutForModel(m)
		if !hw.Remove("exhaust_nozzle") {
			t.Fatal("failed to remove exhaust_nozzle")
		}
		eng := hw.Find("main_engine")
		if eng == nil {
			t.Fatal("missing main_engine")
		}
		eng.PositionCAD.X -= 2.0 // bury aft face > 1.5m forward of fuselage tail
		rep := dfm.EvaluateBuildability(m, hw)
		if rep.Buildable || !hasRule(rep.Findings, "BUILD-PROP-002") {
			t.Fatalf("expected UNBUILDABLE with BUILD-PROP-002, got %+v", rep)
		}
		// Adding exhaust_tailpipe_shroud clears BUILD-PROP-002.
		if _, err := hw.AddFromCatalog("exhaust_tailpipe_shroud", "tailpipe_shroud", math3d.Vec3{X: 13.8, Y: 0, Z: 0}, false); err != nil {
			t.Fatal(err)
		}
		repFixed := dfm.EvaluateBuildability(m, hw)
		if hasRule(repFixed.Findings, "BUILD-PROP-002") {
			t.Fatalf("expected exhaust_tailpipe_shroud to clear BUILD-PROP-002, got %+v", repFixed.Findings)
		}
	})

	// 3. BUILD-PROP-003: Non-electric engine with zero fuel capacity.
	t.Run("BUILD-PROP-003 fuel starvation", func(t *testing.T) {
		t.Parallel()
		m, err := refdata.Ref3F16()
		if err != nil {
			t.Fatal(err)
		}
		hw := hardware.DefaultLayoutForModel(m)
		if !hw.Remove("main_fuel_tank") {
			t.Fatal("failed to remove main_fuel_tank")
		}
		rep := dfm.EvaluateBuildability(m, hw)
		if rep.Buildable || !hasRule(rep.Findings, "BUILD-PROP-003") {
			t.Fatalf("expected UNBUILDABLE with BUILD-PROP-003, got %+v", rep)
		}
	})

	// 4. BUILD-PROP-004: Restricted intake capture area (<85%) or bend (>45 deg).
	t.Run("BUILD-PROP-004 restricted intake warning", func(t *testing.T) {
		t.Parallel()
		m, err := refdata.Ref3F16()
		if err != nil {
			t.Fatal(err)
		}
		hw := hardware.DefaultLayoutForModel(m)
		duct := hw.Find("chin_intake_duct")
		duct.CaptureAreaM2 = 0.15
		duct.DuctBendDeg = 52.0
		rep := dfm.EvaluateBuildability(m, hw)
		if !rep.Buildable {
			t.Fatalf("BUILD-PROP-004 should be non-blocking warning, got %+v", rep)
		}
		if !hasRule(rep.Findings, "BUILD-PROP-004") {
			t.Fatalf("expected BUILD-PROP-004 warning, got %+v", rep.Findings)
		}
	})

	// 5. BUILD-FUEL-001: Fuel burn CG travel > 8% MAC.
	t.Run("BUILD-FUEL-001 excessive CG travel warning", func(t *testing.T) {
		t.Parallel()
		m, err := refdata.Ref3F16()
		if err != nil {
			t.Fatal(err)
		}
		hw := hardware.DefaultLayoutForModel(m)
		tank := hw.Find("main_fuel_tank")
		tank.FuelCapacityKg = 9000.0
		tank.PositionCAD.X = 3.5 // far forward of CG to induce >8% MAC shift
		rep := dfm.EvaluateBuildability(m, hw)
		if !hasRule(rep.Findings, "BUILD-FUEL-001") {
			t.Fatalf("expected BUILD-FUEL-001 warning, got %+v", rep.Findings)
		}
	})

	// 6. BUILD-SYS-002: Control surfaces defined with zero flight-control actuators.
	t.Run("BUILD-SYS-002 missing actuators warning", func(t *testing.T) {
		t.Parallel()
		m, err := refdata.Ref3F16()
		if err != nil {
			t.Fatal(err)
		}
		hw := hardware.DefaultLayoutForModel(m)
		rep := dfm.EvaluateBuildability(m, hw)
		if !rep.Buildable || !hasRule(rep.Findings, "BUILD-SYS-002") {
			t.Fatalf("expected non-blocking BUILD-SYS-002 warning, got %+v", rep)
		}
		if _, err := hw.AddFromCatalog("actuator_hyd_servo", "primary_actuator", math3d.Vec3{X: 11.0, Y: 0.2, Z: 0}, false); err != nil {
			t.Fatal(err)
		}
		repWithAct := dfm.EvaluateBuildability(m, hw)
		if hasRule(repWithAct.Findings, "BUILD-SYS-002") {
			t.Fatalf("expected actuator_hyd_servo to clear BUILD-SYS-002, got %+v", repWithAct.Findings)
		}
	})
}

func TestEvaluateBuildabilityBUILDGEOM005UnsealedHolesAndCanopySeams(t *testing.T) {
	t.Parallel()

	newMatchingCanopy := func(centerZ, width float64) model.FuselageSpec {
		return model.FuselageSpec{
			ID:        "cockpit_canopy",
			Name:      "Cockpit Canopy",
			Role:      "canopy",
			OriginCAD: math3d.Vec3{X: 0, Y: 0, Z: 0},
			Sections: []model.FuselageSection{
				{StationX: 2.2, CenterZ: centerZ, Width: width, Height: 0.45, Shape: "ellipse"},
				{StationX: 3.2, CenterZ: centerZ, Width: width, Height: 0.55, Shape: "ellipse"},
				{StationX: 4.6, CenterZ: centerZ, Width: width, Height: 0.40, Shape: "ellipse"},
			},
		}
	}

	t.Run("open 180..360 cheek hole under narrow canopy blocked", func(t *testing.T) {
		t.Parallel()
		m, err := refdata.Ref3F16()
		if err != nil {
			t.Fatal(err)
		}
		m.Geometry.Fuselages[0].Sections[1].OpenLoop = true
		m.Geometry.Fuselages[0].Sections[1].OpenArcStartDeg = 180
		m.Geometry.Fuselages[0].Sections[1].OpenArcEndDeg = 360
		m.Geometry.Fuselages = append(m.Geometry.Fuselages, newMatchingCanopy(0.62, 0.82))

		rep := dfm.EvaluateBuildability(m, nil)
		if rep.Buildable || !hasRule(rep.Findings, "BUILD-GEOM-005") {
			t.Fatalf("expected UNBUILDABLE with BUILD-GEOM-005 for 180..360 cheek hole, got %+v", rep)
		}
		if !containsStr(rep.FailingComponentIDs, "fuselage") {
			t.Fatalf("expected fuselage in FailingComponentIDs, got %+v", rep.FailingComponentIDs)
		}
	})

	t.Run("properly sealed recessed cockpit bay 128..412 passes", func(t *testing.T) {
		t.Parallel()
		m, err := refdata.Ref3F16()
		if err != nil {
			t.Fatal(err)
		}
		m.Geometry.Fuselages[0].Sections[1].OpenLoop = true
		m.Geometry.Fuselages[0].Sections[1].OpenArcStartDeg = 128
		m.Geometry.Fuselages[0].Sections[1].OpenArcEndDeg = 412
		m.Geometry.Fuselages = append(m.Geometry.Fuselages, newMatchingCanopy(0.62, 0.82))

		rep := dfm.EvaluateBuildability(m, nil)
		if hasRule(rep.Findings, "BUILD-GEOM-005") {
			t.Fatalf("expected 0 BUILD-GEOM-005 findings for sealed 128..412 cockpit bay, got %+v", rep.Findings)
		}
		if !rep.Buildable || rep.BlockerCount != 0 {
			t.Fatalf("expected BUILDABLE for sealed cockpit bay, got %+v", rep)
		}
	})

	t.Run("open fuselage cutout with no canopy blocked", func(t *testing.T) {
		t.Parallel()
		m, err := refdata.Ref3F16()
		if err != nil {
			t.Fatal(err)
		}
		m.Geometry.Fuselages[0].Sections[1].OpenLoop = true
		m.Geometry.Fuselages[0].Sections[1].OpenArcStartDeg = 128
		m.Geometry.Fuselages[0].Sections[1].OpenArcEndDeg = 412

		rep := dfm.EvaluateBuildability(m, nil)
		if rep.Buildable || !hasRule(rep.Findings, "BUILD-GEOM-005") {
			t.Fatalf("expected UNBUILDABLE with BUILD-GEOM-005 for uncovered open cutout, got %+v", rep)
		}
		if !containsStr(rep.FailingComponentIDs, "fuselage") {
			t.Fatalf("expected fuselage in FailingComponentIDs, got %+v", rep.FailingComponentIDs)
		}
	})

	t.Run("floating canopy 0.25m above fuselage spine blocked", func(t *testing.T) {
		t.Parallel()
		m, err := refdata.Ref3F16()
		if err != nil {
			t.Fatal(err)
		}
		// Primary F-16 spine at canopy midX=3.4m is ~0.73m; CenterZ=0.98m floats +0.25m above spine.
		m.Geometry.Fuselages = append(m.Geometry.Fuselages, newMatchingCanopy(0.98, 0.82))

		rep := dfm.EvaluateBuildability(m, nil)
		if rep.Buildable || !hasRule(rep.Findings, "BUILD-GEOM-005") {
			t.Fatalf("expected UNBUILDABLE with BUILD-GEOM-005 for floating canopy, got %+v", rep)
		}
		if !containsStr(rep.FailingComponentIDs, "cockpit_canopy") {
			t.Fatalf("expected cockpit_canopy in FailingComponentIDs, got %+v", rep.FailingComponentIDs)
		}
	})

	t.Run("interior pinched zero-width fuselage station blocked", func(t *testing.T) {
		t.Parallel()
		m, err := refdata.Ref3F16()
		if err != nil {
			t.Fatal(err)
		}
		m.Geometry.Fuselages[0].Sections[2].Width = 0.0

		rep := dfm.EvaluateBuildability(m, nil)
		if rep.Buildable || !hasRule(rep.Findings, "BUILD-GEOM-005") {
			t.Fatalf("expected UNBUILDABLE with BUILD-GEOM-005 for pinched interior station, got %+v", rep)
		}
		if !containsStr(rep.FailingComponentIDs, "fuselage") {
			t.Fatalf("expected fuselage in FailingComponentIDs, got %+v", rep.FailingComponentIDs)
		}
	})

	t.Run("freeform ContourYZ interior station with zero Width/Height passes", func(t *testing.T) {
		t.Parallel()
		m, err := refdata.Ref3F16()
		if err != nil {
			t.Fatal(err)
		}
		m.Geometry.Fuselages[0].Sections[2].Width = 0
		m.Geometry.Fuselages[0].Sections[2].Height = 0
		m.Geometry.Fuselages[0].Sections[2].ContourYZ = [][2]float64{
			{0.9, 0.0},
			{0.0, 0.7},
			{-0.9, 0.0},
			{0.0, -0.7},
		}

		rep := dfm.EvaluateBuildability(m, nil)
		if hasRule(rep.Findings, "BUILD-GEOM-005") {
			t.Fatalf("expected 0 BUILD-GEOM-005 findings for valid ContourYZ interior station, got %+v", rep.Findings)
		}
	})
}

func TestEvaluateBuildabilityFloatingExternalStoreAdvisory(t *testing.T) {
	t.Parallel()

	m, err := refdata.Ref3F16()
	if err != nil {
		t.Fatal(err)
	}

	missile := hardware.HardwareItem{
		ID:          "underwing_amraam",
		CatalogID:   "aim120d_amraam",
		Name:        "AIM-120D AMRAAM",
		Category:    hardware.CategoryWeapons,
		Mount:       hardware.MountExternal,
		Symmetric:   true,
		PositionCAD: math3d.Vec3{X: 8.5, Y: 2.6, Z: -0.65},
		LengthM:     3.66,
		WidthM:      0.178,
		HeightM:     0.178,
		DryMassKg:   152.0,
	}

	// 1. Floating missile >0.14m below wing with no pylon emits BUILD-HW-004 WARNING (non-blocking).
	repFloating := dfm.EvaluateBuildability(m, &hardware.HardwareLayout{
		FuelFraction: 1.0,
		Items:        []hardware.HardwareItem{missile},
	})
	if !repFloating.Buildable {
		t.Fatalf("expected BUILD-HW-004 to be advisory (Buildable=true), got %+v", repFloating)
	}
	if !hasRule(repFloating.Findings, "BUILD-HW-004") {
		t.Fatalf("expected BUILD-HW-004 warning for floating underwing missile, got %+v", repFloating.Findings)
	}
	for _, f := range repFloating.Findings {
		if f.RuleID == "BUILD-HW-004" && f.Severity != dfm.SeverityWarning {
			t.Fatalf("expected BUILD-HW-004 severity WARNING, got %s", f.Severity)
		}
	}

	// 2. Adding a wing_pylon_launcher directly above the missile clears BUILD-HW-004.
	pylon := hardware.HardwareItem{
		ID:          "underwing_pylon",
		CatalogID:   "wing_pylon_launcher",
		Name:        "Aerodynamic Underwing Weapons Pylon + LAU-128 Slider Rail",
		Category:    hardware.CategoryWeapons,
		Mount:       hardware.MountExternal,
		Symmetric:   true,
		PositionCAD: math3d.Vec3{X: 8.5, Y: 2.6, Z: -0.36},
		LengthM:     2.65,
		WidthM:      0.18,
		HeightM:     0.36,
		DryMassKg:   68.0,
	}
	repMounted := dfm.EvaluateBuildability(m, &hardware.HardwareLayout{
		FuelFraction: 1.0,
		Items:        []hardware.HardwareItem{pylon, missile},
	})
	if !repMounted.Buildable {
		t.Fatalf("expected aircraft with pylon+missile to be buildable, got %+v", repMounted)
	}
	if hasRule(repMounted.Findings, "BUILD-HW-004") {
		t.Fatalf("expected 0 BUILD-HW-004 warnings when wing_pylon_launcher supports missile, got %+v", repMounted.Findings)
	}
}

func TestEvaluateBuildabilityExhaustPlumeThermalRules(t *testing.T) {
	t.Parallel()

	t.Run("BUILD-PROP-005 blocks metal-melting tail impingement", func(t *testing.T) {
		t.Parallel()
		m, err := refdata.Ref3F16()
		if err != nil {
			t.Fatal(err)
		}
		m.Structure.MaterialSpec = "AMS-4045 (7075-T6)"
		// Mount a horizontal tail directly in the aft exhaust plume cone at X=15.0..16.4, Z=0.
		m.Geometry.Wings = append(m.Geometry.Wings, model.WingSpec{
			ID:        "plume_blocked_tail",
			Name:      "Plume Blocked Tail",
			Role:      "hstab",
			Symmetric: true,
			OriginCAD: math3d.Vec3{X: 14.9, Y: 0.0, Z: 0.0},
			Sections: []model.WingSection{
				{SpanY: 0.0, Chord: 1.4, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0010"}, SweepFrac: 0.25},
				{SpanY: 1.6, Chord: 0.8, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0010"}, SweepFrac: 0.25},
			},
		})
		hw := hardware.DefaultLayoutForModel(m)
		rep := dfm.EvaluateBuildability(m, hw)
		if rep.Buildable || rep.BlockerCount == 0 {
			t.Fatalf("expected UNBUILDABLE with BUILD-PROP-005 blocker, got %+v", rep)
		}
		foundBlocker := false
		for _, f := range rep.Findings {
			if f.RuleID == "BUILD-PROP-005" && f.Severity == dfm.SeverityBlock && f.PartNumber == "plume_blocked_tail" {
				foundBlocker = true
				if !strings.Contains(f.Message, "plume_temp_k=") || !strings.Contains(f.Message, "material_limit_k=") || !strings.Contains(f.Message, "impingement_x_m=") {
					t.Errorf("BUILD-PROP-005 message missing required numeric metrics: %q", f.Message)
				}
				if f.RemediationHint == "" {
					t.Errorf("BUILD-PROP-005 missing numeric remediation hint")
				}
			}
		}
		if !foundBlocker {
			t.Fatalf("expected BUILD-PROP-005 HARD_BLOCK on plume_blocked_tail, got %+v", rep.Findings)
		}
	})

	t.Run("BUILD-PROP-006 warns on engine-to-shroud gap > 120mm", func(t *testing.T) {
		t.Parallel()
		m, err := refdata.Ref3F16()
		if err != nil {
			t.Fatal(err)
		}
		hw := hardware.DefaultLayoutForModel(m)
		nozzle := hw.Find("exhaust_nozzle")
		if nozzle == nil {
			t.Fatal("missing exhaust_nozzle in F-16 default layout")
		}
		nozzle.PositionCAD.X += 0.25 // widen gap well past 120mm
		rep := dfm.EvaluateBuildability(m, hw)
		if !hasRule(rep.Findings, "BUILD-PROP-006") {
			t.Fatalf("expected BUILD-PROP-006 warning for shroud gap > 120mm, got %+v", rep.Findings)
		}
		for _, f := range rep.Findings {
			if f.RuleID == "BUILD-PROP-006" && f.Severity != dfm.SeverityWarning {
				t.Errorf("expected BUILD-PROP-006 severity WARNING, got %s", f.Severity)
			}
		}
	})
}

func TestEvaluateBuildabilityOpenIntakeApertureGate(t *testing.T) {
	t.Parallel()

	makeTwinNacelleJet := func(canardX float64) *model.AircraftModel {
		m, err := refdata.Ref3F16()
		if err != nil {
			t.Fatal(err)
		}
		// Side-mounted OpenNose engine nacelle centered at Y=+0.95 m, Z=-0.75 m (clear of F-16 LERX/main_wing), intake lip at X=5.5 m.
		m.Geometry.Fuselages = append(m.Geometry.Fuselages, model.FuselageSpec{
			ID:        "port_nacelle",
			Name:      "Port Nacelle",
			OriginCAD: math3d.Vec3{X: 5.5, Y: 0.95, Z: -0.75},
			OpenNose:  true,
			OpenAft:   true,
			Sections: []model.FuselageSection{
				{StationX: 0.0, CenterZ: 0.0, Width: 0.90, Height: 0.80, Shape: "ellipse"},
				{StationX: 4.5, CenterZ: 0.0, Width: 0.90, Height: 0.80, Shape: "ellipse"},
			},
		})
		// Symmetric canard mounted on primary fuselage centerline extending across Y=0..2.2 m at nacelle Z.
		m.Geometry.Wings = append(m.Geometry.Wings, model.WingSpec{
			ID:        "fore_canard",
			Name:      "Fore Canard",
			Role:      "canard",
			Symmetric: true,
			OriginCAD: math3d.Vec3{X: canardX, Y: 0.0, Z: -0.75},
			Sections: []model.WingSection{
				{SpanY: 0.0, Chord: 1.1, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0006"}, SweepFrac: 0.25},
				{SpanY: 2.2, Chord: 0.5, SweepRad: 25.0 * math.Pi / 180.0, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0006"}, SweepFrac: 0.25},
			},
		})
		return m
	}

	t.Run("canard slicing through OpenNose nacelle triggers BUILD-GEOM-006", func(t *testing.T) {
		t.Parallel()
		// Canard X=4.9..6.0 slices straight across OpenNose intake lip at X=5.5, Y=0.95.
		m := makeTwinNacelleJet(4.9)
		rep := dfm.EvaluateBuildability(m, nil)
		if rep.Buildable || !hasRule(rep.Findings, "BUILD-GEOM-006") {
			t.Fatalf("expected BUILD-GEOM-006 blocker when canard slices OpenNose intake, got %+v", rep)
		}
		if !containsStr(rep.FailingComponentIDs, "fore_canard") {
			t.Fatalf("expected fore_canard in FailingComponentIDs, got %v", rep.FailingComponentIDs)
		}
	})

	t.Run("canard cleanly forward of OpenNose intake passes BUILD-GEOM-006", func(t *testing.T) {
		t.Parallel()
		// Canard X=3.2..4.3 sits well forward of intake lip X=5.5 (clearance > 0.25m).
		m := makeTwinNacelleJet(3.2)
		rep := dfm.EvaluateBuildability(m, nil)
		if hasRule(rep.Findings, "BUILD-GEOM-006") {
			t.Fatalf("expected no BUILD-GEOM-006 when canard is cleanly forward of intake, got %+v", rep.Findings)
		}
	})

	t.Run("wing starting cleanly outside outer nacelle radius passes BUILD-GEOM-006", func(t *testing.T) {
		t.Parallel()
		m, err := refdata.Ref3F16()
		if err != nil {
			t.Fatal(err)
		}
		m.Geometry.Fuselages = append(m.Geometry.Fuselages, model.FuselageSpec{
			ID:        "side_nacelle",
			Name:      "Side Nacelle",
			OriginCAD: math3d.Vec3{X: 5.5, Y: 0.95, Z: -0.75},
			OpenNose:  true,
			Sections: []model.FuselageSection{
				{StationX: 0.0, CenterZ: 0.0, Width: 0.90, Height: 0.80, Shape: "ellipse"},
				{StationX: 4.5, CenterZ: 0.0, Width: 0.90, Height: 0.80, Shape: "ellipse"},
			},
		})
		// Winglet/outboard stub starting at Y = 0.95 + 0.45 = 1.40 (>= 0.90*halfW outside nacelle).
		m.Geometry.Wings = append(m.Geometry.Wings, model.WingSpec{
			ID:        "outboard_stub",
			Name:      "Outboard Stub",
			Role:      "canard",
			Symmetric: false,
			OriginCAD: math3d.Vec3{X: 5.2, Y: 1.40, Z: -0.75},
			Sections: []model.WingSection{
				{SpanY: 0.0, Chord: 1.0, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0006"}, SweepFrac: 0.25},
				{SpanY: 1.2, Chord: 0.5, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0006"}, SweepFrac: 0.25},
			},
		})
		rep := dfm.EvaluateBuildability(m, nil)
		if hasRule(rep.Findings, "BUILD-GEOM-006") {
			t.Fatalf("expected no BUILD-GEOM-006 for wing starting outside outer nacelle radius, got %+v", rep.Findings)
		}
	})
}

func TestShellThicknessAndRotatedHardwareDFM(t *testing.T) {
	m, err := refdata.Ref3F16()
	if err != nil {
		t.Fatal(err)
	}

	// 1. Realistic 6.0 mm fuselage wall & 4.5 mm wing skin pass cleanly.
	mOK, _ := m.Clone()
	mOK.Geometry.Fuselages[0].SetWallThicknessMM(6.0)
	mOK.Geometry.Wings[0].SetSkinThicknessMM(4.5)
	repOK := dfm.EvaluateBuildability(mOK, nil)
	if hasRule(repOK.Findings, "BUILD-STRUCT-001") || hasRule(repOK.Findings, "BUILD-STRUCT-002") {
		t.Fatalf("expected 0 thickness findings for realistic 6mm/4.5mm gauge, got %+v", repOK.Findings)
	}

	// 2. Paper-thin 0.4 mm fuselage wall triggers BUILD-STRUCT-001 blocker.
	mThin, _ := m.Clone()
	mThin.Geometry.Fuselages[0].SetWallThicknessMM(0.4)
	repThin := dfm.EvaluateBuildability(mThin, nil)
	if repThin.Buildable || !hasRule(repThin.Findings, "BUILD-STRUCT-001") {
		t.Fatalf("expected BUILD-STRUCT-001 blocker for 0.4 mm fuselage wall, got %+v", repThin)
	}

	// 3. Paper-thin 0.5 mm wing skin triggers BUILD-STRUCT-001 blocker.
	mThinWing, _ := m.Clone()
	mThinWing.Geometry.Wings[0].SetSkinThicknessMM(0.5)
	repThinWing := dfm.EvaluateBuildability(mThinWing, nil)
	if repThinWing.Buildable || !hasRule(repThinWing.Findings, "BUILD-STRUCT-001") {
		t.Fatalf("expected BUILD-STRUCT-001 blocker for 0.5 mm wing skin, got %+v", repThinWing)
	}

	// 4. Excessive 150 mm wall triggers BUILD-STRUCT-002 warning.
	mHeavy, _ := m.Clone()
	mHeavy.Geometry.Fuselages[0].SetWallThicknessMM(150.0)
	repHeavy := dfm.EvaluateBuildability(mHeavy, nil)
	if !hasRule(repHeavy.Findings, "BUILD-STRUCT-002") {
		t.Fatalf("expected BUILD-STRUCT-002 warning for 150 mm fuselage wall, got %+v", repHeavy.Findings)
	}

	// 5. Rotated internal OEM gun (90 deg yaw) protrudes outside F-16 fuselage and triggers BUILD-HW-001.
	hw := &hardware.HardwareLayout{FuelFraction: 1.0}
	it, err := hw.AddFromCatalog("gun_m61a2_vulcan", "gun_rot", math3d.Vec3{X: 7.0, Y: 0, Z: 0}, false)
	if err != nil {
		t.Fatalf("AddFromCatalog(gun_m61a2_vulcan): %v", err)
	}
	it.RotationDeg = math3d.Vec3{Z: 90.0}
	repRot := dfm.EvaluateBuildability(m, hw)
	if !hasRule(repRot.Findings, "BUILD-HW-001") {
		t.Fatalf("expected BUILD-HW-001 protrusion when 1.88m gun is yawed 90 deg inside narrow fuselage, got %+v", repRot.Findings)
	}
}
