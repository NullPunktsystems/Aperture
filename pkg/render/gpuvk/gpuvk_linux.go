//go:build linux && cgo

package gpuvk

/*
#cgo pkg-config: vulkan
#include "vk_engine.h"
#include <stdlib.h>
*/
import "C"

import (
	_ "embed"
	"fmt"
	"image"
	"math"
	"runtime"
	"sync"
	"unsafe"

	"github.com/cinderflaer/aperture/pkg/render/pick"
	"github.com/cinderflaer/aperture/pkg/render/scene"
	"github.com/cinderflaer/aperture/pkg/render/swrast"
)

//go:embed shaders/bg.vert.spv
var spvBgVert []byte

//go:embed shaders/bg.frag.spv
var spvBgFrag []byte

//go:embed shaders/mesh.vert.spv
var spvMeshVert []byte

//go:embed shaders/mesh.frag.spv
var spvMeshFrag []byte

//go:embed shaders/line.vert.spv
var spvLineVert []byte

//go:embed shaders/line.frag.spv
var spvLineFrag []byte

//go:embed shaders/pick.vert.spv
var spvPickVert []byte

//go:embed shaders/pick.frag.spv
var spvPickFrag []byte

// Renderer manages a hardware Vulkan offscreen 4x MSAA rendering pipeline.
// All methods are safe for concurrent use (serialized under mu).
type Renderer struct {
	mu         sync.Mutex
	eng        *C.VkEngine
	deviceName string
	driverInfo string
	samples    int

	meshCacheValid bool
	meshKey        meshCacheKey
	gridCenter     [3]float32
	wireColor      [4]float32

	lastFrameValid bool
	lastParams     C.VkFrameParams
}

var (
	availOnce sync.Once
	availOK   bool
)

// Available reports whether a hardware Vulkan 1.2+ device can be initialized on this host.
func Available() bool {
	availOnce.Do(func() {
		r, err := New()
		if err == nil && r != nil {
			availOK = true
			_ = r.Close()
		}
	})
	return availOK
}

// New initializes a pure Hardware Vulkan renderer, preferring discrete GPUs
// (e.g. AMD Radeon RX 9060 XT / RADV) over integrated or software devices.
func New() (*Renderer, error) {
	if unsafe.Sizeof(gpuVertex{}) != unsafe.Sizeof(C.VkMeshVertex{}) {
		return nil, fmt.Errorf("gpuvk: vertex struct size mismatch (%d vs %d)",
			unsafe.Sizeof(gpuVertex{}), unsafe.Sizeof(C.VkMeshVertex{}))
	}
	if unsafe.Sizeof(lineVertex{}) != unsafe.Sizeof(C.VkLineVertex{}) {
		return nil, fmt.Errorf("gpuvk: line vertex struct size mismatch (%d vs %d)",
			unsafe.Sizeof(lineVertex{}), unsafe.Sizeof(C.VkLineVertex{}))
	}

	var pinner runtime.Pinner
	defer pinner.Unpin()
	pinBytes := func(b []byte) (*C.uint32_t, C.size_t) {
		pinner.Pin(&b[0])
		return (*C.uint32_t)(unsafe.Pointer(&b[0])), C.size_t(len(b))
	}

	var blobs C.VkShaderBlobs
	blobs.bgVert, blobs.bgVertSize = pinBytes(spvBgVert)
	blobs.bgFrag, blobs.bgFragSize = pinBytes(spvBgFrag)
	blobs.meshVert, blobs.meshVertSize = pinBytes(spvMeshVert)
	blobs.meshFrag, blobs.meshFragSize = pinBytes(spvMeshFrag)
	blobs.lineVert, blobs.lineVertSize = pinBytes(spvLineVert)
	blobs.lineFrag, blobs.lineFragSize = pinBytes(spvLineFrag)
	blobs.pickVert, blobs.pickVertSize = pinBytes(spvPickVert)
	blobs.pickFrag, blobs.pickFragSize = pinBytes(spvPickFrag)

	var errBuf [256]C.char
	eng := C.vk_engine_create(&blobs, &errBuf[0], C.size_t(len(errBuf)))
	if eng == nil {
		return nil, fmt.Errorf("%w: %s", ErrUnavailable, C.GoString(&errBuf[0]))
	}

	return &Renderer{
		eng:        eng,
		deviceName: C.GoString(C.vk_engine_device_name(eng)),
		driverInfo: C.GoString(C.vk_engine_driver_info(eng)),
		samples:    int(C.vk_engine_sample_count(eng)),
	}, nil
}

// DeviceName returns the active Vulkan physical device name (e.g. "AMD Radeon RX 9060 XT (RADV GFX1200)").
func (r *Renderer) DeviceName() string {
	if r == nil {
		return ""
	}
	return r.deviceName
}

// DriverInfo returns the Vulkan API version, driver version, and MSAA sample count.
func (r *Renderer) DriverInfo() string {
	if r == nil {
		return ""
	}
	return r.driverInfo
}

// StatusLabel returns a concise status-bar label for the IDE chrome.
func (r *Renderer) StatusLabel() string {
	if r == nil || r.deviceName == "" {
		return ""
	}
	return fmt.Sprintf("Vulkan: %s (%dx MSAA)", r.deviceName, r.samples)
}

// Render renders s into dst (reusing dst if its dimensions match opts.Width x opts.Height)
// using hardware Vulkan 4x MSAA, then overlays 2D HUD elements (markers, triad, colorbar).
// Passing a monotonic sceneVersion avoids re-uploading vertex buffers on camera-only frames.
func (r *Renderer) Render(dst *image.RGBA, s *scene.Scene, opts swrast.Options, sceneVersion uint64) (*image.RGBA, error) {
	if r == nil {
		return nil, ErrUnavailable
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.eng == nil {
		return nil, ErrUnavailable
	}

	w, h := opts.Width, opts.Height
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	out := ensureRGBA(dst, w, h)

	// Upload scene VBOs only when sceneVersion or shading/selection/theme/livery changes.
	var selComp uint32
	var hasLiv, hasAero bool
	if s != nil {
		selComp = s.SelectedComp
		hasLiv = s.Livery != nil
		hasAero = s.Aero != nil && len(s.Aero.Values) > 0
	}
	key := meshCacheKey{
		sceneVersion: sceneVersion,
		shading:      opts.Shading,
		selectedComp: selComp,
		darkTheme:    opts.DarkTheme,
		hasLivery:    hasLiv,
		hasAero:      hasAero,
		colormapName: opts.ColormapName,
	}
	if !r.meshCacheValid || r.meshKey != key || sceneVersion == 0 {
		geom := buildSceneGeometry(s, opts)
		if err := r.uploadSceneLocked(&geom); err != nil {
			return nil, err
		}
		r.gridCenter = geom.gridCenter
		r.wireColor = geom.wireColor
		r.meshKey = key
		r.meshCacheValid = true
	}

	// Upload gizmo vertices (tiny mesh; camera-distance scaled)
	var gizmoVerts, gizmoPickVerts []gpuVertex
	if s != nil && s.Gizmo != nil && s.Gizmo.Visible {
		gizmoVerts = buildGizmoVerts(s.Gizmo, opts.Camera, false)
		gizmoPickVerts = buildGizmoVerts(s.Gizmo, opts.Camera, true)
	}
	if err := r.uploadGizmoLocked(gizmoVerts, gizmoPickVerts); err != nil {
		return nil, err
	}

	// Build frame push-constant parameters
	aspect := float64(w) / float64(h)
	vp := opts.Camera.ViewProj(aspect)
	eye := opts.Camera.Eye()

	var params C.VkFrameParams
	params.width = C.int(w)
	params.height = C.int(h)
	for i := 0; i < 16; i++ {
		params.mvp[i] = C.float(vp[i])
	}
	params.eyePos[0] = C.float(eye.X)
	params.eyePos[1] = C.float(eye.Y)
	params.eyePos[2] = C.float(eye.Z)
	params.eyePos[3] = C.float(r.gridCenter[2])

	if opts.SlicePlane != nil {
		params.sliceEnabled = 1
		params.slicePlane[0] = C.float(opts.SlicePlane[0])
		params.slicePlane[1] = C.float(opts.SlicePlane[1])
		params.slicePlane[2] = C.float(opts.SlicePlane[2])
		params.slicePlane[3] = C.float(opts.SlicePlane[3])
	}

	for i := 0; i < 4; i++ {
		params.wireColor[i] = C.float(r.wireColor[i])
	}

	// Pitch-responsive aesthetic horizon position in normalized screen Y [0..1]
	horizonY := float32(0.42 - 0.32*math.Sin(opts.Camera.PitchRad))
	if horizonY < 0.16 {
		horizonY = 0.16
	} else if horizonY > 0.78 {
		horizonY = 0.78
	}
	if opts.DarkTheme {
		params.darkTheme = 1
		// Rich deep charcoal studio backdrop with subtle atmospheric slate horizon glow
		params.bgTop = [4]C.float{28.0 / 255.0, 33.0 / 255.0, 42.0 / 255.0, C.float(horizonY)}
		params.bgMid = [4]C.float{54.0 / 255.0, 63.0 / 255.0, 77.0 / 255.0, 1.0}
		params.bgBot = [4]C.float{20.0 / 255.0, 24.0 / 255.0, 31.0 / 255.0, C.float(aspect)}
	} else {
		params.darkTheme = 0
		// Daylight atmospheric blue sky -> pale horizon haze -> neutral studio tarmac
		params.bgTop = [4]C.float{72.0 / 255.0, 128.0 / 255.0, 196.0 / 255.0, C.float(horizonY)}
		params.bgMid = [4]C.float{222.0 / 255.0, 234.0 / 255.0, 246.0 / 255.0, 0.0}
		params.bgBot = [4]C.float{148.0 / 255.0, 158.0 / 255.0, 170.0 / 255.0, C.float(aspect)}
	}
	params.gridCenter[0] = C.float(r.gridCenter[0])
	params.gridCenter[1] = C.float(r.gridCenter[1])
	params.gridCenter[2] = C.float(r.gridCenter[2])
	params.gridCenter[3] = 1.0

	if opts.Shading == swrast.ShadingColormap && hasAero {
		params.colormapID = C.int(colormapID(opts.ColormapName))
	}
	if opts.Shading == swrast.ShadingWireframeHLR {
		params.hasWire = 1
	}
	if opts.Shading == swrast.ShadingXRay {
		params.skipTranslucentPick = 1
	}

	var pinner runtime.Pinner
	pinner.Pin(&out.Pix[0])
	rc := C.vk_engine_render(r.eng, &params, (*C.uint8_t)(unsafe.Pointer(&out.Pix[0])))
	pinner.Unpin()
	if rc != 0 {
		return nil, fmt.Errorf("gpuvk: vk_engine_render failed (%d)", int(rc))
	}

	r.lastParams = params
	r.lastFrameValid = true

	// Overlay crisp 2D HUD elements (CG/NP markers, control points, bottom-left triad, Cp/RCS colorbar)
	drawHUD(out, s, opts)
	return out, nil
}

// PickAt performs a lazy hardware R32_UINT pick pass for the most recently
// rendered frame and returns (componentID, panelID) at pixel (x, y).
func (r *Renderer) PickAt(x, y int) (uint32, uint32) {
	if r == nil {
		return 0, 0
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.eng == nil || !r.lastFrameValid {
		return 0, 0
	}
	var id C.uint32_t
	if C.vk_engine_pick(r.eng, &r.lastParams, C.int(x), C.int(y), &id) != 0 {
		return 0, 0
	}
	return pick.DecodePickID(uint32(id))
}

// PickRect performs a single hardware R32_UINT pick pass for the most recently
// rendered frame and reads back all encoded pick IDs within [x0..x1, y0..y1].
func (r *Renderer) PickRect(x0, y0, x1, y1 int) ([]uint32, int, int) {
	if r == nil {
		return nil, 0, 0
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.eng == nil || !r.lastFrameValid {
		return nil, 0, 0
	}
	w := int(r.lastParams.width)
	h := int(r.lastParams.height)
	if w < 1 || h < 1 {
		return nil, 0, 0
	}
	if x0 > x1 {
		x0, x1 = x1, x0
	}
	if y0 > y1 {
		y0, y1 = y1, y0
	}
	if x0 < 0 {
		x0 = 0
	}
	if y0 < 0 {
		y0 = 0
	}
	if x1 >= w {
		x1 = w - 1
	}
	if y1 >= h {
		y1 = h - 1
	}
	rw := x1 - x0 + 1
	rh := y1 - y0 + 1
	if rw <= 0 || rh <= 0 {
		return nil, 0, 0
	}
	buf := make([]uint32, rw*rh)
	var pinner runtime.Pinner
	pinner.Pin(&buf[0])
	rc := C.vk_engine_pick_rect(r.eng, &r.lastParams, C.int(x0), C.int(y0), C.int(rw), C.int(rh), (*C.uint32_t)(unsafe.Pointer(&buf[0])))
	pinner.Unpin()
	if rc != 0 {
		return nil, 0, 0
	}
	return buf, rw, rh
}

// Close releases all Vulkan device resources cleanly.
func (r *Renderer) Close() error {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.eng != nil {
		C.vk_engine_destroy(r.eng)
		r.eng = nil
	}
	return nil
}

func (r *Renderer) uploadSceneLocked(g *builtSceneGeometry) error {
	var pinner runtime.Pinner
	defer pinner.Unpin()

	pinMesh := func(s []gpuVertex) (*C.VkMeshVertex, C.size_t) {
		if len(s) == 0 {
			return nil, 0
		}
		pinner.Pin(&s[0])
		return (*C.VkMeshVertex)(unsafe.Pointer(&s[0])), C.size_t(len(s))
	}
	pinLine := func(s []lineVertex) (*C.VkLineVertex, C.size_t) {
		if len(s) == 0 {
			return nil, 0
		}
		pinner.Pin(&s[0])
		return (*C.VkLineVertex)(unsafe.Pointer(&s[0])), C.size_t(len(s))
	}

	opPtr, opN := pinMesh(g.opaqueVerts)
	wiPtr, wiN := pinMesh(g.wireVerts)
	trPtr, trN := pinMesh(g.translucentVerts)
	grPtr, grN := pinLine(g.gridLines)
	ovPtr, ovN := pinLine(g.overlayLines)

	if rc := C.vk_engine_upload_scene(r.eng, opPtr, opN, wiPtr, wiN, trPtr, trN, grPtr, grN, ovPtr, ovN); rc != 0 {
		return fmt.Errorf("gpuvk: vk_engine_upload_scene failed (%d)", int(rc))
	}
	return nil
}

func (r *Renderer) uploadGizmoLocked(vis, pickVerts []gpuVertex) error {
	var pinner runtime.Pinner
	defer pinner.Unpin()

	pinMesh := func(s []gpuVertex) (*C.VkMeshVertex, C.size_t) {
		if len(s) == 0 {
			return nil, 0
		}
		pinner.Pin(&s[0])
		return (*C.VkMeshVertex)(unsafe.Pointer(&s[0])), C.size_t(len(s))
	}
	vPtr, vN := pinMesh(vis)
	pPtr, pN := pinMesh(pickVerts)
	if rc := C.vk_engine_upload_gizmo(r.eng, vPtr, vN, pPtr, pN); rc != 0 {
		return fmt.Errorf("gpuvk: vk_engine_upload_gizmo failed (%d)", int(rc))
	}
	return nil
}
