package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"sync/atomic"
	"time"
)

var ipcReqSeq atomic.Int64

// CallIDEIPC sends a single NDJSON JSON-RPC 2.0 request to a running Aperture
// Gio IDE Unix domain socket and decodes its JSON object result.
// If socketPath is empty, DiscoverIDESocket() is used.
func CallIDEIPC(ctx context.Context, socketPath, method string, params map[string]any) (string, map[string]any, error) {
	if socketPath == "" {
		var err error
		socketPath, err = DiscoverIDESocket()
		if err != nil {
			return "", nil, err
		}
	}

	dialer := net.Dialer{Timeout: 1500 * time.Millisecond}
	conn, err := dialer.DialContext(ctx, "unix", socketPath)
	if err != nil {
		return socketPath, nil, &DomainError{
			Code:    ErrBackendUnavailable,
			Message: fmt.Sprintf("failed to connect to Aperture IDE socket %s: %v", socketPath, err),
		}
	}
	defer conn.Close()

	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	} else {
		timeout := 5 * time.Second
		if method == "ide.human_usability_audit" || method == "ide.human_interact" {
			timeout = 30 * time.Second
		}
		_ = conn.SetDeadline(time.Now().Add(timeout))
	}

	if params == nil {
		params = map[string]any{}
	}
	id := ipcReqSeq.Add(1)
	req := map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"method":  method,
		"params":  params,
	}
	raw, err := json.Marshal(req)
	if err != nil {
		return socketPath, nil, err
	}
	raw = append(raw, '\n')
	if _, err := conn.Write(raw); err != nil {
		return socketPath, nil, err
	}

	// Allow large responses (e.g., base64 PNG screenshots).
	reader := bufio.NewReaderSize(conn, 64*1024)
	line, err := reader.ReadBytes('\n')
	if err != nil {
		return socketPath, nil, err
	}

	var resp struct {
		Result map[string]any `json:"result"`
		Error  *RPCError      `json:"error"`
	}
	if err := json.Unmarshal(line, &resp); err != nil {
		return socketPath, nil, fmt.Errorf("mcp ipc: decode response for %s: %w", method, err)
	}
	if resp.Error != nil {
		return socketPath, nil, resp.Error
	}
	return socketPath, resp.Result, nil
}

// QueryIDEDebugState calls ide.debug_state over the live IDE Unix socket.
func QueryIDEDebugState(ctx context.Context, socketPath string, params map[string]any) (string, map[string]any, error) {
	return CallIDEIPC(ctx, socketPath, "ide.debug_state", params)
}

// SendIDEDebugControl calls ide.debug_control over the live IDE Unix socket.
func SendIDEDebugControl(ctx context.Context, socketPath string, params map[string]any) (string, map[string]any, error) {
	return CallIDEIPC(ctx, socketPath, "ide.debug_control", params)
}

// CaptureIDEDebugScreenshot calls ide.debug_screenshot over the live IDE Unix socket.
func CaptureIDEDebugScreenshot(ctx context.Context, socketPath string, params map[string]any) (string, map[string]any, error) {
	return CallIDEIPC(ctx, socketPath, "ide.debug_screenshot", params)
}

// SendIDEHumanInteract calls ide.human_interact over the live IDE Unix socket.
func SendIDEHumanInteract(ctx context.Context, socketPath string, params map[string]any) (string, map[string]any, error) {
	return CallIDEIPC(ctx, socketPath, "ide.human_interact", params)
}

// RunIDEHumanUsabilityAudit calls ide.human_usability_audit over the live IDE Unix socket.
func RunIDEHumanUsabilityAudit(ctx context.Context, socketPath string, params map[string]any) (string, map[string]any, error) {
	return CallIDEIPC(ctx, socketPath, "ide.human_usability_audit", params)
}
