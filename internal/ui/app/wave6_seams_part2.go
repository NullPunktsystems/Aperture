package app

import (
	"context"
	"errors"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/aero/acoustics"
	"github.com/NullPunktsystems/Aperture/pkg/aero/geombridge"
	"github.com/NullPunktsystems/Aperture/pkg/aero/groundeffect"
	"github.com/NullPunktsystems/Aperture/pkg/aero/propulsion_drag"
	flightfcs "github.com/NullPunktsystems/Aperture/pkg/flight/fcs"
	"github.com/NullPunktsystems/Aperture/pkg/flight/oei"
	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/geom/controlmesh"
	"github.com/NullPunktsystems/Aperture/pkg/geom/fov"
	"github.com/NullPunktsystems/Aperture/pkg/geom/gear"
	"github.com/NullPunktsystems/Aperture/pkg/geom/intake"
	geomkin "github.com/NullPunktsystems/Aperture/pkg/geom/kinematics"
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Aperture/pkg/geom/tanks"
	"github.com/NullPunktsystems/Aperture/pkg/mass"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/prop/ducted"
	"github.com/NullPunktsystems/Aperture/pkg/structures/composites"
	"github.com/NullPunktsystems/Gongjang-core/pkg/app/async"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func clampWave6(v, lo, hi float64) float64 {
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

func primaryWingSpecForWave6(m *model.AircraftModel) model.WingSpec {
	if m != nil {
		for _, ws := range m.Geometry.Wings {
			if ws.Role == "main_wing" || ws.Role == "wing" {
				return ws
			}
		}
		if len(m.Geometry.Wings) > 0 {
			return m.Geometry.Wings[0]
		}
	}
	return model.WingSpec{
		ID:        "main_wing",
		Name:      "Main Wing",
		Role:      "main_wing",
		Symmetric: true,
		OriginCAD: math3d.Vec3{X: 2.2, Y: 0, Z: 0.1},
		Sections: []model.WingSection{
			{SpanY: 0.0, Chord: 1.8},
			{SpanY: 5.5, Chord: 1.1},
		},
	}
}

func primaryFuselageSpecForWave6(m *model.AircraftModel) model.FuselageSpec {
	if m != nil {
		for _, fs := range m.Geometry.Fuselages {
			if !fs.IsCanopy() && len(fs.Sections) >= 2 {
				return fs
			}
		}
	}
	return model.FuselageSpec{
		ID:   "fuselage_main",
		Name: "Primary Fuselage",
		Role: "fuselage",
		Sections: []model.FuselageSection{
			{StationX: 0.0, Width: 0.35, Height: 0.35, Shape: "ellipse"},
			{StationX: 2.5, Width: 1.40, Height: 1.45, Shape: "ellipse"},
			{StationX: 5.5, Width: 1.35, Height: 1.40, Shape: "ellipse"},
			{StationX: 8.5, Width: 0.45, Height: 0.45, Shape: "ellipse"},
		},
	}
}

func evaluateWave6ControlClearance(
	m *model.AircraftModel,
	flapDeg, fowlerExtFrac float64,
	mixOut flightfcs.MixerOutput,
) (controlmesh.ClearanceReport, error) {
	ws := primaryWingSpecForWave6(m)
	ew, err := component.EvaluateWing(ws, 25)
	if err != nil {
		return controlmesh.ClearanceReport{}, err
	}
	var bodies []controlmesh.ColliderBody

	depDeg := clampWave6(flapDeg, -5, 45)
	flaps, err := controlmesh.BuildWingControlPair(ew, controlmesh.ControlSurfaceSpec3D{
		ID:                   "te_flap",
		Name:                 "Fowler Flap",
		Kind:                 controlmesh.SurfaceFlap,
		EtaIn:                0.15,
		EtaOut:               0.58,
		ChordRatio:           0.28,
		DeflectionDeg:        depDeg,
		FowlerExtensionRatio: clampWave6(fowlerExtFrac, 0, 0.35),
	}, depDeg, depDeg, 201)
	if err != nil {
		return controlmesh.ClearanceReport{}, err
	}
	for _, ds := range flaps {
		bodies = append(bodies, controlmesh.ColliderFromSurface(ds))
	}

	ailR, err := controlmesh.BuildWingControlSurface(ew, controlmesh.ControlSurfaceSpec3D{
		ID:            "aileron_r",
		Name:          "Right Aileron",
		Kind:          controlmesh.SurfaceAileron,
		Side:          controlmesh.SideRight,
		EtaIn:         0.64,
		EtaOut:        0.94,
		ChordRatio:    0.24,
		DeflectionDeg: clampWave6(mixOut.RightAileronDeg, -30, 30),
	}, 203)
	if err != nil {
		return controlmesh.ClearanceReport{}, err
	}
	bodies = append(bodies, controlmesh.ColliderFromSurface(ailR))

	fs := primaryFuselageSpecForWave6(m)
	if ef, fErr := component.EvaluateFuselage(fs, 24); fErr == nil && ef != nil {
		if fMesh := mesh.BuildFuselageMesh(ef, 100, 1); fMesh != nil && len(fMesh.Vertices) > 0 {
			bodies = append(bodies, controlmesh.ColliderFromOMLMesh(fs.ID, fs.Name, fMesh))
		}
	}

	return controlmesh.DetectClearanceCollisions(bodies, controlmesh.ClearanceOptions{})
}

func evaluateWave6KinematicsAndDucted(
	m *model.AircraftModel,
	sched flightfcs.PhaseSchedule,
	cmd flightfcs.CommandVector,
	airframeMassKg float64,
) (geomkin.MechanismState, geomkin.MechanismState, geomkin.PropulsorWrench, ducted.DuctedFanResult, ducted.CoaxialResult, error) {
	ws := primaryWingSpecForWave6(m)
	sweepMin, sweepMax := 15.0, 42.0
	sweepNorm := clampWave6((sched.WingSweepDeg-sweepMin)/(sweepMax-sweepMin), 0, 1)
	if airframeMassKg <= 0 {
		airframeMassKg = 946.0
	}
	massScale := airframeMassKg / 946.0
	bRef := 11.0
	if m != nil && m.Ref.BRef > 0.2 {
		bRef = m.Ref.BRef
	}
	gScale := clampWave6(bRef/11.0, 0.08, 10.0)
	mkBody := func(id string, bind geomkin.WingRegionBinding, refMass, x, y, z, lx, ly, lz float64) geomkin.RigidMassBody {
		bm := math.Max(1e-3, refMass*massScale)
		return geomkin.RigidMassBody{
			ID:           id,
			Binding:      bind,
			MassKg:       bm,
			LocalCG:      math3d.Vec3{X: ws.OriginCAD.X + (x-2.5)*gScale, Y: y * gScale, Z: ws.OriginCAD.Z + z*gScale},
			LocalInertia: geomkin.BoxLocalInertia(bm, lx*gScale, ly*gScale, lz*gScale),
		}
	}

	asm := geomkin.MechanismAssembly{
		Sweep: geomkin.VariableSweepConfig{
			Enabled:       true,
			Symmetric:     true,
			SweepMinDeg:   sweepMin,
			SweepMaxDeg:   sweepMax,
			RestSweepDeg:  sweepMin,
			PivotRightCAD: math3d.Vec3{X: ws.OriginCAD.X + 0.5*gScale, Y: 0.65 * gScale, Z: ws.OriginCAD.Z},
		},
		WingFold: geomkin.WingFoldConfig{
			Enabled:             true,
			Symmetric:           true,
			FoldSpanEta:         0.62,
			MaxFoldAngleDeg:     90.0,
			HingeOriginRightCAD: math3d.Vec3{X: ws.OriginCAD.X + 0.8*gScale, Y: 3.2 * gScale, Z: ws.OriginCAD.Z},
		},
		MassBodies: []geomkin.RigidMassBody{
			mkBody("airframe_core", geomkin.BindFixedAirframe, 680.0, 2.8, 0, 0.05, 7.2, 1.3, 1.2),
			mkBody("wing_in_r", geomkin.BindWingInboardRight, 85.0, 2.7, 1.6, 0.12, 1.5, 2.0, 0.22),
			mkBody("wing_in_l", geomkin.BindWingInboardLeft, 85.0, 2.7, -1.6, 0.12, 1.5, 2.0, 0.22),
			mkBody("wing_out_r", geomkin.BindWingOutboardRight, 48.0, 3.1, 4.1, 0.15, 1.1, 2.3, 0.16),
			mkBody("wing_out_l", geomkin.BindWingOutboardLeft, 48.0, 3.1, -4.1, 0.15, 1.1, 2.3, 0.16),
		},
		WingSpec: &ws,
	}
	mechRest, err := geomkin.EvaluateMechanismState(asm, geomkin.MechanismInputs{})
	if err != nil {
		return geomkin.MechanismState{}, geomkin.MechanismState{}, geomkin.PropulsorWrench{}, ducted.DuctedFanResult{}, ducted.CoaxialResult{}, err
	}
	mech, err := geomkin.EvaluateMechanismState(asm, geomkin.MechanismInputs{
		SweepNorm:    sweepNorm,
		WingFoldNorm: 0.0,
		PropFoldNorm: 0.0,
	})
	if err != nil {
		return geomkin.MechanismState{}, geomkin.MechanismState{}, geomkin.PropulsorWrench{}, ducted.DuctedFanResult{}, ducted.CoaxialResult{}, err
	}

	shroud := ducted.ShroudGeometry{
		RotorDiameterM:      0.68,
		HubDiameterRatio:    0.26,
		InletLipRadiusRatio: 0.08,
		DiffuserAreaRatio:   1.06,
		ChordToDiameter:     0.58,
		TipClearanceRatio:   0.008,
		NumBlades:           5,
	}
	rho := flightfcs.ISADensityKgM3(sched.RefAltitudeM)
	thrFrac := math.Max(0.25, math.Max(cmd.Throttle, sched.Trim.ThrottleTrim))
	edfRes, err := ducted.EvaluateDuctedFan(shroud, ducted.DuctedOperatingPoint{
		AirspeedMS:  math.Max(0, sched.RefSpeedMS),
		RhoKgM3:     rho,
		RPM:         5200.0 * math.Sqrt(thrFrac),
		ShaftPowerW: 58000.0 * thrFrac,
	})
	if err != nil {
		return geomkin.MechanismState{}, geomkin.MechanismState{}, geomkin.PropulsorWrench{}, ducted.DuctedFanResult{}, ducted.CoaxialResult{}, err
	}

	vCoax := math.Max(0, sched.RefSpeedMS)
	colPitch := 14.0 + 28.0*(vCoax/100.0)
	coaxCfg := ducted.CoaxialConfig{
		AxialSpacingRatio: 0.20,
		Upper: ducted.RotorDiskSpec{
			DiameterM: 1.55,
			NumBlades: 3,
			RPM:       3400,
			PitchDeg:  colPitch,
			Solidity:  0.10,
		},
		Lower: ducted.RotorDiskSpec{
			DiameterM: 1.55,
			NumBlades: 3,
			RPM:       3400,
			PitchDeg:  colPitch + 1.5,
			Solidity:  0.10,
		},
	}
	_, coaxRes, err := ducted.SolveTorqueBalancedCoaxial(coaxCfg, vCoax, rho)
	if err != nil {
		return geomkin.MechanismState{}, geomkin.MechanismState{}, geomkin.PropulsorWrench{}, ducted.DuctedFanResult{}, ducted.CoaxialResult{}, err
	}

	propulsor := geomkin.VectoringPropulsor{
		ID:                "tilt_nacelle_pair",
		PivotCAD:          math3d.Vec3{X: mech.TotalCGCAD.X - 0.15, Y: 0, Z: mech.TotalCGCAD.Z + 0.10},
		NozzleOffsetCAD:   math3d.Vec3{X: -0.35, Y: 0, Z: 0},
		MinTiltDeg:        -10.0,
		MaxTiltDeg:        100.0,
		MaxGimbalPitchDeg: 15.0,
		MaxGimbalYawDeg:   12.0,
	}
	wrench, err := geomkin.EvaluatePropulsorWrench(propulsor, geomkin.PropulsorCommand{
		ThrustN:        math.Max(200.0, 2.0*edfRes.NetThrustN),
		TiltDeg:        sched.NacelleTiltDeg,
		GimbalPitchDeg: clampWave6(cmd.Pitch*6.0, -15, 15),
		GimbalYawDeg:   clampWave6(cmd.Yaw*5.0, -12, 12),
	}, mech.TotalCGCAD)
	if err != nil {
		return geomkin.MechanismState{}, geomkin.MechanismState{}, geomkin.PropulsorWrench{}, ducted.DuctedFanResult{}, ducted.CoaxialResult{}, err
	}
	return mech, mechRest, wrench, edfRes, coaxRes, nil
}

func buildWave6GearConfigForModel(m *model.AircraftModel, cgCAD math3d.Vec3, airframeMassKg float64) gear.GearSystemConfig {
	cfg := gear.DefaultTricycleConfig()
	if airframeMassKg > 0 {
		for i := range cfg.Assemblies {
			if cfg.Assemblies[i].Role == gear.RoleNose {
				cfg.Assemblies[i].MassKg = math.Max(0.02, 0.008*airframeMassKg)
			} else {
				cfg.Assemblies[i].MassKg = math.Max(0.04, 0.016*airframeMassKg)
			}
		}
	}
	if !cgCAD.IsFinite() || cgCAD.NormSq() < 1e-9 {
		return cfg
	}
	// Anchor nose and main landing-gear attachment trunnions relative to actual aircraft CG
	// so arbitrary reference/user aircraft maintain realistic wheelbase and track proportions.
	bRef := 11.0
	cRef := 1.5
	if m != nil {
		if m.Ref.BRef > 0.2 {
			bRef = m.Ref.BRef
		}
		if m.Ref.CRef > 0.05 {
			cRef = m.Ref.CRef
		}
	}
	trackHalf := math.Max(0.15, 0.14*bRef)
	for i := range cfg.Assemblies {
		a := &cfg.Assemblies[i]
		switch a.Role {
		case gear.RoleNose:
			dx := (cgCAD.X - 1.35*cRef) - a.AttachCAD.X
			dz := (cgCAD.Z - 0.30) - a.AttachCAD.Z
			a.AttachCAD.X += dx
			a.AttachCAD.Z += dz
			if a.Bay != nil {
				a.Bay.Bounds.Min.X += dx
				a.Bay.Bounds.Max.X += dx
				a.Bay.Bounds.Min.Z += dz
				a.Bay.Bounds.Max.Z += dz
			}
		case gear.RoleLeftMain:
			dx := (cgCAD.X + 0.30*cRef) - a.AttachCAD.X
			dy := -trackHalf - a.AttachCAD.Y
			dz := (cgCAD.Z - 0.28) - a.AttachCAD.Z
			a.AttachCAD.X += dx
			a.AttachCAD.Y += dy
			a.AttachCAD.Z += dz
			if a.Bay != nil {
				a.Bay.Bounds.Min = a.Bay.Bounds.Min.Add(math3d.Vec3{X: dx, Y: dy, Z: dz})
				a.Bay.Bounds.Max = a.Bay.Bounds.Max.Add(math3d.Vec3{X: dx, Y: dy, Z: dz})
			}
		case gear.RoleRightMain:
			dx := (cgCAD.X + 0.30*cRef) - a.AttachCAD.X
			dy := trackHalf - a.AttachCAD.Y
			dz := (cgCAD.Z - 0.28) - a.AttachCAD.Z
			a.AttachCAD.X += dx
			a.AttachCAD.Y += dy
			a.AttachCAD.Z += dz
			if a.Bay != nil {
				a.Bay.Bounds.Min = a.Bay.Bounds.Min.Add(math3d.Vec3{X: dx, Y: dy, Z: dz})
				a.Bay.Bounds.Max = a.Bay.Bounds.Max.Add(math3d.Vec3{X: dx, Y: dy, Z: dz})
			}
		}
	}
	return cfg
}

// EvaluateWave6GearAndGroundHandling evaluates F4 3D landing-gear mesh, bay
// stowage, propulsion installation drag, and #135 layout.EvaluateGroundHandling
// coupled with the aircraft CG at fuel fill fraction fillFrac in [0, 1].
func (c *Controller) EvaluateWave6GearAndGroundHandling(fillFrac float64) (*Wave6GearGroundSummary, error) {
	if c == nil {
		return nil, errors.New("wave6: nil Controller")
	}
	m, hw := c.ModelAndHardwareSnapshot()
	if m == nil {
		return nil, errors.New("wave6: nil AircraftModel")
	}
	ff := clampWave6(fillFrac, 0, 1)
	rollup := mass.BuildUnifiedMassRollup(m, hw, mass.RollupOptions{
		OML:          mass.OMLMassOptions{IncludeDefaultAutoShell: true},
		FuelFraction: ff,
	})
	cg := rollup.SAWE.CGCAD
	massKg := rollup.SAWE.TotalMassKg
	if massKg <= 0 {
		massKg = 946.0
	}
	gearCfg := buildWave6GearConfigForModel(m, cg, massKg)

	gm, err := gear.BuildGearMesh(gearCfg, 1.0)
	if err != nil {
		return nil, err
	}
	stowRep, err := gear.EvaluateBayStowage(gearCfg)
	if err != nil {
		return nil, err
	}

	propArc := gear.PropellerArcSpec{
		HubCAD:            math3d.Vec3{X: cg.X - 1.90, Y: 0, Z: cg.Z + 0.05},
		RadiusM:           0.85,
		MinPropClearanceM: 0.18,
	}
	if len(m.Propulsion) > 0 && m.Propulsion[0].PropDiamM > 0.1 {
		propArc.HubCAD = m.Propulsion[0].ThrustPointCAD
		propArc.RadiusM = 0.5 * m.Propulsion[0].PropDiamM
	}
	ghRep, err := gear.EvaluateGearGroundHandling(gearCfg, gear.AirframeGroundState{
		AirframeDryMassKg:    massKg,
		AirframeCGCAD:        cg,
		CoupleGearMassIntoCG: true,
		TailStrikePointCAD:   math3d.Vec3{X: cg.X + 4.2, Y: 0, Z: cg.Z - 0.25},
		HasTailStrikePoint:   true,
	}, propArc)
	if err != nil {
		return nil, err
	}

	pitot := intake.DefaultPitotIntake()
	sduct := intake.DefaultSDuctSpec()
	noz := intake.DefaultConvergentNozzle()
	sRef := m.Ref.SRef
	if sRef <= 0 {
		sRef = 12.0
	}
	instDrag, err := propulsion_drag.EvaluateInstallationDrag(propulsion_drag.InstallationDragInput{
		Mach:             0.25,
		SRefM2:           sRef,
		Gear:             &gearCfg,
		GearDeployFrac:   1.0,
		Intake:           &pitot,
		SDuct:            &sduct,
		MassFlowRatio:    0.90,
		Nozzle:           &noz,
		JetPressureRatio: 1.6,
	})
	if err != nil {
		return nil, err
	}

	out := &Wave6GearGroundSummary{
		FuelFraction:   ff,
		GearConfig:     gearCfg,
		MeshPanelCount: len(gm.Faces),
		BayStowage:     stowRep,
		GroundHandling: ghRep,
		InstallDrag:    instDrag,
	}
	c.recordWave6Outcome(nil, func(s *Wave6StateSnapshot) {
		s.GearGround = out
	})
	return out, nil
}

// EvaluateWave6CompositesAndTanks couples F5 CLT ply stacks into #77 OML mass
// rollup, computes 100% -> 0% volumetric slosh fuel-burn CG migration (#110),
// and prepares the TDP ply-book & cut-pattern schedule.
func (c *Controller) EvaluateWave6CompositesAndTanks(
	assignments map[string]composites.Laminate,
	pitchDeg float64,
) (*Wave6CompositesTanksSummary, error) {
	if c == nil {
		return nil, errors.New("wave6: nil Controller")
	}
	m, hw := c.ModelAndHardwareSnapshot()
	if m == nil {
		return nil, errors.New("wave6: nil AircraftModel")
	}

	st := c.wave6State()
	st.mu.Lock()
	if len(assignments) > 0 {
		for k, v := range assignments {
			st.laminates[k] = v
		}
	}
	lams := make(map[string]composites.Laminate, len(st.laminates))
	for k, v := range st.laminates {
		lams[k] = v
	}
	st.mu.Unlock()

	primaryLam, ok := lams["main_wing"]
	if !ok {
		core := &composites.SandwichCoreLayer{MaterialID: "CORE_NOMEX_HRH10_48", ThicknessMM: 6.0}
		primaryLam = composites.NewQuasiIsotropicLaminate("lam_main_wing_skin", "CFK_IM7_8552_UD", core)
		lams["main_wing"] = primaryLam
	}

	cltProps, err := composites.EvaluateCLT(primaryLam)
	if err != nil {
		return nil, err
	}
	strRes, err := composites.EvaluateStrength(primaryLam, composites.InPlaneAndBendingLoad{
		Nx: 180e3, // 180 kN/m skin running load
		Ny: 35e3,
	})
	if err != nil {
		return nil, err
	}
	buckRes, err := composites.EvaluatePanelBuckling(primaryLam, composites.PanelBucklingInput{
		LengthAM: 0.65,
		WidthBM:  0.42,
		NxCompNm: 140e3,
	})
	if err != nil {
		return nil, err
	}

	// Sync real CLT ply-stack areal density (g/m^2) into #77 OML mass rollup.
	syncedOML := composites.ApplyToOMLMassOptions(mass.OMLMassOptions{IncludeDefaultAutoShell: true}, lams)
	rollup := mass.BuildUnifiedMassRollup(m, hw, mass.RollupOptions{
		OML:          syncedOML,
		FuelFraction: 1.0,
	})

	// Build 3D conformal wingbox and fuselage volumetric tanks and run 100% -> 0% slosh burn curve.
	ws := primaryWingSpecForWave6(m)
	if len(ws.Sections) > 0 {
		cpSec := make([]model.WingSection, len(ws.Sections))
		copy(cpSec, ws.Sections)
		for i := range cpSec {
			if cpSec[i].Airfoil.Type == "" {
				cpSec[i].Airfoil = model.AirfoilSpec{Type: "naca4", Code: "2412"}
			}
		}
		ws.Sections = cpSec
	}
	frontSpar := m.Structure.FrontSparFrac
	rearSpar := m.Structure.RearSparFrac
	if frontSpar <= 0 || rearSpar <= frontSpar || rearSpar >= 0.95 {
		frontSpar, rearSpar = 0.15, 0.65
	}
	fs := primaryFuselageSpecForWave6(m)
	var volTanks []*tanks.VolumetricTank
	if leftT, rightT, wErr := tanks.BuildSymmetricWingboxTanks(ws, tanks.WingboxTankSpec{
		ID:            "wingbox_main",
		Name:          "Main Wingbox Tank",
		EtaIn:         0.12,
		EtaOut:        0.68,
		FrontSparFrac: frontSpar,
		RearSparFrac:  rearSpar,
		Medium:        tanks.MediumJetA,
		FeedPriority:  2,
	}); wErr == nil && leftT != nil && rightT != nil {
		volTanks = append(volTanks, leftT, rightT)
	}
	if len(fs.Sections) >= 2 {
		x0 := fs.Sections[0].StationX
		x1 := fs.Sections[len(fs.Sections)-1].StationX
		spanX := math.Max(1.0, x1-x0)
		if fusT, fErr := tanks.BuildFuselageConformalTank(fs, tanks.FuselageTankSpec{
			ID:           "fuselage_center_tank",
			Name:         "Center Fuselage Tank",
			XStart:       x0 + 0.32*spanX,
			XEnd:         x0 + 0.56*spanX,
			FloorZ:       -0.45,
			CeilingZ:     0.15,
			Medium:       tanks.MediumJetA,
			FeedPriority: 1,
		}); fErr == nil && fusT != nil {
			volTanks = append(volTanks, fusT)
		}
	}

	dryMass := rollup.SAWE.DryMassKg
	if dryMass <= 0 {
		dryMass = 120.0
	}
	dryIxx := rollup.SAWE.IxxKgM2
	if dryIxx <= 0 {
		dryIxx = 20.0
	}
	dryIyy := rollup.SAWE.IyyKgM2
	if dryIyy <= 0 {
		dryIyy = 25.0
	}
	dryIzz := rollup.SAWE.IzzKgM2
	if dryIzz <= 0 {
		dryIzz = 35.0
	}
	dryI := math3d.Mat3{
		dryIxx, 0, rollup.SAWE.IxzKgM2,
		0, dryIyy, 0,
		rollup.SAWE.IxzKgM2, 0, dryIzz,
	}
	burnRes, err := tanks.EvaluateBurnCurve(volTanks, tanks.BurnSequenceOptions{
		Attitude:     tanks.AttitudeDeg{PitchDeg: clampWave6(pitchDeg, -30, 30)},
		Steps:        10,
		DryMassKg:    dryMass,
		DryCGCAD:     rollup.SAWE.DryCGCAD,
		DryInertiaCG: dryI,
	})
	if err != nil {
		return nil, err
	}

	areaM2 := math.Max(4.0, 0.5*math.Max(m.Ref.SRef, 12.0))
	pb, cut := composites.BuildTDPPlyBook("main_wing_upper_skin", primaryLam, areaM2)

	out := &Wave6CompositesTanksSummary{
		Laminate:       primaryLam,
		CLT:            cltProps,
		Strength:       strRes,
		Buckling:       buckRes,
		SyncedMassOpts: syncedOML,
		MassRollup:     rollup,
		BurnCurve:      burnRes,
		TankCount:      len(volTanks),
		PlyBook:        pb,
		CutTable:       cut,
	}
	c.recordWave6Outcome(nil, func(s *Wave6StateSnapshot) {
		s.CompositesTanks = out
	})
	return out, nil
}

// EvaluateWave6SafetyAndAcoustics evaluates F6 Mirror-VLM ground effect,
// multi-engine OEI V_MC, cockpit + 3D sensor FOV raycast occlusion, and
// propeller/rotor acoustic footprints.
func (c *Controller) EvaluateWave6SafetyAndAcoustics(ctx context.Context) (*Wave6SafetyAcousticsSummary, error) {
	if c == nil {
		return nil, errors.New("wave6: nil Controller")
	}
	m, hw := c.ModelAndHardwareSnapshot()
	if m == nil {
		return nil, errors.New("wave6: nil AircraftModel")
	}
	rollup := mass.BuildUnifiedMassRollup(m, hw, mass.RollupOptions{
		OML:          mass.OMLMassOptions{IncludeDefaultAutoShell: true},
		FuelFraction: 1.0,
	})
	massKg := rollup.SAWE.TotalMassKg
	if massKg <= 0 {
		massKg = 950.0
	}
	sRef := m.Ref.SRef
	if sRef <= 0 {
		sRef = 16.2
	}
	bRef := m.Ref.BRef
	if bRef <= 0 {
		bRef = 11.0
	}

	// 1. Mirror-VLM Ground Effect (#178).
	var igeComp *groundeffect.Comparison
	var sweep []groundeffect.Comparison
	if vlm, err := buildWave6VLMMesh(m); err == nil && vlm != nil {
		alphaRad := 6.0 * math.Pi / 180.0
		hBase := safeWave6GroundHeight(vlm, alphaRad, math.Max(1.6, 0.18*bRef))
		baseCfg := groundeffect.Config{
			HeightAGL: hBase,
			Alpha:     alphaRad,
			Mach:      0.16,
		}
		if comp, cErr := groundeffect.CompareIGE(ctx, vlm, baseCfg); cErr == nil {
			igeComp = comp
		}
		heights := []float64{
			safeWave6GroundHeight(vlm, alphaRad, 0.15*bRef),
			safeWave6GroundHeight(vlm, alphaRad, 0.35*bRef),
			safeWave6GroundHeight(vlm, alphaRad, 1.0*bRef),
			safeWave6GroundHeight(vlm, alphaRad, 5.0*bRef),
		}
		if sw, sErr := groundeffect.SweepHeight(ctx, vlm, baseCfg, heights); sErr == nil {
			sweep = sw
		}
	}

	// 2. One-Engine-Inoperative V_MC (#179).
	yArm := math.Max(0.15, 0.22*bRef)
	thrustPerEng := math.Max(1.0, massKg*9.80665*0.24)
	propDiamM := clampWave6(0.16*bRef, 0.24, 3.60)
	if len(m.Propulsion) > 0 && m.Propulsion[0].PropDiamM > 0.1 {
		propDiamM = m.Propulsion[0].PropDiamM
	}
	oeiCfg := oei.Config{
		MassKg:         massKg,
		SRefM2:         sRef,
		BRefM:          bRef,
		AirDensityKgM3: 1.225,
		Engines: []oei.EngineSpec{
			{ID: "eng_left", Type: oei.PropulsorPropeller, LateralYM: -yArm, MaxTakeoffThrustN: thrustPerEng, DiameterM: propDiamM},
			{ID: "eng_right", Type: oei.PropulsorPropeller, LateralYM: yArm, MaxTakeoffThrustN: thrustPerEng, DiameterM: propDiamM},
		},
		FailedEngineIndex: 0,
		FailureMode:       oei.InopWindmilling,
		Derivs: oei.LateralDerivatives{
			CYBeta: -0.38, CYDeltaA: 0.0, CYDeltaR: 0.19,
			ClBeta: -0.085, ClDeltaA: -0.165, ClDeltaR: 0.014,
			CnBeta: 0.095, CnDeltaA: -0.010, CnDeltaR: -0.085,
		},
		Polar:         oei.PolarParams{CD0: 0.032, OswaldE: 0.80, CLMax: 1.65},
		MaxRudderRad:  26.0 * math.Pi / 180.0,
		MaxAileronRad: 24.0 * math.Pi / 180.0,
		BankMode:      oei.BankMaxTowardLive,
		MaxBankRad:    5.0 * math.Pi / 180.0,
	}
	vmcRes, err := oei.SolveVMC(oeiCfg)
	if err != nil {
		return nil, err
	}
	critRep, err := oei.AnalyzeCriticalEngine(oeiCfg)
	if err != nil {
		return nil, err
	}

	// 3. Cockpit SAE AS580B Over-the-Nose Visibility & 3D Sensor FOV Occlusion (#180).
	var occluders []fov.Occluder
	fs := primaryFuselageSpecForWave6(m)
	if ef, fErr := component.EvaluateFuselage(fs, 24); fErr == nil && ef != nil {
		if fMesh := mesh.BuildFuselageMesh(ef, 1, 1); fMesh != nil && len(fMesh.Faces) > 0 {
			if occ, oErr := fov.OccluderFromPanelMesh(fs.ID, "fuselage", fMesh); oErr == nil {
				occluders = append(occluders, occ)
			}
		}
	}
	cockpitVis, err := fov.EvaluateCockpitVisibility(fov.CockpitConfig{
		DesignEyePointCAD: math3d.Vec3{X: 1.65, Y: 0, Z: 0.85},
		ApproachAlphaDeg:  6.0,
		GlidepathDeg:      3.0,
		AzimuthStepDeg:    15.0,
	}, occluders, nil)
	if err != nil {
		return nil, err
	}
	sensorRes, err := fov.ComputeFOVOcclusion(fov.SensorFOVConfig{
		ID:               "chin_eo_gimbal",
		OriginCAD:        math3d.Vec3{X: 1.10, Y: 0, Z: -0.82},
		Shape:            fov.FOVRectangular,
		PanDeg:           0,
		TiltDeg:          -20.0,
		HFOVDeg:          60.0,
		VFOVDeg:          45.0,
		MaxRangeM:        120.0,
		AzimuthSamples:   24,
		ElevationSamples: 18,
	}, occluders, nil)
	if err != nil {
		return nil, err
	}

	// 4. Propeller & Rotor Acoustic Estimation (#181).
	tipSpeed := 190.0
	rpm := clampWave6((tipSpeed*60.0)/(math.Pi*propDiamM), 900.0, 9500.0)
	rotorCfg := acoustics.RotorConfig{
		ID:             "main_prop",
		NumBlades:      3,
		DiameterM:      propDiamM,
		RPM:            rpm,
		ThrustN:        thrustPerEng,
		ShaftPowerW:    math.Max(120.0, thrustPerEng*35.0),
		FlightSpeedMPS: 58.0,
		HubCAD:         math3d.Vec3{X: 0.2, Y: 0, Z: 0.0},
	}
	obsRes, err := acoustics.EvaluateObserver(rotorCfg, math3d.Vec3{X: 0.2, Y: 50.0, Z: -120.0}, 3.0)
	if err != nil {
		return nil, err
	}
	gridRes, err := acoustics.ComputeNoiseContourGrid(acoustics.ContourGridConfig{
		Rotor:              rotorCfg,
		FlyoverAltitudeM:   150.0,
		XMinM:              -300.0,
		XMaxM:              300.0,
		YMinM:              -300.0,
		YMaxM:              300.0,
		NX:                 11,
		NY:                 11,
		GroundReflectionDB: 3.0,
		ThresholdsDBA:      []float64{55.0, 65.0, 75.0},
	})
	if err != nil {
		return nil, err
	}

	out := &Wave6SafetyAcousticsSummary{
		GroundEffect: igeComp,
		HeightSweep:  sweep,
		OEIVMC:       vmcRes,
		OEICritical:  critRep,
		CockpitVis:   cockpitVis,
		SensorFOV:    sensorRes,
		Observer:     obsRes,
		NoiseGrid:    gridRes,
	}
	c.recordWave6Outcome(nil, func(s *Wave6StateSnapshot) {
		s.SafetyAcoustics = out
	})
	return out, nil
}

// RunWave6GearGroundAsync runs EvaluateWave6GearAndGroundHandling asynchronously.
func (c *Controller) RunWave6GearGroundAsync(fillFrac float64, onDone func(*Wave6GearGroundSummary, error)) {
	if c == nil {
		return
	}
	var out *Wave6GearGroundSummary
	c.asyncRunner().Submit(async.TaskSpec{
		ID:    asyncTaskW6GearIntake,
		Label: "3D Gear Ground-Handling & Intake Drag",
		Run: func(ctx context.Context, _ async.ProgressReporter) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			res, err := c.EvaluateWave6GearAndGroundHandling(fillFrac)
			if err != nil {
				return err
			}
			out = res
			return nil
		},
		OnDone: func(_ async.TaskProgress, err error) {
			if err != nil {
				c.recordWave6Outcome(err, nil)
			}
			if onDone != nil {
				onDone(out, err)
			}
		},
	})
}

// RunWave6CompositesTanksAsync runs EvaluateWave6CompositesAndTanks asynchronously.
func (c *Controller) RunWave6CompositesTanksAsync(pitchDeg float64, onDone func(*Wave6CompositesTanksSummary, error)) {
	if c == nil {
		return
	}
	var out *Wave6CompositesTanksSummary
	c.asyncRunner().Submit(async.TaskSpec{
		ID:    asyncTaskW6TanksCLT,
		Label: "Volumetric Tank Burn & CLT Composite Sizing",
		Run: func(ctx context.Context, _ async.ProgressReporter) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			res, err := c.EvaluateWave6CompositesAndTanks(nil, pitchDeg)
			if err != nil {
				return err
			}
			out = res
			return nil
		},
		OnDone: func(_ async.TaskProgress, err error) {
			if err != nil {
				c.recordWave6Outcome(err, nil)
			}
			if onDone != nil {
				onDone(out, err)
			}
		},
	})
}

// RunWave6SafetyAndAcousticsAsync runs EvaluateWave6SafetyAndAcoustics asynchronously.
func (c *Controller) RunWave6SafetyAndAcousticsAsync(onDone func(*Wave6SafetyAcousticsSummary, error)) {
	if c == nil {
		return
	}
	var out *Wave6SafetyAcousticsSummary
	c.asyncRunner().Submit(async.TaskSpec{
		ID:    asyncTaskW6SafetyAcoust,
		Label: "Mirror-VLM IGE, OEI V_MC, 3D FOV & Acoustics",
		Run: func(ctx context.Context, _ async.ProgressReporter) error {
			res, err := c.EvaluateWave6SafetyAndAcoustics(ctx)
			if err != nil {
				return err
			}
			out = res
			return nil
		},
		OnDone: func(_ async.TaskProgress, err error) {
			if err != nil {
				c.recordWave6Outcome(err, nil)
			}
			if onDone != nil {
				onDone(out, err)
			}
		},
	})
}

func buildWave6VLMMesh(m *model.AircraftModel) (*aero.VLMMesh, error) {
	var rawSpecs []model.WingSpec
	if m != nil && len(m.Geometry.Wings) > 0 {
		rawSpecs = m.Geometry.Wings
	} else {
		rawSpecs = []model.WingSpec{primaryWingSpecForWave6(m)}
	}
	wings := make([]*component.EvaluatedWing, 0, len(rawSpecs))
	for _, ws := range rawSpecs {
		cp := ws
		cp.Sections = make([]model.WingSection, len(ws.Sections))
		copy(cp.Sections, ws.Sections)
		for i := range cp.Sections {
			if cp.Sections[i].Airfoil.Type == "" {
				cp.Sections[i].Airfoil = model.AirfoilSpec{Type: "naca4", Code: "2412"}
			}
		}
		ew, err := component.EvaluateWing(cp, 25)
		if err != nil {
			continue
		}
		wings = append(wings, ew)
	}
	if len(wings) == 0 {
		ew, err := component.EvaluateWing(primaryWingSpecForWave6(nil), 25)
		if err != nil {
			return nil, err
		}
		wings = append(wings, ew)
	}
	gm := mesh.BuildVLMMesh(wings, mesh.VLMConfig{
		NChord:      4,
		NSpanPerSeg: 8,
		CosineChord: true,
	})
	vlm := geombridge.ConvertVLMMesh(m, gm)
	if vlm == nil || len(vlm.Panels) == 0 {
		return nil, errors.New("wave6: generated empty VLM panel mesh")
	}
	if vlm.Ref.SRef <= 0 {
		vlm.Ref.SRef = 16.2
	}
	if vlm.Ref.BRef <= 0 {
		vlm.Ref.BRef = 11.0
	}
	if vlm.Ref.CRef <= 0 {
		vlm.Ref.CRef = vlm.Ref.SRef / vlm.Ref.BRef
	}
	return vlm, nil
}

func safeWave6GroundHeight(vlm *aero.VLMMesh, alphaRad, desiredH float64) float64 {
	if vlm == nil {
		return math.Max(1.0, desiredH)
	}
	pivot := vlm.Ref.MRCCAD
	cosA, sinA := math.Cos(alphaRad), math.Sin(alphaRad)
	minDelta := 0.0
	checkPt := func(p math3d.Vec3) {
		rel := p.Sub(pivot)
		dz := -rel.X*sinA + rel.Z*cosA
		if dz < minDelta {
			minDelta = dz
		}
	}
	for _, p := range vlm.Panels {
		checkPt(p.BoundA)
		checkPt(p.BoundB)
		checkPt(p.Collocation)
		if p.P0.NormSq() > 0 || p.P1.NormSq() > 0 || p.P2.NormSq() > 0 || p.P3.NormSq() > 0 {
			checkPt(p.P0)
			checkPt(p.P1)
			checkPt(p.P2)
			checkPt(p.P3)
		}
	}
	return math.Max(desiredH, -minDelta+0.35)
}
