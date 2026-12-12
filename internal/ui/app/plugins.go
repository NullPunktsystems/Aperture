package app

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/mcp"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/appbase"
	"github.com/NullPunktsystems/Gongjang-core/pkg/userplugin"
)

// RegisterDefaultBuiltins delegates to pkg/mcp.RegisterDefaultBuiltins so
// Aperture GUI, CLI, and MCP share one canonical built-in module registry.
func RegisterDefaultBuiltins(mgr *userplugin.Manager) {
	mcp.RegisterDefaultBuiltins(mgr)
}

// PluginManager returns Aperture's user plugin Manager (AppID "aperture"),
// lazily discovering plugins from ~/.config/nullpunkt/plugins and <workspace>/.nullpunkt/plugins.
func (c *Controller) PluginManager() *userplugin.Manager {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	if c.pluginMgr != nil {
		mgr := c.pluginMgr
		c.mu.Unlock()
		return mgr
	}
	wsDir := ""
	if strings.TrimSpace(c.ProjectPath) != "" {
		wsDir = filepath.Dir(c.ProjectPath)
	}
	mgr := userplugin.NewManager(userplugin.ManagerConfig{
		AppID: "aperture",
		Roots: userplugin.DefaultPluginRoots(wsDir),
	})
	RegisterDefaultBuiltins(mgr)
	mgr.SetOnChange(func(_ string, _ bool) {
		c.MarkDirty(DirtyLayout)
		if c.onInvalidate != nil {
			c.onInvalidate()
		}
	})
	c.pluginMgr = mgr
	c.mu.Unlock()
	_ = mgr.Discover()
	return mgr
}

// SetPluginManager injects a configured userplugin.Manager (e.g. for tests or custom roots).
func (c *Controller) SetPluginManager(mgr *userplugin.Manager) {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.pluginMgr = mgr
	c.mu.Unlock()
	c.MarkDirty(DirtyLayout)
}

// PluginScaffoldDir returns the default directory where 1-click scaffolded Aperture
// user plugins are created.
func (c *Controller) PluginScaffoldDir() string {
	wsDir := ""
	if c != nil && strings.TrimSpace(c.ProjectPath) != "" {
		wsDir = filepath.Dir(c.ProjectPath)
	}
	roots := userplugin.DefaultPluginRoots(wsDir)
	if len(roots) > 0 {
		return roots[len(roots)-1]
	}
	return filepath.Join(".", ".nullpunkt", "plugins")
}

// ModelJSON returns the current AircraftModel serialized as JSON enriched with
// top-level computed aircraft telemetry (static_margin_pct, mtow_kg, wingspan_m,
// wing_area_m2, part_count) for user plugin scripts and lifecycle hooks.
func (c *Controller) ModelJSON() json.RawMessage {
	if c == nil || c.Store == nil {
		return json.RawMessage(`{}`)
	}
	snap := c.Store.Snapshot()
	if snap == nil {
		return json.RawMessage(`{}`)
	}
	raw, err := json.Marshal(snap)
	if err != nil {
		return json.RawMessage(`{}`)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil || doc == nil {
		return raw
	}
	c.mu.RLock()
	smPct := 0.0
	if c.LiveAero.CLAlpha > 1e-6 {
		smPct = (-c.LiveAero.CmAlpha / c.LiveAero.CLAlpha) * 100.0
	}
	mtowKg := c.LiveMass.MassKg
	if mtowKg <= 0 {
		mtowKg = c.LiveHWMass.TotalMassKg
	}
	hwCount := 0
	if c.LiveHardware != nil {
		hwCount = len(c.LiveHardware.Items)
	}
	c.mu.RUnlock()

	doc["static_margin_pct"] = smPct
	doc["mtow_kg"] = mtowKg
	doc["wingspan_m"] = snap.Ref.BRef
	doc["wing_area_m2"] = snap.Ref.SRef
	doc["part_count"] = len(snap.Geometry.Fuselages) + len(snap.Geometry.Wings) + hwCount
	enriched, err := json.Marshal(doc)
	if err != nil {
		return raw
	}
	return enriched
}

// RunPluginCommand executes cmdID on pluginID against the live AircraftModel snapshot,
// reporting status to Aperture's console log and toast queue.
func (c *Controller) RunPluginCommand(ctx context.Context, pluginID, cmdID string, args map[string]any) (*userplugin.HookResult, error) {
	mgr := c.PluginManager()
	if mgr == nil {
		return nil, fmt.Errorf("aperture: plugin manager unavailable")
	}
	res, err := mgr.RunCommand(ctx, pluginID, cmdID, c.ModelJSON(), args)
	if err != nil {
		c.PushToast(appbase.ToastError, fmt.Sprintf("Plugin %s failed: %v", pluginID, err), 4*time.Second)
		return nil, err
	}
	c.LogConsole("PLUGINS", "Ran %s/%s (logs=%d, findings=%d)", pluginID, cmdID, len(res.Logs), len(res.Findings))
	c.PushToast(appbase.ToastSuccess, fmt.Sprintf("Plugin %s/%s completed", pluginID, cmdID), 3*time.Second)
	return res, nil
}

// DispatchPluginHook dispatches a lifecycle event (on_save, on_export, on_solve, etc.)
// to all enabled Aperture plugins subscribing to event, with fault isolation.
func (c *Controller) DispatchPluginHook(ctx context.Context, event userplugin.HookEvent, extra map[string]any) ([]userplugin.HookResult, error) {
	if c == nil {
		return nil, nil
	}
	c.mu.RLock()
	mgr := c.pluginMgr
	c.mu.RUnlock()
	if mgr == nil {
		return nil, nil
	}
	payload := c.ModelJSON()
	if len(extra) > 0 {
		var merged map[string]any
		if err := json.Unmarshal(payload, &merged); err != nil || merged == nil {
			merged = make(map[string]any, len(extra))
		}
		for k, v := range extra {
			merged[k] = v
		}
		if raw, err := json.Marshal(merged); err == nil {
			payload = raw
		}
	}
	results, err := mgr.DispatchHook(ctx, event, payload)
	if len(results) > 0 {
		c.LogConsole("PLUGINS", "Dispatched %s hook -> %d result(s)", event, len(results))
	}
	return results, err
}

// NotifyPluginExport dispatches the on_export lifecycle hook after an export completes.
func (c *Controller) NotifyPluginExport(ctx context.Context, format, outPath string) ([]userplugin.HookResult, error) {
	return c.DispatchPluginHook(ctx, userplugin.EventOnExport, map[string]any{
		"export_format": format,
		"export_path":   outPath,
	})
}
