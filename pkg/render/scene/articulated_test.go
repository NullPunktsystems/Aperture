package scene

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestBuildArticulatedAircraftRigAndHingeDirections(t *testing.T) {
	m := &model.AircraftModel{
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{
				{
					ID: "fuselage_main",
					Sections: []model.FuselageSection{
						{StationX: 0.0, Width: 0.1, Height: 0.1},
						{StationX: 5.0, Width: 1.6, Height: 1.2},
						{StationX: 14.0, Width: 1.4, Height: 1.0},
					},
				},
			},
			Wings: []model.WingSpec{
				{
					ID:        "main_wing",
					Role:      "main_wing",
					Symmetric: true,
					OriginCAD: math3d.Vec3{X: 5.5, Y: 0.6, Z: 0.1},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 4.2, SweepRad: 32 * math.Pi / 180},
						{SpanY: 5.2, Chord: 1.4, SweepRad: 32 * math.Pi / 180},
					},
				},
				{
					ID:        "hstab",
					Role:      "hstab",
					Symmetric: true,
					OriginCAD: math3d.Vec3{X: 11.2, Y: 0.5, Z: 0.2},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 2.2, SweepRad: 28 * math.Pi / 180},
						{SpanY: 2.6, Chord: 0.9, SweepRad: 28 * math.Pi / 180},
					},
				},
				{
					ID:        "vtail",
					Role:      "vtail",
					Symmetric: true,
					OriginCAD: math3d.Vec3{X: 11.0, Y: 0.7, Z: 0.4},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 2.4, Dihedral: 62 * math.Pi / 180, SweepRad: 35 * math.Pi / 180},
						{SpanY: 2.2, Chord: 1.0, Dihedral: 62 * math.Pi / 180, SweepRad: 35 * math.Pi / 180},
					},
				},
			},
			Controls: []model.ControlSurfaceSpec{
				{ID: "flap", ParentID: "main_wing", Type: "flap", Slot: model.SlotFlap, EtaIn: 0.16, EtaOut: 0.54, HingeFracIn: 0.72, HingeFracOut: 0.72, Symmetric: true},
				{ID: "aileron", ParentID: "main_wing", Type: "aileron", Slot: model.SlotAileron, EtaIn: 0.56, EtaOut: 0.91, HingeFracIn: 0.72, HingeFracOut: 0.72, Symmetric: true, AntiSym: true},
				{ID: "slat", ParentID: "main_wing", Type: "slat", Slot: model.SlotSlat, EtaIn: 0.18, EtaOut: 0.88, HingeFracIn: 0.14, HingeFracOut: 0.14, Symmetric: true},
				{ID: "elevator", ParentID: "hstab", Type: "elevator", Slot: model.SlotElevator, EtaIn: 0.14, EtaOut: 0.88, HingeFracIn: 0.70, HingeFracOut: 0.70, Symmetric: true},
				{ID: "ruddervator", ParentID: "vtail", Type: "ruddervator", Slot: model.SlotRudder, EtaIn: 0.12, EtaOut: 0.90, HingeFracIn: 0.70, HingeFracOut: 0.70, Symmetric: true},
			},
		},
	}

	rig := BuildArticulatedAircraftRig(m)
	if rig == nil || rig.Static == nil || rig.Static.TriangleCount() == 0 {
		t.Fatal("expected non-empty static airframe mesh")
	}
	if len(rig.Surfaces) != 10 {
		t.Fatalf("expected 10 articulated control surfaces (2x flap/aileron/slat/elevator/ruddervator), got %d", len(rig.Surfaces))
	}

	kindsSeen := make(map[string]int, len(rig.Surfaces))
	for _, s := range rig.Surfaces {
		kindsSeen[s.Kind]++
		if s.Mesh == nil || s.Mesh.TriangleCount() == 0 {
			t.Fatalf("surface %s has empty mesh", s.Name)
		}
		if norm := s.HingeAxis.Norm(); norm < 0.99 || norm > 1.01 {
			t.Fatalf("surface %s hinge axis not unit length: %.4f", s.Name, norm)
		}

		c0 := meshCentroid(s.Mesh)
		switch s.Kind {
		case "flap":
			ang := s.SignedRotationDeg(ControlDeflections{FlapDeg: 25.0})
			c1 := RotatePointAroundHinge(c0, s.HingeOrigin, s.HingeAxis, ang)
			if c1.Z >= c0.Z-0.01 {
				t.Errorf("surface %s (+25 deg flap): expected TE drop (-Z), got dz=%.4f", s.Name, c1.Z-c0.Z)
			}
		case "aileron":
			ang := s.SignedRotationDeg(ControlDeflections{AileronDeg: 20.0})
			c1 := RotatePointAroundHinge(c0, s.HingeOrigin, s.HingeAxis, ang)
			if s.Side > 0 && c1.Z <= c0.Z+0.01 {
				t.Errorf("starboard %s (+20 deg aileron): expected TE UP (+Z), got dz=%.4f", s.Name, c1.Z-c0.Z)
			}
			if s.Side < 0 && c1.Z >= c0.Z-0.01 {
				t.Errorf("port %s (+20 deg aileron): expected TE DOWN (-Z), got dz=%.4f", s.Name, c1.Z-c0.Z)
			}
		case "slat":
			ang := s.SignedRotationDeg(ControlDeflections{SlatDeg: 20.0})
			c1 := RotatePointAroundHinge(c0, s.HingeOrigin, s.HingeAxis, ang)
			if c1.Z >= c0.Z-0.005 {
				t.Errorf("surface %s (+20 deg slat): expected LE droop (-Z), got dz=%.4f", s.Name, c1.Z-c0.Z)
			}
		case "elevator":
			ang := s.SignedRotationDeg(ControlDeflections{ElevatorDeg: 20.0})
			c1 := RotatePointAroundHinge(c0, s.HingeOrigin, s.HingeAxis, ang)
			if c1.Z <= c0.Z+0.01 {
				t.Errorf("surface %s (+20 deg elevator): expected TE UP (+Z), got dz=%.4f", s.Name, c1.Z-c0.Z)
			}
		case "ruddervator":
			ang := s.SignedRotationDeg(ControlDeflections{RudderDeg: 22.0})
			c1 := RotatePointAroundHinge(c0, s.HingeOrigin, s.HingeAxis, ang)
			if c1.Y <= c0.Y+0.01 {
				t.Errorf("surface %s (+22 deg rudder): expected TE RIGHT (+Y), got dy=%.4f", s.Name, c1.Y-c0.Y)
			}
		}
	}

	for _, want := range []string{"flap", "aileron", "slat", "elevator", "ruddervator"} {
		if kindsSeen[want] != 2 {
			t.Errorf("expected 2 %q surfaces (port + starboard), got %d", want, kindsSeen[want])
		}
	}
}

func meshCentroid(mb *MeshBuffer) math3d.Vec3 {
	n := len(mb.Positions) / 3
	if n == 0 {
		return math3d.Vec3{}
	}
	var sum math3d.Vec3
	for i := 0; i < n; i++ {
		sum.X += float64(mb.Positions[i*3])
		sum.Y += float64(mb.Positions[i*3+1])
		sum.Z += float64(mb.Positions[i*3+2])
	}
	return sum.Scale(1.0 / float64(n))
}
