package ipc

import (
	"encoding/json"
	"testing"

	"github.com/cinderflaer/aperture/internal/ui/app"
	"github.com/cinderflaer/aperture/pkg/render/swrast"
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
}
