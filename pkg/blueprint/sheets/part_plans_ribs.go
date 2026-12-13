package sheets

import (
	"fmt"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/geom/airfoil"
	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/partplans"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// wingAirfoilRibContours slices true 1:1 millimeter airfoil rib profiles at load-driven
// spanwise stations (ComputeLoadDrivenRibEtas), including front and rear spar cutouts.
func wingAirfoilRibContours(w model.WingSpec, st model.StructureSpec) []partplans.CuttingContour {
	if len(w.Sections) < 2 {
		spanMM, rootMM, tipMM := wingDimsMM(w)
		return trapContour("OML", spanMM, rootMM, tipMM)
	}
	nLimit := st.NLimitPos
	if nLimit <= 0 {
		nLimit = 4.4
	}
	frontFrac := st.FrontSparFrac
	if frontFrac <= 0.05 || frontFrac >= 0.85 {
		frontFrac = 0.20
	}
	rearFrac := st.RearSparFrac
	if rearFrac <= frontFrac+0.10 || rearFrac >= 0.95 {
		rearFrac = 0.65
	}

	etas := ComputeLoadDrivenRibEtas(w, nLimit, 6)
	if len(etas) == 0 {
		etas = []float64{0.0, 0.35, 0.70, 1.0}
	}
	// Ensure root rib (eta=0) is always first so 1:1 root chord is directly verifiable.
	if etas[0] > 0.02 {
		etas = append([]float64{0.0}, etas...)
	}
	if len(etas) > 6 {
		etas = etas[:6]
	}

	s0 := w.Sections[0]
	sLast := w.Sections[len(w.Sections)-1]
	spanTotal := math.Max(math.Abs(sLast.SpanY-s0.SpanY), 1e-4)

	contours := make([]partplans.CuttingContour, 0, len(etas)*3)
	yCursorMM := 0.0

	for rIdx, eta := range etas {
		yTarget := s0.SpanY + eta*spanTotal
		// Locate enclosing wing section segment for exact local chord & airfoil interpolation.
		segIdx := 0
		for i := 0; i < len(w.Sections)-1; i++ {
			if yTarget >= w.Sections[i].SpanY-1e-6 && yTarget <= w.Sections[i+1].SpanY+1e-6 {
				segIdx = i
				break
			}
			segIdx = i
		}
		secA, secB := w.Sections[segIdx], w.Sections[segIdx+1]
		u := 0.0
		if ds := secB.SpanY - secA.SpanY; math.Abs(ds) > 1e-9 {
			u = math.Max(0, math.Min(1, (yTarget-secA.SpanY)/ds))
		}
		chordM := math.Max(0.02, secA.Chord+(secB.Chord-secA.Chord)*u)
		chordMM := chordM * 1000.0

		afSpec := secA.Airfoil
		if u > 0.5 && secB.Airfoil.Type != "" {
			afSpec = secB.Airfoil
		}
		if afSpec.Type == "" {
			afSpec = model.AirfoilSpec{Type: "naca4", Code: "0012"}
		}
		af, err := airfoil.FromSpec(afSpec, 33)
		if err != nil || af == nil || len(af.Upper) < 10 || len(af.Lower) < 10 {
			af, _ = airfoil.FromSpec(model.AirfoilSpec{Type: "naca4", Code: "0012"}, 33)
		}
		if af == nil {
			continue
		}

		// Build closed 1:1 mm rib polyline (upper LE->TE, then lower TE->LE).
		pts := make([]math3d.Vec2, 0, len(af.Upper)+len(af.Lower))
		minY, maxY := math.Inf(1), math.Inf(-1)
		for _, p := range af.Upper {
			yMM := p.Y * chordMM
			if yMM < minY {
				minY = yMM
			}
			if yMM > maxY {
				maxY = yMM
			}
			pts = append(pts, math3d.Vec2{X: p.X * chordMM, Y: yCursorMM + yMM})
		}
		for i := len(af.Lower) - 1; i >= 1; i-- {
			p := af.Lower[i]
			yMM := p.Y * chordMM
			if yMM < minY {
				minY = yMM
			}
			if yMM > maxY {
				maxY = yMM
			}
			pts = append(pts, math3d.Vec2{X: p.X * chordMM, Y: yCursorMM + yMM})
		}
		contours = append(contours, partplans.CuttingContour{
			Label:  fmt.Sprintf("RIB_%02d_ETA_%.2f", rIdx+1, eta),
			Layer:  "OML",
			Closed: true,
			Points: pts,
		})

		// Add front & rear spar rectangular cutouts sized to local airfoil thickness.
		for _, spar := range [2]struct {
			name string
			frac float64
		}{{"SPAR_FRONT", frontFrac}, {"SPAR_REAR", rearFrac}} {
			yc, thick := af.CamberAt(spar.frac)
			sparW := math.Max(4.0, 0.03*chordMM)
			sparH := math.Max(4.0, 0.65*thick*chordMM)
			cx := spar.frac * chordMM
			cy := yCursorMM + yc*chordMM
			contours = append(contours, partplans.CuttingContour{
				Label:  fmt.Sprintf("RIB_%02d_%s", rIdx+1, spar.name),
				Layer:  "CUTOUT",
				Closed: true,
				Points: []math3d.Vec2{
					{X: cx - 0.5*sparW, Y: cy - 0.5*sparH},
					{X: cx + 0.5*sparW, Y: cy - 0.5*sparH},
					{X: cx + 0.5*sparW, Y: cy + 0.5*sparH},
					{X: cx - 0.5*sparW, Y: cy + 0.5*sparH},
				},
			})
		}

		ribHeightMM := math.Max(maxY-minY, 20.0)
		yCursorMM += ribHeightMM + 25.0
	}

	if len(contours) == 0 {
		spanMM, rootMM, tipMM := wingDimsMM(w)
		return trapContour("OML", spanMM, rootMM, tipMM)
	}
	return contours
}

// fuselageBulkheadContours projects true lofted fuselage cross-section rings 1:1 in mm
// (Y-Z plane) at key axial stations, with an inner lightening/wall offset contour.
func fuselageBulkheadContours(f model.FuselageSpec) []partplans.CuttingContour {
	ef, err := component.EvaluateFuselage(f, 32)
	if err != nil || ef == nil || len(ef.Rings) < 2 {
		lengthMM, _, maxHMM := fuselageDimsMM(f)
		return rectContour("OML", lengthMM, maxHMM)
	}
	// Select up to 4 non-degenerate interior/key bulkhead stations.
	nRings := len(ef.Rings)
	candIdx := []int{nRings / 4, nRings / 2, (3 * nRings) / 4}
	seen := make(map[int]bool, 4)
	var chosen []int
	for _, idx := range candIdx {
		if idx < 0 {
			idx = 0
		}
		if idx >= nRings {
			idx = nRings - 1
		}
		if !seen[idx] && ef.Rings[idx].Width > 1e-3 && ef.Rings[idx].Height > 1e-3 {
			seen[idx] = true
			chosen = append(chosen, idx)
		}
	}
	if len(chosen) == 0 {
		best := 0
		for i, r := range ef.Rings {
			if r.Area > ef.Rings[best].Area {
				best = i
			}
		}
		chosen = []int{best}
	}

	wallMM := math.Max(f.EffectiveWallThicknessMM(), 6.0)
	contours := make([]partplans.CuttingContour, 0, len(chosen)*2)
	xCursorMM := 0.0

	for bIdx, rIdx := range chosen {
		ring := ef.Rings[rIdx]
		if len(ring.Ring3D) < 8 {
			continue
		}
		// Compute local Y-Z centroid for clean 1:1 mm nesting.
		var cy, cz float64
		for _, p := range ring.Ring3D {
			cy += p.Y
			cz += p.Z
		}
		invN := 1.0 / float64(len(ring.Ring3D))
		cy *= invN
		cz *= invN

		outer := make([]math3d.Vec2, 0, len(ring.Ring3D))
		var maxR float64
		for _, p := range ring.Ring3D {
			dyMM := (p.Y - cy) * 1000.0
			dzMM := (p.Z - cz) * 1000.0
			if r := math.Hypot(dyMM, dzMM); r > maxR {
				maxR = r
			}
			outer = append(outer, math3d.Vec2{X: xCursorMM + dyMM, Y: dzMM})
		}
		contours = append(contours, partplans.CuttingContour{
			Label:  fmt.Sprintf("BULKHEAD_%02d_X%.0f", bIdx+1, ring.StationX*1000.0),
			Layer:  "OML",
			Closed: true,
			Points: outer,
		})

		// Inner lightening/wall offset contour when bulkhead radius exceeds wall thickness.
		if maxR > wallMM*1.5 {
			scale := math.Max(0.25, (maxR-wallMM)/maxR)
			inner := make([]math3d.Vec2, 0, len(ring.Ring3D))
			for _, p := range ring.Ring3D {
				dyMM := (p.Y - cy) * 1000.0 * scale
				dzMM := (p.Z - cz) * 1000.0 * scale
				inner = append(inner, math3d.Vec2{X: xCursorMM + dyMM, Y: dzMM})
			}
			contours = append(contours, partplans.CuttingContour{
				Label:  fmt.Sprintf("BULKHEAD_%02d_INNER", bIdx+1),
				Layer:  "CUTOUT",
				Closed: true,
				Points: inner,
			})
		}
		xCursorMM += math.Max(2.0*maxR, 60.0) + 30.0
	}

	if len(contours) == 0 {
		lengthMM, _, maxHMM := fuselageDimsMM(f)
		return rectContour("OML", lengthMM, maxHMM)
	}
	return contours
}
