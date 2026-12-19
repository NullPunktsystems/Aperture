package panels

import (
	"fmt"
	"image"
	"strings"

	"github.com/NullPunktsystems/santokki/font"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/santokki/widget"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/viewport"
)

// hwPreview3D renders an interactive, orbitable, LRU-cached offscreen 3D preview
// of any hardware.CatalogEntry inside the Hardware & Systems browser popup,
// backed by Gongjang-core's viewport.Preview3D.
type hwPreview3D struct {
	preview   *viewport.Preview3D
	catalogID string
	mesh      *scene.MeshBuffer
	sc        *scene.Scene
	fb        *swrast.Framebuffer
	addClick  widget.Clickable
}

func (hp *hwPreview3D) ensureMesh(ent hardware.CatalogEntry) {
	if hp.preview == nil {
		hp.preview = viewport.NewPreview3D()
	}
	if hp.catalogID == ent.ID && hp.sc != nil && hp.mesh != nil {
		return
	}
	hp.catalogID = ent.ID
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
	hp.sc = &scene.Scene{Primary: mb}
	sc := hp.sc
	hp.preview.SetSubject(ent.ID, mb.BBox, func(cam camera.State, w, h int, dark bool) image.Image {
		if hp.fb == nil || hp.fb.Width != w || hp.fb.Height != h {
			hp.fb = swrast.NewFramebuffer(w, h)
		}
		swrast.Render(hp.fb, sc, swrast.Options{
			Width:     w,
			Height:    h,
			Camera:    cam,
			Shading:   swrast.ShadingMatte,
			ShowTriad: true,
			DarkTheme: dark,
			FXAA:      true,
		})
		return hp.fb.Image
	})
}

// Layout renders the right-hand 3D preview box (interactive drag-to-orbit),
// tabular engineering specs, and the single primary Signal Orange Add CTA.
func (hp *hwPreview3D) Layout(
	gtx layout.Context,
	th *theme.Theme,
	ent hardware.CatalogEntry,
	onAdd func(hardware.CatalogEntry),
) layout.Dimensions {
	hp.ensureMesh(ent)

	dimsStr := fmt.Sprintf("%.2f x %.2f x %.2f m", ent.LengthM, ent.WidthM, ent.HeightM)
	massStr := fmt.Sprintf("%.1f kg", ent.DryMassKg)
	if ent.DryMassKg >= 100 {
		massStr = fmt.Sprintf("%.0f kg", ent.DryMassKg)
	}
	ataStr := strings.TrimSpace(ent.ATAChapter)
	if ataStr == "" {
		ataStr = "-"
	}
	oemStr := strings.TrimSpace(ent.Manufacturer)
	if oemStr == "" {
		oemStr = ent.ID
	}

	rows := []viewport.SpecRow{
		{Label: "Dimensions", Value: dimsStr},
		{Label: "Mass", Value: massStr},
		{Label: "Rating", Value: formatHardwareRating(ent)},
		{Label: "ATA Chapter", Value: ataStr},
		{Label: "OEM", Value: oemStr},
	}

	paneW := gtx.Constraints.Max.X
	paneH := gtx.Constraints.Max.Y
	if paneW < 120 || paneH < 120 {
		return layout.Dimensions{Size: image.Pt(paneW, paneH)}
	}
	pgtx := gtx
	pgtx.Constraints = layout.Exact(image.Pt(paneW, paneH))
	return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(4), Right: unit.Dp(4)}.Layout(pgtx, func(gtx layout.Context) layout.Dimensions {
		innerW := gtx.Constraints.Max.X
		prevH := clampInt(gtx.Dp(unit.Dp(168)), gtx.Dp(unit.Dp(104)), max(gtx.Dp(unit.Dp(104)), gtx.Constraints.Max.Y-gtx.Dp(unit.Dp(188))))

		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				lbl := panelLabel(th, ent.Name)
				lbl.TextSize = unit.Sp(13)
				lbl.Font.Weight = font.SemiBold
				lbl.Color = th.Pal.TextPrimary
				lbl.MaxLines = 1
				return layout.Inset{Bottom: unit.Dp(6)}.Layout(gtx, lbl.Layout)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				prevSz := image.Pt(innerW, prevH)
				vgtx := gtx
				vgtx.Constraints = layout.Exact(prevSz)
				return clipRoundedCard(vgtx, th, prevSz, func(gtx layout.Context) layout.Dimensions {
					return hp.preview.Layout(gtx, th)
				})
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.TonalCard(gtx, th, layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10), Top: unit.Dp(6), Bottom: unit.Dp(6)}, func(gtx layout.Context) layout.Dimensions {
					return (&layout.List{Axis: layout.Vertical}).Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
						r := rows[i]
						rowH := gtx.Dp(unit.Dp(20))
						rgtx := gtx
						rgtx.Constraints = layout.Exact(image.Pt(gtx.Constraints.Max.X, rowH))
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(rgtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								lbl := panelLabel(th, r.Label)
								lbl.TextSize = unit.Sp(12)
								lbl.Color = th.Pal.TextMuted
								lbl.MaxLines = 1
								return panelCenteredLabel(gtx, rowH, layout.W, lbl)
							}),
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								val := panelLabel(th, r.Value)
								val.TextSize = unit.Sp(12)
								val.Color = th.Pal.TextPrimary
								val.Font.Weight = font.Medium
								val.MaxLines = 1
								return panelCenteredLabel(gtx, rowH, layout.E, val)
							}),
						)
					})
				})
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return layout.Dimensions{Size: image.Pt(innerW, gtx.Constraints.Max.Y)}
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				bgtx := gtx
				bgtx.Constraints.Min.X = innerW
				bgtx.Constraints.Max.X = innerW
				return components.Button(bgtx, th, &hp.addClick, "Add to Aircraft", components.ButtonPrimary, components.ButtonStandard, false, func() {
					if onAdd != nil {
						onAdd(ent)
					}
				})
			}),
		)
	})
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
