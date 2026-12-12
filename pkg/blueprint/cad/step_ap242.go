// Package cad adapts AircraftModel geometry to Gongjang-core/pkg/blueprint/cadexport
// for STEP AP242 Ed.3, IGES 5.3, binary STL/3MF wind-tunnel models, and OpenVSP .vsp3.
package cad

import (
	"fmt"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/cadexport"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// STEPPMIOptions controls semantic PMI and structural assembly inclusion in STEP AP242.
type STEPPMIOptions = cadexport.STEPPMIOptions

func finiteOrCAD(v, fallback float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return fallback
	}
	return v
}

func aircraftToCADAssembly(m *model.AircraftModel) cadexport.Assembly {
	parts := make([]cadexport.AssemblyPart, 0, len(m.Geometry.Wings))
	for _, w := range m.Geometry.Wings {
		if len(w.Sections) < 2 {
			continue
		}
		dih := make([]float64, len(w.Sections))
		allZero := true
		for i, sec := range w.Sections {
			dih[i] = finiteOrCAD(sec.Dihedral, 0)
			if math.Abs(dih[i]) >= 1e-9 {
				allZero = false
			}
		}
		if w.Role == "vstab" && allZero {
			for i := range dih {
				dih[i] = math.Pi * 0.5
			}
		} else if len(dih) >= 2 && math.Abs(dih[0]) < 1e-9 && math.Abs(dih[1]) >= 1e-9 {
			dih[0] = dih[1]
		}

		sinD0, cosD0 := math.Sincos(dih[0])
		s0 := w.Sections[0]
		x0 := finiteOrCAD(w.OriginCAD.X, 0)
		y0 := finiteOrCAD(w.OriginCAD.Y, 0) + finiteOrCAD(s0.SpanY, 0)*cosD0
		z0 := finiteOrCAD(w.OriginCAD.Z, 0) + finiteOrCAD(s0.SpanY, 0)*sinD0

		x1, y1, z1 := x0, y0, z0
		for i := 1; i < len(w.Sections); i++ {
			prev := w.Sections[i-1]
			sec := w.Sections[i]
			ds := finiteOrCAD(sec.SpanY, 0) - finiteOrCAD(prev.SpanY, 0)
			sweep := finiteOrCAD(sec.SweepRad, 0)
			if sweep < -1.45 {
				sweep = -1.45
			} else if sweep > 1.45 {
				sweep = 1.45
			}
			sweepFrac := math.Max(0, math.Min(1, finiteOrCAD(sec.SweepFrac, 0)))
			prevC := math.Max(0.02, finiteOrCAD(prev.Chord, 0))
			curC := math.Max(0.02, finiteOrCAD(sec.Chord, 0))
			sinD, cosD := math.Sincos(dih[i])
			x1 += ds*math.Tan(sweep) + sweepFrac*(prevC-curC)
			y1 += ds * cosD
			z1 += ds * sinD
		}
		sLast := w.Sections[len(w.Sections)-1]
		sinDLast, cosDLast := math.Sincos(dih[len(dih)-1])

		stations := [2]struct{ x, y, z, c, ny, nz float64 }{
			{x0 * 1000, y0 * 1000, z0 * 1000, math.Max(0.02, finiteOrCAD(s0.Chord, 0)) * 1000, -sinD0, cosD0},
			{x1 * 1000, y1 * 1000, z1 * 1000, math.Max(0.02, finiteOrCAD(sLast.Chord, 0)) * 1000, -sinDLast, cosDLast},
		}
		var net [2][4]math3d.Vec3
		for i, st := range stations {
			tMax := 0.12 * st.c
			net[i] = [4]math3d.Vec3{
				{X: st.x, Y: st.y, Z: st.z},
				{X: st.x + 0.25*st.c, Y: st.y + st.ny*(0.65*tMax), Z: st.z + st.nz*(0.65*tMax)},
				{X: st.x + 0.65*st.c, Y: st.y + st.ny*(0.35*tMax), Z: st.z + st.nz*(0.35*tMax)},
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
		ProfileTolMM: finiteOrCAD(m.Manufacturing.DefaultProfileTol, 0.00025) * 1000.0,
		Parts:        parts,
	}
}

// ExportSTEPAP242 writes an ISO 10303-21 / STEP AP242 Ed.3 B-Rep + Semantic PMI file.
func ExportSTEPAP242(m *model.AircraftModel, opts STEPPMIOptions) ([]byte, error) {
	if m == nil {
		return nil, fmt.Errorf("cad: nil AircraftModel")
	}
	raw, err := cadexport.ExportSTEPAP242(aircraftToCADAssembly(m), opts)
	if err != nil {
		return nil, err
	}
	return evalgate.WatermarkSTEP(raw), nil
}
