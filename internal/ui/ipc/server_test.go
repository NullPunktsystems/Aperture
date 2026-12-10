package ipc_test

import (
	"bufio"
	"encoding/json"
	"net"
	"path/filepath"
	"testing"

	"github.com/cinderflaer/aerosym/internal/ui/app"
	"github.com/cinderflaer/aerosym/internal/ui/ipc"
)

func TestUnixSocketNDJSONRoundtrip(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController failed: %v", err)
	}
	sock := filepath.Join(t.TempDir(), "ide-test.sock")
	srv, err := ipc.Start(ctrl, sock)
	if err != nil {
		t.Fatalf("ipc.Start failed: %v", err)
	}
	defer srv.Close()

	conn, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatalf("dial unix failed: %v", err)
	}
	defer conn.Close()

	enc := json.NewEncoder(conn)
	dec := bufio.NewScanner(conn)
	dec.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)

	call := func(id int, method string, params any) ipc.RPCResponse {
		rawP, _ := json.Marshal(params)
		if err := enc.Encode(ipc.RPCRequest{JSONRPC: "2.0", ID: id, Method: method, Params: rawP}); err != nil {
			t.Fatalf("encode %s: %v", method, err)
		}
		if !dec.Scan() {
			t.Fatalf("no response for %s: %v", method, dec.Err())
		}
		var resp ipc.RPCResponse
		if err := json.Unmarshal(dec.Bytes(), &resp); err != nil {
			t.Fatalf("decode %s: %v", method, err)
		}
		if resp.Error != nil {
			t.Fatalf("RPC %s error: %+v", method, resp.Error)
		}
		return resp
	}

	call(1, "ide.ping", nil)
	call(2, "ide.propose_diff", map[string]any{
		"proposal_id": "prop-42",
		"rationale":   "Reduce induced drag",
		"wing_span_m": 10.2,
	})
	if ctrl.Scene().Ghost == nil {
		t.Fatalf("expected 3D ghost overlay after ide.propose_diff")
	}
	r := call(3, "ide.render_viewport", map[string]any{"width": 160, "height": 90, "preset": "iso"})
	m, _ := r.Result.(map[string]any)
	if b64, _ := m["png_base64"].(string); len(b64) < 100 {
		t.Fatalf("expected non-empty PNG base64 from ide.render_viewport")
	}

	// Verify live App-Debugging IPC handlers
	st := call(4, "ide.debug_state", nil)
	stMap, _ := st.Result.(map[string]any)
	if stMap["mode"] != "cad" || stMap["num_goroutine"] == nil {
		t.Fatalf("unexpected ide.debug_state result: %+v", stMap)
	}
	ctrlResp := call(5, "ide.debug_control", map[string]any{
		"mode":    "evo",
		"shading": "rcs",
	})
	cm, _ := ctrlResp.Result.(map[string]any)
	if cm["mode"] != "evo" || ctrl.Mode != app.ModeEvolution {
		t.Fatalf("expected ide.debug_control to switch to mode=evo, got %+v", cm)
	}
	ss := call(6, "ide.debug_screenshot", map[string]any{"width": 160, "height": 90})
	ssm, _ := ss.Result.(map[string]any)
	if b64, _ := ssm["png_base64"].(string); len(b64) < 100 {
		t.Fatalf("expected non-empty PNG base64 from ide.debug_screenshot")
	}
}
