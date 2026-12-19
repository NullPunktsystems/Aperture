package model

import (
	"encoding/json"
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/geom/intake"
)

type setIntakesCmd struct {
	id      string
	desc    string
	intakes []intake.IntakeSpec
	sducts  []intake.SDuctSpec
	nozzles []intake.NozzleSpec
	prevIn  []intake.IntakeSpec
	prevSD  []intake.SDuctSpec
	prevNoz []intake.NozzleSpec
}

func (c *setIntakesCmd) ID() string          { return c.id }
func (c *setIntakesCmd) Description() string { return c.desc }
func (c *setIntakesCmd) Apply(prev *AircraftModel) (*AircraftModel, DiffSummary, error) {
	cp, err := prev.Clone()
	if err != nil {
		return nil, DiffSummary{}, err
	}
	c.prevIn = cp.Geometry.Intakes
	c.prevSD = cp.Geometry.SDucts
	c.prevNoz = cp.Geometry.Nozzles
	cp.Geometry.Intakes = append([]intake.IntakeSpec(nil), c.intakes...)
	cp.Geometry.SDucts = append([]intake.SDuctSpec(nil), c.sducts...)
	cp.Geometry.Nozzles = append([]intake.NozzleSpec(nil), c.nozzles...)
	return cp, DiffSummary{ChangedPaths: []string{"geometry.intakes", "geometry.s_ducts", "geometry.nozzles"}, HumanSummary: c.desc}, nil
}
func (c *setIntakesCmd) Inverse() Command {
	return &setIntakesCmd{
		id:      c.id + "_inv",
		desc:    "Undo " + c.desc,
		intakes: c.prevIn,
		sducts:  c.prevSD,
		nozzles: c.prevNoz,
	}
}

func TestAircraftModel_IntakePersistenceJSONAndUndoRedo(t *testing.T) {
	t.Parallel()
	base := &AircraftModel{
		Schema: SchemaAircraft,
		Meta:   AircraftMetadata{ID: "intake_test", Name: "Intake Persistence"},
	}
	if err := base.Finalize(); err != nil {
		t.Fatal(err)
	}

	st, err := NewStore(base)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	pitot := intake.DefaultPitotIntake()
	sduct := intake.DefaultSDuctSpec()
	noz := intake.DefaultConvergentNozzle()

	next, _, err := st.Commit(&setIntakesCmd{
		id:      "add_intakes",
		desc:    "Add intake, S-duct, and nozzle",
		intakes: []intake.IntakeSpec{pitot},
		sducts:  []intake.SDuctSpec{sduct},
		nozzles: []intake.NozzleSpec{noz},
	})
	if err != nil {
		t.Fatalf("Store.Commit: %v", err)
	}
	if len(next.Geometry.Intakes) != 1 || len(next.Geometry.SDucts) != 1 || len(next.Geometry.Nozzles) != 1 {
		t.Fatalf("expected 1 intake/sduct/nozzle after Commit, got %d/%d/%d",
			len(next.Geometry.Intakes), len(next.Geometry.SDucts), len(next.Geometry.Nozzles))
	}

	// Verify .aperture canonical JSON save/load preserves all intake specs identically.
	raw, err := CanonicalJSON(next)
	if err != nil {
		t.Fatalf("CanonicalJSON: %v", err)
	}
	var loaded AircraftModel
	if err := json.Unmarshal(raw, &loaded); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	if len(loaded.Geometry.Intakes) != 1 || loaded.Geometry.Intakes[0].Kind != pitot.Kind ||
		math.Abs(loaded.Geometry.Intakes[0].CaptureWidthM-pitot.CaptureWidthM) > 1e-9 {
		t.Fatalf("loaded intake mismatch: %+v", loaded.Geometry.Intakes)
	}
	if len(loaded.Geometry.SDucts) != 1 || math.Abs(loaded.Geometry.SDucts[0].LengthM-sduct.LengthM) > 1e-9 {
		t.Fatalf("loaded sduct mismatch: %+v", loaded.Geometry.SDucts)
	}
	if len(loaded.Geometry.Nozzles) != 1 || loaded.Geometry.Nozzles[0].Kind != noz.Kind {
		t.Fatalf("loaded nozzle mismatch: %+v", loaded.Geometry.Nozzles)
	}

	// Verify Undo -> Redo preserves intakes with 0 undo wipes and Clone() deep-copy isolation.
	undone, err := st.Undo()
	if err != nil {
		t.Fatalf("Store.Undo: %v", err)
	}
	if len(undone.Geometry.Intakes) != 0 || len(undone.Geometry.SDucts) != 0 || len(undone.Geometry.Nozzles) != 0 {
		t.Fatalf("expected 0 intakes after Undo, got %d/%d/%d",
			len(undone.Geometry.Intakes), len(undone.Geometry.SDucts), len(undone.Geometry.Nozzles))
	}

	redone, err := st.Redo()
	if err != nil {
		t.Fatalf("Store.Redo: %v", err)
	}
	if len(redone.Geometry.Intakes) != 1 || len(redone.Geometry.SDucts) != 1 || len(redone.Geometry.Nozzles) != 1 {
		t.Fatalf("expected 1 intake/sduct/nozzle restored after Redo, got %d/%d/%d",
			len(redone.Geometry.Intakes), len(redone.Geometry.SDucts), len(redone.Geometry.Nozzles))
	}

	cp, err := redone.Clone()
	if err != nil {
		t.Fatalf("Clone: %v", err)
	}
	cp.Geometry.Intakes[0].CaptureWidthM = 9.99
	if math.Abs(redone.Geometry.Intakes[0].CaptureWidthM-pitot.CaptureWidthM) > 1e-9 {
		t.Fatal("Clone() aliased Geometry.Intakes slice")
	}
}
