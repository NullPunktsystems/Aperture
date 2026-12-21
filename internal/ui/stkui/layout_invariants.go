package stkui

import (
	"fmt"
	"image"

	"github.com/NullPunktsystems/santokki/stk"
)

// LayoutViolation records a deterministic layout-invariant failure detected on
// a resolved *stk.LayoutSnapshot.
type LayoutViolation struct {
	Rule      string // "OVERLAP" | "PARENT_CLIP" | "TEXT_TRUNCATED" | "OFF_VIEWPORT"
	NodePath  string
	OtherPath string
	Detail    string
}

// String formats the violation for compact test failure diagnostics.
func (v LayoutViolation) String() string {
	if v.OtherPath != "" {
		return fmt.Sprintf("[%s] %s <-> %s: %s", v.Rule, v.NodePath, v.OtherPath, v.Detail)
	}
	return fmt.Sprintf("[%s] %s: %s", v.Rule, v.NodePath, v.Detail)
}

func clipViolation(nodePath, parentPath string, child, parent image.Rectangle) LayoutViolation {
	return LayoutViolation{
		Rule:      "PARENT_CLIP",
		NodePath:  nodePath,
		OtherPath: parentPath,
		Detail:    fmt.Sprintf("child=%v overflows parent=%v", child, parent),
	}
}

func truncViolation(nodePath, text string, measuredW, innerW int, rect image.Rectangle) LayoutViolation {
	return LayoutViolation{
		Rule:     "TEXT_TRUNCATED",
		NodePath: nodePath,
		Detail:   fmt.Sprintf("text=%q measured=%dpx > inner=%dpx (rect=%v)", text, measuredW, innerW, rect),
	}
}

func offViewportViolation(nodePath string, rect image.Rectangle, w, h int) LayoutViolation {
	return LayoutViolation{
		Rule:     "OFF_VIEWPORT",
		NodePath: nodePath,
		Detail:   fmt.Sprintf("rect=%v outside viewport [0..%d, 0..%d]", rect, w, h),
	}
}

func overlapViolation(aPath, bPath string, z int, aRect, bRect, inter image.Rectangle) LayoutViolation {
	return LayoutViolation{
		Rule:      "OVERLAP",
		NodePath:  aPath,
		OtherPath: bPath,
		Detail:    fmt.Sprintf("z=%d rect=%v overlaps %v (inter=%v)", z, aRect, bRect, inter),
	}
}

func isSnapshotAncestor(nodes []stk.LayoutNodeSnapshot, ancestorIdx, descIdx int) bool {
	if ancestorIdx < 0 || descIdx < 0 || ancestorIdx == descIdx || ancestorIdx >= len(nodes) || descIdx >= len(nodes) {
		return false
	}
	cur := -1
	for i := range nodes {
		if i == descIdx {
			cur = nodes[i].ParentIndex
			break
		}
	}
	for steps := 0; cur >= 0 && cur < len(nodes) && steps < len(nodes); steps++ {
		if cur == ancestorIdx {
			return true
		}
		next := -1
		for i := range nodes {
			if i == cur {
				next = nodes[i].ParentIndex
				break
			}
		}
		cur = next
	}
	return false
}

func effectiveHitRect(nodes []stk.LayoutNodeSnapshot, idx int) image.Rectangle {
	if idx < 0 || idx >= len(nodes) {
		return image.Rectangle{}
	}
	var node stk.LayoutNodeSnapshot
	for i := range nodes {
		if i == idx {
			node = nodes[i]
			break
		}
	}
	r := node.Rect
	if r.Empty() || !node.ScrollableParent {
		return r
	}
	cur := node.ParentIndex
	for steps := 0; cur >= 0 && cur < len(nodes) && steps < len(nodes); steps++ {
		var anc stk.LayoutNodeSnapshot
		found := false
		for i := range nodes {
			if i == cur {
				anc = nodes[i]
				found = true
				break
			}
		}
		if !found {
			break
		}
		if anc.Tag == "scroll" && !anc.Rect.Empty() {
			r = r.Intersect(anc.Rect)
			if r.Empty() {
				return image.Rectangle{}
			}
		}
		cur = anc.ParentIndex
	}
	return r
}

// CheckLayoutInvariants verifies the four mandatory UI layout invariants on a
// resolved frame snapshot:
//  1. OVERLAP: no two active interactive controls in the same ZLayer intersect.
//  2. PARENT_CLIP: no visible non-scrolled child overflows its parent by >1px.
//  3. TEXT_TRUNCATED: no visible single-line text control exceeds InnerW.
//  4. OFF_VIEWPORT: no visible non-scrolled node extends outside [0, W] x [0, H].
func CheckLayoutInvariants(snap *stk.LayoutSnapshot) []LayoutViolation {
	if snap == nil || len(snap.Nodes) == 0 {
		return nil
	}
	nodeCount := len(snap.Nodes)
	out := make([]LayoutViolation, 0, nodeCount)
	viewport := image.Rect(0, 0, snap.Width, snap.Height)
	type interactiveEntry struct {
		idx  int
		rect image.Rectangle
	}
	interactive := make([]interactiveEntry, 0, nodeCount)

	for i := range snap.Nodes {
		n := &snap.Nodes[i]
		if n.Rect.Empty() {
			continue
		}

		if n.Interactive {
			if hitRect := effectiveHitRect(snap.Nodes, i); !hitRect.Empty() {
				interactive = append(interactive, interactiveEntry{idx: i, rect: hitRect})
			}
		}

		// 2. PARENT_CLIP (tolerance 1px for hairline borders).
		// stk.layoutScroll scrolls vertically only, so ScrollableParent exempts
		// vertical Y overflow while horizontal X overflow remains a hard defect.
		if n.ParentIndex >= 0 && !n.ParentRect.Empty() {
			pr := n.ParentRect
			horizOverflow := n.Rect.Min.X < pr.Min.X-1 || n.Rect.Max.X > pr.Max.X+1
			vertOverflow := !n.ScrollableParent && (n.Rect.Min.Y < pr.Min.Y-1 || n.Rect.Max.Y > pr.Max.Y+1)
			if horizOverflow || vertOverflow {
				parentPath := ""
				if n.ParentIndex < len(snap.Nodes) {
					parentPath = snap.Nodes[n.ParentIndex].Path
				}
				out = append(out, clipViolation(n.Path, parentPath, n.Rect, pr))
			}
		}

		// 3. TEXT_TRUNCATED (strict single-line text width vs allocated inner width)
		if n.MeasuredTextW > 0 && !n.TextWraps && n.MeasuredTextW > n.InnerW {
			out = append(out, truncViolation(n.Path, n.Text, n.MeasuredTextW, n.InnerW, n.Rect))
		}

		// 4. OFF_VIEWPORT (vertical Y exempted only for vertically scrolled children)
		if n.ScrollableParent {
			if n.Rect.Min.X < 0 || n.Rect.Max.X > snap.Width {
				out = append(out, offViewportViolation(n.Path, n.Rect, snap.Width, snap.Height))
			}
		} else if !n.Rect.In(viewport) {
			out = append(out, offViewportViolation(n.Path, n.Rect, snap.Width, snap.Height))
		}
	}

	// 1. OVERLAP (same ZLayer, active interactive controls)
	for aPos := 0; aPos < len(interactive); aPos++ {
		ai := interactive[aPos].idx
		a := &snap.Nodes[ai]
		aRect := interactive[aPos].rect
		for bPos := aPos + 1; bPos < len(interactive); bPos++ {
			bi := interactive[bPos].idx
			b := &snap.Nodes[bi]
			if a.ZLayer != b.ZLayer {
				continue
			}
			inter := aRect.Intersect(interactive[bPos].rect)
			if inter.Empty() {
				continue
			}
			if isSnapshotAncestor(snap.Nodes, ai, bi) || isSnapshotAncestor(snap.Nodes, bi, ai) {
				continue
			}
			out = append(out, overlapViolation(a.Path, b.Path, a.ZLayer, aRect, interactive[bPos].rect, inter))
		}
	}

	return out
}
