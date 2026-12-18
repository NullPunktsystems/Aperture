package cad_test

import (
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/blueprint/bridge"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/cad"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/nesting"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/storage"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

type exportBenchTarget struct {
	name string
	m    *model.AircraftModel
	hw   *hardware.HardwareLayout
}

func build2mUAVModel(tb testing.TB) *model.AircraftModel {
	tb.Helper()
	m := &model.AircraftModel{
		Schema: model.SchemaAircraft,
		Meta: model.AircraftMetadata{
			ID:             "EXPLORER2M",
			Name:           "Explorer-2M UAV",
			Classification: "uav",
		},
		Ref: model.ReferenceGeom{
			SRef:   0.42,
			BRef:   2.0,
			CRef:   0.21,
			MRCCAD: math3d.Vec3{X: 0.40},
		},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{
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
			},
			Wings: []model.WingSpec{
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
				{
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
				{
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
			},
			Controls: []model.ControlSurfaceSpec{
				{ID: "aileron", ParentID: "main_wing", Type: "aileron", EtaIn: 0.55, EtaOut: 0.92, HingeFracIn: 0.75, HingeFracOut: 0.75, Symmetric: true, AntiSym: true},
				{ID: "elevator", ParentID: "hstab", Type: "elevator", EtaIn: 0.10, EtaOut: 0.90, HingeFracIn: 0.70, HingeFracOut: 0.70, Symmetric: true},
			},
		},
		Propulsion: []model.PropulsionSpec{
			{
				ID:   "tractor_motor",
				Name: "650W Brushless Tractor",
				Type: "electric",
			},
		},
	}
	if err := m.Finalize(); err != nil {
		tb.Fatalf("Finalize 2m-UAV: %v", err)
	}
	return m
}

func loadNaraX1Model(tb testing.TB) (*model.AircraftModel, *hardware.HardwareLayout) {
	tb.Helper()
	naraPath := filepath.Join("..", "..", "..", "examples", "nara-x1", "nara_x1.aperture")
	bundle, err := storage.LoadProjectBundleFile(naraPath)
	if err != nil {
		tb.Fatalf("LoadProjectBundleFile(%s): %v", naraPath, err)
	}
	return bundle.Aircraft, bundle.Hardware
}

func exportBenchTargets(tb testing.TB) []exportBenchTarget {
	tb.Helper()
	uav := build2mUAVModel(tb)
	naraM, naraHW := loadNaraX1Model(tb)
	return []exportBenchTarget{
		{name: "2m-UAV", m: uav, hw: hardware.DefaultLayoutForModel(uav)},
		{name: "Nara-X1", m: naraM, hw: naraHW},
	}
}

func readRSSMB() float64 {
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

func percentileMS(durs []time.Duration, q float64) float64 {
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

func runExportTimed(b *testing.B, fn func() int) {
	b.Helper()
	// Warmup outside timer.
	if n := fn(); n <= 0 {
		b.Fatalf("warmup produced empty output (%d bytes)", n)
	}
	runtime.GC()
	var msBefore runtime.MemStats
	runtime.ReadMemStats(&msBefore)

	durs := make([]time.Duration, 0, b.N)
	var peakHeapDelta uint64
	var lastBytes int

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		t0 := time.Now()
		lastBytes = fn()
		durs = append(durs, time.Since(t0))
		if lastBytes <= 0 {
			b.Fatalf("iter %d produced empty output", i)
		}
		var msCur runtime.MemStats
		runtime.ReadMemStats(&msCur)
		if msCur.HeapAlloc > msBefore.HeapAlloc {
			if delta := msCur.HeapAlloc - msBefore.HeapAlloc; delta > peakHeapDelta {
				peakHeapDelta = delta
			}
		}
	}
	b.StopTimer()

	b.ReportMetric(percentileMS(durs, 0.50), "p50_ms")
	b.ReportMetric(percentileMS(durs, 0.95), "p95_ms")
	b.ReportMetric(percentileMS(durs, 0.99), "p99_ms")
	b.ReportMetric(readRSSMB(), "rss_mb")
	b.ReportMetric(float64(peakHeapDelta)/(1024*1024), "heap_mb")
}

func BenchmarkExport_STEP_AP242(b *testing.B) {
	for _, tgt := range exportBenchTargets(b) {
		b.Run(tgt.name, func(b *testing.B) {
			opts := cad.STEPExportOptions{
				IncludeNURBSPatches:   true,
				IncludeControlCutouts: true,
				Hardware:              tgt.hw,
			}
			runExportTimed(b, func() int {
				out, err := cad.ExportSTEPAP242Extended(tgt.m, opts)
				if err != nil {
					b.Fatalf("ExportSTEPAP242Extended: %v", err)
				}
				return len(out)
			})
		})
	}
}

func BenchmarkExport_DXF_RibsBulkheads(b *testing.B) {
	for _, tgt := range exportBenchTargets(b) {
		b.Run(tgt.name, func(b *testing.B) {
			runExportTimed(b, func() int {
				out, err := bridge.ExportModelDXF1To1(tgt.m)
				if err != nil {
					b.Fatalf("ExportModelDXF1To1: %v", err)
				}
				return len(out)
			})
		})
	}
}

func BenchmarkExport_STL_3MF_glTF(b *testing.B) {
	for _, tgt := range exportBenchTargets(b) {
		b.Run(tgt.name+"/STL", func(b *testing.B) {
			runExportTimed(b, func() int {
				out, err := cad.ExportSTL(tgt.m)
				if err != nil {
					b.Fatalf("ExportSTL: %v", err)
				}
				return len(out)
			})
		})
		b.Run(tgt.name+"/3MF", func(b *testing.B) {
			runExportTimed(b, func() int {
				out, err := cad.Export3MF(tgt.m)
				if err != nil {
					b.Fatalf("Export3MF: %v", err)
				}
				return len(out)
			})
		})
		b.Run(tgt.name+"/glTF", func(b *testing.B) {
			runExportTimed(b, func() int {
				out, err := cad.ExportGLTF(tgt.m)
				if err != nil {
					b.Fatalf("ExportGLTF: %v", err)
				}
				return len(out)
			})
		})
	}
}

func BenchmarkExport_CNCNesting(b *testing.B) {
	for _, tgt := range exportBenchTargets(b) {
		b.Run(tgt.name, func(b *testing.B) {
			stock := nesting.StockSheet{
				Name:          "CNC_Ply_2440x1220",
				WidthMM:       2440.0,
				HeightMM:      1220.0,
				EdgeMarginMM:  10.0,
				PartSpacingMM: 6.0,
				KerfMM:        1.5,
			}
			if tgt.name == "Nara-X1" {
				// Full-scale Nara-X1 ribs/bulkheads require larger industrial sheet stock.
				stock.WidthMM = 6000.0
				stock.HeightMM = 3000.0
			}
			kitOpts := nesting.KitExtractOptions{
				RibsPerHalfWing: 6,
				StringerWidthMM: 4.0,
				StringerDepthMM: 3.0,
				SparSlotWidthMM: 6.0,
				DefaultGrain:    nesting.GrainLock0Or180,
			}
			runExportTimed(b, func() int {
				parts, err := nesting.ExtractKitPartsFromModel(tgt.m, kitOpts)
				if err != nil {
					b.Fatalf("ExtractKitPartsFromModel: %v", err)
				}
				plan, err := nesting.NestKitParts(parts, stock)
				if err != nil {
					b.Fatalf("NestKitParts: %v", err)
				}
				totalBytes := 0
				for sIdx := range plan.Sheets {
					dxf, err := nesting.ExportNestedSheetDXF(plan, sIdx)
					if err != nil {
						b.Fatalf("ExportNestedSheetDXF(%d): %v", sIdx, err)
					}
					totalBytes += len(dxf)
				}
				return totalBytes
			})
		})
	}
}

func BenchmarkExport_LWPLA_3MF(b *testing.B) {
	for _, tgt := range exportBenchTargets(b) {
		b.Run(tgt.name, func(b *testing.B) {
			if len(tgt.m.Geometry.Wings) == 0 {
				b.Fatalf("%s has no wings", tgt.name)
			}
			stations := nesting.ShellLoftFromWing(tgt.m.Geometry.Wings[0])
			// Scale bed height proportionally so Nara-X1 (large span) splits into ~5 sections like a 2m UAV.
			maxZ := 0.0
			for _, st := range stations {
				if st.ZMM > maxZ {
					maxZ = st.ZMM
				}
			}
			bedZ := 220.0
			if maxZ > 1200.0 {
				bedZ = maxZ / 4.5
			}
			spec := nesting.ShellSlicerSpec{
				Name:               tgt.name + "_wing_lwpla",
				Stations:           stations,
				WallThicknessMM:    0.6,
				WebThicknessMM:     0.6,
				MaxBedZMM:          bedZ,
				BaffleMode:         nesting.BaffleDiagonalLattice,
				AlignmentPins:      true,
				PinDiameterMM:      3.0,
				PinHeightMM:        8.0,
				PinClearanceMM:     0.15,
				LayersPerSection:   12,
				ZeroEachSectionBed: true,
			}
			runExportTimed(b, func() int {
				secs, err := nesting.GeneratePrintableShellSections(spec)
				if err != nil {
					b.Fatalf("GeneratePrintableShellSections: %v", err)
				}
				tmf, err := nesting.ExportShell3MF(tgt.name+" LW-PLA Wing", secs, map[string]string{
					"Material": "LW-PLA",
					"Model":    tgt.name,
				})
				if err != nil {
					b.Fatalf("ExportShell3MF: %v", err)
				}
				return len(tmf)
			})
		})
	}
}
