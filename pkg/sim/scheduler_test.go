package sim

import (
	"bytes"
	"context"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
)

func TestSchedulerPriorityAndCancel(t *testing.T) {
	s := NewScheduler(2)
	defer s.Close()

	h := s.Submit(context.Background(), LaneInteractive, model.RunProvenance{SolverID: "test"}, func(ctx context.Context, report func(model.ProgressEvent)) (any, error) {
		report(model.ProgressEvent{Stage: "solve", Completed: 1, Total: 1})
		return 42, nil
	})
	res, err := h.Wait(context.Background())
	if err != nil || res.(int) != 42 || h.State() != JobCompleted {
		t.Fatalf("unexpected result: res=%v err=%v state=%s", res, err, h.State())
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	hc := s.Submit(ctx, LaneBackground, model.RunProvenance{SolverID: "cancel"}, func(ctx context.Context, _ func(model.ProgressEvent)) (any, error) {
		return nil, ctx.Err()
	})
	_, err = hc.Wait(context.Background())
	if err == nil || hc.State() != JobCancelled {
		t.Fatalf("expected cancelled job, got err=%v state=%s", err, hc.State())
	}
}

func TestRunCacheDiskAndMemory(t *testing.T) {
	dir := t.TempDir()
	key, err := model.ComputeProvenanceHash(model.ProvenanceInput{
		AircraftRev:   "rev:abc123",
		SolverID:      "aero.l2.vlm",
		SolverVersion: "1.0.0",
		Seed:          7,
	})
	if err != nil {
		t.Fatalf("ComputeProvenanceHash: %v", err)
	}
	c1 := NewRunCache(dir)
	want := []byte("deterministic-aerodb-payload")
	if err := c1.Put(key, want); err != nil {
		t.Fatalf("Put: %v", err)
	}
	c2 := NewRunCache(dir)
	got, ok := c2.Get(key)
	if !ok || !bytes.Equal(got, want) {
		t.Fatalf("disk cache miss/mismatch: ok=%v got=%q", ok, got)
	}
}
