package cad

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

func sampleAircraft() *model.AircraftModel {
	m := &model.AircraftModel{
		Meta: model.AircraftMetadata{ID: "FX01", Name: "Aperture Test Fighter"},
		Ref:  model.ReferenceGeom{SRef: 28.0, BRef: 10.0, CRef: 3.0},
		Geometry: model.GeometryTree{
			Wings: []model.WingSpec{{
				ID: "MAIN_WING", Name: "Main Wing", Role: "main_wing", Symmetric: true,
				OriginCAD: math3d.Vec3{X: 3.0, Y: 0, Z: 0},
				Sections: []model.WingSection{
					{SpanY: 0.0, Chord: 3.6},
					{SpanY: 5.0, Chord: 1.2, SweepRad: 0.55},
				},
			}},
			Fuselages: []model.FuselageSpec{{
				ID: "FUS", Name: "Fuselage",
				Sections: []model.FuselageSection{
					{StationX: 0, Width: 0, Height: 0},
					{StationX: 5.0, Width: 1.4, Height: 1.5},
					{StationX: 12.0, Width: 1.0, Height: 1.1},
				},
			}},
		},
		Structure: model.StructureSpec{MaterialSpec: "AL 7075-T651 AMS 4078"},
	}
	_ = m.Finalize()
	return m
}

func TestSTEPAP242_IGES_WindTunnel3MF_VSP3(t *testing.T) {
	m := sampleAircraft()

	stp, err := ExportSTEPAP242(m, STEPPMIOptions{IncludePMI: true, IncludeInternalStructure: true, ProvenanceHash: "prov:test1234"})
	if err != nil {
		t.Fatalf("ExportSTEPAP242: %v", err)
	}
	s := string(stp)
	for _, tok := range []string{
		"ISO-10303-21;",
		"AP242_MANAGED_MODEL_BASED_3D_ENGINEERING_MIM_LF",
		"B_SPLINE_SURFACE_WITH_KNOTS",
		"MANIFOLD_SOLID_BREP",
		"NEXT_ASSEMBLY_USAGE_OCCURRENCE",
		"DATUM_SYSTEM",
		"SURFACE_PROFILE_TOLERANCE",
		"POSITION_TOLERANCE",
		"MATERIAL_DESIGNATION",
		"END-ISO-10303-21;",
	} {
		if !strings.Contains(s, tok) {
			t.Fatalf("STEP AP242 missing required entity %q", tok)
		}
	}

	iges, err := ExportIGES(m)
	if err != nil || !strings.Contains(string(iges), "128,") {
		t.Fatalf("ExportIGES failed or missing Entity 128: %v", err)
	}

	stl, err := ExportWindTunnelSTL(m, WindTunnelModelOptions{ScaleFactor: 0.05, StingDiameterMM: 12.0, StingDepthMM: 60.0})
	if err != nil || len(stl) < 84 {
		t.Fatalf("ExportWindTunnelSTL failed: %v", err)
	}
	triCount := binary.LittleEndian.Uint32(stl[80:84])
	if int(len(stl)) != 84+int(triCount)*50 || triCount < 32 {
		t.Fatalf("STL binary size mismatch: len=%d, tris=%d", len(stl), triCount)
	}

	tmf, err := ExportWindTunnel3MF(m, WindTunnelModelOptions{ScaleFactor: 0.05, StingDiameterMM: 12.0, StingDepthMM: 60.0})
	if err != nil {
		t.Fatalf("ExportWindTunnel3MF: %v", err)
	}
	zr, err := zip.NewReader(bytes.NewReader(tmf), int64(len(tmf)))
	if err != nil || len(zr.File) != 3 {
		t.Fatalf("3MF archive invalid: err=%v files=%d", err, len(zr.File))
	}

	vsp, err := ExportOpenVSP3(m)
	if err != nil || !strings.Contains(string(vsp), "<Vsp_Geometry>") {
		t.Fatalf("ExportOpenVSP3 failed: %v", err)
	}
}
