package wake

import (
	"errors"
	"math"
	"sort"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
)

// RollUpConfig configures spatial-marching Trefftz-plane wake roll-up and
// tip-vortex trajectory tracking.
type RollUpConfig struct {
	Alpha              float64   // Freestream angle of attack [rad]
	DownstreamSpanMult float64   // Downstream march distance in multiples of BRef (default 2.0)
	NumSteps           int       // Spatial RK2/RK4 march steps (default 24)
	CoreRadiusFrac     float64   // Viscous core radius / BRef for wake roll-up (default 0.025)
	CoreModel          CoreModel // CoreVatistas (default) or CoreRankine
	UseRK4             bool      // True for 4th-order Runge-Kutta wake convection (default true)
}

// TipVortexStation records the rolled-up tip-vortex core centroid at axial station X.
type TipVortexStation struct {
	XM          float64
	YM          float64
	ZM          float64
	CoreRadiusM float64
}

// TipVortexTrack holds circulation and trajectory of one rolled-up wingtip vortex.
type TipVortexTrack struct {
	Side     string // "left" (-Y) or "right" (+Y)
	GammaTip float64
	Stations []TipVortexStation
}

// WakeRollUpResult holds Trefftz far-field induced drag, rolled-up wake filament
// coordinates across downstream planes, and left/right tip-vortex core tracks.
type WakeRollUpResult struct {
	CL         float64
	CDiTrefftz float64
	OswaldE    float64
	NodeX      []float64   // Axial stations [0..NumSteps] in CAD meters
	NodeY      [][]float64 // NodeY[step][vortexIdx]
	NodeZ      [][]float64 // NodeZ[step][vortexIdx]
	StripGamma []float64   // Spanwise strip bound circulation (unit V_inf)
	TrailGamma []float64   // Discrete trailed filament strengths dGamma_m (sum == 0)
	LeftTip    TipVortexTrack
	RightTip   TipVortexTrack
}

// RollUpWake computes exact far-field Trefftz-plane CL, CDi, and Oswald span
// efficiency, then spatially marches the trailing vortex sheet downstream to
// capture wake roll-up and Betz tip-vortex core trajectories.
func RollUpWake(mesh *aero.VLMMesh, gamma []float64, cfg RollUpConfig) (*WakeRollUpResult, error) {
	if mesh == nil || len(mesh.Panels) == 0 {
		return nil, errors.New("wake: empty VLM mesh")
	}
	if len(gamma) != len(mesh.Panels) {
		return nil, errors.New("wake: gamma length must match len(mesh.Panels)")
	}
	for _, g := range gamma {
		if !isFinite(g) {
			return nil, errors.New("wake: non-finite circulation in RollUpWake")
		}
	}
	if !isFinite(cfg.Alpha) || !isFinite(cfg.DownstreamSpanMult) || !isFinite(cfg.CoreRadiusFrac) {
		return nil, errors.New("wake: non-finite RollUpConfig parameter")
	}

	sRef := math.Max(1e-6, mesh.Ref.SRef)
	bRef := math.Max(1e-6, mesh.Ref.BRef)
	spanMult := cfg.DownstreamSpanMult
	if spanMult <= 0 {
		spanMult = 2.0
	}
	nSteps := cfg.NumSteps
	if nSteps < 2 {
		nSteps = 24
	}
	coreFrac := cfg.CoreRadiusFrac
	if coreFrac <= 0 {
		coreFrac = 0.025
	}
	rc0 := math.Max(1e-3, coreFrac*bRef)

	// Group panels into spanwise strips keyed by (SurfaceID, SpanIdx).
	type stripKey struct{ surf, span int }
	type stripRec struct {
		surf           int
		span           int
		ay, az, by, bz float64
		teX            float64
		my, mz         float64
		ny, nz, ds     float64
		gamma          float64
	}
	idxMap := make(map[stripKey]int, max(1, mesh.NumStrips))
	strips := make([]stripRec, 0, max(1, mesh.NumStrips))
	var maxTEX float64
	hasTE := false

	for i, p := range mesh.Panels {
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
			strips = append(strips, stripRec{
				surf: p.SurfaceID, span: p.SpanIdx,
				ay: ay, az: az, by: by, bz: bz,
				my: 0.5 * (ay + by), mz: 0.5 * (az + bz),
				ny: ny, nz: nz, ds: ds,
			})
		}
		strips[idx].gamma += gamma[i]
		teX := 0.5 * (p.P2.X + p.P3.X)
		if !hasTE || teX > maxTEX {
			maxTEX = teX
			hasTE = true
		}
		if teX > strips[idx].teX {
			strips[idx].teX = teX
		}
	}

	// Sort primary surface strips from -Y to +Y.
	sort.Slice(strips, func(i, j int) bool {
		if strips[i].surf != strips[j].surf {
			return strips[i].surf < strips[j].surf
		}
		return strips[i].my < strips[j].my
	})

	// 1. Far-field Trefftz-plane CL, CDi, and Oswald efficiency e.
	var liftSum, diTrefftz float64
	minZ, maxZ := math.Inf(1), math.Inf(-1)
	for k := range strips {
		sk := &strips[k]
		if sk.ds < 1e-12 {
			continue
		}
		// Projected vertical lifting contribution per unit q_inf (q_inf = 0.5 for unit V_inf)
		liftSum += sk.gamma * (sk.by - sk.ay)
		if sk.az < minZ {
			minZ = sk.az
		}
		if sk.bz > maxZ {
			maxZ = sk.bz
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
		diTrefftz += -0.5 * sk.gamma * wn * sk.ds
	}

	invQS := 1.0 / (0.5 * sRef)
	cl := liftSum * invQS
	cdi := math.Max(0, diTrefftz*invQS)
	ar := (bRef * bRef) / sRef
	var oswald float64
	isPlanar := (maxZ - minZ) <= 0.10*bRef
	if cdi > 1e-9 && ar > 0 {
		oswald = (cl * cl) / (math.Pi * ar * cdi)
		if isPlanar && oswald > 1.0 {
			oswald = 1.0
			cdi = (cl * cl) / (math.Pi * ar)
		}
	}

	// 2. Construct discrete trailed wake vortex nodes across primary surface junctions.
	// For contiguous strips s_0..s_{K-1}, node 0 is at A_0 with -Gamma_0, interior nodes m
	// carry (Gamma_{m-1} - Gamma_m) along +X aft, and node K carries +Gamma_{K-1}.
	// Wait: check horseshoe sign in CAD (+X aft, +Y right, +Z up):
	// Strip k has bound vortex A_k (-Y) -> B_k (+Y) of strength +Gamma_k, so its right leg
	// at B_k points along +X with circulation +Gamma_k, and its left leg at A_k points along +X
	// with circulation -Gamma_k!
	var nodeY0, nodeZ0, trailG, stripG []float64
	for i := 0; i < len(strips); {
		j := i + 1
		for j < len(strips) && strips[j].surf == strips[i].surf {
			j++
		}
		sub := strips[i:j]
		nodeY0 = append(nodeY0, sub[0].ay)
		nodeZ0 = append(nodeZ0, sub[0].az)
		trailG = append(trailG, -sub[0].gamma)
		stripG = append(stripG, sub[0].gamma)
		for k := 0; k < len(sub)-1; k++ {
			nodeY0 = append(nodeY0, 0.5*(sub[k].by+sub[k+1].ay))
			nodeZ0 = append(nodeZ0, 0.5*(sub[k].bz+sub[k+1].az))
			trailG = append(trailG, sub[k].gamma-sub[k+1].gamma)
			stripG = append(stripG, sub[k+1].gamma)
		}
		last := sub[len(sub)-1]
		nodeY0 = append(nodeY0, last.by)
		nodeZ0 = append(nodeZ0, last.bz)
		trailG = append(trailG, +last.gamma)
		i = j
	}

	nVort := len(trailG)
	dx := (spanMult * bRef) / float64(nSteps)
	tanAlpha := math.Tan(math.Max(-0.6, math.Min(0.6, cfg.Alpha)))

	nodeX := make([]float64, nSteps+1)
	nodeY := make([][]float64, nSteps+1)
	nodeZ := make([][]float64, nSteps+1)
	nodeYSlab := make([]float64, (nSteps+1)*nVort)
	nodeZSlab := make([]float64, (nSteps+1)*nVort)
	nodeX[0] = maxTEX
	nodeY[0] = nodeYSlab[:nVort:nVort]
	nodeZ[0] = nodeZSlab[:nVort:nVort]
	copy(nodeY[0], nodeY0)
	copy(nodeZ[0], nodeZ0)

	trailGInv2Pi := make([]float64, nVort)
	for i := 0; i < nVort; i++ {
		trailGInv2Pi[i] = trailG[i] * inv2Pi
	}

	// 2D crossflow Biot-Savart velocity (v_y, v_z) in the Trefftz YZ plane.
	// Exploits pairwise antisymmetry (dy_ba = -dy_ab, dz_ba = -dz_ab, same denom)
	// to halve math.Sqrt and division calls with identical physics.
	isRankine := cfg.CoreModel == CoreRankine
	evalCrossflow := func(y, z []float64, rc float64, vy, vz []float64) {
		rc2 := rc * rc
		rc4 := rc2 * rc2
		for a := 0; a < nVort; a++ {
			vy[a] = 0
			vz[a] = tanAlpha
		}
		for a := 0; a < nVort; a++ {
			ya, za := y[a], z[a]
			ga := trailGInv2Pi[a]
			var uY, uZ float64
			for b := a + 1; b < nVort; b++ {
				gb := trailGInv2Pi[b]
				if ga == 0 && gb == 0 {
					continue
				}
				dy := ya - y[b]
				dz := za - z[b]
				r2 := dy*dy + dz*dz
				var denom float64
				if isRankine {
					denom = r2
					if rc2 > denom {
						denom = rc2
					}
				} else {
					denom = math.Sqrt(r2*r2 + rc4)
				}
				if denom < 1e-20 {
					continue
				}
				invDenom := 1.0 / denom
				if gb != 0 {
					facB := gb * invDenom
					uY += -dz * facB
					uZ += dy * facB
				}
				if ga != 0 {
					facA := ga * invDenom
					vy[b] += dz * facA
					vz[b] += -dy * facA
				}
			}
			vy[a] += uY
			vz[a] += uZ
		}
	}

	scratch := make([]float64, 10*nVort)
	vy1, vz1 := scratch[0*nVort:1*nVort], scratch[1*nVort:2*nVort]
	vy2, vz2 := scratch[2*nVort:3*nVort], scratch[3*nVort:4*nVort]
	vy3, vz3 := scratch[4*nVort:5*nVort], scratch[5*nVort:6*nVort]
	vy4, vz4 := scratch[6*nVort:7*nVort], scratch[7*nVort:8*nVort]
	yTmp, zTmp := scratch[8*nVort:9*nVort], scratch[9*nVort:10*nVort]

	useRK4 := cfg.UseRK4 || (!cfg.UseRK4 && cfg.NumSteps == 0)
	for step := 0; step < nSteps; step++ {
		xNow := nodeX[step]
		// Mild Squire turbulent core growth downstream: r_c(x) = sqrt(rc0^2 + 0.0008 * dx_tot * bRef)
		rcNow := math.Sqrt(rc0*rc0 + 0.0008*float64(step)*dx*bRef)
		yCur, zCur := nodeY[step], nodeZ[step]
		off := (step + 1) * nVort
		yNext := nodeYSlab[off : off+nVort : off+nVort]
		zNext := nodeZSlab[off : off+nVort : off+nVort]

		evalCrossflow(yCur, zCur, rcNow, vy1, vz1)
		if useRK4 {
			for i := 0; i < nVort; i++ {
				yTmp[i] = yCur[i] + 0.5*dx*vy1[i]
				zTmp[i] = zCur[i] + 0.5*dx*vz1[i]
			}
			evalCrossflow(yTmp, zTmp, rcNow, vy2, vz2)
			for i := 0; i < nVort; i++ {
				yTmp[i] = yCur[i] + 0.5*dx*vy2[i]
				zTmp[i] = zCur[i] + 0.5*dx*vz2[i]
			}
			evalCrossflow(yTmp, zTmp, rcNow, vy3, vz3)
			for i := 0; i < nVort; i++ {
				yTmp[i] = yCur[i] + dx*vy3[i]
				zTmp[i] = zCur[i] + dx*vz3[i]
			}
			evalCrossflow(yTmp, zTmp, rcNow, vy4, vz4)
			for i := 0; i < nVort; i++ {
				yNext[i] = yCur[i] + (dx/6.0)*(vy1[i]+2*vy2[i]+2*vy3[i]+vy4[i])
				zNext[i] = zCur[i] + (dx/6.0)*(vz1[i]+2*vz2[i]+2*vz3[i]+vz4[i])
			}
		} else {
			// RK2 midpoint
			for i := 0; i < nVort; i++ {
				yTmp[i] = yCur[i] + 0.5*dx*vy1[i]
				zTmp[i] = zCur[i] + 0.5*dx*vz1[i]
			}
			evalCrossflow(yTmp, zTmp, rcNow, vy2, vz2)
			for i := 0; i < nVort; i++ {
				yNext[i] = yCur[i] + dx*vy2[i]
				zNext[i] = zCur[i] + dx*vz2[i]
			}
		}
		nodeX[step+1] = xNow + dx
		nodeY[step+1] = yNext
		nodeZ[step+1] = zNext
	}

	// 3. Extract Betz circulation-weighted left (-Y) and right (+Y) tip-vortex trajectories.
	leftTrack := TipVortexTrack{Side: "left", Stations: make([]TipVortexStation, nSteps+1)}
	rightTrack := TipVortexTrack{Side: "right", Stations: make([]TipVortexStation, nSteps+1)}
	var gLeft, gRight float64
	for m, g := range trailG {
		if nodeY0[m] < -1e-9 {
			gLeft += g
		} else if nodeY0[m] > 1e-9 {
			gRight += g
		}
	}
	leftTrack.GammaTip = gLeft
	rightTrack.GammaTip = gRight

	for k := 0; k <= nSteps; k++ {
		rcNow := math.Sqrt(rc0*rc0 + 0.0008*float64(k)*dx*bRef)
		var wyL, wzL, wSumL, wyR, wzR, wSumR float64
		for m, g := range trailG {
			w := math.Abs(g)
			if nodeY0[m] < -1e-9 {
				wyL += w * nodeY[k][m]
				wzL += w * nodeZ[k][m]
				wSumL += w
			} else if nodeY0[m] > 1e-9 {
				wyR += w * nodeY[k][m]
				wzR += w * nodeZ[k][m]
				wSumR += w
			}
		}
		yL, zL := -0.5*bRef, 0.0
		if wSumL > 1e-12 {
			yL, zL = wyL/wSumL, wzL/wSumL
		}
		yR, zR := +0.5*bRef, 0.0
		if wSumR > 1e-12 {
			yR, zR = wyR/wSumR, wzR/wSumR
		}
		leftTrack.Stations[k] = TipVortexStation{XM: nodeX[k], YM: yL, ZM: zL, CoreRadiusM: rcNow}
		rightTrack.Stations[k] = TipVortexStation{XM: nodeX[k], YM: yR, ZM: zR, CoreRadiusM: rcNow}
	}

	return &WakeRollUpResult{
		CL:         cl,
		CDiTrefftz: cdi,
		OswaldE:    oswald,
		NodeX:      nodeX,
		NodeY:      nodeY,
		NodeZ:      nodeZ,
		StripGamma: stripG,
		TrailGamma: trailG,
		LeftTip:    leftTrack,
		RightTip:   rightTrack,
	}, nil
}
