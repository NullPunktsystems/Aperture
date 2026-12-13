package model

import (
	"math"
	"strings"
)

// Canonical fuselage end-cap types.
const (
	FuselageCapOpen  = "open"
	FuselageCapFlat  = "flat"
	FuselageCapPoint = "point"
	FuselageCapRound = "round"
	FuselageCapOgive = "ogive"
)

// NormalizeFuselageCapType lowercases/trims raw and returns the canonical cap
// type constant, or "" if empty/unrecognized.
func NormalizeFuselageCapType(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case FuselageCapOpen:
		return FuselageCapOpen
	case FuselageCapFlat:
		return FuselageCapFlat
	case FuselageCapPoint:
		return FuselageCapPoint
	case FuselageCapRound:
		return FuselageCapRound
	case FuselageCapOgive:
		return FuselageCapOgive
	default:
		return ""
	}
}

// EffectiveFrontCapType resolves the active front end-cap type.
// Explicit FrontCapType takes precedence; otherwise OpenNose maps to "open".
func (f FuselageSpec) EffectiveFrontCapType() string {
	if c := NormalizeFuselageCapType(f.FrontCapType); c != "" {
		return c
	}
	if f.OpenNose {
		return FuselageCapOpen
	}
	return ""
}

// EffectiveRearCapType resolves the active rear end-cap type.
// Explicit RearCapType takes precedence; otherwise OpenAft maps to "open".
func (f FuselageSpec) EffectiveRearCapType() string {
	if c := NormalizeFuselageCapType(f.RearCapType); c != "" {
		return c
	}
	if f.OpenAft {
		return FuselageCapOpen
	}
	return ""
}

// FuselageCapHasLength reports whether capType extends axially beyond the end section.
func FuselageCapHasLength(capType string) bool {
	switch NormalizeFuselageCapType(capType) {
	case FuselageCapPoint, FuselageCapRound, FuselageCapOgive:
		return true
	default:
		return false
	}
}

func contourCentroidYZ(pts [][2]float64) (float64, float64) {
	var sumY, sumZ float64
	var count int
	for _, p := range pts {
		if math.IsNaN(p[0]) || math.IsInf(p[0], 0) || math.IsNaN(p[1]) || math.IsInf(p[1], 0) {
			continue
		}
		sumY += p[0]
		sumZ += p[1]
		count++
	}
	if count == 0 {
		return 0, 0
	}
	inv := 1.0 / float64(count)
	return sumY * inv, sumZ * inv
}

// FuselageSectionLocalCenterYZ returns the section's local (Y, Z) center after
// RotateDeg and OffsetY (relative to OriginCAD.Y and OriginCAD.Z + CenterZ).
func FuselageSectionLocalCenterYZ(sec FuselageSection) (y, z float64) {
	if len(sec.ContourYZ) >= 3 {
		y, z = contourCentroidYZ(sec.ContourYZ)
	}
	if sec.RotateDeg != 0 && !math.IsNaN(sec.RotateDeg) && !math.IsInf(sec.RotateDeg, 0) {
		rad := sec.RotateDeg * math.Pi / 180.0
		cr, sr := math.Cos(rad), math.Sin(rad)
		y, z = y*cr-z*sr, y*sr+z*cr
	}
	if !math.IsNaN(sec.OffsetY) && !math.IsInf(sec.OffsetY, 0) {
		y += sec.OffsetY
	}
	return y, z
}

// FuselageSectionMaxRadius returns the maximum radial extent of sec from its
// local center using ContourYZ when len >= 3, or 0.5 * max(Width, Height).
func FuselageSectionMaxRadius(sec FuselageSection) float64 {
	if len(sec.ContourYZ) >= 3 {
		cy, cz := contourCentroidYZ(sec.ContourYZ)
		maxR := 0.0
		for _, p := range sec.ContourYZ {
			if math.IsNaN(p[0]) || math.IsInf(p[0], 0) || math.IsNaN(p[1]) || math.IsInf(p[1], 0) {
				continue
			}
			if r := math.Hypot(p[0]-cy, p[1]-cz); r > maxR {
				maxR = r
			}
		}
		return maxR
	}
	w := sec.Width
	if math.IsNaN(w) || math.IsInf(w, 0) || w < 0 {
		w = 0
	}
	h := sec.Height
	if math.IsNaN(h) || math.IsInf(h, 0) || h < 0 {
		h = 0
	}
	return 0.5 * math.Max(w, h)
}

func effectiveCapLenM(explicitLen float64, capType string, sections []FuselageSection, isRear bool) float64 {
	if !math.IsNaN(explicitLen) && !math.IsInf(explicitLen, 0) && explicitLen > 0 {
		return explicitLen
	}
	if !FuselageCapHasLength(capType) || len(sections) == 0 {
		return 0
	}
	endSec := sections[0]
	if isRear {
		endSec = sections[len(sections)-1]
	}
	r := FuselageSectionMaxRadius(endSec)
	if r <= 1e-4 {
		return 0
	}
	return math.Max(1e-3, 0.5*r)
}

// EffectiveFrontCapLenM returns the resolved axial length (m) of the front cap.
func (f FuselageSpec) EffectiveFrontCapLenM() float64 {
	return effectiveCapLenM(f.FrontCapLenM, f.EffectiveFrontCapType(), f.Sections, false)
}

// EffectiveRearCapLenM returns the resolved axial length (m) of the rear cap.
func (f FuselageSpec) EffectiveRearCapLenM() float64 {
	return effectiveCapLenM(f.RearCapLenM, f.EffectiveRearCapType(), f.Sections, true)
}

// FuselageCapProfileScale returns the radial scale factor s(t) in [0, 1] for
// axial cap parameter t in [0, 1] (t=0 at end section, t=1 at pole).
func FuselageCapProfileScale(capType string, t, lengthOverRadius float64) float64 {
	if math.IsNaN(t) || t <= 0 {
		return 1.0
	}
	if t >= 1 {
		return 0.0
	}
	switch NormalizeFuselageCapType(capType) {
	case FuselageCapRound:
		return math.Sqrt(math.Max(0, 1.0-t*t))
	case FuselageCapPoint:
		return math.Max(0, 1.0-t)
	case FuselageCapOgive:
		L := lengthOverRadius
		if math.IsNaN(L) || math.IsInf(L, 0) || L < 1.01 {
			L = 1.01
		}
		rho := (L*L + 1.0) * 0.5
		tl := t * L
		rad := rho*rho - tl*tl
		s := math.Sqrt(math.Max(0, rad)) + 1.0 - rho
		if s < 0 {
			return 0
		}
		if s > 1 {
			return 1
		}
		return s
	default:
		return 1.0
	}
}

// FuselageCapSampleTs returns strictly increasing cap sample parameters t in (0, 1]
// ending at 1.0 (the pole) for profile-bearing cap types, or nil otherwise.
func FuselageCapSampleTs(capType string) []float64 {
	switch NormalizeFuselageCapType(capType) {
	case FuselageCapRound:
		const n = 12
		ts := make([]float64, n)
		for k := 1; k <= n; k++ {
			if k == n {
				ts[k-1] = 1.0
			} else {
				ts[k-1] = math.Sin(float64(k) / float64(n) * (math.Pi * 0.5))
			}
		}
		return ts
	case FuselageCapOgive:
		const n = 10
		ts := make([]float64, n)
		for k := 1; k <= n; k++ {
			if k == n {
				ts[k-1] = 1.0
			} else {
				ts[k-1] = float64(k) / float64(n)
			}
		}
		return ts
	case FuselageCapPoint:
		return []float64{0.25, 0.5, 0.75, 1.0}
	default:
		return nil
	}
}

// BuildFuselageCapSection constructs a scaled cross-section ring for a fuselage
// end cap at normalized axial parameter t in [0, 1] (t=0 at endSec, t=1 at pole).
func BuildFuselageCapSection(endSec FuselageSection, capType string, capLenM float64, isRear bool, t float64) FuselageSection {
	rMax := FuselageSectionMaxRadius(endSec)
	lOverR := 1.01
	if rMax > 1e-6 && !math.IsNaN(capLenM) && !math.IsInf(capLenM, 0) && capLenM > 0 {
		lOverR = capLenM / rMax
	}
	scale := FuselageCapProfileScale(capType, t, lOverR)

	sec := endSec
	sec.OpenLoop = false
	if isRear {
		sec.StationX = endSec.StationX + t*capLenM
	} else {
		sec.StationX = endSec.StationX - t*capLenM
	}
	sec.Width = endSec.Width * scale
	sec.Height = endSec.Height * scale
	if scale <= 1e-9 {
		sec.Width = 0
		sec.Height = 0
		if len(endSec.ContourYZ) < 3 {
			sec.Shape = "point"
		}
	}
	if len(endSec.ContourYZ) >= 3 {
		cy, cz := contourCentroidYZ(endSec.ContourYZ)
		contour := make([][2]float64, len(endSec.ContourYZ))
		for i, p := range endSec.ContourYZ {
			contour[i] = [2]float64{
				cy + scale*(p[0]-cy),
				cz + scale*(p[1]-cz),
			}
		}
		sec.ContourYZ = contour
	}
	return sec
}
