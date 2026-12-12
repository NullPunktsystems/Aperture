package verify_test

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/flight"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/prop"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Aperture/pkg/structures"
	"github.com/NullPunktsystems/Aperture/pkg/vv"
)

func TestVV_PropulsionCyclesAndInlet(t *testing.T) {
	// 1. MIL-E-5008B exact inlet recovery checkpoints
	milChecks := []struct {
		m, want float64
	}{
		{0.8, 1.0000},
		{1.0, 1.0000},
		{1.5, 1.0 - 0.075*math.Pow(0.5, 1.35)},
		{2.0, 0.9250},
		{2.5, 1.0 - 0.075*math.Pow(1.5, 1.35)},
	}
	for _, tc := range milChecks {
		got := prop.MIL5008BRecovery(tc.m)
		if r := vv.CheckScalar(vv.ToleranceSpec{Name: "MIL-E-5008B", RelTol: 1e-3}, tc.want, got); r.Verdict == vv.VerdictFail {
			t.Errorf("M=%.1f: %s", tc.m, r.Message)
		}
	}

	// 2. J85-class Pure Turbojet (SLS)
	j85Cfg := prop.CycleConfig{
		Name:              "J85-Ref",
		Arch:              prop.ArchTurbojet,
		Fuel:              prop.FuelJetA,
		Inlet:             prop.InletSpec{Type: prop.InletSubsonic, PiDMax: 0.98},
		Nozzle:            prop.NozzleSpec{Type: prop.NozzleConvergent, Cfg: 0.98, PiN: 0.98},
		DesignMassFlowKgS: 24.0,
		OPR:               8.3,
		Tt4MaxK:           1250.0,
		EtaComp:           0.85,
		EtaBurner:         0.98,
		PiBurner:          0.96,
		EtaHPT:            0.89,
		EtaMechH:          0.99,
	}
	resJ85, err := prop.SolveBraytonPoint(j85Cfg, 0.0, 288.15, 101325.0, 1.0, 0, 0)
	if err != nil {
		t.Fatalf("J85 SolveBraytonPoint: %v", err)
	}
	if resJ85.InstalledN <= 10000.0 || resJ85.TSFC <= 0 || len(resJ85.Stations) == 0 {
		t.Errorf("J85 unexpected cycle result: Fn=%.1f N TSFC=%.3e stations=%d", resJ85.InstalledN, resJ85.TSFC, len(resJ85.Stations))
	}

	// 3. F100-class Afterburning Fighter Turbofan: Max AB must significantly exceed Dry Mil
	f100Cfg := prop.CycleConfig{
		Name:              "F100-Ref",
		Arch:              prop.ArchMixedTurbofanAB,
		Fuel:              prop.FuelJetA,
		Inlet:             prop.InletSpec{Type: prop.InletMIL5008B, PiDMax: 0.98},
		Nozzle:            prop.NozzleSpec{Type: prop.NozzleCD, Cfg: 0.97, PiN: 0.98, AreaRatioMax: 2.0},
		DesignMassFlowKgS: 112.5,
		BPR:               0.36,
		FPR:               3.8,
		OPR:               32.0,
		Tt4MaxK:           1750.0,
		Tt7MaxK:           2100.0,
		HasAfterburner:    true,
		EtaFan:            0.87,
		EtaComp:           0.86,
		EtaBurner:         0.99,
		PiBurner:          0.96,
		EtaHPT:            0.90,
		EtaLPT:            0.90,
		EtaMechH:          0.99,
		EtaMechL:          0.99,
		PiMixer:           0.98,
		PiABDry:           0.97,
		PiABWet:           0.94,
		EtaAB:             0.92,
	}
	f100Dry, err := prop.SolveBraytonPoint(f100Cfg, 0.0, 288.15, 101325.0, 0.85, 0, 0)
	if err != nil {
		t.Fatalf("F100 Dry: %v", err)
	}
	f100AB, err := prop.SolveBraytonPoint(f100Cfg, 0.0, 288.15, 101325.0, 1.0, 0, 0)
	if err != nil {
		t.Fatalf("F100 AB: %v", err)
	}
	if f100AB.InstalledN <= f100Dry.InstalledN {
		t.Errorf("expected F100 AB thrust (%.0f N) > Dry thrust (%.0f N)", f100AB.InstalledN, f100Dry.InstalledN)
	}

	// 4. CFM56-class High-Bypass Civil Turbofan (SLS)
	cfmCfg := prop.CycleConfig{
		Name:              "CFM56-Ref",
		Arch:              prop.ArchSeparateTurbofan,
		Fuel:              prop.FuelJetA,
		Inlet:             prop.InletSpec{Type: prop.InletSubsonic, PiDMax: 0.99},
		Nozzle:            prop.NozzleSpec{Type: prop.NozzleConvergent, Cfg: 0.99, PiN: 0.99},
		BypassNozzle:      prop.NozzleSpec{Type: prop.NozzleConvergent, Cfg: 0.99, PiN: 0.99},
		DesignMassFlowKgS: 355.0,
		BPR:               5.5,
		FPR:               1.65,
		OPR:               32.6,
		Tt4MaxK:           1600.0,
		EtaFan:            0.90,
		EtaComp:           0.88,
		EtaBurner:         0.99,
		PiBurner:          0.96,
		EtaHPT:            0.91,
		EtaLPT:            0.91,
		EtaMechH:          0.99,
		EtaMechL:          0.99,
	}
	resCFM, err := prop.SolveBraytonPoint(cfmCfg, 0.0, 288.15, 101325.0, 1.0, 0, 0)
	if err != nil {
		t.Fatalf("CFM56 SolveBraytonPoint: %v", err)
	}
	if resCFM.InstalledN <= 50000.0 || resCFM.TSFC >= resJ85.TSFC {
		t.Errorf("CFM56 should have high thrust & lower TSFC than J85: Fn=%.0f TSFC=%.3e vs J85=%.3e",
			resCFM.InstalledN, resCFM.TSFC, resJ85.TSFC)
	}
}

func TestVV_6DOFRigidBodyConservationAndWGS84(t *testing.T) {
	// 1. V-6DOF-01: Torque-free asymmetric rigid body energy & angular momentum conservation
	Ixx, Iyy, Izz := 100.0, 250.0, 400.0
	I := math3d.Mat3{
		Ixx, 0, 0,
		0, Iyy, 0,
		0, 0, Izz,
	}
	IInv := math3d.Mat3{
		1 / Ixx, 0, 0,
		0, 1 / Iyy, 0,
		0, 0, 1 / Izz,
	}
	ac := &flight.Aircraft6DOF{
		MassKg:   1000.0,
		IBody:    I,
		IInvBody: IInv,
		Flags: flight.SimIsolationFlags{
			DisableAero:          true,
			DisablePropulsion:    true,
			DisableGravity:       true,
			DisableEarthRotation: true,
			FlatEarth:            true,
			FixedMass:            true,
		},
	}
	st := flight.State6DOF{
		Quat:      math3d.IdentityQuat(),
		OmegaBody: math3d.Vec3{X: 0.5, Y: 1.2, Z: 0.3},
	}
	var u flight.ControlInput

	energy := func(w math3d.Vec3) float64 {
		return 0.5 * (Ixx*w.X*w.X + Iyy*w.Y*w.Y + Izz*w.Z*w.Z)
	}
	angMomNorm := func(w math3d.Vec3) float64 {
		return math.Sqrt((Ixx*w.X)*(Ixx*w.X) + (Iyy*w.Y)*(Iyy*w.Y) + (Izz*w.Z)*(Izz*w.Z))
	}

	e0 := energy(st.OmegaBody)
	h0 := angMomNorm(st.OmegaBody)
	for step := 0; step < 10000; step++ {
		ac.StepRK4(&st, &u, 0.01) // 100 seconds
	}
	e1 := energy(st.OmegaBody)
	h1 := angMomNorm(st.OmegaBody)

	if r := vv.CheckScalar(vv.ToleranceSpec{Name: "TorqueFree E_rot", RelTol: 1e-8}, e0, e1); r.Verdict == vv.VerdictFail {
		t.Errorf("%s", r.Message)
	}
	if r := vv.CheckScalar(vv.ToleranceSpec{Name: "TorqueFree |H|", RelTol: 1e-8}, h0, h1); r.Verdict == vv.VerdictFail {
		t.Errorf("%s", r.Message)
	}
	if r := vv.CheckScalar(vv.ToleranceSpec{Name: "QuatNorm", AbsTol: 1e-12}, 1.0, st.Quat.Norm()); r.Verdict == vv.VerdictFail {
		t.Errorf("%s", r.Message)
	}

	// 2. V-6DOF-04: WGS-84 Somigliana gravity at Equator, 45 deg, and Pole
	gEq := flight.NormalGravityWGS84(0.0, 0.0)
	g45 := flight.NormalGravityWGS84(math.Pi/4.0, 0.0)
	gPole := flight.NormalGravityWGS84(math.Pi/2.0, 0.0)
	if r := vv.CheckScalar(vv.ToleranceSpec{Name: "WGS84 g(0)", Unit: "m/s2", RelTol: 1e-5}, 9.7803253, gEq); r.Verdict == vv.VerdictFail {
		t.Errorf("%s", r.Message)
	}
	if r := vv.CheckScalar(vv.ToleranceSpec{Name: "WGS84 g(45)", Unit: "m/s2", RelTol: 1e-5}, 9.806199, g45); r.Verdict == vv.VerdictFail {
		t.Errorf("%s", r.Message)
	}
	if r := vv.CheckScalar(vv.ToleranceSpec{Name: "WGS84 g(90)", Unit: "m/s2", RelTol: 1e-5}, 9.8321849, gPole); r.Verdict == vv.VerdictFail {
		t.Errorf("%s", r.Message)
	}
}

func TestVV_AeroelasticFlutterAndRefAircraftLibrary(t *testing.T) {
	// Goland 2-DOF Theodorsen p-k flutter screening benchmark
	spec := structures.TypicalSectionSpec{
		SemiChordB:  0.9144, // c = 1.8288 m
		MassPerSpan: 35.71,
		StaticUnbal: 35.71 * 0.20 * 0.9144,
		InertiaEA:   8.64,
		OmegaH:      50.0,
		OmegaTheta:  87.0,
		AH:          -0.34,
		ZetaH:       0.0,
		ZetaTheta:   0.0,
		RhoKgM3:     1.225,
	}
	rep := structures.SolvePKFlutter2DOF(spec, 40.0, 220.0, 120.0, 36)
	if len(rep.Points) == 0 {
		t.Fatalf("expected non-empty p-k flutter sweep points")
	}

	// Verify all 4 Reference Aircraft load with valid structural envelopes
	all, err := refdata.AllReferenceAircraft()
	if err != nil {
		t.Fatalf("AllReferenceAircraft: %v", err)
	}
	for _, m := range all {
		if m.Structure.NLimitPos <= 0 || m.Structure.NLimitNeg >= 0 || m.Structure.SafetyFactor < 1.5 {
			t.Errorf("%s invalid structural spec: %+v", m.Meta.ID, m.Structure)
		}
	}
}
