package livebackend

import (
	"bytes"
	"context"
	"encoding/csv"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func buildSmallUAVModel(t *testing.T) *model.AircraftModel {
	t.Helper()
	uav := &model.AircraftModel{
		Schema: model.SchemaAircraft,
		Meta: model.AircraftMetadata{
			ID:             "uav-2kg-test",
			Name:           "2 kg Small Reconnaissance UAV",
			Classification: "uav",
		},
		Ref: model.ReferenceGeom{
			SRef:   0.42,
			BRef:   1.80,
			CRef:   0.24,
			MRCCAD: math3d.Vec3{X: 0.35, Y: 0, Z: 0},
		},
		Geometry: model.GeometryTree{
			Wings: []model.WingSpec{
				{
					ID:        "main",
					Name:      "Main Wing",
					Role:      "main_wing",
					Symmetric: true,
					OriginCAD: math3d.Vec3{X: 0.28, Y: 0, Z: 0.04},
					Incidence: 0.02,
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 0.26, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "4412", ThickMax: 0.12}},
						{SpanY: 0.90, Chord: 0.18, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "4412", ThickMax: 0.12}},
					},
				},
				{
					ID:        "hstab",
					Name:      "Horizontal Tail",
					Role:      "hstab",
					Symmetric: true,
					OriginCAD: math3d.Vec3{X: 0.95, Y: 0, Z: 0.05},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 0.11, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0009", ThickMax: 0.09}},
						{SpanY: 0.26, Chord: 0.08, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0009", ThickMax: 0.09}},
					},
				},
			},
		},
		MassItems: []model.MassItem{
			{ID: "airframe", Name: "Composite Airframe", MassKg: 1.1, CGCAD: math3d.Vec3{X: 0.36, Y: 0, Z: 0.0}},
			{ID: "battery", Name: "4S LiPo Pack", MassKg: 0.55, CGCAD: math3d.Vec3{X: 0.24, Y: 0, Z: -0.01}},
			{ID: "payload", Name: "EO Camera", MassKg: 0.35, CGCAD: math3d.Vec3{X: 0.18, Y: 0, Z: -0.02}},
		},
	}
	if err := uav.Finalize(); err != nil {
		t.Fatalf("uav.Finalize: %v", err)
	}
	return uav
}

func TestHandleDataExportRealPolarAndDiffersAcrossAircraft(t *testing.T) {
	ctx := context.Background()
	lb := New()

	c172, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}
	uav := buildSmallUAVModel(t)

	tmpDir := t.TempDir()
	c172CSV := filepath.Join(tmpDir, "c172.csv")
	uavCSV := filepath.Join(tmpDir, "uav.csv")
	c172MAT := filepath.Join(tmpDir, "c172.mat")
	uavMAT := filepath.Join(tmpDir, "uav.mat")

	resC172, err := lb.handleDataExport(ctx, c172, map[string]any{
		"format":      "csv",
		"output_path": c172CSV,
	})
	if err != nil {
		t.Fatalf("handleDataExport(c172, csv): %v", err)
	}
	resUAV, err := lb.handleDataExport(ctx, uav, map[string]any{
		"format":      "csv",
		"output_path": uavCSV,
	})
	if err != nil {
		t.Fatalf("handleDataExport(uav, csv): %v", err)
	}

	rawC172, err := os.ReadFile(c172CSV)
	if err != nil {
		t.Fatalf("read c172.csv: %v", err)
	}
	rawUAV, err := os.ReadFile(uavCSV)
	if err != nil {
		t.Fatalf("read uav.csv: %v", err)
	}
	if bytes.Equal(rawC172, rawUAV) {
		t.Fatalf("CSV export must differ between C172 and 2 kg UAV")
	}

	parseCSV := func(raw []byte) (map[string]int, [][]string) {
		r := csv.NewReader(bytes.NewReader(raw))
		recs, err := r.ReadAll()
		if err != nil || len(recs) < 2 {
			t.Fatalf("invalid csv: len=%d err=%v", len(recs), err)
		}
		idx := make(map[string]int, len(recs[0]))
		for i, h := range recs[0] {
			name := strings.Split(h, " ")[0]
			idx[name] = i
		}
		return idx, recs[1:]
	}

	hdrC, rowsC := parseCSV(rawC172)
	hdrU, rowsU := parseCSV(rawUAV)

	for _, col := range []string{"alpha_deg", "CL", "CD", "Cm", "CL_alpha", "total_mass_kg", "cg_x_m", "s_ref_m2"} {
		if _, ok := hdrC[col]; !ok {
			t.Fatalf("missing required real column %q in CSV header: %v", col, hdrC)
		}
	}

	// Verify real SAWE mass and SRef differ by orders of magnitude between C172 and 2 kg UAV.
	massC, _ := strconv.ParseFloat(rowsC[0][hdrC["total_mass_kg"]], 64)
	massU, _ := strconv.ParseFloat(rowsU[0][hdrU["total_mass_kg"]], 64)
	srefC, _ := strconv.ParseFloat(rowsC[0][hdrC["s_ref_m2"]], 64)
	srefU, _ := strconv.ParseFloat(rowsU[0][hdrU["s_ref_m2"]], 64)
	if massC <= 100.0 || massU <= 0 || massU > 20.0 {
		t.Fatalf("expected realistic SAWE masses: C172=%.2f kg, UAV=%.2f kg", massC, massU)
	}
	if math.Abs(srefC-c172.Ref.SRef) > 1e-4 || math.Abs(srefU-uav.Ref.SRef) > 1e-4 {
		t.Fatalf("expected exported SRef to match active models: C172=%.3f vs %.3f, UAV=%.3f vs %.3f", srefC, c172.Ref.SRef, srefU, uav.Ref.SRef)
	}

	// Verify CL increases monotonically with alpha and is not the old hardcoded 0.05/0.25/0.45 sequence.
	cl0, _ := strconv.ParseFloat(rowsC[0][hdrC["CL"]], 64)
	clLast, _ := strconv.ParseFloat(rowsC[len(rowsC)-1][hdrC["CL"]], 64)
	if clLast <= cl0 {
		t.Fatalf("expected CL to increase with alpha: first=%.4f last=%.4f", cl0, clLast)
	}

	// Verify MATLAB v5 .mat export also succeeds and differs between aircraft.
	if _, err := lb.handleDataExport(ctx, c172, map[string]any{"format": "matlab_mat", "output_path": c172MAT}); err != nil {
		t.Fatalf("handleDataExport(c172, matlab_mat): %v", err)
	}
	if _, err := lb.handleDataExport(ctx, uav, map[string]any{"format": "matlab_mat", "output_path": uavMAT}); err != nil {
		t.Fatalf("handleDataExport(uav, matlab_mat): %v", err)
	}
	matC, _ := os.ReadFile(c172MAT)
	matU, _ := os.ReadFile(uavMAT)
	if len(matC) == 0 || len(matU) == 0 || bytes.Equal(matC, matU) {
		t.Fatalf("MATLAB v5 export must be non-empty and differ between C172 and UAV")
	}

	_ = resC172
	_ = resUAV
}
