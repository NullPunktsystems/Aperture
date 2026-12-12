// Package rcs delegates Aperture's 3D PO + SBR + PTD electromagnetic RCS
// solver and BVH raytracer to Gongjang-core/pkg/em/rcs while keeping
// Aperture's aircraft-specific LO Stealth Audit in audit.go.
package rcs

import (
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	corercs "github.com/NullPunktsystems/Gongjang-core/pkg/em/rcs"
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

func panelMeshToSurfaceMesh(pm *mesh.PanelMesh) *corercs.SurfaceMesh {
	if pm == nil {
		return nil
	}
	return &corercs.SurfaceMesh{
		Vertices:    pm.Vertices,
		Faces:       pm.Faces,
		FaceIsTri:   pm.FaceIsTri,
		Normals:     pm.Normals,
		ComponentID: pm.ComponentID,
		SurfaceID:   pm.SurfaceID,
	}
}

// BuildBVH triangulates a PanelMesh, builds a median-split BVH, and extracts sharp
// edges for PTD diffraction via Gongjang-core/pkg/em/rcs.
func BuildBVH(pm *mesh.PanelMesh) *BVH {
	return corercs.BuildBVH(panelMeshToSurfaceMesh(pm))
}

// NewSolver creates a thread-safe RCS solver for pm with cfg.
func NewSolver(pm *mesh.PanelMesh, cfg Config) *Solver {
	return corercs.NewSolver(panelMeshToSurfaceMesh(pm), cfg)
}
