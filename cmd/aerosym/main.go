// Command aerosym launches AeroSym's native industrial aerospace engineering IDE
// built with Go + gioui.org (zero Electron/WebView).
package main

import (
	"flag"
	"fmt"
	"image"
	"log"
	"os"
	"time"

	gioapp "gioui.org/app"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	uiapp "github.com/cinderflaer/aerosym/internal/ui/app"
	"github.com/cinderflaer/aerosym/internal/ui/dock"
	"github.com/cinderflaer/aerosym/internal/ui/ipc"
	"github.com/cinderflaer/aerosym/internal/ui/panels"
	"github.com/cinderflaer/aerosym/internal/ui/theme"
)

func main() {
	sockPath := flag.String("ipc-socket", "", "Unix domain socket path for Live MCP Attached Mode")
	flag.Parse()

	go func() {
		w := new(gioapp.Window)
		w.Option(
			gioapp.Title("AeroSym — Industrial Aerospace Engineering IDE"),
			gioapp.Size(unit.Dp(1440), unit.Dp(900)),
		)
		if err := run(w, *sockPath); err != nil {
			log.Fatal(err)
		}
		os.Exit(0)
	}()
	gioapp.Main()
}

func run(w *gioapp.Window, sockPath string) error {
	ctrl, err := uiapp.NewController(w.Invalidate)
	if err != nil {
		return err
	}
	ipcSrv, err := ipc.Start(ctrl, sockPath)
	if err != nil {
		log.Printf("warning: IPC server disabled: %v", err)
	} else {
		defer ipcSrv.Close()
	}

	th := theme.New()
	registry := panels.NewRegistry(ctrl)
	layouts := map[uiapp.EngineeringMode]*dock.WorkspaceLayout{
		uiapp.ModeCAD:        dock.DefaultLayout("cad"),
		uiapp.ModeAero:       dock.DefaultLayout("aero"),
		uiapp.ModeStructProp: dock.DefaultLayout("struct_prop"),
		uiapp.ModeFlightFBW:  dock.DefaultLayout("flight_fbw"),
		uiapp.ModeBlueprint:    dock.DefaultLayout("blueprint"),
		uiapp.ModeAIMCP:        dock.DefaultLayout("ai_mcp"),
		uiapp.ModeStealthRadar: dock.DefaultLayout("stealth_radar"),
	}

	var modeClicks [7]widget.Clickable
	var refClicks [5]widget.Clickable
	var unitClick, themeClick widget.Clickable
	var ops op.Ops
	var frameID uint64

	for {
		switch e := w.Event().(type) {
		case gioapp.DestroyEvent:
			return e.Err
		case gioapp.FrameEvent:
			start := time.Now()
			gtx := gioapp.NewContext(&ops, e)
			dirty := ctrl.ConsumeDirty()

			paint.FillShape(gtx.Ops, th.Pal.BgPanel, clip.Rect{Max: gtx.Constraints.Max}.Op())
			layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				// Top 30dp Mode Switcher Bar
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					barH := gtx.Dp(unit.Dp(30))
					paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect{Max: image.Pt(gtx.Constraints.Max.X, barH)}.Op())
					modes := []uiapp.EngineeringMode{
						uiapp.ModeCAD, uiapp.ModeAero, uiapp.ModeStructProp,
						uiapp.ModeFlightFBW, uiapp.ModeBlueprint, uiapp.ModeAIMCP,
						uiapp.ModeStealthRadar,
					}
					children := make([]layout.FlexChild, 0, len(modes)+2)
					for i, m := range modes {
						idx, mode := i, m
						children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							for modeClicks[idx].Clicked(gtx) {
								ctrl.Mode = mode
								ctrl.MarkDirty(uiapp.DirtyLayout)
							}
							btn := material.Button(th.Mat, &modeClicks[idx], mode.Label())
							btn.TextSize = unit.Sp(11)
							btn.Inset = layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(4), Bottom: unit.Dp(4)}
							if ctrl.Mode == mode {
								btn.Background = th.Pal.AccentPrimary
							} else {
								btn.Background = th.Pal.BgHeader
								btn.Color = th.Pal.TextSecondary
							}
							return btn.Layout(gtx)
						}))
					}
					children = append(children,
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return layout.Dimensions{} }),
					)
					refs := [5]struct{ id, lbl string }{
						{"ref1_c172", "C172"},
						{"ref2_b747", "B747"},
						{"ref3_f16", "F-16"},
						{"ref4_hale", "HALE"},
						{"5thgen", "5th-Gen"},
					}
					for i, rf := range refs {
						idx, ref := i, rf
						children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							for refClicks[idx].Clicked(gtx) {
								_ = ctrl.LoadReferenceAircraft(ref.id)
							}
							btn := material.Button(th.Mat, &refClicks[idx], ref.lbl)
							btn.TextSize = unit.Sp(10)
							btn.Inset = layout.Inset{Left: unit.Dp(5), Right: unit.Dp(5), Top: unit.Dp(3), Bottom: unit.Dp(3)}
							if ctrl.ActiveRefID == ref.id {
								btn.Background = th.Pal.SelectionCAD
							} else {
								btn.Background = th.Pal.BgElevated
								btn.Color = th.Pal.TextSecondary
							}
							return btn.Layout(gtx)
						}))
					}
					children = append(children,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							for unitClick.Clicked(gtx) {
								th.CycleUnits()
								ctrl.MarkDirty(uiapp.DirtyTheme)
							}
							btn := material.Button(th.Mat, &unitClick, th.Units.String())
							btn.TextSize = unit.Sp(10)
							btn.Background = th.Pal.BgElevated
							btn.Color = th.Pal.TextPrimary
							return btn.Layout(gtx)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							for themeClick.Clicked(gtx) {
								th.ToggleTheme()
								ctrl.MarkDirty(uiapp.DirtyTheme)
							}
							lbl := "Dark"
							if !th.Dark {
								lbl = "Light"
							}
							btn := material.Button(th.Mat, &themeClick, lbl)
							btn.TextSize = unit.Sp(10)
							btn.Background = th.Pal.BgElevated
							btn.Color = th.Pal.TextPrimary
							return btn.Layout(gtx)
						}),
					)
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, children...)
				}),
				// Center Binary-Tree Dock Workspace
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return layouts[ctrl.Mode].Root.Layout(gtx, th, registry)
				}),
				// Bottom 22dp Engineering Status Bar
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					barH := gtx.Dp(unit.Dp(22))
					paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect{Max: image.Pt(gtx.Constraints.Max.X, barH)}.Op())
					fm := ctrl.LastMetrics()
					status := fmt.Sprintf("AeroSym | Rev %.12s | CAD (+X aft,+Y right,+Z up) | Frame %.2f ms | Scale %.2fx",
						string(ctrl.Store.Snapshot().Revision), float64(fm.TotalNs)/1e6, gtx.Metric.PxPerDp)
					lbl := material.Body2(th.Mat, status)
					lbl.TextSize = unit.Sp(10)
					lbl.Color = th.Pal.TextSecondary
					return layout.Inset{Left: unit.Dp(8), Top: unit.Dp(3)}.Layout(gtx, lbl.Layout)
				}),
			)

			frameID++
			ctrl.RecordMetrics(uiapp.FrameMetrics{
				FrameID:    frameID,
				TotalNs:    time.Since(start).Nanoseconds(),
				DirtyFlags: dirty,
			})
			e.Frame(gtx.Ops)
		}
	}
}
