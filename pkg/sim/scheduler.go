// Package sim provides Aperture's 4-lane priority job scheduler, deterministic
// run provenance manager, and content-addressed disk/memory run cache.
package sim

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/model"
)

// Lane identifies one of Aperture's 4 execution priority lanes (docs/plan/01-system-architecture.md).
type Lane uint8

const (
	LaneInteractive Lane = 0 // Highest priority: UI interactive L0/L1/L2, CAD rebuilds
	LaneSimulation  Lane = 1 // 6-DOF real-time / trim / eigenmode runs
	LaneSweep       Lane = 2 // Multi-point polars, AeroDB builds, MDAO evaluations
	LaneBackground  Lane = 3 // Lowest priority: L3 heavy panels, L4 external CFD, TDP bundles
	NumLanes             = 4
)

// JobState tracks the lifecycle of a scheduled job.
type JobState string

const (
	JobQueued    JobState = "queued"
	JobRunning   JobState = "running"
	JobCompleted JobState = "completed"
	JobFailed    JobState = "failed"
	JobCancelled JobState = "cancelled"
)

// JobHandle allows callers (UI, CLI, MCP) to monitor, wait on, or cancel an async job.
type JobHandle struct {
	ID         string
	Lane       Lane
	Provenance model.RunProvenance

	mu       sync.RWMutex
	state    JobState
	progress model.ProgressEvent
	result   any
	err      error
	done     chan struct{}
	cancel   context.CancelFunc
}

func (h *JobHandle) State() JobState {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.state
}

func (h *JobHandle) Progress() model.ProgressEvent {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.progress
}

func (h *JobHandle) Cancel() {
	if h.cancel != nil {
		h.cancel()
	}
}

func (h *JobHandle) Wait(ctx context.Context) (any, error) {
	select {
	case <-h.done:
		h.mu.RLock()
		defer h.mu.RUnlock()
		return h.result, h.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// JobFunc is executed by the scheduler with cancellation context and progress callback.
type JobFunc func(ctx context.Context, report func(model.ProgressEvent)) (any, error)

type queuedJob struct {
	handle *JobHandle
	ctx    context.Context
	fn     JobFunc
}

// Scheduler runs jobs across 4 priority lanes with bounded concurrency and
// deterministic run-ID assignment.
type Scheduler struct {
	mu      sync.Mutex
	cond    *sync.Cond
	queues  [NumLanes][]*queuedJob
	closed  bool
	workers int
	wg      sync.WaitGroup
	seq     atomic.Uint64
}

// NewScheduler starts a 4-lane priority scheduler with the given worker count.
func NewScheduler(workers int) *Scheduler {
	if workers <= 0 {
		workers = 4
	}
	s := &Scheduler{workers: workers}
	s.cond = sync.NewCond(&s.mu)
	s.wg.Add(workers)
	for i := 0; i < workers; i++ {
		go s.workerLoop()
	}
	return s
}

// Submit enqueues a job onto the specified priority lane.
func (s *Scheduler) Submit(ctx context.Context, lane Lane, prov model.RunProvenance, fn JobFunc) *JobHandle {
	if lane >= NumLanes {
		lane = LaneBackground
	}
	runID := prov.RunID
	if runID == "" {
		n := s.seq.Add(1)
		runID = fmt.Sprintf("run-%08d", n)
		prov.RunID = runID
	}
	jCtx, cancel := context.WithCancel(ctx)
	h := &JobHandle{
		ID:         runID,
		Lane:       lane,
		Provenance: prov,
		state:      JobQueued,
		done:       make(chan struct{}),
		cancel:     cancel,
	}

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		h.state = JobCancelled
		h.err = errors.New("sim: scheduler closed")
		close(h.done)
		return h
	}
	s.queues[lane] = append(s.queues[lane], &queuedJob{handle: h, ctx: jCtx, fn: fn})
	s.cond.Signal()
	s.mu.Unlock()
	return h
}

func (s *Scheduler) workerLoop() {
	defer s.wg.Done()
	for {
		s.mu.Lock()
		var job *queuedJob
		for !s.closed {
			for lane := Lane(0); lane < NumLanes; lane++ {
				if len(s.queues[lane]) > 0 {
					job = s.queues[lane][0]
					s.queues[lane] = s.queues[lane][1:]
					break
				}
			}
			if job != nil {
				break
			}
			s.cond.Wait()
		}
		if job == nil && s.closed {
			s.mu.Unlock()
			return
		}
		s.mu.Unlock()

		s.runJob(job)
	}
}

func (s *Scheduler) runJob(q *queuedJob) {
	h := q.handle
	start := time.Now()
	if q.ctx.Err() != nil {
		h.mu.Lock()
		h.state = JobCancelled
		h.err = q.ctx.Err()
		h.mu.Unlock()
		close(h.done)
		return
	}
	h.mu.Lock()
	h.state = JobRunning
	h.mu.Unlock()

	res, err := q.fn(q.ctx, func(ev model.ProgressEvent) {
		ev.RunID = h.ID
		ev.Elapsed = time.Since(start)
		h.mu.Lock()
		h.progress = ev
		h.mu.Unlock()
	})

	h.mu.Lock()
	h.Provenance.DurationNs = time.Since(start).Nanoseconds()
	h.Provenance.ComputedAtUTC = time.Now().UTC().Format(time.RFC3339Nano)
	h.result = res
	h.err = err
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		h.state = JobCancelled
	} else if err != nil {
		h.state = JobFailed
	} else {
		h.state = JobCompleted
	}
	h.mu.Unlock()
	close(h.done)
}

// Close stops accepting new jobs and waits for running workers to exit.
func (s *Scheduler) Close() {
	s.mu.Lock()
	s.closed = true
	s.cond.Broadcast()
	s.mu.Unlock()
	s.wg.Wait()
}

// RunCache is a deterministic content-addressed in-memory + optional disk cache
// keyed by model.ProvenanceHash.
type RunCache struct {
	mu      sync.RWMutex
	mem     map[model.ProvenanceHash][]byte
	diskDir string
}

// NewRunCache creates a RunCache. If diskDir is non-empty, entries are persisted
// under diskDir/<prefix2>/<hash>.bin.
func NewRunCache(diskDir string) *RunCache {
	return &RunCache{
		mem:     make(map[model.ProvenanceHash][]byte),
		diskDir: diskDir,
	}
}

func (c *RunCache) diskPath(key model.ProvenanceHash) string {
	s := string(key)
	if len(s) > 5 && s[:5] == "prov:" {
		s = s[5:]
	}
	prefix := "00"
	if len(s) >= 2 {
		prefix = s[:2]
	}
	return filepath.Join(c.diskDir, prefix, s+".bin")
}

func (c *RunCache) Get(key model.ProvenanceHash) ([]byte, bool) {
	c.mu.RLock()
	if b, ok := c.mem[key]; ok {
		out := make([]byte, len(b))
		copy(out, b)
		c.mu.RUnlock()
		return out, true
	}
	c.mu.RUnlock()

	if c.diskDir != "" {
		raw, err := os.ReadFile(c.diskPath(key))
		if err == nil {
			c.mu.Lock()
			c.mem[key] = raw
			c.mu.Unlock()
			out := make([]byte, len(raw))
			copy(out, raw)
			return out, true
		}
	}
	return nil, false
}

func (c *RunCache) Put(key model.ProvenanceHash, payload []byte) error {
	cp := make([]byte, len(payload))
	copy(cp, payload)
	c.mu.Lock()
	c.mem[key] = cp
	c.mu.Unlock()

	if c.diskDir != "" {
		p := c.diskPath(key)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		tmp := p + ".tmp"
		if err := os.WriteFile(tmp, cp, 0o644); err != nil {
			return err
		}
		return os.Rename(tmp, p)
	}
	return nil
}
