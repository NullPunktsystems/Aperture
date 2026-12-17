package panels

import (
	"fmt"
	"math"
	"strings"

	geomkin "github.com/NullPunktsystems/Aperture/pkg/geom/kinematics"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/prop/ducted"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func selectPrimaryWing(wings []model.WingSpec) *model.WingSpec {
	for i := range wings {
		if strings.EqualFold(wings[i].Role, "main_wing") && len(wings[i].Sections) >= 2 {
			return &wings[i]
		}
	}
	for i := range wings {
		if len(wings[i].Sections) >= 2 {
			return &wings[i]
		}
	}
	return nil
}

func liveModelMassAndCG(m *model.AircraftModel) (float64, math3d.Vec3) {
	if m == nil {
		return 0, math3d.Vec3{}
	}
	var totalMass float64
	var weightedCG math3d.Vec3
	for _, mi := range m.MassItems {
		if mi.MassKg <= 0 {
			continue
		}
		totalMass += mi.MassKg
		weightedCG = weightedCG.Add(mi.CGCAD.Scale(mi.MassKg))
	}
	if totalMass > 0 {
		return totalMass, weightedCG.Scale(1.0 / totalMass)
	}
	return 0, m.Ref.MRCCAD
}

func buildMechanismAssemblyFromModel(m *model.AircraftModel, wing *model.WingSpec) geomkin.MechanismAssembly {
	wingCopy := *wing
	root := wing.Sections[0]
	tip := wing.Sections[len(wing.Sections)-1]

	restSweepDeg := math.Abs(root.SweepRad) * 180.0 / math.Pi
	if restSweepDeg < 1e-3 {
		restSweepDeg = math.Abs(tip.SweepRad) * 180.0 / math.Pi
	}
	restSweepDeg = math.Max(0.0, math.Min(60.0, restSweepDeg))
	sweepMaxDeg := math.Min(75.0, restSweepDeg+35.0)
	if sweepMaxDeg <= restSweepDeg+1.0 {
		sweepMaxDeg = restSweepDeg + 15.0
	}

	semiSpan := math.Abs(tip.SpanY - root.SpanY)
	if semiSpan < 0.1 {
		semiSpan = math.Max(0.5, 0.5*m.Ref.BRef)
	}
	pivotY := root.SpanY + 0.15*semiSpan
	pivotCAD := math3d.Vec3{
		X: wing.OriginCAD.X + 0.25*math.Max(root.Chord, 0.2),
		Y: pivotY,
		Z: wing.OriginCAD.Z,
	}

	var foldProps []geomkin.FoldingPropConfig
	for _, ps := range m.Propulsion {
		if ps.PropDiamM <= 0 {
			continue
		}
		radius := 0.5 * ps.PropDiamM
		hubR := 0.12 * radius
		bladeLen := math.Max(0.05, radius-hubR)
		blades := max(ps.PropBlades, 2)
		propMass := math.Max(1.0, ps.PropMassKg)
		foldProps = append(foldProps, geomkin.FoldingPropConfig{
			ID:             ps.ID,
			NumBlades:      blades,
			HubOriginCAD:   ps.ThrustPointCAD,
			FoldDirCAD:     math3d.Vec3{X: 1, Y: 0, Z: 0},
			HubRadiusM:     hubR,
			BladeLengthM:   bladeLen,
			BladeWidthM:    math.Max(0.02, 0.12*radius),
			HubMassKg:      0.25 * propMass,
			PerBladeMassKg: (0.75 * propMass) / float64(blades),
		})
	}

	bodies := buildRigidBodiesFromModel(m, wing, semiSpan)

	return geomkin.MechanismAssembly{
		Sweep: geomkin.VariableSweepConfig{
			Enabled:       true,
			Symmetric:     wing.Symmetric,
			SweepMinDeg:   restSweepDeg,
			SweepMaxDeg:   sweepMaxDeg,
			RestSweepDeg:  restSweepDeg,
			PivotRightCAD: pivotCAD,
		},
		WingFold: geomkin.WingFoldConfig{
			Enabled:         true,
			Symmetric:       wing.Symmetric,
			FoldSpanEta:     0.55,
			MaxFoldAngleDeg: 90.0,
		},
		FoldingProps: foldProps,
		MassBodies:   bodies,
		WingSpec:     &wingCopy,
	}
}

func buildRigidBodiesFromModel(m *model.AircraftModel, wing *model.WingSpec, semiSpan float64) []geomkin.RigidMassBody {
	envPts := aircraftEnvelopePoints(m, wing, semiSpan)
	var bodies []geomkin.RigidMassBody
	for i, mi := range m.MassItems {
		if mi.MassKg <= 0 {
			continue
		}
		binding := geomkin.BindFixedAirframe
		nameLower := strings.ToLower(mi.ID + " " + mi.Name)
		if strings.Contains(nameLower, "wing") {
			if mi.CGCAD.Y >= 0 {
				if math.Abs(mi.CGCAD.Y) > 0.55*semiSpan {
					binding = geomkin.BindWingOutboardRight
				} else {
					binding = geomkin.BindWingInboardRight
				}
			} else {
				if math.Abs(mi.CGCAD.Y) > 0.55*semiSpan {
					binding = geomkin.BindWingOutboardLeft
				} else {
					binding = geomkin.BindWingInboardLeft
				}
			}
		}
		inertia := mi.InertiaKgM2
		if inertia.At(0, 0) <= 0 && inertia.At(1, 1) <= 0 && inertia.At(2, 2) <= 0 {
			spanScale := math.Max(0.5, semiSpan*0.4)
			chordScale := math.Max(0.5, wing.Sections[0].Chord)
			inertia = geomkin.BoxLocalInertia(mi.MassKg, chordScale, spanScale, math.Max(0.2, 0.15*chordScale))
		}
		var pts []math3d.Vec3
		if i == 0 {
			pts = envPts
		}
		bodies = append(bodies, geomkin.RigidMassBody{
			ID:             mi.ID,
			Binding:        binding,
			MassKg:         mi.MassKg,
			LocalCG:        mi.CGCAD,
			LocalInertia:   inertia,
			EnvelopePoints: pts,
		})
	}
	if len(bodies) == 0 {
		sRef := m.Ref.SRef
		if sRef <= 0 {
			sRef = math.Max(0.5, 2.0*semiSpan*wing.Sections[0].Chord)
		}
		estMass := math.Max(10.0, sRef*25.0)
		rootChord := math.Max(0.3, wing.Sections[0].Chord)
		bodies = append(bodies, geomkin.RigidMassBody{
			ID:             wing.ID + "_airframe",
			Binding:        geomkin.BindFixedAirframe,
			MassKg:         estMass,
			LocalCG:        m.Ref.MRCCAD,
			LocalInertia:   geomkin.BoxLocalInertia(estMass, math.Max(1.0, rootChord*2.5), math.Max(0.5, semiSpan), math.Max(0.3, rootChord*0.5)),
			EnvelopePoints: envPts,
		})
	}
	return bodies
}

func aircraftEnvelopePoints(m *model.AircraftModel, wing *model.WingSpec, semiSpan float64) []math3d.Vec3 {
	minX := wing.OriginCAD.X
	maxX := wing.OriginCAD.X + math.Max(0.5, wing.Sections[0].Chord)
	minY := -0.5
	maxY := 0.5
	minZ := wing.OriginCAD.Z - 0.3
	maxZ := wing.OriginCAD.Z + 0.3
	for _, f := range m.Geometry.Fuselages {
		for _, sec := range f.Sections {
			x := f.OriginCAD.X + sec.StationX
			if x < minX {
				minX = x
			}
			if x > maxX {
				maxX = x
			}
			hw := 0.5 * sec.Width
			hh := 0.5 * sec.Height
			if sec.OffsetY-hw < minY {
				minY = sec.OffsetY - hw
			}
			if sec.OffsetY+hw > maxY {
				maxY = sec.OffsetY + hw
			}
			cz := f.OriginCAD.Z + sec.CenterZ
			if cz-hh < minZ {
				minZ = cz - hh
			}
			if cz+hh > maxZ {
				maxZ = cz + hh
			}
		}
	}
	if maxX <= minX {
		maxX = minX + math.Max(1.0, semiSpan)
	}
	return geomkin.BoxCornerPoints(math3d.BBox3{
		Min: math3d.Vec3{X: minX, Y: minY, Z: minZ},
		Max: math3d.Vec3{X: maxX, Y: maxY, Z: maxZ},
	})
}

func buildVectoringPropulsorsFromModel(specs []model.PropulsionSpec) []geomkin.VectoringPropulsor {
	var out []geomkin.VectoringPropulsor
	for _, ps := range specs {
		count := max(ps.Count, 1)
		baseID := ps.ID
		if baseID == "" {
			baseID = ps.Name
		}
		if baseID == "" {
			baseID = "propulsor"
		}
		nozzleLen := 0.35
		if ps.PropDiamM > 0 {
			nozzleLen = math.Max(0.15, 0.35*ps.PropDiamM)
		}
		for i := 0; i < count; i++ {
			id := baseID
			pivot := ps.ThrustPointCAD
			if count > 1 {
				id = fmt.Sprintf("%s_%d", baseID, i+1)
				if math.Abs(pivot.Y) < 1e-4 {
					sign := 1.0
					if i%2 == 1 {
						sign = -1.0
					}
					offset := math.Max(0.4, 0.6*ps.PropDiamM)
					pivot.Y = sign * offset * float64(1+i/2)
				} else if i%2 == 1 {
					pivot.Y = -pivot.Y
				}
			}
			out = append(out, geomkin.VectoringPropulsor{
				ID:                id,
				PivotCAD:          pivot,
				NozzleOffsetCAD:   math3d.Vec3{X: nozzleLen, Y: 0, Z: 0},
				MinTiltDeg:        -15.0,
				MaxTiltDeg:        105.0,
				MaxGimbalPitchDeg: 20.0,
				MaxGimbalYawDeg:   20.0,
			})
		}
	}
	return out
}

func derivePropulsionMaxThrustN(ps model.PropulsionSpec) float64 {
	count := float64(max(ps.Count, 1))
	if ps.MaxThrustN > 0 {
		return ps.MaxThrustN * count
	}
	if ps.PowerW > 0 {
		return (ps.PowerW / 12.0) * count
	}
	return 1000.0 * count
}

func buildDuctedAndCoaxialFromPropulsion(
	ps model.PropulsionSpec,
	lipRatio, diffuserRatio, tipGapRatio float64,
) (ducted.ShroudGeometry, float64, float64, ducted.RotorDiskSpec) {
	diamM := ps.PropDiamM
	if diamM <= 0 {
		unitThrust := ps.MaxThrustN
		if unitThrust <= 0 && ps.PowerW > 0 {
			unitThrust = ps.PowerW / 12.0
		}
		if unitThrust <= 0 {
			unitThrust = 500.0
		}
		diamM = math.Sqrt(unitThrust / (math.Pi * 2500.0))
		diamM = math.Max(0.18, math.Min(2.80, diamM))
	}
	blades := ps.PropBlades
	if blades < 2 {
		if ps.PropDiamM > 0 {
			blades = 3
		} else {
			blades = 7
		}
	}
	shaftW := ps.PowerW
	if shaftW <= 0 {
		unitThrust := ps.MaxThrustN
		if unitThrust <= 0 {
			unitThrust = 500.0
		}
		shaftW = math.Max(1000.0, unitThrust*35.0)
	}
	rpm := (180.0 / (math.Pi * diamM)) * 60.0
	rpm = math.Max(900.0, math.Min(28000.0, rpm))

	shroud := ducted.ShroudGeometry{
		RotorDiameterM:      diamM,
		HubDiameterRatio:    0.24,
		InletLipRadiusRatio: lipRatio,
		DiffuserAreaRatio:   diffuserRatio,
		ChordToDiameter:     0.55,
		TipClearanceRatio:   tipGapRatio,
		ShroudCd0:           0.0085,
		NumBlades:           blades,
		Solidity:            0.22,
		BladeCd0:            0.014,
		MotorEfficiency:     0.90,
	}

	coaxRPM := (140.0 / (math.Pi * diamM)) * 60.0
	coaxRPM = math.Max(700.0, math.Min(18000.0, coaxRPM))
	coaxBlades := max(2, min(blades, 6))
	coaxDisk := ducted.RotorDiskSpec{
		DiameterM:        diamM,
		HubDiameterRatio: 0.15,
		NumBlades:        coaxBlades,
		Solidity:         0.10,
		PitchDeg:         14.0,
		Cd0Blade:         0.012,
		RPM:              coaxRPM,
	}
	return shroud, shaftW, rpm, coaxDisk
}
