//go:build !internal_research

package app

import (
	"context"

	"github.com/NullPunktsystems/Aperture/pkg/evo"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	gjapp "github.com/NullPunktsystems/Gongjang-core/pkg/app"
)

type researchObservablesState struct{}

type researchISARState struct{}

func defaultInitialRef() (string, *model.AircraftModel) {
	m, err := refdata.Ref1C172()
	if err != nil {
		m = defaultDemoAircraft()
	}
	return "ref1_c172", m
}

func defaultInitialMach() float64 {
	return 0.20
}

func defaultFallbackRefID() string {
	return "ref1_c172"
}

func defaultFallbackRefModel() (*model.AircraftModel, error) {
	return refdata.Ref1C172()
}

func defaultWorkstationFallbackRefID() string {
	return "ref1_c172"
}

func registerResearchRefFactories(_ map[string]func() (*model.AircraftModel, error)) {}

func (c *Controller) initObservablesDefaults() {}

func (c *Controller) setRadarRAMName(_ string) {}

func (c *Controller) clearObservablesLocked() {}

func (c *Controller) computeObservablesSnapshot(_ context.Context, _ *model.AircraftModel, _ string, _ float64) any {
	return nil
}

func (c *Controller) applyObservablesLocked(_ any) {}

func (c *Controller) buildSceneRCSOverlay(_ *scene.MeshBuffer) *scene.AeroOverlay {
	return nil
}

// ObservablesEnabled reports whether low-observable/radar analysis is compiled into this build.
func (c *Controller) ObservablesEnabled() bool { return false }

// RadarFrontalDBSM returns the frontal median RCS when observables analysis is enabled.
func (c *Controller) RadarFrontalDBSM() (float64, bool) { return 0, false }

// RadarBVRDeltaKm returns the first-look range delta when observables analysis is enabled.
func (c *Controller) RadarBVRDeltaKm() (float64, bool) { return 0, false }

// RadarRAMLabel returns the active coating label when observables analysis is enabled.
func (c *Controller) RadarRAMLabel() string { return "" }

func observablesPluginTabs() []gjapp.TabSpec { return nil }

func defaultEvoBehaviorAxisOptions() [3]EvoBehaviorAxisOption {
	return [3]EvoBehaviorAxisOption{
		{Label: "L/D vs Wing Mass", Axes: [2]string{"L_D", "wing_mass_kg"}},
		{Label: "Range vs Turn Rate", Axes: [2]string{"L_D", "stealth_agility"}},
		{Label: "Mass vs Static Margin", Axes: [2]string{"wing_mass_kg", "static_margin_pct"}},
	}
}

func formatEvoResearchBestMetric(_ evo.PartKind, _ evo.GenerationEvent) (string, bool) {
	return "", false
}
