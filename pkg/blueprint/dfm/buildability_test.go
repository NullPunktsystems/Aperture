package dfm_test

import (
	"encoding/json"
	"math"
	"strings"
	"testing"

	"github.com/cinderflaer/aperture/pkg/blueprint/dfm"
	"github.com/cinderflaer/aperture/pkg/blueprint/standards"
	"github.com/cinderflaer/aperture/pkg/hardware"
	"github.com/cinderflaer/aperture/pkg/math3d"
	"github.com/cinderflaer/aperture/pkg/model"
	radarbridge "github.com/cinderflaer/aperture/pkg/radar/bridge"
	"github.com/cinderflaer/aperture/pkg/refdata"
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
				DryMassKg:   50,
				PowerDrawKW: 20, // exceeds 0 kW generation -> power deficit
				HeatRejectKW: 15, // exceeds 0 kW cooling -> thermal deficit
			},
			{
				ID:          "clashing_box",
				Name:        "Clashing Box",
				Mount:       hardware.MountInternal,
				PositionCAD: math3d.Vec3{X: 3.0, Y: 0, Z: 3.0}, // identical center -> 3D clash
				LengthM:     0.5, WidthM: 0.5, HeightM: 0.5,
				DryMassKg:   20,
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
