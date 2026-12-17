package panels

import (
	"fmt"
	"math"

	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	geomkin "github.com/NullPunktsystems/Aperture/pkg/geom/kinematics"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/prop/ducted"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

var kinematicsPresetLabels = []string{
	geomkin.PresetRetracted,
	geomkin.PresetIntermediate,
	geomkin.PresetDeployed,
}

// KinematicsPanel renders interactive 3D joint presets, variable-sweep and
// wing/propeller folding mass/inertia/VLM inspection, tilt-rotor and 2-axis TVC
// force-moment readouts, and EDF/coaxial propulsion metrics bound directly to
// the live AircraftModel in ctrl.
type KinematicsPanel struct {
	ctrl         *app.Controller
	inited       bool
	lastModelRev model.RevisionID
	hasModel     bool

	scrollList   widget.List
	presetIdx    int
	presetClicks [3]widget.Clickable

	mechOpen     bool
	mechHdrClick widget.Clickable
	tvcOpen      bool
	tvcHdrClick  widget.Clickable
	edfOpen      bool
	edfHdrClick  widget.Clickable

	// Normalized joint actuation sliders in [0, 1]
	SweepNorm    float64
	WingFoldNorm float64
	PropFoldNorm float64
	sweepSlider  widget.Float
	foldSlider   widget.Float
	propSlider   widget.Float

	// Tilt-rotor & 2-axis TVC controls
	TiltDeg        float64
	GimbalPitchDeg float64
	GimbalYawDeg   float64
	ThrustN        float64
	thrustTouched  bool
	maxThrustN     float64
	tiltSlider     widget.Float
	pitchSlider    widget.Float
	yawSlider      widget.Float
	thrustSlider   widget.Float

	// EDF & coaxial propulsion controls
	AirspeedMS        float64
	LipRadiusRatio    float64
	DiffuserRatio     float64
	TipClearanceRatio float64
	CoaxSpacingRatio  float64
	AutoBalanceTorque bool
	airspeedSlider    widget.Float
	lipSlider         widget.Float
	diffuserSlider    widget.Float
	tipGapSlider      widget.Float
	coaxSpacingSlider widget.Float
	balanceTorqueBtn widget.Clickable
	togShow3D        widget.Clickable

	OnSceneDirty   func()
	showKin3D      bool

	// Live AircraftModel bindings (zero hardcoded dummy structs)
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
	dirty          bool

	cachedMech      geomkin.MechanismState
	cachedWrench    geomkin.PropulsorWrench
	cachedTrim      geomkin.TrimEquilibriumResult
	cachedEDF       ducted.DuctedFanResult
	cachedCrossover float64
	cachedCoax      ducted.CoaxialResult
	cachedCoaxPitch float64
	evalErr         string
}

// NewKinematicsPanel constructs a KinematicsPanel bound to live ctrl.Model().
func NewKinematicsPanel(ctrl *app.Controller) *KinematicsPanel {
	p := &KinematicsPanel{ctrl: ctrl}
	p.ensureInit()
	return p
}

// SetOnSceneDirty registers the Stage 2 viewport scene-rebuild callback.
func (p *KinematicsPanel) SetOnSceneDirty(fn func()) {
	if p == nil {
		return
	}
	p.OnSceneDirty = fn
}

// ShowKinematics reports whether the 3D kinematics overlay (#164-#167) is active.
func (p *KinematicsPanel) ShowKinematics() bool {
	if p == nil {
		return false
	}
	return p.showKin3D
}

// SetShowKinematics toggles the 3D kinematics overlay (#164-#167) and notifies OnSceneDirty.
func (p *KinematicsPanel) SetShowKinematics(on bool) {
	if p == nil {
		return
	}
	p.showKin3D = on
	if p.OnSceneDirty != nil {
		p.OnSceneDirty()
	}
}

func (p *KinematicsPanel) ensureInit() {
	if !p.inited {
		p.scrollList.Axis = layout.Vertical
		p.mechOpen = true
		p.tvcOpen = true
		p.edfOpen = true
		p.presetIdx = 0

		p.SweepNorm = 0.0
		p.WingFoldNorm = 0.0
		p.PropFoldNorm = 0.0

		p.TiltDeg = 0.0
		p.GimbalPitchDeg = 0.0
		p.GimbalYawDeg = 0.0

		p.AirspeedMS = 0.0
		p.LipRadiusRatio = 0.08
		p.DiffuserRatio = 1.10
		p.TipClearanceRatio = 0.004
		p.CoaxSpacingRatio = 0.18
		p.AutoBalanceTorque = true

		p.dirty = true
		p.inited = true
	}
	p.syncFromModel()
	if p.dirty {
		p.recompute()
	}
}

func (p *KinematicsPanel) syncFromModel() {
	var m *model.AircraftModel
	if p.ctrl != nil && p.ctrl.Store != nil {
		m = p.ctrl.Store.Snapshot()
	}
	if m == nil {
		if p.hasModel || p.hasWing || p.hasPropulsion {
			p.hasModel = false
			p.lastModelRev = ""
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
			p.cachedCrossover = 0
			p.cachedCoaxPitch = 0
			p.dirty = true
		}
		return
	}
	if p.hasModel && m.Revision == p.lastModelRev {
		return
	}
	p.hasModel = true
	p.lastModelRev = m.Revision
	p.bindLiveModel(m)
	p.dirty = true
}

func (p *KinematicsPanel) bindLiveModel(m *model.AircraftModel) {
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
	p.maxThrustN = 0

	if len(m.Propulsion) > 0 {
		p.hasPropulsion = true
		primary := m.Propulsion[0]
		p.boundPropID = primary.ID
		p.propulsors = buildVectoringPropulsorsFromModel(m.Propulsion)
		p.maxThrustN = derivePropulsionMaxThrustN(primary)
		if !p.thrustTouched || p.ThrustN <= 0 || p.ThrustN > p.maxThrustN {
			p.ThrustN = 0.80 * p.maxThrustN
		}
		p.liveShroud, p.liveShaftW, p.liveRPM, p.liveCoaxDisk = buildDuctedAndCoaxialFromPropulsion(
			primary, p.LipRadiusRatio, p.DiffuserRatio, p.TipClearanceRatio,
		)
	}
}

// HasWing reports whether the bound live AircraftModel has a valid wing for kinematics.
func (p *KinematicsPanel) HasWing() bool {
	p.ensureInit()
	return p.hasWing
}

// HasPropulsion reports whether the bound live AircraftModel has propulsion units.
func (p *KinematicsPanel) HasPropulsion() bool {
	p.ensureInit()
	return p.hasPropulsion
}

// BoundWingID returns the ID of the live AircraftModel wing bound to this panel.
func (p *KinematicsPanel) BoundWingID() string {
	p.ensureInit()
	return p.boundWingID
}

// BoundPropulsionID returns the ID of the live AircraftModel propulsion unit bound to this panel.
func (p *KinematicsPanel) BoundPropulsionID() string {
	p.ensureInit()
	return p.boundPropID
}

// ApplyPreset sets the joint sliders to Retracted (0), Intermediate (0.5), or Deployed (1).
func (p *KinematicsPanel) ApplyPreset(presetName string) {
	p.ensureInit()
	switch presetName {
	case geomkin.PresetRetracted:
		p.presetIdx = 0
		p.SweepNorm, p.WingFoldNorm, p.PropFoldNorm = 0.0, 0.0, 0.0
	case geomkin.PresetIntermediate:
		p.presetIdx = 1
		p.SweepNorm, p.WingFoldNorm, p.PropFoldNorm = 0.5, 0.5, 0.5
	case geomkin.PresetDeployed:
		p.presetIdx = 2
		p.SweepNorm, p.WingFoldNorm, p.PropFoldNorm = 1.0, 1.0, 1.0
	default:
		return
	}
	p.dirty = true
	p.recompute()
}

// MechanismSnapshot returns the latest evaluated mechanism mass/CG/inertia/VLM state.
func (p *KinematicsPanel) MechanismSnapshot() geomkin.MechanismState {
	p.ensureInit()
	if p.dirty {
		p.recompute()
	}
	return p.cachedMech
}

// WrenchSnapshot returns the latest evaluated primary propulsor force/moment wrench.
func (p *KinematicsPanel) WrenchSnapshot() geomkin.PropulsorWrench {
	p.ensureInit()
	if p.dirty {
		p.recompute()
	}
	return p.cachedWrench
}

// EDFSnapshot returns the latest evaluated shrouded EDF performance metrics.
func (p *KinematicsPanel) EDFSnapshot() ducted.DuctedFanResult {
	p.ensureInit()
	if p.dirty {
		p.recompute()
	}
	return p.cachedEDF
}

// CoaxialSnapshot returns the latest evaluated coaxial rotor performance metrics.
func (p *KinematicsPanel) CoaxialSnapshot() ducted.CoaxialResult {
	p.ensureInit()
	if p.dirty {
		p.recompute()
	}
	return p.cachedCoax
}

func (p *KinematicsPanel) recompute() {
	p.evalErr = ""

	cgCAD := p.liveBaseCGCAD
	massKg := p.liveBaseMassKg

	if p.hasWing {
		mech, err := geomkin.EvaluateMechanismState(p.assembly, geomkin.MechanismInputs{
			SweepNorm:    p.SweepNorm,
			WingFoldNorm: p.WingFoldNorm,
			PropFoldNorm: p.PropFoldNorm,
		})
		if err != nil {
			p.evalErr = err.Error()
			p.dirty = false
			return
		}
		p.cachedMech = mech
		cgCAD = mech.TotalCGCAD
		massKg = mech.TotalMassKg
	} else {
		p.cachedMech = geomkin.MechanismState{}
	}

	if !p.hasPropulsion || len(p.propulsors) == 0 {
		p.cachedWrench = geomkin.PropulsorWrench{}
		p.cachedTrim = geomkin.TrimEquilibriumResult{}
		p.cachedEDF = ducted.DuctedFanResult{}
		p.cachedCoax = ducted.CoaxialResult{}
		p.cachedCrossover = 0
		p.cachedCoaxPitch = 0
		p.dirty = false
		return
	}

	cmd := geomkin.PropulsorCommand{
		ThrustN:        p.ThrustN,
		TiltDeg:        p.TiltDeg,
		GimbalPitchDeg: p.GimbalPitchDeg,
		GimbalYawDeg:   p.GimbalYawDeg,
	}
	wr, err := geomkin.EvaluatePropulsorWrench(p.propulsors[0], cmd, cgCAD)
	if err != nil {
		p.evalErr = err.Error()
		p.dirty = false
		return
	}
	p.cachedWrench = wr

	perUnitThrust := p.ThrustN / float64(len(p.propulsors))
	cmds := make([]geomkin.PropulsorCommand, len(p.propulsors))
	for i := range cmds {
		cmds[i] = geomkin.PropulsorCommand{
			ThrustN:        perUnitThrust,
			TiltDeg:        p.TiltDeg,
			GimbalPitchDeg: p.GimbalPitchDeg,
			GimbalYawDeg:   p.GimbalYawDeg,
		}
	}
	if massKg > 0 {
		if trimRes, err := geomkin.EvaluateTrimEquilibriumResidual(geomkin.TrimEquilibriumInput{
			MassKg:     massKg,
			CGCAD:      cgCAD,
			Propulsors: p.propulsors,
			Commands:   cmds,
		}); err == nil {
			p.cachedTrim = trimRes
		}
	}

	shroud := p.liveShroud
	shroud.InletLipRadiusRatio = p.LipRadiusRatio
	shroud.DiffuserAreaRatio = p.DiffuserRatio
	shroud.TipClearanceRatio = p.TipClearanceRatio

	edfRes, err := ducted.EvaluateDuctedFan(shroud, ducted.DuctedOperatingPoint{
		AirspeedMS:  p.AirspeedMS,
		RhoKgM3:     1.225,
		RPM:         p.liveRPM,
		ShaftPowerW: p.liveShaftW,
	})
	if err != nil {
		p.evalErr = err.Error()
		p.dirty = false
		return
	}
	p.cachedEDF = edfRes
	if vCross, _, err := ducted.FindCruiseDragCrossoverSpeed(shroud, 1.225, p.liveRPM, p.liveShaftW, 180); err == nil {
		p.cachedCrossover = vCross
	}

	coaxCfg := ducted.CoaxialConfig{
		Upper:             p.liveCoaxDisk,
		Lower:             p.liveCoaxDisk,
		AxialSpacingRatio: p.CoaxSpacingRatio,
		MotorEfficiency:   0.89,
	}
	if p.AutoBalanceTorque {
		if balCfg, balRes, err := ducted.SolveTorqueBalancedCoaxial(coaxCfg, p.AirspeedMS, 1.225); err == nil {
			p.cachedCoax = balRes
			p.cachedCoaxPitch = balCfg.Lower.PitchDeg
		}
	} else {
		if cRes, err := ducted.EvaluateCoaxialRotor(coaxCfg, p.AirspeedMS, 1.225); err == nil {
			p.cachedCoax = cRes
			p.cachedCoaxPitch = coaxCfg.Lower.PitchDeg
		}
	}

	p.dirty = false
	if p.inited && p.OnSceneDirty != nil {
		p.OnSceneDirty()
	}
}

// Layout renders the KinematicsPanel using Gongjang-core industrial UI primitives.
func (p *KinematicsPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	if th == nil {
		return layout.Dimensions{}
	}
	p.ensureInit()

	sections := []layout.Widget{
		func(gtx layout.Context) layout.Dimensions {
			return p.layoutPresetHeader(gtx, th)
		},
		func(gtx layout.Context) layout.Dimensions {
			return p.layoutMechanismsSection(gtx, th)
		},
		func(gtx layout.Context) layout.Dimensions {
			return p.layoutTiltTVCSection(gtx, th)
		},
		func(gtx layout.Context) layout.Dimensions {
			return p.layoutEDFDuctedSection(gtx, th)
		},
	}

	return panelScrollList(gtx, th, &p.scrollList, len(sections), func(gtx layout.Context, idx int) layout.Dimensions {
		return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(4), Bottom: unit.Dp(4)}.Layout(gtx, sections[idx])
	})
}

func (p *KinematicsPanel) layoutPresetHeader(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	return components.Card(gtx, th, "3D Joint State Presets", func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.SegmentedControl(
					gtx,
					th,
					kinematicsPresetLabels,
					p.presetIdx,
					p.presetClicks[:],
					components.SegmentedOpts{FullWidth: true, HeightDp: unit.Dp(26)},
					func(idx int) {
						if idx >= 0 && idx < len(kinematicsPresetLabels) {
							p.ApplyPreset(kinematicsPresetLabels[idx])
						}
					},
				)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Top: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					on := p.ShowKinematics()
					return components.ToolButton(gtx, th, &p.togShow3D, "3D Kinematics Overlay", on, func() {
						p.SetShowKinematics(!on)
					})
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if p.evalErr == "" {
					return layout.Dimensions{}
				}
				return layout.Inset{Top: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					lbl := panelLabel(th, p.evalErr)
					lbl.TextSize = unit.Sp(12)
					lbl.Color = th.Pal.StatusCritical
					return lbl.Layout(gtx)
				})
			}),
		)
	})
}

func (p *KinematicsPanel) layoutEmptyState(gtx layout.Context, th *theme.Theme, msg string) layout.Dimensions {
	return layout.Inset{Top: unit.Dp(6), Bottom: unit.Dp(6), Left: unit.Dp(6), Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		lbl := panelLabel(th, msg)
		lbl.TextSize = unit.Sp(12)
		lbl.Color = th.Pal.TextSecondary
		return lbl.Layout(gtx)
	})
}

func (p *KinematicsPanel) layoutMechanismsSection(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	return components.Card(gtx, th, "", func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.CategoryHeader(gtx, th, &p.mechHdrClick, "Variable-Sweep, Wing-Fold & Prop Stowage", p.mechOpen, func() {
					p.mechOpen = !p.mechOpen
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if !p.mechOpen {
					return layout.Dimensions{}
				}
				if !p.hasWing {
					return p.layoutEmptyState(gtx, th, "No wing geometry in active AircraftModel. Add a main wing to inspect variable-sweep, wing-fold, and stowage kinematics.")
				}
				m := p.cachedMech
				propDia := 0.0
				if len(m.PropStates) > 0 {
					propDia = m.PropStates[0].EffectiveSpanDiaM
				}
				kpis := []components.KPI{
					{
						Label: "Projected Span",
						Value: fmt.Sprintf("%.2f m (AR %.1f)", m.WingGeometry.ProjectedSpanM, m.WingGeometry.AspectRatio),
						Badge: fmt.Sprintf("%.0f deg", m.SweepAngleDeg),
						Tone:  components.ToneAccent,
					},
					{
						Label: "Total CG (CAD)",
						Value: fmt.Sprintf("(%.2f, %.2f, %.2f) m", m.TotalCGCAD.X, m.TotalCGCAD.Y, m.TotalCGCAD.Z),
						Badge: fmt.Sprintf("%.0f kg", m.TotalMassKg),
						Tone:  components.ToneNominal,
					},
					{
						Label: "VLM MAC / dX_AC",
						Value: fmt.Sprintf("%.2f m / %+.2f m", m.WingGeometry.MAC, m.WingGeometry.ACShiftCAD.X),
					},
					{
						Label: "Stowage Box (LxWxH)",
						Value: fmt.Sprintf("%.2fx%.2fx%.2f m", m.Stowage.LengthM, m.Stowage.SpanM, m.Stowage.HeightM),
					},
				}
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.PropRowText(gtx, th, "Bound Wing", p.boundWingID, false)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ev := components.FlyoutSliderRowCoalesced(
							gtx, th,
							"Wing Sweep",
							fmt.Sprintf("%.1f deg", m.SweepAngleDeg),
							&p.sweepSlider, p.SweepNorm, 0.0, 1.0,
						)
						if ev.Changed {
							p.SweepNorm = ev.Value
							p.dirty = true
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ev := components.FlyoutSliderRowCoalesced(
							gtx, th,
							"Wing Fold",
							fmt.Sprintf("%.1f deg", m.WingFoldDeg),
							&p.foldSlider, p.WingFoldNorm, 0.0, 1.0,
						)
						if ev.Changed {
							p.WingFoldNorm = ev.Value
							p.dirty = true
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ev := components.FlyoutSliderRowCoalesced(
							gtx, th,
							"Propeller Stowage",
							fmt.Sprintf("D %.2f m", propDia),
							&p.propSlider, p.PropFoldNorm, 0.0, 1.0,
						)
						if ev.Changed {
							p.PropFoldNorm = ev.Value
							p.dirty = true
						}
						return dims
					}),
					layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.KPIGrid(gtx, th, 2, kpis)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						in := m.TotalInertia
						return components.PropRowText(
							gtx, th,
							"Inertia Ixx / Iyy / Izz",
							fmt.Sprintf("%.0f / %.0f / %.0f kg*m2", in.At(0, 0), in.At(1, 1), in.At(2, 2)),
							false,
						)
					}),
				)
			}),
		)
	})
}

func (p *KinematicsPanel) layoutTiltTVCSection(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	return components.Card(gtx, th, "", func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.CategoryHeader(gtx, th, &p.tvcHdrClick, "Tilt-Rotor & 2-Axis Thrust Vectoring", p.tvcOpen, func() {
					p.tvcOpen = !p.tvcOpen
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if !p.tvcOpen {
					return layout.Dimensions{}
				}
				if !p.hasPropulsion {
					return p.layoutEmptyState(gtx, th, "No propulsion units in active AircraftModel. Add an engine or propulsor to inspect tilt-rotor and 2-axis TVC wrench.")
				}
				w := p.cachedWrench
				tr := p.cachedTrim
				trimTone := components.ToneCaution
				trimLabel := fmt.Sprintf("RESIDUAL %.0f N", tr.ForceResidualNormN)
				if tr.IsTrimmed {
					trimTone = components.ToneNominal
					trimLabel = "TRIM EQUILIBRIUM"
				}
				maxT := max(p.maxThrustN, 100.0)
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.PropRowText(gtx, th, "Bound Propulsor", fmt.Sprintf("%s (%d unit)", p.boundPropID, len(p.propulsors)), false)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ev := components.FlyoutSliderRowCoalesced(
							gtx, th, "Nacelle Tilt", fmt.Sprintf("%.1f deg", p.TiltDeg),
							&p.tiltSlider, p.TiltDeg, -15.0, 105.0,
						)
						if ev.Changed {
							p.TiltDeg = ev.Value
							p.dirty = true
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ev := components.FlyoutSliderRowCoalesced(
							gtx, th, "Gimbal Pitch", fmt.Sprintf("%+.1f deg", p.GimbalPitchDeg),
							&p.pitchSlider, p.GimbalPitchDeg, -20.0, 20.0,
						)
						if ev.Changed {
							p.GimbalPitchDeg = ev.Value
							p.dirty = true
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ev := components.FlyoutSliderRowCoalesced(
							gtx, th, "Gimbal Yaw", fmt.Sprintf("%+.1f deg", p.GimbalYawDeg),
							&p.yawSlider, p.GimbalYawDeg, -20.0, 20.0,
						)
						if ev.Changed {
							p.GimbalYawDeg = ev.Value
							p.dirty = true
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ev := components.FlyoutSliderRowCoalesced(
							gtx, th, "Propulsor Thrust", fmt.Sprintf("%.0f N", p.ThrustN),
							&p.thrustSlider, p.ThrustN, 0.0, maxT,
						)
						if ev.Changed {
							p.ThrustN = ev.Value
							p.thrustTouched = true
							p.dirty = true
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.PropRowText(
							gtx, th,
							"Unit Vector u_body",
							fmt.Sprintf("(%.3f, %.3f, %.3f)", w.ThrustUnitBody.X, w.ThrustUnitBody.Y, w.ThrustUnitBody.Z),
							false,
						)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.PropRowText(
							gtx, th,
							"Force F_body (FRD)",
							fmt.Sprintf("(%.0f, %.0f, %.0f) N", w.ForceBodyN.X, w.ForceBodyN.Y, w.ForceBodyN.Z),
							true,
						)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.PropRowText(
							gtx, th,
							"Moment M_body (FRD)",
							fmt.Sprintf("(%.0f, %.0f, %.0f) N*m", w.MomentBodyNm.X, w.MomentBodyNm.Y, w.MomentBodyNm.Z),
							false,
						)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Top: unit.Dp(4), Left: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return components.Badge(gtx, th, trimLabel, trimTone)
						})
					}),
				)
			}),
		)
	})
}

func (p *KinematicsPanel) layoutEDFDuctedSection(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	return components.Card(gtx, th, "", func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.CategoryHeader(gtx, th, &p.edfHdrClick, "Ducted Fan (EDF) & Coaxial Rotor Inspector", p.edfOpen, func() {
					p.edfOpen = !p.edfOpen
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if !p.edfOpen {
					return layout.Dimensions{}
				}
				if !p.hasPropulsion {
					return p.layoutEmptyState(gtx, th, "No propulsion units in active AircraftModel. Add a propulsor to inspect shrouded EDF and coaxial rotor metrics.")
				}
				e := p.cachedEDF
				c := p.cachedCoax
				lipSharePct := 0.0
				if e.GrossThrustN > 1e-6 {
					lipSharePct = 100.0 * e.LipSuctionThrustN / e.GrossThrustN
				}
				augTone := components.ToneNominal
				if e.NetThrustAugmentation < 1.0 {
					augTone = components.ToneCaution
				}
				rows := [][]components.TableCell{
					{
						{Text: fmt.Sprintf("EDF (D %.2fm)", p.liveShroud.RotorDiameterM)},
						{Text: fmt.Sprintf("%.1f N", e.NetThrustN)},
						{Text: fmt.Sprintf("%.2fx (Lip %.0f%%)", e.NetThrustAugmentation, lipSharePct), IsBadge: true, Tone: augTone},
						{Text: fmt.Sprintf("FM %.2f / V* %.0f m/s", e.FigureOfMerit, p.cachedCrossover)},
					},
					{
						{Text: fmt.Sprintf("Coaxial (D %.2fm)", p.liveCoaxDisk.DiameterM)},
						{Text: fmt.Sprintf("%.1f N", c.TotalThrustN)},
						{Text: fmt.Sprintf("dQ %+.2f N*m", c.NetYawTorqueNm), IsBadge: true, Tone: coaxialTorqueTone(c.NetYawTorqueNm)},
						{Text: fmt.Sprintf("k_int %.2f / A %.2f", c.InterferenceKappaInt, c.SlipstreamContractionRatio)},
					},
				}
				balanceLabel := "Torque Balance: OFF"
				if p.AutoBalanceTorque {
					balanceLabel = fmt.Sprintf("Torque Balance: ON (Lower %.1f deg)", p.cachedCoaxPitch)
				}
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ev := components.FlyoutSliderRowCoalesced(
							gtx, th, "Airspeed V0", fmt.Sprintf("%.1f m/s", p.AirspeedMS),
							&p.airspeedSlider, p.AirspeedMS, 0.0, 110.0,
						)
						if ev.Changed {
							p.AirspeedMS = ev.Value
							p.dirty = true
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ev := components.FlyoutSliderRowCoalesced(
							gtx, th, "Inlet Lip r_lip/D", fmt.Sprintf("%.3f", p.LipRadiusRatio),
							&p.lipSlider, p.LipRadiusRatio, 0.005, 0.16,
						)
						if ev.Changed {
							p.LipRadiusRatio = ev.Value
							p.dirty = true
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ev := components.FlyoutSliderRowCoalesced(
							gtx, th, "Diffuser A_exit/A_d", fmt.Sprintf("%.2f", p.DiffuserRatio),
							&p.diffuserSlider, p.DiffuserRatio, 0.85, 1.30,
						)
						if ev.Changed {
							p.DiffuserRatio = ev.Value
							p.dirty = true
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ev := components.FlyoutSliderRowCoalesced(
							gtx, th, "Tip Gap d_tip/R", fmt.Sprintf("%.3f", p.TipClearanceRatio),
							&p.tipGapSlider, p.TipClearanceRatio, 0.001, 0.06,
						)
						if ev.Changed {
							p.TipClearanceRatio = ev.Value
							p.dirty = true
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims, ev := components.FlyoutSliderRowCoalesced(
							gtx, th, "Coaxial Spacing z/D", fmt.Sprintf("%.2f", p.CoaxSpacingRatio),
							&p.coaxSpacingSlider, p.CoaxSpacingRatio, 0.06, 0.60,
						)
						if ev.Changed {
							p.CoaxSpacingRatio = ev.Value
							p.dirty = true
						}
						return dims
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(6), Left: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return components.Button(
								gtx, th, &p.balanceTorqueBtn, balanceLabel,
								components.ButtonSecondary, components.ButtonCompact, p.AutoBalanceTorque,
								func() {
									p.AutoBalanceTorque = !p.AutoBalanceTorque
									p.dirty = true
								},
							)
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.DataTable(
							gtx, th,
							[]string{"System", "Net Thrust", "Aug / Balance", "Aerodynamics"},
							[]float32{1.1, 0.9, 1.3, 1.5},
							rows,
						)
					}),
				)
			}),
		)
	})
}

func coaxialTorqueTone(netQ float64) components.Tone {
	if math.Abs(netQ) < 0.05 {
		return components.ToneNominal
	}
	return components.ToneCaution
}

