package flight

import (
	"context"
	"errors"
	"math"
	"sync"
	"sync/atomic"

	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

// TelemetryFrame is the fixed-size, zero-pointer snapshot pushed through TelemetryRing
// from the 6-DOF goroutine to internal/ui (#10/#21).
type TelemetryFrame struct {
	TimeS            float64
	Quat             math3d.Quat
	PosLLA           math3d.Vec3 // [lat_rad, lon_rad, alt_m]
	VelNED           math3d.Vec3
	Vtas, Vcas, Mach float64
	Alpha, Beta      float64
	Nx, Ny, Nz       float64
	P, Q, R          float64
	Controls         [model.NumControlSlots]float64
	ThrustN          float64
	FuelFlow         float64
	MassKg           float64
	CGPctMAC         float64
	Flags            uint32
}

// TelemetryRing is a lock-free SPSC ring buffer for real-time 240 Hz UI streaming.
type TelemetryRing struct {
	buf  []TelemetryFrame
	mask uint64
	head atomic.Uint64 // Written by producer
	tail atomic.Uint64 // Written by consumer
}

// NewTelemetryRing allocates a power-of-two capacity lock-free SPSC ring buffer.
func NewTelemetryRing(pow2Cap int) *TelemetryRing {
	const maxTelemetryRingCap = 1 << 20
	if pow2Cap > maxTelemetryRingCap {
		pow2Cap = maxTelemetryRingCap
	}
	c := 1
	for c < pow2Cap {
		c <<= 1
	}
	return &TelemetryRing{
		buf:  make([]TelemetryFrame, c),
		mask: uint64(c - 1),
	}
}

// Push writes one TelemetryFrame without blocking (returns false if full).
func (r *TelemetryRing) Push(f TelemetryFrame) bool {
	if r == nil || len(r.buf) == 0 {
		return false
	}
	h := r.head.Load()
	t := r.tail.Load()
	if h-t >= uint64(len(r.buf)) {
		return false
	}
	r.buf[h&r.mask] = f
	r.head.Store(h + 1)
	return true
}

// Pop reads the oldest TelemetryFrame without blocking (returns false if empty).
func (r *TelemetryRing) Pop() (TelemetryFrame, bool) {
	if r == nil || len(r.buf) == 0 {
		return TelemetryFrame{}, false
	}
	t := r.tail.Load()
	h := r.head.Load()
	if t == h {
		return TelemetryFrame{}, false
	}
	f := r.buf[t&r.mask]
	r.tail.Store(t + 1)
	return f, true
}

// ManeuverType defines built-in flight-test excitation inputs.
type ManeuverType string

const (
	ManeuverStep    ManeuverType = "step"
	ManeuverDoublet ManeuverType = "doublet"
	Maneuver3211    ManeuverType = "3211"
)

// EvalManeuverInput returns excitation amplitude at time t [s] starting at t0 with pulse width dtPulse.
func EvalManeuverInput(kind ManeuverType, t, t0, dtPulse, amp float64) float64 {
	if !isFinite(t) || !isFinite(t0) || !isFinite(dtPulse) || !isFinite(amp) {
		return 0
	}
	tau := t - t0
	if tau < 0 || dtPulse <= 0 {
		return 0
	}
	switch kind {
	case ManeuverStep:
		return amp
	case ManeuverDoublet:
		if tau < dtPulse {
			return amp
		}
		if tau < 2*dtPulse {
			return -amp
		}
	case Maneuver3211:
		if tau < 3*dtPulse {
			return amp
		}
		if tau < 5*dtPulse {
			return -amp
		}
		if tau < 6*dtPulse {
			return amp
		}
		if tau < 7*dtPulse {
			return -amp
		}
	}
	return 0
}

// MonteCarloTrialResult holds the summary metrics of one deterministic dispersion trial.
type MonteCarloTrialResult struct {
	TrialID int
	Seed    uint64
	MaxNz   float64
	MaxAoA  float64
	MinAltM float64
	Passed  bool
}

// splitMix64 provides fast deterministic per-trial seeding.
func splitMix64(x uint64) uint64 {
	x += 0x9e3779b97f4a7c15
	x = (x ^ (x >> 30)) * 0xbf58476d1ce4e5b9
	x = (x ^ (x >> 27)) * 0x94d049bb133111eb
	return x ^ (x >> 31)
}

// RunMonteCarlo executes nTrials parallel deterministic dispersion runs with a fixed baseSeed.
func RunMonteCarlo(
	ctx context.Context,
	nTrials int,
	baseSeed uint64,
	workers int,
	trialFn func(trialID int, seed uint64, unitNormal func() float64) MonteCarloTrialResult,
) ([]MonteCarloTrialResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if nTrials <= 0 {
		return nil, ctx.Err()
	}
	if trialFn == nil {
		return nil, errors.New("flight: trialFn is nil")
	}
	if workers <= 0 {
		workers = 4
	}
	if workers > nTrials {
		workers = nTrials
	}
	results := make([]MonteCarloTrialResult, nTrials)
	jobs := make(chan int, nTrials)
	for i := 0; i < nTrials; i++ {
		jobs <- i
	}
	close(jobs)

	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for id := range jobs {
				if ctx.Err() != nil {
					return
				}
				seed := splitMix64(baseSeed ^ uint64(id+1)*0x517cc1b727220a95)
				rngState := seed
				unitNormal := func() float64 {
					// Box-Muller using deterministic splitMix64 stream.
					rngState = splitMix64(rngState)
					u1 := math.Max(1e-12, float64(rngState>>11)/(1<<53))
					rngState = splitMix64(rngState)
					u2 := float64(rngState>>11) / (1 << 53)
					return math.Sqrt(-2.0*math.Log(u1)) * math.Cos(2.0*math.Pi*u2)
				}
				results[id] = trialFn(id, seed, unitNormal)
			}
		}()
	}
	wg.Wait()
	return results, ctx.Err()
}
