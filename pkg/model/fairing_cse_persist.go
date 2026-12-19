package model

import (
	"errors"
	"fmt"
)

// ContourVertexMeta stores per-vertex curve continuity and cubic Bezier tangent
// handle metadata aligned by index with FuselageSection.ContourYZ.
// Mirrors Gongjang-core/pkg/ui/cse.ContourVertexMeta with identical JSON tags
// while keeping pkg/model headless and UI-free.
type ContourVertexMeta struct {
	HardCorner    bool       `json:"hard_corner,omitempty"`
	HasInTangent  bool       `json:"has_in_tangent,omitempty"`
	HasOutTangent bool       `json:"has_out_tangent,omitempty"`
	TangentIn     [2]float64 `json:"tangent_in,omitempty"`
	TangentOut    [2]float64 `json:"tangent_out,omitempty"`
}

// CSEUnderlaySpec persists the calibrated full-canvas CSE reference image
// backdrop configuration inside AircraftModel.Geometry.
type CSEUnderlaySpec struct {
	Enabled      bool    `json:"enabled,omitempty"`
	ImagePath    string  `json:"image_path,omitempty"`
	WorldWidthM  float64 `json:"world_width_m,omitempty"`
	WorldHeightM float64 `json:"world_height_m,omitempty"`
	CenterYM     float64 `json:"center_y_m,omitempty"`
	CenterZM     float64 `json:"center_z_m,omitempty"`
	Opacity      float64 `json:"opacity,omitempty"`
	Scale        float64 `json:"scale,omitempty"`
	FlipH        bool    `json:"flip_h,omitempty"`
	FlipV        bool    `json:"flip_v,omitempty"`
}

// KarmanFairingSpec defines a persisted parametric wing-body Karman fairing
// and fillet loft stored directly in AircraftModel.Geometry.Fairings.
type KarmanFairingSpec struct {
	ID                string  `json:"id"`
	WingID            string  `json:"wing_id"`
	FuselageID        string  `json:"fuselage_id"`
	Side              int     `json:"side,omitempty"`           // +1 starboard, -1 port, 0 both if symmetric
	ForwardExtensionM float64 `json:"forward_extension_m"`      // Forward nose blend ahead of wing root LE (m)
	AftExtensionM     float64 `json:"aft_extension_m"`          // Aft tail blend behind wing root TE (m)
	FilletRadiusM     float64 `json:"fillet_radius_m"`          // Outboard fillet blend radius onto wing (m)
	VerticalBlendM    float64 `json:"vertical_blend_m"`         // Vertical blend height on fuselage wall (m)
	AxialStations     int     `json:"axial_stations,omitempty"` // Longitudinal loft rings (default 24)
	ProfilePoints     int     `json:"profile_points,omitempty"` // Points per cross-section ring (default 20)
	BlendPower        float64 `json:"blend_power,omitempty"`    // Cross-section fillet fullness exponent (default 2.0)
	ComponentID       uint32  `json:"component_id,omitempty"`   // Mesh component ID tag
	SurfaceID         uint32  `json:"surface_id,omitempty"`     // Mesh surface ID tag
}

// UpsertKarmanFairingCommand creates an Undo-safe model.Command that inserts or
// replaces spec in AircraftModel.Geometry.Fairings by ID.
func UpsertKarmanFairingCommand(spec KarmanFairingSpec) Command {
	var (
		prevFairings []KarmanFairingSpec
		captured     bool
	)
	return &FuncCommand{
		CmdID: fmt.Sprintf("upsert-karman-fairing-%s", spec.ID),
		Desc:  fmt.Sprintf("Apply Karman Fairing %s", spec.ID),
		Paths: []string{"geometry.fairings"},
		DoFn: func(m *AircraftModel) error {
			if m == nil {
				return errors.New("model: nil AircraftModel")
			}
			if !captured {
				prevFairings = append([]KarmanFairingSpec(nil), m.Geometry.Fairings...)
				captured = true
			}
			for i := range m.Geometry.Fairings {
				if m.Geometry.Fairings[i].ID == spec.ID {
					m.Geometry.Fairings[i] = spec
					return nil
				}
			}
			m.Geometry.Fairings = append(m.Geometry.Fairings, spec)
			return nil
		},
		UndoFn: func(m *AircraftModel) error {
			if m == nil {
				return errors.New("model: nil AircraftModel")
			}
			m.Geometry.Fairings = append([]KarmanFairingSpec(nil), prevFairings...)
			return nil
		},
	}
}

// DeleteKarmanFairingCommand creates an Undo-safe model.Command that removes
// fairingID from AircraftModel.Geometry.Fairings.
func DeleteKarmanFairingCommand(fairingID string) Command {
	var (
		prevFairings []KarmanFairingSpec
		captured     bool
	)
	return &FuncCommand{
		CmdID: fmt.Sprintf("delete-karman-fairing-%s", fairingID),
		Desc:  fmt.Sprintf("Delete Karman Fairing %s", fairingID),
		Paths: []string{"geometry.fairings"},
		DoFn: func(m *AircraftModel) error {
			if m == nil {
				return errors.New("model: nil AircraftModel")
			}
			if !captured {
				prevFairings = append([]KarmanFairingSpec(nil), m.Geometry.Fairings...)
				captured = true
			}
			next := make([]KarmanFairingSpec, 0, len(m.Geometry.Fairings))
			for _, f := range m.Geometry.Fairings {
				if f.ID != fairingID {
					next = append(next, f)
				}
			}
			m.Geometry.Fairings = next
			return nil
		},
		UndoFn: func(m *AircraftModel) error {
			if m == nil {
				return errors.New("model: nil AircraftModel")
			}
			m.Geometry.Fairings = append([]KarmanFairingSpec(nil), prevFairings...)
			return nil
		},
	}
}
