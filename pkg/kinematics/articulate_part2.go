package kinematics

import (
	"fmt"
	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"math"
	"sort"
)

// buildCanopyMeshes builds a smooth hollow glass canopy arch shell (nArch >= 18, nRings >= 16)
// with hinged canopy arch bows plus a fixed dark recessed cockpit tub cavity,
// instrument glare shield, and ejection seat headrest.
func buildCanopyMeshes(p MovingPart, angRad float64, compID uint32) []ArticulatedMesh {
	L := posOr(p.Dimensions[0], 2.4)
	W := posOr(p.Dimensions[1], 1.0)
	H := posOr(p.Dimensions[2], 0.55)

	axis := p.HingeAxis.Normalized()
	if axis.NormSq() == 0 {
		axis = math3d.Vec3{Y: 1}
	}

	canopyProfile := func(u float64) (x, halfW, archH float64) {
		x = p.HingeOrigin.X - (1.0-u)*L
		prof := math.Sin(math.Pi * (0.04 + 0.92*u))
		halfW = math.Max(0.05, 0.5*W*math.Pow(prof, 0.68))
		archH = math.Max(0.04, H*math.Pow(prof, 0.80))
		return x, halfW, archH
	}

	// 1. Hollow curved glass arch shell (nRings=16, nArch=18), hinged about p.HingeOrigin.
	const nRings = 16
	const nArch = 18
	wallT := clampRange(0.025*W, 0.015, 0.032)
	baseZ := p.HingeOrigin.Z

	outerGlass := make([][]math3d.Vec3, nRings)
	innerGlass := make([][]math3d.Vec3, nRings)
	for i := 0; i < nRings; i++ {
		u := float64(i) / float64(nRings-1)
		x, halfW, archH := canopyProfile(u)
		tEff := math.Min(wallT, 0.35*math.Min(halfW, archH))
		inW := math.Max(0.01, halfW-tEff)
		inH := math.Max(0.01, archH-tEff)

		oRing := make([]math3d.Vec3, nArch)
		iRing := make([]math3d.Vec3, nArch)
		for j := 0; j < nArch; j++ {
			th := math.Pi * float64(j) / float64(nArch-1)
			ct, st := math.Cos(th), math.Sin(th)
			oRing[j] = math3d.Vec3{X: x, Y: p.HingeOrigin.Y + halfW*ct, Z: baseZ + archH*st}
			iRing[j] = math3d.Vec3{X: x, Y: p.HingeOrigin.Y + inW*ct, Z: baseZ + inH*st}
		}
		outerGlass[i] = oRing
		innerGlass[i] = iRing
	}
	glassBase := buildHollowShellMesh(outerGlass, innerGlass, compID, 0)
	glassRot := RotateMeshRodrigues(glassBase, p.HingeOrigin, axis, angRad)

	// 2. Opaque canopy arch bows (forward windscreen bow + aft hoop bow), hinged with glass.
	buildArchBow := func(u0, u1 float64, surfID uint32) *mesh.PanelMesh {
		const bowRings = 4
		oBow := make([][]math3d.Vec3, bowRings)
		iBow := make([][]math3d.Vec3, bowRings)
		bowPad := 0.006
		bowThick := wallT + 0.014
		for i := 0; i < bowRings; i++ {
			u := u0 + (u1-u0)*float64(i)/float64(bowRings-1)
			x, halfW, archH := canopyProfile(u)
			oW, oH := halfW+bowPad, archH+bowPad
			inW := math.Max(0.01, halfW-bowThick)
			inH := math.Max(0.01, archH-bowThick)
			oRing := make([]math3d.Vec3, nArch)
			iRing := make([]math3d.Vec3, nArch)
			for j := 0; j < nArch; j++ {
				th := math.Pi * float64(j) / float64(nArch-1)
				ct, st := math.Cos(th), math.Sin(th)
				oRing[j] = math3d.Vec3{X: x, Y: p.HingeOrigin.Y + oW*ct, Z: baseZ + oH*st}
				iRing[j] = math3d.Vec3{X: x, Y: p.HingeOrigin.Y + inW*ct, Z: baseZ + inH*st}
			}
			oBow[i] = oRing
			iBow[i] = iRing
		}
		return RotateMeshRodrigues(buildHollowShellMesh(oBow, iBow, compID, surfID), p.HingeOrigin, axis, angRad)
	}
	fwdBow := buildArchBow(0.24, 0.28, 1)
	aftBow := buildArchBow(0.84, 0.89, 2)

	// 3. Dark recessed cockpit tub cavity (fixed U-channel well below sill).
	const tubRings = 8
	const tubArc = 12
	tubDepth := clampRange(0.38*H, 0.12, 0.35)
	tubWall := clampRange(0.04*W, 0.02, 0.045)
	oTub := make([][]math3d.Vec3, tubRings)
	iTub := make([][]math3d.Vec3, tubRings)
	for i := 0; i < tubRings; i++ {
		u := 0.10 + 0.80*float64(i)/float64(tubRings-1)
		x, halfW, _ := canopyProfile(u)
		oW := math.Max(0.08, 0.90*halfW)
		inW := math.Max(0.04, oW-tubWall)
		oD := tubDepth
		inD := math.Max(0.04, tubDepth-tubWall)
		oRing := make([]math3d.Vec3, tubArc)
		iRing := make([]math3d.Vec3, tubArc)
		for j := 0; j < tubArc; j++ {
			th := math.Pi + math.Pi*float64(j)/float64(tubArc-1) // pi -> 2*pi (lower U-basin)
			ct, st := math.Cos(th), math.Sin(th)
			oRing[j] = math3d.Vec3{X: x, Y: p.HingeOrigin.Y + oW*ct, Z: baseZ - 0.005 + oD*st}
			iRing[j] = math3d.Vec3{X: x, Y: p.HingeOrigin.Y + inW*ct, Z: baseZ - 0.005 + inD*st}
		}
		oTub[i] = oRing
		iTub[i] = iRing
	}
	tubMesh := buildHollowShellMesh(oTub, iTub, compID, 3)

	// 4. Instrument glare shield / coaming hood at forward cockpit (fixed).
	glareRings := make([][]math3d.Vec3, 3)
	glareUs := []float64{0.10, 0.21, 0.31}
	glareHFrac := []float64{0.12, 0.28, 0.24}
	for i, u := range glareUs {
		x, halfW, archH := canopyProfile(u)
		gw := math.Max(0.06, 0.62*halfW)
		gh := math.Max(0.04, glareHFrac[i]*archH)
		zBot := baseZ - 0.25*tubDepth
		zTop := baseZ + gh
		glareRings[i] = []math3d.Vec3{
			{X: x, Y: p.HingeOrigin.Y - gw, Z: zBot},
			{X: x, Y: p.HingeOrigin.Y + gw, Z: zBot},
			{X: x, Y: p.HingeOrigin.Y + 0.82*gw, Z: zTop},
			{X: x, Y: p.HingeOrigin.Y - 0.82*gw, Z: zTop},
		}
	}
	glareMesh := mesh.BuildClosedLoftMesh(glareRings, compID, 4)

	// 5. Ejection seat headrest & reclined seatback (fixed inside cockpit tub).
	seatX0, _, _ := canopyProfile(0.54)
	seatX1, seatHW, seatArchH := canopyProfile(0.66)
	seatW := clampRange(0.42*seatHW, 0.12, 0.24)
	seatDepth := math.Max(0.08, 0.45*(seatX1-seatX0))
	zFloor := baseZ - 0.65*tubDepth
	zHead := baseZ + math.Min(0.62*seatArchH, 0.58*H)
	reclineDX := 0.22 * (zHead - zFloor)
	seatLevels := []struct {
		z, dx, hw, d float64
	}{
		{zFloor, 0, seatW, seatDepth},
		{baseZ + 0.15*seatArchH, 0.50 * reclineDX, seatW, 0.92 * seatDepth},
		{zHead - 0.08*seatArchH, 0.88 * reclineDX, 0.78 * seatW, 0.75 * seatDepth},
		{zHead, reclineDX, 0.62 * seatW, 0.55 * seatDepth},
	}
	seatRings := make([][]math3d.Vec3, len(seatLevels))
	for i, lv := range seatLevels {
		xc := 0.5*(seatX0+seatX1) + lv.dx
		seatRings[i] = []math3d.Vec3{
			{X: xc - 0.5*lv.d, Y: p.HingeOrigin.Y - lv.hw, Z: lv.z},
			{X: xc + 0.5*lv.d, Y: p.HingeOrigin.Y - lv.hw, Z: lv.z},
			{X: xc + 0.5*lv.d, Y: p.HingeOrigin.Y + lv.hw, Z: lv.z},
			{X: xc - 0.5*lv.d, Y: p.HingeOrigin.Y + lv.hw, Z: lv.z},
		}
	}
	seatMesh := mesh.BuildClosedLoftMesh(seatRings, compID, 5)

	return []ArticulatedMesh{
		{PartID: p.ID, PartName: p.Name, Kind: p.Kind, Role: "canopy", Side: "center", Mesh: glassRot},
		{PartID: p.ID, PartName: p.Name + " Forward Bow", Kind: p.Kind, Role: "arch_frame", Side: "center", Mesh: fwdBow},
		{PartID: p.ID, PartName: p.Name + " Aft Bow", Kind: p.Kind, Role: "arch_frame", Side: "center", Mesh: aftBow},
		{PartID: p.ID, PartName: p.Name + " Interior Tub", Kind: p.Kind, Role: "interior_tub", Side: "center", Mesh: tubMesh},
		{PartID: p.ID, PartName: p.Name + " Glare Shield", Kind: p.Kind, Role: "glare_shield", Side: "center", Mesh: glareMesh},
		{PartID: p.ID, PartName: p.Name + " Ejection Seat", Kind: p.Kind, Role: "ejection_seat", Side: "center", Mesh: seatMesh},
	}
}

// buildHollowShellMesh constructs a watertight, outward-CCW genus-0 (EulerCharacteristic == 2)
// thin-walled open-arc shell from matched outer and inner point grids with full rim closures.
func buildHollowShellMesh(outerRings, innerRings [][]math3d.Vec3, compID, surfID uint32) *mesh.PanelMesh {
	pm := &mesh.PanelMesh{}
	nRings := len(outerRings)
	if nRings < 2 || len(innerRings) != nRings || len(outerRings[0]) < 2 || len(innerRings[0]) != len(outerRings[0]) {
		return pm
	}
	nArc := len(outerRings[0])

	outBase := make([]uint32, nRings)
	inBase := make([]uint32, nRings)
	for r := 0; r < nRings; r++ {
		outBase[r] = uint32(len(pm.Vertices))
		pm.Vertices = append(pm.Vertices, outerRings[r]...)
		inBase[r] = uint32(len(pm.Vertices))
		pm.Vertices = append(pm.Vertices, innerRings[r]...)
	}

	addQuad := func(i0, i1, i2, i3 uint32) {
		p0, p1, p2, p3 := pm.Vertices[i0], pm.Vertices[i1], pm.Vertices[i2], pm.Vertices[i3]
		c := p2.Sub(p0).Cross(p3.Sub(p1))
		pm.Faces = append(pm.Faces, [4]uint32{i0, i1, i2, i3})
		pm.FaceIsTri = append(pm.FaceIsTri, false)
		pm.Areas = append(pm.Areas, 0.5*c.Norm())
		pm.Normals = append(pm.Normals, c.Normalized())
		pm.ComponentID = append(pm.ComponentID, compID)
		pm.SurfaceID = append(pm.SurfaceID, surfID)
	}

	// Outer skin, inner shell, and left/right sill rims.
	for r := 0; r < nRings-1; r++ {
		o0, o1 := outBase[r], outBase[r+1]
		n0, n1 := inBase[r], inBase[r+1]
		for j := 0; j < nArc-1; j++ {
			ju := uint32(j)
			addQuad(o0+ju, o0+ju+1, o1+ju+1, o1+ju)
			addQuad(n0+ju+1, n0+ju, n1+ju, n1+ju+1)
		}
		// Sill rim at j = 0
		addQuad(n0, o0, o1, n1)
		// Sill rim at j = nArc-1
		last := uint32(nArc - 1)
		addQuad(o0+last, n0+last, n1+last, o1+last)
	}

	// Front and aft crescent end rims (no centroid fan curtain).
	oFront, nFront := outBase[0], inBase[0]
	oBack, nBack := outBase[nRings-1], inBase[nRings-1]
	for j := 0; j < nArc-1; j++ {
		ju := uint32(j)
		addQuad(oFront+ju+1, oFront+ju, nFront+ju, nFront+ju+1)
		addQuad(oBack+ju, oBack+ju+1, nBack+ju+1, nBack+ju)
	}

	if pm.Volume() < 0 {
		for i, f := range pm.Faces {
			pm.Faces[i] = [4]uint32{f[0], f[3], f[2], f[1]}
			pm.Normals[i] = pm.Normals[i].Neg()
		}
	}
	return pm
}

// buildTVCNozzleMeshes builds upper and lower 2D/3D thrust-vectoring nozzle paddles
// deflecting +/-20 deg around HingeAxis.
func buildTVCNozzleMeshes(p MovingPart, angRad float64, compID uint32) []ArticulatedMesh {
	L := posOr(p.Dimensions[0], 0.95)
	W := posOr(p.Dimensions[1], 0.90)
	T := posOr(p.Dimensions[2], 0.06)

	axis := p.HingeAxis.Normalized()
	if axis.NormSq() == 0 {
		axis = math3d.Vec3{Y: 1}
	}

	buildPaddle := func(zOff float64, surfID uint32) *mesh.PanelMesh {
		hinge := math3d.Vec3{X: p.HingeOrigin.X, Y: p.HingeOrigin.Y, Z: p.HingeOrigin.Z + zOff}
		rings := make([][]math3d.Vec3, 3)
		xs := []float64{0, 0.5 * L, L}
		ws := []float64{0.5 * W, 0.48 * W, 0.42 * W}
		ts := []float64{T, 0.85 * T, 0.45 * T}
		for i := 0; i < 3; i++ {
			x := hinge.X + xs[i]
			hw := ws[i]
			ht := 0.5 * ts[i]
			rings[i] = []math3d.Vec3{
				{X: x, Y: hinge.Y - hw, Z: hinge.Z - ht},
				{X: x, Y: hinge.Y + hw, Z: hinge.Z - ht},
				{X: x, Y: hinge.Y + hw, Z: hinge.Z + ht},
				{X: x, Y: hinge.Y - hw, Z: hinge.Z + ht},
			}
		}
		base := mesh.BuildClosedLoftMesh(rings, compID, surfID)
		return RotateMeshRodrigues(base, hinge, axis, angRad)
	}

	upper := buildPaddle(0.36*W, 0)
	lower := buildPaddle(-0.36*W, 1)

	side := "center"
	if p.Symmetric {
		side = "right"
	}
	out := []ArticulatedMesh{
		{PartID: p.ID, PartName: p.Name + " Upper Petal", Kind: p.Kind, Role: "nozzle", Side: side, Mesh: upper},
		{PartID: p.ID, PartName: p.Name + " Lower Petal", Kind: p.Kind, Role: "nozzle", Side: side, Mesh: lower},
	}
	if p.Symmetric {
		out = append(out,
			ArticulatedMesh{PartID: p.ID, PartName: p.Name + " Upper Petal", Kind: p.Kind, Role: "nozzle", Side: "left", Mesh: MirrorMeshY(upper)},
			ArticulatedMesh{PartID: p.ID, PartName: p.Name + " Lower Petal", Kind: p.Kind, Role: "nozzle", Side: "left", Mesh: MirrorMeshY(lower)},
		)
	}
	return out
}

// buildSwingWingMeshes builds a variable-sweep outer wing panel pivoting aft around HingeAxis.
func buildSwingWingMeshes(p MovingPart, angRad float64, compID uint32) []ArticulatedMesh {
	span := posOr(p.Dimensions[0], 3.5)
	rootC := posOr(p.Dimensions[1], 2.5)
	thick := posOr(p.Dimensions[2], 0.14)
	tipC := 0.42 * rootC

	buildRing := func(yOff, chord, t float64) []math3d.Vec3 {
		x0 := p.HingeOrigin.X - 0.30*chord
		y := p.HingeOrigin.Y + yOff
		z := p.HingeOrigin.Z
		return []math3d.Vec3{
			{X: x0, Y: y, Z: z},
			{X: x0 + 0.25*chord, Y: y, Z: z + 0.50*t},
			{X: x0 + 0.65*chord, Y: y, Z: z + 0.35*t},
			{X: x0 + chord, Y: y, Z: z + 0.05*t},
			{X: x0 + chord, Y: y, Z: z - 0.05*t},
			{X: x0 + 0.65*chord, Y: y, Z: z - 0.35*t},
			{X: x0 + 0.25*chord, Y: y, Z: z - 0.50*t},
		}
	}
	rings := [][]math3d.Vec3{
		buildRing(0, rootC, thick),
		buildRing(0.5*span, 0.5*(rootC+tipC), 0.75*thick),
		buildRing(span, tipC, 0.5*thick),
	}
	base := mesh.BuildClosedLoftMesh(rings, compID, 0)
	axis := p.HingeAxis.Normalized()
	if axis.NormSq() == 0 {
		axis = math3d.Vec3{Z: 1}
	}
	// Negative angle about +Z sweeps +Y wing panel aft (+X).
	rot := RotateMeshRodrigues(base, p.HingeOrigin, axis, -angRad)

	side := "center"
	if p.Symmetric {
		side = "right"
	}
	out := []ArticulatedMesh{{
		PartID:   p.ID,
		PartName: p.Name,
		Kind:     p.Kind,
		Role:     "control_surface",
		Side:     side,
		Mesh:     rot,
	}}
	if p.Symmetric {
		out = append(out, ArticulatedMesh{
			PartID:   p.ID,
			PartName: p.Name,
			Kind:     p.Kind,
			Role:     "control_surface",
			Side:     "left",
			Mesh:     MirrorMeshY(rot),
		})
	}
	return out
}

// buildPropRotorMeshes builds a streamlined spinner cone plus N twisted propeller
// blades rotating continuously with phaseRad around HingeAxis.
func buildPropRotorMeshes(p MovingPart, phaseRad float64, compID uint32) []ArticulatedMesh {
	radius := posOr(p.Dimensions[0], 0.95)
	chord := posOr(p.Dimensions[1], 0.14)
	nBlades := 3
	if isFinite(p.Dimensions[2]) {
		nBlades = int(math.Round(p.Dimensions[2]))
	}
	if nBlades < 2 {
		nBlades = 3
	}
	if nBlades > 6 {
		nBlades = 6
	}

	axis := p.HingeAxis.Normalized()
	if axis.NormSq() == 0 {
		axis = math3d.Vec3{X: 1}
	}

	// 1. Spinner hub cone
	spinR := clampRange(0.16*radius, 0.08, 0.28)
	spinL := 2.2 * spinR
	const nCirc = 12
	spinStations := []struct{ dx, r float64 }{
		{-0.65 * spinL, 0.18 * spinR},
		{-0.25 * spinL, 0.78 * spinR},
		{0.15 * spinL, spinR},
		{0.35 * spinL, 0.92 * spinR},
	}
	spinRings := make([][]math3d.Vec3, len(spinStations))
	for i, ss := range spinStations {
		ring := make([]math3d.Vec3, nCirc)
		for j := 0; j < nCirc; j++ {
			th := 2.0 * math.Pi * float64(j) / float64(nCirc)
			ring[j] = math3d.Vec3{
				X: p.HingeOrigin.X + ss.dx,
				Y: p.HingeOrigin.Y + ss.r*math.Cos(th),
				Z: p.HingeOrigin.Z + ss.r*math.Sin(th),
			}
		}
		spinRings[i] = ring
	}
	spinner := RotateMeshRodrigues(mesh.BuildClosedLoftMesh(spinRings, compID, 0), p.HingeOrigin, axis, phaseRad)

	out := make([]ArticulatedMesh, 0, nBlades+1)
	out = append(out, ArticulatedMesh{
		PartID:   p.ID,
		PartName: p.Name + " Spinner",
		Kind:     p.Kind,
		Role:     "rotor",
		Side:     "center",
		Mesh:     spinner,
	})

	// 2. N twisted airfoil-section blades radiating in Y-Z plane.
	rStations := []struct {
		rFrac, cFrac, tFrac, pitchDeg float64
	}{
		{0.14, 0.55, 0.22, 38},
		{0.45, 1.00, 0.14, 26},
		{0.78, 0.88, 0.10, 18},
		{1.00, 0.42, 0.08, 12},
	}
	bladeRings := make([][]math3d.Vec3, len(rStations))
	for i, rs := range rStations {
		rPos := rs.rFrac * radius
		lc := rs.cFrac * chord
		lt := math.Max(0.008, rs.tFrac*lc)
		sp, cp := math.Sincos(rs.pitchDeg * deg2Rad)
		// Local 6-point blade cross-section in (x, z) rotated by blade pitch
		pts2 := [][2]float64{
			{-0.50 * lc, 0},
			{-0.15 * lc, 0.50 * lt},
			{0.50 * lc, 0.10 * lt},
			{0.50 * lc, -0.10 * lt},
			{-0.15 * lc, -0.50 * lt},
		}
		ring := make([]math3d.Vec3, len(pts2))
		for j, pt := range pts2 {
			dx := pt[0]*cp - pt[1]*sp
			dz := pt[0]*sp + pt[1]*cp
			ring[j] = math3d.Vec3{
				X: p.HingeOrigin.X + dx,
				Y: p.HingeOrigin.Y + rPos,
				Z: p.HingeOrigin.Z + dz,
			}
		}
		bladeRings[i] = ring
	}
	baseBlade := mesh.BuildClosedLoftMesh(bladeRings, compID, 1)

	for b := 0; b < nBlades; b++ {
		az := phaseRad + 2.0*math.Pi*float64(b)/float64(nBlades)
		bladeMesh := RotateMeshRodrigues(baseBlade, p.HingeOrigin, axis, az)
		out = append(out, ArticulatedMesh{
			PartID:   p.ID,
			PartName: fmt.Sprintf("%s Blade %d", p.Name, b+1),
			Kind:     p.Kind,
			Role:     "rotor",
			Side:     "center",
			Mesh:     bladeMesh,
		})
	}
	return out
}

// CheckSweptClashes sweeps all moving parts across [0..1] travel in `steps` increments
// and reports any geometric interference between distinct moving parts.
func CheckSweptClashes(m *model.AircraftModel, rig *RigState, steps int) []ClashReport {
	if rig == nil || len(rig.Parts) < 2 {
		return nil
	}
	if steps < 2 {
		steps = 11
	}

	// Build map of part metadata for parent/swing-wing relationship checks.
	partByID := make(map[string]MovingPart, len(rig.Parts))
	for _, p := range rig.Parts {
		partByID[p.ID] = p
	}

	type pairKey struct{ a, b string }
	worst := make(map[pairKey]ClashReport)

	for s := 0; s < steps; s++ {
		t := float64(s) / float64(steps-1)
		tmpRig := rig.Clone()
		for i := range tmpRig.Parts {
			p := tmpRig.Parts[i]
			lo, hi := p.MinAngleDeg, p.MaxAngleDeg
			if !isFinite(lo) || !isFinite(hi) {
				lo, hi = 0, 0
			} else if lo > hi {
				lo, hi = hi, lo
			}
			ang := lo + t*(hi-lo)
			tmpRig.SetAngleDeg(p.ID, ang)
		}

		meshes := BuildArticulatedMeshes(m, tmpRig)
		bboxes := make([]math3d.BBox3, len(meshes))
		for i, am := range meshes {
			bboxes[i] = meshBBox(am.Mesh)
		}

		for i := 0; i < len(meshes); i++ {
			for j := i + 1; j < len(meshes); j++ {
				ma, mb := meshes[i], meshes[j]
				if ma.PartID == mb.PartID {
					continue
				}
				// Control surfaces mounted on the same parent wing as a swing-wing
				// move rigidly with that wing and do not constitute a clash.
				pa, pb := partByID[ma.PartID], partByID[mb.PartID]
				if pa.ParentCompID != "" && pa.ParentCompID == pb.ParentCompID &&
					(pa.Kind == KindSwingWing || pb.Kind == KindSwingWing) {
					continue
				}

				ba, bb := bboxes[i], bboxes[j]
				if ba.IsEmpty() || bb.IsEmpty() || !ba.Intersects(bb) {
					continue
				}
				ox := math.Min(ba.Max.X, bb.Max.X) - math.Max(ba.Min.X, bb.Min.X)
				oy := math.Min(ba.Max.Y, bb.Max.Y) - math.Max(ba.Min.Y, bb.Min.Y)
				oz := math.Min(ba.Max.Z, bb.Max.Z) - math.Max(ba.Min.Z, bb.Min.Z)
				pen := math.Min(ox, math.Min(oy, oz))
				if pen <= 1e-3 {
					continue
				}

				idA, idB := ma.PartID, mb.PartID
				if idA > idB {
					idA, idB = idB, idA
				}
				key := pairKey{idA, idB}
				if prev, exists := worst[key]; !exists || pen > prev.PenetrationM {
					loc := math3d.Vec3{
						X: 0.5 * (math.Max(ba.Min.X, bb.Min.X) + math.Min(ba.Max.X, bb.Max.X)),
						Y: 0.5 * (math.Max(ba.Min.Y, bb.Min.Y) + math.Min(ba.Max.Y, bb.Max.Y)),
						Z: 0.5 * (math.Max(ba.Min.Z, bb.Min.Z) + math.Min(ba.Max.Z, bb.Max.Z)),
					}
					sev := "warning"
					if pen >= 0.025 {
						sev = "critical"
					}
					worst[key] = ClashReport{
						PartA:        idA,
						PartB:        idB,
						TravelFrac:   t,
						PenetrationM: pen,
						LocationCAD:  loc,
						Severity:     sev,
						Message:      fmt.Sprintf("swept interference between %s and %s at travel=%.2f (penetration %.3fm)", idA, idB, t, pen),
					}
				}
			}
		}
	}

	out := make([]ClashReport, 0, len(worst))
	for _, rep := range worst {
		out = append(out, rep)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].PartA != out[j].PartA {
			return out[i].PartA < out[j].PartA
		}
		return out[i].PartB < out[j].PartB
	})
	return out
}

// ComputePhysicsDeltas evaluates exact, monotonic aerodynamic, stealth RCS, and
// thrust-vectoring moment increments for the live RigState on aircraft model m.
func ComputePhysicsDeltas(m *model.AircraftModel, rig *RigState) PhysicsDeltas {
	var d PhysicsDeltas
	if rig == nil {
		return d
	}

	// Compute total engine thrust and moment reference X for TVC moment calculation.
	totalThrustN := 0.0
	mrcX := 5.0
	if m != nil {
		mrcX = m.Ref.MRCCAD.X
		for _, pr := range m.Propulsion {
			if !isFinite(pr.MaxThrustN) || pr.MaxThrustN <= 0 {
				continue
			}
			cnt := pr.Count
			if cnt <= 0 {
				cnt = 1
			}
			totalThrustN += float64(cnt) * pr.MaxThrustN
		}
	}
	if totalThrustN <= 0 || !isFinite(totalThrustN) {
		totalThrustN = 80000.0
	}

	for _, p := range rig.Parts {
		angDeg := sanitizePartAngleDeg(p, rig.EffectiveAngleDeg(p))
		absDeg := math.Abs(angDeg)
		posDeg := math.Max(0, angDeg)
		deploy := clamp01(rig.DeployFraction(p))

		switch p.Kind {
		case KindLandingGear:
			// Deployed gear adds substantial parasite drag and RCS return.
			mult := 1.0
			if p.Symmetric {
				mult = 1.6
			}
			d.DeltaCD0 += 0.014 * mult * deploy
			d.DeltaRCSdB += 5.5 * mult * deploy

		case KindFlap:
			// Trailing-edge flaps increase CL_max and parasite drag monotonically.
			d.DeltaCD0 += 0.0012 * posDeg
			d.DeltaCLMax += 0.022 * posDeg
			d.DeltaRCSdB += 0.06 * posDeg

		case KindSlat:
			// Leading-edge slats boost CL_max with modest drag penalty.
			d.DeltaCD0 += 0.0004 * posDeg
			d.DeltaCLMax += 0.014 * posDeg
			d.DeltaRCSdB += 0.04 * posDeg

		case KindSpeedbrake:
			// Speedbrake adds pure pressure drag monotonically.
			d.DeltaCD0 += 0.0014 * posDeg
			d.DeltaRCSdB += 0.12 * posDeg

		case KindWeaponsBayDoor:
			// Open internal weapons bay doors cause major RCS cavity spike + drag.
			d.DeltaCD0 += 0.00025 * posDeg
			d.DeltaRCSdB += 0.22 * posDeg

		case KindCanopy:
			// Open canopy increases drag and cockpit cavity RCS.
			d.DeltaCD0 += 0.00030 * posDeg
			d.DeltaRCSdB += 0.08 * posDeg

		case KindTVCNozzle:
			// Thrust-vectoring pitching moment: M = T * sin(delta) * armX.
			armX := math.Abs(p.HingeOrigin.X - mrcX)
			if armX < 0.5 {
				armX = 5.0
			}
			d.TVCPitchMomentNm += totalThrustN * math.Sin(angDeg*deg2Rad) * armX
			d.DeltaCD0 += 0.00010 * absDeg

		case KindAileron, KindElevator, KindElevon, KindFlaperon, KindRudder:
			// Small trim/deflection drag and edge-diffraction RCS increment.
			d.DeltaCD0 += 0.00015 * absDeg
			d.DeltaRCSdB += 0.05 * absDeg
		}
	}

	return d
}

// --- Internal Geometry Helpers ---

type interpWingStation struct {
	LE         math3d.Vec3
	TE         math3d.Vec3
	Chord      float64
	ThickRatio float64
	UpDir      math3d.Vec3
}

func interpolateWingStation(ew *component.EvaluatedWing, eta float64) interpWingStation {
	eta = clamp01(eta)
	sts := ew.Stations
	if len(sts) == 0 {
		return interpWingStation{
			LE: math3d.Vec3{}, TE: math3d.Vec3{X: 1}, Chord: 1, ThickRatio: 0.10, UpDir: math3d.Vec3{Z: 1},
		}
	}
	if len(sts) == 1 {
		s := sts[0]
		tc := 0.10
		if s.Airfoil != nil && s.Airfoil.ThicknessRatio > 0 {
			tc = s.Airfoil.ThicknessRatio
		}
		return interpWingStation{LE: s.LE, TE: s.TE, Chord: s.Chord, ThickRatio: tc, UpDir: math3d.Vec3{Z: 1}}
	}

	yStart := sts[0].SpanY
	yEnd := sts[len(sts)-1].SpanY
	targetY := yStart + eta*(yEnd-yStart)

	idx := len(sts) - 2
	for i := 0; i < len(sts)-1; i++ {
		if (targetY >= sts[i].SpanY && targetY <= sts[i+1].SpanY) ||
			(targetY <= sts[i].SpanY && targetY >= sts[i+1].SpanY) {
			idx = i
			break
		}
	}
	s0, s1 := sts[idx], sts[idx+1]
	dy := s1.SpanY - s0.SpanY
	t := 0.0
	if math.Abs(dy) > 1e-12 {
		t = clamp01((targetY - s0.SpanY) / dy)
	}
	le := s0.LE.Lerp(s1.LE, t)
	te := s0.TE.Lerp(s1.TE, t)
	chord := s0.Chord + t*(s1.Chord-s0.Chord)
	tc0, tc1 := 0.10, 0.10
	if s0.Airfoil != nil && s0.Airfoil.ThicknessRatio > 0 {
		tc0 = s0.Airfoil.ThicknessRatio
	}
	if s1.Airfoil != nil && s1.Airfoil.ThicknessRatio > 0 {
		tc1 = s1.Airfoil.ThicknessRatio
	}
	tc := tc0 + t*(tc1-tc0)

	cDir := te.Sub(le).Normalized()
	sDir := s1.LE.Sub(s0.LE).Normalized()
	upDir := cDir.Cross(sDir).Normalized()
	if upDir.NormSq() == 0 {
		upDir = math3d.Vec3{Z: 1}
	}

	return interpWingStation{
		LE:         le,
		TE:         te,
		Chord:      chord,
		ThickRatio: tc,
		UpDir:      upDir,
	}
}

func clonePanelMesh(pm *mesh.PanelMesh) *mesh.PanelMesh {
	nf := len(pm.Faces)
	out := &mesh.PanelMesh{
		Vertices:    make([]math3d.Vec3, len(pm.Vertices)),
		Faces:       make([][4]uint32, nf),
		FaceIsTri:   make([]bool, max(nf, len(pm.FaceIsTri))),
		Normals:     make([]math3d.Vec3, max(nf, len(pm.Normals))),
		Areas:       make([]float64, max(nf, len(pm.Areas))),
		TEEdges:     make([]mesh.Edge, len(pm.TEEdges)),
		ComponentID: make([]uint32, len(pm.ComponentID)),
		SurfaceID:   make([]uint32, len(pm.SurfaceID)),
	}
	copy(out.Vertices, pm.Vertices)
	copy(out.Faces, pm.Faces)
	copy(out.FaceIsTri, pm.FaceIsTri)
	copy(out.Normals, pm.Normals)
	copy(out.Areas, pm.Areas)
	copy(out.TEEdges, pm.TEEdges)
	copy(out.ComponentID, pm.ComponentID)
	copy(out.SurfaceID, pm.SurfaceID)
	return out
}

func recomputeFaceNormalsAndAreas(pm *mesh.PanelMesh) {
	nv := uint32(len(pm.Vertices))
	for i, f := range pm.Faces {
		if i >= len(pm.FaceIsTri) || i >= len(pm.Areas) || i >= len(pm.Normals) {
			break
		}
		if f[0] >= nv || f[1] >= nv || f[2] >= nv {
			pm.Areas[i] = 0
			pm.Normals[i] = math3d.Vec3{}
			continue
		}
		if pm.FaceIsTri[i] {
			p0, p1, p2 := pm.Vertices[f[0]], pm.Vertices[f[1]], pm.Vertices[f[2]]
			c := p1.Sub(p0).Cross(p2.Sub(p0))
			pm.Areas[i] = 0.5 * c.Norm()
			pm.Normals[i] = c.Normalized()
		} else {
			if f[3] >= nv {
				pm.Areas[i] = 0
				pm.Normals[i] = math3d.Vec3{}
				continue
			}
			p0, p1, p2, p3 := pm.Vertices[f[0]], pm.Vertices[f[1]], pm.Vertices[f[2]], pm.Vertices[f[3]]
			c := p2.Sub(p0).Cross(p3.Sub(p1))
			pm.Areas[i] = 0.5 * c.Norm()
			pm.Normals[i] = c.Normalized()
		}
	}
}

func meshBBox(pm *mesh.PanelMesh) math3d.BBox3 {
	bb := math3d.EmptyBBox3()
	if pm == nil {
		return bb
	}
	for _, v := range pm.Vertices {
		bb.Expand(v)
	}
	return bb
}

func posOr(v, fallback float64) float64 {
	if v > 1e-6 && !math.IsNaN(v) && !math.IsInf(v, 0) {
		return v
	}
	return fallback
}
