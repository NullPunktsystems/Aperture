package neural

import (
	"fmt"
	"sync"
)

// ModelID identifies a domain model in Aperture's embedded multi-physics AI suite.
type ModelID string

const (
	ModelAirfoil           ModelID = "airfoil"
	ModelFighterWing       ModelID = "fighter_wing"
	ModelStealthRCS        ModelID = "stealth_rcs"
	ModelPropulsionCycle   ModelID = "propulsion_cycle"
	ModelFBWAutotuner      ModelID = "fbw_autotuner"
	ModelStructuresFlutter ModelID = "structures_flutter"
	ModelInverseDesigner   ModelID = "inverse_designer"
)

type suiteModelSpec struct {
	id       ModelID
	filename string
	inDim    int
	outDim   int
}

var canonicalSuiteSpecs = []suiteModelSpec{
	{id: ModelAirfoil, filename: "airfoil_surrogate_v1.json.gz", inDim: 12, outDim: 6},
	{id: ModelFighterWing, filename: "fighter_wing_surrogate_v1.json.gz", inDim: 10, outDim: 7},
	{id: ModelStealthRCS, filename: "stealth_rcs_v1.json.gz", inDim: 12, outDim: 5},
	{id: ModelPropulsionCycle, filename: "propulsion_cycle_v1.json.gz", inDim: 10, outDim: 6},
	{id: ModelFBWAutotuner, filename: "fbw_autotuner_v1.json.gz", inDim: 14, outDim: 10},
	{id: ModelStructuresFlutter, filename: "structures_flutter_v1.json.gz", inDim: 12, outDim: 5},
	{id: ModelInverseDesigner, filename: "inverse_designer_v1.json.gz", inDim: 8, outDim: 12},
}

// ModelStatus reports the load state and validation metrics of one AI suite model.
type ModelStatus struct {
	ID           ModelID `json:"id"`
	Filename     string  `json:"filename"`
	Loaded       bool    `json:"loaded"`
	Name         string  `json:"name,omitempty"`
	Version      string  `json:"version,omitempty"`
	TrainedOnGPU string  `json:"trained_on_gpu,omitempty"`
	NumSamples   int     `json:"num_samples,omitempty"`
	ValR2        float64 `json:"val_r2,omitempty"`
	ValMAE       float64 `json:"val_mae,omitempty"`
	Coverage95   float64 `json:"coverage_95,omitempty"`
	InputDim     int     `json:"input_dim"`
	OutputDim    int     `json:"output_dim"`
}

// StealthRCSInput holds the 12 geometric and electromagnetic features for StealthRCS-v1.
type StealthRCSInput struct {
	ChineAngleDeg float64 `json:"chine_angle_deg"`
	Fineness      float64 `json:"fineness"`
	LESweepDeg    float64 `json:"le_sweep_deg"`
	TESweepDeg    float64 `json:"te_sweep_deg"`
	VTailCantDeg  float64 `json:"vtail_cant_deg"`
	SDuctOffset   float64 `json:"sduct_offset"`
	WingAreaM2    float64 `json:"wing_area_m2"`
	SpanM         float64 `json:"span_m"`
	FreqBandIdx   float64 `json:"freq_band_idx"` // 0=VHF..5=X..7=Ka
	RAMClassIdx   float64 `json:"ram_class_idx"` // 0=PEC, 1=ferrite, 2=broadband, 3=advanced
	BayDoorState  float64 `json:"bay_door_state"` // 0=closed, 1=open
	AspectRatio   float64 `json:"aspect_ratio"`
}

// Vector returns the canonical 12D feature vector.
func (in StealthRCSInput) Vector() []float64 {
	return []float64{
		in.ChineAngleDeg, in.Fineness, in.LESweepDeg, in.TESweepDeg,
		in.VTailCantDeg, in.SDuctOffset, in.WingAreaM2, in.SpanM,
		in.FreqBandIdx, in.RAMClassIdx, in.BayDoorState, in.AspectRatio,
	}
}

// StealthRCSOutput holds predicted RCS sector budgets, planform alignment, and uncertainties.
type StealthRCSOutput struct {
	FrontalRCSDBSM float64    `json:"frontal_rcs_dbsm"`
	BeamRCSDBSM    float64    `json:"beam_rcs_dbsm"`
	RearRCSDBSM    float64    `json:"rear_rcs_dbsm"`
	PlanformScore  float64    `json:"planform_score"`
	Mean360DBSM    float64    `json:"mean_360_dbsm"`
	EpistemicStd   [5]float64 `json:"epistemic_std"`
	TotalStd       [5]float64 `json:"total_std"`
}

// PropulsionCycleInput holds the 10 Brayton cycle and flight features for PropulsionCycle-v1.
type PropulsionCycleInput struct {
	Mach       float64 `json:"mach"`
	AltKm      float64 `json:"alt_km"`
	OPR        float64 `json:"opr"`
	BPR        float64 `json:"bpr"`
	TITK       float64 `json:"tit_k"`
	ABFAR      float64 `json:"ab_far"`
	NozzleEff  float64 `json:"nozzle_eff"`
	IntakeRec  float64 `json:"intake_rec"`
	MassFlow   float64 `json:"mass_flow"`
	Throttle   float64 `json:"throttle"`
}

// Vector returns the canonical 10D feature vector.
func (in PropulsionCycleInput) Vector() []float64 {
	return []float64{
		in.Mach, in.AltKm, in.OPR, in.BPR, in.TITK,
		in.ABFAR, in.NozzleEff, in.IntakeRec, in.MassFlow, in.Throttle,
	}
}

// PropulsionCycleOutput holds predicted dry/AB thrust, TSFC, IR intensities, and uncertainties.
type PropulsionCycleOutput struct {
	DryThrustKN  float64    `json:"dry_thrust_kn"`
	ABThrustKN   float64    `json:"ab_thrust_kn"`
	TSFCDry      float64    `json:"tsfc_dry"`
	TSFCAB       float64    `json:"tsfc_ab"`
	MWIRWSr      float64    `json:"mwir_w_sr"`
	LWIRWSr      float64    `json:"lwir_w_sr"`
	EpistemicStd [6]float64 `json:"epistemic_std"`
	TotalStd     [6]float64 `json:"total_std"`
}

// FBWAutotunerInput holds the 14 flight-dynamics parameters for FBWAutotuner-v1.
type FBWAutotunerInput struct {
	MassKg      float64 `json:"mass_kg"`
	SpanM       float64 `json:"span_m"`
	MACM        float64 `json:"mac_m"`
	SRefM2      float64 `json:"sref_m2"`
	CGPctMAC    float64 `json:"cg_pct_mac"`
	LESweepDeg  float64 `json:"le_sweep_deg"`
	CLAlpha     float64 `json:"cl_alpha"`
	CmAlpha     float64 `json:"cm_alpha"`
	CnBeta      float64 `json:"cn_beta"`
	VTailArmM   float64 `json:"vtail_arm_m"`
	Ixx         float64 `json:"ixx"`
	Iyy         float64 `json:"iyy"`
	Izz         float64 `json:"izz"`
	Mach        float64 `json:"mach"`
}

// Vector returns the canonical 14D feature vector.
func (in FBWAutotunerInput) Vector() []float64 {
	return []float64{
		in.MassKg, in.SpanM, in.MACM, in.SRefM2, in.CGPctMAC,
		in.LESweepDeg, in.CLAlpha, in.CmAlpha, in.CnBeta, in.VTailArmM,
		in.Ixx, in.Iyy, in.Izz, in.Mach,
	}
}

// FBWAutotunerOutput holds predicted open-loop eigenmodes, synthesized Level-1 FBW gains, and uncertainties.
type FBWAutotunerOutput struct {
	SPZeta         float64     `json:"sp_zeta"`
	SPWn           float64     `json:"sp_wn"`
	DRZeta         float64     `json:"dr_zeta"`
	DRWn           float64     `json:"dr_wn"`
	PhugoidZeta    float64     `json:"phugoid_zeta"`
	OptKpPitch     float64     `json:"opt_kp_pitch"`
	OptKdPitch     float64     `json:"opt_kd_pitch"`
	OptYawDamperKr float64     `json:"opt_yaw_damper_kr"`
	OptRollKp      float64     `json:"opt_roll_kp"`
	OptAoALimitDeg float64     `json:"opt_aoa_limit_deg"`
	EpistemicStd   [10]float64 `json:"epistemic_std"`
	TotalStd       [10]float64 `json:"total_std"`
}

// StructuresFlutterInput holds the 12 structural and aeroelastic features for StructuresFlutter-v1.
type StructuresFlutterInput struct {
	SpanM       float64 `json:"span_m"`
	RootChordM  float64 `json:"root_chord_m"`
	TipChordM   float64 `json:"tip_chord_m"`
	LESweepDeg  float64 `json:"le_sweep_deg"` // [-40..+60] including forward-swept wings
	TCRoot      float64 `json:"tc_root"`
	TCTip       float64 `json:"tc_tip"`
	FrontSpar   float64 `json:"front_spar"`
	RearSpar    float64 `json:"rear_spar"`
	NLimitPos   float64 `json:"n_limit_pos"`
	MaterialIdx float64 `json:"material_idx"` // 0=Al2024, 1=Al7075, 2=Ti6Al4V, 3=CFRP
	MassKg      float64 `json:"mass_kg"`
	Mach        float64 `json:"mach"`
}

// Vector returns the canonical 12D feature vector.
func (in StructuresFlutterInput) Vector() []float64 {
	return []float64{
		in.SpanM, in.RootChordM, in.TipChordM, in.LESweepDeg,
		in.TCRoot, in.TCTip, in.FrontSpar, in.RearSpar,
		in.NLimitPos, in.MaterialIdx, in.MassKg, in.Mach,
	}
}

// StructuresFlutterOutput holds predicted wingbox mass, safety margin, deflection, flutter/divergence q, and uncertainties.
type StructuresFlutterOutput struct {
	WingboxMassKg  float64    `json:"wingbox_mass_kg"`
	RootMarginSF   float64    `json:"root_margin_sf"`
	TipDeflectionM float64    `json:"tip_deflection_m"`
	FlutterQKPa    float64    `json:"flutter_q_kpa"`
	DivergenceQKPa float64    `json:"divergence_q_kpa"`
	EpistemicStd   [5]float64 `json:"epistemic_std"`
	TotalStd       [5]float64 `json:"total_std"`
}

// InverseDesignerInput holds the 8 mission requirements for InverseDesigner-v1.
type InverseDesignerInput struct {
	CruiseMach             float64 `json:"cruise_mach"`
	RangeKm                float64 `json:"range_km"`
	TargetFrontalRCSDBSM   float64 `json:"target_frontal_rcs_dbsm"`
	MaxG                   float64 `json:"max_g"`
	PayloadKg              float64 `json:"payload_kg"`
	RunwayM                float64 `json:"runway_m"`
	ConfigTypeID           float64 `json:"config_type_id"` // 0=conventional, 1=stealth_vtail, 2=canard_delta, 3=forward_swept
	ServiceCeilingKm       float64 `json:"service_ceiling_km"`
}

// Vector returns the canonical 8D feature vector.
func (in InverseDesignerInput) Vector() []float64 {
	return []float64{
		in.CruiseMach, in.RangeKm, in.TargetFrontalRCSDBSM, in.MaxG,
		in.PayloadKg, in.RunwayM, in.ConfigTypeID, in.ServiceCeilingKm,
	}
}

// InverseDesignerOutput holds a synthesized 12D starting airframe genome and its epistemic uncertainties.
type InverseDesignerOutput struct {
	LengthM       float64     `json:"length_m"`
	SpanM         float64     `json:"span_m"`
	SRefM2        float64     `json:"sref_m2"`
	LESweepDeg    float64     `json:"le_sweep_deg"`
	Taper         float64     `json:"taper"`
	TCRoot        float64     `json:"tc_root"`
	VTailCantDeg  float64     `json:"vtail_cant_deg"`
	CanardFrac    float64     `json:"canard_frac"`
	Fineness      float64     `json:"fineness"`
	ThrustTotalKN float64     `json:"thrust_total_kn"`
	BPR           float64     `json:"bpr"`
	CGPctMAC      float64     `json:"cg_pct_mac"`
	EpistemicStd  [12]float64 `json:"epistemic_std"`
	TotalStd      [12]float64 `json:"total_std"`
}

type lazyModelSlot struct {
	filename string
	once     sync.Once
	ens      *ResNetEnsemble
	err      error
}

func (ls *lazyModelSlot) load() (*ResNetEnsemble, error) {
	ls.once.Do(func() {
		ls.ens, ls.err = loadPretrainedGZ(ls.filename)
	})
	return ls.ens, ls.err
}

// Suite manages Aperture's thread-safe embedded multi-physics ResNet-MLP neural AI registry.
type Suite struct {
	mu     sync.RWMutex
	models map[ModelID]*ResNetEnsemble
	slots  map[ModelID]*lazyModelSlot
}

var (
	defaultSuiteOnce sync.Once
	defaultSuiteInst *Suite
)

// DefaultSuite returns the lazily initialized global AI Suite backed by embedded weights/*.json.gz.
// Individual models load lazily on first access; WarmSuite and LoadedSuiteStatus load all 7 in parallel.
func DefaultSuite() *Suite {
	defaultSuiteOnce.Do(func() {
		defaultSuiteInst = newLazySuite()
	})
	return defaultSuiteInst
}

func newLazySuite() *Suite {
	slots := make(map[ModelID]*lazyModelSlot, len(canonicalSuiteSpecs))
	for _, spec := range canonicalSuiteSpecs {
		slots[spec.id] = &lazyModelSlot{filename: spec.filename}
	}
	return &Suite{
		models: make(map[ModelID]*ResNetEnsemble, len(canonicalSuiteSpecs)),
		slots:  slots,
	}
}

// NewSuite creates a new Suite and loads all checkpoints currently embedded in weights/*.json.gz in parallel.
func NewSuite() *Suite {
	s := newLazySuite()
	s.WarmSuite()
	return s
}

// WarmSuite concurrently loads all embedded canonical suite checkpoints that have not yet been loaded or overridden.
func (s *Suite) WarmSuite() {
	if len(s.slots) == 0 {
		return
	}
	var wg sync.WaitGroup
	for _, spec := range canonicalSuiteSpecs {
		s.mu.RLock()
		_, overridden := s.models[spec.id]
		slot := s.slots[spec.id]
		s.mu.RUnlock()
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

// Register installs or replaces a trained ResNetEnsemble for a given ModelID.
func (s *Suite) Register(id ModelID, ens *ResNetEnsemble) error {
	if ens == nil {
		return fmt.Errorf("neural: cannot register nil ensemble for %q", id)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.models == nil {
		s.models = make(map[ModelID]*ResNetEnsemble, len(canonicalSuiteSpecs))
	}
	s.models[id] = ens
	return nil
}

// Model returns the loaded ResNetEnsemble for id, lazily loading its embedded checkpoint if needed,
// or ErrNotTrained if not yet embedded/registered.
func (s *Suite) Model(id ModelID) (*ResNetEnsemble, error) {
	s.mu.RLock()
	ens, ok := s.models[id]
	slot := s.slots[id]
	s.mu.RUnlock()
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

// LoadedSuiteStatus returns metadata and validation scores for every model in the canonical suite.
// All embedded suite checkpoints are warmed concurrently before collecting status.
func (s *Suite) LoadedSuiteStatus() []ModelStatus {
	s.WarmSuite()
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]ModelStatus, 0, len(canonicalSuiteSpecs))
	for _, spec := range canonicalSuiteSpecs {
		st := ModelStatus{
			ID:        spec.id,
			Filename:  spec.filename,
			InputDim:  spec.inDim,
			OutputDim: spec.outDim,
		}
		ens := s.models[spec.id]
		if ens == nil {
			if slot := s.slots[spec.id]; slot != nil {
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

// ForwardWithGrad runs inference and exact analytical input backpropagation on any loaded suite model.
func (s *Suite) ForwardWithGrad(
	id ModelID,
	x []float64,
	dLossDOut []float64,
) (ResNetPrediction, [][]float64, []float64, error) {
	ens, err := s.Model(id)
	if err != nil {
		return ResNetPrediction{}, nil, nil, err
	}
	pred, jac, gradX := ens.ForwardWithGrad(x, dLossDOut)
	return pred, jac, gradX, nil
}

// PredictStealthRCS predicts multi-aspect RCS and planform alignment with epistemic uncertainty.
func (s *Suite) PredictStealthRCS(in StealthRCSInput) (StealthRCSOutput, error) {
	ens, err := s.Model(ModelStealthRCS)
	if err != nil {
		return StealthRCSOutput{}, err
	}
	return decodeStealthRCS(ens.Predict(in.Vector())), nil
}

// PredictStealthRCSWithGrad predicts StealthRCS along with exact input Jacobian and scalar gradient.
func (s *Suite) PredictStealthRCSWithGrad(
	in StealthRCSInput,
	dLossDOut []float64,
) (StealthRCSOutput, [][]float64, []float64, error) {
	ens, err := s.Model(ModelStealthRCS)
	if err != nil {
		return StealthRCSOutput{}, nil, nil, err
	}
	pred, jac, gradX := ens.ForwardWithGrad(in.Vector(), dLossDOut)
	return decodeStealthRCS(pred), jac, gradX, nil
}

func decodeStealthRCS(pred ResNetPrediction) StealthRCSOutput {
	var out StealthRCSOutput
	if len(pred.Mean) >= 5 {
		out.FrontalRCSDBSM = pred.Mean[0]
		out.BeamRCSDBSM = pred.Mean[1]
		out.RearRCSDBSM = pred.Mean[2]
		out.PlanformScore = pred.Mean[3]
		out.Mean360DBSM = pred.Mean[4]
	}
	copy(out.EpistemicStd[:], pred.EpistemicStd)
	copy(out.TotalStd[:], pred.TotalStd)
	return out
}

// PredictPropulsionCycle predicts dry/AB thrust, TSFC, and MWIR/LWIR signatures with uncertainty.
func (s *Suite) PredictPropulsionCycle(in PropulsionCycleInput) (PropulsionCycleOutput, error) {
	ens, err := s.Model(ModelPropulsionCycle)
	if err != nil {
		return PropulsionCycleOutput{}, err
	}
	pred := ens.Predict(in.Vector())
	var out PropulsionCycleOutput
	if len(pred.Mean) >= 6 {
		out.DryThrustKN = pred.Mean[0]
		out.ABThrustKN = pred.Mean[1]
		out.TSFCDry = pred.Mean[2]
		out.TSFCAB = pred.Mean[3]
		out.MWIRWSr = pred.Mean[4]
		out.LWIRWSr = pred.Mean[5]
	}
	copy(out.EpistemicStd[:], pred.EpistemicStd)
	copy(out.TotalStd[:], pred.TotalStd)
	return out, nil
}

// SynthesizeFBWGains predicts open-loop flying qualities and Level-1 FBW control gains with uncertainty.
func (s *Suite) SynthesizeFBWGains(in FBWAutotunerInput) (FBWAutotunerOutput, error) {
	ens, err := s.Model(ModelFBWAutotuner)
	if err != nil {
		return FBWAutotunerOutput{}, err
	}
	pred := ens.Predict(in.Vector())
	var out FBWAutotunerOutput
	if len(pred.Mean) >= 10 {
		out.SPZeta = pred.Mean[0]
		out.SPWn = pred.Mean[1]
		out.DRZeta = pred.Mean[2]
		out.DRWn = pred.Mean[3]
		out.PhugoidZeta = pred.Mean[4]
		out.OptKpPitch = pred.Mean[5]
		out.OptKdPitch = pred.Mean[6]
		out.OptYawDamperKr = pred.Mean[7]
		out.OptRollKp = pred.Mean[8]
		out.OptAoALimitDeg = pred.Mean[9]
	}
	copy(out.EpistemicStd[:], pred.EpistemicStd)
	copy(out.TotalStd[:], pred.TotalStd)
	return out, nil
}

// PredictStructuresFlutter predicts wingbox mass, safety margin, deflection, flutter q, and divergence q.
func (s *Suite) PredictStructuresFlutter(in StructuresFlutterInput) (StructuresFlutterOutput, error) {
	ens, err := s.Model(ModelStructuresFlutter)
	if err != nil {
		return StructuresFlutterOutput{}, err
	}
	pred := ens.Predict(in.Vector())
	var out StructuresFlutterOutput
	if len(pred.Mean) >= 5 {
		out.WingboxMassKg = pred.Mean[0]
		out.RootMarginSF = pred.Mean[1]
		out.TipDeflectionM = pred.Mean[2]
		out.FlutterQKPa = pred.Mean[3]
		out.DivergenceQKPa = pred.Mean[4]
	}
	copy(out.EpistemicStd[:], pred.EpistemicStd)
	copy(out.TotalStd[:], pred.TotalStd)
	return out, nil
}

// GenerateInverseAirframe synthesizes a 12D certified starting airframe genome from 8 mission targets.
func (s *Suite) GenerateInverseAirframe(in InverseDesignerInput) (InverseDesignerOutput, error) {
	ens, err := s.Model(ModelInverseDesigner)
	if err != nil {
		return InverseDesignerOutput{}, err
	}
	pred := ens.Predict(in.Vector())
	var out InverseDesignerOutput
	if len(pred.Mean) >= 12 {
		out.LengthM = pred.Mean[0]
		out.SpanM = pred.Mean[1]
		out.SRefM2 = pred.Mean[2]
		out.LESweepDeg = pred.Mean[3]
		out.Taper = pred.Mean[4]
		out.TCRoot = pred.Mean[5]
		out.VTailCantDeg = pred.Mean[6]
		out.CanardFrac = pred.Mean[7]
		out.Fineness = pred.Mean[8]
		out.ThrustTotalKN = pred.Mean[9]
		out.BPR = pred.Mean[10]
		out.CGPctMAC = pred.Mean[11]
	}
	copy(out.EpistemicStd[:], pred.EpistemicStd)
	copy(out.TotalStd[:], pred.TotalStd)
	return out, nil
}

// Package-level convenience APIs backed by DefaultSuite().

func LoadedSuiteStatus() []ModelStatus {
	return DefaultSuite().LoadedSuiteStatus()
}

func PredictStealthRCS(in StealthRCSInput) (StealthRCSOutput, error) {
	return DefaultSuite().PredictStealthRCS(in)
}

func PredictPropulsionCycle(in PropulsionCycleInput) (PropulsionCycleOutput, error) {
	return DefaultSuite().PredictPropulsionCycle(in)
}

func SynthesizeFBWGains(in FBWAutotunerInput) (FBWAutotunerOutput, error) {
	return DefaultSuite().SynthesizeFBWGains(in)
}

func PredictStructuresFlutter(in StructuresFlutterInput) (StructuresFlutterOutput, error) {
	return DefaultSuite().PredictStructuresFlutter(in)
}

func GenerateInverseAirframe(in InverseDesignerInput) (InverseDesignerOutput, error) {
	return DefaultSuite().GenerateInverseAirframe(in)
}
