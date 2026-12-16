package geombridge

import (
	"context"
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/aero/l2"
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func buildFlyingWingModel() *model.AircraftModel {
	deg := math.Pi / 180.0
	return &model.AircraftModel{
		Meta: model.AircraftMetadata{ID: "fw-elevon", Name: "Flying Wing", Classification: "uav"},
		Ref: model.ReferenceGeom{
			SRef:   1.20,
			BRef:   2.40,
			CRef:   0.50,
			MRCCAD: math3d.Vec3{X: 0.22, Y: 0, Z: 0},
		},
		Geometry: model.GeometryTree{
			Wings: []model.WingSpec{
				{
					ID:        "main_wing",
					Name:      "Main Wing",
					Role:      "main_wing",
					Symmetric: true,
					OriginCAD: math3d.Vec3{X: 0, Y: 0, Z: 0},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 0.65, SweepRad: 24 * deg, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
						{SpanY: 1.2, Chord: 0.35, SweepRad: 24 * deg, TwistRad: -3 * deg, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0010"}},
					},
				},
			},
			Controls: []model.ControlSurfaceSpec{
				{ID: "elevon_l", ParentID: "main_wing", Type: "elevon", Slot: model.SlotLeftElevon, EtaIn: 0.20, EtaOut: 0.90, HingeFracIn: 0.72, HingeFracOut: 0.72, MinDeflRad: -0.52, MaxDeflRad: 0.52, Symmetric: false},
				{ID: "elevon_r", ParentID: "main_wing", Type: "elevon", Slot: model.SlotRightElevon, EtaIn: 0.20, EtaOut: 0.90, HingeFracIn: 0.72, HingeFracOut: 0.72, MinDeflRad: -0.52, MaxDeflRad: 0.52, Symmetric: false},
				{ID: "split_rudder", ParentID: "main_wing", Type: "split_rudder", Slot: model.SlotLeftSpoiler, EtaIn: 0.75, EtaOut: 0.96, HingeFracIn: 0.75, HingeFracOut: 0.75, MinDeflRad: 0, MaxDeflRad: 0.78, Symmetric: true},
			},
		},
	}
}

func buildVTailRuddervatorModel() *model.AircraftModel {
	deg := math.Pi / 180.0
	return &model.AircraftModel{
		Meta: model.AircraftMetadata{ID: "vtail-rv", Name: "V-Tail UAV", Classification: "uav"},
		Ref: model.ReferenceGeom{
			SRef:   2.40,
			BRef:   4.00,
			CRef:   0.60,
			MRCCAD: math3d.Vec3{X: 0.85, Y: 0, Z: 0},
		},
		Geometry: model.GeometryTree{
			Wings: []model.WingSpec{
				{
					ID:        "main_wing",
					Role:      "main_wing",
					Symmetric: true,
					OriginCAD: math3d.Vec3{X: 0.70, Y: 0, Z: 0},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 0.65, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
						{SpanY: 2.0, Chord: 0.55, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
					},
				},
				{
					ID:        "vtail",
					Role:      "vtail",
					Symmetric: true,
					OriginCAD: math3d.Vec3{X: 2.60, Y: 0, Z: 0.05},
					ControlResponses: model.WingControlResponses{
						TrailingEdge: true,
						Pitch:        1.0,
						Yaw:          1.0,
					},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 0.42, Dihedral: 38 * deg, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0010"}},
						{SpanY: 0.85, Chord: 0.28, Dihedral: 38 * deg, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0010"}},
					},
				},
			},
		},
	}
}

func TestWave2_ElevonRuddervatorSplitRudderCrowMixing(t *testing.T) {
	ctx := context.Background()
	deg := math.Pi / 180.0

	// 1. Flying wing elevons: pure pitch vs pure roll mixing (#82).
	fw := buildFlyingWingModel()
	wings, _, err := BuildEvaluatedGeometry(fw)
	if err != nil {
		t.Fatalf("BuildEvaluatedGeometry(fw): %v", err)
	}
	gmVLM := mesh.BuildVLMMesh(wings, mesh.VLMConfig{
		NChord: 4, NSpanPerSeg: 8, CosineChord: true, Controls: EffectiveControls(fw),
	})
	aeroVLM := ConvertVLMMesh(fw, gmVLM)
	mixCfg := l2.DetectControlMixConfig(aeroVLM)
	if !mixCfg.HasElevons {
		t.Fatalf("expected HasElevons=true on flying wing")
	}

	solBase, err := l2.Solve(ctx, aeroVLM, l2.Config{Mach: 0.15, Alpha: 4 * deg, ComputeDerivs: true})
	if err != nil {
		t.Fatalf("l2.Solve(base): %v", err)
	}
	mixed := l2.ComputeMixedControlDerivatives(solBase, aeroVLM)
	if !mixed.HasElevons || mixed.ElevonCmPitch >= -0.05 || mixed.ElevonClRoll >= -0.02 {
		t.Fatalf("expected strong negative ElevonCmPitch and ElevonClRoll, got %+v", mixed)
	}

	// Pure pitch command: symmetric TE down -> negative dCm, near-zero roll.
	ctrlsPitch := l2.MixControls(mixCfg, l2.ControlMixCommand{PitchRad: 10 * deg})
	solPitch, err := l2.Solve(ctx, aeroVLM, l2.Config{Mach: 0.15, Alpha: 4 * deg, Controls: ctrlsPitch})
	if err != nil {
		t.Fatalf("l2.Solve(pitch): %v", err)
	}
	if !(solPitch.Cm < solBase.Cm-0.01 && math.Abs(solPitch.Cl) < 1e-3) {
		t.Fatalf("elevon pitch failed: base(Cm=%.4f,Cl=%.4f) pitch(Cm=%.4f,Cl=%.4f)", solBase.Cm, solBase.Cl, solPitch.Cm, solPitch.Cl)
	}

	// Pure roll command: differential elevons -> negative Cl (right TE down rolls left), near-zero dCm.
	ctrlsRoll := l2.MixControls(mixCfg, l2.ControlMixCommand{RollRad: 10 * deg})
	solRoll, err := l2.Solve(ctx, aeroVLM, l2.Config{Mach: 0.15, Alpha: 4 * deg, Controls: ctrlsRoll})
	if err != nil {
		t.Fatalf("l2.Solve(roll): %v", err)
	}
	if !(solRoll.Cl < -0.01 && math.Abs(solRoll.Cm-solBase.Cm) < 5e-3) {
		t.Fatalf("elevon roll failed: base(Cm=%.4f) roll(Cm=%.4f,Cl=%.4f)", solBase.Cm, solRoll.Cm, solRoll.Cl)
	}

	// Split drag-rudder: yaw command produces positive deltaCD and negative deltaCn.
	ctrlsSplit := l2.MixControls(l2.ControlMixConfig{HasSplitRudder: true}, l2.ControlMixCommand{YawRad: 25 * deg})
	if ctrlsSplit[model.SlotLeftSpoiler] <= 0 || ctrlsSplit[model.SlotRightSpoiler] != 0 {
		t.Fatalf("expected left split rudder deployed for +YawRad, got L=%.3f R=%.3f", ctrlsSplit[model.SlotLeftSpoiler], ctrlsSplit[model.SlotRightSpoiler])
	}
	// Verify VLM mesh has split rudder panels on outer wing when tagged separately.
	fwSplit := buildFlyingWingModel()
	fwSplit.Geometry.Controls = []model.ControlSurfaceSpec{
		{ID: "split_r", ParentID: "main_wing", Type: "split_rudder", Slot: model.SlotLeftSpoiler, EtaIn: 0.70, EtaOut: 0.96, HingeFracIn: 0.75, HingeFracOut: 0.75, Symmetric: true},
	}
	wS, _, _ := BuildEvaluatedGeometry(fwSplit)
	vlmSplit := ConvertVLMMesh(fwSplit, mesh.BuildVLMMesh(wS, mesh.VLMConfig{NChord: 4, NSpanPerSeg: 8, CosineChord: true, Controls: EffectiveControls(fwSplit)}))
	dCD, dCn, _, _ := l2.SplitRudderAndCrowDeltas(vlmSplit, ctrlsSplit, 0)
	if !(dCD > 0 && dCn < 0) {
		t.Fatalf("expected split drag-rudder dCD > 0 and dCn < 0, got dCD=%.5f dCn=%.5f", dCD, dCn)
	}

	// 2. V-tail ruddervators: pitch + yaw mixing (#82).
	vt := buildVTailRuddervatorModel()
	wVT, _, err := BuildEvaluatedGeometry(vt)
	if err != nil {
		t.Fatalf("BuildEvaluatedGeometry(vtail): %v", err)
	}
	vlmVT := ConvertVLMMesh(vt, mesh.BuildVLMMesh(wVT, mesh.VLMConfig{
		NChord: 4, NSpanPerSeg: 8, CosineChord: true, Controls: EffectiveControls(vt),
	}))
	vtCfg := l2.DetectControlMixConfig(vlmVT)
	if !vtCfg.HasRuddervators {
		t.Fatalf("expected HasRuddervators=true on V-tail with Pitch+Yaw ControlResponses")
	}
	solVT, err := l2.Solve(ctx, vlmVT, l2.Config{Mach: 0.15, Alpha: 4 * deg, ComputeDerivs: true})
	if err != nil {
		t.Fatalf("l2.Solve(vtail): %v", err)
	}
	vtMixed := l2.ComputeMixedControlDerivatives(solVT, vlmVT)
	if !vtMixed.HasRuddervators || vtMixed.RuddervatorCmPitch >= -0.05 || math.Abs(vtMixed.RuddervatorCnYaw) < 1e-3 {
		t.Fatalf("expected active ruddervator pitch+yaw authority, got %+v", vtMixed)
	}
}

func TestWave2_Coupled1gTrimC172AndFlyingWing(t *testing.T) {
	ctx := context.Background()
	c172, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}
	res, err := SolveCoupled1gTrim(ctx, c172, CoupledTrimRequest{
		MassKg:      1111.0,
		AltitudeM:   1500.0,
		AirspeedMS:  60.0,
		LoadFactorG: 1.0,
	})
	if err != nil {
		t.Fatalf("SolveCoupled1gTrim(C172): %v", err)
	}
	t.Logf("C172 1g Coupled Trim: V=%.1f m/s, alpha=%.2f deg, de=%.2f deg, CL=%.4f (tgt %.4f), Cm=%.5f, dCD_trim=%.5f, L/D=%.2f",
		res.AirspeedMS, res.AlphaDeg, res.ControlDeflDeg, res.CLTrim, res.CLTarget, res.CmResidual, res.TrimDragDeltaCD, res.LDTrim)
	if !res.Converged {
		t.Fatalf("expected C172 1g coupled trim to converge, got %+v", res)
	}
	if math.Abs(res.LiftResidualN)/res.WeightN > 0.01 {
		t.Fatalf("expected L=W within 1%%, got residual=%.2f N on W=%.2f N", res.LiftResidualN, res.WeightN)
	}
	if math.Abs(res.CmResidual) > 5e-3 {
		t.Fatalf("expected |Cm| < 5e-3, got %.5f", res.CmResidual)
	}
	if res.RequiredThrustN <= 0 || res.LDTrim < 5.0 {
		t.Fatalf("unexpected thrust/L/D: T=%.1f N, L/D=%.2f", res.RequiredThrustN, res.LDTrim)
	}

	// Auto best-L/D speed 1g trim (AirspeedMS == 0 && Mach == 0).
	autoRes, err := SolveCoupled1gTrim(ctx, c172, CoupledTrimRequest{
		MassKg:    1111.0,
		AltitudeM: 1500.0,
	})
	if err != nil || !autoRes.Converged || autoRes.AirspeedMS < 25.0 {
		t.Fatalf("auto-speed 1g trim failed: res=%+v err=%v", autoRes, err)
	}

	// Elevon flying wing coupled 1g trim.
	fw := buildFlyingWingModel()
	fwRes, err := SolveCoupled1gTrim(ctx, fw, CoupledTrimRequest{
		MassKg:     12.0,
		AltitudeM:  500.0,
		AirspeedMS: 28.0,
	})
	if err != nil || !fwRes.Converged || fwRes.ControlName != "Elevons" {
		t.Fatalf("flying-wing coupled 1g trim failed: res=%+v err=%v", fwRes, err)
	}
}

func TestWave2_PolarStabilityStallOnsetAndHingeTorques(t *testing.T) {
	ctx := context.Background()
	c172, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}
	sweep, err := RunAeroPolarSweep(ctx, c172, AeroSweepConfig{
		Mach:      0.18,
		AltitudeM: 1500.0,
		AlphasDeg: []float64{-4, 0, 4, 8, 12, 16, 20},
		VneMS:     81.0,
	})
	if err != nil {
		t.Fatalf("RunAeroPolarSweep(C172): %v", err)
	}
	if sweep.Mode != "vlm" || len(sweep.Points) != 7 {
		t.Fatalf("unexpected sweep mode/len: mode=%q len=%d", sweep.Mode, len(sweep.Points))
	}
	// #95 Cm vs alpha decreases with alpha for statically stable C172.
	if !(sweep.Points[2].Cm < sweep.Points[0].Cm) {
		t.Fatalf("expected Cm(4 deg) < Cm(-4 deg) for statically stable C172, got %.4f vs %.4f", sweep.Points[2].Cm, sweep.Points[0].Cm)
	}
	// #96 AVL Stability & Control Derivatives matrix.
	st := sweep.Stability
	if !(st.CLAlpha > 3.5 && st.CmAlpha < -0.1 && st.StaticMarginPct > 2.0 && st.Clp < -0.2 && st.Cmq < -1.0 && len(st.Controls) >= 3) {
		t.Fatalf("unexpected C172 StabilityMatrix: %+v", st)
	}
	// #97 Viscous Cl_max(Re) stall onset envelope.
	if !(sweep.Stall.AlphaStallDeg >= 8.0 && sweep.Stall.AlphaStallDeg <= 20.0 && sweep.Stall.CLMax > 0.8 && len(sweep.Stall.LocalRe) > 0) {
		t.Fatalf("unexpected StallOnsetEnvelope: %+v", sweep.Stall)
	}
	// #114 Hinge-moment servo torque at V_NE.
	if len(sweep.HingeTorques) == 0 {
		t.Fatalf("expected non-empty HingeTorques on C172")
	}
	hasPositiveTorque := false
	for _, ht := range sweep.HingeTorques {
		if !finiteFloat(ht.TorqueNm) || !finiteFloat(ht.TorqueKgCm) {
			t.Fatalf("non-finite hinge torque: %+v", ht)
		}
		if ht.TorqueNm > 0 && ht.TorqueKgCm > 0 && math.Abs(ht.RecommendedKgCm-1.5*ht.TorqueKgCm) < 1e-6 {
			hasPositiveTorque = true
		}
	}
	if !hasPositiveTorque {
		t.Fatalf("expected at least one control surface with positive hinge torque at V_NE, got %+v", sweep.HingeTorques)
	}
}

func TestWave2_RocketFrontCapAndPolarSweep(t *testing.T) {
	deg := math.Pi / 180.0
	rocket := &model.AircraftModel{
		Meta: model.AircraftMetadata{ID: "rkt-cap", Name: "Sounding Rocket", Classification: "rocket"},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{
				{
					ID:           "body",
					Name:         "Airframe",
					Role:         "fuselage",
					FrontCapType: model.FuselageCapOgive,
					FrontCapLenM: 0.45,
					RearCapType:  model.FuselageCapFlat,
					Sections: []model.FuselageSection{
						{StationX: 0.45, Width: 0.12, Height: 0.12, Shape: "circle"},
						{StationX: 1.80, Width: 0.12, Height: 0.12, Shape: "circle"},
					},
				},
			},
			Wings: []model.WingSpec{
				{
					ID:          "fins",
					Role:        "fin",
					RadialCount: 4,
					OriginCAD:   math3d.Vec3{X: 1.50, Y: 0, Z: 0},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 0.22, SweepRad: 35 * deg, Airfoil: model.AirfoilSpec{Type: "biconvex", ThickMax: 0.06}},
						{SpanY: 0.14, Chord: 0.08, SweepRad: 35 * deg, Airfoil: model.AirfoilSpec{Type: "biconvex", ThickMax: 0.06}},
					},
				},
			},
		},
		MassItems: []model.MassItem{
			{ID: "struct", Name: "Structure", Category: "structure", MassKg: 4.5, CGCAD: math3d.Vec3{X: 0.95, Y: 0, Z: 0}},
		},
	}

	res, ok := EvaluateRocketBarrowman(rocket, 0.5, 500.0)
	if !ok || res == nil {
		t.Fatalf("EvaluateRocketBarrowman failed")
	}
	// FrontCapLenM=0.45 ogive nose extends from X=0 to X=0.45 -> XCPNose ~= 0.466 * 0.45 = 0.21m.
	if !(res.XCPNose > 0.10 && res.XCPNose < 0.35 && res.CNAlphaTotal > 6.0 && res.StaticMarginWetCal > 1.0) {
		t.Fatalf("unexpected Barrowman FrontCap result: %+v", res)
	}

	sweep, ok := EvaluateRocketPolarSweep(rocket, 500.0, []float64{0, 4, 8, 12}, []float64{0.4, 0.9, 1.5, 2.5})
	if !ok || sweep == nil || len(sweep.AlphaCurve) != 4 || len(sweep.MachCurve) != 4 {
		t.Fatalf("EvaluateRocketPolarSweep failed: %+v", sweep)
	}
	if !(sweep.AlphaCurve[3].CN > sweep.AlphaCurve[1].CN && sweep.AlphaCurve[1].CN > 0) {
		t.Fatalf("expected CN(alpha) increasing with alpha, got %+v", sweep.AlphaCurve)
	}
	// Supersonic X_CP shifts aft relative to subsonic X_CP and supersonic wave drag increases.
	if !(sweep.MachCurve[2].XCPM > sweep.MachCurve[0].XCPM && sweep.MachCurve[2].CDWave > sweep.MachCurve[0].CDWave) {
		t.Fatalf("expected supersonic X_CP aft shift and wave drag rise, got M0.4=%+v M1.5=%+v", sweep.MachCurve[0], sweep.MachCurve[2])
	}
}

func TestWave2_ActiveWingAirfoilLabAndCapBaseMultiBodyDrag(t *testing.T) {
	ctx := context.Background()
	c172, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}
	// #100 Active wing root/tip L1 Airfoil Lab.
	lab, err := RunActiveWingAirfoilLab(ctx, c172, -1, 0.18, 2.5e6, []float64{-2, 0, 4, 8, 12})
	if err != nil || lab == nil || lab.RootPolar == nil || lab.TipPolar == nil {
		t.Fatalf("RunActiveWingAirfoilLab failed: lab=%+v err=%v", lab, err)
	}
	if !(lab.RootPolar.ClMax > 0.8 && lab.RootPolar.CdMin > 0.002 && lab.TipPolar.ClMax > 0.8) {
		t.Fatalf("unexpected Airfoil Lab polar metrics: root=%+v tip=%+v", lab.RootPolar, lab.TipPolar)
	}

	// #101 Base drag on Flat/Open caps + multi-body supersonic wave drag across twin booms.
	baseM, _ := c172.Clone()
	flatM, _ := c172.Clone()
	flatM.Geometry.Fuselages[0].RearCapType = model.FuselageCapFlat
	flatM.Geometry.Fuselages[0].Sections[len(flatM.Geometry.Fuselages[0].Sections)-1].Width = 0.8
	flatM.Geometry.Fuselages[0].Sections[len(flatM.Geometry.Fuselages[0].Sections)-1].Height = 0.8

	repPoint, err := EvaluateAircraftAero(ctx, baseM, FlowCondition{Mach: 0.25, AltitudeM: 1000, AlphaRad: 0.05})
	if err != nil {
		t.Fatalf("EvaluateAircraftAero(base): %v", err)
	}
	repFlat, err := EvaluateAircraftAero(ctx, flatM, FlowCondition{Mach: 0.25, AltitudeM: 1000, AlphaRad: 0.05})
	if err != nil {
		t.Fatalf("EvaluateAircraftAero(flat): %v", err)
	}
	if !(repFlat.CDBase > 0.001 && repFlat.CD > repPoint.CD) {
		t.Fatalf("expected flat rear cap base drag > 0 and CD_flat > CD_point, got CDBase=%.5f CD_flat=%.5f CD_point=%.5f",
			repFlat.CDBase, repFlat.CD, repPoint.CD)
	}

	// Multi-body supersonic wave drag with twin booms > single fuselage alone.
	singleFuses, _, err := BuildEvaluatedGeometry(baseM)
	_ = singleFuses
	_, fuses1, err := BuildEvaluatedGeometry(baseM)
	if err != nil {
		t.Fatalf("BuildEvaluatedGeometry(single): %v", err)
	}
	twinM, _ := baseM.Clone()
	twinM.Geometry.Fuselages = append(twinM.Geometry.Fuselages, model.FuselageSpec{
		ID:        "boom",
		Role:      "boom",
		Symmetric: true,
		OriginCAD: math3d.Vec3{X: 1.5, Y: 2.2, Z: 0.0},
		Sections: []model.FuselageSection{
			{StationX: 0.0, Width: 0.05, Height: 0.05, Shape: "point"},
			{StationX: 2.5, Width: 0.65, Height: 0.65, Shape: "circle"},
			{StationX: 5.5, Width: 0.05, Height: 0.05, Shape: "point"},
		},
	})
	_, fusesTwin, err := BuildEvaluatedGeometry(twinM)
	if err != nil {
		t.Fatalf("BuildEvaluatedGeometry(twin): %v", err)
	}
	cdw1 := ComputeMultiBodyWaveDrag(fuses1, baseM.Ref.SRef, 1.6)
	cdwTwin := ComputeMultiBodyWaveDrag(fusesTwin, twinM.Ref.SRef, 1.6)
	if !(cdwTwin > cdw1 && cdw1 > 0) {
		t.Fatalf("expected multi-body twin-boom supersonic wave drag > single body, got twin=%.6f single=%.6f", cdwTwin, cdw1)
	}
}
