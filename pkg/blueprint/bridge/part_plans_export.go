package bridge

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/cinderflaer/aperture/pkg/blueprint/composite"
	"github.com/cinderflaer/aperture/pkg/blueprint/flatpattern"
	"github.com/cinderflaer/aperture/pkg/blueprint/sheets"
	"github.com/cinderflaer/aperture/pkg/blueprint/standards"
	"github.com/cinderflaer/aperture/pkg/blueprint/vector"
	"github.com/cinderflaer/aperture/pkg/hardware"
	"github.com/cinderflaer/aperture/pkg/model"
)

// BuildCompleteDrawingSet generates all 8 master aerospace production drawing sets
// followed by the dedicated per-part manufacturing sheets (every fuselage/canopy,
// every wing/stabilizer/tail, and the systems/air-tunnels/fuel-plumbing sheet).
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
		span,
		rootC,
		rootC*0.45,
		12,
	)

	master := sheets.GenerateAllSets(m, cfg, []flatpattern.FlatPattern{}, plyBook)
	partPlans, err := sheets.GeneratePartPlans(m, hw, cfg)
	if err != nil {
		return nil, fmt.Errorf("blueprint/bridge: generate part plans: %w", err)
	}

	combined := make([]*vector.SheetDocument, 0, len(master)+len(partPlans))
	combined = append(combined, master...)
	combined = append(combined, partPlans...)
	renumberSheets(combined)
	return combined, nil
}

func renumberSheets(docs []*vector.SheetDocument) {
	total := len(docs)
	for i, doc := range docs {
		if doc == nil {
			continue
		}
		doc.StampSheetNumber(i+1, total)
	}
}

// ExportPartPlanSVGs generates and writes editable layered SVG 1.1 manufacturing sheets
// into dir: 01_master_ga.svg, one file per fuselage and wing/tail part, and
// 99_systems_plumbing_bom.svg. Every exported SVG preserves semantic <g> layers
// (outline, stations, dimensions, titleblock) and is verified free of NaN/Inf.
func ExportPartPlanSVGs(
	dir string,
	m *model.AircraftModel,
	hw *hardware.HardwareLayout,
) ([]string, error) {
	if m == nil {
		return nil, errors.New("blueprint/bridge: nil AircraftModel")
	}
	cleanDir := strings.TrimSpace(dir)
	if cleanDir == "" {
		return nil, errors.New("blueprint/bridge: empty export directory")
	}
	if err := os.MkdirAll(cleanDir, 0o755); err != nil {
		return nil, fmt.Errorf("blueprint/bridge: create export dir %q: %w", cleanDir, err)
	}

	cfg := sheets.SheetConfig{
		Format:        standards.FormatISOA1,
		Units:         standards.UnitsMM,
		Projection:    standards.ProjectionThirdAngle,
		ReleaseStatus: standards.ReleaseProduction,
		Hardware:      hw,
	}

	master := sheets.GenerateAllSets(m, cfg, []flatpattern.FlatPattern{}, composite.PlyBook{})
	partPlans, err := sheets.GeneratePartPlans(m, hw, cfg)
	if err != nil {
		return nil, fmt.Errorf("blueprint/bridge: generate part plans: %w", err)
	}

	// Re-stamp every sheet in the final ZIP order with unique sequential SHEET K OF N.
	orderedDocs := make([]*vector.SheetDocument, 0, 1+len(partPlans))
	if len(master) > 0 {
		orderedDocs = append(orderedDocs, master[0])
	}
	orderedDocs = append(orderedDocs, partPlans...)
	renumberSheets(orderedDocs)

	type namedSheet struct {
		filename string
		doc      *vector.SheetDocument
	}
	entries := make([]namedSheet, 0, 1+len(partPlans))
	if len(master) > 0 {
		entries = append(entries, namedSheet{
			filename: "01_master_ga.svg",
			doc:      master[0],
		})
	}

	usedNames := map[string]int{"01_master_ga.svg": 1}
	seq := 2
	nFus := len(m.Geometry.Fuselages)
	nWing := len(m.Geometry.Wings)
	nNac := len(m.Geometry.Nacelles)
	nHw := 0
	if hw != nil {
		nHw = len(hw.Items)
	}

	for i, doc := range partPlans {
		var base string
		switch {
		case i < nFus:
			f := m.Geometry.Fuselages[i]
			slug := sanitizeSlug(nonEmptyStr(f.Name, f.ID), fmt.Sprintf("body_%d", i+1))
			base = fmt.Sprintf("%02d_part_fuselage_%s", seq, slug)
			seq++
		case i < nFus+nWing:
			w := m.Geometry.Wings[i-nFus]
			slug := sanitizeSlug(nonEmptyStr(w.Name, w.ID), fmt.Sprintf("surface_%d", i-nFus+1))
			base = fmt.Sprintf("%02d_part_wing_%s", seq, slug)
			seq++
		case i < nFus+nWing+nNac:
			nac := m.Geometry.Nacelles[i-nFus-nWing]
			slug := sanitizeSlug(nonEmptyStr(nac.Name, nac.ID), fmt.Sprintf("nacelle_%d", i-nFus-nWing+1))
			base = fmt.Sprintf("%02d_part_nacelle_%s", seq, slug)
			seq++
		case i < nFus+nWing+nNac+nHw && hw != nil:
			it := hw.Items[i-nFus-nWing-nNac]
			slug := sanitizeSlug(nonEmptyStr(it.Name, it.ID), fmt.Sprintf("hw_%d", i-nFus-nWing-nNac+1))
			base = fmt.Sprintf("%02d_part_hardware_%s", seq, slug)
			seq++
		default:
			if seq <= 99 {
				base = "99_systems_plumbing_bom"
			} else {
				base = fmt.Sprintf("%02d_systems_plumbing_bom", seq)
			}
		}

		baseKey := base + ".svg"
		fname := baseKey
		if count := usedNames[baseKey]; count > 0 {
			fname = fmt.Sprintf("%s_%d.svg", base, count+1)
		}
		usedNames[baseKey]++
		entries = append(entries, namedSheet{filename: fname, doc: doc})
	}

	written := make([]string, 0, len(entries))
	for _, entry := range entries {
		if err := validateSheetFinite(entry.doc); err != nil {
			return nil, fmt.Errorf("blueprint/bridge: validate sheet %s: %w", entry.filename, err)
		}
		svgBytes, err := vector.ExportSVG(entry.doc)
		if err != nil {
			return nil, fmt.Errorf("blueprint/bridge: export svg %s: %w", entry.filename, err)
		}
		if err := validateSVGBytes(svgBytes); err != nil {
			return nil, fmt.Errorf("blueprint/bridge: invalid svg %s: %w", entry.filename, err)
		}
		outPath := filepath.Join(cleanDir, entry.filename)
		if err := os.WriteFile(outPath, svgBytes, 0o644); err != nil {
			return nil, fmt.Errorf("blueprint/bridge: write svg %q: %w", outPath, err)
		}
		written = append(written, outPath)
	}

	return written, nil
}

func validateSheetFinite(doc *vector.SheetDocument) error {
	if doc == nil {
		return errors.New("nil SheetDocument")
	}
	check := func(v float64, ctx string) error {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return fmt.Errorf("non-finite coordinate (%v) in %s", v, ctx)
		}
		return nil
	}
	for i, ln := range doc.Lines {
		if err := check(ln.A.X, fmt.Sprintf("line[%d].A.X", i)); err != nil {
			return err
		}
		if err := check(ln.A.Y, fmt.Sprintf("line[%d].A.Y", i)); err != nil {
			return err
		}
		if err := check(ln.B.X, fmt.Sprintf("line[%d].B.X", i)); err != nil {
			return err
		}
		if err := check(ln.B.Y, fmt.Sprintf("line[%d].B.Y", i)); err != nil {
			return err
		}
	}
	for i, pl := range doc.Polylines {
		for j, pt := range pl.Points {
			if err := check(pt.X, fmt.Sprintf("polyline[%d].Points[%d].X", i, j)); err != nil {
				return err
			}
			if err := check(pt.Y, fmt.Sprintf("polyline[%d].Points[%d].Y", i, j)); err != nil {
				return err
			}
		}
	}
	for i, c := range doc.Circles {
		if err := check(c.Center.X, fmt.Sprintf("circle[%d].X", i)); err != nil {
			return err
		}
		if err := check(c.Center.Y, fmt.Sprintf("circle[%d].Y", i)); err != nil {
			return err
		}
		if err := check(c.Radius, fmt.Sprintf("circle[%d].R", i)); err != nil {
			return err
		}
	}
	for i, a := range doc.Arcs {
		if err := check(a.Center.X, fmt.Sprintf("arc[%d].X", i)); err != nil {
			return err
		}
		if err := check(a.Center.Y, fmt.Sprintf("arc[%d].Y", i)); err != nil {
			return err
		}
		if err := check(a.Radius, fmt.Sprintf("arc[%d].R", i)); err != nil {
			return err
		}
		if err := check(a.StartRad, fmt.Sprintf("arc[%d].StartRad", i)); err != nil {
			return err
		}
		if err := check(a.EndRad, fmt.Sprintf("arc[%d].EndRad", i)); err != nil {
			return err
		}
	}
	for i, bz := range doc.Beziers {
		for pi, pt := range []struct {
			x, y float64
		}{{bz.P0.X, bz.P0.Y}, {bz.P1.X, bz.P1.Y}, {bz.P2.X, bz.P2.Y}, {bz.P3.X, bz.P3.Y}} {
			if err := check(pt.x, fmt.Sprintf("bezier[%d].P%d.X", i, pi)); err != nil {
				return err
			}
			if err := check(pt.y, fmt.Sprintf("bezier[%d].P%d.Y", i, pi)); err != nil {
				return err
			}
		}
	}
	for i, t := range doc.Texts {
		if err := check(t.Pos.X, fmt.Sprintf("text[%d].X", i)); err != nil {
			return err
		}
		if err := check(t.Pos.Y, fmt.Sprintf("text[%d].Y", i)); err != nil {
			return err
		}
		if err := check(t.HeightMM, fmt.Sprintf("text[%d].H", i)); err != nil {
			return err
		}
	}
	return nil
}

func validateSVGBytes(svg []byte) error {
	if !bytes.Contains(svg, []byte("<svg")) {
		return errors.New("missing <svg> root element")
	}
	for _, bad := range [][]byte{[]byte("NaN"), []byte("+Inf"), []byte("-Inf")} {
		if bytes.Contains(svg, bad) {
			return fmt.Errorf("svg contains non-finite token %q", string(bad))
		}
	}
	return nil
}

func sanitizeSlug(s, fallback string) string {
	trimmed := strings.ToLower(strings.TrimSpace(s))
	if trimmed == "" {
		return fallback
	}
	var b strings.Builder
	b.Grow(len(trimmed))
	prevUnderscore := false
	for i := 0; i < len(trimmed); i++ {
		c := trimmed[i]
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

func nonEmptyStr(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}

// InteractivePartEntry describes one blueprint sheet inside ExportInteractiveBlueprintZip.
type InteractivePartEntry struct {
	SheetID    string  `json:"sheet_id"`
	PartID     string  `json:"part_id"`
	PartName   string  `json:"part_name"`
	PartNumber string  `json:"part_number"`
	Category   string  `json:"category"`
	MassKg     float64 `json:"mass_kg"`
	Material   string  `json:"material"`
	Scale      string  `json:"scale"`
	SVGFile    string  `json:"svg_file"`
	IsMasterGA bool    `json:"is_master_ga,omitempty"`
}

// ExportInteractiveBlueprintZip builds a self-contained deterministic offline ZIP bundle
// containing:
//   - index.html: industrial CAD dark/paper single-file HTML5 viewer with clickable SVG
//     hit regions, searchable part list, wheel zoom, drag pan, Fit, Download SVG, and Esc back
//   - parts_index.json & parts_list.csv: named part catalogs
//   - blueprints/00_general_arrangement.svg + blueprints/01_<part_slug>.svg .. NN_<part_slug>.svg
func ExportInteractiveBlueprintZip(m *model.AircraftModel, hw *hardware.HardwareLayout) ([]byte, error) {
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

	master := sheets.GenerateAllSets(m, cfg, []flatpattern.FlatPattern{}, composite.PlyBook{})
	partPlans, err := sheets.GeneratePartPlans(m, hw, cfg)
	if err != nil {
		return nil, fmt.Errorf("blueprint/bridge: generate part plans: %w", err)
	}

	// Re-stamp every sheet in the final ZIP order with unique sequential SHEET K OF N.
	orderedDocs := make([]*vector.SheetDocument, 0, 1+len(partPlans))
	if len(master) > 0 {
		orderedDocs = append(orderedDocs, master[0])
	}
	orderedDocs = append(orderedDocs, partPlans...)
	renumberSheets(orderedDocs)

	type bundleSheet struct {
		entry    InteractivePartEntry
		svgBytes []byte
	}
	var all []bundleSheet
	usedNames := map[string]int{"00_general_arrangement.svg": 1}

	if len(master) > 0 {
		ga := master[0]
		if err := validateSheetFinite(ga); err != nil {
			return nil, fmt.Errorf("blueprint/bridge: validate GA sheet: %w", err)
		}
		svgBytes, err := vector.ExportSVG(ga)
		if err != nil {
			return nil, fmt.Errorf("blueprint/bridge: export GA svg: %w", err)
		}
		if err := validateSVGBytes(svgBytes); err != nil {
			return nil, fmt.Errorf("blueprint/bridge: invalid GA svg: %w", err)
		}
		all = append(all, bundleSheet{
			entry: InteractivePartEntry{
				SheetID:    ga.SheetID,
				PartID:     "GENERAL_ARRANGEMENT",
				PartName:   "General Arrangement (3-View + Sections)",
				PartNumber: ga.TitleBlock.DrawingNumber,
				Category:   "master",
				MassKg:     ga.TitleBlock.MassKg,
				Material:   ga.TitleBlock.MaterialSpec,
				Scale:      ga.TitleBlock.ScaleLabel,
				SVGFile:    "blueprints/00_general_arrangement.svg",
				IsMasterGA: true,
			},
			svgBytes: svgBytes,
		})
	}

	nFus := len(m.Geometry.Fuselages)
	nWing := len(m.Geometry.Wings)
	nNac := len(m.Geometry.Nacelles)
	nHw := 0
	if hw != nil {
		nHw = len(hw.Items)
	}

	seq := 1
	for i, doc := range partPlans {
		if err := validateSheetFinite(doc); err != nil {
			return nil, fmt.Errorf("blueprint/bridge: validate part sheet %s: %w", doc.SheetID, err)
		}
		svgBytes, err := vector.ExportSVG(doc)
		if err != nil {
			return nil, fmt.Errorf("blueprint/bridge: export part svg %s: %w", doc.SheetID, err)
		}
		if err := validateSVGBytes(svgBytes); err != nil {
			return nil, fmt.Errorf("blueprint/bridge: invalid part svg %s: %w", doc.SheetID, err)
		}

		var partID, partName, category, slug string
		switch {
		case i < nFus:
			f := m.Geometry.Fuselages[i]
			partID = nonEmptyStr(f.ID, fmt.Sprintf("FUS_%d", i+1))
			partName = nonEmptyStr(f.Name, partID)
			category = "fuselage"
			if f.IsCanopy() {
				category = "canopy"
			}
			slug = sanitizeSlug(partName, fmt.Sprintf("fuselage_%d", i+1))
		case i < nFus+nWing:
			w := m.Geometry.Wings[i-nFus]
			partID = nonEmptyStr(w.ID, fmt.Sprintf("WING_%d", i-nFus+1))
			partName = nonEmptyStr(w.Name, partID)
			category = "wing"
			if w.Role == "hstab" || w.Role == "vstab" || w.Role == "vtail" {
				category = "tail"
			}
			slug = sanitizeSlug(partName, fmt.Sprintf("wing_%d", i-nFus+1))
		case i < nFus+nWing+nNac:
			nac := m.Geometry.Nacelles[i-nFus-nWing]
			partID = nonEmptyStr(nac.ID, fmt.Sprintf("NAC_%d", i-nFus-nWing+1))
			partName = nonEmptyStr(nac.Name, partID)
			category = "nacelle"
			slug = sanitizeSlug(partName, fmt.Sprintf("nacelle_%d", i-nFus-nWing+1))
		case i < nFus+nWing+nNac+nHw && hw != nil:
			it := hw.Items[i-nFus-nWing-nNac]
			partID = nonEmptyStr(it.ID, fmt.Sprintf("HW_%d", i-nFus-nWing-nNac+1))
			partName = nonEmptyStr(it.Name, partID)
			category = string(it.Category)
			if category == "" {
				category = "hardware"
			}
			slug = sanitizeSlug(partName, fmt.Sprintf("hardware_%d", i-nFus-nWing-nNac+1))
		default:
			partID = "SYSTEMS_PLUMBING"
			partName = "Systems, Air Tunnels & Fuel Plumbing"
			category = "systems"
			slug = "systems_plumbing_bom"
		}

		base := fmt.Sprintf("%02d_%s", seq, slug)
		seq++
		fname := base + ".svg"
		if cnt := usedNames[fname]; cnt > 0 {
			fname = fmt.Sprintf("%s_%d.svg", base, cnt+1)
		}
		usedNames[fname]++

		all = append(all, bundleSheet{
			entry: InteractivePartEntry{
				SheetID:    doc.SheetID,
				PartID:     partID,
				PartName:   partName,
				PartNumber: doc.TitleBlock.PartNumber,
				Category:   category,
				MassKg:     doc.TitleBlock.MassKg,
				Material:   doc.TitleBlock.MaterialSpec,
				Scale:      doc.TitleBlock.ScaleLabel,
				SVGFile:    "blueprints/" + fname,
			},
			svgBytes: svgBytes,
		})
	}

	// Build parts_index.json and parts_list.csv.
	entries := make([]InteractivePartEntry, len(all))
	svgMap := make(map[string]string, len(all))
	for i, bs := range all {
		entries[i] = bs.entry
		svgMap[bs.entry.SheetID] = string(bs.svgBytes)
	}
	indexJSON, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("blueprint/bridge: marshal parts_index.json: %w", err)
	}

	var csvBuf bytes.Buffer
	cw := csv.NewWriter(&csvBuf)
	_ = cw.Write([]string{"SheetID", "PartID", "PartName", "PartNumber", "Category", "MassKg", "Material", "Scale", "SVGFile"})
	for _, e := range entries {
		_ = cw.Write([]string{
			e.SheetID,
			e.PartID,
			e.PartName,
			e.PartNumber,
			e.Category,
			fmt.Sprintf("%.2f", e.MassKg),
			e.Material,
			e.Scale,
			e.SVGFile,
		})
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		return nil, fmt.Errorf("blueprint/bridge: write parts_list.csv: %w", err)
	}

	htmlBytes, err := renderInteractiveBlueprintHTML(nonEmptyStr(m.Meta.Name, m.Meta.ID), entries, svgMap)
	if err != nil {
		return nil, fmt.Errorf("blueprint/bridge: render index.html: %w", err)
	}

	// Write deterministic ZIP archive (fixed ModTime = epoch).
	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	writeFile := func(name string, data []byte) error {
		hdr := &zip.FileHeader{
			Name:     name,
			Method:   zip.Deflate,
			Modified: time.Unix(0, 0).UTC(),
		}
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			return err
		}
		_, err = w.Write(data)
		return err
	}

	if err := writeFile("index.html", htmlBytes); err != nil {
		return nil, err
	}
	if err := writeFile("parts_index.json", indexJSON); err != nil {
		return nil, err
	}
	if err := writeFile("parts_list.csv", csvBuf.Bytes()); err != nil {
		return nil, err
	}
	for _, bs := range all {
		if err := writeFile(bs.entry.SVGFile, bs.svgBytes); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, fmt.Errorf("blueprint/bridge: close interactive zip: %w", err)
	}
	return zipBuf.Bytes(), nil
}

func safeInlineJSON(v any) (template.JS, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	// Escape HTML-sensitive sequences so embedded JSON cannot break out of <script>.
	s := string(raw)
	s = strings.ReplaceAll(s, "<", `\u003c`)
	s = strings.ReplaceAll(s, ">", `\u003e`)
	s = strings.ReplaceAll(s, "&", `\u0026`)
	return template.JS(s), nil
}

var interactiveHTMLTmpl = template.Must(template.New("interactive_blueprints").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="UTF-8">
<meta name="viewport" content="width=device-width, initial-scale=1.0">
<title>{{.AircraftName}} — ISO Blueprint Archive</title>
<style>
*{box-sizing:border-box;margin:0;padding:0}
:root{--bg:#181B1F;--hdr:#1C1F24;--panel:#22262C;--input:#2B3038;--bdr:#343A44;--bdr2:#47505E;--txt:#E6EDF3;--muted:#8B949E;--accent:#2F74D0;--paper:#FFFFFF}
body{font-family:ui-monospace,SFMono-Regular,Menlo,Monaco,Consolas,monospace;background:var(--bg);color:var(--txt);height:100vh;display:flex;flex-direction:column;overflow:hidden;font-size:12px}
header{height:38px;background:var(--hdr);border-bottom:1px solid var(--bdr);display:flex;align-items:center;gap:6px;padding:0 10px;flex-shrink:0}
.title{font-weight:700;letter-spacing:.4px;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.sep{width:1px;height:18px;background:var(--bdr);margin:0 4px}
button{background:var(--input);color:var(--txt);border:1px solid var(--bdr2);border-radius:1px;padding:4px 8px;font:inherit;font-size:11px;cursor:pointer}
button:hover{border-color:#79C0FF}
button.active{background:#243B5C;border-color:var(--accent)}
.spacer{flex:1}
main{flex:1;display:flex;min-height:0}
aside{width:300px;background:var(--panel);border-right:1px solid var(--bdr);display:flex;flex-direction:column;flex-shrink:0}
.search-box{padding:8px;border-bottom:1px solid var(--bdr)}
.search-box input{width:100%;background:var(--input);color:var(--txt);border:1px solid var(--bdr2);border-radius:1px;padding:5px 7px;font:inherit;font-size:11px}
.part-list{flex:1;overflow-y:auto}
.part-item{padding:7px 10px;border-bottom:1px solid var(--bdr);cursor:pointer;display:flex;flex-direction:column;gap:2px}
.part-item:hover{background:#282E36}
.part-item.active{background:#1F3147;border-left:2px solid var(--accent)}
.part-name{font-weight:600;color:var(--txt)}
.part-meta{font-size:10px;color:var(--muted);display:flex;justify-content:space-between;gap:6px}
.viewport{flex:1;position:relative;overflow:hidden;background:#121519;cursor:grab}
.viewport.dragging{cursor:grabbing}
.stage{position:absolute;top:0;left:0;transform-origin:0 0;background:var(--paper);border:1px solid var(--bdr2)}
.stage svg{display:block;width:100%;height:100%}
.stage .part-hit{cursor:pointer}
.stage .part-hit:hover rect{fill:rgba(47,116,208,0.16);stroke:#2F74D0;stroke-width:1.2}
.hud{position:absolute;right:10px;bottom:10px;background:var(--hdr);border:1px solid var(--bdr);padding:4px 8px;font-size:11px;color:var(--muted)}
</style>
</head>
<body>
<header>
  <button id="btnBack" title="Return to General Arrangement (Esc)">&larr; Back (Esc)</button>
  <div class="sep"></div>
  <div class="title" id="activeTitle">{{.AircraftName}}</div>
  <div class="spacer"></div>
  <button id="btnFit">Fit</button>
  <button id="btn100">100%</button>
  <button id="btnOut">-</button>
  <span id="zoomLbl">100%</span>
  <button id="btnIn">+</button>
  <div class="sep"></div>
  <button id="btnDownload">Download SVG</button>
</header>
<main>
  <aside>
    <div class="search-box"><input id="search" type="text" placeholder="Filter parts (wing, canopy, engine...)"></div>
    <div class="part-list" id="partList"></div>
  </aside>
  <section class="viewport" id="viewport">
    <div class="stage" id="stage"></div>
    <div class="hud" id="hud">Click any part on the General Arrangement to open its ISO blueprint. Press Esc to return.</div>
  </section>
</main>
<script>
const PARTS = {{.PartsJSON}};
const SVGS = {{.SVGsJSON}};
const masterSheetId = (PARTS.find(p => p.is_master_ga) || PARTS[0] || {}).sheet_id || "";
let activeSheetId = masterSheetId;
let zoom = 1, panX = 16, panY = 16, dragging = false, lx = 0, ly = 0;

const partListEl = document.getElementById("partList");
const stageEl = document.getElementById("stage");
const viewportEl = document.getElementById("viewport");
const titleEl = document.getElementById("activeTitle");
const zoomLbl = document.getElementById("zoomLbl");
const hudEl = document.getElementById("hud");
const searchEl = document.getElementById("search");

function applyTransform() {
  stageEl.style.transform = "translate(" + panX + "px," + panY + "px) scale(" + zoom + ")";
  zoomLbl.textContent = Math.round(zoom * 100) + "%";
}

function fitSheet() {
  const svg = stageEl.querySelector("svg");
  if (!svg) return;
  const vb = svg.viewBox && svg.viewBox.baseVal;
  const sw = (vb && vb.width) ? vb.width : 841;
  const sh = (vb && vb.height) ? vb.height : 594;
  stageEl.style.width = sw + "px";
  stageEl.style.height = sh + "px";
  const r = viewportEl.getBoundingClientRect();
  zoom = Math.max(0.25, Math.min((r.width - 24) / sw, (r.height - 24) / sh));
  panX = (r.width - sw * zoom) * 0.5;
  panY = (r.height - sh * zoom) * 0.5;
  applyTransform();
}

function renderList() {
  const q = (searchEl.value || "").trim().toLowerCase();
  partListEl.textContent = "";
  PARTS.forEach(p => {
    const hay = (p.part_name + " " + p.part_number + " " + p.category + " " + p.part_id).toLowerCase();
    if (q && !hay.includes(q)) return;
    const div = document.createElement("div");
    div.className = "part-item" + (p.sheet_id === activeSheetId ? " active" : "");
    const nm = document.createElement("div");
    nm.className = "part-name";
    nm.textContent = p.part_name;
    const meta = document.createElement("div");
    meta.className = "part-meta";
    const left = document.createElement("span");
    left.textContent = p.part_number + " · " + p.category.toUpperCase();
    const right = document.createElement("span");
    right.textContent = p.mass_kg > 0 ? p.mass_kg.toFixed(1) + " kg" : p.scale;
    meta.appendChild(left);
    meta.appendChild(right);
    div.appendChild(nm);
    div.appendChild(meta);
    div.addEventListener("click", () => selectSheet(p.sheet_id));
    partListEl.appendChild(div);
  });
}

function selectSheet(sheetId) {
  if (!SVGS[sheetId]) return;
  activeSheetId = sheetId;
  const part = PARTS.find(p => p.sheet_id === sheetId);
  titleEl.textContent = part ? (part.part_name + "  [" + part.part_number + "]") : sheetId;
  stageEl.innerHTML = SVGS[sheetId];
  stageEl.querySelectorAll(".part-hit").forEach(g => {
    const target = g.getAttribute("data-target-sheet");
    const pname = g.getAttribute("data-part-name") || g.getAttribute("data-part-id");
    g.addEventListener("mouseenter", () => { hudEl.textContent = "Click to open ISO blueprint: " + pname; });
    g.addEventListener("mouseleave", () => { hudEl.textContent = "Click any part on the General Arrangement to open its ISO blueprint. Press Esc to return."; });
    g.addEventListener("click", ev => {
      ev.stopPropagation();
      if (target && SVGS[target]) selectSheet(target);
    });
  });
  renderList();
  fitSheet();
}

document.getElementById("btnBack").addEventListener("click", () => selectSheet(masterSheetId));
document.getElementById("btnFit").addEventListener("click", fitSheet);
document.getElementById("btn100").addEventListener("click", () => { zoom = 1; applyTransform(); });
document.getElementById("btnIn").addEventListener("click", () => { zoom = Math.min(16, zoom * 1.25); applyTransform(); });
document.getElementById("btnOut").addEventListener("click", () => { zoom = Math.max(0.25, zoom * 0.8); applyTransform(); });
document.getElementById("btnDownload").addEventListener("click", () => {
  const part = PARTS.find(p => p.sheet_id === activeSheetId);
  const svgStr = SVGS[activeSheetId];
  if (!svgStr) return;
  const blob = new Blob([svgStr], {type: "image/svg+xml;charset=utf-8"});
  const a = document.createElement("a");
  a.href = URL.createObjectURL(blob);
  a.download = part ? part.svg_file.split("/").pop() : (activeSheetId + ".svg");
  a.click();
  setTimeout(() => URL.revokeObjectURL(a.href), 1000);
});

searchEl.addEventListener("input", renderList);
window.addEventListener("keydown", ev => {
  if (ev.key === "Escape" && activeSheetId !== masterSheetId) {
    selectSheet(masterSheetId);
  }
});

viewportEl.addEventListener("mousedown", ev => {
  dragging = true; lx = ev.clientX; ly = ev.clientY;
  viewportEl.classList.add("dragging");
});
window.addEventListener("mousemove", ev => {
  if (!dragging) return;
  panX += ev.clientX - lx; panY += ev.clientY - ly;
  lx = ev.clientX; ly = ev.clientY;
  applyTransform();
});
window.addEventListener("mouseup", () => { dragging = false; viewportEl.classList.remove("dragging"); });
viewportEl.addEventListener("wheel", ev => {
  ev.preventDefault();
  const rect = viewportEl.getBoundingClientRect();
  const mx = ev.clientX - rect.left, my = ev.clientY - rect.top;
  const oldZ = zoom;
  zoom = Math.max(0.25, Math.min(16, oldZ * Math.exp(-ev.deltaY * 0.0018)));
  panX = mx - (mx - panX) * (zoom / oldZ);
  panY = my - (my - panY) * (zoom / oldZ);
  applyTransform();
}, {passive: false});
window.addEventListener("resize", fitSheet);

selectSheet(masterSheetId);
</script>
</body>
</html>
`))

func renderInteractiveBlueprintHTML(aircraftName string, entries []InteractivePartEntry, svgMap map[string]string) ([]byte, error) {
	partsJS, err := safeInlineJSON(entries)
	if err != nil {
		return nil, err
	}
	svgsJS, err := safeInlineJSON(svgMap)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	err = interactiveHTMLTmpl.Execute(&out, struct {
		AircraftName string
		PartsJSON    template.JS
		SVGsJSON     template.JS
	}{
		AircraftName: nonEmptyStr(aircraftName, "Aperture Aircraft"),
		PartsJSON:    partsJS,
		SVGsJSON:     svgsJS,
	})
	if err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
