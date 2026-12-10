package app

import (
	"context"
	"time"

	"github.com/cinderflaer/aerosym/pkg/math3d"
	"github.com/cinderflaer/aerosym/pkg/model"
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
	m := &model.AircraftModel{
		Meta: model.AircraftMetadata{
			ID:             "aerosym-custom-blank",
			Name:           "New Custom Aircraft",
			Classification: "fighter",
		},
		Ref: model.ReferenceGeom{
			SRef:   18.0,
			BRef:   9.0,
			CRef:   2.2,
			MRCCAD: math3d.Vec3{X: 4.5, Y: 0, Z: 0},
		},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{{
				ID: "fuse-main", Name: "Main Fuselage",
				Sections: []model.FuselageSection{
					{StationX: 0.0, Width: 0.08, Height: 0.08, Shape: "point"},
					{StationX: 1.8, Width: 0.90, Height: 0.85, Shape: "superellipse", ExpTop: 2.0, ExpBot: 2.0},
					{StationX: 4.5, Width: 1.20, Height: 1.10, Shape: "superellipse", ExpTop: 2.0, ExpBot: 2.0},
					{StationX: 8.0, Width: 1.05, Height: 0.95, Shape: "superellipse", ExpTop: 2.0, ExpBot: 2.0},
					{StationX: 10.5, Width: 0.35, Height: 0.35, Shape: "ellipse"},
				},
			}},
			Wings: []model.WingSpec{{
				ID: "wing-main", Name: "Main Wing", Role: "main_wing", Symmetric: true,
				OriginCAD: math3d.Vec3{X: 3.6, Y: 0.55, Z: 0.0},
				Sections: []model.WingSection{
					{SpanY: 0.0, Chord: 2.6, SweepRad: 0.30, Dihedral: 0.03, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
					{SpanY: 4.0, Chord: 1.1, SweepRad: 0.30, Dihedral: 0.03, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
				},
			}},
		},
		Structure: model.StructureSpec{
			NLimitPos: 6.0, NLimitNeg: -3.0, SafetyFactor: 1.5,
			FrontSparFrac: 0.15, RearSparFrac: 0.65, MaterialSpec: "AMS-4045 (7075-T6)",
		},
		FCS: model.FCSSpec{Architecture: "fbw_ndi"},
	}
	_ = m.Finalize()
	return m
}
