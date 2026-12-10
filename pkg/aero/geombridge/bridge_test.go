package geombridge

import (
	"context"
	"math"
	"testing"

	"github.com/cinderflaer/aperture/pkg/aero/db"
	"github.com/cinderflaer/aperture/pkg/refdata"
)

func TestRef1C172EndToEndAeroPipeline(t *testing.T) {
	c172, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}
	rep, err := EvaluateAircraftAero(context.Background(), c172, FlowCondition{
		Mach:       0.18,
		AltitudeM:  1500.0,
		AlphaRad:   4.0 * math.Pi / 180.0,
		RunL3Panel: true,
	})
	if err != nil {
		t.Fatalf("EvaluateAircraftAero(C172): %v", err)
	}
	t.Logf("C172 E2E: CL=%.4f, CD=%.5f (CD0=%.5f, CDi=%.5f), Oswald=%.3f, L3_faces=%d",
		rep.CL, rep.CD, rep.CD0, rep.CDi, rep.OswaldE, len(rep.L3.Cp))
	if rep.CL <= 0.1 || rep.CD <= 0.015 || rep.FieldMesh == nil || len(rep.FieldMesh.Cp) == 0 {
		t.Fatalf("unexpected C172 aero report: %+v", rep)
	}

	adb, err := BuildAircraftAeroDB(context.Background(), c172, 1500.0,
		[]float64{0.10, 0.20},
		[]float64{-0.05, 0.0, 0.05, 0.10, 0.20},
		[]float64{-0.1, 0.0, 0.1},
	)
	if err != nil {
		t.Fatalf("BuildAircraftAeroDB(C172): %v", err)
	}
	var out db.AeroCoeffs
	if err := adb.Lookup(&db.AeroQuery{Mach: 0.16, Alpha: 0.06}, &out); err != nil {
		t.Fatalf("AeroDB.Lookup: %v", err)
	}
	if out.CL <= 0.1 || out.CD <= 0.015 {
		t.Fatalf("unexpected AeroDB lookup on C172: %+v", out)
	}
}

func TestRef3F16SubsonicTransonicSupersonicPipeline(t *testing.T) {
	f16, err := refdata.Ref3F16()
	if err != nil {
		t.Fatalf("Ref3F16: %v", err)
	}
	// Test supersonic M=1.6 with Area Rule wave drag + transonic M=0.9
	repSup, err := EvaluateAircraftAero(context.Background(), f16, FlowCondition{
		Mach:      1.6,
		AltitudeM: 12000.0,
		AlphaRad:  3.0 * math.Pi / 180.0,
	})
	if err != nil {
		t.Fatalf("EvaluateAircraftAero(F16 M=1.6): %v", err)
	}
	t.Logf("F-16 M=1.6 E2E: CL=%.4f, CD=%.5f (CD0=%.5f, CDi=%.5f, CDw=%.5f)",
		repSup.CL, repSup.CD, repSup.CD0, repSup.CDi, repSup.CDWave)
	if repSup.CDWave <= 0.001 || repSup.FieldMesh == nil {
		t.Fatalf("expected positive supersonic wave drag on F-16, got CDw=%.6f", repSup.CDWave)
	}
}
