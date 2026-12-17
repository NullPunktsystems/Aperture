package kinematics

import (
	"errors"
	"fmt"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// WingRegionBinding identifies which kinematic link of a variable-sweep / folding
// wing carries a rigid mass body.
type WingRegionBinding string

const (
	BindFixedAirframe     WingRegionBinding = "fixed_airframe"
	BindJointID           WingRegionBinding = "joint_id"
	BindWingInboardRight  WingRegionBinding = "wing_inboard_right"
	BindWingInboardLeft   WingRegionBinding = "wing_inboard_left"
	BindWingOutboardRight WingRegionBinding = "wing_outboard_right"
	BindWingOutboardLeft  WingRegionBinding = "wing_outboard_left"
)

// RigidMassBody describes a structural/system mass element with its local CG,
// local 3x3 inertia tensor about LocalCG in rest CAD orientation, and rest-pose
// envelope vertices for stowage bounding-box tracking.
type RigidMassBody struct {
	ID             string            `json:"id"`
	Binding        WingRegionBinding `json:"binding"`
	JointID        string            `json:"joint_id,omitempty"`
	MassKg         float64           `json:"mass_kg"`
	LocalCG        math3d.Vec3       `json:"local_cg"`
	LocalInertia   math3d.Mat3       `json:"local_inertia"`
	EnvelopePoints []math3d.Vec3     `json:"envelope_points,omitempty"`
}

// TransformedMassBody holds a RigidMassBody evaluated at a world SE(3) pose.
type TransformedMassBody struct {
	ID           string
	MassKg       float64
	WorldPose    Transform
	WorldCG      math3d.Vec3
	LocalInertia math3d.Mat3
}

// BoxLocalInertia computes the exact 3x3 inertia tensor (kg*m^2) of a uniform
// rectangular box of massKg and edge dimensions (lx, ly, lz) about its centroid.
func BoxLocalInertia(massKg, lx, ly, lz float64) math3d.Mat3 {
	if massKg <= 0 || lx < 0 || ly < 0 || lz < 0 {
		return math3d.Mat3{}
	}
	k := massKg / 12.0
	return math3d.Mat3{
		k * (ly*ly + lz*lz), 0, 0,
		0, k * (lx*lx + lz*lz), 0,
		0, 0, k * (lx*lx + ly*ly),
	}
}

// BoxCornerPoints returns the 8 corner points of a 3D axis-aligned bounding box.
func BoxCornerPoints(b math3d.BBox3) []math3d.Vec3 {
	if b.IsEmpty() {
		return nil
	}
	return []math3d.Vec3{
		{X: b.Min.X, Y: b.Min.Y, Z: b.Min.Z},
		{X: b.Min.X, Y: b.Min.Y, Z: b.Max.Z},
		{X: b.Min.X, Y: b.Max.Y, Z: b.Min.Z},
		{X: b.Min.X, Y: b.Max.Y, Z: b.Max.Z},
		{X: b.Max.X, Y: b.Min.Y, Z: b.Min.Z},
		{X: b.Max.X, Y: b.Min.Y, Z: b.Max.Z},
		{X: b.Max.X, Y: b.Max.Y, Z: b.Min.Z},
		{X: b.Max.X, Y: b.Max.Y, Z: b.Max.Z},
	}
}

// ComposeInertiaTensor computes total mass, composite CG, and exact 3x3 inertia
// tensor about composite CG using rotated local tensors plus the parallel-axis
// theorem: I = sum_i [ R_i * I_local,i * R_i^T + m_i * ((d_i . d_i) I_3 - d_i (x) d_i) ].
func ComposeInertiaTensor(bodies []TransformedMassBody) (totalMassKg float64, totalCG math3d.Vec3, totalInertia math3d.Mat3, err error) {
	if len(bodies) == 0 {
		return 0, math3d.Vec3{}, math3d.Mat3{}, errors.New("kinematics: ComposeInertiaTensor requires at least one mass body")
	}
	var weightedCG math3d.Vec3
	for _, b := range bodies {
		if !isFinite(b.MassKg) || b.MassKg < 0 || !b.WorldCG.IsFinite() {
			return 0, math3d.Vec3{}, math3d.Mat3{}, fmt.Errorf("kinematics: invalid mass or CG on body %q", b.ID)
		}
		for _, v := range b.LocalInertia {
			if !isFinite(v) {
				return 0, math3d.Vec3{}, math3d.Mat3{}, fmt.Errorf("kinematics: non-finite local inertia on body %q", b.ID)
			}
		}
		for _, v := range b.WorldPose.Rotation {
			if !isFinite(v) {
				return 0, math3d.Vec3{}, math3d.Mat3{}, fmt.Errorf("kinematics: non-finite rotation matrix on body %q", b.ID)
			}
		}
		totalMassKg += b.MassKg
		weightedCG = weightedCG.Add(b.WorldCG.Scale(b.MassKg))
	}
	if totalMassKg <= 1e-12 {
		return 0, math3d.Vec3{}, math3d.Mat3{}, errors.New("kinematics: total mass must be > 0")
	}
	totalCG = weightedCG.Scale(1.0 / totalMassKg)

	var sumI math3d.Mat3
	for _, b := range bodies {
		if b.MassKg <= 0 {
			continue
		}
		rot := b.WorldPose.Rotation
		iRot := rot.Mul(b.LocalInertia).Mul(rot.Transpose())
		d := b.WorldCG.Sub(totalCG)
		d2 := d.Dot(d)
		iSteiner := math3d.Mat3{
			d2 - d.X*d.X, -d.X * d.Y, -d.X * d.Z,
			-d.Y * d.X, d2 - d.Y*d.Y, -d.Y * d.Z,
			-d.Z * d.X, -d.Z * d.Y, d2 - d.Z*d.Z,
		}.Scale(b.MassKg)
		sumI = sumI.Add(iRot).Add(iSteiner)
	}

	// Enforce exact floating-point symmetry I_ij == I_ji.
	totalInertia = symmetrizeMat3(sumI)
	return totalMassKg, totalCG, totalInertia, nil
}

func symmetrizeMat3(m math3d.Mat3) math3d.Mat3 {
	xy := 0.5 * (m[1] + m[3])
	xz := 0.5 * (m[2] + m[6])
	yz := 0.5 * (m[5] + m[7])
	return math3d.Mat3{
		m[0], xy, xz,
		xy, m[4], yz,
		xz, yz, m[8],
	}
}

func mirrorPointXZ(p math3d.Vec3) math3d.Vec3 {
	return math3d.Vec3{X: p.X, Y: -p.Y, Z: p.Z}
}

// mirrorAxisXZ reflects an axial rotation vector across the Y=0 symmetry plane
// so positive rotation angle produces bilaterally symmetric left/right motion.
func mirrorAxisXZ(axis math3d.Vec3) math3d.Vec3 {
	return math3d.Vec3{X: -axis.X, Y: axis.Y, Z: -axis.Z}
}

// VariableSweepConfig defines a wing-box variable-sweep pivot linkage.
type VariableSweepConfig struct {
	Enabled           bool        `json:"enabled"`
	Symmetric         bool        `json:"symmetric"`
	SweepMinDeg       float64     `json:"sweep_min_deg"`
	SweepMaxDeg       float64     `json:"sweep_max_deg"`
	RestSweepDeg      float64     `json:"rest_sweep_deg"`
	PivotRightCAD     math3d.Vec3 `json:"pivot_right_cad"`
	PivotAxisRightCAD math3d.Vec3 `json:"pivot_axis_right_cad"` // Default (0,0,-1) -> +deltaSweep sweeps right wing aft (+X)
}

// Validate checks VariableSweepConfig bounds and geometry.
func (c VariableSweepConfig) Validate() error {
	if !c.Enabled {
		return nil
	}
	if !isFinite(c.SweepMinDeg) || !isFinite(c.SweepMaxDeg) || !isFinite(c.RestSweepDeg) {
		return errors.New("kinematics: non-finite variable-sweep angles")
	}
	if c.SweepMinDeg > c.SweepMaxDeg || c.SweepMinDeg < -60 || c.SweepMaxDeg > 85 {
		return fmt.Errorf("kinematics: invalid variable-sweep range [%v, %v] deg", c.SweepMinDeg, c.SweepMaxDeg)
	}
	if !c.PivotRightCAD.IsFinite() || !c.PivotAxisRightCAD.IsFinite() {
		return errors.New("kinematics: non-finite variable-sweep pivot")
	}
	return nil
}

// TransformsAt evaluates the right and left inboard wing transforms at normalized
// sweep progress u in [0, 1] (mapping SweepMinDeg..SweepMaxDeg).
func (c VariableSweepConfig) TransformsAt(u float64) (sweepDeg float64, rightT, leftT Transform, err error) {
	if err := c.Validate(); err != nil {
		return 0, Transform{}, Transform{}, err
	}
	if !isFinite(u) {
		return 0, Transform{}, Transform{}, errors.New("kinematics: non-finite sweep normalized input")
	}
	if !c.Enabled {
		return c.RestSweepDeg, IdentityTransform(), IdentityTransform(), nil
	}
	uc := clampFinite(u, 0, 1)
	sweepDeg = c.SweepMinDeg + uc*(c.SweepMaxDeg-c.SweepMinDeg)
	rest := c.RestSweepDeg
	if rest == 0 && c.SweepMinDeg > 0 {
		rest = c.SweepMinDeg
	}
	deltaRad := degToRad(sweepDeg - rest)
	axisR := c.PivotAxisRightCAD
	if axisR.NormSq() < 1e-12 {
		// In CAD (+X aft, +Y right, +Z up), rotating around -Z by +delta sweeps +Y wing aft (+X).
		axisR = math3d.Vec3{X: 0, Y: 0, Z: -1}
	}
	rotR, err := RotationAboutAxisMatrix(axisR, deltaRad)
	if err != nil {
		return 0, Transform{}, Transform{}, err
	}
	rightT = TransformAboutPivot(c.PivotRightCAD, rotR, math3d.Vec3{})
	if !c.Symmetric {
		return sweepDeg, rightT, IdentityTransform(), nil
	}
	axisL := mirrorAxisXZ(axisR)
	rotL, err := RotationAboutAxisMatrix(axisL, deltaRad)
	if err != nil {
		return 0, Transform{}, Transform{}, err
	}
	leftT = TransformAboutPivot(mirrorPointXZ(c.PivotRightCAD), rotL, math3d.Vec3{})
	return sweepDeg, rightT, leftT, nil
}

// WingFoldConfig defines a naval/hangar/UAV transport wing-fold hinge outboard of FoldSpanEta.
type WingFoldConfig struct {
	Enabled             bool        `json:"enabled"`
	Symmetric           bool        `json:"symmetric"`
	FoldSpanEta         float64     `json:"fold_span_eta"` // Normalized span fraction in (0, 1)
	MaxFoldAngleDeg     float64     `json:"max_fold_angle_deg"`
	HingeOriginRightCAD math3d.Vec3 `json:"hinge_origin_right_cad"`
	HingeAxisRightCAD   math3d.Vec3 `json:"hinge_axis_right_cad"` // Default (+1,0,0) -> upward +Z fold
}

// Validate checks WingFoldConfig bounds and hinge vectors.
func (c WingFoldConfig) Validate() error {
	if !c.Enabled {
		return nil
	}
	if !isFinite(c.FoldSpanEta) || c.FoldSpanEta <= 0 || c.FoldSpanEta >= 1.0 {
		return fmt.Errorf("kinematics: FoldSpanEta must be in (0, 1), got %v", c.FoldSpanEta)
	}
	if !isFinite(c.MaxFoldAngleDeg) || c.MaxFoldAngleDeg < -180 || c.MaxFoldAngleDeg > 180 {
		return fmt.Errorf("kinematics: invalid MaxFoldAngleDeg %v", c.MaxFoldAngleDeg)
	}
	if !c.HingeOriginRightCAD.IsFinite() || !c.HingeAxisRightCAD.IsFinite() {
		return errors.New("kinematics: non-finite wing-fold hinge origin or axis")
	}
	return nil
}

// LocalTransformsAt computes the rest-pose local fold transforms (before parent sweep)
// for right and left outboard wing panels at normalized fold progress u in [0, 1].
func (c WingFoldConfig) LocalTransformsAt(u float64) (foldDeg float64, rightLocal, leftLocal Transform, err error) {
	if err := c.Validate(); err != nil {
		return 0, Transform{}, Transform{}, err
	}
	if !isFinite(u) {
		return 0, Transform{}, Transform{}, errors.New("kinematics: non-finite fold normalized input")
	}
	if !c.Enabled {
		return 0, IdentityTransform(), IdentityTransform(), nil
	}
	uc := clampFinite(u, 0, 1)
	foldDeg = uc * c.MaxFoldAngleDeg
	axisR := c.HingeAxisRightCAD
	if axisR.NormSq() < 1e-12 {
		// In CAD (+X aft, +Y right, +Z up), +X axis folds +Y wing upward (+Z).
		axisR = math3d.Vec3{X: 1, Y: 0, Z: 0}
	}
	rotR, err := RotationAboutAxisMatrix(axisR, degToRad(foldDeg))
	if err != nil {
		return 0, Transform{}, Transform{}, err
	}
	rightLocal = TransformAboutPivot(c.HingeOriginRightCAD, rotR, math3d.Vec3{})
	if !c.Symmetric {
		return foldDeg, rightLocal, IdentityTransform(), nil
	}
	axisL := mirrorAxisXZ(axisR)
	rotL, err := RotationAboutAxisMatrix(axisL, degToRad(foldDeg))
	if err != nil {
		return 0, Transform{}, Transform{}, err
	}
	leftLocal = TransformAboutPivot(mirrorPointXZ(c.HingeOriginRightCAD), rotL, math3d.Vec3{})
	return foldDeg, rightLocal, leftLocal, nil
}

// FoldingPropConfig defines a multi-blade folding propeller for UAV tube launch or glider drag reduction.
type FoldingPropConfig struct {
	ID               string      `json:"id"`
	NumBlades        int         `json:"num_blades"`
	HubOriginCAD     math3d.Vec3 `json:"hub_origin_cad"`
	FoldDirCAD       math3d.Vec3 `json:"fold_dir_cad"` // Direction blades fold toward (default +X aft)
	HubRadiusM       float64     `json:"hub_radius_m"`
	BladeLengthM     float64     `json:"blade_length_m"`
	BladeWidthM      float64     `json:"blade_width_m"`
	HubMassKg        float64     `json:"hub_mass_kg"`
	PerBladeMassKg   float64     `json:"per_blade_mass_kg"`
	DeployedAngleDeg float64     `json:"deployed_angle_deg"` // Default 0 (radial rotor disk)
	FoldedAngleDeg   float64     `json:"folded_angle_deg"`   // Default 90 (folded flush along FoldDirCAD)
}

// FoldingPropState captures the evaluated geometry, bounding envelope, CG, and inertia of a folding propeller.
type FoldingPropState struct {
	ID                string        `json:"id"`
	FoldAngleDeg      float64       `json:"fold_angle_deg"`
	EffectiveSpanDiaM float64       `json:"effective_span_dia_m"`
	BladeTipPointsCAD []math3d.Vec3 `json:"blade_tip_points_cad"`
	BoundsCAD         math3d.BBox3  `json:"bounds_cad"`
	TotalMassKg       float64       `json:"total_mass_kg"`
	CGCAD             math3d.Vec3   `json:"cg_cad"`
	InertiaAboutCG    math3d.Mat3   `json:"inertia_about_cg"`
}

// EvaluateFoldingProp evaluates a folding propeller at normalized fold progress u in [0, 1]
// (u=0 deployed radial disk, u=1 folded flush along FoldDirCAD).
func EvaluateFoldingProp(cfg FoldingPropConfig, u float64) (FoldingPropState, error) {
	if cfg.NumBlades < 1 || cfg.NumBlades > 16 {
		return FoldingPropState{}, fmt.Errorf("kinematics: FoldingProp %q NumBlades must be in [1, 16]", cfg.ID)
	}
	if !cfg.HubOriginCAD.IsFinite() || !cfg.FoldDirCAD.IsFinite() ||
		!isFinite(cfg.HubRadiusM) || !isFinite(cfg.BladeLengthM) || !isFinite(cfg.BladeWidthM) ||
		!isFinite(cfg.HubMassKg) || !isFinite(cfg.PerBladeMassKg) ||
		!isFinite(cfg.DeployedAngleDeg) || !isFinite(cfg.FoldedAngleDeg) || !isFinite(u) {
		return FoldingPropState{}, fmt.Errorf("kinematics: FoldingProp %q has non-finite parameters", cfg.ID)
	}
	if cfg.HubRadiusM < 0 || cfg.BladeLengthM <= 0 || cfg.BladeWidthM < 0 || cfg.HubMassKg < 0 || cfg.PerBladeMassKg < 0 {
		return FoldingPropState{}, fmt.Errorf("kinematics: FoldingProp %q has negative geometry or mass", cfg.ID)
	}
	totalMass := cfg.HubMassKg + float64(cfg.NumBlades)*cfg.PerBladeMassKg
	if totalMass <= 0 {
		return FoldingPropState{}, fmt.Errorf("kinematics: FoldingProp %q total mass must be > 0", cfg.ID)
	}

	foldDir := cfg.FoldDirCAD
	if foldDir.NormSq() < 1e-12 {
		foldDir = math3d.Vec3{X: 1, Y: 0, Z: 0} // Fold aft (+X)
	}
	foldAxis := foldDir.Normalized()
	basisU, basisV := orthonormalDiskBasis(foldAxis)

	foldedDeg := cfg.FoldedAngleDeg
	if foldedDeg == 0 && cfg.DeployedAngleDeg == 0 {
		foldedDeg = 90.0
	}
	uc := clampFinite(u, 0, 1)
	foldAngleDeg := cfg.DeployedAngleDeg + uc*(foldedDeg-cfg.DeployedAngleDeg)
	foldRad := degToRad(foldAngleDeg)

	bbox := math3d.EmptyBBox3()
	halfW := 0.5 * math.Max(cfg.BladeWidthM, 0.01)
	tips := make([]math3d.Vec3, 0, cfg.NumBlades)
	bodies := make([]TransformedMassBody, 0, cfg.NumBlades+1)

	if cfg.HubMassKg > 0 {
		rHub := math.Max(cfg.HubRadiusM, 0.01)
		bodies = append(bodies, TransformedMassBody{
			ID:           cfg.ID + "_hub",
			MassKg:       cfg.HubMassKg,
			WorldPose:    IdentityTransform(),
			WorldCG:      cfg.HubOriginCAD,
			LocalInertia: BoxLocalInertia(cfg.HubMassKg, 2*rHub, 2*rHub, 2*rHub),
		})
	}
	bbox.Expand(cfg.HubOriginCAD)

	for k := 0; k < cfg.NumBlades; k++ {
		az := 2.0 * math.Pi * float64(k) / float64(cfg.NumBlades)
		radial := basisU.Scale(math.Cos(az)).Add(basisV.Scale(math.Sin(az)))
		tangential := radial.Cross(foldAxis).Normalized() // Hinge pin axis: (radial x foldAxis) x radial = +foldAxis

		hingePin := cfg.HubOriginCAD.Add(radial.Scale(cfg.HubRadiusM))
		rot, err := RotationAboutAxisMatrix(tangential, foldRad)
		if err != nil {
			return FoldingPropState{}, err
		}
		bladePose := TransformAboutPivot(hingePin, rot, math3d.Vec3{})
		restTip := hingePin.Add(radial.Scale(cfg.BladeLengthM))
		restMid := hingePin.Add(radial.Scale(0.5 * cfg.BladeLengthM))
		worldTip := bladePose.ApplyPoint(restTip)
		worldMid := bladePose.ApplyPoint(restMid)
		tips = append(tips, worldTip)

		bbox.Expand(hingePin.Add(tangential.Scale(halfW)))
		bbox.Expand(hingePin.Sub(tangential.Scale(halfW)))
		bbox.Expand(worldTip.Add(tangential.Scale(halfW)))
		bbox.Expand(worldTip.Sub(tangential.Scale(halfW)))

		if cfg.PerBladeMassKg > 0 {
			// Build rest-frame inertia of slender blade along radial direction.
			bMat := math3d.Mat3{
				radial.X, tangential.X, foldAxis.X,
				radial.Y, tangential.Y, foldAxis.Y,
				radial.Z, tangential.Z, foldAxis.Z,
			}
			iBox := BoxLocalInertia(cfg.PerBladeMassKg, cfg.BladeLengthM, math.Max(cfg.BladeWidthM, 0.01), 0.005)
			iRest := bMat.Mul(iBox).Mul(bMat.Transpose())
			bodies = append(bodies, TransformedMassBody{
				ID:           fmt.Sprintf("%s_blade_%d", cfg.ID, k),
				MassKg:       cfg.PerBladeMassKg,
				WorldPose:    bladePose,
				WorldCG:      worldMid,
				LocalInertia: iRest,
			})
		}
	}

	massKg, cg, inertia, err := ComposeInertiaTensor(bodies)
	if err != nil {
		return FoldingPropState{}, err
	}

	// Measure max radial extent perpendicular to foldAxis for effective stowed disk diameter.
	maxR := cfg.HubRadiusM
	for _, tp := range tips {
		rel := tp.Sub(cfg.HubOriginCAD)
		perp := rel.Sub(foldAxis.Scale(rel.Dot(foldAxis)))
		r := perp.Norm() + halfW
		if r > maxR {
			maxR = r
		}
	}

	return FoldingPropState{
		ID:                cfg.ID,
		FoldAngleDeg:      foldAngleDeg,
		EffectiveSpanDiaM: 2.0 * maxR,
		BladeTipPointsCAD: tips,
		BoundsCAD:         bbox,
		TotalMassKg:       massKg,
		CGCAD:             cg,
		InertiaAboutCG:    inertia,
	}, nil
}

func orthonormalDiskBasis(n math3d.Vec3) (u, v math3d.Vec3) {
	ref := math3d.Vec3{X: 0, Y: 1, Z: 0}
	if math.Abs(n.Dot(ref)) > 0.9 {
		ref = math3d.Vec3{X: 0, Y: 0, Z: 1}
	}
	u = ref.Sub(n.Scale(ref.Dot(n))).Normalized()
	v = n.Cross(u).Normalized()
	return u, v
}

// StowageBox summarizes transport/hangar outer bounding dimensions in meters.
type StowageBox struct {
	BBox                math3d.BBox3 `json:"bbox"`
	LengthM             float64      `json:"length_m"`
	SpanM               float64      `json:"span_m"`
	HeightM             float64      `json:"height_m"`
	PlanformFootprintM2 float64      `json:"planform_footprint_m2"`
	VolumeM3            float64      `json:"volume_m3"`
}

func stowageFromBBox(b math3d.BBox3) StowageBox {
	if b.IsEmpty() {
		return StowageBox{}
	}
	sz := b.Size()
	return StowageBox{
		BBox:                b,
		LengthM:             sz.X,
		SpanM:               sz.Y,
		HeightM:             sz.Z,
		PlanformFootprintM2: sz.X * sz.Y,
		VolumeM3:            sz.X * sz.Y * sz.Z,
	}
}

// TransformedWingGeometry holds VLM panels and updated aerodynamic reference metrics
// after applying variable-sweep and wing-fold kinematics.
type TransformedWingGeometry struct {
	VLMMesh                      *mesh.VLMMesh `json:"-"`
	PanelCount                   int           `json:"panel_count"`
	ProjectedSpanM               float64       `json:"projected_span_m"`
	TotalSurfaceAreaM2           float64       `json:"total_surface_area_m2"`
	ProjectedPlanformAreaM2      float64       `json:"projected_planform_area_m2"`
	AspectRatio                  float64       `json:"aspect_ratio"`
	MAC                          float64       `json:"mac_m"`
	AerodynamicCenterCAD         math3d.Vec3   `json:"aerodynamic_center_cad"`
	ACShiftCAD                   math3d.Vec3   `json:"ac_shift_cad"`
	EffectiveQuarterChordSweepDeg float64      `json:"effective_quarter_chord_sweep_deg"`
	BoundsCAD                    math3d.BBox3  `json:"bounds_cad"`
}

// TransformVLMMesh transforms a base VLMMesh through right/left inboard (variable-sweep)
// and outboard (wing-fold) rigid transforms and recomputes span, projected area, AR, MAC,
// and quarter-chord aerodynamic center.
func TransformVLMMesh(
	base *mesh.VLMMesh,
	inboardRight, inboardLeft Transform,
	outboardRight, outboardLeft Transform,
	foldEnabled bool,
	foldEta float64,
) (TransformedWingGeometry, error) {
	if base == nil || len(base.Panels) == 0 {
		return TransformedWingGeometry{}, errors.New("kinematics: TransformVLMMesh requires a non-empty VLMMesh")
	}
	baseMetrics := computeVLMMetrics(base)

	cloned := &mesh.VLMMesh{
		Surfaces: make([]mesh.VLMSurface, len(base.Surfaces)),
		Panels:   make([]mesh.VLMPanel, len(base.Panels)),
	}
	copy(cloned.Surfaces, base.Surfaces)

	bbox := math3d.EmptyBBox3()
	for i, p := range base.Panels {
		isLeft := p.Collocation.Y < -1e-9
		isOutboard := foldEnabled && p.SpanStation >= foldEta
		var tf Transform
		switch {
		case !isLeft && isOutboard:
			tf = outboardRight
		case !isLeft && !isOutboard:
			tf = inboardRight
		case isLeft && isOutboard:
			tf = outboardLeft
		default:
			tf = inboardLeft
		}

		np := p
		np.P0 = tf.ApplyPoint(p.P0)
		np.P1 = tf.ApplyPoint(p.P1)
		np.P2 = tf.ApplyPoint(p.P2)
		np.P3 = tf.ApplyPoint(p.P3)
		np.BoundA = tf.ApplyPoint(p.BoundA)
		np.BoundB = tf.ApplyPoint(p.BoundB)
		np.Collocation = tf.ApplyPoint(p.Collocation)
		np.HingeLine[0] = tf.ApplyPoint(p.HingeLine[0])
		np.HingeLine[1] = tf.ApplyPoint(p.HingeLine[1])

		nVec := tf.ApplyVector(p.Normal)
		if nVec.NormSq() > 1e-18 {
			np.Normal = nVec.Normalized()
		}
		cIn := np.P3.Sub(np.P0).Norm()
		cOut := np.P2.Sub(np.P1).Norm()
		np.Chord = 0.5 * (cIn + cOut)
		a1 := 0.5 * np.P1.Sub(np.P0).Cross(np.P2.Sub(np.P0)).Norm()
		a2 := 0.5 * np.P2.Sub(np.P0).Cross(np.P3.Sub(np.P0)).Norm()
		if a1+a2 > 1e-12 {
			np.Area = a1 + a2
		}

		bbox.Expand(np.P0)
		bbox.Expand(np.P1)
		bbox.Expand(np.P2)
		bbox.Expand(np.P3)
		cloned.Panels[i] = np
	}

	cur := computeVLMMetrics(cloned)
	cur.VLMMesh = cloned
	cur.BoundsCAD = bbox
	cur.ACShiftCAD = cur.AerodynamicCenterCAD.Sub(baseMetrics.AerodynamicCenterCAD)
	return cur, nil
}

func computeVLMMetrics(vm *mesh.VLMMesh) TransformedWingGeometry {
	type stripAccum struct {
		count     int
		eta       float64
		collocY   float64
		chordSum  float64
		areaSum   float64
		projSum   float64
		firstLE   math3d.Vec3
		lastTE    math3d.Vec3
		hasFirst  bool
	}

	minY, maxY := math.Inf(1), math.Inf(-1)
	var totalArea, projArea float64
	strips := make(map[int]*stripAccum)
	var stripOrder []int

	for idx, p := range vm.Panels {
		for _, corner := range [4]math3d.Vec3{p.P0, p.P1, p.P2, p.P3} {
			if corner.Y < minY {
				minY = corner.Y
			}
			if corner.Y > maxY {
				maxY = corner.Y
			}
		}
		totalArea += p.Area
		pProj := p.Area * math.Abs(p.Normal.Z)
		projArea += pProj

		key := p.SpanStripIdx
		if key == 0 {
			key = -(idx + 1)
		}
		st, ok := strips[key]
		if !ok {
			st = &stripAccum{
				eta:     p.SpanStation,
				collocY: p.Collocation.Y,
			}
			strips[key] = st
			stripOrder = append(stripOrder, key)
		}
		st.count++
		st.chordSum += p.Chord
		st.areaSum += p.Area
		st.projSum += pProj
		leMid := p.P0.Add(p.P1).Scale(0.5)
		teMid := p.P3.Add(p.P2).Scale(0.5)
		if !st.hasFirst {
			st.firstLE = leMid
			st.hasFirst = true
		}
		st.lastTE = teMid
	}

	var sumProjWeight, sumAreaChord float64
	var weightedAC math3d.Vec3
	var rootQC, tipQC math3d.Vec3
	minEta, maxEta := math.Inf(1), math.Inf(-1)

	for _, key := range stripOrder {
		st := strips[key]
		w := st.projSum
		if w < 1e-12 {
			w = 1e-6 * st.areaSum
		}
		stripChord := st.lastTE.Sub(st.firstLE).Norm()
		if stripChord <= 1e-12 {
			stripChord = st.chordSum
		}
		qc := st.firstLE.Lerp(st.lastTE, 0.25)

		sumProjWeight += w
		sumAreaChord += w * stripChord
		weightedAC = weightedAC.Add(qc.Scale(w))

		if st.collocY >= 0 {
			if st.eta < minEta {
				minEta = st.eta
				rootQC = qc
			}
			if st.eta > maxEta {
				maxEta = st.eta
				tipQC = qc
			}
		}
	}

	span := 0.0
	if maxY >= minY {
		span = maxY - minY
	}
	effProjArea := projArea
	if effProjArea <= 1e-9 {
		effProjArea = totalArea
	}
	ar := 0.0
	if effProjArea > 1e-9 {
		ar = (span * span) / effProjArea
	}
	mac := 0.0
	var ac math3d.Vec3
	if sumProjWeight > 1e-12 {
		mac = sumAreaChord / sumProjWeight
		ac = weightedAC.Scale(1.0 / sumProjWeight)
	}
	sweepDeg := 0.0
	dy := tipQC.Y - rootQC.Y
	if dy > 1e-6 {
		sweepDeg = radToDeg(math.Atan2(tipQC.X-rootQC.X, dy))
	}

	return TransformedWingGeometry{
		PanelCount:                    len(vm.Panels),
		ProjectedSpanM:                span,
		TotalSurfaceAreaM2:            totalArea,
		ProjectedPlanformAreaM2:       projArea,
		AspectRatio:                   ar,
		MAC:                           mac,
		AerodynamicCenterCAD:          ac,
		EffectiveQuarterChordSweepDeg: sweepDeg,
	}
}

// MechanismAssembly defines a coupled aircraft mechanism system combining an optional
// general KinematicChain, variable-sweep wing, folding wing, folding propellers,
// rigid mass bodies, and a lifting-surface WingSpec or prebuilt VLMMesh.
type MechanismAssembly struct {
	Chain        *KinematicChain     `json:"-"`
	Sweep        VariableSweepConfig `json:"sweep"`
	WingFold     WingFoldConfig      `json:"wing_fold"`
	FoldingProps []FoldingPropConfig `json:"folding_props,omitempty"`
	MassBodies   []RigidMassBody     `json:"mass_bodies"`
	WingSpec     *model.WingSpec     `json:"wing_spec,omitempty"`
	BaseVLMMesh  *mesh.VLMMesh       `json:"-"`
	VLMConfig    mesh.VLMConfig      `json:"-"`
}

// MechanismInputs specifies normalized actuation states in [0, 1] for sweep, wing fold,
// propeller fold, and optional per-joint chain coordinates.
type MechanismInputs struct {
	SweepNorm      float64               `json:"sweep_norm"`
	WingFoldNorm   float64               `json:"wing_fold_norm"`
	PropFoldNorm   float64               `json:"prop_fold_norm"`
	JointValues    map[string]JointValue `json:"joint_values,omitempty"`
}

// MechanismState holds the recomputed coupled mass, CG, 3x3 inertia tensor,
// stowage bounding box, folding-prop states, and transformed VLM wing geometry.
type MechanismState struct {
	SweepAngleDeg   float64                 `json:"sweep_angle_deg"`
	WingFoldDeg     float64                 `json:"wing_fold_deg"`
	TotalMassKg     float64                 `json:"total_mass_kg"`
	TotalCGCAD      math3d.Vec3             `json:"total_cg_cad"`
	TotalInertia    math3d.Mat3             `json:"total_inertia"`
	Stowage         StowageBox              `json:"stowage"`
	WingGeometry    TransformedWingGeometry `json:"wing_geometry"`
	HasWingGeometry bool                    `json:"has_wing_geometry"`
	PropStates      []FoldingPropState      `json:"prop_states,omitempty"`
	JointPoses      map[string]JointPose    `json:"joint_poses,omitempty"`
}

// EvaluateMechanismState recomputes total mass, 3D CG, parallel-axis rotated 3D inertia
// tensor, transport stowage bounding box, folding propeller geometry, and transformed
// VLM lifting-surface metrics for the requested kinematic actuation state.
func EvaluateMechanismState(asm MechanismAssembly, in MechanismInputs) (MechanismState, error) {
	if !isFinite(in.SweepNorm) || !isFinite(in.WingFoldNorm) || !isFinite(in.PropFoldNorm) {
		return MechanismState{}, errors.New("kinematics: non-finite mechanism normalized inputs")
	}

	var jointPoses map[string]JointPose
	if asm.Chain != nil {
		var err error
		jointPoses, err = asm.Chain.Evaluate(in.JointValues)
		if err != nil {
			return MechanismState{}, err
		}
	}

	// Build base VLM mesh if WingSpec is provided and BaseVLMMesh is nil.
	baseVLM := asm.BaseVLMMesh
	wingCfgFold := asm.WingFold
	if baseVLM == nil && asm.WingSpec != nil {
		ew, err := component.EvaluateWing(*asm.WingSpec, 24)
		if err != nil {
			return MechanismState{}, fmt.Errorf("kinematics: evaluate wing: %w", err)
		}
		baseVLM = mesh.BuildVLMMesh([]*component.EvaluatedWing{ew}, asm.VLMConfig)
		// Auto-populate wing-fold hinge origin on right wing quarter-chord if unset.
		if wingCfgFold.Enabled && wingCfgFold.HingeOriginRightCAD.NormSq() < 1e-12 && len(ew.Stations) >= 2 {
			root := ew.Stations[0]
			tip := ew.Stations[len(ew.Stations)-1]
			eta := clampFinite(wingCfgFold.FoldSpanEta, 0.05, 0.95)
			le := root.LE.Lerp(tip.LE, eta)
			te := root.TE.Lerp(tip.TE, eta)
			wingCfgFold.HingeOriginRightCAD = le.Lerp(te, 0.25)
		}
	}

	sweepDeg, inRight, inLeft, err := asm.Sweep.TransformsAt(in.SweepNorm)
	if err != nil {
		return MechanismState{}, err
	}
	foldDeg, foldLocalR, foldLocalL, err := wingCfgFold.LocalTransformsAt(in.WingFoldNorm)
	if err != nil {
		return MechanismState{}, err
	}
	// Outboard wing is child of inboard swept wing: T_outboard = T_inboard * T_fold_local.
	outRight := inRight.Compose(foldLocalR)
	outLeft := inLeft.Compose(foldLocalL)

	bbox := math3d.EmptyBBox3()
	transformedBodies := make([]TransformedMassBody, 0, len(asm.MassBodies)+len(asm.FoldingProps))

	for _, mb := range asm.MassBodies {
		pose := IdentityTransform()
		switch mb.Binding {
		case BindFixedAirframe, "":
			pose = IdentityTransform()
		case BindWingInboardRight:
			pose = inRight
		case BindWingInboardLeft:
			pose = inLeft
		case BindWingOutboardRight:
			pose = outRight
		case BindWingOutboardLeft:
			pose = outLeft
		case BindJointID:
			jp, ok := jointPoses[mb.JointID]
			if !ok {
				return MechanismState{}, fmt.Errorf("kinematics: mass body %q references unknown joint %q", mb.ID, mb.JointID)
			}
			pose = jp.World
		default:
			return MechanismState{}, fmt.Errorf("kinematics: unsupported binding %q on mass body %q", mb.Binding, mb.ID)
		}

		worldCG := pose.ApplyPoint(mb.LocalCG)
		bbox.Expand(worldCG)
		for _, pt := range mb.EnvelopePoints {
			if !pt.IsFinite() {
				return MechanismState{}, fmt.Errorf("kinematics: non-finite envelope point on body %q", mb.ID)
			}
			bbox.Expand(pose.ApplyPoint(pt))
		}
		transformedBodies = append(transformedBodies, TransformedMassBody{
			ID:           mb.ID,
			MassKg:       mb.MassKg,
			WorldPose:    pose,
			WorldCG:      worldCG,
			LocalInertia: mb.LocalInertia,
		})
	}

	propStates := make([]FoldingPropState, 0, len(asm.FoldingProps))
	for _, fp := range asm.FoldingProps {
		ps, err := EvaluateFoldingProp(fp, in.PropFoldNorm)
		if err != nil {
			return MechanismState{}, err
		}
		propStates = append(propStates, ps)
		bbox = bbox.Union(ps.BoundsCAD)
		transformedBodies = append(transformedBodies, TransformedMassBody{
			ID:           fp.ID,
			MassKg:       ps.TotalMassKg,
			WorldPose:    IdentityTransform(),
			WorldCG:      ps.CGCAD,
			LocalInertia: ps.InertiaAboutCG,
		})
	}

	if len(transformedBodies) == 0 {
		return MechanismState{}, errors.New("kinematics: mechanism assembly has zero mass bodies")
	}
	totalMass, totalCG, totalInertia, err := ComposeInertiaTensor(transformedBodies)
	if err != nil {
		return MechanismState{}, err
	}

	var wingGeom TransformedWingGeometry
	hasWing := false
	if baseVLM != nil && len(baseVLM.Panels) > 0 {
		wingGeom, err = TransformVLMMesh(
			baseVLM,
			inRight, inLeft,
			outRight, outLeft,
			wingCfgFold.Enabled,
			wingCfgFold.FoldSpanEta,
		)
		if err != nil {
			return MechanismState{}, err
		}
		hasWing = true
		bbox = bbox.Union(wingGeom.BoundsCAD)
	}

	return MechanismState{
		SweepAngleDeg:   sweepDeg,
		WingFoldDeg:     foldDeg,
		TotalMassKg:     totalMass,
		TotalCGCAD:      totalCG,
		TotalInertia:    totalInertia,
		Stowage:         stowageFromBBox(bbox),
		WingGeometry:    wingGeom,
		HasWingGeometry: hasWing,
		PropStates:      propStates,
		JointPoses:      jointPoses,
	}, nil
}
