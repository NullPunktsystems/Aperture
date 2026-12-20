package scene

import (
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"math"
)

func appendWingWithControlsCore(
	mb *MeshBuffer,
	w model.WingSpec,
	controls []model.ControlSurfaceSpec,
	compID uint32,
	panelID *uint32,
	defl ControlDeflections,
	emitSurface controlSurfaceEmitFn,
) {
	if len(w.Sections) < 2 {
		return
	}
	dihedrals := effectiveWingDihedrals(w)
	sides := []float64{1.0}
	if w.Symmetric {
		sides = []float64{1.0, -1.0}
	}
	ctrlLayout := resolveWingControlLayout(w.Role)
	configuredSpecs := wingControlSurfaceSpecsFromModel(w, controls)

	for _, sign := range sides {
		anchors, totalSpan := buildWingAnchors(w, dihedrals, sign)

		// Resolve physically separated control surfaces ONLY for real configured ControlSurfaceSpec entries.
		var surfaces []resolvedControlSurface
		if totalSpan > 0.03 && len(configuredSpecs) > 0 {
			specs := configuredSpecs
			surfaces = make([]resolvedControlSurface, 0, len(specs))
			for _, sp := range specs {
				if sp.side != 0 && ((sp.side < 0 && sign > 0) || (sp.side > 0 && sign < 0)) {
					continue
				}
				sMid := 0.5 * (sp.sStart + sp.sEnd)
				meanChord := math.Max(0.25, evalWingStationAtS(anchors, sMid).chord)
				chordGapFrac := math.Max(0.006, math.Min(0.028, 0.025/meanChord))
				sGapFrac := math.Max(0.002, math.Min(0.014, 0.018/totalSpan))
				if maxSGap := 0.12 * (sp.sEnd - sp.sStart); sGapFrac > maxSGap {
					sGapFrac = maxSGap
				}
				sp.deflectDeg = resolveSurfaceDeflectionDeg(sp.kind, defl, sign)
				sp.selected = defl.SelectedControlID != "" && sp.id == defl.SelectedControlID
				rc := resolvedControlSurface{
					wingControlSurfaceSpec: sp,
					sMoveStart:             sp.sStart + sGapFrac,
					sMoveEnd:               sp.sEnd - sGapFrac,
				}
				if sp.isLE {
					rc.uCove = sp.uHinge + 0.004
					rc.uMoveEdge = math.Max(0.06, rc.uCove-chordGapFrac)
				} else {
					rc.uMoveEdge = sp.uHinge + 0.004
					rc.uCove = math.Min(0.92, rc.uMoveEdge-chordGapFrac)
				}
				surfaces = append(surfaces, rc)
			}
		}

		// Build chord grid including exact cove termination stations so fixed wingbox cuts cleanly.
		rawU := make([]float64, 0, len(wingChordBaseU)+len(surfaces))
		rawU = append(rawU, wingChordBaseU...)
		for _, cs := range surfaces {
			rawU = append(rawU, cs.uCove)
		}
		us := sortedUniqueFracs(rawU, 0.001)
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
		sStops := make([]float64, 0, wingSpanSubdivs*len(w.Sections)+len(surfaces)*2+4)
		for i := 0; i < len(anchors)-1; i++ {
			a0, a1 := anchors[i].sFrac, anchors[i+1].sFrac
			for sub := 0; sub <= wingSpanSubdivs; sub++ {
				sStops = append(sStops, a0+(a1-a0)*float64(sub)/float64(wingSpanSubdivs))
			}
		}
		for _, cs := range surfaces {
			sStops = append(sStops, cs.sStart, cs.sEnd)
		}
		sStops = sortedUniqueFracs(sStops, 0.0005)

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
		for _, cs := range surfaces {
			idx := findUIdx(cs.uCove)
			stStart := evalWingStationAtS(anchors, cs.sStart)
			uS, lS := evalStationPoints(anchors, stStart, us)
			stEnd := evalWingStationAtS(anchors, cs.sEnd)
			uE, lE := evalStationPoints(anchors, stEnd, us)
			if cs.isLE {
				appendAirfoilCap(mb, uS[:idx+1], lS[:idx+1], true, sign, compID, panelID, PanelFlagHingeGroove)
				appendAirfoilCap(mb, uE[:idx+1], lE[:idx+1], false, sign, compID, panelID, PanelFlagHingeGroove)
			} else {
				appendAirfoilCap(mb, uS[idx:], lS[idx:], true, sign, compID, panelID, PanelFlagHingeGroove)
				appendAirfoilCap(mb, uE[idx:], lE[idx:], false, sign, compID, panelID, PanelFlagHingeGroove)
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
	}
}
