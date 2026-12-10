package app

import (
	"testing"

	"github.com/cinderflaer/aperture/pkg/blueprint/dfm"
	"github.com/cinderflaer/aperture/pkg/refdata"
)

func TestBuildabilitySummaryReferenceAircraftAndDetachedWing(t *testing.T) {
	refs := []string{"ref1_c172", "ref2_b747", "ref3_f16", "ref4_hale", "5thgen"}
	for _, id := range refs {
		ctrl, err := NewController(nil)
		if err != nil {
			t.Fatalf("NewController: %v", err)
		}
		if err := ctrl.LoadReferenceAircraft(id); err != nil {
			t.Fatalf("LoadReferenceAircraft(%q): %v", id, err)
		}
		sum := ctrl.BuildabilitySummary()
		if !sum.Buildable || sum.Status != dfm.StatusBuildable || sum.BlockerCount != 0 {
			t.Errorf("reference %q expected BUILDABLE with 0 blockers, got %s (%d blockers): %+v",
				id, sum.Status, sum.BlockerCount, sum.Findings)
		}
	}

	// Detached wing must immediately report UNBUILDABLE.
	m, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}
	m.Geometry.Wings[0].OriginCAD.Y += 2.5
	sum := EvaluateBuildabilitySummary(m, nil)
	if sum.Buildable || sum.Status != dfm.StatusUnbuildable || sum.BlockerCount == 0 {
		t.Fatalf("expected detached wing to be UNBUILDABLE, got %+v", sum)
	}
	if sum.Headline == "" {
		t.Fatal("expected non-empty headline")
	}
}
