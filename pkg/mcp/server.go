package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/bom"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/cad"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	cadbom "github.com/NullPunktsystems/Gongjang-core/pkg/cad/bom"
	"github.com/NullPunktsystems/Gongjang-core/pkg/fastjson"
	"github.com/NullPunktsystems/Gongjang-core/pkg/license"
	"github.com/NullPunktsystems/Gongjang-core/pkg/mcpcore"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var withSessionID = mcpcore.WithSessionID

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

type cachedToolsListEntry struct {
	epoch  uint64
	result map[string]any
}

// Server implements the MCP 2025-03-26 JSON-RPC 2.0 protocol engine backed by
// Gongjang-core/pkg/mcpcore.Server.
type Server struct {
	core                  *mcpcore.Server
	name                  string
	version               string
	backend               EngineBackend
	cache                 *RunCache
	clock                 func() time.Time
	humanMode             bool
	allowLocalCLIDispatch bool

	mu              sync.RWMutex
	runSeq          atomic.Uint64
	vehicleSys      *vehicleSystemsRuntime
	toolsListEpoch  atomic.Uint64
	cachedToolsList atomic.Pointer[cachedToolsListEntry]
}

type compiledCatalogEntry struct {
	desc ToolDescriptor
	spec mcpcore.ToolSpec
}

var (
	compiledCatalogOnce    sync.Once
	compiledCatalogEntries []compiledCatalogEntry
)

func getCompiledCatalogEntries() []compiledCatalogEntry {
	compiledCatalogOnce.Do(func() {
		descs := ToolSchemaRegistry()
		entries := make([]compiledCatalogEntry, len(descs))
		for i, d := range descs {
			schemaRaw, _ := fastjson.Marshal(d.InputSchema)
			entries[i] = compiledCatalogEntry{
				desc: d,
				spec: mcpcore.ToolSpec{
					Name:        d.Name,
					Description: d.Description,
					InputSchema: schemaRaw,
					Annotations: map[string]any{
						"readOnlyHint":    d.Annotations.ReadOnlyHint,
						"destructiveHint": d.Annotations.DestructiveHint,
						"idempotentHint":  d.Annotations.IdempotentHint,
						"openWorldHint":   d.Annotations.OpenWorldHint,
					},
				},
			}
		}
		compiledCatalogEntries = entries
	})
	return compiledCatalogEntries
}

func (s *Server) invalidateToolsListCache() {
	s.toolsListEpoch.Add(1)
	s.cachedToolsList.Store(nil)
}

// NewServer creates a fully registered Aperture MCP server with all domain tools,
// aperture:// resources, and industrial prompt templates.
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
	var beforeCall func(ctx context.Context, toolName string, args json.RawMessage) *RPCError
	if !cfg.AllowLocalCLIDispatch {
		beforeCall = func(_ context.Context, _ string, _ json.RawMessage) *RPCError {
			if err := evalgate.CheckFeature(license.FeatureMCP); err != nil {
				st := evalgate.Active()
				return &RPCError{
					Code:    CodeLicenseRequired,
					Message: fmt.Sprintf("%s: %v", st.Code, err),
				}
			}
			return nil
		}
	}
	coreSrv := mcpcore.NewServer(mcpcore.ServerConfig{
		Name:    cfg.Name,
		Version: cfg.Version,
		ServerInfo: map[string]any{
			"mode": cfg.Backend.Mode(),
		},
		Budget: mcpcore.BudgetConfig{
			MaxConcurrentJobs: cfg.Budget.MaxConcurrentJobs,
			DefaultTimeout:    cfg.Budget.DefaultTimeout,
			MaxTimeout:        cfg.Budget.MaxTimeout,
		},
		HumanMode:         cfg.HumanMode,
		BeforeToolCall:    beforeCall,
		ProgressURIPrefix: "aperture://runs/",
	})
	s := &Server{
		core:                  coreSrv,
		name:                  cfg.Name,
		version:               cfg.Version,
		backend:               cfg.Backend,
		cache:                 NewRunCache(512),
		clock:                 cfg.Clock,
		humanMode:             cfg.HumanMode,
		allowLocalCLIDispatch: cfg.AllowLocalCLIDispatch,
	}
	s.registerCatalog()
	return s
}

func (s *Server) registerCatalog() {
	for _, entry := range getCompiledCatalogEntries() {
		d := entry.desc
		var opts []mcpcore.ToolOption
		if d.Risk == RiskCompute {
			opts = append(opts, mcpcore.Async())
		}
		_ = s.core.RegisterTool(entry.spec, func(ctx context.Context, rawArgs json.RawMessage) (any, error) {
			var args map[string]any
			if len(rawArgs) > 0 {
				if err := fastjson.Unmarshal(rawArgs, &args); err != nil {
					return nil, &RPCError{Code: CodeInvalidParams, Message: "invalid tools/call arguments: " + err.Error()}
				}
			}
			if args == nil {
				args = map[string]any{}
			}
			if err := ValidateToolArgs(d, args); err != nil {
				return ErrorResult(&DomainError{Code: ErrInvalidParameter, Message: err.Error()}), nil
			}
			return s.executeToolSync(ctx, d, args), nil
		}, opts...)
	}
	for _, res := range StaticResources() {
		r := res
		_ = s.core.RegisterResource(r, func(ctx context.Context, uri string) ([]ResourceContent, error) {
			if rpcErr := s.checkMCPLicense(); rpcErr != nil {
				return nil, rpcErr
			}
			return s.readResource(ctx, uri)
		})
	}
	for _, tmpl := range ResourceTemplates() {
		t := tmpl
		_ = s.core.RegisterResourceTemplate(t, func(ctx context.Context, uri string, _ map[string]string) ([]ResourceContent, error) {
			if rpcErr := s.checkMCPLicense(); rpcErr != nil {
				return nil, rpcErr
			}
			return s.readResource(ctx, uri)
		})
	}
	for _, pr := range BuiltinPrompts() {
		p := pr
		_ = s.core.RegisterPrompt(p, func(_ context.Context, args map[string]string) (*PromptGetResult, error) {
			if rpcErr := s.checkMCPLicense(); rpcErr != nil {
				return nil, rpcErr
			}
			return renderPrompt(p.Name, args)
		})
	}
}

func (s *Server) checkMCPLicense() *RPCError {
	if s.allowLocalCLIDispatch {
		return nil
	}
	if err := evalgate.CheckFeature(license.FeatureMCP); err != nil {
		st := evalgate.Active()
		return &RPCError{
			Code:    CodeLicenseRequired,
			Message: fmt.Sprintf("%s: %v", st.Code, err),
		}
	}
	return nil
}

// SetNotifier binds a transport-level notification callback (for progress & resource updates).
func (s *Server) SetNotifier(fn func(Notification)) {
	s.core.SetNotifier(fn)
}

// Shutdown cancels all in-flight requests and async jobs cleanly.
func (s *Server) Shutdown() {
	s.core.Shutdown()
}

// HandleRaw parses a single JSON-RPC 2.0 request frame and returns the response
// (or nil for notifications).
func (s *Server) HandleRaw(ctx context.Context, raw []byte) (*Response, error) {
	return s.core.HandleRaw(ctx, raw), nil
}

// HandleRequest dispatches a parsed JSON-RPC 2.0 request or notification.
func (s *Server) HandleRequest(ctx context.Context, req *Request) *Response {
	if req != nil && req.Method == "tools/list" && len(req.ID) > 0 {
		ep := s.toolsListEpoch.Load()
		if cached := s.cachedToolsList.Load(); cached != nil && cached.epoch == ep {
			return &Response{
				JSONRPC: "2.0",
				ID:      req.ID,
				Result:  cached.result,
			}
		}
		resp := s.core.HandleRequest(ctx, req)
		if resp != nil && resp.Error == nil {
			if m, ok := resp.Result.(map[string]any); ok && s.toolsListEpoch.Load() == ep {
				s.cachedToolsList.Store(&cachedToolsListEntry{epoch: ep, result: m})
			}
		}
		return resp
	}
	return s.core.HandleRequest(ctx, req)
}

func (s *Server) executeToolSync(ctx context.Context, desc ToolDescriptor, args map[string]any) *CallToolResult {
	// Job utilities do not require an open aircraft model.
	switch desc.Name {
	case "job_status":
		id, _ := args["job_id"].(string)
		rec, ok := s.core.Jobs().Get(id)
		if !ok {
			return ErrorResult(&DomainError{Code: ErrJobNotFound, Message: fmt.Sprintf("job %q not found", id)})
		}
		res, _ := TextResult(rec)
		return res

	case "job_cancel":
		id, _ := args["job_id"].(string)
		ok := s.core.Jobs().Cancel(id)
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
		return s.handleOptimizeRun(ctx, cur, args)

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
		if rRes, handled := handleResearchMCPTool(cur, desc.Name, args); handled {
			return rRes
		}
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
