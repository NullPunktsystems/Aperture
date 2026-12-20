package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/geom/airfoil"
)

const testSeligDatClarkY = `CLARK Y TEST
 1.000000  0.001260
 0.800000  0.036200
 0.500000  0.079000
 0.250000  0.091500
 0.100000  0.065900
 0.025000  0.033900
 0.000000  0.000000
 0.025000 -0.014700
 0.100000 -0.022600
 0.250000 -0.022500
 0.500000 -0.016000
 0.800000 -0.006800
 1.000000 -0.001260
`

func TestWave21ImportWingSeligDatPortableRoundTripAndUndo(t *testing.T) {
	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.Close()

	if err := ctrl.LoadReferenceAircraft("c172"); err != nil {
		t.Fatalf("LoadReferenceAircraft(c172): %v", err)
	}
	origSpec := ctrl.Store.Snapshot().Geometry.Wings[0].Sections[0].Airfoil

	tmpDir := t.TempDir()
	datPath := filepath.Join(tmpDir, "clarky_test.dat")
	if err := os.WriteFile(datPath, []byte(testSeligDatClarkY), 0o600); err != nil {
		t.Fatalf("write temp .dat: %v", err)
	}

	if err := ctrl.ImportWingSeligDatFromPath(0, datPath); err != nil {
		t.Fatalf("ImportWingSeligDatFromPath: %v", err)
	}

	snap := ctrl.Store.Snapshot()
	for i, sec := range snap.Geometry.Wings[0].Sections {
		if sec.Airfoil.Type != "selig" {
			t.Fatalf("section %d Airfoil.Type = %q, want selig", i, sec.Airfoil.Type)
		}
		if !strings.Contains(sec.Airfoil.FileRef, "\n") {
			t.Fatalf("section %d Airfoil.FileRef is not inline coordinates: %q", i, sec.Airfoil.FileRef)
		}
		if strings.Contains(sec.Airfoil.FileRef, datPath) {
			t.Fatalf("section %d Airfoil.FileRef must not depend on local path %q", i, datPath)
		}
	}

	// Verify Undo / Redo round-trip.
	if err := ctrl.UndoAny(); err != nil {
		t.Fatalf("UndoAny: %v", err)
	}
	if got := ctrl.Store.Snapshot().Geometry.Wings[0].Sections[0].Airfoil; got.Type != origSpec.Type || got.Code != origSpec.Code {
		t.Fatalf("after UndoAny Airfoil = %+v, want %+v", got, origSpec)
	}
	if err := ctrl.RedoAny(); err != nil {
		t.Fatalf("RedoAny: %v", err)
	}
	if got := ctrl.Store.Snapshot().Geometry.Wings[0].Sections[0].Airfoil; got.Type != "selig" || !strings.Contains(got.FileRef, "\n") {
		t.Fatalf("after RedoAny Airfoil = %+v, want inline selig", got)
	}

	// Delete source .dat file BEFORE saving to prove zero external path dependency.
	if err := os.Remove(datPath); err != nil {
		t.Fatalf("remove source .dat: %v", err)
	}

	savePath := filepath.Join(tmpDir, "portable_selig.aperture")
	if _, err := ctrl.SaveActiveProjectAs(context.Background(), savePath); err != nil {
		t.Fatalf("SaveActiveProjectAs: %v", err)
	}

	// Reset to blank canvas and reload saved .aperture.
	if err := ctrl.LoadReferenceAircraft("blank"); err != nil {
		t.Fatalf("LoadReferenceAircraft(blank): %v", err)
	}
	if len(ctrl.Store.Snapshot().Geometry.Wings) != 0 {
		t.Fatalf("expected blank scene to have 0 wings, got %d", len(ctrl.Store.Snapshot().Geometry.Wings))
	}

	if err := ctrl.OpenLocalProject(savePath, ""); err != nil {
		t.Fatalf("OpenLocalProject: %v", err)
	}
	reloaded := ctrl.Store.Snapshot()
	if len(reloaded.Geometry.Wings) == 0 || len(reloaded.Geometry.Wings[0].Sections) == 0 {
		t.Fatal("reloaded project missing wing sections")
	}
	reloadedSpec := reloaded.Geometry.Wings[0].Sections[0].Airfoil
	if reloadedSpec.Type != "selig" || !strings.Contains(reloadedSpec.FileRef, "\n") {
		t.Fatalf("reloaded airfoil not inline selig: %+v", reloadedSpec)
	}
	sec, err := airfoil.FromSpec(reloadedSpec, 41)
	if err != nil {
		t.Fatalf("airfoil.FromSpec on reloaded inline selig failed: %v", err)
	}
	if len(sec.Points) < 11 {
		t.Fatalf("expected reconstructed airfoil points >= 11, got %d", len(sec.Points))
	}
	ctrl.RebuildScene()
	if sc := ctrl.Scene(); sc == nil || sc.Primary == nil {
		t.Fatal("expected valid rebuilt scene after reloading portable selig airfoil")
	}
}

func TestWave21ImportWingSeligDatValidationErrors(t *testing.T) {
	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.Close()

	if err := ctrl.ImportWingSeligDatFromPath(-1, "/tmp/missing.dat"); err == nil {
		t.Fatal("expected error for negative wing index")
	}
	if err := ctrl.ImportWingSeligDatFromPath(99, "/tmp/missing.dat"); err == nil {
		t.Fatal("expected error for out-of-range wing index")
	}
	if err := ctrl.ImportWingSeligDatFromPath(0, ""); err == nil {
		t.Fatal("expected error for empty path")
	}

	badPath := filepath.Join(t.TempDir(), "corrupt.dat")
	if err := os.WriteFile(badPath, []byte("not a valid airfoil\nfoo bar\n"), 0o600); err != nil {
		t.Fatalf("write corrupt .dat: %v", err)
	}
	if err := ctrl.ImportWingSeligDatFromPath(0, badPath); err == nil {
		t.Fatal("expected parse error for corrupt .dat file")
	}
}
