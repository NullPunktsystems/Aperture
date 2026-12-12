package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/mdao"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// ServerConfig configures an Aperture MCP Server instance.
type ServerConfig struct {
	Name      string
	Version   string
	Backend   EngineBackend
	Budget    BudgetConfig
	Clock     func() time.Time
	HumanMode bool
}

type sessionIDContextKey struct{}

func withSessionID(ctx context.Context, sessionID string) context.Context {
	if sessionID == "" {
		return ctx
	}
	return context.WithValue(ctx, sessionIDContextKey{}, sessionID)
}

func sessionIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	id, _ := ctx.Value(sessionIDContextKey{}).(string)
	return id
}

type inFlightKey struct {
	sessionID string
	reqID     string
}

// Server implements the MCP 2025-03-26 JSON-RPC 2.0 protocol engine.
type Server struct {
	name      string
	version   string
	backend   EngineBackend
	jobs      *JobManager
	cache     *RunCache
	tools     []ToolDescriptor
	toolMap   map[string]ToolDescriptor
	clock     func() time.Time
	humanMode bool

	mu          sync.RWMutex
	subs        map[string]bool
	inFlight    map[inFlightKey]map[uint64]context.CancelFunc
	inFlightSeq atomic.Uint64
	notifyFn    func(Notification)
	runSeq      atomic.Uint64
	initialized atomic.Bool
	vehicleSys  *vehicleSystemsRuntime
}

// NewServer creates a fully registered Aperture MCP server with all 52 tools,
// aperture:// resources, and 5 industrial prompt templates.
func NewServer(cfg ServerConfig) *Server {
	if cfg.Name == "" {
		cfg.Name = "aperture-mcp"
	}
	if cfg.Version == "" {
		cfg.Version = "1.0.0"
	}
	if cfg.Backend == nil {
		cfg.Backend = NewHeadlessBackend()
	}
	if cfg.Budget.MaxConcurrentJobs <= 0 {
		cfg.Budget = DefaultBudgetConfig()
	}
	if cfg.Clock == nil {
		cfg.Clock = func() time.Time { return time.Now().UTC() }
	}
	tools := ToolSchemaRegistry()
	tmap := make(map[string]ToolDescriptor, len(tools))
	for _, td := range tools {
		tmap[td.Name] = td
	}
	return &Server{
		name:      cfg.Name,
		version:   cfg.Version,
		backend:   cfg.Backend,
		jobs:      NewJobManager(cfg.Budget),
		cache:     NewRunCache(512),
		tools:     tools,
		toolMap:   tmap,
		clock:     cfg.Clock,
		humanMode: cfg.HumanMode,
		subs:      make(map[string]bool),
		inFlight:  make(map[inFlightKey]map[uint64]context.CancelFunc),
	}
}

// SetNotifier binds a transport-level notification callback (for progress & resource updates).
func (s *Server) SetNotifier(fn func(Notification)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.notifyFn = fn
}

// Shutdown cancels all in-flight requests and async jobs cleanly.
func (s *Server) Shutdown() {
	s.jobs.CancelAll()
	s.mu.Lock()
	for _, entries := range s.inFlight {
		for _, cancel := range entries {
			cancel()
		}
	}
	s.inFlight = make(map[inFlightKey]map[uint64]context.CancelFunc)
	s.mu.Unlock()
}

func (s *Server) emit(n Notification) {
	n.JSONRPC = "2.0"
	s.mu.RLock()
	fn := s.notifyFn
	s.mu.RUnlock()
	if fn != nil {
		fn(n)
	}
}

func (s *Server) emitProgress(token any, progress, total float64, msg string) {
	if token == nil {
		return
	}
	s.emit(Notification{
		Method: "notifications/progress",
		Params: map[string]any{
			"progressToken": token,
			"progress":      progress,
			"total":         total,
			"message":       msg,
		},
	})
}

// HandleRaw parses a single JSON-RPC 2.0 request frame and returns the response
// (or nil for notifications).
func (s *Server) HandleRaw(ctx context.Context, raw []byte) (*Response, error) {
	var req Request
	if err := json.Unmarshal(raw, &req); err != nil {
		return &Response{
			JSONRPC: "2.0",
			Error:   &RPCError{Code: CodeParseError, Message: "parse error: " + err.Error()},
		}, nil
	}
	if req.JSONRPC != "2.0" || req.Method == "" {
		return &Response{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   &RPCError{Code: CodeInvalidRequest, Message: "invalid JSON-RPC 2.0 request"},
		}, nil
	}
	return s.HandleRequest(ctx, &req), nil
}

// HandleRequest dispatches a parsed JSON-RPC 2.0 request or notification.
func (s *Server) HandleRequest(ctx context.Context, req *Request) *Response {
	if req.IsNotification() {
		s.handleNotification(ctx, req)
		return nil
	}

	key := inFlightKey{
		sessionID: sessionIDFromContext(ctx),
		reqID:     string(req.ID),
	}
	seq := s.inFlightSeq.Add(1)
	reqCtx, cancel := context.WithCancel(ctx)
	s.mu.Lock()
	if s.inFlight[key] == nil {
		s.inFlight[key] = make(map[uint64]context.CancelFunc)
	}
	s.inFlight[key][seq] = cancel
	s.mu.Unlock()
	defer func() {
		cancel()
		s.mu.Lock()
		if entries := s.inFlight[key]; entries != nil {
			delete(entries, seq)
			if len(entries) == 0 {
				delete(s.inFlight, key)
			}
		}
		s.mu.Unlock()
	}()

	res, rpcErr := s.dispatch(reqCtx, req)
	if rpcErr != nil {
		return &Response{JSONRPC: "2.0", ID: req.ID, Error: rpcErr}
	}
	return &Response{JSONRPC: "2.0", ID: req.ID, Result: res}
}

func (s *Server) handleNotification(ctx context.Context, req *Request) {
	switch req.Method {
	case "notifications/initialized":
		s.initialized.Store(true)
	case "notifications/cancelled":
		var p struct {
			RequestID json.RawMessage `json:"requestId"`
		}
		if err := json.Unmarshal(req.Params, &p); err == nil {
			key := inFlightKey{
				sessionID: sessionIDFromContext(ctx),
				reqID:     string(p.RequestID),
			}
			s.mu.RLock()
			entries := s.inFlight[key]
			cancels := make([]context.CancelFunc, 0, len(entries))
			for _, cancel := range entries {
				cancels = append(cancels, cancel)
			}
			s.mu.RUnlock()
			for _, cancel := range cancels {
				cancel()
			}
		}
	}
}

func (s *Server) dispatch(ctx context.Context, req *Request) (any, *RPCError) {
	switch req.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(req.Params, &p)
		ver := ProtocolVersionLatest
		if p.ProtocolVersion == ProtocolVersionCompat {
			ver = ProtocolVersionCompat
		}
		return map[string]any{
			"protocolVersion": ver,
			"capabilities": map[string]any{
				"tools":       map[string]any{"listChanged": false},
				"resources":   map[string]any{"subscribe": true, "listChanged": true},
				"prompts":     map[string]any{"listChanged": false},
				"logging":     map[string]any{},
				"completions": map[string]any{},
			},
			"serverInfo": map[string]any{
				"name":    s.name,
				"version": s.version,
				"mode":    s.backend.Mode(),
			},
		}, nil

	case "ping":
		return map[string]any{}, nil

	case "tools/list":
		return map[string]any{"tools": s.tools}, nil

	case "tools/call":
		var p struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
			Meta      struct {
				ProgressToken any `json:"progressToken"`
			} `json:"_meta"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, &RPCError{Code: CodeInvalidParams, Message: "invalid tools/call params: " + err.Error()}
		}
		if p.Arguments == nil {
			p.Arguments = map[string]any{}
		}
		desc, ok := s.toolMap[p.Name]
		if !ok {
			return nil, &RPCError{Code: CodeInvalidParams, Message: fmt.Sprintf("unknown tool %q", p.Name)}
		}
		if err := ValidateToolArgs(desc, p.Arguments); err != nil {
			return ErrorResult(&DomainError{Code: ErrInvalidParameter, Message: err.Error()}), nil
		}
		return s.callTool(ctx, desc, p.Arguments, p.Meta.ProgressToken), nil

	case "resources/list":
		return map[string]any{"resources": StaticResources()}, nil

	case "resources/templates/list":
		return map[string]any{"resourceTemplates": ResourceTemplates()}, nil

	case "resources/read":
		var p struct {
			URI string `json:"uri"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil || p.URI == "" {
			return nil, &RPCError{Code: CodeInvalidParams, Message: "resources/read requires uri"}
		}
		contents, err := s.readResource(ctx, p.URI)
		if err != nil {
			if re, ok := err.(*RPCError); ok {
				return nil, re
			}
			return nil, &RPCError{Code: CodeInternalError, Message: err.Error()}
		}
		return map[string]any{"contents": contents}, nil

	case "resources/subscribe":
		var p struct {
			URI string `json:"uri"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil || p.URI == "" {
			return nil, &RPCError{Code: CodeInvalidParams, Message: "resources/subscribe requires uri"}
		}
		s.mu.Lock()
		s.subs[p.URI] = true
		s.mu.Unlock()
		return map[string]any{}, nil

	case "resources/unsubscribe":
		var p struct {
			URI string `json:"uri"`
		}
		_ = json.Unmarshal(req.Params, &p)
		s.mu.Lock()
		delete(s.subs, p.URI)
		s.mu.Unlock()
		return map[string]any{}, nil

	case "prompts/list":
		return map[string]any{"prompts": BuiltinPrompts()}, nil

	case "prompts/get":
		var p struct {
			Name      string            `json:"name"`
			Arguments map[string]string `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil || p.Name == "" {
			return nil, &RPCError{Code: CodeInvalidParams, Message: "prompts/get requires name"}
		}
		res, err := renderPrompt(p.Name, p.Arguments)
		if err != nil {
			if re, ok := err.(*RPCError); ok {
				return nil, re
			}
			return nil, &RPCError{Code: CodeInternalError, Message: err.Error()}
		}
		return res, nil

	default:
		return nil, &RPCError{Code: CodeMethodNotFound, Message: fmt.Sprintf("method %q not found", req.Method)}
	}
}

func (s *Server) callTool(ctx context.Context, desc ToolDescriptor, args map[string]any, progressToken any) *CallToolResult {
	// Handle async execution option if requested explicitly.
	if execMap, ok := args["execution"].(map[string]any); ok {
		if mode, _ := execMap["mode"].(string); mode == "async" && desc.Risk == RiskCompute {
			rec, err := s.jobs.Submit(ctx, desc.Name, 0, progressToken, s.emitProgress, func(jctx context.Context, report func(float64, float64, string)) (*CallToolResult, error) {
				report(0, 1, "starting "+desc.Name)
				res := s.executeToolSync(jctx, desc, args, progressToken)
				report(1, 1, "completed "+desc.Name)
				return res, nil
			})
			if err != nil {
				if de, ok := err.(*DomainError); ok {
					return ErrorResult(de)
				}
				return ErrorResult(&DomainError{Code: ErrBudgetExceeded, Message: err.Error()})
			}
			out, _ := TextResult(map[string]any{
				"status":       rec.Status,
				"job_id":       rec.JobID,
				"run_id":       rec.RunID,
				"progress_uri": "aperture://runs/" + rec.RunID + "/summary",
			})
			return out
		}
	}
	return s.executeToolSync(ctx, desc, args, progressToken)
}

func (s *Server) executeToolSync(ctx context.Context, desc ToolDescriptor, args map[string]any, progressToken any) *CallToolResult {
	// Job utilities do not require an open aircraft model.
	switch desc.Name {
	case "job_status":
		id, _ := args["job_id"].(string)
		rec, ok := s.jobs.Get(id)
		if !ok {
			return ErrorResult(&DomainError{Code: ErrJobNotFound, Message: fmt.Sprintf("job %q not found", id)})
		}
		res, _ := TextResult(rec)
		return res

	case "job_cancel":
		id, _ := args["job_id"].(string)
		ok := s.jobs.Cancel(id)
		if !ok {
			return ErrorResult(&DomainError{Code: ErrJobNotFound, Message: fmt.Sprintf("job %q not found", id)})
		}
		res, _ := TextResult(map[string]any{"job_id": id, "cancelled": true})
		return res

	case "vehicle_systems_control":
		return s.handleVehicleSystemsControl(args)

	case "project_create":
		path, _ := args["path"].(string)
		name, _ := args["name"].(string)
		tmpl, _ := args["template"].(string)
		cls, _ := args["aircraft_class"].(string)
		description, _ := args["description"].(string)
		ac, err := s.backend.CreateProject(ctx, path, name, tmpl, cls, description)
		if err != nil {
			return ErrorResult(&DomainError{Code: ErrInvalidParameter, Message: err.Error()})
		}
		s.notifyResourceUpdated("aperture://project/model")
		res, _ := TextResult(map[string]any{
			"project_path":    path,
			"revision_id":     ac.Revision,
			"schema_id":       model.SchemaProject,
			"component_count": len(ac.Geometry.Wings) + len(ac.Geometry.Fuselages),
			"reference_dims": map[string]float64{
				"s_ref_m2": ac.Ref.SRef,
				"b_ref_m":  ac.Ref.BRef,
				"c_ref_m":  ac.Ref.CRef,
			},
		})
		return res

	case "project_open":
		path, _ := args["path"].(string)
		ac, err := s.backend.OpenProject(ctx, path)
		if err != nil {
			return ErrorResult(&DomainError{Code: ErrProjectNotOpen, Message: err.Error()})
		}
		s.notifyResourceUpdated("aperture://project/model")
		res, _ := TextResult(map[string]any{
			"project_path": path,
			"name":         ac.Meta.Name,
			"revision_id":  ac.Revision,
			"cached_runs":  s.cache.Count(),
		})
		return res

	case "project_snapshot":
		label, _ := args["label"].(string)
		notes, _ := args["notes"].(string)
		tag, err := s.backend.TagSnapshot(ctx, label, notes)
		if err != nil {
			return toDomainResult(err)
		}
		res, _ := TextResult(tag)
		return res

	case "project_rollback":
		target, _ := args["target_rev"].(string)
		_, prevRev, _ := s.backend.CurrentModel(ctx)
		ac, err := s.backend.Rollback(ctx, model.RevisionID(target))
		if err != nil {
			return toDomainResult(err)
		}
		s.notifyResourceUpdated("aperture://project/model")
		res, _ := TextResult(map[string]any{
			"previous_rev":  prevRev,
			"new_rev":       ac.Revision,
			"restored_from": target,
		})
		return res

	case "ide_human_interact":
		return s.handleHumanModeTool(ctx, "ide.human_interact", args)

	case "ide_human_usability_audit":
		return s.handleHumanModeTool(ctx, "ide.human_usability_audit", args)
	}

	// All remaining tools operate on the active AircraftModel snapshot.
	cur, rev, err := s.backend.CurrentModel(ctx)
	if err != nil {
		return toDomainResult(err)
	}

	// Allow Wave 2 physics/render/blueprint extension backend to handle the tool first.
	if extRes, extErr := s.backend.ExecuteTool(ctx, desc.Name, args, cur); extErr != nil {
		return toDomainResult(extErr)
	} else if extRes != nil {
		if ctr, ok := extRes.(*CallToolResult); ok {
			return ctr
		}
		res, _ := TextResult(extRes)
		return res
	}

	// Built-in Wave 1 handlers for geometry inspection/mutation, MDAO, and cached provenance.
	switch desc.Name {
	case "aircraft_inspect":
		hwCount := 0
		if hcp, ok := s.backend.(interface{ HardwareCount() int }); ok {
			hwCount = hcp.HardwareCount()
		}
		res, _ := TextResult(map[string]any{
			"revision_id":    rev,
			"name":           cur.Meta.Name,
			"hardware_count": hwCount,
			"reference": map[string]any{
				"s_ref_m2":       cur.Ref.SRef,
				"b_ref_m":        cur.Ref.BRef,
				"mac_m":          cur.Ref.CRef,
				"moment_ref_cad": []float64{cur.Ref.MRCCAD.X, cur.Ref.MRCCAD.Y, cur.Ref.MRCCAD.Z},
			},
			"wings":      cur.Geometry.Wings,
			"fuselages":  cur.Geometry.Fuselages,
			"controls":   cur.Geometry.Controls,
			"propulsion": cur.Propulsion,
		})
		return res

	case "wing_upsert":
		return s.handleWingUpsert(ctx, cur, args)

	case "component_remove":
		id, _ := args["id"].(string)
		rationale, _ := args["rationale"].(string)
		cmd := &model.FuncCommand{
			CmdID: "remove:" + id,
			Desc:  "Remove component " + id,
			Paths: []string{"geometry." + id},
			DoFn: func(m *model.AircraftModel) error {
				for i, w := range m.Geometry.Wings {
					if w.ID == id {
						m.Geometry.Wings = append(m.Geometry.Wings[:i], m.Geometry.Wings[i+1:]...)
						return nil
					}
				}
				return &DomainError{Code: ErrComponentNotFound, Message: fmt.Sprintf("component %q not found", id)}
			},
		}
		next, _, err := s.backend.CommitCommand(ctx, cmd, rationale)
		if err != nil {
			return toDomainResult(err)
		}
		s.notifyResourceUpdated("aperture://project/model")
		res, _ := TextResult(map[string]any{"revision_id": next.Revision, "removed_ids": []string{id}})
		return res

	case "optimize_run":
		return s.handleOptimizeRun(ctx, cur, args, progressToken)

	case "doe_sample":
		return s.handleDOESample(ctx, cur, args)

	case "sensitivity_analyze":
		return s.handleSensitivityAnalyze(ctx, cur, args)

	case "pareto_frontier_query":
		runID, _ := args["mdao_run_id"].(string)
		run, ok := s.cache.GetByRunID(runID)
		if !ok {
			return ErrorResult(&DomainError{Code: ErrJobNotFound, Message: fmt.Sprintf("mdao run %q not found", runID)})
		}
		res, _ := TextResult(map[string]any{"mdao_run_id": runID, "data": run.Payload})
		return res

	default:
		// Deterministic Wave 1 stub response carrying valid provenance for tools
		// awaiting Wave 2 cross-package solver wiring (aero/prop/flight/render/blueprint).
		seed := extractSeed(args)
		prov, cached := s.checkOrRecordProvenance(rev, "mcp."+desc.Name, args, seed)
		if cached != nil {
			res, _ := TextResult(cached.Payload)
			return res
		}
		payload := map[string]any{
			"provenance": prov,
			"tool":       desc.Name,
			"status":     "backend_wire_pending",
			"revision":   rev,
		}
		s.cache.Put(&CachedRun{
			RunID:      prov.RunID,
			CacheKey:   prov.CacheKey,
			SolverID:   prov.SolverID,
			RevisionID: rev,
			Seed:       seed,
			Payload:    payload,
			CreatedAt:  s.clock(),
		})
		res, _ := TextResult(payload)
		return res
	}
}

func (s *Server) handleWingUpsert(ctx context.Context, cur *model.AircraftModel, args map[string]any) *CallToolResult {
	id, _ := args["id"].(string)
	role, _ := args["role"].(string)
	rationale, _ := args["rationale"].(string)
	sym := true
	if symStr, ok := args["symmetry"].(string); ok && symStr == "none" {
		sym = false
	}
	incDeg := extractFloat(args["incidence_deg"])
	orig := extractVec3(args["origin_cad_m"])
	recomputeRef := true
	if v, ok := args["recompute_ref"].(bool); ok {
		recomputeRef = v
	}
	var secs []model.WingSection
	if rawSecs, ok := args["sections"].([]any); ok {
		for idx, item := range rawSecs {
			sm, _ := item.(map[string]any)
			spanM := extractFloat(sm["span_m"])
			chordM := extractFloat(sm["chord_m"])
			sweepDeg := extractFloat(sm["sweep_le_deg"])
			dihDeg := extractFloat(sm["dihedral_deg"])
			twistDeg := extractFloat(sm["twist_deg"])
			if math.IsNaN(sweepDeg) || math.IsInf(sweepDeg, 0) || sweepDeg < -84.0 || sweepDeg > 84.0 {
				return toDomainResult(&DomainError{
					Code:    ErrInvalidParameter,
					Message: fmt.Sprintf("wing_upsert: section %d sweep_le_deg=%.2f out of supported range [-84, 84]", idx, sweepDeg),
				})
			}
			if math.IsNaN(chordM) || math.IsInf(chordM, 0) || chordM <= 0 {
				return toDomainResult(&DomainError{
					Code:    ErrInvalidParameter,
					Message: fmt.Sprintf("wing_upsert: section %d chord_m=%.3f must be positive", idx, chordM),
				})
			}
			if idx > 0 && spanM <= secs[idx-1].SpanY {
				return toDomainResult(&DomainError{
					Code:    ErrInvalidParameter,
					Message: fmt.Sprintf("wing_upsert: section %d span_m=%.3f must strictly exceed previous %.3f", idx, spanM, secs[idx-1].SpanY),
				})
			}
			afID, _ := sm["airfoil_id"].(string)
			afSpec, afErr := parseAirfoilID(afID)
			if afErr != nil {
				return toDomainResult(afErr)
			}
			secs = append(secs, model.WingSection{
				SpanY:     spanM,
				Chord:     chordM,
				SweepRad:  sweepDeg * math.Pi / 180.0,
				SweepFrac: 0.0,
				Dihedral:  dihDeg * math.Pi / 180.0,
				TwistRad:  twistDeg * math.Pi / 180.0,
				Airfoil:   afSpec,
			})
		}
	}
	spec := model.WingSpec{
		ID:        id,
		Name:      id,
		Role:      role,
		Symmetric: sym,
		OriginCAD: orig,
		Incidence: incDeg * math.Pi / 180.0,
		Sections:  secs,
	}
	cmd := &model.FuncCommand{
		CmdID: "wing_upsert:" + id,
		Desc:  "Upsert wing " + id,
		Paths: []string{"geometry.wings[" + id + "]"},
		DoFn: func(m *model.AircraftModel) error {
			replaced := false
			for i := range m.Geometry.Wings {
				if m.Geometry.Wings[i].ID == id {
					m.Geometry.Wings[i] = spec
					replaced = true
					break
				}
			}
			if !replaced {
				m.Geometry.Wings = append(m.Geometry.Wings, spec)
			}
			if recomputeRef {
				RecomputeReferenceGeom(m)
			}
			return nil
		},
	}
	next, _, err := s.backend.CommitCommand(ctx, cmd, rationale)
	if err != nil {
		return toDomainResult(err)
	}
	s.notifyResourceUpdated("aperture://project/model")
	payload := map[string]any{
		"revision_id":   next.Revision,
		"component_id":  id,
		"section_count": len(secs),
		"reference": map[string]any{
			"s_ref_m2":       next.Ref.SRef,
			"b_ref_m":        next.Ref.BRef,
			"mac_m":          next.Ref.CRef,
			"moment_ref_cad": []float64{next.Ref.MRCCAD.X, next.Ref.MRCCAD.Y, next.Ref.MRCCAD.Z},
		},
	}
	if sfp, ok := s.backend.(interface {
		AttachSpatialFeedback(out map[string]any, m *model.AircraftModel, targetCompID string)
	}); ok {
		sfp.AttachSpatialFeedback(payload, next, id)
	}
	res, _ := TextResult(payload)
	return res
}

// parseAirfoilID normalizes and validates a user-supplied airfoil_id string into a
// valid model.AirfoilSpec supported by pkg/geom/airfoil.FromSpec.
func parseAirfoilID(raw string) (model.AirfoilSpec, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return model.AirfoilSpec{Type: "naca4", Code: "0012"}, nil
	}
	lower := strings.ToLower(trimmed)

	// Supercritical NASA SC(2) presets (e.g. "SC(2)-0714", "SC(2)-0610", "NASA SC(2)-0714").
	if strings.Contains(lower, "sc(2)") || strings.Contains(lower, "sc2") {
		return model.AirfoilSpec{Type: "sc2", Code: trimmed}, nil
	}

	// Supersonic biconvex or diamond presets (e.g. "biconvex", "biconvex-6%", "diamond-0.04").
	for _, kind := range []string{"biconvex", "diamond"} {
		if lower == kind || strings.HasPrefix(lower, kind+"-") || strings.HasPrefix(lower, kind+"_") || strings.HasPrefix(lower, kind+" ") {
			tc := 0.06
			rest := strings.TrimSpace(strings.TrimLeft(lower[len(kind):], "-_ "))
			if rest != "" {
				isPct := strings.HasSuffix(rest, "%")
				numStr := strings.TrimSuffix(rest, "%")
				v, err := strconv.ParseFloat(numStr, 64)
				if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
					return model.AirfoilSpec{}, &DomainError{
						Code:    ErrInvalidParameter,
						Message: fmt.Sprintf("wing_upsert: invalid %s thickness in airfoil_id %q", kind, raw),
					}
				}
				if isPct || v >= 1.0 {
					v /= 100.0
				}
				if v <= 0 || v >= 0.5 {
					return model.AirfoilSpec{}, &DomainError{
						Code:    ErrInvalidParameter,
						Message: fmt.Sprintf("wing_upsert: %s thickness ratio %.3f out of range (0, 0.5) in airfoil_id %q", kind, v, raw),
					}
				}
				tc = v
			}
			return model.AirfoilSpec{Type: kind, Code: trimmed, ThickMax: tc}, nil
		}
	}

	// Strip optional leading "NACA" prefix + separator(s).
	code := trimmed
	if len(code) >= 4 && strings.EqualFold(code[:4], "naca") {
		code = strings.TrimLeft(code[4:], " -_")
	}
	if isAllDigits(code) {
		switch len(code) {
		case 4:
			return model.AirfoilSpec{Type: "naca4", Code: code}, nil
		case 5:
			return model.AirfoilSpec{Type: "naca5", Code: code}, nil
		}
	}

	// NACA 6-series (e.g. "64A006", "NACA 64A006", "64-206", "65A210").
	upper := strings.ToUpper(code)
	if len(upper) >= 5 && upper[0] == '6' && upper[1] >= '3' && upper[1] <= '7' {
		tail := upper[2:]
		if len(tail) > 0 && (tail[0] == 'A' || tail[0] == '-') {
			tail = tail[1:]
		}
		if len(tail) >= 3 && len(tail) <= 4 && isAllDigits(tail) {
			tPct, err := strconv.Atoi(tail[len(tail)-2:])
			if err == nil && tPct > 0 && tPct < 40 {
				return model.AirfoilSpec{
					Type:     "naca6",
					Code:     "NACA" + upper,
					ThickMax: float64(tPct) / 100.0,
				}, nil
			}
		}
	}

	return model.AirfoilSpec{}, &DomainError{
		Code:        ErrInvalidParameter,
		Message:     fmt.Sprintf("wing_upsert: invalid airfoil_id %q (expected NACA 4-digit e.g. 2412, NACA 5-digit e.g. 23012, NACA 6-series e.g. 64A006, SC(2) supercritical, biconvex, or diamond)", raw),
		Remediation: "Provide a valid NACA 4/5/6-series code (with or without 'NACA ' prefix), SC(2)-0714/SC(2)-0610, biconvex, or diamond.",
	}
}

func isAllDigits(s string) bool {
	if len(s) == 0 {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// RecomputeReferenceGeom updates m.Ref (SRef, BRef, CRef/MAC, MRCCAD at 25% MAC)
// from the primary lifting wing, falling back to the primary fuselage midpoint for
// MRCCAD when no lifting wing is present.
func RecomputeReferenceGeom(m *model.AircraftModel) {
	if m == nil {
		return
	}
	type wingMetrics struct {
		area    float64
		span    float64
		mac     float64
		macLE   math3d.Vec3
		isMain  bool
		isVStab bool
	}
	computeWing := func(w model.WingSpec) (wingMetrics, bool) {
		if len(w.Sections) < 2 {
			return wingMetrics{}, false
		}
		var halfArea, macNum, macXNum, macYNum, macZNum float64
		curLE := w.OriginCAD
		prevLE := curLE
		for i, sec := range w.Sections {
			sinD, cosD := math.Sincos(sec.Dihedral)
			if i == 0 {
				curLE = math3d.Vec3{
					X: w.OriginCAD.X,
					Y: w.OriginCAD.Y + sec.SpanY*cosD,
					Z: w.OriginCAD.Z + sec.SpanY*sinD,
				}
				prevLE = curLE
				continue
			}
			prev := w.Sections[i-1]
			ds := sec.SpanY - prev.SpanY
			sweepFrac := sec.SweepFrac
			if sweepFrac == 0 {
				sweepFrac = 0.25
			}
			dxLE := ds*math.Tan(sec.SweepRad) + sweepFrac*(prev.Chord-sec.Chord)
			curLE = math3d.Vec3{
				X: prevLE.X + dxLE,
				Y: prevLE.Y + ds*cosD,
				Z: prevLE.Z + ds*sinD,
			}
			dy := math.Abs(ds)
			if dy > 1e-12 && prev.Chord > 1e-12 {
				c0, c1 := prev.Chord, sec.Chord
				segArea := 0.5 * (c0 + c1) * dy
				lam := c1 / c0
				segMAC := (2.0 / 3.0) * c0 * (1.0 + lam + lam*lam) / (1.0 + lam)
				etaMAC := (1.0 + 2.0*lam) / (3.0 * (1.0 + lam))
				leMAC := prevLE.Lerp(curLE, etaMAC)
				halfArea += segArea
				macNum += segArea * segMAC
				macXNum += segArea * leMAC.X
				macYNum += segArea * leMAC.Y
				macZNum += segArea * leMAC.Z
			}
			prevLE = curLE
		}
		if halfArea <= 1e-9 {
			return wingMetrics{}, false
		}
		mult := 1.0
		if w.Symmetric {
			mult = 2.0
		}
		halfSpan := math.Abs(w.Sections[len(w.Sections)-1].SpanY - w.Sections[0].SpanY)
		macLE := math3d.Vec3{
			X: macXNum / halfArea,
			Y: macYNum / halfArea,
			Z: macZNum / halfArea,
		}
		if w.Symmetric {
			macLE.Y = 0
		}
		roleLower := strings.ToLower(strings.TrimSpace(w.Role))
		return wingMetrics{
			area:    halfArea * mult,
			span:    halfSpan * mult,
			mac:     macNum / halfArea,
			macLE:   macLE,
			isMain:  roleLower == "main_wing",
			isVStab: roleLower == "vstab" || roleLower == "vtail",
		}, true
	}

	var best wingMetrics
	found := false
	for _, w := range m.Geometry.Wings {
		wm, ok := computeWing(w)
		if !ok {
			continue
		}
		if !found {
			best = wm
			found = true
			continue
		}
		// Prefer main_wing over other roles, and non-vstab over vstab; break ties by area.
		if wm.isMain != best.isMain {
			if wm.isMain {
				best = wm
			}
			continue
		}
		if wm.isVStab != best.isVStab {
			if !wm.isVStab {
				best = wm
			}
			continue
		}
		if wm.area > best.area {
			best = wm
		}
	}

	if found && best.area > 1e-6 && best.span > 1e-6 && best.mac > 1e-6 {
		m.Ref.SRef = best.area
		m.Ref.BRef = best.span
		m.Ref.CRef = best.mac
		m.Ref.MRCCAD = math3d.Vec3{
			X: best.macLE.X + 0.25*best.mac,
			Y: best.macLE.Y,
			Z: best.macLE.Z,
		}
		return
	}

	// Fuselage midpoint fallback when no lifting wing exists.
	var bestFuse *model.FuselageSpec
	bestLen := -1.0
	for i := range m.Geometry.Fuselages {
		f := &m.Geometry.Fuselages[i]
		if len(f.Sections) < 2 {
			continue
		}
		l := math.Abs(f.Sections[len(f.Sections)-1].StationX - f.Sections[0].StationX)
		if l > bestLen {
			bestLen = l
			bestFuse = f
		}
	}
	if bestFuse != nil && bestLen > 1e-6 {
		s0 := bestFuse.Sections[0]
		s1 := bestFuse.Sections[len(bestFuse.Sections)-1]
		m.Ref.MRCCAD = math3d.Vec3{
			X: bestFuse.OriginCAD.X + 0.5*(s0.StationX+s1.StationX),
			Y: bestFuse.OriginCAD.Y,
			Z: bestFuse.OriginCAD.Z + 0.5*(s0.CenterZ+s1.CenterZ),
		}
	}
}

func extractFloat(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case float32:
		return float64(x)
	case int:
		return float64(x)
	case int64:
		return float64(x)
	default:
		return 0
	}
}

func extractVec3(v any) math3d.Vec3 {
	switch arr := v.(type) {
	case []any:
		if len(arr) >= 3 {
			return math3d.Vec3{
				X: extractFloat(arr[0]),
				Y: extractFloat(arr[1]),
				Z: extractFloat(arr[2]),
			}
		}
	case []float64:
		if len(arr) >= 3 {
			return math3d.Vec3{X: arr[0], Y: arr[1], Z: arr[2]}
		}
	}
	return math3d.Vec3{}
}

func (s *Server) handleOptimizeRun(ctx context.Context, cur *model.AircraftModel, args map[string]any, progressToken any) *CallToolResult {
	alg, _ := args["algorithm"].(string)
	seed := extractSeed(args)
	maxEvals := 25
	if me, ok := args["max_evaluations"].(float64); ok && me > 0 {
		maxEvals = int(me)
	}
	prov, cached := s.checkOrRecordProvenance(cur.Revision, "mdao."+alg, args, seed)
	if cached != nil {
		res, _ := TextResult(cached.Payload)
		return res
	}

	// Use built-in Ref-1 Wing Opt Smoke fixture evaluator when running standalone in Wave 1.
	prob, _, err := mdao.Ref1WingOptSmoke(seed)
	if err != nil {
		return ErrorResult(&DomainError{Code: ErrInvalidParameter, Message: err.Error()})
	}
	prob.ProgressFn = func(ev model.ProgressEvent) {
		s.emitProgress(progressToken, float64(ev.Completed), float64(ev.Total), ev.Stage)
	}

	var optRes mdao.OptResult
	switch alg {
	case "nelder_mead":
		optRes, err = mdao.OptimizeNelderMead(ctx, prob, nil, mdao.NelderMeadConfig{MaxEvals: maxEvals, Seed: seed})
	case "powell":
		optRes, err = mdao.OptimizePowell(ctx, prob, nil, mdao.PowellConfig{MaxEvals: maxEvals, Seed: seed})
	case "de", "jade":
		optRes, err = mdao.OptimizeDE(ctx, prob, mdao.DEConfig{MaxEvals: maxEvals, JADE: alg == "jade", Seed: seed})
	case "nsga2":
		optRes, err = mdao.OptimizeNSGA2(ctx, prob, mdao.NSGA2Config{MaxEvals: maxEvals, Seed: seed})
	default:
		optRes, err = mdao.OptimizeEGO(ctx, prob, mdao.EGOConfig{InitSamples: min(10, max(4, maxEvals/2)), MaxEvals: maxEvals, Seed: seed})
	}
	if err != nil {
		return ErrorResult(&DomainError{Code: ErrJobCancelled, Message: err.Error()})
	}

	payload := map[string]any{
		"provenance":     prov,
		"algorithm":      optRes.Algorithm,
		"converged":      optRes.Converged,
		"evaluations":    optRes.Evaluations,
		"feasible_count": optRes.FeasibleCount,
		"best_design": map[string]any{
			"x":        optRes.Best.X,
			"metrics":  optRes.Best.Metrics,
			"feasible": optRes.Best.Feasible,
		},
		"pareto_size":  len(optRes.Pareto),
		"artifact_uri": "aperture://runs/" + prov.RunID + "/mdao",
	}
	s.cache.Put(&CachedRun{
		RunID:      prov.RunID,
		CacheKey:   prov.CacheKey,
		SolverID:   prov.SolverID,
		RevisionID: cur.Revision,
		Seed:       seed,
		Payload:    payload,
		CreatedAt:  s.clock(),
	})
	res, _ := TextResult(payload)
	return res
}

func (s *Server) handleDOESample(ctx context.Context, cur *model.AircraftModel, args map[string]any) *CallToolResult {
	method, _ := args["method"].(string)
	n := 16
	if nf, ok := args["sample_count"].(float64); ok && nf > 0 {
		n = int(nf)
	}
	seed := extractSeed(args)
	var samples [][]float64
	if method == "sobol" {
		samples = mdao.SobolSequence(n, 2)
	} else {
		samples = mdao.LatinHypercube(n, 2, seed, 20)
	}
	prov, _ := s.checkOrRecordProvenance(cur.Revision, "mdao.doe."+method, args, seed)
	payload := map[string]any{
		"provenance":   prov,
		"method":       method,
		"sample_count": len(samples),
		"samples":      samples,
		"artifact_uri": "aperture://runs/" + prov.RunID + "/mdao",
	}
	s.cache.Put(&CachedRun{
		RunID:      prov.RunID,
		CacheKey:   prov.CacheKey,
		SolverID:   prov.SolverID,
		RevisionID: cur.Revision,
		Seed:       seed,
		Payload:    payload,
		CreatedAt:  s.clock(),
	})
	res, _ := TextResult(payload)
	return res
}

func (s *Server) handleSensitivityAnalyze(ctx context.Context, cur *model.AircraftModel, args map[string]any) *CallToolResult {
	method, _ := args["method"].(string)
	seed := extractSeed(args)
	prob, _, err := mdao.Ref1WingOptSmoke(seed)
	if err != nil {
		return ErrorResult(&DomainError{Code: ErrInvalidParameter, Message: err.Error()})
	}
	var entries []mdao.SensitivityEntry
	if method == "sobol_global" {
		entries, err = mdao.SobolSensitivity(ctx, prob, 32, "aero.ld_cruise")
	} else {
		entries, err = mdao.LocalSensitivity(ctx, prob, []float64{0.5, 0.5}, "aero.ld_cruise", 1e-3)
	}
	if err != nil {
		return ErrorResult(&DomainError{Code: ErrSolverNonConv, Message: err.Error()})
	}
	prov, _ := s.checkOrRecordProvenance(cur.Revision, "mdao.sensitivity."+method, args, seed)
	payload := map[string]any{
		"provenance":   prov,
		"method":       method,
		"entries":      entries,
		"artifact_uri": "aperture://runs/" + prov.RunID + "/mdao",
	}
	res, _ := TextResult(payload)
	return res
}

func (s *Server) checkOrRecordProvenance(rev model.RevisionID, solverID string, cfg map[string]any, seed uint64) (model.RunProvenance, *CachedRun) {
	hash, _ := model.ComputeProvenanceHash(model.ProvenanceInput{
		AircraftRev:   rev,
		SolverID:      solverID,
		SolverVersion: s.version,
		SolverConfig:  cfg,
		Seed:          seed,
	})
	if hit, ok := s.cache.GetByKey(hash); ok {
		return model.RunProvenance{
			RunID:         hit.RunID,
			CacheKey:      hit.CacheKey,
			AircraftRev:   hit.RevisionID,
			SolverID:      hit.SolverID,
			SolverVersion: s.version,
			Seed:          hit.Seed,
			ComputedAtUTC: hit.CreatedAt.Format(time.RFC3339),
		}, hit
	}
	runID := fmt.Sprintf("run_%06d", s.runSeq.Add(1))
	return model.RunProvenance{
		RunID:         runID,
		CacheKey:      hash,
		AircraftRev:   rev,
		SolverID:      solverID,
		SolverVersion: s.version,
		Seed:          seed,
		ComputedAtUTC: s.clock().Format(time.RFC3339),
	}, nil
}

func (s *Server) notifyResourceUpdated(uri string) {
	s.mu.RLock()
	subscribed := s.subs[uri]
	s.mu.RUnlock()
	if subscribed {
		s.emit(Notification{
			Method: "notifications/resources/updated",
			Params: map[string]any{"uri": uri},
		})
	}
}

func extractSeed(args map[string]any) uint64 {
	if execMap, ok := args["execution"].(map[string]any); ok {
		if sf, ok := execMap["seed"].(float64); ok && sf >= 0 {
			return uint64(sf)
		}
	}
	if sf, ok := args["seed"].(float64); ok && sf >= 0 {
		return uint64(sf)
	}
	return 42
}

func toDomainResult(err error) *CallToolResult {
	if de, ok := err.(*DomainError); ok {
		return ErrorResult(de)
	}
	return ErrorResult(&DomainError{Code: ErrInvalidParameter, Message: err.Error()})
}
