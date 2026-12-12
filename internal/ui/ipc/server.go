// Package ipc implements Aperture's bidirectional Live IDE Attached Mode
// Unix-domain socket server using newline-delimited JSON-RPC 2.0 (NDJSON)
// so cmd/aperture-mcp streams live AI edits, ghost overlays, and viewport
// renders directly with the open native Gio IDE.
package ipc

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/panels"
	"github.com/NullPunktsystems/Aperture/pkg/evo"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/render"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/gpuvk"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
)

// RPCRequest is a JSON-RPC 2.0 request frame.
type RPCRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      any             `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

// RPCResponse is a JSON-RPC 2.0 response frame.
type RPCResponse struct {
	JSONRPC string    `json:"jsonrpc"`
	ID      any       `json:"id,omitempty"`
	Result  any       `json:"result,omitempty"`
	Error   *RPCError `json:"error,omitempty"`
}

// RPCError follows JSON-RPC 2.0 error object conventions.
type RPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// Server listens on a Unix domain socket and dispatches MCP IDE RPCs.
type Server struct {
	ctrl             *app.Controller
	ipcMu            sync.Mutex
	vpMu             sync.Mutex
	connsMu          sync.Mutex
	conns            map[net.Conn]struct{}
	closed           bool
	viewport         *panels.ViewportPanel
	ownViewport      bool
	humanViewportW   int
	humanViewportH   int
	multiSelectedIDs []string
	socketPath       string
	ln               net.Listener
	wg               sync.WaitGroup
	ctx              context.Context
	cancel           context.CancelFunc
}

// DefaultSocketPath returns $XDG_RUNTIME_DIR/aperture/ide-<pid>.sock
// (or a per-UID private directory under os.TempDir() when XDG_RUNTIME_DIR is unset).
func DefaultSocketPath() string {
	base := os.Getenv("XDG_RUNTIME_DIR")
	if base != "" {
		return filepath.Join(base, "aperture", fmt.Sprintf("ide-%d.sock", os.Getpid()))
	}
	return filepath.Join(os.TempDir(), fmt.Sprintf("aperture-%d", os.Getuid()), fmt.Sprintf("ide-%d.sock", os.Getpid()))
}

func ensurePrivateSocketDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	fi, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
		return fmt.Errorf("ipc: socket directory %q is not a regular directory", dir)
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok && int(st.Uid) != os.Getuid() {
		return fmt.Errorf("ipc: socket directory %q owned by uid %d, expected %d", dir, st.Uid, os.Getuid())
	}
	if fi.Mode().Perm()&0o077 != 0 {
		if err := os.Chmod(dir, 0o700); err != nil {
			return fmt.Errorf("ipc: restrict socket directory %q permissions: %w", dir, err)
		}
	}
	return nil
}

// Start binds the Unix socket and begins serving NDJSON JSON-RPC 2.0 requests.
func Start(ctrl *app.Controller, socketPath string) (*Server, error) {
	if socketPath == "" {
		socketPath = DefaultSocketPath()
	}
	if err := ensurePrivateSocketDir(filepath.Dir(socketPath)); err != nil {
		return nil, err
	}
	if fi, err := os.Lstat(socketPath); err == nil {
		if fi.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("ipc: refusing to remove symlink at socket path %q", socketPath)
		}
		_ = os.Remove(socketPath)
	}
	ln, err := net.Listen("unix", socketPath)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(socketPath, 0o600); err != nil {
		_ = ln.Close()
		_ = os.Remove(socketPath)
		return nil, err
	}

	ctx, cancel := context.WithCancel(context.Background())
	s := &Server{
		ctrl:       ctrl,
		conns:      make(map[net.Conn]struct{}),
		socketPath: socketPath,
		ln:         ln,
		ctx:        ctx,
		cancel:     cancel,
	}
	s.wg.Add(1)
	go s.acceptLoop()
	return s, nil
}

// SocketPath returns the active Unix domain socket path.
func (s *Server) SocketPath() string { return s.socketPath }

// SetViewport binds the live desktop IDE ViewportPanel so human-interaction RPCs
// drive the exact Vulkan/swrast viewport pipeline.
func (s *Server) SetViewport(vp *panels.ViewportPanel) {
	s.vpMu.Lock()
	defer s.vpMu.Unlock()
	if s.ownViewport && s.viewport != nil && s.viewport != vp {
		_ = s.viewport.Close()
	}
	s.viewport = vp
	s.ownViewport = false
}

func (s *Server) ensureViewport() *panels.ViewportPanel {
	s.vpMu.Lock()
	defer s.vpMu.Unlock()
	if s.viewport == nil {
		s.viewport = panels.NewViewportPanel(s.ctrl)
		s.ownViewport = true
	}
	return s.viewport
}

// Close shuts down the listener, closes active client connections, and removes the socket file.
func (s *Server) Close() error {
	s.cancel()
	s.connsMu.Lock()
	alreadyClosed := s.closed
	s.closed = true
	active := make([]net.Conn, 0, len(s.conns))
	for c := range s.conns {
		active = append(active, c)
	}
	s.connsMu.Unlock()

	var err error
	if !alreadyClosed {
		err = s.ln.Close()
	}
	for _, c := range active {
		_ = c.Close()
	}
	s.wg.Wait()
	s.vpMu.Lock()
	if s.ownViewport && s.viewport != nil {
		_ = s.viewport.Close()
		s.viewport = nil
		s.ownViewport = false
	}
	s.vpMu.Unlock()
	_ = os.Remove(s.socketPath)
	return err
}

func (s *Server) acceptLoop() {
	defer s.wg.Done()
	for {
		conn, err := s.ln.Accept()
		if err != nil {
			select {
			case <-s.ctx.Done():
				return
			default:
				return
			}
		}
		s.connsMu.Lock()
		if s.closed {
			s.connsMu.Unlock()
			_ = conn.Close()
			return
		}
		s.conns[conn] = struct{}{}
		s.connsMu.Unlock()

		s.wg.Add(1)
		go func(c net.Conn) {
			defer func() {
				s.connsMu.Lock()
				delete(s.conns, c)
				s.connsMu.Unlock()
				_ = c.Close()
				s.wg.Done()
			}()
			s.serveConn(c)
		}(conn)
	}
}

func (s *Server) serveConn(conn net.Conn) {
	sc := bufio.NewScanner(conn)
	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	enc := json.NewEncoder(conn)
	for sc.Scan() {
		var req RPCRequest
		if err := json.Unmarshal(sc.Bytes(), &req); err != nil {
			_ = enc.Encode(RPCResponse{JSONRPC: "2.0", Error: &RPCError{Code: -32700, Message: err.Error()}})
			continue
		}
		resp := s.handle(req)
		_ = enc.Encode(resp)
	}
}

func (s *Server) handle(req RPCRequest) RPCResponse {
	// Human-interaction methods manage fine-grained locking internally so heavy
	// renders, PNG encoding, disk I/O, and physics refreshes never hold ipcMu.
	switch req.Method {
	case "ide.human_interact":
		return s.handleHumanInteract(req)
	case "ide.human_usability_audit":
		return s.handleHumanUsabilityAudit(req)
	}

	s.ipcMu.Lock()
	defer s.ipcMu.Unlock()

	resp := RPCResponse{JSONRPC: "2.0", ID: req.ID}
	switch req.Method {
	case "ide.ping":
		resp.Result = map[string]any{
			"status":      "ok",
			"revision_id": s.ctrl.Store.Snapshot().Revision,
			"mode":        s.ctrl.Mode.Key(),
		}
	case "ide.get_state":
		cur := s.ctrl.Store.Snapshot()
		resp.Result = map[string]any{
			"revision_id": cur.Revision,
			"aircraft_id": cur.Meta.ID,
			"mode":        s.ctrl.Mode.Key(),
			"quad_view":   s.ctrl.QuadView,
		}
	case "ide.get_model":
		cur, hw := s.ctrl.ModelAndHardwareSnapshot()
		resp.Result = map[string]any{
			"revision_id": cur.Revision,
			"model":       cur,
			"hardware":    hw,
		}
	case "ide.sync_model":
		var p struct {
			Model     *model.AircraftModel     `json:"model,omitempty"`
			Hardware  *hardware.HardwareLayout `json:"hardware,omitempty"`
			Rationale string                   `json:"rationale,omitempty"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			resp.Error = &RPCError{Code: -32602, Message: "invalid ide.sync_model params: " + err.Error()}
			return resp
		}
		if p.Model == nil && p.Hardware == nil {
			resp.Error = &RPCError{Code: -32602, Message: "ide.sync_model requires model or hardware"}
			return resp
		}
		if p.Model != nil {
			if err := s.ctrl.SetModel(p.Model); err != nil {
				resp.Error = &RPCError{Code: -32000, Message: err.Error()}
				return resp
			}
			s.multiSelectedIDs = nil
		}
		if p.Hardware != nil {
			s.ctrl.SetHardwareLayout(p.Hardware)
		}
		cur := s.ctrl.Store.Snapshot()
		resp.Result = map[string]any{
			"status":      "ok",
			"revision_id": cur.Revision,
		}
	case "ide.propose_diff":
		var p struct {
			ProposalID string  `json:"proposal_id"`
			Rationale  string  `json:"rationale"`
			DeltaNote  string  `json:"delta_note"`
			WingSpanM  float64 `json:"wing_span_m,omitempty"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			resp.Error = &RPCError{Code: -32602, Message: err.Error()}
			return resp
		}
		if p.ProposalID == "" {
			p.ProposalID = "mcp-prop-1"
		}
		oldSpan := s.ctrl.Store.Snapshot().Ref.BRef
		newSpan := p.WingSpanM
		if newSpan <= 0 {
			newSpan = oldSpan + 0.5
		}
		cmd := &model.FuncCommand{
			CmdID: p.ProposalID,
			Desc:  p.Rationale,
			Paths: []string{"ref.b_ref"},
			DoFn: func(m *model.AircraftModel) error {
				m.Ref.BRef = newSpan
				return nil
			},
			UndoFn: func(m *model.AircraftModel) error {
				m.Ref.BRef = oldSpan
				return nil
			},
		}
		prop, err := s.ctrl.ProposeDiff(p.ProposalID, p.Rationale, p.DeltaNote, cmd)
		if err != nil {
			resp.Error = &RPCError{Code: -32000, Message: err.Error()}
			return resp
		}
		resp.Result = map[string]any{
			"proposal_id": prop.ID,
			"status":      prop.Status,
			"base_rev":    prop.BaseRev,
		}
	case "ide.render_viewport":
		var p struct {
			Width  int    `json:"width"`
			Height int    `json:"height"`
			Preset string `json:"preset"`
		}
		_ = json.Unmarshal(req.Params, &p)
		if p.Width < 0 || p.Height < 0 || p.Width > render.MaxRenderDim || p.Height > render.MaxRenderDim || int64(p.Width)*int64(p.Height) > render.MaxRenderPixels {
			resp.Error = &RPCError{Code: -32602, Message: fmt.Sprintf("invalid render dimensions %dx%d (max %d, max pixels %d)", p.Width, p.Height, render.MaxRenderDim, render.MaxRenderPixels)}
			return resp
		}
		res, err := render.RenderViewport(s.ctx, render.RenderRequest{
			Backend:     render.BackendSoftware,
			Width:       p.Width,
			Height:      p.Height,
			Scene:       s.ctrl.Scene(),
			Preset:      render.ViewPreset(p.Preset),
			Shading:     swrast.ShadingMatte,
			ShowMarkers: true,
			Theme:       "dark",
		})
		if err != nil {
			resp.Error = &RPCError{Code: -32001, Message: err.Error()}
			return resp
		}
		resp.Result = map[string]any{
			"width":      res.Width,
			"height":     res.Height,
			"png_base64": base64.StdEncoding.EncodeToString(res.PNG),
		}
	case "ide.focus_entity":
		var p struct {
			X float64 `json:"x"`
			Y float64 `json:"y"`
			Z float64 `json:"z"`
		}
		_ = json.Unmarshal(req.Params, &p)
		s.ctrl.FocusPoint(math3d.Vec3{X: p.X, Y: p.Y, Z: p.Z})
		resp.Result = map[string]any{"focused": true}
	case "ide.debug_state":
		cur := s.ctrl.Store.Snapshot()
		fm := s.ctrl.LastMetrics()
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		recentAct := make([]string, 0, 8)
		start := max(0, len(s.ctrl.Activity)-8)
		for _, a := range s.ctrl.Activity[start:] {
			recentAct = append(recentAct, fmt.Sprintf("%s [%s] %s", a.Time.Format("15:04:05"), a.Source, a.Message))
		}
		resp.Result = map[string]any{
			"status":             "ok",
			"socket_path":        s.socketPath,
			"mode":               s.ctrl.Mode.Key(),
			"active_ref_id":      s.ctrl.ActiveRefID,
			"aircraft_id":        cur.Meta.ID,
			"aircraft_name":      cur.Meta.Name,
			"revision_id":        cur.Revision,
			"selected_component": s.ctrl.SelectedComp,
			"shading":            s.ctrl.Shading,
			"shading_name":       shadingName(s.ctrl.Shading, s.ctrl.ShowRCSOverlay),
			"colormap":           s.ctrl.Colormap,
			"show_mach_cone":     s.ctrl.ShowMachCone,
			"slice_active":       s.ctrl.SliceActive,
			"camera": map[string]any{
				"target":    s.ctrl.Camera.Target,
				"yaw_rad":   s.ctrl.Camera.YawRad,
				"pitch_rad": s.ctrl.Camera.PitchRad,
				"distance":  s.ctrl.Camera.Distance,
			},
			"frame_metrics": map[string]any{
				"frame_id": fm.FrameID,
				"total_ms": float64(fm.TotalNs) / 1e6,
			},
			"alloc_mb":      float64(ms.Alloc) / (1024.0 * 1024.0),
			"sys_mb":        float64(ms.Sys) / (1024.0 * 1024.0),
			"num_goroutine": runtime.NumGoroutine(),
			"activity_ring": recentAct,
		}
	case "ide.debug_control":
		var p struct {
			Mode            string  `json:"mode,omitempty"`
			Aircraft        string  `json:"aircraft,omitempty"`
			Shading         string  `json:"shading,omitempty"`
			CameraPreset    string  `json:"camera_preset,omitempty"`
			SelectComponent *uint32 `json:"select_component,omitempty"`
			TriggerManeuver string  `json:"trigger_maneuver,omitempty"`
			ToggleTheme     bool    `json:"toggle_theme,omitempty"`
			Theme           string  `json:"theme,omitempty"`
			CycleUnits      bool    `json:"cycle_units,omitempty"`
			ToggleMachCone  bool    `json:"toggle_mach_cone,omitempty"`
			ToggleSlice     bool    `json:"toggle_slice,omitempty"`
			RunEvoWing      bool    `json:"run_evo_wing,omitempty"`
			RunEvoPart      string  `json:"run_evo_part,omitempty"`
			ApplyEvo        bool    `json:"apply_evo,omitempty"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			resp.Error = &RPCError{Code: -32602, Message: err.Error()}
			return resp
		}
		applied := []string{}
		var evoSummary map[string]any
		if p.Aircraft != "" {
			if err := s.ctrl.LoadReferenceAircraft(strings.ToLower(p.Aircraft)); err != nil {
				resp.Error = &RPCError{Code: -32002, Message: err.Error()}
				return resp
			}
			applied = append(applied, "aircraft="+p.Aircraft)
		}
		if p.Mode != "" {
			switch strings.ToLower(p.Mode) {
			case "cad", "model", "3d", "1":
				s.ctrl.SetWorkspace(app.WorkspaceModel)
				s.ctrl.SetActiveDocTab(0)
			case "aero", "analyze", "2":
				s.ctrl.SetAnalyzeSubTab(0)
				s.ctrl.SetActiveDocTab(1)
			case "prop":
				s.ctrl.SetAnalyzeSubTab(1)
				s.ctrl.SetActiveDocTab(2)
			case "struct", "struct_prop", "3":
				s.ctrl.SetAnalyzeSubTab(2)
				s.ctrl.SetActiveDocTab(3)
			case "radar", "stealth", "stealth_radar", "7":
				s.ctrl.SetAnalyzeSubTab(3)
				s.ctrl.SetActiveDocTab(4)
			case "fly", "flight", "flight_fbw", "fbw", "4":
				s.ctrl.SetWorkspace(app.WorkspaceFly)
				s.ctrl.SetActiveDocTab(5)
			case "evo", "optimize", "evolution", "gpu", "8":
				s.ctrl.SetWorkspace(app.WorkspaceOptimize)
				s.ctrl.SetActiveDocTab(6)
			case "blueprint", "export", "bp", "dfm", "tdp", "5":
				s.ctrl.SetExportSubTab(0)
				s.ctrl.SetActiveDocTab(7)
			case "plm", "requirements", "req", "mcp", "ai_mcp", "6":
				s.ctrl.SetExportSubTab(2)
				s.ctrl.SetActiveDocTab(8)
			}
			applied = append(applied, "mode="+s.ctrl.Mode.Key())
		}
		if p.Shading != "" {
			switch strings.ToLower(p.Shading) {
			case "wire", "hlr":
				s.ctrl.ShowRCSOverlay = false
				s.ctrl.Shading = swrast.ShadingWireframeHLR
			case "xray", "x-ray", "cutaway":
				s.ctrl.ShowRCSOverlay = false
				s.ctrl.Shading = swrast.ShadingXRay
			case "cp":
				s.ctrl.ShowRCSOverlay = false
				s.ctrl.Colormap = "coolwarm"
				s.ctrl.Shading = swrast.ShadingColormap
			case "rcs":
				s.ctrl.ShowRCSOverlay = true
				s.ctrl.Colormap = "turbo"
				s.ctrl.Shading = swrast.ShadingColormap
			case "edges", "shaded_edges", "shaded_with_edges":
				s.ctrl.ShowRCSOverlay = false
				s.ctrl.ViewportShading = gpuvk.ShadingPBRWithEdges
				s.ctrl.Shading = swrast.ShadingMatte
			case "pathtrace", "raytrace", "rt", "live_rt":
				s.ctrl.ShowRCSOverlay = false
				s.ctrl.Shading = swrast.ShadingPathTrace
			default:
				s.ctrl.ShowRCSOverlay = false
				s.ctrl.ViewportShading = gpuvk.ShadingPBR
				s.ctrl.Shading = swrast.ShadingMatte
			}
			s.ctrl.RebuildScene()
			s.ctrl.MarkDirty(app.DirtySceneGeom | app.DirtyCamera | app.DirtyLayout)
			applied = append(applied, "shading="+p.Shading)
		}
		if p.CameraPreset != "" {
			switch strings.ToLower(p.CameraPreset) {
			case "front":
				s.ctrl.Camera.Snap(camera.PresetFront)
			case "side", "right":
				s.ctrl.Camera.Snap(camera.PresetRight)
			case "top":
				s.ctrl.Camera.Snap(camera.PresetTop)
			case "fit":
				if sc := s.ctrl.Scene(); sc != nil && sc.Primary != nil {
					s.ctrl.Camera.FitBBox(sc.Primary.BBox)
				}
			default:
				s.ctrl.Camera.Snap(camera.PresetIso)
			}
			s.ctrl.MarkDirty(app.DirtyCamera)
			applied = append(applied, "camera="+p.CameraPreset)
		}
		if p.SelectComponent != nil {
			s.ctrl.SelectedComp = *p.SelectComponent
			s.ctrl.RebuildScene()
			applied = append(applied, fmt.Sprintf("select=%d", *p.SelectComponent))
		}
		if p.TriggerManeuver != "" {
			s.ctrl.TriggerFlightManeuver(p.TriggerManeuver)
			applied = append(applied, "maneuver="+p.TriggerManeuver)
		}
		if p.ToggleMachCone {
			s.ctrl.ShowMachCone = !s.ctrl.ShowMachCone
			s.ctrl.RebuildScene()
			applied = append(applied, fmt.Sprintf("mach_cone=%v", s.ctrl.ShowMachCone))
		}
		if p.ToggleSlice {
			s.ctrl.SliceActive = !s.ctrl.SliceActive
			s.ctrl.MarkDirty(app.DirtyCamera)
			applied = append(applied, fmt.Sprintf("slice=%v", s.ctrl.SliceActive))
		}
		if p.Theme != "" {
			s.ctrl.PendingTheme = strings.ToLower(p.Theme)
			s.ctrl.MarkDirty(app.DirtyTheme)
			applied = append(applied, "theme="+p.Theme)
		} else if p.ToggleTheme {
			s.ctrl.PendingTheme = "toggle"
			s.ctrl.MarkDirty(app.DirtyTheme)
			applied = append(applied, "theme=toggle")
		}
		if p.CycleUnits {
			s.ctrl.PendingUnits = true
			s.ctrl.MarkDirty(app.DirtyTheme)
			applied = append(applied, "units=cycle")
		}
		if p.RunEvoWing || p.RunEvoPart != "" {
			part := evo.PartWingPlanform
			if p.RunEvoPart != "" {
				switch strings.ToLower(strings.TrimSpace(p.RunEvoPart)) {
				case "airfoil", "airfoil_cst":
					part = evo.PartAirfoilCST
				case "wing", "wing_planform", "wing+lo":
					part = evo.PartWingPlanform
				case "rib", "wingbox_rib", "wingbox_rib_topology", "simp":
					part = evo.PartWingboxRibTopology
				case "nose", "stealth_chine", "stealth_chine_tail":
					part = evo.PartStealthChineTail
				case "nozzle", "sduct", "sduct_nozzle":
					part = evo.PartSDuctNozzle
				default:
					resp.Error = &RPCError{Code: -32602, Message: fmt.Sprintf("invalid run_evo_part: %q", p.RunEvoPart)}
					return resp
				}
			}
			s.ctrl.SetEvoPart(part)
			res, err := s.ctrl.RunEvolutionNow()
			if err != nil {
				resp.Error = &RPCError{Code: -32003, Message: "evolution failed: " + err.Error()}
				return resp
			}
			surrogateUsed := false
			evalsSaved := 0
			if n := len(res.History); n > 0 {
				surrogateUsed = res.History[n-1].SurrogateEnabled
				for _, h := range res.History {
					evalsSaved += h.ExactEvalsSaved
				}
			}
			evoSummary = map[string]any{
				"part":             string(part),
				"backend":          string(res.BackendUsed),
				"elapsed_ms":       res.ElapsedMS,
				"generations":      len(res.History),
				"pareto_size":      len(res.ParetoFront),
				"surrogate_used":   surrogateUsed,
				"evals_saved":      evalsSaved,
				"baseline_score":   res.Baseline.ScalarScore,
				"best_score":       res.Best.ScalarScore,
				"baseline_metrics": res.Baseline.Metrics,
				"best_metrics":     res.Best.Metrics,
				"best_genome":      res.Best.Genome,
			}
			applied = append(applied, "run_evo="+string(part))
		}
		if p.ApplyEvo {
			if err := s.ctrl.ApplyBestEvoCandidate(); err != nil {
				resp.Error = &RPCError{Code: -32004, Message: "apply_evo failed: " + err.Error()}
				return resp
			}
			s.ctrl.RebuildScene()
			applied = append(applied, "apply_evo=ok")
		}
		resMap := map[string]any{
			"status":  "ok",
			"applied": applied,
			"mode":    s.ctrl.Mode.Key(),
			"ref_id":  s.ctrl.ActiveRefID,
		}
		if evoSummary != nil {
			resMap["evo_result"] = evoSummary
		}
		resp.Result = resMap
	case "ide.debug_screenshot":
		var p struct {
			Width  int    `json:"width"`
			Height int    `json:"height"`
			Preset string `json:"preset"`
		}
		_ = json.Unmarshal(req.Params, &p)
		if p.Width < 0 || p.Height < 0 || p.Width > render.MaxRenderDim || p.Height > render.MaxRenderDim || int64(p.Width)*int64(p.Height) > render.MaxRenderPixels {
			resp.Error = &RPCError{Code: -32602, Message: fmt.Sprintf("invalid screenshot dimensions %dx%d (max %d, max pixels %d)", p.Width, p.Height, render.MaxRenderDim, render.MaxRenderPixels)}
			return resp
		}
		if p.Width == 0 {
			p.Width = 960
		}
		if p.Height == 0 {
			p.Height = 540
		}
		res, err := render.RenderViewport(s.ctx, render.RenderRequest{
			Backend:      render.BackendSoftware,
			Width:        p.Width,
			Height:       p.Height,
			Scene:        s.ctrl.Scene(),
			Preset:       render.ViewPreset(p.Preset),
			Shading:      s.ctrl.Shading,
			Colormap:     s.ctrl.Colormap,
			ShowColorbar: s.ctrl.Shading == swrast.ShadingColormap,
			ShowMarkers:  true,
			Theme:        "dark",
		})
		if err != nil {
			resp.Error = &RPCError{Code: -32001, Message: err.Error()}
			return resp
		}
		resp.Result = map[string]any{
			"width":      res.Width,
			"height":     res.Height,
			"mode":       s.ctrl.Mode.Key(),
			"png_base64": base64.StdEncoding.EncodeToString(res.PNG),
		}
	default:
		resp.Error = &RPCError{Code: -32601, Message: "method not found: " + req.Method}
	}
	return resp
}
