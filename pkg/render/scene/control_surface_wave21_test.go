package scene

import (
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	gjscene "github.com/NullPunktsystems/Gongjang-core/pkg/render/scene"
)

func TestWave21_MicroUAVFinRudderRendersAt012m(t *testing.T) {
	fin := model.WingSpec{
		ID:        "micro_vstab",
		Name:      "Micro Fin",
		Role:      "vstab",
		Symmetric: false,
		OriginCAD: math3d.Vec3{X: 0.4, Y: 0, Z: 0.02},
		Sections: []model.WingSection{
			{SpanY: 0.0, Chord: 0.10, Dihedral: 1.57079632679, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0009"}},
			{SpanY: 0.12, Chord: 0.06, Dihedral: 1.57079632679, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0009"}},
		},
	}
	controls := []model.ControlSurfaceSpec{
		{
			ID:           "micro_vstab-rudder",
			ParentID:     fin.ID,
			Type:         "rudder",
			Slot:         model.SlotRudder,
			EtaIn:        0.08,
			EtaOut:       0.92,
			HingeFracIn:  0.66,
			HingeFracOut: 0.66,
		},
	}

	mb := &MeshBuffer{}
	panelID := uint32(1)
	appendWingWithControlsCore(mb, fin, controls, 1, &panelID, ControlDeflections{RudderDeg: 10}, nil)

	ctrlTris := 0
	for i := 0; i < mb.TriangleCount(); i++ {
		if mb.PanelID[i]&PanelFlagControlSurface != 0 {
			ctrlTris++
		}
	}
	if ctrlTris == 0 {
		t.Fatalf("expected 0.12m micro-UAV fin rudder to emit control surface triangles, got 0")
	}
}

func TestWave21_PairedElevonSideTaggingAndSpanEditZeroOverlap(t *testing.T) {
	wing := model.WingSpec{
		ID:        "delta_wing",
		Name:      "Delta Wing",
		Role:      "main_wing",
		Symmetric: true,
		OriginCAD: math3d.Vec3{X: 0.5, Y: 0, Z: 0},
		Sections: []model.WingSection{
			{SpanY: 0.0, Chord: 1.2, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
			{SpanY: 1.0, Chord: 0.5, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
		},
	}
	// Paired elevons with DIFFERENT spans after editing left elevon.
	controls := []model.ControlSurfaceSpec{
		{
			ID:           "delta_wing-elevon-l",
			ParentID:     wing.ID,
			Type:         "elevon",
			Slot:         model.SlotLeftElevon,
			EtaIn:        0.20,
			EtaOut:       0.60,
			HingeFracIn:  0.72,
			HingeFracOut: 0.72,
			Symmetric:    false,
		},
		{
			ID:           "delta_wing-elevon-r",
			ParentID:     wing.ID,
			Type:         "elevon",
			Slot:         model.SlotRightElevon,
			EtaIn:        0.14,
			EtaOut:       0.88,
			HingeFracIn:  0.72,
			HingeFracOut: 0.72,
			Symmetric:    false,
		},
	}

	checkSelection := func(selectedID string, expectPortSelected, expectStbdSelected bool) {
		t.Helper()
		mb := &MeshBuffer{}
		panelID := uint32(1)
		var portEmitted, stbdEmitted int
		appendWingWithControlsCore(mb, wing, controls, 1, &panelID, ControlDeflections{
			SelectedControlID: selectedID,
		}, func(_ model.WingSpec, _ []wingSectionAnchor, cs resolvedControlSurface, sign float64, _ uint32, _ *uint32) {
			if sign < 0 {
				portEmitted++
				if cs.id != "delta_wing-elevon-l" {
					t.Errorf("port wing emitted wrong elevon %q (want delta_wing-elevon-l)", cs.id)
				}
			} else {
				stbdEmitted++
				if cs.id != "delta_wing-elevon-r" {
					t.Errorf("starboard wing emitted wrong elevon %q (want delta_wing-elevon-r)", cs.id)
				}
			}
		})

		if portEmitted != 1 || stbdEmitted != 1 {
			t.Fatalf("expected exactly 1 elevon per side (zero overlap), got port=%d stbd=%d", portEmitted, stbdEmitted)
		}

		// Also run with nil emitSurface so actual triangles are emitted into mb for highlight verification.
		mbVis := &MeshBuffer{}
		panelID2 := uint32(1)
		appendWingWithControlsCore(mbVis, wing, controls, 1, &panelID2, ControlDeflections{
			SelectedControlID: selectedID,
		}, nil)

		portSelTris, stbdSelTris := 0, 0
		for ti := 0; ti < mbVis.TriangleCount(); ti++ {
			if mbVis.PanelID[ti]&gjscene.PanelFlagSubSelected == 0 {
				continue
			}
			i0 := mbVis.Indices[ti*3]
			y := mbVis.Positions[i0*3+1]
			if y < 0 {
				portSelTris++
			} else if y > 0 {
				stbdSelTris++
			}
		}
		if (portSelTris > 0) != expectPortSelected {
			t.Fatalf("selectedID=%q: portSelTris=%d, expectPortSelected=%v", selectedID, portSelTris, expectPortSelected)
		}
		if (stbdSelTris > 0) != expectStbdSelected {
			t.Fatalf("selectedID=%q: stbdSelTris=%d, expectStbdSelected=%v", selectedID, stbdSelTris, expectStbdSelected)
		}
	}

	checkSelection("delta_wing-elevon-l", true, false)
	checkSelection("delta_wing-elevon-r", false, true)
}
