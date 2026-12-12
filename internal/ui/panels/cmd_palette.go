package panels

import (
	"fmt"
	"image"
	"image/color"
	"sort"
	"strings"

	"gioui.org/font"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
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
// with instant fuzzy filtering across 45+ live engineering actions and active airframe parts.
type CommandPalette struct {
	ctrl       *app.Controller
	dispatch   func(cmdID string)
	searchEd   widget.Editor
	list       widget.List
	backdrop   widget.Clickable
	rowClicks  map[string]*widget.Clickable
	selected   int
	lastQuery  string
	justOpened bool
}

// NewCommandPalette creates a retained-state Ctrl+K Command Palette bound to ctrl and dispatch.
func NewCommandPalette(ctrl *app.Controller, dispatch func(cmdID string)) *CommandPalette {
	cp := &CommandPalette{
		ctrl:      ctrl,
		dispatch:  dispatch,
		rowClicks: make(map[string]*widget.Clickable),
	}
	cp.searchEd.SingleLine = true
	cp.searchEd.Submit = true
	return cp
}

// Open opens the palette, resets selection, and requests focus on the search input.
func (cp *CommandPalette) Open() {
	cp.selected = 0
	cp.justOpened = true
	if cp.ctrl != nil {
		cp.ctrl.SetCmdPaletteOpen(true)
	}
}

// Close closes the palette and releases text input focus.
func (cp *CommandPalette) Close() {
	cp.justOpened = false
	if cp.ctrl != nil {
		cp.ctrl.SetCmdPaletteOpen(false)
	}
}

// SetQuery sets the search filter programmatically (for tests and visual snapshots).
func (cp *CommandPalette) SetQuery(q string) {
	cp.searchEd.SetText(q)
	cp.lastQuery = q
	cp.selected = 0
}

// ActionCount returns the total number of live actions currently registered in the palette.
func (cp *CommandPalette) ActionCount() int {
	return len(cp.buildCatalog())
}

// FilteredActions returns the fuzzy-matched actions for the current query.
func (cp *CommandPalette) FilteredActions() []PaletteAction {
	return filterPaletteActions(cp.buildCatalog(), cp.searchEd.Text())
}

func (cp *CommandPalette) clickFor(id string) *widget.Clickable {
	if c, ok := cp.rowClicks[id]; ok {
		return c
	}
	c := new(widget.Clickable)
	cp.rowClicks[id] = c
	return c
}

// Layout draws the Ctrl+K command palette overlay when open, returning empty dimensions when closed.
func (cp *CommandPalette) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	if cp.ctrl == nil || !cp.ctrl.IsCmdPaletteOpen() {
		return layout.Dimensions{}
	}
	cp.list.Axis = layout.Vertical

	if cp.justOpened {
		cp.justOpened = false
		gtx.Execute(key.FocusCmd{Tag: &cp.searchEd})
	}

	items := cp.FilteredActions()
	if cp.searchEd.Text() != cp.lastQuery {
		cp.lastQuery = cp.searchEd.Text()
		cp.selected = 0
	}
	if cp.selected >= len(items) {
		cp.selected = max(0, len(items)-1)
	}

	// Keyboard navigation: Up, Down, Enter, Escape.
	for {
		ev, ok := gtx.Event(
			key.Filter{Name: key.NameEscape},
			key.Filter{Name: key.NameUpArrow},
			key.Filter{Name: key.NameDownArrow},
			key.Filter{Name: key.NameReturn},
			key.Filter{Name: key.NameEnter},
		)
		if !ok {
			break
		}
		if ke, ok := ev.(key.Event); ok && ke.State == key.Press {
			switch ke.Name {
			case key.NameEscape:
				cp.Close()
				return layout.Dimensions{}
			case key.NameUpArrow:
				if cp.selected > 0 {
					cp.selected--
				}
			case key.NameDownArrow:
				if cp.selected+1 < len(items) {
					cp.selected++
				}
			case key.NameReturn, key.NameEnter:
				if cp.selected >= 0 && cp.selected < len(items) {
					act := items[cp.selected]
					cp.Close()
					if act.Run != nil {
						act.Run()
					}
					return layout.Dimensions{}
				}
			}
		}
	}

	// Drain submit events from the search editor.
	for {
		ev, ok := cp.searchEd.Update(gtx)
		if !ok {
			break
		}
		if _, isSubmit := ev.(widget.SubmitEvent); isSubmit {
			if cp.selected >= 0 && cp.selected < len(items) {
				act := items[cp.selected]
				cp.Close()
				if act.Run != nil {
					act.Run()
				}
				return layout.Dimensions{}
			}
		}
	}

	for cp.backdrop.Clicked(gtx) {
		cp.Close()
		return layout.Dimensions{}
	}

	return layout.Stack{Alignment: layout.N}.Layout(gtx,
		layout.Expanded(func(gtx layout.Context) layout.Dimensions {
			paint.FillShape(gtx.Ops, color.NRGBA{R: 0, G: 0, B: 0, A: 132}, clip.Rect{Max: gtx.Constraints.Max}.Op())
			return cp.backdrop.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Dimensions{Size: gtx.Constraints.Max}
			})
		}),
		layout.Stacked(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: unit.Dp(48)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				modalW := min(gtx.Constraints.Max.X-gtx.Dp(unit.Dp(32)), gtx.Dp(unit.Dp(580)))
				maxH := min(gtx.Constraints.Max.Y-gtx.Dp(unit.Dp(96)), gtx.Dp(unit.Dp(440)))
				mgtx := gtx
				mgtx.Constraints.Min = image.Pt(modalW, 0)
				mgtx.Constraints.Max = image.Pt(modalW, maxH)

				return layout.Stack{}.Layout(mgtx,
					layout.Expanded(func(gtx layout.Context) layout.Dimensions {
						rect := image.Rect(0, 0, gtx.Constraints.Min.X, gtx.Constraints.Min.Y)
						rr := clip.UniformRRect(rect, gtx.Dp(unit.Dp(2)))
						paint.FillShape(gtx.Ops, th.Pal.BgPanel, rr.Op(gtx.Ops))
						paint.FillShape(gtx.Ops, th.Pal.BorderStrong, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())
						return layout.Dimensions{Size: gtx.Constraints.Min}
					}),
					layout.Stacked(func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return cp.layoutInputHeader(gtx, th, len(items))
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								listH := min(maxH-gtx.Dp(unit.Dp(68)), gtx.Dp(unit.Dp(330)))
								if listH < gtx.Dp(unit.Dp(90)) {
									listH = gtx.Dp(unit.Dp(90))
								}
								lgtx := gtx
								lgtx.Constraints = layout.Exact(image.Pt(gtx.Constraints.Max.X, listH))
								cl := clip.Rect{Max: image.Pt(gtx.Constraints.Max.X, listH)}.Push(gtx.Ops)
								defer cl.Pop()
								if len(items) == 0 {
									return layout.Inset{Top: unit.Dp(16), Bottom: unit.Dp(16), Left: unit.Dp(12), Right: unit.Dp(12)}.Layout(lgtx, func(gtx layout.Context) layout.Dimensions {
										lbl := material.Body2(th.Mat, "No matching commands or airframe parts.")
										lbl.TextSize = unit.Sp(12)
										lbl.Color = th.Pal.TextMuted
										return lbl.Layout(gtx)
									})
								}
								return cp.list.Layout(lgtx, len(items), func(gtx layout.Context, idx int) layout.Dimensions {
									return cp.layoutActionRow(gtx, th, items[idx], idx == cp.selected)
								})
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return cp.layoutFooter(gtx, th, len(items))
							}),
						)
					}),
				)
			})
		}),
	)
}

func (cp *CommandPalette) layoutInputHeader(gtx layout.Context, th *theme.Theme, count int) layout.Dimensions {
	h := gtx.Dp(unit.Dp(40))
	w := gtx.Constraints.Max.X
	paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect{Max: image.Pt(w, h)}.Op())
	paint.FillShape(gtx.Ops, th.Pal.AccentPrimary, clip.Rect{Min: image.Pt(0, h-1), Max: image.Pt(w, h)}.Op())

	return components.HRow(gtx, h, unit.Dp(10),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(th.Mat, ">")
				lbl.TextSize = unit.Sp(13)
				lbl.Font.Typeface = font.Typeface("monospace")
				lbl.Font.Weight = font.Bold
				lbl.Color = th.Pal.AccentPrimary
				return components.CenteredLabel(gtx, h, layout.W, lbl)
			})
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			ed := material.Editor(th.Mat, &cp.searchEd, "Search commands, presets, workspaces, materials, and parts...")
			ed.TextSize = unit.Sp(13)
			ed.Color = th.Pal.TextPrimary
			ed.HintColor = th.Pal.TextMuted
			return ed.Layout(gtx)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			lbl := material.Body2(th.Mat, fmt.Sprintf("%d", count))
			lbl.TextSize = unit.Sp(12)
			lbl.Font.Typeface = font.Typeface("monospace")
			lbl.Color = th.Pal.TextMuted
			return components.CenteredLabel(gtx, h, layout.E, lbl)
		}),
	)
}

func (cp *CommandPalette) layoutActionRow(gtx layout.Context, th *theme.Theme, act PaletteAction, selected bool) layout.Dimensions {
	clk := cp.clickFor(act.ID)
	item := components.CommandItem{
		ID:       act.ID,
		Category: act.Category,
		Title:    act.Title,
		Shortcut: act.Shortcut,
	}
	return components.CommandPaletteRow(gtx, th, item, selected, clk, func() {
		cp.Close()
		if act.Run != nil {
			act.Run()
		}
	})
}

func (cp *CommandPalette) layoutFooter(gtx layout.Context, th *theme.Theme, count int) layout.Dimensions {
	h := gtx.Dp(unit.Dp(26))
	w := gtx.Constraints.Max.X
	paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect{Max: image.Pt(w, h)}.Op())
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Max: image.Pt(w, 1)}.Op())
	return components.HRow(gtx, h, unit.Dp(10),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			lbl := material.Body2(th.Mat, "Up/Down: Navigate  |  Enter: Execute  |  Esc: Close")
			lbl.TextSize = unit.Sp(12)
			lbl.Color = th.Pal.TextMuted
			lbl.MaxLines = 1
			return components.CenteredLabel(gtx, h, layout.W, lbl)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			lbl := material.Body2(th.Mat, fmt.Sprintf("%d actions", count))
			lbl.TextSize = unit.Sp(12)
			lbl.Font.Typeface = font.Typeface("monospace")
			lbl.Color = th.Pal.TextSecondary
			return components.CenteredLabel(gtx, h, layout.E, lbl)
		}),
	)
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

	// Append live airframe & hardware part focus actions dynamically.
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

type scoredAction struct {
	action PaletteAction
	score  int
	order  int
}

func filterPaletteActions(all []PaletteAction, query string) []PaletteAction {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return all
	}
	var scored []scoredAction
	for i, act := range all {
		hay := strings.ToLower(act.Category + " " + act.Title + " " + act.Keywords)
		sc := fuzzyMatchScore(hay, strings.ToLower(act.Title), q)
		if sc > 0 {
			scored = append(scored, scoredAction{action: act, score: sc, order: i})
		}
	}
	sort.Slice(scored, func(i, j int) bool {
		if scored[i].score != scored[j].score {
			return scored[i].score > scored[j].score
		}
		return scored[i].order < scored[j].order
	})
	out := make([]PaletteAction, len(scored))
	for i, s := range scored {
		out[i] = s.action
	}
	return out
}

func fuzzyMatchScore(haystack, title, query string) int {
	if strings.HasPrefix(title, query) {
		return 1000
	}
	if strings.Contains(title, query) {
		return 700
	}
	if strings.Contains(haystack, query) {
		return 500
	}
	// Multi-token AND match.
	tokens := strings.Fields(query)
	if len(tokens) > 1 {
		allHit := true
		for _, tok := range tokens {
			if !strings.Contains(haystack, tok) {
				allHit = false
				break
			}
		}
		if allHit {
			return 400
		}
	}
	// Subsequence fuzzy match on title + category.
	qi := 0
	qRunes := []rune(query)
	for _, r := range haystack {
		if r == qRunes[qi] {
			qi++
			if qi == len(qRunes) {
				return 200
			}
		}
	}
	return 0
}
