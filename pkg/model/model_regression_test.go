package model

import (
	"math"
	"sync"
	"testing"

	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestStoreEmptyBatchCommandNoRaceAndImmutability(t *testing.T) {
	t.Parallel()

	store, err := NewStore(sampleAircraft())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	snap0 := store.Snapshot()
	origParent := snap0.ParentRev
	origRev := snap0.Revision

	// Concurrent lock-free Snapshot() readers while writer commits empty BatchCommands & FuncCommands.
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for r := 0; r < 8; r++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
					s := store.Snapshot()
					if s == nil || s.Revision == "" || s.Ref.SRef <= 0 {
						t.Errorf("invalid concurrent snapshot: %+v", s)
						return
					}
					if snap0.ParentRev != origParent || snap0.Revision != origRev {
						t.Errorf("immutable initial snapshot mutated: parent=%q rev=%q", snap0.ParentRev, snap0.Revision)
						return
					}
				}
			}
		}()
	}

	for i := 0; i < 40; i++ {
		if _, _, err := store.Commit(&BatchCommand{BatchID: "empty", Label: "No-op batch"}); err != nil {
			close(stop)
			wg.Wait()
			t.Fatalf("Commit empty BatchCommand: %v", err)
		}
		v := 16.2 + float64(i)*0.05
		_, _, err := store.Commit(&FuncCommand{
			CmdID: "sref",
			Desc:  "update sref",
			Paths: []string{"ref.s_ref"},
			DoFn:  func(m *AircraftModel) error { m.Ref.SRef = v; return nil },
		})
		if err != nil {
			close(stop)
			wg.Wait()
			t.Fatalf("Commit FuncCommand: %v", err)
		}
	}
	close(stop)
	wg.Wait()
}

func TestCloneDeepCopyIsolationAndNilGuards(t *testing.T) {
	t.Parallel()

	orig := sampleAircraft()
	orig.Meta.Tags = []string{"trainer", "ga"}
	orig.Geometry.Wings[0].Sections[0].Airfoil.UpperCST = []float64{0.18, 0.22}
	orig.Geometry.Wings[0].Sections[0].Airfoil.LowerCST = []float64{-0.12, -0.08}
	orig.Geometry.Fuselages = []FuselageSpec{{
		ID: "fus",
		Sections: []FuselageSection{{
			StationX:  1.0,
			ContourYZ: [][2]float64{{0.5, 0}, {0, 0.5}},
		}},
	}}
	orig.Geometry.Nacelles = []NacelleSpec{{ID: "nac1", Length: 2.5}}
	orig.Geometry.Controls = []ControlSurfaceSpec{{ID: "elev", Slot: SlotElevator}}
	orig.Geometry.Stores = []StoreSpec{{ID: "tank", MassKg: 120}}
	orig.MassItems = []MassItem{{ID: "pilot", MassKg: 85, CGCAD: math3d.Vec3{X: 2.0}}}
	orig.Propulsion = []PropulsionSpec{{ID: "eng1", Count: 1, MaxThrustN: 2500}}

	cp, err := orig.Clone()
	if err != nil {
		t.Fatalf("Clone: %v", err)
	}
	cp.Meta.Tags[0] = "mutated"
	cp.Geometry.Wings[0].Sections[0].Airfoil.UpperCST[0] = 9.99
	cp.Geometry.Wings[0].Sections[0].Airfoil.LowerCST[0] = -9.99
	cp.Geometry.Fuselages[0].Sections[0].ContourYZ[0][0] = 99.0
	cp.Geometry.Nacelles[0].ID = "mut"
	cp.Geometry.Controls[0].ID = "mut"
	cp.Geometry.Stores[0].ID = "mut"
	cp.MassItems[0].MassKg = 999
	cp.Propulsion[0].MaxThrustN = 999999
	cp.FCS.Gains["kp"] = 999.0

	if orig.Meta.Tags[0] != "trainer" ||
		orig.Geometry.Wings[0].Sections[0].Airfoil.UpperCST[0] != 0.18 ||
		orig.Geometry.Wings[0].Sections[0].Airfoil.LowerCST[0] != -0.12 ||
		orig.Geometry.Fuselages[0].Sections[0].ContourYZ[0][0] != 0.5 ||
		orig.Geometry.Nacelles[0].ID != "nac1" ||
		orig.Geometry.Controls[0].ID != "elev" ||
		orig.Geometry.Stores[0].ID != "tank" ||
		orig.MassItems[0].MassKg != 85 ||
		orig.Propulsion[0].MaxThrustN != 2500 ||
		orig.FCS.Gains["kp"] != 1.2 {
		t.Fatal("Clone() shared mutable slice or map backing storage with original AircraftModel")
	}

	// Nil guards across AircraftModel, Commands, Store, and NaN section/arc helpers.
	var nilModel *AircraftModel
	if err := nilModel.Finalize(); err == nil {
		t.Fatal("expected error for (*AircraftModel)(nil).Finalize()")
	}
	var nilBatch *BatchCommand
	if _, _, err := nilBatch.Apply(orig); err == nil {
		t.Fatal("expected error for (*BatchCommand)(nil).Apply")
	}
	noUndo := &FuncCommand{CmdID: "one-way", DoFn: func(m *AircraftModel) error { return nil }}
	if _, _, err := noUndo.Inverse().Apply(orig); err == nil {
		t.Fatal("expected error when applying Inverse() of FuncCommand with nil UndoFn")
	}
	var nilStore *Store
	if nilStore.Snapshot() != nil {
		t.Fatal("expected nil Snapshot on nil Store")
	}
	if _, _, err := nilStore.Commit(noUndo); err == nil {
		t.Fatal("expected error on nilStore.Commit")
	}

	fus := FuselageSpec{
		OpenLoop:        true,
		OpenArcStartDeg: math.NaN(),
		OpenArcEndDeg:   math.NaN(),
		Sections: []FuselageSection{
			{StationX: 3.0},
			{StationX: math.NaN()},
			{StationX: 1.0},
		},
	}
	_ = fus.SortSections(0)
	if fus.Sections[0].StationX != 1.0 || fus.Sections[1].StationX != 3.0 || !math.IsNaN(fus.Sections[2].StationX) {
		t.Fatalf("unexpected NaN-safe SortSections order: %+v", fus.Sections)
	}
	open, sDeg, eDeg := fus.EffectiveOpenArc(fus.Sections[0])
	if !open || math.IsNaN(sDeg) || math.IsNaN(eDeg) || sDeg != 180.0 || eDeg != 360.0 {
		t.Fatalf("EffectiveOpenArc leaked NaN: (%v, %g, %g)", open, sDeg, eDeg)
	}
}
