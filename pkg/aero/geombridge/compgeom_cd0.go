package geombridge

import (
	"github.com/NullPunktsystems/Aperture/pkg/geom/compgeom"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

// compgeomNetWetAreas returns a map of component ID -> honest net wetted area (m^2)
// computed by CompGeom (subtracting buried wing/tail roots and wing-body skin
// footprints so parasitic drag CD0 never double-counts occluded geometry).
func compgeomNetWetAreas(m *model.AircraftModel) map[string]float64 {
	if m == nil || len(m.Geometry.Fuselages) == 0 || len(m.Geometry.Wings) == 0 {
		return nil
	}
	_, res, err := compgeom.HonestWettedAreaM2(m, compgeom.DefaultOptions())
	if err != nil || res == nil {
		return nil
	}
	out := make(map[string]float64, len(res.Components))
	for _, c := range res.Components {
		if c.ID != "" {
			out[c.ID] = c.NetWetAreaM2
		}
	}
	return out
}
