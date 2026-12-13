//go:build internal_research

package iwb

import (
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestIWBPackagingAndTrades(t *testing.T) {
	lib := OrdnanceLibrary()
	for _, id := range []string{"AIM-120D", "AIM-260", "AIM-9X", "Meteor", "GBU-39", "GBU-31", "AGM-158"} {
		if _, ok := lib[id]; !ok {
			t.Fatalf("missing required ordnance %q in catalog", id)
		}
	}

	f16, err := refdata.Ref3F16()
	if err != nil {
		t.Fatalf("Ref3F16: %v", err)
	}

	// Standard 5th-gen main bay carrying 4x AIM-120D
	bay := BaySpec{
		ID:           "main_iwb",
		Name:         "Ventral Main Weapons Bay",
		OriginCAD:    math3d.Vec3{X: 5.8, Y: 0, Z: -0.55},
		LengthM:      4.10,
		WidthM:       2.10,
		DepthM:       0.62,
		ClearanceM:   0.05,
		MaxPayloadKg: 2000.0,
	}
	loadout := []LoadoutEntry{{Ordnance: lib["AIM-120D"], Count: 4}}
	rep := ValidateLoadout(f16, bay, loadout, 0.001)
	if !rep.FitsInBay {
		t.Fatalf("4x AIM-120D should fit in 4.1x2.1x0.62m bay; issues=%v", rep.Issues)
	}
	if rep.ExternalRCSPenaltyDB < 25.0 {
		t.Fatalf("carrying 4x AIM-120D externally on 0.001 m^2 jet should incur >25 dB RCS penalty, got %.2f dB", rep.ExternalRCSPenaltyDB)
	}
	if rep.ExternalDeltaCD0 <= 0 {
		t.Fatalf("expected positive external carriage drag savings, got %g", rep.ExternalDeltaCD0)
	}

	// Oversized AGM-158 JASSM (4.27 m) should fail fit in 4.10 m bay
	repBig := ValidateLoadout(f16, bay, []LoadoutEntry{{Ordnance: lib["AGM-158"], Count: 1}}, 0.001)
	if repBig.FitsInBay {
		t.Fatalf("AGM-158 (4.27 m) should not fit in 4.10 m bay")
	}
}
