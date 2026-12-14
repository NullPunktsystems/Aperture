package app

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/NullPunktsystems/Aperture/internal/ui/manifest"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/cad"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	geomio "github.com/NullPunktsystems/Aperture/pkg/geom/io"
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/appkit"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/vector"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/schema"
)

func (c *Controller) initDefaultRuntime() {
	m, err := manifest.LoadDefault()
	if err != nil {
		m = &schema.AppManifest{
			AppID:                "aperture",
			DisplayName:          "Nullpunkt Aperture",
			DefaultWorkspaceMode: appkit.WorkspaceModeStandard,
		}
	}
	c.Runtime = appkit.NewRuntime(m)
}

// ConfigureRuntime replaces the Controller's appkit.Runtime with one backed by
// the given AppManifest, preserving any previously registered CommandBus
// handlers, active tab, workspace mode, and selected export format.
func (c *Controller) ConfigureRuntime(m *schema.AppManifest) {
	if c == nil {
		return
	}
	if m == nil {
		var err error
		m, err = manifest.LoadDefault()
		if err != nil {
			m = &schema.AppManifest{
				AppID:                "aperture",
				DisplayName:          "Nullpunkt Aperture",
				DefaultWorkspaceMode: appkit.WorkspaceModeStandard,
			}
		}
	}

	c.mu.Lock()
	old := c.Runtime
	var oldCmds *appkit.CommandBus
	var oldTab, oldMode, oldExport string
	if old != nil {
		oldCmds = old.Commands
		oldTab = old.ActiveTabID
		oldMode = old.WorkspaceMode
		oldExport = old.SelectedExportID
	}

	opts := make([]appkit.RuntimeOption, 0, 1)
	if oldMode == appkit.WorkspaceModeStandard || oldMode == appkit.WorkspaceModeExpert {
		opts = append(opts, appkit.WithWorkspaceMode(oldMode))
	}

	rt := appkit.NewRuntime(m, opts...)
	if oldCmds != nil {
		rt.Commands = oldCmds
	}
	if oldTab != "" {
		rt.SetActiveTab(oldTab)
	}
	if oldExport != "" {
		rt.SelectedExportID = oldExport
	}
	c.Runtime = rt
	c.mu.Unlock()

	if old != nil {
		_ = old.Close()
	}
}

// SetActiveWorkspaceTab updates appkit.Runtime's active workspace tab ID,
// normalizing legacy aliases ("fly" -> "flight", "blueprint" -> "blueprints").
func (c *Controller) SetActiveWorkspaceTab(tabID string) {
	if c == nil || c.Runtime == nil {
		return
	}
	switch strings.ToLower(strings.TrimSpace(tabID)) {
	case "fly":
		tabID = "flight"
	case "blueprint":
		tabID = "blueprints"
	}
	c.Runtime.SetActiveTab(tabID)
}

// ActiveTabChrome returns the resolved context-aware chrome visibility for the
// active workspace tab from appkit.Runtime.
func (c *Controller) ActiveTabChrome() appkit.TabChrome {
	if c == nil || c.Runtime == nil {
		return appkit.TabChrome{
			IsCanvas:          true,
			ShowToolRail:      true,
			ShowSplitSwitcher: true,
			ShowInspector:     true,
		}
	}
	return c.Runtime.ChromeForActiveTab()
}

// ExportFormatToTemp exports the active aircraft in the requested manifest
// export format ("tdp_zip", "pdf", "step", "iges", "gltf", "3mf", "stl") to a
// deterministic temp file and records the exported path in LiveBlueprint.
func (c *Controller) ExportFormatToTemp(formatID string) (string, error) {
	if c == nil || c.Store == nil {
		return "", fmt.Errorf("controller not initialized")
	}
	id := strings.ToLower(strings.TrimSpace(formatID))
	if id == "" || id == "tdp_zip" {
		return c.ExportTDPToTemp()
	}

	m := c.Store.Snapshot()
	if m == nil {
		return "", fmt.Errorf("no active aircraft model")
	}
	baseID := strings.TrimSpace(m.Meta.ID)
	if baseID == "" {
		baseID = "aperture_aircraft"
	}

	var data []byte
	var ext string
	var err error

	switch id {
	case "pdf":
		if err := evalgate.CheckFeature(evalgate.FeatureCADExport); err != nil {
			return "", err
		}
		c.mu.RLock()
		var firstSheet *vector.SheetDocument
		if len(c.LiveBlueprint.Sheets) > 0 {
			firstSheet = c.LiveBlueprint.Sheets[0]
		}
		c.mu.RUnlock()
		if firstSheet == nil {
			return "", fmt.Errorf("no blueprint sheet generated yet")
		}
		data, err = vector.ExportPDFA(firstSheet)
		ext = ".pdf"
	case "dxf":
		if err := evalgate.CheckSTEPOrDXFExport(m); err != nil {
			return "", err
		}
		c.mu.RLock()
		var firstSheet *vector.SheetDocument
		if len(c.LiveBlueprint.Sheets) > 0 {
			firstSheet = c.LiveBlueprint.Sheets[0]
		}
		c.mu.RUnlock()
		if firstSheet == nil {
			return "", fmt.Errorf("no blueprint sheet generated yet")
		}
		data, err = vector.ExportDXF(firstSheet)
		ext = ".dxf"
	case "step":
		if err := evalgate.CheckSTEPOrDXFExport(m); err != nil {
			return "", err
		}
		data, err = cad.ExportSTEPAP242(m, cad.STEPPMIOptions{})
		ext = ".step"
	case "iges":
		if err := evalgate.CheckFeature(evalgate.FeatureCADExport); err != nil {
			return "", err
		}
		data, err = cad.ExportIGES(m)
		ext = ".igs"
	case "stl":
		if err := evalgate.CheckFeature(evalgate.FeatureCADExport); err != nil {
			return "", err
		}
		data, err = cad.ExportWindTunnelSTL(m, cad.WindTunnelModelOptions{})
		ext = ".stl"
	case "3mf":
		if err := evalgate.CheckFeature(evalgate.FeatureCADExport); err != nil {
			return "", err
		}
		data, err = cad.ExportWindTunnel3MF(m, cad.WindTunnelModelOptions{})
		ext = ".3mf"
	case "gltf":
		if err := evalgate.CheckFeature(evalgate.FeatureCADExport); err != nil {
			return "", err
		}
		pm := buildCombinedExportMesh(m)
		var buf bytes.Buffer
		err = geomio.WriteGLTF2(&buf, pm, baseID)
		data = buf.Bytes()
		ext = ".gltf"
	default:
		return "", fmt.Errorf("unsupported export format %q", formatID)
	}
	if err != nil {
		return "", err
	}

	outPath := filepath.Join(os.TempDir(), fmt.Sprintf("%s_export%s", baseID, ext))
	if err := os.WriteFile(outPath, data, 0o644); err != nil {
		return "", err
	}
	c.mu.Lock()
	c.LiveBlueprint.LastExported = outPath
	c.mu.Unlock()
	c.LogConsole("EXPORT", "Exported %s to %s (%d KB)", strings.ToUpper(id), outPath, max(1, len(data)/1024))
	c.MarkDirty(DirtyLayout)
	return outPath, nil
}

func buildCombinedExportMesh(m *model.AircraftModel) *mesh.PanelMesh {
	out := &mesh.PanelMesh{}
	if m == nil {
		return out
	}
	appendMesh := func(src *mesh.PanelMesh) {
		if src == nil || len(src.Vertices) == 0 {
			return
		}
		base := uint32(len(out.Vertices))
		out.Vertices = append(out.Vertices, src.Vertices...)
		for _, f := range src.Faces {
			out.Faces = append(out.Faces, [4]uint32{f[0] + base, f[1] + base, f[2] + base, f[3] + base})
		}
		out.FaceIsTri = append(out.FaceIsTri, src.FaceIsTri...)
		out.Normals = append(out.Normals, src.Normals...)
		out.Areas = append(out.Areas, src.Areas...)
		out.ComponentID = append(out.ComponentID, src.ComponentID...)
		out.SurfaceID = append(out.SurfaceID, src.SurfaceID...)
	}
	for i, f := range m.Geometry.Fuselages {
		if ef, err := component.EvaluateFuselage(f, 24); err == nil && ef != nil && len(ef.Rings) >= 2 {
			rings := make([][]math3d.Vec3, len(ef.Rings))
			for r, ring := range ef.Rings {
				rings[r] = ring.Ring3D
			}
			appendMesh(mesh.BuildClosedLoftMesh(rings, uint32(i+1), 1))
		}
	}
	for i, w := range m.Geometry.Wings {
		if ew, err := component.EvaluateWing(w, 25); err == nil && ew != nil {
			for _, wm := range mesh.BuildFullWingMeshes(ew, uint32(len(m.Geometry.Fuselages)+i+1), 1) {
				appendMesh(wm)
			}
		}
	}
	return out
}
