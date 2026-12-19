// Package export generates ready-to-run PX4 Control Allocation startup scripts,
// ArduPilot (.param) parameter files, and JSBSim v2.0 (<fdm_config>) flight
// dynamics XML models directly from Aperture aircraft mass/inertia, reference
// geometry, aerodynamic derivatives, and pkg/flight/fcs mixer/phase schedules.
package export

import (
	"context"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/aero/geombridge"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	flightfcs "github.com/NullPunktsystems/Aperture/pkg/flight/fcs"
	"github.com/NullPunktsystems/Aperture/pkg/mass"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// ControlTopology identifies the airframe control-surface mixing layout.
type ControlTopology string

const (
	TopologyConventional ControlTopology = "conventional"
	TopologyFlyingWing   ControlTopology = "flying_wing"
	TopologyVTail        ControlTopology = "v_tail"
	TopologyCanard       ControlTopology = "canard"
)

var (
	ErrInvalidExportInput = errors.New("flight/export: invalid export input")
	nonSlugRe             = regexp.MustCompile(`[^a-zA-Z0-9_-]+`)
)

// AeroDerivatives holds dimensionless stability and control derivatives
// (per radian unless noted) exported to JSBSim, PX4, and ArduPilot.
type AeroDerivatives struct {
	CL0      float64 `json:"cl0"`
	CLa      float64 `json:"cla"`
	CLq      float64 `json:"clq"`
	CLde     float64 `json:"clde"`
	CLdf     float64 `json:"cldf"`
	CD0      float64 `json:"cd0"`
	KInduced float64 `json:"k_induced"`
	CDde     float64 `json:"cdde"`
	CDdf     float64 `json:"cddf"`
	CDsb     float64 `json:"cdsb"`
	CYb      float64 `json:"cyb"`
	CYdr     float64 `json:"cydr"`
	Clb      float64 `json:"clb"`
	Clp      float64 `json:"clp"`
	Clr      float64 `json:"clr"`
	Clda     float64 `json:"clda"`
	Cldr     float64 `json:"cldr"`
	Cm0      float64 `json:"cm0"`
	Cma      float64 `json:"cma"`
	Cmq      float64 `json:"cmq"`
	Cmde     float64 `json:"cmde"`
	Cmdf     float64 `json:"cmdf"`
	Cnb      float64 `json:"cnb"`
	Cnp      float64 `json:"cnp"`
	Cnr      float64 `json:"cnr"`
	Cnda     float64 `json:"cnda"`
	Cndr     float64 `json:"cndr"`
}

// DefaultAeroDerivatives returns physically realistic civil fixed-wing
// stability and control derivatives scaled for aspect ratio ar.
func DefaultAeroDerivatives(ar float64) AeroDerivatives {
	if !isFinite(ar) || ar < 2.0 {
		ar = 7.4
	}
	cla := (2.0 * math.Pi * ar) / (2.0 + math.Sqrt(4.0+ar*ar))
	e := 0.80
	kInd := 1.0 / (math.Pi * ar * e)
	return AeroDerivatives{
		CL0:      0.28,
		CLa:      cla,
		CLq:      4.2,
		CLde:     0.42,
		CLdf:     0.65,
		CD0:      0.027,
		KInduced: kInd,
		CDde:     0.012,
		CDdf:     0.038,
		CDsb:     0.055,
		CYb:      -0.38,
		CYdr:     0.19,
		Clb:      -0.085,
		Clp:      -0.48,
		Clr:      0.095,
		Clda:     -0.165,
		Cldr:     0.014,
		Cm0:      0.045,
		Cma:      -0.68,
		Cmq:      -12.5,
		Cmde:     -1.18,
		Cmdf:     -0.16,
		Cnb:      0.092,
		Cnp:      -0.035,
		Cnr:      -0.125,
		Cnda:     -0.012,
		Cndr:     -0.082,
	}
}

// PropulsionExportSpec summarizes thruster topology and sizing for sim export.
type PropulsionExportSpec struct {
	Type           string        `json:"type"` // "piston_prop", "electric", "turboprop", "turbofan"
	EngineCount    int           `json:"engine_count"`
	MaxThrustN     float64       `json:"max_thrust_n"`
	MaxPowerW      float64       `json:"max_power_w"`
	PropDiamM      float64       `json:"prop_diam_m"`
	IsVTOLTilt     bool          `json:"is_vtol_tilt"`
	MaxTiltDeg     float64       `json:"max_tilt_deg"`
	ThrusterPoints []math3d.Vec3 `json:"thruster_points"`
}

// GearContactPoint defines one landing-gear ground reaction contact point in CAD meters.
type GearContactPoint struct {
	Name        string      `json:"name"`
	LocationCAD math3d.Vec3 `json:"location_cad"`
	SpringNPerM float64     `json:"spring_n_per_m"`
	DampingNSm  float64     `json:"damping_n_s_m"`
	Steerable   bool        `json:"steerable"`
	Retractable bool        `json:"retractable"`
}

// ExportInput bundles mass/inertia, reference geometry, aero derivatives,
// propulsion/gear metadata, and pkg/flight/fcs mixer & phase schedules.
type ExportInput struct {
	Model        *model.AircraftModel       `json:"-"`
	AircraftName string                     `json:"aircraft_name"`
	MassKg       float64                    `json:"mass_kg"`
	DryMassKg    float64                    `json:"dry_mass_kg"`
	FuelMassKg   float64                    `json:"fuel_mass_kg"`
	CGCAD        math3d.Vec3                `json:"cg_cad"`
	AeroRPCAD    math3d.Vec3                `json:"aero_rp_cad"`
	IxxKgM2      float64                    `json:"ixx_kg_m2"`
	IyyKgM2      float64                    `json:"iyy_kg_m2"`
	IzzKgM2      float64                    `json:"izz_kg_m2"`
	IxzKgM2      float64                    `json:"ixz_kg_m2"`
	SRefM2       float64                    `json:"s_ref_m2"`
	BRefM        float64                    `json:"b_ref_m"`
	CRefM        float64                    `json:"c_ref_m"`
	Aero         AeroDerivatives           `json:"aero"`
	Topology     ControlTopology           `json:"topology,omitempty"`
	Propulsion   PropulsionExportSpec      `json:"propulsion"`
	GearContacts []GearContactPoint         `json:"gear_contacts"`
	Mixer        flightfcs.MixerConfig      `json:"mixer"`
	Phases       []flightfcs.PhaseSchedule  `json:"phases"`
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func sanitizeSlug(name string) string {
	s := strings.TrimSpace(name)
	if s == "" {
		return "aperture_aircraft"
	}
	s = nonSlugRe.ReplaceAllString(s, "_")
	s = strings.Trim(s, "_")
	if s == "" {
		return "aperture_aircraft"
	}
	return strings.ToLower(s)
}

// CheckLicenseGate enforces Pro evalgate licensing for autopilot/sim exports:
//   - Unlocked Pro / Enterprise / EvalEnt licenses permit all models.
//   - Free Evaluation Mode permits only the unmodified built-in Cessna 172
//     reference model (evalgate.IsFreeEvalReferenceModel(m)).
//   - All other locked exports fail with wrapped evalgate.ErrLicenseRequired.
func CheckLicenseGate(m *model.AircraftModel) error {
	if evalgate.Allows(evalgate.FeatureAeroReport) {
		return nil
	}
	if m != nil && evalgate.IsFreeEvalReferenceModel(m) {
		return nil
	}
	if err := evalgate.CheckFeature(evalgate.FeatureAeroReport); err != nil {
		return fmt.Errorf("flight/export: %w", err)
	}
	return fmt.Errorf("flight/export: %w", evalgate.ErrLicenseRequired)
}

// ValidateExportInput verifies finite values and positive physical mass,
// inertia, and reference geometry before generating autopilot/sim configs.
func ValidateExportInput(in ExportInput) error {
	scalars := []struct {
		name string
		val  float64
	}{
		{"mass_kg", in.MassKg},
		{"dry_mass_kg", in.DryMassKg},
		{"fuel_mass_kg", in.FuelMassKg},
		{"cg_x", in.CGCAD.X},
		{"cg_y", in.CGCAD.Y},
		{"cg_z", in.CGCAD.Z},
		{"aerorp_x", in.AeroRPCAD.X},
		{"aerorp_y", in.AeroRPCAD.Y},
		{"aerorp_z", in.AeroRPCAD.Z},
		{"ixx_kg_m2", in.IxxKgM2},
		{"iyy_kg_m2", in.IyyKgM2},
		{"izz_kg_m2", in.IzzKgM2},
		{"ixz_kg_m2", in.IxzKgM2},
		{"s_ref_m2", in.SRefM2},
		{"b_ref_m", in.BRefM},
		{"c_ref_m", in.CRefM},
		{"aero.cla", in.Aero.CLa},
		{"aero.cd0", in.Aero.CD0},
		{"aero.cmde", in.Aero.Cmde},
		{"aero.clda", in.Aero.Clda},
		{"aero.cndr", in.Aero.Cndr},
	}
	for _, s := range scalars {
		if !isFinite(s.val) {
			return fmt.Errorf("%w: non-finite %s=%v", ErrInvalidExportInput, s.name, s.val)
		}
	}
	if in.MassKg <= 0 {
		return fmt.Errorf("%w: mass_kg %.3f must be > 0", ErrInvalidExportInput, in.MassKg)
	}
	if in.IxxKgM2 <= 0 || in.IyyKgM2 <= 0 || in.IzzKgM2 <= 0 {
		return fmt.Errorf("%w: principal inertias (%.3f, %.3f, %.3f) must be > 0",
			ErrInvalidExportInput, in.IxxKgM2, in.IyyKgM2, in.IzzKgM2)
	}
	if in.SRefM2 <= 0 || in.BRefM <= 0 || in.CRefM <= 0 {
		return fmt.Errorf("%w: reference geometry S=%.3f b=%.3f c=%.3f must be > 0",
			ErrInvalidExportInput, in.SRefM2, in.BRefM, in.CRefM)
	}
	if err := in.Mixer.Validate(); err != nil {
		return err
	}
	for _, p := range in.Phases {
		if err := flightfcs.ValidatePhaseSchedule(p); err != nil {
			return err
		}
	}
	return nil
}

// BuildExportInputFromModel extracts mass, CG, full inertia tensor, reference
// geometry, propulsion, gear contacts, and aerodynamic derivatives from an
// AircraftModel and pairs them with mixer and phase schedules.
func BuildExportInputFromModel(
	m *model.AircraftModel,
	mixer *flightfcs.MixerConfig,
	phases *flightfcs.PhaseBook,
) (ExportInput, error) {
	if m == nil {
		return ExportInput{}, fmt.Errorf("%w: nil AircraftModel", ErrInvalidExportInput)
	}
	mixCfg := flightfcs.DefaultMixerConfig()
	if mixer != nil {
		mixCfg = *mixer
	}
	pb := phases
	if pb == nil {
		pb = flightfcs.DefaultPhaseBook()
	}

	sRef := m.Ref.SRef
	bRef := m.Ref.BRef
	cRef := m.Ref.CRef
	if sRef <= 0 {
		sRef = 16.2
	}
	if bRef <= 0 {
		bRef = 11.0
	}
	if cRef <= 0 {
		cRef = sRef / bRef
	}

	rollup := mass.BuildUnifiedMassRollup(m, nil, mass.RollupOptions{FuelFraction: -1})
	totalMass := rollup.SAWE.TotalMassKg
	dryMass := rollup.SAWE.DryMassKg
	fuelMass := rollup.SAWE.FuelMassKg
	cg := rollup.SAWE.CGCAD
	ixx := rollup.SAWE.IxxKgM2
	iyy := rollup.SAWE.IyyKgM2
	izz := rollup.SAWE.IzzKgM2
	ixz := rollup.SAWE.IxzKgM2

	if totalMass <= 0 {
		totalMass = 1111.0
		dryMass = 950.0
		fuelMass = 161.0
	}
	if dryMass <= 0 {
		dryMass = math.Max(1.0, totalMass-math.Max(0, fuelMass))
	}
	// Guarantee physically positive radii-of-gyration fallback when point items omit local inertia.
	if ixx <= 0 {
		ixx = totalMass * math.Pow(0.26*bRef, 2)
	}
	if iyy <= 0 {
		iyy = totalMass * math.Pow(0.34*cRef*2.5, 2)
	}
	if izz <= 0 {
		izz = ixx + 0.85*iyy
	}

	ar := (bRef * bRef) / math.Max(sRef, 0.1)
	topology := DetectControlTopology(m)
	aero := ComputeAeroDerivativesFromModel(context.Background(), m, ar, 0.15, 0.0)

	propSpec := PropulsionExportSpec{
		Type:           "piston_prop",
		EngineCount:    1,
		MaxThrustN:     2400.0,
		MaxPowerW:      134000.0,
		PropDiamM:      1.90,
		ThrusterPoints: []math3d.Vec3{{X: cg.X - 1.8, Y: 0, Z: cg.Z}},
	}
	if len(m.Propulsion) > 0 {
		p0 := m.Propulsion[0]
		if p0.Type != "" {
			propSpec.Type = p0.Type
		}
		cnt := 0
		var totalThrust, totalPower float64
		var pts []math3d.Vec3
		for _, u := range m.Propulsion {
			n := u.Count
			if n <= 0 {
				n = 1
			}
			cnt += n
			totalThrust += float64(n) * math.Max(0, u.MaxThrustN)
			totalPower += float64(n) * math.Max(0, u.PowerW)
			if n == 2 && math.Abs(u.ThrustPointCAD.Y) > 1e-3 {
				pts = append(pts,
					math3d.Vec3{X: u.ThrustPointCAD.X, Y: -math.Abs(u.ThrustPointCAD.Y), Z: u.ThrustPointCAD.Z},
					math3d.Vec3{X: u.ThrustPointCAD.X, Y: math.Abs(u.ThrustPointCAD.Y), Z: u.ThrustPointCAD.Z},
				)
			} else {
				for k := 0; k < n; k++ {
					pts = append(pts, u.ThrustPointCAD)
				}
			}
		}
		if cnt > 0 {
			propSpec.EngineCount = cnt
		}
		if totalThrust > 0 {
			propSpec.MaxThrustN = totalThrust
		}
		if totalPower > 0 {
			propSpec.MaxPowerW = totalPower
		}
		if p0.PropDiamM > 0 {
			propSpec.PropDiamM = p0.PropDiamM
		}
		if len(pts) > 0 {
			propSpec.ThrusterPoints = pts
		}
	}

	phaseList := pb.ListPhases()
	for _, ph := range phaseList {
		if math.Abs(ph.NacelleTiltDeg) > 1.0 || math.Abs(ph.Trim.TiltDeg) > 1.0 {
			propSpec.IsVTOLTilt = true
			propSpec.MaxTiltDeg = math.Max(propSpec.MaxTiltDeg, math.Max(math.Abs(ph.NacelleTiltDeg), math.Abs(ph.Trim.TiltDeg)))
		}
	}
	if propSpec.IsVTOLTilt && propSpec.MaxTiltDeg < 90.0 {
		propSpec.MaxTiltDeg = 90.0
	}

	retractable := false
	for _, ph := range phaseList {
		if ph.Gear == flightfcs.GearRetracted || ph.EffectiveGearFrac() < 0.5 {
			retractable = true
			break
		}
	}
	kSpring := totalMass * 9.80665 * 3.5 / 0.18
	cDamp := 2.0 * 0.65 * math.Sqrt(kSpring*totalMass*0.45)
	trackHalf := math.Max(1.1, 0.14*bRef)
	gear := []GearContactPoint{
		{
			Name:        "NOSE",
			LocationCAD: math3d.Vec3{X: cg.X - 1.35*cRef, Y: 0, Z: cg.Z - 1.15},
			SpringNPerM: kSpring * 0.65,
			DampingNSm:  cDamp * 0.65,
			Steerable:   true,
			Retractable: retractable,
		},
		{
			Name:        "LEFT_MAIN",
			LocationCAD: math3d.Vec3{X: cg.X + 0.28*cRef, Y: -trackHalf, Z: cg.Z - 1.15},
			SpringNPerM: kSpring,
			DampingNSm:  cDamp,
			Steerable:   false,
			Retractable: retractable,
		},
		{
			Name:        "RIGHT_MAIN",
			LocationCAD: math3d.Vec3{X: cg.X + 0.28*cRef, Y: trackHalf, Z: cg.Z - 1.15},
			SpringNPerM: kSpring,
			DampingNSm:  cDamp,
			Steerable:   false,
			Retractable: retractable,
		},
	}

	name := strings.TrimSpace(m.Meta.Name)
	if name == "" {
		name = strings.TrimSpace(m.Meta.ID)
	}
	if name == "" {
		name = "Aperture Civil Aircraft"
	}

	aeroRP := m.Ref.MRCCAD
	if aeroRP.NormSq() < 1e-9 {
		aeroRP = cg
	}

	return ExportInput{
		Model:        m,
		AircraftName: name,
		MassKg:       totalMass,
		DryMassKg:    dryMass,
		FuelMassKg:   fuelMass,
		CGCAD:        cg,
		AeroRPCAD:    aeroRP,
		IxxKgM2:      ixx,
		IyyKgM2:      iyy,
		IzzKgM2:      izz,
		IxzKgM2:      ixz,
		SRefM2:       sRef,
		BRefM:        bRef,
		CRefM:        cRef,
		Aero:         aero,
		Topology:     topology,
		Propulsion:   propSpec,
		GearContacts: gear,
		Mixer:        mixCfg,
		Phases:       phaseList,
	}, nil
}

// DetectControlTopology inspects the aircraft's lifting surfaces and control
// slots to classify conventional, flying-wing elevon, V-tail ruddervator, or
// canard control mixing topologies.
func DetectControlTopology(m *model.AircraftModel) ControlTopology {
	if m == nil || len(m.Geometry.Wings) == 0 {
		return TopologyConventional
	}
	hasHStab := false
	hasVStab := false
	hasCanard := false
	hasElevon := false
	hasVTail := false
	for _, w := range m.Geometry.Wings {
		role := strings.ToLower(strings.TrimSpace(w.Role))
		switch role {
		case "h_tail", "htail", "hstab", "horizontal_tail":
			hasHStab = true
		case "v_tail", "vtail":
			hasVTail = true
		case "v_stab", "vstab", "vertical_tail", "fin":
			hasVStab = true
		case "canard":
			hasCanard = true
		}
		if (role == "h_tail" || role == "htail" || role == "hstab") && len(w.Sections) > 0 {
			for _, sec := range w.Sections {
				dihDeg := math.Abs(sec.Dihedral) * 180.0 / math.Pi
				if dihDeg >= 20.0 && dihDeg <= 65.0 {
					hasVTail = true
				}
			}
		}
	}
	for _, cs := range m.Geometry.Controls {
		switch cs.Slot {
		case model.SlotCanard:
			hasCanard = true
		case model.SlotLeftElevon, model.SlotRightElevon:
			hasElevon = true
		}
		if strings.EqualFold(cs.Type, "elevon") {
			hasElevon = true
		}
	}
	switch {
	case hasVTail:
		return TopologyVTail
	case hasCanard:
		return TopologyCanard
	case hasElevon || (!hasHStab && !hasVStab && len(m.Geometry.Wings) == 1):
		return TopologyFlyingWing
	default:
		return TopologyConventional
	}
}

// ComputeAeroDerivativesFromModel evaluates the aircraft's real 3D VLM + L0
// stability and control derivatives via pkg/aero/geombridge, falling back to
// DefaultAeroDerivatives(ar) only for individual uncomputed/zero terms or if
// the model carries no lifting geometry.
func ComputeAeroDerivativesFromModel(ctx context.Context, m *model.AircraftModel, ar, mach, altM float64) AeroDerivatives {
	base := DefaultAeroDerivatives(ar)
	if m == nil || len(m.Geometry.Wings) == 0 {
		return base
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if !isFinite(mach) || mach <= 0 {
		mach = 0.15
	}
	if !isFinite(altM) || altM < 0 {
		altM = 0
	}
	rep, err := geombridge.EvaluateAircraftAero(ctx, m, geombridge.FlowCondition{
		Mach:      mach,
		AltitudeM: altM,
		AlphaRad:  0.0,
	})
	if err != nil || rep == nil || rep.L2 == nil {
		return base
	}
	out := base
	if isFinite(rep.CL) {
		out.CL0 = rep.CL
	}
	if isFinite(rep.CD0) && rep.CD0 > 1e-4 {
		out.CD0 = rep.CD0
	}
	if isFinite(rep.OswaldE) && rep.OswaldE > 0.1 && rep.OswaldE <= 1.0 && ar > 0.5 {
		out.KInduced = 1.0 / (math.Pi * ar * rep.OswaldE)
	}
	if isFinite(rep.Cm) {
		out.Cm0 = rep.Cm
	}
	d := rep.L2.Derivs
	if isFinite(d.CLAlpha) && math.Abs(d.CLAlpha) > 0.2 {
		out.CLa = d.CLAlpha
	}
	if isFinite(d.CmAlpha) && math.Abs(d.CmAlpha) > 1e-4 {
		out.Cma = d.CmAlpha
	}
	if isFinite(d.CYBeta) && math.Abs(d.CYBeta) > 1e-4 {
		out.CYb = d.CYBeta
	}
	if isFinite(d.ClBeta) && math.Abs(d.ClBeta) > 1e-4 {
		out.Clb = d.ClBeta
	}
	if isFinite(d.CnBeta) && math.Abs(d.CnBeta) > 1e-4 {
		out.Cnb = d.CnBeta
	}
	if isFinite(d.CLq) && math.Abs(d.CLq) > 1e-4 {
		out.CLq = d.CLq
	}
	if isFinite(d.Cmq) && math.Abs(d.Cmq) > 1e-4 {
		out.Cmq = d.Cmq
	}
	if isFinite(d.Clp) && math.Abs(d.Clp) > 1e-4 {
		out.Clp = d.Clp
	}
	if isFinite(d.Cnp) && math.Abs(d.Cnp) > 1e-4 {
		out.Cnp = d.Cnp
	}
	if isFinite(d.Clr) && math.Abs(d.Clr) > 1e-4 {
		out.Clr = d.Clr
	}
	if isFinite(d.Cnr) && math.Abs(d.Cnr) > 1e-4 {
		out.Cnr = d.Cnr
	}
	// Control derivatives: prefer explicit elevator/aileron/rudder/flap slots,
	// with elevon/canard fallback when those topologies are present.
	pitchSlot := model.SlotElevator
	if math.Abs(d.CmDelta[pitchSlot]) < 1e-4 {
		if math.Abs(d.CmDelta[model.SlotCanard]) >= 1e-4 {
			pitchSlot = model.SlotCanard
		} else if math.Abs(d.CmDelta[model.SlotLeftElevon]+d.CmDelta[model.SlotRightElevon]) >= 1e-4 {
			if isFinite(d.CLDelta[model.SlotLeftElevon] + d.CLDelta[model.SlotRightElevon]) {
				out.CLde = d.CLDelta[model.SlotLeftElevon] + d.CLDelta[model.SlotRightElevon]
			}
			if isFinite(d.CmDelta[model.SlotLeftElevon] + d.CmDelta[model.SlotRightElevon]) {
				out.Cmde = d.CmDelta[model.SlotLeftElevon] + d.CmDelta[model.SlotRightElevon]
			}
		}
	}
	if isFinite(d.CLDelta[pitchSlot]) && math.Abs(d.CLDelta[pitchSlot]) > 1e-4 {
		out.CLde = d.CLDelta[pitchSlot]
	}
	if isFinite(d.CmDelta[pitchSlot]) && math.Abs(d.CmDelta[pitchSlot]) > 1e-4 {
		out.Cmde = d.CmDelta[pitchSlot]
	}
	if isFinite(d.ClDelta[model.SlotAileron]) && math.Abs(d.ClDelta[model.SlotAileron]) > 1e-4 {
		out.Clda = d.ClDelta[model.SlotAileron]
		if isFinite(d.CnDelta[model.SlotAileron]) {
			out.Cnda = d.CnDelta[model.SlotAileron]
		}
	} else if elRoll := d.ClDelta[model.SlotLeftElevon] - d.ClDelta[model.SlotRightElevon]; isFinite(elRoll) && math.Abs(elRoll) > 1e-4 {
		out.Clda = elRoll
	}
	if isFinite(d.CnDelta[model.SlotRudder]) && math.Abs(d.CnDelta[model.SlotRudder]) > 1e-4 {
		out.Cndr = d.CnDelta[model.SlotRudder]
		if isFinite(d.CYDelta[model.SlotRudder]) {
			out.CYdr = d.CYDelta[model.SlotRudder]
		}
		if isFinite(d.ClDelta[model.SlotRudder]) {
			out.Cldr = d.ClDelta[model.SlotRudder]
		}
	}
	if isFinite(d.CLDelta[model.SlotFlap]) && math.Abs(d.CLDelta[model.SlotFlap]) > 1e-4 {
		out.CLdf = d.CLDelta[model.SlotFlap]
		if isFinite(d.CmDelta[model.SlotFlap]) {
			out.Cmdf = d.CmDelta[model.SlotFlap]
		}
	}
	return out
}

func phaseSpeeds(phases []flightfcs.PhaseSchedule) (vMin, vTrim, vMax, takeoffFlapDeg, landFlapDeg, cruiseElevTrimDeg float64) {
	vMin, vTrim, vMax = 24.0, 55.0, 95.0
	takeoffFlapDeg, landFlapDeg = 15.0, 35.0
	for _, p := range phases {
		switch p.ID {
		case flightfcs.PhaseTakeoff:
			if p.RefSpeedMS > 0 {
				vMin = math.Min(vMin, 0.85*p.RefSpeedMS)
			}
			takeoffFlapDeg = p.FlapDeflectDeg
		case flightfcs.PhaseCruise:
			if p.RefSpeedMS > 0 {
				vTrim = p.RefSpeedMS
				vMax = math.Max(vTrim*1.35, p.RefSpeedMS+20.0)
			}
			cruiseElevTrimDeg = p.Trim.ElevatorTrimDeg
		case flightfcs.PhaseLanding:
			if p.RefSpeedMS > 0 {
				vMin = math.Min(vMin, 0.82*p.RefSpeedMS)
			}
			landFlapDeg = p.FlapDeflectDeg
		}
	}
	if vTrim <= vMin {
		vTrim = vMin + 12.0
	}
	if vMax <= vTrim {
		vMax = vTrim * 1.30
	}
	return vMin, vTrim, vMax, takeoffFlapDeg, landFlapDeg, cruiseElevTrimDeg
}
