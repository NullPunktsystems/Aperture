package bridge

import (
	"bytes"
	"errors"
	"fmt"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/composite"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/sheets"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/flatpattern"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/standards"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/vector"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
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

	// Re-stamp every sheet in the final order with unique sequential SHEET K OF N.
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
	if vsysDoc != nil && len(partPlans) > 0 {
		orderedDocs = append(orderedDocs, partPlans[:len(partPlans)-1]...)
		orderedDocs = append(orderedDocs, vsysDoc)
		orderedDocs = append(orderedDocs, partPlans[len(partPlans)-1])
	} else {
		orderedDocs = append(orderedDocs, partPlans...)
		if vsysDoc != nil {
			orderedDocs = append(orderedDocs, vsysDoc)
		}
	}
	renumberSheets(orderedDocs)

	type namedSheet struct {
		filename string
		doc      *vector.SheetDocument
	}
	entries := make([]namedSheet, 0, len(orderedDocs))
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
			if seq <= 97 {
				base = "97_aero_loads_area_rule_vn"
			} else {
				base = fmt.Sprintf("%02d_aero_loads_area_rule_vn", seq)
			}
		default:
			if vsysDoc != nil {
				vsBase := "98_vehicle_systems"
				if seq > 98 {
					vsBase = fmt.Sprintf("%02d_vehicle_systems", seq)
				}
				vsKey := vsBase + ".svg"
				usedNames[vsKey]++
				entries = append(entries, namedSheet{filename: vsKey, doc: vsysDoc})
				vsysDoc = nil
			}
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

	docs := make([]*vector.SheetDocument, len(entries))
	labels := make([]string, len(entries))
	for i, entry := range entries {
		docs[i] = entry.doc
		labels[i] = entry.filename
	}
	svgs, err := exportValidatedSVGs(docs, labels)
	if err != nil {
		return nil, err
	}

	written := make([]string, len(entries))
	for i, entry := range entries {
		outPath := filepath.Join(cleanDir, entry.filename)
		if err := os.WriteFile(outPath, svgs[i], 0o644); err != nil {
			return nil, fmt.Errorf("blueprint/bridge: write svg %q: %w", outPath, err)
		}
		written[i] = outPath
	}

	return written, nil
}

// exportValidatedSVGs validates finiteness, renders SVG XML, and checks for
// non-finite tokens concurrently across a bounded worker pool while preserving
// exact 1:1 input ordering and deterministic first-error reporting.
func exportValidatedSVGs(docs []*vector.SheetDocument, labels []string) ([][]byte, error) {
	n := len(docs)
	if n == 0 {
		return nil, nil
	}
	svgs := make([][]byte, n)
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
		svgs[i] = svgBytes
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
			return nil, err
		}
	}
	return svgs, nil
}

func isNonFinite(v float64) bool {
	return math.IsNaN(v) || math.IsInf(v, 0)
}

func validateSheetFinite(doc *vector.SheetDocument) error {
	if doc == nil {
		return errors.New("nil SheetDocument")
	}
	for i := range doc.Lines {
		ln := &doc.Lines[i]
		if isNonFinite(ln.A.X) {
			return fmt.Errorf("non-finite coordinate (%v) in line[%d].A.X", ln.A.X, i)
		}
		if isNonFinite(ln.A.Y) {
			return fmt.Errorf("non-finite coordinate (%v) in line[%d].A.Y", ln.A.Y, i)
		}
		if isNonFinite(ln.B.X) {
			return fmt.Errorf("non-finite coordinate (%v) in line[%d].B.X", ln.B.X, i)
		}
		if isNonFinite(ln.B.Y) {
			return fmt.Errorf("non-finite coordinate (%v) in line[%d].B.Y", ln.B.Y, i)
		}
	}
	for i := range doc.Polylines {
		pts := doc.Polylines[i].Points
		for j := range pts {
			if isNonFinite(pts[j].X) {
				return fmt.Errorf("non-finite coordinate (%v) in polyline[%d].Points[%d].X", pts[j].X, i, j)
			}
			if isNonFinite(pts[j].Y) {
				return fmt.Errorf("non-finite coordinate (%v) in polyline[%d].Points[%d].Y", pts[j].Y, i, j)
			}
		}
	}
	for i := range doc.Circles {
		c := &doc.Circles[i]
		if isNonFinite(c.Center.X) {
			return fmt.Errorf("non-finite coordinate (%v) in circle[%d].X", c.Center.X, i)
		}
		if isNonFinite(c.Center.Y) {
			return fmt.Errorf("non-finite coordinate (%v) in circle[%d].Y", c.Center.Y, i)
		}
		if isNonFinite(c.Radius) {
			return fmt.Errorf("non-finite coordinate (%v) in circle[%d].R", c.Radius, i)
		}
	}
	for i := range doc.Arcs {
		a := &doc.Arcs[i]
		if isNonFinite(a.Center.X) {
			return fmt.Errorf("non-finite coordinate (%v) in arc[%d].X", a.Center.X, i)
		}
		if isNonFinite(a.Center.Y) {
			return fmt.Errorf("non-finite coordinate (%v) in arc[%d].Y", a.Center.Y, i)
		}
		if isNonFinite(a.Radius) {
			return fmt.Errorf("non-finite coordinate (%v) in arc[%d].R", a.Radius, i)
		}
		if isNonFinite(a.StartRad) {
			return fmt.Errorf("non-finite coordinate (%v) in arc[%d].StartRad", a.StartRad, i)
		}
		if isNonFinite(a.EndRad) {
			return fmt.Errorf("non-finite coordinate (%v) in arc[%d].EndRad", a.EndRad, i)
		}
	}
	for i := range doc.Beziers {
		bz := &doc.Beziers[i]
		pts := [4][2]float64{
			{bz.P0.X, bz.P0.Y},
			{bz.P1.X, bz.P1.Y},
			{bz.P2.X, bz.P2.Y},
			{bz.P3.X, bz.P3.Y},
		}
		for pi, pt := range pts {
			if isNonFinite(pt[0]) {
				return fmt.Errorf("non-finite coordinate (%v) in bezier[%d].P%d.X", pt[0], i, pi)
			}
			if isNonFinite(pt[1]) {
				return fmt.Errorf("non-finite coordinate (%v) in bezier[%d].P%d.Y", pt[1], i, pi)
			}
		}
	}
	for i := range doc.Texts {
		t := &doc.Texts[i]
		if isNonFinite(t.Pos.X) {
			return fmt.Errorf("non-finite coordinate (%v) in text[%d].X", t.Pos.X, i)
		}
		if isNonFinite(t.Pos.Y) {
			return fmt.Errorf("non-finite coordinate (%v) in text[%d].Y", t.Pos.Y, i)
		}
		if isNonFinite(t.HeightMM) {
			return fmt.Errorf("non-finite coordinate (%v) in text[%d].H", t.HeightMM, i)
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
