package scene

import (
	"fmt"
	"math"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func readLinuxProcMemMB() (rssMB, hwmMB float64) {
	data, err := os.ReadFile("/proc/self/status")
	if err != nil {
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		sysMB := float64(ms.Sys) / (1024.0 * 1024.0)
		return sysMB, sysMB
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "VmRSS:") {
			rssMB = parseStatusKBToMB(line)
		} else if strings.HasPrefix(line, "VmHWM:") {
			hwmMB = parseStatusKBToMB(line)
		}
	}
	return rssMB, hwmMB
}

func parseStatusKBToMB(line string) float64 {
	fields := strings.Fields(line)
	if len(fields) < 2 {
		return 0
	}
	kb, err := strconv.ParseFloat(fields[1], 64)
	if err != nil {
		return 0
	}
	return kb / 1024.0
}

func reportScenePercentiles(b *testing.B, samples []float64, includePeakMem bool) {
	b.Helper()
	if len(samples) == 0 {
		return
	}
	slices.Sort(samples)
	pct := func(p float64) float64 {
		idx := int(math.Ceil(p*float64(len(samples)))) - 1
		if idx < 0 {
			idx = 0
		}
		if idx >= len(samples) {
			idx = len(samples) - 1
		}
		return samples[idx]
	}
	b.ReportMetric(pct(0.50), "p50_ms")
	b.ReportMetric(pct(0.95), "p95_ms")
	b.ReportMetric(pct(0.99), "p99_ms")
	rssMB, hwmMB := readLinuxProcMemMB()
	b.ReportMetric(rssMB, "rss_mb")
	if includePeakMem {
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		b.ReportMetric(float64(ms.HeapAlloc)/(1024.0*1024.0), "heap_mb")
		b.ReportMetric(hwmMB, "hwm_mb")
	}
}

func makeSyntheticFuselage(id, name, role string, origin math3d.Vec3, length, maxW, maxH float64, nSec int) model.FuselageSpec {
	if nSec < 4 {
		nSec = 4
	}
	secs := make([]model.FuselageSection, nSec)
	for i := 0; i < nSec; i++ {
		t := float64(i) / float64(nSec-1)
		// Smooth teardrop profile.
		profile := math.Sin(math.Pi * math.Pow(t, 0.72))
		w := math.Max(0.04*maxW, maxW*profile)
		h := math.Max(0.04*maxH, maxH*profile)
		if i == 0 || i == nSec-1 {
			w = 0.02 * maxW
			h = 0.02 * maxH
		}
		secs[i] = model.FuselageSection{
			StationX: t * length,
			CenterZ:  0.04 * maxH * math.Sin(math.Pi*t),
			Width:    w,
			Height:   h,
			Shape:    "superellipse",
			ExpTop:   2.2,
			ExpBot:   2.0,
		}
	}
	return model.FuselageSpec{
		ID:        id,
		Name:      name,
		Role:      role,
		OriginCAD: origin,
		Sections:  secs,
	}
}

func makeSyntheticWing(id, name, role string, origin math3d.Vec3, halfSpan, rootChord, tipChord, sweepDeg, dihedralDeg float64, symmetric, fuelTank bool, nSec int) model.WingSpec {
	if nSec < 2 {
		nSec = 2
	}
	secs := make([]model.WingSection, nSec)
	sweepRad := sweepDeg * math.Pi / 180.0
	dihedRad := dihedralDeg * math.Pi / 180.0
	for i := 0; i < nSec; i++ {
		t := float64(i) / float64(nSec-1)
		secs[i] = model.WingSection{
			SpanY:     t * halfSpan,
			Chord:     rootChord*(1.0-t) + tipChord*t,
			SweepRad:  sweepRad,
			Dihedral:  dihedRad,
			SweepFrac: 0.25,
			Airfoil:   model.AirfoilSpec{Type: "naca4", Code: "2412"},
		}
	}
	return model.WingSpec{
		ID:        id,
		Name:      name,
		Role:      role,
		Symmetric: symmetric,
		FuelTank:  fuelTank,
		OriginCAD: origin,
		Sections:  secs,
	}
}

func makeSyntheticNacelle(id, name string, origin math3d.Vec3, length, maxDia float64, symmetric bool) model.NacelleSpec {
	return model.NacelleSpec{
		ID:         id,
		Name:       name,
		OriginCAD:  origin,
		Length:     length,
		InletDia:   0.82 * maxDia,
		MaxDia:     maxDia,
		ExitDia:    0.72 * maxDia,
		InletType:  "pitot",
		NozzleType: "convergent",
		Symmetric:  symmetric,
	}
}

// buildMultiPartAircraft builds a realistic synthetic AircraftModel with exact
// nComponents total geometric components (fuselages, pods/booms/tanks/fairings,
// main/aux wings, tails, winglets, nacelles) plus articulated control surfaces.
func buildMultiPartAircraft(nComponents int) *model.AircraftModel {
	m := &model.AircraftModel{
		Meta: model.AircraftMetadata{
			Name: fmt.Sprintf("MultiPart_%d", nComponents),
		},
		Revision: model.RevisionID(fmt.Sprintf("rev-mp-%d", nComponents)),
	}

	// Core airframe (6 base components): fuselage, cockpit canopy, main wing, hstab, vstab, twin nacelles.
	m.Geometry.Fuselages = append(m.Geometry.Fuselages,
		makeSyntheticFuselage("fuse_main", "Main Fuselage", "fuselage", math3d.Vec3{}, 22.0, 2.8, 3.0, 9),
		makeSyntheticFuselage("canopy_main", "Cockpit Canopy", "canopy", math3d.Vec3{X: 2.2, Z: 1.15}, 4.2, 1.35, 0.85, 6),
	)
	m.Geometry.Wings = append(m.Geometry.Wings,
		makeSyntheticWing("wing_main", "Main Wing", "main_wing", math3d.Vec3{X: 7.5, Y: 0, Z: -0.2}, 11.5, 4.2, 1.4, 24, 5, true, true, 4),
		makeSyntheticWing("hstab_main", "Horizontal Tail", "hstab", math3d.Vec3{X: 18.2, Y: 0, Z: 0.3}, 4.2, 2.0, 0.9, 28, 3, true, false, 3),
		makeSyntheticWing("vstab_main", "Vertical Tail", "vstab", math3d.Vec3{X: 17.6, Y: 0, Z: 1.2}, 3.6, 2.8, 1.1, 34, 90, false, false, 3),
	)
	m.Geometry.Nacelles = append(m.Geometry.Nacelles,
		makeSyntheticNacelle("nac_main_0", "Main Nacelle Pair", math3d.Vec3{X: 8.6, Y: 3.4, Z: -0.85}, 3.4, 1.25, true),
	)
	m.Geometry.Controls = append(m.Geometry.Controls,
		model.ControlSurfaceSpec{ID: "flap_in", ParentID: "wing_main", Type: "flap", EtaIn: 0.12, EtaOut: 0.52, HingeFracIn: 0.72, HingeFracOut: 0.72, Symmetric: true},
		model.ControlSurfaceSpec{ID: "ail_out", ParentID: "wing_main", Type: "aileron", EtaIn: 0.58, EtaOut: 0.92, HingeFracIn: 0.75, HingeFracOut: 0.75, AntiSym: true},
		model.ControlSurfaceSpec{ID: "elev_main", ParentID: "hstab_main", Type: "elevator", EtaIn: 0.10, EtaOut: 0.90, HingeFracIn: 0.70, HingeFracOut: 0.70, Symmetric: true},
		model.ControlSurfaceSpec{ID: "rud_main", ParentID: "vstab_main", Type: "rudder", EtaIn: 0.10, EtaOut: 0.90, HingeFracIn: 0.70, HingeFracOut: 0.70},
	)

	// Fill remaining components deterministically across external fuel tanks,
	// landing-gear fairings/pods, auxiliary fins/strakes/winglets, and nacelles.
	count := len(m.Geometry.Fuselages) + len(m.Geometry.Wings) + len(m.Geometry.Nacelles)
	idx := 0
	for count < nComponents {
		slot := idx % 4
		yOff := 1.4 + float64(idx%8)*1.05
		xOff := 4.0 + float64(idx%10)*1.3
		switch slot {
		case 0: // External fuel tank / gear fairing pod
			role := "pod"
			if idx%8 == 0 {
				role = "gear_fairing"
			}
			f := makeSyntheticFuselage(
				fmt.Sprintf("pod_%d", idx),
				fmt.Sprintf("External Tank/Fairing %d", idx),
				role,
				math3d.Vec3{X: xOff, Y: yOff, Z: -0.95},
				3.2, 0.55, 0.55, 6,
			)
			m.Geometry.Fuselages = append(m.Geometry.Fuselages, f)
		case 1: // Auxiliary winglet / pylon / strake / canard
			w := makeSyntheticWing(
				fmt.Sprintf("aux_wing_%d", idx),
				fmt.Sprintf("Aux Aero Surface %d", idx),
				"winglet",
				math3d.Vec3{X: xOff, Y: yOff, Z: 0.25},
				1.35, 1.1, 0.55, 22, 65, false, idx%3 == 0, 3,
			)
			m.Geometry.Wings = append(m.Geometry.Wings, w)
		case 2: // Secondary nacelle / intake pod
			n := makeSyntheticNacelle(
				fmt.Sprintf("nac_aux_%d", idx),
				fmt.Sprintf("Aux Nacelle %d", idx),
				math3d.Vec3{X: xOff, Y: yOff, Z: -0.65},
				2.1, 0.62, false,
			)
			m.Geometry.Nacelles = append(m.Geometry.Nacelles, n)
		case 3: // Dorsal/ventral fairing or boom
			f := makeSyntheticFuselage(
				fmt.Sprintf("boom_%d", idx),
				fmt.Sprintf("Structural Boom %d", idx),
				"fuselage",
				math3d.Vec3{X: xOff, Y: -yOff, Z: -0.35},
				4.5, 0.48, 0.52, 6,
			)
			m.Geometry.Fuselages = append(m.Geometry.Fuselages, f)
		}
		idx++
		count++
	}

	return m
}

// buildHighRes100kAircraft constructs a realistic multi-part aircraft whose
// standard scene tessellation exceeds 100,000 triangles.
func buildHighRes100kAircraft() *model.AircraftModel {
	m := buildMultiPartAircraft(30)
	// Increase axial station density on primary fuselages and wings so total
	// tessellation cleanly exceeds 100k triangles with valid smooth geometry.
	m.Geometry.Fuselages[0] = makeSyntheticFuselage("fuse_main_hr", "HighRes Main Fuselage", "fuselage", math3d.Vec3{}, 28.0, 3.4, 3.6, 16)
	m.Geometry.Wings[0] = makeSyntheticWing("wing_main_hr", "HighRes Main Wing", "main_wing", math3d.Vec3{X: 9.0, Y: 0, Z: -0.2}, 15.0, 5.0, 1.4, 26, 5, true, true, 6)
	m.Geometry.Controls[0].ParentID = "wing_main_hr"
	m.Geometry.Controls[1].ParentID = "wing_main_hr"
	return m
}

func benchMultiPartFullRebuild(b *testing.B, nComponents, workers int) {
	base := buildMultiPartAircraft(nComponents)
	defl := ControlDeflections{FlapDeg: 14, AileronDeg: 6, ElevatorDeg: -4, RudderDeg: 5}
	samples := make([]float64, 0, b.N)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		ResetPreviewComponentCache()
		m := cloneAircraftForBench(b, base)
		delta := float64(i%1000+1) * 1e-5
		for fi := range m.Geometry.Fuselages {
			m.Geometry.Fuselages[fi].OriginCAD.X += delta
		}
		for wi := range m.Geometry.Wings {
			m.Geometry.Wings[wi].OriginCAD.X += delta
		}
		for ni := range m.Geometry.Nacelles {
			m.Geometry.Nacelles[ni].OriginCAD.X += delta
		}
		b.StartTimer()

		t0 := time.Now()
		mb := BuildAircraftPreviewMeshWithWorkers(m, defl, nil, workers)
		elapsedMs := float64(time.Since(t0).Nanoseconds()) / 1e6
		samples = append(samples, elapsedMs)
		if mb.TriangleCount() == 0 {
			b.Fatal("empty mesh")
		}
	}
	b.StopTimer()
	reportScenePercentiles(b, samples, false)
}

func benchMultiPartIncremental(b *testing.B, nComponents int) {
	base := buildMultiPartAircraft(nComponents)
	defl := ControlDeflections{FlapDeg: 14, AileronDeg: 6, ElevatorDeg: -4, RudderDeg: 5}
	ResetPreviewComponentCache()
	m := cloneAircraftForBench(b, base)
	// Warm up component cache so N-1 components hit cache on each single-part edit.
	if warm := BuildAircraftPreviewMeshWithControls(m, defl); warm.TriangleCount() == 0 {
		b.Fatal("empty warm mesh")
	}

	origChord := m.Geometry.Wings[0].Sections[len(m.Geometry.Wings[0].Sections)-1].Chord
	samples := make([]float64, 0, b.N)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		m.Geometry.Wings[0].Sections[len(m.Geometry.Wings[0].Sections)-1].Chord = origChord + float64(i+1)*1e-4
		t0 := time.Now()
		mb := BuildAircraftPreviewMeshWithControls(m, defl)
		elapsedMs := float64(time.Since(t0).Nanoseconds()) / 1e6
		samples = append(samples, elapsedMs)
		if mb.TriangleCount() == 0 {
			b.Fatal("empty incremental mesh")
		}
	}
	b.StopTimer()
	reportScenePercentiles(b, samples, false)
}

func BenchmarkMultiPart_FullRebuild_10(b *testing.B)  { benchMultiPartFullRebuild(b, 10, 0) }
func BenchmarkMultiPart_FullRebuild_25(b *testing.B)  { benchMultiPartFullRebuild(b, 25, 0) }
func BenchmarkMultiPart_FullRebuild_50(b *testing.B)  { benchMultiPartFullRebuild(b, 50, 0) }
func BenchmarkMultiPart_Incremental_10(b *testing.B)  { benchMultiPartIncremental(b, 10) }
func BenchmarkMultiPart_Incremental_25(b *testing.B)  { benchMultiPartIncremental(b, 25) }
func BenchmarkMultiPart_Incremental_50(b *testing.B)  { benchMultiPartIncremental(b, 50) }

func BenchmarkMultiPart_ParallelGate(b *testing.B) {
	for _, n := range []int{10, 25, 50} {
		b.Run(fmt.Sprintf("Seq_%d", n), func(b *testing.B) {
			benchMultiPartFullRebuild(b, n, 1)
		})
		b.Run(fmt.Sprintf("Par_%d", n), func(b *testing.B) {
			benchMultiPartFullRebuild(b, n, 0)
		})
	}
}

func BenchmarkHighResTessellation_100kTris(b *testing.B) {
	base := buildHighRes100kAircraft()
	defl := ControlDeflections{FlapDeg: 18, AileronDeg: 8, ElevatorDeg: -5, RudderDeg: 6}

	// Verify triangle count >= 100,000 before timing.
	ResetPreviewComponentCache()
	checkMB := BuildAircraftPreviewMeshWithControls(base, defl)
	triCount := checkMB.TriangleCount()
	if triCount < 100000 {
		b.Fatalf("expected >= 100,000 triangles, got %d", triCount)
	}

	samples := make([]float64, 0, b.N)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		ResetPreviewComponentCache()
		m := cloneAircraftForBench(b, base)
		m.Geometry.Fuselages[0].OriginCAD.X += float64(i%100+1) * 1e-5
		b.StartTimer()

		t0 := time.Now()
		mb := BuildAircraftPreviewMeshWithControls(m, defl)
		RecalcSmoothNormals(mb, 0)
		elapsedMs := float64(time.Since(t0).Nanoseconds()) / 1e6
		samples = append(samples, elapsedMs)
		if mb.TriangleCount() < 100000 {
			b.Fatalf("unexpected triangle count: %d", mb.TriangleCount())
		}
	}
	b.StopTimer()
	b.ReportMetric(float64(triCount), "tris")
	reportScenePercentiles(b, samples, true)
}

func TestMultiPartParallelDeterminism(t *testing.T) {
	defl := ControlDeflections{FlapDeg: 15, AileronDeg: 8, ElevatorDeg: -5, RudderDeg: 6}
	for _, n := range []int{10, 25, 50} {
		t.Run(fmt.Sprintf("components_%d", n), func(t *testing.T) {
			m := buildMultiPartAircraft(n)
			ResetPreviewComponentCache()
			seq := BuildAircraftPreviewMeshWithWorkers(m, defl, nil, 1)
			if seq.TriangleCount() == 0 {
				t.Fatalf("empty sequential mesh for %d components", n)
			}
			ResetPreviewComponentCache()
			par := BuildAircraftPreviewMeshWithWorkers(m, defl, nil, 0)
			assertMeshBuffersBitIdentical(t, fmt.Sprintf("multipart_%d", n), par, seq)
		})
	}
}
