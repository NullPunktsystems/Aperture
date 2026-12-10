// Package refdata provides embedded, citation-backed aerospace Verification &
// Validation (V&V) truth datasets and built-in validated Reference Aircraft
// constructors (Ref-1 C172/Navion, Ref-2 B747-100/CRM, Ref-3 F-16 TP-1538,
// Ref-4 HALE UAV).
package refdata

import (
	"embed"
	"encoding/json"
	"fmt"
	"path"
	"sort"
)

//go:embed data/*.json
var embeddedFS embed.FS

// ISA1976Constants holds the ISO 2533 / US Standard Atmosphere 1976 constants.
type ISA1976Constants struct {
	G0             float64 `json:"g0_m_s2"`
	R0Earth        float64 `json:"r0_earth_m"`
	RSpecific      float64 `json:"r_specific_j_kg_k"`
	Gamma          float64 `json:"gamma"`
	SutherlandBeta float64 `json:"sutherland_beta_kg_m_s_k05"`
	SutherlandS    float64 `json:"sutherland_s_k"`
	T0             float64 `json:"t0_k"`
	P0             float64 `json:"p0_pa"`
	Rho0           float64 `json:"rho0_kg_m3"`
}

// ISA1976Checkpoint is a single altitude checkpoint from US Standard Atmosphere 1976.
type ISA1976Checkpoint struct {
	Name               string  `json:"name"`
	GeopotentialAltM   float64 `json:"geopotential_alt_m"`
	GeometricAltM      float64 `json:"geometric_alt_m"`
	LapseRateKPerM     float64 `json:"lapse_rate_k_per_m"`
	TemperatureK       float64 `json:"temperature_k"`
	PressurePa         float64 `json:"pressure_pa"`
	DensityKgM3        float64 `json:"density_kg_m3"`
	SpeedOfSoundMS     float64 `json:"speed_of_sound_m_s"`
	DynamicViscosityPa float64 `json:"dynamic_viscosity_pa_s"`
}

// ISA1976Dataset holds the complete embedded ISA 1976 truth table.
type ISA1976Dataset struct {
	Schema      string              `json:"schema"`
	Title       string              `json:"title"`
	Citation    string              `json:"citation"`
	Constants   ISA1976Constants    `json:"constants"`
	Tolerances  map[string]float64  `json:"tolerances"`
	Checkpoints []ISA1976Checkpoint `json:"checkpoints"`
}

// ScalarTarget represents a validated scalar checkpoint with explicit tolerances.
type ScalarTarget struct {
	Expected float64 `json:"expected"`
	RelTol   float64 `json:"rel_tol,omitempty"`
	AbsTol   float64 `json:"abs_tol,omitempty"`
}

// AirfoilPolarSample is a single (alpha, Cl, Cd, Cm) validation point.
type AirfoilPolarSample struct {
	AlphaRad float64 `json:"alpha_rad"`
	CL       float64 `json:"cl"`
	CD       float64 `json:"cd"`
	CmC4     float64 `json:"cm_c4"`
}

// AirfoilBenchmark holds one 2D airfoil validation dataset.
type AirfoilBenchmark struct {
	ID           string               `json:"id"`
	Name         string               `json:"name"`
	Family       string               `json:"family"`
	Designation  string               `json:"designation"`
	Citation     string               `json:"citation"`
	SolverLevel  string               `json:"solver_level"`
	Condition    map[string]any       `json:"condition,omitempty"`
	Conditions   []map[string]any     `json:"conditions,omitempty"`
	Targets      map[string]any       `json:"targets,omitempty"`
	PolarSamples []AirfoilPolarSample `json:"polar_samples,omitempty"`
	CpRMSEMax    float64              `json:"cp_rmse_max,omitempty"`
}

// AirfoilsDataset holds all embedded 2D airfoil validation benchmarks.
type AirfoilsDataset struct {
	Schema   string             `json:"schema"`
	Title    string             `json:"title"`
	Airfoils []AirfoilBenchmark `json:"airfoils"`
}

// WingsDataset holds all embedded 3D subsonic/transonic/supersonic wing & body benchmarks.
type WingsDataset struct {
	Schema     string                    `json:"schema"`
	Title      string                    `json:"title"`
	Benchmarks map[string]map[string]any `json:"benchmarks"`
}

// EngineCheckpoint is a single propulsion validation operating point.
type EngineCheckpoint struct {
	Name          string  `json:"name"`
	Mach          float64 `json:"mach"`
	AltM          float64 `json:"alt_m"`
	PLA           float64 `json:"pla"`
	Afterburner   bool    `json:"afterburner"`
	Tt3K          float64 `json:"tt3_k,omitempty"`
	Pt3Pa         float64 `json:"pt3_pa,omitempty"`
	NetThrustN    float64 `json:"net_thrust_n"`
	TSFCKgNS      float64 `json:"tsfc_kg_n_s"`
	StationRelTol float64 `json:"station_rel_tol,omitempty"`
	PerfRelTol    float64 `json:"perf_rel_tol"`
}

// EngineBenchmark holds one propulsion cycle-deck benchmark.
type EngineBenchmark struct {
	ID           string             `json:"id"`
	Name         string             `json:"name"`
	Type         string             `json:"type"`
	Citation     string             `json:"citation"`
	DesignParams map[string]float64 `json:"design_params"`
	Checkpoints  []EngineCheckpoint `json:"checkpoints"`
}

// PropulsionDataset holds all embedded propulsion cycle, inlet, and propeller benchmarks.
type PropulsionDataset struct {
	Schema            string            `json:"schema"`
	Title             string            `json:"title"`
	InletMILE5008B    map[string]any    `json:"inlet_mil_e_5008b"`
	Engines           []EngineBenchmark `json:"engines"`
	PropellerBEMTTR640 map[string]any   `json:"propeller_bemt_naca_tr640"`
}

// RefAircraftSpec holds the parsed JSON validation specification for a Reference Aircraft.
type RefAircraftSpec struct {
	Schema             string           `json:"schema"`
	ID                 string           `json:"id"`
	Name               string           `json:"name"`
	Category           string           `json:"category"`
	CertificationBasis string           `json:"certification_basis"`
	Citation           string           `json:"citation"`
	Geometry           map[string]any   `json:"geometry"`
	MassProperties     map[string]any   `json:"mass_properties"`
	StructuralEnvelope map[string]any   `json:"structural_envelope,omitempty"`
	FlightConditions   []map[string]any `json:"flight_conditions,omitempty"`
}

func loadJSON[T any](filename string) (*T, error) {
	raw, err := embeddedFS.ReadFile(path.Join("data", filename))
	if err != nil {
		return nil, fmt.Errorf("refdata: read %s: %w", filename, err)
	}
	var out T
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("refdata: unmarshal %s: %w", filename, err)
	}
	return &out, nil
}

// LoadISA1976 loads the embedded US Standard Atmosphere 1976 checkpoint table.
func LoadISA1976() (*ISA1976Dataset, error) {
	return loadJSON[ISA1976Dataset]("isa1976_checkpoints.json")
}

// LoadAirfoilsValidation loads the embedded 2D airfoil validation dataset.
func LoadAirfoilsValidation() (*AirfoilsDataset, error) {
	return loadJSON[AirfoilsDataset]("airfoils_validation.json")
}

// LoadWingsValidation loads the embedded 3D wing and body validation dataset.
func LoadWingsValidation() (*WingsDataset, error) {
	return loadJSON[WingsDataset]("wings_validation.json")
}

// LoadPropulsionValidation loads the embedded propulsion cycle & propeller dataset.
func LoadPropulsionValidation() (*PropulsionDataset, error) {
	return loadJSON[PropulsionDataset]("propulsion_validation.json")
}

// LoadRefAircraftSpec loads the parsed validation specification for a reference aircraft ID.
func LoadRefAircraftSpec(id string) (*RefAircraftSpec, error) {
	var file string
	switch id {
	case "ref1", "c172", "navion", "ref1_ga_c172_navion":
		file = "ref_aircraft_c172.json"
	case "ref2", "b747", "crm", "ref2_airliner_b747_crm":
		file = "ref_aircraft_b747.json"
	case "ref3", "f16", "ref3_fighter_f16_tp1538":
		file = "ref_aircraft_f16.json"
	case "ref4", "hale", "uav", "ref4_hale_uav":
		file = "ref_aircraft_hale.json"
	default:
		return nil, fmt.Errorf("refdata: unknown reference aircraft ID %q", id)
	}
	return loadJSON[RefAircraftSpec](file)
}

// ListDatasetNames returns the sorted list of all embedded JSON dataset filenames.
func ListDatasetNames() ([]string, error) {
	entries, err := embeddedFS.ReadDir("data")
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	return names, nil
}
