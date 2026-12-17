// Package nesting implements 1:1 CNC laser-cut and router sheet nesting,
// kerf-compensated rib/bulkhead/fin/former profile generation with interlocking
// spar/stringer tab & slot cutouts, 4-axis (X,Y,U,V) synchronized foam-core
// hot-wire G-code/DAT path generation, and watertight LW-PLA thin-wall 3D
// airframe shell slicing (.stl / .3mf).
package nesting

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/geom/airfoil"
	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// Sentinel errors returned by nesting, export, and slicer preparation routines.
var (
	ErrInvalidPart      = errors.New("nesting: invalid 2D kit part")
	ErrInvalidStock     = errors.New("nesting: invalid stock sheet specification")
	ErrPartExceedsStock = errors.New("nesting: part exceeds usable stock sheet bounds")
	ErrOverlapDetected  = errors.New("nesting: geometric overlap or spacing violation")
	ErrInvalidHotWire   = errors.New("nesting: invalid 4-axis hot-wire foam core specification")
	ErrInvalidShellSpec = errors.New("nesting: invalid 3D shell slicer specification")
	ErrNonManifoldMesh  = errors.New("nesting: non-manifold or non-watertight triangle mesh")
)

// PartKind classifies a 2D fabricated airframe kit component.
type PartKind string

const (
	PartRib          PartKind = "RIB"
	PartBulkhead     PartKind = "BULKHEAD"
	PartFin          PartKind = "FIN"
	PartFormer       PartKind = "FORMER"
	PartFoamTemplate PartKind = "FOAM_TEMPLATE"
)

// GrainLock constrains part rotation relative to the stock sheet's +X grain axis.
type GrainLock uint8

const (
	// GrainFree allows 0, 90, 180, and 270 degree rotations (isotropic foam/acrylic/metal).
	GrainFree GrainLock = iota
	// GrainLock0 locks the part's grain vector strictly to +0 degrees along sheet +X.
	GrainLock0
	// GrainLock0Or180 allows 0 or 180 degrees so balsa/plywood grain stays strictly parallel to X.
	GrainLock0Or180
)

// TabSlotKind specifies how an interlocking structural spar or stringer feature modifies a 2D part.
type TabSlotKind string

const (
	SlotNotch      TabSlotKind = "SLOT_NOTCH"
	TabProjection  TabSlotKind = "TAB_PROJECTION"
	InteriorCutout TabSlotKind = "INTERIOR_CUTOUT"
)

// TabSlotSpec defines an interlocking spar slot, stringer notch, or mating tab on a 2D profile.
type TabSlotSpec struct {
	Kind      TabSlotKind `json:"kind"`
	PosFrac   float64     `json:"pos_frac"`   // Normalized X fraction [0.05, 0.95] along part length
	UpperEdge bool        `json:"upper_edge"` // True = upper (+Y) perimeter edge; False = lower (-Y) edge
	WidthMM   float64     `json:"width_mm"`
	DepthMM   float64     `json:"depth_mm"`
}

// KitPart2D describes a 1:1 millimeter 2D profile ready for kerf compensation and sheet nesting.
type KitPart2D struct {
	ID           string          `json:"id"`
	Label        string          `json:"label"`
	Kind         PartKind        `json:"kind"`
	Quantity     int             `json:"quantity"`
	OuterLoop    []math3d.Vec2   `json:"outer_loop"` // Closed 2D polygon in millimeters
	Cutouts      [][]math3d.Vec2 `json:"cutouts,omitempty"`
	TabSlots     []TabSlotSpec   `json:"tab_slots,omitempty"`
	GrainAxisDeg float64         `json:"grain_axis_deg"` // Native grain direction in part coords (default 0 = +X)
	GrainLock    GrainLock       `json:"grain_lock"`
}

// KitExtractOptions configures 1:1 mm kit extraction from a model.AircraftModel.
type KitExtractOptions struct {
	RibsPerHalfWing int       `json:"ribs_per_half_wing"`
	StringerWidthMM float64   `json:"stringer_width_mm"`
	StringerDepthMM float64   `json:"stringer_depth_mm"`
	SparSlotWidthMM float64   `json:"spar_slot_width_mm"`
	DefaultGrain    GrainLock `json:"default_grain"`
}

// NewAirfoilRibPart generates a 1:1 millimeter airfoil rib with optional spar/stringer tabs and slots.
func NewAirfoilRibPart(
	id, label string,
	afSpec model.AirfoilSpec,
	chordMM float64,
	qty int,
	grain GrainLock,
	tabs ...TabSlotSpec,
) (KitPart2D, error) {
	if !isFinite(chordMM) || chordMM < 10.0 {
		return KitPart2D{}, fmt.Errorf("%w: chord_mm=%g must be >= 10 mm", ErrInvalidPart, chordMM)
	}
	if afSpec.Type == "" {
		afSpec = model.AirfoilSpec{Type: "naca4", Code: "2412"}
	}
	af, err := airfoil.FromSpec(afSpec, 41)
	if err != nil || af == nil || len(af.Upper) < 8 || len(af.Lower) < 8 {
		return KitPart2D{}, fmt.Errorf("%w: airfoil %q: %v", ErrInvalidPart, afSpec.Code, err)
	}
	// Assemble CCW loop: lower surface LE -> TE, then upper surface TE -> LE.
	pts := make([]math3d.Vec2, 0, len(af.Upper)+len(af.Lower))
	for i := 0; i < len(af.Lower); i++ {
		pts = append(pts, math3d.Vec2{X: af.Lower[i].X * chordMM, Y: af.Lower[i].Y * chordMM})
	}
	for i := len(af.Upper) - 2; i >= 1; i-- {
		pts = append(pts, math3d.Vec2{X: af.Upper[i].X * chordMM, Y: af.Upper[i].Y * chordMM})
	}
	if qty < 1 {
		qty = 1
	}
	if label == "" {
		label = id
	}
	return KitPart2D{
		ID:        id,
		Label:     label,
		Kind:      PartRib,
		Quantity:  qty,
		OuterLoop: ensureCCW(cleanLoop2D(pts)),
		TabSlots:  tabs,
		GrainLock: grain,
	}, nil
}

// NewTrapezoidalFinPart generates a 1:1 millimeter trapezoidal fin panel with optional root tabs.
func NewTrapezoidalFinPart(
	id, label string,
	rootChordMM, tipChordMM, spanMM, sweepLEMM float64,
	qty int,
	grain GrainLock,
	tabs ...TabSlotSpec,
) (KitPart2D, error) {
	if !isFinite(rootChordMM) || !isFinite(tipChordMM) || !isFinite(spanMM) || !isFinite(sweepLEMM) ||
		rootChordMM < 10.0 || tipChordMM < 2.0 || spanMM < 10.0 {
		return KitPart2D{}, fmt.Errorf("%w: invalid trapezoidal fin dimensions", ErrInvalidPart)
	}
	if qty < 1 {
		qty = 1
	}
	if label == "" {
		label = id
	}
	pts := []math3d.Vec2{
		{X: 0, Y: 0},
		{X: rootChordMM, Y: 0},
		{X: sweepLEMM + tipChordMM, Y: spanMM},
		{X: sweepLEMM, Y: spanMM},
	}
	return KitPart2D{
		ID:        id,
		Label:     label,
		Kind:      PartFin,
		Quantity:  qty,
		OuterLoop: ensureCCW(pts),
		TabSlots:  tabs,
		GrainLock: grain,
	}, nil
}

// NewBulkheadFormerPart builds an elliptical/superelliptical bulkhead or ring former in mm.
func NewBulkheadFormerPart(
	id, label string,
	kind PartKind,
	widthMM, heightMM, innerRingWallMM float64,
	qty int,
	grain GrainLock,
	tabs ...TabSlotSpec,
) (KitPart2D, error) {
	if !isFinite(widthMM) || !isFinite(heightMM) || widthMM < 12.0 || heightMM < 12.0 {
		return KitPart2D{}, fmt.Errorf("%w: invalid bulkhead dimensions (%g x %g mm)", ErrInvalidPart, widthMM, heightMM)
	}
	if kind != PartBulkhead && kind != PartFormer {
		kind = PartBulkhead
	}
	const nSeg = 36
	rx, ry := 0.5*widthMM, 0.5*heightMM
	outer := make([]math3d.Vec2, nSeg)
	for i := range nSeg {
		th := 2.0 * math.Pi * float64(i) / float64(nSeg)
		outer[i] = math3d.Vec2{X: rx + rx*math.Cos(th), Y: ry + ry*math.Sin(th)}
	}
	var cutouts [][]math3d.Vec2
	if isFinite(innerRingWallMM) && innerRingWallMM > 1.0 && innerRingWallMM < 0.4*math.Min(widthMM, heightMM) {
		irx, iry := rx-innerRingWallMM, ry-innerRingWallMM
		hole := make([]math3d.Vec2, nSeg)
		for i := range nSeg {
			th := 2.0 * math.Pi * float64(i) / float64(nSeg)
			hole[i] = math3d.Vec2{X: rx + irx*math.Cos(th), Y: ry + iry*math.Sin(th)}
		}
		cutouts = append(cutouts, ensureCCW(hole))
	}
	if qty < 1 {
		qty = 1
	}
	if label == "" {
		label = id
	}
	return KitPart2D{
		ID:        id,
		Label:     label,
		Kind:      kind,
		Quantity:  qty,
		OuterLoop: ensureCCW(outer),
		Cutouts:   cutouts,
		TabSlots:  tabs,
		GrainLock: grain,
	}, nil
}

// ExtractKitPartsFromModel slices wing ribs, fin panels, and fuselage bulkheads/formers
// from an AircraftModel at 1:1 millimeter scale with automatic spar/stringer slots.
func ExtractKitPartsFromModel(m *model.AircraftModel, opts KitExtractOptions) ([]KitPart2D, error) {
	if m == nil {
		return nil, fmt.Errorf("%w: nil AircraftModel", ErrInvalidPart)
	}
	nRibs := opts.RibsPerHalfWing
	if nRibs < 2 {
		nRibs = 5
	}
	strW := opts.StringerWidthMM
	if strW <= 0 {
		strW = 4.0
	}
	strD := opts.StringerDepthMM
	if strD <= 0 {
		strD = 3.0
	}
	sparW := opts.SparSlotWidthMM
	if sparW <= 0 {
		sparW = 6.0
	}
	frontFrac := m.Structure.FrontSparFrac
	if frontFrac <= 0.08 || frontFrac >= 0.80 {
		frontFrac = 0.25
	}

	var out []KitPart2D
	for wi, w := range m.Geometry.Wings {
		if len(w.Sections) < 2 {
			continue
		}
		idPrefix := strings.TrimSpace(w.ID)
		if idPrefix == "" {
			idPrefix = fmt.Sprintf("W%02d", wi+1)
		}
		role := strings.ToLower(strings.TrimSpace(w.Role))
		if role == "vstab" || (w.RadialCount >= 2) {
			s0, s1 := w.Sections[0], w.Sections[len(w.Sections)-1]
			spanMM := math.Abs(s1.SpanY-s0.SpanY) * 1000.0
			rootMM := math.Max(s0.Chord, 0.02) * 1000.0
			tipMM := math.Max(s1.Chord, 0.01) * 1000.0
			sweepMM := math.Tan(clampFloat(s0.SweepRad, -1.2, 1.2)) * spanMM
			qty := 1
			if w.RadialCount >= 2 {
				qty = w.RadialCount
			}
			fin, err := NewTrapezoidalFinPart(
				idPrefix+"_FIN", idPrefix+" FIN", rootMM, tipMM, spanMM, sweepMM, qty, opts.DefaultGrain,
				TabSlotSpec{Kind: TabProjection, PosFrac: 0.35, UpperEdge: false, WidthMM: math.Min(25.0, 0.2*rootMM), DepthMM: 5.0},
			)
			if err == nil {
				out = append(out, fin)
			}
			continue
		}

		qty := 1
		if w.Symmetric {
			qty = 2
		}
		s0, sLast := w.Sections[0], w.Sections[len(w.Sections)-1]
		for r := 0; r < nRibs; r++ {
			u := float64(r) / float64(nRibs-1)
			chordMM := (s0.Chord + (sLast.Chord-s0.Chord)*u) * 1000.0
			af := s0.Airfoil
			if u > 0.5 && sLast.Airfoil.Type != "" {
				af = sLast.Airfoil
			}
			ribID := fmt.Sprintf("%s_R%02d", idPrefix, r+1)
			tabs := []TabSlotSpec{
				{Kind: SlotNotch, PosFrac: frontFrac, UpperEdge: true, WidthMM: strW, DepthMM: strD},
				{Kind: SlotNotch, PosFrac: frontFrac, UpperEdge: false, WidthMM: strW, DepthMM: strD},
				{Kind: InteriorCutout, PosFrac: 0.40, WidthMM: sparW, DepthMM: sparW},
			}
			rib, err := NewAirfoilRibPart(ribID, ribID, af, chordMM, qty, opts.DefaultGrain, tabs...)
			if err == nil {
				out = append(out, rib)
			}
		}
	}

	for fi, f := range m.Geometry.Fuselages {
		ef, err := component.EvaluateFuselage(f, 32)
		if err != nil || ef == nil || len(ef.Rings) < 3 {
			continue
		}
		idPrefix := strings.TrimSpace(f.ID)
		if idPrefix == "" {
			idPrefix = fmt.Sprintf("F%02d", fi+1)
		}
		indices := []int{len(ef.Rings) / 4, len(ef.Rings) / 2, (3 * len(ef.Rings)) / 4}
		for bi, idx := range indices {
			ring := ef.Rings[idx]
			wMM := ring.Width * 1000.0
			hMM := ring.Height * 1000.0
			if wMM < 20.0 || hMM < 20.0 {
				continue
			}
			kind := PartFormer
			wallMM := math.Min(12.0, 0.15*math.Min(wMM, hMM))
			if bi == 1 {
				kind = PartBulkhead
				wallMM = 0
			}
			bhID := fmt.Sprintf("%s_BH%02d", idPrefix, bi+1)
			bh, err := NewBulkheadFormerPart(
				bhID, bhID, kind, wMM, hMM, wallMM, 1, opts.DefaultGrain,
				TabSlotSpec{Kind: SlotNotch, PosFrac: 0.50, UpperEdge: true, WidthMM: strW, DepthMM: strD},
				TabSlotSpec{Kind: SlotNotch, PosFrac: 0.50, UpperEdge: false, WidthMM: strW, DepthMM: strD},
			)
			if err == nil {
				out = append(out, bh)
			}
		}
	}
	return out, nil
}

// PreparePartContours applies interlocking tab/slot features onto a part's nominal
// contour and computes outward kerf-compensated (kerfMM / 2) cut contours and
// inward kerf-compensated internal holes.
func PreparePartContours(p KitPart2D, kerfMM float64) (nomOuter, cutOuter []math3d.Vec2, nomHoles, cutHoles [][]math3d.Vec2, err error) {
	if len(p.OuterLoop) < 3 {
		return nil, nil, nil, nil, fmt.Errorf("%w: %q outer loop has < 3 vertices", ErrInvalidPart, p.ID)
	}
	for _, pt := range p.OuterLoop {
		if !isFiniteVec2(pt) {
			return nil, nil, nil, nil, fmt.Errorf("%w: %q contains non-finite vertex", ErrInvalidPart, p.ID)
		}
	}
	baseOuter := ensureCCW(cleanLoop2D(p.OuterLoop))
	if math.Abs(SignedPolygonArea2D(baseOuter)) < 1e-3 {
		return nil, nil, nil, nil, fmt.Errorf("%w: %q has zero polygon area", ErrInvalidPart, p.ID)
	}

	baseHoles := make([][]math3d.Vec2, 0, len(p.Cutouts))
	for _, h := range p.Cutouts {
		ch := ensureCCW(cleanLoop2D(h))
		if len(ch) >= 3 && SignedPolygonArea2D(ch) > 1e-3 {
			baseHoles = append(baseHoles, ch)
		}
	}

	nomOuter, nomHoles = ApplyTabSlots(baseOuter, baseHoles, p.TabSlots)
	halfKerf := 0.0
	if isFinite(kerfMM) && kerfMM > 0 {
		halfKerf = 0.5 * kerfMM
	}
	if halfKerf > 1e-6 {
		cutOuter = OffsetPolygonCCW(nomOuter, halfKerf)
		cutHoles = make([][]math3d.Vec2, 0, len(nomHoles))
		for _, h := range nomHoles {
			shrunk := OffsetPolygonCCW(h, -halfKerf)
			if len(shrunk) >= 3 && SignedPolygonArea2D(shrunk) > 1e-3 {
				cutHoles = append(cutHoles, shrunk)
			} else {
				cutHoles = append(cutHoles, h)
			}
		}
	} else {
		cutOuter = cloneVec2Slice(nomOuter)
		cutHoles = make([][]math3d.Vec2, len(nomHoles))
		for i := range nomHoles {
			cutHoles[i] = cloneVec2Slice(nomHoles[i])
		}
	}
	return nomOuter, cutOuter, nomHoles, cutHoles, nil
}

// ApplyTabSlots splices perimeter spar/stringer slots or mating tabs into outer
// and inserts interior spar cutouts when they fit cleanly inside the part envelope.
func ApplyTabSlots(outer []math3d.Vec2, cutouts [][]math3d.Vec2, specs []TabSlotSpec) ([]math3d.Vec2, [][]math3d.Vec2) {
	curOuter := ensureCCW(cloneVec2Slice(outer))
	outHoles := make([][]math3d.Vec2, len(cutouts))
	for i := range cutouts {
		outHoles[i] = ensureCCW(cloneVec2Slice(cutouts[i]))
	}
	if len(specs) == 0 {
		return curOuter, outHoles
	}

	minV, maxV := polygonAABB(curOuter)
	spanX := maxV.X - minV.X
	if spanX < 5.0 {
		return curOuter, outHoles
	}

	// Sort perimeter features so splicing does not collide on adjacent segments.
	ordered := make([]TabSlotSpec, len(specs))
	copy(ordered, specs)
	sort.SliceStable(ordered, func(i, j int) bool {
		return ordered[i].PosFrac < ordered[j].PosFrac
	})

	for _, sp := range ordered {
		if !isFinite(sp.WidthMM) || !isFinite(sp.DepthMM) || sp.WidthMM <= 0.2 || sp.DepthMM <= 0.2 {
			continue
		}
		frac := clampFloat(sp.PosFrac, 0.08, 0.92)
		xTarget := minV.X + frac*spanX

		if sp.Kind == InteriorCutout {
			yLo, yHi, ok := verticalSliceSpan(curOuter, xTarget)
			if !ok || (yHi-yLo) < sp.DepthMM+2.4 {
				continue
			}
			yc := 0.5 * (yLo + yHi)
			hw, hd := 0.5*sp.WidthMM, 0.5*sp.DepthMM
			rect := []math3d.Vec2{
				{X: xTarget - hw, Y: yc - hd},
				{X: xTarget + hw, Y: yc - hd},
				{X: xTarget + hw, Y: yc + hd},
				{X: xTarget - hw, Y: yc + hd},
			}
			if allPointsStrictlyInside(rect, curOuter) {
				outHoles = append(outHoles, rect)
			}
			continue
		}

		curOuter = spliceEdgeFeature(curOuter, xTarget, sp)
	}
	return ensureCCW(cleanLoop2D(curOuter)), outHoles
}

func spliceEdgeFeature(loop []math3d.Vec2, xTarget float64, sp TabSlotSpec) []math3d.Vec2 {
	n := len(loop)
	bestIdx := -1
	bestY := 0.0
	var bestHit math3d.Vec2

	for i := range n {
		a := loop[i]
		b := loop[(i+1)%n]
		xMin, xMax := math.Min(a.X, b.X), math.Max(a.X, b.X)
		if xTarget < xMin+1e-6 || xTarget > xMax-1e-6 || math.Abs(b.X-a.X) < 1e-6 {
			continue
		}
		t := (xTarget - a.X) / (b.X - a.X)
		if t <= 0.05 || t >= 0.95 {
			continue
		}
		y := a.Y + t*(b.Y-a.Y)
		segLen := b.Sub(a).Norm()
		if segLen < sp.WidthMM*1.15 {
			// Still allow splicing across a single straight edge or pick best Y extreme;
			// if finely tessellated airfoil segment is shorter than WidthMM, span multiple vertices below.
		}
		if bestIdx == -1 || (sp.UpperEdge && y > bestY) || (!sp.UpperEdge && y < bestY) {
			bestIdx = i
			bestY = y
			bestHit = math3d.Vec2{X: xTarget, Y: y}
		}
	}
	if bestIdx < 0 {
		return loop
	}

	// Walk backward and forward along the contour from bestHit by WidthMM/2.
	halfW := 0.5 * sp.WidthMM
	xL, xR := xTarget-halfW, xTarget+halfW
	yLo, yHi, ok := verticalSliceSpan(loop, xTarget)
	if ok && sp.Kind == SlotNotch && (yHi-yLo) < sp.DepthMM*2.2 {
		return loop
	}

	// Find contour interval spanning [xL, xR] on the matching upper or lower branch.
	// On a CCW contour:
	// - Lower surface runs left-to-right (increasing X, outward normal -Y).
	// - Upper surface runs right-to-left (decreasing X, outward normal +Y).
	startEdge, startPt, okS := findBranchX(loop, sp.UpperEdge, sp.UpperEdge, xL, xR)
	endEdge, endPt, okE := findBranchX(loop, sp.UpperEdge, !sp.UpperEdge, xL, xR)
	if !okS || !okE {
		_ = bestHit
		return loop
	}

	tangent := endPt.Sub(startPt)
	tLen := tangent.Norm()
	if tLen < 0.2 {
		return loop
	}
	tUnit := tangent.Scale(1.0 / tLen)
	// For a CCW polygon, outward unit normal of directed edge startPt -> endPt is (tUnit.Y, -tUnit.X).
	outNormal := math3d.Vec2{X: tUnit.Y, Y: -tUnit.X}
	dir := outNormal // TabProjection projects outward
	if sp.Kind == SlotNotch {
		dir = outNormal.Scale(-1.0) // SlotNotch cuts inward
	}
	p1 := startPt.Add(dir.Scale(sp.DepthMM))
	p2 := endPt.Add(dir.Scale(sp.DepthMM))

	rebuilt := make([]math3d.Vec2, 0, n+4)
	for i := 0; i <= startEdge; i++ {
		rebuilt = append(rebuilt, loop[i])
	}
	rebuilt = append(rebuilt, startPt, p1, p2, endPt)
	if endEdge >= startEdge {
		for i := endEdge + 1; i < n; i++ {
			rebuilt = append(rebuilt, loop[i])
		}
	}
	return rebuilt
}

// findBranchX locates either the entry or exit intersection along the upper (right-to-left)
// or lower (left-to-right) CCW contour branch at xL / xR.
func findBranchX(loop []math3d.Vec2, upper bool, wantRightX bool, xL, xR float64) (int, math3d.Vec2, bool) {
	targetX := xL
	if wantRightX {
		targetX = xR
	}
	n := len(loop)
	bestIdx := -1
	bestY := 0.0
	var bestPt math3d.Vec2
	for i := range n {
		a := loop[i]
		b := loop[(i+1)%n]
		if upper && b.X >= a.X-1e-9 {
			continue
		}
		if !upper && b.X <= a.X+1e-9 {
			continue
		}
		xMin, xMax := math.Min(a.X, b.X), math.Max(a.X, b.X)
		if targetX < xMin-1e-7 || targetX > xMax+1e-7 {
			continue
		}
		t := clampFloat((targetX-a.X)/(b.X-a.X), 0, 1)
		pt := math3d.Vec2{X: targetX, Y: a.Y + t*(b.Y-a.Y)}
		if bestIdx == -1 || (upper && pt.Y > bestY) || (!upper && pt.Y < bestY) {
			bestIdx = i
			bestY = pt.Y
			bestPt = pt
		}
	}
	return bestIdx, bestPt, bestIdx >= 0
}

// OffsetPolygonCCW offsets a CCW 2D polygon outward by deltaMM (or inward when deltaMM < 0)
// using mitered edge normals with automatic bevel clamping at acute corners.
func OffsetPolygonCCW(loop []math3d.Vec2, deltaMM float64) []math3d.Vec2 {
	pts := ensureCCW(cleanLoop2D(loop))
	n := len(pts)
	if n < 3 || math.Abs(deltaMM) < 1e-9 {
		return pts
	}
	const miterLimit = 2.4
	absDelta := math.Abs(deltaMM)
	out := make([]math3d.Vec2, 0, n*2)

	for i := range n {
		prev := pts[(i+n-1)%n]
		cur := pts[i]
		next := pts[(i+1)%n]

		e0 := cur.Sub(prev)
		e1 := next.Sub(cur)
		l0, l1 := e0.Norm(), e1.Norm()
		if l0 < 1e-8 || l1 < 1e-8 {
			out = append(out, cur)
			continue
		}
		t0 := e0.Scale(1.0 / l0)
		t1 := e1.Scale(1.0 / l1)
		// Outward normals for CCW polygon: (ty, -tx)
		n0 := math3d.Vec2{X: t0.Y, Y: -t0.X}
		n1 := math3d.Vec2{X: t1.Y, Y: -t1.X}

		bis := n0.Add(n1)
		bLen := bis.Norm()
		cross := t0.X*t1.Y - t0.Y*t1.X
		isConvexOutward := (deltaMM > 0 && cross < -1e-6) || (deltaMM < 0 && cross > 1e-6)

		if bLen < 1e-5 {
			out = append(out, cur.Add(n0.Scale(deltaMM)), cur.Add(n1.Scale(deltaMM)))
			continue
		}
		bUnit := bis.Scale(1.0 / bLen)
		denom := bUnit.Dot(n0)
		if math.Abs(denom) < 1e-4 {
			out = append(out, cur.Add(n0.Scale(deltaMM)), cur.Add(n1.Scale(deltaMM)))
			continue
		}
		miterDist := deltaMM / denom
		if math.Abs(miterDist) > miterLimit*absDelta && isConvexOutward {
			// Bevel acute outer corner so sharp trailing edges never spike.
			out = append(out, cur.Add(n0.Scale(deltaMM)), cur.Add(n1.Scale(deltaMM)))
		} else {
			clamped := clampFloat(miterDist, -miterLimit*absDelta, miterLimit*absDelta)
			out = append(out, cur.Add(bUnit.Scale(clamped)))
		}
	}
	return ensureCCW(cleanLoop2D(out))
}

// SignedPolygonArea2D returns the signed shoelace area (> 0 for CCW, < 0 for CW).
func SignedPolygonArea2D(pts []math3d.Vec2) float64 {
	n := len(pts)
	if n < 3 {
		return 0
	}
	var sum float64
	for i := range n {
		a := pts[i]
		b := pts[(i+1)%n]
		sum += a.X*b.Y - b.X*a.Y
	}
	return 0.5 * sum
}

func ensureCCW(pts []math3d.Vec2) []math3d.Vec2 {
	out := cloneVec2Slice(pts)
	if SignedPolygonArea2D(out) < 0 {
		for l, r := 0, len(out)-1; l < r; l, r = l+1, r-1 {
			out[l], out[r] = out[r], out[l]
		}
	}
	return out
}

func cleanLoop2D(pts []math3d.Vec2) []math3d.Vec2 {
	if len(pts) == 0 {
		return nil
	}
	out := make([]math3d.Vec2, 0, len(pts))
	for _, p := range pts {
		if len(out) == 0 || p.Sub(out[len(out)-1]).Norm() > 1e-5 {
			out = append(out, p)
		}
	}
	if len(out) > 1 && out[0].Sub(out[len(out)-1]).Norm() <= 1e-5 {
		out = out[:len(out)-1]
	}
	return out
}

func cloneVec2Slice(pts []math3d.Vec2) []math3d.Vec2 {
	if len(pts) == 0 {
		return nil
	}
	cp := make([]math3d.Vec2, len(pts))
	copy(cp, pts)
	return cp
}

func verticalSliceSpan(loop []math3d.Vec2, x float64) (yLo, yHi float64, ok bool) {
	yLo, yHi = math.Inf(1), math.Inf(-1)
	hits := 0
	n := len(loop)
	for i := range n {
		a := loop[i]
		b := loop[(i+1)%n]
		if (a.X <= x && b.X >= x) || (b.X <= x && a.X >= x) {
			if math.Abs(b.X-a.X) < 1e-9 {
				continue
			}
			t := (x - a.X) / (b.X - a.X)
			if t >= 0 && t <= 1 {
				y := a.Y + t*(b.Y-a.Y)
				yLo = math.Min(yLo, y)
				yHi = math.Max(yHi, y)
				hits++
			}
		}
	}
	return yLo, yHi, hits >= 2 && yHi > yLo
}

func allPointsStrictlyInside(pts, poly []math3d.Vec2) bool {
	for _, p := range pts {
		if !PointInPolygon2D(p, poly) {
			return false
		}
	}
	return true
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func isFiniteVec2(v math3d.Vec2) bool {
	return isFinite(v.X) && isFinite(v.Y)
}

func clampFloat(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
