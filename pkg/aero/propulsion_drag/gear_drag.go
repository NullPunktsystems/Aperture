// Package propulsion_drag implements aerodynamic installation and undercarriage
// drag accounting: Hoerner/Raymer landing-gear deployed, transit-door, wheel-pant,
// and cavity DeltaCD0; subsonic/supersonic inlet total-pressure recovery with
// S-duct Dean-vortex curvature losses; compressible pre-entry spillage and cowl-lip
// suction drag; aft nozzle boattail/base drag; and Meredith-effect liquid-radiator
// and air-cooled piston cooling drag.
package propulsion_drag

import (
	"errors"
	"fmt"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/geom/gear"
)

// ErrInvalidAeroInput is returned when solver parameters are non-finite or out of physical bounds.
var ErrInvalidAeroInput = errors.New("propulsion_drag: invalid aerodynamic input")

// AssemblyGearDrag breaks down drag area (D/q) and DeltaCD0 for one landing-gear assembly.
type AssemblyGearDrag struct {
	AssemblyID      string  `json:"assembly_id"`
	ExposureFrac    float64 `json:"exposure_frac"`
	StrutCD0        float64 `json:"strut_cd0"`
	WheelTireCD0    float64 `json:"wheel_tire_cd0"`
	CavityCD0       float64 `json:"cavity_cd0"`
	TransitDoorCD0  float64 `json:"transit_door_cd0"`
	AssemblyTotalCD float64 `json:"assembly_total_cd0"`
}

// GearDragBreakdown holds deployed/transit/retracted landing-gear parasitic drag increments
// referenced to wing reference area SRefM2.
type GearDragBreakdown struct {
	DeployFrac                float64            `json:"deploy_frac"`
	SRefM2                    float64            `json:"s_ref_m2"`
	Mach                      float64            `json:"mach"`
	StrutDeltaCD0             float64            `json:"strut_delta_cd0"`
	WheelTireDeltaCD0         float64            `json:"wheel_tire_delta_cd0"`
	WheelWellCavityDeltaCD0   float64            `json:"wheel_well_cavity_delta_cd0"`
	TransitDoorDeltaCD0       float64            `json:"transit_door_delta_cd0"`
	TotalDeltaCD0             float64            `json:"total_delta_cd0"`
	EquivalentFlatPlateAreaM2 float64            `json:"equivalent_flat_plate_area_m2"`
	Assemblies                []AssemblyGearDrag `json:"assemblies"`
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func clamp(v, lo, hi float64) float64 {
	if math.IsNaN(v) || v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// EvaluateGearDrag computes Hoerner/Raymer landing-gear parasitic drag DeltaCD0(deployFrac)
// including struts (round vs streamlined), tires/wheels, multi-wheel bogie wake shielding,
// streamlined wheel-pant fairings, open wheel-well cavities, and transit bay doors.
func EvaluateGearDrag(gearCfg gear.GearSystemConfig, deployFrac, sRefM2, mach float64) (*GearDragBreakdown, error) {
	if err := gearCfg.Validate(); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidAeroInput, err)
	}
	if !isFinite(deployFrac) || deployFrac < 0 || deployFrac > 1 {
		return nil, fmt.Errorf("%w: deployFrac (%.4f) must be in [0, 1]", ErrInvalidAeroInput, deployFrac)
	}
	if !isFinite(sRefM2) || sRefM2 <= 0 {
		return nil, fmt.Errorf("%w: sRefM2 (%.4f) must be > 0", ErrInvalidAeroInput, sRefM2)
	}
	if !isFinite(mach) || mach < 0 || mach > 6.0 {
		return nil, fmt.Errorf("%w: mach (%.4f) must be in [0, 6]", ErrInvalidAeroInput, mach)
	}

	// Subsonic/transonic bluff-body compressibility factor (Hoerner Ch. 15).
	mEff := math.Min(mach, 0.95)
	compFactor := 1.0 + 0.20*mEff*mEff

	out := &GearDragBreakdown{
		DeployFrac: deployFrac,
		SRefM2:     sRefM2,
		Mach:       mach,
		Assemblies: make([]AssemblyGearDrag, len(gearCfg.Assemblies)),
	}

	for i, a := range gearCfg.Assemblies {
		retractable := a.Retraction.Direction != "" && a.Retraction.Direction != gear.RetractFixed
		exposure := 1.0
		if retractable {
			if deployFrac <= 0 {
				exposure = 0
			} else {
				// Projected freestream exposure grows as sin(pi/2 * u) during swing out of bay.
				exposure = math.Sin(0.5 * math.Pi * deployFrac)
			}
		}

		rakeRad := a.RakeDeg * math.Pi / 180.0
		cosRake := math.Cos(rakeRad)

		var dOverQStrut, dOverQWheel, dOverQCavity, dOverQDoor float64

		if a.Skid != nil {
			sk := a.Skid
			rCross := sk.CrossTubeRadiusM
			if rCross <= 0 {
				rCross = 0.5 * a.StrutDiameterM
			}
			cdCross := 1.15
			if a.StreamlinedStrut {
				cdCross = 0.12
			}
			// Two cross-tubes + longitudinal runner skin friction & ski-tip bluff area.
			aCross := 2.0 * (2.0 * rCross) * a.UncompressedLengthM
			runnerWet := 2.0 * math.Pi * sk.RunnerRadiusM * (sk.RunnerLengthM + sk.TipTurnUpLengthM)
			tipArea := math.Pi * sk.RunnerRadiusM * sk.RunnerRadiusM
			dOverQStrut = exposure * compFactor * (cdCross*aCross + 0.0045*runnerWet + 0.35*tipArea)
		} else {
			// 1. Strut drag (crossflow independence cos^3(rake) for circular cylinder vs streamlined fairing).
			aStrut := a.StrutDiameterM * a.UncompressedLengthM * math.Max(0.25, cosRake)
			cdStrut := 1.15*cosRake*cosRake + 0.04
			if a.StreamlinedStrut {
				cdStrut = 0.11
			}
			hasPant := a.Wheel.WheelPant != nil && a.Wheel.WheelPant.Enabled
			kInterf := 1.10
			if hasPant {
				kInterf = 1.03
			}
			dOverQStrut = exposure * compFactor * kInterf * cdStrut * aStrut

			// 2. Wheel, tire, bogie, and wheel-pant fairing drag (Hoerner Ch. 13-1..13-3).
			nPerAxle := max(1, a.Wheel.Bogie.WheelsPerAxle)
			nAxles := max(1, a.Wheel.Bogie.TandemAxles)
			aOneWheel := a.Wheel.TireDiameterM * a.Wheel.TireWidthM

			// Hoerner regular tire+hub CD_frontal = 0.25; streamlined wheel pant = 0.10.
			cdWheel := 0.25
			if hasPant {
				cdWheel = 0.10
			}
			sideFactor := 1.0
			if nPerAxle > 1 {
				sideFactor = 1.04 // Dual/quad wheel gap interference
			}
			// Lead axle sees full q; trailing tandem axles sit in wake (0.62 shielding per trailing row).
			effectiveAxles := 1.0 + 0.62*float64(nAxles-1)
			totalWheelDragArea := cdWheel * aOneWheel * float64(nPerAxle) * sideFactor * effectiveAxles
			dOverQWheel = exposure * compFactor * kInterf * totalWheelDragArea
		}

		// 3. Open wheel-well cavity & transit bay doors (retractable legs only).
		if retractable && deployFrac > 0 {
			bayArea := a.Retraction.DoorAreaM2
			if bayArea <= 0 && a.Bay != nil && !a.Bay.Bounds.IsEmpty() {
				sz := a.Bay.Bounds.Size()
				bayArea = 0.75 * sz.X * sz.Y
			}
			if bayArea <= 0 {
				nW := max(1, a.Wheel.Bogie.WheelsPerAxle) * max(1, a.Wheel.Bogie.TandemAxles)
				bayArea = 1.25 * (a.UncompressedLengthM*a.StrutDiameterM + float64(nW)*a.Wheel.TireDiameterM*a.Wheel.TireWidthM)
			}

			transitPulse := 4.0 * deployFrac * (1.0 - deployFrac)
			isMain := a.Role == gear.RoleLeftMain || a.Role == gear.RoleRightMain ||
				a.Role == gear.RoleRearLeft || a.Role == gear.RoleRearRight
			if gearCfg.MainDoorsCloseWhenDown && isMain {
				// Pre-closing main bay doors: fully open at mid-transit (u=0.5), re-closed down to strut slot (18%) at u=1.
				openFrac := clamp(transitPulse+0.18*deployFrac, 0, 1)
				dOverQCavity = 0.024 * bayArea * openFrac
				dOverQDoor = 0.032 * bayArea * transitPulse
			} else {
				dOverQCavity = 0.024 * bayArea * deployFrac
				dOverQDoor = bayArea * (0.016*deployFrac + 0.022*transitPulse)
			}
		}

		sCD := dOverQStrut / sRefM2
		wCD := dOverQWheel / sRefM2
		cCD := dOverQCavity / sRefM2
		dCD := dOverQDoor / sRefM2
		totAsm := sCD + wCD + cCD + dCD

		out.Assemblies[i] = AssemblyGearDrag{
			AssemblyID:      a.ID,
			ExposureFrac:    exposure,
			StrutCD0:        sCD,
			WheelTireCD0:    wCD,
			CavityCD0:       cCD,
			TransitDoorCD0:  dCD,
			AssemblyTotalCD: totAsm,
		}
		out.StrutDeltaCD0 += sCD
		out.WheelTireDeltaCD0 += wCD
		out.WheelWellCavityDeltaCD0 += cCD
		out.TransitDoorDeltaCD0 += dCD
		out.TotalDeltaCD0 += totAsm
	}

	out.EquivalentFlatPlateAreaM2 = out.TotalDeltaCD0 * sRefM2
	return out, nil
}
