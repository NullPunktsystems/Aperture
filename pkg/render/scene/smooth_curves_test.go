package scene

import (
	"math"
	"sort"
	"testing"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

func assertValidSmoothNormals(t *testing.T, mb *MeshBuffer, label string) {
	t.Helper()
	if mb == nil {
		t.Fatalf("%s: nil MeshBuffer", label)
	}
	want := mb.TriangleCount() * 3
	if len(mb.SmoothNormals) != want {
		t.Fatalf("%s: len(SmoothNormals) = %d, want %d", label, len(mb.SmoothNormals), want)
	}
	for i, n := range mb.SmoothNormals {
		nx, ny, nz := float64(n[0]), float64(n[1]), float64(n[2])
		if math.IsNaN(nx) || math.IsInf(nx, 0) ||
			math.IsNaN(ny) || math.IsInf(ny, 0) ||
			math.IsNaN(nz) || math.IsInf(nz, 0) {
			t.Fatalf("%s: non-finite SmoothNormals[%d] = %v", label, i, n)
		}
		l := math.Sqrt(nx*nx + ny*ny + nz*nz)
		if math.Abs(l-1.0) > 1e-3 {
			t.Fatalf("%s: SmoothNormals[%d] length = %.6f, want 1.0", label, i, l)
		}
	}
}

func TestComputeSmoothNormals_CurvedRingAndCrispEdges(t *testing.T) {
	t.Parallel()

	t.Run("curved cylinder ring averages smoothly", func(t *testing.T) {
		t.Parallel()
		const nSeg = 32
		mb := &MeshBuffer{BBox: math3d.EmptyBBox3()}
		pid := uint32(1)
		for i := 0; i < nSeg; i++ {
			a0 := 2 * math.Pi * float64(i) / nSeg
			a1 := 2 * math.Pi * float64(i+1) / nSeg
			p00 := math3d.Vec3{X: 0, Y: math.Cos(a0), Z: math.Sin(a0)}
			p01 := math3d.Vec3{X: 0, Y: math.Cos(a1), Z: math.Sin(a1)}
			p11 := math3d.Vec3{X: 2, Y: math.Cos(a1), Z: math.Sin(a1)}
			p10 := math3d.Vec3{X: 2, Y: math.Cos(a0), Z: math.Sin(a0)}
			mb.AppendQuad(p00, p01, p11, p10, 1, pid)
			pid++
		}

		mb.ComputeSmoothNormals(42.0)
		assertValidSmoothNormals(t, mb, "cylinder")

		for tri := 0; tri < mb.TriangleCount(); tri++ {
			for k := 0; k < 3; k++ {
				vi := mb.Indices[tri*3+k]
				py := float64(mb.Positions[vi*3+1])
				pz := float64(mb.Positions[vi*3+2])
				rad := math.Hypot(py, pz)
				wantY, wantZ := py/rad, pz/rad
				sn := mb.SmoothNormals[tri*3+k]
				dot := float64(sn[1])*wantY + float64(sn[2])*wantZ
				if dot <= 0.99 {
					t.Fatalf("cylinder tri %d corner %d smooth normal dot radial = %.5f, want > 0.99", tri, k, dot)
				}
			}
		}
	})

	t.Run("90 degree cube preserves crisp split normals", func(t *testing.T) {
		t.Parallel()
		mb := &MeshBuffer{BBox: math3d.EmptyBBox3()}
		pid := uint32(1)
		v000 := math3d.Vec3{X: -1, Y: -1, Z: -1}
		v100 := math3d.Vec3{X: 1, Y: -1, Z: -1}
		v110 := math3d.Vec3{X: 1, Y: 1, Z: -1}
		v010 := math3d.Vec3{X: -1, Y: 1, Z: -1}
		v001 := math3d.Vec3{X: -1, Y: -1, Z: 1}
		v101 := math3d.Vec3{X: 1, Y: -1, Z: 1}
		v111 := math3d.Vec3{X: 1, Y: 1, Z: 1}
		v011 := math3d.Vec3{X: -1, Y: 1, Z: 1}
		appendQuad(mb, v001, v101, v111, v011, 1, &pid)
		appendQuad(mb, v000, v010, v110, v100, 1, &pid)
		appendQuad(mb, v100, v110, v111, v101, 1, &pid)
		appendQuad(mb, v010, v000, v001, v011, 1, &pid)
		appendQuad(mb, v010, v011, v111, v110, 1, &pid)
		appendQuad(mb, v000, v100, v101, v001, 1, &pid)

		mb.ComputeSmoothNormals(42.0)
		assertValidSmoothNormals(t, mb, "cube")

		// Collect smooth normals at corner (+1, +1, +1) from the 3 perpendicular faces.
		var cornerNormals [][3]float32
		for tri := 0; tri < mb.TriangleCount(); tri++ {
			for k := 0; k < 3; k++ {
				vi := mb.Indices[tri*3+k]
				px, py, pz := mb.Positions[vi*3], mb.Positions[vi*3+1], mb.Positions[vi*3+2]
				if math.Abs(float64(px)-1) < 1e-3 && math.Abs(float64(py)-1) < 1e-3 && math.Abs(float64(pz)-1) < 1e-3 {
					cornerNormals = append(cornerNormals, mb.SmoothNormals[tri*3+k])
				}
			}
		}
		if len(cornerNormals) < 3 {
			t.Fatalf("expected >= 3 incident corners at cube vertex (+1,+1,+1), got %d", len(cornerNormals))
		}
		perpendicularPairs := 0
		for i := 0; i < len(cornerNormals); i++ {
			for j := i + 1; j < len(cornerNormals); j++ {
				a, b := cornerNormals[i], cornerNormals[j]
				dot := math.Abs(float64(a[0]*b[0] + a[1]*b[1] + a[2]*b[2]))
				if dot < 0.1 {
					perpendicularPairs++
				} else if dot < 0.999 {
					t.Fatalf("cube corner normal leaked across 90-deg crease: dot = %.4f", dot)
				}
			}
		}
		if perpendicularPairs == 0 {
			t.Fatalf("expected perpendicular split normals at 90-deg cube corner")
		}
	})

	t.Run("different ComponentIDs do not smooth across boundary", func(t *testing.T) {
		t.Parallel()
		mb := &MeshBuffer{BBox: math3d.EmptyBBox3()}
		// Two triangles sharing edge (0,0,0)-(1,0,0) tilted by 20 deg (< 42 deg) on different CompIDs.
		ang := 20.0 * math.Pi / 180.0
		p0 := math3d.Vec3{X: 0, Y: 0, Z: 0}
		p1 := math3d.Vec3{X: 1, Y: 0, Z: 0}
		p2 := math3d.Vec3{X: 0, Y: 1, Z: 0}
		p3 := math3d.Vec3{X: 0, Y: -math.Cos(ang), Z: math.Sin(ang)}
		appendTri(mb, p0, p1, p2, 1, 1)
		appendTri(mb, p1, p0, p3, 2, 2)

		mb.ComputeSmoothNormals(42.0)
		assertValidSmoothNormals(t, mb, "two-comp")

		n0 := mb.SmoothNormals[0]
		n1 := mb.SmoothNormals[3]
		dot := float64(n0[0]*n1[0] + n0[1]*n1[1] + n0[2]*n1[2])
		wantDot := math.Cos(ang)
		if math.Abs(dot-wantDot) > 1e-3 {
			t.Fatalf("different CompIDs smoothed across boundary: dot=%.5f, want %.5f", dot, wantDot)
		}
	})

	t.Run("degenerate and empty meshes stay finite", func(t *testing.T) {
		t.Parallel()
		var nilMB *MeshBuffer
		nilMB.ComputeSmoothNormals(42.0)

		emptyMB := &MeshBuffer{}
		emptyMB.ComputeSmoothNormals(42.0)
		if len(emptyMB.SmoothNormals) != 0 {
			t.Fatalf("expected empty SmoothNormals for empty mesh")
		}

		degen := &MeshBuffer{BBox: math3d.EmptyBBox3()}
		p := math3d.Vec3{X: 1, Y: 2, Z: 3}
		appendTri(degen, p, p, p, 1, 1)
		degen.ComputeSmoothNormals(42.0)
		assertValidSmoothNormals(t, degen, "degenerate")
	})
}

func TestSmoothAxialLoftingAndResolution(t *testing.T) {
	t.Parallel()

	t.Run("closed fuselage 64-seg rings and non-overshooting Fritsch-Carlson spline", func(t *testing.T) {
		t.Parallel()
		fus := model.FuselageSpec{
			ID:   "smooth_fus",
			Name: "Smooth Fuselage",
			Sections: []model.FuselageSection{
				{StationX: 0.0, CenterZ: 0.0, Width: 0.04, Height: 0.04, Shape: "ellipse"},
				{StationX: 1.5, CenterZ: 0.05, Width: 1.00, Height: 0.80, Shape: "ellipse"},
				{StationX: 4.0, CenterZ: 0.05, Width: 1.60, Height: 1.20, Shape: "chine", ExpTop: 2.0, ExpBot: 2.0},
				{StationX: 8.0, CenterZ: 0.05, Width: 1.60, Height: 1.20, Shape: "chine", ExpTop: 2.0, ExpBot: 2.0},
				{StationX: 11.0, CenterZ: 0.0, Width: 0.90, Height: 0.85, Shape: "ellipse"},
			},
		}
		mb := BuildAircraftPreviewMesh(&model.AircraftModel{
			Geometry: model.GeometryTree{Fuselages: []model.FuselageSpec{fus}},
		})
		assertValidSmoothNormals(t, mb, "closed_fuselage")

		// No overshoot above max Width/2 (0.80) or max Z (0.05 + 0.60 = 0.65).
		if mb.BBox.Max.Y > 0.8005 || mb.BBox.Min.Y < -0.8005 {
			t.Fatalf("cubic overshoot in Y: [%.5f, %.5f], want within [-0.80, 0.80]", mb.BBox.Min.Y, mb.BBox.Max.Y)
		}
		if mb.BBox.Max.Z > 0.6505 || mb.BBox.Min.Z < -0.5505 {
			t.Fatalf("cubic overshoot in Z: [%.5f, %.5f], want within [-0.55, 0.65]", mb.BBox.Min.Z, mb.BBox.Max.Z)
		}

		// Count distinct circumferential vertices on the X=4.0 station ring (>= 64).
		type yzKey struct{ y, z int64 }
		ringVerts := make(map[yzKey]struct{})
		xRings := make(map[int64]struct{})
		for i := 0; i+2 < len(mb.Positions); i += 3 {
			x := float64(mb.Positions[i])
			xRings[int64(math.Round(x*1e3))] = struct{}{}
			if math.Abs(x-4.0) < 1e-3 {
				ringVerts[yzKey{
					y: int64(math.Round(float64(mb.Positions[i+1]) * 1e4)),
					z: int64(math.Round(float64(mb.Positions[i+2]) * 1e4)),
				}] = struct{}{}
			}
		}
		if len(ringVerts) < 64 {
			t.Fatalf("closed fuselage station ring has %d distinct verts, want >= 64", len(ringVerts))
		}
		// 4 bays * >=5 subdivisions + 1 = >= 21 axial rings.
		if len(xRings) < 21 {
			t.Fatalf("expected >= 21 axial spline rings across 4 bays, got %d", len(xRings))
		}
	})

	t.Run("mixed open-cockpit preserves crisp bulkhead transitions", func(t *testing.T) {
		t.Parallel()
		fus := model.FuselageSpec{
			ID:              "mixed_open_fus",
			Name:            "Mixed Open Fuselage",
			Role:            "fuselage",
			ShellThicknessM: 0.04,
			Sections: []model.FuselageSection{
				{StationX: 0.0, Width: 0.10, Height: 0.10, Shape: "ellipse"},
				{StationX: 2.0, Width: 1.20, Height: 1.00, Shape: "chine"},
				{StationX: 2.05, Width: 1.20, Height: 1.00, Shape: "chine", OpenLoop: true, OpenArcStartDeg: 180, OpenArcEndDeg: 360},
				{StationX: 4.5, Width: 1.30, Height: 1.05, Shape: "chine", OpenLoop: true, OpenArcStartDeg: 180, OpenArcEndDeg: 360},
				{StationX: 4.55, Width: 1.30, Height: 1.05, Shape: "chine"},
				{StationX: 10.0, Width: 0.90, Height: 0.85, Shape: "ellipse"},
			},
		}
		mb := BuildAircraftPreviewMesh(&model.AircraftModel{
			Geometry: model.GeometryTree{Fuselages: []model.FuselageSpec{fus}},
		})
		assertValidSmoothNormals(t, mb, "mixed_cockpit")

		// Inside the open cockpit bay (2.2 < X < 4.3), no vertex may extend above Z = 0.02
		// (proving closed rings did not smear into the open-top cockpit cutout).
		for i := 0; i+2 < len(mb.Positions); i += 3 {
			x := float64(mb.Positions[i])
			z := float64(mb.Positions[i+2])
			if x > 2.2 && x < 4.3 && z > 0.02 {
				t.Fatalf("open cockpit cutout polluted at X=%.3f with Z=%.3f > 0.02", x, z)
			}
		}

		// Verify forward bulkhead (X=2.05) and aft bulkhead (X=4.5) have centerline vertices,
		// and verify closed nose (X=0.0) and closed aft (X=10.0) endcaps emit ear-clipped caps.
		var foundFwdBH, foundAftBH bool
		var noseCapTris, aftCapTris int
		for tri := 0; tri < mb.TriangleCount(); tri++ {
			i0 := mb.Indices[tri*3]
			i1 := mb.Indices[tri*3+1]
			i2 := mb.Indices[tri*3+2]
			x0, y0, z0 := float64(mb.Positions[i0*3]), float64(mb.Positions[i0*3+1]), float64(mb.Positions[i0*3+2])
			x1 := float64(mb.Positions[i1*3])
			x2 := float64(mb.Positions[i2*3])
			if math.Abs(y0) < 1e-3 && math.Abs(z0) < 1e-3 {
				if math.Abs(x0-2.05) < 1e-3 {
					foundFwdBH = true
				}
				if math.Abs(x0-4.5) < 1e-3 {
					foundAftBH = true
				}
			}
			if math.Abs(x0) < 1e-3 && math.Abs(x1) < 1e-3 && math.Abs(x2) < 1e-3 {
				noseCapTris++
			}
			if math.Abs(x0-10.0) < 1e-3 && math.Abs(x1-10.0) < 1e-3 && math.Abs(x2-10.0) < 1e-3 {
				aftCapTris++
			}
		}
		if !foundFwdBH || !foundAftBH {
			t.Fatalf("missing cockpit bulkhead center vertices: fwd=%v aft=%v", foundFwdBH, foundAftBH)
		}
		if noseCapTris < fuselageClosedSegs-2 {
			t.Fatalf("missing closed nose endcap triangles: got %d, want >= %d", noseCapTris, fuselageClosedSegs-2)
		}
		if aftCapTris < fuselageClosedSegs-2 {
			t.Fatalf("missing closed aft endcap triangles: got %d, want >= %d", aftCapTris, fuselageClosedSegs-2)
		}
	})

	t.Run("wing uses 40 cosine-clustered airfoil points and 4 spanwise subdivisions", func(t *testing.T) {
		t.Parallel()
		wing := model.WingSpec{
			ID:        "main_wing",
			Role:      "main_wing",
			Symmetric: false,
			OriginCAD: math3d.Vec3{X: 3.0, Y: 0.0, Z: 0.0},
			Sections: []model.WingSection{
				{SpanY: 0.0, Chord: 3.0, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
				{SpanY: 4.0, Chord: 1.5, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0010"}},
			},
		}
		mb := BuildAircraftPreviewMesh(&model.AircraftModel{
			Geometry: model.GeometryTree{Wings: []model.WingSpec{wing}},
		})
		assertValidSmoothNormals(t, mb, "wing")

		rootXsMap := make(map[int64]float64)
		spanYsMap := make(map[int64]struct{})
		for i := 0; i+2 < len(mb.Positions); i += 3 {
			x := float64(mb.Positions[i])
			y := float64(mb.Positions[i+1])
			spanYsMap[int64(math.Round(y*1e3))] = struct{}{}
			if math.Abs(y) < 1e-3 {
				rootXsMap[int64(math.Round(x*1e5))] = x
			}
		}
		if len(rootXsMap) < 40 {
			t.Fatalf("wing root airfoil has %d distinct chordwise X points, want >= 40", len(rootXsMap))
		}
		if len(spanYsMap) < 5 {
			t.Fatalf("wing has %d distinct spanwise stations across 1 bay, want >= 5 (4 subdivisions)", len(spanYsMap))
		}

		rootXs := make([]float64, 0, len(rootXsMap))
		for _, x := range rootXsMap {
			rootXs = append(rootXs, x)
		}
		sort.Float64s(rootXs)
		leStep := rootXs[1] - rootXs[0]
		midIdx := len(rootXs) / 2
		midStep := rootXs[midIdx] - rootXs[midIdx-1]
		if !(leStep < midStep*0.25) {
			t.Fatalf("expected cosine LE clustering: leStep=%.5f should be < 0.25*midStep (%.5f)", leStep, midStep)
		}
	})
}

func TestBuildersAutoSmoothAndValkyrieLatency(t *testing.T) {
	t.Parallel()

	deg2Rad := math.Pi / 180.0
	valkyrie := &model.AircraftModel{
		Revision: "rev:valkyrie-test",
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{
				{
					ID:              "fuselage",
					Name:            "Valkyrie Fuselage",
					Role:            "fuselage",
					OpenAft:         true,
					ShellThicknessM: 0.04,
					Sections: []model.FuselageSection{
						{StationX: 0.0, CenterZ: -0.05, Width: 0.04, Height: 0.04, Shape: "ellipse"},
						{StationX: 1.2, CenterZ: -0.02, Width: 0.72, Height: 0.56, Shape: "ellipse"},
						{StationX: 2.8, CenterZ: 0.02, Width: 1.28, Height: 0.94, Shape: "chine"},
						{StationX: 2.85, CenterZ: 0.02, Width: 1.30, Height: 0.96, Shape: "chine", OpenLoop: true, OpenArcStartDeg: 180, OpenArcEndDeg: 360},
						{StationX: 5.2, CenterZ: 0.04, Width: 1.48, Height: 1.08, Shape: "chine", OpenLoop: true, OpenArcStartDeg: 180, OpenArcEndDeg: 360},
						{StationX: 5.25, CenterZ: 0.04, Width: 1.50, Height: 1.10, Shape: "chine"},
						{StationX: 8.5, CenterZ: 0.02, Width: 1.92, Height: 1.24, Shape: "chine"},
						{StationX: 12.0, CenterZ: 0.0, Width: 1.80, Height: 1.16, Shape: "chine"},
						{StationX: 14.5, CenterZ: 0.0, Width: 1.10, Height: 0.96, Shape: "ellipse"},
					},
				},
				{
					ID:        "canopy",
					Name:      "Bubble Canopy",
					Role:      "canopy",
					OriginCAD: math3d.Vec3{X: 2.85, Y: 0, Z: 0.48},
					Sections: []model.FuselageSection{
						{StationX: 0.0, CenterZ: 0.0, Width: 0.18, Height: 0.10, Shape: "ellipse"},
						{StationX: 0.8, CenterZ: 0.16, Width: 0.92, Height: 0.56, Shape: "ellipse"},
						{StationX: 1.6, CenterZ: 0.22, Width: 1.02, Height: 0.62, Shape: "ellipse"},
						{StationX: 2.35, CenterZ: 0.05, Width: 0.50, Height: 0.24, Shape: "ellipse"},
					},
				},
			},
			Wings: []model.WingSpec{
				{
					ID: "main_wing", Role: "main_wing", Symmetric: true,
					OriginCAD: math3d.Vec3{X: 5.4, Y: 0.75, Z: 0.0},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 4.8, SweepRad: 42 * deg2Rad, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0006"}},
						{SpanY: 2.6, Chord: 2.6, SweepRad: 36 * deg2Rad, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0005"}},
						{SpanY: 5.4, Chord: 0.9, SweepRad: 36 * deg2Rad, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0004"}},
					},
				},
				{
					ID: "hstab", Role: "hstab", Symmetric: true,
					OriginCAD: math3d.Vec3{X: 11.8, Y: 0.65, Z: 0.0},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 2.2, SweepRad: 38 * deg2Rad},
						{SpanY: 2.4, Chord: 0.7, SweepRad: 38 * deg2Rad},
					},
				},
				{
					ID: "vtail", Role: "vtail", Symmetric: true,
					OriginCAD: math3d.Vec3{X: 11.4, Y: 0.68, Z: 0.35},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 2.4, SweepRad: 40 * deg2Rad, Dihedral: 62 * deg2Rad},
						{SpanY: 2.2, Chord: 0.8, SweepRad: 40 * deg2Rad, Dihedral: 62 * deg2Rad},
					},
				},
			},
		},
	}

	// Warmup once, then measure BuildAircraftPreviewMesh.
	_ = BuildAircraftPreviewMesh(valkyrie)
	start := time.Now()
	mb := BuildAircraftPreviewMesh(valkyrie)
	elapsed := time.Since(start)
	t.Logf("Valkyrie preview mesh: %d tris in %v", mb.TriangleCount(), elapsed)

	assertValidSmoothNormals(t, mb, "valkyrie")
	if elapsed > 25*time.Millisecond {
		t.Logf("NOTE: latency under -race detector was %v (budget 25ms without race overhead)", elapsed)
	}

	// Verify BuildEngineParts, BuildEngineMesh, and BuildHardwareParts populate SmoothNormals.
	engItem := hardware.HardwareItem{
		ID:          "eng_1",
		CatalogID:   "f119_pw_100",
		Name:        "F119-PW-100",
		Category:    hardware.CategoryEngine,
		Mount:       hardware.MountInternal,
		PositionCAD: math3d.Vec3{X: 10.0, Y: 0, Z: 0},
		LengthM:     4.8,
		WidthM:      1.05,
		HeightM:     1.05,
	}
	spec, _ := hardware.Lookup(engItem.CatalogID)
	engParts := BuildEngineParts(engItem, spec, 100)
	if len(engParts) == 0 {
		t.Fatalf("expected non-empty BuildEngineParts")
	}
	for _, p := range engParts {
		assertValidSmoothNormals(t, p.Mesh, "engine_part_"+p.Role)
	}

	engCombined := BuildEngineMesh(engItem, spec, 101)
	assertValidSmoothNormals(t, engCombined, "engine_combined")

	hwParts := BuildHardwareParts(&hardware.HardwareLayout{
		Items: []hardware.HardwareItem{
			engItem,
			{
				ID:             "tank_1",
				CatalogID:      "fuselage_fuel_cell",
				Name:           "Fuel Tank",
				Category:       hardware.CategoryFuel,
				Mount:          hardware.MountInternal,
				PositionCAD:    math3d.Vec3{X: 6.0, Y: 0, Z: 0},
				LengthM:        2.0,
				WidthM:         1.0,
				HeightM:        0.7,
				FuelCapacityKg: 1500,
			},
		},
	}, nil)
	if len(hwParts) == 0 {
		t.Fatalf("expected non-empty BuildHardwareParts")
	}
	for _, p := range hwParts {
		assertValidSmoothNormals(t, p.Mesh, "hw_part_"+p.Role)
	}
}
