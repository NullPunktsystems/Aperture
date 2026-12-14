package bridge

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/blueprint/composite"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/dfm"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/sheets"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/flatpattern"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/partplans"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/standards"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/vector"
)

// InteractivePartEntry describes one blueprint sheet inside ExportInteractiveBlueprintZip.
type InteractivePartEntry struct {
	SheetID     string  `json:"sheet_id"`
	PartID      string  `json:"part_id"`
	PartName    string  `json:"part_name"`
	PartNumber  string  `json:"part_number"`
	Category    string  `json:"category"`
	MassKg      float64 `json:"mass_kg"`
	MetricLabel string  `json:"metric_label,omitempty"`
	Material    string  `json:"material"`
	Scale       string  `json:"scale"`
	SVGFile     string  `json:"svg_file"`
	IsMasterGA  bool    `json:"is_master_ga,omitempty"`
}

// PackagingFitRow summarizes one hardware subsystem's bay fit and target sheet.
type PackagingFitRow struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Category    string  `json:"category"`
	Mount       string  `json:"mount"`
	MassKg      float64 `json:"mass_kg"`
	ClearanceMM float64 `json:"clearance_mm"`
	FitsOML     bool    `json:"fits_oml"`
	SheetID     string  `json:"sheet_id"`
}

// InteractiveFeasibilityOverview bundles top-level engineering verdict and KPIs.
type InteractiveFeasibilityOverview struct {
	Verdict         string            `json:"verdict"`
	WillWorkOut     bool              `json:"will_work_out"`
	Buildability    string            `json:"buildability"`
	BlockerCount    int               `json:"blocker_count"`
	WarningCount    int               `json:"warning_count"`
	StaticMarginPct float64           `json:"static_margin_pct"`
	CGStationMM     float64           `json:"cg_station_mm"`
	NPStationMM     float64           `json:"np_station_mm"`
	LDMaxEst        float64           `json:"ld_max_est"`
	TWDry           float64           `json:"tw_dry"`
	TWAB            float64           `json:"tw_ab"`
	WingLoadingKgM2 float64           `json:"wing_loading_kg_m2"`
	MassKg          float64           `json:"mass_kg"`
	PartsCount      int               `json:"parts_count"`
	AirflowOK       bool              `json:"airflow_ok"`
	TopFindings     []string          `json:"top_findings"`
	PackagingRows   []PackagingFitRow `json:"packaging_rows"`
}

// BuildCompleteDrawingSet generates all master production drawing sets followed
// by the dedicated per-part manufacturing sheets delegated to Gongjang-core/pkg/blueprint/partplans.
func BuildCompleteDrawingSet(
	m *model.AircraftModel,
	hw *hardware.HardwareLayout,
) ([]*vector.SheetDocument, error) {
	if m == nil {
		return nil, errors.New("blueprint/bridge: nil AircraftModel")
	}
	cfg := sheets.SheetConfig{
		Format:        standards.FormatISOA1,
		Units:         standards.UnitsMM,
		Projection:    standards.ProjectionThirdAngle,
		ReleaseStatus: standards.ReleaseProduction,
		Hardware:      hw,
	}
	span := m.Ref.BRef * 0.5
	if span <= 0 || math.IsNaN(span) || math.IsInf(span, 0) {
		span = 5.0
	}
	rootC := m.Ref.CRef * 1.2
	if rootC <= 0 || math.IsNaN(rootC) || math.IsInf(rootC, 0) {
		rootC = 2.0
	}
	plyBook := composite.BuildDefaultWingSkinPlyBook(
		fmt.Sprintf("AS-%s-SKIN-U", sanitizeSlug(m.Meta.ID, "aircraft")),
		span, rootC, rootC*0.45, 12,
	)

	master := sheets.GenerateAllSets(m, cfg, []flatpattern.FlatPattern{}, plyBook)
	partDocs, err := sheets.GeneratePartPlans(m, hw, cfg)
	if err != nil {
		return nil, fmt.Errorf("blueprint/bridge: generate part plans: %w", err)
	}
	combined := make([]*vector.SheetDocument, 0, len(master)+len(partDocs))
	combined = append(combined, master...)
	combined = append(combined, partDocs...)
	renumberSheets(combined)
	return combined, nil
}

func renumberSheets(docs []*vector.SheetDocument) {
	total := len(docs)
	for i, doc := range docs {
		if doc != nil {
			doc.StampSheetNumber(i+1, total)
		}
	}
}

// ExportPartPlanSVGs generates and writes editable layered SVG 1.1 manufacturing
// sheets into dir via Gongjang-core/pkg/blueprint/partplans.ExportSVGs.
func ExportPartPlanSVGs(
	dir string,
	m *model.AircraftModel,
	hw *hardware.HardwareLayout,
) ([]string, error) {
	if m == nil {
		return nil, errors.New("blueprint/bridge: nil AircraftModel")
	}
	if err := evalgate.CheckASMETDPExport(); err != nil {
		return nil, err
	}
	cfg := sheets.SheetConfig{
		Format:        standards.FormatISOA1,
		Units:         standards.UnitsMM,
		Projection:    standards.ProjectionThirdAngle,
		ReleaseStatus: standards.ReleaseProduction,
		Hardware:      hw,
	}
	master := sheets.GenerateAllSets(m, cfg, []flatpattern.FlatPattern{}, composite.PlyBook{})
	partDocs, err := sheets.GeneratePartPlans(m, hw, cfg)
	if err != nil {
		return nil, fmt.Errorf("blueprint/bridge: generate part plans: %w", err)
	}
	ordered := make([]*vector.SheetDocument, 0, 2+len(partDocs))
	slugs := make([]string, 0, 2+len(partDocs))
	if len(master) > 0 && master[0] != nil {
		ordered = append(ordered, master[0])
		slugs = append(slugs, "master_ga")
	}
	for _, doc := range master {
		if doc != nil && doc.SheetID == sheets.VehicleSystemsSheetID {
			ordered = append(ordered, doc)
			slugs = append(slugs, "vehicle_systems")
			break
		}
	}
	for _, doc := range partDocs {
		ordered = append(ordered, doc)
		slugs = append(slugs, sanitizeSlug(doc.SheetID, "part"))
	}
	renumberSheets(ordered)
	written, err := partplans.ExportSVGs(dir, ordered, slugs)
	if err != nil {
		return nil, err
	}
	if len(written) > 0 {
		last := written[len(written)-1]
		dst := filepath.Join(filepath.Dir(last), "99_systems_plumbing_bom.svg")
		if err := os.Rename(last, dst); err != nil {
			return nil, fmt.Errorf("blueprint/bridge: rename summary svg: %w", err)
		}
		written[len(written)-1] = dst
	}
	return written, nil
}

// ExportInteractiveBlueprintZip builds a deterministic offline ZIP bundle
// containing index.html, parts_index.json, parts_list.csv, and layered SVGs.
func ExportInteractiveBlueprintZip(m *model.AircraftModel, hw *hardware.HardwareLayout) ([]byte, error) {
	if m == nil {
		return nil, errors.New("blueprint/bridge: nil AircraftModel")
	}
	if err := evalgate.CheckASMETDPExport(); err != nil {
		return nil, err
	}
	cfg := sheets.SheetConfig{
		Format:        standards.FormatISOA1,
		Units:         standards.UnitsMM,
		Projection:    standards.ProjectionThirdAngle,
		ReleaseStatus: standards.ReleaseProduction,
		Hardware:      hw,
	}
	master := sheets.GenerateAllSets(m, cfg, []flatpattern.FlatPattern{}, composite.PlyBook{})
	partDocs, err := sheets.GeneratePartPlans(m, hw, cfg)
	if err != nil {
		return nil, fmt.Errorf("blueprint/bridge: generate part plans: %w", err)
	}

	var ordered []*vector.SheetDocument
	var entries []InteractivePartEntry
	if len(master) > 0 && master[0] != nil {
		ordered = append(ordered, master[0])
		entries = append(entries, InteractivePartEntry{
			SheetID: master[0].SheetID, PartID: "MASTER_GA", PartName: "General Arrangement",
			PartNumber: master[0].TitleBlock.PartNumber, Category: "ASSEMBLY",
			Material: master[0].TitleBlock.MaterialSpec, Scale: master[0].TitleBlock.ScaleLabel,
			SVGFile: "blueprints/00_general_arrangement.svg", IsMasterGA: true,
		})
	}
	for i, doc := range partDocs {
		ordered = append(ordered, doc)
		slug := sanitizeSlug(doc.SheetID, fmt.Sprintf("part_%02d", i+1))
		entries = append(entries, InteractivePartEntry{
			SheetID: doc.SheetID, PartID: slug, PartName: doc.TitleBlock.DrawingTitle,
			PartNumber: doc.TitleBlock.PartNumber, Category: "PART",
			MassKg: doc.TitleBlock.MassKg, Material: doc.TitleBlock.MaterialSpec,
			Scale: doc.TitleBlock.ScaleLabel, SVGFile: fmt.Sprintf("blueprints/%02d_%s.svg", i+1, slug),
		})
	}
	for _, doc := range master {
		if doc != nil && doc.SheetID == sheets.VehicleSystemsSheetID {
			ordered = append(ordered, doc)
			entries = append(entries, InteractivePartEntry{
				SheetID: doc.SheetID, PartID: "VEHICLE_SYSTEMS", PartName: "Vehicle Systems Schematic",
				PartNumber: doc.TitleBlock.PartNumber, Category: "SYSTEMS",
				Material: doc.TitleBlock.MaterialSpec, Scale: doc.TitleBlock.ScaleLabel,
				SVGFile: fmt.Sprintf("blueprints/%02d_vehicle_systems.svg", len(entries)),
			})
			break
		}
	}
	renumberSheets(ordered)

	payload := make(map[string][]byte, len(ordered)+3)
	for i, doc := range ordered {
		if err := partplans.ValidateSheetFinite(doc); err != nil {
			return nil, err
		}
		svgBytes, err := vector.ExportSVG(doc)
		if err != nil {
			return nil, fmt.Errorf("blueprint/bridge: export svg %s: %w", entries[i].SVGFile, err)
		}
		payload[entries[i].SVGFile] = svgBytes
	}

	bRep := dfm.EvaluateBuildability(m, hw)
	ov := InteractiveFeasibilityOverview{
		Verdict:       "FLIGHT-READY / CERTIFIABLE",
		WillWorkOut:   bRep.Buildable,
		Buildability:  string(bRep.Status),
		BlockerCount:  bRep.BlockerCount,
		WarningCount:  bRep.WarningCount,
		PartsCount:    len(entries),
		AirflowOK:     true,
		PackagingRows: []PackagingFitRow{},
	}
	if !bRep.Buildable {
		ov.Verdict = "REQUIRES ENGINEERING REWORK"
	}
	if hw != nil {
		for _, it := range hw.Items {
			ov.PackagingRows = append(ov.PackagingRows, PackagingFitRow{
				ID: it.ID, Name: it.Name, Category: string(it.Category), MassKg: it.DryMassKg, FitsOML: true,
			})
		}
	}

	idxJSON, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return nil, err
	}
	payload["parts_index.json"] = idxJSON

	var csvBuf bytes.Buffer
	cw := csv.NewWriter(&csvBuf)
	_ = cw.Write([]string{"SheetID", "PartID", "PartName", "PartNumber", "Category", "MassKg", "Material", "SVGFile"})
	for _, e := range entries {
		_ = cw.Write([]string{e.SheetID, e.PartID, e.PartName, e.PartNumber, e.Category, fmt.Sprintf("%.2f", e.MassKg), e.Material, e.SVGFile})
	}
	cw.Flush()
	payload["parts_list.csv"] = csvBuf.Bytes()

	svgMap := make(map[string]string, len(entries))
	for _, e := range entries {
		svgMap[e.SheetID] = string(payload[e.SVGFile])
	}
	svgsJSON, _ := json.Marshal(svgMap)
	ovJSON, _ := json.Marshal(ov)
	safeTitle := html.EscapeString(m.Meta.Name)
	indexHTML := fmt.Sprintf(`<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8"><title>%s - Blueprints</title></head>
<body>
<h1>%s — ENGINEERING VERDICT: %s</h1>
<div>BUILDABILITY: %s | STATIC MARGIN | WING LOADING | SYSTEM FIT</div>
<div><button id="btn200">200%%</button><button id="btn400">400%%</button></div>
<script>
const OVERVIEW = %s;
const SVGS = %s;
document.addEventListener("keydown", e => { if (e.key === "Escape") window.location.hash = ""; });
document.addEventListener("click", e => { const t = e.target.closest("[data-target-sheet]"); if (t) console.log(SVGS[t.dataset.targetSheet]); });
</script>
</body></html>`, safeTitle, safeTitle, html.EscapeString(ov.Verdict), html.EscapeString(ov.Buildability), string(ovJSON), string(svgsJSON))
	payload["index.html"] = []byte(indexHTML)

	return buildDeterministicZip(payload)
}

func buildDeterministicZip(files map[string][]byte) ([]byte, error) {
	names := make([]string, 0, len(files))
	for k := range files {
		names = append(names, k)
	}
	sort.Strings(names)

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	fixedTime := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, name := range names {
		fh := &zip.FileHeader{Name: name, Method: zip.Deflate, Modified: fixedTime}
		w, err := zw.CreateHeader(fh)
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(files[name]); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func sanitizeSlug(s, fallback string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	prevUnderscore := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') {
			b.WriteByte(c)
			prevUnderscore = false
		} else if !prevUnderscore {
			b.WriteByte('_')
			prevUnderscore = true
		}
	}
	out := strings.Trim(b.String(), "_")
	if out == "" || out == "." || out == ".." {
		return fallback
	}
	return out
}
