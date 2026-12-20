package panels

import (
	"testing"

	"github.com/NullPunktsystems/santokki/f32"
)

func TestPerimeterHandleClearOfCenterSuppressesForeshortenedOverlap(t *testing.T) {
	center := f32.Pt(400, 300)
	// Foreshortened T/B handle right on top of station center node (top-down view).
	if perimeterHandleClearOfCenter(f32.Pt(404, 303), center, true) {
		t.Fatalf("expected foreshortened handle 5px from center to be suppressed")
	}
	// Clear W handle on the outer perimeter.
	if !perimeterHandleClearOfCenter(f32.Pt(400, 180), center, true) {
		t.Fatalf("expected perimeter handle 120px from center to remain visible")
	}
	// Without a visible center node, perimeter handles stay visible.
	if !perimeterHandleClearOfCenter(f32.Pt(402, 301), center, false) {
		t.Fatalf("expected perimeter handle visible when center is off-screen")
	}
}

func TestResolveStationPillPosAvoidsNodeHaloAndPerimeterHandles(t *testing.T) {
	center := f32.Pt(400, 300)
	tx, ty := resolveStationPillPos(center, nil)
	if tx-int(center.X) < 18 {
		t.Fatalf("station pill X offset = %d, want >= 18px clear of 12.2px node halo", tx-int(center.X))
	}
	if ty != int(center.Y)-11 {
		t.Fatalf("default station pill Y = %d, want %d", ty, int(center.Y)-11)
	}
	// If a visible perimeter handle sits to the right of center where the pill would go,
	// resolveStationPillPos shifts the pill cleanly below center.
	tx2, ty2 := resolveStationPillPos(center, []f32.Point{f32.Pt(442, 300)})
	if tx2 != tx || ty2 <= int(center.Y) {
		t.Fatalf("expected station pill to shift below center when handle blocks right slot, got (%d, %d)", tx2, ty2)
	}
}
