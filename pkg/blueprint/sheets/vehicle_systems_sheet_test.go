package sheets_test

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/blueprint/sheets"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/standards"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/vector"
	"github.com/NullPunktsystems/Gongjang-core/pkg/vehiclesim"
)

func TestBuildVehicleSystemsSheetDefaultPlantAndZeroOverlaps(t *testing.T) {
	t.Parallel()

	m, _ := buildTestFighterAndHardware()
	doc := sheets.BuildVehicleSystemsSheet(
		m,
		nil, // defaults to steady-state DefaultJetSystemsPlant()
		sheets.WithVehicleSystemsSheetID(sheets.VehicleSystemsSheetID),
		sheets.WithVehicleSystemsSheetNumber(9),
		sheets.WithVehicleSystemsConfig(sheets.Config{
			Format:        standards.FormatISOA1,
			Units:         standards.UnitsMM,
			ReleaseStatus: standards.ReleaseProduction,
			DFMSummary:    "PASS (0 BLOCKS)",
		}),
	)
	if doc == nil {
		t.Fatal("BuildVehicleSystemsSheet returned nil")
	}

	// Mandatory VV-BP-04 zero text overlaps invariant.
	if overlaps := doc.CountTextOverlaps(); overlaps != 0 {
		t.Fatalf("expected 0 text overlaps on Vehicle Systems sheet, got %d", overlaps)
	}

	svgBytes, err := vector.ExportSVG(doc)
	if err != nil {
		t.Fatalf("ExportSVG: %v", err)
	}
	svgStr := string(svgBytes)

	// Verify 10x ISO A1 viewBox, valid XML, no NaN/Inf, no gongjang-core branding leak.
	for _, want := range []string{
		"<svg ",
		`viewBox="0 0 8410.000 5940.000"`,
		`font-stretch="condensed"`,
		`layer_SIGNATURE_INK`,
		`layer_APPROVAL_STAMP`,
		`NULLPUNKT APERTURE`,
	} {
		if !strings.Contains(svgStr, want) {
			t.Errorf("exported SVG missing required token %q", want)
		}
	}
	for _, forbidden := range []string{"NaN", "+Inf", "-Inf", "gongjang-core", "GONGJANG"} {
		if strings.Contains(svgStr, forbidden) {
			t.Errorf("exported SVG contains forbidden token %q", forbidden)
		}
	}

	// Collect all sheet text and verify all 4 zones contain real vehiclesim engineering data.
	var allText strings.Builder
	for _, txt := range doc.Texts {
		allText.WriteString(txt.Content)
		allText.WriteByte('\n')
	}
	joined := allText.String()

	requiredTokens := []string{
		// Zone A: 28V Electrical Power Grid & Circuit Breakers
		"A. 28V ELECTRICAL POWER GRID",
		"BATT_MAIN",
		"BATT_BACKUP",
		"LiFePO4",
		"GEN_L",
		"GEN_R",
		"BUS MAIN",
		"BUS ESSENTIAL",
		"BUS AVIONICS",
		"MASTER_BATT",
		"AVIONICS_FC",
		"FUEL_PUMP_L",
		"FUEL_PUMP_R",
		"HYD_PUMP",
		"STARTER_L",
		"STARTER_R",
		"FLAP_ACT",
		"GEAR_ACT",
		"CANOPY",
		"AWG2",
		"AWG14",
		"AWG8",
		"AWG4",
		"AWG12",
		// Zone B: Fuel & 3000 psi Hydraulic Piping
		"B. JET-A1 FUEL",
		"TANK_FUEL_L",
		"TANK_FUEL_R",
		"TANK_FUEL_C",
		"TANK_HYD",
		"210 BAR",
		"3000 PSI",
		"Ti-6Al-4V",
		"Ti-3Al-2.5V",
		"SHUTOFF",
		"XFEED",
		"HYD ACTUATOR MANIFOLD",
		// Zone C: Cockpit Controls & Avionics Bus
		"C. COCKPIT CONTROLS",
		"DISCRETE_28V",
		"CAN_FD",
		"ARINC429",
		"MIL_STD_1553B",
		"TRACE FC-H7",
		"FLAPS",
		"THROTTLE_L",
		"STICK",
		"RUDDER",
		// Zone D: Articulated Kinematics & Actuators
		"D. ARTICULATED KINEMATICS",
		"AILERON_L",
		"FLAP_L",
		"CANARD_L",
		"RUDDER_L",
		"TVC_NOZZLE_L",
		"GEAR_NOSE_RETRACT",
		"FAN_ROTOR_L",
		"HYDRAULIC",
		"ELECTRIC",
		"SHAFT",
	}
	for _, tok := range requiredTokens {
		if !strings.Contains(joined, tok) {
			t.Errorf("Vehicle Systems sheet missing expected engineering readout %q", tok)
		}
	}

	// Verify bit-for-bit determinism across repeated builds.
	doc2 := sheets.BuildVehicleSystemsSheet(
		m,
		nil,
		sheets.WithVehicleSystemsSheetID(sheets.VehicleSystemsSheetID),
		sheets.WithVehicleSystemsSheetNumber(9),
		sheets.WithVehicleSystemsConfig(sheets.Config{
			Format:        standards.FormatISOA1,
			Units:         standards.UnitsMM,
			ReleaseStatus: standards.ReleaseProduction,
			DFMSummary:    "PASS (0 BLOCKS)",
		}),
	)
	svgBytes2, err := vector.ExportSVG(doc2)
	if err != nil {
		t.Fatalf("ExportSVG repeat: %v", err)
	}
	if !bytes.Equal(svgBytes, svgBytes2) {
		t.Fatal("BuildVehicleSystemsSheet SVG output is not deterministic")
	}

	// Optional visual inspection export when APERTURE_DUMP_VSYS_SVG is set.
	if dumpPath := os.Getenv("APERTURE_DUMP_VSYS_SVG"); dumpPath != "" {
		if err := os.WriteFile(dumpPath, svgBytes, 0o644); err != nil {
			t.Fatalf("write dump svg: %v", err)
		}
	}
}

func TestBuildVehicleSystemsSheetCustomPlantAndNilModel(t *testing.T) {
	t.Parallel()

	plant := vehiclesim.DefaultJetSystemsPlant()
	_ = plant.Deck.SetToggle("master_batt", true)
	_ = plant.Deck.SetToggle("avionics", true)
	_, err := plant.Step(0.1, vehiclesim.StandardAmbientEnv(), nil)
	if err != nil {
		t.Fatalf("plant.Step: %v", err)
	}

	doc := sheets.BuildVehicleSystemsSheet(nil, plant)
	if doc == nil {
		t.Fatal("nil model returned nil sheet")
	}
	if overlaps := doc.CountTextOverlaps(); overlaps != 0 {
		t.Fatalf("expected 0 text overlaps with custom plant and nil model, got %d", overlaps)
	}
}
