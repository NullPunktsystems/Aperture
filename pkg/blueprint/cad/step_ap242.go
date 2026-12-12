// Package cad adapts AircraftModel geometry to Gongjang-core/pkg/blueprint/cadexport
// for STEP AP242 Ed.3, IGES 5.3, binary STL/3MF wind-tunnel models, and OpenVSP .vsp3.
package cad

import (
	"fmt"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/cadexport"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// STEPPMIOptions controls semantic PMI and structural assembly inclusion in STEP AP242.
type STEPPMIOptions = cadexport.STEPPMIOptions

func aircraftToCADAssembly(m *model.AircraftModel) cadexport.Assembly {
	parts := make([]cadexport.AssemblyPart, 0, len(m.Geometry.Wings))
	for _, w := range m.Geometry.Wings {
		if len(w.Sections) < 2 {
			continue
		}
		s0, s1 := w.Sections[0], w.Sections[len(w.Sections)-1]
		dy := s1.SpanY - s0.SpanY
		x1 := w.OriginCAD.X + dy*math.Tan(s1.SweepRad)
		z1 := w.OriginCAD.Z + dy*math.Tan(s1.Dihedral)

		stations := [2]struct{ x, y, z, c float64 }{
			{w.OriginCAD.X * 1000, (w.OriginCAD.Y + s0.SpanY) * 1000, w.OriginCAD.Z * 1000, s0.Chord * 1000},
			{x1 * 1000, (w.OriginCAD.Y + s1.SpanY) * 1000, z1 * 1000, s1.Chord * 1000},
		}
		var net [2][4]math3d.Vec3
		for i, st := range stations {
			tMax := 0.12 * st.c
			net[i] = [4]math3d.Vec3{
				{X: st.x, Y: st.y, Z: st.z},
				{X: st.x + 0.25*st.c, Y: st.y, Z: st.z + 0.65*tMax},
				{X: st.x + 0.65*st.c, Y: st.y, Z: st.z + 0.35*tMax},
				{X: st.x + st.c, Y: st.y, Z: st.z},
			}
		}
		parts = append(parts, cadexport.AssemblyPart{
			ID:         w.ID,
			Name:       w.Name,
			ControlNet: net,
			HasNURBS:   true,
		})
	}
	return cadexport.Assembly{
		ID:           m.Meta.ID,
		Name:         m.Meta.Name,
		Revision:     string(m.Revision),
		MaterialSpec: m.Structure.MaterialSpec,
		ProfileTolMM: m.Manufacturing.DefaultProfileTol * 1000.0,
		Parts:        parts,
	}
}

// ExportSTEPAP242 writes an ISO 10303-21 / STEP AP242 Ed.3 B-Rep + Semantic PMI file.
func ExportSTEPAP242(m *model.AircraftModel, opts STEPPMIOptions) ([]byte, error) {
	if m == nil {
		return nil, fmt.Errorf("cad: nil AircraftModel")
	}
	return cadexport.ExportSTEPAP242(aircraftToCADAssembly(m), opts)
}
