package app

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sync"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/aero/geombridge"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l2"
	"github.com/NullPunktsystems/Aperture/pkg/aero/slipstream"
	"github.com/NullPunktsystems/Aperture/pkg/aero/staging"
	"github.com/NullPunktsystems/Aperture/pkg/aero/strip"
	"github.com/NullPunktsystems/Aperture/pkg/aero/wake"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/nesting"
	tracebridge "github.com/NullPunktsystems/Aperture/pkg/bridge/trace"
	"github.com/NullPunktsystems/Aperture/pkg/flight/montecarlo"
	"github.com/NullPunktsystems/Aperture/pkg/flight/sim6dof"
	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Aperture/pkg/mass"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/model/diff"
	"github.com/NullPunktsystems/Aperture/pkg/model/equations"
	"github.com/NullPunktsystems/Aperture/pkg/prop/rotorcraft"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Aperture/pkg/script"
	"github.com/NullPunktsystems/Aperture/pkg/structures/aeroelastic"
	"github.com/NullPunktsystems/Gongjang-core/pkg/app/async"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

const (
	asyncTaskW5Transition  = "wave5_rotorcraft_transition"
	asyncTaskW5CoupledAero = "wave5_coupled_aero_wake"
	asyncTaskW5Flutter     = "wave5_aeroelastic_flutter"
	asyncTaskW5Nesting     = "wave5_fabrication_nesting"
	asyncTaskW5Staging     = "wave5_rocket_staging"
	asyncTaskW5Script      = "wave5_batch_script"
	asyncTaskW5MonteCarlo  = "wave5_monte_carlo"
	asyncTaskW5TraceBridge = "wave5_trace_bridge"
)

// Wave5CoupledAeroSummary bundles slipstream, nonlinear viscous strip, and 3D wake
// streamline/Trefftz scene buffers computed asynchronously (#141, #142, #143).
type Wave5CoupledAeroSummary struct {
	Slipstream  *slipstream.Result
	Strip       *strip.Result
	RollUp      *wake.WakeRollUpResult
	Streamlines []wake.Streamline
	WakeBuffers wake.VulkanStreamlineBuffers
	VortexSheet *scene.VortexSheet
}

// Wave5AeroelasticSummary bundles 3D static trim, aileron reversal, and Theodorsen
// modal V-g / V-f flutter curves (#144).
type Wave5AeroelasticSummary struct {
	StaticTrim *aeroelastic.StaticTrimResult
	Reversal   *aeroelastic.ReversalResult
	Flutter    *aeroelastic.CoupledFlutterResult
}

// Wave5NestingSummary summarizes 1:1 mm CNC/laser nesting and LW-PLA 3MF shell output (#146, #147).
type Wave5NestingSummary struct {
	Plan         *nesting.NestPlan
	DXFBytes     []byte
	SVGBytes     []byte
	ThreeMFBytes []byte
	SectionCount int
}

// Wave5StateSnapshot provides a race-free view of all Wave 5 async solver outputs.
type Wave5StateSnapshot struct {
	ShowWakeStreamlines bool
	RocketPadEnabled    bool
	Transition          *rotorcraft.TransitionCorridorResult
	CoupledAero         *Wave5CoupledAeroSummary
	Aeroelastic         *Wave5AeroelasticSummary
	Nesting             *Wave5NestingSummary
	Staging             *staging.SimulationResult
	DiffReport          *diff.DiffReport
	ScriptResult        *script.ExecutionResult
	MonteCarlo          *montecarlo.Report
	TraceReport         *tracebridge.CoDesignReport
	LastError           string
	UpdatedAt           time.Time
}

type wave5AppState struct {
	mu              sync.RWMutex
	eqGraph         *equations.Graph
	eqSpec          Wave5EquationsBundle
	lastAutoEvalRev model.RevisionID
	diffBaseline    *model.AircraftModel
	coupledInFlight bool
	mission         Wave5MissionBundle
	stagingCfg      *staging.RocketConfig
	simCfg          Wave5SimulationBundle
	traceBridge     Wave5TraceBridgeBundle
	snap            Wave5StateSnapshot
}

var wave5AppStore sync.Map // map[*Controller]*wave5AppState

func (c *Controller) wave5State() *wave5AppState {
	if v, ok := wave5AppStore.Load(c); ok {
		return v.(*wave5AppState)
	}
	st := &wave5AppState{
		eqGraph: equations.NewGraph(),
	}
	actual, _ := wave5AppStore.LoadOrStore(c, st)
	return actual.(*wave5AppState)
}

// Wave5Snapshot returns a thread-safe snapshot of Wave 5 subsystem state.
func (c *Controller) Wave5Snapshot() Wave5StateSnapshot {
	if c == nil {
		return Wave5StateSnapshot{}
	}
	st := c.wave5State()
	st.mu.RLock()
	out := st.snap
	st.mu.RUnlock()
	return out
}

func (c *Controller) clearWave5Error() {
	if c == nil {
		return
	}
	st := c.wave5State()
	st.mu.Lock()
	st.snap.LastError = ""
	st.mu.Unlock()
}

func (c *Controller) recordWave5Outcome(err error, mutate func(*Wave5StateSnapshot)) {
	st := c.wave5State()
	st.mu.Lock()
	st.snap.UpdatedAt = time.Now()
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			st.snap.LastError = err.Error()
		}
	} else if mutate != nil {
		mutate(&st.snap)
	}
	st.mu.Unlock()
	c.MarkDirty(DirtyLayout | DirtyCharts)
}

// ToggleWave5RocketPadMode toggles vertical rocket launch-rail 6-DOF mode (#139).
func (c *Controller) ToggleWave5RocketPadMode() bool {
	if c == nil {
		return false
	}
	st := c.wave5State()
	st.mu.Lock()
	next := !st.snap.RocketPadEnabled
	st.snap.RocketPadEnabled = next
	st.mu.Unlock()

	m, _ := c.ModelAndHardwareSnapshot()
	if next {
		if !c.LiveFlyActive {
			c.StartLiveFlight()
		}
		padCfg := sim6dof.ExtractRocketPadConfig(m, 8.0, 88.0, 0.0)
		padCfg.Enabled = true
		c.SetLiveFlightRocketPadMode(true, &padCfg)
	} else if c.LiveFlyActive {
		c.SetLiveFlightRocketPadMode(false, nil)
	}
	c.MarkDirty(DirtyLayout)
	return next
}

// RunRotorcraftTransitionAsync evaluates the hybrid eVTOL longitudinal transition corridor (#140).
func (c *Controller) RunRotorcraftTransitionAsync(arch rotorcraft.HybridArchitecture, onDone func(*rotorcraft.TransitionCorridorResult, error)) {
	if c == nil {
		return
	}
	m, hw := c.ModelAndHardwareSnapshot()
	if m == nil {
		return
	}
	if arch == "" {
		arch = rotorcraft.ArchTiltRotor
	}
	c.mu.RLock()
	aeroSnap := c.LiveAero
	c.mu.RUnlock()

	var res rotorcraft.TransitionCorridorResult
	c.clearWave5Error()
	c.asyncRunner().Submit(async.TaskSpec{
		ID:    asyncTaskW5Transition,
		Label: "eVTOL Transition Corridor Solver",
		Run: func(ctx context.Context, _ async.ProgressReporter) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			roll := mass.BuildUnifiedMassRollup(m, hw, mass.RollupOptions{
				OML: mass.OMLMassOptions{IncludeDefaultAutoShell: true},
			})
			grossKg := math.Max(roll.SAWE.TotalMassKg, 12.0)
			sRef := math.Max(m.Ref.SRef, 0.45)
			bRef := math.Max(m.Ref.BRef, 1.80)
			cRef := math.Max(m.Ref.CRef, 0.25)

			radiusM := 0.22 * bRef
			numRotors := 4
			for _, p := range m.Propulsion {
				if p.PropDiamM > 0.05 {
					radiusM = 0.5 * p.PropDiamM
				}
				if p.Count >= 2 {
					numRotors = p.Count
				}
			}
			spec := rotorcraft.TransitionSpec{
				Architecture: arch,
				GrossMassKg:  grossKg,
				AltM:         math.Max(0, aeroSnap.AltM),
				Wing: rotorcraft.WingAeroModel{
					WingAreaM2: sRef,
					WingspanM:  bRef,
					MACM:       cRef,
					CLAlpha:    aeroSnap.CLAlpha,
					CD0:        math.Max(aeroSnap.CD0Total, 0.024),
					OswaldE:    aeroSnap.OswaldE,
				},
				LiftRotor: rotorcraft.RotorConfig{
					NumRotors:  numRotors,
					RadiusM:    math.Max(radiusM, 0.16),
					NumBlades:  3,
					TipSpeedMS: 155.0,
				},
			}
			out, err := rotorcraft.SolveTransitionCorridor(spec)
			if err != nil {
				return err
			}
			res = out
			return nil
		},
		OnDone: func(_ async.TaskProgress, err error) {
			var ptr *rotorcraft.TransitionCorridorResult
			if err == nil {
				cp := res
				ptr = &cp
			}
			c.recordWave5Outcome(err, func(s *Wave5StateSnapshot) {
				s.Transition = ptr
			})
			if onDone != nil {
				onDone(ptr, err)
			}
		},
	})
}

func buildWave5VLMMesh(m *model.AircraftModel) (*aero.VLMMesh, error) {
	if m == nil || len(m.Geometry.Wings) == 0 {
		return nil, errors.New("wave5: aircraft model has no lifting surfaces")
	}
	wings := make([]*component.EvaluatedWing, 0, len(m.Geometry.Wings))
	for _, ws := range m.Geometry.Wings {
		ew, err := component.EvaluateWing(ws, 25)
		if err != nil {
			continue
		}
		wings = append(wings, ew)
	}
	if len(wings) == 0 {
		return nil, errors.New("wave5: failed to evaluate wing surfaces")
	}
	gm := mesh.BuildVLMMesh(wings, mesh.VLMConfig{
		NChord:      4,
		NSpanPerSeg: 8,
		CosineChord: true,
	})
	vlm := geombridge.ConvertVLMMesh(m, gm)
	if vlm == nil || len(vlm.Panels) == 0 {
		return nil, errors.New("wave5: generated empty VLM panel mesh")
	}
	return vlm, nil
}

// RunWave5CoupledAeroAsync runs coupled prop-wing slipstream, viscous strip VLM,
// and 3D Biot-Savart wake roll-up + streamline buffers off the UI thread (#141, #142, #143).
func (c *Controller) RunWave5CoupledAeroAsync(onDone func(*Wave5CoupledAeroSummary, error)) {
	if c == nil {
		return
	}
	m, _ := c.ModelAndHardwareSnapshot()
	if m == nil {
		return
	}
	c.mu.RLock()
	aeroSnap := c.LiveAero
	c.mu.RUnlock()

	st := c.wave5State()
	st.mu.Lock()
	st.coupledInFlight = true
	st.snap.LastError = ""
	st.mu.Unlock()

	var summary *Wave5CoupledAeroSummary
	c.asyncRunner().Submit(async.TaskSpec{
		ID:    asyncTaskW5CoupledAero,
		Label: "Coupled Slipstream, Viscous Strip and 3D Wake Solver",
		Run: func(ctx context.Context, _ async.ProgressReporter) error {
			vlm, err := buildWave5VLMMesh(m)
			if err != nil {
				return err
			}
			mach := math.Min(math.Max(aeroSnap.Mach, 0.05), 0.72)
			vInf := math.Max(aeroSnap.VelocityMS, 25.0)
			alpha := 4.0 * math.Pi / 180.0

			var rotors []slipstream.RotorSpec
			for i, p := range m.Propulsion {
				r := 0.5 * p.PropDiamM
				if r <= 0.05 {
					r = 0.25
				}
				thrust := p.MaxThrustN
				if thrust <= 0 {
					thrust = 40.0
				}
				rotors = append(rotors, slipstream.RotorSpec{
					ID:            fmt.Sprintf("prop_%d", i),
					DiskCenterCAD: p.ThrustPointCAD,
					RadiusM:       r,
					ThrustN:       0.65 * thrust,
					RotationSense: 1,
				})
			}
			if len(rotors) == 0 {
				rotors = []slipstream.RotorSpec{{
					ID:            "default_prop",
					DiskCenterCAD: math3d.Vec3{X: 0, Y: 0, Z: 0},
					RadiusM:       0.25,
					ThrustN:       35.0,
					RotationSense: 1,
				}}
			}

			slipRes, err := slipstream.Solve(ctx, vlm, slipstream.Config{
				VInfMS: vInf,
				Mach:   mach,
				Alpha:  alpha,
				Rotors: rotors,
			})
			if err != nil {
				return err
			}

			stripRes, err := strip.Solve(ctx, vlm, strip.Config{
				Mach:         mach,
				Alpha:        alpha,
				DefaultPolar: strip.NewParametricPolar(strip.ParametricPolarSpec{}),
			})
			if err != nil {
				return err
			}

			field, sol, err := wake.NewFieldFromSolve(ctx, vlm, l2.Config{
				Mach:  mach,
				Alpha: alpha,
			}, wake.FieldConfig{})
			if err != nil {
				return err
			}
			ru, err := wake.RollUpWake(vlm, sol.Gamma, wake.RollUpConfig{})
			if err != nil {
				return err
			}
			bHalf := math.Max(0.5*vlm.Ref.BRef, 0.5)
			seeds := wake.BuildSpanwiseRake(-0.35*math.Max(vlm.Ref.CRef, 0.2), -0.92*bHalf, 0.92*bHalf, 9, []float64{0.02})
			lines, err := wake.TraceStreamlines(ctx, field, wake.TraceConfig{
				Seeds:    seeds,
				MaxSteps: 80,
			})
			if err != nil {
				return err
			}

			summary = &Wave5CoupledAeroSummary{
				Slipstream:  slipRes,
				Strip:       stripRes,
				RollUp:      ru,
				Streamlines: lines,
				WakeBuffers: wake.BuildVulkanBuffers(lines, wake.RibbonConfig{}),
				VortexSheet: wake.BuildSceneVortexSheet(ru),
			}
			return nil
		},
		OnDone: func(_ async.TaskProgress, err error) {
			st.mu.Lock()
			st.coupledInFlight = false
			st.mu.Unlock()
			c.recordWave5Outcome(err, func(s *Wave5StateSnapshot) {
				s.CoupledAero = summary
			})
			if onDone != nil {
				onDone(summary, err)
			}
		},
	})
}

// ToggleWakeStreamlines toggles 3D wake streamline visualization and triggers wake tracing if needed (#143).
func (c *Controller) ToggleWakeStreamlines() bool {
	if c == nil {
		return false
	}
	st := c.wave5State()
	st.mu.Lock()
	next := !st.snap.ShowWakeStreamlines
	st.snap.ShowWakeStreamlines = next
	needSolve := next && st.snap.CoupledAero == nil && !st.coupledInFlight
	st.mu.Unlock()
	if needSolve {
		c.RunWave5CoupledAeroAsync(nil)
	}
	c.MarkDirty(DirtySceneAero | DirtyLayout)
	return next
}

// RunWave5FlutterAsync runs coupled 3D beam-torsion static trim, aileron reversal,
// and Theodorsen modal p-k flutter analysis off the UI thread (#144).
func (c *Controller) RunWave5FlutterAsync(onDone func(*Wave5AeroelasticSummary, error)) {
	if c == nil {
		return
	}
	m, hw := c.ModelAndHardwareSnapshot()
	if m == nil {
		return
	}
	var summary *Wave5AeroelasticSummary
	c.clearWave5Error()
	c.asyncRunner().Submit(async.TaskSpec{
		ID:    asyncTaskW5Flutter,
		Label: "3D Aeroelastic Divergence, Reversal and Flutter Solver",
		Run: func(ctx context.Context, _ async.ProgressReporter) error {
			roll := mass.BuildUnifiedMassRollup(m, hw, mass.RollupOptions{
				OML: mass.OMLMassOptions{IncludeDefaultAutoShell: true},
			})
			acMass := math.Max(roll.SAWE.TotalMassKg, 20.0)
			spanHalf := math.Max(0.5*m.Ref.BRef, 1.0)
			cRoot := math.Max(m.Ref.CRef*1.2, 0.25)
			cTip := math.Max(m.Ref.CRef*0.7, 0.15)
			sweep := 0.15
			if len(m.Geometry.Wings) > 0 && len(m.Geometry.Wings[0].Sections) >= 2 {
				ws := m.Geometry.Wings[0]
				s0 := ws.Sections[0]
				sN := ws.Sections[len(ws.Sections)-1]
				if sN.SpanY > 0.1 {
					spanHalf = sN.SpanY
				}
				if s0.Chord > 0.05 {
					cRoot = s0.Chord
				}
				if sN.Chord > 0.04 {
					cTip = sN.Chord
				}
				sweep = sN.SweepRad
			}

			const nSta = 8
			stations := make([]aeroelastic.BeamStation, nSta)
			weightScale := math.Max(acMass/25.0, 0.25)
			for i := 0; i < nSta; i++ {
				eta := float64(i+1) / float64(nSta)
				c := cRoot + (cTip-cRoot)*eta
				ailW := 0.0
				if eta >= 0.55 {
					ailW = 1.0
				}
				stations[i] = aeroelastic.BeamStation{
					YM:                eta * spanHalf,
					ChordM:            c,
					EI:                2.4e5 * weightScale * math.Pow(c/cRoot, 3),
					GJ:                1.6e5 * weightScale * math.Pow(c/cRoot, 3),
					XEAChordFrac:      0.35,
					XACChordFrac:      0.25,
					XCGChordFrac:      0.43,
					MassPerSpanKgM:    math.Max(0.12*acMass/spanHalf*(1.1-0.4*eta), 0.35),
					PolarInertiaEAKgM: math.Max(0.008*acMass*c*c/spanHalf, 0.005),
					AileronWeight:     ailW,
				}
			}

			wb, err := aeroelastic.NewWorkbench(ctx, aeroelastic.WingSpec{
				Name:           m.Meta.Name,
				SpanHalfM:      spanHalf,
				SweepEARad:     math.Max(math.Min(sweep, 0.75), -0.35),
				AircraftMassKg: acMass,
				RhoKgM3:        1.225,
				Mach:           0.25,
				Stations:       stations,
			})
			if err != nil {
				return err
			}
			trimRes, err := wb.SolveStaticTrim(1.0, 1500.0)
			if err != nil {
				return err
			}
			revRes, err := wb.SolveAileronReversal(20)
			if err != nil {
				return err
			}
			flutRes, err := wb.SolveCoupledFlutter(aeroelastic.FlutterSweepConfig{
				VMinMS:   15.0,
				VMaxMS:   320.0,
				NumSteps: 60,
			})
			if err != nil {
				return err
			}
			summary = &Wave5AeroelasticSummary{
				StaticTrim: trimRes,
				Reversal:   revRes,
				Flutter:    flutRes,
			}
			return nil
		},
		OnDone: func(_ async.TaskProgress, err error) {
			c.recordWave5Outcome(err, func(s *Wave5StateSnapshot) {
				s.Aeroelastic = summary
			})
			if onDone != nil {
				onDone(summary, err)
			}
		},
	})
}
