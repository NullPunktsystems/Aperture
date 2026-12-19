package export

import (
	"encoding/xml"
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	flightfcs "github.com/NullPunktsystems/Aperture/pkg/flight/fcs"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestRealVLMDerivativesPX4CTUnitsAndArduPlane42(t *testing.T) {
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

	// 1. Real VLM/L0 derivatives must differ from hardcoded DefaultAeroDerivatives(ar).
	ar := (in.BRefM * in.BRefM) / in.SRefM2
	def := DefaultAeroDerivatives(ar)
	if math.Abs(in.Aero.CLa-def.CLa) < 1e-4 && math.Abs(in.Aero.CD0-def.CD0) < 1e-4 && math.Abs(in.Aero.Cma-def.Cma) < 1e-4 {
		t.Fatalf("expected real VLM/L0 aero derivatives distinct from DefaultAeroDerivatives: got %+v vs def %+v", in.Aero, def)
	}

	// 2. PX4 CA_ROTOR0_CT must be in SI N/(rad/s)^2 (<< 1.0), NOT raw Newtons (~2400 N).
	px4Raw, err := ExportPX4(in)
	if err != nil {
		t.Fatalf("ExportPX4: %v", err)
	}
	foundCT := false
	for _, line := range strings.Split(string(px4Raw), "\n") {
		if strings.HasPrefix(line, "param set-default CA_ROTOR0_CT ") {
			foundCT = true
			valStr := strings.TrimSpace(strings.TrimPrefix(line, "param set-default CA_ROTOR0_CT "))
			ct, pErr := strconv.ParseFloat(valStr, 64)
			if pErr != nil {
				t.Fatalf("parse CA_ROTOR0_CT %q: %v", valStr, pErr)
			}
			if ct <= 0 || ct >= 1.0 {
				t.Fatalf("CA_ROTOR0_CT = %g, expected SI thrust factor N/(rad/s)^2 in (0, 1.0), not raw Newtons", ct)
			}
		}
	}
	if !foundCT {
		t.Fatal("PX4 export missing CA_ROTOR0_CT")
	}

	// 3. ArduPlane 4.2+ parameters must be present.
	apRaw, err := ExportArduPilot(in)
	if err != nil {
		t.Fatalf("ExportArduPilot: %v", err)
	}
	apTxt := string(apRaw)
	for _, key := range []string{
		"RLL_RATE_P,", "RLL_RATE_I,", "RLL_RATE_D,", "RLL_RATE_FF,",
		"PTCH_RATE_P,", "PTCH_RATE_I,", "PTCH_RATE_D,", "PTCH_RATE_FF,",
		"AIRSPEED_CRUISE,", "AIRSPEED_MIN,", "AIRSPEED_MAX,",
		"TECS_CRUISE_THR,", "TECS_CLMB_MAX,", "TECS_SINK_MIN,", "TECS_SINK_MAX,",
	} {
		if !strings.Contains(apTxt, key) {
			t.Errorf("ArduPilot export missing ArduPlane 4.2+ param %q", key)
		}
	}
}

func TestControlTopologyMixingElevonVTailCanard(t *testing.T) {
	evalgate.Reset()
	t.Cleanup(evalgate.Reset)

	mkBase := func(name string, wings []model.WingSpec) *model.AircraftModel {
		return &model.AircraftModel{
			Meta: model.AircraftMetadata{Name: name, Classification: "uav"},
			Ref:  model.ReferenceGeom{SRef: 0.45, BRef: 1.8, CRef: 0.25, MRCCAD: math3d.Vec3{X: 0.4}},
			Geometry: model.GeometryTree{
				Wings: wings,
			},
			MassItems: []model.MassItem{{ID: "all", Category: "structure", MassKg: 2.5, CGCAD: math3d.Vec3{X: 0.38}}},
			Propulsion: []model.PropulsionSpec{{
				ID: "m1", Type: "electric", Count: 1, MaxThrustN: 25.0, PowerW: 400.0, PropDiamM: 0.30,
			}},
		}
	}

	mainWing := model.WingSpec{
		ID: "main", Role: "main_wing", Symmetric: true,
		Sections: []model.WingSection{
			{SpanY: 0, Chord: 0.30, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
			{SpanY: 0.9, Chord: 0.20, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
		},
	}

	// 1. Flying wing (elevons).
	fwModel := mkBase("FlyingWing", []model.WingSpec{mainWing})
	fwModel.Geometry.Controls = []model.ControlSurfaceSpec{{
		ID: "elevon_l", ParentID: "main", Type: "elevon", Slot: model.SlotLeftElevon,
		EtaIn: 0.3, EtaOut: 0.9, HingeFracIn: 0.75, HingeFracOut: 0.75,
	}}
	fwIn, err := BuildExportInputFromModel(fwModel, nil, nil)
	if err != nil {
		t.Fatalf("BuildExportInputFromModel(FlyingWing): %v", err)
	}
	if fwIn.Topology != TopologyFlyingWing {
		t.Fatalf("expected TopologyFlyingWing, got %q", fwIn.Topology)
	}
	px4FW, err := ExportPX4(fwIn)
	if err != nil || !strings.Contains(string(px4FW), "CA_SV_CS0_TYPE 5") || !strings.Contains(string(px4FW), "CA_SV_CS1_TYPE 6") {
		t.Fatalf("PX4 flying wing missing elevon types 5/6: err=%v", err)
	}
	apFW, err := ExportArduPilot(fwIn)
	if err != nil || !strings.Contains(string(apFW), "SERVO1_FUNCTION,77") || !strings.Contains(string(apFW), "ELEVON_OUTPUT,1") {
		t.Fatalf("ArduPilot flying wing missing elevon mixing: err=%v", err)
	}
	jsbFW, err := ExportJSBSim(fwIn)
	if err != nil || !strings.Contains(string(jsbFW), "Elevon Mixing") {
		t.Fatalf("JSBSim flying wing missing Elevon Mixing channel: err=%v", err)
	}

	// 2. V-Tail (ruddervators).
	vtail := model.WingSpec{
		ID: "vtail", Role: "v_tail", Symmetric: true, OriginCAD: math3d.Vec3{X: 1.1},
		Sections: []model.WingSection{
			{SpanY: 0, Chord: 0.14, Dihedral: 35 * math.Pi / 180, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
			{SpanY: 0.35, Chord: 0.10, Dihedral: 35 * math.Pi / 180, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
		},
	}
	vtModel := mkBase("VTailUAV", []model.WingSpec{mainWing, vtail})
	vtIn, err := BuildExportInputFromModel(vtModel, nil, nil)
	if err != nil {
		t.Fatalf("BuildExportInputFromModel(VTail): %v", err)
	}
	if vtIn.Topology != TopologyVTail {
		t.Fatalf("expected TopologyVTail, got %q", vtIn.Topology)
	}
	px4VT, err := ExportPX4(vtIn)
	if err != nil || !strings.Contains(string(px4VT), "CA_SV_CS2_TYPE 11") || !strings.Contains(string(px4VT), "CA_SV_CS3_TYPE 12") {
		t.Fatalf("PX4 V-tail missing ruddervator types 11/12: err=%v", err)
	}
	apVT, err := ExportArduPilot(vtIn)
	if err != nil || !strings.Contains(string(apVT), "SERVO2_FUNCTION,79") || !strings.Contains(string(apVT), "VTAIL_OUTPUT,1") {
		t.Fatalf("ArduPilot V-tail missing ruddervator mixing: err=%v", err)
	}
	jsbVT, err := ExportJSBSim(vtIn)
	if err != nil || !strings.Contains(string(jsbVT), "V-Tail Ruddervator Mixing") {
		t.Fatalf("JSBSim V-tail missing V-Tail Ruddervator Mixing channel: err=%v", err)
	}

	// 3. Canard aircraft.
	canard := model.WingSpec{
		ID: "canard", Role: "canard", Symmetric: true, OriginCAD: math3d.Vec3{X: -0.4},
		Sections: []model.WingSection{
			{SpanY: 0, Chord: 0.12, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
			{SpanY: 0.35, Chord: 0.09, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
		},
	}
	canModel := mkBase("CanardUAV", []model.WingSpec{mainWing, canard})
	canModel.Geometry.Controls = []model.ControlSurfaceSpec{{
		ID: "canard_elev", ParentID: "canard", Type: "elevator", Slot: model.SlotCanard,
		EtaIn: 0.1, EtaOut: 0.9, HingeFracIn: 0.65, HingeFracOut: 0.65,
	}}
	canIn, err := BuildExportInputFromModel(canModel, nil, nil)
	if err != nil {
		t.Fatalf("BuildExportInputFromModel(Canard): %v", err)
	}
	if canIn.Topology != TopologyCanard {
		t.Fatalf("expected TopologyCanard, got %q", canIn.Topology)
	}
	apCan, err := ExportArduPilot(canIn)
	if err != nil || !strings.Contains(string(apCan), "SERVO2_REVERSED,1") {
		t.Fatalf("ArduPilot canard missing SERVO2_REVERSED,1: err=%v", err)
	}
	jsbCan, err := ExportJSBSim(canIn)
	if err != nil {
		t.Fatalf("ExportJSBSim(Canard): %v", err)
	}
	var parsed JSBSimConfig
	if err := xml.Unmarshal(jsbCan, &parsed); err != nil {
		t.Fatalf("JSBSim canard XML invalid: %v", err)
	}
	if !strings.Contains(string(jsbCan), "Canard Pitch Control") {
		t.Fatal("JSBSim canard missing Canard Pitch Control channel")
	}
}
