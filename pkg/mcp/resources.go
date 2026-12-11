package mcp

import (
	"context"
	"fmt"
	"strings"

	"github.com/Ingeniumware/aperture/pkg/model"
)

// ResourceDescriptor describes a concrete MCP resource.
type ResourceDescriptor struct {
	URI         string `json:"uri"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	MimeType    string `json:"mimeType,omitempty"`
}

// ResourceTemplate describes an MCP URI template.
type ResourceTemplate struct {
	URITemplate string `json:"uriTemplate"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	MimeType    string `json:"mimeType,omitempty"`
}

// ResourceContent is returned by resources/read.
type ResourceContent struct {
	URI      string `json:"uri"`
	MimeType string `json:"mimeType,omitempty"`
	Text     string `json:"text,omitempty"`
	Blob     string `json:"blob,omitempty"`
}

// StaticResources returns the built-in static aperture:// resource list.
func StaticResources() []ResourceDescriptor {
	return []ResourceDescriptor{
		{URI: "aperture://project/model", Name: "Active Aircraft Model", Description: "Canonical JSON of active AircraftModel at HEAD RevisionID", MimeType: "application/json"},
		{URI: "aperture://project/mass", Name: "Project Mass & CG", Description: "Current mass breakdown, 3D CG, and inertia tensor", MimeType: "application/json"},
		{URI: "aperture://project/revisions", Name: "Revision History", Description: "Immutable revision DAG and named snapshots", MimeType: "application/json"},
		{URI: "aperture://standards/mil-std-1797a", Name: "MIL-STD-1797A Criteria", Description: "Machine-readable Level 1/2/3 flying qualities criteria tables", MimeType: "application/json"},
		{URI: "aperture://standards/far-25", Name: "FAR Part 25 Criteria", Description: "FAR 25 V-n gust/maneuver, OEI climb, and flutter margin rules", MimeType: "application/json"},
		{URI: "aperture://library/airfoils", Name: "Airfoil Library", Description: "Validated built-in airfoil catalog (NACA, SC(2), biconvex)", MimeType: "application/json"},
		{URI: "aperture://library/reference-aircraft", Name: "Reference Aircraft Library", Description: "Validated V&V reference aircraft (C172, B747-100, F-16 TP-1538, HALE UAV)", MimeType: "application/json"},
	}
}

// ResourceTemplates returns the parameterized aperture:// URI templates.
func ResourceTemplates() []ResourceTemplate {
	return []ResourceTemplate{
		{URITemplate: "aperture://project/revisions/{rev_id}", Name: "Aircraft Snapshot by Revision", MimeType: "application/json"},
		{URITemplate: "aperture://runs/{run_id}/summary", Name: "Solver Run Summary", MimeType: "application/json"},
		{URITemplate: "aperture://runs/{run_id}/polars", Name: "Aerodynamic Polars", MimeType: "application/json"},
		{URITemplate: "aperture://runs/{run_id}/eigenmodes", Name: "6-DOF Eigenmodes & (A,B,C,D)", MimeType: "application/json"},
		{URITemplate: "aperture://runs/{run_id}/mdao", Name: "MDAO Optimization Archive", MimeType: "application/json"},
		{URITemplate: "aperture://tdp/{rev_id}/manifest", Name: "MIL-DTL-31000B TDP Manifest", MimeType: "application/json"},
		{URITemplate: "aperture://tdp/{rev_id}/dfm-report", Name: "DFM Release Gate Audit", MimeType: "application/json"},
		{URITemplate: "aperture://tdp/{rev_id}/bom", Name: "Production Bill of Materials", MimeType: "text/csv"},
		{URITemplate: "aperture://tdp/{rev_id}/sheets/{id}", Name: "Production Drawing Sheet", MimeType: "application/json"},
		{URITemplate: "aperture://library/airfoils/{name}", Name: "Airfoil Specification", MimeType: "application/json"},
		{URITemplate: "aperture://library/reference-aircraft/{id}", Name: "Reference Aircraft Specification", MimeType: "application/json"},
	}
}

func (s *Server) readResource(ctx context.Context, uri string) ([]ResourceContent, error) {
	if !strings.HasPrefix(uri, "aperture://") {
		return nil, &RPCError{Code: CodeInvalidParams, Message: fmt.Sprintf("unsupported resource scheme in %q", uri)}
	}
	path := strings.TrimPrefix(uri, "aperture://")

	encodeJSON := func(v any) ([]ResourceContent, error) {
		raw, err := model.CanonicalJSON(v)
		if err != nil {
			return nil, err
		}
		return []ResourceContent{{URI: uri, MimeType: "application/json", Text: string(raw)}}, nil
	}

	switch path {
	case "project/model":
		m, _, err := s.backend.CurrentModel(ctx)
		if err != nil {
			return nil, &RPCError{Code: CodeInternalError, Message: err.Error()}
		}
		return encodeJSON(m)

	case "project/mass":
		m, _, err := s.backend.CurrentModel(ctx)
		if err != nil {
			return nil, &RPCError{Code: CodeInternalError, Message: err.Error()}
		}
		total := 0.0
		for _, item := range m.MassItems {
			total += item.MassKg
		}
		return encodeJSON(map[string]any{
			"revision_id":   m.Revision,
			"total_mass_kg": total,
			"items":         m.MassItems,
		})

	case "project/revisions":
		revs := s.backend.ListRevisions(ctx)
		return encodeJSON(map[string]any{"revisions": revs})

	case "standards/mil-std-1797a":
		return encodeJSON(map[string]any{
			"standard": "MIL-STD-1797A",
			"short_period": map[string]any{
				"cat_a_level1_zeta": []float64{0.35, 1.30},
				"cat_b_level1_zeta": []float64{0.30, 2.00},
				"cat_a_level1_cap":  []float64{0.28, 3.60},
			},
			"phugoid": map[string]any{"level1_zeta_min": 0.04},
			"dutch_roll": map[string]any{
				"cat_a_level1_zeta_min":      0.19,
				"cat_a_level1_zeta_wn_min":   0.35,
				"cat_a_level1_wn_min_rad_s":  1.0,
			},
			"roll_subsidence": map[string]any{"class_iv_cat_a_level1_tr_max_s": 1.0},
			"spiral":          map[string]any{"cat_a_level1_t2_min_s": 12.0},
		})

	case "standards/far-25":
		return encodeJSON(map[string]any{
			"standard":                "14 CFR Part 25",
			"n_limit_pos_min":         2.5,
			"n_limit_neg":             -1.0,
			"ultimate_safety_factor":  1.5,
			"flutter_margin_vd_ratio": 1.15,
			"oei_second_seg_gradient": map[string]float64{"2_engine": 0.024, "3_engine": 0.027, "4_engine": 0.030},
		})

	case "library/airfoils":
		return encodeJSON(map[string]any{
			"airfoils": []string{"NACA0012", "NACA2412", "NACA64A210", "NASA-SC(2)-0714", "BICONVEX-06"},
		})

	case "library/reference-aircraft":
		return encodeJSON(map[string]any{
			"reference_aircraft": []map[string]string{
				{"id": "c172", "name": "Ref-1 Cessna 172 / Navion (GA)", "source": "Roskam / Nelson"},
				{"id": "b747_100", "name": "Ref-2 Boeing 747-100 / NASA CRM (Transonic Transport)", "source": "NASA CR-2144"},
				{"id": "f16_tp1538", "name": "Ref-3 F-16 Fighting Falcon (RSS Supersonic Fighter)", "source": "NASA TP-1538"},
				{"id": "hale_uav", "name": "Ref-4 High-Aspect-Ratio HALE UAV", "source": "Goland / Low-Re"},
			},
		})
	}

	// Parameterized run resources: runs/{run_id}/...
	if strings.HasPrefix(path, "runs/") {
		parts := strings.SplitN(strings.TrimPrefix(path, "runs/"), "/", 2)
		if len(parts) == 2 {
			runID := parts[0]
			if run, ok := s.cache.GetByRunID(runID); ok {
				return encodeJSON(map[string]any{
					"run_id":      run.RunID,
					"cache_key":   run.CacheKey,
					"solver_id":   run.SolverID,
					"revision_id": run.RevisionID,
					"seed":        run.Seed,
					"section":     parts[1],
					"data":        run.Payload,
				})
			}
			return nil, &RPCError{Code: CodeInvalidParams, Message: fmt.Sprintf("run %q not found", runID)}
		}
	}

	// Parameterized TDP resources: tdp/{rev_id}/{manifest|dfm-report|bom|sheets/{id}}
	if strings.HasPrefix(path, "tdp/") {
		parts := strings.SplitN(strings.TrimPrefix(path, "tdp/"), "/", 2)
		if len(parts) == 2 {
			revID, sub := parts[0], parts[1]
			if sub == "bom" {
				return []ResourceContent{{
					URI:      uri,
					MimeType: "text/csv",
					Text:     "part_number,name,qty,material_spec,mass_kg,process_routing\n",
				}}, nil
			}
			return encodeJSON(map[string]any{
				"revision_id": revID,
				"tdp_section": sub,
				"standard":    "MIL-DTL-31000B",
				"status":      "ready",
			})
		}
	}

	return nil, &RPCError{Code: CodeInvalidParams, Message: fmt.Sprintf("unknown resource URI %q", uri)}
}
