package ipc

import (
	"encoding/json"
	"testing"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
)

func TestDebugControlXRayAndInvalidate(t *testing.T) {
	invalidated := 0
	ctrl, err := app.NewController(func() { invalidated++ })
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	srv := &Server{ctrl: ctrl}
	invalidated = 0
	params, _ := json.Marshal(map[string]any{"shading": "xray"})
	resp := srv.handle(RPCRequest{
		JSONRPC: "2.0",
		ID:      1,
		Method:  "ide.debug_control",
		Params:  params,
	})
	if resp.Error != nil {
		t.Fatalf("ide.debug_control(xray) error: %+v", resp.Error)
	}
	if ctrl.Shading != swrast.ShadingXRay {
		t.Fatalf("expected ShadingXRay, got %v", ctrl.Shading)
	}
	if invalidated == 0 {
		t.Fatalf("expected window invalidation callback to fire on ide.debug_control(xray)")
	}

	for _, alias := range []string{"pathtrace", "raytrace", "rt"} {
		params, _ = json.Marshal(map[string]any{"shading": alias})
		resp = srv.handle(RPCRequest{
			JSONRPC: "2.0",
			ID:      2,
			Method:  "ide.debug_control",
			Params:  params,
		})
		if resp.Error != nil {
			t.Fatalf("ide.debug_control(%s) error: %+v", alias, resp.Error)
		}
		if ctrl.Shading != swrast.ShadingPathTrace {
			t.Fatalf("shading=%q: expected ShadingPathTrace, got %v", alias, ctrl.Shading)
		}
		if got := shadingName(ctrl.Shading, ctrl.ShowRCSOverlay); got != "pathtrace" {
			t.Fatalf("shadingName(ShadingPathTrace) = %q, want \"pathtrace\"", got)
		}
	}

	stResp := srv.handle(RPCRequest{JSONRPC: "2.0", ID: 3, Method: "ide.debug_state"})
	if stResp.Error != nil {
		t.Fatalf("ide.debug_state error: %+v", stResp.Error)
	}
	stMap, ok := stResp.Result.(map[string]any)
	if !ok {
		t.Fatalf("unexpected ide.debug_state result type %T", stResp.Result)
	}
	if stMap["shading_name"] != "pathtrace" {
		t.Fatalf("ide.debug_state shading_name = %v, want \"pathtrace\"", stMap["shading_name"])
	}
}
