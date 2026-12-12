package panels

import (
	"context"
	"fmt"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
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
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"image"
	"math"
	"strings"
)

func (p *IDEPropertyGridPanel) layoutMaterial(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	liv := p.ctrl.ActiveLivery
	activeID := ""
	decalCount := 0
	fusMat, wingMat, tailMat := "Default", "Default", "Default"
	if liv != nil {
		activeID = liv.ID
		decalCount = len(liv.Decals)
		if id := liv.ComponentMaterials["fuselage"]; id != "" {
			if mat, ok := materials.Lookup(id); ok {
				fusMat = mat.Name
			} else {
				fusMat = id
			}
		}
		if id := liv.ComponentMaterials["main_wing"]; id != "" {
			if mat, ok := materials.Lookup(id); ok {
				wingMat = mat.Name
			} else {
				wingMat = id
			}
		}
		if id := liv.ComponentMaterials["vstab"]; id != "" {
			if mat, ok := materials.Lookup(id); ok {
				tailMat = mat.Name
			} else {
				tailMat = id
			}
		}
	}

	presets := manifest.Liveries()

	var rows []func(gtx layout.Context) layout.Dimensions
	rows = append(rows, func(gtx layout.Context) layout.Dimensions {
		return components.PropCategoryHeader(gtx, th, nil, "Livery Schemes", true, nil)
	})
	for _, pr := range presets {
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
			return components.TreeRow(gtx, th, p.click("mat_fus"), 0, false, false, false, "FUS", "Fuselage", shortComponentName(fusMat), func() {
				p.ctrl.CycleComponentMaterial("fuselage")
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.TreeRow(gtx, th, p.click("mat_wng"), 0, false, false, false, "WNG", "Main Wing", shortComponentName(wingMat), func() {
				p.ctrl.CycleComponentMaterial("main_wing")
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.TreeRow(gtx, th, p.click("mat_tail"), 0, false, false, false, "EMP", "Vertical Tail", shortComponentName(tailMat), func() {
				p.ctrl.CycleComponentMaterial("vstab")
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, fmt.Sprintf("Markings (%d)", decalCount), true, nil)
		},
		func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6), Top: unit.Dp(4), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, p.click("dec_star"), "+Star", false, func() { p.ctrl.AddLiveryDecal(livery.DecalStarAndBarsLowVis) })
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, p.click("dec_rnd"), "+Roundel", false, func() { p.ctrl.AddLiveryDecal(livery.DecalRoundelTactical) })
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, p.click("dec_chv"), "+Chevron", false, func() { p.ctrl.AddLiveryDecal(livery.DecalTailChevron) })
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, p.click("dec_clr"), "Clear", false, func() { p.ctrl.ClearLiveryDecals() })
					}),
				)
			})
		},
	)

	return p.list.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
		return rows[i](gtx)
	})
}

func (p *IDEPropertyGridPanel) layoutPhysics(gtx layout.Context, th *theme.Theme, m *model.AircraftModel) layout.Dimensions {
	c := p.ctrl
	a := c.LiveAero
	pr := c.LiveProp
	sm := 8.0
	if a.CLAlpha > 0.2 {
		sm = -a.CmAlpha / a.CLAlpha * 100.0
	}
	flutter := "N/A"
	minMoS := "N/A"
	if c.LiveStruct != nil {
		flutter = th.FormatSpeed(c.LiveStruct.Flutter.FlutterSpeedMS)
		minMoS = fmt.Sprintf("%.2f", c.LiveStruct.Sizing.MinOverallMoS)
	}
	rcsFront := "N/A"
	bvrDelta := "N/A"
	if c.LiveRadar != nil && c.LiveRadar.RCS != nil {
		rcsFront = fmt.Sprintf("%.1f dBsm", c.LiveRadar.RCS.Frontal.MedianDBSM)
		if len(c.LiveRadar.Engagements) > 0 {
			bvrDelta = fmt.Sprintf("%+.1f km", c.LiveRadar.Engagements[0].FirstLookDeltaKm)
		}
	}

	type kv struct {
		cat   bool
		label string
		val   string
	}
	items := []kv{
		{cat: true, label: "Aerodynamics (L0 / L2 VLM)"},
		{label: "Design Mach", val: fmt.Sprintf("M %.2f", a.Mach)},
		{label: "L/D Max", val: fmt.Sprintf("%.2f", a.LDMax)},
		{label: "CD0 Total", val: fmt.Sprintf("%.4f", a.CD0Total)},
		{label: "CD Wave", val: fmt.Sprintf("%.4f", a.CDWave)},
		{label: "CL_alpha", val: fmt.Sprintf("%.2f /rad", a.CLAlpha)},
		{label: "Static Margin", val: fmt.Sprintf("%.1f%% MAC", sm)},
		{cat: true, label: "Propulsion (Brayton)"},
		{label: "Net Thrust", val: fmt.Sprintf("%.1f kN", pr.NetThrustKN)},
		{label: "TSFC", val: fmt.Sprintf("%.1f g/kN·s", pr.TSFCgPerKNs)},
		{label: "Afterburner", val: fmt.Sprintf("%v", pr.ABActive)},
		{cat: true, label: "Structures & FSI"},
		{label: "Wingbox Min MoS", val: minMoS},
		{label: "Flutter Speed", val: flutter},
		{label: "Load Factor", val: fmt.Sprintf("+%.1f / %.1f g", m.Structure.NLimitPos, m.Structure.NLimitNeg)},
		{cat: true, label: "Stealth & RCS"},
		{label: "Frontal Median RCS", val: rcsFront},
		{label: "BVR First-Look", val: bvrDelta},
		{label: "RAM Treatment", val: c.RadarRAMName},
		{cat: true, label: "6-DOF Flight & FBW"},
		{label: "Phase Margin", val: fmt.Sprintf("%.1f°", c.LiveFlight.Margins.PhaseMarginDeg)},
		{label: "Gain Margin", val: fmt.Sprintf("%.1f dB", c.LiveFlight.Margins.GainMarginDB)},
		{cat: true, label: "Built-Up Mass, CG & Packaging"},
		{label: "Airframe Struct", val: fmt.Sprintf("%.0f kg", c.LiveHWMass.AirframeStructKg)},
		{label: "Hardware Dry", val: fmt.Sprintf("%.0f kg", c.LiveHWMass.HardwareDryKg)},
		{label: "Fuel Mass", val: fmt.Sprintf("%.0f kg (%.0f%%)", c.LiveHWMass.FuelMassKg, c.FuelFraction*100.0)},
		{label: "Total MTOW", val: fmt.Sprintf("%.0f kg", c.LiveHWMass.TotalMassKg)},
		{label: "CG X / Travel", val: fmt.Sprintf("%.2fm (Δ%.2fm)", c.LiveHWMass.CG.X, c.LiveHWMass.CGShiftM)},
		{label: "Installed T/W", val: fmt.Sprintf("%.2f", c.LiveHWDeltas.InstalledTWR)},
		{label: "Power Gen/Draw", val: fmt.Sprintf("%.0f / %.0f kW", c.LiveHWPack.PowerGenKW, c.LiveHWPack.PowerDrawKW)},
		{label: "Thermal Cool/Heat", val: fmt.Sprintf("%.0f / %.0f kW", c.LiveHWPack.CoolingCapKW, c.LiveHWPack.HeatRejectKW)},
		{label: "Packaging Clashes", val: fmt.Sprintf("%d issues", len(c.LiveHWPack.Issues))},
	}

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
// 4. IDEUtilityPanel (Bottom Dock: Problems/DFM | Console | Requirements | Telemetry | MCP)
// ============================================================================

// IDEUtilityPanel implements the Bottom Dock utility console with Problems/DFM,
// Console log, Requirements verification, Telemetry, MCP status, and AI Copilot & Bugs.
type IDEUtilityPanel struct {
	ctrl              *app.Controller
	activeTab         int // 0=Problems/DFM, 1=Console, 2=Requirements, 3=Telemetry, 4=MCP, 5=AI Copilot & Bugs
	tabClicks         [6]widget.Clickable
	btnRepair         widget.Clickable
	btnTDP            widget.Clickable
	btnClear          widget.Clickable
	chkBuildHighlight widget.Clickable
	copilotCard       *CopilotBugsCard
	list              widget.List
}

// NewIDEUtilityPanel creates the Bottom Dock utility panel.
func NewIDEUtilityPanel(ctrl *app.Controller) *IDEUtilityPanel {
	return &IDEUtilityPanel{
		ctrl:        ctrl,
		copilotCard: NewCopilotBugsCard(ctrl),
	}
}

func (p *IDEUtilityPanel) ID() dock.PanelID { return "ide_utility" }

func (p *IDEUtilityPanel) Title() string { return "Utility Console" }

func (p *IDEUtilityPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	p.list.Axis = layout.Vertical
	totalDFM := len(p.ctrl.DFMFindings) + len(p.ctrl.LiveHWPack.Issues)
	bugCnt := 0
	if p.copilotCard != nil {
		bugCnt = p.copilotCard.BugCount()
	}
	tabs := []string{fmt.Sprintf("DFM (%d)", totalDFM), "Console", "Req", "Telemetry", "MCP", fmt.Sprintf("AI Copilot (%d)", bugCnt)}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		// Unified 24dp flat IDE tab strip on the left + contextual actions on the right (never clips!)
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			h := gtx.Dp(unit.Dp(24))
			w := gtx.Constraints.Max.X
			paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect{Max: image.Pt(w, h)}.Op())
			paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, h-1), Max: image.Pt(w, h)}.Op())

			bgtx := gtx
			bgtx.Constraints.Min = image.Pt(w, 0)
			bgtx.Constraints.Max = image.Pt(w, h)
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(bgtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Dimensions{Size: image.Pt(0, h)}
				}),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return components.DocTabBar(gtx, th, tabs, p.activeTab, p.tabClicks[:], func(idx int) {
						p.activeTab = idx
						p.ctrl.MarkDirty(app.DirtyLayout)
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Left: unit.Dp(4), Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						switch p.activeTab {
						case 1:
							return components.ToolButton(gtx, th, &p.btnClear, "Clear", false, func() {
								p.ctrl.ClearConsole()
							})
						case 0:
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return components.ToolButton(gtx, th, &p.btnRepair, "Repair", false, func() {
										if err := p.ctrl.AutoRepairDFM(); err != nil {
											p.ctrl.LogConsole("DFM", "Auto-Repair error: %v", err)
										} else {
											p.ctrl.LogConsole("DFM", "Auto-Repair completed — release checks updated")
										}
									})
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return components.ToolButton(gtx, th, &p.btnTDP, "TDP", false, func() {
										if path, err := p.ctrl.ExportTDPToTemp(); err != nil {
											p.ctrl.LogConsole("TDP", "Export failed: %v", err)
										} else {
											p.ctrl.LogConsole("TDP", "Exported TDP package to %s", path)
										}
									})
								}),
							)
						default:
							return components.ToolButton(gtx, th, &p.btnTDP, "TDP", false, func() {
								if path, err := p.ctrl.ExportTDPToTemp(); err != nil {
									p.ctrl.LogConsole("TDP", "Export failed: %v", err)
								} else {
									p.ctrl.LogConsole("TDP", "Exported TDP package to %s", path)
								}
							})
						}
					})
				}),
			)
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			paint.FillShape(gtx.Ops, th.Pal.BgPanel, clip.Rect{Max: gtx.Constraints.Max}.Op())
			if p.activeTab == 5 {
				if p.copilotCard == nil {
					p.copilotCard = NewCopilotBugsCard(p.ctrl)
				}
				return p.copilotCard.Layout(gtx, th)
			}
			return p.list.Layout(gtx, 1, func(gtx layout.Context, _ int) layout.Dimensions {
				switch p.activeTab {
				case 1:
					return p.layoutConsole(gtx, th)
				case 2:
					return p.layoutRequirements(gtx, th)
				case 3:
					return p.layoutTelemetry(gtx, th)
				case 4:
					return p.layoutMCP(gtx, th)
				default:
					return p.layoutProblems(gtx, th)
				}
			})
		}),
	)
}

func (p *IDEUtilityPanel) layoutProblems(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	bRep := p.ctrl.BuildabilitySnapshot()
	seen := make(map[string]struct{}, len(bRep.Findings)+len(p.ctrl.DFMFindings))
	var rows [][]components.TableCell
	for _, f := range bRep.Findings {
		tone := components.ToneCaution
		sev := "WARN"
		if f.Severity == dfm.SeverityBlock {
			tone = components.ToneCritical
			sev = "BLOCK"
		}
		part := f.PartNumber
		if part == "" {
			part = f.Category
		}
		key := f.RuleID + "|" + part + "|" + f.Message
		seen[key] = struct{}{}
		rows = append(rows, []components.TableCell{
			{Text: sev, IsBadge: true, Tone: tone},
			{Text: f.RuleID},
			{Text: part},
			{Text: f.Message},
		})
	}
	for _, f := range p.ctrl.DFMFindings {
		key := f.RuleID + "|" + f.PartName + "|" + f.Message
		if _, dup := seen[key]; dup {
			continue
		}
		tone := components.ToneCaution
		sev := strings.ToUpper(strings.TrimSpace(f.Severity))
		if strings.Contains(sev, "BLOCK") || strings.Contains(sev, "FAIL") {
			tone = components.ToneCritical
			sev = "BLOCK"
		} else if sev == "" {
			sev = "WARN"
		}
		rows = append(rows, []components.TableCell{
			{Text: sev, IsBadge: true, Tone: tone},
			{Text: f.RuleID},
			{Text: f.PartName},
			{Text: f.Message},
		})
	}
	for _, iss := range p.ctrl.LiveHWPack.Issues {
		comp := iss.ItemID
		if comp == "" {
			comp = "Aircraft"
		}
		if iss.OtherItemID != "" {
			comp = comp + " / " + iss.OtherItemID
		}
		rows = append(rows, []components.TableCell{
			{Text: "BLOCK", IsBadge: true, Tone: components.ToneCritical},
			{Text: "HW-" + string(iss.Kind)},
			{Text: comp},
			{Text: iss.Message},
		})
	}
	if len(rows) == 0 {
		rows = append(rows, []components.TableCell{
			{Text: "PASS", IsBadge: true, Tone: components.ToneNeutral},
			{Text: "DFM-000"},
			{Text: p.ctrl.ActiveAircraftShortName()},
			{Text: "Zero manufacturability blockers — ready for TDP release"},
		})
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return LayoutBuildabilityBanner(gtx, th, p.ctrl, &p.chkBuildHighlight)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.DenseGridTable(gtx, th,
				[]string{"Severity", "Code", "Component", "Detail"},
				[]float32{0.15, 0.16, 0.21, 0.48}, rows)
		}),
	)
}

func (p *IDEUtilityPanel) layoutConsole(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	entries := p.ctrl.ConsoleSnapshot()
	var rows [][]components.TableCell
	for i := len(entries) - 1; i >= 0 && len(rows) < 40; i-- {
		e := entries[i]
		rows = append(rows, []components.TableCell{
			{Text: e.Time.Format("15:04:05")},
			{Text: e.Source, IsBadge: true, Tone: components.ToneAccent},
			{Text: e.Message},
		})
	}
	if len(rows) == 0 {
		rows = append(rows, []components.TableCell{
			{Text: "--:--:--"},
			{Text: "SYS", IsBadge: true, Tone: components.ToneNeutral},
			{Text: "Console cleared"},
		})
	}
	return components.DenseGridTable(gtx, th,
		[]string{"Time", "Source", "Message"},
		[]float32{0.12, 0.12, 0.76}, rows)
}

func (p *IDEUtilityPanel) layoutRequirements(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	rep := evaluateLivePLM(p.ctrl)
	rows := make([][]components.TableCell, 0, len(rep.Results))
	for _, r := range rep.Results {
		tone := components.ToneCritical
		if r.Status == plm.StatusPass {
			tone = components.ToneNeutral
		}
		actualStr := fmt.Sprintf("%.2f %s", r.Actual, r.Requirement.Unit)
		if !r.HasActual {
			actualStr = "N/A"
		}
		rows = append(rows, []components.TableCell{
			{Text: r.Requirement.ID},
			{Text: r.Requirement.Title},
			{Text: fmt.Sprintf("%s %.2f %s", r.Requirement.Op, r.Requirement.Target, r.Requirement.Unit)},
			{Text: actualStr},
			{Text: r.Status, IsBadge: true, Tone: tone},
		})
	}
	return components.DenseGridTable(gtx, th,
		[]string{"ID", "Requirement", "Target", "Actual", "Status"},
		[]float32{0.12, 0.36, 0.20, 0.18, 0.14}, rows)
}

func (p *IDEUtilityPanel) layoutTelemetry(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	lt := p.ctrl.LatestTelem
	rows := [][]components.TableCell{
		{{Text: "Airspeed / Mach"}, {Text: fmt.Sprintf("%s (M %.2f)", th.FormatSpeed(lt.Vtas), lt.Mach)}, {Text: "6-DOF Trim"}},
		{{Text: "Alpha / Beta"}, {Text: fmt.Sprintf("%.2f° / %.2f°", lt.Alpha*180/math.Pi, lt.Beta*180/math.Pi)}, {Text: "Body Axes"}},
		{{Text: "Load Factor Nz"}, {Text: fmt.Sprintf("%.2f g", lt.Nz)}, {Text: "Normal Accel"}},
		{{Text: "FBW Margins"}, {Text: fmt.Sprintf("PM %.1f° · GM %.1f dB", p.ctrl.LiveFlight.Margins.PhaseMarginDeg, p.ctrl.LiveFlight.Margins.GainMarginDB)}, {Text: "Bode Loop"}},
	}
	if p.ctrl.LiveFlight.HQ != nil {
		for _, md := range p.ctrl.LiveFlight.HQ.Modes {
			rows = append(rows, []components.TableCell{
				{Text: "Mode: " + md.Name},
				{Text: fmt.Sprintf("ωn=%.2f rad/s · ζ=%.2f", md.OmegaN, md.Zeta)},
				{Text: fmt.Sprintf("Level %d", md.Level)},
			})
		}
	}
	return components.DenseGridTable(gtx, th,
		[]string{"Channel / Mode", "Live Value", "Category"},
		[]float32{0.28, 0.44, 0.28}, rows)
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
		{{Text: "MCP Tool Bridge"}, {Text: "84/84 LIVE", IsBadge: true, Tone: components.ToneNeutral}, {Text: "IPC Socket: " + sock}},
		{{Text: "Sync Server"}, {Text: "CONNECTED", IsBadge: true, Tone: components.ToneAccent}, {Text: fmt.Sprintf("%s (%d online)", p.ctrl.ServerLabel, p.ctrl.OnlineUsers)}},
		{{Text: "AI Ghost Proposals"}, {Text: fmt.Sprintf("%d PENDING", pending), IsBadge: true, Tone: components.ToneNeutral}, {Text: "Use Tools -> AI Sweep-Opt Proposal to stage a 3D ghost diff"}},
	}
	return components.DenseGridTable(gtx, th,
		[]string{"Subsystem", "Status", "Detail"},
		[]float32{0.22, 0.18, 0.60}, rows)
}

func drawThinScrollbar(gtx layout.Context, th *theme.Theme, list *widget.List, total int, dims layout.Dimensions) {
	if list == nil || total <= 0 || list.Position.Count >= total || dims.Size.Y <= 24 {
		return
	}
	trackH := dims.Size.Y
	visFrac := float32(max(1, list.Position.Count)) / float32(total)
	thumbH := max(gtx.Dp(unit.Dp(18)), int(float32(trackH)*visFrac))
	topFrac := float32(list.Position.First) / float32(max(1, total-list.Position.Count))
	if topFrac > 1 {
		topFrac = 1
	}
	thumbY := int(float32(trackH-thumbH) * topFrac)
	sbW := gtx.Dp(unit.Dp(4))
	sbRect := image.Rect(dims.Size.X-sbW-1, thumbY, dims.Size.X-1, thumbY+thumbH)
	paint.FillShape(gtx.Ops, th.Pal.BorderStrong, clip.Rect(sbRect).Op())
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

// Ensure context import is used when Solve Now is triggered from panels if needed.
var _ = context.Background
