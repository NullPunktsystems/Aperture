package gpuvk_test

import (
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cinderflaer/aperture/pkg/hardware"
	"github.com/cinderflaer/aperture/pkg/kinematics"
	"github.com/cinderflaer/aperture/pkg/livery"
	"github.com/cinderflaer/aperture/pkg/math3d"
	"github.com/cinderflaer/aperture/pkg/model"
	radarbridge "github.com/cinderflaer/aperture/pkg/radar/bridge"
	"github.com/cinderflaer/aperture/pkg/refdata"
	"github.com/cinderflaer/aperture/pkg/render/camera"
	"github.com/cinderflaer/aperture/pkg/render/gpuvk"
	"github.com/cinderflaer/aperture/pkg/render/scene"
	"github.com/cinderflaer/aperture/pkg/render/swrast"
)

func buildRefAircraftScene(t *testing.T, refID string, liveryID string) (*scene.Scene, camera.State) {
	t.Helper()
	var m *model.AircraftModel
	var err error
	if refID == "5thgen" {
		m, err = radarbridge.Build5thGenStealthFighter()
	} else {
		m, err = refdata.LoadReferenceAircraft(refID)
	}
	if err != nil {
		t.Fatalf("LoadReferenceAircraft(%q): %v", refID, err)
	}
	mesh := scene.BuildAircraftPreviewMesh(m)
	compNames := scene.BuildComponentNames(m)

	var liv livery.LiverySpec
	if p, ok := livery.PresetByID(liveryID); ok {
		liv = p
	} else {
		liv = livery.DefaultForAircraft(m)
	}

	var hwParts []scene.MovingPartMesh
	if layout := hardware.DefaultLayoutForModel(m); layout != nil {
		for _, hm := range hardware.BuildHardwareMeshes(layout, nil) {
			if hm.Mesh == nil {
				continue
			}
			rb := hm.Mesh.ToRenderBuffers()
			if rb == nil || len(rb.Positions) == 0 || len(rb.Indices) == 0 {
				continue
			}
			mb := &scene.MeshBuffer{
				Positions:   rb.Positions,
				Normals:     rb.Normals,
				Indices:     rb.Indices,
				ComponentID: rb.ComponentID,
				PanelID:     rb.PanelID,
				BBox:        math3d.EmptyBBox3(),
			}
			mb.ComputeBBox()
			hwParts = append(hwParts, scene.MovingPartMesh{
				Mesh:     mb,
				Role:     hm.Role,
				External: hm.Mount == hardware.MountExternal,
			})
		}
	}

	var movingParts []scene.MovingPartMesh
	if rig := kinematics.DefaultRigForModel(m); rig != nil {
		for _, pm := range kinematics.BuildArticulatedMeshes(m, rig) {
			if pm.Mesh == nil {
				continue
			}
			rb := pm.Mesh.ToRenderBuffers()
			if rb == nil || len(rb.Positions) == 0 || len(rb.Indices) == 0 {
				continue
			}
			mb := &scene.MeshBuffer{
				Positions:   rb.Positions,
				Normals:     rb.Normals,
				Indices:     rb.Indices,
				ComponentID: rb.ComponentID,
				PanelID:     rb.PanelID,
				BBox:        math3d.EmptyBBox3(),
			}
			mb.ComputeBBox()
			movingParts = append(movingParts, scene.MovingPartMesh{
				Mesh: mb,
				Role: pm.Role,
			})
		}
	}

	sc := &scene.Scene{
		Primary:       mesh,
		HardwareParts: hwParts,
		MovingParts:   movingParts,
		Livery:        &liv,
		CompNames:     compNames,
	}

	cam := camera.DefaultIso()
	cam.FitBBoxAspect(mesh.BBox, 1280.0/720.0)
	return sc, cam
}

func findWingCompID(m *model.AircraftModel, compNames map[uint32]string) uint32 {
	for id, name := range compNames {
		low := strings.ToLower(name)
		if strings.Contains(low, "wing") && !strings.Contains(low, "tail") {
			return id
		}
	}
	return 2
}

func savePNG(t *testing.T, dir, name string, img *image.RGBA) {
	t.Helper()
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("MkdirAll(%q): %v", dir, err)
	}
	path := filepath.Join(dir, name)
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("Create(%q): %v", path, err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatalf("png.Encode(%q): %v", path, err)
	}
	t.Logf("Wrote proof screenshot: %s (%dx%d)", path, img.Bounds().Dx(), img.Bounds().Dy())
}

func TestVulkanPBRVisualsAndProofRenders(t *testing.T) {
	r, err := gpuvk.New()
	if errors.Is(err, gpuvk.ErrUnavailable) {
		t.Skipf("Vulkan unavailable: %v", err)
	}
	if err != nil {
		t.Fatalf("gpuvk.New: %v", err)
	}
	defer r.Close()

	proofDir := os.Getenv("APERTURE_VISUALS_PROOF_DIR")
	w, h := 640, 360
	if proofDir != "" {
		w, h = 1280, 720
	}

	// 1. 5th-gen stealth fighter in Dark studio
	sc5, cam5 := buildRefAircraftScene(t, "5thgen", "have_glass_v")
	img1, err := r.Render(nil, sc5, swrast.Options{
		Width:     w,
		Height:    h,
		Camera:    cam5,
		Shading:   swrast.ShadingMatte,
		ShowTriad: true,
		DarkTheme: true,
	}, 10)
	if err != nil {
		t.Fatalf("Render 01_5thgen_dark_pbr: %v", err)
	}
	if hits := countDistinctNonBgPixels(img1); hits < 400 {
		t.Fatalf("01_5thgen_dark_pbr too few lit aircraft pixels: %d", hits)
	}
	savePNG(t, proofDir, "01_5thgen_dark_pbr.png", img1)

	// 2. 5th-gen stealth fighter with selected wing (crisp amber-gold silhouette rim)
	wingID := findWingCompID(nil, sc5.CompNames)
	sc5.SelectedComp = wingID
	img2, err := r.Render(nil, sc5, swrast.Options{
		Width:     w,
		Height:    h,
		Camera:    cam5,
		Shading:   swrast.ShadingMatte,
		ShowTriad: true,
		DarkTheme: true,
	}, 11)
	if err != nil {
		t.Fatalf("Render 02_5thgen_selected_rim: %v", err)
	}
	// Verify warm amber-gold silhouette pixels (#FACC15 / #F59E0B) are present
	var amberPixels int
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := img2.RGBAAt(x, y)
			if c.R > 190 && c.G > 130 && int(c.R)-int(c.B) > 95 {
				amberPixels++
			}
		}
	}
	if amberPixels < 20 {
		t.Fatalf("02_5thgen_selected_rim expected warm amber-gold rim pixels, got %d", amberPixels)
	}
	savePNG(t, proofDir, "02_5thgen_selected_rim.png", img2)

	// 3. F-16 in Daylight atmospheric sky horizon
	sc16, cam16 := buildRefAircraftScene(t, "f16", "compass_ghost")
	img3, err := r.Render(nil, sc16, swrast.Options{
		Width:     w,
		Height:    h,
		Camera:    cam16,
		Shading:   swrast.ShadingMatte,
		ShowTriad: true,
		DarkTheme: false,
	}, 12)
	if err != nil {
		t.Fatalf("Render 03_f16_daylight_sky: %v", err)
	}
	// Verify upper sky is distinctly blue (B > R) and lower tarmac is neutral gray
	topSky := img3.RGBAAt(w/2, 8)
	botFloor := img3.RGBAAt(w/2, h-8)
	if int(topSky.B)-int(topSky.R) < 40 {
		t.Fatalf("03_f16_daylight_sky expected atmospheric blue zenith, got RGB(%d,%d,%d)", topSky.R, topSky.G, topSky.B)
	}
	if botFloor.R < 95 || botFloor.R > 205 {
		t.Fatalf("03_f16_daylight_sky expected neutral tarmac floor, got RGB(%d,%d,%d)", botFloor.R, botFloor.G, botFloor.B)
	}
	savePNG(t, proofDir, "03_f16_daylight_sky.png", img3)

	// 4. X-Ray cutaway with metallic internal engines/radar
	sc5.SelectedComp = 0
	img4, err := r.Render(nil, sc5, swrast.Options{
		Width:     w,
		Height:    h,
		Camera:    cam5,
		Shading:   swrast.ShadingXRay,
		ShowTriad: true,
		DarkTheme: true,
	}, 13)
	if err != nil {
		t.Fatalf("Render 04_xray_hardware_pbr: %v", err)
	}
	if hits := countDistinctNonBgPixels(img4); hits < 400 {
		t.Fatalf("04_xray_hardware_pbr too few cutaway pixels: %d", hits)
	}
	savePNG(t, proofDir, "04_xray_hardware_pbr.png", img4)
}
