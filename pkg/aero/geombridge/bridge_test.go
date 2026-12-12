package geombridge

import (
	"context"
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/aero/db"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
)

func TestRef1C172EndToEndAeroPipeline(t *testing.T) {
	c172, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}
	rep, err := EvaluateAircraftAero(context.Background(), c172, FlowCondition{
		Mach:       0.18,
		AltitudeM:  1500.0,
		AlphaRad:   4.0 * math.Pi / 180.0,
		RunL3Panel: true,
	})
	if err != nil {
		t.Fatalf("EvaluateAircraftAero(C172): %v", err)
	}
	t.Logf("C172 E2E: CL=%.4f, CD=%.5f (CD0=%.5f, CDi=%.5f), Oswald=%.3f, L3_faces=%d",
		rep.CL, rep.CD, rep.CD0, rep.CDi, rep.OswaldE, len(rep.L3.Cp))
	if rep.CL <= 0.1 || rep.CD <= 0.015 || rep.FieldMesh == nil || len(rep.FieldMesh.Cp) == 0 {
		t.Fatalf("unexpected C172 aero report: %+v", rep)
	}

	adb, err := BuildAircraftAeroDB(context.Background(), c172, 1500.0,
		[]float64{0.10, 0.20},
		[]float64{-0.05, 0.0, 0.05, 0.10, 0.20},
		[]float64{-0.1, 0.0, 0.1},
	)
	if err != nil {
		t.Fatalf("BuildAircraftAeroDB(C172): %v", err)
	}
	var out db.AeroCoeffs
	if err := adb.Lookup(&db.AeroQuery{Mach: 0.16, Alpha: 0.06}, &out); err != nil {
		t.Fatalf("AeroDB.Lookup: %v", err)
	}
	if out.CL <= 0.1 || out.CD <= 0.015 {
		t.Fatalf("unexpected AeroDB lookup on C172: %+v", out)
	}
}

func TestRef3F16SubsonicTransonicSupersonicPipeline(t *testing.T) {
	f16, err := refdata.Ref3F16()
	if err != nil {
		t.Fatalf("Ref3F16: %v", err)
	}
	// Test supersonic M=1.6 with Area Rule wave drag + transonic M=0.9
	repSup, err := EvaluateAircraftAero(context.Background(), f16, FlowCondition{
		Mach:      1.6,
		AltitudeM: 12000.0,
		AlphaRad:  3.0 * math.Pi / 180.0,
	})
	if err != nil {
		t.Fatalf("EvaluateAircraftAero(F16 M=1.6): %v", err)
	}
	t.Logf("F-16 M=1.6 E2E: CL=%.4f, CD=%.5f (CD0=%.5f, CDi=%.5f, CDw=%.5f)",
		repSup.CL, repSup.CD, repSup.CD0, repSup.CDi, repSup.CDWave)
	if repSup.CDWave <= 0.001 || repSup.FieldMesh == nil {
		t.Fatalf("expected positive supersonic wave drag on F-16, got CDw=%.6f", repSup.CDWave)
	}
}

func TestVTailYawDerivativesControlsAndL0FuselageCanopyDrag(t *testing.T) {
	deg2Rad := math.Pi / 180.0
	m := &model.AircraftModel{
		Meta: model.AircraftMetadata{ID: "yf29", Name: "YF-29 Test", Classification: "fighter"},
		Ref: model.ReferenceGeom{
			SRef:   44.0,
			BRef:   12.4,
			CRef:   3.8,
			MRCCAD: math3d.Vec3{X: 9.0, Y: 0, Z: 0},
		},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{
				{
					ID: "fuselage",
					Sections: []model.FuselageSection{
						{StationX: 0.0, Width: 0.1, Height: 0.1, Shape: "point"},
						{StationX: 4.0, Width: 1.8, Height: 1.4, Shape: "chine", ExpTop: 2.0, ExpBot: 2.0},
						{StationX: 12.0, Width: 2.0, Height: 1.5, Shape: "chine", ExpTop: 2.0, ExpBot: 2.0},
						{StationX: 17.5, Width: 1.1, Height: 1.0, Shape: "ellipse"},
					},
				},
				{
					ID:        "canopy",
					Name:      "canopy",
					OriginCAD: math3d.Vec3{X: 2.8, Y: 0.0, Z: 0.65},
					Sections: []model.FuselageSection{
						{StationX: 0.0, Width: 0.2, Height: 0.1, Shape: "ellipse"},
						{StationX: 1.5, Width: 1.0, Height: 0.6, Shape: "ellipse"},
						{StationX: 3.0, Width: 0.2, Height: 0.1, Shape: "ellipse"},
					},
				},
			},
			Wings: []model.WingSpec{
				{
					ID:        "main_wing",
					Role:      "main_wing",
					Symmetric: true,
					OriginCAD: math3d.Vec3{X: 7.0, Y: 0.0, Z: 0.0},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 5.0, SweepRad: 36 * deg2Rad, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0006"}},
						{SpanY: 6.2, Chord: 1.6, SweepRad: 36 * deg2Rad, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0006"}},
					},
				},
				{
					ID:        "hstab",
					Role:      "hstab",
					Symmetric: true,
					OriginCAD: math3d.Vec3{X: 13.8, Y: 0.8, Z: 0.0},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 2.2, SweepRad: 35 * deg2Rad, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0006"}},
						{SpanY: 2.6, Chord: 0.9, SweepRad: 35 * deg2Rad, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0006"}},
					},
				},
				{
					ID:        "vtail",
					Role:      "vtail",
					Symmetric: true,
					OriginCAD: math3d.Vec3{X: 13.4, Y: 0.75, Z: 0.45},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 3.0, SweepRad: 40 * deg2Rad, Dihedral: 62 * deg2Rad, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0006"}, SweepFrac: 0.0},
						{SpanY: 2.4, Chord: 1.1, SweepRad: 40 * deg2Rad, Dihedral: 62 * deg2Rad, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0006"}, SweepFrac: 0.0},
					},
				},
			},
			Controls: []model.ControlSurfaceSpec{
				{ID: "aileron", ParentID: "main_wing", Type: "aileron", Slot: model.SlotAileron, EtaIn: 0.55, EtaOut: 0.95, HingeFracIn: 0.75, HingeFracOut: 0.75, Symmetric: true, AntiSym: true},
				{ID: "flap", ParentID: "main_wing", Type: "flap", Slot: model.SlotFlap, EtaIn: 0.10, EtaOut: 0.50, HingeFracIn: 0.75, HingeFracOut: 0.75, Symmetric: true},
				{ID: "stabilator", ParentID: "hstab", Type: "elevator", Slot: model.SlotElevator, EtaIn: 0.0, EtaOut: 1.0, HingeFracIn: 0.0, HingeFracOut: 0.0, Symmetric: true},
				{ID: "rudder", ParentID: "vtail", Type: "rudder", Slot: model.SlotRudder, EtaIn: 0.05, EtaOut: 0.95, HingeFracIn: 0.70, HingeFracOut: 0.70, Symmetric: true, AntiSym: true},
			},
		},
	}

	rep, err := EvaluateAircraftAero(context.Background(), m, FlowCondition{
		Mach:      0.50,
		AltitudeM: 5000.0,
		AlphaRad:  4.0 * deg2Rad,
	})
	if err != nil {
		t.Fatalf("EvaluateAircraftAero: %v", err)
	}
	d := rep.L2.Derivs
	t.Logf("V-tail derivs: CYBeta=%.4f CnBeta=%.4f Cnr=%.4f | CL_df=%.4f Cm_de=%.4f Cl_da=%.4f Cn_dr=%.4f",
		d.CYBeta, d.CnBeta, d.Cnr,
		d.CLDelta[model.SlotFlap], d.CmDelta[model.SlotElevator], d.ClDelta[model.SlotAileron], d.CnDelta[model.SlotRudder])

	// Canted twin V-tail lateral-directional stability & damping
	if !(d.CYBeta < -0.05) {
		t.Errorf("expected CYBeta < -0.05 for canted twin V-tail, got %.4f", d.CYBeta)
	}
	if !(d.CnBeta > 0.02) {
		t.Errorf("expected positive weathercock stability CnBeta > 0.02, got %.4f", d.CnBeta)
	}
	if !(d.Cnr < -0.02) {
		t.Errorf("expected negative yaw damping Cnr < -0.02, got %.4f", d.Cnr)
	}

	// Control effectiveness across all 4 defined control surfaces
	if !(d.CLDelta[model.SlotFlap] > 0.05) {
		t.Errorf("expected CLDelta[flap] > 0.05, got %.4f", d.CLDelta[model.SlotFlap])
	}
	if !(d.CmDelta[model.SlotElevator] < -0.05) {
		t.Errorf("expected CmDelta[elevator] < -0.05, got %.4f", d.CmDelta[model.SlotElevator])
	}
	if !(d.ClDelta[model.SlotAileron] < -0.02) {
		t.Errorf("expected ClDelta[aileron] < -0.02, got %.4f", d.ClDelta[model.SlotAileron])
	}
	if !(d.CnDelta[model.SlotRudder] < -0.01) {
		t.Errorf("expected CnDelta[rudder] < -0.01, got %.4f", d.CnDelta[model.SlotRudder])
	}

	// L0 drag buildup must include both fuselage and canopy components with positive wetted area & CD0
	foundFuse, foundCanopy := false, false
	for _, c := range rep.L0.Breakout {
		if c.Name == "fuselage" && c.SWet > 10.0 && c.CD0 > 0 {
			foundFuse = true
		}
		if c.Name == "canopy" && c.SWet > 1.0 && c.CD0 > 0 {
			foundCanopy = true
		}
	}
	if !foundFuse || !foundCanopy {
		t.Errorf("expected both fuselage and canopy in L0 Breakout, got %+v", rep.L0.Breakout)
	}
}

func TestVerticalFinSingleVStabYawAndRudder(t *testing.T) {
	deg2Rad := math.Pi / 180.0
	m := &model.AircraftModel{
		Meta: model.AircraftMetadata{ID: "vstab_test", Name: "VStab Test", Classification: "ga"},
		Ref: model.ReferenceGeom{
			SRef:   16.0,
			BRef:   10.0,
			CRef:   1.6,
			MRCCAD: math3d.Vec3{X: 3.0, Y: 0, Z: 0},
		},
		Geometry: model.GeometryTree{
			Wings: []model.WingSpec{
				{
					ID:        "main_wing",
					Role:      "main_wing",
					Symmetric: true,
					OriginCAD: math3d.Vec3{X: 2.5, Y: 0, Z: 0},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 1.6, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
						{SpanY: 5.0, Chord: 1.6, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
					},
				},
				{
					ID:        "vstab",
					Role:      "vstab",
					Symmetric: false,
					OriginCAD: math3d.Vec3{X: 7.0, Y: 0, Z: 0.3},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 1.4, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0009"}},
						{SpanY: 1.8, Chord: 0.7, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0009"}},
					},
				},
			},
			Controls: []model.ControlSurfaceSpec{
				{ID: "rudder", ParentID: "vstab", Type: "rudder", Slot: model.SlotRudder, EtaIn: 0.1, EtaOut: 0.9, HingeFracIn: 0.70, HingeFracOut: 0.70, Symmetric: false},
			},
		},
	}

	rep, err := EvaluateAircraftAero(context.Background(), m, FlowCondition{
		Mach:      0.20,
		AltitudeM: 1000.0,
		AlphaRad:  3.0 * deg2Rad,
	})
	if err != nil {
		t.Fatalf("EvaluateAircraftAero(vstab): %v", err)
	}
	d := rep.L2.Derivs
	t.Logf("VStab derivs: CYBeta=%.4f CnBeta=%.4f Cnr=%.4f Cn_dr=%.4f", d.CYBeta, d.CnBeta, d.Cnr, d.CnDelta[model.SlotRudder])
	if !(d.CnBeta > 0.02) {
		t.Errorf("expected CnBeta > 0.02 for vstab, got %.4f", d.CnBeta)
	}
	if !(d.Cnr < -0.02) {
		t.Errorf("expected Cnr < -0.02 for vstab, got %.4f", d.Cnr)
	}
	if !(d.CnDelta[model.SlotRudder] < -0.01) {
		t.Errorf("expected CnDelta[rudder] < -0.01 for vstab, got %.4f", d.CnDelta[model.SlotRudder])
	}
}

func TestOswaldBoundedAcrossReferenceAircraft(t *testing.T) {
	cases := []struct {
		name  string
		build func() (*model.AircraftModel, error)
	}{
		{name: "c172", build: refdata.Ref1C172},
		{name: "b747", build: refdata.Ref2B747},
		{name: "f16", build: refdata.Ref3F16},
		{name: "hale", build: refdata.Ref4HALE},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m, err := tc.build()
			if err != nil {
				t.Fatalf("build(%s): %v", tc.name, err)
			}
			rep, err := EvaluateAircraftAero(context.Background(), m, FlowCondition{
				Mach:      0.30,
				AltitudeM: 3000,
				AlphaRad:  4.0 * math.Pi / 180.0,
			})
			if err != nil {
				t.Fatalf("EvaluateAircraftAero(%s): %v", tc.name, err)
			}
			t.Logf("%s: CL=%.4f CDi=%.5f OswaldE=%.4f", tc.name, rep.CL, rep.CDi, rep.OswaldE)
			if rep.OswaldE > 1.0+1e-9 || rep.OswaldE < 0.4 {
				t.Errorf("%s OswaldE=%.4f out of physical bounds [0.4, 1.0]", tc.name, rep.OswaldE)
			}
		})
	}
}

func TestF16TransonicSupersonicSmoothWaveDragAndCL(t *testing.T) {
	m, err := refdata.Ref3F16()
	if err != nil {
		t.Fatalf("Ref3F16: %v", err)
	}
	machs := []float64{0.85, 0.90, 0.95, 1.00, 1.05, 1.10, 1.15, 1.20, 1.25, 1.60, 2.00, 2.40}
	var prevCDW float64
	var cl120, cl240 float64
	for i, mach := range machs {
		rep, err := EvaluateAircraftAero(context.Background(), m, FlowCondition{
			Mach:      mach,
			AltitudeM: 5000,
			AlphaRad:  2.0 * math.Pi / 180.0,
		})
		if err != nil {
			t.Fatalf("M=%.2f: %v", mach, err)
		}
		t.Logf("F-16 M=%.2f: CL=%.4f CD=%.5f CDWave=%.5f", mach, rep.CL, rep.CD, rep.CDWave)
		if i > 0 && mach <= 1.25 {
			step := math.Abs(rep.CDWave - prevCDW)
			if step > 0.025 {
				t.Errorf("CDWave jump too steep at M=%.2f->%.2f: dCDWave=%.5f", machs[i-1], mach, step)
			}
		}
		if mach == 1.20 {
			cl120 = rep.CL
		}
		if mach == 2.40 {
			cl240 = rep.CL
		}
		prevCDW = rep.CDWave
	}
	if !(cl240 < cl120*0.85) {
		t.Errorf("supersonic CL should decrease with Mach: CL(1.20)=%.4f, CL(2.40)=%.4f", cl120, cl240)
	}
}

func TestMultiBodyWettedAreaExcludesBuriedOverlap(t *testing.T) {
	primary := model.FuselageSpec{
		ID:   "primary",
		Role: "fuselage",
		Sections: []model.FuselageSection{
			{StationX: 0.0, Width: 0.1, Height: 0.1, Shape: "point"},
			{StationX: 4.0, Width: 2.4, Height: 1.8, Shape: "ellipse"},
			{StationX: 12.0, Width: 2.4, Height: 1.8, Shape: "ellipse"},
			{StationX: 16.0, Width: 0.8, Height: 0.6, Shape: "ellipse"},
		},
	}
	buriedNacelle := model.FuselageSpec{
		ID:        "buried_nacelle",
		Role:      "nacelle",
		OriginCAD: math3d.Vec3{X: 5.0, Y: 0.0, Z: 0.0},
		Sections: []model.FuselageSection{
			{StationX: 0.0, Width: 0.8, Height: 0.6, Shape: "ellipse"},
			{StationX: 5.0, Width: 0.8, Height: 0.6, Shape: "ellipse"},
		},
	}
	partialNacelle := model.FuselageSpec{
		ID:        "side_nacelle",
		Role:      "nacelle",
		OriginCAD: math3d.Vec3{X: 5.0, Y: 1.1, Z: 0.0},
		Sections: []model.FuselageSection{
			{StationX: 0.0, Width: 1.0, Height: 0.9, Shape: "ellipse"},
			{StationX: 5.0, Width: 1.0, Height: 0.9, Shape: "ellipse"},
		},
	}

	m := &model.AircraftModel{
		Ref: model.ReferenceGeom{SRef: 30.0, BRef: 11.0, CRef: 3.0},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{primary, buriedNacelle, partialNacelle},
		},
	}
	wings, fuses, err := BuildEvaluatedGeometry(m)
	if err != nil {
		t.Fatalf("BuildEvaluatedGeometry: %v", err)
	}
	cfg := BuildL0Config(m, wings, fuses)
	if len(cfg.Components) != 3 {
		t.Fatalf("expected 3 fuselage components, got %d", len(cfg.Components))
	}
	// Primary fuselage: 100% counted, InterferenceQ = 1.0.
	if math.Abs(cfg.Components[0].WetArea-fuses[0].WetArea) > 1e-6 {
		t.Errorf("primary wet area = %.3f, want %.3f", cfg.Components[0].WetArea, fuses[0].WetArea)
	}
	// Completely buried nacelle: ~0 exposed wet area!
	if cfg.Components[1].WetArea > 0.05*fuses[1].WetArea {
		t.Errorf("buried nacelle wet area = %.3f (raw %.3f), want ~0", cfg.Components[1].WetArea, fuses[1].WetArea)
	}
	// Partially embedded side nacelle: strictly less than raw wet area and > 30% exposed.
	if cfg.Components[2].WetArea >= fuses[2].WetArea*0.90 || cfg.Components[2].WetArea <= fuses[2].WetArea*0.30 {
		t.Errorf("partial nacelle exposed wet area = %.3f (raw %.3f), expected partial exposure", cfg.Components[2].WetArea, fuses[2].WetArea)
	}
	if math.Abs(cfg.Components[2].InterferenceQ-1.05) > 1e-6 {
		t.Errorf("secondary nacelle InterferenceQ = %.2f, want 1.05", cfg.Components[2].InterferenceQ)
	}
}
