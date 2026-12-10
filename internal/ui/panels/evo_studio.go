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

	"github.com/cinderflaer/aperture/internal/ui/app"
	"github.com/cinderflaer/aperture/internal/ui/charts"
	"github.com/cinderflaer/aperture/internal/ui/components"
	"github.com/cinderflaer/aperture/internal/ui/dock"
	"github.com/cinderflaer/aperture/internal/ui/theme"
	"github.com/cinderflaer/aperture/pkg/evo"
	"github.com/cinderflaer/aperture/pkg/evo/colab"
	"github.com/cinderflaer/aperture/pkg/evo/topology"
	"github.com/cinderflaer/aperture/pkg/plot"
)

// EvoStudioPanel implements the Optimize workspace: industrial Optimization Studio chrome
// with responsive flat docked toolbars, hairline summary properties, aspect-locked 2D SIMP
// density viewport, and a dense neural surrogate table.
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
	cachedSimpW   int
	cachedSimpOp  paint.ImageOp
	baselineSimp  *topology.SIMPResult
	chartConv     charts.State
}

func (p *EvoStudioPanel) ID() dock.PanelID { return "evo_studio" }
func (p *EvoStudioPanel) Title() string    { return "Optimization Studio" }

func (p *EvoStudioPanel) ensureBaselinePreview() *topology.SIMPResult {
	if p.baselineSimp != nil {
		return p.baselineSimp
	}
	// Clean 24x12 baseline preview (fast <5ms, crisp rib topology on open).
	cfg := topology.SIMPConfig{
		Nx:       24,
		Ny:       12,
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
	panelW := float32(gtx.Constraints.Max.X) / max(gtx.Metric.PxPerDp, 1)
	narrow := panelW < 380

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

	gpuVal := "CPU Fallback"
	if st.GPUProbe.Available {
		gpuVal = fmt.Sprintf("%s (%d GB)", st.GPUProbe.DeviceName, st.GPUProbe.VRAMBytes/(1024*1024*1024))
		if narrow && len(gpuVal) > 22 {
			gpuVal = st.GPUProbe.DeviceName
		}
	}
	fitVal := fmt.Sprintf("Baseline L/D %.1f", p.ctrl.LiveAero.LDMax)
	statusVal := "Ready — Idle"
	if st.LastError != "" {
		statusVal = "Error: " + st.LastError
	} else if st.AppliedNote != "" {
		statusVal = st.AppliedNote
	} else if st.Result != nil {
		fitVal = fmt.Sprintf("%.3f -> %.3f (%dms)", st.Result.Baseline.ScalarScore, st.Result.Best.ScalarScore, st.Result.ElapsedMS)
		statusVal = fmt.Sprintf("Done (%s)", st.Result.BackendUsed)
	}
	surrVal := "Active (ResNet)"
	if !st.UseSurrogate {
		surrVal = "Disabled (Direct)"
	}

	var surrHeaders []string
	var surrWeights []float32
	var surrRows [][]components.TableCell
	if narrow {
		surrHeaders = []string{"Model", "Score", "Data", "State"}
		surrWeights = []float32{1.35, 0.85, 0.72, 0.88}
		surrRows = [][]components.TableCell{
			{{Text: "Airfoil-v1"}, {Text: "R² 0.983"}, {Text: "33k"}, {Text: "READY", IsBadge: true, Tone: components.ToneNominal}},
			{{Text: "WingStealth-v1"}, {Text: "R² 0.858"}, {Text: "25k"}, {Text: "READY", IsBadge: true, Tone: components.ToneNominal}},
			{{Text: "Colab Offload"}, {Text: "T4/L4"}, {Text: "Auto"}, {Text: "READY", IsBadge: true, Tone: components.ToneAccent}},
		}
	} else {
		surrHeaders = []string{"Model", "Accuracy", "Dataset", "Status"}
		surrWeights = []float32{1.75, 0.85, 0.85, 0.85}
		surrRows = [][]components.TableCell{
			{{Text: "AirfoilSurrogate-v1"}, {Text: "R² 0.983"}, {Text: "N = 33,012"}, {Text: "READY", IsBadge: true, Tone: components.ToneNominal}},
			{{Text: "FighterWingStealthSurrogate-v1"}, {Text: "R² 0.858"}, {Text: "N = 25,000"}, {Text: "READY", IsBadge: true, Tone: components.ToneNominal}},
			{{Text: "Colab CLI Cloud Offload"}, {Text: "T4/L4/A100"}, {Text: "Auto-Route"}, {Text: "READY", IsBadge: true, Tone: components.ToneAccent}},
		}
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
				return p.layoutSIMPHeatmap(gtx, th, st.Result.TopologyResult, "SIMP Rib Topology")
			}
			if st.Result != nil {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.DockHeader(gtx, th, fmt.Sprintf("Convergence — %s", st.Result.Part), func(gtx layout.Context) layout.Dimensions {
							return toolbarLabel(gtx, th, string(st.Result.BackendUsed))
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						h := gtx.Dp(unit.Dp(240))
						cgtx := gtx
						cgtx.Constraints.Min.Y = h
						cgtx.Constraints.Max.Y = h
						return p.layoutConvergenceChart(cgtx, th, st.Result)
					}),
				)
			}
			if prev := p.ensureBaselinePreview(); prev != nil {
				return p.layoutSIMPHeatmap(gtx, th, prev, "SIMP Wing-Rib")
			}
			return textLinesPanel(gtx, th, []string{"Click [Run] in the toolbar to run multi-objective optimization."})
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, "Pretrained Colab L4 Surrogates", true, nil)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.DenseGridTable(gtx, th, surrHeaders, surrWeights, surrRows)
		},
	}

	makePartBtns := func() []layout.FlexChild {
		out := make([]layout.FlexChild, 0, 5)
		for i := 0; i < 5; i++ {
			idx := i
			out = append(out, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.ToolButton(gtx, th, &p.partClicks[idx], partLabels[idx], activePart == idx, func() {
						st.Part = partKinds[idx]
						p.ctrl.MarkDirty(app.DirtyLayout)
					})
				})
			}))
		}
		return out
	}
	makeBackendBtns := func() []layout.FlexChild {
		out := make([]layout.FlexChild, 0, 4)
		for i := 0; i < 4; i++ {
			idx := i
			out = append(out, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.ToolButton(gtx, th, &p.backendClicks[idx], backendLabels[idx], activeBackend == idx, func() {
						st.Backend = backendKinds[idx]
						p.ctrl.MarkDirty(app.DirtyLayout)
					})
				})
			}))
		}
		return out
	}
	makeGPUBtns := func() []layout.FlexChild {
		out := make([]layout.FlexChild, 0, 4)
		for i := 0; i < 4; i++ {
			idx := i
			out = append(out, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.ToolButton(gtx, th, &p.gpuClicks[idx], gpuLabels[idx], activeGPU == idx, func() {
						st.ColabGPU = gpus[idx]
						p.ctrl.MarkDirty(app.DirtyLayout)
					})
				})
			}))
		}
		return out
	}
	makeActionBtns := func() []layout.FlexChild {
		return []layout.FlexChild{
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
		}
	}

	var topBars []layout.FlexChild
	if panelW >= 740 {
		// Wide workstation: single crisp 28dp toolbar
		tb := makePartBtns()
		tb = append(tb, layout.Rigid(func(gtx layout.Context) layout.Dimensions { return components.ToolSep(gtx, th) }))
		tb = append(tb, makeBackendBtns()...)
		tb = append(tb, layout.Rigid(func(gtx layout.Context) layout.Dimensions { return components.ToolSep(gtx, th) }))
		tb = append(tb, makeGPUBtns()...)
		tb = append(tb, layout.Rigid(func(gtx layout.Context) layout.Dimensions { return components.ToolSep(gtx, th) }))
		tb = append(tb, makeActionBtns()...)
		topBars = append(topBars, layout.Rigid(func(gtx layout.Context) layout.Dimensions { return flatToolbar(gtx, th, 28, tb...) }))
	} else if panelW >= 460 {
		// Medium width: 2 crisp 26dp rows
		r1 := makePartBtns()
		r1 = append(r1, layout.Rigid(func(gtx layout.Context) layout.Dimensions { return components.ToolSep(gtx, th) }))
		r1 = append(r1, makeActionBtns()...)
		r2 := makeBackendBtns()
		r2 = append(r2, layout.Rigid(func(gtx layout.Context) layout.Dimensions { return components.ToolSep(gtx, th) }))
		r2 = append(r2, makeGPUBtns()...)
		topBars = append(topBars,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return flatToolbar(gtx, th, 26, r1...) }),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return flatToolbar(gtx, th, 26, r2...) }),
		)
	} else {
		// Compact tiled width: 3 crisp 25dp rows so Run/Apply/GPU/Backend are NEVER clipped
		r1 := makePartBtns()
		r2 := makeBackendBtns()
		r2 = append(r2, layout.Rigid(func(gtx layout.Context) layout.Dimensions { return components.ToolSep(gtx, th) }))
		r2 = append(r2, makeGPUBtns()...)
		r3 := makeActionBtns()
		topBars = append(topBars,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return flatToolbar(gtx, th, 25, r1...) }),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return flatToolbar(gtx, th, 25, r2...) }),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return flatToolbar(gtx, th, 25, r3...) }),
		)
	}

	p.list.Axis = layout.Vertical
	topBars = append(topBars,
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return p.list.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
				return rows[i](gtx)
			})
		}),
	)
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, topBars...)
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
	return charts.LayoutInteractive(gtx, th, &p.chartConv, plot.PlotSpec{
		Kind:  plot.KindLine,
		Title: fmt.Sprintf("Convergence: %s (%s)", res.Part, res.BackendUsed),
		XAxis: plot.AxisSpec{Label: "Gen"},
		YAxis: plot.AxisSpec{Label: "Fitness"},
		Series: []plot.SeriesData{
			{Name: "Best", X: gens, Y: scores},
			{Name: "Base", X: gens, Y: base},
		},
	})
}

func (p *EvoStudioPanel) layoutSIMPHeatmap(gtx layout.Context, th *theme.Theme, tr *topology.SIMPResult, title string) layout.Dimensions {
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.DockHeader(gtx, th, title, func(gtx layout.Context) layout.Dimensions {
				return toolbarLabel(gtx, th, fmt.Sprintf("VF %.2f · -%.0f%% mass", tr.VolumeFraction, tr.MassReductionPct))
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			w := gtx.Constraints.Max.X
			if w < 40 || tr.Config.Nx <= 0 || tr.Config.Ny <= 0 {
				return layout.Dimensions{Size: image.Pt(w, gtx.Dp(unit.Dp(120)))}
			}
			// Aspect-locked height matching Nx:Ny (zero dead black void below the density field)
			maxH := gtx.Dp(unit.Dp(185))
			h := min(maxH, max(gtx.Dp(unit.Dp(96)), w*tr.Config.Ny/tr.Config.Nx))
			sz := image.Pt(w, h)

			if p.cachedSimpPtr != tr || p.cachedSimpW != w {
				nx, ny := tr.Config.Nx, tr.Config.Ny
				img := image.NewRGBA(image.Rect(0, 0, w, h))
				for py := 0; py < h; py++ {
					// Bilinear sampling over the SIMP density field for crisp FEA contour look
					fy := (1.0 - float64(py)/float64(max(h-1, 1))) * float64(ny-1)
					y0 := int(math.Floor(fy))
					y1 := min(ny-1, y0+1)
					wy := fy - float64(y0)
					for px := 0; px < w; px++ {
						fx := float64(px) / float64(max(w-1, 1)) * float64(nx-1)
						x0 := int(math.Floor(fx))
						x1 := min(nx-1, x0+1)
						wx := fx - float64(x0)

						d00 := tr.Densities[y0*nx+x0]
						d10 := tr.Densities[y0*nx+x1]
						d01 := tr.Densities[y1*nx+x0]
						d11 := tr.Densities[y1*nx+x1]
						rho := (1-wy)*((1-wx)*d00+wx*d10) + wy*((1-wx)*d01+wx*d11)
						rho = math.Max(0, math.Min(1, rho))

						col := color.RGBA{
							R: uint8(30 + rho*158),
							G: uint8(34 + rho*172),
							B: uint8(42 + rho*192),
							A: 255,
						}
						img.SetRGBA(px, py, col)
					}
				}
				p.cachedSimpOp = paint.NewImageOp(img)
				p.cachedSimpPtr = tr
				p.cachedSimpW = w
			}

			area := clip.Rect{Max: sz}.Push(gtx.Ops)
			p.cachedSimpOp.Add(gtx.Ops)
			paint.PaintOp{}.Add(gtx.Ops)
			area.Pop()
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
