// Package livery bridges gongjang-core's livery & decal engine with Aperture's
// aircraft-specific preset selection.
package livery

import (
	"image"
	"image/color"
	"strings"

	"github.com/Ingeniumware/aperture/pkg/model"
	gjlivery "github.com/Ingeniumware/gongjang-core/pkg/livery"
	"github.com/Ingeniumware/gongjang-core/pkg/materials"
	"github.com/Ingeniumware/gongjang-core/pkg/math3d"
)

// Decal kind identifiers.
const (
	DecalStarAndBarsLowVis = gjlivery.DecalStarAndBarsLowVis
	DecalStarAndBarsHiVis  = gjlivery.DecalStarAndBarsHiVis
	DecalRoundelTactical   = gjlivery.DecalRoundelTactical
	DecalTailChevron       = gjlivery.DecalTailChevron
	DecalDangerIntake      = gjlivery.DecalDangerIntake
	DecalTailSerial        = gjlivery.DecalTailSerial
	DecalAirlineStripe     = gjlivery.DecalAirlineStripe
	DecalCustomPNGLogo     = gjlivery.DecalCustomPNGLogo
)

// Target 3D aircraft surface identifiers for planar decal projection.
const (
	SurfaceFuselageSide = gjlivery.SurfaceFuselageSide
	SurfaceWingUpper    = gjlivery.SurfaceWingUpper
	SurfaceWingLower    = gjlivery.SurfaceWingLower
	SurfaceTailFin      = gjlivery.SurfaceTailFin
)

type (
	DecalSpec  = gjlivery.DecalSpec
	LiverySpec = gjlivery.LiverySpec
)

func Presets() []LiverySpec {
	return gjlivery.Presets()
}

func PresetByID(id string) (LiverySpec, bool) {
	return gjlivery.PresetByID(id)
}

func DefaultLivery() LiverySpec {
	return gjlivery.DefaultLivery()
}

func NormalizeComponentRole(compName string) string {
	return gjlivery.NormalizeComponentRole(compName)
}

func ResolveMaterial(liv *LiverySpec, compName string, posCAD, normalCAD math3d.Vec3, bbox math3d.BBox3) materials.MaterialSpec {
	return gjlivery.ResolveMaterial(liv, compName, posCAD, normalCAD, bbox)
}

func SampleLiveryAt(liv *LiverySpec, compName string, posCAD, normalCAD math3d.Vec3, bbox math3d.BBox3) (albedo color.RGBA, metallic, roughness float32, decalHit bool) {
	return gjlivery.SampleLiveryAt(liv, compName, posCAD, normalCAD, bbox)
}

func RasterizeDecal(d DecalSpec, res int) (*image.RGBA, error) {
	return gjlivery.RasterizeDecal(d, res)
}

// DefaultForAircraft selects an appropriate built-in livery preset for m.
func DefaultForAircraft(m *model.AircraftModel) LiverySpec {
	if m == nil {
		p, _ := PresetByID("compass_ghost")
		return p
	}
	cls := strings.ToLower(m.Meta.Classification)
	id := strings.ToLower(m.Meta.ID)
	hasStealth := strings.Contains(cls, "stealth") || strings.Contains(id, "stealth") || strings.Contains(id, "5g")
	for _, tag := range m.Meta.Tags {
		t := strings.ToLower(tag)
		if t == "stealth" || t == "lo" || t == "5th_gen" {
			hasStealth = true
		}
	}
	switch {
	case hasStealth:
		p, _ := PresetByID("have_glass_v")
		return p
	case strings.Contains(cls, "fighter") || strings.Contains(cls, "military"):
		p, _ := PresetByID("compass_ghost")
		return p
	case strings.Contains(cls, "airliner") || strings.Contains(cls, "transport") || strings.Contains(cls, "commercial"):
		p, _ := PresetByID("commercial_airline")
		return p
	case strings.Contains(cls, "test") || strings.Contains(cls, "experimental"):
		p, _ := PresetByID("nasa_flight_test")
		return p
	default:
		p, _ := PresetByID("nasa_flight_test")
		return p
	}
}
