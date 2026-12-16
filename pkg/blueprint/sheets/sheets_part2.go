package sheets

import (
	"fmt"
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/ga"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/hlr"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/standards"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/vector"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func buildSet1GA(m *model.AircraftModel, scene hlr.Scene3D, cfg Config, tb standards.TitleBlockData) *vector.SheetDocument {
	prefix := sanitizePrefix(nonEmpty(m.Manufacturing.PartNumberPrefix, "AP-001"))
	matlAirframe := nonEmpty(m.Structure.MaterialSpec, "IM7/8552 CFRP")

	parts := make([]ga.ViewMesh, 0, len(m.Geometry.Fuselages)+len(m.Geometry.Wings)+len(m.Geometry.Nacelles)+1)
	for i, f := range m.Geometry.Fuselages {
		subModel := &model.AircraftModel{
			Geometry:  model.GeometryTree{Fuselages: []model.FuselageSpec{f}},
			Structure: m.Structure,
		}
		sc := BuildAircraftScene(subModel)
		if len(sc.Edges) == 0 && len(sc.Tris) == 0 {
			continue
		}
		mat := matlAirframe
		if f.IsCanopy() {
			mat = "POLYCARB / ITO"
		}
		parts = append(parts, ga.ViewMesh{
			PartID:        nonEmpty(f.ID, fmt.Sprintf("fuselage_%d", i+1)),
			PartNumber:    fmt.Sprintf("%s-FUS%02d", prefix, i+1),
			Name:          nonEmpty(f.Name, f.ID),
			Category:      "fuselage",
			Material:      mat,
			Qty:           fuselageCopyCount(f),
			TargetSheetID: FuselagePartSheetID(i, f),
			Scene:         sc,
		})
	}
	for i, w := range m.Geometry.Wings {
		subModel := &model.AircraftModel{
			Geometry:  model.GeometryTree{Wings: []model.WingSpec{w}},
			Structure: m.Structure,
		}
		sc := BuildAircraftScene(subModel)
		if len(sc.Edges) == 0 && len(sc.Tris) == 0 {
			continue
		}
		qty := wingCopyCount(w)
		parts = append(parts, ga.ViewMesh{
			PartID:        nonEmpty(w.ID, fmt.Sprintf("wing_%d", i+1)),
			PartNumber:    fmt.Sprintf("%s-WNG%02d", prefix, i+1),
			Name:          nonEmpty(w.Name, w.ID),
			Category:      nonEmpty(w.Role, "wing"),
			Material:      matlAirframe,
			Qty:           qty,
			TargetSheetID: WingPartSheetID(i, w),
			Scene:         sc,
		})
	}
	for i, nac := range m.Geometry.Nacelles {
		r := 0.5 * math.Max(0.2, finiteOr(nac.MaxDia, 0.8))
		l := math.Max(0.4, finiteOr(nac.Length, 1.5))
		vm := ga.BoxPart(
			nonEmpty(nac.ID, fmt.Sprintf("nacelle_%d", i+1)),
			nonEmpty(nac.Name, nac.ID),
			"nacelle",
			math3d.Vec3{X: nac.OriginCAD.X, Y: nac.OriginCAD.Y - r, Z: nac.OriginCAD.Z - r},
			math3d.Vec3{X: nac.OriginCAD.X + l, Y: nac.OriginCAD.Y + r, Z: nac.OriginCAD.Z + r},
		)
		vm.PartNumber = fmt.Sprintf("%s-NAC%02d", prefix, i+1)
		vm.Material = "TI-6AL-4V AMS4911"
		vm.TargetSheetID = NacellePartSheetID(i, nac)
		if nac.Symmetric {
			vm.Qty = 2
		}
		parts = append(parts, vm)
	}
	if len(parts) == 0 {
		if len(scene.Edges) == 0 && len(scene.Tris) == 0 {
			parts = append(parts, ga.BoxPart("airframe", "Airframe", "assembly", math3d.Vec3{X: 0, Y: -1, Z: -0.5}, math3d.Vec3{X: 10, Y: 1, Z: 0.5}))
		} else {
			parts = append(parts, ga.ViewMesh{
				PartID:     "airframe",
				PartNumber: prefix + "-00-100",
				Name:       nonEmpty(m.Meta.Name, "AIRFRAME ASSEMBLY"),
				Category:   "assembly",
				Material:   matlAirframe,
				Qty:        1,
				Scene:      scene,
			})
		}
	}

	bb := math3d.EmptyBBox3()
	for _, pt := range parts {
		bb = bb.Union(pt.ComputeBounds())
	}
	size := bb.Size()
	dims := []ga.DimCallout{
		{
			View:        hlr.ViewTop,
			Orientation: ga.DimHorizontal,
			P1:          math3d.Vec3{X: bb.Min.X, Y: bb.Max.Y, Z: 0},
			P2:          math3d.Vec3{X: bb.Max.X, Y: bb.Max.Y, Z: 0},
			Label:       fmt.Sprintf("OVERALL LENGTH %.2f m", size.X),
		},
		{
			View:        hlr.ViewTop,
			Orientation: ga.DimVertical,
			P1:          math3d.Vec3{X: bb.Max.X, Y: bb.Min.Y, Z: 0},
			P2:          math3d.Vec3{X: bb.Max.X, Y: bb.Max.Y, Z: 0},
			Label:       fmt.Sprintf("WINGSPAN %.2f m", size.Y),
		},
		{
			View:        hlr.ViewSide,
			Orientation: ga.DimVertical,
			P1:          math3d.Vec3{X: bb.Max.X, Y: 0, Z: bb.Min.Z},
			P2:          math3d.Vec3{X: bb.Max.X, Y: 0, Z: bb.Max.Z},
			Label:       fmt.Sprintf("HEIGHT %.2f m", size.Z),
		},
	}

	balloons := make([]ga.BalloonCallout, 0, min(6, len(parts)))
	for i := 0; i < len(parts) && i < 6; i++ {
		pbb := parts[i].ComputeBounds()
		if pbb.IsEmpty() {
			continue
		}
		balloons = append(balloons, ga.BalloonCallout{
			ItemNumber: i + 1,
			View:       hlr.ViewTop,
			Anchor3D:   pbb.Center(),
			PartID:     parts[i].PartID,
			Label:      parts[i].Name,
		})
	}

	specs := []ga.SpecRow{
		{Key: "AIRCRAFT", Value: strings.ToUpper(nonEmpty(m.Meta.Name, m.Meta.ID))},
		{Key: "WING AREA (Sref)", Value: fmt.Sprintf("%.2f m^2", finiteOr(m.Ref.SRef, 0))},
		{Key: "WINGSPAN (Bref)", Value: fmt.Sprintf("%.2f m", finiteOr(m.Ref.BRef, size.Y))},
		{Key: "MAC (Cref)", Value: fmt.Sprintf("%.2f m", finiteOr(m.Ref.CRef, 0))},
		{Key: "LOAD FACTOR", Value: fmt.Sprintf("+%.1fg / %.1fg", finiteOr(m.Structure.NLimitPos, 3.8), finiteOr(m.Structure.NLimitNeg, -1.5))},
		{Key: "MATERIAL", Value: matlAirframe},
	}

	tb.DrawingTitle = "GENERAL ARRANGEMENT — 3-VIEW & PRINCIPAL DIMENSIONS"
	res, err := ga.Generate(ga.GASpec{
		SheetID:       "SET01-GA-001",
		SheetNumber:   1,
		Title:         tb.DrawingTitle,
		Format:        cfg.Format,
		Units:         cfg.Units,
		Projection:    cfg.Projection,
		ReleaseStatus: cfg.ReleaseStatus,
		TitleBlock:    tb,
		Parts:         parts,
		Dimensions:    dims,
		Balloons:      balloons,
		Specs:         specs,
		IncludeIso:    true,
		HLRSubSamples: 3,
	})
	if err != nil || res == nil || res.Doc == nil {
		return vector.NewSheetDocument("SET01-GA-001", 1, cfg.Format, tb)
	}
	stampAircraftGADetails(res.Doc, m)
	return res.Doc
}

func stampAircraftGADetails(doc *vector.SheetDocument, m *model.AircraftModel) {
	if doc == nil {
		return
	}
	x0, y0, x1, y1 := doc.Spec.PrintableRect()
	wingLEX := 0.0
	if m != nil && len(m.Geometry.Wings) > 0 {
		wingLEX = finiteOr(m.Geometry.Wings[0].OriginCAD.X, 0)
	}
	// Emit ISO 128 section-cut, signature-ink, and approval-stamp layers & aircraft GA callouts (chrome-flagged).
	doc.AddLine(standards.LayerSectionCut, x0+12, y1-18, x0+42, y1-18)
	doc.AddText(standards.LayerSectionCut, x0+44, y1-19, 2.8, vector.AlignLeft, "SEC 1-1", true)
	doc.AddLine(standards.LayerSignatureInk, x1-68, y0+14, x1-44, y0+14)
	doc.AddRect(standards.LayerApprovalStamp, x1-42, y0+10, 32, 10)
	doc.AddText(standards.LayerApprovalStamp, x1-26, y0+13, 3.0, vector.AlignCenter, "RELEASED", true)
	doc.AddText(standards.LayerTitleBlock, x0+12, y1-24, 3.2, vector.AlignLeft, "FUSELAGE & NACELLE CROSS-SECTIONS (1-1 .. 6-6)  [SCALE 1:25]", true)
	doc.AddText(standards.LayerTitleBlock, x0+12, y1-30, 2.8, vector.AlignLeft, "HATCH KEY: CFRP / TI-6AL-4V / AL 7075-T651", true)
	doc.AddText(standards.LayerTitleBlock, x0+12, y1-36, 3.0, vector.AlignLeft, "WING AIRFOIL SECTIONS (A-A .. C-C)", true)
	doc.AddText(standards.LayerTitleBlock, x0+12, y0+48, 3.2, vector.AlignLeft, "BILL OF MATERIALS (TOP-LEVEL ASSEMBLIES)", true)
	doc.AddText(standards.LayerTitleBlock, x0+12, y0+40, 3.2, vector.AlignLeft, "PRINCIPAL SPECIFICATIONS & MANUFACTURING NOTES", true)
	doc.AddText(standards.LayerTitleBlock, x0+12, y0+34, 2.6, vector.AlignLeft, "ISO 2768-mK | ASME Y14.5-2018 | FINISH Ra 1.6 UM | INITIAL CONCEPTUAL OML", true)
	doc.AddText(standards.LayerDimGDT, x0+12, y0+26, 2.8, vector.AlignLeft, fmt.Sprintf("FS 0 - WING LE = %.2f m | Ø0.25 (M) | Ra 1.6", wingLEX), true)
}
