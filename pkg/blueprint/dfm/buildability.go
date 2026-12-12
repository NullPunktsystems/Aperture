package dfm

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	coredfm "github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/dfm"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// AircraftToBuildAssembly adapts an AircraftModel and optional HardwareLayout
// into a domain-agnostic Gongjang-core BuildAssembly for buildability auditing.
func AircraftToBuildAssembly(m *model.AircraftModel, hw *hardware.HardwareLayout) BuildAssembly {
	if m == nil {
		return BuildAssembly{AssemblyID: "aircraft"}
	}
	assy := BuildAssembly{
		AssemblyID: m.Meta.ID,
		AttachTolM: 0.40,
		ClashTolMM: 0.05,
	}

	// Primary structures: fuselages.
	for i, f := range m.Geometry.Fuselages {
		id := f.ID
		if id == "" {
			id = fmt.Sprintf("fuselage_%d", i)
		}
		bb := fuselageBBox(f)
		assy.Parts = append(assy.Parts, BuildPart{
			ID:           id,
			Name:         f.Name,
			Category:     "fuselage",
			IsPrimary:    true,
			BoundsM:      bb,
			AllowOverlap: true,
		})
	}

	// Secondary lifting/stabilizing structures: wings & tails.
	for i, w := range m.Geometry.Wings {
		id := w.ID
		if id == "" {
			id = fmt.Sprintf("wing_%d", i)
		}
		role := strings.ToLower(strings.TrimSpace(w.Role))
		bb := wingBBox(w)
		assy.Parts = append(assy.Parts, BuildPart{
			ID:           id,
			Name:         w.Name,
			Category:     role,
			IsPrimary:    false,
			BoundsM:      bb,
			AllowOverlap: true,
		})
	}

	_ = hw
	return assy
}

// EvaluateBuildability runs physical buildability and structural attachment checks
// by adapting the AircraftModel into Gongjang-core/pkg/blueprint/dfm and enriching
// detached-wing blockers with concrete numeric fuselage-attachment coordinates.
func EvaluateBuildability(m *model.AircraftModel, hw *hardware.HardwareLayout) BuildabilityReport {
	assy := AircraftToBuildAssembly(m, hw)
	rep := coredfm.EvaluateBuildability(assy)
	if m == nil || len(m.Geometry.Fuselages) == 0 {
		return rep
	}
	wingByID := make(map[string]model.WingSpec, len(m.Geometry.Wings))
	for i, w := range m.Geometry.Wings {
		id := w.ID
		if id == "" {
			id = fmt.Sprintf("wing_%d", i)
		}
		wingByID[id] = w
	}
	for i := range rep.Findings {
		f := &rep.Findings[i]
		w, ok := wingByID[f.PartNumber]
		if !ok || strings.Contains(f.RemediationHint, "origin_cad_m[1] <=") {
			continue
		}
		xMid := w.OriginCAD.X
		if len(w.Sections) > 0 {
			xMid += 0.5 * w.Sections[0].Chord
		}
		hwY := fuselageHalfWidthAtX(m.Geometry.Fuselages[0], xMid)
		targetY := math.Max(0.0, hwY-0.05)
		f.RemediationHint = fmt.Sprintf("Move %s root inboard so origin_cad_m[1] <= %.2fm (fuselage half-width %.2fm at X=%.2fm)", f.PartNumber, targetY, hwY, xMid)
	}
	return rep
}

func fuselageHalfWidthAtX(f model.FuselageSpec, x float64) float64 {
	if len(f.Sections) == 0 {
		return 0.5
	}
	secs := f.Sections
	for i := 1; i < len(secs); i++ {
		if secs[i].StationX < secs[i-1].StationX {
			secs = append([]model.FuselageSection(nil), f.Sections...)
			sort.Slice(secs, func(a, b int) bool { return secs[a].StationX < secs[b].StationX })
			break
		}
	}
	relX := x - f.OriginCAD.X
	if relX <= secs[0].StationX {
		return 0.5 * secs[0].Width
	}
	last := secs[len(secs)-1]
	if relX >= last.StationX {
		return 0.5 * last.Width
	}
	for i := 1; i < len(secs); i++ {
		a, b := secs[i-1], secs[i]
		if relX <= b.StationX {
			dx := b.StationX - a.StationX
			t := 0.0
			if dx > 1e-9 {
				t = (relX - a.StationX) / dx
			}
			return 0.5 * (a.Width + t*(b.Width-a.Width))
		}
	}
	return 0.5 * last.Width
}

func fuselageBBox(f model.FuselageSpec) math3d.BBox3 {
	if len(f.Sections) == 0 {
		return math3d.BBox3{Min: f.OriginCAD, Max: f.OriginCAD}
	}
	bb := math3d.EmptyBBox3()
	for _, s := range f.Sections {
		x := f.OriginCAD.X + s.StationX
		hw := math.Max(0.5*s.Width, 0.05)
		hh := math.Max(0.5*s.Height, 0.05)
		cy := f.OriginCAD.Y + s.OffsetY
		cz := f.OriginCAD.Z + s.CenterZ
		bb.Expand(math3d.Vec3{X: x, Y: cy - hw, Z: cz - hh})
		bb.Expand(math3d.Vec3{X: x, Y: cy + hw, Z: cz + hh})
	}
	return bb
}

func wingBBox(w model.WingSpec) math3d.BBox3 {
	if len(w.Sections) == 0 {
		return math3d.BBox3{Min: w.OriginCAD, Max: w.OriginCAD}
	}
	allZero := true
	for _, s := range w.Sections {
		if math.Abs(s.Dihedral) >= 1e-9 {
			allZero = false
			break
		}
	}
	bb := math3d.EmptyBBox3()
	xAcc, yAcc, zAcc := w.OriginCAD.X, w.OriginCAD.Y, w.OriginCAD.Z
	for i, s := range w.Sections {
		dih := s.Dihedral
		if w.Role == "vstab" && allZero {
			dih = math.Pi * 0.5
		} else if i == 0 && len(w.Sections) >= 2 && math.Abs(dih) < 1e-9 && math.Abs(w.Sections[1].Dihedral) >= 1e-9 {
			dih = w.Sections[1].Dihedral
		}
		sinD, cosD := math.Sincos(dih)
		if i > 0 {
			prev := w.Sections[i-1]
			ds := s.SpanY - prev.SpanY
			sweep := s.SweepRad
			if sweep < -1.45 {
				sweep = -1.45
			} else if sweep > 1.45 {
				sweep = 1.45
			}
			xAcc += ds*math.Tan(sweep) + s.SweepFrac*(prev.Chord-s.Chord)
			yAcc += ds * cosD
			zAcc += ds * sinD
		} else {
			yAcc += s.SpanY * cosD
			zAcc += s.SpanY * sinD
		}
		halfT := math.Max(0.06*s.Chord, 0.02)
		dyT := math.Abs(sinD) * halfT
		dzT := math.Abs(cosD) * halfT
		bb.Expand(math3d.Vec3{X: xAcc, Y: yAcc - dyT, Z: zAcc - dzT})
		bb.Expand(math3d.Vec3{X: xAcc + s.Chord, Y: yAcc + dyT, Z: zAcc + dzT})
	}
	return bb
}
