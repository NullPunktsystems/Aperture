package cert_test

import (
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/cert"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestCertPhysicsCbAAndDO330QualKit(t *testing.T) {
	t.Parallel()

	// 1. FAR 25.571 Bird Strike: 1.81 kg (4 lb) bird at 160 m/s on swept Ti leading edge.
	bs, err := cert.EvaluateBirdStrike(cert.BirdStrikeInput{
		BirdMassKg:      1.81,
		ImpactSpeedMS:   160.0,
		SkinThicknessMM: 3.5,
		SkinUltimateMPa: 900.0,
		SweepAngleDeg:   35.0,
		FastenerShearKN: 250.0,
	})
	if err != nil {
		t.Fatalf("EvaluateBirdStrike: %v", err)
	}
	if !bs.Pass || bs.HugoniotPeakMPa <= 0 || bs.PeakImpactForceKN <= 0 {
		t.Fatalf("expected swept Ti leading edge to pass bird strike, got %+v", bs)
	}

	// 2. FAR 25 Appendix C Icing degradation & anti-ice power budget.
	ice, err := cert.EvaluateIcingDegradation(cert.IcingInput{
		WingAreaM2:      28.0,
		WingSpanM:       10.5,
		CleanCLMax:      1.55,
		CleanCD0:        0.018,
		CleanStallMS:    62.0,
		LiquidWaterGM3:  0.6,
		ExposureMinutes: 45.0,
		StaticTempC:     -6.0,
		AntiIceAvailKW:  65.0,
	})
	if err != nil {
		t.Fatalf("EvaluateIcingDegradation: %v", err)
	}
	if !ice.Pass || ice.IcedCLMax >= 1.55 || ice.IcedCD0 <= 0.018 || ice.IcedStallMS <= 62.0 {
		t.Fatalf("unexpected icing degradation result: %+v", ice)
	}

	// 3. EWIS zonal separation check catches 270V busbar too close to fuel line (<75 mm).
	viols := cert.AuditEWISZonalSeparation([]cert.EWISRoute{
		{ID: "bus_270v", Kind: "power_270v", CenterCAD: math3d.Vec3{X: 5.0, Y: 0.10, Z: 0.0}},
		{ID: "fuel_feed", Kind: "fuel_line", CenterCAD: math3d.Vec3{X: 5.0, Y: 0.14, Z: 0.0}}, // 40mm < 75mm!
		{ID: "fbw_ch2", Kind: "redundant_fbw", CenterCAD: math3d.Vec3{X: 5.0, Y: -0.40, Z: 0.0}},
	})
	if len(viols) != 1 {
		t.Fatalf("expected exactly 1 EWIS violation (40mm < 75mm), got %+v", viols)
	}

	// 4. CbA Extrapolation Guard: inside domain authorized, outside domain HARD BLOCKED!
	dom := cert.CalibrationDomain{MachMin: 0.2, MachMax: 1.6, AoAMinDeg: -4, AoAMaxDeg: 18, MaxCorrelationErrPct: 3.0}
	okV := cert.EvaluateCbACredit(dom, cert.CbAQuery{Mach: 0.85, AoADeg: 6.0, CorrelationErrPct: 1.4})
	if !okV.CreditAuthorized || okV.Extrapolated {
		t.Fatalf("expected in-domain CbA credit authorized, got %+v", okV)
	}
	badV := cert.EvaluateCbACredit(dom, cert.CbAQuery{Mach: 2.4, AoADeg: 6.0, CorrelationErrPct: 1.4})
	if badV.CreditAuthorized || !badV.Extrapolated {
		t.Fatalf("expected out-of-domain Mach 2.4 to block CbA credit, got %+v", badV)
	}

	// 5. DO-330 TQL-5 Qualification Pack deterministic SHA-256 digest.
	k1 := cert.GenerateDO330QualKit("Aperture", "1.0.0", map[string]string{"vlm": "PASS", "hwproto": "PASS"})
	k2 := cert.GenerateDO330QualKit("Aperture", "1.0.0", map[string]string{"vlm": "PASS", "hwproto": "PASS"})
	if k1.EvidenceSHA256 == "" || k1.EvidenceSHA256 != k2.EvidenceSHA256 {
		t.Fatalf("DO-330 qual kit SHA-256 not deterministic: %q vs %q", k1.EvidenceSHA256, k2.EvidenceSHA256)
	}
}
