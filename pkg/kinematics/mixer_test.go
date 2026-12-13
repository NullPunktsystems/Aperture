package kinematics

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/refdata"
)

func TestControlMixer_CustomSwitchSlew(t *testing.T) {
	mx := NewControlMixer()
	mx.Limits["speedbrake"] = SurfaceLimits{MinDeg: 0, MaxDeg: 60}
	sw := mx.AddCustomSwitch("Airbrake", "B")
	mx.Switches[0].RatePerSec = 2.0 // 0.5s full travel
	mx.AddLink("speedbrake", sw.ID, 1.0, false)

	if !mx.SetSwitch(sw.ID, true) {
		t.Fatalf("SetSwitch failed for %s", sw.ID)
	}

	// Step 0.25s -> CurrentVal should be 0.5 -> 30 deg.
	out := mx.Evaluate(nil, 0.25)
	if math.Abs(mx.Switches[0].CurrentVal-0.5) > 1e-6 {
		t.Fatalf("expected switch CurrentVal=0.5 after 0.25s, got %.4f", mx.Switches[0].CurrentVal)
	}
	if math.Abs(out["speedbrake"]-30.0) > 1e-6 {
		t.Fatalf("expected speedbrake=30 deg, got %.4f", out["speedbrake"])
	}

	// Step another 0.30s -> clamped at 1.0 -> 60 deg.
	out = mx.Evaluate(nil, 0.30)
	if math.Abs(mx.Switches[0].CurrentVal-1.0) > 1e-6 {
		t.Fatalf("expected switch CurrentVal=1.0, got %.4f", mx.Switches[0].CurrentVal)
	}
	if math.Abs(out["speedbrake"]-60.0) > 1e-6 {
		t.Fatalf("expected speedbrake=60 deg, got %.4f", out["speedbrake"])
	}
}

func TestControlMixer_SliderGainInvertAndFlaperonMixing(t *testing.T) {
	mx := NewControlMixer()
	mx.Limits["flaperon_l"] = SurfaceLimits{MinDeg: -25, MaxDeg: 25}
	sl := mx.AddCustomSlider("Camber Trim", 0, 1)
	mx.AddLink("flaperon_l", ChannelRoll, 1.0, false)
	mx.AddLink("flaperon_l", sl.ID, 0.5, false)

	mx.SetSlider(sl.ID, 0.8) // 0.8 * 0.5 * 25 = +10 deg
	out := mx.Evaluate(map[InputChannel]float64{ChannelRoll: 0.4}, 0.016)
	// 0.4 * 1.0 * 25 + 10 = 20 deg
	if math.Abs(out["flaperon_l"]-20.0) > 1e-6 {
		t.Fatalf("expected flaperon_l=20 deg, got %.4f", out["flaperon_l"])
	}

	// Test saturation clamping at +25 deg.
	out = mx.Evaluate(map[InputChannel]float64{ChannelRoll: 1.0}, 0.016)
	if math.Abs(out["flaperon_l"]-25.0) > 1e-6 {
		t.Fatalf("expected clamped flaperon_l=25 deg, got %.4f", out["flaperon_l"])
	}

	// Test invert link.
	mx.Links[0].Invert = true
	out = mx.Evaluate(map[InputChannel]float64{ChannelRoll: 0.4}, 0.016)
	// -10 + 10 = 0 deg
	if math.Abs(out["flaperon_l"]) > 1e-6 {
		t.Fatalf("expected inverted roll + trim = 0 deg, got %.4f", out["flaperon_l"])
	}
}

func TestControlMixer_AddRemoveLinksAndDefaultF16(t *testing.T) {
	f16, err := refdata.Ref2B747()
	if err != nil {
		t.Fatalf("Ref2B747: %v", err)
	}
	mx := DefaultMixerForModel(f16)
	if len(mx.Switches) < 4 {
		t.Fatalf("expected at least 4 starter switches, got %d", len(mx.Switches))
	}
	if len(mx.Sliders) < 3 {
		t.Fatalf("expected at least 3 starter sliders, got %d", len(mx.Sliders))
	}
	if len(mx.Links) == 0 {
		t.Fatalf("expected auto-created surface links for F-16")
	}

	nBefore := len(mx.Links)
	idx := mx.AddLink("custom_surface", ChannelPitch, 0.75, false)
	if idx != nBefore {
		t.Fatalf("expected new link index %d, got %d", nBefore, idx)
	}
	if !mx.RemoveLink(idx) {
		t.Fatalf("expected RemoveLink(%d) to succeed", idx)
	}
	if len(mx.Links) != nBefore {
		t.Fatalf("expected %d links after removal, got %d", nBefore, len(mx.Links))
	}

	// Verify ApplyToRig updates the rig angles cleanly.
	rig := DefaultRigForModel(f16)
	defl := mx.Evaluate(map[InputChannel]float64{ChannelPitch: 0.5, ChannelRoll: -0.5}, 0.0)
	mx.ApplyToRig(rig, defl)
	if len(rig.Values) == 0 {
		t.Fatalf("expected rig values to be populated")
	}
}
