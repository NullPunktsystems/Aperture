package cad

import (
	"fmt"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/geom/compgeom"
	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Aperture/pkg/livery"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/cadexport"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// BuildTrimmedCADAssembly builds a watertight CAD assembly where buried wing
// and tail roots are trimmed cleanly at fuselage OML intersection boundaries
// (plus any persisted Karman fairings on m.Geometry.Fairings).
func BuildTrimmedCADAssembly(m *model.AircraftModel, opts STEPPMIOptions) cadexport.Assembly {
	asm := aircraftToCADAssemblyWithOptions(m, opts)
	if m == nil || len(m.Geometry.Fuselages) == 0 || len(m.Geometry.Wings) == 0 {
		return asm
	}
	liv := livery.DefaultForAircraft(m)
	bbox := aircraftRoughBBox(m)

	trimmedByWingID := make(map[string][]*mesh.PanelMesh, len(m.Geometry.Wings))
	for i, w := range m.Geometry.Wings {
		if len(w.Sections) < 2 {
			continue
		}
		id := strings.TrimSpace(w.ID)
		if id == "" {
			id = fmt.Sprintf("wing_%d", i+1)
		}
		ew, err := component.EvaluateWing(w, 41)
		if err != nil {
			continue
		}
		tr := compgeom.TrimWingAgainstFuselages(m, ew)
		if !tr.Trimmed || tr.TrimmedWing == nil {
			continue
		}
		shells := mesh.BuildTrimmedWingMeshes(tr.TrimmedWing, uint32(i+1), uint32(i+1))
		if len(shells) > 0 {
			trimmedByWingID[id] = shells
		}
	}
	if len(trimmedByWingID) == 0 {
		return asm
	}

	// Replace wing part triangles with fuselage-trimmed watertight shells and
	// clear stale untrimmed NURBS patches so STEPModeNURBSPatches never emits
	// untrimmed root geometry penetrating the fuselage.
	replacePartWithShell := func(p *cadexport.AssemblyPart, sh *mesh.PanelMesh) {
		if tris := panelMeshToMMTriangles(sh); len(tris) > 0 {
			p.Triangles = tris
			p.HasNURBS = false
			p.NURBSSurfaces = nil
			p.ControlNet = [2][4]math3d.Vec3{}
		}
	}
	for pi := range asm.Parts {
		p := &asm.Parts[pi]
		for baseID, shells := range trimmedByWingID {
			if p.ID == baseID && len(shells) >= 1 {
				replacePartWithShell(p, shells[0])
			} else if p.ID == baseID+"_port" && len(shells) >= 2 {
				replacePartWithShell(p, shells[1])
			} else if strings.HasPrefix(p.ID, baseID+"_fin_") {
				for fi, sh := range shells {
					if p.ID == fmt.Sprintf("%s_fin_%d", baseID, fi+1) {
						replacePartWithShell(p, sh)
						break
					}
				}
			}
		}
		_ = liv
		_ = bbox
	}
	return asm
}

// ExportTrimmedSTEPAP242 exports an ISO 10303-242 Ed.3 STEP file with buried
// wing/tail roots cleanly trimmed at fuselage OML intersection boundaries.
func ExportTrimmedSTEPAP242(m *model.AircraftModel, opts STEPPMIOptions) ([]byte, error) {
	if m == nil {
		return nil, fmt.Errorf("cad: nil AircraftModel")
	}
	if err := evalgate.CheckSTEPOrDXFExport(m); err != nil {
		return nil, err
	}
	raw, err := cadexport.ExportSTEPAP242(BuildTrimmedCADAssembly(m, opts), opts)
	if err != nil {
		return nil, err
	}
	return evalgate.WatermarkSTEP(raw), nil
}

// ExportTrimmedSTL exports a 1:1 mm watertight binary STL with buried wing/tail
// roots cleanly trimmed at fuselage OML intersection boundaries.
func ExportTrimmedSTL(m *model.AircraftModel) ([]byte, error) {
	if m == nil {
		return nil, fmt.Errorf("cad: nil AircraftModel")
	}
	if err := evalgate.CheckFeature(evalgate.FeatureCADExport); err != nil {
		return nil, err
	}
	asm := BuildTrimmedCADAssembly(m, STEPPMIOptions{})
	var tris []cadexport.Triangle
	for _, p := range asm.Parts {
		tris = append(tris, p.Triangles...)
	}
	name := strings.TrimSpace(m.Meta.Name)
	if name == "" {
		name = "Aperture Trimmed OML"
	}
	return cadexport.ExportSTL(name+" (1:1 mm trimmed watertight)", tris)
}

// ExportTrimmed3MF exports a 1:1 mm watertight 3MF archive with buried wing/tail
// roots cleanly trimmed at fuselage OML intersection boundaries.
func ExportTrimmed3MF(m *model.AircraftModel) ([]byte, error) {
	if m == nil {
		return nil, fmt.Errorf("cad: nil AircraftModel")
	}
	if err := evalgate.CheckFeature(evalgate.FeatureCADExport); err != nil {
		return nil, err
	}
	asm := BuildTrimmedCADAssembly(m, STEPPMIOptions{})
	var tris []cadexport.Triangle
	for _, p := range asm.Parts {
		tris = append(tris, p.Triangles...)
	}
	name := strings.TrimSpace(m.Meta.Name)
	if name == "" {
		name = "Aperture Trimmed OML"
	}
	return cadexport.Export3MF(name, tris, map[string]string{
		"Scale": "1:1",
		"Units": "millimeter",
		"Trim":  "wing-body-oml",
	})
}
