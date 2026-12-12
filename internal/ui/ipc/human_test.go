package ipc_test

import (
	"bufio"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/ipc"
	"github.com/NullPunktsystems/Aperture/pkg/kinematics"
)

func sendIPC(t *testing.T, sock, method string, params any) ipc.RPCResponse {
	t.Helper()
	conn, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatalf("dial unix %s: %v", sock, err)
	}
	defer conn.Close()

	rawP, err := json.Marshal(params)
	if err != nil {
		t.Fatalf("marshal params for %s: %v", method, err)
	}
	if err := json.NewEncoder(conn).Encode(ipc.RPCRequest{
		JSONRPC: "2.0",
		ID:      1,
		Method:  method,
		Params:  rawP,
	}); err != nil {
		t.Fatalf("encode %s: %v", method, err)
	}
	sc := bufio.NewScanner(conn)
	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	if !sc.Scan() {
		t.Fatalf("no response for %s: %v", method, sc.Err())
	}
	var resp ipc.RPCResponse
	if err := json.Unmarshal(sc.Bytes(), &resp); err != nil {
		t.Fatalf("decode %s: %v", method, err)
	}
	return resp
}

func TestHumanInteractOptInGate(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	if ctrl.AllowHumanMCP() {
		t.Fatalf("expected AllowHumanMCP to default to false")
	}
	sock := filepath.Join(t.TempDir(), "ide-gate.sock")
	srv, err := ipc.Start(ctrl, sock)
	if err != nil {
		t.Fatalf("ipc.Start: %v", err)
	}
	defer srv.Close()

	for _, method := range []string{"ide.human_interact", "ide.human_usability_audit"} {
		t.Run(method+"_disabled", func(t *testing.T) {
			resp := sendIPC(t, sock, method, map[string]any{"action": "scroll_zoom", "scroll_y": -120})
			if resp.Error == nil {
				t.Fatalf("%s succeeded when AllowHumanMCP=false", method)
			}
			if !strings.Contains(resp.Error.Message, "--allow-human-mcp") {
				t.Fatalf("expected error to mention --allow-human-mcp, got %q", resp.Error.Message)
			}
		})
	}
}

func TestHumanInteractSecurityValidation(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	ctrl.SetAllowHumanMCP(true)

	sock := filepath.Join(t.TempDir(), "ide-sec.sock")
	srv, err := ipc.Start(ctrl, sock)
	if err != nil {
		t.Fatalf("ipc.Start: %v", err)
	}
	defer srv.Close()

	tooMany := make([]map[string]any, 65)
	for i := range tooMany {
		tooMany[i] = map[string]any{"action": "scroll_zoom", "scroll_y": -10}
	}

	// Set up a symlink parent inside temp pointing to another directory to verify
	// symlink-parent escape is rejected before os.MkdirAll can create subdirectories.
	tmp := t.TempDir()
	symlinkTarget := filepath.Join(tmp, "target")
	if err := os.Mkdir(symlinkTarget, 0o700); err != nil {
		t.Fatalf("mkdir target: %v", err)
	}
	symParent := filepath.Join(tmp, "sym_parent")
	if err := os.Symlink(symlinkTarget, symParent); err != nil {
		t.Fatalf("symlink: %v", err)
	}

	tests := []struct {
		name   string
		method string
		params map[string]any
	}{
		{
			name:   "empty_action",
			method: "ide.human_interact",
			params: map[string]any{},
		},
		{
			name:   "batch_exceeds_max",
			method: "ide.human_interact",
			params: map[string]any{"actions": tooMany},
		},
		{
			name:   "drag_steps_exceeds_max",
			method: "ide.human_interact",
			params: map[string]any{"action": "orbit_drag", "x0": 0.2, "y0": 0.2, "x1": 0.6, "y1": 0.6, "steps": 500},
		},
		{
			name:   "screenshot_oversized",
			method: "ide.human_interact",
			params: map[string]any{"action": "scroll_zoom", "scroll_y": -60, "width": 4096, "height": 4096},
		},
		{
			name:   "screenshot_path_traversal",
			method: "ide.human_interact",
			params: map[string]any{"action": "scroll_zoom", "scroll_y": -60, "capture_screenshot": true, "screenshot_path": "/tmp/../etc/evil.png"},
		},
		{
			name:   "screenshot_abs_outside_tmp",
			method: "ide.human_interact",
			params: map[string]any{"action": "scroll_zoom", "scroll_y": -60, "capture_screenshot": true, "screenshot_path": "/var/tmp/aperture-outside.png"},
		},
		{
			name:   "screenshot_parent_symlink_escape",
			method: "ide.human_interact",
			params: map[string]any{"action": "scroll_zoom", "scroll_y": -60, "capture_screenshot": true, "screenshot_path": filepath.Join(symParent, "sub", "shot.png")},
		},
		{
			name:   "audit_output_dir_traversal",
			method: "ide.human_usability_audit",
			params: map[string]any{"output_dir": "../../etc"},
		},
		{
			name:   "audit_output_dir_abs_outside_tmp",
			method: "ide.human_usability_audit",
			params: map[string]any{"output_dir": "/var/tmp/aperture-audit-outside"},
		},
		{
			name:   "audit_output_dir_parent_symlink_escape",
			method: "ide.human_usability_audit",
			params: map[string]any{"output_dir": filepath.Join(symParent, "nested_sub")},
		},
		{
			name:   "invalid_gizmo_axis",
			method: "ide.human_interact",
			params: map[string]any{"action": "gizmo_drag", "axis": "Q", "dx_px": 20},
		},
		{
			name:   "unsupported_key",
			method: "ide.human_interact",
			params: map[string]any{"action": "key", "key": "Alt+F4"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			resp := sendIPC(t, sock, tc.method, tc.params)
			if resp.Error == nil || resp.Error.Code != -32602 {
				t.Fatalf("%s: expected RPC -32602, got %+v", tc.name, resp)
			}
		})
	}

	// Confirm symlink-parent rejection happened BEFORE os.MkdirAll created any subdirectory.
	for _, unexpected := range []string{
		filepath.Join(symlinkTarget, "sub"),
		filepath.Join(symlinkTarget, "nested_sub"),
	} {
		if _, err := os.Lstat(unexpected); !os.IsNotExist(err) {
			t.Fatalf("expected symlink escape subdir %q not to exist, lstat err=%v", unexpected, err)
		}
	}
}

func TestHumanInteractAndUsabilityAuditFull(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	ctrl.SetAllowHumanMCP(true)

	tmp := t.TempDir()
	sock := filepath.Join(tmp, "ide-human.sock")
	srv, err := ipc.Start(ctrl, sock)
	if err != nil {
		t.Fatalf("ipc.Start: %v", err)
	}
	defer srv.Close()

	// 1. Batch ide.human_interact with screenshot capture
	shotPath := filepath.Join(tmp, "batch_shot.png")
	resp := sendIPC(t, sock, "ide.human_interact", map[string]any{
		"actions": []map[string]any{
			{"action": "scroll_zoom", "scroll_y": -120},
			{"action": "orbit_drag", "x0": 0.4, "y0": 0.5, "x1": 0.6, "y1": 0.55, "steps": 6},
			{"action": "pan_drag", "x0": 0.5, "y0": 0.5, "x1": 0.55, "y1": 0.52, "steps": 4},
			{"action": "key", "key": "X"},
			{"action": "key", "key": "F"},
		},
		"capture_screenshot": true,
		"screenshot_path":    shotPath,
		"width":              320,
		"height":             180,
	})
	if resp.Error != nil {
		t.Fatalf("ide.human_interact failed: %+v", resp.Error)
	}
	resMap, ok := resp.Result.(map[string]any)
	if !ok {
		t.Fatalf("unexpected ide.human_interact result type: %T", resp.Result)
	}
	if resMap["xray"] != true {
		t.Fatalf("expected xray=true after key X, got %+v", resMap["xray"])
	}
	shotMap, ok := resMap["screenshot"].(map[string]any)
	if !ok || shotMap["non_blank"] != true {
		t.Fatalf("expected non-blank screenshot metadata, got %+v", resMap["screenshot"])
	}
	if _, err := os.Stat(shotPath); err != nil {
		t.Fatalf("expected screenshot file at %s: %v", shotPath, err)
	}
	energies, ok := resMap["energies"].(map[string]any)
	if !ok || energies["total_mechanical_energy_mj"].(float64) <= 0 {
		t.Fatalf("expected positive total_mechanical_energy_mj, got %+v", resMap["energies"])
	}
	physics, ok := resMap["physics"].(map[string]any)
	if !ok || physics["mass_kg"].(float64) <= 0 {
		t.Fatalf("expected positive mass_kg, got %+v", resMap["physics"])
	}

	// 2. Full 7-check ide.human_usability_audit on 5thgen
	auditDir := filepath.Join(tmp, "audit-shots")
	auditResp := sendIPC(t, sock, "ide.human_usability_audit", map[string]any{
		"output_dir": auditDir,
		"ref":        "5thgen",
		"width":      480,
		"height":     270,
	})
	if auditResp.Error != nil {
		t.Fatalf("ide.human_usability_audit failed: %+v", auditResp.Error)
	}
	auditMap, ok := auditResp.Result.(map[string]any)
	if !ok {
		t.Fatalf("unexpected audit result type: %T", auditResp.Result)
	}
	if auditMap["overall_pass"] != true {
		b, _ := json.MarshalIndent(auditMap, "", "  ")
		t.Fatalf("expected overall_pass=true, got:\n%s", string(b))
	}
	if auditMap["passed_checks"].(float64) != 7 || auditMap["total_checks"].(float64) != 7 {
		t.Fatalf("expected 7/7 checks passed, got %v/%v", auditMap["passed_checks"], auditMap["total_checks"])
	}
	shots, ok := auditMap["screenshots"].([]any)
	if !ok || len(shots) < 4 {
		t.Fatalf("expected >=4 audit screenshots, got %+v", auditMap["screenshots"])
	}
	for _, raw := range shots {
		sm := raw.(map[string]any)
		p := sm["path"].(string)
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("missing audit screenshot %s: %v", p, err)
		}
		if sm["non_blank"] != true {
			t.Fatalf("audit screenshot %s was blank: %+v", p, sm)
		}
	}

	// 3. Race safety under concurrent human_interact + debug_state
	var wg sync.WaitGroup
	for i := range 6 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			if idx%2 == 0 {
				r := sendIPC(t, sock, "ide.human_interact", map[string]any{
					"action":   "scroll_zoom",
					"scroll_y": -30,
					"width":    240,
					"height":   135,
				})
				if r.Error != nil {
					t.Errorf("concurrent human_interact error: %+v", r.Error)
				}
			} else {
				r := sendIPC(t, sock, "ide.debug_state", nil)
				if r.Error != nil {
					t.Errorf("concurrent debug_state error: %+v", r.Error)
				}
			}
		}(i)
	}
	wg.Wait()
}

func TestBlankStarterPhysicsAndGeometrySanity(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	if err := ctrl.LoadReferenceAircraft("blank"); err != nil {
		t.Fatalf("LoadReferenceAircraft(blank): %v", err)
	}

	// No floating TVC nozzle paddles on blank starter airframe.
	if ctrl.LiveRig != nil {
		for _, p := range ctrl.LiveRig.Parts {
			if p.Kind == kinematics.KindTVCNozzle {
				t.Errorf("blank starter airframe should not have floating %s part %q", p.Kind, p.ID)
			}
		}
	}

	// Realistic starter trainer thrust/mass/T/W (not 99.88 kN / T/W = 5.52).
	massKg := ctrl.LiveHWMass.TotalMassKg
	if massKg <= 0 {
		massKg = ctrl.LiveMass.MassKg
	}
	if massKg < 500 || massKg > 4500 {
		t.Errorf("blank starter mass = %.1f kg, want realistic trainer range [500, 4500]", massKg)
	}
	thrustKN := ctrl.LiveProp.NetThrustKN
	if thrustKN <= 0 || thrustKN > 25.0 {
		t.Errorf("blank starter thrust = %.2f kN, want realistic starter range (0, 25]", thrustKN)
	}
	tw := (thrustKN * 1000.0) / (massKg * 9.80665)
	if tw <= 0.1 || tw > 1.2 {
		t.Errorf("blank starter T/W = %.2f (thrust=%.2f kN, mass=%.1f kg), want (0.1, 1.2]", tw, thrustKN, massKg)
	}
}

func TestHumanInteractBug8Fixes(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	ctrl.SetAllowHumanMCP(true)

	sock := filepath.Join(t.TempDir(), "ide-bug8.sock")
	srv, err := ipc.Start(ctrl, sock)
	if err != nil {
		t.Fatalf("ipc.Start: %v", err)
	}
	defer srv.Close()

	// 1. Set viewport size to 640x360 and verify screen_bboxes are returned.
	r1 := sendIPC(t, sock, "ide.human_interact", map[string]any{
		"action": "key",
		"key":    "F",
		"width":  640,
		"height": 360,
	})
	if r1.Error != nil {
		t.Fatalf("step 1 error: %+v", r1.Error)
	}
	m1 := r1.Result.(map[string]any)
	if m1["viewport_width"] != float64(640) || m1["viewport_height"] != float64(360) {
		t.Fatalf("expected viewport 640x360, got %vx%v", m1["viewport_width"], m1["viewport_height"])
	}
	bboxes, ok := m1["screen_bboxes"].([]any)
	if !ok || len(bboxes) < 2 {
		t.Fatalf("expected >=2 screen_bboxes, got %+v", m1["screen_bboxes"])
	}

	// 2. Subsequent call without width/height must persist 640x360 (no drift).
	r2 := sendIPC(t, sock, "ide.human_interact", map[string]any{
		"action": "key",
		"key":    "Esc",
	})
	if r2.Error != nil {
		t.Fatalf("step 2 error: %+v", r2.Error)
	}
	m2 := r2.Result.(map[string]any)
	if m2["viewport_width"] != float64(640) || m2["viewport_height"] != float64(360) {
		t.Fatalf("expected persisted viewport 640x360, got %vx%v", m2["viewport_width"], m2["viewport_height"])
	}

	// 3. Overriding width/height to 480x270 must emit a mismatch warning.
	r3 := sendIPC(t, sock, "ide.human_interact", map[string]any{
		"action": "key",
		"key":    "Esc",
		"width":  480,
		"height": 270,
	})
	if r3.Error != nil {
		t.Fatalf("step 3 error: %+v", r3.Error)
	}
	m3 := r3.Result.(map[string]any)
	warns3, _ := m3["warnings"].([]any)
	foundDimWarn := false
	for _, w := range warns3 {
		if strings.Contains(strings.ToLower(w.(string)), "viewport") {
			foundDimWarn = true
		}
	}
	if !foundDimWarn {
		t.Fatalf("expected viewport mismatch warning, got warnings=%+v", m3["warnings"])
	}

	// 4. gizmo_drag with empty selection must emit a clear warning.
	r4 := sendIPC(t, sock, "ide.human_interact", map[string]any{
		"action": "gizmo_drag",
		"axis":   "X",
		"dx_px":  30,
	})
	if r4.Error != nil {
		t.Fatalf("step 4 error: %+v", r4.Error)
	}
	m4 := r4.Result.(map[string]any)
	warns4, _ := m4["warnings"].([]any)
	foundGizmoWarn := false
	for _, w := range warns4 {
		if strings.Contains(strings.ToLower(w.(string)), "selection") {
			foundGizmoWarn = true
		}
	}
	if !foundGizmoWarn {
		t.Fatalf("expected empty-selection warning on gizmo_drag, got warnings=%+v", m4["warnings"])
	}

	// 5. Full-frame marquee_select must return multiple selected components.
	r5 := sendIPC(t, sock, "ide.human_interact", map[string]any{
		"action": "marquee_select",
		"x0":     0.05,
		"y0":     0.05,
		"x1":     0.95,
		"y1":     0.95,
	})
	if r5.Error != nil {
		t.Fatalf("step 5 error: %+v", r5.Error)
	}
	m5 := r5.Result.(map[string]any)
	selIDs, _ := m5["selected_ids"].([]any)
	if len(selIDs) < 2 {
		t.Fatalf("expected multi-select (>=2 selected_ids) from full-frame marquee, got %+v", m5["selected_ids"])
	}
}
