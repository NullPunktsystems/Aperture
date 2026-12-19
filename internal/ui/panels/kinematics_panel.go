package panels

import (
	"github.com/NullPunktsystems/santokki/layout"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	geomkin "github.com/NullPunktsystems/Aperture/pkg/geom/kinematics"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/prop/ducted"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/engpanels"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

// KinematicsPanel adapts Gongjang-core/pkg/ui/engpanels.KinematicsPanel to
// Aperture's live AircraftModel, variable-sweep/wing-fold mechanisms, TVC, and EDF/coaxial solvers.
type KinematicsPanel struct {
	*engpanels.KinematicsPanel
	ctrl *app.Controller

	// Exposed slider fields synced with embedded engpanels.KinematicsPanel for tests.
	TiltDeg        float64
	GimbalPitchDeg float64
	GimbalYawDeg   float64
	AirspeedMS     float64
	dirty          bool

	hasWing        bool
	hasPropulsion  bool
	boundWingID    string
	boundPropID    string
	assembly       geomkin.MechanismAssembly
	propulsors     []geomkin.VectoringPropulsor
	liveShroud     ducted.ShroudGeometry
	liveShaftW     float64
	liveRPM        float64
	liveCoaxDisk   ducted.RotorDiskSpec
	liveBaseMassKg float64
	liveBaseCGCAD  math3d.Vec3

	cachedMech      geomkin.MechanismState
	cachedWrench    geomkin.PropulsorWrench
	cachedTrim      geomkin.TrimEquilibriumResult
	cachedEDF       ducted.DuctedFanResult
	cachedCrossover float64
	cachedCoax      ducted.CoaxialResult
	cachedCoaxPitch float64
}

// NewKinematicsPanel constructs a KinematicsPanel bound to live ctrl.Model().
func NewKinematicsPanel(ctrl *app.Controller) *KinematicsPanel {
	p := &KinematicsPanel{ctrl: ctrl}
	p.KinematicsPanel = engpanels.NewKinematicsPanel(engpanels.KinematicsHooks{
		Labels: engpanels.KinematicsLabels{
			MechanismSection: "Variable-Sweep, Wing-Fold & Prop Stowage",
			MechanismEmpty:   "No wing geometry in active AircraftModel. Add a main wing to inspect variable-sweep, wing-fold, and stowage kinematics.",
			BoundMechLabel:   "Bound Wing",
			PrimarySlider:    "Wing Sweep",
			SecondarySlider:  "Wing Fold",
			TertiarySlider:   "Propeller Stowage",
			VectoringSection: "Tilt-Rotor & 2-Axis Thrust Vectoring",
			VectoringEmpty:   "No propulsion units in active AircraftModel. Add an engine or propulsor to inspect tilt-rotor and 2-axis TVC wrench.",
			BoundActLabel:    "Bound Propulsor",
			RotorSection:     "Ducted Fan (EDF) & Coaxial Rotor Inspector",
			RotorEmpty:       "No propulsion units in active AircraftModel. Add a propulsor to inspect shrouded EDF and coaxial rotor metrics.",
		},
		SyncModel:     p.syncFromAircraftModel,
		EvalMechanism: p.evalMechanism,
		EvalVectoring: p.evalVectoring,
		EvalRotor:     p.evalRotor,
	})
	return p
}

func (p *KinematicsPanel) syncFromAircraftModel() (string, engpanels.KinematicsBinding, bool) {
	var m *model.AircraftModel
	if p.ctrl != nil && p.ctrl.Store != nil {
		m = p.ctrl.Store.Snapshot()
	}
	if m == nil {
		p.hasWing = false
		p.hasPropulsion = false
		p.boundWingID = ""
		p.boundPropID = ""
		p.assembly = geomkin.MechanismAssembly{}
		p.propulsors = nil
		p.cachedMech = geomkin.MechanismState{}
		p.cachedWrench = geomkin.PropulsorWrench{}
		p.cachedTrim = geomkin.TrimEquilibriumResult{}
		p.cachedEDF = ducted.DuctedFanResult{}
		p.cachedCoax = ducted.CoaxialResult{}
		return "", engpanels.KinematicsBinding{}, false
	}

	p.hasWing = false
	p.boundWingID = ""
	p.assembly = geomkin.MechanismAssembly{}
	p.liveBaseMassKg, p.liveBaseCGCAD = liveModelMassAndCG(m)
	if wing := selectPrimaryWing(m.Geometry.Wings); wing != nil {
		p.hasWing = true
		p.boundWingID = wing.ID
		p.assembly = buildMechanismAssemblyFromModel(m, wing)
	}

	p.hasPropulsion = false
	p.boundPropID = ""
	p.propulsors = nil
	maxThrustN := 0.0
	if len(m.Propulsion) > 0 {
		p.hasPropulsion = true
		primary := m.Propulsion[0]
		p.boundPropID = primary.ID
		p.propulsors = buildVectoringPropulsorsFromModel(m.Propulsion)
		maxThrustN = derivePropulsionMaxThrustN(primary)
		p.liveShroud, p.liveShaftW, p.liveRPM, p.liveCoaxDisk = buildDuctedAndCoaxialFromPropulsion(
			primary, 0.08, 1.10, 0.004,
		)
	}

	return string(m.Revision), engpanels.KinematicsBinding{
		HasMechanism:  p.hasWing,
		MechanismID:   p.boundWingID,
		HasActuator:   p.hasPropulsion,
		ActuatorID:    p.boundPropID,
		ActuatorCount: len(p.propulsors),
		MaxForceN:     maxThrustN,
		PrimaryDiaM:   p.liveShroud.RotorDiameterM,
		SecondaryDiaM: p.liveCoaxDisk.DiameterM,
		BaseMassKg:    p.liveBaseMassKg,
		BaseCGCAD:     p.liveBaseCGCAD,
	}, true
}

func (p *KinematicsPanel) evalMechanism(in engpanels.MechanismSliderInputs) (engpanels.MechanismMetrics, error) {
	mech, err := geomkin.EvaluateMechanismState(p.assembly, geomkin.MechanismInputs{
		SweepNorm:    in.PrimaryNorm,
		WingFoldNorm: in.SecondaryNorm,
		PropFoldNorm: in.TertiaryNorm,
	})
	if err != nil {
		return engpanels.MechanismMetrics{}, err
	}
	p.cachedMech = mech
	propDia := 0.0
	if len(mech.PropStates) > 0 {
		propDia = mech.PropStates[0].EffectiveSpanDiaM
	}
	in3 := mech.TotalInertia
	return engpanels.MechanismMetrics{
		PrimaryAngleDeg:   mech.SweepAngleDeg,
		SecondaryAngleDeg: mech.WingFoldDeg,
		TertiaryDimM:      propDia,
		ProjectedSpanM:    mech.WingGeometry.ProjectedSpanM,
		AspectRatio:       mech.WingGeometry.AspectRatio,
		TotalMassKg:       mech.TotalMassKg,
		TotalCGCAD:        mech.TotalCGCAD,
		RefChordM:         mech.WingGeometry.MAC,
		CenterShiftXM:     mech.WingGeometry.ACShiftCAD.X,
		StowageLengthM:    mech.Stowage.LengthM,
		StowageWidthM:     mech.Stowage.SpanM,
		StowageHeightM:    mech.Stowage.HeightM,
		InertiaDiag:       [3]float64{in3.At(0, 0), in3.At(1, 1), in3.At(2, 2)},
	}, nil
}

func (p *KinematicsPanel) evalVectoring(in engpanels.VectoringSliderInputs, mech engpanels.MechanismMetrics) (engpanels.VectoringMetrics, error) {
	if len(p.propulsors) == 0 {
		return engpanels.VectoringMetrics{}, nil
	}
	cmd := geomkin.PropulsorCommand{
		ThrustN:        in.ForceN,
		TiltDeg:        in.TiltDeg,
		GimbalPitchDeg: in.GimbalPitchDeg,
		GimbalYawDeg:   in.GimbalYawDeg,
	}
	wr, err := geomkin.EvaluatePropulsorWrench(p.propulsors[0], cmd, mech.TotalCGCAD)
	if err != nil {
		return engpanels.VectoringMetrics{}, err
	}
	p.cachedWrench = wr

	perUnit := in.ForceN / float64(len(p.propulsors))
	cmds := make([]geomkin.PropulsorCommand, len(p.propulsors))
	for i := range cmds {
		cmds[i] = geomkin.PropulsorCommand{
			ThrustN:        perUnit,
			TiltDeg:        in.TiltDeg,
			GimbalPitchDeg: in.GimbalPitchDeg,
			GimbalYawDeg:   in.GimbalYawDeg,
		}
	}
	if mech.TotalMassKg > 0 {
		if trimRes, err := geomkin.EvaluateTrimEquilibriumResidual(geomkin.TrimEquilibriumInput{
			MassKg:     mech.TotalMassKg,
			CGCAD:      mech.TotalCGCAD,
			Propulsors: p.propulsors,
			Commands:   cmds,
		}); err == nil {
			p.cachedTrim = trimRes
		}
	}
	return engpanels.VectoringMetrics{
		UnitDirBody:        wr.ThrustUnitBody,
		ForceBodyN:         wr.ForceBodyN,
		MomentBodyNm:       wr.MomentBodyNm,
		ForceResidualNormN: p.cachedTrim.ForceResidualNormN,
		IsBalanced:         p.cachedTrim.IsTrimmed,
	}, nil
}

func (p *KinematicsPanel) evalRotor(in engpanels.RotorSliderInputs) (engpanels.RotorMetrics, error) {
	shroud := p.liveShroud
	shroud.InletLipRadiusRatio = in.LipRadiusRatio
	shroud.DiffuserAreaRatio = in.DiffuserRatio
	shroud.TipClearanceRatio = in.TipClearanceRatio

	edfRes, err := ducted.EvaluateDuctedFan(shroud, ducted.DuctedOperatingPoint{
		AirspeedMS:  in.FlowSpeedMS,
		RhoKgM3:     1.225,
		RPM:         p.liveRPM,
		ShaftPowerW: p.liveShaftW,
	})
	if err != nil {
		return engpanels.RotorMetrics{}, err
	}
	p.cachedEDF = edfRes
	if vCross, _, err := ducted.FindCruiseDragCrossoverSpeed(shroud, 1.225, p.liveRPM, p.liveShaftW, 180); err == nil {
		p.cachedCrossover = vCross
	}

	coaxCfg := ducted.CoaxialConfig{
		Upper:             p.liveCoaxDisk,
		Lower:             p.liveCoaxDisk,
		AxialSpacingRatio: in.CoaxSpacingRatio,
		MotorEfficiency:   0.89,
	}
	if in.AutoBalanceTorque {
		if balCfg, balRes, err := ducted.SolveTorqueBalancedCoaxial(coaxCfg, in.FlowSpeedMS, 1.225); err == nil {
			p.cachedCoax = balRes
			p.cachedCoaxPitch = balCfg.Lower.PitchDeg
		}
	} else if cRes, err := ducted.EvaluateCoaxialRotor(coaxCfg, in.FlowSpeedMS, 1.225); err == nil {
		p.cachedCoax = cRes
		p.cachedCoaxPitch = coaxCfg.Lower.PitchDeg
	}

	lipSharePct := 0.0
	if edfRes.GrossThrustN > 1e-6 {
		lipSharePct = 100.0 * edfRes.LipSuctionThrustN / edfRes.GrossThrustN
	}
	return engpanels.RotorMetrics{
		NetForceN:          edfRes.NetThrustN,
		Augmentation:       edfRes.NetThrustAugmentation,
		LipSharePct:        lipSharePct,
		FigureOfMerit:      edfRes.FigureOfMerit,
		CrossoverSpeedMS:   p.cachedCrossover,
		CoaxTotalForceN:    p.cachedCoax.TotalThrustN,
		CoaxNetTorqueNm:    p.cachedCoax.NetYawTorqueNm,
		CoaxInterference:   p.cachedCoax.InterferenceKappaInt,
		CoaxContraction:    p.cachedCoax.SlipstreamContractionRatio,
		CoaxBalancedPitchD: p.cachedCoaxPitch,
	}, nil
}

// Layout syncs any direct field overrides and delegates to Gongjang-core's KinematicsPanel.
func (p *KinematicsPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	if p.dirty {
		p.KinematicsPanel.TiltDeg = p.TiltDeg
		p.KinematicsPanel.GimbalPitchDeg = p.GimbalPitchDeg
		p.KinematicsPanel.GimbalYawDeg = p.GimbalYawDeg
		p.KinematicsPanel.FlowSpeedMS = p.AirspeedMS
		p.dirty = false
		_, _ = p.evalVectoring(engpanels.VectoringSliderInputs{
			TiltDeg:        p.TiltDeg,
			GimbalPitchDeg: p.GimbalPitchDeg,
			GimbalYawDeg:   p.GimbalYawDeg,
			ForceN:         p.KinematicsPanel.ForceN,
		}, p.KinematicsPanel.MechanismSnapshot())
		_, _ = p.evalRotor(engpanels.RotorSliderInputs{
			FlowSpeedMS:       p.AirspeedMS,
			LipRadiusRatio:    p.KinematicsPanel.LipRadiusRatio,
			DiffuserRatio:     p.KinematicsPanel.DiffuserRatio,
			TipClearanceRatio: p.KinematicsPanel.TipClearanceRatio,
			CoaxSpacingRatio:  p.KinematicsPanel.CoaxSpacingRatio,
			AutoBalanceTorque: p.KinematicsPanel.AutoBalanceTorque,
		})
	}
	return p.KinematicsPanel.Layout(gtx, th)
}

// HasWing reports whether the bound live AircraftModel has a valid wing for kinematics.
func (p *KinematicsPanel) HasWing() bool {
	_ = p.KinematicsPanel.MechanismSnapshot()
	return p.hasWing
}

// HasPropulsion reports whether the bound live AircraftModel has propulsion units.
func (p *KinematicsPanel) HasPropulsion() bool {
	_ = p.KinematicsPanel.MechanismSnapshot()
	return p.hasPropulsion
}

// BoundWingID returns the ID of the live AircraftModel wing bound to this panel.
func (p *KinematicsPanel) BoundWingID() string {
	_ = p.KinematicsPanel.MechanismSnapshot()
	return p.boundWingID
}

// BoundPropulsionID returns the ID of the live AircraftModel propulsion unit bound to this panel.
func (p *KinematicsPanel) BoundPropulsionID() string {
	_ = p.KinematicsPanel.MechanismSnapshot()
	return p.boundPropID
}

// MechanismSnapshot returns the latest evaluated mechanism mass/CG/inertia/VLM state.
func (p *KinematicsPanel) MechanismSnapshot() geomkin.MechanismState {
	_ = p.KinematicsPanel.MechanismSnapshot()
	return p.cachedMech
}

// WrenchSnapshot returns the latest evaluated primary propulsor force/moment wrench.
func (p *KinematicsPanel) WrenchSnapshot() geomkin.PropulsorWrench {
	_ = p.KinematicsPanel.VectoringSnapshot()
	return p.cachedWrench
}

// EDFSnapshot returns the latest evaluated shrouded EDF performance metrics.
func (p *KinematicsPanel) EDFSnapshot() ducted.DuctedFanResult {
	_ = p.KinematicsPanel.RotorSnapshot()
	return p.cachedEDF
}

// CoaxialSnapshot returns the latest evaluated coaxial rotor performance metrics.
func (p *KinematicsPanel) CoaxialSnapshot() ducted.CoaxialResult {
	_ = p.KinematicsPanel.RotorSnapshot()
	return p.cachedCoax
}
