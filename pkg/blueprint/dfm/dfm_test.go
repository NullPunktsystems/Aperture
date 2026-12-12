package dfm

import (
	"testing"

	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/standards"
)

func TestDFM24RuleDefectInjection(t *testing.T) {
	clean := DefaultCleanAuditInput("AS-TEST-57-101", "AL 7075-T6")
	rep := Validate(clean, false)
	if !rep.Passed || rep.HardBlocks != 0 || rep.Warnings != 0 || rep.ReleaseStatus != standards.ReleaseProduction {
		t.Fatalf("expected clean input to pass with 0 findings, got %+v", rep)
	}

	cases := []struct {
		ruleID string
		mutate func(*AuditInput)
		block  bool
	}{
		{"DFM-001", func(a *AuditInput) { a.InsideBendRadiusMM = 2.0 }, true},
		{"DFM-002", func(a *AuditInput) { a.FlangeLengthMM = 6.0 }, true},
		{"DFM-003", func(a *AuditInput) { a.HasBendRelief = false }, true},
		{"DFM-004", func(a *AuditInput) { a.HoleToBendDistMM = 4.0 }, true},
		{"DFM-005", func(a *AuditInput) { a.FastenerEdgeDistMM = 5.0 }, true},
		{"DFM-006", func(a *AuditInput) { a.FastenerPitchMM = 12.0 }, true},
		{"DFM-007", func(a *AuditInput) { a.ToolAccessClear = false }, true},
		{"DFM-008", func(a *AuditInput) { a.CountersinkDepthMM = 1.8 }, true},
		{"DFM-009", func(a *AuditInput) { a.PocketCornerRadiusMM = 1.0 }, true},
		{"DFM-010", func(a *AuditInput) { a.MinWallThicknessMM = 0.4 }, true},
		{"DFM-011", func(a *AuditInput) { a.HasImpossibleUndercut = true }, true},
		{"DFM-012", func(a *AuditInput) { a.PlyDropOffRatio = 0.12 }, true},
		{"DFM-013", func(a *AuditInput) { a.DrapingShearDeg = 22.0 }, false},
		{"DFM-014", func(a *AuditInput) { a.CoreChamferDeg = 45.0 }, true},
		{"DFM-015", func(a *AuditInput) { a.TrailingEdgeThickMM = 0.2 }, true},
		{"DFM-016", func(a *AuditInput) { a.MaxBRepGapM = 0.0005 }, true},
		{"DFM-017", func(a *AuditInput) { a.StaticClashMM = 0.8 }, true},
		{"DFM-018", func(a *AuditInput) { a.KinematicClashMM = 1.2 }, true},
		{"DFM-019", func(a *AuditInput) { a.MinStructuralMoS = -0.05 }, true},
		{"DFM-020", func(a *AuditInput) { a.FuelElecSepMM = 15.0 }, true},
		{"DFM-021", func(a *AuditInput) { a.PitotCleanRadiusMM = 80.0 }, false},
		{"DFM-022", func(a *AuditInput) { a.Has321ToolingHoles = false }, false},
		{"DFM-023", func(a *AuditInput) { a.SheetTextOverlaps = 2 }, true},
		{"DFM-024", func(a *AuditInput) { a.MaxBuyToFlyRatio = 22.0 }, false},
	}

	for _, tc := range cases {
		in := DefaultCleanAuditInput("AS-TEST-57-101", "AL 7075-T6")
		tc.mutate(&in)
		r := Validate(in, false)
		found := false
		for _, f := range r.Findings {
			if f.RuleID == tc.ruleID {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("defect injection for %s was NOT caught", tc.ruleID)
		}
		if tc.block && (r.Passed || r.ReleaseStatus == standards.ReleaseProduction) {
			t.Errorf("HARD_BLOCK rule %s failed to block PRODUCTION_RELEASE", tc.ruleID)
		}
	}
}
