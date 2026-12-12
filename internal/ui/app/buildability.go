package app

import (
	"fmt"

	"github.com/NullPunktsystems/Aperture/pkg/blueprint/dfm"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

// BuildabilitySummary is the UI-facing snapshot of the physical buildability
// & structural feasibility gate for the active aircraft.
type BuildabilitySummary struct {
	Buildable           bool                   `json:"buildable"`
	Status              dfm.BuildabilityStatus `json:"status"`
	BlockerCount        int                    `json:"blocker_count"`
	WarningCount        int                    `json:"warning_count"`
	FailingComponentIDs []string               `json:"failing_component_ids,omitempty"`
	Findings            []dfm.Finding          `json:"findings,omitempty"`
	Headline            string                 `json:"headline"`
}

// BuildabilitySummaryFromReport formats a cached dfm.BuildabilityReport into a
// UI-facing BuildabilitySummary without re-evaluating geometry or hardware.
func BuildabilitySummaryFromReport(rep dfm.BuildabilityReport) BuildabilitySummary {
	status := rep.Status
	if status == "" {
		if rep.Buildable {
			status = dfm.StatusBuildable
		} else {
			status = dfm.StatusUnbuildable
		}
	}
	headline := fmt.Sprintf("BUILDABLE (0B/%dW)", rep.WarningCount)
	switch status {
	case dfm.StatusUnbuildable:
		headline = fmt.Sprintf("UNBUILDABLE (%dB/%dW)", rep.BlockerCount, rep.WarningCount)
	case dfm.StatusWarnings:
		headline = fmt.Sprintf("WARNINGS (0B/%dW)", rep.WarningCount)
	}
	return BuildabilitySummary{
		Buildable:           rep.Buildable,
		Status:              status,
		BlockerCount:        rep.BlockerCount,
		WarningCount:        rep.WarningCount,
		FailingComponentIDs: append([]string(nil), rep.FailingComponentIDs...),
		Findings:            append([]dfm.Finding(nil), rep.Findings...),
		Headline:            headline,
	}
}

// EvaluateBuildabilitySummary evaluates physical buildability for m and optional hw
// and formats a concise industrial status headline for IDE docks and badges.
func EvaluateBuildabilitySummary(m *model.AircraftModel, hw *hardware.HardwareLayout) BuildabilitySummary {
	return BuildabilitySummaryFromReport(dfm.EvaluateBuildability(m, hw))
}

// BuildabilitySnapshot returns a race-free copy of the cached LiveBuildability report
// updated on every RefreshLivePhysics / model / hardware change (never recomputed per frame).
func (c *Controller) BuildabilitySnapshot() dfm.BuildabilityReport {
	if c == nil {
		return dfm.EvaluateBuildability(nil, nil)
	}
	c.mu.RLock()
	rep := c.LiveBuildability
	if rep.Status != "" {
		rep.FailingComponentIDs = append([]string(nil), rep.FailingComponentIDs...)
		rep.Findings = append([]dfm.Finding(nil), rep.Findings...)
		c.mu.RUnlock()
		return rep
	}
	var hwSnap *hardware.HardwareLayout
	if c.LiveHardware != nil {
		hwSnap = c.LiveHardware.Clone()
	}
	st := c.Store
	c.mu.RUnlock()
	if st == nil {
		return dfm.EvaluateBuildability(nil, hwSnap)
	}
	return dfm.EvaluateBuildability(st.Snapshot(), hwSnap)
}

// BuildabilitySummary returns the cached UI-facing physical buildability summary.
func (c *Controller) BuildabilitySummary() BuildabilitySummary {
	return BuildabilitySummaryFromReport(c.BuildabilitySnapshot())
}

// SetShowBuildabilityHighlight toggles the 3D crimson failing-part highlight and rebuilds the scene.
func (c *Controller) SetShowBuildabilityHighlight(show bool) {
	if c == nil {
		return
	}
	if c.ShowBuildabilityHighlight.Swap(show) != show {
		c.RebuildScene()
	}
}
