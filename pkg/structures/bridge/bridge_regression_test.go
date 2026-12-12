package bridge

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/structures"
)

func TestWingboxStiffnessGModFallbackAndFlutterPoints(t *testing.T) {
	t.Parallel()

	// Custom MaterialSpec omitting GModPa must derive isotropic G = E / (2*(1+nu)) instead of GJ == 0.
	bxNoG := structures.WingboxStationSpec{
		BoxWidthM:     0.8,
		BoxHeightM:    0.2,
		SkinUpperM:    0.004,
		SkinLowerM:    0.004,
		SparWebFrontM: 0.005,
		SparWebRearM:  0.005,
		Material: structures.MaterialSpec{
			Name:   "Custom-Al",
			EModPa: 70e9,
			Nu:     0.33,
			GModPa: 0, // Omitted by caller
		},
	}
	ei, gj := wingboxSectionStiffness(bxNoG)
	if math.IsNaN(ei) || math.IsNaN(gj) || ei <= 0 || gj <= 0 {
		t.Fatalf("expected positive finite (EI, GJ) with derived GModPa, got EI=%g GJ=%g", ei, gj)
	}

	// NaN EModPa and NaN section dimensions must fall back cleanly without NaN leakage.
	bxNaN := structures.WingboxStationSpec{
		BoxWidthM:  math.NaN(),
		BoxHeightM: math.NaN(),
		Material:   structures.MaterialSpec{EModPa: math.NaN(), GModPa: math.NaN(), Nu: math.NaN()},
	}
	eiNaN, gjNaN := wingboxSectionStiffness(bxNaN)
	if math.IsNaN(eiNaN) || math.IsNaN(gjNaN) || eiNaN <= 0 || gjNaN <= 0 {
		t.Fatalf("expected positive finite fallback (EI, GJ) on NaN inputs, got EI=%g GJ=%g", eiNaN, gjNaN)
	}

	fl := structures.SolvePKFlutter2DOF(structures.TypicalSectionSpec{
		SemiChordB:  0.9,
		MassPerSpan: 95.0,
		StaticUnbal: 8.5,
		InertiaEA:   18.0,
		OmegaH:      32.0,
		OmegaTheta:  85.0,
		AH:          -0.3,
		ZetaH:       0.02,
		ZetaTheta:   0.02,
		RhoKgM3:     1.225,
	}, 20.0, 450.0, 250.0, 20)
	if len(fl.Points) != (20+1)*2 {
		t.Fatalf("expected %d flutter points, got %d", (20+1)*2, len(fl.Points))
	}
}
