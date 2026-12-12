package dfm

import (
	"fmt"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"math"
)

func evaluateFuselageSeamIntegrity(
	m *model.AircraftModel,
	primaryIdx int,
	primaryFus *model.FuselageSpec,
	add func(ruleID, category string, sev Severity, compID string, meas, lim float64, unit, msg, hint string),
) {
	canopies := make([]model.FuselageSpec, 0)
	for _, f := range m.Geometry.Fuselages {
		if f.IsCanopy() && vec3Finite(f.OriginCAD) && len(f.Sections) >= 2 {
			canopies = append(canopies, f)
		}
	}

	for i, f := range m.Geometry.Fuselages {
		if !vec3Finite(f.OriginCAD) || len(f.Sections) < 2 {
			continue
		}
		fid := componentLabel(f.ID, fmt.Sprintf("fuselage_%d", i))

		checkFuselageInteriorPinch(f, fid, add)

		if f.IsCanopy() {
			if i != primaryIdx && primaryFus != nil {
				checkCanopySeatingGap(f, fid, *primaryFus, add)
			}
			continue
		}

		checkOpenLoopCutoutCoverage(f, fid, canopies, add)
	}
}

func checkFuselageInteriorPinch(
	f model.FuselageSpec,
	fid string,
	add func(ruleID, category string, sev Severity, compID string, meas, lim float64, unit, msg, hint string),
) {
	for k := 1; k < len(f.Sections)-1; k++ {
		sec := f.Sections[k]
		if !isFinite(sec.StationX) || !isFinite(sec.Width) || !isFinite(sec.Height) {
			continue
		}
		w, h := effectiveSectionDims(sec)
		if w <= minInteriorStationDimM || h <= minInteriorStationDimM {
			minDimMM := math.Min(w, h) * 1000.0
			add(
				"BUILD-GEOM-005",
				"GEOMETRY",
				SeverityBlock,
				fid,
				minDimMM,
				minInteriorStationDimM*1000.0,
				"mm",
				fmt.Sprintf(
					"Fuselage %s interior station %d (X=%.2f m) is pinched/collapsed (W=%.1f mm, H=%.1f mm <= 5.0 mm)",
					fid,
					k,
					f.OriginCAD.X+sec.StationX,
					w*1000.0,
					h*1000.0,
				),
				fmt.Sprintf(
					"Increase interior station %d Width and Height above 0.005 m (5 mm) or remove collapsed station",
					k,
				),
			)
			return
		}
	}
}

func checkCanopySeatingGap(
	canopy model.FuselageSpec,
	fid string,
	primary model.FuselageSpec,
	add func(ruleID, category string, sev Severity, compID string, meas, lim float64, unit, msg, hint string),
) {
	cMinX, cMaxX := fuselageXRange(canopy)
	midX := 0.5 * (cMinX + cMaxX)
	canopyBaseZ, _, _, _ := fuselageEnvelopeAt(canopy, midX)
	pCZ, _, pRZ, _ := fuselageEnvelopeAt(primary, midX)
	primarySpineZ := pCZ + pRZ
	seatingOffset := canopyBaseZ - primarySpineZ
	if !isFinite(seatingOffset) {
		return
	}
	if seatingOffset > canopySeatingMaxOffsetM {
		add(
			"BUILD-GEOM-005",
			"GEOMETRY",
			SeverityBlock,
			fid,
			seatingOffset*1000.0,
			canopySeatingMaxOffsetM*1000.0,
			"mm",
			fmt.Sprintf(
				"Floating canopy %s base sill (Z=%.3f m) sits %.0f mm above primary fuselage spine (Z=%.3f m) at X=%.2f m",
				fid,
				canopyBaseZ,
				seatingOffset*1000.0,
				primarySpineZ,
				midX,
			),
			fmt.Sprintf(
				"Lower canopy %s OriginCAD.Z/CenterZ by %.3f m so base sill sits within [-0.35, +0.10] m of primary spine (Z=%.3f m)",
				fid,
				seatingOffset,
				primarySpineZ,
			),
		)
		return
	}
	if seatingOffset < canopySeatingMinOffsetM {
		add(
			"BUILD-GEOM-005",
			"GEOMETRY",
			SeverityBlock,
			fid,
			seatingOffset*1000.0,
			canopySeatingMinOffsetM*1000.0,
			"mm",
			fmt.Sprintf(
				"Canopy %s base sill (Z=%.3f m) is sunk %.0f mm below primary fuselage spine (Z=%.3f m) at X=%.2f m",
				fid,
				canopyBaseZ,
				-seatingOffset*1000.0,
				primarySpineZ,
				midX,
			),
			fmt.Sprintf(
				"Raise canopy %s OriginCAD.Z/CenterZ by %.3f m so base sill sits within [-0.35, +0.10] m of primary spine (Z=%.3f m)",
				fid,
				-seatingOffset-0.10,
				primarySpineZ,
			),
		)
	}
}

func checkOpenLoopCutoutCoverage(
	f model.FuselageSpec,
	fid string,
	canopies []model.FuselageSpec,
	add func(ruleID, category string, sev Severity, compID string, meas, lim float64, unit, msg, hint string),
) {
	for k, sec := range f.Sections {
		open, startDeg, endDeg := f.EffectiveOpenArc(sec)
		if !open {
			continue
		}
		if !isFinite(startDeg) || !isFinite(endDeg) {
			add(
				"BUILD-GEOM-005",
				"GEOMETRY",
				SeverityBlock,
				fid,
				0,
				1,
				"deg",
				fmt.Sprintf("Fuselage %s station %d has non-finite open_arc_start_deg/end_deg", fid, k),
				"Set finite open_arc_start_deg and open_arc_end_deg values",
			)
			return
		}
		effW, effH := effectiveSectionDims(sec)
		if sec.Shape == "point" || effW <= minInteriorStationDimM || effH <= minInteriorStationDimM {
			continue
		}
		gapDeg := 360.0 - (endDeg - startDeg)
		if !isFinite(gapDeg) {
			add(
				"BUILD-GEOM-005",
				"GEOMETRY",
				SeverityBlock,
				fid,
				0,
				1,
				"deg",
				fmt.Sprintf("Fuselage %s station %d has invalid open-loop angular gap", fid, k),
				"Set valid open_arc_start_deg and open_arc_end_deg values",
			)
			return
		}
		if gapDeg <= minOpenLoopGapDeg {
			continue
		}

		xWorld := f.OriginCAD.X + sec.StationX
		yStart, zStart, yEnd, zEnd := fuselageOpenRimPoints(sec, startDeg, endDeg)
		zRimStart := f.OriginCAD.Z + sec.CenterZ + zStart
		zRimEnd := f.OriginCAD.Z + sec.CenterZ + zEnd
		zRimMin := math.Min(zRimStart, zRimEnd)
		yRimAbs := math.Max(math.Abs(yStart), math.Abs(yEnd))
		openingW := math.Max(math.Abs(yEnd-yStart), 2.0*yRimAbs)

		sealed := false
		hasCanopyAtX := false
		bestCanopyW := 0.0
		bestSillDrop := math.Inf(1)

		for _, c := range canopies {
			cMinX, cMaxX := fuselageXRange(c)
			if xWorld < cMinX-canopyAxialCoverTolM || xWorld > cMaxX+canopyAxialCoverTolM {
				continue
			}
			if math.Abs(c.OriginCAD.Y-f.OriginCAD.Y) > canopyLateralAlignTolM {
				continue
			}
			canopyBaseZ, cRY, _, _ := fuselageEnvelopeAt(c, xWorld)
			if !isFinite(canopyBaseZ) || !isFinite(cRY) {
				continue
			}
			hasCanopyAtX = true
			canopyW := 2.0 * cRY
			sillDrop := canopyBaseZ - zRimMin
			widthCovered := canopyW >= canopyWidthCoverRatio*openingW || (openingW-canopyW) <= canopyWidthCoverTolM
			sillCovered := sillDrop <= canopySillDropTolM
			if widthCovered && sillCovered {
				sealed = true
				break
			}
			if sillDrop < bestSillDrop {
				bestSillDrop = sillDrop
				bestCanopyW = canopyW
			}
		}

		if sealed {
			continue
		}

		if !hasCanopyAtX {
			add(
				"BUILD-GEOM-005",
				"GEOMETRY",
				SeverityBlock,
				fid,
				gapDeg,
				minOpenLoopGapDeg,
				"deg",
				fmt.Sprintf(
					"Unsealed open-loop cutout on fuselage %s station %d (X=%.2f m, gap=%.0f deg, openingW=%.2f m) has no canopy covering it",
					fid,
					k,
					xWorld,
					gapDeg,
					openingW,
				),
				fmt.Sprintf(
					"Add a canopy/cockpit fairing covering X=%.2f m (width >= %.2f m) or disable open_loop on station %d",
					xWorld,
					canopyWidthCoverRatio*openingW,
					k,
				),
			)
			return
		}

		var measMM, limMM float64
		var msg string
		if bestSillDrop > canopySillDropTolM {
			measMM = bestSillDrop * 1000.0
			limMM = canopySillDropTolM * 1000.0
			msg = fmt.Sprintf(
				"Unsealed open-loop cheek/sill cutout on fuselage %s station %d (X=%.2f m, arc %.0f..%.0f deg): openingW=%.2f m vs canopyW=%.2f m, rim drops %.0f mm below canopy sill",
				fid,
				k,
				xWorld,
				startDeg,
				endDeg,
				openingW,
				bestCanopyW,
				measMM,
			)
		} else {
			widthShortfallM := math.Max(0, openingW-bestCanopyW)
			maxAllowedShortfallM := math.Max(canopyWidthCoverTolM, (1.0-canopyWidthCoverRatio)*openingW)
			measMM = widthShortfallM * 1000.0
			limMM = maxAllowedShortfallM * 1000.0
			msg = fmt.Sprintf(
				"Unsealed open-loop cutout on fuselage %s station %d (X=%.2f m, arc %.0f..%.0f deg): openingW=%.2f m exceeds canopyW=%.2f m by %.0f mm (max %.0f mm)",
				fid,
				k,
				xWorld,
				startDeg,
				endDeg,
				openingW,
				bestCanopyW,
				measMM,
				limMM,
			)
		}
		add(
			"BUILD-GEOM-005",
			"GEOMETRY",
			SeverityBlock,
			fid,
			measMM,
			limMM,
			"mm",
			msg,
			"Narrow open_arc_start_deg/end_deg to stay inside canopy sill (e.g. 128..412 deg) or widen/lower canopy",
		)
		return
	}
}

func effectiveSectionDims(sec model.FuselageSection) (width, height float64) {
	width, height = sec.Width, sec.Height
	if len(sec.ContourYZ) >= 3 && (width <= 0 || height <= 0) {
		minY, maxY := math.Inf(1), math.Inf(-1)
		minZ, maxZ := math.Inf(1), math.Inf(-1)
		for _, pt := range sec.ContourYZ {
			if !isFinite(pt[0]) || !isFinite(pt[1]) {
				continue
			}
			if pt[0] < minY {
				minY = pt[0]
			}
			if pt[0] > maxY {
				maxY = pt[0]
			}
			if pt[1] < minZ {
				minZ = pt[1]
			}
			if pt[1] > maxZ {
				maxZ = pt[1]
			}
		}
		if width <= 0 && isFinite(maxY-minY) {
			width = maxY - minY
		}
		if height <= 0 && isFinite(maxZ-minZ) {
			height = maxZ - minZ
		}
	}
	return width, height
}

func fuselageOpenRimPoints(sec model.FuselageSection, startDeg, endDeg float64) (yStart, zStart, yEnd, zEnd float64) {
	if len(sec.ContourYZ) >= 3 {
		p0 := sec.ContourYZ[0]
		pN := sec.ContourYZ[len(sec.ContourYZ)-1]
		return p0[0], p0[1], pN[0], pN[1]
	}
	yStart, zStart = fuselageSectionRimPoint(sec, startDeg)
	yEnd, zEnd = fuselageSectionRimPoint(sec, endDeg)
	return yStart, zStart, yEnd, zEnd
}

func fuselageSectionRimPoint(sec model.FuselageSection, deg float64) (y, z float64) {
	a := 0.5 * sec.Width
	b := 0.5 * sec.Height
	if sec.Shape == "point" || a <= 1e-12 || b <= 1e-12 {
		return 0, 0
	}
	rad := deg * math.Pi / 180.0
	ct, st := math.Cos(rad), math.Sin(rad)
	if sec.Shape == "chine" {
		k := sec.ExpTop
		if st < 0 {
			k = sec.ExpBot
		}
		if k <= 0 {
			k = 2.0
		}
		k = math.Max(1.0, k)
		mag := math.Max(0, 1.0-math.Pow(math.Abs(ct), k))
		if st < 0 {
			return a * ct, -b * mag
		}
		return a * ct, b * mag
	}
	exp := sec.ExpTop
	if st < 0 {
		exp = sec.ExpBot
	}
	if exp <= 0 {
		exp = 2.0
	}
	inv := 2.0 / exp
	return a * signPow(ct, inv), b * signPow(st, inv)
}

func evaluateOpenApertureWingClearance(
	m *model.AircraftModel,
	validWings []bool,
	add func(ruleID, category string, sev Severity, compID string, meas, lim float64, unit, msg, hint string),
) {
	type openMouth struct {
		label string
		sec   model.FuselageSection
	}

	for fi, f := range m.Geometry.Fuselages {
		if (!f.OpenNose && !f.OpenAft) || !vec3Finite(f.OriginCAD) || len(f.Sections) < 2 {
			continue
		}
		fid := componentLabel(f.ID, fmt.Sprintf("fuselage_%d", fi))
		var mouths []openMouth
		if f.OpenNose {
			mouths = append(mouths, openMouth{label: "open intake mouth (OpenNose)", sec: f.Sections[0]})
		}
		if f.OpenAft {
			mouths = append(mouths, openMouth{label: "open exhaust mouth (OpenAft)", sec: f.Sections[len(f.Sections)-1]})
		}

		for _, mouth := range mouths {
			effW, effH := effectiveSectionDims(mouth.sec)
			halfW := 0.5 * effW
			halfH := 0.5 * effH
			if !isFinite(halfW) || !isFinite(halfH) || halfW <= openApertureMinRadiusM || halfH <= openApertureMinRadiusM {
				continue
			}
			xLip := f.OriginCAD.X + mouth.sec.StationX
			yC := f.OriginCAD.Y
			zC := f.OriginCAD.Z + mouth.sec.CenterZ
			if !isFinite(xLip) || !isFinite(yC) || !isFinite(zC) {
				continue
			}

			for wi, w := range m.Geometry.Wings {
				if wi >= len(validWings) || !validWings[wi] {
					continue
				}
				bb := wingBBox(w)
				if bb.Max.X < xLip-openApertureAxialMarginM || bb.Min.X > xLip+openApertureAxialMarginM ||
					bb.Max.Y < yC-openApertureDiscFrac*halfW || bb.Min.Y > yC+openApertureDiscFrac*halfW ||
					bb.Max.Z < zC-openApertureDiscFrac*halfH || bb.Min.Z > zC+openApertureDiscFrac*halfH {
					continue
				}

				minRNorm := math.Inf(1)
				for _, st := range wingStrips(w) {
					dRootY := math.Abs(st.le0.Y - yC)
					dTipY := math.Abs(st.le1.Y - yC)
					if dRootY >= openApertureOuterRootFrac*halfW && dTipY >= dRootY-1e-6 &&
						(st.le0.Y-yC)*(st.le1.Y-yC) >= 0 {
						continue
					}

					const nSamples = 25
					for s := 0; s < nSamples; s++ {
						t := float64(s) / float64(nSamples-1)
						xLE := st.le0.X + t*(st.le1.X-st.le0.X)
						chord := st.c0 + t*(st.c1-st.c0)
						if xLE+chord < xLip-openApertureAxialMarginM || xLE > xLip+openApertureAxialMarginM {
							continue
						}
						sy := st.le0.Y + t*(st.le1.Y-st.le0.Y)
						sz := st.le0.Z + t*(st.le1.Z-st.le0.Z)
						ht := st.ht0 + t*(st.ht1-st.ht0)
						pts := [3][2]float64{
							{sy, sz},
							{sy + ht*st.ny, sz + ht*st.nz},
							{sy - ht*st.ny, sz - ht*st.nz},
						}
						for _, pt := range pts {
							rNorm := math.Hypot((pt[0]-yC)/halfW, (pt[1]-zC)/halfH)
							if rNorm < minRNorm {
								minRNorm = rNorm
							}
						}
					}
				}

				if minRNorm <= openApertureDiscFrac {
					wid := componentLabel(w.ID, fmt.Sprintf("wing_%d", wi))
					add(
						"BUILD-GEOM-006",
						"GEOMETRY",
						SeverityBlock,
						wid,
						minRNorm*100.0,
						openApertureDiscFrac*100.0,
						"%radius",
						fmt.Sprintf(
							"Lifting surface %s slices through %s of %s at X=%.2f m (penetrates to %.0f%% of aperture radius <= %.0f%%)",
							wid,
							mouth.label,
							fid,
							xLip,
							minRNorm*100.0,
							openApertureDiscFrac*100.0,
						),
						fmt.Sprintf(
							"Shift %s axially clear of X=%.2f m (+/-%.2f m) or start its root outside nacelle radius >= %.2f m",
							wid,
							xLip,
							openApertureAxialMarginM,
							openApertureOuterRootFrac*halfW,
						),
					)
				}
			}
		}
	}
}

func signPow(v, exp float64) float64 {
	if v == 0 {
		return 0
	}
	p := math.Pow(math.Abs(v), exp)
	if v < 0 {
		return -p
	}
	return p
}
