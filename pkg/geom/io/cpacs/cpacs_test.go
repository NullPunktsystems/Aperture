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
