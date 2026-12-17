package panels

import (
	"fmt"
	"math"
	"strings"

	"gioui.org/layout"
	"gioui.org/widget"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/manifest"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/dfm"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/livery"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/materials"
	"github.com/NullPunktsystems/Gongjang-core/pkg/plm"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/ide"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"image"
)

func (p *IDEPropertyGridPanel) layoutMaterial(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	liv := p.ctrl.ActiveLivery
	activeID := ""
	decalCount := 0
	resolveMat := func(role string) string {
		if liv == nil {
			return "Default"
		}
		if id := liv.ComponentMaterials[role]; id != "" {
			if mat, ok := materials.Lookup(id); ok {
				return mat.Name
			}
			return id
		}
		return "Default"
	}
	if liv != nil {
		activeID = liv.ID
		decalCount = len(liv.Decals)
	}
	fusMat, wingMat, tailMat := resolveMat("fuselage"), resolveMat("main_wing"), resolveMat("vstab")

	var rows []func(gtx layout.Context) layout.Dimensions
	rows = append(rows, func(gtx layout.Context) layout.Dimensions {
		return components.PropCategoryHeader(gtx, th, nil, "Livery Schemes", true, nil)
	})
	for _, pr := range manifest.Liveries() {
		preset := pr
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			return components.TreeRow(gtx, th, p.click("liv_"+preset.ID), 0, false, false, activeID == preset.ID, "LIV", preset.Label, "", func() {
				p.ctrl.ApplyLiveryPreset(preset.ID)
			})
		})
	}
	rows = append(rows,
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, "Component Materials (Click to Cycle)", true, nil)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.TreeRow(gtx, th, p.click("mat_fus"), 0, false, false, false, "FUS", "Fuselage", shortComponentName(fusMat), func() { p.ctrl.CycleComponentMaterial("fuselage") })
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.TreeRow(gtx, th, p.click("mat_wng"), 0, false, false, false, "WNG", "Main Wing", shortComponentName(wingMat), func() { p.ctrl.CycleComponentMaterial("main_wing") })
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.TreeRow(gtx, th, p.click("mat_tail"), 0, false, false, false, "EMP", "Vertical Tail", shortComponentName(tailMat), func() { p.ctrl.CycleComponentMaterial("vstab") })
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, fmt.Sprintf("Markings (%d)", decalCount), true, nil)
		},
		func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6), Top: unit.Dp(4), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				btnStar := func(gtx layout.Context) layout.Dimensions {
					return components.ToolButton(gtx, th, p.click("dec_star"), "+Star", false, func() { p.ctrl.AddLiveryDecal(livery.DecalStarAndBarsLowVis) })
				}
				btnRnd := func(gtx layout.Context) layout.Dimensions {
					return components.ToolButton(gtx, th, p.click("dec_rnd"), "+Roundel", false, func() { p.ctrl.AddLiveryDecal(livery.DecalRoundelTactical) })
				}
				btnChv := func(gtx layout.Context) layout.Dimensions {
					return components.ToolButton(gtx, th, p.click("dec_chv"), "+Chevron", false, func() { p.ctrl.AddLiveryDecal(livery.DecalTailChevron) })
				}
				btnClr := func(gtx layout.Context) layout.Dimensions {
					return components.ToolButton(gtx, th, p.click("dec_clr"), "Clear", false, func() { p.ctrl.ClearLiveryDecals() })
				}
				if gtx.Constraints.Max.X < gtx.Dp(unit.Dp(320)) {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, btnStar)
								}),
								layout.Rigid(btnRnd),
							)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Inset{Top: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, btnChv)
									}),
									layout.Rigid(btnClr),
								)
							})
						}),
					)
				}
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, btnStar)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, btnRnd)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, btnChv)
					}),
					layout.Rigid(btnClr),
				)
			})
		},
	)
	return p.list.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions { return rows[i](gtx) })
}

func formatStaticMarginReadout(clAlpha, cmAlpha float64) string {
	if math.IsNaN(clAlpha) || math.IsInf(clAlpha, 0) || math.IsNaN(cmAlpha) || math.IsInf(cmAlpha, 0) || clAlpha <= 0.2 {
		return "N/A"
	}
	sm := -cmAlpha / clAlpha * 100.0
	if math.IsNaN(sm) || math.IsInf(sm, 0) {
		return "N/A"
	}
	return fmt.Sprintf("%.1f%% MAC", sm)
}

func formatPhysicsMassKg(kg float64) string {
	if math.IsNaN(kg) || math.IsInf(kg, 0) || kg <= 0 {
		return "0 g"
	}
	if kg < 1.0 {
		grams := kg * 1000.0
		if grams < 10.0 {
			return fmt.Sprintf("%.1f g", grams)
		}
		return fmt.Sprintf("%.0f g", grams)
	}
	if kg < 10.0 {
		return fmt.Sprintf("%.2f kg", kg)
	}
	if kg < 100.0 {
		return fmt.Sprintf("%.1f kg", kg)
	}
	return fmt.Sprintf("%.0f kg", kg)
}

func (p *IDEPropertyGridPanel) layoutPhysics(gtx layout.Context, th *theme.Theme, m *model.AircraftModel) layout.Dimensions {
	c, a, pr := p.ctrl, p.ctrl.LiveAero, p.ctrl.LiveProp
	smReadout := formatStaticMarginReadout(a.CLAlpha, a.CmAlpha)
	flutter, minMoS := "N/A", "N/A"
	if c.LiveStruct != nil {
		flutter = th.FormatSpeed(c.LiveStruct.Flutter.FlutterSpeedMS)
		minMoS = fmt.Sprintf("%.2f", c.LiveStruct.Sizing.MinOverallMoS)
	}
	rcsFront, bvrDelta := "N/A", "N/A"
	if v, ok := c.RadarFrontalDBSM(); ok {
		rcsFront = fmt.Sprintf("%.1f dBsm", v)
	}
	if d, ok := c.RadarBVRDeltaKm(); ok {
		bvrDelta = fmt.Sprintf("%+.1f km", d)
	}
	type kv struct {
		cat   bool
		label string
		val   string
	}
	propHdr, propRows := BuildPropulsionPhysicsKPIs(pr)
	items := []kv{
		{cat: true, label: "Aerodynamics (L0 / L2 VLM)"},
		{label: "Design Mach", val: fmt.Sprintf("M %.2f", a.Mach)},
		{label: "L/D Max", val: fmt.Sprintf("%.2f", a.LDMax)},
		{label: "CD0 Total", val: fmt.Sprintf("%.4f", a.CD0Total)},
		{label: "CD Wave", val: fmt.Sprintf("%.4f", a.CDWave)},
		{label: "CL_alpha", val: fmt.Sprintf("%.2f /rad", a.CLAlpha)},
		{label: "Static Margin", val: smReadout},
		{cat: true, label: propHdr},
	}
	for _, r := range propRows {
		items = append(items, kv{label: r[0], val: r[1]})
	}
	items = append(items,
		kv{cat: true, label: "Structures & FSI"},
		kv{label: "Wingbox Min MoS", val: minMoS},
		kv{label: "Flutter Speed", val: flutter},
		kv{label: "Load Factor", val: fmt.Sprintf("+%.1f / %.1f g", m.Structure.NLimitPos, m.Structure.NLimitNeg)},
	)
	if c.ObservablesEnabled() && c.PluginManager().IsEnabled("observables-suite") {
		for _, r := range ideDockObservablesRows(rcsFront, bvrDelta, c.RadarRAMLabel()) {
			items = append(items, kv{cat: r.cat, label: r.label, val: r.val})
		}
	}
	items = append(items,
		kv{cat: true, label: "6-DOF Flight & FBW"},
		kv{label: "Phase Margin", val: fmt.Sprintf("%.1f°", c.LiveFlight.Margins.PhaseMarginDeg)},
		kv{label: "Gain Margin", val: fmt.Sprintf("%.1f dB", c.LiveFlight.Margins.GainMarginDB)},
		kv{cat: true, label: "Built-Up Mass, CG & Packaging"},
		kv{label: "Airframe Struct", val: formatPhysicsMassKg(c.LiveHWMass.AirframeStructKg)},
		kv{label: "Hardware Dry", val: formatPhysicsMassKg(c.LiveHWMass.HardwareDryKg)},
		kv{label: "Fuel Mass", val: fmt.Sprintf("%s (%.0f%%)", formatPhysicsMassKg(c.LiveHWMass.FuelMassKg), c.FuelFraction*100.0)},
		kv{label: "Total MTOW", val: formatPhysicsMassKg(c.LiveHWMass.TotalMassKg)},
		kv{label: "CG X / Travel", val: fmt.Sprintf("%.2fm (Δ%.2fm)", c.LiveHWMass.CG.X, c.LiveHWMass.CGShiftM)},
		kv{label: "Installed T/W", val: fmt.Sprintf("%.2f", c.LiveHWDeltas.InstalledTWR)},
		kv{label: "Power Gen/Draw", val: fmt.Sprintf("%.0f / %.0f kW", c.LiveHWPack.PowerGenKW, c.LiveHWPack.PowerDrawKW)},
		kv{label: "Thermal Cool/Heat", val: fmt.Sprintf("%.0f / %.0f kW", c.LiveHWPack.CoolingCapKW, c.LiveHWPack.HeatRejectKW)},
		kv{label: "Packaging Clashes", val: fmt.Sprintf("%d issues", len(c.LiveHWPack.Issues))},
	)
	evenIdx := 0
	return p.list.Layout(gtx, len(items), func(gtx layout.Context, i int) layout.Dimensions {
		it := items[i]
		if it.cat {
			evenIdx = 0
			return components.PropCategoryHeader(gtx, th, nil, it.label, true, nil)
		}
		ev := evenIdx%2 == 1
		evenIdx++
		return components.PropRowText(gtx, th, it.label, it.val, ev)
	})
}

// ============================================================================
// 4. IDEUtilityPanel (Bottom Dock delegating chrome to Gongjang-core/pkg/ui/ide)
// ============================================================================

// IDEUtilityPanel implements the Bottom Dock utility console backed by
// Gongjang-core/pkg/ui/ide.BottomDrawer for Problems/DFM, Telemetry, Console,
// Requirements, MCP status, and AI Copilot & Bugs.
type IDEUtilityPanel struct {
	ctrl        *app.Controller
	drawer      *ide.BottomDrawer
	copilotCard *CopilotBugsCard
}

// NewIDEUtilityPanel creates the Bottom Dock utility panel.
func NewIDEUtilityPanel(ctrl *app.Controller) *IDEUtilityPanel {
	d := ide.NewBottomDrawer()
	d.Open = true
	return &IDEUtilityPanel{
		ctrl:        ctrl,
		drawer:      d,
		copilotCard: NewCopilotBugsCard(ctrl),
	}
}

func (p *IDEUtilityPanel) ID() dock.PanelID { return "ide_utility" }

func (p *IDEUtilityPanel) Title() string { return "Utility Console" }

func (p *IDEUtilityPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	if p.drawer == nil {
		p.drawer = ide.NewBottomDrawer()
		p.drawer.Open = true
	}
	if p.copilotCard == nil {
		p.copilotCard = NewCopilotBugsCard(p.ctrl)
	}
	p.drawer.Open = true
	scale := gtx.Metric.PxPerDp
	if scale <= 0 {
		scale = 1
	}
	availDp := int(float32(gtx.Constraints.Max.Y)/scale) - 28
	if availDp > 60 {
		p.drawer.HeightDp = availDp
		p.drawer.MaxHeightDp = max(availDp, 420)
	}

	data := ide.DrawerData{
		Problems:  p.buildProblems(),
		Telemetry: p.buildTelemetry(th),
		Logs:      p.buildLogs(),
		ExtraTabs: []ide.DrawerCustomTab{
			{Title: "Req", Layout: p.layoutRequirements},
			{Title: "MCP", Layout: p.layoutMCP},
			{Title: fmt.Sprintf("AI Copilot (%d)", p.copilotCard.BugCount()), Layout: p.copilotCard.Layout},
		},
		OnAutoFix: func(_ ide.ProblemItem) {
			if err := p.ctrl.AutoRepairDFM(); err != nil {
				p.ctrl.LogConsole("DFM", "Auto-Repair error: %v", err)
			} else {
				p.ctrl.LogConsole("DFM", "Auto-Repair completed — release checks updated")
			}
		},
		OnClearLogs: func() { p.ctrl.ClearConsole() },
	}
	return p.drawer.Layout(gtx, th, data)
}

func (p *IDEUtilityPanel) buildProblems() []ide.ProblemItem {
	bRep := p.ctrl.BuildabilitySnapshot()
	seen := make(map[string]struct{}, len(bRep.Findings)+len(p.ctrl.DFMFindings))
	var out []ide.ProblemItem
	for _, f := range bRep.Findings {
		sev := "WARN"
		if f.Severity == dfm.SeverityBlock {
			sev = "BLOCKER"
		}
		part := f.PartNumber
		if part == "" {
			part = f.Category
		}
		key := f.RuleID + "|" + part + "|" + f.Message
		seen[key] = struct{}{}
		out = append(out, ide.ProblemItem{ID: key, Source: "DFM", Severity: sev, Code: f.RuleID, Target: part, Message: f.Message, Fixable: true, FixLabel: "Repair"})
	}
	for _, f := range p.ctrl.DFMFindings {
		key := f.RuleID + "|" + f.PartName + "|" + f.Message
		if _, dup := seen[key]; dup {
			continue
		}
		sev := "WARN"
		if s := strings.ToUpper(f.Severity); strings.Contains(s, "BLOCK") || strings.Contains(s, "FAIL") {
			sev = "BLOCKER"
		}
		out = append(out, ide.ProblemItem{ID: key, Source: "DFM", Severity: sev, Code: f.RuleID, Target: f.PartName, Message: f.Message, Fixable: true, FixLabel: "Repair"})
	}
	for _, iss := range p.ctrl.LiveHWPack.Issues {
		comp := iss.ItemID
		if comp == "" {
			comp = "Aircraft"
		}
		if iss.OtherItemID != "" {
			comp += " / " + iss.OtherItemID
		}
		out = append(out, ide.ProblemItem{ID: "hw_" + comp + "_" + string(iss.Kind), Source: "HW", Severity: "BLOCKER", Code: "HW-" + string(iss.Kind), Target: comp, Message: iss.Message})
	}
	return out
}

func (p *IDEUtilityPanel) buildTelemetry(th *theme.Theme) []ide.TelemetryItem {
	lt := p.ctrl.LatestTelem
	out := []ide.TelemetryItem{
		{Category: "6-DOF Trim", Label: "Airspeed / Mach", Value: fmt.Sprintf("%s (M %.2f)", th.FormatSpeed(lt.Vtas), lt.Mach)},
		{Category: "Body Axes", Label: "Alpha / Beta", Value: fmt.Sprintf("%.2f° / %.2f°", lt.Alpha*180/math.Pi, lt.Beta*180/math.Pi)},
		{Category: "Normal Accel", Label: "Load Factor Nz", Value: fmt.Sprintf("%.2f g", lt.Nz)},
		{Category: "Bode Loop", Label: "FBW Margins", Value: fmt.Sprintf("PM %.1f° · GM %.1f dB", p.ctrl.LiveFlight.Margins.PhaseMarginDeg, p.ctrl.LiveFlight.Margins.GainMarginDB)},
	}
	if p.ctrl.LiveFlight.HQ != nil {
		for _, md := range p.ctrl.LiveFlight.HQ.Modes {
			out = append(out, ide.TelemetryItem{
				Category: fmt.Sprintf("Level %d", md.Level),
				Label:    "Mode: " + md.Name,
				Value:    fmt.Sprintf("ωn=%.2f rad/s · ζ=%.2f", md.OmegaN, md.Zeta),
			})
		}
	}
	return out
}

func (p *IDEUtilityPanel) buildLogs() []ide.LogEntry {
	entries := p.ctrl.ConsoleSnapshot()
	out := make([]ide.LogEntry, 0, min(40, len(entries)))
	for i := len(entries) - 1; i >= 0 && len(out) < 40; i-- {
		e := entries[i]
		out = append(out, ide.LogEntry{Timestamp: e.Time.Format("15:04:05"), Source: e.Source, Level: "INFO", Message: e.Message})
	}
	return out
}

func (p *IDEUtilityPanel) layoutRequirements(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	rep := evaluateLivePLM(p.ctrl)
	rows := make([][]components.TableCell, 0, len(rep.Results))
	for _, r := range rep.Results {
		tone := components.ToneCritical
		if r.Status == plm.StatusPass {
			tone = components.ToneNeutral
		}
		actualStr := "N/A"
		if r.HasActual {
			actualStr = fmt.Sprintf("%.2f %s", r.Actual, r.Requirement.Unit)
		}
		rows = append(rows, []components.TableCell{
			{Text: r.Requirement.ID}, {Text: r.Requirement.Title},
			{Text: fmt.Sprintf("%s %.2f %s", r.Requirement.Op, r.Requirement.Target, r.Requirement.Unit)},
			{Text: actualStr}, {Text: r.Status, IsBadge: true, Tone: tone},
		})
	}
	return components.DenseGridTable(gtx, th, []string{"ID", "Requirement", "Target", "Actual", "Status"}, []float32{0.12, 0.36, 0.20, 0.18, 0.14}, rows)
}

func (p *IDEUtilityPanel) layoutMCP(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	sock := p.ctrl.IPCSocketPath
	if sock == "" {
		sock = "in-process / disabled"
	}
	pending := 0
	for _, pr := range p.ctrl.Proposals {
		if pr.Status == app.ProposalPending {
			pending++
		}
	}
	rows := [][]components.TableCell{
		{{Text: "MCP Tool Bridge"}, {Text: "109/109 LIVE", IsBadge: true, Tone: components.ToneNeutral}, {Text: "IPC Socket: " + sock}},
		{{Text: "Sync Server"}, {Text: "CONNECTED", IsBadge: true, Tone: components.ToneAccent}, {Text: fmt.Sprintf("%s (%d online)", p.ctrl.ServerLabel, p.ctrl.OnlineUsers)}},
		{{Text: "AI Ghost Proposals"}, {Text: fmt.Sprintf("%d PENDING", pending), IsBadge: true, Tone: components.ToneNeutral}, {Text: "Use Tools -> AI Sweep-Opt Proposal to stage a 3D ghost diff"}},
	}
	return components.DenseGridTable(gtx, th, []string{"Subsystem", "Status", "Detail"}, []float32{0.22, 0.18, 0.60}, rows)
}

func drawThinScrollbar(gtx layout.Context, th *theme.Theme, list *widget.List, total int, dims layout.Dimensions) {
	if list == nil || total <= 0 || list.Position.Count >= total || dims.Size.Y <= 24 {
		return
	}
	trackH := dims.Size.Y
	visFrac := float32(max(1, list.Position.Count)) / float32(total)
	thumbH := max(gtx.Dp(unit.Dp(18)), int(float32(trackH)*visFrac))
	topFrac := min(float32(1), float32(list.Position.First)/float32(max(1, total-list.Position.Count)))
	thumbY := int(float32(trackH-thumbH) * topFrac)
	sbW := gtx.Dp(unit.Dp(4))
	paint.FillShape(gtx.Ops, th.Pal.BorderStrong, clip.Rect(image.Rect(dims.Size.X-sbW-1, thumbY, dims.Size.X-1, thumbY+thumbH)).Op())
}

func clampF64(v, lo, hi float64) float64 {
	if hi > lo {
		if v < lo {
			return lo
		}
		if v > hi {
			return hi
		}
	}
	return v
}

func hwCategoryTag(it hardware.HardwareItem) string {
	switch it.Category {
	case hardware.CategoryEngine:
		return "ENG"
	case hardware.CategoryInletNozzle:
		return "DCT"
	case hardware.CategoryFuel:
		return "FUL"
	case hardware.CategoryAvionics:
		return "AVR"
	case hardware.CategoryCockpit:
		return "CKP"
	case hardware.CategoryWeapons:
		if it.Mount == hardware.MountExternal {
			return "PYL"
		}
		return "IWB"
	case hardware.CategoryGear:
		return "LND"
	default:
		return "HW"
	}
}

func hwPackagingStatus(id string, pack hardware.PackagingReport) string {
	for _, iss := range pack.Protrusions {
		if iss.ItemID == id {
			return "PROTRUSION"
		}
	}
	for _, iss := range pack.Clashes {
		if iss.ItemID == id || iss.OtherItemID == id {
			return "CLASH"
		}
	}
	return "OK"
}
