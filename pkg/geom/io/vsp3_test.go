package io

import (
	"encoding/xml"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestExportOpenVSP3_MultiComponentAndRoundTrip(t *testing.T) {
	t.Parallel()
	ac := &model.AircraftModel{
		Meta: model.AircraftMetadata{
			ID:   "CIVIL_SURVEY_1",
			Name: `Survey & Mapping <UAV> "Alpha"`,
		},
		Ref: model.ReferenceGeom{
			SRef:   11.5,
			BRef:   8.4,
			CRef:   1.37,
			MRCCAD: math3d.Vec3{X: 1.4, Y: 0.0, Z: 0.1},
		},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{
				{
					ID:           "fus_main",
					Name:         "Main Pod",
					Role:         "fuselage",
					OriginCAD:    math3d.Vec3{X: 0.0, Y: 0.0, Z: 0.0},
					FrontCapType: model.FuselageCapRound,
					RearCapType:  model.FuselageCapPoint,
					Sections: []model.FuselageSection{
						{StationX: 0.0, Width: 0.1, Height: 0.1, Shape: "ellipse"},
						{StationX: 1.2, CenterZ: 0.05, Width: 0.55, Height: 0.62, Shape: "superellipse", ExpTop: 2.5, ExpBot: 2.1},
						{StationX: 2.4, Width: 0.12, Height: 0.14, Shape: "ellipse"},
					},
				},
			},
			Wings: []model.WingSpec{
				{
					ID:        "wing_main",
					Name:      "Main Wing",
					Role:      "main_wing",
					Symmetric: true,
					Incidence: 0.035,
					OriginCAD: math3d.Vec3{X: 0.9, Y: 0.0, Z: 0.2},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 1.5, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
						{SpanY: 2.1, Chord: 1.2, SweepRad: 0.08, SweepFrac: 0.25, Dihedral: 0.04, TwistRad: -0.015, Airfoil: model.AirfoilSpec{
							Type:     "cst",
							Code:     "custom_cst",
							UpperCST: []float64{0.18, 0.22, 0.16},
							LowerCST: []float64{-0.12, -0.14, -0.09},
						}},
						{SpanY: 4.2, Chord: 0.85, SweepRad: 0.12, SweepFrac: 0.25, Dihedral: 0.05, TwistRad: -0.03, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2410"}},
					},
				},
			},
			Nacelles: []model.NacelleSpec{
				{
					ID:        "nac_prop",
					Name:      "Motor Pod",
					OriginCAD: math3d.Vec3{X: 0.4, Y: 1.2, Z: 0.15},
					Length:    0.65,
					InletDia:  0.16,
					MaxDia:    0.22,
					ExitDia:   0.18,
					Symmetric: true,
				},
			},
		},
	}

	raw, err := ExportOpenVSP3(ac)
	if err != nil {
		t.Fatalf("ExportOpenVSP3: %v", err)
	}
	xmlStr := string(raw)
	for _, want := range []string{"<Vsp_Geometry>", "<Vehicle>", "<ParmContainer>", "<WingGeom>", "<FuselageGeom>", "<PodGeom>", "<XSecSurf>", "<XSec>", "<XSecCurve>", "<Parm Name="} {
		if !strings.Contains(xmlStr, want) {
			t.Fatalf("missing OpenVSP v3 schema element %s", want)
		}
	}

	var parsed VSP3Document
	if err := xml.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("xml.Unmarshal(.vsp3): %v", err)
	}
	if parsed.Version != 5 {
		t.Fatalf("expected Version=5, got %d", parsed.Version)
	}
	if parsed.Vehicle.ParmContainer.Name != ac.Meta.Name {
		t.Fatalf("name mismatch after XML escaping: got %q want %q", parsed.Vehicle.ParmContainer.Name, ac.Meta.Name)
	}
	if len(parsed.Vehicle.Geoms) != 3 {
		t.Fatalf("expected 3 geoms (fuselage + wing + nacelle), got %d", len(parsed.Vehicle.Geoms))
	}

	// Golden round-trip parity: Export -> Import -> geometry parity.
	got, err := ImportOpenVSP3(raw)
	if err != nil {
		t.Fatalf("ImportOpenVSP3: %v", err)
	}
	if got.Meta.Name != ac.Meta.Name || got.Meta.ID != ac.Meta.ID {
		t.Fatalf("meta mismatch: got %+v want %+v", got.Meta, ac.Meta)
	}
	if math.Abs(got.Ref.SRef-ac.Ref.SRef) > 1e-6 || math.Abs(got.Ref.BRef-ac.Ref.BRef) > 1e-6 || math.Abs(got.Ref.CRef-ac.Ref.CRef) > 1e-6 {
		t.Fatalf("ref drift: got %+v want %+v", got.Ref, ac.Ref)
	}
	if len(got.Geometry.Wings) != 1 || len(got.Geometry.Wings[0].Sections) != 3 {
		t.Fatalf("wing mismatch: %+v", got.Geometry.Wings)
	}
	w0, w1 := ac.Geometry.Wings[0], got.Geometry.Wings[0]
	if w1.Symmetric != w0.Symmetric || math.Abs(w1.Incidence-w0.Incidence) > 1e-6 {
		t.Fatalf("wing meta mismatch: got %+v want %+v", w1, w0)
	}
	for i := range w0.Sections {
		s0, s1 := w0.Sections[i], w1.Sections[i]
		if math.Abs(s1.SpanY-s0.SpanY) > 1e-6 || math.Abs(s1.Chord-s0.Chord) > 1e-6 ||
			math.Abs(s1.SweepRad-s0.SweepRad) > 1e-6 || math.Abs(s1.Dihedral-s0.Dihedral) > 1e-6 ||
			math.Abs(s1.TwistRad-s0.TwistRad) > 1e-6 {
			t.Fatalf("wing section %d drift: got %+v want %+v", i, s1, s0)
		}
		if s1.Airfoil.Type != s0.Airfoil.Type || s1.Airfoil.Code != s0.Airfoil.Code {
			t.Fatalf("wing section %d airfoil mismatch: got %+v want %+v", i, s1.Airfoil, s0.Airfoil)
		}
		if len(s1.Airfoil.UpperCST) != len(s0.Airfoil.UpperCST) || len(s1.Airfoil.LowerCST) != len(s0.Airfoil.LowerCST) {
			t.Fatalf("wing section %d CST mismatch: got %+v want %+v", i, s1.Airfoil, s0.Airfoil)
		}
	}
	if len(got.Geometry.Fuselages) != 1 || len(got.Geometry.Fuselages[0].Sections) != 3 {
		t.Fatalf("fuselage mismatch: %+v", got.Geometry.Fuselages)
	}
	f0, f1 := ac.Geometry.Fuselages[0], got.Geometry.Fuselages[0]
	if math.Abs(f1.Sections[2].StationX-f0.Sections[2].StationX) > 1e-6 ||
		math.Abs(f1.Sections[1].Width-f0.Sections[1].Width) > 1e-6 ||
		math.Abs(f1.Sections[1].Height-f0.Sections[1].Height) > 1e-6 ||
		math.Abs(f1.Sections[1].ExpTop-f0.Sections[1].ExpTop) > 1e-6 {
		t.Fatalf("fuselage section drift: got %+v want %+v", f1.Sections, f0.Sections)
	}
	if len(got.Geometry.Nacelles) != 1 {
		t.Fatalf("nacelle count = %d, want 1", len(got.Geometry.Nacelles))
	}
	n0, n1 := ac.Geometry.Nacelles[0], got.Geometry.Nacelles[0]
	if math.Abs(n1.Length-n0.Length) > 1e-6 || math.Abs(n1.MaxDia-n0.MaxDia) > 1e-6 ||
		math.Abs(n1.InletDia-n0.InletDia) > 1e-6 || math.Abs(n1.ExitDia-n0.ExitDia) > 1e-6 ||
		n1.Symmetric != n0.Symmetric {
		t.Fatalf("nacelle drift: got %+v want %+v", n1, n0)
	}
}

func TestImportOpenVSP3_ExternalOpenVSPFormatAndFile(t *testing.T) {
	t.Parallel()
	external := `<?xml version="1.0"?>
<Vsp_Geometry>
  <Version>5</Version>
  <Vehicle>
    <ParmContainer>
      <ID>EXT_VSP</ID>
      <Name>External OpenVSP Model</Name>
    </ParmContainer>
    <Geom>
      <ParmContainer>
        <ID>W1</ID>
        <Name>WingGeom</Name>
        <XForm>
          <X_Location Value="1.5"/>
          <Sym_Planar_Flag Value="2"/>
        </XForm>
      </ParmContainer>
      <GeomBase><TypeName>Wing</TypeName><TypeID>6</TypeID></GeomBase>
      <WingGeom>
        <XSecSurf>
          <XSec>
            <ParmContainer><XSec><Root_Chord Value="2.0"/><Tip_Chord Value="1.2"/></XSec></ParmContainer>
            <XSecCurve><ParmContainer><XSecCurve><Camber Value="0.02"/><CamberLoc Value="0.4"/><ThickChord Value="0.12"/></XSecCurve></ParmContainer></XSecCurve>
          </XSec>
          <XSec>
            <ParmContainer><XSec><Span Value="5.0"/><Tip_Chord Value="1.2"/><Sweep Value="15.0"/><Dihedral Value="3.0"/><Twist Value="-2.0"/></XSec></ParmContainer>
            <XSecCurve><ParmContainer><XSecCurve><Points Value="1,0;0.5,0.06;0,0;0.5,-0.04;1,0"/></XSecCurve></ParmContainer></XSecCurve>
          </XSec>
        </XSecSurf>
      </WingGeom>
    </Geom>
    <Geom>
      <ParmContainer>
        <ID>P1</ID>
        <Name>PodNacelle</Name>
        <XForm><X_Location Value="1.0"/><Y_Location Value="1.8"/><Sym_Planar_Flag Value="2"/></XForm>
        <Design><Length Value="1.6"/><FineRatio Value="4.0"/></Design>
      </ParmContainer>
      <GeomBase><TypeName>Pod</TypeName><TypeID>1</TypeID></GeomBase>
      <PodGeom/>
    </Geom>
  </Vehicle>
</Vsp_Geometry>`

	got, err := ImportOpenVSP3([]byte(external))
	if err != nil {
		t.Fatalf("ImportOpenVSP3 external: %v", err)
	}
	if got.Meta.Name != "External OpenVSP Model" {
		t.Fatalf("unexpected name: %q", got.Meta.Name)
	}
	if len(got.Geometry.Wings) != 1 || len(got.Geometry.Wings[0].Sections) != 2 {
		t.Fatalf("unexpected wings: %+v", got.Geometry.Wings)
	}
	if got.Geometry.Wings[0].Sections[0].Airfoil.Code != "2412" {
		t.Fatalf("expected reconstructed NACA 2412, got %+v", got.Geometry.Wings[0].Sections[0].Airfoil)
	}
	if math.Abs(got.Geometry.Wings[0].Sections[1].SpanY-5.0) > 1e-6 || math.Abs(got.Geometry.Wings[0].Sections[1].Airfoil.ThickMax-0.10) > 1e-6 {
		t.Fatalf("unexpected tip section: %+v", got.Geometry.Wings[0].Sections[1])
	}
	if len(got.Geometry.Nacelles) != 1 || math.Abs(got.Geometry.Nacelles[0].MaxDia-0.4) > 1e-6 {
		t.Fatalf("expected pod diameter=Length/FineRatio=0.4, got %+v", got.Geometry.Nacelles)
	}
	if got.Ref.SRef <= 0 || got.Ref.BRef <= 0 || got.Ref.CRef <= 0 {
		t.Fatalf("expected recomputed reference geometry, got %+v", got.Ref)
	}

	tmp := filepath.Join(t.TempDir(), "model.vsp3")
	raw, err := ExportOpenVSP3(got)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	fromFile, err := ImportOpenVSP3File(tmp)
	if err != nil {
		t.Fatalf("ImportOpenVSP3File: %v", err)
	}
	if fromFile.Meta.ID != got.Meta.ID || len(fromFile.Geometry.Wings) != 1 {
		t.Fatalf("file round-trip mismatch: %+v", fromFile)
	}
}

func TestExportOpenVSP3_RejectsNilAndNaN(t *testing.T) {
	t.Parallel()
	if _, err := ExportOpenVSP3(nil); err == nil {
		t.Fatal("expected error on nil model")
	}
	bad := &model.AircraftModel{
		Ref: model.ReferenceGeom{SRef: math.NaN()},
	}
	if _, err := ExportOpenVSP3(bad); err == nil {
		t.Fatal("expected error on NaN SRef")
	}
	if _, err := ImportOpenVSP3([]byte(`<Vsp_Geometry><Vehicle><ParmContainer><Design><Parm Name="SRef" Value="NaN"/></Design></ParmContainer></Vehicle></Vsp_Geometry>`)); err == nil {
		t.Fatal("expected error on NaN SRef in ImportOpenVSP3")
	}
}
