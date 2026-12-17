package scene

import (
	"image/color"
	"math"
	"sort"

	cadimport "github.com/NullPunktsystems/Aperture/pkg/cad/import"
	"github.com/NullPunktsystems/Aperture/pkg/geom/fov"
	"github.com/NullPunktsystems/Aperture/pkg/geom/gear"
	"github.com/NullPunktsystems/Aperture/pkg/geom/intake"
	geomkin "github.com/NullPunktsystems/Aperture/pkg/geom/kinematics"
	geommesh "github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Aperture/pkg/geom/tanks"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	coremesh "github.com/NullPunktsystems/Gongjang-core/pkg/geom/mesh"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/cadmesh"
	gjscene "github.com/NullPunktsystems/Gongjang-core/pkg/render/scene"
)

func buildKinematicsParts(
	mech *geomkin.MechanismState,
	wrench *geomkin.PropulsorWrench,
	propulsors []geomkin.VectoringPropulsor,
	compID *uint32,
) []MovingPartMesh {
	var out []MovingPartMesh

	if mech != nil {
		if len(mech.JointPoses) > 0 {
			keys := make([]string, 0, len(mech.JointPoses))
			for k := range mech.JointPoses {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			mb := &MeshBuffer{BBox: math3d.EmptyBBox3()}
			pid := uint32(1)
			for _, k := range keys {
				pose := mech.JointPoses[k]
				origin := pose.World.Translation
				if !vec3Finite(origin) {
					continue
				}
				axisDir := pose.World.ApplyVector(math3d.Vec3{Y: 1})
				if axisDir.Norm() < 1e-6 {
					axisDir = math3d.Vec3{Y: 1}
				}
				axisDir = axisDir.Normalized()
				p0 := origin.Sub(axisDir.Scale(0.14))
				p1 := origin.Add(axisDir.Scale(0.14))
				cadmesh.AppendPipePolyline(mb, []math3d.Vec3{p0, p1}, 0.022, *compID, &pid)
			}
			if mb.TriangleCount() > 0 {
				mb.ComputeBBox()
				gjscene.RecalcSmoothNormals(mb, 0)
				out = append(out, MovingPartMesh{
					Mesh:     mb,
					Role:     "w8_kinematics_joints",
					Color:    color.RGBA{R: 249, G: 115, B: 22, A: 255},
					External: true,
				})
				*compID++
			}
		}

		if len(mech.PropStates) > 0 {
			mb := &MeshBuffer{BBox: math3d.EmptyBBox3()}
			pid := uint32(1)
			for _, ps := range mech.PropStates {
				hub := ps.BoundsCAD.Center()
				if !vec3Finite(hub) {
					hub = ps.CGCAD
				}
				for _, tip := range ps.BladeTipPointsCAD {
					if !vec3Finite(tip) || tip.Sub(hub).Norm() < 1e-4 {
						continue
					}
					cadmesh.AppendPipePolyline(mb, []math3d.Vec3{hub, tip}, 0.014, *compID, &pid)
				}
			}
			if mb.TriangleCount() > 0 {
				mb.ComputeBBox()
				gjscene.RecalcSmoothNormals(mb, 0)
				out = append(out, MovingPartMesh{
					Mesh:     mb,
					Role:     "w8_kinematics_prop",
					Color:    color.RGBA{R: 148, G: 163, B: 184, A: 255},
					External: true,
				})
				*compID++
			}
		}

		if mech.HasWingGeometry && mech.WingGeometry.VLMMesh != nil && len(mech.WingGeometry.VLMMesh.Panels) > 0 {
			if mb := vlmMeshToMeshBuffer(mech.WingGeometry.VLMMesh, *compID); mb != nil {
				out = append(out, MovingPartMesh{
					Mesh:      mb,
					Role:      "w8_kinematics_wing",
					Deflected: true,
					Color:     color.RGBA{R: 56, G: 189, B: 248, A: 136},
					External:  true,
				})
				*compID++
			}
		}

		if mech.Stowage.VolumeM3 > 0 && !mech.Stowage.BBox.IsEmpty() {
			if pm := coremesh.BuildBoxMesh(mech.Stowage.BBox.Min, mech.Stowage.BBox.Max, *compID, 1); pm != nil {
				if mb := PanelMeshToMeshBuffer(pm, *compID); mb != nil {
					out = append(out, MovingPartMesh{
						Mesh:     mb,
						Role:     "w8_kinematics_stowage",
						Color:    color.RGBA{R: 148, G: 163, B: 184, A: 54},
						External: true,
					})
					*compID++
				}
			}
		}
	}

	if wrench != nil && vec3Finite(wrench.NozzlePosCAD) && vec3Finite(wrench.ThrustUnitCAD) && wrench.ThrustUnitCAD.Norm() > 1e-6 {
		dir := wrench.ThrustUnitCAD.Normalized()
		mb := &MeshBuffer{BBox: math3d.EmptyBBox3()}
		pid := uint32(1)
		p0 := wrench.NozzlePosCAD
		p1 := p0.Add(dir.Scale(0.65))
		cadmesh.AppendPipePolyline(mb, []math3d.Vec3{p0, p1}, 0.032, *compID, &pid)
		if mb.TriangleCount() > 0 {
			mb.ComputeBBox()
			gjscene.RecalcSmoothNormals(mb, 0)
			out = append(out, MovingPartMesh{
				Mesh:      mb,
				Role:      "w8_kinematics_tvc",
				Deflected: true,
				Color:     color.RGBA{R: 249, G: 115, B: 22, A: 215},
				External:  true,
			})
			*compID++
		}
	} else if len(propulsors) > 0 {
		mb := &MeshBuffer{BBox: math3d.EmptyBBox3()}
		pid := uint32(1)
		for _, pr := range propulsors {
			if !vec3Finite(pr.PivotCAD) {
				continue
			}
			nozzle := pr.PivotCAD.Add(pr.NozzleOffsetCAD)
			if nozzle.Sub(pr.PivotCAD).Norm() < 1e-4 {
				nozzle = pr.PivotCAD.Add(math3d.Vec3{X: -0.35})
			}
			cadmesh.AppendPipePolyline(mb, []math3d.Vec3{pr.PivotCAD, nozzle}, 0.028, *compID, &pid)
		}
		if mb.TriangleCount() > 0 {
			mb.ComputeBBox()
			gjscene.RecalcSmoothNormals(mb, 0)
			out = append(out, MovingPartMesh{
				Mesh:     mb,
				Role:     "w8_kinematics_propulsor",
				Color:    color.RGBA{R: 245, G: 158, B: 11, A: 220},
				External: true,
			})
			*compID++
		}
	}

	return out
}

func vlmMeshToMeshBuffer(vm *geommesh.VLMMesh, compID uint32) *MeshBuffer {
	if vm == nil || len(vm.Panels) == 0 {
		return nil
	}
	mb := &MeshBuffer{BBox: math3d.EmptyBBox3()}
	panelID := uint32(1)
	for _, p := range vm.Panels {
		if !vec3Finite(p.P0) || !vec3Finite(p.P1) || !vec3Finite(p.P2) || !vec3Finite(p.P3) {
			continue
		}
		appendTriWave56(mb, p.P0, p.P1, p.P2, compID, panelID)
		appendTriWave56(mb, p.P0, p.P2, p.P3, compID, panelID)
		panelID++
	}
	if mb.TriangleCount() == 0 {
		return nil
	}
	mb.ComputeBBox()
	gjscene.RecalcSmoothNormals(mb, 0)
	return mb
}

func buildLandingGearPart(cfg gear.GearSystemConfig, deployFrac float64, compID *uint32) (MovingPartMesh, bool) {
	pm, err := gear.BuildGearMesh(cfg, deployFrac)
	if err != nil || pm == nil {
		return MovingPartMesh{}, false
	}
	mb := PanelMeshToMeshBuffer(pm, *compID)
	if mb == nil {
		return MovingPartMesh{}, false
	}
	*compID++
	return MovingPartMesh{
		Mesh:      mb,
		Role:      "w8_landing_gear",
		Deflected: deployFrac > 0.05 && deployFrac < 0.95,
		Color:     color.RGBA{R: 78, G: 84, B: 94, A: 255},
		External:  true,
	}, true
}

func buildIntakeParts(
	intakes []intake.IntakeSpec,
	sducts []intake.SDuctSpec,
	nozzles []intake.NozzleSpec,
	compID *uint32,
) []MovingPartMesh {
	out := make([]MovingPartMesh, 0, len(intakes)+len(sducts)+len(nozzles))
	for _, sp := range intakes {
		ev, err := intake.EvaluateIntake(sp)
		if err != nil || ev == nil || ev.ShellMesh == nil {
			continue
		}
		if mb := PanelMeshToMeshBuffer(ev.ShellMesh, *compID); mb != nil {
			out = append(out, MovingPartMesh{
				Mesh:     mb,
				Role:     "w8_intake_shell",
				Color:    color.RGBA{R: 162, G: 170, B: 182, A: 255},
				External: true,
			})
			*compID++
		}
	}
	for _, sp := range sducts {
		ev, err := intake.SDuctLoft(sp)
		if err != nil || ev == nil || ev.ShellMesh == nil {
			continue
		}
		if mb := PanelMeshToMeshBuffer(ev.ShellMesh, *compID); mb != nil {
			out = append(out, MovingPartMesh{
				Mesh:     mb,
				Role:     "w8_intake_sduct",
				Color:    color.RGBA{R: 118, G: 128, B: 142, A: 220},
				External: true,
			})
			*compID++
		}
	}
	for _, sp := range nozzles {
		ev, err := intake.EvaluateNozzle(sp)
		if err != nil || ev == nil || ev.ShellMesh == nil {
			continue
		}
		if mb := PanelMeshToMeshBuffer(ev.ShellMesh, *compID); mb != nil {
			out = append(out, MovingPartMesh{
				Mesh:     mb,
				Role:     "w8_intake_nozzle",
				Color:    color.RGBA{R: 96, G: 102, B: 114, A: 255},
				External: true,
			})
			*compID++
		}
	}
	return out
}

func buildTankParts(
	prebuilt []*tanks.VolumetricTank,
	wingSpecs []tanks.WingboxTankSpec,
	fusSpecs []tanks.FuselageTankSpec,
	ac *model.AircraftModel,
	compID *uint32,
) []MovingPartMesh {
	list := make([]*tanks.VolumetricTank, 0, len(prebuilt)+len(wingSpecs)*2+len(fusSpecs))
	for _, tk := range prebuilt {
		if tk != nil && len(tk.Mesh.Triangles) > 0 {
			list = append(list, tk)
		}
	}
	if ac != nil {
		if len(wingSpecs) > 0 && len(ac.Geometry.Wings) > 0 {
			w := ac.Geometry.Wings[0]
			for _, sp := range wingSpecs {
				if sp.Side == "" && w.Symmetric {
					if l, r, err := tanks.BuildSymmetricWingboxTanks(w, sp); err == nil {
						if l != nil {
							list = append(list, l)
						}
						if r != nil {
							list = append(list, r)
						}
					}
				} else if tk, err := tanks.BuildWingboxTank(w, sp); err == nil && tk != nil {
					list = append(list, tk)
				}
			}
		}
		if len(fusSpecs) > 0 && len(ac.Geometry.Fuselages) > 0 {
			f := ac.Geometry.Fuselages[0]
			for _, sp := range fusSpecs {
				if tk, err := tanks.BuildFuselageConformalTank(f, sp); err == nil && tk != nil {
					list = append(list, tk)
				}
			}
		}
	}
	if len(list) == 0 {
		return nil
	}
	out := make([]MovingPartMesh, 0, len(list))
	for _, tk := range list {
		if mb := tankMeshToMeshBuffer(tk.Mesh, *compID); mb != nil {
			out = append(out, MovingPartMesh{
				Mesh:     mb,
				Role:     "w8_tank_conformal",
				Color:    color.RGBA{R: 38, G: 166, B: 214, A: 118},
				External: true,
			})
			*compID++
		}
	}
	return out
}

func tankMeshToMeshBuffer(tm tanks.TankMesh, compID uint32) *MeshBuffer {
	if len(tm.Vertices) == 0 || len(tm.Triangles) == 0 {
		return nil
	}
	mb := &MeshBuffer{BBox: math3d.EmptyBBox3()}
	panelID := uint32(1)
	nVerts := uint32(len(tm.Vertices))
	for _, tri := range tm.Triangles {
		if tri[0] >= nVerts || tri[1] >= nVerts || tri[2] >= nVerts {
			continue
		}
		v0, v1, v2 := tm.Vertices[tri[0]], tm.Vertices[tri[1]], tm.Vertices[tri[2]]
		if !vec3Finite(v0) || !vec3Finite(v1) || !vec3Finite(v2) {
			continue
		}
		appendTriWave56(mb, v0, v1, v2, compID, panelID)
		panelID++
	}
	if mb.TriangleCount() == 0 {
		return nil
	}
	mb.ComputeBBox()
	gjscene.RecalcSmoothNormals(mb, 0)
	return mb
}

func buildFOVParts(cockpit *fov.CockpitConfig, sensors []fov.SensorFOVConfig, compID *uint32) []MovingPartMesh {
	var out []MovingPartMesh
	if cockpit != nil && vec3Finite(cockpit.DesignEyePointCAD) {
		downDeg := cockpit.TargetDownVisionDeg
		if downDeg <= 0 || math.IsNaN(downDeg) || math.IsInf(downDeg, 0) {
			downDeg = 17.0
		}
		cfg := fov.SensorFOVConfig{
			ID:        "cockpit_dep",
			OriginCAD: cockpit.DesignEyePointCAD,
			Shape:     fov.FOVRectangular,
			PanDeg:    0,
			TiltDeg:   -0.5 * downDeg,
			HFOVDeg:   90.0,
			VFOVDeg:   downDeg + 15.0,
			MaxRangeM: 6.0,
		}
		if mb := buildFOVFrustumMesh(cfg, *compID); mb != nil {
			out = append(out, MovingPartMesh{
				Mesh:     mb,
				Role:     "w8_fov_cockpit",
				Color:    color.RGBA{R: 56, G: 189, B: 248, A: 84},
				External: true,
			})
			*compID++
		}
	}
	for _, s := range sensors {
		if !vec3Finite(s.OriginCAD) {
			continue
		}
		if mb := buildFOVFrustumMesh(s, *compID); mb != nil {
			out = append(out, MovingPartMesh{
				Mesh:     mb,
				Role:     "w8_fov_sensor",
				Color:    color.RGBA{R: 16, G: 185, B: 129, A: 88},
				External: true,
			})
			*compID++
		}
	}
	return out
}

func buildFOVFrustumMesh(cfg fov.SensorFOVConfig, compID uint32) *MeshBuffer {
	r := cfg.MaxRangeM
	if r <= 0 || math.IsNaN(r) || math.IsInf(r, 0) {
		r = 4.0
	}
	if r > fovMaxDisplayM {
		r = fovMaxDisplayM
	}
	if r < fovMinDisplayM {
		r = fovMinDisplayM
	}
	hfov := cfg.HFOVDeg
	if hfov <= 1 || hfov >= 175 || math.IsNaN(hfov) {
		hfov = 45.0
	}
	vfov := cfg.VFOVDeg
	if vfov <= 1 || vfov >= 175 || math.IsNaN(vfov) {
		vfov = hfov
	}

	fwd, right, up := fovBasisCAD(cfg.PanDeg, cfg.TiltDeg, cfg.RollDeg)
	apex := cfg.OriginCAD
	farCenter := apex.Add(fwd.Scale(r))

	mb := &MeshBuffer{BBox: math3d.EmptyBBox3()}
	panelID := uint32(1)

	if cfg.Shape == fov.FOVCircular {
		rad := r * math.Tan(0.5*hfov*math.Pi/180.0)
		ring := make([]math3d.Vec3, fovConeSegments)
		for i := 0; i < fovConeSegments; i++ {
			ang := 2.0 * math.Pi * float64(i) / float64(fovConeSegments)
			ring[i] = farCenter.Add(right.Scale(rad * math.Cos(ang))).Add(up.Scale(rad * math.Sin(ang)))
		}
		for i := 0; i < fovConeSegments; i++ {
			next := (i + 1) % fovConeSegments
			appendTriWave56(mb, apex, ring[i], ring[next], compID, panelID)
			panelID++
		}
	} else {
		halfW := r * math.Tan(0.5*hfov*math.Pi/180.0)
		halfH := r * math.Tan(0.5*vfov*math.Pi/180.0)
		c0 := farCenter.Add(right.Scale(-halfW)).Add(up.Scale(halfH))
		c1 := farCenter.Add(right.Scale(halfW)).Add(up.Scale(halfH))
		c2 := farCenter.Add(right.Scale(halfW)).Add(up.Scale(-halfH))
		c3 := farCenter.Add(right.Scale(-halfW)).Add(up.Scale(-halfH))
		appendTriWave56(mb, apex, c0, c1, compID, panelID)
		panelID++
		appendTriWave56(mb, apex, c1, c2, compID, panelID)
		panelID++
		appendTriWave56(mb, apex, c2, c3, compID, panelID)
		panelID++
		appendTriWave56(mb, apex, c3, c0, compID, panelID)
	}
	if mb.TriangleCount() == 0 {
		return nil
	}
	mb.ComputeBBox()
	gjscene.RecalcSmoothNormals(mb, 0)
	return mb
}

func fovBasisCAD(panDeg, tiltDeg, rollDeg float64) (fwd, right, up math3d.Vec3) {
	pan := panDeg * math.Pi / 180.0
	tilt := tiltDeg * math.Pi / 180.0
	roll := rollDeg * math.Pi / 180.0
	cosT, sinT := math.Cos(tilt), math.Sin(tilt)
	cosP, sinP := math.Cos(pan), math.Sin(pan)

	fwd = math3d.Vec3{
		X: -cosT * cosP,
		Y: cosT * sinP,
		Z: sinT,
	}.Normalized()
	worldUp := math3d.Vec3{Z: 1}
	if math.Abs(fwd.Dot(worldUp)) > 0.995 {
		worldUp = math3d.Vec3{X: 1}
	}
	right = fwd.Cross(worldUp).Normalized()
	up = right.Cross(fwd).Normalized()

	if math.Abs(roll) > 1e-6 {
		cr, sr := math.Cos(roll), math.Sin(roll)
		r2 := right.Scale(cr).Add(up.Scale(sr))
		u2 := up.Scale(cr).Sub(right.Scale(sr))
		right, up = r2.Normalized(), u2.Normalized()
	}
	return fwd, right, up
}

func buildEnvelopeParts(envelopes []*cadimport.ReferenceEnvelope, compID *uint32) []MovingPartMesh {
	if len(envelopes) == 0 {
		return nil
	}
	out := make([]MovingPartMesh, 0, len(envelopes))
	for _, env := range envelopes {
		if env == nil {
			continue
		}
		var mb *MeshBuffer
		if len(env.Triangles) > 0 {
			mb = &MeshBuffer{BBox: math3d.EmptyBBox3()}
			panelID := uint32(1)
			for _, tri := range env.Triangles {
				if !vec3Finite(tri.A) || !vec3Finite(tri.B) || !vec3Finite(tri.C) {
					continue
				}
				appendTriWave56(mb, tri.A, tri.B, tri.C, *compID, panelID)
				panelID++
			}
			if mb.TriangleCount() == 0 {
				mb = nil
			} else {
				mb.ComputeBBox()
				gjscene.RecalcSmoothNormals(mb, 0)
			}
		} else if env.Bounds.IsFinite() {
			if pm := coremesh.BuildBoxMesh(env.Bounds.Min, env.Bounds.Max, *compID, 1); pm != nil {
				mb = PanelMeshToMeshBuffer(pm, *compID)
			}
		}
		if mb == nil {
			continue
		}
		role := "w8_envelope_keepout"
		col := color.RGBA{R: 239, G: 68, B: 68, A: 92}
		if env.Kind == cadimport.EnvelopeKeepIn {
			role = "w8_envelope_keepin"
			col = color.RGBA{R: 34, G: 197, B: 94, A: 82}
		}
		out = append(out, MovingPartMesh{
			Mesh:     mb,
			Role:     role,
			Color:    col,
			External: true,
		})
		*compID++
	}
	return out
}

func resolveKarmanFairingMesh(mb *MeshBuffer, pm *coremesh.PanelMesh, compID *uint32) *MeshBuffer {
	if mb != nil && mb.TriangleCount() > 0 {
		*compID++
		return mb
	}
	if pm != nil {
		if converted := PanelMeshToMeshBuffer(pm, *compID); converted != nil {
			*compID++
			return converted
		}
	}
	return nil
}
