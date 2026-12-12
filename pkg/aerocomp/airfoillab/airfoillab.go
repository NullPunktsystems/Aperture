// Package airfoillab implements Aperture's flow5 / XFLR5 Multi-Airfoil Polar Lab
// and VSPAERO Actuator-Disk Propwash engine:
//   - CompareAirfoils: concurrent multi-airfoil, multi-Reynolds viscous polar sweeps
//     via pkg/aero/l1 extracting (L/D)_max, Cl_max, Cd_min, laminar bucket width,
//     transition x_tr/c, and Cp(x) distributions
//   - ActuatorDiskPropwash: Froude-Rankine momentum + Conway radial loading profile
//     axial and swirl slipstream induced velocities for propeller / ducted-fan wing interaction.
package airfoillab

import (
	"context"
	"errors"
	"fmt"
	"math"
	"runtime"
	"strings"
	"sync"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l1"
	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	"github.com/NullPunktsystems/Aperture/pkg/geom/airfoil"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

// PolarPoint holds aerodynamic, transition, and surface pressure outputs at one AoA.
type PolarPoint struct {
	AlphaDeg float64   `json:"alpha_deg"`
	Cl       float64   `json:"cl"`
	Cd       float64   `json:"cd"`
	Cdp      float64   `json:"cdp"`
	Cdf      float64   `json:"cdf"`
	CmC4     float64   `json:"cm_c4"`
	LD       float64   `json:"ld"`
	XtrUpper float64   `json:"xtr_upper"`
	XtrLower float64   `json:"xtr_lower"`
	X        []float64 `json:"x,omitempty"`
	Cp       []float64 `json:"cp,omitempty"`
}

// AirfoilPolarSummary summarizes one (AirfoilSpec, Re) viscous polar sweep.
type AirfoilPolarSummary struct {
	AirfoilName          string       `json:"airfoil_name"`
	Spec                 model.AirfoilSpec `json:"spec"`
	Re                   float64      `json:"re"`
	Mach                 float64      `json:"mach"`
	MaxLD                float64      `json:"max_ld"`
	AlphaAtMaxLDDeg      float64      `json:"alpha_at_max_ld_deg"`
	ClAtMaxLD            float64      `json:"cl_at_max_ld"`
	CdAtMaxLD            float64      `json:"cd_at_max_ld"`
	ClMax                float64      `json:"cl_max"`
	AlphaStallDeg        float64      `json:"alpha_stall_deg"`
	CdMin                float64      `json:"cd_min"`
	ClAlphaPerRad        float64      `json:"cl_alpha_per_rad"`
	Alpha0LDeg           float64      `json:"alpha_0l_deg"`
	LaminarBucketWidthCl float64      `json:"laminar_bucket_width_cl"`
	LaminarBucketClMin   float64      `json:"laminar_bucket_cl_min"`
	LaminarBucketClMax   float64      `json:"laminar_bucket_cl_max"`
	Points               []PolarPoint `json:"points"`
}

// ComparisonResult bundles all compared (airfoil, Re) polars and top-level rankings.
type ComparisonResult struct {
	Mach             float64               `json:"mach"`
	AlphaDeg         []float64             `json:"alpha_deg"`
	ReList           []float64             `json:"re_list"`
	Curves           []AirfoilPolarSummary `json:"curves"`
	BestLDIndex      int                   `json:"best_ld_index"`
	BestClMaxIndex   int                   `json:"best_cl_max_index"`
	LowestCdMinIndex int                   `json:"lowest_cd_min_index"`
}

func airfoilLabel(spec model.AirfoilSpec) string {
	t := strings.ToUpper(strings.TrimSpace(spec.Type))
	if t == "" {
		t = "NACA4"
	}
	if spec.Code != "" {
		return fmt.Sprintf("%s %s", t, spec.Code)
	}
	if spec.FileRef != "" {
		return spec.FileRef
	}
	return t
}

func toAeroSection(spec model.AirfoilSpec) (*aero.AirfoilSection, error) {
	sec, err := airfoil.FromSpec(spec, 65)
	if err != nil {
		return nil, err
	}
	return &aero.AirfoilSection{
		ID:             airfoilLabel(spec),
		Points:         sec.Points,
		Chord:          1.0,
		ThicknessRatio: sec.ThicknessRatio,
		MaxThickXC:     sec.MaxThickX,
		CamberRatio:    sec.CamberRatio,
		TEGap:          sec.TEGap,
		Supercritical:  strings.EqualFold(spec.Type, "sc2"),
	}, nil
}

// CompareAirfoils runs concurrent viscous Level-1 airfoil polars across all (spec, Re)
// combinations at the specified Mach number and alphaDeg sweep, extracting (L/D)_max,
// Cl_max, Cd_min, laminar bucket width, transition x_tr/c, and Cp(x).
func CompareAirfoils(ctx context.Context, specs []model.AirfoilSpec, reList []float64, mach float64, alphaDeg []float64) (*ComparisonResult, error) {
	if len(specs) == 0 {
		return nil, errors.New("airfoillab: at least one AirfoilSpec is required")
	}
	if len(reList) == 0 {
		reList = []float64{1e6}
	}
	if len(alphaDeg) == 0 {
		alphaDeg = []float64{-4, -2, 0, 2, 4, 6, 8, 10, 12, 14}
	}

	alphasRad := make([]float64, len(alphaDeg))
	for i, a := range alphaDeg {
		alphasRad[i] = a * math.Pi / 180.0
	}

	// Pre-evaluate airfoil geometries sequentially (fast) to catch invalid specs early.
	sections := make([]*aero.AirfoilSection, len(specs))
	for i, sp := range specs {
		sec, err := toAeroSection(sp)
		if err != nil {
			return nil, fmt.Errorf("airfoillab: spec[%d] (%s): %w", i, airfoilLabel(sp), err)
		}
		sections[i] = sec
	}

	type job struct {
		outIdx  int
		specIdx int
		re      float64
	}
	totalJobs := len(specs) * len(reList)
	curves := make([]AirfoilPolarSummary, totalJobs)
	jobs := make(chan job, totalJobs)
	idx := 0
	for si := range specs {
		for _, re := range reList {
			jobs <- job{outIdx: idx, specIdx: si, re: re}
			idx++
		}
	}
	close(jobs)

	workers := runtime.NumCPU()
	if workers > totalJobs {
		workers = totalJobs
	}
	if workers < 1 {
		workers = 1
	}

	var wg sync.WaitGroup
	var errMu sync.Mutex
	var firstErr error
	cfg := l1.DefaultConfig()

	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range jobs {
				if ctx != nil && ctx.Err() != nil {
					errMu.Lock()
					if firstErr == nil {
						firstErr = ctx.Err()
					}
					errMu.Unlock()
					return
				}
				polar, err := l1.SolvePolar(ctx, sections[j.specIdx], mach, j.re, alphasRad, cfg)
				if err != nil {
					errMu.Lock()
					if firstErr == nil {
						firstErr = err
					}
					errMu.Unlock()
					return
				}
				curves[j.outIdx] = summarizePolar(specs[j.specIdx], polar)
			}
		}()
	}
	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}

	bestLDIdx, bestClIdx, lowCdIdx := 0, 0, 0
	for i := 1; i < len(curves); i++ {
		if curves[i].MaxLD > curves[bestLDIdx].MaxLD {
			bestLDIdx = i
		}
		if curves[i].ClMax > curves[bestClIdx].ClMax {
			bestClIdx = i
		}
		if curves[i].CdMin < curves[lowCdIdx].CdMin {
			lowCdIdx = i
		}
	}

	return &ComparisonResult{
		Mach:             mach,
		AlphaDeg:         append([]float64(nil), alphaDeg...),
		ReList:           append([]float64(nil), reList...),
		Curves:           curves,
		BestLDIndex:      bestLDIdx,
		BestClMaxIndex:   bestClIdx,
		LowestCdMinIndex: lowCdIdx,
	}, nil
}

func summarizePolar(spec model.AirfoilSpec, p *l1.PolarResult) AirfoilPolarSummary {
	pts := make([]PolarPoint, len(p.Points))
	maxLD := math.Inf(-1)
	alphaMaxLD := 0.0
	clMaxLD := 0.0
	cdMaxLD := 0.0
	cdMin := math.Inf(1)

	for i, pt := range p.Points {
		ld := 0.0
		if pt.Cd > 1e-6 {
			ld = pt.Cl / pt.Cd
		}
		aDeg := pt.Alpha * 180.0 / math.Pi
		pts[i] = PolarPoint{
			AlphaDeg: aDeg,
			Cl:       pt.Cl,
			Cd:       pt.Cd,
			Cdp:      pt.Cdp,
			Cdf:      pt.Cdf,
			CmC4:     pt.CmC4,
			LD:       ld,
			XtrUpper: pt.XtrUpper,
			XtrLower: pt.XtrLow,
			X:        append([]float64(nil), pt.X...),
			Cp:       append([]float64(nil), pt.Cp...),
		}
		if ld > maxLD {
			maxLD = ld
			alphaMaxLD = aDeg
			clMaxLD = pt.Cl
			cdMaxLD = pt.Cd
		}
		if pt.Cd > 0 && pt.Cd < cdMin {
			cdMin = pt.Cd
		}
	}
	if math.IsInf(maxLD, -1) {
		maxLD = 0
	}
	if math.IsInf(cdMin, 1) {
		cdMin = p.CdMin
	}

	// Laminar drag bucket width: span of Cl where Cd <= 1.15 * Cd_min.
	bucketThresh := 1.15 * cdMin
	bucketClMin := math.Inf(1)
	bucketClMax := math.Inf(-1)
	for _, pt := range pts {
		if pt.Cd <= bucketThresh {
			if pt.Cl < bucketClMin {
				bucketClMin = pt.Cl
			}
			if pt.Cl > bucketClMax {
				bucketClMax = pt.Cl
			}
		}
	}
	bucketWidth := 0.0
	if !math.IsInf(bucketClMin, 1) && !math.IsInf(bucketClMax, -1) {
		bucketWidth = math.Max(0, bucketClMax-bucketClMin)
	} else {
		bucketClMin, bucketClMax = 0, 0
	}

	return AirfoilPolarSummary{
		AirfoilName:          airfoilLabel(spec),
		Spec:                 spec,
		Re:                   p.Re,
		Mach:                 p.Mach,
		MaxLD:                maxLD,
		AlphaAtMaxLDDeg:      alphaMaxLD,
		ClAtMaxLD:            clMaxLD,
		CdAtMaxLD:            cdMaxLD,
		ClMax:                p.ClMax,
		AlphaStallDeg:        p.AlphaStall * 180.0 / math.Pi,
		CdMin:                cdMin,
		ClAlphaPerRad:        p.ClAlpha,
		Alpha0LDeg:           p.Alpha0L * 180.0 / math.Pi,
		LaminarBucketWidthCl: bucketWidth,
		LaminarBucketClMin:   bucketClMin,
		LaminarBucketClMax:   bucketClMax,
		Points:               pts,
	}
}

// --- VSPAERO-Class Actuator-Disk Propwash (Froude-Rankine + Conway Radial Profile) ---

// ActuatorDiskSpec defines a propeller or ducted-fan actuator disk in CAD coordinates.
type ActuatorDiskSpec struct {
	CenterCAD        math3d.Vec3 // Disk hub center in CAD frame [m]
	AxisCAD          math3d.Vec3 // Downstream slipstream unit axis (default +X = (1,0,0))
	RadiusM          float64     // Outer rotor radius R [m]
	HubRadiusM       float64     // Inner hub cutout radius R_hub [m] (default 0)
	ThrustN          float64     // Propeller thrust T [N]
	TorqueNm         float64     // Optional shaft torque Q [N*m] (derived from PowerW/OmegaRadS if 0)
	PowerW           float64     // Optional shaft power P [W]
	OmegaRadS        float64     // Optional angular speed [rad/s]
	RhoKgM3          float64     // Air density [kg/m^3] (default ISA sea level)
	SpinDir          float64     // +1 CW looking downstream, -1 CCW (default +1)
	UseConwayProfile bool        // True for Conway radial loading profile; false for uniform Rankine disk
}

// PropwashSample holds the slipstream induced velocity at one wing/tail panel center.
type PropwashSample struct {
	InducedVel      math3d.Vec3 // 3D induced velocity vector in CAD frame [m/s]
	AxialMS         float64     // Axial induced velocity component along AxisCAD [m/s]
	SwirlMS         float64     // Tangential swirl velocity component [m/s]
	InSlipstream    bool        // True if inside contracted slipstream tube downstream of disk
	LocalRadiusFrac float64     // r / R_slipstream(x)
}

// FroudeRankineVi computes exact Froude-Rankine actuator-disk axial induced velocity:
//
//	v_i = 0.5 * (-V_inf + sqrt(V_inf^2 + 2*T/(rho*A)))
func FroudeRankineVi(thrustN, rhoKgM3, diskAreaM2, vInfMS float64) float64 {
	if thrustN <= 0 || rhoKgM3 <= 0 || diskAreaM2 <= 0 {
		return 0
	}
	if vInfMS < 0 {
		vInfMS = 0
	}
	return 0.5 * (-vInfMS + math.Sqrt(vInfMS*vInfMS+2.0*thrustN/(rhoKgM3*diskAreaM2)))
}

// ActuatorDiskPropwash computes axial and swirl slipstream induced velocities
// (Froude-Rankine momentum + Conway radial loading profile + slipstream contraction)
// at each panel center in CAD coordinates.
func ActuatorDiskPropwash(disk ActuatorDiskSpec, vInf float64, panelCenters []math3d.Vec3) []PropwashSample {
	out := make([]PropwashSample, len(panelCenters))
	if len(panelCenters) == 0 || disk.RadiusM <= 0 || disk.ThrustN <= 0 {
		return out
	}

	rho := disk.RhoKgM3
	if rho <= 0 {
		rho = atmo.Rho0
	}
	axis := disk.AxisCAD
	if axis.NormSq() < 1e-12 {
		axis = math3d.Vec3{X: 1, Y: 0, Z: 0}
	} else {
		axis = axis.Normalized()
	}
	spin := disk.SpinDir
	if spin == 0 {
		spin = 1.0
	} else if spin > 0 {
		spin = 1.0
	} else {
		spin = -1.0
	}

	rOuter := disk.RadiusM
	rHub := math.Max(0, math.Min(disk.HubRadiusM, 0.8*rOuter))
	area := math.Pi * (rOuter*rOuter - rHub*rHub)
	vi := FroudeRankineVi(disk.ThrustN, rho, area, vInf)

	// Determine shaft torque Q for swirl velocity calculation.
	torque := disk.TorqueNm
	if torque <= 0 && disk.PowerW > 0 && disk.OmegaRadS > 0 {
		torque = disk.PowerW / disk.OmegaRadS
	}
	if torque <= 0 {
		// Engineering estimate for propeller torque when only thrust is given: Q ~ 0.14 * T * R.
		torque = 0.14 * disk.ThrustN * rOuter
	}

	// Conway (1995) normalized radial profile f(xi) = C * xi^0.5 * (1 - xi^2)^0.5 (or smooth bell)
	// normalized so area-weighted average over [xiHub, 1] equals 1.0:
	//   (2 / (1 - xiHub^2)) * int_{xiHub}^1 f(xi) * xi dxi = 1.
	xiHub := rHub / rOuter
	conwayNorm := 1.0
	if disk.UseConwayProfile {
		const nInt = 64
		var integral float64
		dXi := (1.0 - xiHub) / float64(nInt)
		for k := 0; k < nInt; k++ {
			xi := xiHub + (float64(k)+0.5)*dXi
			f := conwayShape(xi, xiHub)
			integral += f * xi * dXi
		}
		avg := 2.0 * integral / math.Max(1.0-xiHub*xiHub, 1e-6)
		if avg > 1e-9 {
			conwayNorm = 1.0 / avg
		}
	}

	for i, p := range panelCenters {
		rel := p.Sub(disk.CenterCAD)
		x := rel.Dot(axis)
		rVec := rel.Sub(axis.Scale(x))
		r := rVec.Norm()

		// Momentum-theory axial development factor a(x) = 1 + x / sqrt(x^2 + R^2) in [0, 2].
		// At x=0 (disk plane): a(0) = 1 => v_a = v_i.
		// Far downstream (x >> R): a(inf) = 2 => v_a = 2 * v_i.
		aX := 1.0 + x/math.Sqrt(x*x+rOuter*rOuter)

		// Continuity-contracted slipstream radius R_s(x).
		rSlip := rOuter * math.Sqrt((vInf+vi)/math.Max(vInf+aX*vi, 1e-6))
		xi := r / math.Max(rSlip, 1e-6)

		var radialWeight float64
		inTube := x >= -1e-6 && xi >= xiHub && xi <= 1.0
		if xi <= 1.0 {
			if disk.UseConwayProfile {
				if xi >= xiHub {
					radialWeight = conwayNorm * conwayShape(xi, xiHub)
				}
			} else {
				// Uniform Rankine disk inside [xiHub, 1].
				if xi >= xiHub {
					radialWeight = 1.0
				}
			}
		} else {
			// Smooth viscous shear-layer roll-off outside slipstream boundary (sigma ~ 0.12*R_s).
			excess := (xi - 1.0) / 0.12
			if excess < 4.0 {
				radialWeight = math.Exp(-0.5 * excess * excess)
				if disk.UseConwayProfile {
					radialWeight *= conwayNorm * conwayShape(0.98, xiHub)
				}
			}
		}

		vAxial := aX * vi * radialWeight

		// Swirl tangential velocity exists downstream of the rotor (x >= 0) from angular momentum conservation:
		//   Q = int_A rho * (V_inf + v_a) * r * v_theta dA
		// For a Lamb-Oseen / Rankine-vortex radial swirl profile peaking near r ~ 0.7*R_s:
		var vSwirl float64
		if x >= 0 && r > 1e-6 && radialWeight > 1e-4 {
			vThru := math.Max(vInf+vi, 1.0)
			// Area-averaged swirl scale from angular momentum: Q ~ rho * vThru * (pi * R_s^2) * (0.65 * R_s) * vThetaMean
			vThetaScale := torque / math.Max(rho*vThru*math.Pi*rSlip*rSlip*rSlip*0.5, 1e-6)
			// Smooth radial swirl shape zero at center, peaking at xi ~ 0.65, tapering at tip.
			swirlShape := xi * math.Exp(1.0-xi*xi)
			if xi > 1.0 {
				swirlShape = math.Exp(-0.5 * math.Pow((xi-1.0)/0.12, 2))
			}
			// Swirl develops immediately across the disk (half at x=0, full downstream).
			swirlDev := 0.5 + 0.5*math.Tanh(x/(0.25*rOuter))
			vSwirl = swirlDev * vThetaScale * swirlShape
		}

		vInd := axis.Scale(vAxial)
		if vSwirl != 0 && r > 1e-6 {
			rHat := rVec.Scale(1.0 / r)
			tHat := axis.Cross(rHat).Scale(spin)
			vInd = vInd.Add(tHat.Scale(vSwirl))
		}

		out[i] = PropwashSample{
			InducedVel:      vInd,
			AxialMS:         vAxial,
			SwirlMS:         vSwirl * spin,
			InSlipstream:    inTube,
			LocalRadiusFrac: xi,
		}
	}
	return out
}

func conwayShape(xi, xiHub float64) float64 {
	if xi <= xiHub || xi >= 1.0 {
		return 0
	}
	u := (xi - xiHub) / math.Max(1.0-xiHub, 1e-6)
	// Conway-like smooth blade loading profile: rises from hub, peaks near 0.72R, vanishes at tip.
	return math.Sqrt(u) * math.Pow(1.0-u*u, 0.35)
}
