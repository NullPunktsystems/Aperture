package panels

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sync"
	"time"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/santokki/widget"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/charts"
	"github.com/NullPunktsystems/Aperture/pkg/aero/staging"
	"github.com/NullPunktsystems/Gongjang-core/pkg/plot"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

// MissionStagingW8Snapshot holds a race-free read-only snapshot of the interactive
// multi-stage sounding rocket configurator & simulation outputs (#148).
type MissionStagingW8Snapshot struct {
	Computing      bool
	StageCount     int
	SelectedStage  int
	Config         staging.RocketConfig
	Result         *staging.SimulationResult
	LastError      string
	HasCustomRun   bool
}

// MissionStagingW8SubTab provides zero-value-safe interactive controls, staging
// event tables, and ascent/recovery trajectory charts for multi-stage sounding
// rockets (#148). Designed to be wired as a sub-tab in MissionPanel during Stage 2
// and reused directly inside Wave5AeroPanel.
type MissionStagingW8SubTab struct {
	mu           sync.RWMutex
	inited       bool
	stageCount   int
	selectedIdx  int
	cfg          staging.RocketConfig
	result       *staging.SimulationResult
	hasCustomRun bool
	computing    bool
	lastErr      string
	seq          uint64
	cancel       context.CancelFunc
	doneCh       chan struct{}

	// Gio widget state (UI thread only)
	ctrlList       widget.List
	rightList      widget.List
	stageCountEnum components.PropEnumState
	stageSelEnum   components.PropEnumState
	interstageEnum components.PropEnumState
	runClk         widget.Clickable
	resetClk       widget.Clickable

	slDryMass      widget.Float
	slPropMass     widget.Float
	slAvgThrust    widget.Float
	slBurnTime     widget.Float
	slSepDelay     widget.Float
	slIgnDelay     widget.Float
	slInterstageCD widget.Float
	slLaunchAngle  widget.Float
	slMainDeploy   widget.Float
	slDrogueRate   widget.Float
	slMainRate     widget.Float
	slWindMS       widget.Float

	chartAscent    charts.State
	chartStability charts.State
}

// NewMissionStagingW8SubTab constructs an initialized MissionStagingW8SubTab.
func NewMissionStagingW8SubTab() *MissionStagingW8SubTab {
	st := &MissionStagingW8SubTab{}
	st.ensureInit()
	return st
}

func (s *MissionStagingW8SubTab) ensureInit() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.inited {
		return
	}
	s.stageCount = 2
	s.selectedIdx = 0
	s.cfg = defaultW8StagingConfig(2)
	s.inited = true
}

func defaultW8StagingConfig(nStages int) staging.RocketConfig {
	if nStages < staging.MinStages {
		nStages = staging.MinStages
	}
	if nStages > staging.MaxStages {
		nStages = staging.MaxStages
	}
	allStages := []staging.StageSpec{
		{
			ID: "stage_1", Name: "Stage 1 Booster", LengthM: 0.95, OuterDiaM: 0.14,
			DryMassKg: 2.6, PropellantMassKg: 3.0, IspS: 225, BurnTimeS: 2.8, AverageThrustN: 2450,
			Fins: []staging.StageFinSetSpec{{Count: 4, RootChordM: 0.24, TipChordM: 0.12, SemiSpanM: 0.15, SweepDistM: 0.08, XRootLEFromStageFrontM: 0.66}},
			Interstage: staging.InterstageSpec{
				Kind: "conical", LengthM: 0.18, ForwardDiaM: 0.12, AftDiaM: 0.14,
				MassKg: 0.35, ExtraDragCD: 0.04, SeparationCoastDelayS: 1.0, IgnitionDelayS: 0.6,
			},
		},
		{
			ID: "stage_2", Name: "Stage 2 Sustainer", LengthM: 1.05, OuterDiaM: 0.12,
			DryMassKg: 2.0, PropellantMassKg: 1.9, IspS: 238, BurnTimeS: 3.4, AverageThrustN: 1320,
			Fins: []staging.StageFinSetSpec{{Count: 4, RootChordM: 0.18, TipChordM: 0.09, SemiSpanM: 0.12, SweepDistM: 0.07, XRootLEFromStageFrontM: 0.80}},
			Interstage: staging.InterstageSpec{
				Kind: "cylindrical", LengthM: 0.14, ForwardDiaM: 0.10, AftDiaM: 0.12,
				MassKg: 0.25, ExtraDragCD: 0.03, SeparationCoastDelayS: 1.0, IgnitionDelayS: 0.5,
			},
		},
		{
			ID: "stage_3", Name: "Stage 3 Upper", LengthM: 0.85, OuterDiaM: 0.10,
			DryMassKg: 1.4, PropellantMassKg: 1.1, IspS: 245, BurnTimeS: 2.9, AverageThrustN: 920,
			Fins: []staging.StageFinSetSpec{{Count: 4, RootChordM: 0.15, TipChordM: 0.07, SemiSpanM: 0.10, SweepDistM: 0.05, XRootLEFromStageFrontM: 0.65}},
			Interstage: staging.InterstageSpec{
				Kind: "cylindrical", LengthM: 0.12, ForwardDiaM: 0.09, AftDiaM: 0.10,
				MassKg: 0.18, ExtraDragCD: 0.02, SeparationCoastDelayS: 0.8, IgnitionDelayS: 0.4,
			},
		},
		{
			ID: "stage_4", Name: "Stage 4 Kick", LengthM: 0.70, OuterDiaM: 0.09,
			DryMassKg: 1.0, PropellantMassKg: 0.75, IspS: 252, BurnTimeS: 2.4, AverageThrustN: 760,
			Fins: []staging.StageFinSetSpec{{Count: 4, RootChordM: 0.13, TipChordM: 0.06, SemiSpanM: 0.09, SweepDistM: 0.04, XRootLEFromStageFrontM: 0.52}},
		},
	}

	stages := make([]staging.StageSpec, nStages)
	copy(stages, allStages[:nStages])
	// Top stage does not need an interstage above it.
	stages[nStages-1].Interstage = staging.InterstageSpec{}

	return staging.RocketConfig{
		Name:              fmt.Sprintf("%d-Stage Sounding Rocket", nStages),
		RefCaliberDiaM:    stages[0].OuterDiaM,
		Nose:              staging.NoseSpec{Law: "von_karman", LengthM: 0.45, MassKg: 0.65},
		PayloadMassKg:     1.2,
		Stages:            stages,
		LaunchAngleDeg:    88.0,
		LaunchRailLengthM: 6.0,
		WindSpeedMS:       4.0,
		Recovery: &staging.DualDeploySpec{
			MainDeployAltAGLM:     300.0,
			TargetDrogueDescentMS: 22.0,
			TargetMainDescentMS:   5.5,
			WindSpeedMS:           4.0,
		},
	}
}

func cloneRocketConfig(src staging.RocketConfig) staging.RocketConfig {
	out := src
	out.Stages = make([]staging.StageSpec, len(src.Stages))
	for i, st := range src.Stages {
		cp := st
		if len(st.Fins) > 0 {
			cp.Fins = append([]staging.StageFinSetSpec(nil), st.Fins...)
		}
		if len(st.ThrustCurve) > 0 {
			cp.ThrustCurve = append([]staging.ThrustSample(nil), st.ThrustCurve...)
		}
		out.Stages[i] = cp
	}
	if src.Recovery != nil {
		rec := *src.Recovery
		out.Recovery = &rec
	}
	return out
}

// Snapshot returns a concurrency-safe copy of the staging configuration and latest result.
// When no custom run has been executed yet, it falls back to ctrl.Wave5Snapshot().Staging.
func (s *MissionStagingW8SubTab) Snapshot(ctrl *app.Controller) MissionStagingW8Snapshot {
	if s == nil {
		return MissionStagingW8Snapshot{}
	}
	s.ensureInit()
	s.mu.RLock()
	out := MissionStagingW8Snapshot{
		Computing:     s.computing,
		StageCount:    s.stageCount,
		SelectedStage: s.selectedIdx,
		Config:        cloneRocketConfig(s.cfg),
		Result:        s.result,
		LastError:     s.lastErr,
		HasCustomRun:  s.hasCustomRun,
	}
	s.mu.RUnlock()

	if out.Result == nil && ctrl != nil {
		if w5 := ctrl.Wave5Snapshot(); w5.Staging != nil {
			out.Result = w5.Staging
		}
	}
	return out
}

// SetStageCount reconfigures the sounding rocket to 1..4 stages.
func (s *MissionStagingW8SubTab) SetStageCount(n int) {
	if s == nil {
		return
	}
	s.ensureInit()
	if n < staging.MinStages {
		n = staging.MinStages
	}
	if n > staging.MaxStages {
		n = staging.MaxStages
	}
	s.mu.Lock()
	s.stageCount = n
	s.cfg = defaultW8StagingConfig(n)
	if s.selectedIdx >= n {
		s.selectedIdx = n - 1
	}
	s.mu.Unlock()
}

// SetSelectedStage selects which stage [0..StageCount-1] is edited by sliders.
func (s *MissionStagingW8SubTab) SetSelectedStage(idx int) {
	if s == nil {
		return
	}
	s.ensureInit()
	s.mu.Lock()
	if idx < 0 {
		idx = 0
	}
	if idx >= len(s.cfg.Stages) {
		idx = len(s.cfg.Stages) - 1
	}
	s.selectedIdx = idx
	s.mu.Unlock()
}

// SetStageParams updates propulsion and mass properties of stage idx.
func (s *MissionStagingW8SubTab) SetStageParams(idx int, dryKg, propKg, avgThrustN, burnTimeS float64) {
	if s == nil {
		return
	}
	s.ensureInit()
	s.mu.Lock()
	if idx >= 0 && idx < len(s.cfg.Stages) {
		st := &s.cfg.Stages[idx]
		if finiteW8(dryKg) {
			st.DryMassKg = clampPanelFloat(dryKg, 0.3, 25.0)
		}
		if finiteW8(propKg) {
			st.PropellantMassKg = clampPanelFloat(propKg, 0.2, 40.0)
		}
		if finiteW8(avgThrustN) {
			st.AverageThrustN = clampPanelFloat(avgThrustN, 150.0, 12000.0)
		}
		if finiteW8(burnTimeS) {
			st.BurnTimeS = clampPanelFloat(burnTimeS, 0.5, 15.0)
		}
	}
	s.mu.Unlock()
}

// SetInterstageParams updates separation coast delay, ignition delay, adapter kind, and extra CD.
func (s *MissionStagingW8SubTab) SetInterstageParams(idx int, kind string, sepDelayS, ignDelayS, extraCD float64) {
	if s == nil {
		return
	}
	s.ensureInit()
	s.mu.Lock()
	if idx >= 0 && idx < len(s.cfg.Stages)-1 {
		is := &s.cfg.Stages[idx].Interstage
		if kind == "cylindrical" || kind == "conical" {
			is.Kind = kind
		}
		if finiteW8(sepDelayS) {
			is.SeparationCoastDelayS = clampPanelFloat(sepDelayS, 0.0, 6.0)
		}
		if finiteW8(ignDelayS) {
			is.IgnitionDelayS = clampPanelFloat(ignDelayS, 0.0, 6.0)
		}
		if finiteW8(extraCD) {
			is.ExtraDragCD = clampPanelFloat(extraCD, 0.0, 0.35)
		}
	}
	s.mu.Unlock()
}

// SetRecoveryParams updates launch angle, main chute deploy altitude, drogue/main descent rates, and wind.
func (s *MissionStagingW8SubTab) SetRecoveryParams(launchAngleDeg, mainDeployAltM, drogueRateMS, mainRateMS, windMS float64) {
	if s == nil {
		return
	}
	s.ensureInit()
	s.mu.Lock()
	if finiteW8(launchAngleDeg) {
		s.cfg.LaunchAngleDeg = clampPanelFloat(launchAngleDeg, 60.0, 90.0)
	}
	if s.cfg.Recovery == nil {
		s.cfg.Recovery = &staging.DualDeploySpec{}
	}
	if finiteW8(mainDeployAltM) {
		s.cfg.Recovery.MainDeployAltAGLM = clampPanelFloat(mainDeployAltM, 80.0, 1500.0)
	}
	if finiteW8(drogueRateMS) {
		s.cfg.Recovery.TargetDrogueDescentMS = clampPanelFloat(drogueRateMS, 10.0, 40.0)
	}
	if finiteW8(mainRateMS) {
		maxMain := math.Max(3.0, s.cfg.Recovery.TargetDrogueDescentMS-2.0)
		s.cfg.Recovery.TargetMainDescentMS = clampPanelFloat(mainRateMS, 2.5, maxMain)
	}
	if finiteW8(windMS) {
		w := clampPanelFloat(windMS, 0.0, 20.0)
		s.cfg.WindSpeedMS = w
		s.cfg.Recovery.WindSpeedMS = w
	}
	s.mu.Unlock()
}

// RunStagingAsync runs staging.SimulateStaging off the UI thread with cancellation,
// also updating ctrl.Wave5Snapshot().Staging when ctrl is non-nil.
func (s *MissionStagingW8SubTab) RunStagingAsync(ctrl *app.Controller) {
	if s == nil {
		return
	}
	s.ensureInit()

	s.mu.Lock()
	if s.cancel != nil {
		s.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.seq++
	mySeq := s.seq
	s.computing = true
	s.lastErr = ""
	doneCh := make(chan struct{})
	s.doneCh = doneCh
	cfg := cloneRocketConfig(s.cfg)
	s.mu.Unlock()

	if ctrl != nil {
		cfgCopy := cloneRocketConfig(cfg)
		ctrl.RunRocketStagingAsync(&cfgCopy, nil)
	}

	go func() {
		defer close(doneCh)
		defer cancel()

		var res *staging.SimulationResult
		var err error
		if ctx.Err() != nil {
			err = ctx.Err()
		} else {
			res, err = staging.SimulateStaging(cfg)
		}

		s.mu.Lock()
		if s.seq == mySeq {
			s.computing = false
			if err != nil {
				if !errors.Is(err, context.Canceled) {
					s.lastErr = err.Error()
				}
			} else {
				s.result = res
				s.hasCustomRun = true
				s.lastErr = ""
			}
		}
		s.mu.Unlock()

		if ctrl != nil {
			ctrl.MarkDirty(app.DirtyCharts | app.DirtyLayout)
		}
	}()
}

// WaitIdle blocks until the current async rocket staging job completes or timeout elapses.
func (s *MissionStagingW8SubTab) WaitIdle(timeout time.Duration) bool {
	if s == nil {
		return true
	}
	s.mu.RLock()
	busy := s.computing
	ch := s.doneCh
	s.mu.RUnlock()
	if !busy || ch == nil {
		return true
	}
	select {
	case <-ch:
		return true
	case <-time.After(timeout):
		return false
	}
}

// Layout renders the Multi-Stage Sounding Rocket configurator, separation audit,
// and ascent/recovery charts (#148). Ready to wire as Tab 4 of MissionPanel in Stage 2.
func (s *MissionStagingW8SubTab) Layout(gtx layout.Context, th *theme.Theme, ctrl *app.Controller) layout.Dimensions {
	s.ensureInit()
	snap := s.Snapshot(ctrl)

	selIdx := snap.SelectedStage
	if selIdx < 0 || selIdx >= len(snap.Config.Stages) {
		selIdx = 0
	}
	curStage := snap.Config.Stages[selIdx]
	rec := staging.DualDeploySpec{MainDeployAltAGLM: 300.0, TargetDrogueDescentMS: 22.0, TargetMainDescentMS: 5.5, WindSpeedMS: 4.0}
	if snap.Config.Recovery != nil {
		rec = *snap.Config.Recovery
	}

	components.SetSliderNorm(&s.slDryMass, curStage.DryMassKg, 0.3, 25.0)
	components.SetSliderNorm(&s.slPropMass, curStage.PropellantMassKg, 0.2, 40.0)
	components.SetSliderNorm(&s.slAvgThrust, curStage.AverageThrustN, 150.0, 12000.0)
	components.SetSliderNorm(&s.slBurnTime, curStage.BurnTimeS, 0.5, 15.0)
	components.SetSliderNorm(&s.slSepDelay, curStage.Interstage.SeparationCoastDelayS, 0.0, 6.0)
	components.SetSliderNorm(&s.slIgnDelay, curStage.Interstage.IgnitionDelayS, 0.0, 6.0)
	components.SetSliderNorm(&s.slInterstageCD, curStage.Interstage.ExtraDragCD, 0.0, 0.35)
	components.SetSliderNorm(&s.slLaunchAngle, snap.Config.LaunchAngleDeg, 60.0, 90.0)
	components.SetSliderNorm(&s.slMainDeploy, rec.MainDeployAltAGLM, 80.0, 1500.0)
	components.SetSliderNorm(&s.slDrogueRate, rec.TargetDrogueDescentMS, 10.0, 40.0)
	components.SetSliderNorm(&s.slMainRate, rec.TargetMainDescentMS, 2.5, 12.0)
	components.SetSliderNorm(&s.slWindMS, rec.WindSpeedMS, 0.0, 20.0)

	countLabels := []string{"1 Stage", "2 Stages", "3 Stages", "4 Stages"}
	stageLabels := make([]string, len(snap.Config.Stages))
	for i, st := range snap.Config.Stages {
		stageLabels[i] = st.Name
	}

	left := func(gtx layout.Context) layout.Dimensions {
		runLabel := "Simulate Multi-Stage Ascent"
		if snap.Computing {
			runLabel = "Simulating..."
		}
		rows := []layout.Widget{
			func(gtx layout.Context) layout.Dimensions {
				return components.PropCategoryHeader(gtx, th, nil, "Rocket Stack Config", true, nil)
			},
			func(gtx layout.Context) layout.Dimensions {
				return components.PropRowEnum(gtx, th, &s.stageCountEnum, "Stage Count", countLabels[snap.StageCount-1], countLabels, false, func(sel string) {
					for i, lbl := range countLabels {
						if lbl == sel {
							s.SetStageCount(i + 1)
							break
						}
					}
				})
			},
			func(gtx layout.Context) layout.Dimensions {
				return components.PropRowEnum(gtx, th, &s.stageSelEnum, "Edit Stage", stageLabels[selIdx], stageLabels, true, func(sel string) {
					for i, lbl := range stageLabels {
						if lbl == sel {
							s.SetSelectedStage(i)
							break
						}
					}
				})
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Dry Mass", fmt.Sprintf("%.2f kg", curStage.DryMassKg), &s.slDryMass, curStage.DryMassKg, 0.3, 25.0)
				if ev.Changed || ev.DragEnd {
					s.SetStageParams(selIdx, ev.Value, curStage.PropellantMassKg, curStage.AverageThrustN, curStage.BurnTimeS)
				}
				return dims
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Propellant", fmt.Sprintf("%.2f kg", curStage.PropellantMassKg), &s.slPropMass, curStage.PropellantMassKg, 0.2, 40.0)
				if ev.Changed || ev.DragEnd {
					s.SetStageParams(selIdx, curStage.DryMassKg, ev.Value, curStage.AverageThrustN, curStage.BurnTimeS)
				}
				return dims
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Avg Thrust", fmt.Sprintf("%.0f N", curStage.AverageThrustN), &s.slAvgThrust, curStage.AverageThrustN, 150.0, 12000.0)
				if ev.Changed || ev.DragEnd {
					s.SetStageParams(selIdx, curStage.DryMassKg, curStage.PropellantMassKg, ev.Value, curStage.BurnTimeS)
				}
				return dims
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Burn Time", fmt.Sprintf("%.1f s", curStage.BurnTimeS), &s.slBurnTime, curStage.BurnTimeS, 0.5, 15.0)
				if ev.Changed || ev.DragEnd {
					s.SetStageParams(selIdx, curStage.DryMassKg, curStage.PropellantMassKg, curStage.AverageThrustN, ev.Value)
				}
				return dims
			},
		}

		if selIdx < len(snap.Config.Stages)-1 {
			isKind := curStage.Interstage.Kind
			if isKind != "conical" {
				isKind = "cylindrical"
			}
			rows = append(rows,
				func(gtx layout.Context) layout.Dimensions {
					return components.PropCategoryHeader(gtx, th, nil, "Separation & Interstage", true, nil)
				},
				func(gtx layout.Context) layout.Dimensions {
					return components.PropRowEnum(gtx, th, &s.interstageEnum, "Adapter", isKind, []string{"cylindrical", "conical"}, false, func(sel string) {
						s.SetInterstageParams(selIdx, sel, curStage.Interstage.SeparationCoastDelayS, curStage.Interstage.IgnitionDelayS, curStage.Interstage.ExtraDragCD)
					})
				},
				func(gtx layout.Context) layout.Dimensions {
					dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Sep Delay", fmt.Sprintf("%.1f s", curStage.Interstage.SeparationCoastDelayS), &s.slSepDelay, curStage.Interstage.SeparationCoastDelayS, 0.0, 6.0)
					if ev.Changed || ev.DragEnd {
						s.SetInterstageParams(selIdx, isKind, ev.Value, curStage.Interstage.IgnitionDelayS, curStage.Interstage.ExtraDragCD)
					}
					return dims
				},
				func(gtx layout.Context) layout.Dimensions {
					dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Ign Delay", fmt.Sprintf("%.1f s", curStage.Interstage.IgnitionDelayS), &s.slIgnDelay, curStage.Interstage.IgnitionDelayS, 0.0, 6.0)
					if ev.Changed || ev.DragEnd {
						s.SetInterstageParams(selIdx, isKind, curStage.Interstage.SeparationCoastDelayS, ev.Value, curStage.Interstage.ExtraDragCD)
					}
					return dims
				},
				func(gtx layout.Context) layout.Dimensions {
					dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Interstage CD", fmt.Sprintf("%.3f", curStage.Interstage.ExtraDragCD), &s.slInterstageCD, curStage.Interstage.ExtraDragCD, 0.0, 0.35)
					if ev.Changed || ev.DragEnd {
						s.SetInterstageParams(selIdx, isKind, curStage.Interstage.SeparationCoastDelayS, curStage.Interstage.IgnitionDelayS, ev.Value)
					}
					return dims
				},
			)
		}

		rows = append(rows,
			func(gtx layout.Context) layout.Dimensions {
				return components.PropCategoryHeader(gtx, th, nil, "Launch & Dual-Deploy", true, nil)
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Launch Angle", fmt.Sprintf("%.1f deg", snap.Config.LaunchAngleDeg), &s.slLaunchAngle, snap.Config.LaunchAngleDeg, 60.0, 90.0)
				if ev.Changed || ev.DragEnd {
					s.SetRecoveryParams(ev.Value, rec.MainDeployAltAGLM, rec.TargetDrogueDescentMS, rec.TargetMainDescentMS, rec.WindSpeedMS)
				}
				return dims
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Main Deploy", fmt.Sprintf("%.0f m", rec.MainDeployAltAGLM), &s.slMainDeploy, rec.MainDeployAltAGLM, 80.0, 1500.0)
				if ev.Changed || ev.DragEnd {
					s.SetRecoveryParams(snap.Config.LaunchAngleDeg, ev.Value, rec.TargetDrogueDescentMS, rec.TargetMainDescentMS, rec.WindSpeedMS)
				}
				return dims
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Drogue Rate", fmt.Sprintf("%.1f m/s", rec.TargetDrogueDescentMS), &s.slDrogueRate, rec.TargetDrogueDescentMS, 10.0, 40.0)
				if ev.Changed || ev.DragEnd {
					s.SetRecoveryParams(snap.Config.LaunchAngleDeg, rec.MainDeployAltAGLM, ev.Value, rec.TargetMainDescentMS, rec.WindSpeedMS)
				}
				return dims
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Main Rate", fmt.Sprintf("%.1f m/s", rec.TargetMainDescentMS), &s.slMainRate, rec.TargetMainDescentMS, 2.5, 12.0)
				if ev.Changed || ev.DragEnd {
					s.SetRecoveryParams(snap.Config.LaunchAngleDeg, rec.MainDeployAltAGLM, rec.TargetDrogueDescentMS, ev.Value, rec.WindSpeedMS)
				}
				return dims
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Wind Speed", fmt.Sprintf("%.1f m/s", rec.WindSpeedMS), &s.slWindMS, rec.WindSpeedMS, 0.0, 20.0)
				if ev.Changed || ev.DragEnd {
					s.SetRecoveryParams(snap.Config.LaunchAngleDeg, rec.MainDeployAltAGLM, rec.TargetDrogueDescentMS, rec.TargetMainDescentMS, ev.Value)
				}
				return dims
			},
			func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return components.ToolButton(gtx, th, &s.runClk, runLabel, snap.Computing, func() {
								s.RunStagingAsync(ctrl)
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Inset{Left: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return components.ToolButton(gtx, th, &s.resetClk, "Reset", false, func() {
									s.SetStageCount(snap.StageCount)
								})
							})
						}),
					)
				})
			},
		)

		if snap.LastError != "" {
			rows = append(rows, func(gtx layout.Context) layout.Dimensions {
				return components.PropRowText(gtx, th, "Sim Error", snap.LastError, false)
			})
		}

		s.ctrlList.Axis = layout.Vertical
		return s.ctrlList.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
			return rows[i](gtx)
		})
	}

	right := func(gtx layout.Context) layout.Dimensions {
		if snap.Result == nil {
			msg := "Click 'Simulate Multi-Stage Ascent' to run 1..4-stage trajectory, separation stability, and dual-deploy recovery."
			if snap.Computing {
				msg = "Integrating multi-stage sounding rocket trajectory and dual-deploy recovery..."
			}
			return textLinesPanel(gtx, th, []string{msg})
		}
		res := snap.Result
		tVec := make([]float64, 0, len(res.Samples))
		altKm := make([]float64, 0, len(res.Samples))
		velMS := make([]float64, 0, len(res.Samples))
		stabCal := make([]float64, 0, len(res.Samples))
		machVec := make([]float64, 0, len(res.Samples))
		for _, pt := range res.Samples {
			tVec = append(tVec, pt.TimeS)
			altKm = append(altKm, pt.AltAGLM/1000.0)
			velMS = append(velMS, pt.VelMS)
			stabCal = append(stabCal, pt.StabilityCalibers)
			machVec = append(machVec, pt.Mach)
		}

		var evRows [][]components.TableCell
		for _, ev := range res.StagingEvents {
			tone := components.ToneNeutral
			if ev.PostSepCalibers < 1.0 {
				tone = components.ToneCritical
			}
			evRows = append(evRows, []components.TableCell{
				{Text: fmt.Sprintf("S%d->S%d", ev.FromStageIndex+1, ev.ToStageIndex+1)},
				{Text: fmt.Sprintf("%.1f s", ev.SeparationTimeS)},
				{Text: fmt.Sprintf("%.0f m", ev.AltitudeAGLM)},
				{Text: fmt.Sprintf("%.2f->%.2f", ev.PreSepCalibers, ev.PostSepCalibers), IsBadge: true, Tone: tone},
				{Text: fmt.Sprintf("%+.3f", ev.CoastSepDragJumpCD)},
			})
		}

		safeTxt := "SAFE"
		if !res.Safety.AllSafe {
			safeTxt = "LIMIT"
		}

		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return components.PropRowText(gtx, th, "Apogee AGL", fmt.Sprintf("%.0f m (t=%.1fs)", res.ApogeeAltAGLM, res.ApogeeTimeS), false)
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return components.PropRowText(gtx, th, "Peak Mach / V", fmt.Sprintf("M %.2f / %.0f m/s", res.MaxMach, res.MaxVelocityMS), true)
					}),
				)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return components.PropRowText(gtx, th, "Max Q / Accel", fmt.Sprintf("%.1f kPa / %.1f g", res.Safety.MaxQPa/1000.0, res.Safety.MaxAccelG), false)
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return components.PropRowText(gtx, th, "Min Stability", fmt.Sprintf("%.2f cal (%s)", res.Safety.MinStabilityCalibers, safeTxt), true)
					}),
				)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if res.Recovery == nil {
					return layout.Dimensions{}
				}
				dr := res.Recovery
				return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return components.PropRowText(gtx, th, "Drogue / Main Dia", fmt.Sprintf("%.2f m / %.2f m", dr.DrogueDiameterM, dr.MainDiameterM), false)
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return components.PropRowText(gtx, th, "Landing / Drift", fmt.Sprintf("%.1f m/s / %.0f m", dr.MainLandingVelMS, dr.TotalLateralWindDriftM), true)
					}),
				)
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return charts.LayoutInteractive(gtx, th, &s.chartAscent, plot.PlotSpec{
					Kind:  plot.KindLine,
					Title: "Multi-Stage Ascent Altitude & Velocity",
					XAxis: plot.AxisSpec{Label: "Time", Unit: "s"},
					YAxis: plot.AxisSpec{Label: "Alt [km] / Vel [x100 m/s]"},
					Series: []plot.SeriesData{
						{Name: "Altitude [km]", X: tVec, Y: altKm},
						{Name: "Velocity [x100 m/s]", X: tVec, Y: scaleSliceW8(velMS, 0.01)},
					},
				})
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return charts.LayoutInteractive(gtx, th, &s.chartStability, plot.PlotSpec{
					Kind:  plot.KindLine,
					Title: "Barrowman Stability Margin & Mach Number",
					XAxis: plot.AxisSpec{Label: "Time", Unit: "s"},
					YAxis: plot.AxisSpec{Label: "Calibers / Mach"},
					Series: []plot.SeriesData{
						{Name: "Stability [cal]", X: tVec, Y: stabCal},
						{Name: "Mach", X: tVec, Y: machVec},
					},
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if len(evRows) == 0 {
					return layout.Dimensions{}
				}
				return components.DenseGridTable(gtx, th,
					[]string{"Sep", "Time", "Alt", "Calibers", "dCD_sep"},
					[]float32{0.8, 0.8, 0.9, 1.2, 0.8},
					evRows,
				)
			}),
		)
	}

	return layoutW8SplitPane(gtx, left, right)
}

func scaleSliceW8(in []float64, factor float64) []float64 {
	out := make([]float64, len(in))
	for i, v := range in {
		out[i] = v * factor
	}
	return out
}
