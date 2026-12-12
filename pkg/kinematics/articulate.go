package kinematics

import (
	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"math"
	"strings"
)

// RotatePointRodrigues rotates point p about the axis passing through origin in
// direction axis by angleRad (radians, right-hand rule) using Rodrigues' formula.
func RotatePointRodrigues(p, origin, axis math3d.Vec3, angleRad float64) math3d.Vec3 {
	u := axis.Normalized()
	if u.NormSq() == 0 || math.Abs(angleRad) == 0 {
		return p
	}
	r := p.Sub(origin)
	s, c := math.Sincos(angleRad)
	// r' = r*cos(theta) + (u x r)*sin(theta) + u*(u.r)*(1 - cos(theta))
	rot := r.Scale(c).
		Add(u.Cross(r).Scale(s)).
		Add(u.Scale(u.Dot(r) * (1.0 - c)))
	return origin.Add(rot)
}

// RotateMeshRodrigues returns a new PanelMesh rotated about (origin, axis) by angleRad.
func RotateMeshRodrigues(pm *mesh.PanelMesh, origin, axis math3d.Vec3, angleRad float64) *mesh.PanelMesh {
	if pm == nil {
		return &mesh.PanelMesh{}
	}
	out := clonePanelMesh(pm)
	if axis.NormSq() == 0 || math.Abs(angleRad) == 0 {
		return out
	}
	u := axis.Normalized()
	s, c := math.Sincos(angleRad)
	oneMinusC := 1.0 - c
	for i, p := range out.Vertices {
		r := p.Sub(origin)
		rot := r.Scale(c).
			Add(u.Cross(r).Scale(s)).
			Add(u.Scale(u.Dot(r) * oneMinusC))
		out.Vertices[i] = origin.Add(rot)
	}
	recomputeFaceNormalsAndAreas(out)
	return out
}

// MirrorMeshY reflects a PanelMesh across the Y=0 symmetry plane (Y -> -Y) and
// flips face winding so outward CCW normals, IsWatertight(), and Volume() > 0 are preserved.
func MirrorMeshY(pm *mesh.PanelMesh) *mesh.PanelMesh {
	if pm == nil {
		return &mesh.PanelMesh{}
	}
	out := clonePanelMesh(pm)
	for i, p := range out.Vertices {
		out.Vertices[i] = math3d.Vec3{X: p.X, Y: -p.Y, Z: p.Z}
	}
	for i, f := range out.Faces {
		if out.FaceIsTri[i] {
			out.Faces[i] = [4]uint32{f[0], f[2], f[1], f[1]}
		} else {
			out.Faces[i] = [4]uint32{f[0], f[3], f[2], f[1]}
		}
	}
	recomputeFaceNormalsAndAreas(out)
	return out
}

// BuildArticulatedMeshes generates watertight 3D articulated geometry for every
// moving part in rig at its current live deflection/phase.
func BuildArticulatedMeshes(m *model.AircraftModel, rig *RigState) []ArticulatedMesh {
	if rig == nil || len(rig.Parts) == 0 {
		return nil
	}

	wingMap := make(map[string]*component.EvaluatedWing)
	if m != nil {
		for _, ws := range m.Geometry.Wings {
			if ew, err := component.EvaluateWing(ws, 25); err == nil {
				wingMap[ws.ID] = ew
			}
		}
	}

	out := make([]ArticulatedMesh, 0, len(rig.Parts)*2)
	for idx, p := range rig.Parts {
		compID := uint32(1000 + idx)
		angDeg := rig.EffectiveAngleDeg(p)
		angRad := angDeg * deg2Rad

		switch p.Kind {
		case KindAileron, KindElevator, KindElevon, KindFlaperon, KindRudder, KindFlap, KindSlat:
			ew := wingMap[p.ParentCompID]
			if ew != nil {
				out = append(out, buildWingControlMeshes(p, ew, angRad, compID)...)
			} else {
				out = append(out, buildFallbackPanelMeshes(p, angRad, compID)...)
			}

		case KindSpeedbrake:
			if ew := wingMap[p.ParentCompID]; ew != nil {
				out = append(out, buildWingControlMeshes(p, ew, angRad, compID)...)
			} else {
				out = append(out, buildSpeedbrakeMeshes(p, angRad, compID)...)
			}

		case KindLandingGear:
			out = append(out, buildLandingGearMeshes(p, angRad, compID)...)

		case KindWeaponsBayDoor:
			out = append(out, buildWeaponsBayDoorMeshes(p, angRad, compID)...)

		case KindCanopy:
			if !modelHasExplicitCanopy(m) || math.Abs(angRad) >= 1e-4 {
				out = append(out, buildCanopyMeshes(p, angRad, compID)...)
			}

		case KindTVCNozzle:
			if !modelHasOpenAftShroud(m) || math.Abs(angRad) >= 1e-4 {
				out = append(out, buildTVCNozzleMeshes(p, angRad, compID)...)
			}

		case KindSwingWing:
			out = append(out, buildSwingWingMeshes(p, angRad, compID)...)

		case KindPropRotor:
			out = append(out, buildPropRotorMeshes(p, rig.AnimationPhase+angRad, compID)...)
		}
	}
	return out
}

func modelHasExplicitCanopy(m *model.AircraftModel) bool {
	if m == nil {
		return false
	}
	for _, f := range m.Geometry.Fuselages {
		if f.IsCanopy() {
			return true
		}
	}
	return false
}

func modelHasOpenAftShroud(m *model.AircraftModel) bool {
	if m == nil {
		return false
	}
	for _, f := range m.Geometry.Fuselages {
		if f.OpenAft {
			return true
		}
	}
	return false
}

// buildWingControlMeshes builds a watertight tapered airfoil-section wedge along
// the parent wing's trailing edge (or leading edge for slats) rotated about its hinge.
func buildWingControlMeshes(p MovingPart, ew *component.EvaluatedWing, angRad float64, compID uint32) []ArticulatedMesh {
	etaIn := clamp01(p.SpanStartFrac)
	etaOut := clamp01(p.SpanEndFrac)
	if etaOut <= etaIn+0.01 {
		etaIn, etaOut = 0.15, 0.85
	}
	chordFrac := clampRange(p.ChordFrac, 0.10, 0.65)
	if chordFrac == 0 {
		chordFrac = 0.25
	}

	stIn := interpolateWingStation(ew, etaIn)
	stMid := interpolateWingStation(ew, 0.5*(etaIn+etaOut))
	stOut := interpolateWingStation(ew, etaOut)

	isSlat := p.Kind == KindSlat
	hingeFrac := 1.0 - chordFrac
	if isSlat {
		hingeFrac = chordFrac
	}

	hIn := stIn.LE.Lerp(stIn.TE, hingeFrac)
	hOut := stOut.LE.Lerp(stOut.TE, hingeFrac)
	hingeAxis := hOut.Sub(hIn).Normalized()
	if hingeAxis.NormSq() == 0 {
		hingeAxis = p.HingeAxis.Normalized()
		if hingeAxis.NormSq() == 0 {
			hingeAxis = math3d.Vec3{Y: 1}
		}
	}

	buildStationRing := func(st interpWingStation) []math3d.Vec3 {
		cVec := st.TE.Sub(st.LE)
		cLen := cVec.Norm()
		if cLen < 1e-4 {
			cLen = 1.0
		}
		cDir := cVec.Scale(1.0 / cLen)
		upDir := st.UpDir
		thick := math.Max(0.014, st.ThickRatio*cLen)

		// 10-point closed airfoil-wedge cross-section loop.
		var xStart, xEnd float64
		if isSlat {
			xStart = 0.0
			xEnd = chordFrac
		} else {
			xStart = 1.0 - chordFrac
			xEnd = 1.0
		}
		segLen := math.Max(0.04, (xEnd-xStart)*cLen)

		// Parametric loop around section: upper surface front->back, then lower surface back->front.
		type pt2 struct{ u, v float64 }
		var profile []pt2
		if isSlat {
			// Rounded leading-edge cuff
			profile = []pt2{
				{0.00, 0.00},
				{0.15, 0.36},
				{0.45, 0.48},
				{0.80, 0.50},
				{1.00, 0.46},
				{1.00, -0.46},
				{0.80, -0.50},
				{0.45, -0.48},
				{0.15, -0.36},
			}
		} else {
			// Rounded hinge nose tapering to crisp trailing edge
			profile = []pt2{
				{0.00, 0.00},
				{0.08, 0.40},
				{0.25, 0.46},
				{0.60, 0.30},
				{1.00, 0.08},
				{1.00, -0.08},
				{0.60, -0.30},
				{0.25, -0.46},
				{0.08, -0.40},
			}
		}

		ring := make([]math3d.Vec3, len(profile))
		basePt := st.LE.Add(cDir.Scale(xStart * cLen))
		for i, pt := range profile {
			ring[i] = basePt.Add(cDir.Scale(pt.u * segLen)).Add(upDir.Scale(pt.v * thick))
		}
		return ring
	}

	rings := [][]math3d.Vec3{
		buildStationRing(stIn),
		buildStationRing(stMid),
		buildStationRing(stOut),
	}
	baseMesh := mesh.BuildClosedLoftMesh(rings, compID, 0)

	// Rotate right side using aerodynamic right-hand-rule deflection signs in CAD (+X aft, +Y right, +Z up).
	rotAngle := wingControlRotAngle(p, ew, angRad)
	rightMesh := RotateMeshRodrigues(baseMesh, hIn, hingeAxis, rotAngle)

	side := "center"
	if p.Symmetric {
		side = "right"
	}
	res := []ArticulatedMesh{{
		PartID:   p.ID,
		PartName: p.Name,
		Kind:     p.Kind,
		Role:     p.Kind.DefaultRole(),
		Side:     side,
		Mesh:     rightMesh,
	}}

	if p.Symmetric {
		var leftMesh *mesh.PanelMesh
		if p.AntiSym {
			// Differential roll: left surface deflects opposite right surface before mirroring.
			leftPreMirror := RotateMeshRodrigues(baseMesh, hIn, hingeAxis, -rotAngle)
			leftMesh = MirrorMeshY(leftPreMirror)
		} else {
			leftMesh = MirrorMeshY(rightMesh)
		}
		res = append(res, ArticulatedMesh{
			PartID:   p.ID,
			PartName: p.Name,
			Kind:     p.Kind,
			Role:     p.Kind.DefaultRole(),
			Side:     "left",
			Mesh:     leftMesh,
		})
	}
	return res
}

// buildSpeedbrakeMeshes builds a fuselage-mounted chamfered speedbrake panel.
func buildSpeedbrakeMeshes(p MovingPart, angRad float64, compID uint32) []ArticulatedMesh {
	L := posOr(p.Dimensions[0], 1.2)
	W := posOr(p.Dimensions[1], 0.7)
	T := posOr(p.Dimensions[2], 0.05)

	// Panel extends from HingeOrigin.X to HingeOrigin.X + L along +X, width W along Y, thickness T along +Z.
	rings := make([][]math3d.Vec3, 3)
	xs := []float64{0, 0.5 * L, L}
	ws := []float64{0.5 * W, 0.48 * W, 0.40 * W}
	for i := 0; i < 3; i++ {
		x := p.HingeOrigin.X + xs[i]
		hw := ws[i]
		y0 := p.HingeOrigin.Y
		z0 := p.HingeOrigin.Z
		rings[i] = []math3d.Vec3{
			{X: x, Y: y0 - hw, Z: z0},
			{X: x, Y: y0 + hw, Z: z0},
			{X: x, Y: y0 + 0.9*hw, Z: z0 + T},
			{X: x, Y: y0 - 0.9*hw, Z: z0 + T},
		}
	}
	base := mesh.BuildClosedLoftMesh(rings, compID, 0)
	axis := p.HingeAxis.Normalized()
	if axis.NormSq() == 0 {
		axis = math3d.Vec3{Y: 1}
	}
	// Negative angle about +Y lifts aft (+X) edge upward (+Z).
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

// buildFallbackPanelMeshes creates a generic articulated box/wedge panel when no parent wing is found.
func buildFallbackPanelMeshes(p MovingPart, angRad float64, compID uint32) []ArticulatedMesh {
	span := posOr(p.Dimensions[0], 1.5)
	chord := posOr(p.Dimensions[1], 0.4)
	thick := posOr(p.Dimensions[2], 0.05)

	rings := make([][]math3d.Vec3, 2)
	for i, dy := range []float64{0, span} {
		o := p.HingeOrigin.Add(math3d.Vec3{Y: dy})
		rings[i] = []math3d.Vec3{
			{X: o.X, Y: o.Y, Z: o.Z + 0.5*thick},
			{X: o.X + chord, Y: o.Y, Z: o.Z + 0.15*thick},
			{X: o.X + chord, Y: o.Y, Z: o.Z - 0.15*thick},
			{X: o.X, Y: o.Y, Z: o.Z - 0.5*thick},
		}
	}
	base := mesh.BuildClosedLoftMesh(rings, compID, 0)
	axis := p.HingeAxis.Normalized()
	if axis.NormSq() == 0 {
		axis = math3d.Vec3{Y: 1}
	}
	rotAngle := wingControlRotAngle(p, nil, angRad)
	rot := RotateMeshRodrigues(base, p.HingeOrigin, axis, rotAngle)
	side := "center"
	if p.Symmetric {
		side = "right"
	}
	out := []ArticulatedMesh{{
		PartID:   p.ID,
		PartName: p.Name,
		Kind:     p.Kind,
		Role:     p.Kind.DefaultRole(),
		Side:     side,
		Mesh:     rot,
	}}
	if p.Symmetric {
		var leftMesh *mesh.PanelMesh
		if p.AntiSym {
			leftPreMirror := RotateMeshRodrigues(base, p.HingeOrigin, axis, -rotAngle)
			leftMesh = MirrorMeshY(leftPreMirror)
		} else {
			leftMesh = MirrorMeshY(rot)
		}
		out = append(out, ArticulatedMesh{
			PartID:   p.ID,
			PartName: p.Name,
			Kind:     p.Kind,
			Role:     p.Kind.DefaultRole(),
			Side:     "left",
			Mesh:     leftMesh,
		})
	}
	return out
}

// wingControlRotAngle maps a positive aerodynamic command angle (radians) to the
// right-hand-rule Rodrigues rotation about the starboard hinge axis in Aperture CAD
// (+X aft, +Y right/starboard, +Z up).
//
// For horizontal wings (hingeAxis ≈ +Y) and aft trailing-edge points (r ≈ +X):
// (+Y) x (+X) = -Z (down).
//   - Flaps (+): TE moves -Z (down) => +angRad.
//   - Slats (+, r ≈ -X): (+Y) x (-X) = +Z, so LE droops -Z (down) => -angRad.
//   - Ailerons / Flaperons / Elevons (+ roll right / pitch up): starboard TE moves +Z (up) => -angRad.
//   - Aft Elevators (+ pitch up): TE moves +Z (up) => -angRad; forward canards move TE -Z (down) => +angRad.
//   - Rudders (+ yaw right, hingeAxis ≈ +Z or canted +Y/+Z): (+Z) x (+X) = +Y (right) => +angRad.
//   - Wing Speedbrakes / Spoilers (+): TE pops +Z (up) => -angRad.
func wingControlRotAngle(p MovingPart, ew *component.EvaluatedWing, angRad float64) float64 {
	switch p.Kind {
	case KindSlat, KindAileron, KindFlaperon, KindElevon, KindSpeedbrake:
		return -angRad
	case KindElevator:
		isCanard := (ew != nil && strings.EqualFold(ew.Spec.Role, "canard")) ||
			strings.Contains(strings.ToLower(p.ID+" "+p.Name), "canard")
		if isCanard {
			return angRad
		}
		return -angRad
	default:
		return angRad
	}
}

// buildLandingGearMeshes builds a telescopic cylindrical oleo strut, wheel/tire
// cylinder, and retracting gear bay door, rotating smoothly from 0 deg (deployed) to 90 deg (retracted).
func buildLandingGearMeshes(p MovingPart, angRad float64, compID uint32) []ArticulatedMesh {
	strutLen := posOr(p.Dimensions[0], 1.1)
	wheelR := posOr(p.Dimensions[1], 0.28)
	tireW := posOr(p.Dimensions[2], 0.18)

	outerR := clampRange(0.065*strutLen, 0.035, 0.16)
	innerR := 0.68 * outerR

	// 1. Telescopic oleo strut extending along -Z from HingeOrigin.
	const nCirc = 12
	zLevels := []struct {
		z float64
		r float64
	}{
		{0.0, outerR * 1.15},
		{-0.52 * strutLen, outerR},
		{-0.56 * strutLen, innerR},
		{-strutLen, innerR * 0.92},
	}
	strutRings := make([][]math3d.Vec3, len(zLevels))
	for i, lv := range zLevels {
		ring := make([]math3d.Vec3, nCirc)
		for j := 0; j < nCirc; j++ {
			th := 2.0 * math.Pi * float64(j) / float64(nCirc)
			ring[j] = math3d.Vec3{
				X: p.HingeOrigin.X + lv.r*math.Cos(th),
				Y: p.HingeOrigin.Y + lv.r*math.Sin(th),
				Z: p.HingeOrigin.Z + lv.z,
			}
		}
		strutRings[i] = ring
	}
	strutBase := mesh.BuildClosedLoftMesh(strutRings, compID, 0)

	// 2. Rounded-profile wheel/tire cylinder at bottom of strut, axle along Y.
	wheelCenter := math3d.Vec3{
		X: p.HingeOrigin.X,
		Y: p.HingeOrigin.Y,
		Z: p.HingeOrigin.Z - strutLen,
	}
	const nWheel = 16
	tireStations := []struct {
		dy float64
		r  float64
	}{
		{-0.50 * tireW, 0.72 * wheelR},
		{-0.32 * tireW, 0.96 * wheelR},
		{0.0, wheelR},
		{0.32 * tireW, 0.96 * wheelR},
		{0.50 * tireW, 0.72 * wheelR},
	}
	tireRings := make([][]math3d.Vec3, len(tireStations))
	for i, ts := range tireStations {
		ring := make([]math3d.Vec3, nWheel)
		for j := 0; j < nWheel; j++ {
			th := 2.0 * math.Pi * float64(j) / float64(nWheel)
			ring[j] = math3d.Vec3{
				X: wheelCenter.X + ts.r*math.Cos(th),
				Y: wheelCenter.Y + ts.dy,
				Z: wheelCenter.Z + ts.r*math.Sin(th),
			}
		}
		tireRings[i] = ring
	}
	tireBase := mesh.BuildClosedLoftMesh(tireRings, compID, 1)

	axis := p.HingeAxis.Normalized()
	if axis.NormSq() == 0 {
		axis = math3d.Vec3{Y: 1}
	}
	// Rotate strut + tire from 0 deg (deployed down) toward 90 deg (retracted flush).
	strutRot := RotateMeshRodrigues(strutBase, p.HingeOrigin, axis, angRad)
	tireRot := RotateMeshRodrigues(tireBase, p.HingeOrigin, axis, angRad)

	// 3. Retracting gear bay door positioned alongside the gear hinge.
	// Door opens to ~85 deg when gear is deployed (0 deg), closes flush at 90 deg retracted.
	doorLen := clampRange(0.75*strutLen, 0.45, 2.2)
	doorW := clampRange(1.3*wheelR, 0.25, 0.95)
	doorT := clampRange(0.04*doorW, 0.015, 0.05)
	doorHinge := math3d.Vec3{
		X: p.HingeOrigin.X - 0.25*doorLen,
		Y: p.HingeOrigin.Y + 0.55*doorW,
		Z: p.HingeOrigin.Z - 0.02,
	}
	doorRings := make([][]math3d.Vec3, 2)
	for i, dx := range []float64{0, doorLen} {
		x := doorHinge.X + dx
		doorRings[i] = []math3d.Vec3{
			{X: x, Y: doorHinge.Y, Z: doorHinge.Z},
			{X: x, Y: doorHinge.Y - doorW, Z: doorHinge.Z},
			{X: x, Y: doorHinge.Y - doorW, Z: doorHinge.Z - doorT},
			{X: x, Y: doorHinge.Y, Z: doorHinge.Z - doorT},
		}
	}
	doorBase := mesh.BuildClosedLoftMesh(doorRings, compID, 2)
	// When gear angRad == 0 (deployed), door open = 85 deg; when angRad == pi/2 (retracted), door open = 0 deg.
	doorOpenRad := math.Max(0, (85.0*deg2Rad)*(1.0-angRad/(0.5*math.Pi)))
	doorRot := RotateMeshRodrigues(doorBase, doorHinge, math3d.Vec3{X: 1}, doorOpenRad)

	side := "center"
	if p.Symmetric {
		side = "right"
	}
	out := []ArticulatedMesh{
		{PartID: p.ID, PartName: p.Name + " Strut", Kind: p.Kind, Role: "landing_gear", Side: side, Mesh: strutRot},
		{PartID: p.ID, PartName: p.Name + " Tire", Kind: p.Kind, Role: "tire", Side: side, Mesh: tireRot},
		{PartID: p.ID, PartName: p.Name + " Bay Door", Kind: p.Kind, Role: "bay_door", Side: side, Mesh: doorRot},
	}

	if p.Symmetric {
		out = append(out,
			ArticulatedMesh{PartID: p.ID, PartName: p.Name + " Strut", Kind: p.Kind, Role: "landing_gear", Side: "left", Mesh: MirrorMeshY(strutRot)},
			ArticulatedMesh{PartID: p.ID, PartName: p.Name + " Tire", Kind: p.Kind, Role: "tire", Side: "left", Mesh: MirrorMeshY(tireRot)},
			ArticulatedMesh{PartID: p.ID, PartName: p.Name + " Bay Door", Kind: p.Kind, Role: "bay_door", Side: "left", Mesh: MirrorMeshY(doorRot)},
		)
	}
	return out
}

// buildWeaponsBayDoorMeshes builds sawtooth-edged stealth weapons bay doors swinging open 0..95 deg.
func buildWeaponsBayDoorMeshes(p MovingPart, angRad float64, compID uint32) []ArticulatedMesh {
	L := posOr(p.Dimensions[0], 3.0)
	W := posOr(p.Dimensions[1], 0.65)
	T := posOr(p.Dimensions[2], 0.035)

	// 7 axial rings with radar-scattering sawtooth modulation along the inner seam.
	const nRings = 7
	rings := make([][]math3d.Vec3, nRings)
	for i := 0; i < nRings; i++ {
		frac := float64(i) / float64(nRings-1)
		x := p.HingeOrigin.X + frac*L
		// Alternating sawtooth modulation on inner edge
		tooth := 0.0
		if i > 0 && i < nRings-1 {
			if i%2 == 1 {
				tooth = 0.12 * W
			} else {
				tooth = -0.08 * W
			}
		}
		yHinge := p.HingeOrigin.Y
		yInner := yHinge - W + tooth
		zTop := p.HingeOrigin.Z
		zBot := zTop - T
		rings[i] = []math3d.Vec3{
			{X: x, Y: yHinge, Z: zTop},
			{X: x, Y: yInner, Z: zTop},
			{X: x, Y: yInner, Z: zBot},
			{X: x, Y: yHinge, Z: zBot},
		}
	}
	base := mesh.BuildClosedLoftMesh(rings, compID, 0)
	axis := p.HingeAxis.Normalized()
	if axis.NormSq() == 0 {
		axis = math3d.Vec3{X: 1}
	}
	// Positive angle about +X swings inner edge (-Y from hinge) downward (-Z)!
	// Check: (1,0,0) x (0,-1,0) = (0,0,-1) => downward open!
	rot := RotateMeshRodrigues(base, p.HingeOrigin, axis, angRad)

	side := "center"
	if p.Symmetric {
		side = "right"
	}
	out := []ArticulatedMesh{{
		PartID:   p.ID,
		PartName: p.Name,
		Kind:     p.Kind,
		Role:     "bay_door",
		Side:     side,
		Mesh:     rot,
	}}
	if p.Symmetric {
		out = append(out, ArticulatedMesh{
			PartID:   p.ID,
			PartName: p.Name,
			Kind:     p.Kind,
			Role:     "bay_door",
			Side:     "left",
			Mesh:     MirrorMeshY(rot),
		})
	}
	return out
}
