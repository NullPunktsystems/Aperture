package refdata

import (
	"math"
	"strings"
	"testing"
)

func TestParsePolarCSVFlexibleHeadersAndValidation(t *testing.T) {
	raw := `# Wind tunnel polar run 42
AoA (deg), C_L, CD_total, Cm_pitch
-2.0, 0.05, 0.018, -0.04
0.0,  0.25, 0.020, -0.05
4.0,  0.65, 0.032, -0.07
8.0,  1.05, 0.055, -0.09
`
	ds, err := ParsePolarCSV("WT-Run42", strings.NewReader(raw))
	if err != nil {
		t.Fatalf("ParsePolarCSV: %v", err)
	}
	if !ds.Valid() || len(ds.AlphaDeg) != 4 || !ds.HasCm || len(ds.Cm) != 4 {
		t.Fatalf("unexpected dataset: %+v", ds)
	}
	if math.Abs(ds.LD[2]-(0.65/0.032)) > 1e-6 {
		t.Fatalf("unexpected L/D[2]: got %.4f want %.4f", ds.LD[2], 0.65/0.032)
	}

	// Reject NaN and negative CD
	if _, err := ParsePolarCSV("bad", strings.NewReader("alpha,CL,CD\n0,NaN,0.02\n2,0.4,0.03\n")); err == nil {
		t.Fatalf("expected error on NaN CL")
	}
	if _, err := ParsePolarCSV("bad", strings.NewReader("alpha,CL,CD\n0,0.2,-0.01\n2,0.4,0.03\n")); err == nil {
		t.Fatalf("expected error on negative CD")
	}
	if _, err := ParsePolarCSV("bad", strings.NewReader("alpha,CL,CD\n0,0.2,0.02\n")); err == nil {
		t.Fatalf("expected error on <2 rows")
	}
}
