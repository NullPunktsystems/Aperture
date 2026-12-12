package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
)

type captureArgsBackend struct {
	*HeadlessBackend
	lastName string
	lastArgs map[string]any
}

func (c *captureArgsBackend) ExecuteTool(ctx context.Context, name string, args map[string]any, m *model.AircraftModel) (any, error) {
	c.lastName = name
	c.lastArgs = args
	return map[string]any{"ok": true}, nil
}

func TestIDEAttachedBackendForwardsExplicitSocketToDebugTools(t *testing.T) {
	tmpDir, err := os.MkdirTemp("/tmp", "ap-mcp-*")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	defer os.RemoveAll(tmpDir)
	sockPath := filepath.Join(tmpDir, "ide.sock")
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		t.Fatalf("net.Listen: %v", err)
	}
	defer ln.Close()

	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				sc := bufio.NewScanner(c)
				if !sc.Scan() {
					return
				}
				var req struct {
					ID     any    `json:"id"`
					Method string `json:"method"`
				}
				_ = json.Unmarshal(sc.Bytes(), &req)
				resp := map[string]any{
					"jsonrpc": "2.0",
					"id":      req.ID,
					"result":  map[string]any{"ok": true},
				}
				b, _ := json.Marshal(resp)
				_, _ = c.Write(append(b, '\n'))
			}(conn)
		}
	}()

	capBase := &captureArgsBackend{HeadlessBackend: NewHeadlessBackend()}
	attached := NewIDEAttachedBackendWithBase(sockPath, capBase)

	for _, tool := range []string{"ide_debug_control", "ide_debug_screenshot", "ide_debug_state"} {
		_, err := attached.ExecuteTool(context.Background(), tool, map[string]any{"shading": "xray"}, nil)
		if err != nil {
			t.Fatalf("ExecuteTool(%s): %v", tool, err)
		}
		gotSock, _ := capBase.lastArgs["socket_path"].(string)
		if gotSock != sockPath {
			t.Fatalf("%s: expected forwarded socket_path=%q, got %q", tool, sockPath, gotSock)
		}
	}
}
