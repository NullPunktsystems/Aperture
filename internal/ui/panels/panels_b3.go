package panels

import (
	"image"
	"runtime"
	"sync"
	"weak"

	"github.com/NullPunktsystems/santokki/io/event"
	"github.com/NullPunktsystems/santokki/io/pointer"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/widget"
)

type viewportB3State struct {
	mu               sync.Mutex
	hwPopoverAbsorb  uint8
	hwPopoverClose   widget.Clickable
	hwPopoverRect    image.Rectangle
}

var (
	vpB3Mu       sync.Mutex
	vpB3Registry = make(map[weak.Pointer[ViewportPanel]]*viewportB3State)
)

func cleanupViewportB3State(wp weak.Pointer[ViewportPanel]) {
	vpB3Mu.Lock()
	delete(vpB3Registry, wp)
	vpB3Mu.Unlock()
}

func (p *ViewportPanel) b3State() *viewportB3State {
	if p == nil {
		return nil
	}
	wp := weak.Make(p)
	vpB3Mu.Lock()
	st, ok := vpB3Registry[wp]
	if !ok {
		st = &viewportB3State{}
		vpB3Registry[wp] = st
		runtime.AddCleanup(p, cleanupViewportB3State, wp)
	}
	vpB3Mu.Unlock()
	return st
}

// HardwareMenuRect returns the last rendered screen-space rectangle of the
// + Hardware & Systems popover (empty when closed).
func (p *ViewportPanel) HardwareMenuRect() image.Rectangle {
	st := p.b3State()
	if st == nil || !p.hwMenuOpen {
		return image.Rectangle{}
	}
	st.mu.Lock()
	r := st.hwPopoverRect
	st.mu.Unlock()
	return r
}

// absorbHardwarePopoverBackgroundInput registers an opaque pointer event target
// covering the + Hardware popover box so internal background clicks never leak
// through to the underlying 3D viewport's outside-click dismiss handler.
func (p *ViewportPanel) absorbHardwarePopoverBackgroundInput(gtx layout.Context, localBox, screenRect image.Rectangle) {
	st := p.b3State()
	if st == nil {
		return
	}
	st.mu.Lock()
	st.hwPopoverRect = screenRect
	st.mu.Unlock()

	area := clip.Rect(localBox).Push(gtx.Ops)
	event.Op(gtx.Ops, &st.hwPopoverAbsorb)
	for {
		_, ok := gtx.Event(pointer.Filter{
			Target:  &st.hwPopoverAbsorb,
			Kinds:   pointer.Press | pointer.Release | pointer.Scroll,
			ScrollX: pointer.ScrollRange{Min: -10000, Max: 10000},
			ScrollY: pointer.ScrollRange{Min: -10000, Max: 10000},
		})
		if !ok {
			break
		}
	}
	area.Pop()
}
