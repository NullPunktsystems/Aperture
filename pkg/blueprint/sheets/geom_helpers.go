package sheets

import (
	"math"
	"sort"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/geom/airfoil"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

type wingStationMetrics struct {
	spanYMM          float64
	xLEMM            float64
	xTEMM            float64
	chordMM          float64
	sweepDeg         float64
	dihedralDeg      float64
	twistDeg         float64
	airfoilSpec      model.AirfoilSpec
	airfoilCode      string
	thickRatio       float64
	tMaxMM           float64
	frontSparDepthMM float64
	rearSparDepthMM  float64
}

func isFinite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

func finiteOr(v, fallback float64) float64 {
	if isFinite(v) {
		return v
	}
	return fallback
}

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

func lerp(a, b, t float64) float64 { return a + (b-a)*t }

func truncateASCII(s string, maxLen int) string {
	if maxLen <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	return string(runes[:maxLen])
}

func selectEvenlySpacedIndices(n, maxCount int) []int {
	if n <= 0 || maxCount <= 0 {
		return []int{}
	}
	if n <= maxCount {
		out := make([]int, n)
		for i := range n {
			out[i] = i
		}
		return out
	}
	out := make([]int, maxCount)
	for i := range maxCount {
		idx := int(math.Round(float64(i) * float64(n-1) / float64(maxCount-1)))
		if idx >= n {
			idx = n - 1
		}
		out[i] = idx
	}
	return out
}

func sortedFuselageSections(in []model.FuselageSection) []model.FuselageSection {
	out := make([]model.FuselageSection, len(in))
	copy(out, in)
	sort.SliceStable(out, func(i, j int) bool {
		return finiteOr(out[i].StationX, 0) < finiteOr(out[j].StationX, 0)
	})
	return out
}

func expandFuselageCapSections(f model.FuselageSpec) []model.FuselageSection {
	secs := sortedFuselageSections(f.Sections)
	if len(secs) < 2 {
		return secs
	}
	firstSec := secs[0]
	lastSec := secs[len(secs)-1]

	frontCap := f.EffectiveFrontCapType()
	frontLen := f.EffectiveFrontCapLenM()
	var frontUs []float64
	if !firstSec.OpenLoop && model.FuselageCapHasLength(frontCap) && frontLen > 1e-6 && model.FuselageSectionMaxRadius(firstSec) > 1e-4 {
		frontUs = model.FuselageCapSampleUs(frontCap)
	}

	rearCap := f.EffectiveRearCapType()
	rearLen := f.EffectiveRearCapLenM()
	var rearUs []float64
	if !lastSec.OpenLoop && model.FuselageCapHasLength(rearCap) && rearLen > 1e-6 && model.FuselageSectionMaxRadius(lastSec) > 1e-4 {
		rearUs = model.FuselageCapSampleUs(rearCap)
	}

	if len(frontUs) == 0 && len(rearUs) == 0 {
		return secs
	}
	out := make([]model.FuselageSection, 0, len(frontUs)+len(secs)+len(rearUs))
	for k := len(frontUs) - 1; k >= 0; k-- {
		out = append(out, model.BuildFuselageCapSectionParametric(firstSec, frontCap, frontLen, false, frontUs[k]))
	}
	out = append(out, secs...)
	for _, u := range rearUs {
		out = append(out, model.BuildFuselageCapSectionParametric(lastSec, rearCap, rearLen, true, u))
	}
	return out
}

func rotatePointAroundXAxis(p math3d.Vec3, axisY, axisZ, angleRad float64) math3d.Vec3 {
	s, c := math.Sincos(angleRad)
	dy := p.Y - axisY
	dz := p.Z - axisZ
	return math3d.Vec3{
		X: p.X,
		Y: axisY + dy*c - dz*s,
		Z: axisZ + dy*s + dz*c,
	}
}

func sampleFuselageCrossSectionMM(f model.FuselageSpec, s model.FuselageSection, nPts int) ([]math3d.Vec2, bool) {
	if len(s.ContourYZ) >= 3 {
		pts := make([]math3d.Vec2, 0, len(s.ContourYZ))
		for _, p := range s.ContourYZ {
			pts = append(pts, math3d.Vec2{X: finiteOr(p[0], 0) * 1000.0, Y: finiteOr(p[1], 0) * 1000.0})
		}
		open, _, _ := f.EffectiveOpenArc(s)
		return pts, !open
	}
	hw := 0.5 * math.Max(0, finiteOr(s.Width, 0)*1000.0)
	hh := 0.5 * math.Max(0, finiteOr(s.Height, 0)*1000.0)
	if hw <= 1e-3 && hh <= 1e-3 {
		return nil, false
	}
	if nPts < 16 {
		nPts = 32
	}
	expTop := finiteOr(s.ExpTop, 2.0)
	if expTop <= 0.1 {
		expTop = 2.0
	}
	expBot := finiteOr(s.ExpBot, 2.0)
	if expBot <= 0.1 {
		expBot = 2.0
	}
	open, startDeg, endDeg := f.EffectiveOpenArc(s)
	startRad := startDeg * math.Pi / 180.0
	endRad := endDeg * math.Pi / 180.0
	if !open {
		startRad = 0
		endRad = 2.0 * math.Pi
	}
	count := nPts
	if open {
		count = nPts + 1
	}
	pts := make([]math3d.Vec2, 0, count)
	for i := 0; i < count; i++ {
		var theta float64
		if open {
			theta = startRad + (endRad-startRad)*float64(i)/float64(count-1)
		} else {
			theta = startRad + (endRad-startRad)*float64(i)/float64(count)
		}
		ct, st := math.Cos(theta), math.Sin(theta)
		nExp := expTop
		if st < 0 {
			nExp = expBot
		}
		p := 2.0 / nExp
		y := hw * math.Copysign(math.Pow(math.Abs(ct), p), ct)
		z := hh * math.Copysign(math.Pow(math.Abs(st), p), st)
		pts = append(pts, math3d.Vec2{X: finiteOr(y, 0), Y: finiteOr(z, 0)})
	}
	return pts, !open
}

func polylinePerimeterAndArea(pts []math3d.Vec2, closed bool) (float64, float64) {
	if len(pts) < 2 {
		return 0, 0
	}
	perim, area2 := 0.0, 0.0
	for i := 0; i < len(pts)-1; i++ {
		a, b := pts[i], pts[i+1]
		perim += math.Hypot(b.X-a.X, b.Y-a.Y)
		area2 += a.X*b.Y - b.X*a.Y
	}
	if len(pts) >= 3 {
		a, b := pts[len(pts)-1], pts[0]
		if closed {
			perim += math.Hypot(b.X-a.X, b.Y-a.Y)
		}
		area2 += a.X*b.Y - b.X*a.Y
		return perim, 0.5 * math.Abs(area2)
	}
	return perim, 0
}

func sampleAirfoilSection(spec model.AirfoilSpec) *airfoil.Section {
	if sec, err := airfoil.FromSpec(spec, 33); err == nil && sec != nil && len(sec.Upper) >= 2 && len(sec.Lower) >= 2 {
		return sec
	}
	return airfoil.NACA4(0, 0, 0.12, 33, true)
}

func airfoilThicknessAtX(sec *airfoil.Section, xFrac float64) (float64, float64) {
	if sec == nil || len(sec.Upper) < 2 || len(sec.Lower) < 2 {
		return 0.05, -0.05
	}
	interp := func(pts []math3d.Vec2, x float64) float64 {
		for i := 0; i < len(pts)-1; i++ {
			if (x >= pts[i].X && x <= pts[i+1].X) || (x <= pts[i].X && x >= pts[i+1].X) {
				dx := pts[i+1].X - pts[i].X
				if math.Abs(dx) < 1e-9 {
					return pts[i].Y
				}
				return lerp(pts[i].Y, pts[i+1].Y, (x-pts[i].X)/dx)
			}
		}
		return pts[len(pts)-1].Y
	}
	return interp(sec.Upper, xFrac), interp(sec.Lower, xFrac)
}

func formatAirfoilLabel(spec model.AirfoilSpec) string {
	t := strings.ToUpper(strings.TrimSpace(spec.Type))
	c := strings.ToUpper(strings.TrimSpace(spec.Code))
	if t == "" && c == "" {
		return "NACA 0012"
	}
	if t == "" {
		return "NACA " + c
	}
	if c == "" {
		return t
	}
	return t + " " + c
}

func evaluateWingStations(w model.WingSpec, frontSparFrac, rearSparFrac float64) []wingStationMetrics {
	if len(w.Sections) == 0 {
		return nil
	}
	out := make([]wingStationMetrics, 0, len(w.Sections))
	xAcc := finiteOr(w.OriginCAD.X, 0)
	for i, sec := range w.Sections {
		chord := math.Max(0.01, finiteOr(sec.Chord, 1.0))
		if i > 0 {
			prev := w.Sections[i-1]
			ds := finiteOr(sec.SpanY, 0) - finiteOr(prev.SpanY, 0)
			sweepFrac := clampFloat(finiteOr(sec.SweepFrac, 0.0), 0.0, 1.0)
			sweepRad := clampFloat(finiteOr(sec.SweepRad, 0), -1.45, 1.45)
			dxRef := ds * math.Tan(sweepRad)
			prevChord := math.Max(0.01, finiteOr(prev.Chord, 1.0))
			xAcc += dxRef + sweepFrac*(prevChord-chord)
		}
		afSec := sampleAirfoilSection(sec.Airfoil)
		tc := finiteOr(afSec.ThicknessRatio, 0.12)
		if tc <= 0.005 {
			tc = 0.12
		}
		fUp, fLo := airfoilThicknessAtX(afSec, frontSparFrac)
		rUp, rLo := airfoilThicknessAtX(afSec, rearSparFrac)
		chordMM := chord * 1000.0
		out = append(out, wingStationMetrics{
			spanYMM:          finiteOr(sec.SpanY, 0) * 1000.0,
			xLEMM:            xAcc * 1000.0,
			xTEMM:            (xAcc + chord) * 1000.0,
			chordMM:          chordMM,
			sweepDeg:         finiteOr(sec.SweepRad, 0) * 180.0 / math.Pi,
			dihedralDeg:      finiteOr(sec.Dihedral, 0) * 180.0 / math.Pi,
			twistDeg:         (finiteOr(sec.TwistRad, 0) + finiteOr(w.Incidence, 0)) * 180.0 / math.Pi,
			airfoilSpec:      sec.Airfoil,
			airfoilCode:      formatAirfoilLabel(sec.Airfoil),
			thickRatio:       tc,
			tMaxMM:           tc * chordMM,
			frontSparDepthMM: math.Max(1.0, (fUp-fLo)*chordMM),
			rearSparDepthMM:  math.Max(1.0, (rUp-rLo)*chordMM),
		})
	}
	return out
}

func interpolateWingStation(stations []wingStationMetrics, eta float64) wingStationMetrics {
	if len(stations) == 0 {
		return wingStationMetrics{
			chordMM: 1000.0, airfoilCode: "NACA 0012", thickRatio: 0.12,
			tMaxMM: 120.0, frontSparDepthMM: 100.0, rearSparDepthMM: 72.0,
		}
	}
	if len(stations) == 1 || eta <= 0 {
		return stations[0]
	}
	if eta >= 1 {
		return stations[len(stations)-1]
	}
	y0 := stations[0].spanYMM
	y1 := stations[len(stations)-1].spanYMM
	targetY := y0 + eta*(y1-y0)
	for i := 0; i < len(stations)-1; i++ {
		a, b := stations[i], stations[i+1]
		if targetY >= a.spanYMM-1e-6 && targetY <= b.spanYMM+1e-6 {
			dy := b.spanYMM - a.spanYMM
			t := 0.0
			if math.Abs(dy) > 1e-6 {
				t = clampFloat((targetY-a.spanYMM)/dy, 0, 1)
			}
			res := a
			if t >= 0.5 {
				res.airfoilSpec = b.airfoilSpec
				res.airfoilCode = b.airfoilCode
			}
			res.spanYMM = lerp(a.spanYMM, b.spanYMM, t)
			res.xLEMM = lerp(a.xLEMM, b.xLEMM, t)
			res.xTEMM = lerp(a.xTEMM, b.xTEMM, t)
			res.chordMM = lerp(a.chordMM, b.chordMM, t)
			res.sweepDeg = lerp(a.sweepDeg, b.sweepDeg, t)
			res.dihedralDeg = lerp(a.dihedralDeg, b.dihedralDeg, t)
			res.twistDeg = lerp(a.twistDeg, b.twistDeg, t)
			res.thickRatio = lerp(a.thickRatio, b.thickRatio, t)
			res.tMaxMM = lerp(a.tMaxMM, b.tMaxMM, t)
			res.frontSparDepthMM = lerp(a.frontSparDepthMM, b.frontSparDepthMM, t)
			res.rearSparDepthMM = lerp(a.rearSparDepthMM, b.rearSparDepthMM, t)
			return res
		}
	}
	return stations[len(stations)-1]
}
