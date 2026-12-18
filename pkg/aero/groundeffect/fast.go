package groundeffect

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sync"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/aero/linalg"
)

type groundSymPlan struct {
	leftIdx   []int
	rightIdx  []int
	centerIdx []int
}

func detectGroundYSymmetry(panels []groundPanel, bRef float64) *groundSymPlan {
	n := len(panels)
	if n < 8 {
		return nil
	}
	scale := math.Max(1.0, bRef)
	tol := 1e-6 * scale
	qStep := 1e-3 * scale
	invQ := 1.0 / qStep

	leftCand := make([]int, 0, n/2)
	rightCand := make([]int, 0, n/2)
	var center []int
	for i := range panels {
		p := &panels[i]
		if math.Abs(p.cy) <= tol {
			if math.Abs(p.ay) > tol || math.Abs(p.by) > tol ||
				math.Abs(p.tya) > tol || math.Abs(p.tyb) > tol ||
				math.Abs(p.nx) > 1e-6 || math.Abs(p.nz) > 1e-6 || math.Abs(p.ny) < 0.5 {
				return nil
			}
			center = append(center, i)
		} else if p.cy < 0 {
			leftCand = append(leftCand, i)
		} else {
			rightCand = append(rightCand, i)
		}
	}
	m := len(leftCand)
	if m == 0 || m != len(rightCand) {
		return nil
	}

	type bucketKey struct {
		surf       int
		qx, qy, qz int64
	}
	bucketHead := make(map[bucketKey]int, m)
	bucketNext := make([]int, m)
	for idx, ri := range rightCand {
		p := &panels[ri]
		k := bucketKey{
			surf: p.surfID,
			qx:   int64(math.Round(p.cx * invQ)),
			qy:   int64(math.Round(p.cy * invQ)),
			qz:   int64(math.Round(p.cz * invQ)),
		}
		if prev, ok := bucketHead[k]; ok {
			bucketNext[idx] = prev
		} else {
			bucketNext[idx] = -1
		}
		bucketHead[k] = idx
	}

	used := make([]bool, m)
	rightMatched := make([]int, m)
	for idx, li := range leftCand {
		pL := &panels[li]
		k := bucketKey{
			surf: pL.surfID,
			qx:   int64(math.Round(pL.cx * invQ)),
			qy:   int64(math.Round(-pL.cy * invQ)),
			qz:   int64(math.Round(pL.cz * invQ)),
		}
		found := -1
		if head, ok := bucketHead[k]; ok {
			for rPos := head; rPos >= 0; rPos = bucketNext[rPos] {
				if used[rPos] {
					continue
				}
				ri := rightCand[rPos]
				pR := &panels[ri]
				if math.Abs(pL.cx-pR.cx) <= tol &&
					math.Abs(pL.cy+pR.cy) <= tol &&
					math.Abs(pL.cz-pR.cz) <= tol &&
					math.Abs(pL.ax-pR.bx) <= tol &&
					math.Abs(pL.ay+pR.by) <= tol &&
					math.Abs(pL.az-pR.bz) <= tol &&
					math.Abs(pL.bx-pR.ax) <= tol &&
					math.Abs(pL.by+pR.ay) <= tol &&
					math.Abs(pL.bz-pR.az) <= tol &&
					math.Abs(pL.txa-pR.txb) <= tol &&
					math.Abs(pL.tya+pR.tyb) <= tol &&
					math.Abs(pL.tza-pR.tzb) <= tol &&
					math.Abs(pL.txb-pR.txa) <= tol &&
					math.Abs(pL.tyb+pR.tya) <= tol &&
					math.Abs(pL.tzb-pR.tza) <= tol &&
					math.Abs(pL.nx-pR.nx) <= 1e-6 &&
					math.Abs(pL.ny+pR.ny) <= 1e-6 &&
					math.Abs(pL.nz-pR.nz) <= 1e-6 &&
					math.Abs(pL.span-pR.span) <= tol {
					found = rPos
					break
				}
			}
		}
		if found < 0 {
			return nil
		}
		used[found] = true
		rightMatched[idx] = rightCand[found]
	}
	return &groundSymPlan{
		leftIdx:   leftCand,
		rightIdx:  rightMatched,
		centerIdx: center,
	}
}

// surfaceHorseshoeVelDual evaluates real - image (when hasImage) or real-only
// horseshoe velocity at P, sharing XY displacements and squared XY norms
// between the real and Z-reflected image filaments.
func surfaceHorseshoeVelDual(px, py, pz float64, gp *groundPanel, hasImage bool, rc2 float64) (vx, vy, vz float64) {
	rAx, rAy := px-gp.ax, py-gp.ay
	rBx, rBy := px-gp.bx, py-gp.by
	rTAx, rTAy := px-gp.txa, py-gp.tya
	rTBx, rTBy := px-gp.txb, py-gp.tyb

	rAxy2 := rAx*rAx + rAy*rAy
	rBxy2 := rBx*rBx + rBy*rBy
	rTAxy2 := rTAx*rTAx + rTAy*rTAy
	rTBxy2 := rTBx*rTBx + rTBy*rTBy

	abx, aby, abz := gp.bx-gp.ax, gp.by-gp.ay, gp.bz-gp.az
	ab2 := abx*abx + aby*aby + abz*abz
	s1x0, s1y0, s1z0 := gp.ax-gp.txa, gp.ay-gp.tya, gp.az-gp.tza
	s1_2 := s1x0*s1x0 + s1y0*s1y0 + s1z0*s1z0
	s2x0, s2y0, s2z0 := gp.txb-gp.bx, gp.tyb-gp.by, gp.tzb-gp.bz
	s2_2 := s2x0*s2x0 + s2y0*s2y0 + s2z0*s2z0

	// Real horseshoe (zSign = +1)
	rAz := pz - gp.az
	rBz := pz - gp.bz
	rTAz := pz - gp.tza
	rTBz := pz - gp.tzb

	dA := math.Sqrt(rAxy2 + rAz*rAz)
	dB := math.Sqrt(rBxy2 + rBz*rBz)
	dTA := math.Sqrt(rTAxy2 + rTAz*rTAz)
	dTB := math.Sqrt(rTBxy2 + rTBz*rTBz)

	vx, vy, vz = biotSavartSegmentPreDist(rAx, rAy, rAz, dA, rBx, rBy, rBz, dB, abx, aby, abz, ab2, rc2)
	sx1, sy1, sz1 := biotSavartSegmentPreDist(rTAx, rTAy, rTAz, dTA, rAx, rAy, rAz, dA, s1x0, s1y0, s1z0, s1_2, rc2)
	sx2, sy2, sz2 := biotSavartSegmentPreDist(rBx, rBy, rBz, dB, rTBx, rTBy, rTBz, dTB, s2x0, s2y0, s2z0, s2_2, rc2)
	vx += sx1 + sx2
	vy += sy1 + sy2
	vz += sz1 + sz2

	if dTA >= 1e-12 {
		facA := (1.0 + rTAx/dTA) * inv4Pi / (rTAy*rTAy + rTAz*rTAz + rc2)
		vy += rTAz * facA
		vz -= rTAy * facA
	}
	if dTB >= 1e-12 {
		facB := (1.0 + rTBx/dTB) * inv4Pi / (rTBy*rTBy + rTBz*rTBz + rc2)
		vy -= rTBz * facB
		vz += rTBy * facB
	}

	if !hasImage {
		return vx, vy, vz
	}

	// Image horseshoe (zSign = -1): z -> -z, so pz - (-z) = pz + z, and dz -> -dz
	irAz := pz + gp.az
	irBz := pz + gp.bz
	irTAz := pz + gp.tza
	irTBz := pz + gp.tzb

	idA := math.Sqrt(rAxy2 + irAz*irAz)
	idB := math.Sqrt(rBxy2 + irBz*irBz)
	idTA := math.Sqrt(rTAxy2 + irTAz*irTAz)
	idTB := math.Sqrt(rTBxy2 + irTBz*irTBz)

	ivx, ivy, ivz := biotSavartSegmentPreDist(rAx, rAy, irAz, idA, rBx, rBy, irBz, idB, abx, aby, -abz, ab2, rc2)
	isx1, isy1, isz1 := biotSavartSegmentPreDist(rTAx, rTAy, irTAz, idTA, rAx, rAy, irAz, idA, s1x0, s1y0, -s1z0, s1_2, rc2)
	isx2, isy2, isz2 := biotSavartSegmentPreDist(rBx, rBy, irBz, idB, rTBx, rTBy, irTBz, idTB, s2x0, s2y0, -s2z0, s2_2, rc2)
	ivx += isx1 + isx2
	ivy += isy1 + isy2
	ivz += isz1 + isz2

	if idTA >= 1e-12 {
		facA := (1.0 + rTAx/idTA) * inv4Pi / (rTAy*rTAy + irTAz*irTAz + rc2)
		ivy += irTAz * facA
		ivz -= rTAy * facA
	}
	if idTB >= 1e-12 {
		facB := (1.0 + rTBx/idTB) * inv4Pi / (rTBy*rTBy + irTBz*irTBz + rc2)
		ivy -= irTBz * facB
		ivz += rTBy * facB
	}

	return vx - ivx, vy - ivy, vz - ivz
}

func aicEntryGround(pi, pj *groundPanel, hasImage bool) float64 {
	rc2 := pj.rc2
	if pj.surfID != pi.surfID {
		rcCross := 0.25 * pj.span
		if rcCross*rcCross > rc2 {
			rc2 = rcCross * rcCross
		}
	}
	vx, vy, vz := surfaceHorseshoeVelDual(pi.cx, pi.cy, pi.cz, pj, hasImage, rc2)
	return vx*pi.nx + vy*pi.ny + vz*pi.nz
}

// solveSystemSym solves A*gamma = rhs using Y-mirror block decomposition.
func solveSystemSym(
	ctx context.Context,
	panels []groundPanel,
	sym *groundSymPlan,
	rhs, gamma []float64,
	hasImage bool,
	maxWorkers int,
	scratch *solveScratch,
) error {
	m := len(sym.leftIdx)
	k := len(sym.centerIdx)
	mAnti := m + k
	leftIdx := sym.leftIdx
	rightIdx := sym.rightIdx
	centerIdx := sym.centerIdx

	rSym := make([]float64, m)
	gSym := make([]float64, m)
	var rAnti, gAnti []float64
	hasAnti := false
	for ii := 0; ii < m; ii++ {
		rL := rhs[leftIdx[ii]]
		rR := rhs[rightIdx[ii]]
		rSym[ii] = 0.5 * (rL + rR)
		if math.Abs(rL-rR) > 1e-15 {
			hasAnti = true
		}
	}
	for cc := 0; cc < k; cc++ {
		if math.Abs(rhs[centerIdx[cc]]) > 1e-15 {
			hasAnti = true
			break
		}
	}
	if hasAnti {
		rAnti = make([]float64, mAnti)
		gAnti = make([]float64, mAnti)
		for ii := 0; ii < m; ii++ {
			rAnti[ii] = 0.5 * (rhs[leftIdx[ii]] - rhs[rightIdx[ii]])
		}
		for cc := 0; cc < k; cc++ {
			rAnti[m+cc] = rhs[centerIdx[cc]]
		}
	}

	var aSym []float64
	if scratch != nil && cap(scratch.aic) >= m*m {
		aSym = scratch.aic[:m*m]
	} else {
		aSym = make([]float64, m*m)
		if scratch != nil {
			scratch.aic = aSym
		}
	}
	var aAnti []float64
	if hasAnti {
		aAnti = make([]float64, mAnti*mAnti)
	}

	linalg.ParallelFor(ctx, 0, m, maxWorkers, func(iStart, iEnd int) {
		for ii := iStart; ii < iEnd; ii++ {
			pi := &panels[leftIdx[ii]]
			symRow := aSym[ii*m : (ii+1)*m]
			var antiRow []float64
			if hasAnti {
				antiRow = aAnti[ii*mAnti : (ii+1)*mAnti]
			}
			for jj := 0; jj < m; jj++ {
				a := aicEntryGround(pi, &panels[leftIdx[jj]], hasImage)
				b := aicEntryGround(pi, &panels[rightIdx[jj]], hasImage)
				symRow[jj] = a + b
				if hasAnti {
					antiRow[jj] = a - b
				}
			}
			if hasAnti && k > 0 {
				for cc := 0; cc < k; cc++ {
					antiRow[m+cc] = aicEntryGround(pi, &panels[centerIdx[cc]], hasImage)
				}
			}
		}
	})
	if hasAnti && k > 0 {
		linalg.ParallelFor(ctx, 0, k, maxWorkers, func(cStart, cEnd int) {
			for cc := cStart; cc < cEnd; cc++ {
				pi := &panels[centerIdx[cc]]
				antiRow := aAnti[(m+cc)*mAnti : (m+cc+1)*mAnti]
				for jj := 0; jj < m; jj++ {
					antiRow[jj] = 2.0 * aicEntryGround(pi, &panels[leftIdx[jj]], hasImage)
				}
				for dd := 0; dd < k; dd++ {
					antiRow[m+dd] = aicEntryGround(pi, &panels[centerIdx[dd]], hasImage)
				}
			}
		})
	}
	if ctx != nil && ctx.Err() != nil {
		return ctx.Err()
	}

	if !hasAnti {
		luS, err := linalg.FactorLUInPlace(m, aSym)
		if err != nil {
			return err
		}
		luS.SolveInto(rSym, gSym)
		for ii := 0; ii < m; ii++ {
			gp := gSym[ii]
			gamma[leftIdx[ii]] = gp
			gamma[rightIdx[ii]] = gp
		}
		for cc := 0; cc < k; cc++ {
			gamma[centerIdx[cc]] = 0
		}
		return nil
	}

	var luS, luA *linalg.DenseLU
	var errS, errA error
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		luA, errA = linalg.FactorLUInPlace(mAnti, aAnti)
	}()
	luS, errS = linalg.FactorLUInPlace(m, aSym)
	wg.Wait()
	if errS != nil {
		return errS
	}
	if errA != nil {
		return errA
	}
	luS.SolveInto(rSym, gSym)
	luA.SolveInto(rAnti, gAnti)
	for ii := 0; ii < m; ii++ {
		gp := gSym[ii]
		gm := gAnti[ii]
		gamma[leftIdx[ii]] = gp + gm
		gamma[rightIdx[ii]] = gp - gm
	}
	for cc := 0; cc < k; cc++ {
		gamma[centerIdx[cc]] = gAnti[m+cc]
	}
	return nil
}

// buildStripTECache extracts per-strip trailing-edge corners once per Solve call.
func buildStripTECache(mesh *aero.VLMMesh) ([]stripTE, []int) {
	strips := make(map[stripKey]int, len(mesh.Panels))
	tes := make([]stripTE, 0, max(1, mesh.NumStrips))
	panelStrip := make([]int, len(mesh.Panels))
	for i, p := range mesh.Panels {
		k := stripKey{surf: p.SurfaceID, span: p.SpanIdx}
		teA, teB := panelTECorners(p)
		order := float64(p.ChordIdx)*1e3 + 0.5*(teA.X+teB.X)
		if p.IsTrailingEdge {
			order += 1e6
		}
		idx, ok := strips[k]
		if !ok {
			idx = len(tes)
			strips[k] = idx
			tes = append(tes, stripTE{maxOrder: order, teA: teA, teB: teB})
		} else if order > tes[idx].maxOrder {
			tes[idx] = stripTE{maxOrder: order, teA: teA, teB: teB}
		}
		panelStrip[i] = idx
	}
	return tes, panelStrip
}

// CompareIGE evaluates both in-ground-effect (IGE) and free-air out-of-ground-effect
// (OGE) solutions at cfg and returns aerodynamic ratios and pitching-moment shifts.
func CompareIGE(ctx context.Context, mesh *aero.VLMMesh, cfg Config, opts ...aero.SolveOption) (*Comparison, error) {
	igeCfg := cfg
	igeCfg.DisableImage = false
	ige, err := Solve(ctx, mesh, igeCfg, opts...)
	if err != nil {
		return nil, err
	}

	ogeCfg := cfg
	ogeCfg.DisableImage = true
	oge, err := Solve(ctx, mesh, ogeCfg, opts...)
	if err != nil {
		return nil, err
	}

	var clRatio, cdiRatio float64
	if math.Abs(oge.CL) > 1e-9 {
		clRatio = ige.CL / oge.CL
	}
	if oge.CDi > 1e-12 {
		cdiRatio = ige.CDi / oge.CDi
	}
	return &Comparison{
		HeightAGL:      cfg.HeightAGL,
		HeightOverSpan: cfg.HeightAGL / mesh.Ref.BRef,
		IGE:            ige,
		OGE:            oge,
		CLRatio:        clRatio,
		CDiRatio:       cdiRatio,
		DeltaCL:        ige.CL - oge.CL,
		DeltaCDi:       ige.CDi - oge.CDi,
		DeltaCm:        ige.Cm - oge.Cm,
		DeltaCLAlpha:   ige.CLAlpha - oge.CLAlpha,
	}, nil
}

// SweepHeight evaluates a ground-effect height sweep across heightsAGL [m],
// computing the OGE baseline once and pairing each height with its IGE result.
func SweepHeight(ctx context.Context, mesh *aero.VLMMesh, baseCfg Config, heightsAGL []float64, opts ...aero.SolveOption) ([]Comparison, error) {
	if len(heightsAGL) == 0 {
		return nil, errors.New("groundeffect: heightsAGL sweep slice is empty")
	}
	for _, h := range heightsAGL {
		if !isFinite(h) || h <= 0 {
			return nil, fmt.Errorf("%w: sweep height %.6f m", ErrInvalidHeightAGL, h)
		}
	}

	ogeCfg := baseCfg
	ogeCfg.DisableImage = true
	if ogeCfg.HeightAGL <= 0 {
		ogeCfg.HeightAGL = heightsAGL[0]
	}
	oge, err := Solve(ctx, mesh, ogeCfg, opts...)
	if err != nil {
		return nil, err
	}

	results := make([]Comparison, len(heightsAGL))
	for idx, h := range heightsAGL {
		c := baseCfg
		c.HeightAGL = h
		c.DisableImage = false
		ige, err := Solve(ctx, mesh, c, opts...)
		if err != nil {
			return nil, err
		}
		var clRatio, cdiRatio float64
		if math.Abs(oge.CL) > 1e-9 {
			clRatio = ige.CL / oge.CL
		}
		if oge.CDi > 1e-12 {
			cdiRatio = ige.CDi / oge.CDi
		}
		results[idx] = Comparison{
			HeightAGL:      h,
			HeightOverSpan: h / mesh.Ref.BRef,
			IGE:            ige,
			OGE:            oge,
			CLRatio:        clRatio,
			CDiRatio:       cdiRatio,
			DeltaCL:        ige.CL - oge.CL,
			DeltaCDi:       ige.CDi - oge.CDi,
			DeltaCm:        ige.Cm - oge.Cm,
			DeltaCLAlpha:   ige.CLAlpha - oge.CLAlpha,
		}
	}
	return results, nil
}
