package dfm

import (
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/refdata"
)

func TestEvaluateBuildabilityAdapter(t *testing.T) {
	m, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}
	rep := EvaluateBuildability(m, nil)
	if !rep.Buildable || rep.BlockerCount != 0 {
		t.Fatalf("expected C172 buildable, got %+v", rep)
	}

	// Detached wing must fail with BUILD-ATTACH-001.
	m.Geometry.Wings[0].OriginCAD.Y += 2.5
	repBad := EvaluateBuildability(m, nil)
	if repBad.Buildable || repBad.Status != StatusUnbuildable || len(repBad.FailingComponentIDs) == 0 {
		t.Fatalf("expected detached wing UNBUILDABLE, got %+v", repBad)
	}
}
