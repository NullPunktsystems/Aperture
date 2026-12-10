// Command aerosym launches AeroSym's native industrial aerospace engineering IDE
// built with Go + gioui.org (zero Electron/WebView).
package main

import (
	"context"
	"flag"
	"fmt"
	"image"
	"log"
	"os"
	"strings"
	"time"

	gioapp "gioui.org/app"
	"gioui.org/io/key"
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
	"github.com/cinderflaer/aerosym/pkg/render/swrast"
	"github.com/cinderflaer/aerosym/pkg/server"
)

type launchOpts struct {
	sockPath  string
	mode      string
	ref       string
	shading   string
	serverURL string
	token     string
	user      string
}

func main() {
	var opts launchOpts
	flag.StringVar(&opts.sockPath, "ipc-socket", "", "Unix domain socket path for Live MCP Attached Mode")
	flag.StringVar(&opts.mode, "mode", "cad", "Initial engineering mode: cad|aero|struct|flight|blueprint|mcp|radar|evo")
	flag.StringVar(&opts.ref, "ref", "f16", "Initial reference aircraft: c172|b747|f16|hale|5thgen")
	flag.StringVar(&opts.shading, "shading", "matte", "Initial 3D shading: matte|wire|cp|rcs")
	flag.StringVar(&opts.serverURL, "server", "", "Remote enterprise aerosym-server URL (empty = Minecraft-style local integrated server)")
	flag.StringVar(&opts.token, "token", "", "Bearer session token for remote aerosym-server")
	flag.StringVar(&opts.user, "user", "", "Username (or user:pass) for remote aerosym-server login")
	flag.Parse()

	go func() {
		w := new(gioapp.Window)
		w.Option(
			gioapp.Title("AeroSym — Industrial Aerospace Engineering IDE"),
			gioapp.Size(unit.Dp(1440), unit.Dp(900)),
		)
		if err := run(w, opts); err != nil {
			log.Fatal(err)
		}
		os.Exit(0)
	}()
	gioapp.Main()
}

func parseMode(s string) uiapp.EngineeringMode {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "aero", "2":
		return uiapp.ModeAero
	case "struct", "struct_prop", "prop", "3":
		return uiapp.ModeStructProp
	case "flight", "flight_fbw", "fbw", "4":
		return uiapp.ModeFlightFBW
	case "blueprint", "bp", "5":
		return uiapp.ModeBlueprint
	case "mcp", "ai_mcp", "ai", "6":
		return uiapp.ModeAIMCP
	case "radar", "stealth", "stealth_radar", "7":
		return uiapp.ModeStealthRadar
	case "evo", "evolution", "gpu", "8":
		return uiapp.ModeEvolution
	default:
		return uiapp.ModeCAD
	}
}

func run(w *gioapp.Window, opts launchOpts) error {
	ctrl, err := uiapp.NewController(w.Invalidate)
	if err != nil {
		return err
	}

	// Minecraft-style decoupled client-server bootstrap:
	// Singleplayer automatically boots an ephemeral 127.0.0.1:0 integrated server;
	// Enterprise mode connects directly to --server <url>.
	srvCtx, srvCancel := context.WithCancel(context.Background())
	defer srvCancel()
	if strings.TrimSpace(opts.serverURL) == "" {
		intSrv, err := server.StartIntegrated(srvCtx)
		if err != nil {
			log.Printf("warning: integrated server failed: %v", err)
		} else {
			defer intSrv.Close()
			ctrl.ServerClient = intSrv.NewIntegratedClient()
			ctrl.ServerLabel = "Local Integrated"
			ctrl.OnlineUsers = 1
		}
	} else {
		client := server.NewClient(strings.TrimSpace(opts.serverURL))
		if opts.token != "" {
			client.SetToken(opts.token)
		} else if opts.user != "" {
			parts := strings.SplitN(opts.user, ":", 2)
			pass := ""
			if len(parts) == 2 {
				pass = parts[1]
			}
			if _, err := client.Login(srvCtx, parts[0], pass); err != nil {
				log.Printf("warning: remote server login failed: %v", err)
			}
		}
		ctrl.ServerClient = client
		ctrl.ServerLabel = strings.TrimSpace(opts.serverURL)
		ctrl.OnlineUsers = 1
		if projs, err := client.ListProjects(srvCtx); err == nil && len(projs) > 0 {
			if pres, err := client.GetPresence(srvCtx, projs[0].ID); err == nil && len(pres) > 0 {
				ctrl.OnlineUsers = len(pres)
			}
		}
		defer client.Close()
	}
	if opts.ref != "" && strings.ToLower(opts.ref) != "f16" && strings.ToLower(opts.ref) != "ref3_f16" {
		if err := ctrl.LoadReferenceAircraft(strings.ToLower(opts.ref)); err != nil {
			log.Printf("warning: failed loading --ref=%s: %v", opts.ref, err)
		}
	}
	ctrl.Mode = parseMode(opts.mode)
	switch strings.ToLower(strings.TrimSpace(opts.shading)) {
	case "wire", "hlr", "wireframe":
		ctrl.ShowRCSOverlay = false
		ctrl.Shading = swrast.ShadingWireframeHLR
		ctrl.RebuildScene()
	case "cp", "colormap":
		ctrl.ShowRCSOverlay = false
		ctrl.Colormap = "coolwarm"
		ctrl.Shading = swrast.ShadingColormap
		ctrl.RebuildScene()
	case "rcs":
		ctrl.ShowRCSOverlay = true
		ctrl.Colormap = "turbo"
		ctrl.Shading = swrast.ShadingColormap
		ctrl.RebuildScene()
	default:
		ctrl.ShowRCSOverlay = false
		ctrl.Shading = swrast.ShadingMatte
	}

	ipcSrv, err := ipc.Start(ctrl, opts.sockPath)
	if err != nil {
		log.Printf("warning: IPC server disabled: %v", err)
	} else {
		ctrl.IPCSocketPath = ipcSrv.SocketPath()
		defer ipcSrv.Close()
	}

	th := theme.New()
	registry := panels.NewRegistry(ctrl)
	layouts := map[uiapp.EngineeringMode]*dock.WorkspaceLayout{
		uiapp.ModeCAD:          dock.DefaultLayout("cad"),
		uiapp.ModeAero:         dock.DefaultLayout("aero"),
		uiapp.ModeStructProp:   dock.DefaultLayout("struct_prop"),
		uiapp.ModeFlightFBW:    dock.DefaultLayout("flight_fbw"),
		uiapp.ModeBlueprint:    dock.DefaultLayout("blueprint"),
		uiapp.ModeAIMCP:        dock.DefaultLayout("ai_mcp"),
		uiapp.ModeStealthRadar: dock.DefaultLayout("stealth_radar"),
		uiapp.ModeEvolution:    dock.DefaultLayout("evo"),
	}

	var modeClicks [8]widget.Clickable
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

			// Apply any IPC-requested theme or unit changes on the UI goroutine
			if ctrl.PendingTheme != "" {
				switch ctrl.PendingTheme {
				case "dark":
					if !th.Dark {
						th.ToggleTheme()
					}
				case "light":
					if th.Dark {
						th.ToggleTheme()
					}
				default:
					th.ToggleTheme()
				}
				ctrl.PendingTheme = ""
			}
			if ctrl.PendingUnits {
				th.CycleUnits()
				ctrl.PendingUnits = false
			}

			// Global keyboard shortcuts: Ctrl+1..8 (Modes), Ctrl+Z (Undo), Ctrl+Y (Redo)
			for {
				ev, ok := gtx.Event(
					key.Filter{Name: "1", Required: key.ModShortcut},
					key.Filter{Name: "2", Required: key.ModShortcut},
					key.Filter{Name: "3", Required: key.ModShortcut},
					key.Filter{Name: "4", Required: key.ModShortcut},
					key.Filter{Name: "5", Required: key.ModShortcut},
					key.Filter{Name: "6", Required: key.ModShortcut},
					key.Filter{Name: "7", Required: key.ModShortcut},
					key.Filter{Name: "8", Required: key.ModShortcut},
					key.Filter{Name: "Z", Required: key.ModShortcut},
					key.Filter{Name: "Y", Required: key.ModShortcut},
				)
				if !ok {
					break
				}
				if ke, ok := ev.(key.Event); ok && ke.State == key.Press {
					switch ke.Name {
					case "1":
						ctrl.Mode = uiapp.ModeCAD
						ctrl.MarkDirty(uiapp.DirtyLayout)
					case "2":
						ctrl.Mode = uiapp.ModeAero
						ctrl.MarkDirty(uiapp.DirtyLayout)
					case "3":
						ctrl.Mode = uiapp.ModeStructProp
						ctrl.MarkDirty(uiapp.DirtyLayout)
					case "4":
						ctrl.Mode = uiapp.ModeFlightFBW
						ctrl.MarkDirty(uiapp.DirtyLayout)
					case "5":
						ctrl.Mode = uiapp.ModeBlueprint
						ctrl.MarkDirty(uiapp.DirtyLayout)
					case "6":
						ctrl.Mode = uiapp.ModeAIMCP
						ctrl.MarkDirty(uiapp.DirtyLayout)
					case "7":
						ctrl.Mode = uiapp.ModeStealthRadar
						ctrl.MarkDirty(uiapp.DirtyLayout)
					case "8":
						ctrl.Mode = uiapp.ModeEvolution
						ctrl.MarkDirty(uiapp.DirtyLayout)
					case "Z":
						_ = ctrl.Undo()
					case "Y":
						_ = ctrl.Redo()
					}
				}
			}

			paint.FillShape(gtx.Ops, th.Pal.BgPanel, clip.Rect{Max: gtx.Constraints.Max}.Op())
			layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				// Top 30dp Mode Switcher Bar
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					barH := gtx.Dp(unit.Dp(30))
					paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect{Max: image.Pt(gtx.Constraints.Max.X, barH)}.Op())
					modes := []uiapp.EngineeringMode{
						uiapp.ModeCAD, uiapp.ModeAero, uiapp.ModeStructProp,
						uiapp.ModeFlightFBW, uiapp.ModeBlueprint, uiapp.ModeAIMCP,
						uiapp.ModeStealthRadar, uiapp.ModeEvolution,
					}
					children := make([]layout.FlexChild, 0, len(modes)+8)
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
					status := fmt.Sprintf("AeroSym | %s | Rev %.12s | Server: %s | Online: %d | Frame %.2f ms | Ctrl+1..8, Ctrl+Z/Y",
						ctrl.Store.Snapshot().Meta.Name, string(ctrl.Store.Snapshot().Revision),
						ctrl.ServerLabel, max(1, ctrl.OnlineUsers), float64(fm.TotalNs)/1e6)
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
