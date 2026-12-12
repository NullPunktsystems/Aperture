// Package rcs delegates Aperture's 3D PO + SBR + PTD electromagnetic RCS
// solver and BVH raytracer to Gongjang-core/pkg/em/rcs while keeping
// Aperture's aircraft-specific LO Stealth Audit in audit.go.
package rcs

import (
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	corercs "github.com/NullPunktsystems/Gongjang-core/pkg/em/rcs"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

type (
	Polarization = corercs.Polarization
	Config       = corercs.Config
	AspectResult = corercs.AspectResult
	SectorBudget = corercs.SectorBudget
	SweepResult  = corercs.SweepResult
	Solver       = corercs.Solver
	BVH          = corercs.BVH
	Tri          = corercs.Tri
	SharpEdge    = corercs.SharpEdge
	Hit          = corercs.Hit
)

const (
	PolHH = corercs.PolHH
	PolVV = corercs.PolVV
	PolHV = corercs.PolHV
)

var (
	DefaultConfig = corercs.DefaultConfig
	M2ToDBSM      = corercs.M2ToDBSM
	DBSMToM2      = corercs.DBSMToM2
	LookDirCAD    = corercs.LookDirCAD
)

func isFiniteVec3(v math3d.Vec3) bool {
	return isFinite(v.X) && isFinite(v.Y) && isFinite(v.Z)
}

func panelMeshToSurfaceMesh(pm *mesh.PanelMesh) *corercs.SurfaceMesh {
	if pm == nil || len(pm.Faces) == 0 || len(pm.Vertices) == 0 {
		return &corercs.SurfaceMesh{}
	}
	nVerts := uint32(len(pm.Vertices))
	nFaces := len(pm.Faces)
	clean := len(pm.FaceIsTri) >= nFaces &&
		len(pm.Normals) >= nFaces &&
		len(pm.ComponentID) >= nFaces &&
		len(pm.SurfaceID) >= nFaces
	if clean {
		for _, v := range pm.Vertices {
			if !isFiniteVec3(v) {
				clean = false
				break
			}
		}
	}
	if clean {
		for i, f := range pm.Faces {
			if f[0] >= nVerts || f[1] >= nVerts || f[2] >= nVerts {
				clean = false
				break
			}
			if !pm.FaceIsTri[i] && f[3] >= nVerts {
				clean = false
				break
			}
			if !isFiniteVec3(pm.Normals[i]) {
				clean = false
				break
			}
		}
	}
	if clean {
		return &corercs.SurfaceMesh{
			Vertices:    pm.Vertices,
			Faces:       pm.Faces,
			FaceIsTri:   pm.FaceIsTri[:nFaces],
			Normals:     pm.Normals[:nFaces],
			ComponentID: pm.ComponentID[:nFaces],
			SurfaceID:   pm.SurfaceID[:nFaces],
		}
	}

	out := &corercs.SurfaceMesh{
		Vertices:    pm.Vertices,
		Faces:       make([][4]uint32, 0, nFaces),
		FaceIsTri:   make([]bool, 0, nFaces),
		Normals:     make([]math3d.Vec3, 0, nFaces),
		ComponentID: make([]uint32, 0, nFaces),
		SurfaceID:   make([]uint32, 0, nFaces),
	}
	for i, f := range pm.Faces {
		isTri := i < len(pm.FaceIsTri) && pm.FaceIsTri[i]
		if f[0] >= nVerts || f[1] >= nVerts || f[2] >= nVerts {
			continue
		}
		if !isFiniteVec3(pm.Vertices[f[0]]) || !isFiniteVec3(pm.Vertices[f[1]]) || !isFiniteVec3(pm.Vertices[f[2]]) {
			continue
		}
		if !isTri {
			if f[3] >= nVerts || !isFiniteVec3(pm.Vertices[f[3]]) {
				continue
			}
		}
		var norm math3d.Vec3
		if i < len(pm.Normals) && isFiniteVec3(pm.Normals[i]) {
			norm = pm.Normals[i]
		}
		var compID, surfID uint32
		if i < len(pm.ComponentID) {
			compID = pm.ComponentID[i]
		}
		if i < len(pm.SurfaceID) {
			surfID = pm.SurfaceID[i]
		}
		out.Faces = append(out.Faces, f)
		out.FaceIsTri = append(out.FaceIsTri, isTri)
		out.Normals = append(out.Normals, norm)
		out.ComponentID = append(out.ComponentID, compID)
		out.SurfaceID = append(out.SurfaceID, surfID)
	}
	return out
}

// BuildBVH triangulates a PanelMesh, builds a median-split BVH, and extracts sharp
// edges for PTD diffraction via Gongjang-core/pkg/em/rcs.
func BuildBVH(pm *mesh.PanelMesh) *BVH {
	return corercs.BuildBVH(panelMeshToSurfaceMesh(pm))
}

// NewSolver creates a thread-safe RCS solver for pm with cfg.
func NewSolver(pm *mesh.PanelMesh, cfg Config) *Solver {
	if !isFinite(cfg.FreqHz) || cfg.FreqHz <= 0 {
		cfg.FreqHz = 10e9
	}
	if !isFinite(cfg.EdgeRAMFactor) {
		cfg.EdgeRAMFactor = 1.0
	} else if cfg.EdgeRAMFactor < 0 {
		cfg.EdgeRAMFactor = 0
	}
	if cfg.SBRGridN < 0 {
		cfg.SBRGridN = 0
	}
	return corercs.NewSolver(panelMeshToSurfaceMesh(pm), cfg)
}
