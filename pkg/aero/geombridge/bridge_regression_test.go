package geombridge

import (
	"context"
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/aero/db"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
)

func TestBuildAircraftAeroDBCamberedPostStallContinuityAndGuards(t *testing.T) {
	t.Parallel()

	c172, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}

	// Reject non-finite altitude, empty axes, and non-finite axis entries.
	if _, err := BuildAircraftAeroDB(context.Background(), c172, math.NaN(), []float64{0.2}, []float64{0}, []float64{0}); err == nil {
		t.Fatal("expected error for NaN altitudeM")
	}
	if _, err := BuildAircraftAeroDB(context.Background(), c172, 1000, nil, []float64{0}, []float64{0}); err == nil {
		t.Fatal("expected error for empty machs")
	}
	if _, err := BuildAircraftAeroDB(context.Background(), c172, 1000, []float64{0.2}, []float64{0, math.Inf(1)}, []float64{0}); err == nil {
		t.Fatal("expected error for Inf alpha breakpoint")
	}

	deg := math.Pi / 180.0
	alphas := []float64{-15.05 * deg, -15.00 * deg, 0.0, 15.00 * deg, 15.05 * deg}
	machs := []float64{0.20, 1.40}
	adb, err := BuildAircraftAeroDB(context.Background(), c172, 1500.0, machs, alphas, []float64{0.0})
	if err != nil {
		t.Fatalf("BuildAircraftAeroDB: %v", err)
	}

	for _, mach := range machs {
		var negPre, negPost, posPre, posPost db.AeroCoeffs
		if err := adb.Lookup(&db.AeroQuery{Mach: mach, Alpha: -15.00 * deg}, &negPre); err != nil {
			t.Fatalf("Lookup -15.00: %v", err)
		}
		if err := adb.Lookup(&db.AeroQuery{Mach: mach, Alpha: -15.05 * deg}, &negPost); err != nil {
			t.Fatalf("Lookup -15.05: %v", err)
		}
		if math.Abs(negPost.CL-negPre.CL) > 0.02 || math.Abs(negPost.CD-negPre.CD) > 0.02 {
			t.Fatalf("M=%.2f negative-stall jump discontinuity: -15.00=(CL=%.4f, CD=%.4f) vs -15.05=(CL=%.4f, CD=%.4f)",
				mach, negPre.CL, negPre.CD, negPost.CL, negPost.CD)
		}

		if err := adb.Lookup(&db.AeroQuery{Mach: mach, Alpha: 15.00 * deg}, &posPre); err != nil {
			t.Fatalf("Lookup +15.00: %v", err)
		}
		if err := adb.Lookup(&db.AeroQuery{Mach: mach, Alpha: 15.05 * deg}, &posPost); err != nil {
			t.Fatalf("Lookup +15.05: %v", err)
		}
		if math.Abs(posPost.CL-posPre.CL) > 0.02 || math.Abs(posPost.CD-posPre.CD) > 0.02 {
			t.Fatalf("M=%.2f positive-stall jump discontinuity: +15.00=(CL=%.4f, CD=%.4f) vs +15.05=(CL=%.4f, CD=%.4f)",
				mach, posPre.CL, posPre.CD, posPost.CL, posPost.CD)
		}
	}
}
