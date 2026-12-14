package component

import (
	"runtime"
	"sync"
	"sync/atomic"

	"github.com/NullPunktsystems/Aperture/pkg/model"
)

// EvaluatedAircraft holds the deterministic evaluated geometry of all fuselages
// and wings in an AircraftModel in canonical model order.
type EvaluatedAircraft struct {
	Fuselages []*EvaluatedFuselage
	Wings     []*EvaluatedWing
}

func resolveWorkerCount(n, workers int) int {
	if n <= 1 || workers == 1 {
		return 1
	}
	if workers <= 0 {
		workers = runtime.GOMAXPROCS(0)
	}
	if workers < 1 {
		return 1
	}
	if workers > n {
		return n
	}
	return workers
}

func runIndexedParallel(n, workers int, fn func(i int)) {
	if n <= 0 {
		return
	}
	w := resolveWorkerCount(n, workers)
	if w <= 1 {
		for i := 0; i < n; i++ {
			fn(i)
		}
		return
	}
	var next atomic.Int64
	var wg sync.WaitGroup
	wg.Add(w)
	for g := 0; g < w; g++ {
		go func() {
			defer wg.Done()
			for {
				i := int(next.Add(1) - 1)
				if i >= n {
					return
				}
				fn(i)
			}
		}()
	}
	wg.Wait()
}

// EvaluateFuselagesParallel evaluates each FuselageSpec across up to workers
// goroutines (workers <= 0 uses runtime.GOMAXPROCS(0); workers == 1 runs
// sequentially). Results are collected into pre-allocated index-addressed slots
// and the lowest-index error is returned for strict determinism.
func EvaluateFuselagesParallel(specs []model.FuselageSpec, nCirc, workers int) ([]*EvaluatedFuselage, error) {
	n := len(specs)
	if n == 0 {
		return nil, nil
	}
	out := make([]*EvaluatedFuselage, n)
	errs := make([]error, n)
	runIndexedParallel(n, workers, func(i int) {
		out[i], errs[i] = EvaluateFuselage(specs[i], nCirc)
	})
	for i := 0; i < n; i++ {
		if errs[i] != nil {
			return nil, errs[i]
		}
	}
	return out, nil
}

// EvaluateWingsParallel evaluates each WingSpec across up to workers goroutines
// (workers <= 0 uses runtime.GOMAXPROCS(0); workers == 1 runs sequentially).
// Results are collected into pre-allocated index-addressed slots and the
// lowest-index error is returned for strict determinism.
func EvaluateWingsParallel(specs []model.WingSpec, nAirfoilPts, workers int) ([]*EvaluatedWing, error) {
	n := len(specs)
	if n == 0 {
		return nil, nil
	}
	out := make([]*EvaluatedWing, n)
	errs := make([]error, n)
	runIndexedParallel(n, workers, func(i int) {
		out[i], errs[i] = EvaluateWing(specs[i], nAirfoilPts)
	})
	for i := 0; i < n; i++ {
		if errs[i] != nil {
			return nil, errs[i]
		}
	}
	return out, nil
}

// EvaluateAircraftComponents evaluates all fuselages and wings of m concurrently
// in a single bounded worker pool (workers <= 0 uses runtime.GOMAXPROCS(0);
// workers == 1 runs sequentially). Output order and error precedence (fuselages
// in slice order, then wings in slice order) are strictly deterministic.
func EvaluateAircraftComponents(m *model.AircraftModel, nCirc, nAirfoilPts, workers int) (*EvaluatedAircraft, error) {
	if m == nil {
		return &EvaluatedAircraft{}, nil
	}
	nFus := len(m.Geometry.Fuselages)
	nWing := len(m.Geometry.Wings)
	total := nFus + nWing
	if total == 0 {
		return &EvaluatedAircraft{}, nil
	}
	fuses := make([]*EvaluatedFuselage, nFus)
	wings := make([]*EvaluatedWing, nWing)
	errs := make([]error, total)

	runIndexedParallel(total, workers, func(i int) {
		if i < nFus {
			fuses[i], errs[i] = EvaluateFuselage(m.Geometry.Fuselages[i], nCirc)
			return
		}
		wi := i - nFus
		wings[wi], errs[i] = EvaluateWing(m.Geometry.Wings[wi], nAirfoilPts)
	})
	for i := 0; i < total; i++ {
		if errs[i] != nil {
			return nil, errs[i]
		}
	}
	return &EvaluatedAircraft{
		Fuselages: fuses,
		Wings:     wings,
	}, nil
}
