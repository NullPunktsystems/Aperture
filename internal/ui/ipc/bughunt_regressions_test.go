package ipc

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
)

func TestBugHunt_B5_CloseDoesNotDeadlockWithIdleClient(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	sockPath := filepath.Join(t.TempDir(), "b5.sock")
	srv, err := Start(ctrl, sockPath)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}

	// Open two idle client connections and keep them open without writing or closing.
	c1, err := net.Dial("unix", sockPath)
	if err != nil {
		t.Fatalf("dial c1: %v", err)
	}
	defer c1.Close()
	c2, err := net.Dial("unix", sockPath)
	if err != nil {
		t.Fatalf("dial c2: %v", err)
	}
	defer c2.Close()

	// Brief pause so acceptLoop registers both connections.
	time.Sleep(30 * time.Millisecond)

	closed := make(chan error, 1)
	go func() {
		closed <- srv.Close()
	}()

	select {
	case err := <-closed:
		if err != nil {
			t.Fatalf("Close returned error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("Server.Close() deadlocked while idle clients held sockets open")
	}
}

func TestBugHunt_M10_ConcurrentHumanAndDebugRPCsNoRace(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	ctrl.SetAllowHumanMCP(true)
	sockPath := filepath.Join(t.TempDir(), "m10.sock")
	srv, err := Start(ctrl, sockPath)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	var wg sync.WaitGroup
	wg.Add(3)

	// Worker 1: human interact actions mutating shading, tabs, keys, and reference aircraft.
	go func() {
		defer wg.Done()
		actions := []map[string]any{
			{"action": "set_shading", "shading": "xray", "width": 160, "height": 120},
			{"action": "switch_tab", "tab": "aero", "width": 160, "height": 120},
			{"action": "key", "key": "f", "width": 160, "height": 120},
			{"action": "set_ref", "ref": "c172", "width": 160, "height": 120},
		}
		for i, a := range actions {
			if ctx.Err() != nil {
				return
			}
			raw, _ := json.Marshal(a)
			resp := srv.handle(RPCRequest{JSONRPC: "2.0", ID: i + 1, Method: "ide.human_interact", Params: raw})
			if resp.Error != nil {
				t.Errorf("ide.human_interact[%d] error: %+v", i, resp.Error)
			}
		}
	}()

	// Worker 2: concurrent ide.get_state & ide.get_model RPCs.
	go func() {
		defer wg.Done()
		for i := 0; i < 12; i++ {
			if ctx.Err() != nil {
				return
			}
			resp := srv.handle(RPCRequest{JSONRPC: "2.0", ID: 100 + i, Method: "ide.get_state"})
			if resp.Error != nil {
				t.Errorf("ide.get_state error: %+v", resp.Error)
			}
			resp2 := srv.handle(RPCRequest{JSONRPC: "2.0", ID: 200 + i, Method: "ide.get_model"})
			if resp2.Error != nil {
				t.Errorf("ide.get_model error: %+v", resp2.Error)
			}
		}
	}()

	// Worker 3: concurrent ide.debug_state RPCs.
	go func() {
		defer wg.Done()
		for i := 0; i < 8; i++ {
			if ctx.Err() != nil {
				return
			}
			resp := srv.handle(RPCRequest{JSONRPC: "2.0", ID: 300 + i, Method: "ide.debug_state"})
			if resp.Error != nil {
				t.Errorf("ide.debug_state error: %+v", resp.Error)
			}
		}
	}()

	wg.Wait()
}

func TestBugHunt_E2E004_TempContainedPathAllowsNixTMPDIRAndSlashTmp(t *testing.T) {
	nixTmp := t.TempDir()
	t.Setenv("TMPDIR", nixTmp)

	// 1. Path inside custom TMPDIR (nix develop) is allowed.
	inNixTmp := filepath.Join(nixTmp, "sub", "shot.png")
	got, err := verifyTempContainedPath(inNixTmp)
	if err != nil {
		t.Fatalf("expected path inside TMPDIR to be allowed: %v", err)
	}
	if got == "" {
		t.Fatalf("expected non-empty resolved path")
	}

	// 2. Path inside /tmp is ALSO allowed even when TMPDIR is a nested nix-shell dir.
	slashTmpDir, err := os.MkdirTemp("/tmp", "aperture-e2e004-*")
	if err != nil {
		t.Fatalf("MkdirTemp /tmp: %v", err)
	}
	defer os.RemoveAll(slashTmpDir)

	inSlashTmp := filepath.Join(slashTmpDir, "nested", "fighter.png")
	if _, err := verifyTempContainedPath(inSlashTmp); err != nil {
		t.Fatalf("expected /tmp path to be allowed under custom TMPDIR: %v", err)
	}

	// 3. Symlink inside /tmp escaping outside /tmp MUST still be rejected.
	escapeLink := filepath.Join(slashTmpDir, "escape")
	if err := os.Symlink("/etc", escapeLink); err != nil {
		t.Fatalf("Symlink: %v", err)
	}
	if _, err := verifyTempContainedPath(filepath.Join(escapeLink, "passwd")); err == nil {
		t.Fatalf("expected symlink escape under /tmp to be rejected")
	}

	// 4. Paths outside both TMPDIR and /tmp MUST be rejected.
	if _, err := verifyTempContainedPath("/etc/passwd"); err == nil {
		t.Fatalf("expected /etc/passwd to be rejected")
	}
}
