package panels

import (
	"fmt"
	"strings"

	"gioui.org/layout"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	corepalette "github.com/NullPunktsystems/Gongjang-core/pkg/ui/palette"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/schema"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

// PaletteAction represents one searchable command or part jump in the Ctrl+K Command Palette.
type PaletteAction struct {
	ID       string
	Category string
	Title    string
	Shortcut string
	Keywords string
	Run      func()
}

// CommandPalette renders Aperture's Universal Ctrl+K Command Palette overlay
// by delegating modal layout, keyboard navigation, fuzzy matching, and MRU
// ranking to Gongjang-core/pkg/ui/palette.CommandPalette.
type CommandPalette struct {
	ctrl     *app.Controller
	dispatch func(cmdID string)
	core     *corepalette.CommandPalette
}

// NewCommandPalette creates a retained-state Ctrl+K Command Palette bound to ctrl and dispatch.
func NewCommandPalette(ctrl *app.Controller, dispatch func(cmdID string)) *CommandPalette {
	p := corepalette.New()
	p.Placeholder = "Search commands, presets, workspaces, materials, and parts..."
	return &CommandPalette{
		ctrl:     ctrl,
		dispatch: dispatch,
		core:     p,
	}
}

// Open opens the palette, resets selection, and requests focus on the search input.
func (cp *CommandPalette) Open() {
	cp.core.Open()
	if cp.ctrl != nil {
		cp.ctrl.SetCmdPaletteOpen(true)
	}
}

// Close closes the palette and releases text input focus.
func (cp *CommandPalette) Close() {
	cp.core.Close()
	if cp.ctrl != nil {
		cp.ctrl.SetCmdPaletteOpen(false)
	}
}

// SetQuery sets the search filter programmatically (for tests and visual snapshots).
func (cp *CommandPalette) SetQuery(q string) {
	cp.core.SetQuery(q)
}

// ActionCount returns the total number of live actions currently registered in the palette.
func (cp *CommandPalette) ActionCount() int {
	return len(cp.buildCatalog())
}

// FilteredActions returns the fuzzy-matched actions for the current query.
func (cp *CommandPalette) FilteredActions() []PaletteAction {
	catalog := cp.buildCatalog()
	items := cp.toCoreItems(catalog)
	matched := cp.core.Filter(items, cp.core.Query())
	out := make([]PaletteAction, len(matched))
	for i, it := range matched {
		out[i] = PaletteAction{
			ID:       it.ID,
			Category: it.Category,
			Title:    it.Title,
			Shortcut: it.Shortcut,
			Keywords: strings.Join(it.Keywords, " "),
			Run:      it.Execute,
		}
	}
	return out
}

// Layout draws the Ctrl+K command palette overlay when open, returning empty dimensions when closed.
func (cp *CommandPalette) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	if cp.ctrl == nil || !cp.ctrl.IsCmdPaletteOpen() {
		if cp.core.IsOpen() {
			cp.core.Close()
		}
		return layout.Dimensions{}
	}
	if !cp.core.IsOpen() {
		cp.core.Open()
	}
	items := cp.toCoreItems(cp.buildCatalog())
	dims := cp.core.Layout(gtx, th, items)
	if !cp.core.IsOpen() {
		cp.ctrl.SetCmdPaletteOpen(false)
	}
	return dims
}

func (cp *CommandPalette) toCoreItems(catalog []PaletteAction) []corepalette.CommandItem {
	out := make([]corepalette.CommandItem, len(catalog))
	for i, act := range catalog {
		runFn := act.Run
		out[i] = corepalette.CommandItem{
			ID:       act.ID,
			Category: act.Category,
			Title:    act.Title,
			Shortcut: act.Shortcut,
			Keywords: strings.Fields(act.Keywords),
			Execute: func() {
				if cp.ctrl != nil {
					cp.ctrl.SetCmdPaletteOpen(false)
				}
				if runFn != nil {
					runFn()
				}
			},
		}
	}
	return out
}

func (cp *CommandPalette) runCmd(id string) func() {
	return func() {
		if cp.ctrl != nil && cp.ctrl.Runtime != nil && cp.ctrl.Runtime.Commands != nil {
			if cp.ctrl.Runtime.Commands.Dispatch(id) {
				return
			}
		}
		if cp.dispatch != nil {
			cp.dispatch(id)
		}
	}
}

func (cp *CommandPalette) buildCatalog() []PaletteAction {
	c := cp.ctrl
	var dynamicDefs []schema.CommandDef
	dynamicRun := make(map[string]func())

	if c != nil && c.Store != nil {
		m := c.Store.Snapshot()
		for i, f := range m.Geometry.Fuselages {
			compID := uint32(i + 1)
			name := friendlyAirframeName(f.Name, f.Role, "Fuselage Loft")
			id := fmt.Sprintf("part_fus_%d", i)
			dynamicDefs = append(dynamicDefs, schema.CommandDef{
				ID:       id,
				Category: "PART",
				Title:    "Focus Part: " + name,
				Keywords: []string{"fuselage", "airframe", "focus", f.ID},
			})
			dynamicRun[id] = func() { c.FocusFeature(compID, "", name) }
		}
		for i, w := range m.Geometry.Wings {
			compID := uint32(len(m.Geometry.Fuselages) + i + 1)
			name := friendlyAirframeName(w.Name, w.Role, "Wing Surface")
			id := fmt.Sprintf("part_wing_%d", i)
			dynamicDefs = append(dynamicDefs, schema.CommandDef{
				ID:       id,
				Category: "PART",
				Title:    "Focus Part: " + name,
				Keywords: []string{"wing", "airframe", "focus", w.ID, w.Role},
			})
			dynamicRun[id] = func() { c.FocusFeature(compID, "", name) }
		}
		if c.LiveHardware != nil {
			for _, it := range c.LiveHardware.Items {
				hwID := it.ID
				hwName := it.Name
				id := "part_hw_" + hwID
				dynamicDefs = append(dynamicDefs, schema.CommandDef{
					ID:       id,
					Category: "HARDWARE",
					Title:    "Focus Hardware: " + hwName,
					Keywords: []string{"hardware", "part", "focus", string(it.Category), hwID},
				})
				dynamicRun[id] = func() { c.FocusFeature(0, hwID, hwName) }
			}
		}
		dynamicDefs = append(dynamicDefs, schema.CommandDef{
			ID:       "plugins_manage",
			Category: "PLUGINS",
			Title:    "Plugins: Manage User Plugins",
			Keywords: []string{"plugin", "plugins", "extensions", "script", "scaffold"},
		})
		dynamicRun["plugins_manage"] = func() {
			_ = c.PluginManager().Reload()
			c.LogConsole("PLUGINS", "Opened User Plugins Manager (%d discovered)", len(c.PluginManager().List()))
			c.MarkDirty(app.DirtyLayout)
		}
	}

	var defs []schema.CommandDef
	if c != nil && c.Runtime != nil {
		defs = c.Runtime.BuildPaletteItems(dynamicDefs...)
	} else {
		defs = dynamicDefs
	}

	actions := make([]PaletteAction, 0, len(defs))
	for _, d := range defs {
		runFn := dynamicRun[d.ID]
		if runFn == nil {
			runFn = cp.runCmd(d.ID)
		}
		actions = append(actions, PaletteAction{
			ID:       d.ID,
			Category: d.Category,
			Title:    d.Title,
			Shortcut: d.Shortcut,
			Keywords: strings.Join(d.Keywords, " "),
			Run:      runFn,
		})
	}
	return actions
}
