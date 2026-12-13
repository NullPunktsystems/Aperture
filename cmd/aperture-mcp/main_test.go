package main

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/ipc"
	"github.com/NullPunktsystems/Aperture/pkg/mcp"
	"github.com/NullPunktsystems/Aperture/pkg/mcp/livebackend"
)

func TestAttachIDELiveSyncE2E(t *testing.T) {
	ctx := context.Background()

	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	if err := ctrl.LoadReferenceAircraft("blank"); err != nil {
		t.Fatalf("LoadReferenceAircraft(blank): %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	sock := filepath.Join(t.TempDir(), "ide.sock")
	ipcSrv, err := ipc.Start(ctrl, sock)
	if err != nil {
		t.Fatalf("ipc.Start: %v", err)
	}
	defer ipcSrv.Close()

	backend := mcp.NewIDEAttachedBackendWithBase(sock, livebackend.New())
	srv := mcp.NewServer(mcp.ServerConfig{Backend: backend})
	defer srv.Shutdown()

	callTool := func(id int, name string, args map[string]any) map[string]any {
		t.Helper()
		params, err := json.Marshal(map[string]any{"name": name, "arguments": args})
		if err != nil {
			t.Fatalf("marshal %s: %v", name, err)
		}
		resp := srv.HandleRequest(ctx, &mcp.Request{
			JSONRPC: "2.0",
			ID:      json.RawMessage(`1`),
			Method:  "tools/call",
			Params:  params,
		})
		if resp.Error != nil {
			t.Fatalf("tool %s RPC error: %+v", name, resp.Error)
		}
		ctr, ok := resp.Result.(*mcp.CallToolResult)
		if !ok || ctr.IsError {
			t.Fatalf("tool %s failed: %+v", name, resp.Result)
		}
		var out map[string]any
		if err := json.Unmarshal([]byte(ctr.Content[0].Text), &out); err != nil {
			t.Fatalf("unmarshal %s result: %v", name, err)
		}
		if out["status"] == "backend_wire_pending" {
			t.Fatalf("tool %s returned stub backend_wire_pending", name)
		}
		return out
	}

	// 1. Pull live IDE blank aircraft via aircraft_inspect.
	insp := callTool(1, "aircraft_inspect", map[string]any{})
	if insp["name"] != "New Custom Aircraft" {
		t.Fatalf("expected live IDE blank aircraft name, got %v", insp["name"])
	}

	// 2. wing_upsert (CommitCommand path) must sync to live IDE Controller.
	callTool(2, "wing_upsert", map[string]any{
		"id":           "sync_canard",
		"role":         "canard",
		"origin_cad_m": []float64{1.6, 0.0, 0.1},
		"sections": []map[string]any{
			{"span_m": 0.0, "chord_m": 0.9, "airfoil_id": "0008"},
			{"span_m": 1.4, "chord_m": 0.45, "airfoil_id": "0008"},
		},
	})
	liveSnap := ctrl.Store.Snapshot()
	foundCanard := false
	for _, w := range liveSnap.Geometry.Wings {
		if w.ID == "sync_canard" {
			foundCanard = true
			break
		}
	}
	if !foundCanard {
		t.Fatalf("expected wing_upsert 'sync_canard' to sync into live IDE controller")
	}

	// 3. fuselage_upsert(role="canopy") (ExecuteTool path) must sync to live IDE Controller.
	callTool(3, "fuselage_upsert", map[string]any{
		"id":           "sync_canopy",
		"role":         "canopy",
		"origin_cad_m": []float64{2.4, 0.0, 0.65},
		"stations": []map[string]any{
			{"x_m": 0.0, "width_m": 0.1, "height_m": 0.1, "z_offset_m": 0.0},
			{"x_m": 1.2, "width_m": 0.75, "height_m": 0.55, "z_offset_m": 0.15},
			{"x_m": 2.4, "width_m": 0.15, "height_m": 0.15, "z_offset_m": 0.0},
		},
	})
	liveSnap = ctrl.Store.Snapshot()
	foundCanopy := false
	for _, f := range liveSnap.Geometry.Fuselages {
		if f.ID == "sync_canopy" {
			foundCanopy = true
			break
		}
	}
	if !foundCanopy {
		t.Fatalf("expected fuselage_upsert 'sync_canopy' to sync into live IDE controller")
	}

	// 4. hardware_place_or_move must sync hardware layout to live IDE Controller.
	callTool(4, "hardware_place_or_move", map[string]any{
		"action":       "add",
		"catalog_id":   "payload_pod_standard",
		"id":           "sync_payload_1",
		"position_cad": []float64{1.2, 0.0, 0.05},
	})
	if ctrl.LiveHardware == nil || ctrl.LiveHardware.Find("sync_payload_1") == nil {
		t.Fatalf("expected hardware_place_or_move 'sync_payload_1' to sync into live IDE controller")
	}

	// 5. Real physics tool (aero_drag_buildup) executes without backend_wire_pending.
	drag := callTool(5, "aero_drag_buildup", map[string]any{"mach": 0.65, "altitude_m": 3000.0})
	if drag["cd0_total"] == nil {
		t.Fatalf("expected real aero_drag_buildup cd0_total, got %+v", drag)
	}
}
