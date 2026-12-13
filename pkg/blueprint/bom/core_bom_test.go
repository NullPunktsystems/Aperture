package bom

import (
	"encoding/json"
	"math"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	cadbom "github.com/NullPunktsystems/Gongjang-core/pkg/cad/bom"
)

func TestBuildAircraftCoreBOM_ArrowX1Deterministic(t *testing.T) {
	t.Parallel()

	ac, err := refdata.Ref2B747()
	if err != nil {
		t.Fatalf("Ref2B747: %v", err)
	}

	r1, err := BuildAircraftCoreBOM(ac)
	if err != nil {
		t.Fatalf("BuildAircraftCoreBOM run 1: %v", err)
	}
	r2, err := BuildAircraftCoreBOM(ac)
	if err != nil {
		t.Fatalf("BuildAircraftCoreBOM run 2: %v", err)
	}

	if len(r1.SHA256) != 64 || r1.SHA256 != r2.SHA256 {
		t.Fatalf("expected deterministic 64-hex SHA256, got %q vs %q", r1.SHA256, r2.SHA256)
	}
	if r1.TotalUniqueParts == 0 || r1.TotalQuantity == 0 {
		t.Fatalf("expected non-empty BOM lines, got unique=%d qty=%d", r1.TotalUniqueParts, r1.TotalQuantity)
	}
	if r1.TotalMassKG <= 1000.0 || math.IsNaN(r1.TotalMassKG) || math.IsInf(r1.TotalMassKG, 0) {
		t.Fatalf("expected realistic Arrow-X1 BOM mass > 1000 kg, got %v", r1.TotalMassKG)
	}
	for i := 0; i < 3; i++ {
		if math.IsNaN(r1.CenterOfGravityM[i]) || math.IsInf(r1.CenterOfGravityM[i], 0) {
			t.Fatalf("non-finite CG[%d]: %v", i, r1.CenterOfGravityM)
		}
	}
	if len(r1.MassByCategory) == 0 {
		t.Fatalf("expected non-empty MassByCategory")
	}

	jsonBytes, err := cadbom.FormatJSON(r1)
	if err != nil {
		t.Fatalf("FormatJSON: %v", err)
	}
	var decoded cadbom.BOMReport
	if err := json.Unmarshal(jsonBytes, &decoded); err != nil {
		t.Fatalf("unmarshal FormatJSON: %v", err)
	}
	if decoded.SHA256 != r1.SHA256 {
		t.Fatalf("JSON round-trip SHA256 mismatch: %q vs %q", decoded.SHA256, r1.SHA256)
	}

	csvOut := cadbom.FormatCSV(r1)
	if !strings.HasPrefix(csvOut, "PartNumber,Manufacturer,Category,") || !strings.Contains(csvOut, "AS9100") {
		t.Fatalf("unexpected CSV output:\n%s", csvOut)
	}

	mdOut := cadbom.FormatMarkdown(r1)
	if !strings.Contains(mdOut, "# Bill of Materials") || !strings.Contains(mdOut, r1.SHA256) {
		t.Fatalf("unexpected Markdown output:\n%s", mdOut)
	}
}

func TestBuildAircraftCoreBOM_NilAndEmptyGuards(t *testing.T) {
	t.Parallel()

	if _, err := BuildAircraftCoreBOM(nil); err == nil {
		t.Fatalf("expected error for nil AircraftModel")
	}

	emptyRep, err := BuildAircraftCoreBOM(&model.AircraftModel{})
	if err != nil {
		t.Fatalf("empty AircraftModel error: %v", err)
	}
	if emptyRep.TotalUniqueParts != 0 || emptyRep.TotalMassKG != 0 || len(emptyRep.SHA256) != 64 {
		t.Fatalf("unexpected empty BOMReport: %+v", emptyRep)
	}
}
