package ipc

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/panels"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
	"image"
	"math"
	"path/filepath"
	"strings"
	"time"
)

const (
	rpcErrHumanDisabled = -32010

	maxHumanBatchSteps    = 64
	maxHumanDragSteps     = 200
	maxHumanScreenshotDim = 2560
	maxHumanScreenshotPx  = 2560 * 1440

	stdGravityMPS2      = 9.80665
	jetAFuelLHV_MJPerKg = 43.15
	batterySpecKWhPerKg = 0.40
)

// HumanCameraSnapshot captures camera pose in human-readable degrees and meters.
type HumanCameraSnapshot struct {
	Distance float64     `json:"distance"`
	YawDeg   float64     `json:"yaw_deg"`
	PitchDeg float64     `json:"pitch_deg"`
	Target   math3d.Vec3 `json:"target"`
}

// HumanEnergiesTelemetry holds physical mechanical, specific, battery, and fuel energies.
type HumanEnergiesTelemetry struct {
	KineticEnergyMJ         float64 `json:"kinetic_energy_mj"`
	PotentialEnergyMJ       float64 `json:"potential_energy_mj"`
	TotalMechanicalEnergyMJ float64 `json:"total_mechanical_energy_mj"`
	SpecificEnergyM         float64 `json:"specific_energy_m"`
	SpecificExcessPowerMPS  float64 `json:"specific_excess_power_mps"`
	BatteryEnergyKWh        float64 `json:"battery_energy_kwh"`
	FuelEnergyMJ            float64 `json:"fuel_energy_mj"`
}

// HumanPhysicsTelemetry holds coupled mass, aero, stealth, propulsion, and hardware metrics.
type HumanPhysicsTelemetry struct {
	MassKg           float64 `json:"mass_kg"`
	CGXM             float64 `json:"cg_x_m"`
	StaticMarginPct  float64 `json:"static_margin_pct"`
	LiftToDrag       float64 `json:"lift_to_drag"`
	CL               float64 `json:"cl"`
	CD               float64 `json:"cd"`
	FrontalRCSDBSM   float64 `json:"frontal_rcs_dbsm"`
	ThrustKN         float64 `json:"thrust_kn"`
	TWRatio          float64 `json:"tw_ratio"`
	PowerMarginKW    float64 `json:"power_margin_kw"`
	ThermalMarginKW  float64 `json:"thermal_margin_kw"`
	PackagingClashes int     `json:"packaging_clashes"`
	DFMBlockers      int     `json:"dfm_blockers"`
}

// HumanScreenshotInfo describes a saved post-action viewport PNG and its non-blank check.
type HumanScreenshotInfo struct {
	Step           string  `json:"step,omitempty"`
	Path           string  `json:"path"`
	Width          int     `json:"width"`
	Height         int     `json:"height"`
	PNGBytes       int     `json:"png_bytes"`
	NonBlank       bool    `json:"non_blank"`
	PixelStdDev    float64 `json:"pixel_stddev"`
	DistinctColors int     `json:"distinct_colors"`
}

// HumanActionResult records the outcome of a single injected human action.
type HumanActionResult struct {
	Action    string         `json:"action"`
	LatencyMs float64        `json:"latency_ms"`
	Details   map[string]any `json:"details,omitempty"`
}

// HumanTelemetryReport is returned by ide.human_interact with full viewport,
// camera, selection, renderer, energy, and physics telemetry.
type HumanTelemetryReport struct {
	Before               HumanCameraSnapshot    `json:"before"`
	After                HumanCameraSnapshot    `json:"after"`
	ViewportWidth        int                    `json:"viewport_width"`
	ViewportHeight       int                    `json:"viewport_height"`
	SelectedIDs          []string               `json:"selected_ids"`
	SelectedComp         uint32                 `json:"selected_comp"`
	ComponentCount       int                    `json:"component_count"`
	ActiveTab            string                 `json:"active_tab"`
	Shading              string                 `json:"shading"`
	XRay                 bool                   `json:"xray"`
	RendererBackend      string                 `json:"renderer_backend"`
	FrameTimeMs          float64                `json:"frame_time_ms"`
	ActionLatencyMs      float64                `json:"action_latency_ms"`
	ScreenBBoxes         []panels.ScreenBBox    `json:"screen_bboxes,omitempty"`
	Warnings             []string               `json:"warnings,omitempty"`
	Energies             HumanEnergiesTelemetry `json:"energies"`
	Physics              HumanPhysicsTelemetry  `json:"physics"`
	BuildabilityStatus   string                 `json:"buildability_status"`
	BuildabilityBlockers int                    `json:"buildability_blockers"`
	Screenshot           *HumanScreenshotInfo   `json:"screenshot,omitempty"`
	ActionResults        []HumanActionResult    `json:"action_results"`
}

// UsabilityAuditCheck is one PASS/FAIL row in ide.human_usability_audit.
type UsabilityAuditCheck struct {
	Name       string         `json:"name"`
	Status     string         `json:"status"` // "PASS" or "FAIL"
	Summary    string         `json:"summary"`
	Measured   map[string]any `json:"measured"`
	Thresholds map[string]any `json:"thresholds"`
}

// HumanUsabilityAuditReport is returned by ide.human_usability_audit.
type HumanUsabilityAuditReport struct {
	OverallPass     bool                   `json:"overall_pass"`
	PassedChecks    int                    `json:"passed_checks"`
	TotalChecks     int                    `json:"total_checks"`
	ActiveRefID     string                 `json:"active_ref_id"`
	RendererBackend string                 `json:"renderer_backend"`
	FrameTimeMs     float64                `json:"frame_time_ms"`
	TotalElapsedMs  float64                `json:"total_elapsed_ms"`
	Checks          []UsabilityAuditCheck  `json:"checks"`
	Energies        HumanEnergiesTelemetry `json:"energies"`
	Telemetry       HumanPhysicsTelemetry  `json:"telemetry"`
	Screenshots     []HumanScreenshotInfo  `json:"screenshots"`
}

type humanActionSpec struct {
	Action     string  `json:"action"`
	X          float64 `json:"x"`
	Y          float64 `json:"y"`
	X0         float64 `json:"x0"`
	Y0         float64 `json:"y0"`
	X1         float64 `json:"x1"`
	Y1         float64 `json:"y1"`
	Steps      int     `json:"steps"`
	Normalized *bool   `json:"normalized,omitempty"`
	ScrollY    float64 `json:"scroll_y"`
	Axis       string  `json:"axis"`
	DxPx       float64 `json:"dx_px"`
	DyPx       float64 `json:"dy_px"`
	Shift      bool    `json:"shift"`
	Key        string  `json:"key"`
	Tab        string  `json:"tab"`
	Shading    string  `json:"shading"`
	Ref        string  `json:"ref"`
}

type humanInteractParams struct {
	humanActionSpec
	Actions           []humanActionSpec `json:"actions,omitempty"`
	CaptureScreenshot bool              `json:"capture_screenshot,omitempty"`
	ScreenshotPath    string            `json:"screenshot_path,omitempty"`
	Width             int               `json:"width,omitempty"`
	Height            int               `json:"height,omitempty"`
}

type humanAuditParams struct {
	OutputDir string `json:"output_dir,omitempty"`
	Width     int    `json:"width,omitempty"`
	Height    int    `json:"height,omitempty"`
	Ref       string `json:"ref,omitempty"`
}

func (s *Server) handleHumanInteract(req RPCRequest) RPCResponse {
	resp := RPCResponse{JSONRPC: "2.0", ID: req.ID}
	if !s.ctrl.AllowHumanMCP() {
		resp.Error = &RPCError{
			Code:    rpcErrHumanDisabled,
			Message: "human-interaction MCP input injection is disabled on this Aperture IDE instance; launch Aperture with --allow-human-mcp to opt in",
		}
		return resp
	}

	var p humanInteractParams
	if len(req.Params) > 0 {
		if err := json.Unmarshal(req.Params, &p); err != nil {
			resp.Error = &RPCError{Code: -32602, Message: "invalid ide.human_interact params: " + err.Error()}
			return resp
		}
	}

	actions := p.Actions
	if len(actions) == 0 && strings.TrimSpace(p.Action) != "" {
		actions = []humanActionSpec{p.humanActionSpec}
	}
	if len(actions) == 0 {
		resp.Error = &RPCError{Code: -32602, Message: "ide.human_interact requires action or non-empty actions array"}
		return resp
	}
	if len(actions) > maxHumanBatchSteps {
		resp.Error = &RPCError{
			Code:    -32602,
			Message: fmt.Sprintf("too many batch actions (%d > max %d)", len(actions), maxHumanBatchSteps),
		}
		return resp
	}

	for i, act := range actions {
		if err := validateHumanAction(act); err != nil {
			resp.Error = &RPCError{Code: -32602, Message: fmt.Sprintf("action[%d]: %v", i, err)}
			return resp
		}
	}

	vp := s.ensureViewport()
	physW, physH, dimWarn, err := s.resolveHumanViewportDims(p.Width, p.Height, vp)
	if err != nil {
		resp.Error = &RPCError{Code: -32602, Message: err.Error()}
		return resp
	}
	warnings := []string{}
	if dimWarn != "" {
		warnings = append(warnings, dimWarn)
	}

	var shotPath string
	if p.CaptureScreenshot {
		shotPath, err = sanitizeScreenshotPath(p.ScreenshotPath, "interact")
		if err != nil {
			resp.Error = &RPCError{Code: -32602, Message: err.Error()}
			return resp
		}
	}

	camBefore := s.snapshotCamera()
	tStart := time.Now()
	results := make([]HumanActionResult, 0, len(actions))
	geomMutated := false

	for _, act := range actions {
		res, mutated, actWarn, err := s.executeHumanAction(vp, act, physW, physH)
		if err != nil {
			resp.Error = &RPCError{Code: -32602, Message: err.Error()}
			return resp
		}
		results = append(results, res)
		if actWarn != "" {
			warnings = append(warnings, actWarn)
		}
		if mutated {
			geomMutated = true
		}
	}
	actionLatencyMs := float64(time.Since(tStart).Microseconds()) / 1000.0

	if geomMutated {
		s.ipcMu.Lock()
		s.ctrl.RefreshLivePhysics(context.Background())
		s.ipcMu.Unlock()
	}

	// Render updated frame and optionally persist PNG outside any IPC mutex.
	img, frameMs, backend := s.renderViewportFrame(vp, physW, physH)
	var shotInfo *HumanScreenshotInfo
	if p.CaptureScreenshot {
		info, err := saveAndAnalyzePNG(img, shotPath, "post_action")
		if err != nil {
			resp.Error = &RPCError{Code: -32001, Message: "save screenshot: " + err.Error()}
			return resp
		}
		shotInfo = &info
	}

	report := s.buildTelemetryReport(
		vp,
		physW,
		physH,
		camBefore,
		backend,
		frameMs,
		actionLatencyMs,
		results,
		warnings,
		shotInfo,
	)
	resp.Result = report
	return resp
}

func (s *Server) handleHumanUsabilityAudit(req RPCRequest) RPCResponse {
	resp := RPCResponse{JSONRPC: "2.0", ID: req.ID}
	if !s.ctrl.AllowHumanMCP() {
		resp.Error = &RPCError{
			Code:    rpcErrHumanDisabled,
			Message: "human-interaction MCP usability audit is disabled on this Aperture IDE instance; launch Aperture with --allow-human-mcp to opt in",
		}
		return resp
	}

	var p humanAuditParams
	if len(req.Params) > 0 {
		if err := json.Unmarshal(req.Params, &p); err != nil {
			resp.Error = &RPCError{Code: -32602, Message: "invalid ide.human_usability_audit params: " + err.Error()}
			return resp
		}
	}

	outDir, err := sanitizeOutputDir(p.OutputDir)
	if err != nil {
		resp.Error = &RPCError{Code: -32602, Message: err.Error()}
		return resp
	}

	vp := s.ensureViewport()
	physW, physH, _, err := s.resolveHumanViewportDims(p.Width, p.Height, vp)
	if err != nil {
		resp.Error = &RPCError{Code: -32602, Message: err.Error()}
		return resp
	}

	if strings.TrimSpace(p.Ref) != "" {
		s.ipcMu.Lock()
		loadErr := s.ctrl.LoadReferenceAircraft(strings.ToLower(strings.TrimSpace(p.Ref)))
		s.ipcMu.Unlock()
		if loadErr != nil {
			resp.Error = &RPCError{Code: -32002, Message: "load reference aircraft: " + loadErr.Error()}
			return resp
		}
	}

	auditStart := time.Now()
	screenshots := make([]HumanScreenshotInfo, 0, 4)
	screenshotErrors := []string{}
	recordScreenshot := func(img *image.RGBA, path, step string) {
		info, saveErr := saveAndAnalyzePNG(img, path, step)
		if saveErr != nil {
			screenshotErrors = append(screenshotErrors, fmt.Sprintf("%s: %v", step, saveErr))
			return
		}
		screenshots = append(screenshots, info)
	}
	checks := make([]UsabilityAuditCheck, 0, 7)

	// Start in clean 3D Model view with Matte shading and fitted camera.
	s.ipcMu.Lock()
	s.ctrl.SetWorkspace(app.WorkspaceModel)
	s.ctrl.SetActiveDocTab(0)
	s.ctrl.ShowRCSOverlay = false
	s.ctrl.Shading = swrast.ShadingMatte
	s.ctrl.ActiveGizmoAxis = -1
	s.ctrl.SetSelection(0, "", true)
	s.fitCameraLocked()
	s.ipcMu.Unlock()

	img0, frameMs, backend := s.renderViewportFrame(vp, physW, physH)
	recordScreenshot(img0, filepath.Join(outDir, "01_initial.png"), "initial")

	// 1. Zoom check: scroll in & out -> monotonic proportional camera distance change.
	d0 := s.snapshotCamera().Distance
	s.ipcMu.Lock()
	rangeOK1 := vp.HumanScrollZoom(-240)
	s.ipcMu.Unlock()
	dIn := s.snapshotCamera().Distance
	s.ipcMu.Lock()
	rangeOK2 := vp.HumanScrollZoom(240)
	s.ipcMu.Unlock()
	dOut := s.snapshotCamera().Distance
	zoomPass := rangeOK1 && rangeOK2 && dIn < d0*0.99 && dOut > dIn*1.01 && isFinite(dIn) && isFinite(dOut)
	checks = append(checks, UsabilityAuditCheck{
		Name:    "zoom_scroll",
		Status:  passFail(zoomPass),
		Summary: fmt.Sprintf("d0=%.2fm -> zoom_in=%.2fm -> zoom_out=%.2fm (scroll_range_ok=%v)", d0, dIn, dOut, rangeOK1 && rangeOK2),
		Measured: map[string]any{
			"distance_initial_m": d0,
			"distance_in_m":      dIn,
			"distance_out_m":     dOut,
			"scroll_range_ok":    rangeOK1 && rangeOK2,
		},
		Thresholds: map[string]any{
			"monotonic_in_lt_initial": true,
			"monotonic_out_gt_in":     true,
		},
	})

	// 2. Orbit & Pan ergonomic feel check.
	camPreOrbit := s.snapshotCamera()
	s.ipcMu.Lock()
	vp.HumanOrbitDrag(float64(physW)*0.40, float64(physH)*0.50, float64(physW)*0.40+120, float64(physH)*0.50+40, 12)
	s.ipcMu.Unlock()
	camPostOrbit := s.snapshotCamera()
	dYaw := math.Abs(camPostOrbit.YawDeg - camPreOrbit.YawDeg)
	dPitch := math.Abs(camPostOrbit.PitchDeg - camPreOrbit.PitchDeg)

	s.ipcMu.Lock()
	vp.HumanPanDrag(float64(physW)*0.50, float64(physH)*0.50, float64(physW)*0.50+80, float64(physH)*0.50+30, 8, physH)
	s.ipcMu.Unlock()
	camPostPan := s.snapshotCamera()
	dTarget := camPostPan.Target.Sub(camPostOrbit.Target).Norm()

	orbitOK := dYaw > 5.0 && dYaw < 60.0 && dPitch > 1.0 && dPitch < 35.0
	panOK := dTarget > 0.05 && dTarget < 25.0
	checks = append(checks, UsabilityAuditCheck{
		Name:    "orbit_and_pan_feel",
		Status:  passFail(orbitOK && panOK),
		Summary: fmt.Sprintf("|dYaw|=%.1f deg, |dPitch|=%.1f deg, |dTarget|=%.2fm", dYaw, dPitch, dTarget),
		Measured: map[string]any{
			"delta_yaw_deg":   dYaw,
			"delta_pitch_deg": dPitch,
			"delta_target_m":  dTarget,
		},
		Thresholds: map[string]any{
			"delta_yaw_deg":   []float64{5.0, 60.0},
			"delta_pitch_deg": []float64{1.0, 35.0},
			"delta_target_m":  []float64{0.05, 25.0},
		},
	})

	// Re-fit camera before pick & gizmo test so the aircraft is framed cleanly.
	s.ipcMu.Lock()
	s.fitCameraLocked()
	s.ipcMu.Unlock()
	_, _, _ = s.renderViewportFrame(vp, physW, physH)

	// 3. Single-click pick & Gizmo drag ratio check (GPU pick outside ipcMu).
	pickX, pickY, targetComp := s.findPickablePixel(vp, physW, physH)
	pickedComp := vp.PickAtPixel(pickX, pickY)
	s.ipcMu.Lock()
	_, _ = vp.ApplyPickSelection(pickedComp)
	s.ipcMu.Unlock()
	imgGizmo, _, _ := s.renderViewportFrame(vp, physW, physH)
	recordScreenshot(imgGizmo, filepath.Join(outDir, "02_gizmo_selected.png"), "gizmo_selected")

	camForGizmo := s.snapshotCamera()
	s.ipcMu.Lock()
	deltaM, worldDispM, gizmoScaleM := vp.HumanGizmoDrag(0, 40.0, 0.0, physW, physH, false)
	// Undo the gizmo drag so geometry remains clean for subsequent checks.
	_ = s.ctrl.Undo()
	s.ipcMu.Unlock()
	scaleRatio := 0.0
	if camForGizmo.Distance > 1e-6 {
		scaleRatio = gizmoScaleM / camForGizmo.Distance
	}
	gizmoPass := pickedComp > 0 && worldDispM > 0.02 && worldDispM < 5.0 && scaleRatio >= 0.03 && scaleRatio <= 0.45
	checks = append(checks, UsabilityAuditCheck{
		Name:    "pick_and_gizmo_drag",
		Status:  passFail(gizmoPass),
		Summary: fmt.Sprintf("pick(%d,%d)->comp=%d (target=%d), drag 40px->disp=%.3fm (delta=%.3fm), scale/dist=%.3f", pickX, pickY, pickedComp, targetComp, worldDispM, deltaM, scaleRatio),
		Measured: map[string]any{
			"pick_x_px":         pickX,
			"pick_y_px":         pickY,
			"picked_comp":       pickedComp,
			"gizmo_delta_m":     deltaM,
			"world_disp_m":      worldDispM,
			"gizmo_scale_m":     gizmoScaleM,
			"gizmo_scale_ratio": scaleRatio,
		},
		Thresholds: map[string]any{
			"picked_comp_gt":    0,
			"world_disp_m":      []float64{0.02, 5.0},
			"gizmo_scale_ratio": []float64{0.03, 0.45},
		},
	})

	// 4. Marquee box selection check (< 200ms, GPU PickRect outside ipcMu).
	s.ipcMu.Lock()
	s.ctrl.SetSelection(0, "", true)
	camMarquee := s.ctrl.Camera
	s.ipcMu.Unlock()
	_, _, _ = s.renderViewportFrame(vp, physW, physH)

	marqueeComp, marqueeHW, marqueeMs := vp.PickMarquee(
		float32(physW)*0.15,
		float32(physH)*0.15,
		float32(physW)*0.85,
		float32(physH)*0.85,
		physW,
		physH,
		camMarquee,
	)
	s.ipcMu.Lock()
	marqueeOK := vp.ApplyMarqueeSelection(marqueeComp, marqueeHW)
	s.ipcMu.Unlock()
	marqueePass := marqueeOK && (marqueeComp > 0 || marqueeHW != "") && marqueeMs < 200.0
	checks = append(checks, UsabilityAuditCheck{
		Name:    "marquee_box_select",
		Status:  passFail(marqueePass),
		Summary: fmt.Sprintf("selected=%v comp=%d hw=%q latency=%.2fms", marqueeOK, marqueeComp, marqueeHW, marqueeMs),
		Measured: map[string]any{
			"selected":   marqueeOK,
			"comp_id":    marqueeComp,
			"hw_id":      marqueeHW,
			"latency_ms": marqueeMs,
		},
		Thresholds: map[string]any{
			"selected":       true,
			"max_latency_ms": 200.0,
		},
	})

	// 5. Delete + Undo round-trip check (with mass & energies update verification).
	s.ipcMu.Lock()
	s.ctrl.RefreshLivePhysics(context.Background())
	s.ipcMu.Unlock()
	compBefore := s.componentCount()
	enBefore, physBefore := s.computeEnergiesAndPhysics()

	// Ensure a deletable wing (or first component) is selected.
	s.ipcMu.Lock()
	curSnap := s.ctrl.Store.Snapshot()
	if len(curSnap.Geometry.Wings) > 0 {
		s.ctrl.SetSelection(uint32(len(curSnap.Geometry.Fuselages)+len(curSnap.Geometry.Wings)), "", false)
	} else if len(curSnap.Geometry.Fuselages) > 0 {
		s.ctrl.SetSelection(1, "", false)
	}
	s.ipcMu.Unlock()

	_, _, _, _ = s.executeHumanAction(vp, humanActionSpec{Action: "key", Key: "Delete"}, physW, physH)
	s.ipcMu.Lock()
	s.ctrl.RefreshLivePhysics(context.Background())
	s.ipcMu.Unlock()
	compAfterDel := s.componentCount()
	enAfterDel, physAfterDel := s.computeEnergiesAndPhysics()

	_, _, _, _ = s.executeHumanAction(vp, humanActionSpec{Action: "key", Key: "Ctrl+Z"}, physW, physH)
	s.ipcMu.Lock()
	s.ctrl.RefreshLivePhysics(context.Background())
	s.ipcMu.Unlock()
	compAfterUndo := s.componentCount()
	enAfterUndo, physAfterUndo := s.computeEnergiesAndPhysics()

	delCountOK := compBefore > 0 && compAfterDel == compBefore-1 && compAfterUndo == compBefore
	massRestoredOK := math.Abs(physAfterUndo.MassKg-physBefore.MassKg) < 1e-3 && isFinite(physAfterDel.MassKg)
	energyRestoredOK := math.Abs(enAfterUndo.TotalMechanicalEnergyMJ-enBefore.TotalMechanicalEnergyMJ) < 1e-3 && isFinite(enAfterDel.TotalMechanicalEnergyMJ)
	deleteUndoPass := delCountOK && massRestoredOK && energyRestoredOK
	checks = append(checks, UsabilityAuditCheck{
		Name:    "delete_undo_roundtrip",
		Status:  passFail(deleteUndoPass),
		Summary: fmt.Sprintf("comps %d->%d->%d, mass %.1f->%.1f->%.1f kg, Etot %.2f->%.2f->%.2f MJ", compBefore, compAfterDel, compAfterUndo, physBefore.MassKg, physAfterDel.MassKg, physAfterUndo.MassKg, enBefore.TotalMechanicalEnergyMJ, enAfterDel.TotalMechanicalEnergyMJ, enAfterUndo.TotalMechanicalEnergyMJ),
		Measured: map[string]any{
			"components_before":  compBefore,
			"components_deleted": compAfterDel,
			"components_undone":  compAfterUndo,
			"mass_before_kg":     physBefore.MassKg,
			"mass_deleted_kg":    physAfterDel.MassKg,
			"mass_undone_kg":     physAfterUndo.MassKg,
			"energy_before_mj":   enBefore.TotalMechanicalEnergyMJ,
			"energy_deleted_mj":  enAfterDel.TotalMechanicalEnergyMJ,
			"energy_undone_mj":   enAfterUndo.TotalMechanicalEnergyMJ,
		},
		Thresholds: map[string]any{
			"decrement_by":        1,
			"restore_exact_count": true,
			"mass_restore_tol_kg": 1e-3,
		},
	})

	// 6. Shortcuts & X-Ray check (X -> X-Ray, F -> Fit, Esc -> ClearSelection).
	s.ipcMu.Lock()
	s.ctrl.SetSelection(1, "", false)
	s.ctrl.Shading = swrast.ShadingMatte
	s.ipcMu.Unlock()

	_, _, _, _ = s.executeHumanAction(vp, humanActionSpec{Action: "key", Key: "X"}, physW, physH)
	s.ipcMu.Lock()
	xrayEnabled := s.ctrl.Shading == swrast.ShadingXRay
	s.ipcMu.Unlock()
	imgXRay, _, _ := s.renderViewportFrame(vp, physW, physH)
	recordScreenshot(imgXRay, filepath.Join(outDir, "03_xray.png"), "xray")
	_, _, _, _ = s.executeHumanAction(vp, humanActionSpec{Action: "key", Key: "X"}, physW, physH)
	s.ipcMu.Lock()
	xrayRestored := s.ctrl.Shading == swrast.ShadingMatte
	s.ipcMu.Unlock()
	_, _, _, _ = s.executeHumanAction(vp, humanActionSpec{Action: "key", Key: "F"}, physW, physH)
	camFit := s.snapshotCamera()
	_, _, _, _ = s.executeHumanAction(vp, humanActionSpec{Action: "key", Key: "Esc"}, physW, physH)
	s.ipcMu.Lock()
	selCompEsc, selHWEsc := s.ctrl.GetSelection()
	escCleared := selCompEsc == 0 && selHWEsc == ""
	s.ipcMu.Unlock()

	shortcutsPass := xrayEnabled && xrayRestored && escCleared && camFit.Distance > 0.5 && isFinite(camFit.Distance)
	checks = append(checks, UsabilityAuditCheck{
		Name:    "shortcuts_and_xray",
		Status:  passFail(shortcutsPass),
		Summary: fmt.Sprintf("X-Ray=%v->restored=%v, Fit dist=%.2fm, Esc cleared=%v", xrayEnabled, xrayRestored, camFit.Distance, escCleared),
		Measured: map[string]any{
			"xray_toggled_on": xrayEnabled,
			"xray_restored":   xrayRestored,
			"fit_distance_m":  camFit.Distance,
			"esc_cleared":     escCleared,
		},
		Thresholds: map[string]any{
			"xray_toggled_on": true,
			"xray_restored":   true,
			"esc_cleared":     true,
		},
	})

	// Final screenshot + Visual & Energy sanity check.
	imgFinal, finalFrameMs, finalBackend := s.renderViewportFrame(vp, physW, physH)
	if finalBackend != "" {
		backend = finalBackend
	}
	if finalFrameMs > 0 {
		frameMs = finalFrameMs
	}
	recordScreenshot(imgFinal, filepath.Join(outDir, "04_final.png"), "final")

	energies, physics := s.computeEnergiesAndPhysics()
	allNonBlank := len(screenshots) >= 4 && len(screenshotErrors) == 0
	minStdDev := math.Inf(1)
	for _, sc := range screenshots {
		if !sc.NonBlank || sc.PixelStdDev <= 2.0 {
			allNonBlank = false
		}
		if sc.PixelStdDev < minStdDev {
			minStdDev = sc.PixelStdDev
		}
	}
	if math.IsInf(minStdDev, 1) {
		minStdDev = 0
	}
	energiesFinite := allFinite(
		energies.KineticEnergyMJ,
		energies.PotentialEnergyMJ,
		energies.TotalMechanicalEnergyMJ,
		energies.SpecificEnergyM,
		energies.SpecificExcessPowerMPS,
		energies.BatteryEnergyKWh,
		energies.FuelEnergyMJ,
	)
	physicsFinite := allFinite(
		physics.MassKg,
		physics.CGXM,
		physics.StaticMarginPct,
		physics.LiftToDrag,
		physics.CL,
		physics.CD,
		physics.FrontalRCSDBSM,
		physics.ThrustKN,
		physics.TWRatio,
		physics.PowerMarginKW,
		physics.ThermalMarginKW,
	)
	physSensible := physics.MassKg > 0 && energies.KineticEnergyMJ >= 0 && energies.TotalMechanicalEnergyMJ >= 0
	visualEnergyPass := allNonBlank && energiesFinite && physicsFinite && physSensible
	visSummary := fmt.Sprintf("screenshots=%d non_blank=%v min_stddev=%.2f, mass=%.1fkg, Ek=%.2fMJ, Etot=%.2fMJ, He=%.0fm, Ps=%.1fm/s, fuel=%.1fMJ", len(screenshots), allNonBlank, minStdDev, physics.MassKg, energies.KineticEnergyMJ, energies.TotalMechanicalEnergyMJ, energies.SpecificEnergyM, energies.SpecificExcessPowerMPS, energies.FuelEnergyMJ)
	if len(screenshotErrors) > 0 {
		visSummary += " errors=[" + strings.Join(screenshotErrors, "; ") + "]"
	}
	checks = append(checks, UsabilityAuditCheck{
		Name:    "visual_and_energy_sanity",
		Status:  passFail(visualEnergyPass),
		Summary: visSummary,
		Measured: map[string]any{
			"screenshot_count":  len(screenshots),
			"screenshot_errors": screenshotErrors,
			"all_non_blank":     allNonBlank,
			"min_pixel_stddev":  minStdDev,
			"energies_finite":   energiesFinite,
			"physics_finite":    physicsFinite,
			"mass_kg":           physics.MassKg,
		},
		Thresholds: map[string]any{
			"min_screenshots":  4,
			"min_pixel_stddev": 2.0,
			"all_finite":       true,
		},
	})

	passed := 0
	for _, c := range checks {
		if c.Status == "PASS" {
			passed++
		}
	}
	s.ipcMu.Lock()
	activeRefID := s.ctrl.ActiveRefID
	s.ipcMu.Unlock()

	report := HumanUsabilityAuditReport{
		OverallPass:     passed == len(checks),
		PassedChecks:    passed,
		TotalChecks:     len(checks),
		ActiveRefID:     activeRefID,
		RendererBackend: backend,
		FrameTimeMs:     frameMs,
		TotalElapsedMs:  float64(time.Since(auditStart).Microseconds()) / 1000.0,
		Checks:          checks,
		Energies:        energies,
		Telemetry:       physics,
		Screenshots:     screenshots,
	}
	resp.Result = report
	return resp
}
