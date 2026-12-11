package app

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"testing"

	gjapp "github.com/cinderflaer/gongjang-core/pkg/app"
	"github.com/cinderflaer/gongjang-core/pkg/ext"
	"github.com/cinderflaer/gongjang-core/pkg/render/gpuvk"
	gjscene "github.com/cinderflaer/gongjang-core/pkg/render/scene"
)

type recordingPanelBuilder struct {
	sections int
	metrics  int
	toggles  int
	actions  int
}

func (b *recordingPanelBuilder) Section(_ string)                                                    { b.sections++ }
func (b *recordingPanelBuilder) Metric(_, _ string, _ bool)                                          { b.metrics++ }
func (b *recordingPanelBuilder) Slider(_, _ string, _, _, _ float64, _ string, _ func(float64))      {}
func (b *recordingPanelBuilder) Toggle(_, _ string, _ bool, _ func(bool))                            { b.toggles++ }
func (b *recordingPanelBuilder) Action(_, _ string, _ bool, _ func())                                { b.actions++ }

type mismatchedVersionPlugin struct {
	*AperturePlugin
}

func (p *mismatchedVersionPlugin) Manifest() gjapp.AppManifest {
	m := p.AperturePlugin.Manifest()
	m.CoreAPIVersion = ext.APIVersion + 99
	return m
}

func TestAperturePluginHostAndHeadlessRender(t *testing.T) {
	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	plugin := NewAperturePlugin(ctrl)

	manifest := plugin.Manifest()
	if manifest.ID != "aperture" || manifest.Name != "Aperture" || manifest.FileExtension != ".aperture" {
		t.Fatalf("unexpected manifest: %+v", manifest)
	}
	if manifest.CoreAPIVersion != ext.APIVersion {
		t.Fatalf("CoreAPIVersion = %d, want %d", manifest.CoreAPIVersion, ext.APIVersion)
	}
	if !manifest.DefaultDark || !manifest.ShowRightDock {
		t.Fatalf("expected DefaultDark and ShowRightDock enabled: %+v", manifest)
	}

	tabs := plugin.Tabs()
	wantLabels := []string{"3D", "Aero", "Prop", "Struct", "Stealth", "Flight", "Optimize", "Blueprints", "PLM"}
	if len(tabs) != len(wantLabels) {
		t.Fatalf("expected %d tabs, got %d", len(wantLabels), len(tabs))
	}
	for i, want := range wantLabels {
		if tabs[i].Label != want {
			t.Errorf("tab[%d].Label = %q, want %q", i, tabs[i].Label, want)
		}
	}

	plugin.SetViewportShading(gpuvk.ShadingPBRWithEdges)
	if got := plugin.ViewportShading(); got != gpuvk.ShadingPBRWithEdges {
		t.Fatalf("ViewportShading = %v, want ShadingPBRWithEdges", got)
	}
	if ctrl.ViewportShading != gpuvk.ShadingPBRWithEdges {
		t.Fatalf("Controller.ViewportShading not updated via plugin")
	}

	host, err := gjapp.NewHost(plugin, gjapp.LaunchOptions{InitialTab: "3d"})
	if err != nil {
		t.Fatalf("NewHost: %v", err)
	}
	defer host.Close()
	if host.ActiveTabIdx != 0 {
		t.Fatalf("expected ActiveTabIdx 0, got %d", host.ActiveTabIdx)
	}

	// Verify all 5 extension points registered cleanly on host.Ext.
	if got := len(host.Ext.Menus()); got != 3 {
		t.Fatalf("expected 3 registered menus, got %d", got)
	}
	if got := len(host.Ext.Renderers()); got != 1 {
		t.Fatalf("expected 1 registered renderer, got %d", got)
	}
	if got := len(host.Ext.PhysicsSolvers()); got != 1 {
		t.Fatalf("expected 1 registered physics solver, got %d", got)
	}
	if got := len(host.Ext.Exporters()); got != 2 {
		t.Fatalf("expected 2 registered exporters, got %d", got)
	}
	panels := host.Ext.PanelsForZone(ext.ZoneInspector)
	if len(panels) != 1 {
		t.Fatalf("expected 1 registered inspector GongjangPanel, got %d", len(panels))
	}

	// Exercise backend-agnostic GongjangPanel builder (zero Gio).
	var pb recordingPanelBuilder
	panels[0].Build(&pb)
	if pb.sections < 2 || pb.metrics < 4 || pb.toggles < 1 || pb.actions < 1 {
		t.Fatalf("unexpected panel builder telemetry counts: %+v", pb)
	}

	// Exercise RendererExtension.
	blankScene := &gjscene.Scene{}
	if err := host.Ext.Renderers()[0].PrepareScene(blankScene); err != nil {
		t.Fatalf("PrepareScene: %v", err)
	}
	if blankScene.Livery == nil || len(blankScene.CompNames) == 0 {
		t.Fatalf("expected PrepareScene to attach livery and CompNames")
	}

	// Exercise PhysicsSolver and verify real aerospace metrics.
	ctx := context.Background()
	res, err := host.Ext.PhysicsSolvers()[0].Solve(ctx, nil)
	if err != nil {
		t.Fatalf("PhysicsSolver.Solve: %v", err)
	}
	for _, key := range []string{"L/D", "CL", "CD", "static_margin", "buildable"} {
		v, ok := res.Metrics[key]
		if !ok || math.IsNaN(v) || math.IsInf(v, 0) {
			t.Fatalf("missing or non-finite metric %q: %v (ok=%v)", key, v, ok)
		}
	}

	// Exercise STEP AP242 Exporter.
	tmpStep := filepath.Join(t.TempDir(), "aircraft.step")
	var stepExp ext.Exporter
	for _, ex := range host.Ext.Exporters() {
		if ex.ID() == "aperture.exporter.step" {
			stepExp = ex
			break
		}
	}
	if stepExp == nil {
		t.Fatalf("aperture.exporter.step not registered")
	}
	if err := stepExp.Export(ctx, tmpStep); err != nil {
		t.Fatalf("STEP Export: %v", err)
	}
	info, err := os.Stat(tmpStep)
	if err != nil || info.Size() < 100 {
		t.Fatalf("expected non-empty STEP output, err=%v size=%v", err, info)
	}

	// Exercise MenuExtension (shading toggle).
	for _, m := range host.Ext.Menus() {
		if m.ID() == "aperture.menu.toggle_shading" {
			if err := m.Execute(ctx); err != nil {
				t.Fatalf("menu Execute: %v", err)
			}
		}
	}
	if ctrl.ViewportShading != gpuvk.ShadingWireframe {
		t.Fatalf("expected ShadingWireframe after toggle, got %v", ctrl.ViewportShading)
	}

	// Verify headless frame render through gongjang-core Host.
	plugin.SetViewportShading(gpuvk.ShadingPBRWithEdges)
	img, err := gjapp.RenderHeadlessFrame(plugin, 640, 360, true)
	if err != nil {
		t.Fatalf("RenderHeadlessFrame: %v", err)
	}
	if img.Bounds().Dx() != 640 || img.Bounds().Dy() != 360 {
		t.Fatalf("unexpected rendered frame size: %v", img.Bounds())
	}

	sb := plugin.StatusBar()
	if sb.ProjectLabel == "" || sb.StatusBadge == "" {
		t.Fatalf("expected populated StatusBarSnapshot, got %+v", sb)
	}

	// Verify NewHost rejects mismatched CoreAPIVersion.
	badHost, err := gjapp.NewHost(&mismatchedVersionPlugin{AperturePlugin: plugin}, gjapp.LaunchOptions{})
	if badHost != nil {
		badHost.Close()
		t.Fatalf("expected nil host on API version mismatch")
	}
	if !errors.Is(err, ext.ErrIncompatibleAPIVersion) {
		t.Fatalf("expected ErrIncompatibleAPIVersion, got %v", err)
	}
}
