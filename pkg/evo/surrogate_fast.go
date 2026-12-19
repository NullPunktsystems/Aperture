package evo

import (
	"fmt"
	"math"
	"math/rand"
	"runtime"
	"sync"
)

// fastMLPLayer holds flat row-major weights W[out*in], biases B[out], gradients,
// and AdamW first/second moments for one dense layer with zero per-step allocations.
type fastMLPLayer struct {
	inDim, outDim int
	w, b          []float64
	gw, gb        []float64
	mw, vw        []float64
	mb, vb        []float64
}

type fastMLPMember struct {
	layers   []fastMLPLayer
	step     int
	beta1Pow float64
	beta2Pow float64
	rng      *rand.Rand
	perm     []int
	// Training-only scratch (used exclusively inside Fit on one goroutine per member).
	preAct [][]float64
	sigAct [][]float64
	act    [][]float64
	delta  [][]float64
	pred   []float64
}

type fastMLPInferScratch struct {
	inBuf   []float64
	bufA    []float64
	bufB    []float64
	mean    []float64
	m2      []float64
	preAct  [][]float64
	act     [][]float64
	deltaA  []float64
	deltaB  []float64
	gradAcc []float64
}

// fastMLPEnsemble is a zero-allocation, flat-slab 5-MLP SiLU deep ensemble
// implementing optim.Surrogate (Fit, Predict, ScalarGrad) and AcquisitionLCB.
type fastMLPEnsemble struct {
	mu          sync.RWMutex
	inDim       int
	outDim      int
	hiddenDims  []int
	lr          float64
	weightDecay float64
	members     []fastMLPMember

	xMean   []float64
	xInvStd []float64
	yMean   []float64
	yStd    []float64
	yInvStd []float64
	fitted  bool

	// Reusable flat normalized training buffers to avoid per-Fit allocations.
	xNormFlat []float64
	yNormFlat []float64
	perm      []int

	scratchPool sync.Pool
}

func newFastMLPEnsemble(inDim, outDim int, hiddenDims []int, ensembleSize int, lr, wd float64, seed int64) *fastMLPEnsemble {
	if ensembleSize < 1 {
		ensembleSize = 5
	}
	if lr <= 0 {
		lr = 0.012
	}
	if wd < 0 {
		wd = 0
	}
	dims := make([]int, 0, len(hiddenDims)+2)
	dims = append(dims, inDim)
	dims = append(dims, hiddenDims...)
	dims = append(dims, outDim)

	maxWidth := inDim
	for _, d := range dims {
		if d > maxWidth {
			maxWidth = d
		}
	}

	e := &fastMLPEnsemble{
		inDim:       inDim,
		outDim:      outDim,
		hiddenDims:  append([]int(nil), hiddenDims...),
		lr:          lr,
		weightDecay: wd,
		members:     make([]fastMLPMember, ensembleSize),
		xMean:       make([]float64, inDim),
		xInvStd:     make([]float64, inDim),
		yMean:       make([]float64, outDim),
		yStd:        make([]float64, outDim),
		yInvStd:     make([]float64, outDim),
	}
	for i := range e.xInvStd {
		e.xInvStd[i] = 1.0
	}
	for i := range e.yStd {
		e.yStd[i] = 1.0
		e.yInvStd[i] = 1.0
	}

	nLayers := len(dims) - 1
	// Count total float64s needed per member to allocate a single contiguous slab per member.
	perMemberFloats := 0
	for l := 0; l < nLayers; l++ {
		wN := dims[l+1] * dims[l]
		bN := dims[l+1]
		perMemberFloats += 4*wN + 4*bN // w, gw, mw, vw, b, gb, mb, vb
		perMemberFloats += 4 * dims[l+1]
	}
	perMemberFloats += dims[0] + outDim

	for m := 0; m < ensembleSize; m++ {
		rng := rand.New(rand.NewSource(seed + int64(m+1)*7919))
		slab := make([]float64, perMemberFloats)
		off := 0
		take := func(n int) []float64 {
			s := slab[off : off+n]
			off += n
			return s
		}
		mem := fastMLPMember{
			layers:   make([]fastMLPLayer, nLayers),
			beta1Pow: 1.0,
			beta2Pow: 1.0,
			rng:      rng,
			preAct:   make([][]float64, nLayers),
			sigAct:   make([][]float64, nLayers),
			act:      make([][]float64, nLayers+1),
			delta:    make([][]float64, nLayers),
			pred:     take(outDim),
		}
		mem.act[0] = take(dims[0])
		for l := 0; l < nLayers; l++ {
			inD, outD := dims[l], dims[l+1]
			wN := outD * inD
			layer := fastMLPLayer{
				inDim:  inD,
				outDim: outD,
				w:      take(wN),
				b:      take(outD),
				gw:     take(wN),
				gb:     take(outD),
				mw:     take(wN),
				vw:     take(wN),
				mb:     take(outD),
				vb:     take(outD),
			}
			// Xavier/He initialization matching standard SiLU MLP scale.
			scale := math.Sqrt(2.0 / float64(inD+outD))
			for i := range layer.w {
				layer.w[i] = rng.NormFloat64() * scale
			}
			mem.layers[l] = layer
			mem.preAct[l] = take(outD)
			mem.sigAct[l] = take(outD)
			mem.act[l+1] = take(outD)
			mem.delta[l] = take(outD)
		}
		e.members[m] = mem
	}

	e.scratchPool = sync.Pool{
		New: func() any {
			sc := &fastMLPInferScratch{
				inBuf:   make([]float64, inDim),
				bufA:    make([]float64, maxWidth),
				bufB:    make([]float64, maxWidth),
				mean:    make([]float64, outDim),
				m2:      make([]float64, outDim),
				preAct:  make([][]float64, nLayers),
				act:     make([][]float64, nLayers+1),
				deltaA:  make([]float64, maxWidth),
				deltaB:  make([]float64, maxWidth),
				gradAcc: make([]float64, inDim),
			}
			sc.act[0] = make([]float64, dims[0])
			for l := 0; l < nLayers; l++ {
				sc.preAct[l] = make([]float64, dims[l+1])
				sc.act[l+1] = make([]float64, dims[l+1])
			}
			return sc
		},
	}
	return e
}

func fastSiLU(x float64) float64 {
	if x > 40 {
		return x
	}
	if x < -40 {
		return 0
	}
	return x / (1.0 + math.Exp(-x))
}

func fastSiLUAndDeriv(x float64) (val, deriv float64) {
	if x > 40 {
		return x, 1.0
	}
	if x < -40 {
		return 0, 0
	}
	sig := 1.0 / (1.0 + math.Exp(-x))
	val = x * sig
	deriv = sig * (1.0 + x*(1.0-sig))
	return val, deriv
}

func dot4(a, b []float64) float64 {
	n := len(a)
	var s0, s1, s2, s3 float64
	i := 0
	for ; i+3 < n; i += 4 {
		s0 += a[i] * b[i]
		s1 += a[i+1] * b[i+1]
		s2 += a[i+2] * b[i+2]
		s3 += a[i+3] * b[i+3]
	}
	sum := (s0 + s1) + (s2 + s3)
	for ; i < n; i++ {
		sum += a[i] * b[i]
	}
	return sum
}

func (m *fastMLPMember) forwardTrain(x []float64) []float64 {
	copy(m.act[0], x)
	nLayers := len(m.layers)
	for l := 0; l < nLayers; l++ {
		layer := &m.layers[l]
		inA := m.act[l]
		pre := m.preAct[l]
		sig := m.sigAct[l]
		outA := m.act[l+1]
		inD := layer.inDim
		isLast := l == nLayers-1
		for o := 0; o < layer.outDim; o++ {
			row := layer.w[o*inD : (o+1)*inD]
			z := layer.b[o] + dot4(row, inA)
			pre[o] = z
			if isLast {
				outA[o] = z
			} else if z > 40 {
				sig[o] = 1.0
				outA[o] = z
			} else if z < -40 {
				sig[o] = 0.0
				outA[o] = 0.0
			} else {
				s := 1.0 / (1.0 + math.Exp(-z))
				sig[o] = s
				outA[o] = z * s
			}
		}
	}
	return m.act[nLayers]
}

func (m *fastMLPMember) forwardInfer(x []float64, bufA, bufB []float64) []float64 {
	nLayers := len(m.layers)
	cur := x
	dst := bufA
	for l := 0; l < nLayers; l++ {
		layer := &m.layers[l]
		inD := layer.inDim
		outD := layer.outDim
		isLast := l == nLayers-1
		for o := 0; o < outD; o++ {
			z := layer.b[o] + dot4(layer.w[o*inD:(o+1)*inD], cur)
			if isLast {
				dst[o] = z
			} else {
				dst[o] = fastSiLU(z)
			}
		}
		cur = dst[:outD]
		if l%2 == 0 {
			dst = bufB
		} else {
			dst = bufA
		}
	}
	return cur
}

func (m *fastMLPMember) trainEpochs(xFlat, yFlat []float64, nSamples, inDim, outDim, epochs int, lr, wd float64) {
	nLayers := len(m.layers)
	batchSize := 32
	if batchSize > nSamples {
		batchSize = nSamples
	}
	if cap(m.perm) < nSamples {
		m.perm = make([]int, nSamples)
	} else {
		m.perm = m.perm[:nSamples]
	}
	perm := m.perm
	for i := range perm {
		perm[i] = i
	}
	const (
		beta1 = 0.9
		beta2 = 0.999
		eps   = 1e-8
	)

	for ep := 0; ep < epochs; ep++ {
		// Deterministic Fisher-Yates shuffle.
		for i := nSamples - 1; i > 0; i-- {
			j := m.rng.Intn(i + 1)
			perm[i], perm[j] = perm[j], perm[i]
		}
		for start := 0; start < nSamples; start += batchSize {
			end := start + batchSize
			if end > nSamples {
				end = nSamples
			}
			bsz := end - start
			invB := 1.0 / float64(bsz)
			for l := range m.layers {
				clear(m.layers[l].gw)
				clear(m.layers[l].gb)
			}

			for bi := start; bi < end; bi++ {
				idx := perm[bi]
				x := xFlat[idx*inDim : (idx+1)*inDim]
				y := yFlat[idx*outDim : (idx+1)*outDim]
				out := m.forwardTrain(x)

				// Output layer MSE gradient: dL/dz_L = 2/outDim * (out - y)
				last := nLayers - 1
				dOut := m.delta[last]
				scale := 2.0 / float64(outDim)
				for o := 0; o < outDim; o++ {
					dOut[o] = scale * (out[o] - y[o])
				}

				for l := last; l >= 0; l-- {
					layer := &m.layers[l]
					dl := m.delta[l]
					inA := m.act[l]
					inD := layer.inDim
					outD := layer.outDim
					if l > 0 {
						prevD := m.delta[l-1]
						clear(prevD)
						for o := 0; o < outD; o++ {
							d := dl[o]
							layer.gb[o] += d
							gwRow := layer.gw[o*inD : (o+1)*inD]
							wRow := layer.w[o*inD : (o+1)*inD]
							k := 0
							for ; k+3 < inD; k += 4 {
								gwRow[k] += d * inA[k]
								gwRow[k+1] += d * inA[k+1]
								gwRow[k+2] += d * inA[k+2]
								gwRow[k+3] += d * inA[k+3]
								prevD[k] += d * wRow[k]
								prevD[k+1] += d * wRow[k+1]
								prevD[k+2] += d * wRow[k+2]
								prevD[k+3] += d * wRow[k+3]
							}
							for ; k < inD; k++ {
								gwRow[k] += d * inA[k]
								prevD[k] += d * wRow[k]
							}
						}
						prevPre := m.preAct[l-1]
						prevSig := m.sigAct[l-1]
						for k := 0; k < inD; k++ {
							s := prevSig[k]
							prevD[k] *= s * (1.0 + prevPre[k]*(1.0-s))
						}
					} else {
						for o := 0; o < outD; o++ {
							d := dl[o]
							layer.gb[o] += d
							gwRow := layer.gw[o*inD : (o+1)*inD]
							k := 0
							for ; k+3 < inD; k += 4 {
								gwRow[k] += d * inA[k]
								gwRow[k+1] += d * inA[k+1]
								gwRow[k+2] += d * inA[k+2]
								gwRow[k+3] += d * inA[k+3]
							}
							for ; k < inD; k++ {
								gwRow[k] += d * inA[k]
							}
						}
					}
				}
			}

			// AdamW update.
			m.step++
			m.beta1Pow *= beta1
			m.beta2Pow *= beta2
			stepSize := lr / (1.0 - m.beta1Pow)
			invBc2 := 1.0 / (1.0 - m.beta2Pow)
			decayFactor := 1.0 - lr*wd

			for l := range m.layers {
				layer := &m.layers[l]
				for i := range layer.w {
					g := layer.gw[i] * invB
					if g > 5.0 {
						g = 5.0
					} else if g < -5.0 {
						g = -5.0
					}
					mv := beta1*layer.mw[i] + (1.0-beta1)*g
					vv := beta2*layer.vw[i] + (1.0-beta2)*g*g
					layer.mw[i] = mv
					layer.vw[i] = vv
					layer.w[i] = layer.w[i]*decayFactor - stepSize*mv/(math.Sqrt(vv*invBc2)+eps)
				}
				for i := range layer.b {
					g := layer.gb[i] * invB
					if g > 5.0 {
						g = 5.0
					} else if g < -5.0 {
						g = -5.0
					}
					mv := beta1*layer.mb[i] + (1.0-beta1)*g
					vv := beta2*layer.vb[i] + (1.0-beta2)*g*g
					layer.mb[i] = mv
					layer.vb[i] = vv
					layer.b[i] -= stepSize * mv / (math.Sqrt(vv*invBc2) + eps)
				}
			}
		}
	}
}

// Fit trains all ensemble members on (x, y) and returns ensemble training R2.
func (e *fastMLPEnsemble) Fit(x, y [][]float64, epochs int) (float64, error) {
	n := len(x)
	if n == 0 || len(y) != n {
		return 0, fmt.Errorf("evo surrogate: empty or mismatched training data (%d vs %d)", n, len(y))
	}
	if epochs < 1 {
		epochs = 1
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	inDim, outDim := e.inDim, e.outDim
	clear(e.xMean)
	clear(e.yMean)
	for i := 0; i < n; i++ {
		if len(x[i]) != inDim || len(y[i]) != outDim {
			return 0, fmt.Errorf("evo surrogate: row %d dim mismatch", i)
		}
		for d := 0; d < inDim; d++ {
			e.xMean[d] += x[i][d]
		}
		for d := 0; d < outDim; d++ {
			e.yMean[d] += y[i][d]
		}
	}
	invN := 1.0 / float64(n)
	for d := 0; d < inDim; d++ {
		e.xMean[d] *= invN
	}
	for d := 0; d < outDim; d++ {
		e.yMean[d] *= invN
	}

	clear(e.xInvStd)
	clear(e.yStd)
	for i := 0; i < n; i++ {
		for d := 0; d < inDim; d++ {
			diff := x[i][d] - e.xMean[d]
			e.xInvStd[d] += diff * diff
		}
		for d := 0; d < outDim; d++ {
			diff := y[i][d] - e.yMean[d]
			e.yStd[d] += diff * diff
		}
	}
	for d := 0; d < inDim; d++ {
		sd := math.Sqrt(e.xInvStd[d] * invN)
		if !isFiniteF64(sd) || sd < 1e-6 {
			sd = 1.0
		}
		e.xInvStd[d] = 1.0 / sd
	}
	for d := 0; d < outDim; d++ {
		sd := math.Sqrt(e.yStd[d] * invN)
		if !isFiniteF64(sd) || sd < 1e-6 {
			sd = 1.0
		}
		e.yStd[d] = sd
		e.yInvStd[d] = 1.0 / sd
	}

	if cap(e.xNormFlat) < n*inDim {
		e.xNormFlat = make([]float64, n*inDim)
	} else {
		e.xNormFlat = e.xNormFlat[:n*inDim]
	}
	if cap(e.yNormFlat) < n*outDim {
		e.yNormFlat = make([]float64, n*outDim)
	} else {
		e.yNormFlat = e.yNormFlat[:n*outDim]
	}
	for i := 0; i < n; i++ {
		xb := i * inDim
		for d := 0; d < inDim; d++ {
			e.xNormFlat[xb+d] = (x[i][d] - e.xMean[d]) * e.xInvStd[d]
		}
		yb := i * outDim
		for d := 0; d < outDim; d++ {
			e.yNormFlat[yb+d] = (y[i][d] - e.yMean[d]) * e.yInvStd[d]
		}
	}

	if runtime.GOMAXPROCS(0) > 1 && len(e.members) > 1 && n*epochs >= 128 {
		var wg sync.WaitGroup
		wg.Add(len(e.members))
		for m := range e.members {
			go func(idx int) {
				defer wg.Done()
				e.members[idx].trainEpochs(e.xNormFlat, e.yNormFlat, n, inDim, outDim, epochs, e.lr, e.weightDecay)
			}(m)
		}
		wg.Wait()
	} else {
		for m := range e.members {
			e.members[m].trainEpochs(e.xNormFlat, e.yNormFlat, n, inDim, outDim, epochs, e.lr, e.weightDecay)
		}
	}
	e.fitted = true

	// Compute training R2 in normalized output space (exact match to ensemble variance ratio).
	invM := 1.0 / float64(len(e.members))
	var ssRes, ssTot float64
	sc := e.scratchPool.Get().(*fastMLPInferScratch)
	defer e.scratchPool.Put(sc)
	for i := 0; i < n; i++ {
		xn := e.xNormFlat[i*inDim : (i+1)*inDim]
		yn := e.yNormFlat[i*outDim : (i+1)*outDim]
		clear(sc.mean)
		for m := range e.members {
			out := e.members[m].forwardInfer(xn, sc.bufA, sc.bufB)
			for d := 0; d < outDim; d++ {
				sc.mean[d] += out[d]
			}
		}
		for d := 0; d < outDim; d++ {
			pred := sc.mean[d] * invM
			diff := pred - yn[d]
			ssRes += diff * diff
			ssTot += yn[d] * yn[d]
		}
	}
	r2 := 0.0
	if ssTot > 1e-12 {
		r2 = 1.0 - ssRes/ssTot
	}
	if !isFiniteF64(r2) {
		r2 = 0
	}
	return r2, nil
}

// Predict returns ensemble mean and epistemic std for input x.
func (e *fastMLPEnsemble) Predict(x []float64) (mean, std []float64) {
	mean = make([]float64, e.outDim)
	std = make([]float64, e.outDim)
	e.PredictInto(x, mean, std)
	return mean, std
}

// PredictInto writes ensemble mean and epistemic std into caller-provided slices with zero allocations.
func (e *fastMLPEnsemble) PredictInto(x, mean, std []float64) {
	e.mu.RLock()
	defer e.mu.RUnlock()

	inDim, outDim := e.inDim, e.outDim
	sc := e.scratchPool.Get().(*fastMLPInferScratch)
	defer e.scratchPool.Put(sc)

	for d := 0; d < inDim; d++ {
		v := 0.0
		if d < len(x) && isFiniteF64(x[d]) {
			v = x[d]
		}
		sc.inBuf[d] = (v - e.xMean[d]) * e.xInvStd[d]
	}
	clear(sc.mean)
	clear(sc.m2)
	for m := range e.members {
		out := e.members[m].forwardInfer(sc.inBuf, sc.bufA, sc.bufB)
		mf := float64(m + 1)
		for d := 0; d < outDim; d++ {
			val := out[d]*e.yStd[d] + e.yMean[d]
			delta := val - sc.mean[d]
			sc.mean[d] += delta / mf
			sc.m2[d] += delta * (val - sc.mean[d])
		}
	}
	invM := 1.0 / float64(len(e.members))
	for d := 0; d < outDim; d++ {
		mean[d] = sc.mean[d]
		v := sc.m2[d] * invM
		if v > 0 {
			std[d] = math.Sqrt(v)
		} else {
			std[d] = 0
		}
	}
}

// AcquisitionLCB computes scalar lower confidence bound (sum(mean) - beta*sum(std)) with zero allocations.
func (e *fastMLPEnsemble) AcquisitionLCB(x []float64, beta float64) float64 {
	var meanBuf, stdBuf [16]float64
	mean := meanBuf[:e.outDim]
	std := stdBuf[:e.outDim]
	if e.outDim > len(meanBuf) {
		mean = make([]float64, e.outDim)
		std = make([]float64, e.outDim)
	}
	e.PredictInto(x, mean, std)
	lcb := 0.0
	for d := 0; d < e.outDim; d++ {
		lcb += mean[d] - beta*std[d]
	}
	return lcb
}

// ScalarGrad returns ensemble mean, std, and exact analytical d(sum_d weights[d]*mean[d])/dx.
func (e *fastMLPEnsemble) ScalarGrad(x, weights []float64) (mean, std, gradX []float64) {
	e.mu.RLock()
	defer e.mu.RUnlock()

	inDim, outDim := e.inDim, e.outDim
	mean = make([]float64, outDim)
	std = make([]float64, outDim)
	gradX = make([]float64, inDim)

	sc := e.scratchPool.Get().(*fastMLPInferScratch)
	defer e.scratchPool.Put(sc)

	for d := 0; d < inDim; d++ {
		v := 0.0
		if d < len(x) && isFiniteF64(x[d]) {
			v = x[d]
		}
		sc.inBuf[d] = (v - e.xMean[d]) * e.xInvStd[d]
	}
	clear(sc.mean)
	clear(sc.m2)
	clear(sc.gradAcc)

	nLayers := len(e.members[0].layers)
	invM := 1.0 / float64(len(e.members))

	for m := range e.members {
		mem := &e.members[m]
		copy(sc.act[0], sc.inBuf)
		for l := 0; l < nLayers; l++ {
			layer := &mem.layers[l]
			inA := sc.act[l]
			pre := sc.preAct[l]
			outA := sc.act[l+1]
			inD := layer.inDim
			isLast := l == nLayers-1
			for o := 0; o < layer.outDim; o++ {
				z := layer.b[o] + dot4(layer.w[o*inD:(o+1)*inD], inA)
				pre[o] = z
				if isLast {
					outA[o] = z
				} else {
					outA[o] = fastSiLU(z)
				}
			}
		}
		out := sc.act[nLayers]
		mf := float64(m + 1)
		for d := 0; d < outDim; d++ {
			val := out[d]*e.yStd[d] + e.yMean[d]
			delta := val - sc.mean[d]
			sc.mean[d] += delta / mf
			sc.m2[d] += delta * (val - sc.mean[d])
		}

		// Exact analytical backward pass wrt normalized input.
		curD := sc.deltaA[:outDim]
		for d := 0; d < outDim; d++ {
			w := 0.0
			if d < len(weights) {
				w = weights[d]
			}
			curD[d] = w * e.yStd[d] * invM
		}
		for l := nLayers - 1; l >= 0; l-- {
			layer := &mem.layers[l]
			inD := layer.inDim
			outD := layer.outDim
			var prevD []float64
			if (nLayers-1-l)%2 == 0 {
				prevD = sc.deltaB[:inD]
			} else {
				prevD = sc.deltaA[:inD]
			}
			clear(prevD)
			for o := 0; o < outD; o++ {
				d := curD[o]
				if d == 0 {
					continue
				}
				wRow := layer.w[o*inD : (o+1)*inD]
				for k := 0; k < inD; k++ {
					prevD[k] += d * wRow[k]
				}
			}
			if l > 0 {
				prevPre := sc.preAct[l-1]
				for k := 0; k < inD; k++ {
					_, deriv := fastSiLUAndDeriv(prevPre[k])
					prevD[k] *= deriv
				}
			}
			curD = prevD
		}
		for d := 0; d < inDim; d++ {
			sc.gradAcc[d] += curD[d]
		}
	}

	for d := 0; d < outDim; d++ {
		mean[d] = sc.mean[d]
		v := sc.m2[d] * invM
		if v > 0 {
			std[d] = math.Sqrt(v)
		}
	}
	for d := 0; d < inDim; d++ {
		gradX[d] = sc.gradAcc[d] * e.xInvStd[d]
	}
	return mean, std, gradX
}
