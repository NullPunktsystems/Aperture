package bridge

import (
	"context"
	"testing"

	fbridge "github.com/cinderflaer/aperture/pkg/flight/bridge"
	"github.com/cinderflaer/aperture/pkg/model"
	"github.com/cinderflaer/aperture/pkg/refdata"
)

func TestSizeAircraftStructuresRef1Ref2Ref3(t *testing.T) {
	builders := []struct {
		name string
		fn   func() (*model.AircraftModel, error)
	}{
		{"Ref1C172", refdata.Ref1C172},
		{"Ref2B747", refdata.Ref2B747},
		{"Ref3F16", refdata.Ref3F16},
	}

	for _, b := range builders {
		t.Run(b.name, func(t *testing.T) {
			m, err := b.fn()
			if err != nil {
				t.Fatalf("%s: %v", b.name, err)
			}
			adb, err := fbridge.BuildAeroDBForModel(m)
			if err != nil {
				t.Fatalf("BuildAeroDBForModel: %v", err)
			}
			rep, err := SizeAircraftStructures(context.Background(), m, adb, SizingOptions{AutoSizeMoS: true})
			if err != nil {
				t.Fatalf("SizeAircraftStructures(%s): %v", b.name, err)
			}
			if len(rep.Vn.Corners) < 5 {
				t.Fatalf("expected >=5 V-n corners, got %d", len(rep.Vn.Corners))
			}
			if len(rep.Sizing.Spars) == 0 || len(rep.Sizing.Ribs) == 0 || len(rep.Sizing.FastenerJoints) == 0 {
				t.Fatalf("incomplete StructuralSizingResult for %s: %+v", b.name, rep.Sizing)
			}
			if rep.Sizing.MinOverallMoS < 0 {
				t.Fatalf("%s auto-sized wingbox still has negative MoS: %.3f", b.name, rep.Sizing.MinOverallMoS)
			}
			if len(rep.Sizing.FlutterTable) == 0 {
				t.Fatalf("%s missing flutter V-g-omega table", b.name)
			}
		})
	}
}
