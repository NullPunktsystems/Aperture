package ipc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/panels"
	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/render"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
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
	Before          HumanCameraSnapshot    `json:"before"`
	After           HumanCameraSnapshot    `json:"after"`
	ViewportWidth   int                    `json:"viewport_width"`
	ViewportHeight  int                    `json:"viewport_height"`
	SelectedIDs     []string               `json:"selected_ids"`
	SelectedComp    uint32                 `json:"selected_comp"`
	ComponentCount  int                    `json:"component_count"`
	ActiveTab       string                 `json:"active_tab"`
	Shading         string                 `json:"shading"`
	XRay            bool                   `json:"xray"`
	RendererBackend string                 `json:"renderer_backend"`
	FrameTimeMs     float64                `json:"frame_time_ms"`
	ActionLatencyMs float64                `json:"action_latency_ms"`
	ScreenBBoxes    []panels.ScreenBBox    `json:"screen_bboxes,omitempty"`
	Warnings        []string               `json:"warnings,omitempty"`
	Energies             HumanEnergiesTelemetry `json:"energies"`
	Physics              HumanPhysicsTelemetry  `json:"physics"`
	BuildabilityStatus   string                 `json:"buildability_status"`
	BuildabilityBlockers int                    `json:"buildability_blockers"`
	Screenshot           *HumanScreenshotInfo   `json:"screenshot,omitempty"`
	ActionResults   []HumanActionResult    `json:"action_results"`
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

func (s *Server) executeHumanAction(
	vp *panels.ViewportPanel,
	act humanActionSpec,
	physW, physH int,
) (HumanActionResult, bool, string, error) {
	t0 := time.Now()
	kind := strings.ToLower(strings.TrimSpace(act.Action))
	details := map[string]any{}
	geomMutated := false
	var warn string

	switch kind {
	case "click":
		px, py := resolvePixelCoord(act.X, act.Y, act.Normalized, physW, physH)
		_, _, _ = s.renderViewportFrame(vp, physW, physH)
		compID := vp.PickAtPixel(px, py)
		s.ipcMu.Lock()
		isGizmo, axis := vp.ApplyPickSelection(compID)
		s.multiSelectedIDs = nil
		s.ipcMu.Unlock()
		details["x_px"] = px
		details["y_px"] = py
		details["comp_id"] = compID
		details["is_gizmo"] = isGizmo
		details["gizmo_axis"] = axis

	case "orbit_drag":
		x0, y0 := resolveFloatCoord(act.X0, act.Y0, act.Normalized, physW, physH)
		x1, y1 := resolveFloatCoord(act.X1, act.Y1, act.Normalized, physW, physH)
		steps := clampDragSteps(act.Steps)
		s.ipcMu.Lock()
		vp.HumanOrbitDrag(x0, y0, x1, y1, steps)
		s.ipcMu.Unlock()
		details["steps"] = steps
		details["dx_px"] = x1 - x0
		details["dy_px"] = y1 - y0

	case "pan_drag":
		x0, y0 := resolveFloatCoord(act.X0, act.Y0, act.Normalized, physW, physH)
		x1, y1 := resolveFloatCoord(act.X1, act.Y1, act.Normalized, physW, physH)
		steps := clampDragSteps(act.Steps)
		s.ipcMu.Lock()
		vp.HumanPanDrag(x0, y0, x1, y1, steps, physH)
		s.ipcMu.Unlock()
		details["steps"] = steps
		details["dx_px"] = x1 - x0
		details["dy_px"] = y1 - y0

	case "scroll_zoom":
		s.ipcMu.Lock()
		rangeOK := vp.HumanScrollZoom(float32(act.ScrollY))
		s.ipcMu.Unlock()
		details["scroll_y"] = act.ScrollY
		details["scroll_range_ok"] = rangeOK

	case "marquee_select":
		x0, y0 := resolveFloatCoord(act.X0, act.Y0, act.Normalized, physW, physH)
		x1, y1 := resolveFloatCoord(act.X1, act.Y1, act.Normalized, physW, physH)
		_, _, _ = s.renderViewportFrame(vp, physW, physH)
		s.ipcMu.Lock()
		cam := s.ctrl.Camera
		s.ipcMu.Unlock()
		compIDs, hwIDs, ms := vp.PickMarqueeMulti(float32(x0), float32(y0), float32(x1), float32(y1), physW, physH, cam)
		var primaryComp uint32
		var primaryHW string
		if len(compIDs) > 0 {
			primaryComp = compIDs[0]
		} else if len(hwIDs) > 0 {
			primaryHW = hwIDs[0]
		}
		resolvedIDs := s.resolveSelectionIDs(compIDs, hwIDs)
		s.ipcMu.Lock()
		sel := vp.ApplyMarqueeSelection(primaryComp, primaryHW)
		s.multiSelectedIDs = resolvedIDs
		s.ipcMu.Unlock()
		details["selected"] = sel
		details["comp_id"] = primaryComp
		details["hw_id"] = primaryHW
		details["selected_comps"] = compIDs
		details["selected_ids"] = resolvedIDs
		details["selected_count"] = len(resolvedIDs)
		details["pick_rect_ms"] = ms

	case "gizmo_drag":
		axis, err := parseGizmoAxis(act.Axis)
		if err != nil {
			return HumanActionResult{}, false, "", err
		}
		s.ipcMu.Lock()
		selComp, selHW := s.ctrl.GetSelection()
		noSelection := selComp == 0 && selHW == ""
		deltaM, worldDispM, scaleM := vp.HumanGizmoDrag(axis, act.DxPx, act.DyPx, physW, physH, act.Shift)
		s.ipcMu.Unlock()
		if noSelection {
			warn = "gizmo_drag called with empty selection; select a component first via click or marquee_select"
			details["warning"] = warn
		}
		geomMutated = deltaM != 0
		details["axis"] = strings.ToUpper(strings.TrimSpace(act.Axis))
		details["dx_px"] = act.DxPx
		details["dy_px"] = act.DyPx
		details["shift"] = act.Shift
		details["delta_m"] = deltaM
		details["world_disp_m"] = worldDispM
		details["gizmo_scale_m"] = scaleM

	case "key":
		mut, err := s.executeHumanKey(act.Key, details)
		if err != nil {
			return HumanActionResult{}, false, "", err
		}
		geomMutated = mut

	case "switch_tab":
		s.ipcMu.Lock()
		applyDocTab(s.ctrl, act.Tab)
		modeKey := s.ctrl.Mode.Key()
		s.ipcMu.Unlock()
		details["tab"] = act.Tab
		details["mode"] = modeKey

	case "set_shading":
		s.ipcMu.Lock()
		applyShading(s.ctrl, act.Shading)
		shadeName := shadingName(s.ctrl.Shading, s.ctrl.ShowRCSOverlay)
		s.ipcMu.Unlock()
		details["shading"] = shadeName

	case "set_ref":
		s.ipcMu.Lock()
		loadErr := s.ctrl.LoadReferenceAircraft(strings.ToLower(strings.TrimSpace(act.Ref)))
		var activeRef string
		if loadErr == nil {
			s.multiSelectedIDs = nil
			activeRef = s.ctrl.ActiveRefID
		}
		s.ipcMu.Unlock()
		if loadErr != nil {
			return HumanActionResult{}, false, "", fmt.Errorf("set_ref %q: %w", act.Ref, loadErr)
		}
		details["ref"] = activeRef

	default:
		return HumanActionResult{}, false, "", fmt.Errorf("unsupported human action %q", act.Action)
	}

	return HumanActionResult{
		Action:    kind,
		LatencyMs: float64(time.Since(t0).Microseconds()) / 1000.0,
		Details:   details,
	}, geomMutated, warn, nil
}

func (s *Server) executeHumanKey(rawKey string, details map[string]any) (bool, error) {
	k := strings.ToLower(strings.TrimSpace(rawKey))
	details["key"] = rawKey

	s.ipcMu.Lock()
	defer s.ipcMu.Unlock()

	switch k {
	case "delete", "backspace":
		if _, hwID := s.ctrl.GetSelection(); hwID != "" {
			removed := s.ctrl.RemoveHardware(hwID)
			if removed {
				s.ctrl.SetSelection(0, "", false)
			}
			details["deleted_hardware"] = removed
			return removed, nil
		}
		deleted := s.ctrl.DeleteSelectedComponent()
		details["deleted_component"] = deleted
		return deleted, nil

	case "ctrl+z":
		err := s.ctrl.Undo()
		details["undone"] = err == nil
		return err == nil, nil

	case "ctrl+y":
		err := s.ctrl.Redo()
		details["redone"] = err == nil
		return err == nil, nil

	case "esc", "escape":
		s.ctrl.ActiveGizmoAxis = -1
		s.multiSelectedIDs = nil
		s.ctrl.SetSelection(0, "", true)
		details["cleared_selection"] = true
		return false, nil

	case "f":
		s.fitCameraLocked()
		details["fitted"] = true
		return false, nil

	case "x":
		if s.ctrl.Shading == swrast.ShadingXRay {
			s.ctrl.ShowRCSOverlay = false
			s.ctrl.Shading = swrast.ShadingMatte
		} else {
			s.ctrl.ShowRCSOverlay = false
			s.ctrl.Shading = swrast.ShadingXRay
		}
		s.ctrl.RebuildScene()
		details["xray"] = s.ctrl.Shading == swrast.ShadingXRay
		return false, nil

	case "w":
		if s.ctrl.Shading == swrast.ShadingWireframeHLR {
			s.ctrl.ShowRCSOverlay = false
			s.ctrl.Shading = swrast.ShadingMatte
		} else {
			s.ctrl.ShowRCSOverlay = false
			s.ctrl.Shading = swrast.ShadingWireframeHLR
		}
		s.ctrl.RebuildScene()
		details["wireframe"] = s.ctrl.Shading == swrast.ShadingWireframeHLR
		return false, nil

	default:
		return false, fmt.Errorf("unsupported key %q (allowed: Delete, Backspace, Ctrl+Z, Ctrl+Y, Esc, F, X, W)", rawKey)
	}
}

func (s *Server) fitCameraLocked() {
	if sc := s.ctrl.Scene(); sc != nil && sc.Primary != nil {
		s.ctrl.Camera.FitBBox(sc.Primary.BBox)
		s.ctrl.MarkDirty(app.DirtyCamera)
	}
}

func (s *Server) findPickablePixel(vp *panels.ViewportPanel, physW, physH int) (int, int, uint32) {
	return vp.FindPickablePixel(physW, physH)
}

func (s *Server) renderViewportFrame(vp *panels.ViewportPanel, physW, physH int) (*image.RGBA, float64, string) {
	s.ipcMu.Lock()
	rp := panels.ViewportRenderParams{
		Width:       physW,
		Height:      physH,
		DarkTheme:   true,
		Camera:      s.ctrl.Camera,
		Shading:     s.ctrl.Shading,
		Colormap:    s.ctrl.Colormap,
		SliceActive: s.ctrl.SliceActive,
		SliceX:      s.ctrl.SliceX,
	}
	s.ipcMu.Unlock()
	return vp.RenderFrameWithParams(rp)
}

func (s *Server) buildTelemetryReport(
	vp *panels.ViewportPanel,
	physW, physH int,
	camBefore HumanCameraSnapshot,
	backend string,
	frameMs float64,
	actionLatencyMs float64,
	results []HumanActionResult,
	warnings []string,
	shot *HumanScreenshotInfo,
) HumanTelemetryReport {
	energies, physics := s.computeEnergiesAndPhysics()
	selectedIDs := s.selectedIDs()
	s.ipcMu.Lock()
	selComp, _ := s.ctrl.GetSelection()
	activeTab := s.ctrl.Mode.Key()
	shading := shadingName(s.ctrl.Shading, s.ctrl.ShowRCSOverlay)
	xray := s.ctrl.Shading == swrast.ShadingXRay
	cam := s.ctrl.Camera
	s.ipcMu.Unlock()
	bboxes := vp.ProjectComponentScreenBBoxes(physW, physH, cam)
	bRep := s.ctrl.BuildabilitySnapshot()
	return HumanTelemetryReport{
		Before:               camBefore,
		After:                s.snapshotCamera(),
		ViewportWidth:        physW,
		ViewportHeight:       physH,
		SelectedIDs:          selectedIDs,
		SelectedComp:         selComp,
		ComponentCount:       s.componentCount(),
		ActiveTab:            activeTab,
		Shading:              shading,
		XRay:                 xray,
		RendererBackend:      backend,
		FrameTimeMs:          frameMs,
		ActionLatencyMs:      actionLatencyMs,
		ScreenBBoxes:         bboxes,
		Warnings:             warnings,
		Energies:             energies,
		Physics:              physics,
		BuildabilityStatus:   string(bRep.Status),
		BuildabilityBlockers: bRep.BlockerCount,
		Screenshot:           shot,
		ActionResults:        results,
	}
}

func (s *Server) computeEnergiesAndPhysics() (HumanEnergiesTelemetry, HumanPhysicsTelemetry) {
	s.ipcMu.Lock()
	defer s.ipcMu.Unlock()

	cur := s.ctrl.Store.Snapshot()
	massKg := s.ctrl.LiveHWMass.TotalMassKg
	if massKg <= 0 || !isFinite(massKg) {
		massKg = s.ctrl.LiveMass.MassKg
	}
	if massKg <= 0 || !isFinite(massKg) {
		massKg = s.ctrl.LatestTelem.Mass
	}
	if massKg <= 0 || !isFinite(massKg) {
		massKg = 1000.0
	}

	cgX := s.ctrl.LiveHWMass.CG.X
	if !isFinite(cgX) || (cgX == 0 && s.ctrl.LiveMass.CGCAD.X != 0) {
		cgX = s.ctrl.LiveMass.CGCAD.X
	}

	altM := s.ctrl.LatestTelem.PosLLA[2]
	if !isFinite(altM) || altM < 0 {
		altM = math.Max(0, s.ctrl.PropAltM)
	}
	isa := (atmo.ISA1976{}).Sample(altM)

	vtas := s.ctrl.LatestTelem.Vtas
	if vtas <= 0 || !isFinite(vtas) {
		mach := s.ctrl.AeroMach
		if mach <= 0 || !isFinite(mach) {
			mach = 0.5
		}
		vtas = mach * isa.SpeedOfSound
	}

	aero := s.ctrl.LiveAero
	cl := aero.CruiseCL
	if !isFinite(cl) {
		cl = 0
	}
	cd := aero.CD0Total + aero.CruiseCDi + aero.CDWave
	if !isFinite(cd) || cd < 0 {
		cd = 0.02
	}
	ld := aero.LDMax
	if (!isFinite(ld) || ld <= 0) && cd > 1e-6 {
		ld = cl / cd
	}
	staticMarginPct := 0.0
	if math.Abs(aero.CLAlpha) > 1e-6 && isFinite(aero.CmAlpha) && isFinite(aero.CLAlpha) {
		staticMarginPct = (-aero.CmAlpha / aero.CLAlpha) * 100.0
	}

	thrustKN := s.ctrl.LiveProp.NetThrustKN
	if (!isFinite(thrustKN) || thrustKN <= 0) && s.ctrl.LatestTelem.Thrust > 0 {
		thrustKN = s.ctrl.LatestTelem.Thrust / 1000.0
	}
	if !isFinite(thrustKN) || thrustKN < 0 {
		thrustKN = 0
	}
	weightN := massKg * stdGravityMPS2
	twRatio := 0.0
	if weightN > 1e-3 {
		twRatio = (thrustKN * 1000.0) / weightN
	}

	sRef := math.Max(1.0, cur.Ref.SRef)
	dragN := 0.5 * isa.Rho * vtas * vtas * sRef * cd
	ps := 0.0
	if weightN > 1e-3 {
		ps = ((thrustKN*1000.0 - dragN) * vtas) / weightN
	}

	ekMJ := 0.5 * massKg * vtas * vtas / 1e6
	epMJ := massKg * stdGravityMPS2 * altM / 1e6
	etotMJ := ekMJ + epMJ
	heM := altM + (vtas*vtas)/(2.0*stdGravityMPS2)

	fuelKg := s.ctrl.LiveHWMass.FuelMassKg
	if !isFinite(fuelKg) || fuelKg < 0 {
		fuelKg = 0
	}
	batteryKWh := 0.0
	if hw := s.ctrl.LiveHardware; hw != nil {
		for _, it := range hw.Items {
			idLower := strings.ToLower(it.CatalogID + " " + it.Name)
			if strings.Contains(idLower, "battery") {
				batteryKWh += it.DryMassKg * float64(it.InstanceCount()) * batterySpecKWhPerKg
			}
		}
	}
	fuelEnergyMJ := fuelKg * jetAFuelLHV_MJPerKg

	frontalRCS := 0.0
	if s.ctrl.LiveRadar != nil && isFinite(s.ctrl.LiveRadar.RCS.Frontal.MedianDBSM) {
		frontalRCS = s.ctrl.LiveRadar.RCS.Frontal.MedianDBSM
	}

	dfmBlockers := 0
	for _, f := range s.ctrl.DFMFindings {
		if strings.EqualFold(f.Severity, "BLOCK") {
			dfmBlockers++
		}
	}

	energies := HumanEnergiesTelemetry{
		KineticEnergyMJ:         sanitizeFinite(ekMJ),
		PotentialEnergyMJ:       sanitizeFinite(epMJ),
		TotalMechanicalEnergyMJ: sanitizeFinite(etotMJ),
		SpecificEnergyM:         sanitizeFinite(heM),
		SpecificExcessPowerMPS:  sanitizeFinite(ps),
		BatteryEnergyKWh:        sanitizeFinite(batteryKWh),
		FuelEnergyMJ:            sanitizeFinite(fuelEnergyMJ),
	}
	physics := HumanPhysicsTelemetry{
		MassKg:           sanitizeFinite(massKg),
		CGXM:             sanitizeFinite(cgX),
		StaticMarginPct:  sanitizeFinite(staticMarginPct),
		LiftToDrag:       sanitizeFinite(ld),
		CL:               sanitizeFinite(cl),
		CD:               sanitizeFinite(cd),
		FrontalRCSDBSM:   sanitizeFinite(frontalRCS),
		ThrustKN:         sanitizeFinite(thrustKN),
		TWRatio:          sanitizeFinite(twRatio),
		PowerMarginKW:    sanitizeFinite(s.ctrl.LiveHWPack.PowerMarginKW),
		ThermalMarginKW:  sanitizeFinite(s.ctrl.LiveHWPack.ThermalMarginKW),
		PackagingClashes: len(s.ctrl.LiveHWPack.Clashes),
		DFMBlockers:      dfmBlockers,
	}
	return energies, physics
}

func (s *Server) snapshotCamera() HumanCameraSnapshot {
	s.ipcMu.Lock()
	cam := s.ctrl.Camera
	s.ipcMu.Unlock()
	return HumanCameraSnapshot{
		Distance: cam.Distance,
		YawDeg:   cam.YawRad * 180.0 / math.Pi,
		PitchDeg: cam.PitchRad * 180.0 / math.Pi,
		Target:   cam.Target,
	}
}

func (s *Server) componentCount() int {
	cur := s.ctrl.Store.Snapshot()
	return len(cur.Geometry.Fuselages) + len(cur.Geometry.Wings)
}

func (s *Server) selectedIDs() []string {
	s.ipcMu.Lock()
	if len(s.multiSelectedIDs) > 0 {
		out := make([]string, len(s.multiSelectedIDs))
		copy(out, s.multiSelectedIDs)
		s.ipcMu.Unlock()
		return out
	}
	selComp, hwID := s.ctrl.GetSelection()
	sel := int(selComp)
	s.ipcMu.Unlock()
	if hwID != "" {
		return []string{"hw:" + hwID}
	}
	if sel <= 0 {
		return []string{}
	}
	return s.resolveSelectionIDs([]uint32{uint32(sel)}, nil)
}

func (s *Server) resolveSelectionIDs(compIDs []uint32, hwIDs []string) []string {
	ids := make([]string, 0, len(compIDs)+len(hwIDs))
	seen := make(map[string]bool, len(compIDs)+len(hwIDs))
	cur := s.ctrl.Store.Snapshot()
	nFus := len(cur.Geometry.Fuselages)
	for _, cid := range compIDs {
		sel := int(cid)
		if sel <= 0 {
			continue
		}
		var label string
		switch {
		case sel <= nFus:
			label = cur.Geometry.Fuselages[sel-1].ID
		case sel-nFus-1 >= 0 && sel-nFus-1 < len(cur.Geometry.Wings):
			label = cur.Geometry.Wings[sel-nFus-1].ID
		default:
			label = fmt.Sprintf("comp:%d", sel)
		}
		if !seen[label] {
			seen[label] = true
			ids = append(ids, label)
		}
	}
	for _, hwID := range hwIDs {
		if hwID == "" {
			continue
		}
		label := "hw:" + hwID
		if !seen[label] {
			seen[label] = true
			ids = append(ids, label)
		}
	}
	return ids
}

func validateHumanAction(act humanActionSpec) error {
	if !allFinite(act.X, act.Y, act.X0, act.Y0, act.X1, act.Y1, act.ScrollY, act.DxPx, act.DyPx) {
		return errors.New("non-finite (NaN or Inf) coordinate or delta rejected")
	}
	if act.Steps < 0 || act.Steps > maxHumanDragSteps {
		return fmt.Errorf("steps %d out of range [0, %d]", act.Steps, maxHumanDragSteps)
	}
	const maxDelta = 100000.0
	if math.Abs(act.ScrollY) > maxDelta || math.Abs(act.DxPx) > maxDelta || math.Abs(act.DyPx) > maxDelta {
		return fmt.Errorf("delta magnitude exceeds maximum %.0f", maxDelta)
	}
	return nil
}

func (s *Server) resolveHumanViewportDims(w, h int, vp *panels.ViewportPanel) (int, int, string, error) {
	if w < 0 || h < 0 {
		return 0, 0, "", fmt.Errorf("negative viewport dimensions %dx%d", w, h)
	}
	s.vpMu.Lock()
	prevW, prevH := s.humanViewportW, s.humanViewportH
	s.vpMu.Unlock()

	explicit := w > 0 || h > 0
	if w == 0 || h == 0 {
		dw, dh := prevW, prevH
		if dw < 16 || dh < 16 {
			dw, dh = vp.ViewportSize()
		}
		if w == 0 {
			w = dw
		}
		if h == 0 {
			h = dh
		}
	}
	if w > maxHumanScreenshotDim || h > maxHumanScreenshotDim ||
		int64(w)*int64(h) > maxHumanScreenshotPx ||
		w > render.MaxRenderDim || h > render.MaxRenderDim {
		return 0, 0, "", fmt.Errorf(
			"screenshot dimensions %dx%d exceed max %d or %d pixels",
			w, h, maxHumanScreenshotDim, maxHumanScreenshotPx,
		)
	}

	var warn string
	if explicit {
		if prevW > 0 && prevH > 0 && (w != prevW || h != prevH) {
			warn = fmt.Sprintf(
				"viewport dimensions changed from %dx%d to %dx%d; coordinates are evaluated against %dx%d",
				prevW, prevH, w, h, w, h,
			)
		}
		s.vpMu.Lock()
		s.humanViewportW = w
		s.humanViewportH = h
		s.vpMu.Unlock()
	}
	return w, h, warn, nil
}

type tempRootPair struct {
	raw      string
	resolved string
}

func allowedTempRoots() ([]tempRootPair, error) {
	candidates := []string{os.TempDir(), "/tmp"}
	roots := make([]tempRootPair, 0, len(candidates))
	seen := make(map[string]bool, len(candidates))
	var firstErr error
	for _, c := range candidates {
		raw := filepath.Clean(c)
		if raw == "" || !filepath.IsAbs(raw) {
			continue
		}
		resolved, err := filepath.EvalSymlinks(raw)
		if err != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("resolve temp root %q: %w", raw, err)
			}
			continue
		}
		resolved = filepath.Clean(resolved)
		key := raw + "\x00" + resolved
		if seen[key] {
			continue
		}
		seen[key] = true
		roots = append(roots, tempRootPair{raw: raw, resolved: resolved})
	}
	if len(roots) == 0 {
		if firstErr != nil {
			return nil, firstErr
		}
		return nil, errors.New("no valid temp root available")
	}
	return roots, nil
}

func isWithinRoot(path, root string) bool {
	if path == root {
		return true
	}
	sep := string(filepath.Separator)
	if !strings.HasSuffix(root, sep) {
		root += sep
	}
	return strings.HasPrefix(path, root)
}

// verifyTempContainedPath checks that target is confined inside os.TempDir() or /tmp
// and that no existing path component between the matched temp root and target is a
// symlink or resolves outside that root. Must run BEFORE os.MkdirAll.
func verifyTempContainedPath(target string) (string, error) {
	roots, err := allowedTempRoots()
	if err != nil {
		return "", err
	}
	clean := filepath.Clean(target)
	if !filepath.IsAbs(clean) {
		return "", fmt.Errorf("expected absolute path, got %q", target)
	}

	var matchedRoot string
	for _, r := range roots {
		if isWithinRoot(clean, r.resolved) {
			matchedRoot = r.resolved
			break
		}
	}
	if matchedRoot == "" {
		// Also accept an unresolved root prefix (e.g. /tmp -> /private/tmp on macOS)
		// by rebasing onto its resolved root.
		for _, r := range roots {
			if isWithinRoot(clean, r.raw) {
				rel, relErr := filepath.Rel(r.raw, clean)
				if relErr != nil || hasPathTraversal(rel) {
					return "", fmt.Errorf("path %q escapes allowed temp root %q", target, r.resolved)
				}
				clean = filepath.Join(r.resolved, rel)
				matchedRoot = r.resolved
				break
			}
		}
	}
	if matchedRoot == "" {
		return "", fmt.Errorf("path %q escapes allowed temp root %q", target, roots[0].resolved)
	}

	rel, err := filepath.Rel(matchedRoot, clean)
	if err != nil || hasPathTraversal(rel) {
		return "", fmt.Errorf("path %q escapes allowed temp root %q", target, matchedRoot)
	}

	// Walk every existing component from matchedRoot downward and reject symlinks before any mkdir.
	cur := matchedRoot
	if rel != "." {
		for _, part := range strings.Split(rel, string(filepath.Separator)) {
			cur = filepath.Join(cur, part)
			fi, lErr := os.Lstat(cur)
			if lErr != nil {
				if os.IsNotExist(lErr) {
					break
				}
				return "", fmt.Errorf("stat %q: %w", cur, lErr)
			}
			if fi.Mode()&os.ModeSymlink != 0 {
				return "", fmt.Errorf("refusing symlink component %q", cur)
			}
		}
	}

	// Verify deepest existing ancestor resolves inside matchedRoot.
	anc := clean
	for {
		if _, statErr := os.Lstat(anc); statErr == nil {
			resolvedAnc, evalErr := filepath.EvalSymlinks(anc)
			if evalErr != nil {
				return "", fmt.Errorf("resolve ancestor %q: %w", anc, evalErr)
			}
			if !isWithinRoot(filepath.Clean(resolvedAnc), matchedRoot) {
				return "", fmt.Errorf("resolved ancestor %q escapes temp root %q", resolvedAnc, matchedRoot)
			}
			break
		}
		parent := filepath.Dir(anc)
		if parent == anc {
			return "", fmt.Errorf("path %q has no existing ancestor inside temp root %q", target, matchedRoot)
		}
		anc = parent
	}
	return clean, nil
}

func sanitizeOutputDir(raw string) (string, error) {
	dir := strings.TrimSpace(raw)
	if dir == "" {
		dir = filepath.Join(os.TempDir(), "aperture-human-audit")
	}
	if hasPathTraversal(dir) {
		return "", fmt.Errorf("unsafe output_dir %q: path traversal rejected", raw)
	}
	clean := filepath.Clean(dir)
	if !filepath.IsAbs(clean) {
		clean = filepath.Join(os.TempDir(), "aperture-human-audit", clean)
	}
	safeDir, err := verifyTempContainedPath(clean)
	if err != nil {
		return "", fmt.Errorf("unsafe output_dir %q: %w", raw, err)
	}
	if err := os.MkdirAll(safeDir, 0o755); err != nil {
		return "", fmt.Errorf("create output_dir %q: %w", safeDir, err)
	}
	fi, err := os.Lstat(safeDir)
	if err != nil || fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
		return "", fmt.Errorf("output_dir %q is not a regular directory", safeDir)
	}
	return safeDir, nil
}

func sanitizeScreenshotPath(raw, prefix string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		dir, err := sanitizeOutputDir("")
		if err != nil {
			return "", err
		}
		return filepath.Join(dir, fmt.Sprintf("%s_%d.png", prefix, time.Now().UnixNano())), nil
	}
	if hasPathTraversal(trimmed) {
		return "", fmt.Errorf("unsafe screenshot_path %q: path traversal rejected", raw)
	}
	clean := filepath.Clean(trimmed)
	if !filepath.IsAbs(clean) {
		clean = filepath.Join(os.TempDir(), "aperture-human-audit", clean)
	}
	if !strings.HasSuffix(strings.ToLower(clean), ".png") {
		clean += ".png"
	}
	safeFile, err := verifyTempContainedPath(clean)
	if err != nil {
		return "", fmt.Errorf("unsafe screenshot_path %q: %w", raw, err)
	}
	if _, err := sanitizeOutputDir(filepath.Dir(safeFile)); err != nil {
		return "", err
	}
	if fi, err := os.Lstat(safeFile); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("refusing to overwrite symlink %q", safeFile)
	}
	return safeFile, nil
}

func hasPathTraversal(p string) bool {
	if strings.Contains(p, "\x00") {
		return true
	}
	for _, seg := range strings.FieldsFunc(p, func(r rune) bool { return r == '/' || r == '\\' }) {
		if seg == ".." {
			return true
		}
	}
	return false
}

func saveAndAnalyzePNG(img *image.RGBA, path, step string) (HumanScreenshotInfo, error) {
	if img == nil {
		return HumanScreenshotInfo{}, errors.New("nil viewport image")
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return HumanScreenshotInfo{}, fmt.Errorf("encode png: %w", err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		return HumanScreenshotInfo{}, fmt.Errorf("write png %q: %w", path, err)
	}
	stddev, distinct := analyzeImageVariance(img)
	return HumanScreenshotInfo{
		Step:           step,
		Path:           path,
		Width:          img.Bounds().Dx(),
		Height:         img.Bounds().Dy(),
		PNGBytes:       buf.Len(),
		NonBlank:       stddev > 2.0 && distinct > 4,
		PixelStdDev:    stddev,
		DistinctColors: distinct,
	}, nil
}

func analyzeImageVariance(img *image.RGBA) (float64, int) {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return 0, 0
	}
	stepX := max(1, w/96)
	stepY := max(1, h/96)
	var sum, sumSq float64
	var count int
	colors := make(map[uint32]struct{}, 64)
	for y := b.Min.Y; y < b.Max.Y; y += stepY {
		for x := b.Min.X; x < b.Max.X; x += stepX {
			off := img.PixOffset(x, y)
			r := float64(img.Pix[off])
			g := float64(img.Pix[off+1])
			bl := float64(img.Pix[off+2])
			lum := 0.299*r + 0.587*g + 0.114*bl
			sum += lum
			sumSq += lum * lum
			count++
			// Quantize to 5-bit RGB for distinct color count.
			q := (uint32(img.Pix[off]>>3) << 10) | (uint32(img.Pix[off+1]>>3) << 5) | uint32(img.Pix[off+2]>>3)
			colors[q] = struct{}{}
		}
	}
	if count == 0 {
		return 0, 0
	}
	mean := sum / float64(count)
	variance := math.Max(0, sumSq/float64(count)-mean*mean)
	return math.Sqrt(variance), len(colors)
}

func resolvePixelCoord(x, y float64, norm *bool, physW, physH int) (int, int) {
	fx, fy := resolveFloatCoord(x, y, norm, physW, physH)
	px := max(0, min(physW-1, int(math.Round(fx))))
	py := max(0, min(physH-1, int(math.Round(fy))))
	return px, py
}

func resolveFloatCoord(x, y float64, norm *bool, physW, physH int) (float64, float64) {
	useNorm := false
	if norm != nil {
		useNorm = *norm
	} else if x >= 0 && x <= 1.0 && y >= 0 && y <= 1.0 {
		useNorm = true
	}
	if useNorm {
		return x * float64(physW), y * float64(physH)
	}
	return x, y
}

func clampDragSteps(steps int) int {
	if steps <= 0 {
		return 10
	}
	if steps > maxHumanDragSteps {
		return maxHumanDragSteps
	}
	return steps
}

func parseGizmoAxis(raw string) (int, error) {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "X", "0":
		return 0, nil
	case "Y", "1":
		return 1, nil
	case "Z", "2":
		return 2, nil
	default:
		return -1, fmt.Errorf("invalid gizmo axis %q (expected X, Y, or Z)", raw)
	}
}

func applyDocTab(ctrl *app.Controller, raw string) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "aero", "analyze", "2":
		ctrl.SetAnalyzeSubTab(0)
		ctrl.SetActiveDocTab(1)
	case "prop":
		ctrl.SetAnalyzeSubTab(1)
		ctrl.SetActiveDocTab(2)
	case "struct", "struct_prop", "3":
		ctrl.SetAnalyzeSubTab(2)
		ctrl.SetActiveDocTab(3)
	case "radar", "stealth", "stealth_radar", "7":
		ctrl.SetAnalyzeSubTab(3)
		ctrl.SetActiveDocTab(4)
	case "fly", "flight", "flight_fbw", "fbw", "4":
		ctrl.SetWorkspace(app.WorkspaceFly)
		ctrl.SetActiveDocTab(5)
	case "evo", "optimize", "evolution", "gpu", "8":
		ctrl.SetWorkspace(app.WorkspaceOptimize)
		ctrl.SetActiveDocTab(6)
	case "blueprint", "export", "bp", "dfm", "tdp", "5":
		ctrl.SetExportSubTab(0)
		ctrl.SetActiveDocTab(7)
	case "plm", "requirements", "req", "mcp", "ai_mcp", "6":
		ctrl.SetExportSubTab(2)
		ctrl.SetActiveDocTab(8)
	default:
		ctrl.SetWorkspace(app.WorkspaceModel)
		ctrl.SetActiveDocTab(0)
	}
}

func applyShading(ctrl *app.Controller, raw string) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "wire", "hlr", "wireframe":
		ctrl.ShowRCSOverlay = false
		ctrl.Shading = swrast.ShadingWireframeHLR
	case "cp", "colormap":
		ctrl.ShowRCSOverlay = false
		ctrl.Colormap = "coolwarm"
		ctrl.Shading = swrast.ShadingColormap
	case "rcs":
		ctrl.ShowRCSOverlay = true
		ctrl.Colormap = "turbo"
		ctrl.Shading = swrast.ShadingColormap
	case "xray", "x-ray", "cutaway":
		ctrl.ShowRCSOverlay = false
		ctrl.Shading = swrast.ShadingXRay
	case "pathtrace", "raytrace", "rt", "live_rt":
		ctrl.ShowRCSOverlay = false
		ctrl.Shading = swrast.ShadingPathTrace
	default:
		ctrl.ShowRCSOverlay = false
		ctrl.Shading = swrast.ShadingMatte
	}
	ctrl.RebuildScene()
}

func shadingName(mode swrast.ShadingMode, rcs bool) string {
	switch mode {
	case swrast.ShadingWireframeHLR:
		return "wire"
	case swrast.ShadingColormap:
		if rcs {
			return "rcs"
		}
		return "cp"
	case swrast.ShadingXRay:
		return "xray"
	case swrast.ShadingPathTrace:
		return "pathtrace"
	default:
		return "matte"
	}
}

func passFail(ok bool) string {
	if ok {
		return "PASS"
	}
	return "FAIL"
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func allFinite(vals ...float64) bool {
	for _, v := range vals {
		if !isFinite(v) {
			return false
		}
	}
	return true
}

func sanitizeFinite(v float64) float64 {
	if !isFinite(v) {
		return 0
	}
	return v
}
