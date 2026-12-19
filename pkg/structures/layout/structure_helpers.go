package layout

import (
	"math"
	"strconv"

	"github.com/NullPunktsystems/Aperture/pkg/geom/airfoil"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

var (
	unitCircle48 [48][2]float64
	unitCircle40 [40][2]float64
)

func init() {
	for i := 0; i < 48; i++ {
		s, c := math.Sincos(2.0 * math.Pi * float64(i) / 48.0)
		unitCircle48[i] = [2]float64{c, s}
	}
	for i := 0; i < 40; i++ {
		s, c := math.Sincos(2.0 * math.Pi * float64(i) / 40.0)
		unitCircle40[i] = [2]float64{c, s}
	}
}

func formatIDInt(prefix string, idx int) string {
	var buf [64]byte
	b := append(buf[:0], prefix...)
	b = strconv.AppendInt(b, int64(idx), 10)
	return string(b)
}

func formatID2Digit(a, b, c string, idx int) string {
	var buf [96]byte
	out := append(buf[:0], a...)
	if b != "" {
		out = append(out, '_')
		out = append(out, b...)
	}
	out = append(out, '_')
	out = append(out, c...)
	out = append(out, '_')
	if idx >= 0 && idx < 10 {
		out = append(out, '0', byte('0'+idx))
	} else {
		out = strconv.AppendInt(out, int64(idx), 10)
	}
	return string(out)
}

type cachedAirfoilEntry struct {
	sec        *airfoil.Section
	finitePts  []math3d.Vec2
	holeReady  [5]bool
	holeYC     [5][4]float64
	holeT      [5][4]float64
	sparFracs  []float64
	sparLocalT []float64
}

func buildWingSectionCache(w model.WingSpec) []*cachedAirfoilEntry {
	n := len(w.Sections)
	cache := make([]*cachedAirfoilEntry, n)
	for i := 0; i < n; i++ {
		if i > 0 && sameAirfoilSpec(w.Sections[i].Airfoil, w.Sections[i-1].Airfoil) {
			cache[i] = cache[i-1]
			continue
		}
		sec := resolveAirfoilSection(w.Sections[i].Airfoil)
		finitePts := make([]math3d.Vec2, 0, len(sec.Points))
		for _, pt := range sec.Points {
			if isFinite(pt.X) && isFinite(pt.Y) {
				finitePts = append(finitePts, pt)
			}
		}
		cache[i] = &cachedAirfoilEntry{
			sec:       sec,
			finitePts: finitePts,
		}
	}
	return cache
}

func sameAirfoilSpec(a, b model.AirfoilSpec) bool {
	return a.Type == b.Type && a.Code == b.Code && a.FileRef == b.FileRef &&
		a.ThickMax == b.ThickMax && a.TEGap == b.TEGap &&
		len(a.UpperCST) == 0 && len(b.UpperCST) == 0 &&
		len(a.LowerCST) == 0 && len(b.LowerCST) == 0
}
