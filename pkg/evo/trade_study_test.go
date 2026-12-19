package evo

import (
	"context"
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/refdata"
)

func TestRunTradeStudy1DAnd2DMatrix(t *testing.T) {
	ac, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}

	// 1D Sweep: Half-Span
	res1D, err := RunTradeStudy(context.Background(), ac, TradeStudyConfig{
		AxisX: TradeAxisSpec{
			Param: TradeParamSpan,
			Min:   4.5,
			Max:   6.5,
			Steps: 3,
		},
		FlightMach:         0.18,
		AltitudeM:          1500,
		AlphaDeg:           4.0,
		MaxStallSpeedMS:    35.0,
		MinStaticMarginPct: -20.0,
	})
	if err != nil {
		t.Fatalf("RunTradeStudy 1D: %v", err)
	}
	if res1D.Is2D || res1D.Rows != 1 || res1D.Cols != 3 || len(res1D.Points) != 3 {
		t.Fatalf("unexpected 1D grid shape: is2D=%v rows=%d cols=%d pts=%d", res1D.Is2D, res1D.Rows, res1D.Cols, len(res1D.Points))
	}
	for i, pt := range res1D.Points {
		if !pt.Valid {
			t.Fatalf("1D point[%d] invalid", i)
		}
		if math.IsNaN(pt.LD) || math.IsInf(pt.LD, 0) || pt.LD <= 0 {
			t.Fatalf("1D point[%d] unphysical L/D=%.4f", i, pt.LD)
		}
		if pt.StallSpeedMS <= 0 || math.IsNaN(pt.StallSpeedMS) {
			t.Fatalf("1D point[%d] unphysical StallSpeedMS=%.4f", i, pt.StallSpeedMS)
		}
		if math.IsNaN(pt.StaticMarginPct) || math.IsInf(pt.StaticMarginPct, 0) {
			t.Fatalf("1D point[%d] non-finite StaticMarginPct", i)
		}
	}
	// Larger span should lower stall speed (larger wing area)
	if res1D.Points[2].StallSpeedMS >= res1D.Points[0].StallSpeedMS {
		t.Fatalf("expected larger span to reduce stall speed: %.2f vs %.2f",
			res1D.Points[2].StallSpeedMS, res1D.Points[0].StallSpeedMS)
	}

	// 2D Carpet Plot Matrix: Half-Span x Sweep
	res2D, err := RunTradeStudy(context.Background(), ac, TradeStudyConfig{
		AxisX: TradeAxisSpec{
			Param: TradeParamSpan,
			Min:   5.0,
			Max:   6.0,
			Steps: 2,
		},
		AxisY: &TradeAxisSpec{
			Param: TradeParamSweepDeg,
			Min:   0.0,
			Max:   15.0,
			Steps: 2,
		},
		FlightMach: 0.18,
		AltitudeM:  1500,
		AlphaDeg:   4.0,
	})
	if err != nil {
		t.Fatalf("RunTradeStudy 2D: %v", err)
	}
	if !res2D.Is2D || res2D.Rows != 2 || res2D.Cols != 2 || len(res2D.Points) != 4 {
		t.Fatalf("unexpected 2D grid shape: is2D=%v rows=%d cols=%d pts=%d", res2D.Is2D, res2D.Rows, res2D.Cols, len(res2D.Points))
	}
	if res2D.BestLDIdx < 0 || res2D.MinStallIdx < 0 {
		t.Fatalf("expected valid best/min indices, got bestLD=%d minStall=%d", res2D.BestLDIdx, res2D.MinStallIdx)
	}
}

func TestRunTradeStudyValidation(t *testing.T) {
	ac, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}
	if _, err := RunTradeStudy(context.Background(), nil, TradeStudyConfig{}); err == nil {
		t.Fatalf("expected error for nil model")
	}
	if _, err := RunTradeStudy(context.Background(), ac, TradeStudyConfig{
		AxisX: TradeAxisSpec{Param: TradeParamSpan, Min: 5, Max: 6, Steps: 2},
		AxisY: &TradeAxisSpec{Param: TradeParamSpan, Min: 5, Max: 6, Steps: 2},
	}); err == nil {
		t.Fatalf("expected error when AxisX and AxisY use identical param")
	}
	if _, err := RunTradeStudy(context.Background(), ac, TradeStudyConfig{
		AxisX: TradeAxisSpec{Param: TradeParamSpan, Min: math.NaN(), Max: 6, Steps: 2},
	}); err == nil {
		t.Fatalf("expected error for NaN axis bound")
	}
}

func TestTradeStudyPreservesRealCGAndUAVScale(t *testing.T) {
	ac, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}
	acAft, err := ac.Clone()
	if err != nil {
		t.Fatalf("Clone: %v", err)
	}
	// Shift CG aft by 0.20 m; trade study must preserve real CG rather than overwriting to 0.25*MAC.
	acAft.Ref.MRCCAD.X += 0.20

	cfg := TradeStudyConfig{
		AxisX:      TradeAxisSpec{Param: TradeParamSpan, Min: 5.0, Max: 6.0, Steps: 2},
		FlightMach: 0.16,
		AltitudeM:  1000,
		AlphaDeg:   4.0,
	}
	r1, err := RunTradeStudy(context.Background(), ac, cfg)
	if err != nil {
		t.Fatalf("RunTradeStudy base: %v", err)
	}
	r2, err := RunTradeStudy(context.Background(), acAft, cfg)
	if err != nil {
		t.Fatalf("RunTradeStudy aft: %v", err)
	}
	if math.Abs(r1.Points[0].StaticMarginPct-r2.Points[0].StaticMarginPct) < 1.0 {
		t.Fatalf("expected real CG shift to change StaticMarginPct, got base=%.2f aft=%.2f",
			r1.Points[0].StaticMarginPct, r2.Points[0].StaticMarginPct)
	}

	// Verify CSV & JSON export and ApplyTradePointToModel.
	csvBytes, err := FormatTradeStudyCSV(r1)
	if err != nil || len(csvBytes) == 0 {
		t.Fatalf("FormatTradeStudyCSV failed: %v", err)
	}
	jsonBytes, err := FormatTradeStudyJSON(r1)
	if err != nil || len(jsonBytes) == 0 {
		t.Fatalf("FormatTradeStudyJSON failed: %v", err)
	}
	applied, err := ApplyTradePointToModel(acAft, cfg, r2.Points[1])
	if err != nil {
		t.Fatalf("ApplyTradePointToModel: %v", err)
	}
	if math.Abs(applied.Ref.MRCCAD.X-acAft.Ref.MRCCAD.X) > 1e-6 {
		t.Fatalf("ApplyTradePointToModel overwrote CG: got %.4f want %.4f", applied.Ref.MRCCAD.X, acAft.Ref.MRCCAD.X)
	}

	// Small UAV span bounds must scale dynamically (0.5x..2.0x active half-span).
	uav, _ := ac.Clone()
	uav.Geometry.Wings[0].Sections[0].SpanY = 0
	uav.Geometry.Wings[0].Sections[len(uav.Geometry.Wings[0].Sections)-1].SpanY = 0.60
	lo, hi := DefaultTradeAxisBounds(uav, "", TradeParamSpan)
	if math.Abs(lo-0.30) > 1e-6 || math.Abs(hi-1.20) > 1e-6 {
		t.Fatalf("UAV DefaultTradeAxisBounds = [%.3f, %.3f], want [0.300, 1.200]", lo, hi)
	}
}

func TestUAVStraightWingNoWaveDragAndCommercialArchetypes(t *testing.T) {
	ac, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}
	uav, _ := ac.Clone()
	for i := range uav.Geometry.Wings[0].Sections {
		uav.Geometry.Wings[0].Sections[i].SweepRad = 0.0
	}
	uav.Geometry.Wings[0].Sections[len(uav.Geometry.Wings[0].Sections)-1].SpanY = 0.80

	cfg := EvolutionConfig{
		Part:        PartWingPlanform,
		PopSize:     6,
		Generations: 2,
		FlightMach:  0.08,
		AltitudeM:   300,
		AlphaDeg:    4.0,
		Seed:        7,
	}.Normalized()
	prob := buildWingPlanformProblem(uav, cfg)
	if prob.lo[1] > 0 {
		t.Fatalf("expected straight-wing sweep lower bound <= 0 rad, got %.4f", prob.lo[1])
	}
	if math.Abs(prob.baseline[1]) > 1e-6 {
		t.Fatalf("expected straight-wing baseline sweep 0 rad to be preserved, got %.4f", prob.baseline[1])
	}
	cand := prob.eval(context.Background(), prob.baseline, "uav-base", 0)
	if cdw := cand.Metrics["CD_wave"]; cdw != 0 {
		t.Fatalf("expected zero transonic wave drag at Mach 0.08, got CD_wave=%.6f", cdw)
	}

	allowed := map[string]bool{
		ArchetypeUAV:             true,
		ArchetypeGlider:          true,
		ArchetypeGeneralAviation: true,
		ArchetypeRegional:        true,
		ArchetypeSoundingRocket:  true,
	}
	for r := 0; r < 6; r++ {
		for c := 0; c < 6; c++ {
			a := classifyArchetype(r, c, 6, 6)
			if !allowed[a] {
				t.Fatalf("unexpected non-commercial archetype %q at (%d,%d)", a, r, c)
			}
		}
	}
}
