package manifest

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
)

//go:embed presets.json
var presetsJSON []byte

//go:embed liveries.json
var liveriesJSON []byte

// PropulsionPreset describes the default propulsion cycle parameters for a reference aircraft.
type PropulsionPreset struct {
	Name              string  `json:"name"`
	IsPistonProp      bool    `json:"is_piston_prop,omitempty"`
	Arch              string  `json:"arch,omitempty"`
	Fuel              string  `json:"fuel,omitempty"`
	InletType         string  `json:"inlet_type,omitempty"`
	InletPiDMax       float64 `json:"inlet_pi_d_max,omitempty"`
	NozzleType        string  `json:"nozzle_type,omitempty"`
	NozzleCfg         float64 `json:"nozzle_cfg,omitempty"`
	NozzlePiN         float64 `json:"nozzle_pi_n,omitempty"`
	NozzleAreaRatio   float64 `json:"nozzle_area_ratio_max,omitempty"`
	BypassNozzleType  string  `json:"bypass_nozzle_type,omitempty"`
	BypassNozzleCfg   float64 `json:"bypass_nozzle_cfg,omitempty"`
	BypassNozzlePiN   float64 `json:"bypass_nozzle_pi_n,omitempty"`
	DesignMassFlowKgS float64 `json:"design_mass_flow_kg_s,omitempty"`
	BPR               float64 `json:"bpr,omitempty"`
	FPR               float64 `json:"fpr,omitempty"`
	OPR               float64 `json:"opr,omitempty"`
	Tt4MaxK           float64 `json:"tt4_max_k,omitempty"`
	Tt7MaxK           float64 `json:"tt7_max_k,omitempty"`
	HasAfterburner    bool    `json:"has_afterburner,omitempty"`
	PropEta           float64 `json:"prop_eta,omitempty"`
}

// AircraftPreset defines data-driven metadata for a reference or starter aircraft preset.
type AircraftPreset struct {
	ID                        string            `json:"id"`
	Aliases                   []string          `json:"aliases,omitempty"`
	Name                      string            `json:"name"`
	ShortName                 string            `json:"short_name"`
	Regime                    string            `json:"regime"`
	Notes                     string            `json:"notes"`
	DefaultMach               float64           `json:"default_mach"`
	DefaultRAM                string            `json:"default_ram"`
	DefaultLiveryID           string            `json:"default_livery_id"`
	DefaultLiveryName         string            `json:"default_livery_name"`
	DefaultLiveryScheme       string            `json:"default_livery_scheme"`
	DefaultComponentMaterials map[string]string `json:"default_component_materials,omitempty"`
	LogoAsset                 string            `json:"logo_asset,omitempty"`
	Propulsion                PropulsionPreset  `json:"propulsion"`
	IsBuiltIn                 bool              `json:"is_built_in"`
	IsBlank                   bool              `json:"is_blank"`
	ShowOnStartScreen         bool              `json:"show_on_start_screen"`
}

// LiveryButton defines a data-driven UI livery preset button.
type LiveryButton struct {
	ID         string `json:"id"`
	Label      string `json:"label"`
	ShortLabel string `json:"short_label"`
}

var (
	loadOnce       sync.Once
	loadedPresets  []AircraftPreset
	presetIndex    map[string]AircraftPreset
	loadedLiveries []LiveryButton
)

func ensureLoaded() {
	loadOnce.Do(func() {
		if err := json.Unmarshal(presetsJSON, &loadedPresets); err != nil {
			panic(fmt.Sprintf("manifest: invalid embedded presets.json: %v", err))
		}
		if err := json.Unmarshal(liveriesJSON, &loadedLiveries); err != nil {
			panic(fmt.Sprintf("manifest: invalid embedded liveries.json: %v", err))
		}
		presetIndex = make(map[string]AircraftPreset, len(loadedPresets)*2)
		for _, p := range loadedPresets {
			presetIndex[strings.ToLower(strings.TrimSpace(p.ID))] = p
			for _, alias := range p.Aliases {
				key := strings.ToLower(strings.TrimSpace(alias))
				if key != "" {
					presetIndex[key] = p
				}
			}
		}
	})
}

// Presets returns a copy of all aircraft presets from presets.json.
func Presets() []AircraftPreset {
	ensureLoaded()
	out := make([]AircraftPreset, len(loadedPresets))
	copy(out, loadedPresets)
	return out
}

// StartScreenPresets returns all aircraft presets marked show_on_start_screen.
func StartScreenPresets() []AircraftPreset {
	ensureLoaded()
	out := make([]AircraftPreset, 0, len(loadedPresets))
	for _, p := range loadedPresets {
		if p.ShowOnStartScreen {
			out = append(out, p)
		}
	}
	return out
}

// FindPreset resolves a preset by canonical ID or alias (case-insensitive).
func FindPreset(idOrAlias string) (AircraftPreset, bool) {
	ensureLoaded()
	p, ok := presetIndex[strings.ToLower(strings.TrimSpace(idOrAlias))]
	return p, ok
}

// IsBuiltInRefID reports whether idOrAlias matches a built-in preset in presets.json.
func IsBuiltInRefID(idOrAlias string) bool {
	p, ok := FindPreset(idOrAlias)
	return ok && p.IsBuiltIn
}

// Liveries returns a copy of all UI livery preset buttons from liveries.json.
func Liveries() []LiveryButton {
	ensureLoaded()
	out := make([]LiveryButton, len(loadedLiveries))
	copy(out, loadedLiveries)
	return out
}
