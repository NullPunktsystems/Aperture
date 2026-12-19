package cpacs_test

import (
	"math"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/geom/io/cpacs"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestCPACSRoundTripInvarianceRef1ThroughRef5(t *testing.T) {
	t.Parallel()

	models, err := refdata.AllReferenceAircraft()
	if err != nil {
		t.Fatal(err)
	}
	for _, orig := range models {
		orig := orig
		t.Run(orig.Meta.ID, func(t *testing.T) {
			t.Parallel()
			xmlBytes, err := cpacs.ExportXML(orig)
			if err != nil {
				t.Fatalf("ExportXML: %v", err)
			}
			if !strings.Contains(string(xmlBytes), `<cpacs version="3.5">`) {
				t.Fatalf("missing CPACS 3.5 root element")
			}

			got, err := cpacs.ImportXML(xmlBytes)
			if err != nil {
				t.Fatalf("ImportXML: %v", err)
			}
			// Roadmap AERO-904 gate: <1e-6 invariance on SRef, BRef, CRef, wings, sweep.
			if math.Abs(got.Ref.SRef-orig.Ref.SRef) > 1e-6 {
				t.Errorf("SRef drift: got %.9f want %.9f", got.Ref.SRef, orig.Ref.SRef)
			}
			if math.Abs(got.Ref.BRef-orig.Ref.BRef) > 1e-6 {
				t.Errorf("BRef drift: got %.9f want %.9f", got.Ref.BRef, orig.Ref.BRef)
			}
			if math.Abs(got.Ref.CRef-orig.Ref.CRef) > 1e-6 {
				t.Errorf("CRef drift: got %.9f want %.9f", got.Ref.CRef, orig.Ref.CRef)
			}
			if len(got.Geometry.Wings) != len(orig.Geometry.Wings) {
				t.Fatalf("wing count mismatch: got %d want %d", len(got.Geometry.Wings), len(orig.Geometry.Wings))
			}
			for wi := range orig.Geometry.Wings {
				w0, w1 := orig.Geometry.Wings[wi], got.Geometry.Wings[wi]
				if w0.ID != w1.ID || w0.Symmetric != w1.Symmetric || len(w0.Sections) != len(w1.Sections) {
					t.Errorf("wing %q metadata/section mismatch", w0.ID)
					continue
				}
				for si := range w0.Sections {
					if math.Abs(w0.Sections[si].SweepRad-w1.Sections[si].SweepRad) > 1e-6 ||
						math.Abs(w0.Sections[si].Dihedral-w1.Sections[si].Dihedral) > 1e-6 ||
						math.Abs(w0.Sections[si].Chord-w1.Sections[si].Chord) > 1e-6 {
						t.Errorf("wing %q sec %d geometry drift", w0.ID, si)
					}
				}
			}
		})
	}
}

func TestCPACS_FileRoundTripControlsAndValidation(t *testing.T) {
	t.Parallel()
	orig := &model.AircraftModel{
		Meta: model.AircraftMetadata{ID: "CIVIL_TRAINER", Name: "Civil Trainer"},
		Ref:  model.ReferenceGeom{SRef: 16.2, BRef: 11.0, CRef: 1.49, MRCCAD: math3d.Vec3{X: 1.8, Y: 0, Z: 0.2}},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{
				{
					ID:          "boom",
					Name:        "Twin Boom",
					Symmetric:   true,
					OriginCAD:   math3d.Vec3{X: 1.0, Y: 1.2, Z: 0.0},
					RotationDeg: math3d.Vec3{X: 0, Y: 1.5, Z: 0},
					Sections: []model.FuselageSection{
						{StationX: 0, Width: 0.2, Height: 0.2, Shape: "ellipse"},
						{StationX: 3.0, Width: 0.15, Height: 0.15, Shape: "ellipse"},
					},
				},
			},
			Wings: []model.WingSpec{
				{
					ID:          "w1",
					Name:        "Main Wing",
					Role:        "main_wing",
					Symmetric:   true,
					Incidence:   0.03,
					RotationDeg: math3d.Vec3{X: 0, Y: 2.0, Z: 0},
					OriginCAD:   math3d.Vec3{X: 1.2, Y: 0, Z: 0.3},
					Sections: []model.WingSection{
						{SpanY: 0, Chord: 1.6, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
						{SpanY: 5.5, Chord: 1.1, SweepRad: 0.05, Dihedral: 0.03, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
					},
				},
			},
			Controls: []model.ControlSurfaceSpec{
				{
					ID:           "ail_1",
					ParentID:     "w1",
					Type:         "aileron",
					EtaIn:        0.6,
					EtaOut:       0.95,
					HingeFracIn:  0.75,
					HingeFracOut: 0.75,
					MinDeflRad:   -0.35,
					MaxDeflRad:   0.35,
					Symmetric:    true,
					AntiSym:      true,
				},
			},
		},
	}
	if err := orig.Finalize(); err != nil {
		t.Fatal(err)
	}

	tmp := filepath.Join(t.TempDir(), "trainer.cpacs")
	if err := cpacs.ExportFile(tmp, orig); err != nil {
		t.Fatalf("ExportFile: %v", err)
	}
	got, err := cpacs.ImportFile(tmp)
	if err != nil {
		t.Fatalf("ImportFile: %v", err)
	}
	if len(got.Geometry.Fuselages) != 1 || !got.Geometry.Fuselages[0].Symmetric {
		t.Fatalf("fuselage symmetry not preserved: %+v", got.Geometry.Fuselages)
	}
	if len(got.Geometry.Controls) != 1 || got.Geometry.Controls[0].ID != "ail_1" || !got.Geometry.Controls[0].AntiSym {
		t.Fatalf("controls not preserved: %+v", got.Geometry.Controls)
	}
	if math.Abs(got.Geometry.Wings[0].Incidence-orig.Geometry.Wings[0].Incidence) > 1e-6 {
		t.Fatalf("wing incidence drift: got %v want %v", got.Geometry.Wings[0].Incidence, orig.Geometry.Wings[0].Incidence)
	}

	// Malformed XML & NaN rejection.
	if _, err := cpacs.ImportXML([]byte("<cpacs><broken")); err == nil {
		t.Fatal("expected error on malformed XML")
	}
	if _, err := cpacs.ImportXML([]byte(`<cpacs version="3.5"><vehicles><aircraft><model uID="x"><reference><area>NaN</area></reference></model></aircraft></vehicles></cpacs>`)); err == nil {
		t.Fatal("expected error on NaN reference area")
	}
}

func TestCPACS_LosslessTiGLRoundTrip_NacellesContourCapsCSTSuperellipse(t *testing.T) {
	t.Parallel()
	contour := [][2]float64{
		{0.0, 0.55}, {0.42, 0.38}, {0.50, 0.0}, {0.38, -0.45},
		{0.0, -0.50}, {-0.38, -0.45}, {-0.50, 0.0}, {-0.42, 0.38},
	}
	orig := &model.AircraftModel{
		Meta: model.AircraftMetadata{ID: "TIGL_GOLDEN_1", Name: "TiGL Golden Aircraft", Classification: "uav"},
		Ref:  model.ReferenceGeom{SRef: 18.5, BRef: 12.2, CRef: 1.62, MRCCAD: math3d.Vec3{X: 2.1, Y: 0, Z: 0.15}},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{{
				ID:              "fus_golden",
				Name:            "Golden Fuselage",
				Role:            "fuselage",
				OriginCAD:       math3d.Vec3{X: 0.1, Y: 0, Z: -0.05},
				FrontCapType:    model.FuselageCapOgive,
				FrontCapLenM:    0.65,
				RearCapType:     model.FuselageCapOpen,
				RearCapLenM:     0.25,
				OpenAft:         true,
				ShellThicknessM: 0.025,
				Sections: []model.FuselageSection{
					{StationX: 0.0, CenterZ: 0.0, Width: 0.4, Height: 0.4, Shape: "superellipse", ExpTop: 2.8, ExpBot: 2.2},
					{StationX: 2.5, CenterZ: 0.08, OffsetY: 0.01, RotateDeg: 1.5, Width: 1.0, Height: 1.05, Shape: "cst", ExpTop: 3.4, ExpBot: 2.1, ContourYZ: contour},
					{StationX: 5.0, CenterZ: 0.02, Width: 0.5, Height: 0.5, Shape: "ellipse"},
				},
			}},
			Wings: []model.WingSpec{{
				ID:              "wing_cst",
				Name:            "CST Supercritical Wing",
				Role:            "main_wing",
				Symmetric:       true,
				Incidence:       0.025,
				SkinThicknessMM: 2.4,
				FuelTank:        true,
				OriginCAD:       math3d.Vec3{X: 1.8, Y: 0, Z: 0.2},
				Sections: []model.WingSection{
					{
						SpanY: 0.0, Chord: 2.0, SweepFrac: 0.25,
						Airfoil: model.AirfoilSpec{
							Type: "cst", Code: "SC_ROOT",
							UpperCST: []float64{0.19, 0.23, 0.18, 0.21},
							LowerCST: []float64{-0.14, -0.11, -0.07, 0.03},
							TEGap:    0.002,
						},
					},
					{
						SpanY: 6.1, Chord: 1.05, SweepRad: 0.32, SweepFrac: 0.25, Dihedral: 0.07, TwistRad: -0.04,
						OffsetCAD: math3d.Vec3{X: 0.05, Y: 0, Z: 0.02},
						Airfoil: model.AirfoilSpec{
							Type: "cst", Code: "SC_TIP",
							UpperCST: []float64{0.15, 0.18, 0.14},
							LowerCST: []float64{-0.10, -0.09, -0.05},
							TEGap:    0.0015,
						},
					},
				},
			}},
			Nacelles: []model.NacelleSpec{{
				ID:              "nac_turbofan",
				Name:            "Underwing Turbofan",
				OriginCAD:       math3d.Vec3{X: 1.6, Y: 2.1, Z: -0.35},
				RotationDeg:     math3d.Vec3{X: 0, Y: 1.0, Z: 0},
				Length:          2.2,
				InletDia:        0.72,
				MaxDia:          0.88,
				ExitDia:         0.64,
				InletType:       "pitot",
				NozzleType:      "convergent",
				Symmetric:       true,
				ShellThicknessM: 0.03,
			}},
		},
	}
	if err := orig.Finalize(); err != nil {
		t.Fatal(err)
	}

	raw, err := cpacs.ExportXML(orig)
	if err != nil {
		t.Fatalf("ExportXML: %v", err)
	}
	xmlStr := string(raw)
	for _, want := range []string{
		"<profiles>", "<wingAirfoils>", "<fuselageProfiles>",
		"<positionings>", "<sections>", "<elements>", "<segments>",
		"<cst2D>", "<pointList>", "<engines>", "<nacelle>",
	} {
		if !strings.Contains(xmlStr, want) {
			t.Fatalf("missing CPACS v3.5 element %s", want)
		}
	}

	got, err := cpacs.ImportXML(raw)
	if err != nil {
		t.Fatalf("ImportXML: %v", err)
	}

	// Verify lossless fuselage end caps, superellipse exponents, and ContourYZ.
	f0, f1 := orig.Geometry.Fuselages[0], got.Geometry.Fuselages[0]
	if f1.FrontCapType != f0.FrontCapType || f1.RearCapType != f0.RearCapType ||
		math.Abs(f1.FrontCapLenM-f0.FrontCapLenM) > 1e-6 || math.Abs(f1.RearCapLenM-f0.RearCapLenM) > 1e-6 ||
		f1.OpenAft != f0.OpenAft || math.Abs(f1.ShellThicknessM-f0.ShellThicknessM) > 1e-6 {
		t.Fatalf("fuselage caps/shell drift: got %+v want %+v", f1, f0)
	}
	if math.Abs(f1.Sections[0].ExpTop-2.8) > 1e-6 || math.Abs(f1.Sections[0].ExpBot-2.2) > 1e-6 {
		t.Fatalf("superellipse exponents drift: got (%.4f, %.4f)", f1.Sections[0].ExpTop, f1.Sections[0].ExpBot)
	}
	if len(f1.Sections[1].ContourYZ) != len(contour) {
		t.Fatalf("ContourYZ length = %d, want %d", len(f1.Sections[1].ContourYZ), len(contour))
	}
	for i := range contour {
		if math.Abs(f1.Sections[1].ContourYZ[i][0]-contour[i][0]) > 1e-6 ||
			math.Abs(f1.Sections[1].ContourYZ[i][1]-contour[i][1]) > 1e-6 {
			t.Fatalf("ContourYZ[%d] drift: got %v want %v", i, f1.Sections[1].ContourYZ[i], contour[i])
		}
	}

	// Verify lossless CST airfoils.
	w0, w1 := orig.Geometry.Wings[0], got.Geometry.Wings[0]
	for si := range w0.Sections {
		a0, a1 := w0.Sections[si].Airfoil, w1.Sections[si].Airfoil
		if len(a1.UpperCST) != len(a0.UpperCST) || len(a1.LowerCST) != len(a0.LowerCST) {
			t.Fatalf("wing sec %d CST length drift: got %+v want %+v", si, a1, a0)
		}
		for k := range a0.UpperCST {
			if math.Abs(a1.UpperCST[k]-a0.UpperCST[k]) > 1e-6 || math.Abs(a1.LowerCST[k]-a0.LowerCST[k]) > 1e-6 {
				t.Fatalf("wing sec %d CST coeff %d drift", si, k)
			}
		}
		if math.Abs(a1.TEGap-a0.TEGap) > 1e-6 {
			t.Fatalf("wing sec %d TEGap drift: got %v want %v", si, a1.TEGap, a0.TEGap)
		}
	}

	// Verify lossless nacelles.
	if len(got.Geometry.Nacelles) != 1 {
		t.Fatalf("nacelle count = %d, want 1", len(got.Geometry.Nacelles))
	}
	n0, n1 := orig.Geometry.Nacelles[0], got.Geometry.Nacelles[0]
	if n1.ID != n0.ID || math.Abs(n1.Length-n0.Length) > 1e-6 || math.Abs(n1.InletDia-n0.InletDia) > 1e-6 ||
		math.Abs(n1.MaxDia-n0.MaxDia) > 1e-6 || math.Abs(n1.ExitDia-n0.ExitDia) > 1e-6 ||
		n1.InletType != n0.InletType || n1.NozzleType != n0.NozzleType || n1.Symmetric != n0.Symmetric ||
		math.Abs(n1.ShellThicknessM-n0.ShellThicknessM) > 1e-6 {
		t.Fatalf("nacelle drift: got %+v want %+v", n1, n0)
	}
}
