// Package slipstream implements actuator-disk and contracted slipstream tube
// aerodynamics coupled into Aperture's 3D Vortex Lattice Method (VLM) for
// tractor and Distributed Electric Propulsion (DEP) blown-wing configurations.
package slipstream

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l2"
	"github.com/NullPunktsystems/Aperture/pkg/aero/linalg"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

const (
	inv4Pi = 1.0 / (4.0 * math.Pi)
	inv2Pi = 1.0 / (2.0 * math.Pi)
)

// RotorSpec defines an individual tractor, pusher, or DEP rotor/propulsor disk
// in CAD coordinates (+X aft, +Y right, +Z up).
type RotorSpec struct {
	ID            string
	DiskCenterCAD math3d.Vec3 // Rotor disk center in CAD meters
	AxisAftCAD    math3d.Vec3 // Slipstream blow direction in CAD frame (default +X aft)
	RadiusM       float64     // Rotor tip radius R [m] (> 0)
	HubRadiusM    float64     // Hub radius [m] (default 0.15 * R)
	ThrustN       float64     // Axial thrust T [N] (positive = forward thrust, accelerating flow aft)
	TorqueNm      float64     // Shaft reaction torque Q [N*m] (>= 0; auto-estimated from Thrust+RPM if 0)
	RPM           float64     // Rotational speed [rev/min]
	RotationSense int         // +1 or -1 right-hand sense about AxisAftCAD (0 disables swirl)
}

// Config configures a coupled slipstream + 3D VLM blown-wing solve.
type Config struct {
	VInfMS         float64     // Freestream airspeed [m/s] (>= 0; 0 = static/hover limit)
	RhoKgM3        float64     // Freestream air density [kg/m^3] (default 1.225)
	Mach           float64     // Subsonic Mach number (< 0.85)
	Alpha          float64     // Angle of attack [rad]
	Beta           float64     // Sideslip angle [rad]
	ReynoldsMAC    float64     // Reference Reynolds number based on MAC (default 3e6 for scrubbing Cf)
	CoreRadiusFrac float64     // VLM Vatistas core radius / panel span (default 1e-3)
	Rotors         []RotorSpec // N tractor or DEP rotors
}

// RotorTubeMetrics reports computed actuator-disk induction for one rotor.
type RotorTubeMetrics struct {
	ID               string
	AxialInflowMS    float64 // Freestream axial component into disk V_ax [m/s]
	DiskInducedAxial float64 // Induced axial velocity at disk u_a0 [m/s]
	FarWakeInducedMS float64 // Far-field contracted axial increment 2*u_a0 [m/s]
	FarWakeRadiusM   float64 // Asymptotic contracted slipstream radius R_s(inf) [m]
	EffectiveTorque  float64 // Torque Q [N*m] applied to angular-momentum swirl
}

// Sample holds evaluated slipstream tube induction at a single 3D query point.
type Sample struct {
	AxialInducedMS  float64     // Summed axial velocity increment u_a [m/s]
	SwirlVelocityMS math3d.Vec3 // Summed tangential swirl velocity vector [m/s]
	TotalVelocityMS math3d.Vec3 // Local total onset velocity vector V_inf + dV [m/s]
	QRatio          float64     // Dynamic pressure ratio q_eff / q_ref
	ContractedRadM  float64     // Nearest active rotor contracted slipstream radius R_s(x) [m]
}

// Result holds coupled blown-wing vs unblown aerodynamic coefficients,
// dimensional forces/moments, scrubbing drag, and spanwise lift redistribution.
type Result struct {
	// Dimensionless coefficients referenced to q_ref * S_ref (q_ref = q_inf when V_inf > 0,
	// or jet dynamic pressure in the V_inf -> 0 static/hover limit).
	QRefPa        float64
	QInfPa        float64
	CL            float64
	UnblownCL     float64
	DeltaCL       float64
	CDi           float64
	UnblownCDi    float64
	DeltaCDi      float64
	DeltaCD0Scrub float64
	Cl            float64
	UnblownCl     float64
	DeltaClSwirl  float64
	Cm            float64
	UnblownCm     float64
	Cn            float64
	UnblownCn     float64

	// Dimensional aerodynamic forces [N] and body FRD moments [N*m].
	LiftN         float64
	InducedDragN  float64
	ScrubDragN    float64
	RollMomentNm  float64
	PitchMomentNm float64
	YawMomentNm   float64

	PanelQRatio         []float64     // Per-panel q_eff / q_ref
	PanelAxialInducedMS []float64     // Per-panel u_a [m/s]
	PanelSwirlMS        []math3d.Vec3 // Per-panel swirl vector [m/s]
	GammaMS2            []float64     // Coupled dimensional panel circulation [m^2/s]
	SpanLoad            aero.SpanLoad
	UnblownSpanLoad     aero.SpanLoad
	RotorMetrics        []RotorTubeMetrics
	Diag                model.SolverDiagnostics
}

type preparedRotor struct {
	spec   RotorSpec
	axis   math3d.Vec3
	rDisk  float64
	rHub   float64
	area   float64
	vAx    float64
	ua0    float64
	torque float64
	sense  float64
	eJet   math3d.Vec3
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func isFiniteVec(v math3d.Vec3) bool {
	return isFinite(v.X) && isFinite(v.Y) && isFinite(v.Z)
}

// SlipstreamRadiusAt returns the momentum-continuity contracted slipstream radius
// R_s(x) at axial station x downstream of the rotor disk (x = 0 at disk).
func SlipstreamRadiusAt(radiusM, vAxialMS, ua0MS, xM float64) float64 {
	if !isFinite(radiusM) || radiusM <= 0 || !isFinite(vAxialMS) || !isFinite(ua0MS) || !isFinite(xM) {
		return 0
	}
	if xM <= 0 {
		return radiusM
	}
	vAx := math.Max(0, vAxialMS)
	kx := 1.0 + xM/math.Hypot(xM, radiusM)
	uaX := ua0MS * kx
	num := vAx + ua0MS
	den := vAx + uaX
	if num <= 1e-12 || den <= 1e-12 {
		if ua0MS > 1e-12 {
			return radiusM / math.Sqrt(kx)
		}
		return radiusM
	}
	ratio := num / den
	if ratio < 0.25 {
		ratio = 0.25
	} else if ratio > 4.0 {
		ratio = 4.0
	}
	return radiusM * math.Sqrt(ratio)
}

// AxialContractionFactor evaluates 1 + x / sqrt(x^2 + R^2).
func AxialContractionFactor(xM, radiusM float64) float64 {
	if !isFinite(xM) || !isFinite(radiusM) || radiusM <= 0 {
		return 0
	}
	return 1.0 + xM/math.Hypot(xM, radiusM)
}

func prepareRotors(cfg Config, vInfVec, eInf math3d.Vec3, rho float64) ([]preparedRotor, []RotorTubeMetrics, float64, error) {
	out := make([]preparedRotor, 0, len(cfg.Rotors))
	metrics := make([]RotorTubeMetrics, 0, len(cfg.Rotors))
	var maxUA0 float64

	for idx, r := range cfg.Rotors {
		if !isFiniteVec(r.DiskCenterCAD) || !isFiniteVec(r.AxisAftCAD) ||
			!isFinite(r.RadiusM) || !isFinite(r.HubRadiusM) ||
			!isFinite(r.ThrustN) || !isFinite(r.TorqueNm) || !isFinite(r.RPM) {
			return nil, nil, 0, errors.New("slipstream: non-finite rotor parameter")
		}
		if r.RadiusM <= 1e-4 {
			return nil, nil, 0, errors.New("slipstream: rotor RadiusM must be > 0")
		}
		axis := r.AxisAftCAD
		if axis.NormSq() < 1e-12 {
			axis = math3d.Vec3{X: 1, Y: 0, Z: 0}
		} else {
			axis = axis.Normalized()
		}
		rHub := r.HubRadiusM
		if rHub <= 0 {
			rHub = 0.15 * r.RadiusM
		}
		if rHub > 0.80*r.RadiusM {
			rHub = 0.80 * r.RadiusM
		}
		area := math.Pi * (r.RadiusM*r.RadiusM - rHub*rHub)
		vAx := math.Max(0, vInfVec.Dot(axis))

		var ua0 float64
		if r.ThrustN >= 0 {
			ua0 = 0.5 * (-vAx + math.Sqrt(vAx*vAx+2.0*r.ThrustN/(rho*area)))
		} else {
			rad := math.Max(0.04*vAx*vAx, vAx*vAx+2.0*r.ThrustN/(rho*area))
			ua0 = 0.5 * (-vAx + math.Sqrt(rad))
		}
		if ua0 > maxUA0 {
			maxUA0 = ua0
		}

		torque := math.Abs(r.TorqueNm)
		if torque == 0 && r.ThrustN > 0 && r.RPM > 1.0 {
			omega := 2.0 * math.Pi * r.RPM / 60.0
			vDisk := math.Max(0.5, vAx+ua0)
			powerW := r.ThrustN * vDisk / 0.85
			torque = powerW / omega
		}
		sense := 0.0
		if r.RotationSense > 0 {
			sense = 1.0
		} else if r.RotationSense < 0 {
			sense = -1.0
		}

		// Streamtube direction: in static hover (V_inf -> 0), the jet blows purely along
		// axis; in forward flight, Ribner partial turning (f_turn ~ 0.35 + 0.65*lambda_j)
		// convects the wake tube with the freestream crossflow.
		vInfMag := vInfVec.Norm()
		lambdaJ := 1.0
		if vInfMag+ua0 > 1e-9 {
			lambdaJ = math.Max(0, ua0) / (vInfMag + math.Max(0, ua0))
		}
		fTurn := 0.35 + 0.65*lambdaJ
		eJet := axis.Scale(fTurn).Add(eInf.Scale(1.0 - fTurn))
		if eJet.NormSq() < 1e-12 {
			eJet = axis
		} else {
			eJet = eJet.Normalized()
		}

		pr := preparedRotor{
			spec:   r,
			axis:   axis,
			rDisk:  r.RadiusM,
			rHub:   rHub,
			area:   area,
			vAx:    vAx,
			ua0:    ua0,
			torque: torque,
			sense:  sense,
			eJet:   eJet,
		}
		out = append(out, pr)

		rsInf := SlipstreamRadiusAt(r.RadiusM, vAx, ua0, 1e4*r.RadiusM)
		id := r.ID
		if id == "" {
			id = "rotor_" + string(rune('0'+idx%10))
		}
		metrics = append(metrics, RotorTubeMetrics{
			ID:               id,
			AxialInflowMS:    vAx,
			DiskInducedAxial: ua0,
			FarWakeInducedMS: 2.0 * ua0,
			FarWakeRadiusM:   rsInf,
			EffectiveTorque:  torque * math.Abs(sense),
		})
	}
	return out, metrics, maxUA0, nil
}

// evalSlipstreamAt evaluates combined axial and swirl velocity increments at pt
// with optional slender-jet chord height factor (chordM == 0 disables height attenuation).
func evalSlipstreamAt(pt math3d.Vec3, chordM float64, rotors []preparedRotor, vInfVec math3d.Vec3, rho, qRef float64) (dVFlow, dVForce, swirlSum math3d.Vec3, uaSum, qRatio, nearRs float64) {
	for i := range rotors {
		rt := &rotors[i]
		rel := pt.Sub(rt.spec.DiskCenterCAD)
		x := rel.Dot(rt.axis)
		if x < -1.5*rt.rDisk {
			continue
		}
		rVec := rel.Sub(rt.axis.Scale(x))
		r := rVec.Norm()
		rs := SlipstreamRadiusAt(rt.rDisk, rt.vAx, rt.ua0, x)
		if rs <= 1e-9 || r >= 1.10*rs {
			continue
		}
		if nearRs == 0 || rs < nearRs {
			nearRs = rs
		}

		wRad := 1.0
		if r > 0.90*rs {
			t := (r - 0.90*rs) / (0.20 * rs)
			wRad = 0.5 * (1.0 + math.Cos(math.Pi*t))
		}

		kx := AxialContractionFactor(x, rt.rDisk)
		uaCore := rt.ua0 * kx
		fHeight := 1.0
		if chordM > 1e-6 {
			twoRs := 2.0 * rs
			fHeight = twoRs / math.Hypot(twoRs, 0.5*chordM)
		}
		uaLoc := wRad * fHeight * uaCore
		uaSum += uaLoc
		dVFlow = dVFlow.Add(rt.eJet.Scale(uaLoc))
		// Force velocity boost along freestream direction when V_inf > 0, or disk axis in static hover.
		if vInfVec.NormSq() > 1e-12 {
			dVForce = dVForce.Add(vInfVec.Normalized().Scale(uaLoc))
		} else {
			dVForce = dVForce.Add(rt.axis.Scale(uaLoc))
		}

		// Tangential swirl exists only downstream of the actuator disk (x >= 0).
		if x >= 0 && rt.sense != 0 && rt.torque > 0 && r > 1e-6 && r < rs {
			eta := r / rs
			// Angular momentum conservation across tube:
			// Q = int_0^Rs rho * V_tube * v_theta(r) * 2*pi*r^2 dr
			// With profile f(eta) = eta*(1 - eta), int_0^1 eta^3*(1-eta) d_eta = 1/20.
			vTube := math.Max(0.5, rt.vAx+math.Max(0, uaCore))
			vScale := rt.torque / (0.1 * math.Pi * rho * vTube * rs * rs * rs)
			vTheta := vScale * eta * (1.0 - eta) * wRad
			if rt.spec.RPM > 0 {
				omegaR := (2.0 * math.Pi * rt.spec.RPM / 60.0) * r
				if vTheta > omegaR {
					vTheta = omegaR
				}
			} else if vTheta > 150.0 {
				vTheta = 150.0
			}
			eTheta := rt.axis.Cross(rVec.Scale(1.0 / r))
			sw := eTheta.Scale(rt.sense * vTheta)
			swirlSum = swirlSum.Add(sw)
			dVFlow = dVFlow.Add(sw)
			dVForce = dVForce.Add(sw)
		}
	}

	vTot := vInfVec.Add(dVFlow)
	qEff := 0.5 * rho * vTot.NormSq()
	if qRef > 1e-12 {
		qRatio = qEff / qRef
	}
	return
}

// EvaluatePoint samples the slipstream velocity field and dynamic-pressure ratio
// at an arbitrary 3D point in CAD meters.
func EvaluatePoint(pt math3d.Vec3, cfg Config) (Sample, error) {
	if !isFiniteVec(pt) || !isFinite(cfg.VInfMS) || !isFinite(cfg.RhoKgM3) || !isFinite(cfg.Alpha) || !isFinite(cfg.Beta) {
		return Sample{}, errors.New("slipstream: non-finite evaluation input")
	}
	rho := cfg.RhoKgM3
	if rho <= 0 {
		rho = 1.225
	}
	vInf := math.Max(0, cfg.VInfMS)
	eInf := math3d.Vec3{
		X: math.Cos(cfg.Alpha) * math.Cos(cfg.Beta),
		Y: -math.Sin(cfg.Beta),
		Z: math.Sin(cfg.Alpha) * math.Cos(cfg.Beta),
	}
	vInfVec := eInf.Scale(vInf)
	rotors, _, maxUA0, err := prepareRotors(cfg, vInfVec, eInf, rho)
	if err != nil {
		return Sample{}, err
	}
	vRef := math.Max(vInf, 2.0*maxUA0)
	qRef := 0.5 * rho * vRef * vRef
	dVFlow, _, swirl, ua, qRatio, rs := evalSlipstreamAt(pt, 0, rotors, vInfVec, rho, qRef)
	return Sample{
		AxialInducedMS:  ua,
		SwirlVelocityMS: swirl,
		TotalVelocityMS: vInfVec.Add(dVFlow),
		QRatio:          qRatio,
		ContractedRadM:  rs,
	}, nil
}

// Solve couples N actuator-disk contracted propeller slipstreams (axial dynamic
// pressure boost, streamtube turning, tangential swirl, and scrubbing skin
// friction) into a 3D horseshoe VLM solve on mesh.
func Solve(ctx context.Context, mesh *aero.VLMMesh, cfg Config, opts ...aero.SolveOption) (*Result, error) {
	t0 := time.Now()
	if mesh == nil || len(mesh.Panels) == 0 {
		return nil, errors.New("slipstream: empty VLM mesh")
	}
	for _, v := range [6]float64{cfg.VInfMS, cfg.RhoKgM3, cfg.Mach, cfg.Alpha, cfg.Beta, cfg.CoreRadiusFrac} {
		if !isFinite(v) {
			return nil, errors.New("slipstream: non-finite aerodynamic parameter")
		}
	}
	o := aero.ApplyOptions(opts)
	rho := cfg.RhoKgM3
	if rho <= 0 {
		rho = 1.225
	}
	vInf := math.Max(0, cfg.VInfMS)
	mach := math.Max(0, math.Min(0.85, cfg.Mach))
	betaPG := math.Sqrt(1.0 - mach*mach)
	invBeta := 1.0 / betaPG
	coreFrac := cfg.CoreRadiusFrac
	if coreFrac <= 0 {
		coreFrac = 1e-3
	}
	reMAC := cfg.ReynoldsMAC
	if !isFinite(reMAC) || reMAC <= 0 {
		reMAC = 3.0e6
	}

	cosA, sinA := math.Cos(cfg.Alpha), math.Sin(cfg.Alpha)
	cosB, sinB := math.Cos(cfg.Beta), math.Sin(cfg.Beta)
	eInf := math3d.Vec3{X: cosA * cosB, Y: -sinB, Z: sinA * cosB}
	vInfVec := eInf.Scale(vInf)

	rotors, rotorMetrics, maxUA0, err := prepareRotors(cfg, vInfVec, eInf, rho)
	if err != nil {
		return nil, err
	}

	qInf := 0.5 * rho * vInf * vInf
	vRef := vInf
	if vRef < 1e-6 {
		vRef = 2.0 * maxUA0
	}
	qRef := 0.5 * rho * vRef * vRef

	n := len(mesh.Panels)
	res := &Result{
		QRefPa:              qRef,
		QInfPa:              qInf,
		PanelQRatio:         make([]float64, n),
		PanelAxialInducedMS: make([]float64, n),
		PanelSwirlMS:        make([]math3d.Vec3, n),
		GammaMS2:            make([]float64, n),
		RotorMetrics:        rotorMetrics,
	}

	// Zero-airspeed + zero-thrust static limit: return finite zeros cleanly.
	if vRef <= 1e-9 {
		res.SpanLoad = emptySpanLoad(mesh)
		res.UnblownSpanLoad = emptySpanLoad(mesh)
		res.Diag = model.SolverDiagnostics{
			Converged:  true,
			Iterations: 1,
			ElapsedNs:  time.Since(t0).Nanoseconds(),
		}
		return res, nil
	}

	// Precompute Gothert-scaled horseshoe geometry & assemble dimensional AIC [1/m].
	ax := make([]float64, n)
	ay := make([]float64, n)
	az := make([]float64, n)
	bx := make([]float64, n)
	by := make([]float64, n)
	bz := make([]float64, n)
	cx := make([]float64, n)
	cy := make([]float64, n)
	cz := make([]float64, n)
	nx := make([]float64, n)
	ny := make([]float64, n)
	nz := make([]float64, n)
	rc2 := make([]float64, n)
	for i, p := range mesh.Panels {
		ax[i], ay[i], az[i] = p.BoundA.X*invBeta, p.BoundA.Y, p.BoundA.Z
		bx[i], by[i], bz[i] = p.BoundB.X*invBeta, p.BoundB.Y, p.BoundB.Z
		cx[i], cy[i], cz[i] = p.Collocation.X*invBeta, p.Collocation.Y, p.Collocation.Z
		nrm := math3d.Vec3{X: p.Normal.X * betaPG, Y: p.Normal.Y, Z: p.Normal.Z}.Normalized()
		nx[i], ny[i], nz[i] = nrm.X, nrm.Y, nrm.Z
		rc := coreFrac * math.Max(1e-3, p.Span)
		rc2[i] = rc * rc
	}

	aic := make([]float64, n*n)
	linalg.ParallelFor(ctx, 0, n, o.MaxWorkers, func(i0, i1 int) {
		for i := i0; i < i1; i++ {
			surfI := mesh.Panels[i].SurfaceID
			px, py, pz := cx[i], cy[i], cz[i]
			nxi, nyi, nzi := nx[i], ny[i], nz[i]
			row := aic[i*n:]
			for j := 0; j < n; j++ {
				c2 := rc2[j]
				if mesh.Panels[j].SurfaceID != surfI {
					rcCross := 0.25 * math.Max(1e-3, mesh.Panels[j].Span)
					if rcCross*rcCross > c2 {
						c2 = rcCross * rcCross
					}
				}
				vx, vy, vz := horseshoeVel(px, py, pz, ax[j], ay[j], az[j], bx[j], by[j], bz[j], c2)
				row[j] = vx*nxi + vy*nyi + vz*nzi
			}
		}
	})
	if ctx != nil && ctx.Err() != nil {
		return nil, ctx.Err()
	}

	lu, err := linalg.FactorLUInPlace(n, aic)
	if err != nil {
		return nil, err
	}

	// 1. Unblown baseline solve (reusing same LU!).
	rhsUnblown := make([]float64, n)
	gammaUnblown := make([]float64, n)
	for i := 0; i < n; i++ {
		nVec := math3d.Vec3{X: nx[i], Y: ny[i], Z: nz[i]}
		rhsUnblown[i] = -vInfVec.Dot(nVec)
	}
	lu.SolveInto(rhsUnblown, gammaUnblown)

	// 2. Coupled blown-wing solve with per-panel slipstream onset and bound velocity.
	rhsBlown := make([]float64, n)
	vForceBound := make([]math3d.Vec3, n)
	cMAC := math.Max(0.05, mesh.Ref.CRef)
	sRef := math.Max(1e-6, mesh.Ref.SRef)
	bRef := math.Max(1e-6, mesh.Ref.BRef)

	var scrubDragN float64
	for i, p := range mesh.Panels {
		dVCol, _, swirlCol, uaCol, qRatCol, _ := evalSlipstreamAt(p.Collocation, p.Chord, rotors, vInfVec, rho, qRef)
		mid := p.BoundA.Lerp(p.BoundB, 0.5)
		_, dVForceMid, _, _, qRatMid, _ := evalSlipstreamAt(mid, p.Chord, rotors, vInfVec, rho, qRef)

		nVec := math3d.Vec3{X: nx[i], Y: ny[i], Z: nz[i]}
		vOnsetCol := vInfVec.Add(dVCol)
		rhsBlown[i] = -vOnsetCol.Dot(nVec)
		vForceBound[i] = vInfVec.Add(dVForceMid)

		res.PanelQRatio[i] = 0.5 * (qRatCol + qRatMid)
		res.PanelAxialInducedMS[i] = uaCol
		res.PanelSwirlMS[i] = swirlCol

		// Turbulent flat-plate scrubbing drag increment over immersed wetted surface (upper + lower ~ 2.04*Area).
		rePanel := math.Max(5e4, reMAC*(math.Max(0.02, p.Chord)/cMAC))
		cf := 0.455 / math.Pow(math.Log10(rePanel), 2.58)
		qBaseRat := 0.0
		if qRef > 1e-12 {
			qBaseRat = qInf / qRef
		}
		dqRat := math.Max(0, res.PanelQRatio[i]-qBaseRat)
		scrubDragN += cf * (2.04 * p.Area) * dqRat * qRef
	}
	lu.SolveInto(rhsBlown, res.GammaMS2)

	// Integrate forces, moments, Trefftz induced drag, and spanloads.
	vInfForces := make([]math3d.Vec3, n)
	for i := range vInfForces {
		vInfForces[i] = vInfVec
	}
	uCL, uCDi, uCl, uCm, uCn, _, _, _, _, _, uSpan := integrateDimensionalVLM(
		mesh, gammaUnblown, vInfForces, eInf, sinB, cosB, rho, vRef, qRef,
	)
	bCL, bCDi, bCl, bCm, bCn, liftN, diN, mRoll, mPitch, mYaw, bSpan := integrateDimensionalVLM(
		mesh, res.GammaMS2, vForceBound, eInf, sinB, cosB, rho, vRef, qRef,
	)

	res.UnblownCL = uCL
	res.UnblownCDi = uCDi
	res.UnblownCl = uCl
	res.UnblownCm = uCm
	res.UnblownCn = uCn
	res.UnblownSpanLoad = uSpan

	res.CL = bCL
	res.DeltaCL = bCL - uCL
	res.CDi = bCDi
	res.DeltaCDi = bCDi - uCDi
	res.DeltaCD0Scrub = scrubDragN / (qRef * sRef)
	res.Cl = bCl
	res.DeltaClSwirl = bCl - uCl
	res.Cm = bCm
	res.Cn = bCn
	res.SpanLoad = bSpan

	res.LiftN = liftN
	res.InducedDragN = diN
	res.ScrubDragN = scrubDragN
	res.RollMomentNm = mRoll
	res.PitchMomentNm = mPitch
	res.YawMomentNm = mYaw

	_ = bRef
	_ = l2.FormHorseshoe
	res.Diag = model.SolverDiagnostics{
		Converged:  true,
		Iterations: 1,
		CondEst:    lu.CondEst,
		ElapsedNs:  time.Since(t0).Nanoseconds(),
	}
	return res, nil
}

func horseshoeVel(px, py, pz, ax, ay, az, bx, by, bz, rc2 float64) (vx, vy, vz float64) {
	r0x, r0y, r0z := bx-ax, by-ay, bz-az
	r1x, r1y, r1z := px-ax, py-ay, pz-az
	r2x, r2y, r2z := px-bx, py-by, pz-bz
	r1sq := r1x*r1x + r1y*r1y + r1z*r1z
	r2sq := r2x*r2x + r2y*r2y + r2z*r2z
	r02 := r0x*r0x + r0y*r0y + r0z*r0z
	if r1sq < 1e-24 || r2sq < 1e-24 {
		return 0, 0, 0
	}
	invR1 := 1.0 / math.Sqrt(r1sq)
	invR2 := 1.0 / math.Sqrt(r2sq)

	cx := r1y*r2z - r1z*r2y
	cy := r1z*r2x - r1x*r2z
	cz := r1x*r2y - r1y*r2x
	denom := cx*cx + cy*cy + cz*cz + rc2*r02
	if denom >= 1e-24 {
		dot1 := (r0x*r1x + r0y*r1y + r0z*r1z) * invR1
		dot2 := (r0x*r2x + r0y*r2y + r0z*r2z) * invR2
		fac := (dot1 - dot2) * inv4Pi / denom
		vx = cx * fac
		vy = cy * fac
		vz = cz * fac
	}

	d2B := r2y*r2y + r2z*r2z + rc2
	facB := (1.0 + r2x*invR2) * inv4Pi / d2B
	vy -= r2z * facB
	vz += r2y * facB

	d2A := r1y*r1y + r1z*r1z + rc2
	facA := (1.0 + r1x*invR1) * inv4Pi / d2A
	vy += r1z * facA
	vz -= r1y * facA
	return vx, vy, vz
}

func integrateDimensionalVLM(
	mesh *aero.VLMMesh,
	gamma []float64,
	vBound []math3d.Vec3,
	eInf math3d.Vec3,
	sinB, cosB, rho, vRef, qRef float64,
) (cl, cdi, cRoll, cPitch, cYaw, liftN, diN, mRollNm, mPitchNm, mYawNm float64, sl aero.SpanLoad) {
	sRef := math.Max(1e-6, mesh.Ref.SRef)
	bRef := math.Max(1e-6, mesh.Ref.BRef)
	cRef := math.Max(1e-6, mesh.Ref.CRef)
	mrc := mesh.Ref.MRCCAD

	eDrag := eInf.Normalized()
	eSide := math3d.Vec3{X: sinB, Y: cosB, Z: 0}
	eLift := eSide.Cross(eDrag).Normalized()
	if eLift.Z < 0 {
		eLift = eLift.Neg()
	}

	type stripKey struct{ surf, span int }
	type stripAcc struct {
		surf           int
		ay, az, by, bz float64
		my, mz         float64
		ny, nz, ds     float64
		chord          float64
		area           float64
		gamma          float64
		liftN          float64
	}
	idxMap := make(map[stripKey]int, len(mesh.Panels))
	strips := make([]stripAcc, 0, max(1, mesh.NumStrips))

	var fTot, mTot math3d.Vec3
	for i, p := range mesh.Panels {
		mid := p.BoundA.Lerp(p.BoundB, 0.5)
		lVec := p.BoundB.Sub(p.BoundA)
		rRel := mid.Sub(mrc)
		fi := vBound[i].Cross(lVec).Scale(rho * gamma[i])
		fTot = fTot.Add(fi)
		mTot = mTot.Add(rRel.Cross(fi))

		k := stripKey{p.SurfaceID, p.SpanIdx}
		idx, ok := idxMap[k]
		if !ok {
			ay, az := p.BoundA.Y, p.BoundA.Z
			by, bz := p.BoundB.Y, p.BoundB.Z
			dy, dz := by-ay, bz-az
			ds := math.Hypot(dy, dz)
			var ny, nz float64
			if ds >= 1e-12 {
				ny = -dz / ds
				nz = dy / ds
			}
			idx = len(strips)
			idxMap[k] = idx
			strips = append(strips, stripAcc{
				surf: p.SurfaceID,
				ay:   ay, az: az, by: by, bz: bz,
				my: 0.5 * (ay + by), mz: 0.5 * (az + bz),
				ny: ny, nz: nz, ds: ds,
			})
		}
		strips[idx].chord += p.Chord
		strips[idx].area += p.Area
		strips[idx].gamma += gamma[i]
		strips[idx].liftN += fi.Dot(eLift)
	}

	// Trefftz-plane far-field induced drag [N]: D_i = -0.5 * rho * sum(Gamma_k * w_n,k * ds_k)
	for k := range strips {
		sk := &strips[k]
		if sk.ds < 1e-12 {
			continue
		}
		var wn float64
		for m := range strips {
			sm := &strips[m]
			if sm.gamma == 0 {
				continue
			}
			core2 := 1e-12
			if sk.surf != sm.surf {
				rc := 0.15 * math.Max(sk.ds, sm.ds)
				core2 = math.Max(1e-6, rc*rc)
			}
			gmInv2Pi := sm.gamma * inv2Pi
			dyB, dzB := sk.my-sm.by, sk.mz-sm.bz
			gB := gmInv2Pi / (dyB*dyB + dzB*dzB + core2)
			vyB, vzB := -gB*dzB, gB*dyB

			dyA, dzA := sk.my-sm.ay, sk.mz-sm.az
			gA := gmInv2Pi / (dyA*dyA + dzA*dzA + core2)
			vyA, vzA := gA*dzA, -gA*dyA

			wn += (vyB+vyA)*sk.ny + (vzB+vzA)*sk.nz
		}
		diN += -0.5 * rho * sk.gamma * wn * sk.ds
	}
	if diN < 0 {
		diN = 0
	}

	liftN = fTot.Dot(eLift)
	mRollNm = -mTot.X
	mPitchNm = mTot.Y
	mYawNm = -mTot.Z

	qS := math.Max(1e-12, qRef*sRef)
	cl = liftN / qS
	cdi = diN / qS
	cRoll = mRollNm / (qS * bRef)
	cPitch = mPitchNm / (qS * cRef)
	cYaw = mYawNm / (qS * bRef)

	sl = aero.SpanLoad{
		SurfaceID: mesh.Name,
		Y:         make([]float64, len(strips)),
		Chord:     make([]float64, len(strips)),
		Cl:        make([]float64, len(strips)),
		Gamma:     make([]float64, len(strips)),
	}
	for i, s := range strips {
		sl.Y[i] = s.my
		sl.Chord[i] = s.chord
		if vRef > 1e-9 {
			sl.Gamma[i] = s.gamma / vRef
		}
		if s.area > 1e-12 && qRef > 1e-12 {
			sl.Cl[i] = s.liftN / (qRef * s.area)
		}
	}
	return
}

func emptySpanLoad(mesh *aero.VLMMesh) aero.SpanLoad {
	return aero.SpanLoad{SurfaceID: mesh.Name}
}
