package app

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/blueprint"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/cad"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/livery"
	apscene "github.com/NullPunktsystems/Aperture/pkg/render/scene"
	gjapp "github.com/NullPunktsystems/Gongjang-core/pkg/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/vector"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ext"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/gpuvk"
	gjscene "github.com/NullPunktsystems/Gongjang-core/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

// AperturePlugin adapts Aperture's aerospace Controller to the Gongjang Core
// v0.3.0 IndustryPlugin & Extension Point contract so Aperture can be hosted or
// rendered headlessly via gongjang-core/pkg/app while preserving Aperture's
// native IDE state.
type AperturePlugin struct {
	gjapp.BasePlugin
	Ctrl *Controller
}

var _ gjapp.IndustryPlugin = (*AperturePlugin)(nil)

// NewAperturePlugin wraps ctrl in an IndustryPlugin adapter.
func NewAperturePlugin(ctrl *Controller) *AperturePlugin {
	return &AperturePlugin{Ctrl: ctrl}
}

func (p *AperturePlugin) Manifest() gjapp.AppManifest {
	return gjapp.AppManifest{
		ID:             "aperture",
		Name:           "Aperture",
		DisplayTitle:   "Aperture — Aerospace Engineering IDE",
		Version:        "0.3.0",
		CoreAPIVersion: ext.APIVersion,
		FileExtension:  ".aperture",
		DefaultWidth:   1600,
		DefaultHeight:  960,
		DefaultDark:    true,
		ShowLeftDock:   true,
		ShowRightDock:  true,
		ShowBottomDock: true,
	}
}

// RegisterExtensions wires Aperture's aerospace menus, CAD/Livery renderer pass,
// L0/L2 aero + DFM physics solver, STEP AP242 + Blueprint TDP ZIP exporters,
// and backend-agnostic telemetry GongjangPanel into Gongjang Core's Registry.
func (p *AperturePlugin) RegisterExtensions(reg *ext.Registry) error {
	if p == nil {
		return fmt.Errorf("aperture: nil plugin")
	}
	if reg == nil {
		return fmt.Errorf("aperture: nil extension registry")
	}

	menus := []ext.MenuExtension{
		&apertureMenuExt{
			id:       "aperture.menu.toggle_shading",
			menu:     "View",
			label:    "Cycle Viewport Shading (EDGES | SHADED | WIRE)",
			shortcut: "Z",
			fn: func(_ context.Context) error {
				if p.Ctrl == nil {
					return nil
				}
				p.Ctrl.mu.Lock()
				switch p.Ctrl.ViewportShading {
				case gpuvk.ShadingPBR:
					p.Ctrl.ViewportShading = gpuvk.ShadingPBRWithEdges
				case gpuvk.ShadingPBRWithEdges:
					p.Ctrl.ViewportShading = gpuvk.ShadingWireframe
				default:
					p.Ctrl.ViewportShading = gpuvk.ShadingPBR
				}
				p.Ctrl.mu.Unlock()
				return nil
			},
		},
		&apertureMenuExt{
			id:       "aperture.menu.run_aero",
			menu:     "Analysis",
			label:    "Run Live Aero & DFM Sweep",
			shortcut: "F5",
			fn: func(ctx context.Context) error {
				if p.Ctrl == nil {
					return nil
				}
				if ctx == nil {
					ctx = context.Background()
				}
				p.Ctrl.RefreshLivePhysics(ctx)
				return nil
			},
		},
		&apertureMenuExt{
			id:       "aperture.menu.export_tdp",
			menu:     "Export",
			label:    "Generate ASME Y14.5 / ISO 128 Blueprint TDP",
			shortcut: "Ctrl+Shift+E",
			fn: func(ctx context.Context) error {
				if p.Ctrl == nil || p.Ctrl.Store == nil {
					return nil
				}
				if ctx == nil {
					ctx = context.Background()
				}
				m := p.Ctrl.Store.Snapshot()
				if m == nil {
					return fmt.Errorf("aperture: nil aircraft snapshot")
				}
				pkg, err := blueprint.ExportTDP(ctx, m, blueprint.TDPConfig{AllowPrototypeWaiver: true})
				if err != nil {
					return err
				}
				p.Ctrl.mu.Lock()
				p.Ctrl.LiveBlueprint.Sheets = pkg.Sheets
				if pkg.Bundle != nil {
					p.Ctrl.LiveBlueprint.TDPArchive = pkg.Bundle.ArchiveBytes
					p.Ctrl.LiveBlueprint.TDPSHA256 = pkg.Bundle.ArchiveSHA
				}
				p.Ctrl.mu.Unlock()
				return nil
			},
		},
	}
	for _, m := range menus {
		if err := reg.RegisterMenu(m); err != nil {
			return err
		}
	}

	if err := reg.RegisterRenderer(&apertureCADLiveryRenderer{ctrl: p.Ctrl}); err != nil {
		return err
	}
	if err := reg.RegisterPhysicsSolver(&apertureAeroDFMSolver{ctrl: p.Ctrl}); err != nil {
		return err
	}
	if err := reg.RegisterExporter(&apertureSTEPExporter{ctrl: p.Ctrl}); err != nil {
		return err
	}
	if err := reg.RegisterExporter(&apertureBlueprintZIPExporter{ctrl: p.Ctrl}); err != nil {
		return err
	}
	if err := reg.RegisterUIPanel(&apertureTelemetryPanel{ctrl: p.Ctrl}); err != nil {
		return err
	}
	return nil
}

func (p *AperturePlugin) Tabs() []gjapp.TabSpec {
	tabs := []gjapp.TabSpec{
		{ID: "3d", Label: "3D", Kind: gjapp.TabViewport3D},
		{ID: "aero", Label: "Aero", Kind: gjapp.TabCustom},
		{ID: "prop", Label: "Prop", Kind: gjapp.TabCustom},
		{ID: "struct", Label: "Struct", Kind: gjapp.TabCustom},
	}
	tabs = append(tabs, observablesPluginTabs()...)
	tabs = append(tabs,
		gjapp.TabSpec{ID: "flight", Label: "Flight", Kind: gjapp.TabCustom},
		gjapp.TabSpec{ID: "optimize", Label: "Optimize", Kind: gjapp.TabCustom},
		gjapp.TabSpec{ID: "blueprints", Label: "Blueprints", Kind: gjapp.TabBlueprint},
		gjapp.TabSpec{ID: "plm", Label: "PLM", Kind: gjapp.TabCustom},
	)
	return tabs
}

func (p *AperturePlugin) Scene() *gjscene.Scene {
	if p == nil || p.Ctrl == nil {
		return nil
	}
	return p.Ctrl.Scene()
}

func (p *AperturePlugin) Camera() *camera.State {
	if p == nil || p.Ctrl == nil {
		return p.BasePlugin.Camera()
	}
	return &p.Ctrl.Camera
}

func (p *AperturePlugin) ViewportShading() gpuvk.ViewportShadingMode {
	if p == nil || p.Ctrl == nil {
		return p.BasePlugin.ViewportShading()
	}
	p.Ctrl.mu.RLock()
	mode := p.Ctrl.ViewportShading
	p.Ctrl.mu.RUnlock()
	return mode
}

func (p *AperturePlugin) SetViewportShading(mode gpuvk.ViewportShadingMode) {
	if p == nil || p.Ctrl == nil {
		p.BasePlugin.SetViewportShading(mode)
		return
	}
	p.Ctrl.mu.Lock()
	p.Ctrl.ViewportShading = mode
	p.Ctrl.mu.Unlock()
}

func (p *AperturePlugin) BlueprintSheets() []*vector.SheetDocument {
	if p == nil || p.Ctrl == nil {
		return nil
	}
	p.Ctrl.mu.RLock()
	sheets := p.Ctrl.LiveBlueprint.Sheets
	out := make([]*vector.SheetDocument, len(sheets))
	copy(out, sheets)
	p.Ctrl.mu.RUnlock()
	return out
}

func (p *AperturePlugin) StatusBar() gjapp.StatusBarSnapshot {
	if p == nil || p.Ctrl == nil {
		return gjapp.StatusBarSnapshot{
			ProjectLabel: "Aperture",
			StatusBadge:  "READY",
			StatusOK:     true,
			UnitsLabel:   "SI (m)",
			SyncLabel:    "Local",
		}
	}

	projectLabel := "Aperture"
	if p.Ctrl.Store != nil {
		if m := p.Ctrl.Store.Snapshot(); m != nil && m.Meta.Name != "" {
			projectLabel = m.Meta.Name
		}
	}

	summary := p.Ctrl.BuildabilitySummary()
	badge := summary.Headline
	if badge == "" {
		badge = "BUILDABLE"
	}
	statusOK := summary.Buildable
	pal := theme.PrecisionDark()
	accent := pal.TextMuted
	if !statusOK {
		accent = pal.StatusCritical
	}

	p.Ctrl.mu.RLock()
	syncLabel := p.Ctrl.ServerLabel
	p.Ctrl.mu.RUnlock()
	if syncLabel == "" {
		syncLabel = "Local"
	}

	return gjapp.StatusBarSnapshot{
		ProjectLabel: projectLabel,
		StatusBadge:  badge,
		StatusOK:     statusOK,
		UnitsLabel:   "SI (m)",
		SyncLabel:    syncLabel,
		AccentColor:  accent,
	}
}

type apertureMenuExt struct {
	id, menu, label, shortcut string
	fn                        func(ctx context.Context) error
}

func (m *apertureMenuExt) ID() string                        { return m.id }
func (m *apertureMenuExt) Menu() string                      { return m.menu }
func (m *apertureMenuExt) Label() string                     { return m.label }
func (m *apertureMenuExt) Shortcut() string                  { return m.shortcut }
func (m *apertureMenuExt) Execute(ctx context.Context) error { return m.fn(ctx) }

type apertureCADLiveryRenderer struct {
	ctrl *Controller
}

func (r *apertureCADLiveryRenderer) ID() string    { return "aperture.renderer.cad_livery" }
func (r *apertureCADLiveryRenderer) Label() string { return "Aperture CAD & Aerospace Livery Pass" }
func (r *apertureCADLiveryRenderer) PrepareScene(sc *gjscene.Scene) error {
	if sc == nil || r.ctrl == nil || r.ctrl.Store == nil {
		return nil
	}
	m := r.ctrl.Store.Snapshot()
	if m == nil {
		return nil
	}
	if len(sc.CompNames) == 0 {
		sc.CompNames = apscene.BuildComponentNames(m)
	}
	if sc.Livery == nil {
		liv := livery.DefaultForAircraft(m)
		sc.Livery = &liv
	}
	if r.ctrl.ShowBuildabilityHighlight.Load() {
		rep := r.ctrl.BuildabilitySnapshot()
		if len(rep.FailingComponentIDs) > 0 {
			sc.FailingComponentIDs = append([]string(nil), rep.FailingComponentIDs...)
			sc.FailingComps = apscene.BuildFailingCompMap(m, rep.FailingComponentIDs)
		} else {
			sc.FailingComponentIDs = nil
			sc.FailingComps = nil
		}
	} else {
		sc.FailingComponentIDs = nil
		sc.FailingComps = nil
	}
	return nil
}

type apertureAeroDFMSolver struct {
	ctrl *Controller
}

func (s *apertureAeroDFMSolver) ID() string     { return "aperture.solver.aero_dfm" }
func (s *apertureAeroDFMSolver) Name() string   { return "Aperture L0/L2 Aero + DFM Feasibility" }
func (s *apertureAeroDFMSolver) Domain() string { return "aero" }
func (s *apertureAeroDFMSolver) Solve(ctx context.Context, _ map[string]float64) (ext.SolveResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return ext.SolveResult{}, err
	}
	if s.ctrl == nil {
		return ext.SolveResult{}, fmt.Errorf("aperture: nil controller")
	}

	s.ctrl.mu.RLock()
	aero := s.ctrl.LiveAero
	s.ctrl.mu.RUnlock()

	if aero.LDMax <= 0 && len(aero.CL) == 0 {
		s.ctrl.RefreshLivePhysics(ctx)
		s.ctrl.mu.RLock()
		aero = s.ctrl.LiveAero
		s.ctrl.mu.RUnlock()
	}

	cl := aero.CruiseCL
	cd := aero.CD0Total + aero.CruiseCDi + aero.CDWave
	ld := aero.LDMax
	if ld <= 0 && cd > 1e-9 {
		ld = cl / cd
	}
	staticMargin := 0.0
	if math.Abs(aero.CLAlpha) > 1e-6 {
		staticMargin = -aero.CmAlpha / aero.CLAlpha
	}

	summary := s.ctrl.BuildabilitySummary()
	buildableVal := 0.0
	if summary.Buildable {
		buildableVal = 1.0
	}

	var warnings []string
	for _, f := range summary.Findings {
		warnings = append(warnings, fmt.Sprintf("%s: %s", f.RuleID, f.Message))
	}

	return ext.SolveResult{
		SolverID:  s.ID(),
		Converged: !math.IsNaN(ld) && !math.IsInf(ld, 0) && cd > 0,
		Metrics: map[string]float64{
			"L/D":           ld,
			"CL":            cl,
			"CD":            cd,
			"static_margin": staticMargin,
			"buildable":     buildableVal,
		},
		Warnings: warnings,
	}, nil
}

type apertureSTEPExporter struct {
	ctrl *Controller
}

func (e *apertureSTEPExporter) ID() string            { return "aperture.exporter.step" }
func (e *apertureSTEPExporter) Label() string         { return "STEP AP242 Ed.3 CAD + PMI" }
func (e *apertureSTEPExporter) FileExtension() string { return ".step" }
func (e *apertureSTEPExporter) Export(ctx context.Context, targetPath string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if strings.TrimSpace(targetPath) == "" {
		return fmt.Errorf("aperture: empty export target path")
	}
	if e.ctrl == nil || e.ctrl.Store == nil {
		return fmt.Errorf("aperture: nil controller store")
	}
	snap := e.ctrl.Store.Snapshot()
	if snap == nil {
		return fmt.Errorf("aperture: nil aircraft snapshot")
	}
	if err := evalgate.CheckSTEPOrDXFExport(snap); err != nil {
		return err
	}
	raw, err := cad.ExportSTEPAP242(snap, cad.STEPPMIOptions{})
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
		return err
	}
	return os.WriteFile(targetPath, raw, 0o600)
}

type apertureBlueprintZIPExporter struct {
	ctrl *Controller
}

func (e *apertureBlueprintZIPExporter) ID() string            { return "aperture.exporter.blueprint_zip" }
func (e *apertureBlueprintZIPExporter) Label() string         { return "ASME Y14.5 Blueprint TDP ZIP" }
func (e *apertureBlueprintZIPExporter) FileExtension() string { return ".zip" }
func (e *apertureBlueprintZIPExporter) Export(ctx context.Context, targetPath string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if strings.TrimSpace(targetPath) == "" {
		return fmt.Errorf("aperture: empty export target path")
	}
	if e.ctrl == nil || e.ctrl.Store == nil {
		return fmt.Errorf("aperture: nil controller store")
	}
	snap := e.ctrl.Store.Snapshot()
	if snap == nil {
		return fmt.Errorf("aperture: nil aircraft snapshot")
	}
	if err := evalgate.CheckASMETDPExport(); err != nil {
		return err
	}
	pkg, err := blueprint.ExportTDP(ctx, snap, blueprint.TDPConfig{AllowPrototypeWaiver: true})
	if err != nil {
		return err
	}
	if pkg.Bundle == nil || len(pkg.Bundle.ArchiveBytes) == 0 {
		return fmt.Errorf("aperture: empty TDP archive")
	}
	if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
		return err
	}
	return os.WriteFile(targetPath, pkg.Bundle.ArchiveBytes, 0o600)
}

// apertureTelemetryPanel is a backend-agnostic ext.GongjangPanel (zero Gio imports)
// exposing live aerospace telemetry, buildability gate, and quick actions via PanelBuilder.
type apertureTelemetryPanel struct {
	ctrl *Controller
}

func (p *apertureTelemetryPanel) ID() string          { return "aperture.panel.telemetry" }
func (p *apertureTelemetryPanel) Title() string       { return "AIRCRAFT TELEMETRY" }
func (p *apertureTelemetryPanel) Zone() ext.PanelZone { return ext.ZoneInspector }
func (p *apertureTelemetryPanel) Build(b ext.PanelBuilder) {
	if b == nil || p.ctrl == nil {
		return
	}
	p.ctrl.mu.RLock()
	aero := p.ctrl.LiveAero
	p.ctrl.mu.RUnlock()
	summary := p.ctrl.BuildabilitySummary()

	b.Section("AERODYNAMICS & STABILITY")
	b.Metric("Mach", fmt.Sprintf("%.2f", aero.Mach), true)
	b.Metric("L/D Max", fmt.Sprintf("%.2f", aero.LDMax), aero.LDMax > 0)
	b.Metric("Cruise CL", fmt.Sprintf("%.3f", aero.CruiseCL), true)
	b.Metric("CD0 Total", fmt.Sprintf("%.4f", aero.CD0Total), aero.CD0Total > 0)

	b.Section("MANUFACTURING GATE")
	b.Metric("DFM Status", summary.Headline, summary.Buildable)
	b.Toggle("aperture.highlight_dfm", "Highlight Failing Parts", p.ctrl.ShowBuildabilityHighlight.Load(), func(v bool) {
		p.ctrl.SetShowBuildabilityHighlight(v)
	})
	b.Action("aperture.refresh_physics", "Recompute Physics", true, func() {
		p.ctrl.RefreshLivePhysics(context.Background())
	})
}
