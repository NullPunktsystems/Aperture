//go:build internal_research

package mcp

import (
	_ "embed"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/radar/lidar"
)

//go:embed data/tools.json
var toolsJSON []byte

//go:embed data/prompts.json
var promptsJSON []byte

//go:embed data/resources.json
var resourcesJSON []byte

func expectedCatalogToolCount() int { return 119 }

func handleResearchMCPTool(cur *model.AircraftModel, name string, args map[string]any) (*CallToolResult, bool) {
	if name != "lidar_stealth_analyze" {
		return nil, false
	}
	coatingID, _ := args["coating_id"].(string)
	sensorName, _ := args["sensor_preset"].(string)
	weatherName, _ := args["weather"].(string)
	stepDeg := extractFloat(args["azimuth_step_deg"])
	elevDeg := extractFloat(args["elevation_deg"])
	selfShadow, _ := args["enable_self_shadowing"].(bool)

	sensor := lidar.PresetTactical1064()
	switch strings.ToLower(strings.TrimSpace(sensorName)) {
	case "automotive_905", "905":
		sensor = lidar.PresetAutomotive905()
	case "eyesafe_1550", "1550":
		sensor = lidar.PresetEyeSafe1550()
	}
	atmoSpec := lidar.AtmospherePreset(lidar.WeatherCondition(strings.ToLower(strings.TrimSpace(weatherName))))
	summary, lErr := lidar.ComputeAircraftLiDARStealth(cur, coatingID, lidar.DetectionConfig{
		Sensor:              sensor,
		Atmosphere:          atmoSpec,
		AzimuthStepDeg:      stepDeg,
		ElevationDeg:        elevDeg,
		EnableSelfShadowing: selfShadow,
	})
	if lErr != nil {
		return toDomainResult(lErr), true
	}
	res, _ := TextResult(summary)
	return res, true
}
