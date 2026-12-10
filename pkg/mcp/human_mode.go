package mcp

import (
	"context"
	"errors"
	"fmt"
)

func (s *Server) handleHumanModeTool(ctx context.Context, ipcMethod string, args map[string]any) *CallToolResult {
	argHumanMode, _ := args["human_mode"].(bool)
	if !s.humanMode && !argHumanMode {
		return ErrorResult(&DomainError{
			Code:        ErrInvalidParameter,
			Message:     "human-interaction MCP mode is disabled; start aperture-mcp with --human-mode or pass human_mode: true",
			Remediation: "Launch aperture-mcp --human-mode (with aperture --allow-human-mcp on the live desktop IDE) or include \"human_mode\": true in tool arguments.",
		})
	}

	sockPath, _ := args["socket_path"].(string)
	if sockPath == "" {
		if attached, ok := s.backend.(*IDEAttachedBackend); ok {
			sockPath = attached.SocketPath()
		}
	}

	ipcParams := make(map[string]any, len(args))
	for k, v := range args {
		if k == "socket_path" || k == "human_mode" {
			continue
		}
		ipcParams[k] = v
	}

	resolvedSock, result, err := CallIDEIPC(ctx, sockPath, ipcMethod, ipcParams)
	if err != nil {
		var rpcErr *RPCError
		if errors.As(err, &rpcErr) {
			return ErrorResult(&DomainError{
				Code:        ErrInvalidParameter,
				Message:     rpcErr.Message,
				Remediation: "Ensure Aperture desktop IDE was launched with --allow-human-mcp and valid finite parameters.",
			})
		}
		var domErr *DomainError
		if errors.As(err, &domErr) {
			return ErrorResult(domErr)
		}
		return ErrorResult(&DomainError{
			Code:        ErrBackendUnavailable,
			Message:     fmt.Sprintf("live Aperture IDE IPC %s failed: %v", ipcMethod, err),
			Remediation: "Start Aperture desktop IDE with: aperture -ref=5thgen -allow-human-mcp",
		})
	}

	out := make(map[string]any, len(result)+4)
	for k, v := range result {
		out[k] = v
	}
	if ipcMethod == "ide.human_usability_audit" {
		mergeKernelAuditChecks(out, RunHumanAuditKernelChecks(ctx))
	}
	out["attached"] = true
	out["human_mode"] = true
	out["socket_path"] = resolvedSock
	res, err := TextResult(out)
	if err != nil {
		return ErrorResult(&DomainError{
			Code:    ErrBackendUnavailable,
			Message: fmt.Sprintf("encode %s response: %v", ipcMethod, err),
		})
	}
	return res
}
