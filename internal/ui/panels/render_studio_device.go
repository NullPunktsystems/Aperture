package panels

import (
	"fmt"
	"image"
	"sync"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"

	"github.com/NullPunktsystems/Aperture/pkg/render/cycles"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/gpuvk"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

// StudioVulkanDevice is the minimal GPU renderer interface shared by Studio and CAD viewports.
// *gpuvk.Renderer implements this interface natively.
type StudioVulkanDevice interface {
	Render(dst *image.RGBA, sc *scene.Scene, opts swrast.Options, sceneVersion uint64) (*image.RGBA, error)
	SetViewportShadingMode(mode gpuvk.ViewportShadingMode)
	PathTraceSampleCount() int
	ResetPathTraceAccum()
	Close() error
}

// SharedVulkanPool manages a single reference-counted Vulkan device shared across
// Studio panels (or attached externally from ViewportPanel) without re-init leaks or double-close.
type SharedVulkanPool struct {
	mu       sync.Mutex
	extMu    *sync.Mutex
	dev      StudioVulkanDevice
	refs     int
	tried    bool
	external bool
	factory  func() (StudioVulkanDevice, error)
}

// NewSharedVulkanPool constructs a ref-counted shared device pool using factory.
func NewSharedVulkanPool(factory func() (StudioVulkanDevice, error)) *SharedVulkanPool {
	return &SharedVulkanPool{factory: factory}
}

// NewExternalSharedVulkanPool wraps an externally owned Vulkan device (e.g. ViewportPanel.vk)
// so Studio shares it safely without re-initializing or closing the foreign device.
func NewExternalSharedVulkanPool(dev StudioVulkanDevice, mu *sync.Mutex) *SharedVulkanPool {
	return &SharedVulkanPool{
		extMu:    mu,
		dev:      dev,
		tried:    true,
		external: true,
	}
}

var defaultStudioVulkanPool = NewSharedVulkanPool(func() (StudioVulkanDevice, error) {
	r, err := gpuvk.New()
	if err != nil {
		return nil, err
	}
	return r, nil
})

// Acquire increments the pool reference count and lazily initializes the shared device once.
func (p *SharedVulkanPool) Acquire() (StudioVulkanDevice, error) {
	if p == nil {
		return nil, nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.refs++
	if p.dev != nil || p.external || p.tried {
		return p.dev, nil
	}
	p.tried = true
	if p.factory == nil {
		return nil, nil
	}
	dev, err := p.factory()
	if err != nil {
		return nil, err
	}
	p.dev = dev
	return p.dev, nil
}

// Release decrements the pool reference count and closes the owned device when refs reaches 0.
func (p *SharedVulkanPool) Release() error {
	if p == nil {
		return nil
	}
	p.mu.Lock()
	if p.refs > 0 {
		p.refs--
	}
	var toClose StudioVulkanDevice
	if p.refs == 0 && !p.external && p.dev != nil {
		toClose = p.dev
		p.dev = nil
		p.tried = false
	}
	p.mu.Unlock()
	if toClose != nil {
		return toClose.Close()
	}
	return nil
}

// WithDevice executes fn under the pool's device lock so concurrent panels serialize GPU access.
func (p *SharedVulkanPool) WithDevice(fn func(dev StudioVulkanDevice) error) error {
	if p == nil || fn == nil {
		return nil
	}
	if p.extMu != nil {
		p.extMu.Lock()
		defer p.extMu.Unlock()
		return fn(p.dev)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return fn(p.dev)
}

// RefCount returns the number of active leases on this pool.
func (p *SharedVulkanPool) RefCount() int {
	if p == nil {
		return 0
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.refs
}

// HasDevice reports whether the pool currently holds an initialized GPU device.
func (p *SharedVulkanPool) HasDevice() bool {
	if p == nil {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.dev != nil
}

func (p *RenderStudioPanel) layoutInlineCyclesOverlay(gtx layout.Context, th *theme.Theme, physW, physH int) {
	snap := p.ctrl.CyclesSnapshot()
	w, h := p.StudioResolution()
	spp := p.StudioSamples()

	scrim := th.Pal.BgCanvas
	scrim.A = 185
	paint.FillShape(gtx.Ops, scrim, clip.Rect{Max: image.Pt(physW, physH)}.Op())

	pad := gtx.Dp(unit.Dp(20))
	cardW := min(max(280, physW-2*pad), gtx.Dp(unit.Dp(960)))
	cardH := min(max(180, physH-2*pad), gtx.Dp(unit.Dp(620)))
	ox := (physW - cardW) / 2
	oy := (physH - cardH) / 2

	off := op.Offset(image.Pt(ox, oy)).Push(gtx.Ops)
	defer off.Pop()

	cgtx := gtx
	cgtx.Constraints = layout.Exact(image.Pt(cardW, cardH))
	components.GlassSurface(cgtx, th, components.GlassOpts{
		Radius:   th.RadiusCard,
		NoShadow: false,
		Padding:  layout.Inset{Left: unit.Dp(12), Right: unit.Dp(12), Top: unit.Dp(10), Bottom: unit.Dp(10)},
	}, func(gtx layout.Context) layout.Dimensions {
		type presetItem struct {
			label  string
			preset cycles.Preset
		}
		presets := [4]presetItem{
			{"Studio Dark", cycles.PresetStudioDark},
			{"Daylight", cycles.PresetHangarDaylight},
			{"Sunset", cycles.PresetTarmacSunset},
			{"X-Ray", cycles.PresetXRayCutaway},
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				children := []layout.FlexChild{
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						lbl := panelLabel(th, fmt.Sprintf("Cycles Studio · %dx%d · %d spp", w, h, spp))
						lbl.TextSize = unit.Sp(13)
						lbl.Font.Weight = font.SemiBold
						lbl.Color = th.Pal.TextPrimary
						lbl.MaxLines = 1
						return lbl.Layout(gtx)
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return layout.Dimensions{} }),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if snap.Running {
							return components.Button(gtx, th, &p.ovCancel, "Cancel", components.ButtonSecondary, components.ButtonCompact, false, func() {
								p.CancelCyclesRender()
							})
						}
						return components.Button(gtx, th, &p.ovRerender, "Re-render", components.ButtonPrimary, components.ButtonCompact, false, func() {
							p.StartCyclesRender()
						})
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.Button(gtx, th, &p.ovClose, "Close", components.ButtonGhost, components.ButtonCompact, false, func() {
							p.ctrl.CloseCyclesOverlay()
						})
					}),
				}
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, children...)
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				presetIdx := 0
				for i, pr := range presets {
					if snap.Preset == pr.preset {
						presetIdx = i
						break
					}
				}
				return components.SegmentedControl(gtx, th,
					[]string{presets[0].label, presets[1].label, presets[2].label, presets[3].label},
					presetIdx,
					p.ovPresets[:],
					components.SegmentedOpts{HeightDp: unit.Dp(22)},
					func(idx int) {
						if idx >= 0 && idx < len(presets) {
							p.SetStudioPreset(presets[idx].preset)
							p.StartCyclesRender()
						}
					},
				)
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				sz := gtx.Constraints.Max
				paint.FillShape(gtx.Ops, th.Pal.BgCanvas, clip.Rect{Max: sz}.Op())
				if snap.Preview != nil {
					if p.ovImgPtr != snap.Preview {
						p.ovImgPtr = snap.Preview
						p.ovImgOp = paint.NewImageOp(snap.Preview)
					}
					ib := snap.Preview.Bounds()
					if ib.Dx() > 0 && ib.Dy() > 0 && sz.X > 0 && sz.Y > 0 {
						sc := min(float32(sz.X)/float32(ib.Dx()), float32(sz.Y)/float32(ib.Dy()))
						dx := (float32(sz.X) - float32(ib.Dx())*sc) * 0.5
						dy := (float32(sz.Y) - float32(ib.Dy())*sc) * 0.5
						imgClip := clip.Rect{Max: sz}.Push(gtx.Ops)
						tr := op.Affine(f32.Affine2D{}.Scale(f32.Point{}, f32.Pt(sc, sc)).Offset(f32.Pt(dx, dy))).Push(gtx.Ops)
						p.ovImgOp.Add(gtx.Ops)
						paint.PaintOp{}.Add(gtx.Ops)
						tr.Pop()
						imgClip.Pop()
					}
				} else {
					msg := snap.Status
					if snap.Err != "" {
						msg = snap.Err
					} else if msg == "" {
						msg = "Ready to render with Blender Cycles"
					}
					layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						lbl := panelLabel(th, msg)
						lbl.TextSize = unit.Sp(13)
						lbl.Color = th.Pal.TextSecondary
						return lbl.Layout(gtx)
					})
				}
				return layout.Dimensions{Size: sz}
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				foot := snap.Status
				col := th.Pal.TextSecondary
				if snap.Err != "" {
					foot = snap.Err
					col = th.Pal.StatusCritical
				}
				lbl := panelLabel(th, foot)
				lbl.TextSize = unit.Sp(12)
				lbl.Font.Typeface = font.Typeface("monospace")
				lbl.Color = col
				lbl.MaxLines = 1
				return lbl.Layout(gtx)
			}),
		)
	})
}
