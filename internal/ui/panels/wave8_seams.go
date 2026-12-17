package panels

import (
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
)

// RegisterWave8Panels mounts all five new Wave 8 top-level workbench panels
// into the shared dock registry and connects cross-blob 3D Vulkan scene hooks
// (W8-2, W8-3, W8-4, W8-5, W8-6) into W8-1's ViewportPanel RebuildScene pipeline:
//   - "wave5_aero":       W8-3 eVTOL Transition, Slipstream/Strip & Aeroelastic Studio
//   - "equations_dag":    W8-4 Parametric Equations DAG Editor (#145)
//   - "diff_script_mc":   W8-4 Revision Diff + 3D Ghost, Batch Scripting & Monte Carlo (#152-#154)
//   - "gear_intake":      W8-5 3D Landing Gear, Air Intakes/S-Ducts/Nozzles & Install Drag (#171-#173)
//   - "safety_acoustics": W8-6 Mirror-VLM Ground Effect, OEI V_MC, FOV Cones & Acoustics (#178-#181)
func RegisterWave8Panels(reg map[dock.PanelID]dock.Panel, ctrl *app.Controller) {
	if reg == nil {
		return
	}

	wave5Aero := NewWave5AeroPanel(ctrl)
	equations := NewEquationsPanel(ctrl)
	diffScriptMC := NewDiffScriptMCPanel(ctrl)
	gearIntake := NewGearIntakePanel(ctrl)
	safetyAcoustics := NewSafetyAcousticsPanel(ctrl)

	reg["wave5_aero"] = wave5Aero
	reg["equations_dag"] = equations
	reg["diff_script_mc"] = diffScriptMC
	reg["gear_intake"] = gearIntake
	reg["safety_acoustics"] = safetyAcoustics

	vp, _ := reg["viewport"].(*ViewportPanel)
	notifyDirty := func() {
		if vp != nil {
			vp.NotifyWave56SceneDirty()
			return
		}
		NotifyViewportWave56Dirty(ctrl)
	}

	// Connect OnSceneDirty callbacks across all Wave 6 & Wave 8 panels.
	wave5Aero.OnSceneDirty = notifyDirty
	equations.OnSceneDirty = notifyDirty
	diffScriptMC.OnSceneDirty = notifyDirty
	gearIntake.SetOnSceneDirty(notifyDirty)
	safetyAcoustics.OnSceneDirty = notifyDirty

	var highLiftPanel *HighLiftPanel
	if hl, ok := reg["high_lift"].(*HighLiftPanel); ok && hl != nil {
		highLiftPanel = hl
		highLiftPanel.SetOnSceneDirty(notifyDirty)
	}
	var kinPanel *KinematicsPanel
	if kp, ok := reg["kinematics"].(*KinematicsPanel); ok && kp != nil {
		kinPanel = kp
		kinPanel.SetOnSceneDirty(notifyDirty)
	}
	var compPanel *CompositesPanel
	if cp, ok := reg["composites"].(*CompositesPanel); ok && cp != nil {
		compPanel = cp
		compPanel.SetOnSceneDirty(notifyDirty)
	}
	if splane, ok := reg["flight_splane"].(*SPlanePanel); ok && splane != nil {
		splane.SetOnSceneDirty(notifyDirty)
	}
	var propGrid *IDEPropertyGridPanel
	if pg, ok := reg["ide_propgrid"].(*IDEPropertyGridPanel); ok && pg != nil {
		propGrid = pg
		propGrid.SetOnSceneDirty(notifyDirty)
	}

	if vp == nil {
		return
	}

	vp.RegisterWave56Hooks(Wave56SceneHooks{
		KarmanFairingMesh: func() *scene.MeshBuffer {
			if propGrid == nil {
				return nil
			}
			meshes := propGrid.KarmanFairingMesh()
			if len(meshes) == 0 {
				return nil
			}
			bufs := make([]*scene.MeshBuffer, 0, len(meshes))
			for i, pm := range meshes {
				if mb := scene.PanelMeshToMeshBuffer(pm, uint32(9000+i)); mb != nil {
					bufs = append(bufs, mb)
				}
			}
			if len(bufs) == 0 {
				return nil
			}
			if len(bufs) == 1 {
				return bufs[0]
			}
			return scene.MergeBuffers(bufs...)
		},
		ShowKarmanFairing: func() bool {
			return propGrid != nil && propGrid.ShowKarmanFairings()
		},
		L3CpOverlay: func(_ *scene.MeshBuffer) *scene.AeroOverlay {
			if propGrid == nil {
				return nil
			}
			return l3OverlayDataToSceneOverlay(propGrid.L3CpOverlay())
		},
		L3CpUpdatedAt: func() int64 {
			if propGrid == nil {
				return 0
			}
			return propGrid.L3CpUpdatedAt()
		},
		ShowL3CpOverlay: func() bool {
			return propGrid != nil && propGrid.ShowL3CpOverlay()
		},
		DiffGhostModel: func() *model.AircraftModel {
			if !diffScriptMC.GhostOverlayEnabled() {
				return nil
			}
			return diffScriptMC.GhostModel()
		},
		ShowDiffGhost: func() bool {
			return diffScriptMC.GhostOverlayEnabled() && diffScriptMC.GhostModel() != nil
		},
		ShowControlMesh: func() bool {
			return highLiftPanel != nil && highLiftPanel.ShowControlMesh()
		},
		ShowKinematics: func() bool {
			return kinPanel != nil && kinPanel.ShowKinematics()
		},
		ShowLandingGear: func() bool {
			return gearIntake.ShowLandingGear()
		},
		ShowIntakes: func() bool {
			return gearIntake.ShowIntakes()
		},
		ShowWingboxTanks: func() bool {
			return compPanel != nil && compPanel.ShowWingboxTanks()
		},
		ShowFOVCones: func() bool {
			return safetyAcoustics.ShowFOVCones()
		},
	})
}

func l3OverlayDataToSceneOverlay(data *L3CpOverlayData) *scene.AeroOverlay {
	if data == nil || !data.Enabled || len(data.Cp) == 0 {
		return nil
	}
	vals := make([]float32, len(data.Cp))
	for i, v := range data.Cp {
		vals[i] = float32(v)
	}
	return &scene.AeroOverlay{
		Channel:  scene.ChannelCp,
		PerPanel: true,
		Values:   vals,
		MinVal:   float32(data.CpMin),
		MaxVal:   float32(data.CpMax),
	}
}
