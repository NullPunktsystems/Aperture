//go:build internal_research

package datagen

import (
	"bytes"
	"context"
	"encoding/csv"
	"math"
	"strconv"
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

func TestFighterWingWidebandRCSMonotonicWithSweep(t *testing.T) {
	var buf bytes.Buffer
	n, err := GenerateFighterWingStealthDataset(context.Background(), 120, 777, 4, "csv", &buf)
	if err != nil || n < 100 {
		t.Fatalf("GenerateFighterWingStealthDataset: n=%d err=%v", n, err)
	}
	rows, err := csv.NewReader(strings.NewReader(buf.String())).ReadAll()
	if err != nil {
		t.Fatalf("parse CSV: %v", err)
	}
	var sx, sy, sxx, syy, sxy float64
	cnt := float64(len(rows) - 1)
	for _, r := range rows[1:] {
		sw, err1 := strconv.ParseFloat(r[3], 64)
		rcsVal, err2 := strconv.ParseFloat(r[15], 64)
		if err1 != nil || err2 != nil || math.IsNaN(rcsVal) || math.IsInf(rcsVal, 0) {
			t.Fatalf("invalid row: %v", r)
		}
		sx += sw
		sy += rcsVal
		sxx += sw * sw
		syy += rcsVal * rcsVal
		sxy += sw * rcsVal
	}
	mx, my := sx/cnt, sy/cnt
	corr := (sxy/cnt - mx*my) / math.Sqrt((sxx/cnt-mx*mx)*(syy/cnt-my*my))
	if corr > -0.45 {
		t.Fatalf("expected wideband FrontalRCS_dBsm to correlate negatively with sweep_deg (corr <= -0.45), got %.4f", corr)
	}
}
