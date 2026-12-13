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
// spanwise stations via Gongjang-core partplans.SliceFoilRibs.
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
	if etas[0] > 0.02 {
		etas = append([]float64{0.0}, etas...)
	}
	if len(etas) > 6 {
		etas = etas[:6]
	}

	s0, sLast := w.Sections[0], w.Sections[len(w.Sections)-1]
	spanTotal := math.Max(math.Abs(sLast.SpanY-s0.SpanY), 1e-4)
	specs := make([]partplans.FoilRibSpec, 0, len(etas))
	yCursorMM := 0.0

	for rIdx, eta := range etas {
		yTarget := s0.SpanY + eta*spanTotal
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
		chordMM := math.Max(0.02, secA.Chord+(secB.Chord-secA.Chord)*u) * 1000.0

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

		profile := make([]math3d.Vec2, 0, len(af.Upper)+len(af.Lower))
		minY, maxY := math.Inf(1), math.Inf(-1)
		for _, p := range af.Upper {
			minY, maxY = math.Min(minY, p.Y), math.Max(maxY, p.Y)
			profile = append(profile, p)
		}
		for i := len(af.Lower) - 1; i >= 1; i-- {
			p := af.Lower[i]
			minY, maxY = math.Min(minY, p.Y), math.Max(maxY, p.Y)
			profile = append(profile, p)
		}
		specs = append(specs, partplans.FoilRibSpec{
			Label:         fmt.Sprintf("RIB_%02d_ETA_%.2f", rIdx+1, eta),
			ChordMM:       chordMM,
			ProfilePts:    profile,
			OffsetYMM:     yCursorMM,
			FrontSparFrac: frontFrac,
			RearSparFrac:  rearFrac,
		})
		yCursorMM += math.Max((maxY-minY)*chordMM, 20.0) + 25.0
	}

	if out := partplans.SliceFoilRibs(specs); len(out) > 0 {
		return out
	}
	spanMM, rootMM, tipMM := wingDimsMM(w)
	return trapContour("OML", spanMM, rootMM, tipMM)
}

// fuselageBulkheadContours projects lofted fuselage cross-section rings 1:1 in mm
// via Gongjang-core partplans.SliceBodyBulkheads.
func fuselageBulkheadContours(f model.FuselageSpec) []partplans.CuttingContour {
	ef, err := component.EvaluateFuselage(f, 32)
	if err != nil || ef == nil || len(ef.Rings) < 2 {
		lengthMM, _, maxHMM := fuselageDimsMM(f)
		return rectContour("OML", lengthMM, maxHMM)
	}
	nRings := len(ef.Rings)
	seen := make(map[int]bool, 4)
	var chosen []int
	for _, idx := range []int{nRings / 4, nRings / 2, (3 * nRings) / 4} {
		idx = max(0, min(nRings-1, idx))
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
	specs := make([]partplans.BulkheadRingSpec, 0, len(chosen))
	xCursorMM := 0.0
	for bIdx, rIdx := range chosen {
		ring := ef.Rings[rIdx]
		if len(ring.Ring3D) < 8 {
			continue
		}
		specs = append(specs, partplans.BulkheadRingSpec{
			Label:           fmt.Sprintf("BULKHEAD_%02d_X%.0f", bIdx+1, ring.StationX*1000.0),
			Ring3D:          ring.Ring3D,
			WallThicknessMM: wallMM,
			OffsetXMM:       xCursorMM,
		})
		xCursorMM += math.Max(math.Max(ring.Width, ring.Height)*1000.0, 60.0) + 30.0
	}

	if out := partplans.SliceBodyBulkheads(specs); len(out) > 0 {
		return out
	}
	lengthMM, _, maxHMM := fuselageDimsMM(f)
	return rectContour("OML", lengthMM, maxHMM)
}
