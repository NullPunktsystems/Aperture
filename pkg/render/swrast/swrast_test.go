package swrast

import (
	"image/color"
	"testing"

	"github.com/cinderflaer/aerosym/pkg/math3d"
	"github.com/cinderflaer/aerosym/pkg/render/camera"
	"github.com/cinderflaer/aerosym/pkg/render/scene"
)

func TestSmoothPerPixelPhongShadingWithinSingleTriangle(t *testing.T) {
	// Single large triangle with smoothly tilted vertex normals (< 42 deg from face normal)
	// so true per-pixel Phong shading must produce many distinct shaded pixel colors.
	mb := &scene.MeshBuffer{
		Positions: []float32{
			-2, -2, 0,
			2, -2, 0,
			0, 2, 0,
		},
		Normals: []float32{
			-0.45, -0.25, 0.857,
			0.45, -0.25, 0.857,
			0.0, 0.45, 0.893,
		},
		Indices:     []uint32{0, 1, 2},
		ComponentID: []uint32{1},
		PanelID:     []uint32{1},
	}
	mb.ComputeBBox()

	cam := camera.DefaultIso()
	cam.Target = math3d.Vec3{X: 0, Y: 0, Z: 0}
	cam.YawRad = 0.0
	cam.PitchRad = 1.25
	cam.Distance = 5.5

	fb := NewFramebuffer(160, 160)
	Render(fb, &scene.Scene{Primary: mb}, Options{
		Width:     160,
		Height:    160,
		Camera:    cam,
		Shading:   ShadingMatte,
		DarkTheme: true,
	})

	uniqueColors := make(map[color.RGBA]struct{})
	for y := 0; y < fb.Height; y++ {
		for x := 0; x < fb.Width; x++ {
			comp, _ := fb.PickAt(x, y)
			if comp == 1 {
				uniqueColors[fb.Image.RGBAAt(x, y)] = struct{}{}
			}
		}
	}
	if len(uniqueColors) < 25 {
		t.Fatalf("expected smooth per-pixel Phong gradient (>=25 distinct colors on triangle), got %d", len(uniqueColors))
	}
}

func TestSmoothPerPanelColormapInterpolation(t *testing.T) {
	// Two adjacent triangles sharing an edge with different PerPanel Cp values.
	// Pre-averaging panel scalars onto vertices + per-pixel interpolation must produce
	// a smooth continuous colormap gradient across the quad rather than 2 flat colors.
	mb := &scene.MeshBuffer{
		Positions: []float32{
			-2, -2, 0, // 0
			2, -2, 0, // 1
			2, 2, 0, // 2
			-2, 2, 0, // 3
		},
		Normals: []float32{
			0, 0, 1,
			0, 0, 1,
			0, 0, 1,
			0, 0, 1,
		},
		Indices:     []uint32{0, 1, 2, 0, 2, 3},
		ComponentID: []uint32{1, 1},
		PanelID:     []uint32{1, 2},
	}
	mb.ComputeBBox()

	aero := &scene.AeroOverlay{
		Channel:  scene.ChannelCp,
		PerPanel: true,
		Values:   []float32{-1.0, 1.0},
		MinVal:   -1.0,
		MaxVal:   1.0,
	}

	cam := camera.DefaultIso()
	cam.Target = math3d.Vec3{X: 0, Y: 0, Z: 0}
	cam.YawRad = 0.0
	cam.PitchRad = 1.35
	cam.Distance = 6.0

	fb := NewFramebuffer(160, 160)
	Render(fb, &scene.Scene{Primary: mb, Aero: aero}, Options{
		Width:        160,
		Height:       160,
		Camera:       cam,
		Shading:      ShadingColormap,
		ColormapName: "turbo",
		DarkTheme:    true,
	})

	uniqueColors := make(map[color.RGBA]struct{})
	for y := 0; y < fb.Height; y++ {
		for x := 0; x < fb.Width; x++ {
			comp, _ := fb.PickAt(x, y)
			if comp == 1 {
				uniqueColors[fb.Image.RGBAAt(x, y)] = struct{}{}
			}
		}
	}
	if len(uniqueColors) < 30 {
		t.Fatalf("expected smooth continuous Cp colormap gradient (>=30 distinct colors), got %d", len(uniqueColors))
	}
}
