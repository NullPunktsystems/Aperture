package component

import (
	"fmt"
	"math"
	"sync"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
)

func makeCanopyArchContour(halfW, height float64, n int) [][2]float64 {
	pts := make([][2]float64, n)
	for i := 0; i < n; i++ {
		theta := math.Pi * float64(i) / float64(n-1)
		pts[i] = [2]float64{halfW * math.Cos(theta), height * math.Sin(theta)}
	}
	return pts
}

func TestOpenArchCanopyWatertightShellWithoutFlatBottomWall(t *testing.T) {
	contour := makeCanopyArchContour(0.55, 0.45, 17)
	spec := model.FuselageSpec{
		ID:              "canopy_arch_custom",
		Role:            "canopy",
		OpenLoop:        true,
		OpenArcStartDeg: 0,
		OpenArcEndDeg:   180,
		ShellThicknessM: 0.03,
		Sections: []model.FuselageSection{
			{StationX: 0.0, Width: 0.8, Height: 0.35, OpenLoop: true, OpenArcStartDeg: 0, OpenArcEndDeg: 180, ContourYZ: makeCanopyArchContour(0.40, 0.35, 17)},
			{StationX: 1.2, Width: 1.1, Height: 0.45, OpenLoop: true, OpenArcStartDeg: 0, OpenArcEndDeg: 180, ContourYZ: contour},
			{StationX: 2.4, Width: 0.8, Height: 0.35, OpenLoop: true, OpenArcStartDeg: 0, OpenArcEndDeg: 180, ContourYZ: makeCanopyArchContour(0.40, 0.35, 17)},
		},
	}

	ef, err := EvaluateFuselage(spec, 32)
	if err != nil {
		t.Fatalf("EvaluateFuselage open-arch canopy failed: %v", err)
	}
	if ef.Surface == nil || ef.WetArea <= 0 || ef.Volume <= 0 {
		t.Fatalf("expected valid open-arch canopy surface/wet/vol, got wet=%g vol=%g", ef.WetArea, ef.Volume)
	}

	// Verify watertight double-sided shell ring AND zero flat bottom wall across Y=0, Z=0.
	for i, ring := range ef.Rings {
		if len(ring.Ring3D) < 19 {
			t.Fatalf("ring %d too few points: %d", i, len(ring.Ring3D))
		}
		if ring.Ring3D[0].Dist(ring.Ring3D[len(ring.Ring3D)-1]) > 1e-12 {
			t.Fatalf("ring %d not watertight-closed", i)
		}
		// Full filled semicircle area for W=1.1, H=0.45 is ~0.5*pi*0.55*0.45 = 0.389 m^2.
		// A 3 cm thin-walled open arch has area ~ arcLen * 0.03 (~0.048 m^2) << 0.15 m^2.
		if ring.Area >= 0.15 {
			t.Fatalf("ring %d area=%.4f m^2 looks like a closed flat-bottom solid instead of a thin open arch shell", i, ring.Area)
		}
		// No vertex may lie on the flat bottom chord near Y=0, Z<=0.05 (inner arch crown is ~0.32..0.42m).
		for j, pt := range ring.Ring3D {
			if math.Abs(pt.Y) < 0.15 && pt.Z < 0.10 {
				t.Fatalf("ring %d vert %d at (Y=%.3f, Z=%.3f) indicates flat bottom wall across open arch", i, j, pt.Y, pt.Z)
			}
		}
	}
}

func TestEvaluateFuselageOpenArchConcurrentRaceFree(t *testing.T) {
	spec := model.FuselageSpec{
		ID:              "canopy_concurrent",
		Role:            "canopy",
		OpenLoop:        true,
		OpenArcStartDeg: 0,
		OpenArcEndDeg:   180,
		ShellThicknessM: 0.035,
		Sections: []model.FuselageSection{
			{StationX: 0.0, Width: 0.7, Height: 0.4, Shape: "ellipse"},
			{StationX: 1.5, Width: 1.0, Height: 0.6, Shape: "ellipse"},
			{StationX: 3.0, Width: 0.7, Height: 0.4, Shape: "ellipse"},
		},
	}
	base, err := EvaluateFuselage(spec, 32)
	if err != nil {
		t.Fatalf("baseline EvaluateFuselage failed: %v", err)
	}

	const workers = 8
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, err := EvaluateFuselage(spec, 32)
			if err != nil {
				errs <- err
				return
			}
			if got.WetArea != base.WetArea || got.Volume != base.Volume || len(got.Rings) != len(base.Rings) {
				errs <- fmt.Errorf("concurrent EvaluateFuselage mismatch: wet=%g vs %g, vol=%g vs %g, rings=%d vs %d",
					got.WetArea, base.WetArea, got.Volume, base.Volume, len(got.Rings), len(base.Rings))
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent EvaluateFuselage error: %v", err)
		}
	}
}
