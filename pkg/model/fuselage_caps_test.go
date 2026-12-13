package model

import (
	"math"
	"testing"
)

func TestFuselageCapNormalizationAndEffectiveTypes(t *testing.T) {
	if got := NormalizeFuselageCapType("  RoUnD "); got != FuselageCapRound {
		t.Fatalf("NormalizeFuselageCapType = %q, want %q", got, FuselageCapRound)
	}
	if got := NormalizeFuselageCapType("invalid"); got != "" {
		t.Fatalf("NormalizeFuselageCapType(invalid) = %q, want empty", got)
	}

	fOpen := FuselageSpec{OpenNose: true, OpenAft: true}
	if fOpen.EffectiveFrontCapType() != FuselageCapOpen || fOpen.EffectiveRearCapType() != FuselageCapOpen {
		t.Fatalf("OpenNose/OpenAft should resolve to open, got front=%q rear=%q",
			fOpen.EffectiveFrontCapType(), fOpen.EffectiveRearCapType())
	}

	fOverride := FuselageSpec{
		OpenNose:     true,
		OpenAft:      true,
		FrontCapType: FuselageCapFlat,
		RearCapType:  FuselageCapPoint,
	}
	if fOverride.EffectiveFrontCapType() != FuselageCapFlat {
		t.Fatalf("FrontCapType should override OpenNose, got %q", fOverride.EffectiveFrontCapType())
	}
	if fOverride.EffectiveRearCapType() != FuselageCapPoint {
		t.Fatalf("RearCapType should override OpenAft, got %q", fOverride.EffectiveRearCapType())
	}

	fEmpty := FuselageSpec{}
	if fEmpty.EffectiveFrontCapType() != "" || fEmpty.EffectiveRearCapType() != "" {
		t.Fatalf("empty cap spec should resolve to empty, got front=%q rear=%q",
			fEmpty.EffectiveFrontCapType(), fEmpty.EffectiveRearCapType())
	}
}

func TestFuselageCapLengthsAndProfiles(t *testing.T) {
	f := FuselageSpec{
		FrontCapType: FuselageCapRound,
		RearCapType:  FuselageCapOgive,
		Sections: []FuselageSection{
			{StationX: 0, Width: 2.0, Height: 1.0, Shape: "ellipse"},
			{StationX: 5, Width: 1.0, Height: 1.6, Shape: "ellipse"},
		},
	}
	// Front max radius = 1.0 -> default len = 0.5
	if got := f.EffectiveFrontCapLenM(); math.Abs(got-0.5) > 1e-9 {
		t.Fatalf("EffectiveFrontCapLenM = %g, want 0.5", got)
	}
	// Rear max radius = 0.8 -> default len = 0.4
	if got := f.EffectiveRearCapLenM(); math.Abs(got-0.4) > 1e-9 {
		t.Fatalf("EffectiveRearCapLenM = %g, want 0.4", got)
	}
	f.FrontCapLenM = 1.25
	if got := f.EffectiveFrontCapLenM(); math.Abs(got-1.25) > 1e-9 {
		t.Fatalf("explicit EffectiveFrontCapLenM = %g, want 1.25", got)
	}

	for _, capType := range []string{FuselageCapRound, FuselageCapPoint, FuselageCapOgive} {
		if !FuselageCapHasLength(capType) {
			t.Fatalf("FuselageCapHasLength(%q) = false, want true", capType)
		}
		if s0 := FuselageCapProfileScale(capType, 0, 2.0); math.Abs(s0-1.0) > 1e-9 {
			t.Fatalf("%s scale(0) = %g, want 1", capType, s0)
		}
		if s1 := FuselageCapProfileScale(capType, 1, 2.0); math.Abs(s1) > 1e-9 {
			t.Fatalf("%s scale(1) = %g, want 0", capType, s1)
		}
		ts := FuselageCapSampleTs(capType)
		if len(ts) < 2 || math.Abs(ts[len(ts)-1]-1.0) > 1e-9 {
			t.Fatalf("%s sample ts invalid: %v", capType, ts)
		}
		prevT, prevS := 0.0, 1.0
		for _, tv := range ts {
			if tv <= prevT {
				t.Fatalf("%s sample ts not strictly increasing: %v", capType, ts)
			}
			sv := FuselageCapProfileScale(capType, tv, 2.0)
			if sv > prevS+1e-12 || sv < 0 {
				t.Fatalf("%s profile scale not monotonic decreasing at t=%g: %g > %g", capType, tv, sv, prevS)
			}
			prevT, prevS = tv, sv
		}
	}
	if FuselageCapHasLength(FuselageCapFlat) || FuselageCapHasLength(FuselageCapOpen) || FuselageCapHasLength("") {
		t.Fatalf("flat/open/empty caps must not report HasLength")
	}
}

func TestBuildFuselageCapSectionAndClone(t *testing.T) {
	sec := FuselageSection{
		StationX:      2.0,
		CenterZ:       0.3,
		OffsetY:       0.4,
		RotateDeg:     15.0,
		Width:         1.2,
		Height:        0.8,
		Shape:         "chine",
		ExpTop:        2.2,
		ExpBot:        1.8,
		PanelMaterial: "glass",
		ContourYZ: [][2]float64{
			{0.0, 0.5},
			{0.6, 0.0},
			{0.0, -0.3},
			{-0.6, 0.0},
		},
	}

	mid := BuildFuselageCapSection(sec, FuselageCapPoint, 1.0, false, 0.5)
	if math.Abs(mid.StationX-1.5) > 1e-9 {
		t.Fatalf("front cap StationX = %g, want 1.5", mid.StationX)
	}
	if mid.CenterZ != sec.CenterZ || mid.OffsetY != sec.OffsetY || mid.RotateDeg != sec.RotateDeg ||
		mid.Shape != sec.Shape || mid.ExpTop != sec.ExpTop || mid.ExpBot != sec.ExpBot ||
		mid.PanelMaterial != sec.PanelMaterial {
		t.Fatalf("BuildFuselageCapSection did not preserve section metadata: %+v", mid)
	}
	if math.Abs(mid.Width-0.6) > 1e-9 || math.Abs(mid.Height-0.4) > 1e-9 {
		t.Fatalf("scaled Width/Height = (%g, %g), want (0.6, 0.4)", mid.Width, mid.Height)
	}

	pole := BuildFuselageCapSection(sec, FuselageCapPoint, 1.0, true, 1.0)
	if math.Abs(pole.StationX-3.0) > 1e-9 {
		t.Fatalf("rear pole StationX = %g, want 3.0", pole.StationX)
	}
	for i, pt := range pole.ContourYZ {
		if math.Abs(pt[0]-0.0) > 1e-9 || math.Abs(pt[1]-0.05) > 1e-9 {
			t.Fatalf("pole ContourYZ[%d] = %v, want centroid (0, 0.05)", i, pt)
		}
	}

	orig := &AircraftModel{
		Geometry: GeometryTree{
			Fuselages: []FuselageSpec{{
				ID:           "f1",
				FrontCapType: FuselageCapRound,
				RearCapType:  FuselageCapPoint,
				FrontCapLenM: 0.7,
				RearCapLenM:  1.1,
				Sections:     []FuselageSection{sec},
			}},
		},
	}
	cloned, err := orig.Clone()
	if err != nil {
		t.Fatalf("Clone failed: %v", err)
	}
	cf := cloned.Geometry.Fuselages[0]
	if cf.FrontCapType != FuselageCapRound || cf.RearCapType != FuselageCapPoint ||
		cf.FrontCapLenM != 0.7 || cf.RearCapLenM != 1.1 {
		t.Fatalf("Clone dropped cap fields: %+v", cf)
	}
}
