package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/mcpcore"
)

var ideIPCClient = &mcpcore.IPCClient{
	Discover: DiscoverIDESocket,
	MethodTimeouts: map[string]time.Duration{
		"ide.human_usability_audit": 30 * time.Second,
		"ide.human_interact":        30 * time.Second,
	},
	AppName: "Aperture IDE",
}

// CallIDEIPC sends a single NDJSON JSON-RPC 2.0 request to a running Aperture
// Gio IDE Unix domain socket and decodes its JSON object result.
// If socketPath is empty, DiscoverIDESocket() is used.
func CallIDEIPC(ctx context.Context, socketPath, method string, params map[string]any) (string, map[string]any, error) {
	if params == nil {
		params = map[string]any{}
	}
	sock, res, err := ideIPCClient.CallAt(ctx, socketPath, method, params)
	if err != nil {
		var rpcErr *mcpcore.RPCError
		if errors.As(err, &rpcErr) {
			return sock, nil, &RPCError{Code: rpcErr.Code, Message: rpcErr.Message, Data: rpcErr.Data}
		}
		var domErr *mcpcore.DomainError
		if errors.As(err, &domErr) {
			return sock, nil, &DomainError{
				Code:        domErr.Code,
				Message:     domErr.Message,
				Details:     domErr.Details,
				Remediation: domErr.Remediation,
			}
		}
		return sock, nil, err
	}
	return sock, res, nil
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
