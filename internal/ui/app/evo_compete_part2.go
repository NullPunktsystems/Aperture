package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/NullPunktsystems/Aperture/pkg/aero/highspeed"
	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/evo"
	"github.com/NullPunktsystems/Aperture/pkg/evo/neural"
	"github.com/NullPunktsystems/Aperture/pkg/flight"
	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/license"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// StartEvo launches evolutionary optimization asynchronously in a cancelable background goroutine.
// Optional overrides (e.g., ConstraintStudioState.BuildConfig) are applied outside Controller.mu
// so UI panels can safely merge variable locks, [Min, Max] bounds, target wing, and stall/fuel limits.
// It returns immediately (<1ms) so the Gio UI and 3D Vulkan viewport never freeze.
func (c *Controller) StartEvo(overrides ...func(evo.EvolutionConfig) evo.EvolutionConfig) bool {
	if err := evalgate.CheckFeature(evalgate.FeatureOptimize); err != nil {
		c.mu.Lock()
		c.LiveEvo.LastError = "Offline .nplic license required for Evolution Optimizer & MAP-Elites."
		c.mu.Unlock()
		c.NotifyLicenseRequired("EVO", "Evolution Optimizer, MAP-Elites, and sweeps require an offline .nplic license.")
		return false
	}
	m, _ := c.ActiveAircraftForPhysics()
	c.mu.Lock()
	if c.LiveEvo.Running {
		c.mu.Unlock()
		return false
	}
	c.ensureEvoDefaultsLocked()
	st := c.LiveEvo
	mach := c.AeroMach
	cfg := buildEvoConfig(st, mach)
	c.mu.Unlock()

	for _, fn := range overrides {
		if fn != nil {
			cfg = fn(cfg)
		}
	}

	c.mu.Lock()
	if c.LiveEvo.Running {
		c.mu.Unlock()
		return false
	}
	st = c.LiveEvo
	if cfg.Part != "" {
		st.Part = cfg.Part
	}

	totalGens := cfg.Generations
	if cfg.Part == evo.PartWingboxRibTopology && cfg.SIMPConfig != nil && cfg.SIMPConfig.MaxIter > 0 {
		totalGens = cfg.SIMPConfig.MaxIter
	}

	timeoutSec := max(45, min(600, totalGens*3))
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeoutSec)*time.Second)
	c.LiveEvo.runSeq++
	seq := c.LiveEvo.runSeq
	c.LiveEvo.Running = true
	c.LiveEvo.CancelRequested = false
	c.LiveEvo.CurrentGen = 0
	c.LiveEvo.TotalGens = totalGens
	c.LiveEvo.ProgressFrac = 0
	c.LiveEvo.ElapsedMS = 0
	c.LiveEvo.StartedAt = time.Now()
	c.LiveEvo.LiveBestLabel = "Evaluating baseline..."
	c.LiveEvo.LiveHistory = nil
	c.LiveEvo.TotalEvals = 0
	c.LiveEvo.SurrogateEvals = 0
	c.LiveEvo.ExactEvals = 0
	c.LiveEvo.SurrogateR2 = 0
	c.LiveEvo.EpistemicSigma = 0
	c.LiveEvo.LastError = ""
	c.LiveEvo.StatusNote = ""
	c.LiveEvo.AppliedNote = ""
	c.LiveEvo.ExportNote = ""
	c.LiveEvo.cancelFn = cancel
	c.mu.Unlock()

	c.MarkDirty(DirtyLayout)

	go func() {
		defer cancel()
		onProgress := func(ev evo.GenerationEvent) {
			frac := 0.0
			if ev.TotalGens > 0 {
				frac = math.Min(1.0, math.Max(0.0, float64(ev.Generation)/float64(ev.TotalGens)))
			}
			label := formatLiveBestMetric(st.Part, ev)
			c.mu.Lock()
			if c.LiveEvo.runSeq != seq {
				c.mu.Unlock()
				return
			}
			c.LiveEvo.CurrentGen = ev.Generation
			if ev.TotalGens > 0 {
				c.LiveEvo.TotalGens = ev.TotalGens
			}
			c.LiveEvo.ProgressFrac = frac
			c.LiveEvo.ElapsedMS = ev.ElapsedMS
			c.LiveEvo.LiveBestLabel = label
			c.LiveEvo.LiveHistory = append(c.LiveEvo.LiveHistory, ev)
			c.LiveEvo.SurrogateR2 = ev.SurrogateR2
			if ev.ScreenedCandidates > 0 {
				c.LiveEvo.SurrogateEvals += ev.ScreenedCandidates
			}
			if ev.ExactEvalsSaved > 0 {
				c.LiveEvo.TotalEvals = max(c.LiveEvo.TotalEvals, ev.ExactEvalsSaved+ev.Generation*max(4, cfg.PopSize/3))
			} else {
				c.LiveEvo.TotalEvals = ev.Generation * cfg.PopSize
			}
			c.LiveEvo.ExactEvals = max(1, c.LiveEvo.TotalEvals-ev.ExactEvalsSaved)
			c.mu.Unlock()
			c.MarkDirty(DirtyLayout | DirtyCharts)
		}

		res, err := evo.RunEvolution(ctx, m, cfg, onProgress)

		c.mu.Lock()
		if c.LiveEvo.runSeq != seq {
			c.mu.Unlock()
			return
		}
		c.LiveEvo.Running = false
		c.LiveEvo.CancelRequested = false
		c.LiveEvo.cancelFn = nil
		if err != nil {
			if errors.Is(err, context.Canceled) {
				c.LiveEvo.StatusNote = "Optimization canceled."
				c.LiveEvo.LastError = ""
			} else {
				c.LiveEvo.LastError = err.Error()
			}
		} else {
			c.LiveEvo.Result = res
			c.LiveEvo.ProgressFrac = 1.0
			c.LiveEvo.CurrentGen = c.LiveEvo.TotalGens
			c.LiveEvo.ElapsedMS = res.ElapsedMS
			c.updateEvoTelemetryFromResultLocked(res)
			c.LiveEvo.LastError = ""
			c.LiveEvo.StatusNote = ""
			c.LiveEvo.AppliedNote = ""
			c.Activity = append(c.Activity, ActivityEntry{
				Time:    time.Now(),
				Source:  "EVO",
				Message: fmt.Sprintf("Optimized %s via %s (score %.2f -> %.2f in %d ms)", st.Part, res.BackendUsed, res.Baseline.ScalarScore, res.Best.ScalarScore, res.ElapsedMS),
			})
		}
		c.mu.Unlock()
		c.MarkDirty(DirtyLayout | DirtyCharts)
	}()

	return true
}

func (c *Controller) updateEvoTelemetryFromResultLocked(res *evo.EvolutionResult) {
	if res == nil {
		return
	}
	if res.MAPElites != nil {
		c.LiveEvo.SurrogateEvals = res.MAPElites.SurrogateEvals
		c.LiveEvo.ExactEvals = res.MAPElites.ExactEvals
		c.LiveEvo.TotalEvals = res.MAPElites.SurrogateEvals + res.MAPElites.ExactEvals
		c.LiveEvo.SurrogateR2 = res.MAPElites.SurrogateR2
		if len(res.MAPElites.Cells) > 0 {
			sumSig := 0.0
			for _, cell := range res.MAPElites.Cells {
				sumSig += cell.UncertaintySigma
			}
			c.LiveEvo.EpistemicSigma = sumSig / float64(len(res.MAPElites.Cells))
		}
		return
	}
	if len(res.History) > 0 {
		last := res.History[len(res.History)-1]
		c.LiveEvo.SurrogateR2 = last.SurrogateR2
		c.LiveEvo.SurrogateEvals = last.ExactEvalsSaved
		c.LiveEvo.ExactEvals = max(len(res.History)*max(4, c.LiveEvo.PopSize), len(res.ParetoFront))
		c.LiveEvo.TotalEvals = c.LiveEvo.ExactEvals + c.LiveEvo.SurrogateEvals
	}
}

// CancelEvo stops any in-flight background optimization cleanly.
func (c *Controller) CancelEvo() {
	c.mu.Lock()
	cancel := c.LiveEvo.cancelFn
	if c.LiveEvo.Running && cancel != nil {
		c.LiveEvo.CancelRequested = true
		c.LiveEvo.LiveBestLabel = "Stopping..."
	}
	c.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	c.MarkDirty(DirtyLayout)
}

// ResetEvo cancels any active run and clears previous optimization results.
func (c *Controller) ResetEvo() {
	c.mu.Lock()
	cancel := c.LiveEvo.cancelFn
	c.LiveEvo.runSeq++
	c.LiveEvo.Running = false
	c.LiveEvo.CancelRequested = false
	c.LiveEvo.cancelFn = nil
	c.LiveEvo.CurrentGen = 0
	c.LiveEvo.TotalGens = 0
	c.LiveEvo.ProgressFrac = 0
	c.LiveEvo.ElapsedMS = 0
	c.LiveEvo.StartedAt = time.Time{}
	c.LiveEvo.LiveBestLabel = ""
	c.LiveEvo.LiveHistory = nil
	c.LiveEvo.Result = nil
	c.LiveEvo.LastError = ""
	c.LiveEvo.StatusNote = ""
	c.LiveEvo.AppliedNote = ""
	c.LiveEvo.ExportNote = ""
	c.LiveEvo.TotalEvals = 0
	c.LiveEvo.SurrogateEvals = 0
	c.LiveEvo.ExactEvals = 0
	c.LiveEvo.SurrogateR2 = 0
	c.LiveEvo.EpistemicSigma = 0
	c.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	c.MarkDirty(DirtyLayout | DirtyCharts)
}

// RunEvolutionNow executes pkg/evo.RunEvolution synchronously for headless CLI/IPC callers.
func (c *Controller) RunEvolutionNow() (*evo.EvolutionResult, error) {
	if err := evalgate.CheckFeature(evalgate.FeatureOptimize); err != nil {
		c.mu.Lock()
		c.LiveEvo.LastError = err.Error()
		c.mu.Unlock()
		c.MarkDirty(DirtyLayout | DirtyCharts)
		return nil, err
	}
	m, _ := c.ActiveAircraftForPhysics()
	c.mu.Lock()
	c.ensureEvoDefaultsLocked()
	st := c.LiveEvo
	mach := c.AeroMach
	c.mu.Unlock()

	cfg := buildEvoConfig(st, mach)

	timeoutSec := max(30, min(300, cfg.Generations*2))
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeoutSec)*time.Second)
	defer cancel()
	res, err := evo.RunEvolution(ctx, m, cfg, nil)

	c.mu.Lock()
	if err != nil {
		c.LiveEvo.LastError = err.Error()
	} else {
		c.LiveEvo.Result = res
		c.LiveEvo.TotalGens = cfg.Generations
		c.LiveEvo.CurrentGen = cfg.Generations
		c.LiveEvo.ProgressFrac = 1.0
		c.LiveEvo.ElapsedMS = res.ElapsedMS
		c.updateEvoTelemetryFromResultLocked(res)
		c.LiveEvo.LastError = ""
		c.LiveEvo.StatusNote = ""
		c.LiveEvo.AppliedNote = ""
		c.Activity = append(c.Activity, ActivityEntry{
			Time:    time.Now(),
			Source:  "EVO",
			Message: fmt.Sprintf("Evolved %s via %s (score %.3f -> %.3f in %d ms)", st.Part, res.BackendUsed, res.Baseline.ScalarScore, res.Best.ScalarScore, res.ElapsedMS),
		})
	}
	c.mu.Unlock()
	c.MarkDirty(DirtyLayout | DirtyCharts)
	return res, err
}

// ApplyEvoCandidate commits any selected evolved candidate (champion, MAP-Elites niche,
// or Hall-of-Fame entry) to Store as a reversible Undo checkpoint.
func (c *Controller) ApplyEvoCandidate(cand evo.Candidate, label string) error {
	cmd := evo.ApplyCandidateToModel(c.Store.Snapshot(), cand)
	if cmd == nil {
		return fmt.Errorf("candidate has no model command")
	}
	if err := c.CommitEditInteractive(cmd); err != nil {
		return err
	}
	tag := strings.TrimSpace(label)
	if tag == "" {
		tag = cand.ID
	}
	c.mu.Lock()
	c.LiveEvo.AppliedNote = fmt.Sprintf("Applied %s (rev %.12s — Undo with Ctrl+Z)", tag, string(c.Store.Snapshot().Revision))
	c.mu.Unlock()
	c.MarkDirty(DirtyLayout | DirtySceneGeom | DirtyCharts)
	return nil
}

// ApplyBestEvoCandidate commits the best evolved candidate to Store as a reversible Undo checkpoint
// without blocking the UI thread (rebuilds 3D scene immediately and runs physics refresh asynchronously).
func (c *Controller) ApplyBestEvoCandidate() error {
	c.mu.RLock()
	res := c.LiveEvo.Result
	c.mu.RUnlock()
	if res == nil {
		return fmt.Errorf("no evolution result to apply")
	}
	return c.ApplyEvoCandidate(res.Best, "best design")
}

// RevertEvoToBaseline restores the pre-optimization baseline candidate as a reversible edit,
// or falls back to Undo when no result is loaded.
func (c *Controller) RevertEvoToBaseline() error {
	c.mu.RLock()
	res := c.LiveEvo.Result
	c.mu.RUnlock()
	if res != nil && len(res.Baseline.Genome) > 0 {
		if err := c.ApplyEvoCandidate(res.Baseline, "baseline"); err != nil {
			return err
		}
		c.mu.Lock()
		c.LiveEvo.AppliedNote = fmt.Sprintf("Reverted to baseline (rev %.12s)", string(c.Store.Snapshot().Revision))
		c.mu.Unlock()
		return nil
	}
	if err := c.Undo(); err != nil {
		return err
	}
	c.mu.Lock()
	c.LiveEvo.AppliedNote = fmt.Sprintf("Reverted via Undo (rev %.12s)", string(c.Store.Snapshot().Revision))
	c.mu.Unlock()
	return nil
}

// ExportEvoGenomeJSON writes the selected candidate genome and metrics as formatted JSON
// inside a temp-contained directory and records the export path on LiveEvoState.
func (c *Controller) ExportEvoGenomeJSON(cand evo.Candidate) (string, error) {
	if err := evalgate.CheckFeature(evalgate.FeatureAeroReport); err != nil {
		c.mu.Lock()
		c.LiveEvo.ExportNote = "Offline .nplic license required to export JSON/CSV reports."
		c.mu.Unlock()
		c.NotifyLicenseRequired("EXPORT", "CSV/JSON polar and genome report exports require an offline .nplic license.")
		return "", err
	}
	if len(cand.Genome) == 0 && cand.Topology == nil {
		return "", fmt.Errorf("candidate has no genome to export")
	}
	payload := struct {
		Part       evo.PartKind       `json:"part"`
		ID         string             `json:"id"`
		Generation int                `json:"generation"`
		Score      float64            `json:"scalar_score"`
		Genome     []float64          `json:"genome"`
		Metrics    map[string]float64 `json:"metrics"`
		ExportedAt string             `json:"exported_at"`
	}{
		Part:       cand.Part,
		ID:         cand.ID,
		Generation: cand.Generation,
		Score:      cand.ScalarScore,
		Genome:     cand.Genome,
		Metrics:    cand.Metrics,
		ExportedAt: time.Now().UTC().Format(time.RFC3339),
	}
	raw, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return "", err
	}
	outDir := filepath.Join(os.TempDir(), "aperture-evo")
	if err := os.MkdirAll(outDir, 0o700); err != nil {
		return "", err
	}
	safeID := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, cand.ID)
	if safeID == "" {
		safeID = "champion"
	}
	outPath := filepath.Join(outDir, fmt.Sprintf("genome_%s_%s.json", cand.Part, safeID))
	if err := os.WriteFile(outPath, raw, 0o600); err != nil {
		return "", err
	}
	c.mu.Lock()
	c.LiveEvo.ExportNote = "Exported genome JSON: " + outPath
	c.mu.Unlock()
	c.MarkDirty(DirtyLayout)
	return outPath, nil
}

// SynthesizeInverseAirframe generates a 12D starting airframe from mission targets using
// neural.DefaultSuite().GenerateInverseAirframe, falling back to exact physics-based
// Breguet/Raymer sizing closure when InverseDesigner-v1 weights are not yet embedded.
func (c *Controller) SynthesizeInverseAirframe(in neural.InverseDesignerInput, minTW float64) (neural.InverseDesignerOutput, string) {
	if err := evalgate.CheckFeature(evalgate.FeatureOptimize); err != nil {
		c.mu.Lock()
		c.ensureEvoDefaultsLocked()
		c.LiveEvo.InverseNote = "Offline .nplic license required for Mission Inverse Designer."
		c.mu.Unlock()
		c.NotifyLicenseRequired("EVO", "Mission Inverse Designer requires an offline .nplic license.")
		return neural.InverseDesignerOutput{}, "Locked (Free Evaluation)"
	}
	if minTW < 0.25 {
		minTW = 0.25
	} else if minTW > 1.80 {
		minTW = 1.80
	}
	out, err := neural.DefaultSuite().GenerateInverseAirframe(in)
	source := "Neural (InverseDesigner-v1)"
	if err != nil {
		out = inverseAirframePhysicsFallback(in, minTW)
		source = "Physics Sizing Fallback"
	} else {
		// Honor explicit Min T/W floor from UI
		estMTOW := math.Max(4500.0, in.PayloadKg/0.18)
		minThrustKN := estMTOW * 9.80665 * minTW * 1e-3
		if out.ThrustTotalKN < minThrustKN {
			out.ThrustTotalKN = minThrustKN
		}
	}
	c.mu.Lock()
	c.ensureEvoDefaultsLocked()
	c.LiveEvo.InverseInput = in
	c.LiveEvo.InverseMinTW = minTW
	cp := out
	c.LiveEvo.InverseOutput = &cp
	c.LiveEvo.InverseSource = source
	c.LiveEvo.InverseNote = fmt.Sprintf("Synthesized via %s — Span %.1fm · Sref %.1fm² · Sweep %.0f° · Thrust %.0fkN",
		source, out.SpanM, out.SRefM2, out.LESweepDeg, out.ThrustTotalKN)
	c.mu.Unlock()
	c.MarkDirty(DirtyLayout)
	return out, source
}

func inverseAirframePhysicsFallback(in neural.InverseDesignerInput, minTW float64) neural.InverseDesignerOutput {
	clamp := func(v, lo, hi float64) float64 {
		if v < lo {
			return lo
		}
		if v > hi {
			return hi
		}
		return v
	}
	mach := clamp(in.CruiseMach, 0.25, 2.50)
	rangeKm := clamp(in.RangeKm, 300.0, 12000.0)
	targetRCS := clamp(in.TargetFrontalRCSDBSM, -40.0, 20.0)
	maxG := clamp(in.MaxG, 2.5, 11.0)
	payloadKg := clamp(in.PayloadKg, 150.0, 25000.0)
	runwayM := clamp(in.RunwayM, 400.0, 3500.0)
	ceilKm := clamp(in.ServiceCeilingKm, 4.0, 24.0)
	cfgType := int(math.Round(in.ConfigTypeID))

	st := atmo.DefaultISA().Sample(math.Min(ceilKm*0.75, 14.0) * 1000.0)
	vCruise := mach * st.SpeedOfSound
	stealthiness := clamp((-targetRCS+5.0)/45.0, 0.0, 1.0)

	var leSweepDeg, tcRoot, vtailCant, canardFrac float64
	switch cfgType {
	case 1:
		leSweepDeg = clamp(30.0+12.0*mach+8.0*stealthiness, 25.0, 52.0)
		tcRoot = clamp(0.068-0.015*mach, 0.038, 0.085)
		vtailCant = clamp(24.0+12.0*stealthiness, 22.0, 38.0)
	case 2:
		leSweepDeg = clamp(36.0+11.0*mach, 35.0, 56.0)
		tcRoot = clamp(0.060-0.012*mach, 0.036, 0.075)
		vtailCant = clamp(5.0+15.0*stealthiness, 0.0, 28.0)
		canardFrac = clamp(0.10+0.012*maxG, 0.10, 0.22)
	case 3:
		leSweepDeg = clamp(-18.0-8.0*math.Min(1.5, mach), -35.0, -12.0)
		tcRoot = clamp(0.065-0.010*mach, 0.042, 0.085)
		vtailCant = clamp(12.0+15.0*stealthiness, 0.0, 32.0)
		canardFrac = clamp(0.12+0.01*maxG, 0.12, 0.22)
	default:
		leSweepDeg = clamp(12.0+18.0*math.Max(0, mach-0.65), 8.0, 46.0)
		tcRoot = clamp(0.105-0.028*mach, 0.045, 0.12)
		vtailCant = clamp(22.0*stealthiness, 0.0, 30.0)
	}

	bpr := clamp(2.8-1.45*mach-0.55*stealthiness, 0.22, 4.5)
	tr := highspeed.EvaluateTransonic(mach, 0.35, tcRoot, math.Abs(leSweepDeg)*math.Pi/180.0, false)
	estLD := clamp(16.0-4.2*math.Max(0, mach-0.75)-40.0*tr.CDWave, 5.5, 18.0)
	tsfc := 2.2e-5
	fuelFrac := 1.0 - math.Exp(-(rangeKm*1000.0*9.80665*tsfc)/(math.Max(100.0, vCruise)*estLD))
	fuelFrac = clamp(fuelFrac*1.12, 0.14, 0.52)
	emptyFrac := clamp(0.46+0.012*(maxG-5.0)+0.04*stealthiness, 0.42, 0.62)
	payloadFrac := math.Max(0.08, 1.0-fuelFrac-emptyFrac)
	mtowKg := clamp(payloadKg/payloadFrac, 4500.0, 55000.0)

	qCruise := 0.5 * st.Rho * vCruise * vCruise
	wsTakeoff := clamp(runwayM*2.8, 1800.0, 7200.0)
	wsManeuver := clamp(qCruise*0.85/math.Max(2.0, maxG*0.6), 2200.0, 7500.0)
	ws := math.Min(wsTakeoff, wsManeuver)
	sref := clamp((mtowKg*9.80665)/math.Max(1200.0, ws), 16.0, 120.0)

	ar := clamp(5.8-1.8*mach+0.4*(rangeKm/3000.0), 2.1, 7.5)
	if cfgType == 2 {
		ar = clamp(ar*0.78, 1.9, 3.6)
	}
	span := math.Sqrt(sref * ar)
	taper := clamp(0.45-0.08*mach-0.08*stealthiness, 0.18, 0.55)
	fineness := clamp(7.5+3.0*mach+1.2*stealthiness, 6.5, 14.0)
	lengthM := clamp(10.5+0.28*math.Pow(mtowKg, 0.34)+1.8*mach, 10.0, 26.0)
	twReq := math.Max(minTW, clamp(0.32+0.32*mach+0.035*maxG+180.0/math.Max(500.0, runwayM), 0.35, 1.35))
	thrustTotalKN := (mtowKg * 9.80665 * twReq) * 1e-3
	cgPctMAC := clamp(0.24+0.015*(maxG-3.0)+0.02*stealthiness, 0.22, 0.38)

	return neural.InverseDesignerOutput{
		LengthM:       lengthM,
		SpanM:         span,
		SRefM2:        sref,
		LESweepDeg:    leSweepDeg,
		Taper:         taper,
		TCRoot:        tcRoot,
		VTailCantDeg:  vtailCant,
		CanardFrac:    canardFrac,
		Fineness:      fineness,
		ThrustTotalKN: thrustTotalKN,
		BPR:           bpr,
		CGPctMAC:      cgPctMAC,
	}
}

// ApplyInverseAirframe commits the synthesized 12D inverse airframe parameters to the live
// AircraftModel as a reversible Undo/Redo command.
func (c *Controller) ApplyInverseAirframe(out neural.InverseDesignerOutput) error {
	cur := c.Store.Snapshot()
	origSnapshot, err := cur.Clone()
	if err != nil {
		return err
	}
	cmd := &model.FuncCommand{
		CmdID: "evo:apply:inverse_airframe",
		Desc:  fmt.Sprintf("Apply Inverse-Designed Airframe (Span %.1fm, Sweep %.1f deg, Thrust %.0fkN)", out.SpanM, out.LESweepDeg, out.ThrustTotalKN),
		Paths: []string{"geometry.wings", "geometry.fuselages", "propulsion", "ref"},
		DoFn: func(m *model.AircraftModel) error {
			halfSpan := math.Max(2.5, out.SpanM*0.5)
			taper := math.Max(0.15, math.Min(0.85, out.Taper))
			sweepRad := out.LESweepDeg * math.Pi / 180.0
			tc := math.Max(0.03, math.Min(0.16, out.TCRoot))
			sRef := math.Max(8.0, out.SRefM2)
			rootChord := (sRef / math.Max(2.0, out.SpanM)) * (2.0 / (1.0 + taper))
			tipChord := rootChord * taper

			// Update main wing
			for wi := range m.Geometry.Wings {
				w := &m.Geometry.Wings[wi]
				if w.Role == "main_wing" || w.Role == "wing" || wi == 0 {
					if len(w.Sections) >= 2 {
						last := len(w.Sections) - 1
						for si := 0; si <= last; si++ {
							eta := float64(si) / float64(last)
							w.Sections[si].SpanY = halfSpan * eta
							w.Sections[si].Chord = rootChord + (tipChord-rootChord)*eta
							w.Sections[si].SweepRad = sweepRad
							w.Sections[si].Airfoil.ThickMax = tc
						}
						if ew, err := component.EvaluateWing(*w, 17); err == nil && ew.Metrics.PlanformArea > 0 {
							m.Ref.SRef = ew.Metrics.PlanformArea
							m.Ref.BRef = ew.Metrics.Span
							m.Ref.CRef = ew.Metrics.MAC
							cgFrac := math.Max(0.18, math.Min(0.45, out.CGPctMAC))
							m.Ref.MRCCAD = math3d.Vec3{
								X: ew.Metrics.MACLE.X + cgFrac*ew.Metrics.MAC,
								Y: ew.Metrics.MACLE.Y,
								Z: ew.Metrics.MACLE.Z,
							}
						}
					}
					break
				}
			}

			// Update V-tail cant if present
			cantRad := out.VTailCantDeg * math.Pi / 180.0
			for wi := range m.Geometry.Wings {
				w := &m.Geometry.Wings[wi]
				if w.Role == "vtail" || w.Role == "vstab" {
					dihed := math.Pi/2.0 - cantRad
					for si := range w.Sections {
						w.Sections[si].Dihedral = dihed
					}
				}
			}

			// Scale primary fuselage length & fineness
			if len(m.Geometry.Fuselages) > 0 && len(m.Geometry.Fuselages[0].Sections) >= 2 {
				f := &m.Geometry.Fuselages[0]
				x0 := f.Sections[0].StationX
				curLen := math.Max(2.0, f.Sections[len(f.Sections)-1].StationX-x0)
				targetLen := math.Max(6.0, math.Min(35.0, out.LengthM))
				scaleL := targetLen / curLen
				maxD := 0.0
				for _, sec := range f.Sections {
					if sec.Width > maxD {
						maxD = sec.Width
					}
				}
				scaleD := 1.0
				if maxD > 0.2 && out.Fineness > 4.0 {
					scaleD = math.Max(0.70, math.Min(1.35, (targetLen/out.Fineness)/maxD))
				}
				for si := range f.Sections {
					f.Sections[si].StationX = x0 + (f.Sections[si].StationX-x0)*scaleL
					f.Sections[si].Width *= scaleD
					f.Sections[si].Height *= scaleD
				}
			}

			// Scale propulsion thrust & BPR
			if len(m.Propulsion) > 0 {
				perEngN := (math.Max(10.0, out.ThrustTotalKN) * 1000.0) / float64(len(m.Propulsion))
				for pi := range m.Propulsion {
					m.Propulsion[pi].MaxThrustN = perEngN
					if out.BPR > 0.1 {
						m.Propulsion[pi].BypassRatio = out.BPR
					}
				}
			}
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			restored, err := origSnapshot.Clone()
			if err != nil {
				return err
			}
			*m = *restored
			return nil
		},
	}
	if err := c.CommitEditInteractive(cmd); err != nil {
		return err
	}
	c.mu.Lock()
	c.LiveEvo.InverseNote = fmt.Sprintf("Applied inverse airframe (rev %.12s — Undo with Ctrl+Z)", string(c.Store.Snapshot().Revision))
	c.mu.Unlock()
	c.MarkDirty(DirtyLayout | DirtySceneGeom | DirtyCharts)
	return nil
}

// AutoTuneFBW synthesizes MIL-STD-1797A Level-1 FBW pitch/roll/yaw PID gains using
// neural.DefaultSuite().SynthesizeFBWGains (with analytic pole-placement fallback when
// FBWAutotuner-v1 weights are not yet embedded), commits them undoably to m.FCS.Gains,
// and refreshes live 6-DOF eigenmodes and Bode stability margins immediately.
func (c *Controller) AutoTuneFBW() (*FBWAutoTuneResult, error) {
	if err := evalgate.CheckFeature(license.FeatureNeural); err != nil {
		c.NotifyLicenseRequired("AI", "AI Auto-FBW Tune requires an offline .nplic license.")
		return nil, err
	}
	m, _ := c.ActiveAircraftForPhysics()
	c.mu.RLock()
	massKg := math.Max(500.0, c.LiveMass.MassKg)
	if massKg <= 500.0 && len(m.MassItems) > 0 {
		sum := 0.0
		for _, it := range m.MassItems {
			sum += it.MassKg
		}
		if sum > 500.0 {
			massKg = sum
		}
	}
	mach := c.AeroMach
	if mach <= 0.1 {
		mach = 0.85
	}
	clAlpha := c.LiveAero.CLAlpha
	if clAlpha <= 0.5 {
		clAlpha = 4.2
	}
	cmAlpha := c.LiveAero.CmAlpha
	if cmAlpha == 0 {
		cmAlpha = -0.35
	}
	hq := c.LiveFlight.HQ
	c.mu.RUnlock()

	span := math.Max(4.0, m.Ref.BRef)
	mac := math.Max(0.8, m.Ref.CRef)
	sRef := math.Max(8.0, m.Ref.SRef)
	sweepDeg := 28.0
	if len(m.Geometry.Wings) > 0 && len(m.Geometry.Wings[0].Sections) > 0 {
		sweepDeg = m.Geometry.Wings[0].Sections[0].SweepRad * 180.0 / math.Pi
	}
	ixx := math.Max(1000.0, massKg*span*span*0.018)
	iyy := math.Max(2000.0, massKg*mac*mac*0.45)
	izz := math.Max(2500.0, ixx+iyy*0.85)

	in := neural.FBWAutotunerInput{
		MassKg:     massKg,
		SpanM:      span,
		MACM:       mac,
		SRefM2:     sRef,
		CGPctMAC:   0.30,
		LESweepDeg: sweepDeg,
		CLAlpha:    clAlpha,
		CmAlpha:    cmAlpha,
		CnBeta:     0.12,
		VTailArmM:  math.Max(2.5, mac*1.8),
		Ixx:        ixx,
		Iyy:        iyy,
		Izz:        izz,
		Mach:       mach,
	}

	out, err := neural.DefaultSuite().SynthesizeFBWGains(in)
	source := "Neural (FBWAutotuner-v1)"
	if err != nil {
		source = "Analytic Pole-Placement"
		out = fbwPolePlacementFallback(in, hq)
	}

	// Commit undoable FCS gains update to AircraftModel
	oldArch := m.FCS.Architecture
	oldGains := make(map[string]float64, len(m.FCS.Gains))
	for k, v := range m.FCS.Gains {
		oldGains[k] = v
	}
	cmd := &model.FuncCommand{
		CmdID: "fcs:ai_autotune",
		Desc:  fmt.Sprintf("AI Auto-FBW Tune (%s): Kp=%.2f Kd=%.2f Kr=%.2f", source, out.OptKpPitch, out.OptKdPitch, out.OptYawDamperKr),
		Paths: []string{"fcs.architecture", "fcs.gains"},
		DoFn: func(target *model.AircraftModel) error {
			target.FCS.Architecture = "fbw_ndi"
			if target.FCS.Gains == nil {
				target.FCS.Gains = make(map[string]float64, 5)
			}
			target.FCS.Gains["kp_pitch"] = out.OptKpPitch
			target.FCS.Gains["kd_pitch"] = out.OptKdPitch
			target.FCS.Gains["yaw_damper_kr"] = out.OptYawDamperKr
			target.FCS.Gains["roll_kp"] = out.OptRollKp
			target.FCS.Gains["aoa_limit_deg"] = out.OptAoALimitDeg
			return nil
		},
		UndoFn: func(target *model.AircraftModel) error {
			target.FCS.Architecture = oldArch
			restored := make(map[string]float64, len(oldGains))
			for k, v := range oldGains {
				restored[k] = v
			}
			target.FCS.Gains = restored
			return nil
		},
	}
	if err := c.CommitEditInteractive(cmd); err != nil {
		return nil, err
	}

	// Recompute true open-loop Bode margins honestly from the active aircraft's
	// linearized dynamics and newly committed m.FCS.Gains without fabricating HQ levels.
	updatedM, _ := c.ActiveAircraftForPhysics()
	var lm *flight.LinearModel
	c.mu.RLock()
	coupled := c.LiveFlight.Coupled
	trimRes := c.LiveFlight.TrimRes
	hqCur := c.LiveFlight.HQ
	c.mu.RUnlock()
	if coupled != nil && coupled.Sim != nil && trimRes != nil {
		lm = flight.Linearize12(coupled.Sim, trimRes.State, trimRes.Input)
	}
	newMargins := computeOpenLoopPitchBode(lm, hqCur, updatedM.FCS.Gains)

	c.mu.Lock()
	c.LiveFlight.EnvLimits.AlphaMaxRad = out.OptAoALimitDeg * math.Pi / 180.0
	c.LiveFlight.Margins = newMargins
	marginNote := fmt.Sprintf("GM=%.1fdB PM=%.1fdeg", newMargins.GainMarginDB, newMargins.PhaseMarginDeg)
	if math.IsInf(newMargins.GainMarginDB, 1) {
		marginNote = fmt.Sprintf("GM=Inf PM=%.1fdeg", newMargins.PhaseMarginDeg)
	}
	res := &FBWAutoTuneResult{
		Output: out,
		Source: source,
		Summary: fmt.Sprintf("%s | Kp=%.2f Kd=%.2f Kr=%.2f Roll=%.2f AoA=%.1fdeg (%s)",
			source, out.OptKpPitch, out.OptKdPitch, out.OptYawDamperKr, out.OptRollKp, out.OptAoALimitDeg, marginNote),
		TunedAtRev: updatedM.Revision,
	}
	c.LiveEvo.LastFBWTune = res
	c.Activity = append(c.Activity, ActivityEntry{
		Time:    time.Now(),
		Source:  "FBW",
		Message: "AI Auto-FBW Tune: " + res.Summary,
	})
	c.mu.Unlock()
	c.MarkDirty(DirtyLayout | DirtyCharts)
	return res, nil
}
