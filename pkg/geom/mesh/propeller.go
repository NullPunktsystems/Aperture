package mesh

import (
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// BuildPropellerMeshes constructs watertight 3D PanelMesh shells for an
// EvaluatedPropeller: [spinnerMesh, blade_0, ..., blade_{N-1}].
func BuildPropellerMeshes(ep *component.EvaluatedPropeller, compID, surfID uint32) []*PanelMesh {
	if ep == nil || len(ep.SpinnerRings) < 2 {
		return nil
	}
	out := make([]*PanelMesh, 0, 1+len(ep.Blades))

	// Watertight spinner shell (with collapsed nose/aft pole fans).
	spinEF := &component.EvaluatedFuselage{Rings: ep.SpinnerRings}
	if sm := BuildFuselageMesh(spinEF, compID, surfID); sm != nil && len(sm.Faces) > 0 {
		out = append(out, sm)
	}

	// Watertight twisted airfoil shell for each blade.
	for bIdx, bStations := range ep.Blades {
		if len(bStations) < 2 {
			continue
		}
		rings := make([][]math3d.Vec3, len(bStations))
		for i, r := range bStations {
			n := len(r)
			if n > 3 && r[0].Dist(r[n-1]) < 1e-9 {
				n--
			}
			rings[i] = r[:n]
		}
		if bm := BuildClosedLoftMesh(rings, compID, surfID+uint32(bIdx+1)); bm != nil && len(bm.Faces) > 0 {
			out = append(out, bm)
		}
	}
	return out
}

// BuildNacelleMeshes constructs watertight 3D PanelMesh shells for a NacelleSpec
// (including bilateral mirror when Symmetric and |OriginCAD.Y| > 1e-4, plus
// parametric propeller spinner & blade shells when nac is a propeller drive).
func BuildNacelleMeshes(nac model.NacelleSpec, compID, surfID uint32) []*PanelMesh {
	var out []*PanelMesh
	ef, err := component.EvaluateNacelle(nac, 24)
	if err == nil && ef != nil {
		if m := BuildFuselageMesh(ef, compID, surfID); m != nil && len(m.Faces) > 0 {
			out = append(out, m)
		}
		if ef.Mirror != nil {
			if mm := BuildFuselageMesh(ef.Mirror, compID, surfID+1); mm != nil && len(mm.Faces) > 0 {
				out = append(out, mm)
			}
		}
	}
	if pSpec, ok := component.PropellerSpecFromNacelle(nac); ok {
		if ep, err := component.EvaluatePropeller(pSpec, 10); err == nil {
			out = append(out, BuildPropellerMeshes(ep, compID, surfID+10)...)
		}
		if nac.Symmetric && math.Abs(nac.OriginCAD.Y) > 1e-4 {
			mir := pSpec
			mir.Symmetric = false
			mir.OriginCAD.Y = -mir.OriginCAD.Y
			mir.RotationDeg = math3d.Vec3{X: -mir.RotationDeg.X, Y: mir.RotationDeg.Y, Z: -mir.RotationDeg.Z}
			if epM, err := component.EvaluatePropeller(mir, 10); err == nil {
				out = append(out, BuildPropellerMeshes(epM, compID, surfID+30)...)
			}
		}
	}
	return out
}
