package gpuvk

import (
	"testing"

	"github.com/cinderflaer/aperture/pkg/math3d"
	"github.com/cinderflaer/aperture/pkg/model"
	"github.com/cinderflaer/aperture/pkg/render/camera"
	"github.com/cinderflaer/aperture/pkg/render/pick"
	"github.com/cinderflaer/aperture/pkg/render/scene"
	"github.com/cinderflaer/aperture/pkg/render/swrast"
)

func TestBuildSceneGeometryFailingWingCrimsonTint(t *testing.T) {
	t.Parallel()

	m := &model.AircraftModel{
		Meta: model.AircraftMetadata{ID: "fail-tint-test", Name: "Detached Wing Test"},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{{
				ID: "fuselage", Name: "Fuselage",
				Sections: []model.FuselageSection{
					{StationX: 0.0, Width: 0.2, Height: 0.2},
					{StationX: 5.0, Width: 1.4, Height: 1.4},
					{StationX: 12.0, Width: 0.8, Height: 0.8},
				},
			}},
			Wings: []model.WingSpec{{
				ID: "main_wing", Name: "Main Wing", Role: "main_wing", Symmetric: true,
				OriginCAD: math3d.Vec3{X: 4.5, Y: 3.0, Z: 0}, // detached 3 m from fuselage
				Sections: []model.WingSection{
					{SpanY: 0.0, Chord: 2.5},
					{SpanY: 4.0, Chord: 1.0},
				},
			}},
		},
	}

	mb := scene.BuildAircraftPreviewMesh(m)
	compNames := scene.BuildComponentNames(m)
	opts := swrast.Options{
		Camera:    camera.DefaultIso(),
		Shading:   swrast.ShadingMatte,
		DarkTheme: true,
	}

	// 1. With FailingComponentIDs containing "main_wing", wing vertices (compID=2)
	// must be strongly tinted crimson (#DC2626), while fuselage vertices (compID=1) stay neutral.
	scFail := &scene.Scene{
		Primary:             mb,
		CompNames:           compNames,
		FailingComponentIDs: []string{"main_wing"},
	}
	geoFail := buildSceneGeometry(scFail, opts)

	var fuseCount, wingCount int
	for _, v := range geoFail.opaqueVerts {
		compID, _ := pick.DecodePickID(v.pickID)
		switch compID {
		case 1:
			fuseCount++
			if v.r-v.b > 0.15 {
				t.Fatalf("fuselage vertex unexpectedly tinted red: rgb=(%.3f, %.3f, %.3f)", v.r, v.g, v.b)
			}
		case 2:
			wingCount++
			if v.r < 0.78 || v.g > 0.38 || v.b > 0.38 {
				t.Fatalf("detached wing vertex missing crimson tint (#DC2626): rgb=(%.3f, %.3f, %.3f)", v.r, v.g, v.b)
			}
			if v.rr < 0.80 || v.rg > 0.25 || v.rb > 0.25 || v.rStr < 0.80 {
				t.Fatalf("detached wing vertex missing crimson rim: rim=(%.3f, %.3f, %.3f) str=%.2f", v.rr, v.rg, v.rb, v.rStr)
			}
		}
	}
	if fuseCount == 0 || wingCount == 0 {
		t.Fatalf("expected non-zero fuselage (%d) and wing (%d) vertices", fuseCount, wingCount)
	}

	// 2. Without FailingComponentIDs, wing vertices must remain untinted neutral gray.
	scClean := &scene.Scene{
		Primary:   mb,
		CompNames: compNames,
	}
	geoClean := buildSceneGeometry(scClean, opts)
	for _, v := range geoClean.opaqueVerts {
		compID, _ := pick.DecodePickID(v.pickID)
		if compID == 2 && v.r-v.b > 0.15 {
			t.Fatalf("clean wing vertex unexpectedly tinted red: rgb=(%.3f, %.3f, %.3f)", v.r, v.g, v.b)
		}
	}
}
