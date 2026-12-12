package airframevcs

import (
	"fmt"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/diff"
)

// EntitiesFromAirframe converts an Aperture AircraftModel and optional HardwareLayout
// into Gongjang-core/pkg/diff structural entities for deterministic revision diffing.
func EntitiesFromAirframe(m *model.AircraftModel, hw *hardware.HardwareLayout) []diff.Entity {
	var out []diff.Entity
	if m != nil {
		for _, f := range m.Geometry.Fuselages {
			var lengthM float64
			if len(f.Sections) >= 2 {
				lengthM = f.Sections[len(f.Sections)-1].StationX - f.Sections[0].StationX
			}
			out = append(out, diff.Entity{
				ID:    "fus:" + f.ID,
				Kind:  "fuselage",
				Layer: f.Role,
				Pos:   [3]float64{f.OriginCAD.X, f.OriginCAD.Y, f.OriginCAD.Z},
				Size:  [3]float64{lengthM, 0, 0},
				Props: map[string]string{
					"name":     f.Name,
					"role":     f.Role,
					"sections": fmt.Sprintf("%d", len(f.Sections)),
				},
			})
		}
		for _, w := range m.Geometry.Wings {
			var spanM, rootChord float64
			if len(w.Sections) > 0 {
				rootChord = w.Sections[0].Chord
				spanM = w.Sections[len(w.Sections)-1].SpanY - w.Sections[0].SpanY
			}
			out = append(out, diff.Entity{
				ID:    "wing:" + w.ID,
				Kind:  "wing",
				Layer: w.Role,
				Pos:   [3]float64{w.OriginCAD.X, w.OriginCAD.Y, w.OriginCAD.Z},
				Size:  [3]float64{rootChord, spanM, 0},
				Props: map[string]string{
					"name":     w.Name,
					"role":     w.Role,
					"sections": fmt.Sprintf("%d", len(w.Sections)),
				},
			})
		}
	}
	if hw != nil {
		for _, it := range hw.Items {
			out = append(out, diff.Entity{
				ID:    "hw:" + it.ID,
				Kind:  "hardware",
				Layer: string(it.Category),
				Pos:   [3]float64{it.PositionCAD.X, it.PositionCAD.Y, it.PositionCAD.Z},
				Size:  [3]float64{it.LengthM, it.WidthM, it.HeightM},
				Props: map[string]string{
					"name":    it.Name,
					"mass_kg": fmt.Sprintf("%.2f", it.DryMassKg),
				},
			})
		}
	}
	return out
}

// DiffAirframes computes a deterministic structural diff between two airframe
// revisions by delegating to Gongjang-core/pkg/diff.DiffEntities.
func DiffAirframes(before, after *model.AircraftModel, hwBefore, hwAfter *hardware.HardwareLayout) *diff.Report {
	return diff.DiffEntities(
		EntitiesFromAirframe(before, hwBefore),
		EntitiesFromAirframe(after, hwAfter),
		diff.Options{PosTol: 1e-4},
	)
}

// BuildDiffMarkers converts an airframe diff Report into 3D viewport DiffMarkers.
func BuildDiffMarkers(rep *diff.Report) []diff.DiffMarker {
	return diff.BuildMarkers(rep)
}

// RenderDiffSVG exports a deterministic 2D XY structural diff summary SVG.
func RenderDiffSVG(rep *diff.Report, title string, width, height int) string {
	return diff.RenderDiffSummarySVG(rep, title, width, height)
}
