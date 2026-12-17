package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/panels"
)

func TestBackendSelection_CrossOSAndFallback(t *testing.T) {
	hwProbe := MultiBackendProbe{
		Vulkan: func() BackendCapabilityReport {
			return BackendCapabilityReport{
				BackendID:         RenderBackendVulkan,
				HardwareAvailable: true,
				DeviceName:        "AMD Radeon Pro W7800",
				DriverInfo:        "Mesa RADV 25.0",
				MSAA:              4,
			}
		},
		Metal: func() BackendCapabilityReport {
			return BackendCapabilityReport{
				BackendID:         RenderBackendMetal,
				HardwareAvailable: true,
				DeviceName:        "Apple M4 Max",
				DriverInfo:        "Metal 3",
				MSAA:              4,
			}
		},
		D3D11: func() BackendCapabilityReport {
			return BackendCapabilityReport{
				BackendID:         RenderBackendD3D11,
				HardwareAvailable: true,
				DeviceName:        "NVIDIA RTX 4000 Ada",
				DriverInfo:        "WDDM 3.1",
				MSAA:              4,
			}
		},
	}

	cases := []struct {
		name      string
		goos      string
		goarch    string
		override  string
		probe     BackendProbeFunc
		wantSel   string
		wantHW    bool
		wantFall  bool
		wantSubLb string
	}{
		{
			name:      "Linux_VulkanHardware",
			goos:      "linux",
			goarch:    "amd64",
			probe:     hwProbe.ProbeCapabilities,
			wantSel:   RenderBackendVulkan,
			wantHW:    true,
			wantFall:  false,
			wantSubLb: "Vulkan: AMD Radeon Pro W7800 (4x MSAA)",
		},
		{
			name:      "Darwin_MetalHardware",
			goos:      "darwin",
			goarch:    "arm64",
			probe:     hwProbe.ProbeCapabilities,
			wantSel:   RenderBackendMetal,
			wantHW:    true,
			wantFall:  false,
			wantSubLb: "Metal: Apple M4 Max (4x MSAA)",
		},
		{
			name:      "Windows_D3D11Hardware",
			goos:      "windows",
			goarch:    "amd64",
			probe:     hwProbe.ProbeCapabilities,
			wantSel:   RenderBackendD3D11,
			wantHW:    true,
			wantFall:  false,
			wantSubLb: "D3D11: NVIDIA RTX 4000 Ada (4x MSAA)",
		},
		{
			name:   "Linux_VulkanUnavailableFallbackSWRast",
			goos:   "linux",
			goarch: "amd64",
			probe: func(id string) BackendCapabilityReport {
				return BackendCapabilityReport{BackendID: id, HardwareAvailable: false, Reason: "no Vulkan ICD"}
			},
			wantSel:   RenderBackendSWRast,
			wantHW:    false,
			wantFall:  true,
			wantSubLb: "Vulkan -> swrast fallback",
		},
		{
			name:   "Darwin_MetalUnavailableFallbackSWRast",
			goos:   "darwin",
			goarch: "arm64",
			probe: func(id string) BackendCapabilityReport {
				return BackendCapabilityReport{BackendID: id, HardwareAvailable: false, Reason: "headless runner"}
			},
			wantSel:   RenderBackendSWRast,
			wantHW:    false,
			wantFall:  true,
			wantSubLb: "Metal -> swrast fallback",
		},
		{
			name:   "Windows_D3D11UnavailableFallbackSWRast",
			goos:   "windows",
			goarch: "amd64",
			probe: func(id string) BackendCapabilityReport {
				return BackendCapabilityReport{BackendID: id, HardwareAvailable: false, Reason: "WARP disabled"}
			},
			wantSel:   RenderBackendSWRast,
			wantHW:    false,
			wantFall:  true,
			wantSubLb: "D3D11 -> swrast fallback",
		},
		{
			name:      "EnvOverride_ForcedSWRast",
			goos:      "darwin",
			goarch:    "arm64",
			override:  "swrast",
			probe:     hwProbe.ProbeCapabilities,
			wantSel:   RenderBackendSWRast,
			wantHW:    false,
			wantFall:  false,
			wantSubLb: "CPU: swrast",
		},
		{
			name:      "CrossOSOverride_MetalOnLinuxFallsBackToSWRast",
			goos:      "linux",
			goarch:    "amd64",
			override:  "metal",
			probe:     hwProbe.ProbeCapabilities,
			wantSel:   RenderBackendSWRast,
			wantHW:    false,
			wantFall:  true,
			wantSubLb: "Metal -> swrast fallback",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := SelectRenderBackend(tc.goos, tc.goarch, tc.override, tc.probe)
			if got.SelectedBackend != tc.wantSel {
				t.Fatalf("SelectedBackend = %q, want %q", got.SelectedBackend, tc.wantSel)
			}
			if got.HardwareAccelerated != tc.wantHW {
				t.Fatalf("HardwareAccelerated = %v, want %v", got.HardwareAccelerated, tc.wantHW)
			}
			if got.IsFallback != tc.wantFall {
				t.Fatalf("IsFallback = %v, want %v", got.IsFallback, tc.wantFall)
			}
			if !strings.Contains(got.StatusLabel, tc.wantSubLb) {
				t.Fatalf("StatusLabel = %q, want substring %q", got.StatusLabel, tc.wantSubLb)
			}
		})
	}
}

func TestBackendPackagingManifests_AllTargets(t *testing.T) {
	targets := [][2]string{
		{"linux", "amd64"},
		{"darwin", "arm64"},
		{"windows", "amd64"},
	}
	for _, tgt := range targets {
		t.Run(tgt[0]+"_"+tgt[1], func(t *testing.T) {
			m, err := PackagingManifestForTarget(tgt[0], tgt[1], "v1.30.0")
			if err != nil {
				t.Fatalf("PackagingManifestForTarget(%s, %s): %v", tgt[0], tgt[1], err)
			}
			if err := ValidatePackagingManifest(m); err != nil {
				t.Fatalf("ValidatePackagingManifest: %v", err)
			}
			if m.Vendor != "Nullpunkt Systems" || m.AppName != "Aperture" {
				t.Fatalf("unexpected branding: Vendor=%q AppName=%q", m.Vendor, m.AppName)
			}
		})
	}
	if _, err := PackagingManifestForTarget("plan9", "amd64", "1.0.0"); err == nil {
		t.Fatal("expected error for unsupported OS")
	}
}

func TestDnDPayloadParsing_URIListAndSecurity(t *testing.T) {
	payload := strings.Join([]string{
		"# XDND drop list",
		"file:///tmp/wing%20profile.dat\r",
		"file://localhost/tmp/booster.eng\r",
		"/tmp/frame.step",
	}, "\n")

	paths, err := ParseDropPayload(payload)
	if err != nil {
		t.Fatalf("ParseDropPayload: %v", err)
	}
	if len(paths) != 3 {
		t.Fatalf("len(paths) = %d, want 3: %v", len(paths), paths)
	}
	if paths[0] != "/tmp/wing profile.dat" {
		t.Fatalf("paths[0] = %q, want decoded space", paths[0])
	}
	if paths[1] != "/tmp/booster.eng" {
		t.Fatalf("paths[1] = %q", paths[1])
	}

	badPayloads := []string{
		"",
		"file:///tmp/evil%00.dat",
		"/tmp/evil\x00.dat",
		"file:///tmp/../etc/passwd",
		"../secret.dat",
		"https://example.com/remote.dat",
		"file://evilhost.example.com/share/a.dat",
	}
	for _, bad := range badPayloads {
		if _, err := ParseDropPayload(bad); err == nil {
			t.Errorf("expected ParseDropPayload(%q) to fail", bad)
		}
	}
}

func writeValidPNGFixture(t *testing.T, path string, w, h int) {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 40, G: 80, B: 120, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatalf("WriteFile(%s): %v", path, err)
	}
}

func writeBinarySTLFixture(t *testing.T, path string) {
	t.Helper()
	buf := make([]byte, 84+50)
	copy(buf[:16], []byte("ApertureSTLTest"))
	binary.LittleEndian.PutUint32(buf[80:84], 1)
	coords := []float32{
		0, 0, 1, // normal
		0, 0, 0, // v0
		100, 0, 0, // v1
		0, 100, 0, // v2
	}
	for i, f := range coords {
		binary.LittleEndian.PutUint32(buf[84+i*4:88+i*4], math.Float32bits(f))
	}
	if err := os.WriteFile(path, buf, 0o600); err != nil {
		t.Fatalf("WriteFile(%s): %v", path, err)
	}
}

func TestDnDRouter_AllSevenExtensionsAndLednicer(t *testing.T) {
	dir := t.TempDir()

	// 1a. .aperture directory project
	projDir := filepath.Join(dir, "demo_uav.aperture")
	if err := os.MkdirAll(projDir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, "project.json"), []byte(`{"schema":"aperture.project.v1"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	// 1b. .aperture archive file
	projFile := filepath.Join(dir, "vault_bundle.aperture")
	if err := os.WriteFile(projFile, []byte(`{"schema":"aperture.project.v1","name":"Bundle"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	// 2a. .dat Selig airfoil
	seligPath := filepath.Join(dir, "clarky.dat")
	seligData := strings.Join([]string{
		"CLARK Y AIRFOIL",
		"1.000000  0.001200",
		"0.750000  0.042000",
		"0.500000  0.075000",
		"0.250000  0.088000",
		"0.000000  0.000000",
		"0.250000 -0.030000",
		"0.500000 -0.025000",
		"0.750000 -0.012000",
		"1.000000 -0.001200",
	}, "\n")
	if err := os.WriteFile(seligPath, []byte(seligData), 0o600); err != nil {
		t.Fatal(err)
	}

	// 2b. .dat Lednicer airfoil (count header + two LE->TE blocks)
	ledPath := filepath.Join(dir, "naca2412_led.dat")
	ledData := strings.Join([]string{
		"NACA 2412 LEDNICER",
		"       5.       5.",
		"",
		"  0.000000  0.000000",
		"  0.250000  0.082000",
		"  0.500000  0.072000",
		"  0.750000  0.044000",
		"  1.000000  0.001300",
		"",
		"  0.000000  0.000000",
		"  0.250000 -0.036000",
		"  0.500000 -0.028000",
		"  0.750000 -0.015000",
		"  1.000000 -0.001300",
	}, "\n")
	if err := os.WriteFile(ledPath, []byte(ledData), 0o600); err != nil {
		t.Fatal(err)
	}

	// 3. .eng RASP rocket motor
	engPath := filepath.Join(dir, "h128w.eng")
	engData := "; AeroTech H128W\nH128W 29 194 6-10-14 0.0940 0.1976 AeroTech\n0.05 140.0\n0.50 155.0\n1.20 118.0\n1.40 0.0\n"
	if err := os.WriteFile(engPath, []byte(engData), 0o600); err != nil {
		t.Fatal(err)
	}

	// 4. .rse RockSim XML rocket motor
	rsePath := filepath.Join(dir, "k550w.rse")
	rseData := `<engine-database><engine-list><engine code="K550W" mfg="AeroTech" dia="54." len="410." initWt="1480." propWt="918.">` +
		`<data><eng-data t="0." f="0." m="918."/><eng-data t="0.2" f="720." m="840."/><eng-data t="1.8" f="540." m="210."/><eng-data t="3.4" f="0." m="0."/></data>` +
		`</engine></engine-list></engine-database>`
	if err := os.WriteFile(rsePath, []byte(rseData), 0o600); err != nil {
		t.Fatal(err)
	}

	// 5a. .step & 5b. .stp CAD files
	stepBody := "ISO-10303-21;\nHEADER;\nFILE_DESCRIPTION(('Aperture Test'),'2;1');\nENDSEC;\nDATA;\nENDSEC;\nEND-ISO-10303-21;\n"
	stepPath := filepath.Join(dir, "payload_bay.step")
	stpPath := filepath.Join(dir, "gimbal.stp")
	if err := os.WriteFile(stepPath, []byte(stepBody), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stpPath, []byte(stepBody), 0o600); err != nil {
		t.Fatal(err)
	}

	// 6. .stl mesh (binary STL)
	stlPath := filepath.Join(dir, "avionics_box.stl")
	writeBinarySTLFixture(t, stlPath)

	// 7. .png 3-view calibration image
	pngPath := filepath.Join(dir, "three_view_top.png")
	writeValidPNGFixture(t, pngPath, 320, 200)

	cases := []struct {
		path       string
		wantAction DropActionKind
	}{
		{projDir, DropActionOpenProject},
		{projFile, DropActionOpenProject},
		{seligPath, DropActionImportAirfoil},
		{ledPath, DropActionImportAirfoil},
		{engPath, DropActionImportMotor},
		{rsePath, DropActionImportMotor},
		{stepPath, DropActionImportCADEnvelope},
		{stpPath, DropActionImportCADEnvelope},
		{stlPath, DropActionImportCADEnvelope},
		{pngPath, DropActionCalibrateBackdrop},
	}

	opts := DropValidationOptions{AllowedRoot: dir}
	for _, tc := range cases {
		t.Run(filepath.Base(tc.path), func(t *testing.T) {
			uri := "file://" + tc.path
			got, err := ValidateAndClassifyDrop(uri, opts)
			if err != nil {
				t.Fatalf("ValidateAndClassifyDrop(%s): %v", uri, err)
			}
			if got.Action != tc.wantAction {
				t.Fatalf("Action = %q, want %q", got.Action, tc.wantAction)
			}
			if tc.wantAction == DropActionImportAirfoil && (got.AirfoilSpec == nil || got.AirfoilSpec.ThickMax <= 0) {
				t.Fatalf("expected parsed AirfoilSpec, got %+v", got.AirfoilSpec)
			}
			if tc.wantAction == DropActionImportMotor && (got.Motor == nil || got.Motor.PeakThrustN <= 0) {
				t.Fatalf("expected parsed RocketMotor, got %+v", got.Motor)
			}
			if tc.wantAction == DropActionCalibrateBackdrop && (got.PNGConfig.Width != 320 || got.PNGConfig.Height != 200) {
				t.Fatalf("unexpected PNGConfig: %+v", got.PNGConfig)
			}
		})
	}
}

func TestDnDRouter_SecuritySymlinkOversizeAndCorruptionGuards(t *testing.T) {
	allowedDir := t.TempDir()
	outsideDir := t.TempDir()

	// Create valid .dat outside allowedDir and symlink to it from inside allowedDir.
	outsideDat := filepath.Join(outsideDir, "outside.dat")
	if err := os.WriteFile(outsideDat, []byte("OUT\n1 0\n0.5 0.06\n0 0\n0.5 -0.04\n1 0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	escapedLink := filepath.Join(allowedDir, "escaped.dat")
	if err := os.Symlink(outsideDat, escapedLink); err != nil {
		t.Fatal(err)
	}
	// Broken symlink pointing to non-existent file.
	brokenLink := filepath.Join(allowedDir, "broken.dat")
	if err := os.Symlink(filepath.Join(outsideDir, "missing.dat"), brokenLink); err != nil {
		t.Fatal(err)
	}

	if _, err := ValidateAndClassifyDrop(escapedLink, DropValidationOptions{AllowedRoot: allowedDir}); err == nil {
		t.Fatal("expected symlink escaping AllowedRoot to be rejected")
	}
	// Even without AllowedRoot, default unconfined symlink guard must reject symlinks escaping parent dir.
	if _, err := ValidateAndClassifyDrop(escapedLink, DropValidationOptions{}); err == nil {
		t.Fatal("expected symlink escaping parent directory to be rejected by default")
	}
	if _, err := ValidateAndClassifyDrop(brokenLink, DropValidationOptions{}); err == nil {
		t.Fatal("expected broken non-existent symlink to be rejected")
	}

	// Path traversal must be rejected before path cleaning.
	travPath := allowedDir + "/../" + filepath.Base(allowedDir) + "/escaped.dat"
	if _, err := ValidateAndClassifyDrop(travPath, DropValidationOptions{}); err == nil {
		t.Fatal("expected '..' path traversal to be rejected")
	}

	// Oversized .dat (> 8 MiB MaxDropBytes) must be rejected.
	hugeDat := filepath.Join(allowedDir, "huge.dat")
	f, err := os.Create(hugeDat)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(MaxDropTextAssetBytes + 1024); err != nil {
		f.Close()
		t.Fatal(err)
	}
	f.Close()
	if _, err := ValidateAndClassifyDrop(hugeDat, DropValidationOptions{AllowedRoot: allowedDir}); err == nil {
		t.Fatal("expected oversized .dat exceeding MaxDropBytes to be rejected")
	}

	// Binary/corrupt garbage masquerading as each supported extension.
	corruptFixtures := map[string][]byte{
		"garbage.dat":      {0x00, 0xff, 0xfe, 'N', 'A', 'C', 'A'},
		"badcoords.dat":    []byte("BAD\n1.0 NaN\n0.5 0.1\n0.0 0.0\n"),
		"garbage.eng":      {0x89, 'P', 'N', 'G', 0x00, 0x01},
		"negthrust.eng":    []byte("M1 29 100 0 0.05 0.10 Test\n0.1 -50.0\n0.5 -10.0\n"),
		"notxml.rse":       []byte("H128W 29 194 0 0.09 0.19 AeroTech\n0.1 100\n0.5 0\n"),
		"fake.png":         []byte("not a png header at all"),
		"trunc.png":        append(pngMagicHeader[:], []byte("corruptIHDR")...),
		"garbage.step":     []byte("SOLIDWORKS BINARY GARBAGE\x00\x01\x02"),
		"garbage.stl":      []byte("solid fake_ascii_without_facets_or_binary_size"),
		"corrupt.aperture": {0xde, 0xad, 0xbe, 0xef, 0x00, 0x11},
	}
	for name, raw := range corruptFixtures {
		p := filepath.Join(allowedDir, name)
		if err := os.WriteFile(p, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := ValidateAndClassifyDrop(p, DropValidationOptions{AllowedRoot: allowedDir}); err == nil {
			t.Errorf("expected corrupt %s to be rejected", name)
		}
	}
}

func TestDnDRouter_ConcurrentAsyncDispatchWithoutUIBlocking(t *testing.T) {
	dir := t.TempDir()
	pngPath := filepath.Join(dir, "backdrop.png")
	writeValidPNGFixture(t, pngPath, 128, 96)

	datPath := filepath.Join(dir, "rg15.dat")
	datBody := strings.Join([]string{
		"RG-15",
		"1.00 0.001",
		"0.70 0.045",
		"0.35 0.068",
		"0.00 0.000",
		"0.35 -0.021",
		"0.70 -0.010",
		"1.00 -0.001",
	}, "\n")
	if err := os.WriteFile(datPath, []byte(datBody), 0o600); err != nil {
		t.Fatal(err)
	}

	ctrl, err := uiapp.NewControllerWithOptions(nil, uiapp.ControllerOptions{
		SkipDefaultBuild: true,
		AsyncEvoInit:     true,
	})
	if err != nil {
		t.Fatalf("NewControllerWithOptions: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	var invalidates atomic.Int32
	doneCh := make(chan error, 32)
	baseHandlers := NewControllerDropHandlers(ctrl, nil, func() {
		invalidates.Add(1)
	})

	gateCh := make(chan struct{})
	var gateOnce sync.Once
	releaseGate := func() { gateOnce.Do(func() { close(gateCh) }) }
	defer releaseGate()

	origBackdrop := baseHandlers.OnCalibrateBackdrop
	baseHandlers.OnCalibrateBackdrop = func(ctx context.Context, drop ValidatedDrop) error {
		select {
		case <-gateCh:
		case <-ctx.Done():
			return ctx.Err()
		}
		return origBackdrop(ctx, drop)
	}
	baseHandlers.OnDropDone = func(_ ValidatedDrop, err error) {
		select {
		case doneCh <- err:
		default:
		}
	}

	router := NewDnDRouter(DnDRouterConfig{
		QueueCapacity: 12,
		Validation:    DropValidationOptions{AllowedRoot: dir},
		Handlers:      baseHandlers,
	})
	defer router.Close()

	// Enqueue while background worker is gated: must return in << 50ms (zero UI thread blocking).
	start := time.Now()
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			target := datPath
			if idx == 0 {
				target = pngPath
			}
			if err := router.EnqueuePath("file://" + target); err != nil && !errors.Is(err, ErrDropQueueFull) {
				t.Errorf("EnqueuePath(%d): %v", idx, err)
			}
		}(i)
	}
	wg.Wait()
	if elapsed := time.Since(start); elapsed > 200*time.Millisecond {
		t.Fatalf("EnqueuePath blocked UI callers for %v", elapsed)
	}

	releaseGate()

	for i := 0; i < 6; i++ {
		select {
		case err := <-doneCh:
			if err != nil {
				t.Fatalf("async drop %d failed: %v", i, err)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("timed out waiting for async drop %d", i)
		}
	}

	snap := router.Snapshot()
	if snap.Completed != 6 || snap.Rejected != 0 {
		t.Fatalf("unexpected router snapshot: %+v", snap)
	}
	if invalidates.Load() < 6 {
		t.Fatalf("expected >= 6 UI invalidations, got %d", invalidates.Load())
	}
	plane := panels.GetThreeViewPlane(ctrl, panels.RefPlaneTop)
	if !plane.Active || plane.Image == nil {
		t.Fatalf("expected dropped .png to activate 3-view Top backdrop")
	}

	// Verify CancelActive aborts an in-flight job cleanly without races.
	blockCancel := make(chan struct{})
	canceledDone := make(chan error, 1)
	cancelRouter := NewDnDRouter(DnDRouterConfig{
		QueueCapacity: 4,
		Validation:    DropValidationOptions{AllowedRoot: dir},
		Handlers: DropHandlers{
			OnImportAirfoil: func(ctx context.Context, _ ValidatedDrop) error {
				close(blockCancel)
				<-ctx.Done()
				return ctx.Err()
			},
			OnDropDone: func(_ ValidatedDrop, err error) {
				canceledDone <- err
			},
		},
	})
	defer cancelRouter.Close()

	if err := cancelRouter.EnqueuePath(datPath); err != nil {
		t.Fatalf("EnqueuePath for cancel test: %v", err)
	}
	<-blockCancel
	cancelRouter.CancelActive()
	select {
	case err := <-canceledDone:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for canceled job")
	}
	if got := fmt.Sprint(cancelRouter.Snapshot().Canceled); got == "0" {
		t.Fatalf("expected Canceled counter > 0")
	}
}
