package scene

import (
	"github.com/NullPunktsystems/Aperture/pkg/busbridge"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/cadmesh"
)

// BuildAvionicsHarnessParts constructs 3D renderable wire harness bundles and
// mounted PCB footprints from a Trace aperture-harness/v1 payload positioned
// relative to bayOriginCAD (in CAD meters: +X aft, +Y right, +Z up).
func BuildAvionicsHarnessParts(bayOriginCAD math3d.Vec3, payload *busbridge.AirframeHarnessPayload) []MovingPartMesh {
	if payload == nil || (len(payload.Bundles) == 0 && len(payload.Boards) == 0) {
		return nil
	}
	boards := make([]cadmesh.HarnessBoardSpec, len(payload.Boards))
	for i, b := range payload.Boards {
		boards[i] = cadmesh.HarnessBoardSpec{
			BoardID:    b.BoardID,
			PositionMM: math3d.Vec3{X: b.PositionMM.X, Y: b.PositionMM.Y, Z: b.PositionMM.Z},
		}
	}
	bundles := make([]cadmesh.HarnessBundleSpec, len(payload.Bundles))
	for i, bun := range payload.Bundles {
		wps := make([]math3d.Vec3, len(bun.Waypoints3D))
		for j, wp := range bun.Waypoints3D {
			wps[j] = math3d.Vec3{X: wp.X, Y: wp.Y, Z: wp.Z}
		}
		bundles[i] = cadmesh.HarnessBundleSpec{
			FromBoardID:     bun.FromBoardID,
			ToBoardID:       bun.ToBoardID,
			Waypoints3DMM:   wps,
			OuterDiameterMM: bun.OuterDiameterMM,
			SignalClass:     bun.SignalClass,
			Protocol:        bun.Protocol,
			Shielded:        bun.Shielded,
		}
	}
	coreParts := cadmesh.BuildHarnessParts(bayOriginCAD, boards, bundles)
	out := make([]MovingPartMesh, len(coreParts))
	for i, p := range coreParts {
		role := "avionics_harness"
		if p.Role == "electronics_pcb" || p.Role == "avionics_pcb" {
			role = "avionics_pcb"
		}
		out[i] = MovingPartMesh{
			Mesh:  p.Mesh,
			Role:  role,
			Color: p.Color,
		}
	}
	return out
}
