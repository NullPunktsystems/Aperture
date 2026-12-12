// Package fsi implements Aperture's Two-Way Static Aeroelastic Fluid-Structure
// Interaction (FSI) solver (Siemens Nastran/Flightstream & Ansys FSI parity):
//   - Iterative coupled loop between pkg/aero/l2 3D VLM spanloads and a swept
//     cantilevered Euler-Bernoulli / Saint-Venant wingbox beam (EI(y), GJ(y))
//   - Aitken delta-squared / damped Picard relaxation to < 1e-5 rad twist convergence
//   - Swept-back wash-out and swept-forward wash-in bending-torsion coupling
//   - Jig-Twist Inverse Design recovering target 1g cruise aerodynamic shape
//   - Aileron Control Effectiveness Ratio eta_ail(q) = L_da_elastic / L_da_rigid
//   - Static torsional divergence screening and q / q_D proximity warning.
package fsi

import (
	"context"
	"errors"
	"math"
	"sort"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l2"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/structures"
)

// StationStiffness defines structural bending and torsional stiffness at one
// semi-span station y >= 0 along the wing.
type StationStiffness struct {
	Y               float64 // Semi-span coordinate y >= 0 [m]
	EI              float64 // Flapwise bending rigidity E*I [N*m^2]
	GJ              float64 // Torsional rigidity G*J [N*m^2]
	ElasticAxisFrac float64 // Elastic axis chord fraction x_ea/c (default 0.38)
	AeroCenterFrac  float64 // Local aerodynamic center x_ac/c (default 0.25)
	SweepRad        float64 // Local elastic-axis sweep angle (+ swept back, - swept forward) [rad]
	CmAC            float64 // Section zero-lift pitching moment coefficient about AC
}

// StiffnessFromWingbox derives spanwise EI(y) and GJ(y) (Bredt-Batho closed-cell
// torsion constant J = 4*A_cell^2 / oint(ds/t)) directly from pkg/structures wingbox stations.
func StiffnessFromWingbox(boxes []structures.WingboxStationSpec, elasticAxisFrac, sweepRad float64) []StationStiffness {
	if elasticAxisFrac <= 0 {
		elasticAxisFrac = 0.38
	}
	out := make([]StationStiffness, len(boxes))
	for i, bx := range boxes {
		mat := bx.Material
		if mat.EModPa <= 0 {
			mat = structures.MatAl7075T6
		}
		w := math.Max(bx.BoxWidthM, 0.05)
		h := math.Max(bx.BoxHeightM, 0.02)
		tu := math.Max(bx.SkinUpperM, 0.0008)
		tl := math.Max(bx.SkinLowerM, 0.0008)
		twf := math.Max(bx.SparWebFrontM, 0.001)
		twr := math.Max(bx.SparWebRearM, 0.001)

		aUpper := w*tu + bx.StringerArea
		aLower := w*tl + bx.StringerArea
		iSkin := (aUpper + aLower) * (0.5 * h) * (0.5 * h)
		iWeb := (twf + twr) * h * h * h / 12.0
		iTot := math.Max(iSkin+iWeb, 1e-12)

		// Bredt-Batho closed single-cell torsional constant J = 4*A^2 / sum(s_i / t_i).
		aCell := w * h
		perimOverT := w/tu + w/tl + h/twf + h/twr
		jTot := 4.0 * aCell * aCell / math.Max(perimOverT, 1e-9)

		out[i] = StationStiffness{
			Y:               math.Abs(bx.Y),
			EI:              mat.EModPa * iTot,
			GJ:              mat.GModPa * jTot,
			ElasticAxisFrac: elasticAxisFrac,
			AeroCenterFrac:  0.25,
			SweepRad:        sweepRad,
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Y < out[j].Y })
	return out
}

// Config configures a Two-Way Static Aeroelastic FSI solve.
type Config struct {
	VLM         l2.Config          // Base Level-2 VLM aerodynamic condition
	DynamicQPa  float64            // Freestream dynamic pressure q = 0.5*rho*V^2 [Pa]
	RhoKgM3     float64            // Air density [kg/m^3] (for divergence speed report, default 1.225)
	Stiffness   []StationStiffness // Spanwise structural stiffness (y >= 0; mirrored for port wing)
	BaseTwist   []float64          // Optional pre-existing jig/geometric twist per VLM strip [rad]
	MaxIter     int                // Maximum FSI iterations (default 50)
	TolRad      float64            // Max |delta_theta| convergence tolerance [rad] (default 1e-5)
	RelaxInit   float64            // Initial relaxation factor in (0, 1] (default 0.6)
	UseAitken   bool               // Enable Aitken delta-squared acceleration (default true)
	AileronSlot model.ControlSlot  // Control slot for aileron effectiveness (default SlotAileron)
}

// SpanStationResult holds converged spanwise aeroelastic deflection and twist at one strip.
type SpanStationResult struct {
	Y               float64 // Spanwise coordinate [m] (-b/2 .. +b/2)
	Chord           float64 // Local chord [m]
	RigidCl         float64 // Rigid local section Cl
	ElasticCl       float64 // Converged elastic local section Cl
	DeflectionM     float64 // Vertical elastic bending deflection w(y) [m] (+ upward)
	BendingSlopeRad float64 // Elastic-axis bending slope dw/ds [rad]
	TorsionTwistRad float64 // Elastic-axis torsional twist theta_t [rad] (+ nose up)
	ElasticTwistRad float64 // Streamwise elastic twist delta_theta [rad] (+ nose up)
	ElasticTwistDeg float64 // Streamwise elastic twist delta_theta [deg] (+ nose up)
	ShearN          float64 // Section vertical shear force [N]
	BendNm          float64 // Section bending moment [N*m]
	TorqueNm        float64 // Section torque about elastic axis [N*m]
}

// Result holds the complete Two-Way Static Aeroelastic FSI solution.
type Result struct {
	Converged             bool
	Diverged              bool
	DivergenceWarning     bool
	Iterations            int
	FinalMaxDThetaRad     float64
	DynamicQPa            float64
	QDivergenceEstPa      float64
	DivergenceRatio       float64 // q / q_D
	RigidCL               float64
	ElasticCL             float64
	CLRatio               float64 // ElasticCL / RigidCL
	RigidCm               float64
	ElasticCm             float64
	RigidClRoll           float64
	ElasticClRoll         float64
	MaxTipDeflectionM     float64
	MaxAbsElasticTwistDeg float64
	Stations              []SpanStationResult
	RigidSol              *l2.Solution
	ElasticSol            *l2.Solution
}

// JigTwistResult holds the inverse-designed unloaded manufacturing jig twist
// required so the elastic wing deflects into the target cruise shape at 1g.
type JigTwistResult struct {
	Converged         bool
	Iterations        int
	TargetCL          float64
	AchievedElasticCL float64
	RelativeCLError   float64
	StripY            []float64 // Spanwise strip centers [m]
	JigTwistRad       []float64 // Unloaded manufacturing jig twist [rad]
	JigTwistDeg       []float64 // Unloaded manufacturing jig twist [deg]
	CruiseElasticDeg  []float64 // Elastic twist increment at cruise [deg]
	NetCruiseTwistDeg []float64 // Jig + Elastic twist at cruise [deg]
	CruiseFSI         *Result
}

// AileronEffectivenessResult holds rigid vs elastic roll control authority at dynamic pressure q.
type AileronEffectivenessResult struct {
	DynamicQPa          float64
	DeltaAileronRad     float64
	RigidClDeltaA       float64 // Rigid rolling moment derivative dCl/d(delta_a) [1/rad]
	ElasticClDeltaA     float64 // Elastic rolling moment derivative dCl/d(delta_a) [1/rad]
	EffectivenessRatio  float64 // eta_ail(q) = ElasticClDeltaA / RigidClDeltaA
	ControlReversalFlag bool    // True if eta_ail <= 0
}

type stripInfo struct {
	surfaceID int
	spanIdx   int
	y         float64
	chord     float64
	xLE       float64
	xEA       float64
	sweepRad  float64
	panelIdxs []int
}

// extractStrips groups VLM panels by (SurfaceID, SpanIdx) sorted from port (-y) to starboard (+y).
func extractStrips(mesh *aero.VLMMesh, stiff []StationStiffness) []stripInfo {
	type key struct{ surf, span int }
	byKey := make(map[key]*stripInfo)
	order := make([]key, 0)
	for i, p := range mesh.Panels {
		k := key{p.SurfaceID, p.SpanIdx}
		st, ok := byKey[k]
		if !ok {
			st = &stripInfo{
				surfaceID: p.SurfaceID,
				spanIdx:   p.SpanIdx,
				y:         0.5 * (p.BoundA.Y + p.BoundB.Y),
				xLE:       math.Inf(1),
			}
			byKey[k] = st
			order = append(order, k)
		}
		st.chord += p.Chord
		xPanelLE := 0.5 * (p.P0.X + p.P1.X)
		if xPanelLE < st.xLE {
			st.xLE = xPanelLE
		}
		st.panelIdxs = append(st.panelIdxs, i)
	}
	strips := make([]stripInfo, len(order))
	for i, k := range order {
		st := byKey[k]
		prop := interpStiffness(stiff, math.Abs(st.y))
		st.xEA = st.xLE + prop.ElasticAxisFrac*st.chord
		st.sweepRad = prop.SweepRad
		strips[i] = *st
	}
	sort.Slice(strips, func(i, j int) bool {
		if strips[i].surfaceID != strips[j].surfaceID {
			return strips[i].surfaceID < strips[j].surfaceID
		}
		return strips[i].y < strips[j].y
	})
	// If sweep was not explicitly supplied in stiffness, infer local elastic-axis sweep from geometry.
	hasExplicitSweep := false
	for _, s := range stiff {
		if math.Abs(s.SweepRad) > 1e-6 {
			hasExplicitSweep = true
			break
		}
	}
	if !hasExplicitSweep && len(strips) >= 2 {
		for i := range strips {
			var dy, dx float64
			if i == 0 {
				dy = strips[1].y - strips[0].y
				dx = strips[1].xEA - strips[0].xEA
			} else if i == len(strips)-1 {
				dy = strips[i].y - strips[i-1].y
				dx = strips[i].xEA - strips[i-1].xEA
			} else {
				dy = strips[i+1].y - strips[i-1].y
				dx = strips[i+1].xEA - strips[i-1].xEA
			}
			if math.Abs(dy) > 1e-6 {
				// Positive sweep means xEA moves aft (+X) as |y| increases.
				signY := 1.0
				if strips[i].y < 0 {
					signY = -1.0
				}
				strips[i].sweepRad = math.Atan2(signY*dx, dy)
			}
		}
	}
	return strips
}

func interpStiffness(stiff []StationStiffness, absY float64) StationStiffness {
	if len(stiff) == 0 {
		return StationStiffness{
			Y: absY, EI: 1e7, GJ: 5e6, ElasticAxisFrac: 0.38, AeroCenterFrac: 0.25,
		}
	}
	if len(stiff) == 1 || absY <= stiff[0].Y {
		s := stiff[0]
		if s.ElasticAxisFrac <= 0 {
			s.ElasticAxisFrac = 0.38
		}
		if s.AeroCenterFrac <= 0 {
			s.AeroCenterFrac = 0.25
		}
		return s
	}
	last := stiff[len(stiff)-1]
	if absY >= last.Y {
		if last.ElasticAxisFrac <= 0 {
			last.ElasticAxisFrac = 0.38
		}
		if last.AeroCenterFrac <= 0 {
			last.AeroCenterFrac = 0.25
		}
		return last
	}
	for i := 0; i < len(stiff)-1; i++ {
		a, b := stiff[i], stiff[i+1]
		if absY >= a.Y && absY <= b.Y {
			t := 0.0
			if b.Y > a.Y {
				t = (absY - a.Y) / (b.Y - a.Y)
			}
			ea := a.ElasticAxisFrac + t*(b.ElasticAxisFrac-a.ElasticAxisFrac)
			ac := a.AeroCenterFrac + t*(b.AeroCenterFrac-a.AeroCenterFrac)
			if ea <= 0 {
				ea = 0.38
			}
			if ac <= 0 {
				ac = 0.25
			}
			return StationStiffness{
				Y:               absY,
				EI:              math.Max(1.0, a.EI+t*(b.EI-a.EI)),
				GJ:              math.Max(1.0, a.GJ+t*(b.GJ-a.GJ)),
				ElasticAxisFrac: ea,
				AeroCenterFrac:  ac,
				SweepRad:        a.SweepRad + t*(b.SweepRad-a.SweepRad),
				CmAC:            a.CmAC + t*(b.CmAC-a.CmAC),
			}
		}
	}
	return last
}

// cloneMeshWithTwist returns a copy of mesh whose panel normals are rotated
// nose-up by totalTwist[stripIdx] around the +Y axis (consistent with l2.Solve).
func cloneMeshWithTwist(mesh *aero.VLMMesh, strips []stripInfo, totalTwist []float64) *aero.VLMMesh {
	cp := *mesh
	cp.Panels = make([]aero.VLMPanel, len(mesh.Panels))
	copy(cp.Panels, mesh.Panels)
	for si, st := range strips {
		theta := totalTwist[si]
		if math.Abs(theta) < 1e-12 {
			continue
		}
		c, s := math.Cos(theta), math.Sin(theta)
		for _, pi := range st.panelIdxs {
			n := cp.Panels[pi].Normal
			// Rotate normal around +Y by +theta:
			// nx' = nx*cos(theta) + nz*sin(theta)
			// nz' = -nx*sin(theta) + nz*cos(theta)
			// For flat panel (0,0,1), n' = (+sin(theta), 0, cos(theta)),
			// giving V_inf . n' = sin(alpha + theta) (nose-up increases lift).
			cp.Panels[pi].Normal = math3d.Vec3{
				X: n.X*c + n.Z*s,
				Y: n.Y,
				Z: -n.X*s + n.Z*c,
			}.Normalized()
		}
	}
	return &cp
}

// integrateHalfWingBeam integrates spanwise lift & pitching moment from tip to root
// and integrates curvature & twist rate from root to tip for one semi-wing.
// idxs must be ordered from root (smallest |y|) to tip (largest |y|).
func integrateHalfWingBeam(
	mesh *aero.VLMMesh,
	sol *l2.Solution,
	strips []stripInfo,
	idxs []int,
	qPa float64,
	stiff []StationStiffness,
	stations []SpanStationResult,
) {
	m := len(idxs)
	if m == 0 {
		return
	}

	// Compute section lift per unit span l(y) [N/m] and torque per unit span t_ea(y) [N*m/m]
	// directly from VLM panel delta-Cp and panel collocation/quarter-chord moment arms.
	lSpan := make([]float64, m)
	mEA := make([]float64, m)
	absY := make([]float64, m)
	dy := make([]float64, m)
	prop := make([]StationStiffness, m)

	for k, si := range idxs {
		st := strips[si]
		absY[k] = math.Abs(st.y)
		prop[k] = interpStiffness(stiff, absY[k])

		var spanW float64
		var liftN, momentEANm float64
		for _, pi := range st.panelIdxs {
			p := mesh.Panels[pi]
			if p.Span > spanW {
				spanW = p.Span
			}
			df := qPa * sol.PanelDCp[pi] * p.Area // Upward panel lift [N]
			liftN += df
			// Panel lift acts at bound vortex midpoint (1/4 panel chord).
			xLoad := 0.5 * (p.BoundA.X + p.BoundB.X)
			// Nose-up moment about elastic axis: positive when load is forward of EA (xLoad < xEA).
			momentEANm += df * (st.xEA - xLoad)
		}
		if spanW < 1e-6 {
			spanW = 0.05
		}
		dy[k] = spanW
		lSpan[k] = liftN / spanW
		// Add section Cm_ac contribution (nose-up positive).
		mEA[k] = momentEANm/spanW + qPa*st.chord*st.chord*prop[k].CmAC
	}

	// Tip-to-root integration for shear V(y), bending moment M_b(y), and torsion T(y).
	shear := make([]float64, m)
	bend := make([]float64, m)
	torque := make([]float64, m)

	for k := m - 1; k >= 0; k-- {
		sweep := strips[idxs[k]].sweepRad
		cosL := math.Max(0.25, math.Cos(sweep))
		ds := dy[k] / cosL

		if k == m-1 {
			shear[k] = 0.5 * lSpan[k] * dy[k]
			bend[k] = 0.25 * lSpan[k] * dy[k] * ds
			torque[k] = 0.5 * mEA[k] * dy[k] * cosL
		} else {
			yNext := absY[k+1]
			dYSeg := math.Max(1e-6, yNext-absY[k])
			dSSeg := dYSeg / cosL
			lAvg := 0.5 * (lSpan[k] + lSpan[k+1])
			mAvg := 0.5 * (mEA[k] + mEA[k+1])

			shear[k] = shear[k+1] + lAvg*dYSeg
			bend[k] = bend[k+1] + shear[k+1]*dSSeg + 0.5*lAvg*dYSeg*dSSeg
			// Streamwise torque projects onto the swept elastic axis by cos(sweep).
			torque[k] = torque[k+1] + mAvg*dYSeg*cosL
		}
	}

	// Root-to-tip integration along elastic axis for bending slope phi_b, deflection w, and torsion theta_t.
	phiB := make([]float64, m)
	wDefl := make([]float64, m)
	thetaT := make([]float64, m)

	for k := 0; k < m; k++ {
		sweep := strips[idxs[k]].sweepRad
		cosL := math.Max(0.25, math.Cos(sweep))
		ei := math.Max(1.0, prop[k].EI)
		gj := math.Max(1.0, prop[k].GJ)

		if k == 0 {
			ds0 := absY[0] / cosL
			curv0 := bend[0] / ei
			twRate0 := torque[0] / gj
			phiB[0] = curv0 * ds0
			wDefl[0] = 0.5 * curv0 * ds0 * ds0
			thetaT[0] = twRate0 * ds0
		} else {
			dYSeg := math.Max(1e-6, absY[k]-absY[k-1])
			dSSeg := dYSeg / cosL
			curvPrev := bend[k-1] / math.Max(1.0, prop[k-1].EI)
			curvCurr := bend[k] / ei
			twPrev := torque[k-1] / math.Max(1.0, prop[k-1].GJ)
			twCurr := torque[k] / gj

			phiB[k] = phiB[k-1] + 0.5*(curvPrev+curvCurr)*dSSeg
			wDefl[k] = wDefl[k-1] + 0.5*(phiB[k-1]+phiB[k])*dSSeg
			thetaT[k] = thetaT[k-1] + 0.5*(twPrev+twCurr)*dSSeg
		}

		// Classical swept-wing streamwise elastic twist kinematic relation:
		//   delta_theta_stream = theta_t * cos(Lambda) - phi_b * sin(Lambda)
		// Swept-back (Lambda > 0) upward bending (phi_b > 0) causes wash-out (delta_theta < 0).
		// Swept-forward (Lambda < 0) upward bending (phi_b > 0) causes wash-in (delta_theta > 0).
		sinL := math.Sin(sweep)
		dThetaStream := thetaT[k]*cosL - phiB[k]*sinL

		si := idxs[k]
		stations[si].DeflectionM = wDefl[k]
		stations[si].BendingSlopeRad = phiB[k]
		stations[si].TorsionTwistRad = thetaT[k]
		stations[si].ElasticTwistRad = dThetaStream
		stations[si].ElasticTwistDeg = dThetaStream * 180.0 / math.Pi
		stations[si].ShearN = shear[k]
		stations[si].BendNm = bend[k]
		stations[si].TorqueNm = torque[k]
	}
}

func estimateDivergenceQ(mesh *aero.VLMMesh, stiff []StationStiffness, clAlpha float64) float64 {
	if len(stiff) == 0 || mesh == nil {
		return math.Inf(1)
	}
	bHalf := 0.5 * math.Max(mesh.Ref.BRef, 0.5)
	cRef := math.Max(mesh.Ref.CRef, 0.1)
	// Use mid-semi-span representative stiffness.
	mid := interpStiffness(stiff, 0.5*bHalf)
	eFrac := mid.ElasticAxisFrac - mid.AeroCenterFrac
	// Account for forward-sweep bending-torsion divergence lowering effective q_D.
	if mid.SweepRad < -0.05 {
		// Approximate forward-sweep effective divergence offset from bending wash-in.
		bendCoupling := 0.15 * math.Sin(-mid.SweepRad) * (mid.GJ / math.Max(mid.EI, 1.0)) * (bHalf / cRef)
		eFrac = math.Max(eFrac, 0.05) + bendCoupling
	}
	if clAlpha <= 0.5 {
		clAlpha = 2.0 * math.Pi
	}
	res := structures.ComputeStaticAeroelastic(structures.DivergenceSpec{
		SpanHalfM: bHalf,
		ChordM:    cRef,
		GJ:        mid.GJ,
		CLAlpha:   clAlpha,
		EFrac:     eFrac,
	}, 1.225)
	return res.QDivergencePa
}

// Solve runs the coupled Two-Way Static Aeroelastic FSI solver on mesh.
func Solve(ctx context.Context, mesh *aero.VLMMesh, cfg Config, opts ...aero.SolveOption) (*Result, error) {
	if mesh == nil || len(mesh.Panels) == 0 {
		return nil, errors.New("fsi: empty VLM mesh")
	}
	if cfg.DynamicQPa < 0 {
		return nil, errors.New("fsi: dynamic pressure must be non-negative")
	}
	if cfg.MaxIter <= 0 {
		cfg.MaxIter = 50
	}
	if cfg.TolRad <= 0 {
		cfg.TolRad = 1e-5
	}
	if cfg.RelaxInit <= 0 || cfg.RelaxInit > 1.0 {
		cfg.RelaxInit = 0.6
	}
	if cfg.RhoKgM3 <= 0 {
		cfg.RhoKgM3 = 1.225
	}

	strips := extractStrips(mesh, cfg.Stiffness)
	nStrips := len(strips)
	baseTwist := make([]float64, nStrips)
	if len(cfg.BaseTwist) == nStrips {
		copy(baseTwist, cfg.BaseTwist)
	}

	// Split strips into starboard (y >= 0) and port (y < 0) ordered root -> tip.
	var stbdIdxs, portIdxs []int
	for i, st := range strips {
		if st.y >= 0 {
			stbdIdxs = append(stbdIdxs, i)
		} else {
			portIdxs = append(portIdxs, i)
		}
	}
	sort.Slice(stbdIdxs, func(i, j int) bool { return strips[stbdIdxs[i]].y < strips[stbdIdxs[j]].y })
	sort.Slice(portIdxs, func(i, j int) bool { return math.Abs(strips[portIdxs[i]].y) < math.Abs(strips[portIdxs[j]].y) })

	// Solve rigid baseline (with baseTwist applied if any).
	rigidMesh := cloneMeshWithTwist(mesh, strips, baseTwist)
	rigidSol, err := l2.Solve(ctx, rigidMesh, cfg.VLM, opts...)
	if err != nil {
		return nil, err
	}

	// Build strip -> rigid Cl lookup.
	rigidClMap := extractStripCl(rigidMesh, rigidSol, strips)

	stations := make([]SpanStationResult, nStrips)
	for i, st := range strips {
		stations[i] = SpanStationResult{
			Y:       st.y,
			Chord:   st.chord,
			RigidCl: rigidClMap[i],
		}
	}

	// Zero dynamic pressure => rigid solution identically.
	if cfg.DynamicQPa == 0 {
		for i := range stations {
			stations[i].ElasticCl = stations[i].RigidCl
		}
		return &Result{
			Converged:        true,
			Iterations:       1,
			DynamicQPa:       0,
			QDivergenceEstPa: estimateDivergenceQ(mesh, cfg.Stiffness, 5.0),
			RigidCL:          rigidSol.CL,
			ElasticCL:        rigidSol.CL,
			CLRatio:          1.0,
			RigidCm:          rigidSol.Cm,
			ElasticCm:        rigidSol.Cm,
			RigidClRoll:      rigidSol.Cl,
			ElasticClRoll:    rigidSol.Cl,
			Stations:         stations,
			RigidSol:         rigidSol,
			ElasticSol:       rigidSol,
		}, nil
	}

	// Estimate static divergence dynamic pressure.
	clAlpha := rigidSol.Derivs.CLAlpha
	if clAlpha <= 0.5 {
		clAlpha = 2.0 * math.Pi * (mesh.Ref.BRef * mesh.Ref.BRef / math.Max(mesh.Ref.SRef, 0.1)) /
			(2.0 + (mesh.Ref.BRef * mesh.Ref.BRef / math.Max(mesh.Ref.SRef, 0.1)))
	}
	qDivEst := estimateDivergenceQ(mesh, cfg.Stiffness, clAlpha)
	divRatio := 0.0
	if !math.IsInf(qDivEst, 1) && qDivEst > 0 {
		divRatio = cfg.DynamicQPa / qDivEst
	}

	// Coupled FSI fixed-point iteration with Aitken delta-squared relaxation.
	thetaCurr := make([]float64, nStrips)
	prevRes := make([]float64, nStrips)
	omega := cfg.RelaxInit
	useAitken := cfg.UseAitken

	var elasticSol *l2.Solution
	converged := false
	diverged := false
	finalMaxDTheta := 0.0
	iters := 0

	totalTwist := make([]float64, nStrips)
	currRes := make([]float64, nStrips)

	for iter := 1; iter <= cfg.MaxIter; iter++ {
		if ctx != nil && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		iters = iter

		for i := 0; i < nStrips; i++ {
			totalTwist[i] = baseTwist[i] + thetaCurr[i]
		}
		iterMesh := cloneMeshWithTwist(mesh, strips, totalTwist)
		sol, err := l2.Solve(ctx, iterMesh, cfg.VLM, opts...)
		if err != nil {
			return nil, err
		}
		elasticSol = sol

		// Structural solve under current aerodynamic loads.
		integrateHalfWingBeam(iterMesh, sol, strips, stbdIdxs, cfg.DynamicQPa, cfg.Stiffness, stations)
		integrateHalfWingBeam(iterMesh, sol, strips, portIdxs, cfg.DynamicQPa, cfg.Stiffness, stations)

		maxDiff := 0.0
		maxAbsTwist := 0.0
		for i := 0; i < nStrips; i++ {
			thetaRaw := stations[i].ElasticTwistRad
			currRes[i] = thetaRaw - thetaCurr[i]
			if d := math.Abs(currRes[i]); d > maxDiff {
				maxDiff = d
			}
			if a := math.Abs(thetaRaw); a > maxAbsTwist {
				maxAbsTwist = a
			}
		}
		finalMaxDTheta = maxDiff

		// Divergence guard: twist exceeding 45 deg (0.785 rad) indicates static divergence.
		if maxAbsTwist > 0.785 || math.IsNaN(maxAbsTwist) || math.IsInf(maxAbsTwist, 0) {
			diverged = true
			break
		}

		if maxDiff < cfg.TolRad {
			converged = true
			for i := 0; i < nStrips; i++ {
				thetaCurr[i] = stations[i].ElasticTwistRad
			}
			break
		}

		// Aitken dynamic relaxation update (from iteration 2 onward).
		if useAitken && iter >= 2 {
			var num, den float64
			for i := 0; i < nStrips; i++ {
				dr := currRes[i] - prevRes[i]
				num += prevRes[i] * dr
				den += dr * dr
			}
			if den > 1e-20 {
				omega = -omega * (num / den)
				if omega < 0.1 {
					omega = 0.1
				} else if omega > 1.0 {
					omega = 1.0
				}
			}
		}

		for i := 0; i < nStrips; i++ {
			thetaCurr[i] += omega * currRes[i]
			prevRes[i] = currRes[i]
		}
	}

	elasticClMap := extractStripCl(mesh, elasticSol, strips)
	maxDefl := 0.0
	maxTwistDeg := 0.0
	for i := range stations {
		stations[i].ElasticCl = elasticClMap[i]
		if math.Abs(stations[i].DeflectionM) > math.Abs(maxDefl) {
			maxDefl = stations[i].DeflectionM
		}
		if math.Abs(stations[i].ElasticTwistDeg) > maxTwistDeg {
			maxTwistDeg = math.Abs(stations[i].ElasticTwistDeg)
		}
	}

	clRatio := 1.0
	if math.Abs(rigidSol.CL) > 1e-9 && elasticSol != nil {
		clRatio = elasticSol.CL / rigidSol.CL
	}
	divWarn := diverged || divRatio >= 0.85

	return &Result{
		Converged:             converged,
		Diverged:              diverged,
		DivergenceWarning:     divWarn,
		Iterations:            iters,
		FinalMaxDThetaRad:     finalMaxDTheta,
		DynamicQPa:            cfg.DynamicQPa,
		QDivergenceEstPa:      qDivEst,
		DivergenceRatio:       divRatio,
		RigidCL:               rigidSol.CL,
		ElasticCL:             elasticSol.CL,
		CLRatio:               clRatio,
		RigidCm:               rigidSol.Cm,
		ElasticCm:             elasticSol.Cm,
		RigidClRoll:           rigidSol.Cl,
		ElasticClRoll:         elasticSol.Cl,
		MaxTipDeflectionM:     maxDefl,
		MaxAbsElasticTwistDeg: maxTwistDeg,
		Stations:              stations,
		RigidSol:              rigidSol,
		ElasticSol:            elasticSol,
	}, nil
}

func extractStripCl(mesh *aero.VLMMesh, sol *l2.Solution, strips []stripInfo) []float64 {
	out := make([]float64, len(strips))
	if sol == nil {
		return out
	}
	for si, st := range strips {
		var gammaSum float64
		for _, pi := range st.panelIdxs {
			gammaSum += sol.Gamma[pi]
		}
		if st.chord > 1e-9 {
			out[si] = 2.0 * gammaSum / st.chord
		}
	}
	return out
}

// SolveJigTwist performs inverse aeroelastic design to compute the exact unloaded
// manufacturing jig twist theta_jig(y) such that at the given cruise dynamic pressure,
// theta_jig(y) + delta_theta_elastic(y) equals the target cruise aerodynamic twist
// (zero twist relative to the input cruise mesh), recovering target rigid cruise CL!
func SolveJigTwist(ctx context.Context, targetCruiseMesh *aero.VLMMesh, cfg Config, opts ...aero.SolveOption) (*JigTwistResult, error) {
	if targetCruiseMesh == nil || len(targetCruiseMesh.Panels) == 0 {
		return nil, errors.New("fsi: empty target cruise mesh")
	}
	strips := extractStrips(targetCruiseMesh, cfg.Stiffness)
	nStrips := len(strips)

	// Target rigid cruise CL on the design cruise shape.
	targetSol, err := l2.Solve(ctx, targetCruiseMesh, cfg.VLM, opts...)
	if err != nil {
		return nil, err
	}
	targetCL := targetSol.CL

	jig := make([]float64, nStrips)
	var lastFSI *Result
	converged := false
	iters := 0
	const maxOuter = 20
	tol := cfg.TolRad
	if tol <= 0 {
		tol = 1e-5
	}

	for iter := 1; iter <= maxOuter; iter++ {
		iters = iter
		iterCfg := cfg
		iterCfg.BaseTwist = append([]float64(nil), jig...)
		fsiRes, err := Solve(ctx, targetCruiseMesh, iterCfg, opts...)
		if err != nil {
			return nil, err
		}
		lastFSI = fsiRes
		if fsiRes.Diverged {
			break
		}

		// Target condition: jig[i] + elasticTwist[i] = 0 => jig_new[i] = -elasticTwist[i].
		maxErr := 0.0
		for i := 0; i < nStrips; i++ {
			net := jig[i] + fsiRes.Stations[i].ElasticTwistRad
			if math.Abs(net) > maxErr {
				maxErr = math.Abs(net)
			}
			jig[i] -= 0.85 * net
		}
		if maxErr < tol*5.0 {
			converged = true
			break
		}
	}

	// Final verification pass with converged jig twist.
	finalCfg := cfg
	finalCfg.BaseTwist = jig
	finalFSI, err := Solve(ctx, targetCruiseMesh, finalCfg, opts...)
	if err != nil {
		return nil, err
	}
	lastFSI = finalFSI

	stripY := make([]float64, nStrips)
	jigDeg := make([]float64, nStrips)
	elDeg := make([]float64, nStrips)
	netDeg := make([]float64, nStrips)
	for i := 0; i < nStrips; i++ {
		stripY[i] = strips[i].y
		jigDeg[i] = jig[i] * 180.0 / math.Pi
		elDeg[i] = lastFSI.Stations[i].ElasticTwistDeg
		netDeg[i] = jigDeg[i] + elDeg[i]
	}

	relErr := 0.0
	if math.Abs(targetCL) > 1e-9 {
		relErr = math.Abs(lastFSI.ElasticCL-targetCL) / math.Abs(targetCL)
	}
	if relErr < 0.005 {
		converged = true
	}

	return &JigTwistResult{
		Converged:         converged,
		Iterations:        iters,
		TargetCL:          targetCL,
		AchievedElasticCL: lastFSI.ElasticCL,
		RelativeCLError:   relErr,
		StripY:            stripY,
		JigTwistRad:       jig,
		JigTwistDeg:       jigDeg,
		CruiseElasticDeg:  elDeg,
		NetCruiseTwistDeg: netDeg,
		CruiseFSI:         lastFSI,
	}, nil
}

// ComputeAileronEffectiveness evaluates the aeroelastic aileron control effectiveness
// ratio eta_ail(q) = (dCl/d_delta_a)_elastic / (dCl/d_delta_a)_rigid using central
// finite differences around the current control state.
func ComputeAileronEffectiveness(ctx context.Context, mesh *aero.VLMMesh, cfg Config, deltaRad float64, opts ...aero.SolveOption) (*AileronEffectivenessResult, error) {
	if deltaRad <= 0 {
		deltaRad = 2.0 * math.Pi / 180.0 // 2 deg perturbation
	}
	slot := cfg.AileronSlot
	if slot == 0 {
		slot = model.SlotAileron
	}

	cfgPlus := cfg
	cfgPlus.VLM.Controls[slot] += deltaRad
	resPlus, err := Solve(ctx, mesh, cfgPlus, opts...)
	if err != nil {
		return nil, err
	}

	cfgMinus := cfg
	cfgMinus.VLM.Controls[slot] -= deltaRad
	resMinus, err := Solve(ctx, mesh, cfgMinus, opts...)
	if err != nil {
		return nil, err
	}

	rigidDeriv := (resPlus.RigidClRoll - resMinus.RigidClRoll) / (2.0 * deltaRad)
	elasticDeriv := (resPlus.ElasticClRoll - resMinus.ElasticClRoll) / (2.0 * deltaRad)

	eta := 1.0
	if math.Abs(rigidDeriv) > 1e-9 {
		eta = elasticDeriv / rigidDeriv
	}
	return &AileronEffectivenessResult{
		DynamicQPa:          cfg.DynamicQPa,
		DeltaAileronRad:     deltaRad,
		RigidClDeltaA:       rigidDeriv,
		ElasticClDeltaA:     elasticDeriv,
		EffectivenessRatio:  eta,
		ControlReversalFlag: eta <= 0,
	}, nil
}
