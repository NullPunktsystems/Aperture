//go:build !internal_research

package livebackend

import (
	"context"
	"fmt"

	"github.com/NullPunktsystems/Aperture/pkg/model"
)

type selfCheckRefEntry struct {
	id     string
	loader func() (*model.AircraftModel, error)
}

func researchTemplateModel(_ string) *model.AircraftModel {
	return nil
}

func (lb *LiveBackend) dispatchResearchTool(_ context.Context, _ string, _ *model.AircraftModel, _ map[string]any) (any, bool, error) {
	return nil, false, nil
}

func (lb *LiveBackend) handleCompISARImage(_ context.Context, _ *model.AircraftModel, _ map[string]any) (any, error) {
	return nil, fmt.Errorf("tool unavailable in commercial build")
}

func researchSelfCheckRefs() []selfCheckRefEntry {
	return nil
}

func evalResearchDebugTraceRadar(_ context.Context, _ *model.AircraftModel, _ map[string]any) (bool, error) {
	return false, fmt.Errorf("subsystem unavailable in commercial build")
}

func evalResearchSelfCheckRadar(_ context.Context, _ *model.AircraftModel) bool {
	return true
}

func evalResearchPLMRadar(_ context.Context, _ *model.AircraftModel, _ string, _, _ float64, _ map[string]float64) {
}
