package storage_test

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"hash/crc32"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Aperture/pkg/storage"
)

func TestChaosB2_ReadColumnStoreUint64OverflowNoPanic(t *testing.T) {
	var hdr [64]byte
	copy(hdr[0:8], storage.MagicAeroDB[:])
	binary.LittleEndian.PutUint32(hdr[8:12], 1)
	binary.LittleEndian.PutUint32(hdr[12:16], 0)
	// footerOff + footerLen wraps around uint64 to 16 <= 64.
	binary.LittleEndian.PutUint64(hdr[16:24], 0xFFFFFFFFFFFFFFF0)
	binary.LittleEndian.PutUint64(hdr[24:32], 32)
	binary.LittleEndian.PutUint64(hdr[32:40], 1)
	binary.LittleEndian.PutUint32(hdr[40:44], 1)
	crc := crc32.Checksum(hdr[0:60], crc32.MakeTable(crc32.Castagnoli))
	binary.LittleEndian.PutUint32(hdr[60:64], crc)

	if _, err := storage.ReadColumnStore(bytes.NewReader(hdr[:])); err == nil {
		t.Fatal("expected error for uint64 overflow footer bounds, got nil")
	}
}

func TestChaosM2_WriteColumnStoreNaNInfRoundTrip(t *testing.T) {
	cs := &storage.ColumnStore{
		Magic:  storage.MagicTelemetry,
		Schema: "test.telemetry.v1",
		Columns: []storage.Column{
			{Name: "nan_col", Unit: "deg", Values: []float64{math.NaN(), math.Inf(1), math.Inf(-1)}},
			{Name: "mixed_col", Unit: "m/s", Values: []float64{math.NaN(), 42.5, math.Inf(1)}},
		},
	}
	var buf bytes.Buffer
	if err := storage.WriteColumnStore(&buf, cs); err != nil {
		t.Fatalf("WriteColumnStore with NaN/Inf failed: %v", err)
	}
	got, err := storage.ReadColumnStore(&buf)
	if err != nil {
		t.Fatalf("ReadColumnStore failed: %v", err)
	}
	if len(got.Columns) != 2 || !math.IsNaN(got.Columns[0].Values[0]) || got.Columns[1].Values[1] != 42.5 {
		t.Fatalf("unexpected round-trip values: %+v", got.Columns)
	}
}

func TestChaosM1_ExportCSVJaggedColumnsReturnsError(t *testing.T) {
	cs := &storage.ColumnStore{
		Columns: []storage.Column{
			{Name: "a", Values: []float64{1, 2, 3}},
			{Name: "b", Values: []float64{1}},
		},
	}
	var buf bytes.Buffer
	if err := storage.ExportCSV(&buf, cs); err == nil {
		t.Fatal("expected error for jagged ColumnStore in ExportCSV, got nil")
	}
}

func TestChaosM3_LoadProjectActiveRevMismatchRejected(t *testing.T) {
	dir := t.TempDir()
	ac, err := refdata.Ref1C172()
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.SaveProject(dir, storage.ProjectManifest{Name: "test"}, ac); err != nil {
		t.Fatalf("SaveProject: %v", err)
	}
	// Tamper project.json active_rev so it mismatches aircraft.json revision.
	projPath := filepath.Join(dir, "project.json")
	raw, err := os.ReadFile(projPath)
	if err != nil {
		t.Fatal(err)
	}
	var manifest storage.ProjectManifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	manifest.ActiveRev = "rev:0000000000000000000000000000000000000000000000000000000000000000"
	tampered, _ := json.Marshal(manifest)
	if err := os.WriteFile(projPath, tampered, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := storage.LoadProject(dir); err == nil {
		t.Fatal("expected error when manifest active_rev mismatches aircraft revision")
	}
}
