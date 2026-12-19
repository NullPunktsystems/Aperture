package mcp

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/Gongjang-core/pkg/mcpcore/uiplay"
)

func TestServerRegisterUIPlayTools(t *testing.T) {
	baseSrv := NewServer(ServerConfig{Backend: NewHeadlessBackend()})
	defer baseSrv.Shutdown()
	baseCount := baseSrv.core.Registry().Len()

	drv := uiplay.NewHeadlessGioDriver(640, 480, func(gtx layout.Context) layout.Dimensions {
		return layout.Dimensions{Size: gtx.Constraints.Max}
	}, uiplay.WithWidgetsProvider(func() []uiplay.WidgetInfo {
		return []uiplay.WidgetInfo{
			{ID: "tab_3d", Label: "3D", Role: "tab", Rect: [4]int{12, 8, 60, 28}, Enabled: true, Visible: true, Active: true},
			{ID: "viewport_3d", Label: "3D Viewport", Role: "canvas", Rect: [4]int{12, 48, 616, 420}, Enabled: true, Visible: true},
		}
	}))

	if err := baseSrv.RegisterUIPlayTools(drv); err != nil {
		t.Fatalf("RegisterUIPlayTools: %v", err)
	}
	if got := baseSrv.core.Registry().Len(); got != baseCount+9 {
		t.Fatalf("tool count after RegisterUIPlayTools = %d, want %d", got, baseCount+9)
	}

	ctx := context.Background()
	rawReq := []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"ui_list_widgets","arguments":{}}}`)
	resp, err := baseSrv.HandleRaw(ctx, rawReq)
	if err != nil || resp.Error != nil {
		t.Fatalf("ui_list_widgets failed: err=%v rpcErr=%v", err, resp.Error)
	}
	res, ok := resp.Result.(*CallToolResult)
	if !ok || res.IsError || len(res.Content) == 0 {
		t.Fatalf("unexpected ui_list_widgets result: %+v", resp.Result)
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(res.Content[0].Text), &payload); err != nil {
		t.Fatalf("unmarshal ui_list_widgets payload: %v", err)
	}
	widgets, _ := payload["widgets"].([]any)
	if len(widgets) != 2 {
		t.Fatalf("expected 2 widgets from ui_list_widgets, got %d", len(widgets))
	}
}
