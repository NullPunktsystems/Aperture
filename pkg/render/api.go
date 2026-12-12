// Package render exposes Aperture's unified 3D CAD & Aero rendering API
// supporting headless PNG export (for MCP render_viewport and NixOS CI golden
// visual regression) as well as live physical-pixel framebuffers for Gio.
package render

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"time"

	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
)

// Backend selects the rendering implementation.
type Backend uint8

const (
	BackendAuto Backend = iota
	BackendVulkan
	BackendSoftware
)

// ViewPreset selects a canonical engineering viewport configuration.
type ViewPreset string

const (
	ViewIso34     ViewPreset = "iso"
	ViewTop       ViewPreset = "top"
	ViewFront     ViewPreset = "front"
	ViewSide      ViewPreset = "side"
	ViewQuad3View ViewPreset = "quad"
	ViewCustom    ViewPreset = "custom"
)

// RenderRequest specifies a deterministic headless viewport render.
type RenderRequest struct {
	Backend      Backend
	Width        int
	Height       int
	Scene        *scene.Scene
	Preset       ViewPreset
	Camera       *camera.State
	Shading      swrast.ShadingMode
	Colormap     string
	ShowColorbar bool
	ShowMarkers  bool
	SlicePlane   *[4]float32
	Theme        string // "dark" | "light"
}

// RenderResult carries the encoded PNG image and render diagnostics.
type RenderResult struct {
	PNG         []byte
	Image       *image.RGBA
	Width       int
	Height      int
	ColorMin    float32
	ColorMax    float32
	BackendUsed Backend
	ElapsedNs   int64
}

const (
	// MaxRenderDim is the maximum allowed width or height for a viewport render.
	MaxRenderDim = 4096
	// MaxRenderPixels is the maximum total pixel count (4096x4096) per render.
	MaxRenderPixels = 16_777_216
)

// RenderViewport renders req to an RGBA image and deterministic PNG bytes.
func RenderViewport(ctx context.Context, req RenderRequest) (*RenderResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if req.Width < 0 || req.Height < 0 || req.Width > MaxRenderDim || req.Height > MaxRenderDim {
		return nil, fmt.Errorf("render: invalid dimensions %dx%d (must be within [1, %d])", req.Width, req.Height, MaxRenderDim)
	}
	start := time.Now()
	w := req.Width
	h := req.Height
	if w == 0 {
		w = 1280
	}
	if h == 0 {
		h = 720
	}
	if int64(w)*int64(h) > MaxRenderPixels {
		return nil, fmt.Errorf("render: pixel count %d exceeds limit %d", int64(w)*int64(h), MaxRenderPixels)
	}
	dark := req.Theme != "light"

	var outImg *image.RGBA
	if req.Preset == ViewQuad3View {
		outImg = renderQuadView(w, h, req, dark)
	} else {
		cam := resolveCamera(req)
		fb := swrast.NewFramebuffer(w, h)
		swrast.Render(fb, req.Scene, swrast.Options{
			Width:        w,
			Height:       h,
			Camera:       cam,
			Shading:      req.Shading,
			ColormapName: req.Colormap,
			ShowColorbar: req.ShowColorbar,
			ShowMarkers:  req.ShowMarkers,
			ShowTriad:    true,
			SlicePlane:   req.SlicePlane,
			DarkTheme:    dark,
		})
		outImg = fb.Image
	}

	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&buf, outImg); err != nil {
		return nil, err
	}

	res := &RenderResult{
		PNG:         buf.Bytes(),
		Image:       outImg,
		Width:       w,
		Height:      h,
		BackendUsed: BackendSoftware,
		ElapsedNs:   time.Since(start).Nanoseconds(),
	}
	if req.Scene != nil && req.Scene.Aero != nil {
		res.ColorMin = req.Scene.Aero.MinVal
		res.ColorMax = req.Scene.Aero.MaxVal
	}
	return res, nil
}

func resolveCamera(req RenderRequest) camera.State {
	if req.Preset == ViewCustom && req.Camera != nil {
		return *req.Camera
	}
	cam := camera.DefaultIso()
	if req.Scene != nil && req.Scene.Primary != nil && !req.Scene.Primary.BBox.IsEmpty() {
		cam.FitBBox(req.Scene.Primary.BBox)
	}
	switch req.Preset {
	case ViewTop:
		cam.Snap(camera.PresetTop)
	case ViewFront:
		cam.Snap(camera.PresetFront)
	case ViewSide:
		cam.Snap(camera.PresetRight)
	default:
		cam.Snap(camera.PresetIso)
	}
	return cam
}

func renderQuadView(w, h int, req RenderRequest, dark bool) *image.RGBA {
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	hw := w / 2
	hh := h / 2
	quads := [4]struct {
		preset camera.Preset
		rect   image.Rectangle
	}{
		{camera.PresetTop, image.Rect(0, 0, hw, hh)},
		{camera.PresetFront, image.Rect(hw, 0, w, hh)},
		{camera.PresetRight, image.Rect(0, hh, hw, h)},
		{camera.PresetIso, image.Rect(hw, hh, w, h)},
	}
	for _, q := range quads {
		qw, qh := q.rect.Dx(), q.rect.Dy()
		cam := camera.DefaultIso()
		if req.Scene != nil && req.Scene.Primary != nil && !req.Scene.Primary.BBox.IsEmpty() {
			cam.FitBBox(req.Scene.Primary.BBox)
		}
		cam.Snap(q.preset)
		fb := swrast.NewFramebuffer(qw, qh)
		swrast.Render(fb, req.Scene, swrast.Options{
			Width:        qw,
			Height:       qh,
			Camera:       cam,
			Shading:      req.Shading,
			ColormapName: req.Colormap,
			ShowColorbar: req.ShowColorbar && q.preset == camera.PresetIso,
			ShowMarkers:  req.ShowMarkers,
			ShowTriad:    true,
			SlicePlane:   req.SlicePlane,
			DarkTheme:    dark,
		})
		draw.Draw(out, q.rect, fb.Image, image.Point{}, draw.Src)
	}
	// 1px CAD divider crosshairs
	div := color.RGBA{R: 58, G: 69, B: 86, A: 255}
	for x := 0; x < w; x++ {
		out.SetRGBA(x, hh, div)
	}
	for y := 0; y < h; y++ {
		out.SetRGBA(hw, y, div)
	}
	return out
}
