//go:build !internal_research

package server

import (
	"context"
	"fmt"

	"github.com/NullPunktsystems/Aperture/pkg/model"
)

var builtinRefTemplates = []struct {
	ID       string
	Template string
	Name     string
}{
	{ID: "c172", Template: "c172", Name: "Cessna 172S Skyhawk"},
	{ID: "b747", Template: "b747", Name: "Boeing 747-100"},
	{ID: "hale", Template: "hale", Name: "High-Altitude Long-Endurance Civil UAV"},
}

func buildResearchTemplateModel(template string) (*model.AircraftModel, bool, error) {
	return nil, false, nil
}

func supportedTemplatesHelp() string {
	return "c172, b747, hale"
}

func runComputeRadar(_ context.Context, _ *model.AircraftModel, _ map[string]any) (map[string]any, error) {
	return nil, fmt.Errorf("compute domain unavailable in commercial build")
}
