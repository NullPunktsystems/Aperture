package render_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"image/color"
	"image/png"
	"math"
	"testing"

	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/render"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/pick"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
)

func sampleAircraftScene() *scene.Scene {
	m := &model.AircraftModel{
		Meta: model.AircraftMetadata{ID: "f16-test", Name: "F-16 Test"},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{{
				ID: "fuse", Name: "Fuselage",
				Sections: []model.FuselageSection{
					{StationX: 0.0, Width: 0.1, Height: 0.1},
					{StationX: 3.0, Width: 1.4, Height: 1.3},
					{StationX: 9.0, Width: 1.6, Height: 1.4},
					{StationX: 14.5, Width: 0.9, Height: 0.9},
				},
			}},
			Wings: []model.WingSpec{{
				ID: "main_wing", Name: "Main Wing", Role: "main_wing", Symmetric: true,
				OriginCAD: math3d.Vec3{X: 5.0, Y: 0, Z: 0},
				Sections: []model.WingSection{
					{SpanY: 0.0, Chord: 4.2, SweepRad: 0.698},
					{SpanY: 4.8, Chord: 1.1, SweepRad: 0.698},
				},
			}},
		},
	}
	_ = m.Finalize()
	mesh := scene.BuildAircraftPreviewMesh(m)
	nTris := mesh.TriangleCount()
	cp := make([]float32, nTris)
	for i := range cp {
		cp[i] = -1.2 + 2.2*float32(i)/float32(max(nTris-1, 1))
	}
	return &scene.Scene{
		Primary: mesh,
		Ghost:   mesh,
		Aero: &scene.AeroOverlay{
			Channel:  scene.ChannelCp,
			Values:   cp,
			PerPanel: true,
			MinVal:   -1.2,
			MaxVal:   1.0,
		},
		MachCones: []scene.MachCone{{
			Apex:      [3]float32{0, 0, 0},
			Axis:      [3]float32{1, 0, 0},
			HalfAngle: float32(math.Asin(1.0 / 1.6)),
			Length:    15.0,
		}},
		Streamlines: &scene.StreamlineSet{
			Points:  []float32{0, 2, 0.2, 6, 2.2, 0.3, 14, 2.5, 0.1},
			Scalars: []float32{0.2, 0.6, 0.9},
			Offsets: []uint32{0, 3},
		},
		Markers: []scene.Marker{
			{Kind: scene.MarkerCG, Label: "CG", Position: math3d.Vec3{X: 6.5, Y: 0, Z: 0}, Color: color.RGBA{R: 234, G: 179, B: 8, A: 255}},
		},
	}
}

func TestRenderViewportDeterministic(t *testing.T) {
	sc := sampleAircraftScene()
	req := render.RenderRequest{
		Backend:      render.BackendSoftware,
		Width:        640,
		Height:       360,
		Scene:        sc,
		Preset:       render.ViewIso34,
		Shading:      swrast.ShadingColormap,
		Colormap:     "coolwarm",
		ShowColorbar: true,
		ShowMarkers:  true,
		Theme:        "dark",
	}

	r1, err := render.RenderViewport(context.Background(), req)
	if err != nil {
		t.Fatalf("RenderViewport 1 failed: %v", err)
	}
	r2, err := render.RenderViewport(context.Background(), req)
	if err != nil {
		t.Fatalf("RenderViewport 2 failed: %v", err)
	}
	if sha256.Sum256(r1.PNG) != sha256.Sum256(r2.PNG) {
		t.Fatalf("software rasterizer is not bit-exact deterministic across runs")
	}
	img, err := png.Decode(bytes.NewReader(r1.PNG))
	if err != nil {
		t.Fatalf("invalid PNG output: %v", err)
	}
	if img.Bounds().Dx() != 640 || img.Bounds().Dy() != 360 {
		t.Fatalf("unexpected PNG dimensions: %v", img.Bounds())
	}
}

func TestRenderQuadViewAndSlicePlane(t *testing.T) {
	sc := sampleAircraftScene()
	slice := [4]float32{1, 0, 0, -6.0} // Clip forward of X=6m
	res, err := render.RenderViewport(context.Background(), render.RenderRequest{
		Backend:      render.BackendSoftware,
		Width:        640,
		Height:       480,
		Scene:        sc,
		Preset:       render.ViewQuad3View,
		Shading:      swrast.ShadingWireframeHLR,
		ShowMarkers:  true,
		SlicePlane:   &slice,
		Theme:        "light",
	})
	if err != nil {
		t.Fatalf("QuadView render failed: %v", err)
	}
	if len(res.PNG) < 512 {
		t.Fatalf("unexpectedly small PNG (%d bytes)", len(res.PNG))
	}
}

func TestPickIDAndRayMesh(t *testing.T) {
	id := pick.EncodePickID(7, 12345)
	c, p := pick.DecodePickID(id)
	if c != 7 || p != 12345 {
		t.Fatalf("PickID roundtrip mismatch: got (%d, %d)", c, p)
	}

	sc := sampleAircraftScene()
	cam := camera.DefaultIso()
	cam.FitBBox(sc.Primary.BBox)
	orig, dir := cam.RayFromNDC(0, 0, 16.0/9.0)
	hit := pick.RayMesh(sc.Primary, orig, dir)
	if !hit.Found || hit.ComponentID == 0 {
		t.Fatalf("expected center ray to hit aircraft mesh, got %+v", hit)
	}
}
