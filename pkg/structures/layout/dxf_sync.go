package layout

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/partplans"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// DXFPartSheet holds 1:1 millimeter laser/CNC cutting contours for a single
// internal structural part (rib, spar web, or fuselage bulkhead).
type DXFPartSheet struct {
	PartID          string                     `json:"part_id"`
	PartName        string                     `json:"part_name"`
	Category        string                     `json:"category"` // "WING_RIB" | "WING_SPAR" | "FUSELAGE_BULKHEAD"
	Quantity        int                        `json:"quantity"`
	Contours        []partplans.CuttingContour `json:"contours"`
	LighteningHoles []LighteningHole2D         `json:"lightening_holes,omitempty"`
	SparNotches     []SparNotch2D              `json:"spar_notches,omitempty"`
	WidthMM         float64                    `json:"width_mm"`
	HeightMM        float64                    `json:"height_mm"`
}

// DXFExportPlan is the 1:1 millimeter manufacturing cutting plan synchronized
// directly from an InternalStructureLayout.
type DXFExportPlan struct {
	ModelID      string         `json:"model_id"`
	Units        string         `json:"units"` // "mm"
	Scale        string         `json:"scale"` // "1:1"
	Parts        []DXFPartSheet `json:"parts"`
	TotalContours int           `json:"total_contours"`
	TotalHoles   int            `json:"total_holes"`
}

// BuildDXFExportPlan converts an InternalStructureLayout into 1:1 millimeter
// cutting sheets with OML, INNER_CUTOUT, SPAR_SLOT, and LIGHTENING_HOLE layers.
func BuildDXFExportPlan(s *InternalStructureLayout) (*DXFExportPlan, error) {
	if s == nil {
		return nil, errors.New("layout: nil InternalStructureLayout")
	}
	plan := &DXFExportPlan{
		ModelID: s.ModelID,
		Units:   "mm",
		Scale:   "1:1",
		Parts:   make([]DXFPartSheet, 0, len(s.Ribs)+len(s.Spars)+len(s.Bulkheads)),
	}

	// 1. Wing ribs (emit right-side unique sheets with Quantity=2 when symmetric).
	rightRibs := make([]RibMember, 0, len(s.Ribs))
	leftRibCount := 0
	for _, r := range s.Ribs {
		if r.Side == "left" {
			leftRibCount++
			continue
		}
		rightRibs = append(rightRibs, r)
	}
	ribQty := 1
	if leftRibCount > 0 {
		ribQty = 2
	}
	for _, r := range rightRibs {
		if len(r.ProfileMM) < 3 {
			continue
		}
		contours := make([]partplans.CuttingContour, 0, 1+len(r.SparNotches)+len(r.LighteningHoles))
		contours = append(contours, partplans.CuttingContour{
			Label:  r.ID,
			Layer:  "OML",
			Closed: true,
			Points: r.ProfileMM,
		})
		for _, n := range r.SparNotches {
			hw := 0.5 * math.Max(n.WidthMM, 1.0)
			hd := 0.5 * math.Max(n.DepthMM, 2.0)
			contours = append(contours, partplans.CuttingContour{
				Label:  n.SparID,
				Layer:  "SPAR_SLOT",
				Closed: true,
				Points: []math3d.Vec2{
					{X: n.CenterXMM - hw, Y: -hd},
					{X: n.CenterXMM + hw, Y: -hd},
					{X: n.CenterXMM + hw, Y: hd},
					{X: n.CenterXMM - hw, Y: hd},
				},
			})
		}
		for hi, h := range r.LighteningHoles {
			contours = append(contours, partplans.CuttingContour{
				Label:  fmt.Sprintf("%s_hole_%d", r.ID, hi+1),
				Layer:  "LIGHTENING_HOLE",
				Closed: true,
				Points: buildEllipseRingMM(h.CenterXMM, h.CenterYMM, h.RadiusMM, h.RadiusMM, 24),
			})
		}
		wMM, hMM := contourExtentsMM(r.ProfileMM)
		plan.Parts = append(plan.Parts, DXFPartSheet{
			PartID:          r.ID,
			PartName:        fmt.Sprintf("Wing Rib %.0f%%", r.Eta*100.0),
			Category:        "WING_RIB",
			Quantity:        ribQty,
			Contours:        contours,
			LighteningHoles: r.LighteningHoles,
			SparNotches:     r.SparNotches,
			WidthMM:         wMM,
			HeightMM:        hMM,
		})
		plan.TotalContours += len(contours)
		plan.TotalHoles += len(r.LighteningHoles)
	}

	// 2. Wing spar webs (tapered 1:1 mm trapezoid profiles).
	sparQty := 1
	if leftRibCount > 0 {
		sparQty = 2
	}
	for _, sp := range s.Spars {
		if sp.Side == "left" {
			continue
		}
		lenMM := sp.LengthM * 1000.0
		if !isFinite(lenMM) || lenMM < 5.0 {
			continue
		}
		rh := 0.5 * math.Max(sp.RootHeightMM, 4.0)
		th := 0.5 * math.Max(sp.TipHeightMM, 3.0)
		poly := []math3d.Vec2{
			{X: 0, Y: -rh},
			{X: lenMM, Y: -th},
			{X: lenMM, Y: th},
			{X: 0, Y: rh},
		}
		contours := []partplans.CuttingContour{
			{
				Label:  sp.ID,
				Layer:  "OML",
				Closed: true,
				Points: poly,
			},
		}
		plan.Parts = append(plan.Parts, DXFPartSheet{
			PartID:   sp.ID,
			PartName: fmt.Sprintf("Wing %s", strings.ReplaceAll(sp.Role, "_", " ")),
			Category: "WING_SPAR",
			Quantity: sparQty,
			Contours: contours,
			WidthMM:  lenMM,
			HeightMM: math.Max(sp.RootHeightMM, sp.TipHeightMM),
		})
		plan.TotalContours += len(contours)
	}

	// 3. Fuselage bulkheads.
	for _, bh := range s.Bulkheads {
		if len(bh.OuterProfileMM) < 3 {
			continue
		}
		contours := make([]partplans.CuttingContour, 0, 2+len(bh.LighteningHoles))
		contours = append(contours, partplans.CuttingContour{
			Label:  bh.ID,
			Layer:  "OML",
			Closed: true,
			Points: bh.OuterProfileMM,
		})
		if len(bh.InnerCutoutMM) >= 3 {
			contours = append(contours, partplans.CuttingContour{
				Label:  bh.ID + "_inner",
				Layer:  "INNER_CUTOUT",
				Closed: true,
				Points: bh.InnerCutoutMM,
			})
		}
		for hi, h := range bh.LighteningHoles {
			contours = append(contours, partplans.CuttingContour{
				Label:  fmt.Sprintf("%s_hole_%d", bh.ID, hi+1),
				Layer:  "LIGHTENING_HOLE",
				Closed: true,
				Points: buildEllipseRingMM(h.CenterXMM, h.CenterYMM, h.RadiusMM, h.RadiusMM, 24),
			})
		}
		wMM, hMM := contourExtentsMM(bh.OuterProfileMM)
		plan.Parts = append(plan.Parts, DXFPartSheet{
			PartID:          bh.ID,
			PartName:        fmt.Sprintf("Bulkhead X=%.2fm", bh.StationXM),
			Category:        "FUSELAGE_BULKHEAD",
			Quantity:        1,
			Contours:        contours,
			LighteningHoles: bh.LighteningHoles,
			WidthMM:         wMM,
			HeightMM:        hMM,
		})
		plan.TotalContours += len(contours)
		plan.TotalHoles += len(bh.LighteningHoles)
	}

	return plan, nil
}

// RenderDXF1To1 renders a DXFExportPlan as deterministic 1:1 millimeter ASCII
// DXF (INSUNITS=4 mm) with parts stacked cleanly in Y so sheets never overlap.
func RenderDXF1To1(plan *DXFExportPlan) ([]byte, error) {
	if plan == nil {
		return nil, errors.New("layout: nil DXFExportPlan")
	}
	if len(plan.Parts) == 0 {
		return nil, errors.New("layout: DXFExportPlan contains no parts")
	}

	var b bytes.Buffer
	b.WriteString("0\nSECTION\n2\nHEADER\n")
	b.WriteString("9\n$ACADVER\n1\nAC1015\n")
	b.WriteString("9\n$INSUNITS\n70\n4\n") // 4 = millimeters (1:1 scale)
	b.WriteString("0\nENDSEC\n")
	b.WriteString("0\nSECTION\n2\nENTITIES\n")

	yCursor := 0.0
	for _, part := range plan.Parts {
		minX, minY, _, maxY := sheetBoundsMM(part.Contours)
		dx := -minX + 10.0
		dy := yCursor - minY + 10.0

		for _, c := range part.Contours {
			if len(c.Points) < 2 {
				continue
			}
			layer := strings.TrimSpace(c.Layer)
			if layer == "" {
				layer = "OML"
			}
			// Emit exact LWPOLYLINE for OML, INNER_CUTOUT, SPAR_SLOT; emit native
			// CIRCLE entities for lightening holes below so CNC/CAM tools recognize drills.
			if layer == "LIGHTENING_HOLE" {
				continue
			}
			writeDXFPolyline(&b, layer, c.Closed, c.Points, dx, dy)
		}
		for _, h := range part.LighteningHoles {
			if !isFinite(h.CenterXMM) || !isFinite(h.CenterYMM) || !isFinite(h.RadiusMM) || h.RadiusMM <= 0 {
				continue
			}
			fmt.Fprintf(&b, "0\nCIRCLE\n8\nLIGHTENING_HOLE\n10\n%.4f\n20\n%.4f\n30\n0.0\n40\n%.4f\n",
				h.CenterXMM+dx, h.CenterYMM+dy, h.RadiusMM)
		}

		yCursor += math.Max(maxY-minY, 20.0) + 30.0
	}

	b.WriteString("0\nENDSEC\n0\nEOF\n")
	return b.Bytes(), nil
}

func writeDXFPolyline(b *bytes.Buffer, layer string, closed bool, pts []math3d.Vec2, dx, dy float64) {
	valid := make([]math3d.Vec2, 0, len(pts))
	for _, pt := range pts {
		if isFinite(pt.X) && isFinite(pt.Y) {
			valid = append(valid, math3d.Vec2{X: pt.X + dx, Y: pt.Y + dy})
		}
	}
	if len(valid) < 2 {
		return
	}
	flag := 0
	if closed {
		flag = 1
	}
	fmt.Fprintf(b, "0\nLWPOLYLINE\n8\n%s\n90\n%d\n70\n%d\n", layer, len(valid), flag)
	for _, pt := range valid {
		fmt.Fprintf(b, "10\n%.4f\n20\n%.4f\n", pt.X, pt.Y)
	}
}

func contourExtentsMM(pts []math3d.Vec2) (w, h float64) {
	if len(pts) == 0 {
		return 0, 0
	}
	minX, maxX := pts[0].X, pts[0].X
	minY, maxY := pts[0].Y, pts[0].Y
	for _, pt := range pts[1:] {
		if !isFinite(pt.X) || !isFinite(pt.Y) {
			continue
		}
		if pt.X < minX {
			minX = pt.X
		}
		if pt.X > maxX {
			maxX = pt.X
		}
		if pt.Y < minY {
			minY = pt.Y
		}
		if pt.Y > maxY {
			maxY = pt.Y
		}
	}
	return maxX - minX, maxY - minY
}

func sheetBoundsMM(contours []partplans.CuttingContour) (minX, minY, maxX, maxY float64) {
	first := true
	for _, c := range contours {
		for _, pt := range c.Points {
			if !isFinite(pt.X) || !isFinite(pt.Y) {
				continue
			}
			if first {
				minX, maxX = pt.X, pt.X
				minY, maxY = pt.Y, pt.Y
				first = false
				continue
			}
			if pt.X < minX {
				minX = pt.X
			}
			if pt.X > maxX {
				maxX = pt.X
			}
			if pt.Y < minY {
				minY = pt.Y
			}
			if pt.Y > maxY {
				maxY = pt.Y
			}
		}
	}
	if first {
		return 0, 0, 0, 0
	}
	return minX, minY, maxX, maxY
}
