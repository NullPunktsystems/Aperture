package render

import (
	"context"
	"testing"
)

func TestRenderViewportRejectsOversizedDimensions(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name string
		w, h int
	}{
		{"width_too_large", MaxRenderDim + 1, 100},
		{"height_too_large", 100, MaxRenderDim + 1},
		{"negative_width", -10, 100},
		{"negative_height", 100, -10},
		{"huge_both", 100000, 100000},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := RenderViewport(ctx, RenderRequest{Width: tc.w, Height: tc.h}); err == nil {
				t.Errorf("RenderViewport(%dx%d) succeeded, expected error", tc.w, tc.h)
			}
		})
	}
}
