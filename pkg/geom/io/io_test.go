package io

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

func TestCADAndAeroExporters(t *testing.T) {
	ac := &model.AircraftModel{
		Schema: model.SchemaAircraft,
		Meta:   model.AircraftMetadata{ID: "io-test", Name: "ExportTest"},
		Ref:    model.ReferenceGeom{SRef: 15.0, BRef: 10.0, CRef: 1.5, MRCCAD: math3d.Vec3{X: 2.0}},
		Geometry: model.GeometryTree{
			Wings: []model.WingSpec{{
				ID:        "wing_main",
				Name:      "MainWing",
				Role:      "main_wing",
				Symmetric: true,
				Sections: []model.WingSection{
					{SpanY: 0, Chord: 2.0, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
					{SpanY: 5, Chord: 1.0, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
				},
			}},
		},
	}

	ew, err := component.EvaluateWing(ac.Geometry.Wings[0], 25)
	if err != nil {
		t.Fatalf("EvaluateWing failed: %v", err)
	}
	pm := mesh.BuildWingMesh(ew, 1, 1)

	// Binary STL
	var stlBin bytes.Buffer
	if err := WriteSTLBinary(&stlBin, pm, ""); err != nil {
		t.Fatalf("WriteSTLBinary failed: %v", err)
	}
	triCount := binary.LittleEndian.Uint32(stlBin.Bytes()[80:84])
	if wantLen := 84 + int(triCount)*50; stlBin.Len() != wantLen || triCount == 0 {
		t.Fatalf("binary STL size mismatch: len=%d want=%d tris=%d", stlBin.Len(), wantLen, triCount)
	}

	// ASCII STL
	var stlAsc bytes.Buffer
	if err := WriteSTLAscii(&stlAsc, pm, "wing"); err != nil || !strings.Contains(stlAsc.String(), "endsolid wing") {
		t.Fatalf("WriteSTLAscii failed: err=%v", err)
	}

	// OBJ
	var obj bytes.Buffer
	if err := WriteOBJ(&obj, pm, "wing"); err != nil || !strings.Contains(obj.String(), "f ") {
		t.Fatalf("WriteOBJ failed: err=%v", err)
	}

	// glTF 2.0
	var gltf bytes.Buffer
	if err := WriteGLTF2(&gltf, pm, "wing"); err != nil {
		t.Fatalf("WriteGLTF2 failed: %v", err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(gltf.Bytes(), &parsed); err != nil {
		t.Fatalf("glTF JSON invalid: %v", err)
	}

	// AVL
	var avl bytes.Buffer
	if err := WriteAVL(&avl, ac, []*component.EvaluatedWing{ew}); err != nil || !strings.Contains(avl.String(), "YDUPLICATE") {
		t.Fatalf("WriteAVL failed: err=%v", err)
	}

	// OpenVSP .vsp3
	var vsp bytes.Buffer
	if err := WriteOpenVSP3(&vsp, ac); err != nil || !strings.Contains(vsp.String(), "<Vsp_Geometry>") {
		t.Fatalf("WriteOpenVSP3 failed: err=%v", err)
	}

	// JSBSim XML
	var jsb bytes.Buffer
	if err := WriteJSBSimMetrics(&jsb, ac); err != nil || !strings.Contains(jsb.String(), "<wingarea") {
		t.Fatalf("WriteJSBSimMetrics failed: err=%v", err)
	}
}
