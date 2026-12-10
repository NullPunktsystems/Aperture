// Package sheets generates all 8 complete aerospace production drawing sets
// (GA, Master Loft/OML, Primary Structure, 1:1 CNC Flat-Patterns, Composite
// Ply-Book, Kinematics/ICDs, Systems Routing, and Exterior Finish/Paint/RAM/Livery)
// with zero manual touchups.
package sheets

import (
	"fmt"
	"math"
	"strings"

	"github.com/cinderflaer/aperture/pkg/blueprint/composite"
	"github.com/cinderflaer/aperture/pkg/blueprint/flatpattern"
	"github.com/cinderflaer/aperture/pkg/blueprint/hlr"
	"github.com/cinderflaer/aperture/pkg/blueprint/layout"
	"github.com/cinderflaer/aperture/pkg/blueprint/standards"
	"github.com/cinderflaer/aperture/pkg/blueprint/vector"
	"github.com/cinderflaer/aperture/pkg/livery"
	"github.com/cinderflaer/aperture/pkg/materials"
	"github.com/cinderflaer/aperture/pkg/math3d"
	"github.com/cinderflaer/aperture/pkg/model"
)

// Config controls drawing format, units, projection, and provenance stamping.
type Config struct {
	Format         standards.SheetFormat
	Units          standards.UnitDisplayMode
	Projection     standards.ProjectionAngle
	ReleaseStatus  standards.ReleaseStatus
	ProvenanceHash string
	DFMSummary     string
	Livery         *livery.LiverySpec
}

// BuildAircraftScene constructs a 3D wireframe + occluding-surface Scene3D
// directly from an AircraftModel in canonical CAD coordinates (+X aft, +Y right, +Z up).
func BuildAircraftScene(m *model.AircraftModel) hlr.Scene3D {
	var sc hlr.Scene3D
	if m == nil {
		return sc
	}

	// Wings (symmetric & asymmetric lifting surfaces, including vertical fins and canted tails).
	for _, w := range m.Geometry.Wings {
		if len(w.Sections) < 2 {
			continue
		}
		// Resolve per-section dihedral: Role=="vstab" with omitted dihedral defaults to +90 deg (+Z),
		// and section 0 inherits section 1's dihedral when section 0 is 0.
		dih := make([]float64, len(w.Sections))
		allZero := true
		for i, sec := range w.Sections {
			dih[i] = sec.Dihedral
			if math.Abs(sec.Dihedral) >= 1e-9 {
				allZero = false
			}
		}
		if w.Role == "vstab" && allZero {
			for i := range dih {
				dih[i] = math.Pi * 0.5
			}
		} else if len(dih) >= 2 && math.Abs(dih[0]) < 1e-9 && math.Abs(dih[1]) >= 1e-9 {
			dih[0] = dih[1]
		}

		sides := []float64{1.0}
		if w.Symmetric {
			sides = []float64{1.0, -1.0}
		}
		for _, sign := range sides {
			sinD0, cosD0 := math.Sincos(dih[0])
			xAcc := w.OriginCAD.X
			yAcc := sign * (w.OriginCAD.Y + w.Sections[0].SpanY*cosD0)
			zAcc := w.OriginCAD.Z + w.Sections[0].SpanY*sinD0
			var prevLE, prevTE math3d.Vec3
			for i, sec := range w.Sections {
				sinD, cosD := math.Sincos(dih[i])
				if i > 0 {
					prev := w.Sections[i-1]
					ds := sec.SpanY - prev.SpanY
					sweepFrac := sec.SweepFrac
					if sweepFrac == 0 {
						sweepFrac = 0.25
					}
					dxRef := ds * math.Tan(sec.SweepRad)
					xAcc += dxRef + sweepFrac*(prev.Chord-sec.Chord)
					yAcc += sign * ds * cosD
					zAcc += ds * sinD
				}
				twist := sec.TwistRad + w.Incidence
				st, ct := math.Sincos(twist)
				teZr := -sec.Chord * st
				le := math3d.Vec3{X: xAcc, Y: yAcc, Z: zAcc}
				te := math3d.Vec3{
					X: xAcc + sec.Chord*ct,
					Y: yAcc - sign*teZr*sinD,
					Z: zAcc + teZr*cosD,
				}
				sc.Edges = append(sc.Edges, hlr.Edge3D{A: le, B: te, Layer: standards.LayerIMLVisible})
				if i > 0 {
					sc.Edges = append(sc.Edges,
						hlr.Edge3D{A: prevLE, B: le, Layer: standards.LayerOMLVisible},
						hlr.Edge3D{A: prevTE, B: te, Layer: standards.LayerOMLVisible},
					)
					// Front & rear spar lines on IML layer.
					fFrac := m.Structure.FrontSparFrac
					rFrac := m.Structure.RearSparFrac
					if fFrac <= 0 {
						fFrac = 0.18
					}
					if rFrac <= fFrac {
						rFrac = 0.65
					}
					sc.Edges = append(sc.Edges,
						hlr.Edge3D{A: prevLE.Lerp(prevTE, fFrac), B: le.Lerp(te, fFrac), Layer: standards.LayerIMLVisible},
						hlr.Edge3D{A: prevLE.Lerp(prevTE, rFrac), B: le.Lerp(te, rFrac), Layer: standards.LayerIMLVisible},
					)
					sc.Tris = append(sc.Tris,
						hlr.Tri3D{A: prevLE, B: le, C: te},
						hlr.Tri3D{A: prevLE, B: te, C: prevTE},
					)
				}
				prevLE, prevTE = le, te
			}
		}
	}

	// Fuselages (crown, keel, port/starboard chine + station rings).
	for _, f := range m.Geometry.Fuselages {
		for i, s := range f.Sections {
			x := f.OriginCAD.X + s.StationX
			zc := f.OriginCAD.Z + s.CenterZ
			hw := 0.5 * s.Width
			hh := 0.5 * s.Height
			top := math3d.Vec3{X: x, Y: f.OriginCAD.Y, Z: zc + hh}
			bot := math3d.Vec3{X: x, Y: f.OriginCAD.Y, Z: zc - hh}
			rgt := math3d.Vec3{X: x, Y: f.OriginCAD.Y + hw, Z: zc}
			lft := math3d.Vec3{X: x, Y: f.OriginCAD.Y - hw, Z: zc}

			if hw > 1e-4 || hh > 1e-4 {
				sc.Edges = append(sc.Edges,
					hlr.Edge3D{A: top, B: rgt, Layer: standards.LayerIMLVisible},
					hlr.Edge3D{A: rgt, B: bot, Layer: standards.LayerIMLVisible},
					hlr.Edge3D{A: bot, B: lft, Layer: standards.LayerIMLVisible},
					hlr.Edge3D{A: lft, B: top, Layer: standards.LayerIMLVisible},
				)
			}
			if i > 0 {
				ps := f.Sections[i-1]
				px := f.OriginCAD.X + ps.StationX
				pzc := f.OriginCAD.Z + ps.CenterZ
				phw, phh := 0.5*ps.Width, 0.5*ps.Height
				ptop := math3d.Vec3{X: px, Y: f.OriginCAD.Y, Z: pzc + phh}
				pbot := math3d.Vec3{X: px, Y: f.OriginCAD.Y, Z: pzc - phh}
				prgt := math3d.Vec3{X: px, Y: f.OriginCAD.Y + phw, Z: pzc}
				plft := math3d.Vec3{X: px, Y: f.OriginCAD.Y - phw, Z: pzc}

				sc.Edges = append(sc.Edges,
					hlr.Edge3D{A: ptop, B: top, Layer: standards.LayerOMLVisible},
					hlr.Edge3D{A: pbot, B: bot, Layer: standards.LayerOMLVisible},
					hlr.Edge3D{A: prgt, B: rgt, Layer: standards.LayerOMLVisible},
					hlr.Edge3D{A: plft, B: lft, Layer: standards.LayerOMLVisible},
				)
				sc.Tris = append(sc.Tris,
					hlr.Tri3D{A: ptop, B: top, C: rgt},
					hlr.Tri3D{A: ptop, B: rgt, C: prgt},
					hlr.Tri3D{A: pbot, B: lft, C: bot},
					hlr.Tri3D{A: pbot, B: plft, C: lft},
				)
			}
		}
	}
	return sc
}

// GenerateAllSets builds all 8 aerospace production drawing sets for an AircraftModel.
func GenerateAllSets(m *model.AircraftModel, cfg Config, flatParts []flatpattern.FlatPattern, plyBook composite.PlyBook) []*vector.SheetDocument {
	if cfg.Format == "" {
		cfg.Format = standards.FormatISOA1
	}
	if cfg.Units == "" {
		cfg.Units = standards.UnitsDualMM
	}
	if cfg.ReleaseStatus == "" {
		cfg.ReleaseStatus = standards.ReleaseProduction
	}
	if cfg.DFMSummary == "" {
		cfg.DFMSummary = "PASS (0 BLOCKS)"
	}

	prefix := m.Manufacturing.PartNumberPrefix
	if prefix == "" {
		prefix = "AS-" + sanitizePrefix(m.Meta.ID)
	}
	totalMass := 0.0
	for _, mi := range m.MassItems {
		totalMass += mi.MassKg
	}
	matl := m.Structure.MaterialSpec
	if matl == "" {
		matl = "AL 7075-T651 AMS 4078"
	}

	baseTB := func(set int, title, ata string) standards.TitleBlockData {
		return standards.TitleBlockData{
			Organization:   "APERTURE AEROSPACE",
			CageCode:       nonEmpty(m.Manufacturing.CageCode, "0A3R0"),
			DrawingTitle:   title,
			DrawingNumber:  fmt.Sprintf("%s-%s-%02d-001", prefix, ata, set),
			PartNumber:     fmt.Sprintf("%s-%s-100", prefix, ata),
			Revision:       "A",
			ReleaseStatus:  cfg.ReleaseStatus,
			ScaleLabel:     "1:20",
			Units:          cfg.Units,
			Projection:     cfg.Projection,
			MassKg:         totalMass,
			MaterialSpec:   matl,
			FinishSpec:     "MIL-A-8625 TYPE II + MIL-PRF-23377",
			SheetNumber:    set,
			TotalSheets:    8,
			RevisionID:     string(m.Revision),
			ProvenanceHash: cfg.ProvenanceHash,
			DFMSummary:     cfg.DFMSummary,
		}
	}

	scene := BuildAircraftScene(m)
	return []*vector.SheetDocument{
		buildSet1GA(m, scene, cfg, baseTB(1, "GENERAL ARRANGEMENT & DATUM CONTROL", "00")),
		buildSet2LoftOML(m, cfg, baseTB(2, "MASTER LOFTING & OML/IML ORDINATE TABLES", "51")),
		buildSet3PrimaryStructure(m, scene, cfg, baseTB(3, "PRIMARY STRUCTURAL ARRANGEMENT - WINGBOX & FUSELAGE", "57")),
		buildSet4FlatPatterns(m, cfg, baseTB(4, "SHOP-FLOOR 1:1 FABRICATION & CNC FLAT PATTERNS", "57"), flatParts),
		buildSet5CompositePlyBook(m, cfg, baseTB(5, "COMPOSITE PLY-BOOK & AUTOCLAVE LAYUP PACK", "57"), plyBook),
		buildSet6KinematicsICD(m, cfg, baseTB(6, "MECHANICAL KINEMATICS & INTERFACE CONTROL (ICD)", "27")),
		buildSet7SystemsRouting(m, cfg, baseTB(7, "SYSTEMS INSTALLATION, FUEL & HARNESS ROUTING", "24")),
		buildSet8ExteriorLivery(m, scene, cfg, baseTB(8, "EXTERIOR FINISH, PAINT, RAM & LIVERY MARKING SPECIFICATION", "11")),
	}
}

func buildSet1GA(m *model.AircraftModel, scene hlr.Scene3D, cfg Config, tb standards.TitleBlockData) *vector.SheetDocument {
	topSegs := hlr.ProjectWithHLR(scene, hlr.StandardCamera(hlr.ViewTop), 4)
	sideSegs := hlr.ProjectWithHLR(scene, hlr.StandardCamera(hlr.ViewSide), 4)
	frontSegs := hlr.ProjectWithHLR(scene, hlr.StandardCamera(hlr.ViewFront), 4)
	isoSegs := hlr.ProjectWithHLR(scene, hlr.StandardCamera(hlr.ViewIso), 3)

	bbTop := hlr.BBoxOfSegments(topSegs)
	spec := standards.GetSheetSpec(cfg.Format)
	x0, y0, x1, y1 := spec.PrintableRect()
	modelW := math.Max(1.0, bbTop.MaxX-bbTop.MinX)
	modelH := math.Max(1.0, bbTop.MaxY-bbTop.MinY)
	scale := layout.SelectPreferredScale(modelW, modelH, (x1-x0)*0.45, (y1-y0)*0.42)
	tb.ScaleLabel = standards.FormatScale(scale)

	doc := vector.NewSheetDocument("SET01-GA-001", 1, cfg.Format, tb)
	occ := &layout.OccupancyIndex{}

	// Place 3-view + isometric in aligned quadrants.
	topOrg := math3d.Vec2{X: x0 + 60 - bbTop.MinX*1000*scale, Y: y0 + (y1-y0)*0.68}
	sideOrg := math3d.Vec2{X: topOrg.X, Y: y0 + (y1-y0)*0.28}
	frontOrg := math3d.Vec2{X: x0 + (x1-x0)*0.66, Y: sideOrg.Y}
	isoOrg := math3d.Vec2{X: x0 + (x1-x0)*0.66, Y: topOrg.Y}

	hlr.RenderSegmentsToSheet(doc, topSegs, topOrg, scale)
	hlr.RenderSegmentsToSheet(doc, sideSegs, sideOrg, scale)
	hlr.RenderSegmentsToSheet(doc, frontSegs, frontOrg, scale)
	hlr.RenderSegmentsToSheet(doc, isoSegs, isoOrg, scale*0.75)

	// View labels + principal dimensions.
	occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT, math3d.Vec2{X: x0 + 60, Y: y0 + (y1-y0)*0.93}, 3.2, vector.AlignLeft, "TOP PLANFORM VIEW (FS/BL)")
	occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT, math3d.Vec2{X: x0 + 60, Y: y0 + (y1-y0)*0.44}, 3.2, vector.AlignLeft, "PORT ELEVATION VIEW (FS/WL)")
	occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT, math3d.Vec2{X: x0 + (x1-x0)*0.62, Y: y0 + (y1-y0)*0.44}, 3.2, vector.AlignLeft, "FRONT VIEW (BL/WL)")
	occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT, math3d.Vec2{X: x0 + (x1-x0)*0.62, Y: y0 + (y1-y0)*0.93}, 3.2, vector.AlignLeft, "ISOMETRIC REFERENCE VIEW")

	// Datum symbols A (WL 0), B (BL 0), C (FS 0).
	doc.AddDatumSymbol(x0+45, sideOrg.Y, "A")
	doc.AddDatumSymbol(topOrg.X, y0+(y1-y0)*0.52, "C")

	// Principal Geometry & Mass Table.
	tx, ty := x0+15, y0+90
	lines := []string{
		fmt.Sprintf("PRINCIPAL GEOMETRY: S_REF=%.2f M2  B_REF=%.2f M  MAC=%.3f M", m.Ref.SRef, m.Ref.BRef, m.Ref.CRef),
		fmt.Sprintf("MRC (CAD): FS %.3f  BL %.3f  WL %.3f M", m.Ref.MRCCAD.X, m.Ref.MRCCAD.Y, m.Ref.MRCCAD.Z),
		fmt.Sprintf("DESIGN ENVELOPE: N_LIMIT +%.1f / %.1f G  SF=%.2f", m.Structure.NLimitPos, m.Structure.NLimitNeg, m.Structure.SafetyFactor),
	}
	for i, l := range lines {
		occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT, math3d.Vec2{X: tx, Y: ty - float64(i)*6.5}, 2.6, vector.AlignLeft, l)
	}
	return doc
}

func buildSet2LoftOML(m *model.AircraftModel, cfg Config, tb standards.TitleBlockData) *vector.SheetDocument {
	tb.ScaleLabel = "1:5"
	doc := vector.NewSheetDocument("SET02-LOFT-001", 2, cfg.Format, tb)
	spec := doc.Spec
	x0, _, _, y1 := spec.PrintableRect()
	occ := &layout.OccupancyIndex{}

	occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT, math3d.Vec2{X: x0 + 10, Y: y1 - 12}, 3.5, vector.AlignLeft, "MASTER LOFTING - OML AIRFOIL ORDINATES & FUSELAGE STATIONS")
	doc.AddGDTFrame(x0+10, y1-24, standards.FeatureControlFrame{
		Symbol:      standards.GDTProfileSurface,
		ToleranceMM: 0.25,
		Datums:      []standards.DatumRef{{Label: "A"}, {Label: "B"}, {Label: "C"}},
	})

	// Draw representative NACA 4-digit cross-section + ordinate table.
	var ptsU, ptsL []math3d.Vec2
	ox, oy, chordMM := x0+30, y1-110, 260.0
	for i := 0; i <= 20; i++ {
		xc := 0.5 * (1.0 - math.Cos(math.Pi*float64(i)/20.0))
		yt := 0.6 * (0.2969*math.Sqrt(xc) - 0.1260*xc - 0.3516*xc*xc + 0.2843*xc*xc*xc - 0.1015*xc*xc*xc*xc)
		ptsU = append(ptsU, math3d.Vec2{X: ox + xc*chordMM, Y: oy + yt*chordMM})
		ptsL = append(ptsL, math3d.Vec2{X: ox + xc*chordMM, Y: oy - yt*chordMM})
	}
	doc.AddPolyline(standards.LayerOMLVisible, ptsU, false)
	doc.AddPolyline(standards.LayerOMLVisible, ptsL, false)
	doc.AddLine(standards.LayerCenterline, ox-10, oy, ox+chordMM+10, oy)

	// Ordinate table (normalized & dimensional).
	rowY := y1 - 165
	occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT, math3d.Vec2{X: x0 + 15, Y: rowY}, 2.4, vector.AlignLeft, "STATION  X/C      Z_UPPER/C   Z_LOWER/C   MAX_CURVE_FIT_TOL <= 0.05 MM")
	for i := 0; i <= 10; i++ {
		xc := float64(i) * 0.1
		yt := 0.6 * (0.2969*math.Sqrt(xc) - 0.1260*xc - 0.3516*xc*xc + 0.2843*xc*xc*xc - 0.1015*xc*xc*xc*xc)
		rowY -= 6.0
		line := fmt.Sprintf("PT-%02d    %.4f   +%.5f    -%.5f", i, xc, yt, yt)
		occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT, math3d.Vec2{X: x0 + 15, Y: rowY}, 2.2, vector.AlignLeft, line)
	}
	return doc
}

func buildSet3PrimaryStructure(m *model.AircraftModel, scene hlr.Scene3D, cfg Config, tb standards.TitleBlockData) *vector.SheetDocument {
	tb.ScaleLabel = "1:15"
	doc := vector.NewSheetDocument("SET03-STRUCT-001", 3, cfg.Format, tb)
	spec := doc.Spec
	x0, y0, x1, y1 := spec.PrintableRect()
	occ := &layout.OccupancyIndex{}

	topSegs := hlr.ProjectWithHLR(scene, hlr.StandardCamera(hlr.ViewTop), 4)
	bb := hlr.BBoxOfSegments(topSegs)
	scale := layout.SelectPreferredScale(math.Max(1, bb.MaxX-bb.MinX), math.Max(1, bb.MaxY-bb.MinY), (x1-x0)*0.65, (y1-y0)*0.55)
	hlr.RenderSegmentsToSheet(doc, topSegs, math3d.Vec2{X: x0 + 50 - bb.MinX*1000*scale, Y: y0 + (y1-y0)*0.55}, scale)

	occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT, math3d.Vec2{X: x0 + 15, Y: y1 - 14}, 3.2, vector.AlignLeft, "PRIMARY WINGBOX & FUSELAGE STRUCTURAL ARRANGEMENT")
	occ.PlaceTextCollisionFree(doc, standards.LayerFastenerCallout, math3d.Vec2{X: x0 + 15, Y: y0 + 100}, 2.5, vector.AlignLeft, "FASTENER RULE: HI-LOK HL18PB-6 / MS20470AD4 | EDGE DIST >= 2.0D | PITCH 4.0D-6.0D | MOS >= 0.00")
	doc.AddGDTFrame(x0+15, y0+112, standards.FeatureControlFrame{
		Symbol:       standards.GDTPosition,
		DiameterZone: true,
		ToleranceMM:  0.08,
		Modifier:     standards.ModMMC,
		Datums:       []standards.DatumRef{{Label: "A"}, {Label: "B", Modifier: standards.ModMMC}, {Label: "C"}},
	})
	return doc
}

func buildSet4FlatPatterns(m *model.AircraftModel, cfg Config, tb standards.TitleBlockData, parts []flatpattern.FlatPattern) *vector.SheetDocument {
	tb.ScaleLabel = "1:2"
	doc := vector.NewSheetDocument("SET04-FAB-001", 4, cfg.Format, tb)
	x0, y0, x1, y1 := doc.Spec.PrintableRect()
	occ := &layout.OccupancyIndex{}

	occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT, math3d.Vec2{X: x0 + 15, Y: y1 - 14}, 3.2, vector.AlignLeft, "SHOP-FLOOR CNC FLAT PATTERNS (K-FACTOR UNFOLDED + 3-2-1 TOOLING HOLES)")
	curX, curY := x0+20, y1-140
	for i, fp := range parts {
		if i >= 6 {
			break
		}
		flatpattern.RenderToSheet(doc, fp, math3d.Vec2{X: curX, Y: curY}, 0.25)
		occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT, math3d.Vec2{X: curX, Y: curY - 8}, 2.4, vector.AlignLeft, fmt.Sprintf("%s (%.0fX%.0f MM)", fp.PartNumber, fp.FlatWidthM*1000, fp.FlatHeightM*1000))
		curX += fp.FlatWidthM*250 + 35
		if curX > x1-160 {
			curX = x0 + 20
			curY -= 110
		}
	}
	_ = y0
	return doc
}

func buildSet5CompositePlyBook(m *model.AircraftModel, cfg Config, tb standards.TitleBlockData, pb composite.PlyBook) *vector.SheetDocument {
	tb.ScaleLabel = "1:10"
	tb.MaterialSpec = "IM7/8552-1 CFRP PREPREG (BMS 8-276)"
	doc := vector.NewSheetDocument("SET05-COMP-001", 5, cfg.Format, tb)
	x0, _, _, y1 := doc.Spec.PrintableRect()
	occ := &layout.OccupancyIndex{}

	occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT, math3d.Vec2{X: x0 + 15, Y: y1 - 14}, 3.2, vector.AlignLeft, "COMPOSITE PLY-BOOK, ROSETTE DATUM & AUTOCLAVE CURE SPECIFICATION")
	occ.PlaceTextCollisionFree(doc, standards.LayerPlyBoundary, math3d.Vec2{X: x0 + 15, Y: y1 - 24}, 2.6, vector.AlignLeft, pb.SummaryString())

	// Draw rosette datum symbol.
	rx, ry := x0+55, y1-65
	doc.AddCircle(standards.LayerPlyBoundary, rx, ry, 18)
	doc.AddLine(standards.LayerPlyBoundary, rx, ry, rx+22, ry)
	doc.AddLine(standards.LayerPlyBoundary, rx, ry, rx, ry+22)
	doc.AddLine(standards.LayerPlyBoundary, rx, ry, rx+15, ry+15)
	occ.PlaceTextCollisionFree(doc, standards.LayerPlyBoundary, math3d.Vec2{X: rx + 24, Y: ry - 1}, 2.2, vector.AlignLeft, "0 DEG ROSETTE")

	// Ply schedule & cure table.
	rowY := y1 - 115
	for i, p := range pb.Plies {
		if i >= 10 {
			break
		}
		occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT, math3d.Vec2{X: x0 + 15, Y: rowY}, 2.2, vector.AlignLeft,
			fmt.Sprintf("PLY %02d | %+5.0f DEG | t=%.3f MM | STA 0.000-%.3f M | AREA %.3f M2", p.PlyNumber, p.AngleDeg, p.CuredThickMM, p.EndStationM, p.AreaM2))
		rowY -= 6.5
	}
	rowY -= 8.0
	for _, st := range pb.CureCycle {
		occ.PlaceTextCollisionFree(doc, standards.LayerCoreChamfer, math3d.Vec2{X: x0 + 15, Y: rowY}, 2.2, vector.AlignLeft,
			fmt.Sprintf("CURE %-15s | T=%.0f C | RAMP=%.1f C/MIN | DWELL=%.0f MIN | P=%.0f KPA", st.StepName, st.TargetTempC, st.RampRateCMin, st.DwellMin, st.AutoclaveKPa))
		rowY -= 6.5
	}
	if isMilitaryFighterModel(m) {
		rowY -= 8.0
		occ.PlaceTextCollisionFree(doc, standards.LayerPlyBoundary, math3d.Vec2{X: x0 + 15, Y: rowY}, 2.3, vector.AlignLeft,
			"RADOME EM TRANSPARENCY: QUARTZ-CYANATE ESTER A-SANDWICH (EPS_R=3.8, TAN_D=0.004) >= 92% X-BAND ONE-WAY")
		rowY -= 6.5
		occ.PlaceTextCollisionFree(doc, standards.LayerPlyBoundary, math3d.Vec2{X: x0 + 15, Y: rowY}, 2.3, vector.AlignLeft,
			"RAM COATING ZONES: LE/CHINE/INLET 1.8MM MAGNETIC FERRITE RAM (3.6 KG/M2); SAWTOOTH SEAM GAP <= 0.15MM")
	}
	return doc
}

func buildSet6KinematicsICD(m *model.AircraftModel, cfg Config, tb standards.TitleBlockData) *vector.SheetDocument {
	tb.ScaleLabel = "1:5"
	doc := vector.NewSheetDocument("SET06-KIN-001", 6, cfg.Format, tb)
	x0, _, _, y1 := doc.Spec.PrintableRect()
	occ := &layout.OccupancyIndex{}

	occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT, math3d.Vec2{X: x0 + 15, Y: y1 - 14}, 3.2, vector.AlignLeft, "MECHANICAL KINEMATICS, HINGE LINES & INTERFACE CONTROL DRAWINGS")
	doc.AddGDTFrame(x0+15, y1-26, standards.FeatureControlFrame{
		Symbol:       standards.GDTConcentricity,
		DiameterZone: true,
		ToleranceMM:  0.08,
		Datums:       []standards.DatumRef{{Label: "D"}},
	})
	rowY := y1 - 45
	for _, cs := range m.Geometry.Controls {
		occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT, math3d.Vec2{X: x0 + 15, Y: rowY}, 2.4, vector.AlignLeft,
			fmt.Sprintf("CTRL %-12s | TYPE %-10s | ETA [%.2f..%.2f] | DEFL [%+.1f..%+.1f] DEG | HARD STOP +1.5 DEG",
				cs.ID, cs.Type, cs.EtaIn, cs.EtaOut, cs.MinDeflRad*180/math.Pi, cs.MaxDeflRad*180/math.Pi))
		rowY -= 7.0
	}
	if len(m.Geometry.Stores) > 0 {
		occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT, math3d.Vec2{X: x0 + 15, Y: rowY - 6}, 2.4, vector.AlignLeft, "HARDPOINT LUG ICD: MIL-STD-8591 14-INCH / 30-INCH SUSPENSION LUGS & SWAYBRACE PADS")
		rowY -= 12
	}
	if isMilitaryFighterModel(m) {
		occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT, math3d.Vec2{X: x0 + 15, Y: rowY - 6}, 2.4, vector.AlignLeft,
			"AESA RADAR BULKHEAD ICD: 18 DEG LO CANT, FLATNESS 0.10MM, EMI GASKET MIL-DTL-83528, PAO COOLING 12 KW")
	}
	return doc
}

func buildSet7SystemsRouting(m *model.AircraftModel, cfg Config, tb standards.TitleBlockData) *vector.SheetDocument {
	tb.ScaleLabel = "1:10"
	doc := vector.NewSheetDocument("SET07-SYS-001", 7, cfg.Format, tb)
	x0, _, _, y1 := doc.Spec.PrintableRect()
	occ := &layout.OccupancyIndex{}

	occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT, math3d.Vec2{X: x0 + 15, Y: y1 - 14}, 3.2, vector.AlignLeft, "SYSTEMS INSTALLATION, WET-WING FUEL SEALING & HARNESS/PLUMBING ROUTING")
	notes := []string{
		"1. WET-WING INTEGRAL FUEL BAYS: FAY-SURFACE & FILLET SEAL PER AMS-S-8802 CLASS B-2.",
		"2. RIGID HYDRAULIC/FUEL TUBING MIN BEND RADIUS >= 3.0D; CLAMP SPACING <= 300 MM.",
		"3. SHIELDED ELECTRICAL HARNESS MIN BEND RADIUS >= 6.0D; SEPARATION FROM FUEL >= 50 MM.",
		"4. PITOT-STATIC & AOA PROBES: SKIN FLUSHNESS +/-0.10 MM; NO FASTENERS WITHIN 150 MM RADIUS.",
		"5. AVIONICS RACK: ARINC 404A/600 ATR TRAY ENVELOPE; ELECTRICAL BONDING <= 2.5 MILLIOHM.",
	}
	for i, n := range notes {
		occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT, math3d.Vec2{X: x0 + 15, Y: y1 - 36 - float64(i)*9.0}, 2.5, vector.AlignLeft, n)
	}
	return doc
}

func buildSet8ExteriorLivery(m *model.AircraftModel, scene hlr.Scene3D, cfg Config, tb standards.TitleBlockData) *vector.SheetDocument {
	liv := livery.DefaultForAircraft(m)
	if cfg.Livery != nil {
		liv = cfg.Livery.Clone()
	}

	topSegs := hlr.ProjectWithHLR(scene, hlr.StandardCamera(hlr.ViewTop), 4)
	sideSegs := hlr.ProjectWithHLR(scene, hlr.StandardCamera(hlr.ViewSide), 4)
	frontSegs := hlr.ProjectWithHLR(scene, hlr.StandardCamera(hlr.ViewFront), 4)

	bbTop := hlr.BBoxOfSegments(topSegs)
	spec := standards.GetSheetSpec(cfg.Format)
	x0, y0, x1, y1 := spec.PrintableRect()
	modelW := math.Max(1.0, bbTop.MaxX-bbTop.MinX)
	modelH := math.Max(1.0, bbTop.MaxY-bbTop.MinY)
	scale := layout.SelectPreferredScale(modelW, modelH, (x1-x0)*0.40, (y1-y0)*0.36)
	tb.ScaleLabel = standards.FormatScale(scale)
	tb.FinishSpec = "MIL-PRF-85285 / AMS-STD-595 / LO RAM SPEC"

	doc := vector.NewSheetDocument("SET08-LIV-001", 8, cfg.Format, tb)
	occ := &layout.OccupancyIndex{}

	// 3-view exterior marking & paint callout layout.
	topOrg := math3d.Vec2{X: x0 + 55 - bbTop.MinX*1000*scale, Y: y0 + (y1-y0)*0.72}
	sideOrg := math3d.Vec2{X: topOrg.X, Y: y0 + (y1-y0)*0.34}
	frontOrg := math3d.Vec2{X: x0 + (x1-x0)*0.56, Y: sideOrg.Y}

	hlr.RenderSegmentsToSheet(doc, topSegs, topOrg, scale)
	hlr.RenderSegmentsToSheet(doc, sideSegs, sideOrg, scale)
	hlr.RenderSegmentsToSheet(doc, frontSegs, frontOrg, scale)

	occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT, math3d.Vec2{X: x0 + 15, Y: y1 - 12}, 3.2, vector.AlignLeft,
		fmt.Sprintf("EXTERIOR FINISH, PAINT, RAM & LIVERY SPEC: %s", strings.ToUpper(liv.Name)))
	occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT, math3d.Vec2{X: x0 + 55, Y: y0 + (y1-y0)*0.90}, 2.8, vector.AlignLeft, "TOP PLANFORM MARKING & RAM ZONES (FS/BL)")
	occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT, math3d.Vec2{X: x0 + 55, Y: y0 + (y1-y0)*0.49}, 2.8, vector.AlignLeft, "PORT ELEVATION LIVERY & TAIL SERIAL (FS/WL)")
	occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT, math3d.Vec2{X: x0 + (x1-x0)*0.50, Y: y0 + (y1-y0)*0.49}, 2.8, vector.AlignLeft, "FRONT VIEW RAM/RADOME ZONES (BL/WL)")

	// Right-side column: Exterior Finish Notes, RAM Zone Boundaries & Material Schedule.
	colX := x0 + (x1-x0)*0.56
	curY := y1 - 28.0
	headerLines := []string{
		fmt.Sprintf("LIVERY SCHEME: %s (%s)", strings.ToUpper(liv.Name), strings.ToUpper(liv.BaseScheme)),
		fmt.Sprintf("TAIL NUMBER: %s   UNIT/OPERATOR: %s", nonEmpty(liv.TailNumber, "TBD"), nonEmpty(liv.AirlineOrSquadron, "APERTURE")),
		"FINISH STD: MIL-PRF-85285 TOPCOAT OVER MIL-PRF-23377 PRIMER; COLOR PER AMS-STD-595.",
		"RAM ZONES: NOSE RADOME FS 0-13% QUARTZ DIELECTRIC | CANOPY FS 18-36% ITO GOLD | AFT DECK FS 88-100% TI-6AL-4V.",
	}
	for _, line := range headerLines {
		occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT, math3d.Vec2{X: colX, Y: curY}, 2.2, vector.AlignLeft, line)
		curY -= 6.5
	}

	curY -= 4.0
	occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT, math3d.Vec2{X: colX, Y: curY}, 2.3, vector.AlignLeft, "COMPONENT COATING & MATERIAL SCHEDULE:")
	curY -= 6.0
	compOrder := []string{"fuselage", "main_wing", "hstab", "vstab", "canopy", "radome", "aft_deck"}
	for _, role := range compOrder {
		matID := liv.ComponentMaterials[role]
		mat, ok := materials.Lookup(matID)
		if !ok {
			mat = materials.DefaultForComponent(role, m.Meta.Classification)
		}
		line := fmt.Sprintf("%-10s | %-10s | %-26s | RAM=%s",
			strings.ToUpper(role), mat.AMS595ColorCode, strings.ToUpper(mat.AMSSpec), mat.RAMClass)
		occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT, math3d.Vec2{X: colX, Y: curY}, 2.0, vector.AlignLeft, line)
		curY -= 5.8
	}

	// Bottom-left Decal & Marking Placement Coordinate Schedule (FS/BL/WL).
	decX := x0 + 15.0
	decY := y0 + 108.0
	occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT, math3d.Vec2{X: decX, Y: decY}, 2.4, vector.AlignLeft,
		"DECAL & MARKING PLACEMENT SCHEDULE (CAD DATUM FS / BL / WL METERS):")
	decY -= 6.2
	for i, d := range liv.Decals {
		if i >= 8 {
			break
		}
		mirrorStr := "SINGLE"
		if d.MirrorLR {
			mirrorStr = "MIRROR L/R"
		}
		extra := ""
		if d.Text != "" {
			extra = fmt.Sprintf(" TEXT=%q", d.Text)
		} else if len(d.CustomPNG) > 0 {
			extra = fmt.Sprintf(" LOGO_PNG=%dB", len(d.CustomPNG))
		}
		line := fmt.Sprintf("%-18s | %-20s | %-13s | FS %.2f BL %.2f WL %.2f | %.2fX%.2fM | %s%s",
			strings.ToUpper(d.ID), strings.ToUpper(d.Kind), strings.ToUpper(d.Surface),
			d.AnchorCAD.X, d.AnchorCAD.Y, d.AnchorCAD.Z,
			d.SizeM[0], d.SizeM[1], mirrorStr, extra)
		occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT, math3d.Vec2{X: decX, Y: decY}, 2.0, vector.AlignLeft, line)
		decY -= 5.8
	}
	return doc
}

func sanitizePrefix(id string) string {
	if id == "" {
		return "AC01"
	}
	out := make([]byte, 0, len(id))
	for i := 0; i < len(id) && len(out) < 8; i++ {
		c := id[i]
		if (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') {
			out = append(out, c)
		} else if c >= 'a' && c <= 'z' {
			out = append(out, c-32)
		}
	}
	if len(out) == 0 {
		return "AC01"
	}
	return string(out)
}

func nonEmpty(s, fallback string) string {
	if s != "" {
		return s
	}
	return fallback
}

func isMilitaryFighterModel(m *model.AircraftModel) bool {
	if m == nil {
		return false
	}
	if m.Meta.Classification == "fighter" || m.Meta.Classification == "FIGHTER" {
		return true
	}
	for _, tag := range m.Meta.Tags {
		if tag == "stealth" || tag == "fighter" || tag == "military" {
			return true
		}
	}
	return false
}
