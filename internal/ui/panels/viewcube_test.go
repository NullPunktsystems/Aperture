package panels

import (
	"testing"

	"github.com/NullPunktsystems/santokki/f32"

	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
)

func TestViewCubeProjectionAndHitTest(t *testing.T) {
	cam := camera.DefaultIso()
	faces, _ := projectViewCubeFaces(cam, 156, 74)
	if len(faces) < 2 || len(faces) > 3 {
		t.Fatalf("expected 2..3 front-facing cube faces in DefaultIso, got %d", len(faces))
	}

	// Verify back-to-front depth sorting.
	for i := 1; i < len(faces); i++ {
		if faces[i].depth < faces[i-1].depth {
			t.Fatalf("faces not sorted back-to-front: %v < %v", faces[i].depth, faces[i-1].depth)
		}
	}

	// Verify clicking the center of each visible face hits that exact face and preset.
	wantPreset := map[string]camera.Preset{
		"TOP":   camera.PresetTop,
		"BOT":   camera.PresetBottom,
		"FRONT": camera.PresetFront,
		"AFT":   camera.PresetRear,
		"PORT":  camera.PresetLeft,
		"STBD":  camera.PresetRight,
	}
	for _, f := range faces {
		hit, ok := hitTestViewCubeFace(faces, f.center)
		if !ok {
			t.Fatalf("hitTestViewCubeFace missed center of visible face %s at %v", f.name, f.center)
		}
		if hit.name != f.name {
			t.Fatalf("hitTestViewCubeFace(%s center) = %s, want %s", f.name, hit.name, f.name)
		}
		if hit.preset != wantPreset[f.name] {
			t.Fatalf("face %s preset = %v, want %v", f.name, hit.preset, wantPreset[f.name])
		}
	}

	// Verify specific camera angles expose TOP, FRONT, and PORT cleanly and hit-test accurately.
	angles := []struct {
		name   string
		preset camera.Preset
		want   string
	}{
		{"top_view", camera.PresetTop, "TOP"},
		{"front_view", camera.PresetFront, "FRONT"},
		{"port_view", camera.PresetLeft, "PORT"},
	}
	for _, tc := range angles {
		c := camera.DefaultIso()
		c.Snap(tc.preset)
		fs, _ := projectViewCubeFaces(c, 156, 74)
		found := false
		for _, f := range fs {
			if f.name == tc.want {
				found = true
				hit, ok := hitTestViewCubeFace(fs, f.center)
				if !ok || hit.name != tc.want || hit.preset != tc.preset {
					t.Fatalf("%s: hit=%+v ok=%v, want name=%s preset=%v", tc.name, hit, ok, tc.want, tc.preset)
				}
			}
		}
		if !found {
			t.Fatalf("%s: expected face %s to be visible", tc.name, tc.want)
		}
	}

	// Far outside the cube must miss.
	if hit, ok := hitTestViewCubeFace(faces, f32.Pt(150, 70)); ok {
		t.Fatalf("expected miss at corner (150,70), got %s", hit.name)
	}
}
