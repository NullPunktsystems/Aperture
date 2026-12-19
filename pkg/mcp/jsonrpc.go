// Package mcp implements Aperture's pure-Go Model Context Protocol (MCP 2025-03-26)
// server backed by Gongjang-core/pkg/mcpcore with aerospace tool schemas,
// aperture:// resources, industrial engineering prompts, deterministic run caching,
// and Live IDE Unix-socket IPC.
package mcp

import (
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/fastjson"
	"github.com/NullPunktsystems/Gongjang-core/pkg/mcpcore"
)

// Supported MCP protocol versions (newest first).
const (
	ProtocolVersionLatest = mcpcore.ProtocolVersionLatest
	ProtocolVersionCompat = mcpcore.ProtocolVersionCompat
)

// Standard JSON-RPC 2.0 error codes.
const (
	CodeParseError      = mcpcore.CodeParseError
	CodeInvalidRequest  = mcpcore.CodeInvalidRequest
	CodeMethodNotFound  = mcpcore.CodeMethodNotFound
	CodeInvalidParams   = mcpcore.CodeInvalidParams
	CodeInternalError   = mcpcore.CodeInternalError
	CodeLicenseRequired = mcpcore.CodeLicenseRequired
)

// Type aliases onto Gongjang-core/pkg/mcpcore JSON-RPC 2.0 & MCP types.
type (
	Request        = mcpcore.Request
	Response       = mcpcore.Response
	Notification   = mcpcore.Notification
	RPCError       = mcpcore.RPCError
	DomainError    = mcpcore.DomainError
	ContentBlock   = mcpcore.ContentBlock
	CallToolResult = mcpcore.CallToolResult
)

// Canonical domain error codes aligned with docs/plan/07-mcp-ai-automation-mdao.md.
const (
	ErrProjectNotOpen     = "PROJECT_NOT_OPEN"
	ErrRevisionNotFound   = "REVISION_NOT_FOUND"
	ErrRevisionConflict   = "REVISION_CONFLICT"
	ErrComponentNotFound  = "COMPONENT_NOT_FOUND"
	ErrInvalidParameter   = mcpcore.ErrInvalidParameter
	ErrInvalidGeometry    = "INVALID_GEOMETRY"
	ErrSolverNonConv      = "SOLVER_NONCONVERGENCE"
	ErrSolverNonFinite    = mcpcore.ErrSolverNonFinite
	ErrBudgetExceeded     = mcpcore.ErrBudgetExceeded
	ErrJobNotFound        = mcpcore.ErrJobNotFound
	ErrJobCancelled       = mcpcore.ErrJobCancelled
	ErrProposalRejected   = "PROPOSAL_REJECTED"
	ErrIDEReadOnly        = "IDE_READ_ONLY_MODE"
	ErrBackendUnavailable = mcpcore.ErrBackendUnavailable
)

// TextResult encodes payload using deterministic canonical JSON into a CallToolResult.
func TextResult(payload any) (*CallToolResult, error) {
	if err := mcpcore.CheckFinite(payload); err != nil {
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

type canonicalDomainError struct {
	Code        string `json:"code"`
	Message     string `json:"message"`
	Remediation string `json:"remediation,omitempty"`
}

type canonicalErrorEnvelope struct {
	Error canonicalDomainError `json:"error"`
}

// ErrorResult wraps a DomainError into an MCP CallToolResult with IsError=true.
func ErrorResult(derr *DomainError) *CallToolResult {
	var raw []byte
	if derr != nil && len(derr.Details) == 0 {
		raw, _ = fastjson.Marshal(canonicalErrorEnvelope{
			Error: canonicalDomainError{
				Code:        derr.Code,
				Message:     derr.Message,
				Remediation: derr.Remediation,
			},
		})
	} else {
		raw, _ = model.CanonicalJSON(map[string]any{"error": derr})
	}
	return &CallToolResult{
		Content: []ContentBlock{{Type: "text", Text: string(raw)}},
		IsError: true,
	}
}
