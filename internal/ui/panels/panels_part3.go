package panels

import (
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/manifest"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/schema"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"image"
	"math"
	"strings"
)

func (p *ViewportPanel) layoutFloatingHUD(gtx layout.Context, th *theme.Theme, physW, physH int) int {
	c := p.ctrl

	// Flush Edge-to-Edge Docked 26dp Industrial CAD Tool Strip anchored at viewport bottom edge:
	// Left Tool Rail owns Select/Move/Scale/Rotate/Measure/Section; this single 26dp strip holds
	// mesh/add actions on the left and view shading toggles on the right (zero duplicate tools).
	stripH := gtx.Dp(unit.Dp(26))
	isNarrow := physW < gtx.Dp(unit.Dp(760))
	lblAddPart, lblAddHW := "+ Part", "+ Hardware"
	if isNarrow {
		lblAddPart, lblAddHW = "+Part", "+HW"
	}

	leftMacro := op.Record(gtx.Ops)
	lgtx := gtx
	lgtx.Constraints.Min = image.Point{}
	lgtx.Constraints.Max = image.Pt(max(120, physW-8), stripH)
	b2 := getPanelB2(p)
	leftDims := layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(lgtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.Button(gtx, th, &p.hudAddPart, lblAddPart, components.ButtonSecondary, components.ButtonCompact, p.addMenuOpen, func() {
					b2.alignMenuOpen = false
					p.SetAddMenuOpen(!p.addMenuOpen)
					c.MarkDirty(app.DirtyLayout)
				})
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.Button(gtx, th, &p.hudAddHardware, lblAddHW, components.ButtonSecondary, components.ButtonCompact, p.hwMenuOpen, func() {
					b2.alignMenuOpen = false
					p.SetHardwareMenuOpen(!p.hwMenuOpen)
					c.MarkDirty(app.DirtyLayout)
				})
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.Button(gtx, th, &b2.alignBtn, "Align", components.ButtonSecondary, components.ButtonCompact, b2.alignMenuOpen, func() {
				next := !b2.alignMenuOpen
				b2.alignMenuOpen = next
				if next {
					p.addMenuOpen = false
					p.hwMenuOpen = false
					p.mirrorMenuOpen = false
					p.ctxMenuOpen = false
				}
				c.MarkDirty(app.DirtyLayout)
			})
		}),
	)
	leftCall := leftMacro.Stop()

	rightMacro := op.Record(gtx.Ops)
	rgtx := gtx
	rgtx.Constraints.Min = image.Point{}
	rgtx.Constraints.Max = image.Pt(max(120, physW-8), stripH)
	_, shadingIdx, isXRay := ResolveUnifiedShading(c)
	rightChildren := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.SegmentedControl(gtx, th,
				[]string{"EDGES", "SHADED", "WIRE"},
				shadingIdx,
				p.hudShadingClicks[:],
				components.SegmentedOpts{HeightDp: unit.Dp(22)},
				func(idx int) {
					switch idx {
					case 0:
						SetViewportShading(c, UnifiedShadingEdges)
					case 1:
						SetViewportShading(c, UnifiedShadingShaded)
					case 2:
						SetViewportShading(c, UnifiedShadingWire)
					}
				},
			)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.ToolSep(gtx, th)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.Button(gtx, th, &p.hudXRay, "X-Ray", components.ButtonSecondary, components.ButtonCompact, isXRay, func() {
				ToggleXRayShading(c)
			})
		}),
	}
	rightDims := layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(rgtx, rightChildren...)
	rightCall := rightMacro.Stop()

	padX := gtx.Dp(unit.Dp(6))
	singleRow := leftDims.Size.X+rightDims.Size.X+2*padX+gtx.Dp(unit.Dp(8)) <= physW
	var centerX, centerY int
	if singleRow {
		barY := max(0, physH-stripH)
		paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect{Min: image.Pt(0, barY), Max: image.Pt(physW, physH)}.Op())
		paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, barY), Max: image.Pt(physW, barY+1)}.Op())

		lOff := op.Offset(image.Pt(padX, barY+max(0, (stripH-leftDims.Size.Y)/2))).Push(gtx.Ops)
		leftCall.Add(gtx.Ops)
		lOff.Pop()

		rOff := op.Offset(image.Pt(max(padX, physW-rightDims.Size.X-padX), barY+max(0, (stripH-rightDims.Size.Y)/2))).Push(gtx.Ops)
		rightCall.Add(gtx.Ops)
		rOff.Pop()

		centerX = padX
		centerY = barY
	} else {
		row1Y := max(0, physH-2*stripH)
		row2Y := max(0, physH-stripH)
		paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect{Min: image.Pt(0, row1Y), Max: image.Pt(physW, physH)}.Op())
		paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, row1Y), Max: image.Pt(physW, row1Y+1)}.Op())
		paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, row2Y), Max: image.Pt(physW, row2Y+1)}.Op())

		rOff := op.Offset(image.Pt(padX, row1Y+max(0, (stripH-rightDims.Size.Y)/2))).Push(gtx.Ops)
		rightCall.Add(gtx.Ops)
		rOff.Pop()

		lOff := op.Offset(image.Pt(padX, row2Y+max(0, (stripH-leftDims.Size.Y)/2))).Push(gtx.Ops)
		leftCall.Add(gtx.Ops)
		lOff.Pop()

		centerX = padX
		centerY = row1Y
	}

	// 3a. Upward-opening 1-Click Align / Center Popover (#46)
	if b2.alignMenuOpen {
		items := []components.MenuItem{
			{Label: "ALIGN SELECTED", IsHeader: true},
			{
				Label: "Center Y = 0",
				Click: &b2.alignClicks[0],
				OnClick: func() {
					AlignSelectedCenterY0(c)
					b2.alignMenuOpen = false
				},
			},
			{
				Label: "Align Nose X = 0",
				Click: &b2.alignClicks[1],
				OnClick: func() {
					AlignSelectedNoseX0(c)
					b2.alignMenuOpen = false
				},
			},
			{
				Label: "Match Parent Diameter",
				Click: &b2.alignClicks[2],
				OnClick: func() {
					MatchSelectedParentDiameter(c)
					b2.alignMenuOpen = false
				},
			},
		}
		popW := gtx.Dp(unit.Dp(210))
		estH := gtx.Dp(unit.Dp(132))
		popX := clampInt(centerX, 8, max(8, physW-popW-8))
		popY := max(8, centerY-estH-gtx.Dp(unit.Dp(6)))
		aOff := op.Offset(image.Pt(popX, popY)).Push(gtx.Ops)
		agtx := gtx
		agtx.Constraints.Min = image.Point{}
		agtx.Constraints.Max = image.Pt(popW, max(100, centerY-8))
		components.MenuDropdown(agtx, th, popW, items)
		aOff.Pop()
	}

	// 3b. Upward-opening CAD Mirror Tool Popover above docked bottom strip
	if p.mirrorMenuOpen {
		items := []components.MenuItem{
			{Label: "MIRROR SELECTED", IsHeader: true},
			{
				Label:    "Mirror Y (Left <-> Right)",
				Shortcut: "Shift+M",
				Click:    &p.mirrorClicks[0],
				OnClick: func() {
					c.MirrorSelected("Y")
					p.SetMirrorMenuOpen(false)
				},
			},
			{
				Label: "Mirror X (Fore <-> Aft)",
				Click: &p.mirrorClicks[1],
				OnClick: func() {
					c.MirrorSelected("X")
					p.SetMirrorMenuOpen(false)
				},
			},
			{
				Label: "Mirror Z (Top <-> Bottom)",
				Click: &p.mirrorClicks[2],
				OnClick: func() {
					c.MirrorSelected("Z")
					p.SetMirrorMenuOpen(false)
				},
			},
			{Divider: true},
			{
				Label: "Toggle Live Symmetry",
				Click: &p.mirrorClicks[3],
				OnClick: func() {
					c.ToggleMirrorSelected()
					p.SetMirrorMenuOpen(false)
				},
			},
		}
		popW := gtx.Dp(unit.Dp(230))
		estH := gtx.Dp(unit.Dp(172))
		popX := clampInt(centerX, 8, max(8, physW-popW-8))
		popY := max(8, centerY-estH-gtx.Dp(unit.Dp(6)))
		mOff := op.Offset(image.Pt(popX, popY)).Push(gtx.Ops)
		mgtx := gtx
		mgtx.Constraints.Min = image.Point{}
		mgtx.Constraints.Max = image.Pt(popW, max(120, centerY-8))
		components.MenuDropdown(mgtx, th, popW, items)
		mOff.Pop()
	}

	// 4. Upward-opening "+ Add Part" Airframe Geometry Popover driven by manifest/parts.json
	if p.addMenuOpen {
		fitIfFirst := func(wasEmpty bool) {
			if !wasEmpty {
				return
			}
			if sc := c.Scene(); sc != nil && sc.Primary != nil && !sc.Primary.BBox.IsEmpty() {
				c.Camera.FitBBoxAspect(sc.Primary.BBox, p.lastAspect)
				c.MarkDirty(app.DirtyCamera)
			}
		}
		isEmptyModel := func() bool {
			snap := c.Store.Snapshot()
			return snap == nil || (len(snap.Geometry.Fuselages) == 0 && len(snap.Geometry.Wings) == 0)
		}
		var partCats []schema.PrimitiveCategory
		if c.Runtime != nil && c.Runtime.Manifest != nil {
			partCats = c.Runtime.Manifest.Parts
		}
		if len(partCats) == 0 {
			if defM, err := manifest.LoadDefault(); err == nil && defM != nil {
				partCats = defM.Parts
			}
		}
		items := make([]components.MenuItem, 0, 16)
		clickIdx := 0
		for _, cat := range partCats {
			if len(cat.Items) == 0 {
				continue
			}
			items = append(items, components.MenuItem{
				Label:    strings.ToUpper(cat.Category),
				IsHeader: true,
			})
			for _, part := range cat.Items {
				if clickIdx >= len(p.addPartClicks) {
					break
				}
				partDef := part
				clk := &p.addPartClicks[clickIdx]
				clickIdx++
				items = append(items, components.MenuItem{
					Label:    partDef.Label,
					Shortcut: strings.Join(partDef.Tags, " · "),
					Click:    clk,
					OnClick: func() {
						wasEmpty := isEmptyModel()
						spawnManifestPart(c, partDef)
						fitIfFirst(wasEmpty)
						p.addMenuOpen = false
						c.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
					},
				})
			}
		}
		if h := getVPTplHooks(p); h != nil {
			h.mu.Lock()
			onTpl := h.onAddPartTpl
			h.mu.Unlock()
			if onTpl != nil {
				items = append(items, components.MenuItem{Divider: true}, components.MenuItem{
					Label: "Template Library...",
					Click: &h.addPartClick,
					OnClick: func() {
						p.addMenuOpen = false
						onTpl()
					},
				})
			}
		}
		popMacro := op.Record(gtx.Ops)
		pgtx := gtx
		pgtx.Constraints.Min = image.Point{}
		pgtx.Constraints.Max = image.Pt(physW, physH)
		popDims := components.MenuDropdown(pgtx, th, 268, items)
		popCall := popMacro.Stop()
		popX := clampInt(centerX, 8, max(8, physW-popDims.Size.X-8))
		popY := max(8, centerY-popDims.Size.Y-gtx.Dp(unit.Dp(6)))
		pOff := op.Offset(image.Pt(popX, popY)).Push(gtx.Ops)
		popCall.Add(gtx.Ops)
		pOff.Pop()
	}

	// 5. Upward-opening "+ Hardware" Dedicated 97-Item OEM/ATA Hardware & Systems Picker
	if p.hwMenuOpen {
		p.layoutHardwarePickerPopover(gtx, th, physW, physH, centerX, centerY)
	}
	return centerY
}

func spawnManifestPart(c *app.Controller, part schema.PrimitiveItem) {
	switch part.ID {
	case "part_fus_ring_32":
		c.AddFuselageRingPrimitive(32, true)
	case "part_fus_ring_16":
		c.AddFuselageRingPrimitive(16, true)
	case "part_fus_ring_64":
		c.AddFuselageRingPrimitive(64, true)
	case "part_closed_cyl":
		c.AddFuselageRingPrimitive(32, false)
	case "part_sphere_pod":
		c.AddSpherePodPrimitive()
	case "part_nose_cone":
		c.AddNoseconePrimitive("von_karman", 0.45, 0.12)
	case "part_wing_panel":
		c.AddNeutralWingPrimitive()
	case "part_hstab":
		c.AddWingPrimitive("hstab", "Horizontal Tail", 2.2, 1.4, 0.6, 0.35, 0.0, true, math3d.Vec3{})
	case "part_vfin":
		c.AddWingPrimitive("vstab", "Vertical Fin", 2.2, 1.8, 0.65, 0.52, math.Pi/2, false, math3d.Vec3{})
	case "part_intake_duct":
		c.AddIntakeDuctPrimitive()
	case "part_drop_tank":
		c.AddDropTankPrimitive()
	case "part_nacelle":
		c.AddNacellePrimitive()
	case "part_propeller":
		c.AddPropellerPrimitive()
	default:
		switch part.CommandID {
		case "add_fuselage":
			c.AddFuselageRingPrimitive(32, true)
		case "add_nosecone":
			c.AddNoseconePrimitive("von_karman", 0.45, 0.12)
		case "add_wing":
			c.AddNeutralWingPrimitive()
		case "add_hstab":
			c.AddWingPrimitive("hstab", "Horizontal Tail", 2.2, 1.4, 0.6, 0.35, 0.0, true, math3d.Vec3{})
		case "add_tail":
			c.AddWingPrimitive("vstab", "Vertical Fin", 2.2, 1.8, 0.65, 0.52, math.Pi/2, false, math3d.Vec3{})
		case "add_nacelle":
			c.AddNacellePrimitive()
		case "add_propeller":
			c.AddPropellerPrimitive()
		}
	}
}

// layoutIndustrialHUDPlate renders a crisp 1dp-radius machined industrial CAD bar
// with a flat dark graphite surface and 1px steel border (zero rounded SaaS pills).
func layoutIndustrialHUDPlate(gtx layout.Context, th *theme.Theme, content layout.Widget) layout.Dimensions {
	macro := op.Record(gtx.Ops)
	dims := layout.Inset{Left: unit.Dp(4), Right: unit.Dp(4), Top: unit.Dp(3), Bottom: unit.Dp(3)}.Layout(gtx, content)
	call := macro.Stop()

	bg := th.Pal.BgHeader
	bg.A = 0xF2
	border := th.Pal.BorderStrong
	rad := gtx.Dp(unit.Dp(1))
	rr := clip.UniformRRect(image.Rectangle{Max: dims.Size}, rad)
	paint.FillShape(gtx.Ops, bg, rr.Op(gtx.Ops))
	paint.FillShape(gtx.Ops, border, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())
	call.Add(gtx.Ops)
	return dims
}
