package scene

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// signedMeshVolume computes the 6x signed volume sum (sum of p0 . (p1 x p2) / 6).
// For any closed outward-CCW-wound surface mesh, signedMeshVolume > 0.
func signedMeshVolume(mb *MeshBuffer) float64 {
	var sum float64
	for tri := 0; tri < mb.TriangleCount(); tri++ {
		i0 := mb.Indices[tri*3]
		i1 := mb.Indices[tri*3+1]
		i2 := mb.Indices[tri*3+2]
		p0 := math3d.Vec3{
			X: float64(mb.Positions[i0*3]),
			Y: float64(mb.Positions[i0*3+1]),
			Z: float64(mb.Positions[i0*3+2]),
		}
		p1 := math3d.Vec3{
			X: float64(mb.Positions[i1*3]),
			Y: float64(mb.Positions[i1*3+1]),
			Z: float64(mb.Positions[i1*3+2]),
		}
		p2 := math3d.Vec3{
			X: float64(mb.Positions[i2*3]),
			Y: float64(mb.Positions[i2*3+1]),
			Z: float64(mb.Positions[i2*3+2]),
		}
		sum += p0.Dot(p1.Cross(p2))
	}
	return sum / 6.0
}

func assertValidOutwardMesh(t *testing.T, label string, mb *MeshBuffer) {
	t.Helper()
	if mb == nil {
		t.Fatalf("%s: nil MeshBuffer", label)
	}
	if mb.TriangleCount() == 0 {
		t.Fatalf("%s: empty MeshBuffer (0 triangles)", label)
	}
	for i, v := range mb.Positions {
		if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
			t.Fatalf("%s: non-finite position at index %d: %v", label, i, v)
		}
	}
	for i, v := range mb.Normals {
		if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
			t.Fatalf("%s: non-finite normal at index %d: %v", label, i, v)
		}
	}
	nVerts := uint32(len(mb.Positions) / 3)
	for _, idx := range mb.Indices {
		if idx >= nVerts {
			t.Fatalf("%s: index %d out of range [0, %d)", label, idx, nVerts)
		}
	}
	for tri := 0; tri < mb.TriangleCount(); tri++ {
		i0 := mb.Indices[tri*3]
		nx := float64(mb.Normals[i0*3])
		ny := float64(mb.Normals[i0*3+1])
		nz := float64(mb.Normals[i0*3+2])
		nLen := math.Sqrt(nx*nx + ny*ny + nz*nz)
		if nLen < 0.9 || nLen > 1.1 {
			t.Fatalf("%s: triangle %d normal length = %.4f, want ~1.0", label, tri, nLen)
		}
	}
	if vol := signedMeshVolume(mb); vol <= 0 {
		t.Fatalf("%s: signed volume = %.6f <= 0 (inward/degenerate winding)", label, vol)
	}
}

func TestBuildEngineMeshAllNozzleStylesAndCatalogEngines(t *testing.T) {
	t.Parallel()

	engines := hardware.ByCategory(hardware.CategoryEngine)
	if len(engines) < 22 {
		t.Fatalf("expected >= 22 catalog engines, got %d", len(engines))
	}

	center := math3d.Vec3{X: 10.0, Y: 0.0, Z: 0.0}
	for _, spec := range engines {
		t.Run(spec.ID, func(t *testing.T) {
			t.Parallel()
			item := hardware.HardwareItem{
				ID:          "eng_" + spec.ID,
				CatalogID:   spec.ID,
				Name:        spec.Name,
				Category:    spec.Category,
				Mount:       spec.Mount,
				PositionCAD: center,
				LengthM:     spec.LengthM,
				WidthM:      spec.WidthM,
				HeightM:     spec.HeightM,
			}

			parts := BuildEngineParts(item, spec, 1001)
			if len(parts) < 3 {
				t.Fatalf("%s (%s): expected >= 3 multi-part sub-assemblies, got %d", spec.ID, spec.NozzleStyle, len(parts))
			}
			for i, p := range parts {
				assertValidOutwardMesh(t, spec.ID+"/"+p.Role, p.Mesh)
				if p.Color.A == 0 {
					t.Errorf("%s part %d (%s) has zero alpha color", spec.ID, i, p.Role)
				}
				wantExt := spec.Mount == hardware.MountExternal
				if p.External != wantExt {
					t.Errorf("%s part %d External = %v, want %v", spec.ID, i, p.External, wantExt)
				}
			}

			combined := BuildEngineMesh(item, spec, 1001)
			assertValidOutwardMesh(t, spec.ID+"/combined", combined)

			// Verify bounding tolerances relative to item dimensions (and PropDiamM / VTOL elbows).
			hx := 0.5 * spec.LengthM
			hy := 0.5 * spec.WidthM
			hz := 0.5 * spec.HeightM

			xTol := 0.12 * spec.LengthM
			yBound := hy * 1.15
			zBound := hz * 1.15
			switch spec.NozzleStyle {
			case hardware.NozzleVTOL4Nozzle:
				yBound = hy * 1.65
				zBound = hz * 1.55
			case hardware.NozzleTurboprop, hardware.NozzlePistonProp:
				propR := 0.5 * spec.PropDiamM
				if propR > yBound {
					yBound = propR * 1.10
				}
				if propR > zBound {
					zBound = propR * 1.10
				}
				xTol = 0.25 * math.Max(spec.LengthM, spec.PropDiamM*0.25)
			}

			if combined.BBox.Min.X < center.X-hx-xTol || combined.BBox.Max.X > center.X+hx+xTol {
				t.Errorf("%s (%s) X bounds [%.3f, %.3f] exceed tolerance around [%.3f, %.3f]",
					spec.ID, spec.NozzleStyle, combined.BBox.Min.X, combined.BBox.Max.X, center.X-hx, center.X+hx)
			}
			if combined.BBox.Min.Y < center.Y-yBound || combined.BBox.Max.Y > center.Y+yBound {
				t.Errorf("%s (%s) Y bounds [%.3f, %.3f] exceed ±%.3f",
					spec.ID, spec.NozzleStyle, combined.BBox.Min.Y, combined.BBox.Max.Y, yBound)
			}
			if combined.BBox.Min.Z < center.Z-zBound || combined.BBox.Max.Z > center.Z+zBound {
				t.Errorf("%s (%s) Z bounds [%.3f, %.3f] exceed ±%.3f",
					spec.ID, spec.NozzleStyle, combined.BBox.Min.Z, combined.BBox.Max.Z, zBound)
			}
		})
	}
}

func TestBuildEngineMeshSymmetricTwinAndFallback(t *testing.T) {
	t.Parallel()

	f119, ok := hardware.Lookup("f119_pw_100")
	if !ok {
		t.Fatal("missing f119_pw_100")
	}
	twin := hardware.HardwareItem{
		ID:          "twin_f119",
		CatalogID:   "f119_pw_100",
		Category:    hardware.CategoryEngine,
		Mount:       hardware.MountInternal,
		Symmetric:   true,
		PositionCAD: math3d.Vec3{X: 13.0, Y: 0.72, Z: 0.0},
		LengthM:     f119.LengthM,
		WidthM:      f119.WidthM,
		HeightM:     f119.HeightM,
	}

	// Passing an empty CatalogEntry must fall back to CatalogID lookup cleanly.
	parts := BuildEngineParts(twin, hardware.CatalogEntry{}, 2001)
	if len(parts) != 12 {
		t.Fatalf("symmetric twin F119 stealth 2D engine should produce 12 sub-parts (6x2), got %d", len(parts))
	}
	combined := BuildEngineMesh(twin, hardware.CatalogEntry{}, 2001)
	assertValidOutwardMesh(t, "twin_f119", combined)
	if combined.BBox.Min.Y > -0.8 || combined.BBox.Max.Y < 0.8 {
		t.Errorf("symmetric twin Y bounds = [%.3f, %.3f], expected mirrored around ±0.72", combined.BBox.Min.Y, combined.BBox.Max.Y)
	}

	// Degenerate zero/NaN dimensions must fall back safely without NaN/Inf.
	degen := hardware.HardwareItem{
		ID:          "degen",
		Category:    hardware.CategoryEngine,
		PositionCAD: math3d.Vec3{X: 5, Y: 0, Z: 0},
		LengthM:     math.NaN(),
		WidthM:      -1.0,
		HeightM:     0.0,
	}
	mbDegen := BuildEngineMesh(degen, hardware.CatalogEntry{}, 2002)
	assertValidOutwardMesh(t, "degen", mbDegen)
}
