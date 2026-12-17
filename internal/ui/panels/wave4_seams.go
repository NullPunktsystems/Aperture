package panels

import (
	"math"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	cadimport "github.com/NullPunktsystems/Aperture/pkg/cad/import"
	structlayout "github.com/NullPunktsystems/Aperture/pkg/structures/layout"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func isFiniteVec3W4(v math3d.Vec3) bool {
	return !math.IsNaN(v.X) && !math.IsInf(v.X, 0) &&
		!math.IsNaN(v.Y) && !math.IsInf(v.Y, 0) &&
		!math.IsNaN(v.Z) && !math.IsInf(v.Z, 0)
}

// ConvertReferenceEnvelopes adapts D2 imported STEP/STL Keep-In/Keep-Out envelopes
// into D6 PackagingCheckPanel ReferenceEnvelope structs with finite-value filtering.
func ConvertReferenceEnvelopes(in []*cadimport.ReferenceEnvelope) []structlayout.ReferenceEnvelope {
	if len(in) == 0 {
		return nil
	}
	out := make([]structlayout.ReferenceEnvelope, 0, len(in))
	for _, env := range in {
		if env == nil {
			continue
		}
		if !isFiniteVec3W4(env.Bounds.Min) || !isFiniteVec3W4(env.Bounds.Max) {
			continue
		}
		name := env.Name
		if name == "" {
			name = env.ID
		}
		kind := structlayout.EnvelopeKeepOut
		if env.Kind == cadimport.EnvelopeKeepIn {
			kind = structlayout.EnvelopeKeepIn
		}
		var tris [][3]math3d.Vec3
		if len(env.Triangles) > 0 {
			tris = make([][3]math3d.Vec3, 0, len(env.Triangles))
			for _, t := range env.Triangles {
				if isFiniteVec3W4(t.A) && isFiniteVec3W4(t.B) && isFiniteVec3W4(t.C) {
					tris = append(tris, [3]math3d.Vec3{t.A, t.B, t.C})
				}
			}
		}
		out = append(out, structlayout.ReferenceEnvelope{
			Name:      name,
			Kind:      kind,
			BoundsMin: env.Bounds.Min,
			BoundsMax: env.Bounds.Max,
			Triangles: tris,
		})
	}
	return out
}

// SyncReferenceEnvelopesToPackaging bridges D2 ReferenceEnvelopesSnapshot into D6
// PackagingCheckPanel so Keep-In/Keep-Out volumes participate in bay clearance checks.
func SyncReferenceEnvelopesToPackaging(ctrl *app.Controller, pkgPanel *PackagingCheckPanel) int {
	if ctrl == nil || pkgPanel == nil {
		return 0
	}
	converted := ConvertReferenceEnvelopes(ctrl.ReferenceEnvelopesSnapshot())
	pkgPanel.SetReferenceEnvelopes(converted)
	return len(converted)
}

// AttachSharedStudioVulkan binds ViewportPanel's initialized Vulkan renderer into
// RenderStudioPanel via NewExternalSharedVulkanPool so Studio shares the single GPU
// device without re-initialization leaks or double-close.
func AttachSharedStudioVulkan(vp *ViewportPanel, studio *RenderStudioPanel) bool {
	if vp == nil || studio == nil {
		return false
	}
	vp.renderMu.Lock()
	vk := vp.vk
	vp.renderMu.Unlock()
	if vk == nil {
		return false
	}
	studio.AttachSharedVulkan(vk, &vp.renderMu)
	return true
}
