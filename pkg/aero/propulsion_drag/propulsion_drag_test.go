package propulsion_drag_test

import (
	"errors"
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/aero/propulsion_drag"
	"github.com/NullPunktsystems/Aperture/pkg/geom/gear"
	"github.com/NullPunktsystems/Aperture/pkg/geom/intake"
)

func TestGearDragOrderingRetractedWheelPantDeployedAndTransit(t *testing.T) {
	t.Parallel()
	const sRef = 16.2
	const mach = 0.25

	tri := gear.DefaultTricycleConfig()
	ret, err := propulsion_drag.EvaluateGearDrag(tri, 0.0, sRef, mach)
	if err != nil {
		t.Fatalf("retracted drag: %v", err)
	}
	if ret.TotalDeltaCD0 != 0 {
		t.Fatalf("expected clean retracted gear TotalDeltaCD0 == 0, got %.6f", ret.TotalDeltaCD0)
	}

	dep, err := propulsion_drag.EvaluateGearDrag(tri, 1.0, sRef, mach)
	if err != nil {
		t.Fatalf("deployed drag: %v", err)
	}
	if dep.TotalDeltaCD0 <= 0.010 || dep.TotalDeltaCD0 >= 0.060 {
		t.Fatalf("expected realistic deployed tricycle DeltaCD0 in (0.010, 0.060), got %.5f", dep.TotalDeltaCD0)
	}

	// Compare unfaired round-strut fixed gear vs streamlined strut + wheel-pant fixed gear.
	tdUnfaired := gear.DefaultTaildraggerConfig(false)
	for i := range tdUnfaired.Assemblies {
		tdUnfaired.Assemblies[i].StreamlinedStrut = false
	}
	tdFaired := gear.DefaultTaildraggerConfig(true)

	unfairedDrag, err := propulsion_drag.EvaluateGearDrag(tdUnfaired, 1.0, sRef, mach)
	if err != nil {
		t.Fatalf("unfaired taildragger: %v", err)
	}
	fairedDrag, err := propulsion_drag.EvaluateGearDrag(tdFaired, 1.0, sRef, mach)
	if err != nil {
		t.Fatalf("faired taildragger: %v", err)
	}

	// Strict physical ordering: Retracted < Streamlined+WheelPant < Unfaired Deployed!
	if !(ret.TotalDeltaCD0 < fairedDrag.TotalDeltaCD0 && fairedDrag.TotalDeltaCD0 < unfairedDrag.TotalDeltaCD0) {
		t.Fatalf("expected DeltaCD0 ordering retracted(%.5f) < wheel-pant(%.5f) < unfaired(%.5f)",
			ret.TotalDeltaCD0, fairedDrag.TotalDeltaCD0, unfairedDrag.TotalDeltaCD0)
	}

	// Pre-closing transport main bay doors peak transit door drag around deployFrac = 0.5.
	triPreClose := gear.DefaultTricycleConfig()
	triPreClose.MainDoorsCloseWhenDown = true
	mid, err := propulsion_drag.EvaluateGearDrag(triPreClose, 0.5, sRef, mach)
	if err != nil {
		t.Fatalf("transit drag: %v", err)
	}
	downClosed, err := propulsion_drag.EvaluateGearDrag(triPreClose, 1.0, sRef, mach)
	if err != nil {
		t.Fatalf("down pre-closed drag: %v", err)
	}
	if mid.TransitDoorDeltaCD0 <= downClosed.TransitDoorDeltaCD0 {
		t.Fatalf("expected pre-closing transit door drag at u=0.5 (%.5f) > u=1.0 (%.5f)",
			mid.TransitDoorDeltaCD0, downClosed.TransitDoorDeltaCD0)
	}
}

func TestInletPressureRecoveryPitotNACASDuctAndSupersonic(t *testing.T) {
	t.Parallel()
	pitot := intake.DefaultPitotIntake()
	naca := intake.DefaultNACAFlushIntake()
	side := intake.DefaultSideMountedIntake()
	sductGentle := intake.DefaultSDuctSpec()
	sductGentle.OffsetZM = 0.12

	sductSharp := intake.DefaultSDuctSpec()
	sductSharp.OffsetZM = 0.65

	for _, m := range []float64{0.0, 0.6, 0.85, 1.4, 2.0} {
		rp, err := propulsion_drag.EvaluateInletRecovery(pitot, nil, m, 0)
		if err != nil {
			t.Fatalf("pitot M=%.2f: %v", m, err)
		}
		if rp.EtaR <= 0 || rp.EtaR > 1.0 {
			t.Fatalf("pitot M=%.2f eta_r=%.4f out of (0, 1]", m, rp.EtaR)
		}

		rn, err := propulsion_drag.EvaluateInletRecovery(naca, nil, m, 0)
		if err != nil {
			t.Fatalf("naca M=%.2f: %v", m, err)
		}
		if rn.EtaR <= 0 || rn.EtaR > 1.0 {
			t.Fatalf("naca M=%.2f eta_r=%.4f out of (0, 1]", m, rn.EtaR)
		}
		if m >= 0.5 && rn.EtaR >= rp.EtaR {
			t.Fatalf("expected submerged NACA flush scoop eta_r (%.4f) < pitot cowl eta_r (%.4f) at M=%.2f",
				rn.EtaR, rp.EtaR, m)
		}
	}

	// S-duct Dean-vortex curvature loss must increase with centerline offset / bend curvature.
	rStraight, err := propulsion_drag.EvaluateInletRecovery(side, nil, 0.78, 0)
	if err != nil {
		t.Fatalf("side straight: %v", err)
	}
	rGentle, err := propulsion_drag.EvaluateInletRecovery(side, &sductGentle, 0.78, 0)
	if err != nil {
		t.Fatalf("side gentle sduct: %v", err)
	}
	rSharp, err := propulsion_drag.EvaluateInletRecovery(side, &sductSharp, 0.78, 0)
	if err != nil {
		t.Fatalf("side sharp sduct: %v", err)
	}
	if !(rSharp.EtaR < rGentle.EtaR && rGentle.EtaR < rStraight.EtaR) {
		t.Fatalf("expected S-duct curvature loss ordering sharp(%.4f) < gentle(%.4f) < no-sduct(%.4f)",
			rSharp.EtaR, rGentle.EtaR, rStraight.EtaR)
	}
	if rSharp.SDuctDeanCurvatureLoss <= rGentle.SDuctDeanCurvatureLoss || rSharp.DeanNumber <= rGentle.DeanNumber {
		t.Fatalf("expected higher Dean number and curvature loss on sharp S-duct: sharp=%+v gentle=%+v", rSharp, rGentle)
	}

	// External compression ramp pitot beats pure normal-shock pitot at M = 1.8.
	pitotRamp := intake.DefaultPitotIntake()
	pitotRamp.CompressionRampAngleDeg = 10.0
	rNormal, _ := propulsion_drag.EvaluateInletRecovery(pitot, nil, 1.8, 0)
	rRamp, _ := propulsion_drag.EvaluateInletRecovery(pitotRamp, nil, 1.8, 0)
	if rRamp.EtaR <= rNormal.EtaR {
		t.Fatalf("expected supersonic compression ramp recovery (%.4f) > normal shock pitot (%.4f) at M=1.8",
			rRamp.EtaR, rNormal.EtaR)
	}
}

func TestSpillageDragMonotonicWithMassFlowRatio(t *testing.T) {
	t.Parallel()
	pitot := intake.DefaultPitotIntake()
	const sRef = 24.0

	full, err := propulsion_drag.EvaluateSpillageDrag(pitot, 1.0, 0.75, sRef)
	if err != nil {
		t.Fatalf("MFR=1.0: %v", err)
	}
	if full.DeltaCDSpillage != 0 {
		t.Fatalf("expected zero spillage drag at MFR=1.0, got %.6f", full.DeltaCDSpillage)
	}

	prev := full.DeltaCDSpillage
	for _, mfr := range []float64{0.85, 0.70, 0.50, 0.30} {
		sp, err := propulsion_drag.EvaluateSpillageDrag(pitot, mfr, 0.75, sRef)
		if err != nil {
			t.Fatalf("MFR=%.2f: %v", mfr, err)
		}
		if sp.DeltaCDSpillage <= prev {
			t.Fatalf("expected spillage drag to strictly increase as MFR drops: MFR=%.2f gave %.6f <= %.6f",
				mfr, sp.DeltaCDSpillage, prev)
		}
		if sp.LipSuctionOffsetCD <= 0 {
			t.Fatalf("expected positive subsonic rounded-lip suction relief at MFR=%.2f", mfr)
		}
		prev = sp.DeltaCDSpillage
	}
}

func TestNozzleBoattailAndBaseDragAndRadiatorMeredithCooling(t *testing.T) {
	t.Parallel()
	nozGentle := intake.DefaultConvergentNozzle()
	nozGentle.OuterNacelleDiameterM = 0.54
	nozSteep := intake.DefaultConvergentNozzle()
	nozSteep.OuterNacelleDiameterM = 0.86

	dGentle, err := propulsion_drag.EvaluateNozzleDrag(nozGentle, 0.80, 22.0, 2.2)
	if err != nil {
		t.Fatalf("gentle nozzle: %v", err)
	}
	dSteep, err := propulsion_drag.EvaluateNozzleDrag(nozSteep, 0.80, 22.0, 2.2)
	if err != nil {
		t.Fatalf("steep nozzle: %v", err)
	}
	if dGentle.DeltaCDNozzle <= 0 || dSteep.DeltaCDNozzle <= dGentle.DeltaCDNozzle {
		t.Fatalf("expected steeper boattail nozzle drag (%.5f) > gentle boattail (%.5f) > 0",
			dSteep.DeltaCDNozzle, dGentle.DeltaCDNozzle)
	}

	// Liquid radiator Meredith effect: cold radiator has positive drag; rejecting 180 kW heat
	// at M = 0.48 yields positive Meredith thermal thrust recovery that lowers net cooling drag!
	baseCool := propulsion_drag.CoolingDragInput{
		Kind:               propulsion_drag.CoolingLiquidRadiator,
		Mach:               0.48,
		SRefM2:             21.5,
		CoreAreaM2:         0.22,
		InletAreaM2:        0.065,
		VelocityRatio:      0.22,
		CoreLossCoeffK:     4.2,
		DiffuserEfficiency: 0.92,
		NozzleEfficiency:   0.95,
		HeatRejectedW:      0,
	}
	coldRes, err := propulsion_drag.EvaluateCoolingDrag(baseCool)
	if err != nil {
		t.Fatalf("cold radiator: %v", err)
	}
	if coldRes.DeltaCDCooling <= 0 {
		t.Fatalf("expected positive cold radiator cooling drag, got %.6f", coldRes.DeltaCDCooling)
	}

	hotCool := baseCool
	hotCool.HeatRejectedW = 180_000.0
	hotRes, err := propulsion_drag.EvaluateCoolingDrag(hotCool)
	if err != nil {
		t.Fatalf("hot radiator: %v", err)
	}
	if hotRes.MeredithThrustRecoveryN <= 0 || hotRes.DeltaCDCooling >= coldRes.DeltaCDCooling {
		t.Fatalf("expected Meredith thermal thrust recovery to reduce cooling drag: hot=%.6f vs cold=%.6f (recovery=%.2f N)",
			hotRes.DeltaCDCooling, coldRes.DeltaCDCooling, hotRes.MeredithThrustRecoveryN)
	}

	// Air-cooled piston engine with open cowl flaps has positive cooling drag increasing with cowl-flap deflection.
	pistonClosed, err := propulsion_drag.EvaluateCoolingDrag(propulsion_drag.CoolingDragInput{
		Kind:             propulsion_drag.CoolingAirCooledPiston,
		Mach:             0.22,
		SRefM2:           16.0,
		CoreAreaM2:       0.18,
		CowlFlapAngleDeg: 0,
		HeatRejectedW:    65_000,
	})
	if err != nil {
		t.Fatalf("piston closed flaps: %v", err)
	}
	pistonOpen, err := propulsion_drag.EvaluateCoolingDrag(propulsion_drag.CoolingDragInput{
		Kind:             propulsion_drag.CoolingAirCooledPiston,
		Mach:             0.22,
		SRefM2:           16.0,
		CoreAreaM2:       0.18,
		CowlFlapAngleDeg: 25,
		HeatRejectedW:    65_000,
	})
	if err != nil {
		t.Fatalf("piston open flaps: %v", err)
	}
	if pistonClosed.DeltaCDCooling <= 0 || pistonOpen.DeltaCDCooling <= pistonClosed.DeltaCDCooling {
		t.Fatalf("expected positive piston cooling drag increasing with open cowl flaps: closed=%.5f open=%.5f",
			pistonClosed.DeltaCDCooling, pistonOpen.DeltaCDCooling)
	}

	// Combined installation summary test.
	tri := gear.DefaultTricycleConfig()
	pit := intake.DefaultPitotIntake()
	sd := intake.DefaultSDuctSpec()
	sum, err := propulsion_drag.EvaluateInstallationDrag(propulsion_drag.InstallationDragInput{
		Mach:           0.48,
		SRefM2:         21.5,
		Gear:           &tri,
		GearDeployFrac: 1.0,
		Intake:         &pit,
		SDuct:          &sd,
		MassFlowRatio:  0.82,
		Nozzle:         &nozGentle,
		Cooling:        &hotCool,
	})
	if err != nil {
		t.Fatalf("EvaluateInstallationDrag: %v", err)
	}
	if sum.TotalDeltaCD0 <= 0 || sum.InletRecovery == nil || sum.InletRecovery.EtaR <= 0.8 {
		t.Fatalf("unexpected installation summary: %+v", sum)
	}
}

func TestPropulsionDragFiniteGuards(t *testing.T) {
	t.Parallel()
	tri := gear.DefaultTricycleConfig()
	if _, err := propulsion_drag.EvaluateGearDrag(tri, 0.5, math.NaN(), 0.3); !errors.Is(err, propulsion_drag.ErrInvalidAeroInput) {
		t.Fatalf("expected ErrInvalidAeroInput on NaN SRef, got %v", err)
	}
	pit := intake.DefaultPitotIntake()
	if _, err := propulsion_drag.EvaluateSpillageDrag(pit, -0.1, 0.5, 20.0); !errors.Is(err, propulsion_drag.ErrInvalidAeroInput) {
		t.Fatalf("expected ErrInvalidAeroInput on negative MFR, got %v", err)
	}
	if _, err := propulsion_drag.EvaluateCoolingDrag(propulsion_drag.CoolingDragInput{
		Kind:       propulsion_drag.CoolingLiquidRadiator,
		Mach:       math.Inf(1),
		SRefM2:     15.0,
		CoreAreaM2: 0.2,
	}); !errors.Is(err, propulsion_drag.ErrInvalidAeroInput) {
		t.Fatalf("expected ErrInvalidAeroInput on Inf Mach, got %v", err)
	}
}
