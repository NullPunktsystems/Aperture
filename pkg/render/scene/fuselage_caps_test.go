package scene

import (
	"math"
	"sort"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/gpuvk"
)

func meshSignedVolume(mb *MeshBuffer) float64 {
	var vol6 float64
	for i := 0; i+2 < len(mb.Indices); i += 3 {
		i0 := mb.Indices[i] * 3
		i1 := mb.Indices[i+1] * 3
		i2 := mb.Indices[i+2] * 3
		v0 := math3d.Vec3{X: float64(mb.Positions[i0]), Y: float64(mb.Positions[i0+1]), Z: float64(mb.Positions[i0+2])}
		v1 := math3d.Vec3{X: float64(mb.Positions[i1]), Y: float64(mb.Positions[i1+1]), Z: float64(mb.Positions[i1+2])}
		v2 := math3d.Vec3{X: float64(mb.Positions[i2]), Y: float64(mb.Positions[i2+1]), Z: float64(mb.Positions[i2+2])}
		vol6 += v0.Dot(v1.Cross(v2))
	}
	return vol6 / 6.0
}

func TestSceneFuselageEndCapsGeometryAndNormals(t *testing.T) {
	base := &model.AircraftModel{
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{{
				ID:   "f1",
				Name: "Fuselage",
				Sections: []model.FuselageSection{
					{StationX: 0.0, CenterZ: 0.1, Width: 1.0, Height: 0.8, Shape: "ellipse"},
					{StationX: 4.0, CenterZ: 0.1, Width: 1.0, Height: 0.8, Shape: "ellipse"},
				},
			}},
		},
	}
	mbBase := BuildAircraftPreviewMesh(base)

	flat := &model.AircraftModel{
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{{
				ID:           "f1",
				Name:         "Fuselage",
				OpenNose:     true,
				FrontCapType: model.FuselageCapFlat,
				RearCapType:  model.FuselageCapFlat,
				Sections:     base.Geometry.Fuselages[0].Sections,
			}},
		},
	}
	mbFlat := BuildAircraftPreviewMesh(flat)
	if mbBase.TriangleCount() != mbFlat.TriangleCount() {
		t.Fatalf("explicit flat cap overriding OpenNose should match default closed fuselage tri count: got %d want %d",
			mbFlat.TriangleCount(), mbBase.TriangleCount())
	}

	capped := &model.AircraftModel{
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{{
				ID:           "f1",
				Name:         "Fuselage",
				FrontCapType: model.FuselageCapRound,
				FrontCapLenM: 0.7,
				RearCapType:  model.FuselageCapPoint,
				RearCapLenM:  1.1,
				Sections:     base.Geometry.Fuselages[0].Sections,
			}},
		},
	}
	mbCapped := BuildAircraftPreviewMesh(capped)
	if math.Abs(mbCapped.BBox.Min.X-(-0.7)) > 1e-4 || math.Abs(mbCapped.BBox.Max.X-5.1) > 1e-4 {
		t.Fatalf("capped scene BBox X = [%.4f, %.4f], want [-0.7000, 5.1000]", mbCapped.BBox.Min.X, mbCapped.BBox.Max.X)
	}
	volBase := meshSignedVolume(mbBase)
	volCapped := meshSignedVolume(mbCapped)
	if volCapped <= volBase {
		t.Fatalf("capped fuselage signed volume (%g) must exceed uncapped (%g) with outward CCW winding", volCapped, volBase)
	}

	// Verify ContourYZ + OffsetY + CenterZ + RotationDeg + Symmetric
	contour := [][2]float64{
		{0.0, 0.4},
		{0.5, 0.0},
		{0.0, -0.4},
		{-0.5, 0.0},
	}
	sym := &model.AircraftModel{
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{{
				ID:           "boom",
				Symmetric:    true,
				OriginCAD:    math3d.Vec3{X: 1.0, Y: 2.0, Z: 0.0},
				RotationDeg:  math3d.Vec3{X: 0, Y: 15, Z: 0},
				FrontCapType: model.FuselageCapOgive,
				FrontCapLenM: 0.8,
				RearCapType:  model.FuselageCapRound,
				RearCapLenM:  0.5,
				Sections: []model.FuselageSection{
					{StationX: 0.0, CenterZ: 0.2, OffsetY: 0.1, ContourYZ: contour},
					{StationX: 3.0, CenterZ: 0.2, OffsetY: 0.1, ContourYZ: contour},
				},
			}},
		},
	}
	mbSym := BuildAircraftPreviewMesh(sym)
	if mbSym.BBox.Min.Y >= -1.5 || mbSym.BBox.Max.Y <= 1.5 {
		t.Fatalf("expected symmetric boom caps on both +Y and -Y, got BBox Y=[%.3f, %.3f]", mbSym.BBox.Min.Y, mbSym.BBox.Max.Y)
	}
	if meshSignedVolume(mbSym) <= 0 {
		t.Fatalf("expected positive signed volume for symmetric capped boom, got %g", meshSignedVolume(mbSym))
	}
}

func countSceneFreeEdges(mb *MeshBuffer) int {
	type vKey struct{ x, y, z int64 }
	q := func(idx uint32) vKey {
		b := int(idx) * 3
		return vKey{
			x: int64(math.Round(float64(mb.Positions[b]) * 1e5)),
			y: int64(math.Round(float64(mb.Positions[b+1]) * 1e5)),
			z: int64(math.Round(float64(mb.Positions[b+2]) * 1e5)),
		}
	}
	type eKey struct{ a, b vKey }
	edges := make(map[eKey]int, len(mb.Indices))
	for i := 0; i+2 < len(mb.Indices); i += 3 {
		v := [3]vKey{q(mb.Indices[i]), q(mb.Indices[i+1]), q(mb.Indices[i+2])}
		for k := 0; k < 3; k++ {
			a, b := v[k], v[(k+1)%3]
			if a == b {
				continue
			}
			edges[eKey{a, b}]++
		}
	}
	free := 0
	for ek, cnt := range edges {
		if edges[eKey{ek.b, ek.a}] != cnt {
			free++
		}
	}
	return free
}

func TestSceneFuselageTinyEndStationWatertightPoleClosure(t *testing.T) {
	contour := [][2]float64{
		{0.0, 0.4},
		{0.5, 0.0},
		{0.0, -0.4},
		{-0.5, 0.0},
	}
	tinyContour := [][2]float64{
		{0.0, 0.0004},
		{0.0005, 0.0},
		{0.0, -0.0004},
		{-0.0005, 0.0},
	}

	cases := []struct {
		name string
		spec model.FuselageSpec
	}{
		{
			name: "parametric_1mm_ends",
			spec: model.FuselageSpec{
				ID:   "f_1mm",
				Name: "1mm Ends",
				Sections: []model.FuselageSection{
					{StationX: 0.0, Width: 0.001, Height: 0.001, Shape: "ellipse"},
					{StationX: 0.5, Width: 0.8, Height: 0.7, Shape: "ellipse"},
					{StationX: 3.0, Width: 1.0, Height: 0.9, Shape: "ellipse"},
					{StationX: 4.0, Width: 0.001, Height: 0.001, Shape: "ellipse"},
				},
			},
		},
		{
			name: "parametric_zero_point_ends",
			spec: model.FuselageSpec{
				ID:   "f_zero",
				Name: "Point Ends",
				Sections: []model.FuselageSection{
					{StationX: 0.0, Width: 0.0, Height: 0.0, Shape: "point"},
					{StationX: 1.0, Width: 1.0, Height: 0.8, Shape: "ellipse"},
					{StationX: 3.0, Width: 0.0, Height: 0.0, Shape: "point"},
				},
			},
		},
		{
			name: "contour_1mm_ends",
			spec: model.FuselageSpec{
				ID:   "f_contour_1mm",
				Name: "Contour 1mm Ends",
				Sections: []model.FuselageSection{
					{StationX: 0.0, CenterZ: -0.1, OffsetY: 0.05, Width: 0.001, Height: 0.001, ContourYZ: tinyContour},
					{StationX: 1.0, CenterZ: 0.0, OffsetY: 0.05, Width: 1.0, Height: 0.8, ContourYZ: contour},
					{StationX: 3.0, CenterZ: 0.0, OffsetY: 0.05, Width: 1.0, Height: 0.8, ContourYZ: contour},
					{StationX: 3.8, CenterZ: 0.05, OffsetY: 0.05, Width: 0.001, Height: 0.001, ContourYZ: tinyContour},
				},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := &model.AircraftModel{
				Geometry: model.GeometryTree{
					Fuselages: []model.FuselageSpec{tc.spec},
				},
			}
			mb := BuildAircraftPreviewMesh(m)
			if mb.TriangleCount() == 0 {
				t.Fatalf("%s: expected non-zero triangles", tc.name)
			}
			if free := countSceneFreeEdges(mb); free != 0 {
				t.Fatalf("%s: expected 0 free edges (watertight pole closure), got %d", tc.name, free)
			}
			if vol := meshSignedVolume(mb); vol <= 0 {
				t.Fatalf("%s: expected positive outward signed volume, got %g", tc.name, vol)
			}
		})
	}
}

func TestClosedRoundedNoseTailSingleVertexPoleAxialNormalAndZeroCreaseEdges(t *testing.T) {
	// Build a closed 6-section cosine rounded nose + tail fuselage using 5 mm (0.005 m)
	// end-station tips (exact pole collapse threshold) to verify:
	// 1. Exactly 1 shared apex vertex per pole (zero duplicate pole vertices).
	// 2. Zero flat tip-disk faces coplanar at the nose or tail tip X.
	// 3. Exact analytical axial normals (-1,0,0) at nose and (+1,0,0) at tail.
	// 4. Zero CAD hard/crease/boundary edges in EDGES mode across the pole ring and cap.
	const (
		nCap   = 6
		capLen = 0.75
		bodyW  = 1.2
		bodyH  = 1.0
	)
	secs := make([]model.FuselageSection, 0, nCap*2+2)
	for k := nCap; k >= 1; k-- {
		tFrac := math.Sin(float64(k) * math.Pi / (2.0 * float64(nCap)))
		if k == nCap {
			tFrac = 1.0
		}
		r := math.Sqrt(math.Max(0, 1.0-tFrac*tFrac))
		w, h := bodyW*r, bodyH*r
		if k == nCap {
			w, h = 0.005, 0.005
		}
		secs = append(secs, model.FuselageSection{
			StationX: -tFrac * capLen,
			Width:    w,
			Height:   h,
			Shape:    "ellipse",
		})
	}
	secs = append(secs,
		model.FuselageSection{StationX: 0.0, Width: bodyW, Height: bodyH, Shape: "ellipse"},
		model.FuselageSection{StationX: 3.0, Width: bodyW, Height: bodyH, Shape: "ellipse"},
	)
	for k := 1; k <= nCap; k++ {
		tFrac := math.Sin(float64(k) * math.Pi / (2.0 * float64(nCap)))
		if k == nCap {
			tFrac = 1.0
		}
		r := math.Sqrt(math.Max(0, 1.0-tFrac*tFrac))
		w, h := bodyW*r, bodyH*r
		if k == nCap {
			w, h = 0.005, 0.005
		}
		secs = append(secs, model.FuselageSection{
			StationX: 3.0 + tFrac*capLen,
			Width:    w,
			Height:   h,
			Shape:    "ellipse",
		})
	}

	m := &model.AircraftModel{
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{{
				ID:       "rounded_5mm_pole",
				Name:     "Rounded 5mm Pole",
				Sections: secs,
			}},
		},
	}
	mb := BuildAircraftPreviewMesh(m)
	if mb == nil || mb.TriangleCount() == 0 {
		t.Fatal("expected non-empty rounded pole fuselage mesh")
	}
	if free := countSceneFreeEdges(mb); free != 0 {
		t.Fatalf("expected 0 free edges (watertight), got %d", free)
	}
	if vol := meshSignedVolume(mb); vol <= 0 {
		t.Fatalf("expected positive signed volume, got %g", vol)
	}

	frontX := float32(-capLen)
	rearX := float32(3.0 + capLen)

	// 1. Exactly 1 unique shared apex vertex at each pole in mb.Positions.
	nVerts := len(mb.Positions) / 3
	frontPoleVerts, rearPoleVerts := 0, 0
	var frontPoleIdx, rearPoleIdx uint32
	for vi := 0; vi < nVerts; vi++ {
		x := mb.Positions[vi*3]
		if math.Abs(float64(x-frontX)) < 1e-4 {
			frontPoleVerts++
			frontPoleIdx = uint32(vi)
		}
		if math.Abs(float64(x-rearX)) < 1e-4 {
			rearPoleVerts++
			rearPoleIdx = uint32(vi)
		}
	}
	if frontPoleVerts != 1 || rearPoleVerts != 1 {
		t.Fatalf("expected exactly 1 shared apex vertex per pole (zero duplicates), got front=%d rear=%d",
			frontPoleVerts, rearPoleVerts)
	}

	// 2. Zero flat tip-disk faces and clean analytical axial normals (-1,0,0) / (+1,0,0) at apex corners.
	frontFanTris, rearFanTris := 0, 0
	for ti := 0; ti < mb.TriangleCount(); ti++ {
		i0, i1, i2 := mb.Indices[ti*3], mb.Indices[ti*3+1], mb.Indices[ti*3+2]
		x0, x1, x2 := mb.Positions[i0*3], mb.Positions[i1*3], mb.Positions[i2*3]
		if math.Abs(float64(x0-frontX)) < 1e-4 && math.Abs(float64(x1-frontX)) < 1e-4 && math.Abs(float64(x2-frontX)) < 1e-4 {
			t.Fatalf("found flat front tip-disk triangle %d at X=%.5f", ti, frontX)
		}
		if math.Abs(float64(x0-rearX)) < 1e-4 && math.Abs(float64(x1-rearX)) < 1e-4 && math.Abs(float64(x2-rearX)) < 1e-4 {
			t.Fatalf("found flat rear tip-disk triangle %d at X=%.5f", ti, rearX)
		}
		for c, vi := range [3]uint32{i0, i1, i2} {
			if vi == frontPoleIdx {
				frontFanTris++
				sn := mb.SmoothNormals[ti*3+c]
				if sn[0] > -0.999 || math.Abs(float64(sn[1])) > 1e-3 || math.Abs(float64(sn[2])) > 1e-3 {
					t.Fatalf("front pole tri %d SmoothNormal = %v, want (-1, 0, 0)", ti, sn)
				}
			}
			if vi == rearPoleIdx {
				rearFanTris++
				sn := mb.SmoothNormals[ti*3+c]
				if sn[0] < 0.999 || math.Abs(float64(sn[1])) > 1e-3 || math.Abs(float64(sn[2])) > 1e-3 {
					t.Fatalf("rear pole tri %d SmoothNormal = %v, want (+1, 0, 0)", ti, sn)
				}
			}
		}
	}
	if frontFanTris != fuselageClosedSegs || rearFanTris != fuselageClosedSegs {
		t.Fatalf("expected %d-triangle single-pole fans, got front=%d rear=%d",
			fuselageClosedSegs, frontFanTris, rearFanTris)
	}

	// 3. Zero EDGES crease/boundary edges anywhere on the smooth rounded nose/tail fuselage.
	edges := gpuvk.ExtractMeshCADHardEdges(mb, gpuvk.DefaultCADCreaseAngleDeg)
	if len(edges) != 0 {
		for i := 0; i < len(edges) && i < 6; i++ {
			t.Logf("unexpected CAD edge[%d]: A=%v B=%v boundary=%v crease=%v",
				i, edges[i].A, edges[i].B, edges[i].IsBoundary, edges[i].IsCrease)
		}
		t.Fatalf("expected 0 EDGES crease/boundary edges on smooth rounded fuselage, got %d", len(edges))
	}

	// 4. Verify sharp pointed cone uses single shared apex vertex with per-wedge cone slope normals.
	coneModel := &model.AircraftModel{
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{{
				ID:           "sharp_cone",
				FrontCapType: model.FuselageCapPoint,
				FrontCapLenM: 1.5,
				RearCapType:  model.FuselageCapPoint,
				RearCapLenM:  1.5,
				Sections: []model.FuselageSection{
					{StationX: 0.0, Width: 1.0, Height: 1.0, Shape: "ellipse"},
					{StationX: 2.0, Width: 1.0, Height: 1.0, Shape: "ellipse"},
				},
			}},
		},
	}
	mbCone := BuildAircraftPreviewMesh(coneModel)
	coneFrontVerts := 0
	var coneFrontIdx uint32
	for vi := 0; vi < len(mbCone.Positions)/3; vi++ {
		if math.Abs(float64(mbCone.Positions[vi*3]-(-1.5))) < 1e-4 {
			coneFrontVerts++
			coneFrontIdx = uint32(vi)
		}
	}
	if coneFrontVerts != 1 {
		t.Fatalf("sharp cone expected 1 shared front apex vertex, got %d", coneFrontVerts)
	}
	checkedWedges := 0
	for ti := 0; ti < mbCone.TriangleCount(); ti++ {
		for c := 0; c < 3; c++ {
			if mbCone.Indices[ti*3+c] == coneFrontIdx {
				sn := mbCone.SmoothNormals[ti*3+c]
				rad := math.Hypot(float64(sn[1]), float64(sn[2]))
				if rad < 0.70 || sn[0] >= 0 {
					t.Fatalf("sharp cone wedge %d apex normal = %v, expected outward cone slope normal", ti, sn)
				}
				checkedWedges++
			}
		}
	}
	if checkedWedges != fuselageClosedSegs {
		t.Fatalf("expected %d sharp cone apex wedges, got %d", fuselageClosedSegs, checkedWedges)
	}
}

type axialRingSlice struct {
	x    float64
	maxR float64
}

func extractAxialRingProfile(mb *MeshBuffer, centerY, centerZ float64) []axialRingSlice {
	type bucket struct {
		sumX float64
		cnt  int
		maxR float64
	}
	buckets := make(map[int64]*bucket)
	nVerts := len(mb.Positions) / 3
	for vi := 0; vi < nVerts; vi++ {
		x := float64(mb.Positions[vi*3])
		y := float64(mb.Positions[vi*3+1])
		z := float64(mb.Positions[vi*3+2])
		r := math.Hypot(y-centerY, z-centerZ)
		key := int64(math.Round(x * 2e4)) // 0.05 mm quantization
		b := buckets[key]
		if b == nil {
			b = &bucket{}
			buckets[key] = b
		}
		b.sumX += x
		b.cnt++
		if r > b.maxR {
			b.maxR = r
		}
	}
	out := make([]axialRingSlice, 0, len(buckets))
	for _, b := range buckets {
		out = append(out, axialRingSlice{x: b.sumX / float64(b.cnt), maxR: b.maxR})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].x < out[j].x })
	return out
}

func verifySceneZeroNippleEnd(t *testing.T, label string, rings []axialRingSlice) {
	t.Helper()
	if len(rings) < 3 {
		t.Fatalf("%s: expected >= 3 axial rings, got %d", label, len(rings))
	}
	if rings[0].maxR > 1e-4 {
		t.Fatalf("%s: pole ring maxR = %g, want 0", label, rings[0].maxR)
	}
	dxPole := math.Abs(rings[1].x - rings[0].x)
	drPole := rings[1].maxR - rings[0].maxR
	angleDeg := math.Atan2(drPole, dxPole) * 180.0 / math.Pi
	if angleDeg < 80.0 {
		t.Fatalf("%s: final ring-to-pole angle = %.2f deg (dx=%g, dr=%g), want >= 80 deg", label, angleDeg, dxPole, drPole)
	}
	prevSlope := math.Inf(1)
	for i := 1; i < len(rings); i++ {
		dx := math.Abs(rings[i].x - rings[i-1].x)
		dr := rings[i].maxR - rings[i-1].maxR
		if dx <= 1e-6 {
			t.Fatalf("%s: degenerate axial step at ring %d (dx=%g)", label, i, dx)
		}
		if dr < -1e-4 {
			t.Fatalf("%s: non-monotonic radius at ring %d: r=%g < prev=%g", label, i, rings[i].maxR, rings[i-1].maxR)
		}
		slope := dr / dx
		if slope > prevSlope+1e-2 {
			t.Fatalf("%s: convexity/inflection violation at ring %d: slope %.4f > prev %.4f (nipple)", label, i, slope, prevSlope)
		}
		prevSlope = slope
	}
}

func TestSceneZeroNippleRoundOgiveCapsAndSpherePod(t *testing.T) {
	baseSecs := []model.FuselageSection{
		{StationX: 0.0, Width: 1.0, Height: 1.0, Shape: "ellipse"},
		{StationX: 3.0, Width: 1.0, Height: 1.0, Shape: "ellipse"},
	}
	sphereSecs := make([]model.FuselageSection, 11)
	for i := 0; i < 11; i++ {
		phi := -math.Pi*0.5 + math.Pi*float64(i)/10.0
		dia := 1.2 * math.Cos(phi)
		shape := "ellipse"
		if i == 0 || i == 10 {
			dia = 0.005
			shape = "point"
		}
		sphereSecs[i] = model.FuselageSection{
			StationX: 0.6 * math.Sin(phi),
			Width:    dia,
			Height:   dia,
			Shape:    shape,
		}
	}

	cases := []struct {
		name      string
		spec      model.FuselageSpec
		frontX    float64
		rearX     float64
		frontEndX float64
		rearStart float64
	}{
		{
			name: "round_caps",
			spec: model.FuselageSpec{
				ID:           "round_caps",
				FrontCapType: model.FuselageCapRound,
				FrontCapLenM: 0.75,
				RearCapType:  model.FuselageCapRound,
				RearCapLenM:  0.75,
				Sections:     baseSecs,
			},
			frontX:    -0.75,
			rearX:     3.75,
			frontEndX: 0.0,
			rearStart: 3.0,
		},
		{
			name: "ogive_caps",
			spec: model.FuselageSpec{
				ID:           "ogive_caps",
				FrontCapType: model.FuselageCapOgive,
				FrontCapLenM: 1.1,
				RearCapType:  model.FuselageCapOgive,
				RearCapLenM:  1.1,
				Sections:     baseSecs,
			},
			frontX:    -1.1,
			rearX:     4.1,
			frontEndX: 0.0,
			rearStart: 3.0,
		},
		{
			name: "sphere_pod",
			spec: model.FuselageSpec{
				ID:       "sphere_pod",
				Sections: sphereSecs,
			},
			frontX:    -0.6,
			rearX:     0.6,
			frontEndX: 0.0,
			rearStart: 0.0,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := &model.AircraftModel{
				Geometry: model.GeometryTree{Fuselages: []model.FuselageSpec{tc.spec}},
			}
			mb := BuildAircraftPreviewMesh(m)
			if free := countSceneFreeEdges(mb); free != 0 {
				t.Fatalf("expected 0 free edges, got %d", free)
			}
			if vol := meshSignedVolume(mb); vol <= 0 {
				t.Fatalf("expected positive signed volume, got %g", vol)
			}

			allRings := extractAxialRingProfile(mb, 0, 0)
			var frontRings, rearRings []axialRingSlice
			for _, r := range allRings {
				if r.x <= tc.frontEndX+1e-4 {
					frontRings = append(frontRings, r)
				}
			}
			for i := len(allRings) - 1; i >= 0; i-- {
				if allRings[i].x >= tc.rearStart-1e-4 {
					rearRings = append(rearRings, allRings[i])
				}
			}
			verifySceneZeroNippleEnd(t, tc.name+"/front", frontRings)
			verifySceneZeroNippleEnd(t, tc.name+"/rear", rearRings)

			// Verify smooth axial pole normals (-1,0,0) and (+1,0,0) at the single shared apex vertices.
			frontVerts, rearVerts := 0, 0
			var frontIdx, rearIdx uint32
			for vi := 0; vi < len(mb.Positions)/3; vi++ {
				x := float64(mb.Positions[vi*3])
				r := math.Hypot(float64(mb.Positions[vi*3+1]), float64(mb.Positions[vi*3+2]))
				if math.Abs(x-tc.frontX) < 1e-4 && r < 1e-4 {
					frontVerts++
					frontIdx = uint32(vi)
				}
				if math.Abs(x-tc.rearX) < 1e-4 && r < 1e-4 {
					rearVerts++
					rearIdx = uint32(vi)
				}
			}
			if frontVerts != 1 || rearVerts != 1 {
				t.Fatalf("expected 1 shared apex vertex per pole, got front=%d rear=%d", frontVerts, rearVerts)
			}
			frontFans, rearFans := 0, 0
			for ti := 0; ti < mb.TriangleCount(); ti++ {
				for c := 0; c < 3; c++ {
					vi := mb.Indices[ti*3+c]
					if vi == frontIdx {
						frontFans++
						sn := mb.SmoothNormals[ti*3+c]
						if sn[0] > -0.999 || math.Abs(float64(sn[1])) > 1e-3 || math.Abs(float64(sn[2])) > 1e-3 {
							t.Fatalf("front pole SmoothNormal = %v, want (-1,0,0)", sn)
						}
					}
					if vi == rearIdx {
						rearFans++
						sn := mb.SmoothNormals[ti*3+c]
						if sn[0] < 0.999 || math.Abs(float64(sn[1])) > 1e-3 || math.Abs(float64(sn[2])) > 1e-3 {
							t.Fatalf("rear pole SmoothNormal = %v, want (+1,0,0)", sn)
						}
					}
				}
			}
			if frontFans != fuselageClosedSegs || rearFans != fuselageClosedSegs {
				t.Fatalf("expected %d pole fan tris per end, got front=%d rear=%d", fuselageClosedSegs, frontFans, rearFans)
			}

			edges := gpuvk.ExtractMeshCADHardEdges(mb, gpuvk.DefaultCADCreaseAngleDeg)
			if len(edges) != 0 {
				t.Fatalf("expected 0 EDGES crease/boundary edges on smooth %s, got %d", tc.name, len(edges))
			}
		})
	}
}

func TestSceneSharpConePointCapLinearTaper(t *testing.T) {
	m := &model.AircraftModel{
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{{
				ID:           "point_cone_linear",
				FrontCapType: model.FuselageCapPoint,
				FrontCapLenM: 1.2,
				RearCapType:  model.FuselageCapPoint,
				RearCapLenM:  0.8,
				Sections: []model.FuselageSection{
					{StationX: 0.0, Width: 1.0, Height: 1.0, Shape: "ellipse"},
					{StationX: 2.0, Width: 1.0, Height: 1.0, Shape: "ellipse"},
				},
			}},
		},
	}
	mb := BuildAircraftPreviewMesh(m)
	if free := countSceneFreeEdges(mb); free != 0 {
		t.Fatalf("expected 0 free edges on point cap, got %d", free)
	}
	const baseR = 0.5
	rings := extractAxialRingProfile(mb, 0, 0)
	checkedFront, checkedRear := 0, 0
	for _, r := range rings {
		if r.x < -1e-4 {
			want := baseR * (1.0 - (0.0-r.x)/1.2)
			if math.Abs(r.maxR-want) > 2e-4 {
				t.Fatalf("front point cap at X=%.4f: maxR=%.5f, want linear %.5f (zero bulge)", r.x, r.maxR, want)
			}
			checkedFront++
		} else if r.x > 2.0+1e-4 {
			want := baseR * (1.0 - (r.x-2.0)/0.8)
			if math.Abs(r.maxR-want) > 2e-4 {
				t.Fatalf("rear point cap at X=%.4f: maxR=%.5f, want linear %.5f (zero bulge)", r.x, r.maxR, want)
			}
			checkedRear++
		}
	}
	if checkedFront < 3 || checkedRear < 3 {
		t.Fatalf("expected >= 3 sampled rings per point cap, got front=%d rear=%d", checkedFront, checkedRear)
	}
}
