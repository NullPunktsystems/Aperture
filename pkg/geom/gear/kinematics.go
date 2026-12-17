package gear

import (
	"fmt"
	"math"

	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// AssemblyPose describes the exact 3D kinematics of a single landing-gear assembly
// at a given deployment fraction (0 = retracted, 1 = deployed) and oleo compression.
type AssemblyPose struct {
	ID              string
	Role            AssemblyRole
	DeployFrac      float64
	OleoStrokeM     float64
	RetractAngleRad float64
	HingeOriginCAD  math3d.Vec3
	HingeAxis       math3d.Vec3
	Rotation        math3d.Mat3
	CylinderEndCAD  math3d.Vec3   // Bottom of outer oleo cylinder
	StrutTipCAD     math3d.Vec3   // Bottom of telescoping inner piston
	AxleCenterCAD   math3d.Vec3   // Primary axle / bogie pivot (includes caster trail)
	WheelAxleAxis   math3d.Vec3   // Unit spin axis of wheel(s)
	WheelFwdAxis    math3d.Vec3   // Unit longitudinal wheel-plane forward/aft axis (+X when deployed)
	WheelCentersCAD []math3d.Vec3 // 3D center of each tire on single/bogie truck
	SkidFwdAttach   math3d.Vec3
	SkidAftAttach   math3d.Vec3
	SkidRunnerStart math3d.Vec3
	SkidRunnerEnd   math3d.Vec3
	SkidTipCAD      math3d.Vec3
	GroundContact   math3d.Vec3 // Lowest ground-contact point in CAD frame
	AssemblyCGCAD   math3d.Vec3 // Assembly 3D center of mass in CAD frame
	AssemblyMassKg  float64
	InertiaAboutCG  math3d.Mat3 // 3x3 assembly inertia tensor about AssemblyCGCAD (kg*m^2)
}

// KinematicsState holds evaluated poses and total gear mass/CG/inertia at deployFrac.
type KinematicsState struct {
	DeployFrac     float64
	Poses          []AssemblyPose
	TotalMassKg    float64
	GearCGCAD      math3d.Vec3
	InertiaAboutCG math3d.Mat3
}

// RetractionMassShift summarizes the exact 3D CG and inertia-tensor delta between
// deployed (u = 1) and retracted (u = 0) landing-gear states, both standalone and
// coupled with the airframe dry mass/CG/inertia.
type RetractionMassShift struct {
	GearMassKg            float64     `json:"gear_mass_kg"`
	DeployedGearCGCAD     math3d.Vec3 `json:"deployed_gear_cg_cad"`
	RetractedGearCGCAD    math3d.Vec3 `json:"retracted_gear_cg_cad"`
	GearCGDeltaCAD        math3d.Vec3 `json:"gear_cg_delta_cad"` // Retracted - Deployed
	CoupledTotalMassKg    float64     `json:"coupled_total_mass_kg"`
	DeployedCoupledCGCAD  math3d.Vec3 `json:"deployed_coupled_cg_cad"`
	RetractedCoupledCGCAD math3d.Vec3 `json:"retracted_coupled_cg_cad"`
	CoupledCGDeltaCAD     math3d.Vec3 `json:"coupled_cg_delta_cad"` // Retracted - Deployed
	DeployedInertiaCG     math3d.Mat3 `json:"deployed_inertia_cg"`
	RetractedInertiaCG    math3d.Mat3 `json:"retracted_inertia_cg"`
	InertiaDeltaCG        math3d.Mat3 `json:"inertia_delta_cg"` // Retracted - Deployed
}

// AssemblyBayCheck records retracted stowage containment for one assembly with a BayEnvelope.
type AssemblyBayCheck struct {
	AssemblyID          string       `json:"assembly_id"`
	BayName             string       `json:"bay_name"`
	Contained           bool         `json:"contained"`
	BayClearanceMarginM float64      `json:"bay_clearance_margin_m"`
	RetractedBounds     math3d.BBox3 `json:"retracted_bounds"`
	BayBounds           math3d.BBox3 `json:"bay_bounds"`
}

// BayStowageReport aggregates retracted wheel-bay containment results across all bays.
type BayStowageReport struct {
	AllContained       bool               `json:"all_contained"`
	MinClearanceMargin float64            `json:"min_clearance_margin_m"`
	Checks             []AssemblyBayCheck `json:"checks"`
}

// ResolveHingeAxis returns the unit 3D hinge axis in CAD coordinates (+X aft, +Y right, +Z up)
// such that a positive right-hand rotation by Retraction.MaxAngleDeg swings the downward (-Z)
// gear leg into its retracted direction (Forward -X, Aft +X, Inboard toward Y=0, Outboard away from Y=0).
func ResolveHingeAxis(a AssemblyConfig) math3d.Vec3 {
	isPort := a.AttachCAD.Y < -1e-6 ||
		a.Role == RoleLeftMain || a.Role == RoleFwdLeft || a.Role == RoleRearLeft || a.Role == RoleLeftSkid

	switch a.Retraction.Direction {
	case RetractForward:
		// (+Y) x (-Z) = (-X) forward
		return math3d.Vec3{X: 0, Y: 1, Z: 0}
	case RetractAft:
		// (-Y) x (-Z) = (+X) aft
		return math3d.Vec3{X: 0, Y: -1, Z: 0}
	case RetractInboard:
		if isPort {
			// (+X) x (-Z) = (+Y) toward centerline from Y < 0
			return math3d.Vec3{X: 1, Y: 0, Z: 0}
		}
		// (-X) x (-Z) = (-Y) toward centerline from Y >= 0
		return math3d.Vec3{X: -1, Y: 0, Z: 0}
	case RetractOutboard:
		if isPort {
			// (-X) x (-Z) = (-Y) outboard from Y < 0
			return math3d.Vec3{X: -1, Y: 0, Z: 0}
		}
		// (+X) x (-Z) = (+Y) outboard from Y >= 0
		return math3d.Vec3{X: 1, Y: 0, Z: 0}
	case RetractCustomAxis:
		n := a.Retraction.CustomHingeAxis.Normalized()
		if n.NormSq() > 0 {
			return n
		}
		return math3d.Vec3{X: 0, Y: 1, Z: 0}
	default:
		return math3d.Vec3{X: 0, Y: 1, Z: 0}
	}
}

func rodriguesMat3(axis math3d.Vec3, angleRad float64) math3d.Mat3 {
	k := axis.Normalized()
	if k.NormSq() == 0 || math.Abs(angleRad) < 1e-15 {
		return math3d.Identity3()
	}
	sinA, cosA := math.Sincos(angleRad)
	oneMinusCos := 1.0 - cosA
	kkT := outerVec3(k, k)
	return math3d.Identity3().Scale(cosA).
		Add(kkT.Scale(oneMinusCos)).
		Add(math3d.Skew(k).Scale(sinA))
}

func outerVec3(a, b math3d.Vec3) math3d.Mat3 {
	return math3d.Mat3{
		a.X * b.X, a.X * b.Y, a.X * b.Z,
		a.Y * b.X, a.Y * b.Y, a.Y * b.Z,
		a.Z * b.X, a.Z * b.Y, a.Z * b.Z,
	}
}

func parallelAxisShift(inertiaAtC math3d.Mat3, massKg float64, d math3d.Vec3) math3d.Mat3 {
	if massKg <= 0 {
		return inertiaAtC
	}
	dSq := d.Dot(d)
	shift := math3d.Identity3().Scale(dSq).Add(outerVec3(d, d).Scale(-1.0)).Scale(massKg)
	return inertiaAtC.Add(shift)
}

func estimateAssemblyMassKg(a AssemblyConfig) float64 {
	if a.MassKg > 0 {
		return a.MassKg
	}
	if a.Skid != nil {
		return 14.0 + 18.0*a.Skid.RunnerLengthM*a.Skid.RunnerRadiusM
	}
	nW := max(1, a.Wheel.Bogie.WheelsPerAxle) * max(1, a.Wheel.Bogie.TandemAxles)
	strutVol := math.Pi * 0.25 * a.StrutDiameterM * a.StrutDiameterM * a.UncompressedLengthM
	tireVol := float64(nW) * 0.65 * math.Pi * 0.25 * a.Wheel.TireDiameterM * a.Wheel.TireDiameterM * a.Wheel.TireWidthM
	return math.Max(3.0, 2400.0*strutVol+480.0*tireVol)
}

// EvaluateKinematics evaluates the 3D poses, centroids, and 3x3 inertia tensors of
// all assemblies in cfg at deployFrac in [0, 1] and oleoCompressionFrac in [0, 1]
// (where 0 = uncompressed airborne length, 1 = StaticStrokeM when staticMode is true
// or MaxStrokeM when staticMode is false).
func EvaluateKinematics(cfg GearSystemConfig, deployFrac, oleoStrokeFrac float64, useMaxStroke bool) (*KinematicsState, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if !isFinite(deployFrac) || deployFrac < 0 || deployFrac > 1 {
		return nil, fmt.Errorf("%w: deployFrac (%.4f) must be in [0, 1]", ErrInvalidGearConfig, deployFrac)
	}
	if !isFinite(oleoStrokeFrac) || oleoStrokeFrac < 0 || oleoStrokeFrac > 1 {
		return nil, fmt.Errorf("%w: oleoStrokeFrac (%.4f) must be in [0, 1]", ErrInvalidGearConfig, oleoStrokeFrac)
	}

	poses := make([]AssemblyPose, len(cfg.Assemblies))
	var totalMass float64
	var weightedCG math3d.Vec3

	for i, a := range cfg.Assemblies {
		refStroke := a.StaticStrokeM
		if useMaxStroke {
			refStroke = a.MaxStrokeM
		}
		// Airborne / retracting gear carries zero ground weight so oleo extends cleanly.
		stroke := refStroke * oleoStrokeFrac * deployFrac
		pose := evalSingleAssemblyPose(a, deployFrac, stroke)
		poses[i] = pose
		totalMass += pose.AssemblyMassKg
		weightedCG = weightedCG.Add(pose.AssemblyCGCAD.Scale(pose.AssemblyMassKg))
	}

	var sysCG math3d.Vec3
	if totalMass > 0 {
		sysCG = weightedCG.Scale(1.0 / totalMass)
	}

	var sysInertia math3d.Mat3
	for _, p := range poses {
		d := p.AssemblyCGCAD.Sub(sysCG)
		sysInertia = sysInertia.Add(parallelAxisShift(p.InertiaAboutCG, p.AssemblyMassKg, d))
	}

	return &KinematicsState{
		DeployFrac:     deployFrac,
		Poses:          poses,
		TotalMassKg:    totalMass,
		GearCGCAD:      sysCG,
		InertiaAboutCG: sysInertia,
	}, nil
}

func evalSingleAssemblyPose(a AssemblyConfig, deployFrac, strokeM float64) AssemblyPose {
	axis := ResolveHingeAxis(a)
	var retractRad float64
	if a.Retraction.Direction != "" && a.Retraction.Direction != RetractFixed {
		retractRad = (1.0 - deployFrac) * a.Retraction.MaxAngleDeg * math.Pi / 180.0
	}
	rot := rodriguesMat3(axis, retractRad)

	// Deployed strut direction from rake (X-Z) and splay (Y-Z away from centerline).
	rakeRad := a.RakeDeg * math.Pi / 180.0
	splaySign := 1.0
	if a.AttachCAD.Y < -1e-6 || a.Role == RoleLeftMain || a.Role == RoleFwdLeft || a.Role == RoleRearLeft || a.Role == RoleLeftSkid {
		splaySign = -1.0
	} else if math.Abs(a.AttachCAD.Y) <= 1e-6 && (a.Role == RoleNose || a.Role == RoleTail) {
		splaySign = 0.0
	}
	splayRad := splaySign * a.SplayDeg * math.Pi / 180.0

	dirLocal := math3d.Vec3{
		X: math.Sin(rakeRad) * math.Cos(splayRad),
		Y: math.Sin(splayRad),
		Z: -math.Cos(rakeRad) * math.Cos(splayRad),
	}.Normalized()

	effLen := math.Max(0.02, a.UncompressedLengthM-strokeM)
	cylLen := 0.58 * a.UncompressedLengthM
	if cylLen > effLen*0.85 {
		cylLen = effLen * 0.85
	}

	cylEndLocal := dirLocal.Scale(cylLen)
	tipLocal := dirLocal.Scale(effLen)
	axleLocal := tipLocal.Add(math3d.Vec3{X: a.TrailM, Y: 0, Z: 0})

	origin := a.AttachCAD
	cylEnd := origin.Add(rot.MulVec(cylEndLocal))
	tip := origin.Add(rot.MulVec(tipLocal))
	axleCenter := origin.Add(rot.MulVec(axleLocal))

	wheelAxle := rot.MulVec(math3d.Vec3{X: 0, Y: 1, Z: 0}).Normalized()
	wheelFwd := rot.MulVec(math3d.Vec3{X: 1, Y: 0, Z: 0}).Normalized()

	massKg := estimateAssemblyMassKg(a)
	pose := AssemblyPose{
		ID:              a.ID,
		Role:            a.Role,
		DeployFrac:      deployFrac,
		OleoStrokeM:     strokeM,
		RetractAngleRad: retractRad,
		HingeOriginCAD:  origin,
		HingeAxis:       axis,
		Rotation:        rot,
		CylinderEndCAD:  cylEnd,
		StrutTipCAD:     tip,
		AxleCenterCAD:   axleCenter,
		WheelAxleAxis:   wheelAxle,
		WheelFwdAxis:    wheelFwd,
		AssemblyMassKg:  massKg,
	}

	if a.Skid != nil {
		sk := a.Skid
		fwdAttach := origin.Add(math3d.Vec3{X: sk.FwdStrutOffsetXM})
		aftAttach := origin.Add(math3d.Vec3{X: sk.AftStrutOffsetXM})
		runnerCenter := origin.Add(rot.MulVec(tipLocal))
		halfRun := 0.5 * sk.RunnerLengthM
		rStart := runnerCenter.Add(wheelFwd.Scale(-halfRun))
		rEnd := runnerCenter.Add(wheelFwd.Scale(halfRun))
		upVec := rot.MulVec(math3d.Vec3{X: 0, Y: 0, Z: 1})
		rTip := rStart.Add(wheelFwd.Scale(-sk.TipTurnUpLengthM)).Add(upVec.Scale(sk.TipTurnUpHeightM))

		pose.SkidFwdAttach = fwdAttach
		pose.SkidAftAttach = aftAttach
		pose.SkidRunnerStart = rStart
		pose.SkidRunnerEnd = rEnd
		pose.SkidTipCAD = rTip
		pose.GroundContact = runnerCenter.Add(upVec.Scale(-sk.RunnerRadiusM))

		// Sub-mass inertia: cross-tubes (35%) + longitudinal runner (65%).
		mStrut := 0.35 * massKg
		mRun := 0.65 * massKg
		cgStrut := origin.Lerp(runnerCenter, 0.5)
		cgRun := runnerCenter
		pose.AssemblyCGCAD = cgStrut.Scale(0.35).Add(cgRun.Scale(0.65))

		iStrutLocal := rodInertiaLocalZ(mStrut, effLen, 0.5*a.StrutDiameterM)
		iRunLocal := rodInertiaLocalX(mRun, sk.RunnerLengthM, sk.RunnerRadiusM)
		iStrutWorld := rot.Mul(iStrutLocal).Mul(rot.Transpose())
		iRunWorld := rot.Mul(iRunLocal).Mul(rot.Transpose())
		pose.InertiaAboutCG = parallelAxisShift(iStrutWorld, mStrut, cgStrut.Sub(pose.AssemblyCGCAD)).
			Add(parallelAxisShift(iRunWorld, mRun, cgRun.Sub(pose.AssemblyCGCAD)))
		return pose
	}

	// Wheel centers across bogie truck.
	nPerAxle := max(1, a.Wheel.Bogie.WheelsPerAxle)
	nAxles := max(1, a.Wheel.Bogie.TandemAxles)
	trackSp := a.Wheel.Bogie.TrackSpacingM
	if nPerAxle > 1 && trackSp <= 0 {
		trackSp = 1.35 * a.Wheel.TireWidthM
	}
	tandemSp := a.Wheel.Bogie.TandemSpacingM
	if nAxles > 1 && tandemSp <= 0 {
		tandemSp = 1.18 * a.Wheel.TireDiameterM
	}

	centers := make([]math3d.Vec3, 0, nPerAxle*nAxles)
	lowestZ := math.Inf(1)
	var lowestContact math3d.Vec3
	rTire := 0.5 * a.Wheel.TireDiameterM
	upWorld := rot.MulVec(math3d.Vec3{X: 0, Y: 0, Z: 1}).Normalized()

	for ia := 0; ia < nAxles; ia++ {
		dx := (float64(ia) - 0.5*float64(nAxles-1)) * tandemSp
		for iw := 0; iw < nPerAxle; iw++ {
			dy := (float64(iw) - 0.5*float64(nPerAxle-1)) * trackSp
			wc := axleCenter.Add(wheelFwd.Scale(dx)).Add(wheelAxle.Scale(dy))
			centers = append(centers, wc)
			// Lowest tire point along -Z (projected onto wheel plane).
			radialDown := math3d.Vec3{X: 0, Y: 0, Z: -1}
			inPlane := radialDown.Sub(wheelAxle.Scale(radialDown.Dot(wheelAxle)))
			var contact math3d.Vec3
			if inPlane.NormSq() > 1e-9 {
				contact = wc.Add(inPlane.Normalized().Scale(rTire))
			} else {
				contact = wc.Add(upWorld.Scale(-rTire))
			}
			if contact.Z < lowestZ {
				lowestZ = contact.Z
				lowestContact = contact
			}
		}
	}
	pose.WheelCentersCAD = centers
	pose.GroundContact = lowestContact

	// Sub-mass split: upper/lower strut (42%) + wheel/tire/brake assembly (58%).
	mStrut := 0.42 * massKg
	mWheelTotal := 0.58 * massKg
	cgStrut := origin.Lerp(tip, 0.48)
	cgWheels := axleCenter
	asmCG := cgStrut.Scale(0.42).Add(cgWheels.Scale(0.58))
	pose.AssemblyCGCAD = asmCG

	iStrutLocal := rodInertiaLocalZ(mStrut, effLen, 0.5*a.StrutDiameterM)
	iStrutWorld := rot.Mul(iStrutLocal).Mul(rot.Transpose())
	inertia := parallelAxisShift(iStrutWorld, mStrut, cgStrut.Sub(asmCG))

	mPerWheel := mWheelTotal / float64(len(centers))
	iOneWheelLocal := cylinderInertiaLocalY(mPerWheel, rTire, a.Wheel.TireWidthM)
	iOneWheelWorld := rot.Mul(iOneWheelLocal).Mul(rot.Transpose())
	for _, wc := range centers {
		inertia = inertia.Add(parallelAxisShift(iOneWheelWorld, mPerWheel, wc.Sub(asmCG)))
	}
	pose.InertiaAboutCG = inertia
	return pose
}

func rodInertiaLocalZ(m, length, radius float64) math3d.Mat3 {
	ixx := m * (3.0*radius*radius + length*length) / 12.0
	izz := 0.5 * m * radius * radius
	return math3d.Mat3{
		ixx, 0, 0,
		0, ixx, 0,
		0, 0, izz,
	}
}

func rodInertiaLocalX(m, length, radius float64) math3d.Mat3 {
	ixx := 0.5 * m * radius * radius
	iyy := m * (3.0*radius*radius + length*length) / 12.0
	return math3d.Mat3{
		ixx, 0, 0,
		0, iyy, 0,
		0, 0, iyy,
	}
}

func cylinderInertiaLocalY(m, radius, width float64) math3d.Mat3 {
	iyy := 0.5 * m * radius * radius
	ixx := m * (3.0*radius*radius + width*width) / 12.0
	return math3d.Mat3{
		ixx, 0, 0,
		0, iyy, 0,
		0, 0, ixx,
	}
}

// ComputeRetractionMassShift evaluates the exact 3D CG and 3x3 inertia-tensor shift
// between deployed (deployFrac = 1) and retracted (deployFrac = 0) gear positions,
// coupling them with the supplied airframe dry mass, CG, and inertia tensor.
func ComputeRetractionMassShift(
	cfg GearSystemConfig,
	airframeDryMassKg float64,
	airframeDryCGCAD math3d.Vec3,
	airframeDryInertia math3d.Mat3,
) (*RetractionMassShift, error) {
	if !isFinite(airframeDryMassKg) || airframeDryMassKg < 0 {
		return nil, fmt.Errorf("%w: airframeDryMassKg (%.3f) must be finite and >= 0", ErrInvalidGearConfig, airframeDryMassKg)
	}
	if !isFiniteVec3(airframeDryCGCAD) || !isFiniteMat3(airframeDryInertia) {
		return nil, fmt.Errorf("%w: non-finite airframe CG or inertia tensor", ErrInvalidGearConfig)
	}

	deployed, err := EvaluateKinematics(cfg, 1.0, 0.0, false)
	if err != nil {
		return nil, err
	}
	retracted, err := EvaluateKinematics(cfg, 0.0, 0.0, false)
	if err != nil {
		return nil, err
	}

	couple := func(ks *KinematicsState) (float64, math3d.Vec3, math3d.Mat3) {
		totM := airframeDryMassKg + ks.TotalMassKg
		if totM <= 0 {
			return 0, math3d.Vec3{}, math3d.Mat3{}
		}
		cg := airframeDryCGCAD.Scale(airframeDryMassKg).
			Add(ks.GearCGCAD.Scale(ks.TotalMassKg)).
			Scale(1.0 / totM)
		iAir := parallelAxisShift(airframeDryInertia, airframeDryMassKg, airframeDryCGCAD.Sub(cg))
		iGear := parallelAxisShift(ks.InertiaAboutCG, ks.TotalMassKg, ks.GearCGCAD.Sub(cg))
		return totM, cg, iAir.Add(iGear)
	}

	totM, depCG, depI := couple(deployed)
	_, retCG, retI := couple(retracted)

	return &RetractionMassShift{
		GearMassKg:            deployed.TotalMassKg,
		DeployedGearCGCAD:     deployed.GearCGCAD,
		RetractedGearCGCAD:    retracted.GearCGCAD,
		GearCGDeltaCAD:        retracted.GearCGCAD.Sub(deployed.GearCGCAD),
		CoupledTotalMassKg:    totM,
		DeployedCoupledCGCAD:  depCG,
		RetractedCoupledCGCAD: retCG,
		CoupledCGDeltaCAD:     retCG.Sub(depCG),
		DeployedInertiaCG:     depI,
		RetractedInertiaCG:    retI,
		InertiaDeltaCG:        retI.Add(depI.Scale(-1.0)),
	}, nil
}

// EvaluateBayStowage builds the retracted 3D mesh of every assembly with a configured
// BayEnvelope and verifies full containment and wall-clearance margins.
func EvaluateBayStowage(cfg GearSystemConfig) (*BayStowageReport, error) {
	ks, err := EvaluateKinematics(cfg, 0.0, 0.0, false)
	if err != nil {
		return nil, err
	}

	rep := &BayStowageReport{
		AllContained:       true,
		MinClearanceMargin: math.Inf(1),
	}

	for i, a := range cfg.Assemblies {
		if a.Bay == nil {
			continue
		}
		asmMesh := buildSingleAssemblyMesh(cfg.ComponentID, a, ks.Poses[i], false)
		retBB := asmMesh.ComputeBBox()
		bayBB := a.Bay.Bounds

		margins := [6]float64{
			retBB.Min.X - bayBB.Min.X,
			bayBB.Max.X - retBB.Max.X,
			retBB.Min.Y - bayBB.Min.Y,
			bayBB.Max.Y - retBB.Max.Y,
			retBB.Min.Z - bayBB.Min.Z,
			bayBB.Max.Z - retBB.Max.Z,
		}
		minRaw := margins[0]
		for _, m := range margins[1:] {
			if m < minRaw {
				minRaw = m
			}
		}
		margin := minRaw - a.Bay.MinWallClearanceM
		contained := margin >= 0
		if !contained {
			rep.AllContained = false
		}
		if margin < rep.MinClearanceMargin {
			rep.MinClearanceMargin = margin
		}
		rep.Checks = append(rep.Checks, AssemblyBayCheck{
			AssemblyID:          a.ID,
			BayName:             a.Bay.Name,
			Contained:           contained,
			BayClearanceMarginM: margin,
			RetractedBounds:     retBB,
			BayBounds:           bayBB,
		})
	}
	if math.IsInf(rep.MinClearanceMargin, 1) {
		rep.MinClearanceMargin = 0
	}
	return rep, nil
}
