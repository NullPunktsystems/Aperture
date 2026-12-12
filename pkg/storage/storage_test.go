package storage

import (
	"bytes"
	"encoding/binary"
	"math"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

func TestProjectSaveLoadRoundTrip(t *testing.T) {
	dir := t.TempDir()
	ac := &model.AircraftModel{
		Schema: model.SchemaAircraft,
		Meta:   model.AircraftMetadata{ID: "demo-1", Name: "Demo Wing", Classification: "uav"},
		Ref:    model.ReferenceGeom{SRef: 2.5, BRef: 5.0, CRef: 0.5, MRCCAD: math3d.Vec3{X: 1.0}},
	}
	if err := SaveProject(dir, ProjectManifest{Name: "Demo"}, ac); err != nil {
		t.Fatalf("SaveProject failed: %v", err)
	}
	manifest, loaded, err := LoadProject(dir)
	if err != nil {
		t.Fatalf("LoadProject failed: %v", err)
	}
	if manifest.ActiveRev != ac.Revision || loaded.Revision != ac.Revision {
		t.Fatalf("Revision mismatch: manifest=%s loaded=%s orig=%s", manifest.ActiveRev, loaded.Revision, ac.Revision)
	}
}

func TestColumnStoreAndExports(t *testing.T) {
	cs := &ColumnStore{
		Magic:      MagicAeroDB,
		Schema:     model.SchemaAeroDB,
		Provenance: "prov:deadbeef",
		Columns: []Column{
			{Name: "alpha", Unit: "rad", Values: []float64{-0.05, 0.0, 0.05, 0.10}},
			{Name: "CL", Unit: "1", Values: []float64{-0.25, 0.12, 0.52, 0.91}},
		},
	}

	var bin bytes.Buffer
	if err := WriteColumnStore(&bin, cs); err != nil {
		t.Fatalf("WriteColumnStore failed: %v", err)
	}
	got, err := ReadColumnStore(&bin)
	if err != nil {
		t.Fatalf("ReadColumnStore failed: %v", err)
	}
	if got.Provenance != cs.Provenance || len(got.Columns) != 2 || len(got.Columns[1].Values) != 4 {
		t.Fatalf("ColumnStore round-trip mismatch: %+v", got)
	}
	for i := range cs.Columns[1].Values {
		if math.Abs(got.Columns[1].Values[i]-cs.Columns[1].Values[i]) > 0 {
			t.Fatalf("bit-exact float mismatch at %d", i)
		}
	}

	// CSV export
	var csvBuf bytes.Buffer
	if err := ExportCSV(&csvBuf, cs); err != nil {
		t.Fatalf("ExportCSV failed: %v", err)
	}
	if !strings.Contains(csvBuf.String(), "alpha [rad],CL [1]") {
		t.Fatalf("unexpected CSV header: %s", csvBuf.String())
	}

	// JSON export
	var jsonBuf bytes.Buffer
	if err := ExportJSON(&jsonBuf, cs); err != nil {
		t.Fatalf("ExportJSON failed: %v", err)
	}
	if !strings.Contains(jsonBuf.String(), `"provenance": "prov:deadbeef"`) {
		t.Fatalf("unexpected JSON output: %s", jsonBuf.String())
	}

	// MATLAB v5 export
	var matBuf bytes.Buffer
	if err := ExportMATLABv5(&matBuf, cs); err != nil {
		t.Fatalf("ExportMATLABv5 failed: %v", err)
	}
	raw := matBuf.Bytes()
	if len(raw) <= 128 || string(raw[126:128]) != "IM" || binary.LittleEndian.Uint16(raw[124:126]) != 0x0100 {
		t.Fatalf("invalid MATLAB v5 header (len=%d)", len(raw))
	}
}
