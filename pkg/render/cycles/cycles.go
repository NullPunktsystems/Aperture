// Package cycles provides a headless Blender 5.1+ Cycles PBR photorealistic
// renderer for Aperture 3D scenes, delegating material translation, studio
// lighting rigs, multi-material OBJ export, and Cycles script generation to
// Gongjang-core/pkg/render/studio.
package cycles

import (
	"context"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	corescene "github.com/NullPunktsystems/Gongjang-core/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/studio"
)

const deviceMarker = "APERTURE_CYCLES_DEVICE="

type (
	Preset       = studio.Preset
	Options      = studio.Options
	Result       = studio.Result
	CameraParams = studio.CameraParams
	AreaLight    = studio.AreaLight
	LightingRig  = studio.LightingRig
	PBRMaterial  = studio.PBRMaterial
)

const (
	PresetStudioDark     = studio.PresetStudioDark
	PresetHangarDaylight = studio.PresetHangarDaylight
	PresetTarmacSunset   = studio.PresetTarmacSunset
	PresetXRayCutaway    = studio.PresetXRayCutaway
)

const (
	MatBrushedAl       = studio.MatBrushedAl
	MatStealthRAM      = studio.MatStealthRAM
	MatTitaniumDark    = studio.MatTitaniumDark
	MatInconelHot      = studio.MatInconelHot
	MatGoldITOGlass    = studio.MatGoldITOGlass
	MatFuelAmber       = studio.MatFuelAmber
	MatEngineFan       = studio.MatEngineFan
	MatGearboxCast     = studio.MatGearboxCast
	MatCockpitInterior = studio.MatCockpitInterior
	MatAvionicAnodized = studio.MatAvionicAnodized
	MatGlassXRay       = studio.MatGlassXRay
	MatNoseRadome      = studio.MatNoseRadome
	MatClashCrimson    = studio.MatClashCrimson
)

var (
	ErrBlenderNotFound = studio.ErrBlenderNotFound
	ErrEmptyScene      = studio.ErrEmptyScene
	ErrInvalidOptions  = studio.ErrInvalidOptions

	DefaultOptions  = studio.DefaultOptions
	Available       = studio.Available
	ValidateOptions = studio.ValidateOptions
	ExportSceneOBJ  = studio.ExportSceneOBJ
	ResolveCamera   = studio.ResolveCamera
)

// RenderScene executes a headless Blender Cycles PBR studio render gated by FeatureStudioRender.
func RenderScene(ctx context.Context, sc *corescene.Scene, opts Options) (*Result, error) {
	if err := evalgate.CheckFeature(evalgate.FeatureStudioRender); err != nil {
		return nil, err
	}
	return studio.RenderScene(ctx, sc, opts)
}

func parseDeviceUsed(stdout string) string {
	for _, line := range strings.Split(stdout, "\n") {
		if idx := strings.Index(line, deviceMarker); idx >= 0 {
			if val := strings.TrimSpace(line[idx+len(deviceMarker):]); val != "" {
				return val
			}
		}
	}
	return "CPU"
}

func lastLines(s string, maxLines int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) <= maxLines {
		return strings.Join(lines, " | ")
	}
	return strings.Join(lines[len(lines)-maxLines:], " | ")
}
