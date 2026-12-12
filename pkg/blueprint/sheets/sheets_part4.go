package sheets

import (
	"fmt"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/dfm"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/layout"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/standards"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/vector"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"math"
	"strings"
)

func computeSheetFeasibilityMetrics(m *model.AircraftModel, hw *hardware.HardwareLayout, massKg float64) sheetFeasibilityMetrics {
	out := sheetFeasibilityMetrics{
		dfmBuildable: true,
		airflowOK:    true,
		verdict:      "FLIGHT-READY / CERTIFIABLE",
	}
	if m == nil {
		out.dfmBuildable = false
		out.verdict = "DESIGN REVIEW REQUIRED"
		return out
	}
	rep := dfm.EvaluateBuildability(m, hw)
	out.dfmBuildable = rep.Buildable && rep.BlockerCount == 0
	out.dfmBlockers = rep.BlockerCount

	cgX := finiteOr(m.Ref.MRCCAD.X, 0)
	if hw != nil && len(hw.Items) > 0 {
		hm := hardware.ComputeBuiltUpMass(m, hw, "")
		if hm.TotalMassKg > 1.0 && !math.IsNaN(hm.TotalMassKg) {
			massKg = hm.TotalMassKg
			cgX = hm.CG.X
		}
	}
	npX := estimateSheetNeutralPointX(m)
	out.cgXM = cgX
	out.npXM = npX
	if m.Ref.CRef > 1e-6 {
		out.staticMarginPct = ((npX - cgX) / m.Ref.CRef) * 100.0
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
		out.twDry = dryN / (massKg * 9.80665)
		out.twAB = abN / (massKg * 9.80665)
	}
	if m.Ref.SRef > 1e-6 {
		out.wingLoadingKgM2 = massKg / m.Ref.SRef
		ar := (m.Ref.BRef * m.Ref.BRef) / m.Ref.SRef
		// Classic aerodynamic estimate L/D_max = 0.5 * sqrt(pi * e * AR / CD0).
		cd0 := 0.022
		if isMilitaryFighterModel(m) {
			cd0 = 0.019
		}
		out.ldMaxEst = 0.5 * math.Sqrt(math.Pi*0.80*math.Max(1.5, ar)/cd0)
	}

	plumb := hardware.ComputePropulsionPlumbing(m, hw, 0.85)
	conn := 0
	for _, t := range plumb.AirTunnels {
		if t.Connected {
			conn++
		}
	}
	unob := 0
	for _, e := range plumb.Exhausts {
		if e.Unobstructed {
			unob++
		}
	}
	if len(plumb.AirTunnels) > 0 && conn < len(plumb.AirTunnels) {
		out.airflowOK = false
	}
	if len(plumb.Exhausts) > 0 && unob < len(plumb.Exhausts) {
		out.airflowOK = false
	}
	if len(plumb.PlumeHazards) > 0 {
		out.airflowOK = false
	}
	if len(plumb.Exhausts) == 0 && len(m.Propulsion) == 0 {
		out.airflowSummary = "UNPOWERED / GLIDER"
	} else if out.airflowOK {
		out.airflowSummary = fmt.Sprintf("T/W %.2f/%.2f | INTAKE->ENG->EXH OK", out.twDry, out.twAB)
	} else {
		out.airflowSummary = fmt.Sprintf("T/W %.2f/%.2f | AIRFLOW/PLUME CHECK", out.twDry, out.twAB)
	}

	if !out.dfmBuildable || !out.airflowOK || out.staticMarginPct < -8.0 {
		out.verdict = "DESIGN REVIEW REQUIRED"
	}
	return out
}

// drawGABillOfMaterials renders a shop-floor aerospace Bill of Materials (top-level
// assemblies) directly above the Title Block, populated from the aircraft's airframe
// bodies, lifting surfaces, nacelles, and major OEM hardware assemblies.
func drawGABillOfMaterials(
	doc *vector.SheetDocument,
	m *model.AircraftModel,
	hw *hardware.HardwareLayout,
	prefix string,
	x, y, w, h, tScale float64,
) {
	type bomRow struct {
		item   string
		partNo string
		desc   string
		matl   string
		qty    string
		mass   string
	}
	matlAirframe := nonEmpty(m.Structure.MaterialSpec, "IM7/8552 CFRP")
	if len(matlAirframe) > 16 {
		matlAirframe = matlAirframe[:16]
	}
	var rows []bomRow
	itemNo := 1
	addRow := func(partNo, desc, matl string, qty int, massKg float64) {
		if len(rows) >= 7 {
			return
		}
		massStr := "-"
		if massKg > 0.05 {
			massStr = fmt.Sprintf("%.0f", massKg)
		}
		rows = append(rows, bomRow{
			item:   fmt.Sprintf("%02d", itemNo),
			partNo: partNo,
			desc:   strings.ToUpper(desc),
			matl:   strings.ToUpper(matl),
			qty:    fmt.Sprintf("%d", max(1, qty)),
			mass:   massStr,
		})
		itemNo++
	}

	for i, f := range m.Geometry.Fuselages {
		mat := matlAirframe
		if f.IsCanopy() {
			mat = "POLYCARB / ITO"
		}
		addRow(fmt.Sprintf("%s-FUS%02d", prefix, i+1), nonEmpty(f.Name, f.ID), mat, 1, 0)
	}
	for i, wg := range m.Geometry.Wings {
		qty := 1
		if wg.Symmetric {
			qty = 2
		}
		addRow(fmt.Sprintf("%s-WNG%02d", prefix, i+1), nonEmpty(wg.Name, wg.ID), matlAirframe, qty, 0)
	}
	for i, nac := range m.Geometry.Nacelles {
		qty := 1
		if nac.Symmetric {
			qty = 2
		}
		addRow(fmt.Sprintf("%s-NAC%02d", prefix, i+1), nonEmpty(nac.Name, nac.ID), "TI-6AL-4V AMS4911", qty, 0)
	}
	if hw != nil {
		for i, it := range hw.Items {
			if it.Category == hardware.CategoryEngine || it.Category == hardware.CategoryAvionics || it.Category == hardware.CategoryCockpit {
				addRow(fmt.Sprintf("%s-HW%02d", prefix, i+1), nonEmpty(it.Name, it.ID), "OEM / MIL-STD", it.InstanceCount(), it.DryMassKg*float64(it.InstanceCount()))
			}
		}
	} else if len(m.Propulsion) > 0 {
		pr := m.Propulsion[0]
		addRow(fmt.Sprintf("%s-ENG01", prefix), nonEmpty(pr.Name, pr.Type), "INCONEL 718 / TI", max(1, pr.Count), 0)
	}
	if len(rows) == 0 {
		addRow(prefix+"-00-100", "AIRFRAME PRIMARY ASSEMBLY", matlAirframe, 1, 0)
	}

	doc.AddRect(standards.LayerTitleBlock, x, y, w, h)
	titleH := 7.8 * tScale
	colHdrH := 6.6 * tScale
	doc.AddLine(standards.LayerTitleBlock, x, y+h-titleH, x+w, y+h-titleH)
	doc.AddText(standards.LayerTitleBlock, x+3.0*tScale, y+h-titleH+2.1*tScale, 3.6*tScale, vector.AlignLeft, "BILL OF MATERIALS (TOP-LEVEL ASSEMBLIES)", true)

	hdrBotY := y + h - titleH - colHdrH
	doc.AddLine(standards.LayerTitleBlock, x, hdrBotY, x+w, hdrBotY)

	// Column right edges: ITEM | PART NO. | DESCRIPTION | MATERIAL / SPEC | QTY | MASS kg
	colFrac := []float64{0.07, 0.27, 0.57, 0.81, 0.89, 1.00}
	colX := make([]float64, len(colFrac)+1)
	colX[0] = x
	for i, f := range colFrac {
		colX[i+1] = x + w*f
		if i < len(colFrac)-1 {
			doc.AddLine(standards.LayerTitleBlock, colX[i+1], y, colX[i+1], y+h-titleH)
		}
	}
	headers := []string{"ITEM", "PART NO.", "DESCRIPTION", "MATERIAL / SPEC", "QTY", "MASS"}
	for i, hdr := range headers {
		cx := colX[i] + 1.8*tScale
		align := vector.AlignLeft
		if i == 0 || i >= 4 {
			cx = 0.5 * (colX[i] + colX[i+1])
			align = vector.AlignCenter
		}
		doc.AddText(standards.LayerTitleBlock, cx, hdrBotY+1.9*tScale, 2.6*tScale, align, hdr, true)
	}

	rowH := (hdrBotY - y) / float64(len(rows))
	for i, r := range rows {
		ry := hdrBotY - float64(i+1)*rowH
		if i < len(rows)-1 {
			doc.AddLine(standards.LayerTitleBlock, x, ry, x+w, ry)
		}
		vals := []string{r.item, r.partNo, r.desc, r.matl, r.qty, r.mass}
		for c, val := range vals {
			cw := (colX[c+1] - colX[c]) - 3.0*tScale
			vh := 2.7 * tScale
			if float64(len(val))*vh*0.60 > cw && len(val) > 0 {
				vh = math.Max(2.1*tScale, cw/(float64(len(val))*0.60))
			}
			maxCh := max(3, int(math.Floor(cw/(vh*0.60))))
			val = truncateASCII(val, maxCh)
			tx := colX[c] + 1.6*tScale
			align := vector.AlignLeft
			if c == 0 || c >= 4 {
				tx = 0.5 * (colX[c] + colX[c+1])
				align = vector.AlignCenter
			}
			doc.AddText(standards.LayerTitleBlock, tx, ry+rowH*0.26, vh, align, val, true)
		}
	}
}

func drawGALinearDimH(doc *vector.SheetDocument, x1, x2, refY, dimY, textH float64, label string) {
	if x2 < x1 {
		x1, x2 = x2, x1
	}
	if x2-x1 < 4.0 {
		return
	}
	dir := 1.0
	if dimY < refY {
		dir = -1.0
	}
	// ISO 129-1 / DIN 406 / GB/T 4458.4: 1.5 mm gap from feature, 2.0 mm overshoot,
	// unbroken continuous dimension line, 15-degree (3:1) filled arrowheads, text ABOVE line.
	gap := 1.5 * dir
	overshoot := 2.0 * dir
	startY := refY + gap
	if (dir > 0 && startY > dimY) || (dir < 0 && startY < dimY) {
		startY = refY
	}
	doc.AddLine(standards.LayerDimGDT, x1, startY, x1, dimY+overshoot)
	doc.AddLine(standards.LayerDimGDT, x2, startY, x2, dimY+overshoot)
	doc.AddLine(standards.LayerDimGDT, x1, dimY, x2, dimY)
	aLen := math.Min(3.2, (x2-x1)*0.22)
	doc.AddArrowhead(standards.LayerDimGDT, x1, dimY, 1, 0, aLen, aLen/6.0)
	doc.AddArrowhead(standards.LayerDimGDT, x2, dimY, -1, 0, aLen, aLen/6.0)
	doc.AddText(standards.LayerDimGDT, 0.5*(x1+x2), dimY+1.3, textH, vector.AlignCenter, label, true)
}

func drawGALinearDimV(doc *vector.SheetDocument, dimX, y1, y2, refX, textH float64, label string) {
	if y2 < y1 {
		y1, y2 = y2, y1
	}
	if y2-y1 < 4.0 {
		return
	}
	dir := 1.0
	if dimX < refX {
		dir = -1.0
	}
	gap := 1.5 * dir
	overshoot := 2.0 * dir
	startX := refX + gap
	if (dir > 0 && startX > dimX) || (dir < 0 && startX < dimX) {
		startX = refX
	}
	doc.AddLine(standards.LayerDimGDT, startX, y1, dimX+overshoot, y1)
	doc.AddLine(standards.LayerDimGDT, startX, y2, dimX+overshoot, y2)
	doc.AddLine(standards.LayerDimGDT, dimX, y1, dimX, y2)
	aLen := math.Min(3.2, (y2-y1)*0.22)
	doc.AddArrowhead(standards.LayerDimGDT, dimX, y1, 0, 1, aLen, aLen/6.0)
	doc.AddArrowhead(standards.LayerDimGDT, dimX, y2, 0, -1, aLen, aLen/6.0)
	doc.Texts = append(doc.Texts, vector.Text{
		Layer:    standards.LayerDimGDT,
		Pos:      math3d.Vec2{X: dimX - 1.6, Y: 0.5 * (y1 + y2)},
		HeightMM: textH,
		AngleRad: math.Pi * 0.5,
		Align:    vector.AlignCenter,
		Content:  label,
		IsChrome: true,
	})
}

func drawGALeaderCallout(doc *vector.SheetDocument, occ *layout.OccupancyIndex, target, anchor math3d.Vec2, textH float64, label string) {
	placed := occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT, anchor, textH, vector.AlignLeft, label)
	textW := float64(len(label)) * textH * 0.54
	// ISO 129 / GB/T 4458.4 leader: straight diagonal stem with 15-degree filled arrowhead
	// touching the exact target feature + horizontal landing shoulder directly under text.
	shoulderY := placed.Y - 1.0
	if target.X >= placed.X+textW*0.5 {
		elbow := math3d.Vec2{X: placed.X + textW + 2.2, Y: shoulderY}
		shoulderStart := placed.X - 0.6
		doc.AddLine(standards.LayerDimGDT, target.X, target.Y, elbow.X, elbow.Y)
		doc.AddLine(standards.LayerDimGDT, shoulderStart, shoulderY, elbow.X, elbow.Y)
		doc.AddArrowhead(standards.LayerDimGDT, target.X, target.Y, elbow.X-target.X, elbow.Y-target.Y, 3.2, 0.52)
		return
	}
	elbow := math3d.Vec2{X: placed.X - 2.2, Y: shoulderY}
	shoulderEnd := placed.X + textW + 0.6
	doc.AddLine(standards.LayerDimGDT, target.X, target.Y, elbow.X, elbow.Y)
	doc.AddLine(standards.LayerDimGDT, elbow.X, elbow.Y, shoulderEnd, shoulderY)
	doc.AddArrowhead(standards.LayerDimGDT, target.X, target.Y, elbow.X-target.X, elbow.Y-target.Y, 3.2, 0.52)
}

// addAnnularMaterialHatch constructs a slit-connected annular polygon between outer OML
// and inner IML contours and fills ONLY the structural wall thickness with an ISO 128-50
// material-specific hatch pattern, leaving the interior cabin/systems bay clean.
func addAnnularMaterialHatch(doc *vector.SheetDocument, outer, inner []math3d.Vec2, pattern standards.HatchPattern, spacingMM float64) {
	if len(outer) < 3 || len(inner) < 3 {
		return
	}
	ring := make([]math3d.Vec2, 0, len(outer)+len(inner)+2)
	ring = append(ring, outer...)
	ring = append(ring, outer[0])
	for i := len(inner) - 1; i >= 0; i-- {
		ring = append(ring, inner[i])
	}
	ring = append(ring, inner[len(inner)-1])
	doc.AddHatchPolygon(standards.LayerHatch, ring, pattern, spacingMM)
}

// drawAsymmetricInternalSystems renders realistic, non-mirrored aerospace internal
// system routings inside a fuselage cross-section cavity: port hydraulic & ECS ducts,
// starboard fuel transfer manifolds & 270VDC/1553B avionics wire harnesses, offset
// keel webs, and station-specific mission avionics LRU racks.
func drawAsymmetricInternalSystems(doc *vector.SheetDocument, cx, cy, cavW, cavH float64, stationIdx int, tScale float64) {
	if cavW < 5.0*tScale || cavH < 4.0*tScale {
		return
	}
	// Offset asymmetric structural floor / shelf + vertical keel web (shifted slightly port).
	keelX := cx - cavW*0.06
	shelfY := cy - cavH*0.08
	doc.AddLine(standards.LayerIMLVisible, cx-cavW*0.44, shelfY, cx+cavW*0.44, shelfY)
	doc.AddLine(standards.LayerIMLVisible, keelX, cy-cavH*0.42, keelX, shelfY)

	rSmall := math.Max(0.75*tScale, math.Min(cavW, cavH)*0.055)
	rMed := rSmall * 1.45

	switch stationIdx % 6 {
	case 0: // Forward Radome / Avionics bay: port liquid-cooling manifold, stbd AESA power rack
		doc.AddCircle(standards.LayerIMLVisible, cx-cavW*0.24, cy+cavH*0.08, rMed)
		doc.AddCircle(standards.LayerIMLVisible, cx-cavW*0.24, cy-cavH*0.18, rSmall)
		doc.AddRect(standards.LayerIMLVisible, cx+cavW*0.06, cy-cavH*0.04, cavW*0.28, cavH*0.26)
		doc.AddLine(standards.LayerHidden, cx+cavW*0.06, cy+cavH*0.09, cx+cavW*0.34, cy+cavH*0.09)
	case 1: // Cockpit / Forward Fuselage: port ECS bleed duct, stbd OBOGS + avionics console
		doc.AddCircle(standards.LayerIMLVisible, cx-cavW*0.30, cy-cavH*0.22, rMed*1.15)
		doc.AddRect(standards.LayerIMLVisible, cx-cavW*0.20, cy+cavH*0.02, cavW*0.34, cavH*0.28)
		doc.AddRect(standards.LayerIMLVisible, cx+cavW*0.18, cy-cavH*0.28, cavW*0.18, cavH*0.18)
		doc.AddCircle(standards.LayerIMLVisible, cx+cavW*0.28, cy+cavH*0.14, rSmall)
		doc.AddCircle(standards.LayerIMLVisible, cx+cavW*0.22, cy+cavH*0.20, rSmall)
	case 2: // Forward Weapons Bay & Fuel: port 5000 PSI HYD A twin lines, stbd fuel xfer + 270VDC harness
		doc.AddCircle(standards.LayerIMLVisible, cx-cavW*0.32, cy+cavH*0.14, rSmall)
		doc.AddCircle(standards.LayerIMLVisible, cx-cavW*0.24, cy+cavH*0.14, rSmall)
		doc.AddRect(standards.LayerIMLVisible, cx-cavW*0.24, cy-cavH*0.38, cavW*0.42, cavH*0.26)
		doc.AddCircle(standards.LayerIMLVisible, cx+cavW*0.26, cy+cavH*0.16, rMed*1.2)
		doc.AddRect(standards.LayerHidden, cx+cavW*0.22, cy-cavH*0.26, cavW*0.16, cavH*0.14)
	case 3: // Wing Carry-Through Titanium Box: asymmetric webs, port HYD/EHA servo bay, stbd fuel collector + 1553B
		doc.AddLine(standards.LayerIMLVisible, cx-cavW*0.26, cy-cavH*0.38, cx-cavW*0.26, cy+cavH*0.34)
		doc.AddLine(standards.LayerIMLVisible, cx+cavW*0.18, cy-cavH*0.38, cx+cavW*0.18, cy+cavH*0.34)
		doc.AddRect(standards.LayerIMLVisible, cx-cavW*0.40, cy-cavH*0.02, cavW*0.12, cavH*0.22)
		doc.AddCircle(standards.LayerIMLVisible, cx-cavW*0.34, cy-cavH*0.20, rSmall)
		doc.AddCircle(standards.LayerIMLVisible, cx+cavW*0.28, cy+cavH*0.14, rMed*1.1)
		doc.AddCircle(standards.LayerIMLVisible, cx+cavW*0.30, cy-cavH*0.18, rSmall)
		doc.AddCircle(standards.LayerIMLVisible, cx+cavW*0.23, cy-cavH*0.24, rSmall)
	case 4: // Engine Bay / Twin Firewall: central firewall shifted slightly + port fire bottle/bleed + stbd fuel boost
		doc.AddLine(standards.LayerOMLVisible, cx-cavW*0.03, cy-cavH*0.40, cx-cavW*0.03, cy+cavH*0.38)
		doc.AddCircle(standards.LayerIMLVisible, cx-cavW*0.26, cy+cavH*0.04, rMed*1.4)
		doc.AddCircle(standards.LayerIMLVisible, cx-cavW*0.32, cy-cavH*0.24, rSmall)
		doc.AddCircle(standards.LayerIMLVisible, cx+cavW*0.24, cy+cavH*0.02, rMed*1.4)
		doc.AddRect(standards.LayerIMLVisible, cx+cavW*0.04, cy+cavH*0.18, cavW*0.16, cavH*0.14)
		doc.AddCircle(standards.LayerIMLVisible, cx+cavW*0.30, cy-cavH*0.22, rMed)
	default: // Aft Tail / Exhaust Frame: port APU exhaust/bleed duct, stbd tail-actuator EHA manifold
		doc.AddCircle(standards.LayerIMLVisible, cx-cavW*0.24, cy+cavH*0.12, rMed*1.25)
		doc.AddRect(standards.LayerIMLVisible, cx+cavW*0.10, cy-cavH*0.04, cavW*0.24, cavH*0.24)
		doc.AddCircle(standards.LayerIMLVisible, cx+cavW*0.28, cy-cavH*0.22, rSmall)
		doc.AddCircle(standards.LayerIMLVisible, cx+cavW*0.20, cy-cavH*0.22, rSmall)
	}
}

func drawGAGraphicScaleBar(doc *vector.SheetDocument, x, y, scale, tScale, maxWidthMM float64) {
	mmPerM := 1000.0 * scale
	if mmPerM <= 0 {
		return
	}
	// Choose clean total bar length in meters (2, 5, 10, 20, 50m) fitting inside maxWidthMM.
	totalM := 10.0
	for _, cand := range []float64{50, 20, 10, 5, 2, 1} {
		if cand*mmPerM <= maxWidthMM*0.82 && cand*mmPerM >= 45.0*tScale {
			totalM = cand
			break
		}
	}
	stepM := totalM / 5.0
	if totalM == 10 {
		stepM = 1.0
	} else if totalM == 5 {
		stepM = 1.0
	}
	barW := totalM * mmPerM
	if barW > maxWidthMM {
		barW = maxWidthMM
		stepM = totalM / 5.0
	}
	barH := 4.2 * tScale
	nSegs := int(math.Round(totalM / stepM))
	if nSegs < 2 {
		nSegs = 5
	}
	segW := barW / float64(nSegs)

	doc.AddRect(standards.LayerTitleBlock, x, y, barW, barH)
	for i := 0; i < nSegs; i++ {
		sx := x + float64(i)*segW
		if i%2 == 0 {
			doc.AddFilledRect(standards.LayerTitleBlock, sx, y, segW, barH)
		}
		if i == 0 || i == nSegs || i%2 == 0 || nSegs <= 5 {
			doc.AddLine(standards.LayerTitleBlock, sx, y+barH, sx, y+barH+2.0*tScale)
			valM := float64(i) * stepM
			lbl := fmt.Sprintf("%.0f", valM)
			if i == nSegs {
				lbl = fmt.Sprintf("%.0f m", valM)
			}
			doc.AddText(standards.LayerTitleBlock, sx, y+barH+3.0*tScale, 3.8*tScale, vector.AlignCenter, lbl, true)
		}
	}
	doc.AddLine(standards.LayerTitleBlock, x+barW, y+barH, x+barW, y+barH+2.0*tScale)
	doc.AddText(standards.LayerTitleBlock, x+barW, y+barH+3.0*tScale, 3.8*tScale, vector.AlignCenter, fmt.Sprintf("%.0f m", totalM), true)
	doc.AddText(standards.LayerTitleBlock, x+barW+12.0*tScale, y+0.6*tScale, 4.0*tScale, vector.AlignLeft,
		fmt.Sprintf("SCALE %s", formatGAScale(scale)), true)
}

// resolveEffectiveAircraftMassKg returns the summed explicit MassItems mass,
// falling back to the built-up hardware mass report when MassItems is empty
// (e.g. hardware-packaged aircraft built from scratch or MCP).
func resolveEffectiveAircraftMassKg(m *model.AircraftModel, hw *hardware.HardwareLayout) float64 {
	if m == nil {
		return 0
	}
	totalMass := 0.0
	for _, mi := range m.MassItems {
		if isFinite(mi.MassKg) && mi.MassKg > 0 {
			totalMass += mi.MassKg
		}
	}
	if totalMass <= 0 && hw != nil && len(hw.Items) > 0 {
		rep := hardware.ComputeBuiltUpMass(m, hw, "")
		if isFinite(rep.TotalMassKg) && rep.TotalMassKg > 0 {
			totalMass = rep.TotalMassKg
		}
	}
	return totalMass
}

func drawGASpecTable(doc *vector.SheetDocument, m *model.AircraftModel, lengthM, spanM, heightM, massKg, x, y, w, h, tScale float64) {
	doc.AddRect(standards.LayerTitleBlock, x, y, w, h)
	powerplant := "UNPOWERED / GLIDER"
	if len(m.Propulsion) > 0 {
		pr := m.Propulsion[0]
		cnt := pr.Count
		if cnt <= 0 {
			cnt = 1
		}
		powerplant = fmt.Sprintf("%dx %s (%.1f kN)", cnt, strings.ToUpper(nonEmpty(pr.Name, pr.Type)), pr.MaxThrustN/1000.0)
	}
	rows := [][2]string{
		{"AIRCRAFT", strings.ToUpper(nonEmpty(m.Meta.Name, m.Meta.ID))},
		{"WINGSPAN / LENGTH", fmt.Sprintf("%.2f m (%.0f mm)  /  %.2f m (%.0f mm)", spanM, spanM*1000.0, lengthM, lengthM*1000.0)},
		{"HEIGHT / WING AREA", fmt.Sprintf("%.2f m (%.0f mm)  /  S_REF %.2f m2", heightM, heightM*1000.0, m.Ref.SRef)},
		{"MASS / CG DATUM", fmt.Sprintf("%.0f kg  /  FS %.0f mm  MAC %.3f m", massKg, m.Ref.MRCCAD.X*1000.0, m.Ref.CRef)},
		{"POWERPLANT", truncateASCII(powerplant, 40)},
		{"MFG / TOLERANCES", "ISO 2768-mK | ASME Y14.5-2018 | FINISH Ra 1.6 UM"},
	}
	headerH := 8.5 * tScale
	doc.AddLine(standards.LayerTitleBlock, x, y+h-headerH, x+w, y+h-headerH)
	doc.AddText(standards.LayerTitleBlock, x+3.0*tScale, y+h-headerH+2.4*tScale, 3.8*tScale, vector.AlignLeft, "PRINCIPAL SPECIFICATIONS & MANUFACTURING NOTES", true)
	colDiv := x + w*0.33
	doc.AddLine(standards.LayerTitleBlock, colDiv, y, colDiv, y+h-headerH)

	rowH := (h - headerH) / float64(len(rows))
	valAvailW := (x + w) - (colDiv + 4.5*tScale)
	for i, r := range rows {
		ry := y + h - headerH - float64(i+1)*rowH
		if i < len(rows)-1 {
			doc.AddLine(standards.LayerTitleBlock, x, ry, x+w, ry)
		}
		doc.AddText(standards.LayerTitleBlock, x+2.5*tScale, ry+rowH*0.28, 3.2*tScale, vector.AlignLeft, r[0], true)
		vh := 3.2 * tScale
		if float64(len(r[1]))*vh*0.65 > valAvailW {
			vh = math.Max(2.6*tScale, valAvailW/(float64(len(r[1]))*0.65))
		}
		doc.AddText(standards.LayerTitleBlock, colDiv+2.5*tScale, ry+rowH*0.28, vh, vector.AlignLeft, r[1], true)
	}
}

type gaSectionContour struct {
	ptsM      []math3d.Vec2 // world (Y, Z) in meters
	innerPtsM []math3d.Vec2 // optional inward offset wall/duct contour in meters
	closed    bool
	isWing    bool
}

type gaMultiBodySlice struct {
	xM         float64
	contours   []gaSectionContour
	minY, maxY float64
	minZ, maxZ float64
	hasBody    bool
}

// sliceAllBodiesAtStationX slices EVERY FuselageSpec (primary fuselage, bubble canopy,
// flanking engine nacelles, dorsal spines), EVERY NacelleSpec outer/inner duct circle,
// and intersecting wing/canard/V-tail root stubs at the exact axial station xM (meters).
func sliceAllBodiesAtStationX(
	m *model.AircraftModel,
	fusSamples [][]gaFusSample,
	wingSides [][]gaWingSide,
	xM float64,
) gaMultiBodySlice {
	sl := gaMultiBodySlice{
		xM:   xM,
		minY: math.Inf(1), maxY: math.Inf(-1),
		minZ: math.Inf(1), maxZ: math.Inf(-1),
	}
	expandBody := func(pts []math3d.Vec2) {
		for _, p := range pts {
			if !isFinite(p.X) || !isFinite(p.Y) {
				continue
			}
			sl.minY = math.Min(sl.minY, p.X)
			sl.maxY = math.Max(sl.maxY, p.X)
			sl.minZ = math.Min(sl.minZ, p.Y)
			sl.maxZ = math.Max(sl.maxZ, p.Y)
			sl.hasBody = true
		}
	}

	// 1. Every FuselageSpec (main body, canopy dome, side nacelle fuselages, etc.).
	for fi, f := range m.Geometry.Fuselages {
		if fi >= len(fusSamples) {
			continue
		}
		pts, closed, ok := interpGAFuselageContourAtX(f, fusSamples[fi], xM)
		if !ok || len(pts) < 3 {
			continue
		}
		expandBody(pts)
		var inner []math3d.Vec2
		if closed && !f.IsCanopy() {
			inner = offsetContourInward(pts, 0.88)
		}
		sl.contours = append(sl.contours, gaSectionContour{
			ptsM:      pts,
			innerPtsM: inner,
			closed:    closed,
		})
	}

	// 2. Every NacelleSpec whose axial span intersects xM.
	for _, nac := range m.Geometry.Nacelles {
		x0 := finiteOr(nac.OriginCAD.X, 0)
		l := math.Max(0.2, finiteOr(nac.Length, 1.0))
		if xM < x0-1e-4 || xM > x0+l+1e-4 {
			continue
		}
		u := clampFloat((xM-x0)/l, 0, 1)
		ri := 0.5 * math.Max(0.1, finiteOr(nac.InletDia, 0.5))
		rm := 0.5 * math.Max(finiteOr(nac.MaxDia, 0.5), math.Max(finiteOr(nac.InletDia, 0.4), finiteOr(nac.ExitDia, 0.4)))
		re := 0.5 * math.Max(0.1, finiteOr(nac.ExitDia, 0.45))
		var rOuter float64
		if u <= 0.4 {
			rOuter = lerp(ri, rm, u/0.4)
		} else {
			rOuter = lerp(rm, re, (u-0.4)/0.6)
		}
		rInner := rOuter * 0.82
		zc := finiteOr(nac.OriginCAD.Z, 0)
		ys := []float64{finiteOr(nac.OriginCAD.Y, 0)}
		if nac.Symmetric && math.Abs(ys[0]) > 1e-4 {
			ys = append(ys, -ys[0])
		}
		for _, yc := range ys {
			outer := sampleCircleYZ(yc, zc, rOuter, 36)
			inner := sampleCircleYZ(yc, zc, rInner, 36)
			expandBody(outer)
			sl.contours = append(sl.contours, gaSectionContour{
				ptsM:      outer,
				innerPtsM: inner,
				closed:    true,
			})
		}
	}

	// 3. Intersecting wing / canard / V-tail root stubs clipped cleanly near the body envelope.
	yStubLimit := 1.4
	if sl.hasBody {
		yStubLimit = math.Max(1.0, math.Max(math.Abs(sl.minY), math.Abs(sl.maxY))+0.55)
	}
	for wi := range m.Geometry.Wings {
		if wi >= len(wingSides) {
			continue
		}
		for _, sd := range wingSides[wi] {
			for j := 1; j < len(sd.stations); j++ {
				st0, st1 := sd.stations[j-1], sd.stations[j]
				var upper, lower []math3d.Vec2
				const nSub = 24
				for k := 0; k <= nSub; k++ {
					s := float64(k) / float64(nSub)
					le := st0.le.Lerp(st1.le, s)
					te := st0.te.Lerp(st1.te, s)
					dx := te.X - le.X
					if math.Abs(dx) < 1e-5 {
						continue
					}
					xc := (xM - le.X) / dx
					if xc < 0.0 || xc > 1.0 {
						continue
					}
					pt := le.Lerp(te, xc)
					if math.Abs(pt.Y) > yStubLimit {
						continue
					}
					chord := lerp(st0.chord, st1.chord, s)
					tc := lerp(st0.thickRatio, st1.thickRatio, s)
					dih := lerp(st0.dihedral, st1.dihedral, s)
					// NACA 4-digit half-thickness distribution normalized to max 0.5 * tc * chord.
					yt := 5.0 * tc * chord * (0.2969*math.Sqrt(xc) - 0.1260*xc - 0.3516*xc*xc + 0.2843*xc*xc*xc - 0.1015*xc*xc*xc*xc)
					if yt < 0.004 {
						yt = 0.004
					}
					ny := -sd.sign * math.Sin(dih)
					nz := math.Cos(dih)
					upper = append(upper, math3d.Vec2{X: pt.Y + ny*yt, Y: pt.Z + nz*yt})
					lower = append(lower, math3d.Vec2{X: pt.Y - ny*yt, Y: pt.Z - nz*yt})
				}
				if len(upper) >= 2 {
					poly := make([]math3d.Vec2, 0, len(upper)+len(lower))
					poly = append(poly, upper...)
					for k := len(lower) - 1; k >= 0; k-- {
						poly = append(poly, lower[k])
					}
					sl.contours = append(sl.contours, gaSectionContour{
						ptsM:   poly,
						closed: true,
						isWing: true,
					})
				}
			}
		}
	}

	if !sl.hasBody {
		sl.minY, sl.maxY, sl.minZ, sl.maxZ = -0.5, 0.5, -0.5, 0.5
	}
	return sl
}

func interpGAFuselageContourAtX(f model.FuselageSpec, samps []gaFusSample, xM float64) ([]math3d.Vec2, bool, bool) {
	if len(samps) < 2 {
		return nil, false, false
	}
	if xM < samps[0].x-1e-4 || xM > samps[len(samps)-1].x+1e-4 {
		return nil, false, false
	}
	oy := finiteOr(f.OriginCAD.Y, 0)
	for i := 0; i < len(samps)-1; i++ {
		a, b := samps[i], samps[i+1]
		if xM < a.x-1e-5 || xM > b.x+1e-5 {
			continue
		}
		dx := b.x - a.x
		t := 0.0
		if math.Abs(dx) > 1e-6 {
			t = clampFloat((xM-a.x)/dx, 0, 1)
		}
		closed := !(a.open || b.open)
		// Handle degenerate point station at nose or tail tip.
		if len(a.pts) < 3 && len(b.pts) >= 3 {
			if t < 1e-3 {
				return nil, false, false
			}
			out := make([]math3d.Vec2, len(b.pts))
			for k, pb := range b.pts {
				out[k] = math3d.Vec2{X: oy + t*pb.X, Y: lerp(a.zc, b.zc+pb.Y, t)}
			}
			return out, !b.open, true
		}
		if len(b.pts) < 3 && len(a.pts) >= 3 {
			if t > 1.0-1e-3 {
				return nil, false, false
			}
			out := make([]math3d.Vec2, len(a.pts))
			for k, pa := range a.pts {
				out[k] = math3d.Vec2{X: oy + (1.0-t)*pa.X, Y: lerp(a.zc+pa.Y, b.zc, t)}
			}
			return out, !a.open, true
		}
		if len(a.pts) < 3 || len(b.pts) < 3 {
			return nil, false, false
		}
		pa, pb := a.pts, b.pts
		if len(pa) != len(pb) {
			pa = resamplePolyline2D(pa, 48, !a.open)
			pb = resamplePolyline2D(pb, 48, !b.open)
		}
		out := make([]math3d.Vec2, len(pa))
		for k := range pa {
			out[k] = math3d.Vec2{
				X: oy + lerp(pa[k].X, pb[k].X, t),
				Y: lerp(a.zc+pa[k].Y, b.zc+pb[k].Y, t),
			}
		}
		return out, closed, true
	}
	return nil, false, false
}
