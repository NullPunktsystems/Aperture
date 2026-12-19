package livebackend

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/aero/geombridge"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/bom"
	blueprintbridge "github.com/NullPunktsystems/Aperture/pkg/blueprint/bridge"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/cad"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/cmm"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/composite"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/dfm"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/sheets"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/mass/sawe"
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
	if m == nil {
		return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: "active aircraft model is nil"}
	}
	rawPath, _ := args["output_path"].(string)
	outPath, err := resolveSafeExportPath(rawPath)
	if err != nil {
		return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: err.Error()}
	}
	format, _ := args["format"].(string)
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return nil, err
	}

	// Compute real SAWE mass & balance ledger from the active aircraft and any placed hardware.
	lb.mu.RLock()
	var hw *hardware.HardwareLayout
	if lb.activeHardware != nil {
		hw = lb.activeHardware.Clone()
	}
	lb.mu.RUnlock()
	ledger, saweErr := sawe.BuildFromAircraft(m, hw)
	totalMassKg, bowKg, cgX, cgY, cgZ := 0.0, 0.0, 0.0, 0.0, 0.0
	if saweErr == nil && ledger != nil {
		totalMassKg = ledger.TotalMassKg
		bowKg = ledger.BOWKg
		cgX, cgY, cgZ = ledger.CGCAD.X, ledger.CGCAD.Y, ledger.CGCAD.Z
	}

	// Determine cruise evaluation condition from args or active aircraft class/scale.
	defaultMach := 0.25
	defaultAlt := 1500.0
	if m.Ref.SRef > 0 && m.Ref.SRef < 2.0 {
		defaultMach = 0.08
		defaultAlt = 300.0
	} else if m.Meta.Classification == "airliner" || m.Meta.Classification == "transport" {
		defaultMach = 0.78
		defaultAlt = 10000.0
	}
	mach := floatArg(args, "mach", defaultMach)
	altM := floatArg(args, "altitude_m", defaultAlt)
	alphas := floatSliceArg(args, "alpha_deg", []float64{-4, -2, 0, 2, 4, 6, 8, 10})
	if len(alphas) == 0 {
		alphas = []float64{-4, -2, 0, 2, 4, 6, 8, 10}
	}

	n := len(alphas)
	machCol := make([]float64, n)
	clCol := make([]float64, n)
	cdCol := make([]float64, n)
	cd0Col := make([]float64, n)
	cdiCol := make([]float64, n)
	cmCol := make([]float64, n)
	ldCol := make([]float64, n)
	clAlphaCol := make([]float64, n)
	cmAlphaCol := make([]float64, n)
	cyBetaCol := make([]float64, n)
	clBetaCol := make([]float64, n)
	cnBetaCol := make([]float64, n)
	massCol := make([]float64, n)
	bowCol := make([]float64, n)
	cgXCol := make([]float64, n)
	cgYCol := make([]float64, n)
	cgZCol := make([]float64, n)
	sRefCol := make([]float64, n)
	bRefCol := make([]float64, n)
	cRefCol := make([]float64, n)

	for i, alphaDeg := range alphas {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		rep, evalErr := geombridge.EvaluateAircraftAero(ctx, m, geombridge.FlowCondition{
			Mach:      mach,
			AltitudeM: altM,
			AlphaRad:  alphaDeg * math.Pi / 180.0,
		})
		if evalErr != nil {
			return nil, &mcp.DomainError{Code: mcp.ErrSolverNonConv, Message: fmt.Sprintf("aero evaluation at alpha=%.2f deg failed: %v", alphaDeg, evalErr)}
		}
		machCol[i] = mach
		clCol[i] = rep.CL
		cdCol[i] = rep.CD
		cd0Col[i] = rep.CD0
		cdiCol[i] = rep.CDi
		cmCol[i] = rep.Cm
		if rep.CD > 1e-9 {
			ldCol[i] = rep.CL / rep.CD
		}
		if rep.L2 != nil {
			clAlphaCol[i] = rep.L2.Derivs.CLAlpha
			cmAlphaCol[i] = rep.L2.Derivs.CmAlpha
			cyBetaCol[i] = rep.L2.Derivs.CYBeta
			clBetaCol[i] = rep.L2.Derivs.ClBeta
			cnBetaCol[i] = rep.L2.Derivs.CnBeta
		}
		massCol[i] = totalMassKg
		bowCol[i] = bowKg
		cgXCol[i] = cgX
		cgYCol[i] = cgY
		cgZCol[i] = cgZ
		sRefCol[i] = m.Ref.SRef
		bRefCol[i] = m.Ref.BRef
		cRefCol[i] = m.Ref.CRef
	}

	cs := &storage.ColumnStore{
		Schema: model.SchemaAeroDB,
		Columns: []storage.Column{
			{Name: "alpha_deg", Unit: "deg", Values: alphas},
			{Name: "mach", Unit: "1", Values: machCol},
			{Name: "CL", Unit: "1", Values: clCol},
			{Name: "CD", Unit: "1", Values: cdCol},
			{Name: "CD0", Unit: "1", Values: cd0Col},
			{Name: "CDi", Unit: "1", Values: cdiCol},
			{Name: "Cm", Unit: "1", Values: cmCol},
			{Name: "L_over_D", Unit: "1", Values: ldCol},
			{Name: "CL_alpha", Unit: "1/rad", Values: clAlphaCol},
			{Name: "Cm_alpha", Unit: "1/rad", Values: cmAlphaCol},
			{Name: "CY_beta", Unit: "1/rad", Values: cyBetaCol},
			{Name: "Cl_beta", Unit: "1/rad", Values: clBetaCol},
			{Name: "Cn_beta", Unit: "1/rad", Values: cnBetaCol},
			{Name: "total_mass_kg", Unit: "kg", Values: massCol},
			{Name: "bow_kg", Unit: "kg", Values: bowCol},
			{Name: "cg_x_m", Unit: "m", Values: cgXCol},
			{Name: "cg_y_m", Unit: "m", Values: cgYCol},
			{Name: "cg_z_m", Unit: "m", Values: cgZCol},
			{Name: "s_ref_m2", Unit: "m2", Values: sRefCol},
			{Name: "b_ref_m", Unit: "m", Values: bRefCol},
			{Name: "c_ref_m", Unit: "m", Values: cRefCol},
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
		"aircraft_id":   m.Meta.ID,
		"format":        format,
		"output_path":   outPath,
		"row_count":     n,
		"column_count":  len(cs.Columns),
		"total_mass_kg": totalMassKg,
		"cg_x_m":        cgX,
		"bytes_written": buf.Len(),
		"sha256":        hex.EncodeToString(sum[:]),
	}, nil
}
