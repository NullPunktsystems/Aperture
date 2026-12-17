package main

import (
	"testing"

	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
)

func collectNodePanelIDs(n *dock.Node, out map[dock.PanelID]bool) {
	if n == nil {
		return
	}
	for _, id := range n.Tabs {
		out[id] = true
	}
	collectNodePanelIDs(n.First, out)
	collectNodePanelIDs(n.Second, out)
}

func TestWave8NarrowLayoutIncludesAllFivePanels(t *testing.T) {
	cache := buildNarrowLayoutCache()
	found := make(map[dock.PanelID]bool)
	for _, wl := range cache {
		if wl != nil {
			collectNodePanelIDs(wl.Root, found)
		}
	}
	for _, id := range []dock.PanelID{
		"wave5_aero",
		"equations_dag",
		"diff_script_mc",
		"gear_intake",
		"safety_acoustics",
	} {
		if !found[id] {
			t.Errorf("buildNarrowLayoutCache() missing Wave 8 panel %q", id)
		}
	}
}
