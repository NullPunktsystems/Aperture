package neural

import (
	"math"
	"sync"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Gongjang-core/pkg/license"
	corefleet "github.com/NullPunktsystems/Gongjang-core/pkg/neural/fleet"
)

// CopilotModelID identifies one of Aperture's 5 Always-On Airframe Neural Copilots.
type CopilotModelID string

const (
	CopilotBugDoctor        CopilotModelID = "airframe_bug_doctor_v1"
	CopilotStabilityAdvisor CopilotModelID = "stability_trim_advisor_v1"
	CopilotStealthAdvisor   CopilotModelID = "stealth_rcs_advisor_v1"
	CopilotFlutterOracle    CopilotModelID = "structural_flutter_oracle_v1"
	CopilotBayCritic        CopilotModelID = "bay_packaging_critic_v1"
)

var canonicalCopilotSpecs = []corefleet.ModelSpec{
	{ID: corefleet.ModelID(CopilotBugDoctor), Domain: "bug_doctor", Filename: "airframe_bug_doctor_v1.json.gz", InputDim: 12, OutputDim: 8},
	{ID: corefleet.ModelID(CopilotStabilityAdvisor), Domain: "stability_trim", Filename: "stability_trim_advisor_v1.json.gz", InputDim: 10, OutputDim: 5},
	{ID: corefleet.ModelID(CopilotStealthAdvisor), Domain: "stealth_rcs", Filename: "stealth_rcs_advisor_v1.json.gz", InputDim: 10, OutputDim: 5},
	{ID: corefleet.ModelID(CopilotFlutterOracle), Domain: "structural_flutter", Filename: "structural_flutter_oracle_v1.json.gz", InputDim: 10, OutputDim: 3},
	{ID: corefleet.ModelID(CopilotBayCritic), Domain: "bay_packaging", Filename: "bay_packaging_critic_v1.json.gz", InputDim: 10, OutputDim: 4},
}

// BugDoctorInput holds the 12 features for airframe_bug_doctor_v1.
type BugDoctorInput struct {
	StaticMarginPct      float64 `json:"static_margin_pct"`
	IntakeWingClearanceM float64 `json:"intake_wing_clearance_m"`
	CGEnvelopeErrPct     float64 `json:"cg_envelope_err_pct"`
	WingRootLoadFactor   float64 `json:"wing_root_load_factor"`
	RCSFrontalDBSM       float64 `json:"rcs_frontal_dbsm"`
	BayThermalMarginKW   float64 `json:"bay_thermal_margin_kw"`
	BayClashCount        float64 `json:"bay_clash_count"`
	FuelFraction         float64 `json:"fuel_fraction"`
	ThrustToWeight       float64 `json:"thrust_to_weight"`
	WingLoadingKgM2      float64 `json:"wing_loading_kg_m2"`
	AspectRatio          float64 `json:"aspect_ratio"`
	OpenBlockerCount     float64 `json:"open_blocker_count"`
}

func (in BugDoctorInput) Vector() []float64 {
	return []float64{
		in.StaticMarginPct, in.IntakeWingClearanceM, in.CGEnvelopeErrPct,
		in.WingRootLoadFactor, in.RCSFrontalDBSM, in.BayThermalMarginKW,
		in.BayClashCount, in.FuelFraction, in.ThrustToWeight,
		in.WingLoadingKgM2, in.AspectRatio, in.OpenBlockerCount,
	}
}

// BugDoctorOutput holds predicted airframe design risk and defect probabilities.
type BugDoctorOutput struct {
	DesignRiskScore            float64 `json:"design_risk_score"`
	ProbStaticMarginInstab     float64 `json:"prob_static_margin_instability"`
	ProbWingIntakeInterference float64 `json:"prob_wing_intake_interference"`
	ProbCGTrimOutOfEnvelope    float64 `json:"prob_cg_trim_out_of_envelope"`
	ProbSparOverstress         float64 `json:"prob_spar_overstress"`
	ProbRCSHotspot             float64 `json:"prob_rcs_hotspot"`
	ProbThermalBayOverheat     float64 `json:"prob_thermal_bay_overheat"`
	FixPriorityScore           float64 `json:"fix_priority_score"`
}

// StabilityTrimInput holds the 10 features for stability_trim_advisor_v1.
type StabilityTrimInput struct {
	CGXMACFrac   float64 `json:"cg_x_mac_frac"`
	NPXMACFrac   float64 `json:"np_x_mac_frac"`
	TailVolumeVh float64 `json:"tail_volume_vh"`
	WingAR       float64 `json:"wing_ar"`
	LESweepDeg   float64 `json:"le_sweep_deg"`
	Mach         float64 `json:"mach"`
	CLCruise     float64 `json:"cl_cruise"`
	Cm0          float64 `json:"cm0"`
	MassKg       float64 `json:"mass_kg"`
	MACM         float64 `json:"mac_m"`
}

func (in StabilityTrimInput) Vector() []float64 {
	return []float64{
		in.CGXMACFrac, in.NPXMACFrac, in.TailVolumeVh, in.WingAR,
		in.LESweepDeg, in.Mach, in.CLCruise, in.Cm0, in.MassKg, in.MACM,
	}
}

// StabilityTrimOutput holds longitudinal stability and trim advisor predictions.
type StabilityTrimOutput struct {
	StaticMarginPct          float64 `json:"static_margin_pct"`
	TrimAoADeg               float64 `json:"trim_aoa_deg"`
	LongitudinalDampingRatio float64 `json:"longitudinal_damping_ratio"`
	RecCGShiftM              float64 `json:"rec_cg_shift_m"`
	RecTailVolumeDelta       float64 `json:"rec_tail_volume_delta"`
}

// StealthAdvisorInput holds the 10 features for stealth_rcs_advisor_v1.
type StealthAdvisorInput struct {
	LESweepDeg         float64 `json:"le_sweep_deg"`
	TESweepDeg         float64 `json:"te_sweep_deg"`
	ChineAngleDeg      float64 `json:"chine_angle_deg"`
	VTailCantDeg       float64 `json:"vtail_cant_deg"`
	SDuctOffsetRatio   float64 `json:"sduct_offset_ratio"`
	RAMAttenuationDB   float64 `json:"ram_attenuation_db"`
	WingAreaM2         float64 `json:"wing_area_m2"`
	FinenessRatio      float64 `json:"fineness_ratio"`
	BayDoorSerration   float64 `json:"bay_door_serration"`
	ExternalStoreCount float64 `json:"external_store_count"`
}

func (in StealthAdvisorInput) Vector() []float64 {
	return []float64{
		in.LESweepDeg, in.TESweepDeg, in.ChineAngleDeg, in.VTailCantDeg,
		in.SDuctOffsetRatio, in.RAMAttenuationDB, in.WingAreaM2,
		in.FinenessRatio, in.BayDoorSerration, in.ExternalStoreCount,
	}
}

// StealthAdvisorOutput holds X-band RCS sector predictions and stealth shaping advice.
type StealthAdvisorOutput struct {
	FrontalXBandRCSDBSM   float64 `json:"frontal_xband_rcs_dbsm"`
	BroadsideXBandRCSDBSM float64 `json:"broadside_xband_rcs_dbsm"`
	DorsalXBandRCSDBSM    float64 `json:"dorsal_xband_rcs_dbsm"`
	OptEdgeSweepDeltaDeg  float64 `json:"opt_edge_sweep_delta_deg"`
	OptChineAngleDeltaDeg float64 `json:"opt_chine_angle_delta_deg"`
}

// FlutterOracleInput holds the 10 features for structural_flutter_oracle_v1.
type FlutterOracleInput struct {
	SpanM              float64 `json:"span_m"`
	RootChordM         float64 `json:"root_chord_m"`
	TaperRatio         float64 `json:"taper_ratio"`
	LESweepDeg         float64 `json:"le_sweep_deg"`
	TCRoot             float64 `json:"tc_root"`
	SparCapThickMM     float64 `json:"spar_cap_thick_mm"`
	NLimitG            float64 `json:"n_limit_g"`
	MTOWKg             float64 `json:"mtow_kg"`
	MaxMach            float64 `json:"max_mach"`
	MaterialModulusGPa float64 `json:"material_modulus_gpa"`
}

func (in FlutterOracleInput) Vector() []float64 {
	return []float64{
		in.SpanM, in.RootChordM, in.TaperRatio, in.LESweepDeg, in.TCRoot,
		in.SparCapThickMM, in.NLimitG, in.MTOWKg, in.MaxMach, in.MaterialModulusGPa,
	}
}

// FlutterOracleOutput holds aeroelastic flutter margin, root stress, and spar cap advice.
type FlutterOracleOutput struct {
	FlutterSpeedMargin    float64 `json:"flutter_speed_margin"`
	WingRootVonMisesRatio float64 `json:"wing_root_von_mises_factor"`
	OptSparCapDeltaMM     float64 `json:"opt_spar_cap_delta_mm"`
}

// BayCriticInput holds the 10 features for bay_packaging_critic_v1.
type BayCriticInput struct {
	UsedBayVolumeFrac float64 `json:"used_bay_volume_frac"`
	OverlapVolumeFrac float64 `json:"overlap_volume_frac"`
	ProtrusionCount   float64 `json:"protrusion_count"`
	HeatRejectKW      float64 `json:"heat_reject_kw"`
	CoolingCapKW      float64 `json:"cooling_cap_kw"`
	PowerDrawKW       float64 `json:"power_draw_kw"`
	PowerGenKW        float64 `json:"power_gen_kw"`
	BayCGXErrM        float64 `json:"bay_cg_x_err_m"`
	BayCGZErrM        float64 `json:"bay_cg_z_err_m"`
	InternalItemCount float64 `json:"internal_item_count"`
}

func (in BayCriticInput) Vector() []float64 {
	return []float64{
		in.UsedBayVolumeFrac, in.OverlapVolumeFrac, in.ProtrusionCount,
		in.HeatRejectKW, in.CoolingCapKW, in.PowerDrawKW, in.PowerGenKW,
		in.BayCGXErrM, in.BayCGZErrM, in.InternalItemCount,
	}
}

// BayCriticOutput holds bay packing efficiency, thermal/CG balance, and nudge vector.
type BayCriticOutput struct {
	PackingEfficiencyScore float64 `json:"packing_efficiency_score"`
	ThermalCGBalanceScore  float64 `json:"thermal_cg_balance_score"`
	OptBayNudgeXM          float64 `json:"opt_bay_nudge_x_m"`
	OptBayNudgeZM          float64 `json:"opt_bay_nudge_z_m"`
}

// AirframeCopilotInput aggregates the inputs for all 5 always-on copilot models.
type AirframeCopilotInput struct {
	BugDoctor      BugDoctorInput      `json:"bug_doctor"`
	StabilityTrim  StabilityTrimInput  `json:"stability_trim"`
	StealthAdvisor StealthAdvisorInput `json:"stealth_advisor"`
	FlutterOracle  FlutterOracleInput  `json:"flutter_oracle"`
	BayCritic      BayCriticInput      `json:"bay_critic"`
}

// AirframeCopilotReport combines all 5 always-on neural copilot predictions and timing.
type AirframeCopilotReport struct {
	BugDoctor           BugDoctorOutput      `json:"bug_doctor"`
	StabilityTrim       StabilityTrimOutput  `json:"stability_trim"`
	StealthAdvisor      StealthAdvisorOutput `json:"stealth_advisor"`
	FlutterOracle       FlutterOracleOutput  `json:"flutter_oracle"`
	BayCritic           BayCriticOutput      `json:"bay_critic"`
	TrainedModelsLoaded int                  `json:"trained_models_loaded"`
	TotalModels         int                  `json:"total_models"`
	UsingFallback       bool                 `json:"using_fallback"`
	LicenseLocked       bool                 `json:"license_locked,omitempty"`
	LatencyMicros       float64              `json:"latency_micros"`
}

// CopilotFleet manages Aperture's 5 Always-On Airframe Neural Copilots,
// backed by Gongjang-core/pkg/neural/fleet.
type CopilotFleet struct {
	mu    sync.RWMutex
	fleet *corefleet.Fleet
}

func (f *CopilotFleet) getFleet() *corefleet.Fleet {
	if f == nil {
		return nil
	}
	f.mu.RLock()
	fl := f.fleet
	f.mu.RUnlock()
	return fl
}

func (f *CopilotFleet) ensureFleet() *corefleet.Fleet {
	if f == nil {
		return nil
	}
	f.mu.Lock()
	if f.fleet == nil {
		f.fleet = corefleet.New(nil, canonicalCopilotSpecs...)
	}
	fl := f.fleet
	f.mu.Unlock()
	return fl
}

var (
	defaultCopilotOnce sync.Once
	defaultCopilotInst *CopilotFleet
)

// DefaultCopilotFleet returns the lazily initialized global 5-model CopilotFleet.
func DefaultCopilotFleet() *CopilotFleet {
	defaultCopilotOnce.Do(func() {
		defaultCopilotInst = NewCopilotFleet()
	})
	return defaultCopilotInst
}

// NewCopilotFleet creates a new CopilotFleet wired to embedded weights/*.json.gz.
func NewCopilotFleet() *CopilotFleet {
	return &CopilotFleet{
		fleet: corefleet.New(nil, canonicalCopilotSpecs...),
	}
}

func copilotSpecFilename(id CopilotModelID) string {
	mid := corefleet.ModelID(id)
	for _, sp := range canonicalCopilotSpecs {
		if sp.ID == mid {
			return sp.Filename
		}
	}
	return ""
}

// Register installs or replaces a trained ResNetEnsemble for a copilot model ID.
func (f *CopilotFleet) Register(id CopilotModelID, ens *ResNetEnsemble) error {
	fl := f.ensureFleet()
	if fl == nil {
		return ErrNotTrained
	}
	return fl.Register(corefleet.ModelID(id), ens)
}

func (f *CopilotFleet) modelUnchecked(id CopilotModelID) (*ResNetEnsemble, error) {
	fl := f.getFleet()
	if fl == nil {
		return nil, ErrNotTrained
	}
	mid := corefleet.ModelID(id)
	if ens, err := fl.Model(mid); err == nil {
		return ens, nil
	}
	fname := copilotSpecFilename(id)
	if fname == "" {
		return nil, ErrNotTrained
	}
	ens, err := loadEmbeddedResNetGZ(fname)
	if err != nil {
		return nil, err
	}
	_ = fl.Register(mid, ens)
	return ens, nil
}

// Model returns the loaded ResNetEnsemble for id or ErrNotTrained if absent.
// Returns evalgate.ErrLicenseRequired when FeatureNeural is locked.
func (f *CopilotFleet) Model(id CopilotModelID) (*ResNetEnsemble, error) {
	if err := evalgate.CheckFeature(license.FeatureNeural); err != nil {
		return nil, err
	}
	return f.modelUnchecked(id)
}

// Warm loads all 5 embedded copilot checkpoints concurrently.
func (f *CopilotFleet) Warm() {
	fl := f.getFleet()
	if fl == nil {
		return
	}
	var wg sync.WaitGroup
	for _, sp := range canonicalCopilotSpecs {
		if _, err := fl.Model(sp.ID); err == nil {
			continue
		}
		wg.Add(1)
		go func(spec corefleet.ModelSpec) {
			defer wg.Done()
			if ens, err := loadEmbeddedResNetGZ(spec.Filename); err == nil {
				_ = fl.Register(spec.ID, ens)
			}
		}(sp)
	}
	wg.Wait()
}

// Status returns load state and validation metrics for all 5 copilot models.
func (f *CopilotFleet) Status() []ModelStatus {
	f.Warm()
	fl := f.getFleet()
	if fl == nil {
		return nil
	}
	return fl.Status()
}

// EvaluateAirframeCopilot runs all 5 Always-On Airframe Neural Copilots using
// DefaultCopilotFleet() in <250 us CPU when checkpoints are embedded (gracefully
// falling back to deterministic physics estimates for any unloaded checkpoint).
func EvaluateAirframeCopilot(in AirframeCopilotInput) AirframeCopilotReport {
	return DefaultCopilotFleet().Evaluate(in)
}

var copilotPredPool = sync.Pool{
	New: func() any {
		return &ResNetPrediction{}
	},
}

// Evaluate runs all 5 Always-On Airframe Neural Copilots on this CopilotFleet.
func (f *CopilotFleet) Evaluate(in AirframeCopilotInput) AirframeCopilotReport {
	start := time.Now()
	in = sanitizeCopilotInput(in)
	rep := AirframeCopilotReport{
		TotalModels:   len(canonicalCopilotSpecs),
		LicenseLocked: !evalgate.Allows(license.FeatureNeural),
	}

	// License gate is checked once above; if locked, fall back cleanly for all 5 copilots.
	if rep.LicenseLocked {
		rep.BugDoctor = fallbackBugDoctor(in.BugDoctor)
		rep.StabilityTrim = fallbackStabilityTrim(in.StabilityTrim)
		rep.StealthAdvisor = fallbackStealthAdvisor(in.StealthAdvisor)
		rep.FlutterOracle = fallbackFlutterOracle(in.FlutterOracle)
		rep.BayCritic = fallbackBayCritic(in.BayCritic)
		rep.UsingFallback = true
		rep.LatencyMicros = float64(time.Since(start).Nanoseconds()) / 1000.0
		return rep
	}

	pred := copilotPredPool.Get().(*ResNetPrediction)
	defer copilotPredPool.Put(pred)
	var vecBuf [12]float64

	if ens, err := f.modelUnchecked(CopilotBugDoctor); err == nil {
		b := in.BugDoctor
		vecBuf = [12]float64{
			b.StaticMarginPct, b.IntakeWingClearanceM, b.CGEnvelopeErrPct,
			b.WingRootLoadFactor, b.RCSFrontalDBSM, b.BayThermalMarginKW,
			b.BayClashCount, b.FuelFraction, b.ThrustToWeight,
			b.WingLoadingKgM2, b.AspectRatio, b.OpenBlockerCount,
		}
		ens.PredictInto(vecBuf[:12], pred)
		rep.BugDoctor = decodeBugDoctor(*pred)
		rep.TrainedModelsLoaded++
	} else {
		rep.BugDoctor = fallbackBugDoctor(in.BugDoctor)
		rep.UsingFallback = true
	}

	if ens, err := f.modelUnchecked(CopilotStabilityAdvisor); err == nil {
		s := in.StabilityTrim
		vecBuf[0], vecBuf[1], vecBuf[2], vecBuf[3], vecBuf[4] = s.CGXMACFrac, s.NPXMACFrac, s.TailVolumeVh, s.WingAR, s.LESweepDeg
		vecBuf[5], vecBuf[6], vecBuf[7], vecBuf[8], vecBuf[9] = s.Mach, s.CLCruise, s.Cm0, s.MassKg, s.MACM
		ens.PredictInto(vecBuf[:10], pred)
		rep.StabilityTrim = decodeStabilityTrim(*pred)
		rep.TrainedModelsLoaded++
	} else {
		rep.StabilityTrim = fallbackStabilityTrim(in.StabilityTrim)
		rep.UsingFallback = true
	}

	if ens, err := f.modelUnchecked(CopilotStealthAdvisor); err == nil {
		s := in.StealthAdvisor
		vecBuf[0], vecBuf[1], vecBuf[2], vecBuf[3], vecBuf[4] = s.LESweepDeg, s.TESweepDeg, s.ChineAngleDeg, s.VTailCantDeg, s.SDuctOffsetRatio
		vecBuf[5], vecBuf[6], vecBuf[7], vecBuf[8], vecBuf[9] = s.RAMAttenuationDB, s.WingAreaM2, s.FinenessRatio, s.BayDoorSerration, s.ExternalStoreCount
		ens.PredictInto(vecBuf[:10], pred)
		rep.StealthAdvisor = decodeStealthAdvisor(*pred)
		rep.TrainedModelsLoaded++
	} else {
		rep.StealthAdvisor = fallbackStealthAdvisor(in.StealthAdvisor)
		rep.UsingFallback = true
	}

	if ens, err := f.modelUnchecked(CopilotFlutterOracle); err == nil {
		fl := in.FlutterOracle
		vecBuf[0], vecBuf[1], vecBuf[2], vecBuf[3], vecBuf[4] = fl.SpanM, fl.RootChordM, fl.TaperRatio, fl.LESweepDeg, fl.TCRoot
		vecBuf[5], vecBuf[6], vecBuf[7], vecBuf[8], vecBuf[9] = fl.SparCapThickMM, fl.NLimitG, fl.MTOWKg, fl.MaxMach, fl.MaterialModulusGPa
		ens.PredictInto(vecBuf[:10], pred)
		rep.FlutterOracle = decodeFlutterOracle(*pred)
		rep.TrainedModelsLoaded++
	} else {
		rep.FlutterOracle = fallbackFlutterOracle(in.FlutterOracle)
		rep.UsingFallback = true
	}

	if ens, err := f.modelUnchecked(CopilotBayCritic); err == nil {
		bc := in.BayCritic
		vecBuf[0], vecBuf[1], vecBuf[2], vecBuf[3], vecBuf[4] = bc.UsedBayVolumeFrac, bc.OverlapVolumeFrac, bc.ProtrusionCount, bc.HeatRejectKW, bc.CoolingCapKW
		vecBuf[5], vecBuf[6], vecBuf[7], vecBuf[8], vecBuf[9] = bc.PowerDrawKW, bc.PowerGenKW, bc.BayCGXErrM, bc.BayCGZErrM, bc.InternalItemCount
		ens.PredictInto(vecBuf[:10], pred)
		rep.BayCritic = decodeBayCritic(*pred)
		rep.TrainedModelsLoaded++
	} else {
		rep.BayCritic = fallbackBayCritic(in.BayCritic)
		rep.UsingFallback = true
	}

	rep.LatencyMicros = float64(time.Since(start).Nanoseconds()) / 1000.0
	return rep
}

func sanitizeCopilotInput(in AirframeCopilotInput) AirframeCopilotInput {
	in.BugDoctor = BugDoctorInput{
		StaticMarginPct:      sanitizeFloat(in.BugDoctor.StaticMarginPct),
		IntakeWingClearanceM: sanitizeFloat(in.BugDoctor.IntakeWingClearanceM),
		CGEnvelopeErrPct:     sanitizeFloat(in.BugDoctor.CGEnvelopeErrPct),
		WingRootLoadFactor:   sanitizeFloat(in.BugDoctor.WingRootLoadFactor),
		RCSFrontalDBSM:       sanitizeFloat(in.BugDoctor.RCSFrontalDBSM),
		BayThermalMarginKW:   sanitizeFloat(in.BugDoctor.BayThermalMarginKW),
		BayClashCount:        sanitizeFloat(in.BugDoctor.BayClashCount),
		FuelFraction:         sanitizeFloat(in.BugDoctor.FuelFraction),
		ThrustToWeight:       sanitizeFloat(in.BugDoctor.ThrustToWeight),
		WingLoadingKgM2:      sanitizeFloat(in.BugDoctor.WingLoadingKgM2),
		AspectRatio:          sanitizeFloat(in.BugDoctor.AspectRatio),
		OpenBlockerCount:     sanitizeFloat(in.BugDoctor.OpenBlockerCount),
	}
	in.StabilityTrim = StabilityTrimInput{
		CGXMACFrac:   sanitizeFloat(in.StabilityTrim.CGXMACFrac),
		NPXMACFrac:   sanitizeFloat(in.StabilityTrim.NPXMACFrac),
		TailVolumeVh: sanitizeFloat(in.StabilityTrim.TailVolumeVh),
		WingAR:       sanitizeFloat(in.StabilityTrim.WingAR),
		LESweepDeg:   sanitizeFloat(in.StabilityTrim.LESweepDeg),
		Mach:         sanitizeFloat(in.StabilityTrim.Mach),
		CLCruise:     sanitizeFloat(in.StabilityTrim.CLCruise),
		Cm0:          sanitizeFloat(in.StabilityTrim.Cm0),
		MassKg:       sanitizeFloat(in.StabilityTrim.MassKg),
		MACM:         sanitizeFloat(in.StabilityTrim.MACM),
	}
	in.StealthAdvisor = StealthAdvisorInput{
		LESweepDeg:         sanitizeFloat(in.StealthAdvisor.LESweepDeg),
		TESweepDeg:         sanitizeFloat(in.StealthAdvisor.TESweepDeg),
		ChineAngleDeg:      sanitizeFloat(in.StealthAdvisor.ChineAngleDeg),
		VTailCantDeg:       sanitizeFloat(in.StealthAdvisor.VTailCantDeg),
		SDuctOffsetRatio:   sanitizeFloat(in.StealthAdvisor.SDuctOffsetRatio),
		RAMAttenuationDB:   sanitizeFloat(in.StealthAdvisor.RAMAttenuationDB),
		WingAreaM2:         sanitizeFloat(in.StealthAdvisor.WingAreaM2),
		FinenessRatio:      sanitizeFloat(in.StealthAdvisor.FinenessRatio),
		BayDoorSerration:   sanitizeFloat(in.StealthAdvisor.BayDoorSerration),
		ExternalStoreCount: sanitizeFloat(in.StealthAdvisor.ExternalStoreCount),
	}
	in.FlutterOracle = FlutterOracleInput{
		SpanM:              sanitizeFloat(in.FlutterOracle.SpanM),
		RootChordM:         sanitizeFloat(in.FlutterOracle.RootChordM),
		TaperRatio:         sanitizeFloat(in.FlutterOracle.TaperRatio),
		LESweepDeg:         sanitizeFloat(in.FlutterOracle.LESweepDeg),
		TCRoot:             sanitizeFloat(in.FlutterOracle.TCRoot),
		SparCapThickMM:     sanitizeFloat(in.FlutterOracle.SparCapThickMM),
		NLimitG:            sanitizeFloat(in.FlutterOracle.NLimitG),
		MTOWKg:             sanitizeFloat(in.FlutterOracle.MTOWKg),
		MaxMach:            sanitizeFloat(in.FlutterOracle.MaxMach),
		MaterialModulusGPa: sanitizeFloat(in.FlutterOracle.MaterialModulusGPa),
	}
	in.BayCritic = BayCriticInput{
		UsedBayVolumeFrac: sanitizeFloat(in.BayCritic.UsedBayVolumeFrac),
		OverlapVolumeFrac: sanitizeFloat(in.BayCritic.OverlapVolumeFrac),
		ProtrusionCount:   sanitizeFloat(in.BayCritic.ProtrusionCount),
		HeatRejectKW:      sanitizeFloat(in.BayCritic.HeatRejectKW),
		CoolingCapKW:      sanitizeFloat(in.BayCritic.CoolingCapKW),
		PowerDrawKW:       sanitizeFloat(in.BayCritic.PowerDrawKW),
		PowerGenKW:        sanitizeFloat(in.BayCritic.PowerGenKW),
		BayCGXErrM:        sanitizeFloat(in.BayCritic.BayCGXErrM),
		BayCGZErrM:        sanitizeFloat(in.BayCritic.BayCGZErrM),
		InternalItemCount: sanitizeFloat(in.BayCritic.InternalItemCount),
	}
	return in
}

func decodeBugDoctor(pred ResNetPrediction) BugDoctorOutput {
	var out BugDoctorOutput
	if len(pred.Mean) >= 8 {
		out.DesignRiskScore = clampVal(pred.Mean[0], 0, 100)
		out.ProbStaticMarginInstab = clampVal(pred.Mean[1], 0, 1)
		out.ProbWingIntakeInterference = clampVal(pred.Mean[2], 0, 1)
		out.ProbCGTrimOutOfEnvelope = clampVal(pred.Mean[3], 0, 1)
		out.ProbSparOverstress = clampVal(pred.Mean[4], 0, 1)
		out.ProbRCSHotspot = clampVal(pred.Mean[5], 0, 1)
		out.ProbThermalBayOverheat = clampVal(pred.Mean[6], 0, 1)
		out.FixPriorityScore = clampVal(pred.Mean[7], 0, 100)
	}
	return out
}

func decodeStabilityTrim(pred ResNetPrediction) StabilityTrimOutput {
	var out StabilityTrimOutput
	if len(pred.Mean) >= 5 {
		out.StaticMarginPct = sanitizeFloat(pred.Mean[0])
		out.TrimAoADeg = sanitizeFloat(pred.Mean[1])
		out.LongitudinalDampingRatio = sanitizeFloat(pred.Mean[2])
		out.RecCGShiftM = sanitizeFloat(pred.Mean[3])
		out.RecTailVolumeDelta = sanitizeFloat(pred.Mean[4])
	}
	return out
}

func decodeStealthAdvisor(pred ResNetPrediction) StealthAdvisorOutput {
	var out StealthAdvisorOutput
	if len(pred.Mean) >= 5 {
		out.FrontalXBandRCSDBSM = sanitizeFloat(pred.Mean[0])
		out.BroadsideXBandRCSDBSM = sanitizeFloat(pred.Mean[1])
		out.DorsalXBandRCSDBSM = sanitizeFloat(pred.Mean[2])
		out.OptEdgeSweepDeltaDeg = sanitizeFloat(pred.Mean[3])
		out.OptChineAngleDeltaDeg = sanitizeFloat(pred.Mean[4])
	}
	return out
}

func decodeFlutterOracle(pred ResNetPrediction) FlutterOracleOutput {
	var out FlutterOracleOutput
	if len(pred.Mean) >= 3 {
		out.FlutterSpeedMargin = sanitizeFloat(pred.Mean[0])
		out.WingRootVonMisesRatio = sanitizeFloat(pred.Mean[1])
		out.OptSparCapDeltaMM = sanitizeFloat(pred.Mean[2])
	}
	return out
}

func decodeBayCritic(pred ResNetPrediction) BayCriticOutput {
	var out BayCriticOutput
	if len(pred.Mean) >= 4 {
		out.PackingEfficiencyScore = clampVal(pred.Mean[0], 0, 100)
		out.ThermalCGBalanceScore = clampVal(pred.Mean[1], 0, 100)
		out.OptBayNudgeXM = sanitizeFloat(pred.Mean[2])
		out.OptBayNudgeZM = sanitizeFloat(pred.Mean[3])
	}
	return out
}

func sigmoidVal(x float64) float64 {
	return 1.0 / (1.0 + math.Exp(-clampVal(x, -30, 30)))
}

func clampVal(v, lo, hi float64) float64 {
	if math.IsNaN(v) {
		return lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func fallbackBugDoctor(in BugDoctorInput) BugDoctorOutput {
	pSM := clampVal(sigmoidVal((2.5-in.StaticMarginPct)*0.9)+0.85*sigmoidVal((in.StaticMarginPct-25.0)*0.6), 0, 1)
	pIn := sigmoidVal((0.18 - in.IntakeWingClearanceM) * 10.0)
	pCG := sigmoidVal((in.CGEnvelopeErrPct - 7.5) * 0.55)
	pSp := sigmoidVal((in.WingRootLoadFactor - 0.95) * 8.0)
	pRCS := sigmoidVal((in.RCSFrontalDBSM + 15.0) * 0.22)
	pTh := sigmoidVal((-in.BayThermalMarginKW+2.0)*0.45 + 0.35*in.BayClashCount)
	blk := clampVal(in.OpenBlockerCount/3.0, 0, 1)
	risk := clampVal(22*pSM+15*pIn+15*pCG+20*pSp+10*pRCS+14*pTh+16*blk, 0, 100)
	maxP := math.Max(math.Max(pSM, pIn), math.Max(math.Max(pCG, pSp), math.Max(pRCS, pTh)))
	return BugDoctorOutput{
		DesignRiskScore:            risk,
		ProbStaticMarginInstab:     pSM,
		ProbWingIntakeInterference: pIn,
		ProbCGTrimOutOfEnvelope:    pCG,
		ProbSparOverstress:         pSp,
		ProbRCSHotspot:             pRCS,
		ProbThermalBayOverheat:     pTh,
		FixPriorityScore:           clampVal(0.55*risk+35*maxP+10*blk, 0, 100),
	}
}

func fallbackStabilityTrim(in StabilityTrimInput) StabilityTrimOutput {
	effNP := in.NPXMACFrac + 0.16*sigmoidVal((in.Mach-0.98)*10.0) + 0.045*(in.TailVolumeVh-0.55)
	sm := clampVal((effNP-in.CGXMACFrac)*100.0, -200, 200)
	return StabilityTrimOutput{
		StaticMarginPct:          sm,
		TrimAoADeg:               clampVal(in.CLCruise*11.5, -4, 22),
		LongitudinalDampingRatio: clampVal(0.25+0.45*in.TailVolumeVh, 0.05, 1.6),
		RecCGShiftM:              clampVal(((effNP-0.10)-in.CGXMACFrac)*in.MACM, -1.5, 1.5),
		RecTailVolumeDelta:       clampVal(0.55-in.TailVolumeVh, -0.5, 0.6),
	}
}

func fallbackStealthAdvisor(in StealthAdvisorInput) StealthAdvisorOutput {
	stores := math.Max(0, in.ExternalStoreCount)
	frontal := clampVal(-6.0-0.22*(in.LESweepDeg-30.0)-14.0*in.SDuctOffsetRatio-0.85*in.RAMAttenuationDB+4.2*math.Log1p(stores), -48, 22)
	return StealthAdvisorOutput{
		FrontalXBandRCSDBSM:   frontal,
		BroadsideXBandRCSDBSM: clampVal(frontal+12.5-0.16*in.VTailCantDeg, -35, 28),
		DorsalXBandRCSDBSM:    clampVal(frontal+15.0, -32, 30),
		OptEdgeSweepDeltaDeg:  clampVal(42.0-in.LESweepDeg, -20, 20),
		OptChineAngleDeltaDeg: clampVal(32.0-in.ChineAngleDeg, -25, 25),
	}
}

func fallbackFlutterOracle(in FlutterOracleInput) FlutterOracleOutput {
	vm := clampVal((in.MTOWKg*in.NLimitG)/(math.Max(1.0, in.RootChordM*in.SparCapThickMM)*9500.0), 0.15, 2.5)
	machDenom := math.Max(0.1, 0.6+0.4*math.Max(0, in.MaxMach))
	fl := clampVal(1.6*(in.MaterialModulusGPa/110.0)*(in.TCRoot/0.08)/machDenom, 0.45, 3.0)
	return FlutterOracleOutput{
		FlutterSpeedMargin:    fl,
		WingRootVonMisesRatio: vm,
		OptSparCapDeltaMM:     clampVal((vm/0.85-1.0)*in.SparCapThickMM, -10, 14),
	}
}

func fallbackBayCritic(in BayCriticInput) BayCriticOutput {
	pack := clampVal(90.0-120.0*in.OverlapVolumeFrac-11.0*in.ProtrusionCount, 0, 100)
	bal := clampVal(50.0+25.0*clampVal(in.CoolingCapKW/math.Max(1, in.HeatRejectKW)-0.6, 0, 1)+25.0*math.Exp(-(in.BayCGXErrM*in.BayCGXErrM)), 0, 100)
	return BayCriticOutput{
		PackingEfficiencyScore: pack,
		ThermalCGBalanceScore:  bal,
		OptBayNudgeXM:          clampVal(-0.75*in.BayCGXErrM, -1, 1),
		OptBayNudgeZM:          clampVal(-0.75*in.BayCGZErrM, -0.35, 0.35),
	}
}
