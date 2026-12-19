package app

import (
	"fmt"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/model"
)

// SolverDiagnostic records an explicit solver error or warning surfaced to panels,
// the Problems drawer, and the workbench status bar.
type SolverDiagnostic struct {
	Solver   string // e.g. "VLM", "STRUCTURES"
	Severity string // "ERROR" or "WARN"
	Code     string // e.g. "SOLVER-AERO-001", "SOLVER-AERO-POLAR", "SOLVER-STRUCT-001"
	Message  string
}

func collectSolverDiagnostics(m *model.AircraftModel, aero LiveAeroState, structErr string) []SolverDiagnostic {
	var out []SolverDiagnostic
	if aero.SolverError != "" {
		out = append(out, SolverDiagnostic{
			Solver:   "VLM",
			Severity: "ERROR",
			Code:     "SOLVER-AERO-001",
			Message:  aero.SolverError,
		})
	}
	if aero.SolverWarning != "" {
		out = append(out, SolverDiagnostic{
			Solver:   "VLM",
			Severity: "WARN",
			Code:     "SOLVER-AERO-POLAR",
			Message:  aero.SolverWarning,
		})
	}
	if structErr != "" && (m == nil || len(m.Geometry.Wings) > 0) {
		out = append(out, SolverDiagnostic{
			Solver:   "STRUCTURES",
			Severity: "ERROR",
			Code:     "SOLVER-STRUCT-001",
			Message:  structErr,
		})
	}
	return out
}

func solverDiagnosticsToDFMFindings(diags []SolverDiagnostic) []DFMFinding {
	if len(diags) == 0 {
		return nil
	}
	out := make([]DFMFinding, 0, len(diags))
	for _, d := range diags {
		sev := strings.ToUpper(strings.TrimSpace(d.Severity))
		if sev == "" {
			sev = "WARN"
		}
		target := d.Solver + " Solver"
		out = append(out, DFMFinding{
			RuleID:   d.Code,
			Severity: sev,
			PartName: target,
			Message:  d.Message,
		})
	}
	return out
}

// SolverDiagnosticsSnapshot returns a race-safe copy of the latest solver diagnostics.
func (c *Controller) SolverDiagnosticsSnapshot() []SolverDiagnostic {
	if c == nil {
		return nil
	}
	c.mu.RLock()
	out := append([]SolverDiagnostic(nil), c.LiveAero.Diagnostics...)
	c.mu.RUnlock()
	return out
}

// LiveStructError returns the latest structural solver error message, if any.
func (c *Controller) LiveStructError() string {
	if c == nil {
		return ""
	}
	c.mu.RLock()
	errStr := c.LiveAero.StructSolverError
	c.mu.RUnlock()
	return errStr
}

// SolverErrorStatus reports whether any live solver currently has an ERROR or WARN
// diagnostic along with a compact status bar summary string.
func (c *Controller) SolverErrorStatus() (hasError bool, hasWarn bool, summary string) {
	if c == nil {
		return false, false, ""
	}
	c.mu.RLock()
	diags := c.LiveAero.Diagnostics
	errCount := 0
	warnCount := 0
	for _, d := range diags {
		switch strings.ToUpper(strings.TrimSpace(d.Severity)) {
		case "ERROR", "BLOCK", "FAULT":
			errCount++
		case "WARN", "WARNING":
			warnCount++
		}
	}
	c.mu.RUnlock()
	if errCount > 0 {
		if errCount == 1 {
			return true, warnCount > 0, "Solver Error"
		}
		return true, warnCount > 0, fmt.Sprintf("Solver Errors (%d)", errCount)
	}
	if warnCount > 0 {
		return false, true, fmt.Sprintf("Degraded (%d)", warnCount)
	}
	return false, false, ""
}

// SetSolverDiagnosticsForTest injects solver diagnostics and mirrors them into
// DFMFindings so Problems drawer and status bar tests can deterministically verify
// error surfacing without requiring synthetic geometry corruption.
func (c *Controller) SetSolverDiagnosticsForTest(aeroErr, aeroWarn, structErr string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.LiveAero.SolverError = aeroErr
	c.LiveAero.SolverWarning = aeroWarn
	c.LiveAero.StructSolverError = structErr
	diags := collectSolverDiagnostics(c.Store.Snapshot(), c.LiveAero, structErr)
	c.LiveAero.Diagnostics = diags
	filtered := make([]DFMFinding, 0, len(c.DFMFindings)+len(diags))
	for _, f := range c.DFMFindings {
		if !strings.HasPrefix(f.RuleID, "SOLVER-") {
			filtered = append(filtered, f)
		}
	}
	c.DFMFindings = append(filtered, solverDiagnosticsToDFMFindings(diags)...)
	c.mu.Unlock()
}
