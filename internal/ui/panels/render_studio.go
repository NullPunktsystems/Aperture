package panels

import (
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/manifest"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/render/cycles"
	"github.com/NullPunktsystems/Gongjang-core/pkg/fastpng"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/appbase"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/filedialog"
	corestudio "github.com/NullPunktsystems/Gongjang-core/pkg/ui/studio"
	corevp "github.com/NullPunktsystems/Gongjang-core/pkg/ui/viewport"
)

// Shared Vulkan device pool aliases backed by Gongjang-core/pkg/ui/viewport.
type (
	StudioVulkanDevice = corevp.StudioVulkanDevice
	SharedVulkanPool   = corevp.SharedVulkanPool
)

var (
	NewSharedVulkanPool         = corevp.NewSharedVulkanPool
	NewExternalSharedVulkanPool = corevp.NewExternalSharedVulkanPool
)

type apertureStudioHost struct {
	ctrl *app.Controller
}

func (h *apertureStudioHost) Scene() *scene.Scene {
	if h.ctrl == nil {
		return nil
	}
	return h.ctrl.Scene()
}

func (h *apertureStudioHost) SceneWithFocus(sc *scene.Scene) *scene.Scene {
	if h.ctrl == nil || sc == nil {
		return sc
	}
	return h.ctrl.SceneWithFocus(sc)
}

func (h *apertureStudioHost) SceneVersion() uint64 {
	if h.ctrl == nil {
		return 0
	}
	return h.ctrl.SceneVersion()
}

func (h *apertureStudioHost) StudioRenderAllowed() bool {
	return evalgate.Allows(evalgate.FeatureStudioRender)
}

func (h *apertureStudioHost) NotifyLicenseRequired(scope, message string) {
	if h.ctrl != nil {
		h.ctrl.NotifyLicenseRequired(scope, message)
	}
}

func (h *apertureStudioHost) RequestLicenseModal() {
	if h.ctrl != nil {
		h.ctrl.RequestLicenseModal()
	}
}

func (h *apertureStudioHost) IsCyclesOverlayOpen() bool {
	return h.ctrl != nil && h.ctrl.IsCyclesOverlayOpen()
}

func (h *apertureStudioHost) CloseCyclesOverlay() {
	if h.ctrl != nil {
		h.ctrl.CloseCyclesOverlay()
	}
}

func (h *apertureStudioHost) CyclesSnapshot() corestudio.CyclesSnapshot {
	if h.ctrl == nil {
		return corestudio.CyclesSnapshot{}
	}
	s := h.ctrl.CyclesSnapshot()
	return corestudio.CyclesSnapshot{
		Running:  s.Running,
		PresetID: string(s.Preset),
		Preview:  s.Preview,
		Status:   s.Status,
		Err:      s.Err,
	}
}

func (h *apertureStudioHost) StartCyclesRender(cfg corestudio.RenderConfig) {
	if h.ctrl == nil {
		return
	}
	h.ctrl.StartStudioCyclesRender(app.StudioRenderConfig{
		Preset:    cycles.Preset(cfg.PresetID),
		Width:     cfg.Width,
		Height:    cfg.Height,
		Samples:   cfg.Samples,
		Camera:    cfg.Camera,
		HasCamera: cfg.HasCamera,
		Denoise:   cfg.Denoise,
	})
}

func (h *apertureStudioHost) CancelCyclesRender() {
	if h.ctrl != nil {
		h.ctrl.CancelCyclesRender()
	}
}

func (h *apertureStudioHost) TurntableSnapshot() corestudio.TurntableSnapshot {
	if h.ctrl == nil {
		return corestudio.TurntableSnapshot{}
	}
	s := h.ctrl.StudioTurntableSnapshot()
	return corestudio.TurntableSnapshot{
		Running:     s.Running,
		Frame:       s.Frame,
		TotalFrames: s.TotalFrames,
	}
}

func (h *apertureStudioHost) StartTurntableExport(cfg corestudio.TurntableConfig) {
	if h.ctrl == nil {
		return
	}
	tCfg := app.DefaultStudioTurntableConfig()
	tCfg.Preset = cycles.Preset(cfg.PresetID)
	tCfg.Width = cfg.Width
	tCfg.Height = cfg.Height
	tCfg.Samples = cfg.Samples
	tCfg.FPS = cfg.FPS
	tCfg.Camera = cfg.Camera
	tCfg.HasCamera = cfg.HasCamera
	tCfg.OutPath = cfg.OutPath
	h.ctrl.StartStudioTurntableExport(tCfg)
}

func (h *apertureStudioHost) CancelTurntableExport() {
	if h.ctrl != nil {
		h.ctrl.CancelStudioTurntableExport()
	}
}

func (h *apertureStudioHost) FinishPresets() []corestudio.FinishPreset {
	all := manifest.Liveries()
	out := make([]corestudio.FinishPreset, len(all))
	for i, l := range all {
		out[i] = corestudio.FinishPreset{ID: l.ID, Label: l.Label}
	}
	return out
}

func (h *apertureStudioHost) ActiveFinish() (string, string) {
	if h.ctrl == nil || h.ctrl.ActiveLivery == nil {
		return "", ""
	}
	return h.ctrl.ActiveLivery.ID, h.ctrl.ActiveLivery.Name
}

func (h *apertureStudioHost) ApplyFinishPreset(id string) {
	if h.ctrl != nil {
		h.ctrl.ApplyLiveryPreset(id)
	}
}

func (h *apertureStudioHost) LightingPresets() [4]corestudio.LightingPreset {
	return [4]corestudio.LightingPreset{
		{ID: string(cycles.PresetStudioDark), Label: "Studio Dark"},
		{ID: string(cycles.PresetHangarDaylight), Label: "Daylight"},
		{ID: "sunset_flight", Label: "Sunset"},
		{ID: string(cycles.PresetXRayCutaway), Label: "X-Ray"},
	}
}

func (h *apertureStudioHost) ExportFilePrefix() string { return "aperture" }

func (h *apertureStudioHost) LogConsole(tag, format string, args ...any) {
	if h.ctrl != nil {
		h.ctrl.LogConsole(tag, format, args...)
	}
}

func (h *apertureStudioHost) PushToast(level appbase.ToastSeverity, message string, ttl time.Duration) {
	if h.ctrl != nil {
		h.ctrl.PushToast(level, message, ttl)
	}
}

func (h *apertureStudioHost) MarkDirty() {
	if h.ctrl != nil {
		h.ctrl.MarkDirty(app.DirtyLayout)
	}
}

// RenderStudioPanel adapts Gongjang-core/pkg/ui/studio.Panel to Aperture's Controller.
type RenderStudioPanel struct {
	*corestudio.Panel
	ctrl        *app.Controller
	liveRT      bool
	renderMu    sync.Mutex
	lastImg     *image.RGBA
	lastSaveMsg string
}

// NewRenderStudioPanel constructs the dedicated Studio render viewport panel.
func NewRenderStudioPanel(ctrl *app.Controller) *RenderStudioPanel {
	core := corestudio.NewPanel(&apertureStudioHost{ctrl: ctrl})
	core.SaveFileFunc = func(title, defaultName, filterLabel, pattern string) (string, error) {
		return pickSaveFile(title, defaultName, filterLabel, pattern)
	}
	return &RenderStudioPanel{Panel: core, ctrl: ctrl}
}

func (p *RenderStudioPanel) SetLiveRT(on bool) {
	if p == nil || p.Panel == nil {
		return
	}
	p.Panel.SetLiveRT(on)
	p.liveRT = p.Panel.LiveRT()
}

func (p *RenderStudioPanel) StudioResolution() (int, int)        { return p.Panel.Resolution() }
func (p *RenderStudioPanel) SetStudioResolution(w, h int) bool   { return p.Panel.SetResolution(w, h) }
func (p *RenderStudioPanel) StudioSamples() int                  { return p.Panel.Samples() }
func (p *RenderStudioPanel) SetStudioSamples(spp int) bool       { return p.Panel.SetSamples(spp) }
func (p *RenderStudioPanel) StudioPreset() cycles.Preset         { return cycles.Preset(p.Panel.PresetID()) }
func (p *RenderStudioPanel) SetStudioPreset(id cycles.Preset)    { p.Panel.SetPresetID(string(id)) }
func (p *RenderStudioPanel) StudioCamera() camera.State          { return p.Panel.Camera() }
func (p *RenderStudioPanel) SetStudioCamera(c camera.State) bool { return p.Panel.SetCamera(c) }
func (p *RenderStudioPanel) StartStudioCyclesRender()            { p.Panel.StartCyclesRender() }
func (p *RenderStudioPanel) StartStudioTurntableExport(o string) { p.Panel.StartTurntableExport(o) }

func (p *RenderStudioPanel) saveSnapshotPNG() {
	p.renderMu.Lock()
	var img *image.RGBA
	if p.lastImg != nil {
		img = image.NewRGBA(p.lastImg.Bounds())
		copy(img.Pix, p.lastImg.Pix)
	}
	p.renderMu.Unlock()
	if img == nil {
		if p.ctrl != nil {
			p.ctrl.LogConsole("STUDIO", "No rendered Studio frame available to save")
			p.ctrl.PushToast(appbase.ToastWarning, "No rendered Studio frame available to save", 3*time.Second)
		}
		return
	}
	defaultName := fmt.Sprintf("aperture_studio_%s.png", time.Now().Format("20060102_150405"))
	go func() {
		outPath, err := pickSaveFile("Save Studio Render (PNG)", defaultName, "PNG Image (*.png)", "*.png")
		if err != nil {
			if err == filedialog.ErrCanceled {
				return
			}
			if p.ctrl != nil {
				p.ctrl.LogConsole("STUDIO", "Save PNG failed: %v", err)
				p.ctrl.PushToast(appbase.ToastError, fmt.Sprintf("Save PNG failed: %v", err), 5*time.Second)
			}
			return
		}
		outPath = strings.TrimSpace(outPath)
		if outPath == "" {
			return
		}
		outPath = filedialog.EnforceSaveExtension(outPath, "*.png")
		f, err := os.Create(outPath)
		if err != nil {
			if p.ctrl != nil {
				p.ctrl.PushToast(appbase.ToastError, fmt.Sprintf("Save PNG failed: %v", err), 5*time.Second)
			}
			return
		}
		encErr := fastpng.Encode(f, img)
		closeErr := f.Close()
		if encErr != nil || closeErr != nil {
			if p.ctrl != nil {
				p.ctrl.PushToast(appbase.ToastError, "Failed to encode Studio PNG", 5*time.Second)
			}
			return
		}
		p.renderMu.Lock()
		p.lastSaveMsg = outPath
		p.renderMu.Unlock()
		if p.ctrl != nil {
			p.ctrl.LogConsole("STUDIO", "Saved Studio render PNG to %s", filepath.Base(outPath))
			p.ctrl.PushToast(appbase.ToastSuccess, fmt.Sprintf("Saved %s", filepath.Base(outPath)), 4*time.Second)
		}
	}()
}
