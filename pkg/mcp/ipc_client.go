package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"sync/atomic"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/model"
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

// GetIDEModel fetches the active AircraftModel snapshot from the running IDE via ide.get_model.
func GetIDEModel(ctx context.Context, socketPath string) (*model.AircraftModel, model.RevisionID, error) {
	m, rev, _, err := GetIDEModelWithHardware(ctx, socketPath)
	return m, rev, err
}

// GetIDEModelWithHardware fetches the active AircraftModel snapshot and optional
// serialized HardwareLayout payload from the running IDE via ide.get_model.
func GetIDEModelWithHardware(ctx context.Context, socketPath string) (*model.AircraftModel, model.RevisionID, json.RawMessage, error) {
	_, res, err := CallIDEIPC(ctx, socketPath, "ide.get_model", nil)
	if err != nil {
		return nil, "", nil, err
	}
	rawModel, ok := res["model"]
	if !ok || rawModel == nil {
		return nil, "", nil, fmt.Errorf("mcp ipc: ide.get_model returned empty model")
	}
	b, err := json.Marshal(rawModel)
	if err != nil {
		return nil, "", nil, fmt.Errorf("mcp ipc: re-encode ide.get_model payload: %w", err)
	}
	var m model.AircraftModel
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, "", nil, fmt.Errorf("mcp ipc: decode ide.get_model payload: %w", err)
	}
	if err := m.Finalize(); err != nil {
		return nil, "", nil, fmt.Errorf("mcp ipc: finalize ide.get_model payload: %w", err)
	}
	rev := m.Revision
	if s, ok := res["revision_id"].(string); ok && s != "" {
		rev = model.RevisionID(s)
	}
	var rawHW json.RawMessage
	if hwObj, hasHW := res["hardware"]; hasHW && hwObj != nil {
		if hb, err := json.Marshal(hwObj); err == nil {
			rawHW = hb
		}
	}
	return &m, rev, rawHW, nil
}

// SyncIDEModel pushes an updated AircraftModel (and optional hardware layout payload)
// to the running IDE via ide.sync_model so the live viewport updates immediately.
func SyncIDEModel(ctx context.Context, socketPath string, m *model.AircraftModel, hardwarePayload any, rationale string) error {
	params := map[string]any{}
	if m != nil {
		params["model"] = m
	}
	if hardwarePayload != nil {
		params["hardware"] = hardwarePayload
	}
	if rationale != "" {
		params["rationale"] = rationale
	}
	_, _, err := CallIDEIPC(ctx, socketPath, "ide.sync_model", params)
	return err
}
