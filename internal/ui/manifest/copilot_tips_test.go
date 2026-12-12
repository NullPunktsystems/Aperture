package manifest

import "testing"

func TestCopilotTipsFormat(t *testing.T) {
	tips := CopilotTips()
	if len(tips) != 5 {
		t.Fatalf("tips = %d, want 5", len(tips))
	}
	args := map[string]any{"latency_us": 79.3, "design_risk_score": 12.4}
	got := FormatCopilotTip(tips[0], args)
	want := "12 Neural Models Ready  |  5-Model Airframe Copilot 79.3 us  |  Risk 12/100"
	if got != want {
		t.Fatalf("tip 0 = %q, want %q", got, want)
	}
	if tips[1].Label != "Stability & Trim" {
		t.Fatalf("label = %q", tips[1].Label)
	}
}
