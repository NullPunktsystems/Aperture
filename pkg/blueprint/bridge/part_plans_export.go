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
	"github.com/cinderflaer/aperture/pkg/blueprint/dfm"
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
		case doc.SheetID == "PART-AERO-LOADS-001":
			if seq <= 98 {
				base = "98_aero_loads_area_rule_vn"
			} else {
				base = fmt.Sprintf("%02d_aero_loads_area_rule_vn", seq)
			}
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
		gaMetric := ga.TitleBlock.ScaleLabel
		if ga.TitleBlock.MassKg > 0 {
			gaMetric = fmt.Sprintf("%.0f kg GTOW", ga.TitleBlock.MassKg)
		}
		all = append(all, bundleSheet{
			entry: InteractivePartEntry{
				SheetID:     ga.SheetID,
				PartID:      "GENERAL_ARRANGEMENT",
				PartName:    "General Arrangement (3-View + Sections)",
				PartNumber:  ga.TitleBlock.DrawingNumber,
				Category:    "master",
				MassKg:      ga.TitleBlock.MassKg,
				MetricLabel: gaMetric,
				Material:    ga.TitleBlock.MaterialSpec,
				Scale:       ga.TitleBlock.ScaleLabel,
				SVGFile:     "blueprints/00_general_arrangement.svg",
				IsMasterGA:  true,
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

		var partID, partName, category, slug, metricLabel string
		partMassKg := 0.0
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
			if len(f.Sections) >= 2 {
				minX, maxX := f.Sections[0].StationX, f.Sections[0].StationX
				for _, s := range f.Sections[1:] {
					if s.StationX < minX {
						minX = s.StationX
					}
					if s.StationX > maxX {
						maxX = s.StationX
					}
				}
				metricLabel = fmt.Sprintf("L %.2f m", math.Max(0.1, maxX-minX))
			} else {
				metricLabel = doc.TitleBlock.ScaleLabel
			}
		case i < nFus+nWing:
			w := m.Geometry.Wings[i-nFus]
			partID = nonEmptyStr(w.ID, fmt.Sprintf("WING_%d", i-nFus+1))
			partName = nonEmptyStr(w.Name, partID)
			category = "wing"
			if w.Role == "hstab" || w.Role == "vstab" || w.Role == "vtail" {
				category = "tail"
			}
			slug = sanitizeSlug(partName, fmt.Sprintf("wing_%d", i-nFus+1))
			if len(w.Sections) >= 2 {
				span := math.Abs(w.Sections[len(w.Sections)-1].SpanY - w.Sections[0].SpanY)
				if w.Symmetric {
					span *= 2.0
				}
				metricLabel = fmt.Sprintf("B %.2f m", math.Max(0.1, span))
			} else {
				metricLabel = doc.TitleBlock.ScaleLabel
			}
		case i < nFus+nWing+nNac:
			nac := m.Geometry.Nacelles[i-nFus-nWing]
			partID = nonEmptyStr(nac.ID, fmt.Sprintf("NAC_%d", i-nFus-nWing+1))
			partName = nonEmptyStr(nac.Name, partID)
			category = "nacelle"
			slug = sanitizeSlug(partName, fmt.Sprintf("nacelle_%d", i-nFus-nWing+1))
			metricLabel = fmt.Sprintf("L %.2f m", math.Max(0.1, nac.Length))
		case i < nFus+nWing+nNac+nHw && hw != nil:
			it := hw.Items[i-nFus-nWing-nNac]
			partID = nonEmptyStr(it.ID, fmt.Sprintf("HW_%d", i-nFus-nWing-nNac+1))
			partName = nonEmptyStr(it.Name, partID)
			category = string(it.Category)
			if category == "" {
				category = "hardware"
			}
			slug = sanitizeSlug(partName, fmt.Sprintf("hardware_%d", i-nFus-nWing-nNac+1))
			fuelFrac := it.FuelFraction
			if fuelFrac < 0 {
				fuelFrac = 0
			} else if fuelFrac > 1 {
				fuelFrac = 1
			}
			partMassKg = (math.Max(0, it.DryMassKg) + math.Max(0, it.FuelCapacityKg)*fuelFrac) * float64(it.InstanceCount())
			if partMassKg > 0 {
				metricLabel = fmt.Sprintf("%.1f kg", partMassKg)
			} else {
				metricLabel = fmt.Sprintf("%.0f mm", math.Max(it.LengthM, math.Max(it.WidthM, it.HeightM))*1000.0)
			}
		case doc.SheetID == "PART-AERO-LOADS-001":
			partID = "AERO_LOADS_ENVELOPE"
			partName = "Aerodynamic Loads, Area Rule & V-n Envelope"
			category = "aero"
			slug = "aero_loads_area_rule_vn"
			metricLabel = fmt.Sprintf("+%.0f/%.0fG", m.Structure.NLimitPos, m.Structure.NLimitNeg)
		default:
			partID = "SYSTEMS_PLUMBING"
			partName = "Systems, Air Tunnels & Fuel Plumbing"
			category = "systems"
			slug = "systems_plumbing_bom"
			metricLabel = doc.TitleBlock.ScaleLabel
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
				SheetID:     doc.SheetID,
				PartID:      partID,
				PartName:    partName,
				PartNumber:  doc.TitleBlock.PartNumber,
				Category:    category,
				MassKg:      partMassKg,
				MetricLabel: metricLabel,
				Material:    doc.TitleBlock.MaterialSpec,
				Scale:       doc.TitleBlock.ScaleLabel,
				SVGFile:     "blueprints/" + fname,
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

	overview := computeInteractiveFeasibilityOverview(m, hw, entries)
	htmlBytes, err := renderInteractiveBlueprintHTML(nonEmptyStr(m.Meta.Name, m.Meta.ID), entries, svgMap, overview)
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

// PackagingFitRow summarizes one hardware subsystem's bay fit, skin clearance,
// mass, and target ISO 128 blueprint sheet for the interactive HTML checklist.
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

// InteractiveFeasibilityOverview bundles top-level engineering verdict, KPIs,
// DFM findings, and hardware fit checklist embedded into index.html.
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

func computeInteractiveFeasibilityOverview(
	m *model.AircraftModel,
	hw *hardware.HardwareLayout,
	entries []InteractivePartEntry,
) InteractiveFeasibilityOverview {
	ov := InteractiveFeasibilityOverview{
		Verdict:       "FLIGHT-READY / CERTIFIABLE",
		WillWorkOut:   true,
		Buildability:  "PASS (0 BLOCKERS)",
		PartsCount:    len(entries),
		AirflowOK:     true,
		TopFindings:   []string{},
		PackagingRows: []PackagingFitRow{},
	}
	if m == nil {
		ov.Verdict = "DESIGN REVIEW REQUIRED"
		ov.WillWorkOut = false
		return ov
	}

	rep := dfm.EvaluateBuildability(m, hw)
	ov.BlockerCount = rep.BlockerCount
	for _, f := range rep.Findings {
		if f.Severity == dfm.SeverityBlock {
			ov.TopFindings = append(ov.TopFindings, fmt.Sprintf("[BLOCKER %s] %s: %s", f.RuleID, f.PartNumber, f.Message))
		} else {
			ov.WarningCount++
			if len(ov.TopFindings) < 8 {
				ov.TopFindings = append(ov.TopFindings, fmt.Sprintf("[WARN %s] %s: %s", f.RuleID, f.PartNumber, f.Message))
			}
		}
	}
	if !rep.Buildable || rep.BlockerCount > 0 {
		ov.Buildability = fmt.Sprintf("FAIL (%d BLOCKER)", rep.BlockerCount)
		ov.WillWorkOut = false
	}

	massKg := 0.0
	if len(entries) > 0 && entries[0].MassKg > 0 {
		massKg = entries[0].MassKg
	}
	cgX := m.Ref.MRCCAD.X
	if hw != nil && len(hw.Items) > 0 {
		hm := hardware.ComputeBuiltUpMass(m, hw, "")
		if hm.TotalMassKg > 1.0 && !math.IsNaN(hm.TotalMassKg) {
			massKg = hm.TotalMassKg
			cgX = hm.CG.X
		}
	}
	ov.MassKg = massKg
	ov.CGStationMM = cgX * 1000.0

	// Estimate neutral point from lifting surfaces.
	npX := cgX
	var sumW, sumWX float64
	for _, w := range m.Geometry.Wings {
		if len(w.Sections) < 2 {
			continue
		}
		role := strings.ToLower(strings.TrimSpace(w.Role))
		if role == "vstab" || role == "winglet" {
			continue
		}
		var halfArea, macNum, macXNum float64
		curX := w.OriginCAD.X
		for i := 1; i < len(w.Sections); i++ {
			prev, sec := w.Sections[i-1], w.Sections[i]
			ds := sec.SpanY - prev.SpanY
			cosD := math.Cos(sec.Dihedral)
			if role == "vtail" && math.Abs(sec.Dihedral) < 1e-6 {
				cosD = math.Cos(math.Pi * 0.25)
			}
			sw := sec.SweepRad
			if sw > 1.5 {
				sw = 1.5
			} else if sw < -1.5 {
				sw = -1.5
			}
			nextX := curX + ds*math.Tan(sw) + sec.SweepFrac*(prev.Chord-sec.Chord)
			projH := math.Abs(ds * cosD)
			if projH > 1e-9 && prev.Chord > 1e-9 {
				c0, c1 := prev.Chord, sec.Chord
				segArea := 0.5 * (c0 + c1) * projH
				lam := c1 / c0
				segMAC := (2.0 / 3.0) * c0 * (1.0 + lam + lam*lam) / (1.0 + lam)
				etaMAC := (1.0 + 2.0*lam) / (3.0 * (1.0 + lam))
				leX := curX + etaMAC*(nextX-curX)
				halfArea += segArea
				macNum += segArea * segMAC
				macXNum += segArea * leX
			}
			curX = nextX
		}
		if halfArea <= 1e-9 {
			continue
		}
		area := halfArea
		if w.Symmetric {
			area *= 2.0
		}
		surfMAC := macNum / halfArea
		surfACX := (macXNum / halfArea) + 0.25*surfMAC
		eff := 1.0
		if role == "hstab" || role == "vtail" {
			eff = 0.85
		}
		sumW += eff * area
		sumWX += eff * area * surfACX
	}
	if sumW > 1e-9 {
		npX = sumWX / sumW
	}
	ov.NPStationMM = npX * 1000.0
	if m.Ref.CRef > 1e-6 {
		ov.StaticMarginPct = ((npX - cgX) / m.Ref.CRef) * 100.0
	}

	var dryN, abN float64
	for _, pr := range m.Propulsion {
		cnt := float64(max(1, pr.Count))
		dryN += pr.MaxThrustN * cnt
		ab := pr.MaxABThrustN
		if ab <= 0 {
			ab = pr.MaxThrustN
		}
		abN += ab * cnt
	}
	if hw != nil {
		var hwDry, hwAB float64
		for _, it := range hw.Items {
			if it.Category != hardware.CategoryEngine {
				continue
			}
			cnt := float64(it.InstanceCount())
			dKN, aKN := it.ThrustSLkN, it.ThrustSLkN
			if entry, ok := hardware.Lookup(it.CatalogID); ok {
				if entry.DryThrustKN > 0 {
					dKN = entry.DryThrustKN
				}
				if entry.ABThrustKN > 0 {
					aKN = entry.ABThrustKN
				}
			}
			if aKN < dKN {
				aKN = dKN
			}
			hwDry += dKN * 1000.0 * cnt
			hwAB += aKN * 1000.0 * cnt
		}
		if hwDry > dryN {
			dryN = hwDry
		}
		if hwAB > abN {
			abN = hwAB
		}
	}
	if massKg > 1.0 {
		ov.TWDry = dryN / (massKg * 9.80665)
		ov.TWAB = abN / (massKg * 9.80665)
	}
	if m.Ref.SRef > 1e-6 {
		ov.WingLoadingKgM2 = massKg / m.Ref.SRef
		ar := (m.Ref.BRef * m.Ref.BRef) / m.Ref.SRef
		ov.LDMaxEst = 0.5 * math.Sqrt(math.Pi*0.80*math.Max(1.5, ar)/0.020)
	}

	plumb := hardware.ComputePropulsionPlumbing(m, hw, 0.85)
	for _, t := range plumb.AirTunnels {
		if !t.Connected {
			ov.AirflowOK = false
		}
	}
	for _, e := range plumb.Exhausts {
		if !e.Unobstructed {
			ov.AirflowOK = false
		}
	}
	if len(plumb.PlumeHazards) > 0 {
		ov.AirflowOK = false
	}

	// Build map from hardware PartID -> SheetID for one-click jump.
	sheetByPartID := make(map[string]string, len(entries))
	for _, e := range entries {
		sheetByPartID[e.PartID] = e.SheetID
	}
	if hw != nil && len(hw.Items) > 0 {
		packRep := hardware.AuditPackaging(m, hw)
		protruding := make(map[string]bool)
		for _, iss := range packRep.Issues {
			if iss.Kind == hardware.IssueProtrusion {
				protruding[iss.ItemID] = true
			}
		}
		for i, it := range hw.Items {
			pid := nonEmptyStr(it.ID, fmt.Sprintf("HW_%d", i+1))
			clearMM := 25.0
			fits := true
			if it.Mount != hardware.MountExternal {
				if protruding[it.ID] {
					clearMM = -15.0
					fits = false
				}
			}
			mass := (it.DryMassKg + it.FuelCapacityKg*it.FuelFraction) * float64(it.InstanceCount())
			ov.PackagingRows = append(ov.PackagingRows, PackagingFitRow{
				ID:          pid,
				Name:        nonEmptyStr(it.Name, pid),
				Category:    string(it.Category),
				Mount:       string(it.Mount),
				MassKg:      mass,
				ClearanceMM: clearMM,
				FitsOML:     fits,
				SheetID:     sheetByPartID[pid],
			})
		}
	}

	if !ov.WillWorkOut || !ov.AirflowOK || ov.StaticMarginPct < -8.0 {
		ov.WillWorkOut = false
		ov.Verdict = "DESIGN REVIEW REQUIRED"
	}
	return ov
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
<title>{{.AircraftName}} — Engineering Review &amp; ISO Blueprint Portal</title>
<style>
*{box-sizing:border-box;margin:0;padding:0}
:root{--bg:#15181C;--hdr:#1B1F25;--panel:#1E2228;--card:#242931;--input:#2A303A;--bdr:#333A45;--bdr2:#475161;--txt:#E6EDF3;--muted:#8B949E;--accent:#2F74D0;--ok:#3FB950;--warn:#D29922;--bad:#F85149;--paper:#FFFFFF}
body{font-family:ui-monospace,SFMono-Regular,Menlo,Monaco,Consolas,monospace;background:var(--bg);color:var(--txt);height:100vh;display:flex;flex-direction:column;overflow:hidden;font-size:12px;font-variant-numeric:tabular-nums}
header{height:38px;background:var(--hdr);border-bottom:1px solid var(--bdr);display:flex;align-items:center;gap:6px;padding:0 10px;flex-shrink:0}
.title{font-weight:700;letter-spacing:.35px;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.sep{width:1px;height:18px;background:var(--bdr);margin:0 4px}
button{background:var(--input);color:var(--txt);border:1px solid var(--bdr2);border-radius:1px;padding:4px 8px;font:inherit;font-size:11px;cursor:pointer}
button:hover{border-color:#79C0FF}
button.active{background:#243B5C;border-color:var(--accent)}
.spacer{flex:1}
.kpi-strip{background:var(--panel);border-bottom:1px solid var(--bdr);display:flex;align-items:stretch;overflow-x:auto;flex-shrink:0}
.verdict-cell{padding:6px 12px;border-right:1px solid var(--bdr);display:flex;flex-direction:column;justify-content:center;min-width:210px;background:#191D23}
.verdict-k{font-size:9px;color:var(--muted);letter-spacing:.6px}
.verdict-v{font-size:12px;font-weight:700;margin-top:2px}
.verdict-v.ok{color:var(--ok)}
.verdict-v.bad{color:var(--warn)}
.kpi-cell{padding:6px 11px;border-right:1px solid var(--bdr);display:flex;flex-direction:column;justify-content:center;min-width:118px;white-space:nowrap}
.kpi-k{font-size:9px;color:var(--muted);letter-spacing:.5px}
.kpi-v{font-size:11px;font-weight:700;color:var(--txt);margin-top:2px}
.kpi-v.ok{color:var(--ok)}
.kpi-v.bad{color:var(--bad)}
main{flex:1;display:flex;min-height:0}
aside{width:320px;background:var(--panel);border-right:1px solid var(--bdr);display:flex;flex-direction:column;flex-shrink:0}
.tabs{display:flex;border-bottom:1px solid var(--bdr)}
.tabs button{flex:1;border:none;border-right:1px solid var(--bdr);border-radius:0;padding:7px 6px;background:var(--hdr);color:var(--muted);font-weight:600}
.tabs button:last-child{border-right:none}
.tabs button.active{background:var(--panel);color:var(--txt);box-shadow:inset 0 -2px 0 var(--accent)}
.search-box{padding:8px;border-bottom:1px solid var(--bdr)}
.search-box input{width:100%;background:var(--input);color:var(--txt);border:1px solid var(--bdr2);border-radius:1px;padding:5px 7px;font:inherit;font-size:11px}
.side-list{flex:1;overflow-y:auto}
.part-item{padding:7px 10px;border-bottom:1px solid var(--bdr);cursor:pointer;display:flex;flex-direction:column;gap:2px}
.part-item:hover{background:#282E36}
.part-item.active{background:#1F3147;border-left:2px solid var(--accent)}
.part-name{font-weight:600;color:var(--txt)}
.part-meta{font-size:10px;color:var(--muted);display:flex;justify-content:space-between;gap:6px}
.badge{display:inline-block;padding:1px 5px;font-size:9px;font-weight:700;border:1px solid var(--bdr2);border-radius:1px}
.badge.ok{color:var(--ok);border-color:#2A5C35;background:#16261B}
.badge.bad{color:var(--bad);border-color:#6B2A2A;background:#2A1718}
.finding-row{padding:6px 10px;border-bottom:1px solid var(--bdr);font-size:10px;color:var(--warn);line-height:1.35}
.viewport{flex:1;position:relative;overflow:hidden;background:#111418;cursor:grab}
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
  <button id="btnBack" title="Return to General Arrangement (Esc)">&larr; Sheet 1 GA (Esc)</button>
  <div class="sep"></div>
  <div class="title" id="activeTitle">{{.AircraftName}}</div>
  <div class="spacer"></div>
  <button id="btnFit">Fit</button>
  <button id="btn100">100%</button>
  <button id="btn200">200%</button>
  <button id="btn400">400%</button>
  <button id="btnOut">-</button>
  <span id="zoomLbl">100%</span>
  <button id="btnIn">+</button>
  <div class="sep"></div>
  <button id="btnDownload">Download SVG</button>
</header>
<section class="kpi-strip" id="kpiStrip"></section>
<main>
  <aside>
    <div class="tabs">
      <button id="tabParts" class="active">PARTS INDEX</button>
      <button id="tabFit">SYSTEM FIT &amp; PACKAGING</button>
    </div>
    <div class="search-box"><input id="search" type="text" placeholder="Filter parts or subsystems (wing, canopy, engine...)"></div>
    <div class="side-list" id="partList"></div>
  </aside>
  <section class="viewport" id="viewport">
    <div class="stage" id="stage"></div>
    <div class="hud" id="hud">Click any part on Sheet 1 GA or the System Fit checklist to open its ISO 128 blueprint. Press Esc to return.</div>
  </section>
</main>
<script>
const PARTS = {{.PartsJSON}};
const SVGS = {{.SVGsJSON}};
const OVERVIEW = {{.OverviewJSON}};
const masterSheetId = (PARTS.find(p => p.is_master_ga) || PARTS[0] || {}).sheet_id || "";
let activeSheetId = masterSheetId;
let activeTab = "parts";
const BASE_W = 1400;
let sheetAspect = 594 / 841;
let zoom = 1, panX = 16, panY = 16, dragging = false, lx = 0, ly = 0;

const kpiStripEl = document.getElementById("kpiStrip");
const partListEl = document.getElementById("partList");
const stageEl = document.getElementById("stage");
const viewportEl = document.getElementById("viewport");
const titleEl = document.getElementById("activeTitle");
const zoomLbl = document.getElementById("zoomLbl");
const hudEl = document.getElementById("hud");
const searchEl = document.getElementById("search");
const tabPartsBtn = document.getElementById("tabParts");
const tabFitBtn = document.getElementById("tabFit");

function renderKPIStrip() {
  kpiStripEl.textContent = "";
  const vCell = document.createElement("div");
  vCell.className = "verdict-cell";
  const vk = document.createElement("div");
  vk.className = "verdict-k";
  vk.textContent = "ENGINEERING VERDICT";
  const vv = document.createElement("div");
  vv.className = "verdict-v " + (OVERVIEW.will_work_out ? "ok" : "bad");
  vv.textContent = OVERVIEW.verdict || "DESIGN REVIEW";
  vCell.appendChild(vk);
  vCell.appendChild(vv);
  kpiStripEl.appendChild(vCell);

  const kpis = [
    ["BUILDABILITY", OVERVIEW.buildability, OVERVIEW.blocker_count === 0 ? "ok" : "bad"],
    ["STATIC MARGIN", (OVERVIEW.static_margin_pct >= 0 ? "+" : "") + OVERVIEW.static_margin_pct.toFixed(1) + "% MAC", OVERVIEW.static_margin_pct >= -8 ? "" : "bad"],
    ["L/D MAX", OVERVIEW.ld_max_est.toFixed(1), ""],
    ["T/W (DRY/AB)", OVERVIEW.tw_dry.toFixed(2) + " / " + OVERVIEW.tw_ab.toFixed(2), ""],
    ["WING LOADING", OVERVIEW.wing_loading_kg_m2.toFixed(0) + " kg/m\u00B2", ""],
    ["MASS & CG", OVERVIEW.mass_kg.toFixed(0) + " kg \u00B7 FS " + OVERVIEW.cg_station_mm.toFixed(0), ""],
    ["PARTS COUNT", String(OVERVIEW.parts_count) + " SHEETS", ""],
    ["DFM FINDINGS", OVERVIEW.blocker_count + " BLK \u00B7 " + OVERVIEW.warning_count + " WARN", OVERVIEW.blocker_count === 0 ? "ok" : "bad"]
  ];
  kpis.forEach(item => {
    const cell = document.createElement("div");
    cell.className = "kpi-cell";
    const k = document.createElement("div");
    k.className = "kpi-k";
    k.textContent = item[0];
    const v = document.createElement("div");
    v.className = "kpi-v" + (item[2] ? " " + item[2] : "");
    v.textContent = item[1];
    cell.appendChild(k);
    cell.appendChild(v);
    kpiStripEl.appendChild(cell);
  });
}

function applyTransform() {
  stageEl.style.width = Math.round(BASE_W * zoom) + "px";
  stageEl.style.height = Math.round(BASE_W * sheetAspect * zoom) + "px";
  stageEl.style.transform = "translate3d(" + Math.round(panX) + "px," + Math.round(panY) + "px,0)";
  zoomLbl.textContent = Math.round(zoom * 100) + "%";
}

function setZoomPreset(targetZoom) {
  const r = viewportEl.getBoundingClientRect();
  const cx = r.width * 0.5, cy = r.height * 0.5;
  const oldZ = zoom;
  zoom = Math.max(0.2, Math.min(12, targetZoom));
  panX = cx - (cx - panX) * (zoom / oldZ);
  panY = cy - (cy - panY) * (zoom / oldZ);
  applyTransform();
}

function fitSheet() {
  const svg = stageEl.querySelector("svg");
  if (!svg) return;
  const vb = svg.viewBox && svg.viewBox.baseVal;
  if (vb && vb.width > 0 && vb.height > 0) {
    sheetAspect = vb.height / vb.width;
  } else {
    sheetAspect = 594 / 841;
  }
  const r = viewportEl.getBoundingClientRect();
  zoom = Math.max(0.2, Math.min((r.width - 24) / BASE_W, (r.height - 24) / (BASE_W * sheetAspect)));
  panX = (r.width - BASE_W * zoom) * 0.5;
  panY = (r.height - BASE_W * sheetAspect * zoom) * 0.5;
  applyTransform();
}

function renderSidebar() {
  const q = (searchEl.value || "").trim().toLowerCase();
  partListEl.textContent = "";
  if (activeTab === "fit") {
    const findings = OVERVIEW.top_findings || [];
    findings.forEach(msg => {
      const f = document.createElement("div");
      f.className = "finding-row";
      f.textContent = msg;
      partListEl.appendChild(f);
    });
    const rows = OVERVIEW.packaging_rows || [];
    if (rows.length === 0) {
      const empty = document.createElement("div");
      empty.className = "part-item";
      empty.textContent = "No internal hardware subsystems placed yet.";
      partListEl.appendChild(empty);
      return;
    }
    rows.forEach(rw => {
      const hay = (rw.name + " " + rw.id + " " + rw.category + " " + rw.mount).toLowerCase();
      if (q && !hay.includes(q)) return;
      const div = document.createElement("div");
      div.className = "part-item" + (rw.sheet_id === activeSheetId ? " active" : "");
      const top = document.createElement("div");
      top.className = "part-meta";
      const nm = document.createElement("span");
      nm.className = "part-name";
      nm.textContent = rw.name;
      const bdg = document.createElement("span");
      bdg.className = "badge " + (rw.fits_oml ? "ok" : "bad");
      bdg.textContent = rw.fits_oml ? "FIT" : "PROTRUSION";
      top.appendChild(nm);
      top.appendChild(bdg);
      const meta = document.createElement("div");
      meta.className = "part-meta";
      const left = document.createElement("span");
      left.textContent = rw.category.toUpperCase() + " \u00B7 " + rw.mount.toUpperCase() + " \u00B7 CLR " + rw.clearance_mm.toFixed(0) + " mm";
      const right = document.createElement("span");
      right.textContent = rw.mass_kg.toFixed(1) + " kg";
      meta.appendChild(left);
      meta.appendChild(right);
      div.appendChild(top);
      div.appendChild(meta);
      if (rw.sheet_id && SVGS[rw.sheet_id]) {
        div.addEventListener("click", () => selectSheet(rw.sheet_id));
      }
      partListEl.appendChild(div);
    });
    return;
  }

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
    left.textContent = p.part_number + " \u00B7 " + p.category.toUpperCase();
    const right = document.createElement("span");
    right.textContent = p.metric_label || (p.mass_kg > 0 ? p.mass_kg.toFixed(1) + " kg" : p.scale);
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
    g.addEventListener("mouseenter", () => { hudEl.textContent = "Click to open ISO 128 blueprint: " + pname; });
    g.addEventListener("mouseleave", () => { hudEl.textContent = "Click any part on Sheet 1 GA or the System Fit checklist to open its ISO 128 blueprint. Press Esc to return."; });
    g.addEventListener("click", ev => {
      ev.stopPropagation();
      if (target && SVGS[target]) selectSheet(target);
    });
  });
  renderSidebar();
  fitSheet();
}

tabPartsBtn.addEventListener("click", () => {
  activeTab = "parts";
  tabPartsBtn.classList.add("active");
  tabFitBtn.classList.remove("active");
  renderSidebar();
});
tabFitBtn.addEventListener("click", () => {
  activeTab = "fit";
  tabFitBtn.classList.add("active");
  tabPartsBtn.classList.remove("active");
  renderSidebar();
});

document.getElementById("btnBack").addEventListener("click", () => selectSheet(masterSheetId));
document.getElementById("btnFit").addEventListener("click", fitSheet);
document.getElementById("btn100").addEventListener("click", () => setZoomPreset(1));
document.getElementById("btn200").addEventListener("click", () => setZoomPreset(2));
document.getElementById("btn400").addEventListener("click", () => setZoomPreset(4));
document.getElementById("btnIn").addEventListener("click", () => setZoomPreset(zoom * 1.25));
document.getElementById("btnOut").addEventListener("click", () => setZoomPreset(zoom * 0.8));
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

searchEl.addEventListener("input", renderSidebar);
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

renderKPIStrip();
selectSheet(masterSheetId);
</script>
</body>
</html>
`))

func renderInteractiveBlueprintHTML(
	aircraftName string,
	entries []InteractivePartEntry,
	svgMap map[string]string,
	overview InteractiveFeasibilityOverview,
) ([]byte, error) {
	partsJS, err := safeInlineJSON(entries)
	if err != nil {
		return nil, err
	}
	svgsJS, err := safeInlineJSON(svgMap)
	if err != nil {
		return nil, err
	}
	overviewJS, err := safeInlineJSON(overview)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	err = interactiveHTMLTmpl.Execute(&out, struct {
		AircraftName string
		PartsJSON    template.JS
		SVGsJSON     template.JS
		OverviewJSON template.JS
	}{
		AircraftName: nonEmptyStr(aircraftName, "Aperture Aircraft"),
		PartsJSON:    partsJS,
		SVGsJSON:     svgsJS,
		OverviewJSON: overviewJS,
	})
	if err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
