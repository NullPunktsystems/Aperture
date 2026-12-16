package mesh

import (
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestNoseconeMeshesWatertight(t *testing.T) {
	for _, law := range []string{"conical", "tangent_ogive", "secant_ogive", "von_karman"} {
		spec := model.FuselageSpec{
			ID: "nc_" + law, Role: "nosecone", NoseconeLaw: law,
			NoseconeLengthM: 0.50, NoseconeBaseDiaM: 0.14,
			Sections: component.BuildNoseconeSections(law, 0.50, 0.14, 17),
		}
		ef, err := component.EvaluateFuselage(spec, 24)
		if err != nil {
			t.Fatalf("%s EvaluateFuselage: %v", law, err)
		}
		pm := BuildFuselageMesh(ef, 1, 1)
		if pm == nil || len(pm.Faces) == 0 {
			t.Fatalf("%s BuildFuselageMesh returned empty mesh", law)
		}
		if !pm.IsWatertight() {
			t.Fatalf("%s nosecone mesh is not watertight", law)
		}
		if pm.Volume() <= 0 || pm.WetArea() <= 0 {
			t.Fatalf("%s invalid mesh volume=%g wet=%g", law, pm.Volume(), pm.WetArea())
		}
	}
}

func TestBuildPropellerAndNacelleMeshesWatertight(t *testing.T) {
	ep, err := component.EvaluatePropeller(component.PropellerSpec{
		ID: "prop_3b", OriginCAD: math3d.Vec3{X: 0, Y: 0, Z: 0},
		DiameterM: 0.65, PitchM: 0.42, Blades: 3, SpinnerDiaM: 0.11, Config: component.PropConfigTractor,
	}, 10)
	if err != nil {
		t.Fatalf("EvaluatePropeller: %v", err)
	}
	shells := BuildPropellerMeshes(ep, 10, 1)
	if len(shells) != 4 { // 1 spinner + 3 blades
		t.Fatalf("expected 4 propeller shells (spinner + 3 blades), got %d", len(shells))
	}
	for i, sh := range shells {
		if !sh.IsWatertight() {
			t.Fatalf("propeller shell %d is not watertight", i)
		}
		if sh.Volume() <= 0 {
			t.Fatalf("propeller shell %d non-positive volume=%g", i, sh.Volume())
		}
	}

	nac := model.NacelleSpec{
		ID: "nac_sym", Name: "Twin Nacelle",
		OriginCAD: math3d.Vec3{X: 1.0, Y: 1.2, Z: -0.2},
		Length:    1.4, InletDia: 0.34, MaxDia: 0.42, ExitDia: 0.28,
		InletType: "pitot", NozzleType: "convergent", Symmetric: true,
	}
	nacShells := BuildNacelleMeshes(nac, 11, 1)
	if len(nacShells) != 2 {
		t.Fatalf("expected 2 symmetric nacelle shells, got %d", len(nacShells))
	}
	for i, sh := range nacShells {
		if !sh.IsWatertight() || sh.Volume() <= 0 {
			t.Fatalf("nacelle shell %d not watertight or non-positive vol=%g", i, sh.Volume())
		}
	}
}
