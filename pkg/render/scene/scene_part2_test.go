//go:build internal_research

package scene

import (
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"math"
	"testing"
)

func TestWingPhysical3DRecessedHingeCoveAndActuatorPods(t *testing.T) {
	t.Parallel()

	// 1. Main wing: verify physical 3D recessed hinge groove depth & upper/lower actuator pods.
	wing := model.WingSpec{
		ID:        "main_wing",
		Role:      "main_wing",
		Symmetric: false,
		OriginCAD: math3d.Vec3{X: 8.0, Y: 0.0, Z: 0.0},
		Sections: []model.WingSection{
			{SpanY: 0.0, Chord: 4.0, SweepRad: 0.0, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0010"}},
			{SpanY: 5.0, Chord: 4.0, SweepRad: 0.0, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0010"}},
		},
	}
	mainCtrls := []model.ControlSurfaceSpec{
		{ID: "flap", ParentID: "main_wing", Type: "flap", Slot: model.SlotFlap, EtaIn: 0.16, EtaOut: 0.54, HingeFracIn: 0.72, HingeFracOut: 0.72},
		{ID: "aileron", ParentID: "main_wing", Type: "aileron", Slot: model.SlotAileron, EtaIn: 0.56, EtaOut: 0.91, HingeFracIn: 0.72, HingeFracOut: 0.72},
		{ID: "slat", ParentID: "main_wing", Type: "slat", Slot: model.SlotSlat, EtaIn: 0.18, EtaOut: 0.88, HingeFracIn: 0.14, HingeFracOut: 0.14},
	}
	mb := BuildAircraftPreviewMeshWithControls(&model.AircraftModel{
		Geometry: model.GeometryTree{Wings: []model.WingSpec{wing}, Controls: mainCtrls},
	}, ControlDeflections{FlapDeg: 3.0, SlatDeg: 1.5})
	assertFiniteMeshAndNormals(t, mb, "main_wing_3d_recessed_hinge")

	// Verify TRUE physical 3D separation on main_wing at mid-flap span (Y ≈ 1.45m, s = 0.29,
	// strictly between hinge brackets at s = 0.22 & 0.35 and fairings at s = 0.22 & 0.36):
	// 1. Fixed wingbox terminates cleanly at uCove with a sealed +X cove bulkhead wall,
	// 2. Open physical air gap >= 18 mm between fixed wingbox max X and movable flap min X,
	// 3. Movable flap TE is physically drooped below Z = 0 (FlapDeg = +3.0 deg parked droop),
	// 4. Upper actuator blister & underwing flap-track canoe protrude cleanly.
	fixedMaxX := math.Inf(-1)
	flapMinX := math.Inf(1)
	flapTEMinZ := math.Inf(1)
	coveBulkheadTris := 0
	bracketTris := 0
	var upperPodZ, lowerPodZ = math.Inf(-1), math.Inf(1)

	for tri := 0; tri < mb.TriangleCount(); tri++ {
		i0, i1, i2 := mb.Indices[tri*3], mb.Indices[tri*3+1], mb.Indices[tri*3+2]
		p0 := math3d.Vec3{X: float64(mb.Positions[i0*3]), Y: float64(mb.Positions[i0*3+1]), Z: float64(mb.Positions[i0*3+2])}
		p1 := math3d.Vec3{X: float64(mb.Positions[i1*3]), Y: float64(mb.Positions[i1*3+1]), Z: float64(mb.Positions[i1*3+2])}
		p2 := math3d.Vec3{X: float64(mb.Positions[i2*3]), Y: float64(mb.Positions[i2*3+1]), Z: float64(mb.Positions[i2*3+2])}
		c := p0.Add(p1).Add(p2).Scale(1.0 / 3.0)
		n := p1.Sub(p0).Cross(p2.Sub(p0))
		if n.Norm() > 1e-12 {
			n = n.Normalized()
		}
		pid := mb.PanelID[tri]

		// Check fixed wingbox cove termination & sealed +X cove bulkhead anywhere inside the flap span [0.90m, 2.60m].
		if c.Y > 0.90 && c.Y < 2.60 && c.X > 8.0+0.50*4.0 {
			if pid&(PanelFlagControlSurface|PanelFlagHingeGroove) == 0 {
				for _, p := range [3]math3d.Vec3{p0, p1, p2} {
					if p.X > fixedMaxX {
						fixedMaxX = p.X
					}
				}
			} else if pid&PanelFlagHingeGroove != 0 && n.X > 0.9 {
				coveBulkheadTris++
			}
		}
		// Check movable flap nose & drooped TE strictly between actuator pods (s=0.22 at 1.10m and s=0.36 at 1.80m).
		if c.Y > 1.20 && c.Y < 1.65 && c.X > 8.0+0.50*4.0 && pid&PanelFlagControlSurface != 0 {
			for _, p := range [3]math3d.Vec3{p0, p1, p2} {
				if p.Y > 1.20 && p.Y < 1.65 {
					if p.X < flapMinX {
						flapMinX = p.X
					}
					if p.X > 8.0+0.95*4.0 && p.Z < flapTEMinZ {
						flapTEMinZ = p.Z
					}
				}
			}
		}
		// Count hinge clevis bracket tris at s = 0.35 (Y = 1.75m) inside hinge band.
		if math.Abs(c.Y-1.75) < 0.04 && c.X >= 8.0+0.68*4.0 && c.X <= 8.0+0.76*4.0 && pid&PanelFlagHingeGroove != 0 {
			bracketTris++
		}
		// Actuator pods at s = 0.22 (Y = 1.10) across u in [0.64, 0.80].
		if math.Abs(c.Y-1.10) < 0.05 && c.X >= 8.0+0.64*4.0 && c.X <= 8.0+0.80*4.0 {
			for _, p := range [3]math3d.Vec3{p0, p1, p2} {
				if p.Z > upperPodZ {
					upperPodZ = p.Z
				}
				if p.Z < lowerPodZ {
					lowerPodZ = p.Z
				}
			}
		}
	}
	physGap := flapMinX - fixedMaxX
	if !(physGap >= 0.018 && physGap <= 0.040) {
		t.Fatalf("expected physical 3D open hinge air gap in [18mm, 40mm] on main_wing, got %.4fm (fixedMaxX=%.4f flapMinX=%.4f)", physGap, fixedMaxX, flapMinX)
	}
	if coveBulkheadTris == 0 {
		t.Fatalf("expected sealed +X fixed-wingbox cove bulkhead triangles at main_wing flap cutout")
	}
	if bracketTris < 6 {
		t.Fatalf("expected 3D metallic hinge clevis bracket tris >= 6 at s=0.35, got %d", bracketTris)
	}
	if !(flapTEMinZ < -0.04) {
		t.Fatalf("expected parked flap TE to droop below Z=0 (FlapDeg=+3 deg), got flapTEMinZ=%.4f", flapTEMinZ)
	}
	if !(upperPodZ > 0.10) {
		t.Fatalf("expected wing airfoil upper surface present (upperPodZ=%.4f)", upperPodZ)
	}
	if !(lowerPodZ < -0.125) {
		t.Fatalf("expected underwing flap-track canoe protruding below wing skin (lowerPodZ=%.4f)", lowerPodZ)
	}

	// 2. V-tail (56 deg): verify physical 3D open ruddervator cove gap & actuator fairings.
	const deg2Rad = math.Pi / 180.0
	const dihRad = 56.0 * deg2Rad
	vtail := model.WingSpec{
		ID:        "vtail",
		Role:      "vtail",
		Symmetric: true,
		OriginCAD: math3d.Vec3{X: 13.0, Y: 1.0, Z: 0.4},
		Sections: []model.WingSection{
			{SpanY: 0.0, Chord: 3.0, SweepRad: 0.0, Dihedral: dihRad, Airfoil: model.AirfoilSpec{Type: "biconvex", ThickMax: 0.06}},
			{SpanY: 2.0, Chord: 3.0, SweepRad: 0.0, Dihedral: dihRad, Airfoil: model.AirfoilSpec{Type: "biconvex", ThickMax: 0.06}},
		},
	}
	vtailCtrls := []model.ControlSurfaceSpec{
		{ID: "ruddervator", ParentID: "vtail", Type: "ruddervator", Slot: model.SlotRudder, EtaIn: 0.12, EtaOut: 0.90, HingeFracIn: 0.70, HingeFracOut: 0.70, Symmetric: true},
	}
	mbVT := BuildAircraftPreviewMesh(&model.AircraftModel{
		Geometry: model.GeometryTree{Wings: []model.WingSpec{vtail}, Controls: vtailCtrls},
	})
	assertFiniteMeshAndNormals(t, mbVT, "vtail_3d_split_ruddervator_and_pods")

	sinD, cosD := math.Sincos(dihRad)
	tuStbd := math3d.Vec3{X: 0, Y: -sinD, Z: cosD}
	vtFixedMaxX := math.Inf(-1)
	vtRudMinX := math.Inf(1)
	var vtOutPodMin = math.Inf(1)
	for tri := 0; tri < mbVT.TriangleCount(); tri++ {
		i0, i1, i2 := mbVT.Indices[tri*3], mbVT.Indices[tri*3+1], mbVT.Indices[tri*3+2]
		p0 := math3d.Vec3{X: float64(mbVT.Positions[i0*3]), Y: float64(mbVT.Positions[i0*3+1]), Z: float64(mbVT.Positions[i0*3+2])}
		p1 := math3d.Vec3{X: float64(mbVT.Positions[i1*3]), Y: float64(mbVT.Positions[i1*3+1]), Z: float64(mbVT.Positions[i1*3+2])}
		p2 := math3d.Vec3{X: float64(mbVT.Positions[i2*3]), Y: float64(mbVT.Positions[i2*3+1]), Z: float64(mbVT.Positions[i2*3+2])}
		c := p0.Add(p1).Add(p2).Scale(1.0 / 3.0)
		if c.Y <= 0 {
			continue
		}
		rel := math3d.Vec3{X: 0, Y: c.Y - 1.0, Z: c.Z - 0.4}
		sSpan := rel.Y*cosD + rel.Z*sinD
		pid := mbVT.PanelID[tri]

		// Check open air gap at s = 0.44 (sSpan = 0.88m, strictly away from pods at 0.34/0.66 and brackets at 0.26/0.51/0.76).
		if math.Abs(sSpan-0.88) < 0.08 && c.X > 13.0+0.50*3.0 {
			if pid&(PanelFlagControlSurface|PanelFlagHingeGroove) == 0 {
				for _, p := range [3]math3d.Vec3{p0, p1, p2} {
					if p.X > vtFixedMaxX {
						vtFixedMaxX = p.X
					}
				}
			} else if pid&PanelFlagControlSurface != 0 {
				for _, p := range [3]math3d.Vec3{p0, p1, p2} {
					if p.X < vtRudMinX {
						vtRudMinX = p.X
					}
				}
			}
		}
		// Check outboard ruddervator actuator fairing at s = 0.34 (sSpan = 0.68m).
		if math.Abs(sSpan-0.68) < 0.05 && c.X >= 13.0+0.64*3.0 && c.X <= 13.0+0.80*3.0 {
			for _, p := range [3]math3d.Vec3{p0, p1, p2} {
				off := math3d.Vec3{X: 0, Y: p.Y - 1.0, Z: p.Z - 0.4}.Dot(tuStbd)
				if off < vtOutPodMin {
					vtOutPodMin = off
				}
			}
		}
	}
	vtGap := vtRudMinX - vtFixedMaxX
	if !(vtGap >= 0.018 && vtGap <= 0.040) {
		t.Fatalf("expected physical 3D open ruddervator hinge gap in [18mm, 40mm] on vtail, got %.4fm (fixedMaxX=%.4f rudMinX=%.4f)", vtGap, vtFixedMaxX, vtRudMinX)
	}
	if !(vtOutPodMin < -0.075) {
		t.Fatalf("expected outboard ruddervator actuator fairing protruding on vtail (vtOutPodMin=%.4f)", vtOutPodMin)
	}
}

func TestControlDeflectionsAerodynamicSigns(t *testing.T) {
	t.Parallel()

	const deg2Rad = math.Pi / 180.0
	mainWing := model.WingSpec{
		ID: "main_wing", Role: "main_wing", Symmetric: true,
		OriginCAD: math3d.Vec3{X: 5.0, Y: 0.0, Z: 0.0},
		Sections: []model.WingSection{
			{SpanY: 0.0, Chord: 4.0, SweepRad: 25 * deg2Rad},
			{SpanY: 5.0, Chord: 2.0, SweepRad: 25 * deg2Rad},
		},
	}
	hstab := model.WingSpec{
		ID: "hstab", Role: "hstab", Symmetric: true,
		OriginCAD: math3d.Vec3{X: 12.0, Y: 0.0, Z: 0.0},
		Sections: []model.WingSection{
			{SpanY: 0.0, Chord: 2.0},
			{SpanY: 2.5, Chord: 1.2},
		},
	}
	canard := model.WingSpec{
		ID: "canard", Role: "canard", Symmetric: true,
		OriginCAD: math3d.Vec3{X: 2.0, Y: 0.0, Z: 0.0},
		Sections: []model.WingSection{
			{SpanY: 0.0, Chord: 1.5},
			{SpanY: 1.8, Chord: 0.8},
		},
	}
	vtail := model.WingSpec{
		ID: "vtail", Role: "vtail", Symmetric: true,
		OriginCAD: math3d.Vec3{X: 12.0, Y: 0.8, Z: 0.3},
		Sections: []model.WingSection{
			{SpanY: 0.0, Chord: 2.5, Dihedral: 50 * deg2Rad},
			{SpanY: 2.0, Chord: 1.4, Dihedral: 50 * deg2Rad},
		},
	}
	vstab := model.WingSpec{
		ID: "vstab", Role: "vstab", Symmetric: false,
		OriginCAD: math3d.Vec3{X: 12.0, Y: 0.0, Z: 0.3},
		Sections: []model.WingSection{
			{SpanY: 0.0, Chord: 2.5, Dihedral: 90 * deg2Rad},
			{SpanY: 2.0, Chord: 1.4, Dihedral: 90 * deg2Rad},
		},
	}

	// Helper: mean Z and Y of control-surface trailing-edge (or leading-edge) vertices in a Y band.
	meanCtrlTE := func(mb *MeshBuffer, yMin, yMax, xMin float64) (meanY, meanZ float64, n int) {
		for tri := 0; tri < mb.TriangleCount(); tri++ {
			if mb.PanelID[tri]&PanelFlagControlSurface == 0 {
				continue
			}
			for k := 0; k < 3; k++ {
				vi := mb.Indices[tri*3+k]
				x := float64(mb.Positions[vi*3])
				y := float64(mb.Positions[vi*3+1])
				z := float64(mb.Positions[vi*3+2])
				if y >= yMin && y <= yMax && x >= xMin {
					meanY += y
					meanZ += z
					n++
				}
			}
		}
		if n > 0 {
			meanY /= float64(n)
			meanZ /= float64(n)
		}
		return
	}
	meanCtrlLE := func(mb *MeshBuffer, yMin, yMax, xMax float64) (meanZ float64, n int) {
		for tri := 0; tri < mb.TriangleCount(); tri++ {
			if mb.PanelID[tri]&PanelFlagControlSurface == 0 {
				continue
			}
			for k := 0; k < 3; k++ {
				vi := mb.Indices[tri*3+k]
				x := float64(mb.Positions[vi*3])
				y := float64(mb.Positions[vi*3+1])
				z := float64(mb.Positions[vi*3+2])
				if y >= yMin && y <= yMax && x <= xMax {
					meanZ += z
					n++
				}
			}
		}
		if n > 0 {
			meanZ /= float64(n)
		}
		return
	}

	// 1. Flaps > 0: BOTH port & starboard inboard flap TEs move DOWN (-Z).
	mainCtrls := []model.ControlSurfaceSpec{
		{ID: "flap", ParentID: "main_wing", Type: "flap", Slot: model.SlotFlap, EtaIn: 0.16, EtaOut: 0.54, HingeFracIn: 0.72, HingeFracOut: 0.72, Symmetric: true},
		{ID: "aileron", ParentID: "main_wing", Type: "aileron", Slot: model.SlotAileron, EtaIn: 0.56, EtaOut: 0.91, HingeFracIn: 0.72, HingeFracOut: 0.72, Symmetric: true, AntiSym: true},
		{ID: "slat", ParentID: "main_wing", Type: "slat", Slot: model.SlotSlat, EtaIn: 0.18, EtaOut: 0.88, HingeFracIn: 0.14, HingeFracOut: 0.14, Symmetric: true},
	}
	hstabCtrls := []model.ControlSurfaceSpec{
		{ID: "elevator", ParentID: "hstab", Type: "elevator", Slot: model.SlotElevator, EtaIn: 0.14, EtaOut: 0.88, HingeFracIn: 0.70, HingeFracOut: 0.70, Symmetric: true},
	}
	canardCtrls := []model.ControlSurfaceSpec{
		{ID: "canard_ctrl", ParentID: "canard", Type: "canard", Slot: model.SlotCanard, EtaIn: 0.14, EtaOut: 0.88, HingeFracIn: 0.70, HingeFracOut: 0.70, Symmetric: true},
	}
	vtailCtrls := []model.ControlSurfaceSpec{
		{ID: "ruddervator", ParentID: "vtail", Type: "ruddervator", Slot: model.SlotRudder, EtaIn: 0.12, EtaOut: 0.90, HingeFracIn: 0.70, HingeFracOut: 0.70, Symmetric: true},
	}
	vstabCtrls := []model.ControlSurfaceSpec{
		{ID: "rudder", ParentID: "vstab", Type: "rudder", Slot: model.SlotRudder, EtaIn: 0.12, EtaOut: 0.90, HingeFracIn: 0.70, HingeFracOut: 0.70},
	}

	mbNeutralW := BuildAircraftPreviewMeshWithControls(&model.AircraftModel{Geometry: model.GeometryTree{Wings: []model.WingSpec{mainWing}, Controls: mainCtrls}}, ControlDeflections{})
	mbFlapW := BuildAircraftPreviewMeshWithControls(&model.AircraftModel{Geometry: model.GeometryTree{Wings: []model.WingSpec{mainWing}, Controls: mainCtrls}}, ControlDeflections{FlapDeg: 20})
	_, zNStbd, n1 := meanCtrlTE(mbNeutralW, 1.2, 2.2, 8.6)
	_, zFStbd, n2 := meanCtrlTE(mbFlapW, 1.2, 2.2, 8.6)
	_, zNPort, n3 := meanCtrlTE(mbNeutralW, -2.2, -1.2, 8.6)
	_, zFPort, n4 := meanCtrlTE(mbFlapW, -2.2, -1.2, 8.6)
	if n1 == 0 || n2 == 0 || n3 == 0 || n4 == 0 {
		t.Fatalf("expected flap TE vertices on both sides, got counts %d %d %d %d", n1, n2, n3, n4)
	}
	if !(zFStbd < zNStbd-0.10 && zFPort < zNPort-0.10) {
		t.Fatalf("FlapDeg=+20 must drop BOTH flap TEs (-Z): stbd %.4f->%.4f, port %.4f->%.4f", zNStbd, zFStbd, zNPort, zFPort)
	}

	// 2. LE Slats > 0: BOTH port & starboard LE slats droop DOWN (-Z).
	mbSlatW := BuildAircraftPreviewMeshWithControls(&model.AircraftModel{Geometry: model.GeometryTree{Wings: []model.WingSpec{mainWing}, Controls: mainCtrls}}, ControlDeflections{SlatDeg: 15})
	zNLStbd, n5 := meanCtrlLE(mbNeutralW, 1.5, 2.5, 6.2)
	zSLStbd, n6 := meanCtrlLE(mbSlatW, 1.5, 2.5, 6.2)
	zNLPort, n7 := meanCtrlLE(mbNeutralW, -2.5, -1.5, 6.2)
	zSLPort, n8 := meanCtrlLE(mbSlatW, -2.5, -1.5, 6.2)
	if n5 == 0 || n6 == 0 || n7 == 0 || n8 == 0 {
		t.Fatalf("expected LE slat vertices on both sides, got counts %d %d %d %d", n5, n6, n7, n8)
	}
	if !(zSLStbd < zNLStbd-0.03 && zSLPort < zNLPort-0.03) {
		t.Fatalf("SlatDeg=+15 must droop BOTH LE slats (-Z): stbd %.4f->%.4f, port %.4f->%.4f", zNLStbd, zSLStbd, zNLPort, zSLPort)
	}

	// 3. Roll RIGHT (AileronDeg > 0): starboard TE moves UP (+Z), port TE moves DOWN (-Z).
	mbRollW := BuildAircraftPreviewMeshWithControls(&model.AircraftModel{Geometry: model.GeometryTree{Wings: []model.WingSpec{mainWing}, Controls: mainCtrls}}, ControlDeflections{AileronDeg: 15})
	_, zANStbd, _ := meanCtrlTE(mbNeutralW, 3.2, 4.2, 8.9)
	_, zARStbd, _ := meanCtrlTE(mbRollW, 3.2, 4.2, 8.9)
	_, zANPort, _ := meanCtrlTE(mbNeutralW, -4.2, -3.2, 8.9)
	_, zARPort, _ := meanCtrlTE(mbRollW, -4.2, -3.2, 8.9)
	if !(zARStbd > zANStbd+0.06 && zARPort < zANPort-0.06) {
		t.Fatalf("AileronDeg=+15 (Roll RIGHT) must lift starboard TE (+Z) and drop port TE (-Z): stbd %.4f->%.4f, port %.4f->%.4f", zANStbd, zARStbd, zANPort, zARPort)
	}

	// 4. Pitch UP (ElevatorDeg > 0): aft hstab TE UP (+Z), forward canard TE DOWN (-Z), vtail ruddervators TE UP (+Z).
	mbHN := BuildAircraftPreviewMeshWithControls(&model.AircraftModel{Geometry: model.GeometryTree{Wings: []model.WingSpec{hstab}, Controls: hstabCtrls}}, ControlDeflections{})
	mbHP := BuildAircraftPreviewMeshWithControls(&model.AircraftModel{Geometry: model.GeometryTree{Wings: []model.WingSpec{hstab}, Controls: hstabCtrls}}, ControlDeflections{ElevatorDeg: 15})
	_, zHN, _ := meanCtrlTE(mbHN, 0.5, 2.0, 13.45)
	_, zHP, _ := meanCtrlTE(mbHP, 0.5, 2.0, 13.45)
	if !(zHP > zHN+0.05) {
		t.Fatalf("ElevatorDeg=+15 (Pitch UP) must lift aft hstab TE (+Z): %.4f->%.4f", zHN, zHP)
	}
	mbCN := BuildAircraftPreviewMeshWithControls(&model.AircraftModel{Geometry: model.GeometryTree{Wings: []model.WingSpec{canard}, Controls: canardCtrls}}, ControlDeflections{})
	mbCP := BuildAircraftPreviewMeshWithControls(&model.AircraftModel{Geometry: model.GeometryTree{Wings: []model.WingSpec{canard}, Controls: canardCtrls}}, ControlDeflections{ElevatorDeg: 15})
	_, zCN, _ := meanCtrlTE(mbCN, 0.4, 1.4, 3.05)
	_, zCP, _ := meanCtrlTE(mbCP, 0.4, 1.4, 3.05)
	if !(zCP < zCN-0.03) {
		t.Fatalf("ElevatorDeg=+15 (Pitch UP) must drop forward canard TE (-Z): %.4f->%.4f", zCN, zCP)
	}
	mbVTN := BuildAircraftPreviewMeshWithControls(&model.AircraftModel{Geometry: model.GeometryTree{Wings: []model.WingSpec{vtail}, Controls: vtailCtrls}}, ControlDeflections{})
	mbVTP := BuildAircraftPreviewMeshWithControls(&model.AircraftModel{Geometry: model.GeometryTree{Wings: []model.WingSpec{vtail}, Controls: vtailCtrls}}, ControlDeflections{ElevatorDeg: 15})
	_, zVTNStbd, _ := meanCtrlTE(mbVTN, 0.9, 2.2, 13.5)
	_, zVTPStbd, _ := meanCtrlTE(mbVTP, 0.9, 2.2, 13.5)
	_, zVTNPort, _ := meanCtrlTE(mbVTN, -2.2, -0.9, 13.5)
	_, zVTPPort, _ := meanCtrlTE(mbVTP, -2.2, -0.9, 13.5)
	if !(zVTPStbd > zVTNStbd+0.03 && zVTPPort > zVTNPort+0.03) {
		t.Fatalf("ElevatorDeg=+15 (Pitch UP) must lift BOTH vtail ruddervator TEs (+Z): stbd %.4f->%.4f, port %.4f->%.4f", zVTNStbd, zVTPStbd, zVTNPort, zVTPPort)
	}

	// 5. Yaw RIGHT (RudderDeg > 0): single vstab rudder TE RIGHT (+Y), AND BOTH port & starboard vtail ruddervator TEs RIGHT (+Y).
	mbVSN := BuildAircraftPreviewMeshWithControls(&model.AircraftModel{Geometry: model.GeometryTree{Wings: []model.WingSpec{vstab}, Controls: vstabCtrls}}, ControlDeflections{})
	mbVSY := BuildAircraftPreviewMeshWithControls(&model.AircraftModel{Geometry: model.GeometryTree{Wings: []model.WingSpec{vstab}, Controls: vstabCtrls}}, ControlDeflections{RudderDeg: 15})
	yVSN, _, _ := meanCtrlTE(mbVSN, -0.5, 0.5, 13.5)
	yVSY, _, _ := meanCtrlTE(mbVSY, -0.5, 0.5, 13.5)
	if !(yVSY > yVSN+0.05) {
		t.Fatalf("RudderDeg=+15 (Yaw RIGHT) must move single vstab rudder TE RIGHT (+Y): %.4f->%.4f", yVSN, yVSY)
	}
	mbVTY := BuildAircraftPreviewMeshWithControls(&model.AircraftModel{Geometry: model.GeometryTree{Wings: []model.WingSpec{vtail}, Controls: vtailCtrls}}, ControlDeflections{RudderDeg: 15})
	yVTNStbd, _, _ := meanCtrlTE(mbVTN, 0.9, 2.2, 13.85)
	yVTYStbd, _, _ := meanCtrlTE(mbVTY, 0.9, 2.2, 13.85)
	yVTNPort, _, _ := meanCtrlTE(mbVTN, -2.2, -0.9, 13.85)
	yVTYPort, _, _ := meanCtrlTE(mbVTY, -2.2, -0.9, 13.85)
	if !(yVTYStbd > yVTNStbd+0.04 && yVTYPort > yVTNPort+0.04) {
		t.Fatalf("RudderDeg=+15 (Yaw RIGHT) must move BOTH port & starboard vtail ruddervator TEs RIGHT (+Y): stbd %.4f->%.4f, port %.4f->%.4f", yVTNStbd, yVTYStbd, yVTNPort, yVTYPort)
	}
}

func TestBuildAircraftPreviewMeshRotationDeg(t *testing.T) {
	t.Parallel()

	// 1. Fuselage rotated 90 deg around Z (Yaw) must swap X and Y extents about its pivot.
	fus := model.FuselageSpec{
		ID:          "rot_fus",
		Name:        "rot_fus",
		OriginCAD:   math3d.Vec3{X: 2.0, Y: 0.0, Z: 0.0},
		RotationDeg: math3d.Vec3{Z: 90.0},
		Sections: []model.FuselageSection{
			{StationX: 0.0, Width: 1.0, Height: 0.8, Shape: "ellipse"},
			{StationX: 6.0, Width: 1.0, Height: 0.8, Shape: "ellipse"},
		},
	}
	mbFus := BuildAircraftPreviewMesh(&model.AircraftModel{
		Geometry: model.GeometryTree{Fuselages: []model.FuselageSpec{fus}},
	})
	assertFiniteMeshAndNormals(t, mbFus, "rotated_fuselage")
	fSize := mbFus.BBox.Size()
	if math.Abs(fSize.X-1.0) > 0.05 || math.Abs(fSize.Y-6.0) > 0.05 {
		t.Fatalf("90-deg yawed fuselage size = %+v, want ~(1.0, 6.0, 0.8)", fSize)
	}

	// 2. Symmetric wing rotated 90 deg in Roll (X) must rotate starboard +Y upward to +Z
	// and mirrored port -Y upward to +Z as well (mirrored roll negates X).
	wing := model.WingSpec{
		ID:          "rot_wing",
		Role:        "main_wing",
		Symmetric:   true,
		OriginCAD:   math3d.Vec3{X: 5.0, Y: 0.0, Z: 0.0},
		RotationDeg: math3d.Vec3{X: 90.0},
		Sections: []model.WingSection{
			{SpanY: 0.0, Chord: 2.0},
			{SpanY: 4.0, Chord: 1.0},
		},
	}
	mbWing := BuildAircraftPreviewMesh(&model.AircraftModel{
		Geometry: model.GeometryTree{Wings: []model.WingSpec{wing}},
	})
	assertFiniteMeshAndNormals(t, mbWing, "rotated_symmetric_wing")
	if mbWing.BBox.Max.Z < 3.8 {
		t.Fatalf("90-deg rolled symmetric wing Max.Z = %.3f, want ~4.0", mbWing.BBox.Max.Z)
	}
	if mbWing.BBox.Min.Z < -0.5 {
		t.Fatalf("mirrored symmetric wing should roll both halves upward (+Z), got Min.Z = %.3f", mbWing.BBox.Min.Z)
	}
}

func TestBuildHardwarePartsAll20EmbeddedBlenderAssetsAndRotation(t *testing.T) {
	t.Parallel()

	cases := []struct {
		catID     string
		category  hardware.Category
		mount     hardware.MountType
		wantAsset string
		wantRoles []string
	}{
		{"ej200", hardware.CategoryEngine, hardware.MountInternal, "turbofan_afterburner", []string{"hw_engine_fan", "hw_engine_core", "hw_engine_nozzle", "hw_engine_flameholder"}},
		{"f119_pw_100", hardware.CategoryEngine, hardware.MountInternal, "turbofan_stealth_2d", []string{"hw_engine_fan", "hw_engine_core", "hw_engine_nozzle", "hw_engine_flameholder"}},
		{"ge9x_105b", hardware.CategoryEngine, hardware.MountExternal, "turbofan_high_bpr", []string{"hw_engine_cowl", "hw_engine_fan", "hw_engine_core", "hw_engine_nozzle"}},
		{"exhaust_tailpipe_shroud", hardware.CategoryInletNozzle, hardware.MountInternal, "exhaust_nozzle_cd", []string{"hw_exhaust_shroud", "hw_engine_flameholder", "hw_engine_pipes"}},
		{"aces_ii_cockpit", hardware.CategoryCockpit, hardware.MountInternal, "aces_ii_cockpit", []string{"hw_cockpit_tub", "hw_cockpit_seat", "hw_cockpit_hud", "hw_cockpit_handle"}},
		{"aesa_apg77", hardware.CategoryAvionics, hardware.MountInternal, "aesa_radar", []string{"hw_radar_face", "hw_radar_feed", "hw_radar_gimbal"}},
		{"eots_aaq40", hardware.CategoryAvionics, hardware.MountExternal, "eots_turret", []string{"hw_eots_housing", "hw_eots_lens", "hw_eots_prism"}},
		{"nose_gear_fighter", hardware.CategoryGear, hardware.MountInternal, "landing_gear_nose", []string{"hw_gear_strut", "hw_gear_tire", "hw_gear_hub"}},
		{"main_gear_fighter", hardware.CategoryGear, hardware.MountInternal, "landing_gear_main", []string{"hw_gear_strut", "hw_gear_tire", "hw_gear_hub"}},
		{"aim120d_amraam", hardware.CategoryWeapons, hardware.MountExternal, "aim120_amraam", []string{"hw_weapon_body", "hw_weapon_fins", "hw_weapon_nozzle"}},
		{"aim9x_sidewinder", hardware.CategoryWeapons, hardware.MountExternal, "aim9x_sidewinder", []string{"hw_weapon_body", "hw_weapon_fins", "hw_weapon_nozzle"}},
		{"mbda_meteor", hardware.CategoryWeapons, hardware.MountExternal, "meteor_bvraam", []string{"hw_weapon_body", "hw_weapon_fins", "hw_weapon_nozzle"}},
		{"wingtip_lau128_rail", hardware.CategoryWeapons, hardware.MountExternal, "lau128_rail", []string{"hw_weapon_rail"}},
		{"gun_m61a2_vulcan", hardware.CategoryWeapons, hardware.MountInternal, "m61a2_vulcan", []string{"hw_gun_barrels", "hw_gun_breech", "hw_gun_drum"}},
		{"conformal_fuel_tank", hardware.CategoryFuel, hardware.MountExternal, "conformal_fuel_tank", []string{"hw_fuel_cell", "hw_fuel_pump"}},
		{"moog_eha_actuator", hardware.CategoryAvionics, hardware.MountInternal, "eha_actuator", []string{"hw_actuator_body", "hw_actuator_piston"}},
		{"avionics_ecs_rack", hardware.CategoryAvionics, hardware.MountInternal, "avionics_ecs_rack", []string{"hw_avionics_rack", "hw_avionics_fins"}},
		{"refueling_probe_retractable", hardware.CategoryFuel, hardware.MountExternal, "refueling_probe", []string{"hw_probe_boom", "hw_probe_drogue"}},
		{"arresting_tailhook", hardware.CategoryGear, hardware.MountExternal, "tailhook_assembly", []string{"hw_tailhook_beam", "hw_tailhook_shoe"}},
		{"dorsal_speedbrake", hardware.CategoryGear, hardware.MountExternal, "dorsal_speedbrake", []string{"hw_speedbrake_panel", "hw_speedbrake_strut"}},
	}

	seenAssets := make(map[string]bool, len(cases))
	for _, tc := range cases {
		seenAssets[tc.wantAsset] = true
		layout := &hardware.HardwareLayout{
			Items: []hardware.HardwareItem{{
				ID:          "item_" + tc.catID,
				CatalogID:   tc.catID,
				Category:    tc.category,
				Mount:       tc.mount,
				PositionCAD: math3d.Vec3{X: 6.0, Y: 0.0, Z: 0.0},
				RotationDeg: math3d.Vec3{Z: 90.0},
				LengthM:     3.0,
				WidthM:      0.8,
				HeightM:     0.6,
			}},
		}
		parts := BuildHardwareParts(layout, nil)
		roles := map[string]bool{}
		var unionBB math3d.BBox3 = math3d.EmptyBBox3()
		for _, p := range parts {
			if p.Role == "hw_exhaust_plume" {
				continue
			}
			roles[p.Role] = true
			if p.Color.A == 0 {
				t.Errorf("%s role %q missing authentic PBR color (Color.A == 0)", tc.catID, p.Role)
			}
			unionBB.Expand(p.Mesh.BBox.Min)
			unionBB.Expand(p.Mesh.BBox.Max)
		}
		for _, wr := range tc.wantRoles {
			if !roles[wr] {
				t.Errorf("%s (%s): missing expected Blender submesh role %q (got %v)", tc.catID, tc.wantAsset, wr, roles)
			}
		}
		// 90-deg Yaw rotation swaps LengthM (3.0 -> Y) and WidthM (0.8 -> X).
		sz := unionBB.Size()
		if math.Abs(sz.X-0.8) > 0.05 || math.Abs(sz.Y-3.0) > 0.05 {
			t.Errorf("%s rotated 90 deg yaw size = %+v, want ~(0.8, 3.0, 0.6)", tc.catID, sz)
		}
	}
	if len(seenAssets) != 20 {
		t.Fatalf("expected all 20 embedded Blender assets verified, got %d", len(seenAssets))
	}
}
