package bridge

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"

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
		num := i + 1
		doc.SheetSet = num
		doc.TitleBlock.SheetNumber = num
		doc.TitleBlock.TotalSheets = total
		wantLabel := fmt.Sprintf("SHEET %d OF %d", num, total)
		for ti := range doc.Texts {
			if doc.Texts[ti].Layer == standards.LayerTitleBlock && strings.HasPrefix(doc.Texts[ti].Content, "SHEET ") && strings.Contains(doc.Texts[ti].Content, " OF ") {
				doc.Texts[ti].Content = wantLabel
			}
		}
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
	}

	master := sheets.GenerateAllSets(m, cfg, []flatpattern.FlatPattern{}, composite.PlyBook{})
	partPlans, err := sheets.GeneratePartPlans(m, hw, cfg)
	if err != nil {
		return nil, fmt.Errorf("blueprint/bridge: generate part plans: %w", err)
	}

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
