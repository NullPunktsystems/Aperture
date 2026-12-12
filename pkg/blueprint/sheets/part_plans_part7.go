package sheets

import (
	"fmt"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"math"
	"strings"
)

func collectAirDucts(m *model.AircraftModel, hw *hardware.HardwareLayout) []airDuctRun {
	ducts := []airDuctRun{}
	for _, nac := range m.Geometry.Nacelles {
		x0 := finiteOr(nac.OriginCAD.X, 0) * 1000.0
		l := math.Max(100.0, finiteOr(nac.Length, 1.0)*1000.0)
		inletDia := math.Max(50.0, finiteOr(nac.InletDia, 0.5)*1000.0)
		exitDia := math.Max(50.0, finiteOr(nac.ExitDia, 0.45)*1000.0)
		align := fmt.Sprintf("%s/%s", strings.ToUpper(nonEmpty(nac.InletType, "PITOT")), strings.ToUpper(nonEmpty(nac.NozzleType, "CONV")))
		baseID := nonEmpty(nac.ID, nac.Name)
		ys := []float64{finiteOr(nac.OriginCAD.Y, 0)}
		suffixes := []string{""}
		if nac.Symmetric && math.Abs(ys[0]) > 1e-4 {
			ys = append(ys, -ys[0])
			suffixes = []string{"_R", "_L"}
		}
		for i, yM := range ys {
			ducts = append(ducts, airDuctRun{
				id:        baseID + suffixes[i],
				startXMM:  x0,
				endXMM:    x0 + l,
				centerYMM: yM * 1000.0,
				centerZMM: finiteOr(nac.OriginCAD.Z, 0) * 1000.0,
				inletDia:  inletDia,
				exitDia:   exitDia,
				alignment: align,
			})
		}
	}
	if hw != nil {
		for _, it := range hw.Items {
			if it.Category != hardware.CategoryInletNozzle && it.Category != hardware.CategoryEngine {
				continue
			}
			l := math.Max(50.0, math.Abs(finiteOr(it.LengthM, 0.5))*1000.0)
			dia := math.Max(50.0, 0.5*(math.Abs(finiteOr(it.WidthM, 0.4))+math.Abs(finiteOr(it.HeightM, 0.4)))*1000.0)
			align := "ENGINE AXIS"
			if it.Category == hardware.CategoryInletNozzle {
				align = "INLET/EXHAUST DUCT"
			}
			centers := it.InstanceCenters()
			for i, c := range centers {
				suffix := ""
				if len(centers) == 2 {
					if i == 0 {
						suffix = "_R"
					} else {
						suffix = "_L"
					}
				}
				cx := finiteOr(c.X, 0) * 1000.0
				ducts = append(ducts, airDuctRun{
					id:        it.ID + suffix,
					startXMM:  cx - 0.5*l,
					endXMM:    cx + 0.5*l,
					centerYMM: finiteOr(c.Y, 0) * 1000.0,
					centerZMM: finiteOr(c.Z, 0) * 1000.0,
					inletDia:  dia,
					exitDia:   dia * 0.92,
					alignment: align,
				})
			}
		}
	}
	return ducts
}

func airframeBoundsM(m *model.AircraftModel, hw *hardware.HardwareLayout) (float64, float64, float64, float64, float64, float64) {
	minX, maxX := math.Inf(1), math.Inf(-1)
	minY, maxY := math.Inf(1), math.Inf(-1)
	minZ, maxZ := math.Inf(1), math.Inf(-1)
	expand := func(x, y, z float64) {
		if !isFinite(x) || !isFinite(y) || !isFinite(z) {
			return
		}
		minX = math.Min(minX, x)
		maxX = math.Max(maxX, x)
		minY = math.Min(minY, y)
		maxY = math.Max(maxY, y)
		minZ = math.Min(minZ, z)
		maxZ = math.Max(maxZ, z)
	}

	for _, f := range m.Geometry.Fuselages {
		for _, s := range f.Sections {
			x := finiteOr(f.OriginCAD.X, 0) + finiteOr(s.StationX, 0)
			y := finiteOr(f.OriginCAD.Y, 0)
			z := finiteOr(f.OriginCAD.Z, 0) + finiteOr(s.CenterZ, 0)
			hwM := 0.5 * math.Max(0, finiteOr(s.Width, 0))
			hhM := 0.5 * math.Max(0, finiteOr(s.Height, 0))
			expand(x, y-hwM, z-hhM)
			expand(x, y+hwM, z+hhM)
		}
	}
	if hw != nil {
		for _, it := range hw.Items {
			for _, bb := range it.InstanceBBoxes() {
				expand(bb.Min.X, bb.Min.Y, bb.Min.Z)
				expand(bb.Max.X, bb.Max.Y, bb.Max.Z)
			}
		}
	}
	if math.IsInf(minX, 1) {
		return 0, 10, -1, 1, -1, 1
	}
	return minX, maxX, minY, maxY, minZ, maxZ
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

// abbreviateMaterialSpec formats aerospace material specs cleanly into maxLen
// characters without awkward mid-word truncation (e.g. "IM7/8552 CF-EP").
func abbreviateMaterialSpec(matl string, maxLen int) string {
	up := strings.ToUpper(strings.TrimSpace(matl))
	if up == "" {
		return "AL 7075-T651"
	}
	if len(up) <= maxLen {
		return up
	}
	// Replace verbose composite / alloy phrases with standard aerospace abbreviations.
	repl := []struct{ old, nw string }{
		{"AEROSPACE CARBON/EPOXY", "CF-EP"},
		{"CARBON/EPOXY", "CF-EP"},
		{"CARBON EPOXY", "CF-EP"},
		{"CARBON FIBER", "CF"},
		{"COMPOSITE", "COMP"},
		{"ALUMINUM ", "AL "},
		{"TITANIUM ", "TI "},
	}
	s := up
	for _, r := range repl {
		s = strings.ReplaceAll(s, r.old, r.nw)
	}
	s = strings.Join(strings.Fields(s), " ")
	if len(s) <= maxLen {
		return s
	}
	// Trim cleanly at word boundary rather than slicing mid-word.
	if idx := strings.LastIndexByte(s[:maxLen], ' '); idx >= maxLen/2 {
		return strings.TrimSpace(s[:idx])
	}
	return truncateASCII(s, maxLen)
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func finiteOr(v, fallback float64) float64 {
	if isFinite(v) {
		return v
	}
	return fallback
}

func clampFloat(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func lerp(a, b, t float64) float64 {
	return a + (b-a)*t
}
