package scene

import (
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/cadmesh"
)

// BuildEngineParts constructs multi-part 3D meshes for an engine HardwareItem,
// preferring embedded Blender assets when available and delegating procedural
// geometry to Gongjang-core/pkg/render/cadmesh.
func BuildEngineParts(
	item hardware.HardwareItem,
	spec hardware.CatalogEntry,
	compID uint32,
) []MovingPartMesh {
	if spec.NozzleStyle == "" && item.CatalogID != "" {
		if looked, ok := hardware.Lookup(item.CatalogID); ok {
			spec = looked
		}
	}
	style := spec.NozzleStyle
	if !hardware.ValidNozzleStyle(style) {
		style = hardware.NozzleTurkeyFeather
	}

	L := sanitizeDim(item.LengthM, spec.LengthM, 2.0)
	W := sanitizeDim(item.WidthM, spec.WidthM, 0.8)
	H := sanitizeDim(item.HeightM, spec.HeightM, 0.8)
	external := item.Mount == hardware.MountExternal

	embeddedAsset := ResolveEmbeddedAssetForHardware(
		item.CatalogID,
		string(hardware.CategoryEngine),
		string(style),
	)

	centers := item.InstanceCenters()
	rots := item.InstanceRotations()
	parts := make([]MovingPartMesh, 0, len(centers)*6)

	for i, c := range centers {
		rot := rots[i]
		if embeddedAsset != "" {
			if embParts, err := LoadEmbeddedAssetParts(
				embeddedAsset,
				math3d.Vec3{X: L, Y: W, Z: H},
				c,
				rot,
				compID,
				external,
			); err == nil && len(embParts) > 0 {
				parts = append(parts, embParts...)
				continue
			}
		}

		proc := cadmesh.BuildEngineParts(cadmesh.EngineSpec{
			ID:          item.ID,
			Style:       cadmesh.NozzleStyle(style),
			PositionCAD: c,
			RotationDeg: rot,
			LengthM:     L,
			WidthM:      W,
			HeightM:     H,
			Symmetric:   false,
			External:    external,
			PropBlades:  spec.PropBlades,
			PropDiamM:   spec.PropDiamM,
		}, compID)
		parts = append(parts, proc...)
	}
	return parts
}

// BuildEngineMesh constructs a single combined outward-CCW-wound MeshBuffer
// for an engine HardwareItem, merging all sub-assemblies from BuildEngineParts.
func BuildEngineMesh(
	item hardware.HardwareItem,
	spec hardware.CatalogEntry,
	compID uint32,
) *MeshBuffer {
	parts := BuildEngineParts(item, spec, compID)
	out := &MeshBuffer{BBox: math3d.EmptyBBox3()}
	for _, p := range parts {
		if p.Mesh == nil || len(p.Mesh.Indices) == 0 {
			continue
		}
		base := uint32(len(out.Positions) / 3)
		out.Positions = append(out.Positions, p.Mesh.Positions...)
		out.Normals = append(out.Normals, p.Mesh.Normals...)
		for _, idx := range p.Mesh.Indices {
			out.Indices = append(out.Indices, base+idx)
		}
		out.ComponentID = append(out.ComponentID, p.Mesh.ComponentID...)
		out.PanelID = append(out.PanelID, p.Mesh.PanelID...)
	}
	out.ComputeBBox()
	out.ComputeSmoothNormals(defaultSmoothCreaseAngleDeg)
	return out
}

func sanitizeDim(primary, fallback, def float64) float64 {
	if !math.IsNaN(primary) && !math.IsInf(primary, 0) && primary > 0.02 {
		return primary
	}
	if !math.IsNaN(fallback) && !math.IsInf(fallback, 0) && fallback > 0.02 {
		return fallback
	}
	return def
}
