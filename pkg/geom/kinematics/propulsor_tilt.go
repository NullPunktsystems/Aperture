package kinematics

import (
	"errors"
	"fmt"
	"math"

	"github.com/NullPunktsystems/Gongjang-core/pkg/coord"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

const gravityAccelMS2 = 9.80665

// VectoringPropulsor defines a 3D tilt-rotor, tilt-wing nacelle, or 2-axis
// pitch/yaw thrust-vectoring nozzle in rest-pose CAD coordinates.
//
// Sign conventions:
//   - TiltDeg = 0 deg: forward cruise thrust (+X_body in FRD, -X_CAD).
//   - TiltDeg = +90 deg: vertical hover lift (-Z_body in FRD, +Z_CAD).
//   - TiltDeg > 90 deg (e.g. 100 deg): vertical lift with aft braking component (-X_body).
//   - GimbalPitchDeg > 0: tilts thrust vector upward toward -Z_body (same sense as TiltDeg).
//   - GimbalYawDeg > 0: rotates thrust vector toward +Y_body (right wing).
type VectoringPropulsor struct {
	ID                  string      `json:"id"`
	PivotCAD            math3d.Vec3 `json:"pivot_cad"`
	NozzleOffsetCAD     math3d.Vec3 `json:"nozzle_offset_cad"` // Offset from PivotCAD to thrust application point at Tilt=0
	MinTiltDeg          float64     `json:"min_tilt_deg"`
	MaxTiltDeg          float64     `json:"max_tilt_deg"`
	MaxGimbalPitchDeg   float64     `json:"max_gimbal_pitch_deg"`
	MaxGimbalYawDeg     float64     `json:"max_gimbal_yaw_deg"`
	ToeYawDeg           float64     `json:"toe_yaw_deg,omitempty"`
	ReactionTorqueNm    float64     `json:"reaction_torque_nm,omitempty"` // Signed shaft reaction torque about ThrustDirBody
}

// PropulsorCommand specifies thrust magnitude and tilt / 2-axis gimbal angles.
type PropulsorCommand struct {
	ThrustN        float64 `json:"thrust_n"`
	TiltDeg        float64 `json:"tilt_deg"`
	GimbalPitchDeg float64 `json:"gimbal_pitch_deg"`
	GimbalYawDeg   float64 `json:"gimbal_yaw_deg"`
}

// PropulsorWrench holds the evaluated 3D thrust unit vector, body-frame force
// F_body [N], and moment M_body = (r_nozzle - r_cg) x F_body + tau_react [N*m]
// in canonical AIAA/NASA Body FRD (+X fwd, +Y right, +Z down).
type PropulsorWrench struct {
	ID               string      `json:"id"`
	AppliedTiltDeg   float64     `json:"applied_tilt_deg"`
	AppliedPitchDeg  float64     `json:"applied_pitch_deg"`
	AppliedYawDeg    float64     `json:"applied_yaw_deg"`
	NozzlePosCAD     math3d.Vec3 `json:"nozzle_pos_cad"`
	LeverArmBodyM    math3d.Vec3 `json:"lever_arm_body_m"`
	ThrustUnitCAD    math3d.Vec3 `json:"thrust_unit_cad"`
	ThrustUnitBody   math3d.Vec3 `json:"thrust_unit_body"`
	ForceBodyN       math3d.Vec3 `json:"force_body_n"`
	MomentBodyNm     math3d.Vec3 `json:"moment_body_nm"`
}

// Validate checks propulsor geometry and angular limits.
func (p VectoringPropulsor) Validate() error {
	if p.ID == "" {
		return errors.New("kinematics: VectoringPropulsor ID must not be empty")
	}
	if !p.PivotCAD.IsFinite() || !p.NozzleOffsetCAD.IsFinite() {
		return fmt.Errorf("kinematics: propulsor %q has non-finite pivot or nozzle offset", p.ID)
	}
	if !isFinite(p.MinTiltDeg) || !isFinite(p.MaxTiltDeg) || p.MinTiltDeg > p.MaxTiltDeg {
		return fmt.Errorf("kinematics: propulsor %q invalid tilt bounds [%v, %v]", p.ID, p.MinTiltDeg, p.MaxTiltDeg)
	}
	if !isFinite(p.MaxGimbalPitchDeg) || p.MaxGimbalPitchDeg < 0 ||
		!isFinite(p.MaxGimbalYawDeg) || p.MaxGimbalYawDeg < 0 ||
		!isFinite(p.ToeYawDeg) || !isFinite(p.ReactionTorqueNm) {
		return fmt.Errorf("kinematics: propulsor %q invalid gimbal bounds or torque", p.ID)
	}
	return nil
}

// EvaluatePropulsorWrench computes the tilted/gimbaled nozzle exit location,
// body-frame thrust unit vector, force vector F_body, and moment M_body about cgCAD.
func EvaluatePropulsorWrench(p VectoringPropulsor, cmd PropulsorCommand, cgCAD math3d.Vec3) (PropulsorWrench, error) {
	if err := p.Validate(); err != nil {
		return PropulsorWrench{}, err
	}
	if !cgCAD.IsFinite() || !isFinite(cmd.ThrustN) || !isFinite(cmd.TiltDeg) ||
		!isFinite(cmd.GimbalPitchDeg) || !isFinite(cmd.GimbalYawDeg) {
		return PropulsorWrench{}, fmt.Errorf("kinematics: non-finite command or CG on propulsor %q", p.ID)
	}
	if cmd.ThrustN < 0 {
		return PropulsorWrench{}, fmt.Errorf("kinematics: negative thrust %v N on propulsor %q", cmd.ThrustN, p.ID)
	}

	minTilt, maxTilt := p.MinTiltDeg, p.MaxTiltDeg
	if minTilt == 0 && maxTilt == 0 {
		// Default tilt envelope if uninitialized: [-15, 110] deg.
		minTilt, maxTilt = -15.0, 110.0
	}
	tiltDeg := clampFinite(cmd.TiltDeg, minTilt, maxTilt)
	pitchDeg := clampFinite(cmd.GimbalPitchDeg, -p.MaxGimbalPitchDeg, p.MaxGimbalPitchDeg)
	yawDeg := clampFinite(cmd.GimbalYawDeg, -p.MaxGimbalYawDeg, p.MaxGimbalYawDeg)

	// Rotate nacelle arm around lateral +Y CAD axis (same axis as +Y Body FRD):
	// In CAD (+X aft, +Y right, +Z up), forward thrust at Tilt=0 points toward -X_CAD.
	// Tilting up by +90 deg rotates (-1, 0, 0)_CAD to (0, 0, +1)_CAD, which is a
	// right-hand rotation about +Y_CAD by +tiltRad: e_y x (-e_x) = +e_z!
	tiltRad := degToRad(tiltDeg)
	rotNacelleCAD, err := RotationAboutAxisMatrix(math3d.Vec3{X: 0, Y: 1, Z: 0}, tiltRad)
	if err != nil {
		return PropulsorWrench{}, err
	}
	nozzleCAD := p.PivotCAD.Add(rotNacelleCAD.MulVec(p.NozzleOffsetCAD))
	leverBody := coord.CADToBodyPoint(nozzleCAD, cgCAD)

	// In Body FRD (+X fwd, +Y right, +Z down):
	// R_y(totalPitchRad) rotates (1,0,0) -> (cos(el), 0, -sin(el)), and
	// R_z(totalYawRad) rotates around +Z_body toward +Y_body.
	elRad := degToRad(tiltDeg + pitchDeg)
	azRad := degToRad(p.ToeYawDeg + yawDeg)
	sEl, cEl := math.Sincos(elRad)
	sAz, cAz := math.Sincos(azRad)

	uBody := math3d.Vec3{
		X: cEl * cAz,
		Y: cEl * sAz,
		Z: -sEl,
	}.Normalized()
	uCAD := coord.BodyToCADVec(uBody)

	fBody := uBody.Scale(cmd.ThrustN)
	mBody := leverBody.Cross(fBody).Add(uBody.Scale(p.ReactionTorqueNm))

	return PropulsorWrench{
		ID:              p.ID,
		AppliedTiltDeg:  tiltDeg,
		AppliedPitchDeg: pitchDeg,
		AppliedYawDeg:   yawDeg,
		NozzlePosCAD:    nozzleCAD,
		LeverArmBodyM:   leverBody,
		ThrustUnitCAD:   uCAD,
		ThrustUnitBody:  uBody,
		ForceBodyN:      fBody,
		MomentBodyNm:    mBody,
	}, nil
}

// TrimEquilibriumInput provides aircraft mass, CG, attitude, aerodynamic body
// wrench, and active vectoring propulsors for 6-DOF trim residual evaluation.
type TrimEquilibriumInput struct {
	MassKg         float64              `json:"mass_kg"`
	CGCAD          math3d.Vec3          `json:"cg_cad"`
	PitchThetaRad  float64              `json:"pitch_theta_rad"`
	RollPhiRad     float64              `json:"roll_phi_rad"`
	AeroForceBodyN math3d.Vec3          `json:"aero_force_body_n"`
	AeroMomentNm   math3d.Vec3          `json:"aero_moment_body_nm"`
	Propulsors     []VectoringPropulsor `json:"propulsors"`
	Commands       []PropulsorCommand   `json:"commands"`
	ForceTolN      float64              `json:"force_tol_n,omitempty"`
	MomentTolNm    float64              `json:"moment_tol_nm,omitempty"`
}

// TrimEquilibriumResult reports total propulsive wrench and 6-DOF static
// force/moment residuals in Body FRD.
type TrimEquilibriumResult struct {
	Wrenches             []PropulsorWrench `json:"wrenches"`
	TotalPropForceBodyN  math3d.Vec3       `json:"total_prop_force_body_n"`
	TotalPropMomentNm    math3d.Vec3       `json:"total_prop_moment_body_nm"`
	GravityForceBodyN    math3d.Vec3       `json:"gravity_force_body_n"`
	ForceResidualBodyN   math3d.Vec3       `json:"force_residual_body_n"`
	MomentResidualBodyNm math3d.Vec3       `json:"moment_residual_body_nm"`
	ForceResidualNormN   float64           `json:"force_residual_norm_n"`
	MomentResidualNormNm float64           `json:"moment_residual_norm_nm"`
	IsTrimmed            bool              `json:"is_trimmed"`
}

// EvaluateTrimEquilibriumResidual sums all tilted/gimbaled propulsor wrenches
// with aerodynamic and gravity wrenches in Body FRD (+X fwd, +Y right, +Z down)
// for coupling into multi-mode VTOL/transition/cruise trim solvers.
func EvaluateTrimEquilibriumResidual(in TrimEquilibriumInput) (TrimEquilibriumResult, error) {
	if !isFinite(in.MassKg) || in.MassKg <= 0 {
		return TrimEquilibriumResult{}, errors.New("kinematics: TrimEquilibriumInput MassKg must be > 0")
	}
	if !in.CGCAD.IsFinite() || !in.AeroForceBodyN.IsFinite() || !in.AeroMomentNm.IsFinite() ||
		!isFinite(in.PitchThetaRad) || !isFinite(in.RollPhiRad) {
		return TrimEquilibriumResult{}, errors.New("kinematics: non-finite inputs in TrimEquilibriumInput")
	}
	if len(in.Propulsors) != len(in.Commands) {
		return TrimEquilibriumResult{}, fmt.Errorf("kinematics: propulsor count (%d) != command count (%d)", len(in.Propulsors), len(in.Commands))
	}

	wrenches := make([]PropulsorWrench, len(in.Propulsors))
	var fProp, mProp math3d.Vec3
	for i := range in.Propulsors {
		w, err := EvaluatePropulsorWrench(in.Propulsors[i], in.Commands[i], in.CGCAD)
		if err != nil {
			return TrimEquilibriumResult{}, err
		}
		wrenches[i] = w
		fProp = fProp.Add(w.ForceBodyN)
		mProp = mProp.Add(w.MomentBodyNm)
	}

	// Gravity vector in Body FRD from ZYX Euler attitude (theta, phi):
	weight := in.MassKg * gravityAccelMS2
	sTh, cTh := math.Sincos(in.PitchThetaRad)
	sPh, cPh := math.Sincos(in.RollPhiRad)
	fGrav := math3d.Vec3{
		X: -weight * sTh,
		Y: weight * cTh * sPh,
		Z: weight * cTh * cPh,
	}

	fRes := fProp.Add(in.AeroForceBodyN).Add(fGrav)
	mRes := mProp.Add(in.AeroMomentNm)
	fNorm := fRes.Norm()
	mNorm := mRes.Norm()

	fTol := in.ForceTolN
	if !isFinite(fTol) || fTol <= 0 {
		fTol = 1e-3 * weight
	}
	mTol := in.MomentTolNm
	if !isFinite(mTol) || mTol <= 0 {
		mTol = 1e-3 * weight
	}

	return TrimEquilibriumResult{
		Wrenches:             wrenches,
		TotalPropForceBodyN:  fProp,
		TotalPropMomentNm:    mProp,
		GravityForceBodyN:    fGrav,
		ForceResidualBodyN:   fRes,
		MomentResidualBodyNm: mRes,
		ForceResidualNormN:   fNorm,
		MomentResidualNormNm: mNorm,
		IsTrimmed:            fNorm <= fTol && mNorm <= mTol,
	}, nil
}
