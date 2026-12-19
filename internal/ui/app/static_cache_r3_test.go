package app

import (
	"context"
	"sync"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestStaticPhysicsCacheKeyAndInvalidation_R3_3(t *testing.T) {
	base := &hardware.HardwareLayout{
		FuelFraction: 1.0,
		Items: []hardware.HardwareItem{{
			ID:          "eng1",
			CatalogID:   "pt6a",
			PositionCAD: math3d.Vec3{X: 1, Y: 0, Z: 0},
			LengthM:     1.0,
			WidthM:      0.5,
			HeightM:     0.5,
			DryMassKg:   150.0,
			ThrustSLkN:  5.0,
			PowerDrawKW: 1.2,
			DragAreaM2:  0.02,
		}},
	}
	h0 := hardwareCacheKey(base, nil, nil)

	modMass := base.Clone()
	modMass.Items[0].DryMassKg = 250.0
	if hardwareCacheKey(modMass, nil, nil) == h0 {
		t.Fatal("hardwareCacheKey did not change when DryMassKg changed")
	}

	modThrust := base.Clone()
	modThrust.Items[0].ThrustSLkN = 9.0
	if hardwareCacheKey(modThrust, nil, nil) == h0 {
		t.Fatal("hardwareCacheKey did not change when ThrustSLkN changed")
	}

	modRCS := base.Clone()
	modRCS.Items[0].RCSBoostDBsm = 6.0
	if hardwareCacheKey(modRCS, nil, nil) == h0 {
		t.Fatal("hardwareCacheKey did not change when RCSBoostDBsm changed")
	}

	c172, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}
	ctrl, err := NewController(func() {})
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	ctrl.SetModel(c172)
	ctrl.mu.Lock()
	ctrl.cachedStaticPhysValid = true
	ctrl.cachedStaticPhys = &staticPhysicsCache{}
	ctrl.mu.Unlock()

	ctrl.clearWave46Stores()
	ctrl.mu.RLock()
	stillValid := ctrl.cachedStaticPhysValid || ctrl.cachedStaticPhys != nil
	ctrl.mu.RUnlock()
	if stillValid {
		t.Fatal("clearWave46Stores must invalidate cachedStaticPhys")
	}
}

func TestCloneLiveHardwareAndSnapshotRace_R3_2_R3_4(t *testing.T) {
	c172, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}
	ctrl, err := NewController(func() {})
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	ctrl.SetModel(c172)
	ctrl.RefreshLivePhysics(context.Background())

	// R3-2: Verify static-cache hit preserves active LiveFlight state.
	ctrl.mu.Lock()
	ctrl.LiveFlight.ActiveManeuver = "Pitch Doublet"
	ctrl.LiveFlight.SimRunning = true
	ctrl.mu.Unlock()
	ctrl.SetAeroMach(0.32)
	ctrl.RefreshLivePhysics(context.Background())
	snap := ctrl.SnapshotLivePhysics()
	if snap.LiveFlight.ActiveManeuver != "Pitch Doublet" || !snap.LiveFlight.SimRunning {
		t.Fatalf("static-cache hit clobbered active LiveFlight: %+v", snap.LiveFlight)
	}

	// R3-4: Concurrent readers via SnapshotLivePhysics + CloneLiveHardware vs SetAeroMach/RefreshLivePhysics.
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 4; i++ {
			ctrl.SetAeroMach(0.25 + 0.02*float64(i))
			ctrl.RefreshLivePhysics(context.Background())
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 40; i++ {
			_ = ctrl.SnapshotLivePhysics()
			_ = ctrl.CloneLiveHardware()
		}
	}()
	wg.Wait()
}
