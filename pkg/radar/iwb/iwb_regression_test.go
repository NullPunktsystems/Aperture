package iwb

import (
	"sync"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestOrdnanceLibraryConcurrentIsolationAndOriginOffset(t *testing.T) {
	t.Parallel()

	// Concurrent callers mutating OrdnanceLibrary() must never race or corrupt cached entries.
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < 25; i++ {
				lib := OrdnanceLibrary()
				if len(lib) == 0 {
					t.Errorf("empty OrdnanceLibrary")
					return
				}
				for k, v := range lib {
					v.MassKg = float64(id*1000 + i)
					lib[k] = v
					delete(lib, k)
					break
				}
			}
		}(g)
	}
	wg.Wait()

	fresh := OrdnanceLibrary()
	if len(fresh) < 4 {
		t.Fatalf("cached OrdnanceLibrary was mutated by callers: len=%d", len(fresh))
	}

	// Fuselage with non-zero OriginCAD.X must align global BaySpec.OriginCAD.X with local StationX.
	m := &model.AircraftModel{
		Ref: model.ReferenceGeom{SRef: 40},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{{
				ID:        "fus_offset",
				OriginCAD: math3d.Vec3{X: 10.0},
				Sections: []model.FuselageSection{
					{StationX: 0.0, Width: 0.5, Height: 0.5},
					{StationX: 5.0, Width: 2.6, Height: 1.8},
					{StationX: 10.0, Width: 2.6, Height: 1.8},
				},
			}},
		},
	}
	bay := BaySpec{
		ID:        "center_bay",
		OriginCAD: math3d.Vec3{X: 15.5}, // Local StationX = 5.5..9.5 where Width=2.6, Height=1.8
		LengthM:   4.0,
		WidthM:    1.4,
		DepthM:    0.8,
	}
	rep := ValidateLoadout(m, bay, nil, 0.01)
	if !rep.FitsInFuselage {
		t.Fatalf("expected bay at global X=15.5..19.5 to fit fuselage shifted to OriginCAD.X=10.0, issues=%v", rep.Issues)
	}
}
