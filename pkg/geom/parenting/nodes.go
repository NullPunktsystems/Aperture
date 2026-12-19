package parenting

import (
	"fmt"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	coreparent "github.com/NullPunktsystems/Gongjang-core/pkg/geom/parenting"
)

type (
	SnapNodeKind = coreparent.SnapNodeKind
	SnapNode     = coreparent.SnapNode
)

const (
	NodeNose         SnapNodeKind = "nose"
	NodeTail         SnapNodeKind = "tail"
	NodeCrown        SnapNodeKind = "crown"
	NodeBelly        SnapNodeKind = "belly"
	NodeSide         SnapNodeKind = "side"
	NodeWingRoot     SnapNodeKind = "wing_root"
	NodeWingMid      SnapNodeKind = "wing_mid"
	NodeWingTip      SnapNodeKind = "wing_tip"
	NodeNacelleInlet SnapNodeKind = "nacelle_inlet"
	NodeNacelleExit  SnapNodeKind = "nacelle_exit"
)

var FindNearestSnapNode = coreparent.FindNearestSnapNode

// GenerateSnapNodes produces deterministic 3D NODES snap points across all
// fuselages, wings, and nacelles in m for live viewport snapping and parenting.
func GenerateSnapNodes(m *model.AircraftModel) []SnapNode {
	if m == nil {
		return nil
	}
	var out []SnapNode
	for _, f := range m.Geometry.Fuselages {
		out = append(out, fuselageSnapNodes(f)...)
	}
	for _, w := range m.Geometry.Wings {
		out = append(out, wingSnapNodes(w)...)
	}
	for _, n := range m.Geometry.Nacelles {
		out = append(out, nacelleSnapNodes(n)...)
	}
	return out
}

func fuselageSnapNodes(f model.FuselageSpec) []SnapNode {
	if len(f.Sections) < 2 {
		return nil
	}
	name := f.Name
	if name == "" {
		name = f.ID
	}
	var nodes []SnapNode
	if pt, frame, err := evalFuselageCenterlinePoint(f, 0.0); err == nil && isFiniteVec3(pt) {
		nodes = append(nodes, SnapNode{
			ID:            fmt.Sprintf("%s:nose", f.ID),
			ComponentID:   f.ID,
			ComponentKind: KindFuselage,
			Label:         name + " Nose",
			Kind:          NodeNose,
			PositionCAD:   pt,
			NormalCAD:     frame[0].Scale(-1),
			AttachMode:    AttachTip,
			U:             0.0,
			W:             0.0,
		})
	}
	if pt, frame, err := evalFuselageCenterlinePoint(f, 1.0); err == nil && isFiniteVec3(pt) {
		nodes = append(nodes, SnapNode{
			ID:            fmt.Sprintf("%s:tail", f.ID),
			ComponentID:   f.ID,
			ComponentKind: KindFuselage,
			Label:         name + " Tail",
			Kind:          NodeTail,
			PositionCAD:   pt,
			NormalCAD:     frame[0],
			AttachMode:    AttachTip,
			U:             1.0,
			W:             0.0,
		})
	}

	uStations := []struct {
		u     float64
		label string
	}{
		{0.25, "25%"},
		{0.50, "50%"},
		{0.75, "75%"},
	}
	wSlots := []struct {
		w     float64
		tag   string
		kind  SnapNodeKind
		label string
		side  int
	}{
		{0.00, "top", NodeCrown, "Top", 0},
		{0.25, "right", NodeSide, "R", 1},
		{0.50, "bot", NodeBelly, "Belly", 0},
		{0.75, "left", NodeSide, "L", -1},
	}

	for _, us := range uStations {
		for _, ws := range wSlots {
			pt, frame, err := evalFuselageSurfaceUV(f, us.u, ws.w)
			if err != nil || !isFiniteVec3(pt) {
				continue
			}
			nodes = append(nodes, SnapNode{
				ID:            fmt.Sprintf("%s:u%02d_%s", f.ID, int(math.Round(us.u*100)), ws.tag),
				ComponentID:   f.ID,
				ComponentKind: KindFuselage,
				Label:         fmt.Sprintf("%s %s %s", name, us.label, ws.label),
				Kind:          ws.kind,
				PositionCAD:   pt,
				NormalCAD:     frame[2],
				AttachMode:    AttachUV,
				U:             us.u,
				W:             ws.w,
				Side:          ws.side,
			})
		}
	}
	return nodes
}

func wingSnapNodes(w model.WingSpec) []SnapNode {
	if len(w.Sections) < 2 {
		return nil
	}
	name := w.Name
	if name == "" {
		name = w.ID
	}
	sides := []struct {
		side   int
		suffix string
		tag    string
	}{{1, "", "R"}}
	if w.Symmetric {
		sides = []struct {
			side   int
			suffix string
			tag    string
		}{
			{1, " R", "r"},
			{-1, " L", "l"},
		}
	}
	stations := []struct {
		u     float64
		wFrac float64
		mode  AttachMode
		kind  SnapNodeKind
		label string
		tag   string
	}{
		{0.0, 0.25, AttachUV, NodeWingRoot, "Root", "root"},
		{0.5, 0.25, AttachUV, NodeWingMid, "Mid", "mid"},
		{1.0, 0.0, AttachTip, NodeWingTip, "Tip", "tip"},
	}

	var nodes []SnapNode
	for _, sd := range sides {
		for _, st := range stations {
			pt, frame, err := evalWingSurfaceUV(w, st.u, st.wFrac, sd.side)
			if err != nil || !isFiniteVec3(pt) {
				continue
			}
			nodes = append(nodes, SnapNode{
				ID:            fmt.Sprintf("%s:%s_%s", w.ID, st.tag, sd.tag),
				ComponentID:   w.ID,
				ComponentKind: KindWing,
				Label:         fmt.Sprintf("%s %s%s", name, st.label, sd.suffix),
				Kind:          st.kind,
				PositionCAD:   pt,
				NormalCAD:     frame[2],
				AttachMode:    st.mode,
				U:             st.u,
				W:             st.wFrac,
				Side:          sd.side,
			})
		}
	}
	return nodes
}

func nacelleSnapNodes(n model.NacelleSpec) []SnapNode {
	if n.Length <= 0 {
		return nil
	}
	name := n.Name
	if name == "" {
		name = n.ID
	}
	var nodes []SnapNode
	if pt, frame, err := evalNacelleCenterlinePoint(n, 0.0); err == nil && isFiniteVec3(pt) {
		nodes = append(nodes, SnapNode{
			ID:            fmt.Sprintf("%s:inlet", n.ID),
			ComponentID:   n.ID,
			ComponentKind: KindNacelle,
			Label:         name + " Inlet",
			Kind:          NodeNacelleInlet,
			PositionCAD:   pt,
			NormalCAD:     frame[0].Scale(-1),
			AttachMode:    AttachTip,
			U:             0.0,
		})
	}
	if pt, frame, err := evalNacelleCenterlinePoint(n, 1.0); err == nil && isFiniteVec3(pt) {
		nodes = append(nodes, SnapNode{
			ID:            fmt.Sprintf("%s:exit", n.ID),
			ComponentID:   n.ID,
			ComponentKind: KindNacelle,
			Label:         name + " Exit",
			Kind:          NodeNacelleExit,
			PositionCAD:   pt,
			NormalCAD:     frame[0],
			AttachMode:    AttachTip,
			U:             1.0,
		})
	}
	return nodes
}
