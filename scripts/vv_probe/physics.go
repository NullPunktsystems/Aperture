package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"

	"github.com/NullPunktsystems/Aperture/pkg/flight"
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/prop"
	"github.com/NullPunktsystems/Aperture/pkg/radar/ram"
	"github.com/NullPunktsystems/Aperture/pkg/radar/rcs"
	"github.com/NullPunktsystems/Aperture/pkg/structures"
	"github.com/NullPunktsystems/Gongjang-core/pkg/coord"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

type vvLinearAero struct {
	ref model.ReferenceGeom
}

func (m vvLinearAero) RefGeom() model.ReferenceGeom { return m.ref }

func (m vvLinearAero) Lookup(in *flight.AeroQuery, out *flight.AeroCoeffs) error {
	de := in.Controls[model.SlotElevator]
	da := in.Controls[model.SlotAileron]
	dr := in.Controls[model.SlotRudder]

	cl := 0.28 + 4.8*in.Alpha + 3.9*in.QHat + 0.43*de
	cd := 0.030 + 0.055*cl*cl
	cy := -0.35*in.Beta + 0.19*dr

	fBody := coord.WindForcesToBody(cd, cy, cl, in.Alpha, in.Beta)
	out.CL, out.CD, out.CY = cl, cd, cy
	out.CX, out.CYBody, out.CZ = fBody.X, fBody.Y, fBody.Z
	out.Cl = -0.09*in.Beta - 0.48*in.PHat + 0.08*in.RHat - 0.17*da + 0.015*dr
	out.Cm = 0.04 - 0.85*in.Alpha - 12.5*in.QHat - 1.15*de
	out.Cn = 0.065*in.Beta - 0.03*in.PHat - 0.11*in.RHat - 0.01*da - 0.065*dr
	return nil
}

type vvSimpleThrust struct {
	maxThrustN float64
}

func (s *vvSimpleThrust) Evaluate(in *prop.PropQuery, out *prop.PropState) error {
	t := s.maxThrustN * math.Max(0, in.PLA) * (in.Atmo.Rho / 1.225)
	out.ForceBody = math3d.Vec3{X: t}
	out.NetThrustN = t
	return nil
}
func (s *vvSimpleThrust) Reset(_ *prop.PropQuery) error { return nil }
func (s *vvSimpleThrust) Clone() prop.PropulsionModel   { cp := *s; return &cp }

func buildRectPlateYZ(w, h float64) *mesh.PanelMesh {
	hw, hh := 0.5*w, 0.5*h
	return &mesh.PanelMesh{
		Vertices: []math3d.Vec3{
			{X: 0, Y: -hw, Z: -hh},
			{X: 0, Y: -hw, Z: hh},
			{X: 0, Y: hw, Z: hh},
			{X: 0, Y: hw, Z: -hh},
		},
		Faces:       [][4]uint32{{0, 1, 2, 3}},
		FaceIsTri:   []bool{false},
		Normals:     []math3d.Vec3{{X: -1, Y: 0, Z: 0}},
		Areas:       []float64{w * h},
		ComponentID: []uint32{1},
		SurfaceID:   []uint32{1},
	}
}

func runPhysicsBench() {
	// 1. Electromagnetics / RCS (PO vs Analytical Optical Limit at 10 GHz & 35 GHz)
	plateW, plateH := 1.0, 0.5
	plateArea := plateW * plateH
	platePM := buildRectPlateYZ(plateW, plateH)
	sphereR := 0.30
	spherePM := mesh.BuildSphereMesh(sphereR, 120, 240)

	var rcsCases []map[string]any
	for _, band := range []struct {
		name   string
		freqHz float64
	}{
		{"X_10GHz", 10e9},
		{"Ka_35GHz", 35e9},
	} {
		lam := ram.Wavelength(band.freqHz)
		cfg := rcs.DefaultConfig()
		cfg.FreqHz = band.freqHz
		cfg.EnableSBR = false
		cfg.EnablePTD = false
		cfg.EnableShadowing = false

		plateExact := 4.0 * math.Pi * plateArea * plateArea / (lam * lam)
		plateExactDB := 10.0 * math.Log10(plateExact)
		plateRes := rcs.NewSolver(platePM, cfg).SolveAspect(0, 0, nil)
		rcsCases = append(rcsCases, map[string]any{
			"case":            "pec_plate_" + band.name,
			"freq_ghz":        band.freqHz / 1e9,
			"po_dbsm":         plateRes.TotalDBSM,
			"analytical_dbsm": plateExactDB,
			"err_db":          math.Abs(plateRes.TotalDBSM - plateExactDB),
		})

		sphereExact := math.Pi * sphereR * sphereR
		sphereExactDB := 10.0 * math.Log10(sphereExact)
		sphereRes := rcs.NewSolver(spherePM, cfg).SolveAspect(0, 0, nil)
		rcsCases = append(rcsCases, map[string]any{
			"case":            "pec_sphere_" + band.name,
			"freq_ghz":        band.freqHz / 1e9,
			"po_dbsm":         sphereRes.TotalDBSM,
			"analytical_dbsm": sphereExactDB,
			"err_db":          math.Abs(sphereRes.TotalDBSM - sphereExactDB),
		})
	}

	// 2. Solid Mechanics (Euler-Bernoulli Cantilever Tip Deflection & Root Bending Stress)
	const (
		beamL  = 10.0
		tipP   = 10000.0
		boxW   = 0.8
		boxH   = 0.20
		skinT  = 0.005
		webT   = 0.004
		nBeam  = 201
	)
	mat := structures.MatAl7075T6
	iSkin := 2.0 * (boxW * skinT) * (0.5 * boxH) * (0.5 * boxH)
	iWeb := 2.0 * webT * boxH * boxH * boxH / 12.0
	iTot := iSkin + iWeb
	ei := mat.EModPa * iTot

	stations := make([]structures.SpanStationLoad, nBeam)
	boxes := make([]structures.WingboxStationSpec, nBeam)
	for i := 0; i < nBeam; i++ {
		y := beamL * float64(i) / float64(nBeam-1)
		stations[i] = structures.SpanStationLoad{Y: y, Chord: 2.0, EI: ei, GJ: 5e6}
		boxes[i] = structures.WingboxStationSpec{
			Y: y, BoxWidthM: boxW, BoxHeightM: boxH,
			SkinUpperM: skinT, SkinLowerM: skinT,
			SparWebFrontM: webT, SparWebRearM: webT,
			Material: mat,
		}
	}
	diag := structures.IntegrateSpanLoads("cantilever", stations, []structures.PointLoad{{Y: beamL, ForceZN: tipP}}, 1.0, 0, 0)
	sizing := structures.EvaluateWingbox("rev:vv", boxes, diag, 1.0)

	deflExact := tipP * beamL * beamL * beamL / (3.0 * ei)
	deflGot := diag.DeflectionM[nBeam-1]
	deflErrPct := math.Abs(deflGot-deflExact) / deflExact * 100.0

	stressExact := tipP * beamL * (0.5 * boxH) / iTot
	stressGot := sizing.Skins[0].SigmaAppPa
	stressErrPct := math.Abs(stressGot-stressExact) / stressExact * 100.0

	// 3. 6-DOF Flight Sim (30s Trimmed Cruise Hold + 15s Unpowered Glide Energy Balance)
	iMat := math3d.Mat3{1285, 0, -50, 0, 1825, 0, -50, 0, 2667}
	iInv, _ := iMat.Inv()
	aeroMod := vvLinearAero{ref: model.ReferenceGeom{SRef: 16.2, BRef: 11.0, CRef: 1.49, MRCCAD: math3d.Vec3{X: 3.0}}}
	ac := &flight.Aircraft6DOF{
		Aero:     aeroMod,
		Atmo:     flight.StandardAtmo{},
		Prop:     &vvSimpleThrust{maxThrustN: 3200.0},
		MassKg:   1043.0,
		CGCAD:    math3d.Vec3{X: 3.0},
		IBody:    iMat,
		IInvBody: iInv,
		Flags:    flight.SimIsolationFlags{FlatEarth: true, DisableEarthRotation: true},
	}
	tr, err := flight.SolveTrim(ac, flight.TrimRequest{Mode: flight.TrimLevelCruise, TAS: 58.0, AltM: 1500.0})
	if err != nil || !tr.Diagnostics.Converged {
		fmt.Fprintf(os.Stderr, "SolveTrim failed: err=%v diag=%+v\n", err, tr.Diagnostics)
		os.Exit(1)
	}

	stCruise := tr.State
	uCruise := tr.Input
	var maxAltDrift, maxTASDrift, maxQuatDrift float64
	const dt = 0.01
	for i := 0; i < 3000; i++ {
		ac.StepRK4(&stCruise, &uCruise, dt)
		if d := math.Abs(stCruise.AltM - 1500.0); d > maxAltDrift {
			maxAltDrift = d
		}
		if d := math.Abs(stCruise.VelBody.Norm() - 58.0); d > maxTASDrift {
			maxTASDrift = d
		}
		if d := math.Abs(stCruise.Quat.Norm() - 1.0); d > maxQuatDrift {
			maxQuatDrift = d
		}
	}

	// Unpowered glide energy balance: dE_mech = -int(D * V dt)
	const g0 = 9.80665
	mechEnergy := func(s flight.State6DOF) float64 {
		v := s.VelBody.Norm()
		return ac.MassKg*g0*s.AltM + 0.5*ac.MassKg*v*v
	}
	dragPower := func(s flight.State6DOF, u flight.ControlInput) float64 {
		v := s.VelBody.Norm()
		at := ac.Atmo.Sample(s.AltM)
		q := 0.5 * at.Rho * v * v
		alpha := math.Atan2(s.VelBody.Z, math.Max(1e-6, s.VelBody.X))
		beta := math.Asin(math.Max(-1, math.Min(1, s.VelBody.Y/math.Max(1e-6, v))))
		var coeff flight.AeroCoeffs
		_ = aeroMod.Lookup(&flight.AeroQuery{
			Alpha:    alpha,
			Beta:     beta,
			QHat:     s.OmegaBody.Y * aeroMod.ref.CRef / (2.0 * math.Max(1.0, v)),
			Controls: u.Controls,
		}, &coeff)
		return q * aeroMod.ref.SRef * coeff.CD * v
	}

	stGlide := tr.State
	uGlide := tr.Input
	uGlide.PLA = 0.0
	e0 := mechEnergy(stGlide)
	var workDrag float64
	pPrev := dragPower(stGlide, uGlide)
	for i := 0; i < 1500; i++ {
		ac.StepRK4(&stGlide, &uGlide, dt)
		pCur := dragPower(stGlide, uGlide)
		workDrag -= 0.5 * (pPrev + pCur) * dt
		pPrev = pCur
	}
	e1 := mechEnergy(stGlide)
	dE := e1 - e0
	glideErrPct := math.Abs(dE-workDrag) / math.Max(1.0, math.Abs(dE)) * 100.0

	out := map[string]any{
		"rcs": rcsCases,
		"structures": map[string]any{
			"defl_got_m":        deflGot,
			"defl_exact_m":      deflExact,
			"defl_err_pct":      deflErrPct,
			"stress_got_pa":     stressGot,
			"stress_exact_pa":   stressExact,
			"stress_err_pct":    stressErrPct,
		},
		"flight_6dof": map[string]any{
			"trim_residual":      tr.Diagnostics.FinalResidual,
			"cruise_30s_alt_m":   maxAltDrift,
			"cruise_30s_tas_ms":  maxTASDrift,
			"cruise_quat_drift":  maxQuatDrift,
			"glide_de_j":         dE,
			"glide_work_drag_j":  workDrag,
			"glide_err_pct":      glideErrPct,
		},
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(out)
}
