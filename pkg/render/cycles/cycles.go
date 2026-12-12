// Package cycles provides a headless Blender 5.1+ Cycles PBR photorealistic
// renderer for Aperture 3D scenes, delegating material translation, studio
// lighting rigs, multi-material OBJ export, and Cycles script generation to
// Gongjang-core/pkg/render/studio.
package cycles

import (
	"strings"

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
	RenderScene     = studio.RenderScene
)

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
