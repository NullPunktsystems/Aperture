package manifest_test

import (
	"testing"

	"github.com/NullPunktsystems/Aperture/internal/ui/manifest"
)

func TestPresetsAndLiveriesManifests(t *testing.T) {
	t.Parallel()

	_, hasResearch := manifest.FindPreset("f16")
	presets := manifest.Presets()
	minPresets := 4
	if hasResearch {
		minPresets = 7
	}
	if len(presets) < minPresets {
		t.Fatalf("expected at least %d presets, got %d", minPresets, len(presets))
	}
	startPresets := manifest.StartScreenPresets()
	minStart := 3
	if hasResearch {
		minStart = 6
	}
	if len(startPresets) < minStart {
		t.Fatalf("expected at least %d start-screen presets, got %d", minStart, len(startPresets))
	}

	aliasCases := map[string]string{
		"blank":     "blank",
		"new_blank": "blank",
		"c172":      "ref1_c172",
		"b747":      "ref2_b747",
		"hale":      "ref4_hale",
	}
	if hasResearch {
		aliasCases["arrow"] = "arrow-x1"
		aliasCases["the_arrow"] = "arrow-x1"
		aliasCases["ref5_5thgen"] = "5thgen"
		aliasCases["f16"] = "ref3_f16"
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
	wantLiveries := 4
	if hasResearch {
		wantLiveries = 6
	}
	if len(liveries) != wantLiveries {
		t.Fatalf("expected %d UI livery buttons, got %d", wantLiveries, len(liveries))
	}
	for _, liv := range liveries {
		if liv.ID == "" || liv.Label == "" || liv.ShortLabel == "" {
			t.Errorf("incomplete livery button entry: %+v", liv)
		}
	}
}
