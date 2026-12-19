package evo

import (
	"math"
	"math/rand"
	"slices"
)

// =============================================================================
// NSGA-II Multi-Objective Operators (Deterministic)
// =============================================================================

func candidateHasInvalidValues(c Candidate) bool {
	if !isFiniteF64(c.ConstraintViol) || !isFiniteF64(c.ScalarScore) {
		return true
	}
	for _, v := range c.Objectives {
		if !isFiniteF64(v) {
			return true
		}
	}
	return false
}

func allFiniteF64(xs []float64) bool {
	for _, v := range xs {
		if !isFiniteF64(v) {
			return false
		}
	}
	return true
}

func sanitizeCandidate(c Candidate) Candidate {
	if candidateHasInvalidValues(c) {
		nObj := len(c.Objectives)
		if nObj == 0 {
			nObj = len(c.ObjectiveNames)
		}
		inv := invalidCandidate(c.ID, c.Part, c.Generation, c.Genome, nObj)
		inv.ObjectiveNames = c.ObjectiveNames
		return inv
	}
	for k, v := range c.Metrics {
		if !isFiniteF64(v) {
			c.Metrics[k] = 0
		}
	}
	return c
}

func dominates(a, b Candidate) bool {
	aInvalid := candidateHasInvalidValues(a)
	bInvalid := candidateHasInvalidValues(b)
	if aInvalid && bInvalid {
		return false
	}
	if aInvalid {
		return false
	}
	if bInvalid {
		return true
	}
	if a.ConstraintViol < b.ConstraintViol-1e-9 {
		return true
	}
	if a.ConstraintViol > b.ConstraintViol+1e-9 {
		return false
	}
	betterInOne := false
	for i := 0; i < len(a.Objectives) && i < len(b.Objectives); i++ {
		if a.Objectives[i] > b.Objectives[i] {
			return false
		}
		if a.Objectives[i] < b.Objectives[i] {
			betterInOne = true
		}
	}
	return betterInOne
}

// compareDominance returns +1 if a dominates b, -1 if b dominates a, and 0 if mutually non-dominated.
func compareDominance(a *Candidate, aInvalid bool, b *Candidate, bInvalid bool) int {
	if aInvalid {
		if bInvalid {
			return 0
		}
		return -1
	}
	if bInvalid {
		return 1
	}
	if a.ConstraintViol < b.ConstraintViol-1e-9 {
		return 1
	}
	if a.ConstraintViol > b.ConstraintViol+1e-9 {
		return -1
	}
	nObj := len(a.Objectives)
	if len(b.Objectives) < nObj {
		nObj = len(b.Objectives)
	}
	aBetter := false
	bBetter := false
	ao := a.Objectives
	bo := b.Objectives
	for i := 0; i < nObj; i++ {
		if ao[i] < bo[i] {
			if bBetter {
				return 0
			}
			aBetter = true
		} else if bo[i] < ao[i] {
			if aBetter {
				return 0
			}
			bBetter = true
		}
	}
	if aBetter {
		return 1
	}
	if bBetter {
		return -1
	}
	return 0
}

func assignNSGA2Ranks(pop []Candidate) {
	n := len(pop)
	if n == 0 {
		return
	}
	invalid := make([]bool, n)
	for i := range pop {
		invalid[i] = candidateHasInvalidValues(pop[i])
	}

	// Flat linked-list adjacency slab for domination edges: 3 contiguous allocs instead of n slices.
	head := make([]int, n)
	for i := range head {
		head[i] = -1
	}
	toNode := make([]int, 0, n*4)
	nextEdge := make([]int, 0, n*4)
	domCount := make([]int, n)

	for p := 0; p < n; p++ {
		ap := &pop[p]
		invP := invalid[p]
		for q := p + 1; q < n; q++ {
			cmp := compareDominance(ap, invP, &pop[q], invalid[q])
			if cmp > 0 {
				eIdx := len(toNode)
				toNode = append(toNode, q)
				nextEdge = append(nextEdge, head[p])
				head[p] = eIdx
				domCount[q]++
			} else if cmp < 0 {
				eIdx := len(toNode)
				toNode = append(toNode, p)
				nextEdge = append(nextEdge, head[q])
				head[q] = eIdx
				domCount[p]++
			}
		}
	}

	ranked := make([]bool, n)
	frontNodes := make([]int, 0, n)
	frontOffs := make([]int, 0, 16)
	frontOffs = append(frontOffs, 0)
	for p := 0; p < n; p++ {
		if domCount[p] == 0 {
			pop[p].Rank = 0
			ranked[p] = true
			frontNodes = append(frontNodes, p)
		}
	}
	frontOffs = append(frontOffs, len(frontNodes))

	maxFrontLen := len(frontNodes)
	for r := 0; ; r++ {
		start, end := frontOffs[r], frontOffs[r+1]
		if start == end {
			break
		}
		nextStart := len(frontNodes)
		for idx := start; idx < end; idx++ {
			p := frontNodes[idx]
			for e := head[p]; e != -1; e = nextEdge[e] {
				q := toNode[e]
				domCount[q]--
				if domCount[q] == 0 {
					pop[q].Rank = r + 1
					ranked[q] = true
					frontNodes = append(frontNodes, q)
				}
			}
		}
		if len(frontNodes) == nextStart {
			break
		}
		if fl := len(frontNodes) - nextStart; fl > maxFrontLen {
			maxFrontLen = fl
		}
		frontOffs = append(frontOffs, len(frontNodes))
	}

	if len(frontNodes) < n {
		leftStart := len(frontNodes)
		nFronts := len(frontOffs) - 1
		for i := 0; i < n; i++ {
			if !ranked[i] {
				pop[i].Rank = nFronts
				frontNodes = append(frontNodes, i)
			}
		}
		if fl := len(frontNodes) - leftStart; fl > maxFrontLen {
			maxFrontLen = fl
		}
		frontOffs = append(frontOffs, len(frontNodes))
	}

	// Crowding distance per front, reusing a single order slice across all fronts and objectives.
	order := make([]int, maxFrontLen)
	nFronts := len(frontOffs) - 1
	for f := 0; f < nFronts; f++ {
		front := frontNodes[frontOffs[f]:frontOffs[f+1]]
		m := len(front)
		if m == 0 {
			continue
		}
		for _, idx := range front {
			pop[idx].CrowdingDist = 0
		}
		if m <= 2 {
			for _, idx := range front {
				pop[idx].CrowdingDist = math.Inf(1)
			}
			continue
		}
		nObj := len(pop[front[0]].Objectives)
		for _, idx := range front[1:] {
			if len(pop[idx].Objectives) < nObj {
				nObj = len(pop[idx].Objectives)
			}
		}
		ord := order[:m]
		for obj := 0; obj < nObj; obj++ {
			copy(ord, front)
			slices.SortFunc(ord, func(a, b int) int {
				vi := pop[a].Objectives[obj]
				vj := pop[b].Objectives[obj]
				fi := isFiniteF64(vi)
				fj := isFiniteF64(vj)
				if fi != fj {
					if fi {
						return -1
					}
					return 1
				}
				if !fi {
					return 0
				}
				if vi < vj {
					return -1
				}
				if vi > vj {
					return 1
				}
				return 0
			})
			pop[ord[0]].CrowdingDist = math.Inf(1)
			pop[ord[m-1]].CrowdingDist = math.Inf(1)
			span := pop[ord[m-1]].Objectives[obj] - pop[ord[0]].Objectives[obj]
			if !isFiniteF64(span) || span < 1e-12 {
				continue
			}
			invSpan := 1.0 / span
			for k := 1; k < m-1; k++ {
				if !math.IsInf(pop[ord[k]].CrowdingDist, 1) {
					diff := (pop[ord[k+1]].Objectives[obj] - pop[ord[k-1]].Objectives[obj]) * invSpan
					if isFiniteF64(diff) && diff >= 0 {
						pop[ord[k]].CrowdingDist += diff
					}
				}
			}
		}
	}
}

func tournamentSelect(pop []Candidate, rng *rand.Rand) Candidate {
	if len(pop) == 0 {
		return Candidate{}
	}
	if len(pop) == 1 || rng == nil {
		return pop[0]
	}
	a := pop[rng.Intn(len(pop))]
	b := pop[rng.Intn(len(pop))]
	if a.Rank < b.Rank {
		return a
	}
	if b.Rank < a.Rank {
		return b
	}
	aCDValid := !math.IsNaN(a.CrowdingDist)
	bCDValid := !math.IsNaN(b.CrowdingDist)
	if aCDValid && bCDValid {
		if a.CrowdingDist > b.CrowdingDist {
			return a
		}
		if b.CrowdingDist > a.CrowdingDist {
			return b
		}
	} else if aCDValid {
		return a
	} else if bCDValid {
		return b
	}
	aScoreValid := isFiniteF64(a.ScalarScore)
	bScoreValid := isFiniteF64(b.ScalarScore)
	if aScoreValid && !bScoreValid {
		return a
	}
	if !aScoreValid && bScoreValid {
		return b
	}
	if a.ScalarScore >= b.ScalarScore {
		return a
	}
	return b
}

func sbxCrossover(p1, p2, lo, hi []float64, prob, etaC float64, rng *rand.Rand) ([]float64, []float64) {
	c1 := make([]float64, len(p1))
	c2 := make([]float64, len(p2))
	sbxCrossoverInto(p1, p2, lo, hi, prob, etaC, rng, c1, c2)
	return c1, c2
}

func sbxCrossoverInto(p1, p2, lo, hi []float64, prob, etaC float64, rng *rand.Rand, c1, c2 []float64) {
	copy(c1, p1)
	copy(c2, p2)
	n := len(p1)
	if len(p2) < n {
		n = len(p2)
	}
	if len(lo) < n {
		n = len(lo)
	}
	if len(hi) < n {
		n = len(hi)
	}
	if len(c1) < n {
		n = len(c1)
	}
	if len(c2) < n {
		n = len(c2)
	}
	if n == 0 || rng == nil || !isFiniteF64(prob) || rng.Float64() > prob {
		return
	}
	if !isFiniteF64(etaC) || etaC < 0 {
		etaC = 15.0
	}
	invExp := 1.0 / (etaC + 1.0)
	for i := 0; i < n; i++ {
		if rng.Float64() > 0.5 {
			continue
		}
		if !isFiniteF64(p1[i]) || !isFiniteF64(p2[i]) {
			c1[i] = clamp(p1[i], lo[i], hi[i])
			c2[i] = clamp(p2[i], lo[i], hi[i])
			continue
		}
		if math.Abs(p1[i]-p2[i]) < 1e-12 {
			continue
		}
		u := rng.Float64()
		var betaq float64
		if u <= 0.5 {
			betaq = math.Pow(2.0*u, invExp)
		} else {
			betaq = math.Pow(1.0/math.Max(1e-12, 2.0*(1.0-u)), invExp)
		}
		v1 := 0.5 * ((1.0+betaq)*p1[i] + (1.0-betaq)*p2[i])
		v2 := 0.5 * ((1.0-betaq)*p1[i] + (1.0+betaq)*p2[i])
		c1[i] = clamp(v1, lo[i], hi[i])
		c2[i] = clamp(v2, lo[i], hi[i])
	}
}

func polyMutate(g, lo, hi []float64, prob, etaM float64, rng *rand.Rand) {
	polyMutateScaled(g, lo, hi, prob, etaM, 0.25, rng)
}

func polyMutateScaled(g, lo, hi []float64, prob, etaM, sigma float64, rng *rand.Rand) {
	if rng == nil || !isFiniteF64(prob) || prob <= 0 {
		return
	}
	if !isFiniteF64(etaM) || etaM < 0 {
		etaM = 20.0
	}
	if !isFiniteF64(sigma) || sigma <= 0 {
		sigma = 0.25
	}
	n := len(g)
	if len(lo) < n {
		n = len(lo)
	}
	if len(hi) < n {
		n = len(hi)
	}
	invExp := 1.0 / (etaM + 1.0)
	for i := 0; i < n; i++ {
		if rng.Float64() > prob {
			continue
		}
		u := rng.Float64()
		var delta float64
		if u < 0.5 {
			delta = math.Pow(2.0*u, invExp) - 1.0
		} else {
			delta = 1.0 - math.Pow(2.0*(1.0-u), invExp)
		}
		g[i] = clamp(g[i]+delta*(hi[i]-lo[i])*sigma, lo[i], hi[i])
	}
}

func bestCandidate(pop []Candidate) Candidate {
	if len(pop) == 0 {
		return Candidate{}
	}
	best := pop[0]
	bestFinite := isFiniteF64(best.ScalarScore)
	for _, c := range pop[1:] {
		cFinite := isFiniteF64(c.ScalarScore)
		if cFinite && (!bestFinite || c.ScalarScore > best.ScalarScore) {
			best = c
			bestFinite = true
		}
	}
	return best
}

func invalidCandidate(id string, part PartKind, gen int, g []float64, nObj int) Candidate {
	objs := make([]float64, nObj)
	for i := range objs {
		objs[i] = 1e6
	}
	return Candidate{
		ID:             id,
		Part:           part,
		Generation:     gen,
		Genome:         append([]float64(nil), g...),
		Objectives:     objs,
		ConstraintViol: 1e6,
		ScalarScore:    -1e6,
	}
}

func clampGenome(g, lo, hi []float64) []float64 {
	out := make([]float64, len(g))
	for i := range g {
		if i < len(lo) && i < len(hi) {
			out[i] = clamp(g[i], lo[i], hi[i])
		} else if isFiniteF64(g[i]) {
			out[i] = g[i]
		}
	}
	return out
}

func clamp(v, lo, hi float64) float64 {
	if lo > hi {
		lo, hi = hi, lo
	}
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

func copyMetrics(m map[string]float64) map[string]float64 {
	out := make(map[string]float64, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func buildPretrainedInputInto(cfg EvolutionConfig, g, dst []float64) []float64 {
	if cfg.Part == PartAirfoilCST && len(g) >= 8 && len(dst) >= 12 {
		copy(dst[:8], g[:8])
		dst[8] = cfg.FlightMach
		dst[9] = 6.477
		dst[10] = cfg.AlphaDeg
		dst[11] = 0.002
		return dst[:12]
	}
	if cfg.Part == PartWingPlanform && len(g) >= 5 && len(dst) >= 10 {
		span := 2.0 * g[0]
		rootC := 4.5
		tipC := rootC * g[2]
		dst[0] = span
		dst[1] = rootC
		dst[2] = tipC
		dst[3] = g[1] * 180.0 / math.Pi
		dst[4] = g[4] * 180.0 / math.Pi
		dst[5] = g[3] * 180.0 / math.Pi
		dst[6] = 0.06
		dst[7] = 25.0
		dst[8] = cfg.FlightMach
		dst[9] = cfg.AlphaDeg
		return dst[:10]
	}
	return g
}

func buildPretrainedInput(cfg EvolutionConfig, g []float64) []float64 {
	if cfg.Part == PartAirfoilCST && len(g) >= 8 {
		return []float64{g[0], g[1], g[2], g[3], g[4], g[5], g[6], g[7], cfg.FlightMach, 6.477, cfg.AlphaDeg, 0.002}
	}
	if cfg.Part == PartWingPlanform && len(g) >= 5 {
		span := 2.0 * g[0]
		rootC := 4.5
		tipC := rootC * g[2]
		return []float64{span, rootC, tipC, g[1] * 180.0 / math.Pi, g[4] * 180.0 / math.Pi, g[3] * 180.0 / math.Pi, 0.06, 25.0, cfg.FlightMach, cfg.AlphaDeg}
	}
	return g
}
