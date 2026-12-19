package prop

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
)

const sampleAPCDat = `
10x7E (10x7E-PERF.PE0)

                         APC PROPELLERS

            PROP RPM =    4000

      V       J      Pe       Ct       Cp      PWR    Torque   Thrust
    (mph)  (Adv_Ratio)                         (Hp)  (In-Lbf)   (Lbf)
    0.00   0.0000  0.0000   0.1120   0.0580   0.021   0.330     0.380
   15.00   0.3960  0.6420   0.0880   0.0540   0.020   0.310     0.298
   25.00   0.6600  0.7450   0.0450   0.0398   0.014   0.228     0.152

            PROP RPM =    8000

      V       J      Pe       Ct       Cp      PWR    Torque   Thrust
    (mph)  (Adv_Ratio)                         (Hp)  (In-Lbf)   (Lbf)
    0.00   0.0000  0.0000   0.1180   0.0560   0.162   1.270     1.600
   30.00   0.3960  0.6780   0.0940   0.0520   0.151   1.180     1.275
   50.00   0.6600  0.7820   0.0510   0.0380   0.110   0.860     0.692
`

const sampleUIUCData = `
# UIUC Propeller Database apce_10x7
# RPM = 4000
J       CT      CP      eta
0.100   0.1050  0.0570  0.184
0.400   0.0860  0.0530  0.649
0.700   0.0380  0.0360  0.739

# RPM = 6000
J       CT      CP      eta
0.100   0.1090  0.0550  0.198
0.400   0.0900  0.0510  0.706
0.700   0.0420  0.0350  0.840
`

func TestParseAPCAnd2DInterpolation(t *testing.T) {
	tbl, err := ParsePropPolarAuto("PER3_10x7E.dat", []byte(sampleAPCDat))
	if err != nil {
		t.Fatalf("ParsePropPolarAuto APC failed: %v", err)
	}
	if tbl.Format != "apc" || len(tbl.Curves) != 2 {
		t.Fatalf("unexpected APC table: format=%q curves=%d", tbl.Format, len(tbl.Curves))
	}
	if math.Abs(tbl.DiameterM-10.0*0.0254) > 1e-4 || math.Abs(tbl.PitchM-7.0*0.0254) > 1e-4 {
		t.Fatalf("expected 10x7 in parsed to m, got D=%.4f P=%.4f", tbl.DiameterM, tbl.PitchM)
	}

	// Exact midpoint interpolation at J=0.3960, RPM=6000 (halfway between 4000 and 8000).
	ct, cp, eta, ok := tbl.Eval(0.3960, 6000.0)
	if !ok {
		t.Fatal("Eval returned ok=false")
	}
	if math.Abs(ct-0.0910) > 1e-6 || math.Abs(cp-0.0530) > 1e-6 || math.Abs(eta-0.6600) > 1e-6 {
		t.Fatalf("midpoint 2D interp mismatch: CT=%.5f CP=%.5f eta=%.5f", ct, cp, eta)
	}

	// Bounds clamping and NaN rejection.
	if _, _, _, ok := tbl.Eval(math.NaN(), 6000); ok {
		t.Fatal("expected NaN J to return ok=false")
	}
	if _, _, _, ok := tbl.Eval(0.4, math.Inf(1)); ok {
		t.Fatal("expected Inf RPM to return ok=false")
	}
	ctLo, _, _, ok := tbl.Eval(-0.5, 1000)
	if !ok || math.Abs(ctLo-0.1120) > 1e-6 {
		t.Fatalf("expected low clamp to CT=0.1120, got %.5f (ok=%v)", ctLo, ok)
	}
}

func TestParseUIUCAndElectricPowertrainFallback(t *testing.T) {
	tbl, err := ParsePropPolarAuto("apce_10x7_uiuc.txt", []byte(sampleUIUCData))
	if err != nil {
		t.Fatalf("ParsePropPolarAuto UIUC failed: %v", err)
	}
	if tbl.Format != "uiuc" || len(tbl.Curves) != 2 {
		t.Fatalf("unexpected UIUC table: format=%q curves=%d", tbl.Format, len(tbl.Curves))
	}
	ct, cp, eta, ok := tbl.Eval(0.400, 5000.0)
	if !ok || math.Abs(ct-0.0880) > 1e-6 || math.Abs(cp-0.0520) > 1e-6 || math.Abs(eta-0.6775) > 1e-6 {
		t.Fatalf("UIUC 2D interp mismatch: CT=%.5f CP=%.5f eta=%.5f (ok=%v)", ct, cp, eta, ok)
	}

	spec := model.PropulsionSpec{
		ID:                "uav-prop-test-1",
		Type:              "electric",
		BatteryCellsS:     4,
		BatteryCapacityAh: 5.0,
		PropDiamM:         10.0 * 0.0254,
		PropPitchM:        7.0 * 0.0254,
		PropBlades:        2,
		MotorKV:           950.0,
	}

	// 1. Without registered table -> falls back cleanly to BEMT.
	UnregisterMeasuredProp(spec.ID)
	epBEMT := DefaultElectricPowertrain(spec, 16.0, 0.0, 0.80)
	if epBEMT.PropTable != nil {
		t.Fatal("expected nil PropTable before registration")
	}
	ptBEMT := SolveElectricPoint(epBEMT, 16.0, 1.225, nil, 0)
	if ptBEMT.ThrustN <= 0 || ptBEMT.RPM <= 0 {
		t.Fatalf("BEMT fallback produced invalid point: %+v", ptBEMT)
	}

	// 2. Register measured table -> DefaultElectricPowertrain binds it and SolveElectricPoint uses it.
	RegisterMeasuredProp(spec.ID, tbl)
	defer UnregisterMeasuredProp(spec.ID)
	epMeas := DefaultElectricPowertrain(spec, 16.0, 0.0, 0.80)
	if epMeas.PropTable == nil {
		t.Fatal("expected PropTable bound after RegisterMeasuredProp")
	}
	ptMeas := SolveElectricPoint(epMeas, 16.0, 1.225, nil, 0)
	if ptMeas.ThrustN <= 0 || ptMeas.RPM <= 0 || ptMeas.PropEfficiency <= 0 {
		t.Fatalf("measured prop table produced invalid point: %+v", ptMeas)
	}
	if math.Abs(ptMeas.ThrustN-ptBEMT.ThrustN) < 1e-6 && math.Abs(ptMeas.RPM-ptBEMT.RPM) < 1e-6 {
		t.Fatal("expected measured table solve to differ from generic BEMT fallback")
	}
}
