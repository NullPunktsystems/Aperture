// Command aerosym launches AeroSym's native industrial aerospace engineering IDE
// built with Go + gioui.org (zero Electron/WebView).
package main

import (
	"context"
	"flag"
	"fmt"
	"image"
	"image/color"
	"log"
	"os"
	"strings"
	"time"

	gioapp "gioui.org/app"
	"gioui.org/font"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	uiapp "github.com/cinderflaer/aerosym/internal/ui/app"
	"github.com/cinderflaer/aerosym/internal/ui/components"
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
	flag.StringVar(&opts.mode, "mode", "model", "Initial workspace: model|analyze|fly|optimize|export (or cad|aero|struct|flight|blueprint|mcp|radar|evo)")
	flag.StringVar(&opts.ref, "ref", "f16", "Initial reference aircraft: blank|c172|b747|f16|hale|5thgen")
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

func applyInitialMode(ctrl *uiapp.Controller, s string) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "analyze", "aero", "2":
		ctrl.SetAnalyzeSubTab(0)
	case "prop":
		ctrl.SetAnalyzeSubTab(1)
	case "struct", "struct_prop", "3":
		ctrl.SetAnalyzeSubTab(2)
	case "radar", "stealth", "stealth_radar", "7":
		ctrl.SetAnalyzeSubTab(3)
	case "fly", "flight", "flight_fbw", "fbw", "4":
		ctrl.SetWorkspace(uiapp.WorkspaceFly)
	case "optimize", "evo", "evolution", "gpu", "8":
		ctrl.SetWorkspace(uiapp.WorkspaceOptimize)
	case "export", "blueprint", "bp", "5":
		ctrl.SetExportSubTab(0)
	case "dfm", "tdp":
		ctrl.SetExportSubTab(1)
	case "plm", "requirements", "req":
		ctrl.SetExportSubTab(2)
	case "mcp", "ai_mcp", "ai", "6":
		ctrl.SetExportSubTab(3)
	default:
		ctrl.SetWorkspace(uiapp.WorkspaceModel)
	}
}

func run(w *gioapp.Window, opts launchOpts) error {
	ctrl, err := uiapp.NewController(w.Invalidate)
	if err != nil {
		return err
	}
	defer ctrl.CancelBackgroundRefresh()

	// Minecraft-style decoupled client-server bootstrap
	srvCtx, srvCancel := context.WithCancel(context.Background())
	defer srvCancel()
	if strings.TrimSpace(opts.serverURL) == "" {
		intSrv, err := server.StartIntegrated(srvCtx)
		if err != nil {
			log.Printf("warning: integrated server failed: %v", err)
		} else {
			defer intSrv.Close()
			ctrl.ServerClient = intSrv.NewIntegratedClient()
			ctrl.ServerLabel = "Local Server"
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
	applyInitialMode(ctrl, opts.mode)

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
	layoutCache := map[string]*dock.WorkspaceLayout{
		"cad":               dock.DefaultLayout("cad"),
		"cad_compact":       dock.DefaultLayout("cad_compact"),
		"cad_viewport_only": dock.DefaultLayout("cad_viewport_only"),
		"aero":              dock.DefaultLayout("aero"),
		"prop":              dock.DefaultLayout("prop"),
		"struct_only":       dock.DefaultLayout("struct_only"),
		"stealth_radar":     dock.DefaultLayout("stealth_radar"),
		"flight_fbw":        dock.DefaultLayout("flight_fbw"),
		"evo":               dock.DefaultLayout("evo"),
		"blueprint":         dock.DefaultLayout("blueprint"),
		"export_dfm":        dock.DefaultLayout("export_dfm"),
		"export_plm":        dock.DefaultLayout("export_plm"),
		"ai_mcp":            dock.DefaultLayout("ai_mcp"),
	}

	var wsClicks [5]widget.Clickable
	var analyzeSubClicks [4]widget.Clickable
	var exportSubClicks [4]widget.Clickable
	var aircraftBtn, settingsBtn widget.Clickable
	var aircraftMenuOpen, settingsMenuOpen bool
	var aircraftItemClicks [6]widget.Clickable
	var unitOptClicks [3]widget.Clickable
	var themeOptClicks [2]widget.Clickable
	var ops op.Ops
	var frameID uint64

	aircraftMenu := [6]struct {
		id    string
		label string
	}{
		{"blank", "+ New Blank Aircraft"},
		{"5thgen", "5th-Gen Stealth Fighter"},
		{"ref3_f16", "F-16 Supersonic Fighter"},
		{"ref2_b747", "Boeing 747 Airliner"},
		{"ref1_c172", "Cessna 172 Trainer"},
		{"ref4_hale", "HALE UAV"},
	}

	workspaces := [5]uiapp.WorkspaceKind{
		uiapp.WorkspaceModel,
		uiapp.WorkspaceAnalyze,
		uiapp.WorkspaceFly,
		uiapp.WorkspaceOptimize,
		uiapp.WorkspaceExport,
	}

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

			// Global keyboard shortcuts: Ctrl+1..5 (Workspaces), Ctrl+Z (Undo), Ctrl+Y (Redo)
			for {
				ev, ok := gtx.Event(
					key.Filter{Name: "1", Required: key.ModShortcut},
					key.Filter{Name: "2", Required: key.ModShortcut},
					key.Filter{Name: "3", Required: key.ModShortcut},
					key.Filter{Name: "4", Required: key.ModShortcut},
					key.Filter{Name: "5", Required: key.ModShortcut},
					key.Filter{Name: "Z", Required: key.ModShortcut},
					key.Filter{Name: "Y", Required: key.ModShortcut},
					key.Filter{Name: key.NameEscape},
				)
				if !ok {
					break
				}
				if ke, ok := ev.(key.Event); ok && ke.State == key.Press {
					switch ke.Name {
					case "1":
						ctrl.SetWorkspace(uiapp.WorkspaceModel)
					case "2":
						ctrl.SetWorkspace(uiapp.WorkspaceAnalyze)
					case "3":
						ctrl.SetWorkspace(uiapp.WorkspaceFly)
					case "4":
						ctrl.SetWorkspace(uiapp.WorkspaceOptimize)
					case "5":
						ctrl.SetWorkspace(uiapp.WorkspaceExport)
					case "Z":
						_ = ctrl.Undo()
					case "Y":
						_ = ctrl.Redo()
					case key.NameEscape:
						aircraftMenuOpen = false
						settingsMenuOpen = false
					}
				}
			}

			paint.FillShape(gtx.Ops, th.Pal.BgPanel, clip.Rect{Max: gtx.Constraints.Max}.Op())

			activeWS := ctrl.ActiveWorkspace()
			activeLayoutKey := ctrl.ActiveLayoutKey()
			// Responsive Flyout-style Model workspace:
			// < 1240dp -> spacious 2-col (Hero Viewport + 300dp 5-tab Inspector)
			// >= 1240dp -> full 3-col (236dp Airframe + Hero Viewport + 296dp Properties)
			winWidthDp := float32(gtx.Constraints.Max.X) / max(gtx.Metric.PxPerDp, 1)
			ctrl.CompactModel = winWidthDp < 1240
			if activeLayoutKey == "cad" {
				if ctrl.HideSidePanels {
					activeLayoutKey = "cad_viewport_only"
				} else if ctrl.CompactModel {
					activeLayoutKey = "cad_compact"
				}
			}
			activeLayout := layoutCache[activeLayoutKey]
			if activeLayout == nil {
				activeLayout = layoutCache["cad"]
			}

			// Main vertical shell wrapped in Stack so floating dropdowns overlay cleanly
			layout.Stack{}.Layout(gtx,
				layout.Expanded(func(gtx layout.Context) layout.Dimensions {
					var shellRows []layout.FlexChild

					// 1. Clean 44dp Top Header Bar (proper Min.X=Max.X, Min.Y=0 + strut + full spacer)
					shellRows = append(shellRows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						barH := gtx.Dp(unit.Dp(44))
						paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect{Max: image.Pt(gtx.Constraints.Max.X, barH)}.Op())
						paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{
							Min: image.Pt(0, barH-1),
							Max: image.Pt(gtx.Constraints.Max.X, barH),
						}.Op())

						return layout.Inset{Left: unit.Dp(14), Right: unit.Dp(14)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							gtx.Constraints.Min.X = gtx.Constraints.Max.X
							gtx.Constraints.Min.Y = 0
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
								// Vertical strut for crisp centering without stretching pills
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return layout.Dimensions{Size: image.Pt(0, barH)}
								}),
								// Left: Brand mark + subtle blue accent dot + 1px divider
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
										layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											d := gtx.Dp(unit.Dp(7))
											r := image.Rect(0, 0, d, d)
											paint.FillShape(gtx.Ops, th.Pal.AccentPrimary, clip.UniformRRect(r, d/2).Op(gtx.Ops))
											return layout.Dimensions{Size: image.Pt(d, d)}
										}),
										layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											lbl := material.Body1(th.Mat, "AEROSYM")
											lbl.TextSize = unit.Sp(13)
											lbl.Font.Weight = font.Bold
											lbl.MaxLines = 1
											lbl.Color = th.Pal.TextPrimary
											return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(14)}.Layout(gtx, lbl.Layout)
										}),
										layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											h := gtx.Dp(unit.Dp(18))
											paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Max: image.Pt(1, h)}.Op())
											return layout.Inset{Right: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
												return layout.Dimensions{Size: image.Pt(1, h)}
											})
										}),
									)
								}),
								// Center: 5 calm plain-English workspaces with active bottom underline
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									wsChildren := make([]layout.FlexChild, 0, len(workspaces))
									for i, ws := range workspaces {
										idx, wKind := i, ws
										wsChildren = append(wsChildren, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											for wsClicks[idx].Clicked(gtx) {
												ctrl.SetWorkspace(wKind)
												aircraftMenuOpen = false
												settingsMenuOpen = false
											}
											isAct := activeWS == wKind
											return wsClicks[idx].Layout(gtx, func(gtx layout.Context) layout.Dimensions {
												return layout.Stack{Alignment: layout.S}.Layout(gtx,
													layout.Stacked(func(gtx layout.Context) layout.Dimensions {
														return layout.Inset{Left: unit.Dp(12), Right: unit.Dp(12), Top: unit.Dp(13), Bottom: unit.Dp(12)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
															lbl := material.Body2(th.Mat, wKind.Label())
															lbl.TextSize = unit.Sp(12)
															lbl.MaxLines = 1
															if isAct {
																lbl.Font.Weight = font.SemiBold
																lbl.Color = th.Pal.TextPrimary
															} else {
																lbl.Color = th.Pal.TextSecondary
															}
															return lbl.Layout(gtx)
														})
													}),
													layout.Expanded(func(gtx layout.Context) layout.Dimensions {
														if isAct {
															h := gtx.Dp(unit.Dp(2))
															wPx := gtx.Constraints.Min.X
															paint.FillShape(gtx.Ops, th.Pal.AccentPrimary, clip.Rect{
																Min: image.Pt(gtx.Dp(unit.Dp(8)), gtx.Constraints.Min.Y-h),
																Max: image.Pt(max(wPx-gtx.Dp(unit.Dp(8)), gtx.Dp(unit.Dp(8))), gtx.Constraints.Min.Y),
															}.Op())
														}
														return layout.Dimensions{Size: gtx.Constraints.Min}
													}),
												)
											})
										}))
									}
									return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, wsChildren...)
								}),
								// Real Flexed(1) spacer returning full Max.X so right pills pin cleanly to far right!
								layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
									return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, 0)}
								}),
								// Right: ONLY 2 sleek compact pills (Aircraft Dropdown + Settings Popover)
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									for aircraftBtn.Clicked(gtx) {
										aircraftMenuOpen = !aircraftMenuOpen
										settingsMenuOpen = false
									}
									return layout.Inset{Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return headerPill(gtx, th, &aircraftBtn, ctrl.ActiveAircraftShortName()+" v", aircraftMenuOpen)
									})
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									for settingsBtn.Clicked(gtx) {
										settingsMenuOpen = !settingsMenuOpen
										aircraftMenuOpen = false
									}
									themeTag := "Studio"
									if !th.Dark {
										themeTag = "Light"
									}
									return headerPill(gtx, th, &settingsBtn, th.Units.String()+" · "+themeTag, settingsMenuOpen)
								}),
							)
						})
					}))

					// 2. Clean 34dp Secondary Sub-Tab Bar (ONLY for Analyze and Export)
					if activeWS == uiapp.WorkspaceAnalyze {
						shellRows = append(shellRows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return subTabBar(gtx, th, []string{"Aerodynamics", "Propulsion", "Structures & FSI", "Stealth & Radar"},
								ctrl.AnalyzeSubTab, analyzeSubClicks[:], func(idx int) {
									ctrl.SetAnalyzeSubTab(idx)
								})
						}))
					} else if activeWS == uiapp.WorkspaceExport {
						shellRows = append(shellRows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return subTabBar(gtx, th, []string{"Blueprints", "DFM & TDP", "Requirements & PLM", "AI / MCP"},
								ctrl.ExportSubTab, exportSubClicks[:], func(idx int) {
									ctrl.SetExportSubTab(idx)
								})
						}))
					}

					// 3. Center Binary-Tree Dock Workspace
					shellRows = append(shellRows, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return activeLayout.Root.Layout(gtx, th, registry)
					}))

					// 4. Clean 28dp Bottom Status Bar (proper Min.X=Max.X, Min.Y=0 + strut + full spacer)
					shellRows = append(shellRows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						barH := gtx.Dp(unit.Dp(28))
						paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect{Max: image.Pt(gtx.Constraints.Max.X, barH)}.Op())
						paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Max: image.Pt(gtx.Constraints.Max.X, 1)}.Op())

						fm := ctrl.LastMetrics()
						ms := float64(fm.TotalNs) / 1e6
						fps := 120
						if ms > 8.3 {
							fps = max(1, int(1000.0/ms))
						}
						snap := ctrl.Store.Snapshot()
						revShort := string(snap.Revision)
						if len(revShort) > 8 {
							revShort = revShort[:8]
						}

						return layout.Inset{Left: unit.Dp(12), Right: unit.Dp(12)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							gtx.Constraints.Min.X = gtx.Constraints.Max.X
							gtx.Constraints.Min.Y = 0
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return layout.Dimensions{Size: image.Pt(0, barH)}
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									d := gtx.Dp(unit.Dp(6))
									r := image.Rect(0, 0, d, d)
									paint.FillShape(gtx.Ops, th.Pal.StatusNominal, clip.UniformRRect(r, d/2).Op(gtx.Ops))
									return layout.Inset{Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return layout.Dimensions{Size: image.Pt(d, d)}
									})
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									txt := fmt.Sprintf("%s  ·  %s  ·  Rev %s  ·  %d FPS (%.1f ms)",
										ctrl.ServerLabel, snap.Meta.Name, revShort, fps, ms)
									lbl := material.Body2(th.Mat, txt)
									lbl.TextSize = unit.Sp(10)
									lbl.MaxLines = 1
									lbl.Color = th.Pal.TextSecondary
									return lbl.Layout(gtx)
								}),
								layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
									return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, 0)}
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									if ctrl.IsComputing() {
										return components.Badge(gtx, th, "Updating...", components.ToneAccent)
									}
									return components.Badge(gtx, th, "Synced", components.ToneNominal)
								}),
							)
						})
					}))

					return layout.Flex{Axis: layout.Vertical}.Layout(gtx, shellRows...)
				}),

				// Floating Aircraft Picker Dropdown Overlay
				layout.Stacked(func(gtx layout.Context) layout.Dimensions {
					if !aircraftMenuOpen {
						return layout.Dimensions{}
					}
					return layout.NE.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Top: unit.Dp(44), Right: unit.Dp(108)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							gtx.Constraints.Max.X = gtx.Dp(unit.Dp(220))
							return components.Card(gtx, th, "Select Aircraft", func(gtx layout.Context) layout.Dimensions {
								items := make([]layout.FlexChild, 0, len(aircraftMenu))
								for i, item := range aircraftMenu {
									idx, it := i, item
									items = append(items, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										for aircraftItemClicks[idx].Clicked(gtx) {
											_ = ctrl.LoadReferenceAircraft(it.id)
											aircraftMenuOpen = false
										}
										active := ctrl.ActiveRefID == it.id
										return aircraftItemClicks[idx].Layout(gtx, func(gtx layout.Context) layout.Dimensions {
											macro := op.Record(gtx.Ops)
											dims := layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(6), Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
												lbl := material.Body2(th.Mat, it.label)
												lbl.TextSize = unit.Sp(11)
												if active {
													lbl.Font.Weight = font.SemiBold
													lbl.Color = color.NRGBA{R: 255, G: 255, B: 255, A: 255}
												} else if it.id == "blank" {
													lbl.Font.Weight = font.SemiBold
													lbl.Color = th.Pal.AccentPrimary
												} else {
													lbl.Color = th.Pal.TextPrimary
												}
												return lbl.Layout(gtx)
											})
											call := macro.Stop()
											if active {
												r := image.Rect(0, 0, max(dims.Size.X, gtx.Constraints.Max.X), dims.Size.Y)
												paint.FillShape(gtx.Ops, th.Pal.AccentPrimary, clip.UniformRRect(r, gtx.Dp(unit.Dp(4))).Op(gtx.Ops))
											}
											call.Add(gtx.Ops)
											return dims
										})
									}))
								}
								return layout.Flex{Axis: layout.Vertical}.Layout(gtx, items...)
							})
						})
					})
				}),

				// Floating Settings Popover Overlay
				layout.Stacked(func(gtx layout.Context) layout.Dimensions {
					if !settingsMenuOpen {
						return layout.Dimensions{}
					}
					return layout.NE.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Top: unit.Dp(44), Right: unit.Dp(14)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							gtx.Constraints.Max.X = gtx.Dp(unit.Dp(235))
							return components.Card(gtx, th, "Display Settings", func(gtx layout.Context) layout.Dimensions {
								unitIdx := 0
								switch th.Units.String() {
								case "Aviation":
									unitIdx = 1
								case "Imperial":
									unitIdx = 2
								}
								themeIdx := 0
								if !th.Dark {
									themeIdx = 1
								}
								return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										lbl := material.Body2(th.Mat, "Units")
										lbl.TextSize = unit.Sp(10)
										lbl.Color = th.Pal.TextSecondary
										return layout.Inset{Bottom: unit.Dp(4)}.Layout(gtx, lbl.Layout)
									}),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return layout.Inset{Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
											return components.SegmentedControl(gtx, th, []string{"SI", "Aviation", "Imperial"}, unitIdx, unitOptClicks[:], func(idx int) {
												for th.Units.String() != []string{"SI", "Aviation", "Imperial"}[idx] {
													th.CycleUnits()
												}
												ctrl.MarkDirty(uiapp.DirtyTheme)
											})
										})
									}),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										lbl := material.Body2(th.Mat, "Theme")
										lbl.TextSize = unit.Sp(10)
										lbl.Color = th.Pal.TextSecondary
										return layout.Inset{Bottom: unit.Dp(4)}.Layout(gtx, lbl.Layout)
									}),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return components.SegmentedControl(gtx, th, []string{"Dark", "Light"}, themeIdx, themeOptClicks[:], func(idx int) {
											if (idx == 0 && !th.Dark) || (idx == 1 && th.Dark) {
												th.ToggleTheme()
												ctrl.MarkDirty(uiapp.DirtyTheme)
											}
										})
									}),
								)
							})
						})
					})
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

func headerPill(gtx layout.Context, th *theme.Theme, clk *widget.Clickable, text string, active bool) layout.Dimensions {
	return clk.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		macro := op.Record(gtx.Ops)
		dims := layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10), Top: unit.Dp(5), Bottom: unit.Dp(5)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			lbl := material.Body2(th.Mat, text)
			lbl.TextSize = unit.Sp(11)
			lbl.Font.Weight = font.Medium
			if active {
				lbl.Color = color.NRGBA{R: 255, G: 255, B: 255, A: 255}
			} else {
				lbl.Color = th.Pal.TextPrimary
			}
			return lbl.Layout(gtx)
		})
		call := macro.Stop()
		r := image.Rect(0, 0, dims.Size.X, dims.Size.Y)
		rr := clip.UniformRRect(r, gtx.Dp(unit.Dp(6)))
		bg := th.Pal.BgElevated
		border := th.Pal.BorderSubtle
		if active {
			bg = th.Pal.AccentPrimary
			border = th.Pal.AccentPrimary
		}
		paint.FillShape(gtx.Ops, bg, rr.Op(gtx.Ops))
		paint.FillShape(gtx.Ops, border, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())
		call.Add(gtx.Ops)
		return dims
	})
}

func subTabBar(gtx layout.Context, th *theme.Theme, labels []string, activeIdx int, clicks []widget.Clickable, onSelect func(int)) layout.Dimensions {
	barH := gtx.Dp(unit.Dp(38))
	paint.FillShape(gtx.Ops, th.Pal.BgPanel, clip.Rect{Max: image.Pt(gtx.Constraints.Max.X, barH)}.Op())
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{
		Min: image.Pt(0, barH-1),
		Max: image.Pt(gtx.Constraints.Max.X, barH),
	}.Op())
	return layout.Inset{Left: unit.Dp(14), Right: unit.Dp(14)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		gtx.Constraints.Min.Y = 0
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Dimensions{Size: image.Pt(0, barH)}
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.SegmentedControl(gtx, th, labels, activeIdx, clicks, onSelect)
			}),
		)
	})
}
