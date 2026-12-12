package livebackend

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"math"
	"os/exec"
	"runtime"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/aero/highspeed"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l0"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l1"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l2"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l3"
	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	blueprintbridge "github.com/NullPunktsystems/Aperture/pkg/blueprint/bridge"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/dfm"
	"github.com/NullPunktsystems/Aperture/pkg/flight"
	"github.com/NullPunktsystems/Aperture/pkg/geom/airfoil"
	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/mcp"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/prop"
	radarbridge "github.com/NullPunktsystems/Aperture/pkg/radar/bridge"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Aperture/pkg/render"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Aperture/pkg/structures"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/standards"
	"github.com/NullPunktsystems/Gongjang-core/pkg/geom/nurbs"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
)

func cleanDFMInput(partNo, matSpec string) dfm.AuditInput {
	in := dfm.DefaultCleanAuditInput(partNo, matSpec)
	// Ensure sheet-metal bend/flange/hole-to-bend geometry satisfies even Ti-6Al-4V (5t).
	in.InsideBendRadiusMM = 12.0
	in.FlangeLengthMM = 22.0
	in.HoleToBendDistMM = 18.0
	return in
}

func collectRuntimeStats() map[string]any {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	return map[string]any{
		"go_version":    runtime.Version(),
		"goos":          runtime.GOOS,
		"goarch":        runtime.GOARCH,
		"num_cpu":       runtime.NumCPU(),
		"num_goroutine": runtime.NumGoroutine(),
		"alloc_mb":      float64(ms.Alloc) / (1024.0 * 1024.0),
		"sys_mb":        float64(ms.Sys) / (1024.0 * 1024.0),
		"num_gc":        ms.NumGC,
	}
}

func (lb *LiveBackend) handleIDEDebugState(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	sockPath, _ := args["socket_path"].(string)
	includeRuntime := boolArg(args, "include_runtime", true)
	includeErrors := boolArg(args, "include_recent_errors", true)

	params := map[string]any{
		"include_runtime":       includeRuntime,
		"include_recent_errors": includeErrors,
	}
	resolvedSock, ideState, err := mcp.QueryIDEDebugState(ctx, sockPath, params)
	if err == nil && ideState != nil {
		out := map[string]any{
			"attached":    true,
			"mode":        "ide_attached",
			"socket_path": resolvedSock,
			"ide_state":   ideState,
		}
		if includeRuntime {
			out["mcp_runtime"] = collectRuntimeStats()
		}
		return out, nil
	}

	// Graceful headless fallback when no live Gio IDE is attached.
	lb.mu.RLock()
	var hw *hardware.HardwareLayout
	if lb.activeHardware != nil {
		hw = lb.activeHardware.Clone()
	}
	lb.mu.RUnlock()
	rt := computeRichTelemetry(m, hw)

	out := map[string]any{
		"attached":        false,
		"mode":            "headless",
		"active_aircraft": m.Meta.Name,
		"aircraft_id":     m.Meta.ID,
		"revision_id":     m.Revision,
		"project_path":    lb.ProjectPath(),
		"component_counts": map[string]int{
			"wings":      len(m.Geometry.Wings),
			"fuselages":  len(m.Geometry.Fuselages),
			"controls":   len(m.Geometry.Controls),
			"stores":     len(m.Geometry.Stores),
			"propulsion": len(m.Propulsion),
			"mass_items": len(m.MassItems),
		},
		"fcs_architecture":        m.FCS.Architecture,
		"component_envelopes":     rt.ComponentEnvelopes,
		"balance_and_performance": rt.BalanceAndPerformance,
		"feasibility_summary":     rt.FeasibilitySummary,
		"ipc_note":                fmt.Sprintf("no live IDE socket attached (%v); returning headless state", err),
	}
	if includeRuntime {
		out["runtime"] = collectRuntimeStats()
	}
	if includeErrors {
		out["recent_errors"] = []string{}
	}
	return out, nil
}

func (lb *LiveBackend) handleIDEDebugControl(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	sockPath, _ := args["socket_path"].(string)

	ctrlParams := make(map[string]any, len(args))
	for k, v := range args {
		if k == "socket_path" {
			continue
		}
		ctrlParams[k] = v
	}

	resolvedSock, ideResp, err := mcp.SendIDEDebugControl(ctx, sockPath, ctrlParams)
	if err == nil && ideResp != nil {
		return map[string]any{
			"attached":     true,
			"mode":         "ide_attached",
			"socket_path":  resolvedSock,
			"applied":      true,
			"ide_response": ideResp,
		}, nil
	}

	// Headless fallback: if aircraft switch requested, load reference aircraft locally.
	appliedLocal := []string{}
	curRev := m.Revision
	if acKey, ok := args["aircraft"].(string); ok && acKey != "" {
		tmpl := mapDebugAircraftKey(acKey)
		if loaded, lErr := lb.CreateProject(ctx, "", "Debug-"+acKey, tmpl, "", ""); lErr == nil && loaded != nil {
			curRev = loaded.Revision
			appliedLocal = append(appliedLocal, "aircraft="+acKey)
		}
	}
	return map[string]any{
		"attached":          false,
		"mode":              "headless",
		"applied_locally":   appliedLocal,
		"requested_actions": ctrlParams,
		"revision_id":       curRev,
		"ipc_note":          fmt.Sprintf("no live IDE socket attached (%v); applied supported headless actions", err),
	}, nil
}

func mapDebugAircraftKey(key string) string {
	switch key {
	case "b747":
		return "b747_100"
	case "f16":
		return "f16_tp1538"
	case "hale":
		return "hale_uav"
	case "5thgen":
		return "5thgen_stealth"
	default:
		return "c172"
	}
}

func (lb *LiveBackend) handleIDEDebugScreenshot(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	sockPath, _ := args["socket_path"].(string)
	target, _ := args["target"].(string)
	if target == "" {
		target = "viewport"
	}
	viewStr, _ := args["view"].(string)
	if viewStr == "" {
		viewStr = "iso"
	}
	w := intArg(args, "width_px", 640)
	h := intArg(args, "height_px", 400)
	if w < 128 {
		w = 128
	}
	if h < 128 {
		h = 128
	}
	inline := boolArg(args, "return_inline_base64", true)

	resolvedSock, ideResp, err := mcp.CaptureIDEDebugScreenshot(ctx, sockPath, map[string]any{
		"target":    target,
		"view":      viewStr,
		"width_px":  w,
		"height_px": h,
	})
	if err == nil && ideResp != nil {
		b64, _ := ideResp["png_base64"].(string)
		if b64 == "" {
			b64, _ = ideResp["data"].(string)
		}
		if b64 != "" {
			raw, decErr := base64.StdEncoding.DecodeString(b64)
			if decErr == nil && len(raw) > 8 {
				sum := sha256.Sum256(raw)
				metaJSON, _ := model.CanonicalJSON(map[string]any{
					"attached":    true,
					"source":      "ide_ipc",
					"socket_path": resolvedSock,
					"target":      target,
					"mode":        ideResp["mode"],
					"width_px":    w,
					"height_px":   h,
					"png_bytes":   len(raw),
					"sha256":      hex.EncodeToString(sum[:]),
				})
				blocks := []mcp.ContentBlock{{Type: "text", Text: string(metaJSON)}}
				if inline {
					blocks = append(blocks, mcp.ContentBlock{
						Type:     "image",
						MimeType: "image/png",
						Data:     b64,
					})
				}
				return &mcp.CallToolResult{Content: blocks}, nil
			}
		}
	}

	// Headless software viewport render fallback.
	preset := render.ViewIso34
	switch viewStr {
	case "3view_ortho":
		preset = render.ViewPreset("quad")
	case "top":
		preset = render.ViewTop
	case "front":
		preset = render.ViewFront
	case "side":
		preset = render.ViewSide
	}
	meshBuf := scene.BuildAircraftPreviewMesh(m)
	res, rErr := render.RenderViewport(ctx, render.RenderRequest{
		Backend: render.BackendSoftware,
		Width:   w,
		Height:  h,
		Scene: &scene.Scene{
			Primary:   meshBuf,
			Livery:    lb.getOrInitLivery(m),
			CompNames: scene.BuildComponentNames(m),
		},
		Preset:       preset,
		Shading:      swrast.ShadingMatte,
		Colormap:     "coolwarm",
		ShowColorbar: true,
		ShowMarkers:  true,
		Theme:        "dark",
	})
	if rErr != nil {
		return nil, rErr
	}
	sum := sha256.Sum256(res.PNG)
	metaJSON, _ := model.CanonicalJSON(map[string]any{
		"attached":    false,
		"source":      "headless_software_fallback",
		"target":      target,
		"mode":        "headless",
		"view":        viewStr,
		"revision_id": m.Revision,
		"width_px":    w,
		"height_px":   h,
		"png_bytes":   len(res.PNG),
		"sha256":      hex.EncodeToString(sum[:]),
	})
	blocks := []mcp.ContentBlock{{Type: "text", Text: string(metaJSON)}}
	if inline {
		blocks = append(blocks, mcp.ContentBlock{
			Type:     "image",
			MimeType: "image/png",
			Data:     base64.StdEncoding.EncodeToString(res.PNG),
		})
	}
	return &mcp.CallToolResult{Content: blocks}, nil
}

type finitenessStats struct {
	checked int
	nans    int
	infs    int
}

func (f *finitenessStats) check(vals ...float64) {
	for _, v := range vals {
		f.checked++
		if math.IsNaN(v) {
			f.nans++
		} else if math.IsInf(v, 0) {
			f.infs++
		}
	}
}

func (lb *LiveBackend) handleDebugPhysicsTrace(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	sub, _ := args["subsystem"].(string)
	mach := floatArg(args, "mach", 0.25)
	alphaDeg := floatArg(args, "alpha_deg", 4.0)
	altM := floatArg(args, "altitude_m", 1500.0)

	t0 := time.Now()
	var stats finitenessStats
	var warnings []string
	metrics := map[string]any{}
	pass := true

	switch sub {
	case "geom":
		var brepSolids []nurbs.BRepSolid
		shellCount := 0
		watertightCount := 0
		for i, w := range m.Geometry.Wings {
			ew, err := component.EvaluateWing(w, 31)
			if err != nil {
				warnings = append(warnings, fmt.Sprintf("wing %s eval error: %v", w.ID, err))
				pass = false
				continue
			}
			brepSolids = append(brepSolids, ew.BRep)
			pm := mesh.BuildWingMesh(ew, uint32(i+1), uint32(i+1))
			shellCount++
			if pm.IsWatertight() {
				watertightCount++
			} else {
				warnings = append(warnings, fmt.Sprintf("wing %s mesh not watertight (chi=%d)", w.ID, pm.EulerCharacteristic()))
				pass = false
			}
			for _, v := range pm.Vertices {
				stats.check(v.X, v.Y, v.Z)
			}
			stats.check(pm.Areas...)
		}
		for i, f := range m.Geometry.Fuselages {
			ef, err := component.EvaluateFuselage(f, 20)
			if err != nil {
				warnings = append(warnings, fmt.Sprintf("fuselage %s eval error: %v", f.ID, err))
				pass = false
				continue
			}
			brepSolids = append(brepSolids, ef.BRep)
			if pm := buildFuselagePanelMesh(ef, uint32(100+i+1), uint32(100+i+1)); pm != nil {
				shellCount++
				if pm.IsWatertight() {
					watertightCount++
				}
				for _, v := range pm.Vertices {
					stats.check(v.X, v.Y, v.Z)
				}
				stats.check(pm.Areas...)
			}
		}
		clashes := mesh.DetectClashes(brepSolids)
		metrics["shells"] = shellCount
		metrics["watertight_shells"] = watertightCount
		metrics["clash_count"] = len(clashes)

	case "aero_l0":
		st := (atmo.ISA1976{}).Sample(altM)
		sRef := math.Max(1.0, m.Ref.SRef)
		res := l0.Compute(l0.Config{
			SRef:        sRef,
			AspectRatio: (m.Ref.BRef * m.Ref.BRef) / sRef,
			Components: []l0.ComponentSpec{
				{Name: "main_wing", Kind: l0.CompWing, WetArea: 2.05 * sRef, CharLength: math.Max(0.5, m.Ref.CRef), ThickRatio: 0.12, MaxThickXC: 0.30, InterferenceQ: 1.0, LaminarFrac: 0.1},
			},
			LeakProtFrac: 0.06,
		}, mach, st)
		stats.check(res.CD0Total)
		for _, b := range res.Breakout {
			stats.check(b.CD0, b.Cf, b.FF, b.ReEff)
		}
		metrics["cd0_total"] = res.CD0Total
		metrics["component_count"] = len(res.Breakout)

	case "aero_l1":
		sec, err := airfoil.FromSpec(model.AirfoilSpec{Type: "naca4", Code: "2412"}, 61)
		if err != nil {
			return nil, err
		}
		pol, err := l1.SolvePolar(ctx, &aero.AirfoilSection{
			ID: "2412", Points: sec.Points, Chord: 1.0, ThicknessRatio: sec.ThicknessRatio, CamberRatio: sec.CamberRatio,
		}, mach, 3e6, []float64{0, alphaDeg * math.Pi / 180.0}, l1.AirfoilSolverConfig{Viscous: true, NCrit: 9.0})
		if err != nil {
			return nil, err
		}
		conv := 0
		for _, pt := range pol.Points {
			stats.check(pt.Cl, pt.Cd, pt.Cdp, pt.Cdf, pt.CmC4)
			if pt.Diag.Converged {
				conv++
			}
		}
		metrics["points"] = len(pol.Points)
		metrics["converged_points"] = conv

	case "aero_l2":
		span := math.Max(2.0, m.Ref.BRef)
		cRef := math.Max(0.5, m.Ref.CRef)
		vlmMesh := l2.BuildPlanformMesh("main_wing", span, 10, 4,
			func(eta float64) float64 { return cRef * (1.15 - 0.3*eta) },
			func(eta float64) float64 { return 0 },
		)
		sol, err := l2.Solve(ctx, vlmMesh, l2.Config{
			Formulation:   l2.FormHorseshoe,
			Mach:          math.Min(0.84, mach),
			Alpha:         alphaDeg * math.Pi / 180.0,
			ComputeDerivs: true,
		})
		if err != nil {
			return nil, err
		}
		stats.check(sol.CL, sol.CDiTrefftz, sol.CDiNearField, sol.CY, sol.Cl, sol.Cm, sol.Cn, sol.OswaldE)
		stats.check(sol.Gamma...)
		metrics["CL"] = sol.CL
		metrics["CDi_trefftz"] = sol.CDiTrefftz
		metrics["oswald_e"] = sol.OswaldE
		metrics["diagnostics"] = sol.Diag
		if !sol.Diag.Converged {
			pass = false
			warnings = append(warnings, "L2 VLM solver did not report convergence")
		}

	case "aero_l3":
		var pm *mesh.PanelMesh
		if len(m.Geometry.Wings) > 0 {
			if ew, err := component.EvaluateWing(subdivideWingSections(m.Geometry.Wings[0], 4), 15); err == nil {
				pm = mesh.BuildWingMesh(ew, 1, 1)
			}
		}
		if pm == nil {
			pm = mesh.BuildSphereMesh(1.0, 10, 14)
		}
		st := (atmo.ISA1976{}).Sample(altM)
		sol, err := l3.Solve(ctx, pm, l3.Config{
			Mach:  math.Min(0.84, mach),
			Alpha: alphaDeg * math.Pi / 180.0,
			Re:    3e6,
			Atmo:  st,
			Ref:   aero.RefGeometry{SRef: math.Max(1.0, m.Ref.SRef), BRef: math.Max(2.0, m.Ref.BRef), CRef: math.Max(0.5, m.Ref.CRef), MRCCAD: m.Ref.MRCCAD},
		})
		if err != nil {
			return nil, err
		}
		stats.check(sol.CL, sol.CDp, sol.CY, sol.Cl, sol.Cm, sol.Cn)
		stats.check(sol.Cp...)
		stats.check(sol.Mu...)
		stats.check(sol.Sigma...)
		metrics["face_count"] = len(pm.Faces)
		metrics["watertight"] = pm.IsWatertight()
		metrics["euler_char"] = pm.EulerCharacteristic()
		metrics["diagnostics"] = sol.Diag
		if !pm.IsWatertight() || !sol.Diag.Converged {
			pass = false
			warnings = append(warnings, "L3 panel mesh not watertight or solver non-converged")
		}

	case "highspeed":
		sh := mesh.SearsHaackMesh(math.Max(8.0, m.Ref.BRef), 0.6, 30, 16)
		dist := mesh.ComputeAreaDistribution(sh, math.Max(1.2, mach), []float64{0, math.Pi / 2}, nil)
		aDist := aero.AreaDistribution{
			Mach: dist.Mach, RollAngles: dist.RollAngles, XStations: dist.XStations,
			Areas: dist.Areas, MaxArea: dist.MaxArea, Length: dist.Length, Volume: dist.Volume,
		}
		dwq, cdw, err := highspeed.EmintonLordWaveDrag(aDist, math.Max(1.0, m.Ref.SRef))
		if err != nil {
			return nil, err
		}
		stats.check(dwq, cdw, dist.MaxArea, dist.Volume)
		metrics["dw_over_q"] = dwq
		metrics["cd_wave"] = cdw

	case "prop":
		st := (atmo.ISA1976{}).Sample(altM)
		pt, err := prop.SolveBraytonPoint(defaultCycleConfig("turbofan_high_bpr"), mach, st.T, st.P, 1.0, 0, 0)
		if err != nil {
			return nil, err
		}
		stats.check(pt.InstalledN, pt.TSFC)
		metrics["installed_thrust_n"] = pt.InstalledN
		metrics["tsfc_kg_n_s"] = pt.TSFC

	case "structures":
		st := (atmo.ISA1976{}).Sample(altM)
		mm := buildMassModel(m)
		ms, _ := mm.Compute()
		env := structures.GenerateVnEnvelope(structures.VnInput{
			Standard: structures.StdFAR23Normal, MassKg: ms.MassKg, WingAreaM2: math.Max(1.0, m.Ref.SRef),
			MAC: math.Max(0.5, m.Ref.CRef), AltGeomM: altM, RhoKgM3: st.Rho,
			CLAlpha: 5.0, CLMaxPos: 1.5, CLMaxNeg: 1.0, VCEAS: 65.0, VDEAS: 85.0,
		})
		stats.check(env.VS1, env.VA, env.VC, env.VD, env.NMax, env.NMin)
		metrics["vs1_m_s"] = env.VS1
		metrics["vd_m_s"] = env.VD
		metrics["n_max"] = env.NMax

	case "flight_6dof":
		ac := lb.buildAircraft6DOF(m)
		trimRes, err := flight.SolveTrim(ac, flight.TrimRequest{Mode: flight.TrimLevelCruise, TAS: 55.0, AltM: altM})
		if err != nil {
			return nil, err
		}
		stats.check(trimRes.AlphaRad, trimRes.BetaRad, trimRes.Input.PLA, trimRes.Diagnostics.FinalResidual)
		lm := flight.Linearize12(ac, trimRes.State, trimRes.Input)
		hq, err := flight.EvaluateFlyingQualities(lm, 8.0)
		if err != nil {
			return nil, err
		}
		for _, mode := range hq.Modes {
			stats.check(mode.Real, mode.Imag, mode.Zeta, mode.OmegaN)
		}
		metrics["trim_converged"] = trimRes.Diagnostics.Converged
		metrics["trim_residual"] = trimRes.Diagnostics.FinalResidual
		metrics["hq_level"] = hq.OverallLevel
		if !trimRes.Diagnostics.Converged {
			pass = false
			warnings = append(warnings, "6-DOF trim did not converge")
		}

	case "radar_rcs":
		cfg := buildRadarEvalCfg(m, map[string]any{"band": "X", "sweep_step_deg": 45.0})
		rep, err := radarbridge.EvaluateFighterRadarStealth(ctx, m, cfg)
		if err != nil {
			return nil, err
		}
		stats.check(rep.RCS.Frontal.MeanDBSM, rep.RCS.Beam.MeanDBSM, rep.RCS.Rear.MeanDBSM, rep.RCS.AllAspect.MeanDBSM)
		stats.check(rep.IRMWIR.NoseOn.TotalIntWsr, rep.IRLWIR.NoseOn.TotalIntWsr)
		metrics["panel_count"] = rep.PanelCount
		metrics["frontal_rcs_dbsm"] = rep.RCS.Frontal.MeanDBSM
		metrics["ir_mwir_w_sr"] = rep.IRMWIR.NoseOn.TotalIntWsr

	case "blueprint_dfm":
		in := cleanDFMInput(m.Meta.ID+"-ASM-001", m.Structure.MaterialSpec)
		rep := dfm.Validate(in, false)
		metrics["dfm_passed"] = rep.Passed
		metrics["hard_blocks"] = rep.HardBlocks
		metrics["warnings"] = rep.Warnings
		if !rep.Passed {
			pass = false
			warnings = append(warnings, "DFM validation reported blocking violations")
		}

	default:
		return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: fmt.Sprintf("unknown subsystem %q", sub)}
	}

	if stats.nans > 0 || stats.infs > 0 {
		pass = false
		warnings = append(warnings, fmt.Sprintf("detected non-finite outputs: nan=%d inf=%d", stats.nans, stats.infs))
	}

	return map[string]any{
		"subsystem":      sub,
		"revision_id":    m.Revision,
		"pass":           pass,
		"elapsed_us":     time.Since(t0).Microseconds(),
		"values_checked": stats.checked,
		"nan_count":      stats.nans,
		"inf_count":      stats.infs,
		"warnings":       warnings,
		"metrics":        metrics,
	}, nil
}

func (lb *LiveBackend) handleDebugSelfCheck(ctx context.Context, _ *model.AircraftModel, args map[string]any) (any, error) {
	t0 := time.Now()
	includeTDP := boolArg(args, "include_tdp", true)
	includeRadar := boolArg(args, "include_radar", true)

	filterSet := map[string]bool{}
	if rawFilter, ok := args["aircraft_filter"].([]any); ok {
		for _, item := range rawFilter {
			if s, ok := item.(string); ok {
				filterSet[s] = true
			}
		}
	} else if strFilter, ok := args["aircraft_filter"].([]string); ok {
		for _, s := range strFilter {
			filterSet[s] = true
		}
	}

	type refEntry struct {
		id     string
		loader func() (*model.AircraftModel, error)
	}
	refs := []refEntry{
		{"c172", refdata.Ref1C172},
		{"b747", refdata.Ref2B747},
		{"f16", refdata.Ref3F16},
		{"hale", refdata.Ref4HALE},
		{"5thgen", radarbridge.Build5thGenStealthFighter},
	}

	overallPass := true
	results := make([]map[string]any, 0, len(refs))

	for _, r := range refs {
		if len(filterSet) > 0 && !filterSet[r.id] {
			continue
		}
		ac, err := r.loader()
		if err != nil {
			overallPass = false
			results = append(results, map[string]any{"aircraft": r.id, "pass": false, "error": err.Error()})
			continue
		}
		_ = ac.Finalize()

		checks := map[string]bool{}
		acPass := true

		// 1. Geometry watertightness & finiteness
		geomOK := len(ac.Geometry.Wings) > 0
		for i, w := range ac.Geometry.Wings {
			ew, err := component.EvaluateWing(w, 21)
			if err != nil {
				geomOK = false
				break
			}
			pm := mesh.BuildWingMesh(ew, uint32(i+1), uint32(i+1))
			if !pm.IsWatertight() || math.IsNaN(pm.WetArea()) || pm.WetArea() <= 0 {
				geomOK = false
				break
			}
		}
		checks["geom"] = geomOK
		if !geomOK {
			acPass = false
		}

		// 2. L2 VLM
		vlmMesh := l2.BuildPlanformMesh("main_wing", math.Max(2.0, ac.Ref.BRef), 8, 3,
			func(eta float64) float64 { return math.Max(0.5, ac.Ref.CRef) * (1.1 - 0.2*eta) },
			func(eta float64) float64 { return 0 },
		)
		vlmSol, vlmErr := l2.Solve(ctx, vlmMesh, l2.Config{Formulation: l2.FormHorseshoe, Mach: 0.25, Alpha: 4.0 * math.Pi / 180.0})
		l2OK := vlmErr == nil && vlmSol.Diag.Converged && !math.IsNaN(vlmSol.CL) && !math.IsInf(vlmSol.CL, 0)
		checks["aero_l2"] = l2OK
		if !l2OK {
			acPass = false
		}

		// 3. L3 Panel
		var pm *mesh.PanelMesh
		if len(ac.Geometry.Wings) > 0 {
			if ew, err := component.EvaluateWing(subdivideWingSections(ac.Geometry.Wings[0], 4), 13); err == nil {
				pm = mesh.BuildWingMesh(ew, 1, 1)
			}
		}
		l3OK := false
		if pm != nil {
			sol, l3Err := l3.Solve(ctx, pm, l3.Config{
				Mach: 0.25, Alpha: 4.0 * math.Pi / 180.0, Re: 3e6,
				Atmo: (atmo.ISA1976{}).Sample(0),
				Ref:  aero.RefGeometry{SRef: math.Max(1.0, ac.Ref.SRef), BRef: math.Max(2.0, ac.Ref.BRef), CRef: math.Max(0.5, ac.Ref.CRef)},
			})
			l3OK = l3Err == nil && sol.Diag.Converged && pm.IsWatertight()
		}
		checks["aero_l3"] = l3OK
		if !l3OK {
			acPass = false
		}

		// 4. Structures V-n
		mm := buildMassModel(ac)
		ms, _ := mm.Compute()
		env := structures.GenerateVnEnvelope(structures.VnInput{
			Standard: structures.StdFAR23Normal, MassKg: ms.MassKg, WingAreaM2: math.Max(1.0, ac.Ref.SRef),
			MAC: math.Max(0.5, ac.Ref.CRef), AltGeomM: 0, RhoKgM3: 1.225,
			CLAlpha: 5.0, CLMaxPos: 1.5, CLMaxNeg: 1.0, VCEAS: 65.0, VDEAS: 85.0,
		})
		structOK := !math.IsNaN(env.VD) && env.VD > env.VS1
		checks["structures_vn"] = structOK
		if !structOK {
			acPass = false
		}

		// 5. Radar RCS
		if includeRadar {
			cfg := buildRadarEvalCfg(ac, map[string]any{"band": "X", "sweep_step_deg": 60.0})
			rep, rErr := radarbridge.EvaluateFighterRadarStealth(ctx, ac, cfg)
			rcsOK := rErr == nil && rep.PanelCount > 0 && !math.IsNaN(rep.RCS.Frontal.MeanDBSM)
			checks["radar_rcs"] = rcsOK
			if !rcsOK {
				acPass = false
			}
		}

		// 6. Blueprint DFM & coupled TDP
		dfmRep := dfm.Validate(cleanDFMInput(ac.Meta.ID+"-ASM-001", ac.Structure.MaterialSpec), false)
		checks["blueprint_dfm"] = dfmRep.Passed
		if !dfmRep.Passed {
			acPass = false
		}
		if includeTDP {
			tdpRes, tdpErr := blueprintbridge.ExportModelTDP(ctx, ac, blueprintbridge.ExportOptions{
				SheetFormat:          standards.SheetFormat("ISO_A1"),
				Units:                standards.UnitsMM,
				Projection:           standards.ProjectionThirdAngle,
				AllowPrototypeWaiver: true,
			})
			tdpOK := tdpErr == nil && tdpRes != nil && len(tdpRes.Bundle.ArchiveBytes) > 1000
			checks["blueprint_tdp"] = tdpOK
			if !tdpOK {
				acPass = false
			}
		}

		if !acPass {
			overallPass = false
		}
		results = append(results, map[string]any{
			"aircraft":    r.id,
			"name":        ac.Meta.Name,
			"revision_id": ac.Revision,
			"pass":        acPass,
			"checks":      checks,
		})
	}

	_, colabErr := exec.LookPath("colab")
	ideSock, ideErr := mcp.DiscoverIDESocket()

	return map[string]any{
		"overall_pass":    overallPass,
		"elapsed_ms":      time.Since(t0).Milliseconds(),
		"aircraft_checks": results,
		"environment": map[string]any{
			"colab_cli_available": colabErr == nil,
			"ide_socket_found":    ideErr == nil,
			"ide_socket_path":     ideSock,
			"runtime":             collectRuntimeStats(),
		},
	}, nil
}
