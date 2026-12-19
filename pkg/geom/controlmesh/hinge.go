// Package controlmesh implements 3D swept and dihedral hinge-axis Rodrigues
// kinematics (with pre-rotation Fowler chord/track translation) and exact
// OBB + triangle-mesh clearance and collision detection for aircraft control
// surfaces against neighbor surfaces and fuselage/airframe OML meshes.
package controlmesh

import (
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

const degToRad = math.Pi / 180.0

// SurfaceKind identifies the articulated control-surface family.
type SurfaceKind string

const (
	SurfaceFlap     SurfaceKind = "flap"
	SurfaceSlat     SurfaceKind = "slat"
	SurfaceAileron  SurfaceKind = "aileron"
	SurfaceElevator SurfaceKind = "elevator"
	SurfaceRudder   SurfaceKind = "rudder"
	SurfaceSpoiler  SurfaceKind = "spoiler"
)

// AllSurfaceKinds returns all supported 3D control-surface kinds.
func AllSurfaceKinds() []SurfaceKind {
	return []SurfaceKind{
		SurfaceFlap,
		SurfaceSlat,
		SurfaceAileron,
		SurfaceElevator,
		SurfaceRudder,
		SurfaceSpoiler,
	}
}

// IsValid reports whether k is one of the supported control-surface kinds.
func (k SurfaceKind) IsValid() bool {
	switch k {
	case SurfaceFlap, SurfaceSlat, SurfaceAileron, SurfaceElevator, SurfaceRudder, SurfaceSpoiler:
		return true
	default:
		return false
	}
}

// IsLeadingEdge reports whether k articulates from the wing leading edge.
func (k SurfaceKind) IsLeadingEdge() bool {
	return k == SurfaceSlat
}

// Label returns a human-readable UI label for k.
func (k SurfaceKind) Label() string {
	switch k {
	case SurfaceFlap:
		return "Trailing-Edge Flap"
	case SurfaceSlat:
		return "Leading-Edge Slat"
	case SurfaceAileron:
		return "Aileron"
	case SurfaceElevator:
		return "Elevator"
	case SurfaceRudder:
		return "Rudder"
	case SurfaceSpoiler:
		return "Spoiler"
	default:
		return string(k)
	}
}

// SurfaceSide tags starboard (+Y), port (-Y), or centerline surfaces.
type SurfaceSide string

const (
	SideRight  SurfaceSide = "right"
	SideLeft   SurfaceSide = "left"
	SideCenter SurfaceSide = "center"
)

// HingeTransform represents a two-stage rigid 3D articulation in CAD coordinates
// (+X aft, +Y starboard, +Z up, SI meters):
//  1. Pre-rotation Fowler translation along the local chord/track vector.
//  2. Right-hand-rule 3D Rodrigues rotation about the swept + dihedral hinge line
//     (TranslatedHingeRoot -> TranslatedHingeTip).
type HingeTransform struct {
	HingeRoot           math3d.Vec3 // Neutral inboard hinge pivot [m]
	HingeTip            math3d.Vec3 // Neutral outboard hinge pivot [m]
	HingeAxis           math3d.Vec3 // Unit root-to-tip hinge axis vector
	Translation         math3d.Vec3 // Pre-rotation Fowler translation vector [m]
	TranslatedHingeRoot math3d.Vec3 // HingeRoot + Translation [m]
	TranslatedHingeTip  math3d.Vec3 // HingeTip + Translation [m]
	RotationRad         float64     // Signed Rodrigues rotation angle about HingeAxis [rad]
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

//syubil:no_nan
func clamp(v, lo, hi float64) float64 {
	if math.IsNaN(v) {
		return lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// ApplyPoint applies pre-rotation Fowler translation followed by 3D Rodrigues
// rotation about (TranslatedHingeRoot, HingeAxis).
func (xf HingeTransform) ApplyPoint(p math3d.Vec3) math3d.Vec3 {
	p1 := p.Add(xf.Translation)
	k := xf.HingeAxis.Normalized()
	if k.NormSq() == 0 || math.Abs(xf.RotationRad) == 0 {
		return p1
	}
	v := p1.Sub(xf.TranslatedHingeRoot)
	sinA, cosA := math.Sincos(xf.RotationRad)
	rot := v.Scale(cosA).
		Add(k.Cross(v).Scale(sinA)).
		Add(k.Scale(k.Dot(v) * (1.0 - cosA)))
	return xf.TranslatedHingeRoot.Add(rot)
}

// ApplyDirection rotates a direction or unit normal vector about HingeAxis.
func (xf HingeTransform) ApplyDirection(dir math3d.Vec3) math3d.Vec3 {
	k := xf.HingeAxis.Normalized()
	if k.NormSq() == 0 || math.Abs(xf.RotationRad) == 0 {
		return dir
	}
	sinA, cosA := math.Sincos(xf.RotationRad)
	return dir.Scale(cosA).
		Add(k.Cross(dir).Scale(sinA)).
		Add(k.Scale(k.Dot(dir) * (1.0 - cosA)))
}

// ApplyMesh returns a deep-copied PanelMesh transformed by xf with updated face
// normals and areas.
func (xf HingeTransform) ApplyMesh(pm *mesh.PanelMesh) (*mesh.PanelMesh, error) {
	if pm == nil {
		return nil, errors.New("controlmesh: nil PanelMesh")
	}
	if !xf.HingeRoot.IsFinite() || !xf.HingeTip.IsFinite() || !xf.Translation.IsFinite() || !isFinite(xf.RotationRad) {
		return nil, errors.New("controlmesh: non-finite HingeTransform")
	}
	nv := len(pm.Vertices)
	nf := len(pm.Faces)
	out := &mesh.PanelMesh{
		Vertices:    make([]math3d.Vec3, nv),
		Faces:       make([][4]uint32, nf),
		FaceIsTri:   make([]bool, len(pm.FaceIsTri)),
		Normals:     make([]math3d.Vec3, nf),
		Areas:       make([]float64, nf),
		TEEdges:     make([]mesh.Edge, len(pm.TEEdges)),
		ComponentID: make([]uint32, len(pm.ComponentID)),
		SurfaceID:   make([]uint32, len(pm.SurfaceID)),
	}
	k := xf.HingeAxis.Normalized()
	hasRot := k.NormSq() != 0 && math.Abs(xf.RotationRad) != 0
	var sinA, cosA, oneMinusCos float64
	if hasRot {
		sinA, cosA = math.Sincos(xf.RotationRad)
		oneMinusCos = 1.0 - cosA
	}
	for i, v := range pm.Vertices {
		if !v.IsFinite() {
			return nil, fmt.Errorf("controlmesh: non-finite mesh vertex at index %d", i)
		}
		p1 := v.Add(xf.Translation)
		if !hasRot {
			out.Vertices[i] = p1
			continue
		}
		dv := p1.Sub(xf.TranslatedHingeRoot)
		rot := dv.Scale(cosA).
			Add(k.Cross(dv).Scale(sinA)).
			Add(k.Scale(k.Dot(dv) * oneMinusCos))
		out.Vertices[i] = xf.TranslatedHingeRoot.Add(rot)
	}
	copy(out.Faces, pm.Faces)
	copy(out.FaceIsTri, pm.FaceIsTri)
	copy(out.TEEdges, pm.TEEdges)
	copy(out.ComponentID, pm.ComponentID)
	copy(out.SurfaceID, pm.SurfaceID)

	for i, f := range out.Faces {
		if i >= len(out.FaceIsTri) {
			break
		}
		if f[0] >= uint32(nv) || f[1] >= uint32(nv) || f[2] >= uint32(nv) {
			continue
		}
		if out.FaceIsTri[i] {
			p0, p1, p2 := out.Vertices[f[0]], out.Vertices[f[1]], out.Vertices[f[2]]
			c := p1.Sub(p0).Cross(p2.Sub(p0))
			out.Areas[i] = 0.5 * c.Norm()
			out.Normals[i] = c.Normalized()
		} else if f[3] < uint32(nv) {
			p0, p1, p2, p3 := out.Vertices[f[0]], out.Vertices[f[1]], out.Vertices[f[2]], out.Vertices[f[3]]
			c := p2.Sub(p0).Cross(p3.Sub(p1))
			out.Areas[i] = 0.5 * c.Norm()
			out.Normals[i] = c.Normalized()
		}
	}
	return out, nil
}

// ComputeHingeTransform constructs a validated 3D swept + dihedral hinge transform
// with pre-rotation Fowler/slat chord-plane translation.
//
// Aerodynamic deflection sign conventions (independent of wing side, sweep, or dihedral):
//   - SurfaceFlap, SurfaceAileron, SurfaceElevator: +deflectionDeg deflects TE toward -upDir (down).
//   - SurfaceSlat: +deflectionDeg droops LE toward -upDir (down) after forward translation.
//   - SurfaceSpoiler: +deflectionDeg raises TE toward +upDir (up into airstream).
//   - SurfaceRudder: +deflectionDeg deflects TE toward port (-Y in CAD frame; or -upDir fallback).
func ComputeHingeTransform(
	hingeRoot, hingeTip, chordDir, upDir math3d.Vec3,
	kind SurfaceKind,
	deflectionDeg, fowlerExtensionM, trackDroopDeg float64,
) (HingeTransform, error) {
	if !kind.IsValid() {
		return HingeTransform{}, fmt.Errorf("controlmesh: invalid SurfaceKind %q", kind)
	}
	if !hingeRoot.IsFinite() || !hingeTip.IsFinite() || !chordDir.IsFinite() || !upDir.IsFinite() {
		return HingeTransform{}, errors.New("controlmesh: non-finite hinge or basis vector")
	}
	if !isFinite(deflectionDeg) || !isFinite(fowlerExtensionM) || !isFinite(trackDroopDeg) {
		return HingeTransform{}, errors.New("controlmesh: non-finite deflection or Fowler extension")
	}
	if math.Abs(deflectionDeg) > 120.0 {
		return HingeTransform{}, fmt.Errorf("controlmesh: deflectionDeg %g exceeds [-120, 120]", deflectionDeg)
	}
	if fowlerExtensionM < 0 || fowlerExtensionM > 5.0 {
		return HingeTransform{}, fmt.Errorf("controlmesh: fowlerExtensionM %g must lie in [0, 5.0]", fowlerExtensionM)
	}
	if trackDroopDeg < -35.0 || trackDroopDeg > 45.0 {
		return HingeTransform{}, fmt.Errorf("controlmesh: trackDroopDeg %g must lie in [-35, 45]", trackDroopDeg)
	}

	axisVec := hingeTip.Sub(hingeRoot)
	if axisVec.Norm() < 1e-6 {
		return HingeTransform{}, errors.New("controlmesh: degenerate zero-length hinge axis (HingeRoot == HingeTip)")
	}
	axis := axisVec.Normalized()

	cUnit := chordDir.Normalized()
	if cUnit.NormSq() == 0 {
		cUnit = math3d.Vec3{X: 1}
	}
	uUnit := upDir.Normalized()
	if uUnit.NormSq() == 0 {
		uUnit = axis.Cross(cUnit).Neg().Normalized()
		if uUnit.NormSq() == 0 {
			uUnit = math3d.Vec3{Z: 1}
		}
	}

	// Pre-rotation Fowler / slat track translation vector in local (chordDir, upDir) plane.
	var translation math3d.Vec3
	if fowlerExtensionM > 0 {
		droopRad := trackDroopDeg * degToRad
		sinD, cosD := math.Sincos(droopRad)
		if kind == SurfaceSlat {
			// Slats extend forward (-cUnit) and optionally droop (-uUnit).
			trackDir := cUnit.Scale(-cosD).Add(uUnit.Scale(-sinD)).Normalized()
			translation = trackDir.Scale(fowlerExtensionM)
		} else {
			// Fowler / slotted TE flaps extend aft (+cUnit) and optionally droop (-uUnit).
			trackDir := cUnit.Scale(cosD).Add(uUnit.Scale(-sinD)).Normalized()
			translation = trackDir.Scale(fowlerExtensionM)
		}
	}

	// Determine geometric right-hand-rule rotation sign so +deflectionDeg produces the
	// canonical physical surface displacement regardless of port/starboard axis direction.
	leverDir := cUnit // TE points lie +cUnit from hinge
	targetMove := uUnit.Neg()
	switch kind {
	case SurfaceSlat:
		leverDir = cUnit.Neg() // LE points lie -cUnit from hinge
		targetMove = uUnit.Neg()
	case SurfaceSpoiler:
		leverDir = cUnit
		targetMove = uUnit
	case SurfaceRudder:
		leverDir = cUnit
		// Standard aerodynamic rudder +delta_r moves TE left (-Y in CAD frame).
		portDir := math3d.Vec3{Y: -1}
		if math.Abs(axis.Cross(leverDir).Dot(portDir)) > 1e-3 {
			targetMove = portDir
		}
	}

	rhTangent := axis.Cross(leverDir)
	rotSign := 1.0
	if rhTangent.Dot(targetMove) < 0 {
		rotSign = -1.0
	}
	rotRad := rotSign * deflectionDeg * degToRad

	return HingeTransform{
		HingeRoot:           hingeRoot,
		HingeTip:            hingeTip,
		HingeAxis:           axis,
		Translation:         translation,
		TranslatedHingeRoot: hingeRoot.Add(translation),
		TranslatedHingeTip:  hingeTip.Add(translation),
		RotationRad:         rotRad,
	}, nil
}

// ControlSurfaceSpec3D defines a parametric wing-mounted control surface for 3D
// mesh generation, hinge transformation, and clearance collision preview.
type ControlSurfaceSpec3D struct {
	ID                   string
	Name                 string
	Kind                 SurfaceKind
	Side                 SurfaceSide // Defaults to SideRight when empty
	EtaIn                float64     // Inboard span station fraction [0, 1)
	EtaOut               float64     // Outboard span station fraction (EtaIn, 1]
	ChordRatio           float64     // Control surface chord fraction cf/c in (0.04, 0.65]
	HingeFracIn          float64     // Optional explicit inboard chordwise hinge fraction [0, 1]
	HingeFracOut         float64     // Optional explicit outboard chordwise hinge fraction [0, 1]
	DeflectionDeg        float64     // Deflection [deg]
	FowlerExtensionM     float64     // Explicit track translation [m] (overrides FowlerExtensionRatio when > 0)
	FowlerExtensionRatio float64     // Chord-fraction extension Delta_c / c in [0, 0.55]
	TrackDroopDeg        float64     // Optional Fowler/slat track droop angle [deg]
}

// DeflectedSurface bundles the neutral mesh, deflected 3D mesh, exact swept+dihedral
// hinge transform, and tighter local-frame OBB for clearance checks.
type DeflectedSurface struct {
	ID            string
	Name          string
	Kind          SurfaceKind
	Side          SurfaceSide
	ParentID      string
	NeutralMesh   *mesh.PanelMesh
	DeflectedMesh *mesh.PanelMesh
	Transform     HingeTransform
	ChordDir      math3d.Vec3
	UpDir         math3d.Vec3
	MeanChordM    float64
	OBB           OBB3
}

type wingStationSample struct {
	le         math3d.Vec3
	te         math3d.Vec3
	chord      float64
	thickRatio float64
	chordDir   math3d.Vec3
	upDir      math3d.Vec3
}

func sampleEvaluatedWingStation(ew *component.EvaluatedWing, eta float64) wingStationSample {
	sts := ew.Stations
	n := len(sts)
	y0 := sts[0].SpanY
	y1 := sts[n-1].SpanY
	targetY := y0 + clamp(eta, 0, 1)*(y1-y0)

	idx := 0
	for i := 0; i < n-1; i++ {
		if targetY >= sts[i].SpanY && targetY <= sts[i+1].SpanY {
			idx = i
			break
		}
		if i == n-2 {
			idx = n - 2
		}
	}
	sA, sB := sts[idx], sts[idx+1]
	t := 0.0
	if dy := sB.SpanY - sA.SpanY; math.Abs(dy) > 1e-9 {
		t = clamp((targetY-sA.SpanY)/dy, 0, 1)
	}
	le := sA.LE.Lerp(sB.LE, t)
	te := sA.TE.Lerp(sB.TE, t)
	chord := sA.Chord + t*(sB.Chord-sA.Chord)
	if chord < 1e-4 {
		chord = math.Max(1e-4, te.Sub(le).Norm())
	}
	cDir := te.Sub(le).Normalized()
	if cDir.NormSq() == 0 {
		cDir = math3d.Vec3{X: 1}
	}

	// Derive local span tangent using exact 3D station positions (handles 89-90 deg vertical fins cleanly).
	spanVec := sB.LE.Sub(sA.LE)
	if spanVec.NormSq() < 1e-12 {
		spanVec = math3d.Vec3{Y: 1}
	}
	// Starboard (+Y) wing: spanVec x (-chord) = (+Y) x (-X) = +Z (upDir)!
	// Equivalently chordDir x spanVec: (+X) x (+Y) = +Z!
	upDir := cDir.Cross(spanVec).Normalized()
	if upDir.NormSq() == 0 {
		upDir = math3d.Vec3{Z: 1}
	}

	thick := 0.12
	if sA.Airfoil != nil && sA.Airfoil.ThicknessRatio > 0 {
		tB := sA.Airfoil.ThicknessRatio
		if sB.Airfoil != nil && sB.Airfoil.ThicknessRatio > 0 {
			tB = sB.Airfoil.ThicknessRatio
		}
		thick = sA.Airfoil.ThicknessRatio + t*(tB-sA.Airfoil.ThicknessRatio)
	}
	return wingStationSample{
		le:         le,
		te:         te,
		chord:      chord,
		thickRatio: clamp(thick, 0.03, 0.35),
		chordDir:   cDir,
		upDir:      upDir,
	}
}

func mirrorPointY(p math3d.Vec3) math3d.Vec3 {
	return math3d.Vec3{X: p.X, Y: -p.Y, Z: p.Z}
}

// BuildWingControlSurface builds a watertight 3D control-surface mesh from an
// EvaluatedWing, applies pre-rotation Fowler translation and swept+dihedral 3D
// Rodrigues rotation, and computes its oriented bounding box.
func BuildWingControlSurface(
	ew *component.EvaluatedWing,
	spec ControlSurfaceSpec3D,
	compID uint32,
) (*DeflectedSurface, error) {
	if ew == nil || len(ew.Stations) < 2 {
		return nil, errors.New("controlmesh: EvaluatedWing requires at least 2 stations")
	}
	if !spec.Kind.IsValid() {
		return nil, fmt.Errorf("controlmesh: invalid SurfaceKind %q", spec.Kind)
	}
	if !isFinite(spec.EtaIn) || !isFinite(spec.EtaOut) || spec.EtaIn < 0 || spec.EtaOut > 1.0 || spec.EtaOut <= spec.EtaIn+1e-4 {
		return nil, fmt.Errorf("controlmesh: surface %q invalid span stations [%g, %g]", spec.ID, spec.EtaIn, spec.EtaOut)
	}
	if !isFinite(spec.ChordRatio) || spec.ChordRatio <= 0.03 || spec.ChordRatio > 0.65 {
		return nil, fmt.Errorf("controlmesh: surface %q ChordRatio %g must lie in (0.03, 0.65]", spec.ID, spec.ChordRatio)
	}
	if !isFinite(spec.DeflectionDeg) || !isFinite(spec.FowlerExtensionM) || !isFinite(spec.FowlerExtensionRatio) || !isFinite(spec.TrackDroopDeg) {
		return nil, fmt.Errorf("controlmesh: surface %q has non-finite deflection or Fowler parameter", spec.ID)
	}
	if spec.FowlerExtensionM < 0 || spec.FowlerExtensionRatio < 0 || spec.FowlerExtensionRatio > 0.60 {
		return nil, fmt.Errorf("controlmesh: surface %q invalid Fowler extension", spec.ID)
	}

	side := spec.Side
	if side == "" {
		side = SideRight
	}
	if side != SideRight && side != SideLeft && side != SideCenter {
		return nil, fmt.Errorf("controlmesh: invalid SurfaceSide %q", side)
	}

	hFracIn := spec.HingeFracIn
	hFracOut := spec.HingeFracOut
	if !isFinite(hFracIn) || !isFinite(hFracOut) {
		return nil, fmt.Errorf("controlmesh: surface %q has non-finite hinge fraction", spec.ID)
	}
	defaultHinge := 1.0 - spec.ChordRatio
	switch spec.Kind {
	case SurfaceSlat:
		defaultHinge = spec.ChordRatio
	case SurfaceSpoiler:
		defaultHinge = 1.0 - spec.ChordRatio - 0.12
		if defaultHinge < 0.25 {
			defaultHinge = 0.55
		}
	}
	if hFracIn <= 0 || hFracIn >= 1.0 {
		hFracIn = defaultHinge
	}
	if hFracOut <= 0 || hFracOut >= 1.0 {
		hFracOut = defaultHinge
	}

	const nSpanRings = 5
	etas := make([]float64, nSpanRings)
	samples := make([]wingStationSample, nSpanRings)
	for i := 0; i < nSpanRings; i++ {
		f := float64(i) / float64(nSpanRings-1)
		etas[i] = spec.EtaIn + f*(spec.EtaOut-spec.EtaIn)
		st := sampleEvaluatedWingStation(ew, etas[i])
		if side == SideLeft {
			st.le = mirrorPointY(st.le)
			st.te = mirrorPointY(st.te)
			st.chordDir = mirrorPointY(st.chordDir)
			st.upDir = mirrorPointY(st.upDir)
		}
		samples[i] = st
	}

	stIn := samples[0]
	stMid := samples[nSpanRings/2]
	stOut := samples[nSpanRings-1]
	meanChord := 0.5 * (stIn.chord + stOut.chord)

	hRoot := stIn.le.Lerp(stIn.te, hFracIn)
	hTip := stOut.le.Lerp(stOut.te, hFracOut)

	rings := make([][]math3d.Vec3, nSpanRings)
	for i, st := range samples {
		f := float64(i) / float64(nSpanRings-1)
		hf := hFracIn + f*(hFracOut-hFracIn)
		rings[i] = buildControlSectionRing(st, spec.Kind, spec.ChordRatio, hf)
	}
	neutral := mesh.BuildClosedLoftMesh(rings, compID, 0)

	extM := spec.FowlerExtensionM
	if extM == 0 && spec.FowlerExtensionRatio > 0 {
		extM = spec.FowlerExtensionRatio * meanChord
	}

	// Adjust elevator sign on forward canards so +DeflectionDeg remains TE down cleanly.
	deflDeg := spec.DeflectionDeg
	if strings.EqualFold(ew.Spec.Role, "canard") && spec.Kind == SurfaceElevator {
		// ComputeHingeTransform already maps +deflectionDeg -> TE toward -upDir (TE down).
	}

	xf, err := ComputeHingeTransform(
		hRoot, hTip, stMid.chordDir, stMid.upDir,
		spec.Kind, deflDeg, extM, spec.TrackDroopDeg,
	)
	if err != nil {
		return nil, err
	}
	deflected, err := xf.ApplyMesh(neutral)
	if err != nil {
		return nil, err
	}

	deflectedChordDir := xf.ApplyDirection(stMid.chordDir)
	obb := ComputeMeshOBB(deflected, xf.HingeAxis, deflectedChordDir)

	id := spec.ID
	if id == "" {
		id = fmt.Sprintf("%s_%s_%s", ew.Spec.ID, spec.Kind, side)
	}
	name := spec.Name
	if name == "" {
		name = fmt.Sprintf("%s (%s)", spec.Kind.Label(), side)
	}

	return &DeflectedSurface{
		ID:            id,
		Name:          name,
		Kind:          spec.Kind,
		Side:          side,
		ParentID:      ew.Spec.ID,
		NeutralMesh:   neutral,
		DeflectedMesh: deflected,
		Transform:     xf,
		ChordDir:      deflectedChordDir,
		UpDir:         xf.ApplyDirection(stMid.upDir),
		MeanChordM:    meanChord,
		OBB:           obb,
	}, nil
}

// BuildWingControlPair constructs starboard (right) and port (left) deflected
// control surfaces on a symmetric wing with independent left/right deflections.
func BuildWingControlPair(
	ew *component.EvaluatedWing,
	baseSpec ControlSurfaceSpec3D,
	leftDeflectDeg, rightDeflectDeg float64,
	baseCompID uint32,
) ([]*DeflectedSurface, error) {
	if ew == nil {
		return nil, errors.New("controlmesh: nil EvaluatedWing")
	}
	rSpec := baseSpec
	rSpec.Side = SideRight
	rSpec.DeflectionDeg = rightDeflectDeg
	if rSpec.ID != "" {
		rSpec.ID = baseSpec.ID + "_right"
	}
	rightSurf, err := BuildWingControlSurface(ew, rSpec, baseCompID)
	if err != nil {
		return nil, err
	}
	if !ew.Spec.Symmetric {
		return []*DeflectedSurface{rightSurf}, nil
	}

	lSpec := baseSpec
	lSpec.Side = SideLeft
	lSpec.DeflectionDeg = leftDeflectDeg
	if lSpec.ID != "" {
		lSpec.ID = baseSpec.ID + "_left"
	}
	leftSurf, err := BuildWingControlSurface(ew, lSpec, baseCompID+1)
	if err != nil {
		return nil, err
	}
	return []*DeflectedSurface{rightSurf, leftSurf}, nil
}

func buildControlSectionRing(st wingStationSample, kind SurfaceKind, chordRatio, hingeFrac float64) []math3d.Vec3 {
	cLen := math.Max(1e-3, st.chord)
	thick := math.Max(0.012, st.thickRatio*cLen)

	type pt2 struct{ u, v float64 }
	var (
		xStart  float64
		segLen  float64
		profile []pt2
	)
	switch kind {
	case SurfaceSlat:
		xStart = 0.0
		segLen = math.Max(0.02, hingeFrac*cLen)
		profile = []pt2{
			{0.00, 0.00},
			{0.14, 0.35},
			{0.45, 0.48},
			{0.82, 0.50},
			{1.00, 0.44},
			{1.00, -0.44},
			{0.82, -0.50},
			{0.45, -0.48},
			{0.14, -0.35},
		}
	case SurfaceSpoiler:
		// Thin upper-surface spoiler panel flush with upper airfoil contour.
		xStart = hingeFrac
		segLen = math.Max(0.02, chordRatio*cLen)
		profile = []pt2{
			{0.00, 0.38},
			{0.05, 0.48},
			{1.00, 0.44},
			{1.00, 0.32},
			{0.05, 0.34},
		}
	default:
		xStart = hingeFrac
		segLen = math.Max(0.02, (1.0-hingeFrac)*cLen)
		profile = []pt2{
			{0.00, 0.00},
			{0.08, 0.40},
			{0.26, 0.46},
			{0.62, 0.29},
			{1.00, 0.06},
			{1.00, -0.06},
			{0.62, -0.29},
			{0.26, -0.46},
			{0.08, -0.40},
		}
	}

	base := st.le.Add(st.chordDir.Scale(xStart * cLen))
	ring := make([]math3d.Vec3, len(profile))
	for i, pt := range profile {
		ring[i] = base.Add(st.chordDir.Scale(pt.u * segLen)).Add(st.upDir.Scale(pt.v * thick))
	}
	return ring
}
