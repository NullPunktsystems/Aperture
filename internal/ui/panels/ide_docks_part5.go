package panels

import (
	"fmt"
	"math"

	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"github.com/NullPunktsystems/Aperture/internal/ui/manifest"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/livery"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/materials"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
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
	c := p.ctrl
	snap := c.SnapshotLivePhysics()
	a, pr := snap.LiveAero, snap.LiveProp
	smReadout := formatStaticMarginReadout(a.CLAlpha, a.CmAlpha)
	flutter, minMoS := "N/A", "N/A"
	if st := c.LiveStructSnapshot(); st != nil {
		flutter = th.FormatSpeed(st.Flutter.FlutterSpeedMS)
		minMoS = fmt.Sprintf("%.2f", st.Sizing.MinOverallMoS)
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
