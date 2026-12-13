package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/aero/geombridge"
	"github.com/NullPunktsystems/Aperture/pkg/aero/highspeed"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l2"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/cad"
	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	geomio "github.com/NullPunktsystems/Aperture/pkg/geom/io"
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	radarbridge "github.com/NullPunktsystems/Aperture/pkg/radar/bridge"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

const deg2Rad = math.Pi / 180.0

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: vv_probe <cad-analytical|aero-bench> [flags]")
		os.Exit(1)
	}
	switch os.Args[1] {
	case "cad-analytical":
		runCADAnalytical(os.Args[2:])
	case "aero-bench":
		runAeroBench(os.Args[2:])
	case "physics-bench":
		runPhysicsBench()
	default:
		fmt.Fprintf(os.Stderr, "unknown subcommand %q\n", os.Args[1])
		os.Exit(1)
	}
}

func loadRefAircraft(ref string) (*model.AircraftModel, error) {
	switch strings.ToLower(strings.TrimSpace(ref)) {
	case "c172", "ref1":
		return refdata.Ref1C172()
	case "b747", "b747_100", "ref2":
		return refdata.Ref2B747()
	case "f16", "f16_tp1538", "ref3":
		return refdata.Ref3F16()
	case "hale", "hale_uav", "ref4":
		return refdata.Ref4HALE()
	case "5thgen", "5thgen_stealth", "ref5":
		return radarbridge.Build5thGenStealthFighter()
	case "arrow-x1", "arrow":
		return refdata.ArrowX1()
	default:
		return nil, fmt.Errorf("unknown ref aircraft %q", ref)
	}
}

// wingStationAreaM2 computes the exact 2D airfoil cross-section area of a wing
// station by projecting its 3D closed airfoil loop onto its best-fit plane
// (independent of PanelMesh tessellation).
func wingStationAreaM2(ring []math3d.Vec3) float64 {
	if len(ring) < 3 {
		return 0
	}
	var cx, cy, cz float64
	for _, p := range ring {
		cx += p.X
		cy += p.Y
		cz += p.Z
	}
	inv := 1.0 / float64(len(ring))
	c := math3d.Vec3{X: cx * inv, Y: cy * inv, Z: cz * inv}
	var sum math3d.Vec3
	for i := 0; i < len(ring); i++ {
		a := ring[i].Sub(c)
		b := ring[(i+1)%len(ring)].Sub(c)
		sum = sum.Add(a.Cross(b))
	}
	return 0.5 * sum.Norm()
}

type compAnalytical struct {
	ID       string  `json:"id"`
	Kind     string  `json:"kind"`
	Symm     bool    `json:"symmetric"`
	VolumeM3 float64 `json:"volume_m3"`
	AreaM2   float64 `json:"area_m2"`
}

func runCADAnalytical(args []string) {
	fs := flag.NewFlagSet("cad-analytical", flag.ExitOnError)
	ref := fs.String("ref", "f16", "Reference aircraft ID")
	stepOut := fs.String("step-out", "", "Output STEP AP242 path")
	internal := fs.Bool("internal", false, "Include internal structural bay solids")
	_ = fs.Parse(args)

	ac, err := loadRefAircraft(*ref)
	if err != nil {
		fmt.Fprintf(os.Stderr, "loadRefAircraft: %v\n", err)
		os.Exit(1)
	}

	var comps []compAnalytical
	var totalVol, totalArea float64

	for _, f := range ac.Geometry.Fuselages {
		ef, err := component.EvaluateFuselage(f, 24)
		if err != nil {
			continue
		}
		comps = append(comps, compAnalytical{
			ID:       f.ID,
			Kind:     "fuselage",
			VolumeM3: ef.Volume,
			AreaM2:   ef.WetArea,
		})
		totalVol += ef.Volume
		totalArea += ef.WetArea
	}

	for _, w := range ac.Geometry.Wings {
		ew, err := component.EvaluateWing(w, 41)
		if err != nil {
			continue
		}
		// Analytical spanwise frustum integral across wing stations (independent of PanelMesh).
		var halfVol float64
		for i := 1; i < len(ew.Stations); i++ {
			a0 := wingStationAreaM2(ew.Stations[i-1].Ring3D)
			a1 := wingStationAreaM2(ew.Stations[i].Ring3D)
			ds := math.Abs(ew.Stations[i].SpanY - ew.Stations[i-1].SpanY)
			halfVol += (ds / 3.0) * (a0 + a1 + math.Sqrt(a0*a1))
		}
		mult := 1.0
		if w.Symmetric {
			mult = 2.0
		}
		vol := halfVol * mult
		area := ew.Metrics.WetArea
		comps = append(comps, compAnalytical{
			ID:       w.ID,
			Kind:     "wing",
			Symm:     w.Symmetric,
			VolumeM3: vol,
			AreaM2:   area,
		})
		totalVol += vol
		totalArea += area
	}

	// Analytical body-of-revolution frustum integral for nacelles and stores
	// matching the 5-station parametric profile (independent of PanelMesh tessellation).
	nacelleFrustum := func(length, maxDia float64) (vol, area float64) {
		if length <= 1e-4 || maxDia <= 1e-4 {
			return 0, 0
		}
		rMax := 0.5 * maxDia
		stations := [5]struct{ frac, radScale float64 }{
			{0.00, 0.20},
			{0.15, 0.88},
			{0.50, 1.00},
			{0.85, 0.88},
			{1.00, 0.35},
		}
		// Exact circular frustum volume & lateral + endcap area (analytic calculus, not polygon mesh).
		r0 := rMax * stations[0].radScale
		area += math.Pi * r0 * r0
		for i := 1; i < len(stations); i++ {
			dx := (stations[i].frac - stations[i-1].frac) * length
			ra := rMax * stations[i-1].radScale
			rb := rMax * stations[i].radScale
			vol += (math.Pi * dx / 3.0) * (ra*ra + ra*rb + rb*rb)
			slant := math.Hypot(dx, rb-ra)
			area += math.Pi * (ra + rb) * slant
		}
		rEnd := rMax * stations[len(stations)-1].radScale
		area += math.Pi * rEnd * rEnd
		return vol, area
	}

	for _, n := range ac.Geometry.Nacelles {
		v, a := nacelleFrustum(n.Length, n.MaxDia)
		if v <= 0 {
			continue
		}
		mult := 1.0
		if n.Symmetric && math.Abs(n.OriginCAD.Y) > 0.05 {
			mult = 2.0
		}
		comps = append(comps, compAnalytical{
			ID:       n.ID,
			Kind:     "nacelle",
			Symm:     mult > 1.0,
			VolumeM3: v * mult,
			AreaM2:   a * mult,
		})
		totalVol += v * mult
		totalArea += a * mult
	}

	for _, st := range ac.Geometry.Stores {
		v, a := nacelleFrustum(st.Length, st.Diameter)
		if v <= 0 {
			continue
		}
		mult := 1.0
		if st.Symmetric && math.Abs(st.MountCAD.Y) > 0.05 {
			mult = 2.0
		}
		comps = append(comps, compAnalytical{
			ID:       st.ID,
			Kind:     "store",
			Symm:     mult > 1.0,
			VolumeM3: v * mult,
			AreaM2:   a * mult,
		})
		totalVol += v * mult
		totalArea += a * mult
	}

	var stepBytes int
	if *stepOut != "" {
		raw, err := cad.ExportSTEPAP242(ac, cad.STEPPMIOptions{
			IncludePMI:               true,
			IncludeInternalStructure: *internal,
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "ExportSTEPAP242: %v\n", err)
			os.Exit(1)
		}
		if err := os.WriteFile(*stepOut, raw, 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "write STEP: %v\n", err)
			os.Exit(1)
		}
		stepBytes = len(raw)
	}

	out := map[string]any{
		"ref":                     *ref,
		"include_internal":        *internal,
		"step_bytes":              stepBytes,
		"analytical_total_vol_m3": totalVol,
		"analytical_total_area_m2": totalArea,
		"components":              comps,
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(out)
}

func buildCleanSweptWing() *model.AircraftModel {
	ac := &model.AircraftModel{
		Meta: model.AircraftMetadata{ID: "vv_swept_wing", Name: "VV Clean Swept Wing"},
		Ref:  model.ReferenceGeom{SRef: 15.0, BRef: 10.0, CRef: 1.555556, MRCCAD: math3d.Vec3{X: 0.75, Y: 0, Z: 0}},
		Geometry: model.GeometryTree{
			Wings: []model.WingSpec{{
				ID:        "main_wing",
				Name:      "Main Wing",
				Role:      "main_wing",
				Symmetric: true,
				OriginCAD: math3d.Vec3{X: 0, Y: 0, Z: 0},
				Sections: []model.WingSection{
					{SpanY: 0.0, Chord: 2.0, SweepRad: 25.0 * deg2Rad, Dihedral: 3.0 * deg2Rad, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
					{SpanY: 5.0, Chord: 1.0, SweepRad: 25.0 * deg2Rad, Dihedral: 3.0 * deg2Rad, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
				},
			}},
		},
	}
	_ = ac.Finalize()
	return ac
}

func buildCleanWingTailAC() *model.AircraftModel {
	ac := &model.AircraftModel{
		Meta: model.AircraftMetadata{ID: "vv_wing_tail", Name: "VV Clean Wing-Tail Aircraft"},
		Ref:  model.ReferenceGeom{SRef: 16.0, BRef: 10.0, CRef: 1.633333, MRCCAD: math3d.Vec3{X: 0.70, Y: 0, Z: 0}},
		Geometry: model.GeometryTree{
			Wings: []model.WingSpec{
				{
					ID:        "main_wing",
					Name:      "Main Wing",
					Role:      "main_wing",
					Symmetric: true,
					OriginCAD: math3d.Vec3{X: 0.0, Y: 0.0, Z: 0.0},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 2.0, SweepRad: 15.0 * deg2Rad, Dihedral: 5.0 * deg2Rad, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
						{SpanY: 5.0, Chord: 1.2, SweepRad: 15.0 * deg2Rad, Dihedral: 5.0 * deg2Rad, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
					},
				},
				{
					ID:        "hstab",
					Name:      "Horizontal Tail",
					Role:      "hstab",
					Symmetric: true,
					OriginCAD: math3d.Vec3{X: 5.2, Y: 0.0, Z: 0.3},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 1.0, SweepRad: 10.0 * deg2Rad, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
						{SpanY: 1.8, Chord: 0.6, SweepRad: 10.0 * deg2Rad, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
					},
				},
				{
					ID:        "vstab",
					Name:      "Vertical Tail",
					Role:      "vstab",
					Symmetric: false,
					OriginCAD: math3d.Vec3{X: 5.0, Y: 0.0, Z: 0.2},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 1.2, SweepRad: 20.0 * deg2Rad, Dihedral: 90.0 * deg2Rad, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
						{SpanY: 1.5, Chord: 0.7, SweepRad: 20.0 * deg2Rad, Dihedral: 90.0 * deg2Rad, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
					},
				},
			},
		},
	}
	_ = ac.Finalize()
	return ac
}

func evalVLMCases(ac *model.AircraftModel, avlPath string) (map[string]any, error) {
	ctx := context.Background()
	wings := make([]*component.EvaluatedWing, 0, len(ac.Geometry.Wings))
	for _, w := range ac.Geometry.Wings {
		ew, err := component.EvaluateWing(w, 41)
		if err != nil {
			return nil, err
		}
		wings = append(wings, ew)
	}
	var avlBuf bytes.Buffer
	if err := geomio.WriteAVL(&avlBuf, ac, wings); err != nil {
		return nil, err
	}
	if err := os.WriteFile(avlPath, avlBuf.Bytes(), 0o644); err != nil {
		return nil, err
	}

	vlmGM := mesh.BuildVLMMesh(wings, mesh.VLMConfig{
		NChord:      8,
		NSpanPerSeg: 12,
		CosineChord: true,
		CosineSpan:  true,
	})
	vlm := geombridge.ConvertVLMMesh(ac, vlmGM)

	alphas := []float64{-4, 0, 4, 8, 12}
	alphaRows := make([]map[string]any, 0, len(alphas))
	var derivs map[string]any
	for _, aDeg := range alphas {
		wantDerivs := aDeg == 4
		sol, err := l2.Solve(ctx, vlm, l2.Config{
			Formulation:   l2.FormHorseshoe,
			Mach:          0.0,
			Alpha:         aDeg * deg2Rad,
			Beta:          0.0,
			ComputeDerivs: wantDerivs,
		})
		if err != nil {
			return nil, err
		}
		alphaRows = append(alphaRows, map[string]any{
			"alpha_deg": aDeg,
			"cl":        sol.CL,
			"cdi":       sol.CDiTrefftz,
			"cm":        sol.Cm,
			"oswald_e":  sol.OswaldE,
		})
		if wantDerivs {
			xnp := ac.Ref.MRCCAD.X
			if math.Abs(sol.Derivs.CLAlpha) > 1e-9 {
				xnp = ac.Ref.MRCCAD.X - (sol.Derivs.CmAlpha/sol.Derivs.CLAlpha)*ac.Ref.CRef
			}
			derivs = map[string]any{
				"cla": sol.Derivs.CLAlpha,
				"cma": sol.Derivs.CmAlpha,
				"xnp": xnp,
				"clb": sol.Derivs.ClBeta,
				"cnb": sol.Derivs.CnBeta,
				"cyb": sol.Derivs.CYBeta,
			}
		}
	}

	solBeta, err := l2.Solve(ctx, vlm, l2.Config{
		Formulation: l2.FormHorseshoe,
		Mach:        0.0,
		Alpha:       4.0 * deg2Rad,
		Beta:        5.0 * deg2Rad,
	})
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"avl_path": avlPath,
		"alphas":   alphaRows,
		"derivs":   derivs,
		"beta5": map[string]any{
			"cl": solBeta.CL,
			"cy": solBeta.CY,
			"cl_roll": solBeta.Cl,
			"cn": solBeta.Cn,
		},
	}, nil
}

func runAeroBench(args []string) {
	fs := flag.NewFlagSet("aero-bench", flag.ExitOnError)
	avlDir := fs.String("avl-dir", os.TempDir(), "Directory to write .avl files")
	_ = fs.Parse(args)

	sweptRes, err := evalVLMCases(buildCleanSweptWing(), filepath.Join(*avlDir, "swept_wing.avl"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "swept_wing VLM: %v\n", err)
		os.Exit(1)
	}
	acRes, err := evalVLMCases(buildCleanWingTailAC(), filepath.Join(*avlDir, "wing_tail_ac.avl"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "wing_tail_ac VLM: %v\n", err)
		os.Exit(1)
	}

	// 4B: ONERA M6 Wing (M=0.8395, alpha=3.06 deg)
	// b/2=1.1963 m, c_root=0.8059 m, c_tip=0.451 m, LE sweep=30.0 deg, symmetric 9.8% airfoil
	cRoot, cTip, halfSpan := 0.8059, 0.451, 1.1963
	sRefM6 := 2.0 * 0.5 * (cRoot + cTip) * halfSpan
	taper := cTip / cRoot
	macM6 := (2.0 / 3.0) * cRoot * (1 + taper + taper*taper) / (1 + taper)
	oneraAc := &model.AircraftModel{
		Meta: model.AircraftMetadata{ID: "onera_m6", Name: "ONERA M6 Wing"},
		Ref:  model.ReferenceGeom{SRef: sRefM6, BRef: 2.0 * halfSpan, CRef: macM6, MRCCAD: math3d.Vec3{X: 0.25 * macM6, Y: 0, Z: 0}},
		Geometry: model.GeometryTree{
			Wings: []model.WingSpec{{
				ID:        "onera_m6",
				Name:      "ONERA M6 Wing",
				Role:      "main_wing",
				Symmetric: true,
				OriginCAD: math3d.Vec3{},
				Sections: []model.WingSection{
					{SpanY: 0.0, Chord: cRoot, SweepRad: 30.0 * deg2Rad, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0010", ThickMax: 0.098}},
					{SpanY: halfSpan, Chord: cTip, SweepRad: 30.0 * deg2Rad, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0010", ThickMax: 0.098}},
				},
			}},
		},
	}
	_ = oneraAc.Finalize()
	ewM6, err := component.EvaluateWing(oneraAc.Geometry.Wings[0], 41)
	if err != nil {
		fmt.Fprintf(os.Stderr, "ONERA M6 EvaluateWing: %v\n", err)
		os.Exit(1)
	}
	vlmM6GM := mesh.BuildVLMMesh([]*component.EvaluatedWing{ewM6}, mesh.VLMConfig{NChord: 10, NSpanPerSeg: 16, CosineChord: true, CosineSpan: true})
	vlmM6 := geombridge.ConvertVLMMesh(oneraAc, vlmM6GM)
	solM6, err := l2.Solve(context.Background(), vlmM6, l2.Config{
		Formulation: l2.FormHorseshoe,
		Mach:        0.8395,
		Alpha:       3.06 * deg2Rad,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "ONERA M6 VLM: %v\n", err)
		os.Exit(1)
	}
	// Quarter-chord sweep of ONERA M6: tan(L_qc) = tan(30 deg) - 0.25*(c_r - c_t)/halfSpan = 26.7 deg
	sweepQC := math.Atan(math.Tan(30.0*deg2Rad) - 0.25*(cRoot-cTip)/halfSpan)
	transM6 := highspeed.EvaluateTransonic(0.8395, solM6.CL, 0.098, sweepQC, false)
	// Turbulent flat-plate skin friction at AGARD AR-138 Re = 11.72e6 + Raymer form factor
	reM6 := 11.72e6
	cfM6 := 0.455 / math.Pow(math.Log10(reM6), 2.58)
	ffM6 := (1.0 + 0.6/0.30*0.098 + 100.0*math.Pow(0.098, 4)) * (1.34 * math.Pow(0.8395, 0.18) * math.Pow(math.Cos(sweepQC), 0.28))
	cd0M6 := 2.0 * cfM6 * ffM6

	// 4C: Supersonic Oblique Shock, Prandtl-Meyer, and 10% Diamond Wedge
	machs := []float64{1.5, 2.5, 5.0}
	thetasDeg := []float64{5.0, 10.0, 15.0}
	var shocks []map[string]any
	for _, m1 := range machs {
		for _, tDeg := range thetasDeg {
			sh, err := highspeed.ObliqueShock(m1, tDeg*deg2Rad)
			if err != nil {
				fmt.Fprintf(os.Stderr, "ObliqueShock(M=%.1f, th=%.1f): %v\n", m1, tDeg, err)
				os.Exit(1)
			}
			shocks = append(shocks, map[string]any{
				"m1":        m1,
				"theta_deg": tDeg,
				"beta_rad":  sh.BetaRad,
				"m2":        sh.M2,
				"p2_p1":     sh.P2OverP1,
				"t2_t1":     sh.T2OverT1,
				"detached":  sh.Detached,
			})
		}
	}
	var pms []map[string]any
	diamond := &aero.AirfoilSection{
		Points: []math3d.Vec2{
			{X: 1.0, Y: 0.0},
			{X: 0.5, Y: 0.05},
			{X: 0.0, Y: 0.0},
			{X: 0.5, Y: -0.05},
			{X: 1.0, Y: 0.0},
		},
	}
	var wedges []map[string]any
	for _, m1 := range machs {
		nu := highspeed.PrandtlMeyerNu(m1)
		mInv, err := highspeed.InversePrandtlMeyer(nu)
		if err != nil {
			fmt.Fprintf(os.Stderr, "InversePrandtlMeyer(M=%.1f): %v\n", m1, err)
			os.Exit(1)
		}
		pms = append(pms, map[string]any{"m": m1, "nu_rad": nu, "m_inv": mInv})

		prof, err := highspeed.ShockExpansion2DProfile(diamond, m1, 0.0)
		if err != nil {
			fmt.Fprintf(os.Stderr, "ShockExpansion2DProfile(M=%.1f): %v\n", m1, err)
			os.Exit(1)
		}
		wedges = append(wedges, map[string]any{"m": m1, "cl": prof.Cl, "cdw": prof.Cdw})
	}

	out := map[string]any{
		"swept_wing":   sweptRes,
		"wing_tail_ac": acRes,
		"onera_m6": map[string]any{
			"cl_vlm":      solM6.CL,
			"cdi_vlm":     solM6.CDiTrefftz,
			"cd_wave":     transM6.CDWave,
			"cd0_viscous": cd0M6,
			"cd_total":    solM6.CDiTrefftz + transM6.CDWave + cd0M6,
			"m_dd":        transM6.Mdd,
			"m_cr":        transM6.Mcr,
		},
		"oblique_shocks": shocks,
		"prandtl_meyer":  pms,
		"diamond_wedge":  wedges,
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(out)
}
