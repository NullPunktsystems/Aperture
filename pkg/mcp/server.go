package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/bom"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/cad"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/radar/lidar"
	cadbom "github.com/NullPunktsystems/Gongjang-core/pkg/cad/bom"
	"github.com/NullPunktsystems/Gongjang-core/pkg/license"
	"github.com/NullPunktsystems/Gongjang-core/pkg/mcpcore"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// CodeLicenseRequired is the JSON-RPC 2.0 application error code returned when
// tools/call is invoked without a valid Nullpunkt license authorizing MCP.
const CodeLicenseRequired = -32001

// ServerConfig configures an Aperture MCP Server instance.
type ServerConfig struct {
	Name                  string
	Version               string
	Backend               EngineBackend
	Budget                BudgetConfig
	Clock                 func() time.Time
	HumanMode             bool
	AllowLocalCLIDispatch bool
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
	clock                 func() time.Time
	humanMode             bool
	allowLocalCLIDispatch bool

	mu          sync.RWMutex
	subs        map[string]bool
	inFlight    map[inFlightKey]map[uint64]context.CancelFunc
	inFlightSeq atomic.Uint64
	notifyFn    func(Notification)
	runSeq      atomic.Uint64
	initialized atomic.Bool
	vehicleSys  *vehicleSystemsRuntime
	uiPlaySrv   *mcpcore.Server
	uiPlayTools map[string]bool
	pluginSrv   *mcpcore.Server
	pluginTools map[string]bool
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
		clock:                 cfg.Clock,
		humanMode:             cfg.HumanMode,
		allowLocalCLIDispatch: cfg.AllowLocalCLIDispatch,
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
	if req == nil {
		return &Response{
			JSONRPC: "2.0",
			Error:   &RPCError{Code: CodeInvalidRequest, Message: "invalid JSON-RPC 2.0 request: nil request"},
		}
	}
	if ctx == nil {
		ctx = context.Background()
	}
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
	if req == nil {
		return
	}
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
		s.mu.RLock()
		tools := make([]ToolDescriptor, len(s.tools))
		copy(tools, s.tools)
		s.mu.RUnlock()
		return map[string]any{"tools": tools}, nil

	case "tools/call":
		if !s.allowLocalCLIDispatch {
			if err := evalgate.CheckFeature(license.FeatureMCP); err != nil {
				st := evalgate.Active()
				return nil, &RPCError{
					Code:    CodeLicenseRequired,
					Message: fmt.Sprintf("%s: %v", st.Code, err),
				}
			}
		}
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
		s.mu.RLock()
		desc, ok := s.toolMap[p.Name]
		s.mu.RUnlock()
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
	if s.isUIPlayTool(desc.Name) {
		return s.callUIPlayTool(ctx, desc.Name, args)
	}
	if s.isPluginTool(desc.Name) {
		return s.callPluginTool(ctx, desc.Name, args)
	}
	// Handle async execution option if requested explicitly.
	// Detach from the synchronous JSON-RPC request cancellation so the background job
	// outlives HandleRequest's defer cancel() while remaining cancellable via job_cancel/Shutdown.
	if execMap, ok := args["execution"].(map[string]any); ok {
		if mode, _ := execMap["mode"].(string); mode == "async" && desc.Risk == RiskCompute {
			jobParent := context.WithoutCancel(ctx)
			rec, err := s.jobs.Submit(jobParent, desc.Name, 0, progressToken, s.emitProgress, func(jctx context.Context, report func(float64, float64, string)) (*CallToolResult, error) {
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
		if ac == nil {
			return ErrorResult(&DomainError{Code: ErrBackendUnavailable, Message: "backend returned nil model on project_create"})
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
	if cur == nil {
		return ErrorResult(&DomainError{Code: ErrProjectNotOpen, Message: "no active aircraft model"})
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

	case "lidar_stealth_analyze":
		coatingID, _ := args["coating_id"].(string)
		sensorName, _ := args["sensor_preset"].(string)
		weatherName, _ := args["weather"].(string)
		stepDeg := extractFloat(args["azimuth_step_deg"])
		elevDeg := extractFloat(args["elevation_deg"])
		selfShadow, _ := args["enable_self_shadowing"].(bool)

		sensor := lidar.PresetTactical1064()
		switch strings.ToLower(strings.TrimSpace(sensorName)) {
		case "automotive_905", "905":
			sensor = lidar.PresetAutomotive905()
		case "eyesafe_1550", "1550":
			sensor = lidar.PresetEyeSafe1550()
		}
		atmoSpec := lidar.AtmospherePreset(lidar.WeatherCondition(strings.ToLower(strings.TrimSpace(weatherName))))
		summary, lErr := lidar.ComputeAircraftLiDARStealth(cur, coatingID, lidar.DetectionConfig{
			Sensor:              sensor,
			Atmosphere:          atmoSpec,
			AzimuthStepDeg:      stepDeg,
			ElevationDeg:        elevDeg,
			EnableSelfShadowing: selfShadow,
		})
		if lErr != nil {
			return toDomainResult(lErr)
		}
		res, _ := TextResult(summary)
		return res

	case "import_step_inspect":
		stepText, _ := args["step_text"].(string)
		path, _ := args["path"].(string)
		var (
			summary *cad.STEPImportSummary
			sErr    error
		)
		if strings.TrimSpace(stepText) != "" {
			summary, sErr = cad.InspectSTEPBytes([]byte(stepText))
		} else if strings.TrimSpace(path) != "" {
			summary, sErr = cad.InspectSTEPFile(path)
		} else {
			return toDomainResult(&DomainError{
				Code:    ErrInvalidParameter,
				Message: "import_step_inspect requires step_text or path",
			})
		}
		if sErr != nil {
			return toDomainResult(&DomainError{
				Code:    ErrInvalidParameter,
				Message: sErr.Error(),
			})
		}
		res, _ := TextResult(summary)
		return res

	case "check_assembly_clash":
		minClearanceMM := 5.0
		if _, has := args["min_clearance_mm"]; has {
			minClearanceMM = extractFloat(args["min_clearance_mm"])
		}
		rep, cErr := cad.CheckAircraftAssemblyClash(cur, minClearanceMM)
		if cErr != nil {
			return toDomainResult(&DomainError{
				Code:    ErrInvalidParameter,
				Message: cErr.Error(),
			})
		}
		res, _ := TextResult(rep)
		return res

	case "export_airframe_bom":
		format, _ := args["format"].(string)
		format = strings.ToLower(strings.TrimSpace(format))
		if format == "" {
			format = "json"
		}
		rep, bErr := bom.BuildAircraftCoreBOM(cur)
		if bErr != nil {
			return toDomainResult(&DomainError{
				Code:    ErrInvalidParameter,
				Message: bErr.Error(),
			})
		}
		switch format {
		case "json":
			res, _ := TextResult(rep)
			return res
		case "csv":
			res, _ := TextResult(map[string]any{
				"format":             "csv",
				"sha256":             rep.SHA256,
				"total_unique_parts": rep.TotalUniqueParts,
				"total_quantity":     rep.TotalQuantity,
				"total_mass_kg":      rep.TotalMassKG,
				"content":            cadbom.FormatCSV(rep),
			})
			return res
		case "md":
			res, _ := TextResult(map[string]any{
				"format":             "md",
				"sha256":             rep.SHA256,
				"total_unique_parts": rep.TotalUniqueParts,
				"total_quantity":     rep.TotalQuantity,
				"total_mass_kg":      rep.TotalMassKG,
				"content":            cadbom.FormatMarkdown(rep),
			})
			return res
		default:
			return toDomainResult(&DomainError{
				Code:    ErrInvalidParameter,
				Message: fmt.Sprintf("export_airframe_bom: unsupported format %q (expected json, csv, or md)", format),
			})
		}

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
						RecomputeReferenceGeom(m)
						return nil
					}
				}
				for i, f := range m.Geometry.Fuselages {
					if f.ID == id {
						m.Geometry.Fuselages = append(m.Geometry.Fuselages[:i], m.Geometry.Fuselages[i+1:]...)
						RecomputeReferenceGeom(m)
						return nil
					}
				}
				for i, n := range m.Geometry.Nacelles {
					if n.ID == id {
						m.Geometry.Nacelles = append(m.Geometry.Nacelles[:i], m.Geometry.Nacelles[i+1:]...)
						return nil
					}
				}
				for i, st := range m.Geometry.Stores {
					if st.ID == id {
						m.Geometry.Stores = append(m.Geometry.Stores[:i], m.Geometry.Stores[i+1:]...)
						return nil
					}
				}
				for i, p := range m.Propulsion {
					if p.ID == id {
						m.Propulsion = append(m.Propulsion[:i], m.Propulsion[i+1:]...)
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
