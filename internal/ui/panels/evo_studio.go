package panels

import (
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
	"github.com/cinderflaer/aerosym/internal/ui/dock"
	"github.com/cinderflaer/aerosym/internal/ui/theme"
	"github.com/cinderflaer/aerosym/pkg/evo"
	"github.com/cinderflaer/aerosym/pkg/evo/colab"
	"github.com/cinderflaer/aerosym/pkg/evo/topology"
	"github.com/cinderflaer/aerosym/pkg/plot"
)

// EvoStudioPanel implements Mode 8: GPU-Accelerated Part Evolution & Automatic Colab-CLI Cloud Offload Studio.
type EvoStudioPanel struct {
	ctrl          *app.Controller
	partClicks    [5]widget.Clickable
	backendClicks [4]widget.Clickable
	gpuClicks     [4]widget.Clickable
	btnSurrogate  widget.Clickable
	btnRun        widget.Clickable
	btnApply      widget.Clickable

	cachedSimpPtr *topology.SIMPResult
	cachedSimpOp  paint.ImageOp
}

func (p *EvoStudioPanel) ID() dock.PanelID { return "evo_studio" }
func (p *EvoStudioPanel) Title() string    { return "GPU / Colab Part Evolution Studio (pkg/evo)" }

func (p *EvoStudioPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	st := &p.ctrl.LiveEvo
	parts := [5]struct {
		kind  evo.PartKind
		label string
	}{
		{evo.PartAirfoilCST, "Airfoil CST"},
		{evo.PartWingPlanform, "Wing+Stealth"},
		{evo.PartWingboxRibTopology, "Rib Topology (SIMP)"},
		{evo.PartStealthChineTail, "Stealth Tail"},
		{evo.PartSDuctNozzle, "S-Duct/Nozzle"},
	}
	backends := [4]struct {
		kind  evo.ComputeBackendKind
		label string
	}{
		{evo.BackendAuto, "Auto"},
		{evo.BackendCPU, "Local CPU"},
		{evo.BackendLocalGPU, "Local GPU"},
		{evo.BackendColabGPU, "Colab GPU"},
	}
	gpus := [4]evo.ColabGPU{colab.GPUT4, colab.GPUL4, colab.GPUA100, colab.GPUH100}

	gpuDesc := "No local Vulkan/ROCm GPU detected (CPU fallback)"
	if st.GPUProbe.Available {
		api := "Vulkan"
		if st.GPUProbe.ROCm {
			api = "ROCm+Vulkan"
		} else if st.GPUProbe.CUDA {
			api = "CUDA+Vulkan"
		} else if st.GPUProbe.Metal {
			api = "Metal"
		}
		gpuDesc = fmt.Sprintf("%s (%s, %d MB VRAM)", st.GPUProbe.DeviceName, api, st.GPUProbe.VRAMBytes/(1024*1024))
	}
	surrLbl := "AI Neural Surrogate: OFF"
	if st.UseSurrogate {
		surrLbl = "AI Neural Surrogate: ON"
	}

	return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(6), Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			// Hardware probe & pretrained L4 ResNet-MLP surrogate badge
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return textLinesPanel(gtx, th, []string{
					"Local GPU Probe: " + gpuDesc,
					"Cloud Offload:   " + st.ColabStatus,
					st.PretrainedBadge,
				})
			}),
			sectionHeader(gtx, th, "PART TARGET"),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				children := make([]layout.FlexChild, 0, len(parts))
				for i, pt := range parts {
					idx, pk, lbl := i, pt.kind, pt.label
					children = append(children, toggleBtn(gtx, th, &p.partClicks[idx], lbl, st.Part == pk, func() {
						st.Part = pk
						p.ctrl.MarkDirty(app.DirtyLayout)
					}))
				}
				return layout.Flex{Axis: layout.Horizontal}.Layout(gtx, children...)
			}),
			sectionHeader(gtx, th, "COMPUTE BACKEND & COLAB GPU"),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				children := make([]layout.FlexChild, 0, len(backends)+len(gpus))
				for i, bk := range backends {
					idx, bKind, lbl := i, bk.kind, bk.label
					children = append(children, toggleBtn(gtx, th, &p.backendClicks[idx], lbl, st.Backend == bKind, func() {
						st.Backend = bKind
						p.ctrl.MarkDirty(app.DirtyLayout)
					}))
				}
				for i, g := range gpus {
					idx, gpu := i, g
					children = append(children, toggleBtn(gtx, th, &p.gpuClicks[idx], string(gpu), st.ColabGPU == gpu, func() {
						st.ColabGPU = gpu
						p.ctrl.MarkDirty(app.DirtyLayout)
					}))
				}
				return layout.Flex{Axis: layout.Horizontal}.Layout(gtx, children...)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Top: unit.Dp(6), Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						toggleBtn(gtx, th, &p.btnSurrogate, surrLbl, st.UseSurrogate, func() {
							st.UseSurrogate = !st.UseSurrogate
							p.ctrl.MarkDirty(app.DirtyLayout)
						}),
						accentBtn(gtx, th, &p.btnRun, "Run Evolution", th.Pal.AIGhostAccent, func() {
							_, _ = p.ctrl.RunEvolutionNow()
						}),
						accentBtn(gtx, th, &p.btnApply, "Apply Best Candidate", th.Pal.StatusNominal, func() {
							_ = p.ctrl.ApplyBestEvoCandidate()
						}),
					)
				})
			}),
			// Status / Result summary
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				lines := p.resultSummaryLines(st)
				return textLinesPanel(gtx, th, lines)
			}),
			// Visualization: SIMP Topology Density Heatmap OR Generation Convergence Chart
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				if st.Result == nil {
					return textLinesPanel(gtx, th, []string{
						"Click [Run Evolution] to launch multi-objective NSGA-II / 2D SIMP Topology optimization.",
						"Neural-Ensemble UCB Surrogate screens candidate generations 10x faster with uncertainty bounds.",
					})
				}
				if st.Result.TopologyResult != nil && len(st.Result.TopologyResult.Densities) > 0 {
					return p.layoutSIMPHeatmap(gtx, th, st.Result.TopologyResult)
				}
				return p.layoutConvergenceChart(gtx, th, st.Result)
			}),
		)
	})
}

func (p *EvoStudioPanel) resultSummaryLines(st *app.LiveEvoState) []string {
	var lines []string
	if st.LastError != "" {
		lines = append(lines, "Error: "+st.LastError)
	}
	if st.Result != nil {
		res := st.Result
		lines = append(lines, fmt.Sprintf("Backend Used: %s (%d ms) | %s", res.BackendUsed, res.ElapsedMS, res.RoutingReason))
		lines = append(lines, fmt.Sprintf("Fitness: Baseline %.3f -> Best %.3f | Pareto Front: %d candidates",
			res.Baseline.ScalarScore, res.Best.ScalarScore, len(res.ParetoFront)))
		if len(res.History) > 0 {
			last := res.History[len(res.History)-1]
			if last.SurrogateEnabled {
				lines = append(lines, fmt.Sprintf("AI Neural Surrogate: R^2 = %.3f | MAE = %.4f | Exact Evals Saved = %d",
					last.SurrogateR2, last.SurrogateMAE, last.ExactEvalsSaved))
			}
		}
		if res.TopologyResult != nil {
			tr := res.TopologyResult
			lines = append(lines, fmt.Sprintf("SIMP Rib Topology: Compliance %.2f -> %.2f | VolFrac %.2f | Mass Reduction %.1f%% | %d CNC cutouts",
				tr.InitialCompliance, tr.FinalCompliance, tr.VolumeFraction, tr.MassReductionPct, len(tr.CutoutContours)))
		}
		if res.FallbackWarning != "" {
			lines = append(lines, "Note: "+res.FallbackWarning)
		}
	}
	if st.AppliedNote != "" {
		lines = append(lines, st.AppliedNote)
	}
	return lines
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

func (p *EvoStudioPanel) layoutSIMPHeatmap(gtx layout.Context, th *theme.Theme, tr *topology.SIMPResult) layout.Dimensions {
	sz := gtx.Constraints.Max
	if sz.X < 40 || sz.Y < 40 || tr.Config.Nx <= 0 || tr.Config.Ny <= 0 {
		return layout.Dimensions{Size: sz}
	}
	paint.FillShape(gtx.Ops, th.Pal.BgCanvas, clip.Rect{Max: sz}.Op())

	if p.cachedSimpPtr != tr {
		nx, ny := tr.Config.Nx, tr.Config.Ny
		scale := max(4, min(sz.X/nx, (sz.Y-24)/ny))
		imgW, imgH := nx*scale, ny*scale
		img := image.NewRGBA(image.Rect(0, 0, imgW, imgH))
		for iy := 0; iy < ny; iy++ {
			for ix := 0; ix < nx; ix++ {
				rho := tr.Densities[iy*nx+ix]
				if rho < 0 {
					rho = 0
				} else if rho > 1 {
					rho = 1
				}
				// High-contrast industrial cyan-steel density ramp on deep dark canvas
				col := color.RGBA{
					R: uint8(11 + rho*70),
					G: uint8(15 + rho*185),
					B: uint8(20 + rho*225),
					A: 255,
				}
				// Flip Y so top of rib is at top of image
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

	return layout.Inset{Top: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		area := clip.Rect{Max: sz}.Push(gtx.Ops)
		p.cachedSimpOp.Add(gtx.Ops)
		paint.PaintOp{}.Add(gtx.Ops)
		area.Pop()
		return layout.Dimensions{Size: sz}
	})
}

// Helper for thermal/ISAR heatmaps shared across panels.
func turboColor(t float64) color.RGBA {
	if math.IsNaN(t) || t < 0 {
		t = 0
	}
	if t > 1 {
		t = 1
	}
	// Smooth Turbo-like polynomial approximation
	r := math.Max(0, math.Min(1, 0.1357+t*(4.6153+t*(-42.6603+t*(132.1310+t*(-152.9423+t*59.2863))))))
	g := math.Max(0, math.Min(1, 0.0914+t*(2.2641+t*(1.4022+t*(-14.8726+t*(18.4264-t*6.8902))))))
	b := math.Max(0, math.Min(1, 0.1066+t*(12.7419+t*(-60.5820+t*(110.3627+t*(-89.9031+t*27.3482))))))
	return color.RGBA{R: uint8(r * 255), G: uint8(g * 255), B: uint8(b * 255), A: 255}
}
