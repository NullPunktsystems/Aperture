// Package parenting implements OpenVSP-style hierarchical parent-child
// component attachment (U/W surface parenting, wingtip/end-station parenting,
// and relative offsets), deterministic topological transform propagation with
// cycle detection, and live 3D NODES snap-point generation.
package parenting

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

var (
	// ErrCycleDetected is returned when a parent-child attachment graph contains a cycle.
	ErrCycleDetected = errors.New("parenting: cycle detected in component hierarchy")
	// ErrMissingComponent is returned when an attachment references an unknown component ID.
	ErrMissingComponent = errors.New("parenting: referenced component not found in model")
	// ErrInvalidSpec is returned when an attachment specification has non-finite or out-of-range fields.
	ErrInvalidSpec = errors.New("parenting: invalid attachment specification")
)

// ComponentKind classifies a component participating in a parenting hierarchy.
type ComponentKind string

const (
	KindFuselage ComponentKind = "fuselage"
	KindWing     ComponentKind = "wing"
	KindNacelle  ComponentKind = "nacelle"
	KindHardware ComponentKind = "hardware"
)

// AttachMode selects how a child component's origin attaches to its parent.
type AttachMode string

const (
	AttachNone     AttachMode = "none"
	AttachAbsolute AttachMode = "absolute"
	AttachRelative AttachMode = "relative"
	AttachUV       AttachMode = "uv"
	AttachTip      AttachMode = "tip"
)

// RotationMode selects how a child component inherits parent orientation.
type RotationMode string

const (
	RotNone          RotationMode = "none"
	RotRelative      RotationMode = "relative"
	RotSurfaceNormal RotationMode = "surface_normal"
)

// AttachmentSpec binds ChildID to ParentID using OpenVSP-style U/W surface,
// tip, or relative attachment coordinates.
type AttachmentSpec struct {
	ChildID     string       `json:"child_id"`
	ParentID    string       `json:"parent_id"`
	Mode        AttachMode   `json:"mode"`
	RotMode     RotationMode `json:"rot_mode,omitempty"`
	U           float64      `json:"u"`                      // [0, 1] axial or spanwise parameter on parent
	W           float64      `json:"w"`                      // [0, 1] circumferential (0=top,+Y=0.25) or chordwise (0=LE,1=TE)
	Side        int          `json:"side,omitempty"`         // +1 starboard/default, -1 port mirror
	OffsetCAD   math3d.Vec3  `json:"offset_cad,omitempty"`   // Additional local/world offset (m)
	RotationDeg math3d.Vec3  `json:"rotation_deg,omitempty"` // Child local Euler XYZ rotation (deg)
}

// ResolvedTransform holds the deterministic world-space CAD transform of one component.
type ResolvedTransform struct {
	ComponentID string
	Kind        ComponentKind
	ParentID    string
	OriginCAD   math3d.Vec3
	RotationDeg math3d.Vec3
	AnchorWorld math3d.Vec3
	Basis       [3]math3d.Vec3 // Orthonormal local frame (X aft, Y right/tangent, Z up/normal)
	Depth       int
}

// ResolvedHierarchy contains the topologically sorted resolved transforms for an aircraft model.
type ResolvedHierarchy struct {
	Order      []string
	Transforms map[string]ResolvedTransform
}

// HierarchyGraph manages parent-child attachment validation and topological ordering.
type HierarchyGraph struct {
	byChild map[string]AttachmentSpec
}

// NewHierarchyGraph builds and validates a HierarchyGraph from attachment specs.
func NewHierarchyGraph(specs []AttachmentSpec) (*HierarchyGraph, error) {
	g := &HierarchyGraph{
		byChild: make(map[string]AttachmentSpec, len(specs)),
	}
	for i, s := range specs {
		if err := validateSpec(s); err != nil {
			return nil, fmt.Errorf("spec[%d] (%s -> %s): %w", i, s.ParentID, s.ChildID, err)
		}
		if s.Mode == AttachNone || s.ParentID == "" {
			continue
		}
		if _, dup := g.byChild[s.ChildID]; dup {
			return nil, fmt.Errorf("%w: duplicate attachment for child %q", ErrInvalidSpec, s.ChildID)
		}
		g.byChild[s.ChildID] = s
	}
	if err := g.Validate(); err != nil {
		return nil, err
	}
	return g, nil
}

func validateSpec(s AttachmentSpec) error {
	if strings.TrimSpace(s.ChildID) == "" {
		return fmt.Errorf("%w: empty child_id", ErrInvalidSpec)
	}
	if !isFinite(s.U) || !isFinite(s.W) ||
		!isFiniteVec3(s.OffsetCAD) || !isFiniteVec3(s.RotationDeg) {
		return fmt.Errorf("%w: non-finite attachment parameter", ErrInvalidSpec)
	}
	switch s.Mode {
	case "", AttachNone:
		return nil
	case AttachAbsolute, AttachRelative, AttachUV, AttachTip:
	default:
		return fmt.Errorf("%w: unknown attach mode %q", ErrInvalidSpec, s.Mode)
	}
	if strings.TrimSpace(s.ParentID) == "" && s.Mode != AttachAbsolute {
		return fmt.Errorf("%w: mode %q requires parent_id", ErrInvalidSpec, s.Mode)
	}
	if s.Mode == AttachUV && (s.U < 0 || s.U > 1 || s.W < 0 || s.W > 1) {
		return fmt.Errorf("%w: UV parameters must be in [0, 1] (got U=%g, W=%g)", ErrInvalidSpec, s.U, s.W)
	}
	if s.Mode == AttachTip && (s.W < 0 || s.W > 1) {
		return fmt.Errorf("%w: tip W chord fraction must be in [0, 1] (got W=%g)", ErrInvalidSpec, s.W)
	}
	return nil
}

// Validate checks the graph for self-parenting and multi-node cycles using 3-color DFS.
func (g *HierarchyGraph) Validate() error {
	if g == nil {
		return nil
	}
	const (
		unvisited = 0
		visiting  = 1
		visited   = 2
	)
	state := make(map[string]int, len(g.byChild))
	keys := make([]string, 0, len(g.byChild))
	for k := range g.byChild {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var path []string
	var dfs func(node string) error
	dfs = func(node string) error {
		state[node] = visiting
		path = append(path, node)
		if spec, ok := g.byChild[node]; ok && spec.ParentID != "" {
			parent := spec.ParentID
			if parent == node {
				return fmt.Errorf("%w: self-parenting on %q", ErrCycleDetected, node)
			}
			switch state[parent] {
			case visiting:
				return fmt.Errorf("%w: %s -> %s", ErrCycleDetected, strings.Join(path, " -> "), parent)
			case unvisited:
				if err := dfs(parent); err != nil {
					return err
				}
			}
		}
		path = path[:len(path)-1]
		state[node] = visited
		return nil
	}

	for _, id := range keys {
		if state[id] == unvisited {
			if err := dfs(id); err != nil {
				return err
			}
		}
	}
	return nil
}

// TopologicalOrder returns all provided componentIDs ordered so every parent
// precedes its children, breaking ties lexicographically.
func (g *HierarchyGraph) TopologicalOrder(componentIDs []string) ([]string, error) {
	if err := g.Validate(); err != nil {
		return nil, err
	}
	known := make(map[string]struct{}, len(componentIDs))
	unique := make([]string, 0, len(componentIDs))
	for _, id := range componentIDs {
		if _, ok := known[id]; !ok {
			known[id] = struct{}{}
			unique = append(unique, id)
		}
	}
	sort.Strings(unique)

	children := make(map[string][]string, len(unique))
	inDeg := make(map[string]int, len(unique))
	for _, id := range unique {
		inDeg[id] = 0
	}
	if g != nil {
		for _, id := range unique {
			spec, ok := g.byChild[id]
			if !ok || spec.ParentID == "" || spec.Mode == AttachNone || spec.Mode == AttachAbsolute {
				continue
			}
			if _, okParent := known[spec.ParentID]; !okParent {
				return nil, fmt.Errorf("%w: parent %q of child %q", ErrMissingComponent, spec.ParentID, id)
			}
			children[spec.ParentID] = append(children[spec.ParentID], id)
			inDeg[id]++
		}
	}
	for p := range children {
		sort.Strings(children[p])
	}

	ready := make([]string, 0, len(unique))
	for _, id := range unique {
		if inDeg[id] == 0 {
			ready = append(ready, id)
		}
	}
	order := make([]string, 0, len(unique))
	for len(ready) > 0 {
		cur := ready[0]
		ready = ready[1:]
		order = append(order, cur)
		for _, ch := range children[cur] {
			inDeg[ch]--
			if inDeg[ch] == 0 {
				ready = insertSorted(ready, ch)
			}
		}
	}
	if len(order) != len(unique) {
		return nil, ErrCycleDetected
	}
	return order, nil
}

func insertSorted(slice []string, val string) []string {
	idx := sort.SearchStrings(slice, val)
	slice = append(slice, "")
	copy(slice[idx+1:], slice[idx:])
	slice[idx] = val
	return slice
}

// ResolveModel evaluates deterministic parent-to-child transforms for all components
// in m without mutating m.
func ResolveModel(m *model.AircraftModel, attachments []AttachmentSpec) (*ResolvedHierarchy, error) {
	_, hier, err := ApplyToModel(m, attachments)
	return hier, err
}

// ApplyToModel clones m, resolves attachments in strict topological order, and
// applies the propagated OriginCAD and RotationDeg to every attached component.
func ApplyToModel(m *model.AircraftModel, attachments []AttachmentSpec) (*model.AircraftModel, *ResolvedHierarchy, error) {
	if m == nil {
		return nil, nil, fmt.Errorf("%w: nil AircraftModel", ErrInvalidSpec)
	}
	g, err := NewHierarchyGraph(attachments)
	if err != nil {
		return nil, nil, err
	}
	out, err := m.Clone()
	if err != nil {
		return nil, nil, err
	}

	type compRef struct {
		kind ComponentKind
		idx  int
	}
	refs := make(map[string]compRef, len(out.Geometry.Fuselages)+len(out.Geometry.Wings)+len(out.Geometry.Nacelles))
	ids := make([]string, 0, len(out.Geometry.Fuselages)+len(out.Geometry.Wings)+len(out.Geometry.Nacelles))
	for i, f := range out.Geometry.Fuselages {
		refs[f.ID] = compRef{kind: KindFuselage, idx: i}
		ids = append(ids, f.ID)
	}
	for i, w := range out.Geometry.Wings {
		refs[w.ID] = compRef{kind: KindWing, idx: i}
		ids = append(ids, w.ID)
	}
	for i, n := range out.Geometry.Nacelles {
		refs[n.ID] = compRef{kind: KindNacelle, idx: i}
		ids = append(ids, n.ID)
	}

	for childID, spec := range g.byChild {
		if _, ok := refs[childID]; !ok {
			return nil, nil, fmt.Errorf("%w: child %q", ErrMissingComponent, childID)
		}
		if spec.ParentID != "" {
			if _, ok := refs[spec.ParentID]; !ok {
				return nil, nil, fmt.Errorf("%w: parent %q", ErrMissingComponent, spec.ParentID)
			}
		}
	}

	order, err := g.TopologicalOrder(ids)
	if err != nil {
		return nil, nil, err
	}

	resolved := &ResolvedHierarchy{
		Order:      order,
		Transforms: make(map[string]ResolvedTransform, len(order)),
	}

	for _, id := range order {
		ref := refs[id]
		spec, hasAttach := g.byChild[id]

		var origOrigin, origRot math3d.Vec3
		switch ref.kind {
		case KindFuselage:
			origOrigin = out.Geometry.Fuselages[ref.idx].OriginCAD
			origRot = out.Geometry.Fuselages[ref.idx].RotationDeg
		case KindWing:
			origOrigin = out.Geometry.Wings[ref.idx].OriginCAD
			origRot = out.Geometry.Wings[ref.idx].RotationDeg
		case KindNacelle:
			origOrigin = out.Geometry.Nacelles[ref.idx].OriginCAD
			origRot = out.Geometry.Nacelles[ref.idx].RotationDeg
		}

		if !hasAttach || spec.Mode == AttachNone || spec.Mode == AttachAbsolute {
			origin := origOrigin
			rot := origRot
			if hasAttach && spec.Mode == AttachAbsolute {
				origin = spec.OffsetCAD
				rot = spec.RotationDeg
			}
			resolved.Transforms[id] = ResolvedTransform{
				ComponentID: id,
				Kind:        ref.kind,
				OriginCAD:   origin,
				RotationDeg: rot,
				AnchorWorld: origin,
				Basis:       basisFromEulerDeg(rot),
				Depth:       0,
			}
			continue
		}

		parentRef := refs[spec.ParentID]
		parentTr := resolved.Transforms[spec.ParentID]

		anchor, frame, err := evalParentAnchor(out, parentRef.kind, parentRef.idx, spec)
		if err != nil {
			return nil, nil, fmt.Errorf("resolve %q on parent %q: %w", id, spec.ParentID, err)
		}

		worldOff := applyBasis(frame, spec.OffsetCAD)
		finalOrigin := anchor.Add(worldOff)
		finalRot := resolveChildRotation(parentTr.RotationDeg, frame, spec)

		switch ref.kind {
		case KindFuselage:
			out.Geometry.Fuselages[ref.idx].OriginCAD = finalOrigin
			out.Geometry.Fuselages[ref.idx].RotationDeg = finalRot
		case KindWing:
			out.Geometry.Wings[ref.idx].OriginCAD = finalOrigin
			out.Geometry.Wings[ref.idx].RotationDeg = finalRot
		case KindNacelle:
			out.Geometry.Nacelles[ref.idx].OriginCAD = finalOrigin
			out.Geometry.Nacelles[ref.idx].RotationDeg = finalRot
		}

		resolved.Transforms[id] = ResolvedTransform{
			ComponentID: id,
			Kind:        ref.kind,
			ParentID:    spec.ParentID,
			OriginCAD:   finalOrigin,
			RotationDeg: finalRot,
			AnchorWorld: anchor,
			Basis:       basisFromEulerDeg(finalRot),
			Depth:       parentTr.Depth + 1,
		}
	}

	return out, resolved, nil
}

func evalParentAnchor(m *model.AircraftModel, kind ComponentKind, idx int, spec AttachmentSpec) (math3d.Vec3, [3]math3d.Vec3, error) {
	switch kind {
	case KindFuselage:
		f := m.Geometry.Fuselages[idx]
		if spec.Mode == AttachRelative {
			return f.OriginCAD, basisFromEulerDeg(f.RotationDeg), nil
		}
		u := spec.U
		if spec.Mode == AttachTip {
			if u < 0.5 {
				u = 0
			} else {
				u = 1
			}
			return evalFuselageCenterlinePoint(f, u)
		}
		return evalFuselageSurfaceUV(f, u, spec.W)
	case KindWing:
		w := m.Geometry.Wings[idx]
		if spec.Mode == AttachRelative {
			return w.OriginCAD, basisFromEulerDeg(w.RotationDeg), nil
		}
		u := spec.U
		if spec.Mode == AttachTip {
			u = 1.0
		}
		return evalWingSurfaceUV(w, u, spec.W, spec.Side)
	case KindNacelle:
		n := m.Geometry.Nacelles[idx]
		if spec.Mode == AttachRelative {
			return n.OriginCAD, basisFromEulerDeg(n.RotationDeg), nil
		}
		u := spec.U
		if spec.Mode == AttachTip {
			if u < 0.5 {
				u = 0
			} else {
				u = 1
			}
			return evalNacelleCenterlinePoint(n, u)
		}
		return evalNacelleSurfaceUV(n, u, spec.W)
	default:
		return math3d.Vec3{}, identityBasis(), fmt.Errorf("%w: unsupported parent kind %q", ErrInvalidSpec, kind)
	}
}

func evalFuselageCenterlinePoint(f model.FuselageSpec, u float64) (math3d.Vec3, [3]math3d.Vec3, error) {
	if len(f.Sections) < 2 {
		return f.OriginCAD, basisFromEulerDeg(f.RotationDeg), nil
	}
	u = clamp01(u)
	x0 := f.Sections[0].StationX
	x1 := f.Sections[len(f.Sections)-1].StationX
	tx := x0 + u*(x1-x0)
	sec := interpolateFuselageSectionAtX(f.Sections, tx)
	pt := math3d.Vec3{
		X: f.OriginCAD.X + sec.StationX,
		Y: f.OriginCAD.Y + sec.OffsetY,
		Z: f.OriginCAD.Z + sec.CenterZ,
	}
	pt = rotateFuselagePoint(f, pt)
	return pt, basisFromEulerDeg(f.RotationDeg), nil
}

func evalFuselageSurfaceUV(f model.FuselageSpec, u, w float64) (math3d.Vec3, [3]math3d.Vec3, error) {
	if len(f.Sections) < 2 {
		return f.OriginCAD, basisFromEulerDeg(f.RotationDeg), nil
	}
	ef, err := component.EvaluateFuselage(f, 32)
	if err != nil || len(ef.Rings) < 2 {
		// Fallback to analytic ellipse interpolation if EvaluateFuselage rejects degenerate specs.
		return evalFuselageAnalyticUV(f, u, w), basisFromEulerDeg(f.RotationDeg), nil
	}
	u = clamp01(u)
	w = clamp01(w)
	x0 := ef.Rings[0].StationX
	x1 := ef.Rings[len(ef.Rings)-1].StationX
	tx := x0 + u*(x1-x0)

	i0 := 0
	for i := 0; i < len(ef.Rings)-1; i++ {
		if ef.Rings[i+1].StationX >= tx {
			i0 = i
			break
		}
		i0 = i
	}
	i1 := i0 + 1
	if i1 >= len(ef.Rings) {
		i1 = len(ef.Rings) - 1
	}
	alpha := 0.0
	if dx := ef.Rings[i1].StationX - ef.Rings[i0].StationX; math.Abs(dx) > 1e-9 {
		alpha = clamp01((tx - ef.Rings[i0].StationX) / dx)
	}
	// EvaluateFuselage rings start at theta=0 (+Y starboard) and proceed CCW toward +Z (theta=pi/2).
	// OpenVSP W=0 is top crown (+Z, theta=pi/2), W=0.25 is +Y (theta=0), W=0.5 is -Z (theta=3pi/2), W=0.75 is -Y (theta=pi).
	ringFrac := math.Mod(1.25-w, 1.0)
	if ringFrac < 0 {
		ringFrac += 1.0
	}
	p0 := sampleClosedRing(ef.Rings[i0].Ring3D, ringFrac)
	p1 := sampleClosedRing(ef.Rings[i1].Ring3D, ringFrac)
	pt := p0.Add(p1.Sub(p0).Scale(alpha))

	// Estimate outward surface normal from ring centroid to surface point.
	c0 := ringMean(ef.Rings[i0].Ring3D)
	c1 := ringMean(ef.Rings[i1].Ring3D)
	cen := c0.Add(c1.Sub(c0).Scale(alpha))
	xAxis := basisFromEulerDeg(f.RotationDeg)[0]
	nrm := pt.Sub(cen)
	nrm = nrm.Sub(xAxis.Scale(nrm.Dot(xAxis)))
	if nrm.Norm() < 1e-6 {
		return pt, basisFromEulerDeg(f.RotationDeg), nil
	}
	nrm = nrm.Normalized()
	tang := nrm.Cross(xAxis)
	if tang.Norm() < 1e-6 {
		return pt, basisFromEulerDeg(f.RotationDeg), nil
	}
	tang = tang.Normalized()
	return pt, [3]math3d.Vec3{xAxis, tang, nrm}, nil
}

func evalFuselageAnalyticUV(f model.FuselageSpec, u, w float64) math3d.Vec3 {
	u = clamp01(u)
	w = clamp01(w)
	x0 := f.Sections[0].StationX
	x1 := f.Sections[len(f.Sections)-1].StationX
	sec := interpolateFuselageSectionAtX(f.Sections, x0+u*(x1-x0))
	// W=0 -> +Z (top), W=0.25 -> +Y (starboard), W=0.5 -> -Z (bottom), W=0.75 -> -Y (port)
	ang := 2.0 * math.Pi * w
	y := sec.OffsetY + 0.5*sec.Width*math.Sin(ang)
	z := sec.CenterZ + 0.5*sec.Height*math.Cos(ang)
	pt := math3d.Vec3{
		X: f.OriginCAD.X + sec.StationX,
		Y: f.OriginCAD.Y + y,
		Z: f.OriginCAD.Z + z,
	}
	return rotateFuselagePoint(f, pt)
}

func evalWingSurfaceUV(w model.WingSpec, u, chordFrac float64, side int) (math3d.Vec3, [3]math3d.Vec3, error) {
	ew, err := component.EvaluateWing(w, 17)
	if err != nil {
		return math3d.Vec3{}, identityBasis(), err
	}
	u = clamp01(u)
	chordFrac = clamp01(chordFrac)
	st := ew.Stations
	y0 := st[0].SpanY
	y1 := st[len(st)-1].SpanY
	targetY := y0 + u*(y1-y0)

	i0 := 0
	for i := 0; i < len(st)-1; i++ {
		if st[i+1].SpanY >= targetY {
			i0 = i
			break
		}
		i0 = i
	}
	i1 := i0 + 1
	if i1 >= len(st) {
		i1 = len(st) - 1
	}
	alpha := 0.0
	if dy := st[i1].SpanY - st[i0].SpanY; math.Abs(dy) > 1e-9 {
		alpha = clamp01((targetY - st[i0].SpanY) / dy)
	}
	le := st[i0].LE.Add(st[i1].LE.Sub(st[i0].LE).Scale(alpha))
	te := st[i0].TE.Add(st[i1].TE.Sub(st[i0].TE).Scale(alpha))
	pt := le.Add(te.Sub(le).Scale(chordFrac))

	spanVec := st[i1].LE.Sub(st[i0].LE)
	chordVec := te.Sub(le)
	if side < 0 && w.Symmetric {
		pt.Y = -pt.Y
		spanVec.Y = -spanVec.Y
		chordVec.Y = -chordVec.Y
	}
	if w.RotationDeg.X != 0 || w.RotationDeg.Y != 0 || w.RotationDeg.Z != 0 {
		pivot := w.OriginCAD
		if side < 0 && w.Symmetric {
			pivot.Y = -pivot.Y
		}
		pt = model.RotatePointAboutEulerDeg(pt, pivot, w.RotationDeg)
		spanVec = model.RotatePointEulerDeg(spanVec, w.RotationDeg)
		chordVec = model.RotatePointEulerDeg(chordVec, w.RotationDeg)
	}

	xAxis := chordVec.Normalized()
	if xAxis.Norm() < 1e-6 {
		xAxis = math3d.Vec3{X: 1}
	}
	yAxis := spanVec.Sub(xAxis.Scale(spanVec.Dot(xAxis)))
	if yAxis.Norm() < 1e-6 {
		yAxis = math3d.Vec3{Y: 1}
	} else {
		yAxis = yAxis.Normalized()
	}
	zAxis := xAxis.Cross(yAxis)
	if zAxis.Norm() < 1e-6 {
		zAxis = math3d.Vec3{Z: 1}
	} else {
		zAxis = zAxis.Normalized()
	}
	return pt, [3]math3d.Vec3{xAxis, yAxis, zAxis}, nil
}

func evalNacelleCenterlinePoint(n model.NacelleSpec, u float64) (math3d.Vec3, [3]math3d.Vec3, error) {
	u = clamp01(u)
	local := math3d.Vec3{X: u * n.Length}
	pt := n.OriginCAD.Add(model.RotatePointEulerDeg(local, n.RotationDeg))
	return pt, basisFromEulerDeg(n.RotationDeg), nil
}

func evalNacelleSurfaceUV(n model.NacelleSpec, u, w float64) (math3d.Vec3, [3]math3d.Vec3, error) {
	u = clamp01(u)
	w = clamp01(w)
	var dia float64
	if u <= 0.5 {
		t := u * 2.0
		dia = n.InletDia + t*(n.MaxDia-n.InletDia)
	} else {
		t := (u - 0.5) * 2.0
		dia = n.MaxDia + t*(n.ExitDia-n.MaxDia)
	}
	r := 0.5 * math.Max(dia, 0)
	ang := 2.0 * math.Pi * w
	local := math3d.Vec3{
		X: u * n.Length,
		Y: r * math.Sin(ang),
		Z: r * math.Cos(ang),
	}
	pt := n.OriginCAD.Add(model.RotatePointEulerDeg(local, n.RotationDeg))
	base := basisFromEulerDeg(n.RotationDeg)
	nrmLocal := math3d.Vec3{Y: math.Sin(ang), Z: math.Cos(ang)}
	nrm := model.RotatePointEulerDeg(nrmLocal, n.RotationDeg).Normalized()
	tang := nrm.Cross(base[0]).Normalized()
	return pt, [3]math3d.Vec3{base[0], tang, nrm}, nil
}

func resolveChildRotation(parentRot math3d.Vec3, frame [3]math3d.Vec3, spec AttachmentSpec) math3d.Vec3 {
	switch spec.RotMode {
	case RotNone:
		return spec.RotationDeg
	case RotSurfaceNormal:
		frameEuler := eulerDegFromBasis(frame)
		return math3d.Vec3{
			X: model.NormalizeAngleDeg(frameEuler.X + spec.RotationDeg.X),
			Y: model.NormalizeAngleDeg(frameEuler.Y + spec.RotationDeg.Y),
			Z: model.NormalizeAngleDeg(frameEuler.Z + spec.RotationDeg.Z),
		}
	default: // RotRelative
		return math3d.Vec3{
			X: model.NormalizeAngleDeg(parentRot.X + spec.RotationDeg.X),
			Y: model.NormalizeAngleDeg(parentRot.Y + spec.RotationDeg.Y),
			Z: model.NormalizeAngleDeg(parentRot.Z + spec.RotationDeg.Z),
		}
	}
}

func interpolateFuselageSectionAtX(secs []model.FuselageSection, x float64) model.FuselageSection {
	if len(secs) == 0 {
		return model.FuselageSection{}
	}
	if x <= secs[0].StationX {
		return secs[0]
	}
	last := secs[len(secs)-1]
	if x >= last.StationX {
		return last
	}
	for i := 0; i < len(secs)-1; i++ {
		a, b := secs[i], secs[i+1]
		if x >= a.StationX && x <= b.StationX {
			t := 0.0
			if dx := b.StationX - a.StationX; math.Abs(dx) > 1e-9 {
				t = (x - a.StationX) / dx
			}
			return model.FuselageSection{
				StationX: x,
				CenterZ:  a.CenterZ + t*(b.CenterZ-a.CenterZ),
				OffsetY:  a.OffsetY + t*(b.OffsetY-a.OffsetY),
				Width:    a.Width + t*(b.Width-a.Width),
				Height:   a.Height + t*(b.Height-a.Height),
				Shape:    a.Shape,
			}
		}
	}
	return last
}

func rotateFuselagePoint(f model.FuselageSpec, pt math3d.Vec3) math3d.Vec3 {
	if f.RotationDeg.X == 0 && f.RotationDeg.Y == 0 && f.RotationDeg.Z == 0 {
		return pt
	}
	pivot := f.OriginCAD
	if len(f.Sections) >= 2 {
		cx := 0.5 * (f.Sections[0].StationX + f.Sections[len(f.Sections)-1].StationX)
		cz := 0.5 * (f.Sections[0].CenterZ + f.Sections[len(f.Sections)-1].CenterZ)
		pivot = math3d.Vec3{X: f.OriginCAD.X + cx, Y: f.OriginCAD.Y, Z: f.OriginCAD.Z + cz}
	}
	return model.RotatePointAboutEulerDeg(pt, pivot, f.RotationDeg)
}

func sampleClosedRing(ring []math3d.Vec3, frac float64) math3d.Vec3 {
	n := len(ring)
	if n == 0 {
		return math3d.Vec3{}
	}
	if n == 1 {
		return ring[0]
	}
	nSeg := n - 1
	if ring[0].Dist(ring[n-1]) > 1e-6 {
		nSeg = n
	}
	pos := clamp01(frac) * float64(nSeg)
	i0 := int(math.Floor(pos)) % nSeg
	i1 := (i0 + 1) % nSeg
	t := pos - math.Floor(pos)
	return ring[i0].Add(ring[i1].Sub(ring[i0]).Scale(t))
}

func ringMean(ring []math3d.Vec3) math3d.Vec3 {
	n := len(ring)
	if n == 0 {
		return math3d.Vec3{}
	}
	if n > 1 && ring[0].Dist(ring[n-1]) < 1e-9 {
		n--
	}
	var sum math3d.Vec3
	for i := 0; i < n; i++ {
		sum = sum.Add(ring[i])
	}
	return sum.Scale(1.0 / float64(n))
}

func identityBasis() [3]math3d.Vec3 {
	return [3]math3d.Vec3{{X: 1}, {Y: 1}, {Z: 1}}
}

func basisFromEulerDeg(rotDeg math3d.Vec3) [3]math3d.Vec3 {
	if rotDeg.X == 0 && rotDeg.Y == 0 && rotDeg.Z == 0 {
		return identityBasis()
	}
	return [3]math3d.Vec3{
		model.RotatePointEulerDeg(math3d.Vec3{X: 1}, rotDeg).Normalized(),
		model.RotatePointEulerDeg(math3d.Vec3{Y: 1}, rotDeg).Normalized(),
		model.RotatePointEulerDeg(math3d.Vec3{Z: 1}, rotDeg).Normalized(),
	}
}

func applyBasis(b [3]math3d.Vec3, v math3d.Vec3) math3d.Vec3 {
	return b[0].Scale(v.X).Add(b[1].Scale(v.Y)).Add(b[2].Scale(v.Z))
}

// eulerDegFromBasis extracts intrinsic ZYX (Rz*Ry*Rx) Euler angles in degrees
// from an orthonormal basis [X, Y, Z].
func eulerDegFromBasis(b [3]math3d.Vec3) math3d.Vec3 {
	r00, r10, r20 := b[0].X, b[0].Y, b[0].Z
	r21, r22 := b[2].Y, b[2].Z
	r01, r11 := b[1].X, b[1].Y

	sy := -r20
	if sy > 1 {
		sy = 1
	} else if sy < -1 {
		sy = -1
	}
	pitch := math.Asin(sy)
	var roll, yaw float64
	if math.Abs(math.Cos(pitch)) > 1e-6 {
		roll = math.Atan2(b[1].Z, r22)
		yaw = math.Atan2(r10, r00)
	} else {
		roll = math.Atan2(-r21, r11)
		yaw = math.Atan2(-r01, r11)
	}
	const rad2deg = 180.0 / math.Pi
	return math3d.Vec3{
		X: model.NormalizeAngleDeg(roll * rad2deg),
		Y: model.NormalizeAngleDeg(pitch * rad2deg),
		Z: model.NormalizeAngleDeg(yaw * rad2deg),
	}
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func isFiniteVec3(v math3d.Vec3) bool {
	return isFinite(v.X) && isFinite(v.Y) && isFinite(v.Z)
}

func clamp01(v float64) float64 {
	if math.IsNaN(v) || v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}
