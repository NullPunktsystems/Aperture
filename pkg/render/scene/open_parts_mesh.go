package scene

import (
	"image/color"
	"math"

	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/mechatronics"
)

// OpenPartColor returns an authentic industrial finish color for each open-data
// mechanical/fluid/thermal/electrical component category & material.
func OpenPartColor(spec mechatronics.OpenPartSpec) color.RGBA {
	switch spec.Category {
	case mechatronics.CatPump:
		if spec.MaterialID == "ti_6al_4v" {
			return color.RGBA{R: 136, G: 146, B: 158, A: 255} // Bead-blasted Ti-6Al-4V
		}
		return color.RGBA{R: 62, G: 102, B: 146, A: 255} // Hard-anodized aerospace blue-grey pump housing
	case mechatronics.CatPipe:
		if spec.MaterialID == "a2_70_ss" {
			return color.RGBA{R: 184, G: 188, B: 194, A: 255} // Stainless steel overbraid
		}
		if spec.MaterialID == "al_7075_t6" {
			return color.RGBA{R: 174, G: 184, B: 196, A: 255} // Anodized 6061/7075 billet
		}
		return color.RGBA{R: 168, G: 162, B: 148, A: 255} // Warm seamless Ti-6Al-4V hydraulic tube
	case mechatronics.CatValve:
		if spec.Archetype == mechatronics.ArchSolenoidValve {
			return color.RGBA{R: 176, G: 78, B: 62, A: 255} // Hard-anodized crimson/terracotta firewall valve
		}
		return color.RGBA{R: 148, G: 156, B: 166, A: 255} // Machined stainless / Ti valve body
	case mechatronics.CatThermal:
		if spec.Archetype == mechatronics.ArchAccumulator && spec.MaterialID == "cfrp_im7" {
			return color.RGBA{R: 48, G: 54, B: 62, A: 255} // Filament-wound carbon composite vessel
		}
		if spec.Archetype == mechatronics.ArchAccumulator {
			return color.RGBA{R: 196, G: 164, B: 88, A: 255} // Gold/ochre high-pressure accumulator
		}
		return color.RGBA{R: 190, G: 196, B: 204, A: 255} // Brazed aluminum plate-fin core
	case mechatronics.CatBearing:
		return color.RGBA{R: 196, G: 202, B: 210, A: 255} // Ground chrome bearing steel
	case mechatronics.CatConnector:
		if spec.Archetype == mechatronics.ArchMilConnector {
			return color.RGBA{R: 92, G: 102, B: 88, A: 255} // Olive-drab cadmium / nickel MIL-DTL-38999 shell
		}
		return color.RGBA{R: 68, G: 78, B: 92, A: 255} // Dark anodized avionics PDU chassis
	case mechatronics.CatSensor:
		if spec.Archetype == mechatronics.ArchAirDataProbe {
			return color.RGBA{R: 206, G: 210, B: 216, A: 255} // Polished stainless pitot tube
		}
		return color.RGBA{R: 52, G: 58, B: 68, A: 255} // Matte graphite sensor housing
	default:
		return color.RGBA{R: 156, G: 164, B: 174, A: 255}
	}
}

// OpenPartRole returns a clean rendering role string for an open-data part.
func OpenPartRole(spec mechatronics.OpenPartSpec) string {
	switch spec.Category {
	case mechatronics.CatPump:
		return "hw_open_pump"
	case mechatronics.CatPipe:
		return "hw_open_pipe"
	case mechatronics.CatValve:
		return "hw_open_valve"
	case mechatronics.CatThermal:
		return "hw_open_thermal"
	case mechatronics.CatBearing:
		return "hw_open_bearing"
	case mechatronics.CatConnector:
		return "hw_open_connector"
	case mechatronics.CatSensor:
		return "hw_open_sensor"
	default:
		return "hw_open_part"
	}
}

// BuildOpenPartMesh constructs a detailed, watertight, outward-CCW-wound 3D CAD
// mesh for any standardized OpenPartSpec centered at center (CAD meters).
func BuildOpenPartMesh(spec mechatronics.OpenPartSpec, center math3d.Vec3, L, W, H float64, compID uint32) *MeshBuffer {
	if L <= 0 {
		L = math.Max(spec.LengthM, 0.015)
	}
	if W <= 0 {
		W = math.Max(spec.WidthM, 0.015)
	}
	if H <= 0 {
		H = math.Max(spec.HeightM, 0.015)
	}
	mb := &MeshBuffer{BBox: math3d.EmptyBBox3()}
	panelID := uint32(1)

	// Scale millimeter diameter metadata proportionally if the caller resized (L, W, H).
	scaleD := 1.0
	if spec.HeightM > 1e-5 {
		scaleD = H / spec.HeightM
	} else if spec.LengthM > 1e-5 {
		scaleD = L / spec.LengthM
	}
	odM := spec.OuterDiaMM * 1e-3 * scaleD

	switch spec.Archetype {
	case mechatronics.ArchCentrifugalPump:
		appendCentrifugalPumpMesh(mb, center, L, W, H, compID, &panelID)
	case mechatronics.ArchPistonPump:
		appendAxialPistonPumpMesh(mb, center, L, W, H, compID, &panelID)
	case mechatronics.ArchPipeStraight:
		appendStraightANPipeMesh(mb, center, L, W, H, odM, compID, &panelID)
	case mechatronics.ArchPipeElbow90:
		appendSweptPipeBendMesh(mb, center, L, W, H, odM, math.Pi*0.5, compID, &panelID)
	case mechatronics.ArchPipeBend45:
		appendSweptPipeBendMesh(mb, center, L, W, H, odM, math.Pi*0.25, compID, &panelID)
	case mechatronics.ArchFlexHose:
		appendBraidedFlexHoseMesh(mb, center, L, W, H, odM, compID, &panelID)
	case mechatronics.ArchManifoldTee:
		appendManifoldTeeMesh(mb, center, L, W, H, odM, compID, &panelID)
	case mechatronics.ArchManifoldBlock:
		appendManifoldBlockMesh(mb, center, L, W, H, compID, &panelID)
	case mechatronics.ArchSolenoidValve:
		appendSolenoidValveMesh(mb, center, L, W, H, compID, &panelID)
	case mechatronics.ArchCheckValve:
		appendInlineCheckValveMesh(mb, center, L, W, H, compID, &panelID)
	case mechatronics.ArchBallValve:
		appendRotaryBallValveMesh(mb, center, L, W, H, compID, &panelID)
	case mechatronics.ArchHeatExchanger:
		appendPlateFinHeatExchangerMesh(mb, center, L, W, H, compID, &panelID)
	case mechatronics.ArchAccumulator:
		appendPressureAccumulatorMesh(mb, center, L, W, H, compID, &panelID)
	case mechatronics.ArchInlineFilter:
		appendSpinOnFilterMesh(mb, center, L, W, H, compID, &panelID)
	case mechatronics.ArchBallBearing:
		appendBallBearingMesh(mb, center, spec, L, W, H, compID, &panelID)
	case mechatronics.ArchShaftCoupling:
		appendShaftCouplingMesh(mb, center, L, W, H, compID, &panelID)
	case mechatronics.ArchMilConnector:
		appendMil38999ConnectorMesh(mb, center, L, W, H, compID, &panelID)
	case mechatronics.ArchPowerBusbar:
		appendPowerBusbarMesh(mb, center, L, W, H, compID, &panelID)
	case mechatronics.ArchAirDataProbe:
		appendPitotAoAProbeMesh(mb, center, L, W, H, compID, &panelID)
	case mechatronics.ArchSensorModule:
		appendSensorModuleMesh(mb, center, spec, L, W, H, compID, &panelID)
	default:
		appendChamferedModule(mb, center, L, W, H, compID, &panelID)
	}

	mb.ComputeBBox()
	mb.ComputeSmoothNormals(defaultSmoothCreaseAngleDeg)
	return mb
}

// appendHexNut adds an authentic 6-sided machined AN hex nut / boss along p0->p1.
func appendHexNut(mb *MeshBuffer, p0, p1 math3d.Vec3, radius float64, compID uint32, panelID *uint32) {
	appendOrientedCylinder(mb, p0, p1, radius, radius, 6, compID, panelID)
}

// appendUVSphere adds a closed outward-CCW UV sphere centered at c with radius r.
func appendUVSphere(mb *MeshBuffer, c math3d.Vec3, r float64, nLat, nLon int, compID uint32, panelID *uint32) {
	if r < 1e-6 || nLat < 3 || nLon < 4 {
		return
	}
	rings := make([][]math3d.Vec3, 0, nLat-1)
	for i := 1; i < nLat; i++ {
		phi := math.Pi * float64(i) / float64(nLat) // 0 (+Z) to pi (-Z)
		z := c.Z + r*math.Cos(phi)
		rr := r * math.Sin(phi)
		ring := make([]math3d.Vec3, nLon)
		for j := 0; j < nLon; j++ {
			// Sweep clockwise around +Z when viewed from +Z so rings ordered +Z -> -Z have outward normals.
			th := -2.0 * math.Pi * float64(j) / float64(nLon)
			ring[j] = math3d.Vec3{X: c.X + rr*math.Cos(th), Y: c.Y + rr*math.Sin(th), Z: z}
		}
		rings = append(rings, ring)
	}
	for i := 1; i < len(rings); i++ {
		prev, cur := rings[i-1], rings[i]
		for j := 0; j < nLon; j++ {
			jn := (j + 1) % nLon
			appendQuad(mb, prev[j], prev[jn], cur[jn], cur[j], compID, panelID)
		}
	}
	north := math3d.Vec3{X: c.X, Y: c.Y, Z: c.Z + r}
	south := math3d.Vec3{X: c.X, Y: c.Y, Z: c.Z - r}
	top := rings[0]
	bot := rings[len(rings)-1]
	pid := *panelID
	for j := 0; j < nLon; j++ {
		jn := (j + 1) % nLon
		appendTri(mb, north, top[jn], top[j], compID, pid)
		appendTri(mb, south, bot[j], bot[jn], compID, pid+1)
	}
	*panelID += 2
}

// appendSweptTube lofts a circular tube along a 3D centerline curve using parallel transport.
func appendSweptTube(mb *MeshBuffer, pts []math3d.Vec3, radius float64, nSeg int, compID uint32, panelID *uint32, capFront, capBack bool) {
	if len(pts) < 2 || radius < 1e-5 {
		return
	}
	rings := make([][]math3d.Vec3, len(pts))
	var prevT, u, v math3d.Vec3
	for i, p := range pts {
		var t math3d.Vec3
		switch {
		case i == 0:
			t = pts[1].Sub(pts[0]).Normalized()
		case i == len(pts)-1:
			t = pts[i].Sub(pts[i-1]).Normalized()
		default:
			t = pts[i+1].Sub(pts[i-1]).Normalized()
		}
		if t.Norm() < 1e-6 {
			t = math3d.Vec3{X: 1, Y: 0, Z: 0}
		}
		if i == 0 {
			ref := math3d.Vec3{X: 0, Y: 0, Z: 1}
			if math.Abs(t.Z) > 0.9 {
				ref = math3d.Vec3{X: 0, Y: 1, Z: 0}
			}
			u = ref.Cross(t).Normalized()
			v = t.Cross(u).Normalized()
		} else {
			// Parallel-transport frame to avoid twist artifacts around bends.
			axis := prevT.Cross(t)
			sinA := axis.Norm()
			cosA := prevT.Dot(t)
			if sinA > 1e-6 {
				k := axis.Scale(1.0 / sinA)
				ang := math.Atan2(sinA, cosA)
				u = rodriguesRotate(u, k, ang).Normalized()
			}
			u = u.Sub(t.Scale(u.Dot(t))).Normalized()
			v = t.Cross(u).Normalized()
		}
		prevT = t
		ring := make([]math3d.Vec3, nSeg)
		for k := 0; k < nSeg; k++ {
			th := 2.0 * math.Pi * float64(k) / float64(nSeg)
			dir := u.Scale(math.Cos(th)).Add(v.Scale(math.Sin(th)))
			ring[k] = p.Add(dir.Scale(radius))
		}
		rings[i] = ring
	}
	appendLoftedRings(mb, rings, compID, panelID, capFront, capBack)
}

func rodriguesRotate(vec, axis math3d.Vec3, ang float64) math3d.Vec3 {
	ca, sa := math.Cos(ang), math.Sin(ang)
	return vec.Scale(ca).Add(axis.Cross(vec).Scale(sa)).Add(axis.Scale(axis.Dot(vec) * (1.0 - ca)))
}

// appendAnnularRing lofts a hollow cylindrical ring (outerR, innerR, height along Z)
// centered at c with 100% outward-pointing normals on outer wall, inner bore, top, and bottom.
func appendAnnularRing(mb *MeshBuffer, c math3d.Vec3, innerR, outerR, height float64, nSeg int, compID uint32, panelID *uint32) {
	if outerR <= innerR+1e-5 || height <= 1e-5 || nSeg < 8 {
		return
	}
	zBot := c.Z - 0.5*height
	zTop := c.Z + 0.5*height
	// Profile around the cross-section in (r, z) ordered so sweeping +theta gives outward normals:
	// (outerR, zBot) -> (outerR, zTop) -> (innerR, zTop) -> (innerR, zBot)
	profR := []float64{outerR, outerR, innerR, innerR}
	profZ := []float64{zBot, zTop, zTop, zBot}
	for k := 0; k < nSeg; k++ {
		kn := (k + 1) % nSeg
		th0 := 2.0 * math.Pi * float64(k) / float64(nSeg)
		th1 := 2.0 * math.Pi * float64(kn) / float64(nSeg)
		c0, s0 := math.Cos(th0), math.Sin(th0)
		c1, s1 := math.Cos(th1), math.Sin(th1)
		for p := 0; p < 4; p++ {
			pn := (p + 1) % 4
			p00 := math3d.Vec3{X: c.X + profR[p]*c0, Y: c.Y + profR[p]*s0, Z: profZ[p]}
			p10 := math3d.Vec3{X: c.X + profR[p]*c1, Y: c.Y + profR[p]*s1, Z: profZ[p]}
			p11 := math3d.Vec3{X: c.X + profR[pn]*c1, Y: c.Y + profR[pn]*s1, Z: profZ[pn]}
			p01 := math3d.Vec3{X: c.X + profR[pn]*c0, Y: c.Y + profR[pn]*s0, Z: profZ[pn]}
			appendQuad(mb, p00, p10, p11, p01, compID, panelID)
		}
	}
}

// 1. Centrifugal / Volute Pump: finned motor barrel + spiral volute scroll + suction & vertical discharge AN ports + slotted mounting foot.
func appendCentrifugalPumpMesh(mb *MeshBuffer, c math3d.Vec3, L, W, H float64, compID uint32, panelID *uint32) {
	rMotor := 0.34 * math.Min(W, H)
	rVolute := 0.44 * math.Min(W, H)
	xBack := c.X + 0.48*L
	xMid := c.X - 0.08*L
	xVolFront := c.X - 0.34*L

	// Electric drive motor barrel (+X half) with chamfered rear endbell.
	rings := [][]math3d.Vec3{
		hwEllipseRing(xMid, c.Y, c.Z, rMotor, rMotor, 24),
		hwEllipseRing(xBack-0.06*L, c.Y, c.Z, rMotor, rMotor, 24),
		hwEllipseRing(xBack, c.Y, c.Z, rMotor*0.76, rMotor*0.76, 24),
	}
	appendLoftedRings(mb, rings, compID, panelID, true, true)

	// 8 axial cooling fins around motor housing.
	finLen := (xBack - 0.07*L) - (xMid + 0.04*L)
	finX := 0.5 * ((xBack - 0.07*L) + (xMid + 0.04*L))
	for i := 0; i < 8; i++ {
		th := 2.0 * math.Pi * float64(i) / 8.0
		er := math3d.Vec3{X: 0, Y: math.Cos(th), Z: math.Sin(th)}
		et := math3d.Vec3{X: 0, Y: -math.Sin(th), Z: math.Cos(th)}
		fc := math3d.Vec3{X: finX, Y: c.Y, Z: c.Z}.Add(er.Scale(rMotor + 0.08*rMotor))
		appendOrientedBox(mb, fc, math3d.Vec3{X: 1, Y: 0, Z: 0}, et, er, 0.48*finLen, 0.045*rMotor, 0.14*rMotor, compID, panelID, 0)
	}

	// Spiral volute scroll casing (-X half) with eccentric radial growth.
	const nVol = 24
	rFront := make([]math3d.Vec3, nVol)
	rRear := make([]math3d.Vec3, nVol)
	for k := 0; k < nVol; k++ {
		th := 2.0 * math.Pi * float64(k) / float64(nVol)
		// Volute scroll expands gently toward +Z discharge tongue.
		grow := 1.0 + 0.16*float64(k)/float64(nVol)
		rr := rVolute * grow
		rFront[k] = math3d.Vec3{X: xVolFront, Y: c.Y + rr*math.Cos(th), Z: c.Z + rr*math.Sin(th)}
		rRear[k] = math3d.Vec3{X: xMid, Y: c.Y + rr*math.Cos(th), Z: c.Z + rr*math.Sin(th)}
	}
	appendLoftedRings(mb, [][]math3d.Vec3{rFront, rRear}, compID, panelID, true, true)

	// 8 perimeter hex casing bolts around the volute flange.
	for i := 0; i < 8; i++ {
		th := 2.0 * math.Pi * float64(i) / 8.0
		bp := math3d.Vec3{X: xMid + 0.02*L, Y: c.Y + rVolute*0.92*math.Cos(th), Z: c.Z + rVolute*0.92*math.Sin(th)}
		appendHexNut(mb, bp.Add(math3d.Vec3{X: -0.04 * L}), bp.Add(math3d.Vec3{X: 0.02 * L}), 0.065*rVolute, compID, panelID)
	}

	// Axial suction port (-X) + AN hex flare collar.
	rPort := 0.24 * rVolute
	appendOrientedCylinder(mb, math3d.Vec3{X: xVolFront - 0.16*L, Y: c.Y, Z: c.Z}, math3d.Vec3{X: xVolFront + 0.02*L, Y: c.Y, Z: c.Z}, rPort, rPort*1.12, 16, compID, panelID)
	appendHexNut(mb, math3d.Vec3{X: xVolFront - 0.15*L, Y: c.Y, Z: c.Z}, math3d.Vec3{X: xVolFront - 0.08*L, Y: c.Y, Z: c.Z}, rPort*1.38, compID, panelID)

	// Tangential vertical discharge nozzle (+Z) + AN hex flare collar.
	disX := 0.5 * (xVolFront + xMid)
	disY := c.Y + 0.42*rVolute
	appendOrientedCylinder(mb, math3d.Vec3{X: disX, Y: disY, Z: c.Z + 0.55*rVolute}, math3d.Vec3{X: disX, Y: disY, Z: c.Z + 0.50*H}, rPort*1.08, rPort*0.92, 16, compID, panelID)
	appendHexNut(mb, math3d.Vec3{X: disX, Y: disY, Z: c.Z + 0.41*H}, math3d.Vec3{X: disX, Y: disY, Z: c.Z + 0.49*H}, rPort*1.32, compID, panelID)

	// Machined base mounting plate + 2 side support feet.
	footZ := c.Z - 0.46*H
	appendHWBox(mb, math3d.Vec3{X: c.X + 0.06*L, Y: c.Y, Z: footZ}, math3d.Vec3{X: 0.58 * L, Y: 0.84 * W, Z: 0.08 * H}, compID, panelID)
	appendHWBox(mb, math3d.Vec3{X: c.X + 0.06*L, Y: c.Y, Z: 0.5 * (footZ + c.Z - rMotor*0.5)}, math3d.Vec3{X: 0.42 * L, Y: 0.36 * W, Z: 0.24 * H}, compID, panelID)
}

// 2. Axial-Piston Hydraulic Pump: stepped Ti cylinder barrel, 4-bolt spline mounting flange, input spline shaft, twin top AN ports.
func appendAxialPistonPumpMesh(mb *MeshBuffer, c math3d.Vec3, L, W, H float64, compID uint32, panelID *uint32) {
	rBody := 0.38 * math.Min(W, H)
	xFlange := c.X - 0.34*L
	xRear := c.X + 0.46*L

	// Main stepped cylindrical swashplate barrel.
	rings := [][]math3d.Vec3{
		hwEllipseRing(xFlange, c.Y, c.Z, rBody*0.92, rBody*0.92, 24),
		hwEllipseRing(xFlange+0.12*L, c.Y, c.Z, rBody, rBody, 24),
		hwEllipseRing(xRear-0.10*L, c.Y, c.Z, rBody, rBody, 24),
		hwEllipseRing(xRear-0.04*L, c.Y, c.Z, rBody*0.86, rBody*0.86, 24),
		hwEllipseRing(xRear, c.Y, c.Z, rBody*0.72, rBody*0.72, 24),
	}
	appendLoftedRings(mb, rings, compID, panelID, true, true)

	// Square-cornered 4-bolt SAE gearbox mounting flange (-X).
	appendHWBox(mb, math3d.Vec3{X: xFlange + 0.03*L, Y: c.Y, Z: c.Z}, math3d.Vec3{X: 0.06 * L, Y: 0.96 * W, Z: 0.96 * H}, compID, panelID)
	for _, sy := range []float64{-0.36 * W, 0.36 * W} {
		for _, sz := range []float64{-0.36 * H, 0.36 * H} {
			appendHexNut(mb, math3d.Vec3{X: xFlange - 0.02*L, Y: c.Y + sy, Z: c.Z + sz}, math3d.Vec3{X: xFlange + 0.08*L, Y: c.Y + sy, Z: c.Z + sz}, 0.08*rBody, compID, panelID)
		}
	}

	// Splined input drive shaft protruding forward (-X).
	appendOrientedCylinder(mb, math3d.Vec3{X: c.X - 0.50*L, Y: c.Y, Z: c.Z}, math3d.Vec3{X: xFlange, Y: c.Y, Z: c.Z}, 0.22*rBody, 0.24*rBody, 12, compID, panelID)

	// Twin AN-10 high-pressure & suction bosses on top/side of rear manifold cap.
	rPort := 0.20 * rBody
	for _, sy := range []float64{-0.42 * rBody, 0.42 * rBody} {
		px := xRear - 0.16*L
		appendOrientedCylinder(mb, math3d.Vec3{X: px, Y: c.Y + sy, Z: c.Z + 0.72*rBody}, math3d.Vec3{X: px, Y: c.Y + sy, Z: c.Z + 0.49*H}, rPort, rPort, 16, compID, panelID)
		appendHexNut(mb, math3d.Vec3{X: px, Y: c.Y + sy, Z: c.Z + 0.38*H}, math3d.Vec3{X: px, Y: c.Y + sy, Z: c.Z + 0.48*H}, rPort*1.36, compID, panelID)
	}
}

// 3. Straight AN Rigid Hydraulic/Fuel Pipe with dual chamfered hex flare B-nuts.
func appendStraightANPipeMesh(mb *MeshBuffer, c math3d.Vec3, L, W, H, odM float64, compID uint32, panelID *uint32) {
	rTube := 0.5 * odM
	if rTube < 0.004 {
		rTube = 0.28 * math.Min(W, H)
	}
	rNut := rTube * 1.48
	nutLen := math.Min(0.14*L, rNut*1.9)
	x0, x1 := c.X-0.5*L, c.X+0.5*L

	// Seamless cylindrical tube body.
	appendOrientedCylinder(mb, math3d.Vec3{X: x0, Y: c.Y, Z: c.Z}, math3d.Vec3{X: x1, Y: c.Y, Z: c.Z}, rTube, rTube, 20, compID, panelID)
	// Hex B-nut flare collars at both ends.
	appendHexNut(mb, math3d.Vec3{X: x0 + 0.02*L, Y: c.Y, Z: c.Z}, math3d.Vec3{X: x0 + 0.02*L + nutLen, Y: c.Y, Z: c.Z}, rNut, compID, panelID)
	appendHexNut(mb, math3d.Vec3{X: x1 - 0.02*L - nutLen, Y: c.Y, Z: c.Z}, math3d.Vec3{X: x1 - 0.02*L, Y: c.Y, Z: c.Z}, rNut, compID, panelID)
}

// 4 & 5. Swept 90-degree or 45-degree Mandrel-Bent Aerospace Pipe Elbow + Dual Hex AN Flare Nuts.
func appendSweptPipeBendMesh(mb *MeshBuffer, c math3d.Vec3, L, W, H, odM, bendAngleRad float64, compID uint32, panelID *uint32) {
	rTube := 0.5 * odM
	if rTube < 0.0045 {
		rTube = 0.26 * H
	}
	bendR := math.Max(0.42*math.Min(L, W), rTube*2.2)
	const nArc = 16
	pts := make([]math3d.Vec3, 0, nArc+3)

	// Center the arc cleanly around c in the XY plane.
	arcCenter := math3d.Vec3{X: c.X - 0.25*bendR, Y: c.Y + 0.55*bendR, Z: c.Z}
	leadLen := math.Max(rTube*2.2, 0.22*bendR)

	// Straight lead-in along +X entering at theta = -pi/2.
	pEntry := math3d.Vec3{X: arcCenter.X, Y: arcCenter.Y - bendR, Z: c.Z}
	pts = append(pts, pEntry.Add(math3d.Vec3{X: -leadLen}))
	for i := 0; i <= nArc; i++ {
		th := -0.5*math.Pi + bendAngleRad*float64(i)/float64(nArc)
		pts = append(pts, math3d.Vec3{
			X: arcCenter.X + bendR*math.Cos(th),
			Y: arcCenter.Y + bendR*math.Sin(th),
			Z: c.Z,
		})
	}
	// Tangent straight lead-out.
	pLast := pts[len(pts)-1]
	tExit := math3d.Vec3{X: -math.Sin(-0.5*math.Pi + bendAngleRad), Y: math.Cos(-0.5*math.Pi + bendAngleRad), Z: 0}.Normalized()
	pts = append(pts, pLast.Add(tExit.Scale(leadLen)))

	// Re-center polyline around c so bbox is centered cleanly on c.
	var mid math3d.Vec3
	for _, p := range pts {
		mid = mid.Add(p)
	}
	shift := c.Sub(mid.Scale(1.0 / float64(len(pts))))
	for i := range pts {
		pts[i] = pts[i].Add(shift)
	}

	appendSweptTube(mb, pts, rTube, 18, compID, panelID, true, true)

	// Hex flare B-nuts at inlet and outlet.
	rNut := rTube * 1.48
	nutLen := rTube * 1.65
	tIn := pts[1].Sub(pts[0]).Normalized()
	tOut := pts[len(pts)-1].Sub(pts[len(pts)-2]).Normalized()
	appendHexNut(mb, pts[0].Add(tIn.Scale(0.15*nutLen)), pts[0].Add(tIn.Scale(1.15*nutLen)), rNut, compID, panelID)
	appendHexNut(mb, pts[len(pts)-1].Add(tOut.Scale(-1.15*nutLen)), pts[len(pts)-1].Add(tOut.Scale(-0.15*nutLen)), rNut, compID, panelID)
}

// 6. Braided PTFE Flex Hose: gentle S-curve swept hose with stainless crimp ferrules & hex swivel nuts.
func appendBraidedFlexHoseMesh(mb *MeshBuffer, c math3d.Vec3, L, W, H, odM float64, compID uint32, panelID *uint32) {
	rHose := 0.5 * odM
	if rHose < 0.005 {
		rHose = 0.30 * math.Min(W, H)
	}
	const nPts = 20
	pts := make([]math3d.Vec3, nPts)
	ampY := math.Min(0.06*L, 0.35*W)
	for i := 0; i < nPts; i++ {
		u := float64(i) / float64(nPts-1)
		x := c.X + (u-0.5)*L
		// Smooth S-flex curve in the middle, straight at crimped ends.
		env := math.Sin(math.Pi * u)
		y := c.Y + ampY*env*math.Sin(2.0*math.Pi*u)
		pts[i] = math3d.Vec3{X: x, Y: y, Z: c.Z}
	}
	appendSweptTube(mb, pts, rHose, 18, compID, panelID, true, true)

	// Crimped stainless ferrules + hex swivel nuts at both ends.
	ferruleL := math.Min(0.08*L, rHose*2.6)
	x0, x1 := c.X-0.5*L, c.X+0.5*L
	appendOrientedCylinder(mb, math3d.Vec3{X: x0 + ferruleL*0.6, Y: c.Y, Z: c.Z}, math3d.Vec3{X: x0 + ferruleL*1.7, Y: c.Y, Z: c.Z}, rHose*1.22, rHose*1.22, 16, compID, panelID)
	appendOrientedCylinder(mb, math3d.Vec3{X: x1 - ferruleL*1.7, Y: c.Y, Z: c.Z}, math3d.Vec3{X: x1 - ferruleL*0.6, Y: c.Y, Z: c.Z}, rHose*1.22, rHose*1.22, 16, compID, panelID)
	appendHexNut(mb, math3d.Vec3{X: x0, Y: c.Y, Z: c.Z}, math3d.Vec3{X: x0 + ferruleL*0.65, Y: c.Y, Z: c.Z}, rHose*1.45, compID, panelID)
	appendHexNut(mb, math3d.Vec3{X: x1 - ferruleL*0.65, Y: c.Y, Z: c.Z}, math3d.Vec3{X: x1, Y: c.Y, Z: c.Z}, rHose*1.45, compID, panelID)
}

// 7. 3-Way Forged Hydraulic/Fuel Tee Fitting (AN-8): main run + perpendicular branch + forged hub + 3 hex flare nuts.
func appendManifoldTeeMesh(mb *MeshBuffer, c math3d.Vec3, L, W, H, odM float64, compID uint32, panelID *uint32) {
	rTube := 0.5 * odM
	if rTube < 0.005 {
		rTube = 0.24 * H
	}
	rNut := rTube * 1.48
	nutL := rTube * 1.6

	// Main X-axis run.
	appendOrientedCylinder(mb, math3d.Vec3{X: c.X - 0.5*L, Y: c.Y, Z: c.Z}, math3d.Vec3{X: c.X + 0.5*L, Y: c.Y, Z: c.Z}, rTube, rTube, 18, compID, panelID)
	// Perpendicular +Y branch.
	appendOrientedCylinder(mb, math3d.Vec3{X: c.X, Y: c.Y, Z: c.Z}, math3d.Vec3{X: c.X, Y: c.Y + 0.5*W, Z: c.Z}, rTube, rTube, 18, compID, panelID)
	// Forged central octagonal boss.
	appendHWBox(mb, c, math3d.Vec3{X: rTube * 2.5, Y: rTube * 2.5, Z: rTube * 2.4}, compID, panelID)

	// 3 AN hex flare nuts.
	appendHexNut(mb, math3d.Vec3{X: c.X - 0.5*L + 0.1*nutL, Y: c.Y, Z: c.Z}, math3d.Vec3{X: c.X - 0.5*L + 1.1*nutL, Y: c.Y, Z: c.Z}, rNut, compID, panelID)
	appendHexNut(mb, math3d.Vec3{X: c.X + 0.5*L - 1.1*nutL, Y: c.Y, Z: c.Z}, math3d.Vec3{X: c.X + 0.5*L - 0.1*nutL, Y: c.Y, Z: c.Z}, rNut, compID, panelID)
	appendHexNut(mb, math3d.Vec3{X: c.X, Y: c.Y + 0.5*W - 1.1*nutL, Z: c.Z}, math3d.Vec3{X: c.X, Y: c.Y + 0.5*W - 0.1*nutL, Z: c.Z}, rNut, compID, panelID)
}

// 8. 6-Port CNC Billet Hydraulic Distribution Manifold Block (ISO 4401).
func appendManifoldBlockMesh(mb *MeshBuffer, c math3d.Vec3, L, W, H float64, compID uint32, panelID *uint32) {
	// Main CNC billet body (slightly shorter along Z so top port bosses sit inside H).
	bodyH := 0.68 * H
	bodyZ := c.Z - 0.10*H
	appendHWBox(mb, math3d.Vec3{X: c.X, Y: c.Y, Z: bodyZ}, math3d.Vec3{X: 0.78 * L, Y: 0.88 * W, Z: bodyH}, compID, panelID)

	// Supply (-X) & Return (+X) AN-8 flanged hex ports.
	rMain := 0.18 * math.Min(W, H)
	appendOrientedCylinder(mb, math3d.Vec3{X: c.X - 0.50*L, Y: c.Y, Z: bodyZ}, math3d.Vec3{X: c.X - 0.36*L, Y: c.Y, Z: bodyZ}, rMain, rMain, 16, compID, panelID)
	appendHexNut(mb, math3d.Vec3{X: c.X - 0.48*L, Y: c.Y, Z: bodyZ}, math3d.Vec3{X: c.X - 0.39*L, Y: c.Y, Z: bodyZ}, rMain*1.42, compID, panelID)
	appendOrientedCylinder(mb, math3d.Vec3{X: c.X + 0.36*L, Y: c.Y, Z: bodyZ}, math3d.Vec3{X: c.X + 0.50*L, Y: c.Y, Z: bodyZ}, rMain, rMain, 16, compID, panelID)
	appendHexNut(mb, math3d.Vec3{X: c.X + 0.39*L, Y: c.Y, Z: bodyZ}, math3d.Vec3{X: c.X + 0.48*L, Y: c.Y, Z: bodyZ}, rMain*1.42, compID, panelID)

	// 4 top AN-6 branch actuator ports with hex bosses.
	rBranch := 0.13 * math.Min(W, H)
	topZ := bodyZ + 0.5*bodyH
	for i := 0; i < 4; i++ {
		px := c.X + (-0.27+0.18*float64(i))*L
		appendOrientedCylinder(mb, math3d.Vec3{X: px, Y: c.Y, Z: topZ}, math3d.Vec3{X: px, Y: c.Y, Z: c.Z + 0.48*H}, rBranch, rBranch, 14, compID, panelID)
		appendHexNut(mb, math3d.Vec3{X: px, Y: c.Y, Z: topZ + 0.03*H}, math3d.Vec3{X: px, Y: c.Y, Z: topZ + 0.16*H}, rBranch*1.42, compID, panelID)
	}
}

// 9. Solenoid Shutoff / Pressure Relief Valve: machined inline body, dual AN hex ports, vertical 28V coil turret + electrical boss.
func appendSolenoidValveMesh(mb *MeshBuffer, c math3d.Vec3, L, W, H float64, compID uint32, panelID *uint32) {
	bodyZ := c.Z - 0.24*H
	bodyH := 0.36 * H
	bodyW := 0.72 * W
	// Lower CNC valve manifold body.
	appendHWBox(mb, math3d.Vec3{X: c.X, Y: c.Y, Z: bodyZ}, math3d.Vec3{X: 0.54 * L, Y: bodyW, Z: bodyH}, compID, panelID)

	// Inlet (-X) and outlet (+X) hex AN ports.
	rPort := 0.22 * math.Min(bodyW, bodyH)
	appendOrientedCylinder(mb, math3d.Vec3{X: c.X - 0.50*L, Y: c.Y, Z: bodyZ}, math3d.Vec3{X: c.X + 0.50*L, Y: c.Y, Z: bodyZ}, rPort, rPort, 16, compID, panelID)
	appendHexNut(mb, math3d.Vec3{X: c.X - 0.48*L, Y: c.Y, Z: bodyZ}, math3d.Vec3{X: c.X - 0.33*L, Y: c.Y, Z: bodyZ}, rPort*1.45, compID, panelID)
	appendHexNut(mb, math3d.Vec3{X: c.X + 0.33*L, Y: c.Y, Z: bodyZ}, math3d.Vec3{X: c.X + 0.48*L, Y: c.Y, Z: bodyZ}, rPort*1.45, compID, panelID)

	// Hex bonnet nut + vertical cylindrical 28V solenoid coil turret.
	rCoil := 0.38 * W
	zBonnet := bodyZ + 0.5*bodyH
	appendHexNut(mb, math3d.Vec3{X: c.X, Y: c.Y, Z: zBonnet}, math3d.Vec3{X: c.X, Y: c.Y, Z: zBonnet + 0.09*H}, rCoil*0.92, compID, panelID)
	appendOrientedCylinder(mb, math3d.Vec3{X: c.X, Y: c.Y, Z: zBonnet + 0.09*H}, math3d.Vec3{X: c.X, Y: c.Y, Z: c.Z + 0.44*H}, rCoil, rCoil, 20, compID, panelID)
	// Top retaining hex nut.
	appendHexNut(mb, math3d.Vec3{X: c.X, Y: c.Y, Z: c.Z + 0.44*H}, math3d.Vec3{X: c.X, Y: c.Y, Z: c.Z + 0.50*H}, rCoil*0.42, compID, panelID)
	// Side electrical DIN/MIL connector boss (+Y).
	appendHWBox(mb, math3d.Vec3{X: c.X, Y: c.Y + rCoil*1.05, Z: c.Z + 0.22*H}, math3d.Vec3{X: 0.20 * L, Y: 0.28 * W, Z: 0.22 * H}, compID, panelID)
}

// 10. Inline Poppet Check Valve: central hexagonal wrench body flanked by tapered collars and AN hex ports.
func appendInlineCheckValveMesh(mb *MeshBuffer, c math3d.Vec3, L, W, H float64, compID uint32, panelID *uint32) {
	rMax := 0.48 * math.Min(W, H)
	rPort := 0.54 * rMax
	// Central heavy hex valve body.
	appendHexNut(mb, math3d.Vec3{X: c.X - 0.24*L, Y: c.Y, Z: c.Z}, math3d.Vec3{X: c.X + 0.24*L, Y: c.Y, Z: c.Z}, rMax, compID, panelID)
	// Tapered inlet & outlet necks.
	appendOrientedCylinder(mb, math3d.Vec3{X: c.X - 0.50*L, Y: c.Y, Z: c.Z}, math3d.Vec3{X: c.X - 0.22*L, Y: c.Y, Z: c.Z}, rPort, rMax*0.82, 16, compID, panelID)
	appendOrientedCylinder(mb, math3d.Vec3{X: c.X + 0.22*L, Y: c.Y, Z: c.Z}, math3d.Vec3{X: c.X + 0.50*L, Y: c.Y, Z: c.Z}, rMax*0.82, rPort, 16, compID, panelID)
	// End flare hex nuts.
	appendHexNut(mb, math3d.Vec3{X: c.X - 0.48*L, Y: c.Y, Z: c.Z}, math3d.Vec3{X: c.X - 0.36*L, Y: c.Y, Z: c.Z}, rPort*1.32, compID, panelID)
	appendHexNut(mb, math3d.Vec3{X: c.X + 0.36*L, Y: c.Y, Z: c.Z}, math3d.Vec3{X: c.X + 0.48*L, Y: c.Y, Z: c.Z}, rPort*1.32, compID, panelID)
}

// 11. Motorized 3-Way Ball / Bleed Butterfly Valve: forged 3-port chamber + top servo actuator housing + position dial cap.
func appendRotaryBallValveMesh(mb *MeshBuffer, c math3d.Vec3, L, W, H float64, compID uint32, panelID *uint32) {
	zBody := c.Z - 0.22*H
	rChamber := 0.32 * math.Min(L, W)
	rPort := 0.62 * rChamber

	// Spherical/cylindrical valve chamber.
	appendUVSphere(mb, math3d.Vec3{X: c.X, Y: c.Y, Z: zBody}, rChamber, 10, 16, compID, panelID)
	// 3 flanged ports (-X, +X, +Y).
	appendOrientedCylinder(mb, math3d.Vec3{X: c.X - 0.48*L, Y: c.Y, Z: zBody}, math3d.Vec3{X: c.X + 0.48*L, Y: c.Y, Z: zBody}, rPort, rPort, 16, compID, panelID)
	appendHexNut(mb, math3d.Vec3{X: c.X - 0.48*L, Y: c.Y, Z: zBody}, math3d.Vec3{X: c.X - 0.35*L, Y: c.Y, Z: zBody}, rPort*1.38, compID, panelID)
	appendHexNut(mb, math3d.Vec3{X: c.X + 0.35*L, Y: c.Y, Z: zBody}, math3d.Vec3{X: c.X + 0.48*L, Y: c.Y, Z: zBody}, rPort*1.38, compID, panelID)
	appendOrientedCylinder(mb, math3d.Vec3{X: c.X, Y: c.Y, Z: zBody}, math3d.Vec3{X: c.X, Y: c.Y + 0.48*W, Z: zBody}, rPort*0.92, rPort*0.92, 16, compID, panelID)
	appendHexNut(mb, math3d.Vec3{X: c.X, Y: c.Y + 0.34*W, Z: zBody}, math3d.Vec3{X: c.X, Y: c.Y + 0.48*W, Z: zBody}, rPort*1.32, compID, panelID)

	// Actuator stem + square servo gearbox mounting housing (+Z).
	appendOrientedCylinder(mb, math3d.Vec3{X: c.X, Y: c.Y, Z: zBody + rChamber*0.7}, math3d.Vec3{X: c.X, Y: c.Y, Z: c.Z + 0.14*H}, rChamber*0.35, rChamber*0.35, 14, compID, panelID)
	appendHWBox(mb, math3d.Vec3{X: c.X, Y: c.Y, Z: c.Z + 0.28*H}, math3d.Vec3{X: 0.56 * L, Y: 0.54 * W, Z: 0.34 * H}, compID, panelID)
	// Top visual valve-position indicator turret.
	appendOrientedCylinder(mb, math3d.Vec3{X: c.X, Y: c.Y, Z: c.Z + 0.44*H}, math3d.Vec3{X: c.X, Y: c.Y, Z: c.Z + 0.50*H}, rChamber*0.42, rChamber*0.36, 16, compID, panelID)
}

// 12. Brazed Aluminum Plate-Fin Heat Exchanger / Radiator: dual collector headers, visible fin plate stack, side channels, AN-8 bosses.
func appendPlateFinHeatExchangerMesh(mb *MeshBuffer, c math3d.Vec3, L, W, H float64, compID uint32, panelID *uint32) {
	headerX := 0.12 * L
	coreL := L - 2.0*headerX
	// Left (-X) & Right (+X) cylindrical/machined collector header tanks.
	appendHWBox(mb, math3d.Vec3{X: c.X - 0.5*L + 0.5*headerX, Y: c.Y, Z: c.Z}, math3d.Vec3{X: headerX, Y: 0.96 * W, Z: 0.94 * H}, compID, panelID)
	appendHWBox(mb, math3d.Vec3{X: c.X + 0.5*L - 0.5*headerX, Y: c.Y, Z: c.Z}, math3d.Vec3{X: headerX, Y: 0.96 * W, Z: 0.94 * H}, compID, panelID)

	// Side structural rails along -Y and +Y edges.
	railW := 0.06 * W
	appendHWBox(mb, math3d.Vec3{X: c.X, Y: c.Y - 0.5*W + 0.5*railW, Z: c.Z}, math3d.Vec3{X: coreL, Y: railW, Z: 0.90 * H}, compID, panelID)
	appendHWBox(mb, math3d.Vec3{X: c.X, Y: c.Y + 0.5*W - 0.5*railW, Z: c.Z}, math3d.Vec3{X: coreL, Y: railW, Z: 0.90 * H}, compID, panelID)

	// Recessed core backplane + 11 distinct plate-fin cooling ribs along Y so light catches every fin channel!
	appendHWBox(mb, c, math3d.Vec3{X: coreL * 0.98, Y: 0.86 * W, Z: 0.52 * H}, compID, panelID)
	const nFins = 11
	finSpanW := 0.82 * W
	finPitch := finSpanW / float64(nFins-1)
	finThick := 0.36 * finPitch
	for i := 0; i < nFins; i++ {
		fy := c.Y - 0.5*finSpanW + float64(i)*finPitch
		appendHWBox(mb, math3d.Vec3{X: c.X, Y: fy, Z: c.Z}, math3d.Vec3{X: coreL * 0.98, Y: finThick, Z: 0.86 * H}, compID, panelID)
	}

	// Inlet & Outlet AN-8 hex port bosses on top of opposite headers.
	rPort := math.Min(0.18*H, 0.012)
	for _, sign := range []float64{-1.0, 1.0} {
		px := c.X + sign*(0.5*L-0.5*headerX)
		py := c.Y + sign*0.28*W
		appendOrientedCylinder(mb, math3d.Vec3{X: px, Y: py, Z: c.Z + 0.44*H}, math3d.Vec3{X: px, Y: py, Z: c.Z + 0.68*H}, rPort, rPort, 16, compID, panelID)
		appendHexNut(mb, math3d.Vec3{X: px, Y: py, Z: c.Z + 0.52*H}, math3d.Vec3{X: px, Y: py, Z: c.Z + 0.66*H}, rPort*1.42, compID, panelID)
	}
}

// 13. High-Pressure Hydraulic Accumulator / Composite Gas Vessel: lofted hemispherical domes + twin mounting straps + end hex bosses.
func appendPressureAccumulatorMesh(mb *MeshBuffer, c math3d.Vec3, L, W, H float64, compID uint32, panelID *uint32) {
	r := 0.46 * math.Min(W, H)
	cylHalf := math.Max(0.5*L-1.25*r, 0.15*L)
	const nDome = 6
	const nSeg = 24
	rings := make([][]math3d.Vec3, 0, 2*nDome+2)
	// Forward hemispherical dome (-X).
	for i := 0; i <= nDome; i++ {
		th := 0.5 * math.Pi * float64(i) / float64(nDome) // 0 at pole -> pi/2 at equator
		x := c.X - cylHalf - r*math.Cos(th)
		rr := math.Max(r*math.Sin(th), 0.14*r)
		rings = append(rings, hwEllipseRing(x, c.Y, c.Z, rr, rr, nSeg))
	}
	// Aft hemispherical dome (+X).
	for i := 0; i <= nDome; i++ {
		th := 0.5 * math.Pi * float64(i) / float64(nDome)
		x := c.X + cylHalf + r*math.Sin(th)
		rr := math.Max(r*math.Cos(th), 0.14*r)
		rings = append(rings, hwEllipseRing(x, c.Y, c.Z, rr, rr, nSeg))
	}
	appendLoftedRings(mb, rings, compID, panelID, true, true)

	// Dual machined mounting clamp straps + base feet.
	for _, sign := range []float64{-0.52, 0.52} {
		sx := c.X + sign*cylHalf
		appendOrientedCylinder(mb, math3d.Vec3{X: sx - 0.035*L, Y: c.Y, Z: c.Z}, math3d.Vec3{X: sx + 0.035*L, Y: c.Y, Z: c.Z}, r*1.08, r*1.08, 24, compID, panelID)
		appendHWBox(mb, math3d.Vec3{X: sx, Y: c.Y, Z: c.Z - r*1.02}, math3d.Vec3{X: 0.08 * L, Y: 1.5 * r, Z: 0.18 * r}, compID, panelID)
	}

	// End hex AN hydraulic port (-X) and N2 precharge valve boss (+X).
	rBoss := 0.24 * r
	appendHexNut(mb, math3d.Vec3{X: c.X - 0.50*L, Y: c.Y, Z: c.Z}, math3d.Vec3{X: c.X - cylHalf - 0.92*r, Y: c.Y, Z: c.Z}, rBoss*1.35, compID, panelID)
	appendHexNut(mb, math3d.Vec3{X: c.X + cylHalf + 0.92*r, Y: c.Y, Z: c.Z}, math3d.Vec3{X: c.X + 0.50*L, Y: c.Y, Z: c.Z}, rBoss*1.15, compID, panelID)
}

// 14. 3-Micron Aerospace Spin-On Hydraulic/Fuel Filter: billet head manifold + fluted filter canister + hex drain nut.
func appendSpinOnFilterMesh(mb *MeshBuffer, c math3d.Vec3, L, W, H float64, compID uint32, panelID *uint32) {
	// Oriented along X: billet manifold head on -X, fluted spin-on canister extending to +X.
	rCan := 0.44 * math.Min(W, H)
	xHead := c.X - 0.34*L
	appendHWBox(mb, math3d.Vec3{X: xHead, Y: c.Y, Z: c.Z}, math3d.Vec3{X: 0.28 * L, Y: 0.94 * W, Z: 0.94 * H}, compID, panelID)

	// Side inline AN-8 ports (+Y and -Y of manifold head).
	rPort := 0.22 * math.Min(W, H)
	appendOrientedCylinder(mb, math3d.Vec3{X: xHead, Y: c.Y - 0.62*W, Z: c.Z}, math3d.Vec3{X: xHead, Y: c.Y + 0.62*W, Z: c.Z}, rPort, rPort, 16, compID, panelID)
	appendHexNut(mb, math3d.Vec3{X: xHead, Y: c.Y - 0.60*W, Z: c.Z}, math3d.Vec3{X: xHead, Y: c.Y - 0.46*W, Z: c.Z}, rPort*1.42, compID, panelID)
	appendHexNut(mb, math3d.Vec3{X: xHead, Y: c.Y + 0.46*W, Z: c.Z}, math3d.Vec3{X: xHead, Y: c.Y + 0.60*W, Z: c.Z}, rPort*1.42, compID, panelID)

	// Fluted cylindrical canister extending toward +X.
	rings := [][]math3d.Vec3{
		hwEllipseRing(xHead+0.12*L, c.Y, c.Z, rCan*1.04, rCan*1.04, 24),
		hwEllipseRing(c.X+0.36*L, c.Y, c.Z, rCan, rCan, 24),
		hwEllipseRing(c.X+0.44*L, c.Y, c.Z, rCan*0.84, rCan*0.84, 24),
	}
	appendLoftedRings(mb, rings, compID, panelID, true, true)

	// 8 external wrench flutes along the canister + aft hex drain nut.
	for i := 0; i < 8; i++ {
		th := 2.0 * math.Pi * float64(i) / 8.0
		er := math3d.Vec3{X: 0, Y: math.Cos(th), Z: math.Sin(th)}
		et := math3d.Vec3{X: 0, Y: -math.Sin(th), Z: math.Cos(th)}
		fc := math3d.Vec3{X: c.X + 0.14*L, Y: c.Y, Z: c.Z}.Add(er.Scale(rCan))
		appendOrientedBox(mb, fc, math3d.Vec3{X: 1, Y: 0, Z: 0}, et, er, 0.24*L, 0.07*rCan, 0.08*rCan, compID, panelID, 0)
	}
	appendHexNut(mb, math3d.Vec3{X: c.X + 0.43*L, Y: c.Y, Z: c.Z}, math3d.Vec3{X: c.X + 0.50*L, Y: c.Y, Z: c.Z}, rCan*0.44, compID, panelID)
}

// 15. ISO Deep-Groove / Angular-Contact Ball Bearing: authentic hollow outer race, hollow inner race, and 10 precision steel balls!
func appendBallBearingMesh(mb *MeshBuffer, c math3d.Vec3, spec mechatronics.OpenPartSpec, L, W, H float64, compID uint32, panelID *uint32) {
	outerR := 0.5 * math.Min(L, W)
	if outerR < 0.005 {
		outerR = 0.011
	}
	boreRatio := 0.42
	if spec.OuterDiaMM > 1e-3 && spec.InnerDiaMM > 0 && spec.InnerDiaMM < spec.OuterDiaMM*0.75 {
		boreRatio = spec.InnerDiaMM / spec.OuterDiaMM
	}
	innerR := outerR * boreRatio
	widthZ := H
	if widthZ < 0.004 {
		widthZ = outerR * 0.55
	}

	radialSpan := outerR - innerR
	innerRaceOuterR := innerR + 0.26*radialSpan
	outerRaceInnerR := outerR - 0.26*radialSpan
	pitchR := 0.5 * (innerRaceOuterR + outerRaceInnerR)
	ballR := 0.46 * (outerRaceInnerR - innerRaceOuterR)

	// Hollow outer race & hollow inner race (true through-bore along Z!).
	appendAnnularRing(mb, c, outerRaceInnerR, outerR, widthZ, 32, compID, panelID)
	appendAnnularRing(mb, c, innerR, innerRaceOuterR, widthZ, 32, compID, panelID)

	// 10 precision rolling balls evenly spaced around the pitch circle.
	const nBalls = 10
	for i := 0; i < nBalls; i++ {
		th := 2.0 * math.Pi * float64(i) / float64(nBalls)
		bc := math3d.Vec3{X: c.X + pitchR*math.Cos(th), Y: c.Y + pitchR*math.Sin(th), Z: c.Z}
		appendUVSphere(mb, bc, ballR, 8, 12, compID, panelID)
	}
}

// 16. Zero-Backlash Bellows Shaft Coupling / Inline Planetary Reducer: dual clamped hubs + corrugated bellows convolutions + bolt bosses.
func appendShaftCouplingMesh(mb *MeshBuffer, c math3d.Vec3, L, W, H float64, compID uint32, panelID *uint32) {
	rHub := 0.46 * math.Min(W, H)
	x0, x1 := c.X-0.5*L, c.X+0.5*L
	hubL := 0.26 * L

	// Input (-X) and output (+X) machined clamp hubs.
	appendOrientedCylinder(mb, math3d.Vec3{X: x0, Y: c.Y, Z: c.Z}, math3d.Vec3{X: x0 + hubL, Y: c.Y, Z: c.Z}, rHub, rHub, 24, compID, panelID)
	appendOrientedCylinder(mb, math3d.Vec3{X: x1 - hubL, Y: c.Y, Z: c.Z}, math3d.Vec3{X: x1, Y: c.Y, Z: c.Z}, rHub, rHub, 24, compID, panelID)

	// Radial clamp bolt bosses on both hubs.
	appendHexNut(mb, math3d.Vec3{X: x0 + 0.5*hubL, Y: c.Y + 0.55*rHub, Z: c.Z + 0.72*rHub}, math3d.Vec3{X: x0 + 0.5*hubL, Y: c.Y - 0.55*rHub, Z: c.Z + 0.72*rHub}, 0.16*rHub, compID, panelID)
	appendHexNut(mb, math3d.Vec3{X: x1 - 0.5*hubL, Y: c.Y + 0.55*rHub, Z: c.Z - 0.72*rHub}, math3d.Vec3{X: x1 - 0.5*hubL, Y: c.Y - 0.55*rHub, Z: c.Z - 0.72*rHub}, 0.16*rHub, compID, panelID)

	// Corrugated stainless bellows / stepped planetary ring stack in the middle.
	const nRings = 11
	rings := make([][]math3d.Vec3, nRings)
	xStart := x0 + hubL
	xSpan := L - 2.0*hubL
	for i := 0; i < nRings; i++ {
		u := float64(i) / float64(nRings-1)
		rr := rHub * 0.78
		if i%2 == 1 {
			rr = rHub * 0.96
		}
		rings[i] = hwEllipseRing(xStart+u*xSpan, c.Y, c.Z, rr, rr, 24)
	}
	appendLoftedRings(mb, rings, compID, panelID, false, false)
}

// 17. MIL-DTL-38999 Series III Circular Bulkhead Connector: 4-bolt square flange + knurled bayonet shell + recessed contact pins.
func appendMil38999ConnectorMesh(mb *MeshBuffer, c math3d.Vec3, L, W, H float64, compID uint32, panelID *uint32) {
	rShell := 0.38 * math.Min(W, H)
	xFlange := c.X - 0.05*L

	// Square 4-bolt bulkhead flange.
	appendHWBox(mb, math3d.Vec3{X: xFlange, Y: c.Y, Z: c.Z}, math3d.Vec3{X: 0.10 * L, Y: 0.96 * W, Z: 0.96 * H}, compID, panelID)
	for _, sy := range []float64{-0.36 * W, 0.36 * W} {
		for _, sz := range []float64{-0.36 * H, 0.36 * H} {
			appendHexNut(mb, math3d.Vec3{X: xFlange - 0.08*L, Y: c.Y + sy, Z: c.Z + sz}, math3d.Vec3{X: xFlange + 0.08*L, Y: c.Y + sy, Z: c.Z + sz}, 0.09*W, compID, panelID)
		}
	}

	// Forward threaded mating barrel (-X) + knurled coupling ring + aft strain-relief backshell (+X).
	rings := [][]math3d.Vec3{
		hwEllipseRing(c.X-0.50*L, c.Y, c.Z, rShell*0.92, rShell*0.92, 24),
		hwEllipseRing(c.X-0.30*L, c.Y, c.Z, rShell*0.92, rShell*0.92, 24),
		hwEllipseRing(c.X-0.28*L, c.Y, c.Z, rShell*1.12, rShell*1.12, 24),
		hwEllipseRing(xFlange, c.Y, c.Z, rShell*1.12, rShell*1.12, 24),
		hwEllipseRing(c.X+0.26*L, c.Y, c.Z, rShell*0.86, rShell*0.86, 24),
		hwEllipseRing(c.X+0.50*L, c.Y, c.Z, rShell*0.58, rShell*0.58, 24),
	}
	appendLoftedRings(mb, rings, compID, panelID, true, true)

	// 7 visible gold-style contact pins protruding inside the mating face (-X).
	rPin := 0.07 * rShell
	appendOrientedCylinder(mb, math3d.Vec3{X: c.X - 0.53*L, Y: c.Y, Z: c.Z}, math3d.Vec3{X: c.X - 0.45*L, Y: c.Y, Z: c.Z}, rPin, rPin, 8, compID, panelID)
	for i := 0; i < 6; i++ {
		th := 2.0 * math.Pi * float64(i) / 6.0
		py := c.Y + 0.46*rShell*math.Cos(th)
		pz := c.Z + 0.46*rShell*math.Sin(th)
		appendOrientedCylinder(mb, math3d.Vec3{X: c.X - 0.53*L, Y: py, Z: pz}, math3d.Vec3{X: c.X - 0.45*L, Y: py, Z: pz}, rPin, rPin, 8, compID, panelID)
	}
}

// 18. Smart Solid-State Power Distribution Busbar / DroneCAN Hub: finned billet housing + mounting ears + terminal studs.
func appendPowerBusbarMesh(mb *MeshBuffer, c math3d.Vec3, L, W, H float64, compID uint32, panelID *uint32) {
	bodyH := 0.64 * H
	bodyZ := c.Z - 0.12*H
	appendHWBox(mb, math3d.Vec3{X: c.X, Y: c.Y, Z: bodyZ}, math3d.Vec3{X: 0.88 * L, Y: 0.84 * W, Z: bodyH}, compID, panelID)
	// Base flange ears at -X and +X.
	appendHWBox(mb, math3d.Vec3{X: c.X, Y: c.Y, Z: c.Z - 0.44*H}, math3d.Vec3{X: L, Y: 0.96 * W, Z: 0.12 * H}, compID, panelID)

	// 6 raised hex terminal studs along the top face.
	topZ := bodyZ + 0.5*bodyH
	rStud := math.Min(0.055*L, 0.10*W)
	for i := 0; i < 6; i++ {
		sx := c.X + (-0.35+0.14*float64(i))*L
		appendOrientedCylinder(mb, math3d.Vec3{X: sx, Y: c.Y, Z: topZ}, math3d.Vec3{X: sx, Y: c.Y, Z: c.Z + 0.48*H}, rStud*0.65, rStud*0.65, 12, compID, panelID)
		appendHexNut(mb, math3d.Vec3{X: sx, Y: c.Y, Z: topZ + 0.04*H}, math3d.Vec3{X: sx, Y: c.Y, Z: topZ + 0.18*H}, rStud*1.15, compID, panelID)
	}
}

// 19. Heated L-Shaped Pitot-Static & AoA Air-Data Probe: oval fuselage flange, swept blade mast, tapered pitot needle.
func appendPitotAoAProbeMesh(mb *MeshBuffer, c math3d.Vec3, L, W, H float64, compID uint32, panelID *uint32) {
	// Fuselage mounting flange at aft-top (+X, +Z).
	flangeC := math3d.Vec3{X: c.X + 0.34*L, Y: c.Y, Z: c.Z + 0.42*H}
	appendHWBox(mb, flangeC, math3d.Vec3{X: 0.28 * L, Y: 0.92 * W, Z: 0.10 * H}, compID, panelID)
	// Swept airfoil strut mast dropping from flange down to the pitot boom.
	pTop := math3d.Vec3{X: c.X + 0.34*L, Y: c.Y, Z: c.Z + 0.38*H}
	pKnee := math3d.Vec3{X: c.X + 0.22*L, Y: c.Y, Z: c.Z - 0.34*H}
	appendOrientedStrut(mb, pTop, pKnee, 0.09*L, 0.20*W, compID, panelID)

	// Long slender tapered pitot-static needle extending forward (-X).
	rBase := math.Min(0.18*W, 0.10*H)
	rings := [][]math3d.Vec3{
		hwEllipseRing(c.X-0.50*L, c.Y, pKnee.Z, rBase*0.42, rBase*0.42, 16),
		hwEllipseRing(c.X-0.36*L, c.Y, pKnee.Z, rBase*0.72, rBase*0.72, 16),
		hwEllipseRing(c.X+0.12*L, c.Y, pKnee.Z, rBase, rBase, 16),
		hwEllipseRing(c.X+0.26*L, c.Y, pKnee.Z, rBase*1.15, rBase*1.15, 16),
	}
	appendLoftedRings(mb, rings, compID, panelID, true, true)
	// Mini AoA sensing vane blade on the mast side.
	appendHWBox(mb, math3d.Vec3{X: c.X + 0.25*L, Y: c.Y + 0.35*W, Z: c.Z + 0.04*H}, math3d.Vec3{X: 0.12 * L, Y: 0.42 * W, Z: 0.06 * H}, compID, panelID)
}

// 20. GNSS RTK Puck / Tactical IMU / Solid-State 3D LiDAR Module.
func appendSensorModuleMesh(mb *MeshBuffer, c math3d.Vec3, spec mechatronics.OpenPartSpec, L, W, H float64, compID uint32, panelID *uint32) {
	if spec.OuterDiaMM > 0 && math.Abs(L-W) < 0.01 {
		// Circular RTK GNSS dome puck with EMI ground baseplate & coax boss.
		r := 0.48 * math.Min(L, W)
		appendOrientedCylinder(mb, math3d.Vec3{X: c.X, Y: c.Y, Z: c.Z - 0.48*H}, math3d.Vec3{X: c.X, Y: c.Y, Z: c.Z - 0.18*H}, r, r, 24, compID, panelID)
		appendOrientedCylinder(mb, math3d.Vec3{X: c.X, Y: c.Y, Z: c.Z - 0.18*H}, math3d.Vec3{X: c.X, Y: c.Y, Z: c.Z + 0.32*H}, r*0.95, r*0.86, 24, compID, panelID)
		appendOrientedCylinder(mb, math3d.Vec3{X: c.X, Y: c.Y, Z: c.Z + 0.32*H}, math3d.Vec3{X: c.X, Y: c.Y, Z: c.Z + 0.50*H}, r*0.86, r*0.58, 24, compID, panelID)
		appendHexNut(mb, math3d.Vec3{X: c.X + r*0.85, Y: c.Y, Z: c.Z - 0.30*H}, math3d.Vec3{X: c.X + r*1.18, Y: c.Y, Z: c.Z - 0.30*H}, 0.16*r, compID, panelID)
		return
	}
	// Billet CNC LiDAR / Tactical IMU enclosure with corner isolator ears & recessed front optical bezel.
	appendHWBox(mb, c, math3d.Vec3{X: 0.84 * L, Y: 0.86 * W, Z: 0.84 * H}, compID, panelID)
	// Recessed front optical window bezel (-X) + rear cooling fin deck (+X).
	appendHWBox(mb, math3d.Vec3{X: c.X - 0.44*L, Y: c.Y, Z: c.Z}, math3d.Vec3{X: 0.08 * L, Y: 0.72 * W, Z: 0.58 * H}, compID, panelID)
	for i := 0; i < 5; i++ {
		fz := c.Z + (-0.30+0.15*float64(i))*H
		appendHWBox(mb, math3d.Vec3{X: c.X + 0.45*L, Y: c.Y, Z: fz}, math3d.Vec3{X: 0.08 * L, Y: 0.80 * W, Z: 0.06 * H}, compID, panelID)
	}
	// 4 corner elastomeric mounting ears.
	for _, sx := range []float64{-0.38 * L, 0.38 * L} {
		for _, sy := range []float64{-0.46 * W, 0.46 * W} {
			appendOrientedCylinder(mb, math3d.Vec3{X: c.X + sx, Y: c.Y + sy, Z: c.Z - 0.48*H}, math3d.Vec3{X: c.X + sx, Y: c.Y + sy, Z: c.Z - 0.24*H}, 0.08*W, 0.08*W, 12, compID, panelID)
		}
	}
}
