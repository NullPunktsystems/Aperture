package panels

import (
	"fmt"
	"image"
	"strings"

	"gioui.org/layout"
	"gioui.org/widget"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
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
	return hp.preview.LayoutSpecCard(gtx, th, ent.Name, rows, "Add to Aircraft", &hp.addClick, func() {
		if onAdd != nil {
			onAdd(ent)
		}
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
