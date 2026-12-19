package livebackend

import (
	"context"
	"sync"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
)

func TestLiveBackendConcurrentHardwareReadWrite_R3_5(t *testing.T) {
	c172, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}
	lb := &LiveBackend{}
	baseHW := hardware.DefaultLayoutForModel(c172)
	lb.setActiveHardware(baseHW)

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 20; i++ {
			cl := baseHW.Clone()
			if len(cl.Items) > 0 {
				cl.Items[0].DryMassKg += float64(i)
			}
			lb.setActiveHardware(cl)
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 20; i++ {
			if _, err := lb.handleMassCompute(context.Background(), c172, nil); err != nil {
				t.Errorf("handleMassCompute: %v", err)
				return
			}
		}
	}()
	wg.Wait()
}
