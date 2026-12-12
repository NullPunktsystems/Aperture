package sheets

import (
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/layout"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/standards"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/vector"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"math"
)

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
