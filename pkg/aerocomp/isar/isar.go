// Package isar implements Aperture's Ansys HFSS SBR+-Class 2D Range-Doppler
// ISAR (Inverse Synthetic Aperture Radar) Scatterer Imaging engine:
//   - Synthesizes coherent complex monostatic radar returns S(f_m, phi_n)
//     directly from Aperture's pkg/radar/rcs BVH using Gordon Physical Optics (PO),
//     multi-bounce Shooting-and-Bouncing Rays (SBR), and Ufimtsev PTD diffraction
//     over a synthetic frequency bandwidth Delta_f and aspect aperture Delta_phi
//   - 2D coherent Hann-windowed Fourier / Range-Doppler focusing (pure-Go FFT)
//     producing a calibrated [Ny][Nx]float64 dBsm image
//   - Sub-pixel peak extraction and 3D CAD back-projection of the top K brightest
//     scattering centers (X_cad, Y_cad, Z_cad, IntensityDBSM, ComponentHint).
package isar

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/cmplx"
	"runtime"
	"sort"
	"sync"

	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/radar/ram"
	"github.com/NullPunktsystems/Aperture/pkg/radar/rcs"
)

const speedOfLight = 299792458.0

// Config configures a 2D Range-Doppler ISAR image synthesis.
type Config struct {
	CenterFreqHz   float64           // Center carrier frequency f_c [Hz] (default 10 GHz)
	BandwidthHz    float64           // Synthetic frequency bandwidth Delta_f [Hz] (default 1.5 GHz -> 0.10 m range res)
	CenterAzDeg    float64           // Center look azimuth [deg] (0 = nose-on)
	ElDeg          float64           // Look elevation [deg]
	ApertureDeg    float64           // Synthetic aspect angle aperture Delta_phi [deg] (default 8.0 deg)
	NFreq          int               // Frequency samples (default 64, power of 2 recommended)
	NAspect        int               // Aspect angle samples (default 64, power of 2 recommended)
	ZeroPadFactor  int               // Optional FFT zero-padding factor (1 = native, 2 = 2x)
	TopK           int               // Number of brightest scattering centers to extract (default 8)
	TargetCenter   *math3d.Vec3      // Phase reference center in CAD frame (nil => BVH RootBBox center)
	ComponentNames map[uint32]string // Optional ComponentID -> human-readable name for ComponentHint
	UseHannWindow  bool              // Apply 2D separable Hann window (default true)
	ParallelWorkers int              // Concurrent workers (0 = NumCPU)
}

// DefaultConfig returns a standard X-band (10 GHz, 1.5 GHz BW, 8 deg aperture) ISAR configuration.
func DefaultConfig() Config {
	return Config{
		CenterFreqHz:  10e9,
		BandwidthHz:   1.5e9,
		CenterAzDeg:   0.0,
		ElDeg:         0.0,
		ApertureDeg:   8.0,
		NFreq:         64,
		NAspect:       64,
		ZeroPadFactor: 1,
		TopK:          8,
		UseHannWindow: true,
	}
}

func (c Config) normalized() Config {
	if c.CenterFreqHz <= 0 {
		c.CenterFreqHz = 10e9
	}
	if c.BandwidthHz <= 0 {
		c.BandwidthHz = 1.5e9
	}
	if c.ApertureDeg <= 0 {
		c.ApertureDeg = 8.0
	}
	if c.NFreq < 8 {
		c.NFreq = 64
	}
	if c.NAspect < 8 {
		c.NAspect = 64
	}
	if c.ZeroPadFactor < 1 {
		c.ZeroPadFactor = 1
	}
	if c.TopK <= 0 {
		c.TopK = 8
	}
	if c.ParallelWorkers <= 0 {
		c.ParallelWorkers = runtime.NumCPU()
		if c.ParallelWorkers < 1 {
			c.ParallelWorkers = 1
		}
	}
	return c
}

// PointScatterer represents an idealized point target in CAD coordinates for
// analytical validation and synthetic radar calibration.
type PointScatterer struct {
	PosCAD        math3d.Vec3
	RCSM2         float64 // Monostatic RCS [m^2]
	PhaseRad      float64 // Intrinsic reflection phase [rad]
	ComponentHint string
}

// ScatteringCenter identifies a localized radar hot spot extracted from the 2D ISAR image.
type ScatteringCenter struct {
	Rank          int     `json:"rank"`
	DownRangeM    float64 `json:"down_range_m"`   // Relative to TargetCenter (+ away from radar)
	CrossRangeM   float64 `json:"cross_range_m"`  // Relative to TargetCenter (+ along u_cross)
	XCAD          float64 `json:"x_cad_m"`
	YCAD          float64 `json:"y_cad_m"`
	ZCAD          float64 `json:"z_cad_m"`
	IntensityM2   float64 `json:"intensity_m2"`
	IntensityDBSM float64 `json:"intensity_dbsm"`
	ComponentHint string  `json:"component_hint"`
}

// Image holds the focused 2D Down-Range x Cross-Range ISAR scatterer image and extracted hot spots.
type Image struct {
	CenterFreqHz   float64            `json:"center_freq_hz"`
	BandwidthHz    float64            `json:"bandwidth_hz"`
	CenterAzDeg    float64            `json:"center_az_deg"`
	ElDeg          float64            `json:"el_deg"`
	ApertureDeg    float64            `json:"aperture_deg"`
	RangeResM      float64            `json:"range_res_m"`      // c / (2 * Bandwidth)
	CrossRangeResM float64            `json:"cross_range_res_m"` // lambda_c / (2 * ApertureRad * cos(el))
	TargetCenter   math3d.Vec3        `json:"target_center_cad"`
	DownRangeAxisM []float64          `json:"down_range_axis_m"`  // len = Nx (columns)
	CrossRangeAxis []float64          `json:"cross_range_axis_m"` // len = Ny (rows)
	ImageDBSM      [][]float64        `json:"image_dbsm"`         // [Ny][Nx] in dBsm
	ImageComplex   [][]complex128     `json:"-"`                  // [Ny][Nx] focused complex amplitude
	PeakDBSM       float64            `json:"peak_dbsm"`
	Hotspots       []ScatteringCenter `json:"hotspots"`
}

// isarFrame returns the unit look vector k0 (toward radar), down-range axis (+ away from radar),
// cross-range unit vector uCross, and elevation cosine for (azRad, elRad).
func isarFrame(azRad, elRad float64) (k0, uDown, uCross math3d.Vec3, cosEl float64) {
	k0 = rcs.LookDirCAD(azRad, elRad)
	uDown = k0.Neg()
	cosEl = math.Cos(elRad)
	if math.Abs(cosEl) < 1e-4 {
		cosEl = 1e-4
	}
	// d(LookDirCAD)/d(az) = (cosEl*sin(az), cosEl*cos(az), 0) = cosEl * (sin(az), cos(az), 0).
	uCross = math3d.Vec3{X: math.Sin(azRad), Y: math.Cos(azRad), Z: 0}.Normalized()
	return k0, uDown, uCross, cosEl
}

// Synthesize generates a 2D Range-Doppler ISAR image directly from an Aperture rcs.Solver
// by coherently evaluating PO + SBR + PTD returns across the synthetic (frequency, aspect) grid.
func Synthesize(ctx context.Context, solver *rcs.Solver, cfg Config) (*Image, error) {
	if solver == nil || solver.BVH == nil || len(solver.BVH.Tris) == 0 {
		return nil, errors.New("isar: solver has empty BVH")
	}
	cfg = cfg.normalized()

	center := solver.BVH.RootBBox.Center()
	if cfg.TargetCenter != nil {
		center = *cfg.TargetCenter
	}

	az0Rad := cfg.CenterAzDeg * math.Pi / 180.0
	elRad := cfg.ElDeg * math.Pi / 180.0
	apRad := cfg.ApertureDeg * math.Pi / 180.0

	df := cfg.BandwidthHz / float64(cfg.NFreq)
	dPhi := apRad / float64(cfg.NAspect)
	fStart := cfg.CenterFreqHz - 0.5*float64(cfg.NFreq)*df
	phiStart := az0Rad - 0.5*float64(cfg.NAspect)*dPhi

	// Raw coherent data matrix S[nAspect][nFreq].
	raw := make([][]complex128, cfg.NAspect)
	for n := range raw {
		raw[n] = make([]complex128, cfg.NFreq)
	}

	// Parallelize across aspect angles (each aspect evaluates all frequencies with shared visibility).
	jobs := make(chan int, cfg.NAspect)
	for n := 0; n < cfg.NAspect; n++ {
		jobs <- n
	}
	close(jobs)

	var wg sync.WaitGroup
	var errMu sync.Mutex
	var firstErr error
	workers := cfg.ParallelWorkers
	if workers > cfg.NAspect {
		workers = cfg.NAspect
	}
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for n := range jobs {
				if ctx != nil && ctx.Err() != nil {
					errMu.Lock()
					if firstErr == nil {
						firstErr = ctx.Err()
					}
					errMu.Unlock()
					return
				}
				az := phiStart + float64(n)*dPhi
				evaluateAspectFreqSweep(solver, az, elRad, center, fStart, df, cfg.NFreq, raw[n])
			}
		}()
	}
	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}

	img := focus2D(raw, cfg, center)
	img.Hotspots = extractHotspots(img, solver.BVH, cfg)
	return img, nil
}

// SynthesizeFromScatterers synthesizes an exact 2D ISAR image from idealized point scatterers
// (useful for resolution/focusing calibration and synthetic benchmarks).
func SynthesizeFromScatterers(scatterers []PointScatterer, cfg Config) (*Image, error) {
	if len(scatterers) == 0 {
		return nil, errors.New("isar: empty scatterer list")
	}
	cfg = cfg.normalized()

	var center math3d.Vec3
	if cfg.TargetCenter != nil {
		center = *cfg.TargetCenter
	}

	az0Rad := cfg.CenterAzDeg * math.Pi / 180.0
	elRad := cfg.ElDeg * math.Pi / 180.0
	apRad := cfg.ApertureDeg * math.Pi / 180.0

	df := cfg.BandwidthHz / float64(cfg.NFreq)
	dPhi := apRad / float64(cfg.NAspect)
	fStart := cfg.CenterFreqHz - 0.5*float64(cfg.NFreq)*df
	phiStart := az0Rad - 0.5*float64(cfg.NAspect)*dPhi

	raw := make([][]complex128, cfg.NAspect)
	for n := 0; n < cfg.NAspect; n++ {
		raw[n] = make([]complex128, cfg.NFreq)
		az := phiStart + float64(n)*dPhi
		kInc := rcs.LookDirCAD(az, elRad)
		for m := 0; m < cfg.NFreq; m++ {
			freq := fStart + float64(m)*df
			k0 := ram.WaveNumber(freq)
			var sTot complex128
			for _, sc := range scatterers {
				rel := sc.PosCAD.Sub(center)
				amp := math.Sqrt(math.Max(sc.RCSM2, 0))
				phase := 2.0*k0*kInc.Dot(rel) + sc.PhaseRad
				sTot += complex(amp, 0) * cmplx.Exp(complex(0, phase))
			}
			raw[n][m] = sTot
		}
	}

	img := focus2D(raw, cfg, center)
	img.Hotspots = extractHotspots(img, nil, cfg)
	// Attach component hints from nearest point scatterer if present.
	for i := range img.Hotspots {
		hs := &img.Hotspots[i]
		bestD := math.Inf(1)
		for _, sc := range scatterers {
			p := math3d.Vec3{X: hs.XCAD, Y: hs.YCAD, Z: hs.ZCAD}
			if d := p.Dist(sc.PosCAD); d < bestD {
				bestD = d
				if sc.ComponentHint != "" {
					hs.ComponentHint = sc.ComponentHint
				}
			}
		}
	}
	return img, nil
}

type sbrContribution struct {
	pathDiff float64 // Total round-trip phase path length relative to center [m]
	ampCoeff float64 // Frequency-independent geometric amplitude (dArea * cosExit / sqrt(pi) * polProj)
}

// evaluateAspectFreqSweep computes the coherent monostatic PO + SBR + PTD complex
// scattering amplitude across all NFreq frequencies at one (az, el) look angle.
// Geometry visibility and SBR ray paths depend only on (az, el), so they are traced
// once per aspect and coherently phase-evaluated across all frequencies!
func evaluateAspectFreqSweep(
	solver *rcs.Solver,
	azRad, elRad float64,
	center math3d.Vec3,
	fStart, df float64,
	nFreq int,
	out []complex128,
) {
	bvh := solver.BVH
	kInc := rcs.LookDirCAD(azRad, elRad)
	eInc, eRec := selectPolVectors(solver.Cfg.Pol, kInc)
	const epsShadow = 1e-4
	invSqrtPi := 1.0 / math.Sqrt(math.Pi)

	// 1. Pre-filter lit triangles once for this aspect angle.
	type litTri struct {
		tri    *rcs.Tri
		cosInc float64
		v0, v1, v2, cent math3d.Vec3 // shifted relative to center
	}
	lit := make([]litTri, 0, len(bvh.Tris)/2)
	for i := range bvh.Tris {
		tri := &bvh.Tris[i]
		cosInc := tri.Normal.Dot(kInc)
		if cosInc <= 1e-9 {
			continue
		}
		if solver.Cfg.EnableShadowing {
			orig := tri.Centroid.Add(tri.Normal.Scale(epsShadow))
			if bvh.Occluded(orig, kInc, epsShadow, 1e9) {
				continue
			}
		}
		lit = append(lit, litTri{
			tri:    tri,
			cosInc: cosInc,
			v0:     tri.V0.Sub(center),
			v1:     tri.V1.Sub(center),
			v2:     tri.V2.Sub(center),
			cent:   tri.Centroid.Sub(center),
		})
	}

	// 2. Pre-trace multi-bounce SBR rays once for this aspect angle (if enabled).
	var sbrContribs []sbrContribution
	if solver.Cfg.EnableSBR && !bvh.RootBBox.IsEmpty() {
		sbrContribs = traceSBRAspect(solver, kInc, eInc, eRec, center)
	}

	// 3. Evaluate coherent PO + SBR + PTD across all frequencies.
	for m := 0; m < nFreq; m++ {
		freq := fStart + float64(m)*df
		k0 := ram.WaveNumber(freq)
		w := kInc.Scale(2.0 * k0)

		var sPO complex128
		for idx := range lit {
			lt := &lit[idx]
			stack := stackForComp(solver.Cfg, lt.tri.CompID)
			rPol := poPolFactor(eInc, eRec, kInc, lt.tri.Normal, stack, freq)
			if cmplx.Abs(rPol) < 1e-12 {
				continue
			}
			I := gordonTriangleIntegral(lt.v0, lt.v1, lt.v2, lt.tri.Normal, w, lt.tri.Area)
			sPO += complex(0, k0*invSqrtPi*lt.cosInc) * rPol * I
		}

		var sSBR complex128
		for _, sc := range sbrContribs {
			sSBR += complex(0, k0*sc.ampCoeff) * cmplx.Exp(complex(0, k0*sc.pathDiff))
		}

		var sPTD complex128
		if solver.Cfg.EnablePTD && len(bvh.SharpEdges) > 0 {
			sPTD = evalPTDCoherent(bvh.SharpEdges, kInc, eInc, eRec, center, k0, solver.Cfg.EdgeRAMFactor)
		}

		out[m] = sPO + sSBR + sPTD
	}
}

func traceSBRAspect(solver *rcs.Solver, kInc, eInc, eRec, center math3d.Vec3) []sbrContribution {
	bvh := solver.BVH
	bb := bvh.RootBBox
	uAxis, vAxis := polBasis(kInc)
	bbCenter := bb.Center()
	diag := bb.Size().Norm()
	if diag < 1e-6 {
		return nil
	}

	corners := [8]math3d.Vec3{
		{X: bb.Min.X, Y: bb.Min.Y, Z: bb.Min.Z},
		{X: bb.Max.X, Y: bb.Min.Y, Z: bb.Min.Z},
		{X: bb.Min.X, Y: bb.Max.Y, Z: bb.Min.Z},
		{X: bb.Max.X, Y: bb.Max.Y, Z: bb.Min.Z},
		{X: bb.Min.X, Y: bb.Min.Y, Z: bb.Max.Z},
		{X: bb.Max.X, Y: bb.Min.Y, Z: bb.Max.Z},
		{X: bb.Min.X, Y: bb.Max.Y, Z: bb.Max.Z},
		{X: bb.Max.X, Y: bb.Max.Y, Z: bb.Max.Z},
	}
	uMin, uMax := math.Inf(1), math.Inf(-1)
	vMin, vMax := math.Inf(1), math.Inf(-1)
	kMax := math.Inf(-1)
	for _, c := range corners {
		rel := c.Sub(bbCenter)
		u := rel.Dot(uAxis)
		v := rel.Dot(vAxis)
		kp := rel.Dot(kInc)
		if u < uMin {
			uMin = u
		}
		if u > uMax {
			uMax = u
		}
		if v < vMin {
			vMin = v
		}
		if v > vMax {
			vMax = v
		}
		if kp > kMax {
			kMax = kp
		}
	}

	gridN := solver.Cfg.SBRGridN
	if gridN > 32 {
		gridN = 32 // Keep ISAR multi-aspect SBR fast while preserving multi-bounce cavities
	}
	du := (uMax - uMin) / float64(gridN)
	dv := (vMax - vMin) / float64(gridN)
	if du < 1e-9 || dv < 1e-9 {
		return nil
	}
	dArea := du * dv
	launchDist := kMax + 0.5*diag + 0.5
	launchOrigin := bbCenter.Add(kInc.Scale(launchDist))
	d0 := kInc.Neg()

	const epsRay = 1e-4
	invSqrtPi := 1.0 / math.Sqrt(math.Pi)
	var out []sbrContribution

	for iu := 0; iu < gridN; iu++ {
		u := uMin + (float64(iu)+0.5)*du
		for iv := 0; iv < gridN; iv++ {
			v := vMin + (float64(iv)+0.5)*dv
			orig := launchOrigin.Add(uAxis.Scale(u)).Add(vAxis.Scale(v))
			dir := d0
			pol := eInc
			pathLen := 0.0
			launchRef := orig.Sub(center).Dot(kInc)

			var lastHit rcs.Hit
			bounces := 0
			for b := 0; b < solver.Cfg.SBRMaxBounces; b++ {
				hit, ok := bvh.Intersect(orig, dir, epsRay, 1e9)
				if !ok {
					break
				}
				n := hit.Normal
				if dir.Dot(n) > 0 {
					n = n.Neg()
				}
				pathLen += hit.T
				cosI := -dir.Dot(n)
				dir = dir.Add(n.Scale(2.0 * cosI)).Normalized()
				// PEC polarization reflection: E_refl = -E + 2*(E.n)*n
				pol = n.Scale(2.0 * pol.Dot(n)).Sub(pol)
				lastHit = hit
				lastHit.Normal = n
				orig = hit.Point.Add(n.Scale(epsRay))
				bounces++
				if b == solver.Cfg.SBRMaxBounces-1 {
					break
				}
				if _, nextOK := bvh.Intersect(orig, dir, epsRay, 1e9); !nextOK {
					break
				}
			}
			if bounces < 2 {
				continue
			}
			// Check exit ray alignment toward monostatic radar kInc.
			align := dir.Dot(kInc)
			if align < 0.70 {
				continue
			}
			// Check exit line of sight to radar.
			exitOrig := lastHit.Point.Add(lastHit.Normal.Scale(epsRay))
			if bvh.Occluded(exitOrig, kInc, epsRay, 1e9) {
				continue
			}
			// Round-trip optical path difference relative to target center:
			// Incident wave travels from launch plane (launchRef) by pathLen to lastHit,
			// then returns to radar along kInc (distance offset = -relHit.Dot(kInc)).
			// Match PO convention exp(+j * 2*k0 * rel.Dot(kInc)):
			// For a corner reflector at rel, launchRef - pathLen + rel.Dot(kInc) = 2*rel.Dot(kInc) - internalPath.
			relHit := lastHit.Point.Sub(center)
			pathDiff := launchRef - pathLen + relHit.Dot(kInc)
			polProj := pol.Dot(eRec)
			// Weight by directional ray-tube factor.
			amp := invSqrtPi * dArea * align * polProj
			out = append(out, sbrContribution{pathDiff: pathDiff, ampCoeff: amp})
		}
	}
	return out
}

func evalPTDCoherent(edges []rcs.SharpEdge, kInc, eInc, eRec, center math3d.Vec3, k0, edgeRAM float64) complex128 {
	var sum complex128
	invSqrtPi := 1.0 / math.Sqrt(math.Pi)
	for i := range edges {
		e := &edges[i]
		if e.Len < 1e-5 {
			continue
		}
		sinBeta := math.Sqrt(math.Max(0, 1.0-math.Pow(kInc.Dot(e.Dir), 2)))
		if sinBeta < 0.1 {
			continue
		}
		relMid := e.Mid.Sub(center)
		halfArg := k0 * kInc.Dot(e.Dir) * e.Len
		sinc := 1.0
		if math.Abs(halfArg) > 1e-8 {
			sinc = math.Sin(halfArg) / halfArg
		}
		nAvg := e.N1.Add(e.N2)
		if nAvg.NormSq() > 1e-9 && nAvg.Normalized().Dot(kInc) < -0.2 {
			continue
		}
		polFactor := eInc.Dot(eRec)
		// Ufimtsev fringe-wave amplitude scaled by edge length & diffraction sinc.
		amp := edgeRAM * (0.15 * invSqrtPi) * e.Len * sinBeta * sinc * polFactor / math.Max(math.Sqrt(k0), 1.0)
		phase := 2.0 * k0 * kInc.Dot(relMid)
		sum += complex(amp, 0) * cmplx.Exp(complex(0, phase))
	}
	return sum
}

// focus2D performs calibrated 2D Hann-windowed Fourier focusing on raw[nAspect][nFreq].
func focus2D(raw [][]complex128, cfg Config, center math3d.Vec3) *Image {
	nA := len(raw)
	nF := len(raw[0])
	nY := nextPow2(nA * cfg.ZeroPadFactor)
	nX := nextPow2(nF * cfg.ZeroPadFactor)

	// Build separable 2D Hann window and compute coherent gain W_sum.
	winF := make([]float64, nF)
	winA := make([]float64, nA)
	for m := 0; m < nF; m++ {
		if cfg.UseHannWindow && nF > 1 {
			winF[m] = 0.5 * (1.0 - math.Cos(2.0*math.Pi*float64(m)/float64(nF-1)))
		} else {
			winF[m] = 1.0
		}
	}
	for n := 0; n < nA; n++ {
		if cfg.UseHannWindow && nA > 1 {
			winA[n] = 0.5 * (1.0 - math.Cos(2.0*math.Pi*float64(n)/float64(nA-1)))
		} else {
			winA[n] = 1.0
		}
	}
	var wSumF, wSumA float64
	for _, v := range winF {
		wSumF += v
	}
	for _, v := range winA {
		wSumA += v
	}
	wNorm := math.Max(wSumF*wSumA, 1e-12)

	// Step 1: Along frequency axis (rows), apply window + IFFT (+j exponent) to focus down-range.
	grid := make([][]complex128, nY)
	for r := 0; r < nY; r++ {
		grid[r] = make([]complex128, nX)
	}
	for n := 0; n < nA; n++ {
		row := make([]complex128, nX)
		for m := 0; m < nF; m++ {
			// Apply alternating sign (-1)^m to shift zero-range to center index nX/2!
			sign := 1.0
			if m%2 == 1 {
				sign = -1.0
			}
			row[m] = raw[n][m] * complex(winF[m]*winA[n]*sign, 0)
		}
		fft1D(row, true) // Inverse FFT: sum_m x[m] * exp(+j * 2*pi * m * p / nX)
		grid[n] = row
	}

	// Step 2: Along aspect axis (columns), apply FFT (-j exponent) to focus cross-range.
	col := make([]complex128, nY)
	for x := 0; x < nX; x++ {
		for y := 0; y < nY; y++ {
			sign := 1.0
			if y%2 == 1 {
				sign = -1.0
			}
			col[y] = grid[y][x] * complex(sign, 0)
		}
		fft1D(col, false) // Forward FFT: sum_n x[n] * exp(-j * 2*pi * n * q / nY)
		for y := 0; y < nY; y++ {
			grid[y][x] = col[y] / complex(wNorm, 0)
		}
	}

	// Compute physical range and cross-range axes.
	az0Rad := cfg.CenterAzDeg * math.Pi / 180.0
	elRad := cfg.ElDeg * math.Pi / 180.0
	apRad := cfg.ApertureDeg * math.Pi / 180.0
	_, _, _, cosEl := isarFrame(az0Rad, elRad)

	df := cfg.BandwidthHz / float64(nF)
	dPhi := apRad / float64(nA)
	lambdaC := speedOfLight / cfg.CenterFreqHz

	rangeUnamb := speedOfLight / (2.0 * df)
	crossUnamb := lambdaC / (2.0 * dPhi * cosEl)
	drPixel := rangeUnamb / float64(nX)
	dxPixel := crossUnamb / float64(nY)

	downAxis := make([]float64, nX)
	for x := 0; x < nX; x++ {
		downAxis[x] = float64(x-nX/2) * drPixel
	}
	crossAxis := make([]float64, nY)
	for y := 0; y < nY; y++ {
		crossAxis[y] = float64(y-nY/2) * dxPixel
	}

	imgDBSM := make([][]float64, nY)
	peakDBSM := -80.0
	for y := 0; y < nY; y++ {
		imgDBSM[y] = make([]float64, nX)
		for x := 0; x < nX; x++ {
			mag := cmplx.Abs(grid[y][x])
			dbsm := rcs.M2ToDBSM(mag * mag)
			imgDBSM[y][x] = dbsm
			if dbsm > peakDBSM {
				peakDBSM = dbsm
			}
		}
	}

	return &Image{
		CenterFreqHz:   cfg.CenterFreqHz,
		BandwidthHz:    cfg.BandwidthHz,
		CenterAzDeg:    cfg.CenterAzDeg,
		ElDeg:          cfg.ElDeg,
		ApertureDeg:    cfg.ApertureDeg,
		RangeResM:      speedOfLight / (2.0 * cfg.BandwidthHz),
		CrossRangeResM: lambdaC / (2.0 * apRad * cosEl),
		TargetCenter:   center,
		DownRangeAxisM: downAxis,
		CrossRangeAxis: crossAxis,
		ImageDBSM:      imgDBSM,
		ImageComplex:   grid,
		PeakDBSM:       peakDBSM,
	}
}

// extractHotspots finds the top K brightest 2D local maxima with parabolic sub-pixel
// refinement and back-projects them to 3D CAD coordinates + ComponentHint.
func extractHotspots(img *Image, bvh *rcs.BVH, cfg Config) []ScatteringCenter {
	nY := len(img.ImageDBSM)
	if nY == 0 {
		return nil
	}
	nX := len(img.ImageDBSM[0])
	if nX == 0 {
		return nil
	}

	type peak struct {
		y, x   int
		valM2  float64
		dbsm   float64
		rd, rc float64
	}
	var peaks []peak
	dr := 0.0
	if nX > 1 {
		dr = img.DownRangeAxisM[1] - img.DownRangeAxisM[0]
	}
	dx := 0.0
	if nY > 1 {
		dx = img.CrossRangeAxis[1] - img.CrossRangeAxis[0]
	}

	for y := 1; y < nY-1; y++ {
		for x := 1; x < nX-1; x++ {
			v := img.ImageDBSM[y][x]
			if v <= -75.0 {
				continue
			}
			isMax := true
			for dy := -1; dy <= 1 && isMax; dy++ {
				for dxOff := -1; dxOff <= 1; dxOff++ {
					if dy == 0 && dxOff == 0 {
						continue
					}
					if img.ImageDBSM[y+dy][x+dxOff] > v {
						isMax = false
						break
					}
				}
			}
			if !isMax {
				continue
			}
			// Parabolic sub-pixel interpolation in dBsm.
			subX := 0.0
			denomX := img.ImageDBSM[y][x-1] - 2.0*v + img.ImageDBSM[y][x+1]
			if math.Abs(denomX) > 1e-9 {
				subX = 0.5 * (img.ImageDBSM[y][x-1] - img.ImageDBSM[y][x+1]) / denomX
				subX = math.Max(-0.5, math.Min(0.5, subX))
			}
			subY := 0.0
			denomY := img.ImageDBSM[y-1][x] - 2.0*v + img.ImageDBSM[y+1][x]
			if math.Abs(denomY) > 1e-9 {
				subY = 0.5 * (img.ImageDBSM[y-1][x] - img.ImageDBSM[y+1][x]) / denomY
				subY = math.Max(-0.5, math.Min(0.5, subY))
			}

			mag := cmplx.Abs(img.ImageComplex[y][x])
			peaks = append(peaks, peak{
				y: y, x: x, valM2: mag * mag, dbsm: v,
				rd: img.DownRangeAxisM[x] + subX*dr,
				rc: img.CrossRangeAxis[y] + subY*dx,
			})
		}
	}

	sort.Slice(peaks, func(i, j int) bool { return peaks[i].dbsm > peaks[j].dbsm })
	if len(peaks) > cfg.TopK {
		peaks = peaks[:cfg.TopK]
	}

	az0Rad := cfg.CenterAzDeg * math.Pi / 180.0
	elRad := cfg.ElDeg * math.Pi / 180.0
	_, uDown, uCross, _ := isarFrame(az0Rad, elRad)

	hotspots := make([]ScatteringCenter, len(peaks))
	for i, pk := range peaks {
		pos := img.TargetCenter.Add(uDown.Scale(pk.rd)).Add(uCross.Scale(pk.rc))
		hint := "scatterer"
		// If BVH is available, project onto the closest lit geometry facet in (rd, rc) to recover Z_cad & ComponentHint.
		if bvh != nil && len(bvh.Tris) > 0 {
			bestDist2 := math.Inf(1)
			var bestTri *rcs.Tri
			for ti := range bvh.Tris {
				tri := &bvh.Tris[ti]
				rel := tri.Centroid.Sub(img.TargetCenter)
				trd := rel.Dot(uDown)
				trc := rel.Dot(uCross)
				d2 := (trd-pk.rd)*(trd-pk.rd) + (trc-pk.rc)*(trc-pk.rc)
				if d2 < bestDist2 {
					bestDist2 = d2
					bestTri = tri
				}
			}
			if bestTri != nil {
				pos.Z = bestTri.Centroid.Z
				if cfg.ComponentNames != nil {
					if name, ok := cfg.ComponentNames[bestTri.CompID]; ok {
						hint = name
					} else {
						hint = fmt.Sprintf("component_%d", bestTri.CompID)
					}
				} else {
					hint = fmt.Sprintf("component_%d", bestTri.CompID)
				}
			}
		}
		hotspots[i] = ScatteringCenter{
			Rank:          i + 1,
			DownRangeM:    pk.rd,
			CrossRangeM:   pk.rc,
			XCAD:          pos.X,
			YCAD:          pos.Y,
			ZCAD:          pos.Z,
			IntensityM2:   pk.valM2,
			IntensityDBSM: pk.dbsm,
			ComponentHint: hint,
		}
	}
	return hotspots
}

// --- Pure-Go Radix-2 Cooley-Tukey FFT (unnormalized) ---

func nextPow2(n int) int {
	p := 1
	for p < n {
		p <<= 1
	}
	return p
}

// fft1D computes in-place unnormalized DFT (inverse=false: -j, inverse=true: +j)
// for a power-of-two slice length.
func fft1D(a []complex128, inverse bool) {
	n := len(a)
	if n <= 1 {
		return
	}
	// Bit-reversal permutation.
	for i, j := 1, 0; i < n; i++ {
		bit := n >> 1
		for ; j&bit != 0; bit >>= 1 {
			j ^= bit
		}
		j ^= bit
		if i < j {
			a[i], a[j] = a[j], a[i]
		}
	}
	sign := -2.0 * math.Pi
	if inverse {
		sign = 2.0 * math.Pi
	}
	for length := 2; length <= n; length <<= 1 {
		ang := sign / float64(length)
		wLen := complex(math.Cos(ang), math.Sin(ang))
		half := length >> 1
		for i := 0; i < n; i += length {
			w := complex(1, 0)
			for j := 0; j < half; j++ {
				u := a[i+j]
				v := a[i+j+half] * w
				a[i+j] = u + v
				a[i+j+half] = u - v
				w *= wLen
			}
		}
	}
}

// --- Helper electromagnetic routines matching pkg/radar/rcs conventions ---

func polBasis(kToRadar math3d.Vec3) (eH, eV math3d.Vec3) {
	up := math3d.Vec3{X: 0, Y: 0, Z: 1}
	eH = up.Cross(kToRadar)
	if eH.NormSq() < 1e-10 {
		eH = math3d.Vec3{X: 0, Y: 1, Z: 0}
	} else {
		eH = eH.Normalized()
	}
	eV = kToRadar.Cross(eH).Normalized()
	return eH, eV
}

func selectPolVectors(pol rcs.Polarization, kInc math3d.Vec3) (eInc, eRec math3d.Vec3) {
	eH, eV := polBasis(kInc)
	switch pol {
	case rcs.PolVV:
		return eV, eV
	case rcs.PolHV:
		return eH, eV
	default:
		return eH, eH
	}
}

func stackForComp(cfg rcs.Config, compID uint32) *ram.Stack {
	if cfg.ComponentRAM != nil {
		if st, ok := cfg.ComponentRAM[compID]; ok {
			return st
		}
	}
	return cfg.DefaultRAM
}

func poPolFactor(eInc, eRec, kInc, n math3d.Vec3, stack *ram.Stack, freqHz float64) complex128 {
	if stack == nil {
		return complex(eInc.Dot(eRec), 0)
	}
	cosI := math.Max(0, math.Min(1, kInc.Dot(n)))
	resp := stack.Evaluate(freqHz, math.Acos(cosI))
	eTE := kInc.Cross(n)
	if eTE.NormSq() < 1e-12 {
		return (-resp.RTE) * complex(eInc.Dot(eRec), 0)
	}
	eTE = eTE.Normalized()
	eTM := eTE.Cross(kInc).Normalized()
	cTE := complex(eInc.Dot(eTE)*eRec.Dot(eTE), 0)
	cTM := complex(eInc.Dot(eTM)*eRec.Dot(eTM), 0)
	return (-resp.RTE)*cTE + resp.RTM*cTM
}

func gordonTriangleIntegral(v0, v1, v2, n, w math3d.Vec3, area float64) complex128 {
	wn := w.Dot(n)
	wPerp := w.Sub(n.Scale(wn))
	wPerpSq := wPerp.NormSq()
	centroid := v0.Add(v1).Add(v2).Scale(1.0 / 3.0)
	if wPerpSq*area < 1e-8 {
		return complex(area, 0) * cmplx.Exp(complex(0, w.Dot(centroid)))
	}
	nxw := n.Cross(wPerp)
	verts := [3]math3d.Vec3{v0, v1, v2}
	var sum complex128
	for m := 0; m < 3; m++ {
		pA := verts[m]
		pB := verts[(m+1)%3]
		edge := pB.Sub(pA)
		mid := pA.Add(pB).Scale(0.5)
		coeff := nxw.Dot(edge)
		halfArg := 0.5 * w.Dot(edge)
		sinc := 1.0
		if math.Abs(halfArg) > 1e-8 {
			sinc = math.Sin(halfArg) / halfArg
		}
		sum += complex(coeff*sinc, 0) * cmplx.Exp(complex(0, w.Dot(mid)))
	}
	return sum / complex(0, wPerpSq)
}
