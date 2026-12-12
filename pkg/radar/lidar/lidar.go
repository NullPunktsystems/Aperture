// Package lidar bridges Aperture's AircraftModel geometry into
// Gongjang-core/pkg/optics/lidar for 905/1064/1550 nm LiDAR stealth,
// bidirectional reflectance (BRDF), laser cross section (LCS), atmospheric
// link-budget, and Neyman-Pearson detection envelope analysis.
package lidar

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	corelidar "github.com/NullPunktsystems/Gongjang-core/pkg/optics/lidar"
)

type (
	Vec3               = corelidar.Vec3
	Facet              = corelidar.Facet
	Mesh               = corelidar.Mesh
	CoatingMaterial    = corelidar.CoatingMaterial
	CoatingCatalog     = corelidar.CoatingCatalog
	LCSOptions         = corelidar.LCSOptions
	FacetHotspot       = corelidar.FacetHotspot
	LCSResult          = corelidar.LCSResult
	WeatherCondition   = corelidar.WeatherCondition
	AtmosphereSpec     = corelidar.AtmosphereSpec
	SensorSpec         = corelidar.SensorSpec
	LinkBudget         = corelidar.LinkBudget
	DetectionConfig    = corelidar.DetectionConfig
	PolarEnvelopePoint = corelidar.PolarEnvelopePoint
	StealthSummary     = corelidar.StealthSummary
)

const (
	WeatherClear    = corelidar.WeatherClear
	WeatherHaze     = corelidar.WeatherHaze
	WeatherMaritime = corelidar.WeatherMaritime
	WeatherRain     = corelidar.WeatherRain
	WeatherFog      = corelidar.WeatherFog
)

var (
	DefaultCatalog       = corelidar.DefaultCatalog
	ParseCoatingCatalog  = corelidar.ParseCoatingCatalog
	DirectionFromAzEl    = corelidar.DirectionFromAzEl
	EvaluateBRDF         = corelidar.EvaluateBRDF
	AtmospherePreset     = corelidar.AtmospherePreset
	PresetAutomotive905  = corelidar.PresetAutomotive905
	PresetEyeSafe1550    = corelidar.PresetEyeSafe1550
	PresetTactical1064   = corelidar.PresetTactical1064
	ComputeLinkBudget    = corelidar.ComputeLinkBudget
	DetectionProbability = corelidar.DetectionProbability
	MaxDetectionRangeM   = corelidar.MaxDetectionRangeM
	EvaluateStealth      = corelidar.EvaluateStealth
)

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func isFiniteVec3(v Vec3) bool {
	return isFinite(v.X) && isFinite(v.Y) && isFinite(v.Z)
}

func appendPanelMeshFacets(dst []Facet, pm *mesh.PanelMesh, idPrefix, defaultCoatingID string) []Facet {
	if pm == nil || len(pm.Faces) == 0 || len(pm.Vertices) == 0 {
		return dst
	}
	nVerts := uint32(len(pm.Vertices))
	if dst == nil {
		dst = make([]Facet, 0, len(pm.Faces)*2)
	}
	toVec3 := func(v math3d.Vec3) Vec3 {
		return Vec3{X: v.X, Y: v.Y, Z: v.Z}
	}
	tagBase := "f"
	if idPrefix != "" {
		tagBase = idPrefix + "_f"
	}
	for i, f := range pm.Faces {
		if f[0] >= nVerts || f[1] >= nVerts || f[2] >= nVerts {
			continue
		}
		isTri := i < len(pm.FaceIsTri) && pm.FaceIsTri[i]
		v0 := toVec3(pm.Vertices[f[0]])
		v1 := toVec3(pm.Vertices[f[1]])
		v2 := toVec3(pm.Vertices[f[2]])
		if !isFiniteVec3(v0) || !isFiniteVec3(v1) || !isFiniteVec3(v2) {
			continue
		}
		idxStr := strconv.Itoa(i)
		dst = append(dst, Facet{
			ID:        tagBase + idxStr + "_a",
			V0:        v0,
			V1:        v1,
			V2:        v2,
			CoatingID: defaultCoatingID,
		})
		if !isTri && f[3] < nVerts {
			v3 := toVec3(pm.Vertices[f[3]])
			if isFiniteVec3(v3) {
				dst = append(dst, Facet{
					ID:        tagBase + idxStr + "_b",
					V0:        v0,
					V1:        v2,
					V2:        v3,
					CoatingID: defaultCoatingID,
				})
			}
		}
	}
	return dst
}

// BuildLiDARMeshFromPanelMesh converts a PanelMesh into a faceted LiDAR target Mesh.
func BuildLiDARMeshFromPanelMesh(pm *mesh.PanelMesh, name, defaultCoatingID string) *Mesh {
	out := &Mesh{
		Name:             name,
		DefaultCoatingID: defaultCoatingID,
	}
	out.Facets = appendPanelMeshFacets(nil, pm, "", defaultCoatingID)
	return out
}

// BuildAircraftLiDARMesh tessellates all fuselages and wings of m into a
// Gongjang-core LiDAR triangle mesh tagged with coatingID.
func BuildAircraftLiDARMesh(m *model.AircraftModel, coatingID string) (*Mesh, error) {
	if m == nil {
		return nil, errors.New("lidar: nil AircraftModel")
	}
	if strings.TrimSpace(coatingID) == "" {
		coatingID = "lo_dark_matte"
	}
	out := &Mesh{
		Name:             m.Meta.Name,
		DefaultCoatingID: coatingID,
	}
	if out.Name == "" {
		out.Name = m.Meta.ID
	}

	appendPanelMesh := func(pm *mesh.PanelMesh, prefix string) {
		out.Facets = appendPanelMeshFacets(out.Facets, pm, prefix, coatingID)
	}

	compID := uint32(1)
	for _, fus := range m.Geometry.Fuselages {
		ef, err := component.EvaluateFuselage(fus, 16)
		if err != nil {
			return nil, fmt.Errorf("lidar: fuselage %q: %w", fus.ID, err)
		}
		rings := make([][]math3d.Vec3, len(ef.Rings))
		for i, r := range ef.Rings {
			if len(r.Ring3D) > 1 {
				rings[i] = r.Ring3D[:len(r.Ring3D)-1]
			} else {
				rings[i] = r.Ring3D
			}
		}
		fm := mesh.BuildClosedLoftMesh(rings, compID, 1)
		appendPanelMesh(fm, fus.ID)
		compID++
	}

	for _, w := range m.Geometry.Wings {
		ew, err := component.EvaluateWing(w, 19)
		if err != nil {
			return nil, fmt.Errorf("lidar: wing %q: %w", w.ID, err)
		}
		for idx, wm := range mesh.BuildFullWingMeshes(ew, compID, 2) {
			appendPanelMesh(wm, fmt.Sprintf("%s_%d", w.ID, idx))
			compID++
		}
	}

	if len(out.Facets) == 0 {
		return nil, errors.New("lidar: aircraft model produced zero facets")
	}
	return out, nil
}

// ComputeAircraftLiDARStealth evaluates 360-degree monostatic LiDAR laser cross
// section (LCS), detection range envelopes (P_d = 50% and 90%), and peak facet
// hotspots for any AircraftModel and optical coating ID.
func ComputeAircraftLiDARStealth(m *model.AircraftModel, coatingID string, cfg DetectionConfig) (*StealthSummary, error) {
	if strings.TrimSpace(coatingID) == "" {
		coatingID = "lo_dark_matte"
	}
	if !isFinite(cfg.Sensor.WavelengthNM) || cfg.Sensor.WavelengthNM <= 0 {
		cfg.Sensor = PresetTactical1064()
	}
	if !isFinite(cfg.Atmosphere.VisibilityKM) || cfg.Atmosphere.VisibilityKM <= 0 {
		cfg.Atmosphere = AtmospherePreset(WeatherClear)
	}
	if !isFinite(cfg.AzimuthStepDeg) || cfg.AzimuthStepDeg <= 0 {
		cfg.AzimuthStepDeg = 15.0
	} else if cfg.AzimuthStepDeg < 0.5 {
		cfg.AzimuthStepDeg = 0.5
	} else if cfg.AzimuthStepDeg > 90.0 {
		cfg.AzimuthStepDeg = 90.0
	}
	lidarMesh, err := BuildAircraftLiDARMesh(m, coatingID)
	if err != nil {
		return nil, err
	}
	return EvaluateStealth(lidarMesh, cfg)
}
