package panels

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"math"

	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/cinderflaer/aerosym/internal/ui/app"
	"github.com/cinderflaer/aerosym/internal/ui/charts"
	"github.com/cinderflaer/aerosym/internal/ui/components"
	"github.com/cinderflaer/aerosym/internal/ui/dock"
	"github.com/cinderflaer/aerosym/internal/ui/theme"
	"github.com/cinderflaer/aerosym/pkg/evo"
	"github.com/cinderflaer/aerosym/pkg/evo/colab"
	"github.com/cinderflaer/aerosym/pkg/evo/topology"
	"github.com/cinderflaer/aerosym/pkg/plot"
)

// EvoStudioPanel implements the Optimize workspace: industrial Optimization Studio chrome
// with a flat docked toolbar, hairline summary properties, framed 2D SIMP density viewport,
// and a dense neural surrogate table.
type EvoStudioPanel struct {
	ctrl          *app.Controller
	partClicks    [5]widget.Clickable
	backendClicks [4]widget.Clickable
	gpuClicks     [4]widget.Clickable
	btnSurrogate  widget.Clickable
	btnRun        widget.Clickable
	btnApply      widget.Clickable
	list          widget.List

	cachedSimpPtr *topology.SIMPResult
	cachedSimpOp  paint.ImageOp
	baselineSimp  *topology.SIMPResult
}

func (p *EvoStudioPanel) ID() dock.PanelID { return "evo_studio" }
func (p *EvoStudioPanel) Title() string    { return "Optimization Studio" }

func (p *EvoStudioPanel) ensureBaselinePreview() *topology.SIMPResult {
	if p.baselineSimp != nil {
		return p.baselineSimp
	}
	// Fast lightweight baseline preview (16x8, 6 iters) so the workspace immediately
	// shows a real structural rib density map on open with zero empty black void.
	cfg := topology.SIMPConfig{
		Nx:       16,
		Ny:       8,
		MaxIter:  6,
		LoadCase: "wing_rib",
	}
	res, err := topology.RunSIMP(context.Background(), cfg)
	if err != nil {
		return nil
	}
	p.baselineSimp = res
	return p.baselineSimp
}

func (p *EvoStudioPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	st := &p.ctrl.LiveEvo
	partKinds := [5]evo.PartKind{
		evo.PartAirfoilCST,
		evo.PartWingPlanform,
		evo.PartWingboxRibTopology,
		evo.PartStealthChineTail,
		evo.PartSDuctNozzle,
	}
	partLabels := [5]string{"Airfoil", "Wing+LO", "Rib SIMP", "Tail", "Nozzle"}
	activePart := 0
	for i, pk := range partKinds {
		if st.Part == pk {
			activePart = i
			break
		}
	}

	backendKinds := [4]evo.ComputeBackendKind{
		evo.BackendAuto,
		evo.BackendCPU,
		evo.BackendLocalGPU,
		evo.BackendColabGPU,
	}
	backendLabels := [4]string{"Auto", "CPU", "GPU", "Colab"}
	activeBackend := 0
	for i, bk := range backendKinds {
		if st.Backend == bk {
			activeBackend = i
			break
		}
	}

	gpus := [4]evo.ColabGPU{colab.GPUT4, colab.GPUL4, colab.GPUA100, colab.GPUH100}
	gpuLabels := [4]string{"T4", "L4", "A100", "H100"}
	activeGPU := 1
	for i, g := range gpus {
		if st.ColabGPU == g {
			activeGPU = i
			break
		}
	}

	gpuVal := "CPU Fallback (Local)"
	if st.GPUProbe.Available {
		gpuVal = fmt.Sprintf("%s (%d GB VRAM)", st.GPUProbe.DeviceName, st.GPUProbe.VRAMBytes/(1024*1024*1024))
	}
	fitVal := fmt.Sprintf("Baseline L/D %.1f", p.ctrl.LiveAero.LDMax)
	statusVal := "Ready — Idle"
	if st.LastError != "" {
		statusVal = "Error: " + st.LastError
	} else if st.AppliedNote != "" {
		statusVal = st.AppliedNote
	} else if st.Result != nil {
		fitVal = fmt.Sprintf("%.3f -> %.3f (%d ms)", st.Result.Baseline.ScalarScore, st.Result.Best.ScalarScore, st.Result.ElapsedMS)
		statusVal = fmt.Sprintf("Converged (%s · %s)", st.Result.Part, st.Result.BackendUsed)
	}
	surrVal := "Active (ResNet Surrogate)"
	if !st.UseSurrogate {
		surrVal = "Disabled (Direct Physics)"
	}

	rows := []layout.Widget{
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, "Optimization Summary", true, nil)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Local GPU", gpuVal, false)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Fitness", fitVal, true)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Neural Surrogate", surrVal, false)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Status", statusVal, true)
		},
		func(gtx layout.Context) layout.Dimensions {
			if st.Result != nil && st.Result.TopologyResult != nil && len(st.Result.TopologyResult.Densities) > 0 {
				return p.layoutSIMPHeatmap(gtx, th, st.Result.TopologyResult, "Optimized Wing-Rib SIMP Density Map")
			}
			if st.Result != nil {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.DockHeader(gtx, th, fmt.Sprintf("Evolution Convergence — %s (%s)", st.Result.Part, st.Result.BackendUsed), nil)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						h := gtx.Dp(unit.Dp(210))
						cgtx := gtx
						cgtx.Constraints.Min.Y = h
						cgtx.Constraints.Max.Y = h
						return p.layoutConvergenceChart(cgtx, th, st.Result)
					}),
				)
			}
			if prev := p.ensureBaselinePreview(); prev != nil {
				return p.layoutSIMPHeatmap(gtx, th, prev, "2D SIMP Wing-Rib Density Map (Baseline)")
			}
			return textLinesPanel(gtx, th, []string{"Click [Run] in the toolbar to run multi-objective optimization."})
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, "Pretrained Colab L4 Neural Surrogates", true, nil)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.DenseGridTable(gtx, th,
				[]string{"Model", "Accuracy", "Dataset", "Status"},
				[]float32{1.8, 0.85, 0.85, 0.75},
				[][]components.TableCell{
					{{Text: "AirfoilSurrogate-v1"}, {Text: "R² 0.983"}, {Text: "N = 33,012"}, {Text: "READY", IsBadge: true, Tone: components.ToneNominal}},
					{{Text: "FighterWingStealthSurrogate-v1"}, {Text: "R² 0.858"}, {Text: "N = 25,000"}, {Text: "READY", IsBadge: true, Tone: components.ToneNominal}},
					{{Text: "Colab CLI Cloud Offload"}, {Text: "T4/L4/A100"}, {Text: "Auto-Route"}, {Text: "READY", IsBadge: true, Tone: components.ToneAccent}},
				},
			)
		},
	}

	p.list.Axis = layout.Vertical
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		// Top 28dp docked optimization toolbar
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			tb := make([]layout.FlexChild, 0, 20)
			for i := 0; i < 5; i++ {
				idx := i
				tb = append(tb, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, &p.partClicks[idx], partLabels[idx], activePart == idx, func() {
							st.Part = partKinds[idx]
							p.ctrl.MarkDirty(app.DirtyLayout)
						})
					})
				}))
			}
			tb = append(tb, layout.Rigid(func(gtx layout.Context) layout.Dimensions { return components.ToolSep(gtx, th) }))
			for i := 0; i < 4; i++ {
				idx := i
				tb = append(tb, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, &p.backendClicks[idx], backendLabels[idx], activeBackend == idx, func() {
							st.Backend = backendKinds[idx]
							p.ctrl.MarkDirty(app.DirtyLayout)
						})
					})
				}))
			}
			tb = append(tb, layout.Rigid(func(gtx layout.Context) layout.Dimensions { return components.ToolSep(gtx, th) }))
			for i := 0; i < 4; i++ {
				idx := i
				tb = append(tb, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, &p.gpuClicks[idx], gpuLabels[idx], activeGPU == idx, func() {
							st.ColabGPU = gpus[idx]
							p.ctrl.MarkDirty(app.DirtyLayout)
						})
					})
				}))
			}
			tb = append(tb,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return components.ToolSep(gtx, th) }),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, &p.btnSurrogate, "Surrogate", st.UseSurrogate, func() {
							st.UseSurrogate = !st.UseSurrogate
							p.ctrl.MarkDirty(app.DirtyLayout)
						})
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, &p.btnRun, "Run", true, func() {
							_, _ = p.ctrl.RunEvolutionNow()
						})
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return components.ToolButton(gtx, th, &p.btnApply, "Apply", false, func() {
						_ = p.ctrl.ApplyBestEvoCandidate()
					})
				}),
			)
			return flatToolbar(gtx, th, 28, tb...)
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return p.list.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
				return rows[i](gtx)
			})
		}),
	)
}

func (p *EvoStudioPanel) layoutConvergenceChart(gtx layout.Context, th *theme.Theme, res *evo.EvolutionResult) layout.Dimensions {
	gens := make([]float64, 0, len(res.History))
	scores := make([]float64, 0, len(res.History))
	base := make([]float64, 0, len(res.History))
	for _, ev := range res.History {
		gens = append(gens, float64(ev.Generation))
		scores = append(scores, ev.BestScore)
		base = append(base, ev.BaselineScore)
	}
	return charts.Layout(gtx, th, plot.PlotSpec{
		Kind:  plot.KindLine,
		Title: fmt.Sprintf("Evolution Convergence: %s (%s)", res.Part, res.BackendUsed),
		XAxis: plot.AxisSpec{Label: "Generation"},
		YAxis: plot.AxisSpec{Label: "Fitness Score"},
		Series: []plot.SeriesData{
			{Name: "Best Candidate", X: gens, Y: scores},
			{Name: "Baseline", X: gens, Y: base},
		},
	})
}

func (p *EvoStudioPanel) layoutSIMPHeatmap(gtx layout.Context, th *theme.Theme, tr *topology.SIMPResult, title string) layout.Dimensions {
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.DockHeader(gtx, th, title, func(gtx layout.Context) layout.Dimensions {
				return toolbarLabel(gtx, th, fmt.Sprintf("VolFrac %.2f · Mass -%.1f%%", tr.VolumeFraction, tr.MassReductionPct))
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			h := gtx.Dp(unit.Dp(210))
			sz := image.Pt(gtx.Constraints.Max.X, h)
			if sz.X < 40 || tr.Config.Nx <= 0 || tr.Config.Ny <= 0 {
				return layout.Dimensions{Size: sz}
			}
			paint.FillShape(gtx.Ops, th.Pal.BgCanvas, clip.Rect{Max: sz}.Op())

			if p.cachedSimpPtr != tr {
				nx, ny := tr.Config.Nx, tr.Config.Ny
				scale := max(6, min(sz.X/nx, sz.Y/ny))
				imgW, imgH := nx*scale, ny*scale
				img := image.NewRGBA(image.Rect(0, 0, imgW, imgH))
				for iy := 0; iy < ny; iy++ {
					for ix := 0; ix < nx; ix++ {
						rho := math.Max(0, math.Min(1, tr.Densities[iy*nx+ix]))
						// Calm studio steel-blue density ramp
						col := color.RGBA{
							R: uint8(32 + rho*155),
							G: uint8(36 + rho*170),
							B: uint8(44 + rho*190),
							A: 255,
						}
						py0 := (ny - 1 - iy) * scale
						px0 := ix * scale
						for dy := 0; dy < scale; dy++ {
							for dx := 0; dx < scale; dx++ {
								img.SetRGBA(px0+dx, py0+dy, col)
							}
						}
					}
				}
				p.cachedSimpOp = paint.NewImageOp(img)
				p.cachedSimpPtr = tr
			}

			area := clip.Rect{Max: sz}.Push(gtx.Ops)
			p.cachedSimpOp.Add(gtx.Ops)
			paint.PaintOp{}.Add(gtx.Ops)
			area.Pop()
			// Crisp 1px outer frame around SIMP viewport
			drawBoxOutline(gtx.Ops, image.Rect(0, 0, sz.X, sz.Y), th.Pal.BorderSubtle)
			return layout.Dimensions{Size: sz}
		}),
	)
}

// Helper for thermal/ISAR heatmaps shared across panels.
func turboColor(t float64) color.RGBA {
	if math.IsNaN(t) || t < 0 {
		t = 0
	}
	if t > 1 {
		t = 1
	}
	r := math.Max(0, math.Min(1, 0.1357+t*(4.6153+t*(-42.6603+t*(132.1310+t*(-152.9423+t*59.2863))))))
	g := math.Max(0, math.Min(1, 0.0914+t*(2.2641+t*(1.4022+t*(-14.8726+t*(18.4264-t*6.8902))))))
	b := math.Max(0, math.Min(1, 0.1066+t*(12.7419+t*(-60.5820+t*(110.3627+t*(-89.9031+t*27.3482))))))
	return color.RGBA{R: uint8(r * 255), G: uint8(g * 255), B: uint8(b * 255), A: 255}
}
