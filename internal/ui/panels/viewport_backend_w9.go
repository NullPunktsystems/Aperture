package panels

import (
	"strings"

	"github.com/NullPunktsystems/Gongjang-core/pkg/render/gpuvk"
	corevp "github.com/NullPunktsystems/Gongjang-core/pkg/ui/viewport"
)

// Canonical viewport renderer backend identifiers (#149).
const (
	ViewportBackendVulkan = corevp.ViewportBackendVulkan
	ViewportBackendMetal  = corevp.ViewportBackendMetal
	ViewportBackendD3D11  = corevp.ViewportBackendD3D11
	ViewportBackendSWRast = corevp.ViewportBackendSWRast

	envViewportRenderBackend = "NULLPUNKT_RENDER_BACKEND"
	defaultSWRastLabel       = "CPU: swrast (SSAA)"
)

type (
	ViewportBackend           = corevp.ViewportBackend
	ViewportBackendFactory    = corevp.ViewportBackendFactory
	ViewportBackendResolution = corevp.ViewportBackendResolution
)

var (
	DefaultViewportBackendFactory = corevp.DefaultViewportBackendFactory
	ResolveViewportBackend        = corevp.ResolveViewportBackend
)

type fallbackReporter interface {
	IsFallback() bool
}

func isBackendFallback(b ViewportBackend) bool {
	if b == nil {
		return true
	}
	if r, ok := b.(fallbackReporter); ok {
		return r.IsFallback()
	}
	return false
}

// ActiveBackendID returns the canonical identifier ("vulkan", "metal", "d3d11",
// or "swrast") of the renderer currently bound to ViewportPanel.
func (p *ViewportPanel) ActiveBackendID() string {
	if p == nil {
		return ViewportBackendSWRast
	}
	p.renderMu.Lock()
	defer p.renderMu.Unlock()
	if p.activeBackendLocked() == nil || p.backendID == "" {
		return ViewportBackendSWRast
	}
	return p.backendID
}

// SetViewportBackend swaps the active ViewportBackend on ViewportPanel, closing
// any previously owned backend and invalidating the frame cache.
func (p *ViewportPanel) SetViewportBackend(backend ViewportBackend, backendID string) error {
	if p == nil {
		return nil
	}
	p.renderMu.Lock()
	defer p.renderMu.Unlock()
	err := p.closeBackendLocked()
	p.vkTried = true
	p.backend = backend
	p.backendID = backendID
	if vk, ok := backend.(*gpuvk.Renderer); ok {
		p.vk = vk
	} else {
		p.vk = nil
	}
	p.cacheValid = false
	if p.ctrl != nil {
		lbl := defaultSWRastLabel
		if backend != nil {
			if s := strings.TrimSpace(backend.StatusLabel()); s != "" {
				lbl = s
			}
		}
		p.ctrl.RenderBackendLabel = p.ctrl.FormatRenderBackendLabel(lbl)
	}
	return err
}

func (p *ViewportPanel) activeBackendLocked() ViewportBackend {
	if p.backend != nil {
		if p.backendID == ViewportBackendVulkan && p.vk == nil {
			return nil
		}
		return p.backend
	}
	if p.vk != nil {
		return p.vk
	}
	return nil
}

func (p *ViewportPanel) closeBackendLocked() error {
	var err error
	if p.backend != nil {
		if !(p.backendID == ViewportBackendVulkan && p.vk == nil) {
			err = p.backend.Close()
		}
		p.backend = nil
		p.vk = nil
		p.backendID = ""
		return err
	}
	if p.vk != nil {
		err = p.vk.Close()
		p.vk = nil
		p.backendID = ""
		return err
	}
	p.backendID = ""
	return nil
}
