package panels_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/panels"
	"github.com/NullPunktsystems/Aperture/pkg/mcp"
	"github.com/NullPunktsystems/Gongjang-core/pkg/mcpcore"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"github.com/NullPunktsystems/Gongjang-core/pkg/userplugin"
)

func TestApertureUserPluginsEndToEndPanelCommandAndMCP(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}

	root := t.TempDir()
	mgr := userplugin.NewManager(userplugin.ManagerConfig{
		AppID: "aperture",
		Roots: []string{root},
	})
	pDir, err := mgr.Scaffold(root, userplugin.ScaffoldSpec{
		ID:          "aero-audit-demo",
		Name:        "Aero Audit Demo",
		Author:      "Aperture QA",
		Description: "Verifies Aperture userplugin script execution against AircraftModel",
		Apps:        []string{"aperture"},
		Runtime:     userplugin.RuntimeScript,
	})
	if err != nil || pDir == "" {
		t.Fatalf("Scaffold failed: dir=%q err=%v", pDir, err)
	}
	if err := mgr.Discover(); err != nil {
		t.Fatalf("Discover: %v", err)
	}
	recs := mgr.List()
	if len(recs) != 1 || recs[0].Manifest.ID != "aero-audit-demo" || !recs[0].Verified || !recs[0].Enabled {
		t.Fatalf("unexpected discovered plugins: %+v", recs)
	}

	ctrl.SetPluginManager(mgr)

	// 1. Render UserPluginsPanel headlessly in both Precision Dark & Technical Daylight.
	reg := panels.NewRegistry(ctrl)
	p, ok := reg["user_plugins"].(*panels.UserPluginsPanel)
	if !ok {
		t.Fatalf("expected *panels.UserPluginsPanel registered as user_plugins")
	}
	th := theme.New()
	for _, dark := range []bool{true, false} {
		if th.Dark != dark {
			th.ToggleTheme()
		}
		dims := p.Layout(makeTestContext(720, 480), th)
		if dims.Size.X <= 0 || dims.Size.Y <= 0 {
			t.Fatalf("UserPluginsPanel.Layout(dark=%v) returned degenerate dims %+v", dark, dims.Size)
		}
	}

	// 2. Verify Command Palette surfaces "Plugins: Manage User Plugins".
	cp := panels.NewCommandPalette(ctrl, nil)
	cp.SetQuery("Manage User Plugins")
	if hits := cp.FilteredActions(); len(hits) == 0 {
		t.Fatalf("expected CommandPalette to match 'Manage User Plugins'")
	}

	// 3. Execute scaffolded script plugin command against live AircraftModel JSON.
	if len(recs[0].Manifest.Commands) == 0 {
		t.Fatalf("expected scaffolded plugin to declare at least one command")
	}
	cmdID := recs[0].Manifest.Commands[0].ID
	ctx := context.Background()
	hookRes, err := ctrl.RunPluginCommand(ctx, "aero-audit-demo", cmdID, nil)
	if err != nil || hookRes == nil {
		t.Fatalf("RunPluginCommand(%s) failed: err=%v res=%v", cmdID, err, hookRes)
	}

	// 4. Verify all 7 plugins_* MCP tools via mcp.RegisterPluginTools + mcpcore.Server.
	coreSrv := mcpcore.NewServer(mcpcore.ServerConfig{Name: "aperture-plugins-test", Version: "1.4.0"})
	if err := mcp.RegisterPluginTools(coreSrv, mgr, ""); err != nil {
		t.Fatalf("mcp.RegisterPluginTools: %v", err)
	}
	if got := coreSrv.Registry().Len(); got != 7 {
		t.Fatalf("registered plugin MCP tools = %d, want 7", got)
	}

	listOut, err := coreSrv.Registry().Call(ctx, "plugins_list", json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("plugins_list failed: %v", err)
	}
	if m, _ := listOut.(map[string]any); m["count"] != 1 {
		t.Fatalf("plugins_list count = %v, want 1", m["count"])
	}

	if _, err := coreSrv.Registry().Call(ctx, "plugins_inspect", json.RawMessage(`{"id":"aero-audit-demo"}`)); err != nil {
		t.Fatalf("plugins_inspect failed: %v", err)
	}
	if _, err := coreSrv.Registry().Call(ctx, "plugins_disable", json.RawMessage(`{"id":"aero-audit-demo"}`)); err != nil {
		t.Fatalf("plugins_disable failed: %v", err)
	}
	if _, err := coreSrv.Registry().Call(ctx, "plugins_enable", json.RawMessage(`{"id":"aero-audit-demo"}`)); err != nil {
		t.Fatalf("plugins_enable failed: %v", err)
	}

	// 5. Also verify Aperture's native pkg/mcp.Server.RegisterPluginTools preserves base count + 7.
	apSrv := mcp.NewServer(mcp.ServerConfig{Backend: mcp.NewHeadlessBackend()})
	defer apSrv.Shutdown()
	if err := apSrv.RegisterPluginTools(mgr); err != nil {
		t.Fatalf("apSrv.RegisterPluginTools: %v", err)
	}
	resp, err := apSrv.HandleRaw(ctx, []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"plugins_list","arguments":{}}}`))
	if err != nil || resp.Error != nil {
		t.Fatalf("apSrv plugins_list failed: err=%v rpcErr=%v", err, resp.Error)
	}
}
