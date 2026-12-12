package mcp

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"
)

// BudgetConfig enforces CPU, concurrency, panel-count, and wall-clock safety budgets.
type BudgetConfig struct {
	MaxConcurrentJobs int
	DefaultTimeout    time.Duration
	MaxTimeout        time.Duration
	MaxVLMPanels      int
	Max3DPanels       int
}

// DefaultBudgetConfig returns safe industrial defaults for local & CI servers.
func DefaultBudgetConfig() BudgetConfig {
	return BudgetConfig{
		MaxConcurrentJobs: 4,
		DefaultTimeout:    30 * time.Second,
		MaxTimeout:        30 * time.Minute,
		MaxVLMPanels:      4000,
		Max3DPanels:       15000,
	}
}

// JobState represents the lifecycle state of an async MCP compute job.
type JobState string

const (
	JobQueued    JobState = "queued"
	JobRunning   JobState = "running"
	JobCompleted JobState = "completed"
	JobFailed    JobState = "failed"
	JobCancelled JobState = "cancelled"
)

// JobRecord tracks an async long-running tool execution.
type JobRecord struct {
	JobID     string          `json:"job_id"`
	RunID     string          `json:"run_id"`
	ToolName  string          `json:"tool_name"`
	Status    JobState        `json:"status"`
	Progress  float64         `json:"progress"`
	Message   string          `json:"message,omitempty"`
	StartedAt time.Time       `json:"started_at"`
	EndedAt   time.Time       `json:"ended_at,omitempty"`
	Result    *CallToolResult `json:"result,omitempty"`
	ErrMsg    string          `json:"error,omitempty"`

	cancel context.CancelFunc
}

// ProgressEmitter delivers MCP notifications/progress messages to the client.
type ProgressEmitter func(token any, progress, total float64, message string)

// JobManager coordinates bounded async execution, cooperative cancellation,
// and progress notifications.
type JobManager struct {
	budget BudgetConfig
	sem    chan struct{}

	mu   sync.RWMutex
	jobs map[string]*JobRecord
	seq  atomic.Uint64
}

// NewJobManager constructs a JobManager enforcing budget.
func NewJobManager(budget BudgetConfig) *JobManager {
	if budget.MaxConcurrentJobs <= 0 {
		budget.MaxConcurrentJobs = 4
	}
	if budget.DefaultTimeout <= 0 {
		budget.DefaultTimeout = 30 * time.Second
	}
	if budget.MaxTimeout <= 0 {
		budget.MaxTimeout = 30 * time.Minute
	}
	return &JobManager{
		budget: budget,
		sem:    make(chan struct{}, budget.MaxConcurrentJobs),
		jobs:   make(map[string]*JobRecord),
	}
}

// Submit launches fn asynchronously under a cancellable, timeout-bounded context.
// Returns ErrBudgetExceeded if the concurrency semaphore is saturated.
func (jm *JobManager) Submit(
	parent context.Context,
	toolName string,
	timeout time.Duration,
	progressToken any,
	emit ProgressEmitter,
	fn func(ctx context.Context, report func(progress, total float64, msg string)) (*CallToolResult, error),
) (*JobRecord, error) {
	select {
	case jm.sem <- struct{}{}:
	default:
		return nil, &DomainError{
			Code:        ErrBudgetExceeded,
			Message:     fmt.Sprintf("max concurrent jobs (%d) reached", jm.budget.MaxConcurrentJobs),
			Remediation: "Wait for an active job via job_status or cancel one via job_cancel.",
		}
	}

	if parent == nil {
		parent = context.Background()
	}
	if timeout <= 0 {
		timeout = jm.budget.DefaultTimeout
	}
	if timeout > jm.budget.MaxTimeout {
		timeout = jm.budget.MaxTimeout
	}

	idNum := jm.seq.Add(1)
	jobID := fmt.Sprintf("job_%06d", idNum)
	runID := fmt.Sprintf("run_%06d", idNum)

	ctx, cancel := context.WithTimeout(parent, timeout)
	rec := &JobRecord{
		JobID:     jobID,
		RunID:     runID,
		ToolName:  toolName,
		Status:    JobRunning,
		StartedAt: time.Now().UTC(),
		cancel:    cancel,
	}
	snap := *rec
	snap.cancel = nil

	jm.mu.Lock()
	jm.jobs[jobID] = rec
	jm.mu.Unlock()

	go func() {
		defer func() {
			cancel()
			<-jm.sem
		}()

		report := func(prog, total float64, msg string) {
			jm.mu.Lock()
			if total > 0 {
				rec.Progress = prog / total
			}
			rec.Message = msg
			jm.mu.Unlock()
			if emit != nil && progressToken != nil {
				emit(progressToken, prog, total, msg)
			}
		}

		res, err := fn(ctx, report)

		jm.mu.Lock()
		rec.EndedAt = time.Now().UTC()
		switch {
		case ctx.Err() == context.Canceled:
			rec.Status = JobCancelled
			rec.ErrMsg = "cancelled"
		case ctx.Err() == context.DeadlineExceeded:
			rec.Status = JobFailed
			rec.ErrMsg = "timeout budget exceeded"
			rec.Result = ErrorResult(&DomainError{
				Code:    ErrBudgetExceeded,
				Message: "job exceeded wall-clock timeout",
			})
		case err != nil:
			rec.Status = JobFailed
			rec.ErrMsg = err.Error()
			rec.Result = ErrorResult(&DomainError{
				Code:    ErrSolverNonConv,
				Message: err.Error(),
			})
		default:
			rec.Status = JobCompleted
			rec.Progress = 1.0
			rec.Result = res
		}
		jm.mu.Unlock()
	}()

	return &snap, nil
}

// Get returns a snapshot copy of a JobRecord.
func (jm *JobManager) Get(jobID string) (JobRecord, bool) {
	jm.mu.RLock()
	defer jm.mu.RUnlock()
	rec, ok := jm.jobs[jobID]
	if !ok {
		return JobRecord{}, false
	}
	cp := *rec
	cp.cancel = nil
	return cp, true
}

// Cancel cooperatively cancels a running job.
func (jm *JobManager) Cancel(jobID string) bool {
	jm.mu.RLock()
	rec, ok := jm.jobs[jobID]
	jm.mu.RUnlock()
	if !ok || rec.cancel == nil {
		return false
	}
	rec.cancel()
	return true
}

// CancelAll cancels every active job (used during session shutdown).
func (jm *JobManager) CancelAll() {
	jm.mu.RLock()
	defer jm.mu.RUnlock()
	for _, rec := range jm.jobs {
		if rec.cancel != nil {
			rec.cancel()
		}
	}
}
