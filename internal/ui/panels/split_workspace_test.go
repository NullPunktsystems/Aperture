package panels

import "testing"

func TestClampSplitWorkspaceWidths(t *testing.T) {
	cases := []struct {
		name    string
		bodyW   int
		splitW  int
		ratio   float64
		pxPerDp float32
	}{
		{"narrow_min_clamp", 1024, 6, 0.05, 1.0},
		{"narrow_max_clamp", 1024, 6, 0.95, 1.0},
		{"std_1280_default", 1280, 6, 0.0, 1.0},
		{"wide_1920_min_clamp", 1920, 6, 0.10, 1.0},
		{"wide_1920_max_clamp", 1920, 6, 0.90, 1.0},
		{"hidpi_1280", 2560, 12, 0.05, 2.0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			vpW, rightW, r := ClampSplitWorkspaceWidths(tc.bodyW, tc.splitW, tc.ratio, tc.pxPerDp)
			avail := tc.bodyW - tc.splitW
			if vpW+rightW != avail {
				t.Fatalf("vpW(%d) + rightW(%d) != avail(%d)", vpW, rightW, avail)
			}
			if r < 0.25-1e-6 || r > 0.75+1e-6 {
				t.Fatalf("clamped ratio %.4f out of [0.25, 0.75]", r)
			}
			minPx := int(220 * tc.pxPerDp)
			if avail > 2*minPx && (vpW < minPx-1 || rightW < minPx-1) {
				t.Fatalf("pane collapsed below min %dpx: vpW=%d rightW=%d", minPx, vpW, rightW)
			}
		})
	}
}
