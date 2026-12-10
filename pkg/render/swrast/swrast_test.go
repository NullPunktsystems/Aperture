package swrast

import (
	"crypto/sha256"
	"image/color"
	"math"
	"testing"
	"time"

	"github.com/cinderflaer/aperture/pkg/livery"
	"github.com/cinderflaer/aperture/pkg/math3d"
	"github.com/cinderflaer/aperture/pkg/model"
	"github.com/cinderflaer/aperture/pkg/render/camera"
	"github.com/cinderflaer/aperture/pkg/render/pick"
	"github.com/cinderflaer/aperture/pkg/render/scene"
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

func makeBoxMesh(cx, cy, cz, sx, sy, sz float32, compID uint32) *scene.MeshBuffer {
	hx, hy, hz := sx*0.5, sy*0.5, sz*0.5
	corners := [8][3]float32{
		{cx - hx, cy - hy, cz - hz},
		{cx + hx, cy - hy, cz - hz},
		{cx + hx, cy + hy, cz - hz},
		{cx - hx, cy + hy, cz - hz},
		{cx - hx, cy - hy, cz + hz},
		{cx + hx, cy - hy, cz + hz},
		{cx + hx, cy + hy, cz + hz},
		{cx - hx, cy + hy, cz + hz},
	}
	faces := [6][4]int{
		{4, 5, 6, 7}, // +Z
		{0, 3, 2, 1}, // -Z
		{1, 2, 6, 5}, // +X
		{0, 4, 7, 3}, // -X
		{2, 3, 7, 6}, // +Y
		{0, 1, 5, 4}, // -Y
	}
	normals := [6][3]float32{
		{0, 0, 1},
		{0, 0, -1},
		{1, 0, 0},
		{-1, 0, 0},
		{0, 1, 0},
		{0, -1, 0},
	}
	mb := &scene.MeshBuffer{}
	var panelID uint32 = 1
	for fi, f := range faces {
		base := uint32(len(mb.Positions) / 3)
		n := normals[fi]
		for _, ci := range f {
			p := corners[ci]
			mb.Positions = append(mb.Positions, p[0], p[1], p[2])
			mb.Normals = append(mb.Normals, n[0], n[1], n[2])
		}
		mb.Indices = append(mb.Indices, base, base+1, base+2, base, base+2, base+3)
		mb.ComponentID = append(mb.ComponentID, compID, compID)
		mb.PanelID = append(mb.PanelID, panelID, panelID)
		panelID++
	}
	mb.ComputeBBox()
	return mb
}

func makeBenchmarkAircraftModel() (*model.AircraftModel, *scene.MeshBuffer) {
	m := &model.AircraftModel{
		Meta: model.AircraftMetadata{ID: "jet-bench", Name: "Jet Bench"},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{{
				ID: "fuselage", Name: "Fuselage",
				Sections: []model.FuselageSection{
					{StationX: 0.0, Width: 0.12, Height: 0.12},
					{StationX: 2.5, Width: 1.35, Height: 1.25},
					{StationX: 6.0, Width: 1.85, Height: 1.55},
					{StationX: 10.5, Width: 1.75, Height: 1.45},
					{StationX: 14.5, Width: 1.10, Height: 1.00},
				},
			}},
			Wings: []model.WingSpec{
				{
					ID: "main_wing", Name: "Main Wing", Role: "main_wing", Symmetric: true,
					OriginCAD: math3d.Vec3{X: 5.0, Y: 0, Z: 0},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 4.5, SweepRad: 0.65},
						{SpanY: 5.2, Chord: 1.2, SweepRad: 0.65},
					},
				},
				{
					ID: "htail", Name: "Horizontal Tail", Role: "htail", Symmetric: true,
					OriginCAD: math3d.Vec3{X: 11.8, Y: 0, Z: 0.1},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 2.0, SweepRad: 0.55},
						{SpanY: 2.6, Chord: 0.7, SweepRad: 0.55},
					},
				},
			},
		},
	}
	_ = m.Finalize()
	return m, scene.BuildAircraftPreviewMesh(m)
}

func makeBenchmarkAircraftMesh() *scene.MeshBuffer {
	_, mb := makeBenchmarkAircraftModel()
	return mb
}

func TestGizmoRenderAndPicking(t *testing.T) {
	// Verify pick.IsGizmoComp helper and Encode/Decode roundtrip
	for wantAxis, cid := range []uint32{pick.CompGizmoX, pick.CompGizmoY, pick.CompGizmoZ} {
		gotAxis, ok := pick.IsGizmoComp(cid)
		if !ok || gotAxis != wantAxis {
			t.Fatalf("IsGizmoComp(%d) = (%d, %v), want (%d, true)", cid, gotAxis, ok, wantAxis)
		}
		enc := pick.EncodePickID(cid, 0)
		decComp, _ := pick.DecodePickID(enc)
		if decComp != cid {
			t.Fatalf("EncodePickID/DecodePickID roundtrip for gizmo %d got %d", cid, decComp)
		}
	}
	if axis, ok := pick.IsGizmoComp(42); ok || axis != -1 {
		t.Fatalf("IsGizmoComp(42) = (%d, %v), want (-1, false)", axis, ok)
	}

	// Render a scene where the gizmo sits right inside/overlapping a large primary box
	// to verify always-on-top rendering and accurate 3D + 10px tolerance picking.
	origin := math3d.Vec3{X: 0, Y: 0, Z: 0}
	scale := 2.4
	sc := &scene.Scene{
		Primary: makeBoxMesh(0, 0, 0, 3.0, 3.0, 3.0, 1),
		Gizmo: &scene.GizmoState{
			Visible:    true,
			Origin:     origin,
			Scale:      scale,
			ActiveAxis: 0,
		},
	}

	cam := camera.DefaultIso()
	cam.Target = origin
	cam.YawRad = 0.75
	cam.PitchRad = 0.45
	cam.Distance = 10.0

	const w, h = 400, 300
	vp := cam.ViewProj(float64(w) / float64(h))
	project := func(p math3d.Vec3) (int, int) {
		cx, cy, _, cw := vp.TransformPoint(float32(p.X), float32(p.Y), float32(p.Z))
		return int((cx/cw + 1.0) * float32(w) * 0.5), int((1.0 - cy/cw) * float32(h) * 0.5)
	}

	for _, halfRes := range []bool{false, true} {
		fb := NewFramebuffer(w, h)
		Render(fb, sc, Options{
			Width:     w,
			Height:    h,
			Camera:    cam,
			Shading:   ShadingMatte,
			DarkTheme: true,
			HalfRes:   halfRes,
		})

		checks := []struct {
			name     string
			pt       math3d.Vec3
			wantComp uint32
			wantAxis int
		}{
			{"+X", math3d.Vec3{X: scale * 0.72, Y: 0, Z: 0}, pick.CompGizmoX, 0},
			{"+Y", math3d.Vec3{X: 0, Y: scale * 0.72, Z: 0}, pick.CompGizmoY, 1},
			{"+Z", math3d.Vec3{X: 0, Y: 0, Z: scale * 0.72}, pick.CompGizmoZ, 2},
		}
		for _, tc := range checks {
			px, py := project(tc.pt)
			comp, _ := fb.PickAt(px, py)
			if comp != tc.wantComp {
				t.Fatalf("HalfRes=%v axis %s at (%d,%d): PickAt comp=%d, want %d", halfRes, tc.name, px, py, comp, tc.wantComp)
			}
			if axis, ok := pick.IsGizmoComp(comp); !ok || axis != tc.wantAxis {
				t.Fatalf("HalfRes=%v axis %s: IsGizmoComp(%d) = (%d,%v), want (%d,true)", halfRes, tc.name, comp, axis, ok, tc.wantAxis)
			}
			// Verify generous hit tolerance (5px perpendicular offset still picks the axis)
			compOff, _ := fb.PickAt(px+4, py+4)
			if compOff != tc.wantComp {
				t.Fatalf("HalfRes=%v axis %s tolerance (+4,+4) at (%d,%d): PickAt comp=%d, want %d", halfRes, tc.name, px+4, py+4, compOff, tc.wantComp)
			}
		}
	}
}

func TestMovingPartLayerRender(t *testing.T) {
	primary := makeBenchmarkAircraftMesh()
	cam := camera.DefaultIso()
	cam.FitBBox(primary.BBox)

	const w, h = 480, 320
	opts := Options{
		Width:       w,
		Height:      h,
		Camera:      cam,
		Shading:     ShadingMatte,
		ShowMarkers: true,
		DarkTheme:   true,
	}

	baseScene := &scene.Scene{Primary: primary}
	fbBase := NewFramebuffer(w, h)
	Render(fbBase, baseScene, opts)

	movingScene := &scene.Scene{
		Primary: primary,
		MovingParts: []scene.MovingPartMesh{
			{Mesh: makeBoxMesh(6.2, 0.0, -1.6, 0.7, 0.45, 0.7, 10), Role: "landing_gear_tire"},
			{Mesh: makeBoxMesh(6.2, 0.0, -0.9, 0.22, 0.22, 1.0, 11), Role: "landing_gear_strut"},
			{Mesh: makeBoxMesh(7.6, 2.8, -0.15, 0.9, 2.2, 0.16, 12), Role: "flap", Deflected: true},
			{Mesh: makeBoxMesh(4.2, 0.0, 1.05, 2.8, 0.95, 0.65, 13), Role: "canopy"},
			{Mesh: makeBoxMesh(14.9, 0.0, 0.0, 1.1, 0.9, 0.9, 14), Role: "tvc_nozzle", Deflected: true},
		},
		ActiveLoop: []math3d.Vec3{
			{X: 6.0, Y: 0.95, Z: 0.0},
			{X: 6.0, Y: 0.0, Z: 0.80},
			{X: 6.0, Y: -0.95, Z: 0.0},
			{X: 6.0, Y: 0.0, Z: -0.80},
		},
		ControlPoints: []math3d.Vec3{
			{X: 5.0, Y: 0.0, Z: 0.0},
			{X: 9.5, Y: 0.0, Z: 0.0},
			{X: 8.9, Y: 5.2, Z: 0.0},
			{X: 10.1, Y: 5.2, Z: 0.0},
		},
		Markers: []scene.Marker{
			{Kind: scene.MarkerCG, Label: "CG", Position: math3d.Vec3{X: 6.8, Y: 0, Z: 0}},
		},
	}

	fb1 := NewFramebuffer(w, h)
	Render(fb1, movingScene, opts)
	fb2 := NewFramebuffer(w, h)
	Render(fb2, movingScene, opts)

	// Verify bit-exact determinism across runs
	if sha256.Sum256(fb1.Image.Pix) != sha256.Sum256(fb2.Image.Pix) {
		t.Fatalf("moving-part render is not bit-exact deterministic")
	}

	// Verify moving parts + overlays produced substantial distinct pixels vs primary-only
	diffPixels := 0
	for i := 0; i < len(fb1.Image.Pix); i += 4 {
		if fb1.Image.Pix[i] != fbBase.Image.Pix[i] ||
			fb1.Image.Pix[i+1] != fbBase.Image.Pix[i+1] ||
			fb1.Image.Pix[i+2] != fbBase.Image.Pix[i+2] {
			diffPixels++
		}
	}
	if diffPixels < 400 {
		t.Fatalf("expected >=400 distinct pixels from articulated moving parts & overlays, got %d", diffPixels)
	}
}

func TestHalfResFastInteractiveBudget(t *testing.T) {
	acModel, primary := makeBenchmarkAircraftModel()
	liv := livery.DefaultForAircraft(acModel)
	sc := &scene.Scene{
		Primary:   primary,
		Livery:    &liv,
		CompNames: scene.BuildComponentNames(acModel),
		MovingParts: []scene.MovingPartMesh{
			{Mesh: makeBoxMesh(6.2, 0.0, -1.5, 0.6, 0.4, 0.6, 10), Role: "landing_gear_tire"},
			{Mesh: makeBoxMesh(4.2, 0.0, 1.0, 2.6, 0.9, 0.6, 13), Role: "canopy"},
		},
		Gizmo: &scene.GizmoState{
			Visible:    true,
			Origin:     math3d.Vec3{X: 6.5, Y: 0, Z: 0},
			Scale:      2.5,
			ActiveAxis: 1,
		},
	}
	cam := camera.DefaultIso()
	cam.FitBBox(primary.BBox)
	cam.Distance *= 0.62 // Realistic hero-viewport framing where the jet fills the 800x600 canvas

	const w, h = 800, 600
	fbFull := NewFramebuffer(w, h)
	fbHalf := NewFramebuffer(w, h)

	fullOpts := Options{
		Width:     w,
		Height:    h,
		Camera:    cam,
		Shading:   ShadingMatte,
		ShowTriad: true,
		DarkTheme: true,
		HalfRes:   false,
	}
	halfOpts := fullOpts
	halfOpts.HalfRes = true

	// Warm up reusable scratch buffers on both framebuffers
	Render(fbFull, sc, fullOpts)
	Render(fbHalf, sc, halfOpts)

	const iters = 8
	t0 := time.Now()
	for i := 0; i < iters; i++ {
		Render(fbFull, sc, fullOpts)
	}
	fullDur := time.Since(t0) / iters

	t1 := time.Now()
	for i := 0; i < iters; i++ {
		Render(fbHalf, sc, halfOpts)
	}
	halfDur := time.Since(t1) / iters

	speedup := float64(fullDur) / math.Max(float64(halfDur), 1)
	t.Logf("800x600 render: full=%v, half=%v (speedup=%.2fx)", fullDur, halfDur, speedup)

	if halfDur >= 150*time.Millisecond {
		t.Fatalf("HalfRes 800x600 render took %v, exceeds 150ms parallel-race ceiling", halfDur)
	}
	if halfDur >= fullDur {
		t.Fatalf("HalfRes (%v) was not faster than full-res (%v)", halfDur, fullDur)
	}
}

func BenchmarkHalfRes800x600(b *testing.B) {
	acModel, primary := makeBenchmarkAircraftModel()
	liv := livery.DefaultForAircraft(acModel)
	sc := &scene.Scene{
		Primary:   primary,
		Livery:    &liv,
		CompNames: scene.BuildComponentNames(acModel),
		MovingParts: []scene.MovingPartMesh{
			{Mesh: makeBoxMesh(6.2, 0.0, -1.5, 0.6, 0.4, 0.6, 10), Role: "landing_gear_tire"},
			{Mesh: makeBoxMesh(4.2, 0.0, 1.0, 2.6, 0.9, 0.6, 13), Role: "canopy"},
		},
		Gizmo: &scene.GizmoState{
			Visible:    true,
			Origin:     math3d.Vec3{X: 6.5, Y: 0, Z: 0},
			Scale:      2.5,
			ActiveAxis: 1,
		},
	}
	cam := camera.DefaultIso()
	cam.FitBBox(primary.BBox)
	cam.Distance *= 0.62

	const w, h = 800, 600
	fb := NewFramebuffer(w, h)
	opts := Options{
		Width:     w,
		Height:    h,
		Camera:    cam,
		Shading:   ShadingMatte,
		ShowTriad: true,
		DarkTheme: true,
		HalfRes:   true,
	}
	Render(fb, sc, opts) // warm up scratch buffers
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		Render(fb, sc, opts)
	}
}

func TestXRayHardwareCutawayRender(t *testing.T) {
	// Outer fuselage box enclosing distinct internal hardware assemblies:
	// an aft burnt-orange engine (hw_engine) and a forward cyan radar (hw_avionics),
	// plus an external slate pylon (hw_pylon).
	outerShell := makeBoxMesh(6.0, 0.0, 0.0, 10.0, 2.6, 2.2, 1)
	engineMesh := makeBoxMesh(8.2, 0.0, 0.0, 3.2, 1.2, 1.2, 101)
	avionicsMesh := makeBoxMesh(2.8, 0.0, 0.0, 1.4, 1.1, 1.1, 102)
	extPylonMesh := makeBoxMesh(6.0, 0.0, 1.8, 2.2, 0.8, 0.7, 103)

	sc := &scene.Scene{
		Primary: outerShell,
		HardwareParts: []scene.MovingPartMesh{
			{Mesh: engineMesh, Role: "hw_engine", External: false},
			{Mesh: avionicsMesh, Role: "hw_avionics", External: false},
			{Mesh: extPylonMesh, Role: "hw_pylon", External: true},
		},
	}

	cam := camera.DefaultIso()
	cam.FitBBox(outerShell.BBox)
	cam.Distance *= 1.05

	const w, h = 240, 180
	fbXRay := NewFramebuffer(w, h)
	Render(fbXRay, sc, Options{
		Width:     w,
		Height:    h,
		Camera:    cam,
		Shading:   ShadingXRay,
		DarkTheme: true,
	})

	var engineHits, avionicsHits, orangePixels, cyanPixels int
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			comp, _ := fbXRay.PickAt(x, y)
			c := fbXRay.Image.RGBAAt(x, y)
			if comp == 101 {
				engineHits++
				// Burnt orange (#E07A2F) blended under subtle steel-gray ghost OML still has R noticeably > B
				if int(c.R) > int(c.B)+25 {
					orangePixels++
				}
			}
			if comp == 102 {
				avionicsHits++
				// Cyan (#2EA8B8) blended under steel-gray ghost OML has B noticeably > R
				if int(c.B) > int(c.R)+20 {
					cyanPixels++
				}
			}
		}
	}

	if engineHits < 40 || orangePixels < 25 {
		t.Fatalf("expected opaque burnt-orange hw_engine visible through translucent X-Ray OML shell; engineHits=%d orangePixels=%d", engineHits, orangePixels)
	}
	if avionicsHits < 20 || cyanPixels < 10 {
		t.Fatalf("expected opaque cyan hw_avionics visible through translucent X-Ray OML shell; avionicsHits=%d cyanPixels=%d", avionicsHits, cyanPixels)
	}

	// Verify ShadingMatte hides internal hardware while keeping external hardware visible.
	fbMatte := NewFramebuffer(w, h)
	Render(fbMatte, sc, Options{
		Width:     w,
		Height:    h,
		Camera:    cam,
		Shading:   ShadingMatte,
		DarkTheme: true,
	})
	var matteInternalHits, matteExternalHits int
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			comp, _ := fbMatte.PickAt(x, y)
			if comp == 101 || comp == 102 {
				matteInternalHits++
			}
			if comp == 103 {
				matteExternalHits++
			}
		}
	}
	if matteInternalHits != 0 {
		t.Fatalf("expected 0 internal hardware hits in ShadingMatte, got %d", matteInternalHits)
	}
	if matteExternalHits < 10 {
		t.Fatalf("expected external hw_pylon visible in ShadingMatte, got %d hits", matteExternalHits)
	}
}

func makeBenchScene() (*scene.Scene, camera.State) {
	acModel, primary := makeBenchmarkAircraftModel()
	liv := livery.DefaultForAircraft(acModel)
	sc := &scene.Scene{
		Primary:   primary,
		Livery:    &liv,
		CompNames: scene.BuildComponentNames(acModel),
		MovingParts: []scene.MovingPartMesh{
			{Mesh: makeBoxMesh(6.2, 0.0, -1.5, 0.6, 0.4, 0.6, 10), Role: "landing_gear_tire"},
			{Mesh: makeBoxMesh(4.2, 0.0, 1.0, 2.6, 0.9, 0.6, 13), Role: "canopy"},
		},
		Gizmo: &scene.GizmoState{
			Visible:    true,
			Origin:     math3d.Vec3{X: 6.5, Y: 0, Z: 0},
			Scale:      2.5,
			ActiveAxis: 1,
		},
	}
	cam := camera.DefaultIso()
	cam.FitBBox(primary.BBox)
	cam.Distance *= 0.62
	return sc, cam
}

func TestSSAA2xAndPickAt(t *testing.T) {
	origin := math3d.Vec3{X: 0, Y: 0, Z: 0}
	scale := 2.4
	sc := &scene.Scene{
		Primary: makeBoxMesh(0, 0, 0, 3.0, 3.0, 3.0, 1),
		Gizmo: &scene.GizmoState{
			Visible:    true,
			Origin:     origin,
			Scale:      scale,
			ActiveAxis: 0,
		},
	}

	cam := camera.DefaultIso()
	cam.Target = origin
	cam.YawRad = 0.75
	cam.PitchRad = 0.45
	cam.Distance = 10.0

	const w, h = 400, 300
	opts := Options{
		Width:     w,
		Height:    h,
		Camera:    cam,
		Shading:   ShadingMatte,
		ShowTriad: true,
		DarkTheme: true,
		SSAA2x:    true,
	}

	fb1 := NewFramebuffer(w, h)
	Render(fb1, sc, opts)
	if fb1.ssaaBuf == nil || fb1.ssaaBuf.Width != w*2 || fb1.ssaaBuf.Height != h*2 {
		t.Fatalf("expected reusable 2x SSAA buffer (%dx%d), got %v", w*2, h*2, fb1.ssaaBuf)
	}
	ssaaPtr := fb1.ssaaBuf

	// Second render reuses ssaaBuf without reallocating and produces bit-exact output
	hash1 := sha256.Sum256(fb1.Image.Pix)
	Render(fb1, sc, opts)
	if fb1.ssaaBuf != ssaaPtr {
		t.Fatalf("expected ssaaBuf pointer to be reused across frames")
	}
	if sha256.Sum256(fb1.Image.Pix) != hash1 {
		t.Fatalf("SSAA2x render is not bit-exact deterministic")
	}

	// Verify 1x PickAt works accurately for both primary mesh and gizmo axes (+ tolerance)
	vp := cam.ViewProj(float64(w) / float64(h))
	project := func(p math3d.Vec3) (int, int) {
		cx, cy, _, cw := vp.TransformPoint(float32(p.X), float32(p.Y), float32(p.Z))
		return int((cx/cw + 1.0) * float32(w) * 0.5), int((1.0 - cy/cw) * float32(h) * 0.5)
	}
	checks := []struct {
		name     string
		pt       math3d.Vec3
		wantComp uint32
	}{
		{"+X", math3d.Vec3{X: scale * 0.72, Y: 0, Z: 0}, pick.CompGizmoX},
		{"+Y", math3d.Vec3{X: 0, Y: scale * 0.72, Z: 0}, pick.CompGizmoY},
		{"+Z", math3d.Vec3{X: 0, Y: 0, Z: scale * 0.72}, pick.CompGizmoZ},
	}
	for _, tc := range checks {
		px, py := project(tc.pt)
		comp, _ := fb1.PickAt(px, py)
		if comp != tc.wantComp {
			t.Fatalf("SSAA2x axis %s at (%d,%d): PickAt=%d, want %d", tc.name, px, py, comp, tc.wantComp)
		}
		compOff, _ := fb1.PickAt(px+4, py+4)
		if compOff != tc.wantComp {
			t.Fatalf("SSAA2x axis %s tolerance (+4,+4) at (%d,%d): PickAt=%d, want %d", tc.name, px+4, py+4, compOff, tc.wantComp)
		}
	}

	// Also confirm primary mesh pixels are pickable at 1x
	var primaryHits int
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if c, _ := fb1.PickAt(x, y); c == 1 {
				primaryHits++
			}
		}
	}
	if primaryHits < 500 {
		t.Fatalf("expected >=500 primary mesh pick hits in SSAA2x, got %d", primaryHits)
	}
}

func TestFXAASmoothsDiagonalEdges(t *testing.T) {
	sc, cam := makeBenchScene()
	const w, h = 480, 320

	fbRaw := NewFramebuffer(w, h)
	fbFXAA := NewFramebuffer(w, h)
	opts := Options{
		Width:     w,
		Height:    h,
		Camera:    cam,
		Shading:   ShadingMatte,
		ShowTriad: true,
		DarkTheme: true,
	}
	Render(fbRaw, sc, opts)

	optsFXAA := opts
	optsFXAA.FXAA = true
	Render(fbFXAA, sc, optsFXAA)
	hash1 := sha256.Sum256(fbFXAA.Image.Pix)
	Render(fbFXAA, sc, optsFXAA)
	if sha256.Sum256(fbFXAA.Image.Pix) != hash1 {
		t.Fatalf("FXAA render is not bit-exact deterministic")
	}

	// FXAA must modify silhouette edge pixels while leaving the vast majority of flat background intact.
	var diffPixels int
	for i := 0; i < len(fbRaw.Image.Pix); i += 4 {
		if fbRaw.Image.Pix[i] != fbFXAA.Image.Pix[i] ||
			fbRaw.Image.Pix[i+1] != fbFXAA.Image.Pix[i+1] ||
			fbRaw.Image.Pix[i+2] != fbFXAA.Image.Pix[i+2] {
			diffPixels++
		}
	}
	total := w * h
	if diffPixels < 200 {
		t.Fatalf("expected FXAA to smooth >=200 edge pixels, only modified %d", diffPixels)
	}
	if diffPixels > total/2 {
		t.Fatalf("FXAA over-blurred too many pixels: %d / %d", diffPixels, total)
	}
}

func TestDrawLineAA(t *testing.T) {
	const w, h = 120, 80
	fb := NewFramebuffer(w, h)
	clearBackground(fb, true)

	// Place a depth occluder in the right half of the framebuffer
	for y := 0; y < h; y++ {
		for x := w / 2; x < w; x++ {
			fb.Depth[y*w+x] = 0.2
		}
	}

	bg := fb.Image.RGBAAt(10, 10)
	lineCol := color.RGBA{R: 250, G: 250, B: 250, A: 255}
	// Shallow diagonal line at z=0.5 (visible on left half where depth=1.0, occluded on right where depth=0.2)
	drawLineAA(fb, 10.2, 20.3, 0.5, 110.7, 45.8, 0.5, lineCol, 1.0, true)

	var partialPixels, rightModified int
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := fb.Image.RGBAAt(x, y)
			if x >= w/2 {
				// Depth-tested right half must remain untouched
				bgRight := fb.Image.RGBAAt(w-1, y)
				if c != bgRight {
					rightModified++
				}
				continue
			}
			// Intermediate gray between background and pure white proves sub-pixel Wu coverage
			if int(c.R) > int(bg.R)+8 && int(c.R) < int(lineCol.R)-8 {
				partialPixels++
			}
		}
	}
	if partialPixels < 20 {
		t.Fatalf("expected >=20 sub-pixel anti-aliased coverage pixels from drawLineAA, got %d", partialPixels)
	}
	if rightModified != 0 {
		t.Fatalf("expected depth test to clip occluded half of drawLineAA, got %d leaked pixels", rightModified)
	}

	// Ensure off-screen coordinates clip cleanly without panics
	drawLineAA(fb, -5000, -3000, 0.1, 8000, 6000, 0.1, lineCol, 0.8, false)
}

func TestParallelBandRasterizationDeterminism(t *testing.T) {
	sc, cam := makeBenchScene()
	const w, h = 640, 400
	modes := []struct {
		name string
		fxaa bool
		ssaa bool
	}{
		{"1x_raw", false, false},
		{"1x_fxaa", true, false},
		{"2x_ssaa", false, true},
	}
	for _, m := range modes {
		opts := Options{
			Width:     w,
			Height:    h,
			Camera:    cam,
			Shading:   ShadingMatte,
			ShowTriad: true,
			DarkTheme: true,
			FXAA:      m.fxaa,
			SSAA2x:    m.ssaa,
		}
		fb1 := NewFramebuffer(w, h)
		fb2 := NewFramebuffer(w, h)
		Render(fb1, sc, opts)
		Render(fb2, sc, opts)
		if sha256.Sum256(fb1.Image.Pix) != sha256.Sum256(fb2.Image.Pix) {
			t.Fatalf("mode %s is not bit-exact deterministic across parallel band runs", m.name)
		}
	}
}

func BenchmarkFullResFXAA800x600(b *testing.B) {
	sc, cam := makeBenchScene()
	const w, h = 800, 600
	fb := NewFramebuffer(w, h)
	opts := Options{
		Width:     w,
		Height:    h,
		Camera:    cam,
		Shading:   ShadingMatte,
		ShowTriad: true,
		DarkTheme: true,
		FXAA:      true,
	}
	Render(fb, sc, opts)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		Render(fb, sc, opts)
	}
}

func BenchmarkSSAA2x800x600(b *testing.B) {
	sc, cam := makeBenchScene()
	const w, h = 800, 600
	fb := NewFramebuffer(w, h)
	opts := Options{
		Width:     w,
		Height:    h,
		Camera:    cam,
		Shading:   ShadingMatte,
		ShowTriad: true,
		DarkTheme: true,
		SSAA2x:    true,
	}
	Render(fb, sc, opts)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		Render(fb, sc, opts)
	}
}

func BenchmarkFullResFXAA1280x720(b *testing.B) {
	sc, cam := makeBenchScene()
	const w, h = 1280, 720
	fb := NewFramebuffer(w, h)
	opts := Options{
		Width:     w,
		Height:    h,
		Camera:    cam,
		Shading:   ShadingMatte,
		ShowTriad: true,
		DarkTheme: true,
		FXAA:      true,
	}
	Render(fb, sc, opts)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		Render(fb, sc, opts)
	}
}

func BenchmarkSSAA2x1280x720(b *testing.B) {
	sc, cam := makeBenchScene()
	const w, h = 1280, 720
	fb := NewFramebuffer(w, h)
	opts := Options{
		Width:     w,
		Height:    h,
		Camera:    cam,
		Shading:   ShadingMatte,
		ShowTriad: true,
		DarkTheme: true,
		SSAA2x:    true,
	}
	Render(fb, sc, opts)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		Render(fb, sc, opts)
	}
}

func TestEmptySceneGridAndScaleGizmo(t *testing.T) {
	t.Parallel()
	const w, h = 320, 200
	cam := camera.DefaultIso()
	opts := Options{
		Width:     w,
		Height:    h,
		Camera:    cam,
		Shading:   ShadingMatte,
		DarkTheme: true,
	}

	fbEmpty := NewFramebuffer(w, h)
	Render(fbEmpty, &scene.Scene{
		StationLoops: [][]math3d.Vec3{
			{{X: 0, Y: 1, Z: 0}, {X: 0, Y: 0, Z: 1}, {X: 0, Y: -1, Z: 0}},
		},
	}, opts)

	fbNil := NewFramebuffer(w, h)
	Render(fbNil, nil, opts)

	// Empty scene with floor grid + station loop must differ from a pure nil-scene background.
	var diff int
	for i := 0; i < len(fbEmpty.Image.Pix); i += 4 {
		if fbEmpty.Image.Pix[i] != fbNil.Image.Pix[i] ||
			fbEmpty.Image.Pix[i+1] != fbNil.Image.Pix[i+1] ||
			fbEmpty.Image.Pix[i+2] != fbNil.Image.Pix[i+2] {
			diff++
		}
	}
	if diff < 100 {
		t.Fatalf("expected empty scene to draw ground grid lines, got only %d differing pixels", diff)
	}

	// Scale gizmo must render cleanly and stamp gizmo pick IDs.
	fbScale := NewFramebuffer(w, h)
	Render(fbScale, &scene.Scene{
		Gizmo: &scene.GizmoState{Visible: true, Mode: scene.GizmoScale},
	}, opts)
	var gizmoHits int
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if c, _ := fbScale.PickAt(x, y); c == pick.CompGizmoX || c == pick.CompGizmoY || c == pick.CompGizmoZ {
				gizmoHits++
			}
		}
	}
	if gizmoHits < 50 {
		t.Fatalf("expected >= 50 scale gizmo pick pixels, got %d", gizmoHits)
	}
}
