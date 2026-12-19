package app

import (
	"sync/atomic"
	"unsafe"
)

// TelemetryRing is a wait-free Single-Producer Single-Consumer circular buffer.
type TelemetryRing struct {
	buf   []TelemetryFrame
	mask  uint64
	_pad0 [56]byte
	head  atomic.Uint64
	_pad1 [56]byte
	tail  atomic.Uint64
}

// NewTelemetryRing creates a ring buffer with power-of-two capacity (default 4096).
// Backing storage (~4.3 MB at 4096 frames) is allocated lazily on the first Push
// so idle/CAD sessions do not retain flight-telemetry buffers in heap.
func NewTelemetryRing(pow2Cap int) *TelemetryRing {
	capN := 4096
	if pow2Cap >= 16 && (pow2Cap&(pow2Cap-1)) == 0 {
		capN = pow2Cap
	}
	return &TelemetryRing{
		mask: uint64(capN - 1),
	}
}

// Push writes a frame from the 6-DOF producer goroutine without blocking.
// Returns false if the ring is full (oldest unread frames preserved).
func (r *TelemetryRing) Push(f TelemetryFrame) bool {
	if r == nil {
		return false
	}
	h := r.head.Load()
	t := r.tail.Load()
	if h-t > r.mask {
		return false
	}
	if r.buf == nil {
		r.buf = make([]TelemetryFrame, r.mask+1)
	}
	r.buf[h&r.mask] = f
	r.head.Store(h + 1)
	return true
}

// Pop reads the next available frame from the UI consumer goroutine.
func (r *TelemetryRing) Pop() (TelemetryFrame, bool) {
	if r == nil {
		return TelemetryFrame{}, false
	}
	t := r.tail.Load()
	h := r.head.Load()
	if t == h {
		return TelemetryFrame{}, false
	}
	f := r.buf[t&r.mask]
	r.tail.Store(t + 1)
	return f, true
}

// Reset drops the backing telemetry buffer so memory can be reclaimed on Close/reset.
func (r *TelemetryRing) Reset() {
	if r == nil {
		return
	}
	r.head.Store(0)
	r.tail.Store(0)
	r.buf = nil
}

// Close cancels background work and evicts per-Controller entries from all
// package-level sidecar stores so the Controller and its 3D scene/TDP caches
// can be reclaimed by the Go garbage collector without retention leaks.
func (c *Controller) Close() {
	if c == nil {
		return
	}
	c.CancelBackgroundRefresh()
	c.CloseIntentBridge()

	aeroSweepMu.Lock()
	delete(aeroSweepSessions, c)
	aeroSweepMu.Unlock()

	studioStateMu.Lock()
	delete(studioStateMap, c)
	studioStateMu.Unlock()

	liveMassMu.Lock()
	delete(liveMassStore, c)
	liveMassMu.Unlock()

	modelHealthMu.Lock()
	delete(modelHealthStore, c)
	modelHealthMu.Unlock()

	cadInteropStore.Delete(c)
	wave4AppStore.Delete(c)
	wave5AppStore.Delete(c)
	wave6AppStore.Delete(c)
	intentBridges.Delete(c)

	if v, ok := bgPhysicsCoalescers.LoadAndDelete(uintptr(unsafe.Pointer(c))); ok {
		b := v.(*bgPhysicsCoalescer)
		b.mu.Lock()
		if b.timer != nil {
			b.timer.Stop()
			b.timer = nil
		}
		b.mu.Unlock()
	}

	c.ReleaseSceneAndStagingBuffers()
}

// ReleaseSceneAndStagingBuffers drops all retained 3D scene meshes, hardware/moving-part
// caches, aero overlays, TDP blueprint archives, Cycles RGBA staging images, and
// telemetry ring storage so GPU/VRAM/RAM memory is reclaimed cleanly on Close or project reset.
func (c *Controller) ReleaseSceneAndStagingBuffers() {
	if c == nil {
		return
	}
	c.sceneSnap.Store(nil)
	c.mu.Lock()
	c.previewModel = nil
	c.previewHardware = nil
	c.previewBaseScene = nil
	c.cachedPrimaryMesh = nil
	c.cachedPrimaryKey = 0
	c.cachedPrimaryRev = ""
	c.cachedSelectedControlID = ""
	c.cachedPrimaryValid = false
	c.cachedCompCenters = nil
	c.cachedHWParts = nil
	c.cachedHWKey = 0
	c.cachedHWValid = false
	c.cachedMovingParts = nil
	c.cachedMovingKey = 0
	c.cachedMovingValid = false
	c.cachedAeroOverlay = nil
	c.cachedAeroMesh = nil
	c.cachedAeroKey = 0
	c.cachedAeroValid = false
	c.cachedStaticPhys = nil
	c.cachedStaticPhysKey = 0
	c.cachedStaticPhysValid = false
	c.CyclesPreview = nil
	c.LiveBlueprint = LiveBlueprintState{}
	c.LiveStruct = nil
	c.TelemHistory = nil
	c.mu.Unlock()
	if c.Ring != nil {
		c.Ring.Reset()
	}
}
