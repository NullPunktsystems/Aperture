package sheets

import (
	"fmt"
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/geom/airfoil"
	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/partplans"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// LaserCutPart bundles 1:1 mm laser/CNC cutting contours for a single airframe
// sub-assembly (wing rib set or fuselage bulkhead set).
type LaserCutPart struct {
	ID       string
	Name     string
	Category string // "WING_RIBS" | "FUSELAGE_BULKHEADS"
	Quantity int
	Contours []partplans.CuttingContour
}

// ExtractLaserCutParts slices all wing ribs (honoring twist jig tabs and
// control-surface hinge spars) and fuselage bulkheads at 1:1 millimeter scale.
func ExtractLaserCutParts(m *model.AircraftModel) []LaserCutPart {
	if m == nil {
		return nil
	}
	parts := make([]LaserCutPart, 0, len(m.Geometry.Wings)+len(m.Geometry.Fuselages))
	for i, w := range m.Geometry.Wings {
		if len(w.Sections) < 2 {
			continue
		}
		id := nonEmpty(w.ID, fmt.Sprintf("WNG%02d", i+1))
		name := nonEmpty(w.Name, id)
		qty := wingCopyCount(w)
		contours := WingAirfoilRibContours(w, m.Structure, m.Geometry.Controls...)
		if len(contours) == 0 {
			continue
		}
		parts = append(parts, LaserCutPart{
			ID:       id,
			Name:     name,
			Category: "WING_RIBS",
			Quantity: qty,
			Contours: contours,
		})
	}
	for i, f := range m.Geometry.Fuselages {
		if len(f.Sections) < 2 {
			continue
		}
		id := nonEmpty(f.ID, fmt.Sprintf("FUS%02d", i+1))
		name := nonEmpty(f.Name, id)
		qty := fuselageCopyCount(f)
		contours := FuselageBulkheadContours(f)
		if len(contours) == 0 {
			continue
		}
		parts = append(parts, LaserCutPart{
			ID:       id,
			Name:     name,
			Category: "FUSELAGE_BULKHEADS",
			Quantity: qty,
			Contours: contours,
		})
	}
	return parts
}

// WingAirfoilRibContours slices true 1:1 millimeter airfoil rib profiles at
// load-driven spanwise stations via Gongjang-core partplans.SliceFoilRibs.
// It honors TwistRad + Incidence by rotating each rib about quarter-chord and
// emitting flat-board building jig tabs on layer "JIG_TAB", and terminates
// ribs cleanly at any overlapping trailing-edge control-surface hinge spar.
func WingAirfoilRibContours(
	w model.WingSpec,
	st model.StructureSpec,
	controls ...model.ControlSurfaceSpec,
) []partplans.CuttingContour {
	return wingAirfoilRibContours(w, st, controls...)
}

// FuselageBulkheadContours projects lofted fuselage cross-section rings 1:1 in
// millimeters via Gongjang-core partplans.SliceBodyBulkheads.
func FuselageBulkheadContours(f model.FuselageSpec) []partplans.CuttingContour {
	return fuselageBulkheadContours(f)
}

func wingAirfoilRibContours(
	w model.WingSpec,
	st model.StructureSpec,
	controls ...model.ControlSurfaceSpec,
) []partplans.CuttingContour {
	if len(w.Sections) < 2 {
		spanMM, rootMM, tipMM := wingDimsMM(w)
		return trapContour("OML", spanMM, rootMM, tipMM)
	}
	nLimit := finiteOr(st.NLimitPos, 4.4)
	if nLimit <= 0 {
		nLimit = 4.4
	}
	frontFrac := finiteOr(st.FrontSparFrac, 0.20)
	if frontFrac <= 0.05 || frontFrac >= 0.85 {
		frontFrac = 0.20
	}
	rearFrac := finiteOr(st.RearSparFrac, 0.65)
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
	spanTotal := math.Max(math.Abs(finiteOr(sLast.SpanY, 0)-finiteOr(s0.SpanY, 0)), 1e-4)
	specs := make([]partplans.FoilRibSpec, 0, len(etas))
	var jigTabs []partplans.CuttingContour
	yCursorMM := 0.0
	baseIncidence := finiteOr(w.Incidence, 0)

	for rIdx, eta := range etas {
		yTarget := finiteOr(s0.SpanY, 0) + eta*spanTotal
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
		chordMM := math.Max(0.02, finiteOr(secA.Chord, 0.5)+(finiteOr(secB.Chord, 0.5)-finiteOr(secA.Chord, 0.5))*u) * 1000.0
		twistRad := lerp(finiteOr(secA.TwistRad, 0), finiteOr(secB.TwistRad, 0), u) + baseIncidence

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

		// Determine if a trailing-edge control surface terminates this rib at a hinge spar.
		hingeFrac, hasHinge := controlHingeFracAtEta(w.ID, eta, controls)
		upper := af.Upper
		lower := af.Lower
		ribRearFrac := rearFrac
		if hasHinge {
			upper = clipAirfoilSurfaceAtX(upper, hingeFrac)
			lower = clipAirfoilSurfaceAtX(lower, hingeFrac)
			if ribRearFrac > hingeFrac-0.03 {
				ribRearFrac = math.Max(frontFrac+0.08, hingeFrac-0.03)
			}
		}

		// Rotate profile around quarter-chord (0.25, 0) by twistRad (positive = LE up, TE down).
		sinT, cosT := math.Sincos(twistRad)
		rotatePt := func(p math3d.Vec2) math3d.Vec2 {
			if math.Abs(twistRad) <= 1e-7 {
				return p
			}
			dx := p.X - 0.25
			return math3d.Vec2{
				X: 0.25 + dx*cosT + p.Y*sinT,
				Y: -dx*sinT + p.Y*cosT,
			}
		}

		profile := make([]math3d.Vec2, 0, len(upper)+len(lower))
		minY, maxY := math.Inf(1), math.Inf(-1)
		for _, p := range upper {
			rp := rotatePt(p)
			minY, maxY = math.Min(minY, rp.Y), math.Max(maxY, rp.Y)
			profile = append(profile, rp)
		}
		for i := len(lower) - 1; i >= 1; i-- {
			rp := rotatePt(lower[i])
			minY, maxY = math.Min(minY, rp.Y), math.Max(maxY, rp.Y)
			profile = append(profile, rp)
		}

		ribLabel := fmt.Sprintf("RIB_%02d_ETA_%.2f", rIdx+1, eta)
		if hasHinge {
			ribLabel = fmt.Sprintf("%s_HINGE_%.0f", ribLabel, hingeFrac*100.0)
		}
		specs = append(specs, partplans.FoilRibSpec{
			Label:         ribLabel,
			ChordMM:       chordMM,
			ProfilePts:    profile,
			OffsetYMM:     yCursorMM,
			FrontSparFrac: frontFrac,
			RearSparFrac:  ribRearFrac,
		})

		// Emit building-board alignment jig tabs whenever the rib carries geometric twist.
		tabDropMM := 0.0
		if math.Abs(twistRad) > 1e-4 {
			const jigClearMM = 10.0
			datumYMM := yCursorMM + minY*chordMM - jigClearMM
			xFwd := clampFloat(frontFrac, 0.15, 0.35)
			maxAft := 0.72
			if hasHinge {
				maxAft = math.Min(maxAft, hingeFrac-0.06)
			}
			xAft := clampFloat(ribRearFrac, xFwd+0.15, math.Max(xFwd+0.15, maxAft))
			tabHalfWMM := math.Min(6.0, math.Max(2.5, 0.03*chordMM))
			twistDeg := twistRad * 180.0 / math.Pi

			for _, tab := range []struct {
				tag   string
				xFrac float64
			}{
				{"FWD", xFwd},
				{"AFT", xAft},
			} {
				_, yLo := airfoilThicknessAtX(af, tab.xFrac)
				anchor := rotatePt(math3d.Vec2{X: tab.xFrac, Y: yLo})
				axMM := anchor.X * chordMM
				ayMM := yCursorMM + anchor.Y*chordMM
				if ayMM > datumYMM+1.0 {
					jigTabs = append(jigTabs, partplans.CuttingContour{
						Label:  fmt.Sprintf("JIG_TAB_%s_%s_TWIST_%.2fDEG", tab.tag, ribLabel, twistDeg),
						Layer:  "JIG_TAB",
						Closed: true,
						Points: []math3d.Vec2{
							{X: axMM - tabHalfWMM, Y: ayMM},
							{X: axMM + tabHalfWMM, Y: ayMM},
							{X: axMM + tabHalfWMM, Y: datumYMM},
							{X: axMM - tabHalfWMM, Y: datumYMM},
						},
					})
				}
			}
			tabDropMM = jigClearMM + 4.0
		}

		yCursorMM += math.Max((maxY-minY)*chordMM, 20.0) + tabDropMM + 25.0
	}

	if out := partplans.SliceFoilRibs(specs); len(out) > 0 {
		if len(jigTabs) > 0 {
			out = append(out, jigTabs...)
		}
		return out
	}
	spanMM, rootMM, tipMM := wingDimsMM(w)
	return trapContour("OML", spanMM, rootMM, tipMM)
}

func controlHingeFracAtEta(wingID string, eta float64, controls []model.ControlSurfaceSpec) (float64, bool) {
	wID := strings.TrimSpace(wingID)
	if wID == "" || len(controls) == 0 {
		return 0, false
	}
	best := 1.0
	found := false
	for _, ctrl := range controls {
		if !strings.EqualFold(strings.TrimSpace(ctrl.ParentID), wID) {
			continue
		}
		// Skip leading-edge slats; only trailing-edge surfaces terminate ribs aft of hinge.
		t := strings.ToLower(strings.TrimSpace(ctrl.Type))
		if t == "slat" || t == "le_flap" {
			continue
		}
		eIn := finiteOr(ctrl.EtaIn, 0)
		eOut := finiteOr(ctrl.EtaOut, 0)
		if eOut < eIn {
			eIn, eOut = eOut, eIn
		}
		if eta < eIn-1e-6 || eta > eOut+1e-6 {
			continue
		}
		hIn := finiteOr(ctrl.HingeFracIn, 0)
		hOut := finiteOr(ctrl.HingeFracOut, hIn)
		if hIn <= 0.25 || hIn >= 0.98 {
			continue
		}
		if hOut <= 0.25 || hOut >= 0.98 {
			hOut = hIn
		}
		u := 0.0
		if span := eOut - eIn; span > 1e-9 {
			u = clampFloat((eta-eIn)/span, 0, 1)
		}
		h := clampFloat(lerp(hIn, hOut, u), 0.30, 0.95)
		if !found || h < best {
			best = h
			found = true
		}
	}
	return best, found
}

func clipAirfoilSurfaceAtX(pts []math3d.Vec2, maxX float64) []math3d.Vec2 {
	if len(pts) < 2 {
		return pts
	}
	out := make([]math3d.Vec2, 0, len(pts))
	for i := 0; i < len(pts); i++ {
		p := pts[i]
		if p.X <= maxX+1e-9 {
			out = append(out, p)
			continue
		}
		if i > 0 {
			prev := pts[i-1]
			dx := p.X - prev.X
			if math.Abs(dx) > 1e-9 {
				t := clampFloat((maxX-prev.X)/dx, 0, 1)
				y := lerp(prev.Y, p.Y, t)
				if len(out) == 0 || math.Abs(out[len(out)-1].X-maxX) > 1e-7 {
					out = append(out, math3d.Vec2{X: maxX, Y: y})
				}
			}
		}
		break
	}
	return out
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
			OpenLoop:        f.OpenLoop,
		})
		xCursorMM += math.Max(math.Max(ring.Width, ring.Height)*1000.0, 60.0) + 30.0
	}

	if out := partplans.SliceBodyBulkheads(specs); len(out) > 0 {
		return out
	}
	lengthMM, _, maxHMM := fuselageDimsMM(f)
	return rectContour("OML", lengthMM, maxHMM)
}

func wingCopyCount(w model.WingSpec) int {
	if w.RadialCount >= 2 {
		return w.RadialCount
	}
	if w.Symmetric {
		return 2
	}
	return 1
}

func fuselageCopyCount(f model.FuselageSpec) int {
	if f.Symmetric {
		return 2
	}
	return 1
}
