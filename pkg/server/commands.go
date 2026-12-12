package server

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	radarbridge "github.com/NullPunktsystems/Aperture/pkg/radar/bridge"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
)

// builtinRefTemplates lists the canonical reference aircraft seeded in
// integrated singleplayer mode and with --seed-refs.
var builtinRefTemplates = []struct {
	ID       string
	Template string
	Name     string
}{
	{ID: "c172", Template: "c172", Name: "Cessna 172S Skyhawk"},
	{ID: "b747", Template: "b747", Name: "Boeing 747-100"},
	{ID: "f16", Template: "f16", Name: "F-16 Fighting Falcon (NASA TP-1538)"},
	{ID: "hale", Template: "hale", Name: "HALE Reconnaissance UAV"},
	{ID: "5thgen", Template: "5thgen", Name: "5th-Gen Low-Observable Stealth Fighter"},
}

// buildTemplateModel constructs a finalized AircraftModel from a known template name.
func buildTemplateModel(template, customName, customDesc string) (*model.AircraftModel, error) {
	var ac *model.AircraftModel
	var err error
	switch strings.ToLower(strings.TrimSpace(template)) {
	case "", "c172":
		ac, err = refdata.Ref1C172()
	case "b747", "b747_100", "nasa_crm":
		ac, err = refdata.Ref2B747()
	case "f16", "f16_tp1538":
		ac, err = refdata.Ref3F16()
	case "hale", "hale_uav":
		ac, err = refdata.Ref4HALE()
	case "5thgen", "5thgen_stealth":
		ac, err = radarbridge.Build5thGenStealthFighter()
	default:
		return nil, fmt.Errorf("unknown aircraft template %q (supported: c172, b747, f16, hale, 5thgen)", template)
	}
	if err != nil {
		return nil, err
	}
	if customName != "" {
		ac.Meta.Name = customName
	}
	if customDesc != "" {
		ac.Meta.Description = customDesc
	}
	if err := ac.Finalize(); err != nil {
		return nil, err
	}
	return ac, nil
}

// buildCommand converts a wire CommandEnvelope into an atomic model.Command.
func buildCommand(env CommandEnvelope) (model.Command, error) {
	op := strings.TrimSpace(env.Op)
	if op == "" {
		return nil, fmt.Errorf("command op is required")
	}
	desc := env.Description
	if desc == "" {
		desc = op
	}

	switch op {
	case "set_wing_sweep":
		var p struct {
			WingID       string   `json:"wing_id"`
			SweepDeg     *float64 `json:"sweep_deg"`
			SweepRad     *float64 `json:"sweep_rad"`
			SectionIndex *int     `json:"section_index"`
		}
		if err := json.Unmarshal(env.Payload, &p); err != nil {
			return nil, fmt.Errorf("invalid set_wing_sweep payload: %w", err)
		}
		var targetRad float64
		switch {
		case p.SweepRad != nil:
			targetRad = *p.SweepRad
		case p.SweepDeg != nil:
			targetRad = *p.SweepDeg * math.Pi / 180.0
		default:
			return nil, fmt.Errorf("set_wing_sweep requires sweep_deg or sweep_rad")
		}
		if math.IsNaN(targetRad) || math.IsInf(targetRad, 0) || math.Abs(targetRad) > 1.45 {
			return nil, fmt.Errorf("sweep angle out of physical range")
		}
		return &model.FuncCommand{
			CmdID: "cmd:set_wing_sweep",
			Desc:  desc,
			Paths: []string{"geometry.wings.sections.sweep_rad"},
			DoFn: func(m *model.AircraftModel) error {
				idx := findWingIndex(m, p.WingID)
				if idx < 0 {
					return fmt.Errorf("wing %q not found", p.WingID)
				}
				w := &m.Geometry.Wings[idx]
				if len(w.Sections) == 0 {
					return fmt.Errorf("wing %q has no sections", w.ID)
				}
				if p.SectionIndex != nil {
					si := *p.SectionIndex
					if si < 0 || si >= len(w.Sections) {
						return fmt.Errorf("section_index %d out of range [0,%d)", si, len(w.Sections))
					}
					w.Sections[si].SweepRad = targetRad
				} else if len(w.Sections) == 1 {
					w.Sections[0].SweepRad = targetRad
				} else {
					for i := 1; i < len(w.Sections); i++ {
						w.Sections[i].SweepRad = targetRad
					}
				}
				return nil
			},
		}, nil

	case "set_wing_span":
		var p struct {
			WingID string  `json:"wing_id"`
			SpanM  float64 `json:"span_m"`
		}
		if err := json.Unmarshal(env.Payload, &p); err != nil {
			return nil, fmt.Errorf("invalid set_wing_span payload: %w", err)
		}
		if p.SpanM <= 0.1 || math.IsNaN(p.SpanM) || math.IsInf(p.SpanM, 0) {
			return nil, fmt.Errorf("span_m must be > 0.1")
		}
		return &model.FuncCommand{
			CmdID: "cmd:set_wing_span",
			Desc:  desc,
			Paths: []string{"geometry.wings.sections.span_y", "ref.b_ref", "ref.s_ref"},
			DoFn: func(m *model.AircraftModel) error {
				idx := findWingIndex(m, p.WingID)
				if idx < 0 {
					return fmt.Errorf("wing %q not found", p.WingID)
				}
				w := &m.Geometry.Wings[idx]
				if len(w.Sections) < 2 {
					return fmt.Errorf("wing %q requires at least 2 sections", w.ID)
				}
				oldSemi := w.Sections[len(w.Sections)-1].SpanY
				newSemi := p.SpanM
				if w.Symmetric {
					newSemi = 0.5 * p.SpanM
				}
				if oldSemi > 1e-6 {
					scale := newSemi / oldSemi
					for i := range w.Sections {
						w.Sections[i].SpanY *= scale
					}
				} else {
					w.Sections[len(w.Sections)-1].SpanY = newSemi
				}
				if idx == 0 || w.Role == "main_wing" {
					oldB := m.Ref.BRef
					m.Ref.BRef = p.SpanM
					if oldB > 1e-6 {
						m.Ref.SRef *= p.SpanM / oldB
					}
				}
				return nil
			},
		}, nil

	case "set_wing_chord":
		var p struct {
			WingID    string   `json:"wing_id"`
			RootChord *float64 `json:"root_chord_m"`
			TipChord  *float64 `json:"tip_chord_m"`
		}
		if err := json.Unmarshal(env.Payload, &p); err != nil {
			return nil, fmt.Errorf("invalid set_wing_chord payload: %w", err)
		}
		if p.RootChord == nil && p.TipChord == nil {
			return nil, fmt.Errorf("set_wing_chord requires root_chord_m or tip_chord_m")
		}
		if p.RootChord != nil && (math.IsNaN(*p.RootChord) || math.IsInf(*p.RootChord, 0) || *p.RootChord <= 0.05) {
			return nil, fmt.Errorf("root_chord_m must be finite and > 0.05")
		}
		if p.TipChord != nil && (math.IsNaN(*p.TipChord) || math.IsInf(*p.TipChord, 0) || *p.TipChord <= 0.05) {
			return nil, fmt.Errorf("tip_chord_m must be finite and > 0.05")
		}
		return &model.FuncCommand{
			CmdID: "cmd:set_wing_chord",
			Desc:  desc,
			Paths: []string{"geometry.wings.sections.chord", "ref.c_ref", "ref.s_ref"},
			DoFn: func(m *model.AircraftModel) error {
				idx := findWingIndex(m, p.WingID)
				if idx < 0 {
					return fmt.Errorf("wing %q not found", p.WingID)
				}
				w := &m.Geometry.Wings[idx]
				if len(w.Sections) < 2 {
					return fmt.Errorf("wing %q requires at least 2 sections", w.ID)
				}
				if p.RootChord != nil {
					if *p.RootChord <= 0.05 {
						return fmt.Errorf("root_chord_m must be > 0.05")
					}
					w.Sections[0].Chord = *p.RootChord
				}
				if p.TipChord != nil {
					if *p.TipChord <= 0.05 {
						return fmt.Errorf("tip_chord_m must be > 0.05")
					}
					w.Sections[len(w.Sections)-1].Chord = *p.TipChord
				}
				if idx == 0 || w.Role == "main_wing" {
					c0 := w.Sections[0].Chord
					c1 := w.Sections[len(w.Sections)-1].Chord
					m.Ref.CRef = 0.5 * (c0 + c1)
					m.Ref.SRef = m.Ref.BRef * m.Ref.CRef
				}
				return nil
			},
		}, nil

	case "set_wing_dihedral":
		var p struct {
			WingID      string   `json:"wing_id"`
			DihedralDeg *float64 `json:"dihedral_deg"`
			DihedralRad *float64 `json:"dihedral_rad"`
		}
		if err := json.Unmarshal(env.Payload, &p); err != nil {
			return nil, fmt.Errorf("invalid set_wing_dihedral payload: %w", err)
		}
		var targetRad float64
		switch {
		case p.DihedralRad != nil:
			targetRad = *p.DihedralRad
		case p.DihedralDeg != nil:
			targetRad = *p.DihedralDeg * math.Pi / 180.0
		default:
			return nil, fmt.Errorf("set_wing_dihedral requires dihedral_deg or dihedral_rad")
		}
		if math.IsNaN(targetRad) || math.IsInf(targetRad, 0) || math.Abs(targetRad) > math.Pi {
			return nil, fmt.Errorf("dihedral angle out of physical range")
		}
		return &model.FuncCommand{
			CmdID: "cmd:set_wing_dihedral",
			Desc:  desc,
			Paths: []string{"geometry.wings.sections.dihedral_rad"},
			DoFn: func(m *model.AircraftModel) error {
				idx := findWingIndex(m, p.WingID)
				if idx < 0 {
					return fmt.Errorf("wing %q not found", p.WingID)
				}
				w := &m.Geometry.Wings[idx]
				for i := range w.Sections {
					w.Sections[i].Dihedral = targetRad
				}
				return nil
			},
		}, nil

	case "set_wing_airfoil":
		var p struct {
			WingID string            `json:"wing_id"`
			Spec   model.AirfoilSpec `json:"airfoil"`
		}
		if err := json.Unmarshal(env.Payload, &p); err != nil {
			return nil, fmt.Errorf("invalid set_wing_airfoil payload: %w", err)
		}
		if p.Spec.Type == "" {
			p.Spec.Type = "naca4"
		}
		return &model.FuncCommand{
			CmdID: "cmd:set_wing_airfoil",
			Desc:  desc,
			Paths: []string{"geometry.wings.sections.airfoil"},
			DoFn: func(m *model.AircraftModel) error {
				idx := findWingIndex(m, p.WingID)
				if idx < 0 {
					return fmt.Errorf("wing %q not found", p.WingID)
				}
				for i := range m.Geometry.Wings[idx].Sections {
					m.Geometry.Wings[idx].Sections[i].Airfoil = p.Spec
				}
				return nil
			},
		}, nil

	case "set_meta":
		var p struct {
			Name           *string  `json:"name"`
			Description    *string  `json:"description"`
			Classification *string  `json:"classification"`
			Author         *string  `json:"author"`
			Tags           []string `json:"tags"`
		}
		if err := json.Unmarshal(env.Payload, &p); err != nil {
			return nil, fmt.Errorf("invalid set_meta payload: %w", err)
		}
		return &model.FuncCommand{
			CmdID: "cmd:set_meta",
			Desc:  desc,
			Paths: []string{"meta"},
			DoFn: func(m *model.AircraftModel) error {
				if p.Name != nil {
					m.Meta.Name = *p.Name
				}
				if p.Description != nil {
					m.Meta.Description = *p.Description
				}
				if p.Classification != nil {
					m.Meta.Classification = *p.Classification
				}
				if p.Author != nil {
					m.Meta.Author = *p.Author
				}
				if p.Tags != nil {
					m.Meta.Tags = append([]string(nil), p.Tags...)
				}
				return nil
			},
		}, nil

	case "set_ref_geom":
		var p struct {
			SRef *float64 `json:"s_ref"`
			BRef *float64 `json:"b_ref"`
			CRef *float64 `json:"c_ref"`
		}
		if err := json.Unmarshal(env.Payload, &p); err != nil {
			return nil, fmt.Errorf("invalid set_ref_geom payload: %w", err)
		}
		if p.SRef != nil && (math.IsNaN(*p.SRef) || math.IsInf(*p.SRef, 0) || *p.SRef <= 0) {
			return nil, fmt.Errorf("s_ref must be finite and > 0")
		}
		if p.BRef != nil && (math.IsNaN(*p.BRef) || math.IsInf(*p.BRef, 0) || *p.BRef <= 0) {
			return nil, fmt.Errorf("b_ref must be finite and > 0")
		}
		if p.CRef != nil && (math.IsNaN(*p.CRef) || math.IsInf(*p.CRef, 0) || *p.CRef <= 0) {
			return nil, fmt.Errorf("c_ref must be finite and > 0")
		}
		return &model.FuncCommand{
			CmdID: "cmd:set_ref_geom",
			Desc:  desc,
			Paths: []string{"ref"},
			DoFn: func(m *model.AircraftModel) error {
				if p.SRef != nil && *p.SRef > 0 {
					m.Ref.SRef = *p.SRef
				}
				if p.BRef != nil && *p.BRef > 0 {
					m.Ref.BRef = *p.BRef
				}
				if p.CRef != nil && *p.CRef > 0 {
					m.Ref.CRef = *p.CRef
				}
				return nil
			},
		}, nil

	case "set_structure":
		var p struct {
			NLimitPos    *float64 `json:"n_limit_pos"`
			NLimitNeg    *float64 `json:"n_limit_neg"`
			SafetyFactor *float64 `json:"safety_factor"`
			MaterialSpec *string  `json:"material_spec"`
		}
		if err := json.Unmarshal(env.Payload, &p); err != nil {
			return nil, fmt.Errorf("invalid set_structure payload: %w", err)
		}
		if p.NLimitPos != nil && (math.IsNaN(*p.NLimitPos) || math.IsInf(*p.NLimitPos, 0) || *p.NLimitPos <= 0) {
			return nil, fmt.Errorf("n_limit_pos must be finite and > 0")
		}
		if p.NLimitNeg != nil && (math.IsNaN(*p.NLimitNeg) || math.IsInf(*p.NLimitNeg, 0)) {
			return nil, fmt.Errorf("n_limit_neg must be finite")
		}
		if p.SafetyFactor != nil && (math.IsNaN(*p.SafetyFactor) || math.IsInf(*p.SafetyFactor, 0) || *p.SafetyFactor <= 0) {
			return nil, fmt.Errorf("safety_factor must be finite and > 0")
		}
		return &model.FuncCommand{
			CmdID: "cmd:set_structure",
			Desc:  desc,
			Paths: []string{"structure"},
			DoFn: func(m *model.AircraftModel) error {
				if p.NLimitPos != nil {
					m.Structure.NLimitPos = *p.NLimitPos
				}
				if p.NLimitNeg != nil {
					m.Structure.NLimitNeg = *p.NLimitNeg
				}
				if p.SafetyFactor != nil {
					m.Structure.SafetyFactor = *p.SafetyFactor
				}
				if p.MaterialSpec != nil {
					m.Structure.MaterialSpec = *p.MaterialSpec
				}
				return nil
			},
		}, nil

	case "replace_model":
		var next model.AircraftModel
		if err := json.Unmarshal(env.Payload, &next); err != nil {
			return nil, fmt.Errorf("invalid replace_model payload: %w", err)
		}
		return &model.FuncCommand{
			CmdID: "cmd:replace_model",
			Desc:  desc,
			Paths: []string{"*"},
			DoFn: func(m *model.AircraftModel) error {
				cp, err := next.Clone()
				if err != nil {
					return err
				}
				*m = *cp
				return nil
			},
		}, nil

	default:
		return nil, fmt.Errorf("unsupported command op %q", op)
	}
}

func findWingIndex(m *model.AircraftModel, wingID string) int {
	if len(m.Geometry.Wings) == 0 {
		return -1
	}
	if wingID == "" {
		for i, w := range m.Geometry.Wings {
			if w.Role == "main_wing" {
				return i
			}
		}
		return 0
	}
	for i, w := range m.Geometry.Wings {
		if w.ID == wingID || w.Name == wingID || w.Role == wingID {
			return i
		}
	}
	return -1
}
