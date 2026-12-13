//go:build internal_research

package datagen

import (
	"bytes"
	"context"
	"encoding/csv"
	"strings"
	"testing"
)

func TestAirfoilAndFighterWingStealthDatagenCSV(t *testing.T) {
	var airfoilBuf bytes.Buffer
	nAir, err := GenerateAirfoilDataset(context.Background(), 12, 42, 4, "csv", &airfoilBuf)
	if err != nil {
		t.Fatalf("GenerateAirfoilDataset failed: %v", err)
	}
	if nAir < 10 {
		t.Fatalf("expected >=10 valid airfoil samples, got %d", nAir)
	}
	rows, err := csv.NewReader(strings.NewReader(airfoilBuf.String())).ReadAll()
	if err != nil {
		t.Fatalf("parse airfoil CSV: %v", err)
	}
	if len(rows) != nAir+1 || len(rows[0]) != 18 {
		t.Fatalf("expected %d rows x 18 cols (12 in + 6 out), got %d x %d", nAir+1, len(rows), len(rows[0]))
	}

	var wingBuf bytes.Buffer
	nWing, err := GenerateFighterWingStealthDataset(context.Background(), 8, 99, 4, "csv", &wingBuf)
	if err != nil {
		t.Fatalf("GenerateFighterWingStealthDataset failed: %v", err)
	}
	if nWing != 8 {
		t.Fatalf("expected 8 valid fighter wing samples, got %d", nWing)
	}
	wRows, err := csv.NewReader(strings.NewReader(wingBuf.String())).ReadAll()
	if err != nil {
		t.Fatalf("parse fighter wing CSV: %v", err)
	}
	if len(wRows) != nWing+1 || len(wRows[0]) != 17 {
		t.Fatalf("expected %d rows x 17 cols (10 in + 7 out), got %d x %d", nWing+1, len(wRows), len(wRows[0]))
	}
}
