package server

import (
	"context"
	"testing"
)

func TestIntegratedServerAndAeroComputeSmoke(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	srv, err := StartIntegrated(ctx)
	if err != nil {
		t.Fatalf("StartIntegrated: %v", err)
	}
	defer srv.Close()

	client := srv.NewIntegratedClient()
	defer client.Close()

	health, err := client.Health(ctx)
	if err != nil {
		t.Fatalf("Health: %v", err)
	}
	if health.Status != "ok" || health.ProjectCount < 3 {
		t.Fatalf("unexpected health: %+v", health)
	}

	res, err := client.Compute(ctx, "c172", ComputeAero, map[string]any{
		"mach":      0.25,
		"alpha_deg": 4.0,
	})
	if err != nil {
		t.Fatalf("RunCompute(aero): %v", err)
	}
	if res.Status != "completed" || len(res.Data) == 0 {
		t.Fatalf("unexpected aero compute result: %+v", res)
	}
}
