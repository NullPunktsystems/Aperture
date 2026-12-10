package panels_test

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gioui.org/gpu/headless"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/cinderflaer/aperture/internal/ui/app"
	"github.com/cinderflaer/aperture/internal/ui/components"
	"github.com/cinderflaer/aperture/internal/ui/panels"
	"github.com/cinderflaer/aperture/internal/ui/theme"
	"github.com/cinderflaer/aperture/pkg/storage"
)

func TestPasswordStrengthScoring(t *testing.T) {
	cases := []struct {
		pw        string
		wantScore int
		wantLabel string
	}{
		{"", 0, "Empty"},
		{"short", 1, "Weak"},
		{"Aero2026", 2, "Fair"},
		{"AeroDesign2026!", 3, "Strong"},
		{"Correct-Horse-Battery-Staple-2026!", 4, "Very Strong"},
	}
	for _, tc := range cases {
		score, lbl, _ := panels.PasswordStrength(tc.pw)
		if score != tc.wantScore || lbl != tc.wantLabel {
			t.Fatalf("PasswordStrength(%q) = (%d, %q), want (%d, %q)", tc.pw, score, lbl, tc.wantScore, tc.wantLabel)
		}
	}
}

func TestStartScreenLayoutResponsiveAndThemes(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()
	defer ctrl.WipeSecretsOnShutdown()

	dir := t.TempDir()
	// Seed one plaintext and one encrypted project for realistic list rendering.
	bundle := ctrl.BuildProjectBundle()
	bundle.Manifest.Name = "F-16 Agile Baseline"
	if err := storage.SaveProjectBundleFile(filepath.Join(dir, "f16-baseline.aperture"), bundle); err != nil {
		t.Fatalf("SaveProjectBundleFile: %v", err)
	}
	if err := storage.SaveProjectEncrypted(filepath.Join(dir, "blackbird-mk9.aperture"), bundle, "VaultPass-2026!"); err != nil {
		t.Fatalf("SaveProjectEncrypted: %v", err)
	}

	scr := panels.NewStartScreen(dir)
	scr.SetProjectName("X-59 Quiet Supersonic")
	scr.SetEncryptEnabled(true)
	scr.SetDraftPasswords("Correct-Horse-Battery-Staple-2026!", "Correct-Horse-Battery-Staple-2026!")

	th := theme.New()
	sizes := []image.Point{
		{X: 640, Y: 900},
		{X: 1280, Y: 800},
		{X: 1920, Y: 1080},
	}
	for _, dark := range []bool{true, false} {
		if th.Dark != dark {
			th.ToggleTheme()
		}
		for _, sz := range sizes {
			gtx := makeTestContext(sz.X, sz.Y)
			dims := scr.Layout(gtx, th, ctrl)
			if dims.Size.X <= 0 || dims.Size.Y <= 0 {
				t.Fatalf("StartScreen.Layout(dark=%v, size=%v) returned zero dims: %v", dark, sz, dims.Size)
			}
		}
	}

	// Verify inline Unlock dialog layout and Lock Modal layout.
	scr.SelectUnlockTarget(app.LocalProjectEntry{
		Name:      "blackbird-mk9",
		Path:      filepath.Join(dir, "blackbird-mk9.aperture"),
		Encrypted: true,
		SizeBytes: 65616,
		ModTime:   time.Now(),
	}, "Incorrect password or tampered file")
	gtx := makeTestContext(1440, 900)
	if dims := scr.Layout(gtx, th, ctrl); dims.Size.X <= 0 {
		t.Fatalf("StartScreen.Layout with unlock dialog returned zero dims")
	}

	ctrl.SetLockModalOpen(true)
	gtxModal := makeTestContext(1440, 900)
	if dims := scr.LayoutLockModal(gtxModal, th, ctrl); dims.Size.X <= 0 {
		t.Fatalf("LayoutLockModal returned zero dims")
	}
	scr.ClearPasswordEditors()
	_ = components.ToneNominal
}

func TestStartScreenHeadlessScreenshots(t *testing.T) {
	outDir := os.Getenv("APERTURE_START_SHOTS_DIR")
	if outDir == "" {
		outDir = t.TempDir()
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", outDir, err)
	}

	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()
	defer ctrl.WipeSecretsOnShutdown()

	projDir := t.TempDir()
	bundle := ctrl.BuildProjectBundle()
	bundle.Manifest.Name = "F-16 Agile Baseline"
	if err := storage.SaveProjectBundleFile(filepath.Join(projDir, "f16-baseline.aperture"), bundle); err != nil {
		t.Fatalf("SaveProjectBundleFile: %v", err)
	}
	if err := storage.SaveProjectEncrypted(filepath.Join(projDir, "stealth-x59-classified.aperture"), bundle, "VaultPass-2026!"); err != nil {
		t.Fatalf("SaveProjectEncrypted: %v", err)
	}

	renderShot := func(name string, w, h int, dark bool, setup func(*panels.StartScreen)) {
		win, err := headless.NewWindow(w, h)
		if err != nil {
			t.Skipf("headless GPU window unavailable: %v", err)
			return
		}
		defer win.Release()

		th := theme.New()
		if !dark {
			th.ToggleTheme()
		}
		scr := panels.NewStartScreen(projDir)
		setup(scr)

		var ops op.Ops
		gtx := layout.Context{
			Ops:         &ops,
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(w, h)),
		}
		scr.Layout(gtx, th, ctrl)
		if err := win.Frame(gtx.Ops); err != nil {
			t.Fatalf("win.Frame(%s): %v", name, err)
		}
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		if err := win.Screenshot(img); err != nil {
			t.Fatalf("win.Screenshot(%s): %v", name, err)
		}

		// Verify non-blank render (multiple distinct colors).
		first := img.RGBAAt(0, 0)
		diffPx := 0
		for y := 0; y < h; y += 8 {
			for x := 0; x < w; x += 8 {
				if img.RGBAAt(x, y) != first {
					diffPx++
				}
			}
		}
		if diffPx < 100 {
			t.Fatalf("screenshot %s looks blank (only %d non-background sampled pixels)", name, diffPx)
		}

		outPath := filepath.Join(outDir, name)
		f, err := os.Create(outPath)
		if err != nil {
			t.Fatalf("create %s: %v", outPath, err)
		}
		defer f.Close()
		if err := png.Encode(f, img); err != nil {
			t.Fatalf("png.Encode(%s): %v", outPath, err)
		}
	}

	renderShot("01_start_dark_create_locked.png", 1440, 900, true, func(s *panels.StartScreen) {
		s.SetProjectName("X-59 Quiet Supersonic")
		s.SetEncryptEnabled(true)
		s.SetDraftPasswords("Correct-Horse-Battery-Staple-2026!", "Correct-Horse-Battery-Staple-2026!")
	})
	renderShot("02_start_dark_unlock_dialog.png", 1440, 900, true, func(s *panels.StartScreen) {
		s.SetProjectName("X-59 Quiet Supersonic")
		s.SetEncryptEnabled(false)
		s.SelectUnlockTarget(app.LocalProjectEntry{
			Name:      "stealth-x59-classified",
			Path:      filepath.Join(projDir, "stealth-x59-classified.aperture"),
			Encrypted: true,
			SizeBytes: 65616,
			ModTime:   time.Now(),
		}, "Incorrect password or tampered file")
	})
	renderShot("03_start_light_create_locked.png", 1440, 900, false, func(s *panels.StartScreen) {
		s.SetProjectName("X-59 Quiet Supersonic")
		s.SetEncryptEnabled(true)
		s.SetDraftPasswords("Correct-Horse-Battery-Staple-2026!", "Correct-Horse-Battery-Staple-2026!")
	})
	renderShot("04_start_narrow_640.png", 640, 900, true, func(s *panels.StartScreen) {
		s.SetProjectName("X-59 Quiet Supersonic")
		s.SetEncryptEnabled(true)
		s.SetDraftPasswords("Correct-Horse-Battery-Staple-2026!", "Correct-Horse-Battery-Staple-2026!")
	})
}
