package manifest_test

import (
	"testing"

	"github.com/NullPunktsystems/Aperture/internal/ui/manifest"
)

func TestPresetsAndLiveriesManifests(t *testing.T) {
	t.Parallel()

	presets := manifest.Presets()
	if len(presets) < 7 {
		t.Fatalf("expected at least 7 presets, got %d", len(presets))
	}
	startPresets := manifest.StartScreenPresets()
	if len(startPresets) != 6 {
		t.Fatalf("expected 6 start-screen presets, got %d", len(startPresets))
	}

	aliasCases := map[string]string{
		"blank":       "blank",
		"new_blank":   "blank",
		"arrow":       "arrow-x1",
		"the_arrow":   "arrow-x1",
		"ref5_5thgen": "5thgen",
		"f16":         "ref3_f16",
		"c172":        "ref1_c172",
		"b747":        "ref2_b747",
		"hale":        "ref4_hale",
	}
	for alias, wantID := range aliasCases {
		got, ok := manifest.FindPreset(alias)
		if !ok {
			t.Fatalf("FindPreset(%q) not found", alias)
		}
		if got.ID != wantID {
			t.Errorf("FindPreset(%q).ID = %q, want %q", alias, got.ID, wantID)
		}
		if !manifest.IsBuiltInRefID(alias) {
			t.Errorf("IsBuiltInRefID(%q) = false, want true", alias)
		}
	}

	if manifest.IsBuiltInRefID("my_custom_aircraft") {
		t.Error("IsBuiltInRefID(my_custom_aircraft) = true, want false")
	}

	liveries := manifest.Liveries()
	if len(liveries) != 6 {
		t.Fatalf("expected 6 UI livery buttons, got %d", len(liveries))
	}
	for _, liv := range liveries {
		if liv.ID == "" || liv.Label == "" || liv.ShortLabel == "" {
			t.Errorf("incomplete livery button entry: %+v", liv)
		}
	}
}
