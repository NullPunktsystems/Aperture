package livebackend

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/cinderflaer/aperture/pkg/hardware"
	"github.com/cinderflaer/aperture/pkg/mcp"
	"github.com/cinderflaer/aperture/pkg/model"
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
	catStr, _ := args["category"].(string)
	catStr = strings.TrimSpace(strings.ToLower(catStr))
	var entries []hardware.CatalogEntry
	if catStr != "" {
		entries = hardware.ByCategory(hardware.Category(catStr))
	} else {
		entries = hardware.Catalog()
	}
	return map[string]any{
		"category": catStr,
		"count":    len(entries),
		"entries":  entries,
	}, nil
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

	return map[string]any{
		"revision_id":    m.Revision,
		"item_count":     len(layout.Items),
		"fuel_fraction":  layout.FuelFraction,
		"items":          layout.Items,
		"built_up_mass":  massRep,
		"coupled_deltas": deltas,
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

	return map[string]any{
		"revision_id":    m.Revision,
		"packaging":      packRep,
		"built_up_mass":  massRep,
		"coupled_deltas": deltas,
	}, nil
}
