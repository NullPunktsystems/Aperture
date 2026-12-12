// Package mcp implements Aperture's pure-Go Model Context Protocol (MCP 2025-03-26)
// JSON-RPC 2.0 server, stdio and Streamable HTTP/SSE transports, 52-tool aerospace
// schema registry, aperture:// resources, industrial engineering prompts, async job
// execution with progress & cancellation, deterministic run caching, and Live IDE
// Unix-socket IPC.
package mcp

import (
	"encoding/json"
	"fmt"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/model"
)

// Supported MCP protocol versions (newest first).
const (
	ProtocolVersionLatest = "2025-03-26"
	ProtocolVersionCompat = "2024-11-05"
)

// Standard JSON-RPC 2.0 error codes.
const (
	CodeParseError     = -32700
	CodeInvalidRequest = -32600
	CodeMethodNotFound = -32601
	CodeInvalidParams  = -32602
	CodeInternalError  = -32603
)

// Request represents a JSON-RPC 2.0 request or notification.
type Request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"` // nil/empty for notifications
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

// IsNotification returns true if the request has no ID field.
func (r *Request) IsNotification() bool {
	return len(r.ID) == 0 || string(r.ID) == "null"
}

// Response represents a JSON-RPC 2.0 response.
type Response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *RPCError       `json:"error,omitempty"`
}

// Notification represents a server-to-client JSON-RPC 2.0 notification.
type Notification struct {
	JSONRPC string `json:"jsonrpc"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

// RPCError is a JSON-RPC 2.0 protocol-level error object.
type RPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

func (e *RPCError) Error() string {
	return fmt.Sprintf("jsonrpc error %d: %s", e.Code, e.Message)
}

// DomainError is a structured tool-level engineering error returned inside a
// CallToolResult (with isError: true) so AI agents can inspect diagnostics and self-correct.
type DomainError struct {
	Code        string         `json:"code"`
	Message     string         `json:"message"`
	Details     map[string]any `json:"details,omitempty"`
	Remediation string         `json:"remediation,omitempty"`
}

func (e *DomainError) Error() string {
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

// Canonical domain error codes aligned with docs/plan/07-mcp-ai-automation-mdao.md.
const (
	ErrProjectNotOpen     = "PROJECT_NOT_OPEN"
	ErrRevisionNotFound   = "REVISION_NOT_FOUND"
	ErrRevisionConflict   = "REVISION_CONFLICT"
	ErrComponentNotFound  = "COMPONENT_NOT_FOUND"
	ErrInvalidParameter   = "INVALID_PARAMETER"
	ErrInvalidGeometry    = "INVALID_GEOMETRY"
	ErrSolverNonConv      = "SOLVER_NONCONVERGENCE"
	ErrSolverNonFinite    = "SOLVER_NONFINITE"
	ErrBudgetExceeded     = "BUDGET_EXCEEDED"
	ErrJobNotFound        = "JOB_NOT_FOUND"
	ErrJobCancelled       = "JOB_CANCELLED"
	ErrProposalRejected   = "PROPOSAL_REJECTED"
	ErrIDEReadOnly        = "IDE_READ_ONLY_MODE"
	ErrBackendUnavailable = "BACKEND_UNAVAILABLE"
)

// ContentBlock represents an MCP content item (text, image, or resource).
type ContentBlock struct {
	Type     string `json:"type"` // "text" | "image" | "resource"
	Text     string `json:"text,omitempty"`
	Data     string `json:"data,omitempty"`
	MimeType string `json:"mimeType,omitempty"`
}

// CallToolResult is the standard MCP tools/call result envelope.
type CallToolResult struct {
	Content []ContentBlock `json:"content"`
	IsError bool           `json:"isError,omitempty"`
}

// TextResult encodes payload using deterministic canonical JSON into a CallToolResult.
func TextResult(payload any) (*CallToolResult, error) {
	if err := checkFinite(payload); err != nil {
		return ErrorResult(&DomainError{
			Code:    ErrSolverNonFinite,
			Message: err.Error(),
		}), nil
	}
	raw, err := model.CanonicalJSON(payload)
	if err != nil {
		return nil, err
	}
	return &CallToolResult{
		Content: []ContentBlock{{Type: "text", Text: string(raw)}},
	}, nil
}

// ErrorResult wraps a DomainError into an MCP CallToolResult with IsError=true.
func ErrorResult(derr *DomainError) *CallToolResult {
	raw, _ := model.CanonicalJSON(map[string]any{"error": derr})
	return &CallToolResult{
		Content: []ContentBlock{{Type: "text", Text: string(raw)}},
		IsError: true,
	}
}

func checkFinite(v any) error {
	switch x := v.(type) {
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return fmt.Errorf("non-finite float64 value %v", x)
		}
	case float32:
		if math.IsNaN(float64(x)) || math.IsInf(float64(x), 0) {
			return fmt.Errorf("non-finite float32 value %v", x)
		}
	case []any:
		for _, item := range x {
			if err := checkFinite(item); err != nil {
				return err
			}
		}
	case map[string]any:
		for _, val := range x {
			if err := checkFinite(val); err != nil {
				return err
			}
		}
	}
	return nil
}
