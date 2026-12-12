package scene

import (
	"fmt"
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// ArticulatedSurface holds an independent, watertight 3D control-surface mesh
// exported at 0 deg neutral along with its exact 3D swept hinge axis for
// smooth rigid-body animation (local GPU or Blender Cycles / Colab video).
type ArticulatedSurface struct {
	Name        string      `json:"name"`
	WingID      string      `json:"wing_id"`
	WingRole    string      `json:"wing_role"`
	Kind        string      `json:"kind"` // flap|slat|aileron|elevator|rudder|ruddervator|canard
	Side        float64     `json:"side"` // +1 starboard, -1 port
	IsLE        bool        `json:"is_le"`
	HingeOrigin math3d.Vec3 `json:"hinge_origin"`
	HingeAxis   math3d.Vec3 `json:"hinge_axis"` // Unit axis: +deg Rodrigues rotation moves TE in -N (or LE droop when IsLE)
	CompID      uint32      `json:"comp_id"`
	Mesh        *MeshBuffer `json:"-"`

	ctrlKind controlSurfaceKind
}

// SignedRotationDeg returns the right-hand Rodrigues rotation angle (degrees)
// around HingeAxis corresponding to defl.
func (s ArticulatedSurface) SignedRotationDeg(defl ControlDeflections) float64 {
	deg := resolveSurfaceDeflectionDeg(s.ctrlKind, defl, s.Side)
	if s.IsLE {
		return -deg
	}
	return deg
}

// ArticulatedAircraftRig separates an aircraft's static OML airframe from its
// independently hinged 3D aerodynamic control surfaces so animation renderers
// can articulate every flap, slat, aileron, elevator, and ruddervator smoothly
// about its exact 3D swept hinge line without remeshing per frame.
type ArticulatedAircraftRig struct {
	Static    *MeshBuffer
	Surfaces  []ArticulatedSurface
	CompNames map[uint32]string
	BBox      math3d.BBox3
}

func controlKindString(k controlSurfaceKind) string {
	switch k {
	case ctrlFlap:
		return "flap"
	case ctrlSlat:
		return "slat"
	case ctrlAileron:
		return "aileron"
	case ctrlElevator:
		return "elevator"
	case ctrlRudder:
		return "rudder"
	case ctrlRuddervator:
		return "ruddervator"
	case ctrlCanard:
		return "canard"
	default:
		return "control"
	}
}

func sanitizeRigIdent(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return "wing"
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	return b.String()
}

// evalHingeLine computes the exact 3D swept hinge origin and unit axis for cs.
// Axis orientation is chosen so right-hand rotation by +theta moves +X_aft
// toward -N_up (matching appendControlSurfaceBody's airfoil-plane convention).
func evalHingeLine(anchors []wingSectionAnchor, cs resolvedControlSurface) (origin, axis math3d.Vec3) {
	st0 := evalWingStationAtS(anchors, cs.sMoveStart)
	st1 := evalWingStationAtS(anchors, cs.sMoveEnd)
	uProbe := []float64{cs.uHinge}
	zu0, zl0 := evalStationAirfoil(anchors, st0, uProbe)
	zu1, zl1 := evalStationAirfoil(anchors, st1, uProbe)

	n0 := 0.5 * (zu0[0] + zl0[0])
	n1 := 0.5 * (zu1[0] + zl1[0])
	h0 := math3d.Vec3{
		X: st0.xs + cs.uHinge*st0.chord,
		Y: st0.ys + st0.ny*n0,
		Z: st0.zs + st0.nz*n0,
	}
	h1 := math3d.Vec3{
		X: st1.xs + cs.uHinge*st1.chord,
		Y: st1.ys + st1.ny*n1,
		Z: st1.zs + st1.nz*n1,
	}

	rawAxis := h1.Sub(h0)
	if rawAxis.Norm() < 1e-6 {
		rawAxis = math3d.Vec3{X: 0, Y: 1, Z: 0}
	}
	axis = rawAxis.Normalized()

	// Orient axis so axis x (+X) aligns with -N_up (i.e. dot(axis, N_up x +X) > 0).
	nUp := math3d.Vec3{
		X: 0,
		Y: 0.5 * (st0.ny + st1.ny),
		Z: 0.5 * (st0.nz + st1.nz),
	}
	if nUp.Norm() < 1e-6 {
		nUp = math3d.Vec3{X: 0, Y: 0, Z: 1}
	}
	refAxis := nUp.Cross(math3d.Vec3{X: 1, Y: 0, Z: 0})
	if axis.Dot(refAxis) < 0 {
		axis = axis.Scale(-1)
	}
	return h0, axis
}

// BuildArticulatedAircraftRig constructs the static airframe mesh and separate
// neutral-pose articulated control-surface meshes with exact 3D hinge axes.
func BuildArticulatedAircraftRig(m *model.AircraftModel) *ArticulatedAircraftRig {
	if m == nil {
		return &ArticulatedAircraftRig{
			Static:    &MeshBuffer{BBox: math3d.EmptyBBox3()},
			Surfaces:  []ArticulatedSurface{},
			CompNames: map[uint32]string{},
			BBox:      math3d.EmptyBBox3(),
		}
	}

	estTris := estimatePreviewMeshTriangles(m)
	staticMB := &MeshBuffer{
		RevisionID:  string(m.Revision),
		Positions:   make([]float32, 0, estTris*9),
		Normals:     make([]float32, 0, estTris*9),
		Indices:     make([]uint32, 0, estTris*3),
		ComponentID: make([]uint32, 0, estTris),
		PanelID:     make([]uint32, 0, estTris),
		BBox:        math3d.EmptyBBox3(),
	}
	surfaces := make([]ArticulatedSurface, 0, 12)
	compID := uint32(1)
	panelID := uint32(1)

	for _, f := range m.Geometry.Fuselages {
		startTri := staticMB.TriangleCount()
		appendFuselage(staticMB, f, compID, &panelID)
		if f.RotationDeg.X != 0 || f.RotationDeg.Y != 0 || f.RotationDeg.Z != 0 {
			pivot := f.OriginCAD
			if len(f.Sections) >= 2 {
				cx := 0.5 * (f.Sections[0].StationX + f.Sections[len(f.Sections)-1].StationX)
				cz := 0.5 * (f.Sections[0].CenterZ + f.Sections[len(f.Sections)-1].CenterZ)
				pivot = math3d.Vec3{X: f.OriginCAD.X + cx, Y: f.OriginCAD.Y, Z: f.OriginCAD.Z + cz}
			}
			rotateMeshRangeAbout(staticMB, startTri, staticMB.TriangleCount(), pivot, f.RotationDeg, false)
		}
		compID++
	}

	zeroDefl := ControlDeflections{}
	for _, w := range m.Geometry.Wings {
		startTri := staticMB.TriangleCount()
		startSurf := len(surfaces)

		appendWingWithControlsCore(
			staticMB,
			w,
			compID,
			&panelID,
			zeroDefl,
			func(
				ws model.WingSpec,
				anchors []wingSectionAnchor,
				cs resolvedControlSurface,
				sign float64,
				cID uint32,
				pID *uint32,
			) {
				surfMB := &MeshBuffer{
					RevisionID: string(m.Revision),
					BBox:       math3d.EmptyBBox3(),
				}
				csNeutral := cs
				csNeutral.deflectDeg = 0
				appendControlSurfaceBody(surfMB, anchors, csNeutral, sign, cID, pID)
				if surfMB.TriangleCount() == 0 {
					return
				}
				surfMB.ComputeBBox()
				surfMB.ComputeSmoothNormals(defaultSmoothCreaseAngleDeg)

				origin, axis := evalHingeLine(anchors, csNeutral)
				sideLabel := "stbd"
				if sign < 0 {
					sideLabel = "port"
				}
				kindStr := controlKindString(cs.kind)
				name := fmt.Sprintf("ctrl_%02d_%s_%s_%s", len(surfaces), sanitizeRigIdent(ws.ID), sideLabel, kindStr)
				surfaces = append(surfaces, ArticulatedSurface{
					Name:        name,
					WingID:      ws.ID,
					WingRole:    ws.Role,
					Kind:        kindStr,
					Side:        sign,
					IsLE:        cs.isLE,
					HingeOrigin: origin,
					HingeAxis:   axis,
					CompID:      cID,
					Mesh:        surfMB,
					ctrlKind:    cs.kind,
				})
			},
		)

		if w.RotationDeg.X != 0 || w.RotationDeg.Y != 0 || w.RotationDeg.Z != 0 {
			rotateMeshRangeAbout(staticMB, startTri, staticMB.TriangleCount(), w.OriginCAD, w.RotationDeg, w.Symmetric)
			for i := startSurf; i < len(surfaces); i++ {
				rot := w.RotationDeg
				if w.Symmetric && surfaces[i].Side < 0 {
					rot.X = -rot.X
					rot.Z = -rot.Z
				}
				rotateMeshRangeAbout(surfaces[i].Mesh, 0, surfaces[i].Mesh.TriangleCount(), w.OriginCAD, rot, false)
				surfaces[i].Mesh.ComputeBBox()
				surfaces[i].Mesh.ComputeSmoothNormals(defaultSmoothCreaseAngleDeg)
				surfaces[i].HingeOrigin = rotateVecEulerAbout(surfaces[i].HingeOrigin, w.OriginCAD, rot)
				surfaces[i].HingeAxis = rotateVecEulerAbout(surfaces[i].HingeAxis, math3d.Vec3{}, rot).Normalized()
			}
		}
		compID++
	}

	staticMB.ComputeBBox()
	staticMB.ComputeSmoothNormals(defaultSmoothCreaseAngleDeg)

	bbox := staticMB.BBox
	for _, s := range surfaces {
		if s.Mesh != nil && !s.Mesh.BBox.IsEmpty() {
			bbox.Expand(s.Mesh.BBox.Min)
			bbox.Expand(s.Mesh.BBox.Max)
		}
	}

	return &ArticulatedAircraftRig{
		Static:    staticMB,
		Surfaces:  surfaces,
		CompNames: BuildComponentNames(m),
		BBox:      bbox,
	}
}

func rotateVecEulerAbout(p, pivot, rotDeg math3d.Vec3) math3d.Vec3 {
	rx := rotDeg.X * math.Pi / 180.0
	ry := rotDeg.Y * math.Pi / 180.0
	rz := rotDeg.Z * math.Pi / 180.0
	sx, cx := math.Sincos(rx)
	sy, cy := math.Sincos(ry)
	sz, cz := math.Sincos(rz)

	v := p.Sub(pivot)
	// Z * Y * X rotation matching rotateMeshRangeAbout
	y1 := v.Y*cx - v.Z*sx
	z1 := v.Y*sx + v.Z*cx
	x1 := v.X

	x2 := x1*cy + z1*sy
	z2 := -x1*sy + z1*cy
	y2 := y1

	x3 := x2*cz - y2*sz
	y3 := x2*sz + y2*cz
	z3 := z2
	return math3d.Vec3{X: x3, Y: y3, Z: z3}.Add(pivot)
}

// RotatePointAroundHinge applies a right-hand Rodrigues rotation by angleDeg
// around (origin, axis) to point p.
func RotatePointAroundHinge(p, origin, axis math3d.Vec3, angleDeg float64) math3d.Vec3 {
	a := axis.Normalized()
	rad := angleDeg * math.Pi / 180.0
	s, c := math.Sincos(rad)
	v := p.Sub(origin)
	rot := v.Scale(c).Add(a.Cross(v).Scale(s)).Add(a.Scale(a.Dot(v) * (1.0 - c)))
	return origin.Add(rot)
}
