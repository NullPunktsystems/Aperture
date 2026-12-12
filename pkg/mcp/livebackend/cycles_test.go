package livebackend_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/mcp"
	"github.com/NullPunktsystems/Aperture/pkg/mcp/livebackend"
	"github.com/NullPunktsystems/Aperture/pkg/render/cycles"
)

func TestRenderCyclesStudioSchema(t *testing.T) {
	t.Parallel()

	var found *mcp.ToolDescriptor
	for _, td := range mcp.ToolSchemaRegistry() {
		if td.Name == "render_cycles_studio" {
			cp := td
			found = &cp
			break
		}
	}
	if found == nil {
		t.Fatal("render_cycles_studio not registered in ToolSchemaRegistry")
	}
	if found.Category != "render" {
		t.Errorf("Category = %q, want %q", found.Category, "render")
	}
	if found.Risk != mcp.RiskCompute {
		t.Errorf("Risk = %q, want %q", found.Risk, mcp.RiskCompute)
	}
	props, ok := found.InputSchema["properties"].(map[string]any)
	if !ok {
		t.Fatal("missing properties map in InputSchema")
	}
	for _, key := range []string{"preset", "width", "height", "samples", "output_path", "yaw_deg", "pitch_deg", "return_inline_base64"} {
		if _, exists := props[key]; !exists {
			t.Errorf("missing property %q in render_cycles_studio schema", key)
		}
	}
}

func TestRenderCyclesStudioInputBounds(t *testing.T) {
	t.Parallel()

	srv := mcp.NewServer(mcp.ServerConfig{Backend: livebackend.New()})

	tests := []struct {
		name string
		args map[string]any
	}{
		{
			name: "invalid preset",
			args: map[string]any{"preset": "cyber_neon"},
		},
		{
			name: "width too small",
			args: map[string]any{"width": 100},
		},
		{
			name: "width too large",
			args: map[string]any{"width": 5000},
		},
		{
			name: "height too small",
			args: map[string]any{"height": 64},
		},
		{
			name: "samples too low",
			args: map[string]any{"samples": 4},
		},
		{
			name: "samples too high",
			args: map[string]any{"samples": 2048},
		},
		{
			name: "output_path traversal",
			args: map[string]any{"output_path": "/tmp/../etc/evil.png"},
		},
		{
			name: "output_path outside temp dir",
			args: map[string]any{"output_path": "/etc/aperture_cycles.png"},
		},
		{
			name: "output_path non-png",
			args: map[string]any{"output_path": filepath.Join(os.TempDir(), "out.jpg")},
		},
		{
			name: "pitch_deg out of bounds",
			args: map[string]any{"pitch_deg": 95.0},
		},
		{
			name: "yaw_deg out of bounds",
			args: map[string]any{"yaw_deg": 999.0},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp := srv.HandleRequest(t.Context(), &mcp.Request{
				JSONRPC: "2.0",
				ID:      json.RawMessage(`1`),
				Method:  "tools/call",
				Params:  mustMarshalJSON(t, map[string]any{"name": "render_cycles_studio", "arguments": tt.args}),
			})
			if resp.Error != nil {
				return
			}
			raw, _ := json.Marshal(resp.Result)
			var ctr mcp.CallToolResult
			if err := json.Unmarshal(raw, &ctr); err == nil && ctr.IsError {
				return
			}
			t.Fatalf("expected validation error for args %+v, got success: %s", tt.args, string(raw))
		})
	}
}

func TestRenderCyclesStudioEndToEnd(t *testing.T) {
	srv := mcp.NewServer(mcp.ServerConfig{Backend: livebackend.New()})
	outPNG := filepath.Join(t.TempDir(), "cycles_mcp_test.png")

	args := map[string]any{
		"preset":               "studio_dark",
		"width":                320,
		"height":               320,
		"samples":              16,
		"output_path":          outPNG,
		"yaw_deg":              42.0,
		"pitch_deg":            18.0,
		"return_inline_base64": true,
	}

	resp := srv.HandleRequest(t.Context(), &mcp.Request{
		JSONRPC: "2.0",
		ID:      json.RawMessage(`2`),
		Method:  "tools/call",
		Params:  mustMarshalJSON(t, map[string]any{"name": "render_cycles_studio", "arguments": args}),
	})

	_, _, blenderOK := cycles.Available()
	if !blenderOK {
		if resp.Error == nil {
			raw, _ := json.Marshal(resp.Result)
			var ctr mcp.CallToolResult
			_ = json.Unmarshal(raw, &ctr)
			if !ctr.IsError {
				t.Fatalf("expected error when blender is absent, got %s", string(raw))
			}
		}
		t.Skip("blender not in PATH; verified graceful missing-binary error")
	}

	if resp.Error != nil {
		t.Fatalf("render_cycles_studio failed: %+v", resp.Error)
	}
	raw, _ := json.Marshal(resp.Result)
	var ctr mcp.CallToolResult
	if err := json.Unmarshal(raw, &ctr); err != nil {
		t.Fatalf("unmarshal CallToolResult: %v", err)
	}
	if ctr.IsError {
		t.Fatalf("render_cycles_studio returned tool error: %+v", ctr.Content)
	}
	if len(ctr.Content) < 2 {
		t.Fatalf("expected text + image blocks, got %d", len(ctr.Content))
	}

	var meta map[string]any
	if err := json.Unmarshal([]byte(ctr.Content[0].Text), &meta); err != nil {
		t.Fatalf("decode metadata JSON: %v", err)
	}
	if gotPath, _ := meta["png_path"].(string); gotPath == "" || !strings.HasSuffix(gotPath, ".png") {
		t.Errorf("png_path = %q, want valid .png path", gotPath)
	}
	if dev, _ := meta["device_used"].(string); dev == "" {
		t.Error("device_used is empty")
	}
	if ver, _ := meta["blender_version"].(string); ver == "" {
		t.Error("blender_version is empty")
	}
	if tris, _ := meta["triangle_count"].(float64); tris <= 0 {
		t.Errorf("triangle_count = %v, want > 0", tris)
	}
	if _, ok := meta["duration_ms"].(float64); !ok {
		t.Errorf("duration_ms missing from metadata: %+v", meta)
	}

	if ctr.Content[1].Type != "image" || ctr.Content[1].MimeType != "image/png" {
		t.Fatalf("unexpected image block: type=%q mime=%q", ctr.Content[1].Type, ctr.Content[1].MimeType)
	}
	imgBytes, err := base64.StdEncoding.DecodeString(ctr.Content[1].Data)
	if err != nil {
		t.Fatalf("decode base64 png: %v", err)
	}
	img, err := png.Decode(bytes.NewReader(imgBytes))
	if err != nil {
		t.Fatalf("decode png: %v", err)
	}
	if img.Bounds().Dx() != 320 || img.Bounds().Dy() != 320 {
		t.Errorf("decoded png bounds = %v, want 320x320", img.Bounds())
	}
}

func mustMarshalJSON(t *testing.T, v any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal json: %v", err)
	}
	return b
}
