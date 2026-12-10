// Package hardware provides Aperture's 3D aerospace hardware catalog,
// internal/external subsystem packaging layouts, procedural watertight 3D
// cutaway meshes, OML protrusion & pairwise clash auditing, built-up mass/CG/
// inertia computation, and coupled aero-propulsive/RCS deltas.
package hardware

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
)

//go:embed defaults/hardware_catalog.json
var catalogJSON []byte

// Category classifies aerospace hardware subsystems.
type Category string

const (
	CategoryEngine      Category = "engine"
	CategoryInletNozzle Category = "inlet_nozzle"
	CategoryFuel        Category = "fuel"
	CategoryAvionics    Category = "avionics"
	CategoryCockpit     Category = "cockpit"
	CategoryWeapons     Category = "weapons"
	CategoryGear        Category = "gear"
)

// MountType indicates whether hardware is packaged inside the OML or carried externally.
type MountType string

const (
	MountInternal MountType = "internal"
	MountExternal MountType = "external"
)

// CatalogEntry defines an industrial aerospace hardware item with nominal SI
// dimensions, mass/fuel, propulsion, electrical, thermal, aerodynamic, and RCS specs.
type CatalogEntry struct {
	ID             string    `json:"id"`
	Name           string    `json:"name"`
	Category       Category  `json:"category"`
	Mount          MountType `json:"mount"`
	LengthM        float64   `json:"length_m"`
	WidthM         float64   `json:"width_m"`
	HeightM        float64   `json:"height_m"`
	DryMassKg      float64   `json:"dry_mass_kg"`
	FuelCapacityKg float64   `json:"fuel_capacity_kg"`
	ThrustSLkN     float64   `json:"thrust_sl_kn"`
	PowerGenKW     float64   `json:"power_gen_kw"`
	PowerDrawKW    float64   `json:"power_draw_kw"`
	HeatRejectKW   float64   `json:"heat_reject_kw"`
	CoolingCapKW   float64   `json:"cooling_cap_kw"`
	DragAreaM2     float64   `json:"drag_area_m2"`
	RCSBoostDBsm   float64   `json:"rcs_boost_dbsm"`
}

var (
	catalogEntries []CatalogEntry
	catalogIndex   map[string]CatalogEntry
)

func init() {
	var list []CatalogEntry
	if err := json.Unmarshal(catalogJSON, &list); err != nil {
		panic(fmt.Sprintf("hardware: failed to parse embedded hardware_catalog.json: %v", err))
	}
	catalogEntries = list
	catalogIndex = make(map[string]CatalogEntry, len(list))
	for _, e := range list {
		catalogIndex[strings.ToLower(strings.TrimSpace(e.ID))] = e
	}
}

// Catalog returns a copy of all industrial aerospace hardware catalog entries.
func Catalog() []CatalogEntry {
	out := make([]CatalogEntry, len(catalogEntries))
	copy(out, catalogEntries)
	return out
}

// Lookup retrieves a CatalogEntry by canonical ID (case-insensitive).
func Lookup(id string) (CatalogEntry, bool) {
	e, ok := catalogIndex[strings.ToLower(strings.TrimSpace(id))]
	return e, ok
}

// ByCategory returns all CatalogEntry items matching the specified Category.
func ByCategory(cat Category) []CatalogEntry {
	var out []CatalogEntry
	for _, e := range catalogEntries {
		if e.Category == cat {
			out = append(out, e)
		}
	}
	return out
}
