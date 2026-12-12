package kinematics

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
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
	nBlades := int(math.Round(p.Dimensions[2]))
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
			ang := p.MinAngleDeg + t*(p.MaxAngleDeg-p.MinAngleDeg)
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
			cnt := pr.Count
			if cnt <= 0 {
				cnt = 1
			}
			totalThrustN += float64(cnt) * pr.MaxThrustN
		}
	}
	if totalThrustN <= 0 {
		totalThrustN = 80000.0
	}

	for _, p := range rig.Parts {
		angDeg := rig.EffectiveAngleDeg(p)
		absDeg := math.Abs(angDeg)
		posDeg := math.Max(0, angDeg)
		deploy := rig.DeployFraction(p)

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
	out := &mesh.PanelMesh{
		Vertices:    make([]math3d.Vec3, len(pm.Vertices)),
		Faces:       make([][4]uint32, len(pm.Faces)),
		FaceIsTri:   make([]bool, len(pm.FaceIsTri)),
		Normals:     make([]math3d.Vec3, len(pm.Normals)),
		Areas:       make([]float64, len(pm.Areas)),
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
	for i, f := range pm.Faces {
		if pm.FaceIsTri[i] {
			p0, p1, p2 := pm.Vertices[f[0]], pm.Vertices[f[1]], pm.Vertices[f[2]]
			c := p1.Sub(p0).Cross(p2.Sub(p0))
			pm.Areas[i] = 0.5 * c.Norm()
			pm.Normals[i] = c.Normalized()
		} else {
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
