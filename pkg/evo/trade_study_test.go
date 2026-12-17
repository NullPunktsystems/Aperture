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
