package app

import (
	"math"
	"sync"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/livery"
	"github.com/NullPunktsystems/Aperture/pkg/mass"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestHealthFormal007RejectsNonFiniteMACAndCGYZ(t *testing.T) {
	t.Parallel()

	baseModel, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}
	goodMass := mass.InertiaState{MassKg: 100, CGCAD: math3d.Vec3{X: 2.0, Y: 0, Z: 0}}
	goodAero := LiveAeroState{MAC: 1.5, CLAlpha: 5.0, CmAlpha: -0.5, XNP: 2.15, XCG: 2.0}

	// PoV 1: NaN aero.MAC must trigger HEALTH-FORMAL-007 FAIL.
	badAero := goodAero
	badAero.MAC = math.NaN()
	if item := checkHealthFormalInvariants(baseModel, nil, goodMass, badAero); item.Severity != HealthFail {
		t.Fatalf("VULN-AP-02: HEALTH-FORMAL-007 passed with NaN aero.MAC (got %+v)", item)
	}

	// PoV 2: NaN massSt.CGCAD.Y must trigger HEALTH-FORMAL-007 FAIL.
	badMass := goodMass
	badMass.CGCAD.Y = math.NaN()
	if item := checkHealthFormalInvariants(baseModel, nil, badMass, goodAero); item.Severity != HealthFail {
		t.Fatalf("VULN-AP-02: HEALTH-FORMAL-007 passed with NaN massSt.CGCAD.Y (got %+v)", item)
	}

	// PoV 3: Inf item.CGCAD.Z must trigger HEALTH-FORMAL-007 FAIL.
	mInf, err := baseModel.Clone()
	if err != nil {
		t.Fatal(err)
	}
	mInf.MassItems = append(mInf.MassItems, model.MassItem{
		Name:   "bad_z",
		MassKg: 5.0,
		CGCAD:  math3d.Vec3{X: 2.0, Y: 0.0, Z: math.Inf(1)},
	})
	if item := checkHealthFormalInvariants(mInf, nil, goodMass, goodAero); item.Severity != HealthFail {
		t.Fatalf("VULN-AP-02: HEALTH-FORMAL-007 passed with +Inf MassItem.CGCAD.Z (got %+v)", item)
	}
}

func TestUndoRedoAndIntentBridgeConcurrentRaceStress(t *testing.T) {
	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.Close()

	var wg sync.WaitGroup
	// Goroutine 1: Rapid livery edits with Undo stack pushes.
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 20; i++ {
			ctrl.ApplyLiveryWithUndo("stress-livery", func(l *livery.LiverySpec) {
				if l.ComponentMaterials == nil {
					l.ComponentMaterials = make(map[string]string)
				}
				l.ComponentMaterials["fuselage"] = "cad_primer_gray"
			})
		}
	}()

	// Goroutine 2: Concurrent Undo/Redo cycling.
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 25; i++ {
			_ = ctrl.Undo()
			_ = ctrl.Redo()
		}
	}()

	// Goroutine 3: Concurrent IntentBridge toggle/snapshot/cancel.
	wg.Add(1)
	go func() {
		defer wg.Done()
		bridge := ctrl.IntentBridge()
		for i := 0; i < 25; i++ {
			ctrl.ToggleIntentBar()
			_ = bridge.Snapshot()
			bridge.Dismiss()
			bridge.Cancel()
		}
	}()

	wg.Wait()
}

func TestLiveVnSnapshotConcurrentReadWriteRaceFree(t *testing.T) {
	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.Close()

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 100; i++ {
			ctrl.mu.Lock()
			ctrl.LiveVn.NMax = 3.8 + float64(i%3)*0.1
			ctrl.mu.Unlock()
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 100; i++ {
			_ = ctrl.LiveVnSnapshot()
		}
	}()
	wg.Wait()
}
