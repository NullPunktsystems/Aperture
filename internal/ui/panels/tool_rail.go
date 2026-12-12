package panels

import (
	"strings"

	"gioui.org/layout"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/schema"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

// ToolRail renders the flush edge-to-edge 36dp Left CAD Tool Rail via
// gongjang-core's shared components.SchemaToolRail driven by tool_rail.json
// and pkg/ui/icons.
type ToolRail struct {
	ctrl  *app.Controller
	state components.SchemaToolRailState
}

// NewToolRail creates a retained-state Left CAD Tool Rail bound to ctrl.
func NewToolRail(ctrl *app.Controller) *ToolRail {
	return &ToolRail{ctrl: ctrl}
}

// Layout draws the 36dp vertical CAD tool rail driven by manifest.ToolRail.
func (r *ToolRail) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	var defs []schema.ToolRailItemDef
	if r.ctrl != nil && r.ctrl.Runtime != nil && r.ctrl.Runtime.Manifest != nil {
		defs = r.ctrl.Runtime.Manifest.ToolRail
	}
	return components.SchemaToolRail(gtx, th, &r.state, defs, r.activeRailID(), r.triggerCommand)
}

func (r *ToolRail) activeRailID() string {
	if r.ctrl == nil {
		return "select"
	}
	if r.ctrl.IsCmdPaletteOpen() {
		return "search"
	}
	if r.ctrl.LiveFlyActive {
		return "fly"
	}
	if r.ctrl.SliceActive {
		return "section"
	}
	if exp, tab := r.ctrl.BottomDrawerState(); exp {
		switch tab {
		case app.DrawerTabProblems:
			return "checks"
		case app.DrawerTabGitComments:
			return "comment"
		}
	}
	active := r.ctrl.ActiveRailTool()
	switch active {
	case "bugs":
		return "checks"
	case "cmd":
		return "search"
	default:
		return active
	}
}

func (r *ToolRail) triggerCommand(commandID string) {
	if r.ctrl == nil {
		return
	}
	if r.ctrl.Runtime != nil && r.ctrl.Runtime.Commands != nil && r.ctrl.Runtime.Commands.Dispatch(commandID) {
		return
	}
	// Fallback when CommandBus handlers are not wired (e.g. isolated panel tests).
	switch commandID {
	case "cmd_palette":
		r.ctrl.SetRailTool("search")
	default:
		r.ctrl.SetRailTool(strings.TrimPrefix(commandID, "tool_"))
	}
}
