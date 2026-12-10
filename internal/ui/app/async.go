package app

import (
	"context"
	"image/color"
	"math"
	"time"

	"github.com/cinderflaer/aerosym/pkg/kinematics"
	"github.com/cinderflaer/aerosym/pkg/materials"
	"github.com/cinderflaer/aerosym/pkg/math3d"
	"github.com/cinderflaer/aerosym/pkg/model"
	"github.com/cinderflaer/aerosym/pkg/render/scene"
)

// WorkspaceKind represents one of AeroSym's 5 clean, plain-English top-level workspaces.
type WorkspaceKind uint8

const (
	WorkspaceModel WorkspaceKind = iota
	WorkspaceAnalyze
	WorkspaceFly
	WorkspaceOptimize
	WorkspaceExport
)

// Label returns the plain-English workspace name for the top header bar.
func (w WorkspaceKind) Label() string {
	switch w {
	case WorkspaceAnalyze:
		return "Analyze"
	case WorkspaceFly:
		return "Fly"
	case WorkspaceOptimize:
		return "Optimize"
	case WorkspaceExport:
		return "Export"
	default:
		return "Model"
	}
}

// ActiveWorkspace maps the current EngineeringMode to its top-level workspace.
func (c *Controller) ActiveWorkspace() WorkspaceKind {
	switch c.Mode {
	case ModeAero, ModeStructProp, ModeStealthRadar:
		return WorkspaceAnalyze
	case ModeFlightFBW:
		return WorkspaceFly
	case ModeEvolution:
		return WorkspaceOptimize
	case ModeBlueprint, ModeAIMCP:
		return WorkspaceExport
	default:
		return WorkspaceModel
	}
}

// SetWorkspace switches to one of the 5 top-level workspaces while preserving
// the active sub-tab in Analyze or Export.
func (c *Controller) SetWorkspace(ws WorkspaceKind) {
	switch ws {
	case WorkspaceModel:
		c.Mode = ModeCAD
	case WorkspaceAnalyze:
		c.SetAnalyzeSubTab(c.AnalyzeSubTab)
	case WorkspaceFly:
		c.Mode = ModeFlightFBW
	case WorkspaceOptimize:
		c.Mode = ModeEvolution
	case WorkspaceExport:
		c.SetExportSubTab(c.ExportSubTab)
	}
	c.MarkDirty(DirtyLayout)
}

// SetAnalyzeSubTab selects 0=Aerodynamics, 1=Propulsion, 2=Structures & FSI, 3=Stealth & Radar.
func (c *Controller) SetAnalyzeSubTab(tab int) {
	if tab < 0 || tab > 3 {
		tab = 0
	}
	c.AnalyzeSubTab = tab
	switch tab {
	case 0:
		c.Mode = ModeAero
	case 1, 2:
		c.Mode = ModeStructProp
	case 3:
		c.Mode = ModeStealthRadar
	}
	c.MarkDirty(DirtyLayout)
}

// SetExportSubTab selects 0=Blueprints, 1=DFM & TDP, 2=Requirements & PLM, 3=AI / MCP.
func (c *Controller) SetExportSubTab(tab int) {
	if tab < 0 || tab > 3 {
		tab = 0
	}
	c.ExportSubTab = tab
	switch tab {
	case 0, 1, 2:
		c.Mode = ModeBlueprint
	case 3:
		c.Mode = ModeAIMCP
	}
	c.MarkDirty(DirtyLayout)
}

// ActiveLayoutKey returns the dock layout key for the active workspace and sub-tab.
func (c *Controller) ActiveLayoutKey() string {
	switch c.ActiveWorkspace() {
	case WorkspaceAnalyze:
		switch c.AnalyzeSubTab {
		case 1:
			return "prop"
		case 2:
			return "struct_only"
		case 3:
			return "stealth_radar"
		default:
			return "aero"
		}
	case WorkspaceFly:
		return "flight_fbw"
	case WorkspaceOptimize:
		return "evo"
	case WorkspaceExport:
		switch c.ExportSubTab {
		case 1:
			return "export_dfm"
		case 2:
			return "export_plm"
		case 3:
			return "ai_mcp"
		default:
			return "blueprint"
		}
	default:
		return "cad"
	}
}

// IsComputing reports whether a background physics solver refresh is currently running.
func (c *Controller) IsComputing() bool {
	return c.bgComputing.Load()
}

// CommitEditInteractive applies a reversible model.Command immediately on the UI thread,
// rebuilds the 3D scene mesh in <2ms, and schedules heavy physics solvers asynchronously
// (debounced 150ms) so dragging sliders or 3D gizmos NEVER blocks the UI.
func (c *Controller) CommitEditInteractive(cmd model.Command) error {
	if _, _, err := c.Store.Commit(cmd); err != nil {
		return err
	}
	c.mu.Lock()
	c.Activity = append(c.Activity, ActivityEntry{
		Time:    time.Now(),
		Source:  "CAD",
		Message: cmd.Description(),
	})
	c.mu.Unlock()
	c.RebuildScene()
	c.MarkDirty(DirtyLayout | DirtySceneGeom)
	c.ScheduleBackgroundRefresh(150 * time.Millisecond)
	return nil
}

// ScheduleBackgroundRefresh debounces and executes heavy physics solvers
// (Aero VLM, Structures, Radar RCS, Blueprint TDP, PLM) on a cancellable background goroutine.
func (c *Controller) ScheduleBackgroundRefresh(debounce time.Duration) {
	if debounce <= 0 {
		debounce = 150 * time.Millisecond
	}
	c.bgMu.Lock()
	if c.bgTimer != nil {
		c.bgTimer.Stop()
	}
	if c.bgCancel != nil {
		c.bgCancel()
		c.bgCancel = nil
	}
	seq := c.bgSeq.Add(1)
	c.bgComputing.Store(true)
	c.bgTimer = time.AfterFunc(debounce, func() {
		ctx, cancel := context.WithCancel(context.Background())
		c.bgMu.Lock()
		if c.bgSeq.Load() != seq {
			c.bgMu.Unlock()
			cancel()
			return
		}
		c.bgCancel = cancel
		c.bgMu.Unlock()

		defer func() {
			cancel()
			if c.bgSeq.Load() == seq {
				c.bgComputing.Store(false)
				c.MarkDirty(DirtyLayout | DirtySceneAero | DirtyCharts)
			}
		}()

		c.InitEvoDefaults()
		c.RefreshLivePhysics(ctx)
	})
	c.bgMu.Unlock()
	c.MarkDirty(DirtyLayout)
}

// CancelBackgroundRefresh cancels any pending or in-flight background physics refresh.
func (c *Controller) CancelBackgroundRefresh() {
	c.bgMu.Lock()
	if c.bgTimer != nil {
		c.bgTimer.Stop()
		c.bgTimer = nil
	}
	if c.bgCancel != nil {
		c.bgCancel()
		c.bgCancel = nil
	}
	c.bgSeq.Add(1)
	c.bgComputing.Store(false)
	c.bgMu.Unlock()
}

// ActiveAircraftShortName returns a crisp human-friendly name for the top-bar dropdown pill.
func (c *Controller) ActiveAircraftShortName() string {
	switch c.ActiveRefID {
	case "blank":
		return "Custom Blank"
	case "ref1_c172":
		return "Cessna 172"
	case "ref2_b747":
		return "Boeing 747"
	case "ref3_f16":
		return "F-16 Fighter"
	case "ref4_hale":
		return "HALE UAV"
	case "5thgen":
		return "5th-Gen Stealth"
	default:
		if snap := c.Store.Snapshot(); snap != nil && snap.Meta.Name != "" {
			return snap.Meta.Name
		}
		return "Aircraft"
	}
}

func buildBlankStarterAircraft() *model.AircraftModel {
	return kinematics.NewBlankAircraft("New Custom Aircraft", "fighter")
}

// buildMovingPartSceneMeshes syncs the live kinematics rig from UI sliders (or animation),
// computes aerodynamic/RCS deltas, and converts articulated PanelMeshes into scene.MovingPartMesh.
func (c *Controller) buildMovingPartSceneMeshes(cur *model.AircraftModel) []scene.MovingPartMesh {
	c.mu.Lock()
	if c.LiveRig == nil {
		c.LiveRig = kinematics.DefaultRigForModel(cur)
	}
	rig := c.LiveRig
	if c.Animating {
		rig.StepAnimation(0.03, true)
	} else {
		for _, p := range rig.Parts {
			switch p.Kind {
			case kinematics.KindLandingGear:
				// GearDeploy01: 1=deployed (0 deg), 0=retracted (90 deg)
				rig.SetAngleDeg(p.ID, (1.0-c.GearDeploy01)*p.MaxAngleDeg)
			case kinematics.KindFlap:
				rig.SetAngleDeg(p.ID, c.FlapDeg)
			case kinematics.KindAileron, kinematics.KindFlaperon, kinematics.KindElevon:
				rig.SetAngleDeg(p.ID, c.AileronDeg)
			case kinematics.KindElevator:
				rig.SetAngleDeg(p.ID, c.ElevatorDeg)
			case kinematics.KindRudder:
				rig.SetAngleDeg(p.ID, c.RudderDeg)
			case kinematics.KindWeaponsBayDoor:
				rig.SetAngleDeg(p.ID, c.BayDoorDeg)
			case kinematics.KindCanopy:
				rig.SetAngleDeg(p.ID, c.CanopyDeg)
			case kinematics.KindTVCNozzle:
				rig.SetAngleDeg(p.ID, c.TVCPitchDeg)
			}
		}
	}
	rigSnap := rig.Clone()
	deltas := kinematics.ComputePhysicsDeltas(cur, rigSnap)
	c.LiveKinDeltas = deltas
	var wingAlbedo color.RGBA
	if c.ActiveLivery != nil {
		matID := c.ActiveLivery.ComponentMaterials["main_wing"]
		if matID == "" {
			matID = c.ActiveLivery.ComponentMaterials["fuselage"]
		}
		if mat, ok := materials.Lookup(matID); ok {
			// Darken by 10% so control surface panel seams read cleanly against the wing skin
			wingAlbedo = color.RGBA{
				R: uint8(float64(mat.Albedo.R) * 0.90),
				G: uint8(float64(mat.Albedo.G) * 0.90),
				B: uint8(float64(mat.Albedo.B) * 0.90),
				A: 255,
			}
		}
	}
	c.mu.Unlock()

	artMeshes := kinematics.BuildArticulatedMeshes(cur, rigSnap)
	partByID := make(map[string]kinematics.MovingPart, len(rigSnap.Parts))
	for _, p := range rigSnap.Parts {
		partByID[p.ID] = p
	}
	animating := c.Animating
	out := make([]scene.MovingPartMesh, 0, len(artMeshes))
	for _, am := range artMeshes {
		if am.Mesh == nil {
			continue
		}
		part, hasPart := partByID[am.PartID]
		deflected := false
		if hasPart {
			deflected = math.Abs(rigSnap.EffectiveAngleDeg(part)-part.DefaultDeg) > 0.25
		}
		// Avoid Z-fighting on flush neutral control surfaces & bay doors; skip fully retracted gear.
		switch am.Kind {
		case kinematics.KindCanopy, kinematics.KindTVCNozzle, kinematics.KindPropRotor:
			// Always render distinct 3D mechanisms.
		case kinematics.KindLandingGear:
			if hasPart && rigSnap.DeployFraction(part) < 0.02 && !animating {
				continue
			}
		default:
			if !deflected && !animating {
				continue
			}
		}

		rb := am.Mesh.ToRenderBuffers()
		if rb == nil || len(rb.Positions) == 0 || len(rb.Indices) == 0 {
			continue
		}
		mb := &scene.MeshBuffer{
			Positions:   rb.Positions,
			Normals:     rb.Normals,
			Indices:     rb.Indices,
			ComponentID: rb.ComponentID,
			PanelID:     rb.PanelID,
			BBox:        math3d.EmptyBBox3(),
		}
		mb.ComputeBBox()
		var col color.RGBA
		if am.Kind != kinematics.KindCanopy && am.Kind != kinematics.KindLandingGear &&
			am.Kind != kinematics.KindTVCNozzle && am.Kind != kinematics.KindPropRotor && wingAlbedo.A > 0 {
			col = wingAlbedo
		}
		out = append(out, scene.MovingPartMesh{
			Mesh:      mb,
			Role:      am.Role,
			Deflected: deflected,
			Color:     col,
		})
	}
	return out
}
