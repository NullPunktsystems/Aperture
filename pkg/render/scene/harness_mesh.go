package scene

import (
	"image/color"
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/busbridge"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

const (
	harnessCompIDBase uint32 = 4200
	minWireRadiusM           = 0.0045
	maxWireRadiusM           = 0.035
)

// BuildAvionicsHarnessParts constructs 3D renderable wire harness bundles and
// mounted PCB footprints from a Trace aperture-harness/v1 payload positioned
// relative to bayOriginCAD (in CAD meters: +X aft, +Y right, +Z up).
func BuildAvionicsHarnessParts(bayOriginCAD math3d.Vec3, payload *busbridge.AirframeHarnessPayload) []MovingPartMesh {
	if payload == nil || (len(payload.Bundles) == 0 && len(payload.Boards) == 0) {
		return nil
	}

	parts := make([]MovingPartMesh, 0, len(payload.Boards)+len(payload.Bundles))
	compID := harnessCompIDBase

	boardPos := make(map[string]math3d.Vec3, len(payload.Boards))
	for _, b := range payload.Boards {
		pos := math3d.Vec3{
			X: bayOriginCAD.X + b.PositionMM.X/1000.0,
			Y: bayOriginCAD.Y + b.PositionMM.Y/1000.0,
			Z: bayOriginCAD.Z + b.PositionMM.Z/1000.0,
		}
		boardPos[b.BoardID] = pos

		mb := &MeshBuffer{BBox: math3d.EmptyBBox3()}
		pid := uint32(1)
		// Render PCB slab (70x50x2 mm nominal footprint) + 4 M3 standoffs beneath.
		appendChamferedModule(mb, pos, 0.072, 0.052, 0.004, compID, &pid)
		standoffOffsets := [4][2]float64{{-0.028, -0.020}, {0.028, -0.020}, {-0.028, 0.020}, {0.028, 0.020}}
		for _, off := range standoffOffsets {
			stPts := []math3d.Vec3{
				{X: pos.X + off[0], Y: pos.Y + off[1], Z: pos.Z - 0.008},
				{X: pos.X + off[0], Y: pos.Y + off[1], Z: pos.Z - 0.002},
			}
			appendSweptTube(mb, stPts, 0.0022, 6, compID, &pid, true, true)
		}
		mb.ComputeBBox()
		mb.ComputeSmoothNormals(defaultSmoothCreaseAngleDeg)
		parts = append(parts, MovingPartMesh{
			Mesh:  mb,
			Role:  "avionics_pcb",
			Color: color.RGBA{R: 34, G: 118, B: 66, A: 255},
		})
		compID++
	}

	for _, bun := range payload.Bundles {
		pts := make([]math3d.Vec3, 0, len(bun.Waypoints3D)+2)
		for _, wp := range bun.Waypoints3D {
			pts = append(pts, math3d.Vec3{
				X: bayOriginCAD.X + wp.X/1000.0,
				Y: bayOriginCAD.Y + wp.Y/1000.0,
				Z: bayOriginCAD.Z + wp.Z/1000.0,
			})
		}
		if len(pts) < 2 {
			p0, ok0 := boardPos[bun.FromBoardID]
			p1, ok1 := boardPos[bun.ToBoardID]
			if ok0 && ok1 {
				mid := math3d.Vec3{
					X: 0.5 * (p0.X + p1.X),
					Y: 0.5 * (p0.Y + p1.Y),
					Z: math.Max(p0.Z, p1.Z) + 0.018,
				}
				pts = []math3d.Vec3{p0, mid, p1}
			}
		}
		if len(pts) < 2 {
			continue
		}

		radiusM := math.Max(bun.OuterDiameterMM/2000.0, minWireRadiusM)
		if radiusM > maxWireRadiusM {
			radiusM = maxWireRadiusM
		}

		mb := &MeshBuffer{BBox: math3d.EmptyBBox3()}
		pid := uint32(1)
		appendSweptTube(mb, pts, radiusM, 10, compID, &pid, true, true)
		mb.ComputeBBox()
		mb.ComputeSmoothNormals(defaultSmoothCreaseAngleDeg)

		parts = append(parts, MovingPartMesh{
			Mesh:  mb,
			Role:  "avionics_harness",
			Color: harnessBundleColor(bun),
		})
		compID++
	}

	return parts
}

func harnessBundleColor(bun busbridge.AirframeBundle3D) color.RGBA {
	sig := strings.ToLower(strings.TrimSpace(bun.SignalClass))
	proto := strings.ToLower(strings.TrimSpace(bun.Protocol))
	switch {
	case strings.Contains(sig, "power") || strings.Contains(proto, "28v") || strings.Contains(proto, "power"):
		return color.RGBA{R: 232, G: 93, B: 38, A: 255} // High-current 28V Signal Orange/Red
	case strings.Contains(sig, "rf") || bun.Shielded:
		return color.RGBA{R: 214, G: 168, B: 56, A: 255} // Shielded Nomex/PEEK Amber
	case strings.Contains(proto, "can") || strings.Contains(proto, "arinc") || strings.Contains(proto, "1553"):
		return color.RGBA{R: 48, G: 174, B: 196, A: 255} // Avionics Data Bus Cyan
	default:
		return color.RGBA{R: 130, G: 146, B: 164, A: 255} // ETFE Slate Jacket
	}
}
