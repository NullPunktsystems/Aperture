package main

import (
	"fmt"

	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/panels"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/dfm"
	"github.com/NullPunktsystems/Gongjang-core/pkg/license"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/workbench"
)

func (s *ideShell) buildWorkbenchStatusItems() []workbench.StatusItem {
	fm := s.ctrl.LastMetrics()
	ms := float64(fm.TotalNs) / 1e6
	perfLabel := formatStatusBarPerfLabel(ms, s.smoothedFPS)

	syncText := "Synced"
	unitsTone := components.ToneNeutral
	if s.ctrl.IsComputing() {
		syncText = "Solving..."
	} else if hasErr, hasWarn, summary := s.ctrl.SolverErrorStatus(); hasErr {
		syncText = summary
		unitsTone = components.ToneCritical
	} else if hasWarn {
		syncText = summary
		unitsTone = components.ToneCaution
	}

	bRep := s.ctrl.BuildabilitySnapshot()
	bLabel := "BUILDABLE"
	bTone := components.ToneNeutral
	switch bRep.Status {
	case dfm.StatusUnbuildable:
		bLabel = fmt.Sprintf("UNBUILDABLE (%d)", bRep.BlockerCount)
		bTone = components.ToneCritical
	case dfm.StatusWarnings:
		bLabel = fmt.Sprintf("WARNINGS (%d)", bRep.WarningCount)
		bTone = components.ToneCaution
	}

	backendLbl := s.ctrl.RenderBackendLabel
	if backendLbl == "" {
		backendLbl = "CPU: swrast"
	}
	gpuPerf := backendLbl + " · " + perfLabel
	if s.ctrl.Shading == swrast.ShadingPathTrace {
		samples, hasGPU := s.ctrl.LiveRTProgress()
		rtText := "RT CPU"
		if hasGPU {
			if samples >= panels.LiveRTMaxSamples {
				rtText = fmt.Sprintf("RT %d spp", panels.LiveRTMaxSamples)
			} else {
				rtText = fmt.Sprintf("RT %d/%d", samples, panels.LiveRTMaxSamples)
			}
		}
		gpuPerf = backendLbl + " · " + rtText
	}

	unitsSync := s.th.Units.String() + " · " + syncText
	licLabel, licSev := license.FormatEditionBadge(s.ctrl.LicenseStatus())
	if licSev == "warn" || licSev == "critical" {
		unitsSync += " · " + licLabel
	}

	return []workbench.StatusItem{
		{
			Label:    bLabel,
			Priority: 0,
			Tone:     bTone,
			OnClick: func() {
				s.ctrl.OpenBottomDrawerTab(uiapp.DrawerTabProblems)
				s.ctrl.MarkDirty(uiapp.DirtyLayout)
			},
		},
		{
			Label:      gpuPerf,
			ShortLabel: perfLabel,
			Priority:   1,
			AlignRight: true,
		},
		{
			Label:      unitsSync,
			ShortLabel: s.th.Units.String(),
			Priority:   0,
			Tone:       unitsTone,
			AlignRight: true,
			OnClick: func() {
				s.th.CycleUnits()
				s.SavePreferencesAsync()
				s.ctrl.MarkDirty(uiapp.DirtyTheme | uiapp.DirtyLayout)
			},
		},
	}
}
