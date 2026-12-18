// Package evo implements Aperture's GPU-accelerated multi-objective evolutionary
// part optimization engine, 2D SIMP structural topology optimization, local GPU
// (Vulkan/ROCm) compute routing, and automatic Google Colab CLI cloud offload.
package evo

import (
	"fmt"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/evo/topology"
	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/colab"
	"github.com/NullPunktsystems/Gongjang-core/pkg/compute"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// PartKind identifies which aircraft subsystem/part is being evolved.
type PartKind string

const (
	PartAirfoilCST         PartKind = "airfoil_cst"
	PartWingPlanform       PartKind = "wing_planform"
	PartWingboxRibTopology PartKind = "wingbox_rib_topology"
	PartStealthChineTail   PartKind = "stealth_chine_tail"
	PartSDuctNozzle        PartKind = "sduct_nozzle"
	PartFullAircraft       PartKind = "full_aircraft"
)

// ComputeBackendKind re-exports compute.BackendKind for ergonomic callers.
type ComputeBackendKind = compute.BackendKind

const (
	BackendAuto     ComputeBackendKind = compute.BackendAuto
	BackendCPU      ComputeBackendKind = compute.BackendCPU
	BackendLocalGPU ComputeBackendKind = compute.BackendLocalGPU
	BackendColabGPU ComputeBackendKind = compute.BackendColabGPU
)

// ColabGPU re-exports colab.GPU (strictly whitelisted: T4, L4, G4, A100, H100).
type ColabGPU = colab.GPU

const (
	ColabGPUT4   ColabGPU = colab.GPUT4
	ColabGPUL4   ColabGPU = colab.GPUL4
	ColabGPUG4   ColabGPU = colab.GPUG4
	ColabGPUA100 ColabGPU = colab.GPUA100
	ColabGPUH100 ColabGPU = colab.GPUH100
)

// AutoOffloadPolicy re-exports compute.AutoOffloadPolicy.
type AutoOffloadPolicy = compute.AutoOffloadPolicy

// DefaultAutoOffloadPolicy returns production defaults for hybrid local/Colab offload.
func DefaultAutoOffloadPolicy() AutoOffloadPolicy {
	return compute.DefaultAutoOffloadPolicy()
}

// ObjectivePreset selects a plain-English multi-objective optimization emphasis.
type ObjectivePreset string

const (
	ObjectiveBalanced    ObjectivePreset = "balanced"
	ObjectiveMaxRange    ObjectivePreset = "max_range"
	ObjectiveMinRCS      ObjectivePreset = "min_rcs"
	ObjectiveLightWeight ObjectivePreset = "light_weight"
)

// EvolutionConfig configures an evolutionary or topology optimization run.
type EvolutionConfig struct {
	Part                    PartKind             `json:"part"`
	Objective               ObjectivePreset      `json:"objective,omitempty"`
	Backend                 ComputeBackendKind   `json:"backend"`
	ColabGPU                ColabGPU             `json:"colab_gpu"`
	AutoPolicy              AutoOffloadPolicy    `json:"auto_policy"`
	PopSize                 int                  `json:"pop_size"`    // Population size (8..128, default 16)
	Generations             int                  `json:"generations"` // Evolution loops (5..500, default 20)
	Seed                    int64                `json:"seed"`
	CrossoverProb           float64              `json:"crossover_prob"`                      // SBX crossover probability (default 0.9)
	MutationProb            float64              `json:"mutation_prob"`                       // Per-gene polynomial mutation prob (default 1/N)
	MutationSigma           float64              `json:"mutation_sigma,omitempty"`            // Mutation perturbation scale (default 0.25)
	EtaC                    float64              `json:"eta_c"`                               // SBX distribution index (default 15)
	EtaM                    float64              `json:"eta_m"`                               // Polynomial mutation index (default 20)
	FlightMach              float64              `json:"flight_mach"`                         // Design point Mach
	TargetMach              float64              `json:"target_mach,omitempty"`               // Optional UI alias for FlightMach
	AltitudeM               float64              `json:"altitude_m"`                          // Design point altitude [m]
	AlphaDeg                float64              `json:"alpha_deg"`                           // Design AoA [deg]
	MinThickness            float64              `json:"min_thickness"`                       // Airfoil min t/c constraint
	MaxThickness            float64              `json:"max_thickness"`                       // Airfoil max t/c constraint
	MinStaticMarginPct      float64              `json:"min_static_margin_pct,omitempty"`     // Optional static margin floor [% MAC]
	MaxRCSdBsm              float64              `json:"max_rcs_dbsm,omitempty"`              // Optional frontal RCS ceiling [dBsm] (0 = disabled)
	MaxStallSpeedMS         float64              `json:"max_stall_speed_ms,omitempty"`        // Optional stall speed ceiling [m/s] (0 = disabled)
	MinFuelVolumeM3         float64              `json:"min_fuel_volume_m3,omitempty"`        // Optional internal wing volume floor [m^3] (0 = disabled)
	PreserveSubsonicAirfoil bool                 `json:"preserve_subsonic_airfoil,omitempty"` // Keep subsonic airfoil family during full-aircraft optimization
	VariableConstraints     []VariableConstraint `json:"variable_constraints,omitempty"`      // Per-gene lock & [min, max] bounds
	SIMPConfig              *topology.SIMPConfig `json:"simp_config,omitempty"`
	TargetWingID            string               `json:"target_wing_id,omitempty"` // Optional wing ID override
	ColabClient             *colab.Client        `json:"-"`                        // Optional injected Colab client for tests/UI

	// Online Neural-Ensemble Surrogate-Assisted Evolution settings (pkg/evo/neural)
	UseNeuralSurrogate  bool             `json:"use_neural_surrogate"` // Enable 5-MLP deep ensemble UCB screening
	SurrogateOversample int              `json:"surrogate_oversample"` // Oversampling factor before screening (default 10)
	SurrogateBeta       float64          `json:"surrogate_beta"`       // UCB/LCB exploration weight (default 1.25)
	SurrogateWarmup     int              `json:"surrogate_warmup"`     // Minimum exact evals before surrogate activates (default 16)
	UseMAPElites        bool             `json:"use_map_elites,omitempty"`
	MAPElitesConfig     *MAPElitesConfig `json:"map_elites_config,omitempty"`
}

// Normalized fills zero fields with deterministic aerospace defaults.
func (c EvolutionConfig) Normalized() EvolutionConfig {
	if c.Part == "" {
		c.Part = PartAirfoilCST
	}
	if c.Objective == "" {
		c.Objective = ObjectiveBalanced
	}
	if c.Backend == "" {
		c.Backend = BackendAuto
	}
	if c.ColabGPU == "" {
		c.ColabGPU = ColabGPUT4
	}
	if c.AutoPolicy.ColabEscalationThreshold <= 0 {
		c.AutoPolicy = DefaultAutoOffloadPolicy()
	}
	if c.PopSize < 4 {
		c.PopSize = 16
	} else if c.PopSize > 128 {
		c.PopSize = 128
	}
	if c.Generations < 1 {
		c.Generations = 20
	} else if c.Generations > 500 {
		c.Generations = 500
	}
	if c.Seed == 0 {
		c.Seed = 42
	}
	if !isFiniteF64(c.CrossoverProb) || c.CrossoverProb <= 0 || c.CrossoverProb > 1 {
		c.CrossoverProb = 0.9
	}
	if !isFiniteF64(c.MutationProb) || c.MutationProb < 0 || c.MutationProb > 1 {
		c.MutationProb = 0
	}
	if !isFiniteF64(c.MutationSigma) || c.MutationSigma <= 0 || c.MutationSigma > 1.0 {
		c.MutationSigma = 0.25
	}
	if !isFiniteF64(c.EtaC) || c.EtaC <= 0 {
		c.EtaC = 15.0
	}
	if !isFiniteF64(c.EtaM) || c.EtaM <= 0 {
		c.EtaM = 20.0
	}
	if !isFiniteF64(c.TargetMach) || c.TargetMach < 0 {
		c.TargetMach = 0
	}
	if !isFiniteF64(c.FlightMach) || c.FlightMach < 0 {
		c.FlightMach = 0
	}
	if c.TargetMach > 0 && c.FlightMach <= 0 {
		c.FlightMach = c.TargetMach
	}
	if c.FlightMach <= 0 {
		if c.Part == PartAirfoilCST {
			c.FlightMach = 0.25
		} else {
			c.FlightMach = 0.85
		}
	}
	if c.TargetMach <= 0 {
		c.TargetMach = c.FlightMach
	}
	if !isFiniteF64(c.AltitudeM) || c.AltitudeM <= 0 {
		c.AltitudeM = 6000.0
	}
	if !isFiniteF64(c.AlphaDeg) || c.AlphaDeg == 0 {
		c.AlphaDeg = 3.0
	}
	if !isFiniteF64(c.MinThickness) || c.MinThickness <= 0 {
		c.MinThickness = 0.06
	}
	if !isFiniteF64(c.MaxThickness) || c.MaxThickness <= 0 {
		c.MaxThickness = 0.16
	}
	if c.MinThickness > c.MaxThickness {
		c.MinThickness, c.MaxThickness = c.MaxThickness, c.MinThickness
	}
	if !isFiniteF64(c.MinStaticMarginPct) {
		c.MinStaticMarginPct = 0
	}
	if !isFiniteF64(c.MaxRCSdBsm) {
		c.MaxRCSdBsm = 0
	}
	if !isFiniteF64(c.MaxStallSpeedMS) || c.MaxStallSpeedMS < 0 {
		c.MaxStallSpeedMS = 0
	}
	if !isFiniteF64(c.MinFuelVolumeM3) || c.MinFuelVolumeM3 < 0 {
		c.MinFuelVolumeM3 = 0
	}
	if !isFiniteF64(c.SurrogateBeta) || c.SurrogateBeta < 0 {
		c.SurrogateBeta = 0
	}
	return c
}

// WorkloadScore estimates total compute complexity for BackendAuto routing.
func (c EvolutionConfig) WorkloadScore() int {
	pop := c.PopSize
	if pop < 0 {
		pop = 0
	}
	gens := c.Generations
	if gens < 0 {
		gens = 0
	}
	mult := 1
	switch c.Part {
	case PartWingPlanform:
		mult = 4
	case PartWingboxRibTopology:
		mult = 6
	case PartStealthChineTail:
		mult = 3
	case PartSDuctNozzle:
		mult = 2
	case PartFullAircraft:
		mult = 8
	default:
		mult = 1
	}
	return pop * gens * mult
}

// Candidate represents one evaluated design in the evolutionary population.
type Candidate struct {
	ID             string               `json:"id"`
	Part           PartKind             `json:"part"`
	Generation     int                  `json:"generation"`
	Genome         []float64            `json:"genome"`
	Objectives     []float64            `json:"objectives"` // Minimization objectives for NSGA-II
	ObjectiveNames []string             `json:"objective_names"`
	Metrics        map[string]float64   `json:"metrics"` // Human-readable physical metrics (L/D, RCS_dBsm, etc.)
	ConstraintViol float64              `json:"constraint_viol"`
	ScalarScore    float64              `json:"scalar_score"` // Higher is better (convenience ranking)
	Rank           int                  `json:"rank"`         // Pareto front rank (0 = non-dominated)
	CrowdingDist   float64              `json:"crowding_dist"`
	Topology       *topology.SIMPResult `json:"topology,omitempty"`
}

// GenerationEvent is streamed live to the Gio UI and MCP clients after each generation.
type GenerationEvent struct {
	Generation         int                `json:"generation"`
	TotalGens          int                `json:"total_gens"`
	Backend            ComputeBackendKind `json:"backend"`
	BestScore          float64            `json:"best_score"`
	BaselineScore      float64            `json:"baseline_score"`
	ParetoSize         int                `json:"pareto_size"`
	BestMetrics        map[string]float64 `json:"best_metrics"`
	ElapsedMS          int64              `json:"elapsed_ms"`
	Message            string             `json:"message,omitempty"`
	SurrogateEnabled   bool               `json:"surrogate_enabled"`
	SurrogateR2        float64            `json:"surrogate_r2,omitempty"`
	SurrogateMAE       float64            `json:"surrogate_mae,omitempty"`
	ScreenedCandidates int                `json:"screened_candidates,omitempty"`
	ExactEvalsSaved    int                `json:"exact_evals_saved,omitempty"`
}

// ProgressFunc receives live GenerationEvents during an evolution run.
type ProgressFunc func(ev GenerationEvent)

// EvolutionResult summarizes the completed evolutionary run.
type EvolutionResult struct {
	Part             PartKind             `json:"part"`
	BackendRequested ComputeBackendKind   `json:"backend_requested"`
	BackendUsed      ComputeBackendKind   `json:"backend_used"`
	RoutingReason    string               `json:"routing_reason"`
	ColabSession     string               `json:"colab_session,omitempty"`
	GPUProbe         compute.GPUProbe     `json:"gpu_probe"`
	Baseline         Candidate            `json:"baseline"`
	Best             Candidate            `json:"best"`
	ParetoFront      []Candidate          `json:"pareto_front"`
	History          []GenerationEvent    `json:"history"`
	TopologyResult   *topology.SIMPResult `json:"topology_result,omitempty"`
	MAPElites        *MAPElitesArchive    `json:"map_elites,omitempty"`
	ElapsedMS        int64                `json:"elapsed_ms"`
	FallbackWarning  string               `json:"fallback_warning,omitempty"`
}

// ApplyCandidateToModel returns an atomic, reversible model.Command that applies
// an evolved Candidate to an AircraftModel with full Undo/Redo support.
func ApplyCandidateToModel(m *model.AircraftModel, cand Candidate) model.Command {
	if m == nil {
		return &model.FuncCommand{
			CmdID:  "evo:apply:nil",
			Desc:   "Apply evolved candidate (nil model)",
			DoFn:   func(*model.AircraftModel) error { return fmt.Errorf("evo: nil AircraftModel") },
			UndoFn: func(*model.AircraftModel) error { return nil },
		}
	}
	origSnapshot, _ := m.Clone()

	return &model.FuncCommand{
		CmdID: fmt.Sprintf("evo:apply:%s:%s", cand.Part, cand.ID),
		Desc:  fmt.Sprintf("Apply evolved %s candidate %s (score=%.4f)", cand.Part, cand.ID, cand.ScalarScore),
		Paths: changedPathsForPart(cand.Part),
		DoFn: func(target *model.AircraftModel) error {
			return mutateModelForCandidate(target, cand)
		},
		UndoFn: func(target *model.AircraftModel) error {
			if origSnapshot == nil {
				return fmt.Errorf("evo: missing undo snapshot")
			}
			restored, err := origSnapshot.Clone()
			if err != nil {
				return err
			}
			*target = *restored
			return nil
		},
	}
}

func changedPathsForPart(part PartKind) []string {
	switch part {
	case PartAirfoilCST:
		return []string{"geometry.wings.main_wing.sections.airfoil"}
	case PartWingPlanform:
		return []string{"geometry.wings.main_wing", "ref"}
	case PartWingboxRibTopology:
		return []string{"structure", "meta.tags"}
	case PartStealthChineTail:
		return []string{"geometry.wings.vtail"}
	case PartSDuctNozzle:
		return []string{"geometry.nacelles"}
	case PartFullAircraft:
		return []string{"geometry.wings", "geometry.fuselages", "propulsion", "ref", "meta.tags"}
	default:
		return []string{"geometry"}
	}
}

func mutateModelForCandidate(m *model.AircraftModel, cand Candidate) error {
	return mutateModelForCandidateWithConfig(m, cand, EvolutionConfig{})
}

func mutateModelForCandidateWithConfig(m *model.AircraftModel, cand Candidate, cfg EvolutionConfig) error {
	if m == nil {
		return fmt.Errorf("evo: nil AircraftModel")
	}
	for i, v := range cand.Genome {
		if !isFiniteF64(v) {
			return fmt.Errorf("evo: non-finite gene[%d] in candidate genome", i)
		}
	}
	switch cand.Part {
	case PartAirfoilCST:
		if len(cand.Genome) < 4 || len(cand.Genome)%2 != 0 {
			return fmt.Errorf("evo: invalid CST genome length %d", len(cand.Genome))
		}
		half := len(cand.Genome) / 2
		upper := append([]float64(nil), cand.Genome[:half]...)
		lower := append([]float64(nil), cand.Genome[half:]...)
		idx := findTargetWingIndex(m, cfg.TargetWingID, "main_wing", "wing")
		if idx < 0 {
			return fmt.Errorf("evo: no main_wing found in model")
		}
		for si := range m.Geometry.Wings[idx].Sections {
			m.Geometry.Wings[idx].Sections[si].Airfoil = model.AirfoilSpec{
				Type:     "cst",
				Code:     fmt.Sprintf("EVO-CST-%s", cand.ID),
				UpperCST: upper,
				LowerCST: lower,
				TEGap:    0.002,
			}
		}
		return nil

	case PartWingPlanform:
		// Genome: [halfSpanM, sweepRad, taper, twistTipRad, dihedralRad]
		if len(cand.Genome) < 5 {
			return fmt.Errorf("evo: invalid wing planform genome length %d", len(cand.Genome))
		}
		idx := findTargetWingIndex(m, cfg.TargetWingID, "main_wing", "wing")
		if idx < 0 {
			return fmt.Errorf("evo: no main_wing found in model")
		}
		w := &m.Geometry.Wings[idx]
		if len(w.Sections) < 2 {
			return fmt.Errorf("evo: main_wing needs at least 2 sections")
		}
		halfSpan := cand.Genome[0]
		sweepRad := cand.Genome[1]
		taper := cand.Genome[2]
		twistTip := cand.Genome[3]
		dihedral := cand.Genome[4]

		rootChord := w.Sections[0].Chord
		if rootChord <= 0 {
			rootChord = 3.0
		}
		tipChord := rootChord * taper
		last := len(w.Sections) - 1
		for i := 1; i <= last; i++ {
			eta := float64(i) / float64(last)
			w.Sections[i].SpanY = halfSpan * eta
			w.Sections[i].Chord = rootChord + (tipChord-rootChord)*eta
			w.Sections[i].SweepRad = sweepRad
			w.Sections[i].TwistRad = twistTip * eta
			w.Sections[i].Dihedral = dihedral
		}
		w.Sections[0].SweepRad = sweepRad
		w.Sections[0].Dihedral = dihedral

		// Recompute ReferenceGeom SRef, BRef, CRef, and MRCCAD (25% MAC) from evaluated wing.
		if ew, err := component.EvaluateWing(*w, 17); err == nil && ew.Metrics.PlanformArea > 0 {
			m.Ref.SRef = ew.Metrics.PlanformArea
			m.Ref.BRef = ew.Metrics.Span
			m.Ref.CRef = ew.Metrics.MAC
			m.Ref.MRCCAD = math3d.Vec3{
				X: ew.Metrics.MACLE.X + 0.25*ew.Metrics.MAC,
				Y: ew.Metrics.MACLE.Y,
				Z: ew.Metrics.MACLE.Z,
			}
			return nil
		}
		sHalf := 0.5 * (rootChord + tipChord) * halfSpan
		if w.Symmetric {
			m.Ref.SRef = 2.0 * sHalf
			m.Ref.BRef = 2.0 * halfSpan
		} else {
			m.Ref.SRef = sHalf
			m.Ref.BRef = halfSpan
		}
		m.Ref.CRef = (2.0 / 3.0) * rootChord * (1.0 + taper + taper*taper) / math.Max(1e-6, 1.0+taper)
		return nil

	case PartWingboxRibTopology:
		if cand.Topology != nil {
			massRed := cand.Topology.MassReductionPct
			if !isFiniteF64(massRed) {
				massRed = 0
			}
			// Record mass reduction & topology tag on model metadata
			tag := fmt.Sprintf("simp_rib_mass_red_%.1fpct", massRed)
			m.Meta.Tags = appendUniqueTag(m.Meta.Tags, tag)
		}
		return nil

	case PartStealthChineTail:
		// Genome: [cantDeg, leSweepDeg, teSweepDeg]
		if len(cand.Genome) < 3 {
			return fmt.Errorf("evo: invalid stealth tail genome length %d", len(cand.Genome))
		}
		cantRad := cand.Genome[0] * math.Pi / 180.0
		leSweepRad := cand.Genome[1] * math.Pi / 180.0
		teSweepRad := cand.Genome[2] * math.Pi / 180.0

		idx := findWingByRoles(m, "vtail", "vstab")
		if idx < 0 {
			// Add a canted twin V-tail if the baseline had none
			m.Geometry.Wings = append(m.Geometry.Wings, model.WingSpec{
				ID:        "evo_vtail",
				Name:      "Evolved Canted V-Tail",
				Role:      "vtail",
				Symmetric: true,
				OriginCAD: math3d.Vec3{X: 11.0, Y: 0.6, Z: 0.3},
				Sections: []model.WingSection{
					{SpanY: 0.0, Chord: 2.2, SweepRad: leSweepRad, Dihedral: math.Pi/2 - cantRad, SweepFrac: 0.0, Airfoil: model.AirfoilSpec{Type: "biconvex", ThickMax: 0.05}},
					{SpanY: 1.8, Chord: 1.0, SweepRad: leSweepRad, Dihedral: math.Pi/2 - cantRad, SweepFrac: 0.0, Airfoil: model.AirfoilSpec{Type: "biconvex", ThickMax: 0.04}},
				},
			})
			return nil
		}
		w := &m.Geometry.Wings[idx]
		w.Role = "vtail"
		w.Symmetric = true
		dihedral := math.Pi/2.0 - cantRad
		if len(w.Sections) >= 2 {
			dy := math.Max(0.5, math.Abs(w.Sections[len(w.Sections)-1].SpanY-w.Sections[0].SpanY))
			rootC := math.Max(0.8, w.Sections[0].Chord)
			// Choose tip chord so TE sweep matches teSweepRad
			tipC := rootC + dy*(math.Tan(teSweepRad)-math.Tan(leSweepRad))
			tipC = math.Max(0.35*rootC, math.Min(0.95*rootC, tipC))
			w.Sections[0].Dihedral = dihedral
			w.Sections[0].SweepFrac = 0.0
			w.Sections[0].SweepRad = leSweepRad
			last := len(w.Sections) - 1
			w.Sections[last].Chord = tipC
			w.Sections[last].Dihedral = dihedral
			w.Sections[last].SweepFrac = 0.0
			w.Sections[last].SweepRad = leSweepRad
		}
		return nil

	case PartSDuctNozzle:
		// Genome: [sDuctOffsetRatio, sDuctLengthRatio, nozzleAspectRatio]
		if len(cand.Genome) < 3 {
			return fmt.Errorf("evo: invalid sduct/nozzle genome length %d", len(cand.Genome))
		}
		offsetRatio := math.Max(0.0, cand.Genome[0])
		lengthRatio := math.Max(1.0, cand.Genome[1])
		nozzleAR := math.Max(1.0, cand.Genome[2])
		exitScale := math.Max(0.55, math.Min(1.15, math.Sqrt(2.0/nozzleAR)))
		maxDiaScale := 1.0 + 0.35*offsetRatio
		if len(m.Geometry.Nacelles) == 0 {
			d := 0.85
			m.Geometry.Nacelles = append(m.Geometry.Nacelles, model.NacelleSpec{
				ID:         "evo_nacelle",
				Name:       "Evolved S-Duct & 2D Stealth Nozzle",
				OriginCAD:  math3d.Vec3{X: 4.5, Y: 0.7, Z: -0.1},
				Length:     lengthRatio * d,
				InletDia:   d,
				MaxDia:     d * maxDiaScale,
				ExitDia:    d * exitScale,
				InletType:  "dsi",
				NozzleType: "tvc_2d",
				Symmetric:  true,
			})
		} else {
			for i := range m.Geometry.Nacelles {
				m.Geometry.Nacelles[i].InletType = "dsi"
				m.Geometry.Nacelles[i].NozzleType = "tvc_2d"
				d := math.Max(0.5, m.Geometry.Nacelles[i].InletDia)
				m.Geometry.Nacelles[i].Length = lengthRatio * d
				m.Geometry.Nacelles[i].MaxDia = d * maxDiaScale
				m.Geometry.Nacelles[i].ExitDia = d * exitScale
			}
		}
		m.Meta.Tags = appendUniqueTag(m.Meta.Tags, fmt.Sprintf("evo_sduct_offset_%.2f", offsetRatio))
		m.Meta.Tags = appendUniqueTag(m.Meta.Tags, fmt.Sprintf("evo_nozzle_ar_%.2f", nozzleAR))
		return nil

	case PartFullAircraft:
		// 11-gene full-aircraft genome:
		// [0] wingSweepDeg (-35..+55), [1] halfSpanM, [2] taper, [3] tcRatio,
		// [4] tailAreaFrac, [5] tailArmFrac, [6] vtailCantDeg, [7] fuseFineness,
		// [8] engineOPR, [9] engineBPR, [10] cgFracMAC
		if len(cand.Genome) < 11 {
			return fmt.Errorf("evo: invalid full_aircraft genome length %d", len(cand.Genome))
		}
		sweepRad := cand.Genome[0] * math.Pi / 180.0
		halfSpan := cand.Genome[1]
		taper := cand.Genome[2]
		tc := cand.Genome[3]
		tailAreaFrac := cand.Genome[4]
		tailArmFrac := cand.Genome[5]
		cantRad := cand.Genome[6] * math.Pi / 180.0
		fineness := cand.Genome[7]
		opr := cand.Genome[8]
		bpr := cand.Genome[9]
		cgFrac := cand.Genome[10]

		// 1. Update main wing planform & thickness
		if wIdx := findTargetWingIndex(m, cfg.TargetWingID, "main_wing", "wing"); wIdx >= 0 {
			w := &m.Geometry.Wings[wIdx]
			if len(w.Sections) >= 2 {
				rootChord := w.Sections[0].Chord
				if rootChord <= 0 {
					rootChord = 3.5
				}
				tipChord := rootChord * taper
				last := len(w.Sections) - 1
				for i := 0; i <= last; i++ {
					eta := float64(i) / float64(last)
					w.Sections[i].SpanY = halfSpan * eta
					w.Sections[i].Chord = rootChord + (tipChord-rootChord)*eta
					w.Sections[i].SweepRad = sweepRad
					if shouldPreserveSubsonicAirfoil(w.Sections[i].Airfoil, cfg) {
						w.Sections[i].Airfoil = updatePreservedAirfoilThickness(w.Sections[i].Airfoil, tc)
					} else {
						w.Sections[i].Airfoil = model.AirfoilSpec{Type: "biconvex", ThickMax: tc}
					}
				}
				if ew, err := component.EvaluateWing(*w, 17); err == nil && ew.Metrics.PlanformArea > 0 {
					m.Ref.SRef = ew.Metrics.PlanformArea
					m.Ref.BRef = ew.Metrics.Span
					m.Ref.CRef = ew.Metrics.MAC
					m.Ref.MRCCAD = math3d.Vec3{
						X: ew.Metrics.MACLE.X + cgFrac*ew.Metrics.MAC,
						Y: ew.Metrics.MACLE.Y,
						Z: ew.Metrics.MACLE.Z,
					}
				}
			}
		}

		// 2. Update V-tail / vertical stabilizer cant
		if tIdx := findWingByRoles(m, "vtail", "vstab"); tIdx >= 0 {
			tw := &m.Geometry.Wings[tIdx]
			tw.Role = "vtail"
			tw.Symmetric = true
			dihed := math.Pi/2.0 - cantRad
			for si := range tw.Sections {
				tw.Sections[si].Dihedral = dihed
			}
		}

		// 3. Scale horizontal stabilizer or canard area & arm when present
		fuseLen := 15.0
		if len(m.Geometry.Fuselages) > 0 && len(m.Geometry.Fuselages[0].Sections) >= 2 {
			f := &m.Geometry.Fuselages[0]
			fuseLen = math.Max(4.0, f.Sections[len(f.Sections)-1].StationX-f.Sections[0].StationX)
			// Adjust fuselage cross-section width/height subtly toward target fineness
			maxD := 0.0
			for _, sec := range f.Sections {
				if sec.Width > maxD {
					maxD = sec.Width
				}
			}
			if maxD > 0.2 && fineness > 4.0 {
				targetD := fuseLen / fineness
				scaleD := math.Max(0.75, math.Min(1.25, targetD/maxD))
				for si := range f.Sections {
					f.Sections[si].Width *= scaleD
					f.Sections[si].Height *= scaleD
				}
			}
		}
		if hIdx := findWingByRoles(m, "hstab", "canard"); hIdx >= 0 {
			hw := &m.Geometry.Wings[hIdx]
			if len(hw.Sections) >= 2 {
				scaleA := math.Sqrt(math.Max(0.5, math.Min(1.8, tailAreaFrac/0.22)))
				for si := range hw.Sections {
					hw.Sections[si].SpanY *= scaleA
					hw.Sections[si].Chord *= scaleA
				}
				if hw.Role == "canard" {
					hw.OriginCAD.X = math.Max(1.0, m.Ref.MRCCAD.X-tailArmFrac*fuseLen*0.65)
				} else {
					hw.OriginCAD.X = math.Min(fuseLen-1.0, m.Ref.MRCCAD.X+tailArmFrac*fuseLen)
				}
			}
		}

		// 4. Update propulsion cycle OPR/BPR when present
		for pi := range m.Propulsion {
			m.Propulsion[pi].OPR = opr
			m.Propulsion[pi].BypassRatio = bpr
		}
		m.Meta.Tags = appendUniqueTag(m.Meta.Tags, fmt.Sprintf("evo_full_ac_sweep_%.1fdeg", cand.Genome[0]))
		m.Meta.Tags = appendUniqueTag(m.Meta.Tags, fmt.Sprintf("evo_full_ac_opr_%.1f_bpr_%.2f", opr, bpr))
		return nil
	}
	return fmt.Errorf("evo: unsupported PartKind %q", cand.Part)
}

func findWingByRoles(m *model.AircraftModel, roles ...string) int {
	for _, role := range roles {
		for i, w := range m.Geometry.Wings {
			if w.Role == role {
				return i
			}
		}
	}
	for _, role := range roles {
		if (role == "main_wing" || role == "wing") && len(m.Geometry.Wings) > 0 {
			return 0
		}
	}
	return -1
}

func appendUniqueTag(tags []string, tag string) []string {
	for _, t := range tags {
		if t == tag {
			return tags
		}
	}
	return append(tags, tag)
}
