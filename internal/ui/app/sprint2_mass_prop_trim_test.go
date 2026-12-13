package app

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/aero/geombridge"
	"github.com/NullPunktsystems/Aperture/pkg/flight"
	flightbridge "github.com/NullPunktsystems/Aperture/pkg/flight/bridge"
	"github.com/NullPunktsystems/Aperture/pkg/geom/airfoil"
	"github.com/NullPunktsystems/Aperture/pkg/kinematics"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/prop"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestSprint2_TwinBoomUAV_MassAndElectricBEMTProp(t *testing.T) {
	// Strictly start from NewBlankAircraft (no f16/5thgen presets).
	m := kinematics.NewBlankAircraft("TwinBoom-UAV", "uav")
	m.Geometry.Fuselages = []model.FuselageSpec{
		{
			ID: "center_pod", Name: "Center Pod", Role: "fuselage",
			Sections: []model.FuselageSection{
				{StationX: 0.0, Width: 0.05, Height: 0.05},
				{StationX: 0.30, Width: 0.16, Height: 0.14},
				{StationX: 0.80, Width: 0.12, Height: 0.10},
				{StationX: 1.10, Width: 0.04, Height: 0.04},
			},
		},
		{
			ID: "boom_r", Name: "Right Boom", Role: "boom",
			OriginCAD: math3d.Vec3{X: 0.35, Y: 0.45, Z: 0.02},
			Sections: []model.FuselageSection{
				{StationX: 0.0, Width: 0.04, Height: 0.04},
				{StationX: 1.05, Width: 0.03, Height: 0.03},
			},
		},
		{
			ID: "boom_l", Name: "Left Boom", Role: "boom",
			OriginCAD: math3d.Vec3{X: 0.35, Y: -0.45, Z: 0.02},
			Sections: []model.FuselageSection{
				{StationX: 0.0, Width: 0.04, Height: 0.04},
				{StationX: 1.05, Width: 0.03, Height: 0.03},
			},
		},
	}
	m.Geometry.Wings = []model.WingSpec{
		{
			ID: "main_wing", Name: "Main Wing", Role: "main_wing", Symmetric: true,
			OriginCAD: math3d.Vec3{X: 0.35, Y: 0, Z: 0.06},
			Sections: []model.WingSection{
				{SpanY: 0.0, Chord: 0.32, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
				{SpanY: 1.1, Chord: 0.26, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
			},
		},
		{
			ID: "hstab", Name: "Horizontal Tail", Role: "hstab", Symmetric: true,
			OriginCAD:        math3d.Vec3{X: 1.30, Y: 0, Z: 0.08},
			ControlResponses: model.WingControlResponses{TrailingEdge: true, Pitch: 1.0},
			Sections: []model.WingSection{
				{SpanY: 0.0, Chord: 0.16, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
				{SpanY: 0.45, Chord: 0.14, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
			},
		},
	}
	RecomputeReferenceGeom(m)

	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	if err := ctrl.SetModel(m); err != nil {
		t.Fatalf("SetModel: %v", err)
	}
	// Add discrete MassItems via Controller API (battery + FC + payload).
	if !ctrl.AddMassItem("LiPo 6S Battery", "systems", 1.8, 0.0, math3d.Vec3{X: 0.48, Y: 0, Z: 0.0}) {
		t.Fatalf("AddMassItem(battery) failed")
	}
	if !ctrl.AddMassItem("Flight Controller", "systems", 0.4, 0.0, math3d.Vec3{X: 0.42, Y: 0, Z: 0.02}) {
		t.Fatalf("AddMassItem(fc) failed")
	}
	if !ctrl.AddMassItem("EO/IR Payload", "payload", 1.2, 0.0, math3d.Vec3{X: 0.35, Y: 0, Z: -0.02}) {
		t.Fatalf("AddMassItem(payload) failed")
	}
	// Select Electric + BEMT Prop via Propulsion Selector API.
	if !ctrl.SetPropulsionType("electric") {
		t.Fatalf("SetPropulsionType(electric) failed")
	}
	ctrl.SetAeroAltM(150.0)
	ctrl.SetAeroVelocityMS(22.0)
	ctrl.RefreshLivePhysics(context.Background())

	ctrl.mu.RLock()
	aeroBefore := ctrl.LiveAero
	propBefore := ctrl.LiveProp
	massBefore := ctrl.LiveMass
	ctrl.mu.RUnlock()

	if math.Abs(massBefore.MassKg-3.4) > 0.05 {
		t.Fatalf("expected discrete mass 3.4 kg, got %.3f", massBefore.MassKg)
	}
	// Verify Electric + BEMT Prop (NOT turbofan fallback).
	if !propBefore.IsElectric || propBefore.PropType != "electric" {
		t.Fatalf("expected electric propulsion state, got %+v", propBefore)
	}
	if strings.Contains(strings.ToLower(propBefore.ArchLabel), "turbofan") {
		t.Fatalf("unexpected turbofan fallback: %s", propBefore.ArchLabel)
	}
	if propBefore.NetThrustKN <= 0 || propBefore.ShaftPowerKW <= 0 || propBefore.BatteryVoltV <= 10.0 || propBefore.PropEff <= 0 {
		t.Fatalf("expected finite positive electric BEMT metrics, got thrust=%.4f kN power=%.3f kW V=%.1fV eff=%.3f",
			propBefore.NetThrustKN, propBefore.ShaftPowerKW, propBefore.BatteryVoltV, propBefore.PropEff)
	}

	// Shift battery forward by 0.20 m -> StaticMarginPct must increase measurably (> 2% MAC).
	snap := ctrl.Store.Snapshot()
	batt := snap.MassItems[0]
	batt.CGCAD.X -= 0.20
	if !ctrl.UpdateMassItem(0, batt) {
		t.Fatalf("UpdateMassItem(battery shift) failed")
	}
	ctrl.RefreshLivePhysics(context.Background())

	ctrl.mu.RLock()
	aeroAfter := ctrl.LiveAero
	ctrl.mu.RUnlock()

	deltaSM := aeroAfter.StaticMarginPct - aeroBefore.StaticMarginPct
	if deltaSM <= 2.0 {
		t.Fatalf("shifting battery forward did not increase StaticMarginPct by >2%% MAC: before=%.2f%% after=%.2f%% (delta=%.2f%%)",
			aeroBefore.StaticMarginPct, aeroAfter.StaticMarginPct, deltaSM)
	}
}

func TestSprint2_TaillessFlyingWing_ElevonTrim(t *testing.T) {
	m := kinematics.NewBlankAircraft("FlyingWing-Elevon", "uav")
	m.Geometry.Wings = []model.WingSpec{
		{
			ID: "reflex_wing", Name: "Swept Reflex Wing", Role: "main_wing", Symmetric: true,
			OriginCAD: math3d.Vec3{X: 0.0, Y: 0.0, Z: 0.0},
			ControlResponses: model.WingControlResponses{
				TrailingEdge: true,
				Pitch:        1.0,
				Roll:         1.0,
			},
			Sections: []model.WingSection{
				{
					SpanY: 0.0, Chord: 0.45, SweepRad: 24.0 * math.Pi / 180.0,
					Dihedral: 2.0 * math.Pi / 180.0, TwistRad: 0.0,
					Airfoil: model.AirfoilSpec{Type: "naca5", Code: "23112"},
				},
				{
					SpanY: 1.10, Chord: 0.22, SweepRad: 24.0 * math.Pi / 180.0,
					Dihedral: 2.0 * math.Pi / 180.0, TwistRad: -4.0 * math.Pi / 180.0,
					Airfoil: model.AirfoilSpec{Type: "naca5", Code: "23112"},
				},
			},
		},
	}
	m.MassItems = []model.MassItem{
		{
			ID: "fw_mass", Name: "Airframe+Battery", Category: "structure", MassKg: 3.0,
			CGCAD:       math3d.Vec3{X: 0.22, Y: 0, Z: 0},
			InertiaKgM2: math3d.Mat3{0.18, 0, 0, 0, 0.08, 0, 0, 0, 0.24},
		},
	}
	RecomputeReferenceGeom(m)
	m.Ref.MRCCAD = math3d.Vec3{X: 0.22, Y: 0, Z: 0}

	// 1. EffectiveControls must synthesize SlotLeftElevon & SlotRightElevon.
	ctrls := geombridge.EffectiveControls(m)
	var hasL, hasR bool
	for _, c := range ctrls {
		if c.Slot == model.SlotLeftElevon {
			hasL = true
		}
		if c.Slot == model.SlotRightElevon {
			hasR = true
		}
	}
	if !hasL || !hasR {
		t.Fatalf("expected synthesized SlotLeftElevon and SlotRightElevon, got %+v", ctrls)
	}

	// 2. VLM must produce nonzero CmDelta for both elevon slots.
	flow := geombridge.FlowCondition{Mach: 0.07, AltitudeM: 150.0, AlphaRad: 4.0 * math.Pi / 180.0}
	rep, err := geombridge.EvaluateAircraftAero(context.Background(), m, flow)
	if err != nil {
		t.Fatalf("EvaluateAircraftAero: %v", err)
	}
	cmL := rep.L2.Derivs.CmDelta[model.SlotLeftElevon]
	cmR := rep.L2.Derivs.CmDelta[model.SlotRightElevon]
	if math.Abs(cmL) < 1e-3 || math.Abs(cmR) < 1e-3 {
		t.Fatalf("expected nonzero elevon CmDelta, got left=%.5f right=%.5f", cmL, cmR)
	}

	// 3. Static Cm=0 trim must converge with finite AlphaDeg and ControlDeflDeg.
	trimStatic, err := geombridge.SolveStaticTrim(context.Background(), m, flow)
	if err != nil {
		t.Fatalf("SolveStaticTrim: %v", err)
	}
	if !trimStatic.Converged {
		t.Fatalf("expected static elevon trim to converge, got %+v", trimStatic)
	}
	assertFinite(t, "TrimAlphaDeg", trimStatic.AlphaDeg)
	assertFinite(t, "TrimDeflDeg", trimStatic.ControlDeflDeg)

	// 4. 6-DOF flight.SolveTrim must converge with finite elevon deflections.
	adb, err := flightbridge.BuildAeroDBForModel(m)
	if err != nil {
		t.Fatalf("BuildAeroDBForModel: %v", err)
	}
	ca, err := flightbridge.NewCoupledAircraft(m, adb, uavThrustDeck{maxThrustN: 25.0}, nil)
	if err != nil {
		t.Fatalf("NewCoupledAircraft: %v", err)
	}
	ca.Sim.Flags.FlatEarth = true
	ca.Sim.Flags.DisableEarthRotation = true
	trim6, err := flight.SolveTrim(ca.Sim, flight.TrimRequest{
		Mode: flight.TrimLevelCruise,
		TAS:  24.0,
		AltM: 150.0,
	})
	if err != nil {
		t.Fatalf("flight.SolveTrim: %v", err)
	}
	if !trim6.Diagnostics.Converged {
		t.Fatalf("expected 6-DOF elevon SolveTrim to converge, diag=%+v", trim6.Diagnostics)
	}
	dL := trim6.Input.Controls[model.SlotLeftElevon]
	dR := trim6.Input.Controls[model.SlotRightElevon]
	assertFinite(t, "SlotLeftElevon", dL)
	assertFinite(t, "SlotRightElevon", dR)
	if math.Abs(dL) < 1e-5 && math.Abs(dR) < 1e-5 {
		t.Fatalf("expected nonzero 6-DOF elevon trim deflections, got left=%.6f right=%.6f", dL, dR)
	}
}

func TestSprint2_SeligDat_InlinePortability(t *testing.T) {
	ref, err := airfoil.FromSpec(model.AirfoilSpec{Type: "naca4", Code: "2412"}, 33)
	if err != nil {
		t.Fatalf("FromSpec(2412): %v", err)
	}
	var b strings.Builder
	b.WriteString("PORTABLE-SELIG-2412\n")
	for i := len(ref.Upper) - 1; i >= 0; i-- {
		b.WriteString(strconv.FormatFloat(ref.Upper[i].X, 'f', 6, 64))
		b.WriteByte(' ')
		b.WriteString(strconv.FormatFloat(ref.Upper[i].Y, 'f', 6, 64))
		b.WriteByte('\n')
	}
	for i := 1; i < len(ref.Lower); i++ {
		b.WriteString(strconv.FormatFloat(ref.Lower[i].X, 'f', 6, 64))
		b.WriteByte(' ')
		b.WriteString(strconv.FormatFloat(ref.Lower[i].Y, 'f', 6, 64))
		b.WriteByte('\n')
	}

	tmpPath := filepath.Join(t.TempDir(), "portable_selig.dat")
	if err := os.WriteFile(tmpPath, []byte(b.String()), 0o600); err != nil {
		t.Fatalf("write temp .dat: %v", err)
	}

	spec, err := airfoil.ImportSeligDatFromPath(tmpPath)
	if err != nil {
		t.Fatalf("ImportSeligDatFromPath: %v", err)
	}
	if !strings.Contains(spec.FileRef, "\n") {
		t.Fatalf("expected embedded multi-line inline .dat data in FileRef, got %q", spec.FileRef)
	}

	// Delete the source file on disk -> airfoil.FromSpec must still succeed cleanly!
	if err := os.Remove(tmpPath); err != nil {
		t.Fatalf("remove temp .dat: %v", err)
	}
	sec, err := airfoil.FromSpec(spec, 41)
	if err != nil {
		t.Fatalf("airfoil.FromSpec after deleting source .dat failed: %v", err)
	}
	if len(sec.Upper) < 20 || math.Abs(sec.ThicknessRatio-0.12) > 0.015 {
		t.Fatalf("unexpected inline selig airfoil: upper=%d tc=%.4f", len(sec.Upper), sec.ThicknessRatio)
	}
}

type uavThrustDeck struct {
	maxThrustN float64
}

func (d uavThrustDeck) Evaluate(q *prop.PropQuery, out *prop.PropState) error {
	pla := math.Max(0, math.Min(1.0, q.PLA))
	out.NetThrustN = d.maxThrustN * pla
	out.GrossThrustN = out.NetThrustN
	out.ForceBody = math3d.Vec3{X: out.NetThrustN}
	out.MomentBody = math3d.Vec3{}
	out.FuelFlowKgS = 0
	return nil
}

func (d uavThrustDeck) Reset(*prop.PropQuery) error { return nil }
func (d uavThrustDeck) Clone() prop.PropulsionModel { return d }
