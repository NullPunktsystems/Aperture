package stkui

import (
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/NullPunktsystems/santokki/stk"

	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
)

const (
	smokeViewportW = 1440
	smokeViewportH = 900
)

func smokeOutputDir(t *testing.T) string {
	t.Helper()
	if dir := os.Getenv("APERTURE_UI_SMOKE_DIR"); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir APERTURE_UI_SMOKE_DIR %q: %v", dir, err)
		}
		return dir
	}
	return t.TempDir()
}

func cloneViewportImage(sh *Shell) *image.RGBA {
	sh.vp.mu.Lock()
	defer sh.vp.mu.Unlock()
	src := sh.vp.vkImg
	if src == nil && sh.vp.fb != nil {
		src = sh.vp.fb.Image
	}
	if src == nil {
		return nil
	}
	b := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	copy(dst.Pix, src.Pix)
	return dst
}

func imageLuminanceVariance(img *image.RGBA) float64 {
	if img == nil {
		return 0
	}
	b := img.Bounds()
	n := b.Dx() * b.Dy()
	if n == 0 {
		return 0
	}
	var sum, sumSq float64
	for y := b.Min.Y; y < b.Max.Y; y++ {
		rowOff := img.PixOffset(b.Min.X, y)
		for x := 0; x < b.Dx(); x++ {
			off := rowOff + x*4
			lum := 0.2126*float64(img.Pix[off]) +
				0.7152*float64(img.Pix[off+1]) +
				0.0722*float64(img.Pix[off+2])
			sum += lum
			sumSq += lum * lum
		}
	}
	mean := sum / float64(n)
	variance := sumSq/float64(n) - mean*mean
	if variance < 0 {
		return 0
	}
	return variance
}

func imageMeanAbsDiff(a, b *image.RGBA) float64 {
	if a == nil || b == nil || a.Bounds() != b.Bounds() || len(a.Pix) != len(b.Pix) || len(a.Pix) == 0 {
		return 0
	}
	var sum float64
	for i := 0; i < len(a.Pix); i += 4 {
		sum += math.Abs(float64(a.Pix[i]) - float64(b.Pix[i]))
		sum += math.Abs(float64(a.Pix[i+1]) - float64(b.Pix[i+1]))
		sum += math.Abs(float64(a.Pix[i+2]) - float64(b.Pix[i+2]))
	}
	return sum / float64((len(a.Pix)/4)*3)
}

func captureSmokeFrame(t *testing.T, sh *Shell, outDir, filename string) *image.RGBA {
	t.Helper()
	sh.syncState()
	sh.App().StepFrame(smokeViewportW, smokeViewportH, 1.0)
	// Step a second frame with snapshot capture so viewport backdrop and state settle.
	snap := sh.App().StepFrameSnapshot(smokeViewportW, smokeViewportH, 1.0)
	if snap == nil || len(snap.Nodes) == 0 {
		t.Fatalf("%s: expected non-empty LayoutSnapshot", filename)
	}
	if violations := CheckLayoutInvariants(snap); len(violations) > 0 {
		for _, v := range violations {
			t.Errorf("%s: layout violation: %s", filename, v.String())
		}
		t.Fatalf("%s: %d layout-invariant violation(s)", filename, len(violations))
	}

	img := cloneViewportImage(sh)
	if img == nil || img.Bounds().Empty() {
		t.Fatalf("%s: expected non-empty swrast RGBA frame", filename)
	}
	variance := imageLuminanceVariance(img)
	if variance <= 0 {
		t.Fatalf("%s: expected non-blank swrast frame (pixel variance > 0), got %.6f", filename, variance)
	}

	outPath := filepath.Join(outDir, filename)
	f, err := os.Create(outPath)
	if err != nil {
		t.Fatalf("%s: create %q: %v", filename, outPath, err)
	}
	if err := png.Encode(f, img); err != nil {
		_ = f.Close()
		t.Fatalf("%s: png.Encode: %v", filename, err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("%s: close %q: %v", filename, outPath, err)
	}

	// Verify the written PNG is valid and readable.
	rf, err := os.Open(outPath)
	if err != nil {
		t.Fatalf("%s: reopen %q: %v", filename, outPath, err)
	}
	cfg, err := png.DecodeConfig(rf)
	_ = rf.Close()
	if err != nil {
		t.Fatalf("%s: png.DecodeConfig: %v", filename, err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		t.Fatalf("%s: invalid decoded PNG dimensions %dx%d", filename, cfg.Width, cfg.Height)
	}
	t.Logf("%s: %dx%d variance=%.2f path=%s", filename, cfg.Width, cfg.Height, variance, outPath)
	return img
}

// TestSmokePlaytestFiveFlows runs the 5 fixed headless core-loop flows using
// deterministic CPU swrast and writes 5 PNG screenshots (to APERTURE_UI_SMOKE_DIR
// when set, or t.TempDir() during regular go test).
func TestSmokePlaytestFiveFlows(t *testing.T) {
	t.Setenv("APERTURE_FORCE_SWRAST", "1")

	outDir := smokeOutputDir(t)
	tmpSaveDir := t.TempDir()

	ctrl, err := uiapp.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	t.Cleanup(func() { ctrl.Close() })

	ctrl.ShowLeftDock = true
	ctrl.ShowRightDock = true
	ctrl.ShowBottomDock = false

	sh, err := NewShell(ctrl, "", false, nil)
	if err != nil {
		t.Fatalf("NewShell: %v", err)
	}
	t.Cleanup(func() { sh.Close() })

	// Force deterministic CPU swrast (no Vulkan GPU dependency in headless smoke).
	sh.vp.mu.Lock()
	sh.vp.vkTried = true
	sh.vp.vk = nil
	sh.vp.mu.Unlock()

	// Enable core-loop focus mode (Viewport + Feature Tree + Inspector + Basic Primitives).
	sh.SetCoreLoopFocus(true)
	if !sh.CoreLoopFocus() {
		t.Fatal("expected SetCoreLoopFocus(true) to enable core-loop focus mode")
	}

	var (
		nextOpenPath string
		nextSavePath string
	)
	withMockFilePickers(t,
		func(title, filterLabel, pattern string) (string, error) {
			return nextOpenPath, nil
		},
		func(title, defaultName, filterLabel, pattern string) (string, error) {
			if nextSavePath != "" {
				return nextSavePath, nil
			}
			return filepath.Join(tmpSaveDir, defaultName), nil
		},
	)

	// Flow 1: 01_startup.png — Fresh app launch (Blank Canvas).
	sh.actions["file_new_blank"](stk.Event{Action: "file_new_blank"})
	sh.syncState()
	_ = captureSmokeFrame(t, sh, outDir, "01_startup.png")

	// Flow 2: 02_empty_scene.png — Confirmed empty scene with clean viewport & inspector state.
	emptySnap := ctrl.Store.Snapshot()
	if len(emptySnap.Geometry.Fuselages) != 0 || len(emptySnap.Geometry.Wings) != 0 || len(emptySnap.Geometry.Nacelles) != 0 {
		t.Fatalf("02_empty_scene: expected 0 parts, got fus=%d wing=%d nac=%d",
			len(emptySnap.Geometry.Fuselages), len(emptySnap.Geometry.Wings), len(emptySnap.Geometry.Nacelles))
	}
	if ctrl.SelectedComp != 0 {
		t.Fatalf("02_empty_scene: expected no selection, got comp=%d", ctrl.SelectedComp)
	}
	imgEmpty := captureSmokeFrame(t, sh, outDir, "02_empty_scene.png")

	// Flow 3: 03_add_fuselage.png — Insert Fuselage + select it (Inspector + 3D viewport visible).
	sh.actions["tree_add_fuselage"](stk.Event{Action: "tree_add_fuselage"})
	sh.actions["tree_select_part"](stk.Event{Action: "tree_select_part", Value: "fus:0"})
	sh.vp.FitSelectedOrScene(smokeViewportW, smokeViewportH)
	sh.syncState()

	fusSnap := ctrl.Store.Snapshot()
	if len(fusSnap.Geometry.Fuselages) != 1 {
		t.Fatalf("03_add_fuselage: expected 1 fuselage, got %d", len(fusSnap.Geometry.Fuselages))
	}
	if ctrl.SelectedComp == 0 {
		t.Fatal("03_add_fuselage: expected fuselage to be selected")
	}
	imgFus := captureSmokeFrame(t, sh, outDir, "03_add_fuselage.png")
	if diff := imageMeanAbsDiff(imgEmpty, imgFus); diff <= 0 {
		t.Fatalf("03_add_fuselage: expected rendered frame to differ from empty scene, got diff=%.6f", diff)
	}

	// Flow 4: 04_add_wing.png — Insert Wing + select it (Inspector + Feature Tree updated).
	sh.actions["tree_add_wing"](stk.Event{Action: "tree_add_wing"})
	sh.actions["tree_select_part"](stk.Event{Action: "tree_select_part", Value: "wing:0"})
	sh.vp.FitSelectedOrScene(smokeViewportW, smokeViewportH)
	sh.syncState()

	wingSnap := ctrl.Store.Snapshot()
	if len(wingSnap.Geometry.Fuselages) != 1 || len(wingSnap.Geometry.Wings) != 1 {
		t.Fatalf("04_add_wing: expected 1 fuselage + 1 wing, got fus=%d wing=%d",
			len(wingSnap.Geometry.Fuselages), len(wingSnap.Geometry.Wings))
	}
	if ctrl.SelectedComp == 0 {
		t.Fatal("04_add_wing: expected wing to be selected")
	}
	if len(sh.partCompIDs) < 2 {
		t.Fatalf("04_add_wing: expected Feature Tree to list >= 2 parts, got %d", len(sh.partCompIDs))
	}
	imgWing := captureSmokeFrame(t, sh, outDir, "04_add_wing.png")
	if diff := imageMeanAbsDiff(imgFus, imgWing); diff <= 0 {
		t.Fatalf("04_add_wing: expected rendered frame to differ from fuselage-only scene, got diff=%.6f", diff)
	}

	// Flow 5: 05_save_reload.png — Save .aperture to temp file, New, reload saved file, verify state.
	savePath := filepath.Join(tmpSaveDir, "smoke_playtest.aperture")
	nextSavePath = savePath
	sh.actions["file_save"](stk.Event{Action: "file_save"})
	sh.syncState()
	if ctrl.Dirty() {
		t.Fatal("05_save_reload: expected file_save to clear Dirty()")
	}
	if info, err := os.Stat(savePath); err != nil || info.Size() == 0 {
		t.Fatalf("05_save_reload: expected non-empty saved .aperture at %q: err=%v", savePath, err)
	}

	// Clear to blank canvas and verify zero state leak.
	sh.actions["file_new_blank"](stk.Event{Action: "file_new_blank"})
	sh.syncState()
	clearedSnap := ctrl.Store.Snapshot()
	if len(clearedSnap.Geometry.Fuselages) != 0 || len(clearedSnap.Geometry.Wings) != 0 {
		t.Fatalf("05_save_reload: expected empty scene after New, got fus=%d wing=%d",
			len(clearedSnap.Geometry.Fuselages), len(clearedSnap.Geometry.Wings))
	}

	// Reload saved .aperture file and verify geometry & UI state match.
	nextOpenPath = savePath
	sh.actions["file_open"](stk.Event{Action: "file_open"})
	sh.vp.FitSelectedOrScene(smokeViewportW, smokeViewportH)
	sh.syncState()

	reloaded := ctrl.Store.Snapshot()
	if len(reloaded.Geometry.Fuselages) != 1 || len(reloaded.Geometry.Wings) != 1 {
		t.Fatalf("05_save_reload: reloaded geometry mismatch: got fus=%d wing=%d, want 1/1",
			len(reloaded.Geometry.Fuselages), len(reloaded.Geometry.Wings))
	}
	if len(sh.partCompIDs) < 2 {
		t.Fatalf("05_save_reload: expected Feature Tree to restore >= 2 parts, got %d", len(sh.partCompIDs))
	}
	_ = captureSmokeFrame(t, sh, outDir, "05_save_reload.png")
}
