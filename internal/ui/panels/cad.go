package panels

import (
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/santokki/widget"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

// PropertyInspectorPanel is the modern card-based right inspector with full-width
// segmented tabs: [Shape | Airfoil | Moving | Paint] (or [Parts | Shape | Airfoil | Moving | Paint]
// in responsive compact 2-column mode < 1240dp).
type PropertyInspectorPanel struct {
	ctrl          *app.Controller
	tab           int // 0=Shape, 1=Airfoil, 2=Moving, 3=Paint, -1=Parts (compact mode only)
	tabClicks     [4]widget.Clickable
	compactClicks [5]widget.Clickable
	list          widget.List

	// Shape sliders (Wing & Fuselage)
	slSpan      widget.Float
	slRootC     widget.Float
	slTipC      widget.Float
	slSweep     widget.Float
	slDih       widget.Float
	slTwist     widget.Float
	slOrigX     widget.Float
	slOrigZ     widget.Float
	slFusLen    widget.Float
	slFusRad    widget.Float
	slWallMM    widget.Float
	slRotX      widget.Float
	slRotY      widget.Float
	slRotZ      widget.Float
	resetRotBtn widget.Clickable
	wSymBtn     widget.Clickable
	btnAddSec   widget.Clickable

	// Airfoil tab
	afPresetClicks []widget.Clickable
	slAfThick      widget.Float
	slAfCamber     widget.Float
	afThickPct     float64
	afCamberPct    float64

	// Moving tab (Kinematics rig sliders)
	btnAnimate  widget.Clickable
	btnResetRig widget.Clickable
	slGear      widget.Float
	slFlap      widget.Float
	slAil       widget.Float
	slElev      widget.Float
	slRud       widget.Float
	slBay       widget.Float
	slCanopy    widget.Float
	slTVC       widget.Float

	// Paint tab
	presetClicks [6]widget.Clickable
	matFusBtn    widget.Clickable
	matWingBtn   widget.Clickable
	matTailBtn   widget.Clickable
	decalClicks  [5]widget.Clickable
	btnClrDecals widget.Clickable
}

func (p *PropertyInspectorPanel) ID() dock.PanelID { return "property_inspector" }

func (p *PropertyInspectorPanel) Title() string { return "Properties" }

var airfoilPresets = []struct {
	label  string
	spec   model.AirfoilSpec
	thick  float64
	camber float64
}{
	{"NACA 0012", model.AirfoilSpec{Type: "naca4", Code: "0012"}, 12, 0},
	{"NACA 2412", model.AirfoilSpec{Type: "naca4", Code: "2412"}, 12, 2},
	{"NACA 4412", model.AirfoilSpec{Type: "naca4", Code: "4412"}, 12, 4},
	{"NACA 23012", model.AirfoilSpec{Type: "naca5", Code: "23012"}, 12, 1.8},
	{"NACA 23112 (Reflex)", model.AirfoilSpec{Type: "naca5", Code: "23112"}, 12, 1.8},
	{"NACA 24112 (Reflex)", model.AirfoilSpec{Type: "naca5", Code: "24112"}, 12, 2.0},
	{"NACA 64A004", model.AirfoilSpec{Type: "naca6", Code: "64A004"}, 4, 0},
	{"SC(2)-0714", model.AirfoilSpec{Type: "sc2", Code: "SC(2)-0714"}, 14, 2.5},
	{"CST 12%", model.AirfoilSpec{Type: "cst", Code: "CST-12", UpperCST: []float64{0.18, 0.22, 0.16}, LowerCST: []float64{-0.18, -0.14, -0.10}}, 12, 1.2},
	{"Biconvex 4%", model.AirfoilSpec{Type: "biconvex", Code: "04"}, 4, 0},
	{"Diamond 4%", model.AirfoilSpec{Type: "diamond", Code: "04"}, 4, 0},
}

func (p *PropertyInspectorPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	if len(p.afPresetClicks) < len(airfoilPresets) {
		p.afPresetClicks = make([]widget.Clickable, len(airfoilPresets))
	}
	if p.afThickPct == 0 {
		p.afThickPct = 8.0
	}
	if !p.ctrl.CompactModel && p.tab < 0 {
		p.tab = 0
	}
	m := p.ctrl.Store.Snapshot()
	p.list.Axis = layout.Vertical

	return layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10), Top: unit.Dp(10), Bottom: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Bottom: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					if p.ctrl.CompactModel {
						activeIdx := p.tab + 1 // -1->0(Parts), 0->1(Shape), 1->2(Airfoil), 2->3(Moving), 3->4(Paint)
						return components.SegmentedControl(gtx, th, []string{"Parts", "Shape", "Airfoil", "Moving", "Paint"}, activeIdx, p.compactClicks[:], components.SegmentedOpts{FullWidth: true}, func(idx int) {
							p.tab = idx - 1
							p.ctrl.MarkDirty(app.DirtyLayout)
						})
					}
					return components.SegmentedControl(gtx, th, []string{"Shape", "Airfoil", "Moving", "Paint"}, p.tab, p.tabClicks[:], components.SegmentedOpts{FullWidth: true}, func(idx int) {
						p.tab = idx
						p.ctrl.MarkDirty(app.DirtyLayout)
					})
				})
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				var rows []layout.FlexChild
				switch p.tab {
				case 1:
					rows = p.airfoilTabRows(gtx, th, m)
				case 2:
					rows = p.movingTabRows(gtx, th)
				case 3:
					rows = p.paintTabRows(gtx, th)
				default:
					rows = p.shapeTabRows(gtx, th, m)
				}
				return p.list.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
					return layout.Inset{Bottom: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows[i])
					})
				})
			}),
		)
	})
}
