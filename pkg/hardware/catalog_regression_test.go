package hardware

import (
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
)

func TestAircraftToEnvelopeClonesTagsSlice(t *testing.T) {
	t.Parallel()

	m := &model.AircraftModel{
		Meta: model.AircraftMetadata{
			ID:   "test-ac",
			Tags: []string{"stealth", "supersonic"},
		},
	}
	env := AircraftToEnvelope(m)
	if env == nil || len(env.Tags) != 2 {
		t.Fatalf("unexpected envelope tags: %+v", env)
	}
	env.Tags[0] = "mutated"
	if m.Meta.Tags[0] != "stealth" {
		t.Fatalf("AircraftToEnvelope aliased m.Meta.Tags: got %q, want %q", m.Meta.Tags[0], "stealth")
	}
}
