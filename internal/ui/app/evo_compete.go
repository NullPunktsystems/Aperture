package app

import (
	"context"
	"fmt"
	"github.com/NullPunktsystems/Aperture/pkg/aerocomp/airfoillab"
	"github.com/NullPunktsystems/Aperture/pkg/aerocomp/fsi"
	"github.com/NullPunktsystems/Aperture/pkg/aerocomp/isar"
	"github.com/NullPunktsystems/Aperture/pkg/aerocomp/sizing"
	"github.com/NullPunktsystems/Aperture/pkg/aerocomp/thermal"
	"github.com/NullPunktsystems/Aperture/pkg/evo"
	"github.com/NullPunktsystems/Aperture/pkg/evo/neural"
	"github.com/NullPunktsystems/Aperture/pkg/evo/topology"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/colab"
	"github.com/NullPunktsystems/Gongjang-core/pkg/compute"
	"math"
	"math/rand"
	"os/exec"
	"strings"
	"time"
)

// FBWAutoTuneResult holds the latest AI/analytic MIL-STD-1797 Level-1 FBW tuning result.
type FBWAutoTuneResult struct {
	Output     neural.FBWAutotunerOutput
	Source     string
	Summary    string
	TunedAtRev model.RevisionID
}

// EvoBehaviorAxisOption describes one selectable 2D MAP-Elites behavior space pairing.
type EvoBehaviorAxisOption struct {
	Label string
	Axes  [2]string
}

// EvoBehaviorAxisOptions enumerates the selectable MAP-Elites behavior descriptor pairs.
var EvoBehaviorAxisOptions = [3]EvoBehaviorAxisOption{
	{Label: "L/D vs Stealth RCS", Axes: [2]string{"L_D", "neg_rcs"}},
	{Label: "Range vs Turn Rate", Axes: [2]string{"L_D", "stealth_agility"}},
	{Label: "Mass vs Static Margin", Axes: [2]string{"wing_mass_kg", "static_margin_pct"}},
}

// LiveEvoState manages Mode 8 GPU/Colab Part Evolution & SIMP Topology Studio state.
type LiveEvoState struct {
	Part            evo.PartKind
	Objective       evo.ObjectivePreset
	Backend         evo.ComputeBackendKind
	ColabGPU        evo.ColabGPU
	UseSurrogate    bool
	GPUProbe        compute.GPUProbe
	ColabAvail      bool
	ColabStatus     string
	PretrainedBadge string
	Result          *evo.EvolutionResult
	LastError       string
	StatusNote      string
	AppliedNote     string
	ExportNote      string

	// User-configurable evolution hyperparameters (zero hardcoded loop counts)
	Generations        int
	PopSize            int
	UseMAPElites       bool
	MutationSigma      float64
	GradientSteps      int
	ArchiveBins        int
	Seed               int64
	TargetMach         float64
	MinStaticMarginPct float64
	MaxRCSdBsm         float64
	BehaviorAxesIdx    int
	ConfigInitialized  bool

	// Live non-blocking background execution state (guarded by Controller.mu)
	Running         bool
	CancelRequested bool
	CurrentGen      int
	TotalGens       int
	ProgressFrac    float64
	ElapsedMS       int64
	StartedAt       time.Time
	LiveBestLabel   string
	LiveHistory     []evo.GenerationEvent

	// Active-learning telemetry & AI suite status
	TotalEvals     int
	SurrogateEvals int
	ExactEvals     int
	SurrogateR2    float64
	EpistemicSigma float64
	SuiteStatus    []neural.ModelStatus

	// Mission-to-Airframe Inverse Designer state
	InverseInput  neural.InverseDesignerInput
	InverseMinTW  float64
	InverseOutput *neural.InverseDesignerOutput
	InverseSource string
	InverseNote   string

	// Latest 1-click AI Auto-FBW Tune result
	LastFBWTune *FBWAutoTuneResult

	runSeq   uint64
	cancelFn context.CancelFunc
}

// LiveEvoSnapshot is an immutable value copy of LiveEvoState safe for lock-free UI rendering.
type LiveEvoSnapshot struct {
	Part            evo.PartKind
	Objective       evo.ObjectivePreset
	Backend         evo.ComputeBackendKind
	ColabGPU        evo.ColabGPU
	UseSurrogate    bool
	GPUProbe        compute.GPUProbe
	ColabAvail      bool
	ColabStatus     string
	PretrainedBadge string
	Result          *evo.EvolutionResult
	LastError       string
	StatusNote      string
	AppliedNote     string
	ExportNote      string

	Generations        int
	PopSize            int
	UseMAPElites       bool
	MutationSigma      float64
	GradientSteps      int
	ArchiveBins        int
	Seed               int64
	TargetMach         float64
	MinStaticMarginPct float64
	MaxRCSdBsm         float64
	BehaviorAxesIdx    int

	Running         bool
	CancelRequested bool
	CurrentGen      int
	TotalGens       int
	ProgressFrac    float64
	ElapsedMS       int64
	StartedAt       time.Time
	LiveBestLabel   string
	LiveHistory     []evo.GenerationEvent

	TotalEvals     int
	SurrogateEvals int
	ExactEvals     int
	SurrogateR2    float64
	EpistemicSigma float64
	SuiteStatus    []neural.ModelStatus

	InverseInput  neural.InverseDesignerInput
	InverseMinTW  float64
	InverseOutput *neural.InverseDesignerOutput
	InverseSource string
	InverseNote   string

	LastFBWTune *FBWAutoTuneResult

	BaselineLD     float64
	BaselineMassKg float64
}

// LiveCompeteState caches lazy-computed competitor-parity results (Airfoil Lab, FSI, Thermal, Sizing, ISAR).
type LiveCompeteState struct {
	AirfoilLab  *airfoillab.ComparisonResult
	AirfoilMach float64
	AirfoilRe   float64

	FSI         *fsi.Result
	ThermalZone []*thermal.ZoneResult
	ThermalMat  []thermal.MaterialAssessment
	ThermalRev  model.RevisionID

	Sizing     *sizing.Diagram
	SizingEval *sizing.Evaluation
	SizingRev  model.RevisionID

	ISAR    *isar.Image
	ISARRev model.RevisionID
}

// InitEvoDefaults initializes Mode 8 defaults and probes local GPU & colab-cli non-blockingly.
// If already initialized, preserves the active part selection and evolution results across edits.
func (c *Controller) InitEvoDefaults() {
	c.mu.RLock()
	alreadyInit := c.LiveEvo.Part != "" && c.LiveEvo.PretrainedBadge != ""
	c.mu.RUnlock()
	if alreadyInit {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	probe := compute.ProbeLocalGPU(ctx)
	colabAvail := false
	colabStatus := "colab-cli: not in PATH"
	if p, err := exec.LookPath("colab"); err == nil && p != "" {
		colabAvail = true
		colabStatus = "colab-cli: ready (" + p + ")"
	}
	pretrainedBadge := "Pretrained L4 ResNet-MLP: unavailable"
	afEns, afErr := neural.LoadPretrainedAirfoil()
	fwEns, fwErr := neural.LoadPretrainedFighterWing()
	if afErr == nil && fwErr == nil && afEns != nil && fwEns != nil {
		pretrainedBadge = fmt.Sprintf("Pretrained L4 ResNet-MLP: READY (Airfoil R2=%.3f | FighterWing R2=%.3f)",
			afEns.Checkpoint.ValR2, fwEns.Checkpoint.ValR2)
	} else if afErr == nil && afEns != nil {
		pretrainedBadge = fmt.Sprintf("Pretrained L4 ResNet-MLP: READY (Airfoil R2=%.3f)", afEns.Checkpoint.ValR2)
	} else if fwErr == nil && fwEns != nil {
		pretrainedBadge = fmt.Sprintf("Pretrained L4 ResNet-MLP: READY (FighterWing R2=%.3f)", fwEns.Checkpoint.ValR2)
	}
	suiteStatus := neural.DefaultSuite().LoadedSuiteStatus()
	c.mu.Lock()
	c.ensureEvoDefaultsLocked()
	if strings.TrimSpace(c.CustomGPUName) != "" {
		probe.Available = true
		probe.DeviceName = strings.TrimSpace(c.CustomGPUName)
		if c.CustomGPUVRAMGB > 0 {
			probe.VRAMBytes = uint64(c.CustomGPUVRAMGB) << 30
		}
	}
	c.LiveEvo.GPUProbe = probe
	c.LiveEvo.ColabAvail = colabAvail
	c.LiveEvo.ColabStatus = colabStatus
	c.LiveEvo.PretrainedBadge = pretrainedBadge
	c.LiveEvo.SuiteStatus = suiteStatus
	c.mu.Unlock()
}

func (c *Controller) ensureEvoDefaultsLocked() {
	if c.LiveEvo.Part == "" {
		c.LiveEvo.Part = evo.PartWingPlanform
	}
	if c.LiveEvo.Objective == "" {
		c.LiveEvo.Objective = evo.ObjectiveBalanced
	}
	if c.LiveEvo.Backend == "" {
		c.LiveEvo.Backend = evo.BackendAuto
	}
	if c.LiveEvo.ColabGPU == "" {
		c.LiveEvo.ColabGPU = colab.GPUT4
	}
	if !c.LiveEvo.ConfigInitialized {
		c.LiveEvo.UseSurrogate = true
		c.LiveEvo.UseMAPElites = true
		c.LiveEvo.Generations = 25
		c.LiveEvo.PopSize = 20
		c.LiveEvo.MutationSigma = 0.15
		c.LiveEvo.GradientSteps = 4
		c.LiveEvo.ArchiveBins = 6
		c.LiveEvo.Seed = 42
		mach := c.AeroMach
		if mach < 0.25 || mach > 2.50 {
			mach = 0.85
		}
		c.LiveEvo.TargetMach = mach
		c.LiveEvo.MinStaticMarginPct = 3.0
		c.LiveEvo.MaxRCSdBsm = 0.0
		c.LiveEvo.BehaviorAxesIdx = 0
		c.LiveEvo.InverseInput = neural.InverseDesignerInput{
			CruiseMach:           1.20,
			RangeKm:              2400.0,
			TargetFrontalRCSDBSM: -20.0,
			MaxG:                 9.0,
			PayloadKg:            2500.0,
			RunwayM:              1200.0,
			ConfigTypeID:         1, // stealth_vtail
			ServiceCeilingKm:     16.0,
		}
		c.LiveEvo.InverseMinTW = 0.95
		c.LiveEvo.ConfigInitialized = true
	}
}

// EvoSnapshot returns a concurrency-safe copy of LiveEvoState for UI rendering.
func (c *Controller) EvoSnapshot() LiveEvoSnapshot {
	c.mu.Lock()
	c.ensureEvoDefaultsLocked()
	if len(c.LiveEvo.SuiteStatus) == 0 {
		c.LiveEvo.SuiteStatus = neural.DefaultSuite().LoadedSuiteStatus()
	}
	st := c.LiveEvo
	ldMax := c.LiveAero.LDMax
	massKg := c.LiveMass.MassKg
	var histCopy []evo.GenerationEvent
	if len(st.LiveHistory) > 0 {
		histCopy = make([]evo.GenerationEvent, len(st.LiveHistory))
		copy(histCopy, st.LiveHistory)
	}
	var suiteCopy []neural.ModelStatus
	if len(st.SuiteStatus) > 0 {
		suiteCopy = make([]neural.ModelStatus, len(st.SuiteStatus))
		copy(suiteCopy, st.SuiteStatus)
	}
	var invOutCopy *neural.InverseDesignerOutput
	if st.InverseOutput != nil {
		cp := *st.InverseOutput
		invOutCopy = &cp
	}
	var fbwCopy *FBWAutoTuneResult
	if st.LastFBWTune != nil {
		cp := *st.LastFBWTune
		fbwCopy = &cp
	}
	c.mu.Unlock()

	elapsed := st.ElapsedMS
	if st.Running && !st.StartedAt.IsZero() {
		elapsed = time.Since(st.StartedAt).Milliseconds()
	}
	obj := st.Objective
	if obj == "" {
		obj = evo.ObjectiveBalanced
	}
	return LiveEvoSnapshot{
		Part:               st.Part,
		Objective:          obj,
		Backend:            st.Backend,
		ColabGPU:           st.ColabGPU,
		UseSurrogate:       st.UseSurrogate,
		GPUProbe:           st.GPUProbe,
		ColabAvail:         st.ColabAvail,
		ColabStatus:        st.ColabStatus,
		PretrainedBadge:    st.PretrainedBadge,
		Result:             st.Result,
		LastError:          st.LastError,
		StatusNote:         st.StatusNote,
		AppliedNote:        st.AppliedNote,
		ExportNote:         st.ExportNote,
		Generations:        st.Generations,
		PopSize:            st.PopSize,
		UseMAPElites:       st.UseMAPElites,
		MutationSigma:      st.MutationSigma,
		GradientSteps:      st.GradientSteps,
		ArchiveBins:        st.ArchiveBins,
		Seed:               st.Seed,
		TargetMach:         st.TargetMach,
		MinStaticMarginPct: st.MinStaticMarginPct,
		MaxRCSdBsm:         st.MaxRCSdBsm,
		BehaviorAxesIdx:    st.BehaviorAxesIdx,
		Running:            st.Running,
		CancelRequested:    st.CancelRequested,
		CurrentGen:         st.CurrentGen,
		TotalGens:          st.TotalGens,
		ProgressFrac:       st.ProgressFrac,
		ElapsedMS:          elapsed,
		StartedAt:          st.StartedAt,
		LiveBestLabel:      st.LiveBestLabel,
		LiveHistory:        histCopy,
		TotalEvals:         st.TotalEvals,
		SurrogateEvals:     st.SurrogateEvals,
		ExactEvals:         st.ExactEvals,
		SurrogateR2:        st.SurrogateR2,
		EpistemicSigma:     st.EpistemicSigma,
		SuiteStatus:        suiteCopy,
		InverseInput:       st.InverseInput,
		InverseMinTW:       st.InverseMinTW,
		InverseOutput:      invOutCopy,
		InverseSource:      st.InverseSource,
		InverseNote:        st.InverseNote,
		LastFBWTune:        fbwCopy,
		BaselineLD:         ldMax,
		BaselineMassKg:     massKg,
	}
}

// SetEvoPart selects the target part kind for Mode 8 evolution in a concurrency-safe manner.
func (c *Controller) SetEvoPart(part evo.PartKind) {
	c.mu.Lock()
	c.LiveEvo.Part = part
	c.LiveEvo.StatusNote = ""
	c.LiveEvo.LastError = ""
	c.mu.Unlock()
	c.MarkDirty(DirtyLayout)
}

// SetEvoObjective selects the optimization goal preset in a concurrency-safe manner.
func (c *Controller) SetEvoObjective(obj evo.ObjectivePreset) {
	c.mu.Lock()
	c.LiveEvo.Objective = obj
	c.mu.Unlock()
	c.MarkDirty(DirtyLayout)
}

// SetEvoBackend selects Local (BackendAuto) vs Google Colab GPU (BackendColabGPU).
func (c *Controller) SetEvoBackend(backend evo.ComputeBackendKind) {
	c.mu.Lock()
	c.LiveEvo.Backend = backend
	c.mu.Unlock()
	c.MarkDirty(DirtyLayout)
}

// SetEvoColabGPU selects the target Google Colab GPU accelerator tier.
func (c *Controller) SetEvoColabGPU(gpu evo.ColabGPU) {
	c.mu.Lock()
	c.LiveEvo.ColabGPU = gpu
	c.mu.Unlock()
	c.MarkDirty(DirtyLayout)
}

// SetEvoUseSurrogate toggles AI neural surrogate screening in a concurrency-safe manner.
func (c *Controller) SetEvoUseSurrogate(use bool) {
	c.mu.Lock()
	c.ensureEvoDefaultsLocked()
	c.LiveEvo.UseSurrogate = use
	c.mu.Unlock()
	c.MarkDirty(DirtyLayout)
}

// SetEvoGenerations sets the number of evolution loops/generations in [5..500].
func (c *Controller) SetEvoGenerations(n int) {
	if n < 5 {
		n = 5
	} else if n > 500 {
		n = 500
	}
	c.mu.Lock()
	c.ensureEvoDefaultsLocked()
	c.LiveEvo.Generations = n
	c.mu.Unlock()
	c.MarkDirty(DirtyLayout)
}

// SetEvoPopSize sets the population / initial sample size in [8..128].
func (c *Controller) SetEvoPopSize(n int) {
	if n < 8 {
		n = 8
	} else if n > 128 {
		n = 128
	}
	c.mu.Lock()
	c.ensureEvoDefaultsLocked()
	c.LiveEvo.PopSize = n
	c.mu.Unlock()
	c.MarkDirty(DirtyLayout)
}

// SetEvoUseMAPElites toggles between MAP-Elites (QD) and NSGA-II / ES.
func (c *Controller) SetEvoUseMAPElites(use bool) {
	c.mu.Lock()
	c.ensureEvoDefaultsLocked()
	c.LiveEvo.UseMAPElites = use
	c.mu.Unlock()
	c.MarkDirty(DirtyLayout)
}

// SetEvoMutationSigma sets the mutation perturbation sigma in [0.03..0.50].
func (c *Controller) SetEvoMutationSigma(sigma float64) {
	if math.IsNaN(sigma) || sigma < 0.03 {
		sigma = 0.03
	} else if sigma > 0.50 {
		sigma = 0.50
	}
	c.mu.Lock()
	c.ensureEvoDefaultsLocked()
	c.LiveEvo.MutationSigma = sigma
	c.mu.Unlock()
	c.MarkDirty(DirtyLayout)
}

// SetEvoGradientSteps sets the differentiable surrogate local ascent steps in [0..16].
func (c *Controller) SetEvoGradientSteps(steps int) {
	if steps < 0 {
		steps = 0
	} else if steps > 16 {
		steps = 16
	}
	c.mu.Lock()
	c.ensureEvoDefaultsLocked()
	c.LiveEvo.GradientSteps = steps
	c.mu.Unlock()
	c.MarkDirty(DirtyLayout)
}

// SetEvoArchiveBins sets the MAP-Elites 2D archive grid resolution (4, 6, 8, or 10).
func (c *Controller) SetEvoArchiveBins(bins int) {
	if bins < 4 {
		bins = 4
	} else if bins > 10 {
		bins = 10
	}
	c.mu.Lock()
	c.ensureEvoDefaultsLocked()
	c.LiveEvo.ArchiveBins = bins
	c.mu.Unlock()
	c.MarkDirty(DirtyLayout)
}

// SetEvoSeed sets the deterministic RNG seed for reproducible runs.
func (c *Controller) SetEvoSeed(seed int64) {
	if seed == 0 {
		seed = 1
	}
	c.mu.Lock()
	c.ensureEvoDefaultsLocked()
	c.LiveEvo.Seed = seed
	c.mu.Unlock()
	c.MarkDirty(DirtyLayout)
}

// RandomizeEvoSeed picks a new pseudo-random seed and returns it.
func (c *Controller) RandomizeEvoSeed() int64 {
	seed := int64(rand.New(rand.NewSource(time.Now().UnixNano())).Intn(99999) + 1)
	c.SetEvoSeed(seed)
	return seed
}

// SetEvoTargetMach sets the optimization design Mach in [0.25..2.50].
func (c *Controller) SetEvoTargetMach(mach float64) {
	if math.IsNaN(mach) || mach < 0.25 {
		mach = 0.25
	} else if mach > 2.50 {
		mach = 2.50
	}
	c.mu.Lock()
	c.ensureEvoDefaultsLocked()
	c.LiveEvo.TargetMach = mach
	c.mu.Unlock()
	c.MarkDirty(DirtyLayout)
}

// SetEvoMinStaticMarginPct sets the static margin floor in [-5..25] % MAC.
func (c *Controller) SetEvoMinStaticMarginPct(pct float64) {
	if math.IsNaN(pct) || pct < -5.0 {
		pct = -5.0
	} else if pct > 25.0 {
		pct = 25.0
	}
	c.mu.Lock()
	c.ensureEvoDefaultsLocked()
	c.LiveEvo.MinStaticMarginPct = pct
	c.mu.Unlock()
	c.MarkDirty(DirtyLayout)
}

// SetEvoMaxRCSdBsm sets the frontal RCS ceiling in [-40..+20] dBsm.
func (c *Controller) SetEvoMaxRCSdBsm(dbsm float64) {
	if math.IsNaN(dbsm) || dbsm < -40.0 {
		dbsm = -40.0
	} else if dbsm > 20.0 {
		dbsm = 20.0
	}
	c.mu.Lock()
	c.ensureEvoDefaultsLocked()
	c.LiveEvo.MaxRCSdBsm = dbsm
	c.mu.Unlock()
	c.MarkDirty(DirtyLayout)
}

// SetEvoBehaviorAxes selects the MAP-Elites 2D behavior descriptor pair index (0..2).
func (c *Controller) SetEvoBehaviorAxes(idx int) {
	if idx < 0 {
		idx = 0
	} else if idx >= len(EvoBehaviorAxisOptions) {
		idx = len(EvoBehaviorAxisOptions) - 1
	}
	c.mu.Lock()
	c.ensureEvoDefaultsLocked()
	c.LiveEvo.BehaviorAxesIdx = idx
	c.mu.Unlock()
	c.MarkDirty(DirtyLayout)
}

// SetInverseDesignerInput updates the Mission-to-Airframe Inverse Designer inputs.
func (c *Controller) SetInverseDesignerInput(in neural.InverseDesignerInput, minTW float64) {
	c.mu.Lock()
	c.ensureEvoDefaultsLocked()
	c.LiveEvo.InverseInput = in
	if minTW >= 0.25 && minTW <= 1.80 {
		c.LiveEvo.InverseMinTW = minTW
	}
	c.mu.Unlock()
	c.MarkDirty(DirtyLayout)
}

func buildEvoConfig(st LiveEvoState, mach float64) evo.EvolutionConfig {
	gens := st.Generations
	if gens <= 0 {
		gens = 25
	}
	if gens < 5 {
		gens = 5
	} else if gens > 500 {
		gens = 500
	}
	pop := st.PopSize
	if pop <= 0 {
		pop = 20
	}
	if pop < 8 {
		pop = 8
	} else if pop > 128 {
		pop = 128
	}
	sigma := st.MutationSigma
	if sigma <= 0 {
		sigma = 0.15
	}
	if sigma < 0.03 {
		sigma = 0.03
	} else if sigma > 0.50 {
		sigma = 0.50
	}
	gradSteps := st.GradientSteps
	if gradSteps < 0 {
		gradSteps = 0
	} else if gradSteps > 16 {
		gradSteps = 16
	}
	bins := st.ArchiveBins
	if bins <= 0 {
		bins = 6
	}
	if bins < 4 {
		bins = 4
	} else if bins > 10 {
		bins = 10
	}
	seed := st.Seed
	if seed == 0 {
		seed = 42
	}
	designMach := st.TargetMach
	if designMach <= 0 {
		designMach = mach
	}
	if designMach <= 0 {
		designMach = 0.85
	}
	obj := st.Objective
	if obj == "" {
		obj = evo.ObjectiveBalanced
	}
	policy := evo.DefaultAutoOffloadPolicy()
	// Keep Local (Fast) strictly local unless the user explicitly picks Google Colab GPU.
	if st.Backend != evo.BackendColabGPU {
		policy.ColabEscalationThreshold = 1_000_000
	}
	useMAP := st.UseMAPElites && st.Part != evo.PartWingboxRibTopology
	axIdx := st.BehaviorAxesIdx
	if axIdx < 0 || axIdx >= len(EvoBehaviorAxisOptions) {
		axIdx = 0
	}
	var meCfg *evo.MAPElitesConfig
	if useMAP {
		initSamples := pop
		if initSamples < 10 {
			initSamples = 10
		} else if initSamples > 32 {
			initSamples = 32
		}
		meCfg = &evo.MAPElitesConfig{
			GridRows:           bins,
			GridCols:           bins,
			ArchiveBinsX:       bins,
			ArchiveBinsY:       bins,
			InitialSamples:     initSamples,
			Iterations:         gens,
			SurrogateBatchSize: max(64, pop*8),
			GradSteps:          gradSteps,
			GradientSteps:      gradSteps,
			MutationSigma:      sigma,
			ExactVerifyPerIter: max(4, min(10, pop/3)),
			BehaviorAxes:       EvoBehaviorAxisOptions[axIdx].Axes,
		}
	}
	cfg := evo.EvolutionConfig{
		Part:               st.Part,
		Objective:          obj,
		Backend:            st.Backend,
		ColabGPU:           st.ColabGPU,
		AutoPolicy:         policy,
		PopSize:            pop,
		Generations:        gens,
		Seed:               seed,
		MutationSigma:      sigma,
		FlightMach:         designMach,
		TargetMach:         designMach,
		AltitudeM:          6000.0,
		AlphaDeg:           4.0,
		MinStaticMarginPct: st.MinStaticMarginPct,
		MaxRCSdBsm:         st.MaxRCSdBsm,
		UseNeuralSurrogate: st.UseSurrogate,
		UseMAPElites:       useMAP,
		MAPElitesConfig:    meCfg,
	}
	if st.Part == evo.PartWingboxRibTopology {
		volFrac := 0.45
		if obj == evo.ObjectiveLightWeight {
			volFrac = 0.35
		}
		cfg.SIMPConfig = &topology.SIMPConfig{
			Nx:         36,
			Ny:         14,
			WidthM:     1.2,
			HeightM:    0.36,
			VolumeFrac: volFrac,
			Penal:      3.0,
			RMin:       1.5,
			MaxIter:    max(15, min(120, gens)),
			ConvTol:    0.01,
		}
	}
	return cfg
}

func formatLiveBestMetric(part evo.PartKind, ev evo.GenerationEvent) string {
	switch part {
	case evo.PartFullAircraft, evo.PartWingPlanform:
		if ld, ok := ev.BestMetrics["L_D"]; ok {
			if rcsVal, ok2 := ev.BestMetrics["frontal_rcs_dbsm"]; ok2 {
				return fmt.Sprintf("Best L/D %.1f · RCS %.1f dBsm", ld, rcsVal)
			}
			return fmt.Sprintf("Best L/D %.1f", ld)
		}
	case evo.PartAirfoilCST:
		if ld, ok := ev.BestMetrics["L_D"]; ok {
			return fmt.Sprintf("Best L/D %.1f", ld)
		}
	case evo.PartWingboxRibTopology:
		if red, ok := ev.BestMetrics["mass_reduction_pct"]; ok {
			return fmt.Sprintf("Mass -%.0f%%", red)
		}
	case evo.PartStealthChineTail:
		if rcsVal, ok := ev.BestMetrics["frontal_rcs_dbsm"]; ok {
			return fmt.Sprintf("Frontal RCS %.1f dBsm", rcsVal)
		}
	case evo.PartSDuctNozzle:
		if eta, ok := ev.BestMetrics["pressure_recovery"]; ok {
			return fmt.Sprintf("Recovery %.1f%%", eta*100.0)
		}
	}
	return fmt.Sprintf("Best score %.1f", ev.BestScore)
}
