package aeroelastic

import (
	"context"
	"errors"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l2"
	"github.com/NullPunktsystems/Aperture/pkg/aero/linalg"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// RollEffectivenessAtQ evaluates antisymmetric elastic-to-rigid aileron roll
// effectiveness Cl_da_elastic(q) / Cl_da_rigid at dynamic pressure qPa [Pa].
func (w *Workbench) RollEffectivenessAtQ(qPa float64) (ratio, clDaElastic, clDaRigid float64, err error) {
	if w == nil {
		return 0, 0, 0, errors.New("aeroelastic: nil Workbench")
	}
	if !isFinite(qPa) || qPa < 0 {
		return 0, 0, 0, errors.New("aeroelastic: invalid dynamic pressure")
	}
	m := w.m
	alphaAil := make([]float64, m)
	tAilPerQ := make([]float64, m)
	hasAil := false
	for i := 0; i < m; i++ {
		s := &w.st[i]
		if s.AileronWeight > 0 {
			hasAil = true
			alphaAil[i] = s.AileronWeight * (s.ClDeltaA / s.ClAlpha)
			areaI := s.ChordM * w.dy[i]
			tAilPerQ[i] = areaI * s.ChordM * s.CmDeltaA * s.AileronWeight * w.cosSweep
		}
	}
	if !hasAil {
		return 0, 0, 0, errors.New("aeroelastic: no stations have AileronWeight > 0")
	}

	// Rigid roll moment derivative Cl_da = 2 * sum_i (y_i * L_i_per_q) / (S_ref * b_ref)
	var mRollRigidPerQ float64
	for i := 0; i < m; i++ {
		var liPerQ float64
		for j := 0; j < m; j++ {
			liPerQ += w.kLAnti[i*m+j] * alphaAil[j]
		}
		mRollRigidPerQ += 2.0 * w.st[i].YM * liPerQ
	}
	denom := math.Max(1e-9, w.sRefFull*w.bRefFull)
	clDaRigid = mRollRigidPerQ / denom
	if math.Abs(clDaRigid) < 1e-12 {
		return 0, 0, 0, errors.New("aeroelastic: zero rigid aileron roll authority")
	}
	if qPa == 0 {
		return 1.0, clDaRigid, clDaRigid, nil
	}

	sys := make([]float64, m*m)
	rhs := make([]float64, m)
	for i := 0; i < m; i++ {
		var rVal float64
		for j := 0; j < m; j++ {
			val := -qPa * w.gAnti[i*m+j]
			if i == j {
				val += 1.0
			}
			sys[i*m+j] = val
			rVal += qPa * (w.cosSweep*w.fTT[i*m+j]*tAilPerQ[j] + w.gAnti[i*m+j]*alphaAil[j])
		}
		rhs[i] = rVal
	}
	lu, err := linalg.FactorLUInPlace(m, sys)
	if err != nil {
		return 0, 0, clDaRigid, err
	}
	thetaDA := make([]float64, m)
	lu.SolveInto(rhs, thetaDA)

	var mRollElPerQ float64
	for i := 0; i < m; i++ {
		var liPerQ float64
		for j := 0; j < m; j++ {
			liPerQ += w.kLAnti[i*m+j] * (alphaAil[j] + thetaDA[j])
		}
		mRollElPerQ += 2.0 * w.st[i].YM * liPerQ
	}
	clDaElastic = mRollElPerQ / denom
	ratio = clDaElastic / clDaRigid
	return ratio, clDaElastic, clDaRigid, nil
}

// SolveAileronReversal locates the dynamic pressure q_rev and airspeed V_rev at
// which elastic wing twist cancels rigid aileron roll power (Cl_da_elastic -> 0),
// and generates an airspeed sweep of roll effectiveness.
func (w *Workbench) SolveAileronReversal(nCurvePts int) (*ReversalResult, error) {
	if w == nil {
		return nil, errors.New("aeroelastic: nil Workbench")
	}
	if nCurvePts < 8 {
		nCurvePts = 25
	}
	_, _, clRigid, err := w.RollEffectivenessAtQ(0)
	if err != nil {
		return nil, err
	}

	qUpper := 1.0e7
	if !math.IsInf(w.qDivAnti, 1) && w.qDivAnti > 0 {
		qUpper = 0.992 * w.qDivAnti
	}

	found := false
	qLo, qHi := 0.0, 0.0
	qProbe := 50.0
	prevQ := 0.0
	for step := 0; step < 80; step++ {
		if qProbe > qUpper {
			qProbe = qUpper
		}
		rat, _, _, err := w.RollEffectivenessAtQ(qProbe)
		if err == nil && isFinite(rat) && rat <= 0 {
			found = true
			qLo, qHi = prevQ, qProbe
			break
		}
		if qProbe >= qUpper {
			break
		}
		prevQ = qProbe
		qProbe *= 1.35
	}

	res := &ReversalResult{
		FoundReversal:     found,
		QDivergenceAntiPa: w.qDivAnti,
		VDivergenceAntiMS: w.vDivAnti,
		ClDeltaRigid:      clRigid,
	}

	var qSweepMax float64
	if found {
		for iter := 0; iter < 60; iter++ {
			mid := 0.5 * (qLo + qHi)
			rat, _, _, err := w.RollEffectivenessAtQ(mid)
			if err != nil || rat <= 0 {
				qHi = mid
			} else {
				qLo = mid
			}
			if (qHi-qLo)/math.Max(1.0, mid) < 1e-10 {
				break
			}
		}
		qRev := 0.5 * (qLo + qHi)
		res.QReversalPa = qRev
		res.VReversalMS = math.Sqrt(2.0 * qRev / w.spec.RhoKgM3)
		qSweepMax = 1.20 * qRev
		if !math.IsInf(w.qDivAnti, 1) && qSweepMax > 0.96*w.qDivAnti {
			qSweepMax = 0.96 * w.qDivAnti
		}
	} else {
		res.QReversalPa = math.Inf(1)
		res.VReversalMS = math.Inf(1)
		qSweepMax = math.Min(qUpper, 2.5e5)
	}

	vMax := math.Sqrt(2.0 * qSweepMax / w.spec.RhoKgM3)
	res.Curve = make([]ReversalSample, 0, nCurvePts)
	for i := 0; i < nCurvePts; i++ {
		v := vMax * float64(i) / float64(nCurvePts-1)
		q := 0.5 * w.spec.RhoKgM3 * v * v
		rat, clEl, clR, err := w.RollEffectivenessAtQ(q)
		if err != nil || !isFinite(rat) {
			continue
		}
		res.Curve = append(res.Curve, ReversalSample{
			DynamicPressurePa:  q,
			AirspeedMS:         v,
			EffectivenessRatio: rat,
			ClDeltaElastic:     clEl,
			ClDeltaRigid:       clR,
		})
	}
	return res, nil
}

func buildAeroInfluence(ctx context.Context, spec WingSpec, st []BeamStation, edges []float64, betaPG float64) (cSym, cAnti []float64, err error) {
	m := len(st)
	cSym = make([]float64, m*m)
	cAnti = make([]float64, m*m)

	if spec.Disable3DVLM {
		for i := 0; i < m; i++ {
			cSym[i*m+i] = st[i].ClAlpha
			cAnti[i*m+i] = st[i].ClAlpha
		}
		return cSym, cAnti, nil
	}

	mesh := spec.VLMMesh
	if mesh == nil {
		tanL := math.Tan(spec.SweepEARad)
		panels := make([]aero.VLMPanel, 0, 2*m)
		var sTot, macNum float64
		for side := -1; side <= 1; side += 2 {
			for k := 0; k < m; k++ {
				idx := k
				if side < 0 {
					idx = m - 1 - k
				}
				var y0, y1 float64
				if side < 0 {
					y0 = -edges[idx+1]
					y1 = -edges[idx]
				} else {
					y0 = edges[idx]
					y1 = edges[idx+1]
				}
				c := st[idx].ChordM
				xEA0 := math.Abs(y0) * tanL
				xEA1 := math.Abs(y1) * tanL
				xLE0 := xEA0 - st[idx].XEAChordFrac*c
				xLE1 := xEA1 - st[idx].XEAChordFrac*c

				p0 := aeroPanelVec(xLE0, y0, 0)
				p1 := aeroPanelVec(xLE1, y1, 0)
				p2 := aeroPanelVec(xLE1+c, y1, 0)
				p3 := aeroPanelVec(xLE0+c, y0, 0)
				bA := p0.Lerp(p3, 0.25)
				bB := p1.Lerp(p2, 0.25)
				col := p0.Lerp(p3, 0.75).Lerp(p1.Lerp(p2, 0.75), 0.5)
				dy := y1 - y0
				panels = append(panels, aero.VLMPanel{
					SurfaceID:      0,
					SpanIdx:        len(panels),
					ChordIdx:       0,
					P0:             p0,
					P1:             p1,
					P2:             p2,
					P3:             p3,
					BoundA:         bA,
					BoundB:         bB,
					Collocation:    col,
					Normal:         aeroPanelVec(0, 0, 1),
					Area:           c * dy,
					Chord:          c,
					Span:           dy,
					ControlSlot:    -1,
					IsTrailingEdge: true,
				})
				sTot += c * dy
				macNum += c * c * dy
			}
		}
		mesh = &aero.VLMMesh{
			Name: spec.Name,
			Ref: aero.RefGeometry{
				SRef: sTot,
				BRef: 2.0 * spec.SpanHalfM,
				CRef: macNum / math.Max(1e-6, sTot),
			},
			Panels:    panels,
			NumStrips: 2 * m,
		}
	}

	nP := len(mesh.Panels)
	invBeta := 1.0 / betaPG
	aic := make([]float64, nP*nP)
	for i := 0; i < nP; i++ {
		pi := &mesh.Panels[i]
		px, py, pz := pi.Collocation.X*invBeta, pi.Collocation.Y, pi.Collocation.Z
		for j := 0; j < nP; j++ {
			pj := &mesh.Panels[j]
			rc := 1e-3 * math.Max(1e-3, pj.Span)
			vx, vy, vz := vlmHorseshoe(
				px, py, pz,
				pj.BoundA.X*invBeta, pj.BoundA.Y, pj.BoundA.Z,
				pj.BoundB.X*invBeta, pj.BoundB.Y, pj.BoundB.Z,
				rc*rc,
			)
			nrm := aeroPanelVec(pi.Normal.X*betaPG, pi.Normal.Y, pi.Normal.Z).Normalized()
			aic[i*nP+j] = vx*nrm.X + vy*nrm.Y + vz*nrm.Z
		}
	}
	_ = ctx
	_ = l2.FormHorseshoe

	lu, err := linalg.FactorLUInPlace(nP, aic)
	if err != nil {
		return nil, nil, err
	}

	panelSt := make([]int, nP)
	panelRight := make([]bool, nP)
	for pIdx, p := range mesh.Panels {
		yMid := 0.5 * (p.BoundA.Y + p.BoundB.Y)
		panelRight[pIdx] = yMid >= 0
		yAbs := math.Abs(yMid)
		bestK := 0
		bestD := math.Inf(1)
		for k := 0; k < m; k++ {
			if d := math.Abs(yAbs - st[k].YM); d < bestD {
				bestD = d
				bestK = k
			}
		}
		panelSt[pIdx] = bestK
	}

	rhs := make([]float64, nP)
	gam := make([]float64, nP)
	twoPiBeta := 2.0 * math.Pi / betaPG

	for j := 0; j < m; j++ {
		for pIdx := 0; pIdx < nP; pIdx++ {
			if panelSt[pIdx] == j {
				rhs[pIdx] = -1.0
			} else {
				rhs[pIdx] = 0
			}
		}
		lu.SolveInto(rhs, gam)
		for pIdx, g := range gam {
			if !panelRight[pIdx] {
				continue
			}
			i := panelSt[pIdx]
			scale := st[i].ClAlpha / twoPiBeta
			cSym[i*m+j] += scale * (2.0 * g / st[i].ChordM)
		}

		for pIdx := 0; pIdx < nP; pIdx++ {
			if panelSt[pIdx] == j {
				if panelRight[pIdx] {
					rhs[pIdx] = -1.0
				} else {
					rhs[pIdx] = +1.0
				}
			} else {
				rhs[pIdx] = 0
			}
		}
		lu.SolveInto(rhs, gam)
		for pIdx, g := range gam {
			if !panelRight[pIdx] {
				continue
			}
			i := panelSt[pIdx]
			scale := st[i].ClAlpha / twoPiBeta
			cAnti[i*m+j] += scale * (2.0 * g / st[i].ChordM)
		}
	}

	return cSym, cAnti, nil
}

func dominantDivergenceLimit(m int, g []float64, rho float64) (qDiv, vDiv float64) {
	var normInf float64
	for i := 0; i < m; i++ {
		var rowSum float64
		for j := 0; j < m; j++ {
			rowSum += math.Abs(g[i*m+j])
		}
		if rowSum > normInf {
			normInf = rowSum
		}
	}
	if normInf < 1e-18 {
		return math.Inf(1), math.Inf(1)
	}

	sigma := normInf
	v := make([]float64, m)
	w := make([]float64, m)
	for i := 0; i < m; i++ {
		v[i] = float64(i+1) / float64(m)
	}
	normalizeVec(v)

	var rq float64
	for iter := 0; iter < 120; iter++ {
		for i := 0; i < m; i++ {
			acc := sigma * v[i]
			row := g[i*m:]
			for j := 0; j < m; j++ {
				acc += row[j] * v[j]
			}
			w[i] = acc
		}
		var dotVW float64
		for i := 0; i < m; i++ {
			dotVW += v[i] * w[i]
		}
		lamNew := dotVW - sigma
		normalizeVec(w)
		copy(v, w)
		if iter > 6 && math.Abs(lamNew-rq) <= 1e-11*math.Max(1e-12, math.Abs(lamNew)) {
			rq = lamNew
			break
		}
		rq = lamNew
	}

	var errSq, gvNormSq float64
	for i := 0; i < m; i++ {
		var gv float64
		for j := 0; j < m; j++ {
			gv += g[i*m+j] * v[j]
		}
		gvNormSq += gv * gv
		diff := gv - rq*v[i]
		errSq += diff * diff
	}
	if rq <= 1e-12 || (gvNormSq > 1e-24 && errSq > 0.05*gvNormSq) {
		return math.Inf(1), math.Inf(1)
	}
	qDiv = 1.0 / rq
	vDiv = math.Sqrt(2.0 * qDiv / rho)
	return qDiv, vDiv
}

func normalizeVec(v []float64) {
	var s float64
	for _, x := range v {
		s += x * x
	}
	if s > 1e-30 {
		inv := 1.0 / math.Sqrt(s)
		for i := range v {
			v[i] *= inv
		}
	}
}

func aeroPanelVec(x, y, z float64) math3d.Vec3 {
	return math3d.Vec3{X: x, Y: y, Z: z}
}

func vlmHorseshoe(px, py, pz, ax, ay, az, bx, by, bz, rc2 float64) (vx, vy, vz float64) {
	const inv4Pi = 1.0 / (4.0 * math.Pi)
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
