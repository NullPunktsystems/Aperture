package panels

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"strings"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/Ingeniumware/aperture/pkg/hardware"
	"github.com/Ingeniumware/aperture/pkg/render/scene"
	"github.com/Ingeniumware/gongjang-core/pkg/math3d"
	"github.com/Ingeniumware/gongjang-core/pkg/render/camera"
	"github.com/Ingeniumware/gongjang-core/pkg/render/swrast"
	"github.com/Ingeniumware/gongjang-core/pkg/ui/components"
	"github.com/Ingeniumware/gongjang-core/pkg/ui/theme"
)

type hwPreviewCacheKey struct {
	catalogID string
	yawQ      int
	pitchQ    int
	w         int
	h         int
	dark      bool
}

// hwPreview3D renders an interactive, orbitable, cached offscreen 3D preview
// of any hardware.CatalogEntry inside the Hardware & Systems browser popup.
type hwPreview3D struct {
	catalogID string
	mesh      *scene.MeshBuffer
	sc        *scene.Scene

	yawRad   float64
	pitchRad float64
	dragging bool
	lastPos  f32.Point
	orbitTag int

	fb          *swrast.Framebuffer
	imgOp       paint.ImageOp
	renderedKey hwPreviewCacheKey
	hasRender   bool

	addClick widget.Clickable
}

// ensureMesh builds and caches the real procedural/embedded 3D hardware mesh
// centered at (0,0,0) for the given catalog entry.
func (hp *hwPreview3D) ensureMesh(ent hardware.CatalogEntry) {
	if hp.catalogID == ent.ID && hp.sc != nil && hp.mesh != nil {
		return
	}
	hp.catalogID = ent.ID
	iso := camera.DefaultIso()
	hp.yawRad = iso.YawRad
	hp.pitchRad = iso.PitchRad
	hp.hasRender = false

	item := hardware.HardwareItem{
		ID:          "preview_" + ent.ID,
		CatalogID:   ent.ID,
		Name:        ent.Name,
		Category:    ent.Category,
		Mount:       ent.Mount,
		LengthM:     ent.LengthM,
		WidthM:      ent.WidthM,
		HeightM:     ent.HeightM,
		DryMassKg:   ent.DryMassKg,
		ThrustSLkN:  ent.ThrustSLkN,
		PowerGenKW:  ent.PowerGenKW,
		PowerDrawKW: ent.PowerDrawKW,
	}
	mb := scene.BuildHardwareMesh(item, math3d.Vec3{}, 1)
	if mb == nil {
		mb = &scene.MeshBuffer{BBox: math3d.EmptyBBox3()}
	}
	if mb.BBox.IsEmpty() {
		mb.ComputeBBox()
	}
	hp.mesh = mb
	hp.sc = &scene.Scene{
		Primary: mb,
	}
}

// ensureRendered renders the cached 3D hardware mesh into an offscreen buffer
// only when the catalog item, orbit angles, viewport size, or theme changes.
func (hp *hwPreview3D) ensureRendered(ent hardware.CatalogEntry, w, h int, dark bool) paint.ImageOp {
	hp.ensureMesh(ent)
	if w < 32 {
		w = 32
	}
	if h < 32 {
		h = 32
	}
	key := hwPreviewCacheKey{
		catalogID: ent.ID,
		yawQ:      int(math.Round(hp.yawRad * 180.0 / math.Pi * 2.0)),
		pitchQ:    int(math.Round(hp.pitchRad * 180.0 / math.Pi * 2.0)),
		w:         w,
		h:         h,
		dark:      dark,
	}
	if hp.hasRender && hp.renderedKey == key {
		return hp.imgOp
	}

	cam := camera.DefaultIso()
	aspect := float64(w) / float64(h)
	cam.FitBBoxAspect(hp.mesh.BBox, aspect)
	cam.YawRad = hp.yawRad
	cam.PitchRad = hp.pitchRad
	cam.Distance *= 0.88

	if hp.fb == nil || hp.fb.Width != w || hp.fb.Height != h {
		hp.fb = swrast.NewFramebuffer(w, h)
	}
	opts := swrast.Options{
		Width:        w,
		Height:       h,
		Camera:       cam,
		Shading:      swrast.ShadingMatte,
		ShowColorbar: false,
		ShowMarkers:  false,
		ShowTriad:    true,
		DarkTheme:    dark,
		FXAA:         true,
	}
	swrast.Render(hp.fb, hp.sc, opts)
	hp.imgOp = paint.NewImageOp(hp.fb.Image)
	hp.renderedKey = key
	hp.hasRender = true
	return hp.imgOp
}

// Layout renders the right-hand 3D preview box (interactive drag-to-orbit),
// tabular engineering specs, and the single primary Signal Orange Add CTA.
func (hp *hwPreview3D) Layout(
	gtx layout.Context,
	th *theme.Theme,
	ent hardware.CatalogEntry,
	onAdd func(hardware.CatalogEntry),
) layout.Dimensions {
	paneW := gtx.Constraints.Max.X
	paneH := gtx.Constraints.Max.Y
	if paneW < 120 || paneH < 120 {
		return layout.Dimensions{Size: image.Pt(paneW, paneH)}
	}

	paint.FillShape(gtx.Ops, th.Pal.BgPanel, clip.Rect{Max: image.Pt(paneW, paneH)}.Op())

	pgtx := gtx
	pgtx.Constraints = layout.Exact(image.Pt(paneW, paneH))

	dimsStr := fmt.Sprintf("%.2f × %.2f × %.2f m", ent.LengthM, ent.WidthM, ent.HeightM)
	massStr := fmt.Sprintf("%.1f kg", ent.DryMassKg)
	if ent.DryMassKg >= 100 {
		massStr = fmt.Sprintf("%.0f kg", ent.DryMassKg)
	}
	ratingStr := formatHardwareRating(ent)
	ataStr := ent.ATAChapter
	if strings.TrimSpace(ataStr) == "" {
		ataStr = "—"
	}
	oemStr := ent.Manufacturer
	if strings.TrimSpace(oemStr) == "" {
		oemStr = ent.ID
	}

	return layout.Inset{Top: unit.Dp(8), Bottom: unit.Dp(8), Left: unit.Dp(10), Right: unit.Dp(10)}.Layout(pgtx, func(gtx layout.Context) layout.Dimensions {
		innerW := gtx.Constraints.Max.X
		prevH := clampInt(gtx.Dp(unit.Dp(182)), gtx.Dp(unit.Dp(110)), max(gtx.Dp(unit.Dp(110)), gtx.Constraints.Max.Y-gtx.Dp(unit.Dp(180))))

		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			// Title & ID header
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(th.Mat, ent.Name)
				lbl.TextSize = unit.Sp(13)
				lbl.Font.Weight = font.SemiBold
				lbl.Color = th.Pal.TextPrimary
				lbl.MaxLines = 1
				return layout.Inset{Bottom: unit.Dp(6)}.Layout(gtx, lbl.Layout)
			}),
			// Interactive 3D Preview Box
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return hp.layoutViewportBox(gtx, th, ent, innerW, prevH)
			}),
			// Tabular spec readout
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Top: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return hwSpecRow(gtx, th, "Dimensions", dimsStr)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return hwSpecRow(gtx, th, "Mass", massStr)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return hwSpecRow(gtx, th, "Rating", ratingStr)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return hwSpecRow(gtx, th, "ATA Chapter", ataStr)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return hwSpecRow(gtx, th, "OEM", oemStr)
						}),
					)
				})
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return layout.Dimensions{Size: image.Pt(innerW, gtx.Constraints.Max.Y)}
			}),
			// Primary Signal Orange CTA (Law 1: max 1 solid Signal Orange CTA)
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				bgtx := gtx
				bgtx.Constraints.Min.X = innerW
				bgtx.Constraints.Max.X = innerW
				return components.ActionButton(bgtx, th, &hp.addClick, "Add to Aircraft", true, color.NRGBA{}, func() {
					if onAdd != nil {
						onAdd(ent)
					}
				})
			}),
		)
	})
}

func (hp *hwPreview3D) layoutViewportBox(
	gtx layout.Context,
	th *theme.Theme,
	ent hardware.CatalogEntry,
	w, h int,
) layout.Dimensions {
	area := clip.Rect{Max: image.Pt(w, h)}.Push(gtx.Ops)
	event.Op(gtx.Ops, &hp.orbitTag)
	for {
		ev, ok := gtx.Event(pointer.Filter{
			Target: &hp.orbitTag,
			Kinds:  pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel,
		})
		if !ok {
			break
		}
		pe, ok := ev.(pointer.Event)
		if !ok {
			continue
		}
		switch pe.Kind {
		case pointer.Press:
			hp.dragging = true
			hp.lastPos = pe.Position
		case pointer.Drag:
			if hp.dragging {
				dx := float64(pe.Position.X - hp.lastPos.X)
				dy := float64(pe.Position.Y - hp.lastPos.Y)
				hp.yawRad -= dx * 0.012
				hp.pitchRad = clampF64(hp.pitchRad+dy*0.010, -1.35, 1.35)
				hp.lastPos = pe.Position
			}
		case pointer.Release, pointer.Cancel:
			hp.dragging = false
		}
	}
	if hp.dragging {
		pointer.CursorGrabbing.Add(gtx.Ops)
	} else {
		pointer.CursorGrab.Add(gtx.Ops)
	}

	imgOp := hp.ensureRendered(ent, w, h, th.Dark)
	imgOp.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)

	// Crisp 1px machined border around the 3D preview well.
	borderCol := th.Pal.BorderSubtle
	if hp.dragging {
		borderCol = th.Pal.AccentPrimary
	}
	paint.FillShape(gtx.Ops, borderCol, clip.Stroke{
		Path:  clip.Rect{Max: image.Pt(w, h)}.Path(),
		Width: 1,
	}.Op())

	// Subtle bottom-right orbit affordance caption (12sp floor).
	hint := "Drag to orbit"
	macro := op.Record(gtx.Ops)
	hgtx := gtx
	hgtx.Constraints.Min = image.Point{}
	hgtx.Constraints.Max = image.Pt(w-8, h)
	lbl := material.Body2(th.Mat, hint)
	lbl.TextSize = unit.Sp(12)
	lbl.Color = th.Pal.TextMuted
	lbl.MaxLines = 1
	hDims := lbl.Layout(hgtx)
	hCall := macro.Stop()
	hx := max(4, w-hDims.Size.X-6)
	hy := max(4, h-hDims.Size.Y-4)
	st := op.Offset(image.Pt(hx, hy)).Push(gtx.Ops)
	hCall.Add(gtx.Ops)
	st.Pop()

	area.Pop()
	return layout.Dimensions{Size: image.Pt(w, h)}
}

func hwSpecRow(gtx layout.Context, th *theme.Theme, label, val string) layout.Dimensions {
	rowH := gtx.Dp(unit.Dp(22))
	w := gtx.Constraints.Max.X
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, rowH-1), Max: image.Pt(w, rowH)}.Op())

	rgtx := gtx
	rgtx.Constraints = layout.Exact(image.Pt(w, rowH))
	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(rgtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			lbl := material.Body2(th.Mat, label)
			lbl.TextSize = unit.Sp(12)
			lbl.Color = th.Pal.TextMuted
			lbl.MaxLines = 1
			mgtx := gtx
			mgtx.Constraints.Min = image.Point{}
			dims := lbl.Layout(mgtx)
			return layout.Dimensions{Size: image.Pt(max(dims.Size.X, gtx.Dp(unit.Dp(86))), dims.Size.Y)}
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			lbl := material.Body2(th.Mat, val)
			lbl.TextSize = unit.Sp(12)
			lbl.Font.Weight = font.Medium
			lbl.Color = th.Pal.TextPrimary
			lbl.MaxLines = 1
			return layout.E.Layout(gtx, lbl.Layout)
		}),
	)
}

func formatHardwareRating(ent hardware.CatalogEntry) string {
	switch {
	case ent.ABThrustKN > 0:
		return fmt.Sprintf("%.0f kN AB / %.0f kN dry", ent.ABThrustKN, ent.DryThrustKN)
	case ent.ThrustSLkN > 0:
		return fmt.Sprintf("%.1f kN SL", ent.ThrustSLkN)
	case ent.ShaftPowerKW > 0:
		return fmt.Sprintf("%.0f kW shaft", ent.ShaftPowerKW)
	case ent.FuelCapacityKg > 0:
		return fmt.Sprintf("%.0f kg fuel", ent.FuelCapacityKg)
	case ent.PowerGenKW > 0:
		return fmt.Sprintf("+%.1f kW gen", ent.PowerGenKW)
	case ent.CoolingCapKW > 0:
		return fmt.Sprintf("%.1f kW cooling", ent.CoolingCapKW)
	case ent.PowerDrawKW > 0:
		return fmt.Sprintf("%.1f kW draw", ent.PowerDrawKW)
	default:
		return string(ent.Mount)
	}
}
