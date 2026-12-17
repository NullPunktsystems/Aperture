package export

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/xml"
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	flightfcs "github.com/NullPunktsystems/Aperture/pkg/flight/fcs"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Gongjang-core/pkg/license"
)

func makeValidProLicenseStatus(t *testing.T) license.Status {
	t.Helper()
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate ed25519 key: %v", err)
	}
	kid := "export-test-pro-v1"
	kr := license.Keyring{
		kid: {KID: kid, PubKey: pub, KeyClass: license.KeyClassOnlinePro},
	}
	raw, err := license.Sign(priv, kid, license.Payload{
		LicenseID:  "LIC-EXPORT-PRO-001",
		Tier:       license.TierPro,
		Seats:      1,
		IssuedAt:   now.Add(-24 * time.Hour).Format(time.RFC3339),
		ValidUntil: now.Add(180 * 24 * time.Hour).Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("sign pro license: %v", err)
	}
	st := license.VerifyBytes(raw, license.VerifyOptions{
		Now:       now,
		BuildTime: now.Add(-12 * time.Hour),
		Keyring:   kr,
	})
	if !st.Valid {
		t.Fatalf("expected valid Pro license status, got %+v", st)
	}
	return st
}

func TestPX4ArduPilotAndJSBSimSchemaValidation(t *testing.T) {
	evalgate.Reset()
	t.Cleanup(evalgate.Reset)

	c172, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}
	mix := flightfcs.DefaultMixerConfig()
	pb := flightfcs.DefaultPhaseBook()
	in, err := BuildExportInputFromModel(c172, &mix, pb)
	if err != nil {
		t.Fatalf("BuildExportInputFromModel: %v", err)
	}

	// 1. PX4 Control Allocation startup script checks.
	px4Raw, err := ExportPX4(in)
	if err != nil {
		t.Fatalf("ExportPX4: %v", err)
	}
	px4Txt := string(px4Raw)
	for _, token := range []string{
		"#!/bin/sh",
		"param set-default CA_AIRFRAME",
		"param set-default CA_ROTOR_COUNT",
		"param set-default CA_ROTOR0_PX",
		"param set-default CA_SV_CS_COUNT 6",
		"param set-default CA_SV_CS0_TRQ_R",
		"param set-default CA_SV_CS2_TRQ_P",
		"param set-default CA_SV_CS3_TRQ_Y",
		"param set-default FW_DTRIM_P_FLPS",
		"param set-default FW_RLL_TO_YAW_FF",
		"param set-default CA_SV_TL0_MAXA",
	} {
		if !strings.Contains(px4Txt, token) {
			t.Errorf("PX4 export missing required parameter %q", token)
		}
	}

	// 2. ArduPilot (.param) schema checks.
	apRaw, err := ExportArduPilot(in)
	if err != nil {
		t.Fatalf("ExportArduPilot: %v", err)
	}
	apMap := make(map[string]string)
	for _, line := range strings.Split(strings.TrimSpace(string(apRaw)), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.Split(line, ",")
		if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
			t.Fatalf("invalid ArduPilot .param line %q", line)
		}
		apMap[parts[0]] = parts[1]
	}
	for _, reqKey := range []string{
		"SERVO1_FUNCTION", "SERVO2_FUNCTION", "SERVO3_FUNCTION", "SERVO4_FUNCTION",
		"RLL2SRV_P", "PTCH2SRV_P", "KFF_RDDRMIX", "SCALING_SPEED",
		"FLAP_1_PERCNT", "FLAP_2_PERCNT", "TKOFF_FLAP_PCNT", "LAND_FLAP_PERCNT",
		"Q_ENABLE", "Q_TILT_MASK", "Q_TILT_MAX", "Q_TRANSITION_MS",
	} {
		if _, ok := apMap[reqKey]; !ok {
			t.Errorf("ArduPilot .param missing required parameter %q", reqKey)
		}
	}
	if apMap["Q_ENABLE"] != "1" {
		t.Errorf("expected Q_ENABLE=1 with Transition tilt phase present, got %q", apMap["Q_ENABLE"])
	}

	// 3. JSBSim v2.0 XML parse & schema verification via encoding/xml.
	jsbRaw, err := ExportJSBSim(in)
	if err != nil {
		t.Fatalf("ExportJSBSim: %v", err)
	}
	var parsed JSBSimConfig
	if err := xml.Unmarshal(jsbRaw, &parsed); err != nil {
		t.Fatalf("encoding/xml Unmarshal JSBSim failed: %v\nXML:\n%s", err, string(jsbRaw))
	}
	if parsed.XMLName.Local != "fdm_config" || parsed.Version != "2.0" {
		t.Fatalf("unexpected JSBSim root element %q version=%q", parsed.XMLName.Local, parsed.Version)
	}
	if parsed.Metrics.WingArea.Value == "" || parsed.Metrics.WingSpan.Value == "" || parsed.Metrics.Chord.Value == "" {
		t.Fatalf("missing JSBSim <metrics> values: %+v", parsed.Metrics)
	}
	if parsed.MassBalance.Ixx.Value == "" || parsed.MassBalance.Iyy.Value == "" || parsed.MassBalance.Izz.Value == "" {
		t.Fatalf("missing JSBSim <mass_balance> inertia tensor: %+v", parsed.MassBalance)
	}
	if len(parsed.GroundReactions.Contacts) < 3 {
		t.Fatalf("expected >= 3 <ground_reactions> bogeys, got %d", len(parsed.GroundReactions.Contacts))
	}
	if len(parsed.Propulsion.Engines) == 0 || len(parsed.Propulsion.Tanks) == 0 {
		t.Fatalf("missing JSBSim <propulsion> engine or fuel tank")
	}
	if len(parsed.FlightControl.Channels) < 4 {
		t.Fatalf("expected >= 4 <flight_control> channels, got %d", len(parsed.FlightControl.Channels))
	}
	if len(parsed.Aerodynamics.Axes) != 6 {
		t.Fatalf("expected 6 <aerodynamics> axes (LIFT, DRAG, SIDE, ROLL, PITCH, YAW), got %d", len(parsed.Aerodynamics.Axes))
	}

	// Verify multi-input <summer> wiring, <scheduled_gain> Q-feel qbar tables, and zero/flap aero functions.
	var foundElevSum, foundRudSum, foundQFeel bool
	for _, ch := range parsed.FlightControl.Channels {
		for _, comp := range ch.Components {
			if comp.XMLName.Local == "summer" && comp.Output == "fcs/elevator-pos-rad" && len(comp.Inputs) == 2 {
				foundElevSum = comp.Inputs[0] == "fcs/elevator-stick-rad" && comp.Inputs[1] == "fcs/flap-pitch-comp-rad"
			}
			if comp.XMLName.Local == "summer" && comp.Output == "fcs/rudder-pos-rad" && len(comp.Inputs) == 2 {
				foundRudSum = comp.Inputs[0] == "fcs/rudder-pedal-rad" && comp.Inputs[1] == "fcs/ari-feedforward-rad"
			}
			if comp.XMLName.Local == "scheduled_gain" && comp.Table != nil && comp.Table.IndependentVar.Value == "aero/qbar-psf" {
				foundQFeel = true
			}
		}
	}
	if !foundElevSum || !foundRudSum || !foundQFeel {
		t.Fatalf("missing JSBSim FCS wiring: elevSum=%v rudSum=%v qFeel=%v\nXML:\n%s",
			foundElevSum, foundRudSum, foundQFeel, string(jsbRaw))
	}
	aeroFnSet := make(map[string]bool)
	for _, ax := range parsed.Aerodynamics.Axes {
		for _, fn := range ax.Functions {
			aeroFnSet[fn.Name] = true
		}
	}
	for _, wantFn := range []string{
		"aero/force/Lift_zero",
		"aero/moment/Pitch_zero",
		"aero/moment/Pitch_flaps",
	} {
		if !aeroFnSet[wantFn] {
			t.Errorf("JSBSim <aerodynamics> missing function %q", wantFn)
		}
	}
}

func TestEvalgateLockedVsUnlockedExportEnforcement(t *testing.T) {
	evalgate.Reset()
	t.Cleanup(evalgate.Reset)

	c172, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}
	modified, err := c172.Clone()
	if err != nil {
		t.Fatalf("Clone: %v", err)
	}
	modified.Ref.SRef += 2.5

	mix := flightfcs.DefaultMixerConfig()
	pb := flightfcs.DefaultPhaseBook()
	refIn, err := BuildExportInputFromModel(c172, &mix, pb)
	if err != nil {
		t.Fatalf("BuildExportInputFromModel(c172): %v", err)
	}
	modIn, err := BuildExportInputFromModel(modified, &mix, pb)
	if err != nil {
		t.Fatalf("BuildExportInputFromModel(modified): %v", err)
	}

	// Activate Free Evaluation Mode (no license).
	evalgate.EnforceInTests(true)

	// Unmodified built-in C172 reference aircraft is permitted in Free Eval Mode.
	if _, err := ExportJSBSim(refIn); err != nil {
		t.Fatalf("expected unmodified C172 reference export to succeed in Free Eval, got %v", err)
	}

	// Modified or custom aircraft MUST fail with evalgate.ErrLicenseRequired when locked.
	for name, fn := range map[string]func(ExportInput) ([]byte, error){
		"PX4":       ExportPX4,
		"ArduPilot": ExportArduPilot,
		"JSBSim":    ExportJSBSim,
	} {
		if _, err := fn(modIn); !errors.Is(err, evalgate.ErrLicenseRequired) {
			t.Fatalf("%s locked non-reference export: expected ErrLicenseRequired, got %v", name, err)
		}
	}

	// Install valid Pro license -> all custom/modified exports unlock immediately.
	evalgate.SetStatus(makeValidProLicenseStatus(t))
	for name, fn := range map[string]func(ExportInput) ([]byte, error){
		"PX4":       ExportPX4,
		"ArduPilot": ExportArduPilot,
		"JSBSim":    ExportJSBSim,
	} {
		raw, err := fn(modIn)
		if err != nil || len(raw) == 0 {
			t.Fatalf("%s unlocked Pro export failed: err=%v len=%d", name, err, len(raw))
		}
	}
}

func TestExportFiniteValueGuards(t *testing.T) {
	t.Parallel()

	bad := ExportInput{
		AircraftName: "Bad NaN Plane",
		MassKg:       math.NaN(),
		IxxKgM2:      100,
		IyyKgM2:      200,
		IzzKgM2:      250,
		SRefM2:       15,
		BRefM:        10,
		CRefM:        1.5,
		Mixer:        flightfcs.DefaultMixerConfig(),
	}
	if _, err := ExportPX4(bad); !errors.Is(err, ErrInvalidExportInput) {
		t.Fatalf("expected ErrInvalidExportInput on NaN mass, got %v", err)
	}
	bad.MassKg = -50
	if _, err := ExportArduPilot(bad); !errors.Is(err, ErrInvalidExportInput) {
		t.Fatalf("expected ErrInvalidExportInput on negative mass, got %v", err)
	}
}
