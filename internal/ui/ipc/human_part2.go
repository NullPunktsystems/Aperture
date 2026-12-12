package ipc

import (
	"errors"
	"fmt"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/panels"
	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	"github.com/NullPunktsystems/Aperture/pkg/render"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/humanaudit"
	"image"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"
)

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
		px, py := humanaudit.ResolvePixelCoord(act.X, act.Y, act.Normalized, physW, physH)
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
		x0, y0 := humanaudit.ResolveFloatCoord(act.X0, act.Y0, act.Normalized, physW, physH)
		x1, y1 := humanaudit.ResolveFloatCoord(act.X1, act.Y1, act.Normalized, physW, physH)
		steps := humanaudit.ClampDragSteps(act.Steps, maxHumanDragSteps)
		s.ipcMu.Lock()
		vp.HumanOrbitDrag(x0, y0, x1, y1, steps)
		s.ipcMu.Unlock()
		details["steps"] = steps
		details["dx_px"] = x1 - x0
		details["dy_px"] = y1 - y0

	case "pan_drag":
		x0, y0 := humanaudit.ResolveFloatCoord(act.X0, act.Y0, act.Normalized, physW, physH)
		x1, y1 := humanaudit.ResolveFloatCoord(act.X1, act.Y1, act.Normalized, physW, physH)
		steps := humanaudit.ClampDragSteps(act.Steps, maxHumanDragSteps)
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
		x0, y0 := humanaudit.ResolveFloatCoord(act.X0, act.Y0, act.Normalized, physW, physH)
		x1, y1 := humanaudit.ResolveFloatCoord(act.X1, act.Y1, act.Normalized, physW, physH)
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

func passFail(ok bool) string          { return humanaudit.PassFail(ok) }
func isFinite(v float64) bool          { return humanaudit.IsFinite(v) }
func allFinite(vals ...float64) bool   { return humanaudit.AllFinite(vals...) }
func sanitizeFinite(v float64) float64 { return humanaudit.SanitizeFinite(v) }
