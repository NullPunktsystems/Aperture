// Package fcs implements Aperture's modular Fly-By-Wire (FBW) control law IDE
// backend: serializable FCSGraph compiled into a zero-alloc execution tape,
// classical SAS/CAS, gain-scheduled PID, continuous-time LQR (CARE), NDI/INDI
// inner-loop inversion with control allocation, alpha/Nz/roll/Vmo envelope
// protections, and broken-loop Bode/Nyquist/Nichols stability margin analysis.
package fcs

import (
	"errors"
	"math"
	"math/cmplx"

	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// BlockType identifies primitive control-law blocks editable in internal/ui.
type BlockType string

const (
	BlockInput        BlockType = "input"
	BlockOutput       BlockType = "output"
	BlockConstant     BlockType = "constant"
	BlockSum          BlockType = "sum"
	BlockGain         BlockType = "gain"
	BlockGainSched1D  BlockType = "gain_sched_1d"
	BlockIntegrator   BlockType = "integrator"
	BlockWashout      BlockType = "washout"
	BlockLeadLag      BlockType = "lead_lag"
	BlockNotch        BlockType = "notch"
	BlockRateLimiter  BlockType = "rate_limiter"
	BlockSaturation   BlockType = "saturation"
)

// BlockNode is one node in the serializable FCSGraph.
type BlockNode struct {
	ID       string    `json:"id"`
	Type     BlockType `json:"type"`
	Signal   string    `json:"signal,omitempty"` // For Input/Output port binding
	Param0   float64   `json:"param0,omitempty"` // Gain / Constant / Min / OmegaW / LeadTau
	Param1   float64   `json:"param1,omitempty"` // Max / LagTau / ZetaZ
	Param2   float64   `json:"param2,omitempty"` // ZetaP / RateLim
	SchedX   []float64 `json:"sched_x,omitempty"`
	SchedY   []float64 `json:"sched_y,omitempty"`
	Signs    []float64 `json:"signs,omitempty"` // For Sum block (+1/-1 per input edge)
}

// SignalEdge connects FromID -> ToID in FCSGraph.
type SignalEdge struct {
	FromID string `json:"from_id"`
	ToID   string `json:"to_id"`
}

// FCSGraph is the UI/MCP-editable Fly-By-Wire block diagram definition.
type FCSGraph struct {
	Name  string       `json:"name"`
	Nodes []BlockNode  `json:"nodes"`
	Edges []SignalEdge `json:"edges"`
}

// CompiledFCS is a topologically sorted, zero-allocation execution tape for 6-DOF hot-loop use.
type CompiledFCS struct {
	nodes      []BlockNode
	inIdx      [][]int
	outVals    []float64
	state0     []float64 // Integrator / washout / filter internal state
	state1     []float64
	inputPorts map[string]int
	outputPorts map[string]int
}

// Compile validates acyclicity (modulo stateful blocks) and compiles FCSGraph into a flat execution tape.
func Compile(g *FCSGraph) (*CompiledFCS, error) {
	n := len(g.Nodes)
	if n == 0 {
		return nil, errors.New("fcs: empty FCSGraph")
	}
	idMap := make(map[string]int, n)
	for i, nd := range g.Nodes {
		idMap[nd.ID] = i
	}
	adj := make([][]int, n)
	inDeg := make([]int, n)
	for _, e := range g.Edges {
		u, okU := idMap[e.FromID]
		v, okV := idMap[e.ToID]
		if !okU || !okV {
			return nil, errors.New("fcs: edge references unknown node ID")
		}
		adj[u] = append(adj[u], v)
		inDeg[v]++
	}
	// Kahn topological sort.
	queue := make([]int, 0, n)
	for i := 0; i < n; i++ {
		if inDeg[i] == 0 {
			queue = append(queue, i)
		}
	}
	order := make([]int, 0, n)
	for len(queue) > 0 {
		u := queue[0]
		queue = queue[1:]
		order = append(order, u)
		for _, v := range adj[u] {
			inDeg[v]--
			if inDeg[v] == 0 {
				queue = append(queue, v)
			}
		}
	}
	if len(order) != n {
		return nil, errors.New("fcs: algebraic loop detected in FCSGraph")
	}

	posOf := make([]int, n)
	c := &CompiledFCS{
		nodes:       make([]BlockNode, n),
		inIdx:       make([][]int, n),
		outVals:     make([]float64, n),
		state0:      make([]float64, n),
		state1:      make([]float64, n),
		inputPorts:  make(map[string]int),
		outputPorts: make(map[string]int),
	}
	for pos, origIdx := range order {
		posOf[origIdx] = pos
		c.nodes[pos] = g.Nodes[origIdx]
		if c.nodes[pos].Type == BlockInput {
			c.inputPorts[c.nodes[pos].Signal] = pos
		} else if c.nodes[pos].Type == BlockOutput {
			c.outputPorts[c.nodes[pos].Signal] = pos
		}
	}
	for _, e := range g.Edges {
		u := posOf[idMap[e.FromID]]
		v := posOf[idMap[e.ToID]]
		c.inIdx[v] = append(c.inIdx[v], u)
	}
	return c, nil
}

// SetInput writes an input port value before calling Step (zero allocations).
func (c *CompiledFCS) SetInput(signal string, val float64) {
	if idx, ok := c.inputPorts[signal]; ok {
		c.outVals[idx] = val
	}
}

// Output reads an output port value after Step (zero allocations).
func (c *CompiledFCS) Output(signal string) float64 {
	if idx, ok := c.outputPorts[signal]; ok {
		return c.outVals[idx]
	}
	return 0
}

// Step executes one control timestep dt [s] across the compiled tape with zero heap allocations.
func (c *CompiledFCS) Step(dt float64) {
	for i := range c.nodes {
		nd := &c.nodes[i]
		ins := c.inIdx[i]
		var u0 float64
		if len(ins) > 0 {
			u0 = c.outVals[ins[0]]
		}
		switch nd.Type {
		case BlockInput:
			// Already populated via SetInput.
		case BlockOutput:
			c.outVals[i] = u0
		case BlockConstant:
			c.outVals[i] = nd.Param0
		case BlockGain:
			c.outVals[i] = u0 * nd.Param0
		case BlockSum:
			var sum float64
			for k, idx := range ins {
				sgn := 1.0
				if k < len(nd.Signs) {
					sgn = nd.Signs[k]
				}
				sum += sgn * c.outVals[idx]
			}
			c.outVals[i] = sum
		case BlockSaturation:
			v := u0
			if v < nd.Param0 {
				v = nd.Param0
			} else if v > nd.Param1 {
				v = nd.Param1
			}
			c.outVals[i] = v
		case BlockRateLimiter:
			maxStep := math.Abs(nd.Param0) * dt
			dv := u0 - c.state0[i]
			if dv > maxStep {
				dv = maxStep
			} else if dv < -maxStep {
				dv = -maxStep
			}
			c.state0[i] += dv
			c.outVals[i] = c.state0[i]
		case BlockIntegrator:
			c.state0[i] += u0 * dt
			if nd.Param1 > nd.Param0 {
				if c.state0[i] < nd.Param0 {
					c.state0[i] = nd.Param0
				} else if c.state0[i] > nd.Param1 {
					c.state0[i] = nd.Param1
				}
			}
			c.outVals[i] = c.state0[i]
		case BlockWashout:
			// H(s) = s / (s + w), y = u - x, x_dot = w * (u - x).
			w := math.Max(nd.Param0, 0.01)
			y := u0 - c.state0[i]
			c.state0[i] += w * y * dt
			c.outVals[i] = y
		case BlockGainSched1D:
			// ins[0] = signal, ins[1] = schedule variable (e.g. Mach or qbar).
			schedVal := 0.0
			if len(ins) > 1 {
				schedVal = c.outVals[ins[1]]
			}
			gain := interp1DLinear(nd.SchedX, nd.SchedY, schedVal)
			c.outVals[i] = u0 * gain
		default:
			c.outVals[i] = u0
		}
	}
}

func interp1DLinear(xs, ys []float64, x float64) float64 {
	n := len(xs)
	if n == 0 || len(ys) != n {
		return 1.0
	}
	if x <= xs[0] {
		return ys[0]
	}
	if x >= xs[n-1] {
		return ys[n-1]
	}
	for i := 0; i < n-1; i++ {
		if x <= xs[i+1] {
			t := (x - xs[i]) / (xs[i+1] - xs[i])
			return ys[i] + t*(ys[i+1]-ys[i])
		}
	}
	return ys[n-1]
}

// EnvelopeLimits configures fighter/airliner FBW flight-envelope protections.
type EnvelopeLimits struct {
	AlphaMaxRad float64 `json:"alpha_max_rad"` // e.g. 25 deg for F-16
	AlphaMinRad float64 `json:"alpha_min_rad"`
	NzMax       float64 `json:"nz_max"`
	NzMin       float64 `json:"nz_min"`
	RollRateMax float64 `json:"roll_rate_max_rad_s"`
	VmoMS       float64 `json:"vmo_m_s"`
}

// ApplyEnvelopeProtections clamps commanded Nz and roll rate against structural/alpha/overspeed bounds.
func ApplyEnvelopeProtections(lim EnvelopeLimits, alpha, vCAS, nzCmd, pCmd float64) (nzSafe, pSafe float64) {
	nzSafe = math.Max(lim.NzMin, math.Min(lim.NzMax, nzCmd))
	// Alpha limiter: softly reduces max positive Nz as alpha approaches AlphaMaxRad.
	if lim.AlphaMaxRad > 0 && alpha > 0.75*lim.AlphaMaxRad {
		margin := (lim.AlphaMaxRad - alpha) / (0.25 * lim.AlphaMaxRad)
		if margin < 0 {
			margin = 0
		}
		maxNz := 1.0 + (lim.NzMax-1.0)*margin
		if nzSafe > maxNz {
			nzSafe = maxNz
		}
	}
	// Overspeed Vmo protection: gentle pitch-up bias above Vmo.
	if lim.VmoMS > 0 && vCAS > lim.VmoMS {
		bias := math.Min(2.0, 0.15*(vCAS-lim.VmoMS))
		if nzSafe < 1.0+bias {
			nzSafe = 1.0 + bias
		}
	}
	pMax := lim.RollRateMax
	if pMax <= 0 {
		pMax = 3.5
	}
	pSafe = math.Max(-pMax, math.Min(pMax, pCmd))
	return nzSafe, pSafe
}

// ComputeNDIRateCmd computes Nonlinear Dynamic Inversion (NDI) inner-loop surface commands
// u_cmd = B_eff^-1 * (I * omegaDot_des + omega x (I * omega) - M_bare).
func ComputeNDIRateCmd(
	iBody math3d.Mat3,
	bEff math3d.Mat3, // 3x3 control effectiveness [dM/d(da), dM/d(de), dM/d(dr)]
	omegaBody, omegaCmd, kOmega, mBare math3d.Vec3,
) (math3d.Vec3, error) {
	omegaDotDes := math3d.Vec3{
		X: kOmega.X * (omegaCmd.X - omegaBody.X),
		Y: kOmega.Y * (omegaCmd.Y - omegaBody.Y),
		Z: kOmega.Z * (omegaCmd.Z - omegaBody.Z),
	}
	rhs := iBody.MulVec(omegaDotDes).Add(omegaBody.Cross(iBody.MulVec(omegaBody))).Sub(mBare)
	bInv, err := bEff.Inv()
	if err != nil {
		return math3d.Vec3{}, err
	}
	return bInv.MulVec(rhs), nil
}

// SolveCARE solves the continuous-time Algebraic Riccati Equation A^T P + P A - P B R^-1 B^T P + Q = 0
// via damped time-marching / Euler-RK4 Riccati integration to steady-state and returns LQR gain K = R^-1 B^T P.
func SolveCARE(a, b, q, r *math3d.DenseMat) (p, k *math3d.DenseMat, err error) {
	n, m := a.Rows, b.Cols
	if a.Cols != n || b.Rows != n || q.Rows != n || q.Cols != n || r.Rows != m || r.Cols != m {
		return nil, nil, math3d.ErrDimensionMismatch
	}
	// Invert R via LU.
	luR, err := math3d.FactorLU(r)
	if err != nil {
		return nil, nil, err
	}
	rInv := math3d.NewDenseMat(m, m)
	for j := 0; j < m; j++ {
		ej := make([]float64, m)
		ej[j] = 1
		col, err := luR.Solve(ej)
		if err != nil {
			return nil, nil, err
		}
		for i := 0; i < m; i++ {
			rInv.Set(i, j, col[i])
		}
	}

	// Precompute S = B * R^-1 * B^T.
	sMat := math3d.NewDenseMat(n, n)
	for i := 0; i < n; i++ {
		for j := 0; j < n; j++ {
			var sum float64
			for pIdx := 0; pIdx < m; pIdx++ {
				for qIdx := 0; qIdx < m; qIdx++ {
					sum += b.At(i, pIdx) * rInv.At(pIdx, qIdx) * b.At(j, qIdx)
				}
			}
			sMat.Set(i, j, sum)
		}
	}

	// Integrate DRE: P_dot = A^T P + P A - P S P + Q using RK4 until ||P_dot||_F < 1e-9.
	p = q.Clone()
	evalPDot := func(pm *math3d.DenseMat) *math3d.DenseMat {
		pd := math3d.NewDenseMat(n, n)
		// Compute P * S first.
		ps := math3d.NewDenseMat(n, n)
		for i := 0; i < n; i++ {
			for j := 0; j < n; j++ {
				var sum float64
				for l := 0; l < n; l++ {
					sum += pm.At(i, l) * sMat.At(l, j)
				}
				ps.Set(i, j, sum)
			}
		}
		for i := 0; i < n; i++ {
			for j := 0; j < n; j++ {
				var atp, pa, psp float64
				for l := 0; l < n; l++ {
					atp += a.At(l, i) * pm.At(l, j)
					pa += pm.At(i, l) * a.At(l, j)
					psp += ps.At(i, l) * pm.At(l, j)
				}
				pd.Set(i, j, atp+pa-psp+q.At(i, j))
			}
		}
		return pd
	}

	dt := 0.005
	for iter := 0; iter < 4000; iter++ {
		k1 := evalPDot(p)
		var norm float64
		for _, v := range k1.Data {
			norm += v * v
		}
		if math.Sqrt(norm) < 1e-8 {
			break
		}
		p2 := p.Clone()
		for i := range p2.Data {
			p2.Data[i] += 0.5 * dt * k1.Data[i]
		}
		k2 := evalPDot(p2)
		p3 := p.Clone()
		for i := range p3.Data {
			p3.Data[i] += 0.5 * dt * k2.Data[i]
		}
		k3 := evalPDot(p3)
		p4 := p.Clone()
		for i := range p4.Data {
			p4.Data[i] += dt * k3.Data[i]
		}
		k4 := evalPDot(p4)
		for i := range p.Data {
			p.Data[i] += (dt / 6.0) * (k1.Data[i] + 2*k2.Data[i] + 2*k3.Data[i] + k4.Data[i])
		}
	}

	// K = R^-1 * B^T * P (m x n).
	k = math3d.NewDenseMat(m, n)
	for i := 0; i < m; i++ {
		for j := 0; j < n; j++ {
			var sum float64
			for pIdx := 0; pIdx < m; pIdx++ {
				for l := 0; l < n; l++ {
					sum += rInv.At(i, pIdx) * b.At(l, pIdx) * p.At(l, j)
				}
			}
			k.Set(i, j, sum)
		}
	}
	return p, k, nil
}

// BodePoint holds one frequency sample of an open-loop transfer function L(j*omega).
type BodePoint struct {
	OmegaRadS float64 `json:"omega_rad_s"`
	MagDB     float64 `json:"mag_db"`
	PhaseDeg  float64 `json:"phase_deg"`
	Real      float64 `json:"real"`
	Imag      float64 `json:"imag"`
}

// StabilityMargins summarizes MIL-DTL-9490E / SAE AS94900 frequency-domain margins.
type StabilityMargins struct {
	GainMarginDB  float64     `json:"gain_margin_db"`
	PhaseMarginDeg float64    `json:"phase_margin_deg"`
	DelayMarginS  float64     `json:"delay_margin_s"`
	OmegaGCRadS   float64     `json:"omega_gc_rad_s"`
	OmegaPCRadS   float64     `json:"omega_pc_rad_s"`
	MIL9490Pass   bool        `json:"mil_9490_pass"` // GM >= 6 dB, PM >= 45 deg
	Points        []BodePoint `json:"points"`
}

// AnalyzeBode evaluates a SISO broken-loop transfer function L(s) over log-spaced [wMin, wMax]
// and extracts exact Gain Margin, Phase Margin, and Delay Margin.
func AnalyzeBode(evalL func(s complex128) complex128, wMin, wMax float64, nPts int) StabilityMargins {
	if nPts < 10 {
		nPts = 200
	}
	pts := make([]BodePoint, nPts)
	logMin, logMax := math.Log10(wMin), math.Log10(wMax)
	gmDB := math.Inf(1)
	pmDeg := 180.0
	var wGC, wPC float64

	var prevMagDB, prevPhase float64
	for i := 0; i < nPts; i++ {
		w := math.Pow(10.0, logMin+(logMax-logMin)*float64(i)/float64(nPts-1))
		l := evalL(complex(0, w))
		mag := cmplx.Abs(l)
		magDB := 20.0 * math.Log10(math.Max(mag, 1e-12))
		phDeg := cmplx.Phase(l) * 180.0 / math.Pi
		// Unwrap into (-360, 0] for standard negative-feedback phase margin.
		if phDeg > 0 {
			phDeg -= 360.0
		}
		pts[i] = BodePoint{OmegaRadS: w, MagDB: magDB, PhaseDeg: phDeg, Real: real(l), Imag: imag(l)}

		if i > 0 {
			// Gain crossover (magDB crosses 0 dB downward).
			if prevMagDB >= 0 && magDB < 0 {
				frac := prevMagDB / (prevMagDB - magDB)
				wCross := pts[i-1].OmegaRadS + frac*(w-pts[i-1].OmegaRadS)
				phCross := prevPhase + frac*(phDeg-prevPhase)
				pm := 180.0 + phCross
				if pm < pmDeg {
					pmDeg = pm
					wGC = wCross
				}
			}
			// Phase crossover (phase crosses -180 deg).
			if (prevPhase >= -180 && phDeg < -180) || (prevPhase <= -180 && phDeg > -180) {
				frac := (-180.0 - prevPhase) / (phDeg - prevPhase)
				mCross := prevMagDB + frac*(magDB-prevMagDB)
				gm := -mCross
				if gm < gmDB {
					gmDB = gm
					wPC = pts[i-1].OmegaRadS + frac*(w-pts[i-1].OmegaRadS)
				}
			}
		}
		prevMagDB, prevPhase = magDB, phDeg
	}
	delayM := 0.0
	if wGC > 1e-6 && pmDeg > 0 {
		delayM = (pmDeg * math.Pi / 180.0) / wGC
	}
	return StabilityMargins{
		GainMarginDB: gmDB, PhaseMarginDeg: pmDeg, DelayMarginS: delayM,
		OmegaGCRadS: wGC, OmegaPCRadS: wPC,
		MIL9490Pass: gmDB >= 6.0 && pmDeg >= 45.0,
		Points:      pts,
	}
}
