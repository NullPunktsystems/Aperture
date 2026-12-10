package gpuvk

import (
	"testing"

	"github.com/cinderflaer/aperture/pkg/hardware"
	"github.com/cinderflaer/aperture/pkg/livery"
	"github.com/cinderflaer/aperture/pkg/math3d"
	"github.com/cinderflaer/aperture/pkg/model"
	"github.com/cinderflaer/aperture/pkg/render/camera"
	"github.com/cinderflaer/aperture/pkg/render/pick"
	"github.com/cinderflaer/aperture/pkg/render/scene"
	"github.com/cinderflaer/aperture/pkg/render/swrast"
)

func TestBuildSceneGeometryFailingWingCrimsonTint(t *testing.T) {
	t.Parallel()

	m := &model.AircraftModel{
		Meta: model.AircraftMetadata{ID: "fail-tint-test", Name: "Detached Wing Test"},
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
				OriginCAD: math3d.Vec3{X: 4.5, Y: 3.0, Z: 0}, // detached 3 m from fuselage
				Sections: []model.WingSection{
					{SpanY: 0.0, Chord: 2.5},
					{SpanY: 4.0, Chord: 1.0},
				},
			}},
		},
	}

	mb := scene.BuildAircraftPreviewMesh(m)
	compNames := scene.BuildComponentNames(m)
	opts := swrast.Options{
		Camera:    camera.DefaultIso(),
		Shading:   swrast.ShadingMatte,
		DarkTheme: true,
	}

	// 1. With FailingComponentIDs containing "main_wing", wing vertices (compID=2)
	// must be strongly tinted crimson (#DC2626), while fuselage vertices (compID=1) stay neutral.
	scFail := &scene.Scene{
		Primary:             mb,
		CompNames:           compNames,
		FailingComponentIDs: []string{"main_wing"},
	}
	geoFail := buildSceneGeometry(scFail, opts)

	var fuseCount, wingCount int
	for _, v := range geoFail.opaqueVerts {
		compID, _ := pick.DecodePickID(v.pickID)
		switch compID {
		case 1:
			fuseCount++
			if v.r-v.b > 0.15 {
				t.Fatalf("fuselage vertex unexpectedly tinted red: rgb=(%.3f, %.3f, %.3f)", v.r, v.g, v.b)
			}
		case 2:
			wingCount++
			if v.r < 0.78 || v.g > 0.38 || v.b > 0.38 {
				t.Fatalf("detached wing vertex missing crimson tint (#DC2626): rgb=(%.3f, %.3f, %.3f)", v.r, v.g, v.b)
			}
			if v.rr < 0.80 || v.rg > 0.25 || v.rb > 0.25 || v.rStr < 0.80 {
				t.Fatalf("detached wing vertex missing crimson rim: rim=(%.3f, %.3f, %.3f) str=%.2f", v.rr, v.rg, v.rb, v.rStr)
			}
		}
	}
	if fuseCount == 0 || wingCount == 0 {
		t.Fatalf("expected non-zero fuselage (%d) and wing (%d) vertices", fuseCount, wingCount)
	}

	// 2. Without FailingComponentIDs, wing vertices must remain untinted neutral gray.
	scClean := &scene.Scene{
		Primary:   mb,
		CompNames: compNames,
	}
	geoClean := buildSceneGeometry(scClean, opts)
	for _, v := range geoClean.opaqueVerts {
		compID, _ := pick.DecodePickID(v.pickID)
		if compID == 2 && v.r-v.b > 0.15 {
			t.Fatalf("clean wing vertex unexpectedly tinted red: rgb=(%.3f, %.3f, %.3f)", v.r, v.g, v.b)
		}
	}
}

func TestEmptySceneGridInternalHardwareBlankLiveryAndScaleGizmo(t *testing.T) {
	t.Parallel()

	opts := swrast.Options{
		Camera:    camera.DefaultIso(),
		Shading:   swrast.ShadingMatte,
		DarkTheme: true,
	}

	// 1. Empty canvas must still generate ground grid lines, skip shadow quad,
	// and render internal HardwareParts immediately.
	engMesh := scene.BuildHardwareMesh(hardware.HardwareItem{
		CatalogID: "f110_ge_129",
		Category:  hardware.CategoryEngine,
		Mount:     hardware.MountInternal,
		LengthM:   4.62,
		WidthM:    1.18,
		HeightM:   1.18,
	}, math3d.Vec3{}, 1000)

	emptySc := &scene.Scene{
		Primary: &scene.MeshBuffer{BBox: math3d.EmptyBBox3()},
		HardwareParts: []scene.MovingPartMesh{{
			Mesh:     engMesh,
			Role:     "hw_engine",
			External: false,
		}},
		StationLoops: [][]math3d.Vec3{
			{{X: 0, Y: 1, Z: 0}, {X: 0, Y: 0, Z: 1}, {X: 0, Y: -1, Z: 0}},
		},
	}
	geo := buildSceneGeometry(emptySc, opts)
	if len(geo.gridLines) == 0 {
		t.Fatalf("expected non-empty ground grid lines on empty canvas")
	}
	if len(geo.translucentVerts) != 0 {
		t.Fatalf("expected no ground shadow quad on empty canvas, got %d translucent verts", len(geo.translucentVerts))
	}
	if len(geo.opaqueVerts) == 0 {
		t.Fatalf("expected internal engine hardware to render on empty canvas")
	}
	if len(geo.overlayLines) == 0 {
		t.Fatalf("expected StationLoops purple lines in overlayLines")
	}

	// 2. Blank livery must be treated as neutral matte (no livery decals/stripes).
	if !isBlankLivery(nil) || !isBlankLivery(&livery.LiverySpec{ID: "blank"}) || !isBlankLivery(&livery.LiverySpec{ID: "primer"}) || !isBlankLivery(&livery.LiverySpec{ID: "bare"}) {
		t.Fatalf("expected nil/blank/primer/bare liveries to be recognized as blank")
	}
	if isBlankLivery(&livery.LiverySpec{ID: "compass_ghost"}) {
		t.Fatalf("expected named livery compass_ghost not to be treated as blank")
	}

	// 3. Scale gizmo emits cube end-caps (distinct vertex count from translate cone gizmo).
	gTrans := &scene.GizmoState{Visible: true, Mode: scene.GizmoTranslate}
	gScale := &scene.GizmoState{Visible: true, Mode: scene.GizmoScale}
	vTrans := buildGizmoVerts(gTrans, camera.DefaultIso(), false)
	vScale := buildGizmoVerts(gScale, camera.DefaultIso(), false)
	if len(vTrans) == 0 || len(vScale) == 0 || len(vTrans) == len(vScale) {
		t.Fatalf("expected distinct non-empty translate (%d) vs scale (%d) gizmo geometry", len(vTrans), len(vScale))
	}
}

func TestOpenNacelleAndCockpitHardwareVisibleWithPrimary(t *testing.T) {
	t.Parallel()

	primary := &scene.MeshBuffer{
		Positions:   []float32{0, 0, 0, 1, 0, 0, 0, 1, 0},
		Normals:     []float32{0, 0, 1, 0, 0, 1, 0, 0, 1},
		Indices:     []uint32{0, 1, 2},
		ComponentID: []uint32{1},
		PanelID:     []uint32{1},
		BBox:        math3d.BBox3{Min: math3d.Vec3{X: 0, Y: 0, Z: 0}, Max: math3d.Vec3{X: 1, Y: 1, Z: 1}},
	}
	unitTri := func(compID uint32) *scene.MeshBuffer {
		return &scene.MeshBuffer{
			Positions:   []float32{2, 0, 0, 3, 0, 0, 2, 1, 0},
			Normals:     []float32{0, 0, 1, 0, 0, 1, 0, 0, 1},
			Indices:     []uint32{0, 1, 2},
			ComponentID: []uint32{compID},
			PanelID:     []uint32{1},
			BBox:        math3d.BBox3{Min: math3d.Vec3{X: 2, Y: 0, Z: 0}, Max: math3d.Vec3{X: 3, Y: 1, Z: 1}},
		}
	}

	sc := &scene.Scene{
		Primary: primary,
		HardwareParts: []scene.MovingPartMesh{
			{Mesh: unitTri(101), Role: "hw_engine_core", External: false},
			{Mesh: unitTri(102), Role: "hw_exhaust_shroud", External: false},
			{Mesh: unitTri(103), Role: "hw_cockpit", External: false},
			{Mesh: unitTri(104), Role: "hw_inlet_duct", External: false},
			{Mesh: unitTri(105), Role: "hw_avionics", External: false},
		},
	}

	// Matte mode must include Primary (1 tri) + 4 always-visible hardware roles (4 tris) = 5 tris (15 verts),
	// while excluding internal hw_avionics.
	matteOpts := swrast.Options{
		Camera:    camera.DefaultIso(),
		Shading:   swrast.ShadingMatte,
		DarkTheme: true,
	}
	geo := buildSceneGeometry(sc, matteOpts)
	const wantTris = 5
	if gotVerts := len(geo.opaqueVerts); gotVerts != wantTris*3 {
		t.Fatalf("matte opaqueVerts = %d (%d tris), want %d (%d tris)", gotVerts, gotVerts/3, wantTris*3, wantTris)
	}

	// Live GPU RT BVH must include the exact same 5 triangles.
	bvh := BuildSceneBVH(sc, matteOpts)
	if len(bvh.Tris) != wantTris {
		t.Fatalf("live RT BVH tris = %d, want %d", len(bvh.Tris), wantTris)
	}
}
