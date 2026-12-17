package trace

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/busbridge"
	cadimport "github.com/NullPunktsystems/Aperture/pkg/cad/import"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/cadexport"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/mechatronics"
)

func buildAvionicsHostAircraft() *model.AircraftModel {
	ac := &model.AircraftModel{
		Schema: model.SchemaAircraft,
		Meta: model.AircraftMetadata{
			ID:             "uav_carrier",
			Name:           "Civil Survey Carrier",
			Classification: "uav",
		},
		Ref: model.ReferenceGeom{
			SRef:   2.40,
			BRef:   4.00,
			CRef:   0.60,
			MRCCAD: math3d.Vec3{X: 1.15, Y: 0, Z: 0},
		},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{
				{
					ID:              "fuse_main",
					Name:            "Main Fuselage",
					Role:            "fuselage",
					SkinThicknessMM: 2.0,
					Sections: []model.FuselageSection{
						{StationX: 0.0, Width: 0.08, Height: 0.08, Shape: "ellipse"},
						{StationX: 0.5, Width: 0.36, Height: 0.36, Shape: "ellipse"},
						{StationX: 1.8, Width: 0.36, Height: 0.36, Shape: "ellipse"},
						{StationX: 3.0, Width: 0.10, Height: 0.10, Shape: "ellipse"},
					},
				},
			},
			Wings: []model.WingSpec{
				{
					ID:              "wing_main",
					Name:            "Main Wing",
					Role:            "main_wing",
					Symmetric:       true,
					OriginCAD:       math3d.Vec3{X: 1.00, Y: 0, Z: 0.05},
					SkinThicknessMM: 1.5,
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 0.70, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412", ThickMax: 0.12}},
						{SpanY: 2.0, Chord: 0.50, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412", ThickMax: 0.12}},
					},
				},
			},
		},
		MassItems: []model.MassItem{
			{ID: "battery_main", Name: "Battery Pack", Category: "systems", MassKg: 8.0, CGCAD: math3d.Vec3{X: 1.30, Y: 0, Z: 0}},
		},
	}
	_ = ac.Finalize()
	return ac
}

func buildPCBSTEPBytes(t *testing.T, lengthM, widthM, heightM float64) []byte {
	t.Helper()
	hx, hy := 0.5*lengthM, 0.5*widthM
	tris := cadexport.BoxTrianglesMM(
		math3d.Vec3{X: -hx, Y: -hy, Z: 0},
		math3d.Vec3{X: hx, Y: hy, Z: heightM},
	)
	raw, err := cadexport.ExportSTEPAP242(cadexport.Assembly{
		ID:   "NP_FC_PCB",
		Name: "Flight Computer PCB STEP",
		Parts: []cadexport.AssemblyPart{
			{ID: "pcb_assembly", Name: "PCB + Tall Connector", Triangles: tris},
		},
	}, cadexport.STEPPMIOptions{})
	if err != nil {
		t.Fatalf("ExportSTEPAP242: %v", err)
	}
	return raw
}

func TestTraceBridgeRoundTripFitPassOversizeClashThermalAndValidation(t *testing.T) {
	ac := buildAvionicsHostAircraft()
	fcBoard := mechatronics.DefaultFlightControllerBoard() // 110 x 72 x 2 mm, 14 mm component height, 68 g

	harness := &busbridge.AirframeHarnessPayload{
		SchemaVersion:     busbridge.TopicApertureHarnessV1,
		SystemID:          "fc_can_harness",
		SystemName:        "Primary Avionics CAN Harness",
		Vehicle:           ac.Meta.ID,
		TotalHarnessMassG: 145.0,
		Bundles: []busbridge.AirframeBundle3D{
			{
				BundleID:        "bundle_can_1",
				Protocol:        "CAN_FD",
				AWG:             22,
				ConductorCount:  4,
				LengthMM:        650.0,
				OuterDiameterMM: 6.5,
				MinBendRadiusMM: 35.0,
				MassG:           145.0,
				Waypoints3D: []busbridge.HarnessVec3MM{
					{X: 750, Y: 0, Z: 0},
					{X: 1050, Y: 20, Z: 10},
					{X: 1350, Y: 0, Z: 15},
				},
			},
		},
	}

	localCG := math3d.Vec3{X: 4.0, Y: -2.0, Z: 6.0} // mm
	steadyW := 18.0
	peakW := 42.0
	bundle := TraceExportBundle{
		Schema:          "nullpunkt.trace_bundle.v1",
		Board:           &fcBoard,
		KeepOutHeightMM: 18.0,
		LocalCGMM:       &localCG,
		SteadyThermalW:  &steadyW,
		PeakThermalW:    &peakW,
		Harness:         harness,
	}
	rawJSON, err := json.Marshal(bundle)
	if err != nil {
		t.Fatal(err)
	}

	// STEP AP242 PCB envelope with a 22 mm tall connector shroud (exceeds 2+18=20 mm board height -> STEP governs!).
	stepBytes := buildPCBSTEPBytes(t, 0.112, 0.074, 0.022)

	bayBounds := &cadimport.Bounds3{
		Min: math3d.Vec3{X: 0.65, Y: -0.09, Z: -0.05},
		Max: math3d.Vec3{X: 1.45, Y: 0.09, Z: 0.07},
	}

	// 1. Valid Fit Pass (112x74x(22+8)=30 mm inside 800x180x120 mm bay inside 360 mm dia fuselage, 42 W <= 65 W cooling limit).
	tmpDir := t.TempDir()
	boardFile := filepath.Join(tmpDir, "fc_h7.np-board")
	stepFile := filepath.Join(tmpDir, "fc_h7.step")
	if err := os.WriteFile(boardFile, rawJSON, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stepFile, stepBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	repPass, err := ImportFileAndAudit(ac, boardFile, ImportOptions{
		Mount: MountSpec{
			InstanceID:  "fc_primary",
			BayID:       "avionics_bay_fwd",
			PositionCAD: math3d.Vec3{X: 0.80, Y: 0.0, Z: 0.0},
			StandoffMM:  8.0,
		},
		Bay: BayCoolingAndEnvelope{
			BayID:            "avionics_bay_fwd",
			BayBoundsCAD:     bayBounds,
			MinClearanceM:    0.005,
			BayCoolingLimitW: 65.0,
			AmbientTempC:     28.0,
		},
		STEPPath: stepFile,
	})
	if err != nil {
		t.Fatalf("ImportFileAndAudit(pass) failed: %v", err)
	}
	if !repPass.OverallPass || !repPass.EnvelopeFitPass || !repPass.MountingClearancePass || !repPass.ThermalMarginPass {
		t.Fatalf("expected clean co-design pass, got issues: %+v", repPass.Issues)
	}
	// Verify STEP AP242 height (22 mm + 8 mm standoff = 30 mm) governed EffectiveHeightMM.
	if math.Abs(repPass.Assembly.EffectiveHeightMM-30.0) > 0.2 {
		t.Errorf("expected STEP+standoff effective height ~30.0 mm, got %.2f mm", repPass.Assembly.EffectiveHeightMM)
	}
	// Verify mass & CG rollup updated cleanly (68 g board + 4x1.2 g standoffs + 145 g harness = ~0.2178 kg).
	if math.Abs(repPass.DeltaMassKg-repPass.Assembly.TotalAddedMassKg) > 1e-4 || repPass.DeltaMassKg < 0.21 {
		t.Errorf("expected DeltaMassKg ~0.2178 kg, got %.5f kg (asm=%.5f kg)", repPass.DeltaMassKg, repPass.Assembly.TotalAddedMassKg)
	}
	// Forward board @ X=0.80 m + harness @ X~1.05 m moves airframe CG forward (DeltaCGCAD.X < 0 from ~1.30 m).
	if repPass.DeltaCGCAD.X >= 0 {
		t.Errorf("expected forward X_CG shift (< 0), got %.5f m", repPass.DeltaCGCAD.X)
	}
	if math.Abs(repPass.ThermalMarginW-(65.0-42.0)) > 1e-6 {
		t.Errorf("expected ThermalMarginW = 23.0 W, got %.3f W", repPass.ThermalMarginW)
	}

	// 2. Oversize PCB / STEP Envelope Clash against fuselage OML & bay bounds.
	oversizeSTEP := buildPCBSTEPBytes(t, 0.450, 0.420, 0.220) // 420 mm wide > 360 mm fuselage width!
	repClash, err := ImportAndAudit(ac, rawJSON, ImportOptions{
		Mount: MountSpec{
			InstanceID:  "fc_oversize",
			PositionCAD: math3d.Vec3{X: 0.80, Y: 0, Z: 0},
			StandoffMM:  8.0,
		},
		Bay: BayCoolingAndEnvelope{
			BayBoundsCAD:     bayBounds,
			MinClearanceM:    0.005,
			BayCoolingLimitW: 65.0,
		},
		STEPBytes: oversizeSTEP,
	})
	if err != nil {
		t.Fatalf("ImportAndAudit(oversize): %v", err)
	}
	if repClash.OverallPass || repClash.EnvelopeFitPass {
		t.Fatalf("expected oversize STEP PCB to fail envelope fit check, got %+v", repClash)
	}

	// 3. Thermal Overload (42 W peak > 30 W bay cooling limit).
	repTherm, err := ImportAndAudit(ac, rawJSON, ImportOptions{
		Mount: MountSpec{
			InstanceID:  "fc_hot",
			PositionCAD: math3d.Vec3{X: 0.80, Y: 0, Z: 0},
			StandoffMM:  8.0,
		},
		Bay: BayCoolingAndEnvelope{
			BayBoundsCAD:     bayBounds,
			MinClearanceM:    0.005,
			BayCoolingLimitW: 30.0,
		},
		STEPBytes: stepBytes,
	})
	if err != nil {
		t.Fatalf("ImportAndAudit(thermal overload): %v", err)
	}
	if repTherm.OverallPass || repTherm.ThermalMarginPass || repTherm.ThermalMarginW >= 0 {
		t.Fatalf("expected thermal overload failure (42 W > 30 W), got margin=%.2f pass=%v", repTherm.ThermalMarginW, repTherm.ThermalMarginPass)
	}

	// 4. Security & Malformed / NaN / Negative / Path-Traversal Rejection.
	badInputs := []struct {
		name string
		raw  string
	}{
		{"nan_literal", `{"id":"b1","length_mm":NaN,"width_mm":50,"thickness_mm":1.6}`},
		{"inf_literal", `{"id":"b1","length_mm":100,"width_mm":Infinity,"thickness_mm":1.6}`},
		{"neg_length", `{"id":"b1","length_mm":-80,"width_mm":50,"thickness_mm":1.6,"mass_g":20}`},
		{"neg_mass", `{"id":"b1","length_mm":80,"width_mm":50,"thickness_mm":1.6,"mass_g":-5}`},
		{"bad_id_traversal", `{"id":"../escape","length_mm":80,"width_mm":50,"thickness_mm":1.6,"mass_g":20}`},
	}
	for _, tc := range badInputs {
		if _, err := ImportBoardBytes([]byte(tc.raw), ImportOptions{}); err == nil {
			t.Errorf("expected %s to be rejected, but ImportBoardBytes succeeded", tc.name)
		}
	}

	// Non-finite float in options must also be rejected.
	if _, err := ImportBoardBytes(rawJSON, ImportOptions{
		Mount: MountSpec{PositionCAD: math3d.Vec3{X: math.NaN(), Y: 0, Z: 0}},
	}); err == nil {
		t.Errorf("expected NaN Mount.PositionCAD to be rejected")
	}

	// Path traversal ".." on board file and STEP file must be rejected.
	if _, err := ImportBoardFile("../etc/passwd", ImportOptions{}); err == nil || !strings.Contains(err.Error(), "..") {
		t.Errorf("expected '..' board path rejection, got %v", err)
	}
	if _, err := ImportBoardBytes(rawJSON, ImportOptions{STEPPath: "sub/../../outside.step"}); err == nil {
		t.Errorf("expected '..' STEPPath rejection")
	}
}
