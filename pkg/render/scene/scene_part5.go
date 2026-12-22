package scene

import (
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"math"
	"sort"
)

type spanInterval struct {
	s0, s1 float64
}

// subtractSpanIntervals removes all claimed [c.s0, c.s1] ranges from [s0, s1]
// so overlapping control surfaces on the same wing edge never emit coplanar skins.
func subtractSpanIntervals(s0, s1 float64, claimed []spanInterval) []spanInterval {
	if s1 <= s0 {
		return nil
	}
	rem := make([]spanInterval, 1, len(claimed)+2)
	rem[0] = spanInterval{s0: s0, s1: s1}
	next := make([]spanInterval, 0, len(claimed)+2)
	for _, c := range claimed {
		if len(rem) == 0 {
			break
		}
		next = next[:0]
		for _, r := range rem {
			if c.s1 <= r.s0 || c.s0 >= r.s1 {
				next = append(next, r)
				continue
			}
			if c.s0 > r.s0 {
				next = append(next, spanInterval{s0: r.s0, s1: c.s0})
			}
			if c.s1 < r.s1 {
				next = append(next, spanInterval{s0: c.s1, s1: r.s1})
			}
		}
		rem, next = next, rem
	}
	return rem
}

// mergeExactStops merges base sampling stops with exact cutout boundary stops,
// dropping base stops within baseMinGap of any exact stop so cutout edges are never lost.
func mergeExactStops(base, exact []float64, baseMinGap, exactMinGap float64) []float64 {
	cleanExact := sortedUniqueFracs(append([]float64(nil), exact...), exactMinGap)
	merged := make([]float64, 0, len(base)+len(cleanExact))
	for _, b := range base {
		if b <= 1e-9 || b >= 1.0-1e-9 {
			merged = append(merged, b)
			continue
		}
		nearExact := false
		for _, e := range cleanExact {
			if math.Abs(b-e) < baseMinGap {
				nearExact = true
				break
			}
		}
		if !nearExact {
			merged = append(merged, b)
		}
	}
	merged = append(merged, cleanExact...)
	return sortedUniqueFracs(merged, exactMinGap)
}

func resolveDisjointSideSurfaces(
	configuredSpecs []wingControlSurfaceSpec,
	anchors []wingSectionAnchor,
	totalSpan, sign float64,
	defl ControlDeflections,
) []resolvedControlSurface {
	if totalSpan <= 0.03 || len(configuredSpecs) == 0 {
		return nil
	}
	type candidate struct {
		sp      wingControlSurfaceSpec
		origIdx int
	}
	teCands := make([]candidate, 0, len(configuredSpecs))
	leCands := make([]candidate, 0, len(configuredSpecs))
	for idx, sp := range configuredSpecs {
		if sp.side != 0 && ((sp.side < 0 && sign > 0) || (sp.side > 0 && sign < 0)) {
			continue
		}
		sp.deflectDeg = resolveSurfaceDeflectionDeg(sp.kind, defl, sign)
		sp.selected = defl.SelectedControlID != "" && sp.id == defl.SelectedControlID
		c := candidate{sp: sp, origIdx: idx}
		if sp.isLE {
			leCands = append(leCands, c)
		} else {
			teCands = append(teCands, c)
		}
	}

	resolveEdge := func(cands []candidate) []resolvedControlSurface {
		if len(cands) == 0 {
			return nil
		}
		// Give selected surface priority, then narrower dedicated spans (e.g. flap/aileron)
		// before wider overlapping spans (e.g. full-span elevon), preserving declaration order on ties.
		sort.SliceStable(cands, func(i, j int) bool {
			if cands[i].sp.selected != cands[j].sp.selected {
				return cands[i].sp.selected
			}
			spanI := cands[i].sp.sEnd - cands[i].sp.sStart
			spanJ := cands[j].sp.sEnd - cands[j].sp.sStart
			if math.Abs(spanI-spanJ) > 1e-6 {
				return spanI < spanJ
			}
			return cands[i].origIdx < cands[j].origIdx
		})

		const minPieceSpan = 0.012
		var claimed []spanInterval
		var out []resolvedControlSurface

		for _, cand := range cands {
			sp := cand.sp
			pieces := subtractSpanIntervals(sp.sStart, sp.sEnd, claimed)
			for _, pc := range pieces {
				pSpan := pc.s1 - pc.s0
				if pSpan < minPieceSpan {
					continue
				}
				claimed = append(claimed, pc)

				sMid := 0.5 * (pc.s0 + pc.s1)
				localChord := evalWingStationAtS(anchors, sMid).chord
				meanChord := math.Max(0.05, localChord)
				chordGapFrac := math.Max(0.006, math.Min(0.028, 0.025/meanChord))
				if localChord > 1e-4 {
					minPhysGapFrac := 0.0005 / localChord
					if chordGapFrac < minPhysGapFrac {
						chordGapFrac = math.Min(0.04, minPhysGapFrac)
					}
				}
				sGapFrac := math.Max(0.002, math.Min(0.014, 0.018/totalSpan))
				if maxSGap := 0.12 * pSpan; sGapFrac > maxSGap {
					sGapFrac = maxSGap
				}

				pieceSpec := sp
				pieceSpec.sStart = pc.s0
				pieceSpec.sEnd = pc.s1
				if pSpan >= 0.34 {
					pieceSpec.hingeFracs = []float64{pc.s0 + 0.16*pSpan, pc.s0 + 0.50*pSpan, pc.s0 + 0.84*pSpan}
				} else {
					pieceSpec.hingeFracs = []float64{pc.s0 + 0.25*pSpan, pc.s0 + 0.75*pSpan}
				}

				rc := resolvedControlSurface{
					wingControlSurfaceSpec: pieceSpec,
					sMoveStart:             pc.s0 + sGapFrac,
					sMoveEnd:               pc.s1 - sGapFrac,
				}
				if sp.isLE {
					rc.uCove = math.Min(0.45, sp.uHinge+0.004)
					rc.uMoveEdge = math.Max(0.04, rc.uCove-chordGapFrac)
					if rc.uCove < rc.uMoveEdge+0.004 {
						rc.uCove = rc.uMoveEdge + 0.004
					}
				} else {
					rc.uMoveEdge = math.Min(0.95, sp.uHinge+0.004)
					rc.uCove = math.Max(0.30, math.Min(0.92, rc.uMoveEdge-chordGapFrac))
					if rc.uMoveEdge < rc.uCove+0.004 {
						rc.uMoveEdge = math.Min(0.96, rc.uCove+0.004)
					}
				}
				out = append(out, rc)
			}
		}

		sort.Slice(out, func(i, j int) bool {
			return out[i].sStart < out[j].sStart
		})
		return out
	}

	teResolved := resolveEdge(teCands)
	leResolved := resolveEdge(leCands)
	surfaces := make([]resolvedControlSurface, 0, len(teResolved)+len(leResolved))
	surfaces = append(surfaces, teResolved...)
	surfaces = append(surfaces, leResolved...)
	return surfaces
}

func appendWingWithControlsCore(
	mb *MeshBuffer,
	w model.WingSpec,
	controls []model.ControlSurfaceSpec,
	compID uint32,
	panelID *uint32,
	defl ControlDeflections,
	emitSurface controlSurfaceEmitFn,
) {
	if mb == nil || len(w.Sections) < 2 {
		return
	}
	dihedrals := effectiveWingDihedrals(w)
	sides := []float64{1.0}
	if w.Symmetric {
		sides = []float64{1.0, -1.0}
	}
	ctrlLayout := resolveWingControlLayout(w.Role)
	configuredSpecs := wingControlSurfaceSpecsFromModel(w, controls)

	hasRot := w.RotationDeg.X != 0 || w.RotationDeg.Y != 0 || w.RotationDeg.Z != 0
	for _, sign := range sides {
		sideStartTri := mb.TriangleCount()
		anchors, totalSpan := buildWingAnchors(w, dihedrals, sign)

		// Resolve physically separated, strictly non-overlapping control surfaces for this side.
		surfaces := resolveDisjointSideSurfaces(configuredSpecs, anchors, totalSpan, sign, defl)

		// Build chord grid preserving exact cove termination stations so fixed wingbox cuts cleanly.
		exactU := make([]float64, 0, len(surfaces))
		for _, cs := range surfaces {
			exactU = append(exactU, cs.uCove)
		}
		us := mergeExactStops(wingChordBaseU, exactU, 0.001, 1e-5)
		nChord := len(us)

		findUIdx := func(target float64) int {
			best := 0
			bestD := math.Abs(us[0] - target)
			for j := 1; j < nChord; j++ {
				if d := math.Abs(us[j] - target); d < bestD {
					best = j
					bestD = d
				}
			}
			return best
		}

		// Build span stops merging section breakpoints, uniform subdivisions, and exact control cutout boundaries.
		baseS := make([]float64, 0, wingSpanSubdivs*len(w.Sections)+4)
		for i := 0; i < len(anchors)-1; i++ {
			a0, a1 := anchors[i].sFrac, anchors[i+1].sFrac
			for sub := 0; sub <= wingSpanSubdivs; sub++ {
				baseS = append(baseS, a0+(a1-a0)*float64(sub)/float64(wingSpanSubdivs))
			}
		}
		exactS := make([]float64, 0, len(anchors)+len(surfaces)*2)
		for _, a := range anchors {
			exactS = append(exactS, a.sFrac)
		}
		for _, cs := range surfaces {
			exactS = append(exactS, cs.sStart, cs.sEnd)
		}
		sStops := mergeExactStops(baseS, exactS, 0.0005, 1e-5)

		// 1. Emit fixed wingbox skin with physical cutouts & sealed cove bulkhead walls.
		// Reuse airfoil profile scratch slices across subdivisions within each bay.
		zu0 := make([]float64, nChord)
		zl0 := make([]float64, nChord)
		zu1 := make([]float64, nChord)
		zl1 := make([]float64, nChord)
		cachedBay := -1
		evalStationPointsInto := func(st wingStationSample, uPts, lPts []math3d.Vec3) {
			if st.bayIdx != cachedBay {
				a0, a1 := anchors[st.bayIdx], anchors[st.bayIdx+1]
				evalAirfoilProfileInto(a0.airfoil, a0.chord, us, zu0, zl0)
				evalAirfoilProfileInto(a1.airfoil, a1.chord, us, zu1, zl1)
				cachedBay = st.bayIdx
			}
			var sinTw, cosTw float64
			hasTwist := st.twist != 0
			if hasTwist {
				sinTw, cosTw = math.Sincos(st.twist)
			}
			for j, u := range us {
				zu := zu0[j] + st.bayV*(zu1[j]-zu0[j])
				zl := zl0[j] + st.bayV*(zl1[j]-zl0[j])
				xc := u * st.chord
				if hasTwist {
					xru := xc*cosTw + zu*sinTw
					zru := -xc*sinTw + zu*cosTw
					xrl := xc*cosTw + zl*sinTw
					zrl := -xc*sinTw + zl*cosTw
					uPts[j] = math3d.Vec3{X: st.xs + xru, Y: st.ys + st.ny*zru, Z: st.zs + st.nz*zru}
					lPts[j] = math3d.Vec3{X: st.xs + xrl, Y: st.ys + st.ny*zrl, Z: st.zs + st.nz*zrl}
				} else {
					px := st.xs + xc
					uPts[j] = math3d.Vec3{X: px, Y: st.ys + st.ny*zu, Z: st.zs + st.nz*zu}
					lPts[j] = math3d.Vec3{X: px, Y: st.ys + st.ny*zl, Z: st.zs + st.nz*zl}
				}
			}
		}

		prevU := make([]math3d.Vec3, nChord)
		prevL := make([]math3d.Vec3, nChord)
		curU := make([]math3d.Vec3, nChord)
		curL := make([]math3d.Vec3, nChord)
		prevSt := evalWingStationAtS(anchors, sStops[0])
		evalStationPointsInto(prevSt, prevU, prevL)
		if !w.Symmetric {
			// Close inboard root cap on non-symmetric wings (e.g. vertical tail / single fin).
			appendAirfoilCap(mb, prevU, prevL, false, sign, compID, panelID, 0)
		}
		for si := 1; si < len(sStops); si++ {
			sMid := 0.5 * (sStops[si-1] + sStops[si])
			curSt := evalWingStationAtS(anchors, sStops[si])
			evalStationPointsInto(curSt, curU, curL)

			jMin, jMax := 0, nChord-1
			var hasLECut, hasTECut bool
			for _, cs := range surfaces {
				if sMid > cs.sStart && sMid < cs.sEnd {
					idx := findUIdx(cs.uCove)
					if cs.isLE {
						if idx > jMin {
							jMin = idx
						}
						hasLECut = true
					} else {
						if idx < jMax {
							jMax = idx
						}
						hasTECut = true
					}
				}
			}

			for j := jMin; j < jMax; j++ {
				if sign > 0 {
					appendQuadTagged(mb, prevU[j], prevU[j+1], curU[j+1], curU[j], compID, panelID, 0)
					appendQuadTagged(mb, curL[j], curL[j+1], prevL[j+1], prevL[j], compID, panelID, 0)
				} else {
					appendQuadTagged(mb, curU[j], curU[j+1], prevU[j+1], prevU[j], compID, panelID, 0)
					appendQuadTagged(mb, prevL[j], prevL[j+1], curL[j+1], curL[j], compID, panelID, 0)
				}
			}
			// Sealed TE cove bulkhead wall facing +X (aft) into the open physical hinge gap.
			if hasTECut {
				if sign > 0 {
					appendQuadTagged(mb, prevU[jMax], prevL[jMax], curL[jMax], curU[jMax], compID, panelID, PanelFlagHingeGroove)
				} else {
					appendQuadTagged(mb, curU[jMax], curL[jMax], prevL[jMax], prevU[jMax], compID, panelID, PanelFlagHingeGroove)
				}
			}
			// Sealed LE cove bulkhead wall facing -X (forward) into the open slat air gap.
			if hasLECut {
				if sign > 0 {
					appendQuadTagged(mb, curU[jMin], curL[jMin], prevL[jMin], prevU[jMin], compID, panelID, PanelFlagHingeGroove)
				} else {
					appendQuadTagged(mb, prevU[jMin], prevL[jMin], curL[jMin], curU[jMin], compID, panelID, PanelFlagHingeGroove)
				}
			}
			prevU, curU = curU, prevU
			prevL, curL = curL, prevL
		}

		// Close outboard wingtip cap.
		appendAirfoilCap(mb, prevU, prevL, true, sign, compID, panelID, 0)

		// 2. Seal fixed-wingbox spanwise cutout ribs, emit independent closed 3D control surfaces,
		//    and bridge each open hinge gap with 3D metallic clevis hinge brackets.
		for i, cs := range surfaces {
			idx := findUIdx(cs.uCove)
			adjInIdx, adjOutIdx := -1, -1
			if i > 0 && surfaces[i-1].isLE == cs.isLE && math.Abs(surfaces[i-1].sEnd-cs.sStart) < 1e-3 {
				adjInIdx = findUIdx(surfaces[i-1].uCove)
			}
			if i+1 < len(surfaces) && surfaces[i+1].isLE == cs.isLE && math.Abs(surfaces[i+1].sStart-cs.sEnd) < 1e-3 {
				adjOutIdx = findUIdx(surfaces[i+1].uCove)
			}

			stStart := evalWingStationAtS(anchors, cs.sStart)
			uS, lS := evalStationPoints(anchors, stStart, us)
			stEnd := evalWingStationAtS(anchors, cs.sEnd)
			uE, lE := evalStationPoints(anchors, stEnd, us)
			if cs.isLE {
				if adjInIdx < 0 {
					appendAirfoilCap(mb, uS[:idx+1], lS[:idx+1], true, sign, compID, panelID, PanelFlagHingeGroove)
				} else if idx > adjInIdx {
					appendAirfoilCap(mb, uS[adjInIdx:idx+1], lS[adjInIdx:idx+1], true, sign, compID, panelID, PanelFlagHingeGroove)
				}
				if adjOutIdx < 0 {
					appendAirfoilCap(mb, uE[:idx+1], lE[:idx+1], false, sign, compID, panelID, PanelFlagHingeGroove)
				} else if idx > adjOutIdx {
					appendAirfoilCap(mb, uE[adjOutIdx:idx+1], lE[adjOutIdx:idx+1], false, sign, compID, panelID, PanelFlagHingeGroove)
				}
			} else {
				if adjInIdx < 0 {
					appendAirfoilCap(mb, uS[idx:], lS[idx:], true, sign, compID, panelID, PanelFlagHingeGroove)
				} else if idx < adjInIdx {
					appendAirfoilCap(mb, uS[idx:adjInIdx+1], lS[idx:adjInIdx+1], true, sign, compID, panelID, PanelFlagHingeGroove)
				}
				if adjOutIdx < 0 {
					appendAirfoilCap(mb, uE[idx:], lE[idx:], false, sign, compID, panelID, PanelFlagHingeGroove)
				} else if idx < adjOutIdx {
					appendAirfoilCap(mb, uE[idx:adjOutIdx+1], lE[idx:adjOutIdx+1], false, sign, compID, panelID, PanelFlagHingeGroove)
				}
			}

			if emitSurface != nil {
				emitSurface(w, anchors, cs, sign, compID, panelID)
			} else {
				appendControlSurfaceBody(mb, anchors, cs, sign, compID, panelID)
			}

			for _, ff := range cs.hingeFracs {
				if ff > cs.sMoveStart && ff < cs.sMoveEnd {
					appendHingeClevisBracket(mb, anchors, cs, ff, sign, compID, panelID)
				}
			}
		}

		// 3. Emit 3D aerodynamic actuator fairings & hinge blisters ONLY for real configured TE control surfaces.
		if len(surfaces) > 0 && totalSpan > 1e-6 {
			evalFairing := func(ff, uH float64) (st wingStationSample, zuH, zlH float64) {
				st = evalWingStationAtS(anchors, ff)
				zu, zl := evalStationAirfoil(anchors, st, []float64{uH})
				return st, zu[0], zl[0]
			}
			for _, cs := range surfaces {
				if cs.isLE {
					continue
				}
				ctrlFlags := controlSurfacePanelFlags(cs)
				for _, ff := range cs.hingeFracs {
					if ff <= cs.sMoveStart || ff >= cs.sMoveEnd {
						continue
					}
					st, _, zlH := evalFairing(ff, cs.uHinge)
					if cs.kind == ctrlFlap {
						appendFlapTrackFairing(mb, st.xs, st.ys+st.ny*zlH, st.zs+st.nz*zlH, st.chord, st.ny, st.nz, sign, compID, panelID, ctrlFlags)
					} else if ctrlLayout.isVTail && !ctrlLayout.isVStab {
						// Emit dual V-tail actuator blisters only at outboard/inboard third-points (max 2).
						continue
					} else {
						hw := math.Max(0.015, math.Min(0.038, st.chord*0.012))
						appendActuatorBlisterFairing(mb, st.xs, st.ys, st.zs, st.chord, st.ny, st.nz, -zlH, -1.0, hw, hw*0.52, compID, panelID, ctrlFlags)
					}
				}
				if ctrlLayout.isVTail && !ctrlLayout.isVStab {
					span := cs.sMoveEnd - cs.sMoveStart
					for _, frac := range [2]float64{0.30, 0.70} {
						ff := cs.sMoveStart + frac*span
						st, zuH, zlH := evalFairing(ff, cs.uHinge)
						hw := math.Max(0.020, math.Min(0.048, st.chord*0.016))
						appendActuatorBlisterFairing(mb, st.xs, st.ys, st.zs, st.chord, st.ny, st.nz, -zlH, -1.0, hw, hw*0.56, compID, panelID, ctrlFlags)
						appendActuatorBlisterFairing(mb, st.xs, st.ys, st.zs, st.chord, st.ny, st.nz, zuH, 1.0, hw*0.85, hw*0.44, compID, panelID, ctrlFlags)
					}
				}
			}
		}
		if hasRot {
			pivot := w.OriginCAD
			rot := w.RotationDeg
			if sign < 0 {
				pivot.Y = -pivot.Y
				rot = math3d.Vec3{X: -rot.X, Y: rot.Y, Z: -rot.Z}
			}
			rotateMeshRangeAbout(mb, sideStartTri, mb.TriangleCount(), pivot, rot, false)
		}
	}
}
