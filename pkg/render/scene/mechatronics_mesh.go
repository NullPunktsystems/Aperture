package scene

import (
	"fmt"
	"image/color"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/mechatronics"
)

// GenerateDefaultStructuralAssembly synthesizes a physically grounded internal
// structural frame, detail ISO/AN fastener layout, actuated servo/motor joints,
// and a mounted Nullpunkt FC-H7 .np-board flight computer from an AircraftModel.
func GenerateDefaultStructuralAssembly(m *model.AircraftModel) *mechatronics.StructuralAssembly {
	asm := &mechatronics.StructuralAssembly{
		ID:        "primary_airframe_assembly",
		Name:      "Internal Structural Frame, Fasteners & Avionics Assembly",
		Frames:    []mechatronics.FrameMember{},
		Fasteners: []mechatronics.FastenerInstance{},
		Joints:    []mechatronics.KinematicJoint{},
		Boards:    []mechatronics.MountedBoard{},
	}
	if m == nil {
		return asm
	}
	if m.Meta.Name != "" {
		asm.Name = m.Meta.Name + " — Structural Frame, Fasteners & Avionics"
	}

	// Locate primary fuselage envelope for bulkheads and avionics tray.
	var xMin, xMax, maxW, maxH, midZ float64
	if len(m.Geometry.Fuselages) > 0 {
		f := m.Geometry.Fuselages[0]
		if len(f.Sections) >= 2 {
			xMin = f.OriginCAD.X + f.Sections[0].StationX
			xMax = f.OriginCAD.X + f.Sections[len(f.Sections)-1].StationX
			for _, sec := range f.Sections {
				if sec.Width > maxW {
					maxW = sec.Width
				}
				if sec.Height > maxH {
					maxH = sec.Height
				}
				midZ += f.OriginCAD.Z + sec.CenterZ
			}
			midZ /= float64(len(f.Sections))
		}
	}
	if xMax <= xMin+0.5 {
		xMin, xMax, maxW, maxH, midZ = 0.0, 14.0, 1.8, 1.3, 0.0
	}
	acLen := xMax - xMin

	// 1. Forward radome/avionics bulkhead, main carry-through bulkhead, and aft engine firewall.
	bulkStations := []struct {
		id    string
		name  string
		xFrac float64
		wFrac float64
		hFrac float64
		mat   string
	}{
		{"bulkhead_fwd_avionics", "FS-22 Forward Avionics Pressure Bulkhead", 0.22, 0.56, 0.56, "al_7075_t6"},
		{"bulkhead_wing_carrythrough", "FS-54 Main Wing Carry-Through Bulkhead", 0.54, 0.78, 0.70, "ti_6al_4v"},
		{"bulkhead_aft_firewall", "FS-82 Aft Titanium Engine Firewall", 0.82, 0.72, 0.62, "ti_6al_4v"},
	}
	for _, bs := range bulkStations {
		x := xMin + bs.xFrac*acLen
		w := math.Max(0.45, maxW*bs.wFrac)
		h := math.Max(0.35, maxH*bs.hFrac)
		asm.Frames = append(asm.Frames, mechatronics.FrameMember{
			ID:             bs.id,
			Name:           bs.name,
			Kind:           mechatronics.FrameBulkhead,
			CenterCAD:      math3d.Vec3{X: x, Y: 0, Z: midZ},
			SizeM:          math3d.Vec3{X: 0.032, Y: w, Z: h},
			WebThicknessMM: 4.5,
			FlangeWidthMM:  28.0,
			MaterialID:     bs.mat,
			LighteningHoles: []mechatronics.LighteningHole{
				{LocalUM: -0.22 * w, LocalVM: 0, RadiusM: 0.14 * math.Min(w, h)},
				{LocalUM: 0.22 * w, LocalVM: 0, RadiusM: 0.14 * math.Min(w, h)},
			},
		})
		// Perimeter Hi-Lok / M5 titanium frame flange fasteners.
		bolts := mechatronics.BoltCirclePattern(
			bs.id+"_bolt",
			"HL10-6",
			bs.id,
			math3d.Vec3{X: x, Y: 0, Z: midZ},
			math3d.Vec3{X: 1, Y: 0, Z: 0},
			0.42*math.Min(w, h),
			18.0,
			12,
			15.0,
		)
		asm.Fasteners = append(asm.Fasteners, bolts...)
	}

	// 2. Avionics mounting tray + mounted Nullpunkt FC-H7 .np-board with auto-snapped M3 standoffs.
	trayX := xMin + 0.34*acLen
	trayZ := midZ - 0.06*maxH
	asm.Frames = append(asm.Frames, mechatronics.FrameMember{
		ID:             "avionics_tray_fwd",
		Name:           "Forward Avionics & Flight Computer Tray",
		Kind:           mechatronics.FrameAvionicsTray,
		CenterCAD:      math3d.Vec3{X: trayX, Y: 0, Z: trayZ},
		SizeM:          math3d.Vec3{X: 0.65, Y: math.Max(0.36, maxW*0.36), Z: 0.014},
		WebThicknessMM: 3.2,
		FlangeWidthMM:  16.0,
		MaterialID:     "al_7075_t6",
	})
	fcMount := mechatronics.MountedBoard{
		InstanceID:  "fc_primary_01",
		ParentID:    "avionics_tray_fwd",
		PositionCAD: math3d.Vec3{X: trayX, Y: 0, Z: trayZ + 0.017},
		StandoffMM:  10.0,
		Board:       mechatronics.DefaultFlightControllerBoard(),
	}
	asm.Boards = append(asm.Boards, fcMount)
	asm.Fasteners = append(asm.Fasteners, fcMount.GenerateStandoffFasteners()...)

	// 3. Main wing spars, ribs, spar bolts, and EHA control-surface actuator joints.
	for _, w := range m.Geometry.Wings {
		if len(w.Sections) < 2 {
			continue
		}
		if w.Role != "main_wing" && w.Role != "hstab" {
			continue
		}
		dihedrals := effectiveWingDihedrals(w)
		sides := []float64{1.0}
		if w.Symmetric {
			sides = []float64{1.0, -1.0}
		}
		for _, sign := range sides {
			sideName := "stbd"
			if sign < 0 {
				sideName = "port"
			}
			anchors, _ := buildWingAnchors(w, dihedrals, sign)
			stRoot := evalWingStationAtS(anchors, 0.08)
			stTip := evalWingStationAtS(anchors, 0.86)

			// Main spar at 32% chord, oriented along the exact 3D swept/dihedral spar axis.
			p0 := math3d.Vec3{X: stRoot.xs + 0.32*stRoot.chord, Y: stRoot.ys, Z: stRoot.zs}
			p1 := math3d.Vec3{X: stTip.xs + 0.32*stTip.chord, Y: stTip.ys, Z: stTip.zs}
			mid := p0.Add(p1).Scale(0.5)
			spanVec := p1.Sub(p0)
			sparLen := spanVec.Norm()
			sparEY := spanVec.Normalized()
			if sparEY.Norm() < 1e-6 {
				sparEY = math3d.Vec3{X: 0, Y: sign, Z: 0}
			}
			wingNormal := math3d.Vec3{X: 1, Y: 0, Z: 0}.Cross(sparEY)
			if wingNormal.Norm() < 1e-6 {
				wingNormal = math3d.Vec3{X: 0, Y: 0, Z: 1}
			} else {
				wingNormal = wingNormal.Normalized()
				if wingNormal.Z < 0 {
					wingNormal = wingNormal.Scale(-1)
				}
			}
			sparEX := sparEY.Cross(wingNormal).Normalized()
			sparH := math.Max(0.032, math.Min(stRoot.chord, stTip.chord)*0.040)
			asm.Frames = append(asm.Frames, mechatronics.FrameMember{
				ID:             fmt.Sprintf("%s_%s_main_spar", w.ID, sideName),
				Name:           fmt.Sprintf("%s (%s) Main I-Beam Spar", w.ID, sideName),
				Kind:           mechatronics.FrameWingSpar,
				CenterCAD:      mid,
				SizeM:          math3d.Vec3{X: 0.042, Y: math.Max(0.2, sparLen*0.96), Z: sparH},
				AxisX:          sparEX,
				AxisY:          sparEY,
				WebThicknessMM: 5.0,
				FlangeWidthMM:  32.0,
				MaterialID:     "ti_6al_4v",
			})

			// Linear row of M5 Ti-6Al-4V spar-cap bolts along the main spar.
			sparBolts := mechatronics.LinearFastenerPattern(
				fmt.Sprintf("%s_%s_spar_bolt", w.ID, sideName),
				"M5",
				fmt.Sprintf("%s_%s_main_spar", w.ID, sideName),
				p0,
				p1,
				wingNormal.Scale(-1),
				22.0,
				8,
			)
			asm.Fasteners = append(asm.Fasteners, sparBolts...)

			// 4 spanwise wing ribs per side, aligned to local chord and wing dihedral normal.
			ribEX := math3d.Vec3{X: 1, Y: 0, Z: 0}
			ribEY := wingNormal.Cross(ribEX).Normalized()
			for rIdx, frac := range []float64{0.20, 0.42, 0.64, 0.84} {
				st := evalWingStationAtS(anchors, frac)
				ribH := math.Max(0.028, st.chord*0.038)
				asm.Frames = append(asm.Frames, mechatronics.FrameMember{
					ID:             fmt.Sprintf("%s_%s_rib_%02d", w.ID, sideName, rIdx+1),
					Name:           fmt.Sprintf("%s (%s) Rib %d", w.ID, sideName, rIdx+1),
					Kind:           mechatronics.FrameWingRib,
					CenterCAD:      math3d.Vec3{X: st.xs + 0.44*st.chord, Y: st.ys, Z: st.zs},
					SizeM:          math3d.Vec3{X: st.chord * 0.56, Y: 0.016, Z: ribH},
					AxisX:          ribEX,
					AxisY:          ribEY,
					WebThicknessMM: 2.5,
					FlangeWidthMM:  14.0,
					MaterialID:     "al_7075_t6",
					LighteningHoles: []mechatronics.LighteningHole{
						{LocalUM: -0.15 * st.chord, LocalVM: 0, RadiusM: 0.25 * ribH},
						{LocalUM: 0.12 * st.chord, LocalVM: 0, RadiusM: 0.22 * ribH},
					},
				})
			}

			// Actuated EHA hinge joint on main wing / hstab trailing-edge surface.
			stAct := evalWingStationAtS(anchors, 0.45)
			kindLabel := "flap"
			channel := "CAN_FLAP"
			if w.Role == "hstab" {
				kindLabel = "elevator"
				channel = "CAN_ELEVATOR"
			}
			asm.Joints = append(asm.Joints, mechatronics.KinematicJoint{
				ID:             fmt.Sprintf("eha_%s_%s_%s", w.ID, sideName, kindLabel),
				Name:           fmt.Sprintf("%s %s %s EHA Servo", w.ID, sideName, kindLabel),
				Kind:           mechatronics.JointHingeActuator,
				ParentID:       fmt.Sprintf("%s_%s_main_spar", w.ID, sideName),
				ChildID:        fmt.Sprintf("%s_%s_%s", w.ID, sideName, kindLabel),
				OriginCAD:      math3d.Vec3{X: stAct.xs + 0.70*stAct.chord, Y: stAct.ys, Z: stAct.zs},
				AxisCAD:        math3d.Vec3{X: 0, Y: 1, Z: 0},
				MinLimit:       -25.0,
				MaxLimit:       35.0,
				MaxSlewRate:    80.0,
				StallTorqueNm:  185.0,
				NominalVoltV:   28.0,
				NoLoadCurrentA: 0.4,
				PeakCurrentA:   9.5,
				MassKg:         2.2,
				BusChannel:     channel,
			})
		}
	}

	return asm
}

// BuildMechatronicsAssemblyParts generates watertight 3D CAD meshes for internal
// structural frames (bulkheads, spars, ribs, trays), individual 3D detail
// fasteners (bolts, screws, standoffs), mounted .np-board PCBs, and actuated joints.
func BuildMechatronicsAssemblyParts(asm *mechatronics.StructuralAssembly) []MovingPartMesh {
	if asm == nil {
		return nil
	}
	parts := make([]MovingPartMesh, 0, len(asm.Frames)+len(asm.Boards)+2)
	compID := uint32(5000)
	panelID := uint32(1)

	// 1. Structural frame members (bulkheads, spars, ribs, avionics trays).
	frameMB := &MeshBuffer{BBox: math3d.EmptyBBox3()}
	for _, fr := range asm.Frames {
		hx := math.Max(fr.SizeM.X*0.5, 0.004)
		hy := math.Max(fr.SizeM.Y*0.5, 0.004)
		hz := math.Max(fr.SizeM.Z*0.5, 0.004)
		ex, ey, ez := fr.LocalBasis()
		appendOrientedBox(
			frameMB,
			fr.CenterCAD,
			ex,
			ey,
			ez,
			hx, hy, hz,
			compID, &panelID, 0,
		)
		compID++
	}
	if frameMB.TriangleCount() > 0 {
		frameMB.ComputeBBox()
		frameMB.ComputeSmoothNormals(defaultSmoothCreaseAngleDeg)
		parts = append(parts, MovingPartMesh{
			Mesh:  frameMB,
			Role:  "hw_structural_frame",
			Color: color.RGBA{R: 158, G: 170, B: 184, A: 255}, // Machined 7075-T6 / Ti structural grey
		})
	}

	// 2. Detail 3D fasteners (hex/socket heads + cylindrical shanks + PCB standoffs).
	fastMB := &MeshBuffer{BBox: math3d.EmptyBBox3()}
	for _, inst := range asm.Fasteners {
		spec, ok := mechatronics.LookupFastener(inst.StandardID)
		if !ok {
			spec = mechatronics.FastenerSpec{
				NominalDiaMM: 4.0,
				HeadDiaMM:    7.0,
				HeadHeightMM: 4.0,
			}
		}
		appendFastener3D(fastMB, inst, spec, compID, &panelID)
	}
	if fastMB.TriangleCount() > 0 {
		fastMB.ComputeBBox()
		fastMB.ComputeSmoothNormals(defaultSmoothCreaseAngleDeg)
		parts = append(parts, MovingPartMesh{
			Mesh:  fastMB,
			Role:  "hw_fasteners",
			Color: color.RGBA{R: 212, G: 178, B: 96, A: 255}, // Gold-anodized Ti/brass fastener finish
		})
	}
	compID++

	// 3. Mounted .np-board PCBs (matte green aerospace solder-mask board + IC packages).
	for _, mb := range asm.Boards {
		pcbMB := &MeshBuffer{BBox: math3d.EmptyBBox3()}
		hx := math.Max(mb.Board.LengthMM*0.5e-3, 0.01)
		hy := math.Max(mb.Board.WidthMM*0.5e-3, 0.01)
		hz := math.Max(mb.Board.ThicknessMM*0.5e-3, 0.001)
		ex := math3d.Vec3{X: 1, Y: 0, Z: 0}
		ey := math3d.Vec3{X: 0, Y: 1, Z: 0}
		ez := math3d.Vec3{X: 0, Y: 0, Z: 1}
		appendOrientedBox(pcbMB, mb.PositionCAD, ex, ey, ez, hx, hy, hz, compID, &panelID, 0)
		// Main MCU / IC package block mounted on top of board.
		icH := math.Max(mb.Board.ComponentMaxHeightMM*0.4e-3, 0.003)
		appendOrientedBox(
			pcbMB,
			mb.PositionCAD.Add(math3d.Vec3{X: 0, Y: 0, Z: hz + icH}),
			ex, ey, ez,
			hx*0.35, hy*0.35, icH,
			compID, &panelID, 0,
		)
		pcbMB.ComputeBBox()
		pcbMB.ComputeSmoothNormals(defaultSmoothCreaseAngleDeg)
		parts = append(parts, MovingPartMesh{
			Mesh:  pcbMB,
			Role:  "hw_np_board",
			Color: color.RGBA{R: 34, G: 122, B: 74, A: 255}, // Aerospace PCB solder-mask green
		})
		compID++
	}

	// 4. Kinematic actuator / motor bodies at each joint origin.
	jointMB := &MeshBuffer{BBox: math3d.EmptyBBox3()}
	for _, j := range asm.Joints {
		appendOrientedBox(
			jointMB,
			j.OriginCAD,
			math3d.Vec3{X: 1, Y: 0, Z: 0},
			math3d.Vec3{X: 0, Y: 1, Z: 0},
			math3d.Vec3{X: 0, Y: 0, Z: 1},
			0.09, 0.045, 0.045,
			compID, &panelID, 0,
		)
	}
	if jointMB.TriangleCount() > 0 {
		jointMB.ComputeBBox()
		jointMB.ComputeSmoothNormals(defaultSmoothCreaseAngleDeg)
		parts = append(parts, MovingPartMesh{
			Mesh:  jointMB,
			Role:  "hw_actuator_eha",
			Color: color.RGBA{R: 58, G: 112, B: 186, A: 255}, // Anodized blue electro-hydrostatic actuator housing
		})
	}

	return parts
}

func appendFastener3D(mb *MeshBuffer, inst mechatronics.FastenerInstance, spec mechatronics.FastenerSpec, compID uint32, panelID *uint32) {
	ax := inst.AxisCAD.Normalized()
	if ax.Norm() < 1e-6 {
		ax = math3d.Vec3{X: 0, Y: 0, Z: -1}
	}
	ref := math3d.Vec3{X: 0, Y: 0, Z: 1}
	if math.Abs(ax.Dot(ref)) > 0.92 {
		ref = math3d.Vec3{X: 0, Y: 1, Z: 0}
	}
	u := ref.Cross(ax).Normalized()
	v := ax.Cross(u).Normalized()

	// Scale millimeter fastener geometry slightly for clear 3D readability at airframe scale while staying accurate.
	rHead := math.Max(spec.HeadDiaMM*0.5e-3, 0.0025)
	hHead := math.Max(spec.HeadHeightMM*1e-3, 0.002)
	rShank := math.Max(spec.NominalDiaMM*0.5e-3, 0.0015)
	lShank := math.Max(inst.LengthMM*1e-3, 0.006)

	// Hex/socket head sitting above bearing plane (-ax direction).
	headCenter := inst.PositionCAD.Add(ax.Scale(-0.5 * hHead))
	appendOrientedBox(mb, headCenter, u, v, ax, rHead, rHead, 0.5*hHead, compID, panelID, 0)

	// Threaded shank extending into joint (+ax direction).
	shankCenter := inst.PositionCAD.Add(ax.Scale(0.5 * lShank))
	appendOrientedBox(mb, shankCenter, u, v, ax, rShank, rShank, 0.5*lShank, compID, panelID, 0)
}
