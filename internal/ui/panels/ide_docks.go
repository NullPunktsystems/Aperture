package panels

import (
	"math"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/op/paint"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/santokki/widget"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

// executePrimitiveCommand dispatches aerospace primitive / mechanism commands
// shared between the Primitives Catalog and Geometry menu.
func executePrimitiveCommand(ctrl *app.Controller, cmdID string) {
	switch cmdID {
	case "new_blank":
		_ = ctrl.LoadReferenceAircraft("blank")
		ctrl.LogConsole("CAD", "Created new blank aircraft")
	case "add_wing":
		ctrl.AddNeutralWingPrimitive()
	case "add_delta_wing":
		ctrl.AddWingPrimitive("main_wing", "Delta Wing", 4.6, 5.8, 0.6, 0.91, 0.0, true, math3d.Vec3{X: 4.5, Y: 0.55, Z: 0.0})
	case "add_hstab":
		ctrl.AddWingPrimitive("hstab", "Stabilator", 2.2, 1.9, 0.7, 0.58, -0.04, true, math3d.Vec3{X: 11.4, Y: 0.5, Z: -0.05})
	case "add_tail":
		ctrl.AddWingPrimitive("vstab", "Vertical Tail", 2.4, 2.0, 0.7, 0.60, math.Pi/2, false, math3d.Vec3{X: 11.2, Y: 0.0, Z: 0.55})
	case "add_vtail":
		ctrl.AddWingPrimitive("vtail", "Twin V-Tail", 2.4, 1.9, 0.65, 0.62, 0.61, true, math3d.Vec3{X: 11.3, Y: 0.55, Z: 0.35})
	case "add_canard":
		ctrl.AddWingPrimitive("canard", "Canard", 1.8, 1.4, 0.45, 0.55, 0.05, true, math3d.Vec3{X: 2.8, Y: 0.55, Z: 0.15})
	case "add_fuselage":
		ctrl.AddFuselagePrimitive()
	case "add_nosecone":
		ctrl.AddNoseconePrimitive("von_karman", 0.45, 0.12)
	case "add_nacelle":
		ctrl.AddNacellePrimitive()
	case "add_propeller":
		ctrl.AddPropellerPrimitive()
	case "actuate_aileron":
		if ctrl.AileronDeg == 0 {
			ctrl.AileronDeg = 15
		} else {
			ctrl.AileronDeg = 0
		}
		ctrl.RebuildScene()
		ctrl.LogConsole("KIN", "Aileron deflection set to %+.0f°", ctrl.AileronDeg)
	case "actuate_flap", "actuate_slat":
		if ctrl.FlapDeg == 0 {
			ctrl.FlapDeg = 25
		} else {
			ctrl.FlapDeg = 0
		}
		ctrl.RebuildScene()
		ctrl.LogConsole("KIN", "High-lift flaps set to %.0f°", ctrl.FlapDeg)
	case "actuate_speedbrake":
		if ctrl.BayDoorDeg == 0 {
			ctrl.BayDoorDeg = 35
		} else {
			ctrl.BayDoorDeg = 0
		}
		ctrl.RebuildScene()
		ctrl.LogConsole("KIN", "Speedbrake / bay doors set to %.0f°", ctrl.BayDoorDeg)
	case "actuate_bay":
		if ctrl.BayDoorDeg == 0 {
			ctrl.BayDoorDeg = 85
		} else {
			ctrl.BayDoorDeg = 0
		}
		ctrl.RebuildScene()
		ctrl.LogConsole("KIN", "Payload bay doors set to %.0f°", ctrl.BayDoorDeg)
	case "actuate_gear":
		if ctrl.GearDeploy01 < 0.5 {
			ctrl.GearDeploy01 = 1.0
		} else {
			ctrl.GearDeploy01 = 0.0
		}
		ctrl.RebuildScene()
		ctrl.LogConsole("KIN", "Landing gear set to %.0f%%", ctrl.GearDeploy01*100)
	case "actuate_canopy":
		if ctrl.CanopyDeg == 0 {
			ctrl.CanopyDeg = 42
		} else {
			ctrl.CanopyDeg = 0
		}
		ctrl.RebuildScene()
		ctrl.LogConsole("KIN", "Canopy set to %.0f°", ctrl.CanopyDeg)
	case "actuate_tvc":
		if ctrl.TVCPitchDeg == 0 {
			ctrl.TVCPitchDeg = 15
		} else {
			ctrl.TVCPitchDeg = 0
		}
		ctrl.RebuildScene()
		ctrl.LogConsole("KIN", "2D TVC nozzle pitch set to %+.0f°", ctrl.TVCPitchDeg)
	case "view_stealth":
		ctrl.SetAnalyzeSubTab(3)
		ctrl.ActiveDocTab = 4
		ctrl.MarkDirty(app.DirtyLayout)
	}
}

// ============================================================================
// 2. IDEStructurePanel (Right-Top 35% Dock: Layers | Moving | History)
// ============================================================================

// IDEStructurePanel implements the Right-Top Dock with Layers toggles,
// Moving-Part kinematics sliders, and Undo/Redo edit history.
type IDEStructurePanel struct {
	ctrl      *app.Controller
	activeTab int // 0=Layers, 1=Moving, 2=History
	tabClicks [3]widget.Clickable
	list      widget.List

	// Header buttons
	btnSolid   widget.Clickable
	btnFit     widget.Clickable
	btnAnimate widget.Clickable
	btnReset   widget.Clickable
	btnUndo    widget.Clickable
	btnRedo    widget.Clickable

	// Layer toggles
	togWire  widget.Clickable
	togCp    widget.Clickable
	togRCS   widget.Clickable
	togXRay  widget.Clickable
	togMach  widget.Clickable
	togSlice widget.Clickable
	togDark  widget.Clickable

	// Moving sliders & Linkable Control Mixer state
	slFlap    widget.Float
	slAil     widget.Float
	slElev    widget.Float
	slRud     widget.Float
	slBay     widget.Float
	slGear    widget.Float
	slCanopy  widget.Float
	slTVC     widget.Float
	mixerDeck MixerDeckState
}

// NewIDEStructurePanel creates the Right-Top structure/layers/moving/history panel.
func NewIDEStructurePanel(ctrl *app.Controller) *IDEStructurePanel {
	return &IDEStructurePanel{ctrl: ctrl}
}

func (p *IDEStructurePanel) ID() dock.PanelID { return "ide_structure" }

func (p *IDEStructurePanel) Title() string { return "Layers & Rig" }

func (p *IDEStructurePanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	p.list.Axis = layout.Vertical
	hdrTitle := "Display Layers"
	switch p.activeTab {
	case 1:
		hdrTitle = "Moving Parts"
	case 2:
		hdrTitle = "Edit History"
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			var extra layout.Widget
			if p.activeTab == 1 {
				animLbl := "Animate"
				if p.ctrl.Animating {
					animLbl = "Stop"
				}
				extra = func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return components.Button(gtx, th, &p.btnAnimate, animLbl, components.ButtonSecondary, components.ButtonCompact, p.ctrl.Animating, func() {
									p.ctrl.Animating = !p.ctrl.Animating
									p.ctrl.MarkDirty(app.DirtySceneGeom | app.DirtyLayout)
								})
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return components.Button(gtx, th, &p.btnReset, "Reset", components.ButtonGhost, components.ButtonCompact, false, func() {
								p.ctrl.GearDeploy01 = 0
								p.ctrl.FlapDeg = 0
								p.ctrl.AileronDeg = 0
								p.ctrl.ElevatorDeg = 0
								p.ctrl.RudderDeg = 0
								p.ctrl.BayDoorDeg = 0
								p.ctrl.CanopyDeg = 0
								p.ctrl.TVCPitchDeg = 0
								p.ctrl.Animating = false
								p.ctrl.RebuildScene()
							})
						}),
					)
				}
			}
			return components.DockHeader(gtx, th, hdrTitle, extra)
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			paint.FillShape(gtx.Ops, th.Pal.BgPanel, clip.Rect{Max: gtx.Constraints.Max}.Op())
			switch p.activeTab {
			case 1:
				return p.layoutMoving(gtx, th)
			case 2:
				return p.layoutHistory(gtx, th)
			default:
				return p.layoutLayers(gtx, th)
			}
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.BottomTabStrip(gtx, th, []string{"Layers", "Moving", "History"}, p.activeTab, p.tabClicks[:], func(idx int) {
				p.activeTab = idx
				p.ctrl.MarkDirty(app.DirtyLayout)
			})
		}),
	)
}
