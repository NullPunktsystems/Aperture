// Package nesting implements 1:1 CNC laser-cut and router sheet nesting,
// kerf-compensated rib/bulkhead/fin/former profile generation with interlocking
// spar/stringer tab & slot cutouts, 4-axis (X,Y,U,V) synchronized foam-core
// hot-wire G-code/DAT path generation, and watertight LW-PLA thin-wall 3D
// airframe shell slicing (.stl / .3mf).
package nesting

import (
	"fmt"
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/geom/airfoil"
	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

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

//syubil:no_nan
func clampFloat(v, lo, hi float64) float64 {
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
