package dfm_test

import (
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/dfm"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"math"
	"strings"
	"testing"
)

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
