package app

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/appbase"
	"github.com/NullPunktsystems/Gongjang-core/pkg/userplugin"
)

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

// ModelJSON returns the current AircraftModel serialized as JSON for read-only
// user plugin inspection and command/rule hooks.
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
	return raw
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
