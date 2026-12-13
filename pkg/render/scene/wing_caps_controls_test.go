package scene

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestNonSymmetricWingHasClosedRootAndTipCaps(t *testing.T) {
	m := &model.AircraftModel{
		Geometry: model.GeometryTree{
			Wings: []model.WingSpec{
				{
					ID:        "vstab_single",
					Name:      "Vertical Tail",
					Role:      "vstab",
					Symmetric: false,
					OriginCAD: math3d.Vec3{X: 9.0, Y: 0.0, Z: 0.5},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 2.2, SweepRad: 30.0 * math.Pi / 180.0, Dihedral: math.Pi * 0.5},
						{SpanY: 2.4, Chord: 1.0, SweepRad: 30.0 * math.Pi / 180.0, Dihedral: math.Pi * 0.5},
					},
				},
			},
		},
	}

	mb := BuildAircraftPreviewMesh(m)
	nTri := len(mb.Indices) / 3
	if mb == nil || nTri == 0 {
		t.Fatalf("expected non-empty mesh for non-symmetric wing")
	}

	// Quantize vertex positions to 0.1 mm and count undirected edge incidence;
	// a watertight closed wing (root cap + tip cap + skins) must have zero open boundary edges at root or tip.
	type qVert struct{ x, y, z int64 }
	quant := func(idx uint32) qVert {
		return qVert{
			x: int64(math.Round(float64(mb.Positions[idx*3+0]) * 1e4)),
			y: int64(math.Round(float64(mb.Positions[idx*3+1]) * 1e4)),
			z: int64(math.Round(float64(mb.Positions[idx*3+2]) * 1e4)),
		}
	}
	type edgeKey struct{ a, b qVert }
	makeEdge := func(u, v qVert) edgeKey {
		if u.x < v.x || (u.x == v.x && (u.y < v.y || (u.y == v.y && u.z < v.z))) {
			return edgeKey{a: u, b: v}
		}
		return edgeKey{a: v, b: u}
	}

	edgeCount := make(map[edgeKey]int, nTri*2)
	for tIdx := 0; tIdx < nTri; tIdx++ {
		i0, i1, i2 := mb.Indices[tIdx*3+0], mb.Indices[tIdx*3+1], mb.Indices[tIdx*3+2]
		v0, v1, v2 := quant(i0), quant(i1), quant(i2)
		if v0 == v1 || v1 == v2 || v2 == v0 {
			continue
		}
		edgeCount[makeEdge(v0, v1)]++
		edgeCount[makeEdge(v1, v2)]++
		edgeCount[makeEdge(v2, v0)]++
	}

	rootZ := int64(math.Round(0.5 * 1e4))
	tipZ := int64(math.Round(2.9 * 1e4))
	openRoot, openTip := 0, 0
	for e, cnt := range edgeCount {
		if cnt == 1 {
			if math.Abs(float64(e.a.z-rootZ)) < 5 && math.Abs(float64(e.b.z-rootZ)) < 5 {
				openRoot++
			}
			if math.Abs(float64(e.a.z-tipZ)) < 5 && math.Abs(float64(e.b.z-tipZ)) < 5 {
				openTip++
			}
		}
	}
	if openRoot != 0 || openTip != 0 {
		t.Fatalf("expected closed root and tip caps on non-symmetric wing, got openRoot=%d openTip=%d", openRoot, openTip)
	}
}

func TestControlSurfaceSubSurfaceFlagsAndSelection(t *testing.T) {
	m := &model.AircraftModel{
		Geometry: model.GeometryTree{
			Wings: []model.WingSpec{
				{
					ID:        "main_wing",
					Name:      "Main Wing",
					Role:      "main_wing",
					Symmetric: true,
					OriginCAD: math3d.Vec3{X: 4.0, Y: 0.0, Z: 0.0},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 3.0},
						{SpanY: 6.0, Chord: 1.5},
					},
				},
			},
			Controls: []model.ControlSurfaceSpec{
				{ID: "mw-flap", ParentID: "main_wing", Type: "flap", Slot: model.SlotFlap, EtaIn: 0.12, EtaOut: 0.48, HingeFracIn: 0.72, HingeFracOut: 0.72},
				{ID: "mw-ail", ParentID: "main_wing", Type: "aileron", Slot: model.SlotAileron, EtaIn: 0.54, EtaOut: 0.90, HingeFracIn: 0.74, HingeFracOut: 0.74},
				{ID: "mw-slat", ParentID: "main_wing", Type: "slat", Slot: model.SlotSlat, EtaIn: 0.14, EtaOut: 0.86, HingeFracIn: 0.16, HingeFracOut: 0.16},
			},
		},
	}

	mb := BuildAircraftPreviewMeshWithControls(m, ControlDeflections{SelectedControlID: "mw-ail"})
	if mb == nil || len(mb.PanelID) == 0 {
		t.Fatalf("expected non-empty mesh with PanelID")
	}

	seenCodes := make(map[uint32]int)
	selectedByCode := make(map[uint32]int)
	for _, pid := range mb.PanelID {
		if pid&PanelFlagControlSurface == 0 {
			continue
		}
		code := (pid & PanelSubSurfaceMask) >> PanelSubSurfaceShift
		seenCodes[code]++
		if pid&PanelFlagSubSelected != 0 {
			selectedByCode[code]++
		}
	}

	if seenCodes[1] == 0 {
		t.Fatalf("expected flap sub-surface code 1 vertices, got 0")
	}
	if seenCodes[2] == 0 {
		t.Fatalf("expected aileron sub-surface code 2 vertices, got 0")
	}
	if seenCodes[4] == 0 {
		t.Fatalf("expected slat sub-surface code 4 vertices, got 0")
	}
	if selectedByCode[2] == 0 {
		t.Fatalf("expected selected aileron (code 2) to carry PanelFlagSubSelected")
	}
	if selectedByCode[1] != 0 || selectedByCode[4] != 0 {
		t.Fatalf("expected unselected flap/slat not to carry PanelFlagSubSelected, got flap=%d slat=%d", selectedByCode[1], selectedByCode[4])
	}
}
