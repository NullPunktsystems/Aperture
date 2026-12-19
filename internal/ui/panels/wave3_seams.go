package panels

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/draw"
	"image/png"
	"runtime"
	"strings"
	"sync"
	"weak"

	"github.com/NullPunktsystems/santokki/widget"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

type panelTemplateHooks struct {
	mu           sync.Mutex
	onAddPartTpl func()
	onLoopTpl    func()
	addPartClick widget.Clickable
	loopClick    widget.Clickable
}

var (
	vpTplMu  sync.Mutex
	vpTplMap = make(map[weak.Pointer[ViewportPanel]]*panelTemplateHooks)

	lpTplMu  sync.Mutex
	lpTplMap = make(map[weak.Pointer[LoopEditorPanel]]*panelTemplateHooks)
)

func getVPTplHooks(vp *ViewportPanel) *panelTemplateHooks {
	if vp == nil {
		return nil
	}
	wp := weak.Make(vp)
	vpTplMu.Lock()
	h, ok := vpTplMap[wp]
	if !ok {
		h = &panelTemplateHooks{}
		vpTplMap[wp] = h
		runtime.AddCleanup(vp, func(w weak.Pointer[ViewportPanel]) {
			vpTplMu.Lock()
			delete(vpTplMap, w)
			vpTplMu.Unlock()
		}, wp)
	}
	vpTplMu.Unlock()
	return h
}

func getLPTplHooks(lp *LoopEditorPanel) *panelTemplateHooks {
	if lp == nil {
		return nil
	}
	wp := weak.Make(lp)
	lpTplMu.Lock()
	h, ok := lpTplMap[wp]
	if !ok {
		h = &panelTemplateHooks{}
		lpTplMap[wp] = h
		runtime.AddCleanup(lp, func(w weak.Pointer[LoopEditorPanel]) {
			lpTplMu.Lock()
			delete(lpTplMap, w)
			lpTplMu.Unlock()
		}, wp)
	}
	lpTplMu.Unlock()
	return h
}

// SetAddPartTemplateCallback wires the "+ Part" popover's Template Library item to B6's TemplatesPopover.
func SetAddPartTemplateCallback(vp *ViewportPanel, fn func()) {
	if h := getVPTplHooks(vp); h != nil {
		h.mu.Lock()
		h.onAddPartTpl = fn
		h.mu.Unlock()
	}
}

// SetLoopEditorTemplateCallback wires the LoopEditorPanel strip's "Templates" button to B6's TemplatesPopover.
func SetLoopEditorTemplateCallback(lp *LoopEditorPanel, fn func()) {
	if h := getLPTplHooks(lp); h != nil {
		h.mu.Lock()
		h.onLoopTpl = fn
		h.mu.Unlock()
	}
}

// RegisterWave3ViewportSeams wires B4's ThrustPointCAD handles onto B2's shared
// 3D pick/drag/cancel/commit viewport point-handle pipeline (#70, #92).
func RegisterWave3ViewportSeams(vp *ViewportPanel) {
	if vp == nil {
		return
	}
	RegisterViewportPointHandles(vp, func(ctrl *app.Controller) []ViewportPointHandle {
		if ctrl == nil || ctrl.Store == nil {
			return nil
		}
		m := ctrl.Store.Snapshot()
		targets := ThrustPointGizmoTargets(m)
		if len(targets) == 0 {
			return nil
		}
		out := make([]ViewportPointHandle, 0, len(targets))
		for _, t := range targets {
			idx := t.Index
			out = append(out, ViewportPointHandle{
				ID:       t.ID,
				Kind:     "thrust",
				Label:    t.Name,
				Position: t.PositionCAD,
				RadiusPx: 7.5,
				OnPreview: func(pos math3d.Vec3) {
					ApplyThrustPointDrag(ctrl, idx, pos)
				},
				OnCommit: func(_, newPos math3d.Vec3) {
					ApplyThrustPointDrag(ctrl, idx, newPos)
				},
				OnCancel: func(origPos math3d.Vec3) {
					ApplyThrustPointDrag(ctrl, idx, origPos)
				},
			})
		}
		return out
	})
}

func refPlaneViewName(ax RefPlaneAxis) string {
	switch ax {
	case RefPlaneSide:
		return "side"
	case RefPlaneFront:
		return "front"
	default:
		return "top"
	}
}

func parseRefPlaneAxis(view string) RefPlaneAxis {
	switch strings.ToLower(strings.TrimSpace(view)) {
	case "side":
		return RefPlaneSide
	case "front":
		return RefPlaneFront
	default:
		return RefPlaneTop
	}
}

// SyncThreeViewToBundle encodes B2's calibrated 3-view reference planes into B5's
// ProjectBundle ThreeViewOverlayBundle so .aperture save/load preserves them (#89, #87).
func SyncThreeViewToBundle(c *app.Controller) error {
	if c == nil {
		return nil
	}
	tv := GetThreeViewState(c)
	bundle := app.ThreeViewOverlayBundle{
		Visible: tv.CSEUnderlayEnabled,
	}
	for i, pl := range tv.Planes {
		if !pl.Active && pl.Image == nil && strings.TrimSpace(pl.Path) == "" {
			continue
		}
		if pl.Active {
			bundle.Visible = true
		}
		var pngB64 string
		var wPx, hPx int
		if pl.Image != nil {
			b := pl.Image.Bounds()
			wPx, hPx = b.Dx(), b.Dy()
			var buf bytes.Buffer
			if err := png.Encode(&buf, pl.Image); err == nil {
				pngB64 = base64.StdEncoding.EncodeToString(buf.Bytes())
			}
		}
		bundle.Planes = append(bundle.Planes, app.ThreeViewPlane{
			View:          refPlaneViewName(RefPlaneAxis(i)),
			Name:          pl.Path,
			PNGDataBase64: pngB64,
			WidthPx:       wPx,
			HeightPx:      hPx,
			OriginX:       pl.Origin.X,
			OriginY:       pl.Origin.Y,
			OriginZ:       pl.Origin.Z,
			ScaleMPerPx:   pl.MetersPerPixel,
			Opacity:       float64(pl.Opacity),
			Visible:       pl.Active,
		})
	}
	return c.SetThreeViewOverlay(bundle)
}

// SyncThreeViewFromBundle restores B5's ProjectBundle ThreeViewOverlayBundle back into
// B2's calibrated ThreeViewState on project load (#89, #87).
func SyncThreeViewFromBundle(c *app.Controller) {
	if c == nil {
		return
	}
	bundle := c.ThreeViewOverlay()
	var tv ThreeViewState
	tv.CSEUnderlayEnabled = bundle.Visible
	tv.CSEUnderlayOpacity = 0.35
	tv.CSEUnderlayAxis = RefPlaneFront
	for _, pl := range bundle.Planes {
		ax := parseRefPlaneAxis(pl.View)
		cal := RefPlaneCalibration{
			Active:         pl.Visible,
			Path:           pl.Name,
			Opacity:        float32(pl.Opacity),
			Origin:         math3d.Vec3{X: pl.OriginX, Y: pl.OriginY, Z: pl.OriginZ},
			MetersPerPixel: pl.ScaleMPerPx,
			Calibrated:     pl.ScaleMPerPx > 0,
		}
		if cal.Opacity <= 0 {
			cal.Opacity = 0.4
		}
		if pl.PNGDataBase64 != "" {
			if raw, err := base64.StdEncoding.DecodeString(pl.PNGDataBase64); err == nil {
				if img, err := png.Decode(bytes.NewReader(raw)); err == nil {
					b := img.Bounds()
					nrgba := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
					draw.Draw(nrgba, nrgba.Bounds(), img, b.Min, draw.Src)
					cal.Image = nrgba
				}
			}
		}
		tv.Planes[ax] = cal
	}
	SetThreeViewState(c, tv)
}

// SyncAeroFieldMesh pushes a VLM/L3 AeroFieldMesh onto B2's viewport Cp contour overlay (#85).
func SyncAeroFieldMesh(c *app.Controller, fm *aero.AeroFieldMesh) {
	SetActiveAeroFieldMesh(c, fm)
}
