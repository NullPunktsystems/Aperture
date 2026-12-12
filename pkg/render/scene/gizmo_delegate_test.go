package scene

import (
	"image/color"
	"testing"

	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestDelegatedCoreGizmoAndGridBuilders(t *testing.T) {
	tr := BuildGizmo(GizmoState{Visible: true, Mode: GizmoTranslate, Origin: math3d.Vec3{X: 1, Y: 2, Z: 3}, Scale: 1.5, ActiveAxis: 0})
	if len(tr.Meshes) != 3 {
		t.Fatalf("Translate gizmo meshes = %d, want 3", len(tr.Meshes))
	}
	sc := BuildGizmo(GizmoState{Visible: true, Mode: GizmoScale, Scale: 1.0, ActiveAxis: -1})
	if len(sc.Meshes) != 6 {
		t.Fatalf("Scale gizmo meshes = %d, want 6", len(sc.Meshes))
	}
	rot := BuildGizmo(GizmoState{Visible: true, Mode: GizmoRotate, Scale: 1.0, ActiveAxis: 2})
	if len(rot.Meshes) != 3 {
		t.Fatalf("Rotate gizmo meshes = %d, want 3", len(rot.Meshes))
	}
	grid := BuildCalibratedGrid(DefaultGridConfig())
	if len(grid) == 0 {
		t.Fatalf("expected non-empty calibrated grid lines")
	}
	bbLines := BuildBBoxWireframe(math3d.BBox3{Min: math3d.Vec3{X: -1, Y: -1, Z: -1}, Max: math3d.Vec3{X: 1, Y: 1, Z: 1}}, color.RGBA{R: 232, G: 111, B: 58, A: 255})
	if len(bbLines) != 12 {
		t.Fatalf("BBox wireframe edges = %d, want 12", len(bbLines))
	}
}
