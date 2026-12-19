package panels

import (
	"time"

	"github.com/NullPunktsystems/santokki/layout"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/appbase"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	coreplugins "github.com/NullPunktsystems/Gongjang-core/pkg/ui/plugins"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"github.com/NullPunktsystems/Gongjang-core/pkg/userplugin"
)

// UserPluginsPanel wraps Gongjang-core's shared Industrial CAD Plugins Manager
// dock.Panel bound to Aperture's Controller.PluginManager().
type UserPluginsPanel struct {
	ctrl    *app.Controller
	lastMgr *userplugin.Manager
	core    *coreplugins.Panel
}

// NewUserPluginsPanel constructs Aperture's User Plugins Manager dock panel.
func NewUserPluginsPanel(ctrl *app.Controller) *UserPluginsPanel {
	p := &UserPluginsPanel{ctrl: ctrl}
	p.syncManager()
	return p
}

func (p *UserPluginsPanel) syncManager() {
	if p.ctrl == nil {
		return
	}
	mgr := p.ctrl.PluginManager()
	if p.core != nil && p.lastMgr == mgr {
		return
	}
	p.lastMgr = mgr
	p.core = coreplugins.NewPanel(mgr, p.ctrl.PluginScaffoldDir(), func(msg string) {
		p.ctrl.LogConsole("PLUGINS", "%s", msg)
		p.ctrl.PushToast(appbase.ToastInfo, msg, 3*time.Second)
	})
	p.core.SetModelJSONProvider(p.ctrl.ModelJSON)
}

// ID implements dock.Panel.
func (p *UserPluginsPanel) ID() dock.PanelID { return "user_plugins" }

// Title implements dock.Panel.
func (p *UserPluginsPanel) Title() string { return "User Plugins" }

// Core returns the underlying Gongjang-core Plugins Manager panel.
func (p *UserPluginsPanel) Core() *coreplugins.Panel {
	p.syncManager()
	return p.core
}

// Layout delegates rendering to Gongjang-core/pkg/ui/plugins.Panel.
func (p *UserPluginsPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	p.syncManager()
	if p.core == nil {
		return layout.Dimensions{}
	}
	return p.core.Layout(gtx, th)
}
