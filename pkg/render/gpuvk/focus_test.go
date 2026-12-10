package gpuvk

import (
	"math"
	"testing"

	"github.com/cinderflaer/aperture/pkg/math3d"
	"github.com/cinderflaer/aperture/pkg/model"
	"github.com/cinderflaer/aperture/pkg/render/camera"
	"github.com/cinderflaer/aperture/pkg/render/pick"
	"github.com/cinderflaer/aperture/pkg/render/scene"
	"github.com/cinderflaer/aperture/pkg/render/swrast"
)

func TestFocusIsolationMovesNonFocusedPartsToTranslucentGhost(t *testing.T) {
	t.Parallel()

	m := &model.AircraftModel{
		Meta: model.AircraftMetadata{ID: "focus-iso-test", Name: "Focus Isolation Test"},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{{
				ID: "fuselage", Name: "Fuselage",
				Sections: []model.FuselageSection{
					{StationX: 0.0, Width: 0.2, Height: 0.2},
					{StationX: 5.0, Width: 1.4, Height: 1.4},
					{StationX: 12.0, Width: 0.8, Height: 0.8},
				},
			}},
			Wings: []model.WingSpec{{
				ID: "main_wing", Name: "Main Wing", Role: "main_wing", Symmetric: true,
				OriginCAD: math3d.Vec3{X: 4.5, Y: 0.5, Z: 0},
				Sections: []model.WingSection{
					{SpanY: 0.0, Chord: 2.5},
					{SpanY: 4.0, Chord: 1.0},
				},
			}},
		},
	}

	mb := scene.BuildAircraftPreviewMesh(m)
	compNames := scene.BuildComponentNames(m)
	const dimAlpha = float32(0.08)

	sc := &scene.Scene{
		Primary:       mb,
		CompNames:     compNames,
		SelectedComp:  2,
		FocusCompID:   2, // Focus the main wing
		FocusDimAlpha: dimAlpha,
	}
	opts := swrast.Options{
		Camera:    camera.DefaultIso(),
		Shading:   swrast.ShadingMatte,
		DarkTheme: true,
	}

	geo := buildSceneGeometry(sc, opts)

	var opaqueWing, opaqueOther, ghostFuselage int
	for _, v := range geo.opaqueVerts {
		cid, _ := pick.DecodePickID(v.pickID)
		if cid == 2 {
			opaqueWing++
			if v.a < 0.99 {
				t.Fatalf("focused wing vertex must stay 100%% opaque, got alpha=%.3f", v.a)
			}
		} else if cid != 0 {
			opaqueOther++
		}
	}
	for _, v := range geo.translucentVerts {
		cid, _ := pick.DecodePickID(v.pickID)
		if cid == 1 {
			ghostFuselage++
			if math.Abs(float64(v.a-dimAlpha)) > 1e-4 {
				t.Fatalf("non-focused fuselage ghost vertex alpha=%.4f, want %.4f", v.a, dimAlpha)
			}
		}
	}
	if opaqueWing == 0 {
		t.Fatalf("expected focused wing vertices in opaqueVerts")
	}
	if opaqueOther != 0 {
		t.Fatalf("expected 0 non-focused component vertices in opaqueVerts, got %d", opaqueOther)
	}
	if ghostFuselage == 0 {
		t.Fatalf("expected non-focused fuselage vertices moved to translucentVerts with alpha=%.2f", dimAlpha)
	}

	// Verify Live RT BVH also ghosts non-focused triangles while keeping focused wing opaque.
	bvh := BuildSceneBVH(sc, opts)
	var bvhOpaque, bvhGhost int
	for _, tri := range bvh.Tris {
		if tri.Transmission > 0.90 && math.Abs(float64(tri.AlbA-dimAlpha)) < 1e-4 {
			bvhGhost++
		} else if tri.Transmission < 0.10 {
			bvhOpaque++
		}
	}
	if bvhOpaque == 0 || bvhGhost == 0 {
		t.Fatalf("expected Live RT BVH to have both opaque focused tris (%d) and ghosted tris (%d)", bvhOpaque, bvhGhost)
	}
}
