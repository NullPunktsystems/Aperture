// Package dfm delegates the 24-rule Design for Manufacturability (DFM) Release
// Gate validator and physical buildability engine to Gongjang-core/pkg/blueprint/dfm.
package dfm

import (
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	coredfm "github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/dfm"
)

type (
	Severity           = coredfm.Severity
	Finding            = coredfm.Finding
	AuditInput         = coredfm.AuditInput
	Report             = coredfm.Report
	BuildabilityStatus = coredfm.BuildabilityStatus
	BuildabilityReport = coredfm.BuildabilityReport
	BuildPart          = coredfm.BuildPart
	PlumbingRun        = coredfm.PlumbingRun
	BuildAssembly      = coredfm.BuildAssembly
)

const (
	SeverityHardBlock = coredfm.SeverityHardBlock
	SeverityBlock     = coredfm.SeverityBlock
	SeverityWarning   = coredfm.SeverityWarning

	StatusBuildable   = coredfm.StatusBuildable
	StatusWarnings    = coredfm.StatusWarnings
	StatusUnbuildable = coredfm.StatusUnbuildable
)

var (
	DefaultCleanAuditInput = coredfm.DefaultCleanAuditInput
	Validate               = coredfm.Validate
)

// Audit runs both the 24-rule manufacturing DFM gate (Validate) and the physical
// buildability & structural feasibility gate via Gongjang-core/pkg/blueprint/dfm.
func Audit(m *model.AircraftModel, hw *hardware.HardwareLayout, in AuditInput, allowPrototypeWaiver bool) Report {
	assy := AircraftToBuildAssembly(m, hw)
	return coredfm.Audit(&assy, in, allowPrototypeWaiver)
}
