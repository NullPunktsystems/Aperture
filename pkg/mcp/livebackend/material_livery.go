package livebackend

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"image/color"
	"os"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/livery"
	aeromats "github.com/NullPunktsystems/Aperture/pkg/materials"
	"github.com/NullPunktsystems/Aperture/pkg/mcp"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/materials"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/safeio"
)

func (lb *LiveBackend) getOrInitLivery(m *model.AircraftModel) *livery.LiverySpec {
	lb.mu.Lock()
	defer lb.mu.Unlock()
	if lb.activeLivery == nil {
		def := livery.DefaultForAircraft(m)
		lb.activeLivery = &def
	}
	cp := lb.activeLivery.Clone()
	return &cp
}

func (lb *LiveBackend) setActiveLivery(liv *livery.LiverySpec) {
	lb.mu.Lock()
	defer lb.mu.Unlock()
	if liv == nil {
		lb.activeLivery = nil
		return
	}
	cp := liv.Clone()
	lb.activeLivery = &cp
}

func (lb *LiveBackend) handleMaterialCatalog(ctx context.Context, _ *model.AircraftModel, _ map[string]any) (any, error) {
	cat := materials.Catalog()
	return map[string]any{
		"count":     len(cat),
		"materials": cat,
	}, nil
}

func (lb *LiveBackend) handleMaterialsCatalogSearchAndImport(
	ctx context.Context,
	_ *model.AircraftModel,
	args map[string]any,
) (any, error) {
	_ = ctx
	cat := aeromats.DefaultCatalog()
	action := strings.ToLower(strings.TrimSpace(strArg(args, "action", "search")))

	switch action {
	case "stats":
		return map[string]any{
			"total_materials": cat.Count(),
			"categories":      cat.CategoryCounts(),
		}, nil

	case "get":
		matID := strings.TrimSpace(strArg(args, "material_id", ""))
		if matID == "" {
			return nil, &mcp.DomainError{
				Code:    mcp.ErrInvalidParameter,
				Message: "action=get requires material_id",
			}
		}
		m, ok := cat.ByID(matID)
		if !ok {
			return nil, &mcp.DomainError{
				Code:    mcp.ErrInvalidParameter,
				Message: fmt.Sprintf("unknown aerospace material_id %q", matID),
			}
		}
		evalTempK := floatArg(args, "eval_temp_k", 293.0)
		factor := m.StrengthFactorAtTemp(evalTempK)
		return map[string]any{
			"material":             m,
			"eval_temp_k":          evalTempK,
			"derating_factor":      factor,
			"derated_yield_mpa":    m.YieldStrengthMPa * factor,
			"derated_ultimate_mpa": m.UltimateStrengthMPa * factor,
		}, nil

	case "import":
		format := strings.TrimSpace(strArg(args, "format", "auto"))
		content := strArg(args, "content", "")
		path := strings.TrimSpace(strArg(args, "path", ""))

		var (
			imported []aeromats.Material
			err      error
		)
		switch {
		case content != "":
			if format == "" || format == "auto" {
				format = "json"
			}
			imported, err = cat.ImportAndRegister(format, strings.NewReader(content))
		case path != "":
			parsed, fErr := aeromats.ImportFile(path, format)
			if fErr != nil {
				err = fErr
			} else {
				for _, pm := range parsed {
					if rErr := cat.Register(pm); rErr != nil {
						err = rErr
						break
					}
				}
				imported = parsed
			}
		default:
			return nil, &mcp.DomainError{
				Code:    mcp.ErrInvalidParameter,
				Message: "action=import requires either content or path",
			}
		}
		if err != nil {
			return nil, &mcp.DomainError{
				Code:    mcp.ErrInvalidParameter,
				Message: fmt.Sprintf("import failed: %v", err),
			}
		}
		return map[string]any{
			"imported_count":  len(imported),
			"imported":        imported,
			"total_materials": cat.Count(),
		}, nil

	case "export":
		format := strings.ToLower(strings.TrimSpace(strArg(args, "format", "json")))
		query := strArg(args, "query", "")
		category := aeromats.Category(strArg(args, "category", ""))
		minTemp := floatArg(args, "min_temp_k", 0)
		maxDens := floatArg(args, "max_density_kg_m3", 0)
		limit := int(floatArg(args, "limit", 50))
		mats := cat.Search(query, category, minTemp, maxDens, limit)
		var buf bytes.Buffer
		var err error
		switch format {
		case "csv":
			err = aeromats.ExportCSV(&buf, mats)
		default:
			format = "json"
			err = aeromats.ExportJSON(&buf, mats)
		}
		if err != nil {
			return nil, &mcp.DomainError{
				Code:    mcp.ErrInvalidParameter,
				Message: fmt.Sprintf("export failed: %v", err),
			}
		}
		return map[string]any{
			"format":  format,
			"count":   len(mats),
			"payload": buf.String(),
		}, nil

	default: // "search"
		query := strArg(args, "query", "")
		category := aeromats.Category(strArg(args, "category", ""))
		minTemp := floatArg(args, "min_temp_k", 0)
		maxDens := floatArg(args, "max_density_kg_m3", 0)
		limit := int(floatArg(args, "limit", 25))
		if limit <= 0 {
			limit = 25
		}
		hits := cat.Search(query, category, minTemp, maxDens, limit)
		return map[string]any{
			"total_catalog": cat.Count(),
			"count":         len(hits),
			"materials":     hits,
		}, nil
	}
}

func (lb *LiveBackend) handleMaterialAssign(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	role, _ := args["role"].(string)
	matID, _ := args["material_id"].(string)
	mat, ok := materials.Lookup(matID)
	if !ok {
		return nil, &mcp.DomainError{
			Code:    mcp.ErrInvalidParameter,
			Message: fmt.Sprintf("unknown material_id %q (query material_catalog for valid IDs)", matID),
		}
	}
	liv := lb.getOrInitLivery(m)
	if liv.ComponentMaterials == nil {
		liv.ComponentMaterials = make(map[string]string)
	}
	liv.ComponentMaterials[role] = mat.ID
	lb.setActiveLivery(liv)

	return map[string]any{
		"revision_id":         m.Revision,
		"role":                role,
		"assigned_material":   mat,
		"livery_id":           liv.ID,
		"component_materials": liv.ComponentMaterials,
	}, nil
}

func (lb *LiveBackend) handleLiveryApplyPreset(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	presetID, _ := args["preset_id"].(string)
	preset, ok := livery.PresetByID(presetID)
	if !ok {
		return nil, &mcp.DomainError{
			Code:    mcp.ErrInvalidParameter,
			Message: fmt.Sprintf("unknown livery preset_id %q", presetID),
		}
	}
	liv := preset.Clone()
	if tn, ok := args["tail_number"].(string); ok && tn != "" {
		liv.TailNumber = tn
	}
	if sq, ok := args["squadron_name"].(string); ok && sq != "" {
		liv.AirlineOrSquadron = sq
	}
	lb.setActiveLivery(&liv)

	return map[string]any{
		"revision_id":         m.Revision,
		"preset_id":           liv.ID,
		"name":                liv.Name,
		"base_scheme":         liv.BaseScheme,
		"tail_number":         liv.TailNumber,
		"airline_or_squadron": liv.AirlineOrSquadron,
		"component_materials": liv.ComponentMaterials,
		"decal_count":         len(liv.Decals),
	}, nil
}

func (lb *LiveBackend) handleLiveryAddLogoDecal(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	kind, _ := args["kind"].(string)
	surface, _ := args["surface"].(string)
	id, _ := args["id"].(string)
	if id == "" {
		id = fmt.Sprintf("decal_%s_%s", kind, surface)
	}
	anchor := vec3Arg(args, "anchor_cad_m")
	if anchor == (math3d.Vec3{}) {
		anchor = math3d.Vec3{X: m.Ref.MRCCAD.X, Y: 0.0, Z: 0.2}
	}
	wM := floatArg(args, "width_m", 1.0)
	hM := floatArg(args, "height_m", 0.6)
	rotDeg := floatArg(args, "rotation_deg", 0.0)
	mirrorLR := boolArg(args, "mirror_lr", true)
	opacity := float32(floatArg(args, "opacity", 0.95))
	text, _ := args["text"].(string)

	var customPNG []byte
	if kind == livery.DecalCustomPNGLogo {
		if b64, ok := args["png_base64"].(string); ok && b64 != "" {
			raw, err := base64.StdEncoding.DecodeString(b64)
			if err != nil {
				return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: "invalid png_base64: " + err.Error()}
			}
			customPNG = raw
		} else if p, ok := args["png_path"].(string); ok && p != "" {
			if strings.ContainsAny(p, "\x00\r\n") || certifyHasPathTraversal(p) {
				return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: "unsafe png_path: path traversal rejected"}
			}
			fi, err := os.Lstat(p)
			if err != nil {
				return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: "stat png_path: " + err.Error()}
			}
			if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
				return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: "unsafe png_path: must be a regular non-symlink file"}
			}
			raw, err := safeio.ReadFileBounded(p, 16<<20)
			if err != nil {
				return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: "read png_path: " + err.Error()}
			}
			pngMagic := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}
			if len(raw) < len(pngMagic) || !bytes.Equal(raw[:len(pngMagic)], pngMagic) {
				return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: "invalid png_path: file does not have a valid PNG header"}
			}
			customPNG = raw
		} else {
			return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: "custom_png_logo requires png_base64 or png_path"}
		}
	}

	decal := livery.DecalSpec{
		ID:          id,
		Kind:        kind,
		Surface:     surface,
		AnchorCAD:   anchor,
		SizeM:       [2]float64{wM, hM},
		RotationDeg: rotDeg,
		MirrorLR:    mirrorLR,
		Tint:        color.RGBA{R: 235, G: 240, B: 245, A: 255},
		Opacity:     opacity,
		Text:        text,
		CustomPNG:   customPNG,
	}

	if _, err := livery.RasterizeDecal(decal, 64); err != nil {
		return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: "rasterize decal: " + err.Error()}
	}

	liv := lb.getOrInitLivery(m)
	liv.Decals = append(liv.Decals, decal)
	lb.setActiveLivery(liv)

	return map[string]any{
		"revision_id":  m.Revision,
		"livery_id":    liv.ID,
		"decal_id":     decal.ID,
		"kind":         decal.Kind,
		"surface":      decal.Surface,
		"total_decals": len(liv.Decals),
	}, nil
}
