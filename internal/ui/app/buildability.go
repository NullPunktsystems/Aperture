package app

import (
	"fmt"

	"github.com/cinderflaer/aperture/pkg/blueprint/dfm"
	"github.com/cinderflaer/aperture/pkg/hardware"
	"github.com/cinderflaer/aperture/pkg/model"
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

// EvaluateBuildabilitySummary evaluates physical buildability for m and optional hw
// and formats a concise industrial status headline for IDE docks and badges.
func EvaluateBuildabilitySummary(m *model.AircraftModel, hw *hardware.HardwareLayout) BuildabilitySummary {
	rep := dfm.EvaluateBuildability(m, hw)
	headline := fmt.Sprintf("BUILDABLE (0B/%dW)", rep.WarningCount)
	switch rep.Status {
	case dfm.StatusUnbuildable:
		headline = fmt.Sprintf("UNBUILDABLE (%dB/%dW)", rep.BlockerCount, rep.WarningCount)
	case dfm.StatusWarnings:
		headline = fmt.Sprintf("WARNINGS (0B/%dW)", rep.WarningCount)
	}
	return BuildabilitySummary{
		Buildable:           rep.Buildable,
		Status:              rep.Status,
		BlockerCount:        rep.BlockerCount,
		WarningCount:        rep.WarningCount,
		FailingComponentIDs: rep.FailingComponentIDs,
		Findings:            rep.Findings,
		Headline:            headline,
	}
}

// BuildabilitySummary evaluates the physical buildability gate for the controller's
// active AircraftModel snapshot and live hardware layout.
func (c *Controller) BuildabilitySummary() BuildabilitySummary {
	if c == nil || c.Store == nil {
		return EvaluateBuildabilitySummary(nil, nil)
	}
	snap := c.Store.Snapshot()
	c.mu.Lock()
	var hwSnap *hardware.HardwareLayout
	if c.LiveHardware != nil {
		hwSnap = c.LiveHardware.Clone()
	}
	c.mu.Unlock()
	return EvaluateBuildabilitySummary(snap, hwSnap)
}
