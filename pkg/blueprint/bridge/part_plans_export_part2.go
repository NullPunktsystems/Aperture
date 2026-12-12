package bridge

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/composite"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/dfm"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/sheets"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/flatpattern"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/standards"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/vector"
	"hash/crc32"
	"html/template"
	"math"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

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

	var (
		master    []*vector.SheetDocument
		partPlans []*vector.SheetDocument
		partErr   error
		genWG     sync.WaitGroup
	)
	genWG.Add(1)
	go func() {
		defer genWG.Done()
		master = sheets.GenerateAllSets(m, cfg, []flatpattern.FlatPattern{}, composite.PlyBook{})
	}()
	partPlans, partErr = sheets.GeneratePartPlans(m, hw, cfg)
	genWG.Wait()
	if partErr != nil {
		return nil, fmt.Errorf("blueprint/bridge: generate part plans: %w", partErr)
	}

	// Re-stamp every sheet in the final ZIP order with unique sequential SHEET K OF N.
	var vsysDoc *vector.SheetDocument
	for _, doc := range master {
		if doc != nil && doc.SheetID == sheets.VehicleSystemsSheetID {
			vsysDoc = doc
			break
		}
	}
	orderedDocs := make([]*vector.SheetDocument, 0, 2+len(partPlans))
	if len(master) > 0 {
		orderedDocs = append(orderedDocs, master[0])
	}
	orderedDocs = append(orderedDocs, partPlans...)
	if vsysDoc != nil {
		orderedDocs = append(orderedDocs, vsysDoc)
	}
	renumberSheets(orderedDocs)

	entries := make([]InteractivePartEntry, 0, len(orderedDocs))
	labels := make([]string, 0, len(orderedDocs))
	usedNames := map[string]int{"00_general_arrangement.svg": 1}

	if len(master) > 0 {
		ga := master[0]
		gaMetric := ga.TitleBlock.ScaleLabel
		if ga.TitleBlock.MassKg > 0 {
			gaMetric = fmt.Sprintf("%.0f kg GTOW", ga.TitleBlock.MassKg)
		}
		entries = append(entries, InteractivePartEntry{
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
		})
		labels = append(labels, "GA")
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

		entries = append(entries, InteractivePartEntry{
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
		})
		labels = append(labels, doc.SheetID)
	}
	if vsysDoc != nil {
		vsBase := fmt.Sprintf("%02d_vehicle_systems", seq)
		seq++
		vsFname := vsBase + ".svg"
		if cnt := usedNames[vsFname]; cnt > 0 {
			vsFname = fmt.Sprintf("%s_%d.svg", vsBase, cnt+1)
		}
		usedNames[vsFname]++
		entries = append(entries, InteractivePartEntry{
			SheetID:     vsysDoc.SheetID,
			PartID:      "VEHICLE_SYSTEMS",
			PartName:    "Vehicle Systems (28V Power, Fuel/Hyd, Cockpit Bus & Kinematics)",
			PartNumber:  vsysDoc.TitleBlock.PartNumber,
			Category:    "systems",
			MassKg:      vsysDoc.TitleBlock.MassKg,
			MetricLabel: "28V / 210 BAR",
			Material:    vsysDoc.TitleBlock.MaterialSpec,
			Scale:       vsysDoc.TitleBlock.ScaleLabel,
			SVGFile:     "blueprints/" + vsFname,
		})
		labels = append(labels, vsysDoc.SheetID)
	}

	// Run feasibility overview concurrently with parallel per-sheet SVG export + JSON quoting.
	var (
		overview InteractiveFeasibilityOverview
		ovWG     sync.WaitGroup
	)
	ovWG.Add(1)
	go func() {
		defer ovWG.Done()
		overview = computeInteractiveFeasibilityOverview(m, hw, entries)
	}()

	svgSlices, quotedSVGs, err := exportValidatedSVGsWithJSON(orderedDocs, labels)
	ovWG.Wait()
	if err != nil {
		return nil, err
	}

	// Assemble deterministic sorted JSON map {"sheetID": "<svg...>"} from pre-quoted entries.
	svgsJS, err := assembleSortedJSONMap(entries, quotedSVGs)
	if err != nil {
		return nil, fmt.Errorf("blueprint/bridge: assemble svgs json: %w", err)
	}
	totalSVGBytes := 0
	for _, s := range svgSlices {
		totalSVGBytes += len(s)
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

	htmlBytes, err := renderInteractiveBlueprintHTML(nonEmptyStr(m.Meta.Name, m.Meta.ID), entries, svgsJS, overview, totalSVGBytes)
	if err != nil {
		return nil, fmt.Errorf("blueprint/bridge: render index.html: %w", err)
	}

	// Pre-compress all ZIP entries in parallel, then stream raw deflated bytes
	// sequentially into zip.Writer in exact deterministic order.
	type rawZipInput struct {
		name string
		data []byte
	}
	zipInputs := make([]rawZipInput, 0, 3+len(entries))
	zipInputs = append(zipInputs,
		rawZipInput{name: "index.html", data: htmlBytes},
		rawZipInput{name: "parts_index.json", data: indexJSON},
		rawZipInput{name: "parts_list.csv", data: csvBuf.Bytes()},
	)
	for i, e := range entries {
		zipInputs = append(zipInputs, rawZipInput{name: e.SVGFile, data: svgSlices[i]})
	}

	type compressedZipEntry struct {
		name             string
		compressed       []byte
		crc32Sum         uint32
		uncompressedSize uint64
	}
	compEntries := make([]compressedZipEntry, len(zipInputs))
	compErrs := make([]error, len(zipInputs))
	compressOne := func(idx int) {
		in := zipInputs[idx]
		var buf bytes.Buffer
		buf.Grow(len(in.data)/3 + 64)
		fw, err := flate.NewWriter(&buf, flate.BestSpeed)
		if err != nil {
			compErrs[idx] = err
			return
		}
		if _, err := fw.Write(in.data); err != nil {
			_ = fw.Close()
			compErrs[idx] = err
			return
		}
		if err := fw.Close(); err != nil {
			compErrs[idx] = err
			return
		}
		compEntries[idx] = compressedZipEntry{
			name:             in.name,
			compressed:       buf.Bytes(),
			crc32Sum:         crc32.ChecksumIEEE(in.data),
			uncompressedSize: uint64(len(in.data)),
		}
	}

	compWorkers := min(runtime.GOMAXPROCS(0), len(zipInputs))
	if compWorkers <= 1 {
		for i := range zipInputs {
			compressOne(i)
		}
	} else {
		var nextIdx atomic.Int64
		var wg sync.WaitGroup
		wg.Add(compWorkers)
		for range compWorkers {
			go func() {
				defer wg.Done()
				for {
					idx := int(nextIdx.Add(1) - 1)
					if idx >= len(zipInputs) {
						return
					}
					compressOne(idx)
				}
			}()
		}
		wg.Wait()
	}
	for _, ce := range compErrs {
		if ce != nil {
			return nil, fmt.Errorf("blueprint/bridge: compress interactive zip entry: %w", ce)
		}
	}

	totalCompressed := 0
	for i := range compEntries {
		totalCompressed += len(compEntries[i].compressed)
	}
	var zipBuf bytes.Buffer
	zipBuf.Grow(totalCompressed + len(compEntries)*128 + 4096)
	zw := zip.NewWriter(&zipBuf)
	epoch := time.Unix(0, 0).UTC()
	for i := range compEntries {
		ce := &compEntries[i]
		hdr := &zip.FileHeader{
			Name:               ce.name,
			Method:             zip.Deflate,
			Modified:           epoch,
			CRC32:              ce.crc32Sum,
			CompressedSize64:   uint64(len(ce.compressed)),
			UncompressedSize64: ce.uncompressedSize,
		}
		w, err := zw.CreateRaw(hdr)
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(ce.compressed); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, fmt.Errorf("blueprint/bridge: close interactive zip: %w", err)
	}
	return zipBuf.Bytes(), nil
}

// exportValidatedSVGsWithJSON validates finiteness, renders SVG XML, checks for
// non-finite tokens, and JSON-quotes each SVG string concurrently across workers.
func exportValidatedSVGsWithJSON(docs []*vector.SheetDocument, labels []string) ([][]byte, [][]byte, error) {
	n := len(docs)
	if n == 0 {
		return nil, nil, nil
	}
	svgs := make([][]byte, n)
	quoted := make([][]byte, n)
	errs := make([]error, n)

	runOne := func(i int) {
		label := labels[i]
		if err := validateSheetFinite(docs[i]); err != nil {
			errs[i] = fmt.Errorf("blueprint/bridge: validate sheet %s: %w", label, err)
			return
		}
		svgBytes, err := vector.ExportSVG(docs[i])
		if err != nil {
			errs[i] = fmt.Errorf("blueprint/bridge: export svg %s: %w", label, err)
			return
		}
		if err := validateSVGBytes(svgBytes); err != nil {
			errs[i] = fmt.Errorf("blueprint/bridge: invalid svg %s: %w", label, err)
			return
		}
		qBytes, err := json.Marshal(string(svgBytes))
		if err != nil {
			errs[i] = fmt.Errorf("blueprint/bridge: marshal svg json %s: %w", label, err)
			return
		}
		svgs[i] = svgBytes
		quoted[i] = qBytes
	}

	workers := min(runtime.GOMAXPROCS(0), n)
	if workers <= 1 {
		for i := range n {
			runOne(i)
		}
	} else {
		var nextIdx atomic.Int64
		var wg sync.WaitGroup
		wg.Add(workers)
		for range workers {
			go func() {
				defer wg.Done()
				for {
					idx := int(nextIdx.Add(1) - 1)
					if idx >= n {
						return
					}
					runOne(idx)
				}
			}()
		}
		wg.Wait()
	}

	for _, err := range errs {
		if err != nil {
			return nil, nil, err
		}
	}
	return svgs, quoted, nil
}

func assembleSortedJSONMap(entries []InteractivePartEntry, quotedVals [][]byte) (template.JS, error) {
	type kv struct {
		key string
		val []byte
	}
	// Deduplicate by SheetID preserving last-write semantics identical to map[string]string.
	dedup := make(map[string]int, len(entries))
	items := make([]kv, 0, len(entries))
	for i, e := range entries {
		if idx, exists := dedup[e.SheetID]; exists {
			items[idx].val = quotedVals[i]
		} else {
			dedup[e.SheetID] = len(items)
			items = append(items, kv{key: e.SheetID, val: quotedVals[i]})
		}
	}
	slices.SortFunc(items, func(a, b kv) int {
		return strings.Compare(a.key, b.key)
	})

	total := 2
	for _, it := range items {
		total += len(it.key) + len(it.val) + 8
	}
	out := make([]byte, 0, total)
	out = append(out, '{')
	for i, it := range items {
		if i > 0 {
			out = append(out, ',')
		}
		kBytes, err := json.Marshal(it.key)
		if err != nil {
			return "", err
		}
		out = append(out, kBytes...)
		out = append(out, ':')
		out = append(out, it.val...)
	}
	out = append(out, '}')
	if bytes.IndexAny(out, "<>&") >= 0 {
		s := string(out)
		s = strings.ReplaceAll(s, "<", `\u003c`)
		s = strings.ReplaceAll(s, ">", `\u003e`)
		s = strings.ReplaceAll(s, "&", `\u0026`)
		return template.JS(s), nil
	}
	return template.JS(out), nil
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
