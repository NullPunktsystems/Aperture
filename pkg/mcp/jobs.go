package mcp

import (
	"context"
	"time"

	"github.com/NullPunktsystems/Gongjang-core/pkg/mcpcore"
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
	def := mcpcore.DefaultBudgetConfig()
	return BudgetConfig{
		MaxConcurrentJobs: def.MaxConcurrentJobs,
		DefaultTimeout:    def.DefaultTimeout,
		MaxTimeout:        def.MaxTimeout,
		MaxVLMPanels:      4000,
		Max3DPanels:       15000,
	}
}

// JobState and JobRecord alias Gongjang-core/pkg/mcpcore async job types.
type (
	JobState  = mcpcore.JobState
	JobRecord = mcpcore.JobRecord
)

const (
	JobQueued    JobState = "queued"
	JobRunning   JobState = mcpcore.JobRunning
	JobCompleted JobState = mcpcore.JobCompleted
	JobFailed    JobState = mcpcore.JobFailed
	JobCancelled JobState = mcpcore.JobCancelled
)

// ProgressEmitter delivers MCP notifications/progress messages to the client.
type ProgressEmitter func(token any, progress, total float64, message string)

// JobManager coordinates bounded async execution, cooperative cancellation,
// and progress notifications backed by Gongjang-core/pkg/mcpcore.JobManager.
type JobManager struct {
	budget BudgetConfig
	core   *mcpcore.JobManager
}

// NewJobManager constructs a JobManager enforcing budget.
func NewJobManager(budget BudgetConfig) *JobManager {
	coreJM := mcpcore.NewJobManager(mcpcore.BudgetConfig{
		MaxConcurrentJobs: budget.MaxConcurrentJobs,
		DefaultTimeout:    budget.DefaultTimeout,
		MaxTimeout:        budget.MaxTimeout,
	})
	eff := coreJM.Budget()
	budget.MaxConcurrentJobs = eff.MaxConcurrentJobs
	budget.DefaultTimeout = eff.DefaultTimeout
	budget.MaxTimeout = eff.MaxTimeout
	return &JobManager{
		budget: budget,
		core:   coreJM,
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
	if parent == nil {
		parent = context.Background()
	}
	if emit != nil && progressToken != nil {
		parent = mcpcore.WithProgress(parent, func(prog, total float64, msg string) {
			emit(progressToken, prog, total, msg)
		})
	}
	rec, err := jm.core.Submit(parent, toolName, timeout, func(ctx context.Context) (*CallToolResult, error) {
		return fn(ctx, func(prog, total float64, msg string) {
			mcpcore.ReportProgress(ctx, prog, total, msg)
		})
	})
	if err != nil {
		return nil, err
	}
	return &rec, nil
}

// Get returns a snapshot copy of a JobRecord.
func (jm *JobManager) Get(jobID string) (JobRecord, bool) {
	return jm.core.Get(jobID)
}

// Cancel cooperatively cancels a running job.
func (jm *JobManager) Cancel(jobID string) bool {
	return jm.core.Cancel(jobID)
}

// CancelAll cancels every active job (used during session shutdown).
func (jm *JobManager) CancelAll() {
	jm.core.CancelAll()
}
