package app

import (
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/blueprint/dfm"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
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
		if !sum.Buildable || sum.BlockerCount != 0 || (sum.Status != dfm.StatusBuildable && sum.Status != dfm.StatusWarnings) {
			t.Errorf("reference %q expected buildable (BUILDABLE/WARNINGS) with 0 blockers, got %s (%d blockers): %+v",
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

	// Verify cached BuildabilitySnapshot + ShowBuildabilityHighlight scene wiring.
	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	if !ctrl.ShowBuildabilityHighlight.Load() {
		t.Fatal("expected ShowBuildabilityHighlight to default to true")
	}
	if err := ctrl.SetModel(m); err != nil {
		t.Fatalf("SetModel(detached): %v", err)
	}
	rep := ctrl.BuildabilitySnapshot()
	if rep.Buildable || rep.Status != dfm.StatusUnbuildable || len(rep.FailingComponentIDs) == 0 {
		t.Fatalf("expected cached UNBUILDABLE snapshot after SetModel, got %+v", rep)
	}
	sc := ctrl.Scene()
	if sc == nil || len(sc.FailingComponentIDs) == 0 || len(sc.FailingComps) == 0 {
		t.Fatalf("expected Scene.FailingComponentIDs & FailingComps populated when highlight=true, got %+v", sc)
	}
	ctrl.SetShowBuildabilityHighlight(false)
	scOff := ctrl.Scene()
	if len(scOff.FailingComponentIDs) != 0 || len(scOff.FailingComps) != 0 {
		t.Fatalf("expected Scene failing highlights cleared when highlight=false, got ids=%v comps=%v",
			scOff.FailingComponentIDs, scOff.FailingComps)
	}
}
