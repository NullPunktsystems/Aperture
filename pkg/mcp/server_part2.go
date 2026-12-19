package mcp

import (
	"context"
	"fmt"
	"github.com/NullPunktsystems/Aperture/pkg/mdao"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/mcpcore"
	"math"
	"strconv"
	"strings"
	"time"
)

// parseAirfoilID normalizes and validates a user-supplied airfoil_id string into a
// valid model.AirfoilSpec supported by pkg/geom/airfoil.FromSpec.
func parseAirfoilID(raw string) (model.AirfoilSpec, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return model.AirfoilSpec{Type: "naca4", Code: "0012"}, nil
	}
	lower := strings.ToLower(trimmed)

	// Supercritical NASA SC(2) presets (e.g. "SC(2)-0714", "SC(2)-0610", "NASA SC(2)-0714").
	if strings.Contains(lower, "sc(2)") || strings.Contains(lower, "sc2") {
		return model.AirfoilSpec{Type: "sc2", Code: trimmed}, nil
	}

	// Supersonic biconvex or diamond presets (e.g. "biconvex", "biconvex-6%", "diamond-0.04").
	for _, kind := range []string{"biconvex", "diamond"} {
		if lower == kind || strings.HasPrefix(lower, kind+"-") || strings.HasPrefix(lower, kind+"_") || strings.HasPrefix(lower, kind+" ") {
			tc := 0.06
			rest := strings.TrimSpace(strings.TrimLeft(lower[len(kind):], "-_ "))
			if rest != "" {
				isPct := strings.HasSuffix(rest, "%")
				numStr := strings.TrimSuffix(rest, "%")
				v, err := strconv.ParseFloat(numStr, 64)
				if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
					return model.AirfoilSpec{}, &DomainError{
						Code:    ErrInvalidParameter,
						Message: fmt.Sprintf("wing_upsert: invalid %s thickness in airfoil_id %q", kind, raw),
					}
				}
				if isPct || v >= 1.0 {
					v /= 100.0
				}
				if v <= 0 || v >= 0.5 {
					return model.AirfoilSpec{}, &DomainError{
						Code:    ErrInvalidParameter,
						Message: fmt.Sprintf("wing_upsert: %s thickness ratio %.3f out of range (0, 0.5) in airfoil_id %q", kind, v, raw),
					}
				}
				tc = v
			}
			return model.AirfoilSpec{Type: kind, Code: trimmed, ThickMax: tc}, nil
		}
	}

	// Strip optional leading "NACA" prefix + separator(s).
	code := trimmed
	if len(code) >= 4 && strings.EqualFold(code[:4], "naca") {
		code = strings.TrimLeft(code[4:], " -_")
	}
	if isAllDigits(code) {
		switch len(code) {
		case 4:
			return model.AirfoilSpec{Type: "naca4", Code: code}, nil
		case 5:
			return model.AirfoilSpec{Type: "naca5", Code: code}, nil
		}
	}

	// NACA 6-series (e.g. "64A006", "NACA 64A006", "64-206", "65A210").
	upper := strings.ToUpper(code)
	if len(upper) >= 5 && upper[0] == '6' && upper[1] >= '3' && upper[1] <= '7' {
		tail := upper[2:]
		if len(tail) > 0 && (tail[0] == 'A' || tail[0] == '-') {
			tail = tail[1:]
		}
		if len(tail) >= 3 && len(tail) <= 4 && isAllDigits(tail) {
			tPct, err := strconv.Atoi(tail[len(tail)-2:])
			if err == nil && tPct > 0 && tPct < 40 {
				return model.AirfoilSpec{
					Type:     "naca6",
					Code:     "NACA" + upper,
					ThickMax: float64(tPct) / 100.0,
				}, nil
			}
		}
	}

	return model.AirfoilSpec{}, &DomainError{
		Code:        ErrInvalidParameter,
		Message:     fmt.Sprintf("wing_upsert: invalid airfoil_id %q (expected NACA 4-digit e.g. 2412, NACA 5-digit e.g. 23012, NACA 6-series e.g. 64A006, SC(2) supercritical, biconvex, or diamond)", raw),
		Remediation: "Provide a valid NACA 4/5/6-series code (with or without 'NACA ' prefix), SC(2)-0714/SC(2)-0610, biconvex, or diamond.",
	}
}

func isAllDigits(s string) bool {
	if len(s) == 0 {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// RecomputeReferenceGeom updates m.Ref (SRef, BRef, CRef/MAC, MRCCAD at 25% MAC)
// from the primary lifting wing, falling back to the primary fuselage midpoint for
// MRCCAD when no lifting wing is present.
func RecomputeReferenceGeom(m *model.AircraftModel) {
	if m == nil {
		return
	}
	type wingMetrics struct {
		area    float64
		span    float64
		mac     float64
		macLE   math3d.Vec3
		isMain  bool
		isVStab bool
	}
	computeWing := func(w model.WingSpec) (wingMetrics, bool) {
		if len(w.Sections) < 2 {
			return wingMetrics{}, false
		}
		var halfArea, macNum, macXNum, macYNum, macZNum float64
		curLE := w.OriginCAD
		prevLE := curLE
		for i, sec := range w.Sections {
			sinD, cosD := math.Sincos(sec.Dihedral)
			if i == 0 {
				curLE = math3d.Vec3{
					X: w.OriginCAD.X,
					Y: w.OriginCAD.Y + sec.SpanY*cosD,
					Z: w.OriginCAD.Z + sec.SpanY*sinD,
				}
				prevLE = curLE
				continue
			}
			prev := w.Sections[i-1]
			ds := sec.SpanY - prev.SpanY
			sweepFrac := sec.SweepFrac
			if sweepFrac == 0 {
				sweepFrac = 0.25
			}
			dxLE := ds*math.Tan(sec.SweepRad) + sweepFrac*(prev.Chord-sec.Chord)
			curLE = math3d.Vec3{
				X: prevLE.X + dxLE,
				Y: prevLE.Y + ds*cosD,
				Z: prevLE.Z + ds*sinD,
			}
			dy := math.Abs(ds)
			if dy > 1e-12 && prev.Chord > 1e-12 {
				c0, c1 := prev.Chord, sec.Chord
				segArea := 0.5 * (c0 + c1) * dy
				lam := c1 / c0
				segMAC := (2.0 / 3.0) * c0 * (1.0 + lam + lam*lam) / (1.0 + lam)
				etaMAC := (1.0 + 2.0*lam) / (3.0 * (1.0 + lam))
				leMAC := prevLE.Lerp(curLE, etaMAC)
				halfArea += segArea
				macNum += segArea * segMAC
				macXNum += segArea * leMAC.X
				macYNum += segArea * leMAC.Y
				macZNum += segArea * leMAC.Z
			}
			prevLE = curLE
		}
		if halfArea <= 1e-9 {
			return wingMetrics{}, false
		}
		mult := 1.0
		if w.Symmetric {
			mult = 2.0
		}
		halfSpan := math.Abs(w.Sections[len(w.Sections)-1].SpanY - w.Sections[0].SpanY)
		macLE := math3d.Vec3{
			X: macXNum / halfArea,
			Y: macYNum / halfArea,
			Z: macZNum / halfArea,
		}
		if w.Symmetric {
			macLE.Y = 0
		}
		roleLower := strings.ToLower(strings.TrimSpace(w.Role))
		return wingMetrics{
			area:    halfArea * mult,
			span:    halfSpan * mult,
			mac:     macNum / halfArea,
			macLE:   macLE,
			isMain:  roleLower == "main_wing",
			isVStab: roleLower == "vstab" || roleLower == "vtail",
		}, true
	}

	var best wingMetrics
	found := false
	for _, w := range m.Geometry.Wings {
		wm, ok := computeWing(w)
		if !ok {
			continue
		}
		if !found {
			best = wm
			found = true
			continue
		}
		// Prefer main_wing over other roles, and non-vstab over vstab; break ties by area.
		if wm.isMain != best.isMain {
			if wm.isMain {
				best = wm
			}
			continue
		}
		if wm.isVStab != best.isVStab {
			if !wm.isVStab {
				best = wm
			}
			continue
		}
		if wm.area > best.area {
			best = wm
		}
	}

	if found && best.area > 1e-6 && best.span > 1e-6 && best.mac > 1e-6 {
		m.Ref.SRef = best.area
		m.Ref.BRef = best.span
		m.Ref.CRef = best.mac
		m.Ref.MRCCAD = math3d.Vec3{
			X: best.macLE.X + 0.25*best.mac,
			Y: best.macLE.Y,
			Z: best.macLE.Z,
		}
		return
	}

	// Fuselage midpoint fallback when no lifting wing exists.
	var bestFuse *model.FuselageSpec
	bestLen := -1.0
	for i := range m.Geometry.Fuselages {
		f := &m.Geometry.Fuselages[i]
		if len(f.Sections) < 2 {
			continue
		}
		l := math.Abs(f.Sections[len(f.Sections)-1].StationX - f.Sections[0].StationX)
		if l > bestLen {
			bestLen = l
			bestFuse = f
		}
	}
	if bestFuse != nil && bestLen > 1e-6 {
		s0 := bestFuse.Sections[0]
		s1 := bestFuse.Sections[len(bestFuse.Sections)-1]
		m.Ref.MRCCAD = math3d.Vec3{
			X: bestFuse.OriginCAD.X + 0.5*(s0.StationX+s1.StationX),
			Y: bestFuse.OriginCAD.Y,
			Z: bestFuse.OriginCAD.Z + 0.5*(s0.CenterZ+s1.CenterZ),
		}
	}
}

func extractFloat(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case float32:
		return float64(x)
	case int:
		return float64(x)
	case int64:
		return float64(x)
	default:
		return 0
	}
}

func extractVec3(v any) math3d.Vec3 {
	switch arr := v.(type) {
	case []any:
		if len(arr) >= 3 {
			return math3d.Vec3{
				X: extractFloat(arr[0]),
				Y: extractFloat(arr[1]),
				Z: extractFloat(arr[2]),
			}
		}
	case []float64:
		if len(arr) >= 3 {
			return math3d.Vec3{X: arr[0], Y: arr[1], Z: arr[2]}
		}
	}
	return math3d.Vec3{}
}

func (s *Server) handleOptimizeRun(ctx context.Context, cur *model.AircraftModel, args map[string]any) *CallToolResult {
	alg, _ := args["algorithm"].(string)
	seed := extractSeed(args)
	maxEvals := 25
	if me, ok := args["max_evaluations"].(float64); ok && !math.IsNaN(me) && !math.IsInf(me, 0) && me > 0 {
		if me > 10000 {
			me = 10000
		}
		maxEvals = int(me)
	}
	prov, cached := s.checkOrRecordProvenance(cur.Revision, "mdao."+alg, args, seed)
	if cached != nil {
		res, _ := TextResult(cached.Payload)
		return res
	}

	prob, err := buildActiveAircraftMDAOProblem(cur, args, "aero.ld_cruise")
	if err != nil {
		return ErrorResult(&DomainError{Code: ErrInvalidParameter, Message: err.Error()})
	}
	prob.ProgressFn = func(ev model.ProgressEvent) {
		mcpcore.ReportProgress(ctx, float64(ev.Completed), float64(ev.Total), ev.Stage)
	}

	var optRes mdao.OptResult
	switch alg {
	case "nelder_mead":
		optRes, err = mdao.OptimizeNelderMead(ctx, prob, nil, mdao.NelderMeadConfig{MaxEvals: maxEvals, Seed: seed})
	case "powell":
		optRes, err = mdao.OptimizePowell(ctx, prob, nil, mdao.PowellConfig{MaxEvals: maxEvals, Seed: seed})
	case "de", "jade":
		optRes, err = mdao.OptimizeDE(ctx, prob, mdao.DEConfig{MaxEvals: maxEvals, JADE: alg == "jade", Seed: seed})
	case "nsga2":
		optRes, err = mdao.OptimizeNSGA2(ctx, prob, mdao.NSGA2Config{MaxEvals: maxEvals, Seed: seed})
	default:
		optRes, err = mdao.OptimizeEGO(ctx, prob, mdao.EGOConfig{InitSamples: min(10, max(4, maxEvals/2)), MaxEvals: maxEvals, Seed: seed})
	}
	if err != nil {
		return ErrorResult(&DomainError{Code: ErrJobCancelled, Message: err.Error()})
	}

	payload := map[string]any{
		"provenance":     prov,
		"algorithm":      optRes.Algorithm,
		"converged":      optRes.Converged,
		"evaluations":    optRes.Evaluations,
		"feasible_count": optRes.FeasibleCount,
		"best_design": map[string]any{
			"x":        optRes.Best.X,
			"metrics":  optRes.Best.Metrics,
			"feasible": optRes.Best.Feasible,
		},
		"pareto_size":  len(optRes.Pareto),
		"artifact_uri": "aperture://runs/" + prov.RunID + "/mdao",
	}
	s.cache.Put(&CachedRun{
		RunID:      prov.RunID,
		CacheKey:   prov.CacheKey,
		SolverID:   prov.SolverID,
		RevisionID: cur.Revision,
		Seed:       seed,
		Payload:    payload,
		CreatedAt:  s.clock(),
	})
	res, _ := TextResult(payload)
	return res
}

func (s *Server) handleDOESample(ctx context.Context, cur *model.AircraftModel, args map[string]any) *CallToolResult {
	method, _ := args["method"].(string)
	n := 16
	if nf, ok := args["sample_count"].(float64); ok && !math.IsNaN(nf) && !math.IsInf(nf, 0) && nf > 0 {
		if nf > 4096 {
			nf = 4096
		}
		n = int(nf)
	}
	seed := extractSeed(args)
	prov, cached := s.checkOrRecordProvenance(cur.Revision, "mdao.doe."+method, args, seed)
	if cached != nil {
		res, _ := TextResult(cached.Payload)
		return res
	}
	var samples [][]float64
	if method == "sobol" {
		samples = mdao.SobolSequence(n, 2)
	} else {
		samples = mdao.LatinHypercube(n, 2, seed, 20)
	}
	payload := map[string]any{
		"provenance":   prov,
		"method":       method,
		"sample_count": len(samples),
		"samples":      samples,
		"artifact_uri": "aperture://runs/" + prov.RunID + "/mdao",
	}
	s.cache.Put(&CachedRun{
		RunID:      prov.RunID,
		CacheKey:   prov.CacheKey,
		SolverID:   prov.SolverID,
		RevisionID: cur.Revision,
		Seed:       seed,
		Payload:    payload,
		CreatedAt:  s.clock(),
	})
	res, _ := TextResult(payload)
	return res
}

func (s *Server) handleSensitivityAnalyze(ctx context.Context, cur *model.AircraftModel, args map[string]any) *CallToolResult {
	method, _ := args["method"].(string)
	seed := extractSeed(args)
	prov, cached := s.checkOrRecordProvenance(cur.Revision, "mdao.sensitivity."+method, args, seed)
	if cached != nil {
		res, _ := TextResult(cached.Payload)
		return res
	}
	metrics := toStringSlice(args["metrics"])
	targetMetric := "aero.ld_cruise"
	if len(metrics) > 0 {
		targetMetric = metrics[0]
	}
	prob, err := buildActiveAircraftMDAOProblem(cur, args, targetMetric)
	if err != nil {
		return ErrorResult(&DomainError{Code: ErrInvalidParameter, Message: err.Error()})
	}
	sobolN := 16
	if sn, ok := extractFiniteFloat(args["sobol_base_n"]); ok && sn >= 4 {
		if sn > 256 {
			sn = 256
		}
		sobolN = int(sn)
	}
	stepRel := 1e-3
	if sr, ok := extractFiniteFloat(args["step_rel"]); ok && sr > 1e-6 && sr < 0.25 {
		stepRel = sr
	}
	u0 := make([]float64, prob.Space.Dim())
	for i, v := range prob.Space.Variables {
		if v.Max > v.Min {
			u0[i] = (v.Nominal - v.Min) / (v.Max - v.Min)
		} else {
			u0[i] = 0.5
		}
	}
	var entries []mdao.SensitivityEntry
	if method == "sobol_global" {
		entries, err = mdao.SobolSensitivity(ctx, prob, sobolN, targetMetric)
	} else {
		entries, err = mdao.LocalSensitivity(ctx, prob, u0, targetMetric, stepRel)
	}
	if err != nil {
		return ErrorResult(&DomainError{Code: ErrSolverNonConv, Message: err.Error()})
	}
	payload := map[string]any{
		"provenance":   prov,
		"method":       method,
		"entries":      entries,
		"artifact_uri": "aperture://runs/" + prov.RunID + "/mdao",
	}
	s.cache.Put(&CachedRun{
		RunID:      prov.RunID,
		CacheKey:   prov.CacheKey,
		SolverID:   prov.SolverID,
		RevisionID: cur.Revision,
		Seed:       seed,
		Payload:    payload,
		CreatedAt:  s.clock(),
	})
	res, _ := TextResult(payload)
	return res
}

func (s *Server) checkOrRecordProvenance(rev model.RevisionID, solverID string, cfg map[string]any, seed uint64) (model.RunProvenance, *CachedRun) {
	hash, _ := model.ComputeProvenanceHash(model.ProvenanceInput{
		AircraftRev:   rev,
		SolverID:      solverID,
		SolverVersion: s.version,
		SolverConfig:  cfg,
		Seed:          seed,
	})
	if hit, ok := s.cache.GetByKey(hash); ok {
		return model.RunProvenance{
			RunID:         hit.RunID,
			CacheKey:      hit.CacheKey,
			AircraftRev:   hit.RevisionID,
			SolverID:      hit.SolverID,
			SolverVersion: s.version,
			Seed:          hit.Seed,
			ComputedAtUTC: hit.CreatedAt.Format(time.RFC3339),
		}, hit
	}
	runID := fmt.Sprintf("run_%06d", s.runSeq.Add(1))
	return model.RunProvenance{
		RunID:         runID,
		CacheKey:      hash,
		AircraftRev:   rev,
		SolverID:      solverID,
		SolverVersion: s.version,
		Seed:          seed,
		ComputedAtUTC: s.clock().Format(time.RFC3339),
	}, nil
}

func (s *Server) notifyResourceUpdated(uri string) {
	s.core.NotifyResourceUpdated(uri)
}

func extractSeed(args map[string]any) uint64 {
	if execMap, ok := args["execution"].(map[string]any); ok {
		if sf, ok := execMap["seed"].(float64); ok && !math.IsNaN(sf) && !math.IsInf(sf, 0) && sf >= 0 {
			return uint64(sf)
		}
	}
	if sf, ok := args["seed"].(float64); ok && !math.IsNaN(sf) && !math.IsInf(sf, 0) && sf >= 0 {
		return uint64(sf)
	}
	return 42
}

func toDomainResult(err error) *CallToolResult {
	if de, ok := err.(*DomainError); ok {
		return ErrorResult(de)
	}
	return ErrorResult(&DomainError{Code: ErrInvalidParameter, Message: err.Error()})
}
