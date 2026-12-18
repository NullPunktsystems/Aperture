package app

import "unsafe"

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
}
