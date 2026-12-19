package panels

import (
	"context"
	"errors"
	"fmt"
	"math"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/cad"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/dfm"
	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/kinematics"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func (p *TutorialsPanel) currentOrBlankModel(name, classification string) (*model.AircraftModel, error) {
	if p.ctrl != nil {
		if m, _ := p.ctrl.ModelAndHardwareSnapshot(); m != nil {
			return m.Clone()
		}
	}
	p.asyncMu.Lock()
	lm := p.localModel
	p.asyncMu.Unlock()
	if lm != nil {
		return lm.Clone()
	}
	m := kinematics.NewBlankAircraft(name, classification)
	_ = m.Finalize()
	return m, nil
}

func (p *TutorialsPanel) setLocalAero(st app.LiveAeroState) {
	p.asyncMu.Lock()
	p.localAero = st
	p.asyncMu.Unlock()
}

func (p *TutorialsPanel) commitModel(m *model.AircraftModel, refreshPhysics bool) error {
	if m == nil {
		return errors.New("tutorials: nil model")
	}
	app.RecomputeReferenceGeom(m)
	if err := m.Finalize(); err != nil {
		return err
	}
	if p.ctrl != nil && p.ctrl.Store != nil {
		var prevSnap *model.AircraftModel
		if cur, _ := p.ctrl.ModelAndHardwareSnapshot(); cur != nil {
			prevSnap, _ = cur.Clone()
		}
		nextSnap, err := m.Clone()
		if err != nil {
			return err
		}
		p.asyncMu.Lock()
		activeScenario := p.ActiveScenario
		stepIndex := p.StepIndex
		p.asyncMu.Unlock()
		cmd := &model.FuncCommand{
			CmdID: fmt.Sprintf("tutorial-step-%s-%d", activeScenario, stepIndex),
			Desc:  "Guided Walkthrough: " + m.Meta.Name,
			Paths: []string{"meta", "ref", "geometry", "propulsion", "mass_items", "structure", "fcs"},
			DoFn: func(dst *model.AircraftModel) error {
				cloned, cErr := nextSnap.Clone()
				if cErr != nil {
					return cErr
				}
				*dst = *cloned
				app.RecomputeReferenceGeom(dst)
				return nil
			},
			UndoFn: func(dst *model.AircraftModel) error {
				if prevSnap == nil {
					return nil
				}
				cloned, cErr := prevSnap.Clone()
				if cErr != nil {
					return cErr
				}
				*dst = *cloned
				app.RecomputeReferenceGeom(dst)
				return nil
			},
		}
		isBlankCanvas := len(m.Geometry.Wings) == 0 && len(m.Geometry.Fuselages) == 0 && len(m.Propulsion) == 0
		if isBlankCanvas {
			if err := p.ctrl.CommitCombinedEditInteractive(cmd, cmd.Desc, func(hl *hardware.HardwareLayout) bool {
				if hl == nil || len(hl.Items) == 0 {
					return false
				}
				hl.Items = nil
				return true
			}); err != nil {
				return err
			}
		} else {
			if err := p.ctrl.CommitEditInteractive(cmd); err != nil {
				return err
			}
		}
		if refreshPhysics {
			p.ctrl.RefreshLivePhysics(context.Background())
		}
		return nil
	}
	p.asyncMu.Lock()
	p.localModel = m
	p.asyncMu.Unlock()
	return nil
}

func buildWalkthroughScenarios() []WalkthroughScenario {
	return []WalkthroughScenario{
		buildUAV2MScenario(),
		buildFlyingWingScenario(),
		buildSoundingRocketScenario(),
	}
}

func buildUAV2MScenario() WalkthroughScenario {
	return WalkthroughScenario{
		ID:      WalkthroughUAV2M,
		Title:   "2 m UAV",
		Summary: "Build, stabilize, and verify a 2 m electric fixed-wing UAV from a blank canvas.",
		Steps: []WalkthroughStep{
			{
				ID:          "uav_blank",
				Title:       "Blank Canvas",
				Instruction: "Start from an empty UAV airframe workspace.",
				Predicate: func(s ModelSnapshot) bool {
					return s.CanvasInitialized && s.WingCount == 0 && s.FuselageCount == 0
				},
				Apply: func(p *TutorialsPanel) error {
					m := kinematics.NewBlankAircraft("Explorer-2M UAV", "uav")
					p.setLocalAero(app.LiveAeroState{})
					return p.commitModel(m, false)
				},
			},
			{
				ID:          "uav_wing",
				Title:       "Main Wing Span and Airfoil",
				Instruction: "Add a 2.0 m main wing with a cambered NACA 2412 airfoil.",
				Predicate: func(s ModelSnapshot) bool {
					return s.HasMainWing && s.MainWingSpanM >= 1.6 && s.MainWingSpanM <= 2.5 && s.MainWingHasAirfoil
				},
				Apply: func(p *TutorialsPanel) error {
					m, err := p.currentOrBlankModel("Explorer-2M UAV", "uav")
					if err != nil {
						return err
					}
					m.Geometry.Wings = []model.WingSpec{
						{
							ID:        "main_wing",
							Name:      "Main Wing 2m",
							Role:      "main_wing",
							Symmetric: true,
							OriginCAD: math3d.Vec3{X: 0.34, Y: 0, Z: 0.04},
							Incidence: 2.0 * math.Pi / 180.0,
							Sections: []model.WingSection{
								{SpanY: 0.0, Chord: 0.24, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
								{SpanY: 1.0, Chord: 0.18, SweepRad: 3.0 * math.Pi / 180.0, Dihedral: 2.0 * math.Pi / 180.0, TwistRad: -1.5 * math.Pi / 180.0, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
							},
						},
					}
					return p.commitModel(m, false)
				},
			},
			{
				ID:          "uav_fuselage_tail",
				Title:       "Fuselage and Tail",
				Instruction: "Add a streamlined UAV fuselage pod and aft horizontal and vertical stabilizers.",
				Predicate: func(s ModelSnapshot) bool {
					return s.HasMainWing && s.FuselageCount >= 1 && s.HasHorizontalTail && s.HasVerticalTail
				},
				Apply: func(p *TutorialsPanel) error {
					m, err := p.currentOrBlankModel("Explorer-2M UAV", "uav")
					if err != nil {
						return err
					}
					m.Geometry.Fuselages = []model.FuselageSpec{
						{
							ID:        "fuselage_pod",
							Name:      "UAV Fuselage Pod",
							Role:      "fuselage",
							OriginCAD: math3d.Vec3{X: 0, Y: 0, Z: 0},
							Sections: []model.FuselageSection{
								{StationX: 0.00, Width: 0.02, Height: 0.02, Shape: "ellipse"},
								{StationX: 0.18, Width: 0.13, Height: 0.14, Shape: "ellipse"},
								{StationX: 0.58, Width: 0.13, Height: 0.13, Shape: "ellipse"},
								{StationX: 1.22, Width: 0.05, Height: 0.05, Shape: "ellipse"},
							},
						},
					}
					var mainWing []model.WingSpec
					for _, w := range m.Geometry.Wings {
						if w.Role == "main_wing" {
							mainWing = append(mainWing, w)
						}
					}
					m.Geometry.Wings = append(mainWing,
						model.WingSpec{
							ID:        "hstab",
							Name:      "Horizontal Stabilizer",
							Role:      "hstab",
							Symmetric: true,
							OriginCAD: math3d.Vec3{X: 1.06, Y: 0, Z: 0.03},
							Incidence: -1.5 * math.Pi / 180.0,
							Sections: []model.WingSection{
								{SpanY: 0.0, Chord: 0.14, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0009"}},
								{SpanY: 0.28, Chord: 0.10, SweepRad: 4.0 * math.Pi / 180.0, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0009"}},
							},
						},
						model.WingSpec{
							ID:        "vstab",
							Name:      "Vertical Fin",
							Role:      "vstab",
							Symmetric: false,
							OriginCAD: math3d.Vec3{X: 1.04, Y: 0, Z: 0.03},
							Sections: []model.WingSection{
								{SpanY: 0.0, Chord: 0.16, Dihedral: 0.5 * math.Pi, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0009"}},
								{SpanY: 0.22, Chord: 0.10, SweepRad: 12.0 * math.Pi / 180.0, Dihedral: 0.5 * math.Pi, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0009"}},
							},
						},
					)
					return p.commitModel(m, false)
				},
			},
			{
				ID:          "uav_electric_prop",
				Title:       "Electric Propulsor and Battery",
				Instruction: "Configure a brushless electric tractor motor and 4S battery mass balance.",
				Predicate: func(s ModelSnapshot) bool {
					return s.HasElectricPropulsor && s.HasBatteryPack
				},
				Apply: func(p *TutorialsPanel) error {
					m, err := p.currentOrBlankModel("Explorer-2M UAV", "uav")
					if err != nil {
						return err
					}
					m.Propulsion = []model.PropulsionSpec{
						{
							ID:                "tractor_motor",
							Name:              "650W Brushless Tractor",
							Type:              "electric",
							Count:             1,
							ThrustPointCAD:    math3d.Vec3{X: 0.02, Y: 0, Z: 0},
							MaxThrustN:        22.0,
							PowerW:            650.0,
							PropDiamM:         0.33,
							PropBlades:        2,
							BatteryCellsS:     4,
							BatteryCapacityAh: 5.2,
						},
					}
					m.MassItems = []model.MassItem{
						{ID: "battery_4s", Name: "4S 5200mAh LiPo Battery", Category: "propulsion", MassKg: 0.54, CGCAD: math3d.Vec3{X: 0.38, Y: 0, Z: 0}},
						{ID: "airframe_avionics", Name: "Airframe and Autopilot", Category: "structure", MassKg: 1.85, CGCAD: math3d.Vec3{X: 0.46, Y: 0, Z: 0}},
					}
					return p.commitModel(m, false)
				},
			},
			{
				ID:          "uav_vlm_stability",
				Title:       "VLM Aero and Static Margin Check",
				Instruction: "Run subsonic VLM aerodynamics and verify longitudinal static margin between 5% and 40% MAC.",
				Predicate: func(s ModelSnapshot) bool {
					return s.AeroConverged && s.CLAlpha > 0 && s.StaticMarginPct >= 5.0 && s.StaticMarginPct <= 45.0
				},
				Apply: func(p *TutorialsPanel) error {
					if p.ctrl != nil {
						p.ctrl.SetAeroAltM(150.0)
						p.ctrl.SetAeroMach(0.06)
						p.ctrl.RefreshLivePhysics(context.Background())
						return nil
					}
					p.setLocalAero(app.LiveAeroState{
						CLAlpha:         5.1,
						LDMax:           16.4,
						StaticMarginPct: 16.5,
						TrimConverged:   true,
					})
					return nil
				},
			},
			{
				ID:          "uav_export_check",
				Title:       "CAD and Buildability Export Check",
				Instruction: "Verify DFM buildability and STEP AP242 CAD geometry export readiness.",
				Predicate: func(s ModelSnapshot) bool {
					return s.ExportVerified
				},
				Apply: func(p *TutorialsPanel) error {
					m, err := p.currentOrBlankModel("Explorer-2M UAV", "uav")
					if err != nil {
						return err
					}
					rep := dfm.EvaluateBuildability(m, nil)
					if rep.Status == dfm.StatusUnbuildable {
						return fmt.Errorf("tutorials: airframe has %d buildability blockers", rep.BlockerCount)
					}
					stepBytes, err := cad.ExportSTEPAP242(m, cad.STEPPMIOptions{})
					if err != nil || len(stepBytes) == 0 {
						return fmt.Errorf("tutorials: STEP AP242 verification failed: %w", err)
					}
					p.asyncMu.Lock()
					p.exportVerified[WalkthroughUAV2M] = true
					p.asyncMu.Unlock()
					return nil
				},
			},
		},
	}
}

func buildFlyingWingScenario() WalkthroughScenario {
	return WalkthroughScenario{
		ID:      WalkthroughFlyingWing,
		Title:   "Flying Wing",
		Summary: "Design a swept tailless flying wing with washout, reflex camber, elevons, and positive static margin.",
		Steps: []WalkthroughStep{
			{
				ID:          "fw_blank",
				Title:       "Blank Canvas",
				Instruction: "Initialize a clean tailless flying-wing workspace.",
				Predicate: func(s ModelSnapshot) bool {
					return s.CanvasInitialized && s.WingCount == 0 && s.FuselageCount == 0
				},
				Apply: func(p *TutorialsPanel) error {
					m := kinematics.NewBlankAircraft("Tailless-180 Flying Wing", "flying_wing")
					p.setLocalAero(app.LiveAeroState{})
					return p.commitModel(m, false)
				},
			},
			{
				ID:          "fw_swept_wing",
				Title:       "Swept Tailless Wing and Washout",
				Instruction: "Add a 24 deg swept tailless wing with reflex CST airfoil and 4 deg tip washout.",
				Predicate: func(s ModelSnapshot) bool {
					return s.HasMainWing && !s.HasHorizontalTail && s.MainWingSweepDeg >= 15.0 && s.MainWingWashoutDeg >= 1.5 && s.MainWingHasReflex
				},
				Apply: func(p *TutorialsPanel) error {
					m, err := p.currentOrBlankModel("Tailless-180 Flying Wing", "flying_wing")
					if err != nil {
						return err
					}
					reflexAirfoil := model.AirfoilSpec{
						Type:     "cst",
						Code:     "Reflex-CST-12",
						UpperCST: []float64{0.18, 0.16, 0.11, 0.03},
						LowerCST: []float64{-0.11, -0.08, -0.01, 0.05},
					}
					m.Geometry.Fuselages = []model.FuselageSpec{
						{
							ID:        "center_body",
							Name:      "Blended Center Avionics Pod",
							Role:      "fuselage",
							OriginCAD: math3d.Vec3{X: 0, Y: 0, Z: 0},
							Sections: []model.FuselageSection{
								{StationX: 0.00, Width: 0.03, Height: 0.02, Shape: "ellipse"},
								{StationX: 0.22, Width: 0.16, Height: 0.08, Shape: "ellipse"},
								{StationX: 0.56, Width: 0.06, Height: 0.04, Shape: "ellipse"},
							},
						},
					}
					m.Geometry.Wings = []model.WingSpec{
						{
							ID:        "flying_wing",
							Name:      "Swept Tailless Wing",
							Role:      "main_wing",
							Symmetric: true,
							OriginCAD: math3d.Vec3{X: 0.06, Y: 0, Z: 0},
							Incidence: 1.5 * math.Pi / 180.0,
							Sections: []model.WingSection{
								{SpanY: 0.0, Chord: 0.40, Airfoil: reflexAirfoil},
								{SpanY: 0.90, Chord: 0.20, SweepRad: 24.0 * math.Pi / 180.0, Dihedral: 1.5 * math.Pi / 180.0, TwistRad: -4.0 * math.Pi / 180.0, Airfoil: reflexAirfoil},
							},
						},
					}
					return p.commitModel(m, false)
				},
			},
			{
				ID:          "fw_elevons_cg",
				Title:       "Elevons and Forward Battery CG",
				Instruction: "Add outboard pitch/roll elevons and place the battery pack ahead of the neutral point.",
				Predicate: func(s ModelSnapshot) bool {
					return s.HasElevons && s.HasBatteryPack
				},
				Apply: func(p *TutorialsPanel) error {
					m, err := p.currentOrBlankModel("Tailless-180 Flying Wing", "flying_wing")
					if err != nil {
						return err
					}
					if len(m.Geometry.Wings) > 0 {
						m.Geometry.Wings[0].ControlResponses = model.WingControlResponses{
							TrailingEdge: true,
							Pitch:        1.0,
							Roll:         1.0,
						}
					}
					maxDefl := 25.0 * math.Pi / 180.0
					m.Geometry.Controls = []model.ControlSurfaceSpec{
						{
							ID: "elevon_left", ParentID: "flying_wing", Type: "elevon", Slot: model.SlotLeftElevon,
							EtaIn: 0.45, EtaOut: 0.95, HingeFracIn: 0.75, HingeFracOut: 0.75,
							MinDeflRad: -maxDefl, MaxDeflRad: maxDefl,
						},
						{
							ID: "elevon_right", ParentID: "flying_wing", Type: "elevon", Slot: model.SlotRightElevon,
							EtaIn: 0.45, EtaOut: 0.95, HingeFracIn: 0.75, HingeFracOut: 0.75,
							MinDeflRad: -maxDefl, MaxDeflRad: maxDefl,
						},
					}
					m.Propulsion = []model.PropulsionSpec{
						{
							ID: "pusher_motor", Name: "450W Pusher Electric", Type: "electric", Count: 1,
							ThrustPointCAD: math3d.Vec3{X: 0.56, Y: 0, Z: 0}, MaxThrustN: 16.0, PowerW: 450.0,
							PropDiamM: 0.25, PropBlades: 2, BatteryCellsS: 4, BatteryCapacityAh: 4.0,
						},
					}
					m.MassItems = []model.MassItem{
						{ID: "nose_battery", Name: "Forward 4S LiPo Battery", Category: "propulsion", MassKg: 0.52, CGCAD: math3d.Vec3{X: 0.16, Y: 0, Z: 0}},
						{ID: "wing_structure", Name: "Composite Wing Airframe", Category: "structure", MassKg: 1.10, CGCAD: math3d.Vec3{X: 0.30, Y: 0, Z: 0}},
					}
					return p.commitModel(m, false)
				},
			},
			{
				ID:          "fw_trim_stability",
				Title:       "Longitudinal Stability and Trim Check",
				Instruction: "Solve VLM aerodynamics and confirm positive static margin (>= 3% MAC) and longitudinal trim.",
				Predicate: func(s ModelSnapshot) bool {
					return s.AeroConverged && s.StaticMarginPct >= 3.0 && (s.TrimConverged || s.Cm0 >= -0.05)
				},
				Apply: func(p *TutorialsPanel) error {
					if p.ctrl != nil {
						p.ctrl.SetAeroAltM(200.0)
						p.ctrl.SetAeroMach(0.07)
						p.ctrl.RefreshLivePhysics(context.Background())
						return nil
					}
					p.setLocalAero(app.LiveAeroState{
						CLAlpha:         4.2,
						LDMax:           15.1,
						StaticMarginPct: 11.4,
						Cm0:             0.012,
						TrimConverged:   true,
					})
					return nil
				},
			},
		},
	}
}

func buildSoundingRocketScenario() WalkthroughScenario {
	return WalkthroughScenario{
		ID:      WalkthroughSoundingRocket,
		Title:   "4-Fin Sounding Rocket",
		Summary: "Assemble a Von Karman sounding rocket with 4 radial fins, solid motor, and >= 1.5 cal Barrowman stability.",
		Steps: []WalkthroughStep{
			{
				ID:          "rk_blank",
				Title:       "Blank Canvas",
				Instruction: "Initialize a clean sounding-rocket workspace.",
				Predicate: func(s ModelSnapshot) bool {
					return s.CanvasInitialized && s.WingCount == 0 && s.FuselageCount == 0
				},
				Apply: func(p *TutorialsPanel) error {
					m := kinematics.NewBlankAircraft("SoundingRocket-4Fin", "rocket")
					p.setLocalAero(app.LiveAeroState{})
					return p.commitModel(m, false)
				},
			},
			{
				ID:          "rk_nose_tube",
				Title:       "Nosecone and Body Tube",
				Instruction: "Add a 0.45 m Von Karman nosecone and 1.20 m cylindrical airframe tube (120 mm diameter).",
				Predicate: func(s ModelSnapshot) bool {
					return s.HasNosecone && s.HasBodyTube && s.FuselageCount >= 2
				},
				Apply: func(p *TutorialsPanel) error {
					m, err := p.currentOrBlankModel("SoundingRocket-4Fin", "rocket")
					if err != nil {
						return err
					}
					m.Meta.Classification = "rocket"
					const noseLen, bodyDia, bodyLen = 0.45, 0.12, 1.20
					m.Geometry.Fuselages = []model.FuselageSpec{
						{
							ID: "nose", Name: "Von Karman Nosecone", Role: "nosecone",
							NoseconeLaw: "von_karman", NoseconeLengthM: noseLen, NoseconeBaseDiaM: bodyDia,
							OriginCAD: math3d.Vec3{X: 0, Y: 0, Z: 0},
							Sections:  component.BuildNoseconeSections("von_karman", noseLen, bodyDia, 17),
						},
						{
							ID: "body_tube", Name: "Main Airframe Tube", Role: "fuselage",
							OriginCAD: math3d.Vec3{X: noseLen, Y: 0, Z: 0},
							Sections: []model.FuselageSection{
								{StationX: 0.0, Width: bodyDia, Height: bodyDia, Shape: "ellipse"},
								{StationX: bodyLen, Width: bodyDia, Height: bodyDia, Shape: "ellipse"},
							},
						},
					}
					return p.commitModel(m, false)
				},
			},
			{
				ID:          "rk_fins",
				Title:       "4-Fin Radial Tail Set",
				Instruction: "Mount a 4-fin clipped-delta radial fin set near the aft boattail station.",
				Predicate: func(s ModelSnapshot) bool {
					return s.RadialFinCount == 4
				},
				Apply: func(p *TutorialsPanel) error {
					m, err := p.currentOrBlankModel("SoundingRocket-4Fin", "rocket")
					if err != nil {
						return err
					}
					const bodyDia, finXLE, finCR, finCT, finSpan, finSwpX = 0.12, 1.40, 0.20, 0.10, 0.12, 0.08
					sweepRad := math.Atan2(finSwpX, finSpan)
					m.Geometry.Wings = []model.WingSpec{
						{
							ID: "tail_fins", Name: "4-Fold Radial Fins", Role: "vstab",
							RadialCount: 4,
							OriginCAD:   math3d.Vec3{X: finXLE, Y: 0, Z: 0.5 * bodyDia},
							Sections: []model.WingSection{
								{SpanY: 0.0, Chord: finCR, Dihedral: 0.5 * math.Pi, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0006"}},
								{SpanY: finSpan, Chord: finCT, SweepRad: sweepRad, Dihedral: 0.5 * math.Pi, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0006"}},
							},
						},
					}
					return p.commitModel(m, false)
				},
			},
			{
				ID:          "rk_motor",
				Title:       "Motor Mount and Thrust Curve",
				Instruction: "Install an aft solid rocket motor and forward avionics payload mass.",
				Predicate: func(s ModelSnapshot) bool {
					return s.HasRocketMotor && s.MassItemCount >= 1
				},
				Apply: func(p *TutorialsPanel) error {
					m, err := p.currentOrBlankModel("SoundingRocket-4Fin", "rocket")
					if err != nil {
						return err
					}
					m.MassItems = []model.MassItem{
						{ID: "avionics_struct", Name: "Dry Structure and Avionics", Category: "structure", MassKg: 2.5, CGCAD: math3d.Vec3{X: 0.62, Y: 0, Z: 0}},
					}
					m.Propulsion = []model.PropulsionSpec{
						{
							ID: "solid_motor", Name: "K-Class Solid Motor", Type: "rocket", Count: 1,
							ThrustPointCAD: math3d.Vec3{X: 1.35, Y: 0, Z: 0},
							MaxThrustN:     1200.0, IspS: 230.0, BurnTimeS: 4.0, PropMassKg: 2.0, IsSolid: true,
						},
					}
					return p.commitModel(m, false)
				},
			},
			{
				ID:          "rk_barrowman",
				Title:       "Barrowman Stability Caliber >= 1.5 Check",
				Instruction: "Evaluate Barrowman center of pressure and confirm wet stability margin >= 1.5 calibers.",
				Predicate: func(s ModelSnapshot) bool {
					return s.RocketMode && s.BarrowmanCalibersWet >= 1.5
				},
				Apply: func(p *TutorialsPanel) error {
					if p.ctrl != nil {
						p.ctrl.SetAeroAltM(200.0)
						p.ctrl.SetAeroMach(0.45)
						p.ctrl.RefreshLivePhysics(context.Background())
						return nil
					}
					p.setLocalAero(app.LiveAeroState{
						RocketMode:               true,
						RocketStaticMarginWetCal: 2.45,
					})
					return nil
				},
			},
		},
	}
}
