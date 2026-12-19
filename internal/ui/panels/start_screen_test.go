package panels_test

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/NullPunktsystems/santokki/gpu/headless"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Aperture/internal/ui/panels"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"github.com/NullPunktsystems/Aperture/pkg/storage"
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

func TestShortenPathUTF8Safe(t *testing.T) {
	p := "/home/ユーザー/航空機プロジェクト/設計図/yf-29-block1.aperture"
	got := panels.ShortenPath(p, 24)
	if !utf8.ValidString(got) {
		t.Fatalf("ShortenPath produced invalid UTF-8: %q", got)
	}
	if len([]rune(got)) > 24 {
		t.Fatalf("ShortenPath exceeded maxRunes: len=%d (%q)", len([]rune(got)), got)
	}
	if !strings.HasSuffix(got, "yf-29-block1.aperture") {
		t.Fatalf("ShortenPath did not preserve filename suffix: %q", got)
	}
	if unchanged := panels.ShortenPath("short.aperture", 30); unchanged != "short.aperture" {
		t.Fatalf("ShortenPath altered short path: %q", unchanged)
	}
}

func TestStartScreenClearPasswordEditorsAndEmptyState(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()
	defer ctrl.WipeSecretsOnShutdown()

	emptyDir := t.TempDir()
	scr := panels.NewStartScreen(emptyDir)
	scr.SetProjectName("classified-wing")
	scr.SetDraftPasswords("Secret-Pass-2026!", "Secret-Pass-2026!")
	if !scr.HasDraftText() {
		t.Fatalf("expected HasDraftText() == true after setting draft fields")
	}

	th := theme.New()
	for _, dark := range []bool{true, false} {
		if th.Dark != dark {
			th.ToggleTheme()
		}
		gtx := makeTestContext(1920, 1080)
		dims := scr.Layout(gtx, th, ctrl)
		if dims.Size.X <= 0 || dims.Size.Y <= 0 {
			t.Fatalf("empty-state StartScreen.Layout(dark=%v) returned zero dims: %v", dark, dims.Size)
		}
	}

	scr.ClearPasswordEditors()
	if scr.HasDraftText() {
		t.Fatalf("expected HasDraftText() == false after ClearPasswordEditors()")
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
	bundle := ctrl.BuildProjectBundle()
	bundle.Manifest.Name = "F-16 Agile Baseline"
	if err := storage.SaveProjectBundleFile(filepath.Join(dir, "f16-baseline.aperture"), bundle); err != nil {
		t.Fatalf("SaveProjectBundleFile: %v", err)
	}
	if err := storage.SaveProjectEncrypted(filepath.Join(dir, "blackbird-mk9.aperture"), bundle, "VaultPass-2026!"); err != nil {
		t.Fatalf("SaveProjectEncrypted: %v", err)
	}

	scr := panels.NewStartScreen(dir)
	scr.SetProjectName("yf-29-block1")
	scr.SetEncryptEnabled(true)
	scr.SetDraftPasswords("Correct-Horse-Battery-Staple-2026!", "Correct-Horse-Battery-Staple-2026!")

	th := theme.New()
	sizes := []image.Point{
		{X: 800, Y: 900},
		{X: 1280, Y: 800},
		{X: 1920, Y: 1080},
	}
	sections := []int{
		panels.StartSectionLocal,
		panels.StartSectionRemote,
		panels.StartSectionQuickTest,
	}
	for _, dark := range []bool{true, false} {
		if th.Dark != dark {
			th.ToggleTheme()
		}
		for _, sec := range sections {
			scr.SetActiveSection(sec)
			for _, sz := range sizes {
				gtx := makeTestContext(sz.X, sz.Y)
				dims := scr.Layout(gtx, th, ctrl)
				if dims.Size.X <= 0 || dims.Size.Y <= 0 {
					t.Fatalf("StartScreen.Layout(dark=%v, sec=%d, size=%v) returned zero dims: %v", dark, sec, sz, dims.Size)
				}
			}
		}
	}

	// Verify docked Vault Unlock Strip and in-IDE Lock Modal layout.
	scr.SetActiveSection(panels.StartSectionLocal)
	scr.SelectUnlockTarget(app.LocalProjectEntry{
		Name:      "blackbird-mk9",
		Path:      filepath.Join(dir, "blackbird-mk9.aperture"),
		Encrypted: true,
		SizeBytes: 65616,
		ModTime:   time.Now(),
	}, "Incorrect password or tampered file")
	gtx := makeTestContext(1920, 1080)
	if dims := scr.Layout(gtx, th, ctrl); dims.Size.X <= 0 {
		t.Fatalf("StartScreen.Layout with unlock panel returned zero dims")
	}

	ctrl.SetLockModalOpen(true)
	gtxModal := makeTestContext(1920, 1080)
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

	projDir := filepath.Join(t.TempDir(), "projects")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", projDir, err)
	}
	bundle := ctrl.BuildProjectBundle()
	bundle.Manifest.Name = "YF-29 Block 1"
	if err := storage.SaveProjectBundleFile(filepath.Join(projDir, "yf-29-block1.aperture"), bundle); err != nil {
		t.Fatalf("SaveProjectBundleFile: %v", err)
	}
	if err := storage.SaveProjectEncrypted(filepath.Join(projDir, "stealth-x59-classified.aperture"), bundle, "VaultPass-2026!"); err != nil {
		t.Fatalf("SaveProjectEncrypted: %v", err)
	}
	if err := storage.SaveProjectBundleFile(filepath.Join(projDir, "wingbox-rev4.aperture"), bundle); err != nil {
		t.Fatalf("SaveProjectBundleFile: %v", err)
	}

	renderShot := func(name string, dir string, w, h int, dark bool, setup func(*panels.StartScreen)) {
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
		scr := panels.NewStartScreen(dir)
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

	emptyDir := filepath.Join(t.TempDir(), "empty_projects")
	_ = os.MkdirAll(emptyDir, 0o755)

	renderShot("01_start_1920x1080_dark_empty.png", emptyDir, 1920, 1080, true, func(s *panels.StartScreen) {
		s.SetActiveSection(panels.StartSectionLocal)
		s.SetProjectName("yf-29-block1")
		s.SetEncryptEnabled(false)
	})
	renderShot("02_start_1920x1080_dark_populated_encrypt.png", projDir, 1920, 1080, true, func(s *panels.StartScreen) {
		s.SetActiveSection(panels.StartSectionLocal)
		s.SetProjectName("yf-29-classified")
		s.SetEncryptEnabled(true)
		s.SetDraftPasswords("Correct-Horse-Battery-Staple-2026!", "Correct-Horse-Battery-Staple-2026!")
		s.SelectUnlockTarget(app.LocalProjectEntry{
			Name:      "stealth-x59-classified",
			Path:      filepath.Join(projDir, "stealth-x59-classified.aperture"),
			Encrypted: true,
			SizeBytes: 65616,
			ModTime:   time.Now(),
		}, "Incorrect password or tampered file")
	})
	renderShot("03_start_1920x1080_light.png", projDir, 1920, 1080, false, func(s *panels.StartScreen) {
		s.SetActiveSection(panels.StartSectionLocal)
		s.SetProjectName("yf-29-block1")
		s.SetEncryptEnabled(true)
		s.SetDraftPasswords("Correct-Horse-Battery-Staple-2026!", "Correct-Horse-Battery-Staple-2026!")
	})
	renderShot("04_start_1920x1080_dark_quicktest.png", projDir, 1920, 1080, true, func(s *panels.StartScreen) {
		s.SetActiveSection(panels.StartSectionQuickTest)
		s.SetProjectName("yf-29-block1")
		s.SetEncryptEnabled(false)
	})
	renderShot("05_start_800x900_narrow_dark.png", projDir, 800, 900, true, func(s *panels.StartScreen) {
		s.SetActiveSection(panels.StartSectionLocal)
		s.SetProjectName("yf-29-block1")
		s.SetEncryptEnabled(true)
		s.SetDraftPasswords("Correct-Horse-Battery-Staple-2026!", "Correct-Horse-Battery-Staple-2026!")
	})
	renderShot("06_start_1920x1080_dark_remote.png", projDir, 1920, 1080, true, func(s *panels.StartScreen) {
		s.SetActiveSection(panels.StartSectionRemote)
		s.SetProjectName("yf-29-block1")
		s.SetEncryptEnabled(false)
	})
}
