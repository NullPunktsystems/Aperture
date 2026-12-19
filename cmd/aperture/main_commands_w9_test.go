package main

import (
	"image"
	"testing"

	"github.com/NullPunktsystems/santokki/f32"
	"github.com/NullPunktsystems/santokki/io/input"
	"github.com/NullPunktsystems/santokki/io/pointer"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"
)

func TestEnterpriseModalInteriorClickDoesNotCloseBackdropDoes(t *testing.T) {
	s := newTestShell(t)
	var router input.Router

	if !s.dispatchWave9Command("open_enterprise_reviews") {
		t.Fatalf("expected open_enterprise_reviews to be handled")
	}
	if s.activeEnterpriseModalSlot() == nil {
		t.Fatalf("expected enterprise modal slot to be active")
	}

	pumpFrame := func() {
		var ops op.Ops
		gtx := layout.Context{
			Ops:         &ops,
			Source:      router.Source(),
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(1280, 800)),
		}
		slot := s.activeEnterpriseModalSlot()
		if slot != nil {
			slot(gtx, s.th)
		}
		router.Frame(&ops)
	}

	clickAt := func(x, y float32) {
		pumpFrame()
		router.Queue(
			pointer.Event{
				Kind:     pointer.Press,
				Source:   pointer.Mouse,
				Buttons:  pointer.ButtonPrimary,
				Position: f32.Pt(x, y),
			},
			pointer.Event{
				Kind:     pointer.Release,
				Source:   pointer.Mouse,
				Buttons:  0,
				Position: f32.Pt(x, y),
			},
		)
		pumpFrame()
	}

	// Click interior whitespace of the centered 860x580 modal card (e.g. header left area).
	clickAt(400, 125)
	if s.activeEnterpriseModalSlot() == nil {
		t.Fatalf("interior modal card click fell through to backdrop and closed the modal")
	}

	// Click outside the modal card on the backdrop (top-left corner).
	clickAt(16, 16)
	if s.activeEnterpriseModalSlot() != nil {
		t.Fatalf("backdrop click did not close the enterprise modal")
	}
}
