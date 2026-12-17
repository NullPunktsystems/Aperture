package component

import (
	"math"
	"sync"

	"github.com/NullPunktsystems/Aperture/pkg/geom/airfoil"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

const (
	afCacheCap  = 256
	fnvOff64A   = uint64(14695981039346656037)
	fnvPrime64A = uint64(1099511628211)
	fnvOff64B   = uint64(0x9e3779b97f4a7c15)
	fnvPrime64B = uint64(0xbf58476d1ce4e5b9)
)

type afHashKey [2]uint64

func hashAirfoilSpec(spec model.AirfoilSpec, nPts int) afHashKey {
	h1, h2 := fnvOff64A, fnvOff64B
	mixU64 := func(v uint64) {
		h1 ^= v
		h1 *= fnvPrime64A
		h2 ^= v + 0x9e3779b97f4a7c15 + (h2 << 6) + (h2 >> 2)
		h2 *= fnvPrime64B
	}
	mixF64 := func(v float64) {
		if math.IsNaN(v) {
			mixU64(0x7ff8000000000001)
			return
		}
		if v == 0 {
			mixU64(0)
			return
		}
		mixU64(math.Float64bits(v))
	}
	mixStr := func(s string) {
		mixU64(uint64(len(s)))
		for i := 0; i < len(s); i++ {
			h1 ^= uint64(s[i])
			h1 *= fnvPrime64A
			h2 ^= uint64(s[i]) + uint64(i)*31
			h2 *= fnvPrime64B
		}
	}

	mixU64(uint64(nPts))
	mixStr(spec.Type)
	mixStr(spec.Code)
	mixStr(spec.FileRef)
	mixU64(uint64(len(spec.UpperCST)))
	for _, v := range spec.UpperCST {
		mixF64(v)
	}
	mixU64(uint64(len(spec.LowerCST)))
	for _, v := range spec.LowerCST {
		mixF64(v)
	}
	mixF64(spec.ThickMax)
	mixF64(spec.TEGap)
	return afHashKey{h1, h2}
}

type airfoilSectionCache struct {
	mu      sync.RWMutex
	entries map[afHashKey]*airfoil.Section
	ring    [afCacheCap]afHashKey
	pos     int
	filled  bool
}

var globalAirfoilCache = &airfoilSectionCache{
	entries: make(map[afHashKey]*airfoil.Section, afCacheCap),
}

// cachedAirfoilFromSpec memoizes immutable airfoil.Section evaluations by full
// AirfoilSpec + nPts so repeated multi-section wing evaluations avoid
// redundant CST/NACA sampling and CamberAt table construction.
func cachedAirfoilFromSpec(spec model.AirfoilSpec, nPts int) (*airfoil.Section, error) {
	k := hashAirfoilSpec(spec, nPts)
	globalAirfoilCache.mu.RLock()
	sec, ok := globalAirfoilCache.entries[k]
	globalAirfoilCache.mu.RUnlock()
	if ok {
		return sec, nil
	}
	sec, err := airfoil.FromSpec(spec, nPts)
	if err != nil {
		return nil, err
	}
	globalAirfoilCache.mu.Lock()
	if _, exists := globalAirfoilCache.entries[k]; !exists {
		if globalAirfoilCache.filled {
			delete(globalAirfoilCache.entries, globalAirfoilCache.ring[globalAirfoilCache.pos])
		}
		globalAirfoilCache.ring[globalAirfoilCache.pos] = k
		globalAirfoilCache.pos++
		if globalAirfoilCache.pos >= afCacheCap {
			globalAirfoilCache.pos = 0
			globalAirfoilCache.filled = true
		}
		globalAirfoilCache.entries[k] = sec
	}
	globalAirfoilCache.mu.Unlock()
	return sec, nil
}

type circTrigPair struct {
	cos []float64
	sin []float64
}

var (
	circTrigMu    sync.RWMutex
	circTrigCache = make(map[int]circTrigPair, 8)
)

// getCircTrigTable returns cached (cos, sin) tables for theta_j = 2*pi*j/nCirc, j=0..nCirc.
func getCircTrigTable(nCirc int) circTrigPair {
	circTrigMu.RLock()
	tp, ok := circTrigCache[nCirc]
	circTrigMu.RUnlock()
	if ok {
		return tp
	}
	cosT := make([]float64, nCirc+1)
	sinT := make([]float64, nCirc+1)
	step := 2.0 * math.Pi / float64(nCirc)
	for j := 0; j <= nCirc; j++ {
		st, ct := math.Sincos(step * float64(j))
		cosT[j] = ct
		sinT[j] = st
	}
	tp = circTrigPair{cos: cosT, sin: sinT}
	circTrigMu.Lock()
	if len(circTrigCache) < 32 {
		circTrigCache[nCirc] = tp
	}
	circTrigMu.Unlock()
	return tp
}
