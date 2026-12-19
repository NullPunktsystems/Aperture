package app

import (
	"context"
	"image"
	"image/color"
	"math"
	"runtime"
	"sync"
	"time"
	"unsafe"

	"github.com/NullPunktsystems/Gongjang-core/pkg/fastpng"
)

// ClearLiveryDecals removes all exterior markings/logos from the active livery.
func (c *Controller) ClearLiveryDecals() {
	c.mu.Lock()
	if c.ActiveLivery != nil {
		c.ActiveLivery.Decals = nil
	}
	c.mu.Unlock()
	c.RebuildScene()
	c.MarkDirty(DirtySceneGeom | DirtyLayout)
}

// generateApertureLogoPNG creates a crisp 128x64 transparent-background aerospace delta-wing emblem PNG.
func generateApertureLogoPNG() []byte {
	const w, h = 128, 64
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	blue := color.RGBA{R: 47, G: 129, B: 247, A: 255}
	amber := color.RGBA{R: 245, G: 158, B: 11, A: 255}
	white := color.RGBA{R: 238, G: 244, B: 250, A: 255}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			nx := float64(x)/float64(w)*2.0 - 1.0
			ny := float64(y)/float64(h)*2.0 - 1.0
			// Sleek swept aerospace delta chevron + Mach ring
			if nx > -0.85 && nx < 0.85 {
				wingH := (0.85 - nx) * 0.45
				if math.Abs(ny) < wingH && math.Abs(ny) > wingH-0.18 {
					img.SetRGBA(x, y, blue)
				} else if math.Abs(ny) < wingH-0.22 && nx > -0.25 {
					img.SetRGBA(x, y, white)
				}
			}
			// Accent Mach stripe
			if math.Abs(ny) < 0.08 && nx > -0.75 && nx < 0.90 {
				img.SetRGBA(x, y, amber)
			}
		}
	}
	b, _ := fastpng.EncodeFastBytes(img)
	return b
}

// bgPhysicsCoalescer provides a bounded 1-slot latest-only debounced scheduler
// for background live-physics refreshes. Reusing a single time.Timer via Reset
// eliminates per-event timer/channel/closure allocations during rapid slider
// drags while immediately cancelling any stale in-flight solver context.
type bgPhysicsCoalescer struct {
	mu      sync.Mutex
	timer   *time.Timer
	cancel  context.CancelFunc
	pending bool
	running bool
	gen     uint64
}

var bgPhysicsCoalescers sync.Map // map[uintptr]*bgPhysicsCoalescer

func (c *Controller) physicsCoalescer() *bgPhysicsCoalescer {
	key := uintptr(unsafe.Pointer(c))
	if v, ok := bgPhysicsCoalescers.Load(key); ok {
		return v.(*bgPhysicsCoalescer)
	}
	bc := &bgPhysicsCoalescer{}
	actual, loaded := bgPhysicsCoalescers.LoadOrStore(key, bc)
	if !loaded {
		runtime.AddCleanup(c, func(k uintptr) {
			if v, ok := bgPhysicsCoalescers.LoadAndDelete(k); ok {
				b := v.(*bgPhysicsCoalescer)
				b.mu.Lock()
				if b.timer != nil {
					b.timer.Stop()
					b.timer = nil
				}
				if b.cancel != nil {
					b.cancel()
					b.cancel = nil
				}
				b.mu.Unlock()
			}
		}, key)
	}
	return actual.(*bgPhysicsCoalescer)
}

func (c *Controller) scheduleBackgroundPhysicsCoalesced(debounce time.Duration) {
	if debounce <= 0 {
		debounce = 150 * time.Millisecond
	}
	wasComputing := c.bgComputing.Swap(true)
	bc := c.physicsCoalescer()
	bc.mu.Lock()
	bc.gen++
	if bc.cancel != nil {
		bc.cancel()
		bc.cancel = nil
	}
	bc.pending = true
	if bc.timer != nil {
		bc.timer.Reset(debounce)
	} else {
		bc.timer = time.AfterFunc(debounce, c.fireBackgroundRefresh)
	}
	bc.mu.Unlock()
	if !wasComputing {
		c.MarkDirty(DirtyLayout)
	}
}

func (c *Controller) fireBackgroundRefresh() {
	bc := c.physicsCoalescer()
	bc.mu.Lock()
	if !bc.pending {
		bc.mu.Unlock()
		return
	}
	bc.pending = false
	runGen := bc.gen
	ctx, cancel := context.WithCancel(context.Background())
	bc.cancel = cancel
	bc.running = true
	bc.mu.Unlock()

	c.InitEvoDefaults()
	c.RefreshLivePhysics(ctx)
	cancel()

	bc.mu.Lock()
	isCurrent := bc.gen == runGen && !bc.pending
	if isCurrent {
		bc.cancel = nil
		bc.running = false
		c.bgComputing.Store(false)
	}
	bc.mu.Unlock()

	if isCurrent {
		c.MarkDirty(DirtyLayout | DirtySceneAero | DirtyCharts)
	}
}

func (c *Controller) cancelBackgroundPhysicsCoalesced() {
	if v, ok := bgPhysicsCoalescers.Load(uintptr(unsafe.Pointer(c))); ok {
		bc := v.(*bgPhysicsCoalescer)
		bc.mu.Lock()
		bc.gen++
		bc.pending = false
		if bc.timer != nil {
			bc.timer.Stop()
		}
		if bc.cancel != nil {
			bc.cancel()
			bc.cancel = nil
		}
		bc.running = false
		bc.mu.Unlock()
	}
	c.bgComputing.Store(false)
}
