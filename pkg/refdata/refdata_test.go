package refdata

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
)

func TestEmbeddedDatasetsLoad(t *testing.T) {
	names, err := ListDatasetNames()
	if err != nil {
		t.Fatalf("ListDatasetNames: %v", err)
	}
	if len(names) != 7 && len(names) != 8 {
		t.Fatalf("expected 7 (commercial) or 8 (internal_research) embedded JSON datasets, got %d: %v", len(names), names)
	}

	isa, err := LoadISA1976()
	if err != nil {
		t.Fatalf("LoadISA1976: %v", err)
	}
	if len(isa.Checkpoints) != 9 {
		t.Fatalf("expected 9 ISA 1976 checkpoints, got %d", len(isa.Checkpoints))
	}
	// Verify internal thermodynamic consistency P = rho * R * T and a = sqrt(gamma * R * T)
	for _, cp := range isa.Checkpoints {
		rhoCalc := cp.PressurePa / (isa.Constants.RSpecific * cp.TemperatureK)
		if rel := math.Abs(cp.DensityKgM3-rhoCalc) / rhoCalc; rel > 1e-6 {
			t.Errorf("ISA %s density mismatch: rel=%e", cp.Name, rel)
		}
		aCalc := math.Sqrt(isa.Constants.Gamma * isa.Constants.RSpecific * cp.TemperatureK)
		if rel := math.Abs(cp.SpeedOfSoundMS-aCalc) / aCalc; rel > 1e-6 {
			t.Errorf("ISA %s speed of sound mismatch: rel=%e", cp.Name, rel)
		}
	}

	airfoils, err := LoadAirfoilsValidation()
	if err != nil {
		t.Fatalf("LoadAirfoilsValidation: %v", err)
	}
	if len(airfoils.Airfoils) != 4 {
		t.Fatalf("expected 4 airfoil benchmarks, got %d", len(airfoils.Airfoils))
	}

	wings, err := LoadWingsValidation()
	if err != nil {
		t.Fatalf("LoadWingsValidation: %v", err)
	}
	for _, req := range []string{"prandtl_elliptic_wing", "warren12_swept_wing", "onera_m6_transonic", "sears_haack_wave_drag", "polhamus_slender_deltas"} {
		if _, ok := wings.Benchmarks[req]; !ok {
			t.Errorf("missing wing benchmark %q", req)
		}
	}

	prop, err := LoadPropulsionValidation()
	if err != nil {
		t.Fatalf("LoadPropulsionValidation: %v", err)
	}
	if len(prop.Engines) != 3 {
		t.Fatalf("expected 3 reference engine benchmarks, got %d", len(prop.Engines))
	}
}

func TestReferenceAircraftConstructorsDeterministic(t *testing.T) {
	all, err := AllReferenceAircraft()
	if err != nil {
		t.Fatalf("AllReferenceAircraft: %v", err)
	}
	if len(all) != 3 && len(all) != 4 {
		t.Fatalf("expected 3 (commercial) or 4 (internal_research) reference aircraft, got %d", len(all))
	}

	seenRev := make(map[string]bool)
	for _, m := range all {
		if m.Revision == "" {
			t.Errorf("aircraft %s missing finalized RevisionID", m.Meta.ID)
		}
		if seenRev[string(m.Revision)] {
			t.Errorf("duplicate RevisionID %s", m.Revision)
		}
		seenRev[string(m.Revision)] = true

		if m.Ref.SRef <= 0 || m.Ref.BRef <= 0 || m.Ref.CRef <= 0 {
			t.Errorf("aircraft %s has invalid reference geometry: %+v", m.Meta.ID, m.Ref)
		}
		if len(m.Geometry.Wings) == 0 || len(m.MassItems) == 0 || len(m.Propulsion) == 0 {
			t.Errorf("aircraft %s incomplete geometry/mass/propulsion", m.Meta.ID)
		}

		// Verify matching JSON validation spec loads cleanly
		spec, err := LoadRefAircraftSpec(m.Meta.ID)
		if err != nil {
			t.Errorf("LoadRefAircraftSpec(%s): %v", m.Meta.ID, err)
		} else if spec.ID != m.Meta.ID {
			t.Errorf("spec ID %q != model ID %q", spec.ID, m.Meta.ID)
		}

		// Verify 100% deterministic RevisionID on second construction
		m2, err := LoadReferenceAircraft(m.Meta.ID)
		if err != nil {
			t.Fatalf("reload %s: %v", m.Meta.ID, err)
		}
		if m2.Revision != m.Revision {
			t.Errorf("non-deterministic RevisionID for %s: %s vs %s", m.Meta.ID, m.Revision, m2.Revision)
		}
	}
}

func TestRef2B747AndRef4HALEAlignmentAndControls(t *testing.T) {
	b747, err := Ref2B747()
	if err != nil {
		t.Fatalf("Ref2B747: %v", err)
	}
	if math.Abs(b747.Ref.MRCCAD.X-34.4) > 0.25 {
		t.Errorf("b747 MRCCAD.X = %.2f, want ~34.4 (25%% MAC)", b747.Ref.MRCCAD.X)
	}
	if math.Abs(b747.MassItems[0].CGCAD.X-b747.Ref.MRCCAD.X) > 1e-6 {
		t.Errorf("b747 MassItems[0].CGCAD.X = %.2f != MRCCAD.X %.2f", b747.MassItems[0].CGCAD.X, b747.Ref.MRCCAD.X)
	}

	hale, err := Ref4HALE()
	if err != nil {
		t.Fatalf("Ref4HALE: %v", err)
	}
	if math.Abs(hale.Ref.MRCCAD.X-7.0) > 0.25 {
		t.Errorf("hale MRCCAD.X = %.2f, want ~7.0 (25%% MAC)", hale.Ref.MRCCAD.X)
	}
	if math.Abs(hale.MassItems[0].CGCAD.X-hale.Ref.MRCCAD.X) > 1e-6 {
		t.Errorf("hale MassItems[0].CGCAD.X = %.2f != MRCCAD.X %.2f", hale.MassItems[0].CGCAD.X, hale.Ref.MRCCAD.X)
	}

	var hasRuddervatorYaw bool
	for _, ctrl := range hale.Geometry.Controls {
		if ctrl.ParentID == "vtail" && ctrl.Slot == model.SlotRudder && ctrl.AntiSym {
			hasRuddervatorYaw = true
			break
		}
	}
	if !hasRuddervatorYaw {
		t.Error("hale missing anti-symmetric SlotRudder control on vtail")
	}
}
