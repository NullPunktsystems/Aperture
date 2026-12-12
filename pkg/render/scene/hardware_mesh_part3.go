package scene

import (
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"math"
	"strings"
)

func appendAutoPlumbingParts(parts []MovingPartMesh, layout *hardware.HardwareLayout, compID *uint32) []MovingPartMesh {
	type engineInst struct {
		center math3d.Vec3
		length float64
		width  float64
		height float64
		elec   bool
	}
	type fuelInst struct {
		center math3d.Vec3
		length float64
		height float64
	}
	type inletInst struct {
		center   math3d.Vec3
		length   float64
		width    float64
		height   float64
		external bool
	}

	var engines []engineInst
	var fuels []fuelInst
	var inlets []inletInst

	for _, it := range layout.Items {
		catID := strings.ToLower(strings.TrimSpace(it.CatalogID))
		name := strings.ToLower(strings.TrimSpace(it.Name))
		switch it.Category {
		case hardware.CategoryEngine:
			isElec := strings.Contains(catID, "electric") || strings.Contains(name, "electric")
			for _, c := range it.InstanceCenters() {
				engines = append(engines, engineInst{
					center: c,
					length: math.Max(it.LengthM, 0.3),
					width:  math.Max(it.WidthM, 0.2),
					height: math.Max(it.HeightM, 0.2),
					elec:   isElec,
				})
			}
		case hardware.CategoryFuel:
			if it.FuelCapacityKg <= 0 || strings.Contains(catID, "manifold") || strings.Contains(catID, "pipe") {
				continue
			}
			for _, c := range it.InstanceCenters() {
				fuels = append(fuels, fuelInst{
					center: c,
					length: math.Max(it.LengthM, 0.2),
					height: math.Max(it.HeightM, 0.2),
				})
			}
		case hardware.CategoryInletNozzle:
			if strings.Contains(catID, "nozzle") || strings.Contains(catID, "exhaust") || strings.Contains(catID, "tailpipe") {
				continue
			}
			for _, c := range it.InstanceCenters() {
				inlets = append(inlets, inletInst{
					center:   c,
					length:   math.Max(it.LengthM, 0.2),
					width:    math.Max(it.WidthM, 0.2),
					height:   math.Max(it.HeightM, 0.2),
					external: it.Mount == hardware.MountExternal,
				})
			}
		}
	}

	// 1. Auto-generated 3D tubular Fuel Pipes (OD ~36mm -> radius 0.018m)
	if len(fuels) > 0 && len(engines) > 0 {
		pipeMB := &MeshBuffer{BBox: math3d.EmptyBBox3()}
		pid := uint32(1)
		const pipeRadius = 0.018
		for _, fl := range fuels {
			for _, eng := range engines {
				if eng.elec {
					continue
				}
				pStart := math3d.Vec3{X: fl.center.X + 0.35*fl.length, Y: fl.center.Y, Z: fl.center.Z - 0.22*fl.height}
				pEnd := math3d.Vec3{X: eng.center.X - 0.28*eng.length, Y: eng.center.Y, Z: eng.center.Z - 0.32*eng.height}
				midX := 0.5 * (pStart.X + pEnd.X)
				if pEnd.X < pStart.X {
					pStart.X = fl.center.X - 0.35*fl.length
					midX = 0.5 * (pStart.X + pEnd.X)
				}
				route := []math3d.Vec3{
					pStart,
					{X: midX, Y: pStart.Y, Z: pStart.Z},
					{X: midX, Y: pEnd.Y, Z: pEnd.Z},
					pEnd,
				}
				appendPipePolyline(pipeMB, route, pipeRadius, *compID, &pid)
			}
		}
		if pipeMB.TriangleCount() > 0 {
			pipeMB.ComputeBBox()
			parts = append(parts, MovingPartMesh{
				Mesh:     pipeMB,
				Role:     "hw_fuel_pipe",
				External: false,
			})
			*compID++
		}
	}

	// 2. Auto-generated visible Air Intake Tunnel ducts from each intake to nearest engine intake face
	if len(inlets) > 0 && len(engines) > 0 {
		for _, in := range inlets {
			bestIdx := -1
			bestDist := math.Inf(1)
			for ei, eng := range engines {
				d := in.center.Sub(eng.center).Norm()
				if d < bestDist {
					bestDist = d
					bestIdx = ei
				}
			}
			if bestIdx < 0 {
				continue
			}
			eng := engines[bestIdx]
			pStart := math3d.Vec3{X: in.center.X + 0.45*in.length, Y: in.center.Y, Z: in.center.Z}
			pEnd := math3d.Vec3{X: eng.center.X - 0.48*eng.length, Y: eng.center.Y, Z: eng.center.Z}
			if pEnd.X <= pStart.X+0.04 {
				continue
			}
			ductMB := &MeshBuffer{BBox: math3d.EmptyBBox3()}
			pid := uint32(1)
			rEnd := math.Min(eng.width, eng.height) * 0.44
			appendCurvedAirTunnel(ductMB, pStart, pEnd, 0.42*in.width, 0.42*in.height, rEnd, *compID, &pid)
			if ductMB.TriangleCount() > 0 {
				ductMB.ComputeBBox()
				parts = append(parts, MovingPartMesh{
					Mesh:     ductMB,
					Role:     "hw_inlet_duct",
					External: in.external,
				})
				*compID++
			}
		}
	}

	return parts
}

func isJetHardwareEngine(it hardware.HardwareItem, entry hardware.CatalogEntry) bool {
	if entry.NozzleStyle == hardware.NozzleTurboprop || entry.NozzleStyle == hardware.NozzlePistonProp {
		return false
	}
	s := strings.ToLower(it.CatalogID + " " + it.ID + " " + it.Name)
	for _, tok := range []string{"electric", "emrax", "brushless", "evtol", "piston", "turboprop", "rotax", "pt6"} {
		if strings.Contains(s, tok) {
			return false
		}
	}
	return true
}

// buildExhaustPlumePart constructs a 2-stage translucent Direct Exhaust Heatbeam Path
// cone (inner bright core + outer expanding 7.5 deg thermal plume path) extending
// straight aft (+X) 3.5 m from the engine nozzle exit.
func buildExhaustPlumePart(it hardware.HardwareItem, center math3d.Vec3, compID uint32, hazard bool) (MovingPartMesh, bool) {
	L := math.Max(it.LengthM, 0.25)
	W := math.Max(it.WidthM, 0.15)
	H := math.Max(it.HeightM, 0.15)
	diam := math.Max(0.15, math.Min(W, H))
	r0 := 0.42 * diam

	const (
		plumeLenM = 3.5
		nSeg      = 24
	)
	tanHalf := math.Tan(7.5 * math.Pi / 180.0)
	xExit := center.X + 0.5*L

	mb := &MeshBuffer{BBox: math3d.EmptyBBox3()}
	panelID := uint32(1)

	// Stage 1: Inner high-temperature core lance (tapers from 0.58*r0 to 0.14*r0 over 55% plume length).
	coreLen := 0.55 * plumeLenM
	coreRings := [][]math3d.Vec3{
		hwEllipseRing(xExit, center.Y, center.Z, 0.58*r0, 0.58*r0, nSeg),
		hwEllipseRing(xExit+0.35*coreLen, center.Y, center.Z, 0.44*r0, 0.44*r0, nSeg),
		hwEllipseRing(xExit+0.72*coreLen, center.Y, center.Z, 0.28*r0, 0.28*r0, nSeg),
		hwEllipseRing(xExit+coreLen, center.Y, center.Z, 0.14*r0, 0.14*r0, nSeg),
	}
	appendLoftedRings(mb, coreRings, compID, &panelID, false, false)

	// Stage 2: Outer expanding 7.5 deg direct heatbeam path cone running straight aft 3.5 m.
	outerRings := make([][]math3d.Vec3, 5)
	for i := range outerRings {
		dx := plumeLenM * float64(i) / float64(len(outerRings)-1)
		r := r0 + dx*tanHalf
		outerRings[i] = hwEllipseRing(xExit+dx, center.Y, center.Z, r, r, nSeg)
	}
	appendLoftedRings(mb, outerRings, compID, &panelID, false, false)

	if mb.TriangleCount() == 0 {
		return MovingPartMesh{}, false
	}
	mb.ComputeBBox()
	mb.ComputeSmoothNormals(defaultSmoothCreaseAngleDeg)
	return MovingPartMesh{
		Mesh:      mb,
		Role:      "hw_exhaust_plume",
		External:  false,
		Deflected: hazard,
	}, true
}
