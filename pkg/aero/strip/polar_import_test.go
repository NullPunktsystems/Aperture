package strip

import (
	"math"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/aero/l1"
)

func TestNewMultiReSectionPolarInStrip(t *testing.T) {
	raw := `
 Calculated polar for: NACA 2412
 1 1 Reynolds number fixed          Mach number fixed
 Mach =   0.000     Re =     0.100 e 6     Ncrit =   9.000
  alpha    CL        CD       CDp       CM     Top_Xtr  Bot_Xtr
 ------ -------- --------- --------- -------- -------- --------
 -4.000  -0.1800   0.01650   0.00620  -0.0500   1.0000   0.2000
  0.000   0.2350   0.01380   0.00460  -0.0525   0.8500   0.9200
  4.000   0.6420   0.01580   0.00610  -0.0520   0.5200   1.0000
 10.000   1.1900   0.02900   0.01800  -0.0440   0.1400   1.0000

 Calculated polar for: NACA 2412
 1 1 Reynolds number fixed          Mach number fixed
 Mach =   0.000     Re =     1.000 e 6     Ncrit =   9.000
  alpha    CL        CD       CDp       CM     Top_Xtr  Bot_Xtr
 ------ -------- --------- --------- -------- -------- --------
 -4.000  -0.1950   0.00720   0.00190  -0.0510   0.9200   0.1600
  0.000   0.2450   0.00560   0.00120  -0.0540   0.5800   0.6600
  4.000   0.6780   0.00680   0.00170  -0.0538   0.3100   0.9700
 10.000   1.2800   0.01350   0.00620  -0.0470   0.0800   1.0000
`
	set, err := l1.ParseXFOILPolarSet(strings.NewReader(raw))
	if err != nil {
		t.Fatalf("ParseXFOILPolarSet: %v", err)
	}
	sp, err := NewMultiReSectionPolar(set)
	if err != nil {
		t.Fatalf("NewMultiReSectionPolar: %v", err)
	}
	if !sp.HasMultiReTable() {
		t.Fatalf("expected HasMultiReTable() == true")
	}

	// Inside table: should match log-Re interpolation exactly.
	sLow := sp.Eval(4.0*math.Pi/180.0, 1e5)
	sHigh := sp.Eval(4.0*math.Pi/180.0, 1e6)
	if math.Abs(sLow.Cl-0.6420) > 1e-4 || math.Abs(sHigh.Cl-0.6780) > 1e-4 {
		t.Fatalf("unexpected Cl at Re=1e5 (%.4f) / Re=1e6 (%.4f)", sLow.Cl, sHigh.Cl)
	}
	if sLow.Cd <= sHigh.Cd {
		t.Fatalf("expected lower Re to have higher Cd: low=%.5f high=%.5f", sLow.Cd, sHigh.Cd)
	}

	// Deep post-stall beyond tabulated range: must remain finite and drop off cleanly.
	sDeep := sp.Eval(35.0*math.Pi/180.0, 5e5)
	if !isFinite(sDeep.Cl) || !isFinite(sDeep.Cd) || sDeep.Cd <= sHigh.Cd {
		t.Fatalf("unphysical deep post-stall fallback: %+v", sDeep)
	}
}
