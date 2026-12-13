// Package livery bridges gongjang-core's livery & decal engine with Aperture's
// aircraft-specific preset selection.
package livery

import (
	"image"
	"image/color"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	gjlivery "github.com/NullPunktsystems/Gongjang-core/pkg/livery"
	"github.com/NullPunktsystems/Gongjang-core/pkg/materials"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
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

// ArrowX1Livery builds the canonical dark slate stealth Have Glass V livery
// for The Arrow (Arrow-X1) with the transparent-background gold laurel emblem
// projected upright on both outer vertical fin faces.
func ArrowX1Livery(finLogoPNG []byte) LiverySpec {
	base, ok := PresetByID("have_glass_v")
	if !ok {
		base = DefaultLivery()
	}
	liv := base.Clone()
	liv.ID = "arrow_x1_stealth_gold"
	liv.Name = "Arrow-X1 Slate Metallic + Gold Emblem"
	liv.TailNumber = "ARW-01"
	liv.Decals = nil
	if len(finLogoPNG) > 0 {
		pngCopy := make([]byte, len(finLogoPNG))
		copy(pngCopy, finLogoPNG)
		// Twin 24 deg canted vertical fins:
		// Root X=12.60..16.20 at Z=0.48; Tip X=14.72..16.07 at Z=2.63.
		// Mid-fin centroid sits at X=14.90, Z=1.52 with ~2.55 m local chord.
		liv.Decals = append(liv.Decals, DecalSpec{
			ID:        "arrow_fin_gold_emblem",
			Kind:      DecalCustomPNGLogo,
			Surface:   SurfaceTailFin,
			AnchorCAD: math3d.Vec3{X: 14.90, Y: 1.60, Z: 1.52},
			SizeM:     [2]float64{1.28, 1.28},
			MirrorLR:  true,
			Opacity:   0.98,
			CustomPNG: pngCopy,
		})
	}
	return liv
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
