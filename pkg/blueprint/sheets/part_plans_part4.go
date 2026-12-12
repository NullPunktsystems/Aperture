package sheets

import (
	"fmt"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/hlr"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/layout"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/standards"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/vector"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"math"
	"sort"
	"strings"
)

func buildISOMechanicalPartSheet(g isoPartGeom) *vector.SheetDocument {
	if len(g.meshTris) > 0 {
		return build3DHLRHardwareSheet(g)
	}
	spec := standards.GetSheetSpec(g.cfg.Format)
	x0, y0, x1, y1 := spec.PrintableRect()
	drawW := x1 - x0
	drawH := y1 - y0
	tScale := clampFloat(spec.WidthMM/841.0, 0.55, 1.35)

	availW := drawW*0.46 - 30.0*tScale
	availH := drawH*0.33 - 26.0*tScale
	viewScale := math.Min(
		selectDensePartScale(g.lengthMM, g.heightMM, availW, availH),
		selectDensePartScale(g.lengthMM, g.widthMM, availW, availH),
	)
	g.tb.ScaleLabel = formatGAScale(viewScale)

	doc := vector.NewSheetDocument(g.sheetID, g.sheetNum, g.cfg.Format, g.tb)
	occ := &layout.OccupancyIndex{}

	lS := g.lengthMM * viewScale
	wS := g.widthMM * viewScale
	hS := g.heightMM * viewScale
	tS := math.Max(2.2*tScale, g.wallThickMM*viewScale*2.5)
	if tS > math.Min(wS, hS)*0.22 {
		tS = math.Min(wS, hS) * 0.22
	}

	// Zone divider between orthographic views (left) and hatched section A-A + specs (right).
	midX := x0 + drawW*0.52
	doc.AddLine(standards.LayerHatch, midX, y0+70.0*tScale, midX, y1-18.0*tScale)

	// 1. SIDE ELEVATION (Top-Left) with cutting plane A-A.
	sideCX := x0 + drawW*0.26
	sideCY := y0 + drawH*0.74
	sx0, sy0 := sideCX-0.5*lS, sideCY-0.5*hS
	doc.AddText(standards.LayerDimGDT, x0+10.0*tScale, y1-14.0*tScale, 5.2*tScale, vector.AlignLeft,
		fmt.Sprintf("ISO 128 PART BLUEPRINT: %s (%s)", g.partTitle, g.category), true)
	sideTitleY := math.Min(y1-22.0*tScale, sy0+hS+21.0*tScale)
	doc.AddText(standards.LayerDimGDT, sx0, sideTitleY, 5.0*tScale, vector.AlignLeft, "SIDE ELEVATION (FS / WL)", true)

	doc.AddLine(standards.LayerCenterline, sx0-8.0*tScale, sideCY, sx0+lS+8.0*tScale, sideCY)
	drawISOPartSilhouette(doc, g.silhouetteKind, sx0, sy0, lS, hS, tS, tScale)

	// Section cut plane A-A vertical line across Side Elevation.
	doc.AddLine(standards.LayerSectionCut, sideCX, sy0-10.0*tScale, sideCX, sy0+hS+10.0*tScale)
	doc.AddArrowhead(standards.LayerSectionCut, sideCX+5.0*tScale, sy0+hS+10.0*tScale, -1, 0, 3.0*tScale, 1.0*tScale)
	doc.AddArrowhead(standards.LayerSectionCut, sideCX+5.0*tScale, sy0-10.0*tScale, -1, 0, 3.0*tScale, 1.0*tScale)
	doc.AddText(standards.LayerSectionCut, sideCX, sy0+hS+12.0*tScale, 4.6*tScale, vector.AlignCenter, "A", true)
	doc.AddText(standards.LayerSectionCut, sideCX, sy0-15.5*tScale, 4.6*tScale, vector.AlignCenter, "A", true)

	// Place length dimension cleanly BELOW Side Elevation with generous clearance below
	// the bottom section arrow A so text never collides.
	lenDimY := sy0 - 30.0*tScale
	drawGALinearDimH(doc, sx0, sx0+lS, sy0-2.0*tScale, lenDimY, 5.0*tScale, fmt.Sprintf("%.1f +/-0.25 mm", g.lengthMM))
	drawGALinearDimV(doc, sx0-12.0*tScale, sy0, sy0+hS, sx0-2.0*tScale, 5.0*tScale, fmt.Sprintf("%.1f +/-0.20", g.heightMM))

	// 2. TOP PLANFORM (Bottom-Left, X-aligned under Side Elevation).
	topCY := y0 + drawH*0.26
	ty0 := topCY - 0.5*wS
	doc.AddText(standards.LayerDimGDT, sx0, topCY+0.5*wS+12.0*tScale, 5.0*tScale, vector.AlignLeft, "TOP PLANFORM (FS / BL)", true)
	doc.AddLine(standards.LayerCenterline, sx0-8.0*tScale, topCY, sx0+lS+8.0*tScale, topCY)
	drawISOPartSilhouette(doc, g.silhouetteKind, sx0, ty0, lS, wS, tS, tScale)
	drawGALinearDimV(doc, sx0-12.0*tScale, ty0, ty0+wS, sx0-2.0*tScale, 5.0*tScale, fmt.Sprintf("%.1f +/-0.20", g.widthMM))

	// 3. SECTION A-A (45-DEGREE CROSS-HATCHED CUT, Top-Right) — full ISO 128 flange bolt-circle cut!
	secCX := midX + (x1-midX)*0.48
	secCY := y0 + drawH*0.66
	secMaxMM := math.Max(g.widthMM, g.heightMM)
	secAvail := math.Min((x1-midX)*0.66, drawH*0.38)
	secScale := (secAvail * 0.76) / math.Max(50.0, secMaxMM)
	swS := g.widthMM * secScale
	shS := g.heightMM * secScale
	stS := math.Max(5.0*tScale, math.Min(swS, shS)*0.18)

	doc.AddText(standards.LayerDimGDT, midX+10.0*tScale, y1-28.0*tScale, 4.6*tScale, vector.AlignLeft, "SECTION A-A (ISO 128-50 MATERIAL HATCH)", true)
	partHatch := hatchPatternForMaterial(g.tb.MaterialSpec)
	partRa := 1.6
	if g.silhouetteKind == "gear" || g.silhouetteKind == "actuator" || strings.Contains(strings.ToUpper(g.tb.DrawingTitle), "HYDRAULIC") {
		partRa = 0.8
	}
	doc.AddSurfaceFinish(midX+148.0*tScale, y1-28.5*tScale, 4.4*tScale, standards.SurfaceFinish{
		RaMicron:      partRa,
		MachiningReqd: true,
	})
	doc.AddLine(standards.LayerCenterline, secCX-0.68*swS, secCY, secCX+0.68*swS, secCY)
	doc.AddLine(standards.LayerCenterline, secCX, secCY-0.68*shS, secCX, secCY+0.68*shS)

	if g.cylindrical {
		rOut := 0.5 * math.Min(swS, shS)
		rIn := math.Max(rOut*0.42, rOut-stS)
		// Build annular ring polygon (outer CCW -> slit -> inner CW) and hatch with material-specific pattern.
		const nSeg = 48
		ring := make([]math3d.Vec2, 0, nSeg*2+2)
		for i := 0; i <= nSeg; i++ {
			a := float64(i) * 2.0 * math.Pi / float64(nSeg)
			ring = append(ring, math3d.Vec2{X: secCX + rOut*math.Cos(a), Y: secCY + rOut*math.Sin(a)})
		}
		for i := nSeg; i >= 0; i-- {
			a := float64(i) * 2.0 * math.Pi / float64(nSeg)
			ring = append(ring, math3d.Vec2{X: secCX + rIn*math.Cos(a), Y: secCY + rIn*math.Sin(a)})
		}
		doc.AddHatchPolygon(standards.LayerHatch, ring, partHatch, 2.6*tScale)
		doc.AddCircle(standards.LayerOMLVisible, secCX, secCY, rOut)
		doc.AddCircle(standards.LayerOMLVisible, secCX, secCY, rIn)

		// PCD pitch-circle-diameter dash-dot ring + 4/8 counterbored mounting bolt holes at 45 deg spacing!
		rBolt := 0.5 * (rOut + rIn)
		doc.AddCircle(standards.LayerCenterline, secCX, secCY, rBolt)
		holeR := math.Max(1.8*tScale, stS*0.21)
		cbR := holeR * 1.48
		for k := 0; k < 4; k++ {
			ang := (float64(k)*90.0 + 45.0) * math.Pi / 180.0
			bx, by := secCX+rBolt*math.Cos(ang), secCY+rBolt*math.Sin(ang)
			doc.AddCircle(standards.LayerOMLVisible, bx, by, holeR)
			doc.AddCircle(standards.LayerIMLVisible, bx, by, cbR)
			// Radial bolt-axis centerline passing through each mounting hole.
			doc.AddLine(standards.LayerCenterline,
				secCX+(rBolt-cbR*1.4)*math.Cos(ang), secCY+(rBolt-cbR*1.4)*math.Sin(ang),
				secCX+(rOut+7.0*tScale)*math.Cos(ang), secCY+(rOut+7.0*tScale)*math.Sin(ang))
		}
		// ISO 45 DEG angular bolt-spacing dimension arcs on the left side (matching 05_iso_part_flange_hatched_section).
		angArcR := rOut + 5.5*tScale
		doc.AddArc(standards.LayerDimGDT, secCX, secCY, angArcR, 0.75*math.Pi, math.Pi)
		doc.AddArc(standards.LayerDimGDT, secCX, secCY, angArcR, math.Pi, 1.25*math.Pi)
		doc.AddText(standards.LayerDimGDT, secCX-angArcR-3.0*tScale, secCY+angArcR*0.36, 3.4*tScale, vector.AlignRight, "45 DEG", true)
		doc.AddText(standards.LayerDimGDT, secCX-angArcR-3.0*tScale, secCY-angArcR*0.44, 3.4*tScale, vector.AlignRight, "45 DEG", true)

		// Internal detail inside bore: AESA TRM grid array for radar, 6-bore Gatling cluster for rotary cannon,
		// or hub/rotor/flameholder for engine!
		if g.silhouetteKind == "radar" {
			step := math.Max(3.5*tScale, rIn*0.28)
			for gx := -rIn + step; gx < rIn-step*0.4; gx += step {
				dy := math.Sqrt(math.Max(0, rIn*rIn-gx*gx))
				doc.AddLine(standards.LayerIMLVisible, secCX+gx, secCY-dy*0.92, secCX+gx, secCY+dy*0.92)
				doc.AddLine(standards.LayerIMLVisible, secCX-dy*0.92, secCY+gx, secCX+dy*0.92, secCY+gx)
			}
		} else if g.silhouetteKind == "gun" {
			// 6-bore Gatling rotary barrel cluster cross-section with central rotor shaft & pitch circle.
			rRotor := rIn * 0.24
			rCluster := rIn * 0.62
			rBarrelOut := math.Max(2.4*tScale, rIn*0.21)
			rBarrelBore := rBarrelOut * 0.56
			doc.AddCircle(standards.LayerOMLVisible, secCX, secCY, rRotor)
			doc.AddCircle(standards.LayerIMLVisible, secCX, secCY, rRotor*0.48)
			doc.AddCircle(standards.LayerCenterline, secCX, secCY, rCluster)
			for k := 0; k < 6; k++ {
				ang := float64(k) * math.Pi / 3.0
				bx := secCX + rCluster*math.Cos(ang)
				by := secCY + rCluster*math.Sin(ang)
				doc.AddCircle(standards.LayerOMLVisible, bx, by, rBarrelOut)
				doc.AddCircle(standards.LayerIMLVisible, bx, by, rBarrelBore)
				doc.AddLine(standards.LayerIMLVisible,
					secCX+rRotor*math.Cos(ang), secCY+rRotor*math.Sin(ang),
					secCX+(rCluster-rBarrelOut)*math.Cos(ang), secCY+(rCluster-rBarrelOut)*math.Sin(ang))
			}
		} else {
			rHub := rIn * 0.34
			doc.AddCircle(standards.LayerIMLVisible, secCX, secCY, rHub)
			doc.AddCircle(standards.LayerIMLVisible, secCX, secCY, rIn*0.68)
			// Keyway notch at top of inner hub bore + 8 radial stator/rotor vanes.
			kwW := math.Max(1.8*tScale, rHub*0.32)
			doc.AddRect(standards.LayerIMLVisible, secCX-0.5*kwW, secCY+rHub*0.85, kwW, kwW*0.75)
			for k := 0; k < 8; k++ {
				ang := float64(k) * math.Pi / 4.0
				doc.AddLine(standards.LayerIMLVisible,
					secCX+rHub*math.Cos(ang), secCY+rHub*math.Sin(ang),
					secCX+rIn*math.Cos(ang), secCY+rIn*math.Sin(ang))
			}
		}

		pcdMM := g.inletDiaMM - g.wallThickMM
		idMM := math.Max(10.0, g.inletDiaMM-2.0*g.wallThickMM)
		drawGALeaderCallout(doc, occ, math3d.Vec2{X: secCX + rOut*0.707, Y: secCY + rOut*0.707},
			math3d.Vec2{X: secCX + rOut + 10.0*tScale, Y: secCY + rOut*0.88}, 3.6*tScale,
			fmt.Sprintf("OD %.1f / ID %.1f mm", g.inletDiaMM, idMM))
		secNote := fmt.Sprintf("4x M10 MOUNT HOLES / PCD %.0f mm", pcdMM)
		if g.silhouetteKind == "gun" {
			secNote = fmt.Sprintf("6-BORE GATLING CLUSTER / PCD %.0f mm", pcdMM*0.62)
		}
		drawGALeaderCallout(doc, occ, math3d.Vec2{X: secCX + rBolt*0.707, Y: secCY - rBolt*0.707},
			math3d.Vec2{X: secCX + rOut + 10.0*tScale, Y: secCY - rOut*0.78}, 3.4*tScale,
			secNote)
	} else {
		rx0, ry0 := secCX-0.5*swS, secCY-0.5*shS
		// Hatch the 4 structural walls with the part's ISO 128-50 material pattern (leaving interior cavity unhatched).
		doc.AddHatchRect(standards.LayerHatch, rx0, ry0, swS, stS, partHatch, 2.6*tScale)
		doc.AddHatchRect(standards.LayerHatch, rx0, ry0+shS-stS, swS, stS, partHatch, 2.6*tScale)
		doc.AddHatchRect(standards.LayerHatch, rx0, ry0+stS, stS, shS-2*stS, partHatch, 2.6*tScale)
		doc.AddHatchRect(standards.LayerHatch, rx0+swS-stS, ry0+stS, stS, shS-2*stS, partHatch, 2.6*tScale)
		doc.AddRect(standards.LayerOMLVisible, rx0, ry0, swS, shS)
		doc.AddRect(standards.LayerOMLVisible, rx0+stS, ry0+stS, swS-2*stS, shS-2*stS)
		// Internal structural stiffening web & 4 corner mounting bolt holes.
		doc.AddLine(standards.LayerIMLVisible, secCX, ry0+stS, secCX, ry0+shS-stS)
		for _, sx := range []float64{rx0 + 0.5*stS, rx0 + swS - 0.5*stS} {
			for _, sy := range []float64{ry0 + 0.5*stS, ry0 + shS - 0.5*stS} {
				doc.AddCircle(standards.LayerIMLVisible, sx, sy, math.Max(1.3*tScale, stS*0.24))
			}
		}
		drawGALeaderCallout(doc, occ, math3d.Vec2{X: rx0 + swS, Y: ry0 + shS - stS*0.5},
			math3d.Vec2{X: rx0 + swS + 10.0*tScale, Y: ry0 + shS + 4.0*tScale}, 3.6*tScale,
			fmt.Sprintf("WALL T = %.2f +/-0.10 mm", g.wallThickMM))
	}

	// 4. PART MANUFACTURING & TOLERANCE SCHEDULE (Bottom-Right above Title Block).
	tblX := midX + 10.0*tScale
	tblY := y0 + 72.0*tScale
	tblW := (x1 - 6.0*tScale) - tblX
	tblH := math.Max(58.0*tScale, float64(len(g.specs)+1)*10.5*tScale)
	doc.AddRect(standards.LayerTitleBlock, tblX, tblY, tblW, tblH)
	hdrH := 9.5 * tScale
	doc.AddLine(standards.LayerTitleBlock, tblX, tblY+tblH-hdrH, tblX+tblW, tblY+tblH-hdrH)
	doc.AddText(standards.LayerTitleBlock, tblX+3.0*tScale, tblY+tblH-hdrH+2.6*tScale, 4.0*tScale, vector.AlignLeft, "PART SPECIFICATIONS & ISO 2768-mK TOLERANCES", true)
	colDiv := tblX + tblW*0.38
	doc.AddLine(standards.LayerTitleBlock, colDiv, tblY, colDiv, tblY+tblH-hdrH)
	rowH := (tblH - hdrH) / float64(len(g.specs))
	for i, sp := range g.specs {
		ry := tblY + tblH - hdrH - float64(i+1)*rowH
		if i < len(g.specs)-1 {
			doc.AddLine(standards.LayerTitleBlock, tblX, ry, tblX+tblW, ry)
		}
		doc.AddText(standards.LayerTitleBlock, tblX+2.5*tScale, ry+rowH*0.28, 3.3*tScale, vector.AlignLeft, sp[0], true)
		doc.AddText(standards.LayerTitleBlock, colDiv+2.5*tScale, ry+rowH*0.28, 3.3*tScale, vector.AlignLeft, sp[1], true)
	}

	return doc
}

func extractHardwareMeshForBlueprint(it hardware.HardwareItem) ([]hlr.Tri3D, []submeshRoleCentroid, math3d.Vec3, math3d.Vec3) {
	localItem := it
	localItem.PositionCAD = math3d.Vec3{}
	localItem.RotationDeg = math3d.Vec3{}
	localItem.Symmetric = false

	parts := scene.BuildHardwareParts(&hardware.HardwareLayout{Items: []hardware.HardwareItem{localItem}}, nil)
	if len(parts) == 0 {
		return nil, nil, math3d.Vec3{}, math3d.Vec3{}
	}

	totalTris := 0
	for _, p := range parts {
		if p.Mesh == nil || p.Role == "hw_exhaust_plume" {
			continue
		}
		totalTris += p.Mesh.TriangleCount()
	}
	if totalTris == 0 {
		return nil, nil, math3d.Vec3{}, math3d.Vec3{}
	}

	tris := make([]hlr.Tri3D, 0, totalTris)
	meshMin := math3d.Vec3{X: math.Inf(1), Y: math.Inf(1), Z: math.Inf(1)}
	meshMax := math3d.Vec3{X: math.Inf(-1), Y: math.Inf(-1), Z: math.Inf(-1)}

	type roleAccum struct {
		role     string
		sum      math3d.Vec3
		bMin     math3d.Vec3
		bMax     math3d.Vec3
		triCount int
	}
	byRole := make(map[string]*roleAccum, len(parts))
	roleOrder := make([]string, 0, len(parts))

	expand := func(bMin, bMax *math3d.Vec3, p math3d.Vec3) {
		if p.X < bMin.X {
			bMin.X = p.X
		}
		if p.Y < bMin.Y {
			bMin.Y = p.Y
		}
		if p.Z < bMin.Z {
			bMin.Z = p.Z
		}
		if p.X > bMax.X {
			bMax.X = p.X
		}
		if p.Y > bMax.Y {
			bMax.Y = p.Y
		}
		if p.Z > bMax.Z {
			bMax.Z = p.Z
		}
	}

	for _, p := range parts {
		if p.Mesh == nil || p.Mesh.TriangleCount() == 0 || p.Role == "hw_exhaust_plume" {
			continue
		}
		role := strings.ToLower(strings.TrimSpace(p.Role))
		if role == "" {
			role = "hw_assembly"
		}
		acc, ok := byRole[role]
		if !ok {
			acc = &roleAccum{
				role: role,
				bMin: math3d.Vec3{X: math.Inf(1), Y: math.Inf(1), Z: math.Inf(1)},
				bMax: math3d.Vec3{X: math.Inf(-1), Y: math.Inf(-1), Z: math.Inf(-1)},
			}
			byRole[role] = acc
			roleOrder = append(roleOrder, role)
		}

		pos := p.Mesh.Positions
		idx := p.Mesh.Indices
		for i := 0; i+2 < len(idx); i += 3 {
			i0, i1, i2 := int(idx[i])*3, int(idx[i+1])*3, int(idx[i+2])*3
			if i0 < 0 || i1 < 0 || i2 < 0 || i0+2 >= len(pos) || i1+2 >= len(pos) || i2+2 >= len(pos) {
				continue
			}
			a := math3d.Vec3{X: float64(pos[i0]), Y: float64(pos[i0+1]), Z: float64(pos[i0+2])}
			b := math3d.Vec3{X: float64(pos[i1]), Y: float64(pos[i1+1]), Z: float64(pos[i1+2])}
			c := math3d.Vec3{X: float64(pos[i2]), Y: float64(pos[i2+1]), Z: float64(pos[i2+2])}
			if !isFinite(a.X) || !isFinite(a.Y) || !isFinite(a.Z) ||
				!isFinite(b.X) || !isFinite(b.Y) || !isFinite(b.Z) ||
				!isFinite(c.X) || !isFinite(c.Y) || !isFinite(c.Z) {
				continue
			}
			tris = append(tris, hlr.Tri3D{A: a, B: b, C: c})
			expand(&meshMin, &meshMax, a)
			expand(&meshMin, &meshMax, b)
			expand(&meshMin, &meshMax, c)
			expand(&acc.bMin, &acc.bMax, a)
			expand(&acc.bMin, &acc.bMax, b)
			expand(&acc.bMin, &acc.bMax, c)
			triC := a.Add(b).Add(c).Scale(1.0 / 3.0)
			acc.sum = acc.sum.Add(triC)
			acc.triCount++
		}
	}

	if len(tris) == 0 {
		return nil, nil, math3d.Vec3{}, math3d.Vec3{}
	}

	roles := make([]submeshRoleCentroid, 0, len(roleOrder))
	for _, r := range roleOrder {
		acc := byRole[r]
		if acc.triCount == 0 {
			continue
		}
		roles = append(roles, submeshRoleCentroid{
			role:     r,
			label:    hardwareRoleCalloutLabel(r),
			centroid: acc.sum.Scale(1.0 / float64(acc.triCount)),
			bboxMin:  acc.bMin,
			bboxMax:  acc.bMax,
			triCount: acc.triCount,
		})
	}
	sort.Slice(roles, func(i, j int) bool {
		if roles[i].triCount != roles[j].triCount {
			return roles[i].triCount > roles[j].triCount
		}
		return roles[i].role < roles[j].role
	})
	return tris, roles, meshMin, meshMax
}

func hardwareRoleCalloutLabel(role string) string {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "hw_gear_strut":
		return "OLEO SHOCK STRUT"
	case "hw_gear_tire":
		return "GROOVED RUBBER TIRE"
	case "hw_gear_hub":
		return "MULTI-SPOKE ALLOY HUB"
	case "hw_gear_brace":
		return "DRAG BRACE / SCISSOR"
	case "hw_speedbrake_panel":
		return "RIBBED COMPOSITE PANEL"
	case "hw_speedbrake_strut":
		return "HYDRAULIC ACTUATOR"
	case "hw_tailhook_beam":
		return "FORGED ARRESTING BEAM"
	case "hw_tailhook_shoe":
		return "ARRESTING HOOK SHOE"
	case "hw_probe_boom":
		return "ARTICULATED BOOM"
	case "hw_probe_drogue":
		return "STANAG MA-2 NOZZLE"
	case "hw_engine_fan":
		return "22-BLADE TITANIUM FAN"
	case "hw_engine_core", "hw_engine":
		return "COMPRESSOR CORE CASE"
	case "hw_engine_cowl":
		return "AERODYNAMIC FAN COWL"
	case "hw_engine_hot":
		return "AFTERBURNER DUCT LINER"
	case "hw_engine_nozzle":
		return "18-PETAL C-D NOZZLE"
	case "hw_engine_flameholder":
		return "CORRUGATED FLAME LINER"
	case "hw_engine_gearbox":
		return "ACCESSORY GEARBOX"
	case "hw_engine_pipes", "hw_fuel_pipe":
		return "FUEL / BLEED MANIFOLD"
	case "hw_engine_prop":
		return "COMPOSITE PROP BLADES"
	case "hw_engine_spinner":
		return "NOSE SPINNER CONE"
	case "hw_inlet_duct":
		return "CARET / S-DUCT DIFFUSER"
	case "hw_intake_lip":
		return "SUPERSONIC INTAKE LIP"
	case "hw_exhaust_shroud":
		return "EXHAUST SHROUD NOZZLE"
	case "hw_cockpit_tub":
		return "ARMORED COCKPIT TUB"
	case "hw_cockpit_seat":
		return "ACES II EJECTION SEAT"
	case "hw_cockpit_harness":
		return "5-PT RESTRAINT HARNESS"
	case "hw_cockpit_handle":
		return "EJECTION FIRING HANDLE"
	case "hw_cockpit_hud":
		return "HOLOGRAPHIC HUD"
	case "hw_radar_face":
		return "AESA T/R MODULE ARRAY"
	case "hw_radar_feed":
		return "WAVEGUIDE FEED NETWORK"
	case "hw_radar_gimbal":
		return "DUAL-AXIS GIMBAL MOUNT"
	case "hw_eots_prism":
		return "SAPPHIRE EOTS PRISM"
	case "hw_eots_lens":
		return "FLIR / LASER OPTICS"
	case "hw_eots_housing":
		return "LOW-RCS TURRET HOUSING"
	case "hw_weapon_body":
		return "AIRFRAME / WARHEAD"
	case "hw_weapon_fins":
		return "CONTROL / TAIL FINS"
	case "hw_weapon_nozzle":
		return "ROCKET MOTOR NOZZLE"
	case "hw_weapon_rail":
		return "LAU-128 LAUNCH RAIL"
	case "hw_gun_barrels":
		return "6-BARREL M61A2 CLUSTER"
	case "hw_gun_breech":
		return "ROTARY BREECH RECEIVER"
	case "hw_gun_drum":
		return "511-RD LINKLESS DRUM"
	case "hw_fuel_cell":
		return "SELF-SEALING FUEL CELL"
	case "hw_fuel_pump":
		return "BOOST / TRANSFER PUMP"
	case "hw_actuator_body", "hw_actuator_rod":
		return "EHA SERVO HOUSING"
	case "hw_actuator_piston":
		return "CHROME ACTUATOR ROD"
	case "hw_avionics_rack":
		return "ARINC 404A LRU RACK"
	case "hw_avionics_fins":
		return "COOLING HEAT-SINK FINS"
	default:
		clean := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(role)), "hw_")
		clean = strings.ReplaceAll(clean, "_", " ")
		clean = strings.ToUpper(strings.TrimSpace(clean))
		if clean == "" {
			return "STRUCTURAL HOUSING"
		}
		if len(clean) > 22 {
			clean = clean[:22]
		}
		return clean
	}
}

func build3DHLRHardwareSheet(g isoPartGeom) *vector.SheetDocument {
	spec := standards.GetSheetSpec(g.cfg.Format)
	x0, y0, x1, y1 := spec.PrintableRect()
	drawW := x1 - x0
	drawH := y1 - y0
	tScale := clampFloat(spec.WidthMM/841.0, 0.55, 1.35)

	meshDXMM := math.Max(20.0, (g.meshMax.X-g.meshMin.X)*1000.0)
	meshDYMM := math.Max(20.0, (g.meshMax.Y-g.meshMin.Y)*1000.0)
	meshDZMM := math.Max(20.0, (g.meshMax.Z-g.meshMin.Z)*1000.0)

	// Sheet zone geometry on ISO A1 (801 x 564 mm printable area).
	rightDivX := x0 + drawW*0.60
	orthoMidY := y0 + drawH*0.48
	isoSecDivY := y0 + drawH*0.60

	// 1. Orthographic view boxes (Side Upper-Left, Top Lower-Left, Front Upper-Middle).
	sideBoxX0 := x0 + 28.0*tScale
	sideBoxX1 := x0 + drawW*0.38
	sideBoxY0 := orthoMidY + 34.0*tScale
	sideBoxY1 := y1 - 36.0*tScale
	sideAvailW := math.Max(60.0*tScale, (sideBoxX1-sideBoxX0)-26.0*tScale)
	sideAvailH := math.Max(50.0*tScale, (sideBoxY1-sideBoxY0)-22.0*tScale)

	topBoxY0 := y0 + 24.0*tScale
	topBoxY1 := orthoMidY - 24.0*tScale
	topAvailH := math.Max(50.0*tScale, (topBoxY1-topBoxY0)-22.0*tScale)

	frontBoxX0 := x0 + drawW*0.415
	frontBoxX1 := rightDivX - 14.0*tScale
	frontAvailW := math.Max(45.0*tScale, (frontBoxX1-frontBoxX0)-20.0*tScale)

	// Shared orthographic scale across Side, Top, and Front so projections align 1:1.
	sSide := selectDensePartScale(meshDXMM, meshDZMM, sideAvailW, sideAvailH)
	sTop := selectDensePartScale(meshDXMM, meshDYMM, sideAvailW, topAvailH)
	sFront := selectDensePartScale(meshDYMM, meshDZMM, frontAvailW, sideAvailH)
	orthoScale := math.Min(sSide, math.Min(sTop, sFront))
	mmPerM := 1000.0 * orthoScale
	g.tb.ScaleLabel = formatGAScale(orthoScale)

	doc := vector.NewSheetDocument(g.sheetID, g.sheetNum, g.cfg.Format, g.tb)
	occ := &layout.OccupancyIndex{}

	// Subtle drafting zone dividers.
	doc.AddLine(standards.LayerHatch, rightDivX, y0+12.0*tScale, rightDivX, y1-18.0*tScale)
	doc.AddLine(standards.LayerHatch, x0+4.0*tScale, orthoMidY, rightDivX, orthoMidY)
	doc.AddLine(standards.LayerHatch, rightDivX, isoSecDivY, x1-4.0*tScale, isoSecDivY)

	// Top sheet header (kept clear of top-right Revision Block at X >= x1 - 110).
	headerText := fmt.Sprintf("ISO 128 3D-CAD PART BLUEPRINT: %s (%s)", g.partTitle, g.category)
	if len(headerText) > 96 {
		headerText = headerText[:96]
	}
	doc.AddText(standards.LayerDimGDT, x0+8.0*tScale, y1-11.0*tScale, 4.4*tScale, vector.AlignLeft, headerText, true)

	// Project the 3 orthographic views via spatial-grid HLR, reusing welded
	// edge topology and CSR grid scratch buffers across all 4 views on this sheet.
	meshProj := hlr.NewMeshProjector(g.meshTris)
	orthoOpts := hlr.MeshHLROptions{
		CreaseDeg:     30.0,
		IncludeHidden: true,
		SubSamples:    4,
		MinPaperMM:    0.35,
		PaperScale:    mmPerM,
	}
	sideSegs := meshProj.Project(hlr.StandardCamera(hlr.ViewSide), orthoOpts)
	topSegs := meshProj.Project(hlr.StandardCamera(hlr.ViewTop), orthoOpts)
	frontSegs := meshProj.Project(hlr.StandardCamera(hlr.ViewFront), orthoOpts)

	bbSide := hlr.BBoxOfSegments(sideSegs)
	bbTop := hlr.BBoxOfSegments(topSegs)
	bbFront := hlr.BBoxOfSegments(frontSegs)

	// Choose an informative X-station for Section A-A slicing.
	cutX, sliceLoops := chooseBestSectionCutX(g.meshTris, g.meshMin.X, g.meshMax.X)

	// --- VIEW 1: SIDE ELEVATION (UPPER-LEFT) ---
	sideCX := 0.5 * (sideBoxX0 + sideBoxX1)
	sideCY := 0.5 * (sideBoxY0 + sideBoxY1)
	sideOrigin := math3d.Vec2{
		X: sideCX - 0.5*(bbSide.MinX+bbSide.MaxX)*mmPerM,
		Y: sideCY - 0.5*(bbSide.MinY+bbSide.MaxY)*mmPerM,
	}
	hlr.RenderSegmentsToSheet(doc, sideSegs, sideOrigin, orthoScale)

	sx0 := sideOrigin.X + bbSide.MinX*mmPerM
	sx1 := sideOrigin.X + bbSide.MaxX*mmPerM
	sy0 := sideOrigin.Y + bbSide.MinY*mmPerM
	sy1 := sideOrigin.Y + bbSide.MaxY*mmPerM
	sideMidY := 0.5 * (sy0 + sy1)

	doc.AddLine(standards.LayerCenterline, sx0-7.0*tScale, sideMidY, sx1+7.0*tScale, sideMidY)

	// Cutting plane A-A vertical line with 90-degree elbow tails & 3:1 ISO arrows at cutX.
	cutPaperX := clampFloat(sideOrigin.X+cutX*mmPerM, sx0+4.0*tScale, sx1-4.0*tScale)
	drawPartCuttingPlaneV(doc, cutPaperX, sy0-8.0*tScale, sy1+8.0*tScale, -1.0, "A", tScale)

	// Shop-floor ASME Y14.5 Datum A (bottom/mounting plane) & Datum B (primary axis centerline).
	drawPartDatumFlag(doc, sx0+0.18*(sx1-sx0), sy0, 0, -1, "A", tScale)
	drawPartDatumFlag(doc, sx1+7.0*tScale, sideMidY, 1, 0, "B", tScale)

	// Compact GD&T Feature Control Frame on Side Elevation OML profile.
	drawPartGDTFrame(doc, sx0, sy1+6.0*tScale, 6.2*tScale, "PROF", "0.25", []string{"A", "B"}, tScale)

	// Dimensions locked directly to Side Elevation BBoxOfSegments (ZERO floating empty bars).
	sideLenMM := math.Max(1.0, (bbSide.MaxX-bbSide.MinX)*1000.0)
	sideHgtMM := math.Max(1.0, (bbSide.MaxY-bbSide.MinY)*1000.0)
	drawGALinearDimH(doc, sx0, sx1, sy0-1.5*tScale, sy0-22.0*tScale, 3.8*tScale, fmt.Sprintf("L = %.1f +/-0.25 mm", sideLenMM))
	drawGALinearDimV(doc, sx0-10.0*tScale, sy0, sy1, sx0-1.5*tScale, 3.8*tScale, fmt.Sprintf("H = %.1f +/-0.20", sideHgtMM))

	occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT,
		math3d.Vec2{X: x0 + 8.0*tScale, Y: y1 - 22.0*tScale},
		4.0*tScale, vector.AlignLeft,
		fmt.Sprintf("SIDE ELEVATION - FS / WL (SCALE %s)", g.tb.ScaleLabel))

	// Authentic mechanism overlays (landing gear, dorsal speedbrake, tailhook, refueling probe).
	drawMechanismOverlays(doc, occ, g, sideOrigin, orthoScale, sx0, sy0, sx1, sy1, tScale)

	// --- VIEW 2: TOP PLANFORM (LOWER-LEFT, X-ALIGNED WITH SIDE ELEVATION) ---
	topCY := 0.5 * (topBoxY0 + topBoxY1)
	topOrigin := math3d.Vec2{
		X: sideOrigin.X, // Exact horizontal projection alignment with Side Elevation!
		Y: topCY - 0.5*(bbTop.MinY+bbTop.MaxY)*mmPerM,
	}
	hlr.RenderSegmentsToSheet(doc, topSegs, topOrigin, orthoScale)

	tx0 := topOrigin.X + bbTop.MinX*mmPerM
	tx1 := topOrigin.X + bbTop.MaxX*mmPerM
	ty0 := topOrigin.Y + bbTop.MinY*mmPerM
	ty1 := topOrigin.Y + bbTop.MaxY*mmPerM
	topMidY := 0.5 * (ty0 + ty1)
	doc.AddLine(standards.LayerCenterline, tx0-7.0*tScale, topMidY, tx1+7.0*tScale, topMidY)

	topWidMM := math.Max(1.0, (bbTop.MaxY-bbTop.MinY)*1000.0)
	drawGALinearDimV(doc, tx0-10.0*tScale, ty0, ty1, tx0-1.5*tScale, 3.8*tScale, fmt.Sprintf("W = %.1f +/-0.20", topWidMM))
	occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT,
		math3d.Vec2{X: x0 + 8.0*tScale, Y: orthoMidY - 10.0*tScale},
		4.0*tScale, vector.AlignLeft,
		"TOP PLANFORM - FS / BL")

	// --- VIEW 3: FRONT / END VIEW (UPPER-MIDDLE, Y-ALIGNED WITH SIDE ELEVATION) ---
	frontCX := 0.5 * (frontBoxX0 + frontBoxX1)
	frontOrigin := math3d.Vec2{
		X: frontCX - 0.5*(bbFront.MinX+bbFront.MaxX)*mmPerM,
		Y: sideOrigin.Y, // Exact vertical projection alignment with Side Elevation!
	}
	hlr.RenderSegmentsToSheet(doc, frontSegs, frontOrigin, orthoScale)

	fx0 := frontOrigin.X + bbFront.MinX*mmPerM
	fx1 := frontOrigin.X + bbFront.MaxX*mmPerM
	fy0 := frontOrigin.Y + bbFront.MinY*mmPerM
	fy1 := frontOrigin.Y + bbFront.MaxY*mmPerM
	fMidX := 0.5 * (fx0 + fx1)
	fMidY := 0.5 * (fy0 + fy1)
	doc.AddLine(standards.LayerCenterline, fx0-6.0*tScale, fMidY, fx1+6.0*tScale, fMidY)
	doc.AddLine(standards.LayerCenterline, fMidX, fy0-6.0*tScale, fMidX, fy1+6.0*tScale)

	frontWidMM := math.Max(1.0, (bbFront.MaxX-bbFront.MinX)*1000.0)
	drawGALinearDimH(doc, fx0, fx1, fy0-1.5*tScale, fy0-16.0*tScale, 3.6*tScale, fmt.Sprintf("W = %.1f mm", frontWidMM))
	occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT,
		math3d.Vec2{X: frontBoxX0, Y: y1 - 22.0*tScale},
		4.0*tScale, vector.AlignLeft,
		"FRONT / END VIEW - BL / WL")

	// --- LOWER-MIDDLE: MANUFACTURING & GD&T GENERAL NOTES ---
	drawHardwareGeneralNotesBox(doc, frontBoxX0, y0+18.0*tScale, (rightDivX-8.0*tScale)-frontBoxX0, orthoMidY-y0-32.0*tScale, g, tScale)

	// --- VIEW 4: ISOMETRIC VIEW - 3D CAD (UPPER-RIGHT) + COLLISION-FREE CALLOUTS ---
	isoCam := hlr.StandardCamera(hlr.ViewIso)
	isoZoneX0 := rightDivX + 8.0*tScale
	isoZoneX1 := x1 - 6.0*tScale
	isoZoneY0 := isoSecDivY + 6.0*tScale
	isoZoneY1 := y1 - 24.0*tScale

	// Compute isometric extents to pick a crisp scale leaving side margins for callouts.
	isoRawMinU, isoRawMaxU := math.Inf(1), math.Inf(-1)
	isoRawMinV, isoRawMaxV := math.Inf(1), math.Inf(-1)
	for _, tr := range g.meshTris {
		for _, p := range [3]math3d.Vec3{tr.A, tr.B, tr.C} {
			q, _ := isoCam.Project(p)
			if q.X < isoRawMinU {
				isoRawMinU = q.X
			}
			if q.X > isoRawMaxU {
				isoRawMaxU = q.X
			}
			if q.Y < isoRawMinV {
				isoRawMinV = q.Y
			}
			if q.Y > isoRawMaxV {
				isoRawMaxV = q.Y
			}
		}
	}
	isoSpanU := math.Max(0.02, isoRawMaxU-isoRawMinU) * 1000.0
	isoSpanV := math.Max(0.02, isoRawMaxV-isoRawMinV) * 1000.0
	isoAvailW := math.Max(65.0*tScale, (isoZoneX1-isoZoneX0)*0.44)
	isoAvailH := math.Max(65.0*tScale, (isoZoneY1-isoZoneY0)*0.72)
	isoScale := math.Min(isoAvailW/isoSpanU, isoAvailH/isoSpanV)
	isoMMPerM := 1000.0 * isoScale

	isoSegs := meshProj.Project(isoCam, hlr.MeshHLROptions{
		CreaseDeg:     30.0,
		IncludeHidden: false, // ISO 128: visible edges only on pictorial 3D view!
		SubSamples:    4,
		MinPaperMM:    0.35,
		PaperScale:    isoMMPerM,
	})
	bbIso := hlr.BBoxOfSegments(isoSegs)
	isoCX := 0.5 * (isoZoneX0 + isoZoneX1)
	isoCY := 0.5*(isoZoneY0+isoZoneY1) - 4.0*tScale
	isoOrigin := math3d.Vec2{
		X: isoCX - 0.5*(bbIso.MinX+bbIso.MaxX)*isoMMPerM,
		Y: isoCY - 0.5*(bbIso.MinY+bbIso.MaxY)*isoMMPerM,
	}
	hlr.RenderSegmentsToSheet(doc, isoSegs, isoOrigin, isoScale)

	occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT,
		math3d.Vec2{X: isoZoneX0, Y: y1 - 22.0*tScale},
		4.0*tScale, vector.AlignLeft,
		"ISOMETRIC VIEW - 3D CAD")

	placeIsoRoleCallouts(doc, occ, g.roleCentroids, isoCam, isoOrigin, isoMMPerM, bbIso, isoZoneX0, isoZoneX1, isoZoneY0, isoZoneY1-6.0*tScale, tScale)

	// --- VIEW 5: SECTION A-A (MIDDLE-RIGHT, REAL 3D PLANAR SLICE + 45 DEG HATCH) ---
	secZoneX0 := rightDivX + 8.0*tScale
	secZoneX1 := x1 - 6.0*tScale
	secZoneY0 := y0 + 148.0*tScale
	secZoneY1 := isoSecDivY - 4.0*tScale

	occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT,
		math3d.Vec2{X: secZoneX0, Y: secZoneY1 - 7.0*tScale},
		4.0*tScale, vector.AlignLeft,
		fmt.Sprintf("SECTION A-A (X = %.0f mm) - ISO 128 45 DEG HATCH", cutX*1000.0))

	renderSectionAAFromSlice(doc, occ, g, sliceLoops, secZoneX0, secZoneY0, secZoneX1, secZoneY1-14.0*tScale, tScale)

	// --- ZONE 6: PART SPECIFICATIONS & ISO 2768-mK TOLERANCES (LOWER-RIGHT ABOVE TITLE BLOCK) ---
	tblX := rightDivX + 8.0*tScale
	tblY := y0 + 69.0*tScale
	tblW := (x1 - 6.0*tScale) - tblX
	tblH := math.Min(74.0*tScale, math.Max(56.0*tScale, float64(len(g.specs)+1)*10.0*tScale))
	doc.AddRect(standards.LayerTitleBlock, tblX, tblY, tblW, tblH)
	hdrH := 9.0 * tScale
	doc.AddLine(standards.LayerTitleBlock, tblX, tblY+tblH-hdrH, tblX+tblW, tblY+tblH-hdrH)
	doc.AddText(standards.LayerTitleBlock, tblX+2.5*tScale, tblY+tblH-hdrH+2.4*tScale, 3.6*tScale, vector.AlignLeft, "PART SPECIFICATIONS & ISO 2768-mK TOLERANCES", true)
	colDiv := tblX + tblW*0.38
	doc.AddLine(standards.LayerTitleBlock, colDiv, tblY, colDiv, tblY+tblH-hdrH)
	if len(g.specs) > 0 {
		rowH := (tblH - hdrH) / float64(len(g.specs))
		for i, sp := range g.specs {
			ry := tblY + tblH - hdrH - float64(i+1)*rowH
			if i < len(g.specs)-1 {
				doc.AddLine(standards.LayerTitleBlock, tblX, ry, tblX+tblW, ry)
			}
			doc.AddText(standards.LayerTitleBlock, tblX+2.5*tScale, ry+rowH*0.28, 3.0*tScale, vector.AlignLeft, sp[0], true)
			doc.AddText(standards.LayerTitleBlock, colDiv+2.5*tScale, ry+rowH*0.28, 3.0*tScale, vector.AlignLeft, sp[1], true)
		}
	}

	return doc
}

func chooseBestSectionCutX(tris []hlr.Tri3D, minX, maxX float64) (float64, [][]math3d.Vec2) {
	midX := 0.5 * (minX + maxX)
	spanX := maxX - minX
	if spanX < 1e-6 {
		return midX, hlr.SliceMeshPlaneX(tris, midX)
	}
	candidates := []float64{
		midX,
		midX - 0.15*spanX,
		midX + 0.15*spanX,
		midX - 0.30*spanX,
		midX + 0.30*spanX,
	}
	bestX := midX
	var bestLoops [][]math3d.Vec2
	bestScore := -1
	for _, cx := range candidates {
		loops := hlr.SliceMeshPlaneX(tris, cx)
		score := 0
		for _, lp := range loops {
			if len(lp) >= 3 {
				score += len(lp)
			}
		}
		if score > bestScore {
			bestScore = score
			bestX = cx
			bestLoops = loops
		}
		// If midX already has a clean rich closed cross-section, keep midX for symmetry.
		if cx == midX && score >= 8 {
			break
		}
	}
	return bestX, bestLoops
}
