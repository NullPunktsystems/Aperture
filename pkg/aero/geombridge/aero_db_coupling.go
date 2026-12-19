package geombridge

import (
	"context"
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/aero/highlift"
	"github.com/NullPunktsystems/Aperture/pkg/aero/propulsion_drag"
	"github.com/NullPunktsystems/Aperture/pkg/aero/slipstream"
	"github.com/NullPunktsystems/Aperture/pkg/aero/strip"
	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	"github.com/NullPunktsystems/Aperture/pkg/geom/gear"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// wave56AeroCoupling bundles Wave 5/6 aerodynamic increments coupled into BuildAircraftAeroDB.
type wave56AeroCoupling struct {
	// High-lift flap derivatives per radian of deflection.
	flapCLPerRad float64
	flapCDPerRad float64
	flapCmPerRad float64
	// Spoiler / speedbrake derivatives per radian of deflection.
	spoilerCLPerRad float64
	spoilerCDPerRad float64
	spoilerCmPerRad float64
	// Landing gear CD0 at full deployment (per unit gear fraction [0, 1]).
	gearCD0 float64
	// Propulsion cooling/installation CD0 increment.
	propInstallCD0 float64
	// Slipstream propwash baseline increments (CL, CD, Cm) at cruise thrust.
	slipDeltaCL float64
	slipDeltaCD float64
	slipDeltaCm float64
	// Strip-calibrated viscous section polar for smooth nonlinear post-stall rollover.
	stripPolar *strip.SectionPolar
	aStallRad  float64
}

func computeWave56AeroCoupling(
	ctx context.Context,
	m *model.AircraftModel,
	aeroVLM *aero.VLMMesh,
	mach, clAlpha, ar, cd0Clean, mainTC float64,
	st atmo.AtmoState,
) wave56AeroCoupling {
	var out wave56AeroCoupling
	sRef := math.Max(0.05, m.Ref.SRef)

	// 1. High-lift flaps & spoilers via pkg/aero/highlift.
	wCfg := highlift.WingConfigFromModel(m)
	const refFlapDeg = 30.0
	const refFlapRad = refFlapDeg * math.Pi / 180.0
	flapSpec := highlift.DeviceSpec{
		ID:            "db_flap",
		Kind:          highlift.SingleSlotted,
		EtaIn:         0.12,
		EtaOut:        0.62,
		ChordRatio:    0.25,
		DeflectionDeg: refFlapDeg,
	}
	if fRes, err := highlift.EvaluateDevice(wCfg, flapSpec); err == nil {
		out.flapCLPerRad = fRes.DeltaCL0 / refFlapRad
		out.flapCDPerRad = fRes.DeltaCD0 / refFlapRad
		out.flapCmPerRad = fRes.DeltaCm0 / refFlapRad
	}

	const refSpoilerDeg = 45.0
	const refSpoilerRad = refSpoilerDeg * math.Pi / 180.0
	spSpec := highlift.SpoilerSpec{
		ID:            "db_spoiler",
		Kind:          highlift.FlightSpoiler,
		EtaIn:         0.20,
		EtaOut:        0.55,
		ChordRatio:    0.15,
		HingeXFrac:    0.65,
		DeflectionDeg: refSpoilerDeg,
	}
	if sRes, err := highlift.EvaluateSpoiler(wCfg, spSpec); err == nil {
		out.spoilerCLPerRad = sRes.DeltaCL / refSpoilerRad
		out.spoilerCDPerRad = sRes.DeltaCD0 / refSpoilerRad
		out.spoilerCmPerRad = sRes.DeltaCm0 / refSpoilerRad
	}

	// 2. Propulsion & landing-gear drag via pkg/aero/propulsion_drag.
	gCfg := gear.DefaultTricycleConfig()
	if gRes, err := propulsion_drag.EvaluateGearDrag(gCfg, 1.0, sRef, mach); err == nil && gRes != nil {
		out.gearCD0 = math.Min(0.12, math.Max(0, gRes.TotalDeltaCD0))
	}
	out.propInstallCD0 = estimatePropulsionInstallCD0(m, mach, sRef, st)

	// 3. Nonlinear viscous strip polar for smooth post-stall rollover via pkg/aero/strip.
	clMaxEst := math.Max(1.05, math.Min(1.65, 1.05+2.8*math.Min(mainTC, 0.16)))
	pol := strip.NewParametricPolar(strip.ParametricPolarSpec{
		AirfoilID: "main_wing_db",
		ClAlpha:   math.Max(2.5, clAlpha),
		ClMax:     clMaxEst,
		ClMin:     -0.85 * clMaxEst,
		CdMin:     math.Max(0.005, cd0Clean),
		Mach:      math.Min(0.82, mach),
	})
	out.stripPolar = pol
	out.aStallRad = pol.AlphaStallPosRad()

	// 4. Propeller slipstream dynamic-pressure & downwash coupling via pkg/aero/slipstream.
	if mach < 0.60 && aeroVLM != nil && len(aeroVLM.Panels) > 0 {
		rotors := buildSlipstreamRotorsFromModel(m)
		if len(rotors) > 0 {
			vInf := math.Max(12.0, mach*st.SpeedOfSound)
			if slRes, err := slipstream.Solve(ctx, aeroVLM, slipstream.Config{
				VInfMS:  vInf,
				RhoKgM3: st.Rho,
				Mach:    mach,
				Alpha:   2.0 * math.Pi / 180.0,
				Rotors:  rotors,
			}); err == nil && slRes != nil {
				out.slipDeltaCL = clampBridge(slRes.DeltaCL, -0.35, 0.45)
				out.slipDeltaCD = clampBridge(slRes.DeltaCDi+slRes.DeltaCD0Scrub, -0.05, 0.08)
				out.slipDeltaCm = clampBridge(slRes.Cm-slRes.UnblownCm, -0.15, 0.15)
			}
		}
	}

	return out
}

func estimatePropulsionInstallCD0(m *model.AircraftModel, mach, sRef float64, st atmo.AtmoState) float64 {
	if m == nil || len(m.Propulsion) == 0 || mach <= 0.02 || sRef <= 1e-3 {
		return 0
	}
	var totalCD0 float64
	for _, p := range m.Propulsion {
		kind := strings.ToLower(strings.TrimSpace(p.Type))
		if strings.Contains(kind, "piston") || strings.Contains(kind, "prop") || strings.Contains(kind, "electric") {
			coreArea := math.Max(0.015, 0.008*sRef)
			cRes, err := propulsion_drag.EvaluateCoolingDrag(propulsion_drag.CoolingDragInput{
				Kind:              propulsion_drag.CoolingLiquidRadiator,
				Mach:              math.Min(0.65, mach),
				SRefM2:            sRef,
				AmbientPressurePa: st.P,
				AmbientTempK:      st.T,
				CoreAreaM2:        coreArea,
				CoreLossCoeffK:    4.5,
			})
			if err == nil && cRes != nil && !math.IsNaN(cRes.DeltaCDCooling) && cRes.DeltaCDCooling > 0 {
				totalCD0 += math.Min(0.006, cRes.DeltaCDCooling)
			}
		}
	}
	return math.Min(0.012, totalCD0)
}

func buildSlipstreamRotorsFromModel(m *model.AircraftModel) []slipstream.RotorSpec {
	if m == nil || len(m.Propulsion) == 0 {
		return nil
	}
	var rotors []slipstream.RotorSpec
	for i, p := range m.Propulsion {
		kind := strings.ToLower(strings.TrimSpace(p.Type))
		if !strings.Contains(kind, "prop") && !strings.Contains(kind, "piston") && !strings.Contains(kind, "electric") {
			continue
		}
		radius := 0.5 * p.PropDiamM
		if radius <= 0.05 {
			radius = math.Max(0.15, 0.08*m.Ref.BRef)
		}
		thrust := p.MaxThrustN
		if thrust <= 0 && p.PowerW > 0 {
			thrust = math.Max(25.0, p.PowerW/45.0)
		}
		if thrust <= 0 {
			thrust = math.Max(25.0, 120.0*m.Ref.SRef)
		}
		// Evaluate at nominal 45% cruise thrust setting.
		rotors = append(rotors, slipstream.RotorSpec{
			ID:            p.ID,
			DiskCenterCAD: p.ThrustPointCAD,
			AxisAftCAD:    math3d.Vec3{X: 1, Y: 0, Z: 0},
			RadiusM:       radius,
			ThrustN:       0.45 * thrust,
			RPM:           2400,
			RotationSense: 1 - 2*(i%2),
		})
	}
	return rotors
}

func clampBridge(v, lo, hi float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		if lo > 0 {
			return lo
		}
		if hi < 0 {
			return hi
		}
		return 0
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
