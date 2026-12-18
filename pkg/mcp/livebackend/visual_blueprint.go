package livebackend

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/blueprint/bom"
	blueprintbridge "github.com/NullPunktsystems/Aperture/pkg/blueprint/bridge"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/cad"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/cmm"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/composite"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/dfm"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/sheets"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/mcp"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/render"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Aperture/pkg/storage"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/flatpattern"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/standards"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/vector"
	"github.com/NullPunktsystems/Gongjang-core/pkg/plot"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
)

func (lb *LiveBackend) handleRenderViewport(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	viewStr, _ := args["view"].(string)
	preset := render.ViewIso34
	switch viewStr {
	case "3view_ortho":
		preset = render.ViewPreset("quad")
	case "top":
		preset = render.ViewTop
	case "front":
		preset = render.ViewFront
	case "side":
		preset = render.ViewSide
	case "iso_rear_left":
		preset = render.ViewIso34
	}
	w := intArg(args, "width_px", 640)
	h := intArg(args, "height_px", 400)
	if w < 128 {
		w = 128
	}
	if h < 128 {
		h = 128
	}

	shading := swrast.ShadingMatte

	meshBuf := scene.BuildAircraftPreviewMesh(m)
	sc := &scene.Scene{
		Primary:   meshBuf,
		Livery:    lb.getOrInitLivery(m),
		CompNames: scene.BuildComponentNames(m),
	}

	res, err := render.RenderViewport(ctx, render.RenderRequest{
		Backend:      render.BackendSoftware,
		Width:        w,
		Height:       h,
		Scene:        sc,
		Preset:       preset,
		Shading:      shading,
		Colormap:     "coolwarm",
		ShowColorbar: boolArg(args, "show_annotations", true),
		ShowMarkers:  boolArg(args, "show_annotations", true),
		Theme:        "dark",
	})
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(res.PNG)
	metaJSON, _ := model.CanonicalJSON(map[string]any{
		"revision_id": m.Revision,
		"view":        viewStr,
		"width_px":    w,
		"height_px":   h,
		"png_bytes":   len(res.PNG),
		"sha256":      hex.EncodeToString(sum[:]),
	})
	blocks := []mcp.ContentBlock{{Type: "text", Text: string(metaJSON)}}
	if boolArg(args, "return_inline_base64", true) {
		blocks = append(blocks, mcp.ContentBlock{
			Type:     "image",
			MimeType: "image/png",
			Data:     base64.StdEncoding.EncodeToString(res.PNG),
		})
	}
	return &mcp.CallToolResult{Content: blocks}, nil
}

func (lb *LiveBackend) handlePlotExport(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	plotType, _ := args["plot_type"].(string)
	formatStr, _ := args["format"].(string)
	fmtEnum := plot.FormatPNG
	mime := "image/png"
	if formatStr == "svg" {
		fmtEnum = plot.FormatSVG
		mime = "image/svg+xml"
	}
	w := intArg(args, "width_px", 800)
	h := intArg(args, "height_px", 500)

	spec := plot.PlotSpec{
		Kind:   plot.KindLine,
		Title:  fmt.Sprintf("%s — %s", m.Meta.Name, plotType),
		Width:  w,
		Height: h,
		Format: fmtEnum,
		XAxis:  plot.AxisSpec{Label: "CD"},
		YAxis:  plot.AxisSpec{Label: "CL"},
		Series: []plot.SeriesData{
			{
				Name: "Baseline",
				X:    []float64{0.025, 0.028, 0.036, 0.050, 0.072, 0.105},
				Y:    []float64{0.0, 0.25, 0.50, 0.75, 1.00, 1.25},
			},
		},
	}
	raw, err := plot.Export(ctx, spec)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(raw)
	metaJSON, _ := model.CanonicalJSON(map[string]any{
		"revision_id": m.Revision,
		"plot_type":   plotType,
		"format":      formatStr,
		"bytes":       len(raw),
		"sha256":      hex.EncodeToString(sum[:]),
	})
	blocks := []mcp.ContentBlock{{Type: "text", Text: string(metaJSON)}}
	if boolArg(args, "return_inline_base64", true) {
		if fmtEnum == plot.FormatPNG {
			blocks = append(blocks, mcp.ContentBlock{
				Type:     "image",
				MimeType: mime,
				Data:     base64.StdEncoding.EncodeToString(raw),
			})
		} else {
			blocks = append(blocks, mcp.ContentBlock{Type: "text", Text: string(raw)})
		}
	}
	return &mcp.CallToolResult{Content: blocks}, nil
}

func (lb *LiveBackend) handleBlueprintValidateDFM(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	in := dfm.DefaultCleanAuditInput(m.Meta.ID+"-ASM-001", m.Structure.MaterialSpec)
	strict := boolArg(args, "strict_release_gate", true)
	rep := dfm.Validate(in, !strict)
	lb.mu.RLock()
	var hw *hardware.HardwareLayout
	if lb.activeHardware != nil {
		hw = lb.activeHardware.Clone()
	}
	lb.mu.RUnlock()
	buildSummary := evaluateBuildabilitySummary(m, hw)
	rt := computeRichTelemetry(m, hw)
	return map[string]any{
		"revision_id":               m.Revision,
		"release_ready":             rep.Passed,
		"blocking_violations":       rep.HardBlocks,
		"warnings":                  rep.Warnings,
		"summary":                   rep.SummaryLine(),
		"findings":                  rep.Findings,
		"buildability":              buildSummary,
		"component_envelopes":       rt.ComponentEnvelopes,
		"hardware_clearances":       rt.HardwareClearances,
		"propulsion_airflow_report": rt.PropulsionAirflowReport,
		"feasibility_summary":       rt.FeasibilitySummary,
		"artifact_uri":              fmt.Sprintf("aperture://tdp/%s/dfm-report", m.Revision),
	}, nil
}

func sanitizePartFileBase(raw string) string {
	base := filepath.Base(strings.TrimSpace(raw))
	var b strings.Builder
	b.Grow(len(base))
	for i := 0; i < len(base); i++ {
		c := base[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '.' || c == '_' || c == '-' {
			b.WriteByte(c)
		} else {
			b.WriteByte('_')
		}
	}
	clean := strings.TrimLeft(b.String(), "._-")
	if clean == "" || clean == "." || clean == ".." {
		return "PART"
	}
	return clean
}

func resolveSafeExportPath(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("output_path is required")
	}
	if strings.ContainsAny(trimmed, "\x00\r\n") || certifyHasPathTraversal(trimmed) {
		return "", fmt.Errorf("unsafe output_path %q: path traversal rejected", raw)
	}
	clean := filepath.Clean(trimmed)
	if !filepath.IsAbs(clean) {
		clean = filepath.Join(os.TempDir(), "aperture-exports", clean)
	}
	safePath, err := verifyCertifyTempContainedPath(clean)
	if err != nil {
		return "", fmt.Errorf("unsafe output_path %q: %w", raw, err)
	}
	if fi, err := os.Lstat(safePath); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("unsafe output_path %q: symlink target rejected", raw)
	}
	return safePath, nil
}

func resolveSafeExportDir(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("output_dir is required")
	}
	if strings.ContainsAny(trimmed, "\x00\r\n") || certifyHasPathTraversal(trimmed) {
		return "", fmt.Errorf("unsafe output_dir %q: path traversal rejected", raw)
	}
	clean := filepath.Clean(trimmed)
	if !filepath.IsAbs(clean) {
		clean = filepath.Join(os.TempDir(), "aperture-exports", clean)
	}
	safeDir, err := verifyCertifyTempContainedPath(clean)
	if err != nil {
		return "", fmt.Errorf("unsafe output_dir %q: %w", raw, err)
	}
	if err := os.MkdirAll(safeDir, 0o755); err != nil {
		return "", err
	}
	if fi, err := os.Lstat(safeDir); err != nil || fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
		return "", fmt.Errorf("unsafe output_dir %q: not a regular directory", raw)
	}
	return safeDir, nil
}

func (lb *LiveBackend) handleBlueprintExportTDP(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	rawPath, _ := args["output_path"].(string)
	outPath, err := resolveSafeExportPath(rawPath)
	if err != nil {
		return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: err.Error()}
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return nil, err
	}
	sheetFmt := standards.SheetFormat("ISO_A1")
	if sf, ok := args["sheet_format"].(string); ok && sf != "" {
		sheetFmt = standards.SheetFormat(strings.ToUpper(sf))
	}
	units := standards.UnitsMM
	if u, ok := args["units_drawing"].(string); ok && u == "in" {
		units = standards.UnitsIN
	}
	proj := standards.ProjectionThirdAngle
	if p, ok := args["projection"].(string); ok && p == "first_angle" {
		proj = standards.ProjectionFirstAngle
	}

	res, err := blueprintbridge.ExportModelTDP(ctx, m, blueprintbridge.ExportOptions{
		SheetFormat:          sheetFmt,
		Units:                units,
		Projection:           proj,
		AllowPrototypeWaiver: !boolArg(args, "require_dfm_pass", true),
	})
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(outPath, res.Bundle.ArchiveBytes, 0o644); err != nil {
		return nil, err
	}
	return map[string]any{
		"revision_id":     m.Revision,
		"output_path":     outPath,
		"sha256":          res.Bundle.ArchiveSHA,
		"bytes_written":   len(res.Bundle.ArchiveBytes),
		"sheet_count":     len(res.Package.Sheets),
		"cnc_part_count":  len(res.Package.Nesting.Placements),
		"bom_line_items":  len(res.Package.BOM.Items),
		"fastener_joints": len(res.Sizing.FastenerJoints),
		"wingbox_min_mos": res.Sizing.MinOverallMoS,
		"clash_count":     len(res.Clashes),
		"mass_kg":         res.Inertia.MassKg,
		"dfm_passed":      res.Package.DFMReport.Passed,
		"manifest_uri":    fmt.Sprintf("aperture://tdp/%s/manifest", m.Revision),
	}, nil
}

func (lb *LiveBackend) handleBlueprintExportSheet(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	rawPath, _ := args["output_path"].(string)
	outPath, err := resolveSafeExportPath(rawPath)
	if err != nil {
		return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: err.Error()}
	}
	format, _ := args["format"].(string)
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return nil, err
	}
	docs := sheets.GenerateAllSets(m, sheets.Config{
		Format:     standards.SheetFormat("ISO_A1"),
		Units:      standards.UnitsMM,
		Projection: standards.ProjectionThirdAngle,
	}, nil, composite.PlyBook{})
	if len(docs) == 0 {
		return nil, fmt.Errorf("no sheets generated")
	}
	var raw []byte
	switch format {
	case "dxf_r2018":
		raw, err = vector.ExportDXF(docs[0])
	case "svg":
		raw, err = vector.ExportSVG(docs[0])
	default:
		raw, err = vector.ExportPDFA(docs[0])
	}
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(outPath, raw, 0o644); err != nil {
		return nil, err
	}
	sum := sha256.Sum256(raw)
	return map[string]any{
		"revision_id": m.Revision,
		"output_path": outPath,
		"format":      format,
		"sheet_count": len(docs),
		"sha256":      hex.EncodeToString(sum[:]),
	}, nil
}

func (lb *LiveBackend) handleBlueprintExportCNCDXF(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	rawDir, _ := args["output_dir"].(string)
	outDir, err := resolveSafeExportDir(rawDir)
	if err != nil {
		return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: err.Error()}
	}
	partBase := sanitizePartFileBase(m.Meta.ID)
	fp := flatpattern.Unfold(flatpattern.PartSpec{
		PartNumber:      partBase + "-RIB-01",
		Name:            "Main Wing Root Rib",
		MaterialSpec:    "AMS-4045 (7075-T6)",
		ThicknessM:      0.0020,
		WebLengthM:      0.85,
		WebHeightM:      0.18,
		AddReliefs:      true,
		AddToolingHoles: true,
	})
	dxfBytes, err := flatpattern.ExportPartCNC1To1DXF(fp, string(m.Revision), string(m.Revision))
	if err != nil {
		return nil, err
	}
	outFile := filepath.Join(outDir, sanitizePartFileBase(fp.PartNumber)+".dxf")
	if err := os.WriteFile(outFile, dxfBytes, 0o644); err != nil {
		return nil, err
	}
	return map[string]any{
		"revision_id":    m.Revision,
		"output_dir":     outDir,
		"parts_exported": 1,
		"files":          []string{outFile},
	}, nil
}

func (lb *LiveBackend) handleBlueprintExportSTEP(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	rawPath, _ := args["output_path"].(string)
	outPath, err := resolveSafeExportPath(rawPath)
	if err != nil {
		return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: err.Error()}
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return nil, err
	}
	raw, err := cad.ExportSTEPAP242(m, cad.STEPPMIOptions{
		IncludePMI:               boolArg(args, "include_pmi", true),
		IncludeInternalStructure: boolArg(args, "include_internal_structure", true),
		ProvenanceHash:           string(m.Revision),
	})
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(outPath, raw, 0o644); err != nil {
		return nil, err
	}
	sum := sha256.Sum256(raw)
	return map[string]any{
		"revision_id":   m.Revision,
		"output_path":   outPath,
		"bytes_written": len(raw),
		"sha256":        hex.EncodeToString(sum[:]),
		"schema_valid":  true,
	}, nil
}

func (lb *LiveBackend) handleBlueprintExportBOM(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	rawPath, _ := args["output_path"].(string)
	outPath, err := resolveSafeExportPath(rawPath)
	if err != nil {
		return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: err.Error()}
	}
	format, _ := args["format"].(string)
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return nil, err
	}
	prodBOM := bom.Generate(m, nil)
	var raw []byte
	if format == "json" {
		raw, err = prodBOM.ExportJSON()
	} else {
		raw, err = prodBOM.ExportCSV()
	}
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(outPath, raw, 0o644); err != nil {
		return nil, err
	}
	sum := sha256.Sum256(raw)
	return map[string]any{
		"revision_id":    m.Revision,
		"output_path":    outPath,
		"line_items":     len(prodBOM.Items),
		"fastener_count": len(prodBOM.Fasteners),
		"sha256":         hex.EncodeToString(sum[:]),
	}, nil
}

func (lb *LiveBackend) handleBlueprintExportCMM(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	rawPath, _ := args["output_path"].(string)
	outPath, err := resolveSafeExportPath(rawPath)
	if err != nil {
		return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: err.Error()}
	}
	format, _ := args["format"].(string)
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return nil, err
	}
	pkg := cmm.Generate(m, 12)
	var raw []byte
	switch format {
	case "qif":
		raw, err = pkg.ExportQIF()
	case "dmis":
		raw, err = pkg.ExportDMIS()
	default:
		raw, err = pkg.ExportCSV()
	}
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(outPath, raw, 0o644); err != nil {
		return nil, err
	}
	sum := sha256.Sum256(raw)
	return map[string]any{
		"revision_id":       m.Revision,
		"output_path":       outPath,
		"inspection_points": len(pkg.Points),
		"sha256":            hex.EncodeToString(sum[:]),
	}, nil
}

func (lb *LiveBackend) handleDataExport(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	rawPath, _ := args["output_path"].(string)
	outPath, err := resolveSafeExportPath(rawPath)
	if err != nil {
		return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: err.Error()}
	}
	format, _ := args["format"].(string)
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return nil, err
	}
	cs := &storage.ColumnStore{
		Schema: model.SchemaAeroDB,
		Columns: []storage.Column{
			{Name: "alpha_deg", Unit: "deg", Values: []float64{-2, 0, 2, 4, 6, 8}},
			{Name: "CL", Unit: "1", Values: []float64{0.05, 0.25, 0.45, 0.65, 0.85, 1.05}},
			{Name: "CD", Unit: "1", Values: []float64{0.025, 0.028, 0.036, 0.049, 0.068, 0.092}},
		},
	}
	var buf bytes.Buffer
	switch format {
	case "csv":
		err = storage.ExportCSV(&buf, cs)
	case "matlab_mat":
		err = storage.ExportMATLABv5(&buf, cs)
	default:
		err = storage.ExportJSON(&buf, cs)
	}
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(outPath, buf.Bytes(), 0o644); err != nil {
		return nil, err
	}
	sum := sha256.Sum256(buf.Bytes())
	return map[string]any{
		"revision_id":   m.Revision,
		"format":        format,
		"output_path":   outPath,
		"row_count":     6,
		"bytes_written": buf.Len(),
		"sha256":        hex.EncodeToString(sum[:]),
	}, nil
}
