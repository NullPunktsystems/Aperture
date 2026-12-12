package db

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/storage"
)

func TestAeroDBControlNaNAndMalformedExportSafety(t *testing.T) {
	t.Parallel()

	adb := buildSampleAeroDB(t)
	var out AeroCoeffs

	// Non-finite control deflection must be rejected cleanly.
	qBad := AeroQuery{Mach: 0.4, Alpha: 0.05}
	qBad.Controls[model.SlotElevator] = math.NaN()
	if err := adb.Lookup(&qBad, &out); err == nil {
		t.Fatal("expected error for NaN control deflection in AeroDB.Lookup")
	}
	qBad.Controls[model.SlotElevator] = math.Inf(-1)
	if err := adb.Lookup(&qBad, &out); err == nil {
		t.Fatal("expected error for -Inf control deflection in AeroDB.Lookup")
	}

	// Non-finite dynamic pressure in Spanload must return an error.
	qValid := AeroQuery{Mach: 0.4, Alpha: 0.05}
	if _, err := adb.Spanload(context.Background(), SpanloadQuery{AeroQuery: qValid, DynPressure: math.NaN()}); err == nil {
		t.Fatal("expected error for NaN DynPressure in AeroDB.Spanload")
	}

	// Nil and truncated AeroDB instances must not panic during exports.
	var nilDB *AeroDB
	_ = nilDB.ToColumnStore()
	_ = nilDB.ExportJSBSimXML()
	_ = nilDB.ExportDATCOM()

	trunc := &AeroDB{
		MachAxis:  []float64{0.2, 0.8},
		AlphaAxis: []float64{0.0, 0.1},
		BetaAxis:  []float64{}, // empty BetaAxis previously caused OOB panic
		BaseSlab:  []float64{1, 2},
	}
	if cs := trunc.ToColumnStore(); len(cs.Columns) != 0 {
		t.Fatalf("expected empty columns for malformed AeroDB, got %d", len(cs.Columns))
	}
	_ = trunc.ExportJSBSimXML()
	_ = trunc.ExportDATCOM()

	// Corrupted .aerodb payload with valid magic + SHA-256 but truncated BaseSlab must fail LoadFile.
	badJSON := []byte(`{"schema":"aperture.aerodb.v1","mach_axis":[0.2,0.5],"alpha_axis":[0.0],"beta_axis":[0.0],"base_slab":[0.1]}`)
	sum := sha256.Sum256(badJSON)
	var buf bytes.Buffer
	buf.Write(storage.MagicAeroDB[:])
	_ = binary.Write(&buf, binary.LittleEndian, uint64(len(badJSON)))
	buf.Write(sum[:])
	buf.Write(badJSON)
	corruptPath := filepath.Join(t.TempDir(), "corrupt.aerodb")
	if err := os.WriteFile(corruptPath, buf.Bytes(), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if _, err := LoadFile(corruptPath); err == nil {
		t.Fatal("expected LoadFile to reject .aerodb with mismatched BaseSlab dimensions")
	}
}
