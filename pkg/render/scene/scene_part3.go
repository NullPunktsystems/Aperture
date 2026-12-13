package scene

import (
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	gjscene "github.com/NullPunktsystems/Gongjang-core/pkg/render/scene"
)

func appendMixedOpenClosedFuselage(
	mb *MeshBuffer,
	f model.FuselageSpec,
	nSeg int,
	compID uint32,
	panelID *uint32,
) {
	thickness := f.ShellThicknessM
	if thickness <= 0 {
		thickness = 0.035
	}
	const nArc = fuselageOpenSegs
	resolveArc := func(s model.FuselageSection) (float64, float64) {
		if open, st, en := f.EffectiveOpenArc(s); open {
			return st, en
		}
		return 180.0, 360.0
	}
	appendCockpitQuad := func(a, b, c, d math3d.Vec3) {
		pid := *panelID | gjscene.PanelFlagCockpitInterior
		appendTri(mb, a, b, c, compID, pid)
		appendTri(mb, a, c, d, compID, pid)
		*panelID++
	}
	appendBulkhead := func(s model.FuselageSection, inner []math3d.Vec3, faceAft bool) {
		center := math3d.Vec3{
			X: f.OriginCAD.X + s.StationX,
			Y: f.OriginCAD.Y,
			Z: f.OriginCAD.Z + s.CenterZ,
		}
		pid := *panelID | gjscene.PanelFlagCockpitInterior
		for k := 0; k < nArc; k++ {
			if faceAft {
				appendTri(mb, center, inner[k], inner[k+1], compID, pid)
			} else {
				appendTri(mb, center, inner[k+1], inner[k], compID, pid)
			}
		}
		*panelID++
	}
	appendCoamingTransition := func(
		s model.FuselageSection,
		startDeg, endDeg, openRunLen float64,
		outer, inner []math3d.Vec3,
		faceAft bool,
	) {
		complementSpanDeg := (startDeg + 360.0) - endDeg
		if complementSpanDeg <= 1.0 || complementSpanDeg >= 359.0 {
			appendBulkhead(s, inner, faceAft)
			return
		}
		recessDist := math.Min(0.12, openRunLen*0.18)
		recessSign := 1.0
		if !faceAft {
			recessSign = -1.0
		}

		xB := f.OriginCAD.X + s.StationX
		upperOut := make([]math3d.Vec3, nArc+1)
		bevelMid := make([]math3d.Vec3, nArc+1)
		sillIn := make([]math3d.Vec3, nArc+1)

		upperOut[0] = outer[nArc]
		upperOut[nArc] = outer[0]
		for k := 1; k < nArc; k++ {
			u := float64(k) / float64(nArc)
			th := (endDeg + u*complementSpanDeg) * math.Pi / 180.0
			y, z := EvaluateFuselageSectionPoint(s, th)
			upperOut[k] = math3d.Vec3{
				X: xB,
				Y: f.OriginCAD.Y + y,
				Z: f.OriginCAD.Z + s.CenterZ + z,
			}
		}

		for k := 0; k <= nArc; k++ {
			u := float64(k) / float64(nArc)
			sinU := math.Sin(math.Pi * u)
			sillY := inner[nArc].Y + u*(inner[0].Y-inner[nArc].Y)
			sillZ := inner[nArc].Z + u*(inner[0].Z-inner[nArc].Z)
			sillIn[k] = math3d.Vec3{
				X: xB + recessSign*recessDist*sinU,
				Y: sillY,
				Z: sillZ,
			}
			bevelMid[k] = math3d.Vec3{
				X: xB + recessSign*recessDist*0.45*sinU,
				Y: 0.5 * (upperOut[k].Y + sillIn[k].Y),
				Z: sillIn[k].Z + 0.62*(upperOut[k].Z-sillIn[k].Z),
			}
		}

		// 2-step sloped/beveled coaming collar sealing the exposed closed upper arch
		// cleanly down to the recessed inner cockpit sill.
		for k := 0; k < nArc; k++ {
			if faceAft {
				appendQuad(mb, upperOut[k], upperOut[k+1], bevelMid[k+1], bevelMid[k], compID, panelID)
				appendQuad(mb, bevelMid[k], bevelMid[k+1], sillIn[k+1], sillIn[k], compID, panelID)
			} else {
				appendQuad(mb, upperOut[k], bevelMid[k], bevelMid[k+1], upperOut[k+1], compID, panelID)
				appendQuad(mb, bevelMid[k], sillIn[k], sillIn[k+1], bevelMid[k+1], compID, panelID)
			}
		}

		// Flush lower bulkhead below the coaming sill + underside of the recessed glare-shield lip.
		bulkheadCenter := math3d.Vec3{
			X: xB,
			Y: f.OriginCAD.Y,
			Z: f.OriginCAD.Z + s.CenterZ,
		}
		pid := *panelID | gjscene.PanelFlagCockpitInterior
		for k := 0; k < nArc; k++ {
			if faceAft {
				appendTri(mb, bulkheadCenter, sillIn[k], sillIn[k+1], compID, pid)
				appendTri(mb, bulkheadCenter, inner[k], inner[k+1], compID, pid)
			} else {
				appendTri(mb, bulkheadCenter, sillIn[k+1], sillIn[k], compID, pid)
				appendTri(mb, bulkheadCenter, inner[k+1], inner[k], compID, pid)
			}
		}
		*panelID++
	}
	flangeW := math.Min(thickness*0.45, 0.018)
	flangeDrop := math.Min(thickness*0.40, 0.016)
	coamingFlangePts := func(inPt math3d.Vec3, inwardSign float64) (flange, ret math3d.Vec3) {
		flange = math3d.Vec3{
			X: inPt.X,
			Y: inPt.Y + inwardSign*flangeW,
			Z: inPt.Z - flangeDrop*0.25,
		}
		ret = math3d.Vec3{
			X: inPt.X,
			Y: inPt.Y,
			Z: inPt.Z - flangeDrop,
		}
		return flange, ret
	}

	n := len(f.Sections)
	spanOpen := make([]bool, n-1)
	for i := 0; i < n-1; i++ {
		if f.Sections[i].OpenLoop && f.Sections[i+1].OpenLoop {
			spanOpen[i] = true
		}
	}
	// If only isolated single stations have OpenLoop, open their trailing span so the cutout renders.
	anySpanOpen := false
	for _, op := range spanOpen {
		if op {
			anySpanOpen = true
			break
		}
	}
	if !anySpanOpen {
		for i := 0; i < n-1; i++ {
			if f.Sections[i].OpenLoop || f.Sections[i+1].OpenLoop {
				spanOpen[i] = true
			}
		}
	}

	// Partition bays into maximal contiguous runs of identical open/closed state so
	// cubic axial splines never smear across cockpit bulkhead boundaries.
	for runStart := 0; runStart < n-1; {
		isOpen := spanOpen[runStart]
		runEnd := runStart
		for runEnd+1 < n-1 && spanOpen[runEnd+1] == isOpen {
			runEnd++
		}
		runSecs := f.Sections[runStart : runEnd+2]

		if !isOpen {
			rs := newClosedRunSplines(runSecs, nSeg)
			prev := make([]math3d.Vec3, nSeg)
			cur := make([]math3d.Vec3, nSeg)
			rs.evalClosedRingInto(f.OriginCAD, 0, 0.0, nSeg, prev)
			for b := 0; b <= runEnd-runStart; b++ {
				endIsPole := isSceneFuselagePoleSection(runSecs[b+1])
				var endPole math3d.Vec3
				if endIsPole {
					rs.evalClosedRingInto(f.OriginCAD, b, 1.0, nSeg, cur)
					endPole, _ = ringCenterAndMaxRadius3D(cur)
				}
				subs := baySubdivisions(f, runSecs[b], runSecs[b+1], runStart+b)
				for sub := 1; sub <= subs; sub++ {
					t := float64(sub) / float64(subs)
					rs.evalClosedRingInto(f.OriginCAD, b, t, nSeg, cur)
					prevPole := isCollapsedRing3D(prev) || isPoleRing3D(prev)
					curPole := isCollapsedRing3D(cur) || isPoleRing3D(cur)
					if prevPole && !curPole && t < 1.0 {
						pole, _ := ringCenterAndMaxRadius3D(prev)
						if !poleFanWellConditioned(pole, cur) {
							continue
						}
					}
					if endIsPole && !curPole && t < 1.0 && !poleFanWellConditioned(endPole, cur) {
						continue
					}
					switch {
					case prevPole && curPole:
					case prevPole:
						pole, _ := ringCenterAndMaxRadius3D(prev)
						pid := *panelID
						for k := 0; k < nSeg; k++ {
							kn := (k + 1) % nSeg
							appendTri(mb, pole, cur[kn], cur[k], compID, pid)
						}
						*panelID++
					case curPole:
						pole, _ := ringCenterAndMaxRadius3D(cur)
						pid := *panelID
						for k := 0; k < nSeg; k++ {
							kn := (k + 1) % nSeg
							appendTri(mb, prev[k], prev[kn], pole, compID, pid)
						}
						*panelID++
					default:
						for k := 0; k < nSeg; k++ {
							kn := (k + 1) % nSeg
							appendQuad(mb, prev[k], prev[kn], cur[kn], cur[k], compID, panelID)
						}
					}
					prev, cur = cur, prev
				}
			}
			runStart = runEnd + 1
			continue
		}

		// Open run: resolve arc angles across every station in the run.
		m := len(runSecs)
		startDegs := make([]float64, m)
		endDegs := make([]float64, m)
		for j, s := range runSecs {
			startDegs[j], endDegs[j] = resolveArc(s)
		}
		for j := 0; j < m-1; j++ {
			if !runSecs[j].OpenLoop && runSecs[j+1].OpenLoop {
				startDegs[j], endDegs[j] = startDegs[j+1], endDegs[j+1]
			} else if runSecs[j].OpenLoop && !runSecs[j+1].OpenLoop {
				startDegs[j+1], endDegs[j+1] = startDegs[j], endDegs[j]
			}
		}

		rs := newOpenRunSplines(runSecs, startDegs, endDegs, nArc)
		prevOut, prevIn := rs.evalOpenArcPair(f.OriginCAD, 0, 0.0, startDegs[0], endDegs[0], thickness, nArc)
		openRunLen := math.Abs(runSecs[m-1].StationX - runSecs[0].StationX)

		// Forward transition: seamless sloped coaming collar when preceded by a closed run,
		// or simple end-cap bulkhead when the fuselage begins open.
		if runStart > 0 {
			appendCoamingTransition(
				runSecs[0],
				startDegs[0],
				endDegs[0],
				openRunLen,
				prevOut,
				prevIn,
				true,
			)
		} else {
			appendBulkhead(runSecs[0], prevIn, true)
			for k := 0; k < nArc; k++ {
				appendQuad(mb, prevIn[k], prevIn[k+1], prevOut[k+1], prevOut[k], compID, panelID)
			}
		}

		// Close front triangular ends of the longitudinal coaming trim flanges.
		pLFlange, pLRet := coamingFlangePts(prevIn[0], 1.0)
		pRFlange, pRRet := coamingFlangePts(prevIn[nArc], -1.0)
		pidFlange := *panelID
		appendTri(mb, prevIn[0], pLRet, pLFlange, compID, pidFlange)
		appendTri(mb, prevIn[nArc], pRFlange, pRRet, compID, pidFlange)
		*panelID++

		kL := nArc / 4
		kR := nArc - kL
		for b := 0; b <= runEnd-runStart; b++ {
			subs := baySubdivisions(f, runSecs[b], runSecs[b+1], runStart+b)
			for sub := 1; sub <= subs; sub++ {
				t := float64(sub) / float64(subs)
				stDeg := startDegs[b] + t*(startDegs[b+1]-startDegs[b])
				enDeg := endDegs[b] + t*(endDegs[b+1]-endDegs[b])
				curOut, curIn := rs.evalOpenArcPair(f.OriginCAD, b, t, stDeg, enDeg, thickness, nArc)
				for k := 0; k < nArc; k++ {
					// Outer skin (outward CCW)
					appendQuad(mb, prevOut[k], prevOut[k+1], curOut[k+1], curOut[k], compID, panelID)
					// Inner cockpit wall (inward CCW, tagged as cockpit interior)
					appendCockpitQuad(prevIn[k+1], prevIn[k], curIn[k], curIn[k+1])
				}
				// Longitudinal cockpit coaming rim caps + subtle inward trim flanges sealed to inner wall
				appendQuad(mb, prevIn[0], prevOut[0], curOut[0], curIn[0], compID, panelID)
				appendQuad(mb, prevOut[nArc], prevIn[nArc], curIn[nArc], curOut[nArc], compID, panelID)

				cLFlange, cLRet := coamingFlangePts(curIn[0], 1.0)
				appendQuad(mb, pLFlange, prevIn[0], curIn[0], cLFlange, compID, panelID)
				appendQuad(mb, pLRet, pLFlange, cLFlange, cLRet, compID, panelID)

				cRFlange, cRRet := coamingFlangePts(curIn[nArc], -1.0)
				appendQuad(mb, prevIn[nArc], pRFlange, cRFlange, curIn[nArc], compID, panelID)
				appendQuad(mb, pRFlange, pRRet, cRRet, cRFlange, compID, panelID)

				// Recessed inner cockpit tub floor spanning lower quarter points
				if kR > kL {
					appendCockpitQuad(prevIn[kL], curIn[kL], curIn[kR], prevIn[kR])
				}
				prevOut, prevIn = curOut, curIn
				pLFlange, pLRet = cLFlange, cLRet
				pRFlange, pRRet = cRFlange, cRRet
			}
		}

		// Close aft triangular ends of the longitudinal coaming trim flanges.
		pidFlange = *panelID
		appendTri(mb, prevIn[0], pLFlange, pLRet, compID, pidFlange)
		appendTri(mb, prevIn[nArc], pRRet, pRFlange, compID, pidFlange)
		*panelID++

		// Aft transition: seamless sloped coaming collar when followed by a closed run,
		// or simple end-cap bulkhead when the fuselage ends open.
		if runEnd < n-2 {
			appendCoamingTransition(
				runSecs[m-1],
				startDegs[m-1],
				endDegs[m-1],
				openRunLen,
				prevOut,
				prevIn,
				false,
			)
		} else {
			appendBulkhead(runSecs[m-1], prevIn, false)
			for k := 0; k < nArc; k++ {
				appendQuad(mb, prevOut[k], prevOut[k+1], prevIn[k+1], prevIn[k], compID, panelID)
			}
		}

		runStart = runEnd + 1
	}

	if !spanOpen[0] {
		appendFuselageEndCap(mb, f, f.Sections[0], nSeg, false, f.EffectiveFrontCapType(), compID, panelID)
	}
	if !spanOpen[n-2] {
		appendFuselageEndCap(mb, f, f.Sections[n-1], nSeg, true, f.EffectiveRearCapType(), compID, panelID)
	}
}

func fuselageHasContour(f model.FuselageSpec) bool {
	for _, s := range f.Sections {
		if len(s.ContourYZ) >= 3 {
			return true
		}
	}
	return false
}

const sceneFuselagePoleMaxDimM = 0.002

func isCollapsedRing3D(ring []math3d.Vec3) bool {
	if len(ring) == 0 {
		return false
	}
	p0 := ring[0]
	for _, p := range ring[1:] {
		if p.Dist(p0) > 1e-7 {
			return false
		}
	}
	return true
}

func isSceneFuselagePoleSection(s model.FuselageSection) bool {
	if s.Shape == "point" {
		return true
	}
	if len(s.ContourYZ) >= 3 {
		return model.FuselageSectionMaxRadius(s) <= sceneFuselagePoleMaxDimM
	}
	return s.Width <= sceneFuselagePoleMaxDimM && s.Height <= sceneFuselagePoleMaxDimM
}

func appendPoleFanCap(
	mb *MeshBuffer,
	f model.FuselageSpec,
	s model.FuselageSection,
	ring []math3d.Vec3,
	isAft bool,
	compID uint32,
	panelID *uint32,
) {
	nSeg := len(ring)
	if nSeg < 3 {
		return
	}
	poleLocalY, poleLocalZ := model.FuselageSectionLocalCenterYZ(s)
	pole := math3d.Vec3{
		X: f.OriginCAD.X + s.StationX,
		Y: f.OriginCAD.Y + poleLocalY,
		Z: f.OriginCAD.Z + s.CenterZ + poleLocalZ,
	}
	pid := *panelID
	for k := 0; k < nSeg; k++ {
		kn := (k + 1) % nSeg
		if isAft {
			appendTri(mb, ring[k], ring[kn], pole, compID, pid)
		} else {
			appendTri(mb, pole, ring[kn], ring[k], compID, pid)
		}
	}
	*panelID++
}

// appendClosedCap closes a closed fuselage nose (-X) or aft (+X) station ring
// using a clean watertight pole fan for tiny/pointed end stations (<= 2 mm) or
// deterministic 2D ear-clipping triangulation for arbitrary convex/concave rings.
func appendClosedCap(
	mb *MeshBuffer,
	f model.FuselageSpec,
	s model.FuselageSection,
	nSeg int,
	isAft bool,
	compID uint32,
	panelID *uint32,
) {
	if nSeg < 3 || isSceneFuselagePoleSection(s) {
		return
	}
	x := f.OriginCAD.X + s.StationX
	yz := evalClosedSectionYZ(s, nSeg, fuselageHasContour(f))
	ring := make([]math3d.Vec3, nSeg)
	for k := 0; k < nSeg; k++ {
		ring[k] = math3d.Vec3{
			X: x,
			Y: f.OriginCAD.Y + yz[k][0],
			Z: f.OriginCAD.Z + s.CenterZ + yz[k][1],
		}
	}
	if isCollapsedRing3D(ring) || isPoleRing3D(ring) {
		return
	}
	tris := triangulatePolygonYZ(yz)
	if len(tris) == 0 {
		appendPoleFanCap(mb, f, s, ring, isAft, compID, panelID)
		return
	}
	pid := *panelID
	for _, t := range tris {
		if isAft {
			appendTri(mb, ring[t[0]], ring[t[1]], ring[t[2]], compID, pid)
		} else {
			appendTri(mb, ring[t[0]], ring[t[2]], ring[t[1]], compID, pid)
		}
	}
	*panelID++
}

func appendFuselageEndCap(
	mb *MeshBuffer,
	f model.FuselageSpec,
	s model.FuselageSection,
	nSeg int,
	isAft bool,
	capType string,
	compID uint32,
	panelID *uint32,
) {
	switch capType {
	case model.FuselageCapOpen:
		appendFuselageEndShroud(mb, f, s, nSeg, isAft, compID, panelID)
	case model.FuselageCapPoint, model.FuselageCapRound, model.FuselageCapOgive:
		var capLen float64
		if isAft {
			capLen = f.EffectiveRearCapLenM()
		} else {
			capLen = f.EffectiveFrontCapLenM()
		}
		if capLen > 1e-6 && model.FuselageSectionMaxRadius(s) > 1e-4 {
			appendFuselageProfileCap(mb, f, s, nSeg, isAft, capType, capLen, compID, panelID)
			return
		}
		appendClosedCap(mb, f, s, nSeg, isAft, compID, panelID)
	default:
		appendClosedCap(mb, f, s, nSeg, isAft, compID, panelID)
	}
}

func appendFuselageProfileCap(
	mb *MeshBuffer,
	f model.FuselageSpec,
	s model.FuselageSection,
	nSeg int,
	isAft bool,
	capType string,
	capLenM float64,
	compID uint32,
	panelID *uint32,
) {
	ts := model.FuselageCapSampleTs(capType)
	if nSeg < 3 || len(ts) == 0 || capLenM <= 1e-6 {
		return
	}
	rMax := model.FuselageSectionMaxRadius(s)
	if rMax <= 1e-4 {
		return
	}
	lOverR := capLenM / rMax
	baseYZ := evalClosedSectionYZ(s, nSeg, fuselageHasContour(f))
	poleLocalY, poleLocalZ := model.FuselageSectionLocalCenterYZ(s)
	baseX := f.OriginCAD.X + s.StationX
	baseY := f.OriginCAD.Y
	baseZ := f.OriginCAD.Z + s.CenterZ

	prev := make([]math3d.Vec3, nSeg)
	for k := 0; k < nSeg; k++ {
		prev[k] = math3d.Vec3{
			X: baseX,
			Y: baseY + baseYZ[k][0],
			Z: baseZ + baseYZ[k][1],
		}
	}
	cur := make([]math3d.Vec3, nSeg)

	for _, t := range ts {
		capSec := model.BuildFuselageCapSection(s, capType, capLenM, isAft, t)
		x := f.OriginCAD.X + capSec.StationX
		scale := model.FuselageCapProfileScale(capType, t, lOverR)
		if t >= 1.0-1e-9 || scale <= 1e-6 {
			pole := math3d.Vec3{
				X: x,
				Y: baseY + poleLocalY,
				Z: baseZ + poleLocalZ,
			}
			pid := *panelID
			for k := 0; k < nSeg; k++ {
				kn := (k + 1) % nSeg
				if isAft {
					appendTri(mb, prev[k], prev[kn], pole, compID, pid)
				} else {
					appendTri(mb, pole, prev[kn], prev[k], compID, pid)
				}
			}
			*panelID++
			return
		}
		for k := 0; k < nSeg; k++ {
			cur[k] = math3d.Vec3{
				X: x,
				Y: baseY + poleLocalY + scale*(baseYZ[k][0]-poleLocalY),
				Z: baseZ + poleLocalZ + scale*(baseYZ[k][1]-poleLocalZ),
			}
		}
		for k := 0; k < nSeg; k++ {
			kn := (k + 1) % nSeg
			if isAft {
				appendQuad(mb, prev[k], prev[kn], cur[kn], cur[k], compID, panelID)
			} else {
				appendQuad(mb, cur[k], cur[kn], prev[kn], prev[k], compID, panelID)
			}
		}
		prev, cur = cur, prev
	}
}

func closedBayParams(f model.FuselageSpec, bayIdx int) []float64 {
	subs := baySubdivisions(f, f.Sections[bayIdx], f.Sections[bayIdx+1], bayIdx)
	ts := make([]float64, 0, subs+2)
	addStartGuard := bayIdx == 0 && f.EffectiveFrontCapType() == model.FuselageCapOpen
	addEndGuard := bayIdx == len(f.Sections)-2 && f.EffectiveRearCapType() == model.FuselageCapOpen
	if addStartGuard && 0.015 < 1.0/float64(subs) {
		ts = append(ts, 0.015)
	}
	for sub := 1; sub <= subs; sub++ {
		t := float64(sub) / float64(subs)
		if addEndGuard && sub == subs && 0.985 > float64(subs-1)/float64(subs) {
			ts = append(ts, 0.985)
		}
		ts = append(ts, t)
	}
	return ts
}

// appendOpenThroughTubeShrouds builds watertight aerodynamic nose and aft lips
// bridged by a continuous end-to-end inner wall with zero interior gap.
func appendOpenThroughTubeShrouds(
	mb *MeshBuffer,
	f model.FuselageSpec,
	rs *fuselageRunSplines,
	nSeg int,
	compID uint32,
	panelID *uint32,
) {
	s0 := f.Sections[0]
	sLast := f.Sections[len(f.Sections)-1]
	fusLen := math.Abs(sLast.StationX - s0.StationX)
	if nSeg < 3 || fusLen < 0.04 {
		return
	}

	clampThick := func(s model.FuselageSection, defT float64) float64 {
		t := defT
		if f.ShellThicknessM >= 0.012 {
			t = f.ShellThicknessM
		} else if f.ShellThicknessM > 0 {
			t = math.Max(f.ShellThicknessM, defT)
		}
		maxT := math.Min(s.Width, s.Height) * 0.14
		if maxT > 0.01 && t > maxT {
			t = maxT
		}
		return t
	}
	thickNose := clampThick(s0, 0.048)
	thickAft := clampThick(sLast, 0.032)
	lipLenNose := math.Min(thickNose*1.35, fusLen*0.18)
	lipLenAft := math.Min(thickAft*1.35, fusLen*0.18)

	xNose := f.OriginCAD.X + s0.StationX
	xAft := f.OriginCAD.X + sLast.StationX
	// Keep the inner throat lip crease > 50 deg against the cylindrical inner wall
	// so 42-deg auto-smooth normal splitting isolates rim normals from the cavity wall.
	xNoseThroat := math.Min(xNose-lipLenNose*0.16, xAft-1e-3)
	xAftThroat := math.Max(xAft+lipLenAft*0.24, xNoseThroat+1e-3)

	type lipStep struct {
		x         float64
		insetFrac float64
	}
	buildLipRings := func(s model.FuselageSection, thick float64, steps []lipStep) [][]math3d.Vec3 {
		yz := evalClosedSectionYZ(s, nSeg, fuselageHasContour(f))
		fullIn := insetClosedRingYZ(yz, thick)
		rings := make([][]math3d.Vec3, len(steps))
		for r, st := range steps {
			rings[r] = make([]math3d.Vec3, nSeg)
			for k := 0; k < nSeg; k++ {
				yr := yz[k][0] + st.insetFrac*(fullIn[k][0]-yz[k][0])
				zr := yz[k][1] + st.insetFrac*(fullIn[k][1]-yz[k][1])
				rings[r][k] = math3d.Vec3{
					X: st.x,
					Y: f.OriginCAD.Y + yr,
					Z: f.OriginCAD.Z + s.CenterZ + zr,
				}
			}
		}
		return rings
	}

	noseRings := buildLipRings(s0, thickNose, []lipStep{
		{x: xNose, insetFrac: 0.0},
		{x: xNose - lipLenNose*0.28, insetFrac: 0.20},
		{x: xNose - lipLenNose*0.34, insetFrac: 0.62},
		{x: xNoseThroat, insetFrac: 1.00},
	})
	for r := 0; r < len(noseRings)-1; r++ {
		a, b := noseRings[r], noseRings[r+1]
		for k := 0; k < nSeg; k++ {
			kn := (k + 1) % nSeg
			appendQuad(mb, a[kn], a[k], b[k], b[kn], compID, panelID)
		}
	}

	aftRings := buildLipRings(sLast, thickAft, []lipStep{
		{x: xAft, insetFrac: 0.0},
		{x: xAft + lipLenAft*0.36, insetFrac: 0.36},
		{x: xAft + lipLenAft*0.36, insetFrac: 0.78},
		{x: xAftThroat, insetFrac: 1.00},
	})
	for r := 0; r < len(aftRings)-1; r++ {
		a, b := aftRings[r], aftRings[r+1]
		for k := 0; k < nSeg; k++ {
			kn := (k + 1) % nSeg
			appendQuad(mb, a[k], a[kn], b[kn], b[k], compID, panelID)
		}
	}

	// Bridge continuously from nose inner throat through every interior station to aft inner throat.
	prevIn := noseRings[len(noseRings)-1]
	tmpOuter := make([]math3d.Vec3, nSeg)
	for i := 0; i < len(f.Sections)-1; i++ {
		if strings.EqualFold(f.Sections[i].PanelMaterial, "hole") {
			continue
		}
		ts := closedBayParams(f, i)
		for _, t := range ts {
			rs.evalClosedRingInto(f.OriginCAD, i, t, nSeg, tmpOuter)
			x := tmpOuter[0].X
			if x <= xNoseThroat+1e-3 || x >= xAftThroat-1e-3 {
				continue
			}
			u := (x - xNose) / fusLen
			if u < 0 {
				u = 0
			} else if u > 1 {
				u = 1
			}
			thick := thickNose + u*(thickAft-thickNose)
			cz := f.OriginCAD.Z + rs.czSpline.evalBay(i, t)
			offY := f.Sections[i].OffsetY + t*(f.Sections[i+1].OffsetY-f.Sections[i].OffsetY)
			curIn := insetClosedRing(tmpOuter, f.OriginCAD.Y+offY, cz, thick)
			for k := 0; k < nSeg; k++ {
				kn := (k + 1) % nSeg
				appendQuad(mb, prevIn[kn], prevIn[k], curIn[k], curIn[kn], compID, panelID)
			}
			prevIn = curIn
		}
	}
	aftThroat := aftRings[len(aftRings)-1]
	for k := 0; k < nSeg; k++ {
		kn := (k + 1) % nSeg
		appendQuad(mb, prevIn[kn], prevIn[k], aftThroat[k], aftThroat[kn], compID, panelID)
	}
}

// appendFuselageEndShroud lofts an aerodynamic multi-step lip (smooth rounded
// intake cowl on OpenNose, crisp machined bevel on OpenAft) transitioning into
// a recessed internal shroud tunnel (omitting any flat disc cap).
func appendFuselageEndShroud(
	mb *MeshBuffer,
	f model.FuselageSpec,
	s model.FuselageSection,
	nSeg int,
	isAft bool,
	compID uint32,
	panelID *uint32,
) {
	if nSeg < 3 || (len(s.ContourYZ) < 3 && (s.Width <= 0.02 || s.Height <= 0.02)) {
		return
	}
	fusLen := math.Abs(f.Sections[len(f.Sections)-1].StationX - f.Sections[0].StationX)
	depth := 0.55
	if !isAft {
		depth = 0.68
	}
	if fusLen > 0 && depth > fusLen*0.40 {
		depth = fusLen * 0.40
	}
	if depth < 0.04 {
		return
	}
	// Real aerodynamic intake cowls and exhaust shrouds have double-wall structural lip
	// fairings (42-55 mm thick with anti-ice / acoustic cavity), not 3 mm paper-thin edges.
	thick := math.Max(f.ShellThicknessM, 0.048)
	if isAft {
		thick = math.Max(f.ShellThicknessM, 0.032)
	}
	maxThick := math.Min(s.Width, s.Height) * 0.14
	if maxThick > 0.01 && thick > maxThick {
		thick = maxThick
	}
	lipLen := math.Min(thick*1.35, depth*0.28)

	xEnd := f.OriginCAD.X + s.StationX
	xDeep := xEnd - depth
	if !isAft {
		xDeep = xEnd + depth
	}

	type lipProfileRing struct {
		x         float64
		insetFrac float64
		useDeep   bool
	}
	var profile []lipProfileRing
	if isAft {
		// Crisp beveled nozzle lip with > 50-deg inner throat crease so 42-deg auto-smooth
		// cleanly splits rim normals from the cylindrical shroud tunnel.
		xGuard := math.Max(xEnd-math.Min(0.03, depth*0.15), xDeep+1e-3)
		profile = []lipProfileRing{
			{x: xEnd, insetFrac: 0.0},
			{x: xEnd + lipLen*0.36, insetFrac: 0.36},
			{x: xEnd + lipLen*0.36, insetFrac: 0.78},
			{x: xEnd + lipLen*0.24, insetFrac: 1.00},
			{x: xGuard, insetFrac: 1.00},
			{x: xDeep, insetFrac: 1.00, useDeep: true},
		}
	} else {
		// Smooth rounded aerodynamic intake cowl edge with > 55-deg throat crease + guard ring.
		xThroat := math.Min(xEnd-lipLen*0.16, xDeep-2e-3)
		xGuard := math.Min(xEnd+math.Min(0.03, depth*0.15), xDeep-1e-3)
		profile = []lipProfileRing{
			{x: xEnd, insetFrac: 0.0},
			{x: xEnd - lipLen*0.28, insetFrac: 0.20},
			{x: xEnd - lipLen*0.34, insetFrac: 0.62},
			{x: xThroat, insetFrac: 1.00},
			{x: xGuard, insetFrac: 1.00},
			{x: xDeep, insetFrac: 1.00, useDeep: true},
		}
	}

	yz := evalClosedSectionYZ(s, nSeg, fuselageHasContour(f))
	lipIn := insetClosedRingYZ(yz, thick)
	deepIn := insetClosedRingYZ(yz, thick*1.20)
	rings := make([][]math3d.Vec3, len(profile))
	for r, pr := range profile {
		rings[r] = make([]math3d.Vec3, nSeg)
		for k := 0; k < nSeg; k++ {
			var yr, zr float64
			if pr.useDeep {
				yr, zr = deepIn[k][0], deepIn[k][1]
			} else {
				yr = yz[k][0] + pr.insetFrac*(lipIn[k][0]-yz[k][0])
				zr = yz[k][1] + pr.insetFrac*(lipIn[k][1]-yz[k][1])
			}
			rings[r][k] = math3d.Vec3{
				X: pr.x,
				Y: f.OriginCAD.Y + yr,
				Z: f.OriginCAD.Z + s.CenterZ + zr,
			}
		}
	}

	for r := 0; r < len(rings)-1; r++ {
		a, b := rings[r], rings[r+1]
		for k := 0; k < nSeg; k++ {
			kn := (k + 1) % nSeg
			if isAft {
				appendQuad(mb, a[k], a[kn], b[kn], b[k], compID, panelID)
			} else {
				appendQuad(mb, a[kn], a[k], b[k], b[kn], compID, panelID)
			}
		}
	}
}

func effectiveWingDihedrals(w model.WingSpec) []float64 {
	dih := make([]float64, len(w.Sections))
	allZero := true
	for i, sec := range w.Sections {
		dih[i] = sec.Dihedral
		if math.Abs(sec.Dihedral) >= 1e-9 {
			allZero = false
		}
	}
	if allZero {
		if w.Role == "vstab" || (w.Role == "vtail" && !w.Symmetric) {
			for i := range dih {
				dih[i] = math.Pi * 0.5
			}
			return dih
		}
		if w.Role == "vtail" && w.Symmetric {
			for i := range dih {
				dih[i] = math.Pi * 0.25
			}
			return dih
		}
	}
	if len(dih) >= 2 && math.Abs(dih[0]) < 1e-9 && math.Abs(dih[1]) >= 1e-9 {
		dih[0] = dih[1]
	}
	if len(dih) == 2 && math.Abs(dih[1]) < 1e-9 && math.Abs(dih[0]) >= 1e-9 {
		dih[1] = dih[0]
	}
	return dih
}

func evalAirfoilProfile(spec model.AirfoilSpec, chord float64, us []float64) (zUpper, zLower []float64) {
	n := len(us)
	zUpper = make([]float64, n)
	zLower = make([]float64, n)
	evalAirfoilProfileInto(spec, chord, us, zUpper, zLower)
	return zUpper, zLower
}

func evalAirfoilProfileInto(spec model.AirfoilSpec, chord float64, us, zUpper, zLower []float64) {
	n := len(us)
	if n == 0 {
		return
	}

	tc := 0.10
	var maxCamber, camberPos float64
	if spec.ThickMax > 0.01 && spec.ThickMax < 0.40 {
		tc = spec.ThickMax
	} else if len(spec.Code) == 4 && (spec.Type == "naca4" || spec.Type == "") {
		d0, d1, d2, d3 := spec.Code[0]-'0', spec.Code[1]-'0', spec.Code[2]-'0', spec.Code[3]-'0'
		if d0 <= 9 && d1 <= 9 && d2 <= 9 && d3 <= 9 {
			tCode := float64(int(d2)*10+int(d3)) / 100.0
			if tCode > 0.01 && tCode < 0.40 {
				tc = tCode
			}
			maxCamber = float64(d0) / 100.0
			camberPos = float64(d1) / 10.0
		}
	}

	thick := math.Max(chord*tc, 0.04)
	kind := strings.ToLower(strings.TrimSpace(spec.Type))

	for j, u := range us {
		var yt float64
		switch kind {
		case "diamond":
			if u <= 0.5 {
				yt = thick * u
			} else {
				yt = thick * (1.0 - u)
			}
		case "biconvex":
			yt = 2.0 * thick * u * (1.0 - u)
		default:
			// Closed-TE NACA 4-digit thickness distribution (smooth circular LE via sqrt(u)).
			u2 := u * u
			u3 := u2 * u
			u4 := u2 * u2
			yt = 5.0 * thick * (0.2969*math.Sqrt(u) - 0.1260*u - 0.3516*u2 + 0.2843*u3 - 0.1036*u4)
			if yt < 0 {
				yt = 0
			}
		}

		var yc float64
		if maxCamber > 0 && camberPos > 0.05 && camberPos < 0.95 {
			if u < camberPos {
				yc = chord * (maxCamber / (camberPos * camberPos)) * (2.0*camberPos*u - u*u)
			} else {
				om := 1.0 - camberPos
				yc = chord * (maxCamber / (om * om)) * ((1.0 - 2.0*camberPos) + 2.0*camberPos*u - u*u)
			}
		}

		zUpper[j] = yc + yt
		zLower[j] = yc - yt
	}
	if us[0] <= 1e-9 {
		zUpper[0], zLower[0] = 0, 0
	}
	if us[n-1] >= 1.0-1e-9 {
		zUpper[n-1], zLower[n-1] = 0, 0
	}
}

var wingChordBaseU = func() []float64 {
	raw := make([]float64, wingAirfoilChordPts)
	for j := 0; j < wingAirfoilChordPts; j++ {
		theta := math.Pi * float64(j) / float64(wingAirfoilChordPts-1)
		raw[j] = 0.5 * (1.0 - math.Cos(theta))
	}
	raw[0] = 0.0
	raw[wingAirfoilChordPts-1] = 1.0
	return raw
}()
