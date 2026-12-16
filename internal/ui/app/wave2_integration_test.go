package app

import (
	"context"
	"math"
	"testing"
)

func TestWave2SuppressUpdatesLivePhysicsVLMAndMass(t *testing.T) {
	ctrl, err := NewControllerWithOptions(nil, ControllerOptions{
		SkipDefaultBuild: false,
		AsyncEvoInit:     false,
	})
	if err != nil {
		t.Fatalf("NewControllerWithOptions: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	ctx := context.Background()
	ctrl.RefreshLivePhysics(ctx)

	baseMass := ctrl.LiveMassRollup().SAWE.TotalMassKg
	baseSnap := ctrl.SnapshotLivePhysics()
	if baseMass <= 0 {
		t.Fatalf("expected positive baseline SAWE mass, got %.3f", baseMass)
	}
	if baseSnap.LiveAero.SRefM2 <= 0 {
		t.Fatalf("expected positive baseline SRef, got %.3f", baseSnap.LiveAero.SRefM2)
	}

	// Suppress the main wing (wing:0) and a discrete mass item, then verify
	// VLM SRef and unified SAWE mass both update.
	ctrl.ToggleFeatureSuppressed("wing:0", "Main Wing")
	if m := ctrl.Store.Snapshot(); m != nil && len(m.MassItems) > 0 && m.MassItems[0].ID != "" {
		ctrl.ToggleFeatureSuppressed("mass:"+m.MassItems[0].ID, m.MassItems[0].Name)
	}
	ctrl.CancelBackgroundRefresh()
	ctrl.RefreshLivePhysics(ctx)

	afterMass := ctrl.LiveMassRollup().SAWE.TotalMassKg
	afterSnap := ctrl.SnapshotLivePhysics()
	if math.Abs(afterMass-baseMass) < 1e-3 {
		t.Fatalf("expected suppressing mass item to change unified SAWE mass (before=%.3f, after=%.3f)", baseMass, afterMass)
	}
	if math.Abs(afterSnap.LiveAero.SRefM2-baseSnap.LiveAero.SRefM2) < 1e-3 {
		t.Fatalf("expected suppressing wing:0 to change live aero SRef (before=%.3f, after=%.3f)",
			baseSnap.LiveAero.SRefM2, afterSnap.LiveAero.SRefM2)
	}

	// Unsuppress and confirm restoration.
	ctrl.ResetFeatureVisibility()
	ctrl.CancelBackgroundRefresh()
	ctrl.RefreshLivePhysics(ctx)
	restoredMass := ctrl.LiveMassRollup().SAWE.TotalMassKg
	if math.Abs(restoredMass-baseMass) > 1e-2 {
		t.Fatalf("expected ResetFeatureVisibility to restore SAWE mass (want %.3f, got %.3f)", baseMass, restoredMass)
	}
}

func TestWave2ExportReportsConsumeA1SAWEAndA3Sweep(t *testing.T) {
	ctrl, err := NewControllerWithOptions(nil, ControllerOptions{
		SkipDefaultBuild: false,
		AsyncEvoInit:     false,
	})
	if err != nil {
		t.Fatalf("NewControllerWithOptions: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	ctx := context.Background()
	ctrl.RefreshLivePhysics(ctx)

	// Verify A6 SAWE export consumes A1 unified SAWE breakdown.
	liveSAWE := ctrl.LiveSAWEBreakdown()
	if len(liveSAWE.Rows) == 0 || liveSAWE.TotalMassKg <= 0 {
		t.Fatalf("expected populated A1 LiveSAWEBreakdown, got rows=%d total=%.3f", len(liveSAWE.Rows), liveSAWE.TotalMassKg)
	}
	exportedSAWE := ctrl.BuildSAWEMassExport()
	if math.Abs(exportedSAWE.TotalMassKg-liveSAWE.TotalMassKg) > 1e-4 {
		t.Fatalf("BuildSAWEMassExport TotalMassKg=%.3f != LiveSAWEBreakdown=%.3f",
			exportedSAWE.TotalMassKg, liveSAWE.TotalMassKg)
	}
	if len(exportedSAWE.Items) != len(liveSAWE.Rows) {
		t.Fatalf("BuildSAWEMassExport items=%d != LiveSAWEBreakdown rows=%d",
			len(exportedSAWE.Items), len(liveSAWE.Rows))
	}

	// Run A3 sweep + coupled trim and verify A6 polar/stability exports consume them.
	sweep, err := ctrl.RunAeroSweep(ctx)
	if err != nil || sweep == nil || len(sweep.Points) == 0 {
		t.Fatalf("RunAeroSweep failed: res=%v err=%v", sweep, err)
	}
	polExport := ctrl.BuildAeroPolarsExport()
	if len(polExport.Points) == 0 {
		t.Fatal("BuildAeroPolarsExport returned zero points")
	}
	stabExport := ctrl.BuildStabilityExport()
	if !math.IsNaN(stabExport.CLAlpha) && stabExport.CLAlpha == 0 && sweep.Stability.CLAlpha != 0 {
		t.Fatal("BuildStabilityExport failed to populate CLAlpha from A3 sweep")
	}
}
