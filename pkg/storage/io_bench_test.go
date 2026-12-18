package storage_test

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/aero/highlift"
	"github.com/NullPunktsystems/Aperture/pkg/aero/staging"
	tracebridge "github.com/NullPunktsystems/Aperture/pkg/bridge/trace"
	cadimport "github.com/NullPunktsystems/Aperture/pkg/cad/import"
	flightfcs "github.com/NullPunktsystems/Aperture/pkg/flight/fcs"
	"github.com/NullPunktsystems/Aperture/pkg/flight/sim6dof"
	"github.com/NullPunktsystems/Aperture/pkg/geom/compgeom"
	"github.com/NullPunktsystems/Aperture/pkg/geom/fov"
	"github.com/NullPunktsystems/Aperture/pkg/geom/gear"
	"github.com/NullPunktsystems/Aperture/pkg/geom/intake"
	geomkin "github.com/NullPunktsystems/Aperture/pkg/geom/kinematics"
	"github.com/NullPunktsystems/Aperture/pkg/geom/parenting"
	"github.com/NullPunktsystems/Aperture/pkg/geom/tanks"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/livery"
	"github.com/NullPunktsystems/Aperture/pkg/mission"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/model/equations"
	"github.com/NullPunktsystems/Aperture/pkg/storage"
	"github.com/NullPunktsystems/Aperture/pkg/structures/composites"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

var allWave46SettingKeys = []string{
	"w46.parenting",
	"w46.fairings",
	"w46.envelopes",
	"w46.equations",
	"w46.highlift",
	"w46.kinematics",
	"w46.flight_phases",
	"w46.mixer_config",
	"w46.landing_gear",
	"w46.intakes",
	"w46.tanks",
	"w46.composites",
	"w46.fov",
	"w46.mission",
	"w46.staging",
	"w46.simulation",
	"w46.trace_bridge",
}

func mustJSONString(tb testing.TB, v any) string {
	tb.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		tb.Fatalf("json.Marshal(%T): %v", v, err)
	}
	return string(b)
}

// buildAllWave46Settings populates all 16 persisted Wave 4-6 state structs
// into ProjectBundle.Settings using the canonical w46.* keys.
func buildAllWave46Settings(tb testing.TB) map[string]string {
	tb.Helper()
	spOn := highlift.DefaultSpoileronConfig()
	mixCfg := flightfcs.DefaultMixerConfig()
	mixCfg.AileronDifferential = 0.42
	mixCfg.QFeel.QCornerPa = 3250.0
	gearCfg := gear.DefaultTricycleConfig()
	gearCfg.Assemblies[0].UncompressedLengthM = 0.72
	customLam := composites.NewQuasiIsotropicLaminate("lam_custom_spar", "CFK_T700_UD",
		&composites.SandwichCoreLayer{MaterialID: "CORE_NOMEX_HRH10_48", ThicknessMM: 8.5})

	return map[string]string{
		"w46.parenting": mustJSONString(tb, []parenting.AttachmentSpec{
			{
				ChildID:   "main_wing",
				ParentID:  "fuselage_main",
				Mode:      parenting.AttachRelative,
				OffsetCAD: math3d.Vec3{X: 0.25, Y: 0.0, Z: 0.15},
			},
		}),
		"w46.fairings": mustJSONString(tb, []compgeom.FairingSpec{
			{
				ID:                "wing_root_fairing",
				WingID:            "main_wing",
				FuselageID:        "fuselage_main",
				FilletRadiusM:     0.12,
				ForwardExtensionM: 0.28,
				AftExtensionM:     0.36,
			},
		}),
		"w46.envelopes": mustJSONString(tb, []*cadimport.ReferenceEnvelope{
			{
				ID:     "env_avionics_keepout",
				Name:   "Avionics Bay Keep-Out",
				Kind:   cadimport.EnvelopeKeepOut,
				Bounds: cadimport.Bounds3{Min: math3d.Vec3{X: 0.4, Y: -0.2, Z: -0.1}, Max: math3d.Vec3{X: 1.1, Y: 0.2, Z: 0.25}},
			},
		}),
		"w46.equations": mustJSONString(tb, struct {
			Variables map[string]float64  `json:"variables,omitempty"`
			Equations map[string]string   `json:"equations,omitempty"`
			Bindings  []equations.Binding `json:"bindings,omitempty"`
		}{
			Variables: map[string]float64{"wing_span_m": 11.4},
			Equations: map[string]string{"half_span_m": "wing_span_m * 0.5"},
			Bindings:  []equations.Binding{{Variable: "wing_span_m", Target: "ref.b_ref"}},
		}),
		"w46.highlift": mustJSONString(tb, struct {
			Devices   []highlift.DeviceSpec     `json:"devices,omitempty"`
			Spoilers  []highlift.SpoilerSpec    `json:"spoilers,omitempty"`
			Spoileron *highlift.SpoileronConfig `json:"spoileron,omitempty"`
		}{
			Devices: []highlift.DeviceSpec{
				{ID: "flap_inb", Name: "Inboard Fowler", Kind: highlift.Fowler, EtaIn: 0.12, EtaOut: 0.55, ChordRatio: 0.27, DeflectionDeg: 28.0},
			},
			Spoilers: []highlift.SpoilerSpec{
				{ID: "sp_1", Name: "Lift Dump", Kind: highlift.FlightSpoiler, EtaIn: 0.35, EtaOut: 0.68, ChordRatio: 0.15, DeflectionDeg: 20.0},
			},
			Spoileron: &spOn,
		}),
		"w46.kinematics": mustJSONString(tb, struct {
			VariableSweep *geomkin.VariableSweepConfig `json:"variable_sweep,omitempty"`
			WingFold      *geomkin.WingFoldConfig      `json:"wing_fold,omitempty"`
			FoldingProp   *geomkin.FoldingPropConfig   `json:"folding_prop,omitempty"`
			Propulsors    []geomkin.VectoringPropulsor `json:"propulsors,omitempty"`
		}{
			VariableSweep: &geomkin.VariableSweepConfig{
				Enabled: true, Symmetric: true, SweepMinDeg: 15.0, SweepMaxDeg: 62.0, RestSweepDeg: 20.0,
				PivotRightCAD: math3d.Vec3{X: 2.1, Y: 0.5, Z: 0.0},
			},
			WingFold: &geomkin.WingFoldConfig{
				Enabled: true, Symmetric: true, FoldSpanEta: 0.55, MaxFoldAngleDeg: 110.0,
				HingeOriginRightCAD: math3d.Vec3{X: 2.2, Y: 2.4, Z: 0.1},
			},
			FoldingProp: &geomkin.FoldingPropConfig{
				ID: "fold_prop_1", HubOriginCAD: math3d.Vec3{X: -0.2, Y: 0, Z: 0},
				NumBlades: 2, BladeLengthM: 0.45, FoldedAngleDeg: 85.0,
			},
			Propulsors: []geomkin.VectoringPropulsor{
				{ID: "tilt_l", PivotCAD: math3d.Vec3{X: 1.8, Y: -2.2, Z: 0.1}, MaxTiltDeg: 95.0},
			},
		}),
		"w46.flight_phases": mustJSONString(tb, struct {
			ActivePhaseID flightfcs.PhaseID         `json:"active_phase_id,omitempty"`
			BlendProgress float64                   `json:"blend_progress,omitempty"`
			Schedules     []flightfcs.PhaseSchedule `json:"schedules,omitempty"`
		}{
			ActivePhaseID: flightfcs.PhaseID("short_field"),
			BlendProgress: 1.0,
			Schedules: []flightfcs.PhaseSchedule{
				{
					ID: "short_field", Name: "Short Field Approach",
					FlapDeflectDeg: 35.0, SlatDeflectDeg: 18.0, ChordExtensionFrac: 0.22,
					SpoilerArmed: true, Gear: flightfcs.GearDeployed, GearDeployFrac: 1.0,
					RefSpeedMS: 31.5, RefAltitudeM: 150.0,
				},
			},
		}),
		"w46.mixer_config": mustJSONString(tb, &mixCfg),
		"w46.landing_gear": mustJSONString(tb, &gearCfg),
		"w46.intakes": mustJSONString(tb, struct {
			Intakes []intake.IntakeSpec `json:"intakes,omitempty"`
			SDucts  []intake.SDuctSpec  `json:"sducts,omitempty"`
			Nozzles []intake.NozzleSpec `json:"nozzles,omitempty"`
		}{
			Intakes: []intake.IntakeSpec{intake.DefaultPitotIntake()},
			SDucts:  []intake.SDuctSpec{intake.DefaultSDuctSpec()},
			Nozzles: []intake.NozzleSpec{intake.DefaultConvergentNozzle()},
		}),
		"w46.tanks": mustJSONString(tb, struct {
			Wingbox  []tanks.WingboxTankSpec    `json:"wingbox,omitempty"`
			Fuselage []tanks.FuselageTankSpec   `json:"fuselage,omitempty"`
			BurnOpts *tanks.BurnSequenceOptions `json:"burn_opts,omitempty"`
		}{
			Wingbox: []tanks.WingboxTankSpec{
				{ID: "wb_tank_l", Name: "Left Wet Wing", EtaIn: 0.15, EtaOut: 0.72, FrontSparFrac: 0.18, RearSparFrac: 0.65},
			},
			Fuselage: []tanks.FuselageTankSpec{
				{ID: "fus_aux", Name: "Aux Fuselage Tank", XStart: 2.0, XEnd: 3.1, FloorZ: -0.3, CeilingZ: 0.2},
			},
			BurnOpts: &tanks.BurnSequenceOptions{Steps: 12, DryMassKg: 740.0},
		}),
		"w46.composites": mustJSONString(tb, map[string]*composites.Laminate{
			"main_wing": &customLam,
		}),
		"w46.fov": mustJSONString(tb, struct {
			Cockpit *fov.CockpitConfig    `json:"cockpit,omitempty"`
			Sensors []fov.SensorFOVConfig `json:"sensors,omitempty"`
		}{
			Cockpit: &fov.CockpitConfig{DesignEyePointCAD: math3d.Vec3{X: 1.6, Y: 0.0, Z: 0.45}, ApproachAlphaDeg: 6.5},
			Sensors: []fov.SensorFOVConfig{{ID: "eo_gimbal", OriginCAD: math3d.Vec3{X: 0.9, Y: 0.0, Z: -0.35}, HFOVDeg: 45.0, VFOVDeg: 32.0}},
		}),
		"w46.mission": mustJSONString(tb, struct {
			Segments     []mission.MissionSegment    `json:"segments,omitempty"`
			PerfInput    *mission.MissionPerfInput   `json:"perf_input,omitempty"`
			RocketAscent *mission.RocketAscentConfig `json:"rocket_ascent,omitempty"`
		}{
			Segments:     []mission.MissionSegment{{Name: "cruise", AltM: 2500.0, Mach: 0.18, RangeM: 185000.0}},
			PerfInput:    &mission.MissionPerfInput{CruiseAltM: 2500.0, MTOWKg: 1120.0},
			RocketAscent: &mission.RocketAscentConfig{LaunchAngleDeg: 86.0, RailLengthM: 5.5},
		}),
		"w46.staging": mustJSONString(tb, &staging.RocketConfig{
			Name: "Test-2Stage", RefCaliberDiaM: 0.14, PayloadMassKg: 1.8, LaunchAngleDeg: 87.5, LaunchRailLengthM: 6.5,
			Stages: []staging.StageSpec{
				{ID: "s1", Name: "Booster", LengthM: 1.1, OuterDiaM: 0.14, DryMassKg: 2.5, PropellantMassKg: 3.1, IspS: 230, BurnTimeS: 2.8, AverageThrustN: 2200},
			},
		}),
		"w46.simulation": mustJSONString(tb, struct {
			RocketPadEnabled    bool                     `json:"rocket_pad_enabled,omitempty"`
			ShowWakeStreamlines bool                     `json:"show_wake_streamlines,omitempty"`
			RocketPad           *sim6dof.RocketPadConfig `json:"rocket_pad,omitempty"`
			MouseYoke           *sim6dof.MouseYokeConfig `json:"mouse_yoke,omitempty"`
		}{
			RocketPadEnabled: true, ShowWakeStreamlines: true,
			RocketPad: &sim6dof.RocketPadConfig{Enabled: true, RailLengthM: 7.5, ElevationDeg: 88.0},
			MouseYoke: &sim6dof.MouseYokeConfig{Sensitivity: 1.25, Deadband: 0.04},
		}),
		"w46.trace_bridge": mustJSONString(tb, struct {
			Mount       *tracebridge.MountSpec             `json:"mount,omitempty"`
			BayEnvelope *tracebridge.BayCoolingAndEnvelope `json:"bay_envelope,omitempty"`
			ImportOpts  *tracebridge.ImportOptions         `json:"import_opts,omitempty"`
		}{
			Mount:       &tracebridge.MountSpec{BayID: "fwd_avionics", PositionCAD: math3d.Vec3{X: 1.1, Y: 0, Z: 0.05}},
			BayEnvelope: &tracebridge.BayCoolingAndEnvelope{BayID: "fwd_avionics", BayCoolingLimitW: 95.0},
			ImportOpts:  &tracebridge.ImportOptions{Mount: tracebridge.MountSpec{BayID: "fwd_avionics"}},
		}),
	}
}

func build2mUAVBundle(tb testing.TB) *storage.ProjectBundle {
	tb.Helper()
	m := &model.AircraftModel{
		Schema: model.SchemaAircraft,
		Meta: model.AircraftMetadata{
			ID:             "EXPLORER2M",
			Name:           "Explorer-2M UAV",
			Classification: "uav",
		},
		Ref: model.ReferenceGeom{
			SRef: 0.42, BRef: 2.0, CRef: 0.21, MRCCAD: math3d.Vec3{X: 0.40},
		},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{
				{
					ID: "fuselage_pod", Name: "UAV Fuselage Pod", Role: "fuselage",
					Sections: []model.FuselageSection{
						{StationX: 0.00, Width: 0.02, Height: 0.02, Shape: "ellipse"},
						{StationX: 0.18, Width: 0.13, Height: 0.14, Shape: "ellipse"},
						{StationX: 0.58, Width: 0.13, Height: 0.13, Shape: "ellipse"},
						{StationX: 1.22, Width: 0.05, Height: 0.05, Shape: "ellipse"},
					},
				},
			},
			Wings: []model.WingSpec{
				{
					ID: "main_wing", Name: "Main Wing 2m", Role: "main_wing", Symmetric: true,
					OriginCAD: math3d.Vec3{X: 0.34, Y: 0, Z: 0.04},
					Incidence: 2.0 * math.Pi / 180.0,
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 0.24, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
						{SpanY: 1.0, Chord: 0.18, SweepRad: 3.0 * math.Pi / 180.0, Dihedral: 2.0 * math.Pi / 180.0, TwistRad: -1.5 * math.Pi / 180.0, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
					},
				},
				{
					ID: "hstab", Name: "Horizontal Stabilizer", Role: "hstab", Symmetric: true,
					OriginCAD: math3d.Vec3{X: 1.06, Y: 0, Z: 0.03},
					Incidence: -1.5 * math.Pi / 180.0,
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 0.14, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0009"}},
						{SpanY: 0.28, Chord: 0.10, SweepRad: 4.0 * math.Pi / 180.0, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0009"}},
					},
				},
				{
					ID: "vstab", Name: "Vertical Fin", Role: "vstab", Symmetric: false,
					OriginCAD: math3d.Vec3{X: 1.04, Y: 0, Z: 0.03},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 0.16, Dihedral: 0.5 * math.Pi, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0009"}},
						{SpanY: 0.22, Chord: 0.10, SweepRad: 12.0 * math.Pi / 180.0, Dihedral: 0.5 * math.Pi, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0009"}},
					},
				},
			},
		},
	}
	if err := m.Finalize(); err != nil {
		tb.Fatalf("Finalize 2m-UAV: %v", err)
	}
	liv := livery.DefaultLivery()
	return &storage.ProjectBundle{
		Schema: storage.SchemaProjectBundle,
		Manifest: storage.ProjectManifest{
			Schema:       model.SchemaProject,
			Name:         m.Meta.Name,
			ActiveRev:    m.Revision,
			AircraftFile: "aircraft.json",
		},
		Aircraft: m,
		Hardware: hardware.DefaultLayoutForModel(m),
		Livery:   &liv,
		Settings: buildAllWave46Settings(tb),
		SavedAt:  time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC),
	}
}

func buildNaraX1Bundle(tb testing.TB) *storage.ProjectBundle {
	tb.Helper()
	naraPath := filepath.Join("..", "..", "examples", "nara-x1", "nara_x1.aperture")
	bundle, err := storage.LoadProjectBundleFile(naraPath)
	if err != nil {
		tb.Fatalf("LoadProjectBundleFile(%s): %v", naraPath, err)
	}
	if bundle.Settings == nil {
		bundle.Settings = make(map[string]string, len(allWave46SettingKeys))
	}
	for k, v := range buildAllWave46Settings(tb) {
		bundle.Settings[k] = v
	}
	return bundle
}

func readStorageRSSMB() float64 {
	data, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "VmRSS:") {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				if kb, err := strconv.ParseFloat(fields[1], 64); err == nil {
					return kb / 1024.0
				}
			}
		}
	}
	return 0
}

func percentileStorageMS(durs []time.Duration, q float64) float64 {
	if len(durs) == 0 {
		return 0
	}
	cp := make([]time.Duration, len(durs))
	copy(cp, durs)
	sort.Slice(cp, func(i, j int) bool { return cp[i] < cp[j] })
	if len(cp) == 1 {
		return float64(cp[0].Nanoseconds()) / 1e6
	}
	idx := int(math.Ceil(q*float64(len(cp)))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(cp) {
		idx = len(cp) - 1
	}
	return float64(cp[idx].Nanoseconds()) / 1e6
}

// TestProjectBundleWave46RoundTripFidelity verifies lossless Save -> Load round-trip
// fidelity across all 16 persisted Wave 4-6 settings structs for 2m-UAV and Nara-X1.
func TestProjectBundleWave46RoundTripFidelity(t *testing.T) {
	cases := []struct {
		name   string
		bundle *storage.ProjectBundle
	}{
		{"2m-UAV", build2mUAVBundle(t)},
		{"Nara-X1", buildNaraX1Bundle(t)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), tc.name+".aperture")
			if err := storage.SaveProjectBundleFile(path, tc.bundle); err != nil {
				t.Fatalf("SaveProjectBundleFile: %v", err)
			}
			loaded, err := storage.LoadProjectBundleFile(path)
			if err != nil {
				t.Fatalf("LoadProjectBundleFile: %v", err)
			}
			if loaded.Aircraft == nil || loaded.Aircraft.Revision != tc.bundle.Aircraft.Revision {
				t.Fatalf("revision mismatch: got %v want %v", loaded.Aircraft.Revision, tc.bundle.Aircraft.Revision)
			}
			if loaded.Manifest.Name != tc.bundle.Manifest.Name {
				t.Fatalf("manifest name mismatch: got %q want %q", loaded.Manifest.Name, tc.bundle.Manifest.Name)
			}
			for _, key := range allWave46SettingKeys {
				want := tc.bundle.Settings[key]
				got, ok := loaded.Settings[key]
				if !ok || got != want {
					t.Fatalf("setting %q round-trip mismatch: ok=%v len(got)=%d len(want)=%d", key, ok, len(got), len(want))
				}
			}
		})
	}
}

func runSaveBench(b *testing.B, bundle *storage.ProjectBundle) {
	b.Helper()
	outPath := filepath.Join(b.TempDir(), "bench.aperture")
	if err := storage.SaveProjectBundleFile(outPath, bundle); err != nil {
		b.Fatalf("warmup SaveProjectBundleFile: %v", err)
	}
	durs := make([]time.Duration, 0, b.N)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		t0 := time.Now()
		if err := storage.SaveProjectBundleFile(outPath, bundle); err != nil {
			b.Fatalf("SaveProjectBundleFile: %v", err)
		}
		durs = append(durs, time.Since(t0))
	}
	b.StopTimer()
	b.ReportMetric(percentileStorageMS(durs, 0.50), "p50_ms")
	b.ReportMetric(percentileStorageMS(durs, 0.95), "p95_ms")
	b.ReportMetric(percentileStorageMS(durs, 0.99), "p99_ms")
	b.ReportMetric(readStorageRSSMB(), "rss_mb")
}

func runLoadBench(b *testing.B, bundle *storage.ProjectBundle) {
	b.Helper()
	inPath := filepath.Join(b.TempDir(), "bench.aperture")
	if err := storage.SaveProjectBundleFile(inPath, bundle); err != nil {
		b.Fatalf("setup SaveProjectBundleFile: %v", err)
	}
	if _, err := storage.LoadProjectBundleFile(inPath); err != nil {
		b.Fatalf("warmup LoadProjectBundleFile: %v", err)
	}
	durs := make([]time.Duration, 0, b.N)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		t0 := time.Now()
		loaded, err := storage.LoadProjectBundleFile(inPath)
		if err != nil {
			b.Fatalf("LoadProjectBundleFile: %v", err)
		}
		if loaded == nil || len(loaded.Settings) < len(allWave46SettingKeys) {
			b.Fatalf("loaded bundle incomplete: settings=%d", len(loaded.Settings))
		}
		durs = append(durs, time.Since(t0))
	}
	b.StopTimer()
	b.ReportMetric(percentileStorageMS(durs, 0.50), "p50_ms")
	b.ReportMetric(percentileStorageMS(durs, 0.95), "p95_ms")
	b.ReportMetric(percentileStorageMS(durs, 0.99), "p99_ms")
	b.ReportMetric(readStorageRSSMB(), "rss_mb")
}

func BenchmarkProjectSave_2mUAV(b *testing.B) {
	runSaveBench(b, build2mUAVBundle(b))
}

func BenchmarkProjectLoad_2mUAV(b *testing.B) {
	runLoadBench(b, build2mUAVBundle(b))
}

func BenchmarkProjectSave_NaraX1(b *testing.B) {
	runSaveBench(b, buildNaraX1Bundle(b))
}

func BenchmarkProjectLoad_NaraX1(b *testing.B) {
	runLoadBench(b, buildNaraX1Bundle(b))
}
