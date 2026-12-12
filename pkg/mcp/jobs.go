package mcp

import (
	"context"
	"errors"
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

// JobState represents the lifecycle state of an async MCP compute job.
type JobState string

const (
	JobQueued    JobState = "queued"
	JobRunning   JobState = JobState(mcpcore.JobRunning)
	JobCompleted JobState = JobState(mcpcore.JobCompleted)
	JobFailed    JobState = JobState(mcpcore.JobFailed)
	JobCancelled JobState = JobState(mcpcore.JobCancelled)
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
}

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

	rec, err := jm.core.Submit(parent, toolName, timeout, func(ctx context.Context) (*mcpcore.CallToolResult, error) {
		res, err := fn(ctx, func(prog, total float64, msg string) {
			mcpcore.ReportProgress(ctx, prog, total, msg)
		})
		if err != nil {
			return nil, err
		}
		return toCoreCallToolResult(res), nil
	})
	if err != nil {
		var domErr *mcpcore.DomainError
		if errors.As(err, &domErr) {
			return nil, &DomainError{
				Code:        domErr.Code,
				Message:     domErr.Message,
				Details:     domErr.Details,
				Remediation: domErr.Remediation,
			}
		}
		return nil, err
	}
	out := fromCoreJobRecord(rec)
	return &out, nil
}

// Get returns a snapshot copy of a JobRecord.
func (jm *JobManager) Get(jobID string) (JobRecord, bool) {
	rec, ok := jm.core.Get(jobID)
	if !ok {
		return JobRecord{}, false
	}
	return fromCoreJobRecord(rec), true
}

// Cancel cooperatively cancels a running job.
func (jm *JobManager) Cancel(jobID string) bool {
	return jm.core.Cancel(jobID)
}

// CancelAll cancels every active job (used during session shutdown).
func (jm *JobManager) CancelAll() {
	jm.core.CancelAll()
}

func toCoreCallToolResult(res *CallToolResult) *mcpcore.CallToolResult {
	if res == nil {
		return nil
	}
	blocks := make([]mcpcore.ContentBlock, len(res.Content))
	for i, b := range res.Content {
		blocks[i] = mcpcore.ContentBlock{
			Type:     b.Type,
			Text:     b.Text,
			Data:     b.Data,
			MimeType: b.MimeType,
		}
	}
	return &mcpcore.CallToolResult{
		Content: blocks,
		IsError: res.IsError,
	}
}

func fromCoreCallToolResult(res *mcpcore.CallToolResult) *CallToolResult {
	if res == nil {
		return nil
	}
	blocks := make([]ContentBlock, len(res.Content))
	for i, b := range res.Content {
		blocks[i] = ContentBlock{
			Type:     b.Type,
			Text:     b.Text,
			Data:     b.Data,
			MimeType: b.MimeType,
		}
	}
	return &CallToolResult{
		Content: blocks,
		IsError: res.IsError,
	}
}

func fromCoreJobRecord(rec mcpcore.JobRecord) JobRecord {
	return JobRecord{
		JobID:     rec.JobID,
		RunID:     rec.RunID,
		ToolName:  rec.ToolName,
		Status:    JobState(rec.Status),
		Progress:  rec.Progress,
		Message:   rec.Message,
		StartedAt: rec.StartedAt,
		EndedAt:   rec.EndedAt,
		Result:    fromCoreCallToolResult(rec.Result),
		ErrMsg:    rec.ErrMsg,
	}
}
