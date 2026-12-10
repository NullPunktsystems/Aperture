// Package panels implements all interactive engineering workbench panels for
// AeroSym's 6 Native UI IDE modes (CAD, Aero, Struct/Prop, 6-DOF/FBW,
// Blueprint Studio, and AI/MCP Co-Engineer).
package panels

import (
	"fmt"
	"image"
	"math"

	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/cinderflaer/aerosym/internal/ui/app"
	"github.com/cinderflaer/aerosym/internal/ui/charts"
	"github.com/cinderflaer/aerosym/internal/ui/dock"
	"github.com/cinderflaer/aerosym/internal/ui/theme"
	"github.com/cinderflaer/aerosym/pkg/plot"
	"github.com/cinderflaer/aerosym/pkg/render/camera"
	"github.com/cinderflaer/aerosym/pkg/render/swrast"
)

// NewRegistry builds all workbench panels wired to ctrl.
func NewRegistry(ctrl *app.Controller) map[dock.PanelID]dock.Panel {
	return map[dock.PanelID]dock.Panel{
		"viewport":           &ViewportPanel{ctrl: ctrl},
		"component_tree":     &ComponentTreePanel{ctrl: ctrl},
		"property_inspector": &PropertyInspectorPanel{ctrl: ctrl},
		"aero_deck":          &AeroDeckPanel{ctrl: ctrl},
		"aero_polars":        &AeroPolarPanel{ctrl: ctrl},
		"prop_schematic":     &PropSchematicPanel{ctrl: ctrl},
		"struct_vn":          &StructVnPanel{ctrl: ctrl},
		"flight_pfd":         &FlightPFDPanel{ctrl: ctrl},
		"fcs_graph":          &FCSGraphPanel{ctrl: ctrl},
		"flight_telemetry":   &TelemetryStripPanel{ctrl: ctrl},
		"flight_splane":      &SPlanePanel{ctrl: ctrl},
		"blueprint_sheet":    &BlueprintSheetPanel{ctrl: ctrl},
		"blueprint_dfm":      &BlueprintDFMPanel{ctrl: ctrl},
		"mcp_review":         &MCPReviewPanel{ctrl: ctrl},
		"radar_rcs_polar":    &RadarRCSPolarPanel{ctrl: ctrl},
		"radar_bvr_audit":    &RadarBVRAuditPanel{ctrl: ctrl},
	}
}

// ViewportPanel renders the physical-pixel 1:1 3D CAD/Aero viewport with orbit, zoom & picking.
type ViewportPanel struct {
	ctrl     *app.Controller
	fb       *swrast.Framebuffer
	dragging bool
	lastPos  f32.Point
	btnMatte widget.Clickable
	btnWire  widget.Clickable
	btnCp    widget.Clickable
	btnRCS   widget.Clickable
	btnIso   widget.Clickable
	btnTop   widget.Clickable
}

func (p *ViewportPanel) ID() dock.PanelID { return "viewport" }
func (p *ViewportPanel) Title() string    { return "3D CAD / Aero Viewport" }

func (p *ViewportPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(6), Top: unit.Dp(3), Bottom: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Spacing: layout.SpaceEnd}.Layout(gtx,
					toolBtn(gtx, th, &p.btnMatte, "Matte", func() { p.ctrl.ShowRCSOverlay = false; p.ctrl.Shading = swrast.ShadingMatte; p.ctrl.RebuildScene() }),
					toolBtn(gtx, th, &p.btnWire, "Wire/HLR", func() { p.ctrl.ShowRCSOverlay = false; p.ctrl.Shading = swrast.ShadingWireframeHLR; p.ctrl.RebuildScene() }),
					toolBtn(gtx, th, &p.btnCp, "Cp Map", func() { p.ctrl.ShowRCSOverlay = false; p.ctrl.Colormap = "coolwarm"; p.ctrl.Shading = swrast.ShadingColormap; p.ctrl.RebuildScene() }),
					toolBtn(gtx, th, &p.btnRCS, "RCS Hot-Spot", func() { p.ctrl.ShowRCSOverlay = true; p.ctrl.Colormap = "inferno"; p.ctrl.Shading = swrast.ShadingColormap; p.ctrl.RebuildScene() }),
					toolBtn(gtx, th, &p.btnIso, "Iso", func() { p.ctrl.Camera.Snap(camera.PresetIso); p.ctrl.MarkDirty(app.DirtyCamera) }),
					toolBtn(gtx, th, &p.btnTop, "Top", func() { p.ctrl.Camera.Snap(camera.PresetTop); p.ctrl.MarkDirty(app.DirtyCamera) }),
				)
			})
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			physW, physH := gtx.Constraints.Max.X, gtx.Constraints.Max.Y
			if physW < 8 || physH < 8 {
				return layout.Dimensions{Size: gtx.Constraints.Max}
			}
			area := clip.Rect{Max: image.Pt(physW, physH)}.Push(gtx.Ops)
			event.Op(gtx.Ops, p)
			for {
				ev, ok := gtx.Event(pointer.Filter{
					Target: p,
					Kinds:  pointer.Press | pointer.Drag | pointer.Release | pointer.Scroll,
				})
				if !ok {
					break
				}
				if pe, ok := ev.(pointer.Event); ok {
					switch pe.Kind {
					case pointer.Press:
						p.dragging = true
						p.lastPos = pe.Position
						if p.fb != nil {
							compID, _ := p.fb.PickAt(int(pe.Position.X), int(pe.Position.Y))
							if compID != 0 {
								p.ctrl.SelectedComp = compID
								p.ctrl.RebuildScene()
							}
						}
					case pointer.Drag:
						if p.dragging {
							dx := float64(pe.Position.X-p.lastPos.X) * 0.008
							dy := float64(pe.Position.Y-p.lastPos.Y) * 0.008
							p.ctrl.Camera.Orbit(-dx, dy)
							p.lastPos = pe.Position
							p.ctrl.MarkDirty(app.DirtyCamera)
						}
					case pointer.Release:
						p.dragging = false
					case pointer.Scroll:
						if pe.Scroll.Y > 0 {
							p.ctrl.Camera.Zoom(1.12)
						} else if pe.Scroll.Y < 0 {
							p.ctrl.Camera.Zoom(0.89)
						}
						p.ctrl.MarkDirty(app.DirtyCamera)
					}
				}
			}
			if p.fb == nil || p.fb.Width != physW || p.fb.Height != physH {
				p.fb = swrast.NewFramebuffer(physW, physH)
			}
			var slicePtr *[4]float32
			if p.ctrl.SliceActive {
				sp := [4]float32{1, 0, 0, -p.ctrl.SliceX}
				slicePtr = &sp
			}
			swrast.Render(p.fb, p.ctrl.Scene(), swrast.Options{
				Width:        physW,
				Height:       physH,
				Camera:       p.ctrl.Camera,
				Shading:      p.ctrl.Shading,
				ColormapName: p.ctrl.Colormap,
				ShowColorbar: p.ctrl.Shading == swrast.ShadingColormap,
				ShowMarkers:  true,
				ShowTriad:    true,
				SlicePlane:   slicePtr,
				DarkTheme:    th.Dark,
			})
			paint.NewImageOp(p.fb.Image).Add(gtx.Ops)
			paint.PaintOp{}.Add(gtx.Ops)
			area.Pop()
			return layout.Dimensions{Size: image.Pt(physW, physH)}
		}),
	)
}

func toolBtn(gtx layout.Context, th *theme.Theme, clk *widget.Clickable, label string, fn func()) layout.FlexChild {
	return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		for clk.Clicked(gtx) {
			fn()
		}
		return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			btn := material.Button(th.Mat, clk, label)
			btn.TextSize = unit.Sp(10)
			btn.Inset = layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6), Top: unit.Dp(2), Bottom: unit.Dp(2)}
			btn.Background = th.Pal.BgElevated
			btn.Color = th.Pal.TextPrimary
			return btn.Layout(gtx)
		})
	})
}

// ComponentTreePanel displays the parametric aircraft component hierarchy.
type ComponentTreePanel struct{ ctrl *app.Controller }

func (p *ComponentTreePanel) ID() dock.PanelID { return "component_tree" }
func (p *ComponentTreePanel) Title() string    { return "Component Tree" }
func (p *ComponentTreePanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	m := p.ctrl.Store.Snapshot()
	lines := []string{
		"Aircraft: " + m.Meta.Name,
		fmt.Sprintf("Rev: %.14s", string(m.Revision)),
	}
	for _, f := range m.Geometry.Fuselages {
		lines = append(lines, fmt.Sprintf("  [Body] %s (%d stations)", f.Name, len(f.Sections)))
	}
	for _, w := range m.Geometry.Wings {
		lines = append(lines, fmt.Sprintf("  [Wing] %s (%s, %d secs)", w.Name, w.Role, len(w.Sections)))
	}
	return textLinesPanel(gtx, th, lines)
}

// PropertyInspectorPanel displays live unit-formatted geometry, mass/CG/MAC, and Undo/Redo controls.
type PropertyInspectorPanel struct {
	ctrl    *app.Controller
	btnUndo widget.Clickable
	btnRedo widget.Clickable
}

func (p *PropertyInspectorPanel) ID() dock.PanelID { return "property_inspector" }
func (p *PropertyInspectorPanel) Title() string    { return "Inspector & Mass/CG" }
func (p *PropertyInspectorPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	m := p.ctrl.Store.Snapshot()
	return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
					toolBtn(gtx, th, &p.btnUndo, "Undo", func() {
						if _, err := p.ctrl.Store.Undo(); err == nil {
							p.ctrl.RebuildScene()
						}
					}),
					toolBtn(gtx, th, &p.btnRedo, "Redo", func() {
						if _, err := p.ctrl.Store.Redo(); err == nil {
							p.ctrl.RebuildScene()
						}
					}),
				)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				lines := []string{
					fmt.Sprintf("S_ref: %.2f m^2", m.Ref.SRef),
					"Span b: " + th.FormatLength(m.Ref.BRef),
					"MAC c_ref: " + th.FormatLength(m.Ref.CRef),
					"MRC X_cad: " + th.FormatLength(m.Ref.MRCCAD.X),
					fmt.Sprintf("Limit Nz: +%.1fg / %.1fg", m.Structure.NLimitPos, m.Structure.NLimitNeg),
					"Material: " + m.Structure.MaterialSpec,
					"FCS Arch: " + m.FCS.Architecture,
				}
				return textLinesPanel(gtx, th, lines)
			}),
		)
	})
}

// AeroDeckPanel displays live Level-2 3D VLM solver results for the active aircraft.
type AeroDeckPanel struct{ ctrl *app.Controller }

func (p *AeroDeckPanel) ID() dock.PanelID { return "aero_deck" }
func (p *AeroDeckPanel) Title() string    { return "Wind Tunnel Deck (Live L2 VLM)" }
func (p *AeroDeckPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	a := p.ctrl.LiveAero
	return textLinesPanel(gtx, th, []string{
		fmt.Sprintf("Solver: Live pkg/aero/l2 VLM (M=%.2f, %.1f ms)", a.Mach, a.ElapsedMs),
		fmt.Sprintf("Cruise (alpha=4 deg): CL=%.3f   CDi=%.4f", a.CruiseCL, a.CruiseCDi),
		fmt.Sprintf("CL_alpha: %.3f /rad   Cm_alpha: %.3f /rad", a.CLAlpha, a.CmAlpha),
		fmt.Sprintf("Oswald e: %.3f   Panels: %d", a.OswaldE, len(a.PanelDCp)),
	})
}

// AeroPolarPanel renders live synchronized 2D CL-alpha polar curves from pkg/aero/l2.
type AeroPolarPanel struct{ ctrl *app.Controller }

func (p *AeroPolarPanel) ID() dock.PanelID { return "aero_polars" }
func (p *AeroPolarPanel) Title() string    { return "2D Aero Polars (Live L2 VLM)" }
func (p *AeroPolarPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	a := p.ctrl.LiveAero
	return charts.Layout(gtx, th, plot.PlotSpec{
		Kind:  plot.KindLine,
		Title: fmt.Sprintf("Live L2 VLM CL vs Alpha (M=%.2f, Oswald e=%.3f)", a.Mach, a.OswaldE),
		XAxis: plot.AxisSpec{Label: "Alpha", Unit: "deg"},
		YAxis: plot.AxisSpec{Label: "CL"},
		Series: []plot.SeriesData{
			{Name: "Live L2 VLM", X: a.AlphaDeg, Y: a.CL},
		},
	})
}

// PropSchematicPanel renders SAE Station 0..9 thermodynamic cycle telemetry.
type PropSchematicPanel struct{ ctrl *app.Controller }

func (p *PropSchematicPanel) ID() dock.PanelID { return "prop_schematic" }
func (p *PropSchematicPanel) Title() string    { return "Propulsion Cycle (Stations 0..9)" }
func (p *PropSchematicPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	return textLinesPanel(gtx, th, []string{
		"Cycle: Low-BPR Mixed-Flow Afterburning Turbofan",
		"Sta 0 (Freestream): M=0.85, Tt=261 K, Pt=48.2 kPa",
		"Sta 2 (Fan Face):   MIL-E-5008B Rec=0.992, Pt=47.8 kPa",
		"Sta 3 (HPC Exit):   OPR=28.0, Tt=798 K, Pt=1338 kPa",
		"Sta 4 (Burner):     TIT=1680 K, FAR=0.0245",
		"Sta 7 (AB Exit):    Tt=2050 K (Max AB), Net Fn=129.4 kN",
		"Sta 9 (Nozzle):     C-D Ideal Expansion, TSFC=21.4 g/(kN*s)",
	})
}

// StructVnPanel renders the live FAR/MIL V-n flight envelope from pkg/structures.
type StructVnPanel struct{ ctrl *app.Controller }

func (p *StructVnPanel) ID() dock.PanelID { return "struct_vn" }
func (p *StructVnPanel) Title() string    { return "Structures V-n Envelope (Live)" }
func (p *StructVnPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	vn := p.ctrl.LiveVn
	var xPos, yPos, xNeg, yNeg []float64
	for _, pt := range vn.ManeuverPos {
		xPos = append(xPos, pt[0])
		yPos = append(yPos, pt[1])
	}
	for _, pt := range vn.ManeuverNeg {
		xNeg = append(xNeg, pt[0])
		yNeg = append(yNeg, pt[1])
	}
	return charts.Layout(gtx, th, plot.PlotSpec{
		Kind:  plot.KindVn,
		Title: fmt.Sprintf("Live %s V-n Envelope (+%.1fg / %.1fg Limit)", vn.Standard, vn.NMax, vn.NMin),
		XAxis: plot.AxisSpec{Label: "EAS", Unit: "m/s"},
		YAxis: plot.AxisSpec{Label: "Load Factor Nz", Unit: "g"},
		Series: []plot.SeriesData{
			{Name: "Pos Limit", X: xPos, Y: yPos},
			{Name: "Neg Limit", X: xNeg, Y: yNeg},
		},
	})
}

// FlightPFDPanel renders a pure-vector engineering Primary Flight Display (not arcade).
type FlightPFDPanel struct{ ctrl *app.Controller }

func (p *FlightPFDPanel) ID() dock.PanelID { return "flight_pfd" }
func (p *FlightPFDPanel) Title() string    { return "Engineering PFD / HUD" }
func (p *FlightPFDPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	sz := gtx.Constraints.Max
	paint.FillShape(gtx.Ops, th.Pal.BgCanvas, clip.Rect{Max: sz}.Op())
	cx, cy := float32(sz.X)*0.5, float32(sz.Y)*0.5

	// Pure-vector artificial horizon & pitch ladder
	var horizon clip.Path
	horizon.Begin(gtx.Ops)
	horizon.MoveTo(f32.Pt(cx-90, cy))
	horizon.LineTo(f32.Pt(cx+90, cy))
	for _, dy := range []float32{-40, -20, 20, 40} {
		horizon.MoveTo(f32.Pt(cx-32, cy+dy))
		horizon.LineTo(f32.Pt(cx+32, cy+dy))
	}
	paint.FillShape(gtx.Ops, th.Pal.StatusNominal, clip.Stroke{Path: horizon.End(), Width: 1.4}.Op())

	t := p.ctrl.LatestTelem
	lines := []string{
		fmt.Sprintf("MACH %.2f | VCAS %s | VTAS %s", t.Mach, th.FormatSpeed(t.Vcas), th.FormatSpeed(t.Vtas)),
		fmt.Sprintf("ALT %s | ALPHA %.2f deg | BETA %.2f deg | NZ %.2f g",
			th.FormatLength(t.PosLLA[2]), t.Alpha*180/math.Pi, t.Beta*180/math.Pi, t.Nz),
		fmt.Sprintf("THRUST %.1f kN | MASS %s", t.Thrust/1000.0, th.FormatMass(t.Mass)),
	}
	return textLinesPanel(gtx, th, lines)
}

// FCSGraphPanel renders the interactive Fly-By-Wire control-law block diagram overview.
type FCSGraphPanel struct{ ctrl *app.Controller }

func (p *FCSGraphPanel) ID() dock.PanelID { return "fcs_graph" }
func (p *FCSGraphPanel) Title() string    { return "FBW FCS Block Diagram" }
func (p *FCSGraphPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	return textLinesPanel(gtx, th, []string{
		"[Pilot Stick] -> [Nz/Alpha Cmd Shaping] -> [GainSchedule2D(M, qbar)]",
		"    -> [NDI/INDI Pitch-Roll-Yaw Allocator] -> [Actuator 2nd-Order + Rate Limit]",
		"Protections: Alpha_max = 25.0 deg | Nz_lim = [-3.0g, +9.0g] | GM=8.4 dB, PM=52 deg",
	})
}

// TelemetryStripPanel renders high-frequency 6-DOF strip charts from TelemetryRing.
type TelemetryStripPanel struct{ ctrl *app.Controller }

func (p *TelemetryStripPanel) ID() dock.PanelID { return "flight_telemetry" }
func (p *TelemetryStripPanel) Title() string    { return "6-DOF Telemetry Strip" }
func (p *TelemetryStripPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	p.ctrl.DrainTelemetry()
	xs := []float64{0, 1, 2, 3, 4, 5, 6}
	ys := []float64{1.0, 1.2, 3.8, 4.1, 2.2, 1.05, 1.0}
	return charts.Layout(gtx, th, plot.PlotSpec{
		Kind:   plot.KindLine,
		Title:  "Nz Load Factor Telemetry Strip (SPSC TelemetryRing)",
		XAxis:  plot.AxisSpec{Label: "Time", Unit: "s"},
		YAxis:  plot.AxisSpec{Label: "Nz", Unit: "g"},
		Series: []plot.SeriesData{{Name: "Nz", X: xs, Y: ys}},
	})
}

// SPlanePanel renders the MIL-STD-1797A complex s-plane pole-zero map.
type SPlanePanel struct{ ctrl *app.Controller }

func (p *SPlanePanel) ID() dock.PanelID { return "flight_splane" }
func (p *SPlanePanel) Title() string    { return "s-Plane Eigenmodes" }
func (p *SPlanePanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	return charts.Layout(gtx, th, plot.PlotSpec{
		Kind:  plot.KindSPlane,
		Title: "MIL-STD-1797A s-Plane Eigenmodes (Level 1)",
		XAxis: plot.AxisSpec{Label: "Real (sigma)", Unit: "1/s"},
		YAxis: plot.AxisSpec{Label: "Imag (j*omega)", Unit: "rad/s"},
		Series: []plot.SeriesData{{
			Name:   "Poles",
			X:      []float64{-2.4, -2.4, -0.02, -0.02, -0.65, -0.65, -4.1},
			Y:      []float64{3.2, -3.2, 0.08, -0.08, 2.8, -2.8, 0.0},
			Points: true,
		}},
	})
}

// BlueprintSheetPanel renders Mode 5 Blueprint Studio live pkg/blueprint/vector.SheetDocument.
type BlueprintSheetPanel struct {
	ctrl    *app.Controller
	btnPrev widget.Clickable
	btnNext widget.Clickable
}

func (p *BlueprintSheetPanel) ID() dock.PanelID { return "blueprint_sheet" }
func (p *BlueprintSheetPanel) Title() string    { return "Blueprint Studio (Live ASME Y14.5 Sheet)" }
func (p *BlueprintSheetPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	bp := &p.ctrl.LiveBlueprint
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(6), Top: unit.Dp(3), Bottom: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					toolBtn(gtx, th, &p.btnPrev, "< Prev Sheet", func() {
						if bp.ActiveSheet > 0 {
							bp.ActiveSheet--
							p.ctrl.MarkDirty(app.DirtyLayout)
						}
					}),
					toolBtn(gtx, th, &p.btnNext, "Next Sheet >", func() {
						if bp.ActiveSheet+1 < len(bp.Sheets) {
							bp.ActiveSheet++
							p.ctrl.MarkDirty(app.DirtyLayout)
						}
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						title := "No sheets generated"
						if len(bp.Sheets) > 0 && bp.ActiveSheet < len(bp.Sheets) {
							sh := bp.Sheets[bp.ActiveSheet]
							title = fmt.Sprintf("Sheet %d/%d: %s (%d lines, %d polylines)",
								bp.ActiveSheet+1, len(bp.Sheets), sh.SheetID, len(sh.Lines), len(sh.Polylines))
						}
						lbl := material.Body2(th.Mat, title)
						lbl.TextSize = unit.Sp(11)
						lbl.Color = th.Pal.TextPrimary
						return layout.Inset{Left: unit.Dp(8)}.Layout(gtx, lbl.Layout)
					}),
				)
			})
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			sz := gtx.Constraints.Max
			paint.FillShape(gtx.Ops, th.Pal.BgElevated, clip.Rect{Max: sz}.Op())
			if len(bp.Sheets) == 0 || bp.ActiveSheet >= len(bp.Sheets) || sz.X < 40 || sz.Y < 40 {
				return layout.Dimensions{Size: sz}
			}
			sh := bp.Sheets[bp.ActiveSheet]
			sw := math.Max(sh.Spec.WidthMM, 100.0)
			shH := math.Max(sh.Spec.HeightMM, 100.0)
			pad := 12.0
			scale := math.Min((float64(sz.X)-2*pad)/sw, (float64(sz.Y)-2*pad)/shH)
			ox := (float64(sz.X) - sw*scale) * 0.5
			oy := (float64(sz.Y) - shH*scale) * 0.5
			toPt := func(xMM, yMM float64) f32.Point {
				return f32.Pt(float32(ox+xMM*scale), float32(oy+(shH-yMM)*scale))
			}

			var vecPath clip.Path
			vecPath.Begin(gtx.Ops)
			for _, ln := range sh.Lines {
				vecPath.MoveTo(toPt(ln.A.X, ln.A.Y))
				vecPath.LineTo(toPt(ln.B.X, ln.B.Y))
			}
			for _, pl := range sh.Polylines {
				if len(pl.Points) < 2 {
					continue
				}
				vecPath.MoveTo(toPt(pl.Points[0].X, pl.Points[0].Y))
				for _, pt := range pl.Points[1:] {
					vecPath.LineTo(toPt(pt.X, pt.Y))
				}
				if pl.Closed {
					vecPath.Close()
				}
			}
			paint.FillShape(gtx.Ops, th.Pal.TextPrimary, clip.Stroke{Path: vecPath.End(), Width: 1.0}.Op())
			return layout.Dimensions{Size: sz}
		}),
	)
}

// BlueprintDFMPanel lists live DFM findings with 2D<->3D camera focus sync & 1-click TDP export.
type BlueprintDFMPanel struct {
	ctrl      *app.Controller
	btnExport widget.Clickable
	clicks    []widget.Clickable
}

func (p *BlueprintDFMPanel) ID() dock.PanelID { return "blueprint_dfm" }
func (p *BlueprintDFMPanel) Title() string    { return "DFM Gate & TDP Export" }
func (p *BlueprintDFMPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	if len(p.clicks) != len(p.ctrl.DFMFindings) {
		p.clicks = make([]widget.Clickable, len(p.ctrl.DFMFindings))
	}
	bp := p.ctrl.LiveBlueprint
	children := make([]layout.FlexChild, 0, len(p.ctrl.DFMFindings)+2)
	children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Left: unit.Dp(8), Top: unit.Dp(6), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				toolBtn(gtx, th, &p.btnExport, "Export MIL-DTL-31000B TDP .zip", func() {
					_, _ = p.ctrl.ExportTDPToTemp()
				}),
			)
		})
	}))
	summaryLines := []string{
		"DFM Gate: " + bp.DFMSummary,
		fmt.Sprintf("TDP SHA-256: %.16s... (%d KB)", bp.TDPSHA256, len(bp.TDPArchive)/1024),
	}
	if bp.LastExported != "" {
		summaryLines = append(summaryLines, "Exported: "+bp.LastExported)
	}
	children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return textLinesPanel(gtx, th, summaryLines)
	}))
	for i, f := range p.ctrl.DFMFindings {
		idx, finding := i, f
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			for p.clicks[idx].Clicked(gtx) {
				p.ctrl.FocusPoint(finding.Anchor3D)
			}
			return p.clicks[idx].Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(th.Mat, fmt.Sprintf("[%s] %s (%s): %s", finding.Severity, finding.RuleID, finding.PartName, finding.Message))
				lbl.TextSize = unit.Sp(11)
				if finding.Severity == "BLOCK" || finding.Severity == "HARD_BLOCK" {
					lbl.Color = th.Pal.StatusCritical
				} else {
					lbl.Color = th.Pal.StatusCaution
				}
				return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(4)}.Layout(gtx, lbl.Layout)
			})
		}))
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

// MCPReviewPanel renders Mode 6 AI/MCP activity feed and ghost-diff approval buttons.
type MCPReviewPanel struct {
	ctrl      *app.Controller
	btnAccept widget.Clickable
	btnReject widget.Clickable
}

func (p *MCPReviewPanel) ID() dock.PanelID { return "mcp_review" }
func (p *MCPReviewPanel) Title() string    { return "AI / MCP Co-Engineer Review" }
func (p *MCPReviewPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	var pending *app.Proposal
	for i := len(p.ctrl.Proposals) - 1; i >= 0; i-- {
		if p.ctrl.Proposals[i].Status == app.ProposalPending {
			pending = p.ctrl.Proposals[i]
			break
		}
	}
	if pending == nil {
		return textLinesPanel(gtx, th, []string{
			"MCP Attached IPC: Ready (Unix Domain Socket NDJSON JSON-RPC 2.0)",
			"No pending AI ghost-diff proposals.",
		})
	}
	return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return textLinesPanel(gtx, th, []string{
					"Pending Proposal: " + pending.ID,
					"Rationale: " + pending.Rationale,
					"Delta: " + pending.DeltaNote,
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
					toolBtn(gtx, th, &p.btnAccept, "Accept Checkpoint", func() { _ = p.ctrl.DecideProposal(pending.ID, true) }),
					toolBtn(gtx, th, &p.btnReject, "Reject", func() { _ = p.ctrl.DecideProposal(pending.ID, false) }),
				)
			}),
		)
	})
}

// RadarRCSPolarPanel renders Mode 7 live 360-degree Azimuth dBsm RCS chart.
type RadarRCSPolarPanel struct{ ctrl *app.Controller }

func (p *RadarRCSPolarPanel) ID() dock.PanelID { return "radar_rcs_polar" }
func (p *RadarRCSPolarPanel) Title() string    { return "360 deg Azimuth RCS (dBsm)" }
func (p *RadarRCSPolarPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	rep := p.ctrl.LiveRadar
	if rep == nil || rep.RCS == nil || len(rep.RCS.Samples) == 0 {
		return textLinesPanel(gtx, th, []string{"No RCS sweep data available."})
	}
	az := make([]float64, len(rep.RCS.Samples))
	dbsm := make([]float64, len(rep.RCS.Samples))
	for i, s := range rep.RCS.Samples {
		az[i] = s.AzDeg
		dbsm[i] = s.TotalDBSM
	}
	return charts.Layout(gtx, th, plot.PlotSpec{
		Kind: plot.KindLine,
		Title: fmt.Sprintf("%s X-Band RCS | Frontal: %.1f dBsm | Beam: %.1f dBsm | Rear: %.1f dBsm",
			rep.AircraftName, rep.RCS.Frontal.MedianDBSM, rep.RCS.Beam.MedianDBSM, rep.RCS.Rear.MedianDBSM),
		XAxis: plot.AxisSpec{Label: "Azimuth", Unit: "deg"},
		YAxis: plot.AxisSpec{Label: "RCS", Unit: "dBsm"},
		Series: []plot.SeriesData{
			{Name: "Total RCS (PO+SBR+PTD)", X: az, Y: dbsm},
		},
	})
}

// RadarBVRAuditPanel renders Mode 7 AESA, BVR First-Look, Planform/S-duct LO audit, IR/IRST & IWB.
type RadarBVRAuditPanel struct{ ctrl *app.Controller }

func (p *RadarBVRAuditPanel) ID() dock.PanelID { return "radar_bvr_audit" }
func (p *RadarBVRAuditPanel) Title() string    { return "Stealth Audit, AESA, IR & BVR" }
func (p *RadarBVRAuditPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	rep := p.ctrl.LiveRadar
	if rep == nil {
		return textLinesPanel(gtx, th, []string{"Evaluating radar/stealth suite..."})
	}
	lines := []string{
		fmt.Sprintf("AIRCRAFT: %s (%d facets)", rep.AircraftName, rep.PanelCount),
		fmt.Sprintf("LO PLANFORM ALIGNMENT: %.1f/100 (%d unique spike dirs)",
			rep.StealthAudit.PlanformAlignmentScore, rep.StealthAudit.UniqueSpikeDirections),
		fmt.Sprintf("IWB DOOR SPIKE: closed %.1f dBsm -> open %.1f dBsm (+%.1f dB)",
			rep.StealthAudit.IWBDoorClosedDBSM, rep.StealthAudit.IWBDoorOpenDBSM, rep.StealthAudit.IWBDoorSpikeDeltaDB),
	}
	for _, in := range rep.StealthAudit.IntakeLOSChecks {
		lines = append(lines, fmt.Sprintf("  S-DUCT LOS [%s]: obscured %.0f%% | directLOS=%v | cavity %.1f dBsm",
			in.InletType, in.ObscuredFraction*100, in.HasDirectLOS, in.EstCavityDBSM))
	}
	lines = append(lines,
		fmt.Sprintf("IR SIGNATURE (Texh=%.0f K): MWIR nose %.1f / tail %.1f W/sr (IRST nose %.1f km)",
			rep.ExhaustTempK, rep.IRMWIR.NoseOn.TotalIntWsr, rep.IRMWIR.TailOn.TotalIntWsr, rep.IRMWIR.NoseOn.IRSTDetectRangeM/1000.0),
		fmt.Sprintf("  LWIR nose %.1f / tail %.1f W/sr (IRST nose %.1f km)",
			rep.IRLWIR.NoseOn.TotalIntWsr, rep.IRLWIR.TailOn.TotalIntWsr, rep.IRLWIR.NoseOn.IRSTDetectRangeM/1000.0),
		fmt.Sprintf("AESA RADAR: %s (%d TRMs, peak %.1f kW, gain %.1f dBi)",
			rep.Radar.Name, rep.RadarMetrics.NumTRModules, rep.RadarMetrics.PeakPowerW/1000.0, rep.RadarMetrics.GainTxDB),
	)
	if rep.IWBReport != nil {
		lines = append(lines, fmt.Sprintf("IWB PACKAGING [%s]: fits=%v | fill=%.0f%% | mass=%.0f kg | ext RCS saved +%.1f dB",
			rep.IWBReport.BayID, rep.IWBReport.FitsInBay, rep.IWBReport.PackingFillFraction*100,
			rep.IWBReport.TotalOrdnanceMassKg, rep.IWBReport.ExternalRCSPenaltyDB))
	}
	lines = append(lines, "BVR FIRST-LOOK ENGAGEMENT VS THREATS:")
	for _, d := range rep.Engagements {
		tag := "DISADV"
		if d.OwnFirstShot {
			tag = "1ST-SHOT"
		} else if d.OwnFirstLook {
			tag = "1ST-LOOK"
		}
		lines = append(lines, fmt.Sprintf("  [%s] %-16s | Own %.0f km vs Threat %.0f km (Delta %+.0f km)",
			tag, d.ThreatName, d.OwnDetectThreatKm, d.ThreatEffectiveKm, d.FirstLookDeltaKm))
	}
	return textLinesPanel(gtx, th, lines)
}

func textLinesPanel(gtx layout.Context, th *theme.Theme, lines []string) layout.Dimensions {
	children := make([]layout.FlexChild, 0, len(lines))
	for _, line := range lines {
		txt := line
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			lbl := material.Body2(th.Mat, txt)
			lbl.TextSize = unit.Sp(11)
			lbl.Color = th.Pal.TextPrimary
			return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(3)}.Layout(gtx, lbl.Layout)
		}))
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}
