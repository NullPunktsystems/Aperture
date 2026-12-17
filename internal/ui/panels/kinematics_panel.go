package panels

import (
	"fmt"
	"math"

	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"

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

// KinematicsPanel renders the interactive 3D joint presets, variable-sweep and
// wing/propeller folding mass/inertia/VLM inspector, tilt-rotor and 2-axis TVC
// force-moment vector readout, and EDF/coaxial propulsion inspector.
type KinematicsPanel struct {
	inited bool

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
	balanceTorqueBtn  widget.Clickable

	assembly geomkin.MechanismAssembly
	dirty    bool

	cachedMech      geomkin.MechanismState
	cachedWrench    geomkin.PropulsorWrench
	cachedTrim      geomkin.TrimEquilibriumResult
	cachedEDF       ducted.DuctedFanResult
	cachedCrossover float64
	cachedCoax      ducted.CoaxialResult
	cachedCoaxPitch float64
	evalErr         string
}

// NewKinematicsPanel constructs an initialized KinematicsPanel with default
// variable-sweep, wing-fold, tilt/TVC, EDF, and coaxial configurations.
func NewKinematicsPanel() *KinematicsPanel {
	p := &KinematicsPanel{}
	p.ensureInit()
	return p
}

func (p *KinematicsPanel) ensureInit() {
	if p.inited {
		return
	}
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
	p.ThrustN = 8500.0

	p.AirspeedMS = 0.0
	p.LipRadiusRatio = 0.08
	p.DiffuserRatio = 1.10
	p.TipClearanceRatio = 0.004
	p.CoaxSpacingRatio = 0.18
	p.AutoBalanceTorque = true

	p.assembly = defaultPanelMechanismAssembly()
	p.dirty = true
	p.inited = true
	p.recompute()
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

	propulsor := geomkin.VectoringPropulsor{
		ID:                "nacelle_tvc_main",
		PivotCAD:          math3d.Vec3{X: 4.8, Y: 0.0, Z: 0.1},
		NozzleOffsetCAD:   math3d.Vec3{X: 0.45, Y: 0.0, Z: 0.0},
		MinTiltDeg:        -15.0,
		MaxTiltDeg:        105.0,
		MaxGimbalPitchDeg: 20.0,
		MaxGimbalYawDeg:   20.0,
	}
	cmd := geomkin.PropulsorCommand{
		ThrustN:        p.ThrustN,
		TiltDeg:        p.TiltDeg,
		GimbalPitchDeg: p.GimbalPitchDeg,
		GimbalYawDeg:   p.GimbalYawDeg,
	}
	wr, err := geomkin.EvaluatePropulsorWrench(propulsor, cmd, mech.TotalCGCAD)
	if err != nil {
		p.evalErr = err.Error()
		p.dirty = false
		return
	}
	p.cachedWrench = wr

	// Evaluate balanced twin-nacelle trim residual around current CG:
	halfT := 0.5 * p.ThrustN
	twin := []geomkin.VectoringPropulsor{
		{ID: "nac_fwd", PivotCAD: math3d.Vec3{X: mech.TotalCGCAD.X - 1.6, Y: 0, Z: 0.1}, MinTiltDeg: -15, MaxTiltDeg: 105, MaxGimbalPitchDeg: 20, MaxGimbalYawDeg: 20},
		{ID: "nac_aft", PivotCAD: math3d.Vec3{X: mech.TotalCGCAD.X + 1.6, Y: 0, Z: 0.1}, MinTiltDeg: -15, MaxTiltDeg: 105, MaxGimbalPitchDeg: 20, MaxGimbalYawDeg: 20},
	}
	twinCmds := []geomkin.PropulsorCommand{
		{ThrustN: halfT, TiltDeg: p.TiltDeg, GimbalPitchDeg: p.GimbalPitchDeg, GimbalYawDeg: p.GimbalYawDeg},
		{ThrustN: halfT, TiltDeg: p.TiltDeg, GimbalPitchDeg: p.GimbalPitchDeg, GimbalYawDeg: p.GimbalYawDeg},
	}
	trimRes, err := geomkin.EvaluateTrimEquilibriumResidual(geomkin.TrimEquilibriumInput{
		MassKg:     mech.TotalMassKg,
		CGCAD:      mech.TotalCGCAD,
		Propulsors: twin,
		Commands:   twinCmds,
	})
	if err == nil {
		p.cachedTrim = trimRes
	}

	shroud := ducted.ShroudGeometry{
		RotorDiameterM:      0.34,
		HubDiameterRatio:    0.24,
		InletLipRadiusRatio: p.LipRadiusRatio,
		DiffuserAreaRatio:   p.DiffuserRatio,
		ChordToDiameter:     0.55,
		TipClearanceRatio:   p.TipClearanceRatio,
		ShroudCd0:           0.0085,
		NumBlades:           7,
		Solidity:            0.22,
		BladeCd0:            0.014,
		MotorEfficiency:     0.90,
	}
	edfRes, err := ducted.EvaluateDuctedFan(shroud, ducted.DuctedOperatingPoint{
		AirspeedMS:  p.AirspeedMS,
		RhoKgM3:     1.225,
		RPM:         13500,
		ShaftPowerW: 5000,
	})
	if err != nil {
		p.evalErr = err.Error()
		p.dirty = false
		return
	}
	p.cachedEDF = edfRes
	if vCross, _, err := ducted.FindCruiseDragCrossoverSpeed(shroud, 1.225, 13500, 5000, 180); err == nil {
		p.cachedCrossover = vCross
	}

	rotorDisk := ducted.RotorDiskSpec{
		DiameterM:        1.20,
		HubDiameterRatio: 0.15,
		NumBlades:        3,
		Solidity:         0.10,
		PitchDeg:         14.0,
		Cd0Blade:         0.012,
		RPM:              2200,
	}
	coaxCfg := ducted.CoaxialConfig{
		Upper:             rotorDisk,
		Lower:             rotorDisk,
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
}

// Layout renders the KinematicsPanel using Gongjang-core industrial UI primitives.
func (p *KinematicsPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	if th == nil {
		return layout.Dimensions{}
	}
	p.ensureInit()
	if p.dirty {
		p.recompute()
	}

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
				w := p.cachedWrench
				tr := p.cachedTrim
				trimTone := components.ToneCaution
				trimLabel := fmt.Sprintf("RESIDUAL %.0f N", tr.ForceResidualNormN)
				if tr.IsTrimmed {
					trimTone = components.ToneNominal
					trimLabel = "TRIM EQUILIBRIUM"
				}
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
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
							&p.thrustSlider, p.ThrustN, 0.0, 20000.0,
						)
						if ev.Changed {
							p.ThrustN = ev.Value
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
						{Text: "EDF Shroud"},
						{Text: fmt.Sprintf("%.1f N", e.NetThrustN)},
						{Text: fmt.Sprintf("%.2fx (Lip %.0f%%)", e.NetThrustAugmentation, lipSharePct), IsBadge: true, Tone: augTone},
						{Text: fmt.Sprintf("FM %.2f / V* %.0f m/s", e.FigureOfMerit, p.cachedCrossover)},
					},
					{
						{Text: "Coaxial Pair"},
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

func defaultPanelMechanismAssembly() geomkin.MechanismAssembly {
	deg := math.Pi / 180.0
	wing := model.WingSpec{
		ID:        "panel_main_wing",
		Name:      "Variable-Sweep Folding Wing",
		Role:      "main_wing",
		Symmetric: true,
		OriginCAD: math3d.Vec3{X: 2.1, Y: 0.0, Z: 0.15},
		Sections: []model.WingSection{
			{
				SpanY:     0.0,
				Chord:     2.1,
				SweepRad:  18.0 * deg,
				SweepFrac: 0.25,
				Airfoil:   model.AirfoilSpec{Type: "naca4", Code: "2412"},
			},
			{
				SpanY:     5.8,
				Chord:     1.0,
				SweepRad:  18.0 * deg,
				SweepFrac: 0.25,
				Airfoil:   model.AirfoilSpec{Type: "naca4", Code: "2412"},
			},
		},
	}
	return geomkin.MechanismAssembly{
		Sweep: geomkin.VariableSweepConfig{
			Enabled:       true,
			Symmetric:     true,
			SweepMinDeg:   18.0,
			SweepMaxDeg:   62.0,
			RestSweepDeg:  18.0,
			PivotRightCAD: math3d.Vec3{X: 2.5, Y: 0.75, Z: 0.15},
		},
		WingFold: geomkin.WingFoldConfig{
			Enabled:         true,
			Symmetric:       true,
			FoldSpanEta:     0.56,
			MaxFoldAngleDeg: 90.0,
		},
		FoldingProps: []geomkin.FoldingPropConfig{
			{
				ID:             "prop_cruise_fold",
				NumBlades:      3,
				HubOriginCAD:   math3d.Vec3{X: 0.0, Y: 0.0, Z: 0.0},
				FoldDirCAD:     math3d.Vec3{X: 1, Y: 0, Z: 0},
				HubRadiusM:     0.08,
				BladeLengthM:   0.62,
				BladeWidthM:    0.08,
				HubMassKg:      1.4,
				PerBladeMassKg: 0.55,
			},
		},
		MassBodies: []geomkin.RigidMassBody{
			{
				ID:           "hull_primary",
				Binding:      geomkin.BindFixedAirframe,
				MassKg:       580.0,
				LocalCG:      math3d.Vec3{X: 2.9, Y: 0.0, Z: 0.08},
				LocalInertia: geomkin.BoxLocalInertia(580.0, 7.0, 1.2, 1.1),
				EnvelopePoints: geomkin.BoxCornerPoints(math3d.BBox3{
					Min: math3d.Vec3{X: 0.0, Y: -0.6, Z: -0.45},
					Max: math3d.Vec3{X: 7.0, Y: 0.6, Z: 0.65},
				}),
			},
			{
				ID:           "wing_in_r",
				Binding:      geomkin.BindWingInboardRight,
				MassKg:       72.0,
				LocalCG:      math3d.Vec3{X: 2.8, Y: 1.85, Z: 0.15},
				LocalInertia: geomkin.BoxLocalInertia(72.0, 1.6, 2.2, 0.2),
			},
			{
				ID:           "wing_in_l",
				Binding:      geomkin.BindWingInboardLeft,
				MassKg:       72.0,
				LocalCG:      math3d.Vec3{X: 2.8, Y: -1.85, Z: 0.15},
				LocalInertia: geomkin.BoxLocalInertia(72.0, 1.6, 2.2, 0.2),
			},
			{
				ID:           "wing_out_r",
				Binding:      geomkin.BindWingOutboardRight,
				MassKg:       44.0,
				LocalCG:      math3d.Vec3{X: 3.35, Y: 4.45, Z: 0.15},
				LocalInertia: geomkin.BoxLocalInertia(44.0, 1.15, 2.5, 0.15),
			},
			{
				ID:           "wing_out_l",
				Binding:      geomkin.BindWingOutboardLeft,
				MassKg:       44.0,
				LocalCG:      math3d.Vec3{X: 3.35, Y: -4.45, Z: 0.15},
				LocalInertia: geomkin.BoxLocalInertia(44.0, 1.15, 2.5, 0.15),
			},
		},
		WingSpec: &wing,
	}
}
