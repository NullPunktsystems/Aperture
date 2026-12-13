//go:build internal_research

package main

import (
	"fmt"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	radarbridge "github.com/NullPunktsystems/Aperture/pkg/radar/bridge"
	"github.com/NullPunktsystems/Aperture/pkg/radar/ram"
	"github.com/NullPunktsystems/Aperture/pkg/radar/rcs"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func loadResearchRefAircraft(ref string) (*model.AircraftModel, error) {
	switch ref {
	case "f16", "f16_tp1538", "ref3":
		return refdata.Ref3F16()
	case "5thgen", "5thgen_stealth", "ref5":
		return radarbridge.Build5thGenStealthFighter()
	case "arrow-x1", "arrow":
		return refdata.ArrowX1()
	default:
		return nil, fmt.Errorf("unknown ref aircraft %q", ref)
	}
}

func buildRectPlateYZ(w, h float64) *mesh.PanelMesh {
	hw, hh := 0.5*w, 0.5*h
	return &mesh.PanelMesh{
		Vertices: []math3d.Vec3{
			{X: 0, Y: -hw, Z: -hh},
			{X: 0, Y: -hw, Z: hh},
			{X: 0, Y: hw, Z: hh},
			{X: 0, Y: hw, Z: -hh},
		},
		Faces:       [][4]uint32{{0, 1, 2, 3}},
		FaceIsTri:   []bool{false},
		Normals:     []math3d.Vec3{{X: -1, Y: 0, Z: 0}},
		Areas:       []float64{w * h},
		ComponentID: []uint32{1},
		SurfaceID:   []uint32{1},
	}
}

func runResearchRCSBench() []map[string]any {
	plateW, plateH := 1.0, 0.5
	plateArea := plateW * plateH
	platePM := buildRectPlateYZ(plateW, plateH)
	sphereR := 0.30
	spherePM := mesh.BuildSphereMesh(sphereR, 120, 240)

	var rcsCases []map[string]any
	for _, band := range []struct {
		name   string
		freqHz float64
	}{
		{"X_10GHz", 10e9},
		{"Ka_35GHz", 35e9},
	} {
		lam := ram.Wavelength(band.freqHz)
		cfg := rcs.DefaultConfig()
		cfg.FreqHz = band.freqHz
		cfg.EnableSBR = false
		cfg.EnablePTD = false
		cfg.EnableShadowing = false

		plateExact := 4.0 * math.Pi * plateArea * plateArea / (lam * lam)
		plateExactDB := 10.0 * math.Log10(plateExact)
		plateRes := rcs.NewSolver(platePM, cfg).SolveAspect(0, 0, nil)
		rcsCases = append(rcsCases, map[string]any{
			"case":            "pec_plate_" + band.name,
			"freq_ghz":        band.freqHz / 1e9,
			"po_dbsm":         plateRes.TotalDBSM,
			"analytical_dbsm": plateExactDB,
			"err_db":          math.Abs(plateRes.TotalDBSM - plateExactDB),
		})

		sphereExact := math.Pi * sphereR * sphereR
		sphereExactDB := 10.0 * math.Log10(sphereExact)
		sphereRes := rcs.NewSolver(spherePM, cfg).SolveAspect(0, 0, nil)
		rcsCases = append(rcsCases, map[string]any{
			"case":            "pec_sphere_" + band.name,
			"freq_ghz":        band.freqHz / 1e9,
			"po_dbsm":         sphereRes.TotalDBSM,
			"analytical_dbsm": sphereExactDB,
			"err_db":          math.Abs(sphereRes.TotalDBSM - sphereExactDB),
		})
	}
	return rcsCases
}
