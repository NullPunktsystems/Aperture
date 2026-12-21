package scene

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	gjscene "github.com/NullPunktsystems/Gongjang-core/pkg/render/scene"
)

type triGeom struct {
	a, b, c   math3d.Vec3
	centroid  math3d.Vec3
	normal    math3d.Vec3
	minP      math3d.Vec3
	maxP      math3d.Vec3
	panelID   uint32
	subCode   uint32
	isControl bool
}

func extractMeshTris(mb *MeshBuffer) []triGeom {
	n := mb.TriangleCount()
	out := make([]triGeom, 0, n)
	for i := 0; i < n; i++ {
		pid := mb.PanelID[i]
		if pid&PanelFlagHingeGroove != 0 {
			continue
		}
		i0, i1, i2 := mb.Indices[i*3], mb.Indices[i*3+1], mb.Indices[i*3+2]
		v := func(idx uint32) math3d.Vec3 {
			return math3d.Vec3{
				X: float64(mb.Positions[idx*3]),
				Y: float64(mb.Positions[idx*3+1]),
				Z: float64(mb.Positions[idx*3+2]),
			}
		}
		a, b, c := v(i0), v(i1), v(i2)
		cross := b.Sub(a).Cross(c.Sub(a))
		area2 := cross.Norm()
		if area2 < 1e-10 {
			continue
		}
		minP := math3d.Vec3{
			X: math.Min(a.X, math.Min(b.X, c.X)),
			Y: math.Min(a.Y, math.Min(b.Y, c.Y)),
			Z: math.Min(a.Z, math.Min(b.Z, c.Z)),
		}
		maxP := math3d.Vec3{
			X: math.Max(a.X, math.Max(b.X, c.X)),
			Y: math.Max(a.Y, math.Max(b.Y, c.Y)),
			Z: math.Max(a.Z, math.Max(b.Z, c.Z)),
		}
		out = append(out, triGeom{
			a:         a,
			b:         b,
			c:         c,
			centroid:  a.Add(b).Add(c).Scale(1.0 / 3.0),
			normal:    cross.Scale(1.0 / area2),
			minP:      minP,
			maxP:      maxP,
			panelID:   pid,
			subCode:   (pid & PanelSubSurfaceMask) >> PanelSubSurfaceShift,
			isControl: pid&PanelFlagControlSurface != 0,
		})
	}
	return out
}

func pointInTri3D(p, a, b, c math3d.Vec3, tol float64) bool {
	v0 := c.Sub(a)
	v1 := b.Sub(a)
	v2 := p.Sub(a)
	dot00 := v0.Dot(v0)
	dot01 := v0.Dot(v1)
	dot02 := v0.Dot(v2)
	dot11 := v1.Dot(v1)
	dot12 := v1.Dot(v2)
	denom := dot00*dot11 - dot01*dot01
	if math.Abs(denom) < 1e-14 {
		return false
	}
	inv := 1.0 / denom
	u := (dot11*dot02 - dot01*dot12) * inv
	v := (dot00*dot12 - dot01*dot02) * inv
	return u >= -tol && v >= -tol && (u+v) <= 1.0+tol
}

func countCoplanarOverlaps(tris []triGeom) (wingVsCtrl, ctrlVsCtrl int) {
	const aabbPad = 1e-3
	const planeTol = 5e-4
	const normDotMin = 0.96

	for i := 0; i < len(tris); i++ {
		t1 := tris[i]
		for j := i + 1; j < len(tris); j++ {
			t2 := tris[j]
			if !t1.isControl && !t2.isControl {
				continue
			}
			if t1.isControl && t2.isControl && t1.subCode == t2.subCode {
				continue
			}
			if t1.maxP.X+aabbPad < t2.minP.X || t2.maxP.X+aabbPad < t1.minP.X ||
				t1.maxP.Y+aabbPad < t2.minP.Y || t2.maxP.Y+aabbPad < t1.minP.Y ||
				t1.maxP.Z+aabbPad < t2.minP.Z || t2.maxP.Z+aabbPad < t1.minP.Z {
				continue
			}
			if math.Abs(t1.normal.Dot(t2.normal)) < normDotMin {
				continue
			}
			planeDist := math.Abs(t2.centroid.Sub(t1.centroid).Dot(t1.normal))
			if planeDist >= planeTol {
				continue
			}
			if !pointInTri3D(t2.centroid, t1.a, t1.b, t1.c, 0.02) &&
				!pointInTri3D(t1.centroid, t2.a, t2.b, t2.c, 0.02) {
				continue
			}
			if t1.isControl != t2.isControl {
				wingVsCtrl++
			} else {
				ctrlVsCtrl++
			}
		}
	}
	return wingVsCtrl, ctrlVsCtrl
}

func TestWave21_WingControlSurfacesZeroCoplanarOverlap(t *testing.T) {
	wing := model.WingSpec{
		ID:        "main_wing",
		Name:      "Main Wing",
		Role:      "main_wing",
		Symmetric: true,
		OriginCAD: math3d.Vec3{X: 3.0, Y: 0.0, Z: 0.0},
		Sections: []model.WingSection{
			{SpanY: 0.0, Chord: 2.6, SweepRad: 12.0 * math.Pi / 180.0, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
			{SpanY: 5.5, Chord: 1.3, SweepRad: 12.0 * math.Pi / 180.0, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
		},
	}

	// Flap + Aileron + overlapping Elevon on the same wing:
	// must produce zero coplanar overlap between wing skin and control skin
	// AND zero coplanar overlap between flap, aileron, and elevon skins.
	controls := []model.ControlSurfaceSpec{
		{ID: "mw-flap", ParentID: "main_wing", Type: "flap", Slot: model.SlotFlap, EtaIn: 0.12, EtaOut: 0.50, HingeFracIn: 0.72, HingeFracOut: 0.72, Symmetric: true},
		{ID: "mw-ail", ParentID: "main_wing", Type: "aileron", Slot: model.SlotAileron, EtaIn: 0.58, EtaOut: 0.92, HingeFracIn: 0.74, HingeFracOut: 0.74, Symmetric: true, AntiSym: true},
		{ID: "mw-elevon-l", ParentID: "main_wing", Type: "elevon", Slot: model.SlotLeftElevon, EtaIn: 0.14, EtaOut: 0.88, HingeFracIn: 0.72, HingeFracOut: 0.72, Symmetric: false},
		{ID: "mw-elevon-r", ParentID: "main_wing", Type: "elevon", Slot: model.SlotRightElevon, EtaIn: 0.14, EtaOut: 0.88, HingeFracIn: 0.72, HingeFracOut: 0.72, Symmetric: false},
	}

	cases := []struct {
		name string
		defl ControlDeflections
	}{
		{
			name: "zero_deflection",
			defl: ControlDeflections{SelectedControlID: "mw-ail"},
		},
		{
			name: "deflected",
			defl: ControlDeflections{
				FlapDeg:           20.0,
				AileronDeg:        15.0,
				ElevatorDeg:       -10.0,
				SelectedControlID: "mw-ail",
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mb := &MeshBuffer{}
			panelID := uint32(1)
			appendWingWithControlsCore(mb, wing, controls, 1, &panelID, tc.defl, nil)

			tris := extractMeshTris(mb)
			wingVsCtrl, ctrlVsCtrl := countCoplanarOverlaps(tris)
			if wingVsCtrl != 0 || ctrlVsCtrl != 0 {
				t.Fatalf("%s: expected 0 coplanar overlaps, got wingVsCtrl=%d ctrlVsCtrl=%d", tc.name, wingVsCtrl, ctrlVsCtrl)
			}

			seenCodes := make(map[uint32]int)
			selCodes := make(map[uint32]int)
			for _, tr := range tris {
				if !tr.isControl {
					continue
				}
				seenCodes[tr.subCode]++
				if tr.panelID&gjscene.PanelFlagSubSelected != 0 {
					selCodes[tr.subCode]++
				}
			}
			for _, code := range []uint32{1, 2, 3} {
				if seenCodes[code] == 0 {
					t.Fatalf("%s: expected non-zero triangles for sub-surface code %d, got 0", tc.name, code)
				}
			}
			if selCodes[2] == 0 {
				t.Fatalf("%s: expected selected aileron (code 2) to carry PanelFlagSubSelected", tc.name)
			}
			if selCodes[1] != 0 || selCodes[3] != 0 {
				t.Fatalf("%s: unexpected selection flag on unselected surfaces: flap=%d elevon=%d", tc.name, selCodes[1], selCodes[3])
			}
		})
	}
}

func TestWave21_RudderZeroCoplanarOverlap(t *testing.T) {
	fin := model.WingSpec{
		ID:        "vstab",
		Name:      "Vertical Stabilizer",
		Role:      "vstab",
		Symmetric: false,
		OriginCAD: math3d.Vec3{X: 7.2, Y: 0.0, Z: 0.35},
		Sections: []model.WingSection{
			{SpanY: 0.0, Chord: 1.5, SweepRad: 28.0 * math.Pi / 180.0, Dihedral: math.Pi * 0.5, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0010"}},
			{SpanY: 1.9, Chord: 0.75, SweepRad: 28.0 * math.Pi / 180.0, Dihedral: math.Pi * 0.5, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0009"}},
		},
	}
	controls := []model.ControlSurfaceSpec{
		{ID: "vstab-rudder", ParentID: "vstab", Type: "rudder", Slot: model.SlotRudder, EtaIn: 0.08, EtaOut: 0.94, HingeFracIn: 0.65, HingeFracOut: 0.65},
	}

	for _, deg := range []float64{0.0, 18.0} {
		mb := &MeshBuffer{}
		panelID := uint32(1)
		appendWingWithControlsCore(mb, fin, controls, 1, &panelID, ControlDeflections{RudderDeg: deg}, nil)
		tris := extractMeshTris(mb)
		wingVsCtrl, ctrlVsCtrl := countCoplanarOverlaps(tris)
		if wingVsCtrl != 0 || ctrlVsCtrl != 0 {
			t.Fatalf("rudder deg=%.1f: expected 0 coplanar overlaps, got wingVsCtrl=%d ctrlVsCtrl=%d", deg, wingVsCtrl, ctrlVsCtrl)
		}
	}
}
