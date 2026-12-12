package livebackend

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/mcp"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

func (lb *LiveBackend) getOrInitHardware(m *model.AircraftModel) *hardware.HardwareLayout {
	lb.mu.Lock()
	defer lb.mu.Unlock()
	if lb.activeHardware == nil {
		lb.activeHardware = hardware.DefaultLayoutForModel(m)
	}
	return lb.activeHardware.Clone()
}

// HardwareCount returns the number of placed hardware items without triggering
// lazy default layout initialization.
func (lb *LiveBackend) HardwareCount() int {
	lb.mu.RLock()
	defer lb.mu.RUnlock()
	if lb.activeHardware == nil {
		return 0
	}
	return len(lb.activeHardware.Items)
}

func (lb *LiveBackend) setActiveHardware(layout *hardware.HardwareLayout) {
	lb.mu.Lock()
	defer lb.mu.Unlock()
	if layout == nil {
		lb.activeHardware = nil
		return
	}
	lb.activeHardware = layout.Clone()
}

// ReplaceHardwareJSON updates the backend's active hardware layout from a JSON payload
// fetched from a live IDE session.
func (lb *LiveBackend) ReplaceHardwareJSON(raw json.RawMessage) error {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		lb.setActiveHardware(nil)
		return nil
	}
	var layout hardware.HardwareLayout
	if err := json.Unmarshal(raw, &layout); err != nil {
		return err
	}
	if layout.Items == nil {
		layout.Items = []hardware.HardwareItem{}
	}
	lb.setActiveHardware(&layout)
	return nil
}

func (lb *LiveBackend) handleHardwareCatalog(_ context.Context, _ *model.AircraftModel, args map[string]any) (any, error) {
	catStr := strings.TrimSpace(strings.ToLower(stringArg(args, "category")))
	mfgFilter := strings.TrimSpace(strings.ToLower(stringArg(args, "manufacturer")))
	ataFilter := strings.TrimSpace(strings.ToLower(stringArg(args, "ata_chapter")))
	storeFilter := strings.TrimSpace(strings.ToLower(stringArg(args, "store_type")))
	queryFilter := strings.TrimSpace(strings.ToLower(stringArg(args, "query")))

	allEntries := hardware.Catalog()
	catCounts := make(map[string]int, 7)
	for _, e := range allEntries {
		catCounts[string(e.Category)]++
	}

	var base []hardware.CatalogEntry
	if catStr != "" {
		base = hardware.ByCategory(hardware.Category(catStr))
	} else {
		base = allEntries
	}

	entries := make([]hardware.CatalogEntry, 0, len(base))
	for _, e := range base {
		if mfgFilter != "" && !strings.Contains(strings.ToLower(e.Manufacturer), mfgFilter) {
			continue
		}
		if ataFilter != "" && !strings.Contains(strings.ToLower(e.ATAChapter), ataFilter) {
			continue
		}
		if storeFilter != "" && !strings.Contains(strings.ToLower(e.StoreType), storeFilter) {
			continue
		}
		if queryFilter != "" {
			haystack := strings.ToLower(strings.Join([]string{
				e.ID,
				e.Name,
				e.Manufacturer,
				e.TypicalAircraft,
				e.StoreType,
				e.ATAChapter,
				string(e.NozzleStyle),
			}, " "))
			if !strings.Contains(haystack, queryFilter) {
				continue
			}
		}
		entries = append(entries, e)
	}

	return map[string]any{
		"category":            catStr,
		"count":               len(entries),
		"total_catalog_count": len(allEntries),
		"category_counts":     catCounts,
		"entries":             entries,
	}, nil
}

func stringArg(args map[string]any, key string) string {
	v, _ := args[key].(string)
	return v
}

func buildAddedCatalogSpec(catID string) map[string]any {
	entry, ok := hardware.Lookup(catID)
	if !ok {
		return nil
	}
	spec := map[string]any{
		"catalog_id":   entry.ID,
		"name":         entry.Name,
		"manufacturer": entry.Manufacturer,
		"category":     string(entry.Category),
		"mount":        string(entry.Mount),
		"dimensions_m": []float64{entry.LengthM, entry.WidthM, entry.HeightM},
		"dry_mass_kg":  entry.DryMassKg,
	}
	if entry.ATAChapter != "" {
		spec["ata_chapter"] = entry.ATAChapter
	}
	if entry.StoreType != "" {
		spec["store_type"] = entry.StoreType
	}
	if entry.Category == hardware.CategoryEngine {
		dryKN := entry.DryThrustKN
		if dryKN <= 0 {
			dryKN = entry.ThrustSLkN
		}
		spec["dry_thrust_kn"] = dryKN
		if entry.ABThrustKN > 0 {
			spec["ab_thrust_kn"] = entry.ABThrustKN
		}
		if entry.NozzleStyle != "" {
			spec["nozzle_style"] = string(entry.NozzleStyle)
		}
		if est := turbineCycleSummaryForCatalogEntry(entry); est != nil {
			spec["turbine_cycle_estimate"] = est
		}
	}
	return spec
}

func turbineCycleSummaryForCatalogEntry(e hardware.CatalogEntry) map[string]any {
	isGasTurbine := e.Category == hardware.CategoryEngine &&
		e.NozzleStyle != hardware.NozzlePistonProp &&
		(e.CombustorTempK > 0 || e.OPR > 0 || e.MassFlowKgS > 0 || e.DryThrustKN > 0)
	if !isGasTurbine {
		return nil
	}
	diam := 0.5 * (e.WidthM + e.HeightM)
	if diam <= 0 {
		diam = e.WidthM
	}
	est := hardware.EstimateCycleFromTurbineParams(hardware.TurbineCycleParams{
		DiameterM:      diam,
		BPR:            e.BPR,
		LPCStages:      e.LPCStages,
		HPCStages:      e.HPCStages,
		CombustorTempK: e.CombustorTempK,
		Afterburner:    e.ABThrustKN > e.DryThrustKN || e.ABTempK > 0,
		ABTempK:        e.ABTempK,
	})
	return turbineEstimateMap(est)
}

func turbineEstimateMap(est hardware.TurbineCycleEstimate) map[string]any {
	return map[string]any{
		"dry_thrust_kn":      est.DryThrustKN,
		"ab_thrust_kn":       est.ABThrustKN,
		"dry_mass_kg":        est.DryMassKg,
		"length_m":           est.LengthM,
		"opr":                est.OPR,
		"fpr":                est.FPR,
		"mass_flow_kg_s":     est.MassFlowKgS,
		"tsfc_dry_g_kn_s":    est.TSFCDry,
		"tsfc_ab_g_kn_s":     est.TSFCAB,
		"specific_thrust_ns": est.SpecificThrust,
	}
}

func (lb *LiveBackend) handleHardwareLayout(_ context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	layout := lb.getOrInitHardware(m)
	if fRaw, ok := args["fuel_fraction"]; ok {
		ff := floatArg(map[string]any{"v": fRaw}, "v", layout.FuelFraction)
		if ff < 0 {
			ff = 0
		} else if ff > 1 {
			ff = 1
		}
		layout.FuelFraction = ff
		for i := range layout.Items {
			layout.Items[i].FuelFraction = ff
		}
	}
	mach := floatArg(args, "mach", 0.85)
	matID, _ := args["material_id"].(string)

	massRep := hardware.ComputeBuiltUpMass(m, layout, matID)
	deltas := hardware.ComputeCoupledDeltas(m, layout, mach)
	rt := computeRichTelemetry(m, layout)

	return map[string]any{
		"revision_id":               m.Revision,
		"item_count":                len(layout.Items),
		"fuel_fraction":             layout.FuelFraction,
		"items":                     layout.Items,
		"built_up_mass":             massRep,
		"coupled_deltas":            deltas,
		"component_envelopes":       rt.ComponentEnvelopes,
		"hardware_clearances":       rt.HardwareClearances,
		"plumbing_summary":          rt.PlumbingSummary,
		"propulsion_airflow_report": rt.PropulsionAirflowReport,
		"feasibility_summary":       rt.FeasibilitySummary,
	}, nil
}

func (lb *LiveBackend) handleHardwarePlaceOrMove(_ context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	layout := lb.getOrInitHardware(m)
	action, _ := args["action"].(string)
	action = strings.TrimSpace(strings.ToLower(action))
	id, _ := args["id"].(string)
	id = strings.TrimSpace(id)
	catID, _ := args["catalog_id"].(string)
	catID = strings.TrimSpace(catID)

	if action == "" {
		if catID != "" {
			action = "add"
		} else if _, ok := args["fuel_fraction"]; ok && id == "" {
			action = "set_fuel"
		} else {
			action = "move"
		}
	}

	switch action {
	case "add":
		if catID == "" {
			return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: "hardware_place_or_move(action=add) requires catalog_id"}
		}
		pos := vec3Arg(args, "position_cad")
		sym, _ := args["symmetric"].(bool)
		if _, err := layout.AddFromCatalog(catID, id, pos, sym); err != nil {
			return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: err.Error()}
		}

	case "move":
		if id == "" {
			return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: "hardware_place_or_move(action=move) requires id"}
		}
		it := layout.Find(id)
		if it == nil {
			return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: fmt.Sprintf("hardware item %q not found", id)}
		}
		if _, hasPos := args["position_cad"]; hasPos {
			it.PositionCAD = vec3Arg(args, "position_cad")
		} else if _, hasDelta := args["delta_m"]; hasDelta {
			it.PositionCAD = it.PositionCAD.Add(vec3Arg(args, "delta_m"))
		} else {
			return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: "hardware_place_or_move(action=move) requires position_cad or delta_m"}
		}
		if sym, ok := args["symmetric"].(bool); ok {
			it.Symmetric = sym
		}

	case "remove":
		if id == "" {
			return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: "hardware_place_or_move(action=remove) requires id"}
		}
		if !layout.Remove(id) {
			return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: fmt.Sprintf("hardware item %q not found", id)}
		}

	case "clear_all":
		layout.Clear()

	case "set_fuel":
		ff := floatArg(args, "fuel_fraction", 1.0)
		if ff < 0 {
			ff = 0
		} else if ff > 1 {
			ff = 1
		}
		layout.FuelFraction = ff
		for i := range layout.Items {
			layout.Items[i].FuelFraction = ff
		}

	case "set_symmetric":
		if id == "" {
			return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: "hardware_place_or_move(action=set_symmetric) requires id"}
		}
		it := layout.Find(id)
		if it == nil {
			return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: fmt.Sprintf("hardware item %q not found", id)}
		}
		sym, _ := args["symmetric"].(bool)
		it.Symmetric = sym

	default:
		return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: fmt.Sprintf("unknown hardware_place_or_move action %q", action)}
	}

	lb.setActiveHardware(layout)
	mach := floatArg(args, "mach", 0.85)
	packRep := hardware.AuditPackaging(m, layout)
	massRep := hardware.ComputeBuiltUpMass(m, layout, "")
	deltas := hardware.ComputeCoupledDeltas(m, layout, mach)

	targetID := id
	if action == "add" && targetID == "" && len(layout.Items) > 0 {
		targetID = layout.Items[len(layout.Items)-1].ID
	}
	out := map[string]any{
		"revision_id":    m.Revision,
		"action":         action,
		"item_count":     len(layout.Items),
		"fuel_fraction":  layout.FuelFraction,
		"items":          layout.Items,
		"packaging":      packRep,
		"built_up_mass":  massRep,
		"coupled_deltas": deltas,
	}
	if action == "add" {
		if addedSpec := buildAddedCatalogSpec(catID); addedSpec != nil {
			out["added_spec"] = addedSpec
		}
	}
	attachSpatialFeedback(out, buildSpatialFeedback(m, layout, targetID))
	return out, nil
}

func (lb *LiveBackend) handleHardwareAuditPackaging(_ context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	layout := lb.getOrInitHardware(m)
	clearanceM := floatArg(args, "clearance_m", 0.01)
	if clearanceM < 0 {
		clearanceM = 0
	}
	mach := floatArg(args, "mach", 0.85)
	matID, _ := args["material_id"].(string)

	packRep := hardware.AuditPackagingWithClearance(m, layout, clearanceM)
	massRep := hardware.ComputeBuiltUpMass(m, layout, matID)
	deltas := hardware.ComputeCoupledDeltas(m, layout, mach)
	rt := computeRichTelemetry(m, layout)

	return map[string]any{
		"revision_id":               m.Revision,
		"packaging":                 packRep,
		"built_up_mass":             massRep,
		"coupled_deltas":            deltas,
		"hardware_clearances":       rt.HardwareClearances,
		"propulsion_airflow_report": rt.PropulsionAirflowReport,
		"feasibility_summary":       rt.FeasibilitySummary,
	}, nil
}
