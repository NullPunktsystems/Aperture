package dock_test

import (
	"testing"

	"github.com/cinderflaer/aerosym/internal/ui/dock"
)

func TestDefaultLayoutsSerializeRoundtrip(t *testing.T) {
	modes := []string{"cad", "aero", "struct_prop", "flight_fbw", "blueprint", "ai_mcp", "stealth_radar"}
	for _, mode := range modes {
		wl := dock.DefaultLayout(mode)
		if wl.Root == nil {
			t.Fatalf("mode %s returned nil root", mode)
		}
		raw, err := wl.Serialize()
		if err != nil {
			t.Fatalf("mode %s serialize failed: %v", mode, err)
		}
		back, err := dock.Deserialize(raw)
		if err != nil {
			t.Fatalf("mode %s deserialize failed: %v", mode, err)
		}
		if back.Mode != mode || back.Root == nil {
			t.Fatalf("mode %s roundtrip mismatch: %+v", mode, back)
		}
	}
}
