package neural

import (
	"fmt"
	"math"
	"sync"
	"time"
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

type copilotSpec struct {
	id       CopilotModelID
	filename string
	inDim    int
	outDim   int
}

var canonicalCopilotSpecs = []copilotSpec{
	{id: CopilotBugDoctor, filename: "airframe_bug_doctor_v1.json.gz", inDim: 12, outDim: 8},
	{id: CopilotStabilityAdvisor, filename: "stability_trim_advisor_v1.json.gz", inDim: 10, outDim: 5},
	{id: CopilotStealthAdvisor, filename: "stealth_rcs_advisor_v1.json.gz", inDim: 10, outDim: 5},
	{id: CopilotFlutterOracle, filename: "structural_flutter_oracle_v1.json.gz", inDim: 10, outDim: 3},
	{id: CopilotBayCritic, filename: "bay_packaging_critic_v1.json.gz", inDim: 10, outDim: 4},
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
	LatencyMicros       float64              `json:"latency_micros"`
}

// CopilotFleet manages Aperture's 5 Always-On Airframe Neural Copilots.
type CopilotFleet struct {
	mu     sync.RWMutex
	models map[CopilotModelID]*ResNetEnsemble
	slots  map[CopilotModelID]*lazyModelSlot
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
	slots := make(map[CopilotModelID]*lazyModelSlot, len(canonicalCopilotSpecs))
	for _, sp := range canonicalCopilotSpecs {
		slots[sp.id] = &lazyModelSlot{filename: sp.filename}
	}
	return &CopilotFleet{
		models: make(map[CopilotModelID]*ResNetEnsemble, len(canonicalCopilotSpecs)),
		slots:  slots,
	}
}

// Register installs or replaces a trained ResNetEnsemble for a copilot model ID.
func (f *CopilotFleet) Register(id CopilotModelID, ens *ResNetEnsemble) error {
	if ens == nil {
		return fmt.Errorf("neural: cannot register nil copilot ensemble for %q", id)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.models == nil {
		f.models = make(map[CopilotModelID]*ResNetEnsemble, len(canonicalCopilotSpecs))
	}
	f.models[id] = ens
	return nil
}

// Model returns the loaded ResNetEnsemble for id or ErrNotTrained if absent.
func (f *CopilotFleet) Model(id CopilotModelID) (*ResNetEnsemble, error) {
	f.mu.RLock()
	ens, ok := f.models[id]
	slot := f.slots[id]
	f.mu.RUnlock()
	if ok && ens != nil {
		return ens, nil
	}
	if slot == nil {
		return nil, fmt.Errorf("%w: %s", ErrNotTrained, id)
	}
	loaded, err := slot.load()
	if err != nil || loaded == nil {
		return nil, fmt.Errorf("%w: %s", ErrNotTrained, id)
	}
	return loaded, nil
}

// Warm loads all 5 embedded copilot checkpoints concurrently.
func (f *CopilotFleet) Warm() {
	var wg sync.WaitGroup
	for _, sp := range canonicalCopilotSpecs {
		f.mu.RLock()
		_, overridden := f.models[sp.id]
		slot := f.slots[sp.id]
		f.mu.RUnlock()
		if overridden || slot == nil {
			continue
		}
		wg.Add(1)
		go func(ls *lazyModelSlot) {
			defer wg.Done()
			_, _ = ls.load()
		}(slot)
	}
	wg.Wait()
}

// Status returns load state and validation metrics for all 5 copilot models.
func (f *CopilotFleet) Status() []ModelStatus {
	f.Warm()
	f.mu.RLock()
	defer f.mu.RUnlock()

	out := make([]ModelStatus, 0, len(canonicalCopilotSpecs))
	for _, sp := range canonicalCopilotSpecs {
		st := ModelStatus{
			ID:        ModelID(sp.id),
			Filename:  sp.filename,
			InputDim:  sp.inDim,
			OutputDim: sp.outDim,
		}
		ens := f.models[sp.id]
		if ens == nil {
			if slot := f.slots[sp.id]; slot != nil {
				ens = slot.ens
			}
		}
		if ens != nil {
			ck := &ens.Checkpoint
			st.Loaded = true
			st.Name = ck.Name
			st.Version = ck.Version
			st.TrainedOnGPU = ck.TrainedOnGPU
			st.NumSamples = ck.NumSamples
			st.ValR2 = ck.ValR2
			st.ValMAE = ck.ValMAE
			st.Coverage95 = ck.Coverage95
			st.InputDim = len(ck.InputNames)
			st.OutputDim = len(ck.OutputNames)
		}
		out = append(out, st)
	}
	return out
}

// EvaluateAirframeCopilot runs all 5 Always-On Airframe Neural Copilots using
// DefaultCopilotFleet() in <250 us CPU when checkpoints are embedded (gracefully
// falling back to deterministic physics estimates for any unloaded checkpoint).
func EvaluateAirframeCopilot(in AirframeCopilotInput) AirframeCopilotReport {
	return DefaultCopilotFleet().Evaluate(in)
}

// Evaluate runs all 5 Always-On Airframe Neural Copilots on this CopilotFleet.
func (f *CopilotFleet) Evaluate(in AirframeCopilotInput) AirframeCopilotReport {
	start := time.Now()
	rep := AirframeCopilotReport{
		TotalModels: len(canonicalCopilotSpecs),
	}

	if ens, err := f.Model(CopilotBugDoctor); err == nil {
		p := ens.Predict(in.BugDoctor.Vector())
		rep.BugDoctor = decodeBugDoctor(p)
		rep.TrainedModelsLoaded++
	} else {
		rep.BugDoctor = fallbackBugDoctor(in.BugDoctor)
		rep.UsingFallback = true
	}

	if ens, err := f.Model(CopilotStabilityAdvisor); err == nil {
		p := ens.Predict(in.StabilityTrim.Vector())
		rep.StabilityTrim = decodeStabilityTrim(p)
		rep.TrainedModelsLoaded++
	} else {
		rep.StabilityTrim = fallbackStabilityTrim(in.StabilityTrim)
		rep.UsingFallback = true
	}

	if ens, err := f.Model(CopilotStealthAdvisor); err == nil {
		p := ens.Predict(in.StealthAdvisor.Vector())
		rep.StealthAdvisor = decodeStealthAdvisor(p)
		rep.TrainedModelsLoaded++
	} else {
		rep.StealthAdvisor = fallbackStealthAdvisor(in.StealthAdvisor)
		rep.UsingFallback = true
	}

	if ens, err := f.Model(CopilotFlutterOracle); err == nil {
		p := ens.Predict(in.FlutterOracle.Vector())
		rep.FlutterOracle = decodeFlutterOracle(p)
		rep.TrainedModelsLoaded++
	} else {
		rep.FlutterOracle = fallbackFlutterOracle(in.FlutterOracle)
		rep.UsingFallback = true
	}

	if ens, err := f.Model(CopilotBayCritic); err == nil {
		p := ens.Predict(in.BayCritic.Vector())
		rep.BayCritic = decodeBayCritic(p)
		rep.TrainedModelsLoaded++
	} else {
		rep.BayCritic = fallbackBayCritic(in.BayCritic)
		rep.UsingFallback = true
	}

	rep.LatencyMicros = float64(time.Since(start).Nanoseconds()) / 1000.0
	return rep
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
		out.StaticMarginPct = pred.Mean[0]
		out.TrimAoADeg = pred.Mean[1]
		out.LongitudinalDampingRatio = pred.Mean[2]
		out.RecCGShiftM = pred.Mean[3]
		out.RecTailVolumeDelta = pred.Mean[4]
	}
	return out
}

func decodeStealthAdvisor(pred ResNetPrediction) StealthAdvisorOutput {
	var out StealthAdvisorOutput
	if len(pred.Mean) >= 5 {
		out.FrontalXBandRCSDBSM = pred.Mean[0]
		out.BroadsideXBandRCSDBSM = pred.Mean[1]
		out.DorsalXBandRCSDBSM = pred.Mean[2]
		out.OptEdgeSweepDeltaDeg = pred.Mean[3]
		out.OptChineAngleDeltaDeg = pred.Mean[4]
	}
	return out
}

func decodeFlutterOracle(pred ResNetPrediction) FlutterOracleOutput {
	var out FlutterOracleOutput
	if len(pred.Mean) >= 3 {
		out.FlutterSpeedMargin = pred.Mean[0]
		out.WingRootVonMisesRatio = pred.Mean[1]
		out.OptSparCapDeltaMM = pred.Mean[2]
	}
	return out
}

func decodeBayCritic(pred ResNetPrediction) BayCriticOutput {
	var out BayCriticOutput
	if len(pred.Mean) >= 4 {
		out.PackingEfficiencyScore = clampVal(pred.Mean[0], 0, 100)
		out.ThermalCGBalanceScore = clampVal(pred.Mean[1], 0, 100)
		out.OptBayNudgeXM = pred.Mean[2]
		out.OptBayNudgeZM = pred.Mean[3]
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
	blk := math.Min(1.0, in.OpenBlockerCount/3.0)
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
	sm := (effNP - in.CGXMACFrac) * 100.0
	return StabilityTrimOutput{
		StaticMarginPct:          sm,
		TrimAoADeg:               clampVal(in.CLCruise*11.5, -4, 22),
		LongitudinalDampingRatio: clampVal(0.25+0.45*in.TailVolumeVh, 0.05, 1.6),
		RecCGShiftM:              clampVal(((effNP-0.10)-in.CGXMACFrac)*in.MACM, -1.5, 1.5),
		RecTailVolumeDelta:       clampVal(0.55-in.TailVolumeVh, -0.5, 0.6),
	}
}

func fallbackStealthAdvisor(in StealthAdvisorInput) StealthAdvisorOutput {
	frontal := clampVal(-6.0-0.22*(in.LESweepDeg-30.0)-14.0*in.SDuctOffsetRatio-0.85*in.RAMAttenuationDB+4.2*math.Log1p(in.ExternalStoreCount), -48, 22)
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
	fl := clampVal(1.6*(in.MaterialModulusGPa/110.0)*(in.TCRoot/0.08)/(0.6+0.4*in.MaxMach), 0.45, 3.0)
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
