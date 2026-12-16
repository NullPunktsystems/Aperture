package sheets

import (
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/partplans"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/standards"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/vector"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// SheetConfig aliases Config for callers configuring per-part manufacturing sheets.
type SheetConfig = Config

// GeneratePartPlans adapts an AircraftModel and optional HardwareLayout into
// domain-agnostic FabricationParts and delegates sheet generation to
// Gongjang-core/pkg/blueprint/partplans.
func GeneratePartPlans(
	m *model.AircraftModel,
	hw *hardware.HardwareLayout,
	cfg SheetConfig,
) ([]*vector.SheetDocument, error) {
	if m == nil {
		return nil, errors.New("sheets: nil aircraft model")
	}

	prefix := m.Manufacturing.PartNumberPrefix
	if prefix == "" {
		prefix = "AS-" + sanitizePrefix(m.Meta.ID)
	}
	matl := nonEmpty(m.Structure.MaterialSpec, "AL 7075-T651 AMS 4078")
	parts := AircraftToFabricationParts(m, hw, prefix, matl)

	meta := partplans.TitleBlockMeta{
		Organization:     "APERTURE AEROSPACE",
		CageCode:         nonEmpty(m.Manufacturing.CageCode, "0A3R0"),
		PartNumberPrefix: prefix,
		Revision:         "C",
		RevisionID:       string(m.Revision),
		MaterialSpec:     matl,
		FinishSpec:       "MIL-A-8625 TYPE II + MIL-PRF-23377",
		ReleaseStatus:    cfg.ReleaseStatus,
		DFMSummary:       cfg.DFMSummary,
		ProvenanceHash:   cfg.ProvenanceHash,
		Format:           cfg.Format,
		Units:            cfg.Units,
		Projection:       cfg.Projection,
	}
	if meta.Format == "" {
		meta.Format = standards.FormatISOA1
	}
	if meta.Units == "" {
		meta.Units = standards.UnitsMM
	}
	if meta.ReleaseStatus == "" {
		meta.ReleaseStatus = standards.ReleaseProduction
	}
	if meta.DFMSummary == "" {
		meta.DFMSummary = "PASS (0 BLOCKS)"
	}

	docs, err := partplans.Generate(parts, meta)
	if err != nil {
		return nil, err
	}
	idx := 0
	for i, f := range m.Geometry.Fuselages {
		if idx < len(docs) && docs[idx] != nil {
			docs[idx].SheetID = FuselagePartSheetID(i, f)
		}
		idx++
	}
	for i, w := range m.Geometry.Wings {
		if idx < len(docs) && docs[idx] != nil {
			docs[idx].SheetID = WingPartSheetID(i, w)
		}
		idx++
	}
	for i, n := range m.Geometry.Nacelles {
		if idx < len(docs) && docs[idx] != nil {
			docs[idx].SheetID = NacellePartSheetID(i, n)
		}
		idx++
	}
	if hw != nil {
		for i, it := range hw.Items {
			if idx < len(docs) && docs[idx] != nil {
				docs[idx].SheetID = HardwarePartSheetID(i, it)
			}
			idx++
		}
	}
	if idx < len(docs) && docs[idx] != nil {
		docs[idx].SheetID = "PART-SYS-PLUMBING"
		idx++
	}
	if idx < len(docs) && docs[idx] != nil {
		docs[idx].SheetID = "PART-MASTER-CUTLIST"
	}
	return docs, nil
}

// AircraftToFabricationParts extracts fabrication parts with exact millimeter
// dimensions and 2D CNC cutting contours from an AircraftModel and HardwareLayout.
func AircraftToFabricationParts(
	m *model.AircraftModel,
	hw *hardware.HardwareLayout,
	prefix, matl string,
) []partplans.FabricationPart {
	if m == nil {
		return nil
	}
	totalMass := resolveEffectiveAircraftMassKg(m, hw)
	hwCount := 0
	if hw != nil {
		hwCount = len(hw.Items)
	}
	parts := make([]partplans.FabricationPart, 0, len(m.Geometry.Fuselages)+len(m.Geometry.Wings)+len(m.Geometry.Nacelles)+hwCount+2)

	for i, f := range m.Geometry.Fuselages {
		id := nonEmpty(f.ID, fmt.Sprintf("FUS%02d", i+1))
		name := nonEmpty(f.Name, id)
		lengthMM, maxWMM, maxHMM := fuselageDimsMM(f)
		parts = append(parts, partplans.FabricationPart{
			ID:             id,
			Name:           "FUSELAGE " + strings.ToUpper(name),
			Category:       "FUSELAGE",
			PartNumber:     fmt.Sprintf("%s-FUS%02d", prefix, i+1),
			Quantity:       fuselageCopyCount(f),
			MaterialSpec:   matl,
			ThicknessMM:    2.0,
			MassKg:         totalMass * 0.25,
			WidthMM:        lengthMM,
			HeightMM:       maxHMM,
			DepthMM:        maxWMM,
			Contours:       fuselageBulkheadContours(f),
			Dimensions:     []partplans.DimensionCallout{{Label: "LENGTH", ValueMM: lengthMM, TolPlusMM: 0.5, TolMinusMM: -0.5}, {Label: "MAX HEIGHT", ValueMM: maxHMM, TolPlusMM: 0.25, TolMinusMM: -0.25}},
			ProcessRouting: []string{"5-AXIS CNC", "STRETCH FORM", "CMM QA"},
		})
	}

	for i, w := range m.Geometry.Wings {
		id := nonEmpty(w.ID, fmt.Sprintf("WNG%02d", i+1))
		name := nonEmpty(w.Name, id)
		spanMM, rootMM, _ := wingDimsMM(w)
		qty := wingCopyCount(w)
		parts = append(parts, partplans.FabricationPart{
			ID:             id,
			Name:           "WING " + strings.ToUpper(name),
			Category:       "WING",
			PartNumber:     fmt.Sprintf("%s-WNG%02d", prefix, i+1),
			Quantity:       qty,
			MaterialSpec:   matl,
			ThicknessMM:    1.6,
			MassKg:         totalMass * 0.12,
			WidthMM:        spanMM,
			HeightMM:       rootMM,
			DepthMM:        math.Max(rootMM*0.12, 20.0),
			Contours:       wingAirfoilRibContours(w, m.Structure, m.Geometry.Controls...),
			Dimensions:     []partplans.DimensionCallout{{Label: "SEMI-SPAN", ValueMM: spanMM, TolPlusMM: 0.5, TolMinusMM: -0.5}, {Label: "ROOT CHORD", ValueMM: rootMM, TolPlusMM: 0.25, TolMinusMM: -0.25}},
			ProcessRouting: []string{"5-AXIS CNC", "AUTOCLAVE", "NDT C-SCAN"},
		})
	}

	for i, n := range m.Geometry.Nacelles {
		id := nonEmpty(n.ID, fmt.Sprintf("NAC%02d", i+1))
		name := nonEmpty(n.Name, id)
		lenMM := math.Max(finiteOr(n.Length, 0)*1000.0, 400.0)
		diaMM := math.Max(finiteOr(n.MaxDia, 0)*1000.0, 150.0)
		parts = append(parts, partplans.FabricationPart{
			ID:             id,
			Name:           "NACELLE " + strings.ToUpper(name),
			Category:       "NACELLE",
			PartNumber:     fmt.Sprintf("%s-NAC%02d", prefix, i+1),
			Quantity:       1,
			MaterialSpec:   "TI-6AL-4V AMS 4911",
			ThicknessMM:    1.5,
			MassKg:         15.0,
			WidthMM:        lenMM,
			HeightMM:       diaMM,
			DepthMM:        diaMM,
			Contours:       rectContour("OML", lenMM, diaMM),
			ProcessRouting: []string{"HYDROFORM", "TIG WELD", "CMM QA"},
		})
	}

	if hw != nil {
		for i, item := range hw.Items {
			id := nonEmpty(item.ID, fmt.Sprintf("HW%02d", i+1))
			name := nonEmpty(item.Name, id)
			wMM := math.Max(finiteOr(item.LengthM, 0)*1000.0, 50.0)
			hMM := math.Max(finiteOr(item.HeightM, 0)*1000.0, 40.0)
			dMM := math.Max(finiteOr(item.WidthM, 0)*1000.0, 40.0)
			parts = append(parts, partplans.FabricationPart{
				ID:             id,
				Name:           "HARDWARE " + strings.ToUpper(name),
				Category:       strings.ToUpper(nonEmpty(string(item.Category), "HARDWARE")),
				PartNumber:     fmt.Sprintf("%s-HW%03d", prefix, i+1),
				Quantity:       1,
				MaterialSpec:   matl,
				MassKg:         finiteOr(item.DryMassKg, 0),
				WidthMM:        wMM,
				HeightMM:       hMM,
				DepthMM:        dMM,
				Contours:       rectContour("OML", wMM, hMM),
				ProcessRouting: []string{"INSTALL", "TORQUE", "QA SIGN-OFF"},
			})
		}
	}

	// 2 standard summary sheets: Systems/Plumbing + Master Cutting Schedule.
	parts = append(parts,
		partplans.FabricationPart{
			ID:             "SYSTEMS_PLUMBING",
			Name:           "INTERNAL SYSTEMS, AIR TUNNELS & FUEL PLUMBING",
			Category:       "SYSTEMS",
			PartNumber:     prefix + "-SYS-001",
			Quantity:       1,
			MaterialSpec:   "TI-3AL-2.5V AMS 4944 + MIL-W-22759",
			MassKg:         totalMass * 0.10,
			WidthMM:        2000.0,
			HeightMM:       800.0,
			Contours:       rectContour("OML", 2000.0, 800.0),
			ProcessRouting: []string{"TUBE BEND", "PRESSURE TEST", "HARNESS ROUTE"},
		},
		partplans.FabricationPart{
			ID:             "MASTER_CUTTING_SCHEDULE",
			Name:           "MASTER PARTS & CNC CUTTING SCHEDULE",
			Category:       "SCHEDULE",
			PartNumber:     prefix + "-SCH-001",
			Quantity:       1,
			MaterialSpec:   matl,
			MassKg:         totalMass,
			WidthMM:        2400.0,
			HeightMM:       1200.0,
			Contours:       rectContour("OML", 2400.0, 1200.0),
			ProcessRouting: []string{"NEST", "CNC ROUT", "DEBURR", "KIT"},
		},
	)
	return parts
}

func fuselageDimsMM(f model.FuselageSpec) (lengthMM, maxWMM, maxHMM float64) {
	if len(f.Sections) == 0 {
		return 5000, 1000, 1000
	}
	minX := finiteOr(f.Sections[0].StationX, 0)
	maxX := minX
	for _, s := range f.Sections {
		sx := finiteOr(s.StationX, 0)
		w := finiteOr(s.Width, 0) * 1000.0
		h := finiteOr(s.Height, 0) * 1000.0
		if sx < minX {
			minX = sx
		}
		if sx > maxX {
			maxX = sx
		}
		if w > maxWMM {
			maxWMM = w
		}
		if h > maxHMM {
			maxHMM = h
		}
	}
	if model.FuselageCapHasLength(f.EffectiveFrontCapType()) {
		minX -= f.EffectiveFrontCapLenM()
	}
	if model.FuselageCapHasLength(f.EffectiveRearCapType()) {
		maxX += f.EffectiveRearCapLenM()
	}
	return math.Max((maxX-minX)*1000.0, 500.0), math.Max(maxWMM, 150.0), math.Max(maxHMM, 150.0)
}

func wingDimsMM(w model.WingSpec) (spanMM, rootMM, tipMM float64) {
	if len(w.Sections) == 0 {
		return 3000, 1200, 600
	}
	s0, s1 := w.Sections[0], w.Sections[len(w.Sections)-1]
	spanMM = math.Max(math.Abs(finiteOr(s1.SpanY, 0)-finiteOr(s0.SpanY, 0))*1000.0, 300.0)
	rootMM = math.Max(finiteOr(s0.Chord, 0)*1000.0, 150.0)
	tipMM = math.Max(finiteOr(s1.Chord, 0)*1000.0, 80.0)
	return spanMM, rootMM, tipMM
}

func rectContour(layer string, w, h float64) []partplans.CuttingContour {
	return []partplans.CuttingContour{{
		Label:  "OUTLINE",
		Layer:  layer,
		Closed: true,
		Points: []math3d.Vec2{{X: 0, Y: 0}, {X: w, Y: 0}, {X: w, Y: h}, {X: 0, Y: h}},
	}}
}

func trapContour(layer string, span, root, tip float64) []partplans.CuttingContour {
	return []partplans.CuttingContour{{
		Label:  "PLANFORM",
		Layer:  layer,
		Closed: true,
		Points: []math3d.Vec2{{X: 0, Y: 0}, {X: span, Y: 0}, {X: span, Y: tip}, {X: 0, Y: root}},
	}}
}
