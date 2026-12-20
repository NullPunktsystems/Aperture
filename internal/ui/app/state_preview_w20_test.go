package app

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestTranslatePreviewInPlaceBumpsGeomVersionAndMovesGizmoLive(t *testing.T) {
	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.Close()
	ctrl.AddFuselagePrimitive()

	sc0 := ctrl.Scene()
	if sc0 == nil || sc0.Primary == nil || sc0.Gizmo == nil {
		t.Fatalf("expected non-nil scene, primary mesh, and gizmo after AddFuselagePrimitive")
	}
	origOrigin := sc0.Gizmo.Origin
	gv0 := ctrl.GeomVersion()
	sv0 := ctrl.SceneVersion()

	delta := math3d.Vec3{X: 1.5, Y: 0.75, Z: -0.25}
	if !ctrl.TranslatePreviewComponentInPlace(ctrl.SelectedComp, "", delta) {
		t.Fatalf("TranslatePreviewComponentInPlace returned false")
	}
	if ctrl.GeomVersion() <= gv0 {
		t.Fatalf("TranslatePreviewComponentInPlace must increment GeomVersion for live GPU upload: before=%d after=%d", gv0, ctrl.GeomVersion())
	}
	if ctrl.SceneVersion() <= sv0 {
		t.Fatalf("TranslatePreviewComponentInPlace must increment SceneVersion: before=%d after=%d", sv0, ctrl.SceneVersion())
	}

	sc1 := ctrl.Scene()
	if sc1 == nil || sc1.Gizmo == nil {
		t.Fatalf("expected non-nil scene and gizmo during live preview")
	}
	wantOrigin := origOrigin.Add(delta)
	if sc1.Gizmo.Origin.Dist(wantOrigin) > 1e-5 {
		t.Fatalf("gizmo origin = %v, want %v", sc1.Gizmo.Origin, wantOrigin)
	}
	worldBasis := [3]math3d.Vec3{{X: 1}, {Y: 1}, {Z: 1}}
	cen, _, ok := ComponentOrientedBounds(sc1.Primary, ctrl.SelectedComp, worldBasis, 0)
	if !ok {
		t.Fatalf("expected valid ComponentOrientedBounds during preview")
	}
	if math.Abs(cen.X-wantOrigin.X) > 1e-4 || math.Abs(cen.Y-wantOrigin.Y) > 1e-4 || math.Abs(cen.Z-wantOrigin.Z) > 1e-4 {
		t.Fatalf("translated mesh centroid = %v, want %v", cen, wantOrigin)
	}

	// Multi-select path must also bump GeomVersion on every drag frame.
	gv1 := ctrl.GeomVersion()
	delta2 := math3d.Vec3{X: 2.25, Y: -0.5, Z: 0.4}
	if !ctrl.TranslatePreviewMultiInPlace([]uint32{ctrl.SelectedComp}, nil, delta2) {
		t.Fatalf("TranslatePreviewMultiInPlace returned false")
	}
	if ctrl.GeomVersion() <= gv1 {
		t.Fatalf("TranslatePreviewMultiInPlace must increment GeomVersion for live GPU upload: before=%d after=%d", gv1, ctrl.GeomVersion())
	}
	sc2 := ctrl.Scene()
	if sc2 == nil || sc2.Gizmo == nil || sc2.Gizmo.Origin.Dist(origOrigin.Add(delta2)) > 1e-5 {
		t.Fatalf("multi preview gizmo origin = %v, want %v", sc2.Gizmo.Origin, origOrigin.Add(delta2))
	}
	ctrl.ClearPreview()
}
