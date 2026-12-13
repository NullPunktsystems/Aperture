//go:build internal_research

package aesa

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/refdata"
)

func TestFreeSpaceRadarRangeEquationExact(t *testing.T) {
	// Analytical V&V: Exact closed-form Radar Range Equation check (< 1e-10 relative error).
	pAvg := 4000.0
	gTx := 3162.2776601683795 // 35 dBi
	gRx := 3162.2776601683795
	lam := 0.03                // 10 GHz
	sigma := 1.0               // 1 m^2
	tInt := 0.02               // 20 ms
	tSys := 450.0              // K
	lSys := 3.1622776601683795 // 5 dB
	snr := 20.0                // 13.01 dB

	got := FreeSpaceRangeM(pAvg, gTx, gRx, lam, sigma, tInt, tSys, lSys, snr)
	expected := math.Pow(
		(pAvg*gTx*gRx*lam*lam*sigma*tInt)/(math.Pow(4*math.Pi, 3)*BoltzmannK*tSys*lSys*snr),
		0.25,
	)
	relErr := math.Abs(got-expected) / expected
	t.Logf("Exact Free-Space R_max = %.6f km, relErr = %.3e", got*1e-3, relErr)
	if relErr > 1e-10 {
		t.Fatalf("FreeSpaceRangeM relative error %.3e exceeds 1e-10", relErr)
	}
}

func TestAESAArrayFitAndLPIRWR(t *testing.T) {
	f16, err := refdata.Ref3F16()
	if err != nil {
		t.Fatalf("Ref3F16: %v", err)
	}
	fit := FitNoseAperture(f16, 0.14, 0.08)
	if fit.EquivDiaM < 0.4 || fit.EquivDiaM > 1.2 {
		t.Fatalf("unexpected F-16 radome aperture diameter %.3f m", fit.EquivDiaM)
	}

	r5 := Default5thGenAESA(fit)
	d5 := r5.Derive()
	if !d5.GratingLobeFree || d5.NumTRModules < 500 {
		t.Fatalf("5th-gen AESA derived metrics unexpected: %+v", d5)
	}

	// Verify electronic scan loss reduces range at 45 deg off-boresight
	rBore := r5.DetectionRange(RangeCondition{TargetRCSM2: 1.0, ScanAngleDeg: 0, Mode: ModeSearch, Swerling: Swerling1, AltM: 10000})
	rOff := r5.DetectionRange(RangeCondition{TargetRCSM2: 1.0, ScanAngleDeg: 45, Mode: ModeSearch, Swerling: Swerling1, AltM: 10000})
	if rOff.DetectionRangeM >= rBore.DetectionRangeM {
		t.Fatalf("45-deg off-boresight range (%.1f km) should be < boresight (%.1f km)", rOff.DetectionRangeM*1e-3, rBore.DetectionRangeM*1e-3)
	}

	// Verify LPI mode drastically reduces adversary RWR intercept range vs non-LPI
	r5NonLPI := r5
	r5NonLPI.LPIMode = false
	rwrLPI := r5.RWRInterceptRangeM(-65, 0)
	rwrNoLPI := r5NonLPI.RWRInterceptRangeM(-65, 0)
	t.Logf("RWR Intercept Range: LPI=%.1f km vs Non-LPI=%.1f km", rwrLPI*1e-3, rwrNoLPI*1e-3)
	if rwrLPI >= 0.10*rwrNoLPI {
		t.Fatalf("LPI should cut RWR intercept range by >90%%: LPI=%.1f km, Non-LPI=%.1f km", rwrLPI*1e-3, rwrNoLPI*1e-3)
	}
}
