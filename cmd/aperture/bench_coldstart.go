package main

import (
	"context"
	"encoding/json"
	"fmt"
	"image"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/neural"
	"github.com/NullPunktsystems/Aperture/pkg/storage"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/gpuvk"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
)

type benchColdStartReport struct {
	TotalMS    float64 `json:"total_ms"`
	CtrlMS     float64 `json:"ctrl_ms"`
	VulkanMS   float64 `json:"vulkan_ms"`
	AeroMS     float64 `json:"aero_ms"`
	FrameMS    float64 `json:"frame_ms"`
	RSSMB      float64 `json:"rss_mb"`
	PeakRSSMB  float64 `json:"peak_rss_mb"`
	Backend    string  `json:"backend"`
	AeroLoaded bool    `json:"aero_loaded"`
	FrameW     int     `json:"frame_w"`
	FrameH     int     `json:"frame_h"`
}

func runBenchFirstFrame(opts launchOpts, procStart time.Time) error {
	const frameW, frameH = 1440, 900

	// Overlap independent cold-start stages concurrently:
	// (1) Controller + aircraft scene load, (2) Vulkan device + SPIR-V shaders,
	// and (3) unified Aero v0.2-b neural model load.
	var (
		wg         sync.WaitGroup
		ctrl       *uiapp.Controller
		ctrlErr    error
		ctrlMS     float64
		vk         *gpuvk.Renderer
		vkErr      error
		vulkanMS   float64
		aeroModel  *neural.AeroModel
		aeroErr    error
		aeroMS     float64
	)

	wg.Add(3)
	go func() {
		defer wg.Done()
		tCtrl := time.Now()
		openPath := strings.TrimSpace(opts.openPath)
		refLower := strings.ToLower(strings.TrimSpace(opts.ref))
		c, err := uiapp.NewControllerWithOptions(nil, uiapp.ControllerOptions{
			SkipDefaultBuild: openPath != "" || !isDefaultStartupRef(refLower),
			AsyncEvoInit:     true,
			CustomGPUName:    opts.gpuName,
			CustomGPUVRAMGB:  opts.gpuVRAMGB,
		})
		if err != nil {
			ctrlErr = fmt.Errorf("bench-first-frame: controller init: %w", err)
			return
		}
		if openPath != "" {
			bundle, err := storage.LoadProjectBundleFile(openPath)
			if err != nil {
				c.CancelBackgroundRefresh()
				c.WipeSecretsOnShutdown()
				ctrlErr = fmt.Errorf("bench-first-frame: load %s: %w", openPath, err)
				return
			}
			if err := c.ApplyProjectBundle(bundle, openPath, "", 0, false, nil); err != nil {
				c.CancelBackgroundRefresh()
				c.WipeSecretsOnShutdown()
				ctrlErr = fmt.Errorf("bench-first-frame: apply bundle: %w", err)
				return
			}
		} else if !isDefaultStartupRef(refLower) {
			if err := c.LoadReferenceAircraft(refLower); err != nil {
				c.CancelBackgroundRefresh()
				c.WipeSecretsOnShutdown()
				ctrlErr = fmt.Errorf("bench-first-frame: load ref %s: %w", opts.ref, err)
				return
			}
		}
		if c.Scene() == nil {
			c.RefreshLivePhysics(context.Background())
		}
		if sc := c.Scene(); sc != nil && sc.Primary != nil {
			c.Camera.FitBBox(sc.Primary.BBox)
		}
		ctrl = c
		ctrlMS = float64(time.Since(tCtrl).Nanoseconds()) / 1e6
	}()

	go func() {
		defer wg.Done()
		tVK := time.Now()
		r, err := gpuvk.New()
		vulkanMS = float64(time.Since(tVK).Nanoseconds()) / 1e6
		vk, vkErr = r, err
	}()

	go func() {
		defer wg.Done()
		tAero := time.Now()
		m, err := neural.DefaultAero()
		aeroMS = float64(time.Since(tAero).Nanoseconds()) / 1e6
		aeroModel, aeroErr = m, err
	}()

	wg.Wait()
	if ctrlErr != nil {
		if vk != nil {
			vk.Close()
		}
		return ctrlErr
	}
	defer ctrl.CancelBackgroundRefresh()
	defer ctrl.WipeSecretsOnShutdown()

	backend := "vulkan"
	if vkErr != nil {
		backend = "swrast"
	} else {
		defer vk.Close()
		vk.SetViewportShadingMode(gpuvk.ShadingCADWithEdges)
	}
	aeroLoaded := aeroErr == nil && aeroModel != nil

	// Stage 4: Render first frame.
	tFrame := time.Now()
	sc := ctrl.Scene()
	renderOpts := swrast.Options{
		Width:     frameW,
		Height:    frameH,
		Camera:    ctrl.Camera,
		Shading:   swrast.ShadingMatte,
		DarkTheme: true,
	}
	var img *image.RGBA
	if vk != nil {
		var err error
		img, err = vk.Render(img, sc, renderOpts, ctrl.SceneVersion())
		if err != nil {
			return fmt.Errorf("bench-first-frame: vk.Render: %w", err)
		}
	} else {
		fb := swrast.NewFramebuffer(frameW, frameH)
		swrast.Render(fb, sc, renderOpts)
		img = fb.Image
	}
	if img == nil || img.Bounds().Dx() != frameW || img.Bounds().Dy() != frameH {
		return fmt.Errorf("bench-first-frame: unexpected rendered frame dimensions")
	}
	frameMS := float64(time.Since(tFrame).Nanoseconds()) / 1e6

	rssMB, peakRSSMB := readSelfRSSMB()
	rep := benchColdStartReport{
		TotalMS:    float64(time.Since(procStart).Nanoseconds()) / 1e6,
		CtrlMS:     ctrlMS,
		VulkanMS:   vulkanMS,
		AeroMS:     aeroMS,
		FrameMS:    frameMS,
		RSSMB:      rssMB,
		PeakRSSMB:  peakRSSMB,
		Backend:    backend,
		AeroLoaded: aeroLoaded,
		FrameW:     frameW,
		FrameH:     frameH,
	}
	return json.NewEncoder(os.Stdout).Encode(rep)
}

func readSelfRSSMB() (rssMB, peakRSSMB float64) {
	data, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return 0, 0
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "VmRSS:") {
			rssMB = parseProcKBToMB(line)
		} else if strings.HasPrefix(line, "VmHWM:") {
			peakRSSMB = parseProcKBToMB(line)
		}
	}
	return rssMB, peakRSSMB
}

func parseProcKBToMB(line string) float64 {
	fields := strings.Fields(line)
	if len(fields) < 2 {
		return 0
	}
	kb, err := strconv.ParseFloat(fields[1], 64)
	if err != nil {
		return 0
	}
	return kb / 1024.0
}
