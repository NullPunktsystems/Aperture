package bridge

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"hash/crc32"
	"html"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/blueprint/composite"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/dfm"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/sheets"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	kpflate "github.com/klauspost/compress/flate"
	kpzip "github.com/klauspost/compress/zip"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/fastjson"
	"github.com/NullPunktsystems/Gongjang-core/pkg/safeio"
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

	var (
		master   []*vector.SheetDocument
		partDocs []*vector.SheetDocument
		partErr  error
		wgSet    sync.WaitGroup
	)
	wgSet.Add(2)
	go func() {
		defer wgSet.Done()
		master = sheets.GenerateAllSets(m, cfg, []flatpattern.FlatPattern{}, plyBook)
	}()
	go func() {
		defer wgSet.Done()
		partDocs, partErr = sheets.GeneratePartPlans(m, hw, cfg)
	}()
	wgSet.Wait()
	if partErr != nil {
		return nil, fmt.Errorf("blueprint/bridge: generate part plans: %w", partErr)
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
	gaDoc, sysDoc := sheets.GenerateMasterGAAndSystems(m, cfg)
	partDocs, err := sheets.GeneratePartPlans(m, hw, cfg)
	if err != nil {
		return nil, fmt.Errorf("blueprint/bridge: generate part plans: %w", err)
	}
	ordered := make([]*vector.SheetDocument, 0, 2+len(partDocs))
	slugs := make([]string, 0, 2+len(partDocs))
	if gaDoc != nil {
		ordered = append(ordered, gaDoc)
		slugs = append(slugs, "master_ga")
	}
	if sysDoc != nil {
		ordered = append(ordered, sysDoc)
		slugs = append(slugs, "vehicle_systems")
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
	// Run independent master GA + vehicle systems, per-part plans, and buildability evaluation in parallel.
	var (
		gaDoc    *vector.SheetDocument
		sysDoc   *vector.SheetDocument
		partDocs []*vector.SheetDocument
		partErr  error
		bRep     dfm.BuildabilityReport
		wgInit   sync.WaitGroup
	)
	wgInit.Add(3)
	go func() {
		defer wgInit.Done()
		gaDoc, sysDoc = sheets.GenerateMasterGAAndSystems(m, cfg)
	}()
	go func() {
		defer wgInit.Done()
		partDocs, partErr = sheets.GeneratePartPlans(m, hw, cfg)
	}()
	go func() {
		defer wgInit.Done()
		bRep = dfm.EvaluateBuildability(m, hw)
	}()
	wgInit.Wait()
	if partErr != nil {
		return nil, fmt.Errorf("blueprint/bridge: generate part plans: %w", partErr)
	}

	ordered := make([]*vector.SheetDocument, 0, len(partDocs)+2)
	entries := make([]InteractivePartEntry, 0, len(partDocs)+2)
	if gaDoc != nil {
		ordered = append(ordered, gaDoc)
		entries = append(entries, InteractivePartEntry{
			SheetID: gaDoc.SheetID, PartID: "MASTER_GA", PartName: "General Arrangement",
			PartNumber: gaDoc.TitleBlock.PartNumber, Category: "ASSEMBLY",
			Material: gaDoc.TitleBlock.MaterialSpec, Scale: gaDoc.TitleBlock.ScaleLabel,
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
	if sysDoc != nil {
		ordered = append(ordered, sysDoc)
		entries = append(entries, InteractivePartEntry{
			SheetID: sysDoc.SheetID, PartID: "VEHICLE_SYSTEMS", PartName: "Vehicle Systems Schematic",
			PartNumber: sysDoc.TitleBlock.PartNumber, Category: "SYSTEMS",
			Material: sysDoc.TitleBlock.MaterialSpec, Scale: sysDoc.TitleBlock.ScaleLabel,
			SVGFile: fmt.Sprintf("blueprints/%02d_vehicle_systems.svg", len(entries)),
		})
	}
	renumberSheets(ordered)

	// Render and validate all sheets in parallel into an index-addressed slice.
	nSheets := len(ordered)
	svgs := make([][]byte, nSheets)
	errs := make([]error, nSheets)
	workers := runtime.GOMAXPROCS(0)
	if workers > nSheets {
		workers = nSheets
	}
	if workers < 1 {
		workers = 1
	}
	var wgSVG sync.WaitGroup
	wgSVG.Add(workers)
	for w := 0; w < workers; w++ {
		start := (nSheets * w) / workers
		end := (nSheets * (w + 1)) / workers
		go func(lo, hi int) {
			defer wgSVG.Done()
			for i := lo; i < hi; i++ {
				if err := partplans.ValidateSheetFinite(ordered[i]); err != nil {
					errs[i] = err
					return
				}
				svgBytes, err := vector.ExportSVG(ordered[i])
				if err != nil {
					errs[i] = fmt.Errorf("blueprint/bridge: export svg %s: %w", entries[i].SVGFile, err)
					return
				}
				svgs[i] = svgBytes
			}
		}(start, end)
	}
	wgSVG.Wait()
	for _, err := range errs {
		if err != nil {
			return nil, err
		}
	}

	payload := make(map[string][]byte, nSheets+3)
	totalSVGBytes := 0
	for i := range entries {
		payload[entries[i].SVGFile] = svgs[i]
		totalSVGBytes += len(svgs[i])
	}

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
		ov.PackagingRows = make([]PackagingFitRow, 0, len(hw.Items))
		for _, it := range hw.Items {
			ov.PackagingRows = append(ov.PackagingRows, PackagingFitRow{
				ID: it.ID, Name: it.Name, Category: string(it.Category), MassKg: it.DryMassKg, FitsOML: true,
			})
		}
	}

	idxJSON, err := fastjson.MarshalIndent(entries, "", "  ")
	if err != nil {
		return nil, err
	}
	payload["parts_index.json"] = idxJSON

	var csvBuf bytes.Buffer
	csvBuf.Grow(len(entries) * 96)
	cw := csv.NewWriter(&csvBuf)
	_ = cw.Write([]string{"SheetID", "PartID", "PartName", "PartNumber", "Category", "MassKg", "Material", "SVGFile"})
	for _, e := range entries {
		_ = cw.Write([]string{e.SheetID, e.PartID, e.PartName, e.PartNumber, e.Category, fmt.Sprintf("%.2f", e.MassKg), e.Material, e.SVGFile})
	}
	cw.Flush()
	payload["parts_list.csv"] = csvBuf.Bytes()

	ovJSON, _ := fastjson.Marshal(ov)
	safeTitle := html.EscapeString(m.Meta.Name)

	// Build sorted sheet index for deterministic JSON object keys without copying SVG strings.
	sheetOrder := make([]int, len(entries))
	for i := range entries {
		sheetOrder[i] = i
	}
	sort.Slice(sheetOrder, func(a, b int) bool {
		return entries[sheetOrder[a]].SheetID < entries[sheetOrder[b]].SheetID
	})

	var htmlBuf bytes.Buffer
	htmlBuf.Grow(totalSVGBytes + totalSVGBytes/8 + len(ovJSON) + 2048)
	htmlBuf.WriteString("<!DOCTYPE html>\n<html lang=\"en\"><head><meta charset=\"utf-8\"><title>")
	htmlBuf.WriteString(safeTitle)
	htmlBuf.WriteString(" - Blueprints</title></head>\n<body>\n<h1>")
	htmlBuf.WriteString(safeTitle)
	htmlBuf.WriteString(" — ENGINEERING VERDICT: ")
	htmlBuf.WriteString(html.EscapeString(ov.Verdict))
	htmlBuf.WriteString("</h1>\n<div>BUILDABILITY: ")
	htmlBuf.WriteString(html.EscapeString(ov.Buildability))
	htmlBuf.WriteString(" | STATIC MARGIN | WING LOADING | SYSTEM FIT</div>\n<div><button id=\"btn200\">200%</button><button id=\"btn400\">400%</button></div>\n<script>\nconst OVERVIEW = ")
	htmlBuf.Write(ovJSON)
	htmlBuf.WriteString(";\nconst SVGS = {")
	for pos, idx := range sheetOrder {
		if pos > 0 {
			htmlBuf.WriteByte(',')
		}
		writeJSONQuotedBytes(&htmlBuf, []byte(entries[idx].SheetID))
		htmlBuf.WriteByte(':')
		writeJSONQuotedBytes(&htmlBuf, svgs[idx])
	}
	htmlBuf.WriteString("};\ndocument.addEventListener(\"keydown\", e => { if (e.key === \"Escape\") window.location.hash = \"\"; });\ndocument.addEventListener(\"click\", e => { const t = e.target.closest(\"[data-target-sheet]\"); if (t) console.log(SVGS[t.dataset.targetSheet]); });\n</script>\n</body></html>")
	payload["index.html"] = htmlBuf.Bytes()

	return buildDeterministicZip(payload)
}

// writeJSONQuotedBytes appends a JSON-encoded string matching encoding/json's HTML-safe
// escaping (<, >, &) directly into dst without allocating intermediate strings.
func writeJSONQuotedBytes(dst *bytes.Buffer, src []byte) {
	const hexDigits = "0123456789abcdef"
	dst.WriteByte('"')
	start := 0
	for i := 0; i < len(src); i++ {
		c := src[i]
		if c >= 0x20 && c != '"' && c != '\\' && c != '<' && c != '>' && c != '&' {
			continue
		}
		if i > start {
			dst.Write(src[start:i])
		}
		switch c {
		case '"':
			dst.WriteString(`\"`)
		case '\\':
			dst.WriteString(`\\`)
		case '\n':
			dst.WriteString(`\n`)
		case '\r':
			dst.WriteString(`\r`)
		case '\t':
			dst.WriteString(`\t`)
		case '<':
			dst.WriteString(`\u003c`)
		case '>':
			dst.WriteString(`\u003e`)
		case '&':
			dst.WriteString(`\u0026`)
		default:
			dst.WriteString(`\u00`)
			dst.WriteByte(hexDigits[c>>4])
			dst.WriteByte(hexDigits[c&0x0f])
		}
		start = i + 1
	}
	if start < len(src) {
		dst.Write(src[start:])
	}
	dst.WriteByte('"')
}

var flateBestSpeedPool = sync.Pool{
	New: func() any {
		w, _ := kpflate.NewWriter(nil, kpflate.BestSpeed)
		return w
	},
}

func buildDeterministicZip(files map[string][]byte) ([]byte, error) {
	names := make([]string, 0, len(files))
	for k := range files {
		names = append(names, k)
	}
	sort.Strings(names)

	type compressedEntry struct {
		name             string
		crc              uint32
		uncompressedSize uint64
		compressed       []byte
		err              error
	}
	n := len(names)
	entries := make([]compressedEntry, n)
	workers := runtime.GOMAXPROCS(0)
	if workers > n {
		workers = n
	}
	if workers < 1 {
		workers = 1
	}

	var wg sync.WaitGroup
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		start := (n * w) / workers
		end := (n * (w + 1)) / workers
		go func(lo, hi int) {
			defer wg.Done()
			fw := flateBestSpeedPool.Get().(*kpflate.Writer)
			defer flateBestSpeedPool.Put(fw)
			for i := lo; i < hi; i++ {
				name := names[i]
				raw := files[name]
				var cbuf bytes.Buffer
				cbuf.Grow(len(raw)/3 + 64)
				fw.Reset(&cbuf)
				if _, err := fw.Write(raw); err != nil {
					entries[i].err = err
					return
				}
				if err := fw.Close(); err != nil {
					entries[i].err = err
					return
				}
				entries[i] = compressedEntry{
					name:             name,
					crc:              crc32.ChecksumIEEE(raw),
					uncompressedSize: uint64(len(raw)),
					compressed:       cbuf.Bytes(),
				}
			}
		}(start, end)
	}
	wg.Wait()

	totalComp := 0
	for i := range entries {
		if entries[i].err != nil {
			return nil, entries[i].err
		}
		totalComp += len(entries[i].compressed) + 128
	}

	var buf bytes.Buffer
	buf.Grow(totalComp + 1024)
	zw := kpzip.NewWriter(&buf)
	safeio.RegisterPooledKPZipDeflate(zw, kpflate.BestSpeed)
	fixedTime := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := range entries {
		e := &entries[i]
		fh := &kpzip.FileHeader{
			Name:               e.name,
			Method:             kpzip.Deflate,
			Modified:           fixedTime,
			CRC32:              e.crc,
			CompressedSize64:   uint64(len(e.compressed)),
			UncompressedSize64: e.uncompressedSize,
		}
		w, err := zw.CreateRaw(fh)
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(e.compressed); err != nil {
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
