package panels

import (
	"fmt"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"math"
	"path/filepath"
	"strings"
)

func (p *IDEPropertyGridPanel) layoutHardwarePropertyGrid(gtx layout.Context, th *theme.Theme, it hardware.HardwareItem) layout.Dimensions {
	c := p.ctrl
	itemID := it.ID
	cnt := float64(it.InstanceCount())
	mountStr := "Internal"
	if it.Mount == hardware.MountExternal {
		mountStr = "External"
	}
	_, hp, _, fuelFrac := c.HardwareTelemetrySnapshot()
	packStatus := hwPackagingStatus(it.ID, hp)
	pwrStr := fmt.Sprintf("+%.0f / -%.0f kW", it.PowerGenKW*cnt, it.PowerDrawKW*cnt)
	thmStr := fmt.Sprintf("+%.0f / -%.0f kW", it.CoolingCapKW*cnt, it.HeatRejectKW*cnt)

	var rowFns []func(gtx layout.Context) layout.Dimensions
	if it.Category == hardware.CategoryEngine {
		rowFns = append(rowFns, p.turbineCustomizerRows(th, it)...)
	}
	rowFns = append(rowFns,
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, "Selected Hardware", true, nil)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Name", shortComponentName(it.Name), false)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Category", string(it.Category), true)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Mount", mountStr, false)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowToggle(gtx, th, "Symmetric", it.Symmetric, true, p.click("hw_sym_"+itemID), func() {
				c.SetHardwareSymmetric(itemID, !it.Symmetric)
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowStepper(gtx, th, "Position X", fmt.Sprintf("%.2f m", it.PositionCAD.X), false,
				p.click("hw_dec_x_"+itemID), p.click("hw_inc_x_"+itemID),
				func() { c.MoveHardware(itemID, math3d.Vec3{X: -0.20}) },
				func() { c.MoveHardware(itemID, math3d.Vec3{X: 0.20}) },
			)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowStepper(gtx, th, "Position Y", fmt.Sprintf("%.2f m", it.PositionCAD.Y), true,
				p.click("hw_dec_y_"+itemID), p.click("hw_inc_y_"+itemID),
				func() { c.MoveHardware(itemID, math3d.Vec3{Y: -0.15}) },
				func() { c.MoveHardware(itemID, math3d.Vec3{Y: 0.15}) },
			)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowStepper(gtx, th, "Position Z", fmt.Sprintf("%.2f m", it.PositionCAD.Z), false,
				p.click("hw_dec_z_"+itemID), p.click("hw_inc_z_"+itemID),
				func() { c.MoveHardware(itemID, math3d.Vec3{Z: -0.10}) },
				func() { c.MoveHardware(itemID, math3d.Vec3{Z: 0.10}) },
			)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, "Scale & Dimensions", true, nil)
		},
		func(gtx layout.Context) layout.Dimensions {
			maxLen := 12.0
			if it.LengthM > 12.0 {
				maxLen = 24.0
			}
			fl := p.slider("sl_hw_len_" + itemID)
			components.SetSliderNorm(fl, it.LengthM, 0.05, maxLen)
			dims, ch := components.FlyoutSliderRow(gtx, th, "Length (X)", th.FormatLength(it.LengthM), fl)
			if ch {
				v := math.Max(0.05, components.SliderValue(fl, 0.05, maxLen))
				if math.Abs(v-it.LengthM) > 1e-4 {
					c.UpdateHardwareItem(itemID, func(h *hardware.HardwareItem) { h.LengthM = v })
				}
			}
			return dims
		},
		func(gtx layout.Context) layout.Dimensions {
			maxWid := 6.0
			if it.WidthM > 6.0 {
				maxWid = 12.0
			}
			fl := p.slider("sl_hw_wid_" + itemID)
			components.SetSliderNorm(fl, it.WidthM, 0.05, maxWid)
			dims, ch := components.FlyoutSliderRow(gtx, th, "Width (Y)", th.FormatLength(it.WidthM), fl)
			if ch {
				v := math.Max(0.05, components.SliderValue(fl, 0.05, maxWid))
				if math.Abs(v-it.WidthM) > 1e-4 {
					c.UpdateHardwareItem(itemID, func(h *hardware.HardwareItem) { h.WidthM = v })
				}
			}
			return dims
		},
		func(gtx layout.Context) layout.Dimensions {
			maxHgt := 6.0
			if it.HeightM > 6.0 {
				maxHgt = 12.0
			}
			fl := p.slider("sl_hw_hgt_" + itemID)
			components.SetSliderNorm(fl, it.HeightM, 0.05, maxHgt)
			dims, ch := components.FlyoutSliderRow(gtx, th, "Height (Z)", th.FormatLength(it.HeightM), fl)
			if ch {
				v := math.Max(0.05, components.SliderValue(fl, 0.05, maxHgt))
				if math.Abs(v-it.HeightM) > 1e-4 {
					c.UpdateHardwareItem(itemID, func(h *hardware.HardwareItem) { h.HeightM = v })
				}
			}
			return dims
		},
		func(gtx layout.Context) layout.Dimensions {
			baseLen := 1.0
			if ent, ok := hardware.Lookup(it.CatalogID); ok && ent.LengthM > 0.05 {
				baseLen = ent.LengthM
			}
			curScale := clampF64(it.LengthM/baseLen, 0.25, 3.0)
			fl := p.slider("sl_hw_scale_" + itemID)
			components.SetSliderNorm(fl, curScale*100.0, 25.0, 300.0)
			dims, ch := components.FlyoutSliderRow(gtx, th, "Scale All", fmt.Sprintf("%.0f%%", curScale*100.0), fl)
			if ch {
				newScale := components.SliderValue(fl, 25.0, 300.0) / 100.0
				ratio := newScale / math.Max(curScale, 1e-3)
				if math.Abs(ratio-1.0) > 1e-3 {
					c.UpdateHardwareItem(itemID, func(h *hardware.HardwareItem) {
						h.LengthM = math.Max(0.05, h.LengthM*ratio)
						h.WidthM = math.Max(0.05, h.WidthM*ratio)
						h.HeightM = math.Max(0.05, h.HeightM*ratio)
					})
				}
			}
			return dims
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, "Rotation (Euler XYZ)", true, nil)
		},
	)
	rowFns = append(rowFns, p.rotationRows(th, "hw_"+itemID, it.RotationDeg, func(next math3d.Vec3) {
		c.SetHardwareRotation(itemID, next)
	})...)
	if it.FuelCapacityKg > 0 {
		rowFns = append(rowFns, func(gtx layout.Context) layout.Dimensions {
			fl := p.slider("sl_hw_fuel_" + itemID)
			components.SetSliderNorm(fl, fuelFrac*100.0, 0, 100)
			dims, ch := components.PropRowSlider(gtx, th, "Fuel Level", fmt.Sprintf("%.0f%%", fuelFrac*100.0), true, fl)
			if ch {
				c.SetHardwareFuelFraction(components.SliderValue(fl, 0, 100) / 100.0)
			}
			return dims
		})
	}
	rowFns = append(rowFns,
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Dry Mass", fmt.Sprintf("%.0f kg", it.DryMassKg*cnt), false)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Thrust SL", fmt.Sprintf("%.1f kN", it.ThrustSLkN*cnt), true)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Power Gen/Draw", pwrStr, false)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Cool / Heat", thmStr, true)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Packaging", packStatus, false)
		},
	)
	rowFns = append(rowFns, p.customCADMeshRows(th, it)...)
	rowFns = append(rowFns,
		func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(6), Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Spacing: layout.SpaceBetween}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, p.click("hw_rm_"+itemID), "Remove Hardware", false, func() {
							c.RemoveHardware(itemID)
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, p.click("hw_back_airframe"), "Airframe", false, func() {
							c.SelectedHardwareID = ""
							c.MarkDirty(app.DirtyLayout)
						})
					}),
				)
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, "Built-Up Mass, CG & Packaging", true, nil)
		},
	)
	rowFns = append(rowFns, p.builtUpMassRows(th)...)

	dims := p.list.Layout(gtx, len(rowFns), func(gtx layout.Context, i int) layout.Dimensions {
		return rowFns[i](gtx)
	})
	drawThinScrollbar(gtx, th, &p.list, len(rowFns), dims)
	return dims
}

func (p *IDEPropertyGridPanel) customCADMeshRows(th *theme.Theme, it hardware.HardwareItem) []func(gtx layout.Context) layout.Dimensions {
	c := p.ctrl
	itemID := it.ID
	if p.cadMeshItemID != itemID {
		p.cadMeshItemID = itemID
		p.cadMeshEd.SingleLine = true
		p.cadMeshEd.Submit = true
		p.cadMeshEd.SetText(scene.GetCustomHardwareMeshOverride(itemID))
		p.cadMeshStatus = ""
	}
	applyPath := func() {
		rawPath := strings.TrimSpace(p.cadMeshEd.Text())
		if rawPath == "" {
			scene.SetCustomHardwareMeshOverride(itemID, "")
			p.cadMeshStatus = "Reverted to procedural CAD mesh"
			c.RebuildScene()
			c.MarkDirty(app.DirtySceneGeom | app.DirtyLayout)
			return
		}
		target := math3d.Vec3{
			X: math.Max(it.LengthM, 0.05),
			Y: math.Max(it.WidthM, 0.05),
			Z: math.Max(it.HeightM, 0.05),
		}
		mb, err := scene.LoadCustomHardwareMesh(rawPath, target, it.PositionCAD, 1000)
		if err != nil {
			p.cadMeshStatus = fmt.Sprintf("Import error: %v", err)
			c.MarkDirty(app.DirtyLayout)
			return
		}
		scene.SetCustomHardwareMeshOverride(itemID, rawPath)
		p.cadMeshStatus = fmt.Sprintf("Loaded %s (%d tris)", filepath.Base(rawPath), mb.TriangleCount())
		c.RebuildScene()
		c.MarkDirty(app.DirtySceneGeom | app.DirtyLayout)
	}
	return []func(gtx layout.Context) layout.Dimensions{
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, "Custom CAD Mesh (.STL / .OBJ)", true, nil)
		},
		func(gtx layout.Context) layout.Dimensions {
			for {
				ev, ok := p.cadMeshEd.Update(gtx)
				if !ok {
					break
				}
				if _, isSubmit := ev.(widget.SubmitEvent); isSubmit {
					applyPath()
				}
			}
			return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(6), Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Stack{}.Layout(gtx,
							layout.Expanded(func(gtx layout.Context) layout.Dimensions {
								sz := gtx.Constraints.Min
								paint.FillShape(gtx.Ops, th.Pal.BgCanvas, clip.Rect{Max: sz}.Op())
								paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Stroke{
									Path:  clip.Rect{Max: sz}.Path(),
									Width: 1,
								}.Op())
								return layout.Dimensions{Size: sz}
							}),
							layout.Stacked(func(gtx layout.Context) layout.Dimensions {
								return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(6), Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									ed := material.Editor(th.Mat, &p.cadMeshEd, "/path/to/engine.stl or .obj")
									ed.TextSize = unit.Sp(12)
									ed.Color = th.Pal.TextPrimary
									ed.HintColor = th.Pal.TextMuted
									return ed.Layout(gtx)
								})
							}),
						)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Top: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal, Spacing: layout.SpaceBetween}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return components.ToolButton(gtx, th, p.click("hw_cad_apply_"+itemID), "Apply", false, applyPath)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return components.ToolButton(gtx, th, p.click("hw_cad_clear_"+itemID), "Clear", false, func() {
										p.cadMeshEd.SetText("")
										scene.SetCustomHardwareMeshOverride(itemID, "")
										p.cadMeshStatus = "Cleared custom CAD mesh"
										c.RebuildScene()
										c.MarkDirty(app.DirtySceneGeom | app.DirtyLayout)
									})
								}),
							)
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if p.cadMeshStatus == "" {
							return layout.Dimensions{}
						}
						return layout.Inset{Top: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							lbl := material.Body2(th.Mat, p.cadMeshStatus)
							lbl.TextSize = unit.Sp(12)
							lbl.Color = th.Pal.TextSecondary
							return lbl.Layout(gtx)
						})
					}),
				)
			})
		},
	}
}

func (p *IDEPropertyGridPanel) builtUpMassRows(th *theme.Theme) []func(gtx layout.Context) layout.Dimensions {
	c := p.ctrl
	hm, hp, hd, fuelFrac := c.HardwareTelemetrySnapshot()
	clashSummary := "OK (0)"
	if len(hp.Issues) > 0 {
		clashSummary = fmt.Sprintf("%d issues", len(hp.Issues))
	}
	return []func(gtx layout.Context) layout.Dimensions{
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Airframe Struct", fmt.Sprintf("%.0f kg", hm.AirframeStructKg), false)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Hardware Dry", fmt.Sprintf("%.0f kg", hm.HardwareDryKg), true)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Fuel Mass", fmt.Sprintf("%.0f kg", hm.FuelMassKg), false)
		},
		func(gtx layout.Context) layout.Dimensions {
			fl := p.slider("sl_global_fuel_frac")
			components.SetSliderNorm(fl, fuelFrac*100.0, 0, 100)
			dims, ch := components.FlyoutSliderRow(gtx, th, "Fuel Fraction", fmt.Sprintf("%.0f%%", fuelFrac*100.0), fl)
			if ch {
				c.SetHardwareFuelFraction(components.SliderValue(fl, 0, 100) / 100.0)
			}
			return dims
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Total MTOW", fmt.Sprintf("%.0f kg", hm.TotalMassKg), false)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "CG X / Travel", fmt.Sprintf("%.2fm (Δ%.2fm)", hm.CG.X, hm.CGShiftM), true)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Installed T/W", fmt.Sprintf("%.2f", hd.InstalledTWR), false)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Power Gen/Draw", fmt.Sprintf("%.0f / %.0f kW", hp.PowerGenKW, hp.PowerDrawKW), true)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Thermal Cool/Heat", fmt.Sprintf("%.0f / %.0f kW", hp.CoolingCapKW, hp.HeatRejectKW), false)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Packaging Clashes", clashSummary, true)
		},
	}
}

// ApplyTurbineCycleToHardware evaluates hardware.EstimateCycleFromTurbineParams
// and writes the coupled thrust, mass, and physical dimensions onto the selected
// engine HardwareItem via ctrl.UpdateHardwareItem (rebuilding 3D engine meshes).
func ApplyTurbineCycleToHardware(ctrl *app.Controller, itemID string, params hardware.TurbineCycleParams) (hardware.TurbineCycleEstimate, bool) {
	est := hardware.EstimateCycleFromTurbineParams(params)
	if ctrl == nil || itemID == "" {
		return est, false
	}
	diam := clampF64(params.DiameterM, 0.25, 4.0)
	thrustKN := est.DryThrustKN
	if params.Afterburner && est.ABThrustKN > thrustKN {
		thrustKN = est.ABThrustKN
	}
	ok := ctrl.UpdateHardwareItem(itemID, func(it *hardware.HardwareItem) {
		it.ThrustSLkN = thrustKN
		it.DryMassKg = est.DryMassKg
		it.LengthM = math.Max(0.35, est.LengthM)
		it.WidthM = diam
		it.HeightM = diam
	})
	return est, ok
}

func (p *IDEPropertyGridPanel) seedTurbineFromItem(it hardware.HardwareItem, oemEngines []hardware.CatalogEntry) {
	syncKey := it.ID + "|" + it.CatalogID
	if p.turbSyncKey == syncKey {
		return
	}
	p.turbSyncKey = syncKey
	p.turbPresetIdx = 0
	for i, e := range oemEngines {
		if strings.EqualFold(e.ID, it.CatalogID) {
			p.turbPresetIdx = i
			break
		}
	}

	entry, ok := hardware.Lookup(it.CatalogID)
	diam := it.WidthM
	if diam <= 0.1 && ok {
		diam = entry.WidthM
	}
	if diam <= 0.1 {
		diam = 1.0
	}
	bpr := 0.60
	lpc := 3
	hpc := 6
	t4 := 1800.0
	t7 := 2150.0
	ab := true
	idle := 0.30
	hptPR := 0.25
	lptPR := 0.35
	hyd := 0.40
	alt := 0.40
	abFAR := 0.080
	if ok {
		bpr = entry.BPR
		if entry.LPCStages > 0 {
			lpc = entry.LPCStages
		}
		if entry.HPCStages > 0 {
			hpc = entry.HPCStages
		}
		if entry.CombustorTempK > 0 {
			t4 = entry.CombustorTempK
		}
		ab = entry.ABThrustKN > entry.DryThrustKN || entry.ABTempK > 0
		if entry.ABTempK > 0 {
			t7 = entry.ABTempK
		}
		if entry.IdleThrottle > 0 {
			idle = entry.IdleThrottle
		}
		if entry.HPTPR > 0 {
			hptPR = entry.HPTPR
		}
		if entry.LPTPR > 0 {
			lptPR = entry.LPTPR
		}
		if entry.HydraulicLoad > 0 {
			hyd = entry.HydraulicLoad
		}
		if entry.AlternatorLoad > 0 {
			alt = entry.AlternatorLoad
		}
		if entry.ABFuelAirRatio > 0 {
			abFAR = entry.ABFuelAirRatio
		}
	}
	p.turbParams = hardware.TurbineCycleParams{
		DiameterM:      clampF64(diam, 0.25, 3.5),
		BPR:            clampF64(bpr, 0.0, 12.0),
		LPCStages:      lpc,
		HPCStages:      hpc,
		CombustorTempK: clampF64(t4, 1050.0, 2250.0),
		Afterburner:    ab,
		ABTempK:        clampF64(t7, 1550.0, 2400.0),
	}
	p.turbIdleThrottle = clampF64(idle, 0.10, 0.50)
	p.turbHPTPR = clampF64(hptPR, 0.15, 0.60)
	p.turbLPTPR = clampF64(lptPR, 0.15, 0.65)
	p.turbHydraulic = clampF64(hyd, 0.0, 1.0)
	p.turbAlternator = clampF64(alt, 0.0, 1.0)
	p.turbABFAR = clampF64(abFAR, 0.020, 0.120)
}

func (p *IDEPropertyGridPanel) applyTurbinePreset(itemID string, preset hardware.CatalogEntry) {
	p.ctrl.UpdateHardwareItem(itemID, func(h *hardware.HardwareItem) {
		h.CatalogID = preset.ID
		h.Name = preset.Name
		h.LengthM = preset.LengthM
		h.WidthM = preset.WidthM
		h.HeightM = preset.HeightM
		h.DryMassKg = preset.DryMassKg
		h.ThrustSLkN = preset.ThrustSLkN
		h.PowerGenKW = preset.PowerGenKW
		h.HeatRejectKW = preset.HeatRejectKW
	})
	p.turbSyncKey = ""
}

func (p *IDEPropertyGridPanel) turbineCustomizerRows(th *theme.Theme, it hardware.HardwareItem) []func(gtx layout.Context) layout.Dimensions {
	c := p.ctrl
	itemID := it.ID
	oemEngines := hardware.ByCategory(hardware.CategoryEngine)
	p.seedTurbineFromItem(it, oemEngines)

	est := hardware.EstimateCycleFromTurbineParams(p.turbParams)
	presetLabel := shortComponentName(it.Name)
	if len(oemEngines) > 0 {
		p.turbPresetIdx = clampInt(p.turbPresetIdx, 0, len(oemEngines)-1)
		presetLabel = fmt.Sprintf("%s (%d/%d)", shortComponentName(oemEngines[p.turbPresetIdx].Name), p.turbPresetIdx+1, len(oemEngines))
	}

	commitCycle := func() {
		_, _ = ApplyTurbineCycleToHardware(c, itemID, p.turbParams)
	}

	rows := []func(gtx layout.Context) layout.Dimensions{
		func(gtx layout.Context) layout.Dimensions {
			return components.FlyoutCategoryHeader(gtx, th, nil, "Turbine Customizer", true, nil)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowStepper(gtx, th, "OEM Preset", presetLabel, false,
				p.click("turb_preset_prev_"+itemID), p.click("turb_preset_next_"+itemID),
				func() {
					if len(oemEngines) == 0 {
						return
					}
					p.turbPresetIdx = (p.turbPresetIdx - 1 + len(oemEngines)) % len(oemEngines)
					p.applyTurbinePreset(itemID, oemEngines[p.turbPresetIdx])
				},
				func() {
					if len(oemEngines) == 0 {
						return
					}
					p.turbPresetIdx = (p.turbPresetIdx + 1) % len(oemEngines)
					p.applyTurbinePreset(itemID, oemEngines[p.turbPresetIdx])
				},
			)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.FlyoutCategoryHeader(gtx, th, nil, "General & Compression", true, nil)
		},
		func(gtx layout.Context) layout.Dimensions {
			fl := p.slider("turb_diam_" + itemID)
			components.SetSliderNorm(fl, p.turbParams.DiameterM, 0.25, 3.50)
			d, ch := components.FlyoutSliderRow(gtx, th, "Diameter (m)", fmt.Sprintf("%.2f m", p.turbParams.DiameterM), fl)
			if ch {
				p.turbParams.DiameterM = components.SliderValue(fl, 0.25, 3.50)
				commitCycle()
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			fl := p.slider("turb_bpr_" + itemID)
			components.SetSliderNorm(fl, p.turbParams.BPR, 0.0, 12.0)
			d, ch := components.FlyoutSliderRow(gtx, th, "Bypass Ratio", fmt.Sprintf("%.2f", p.turbParams.BPR), fl)
			if ch {
				p.turbParams.BPR = components.SliderValue(fl, 0.0, 12.0)
				commitCycle()
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			fl := p.slider("turb_lpc_" + itemID)
			components.SetSliderNorm(fl, float64(p.turbParams.LPCStages), 1.0, 6.0)
			d, ch := components.FlyoutSliderRow(gtx, th, "LPC Stages", fmt.Sprintf("%d", p.turbParams.LPCStages), fl)
			if ch {
				p.turbParams.LPCStages = int(math.Round(components.SliderValue(fl, 1.0, 6.0)))
				commitCycle()
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			fl := p.slider("turb_hpc_" + itemID)
			components.SetSliderNorm(fl, float64(p.turbParams.HPCStages), 1.0, 14.0)
			d, ch := components.FlyoutSliderRow(gtx, th, "HPC Stages", fmt.Sprintf("%d", p.turbParams.HPCStages), fl)
			if ch {
				p.turbParams.HPCStages = int(math.Round(components.SliderValue(fl, 1.0, 14.0)))
				commitCycle()
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.FlyoutCategoryHeader(gtx, th, nil, "Combustor & Turbine", true, nil)
		},
		func(gtx layout.Context) layout.Dimensions {
			fl := p.slider("turb_t4_" + itemID)
			components.SetSliderNorm(fl, p.turbParams.CombustorTempK, 1050.0, 2250.0)
			d, ch := components.FlyoutSliderRow(gtx, th, "Combustor Temp (K)", fmt.Sprintf("%.0f K", p.turbParams.CombustorTempK), fl)
			if ch {
				p.turbParams.CombustorTempK = components.SliderValue(fl, 1050.0, 2250.0)
				commitCycle()
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			fl := p.slider("turb_idle_" + itemID)
			components.SetSliderNorm(fl, p.turbIdleThrottle, 0.10, 0.50)
			d, ch := components.FlyoutSliderRow(gtx, th, "Idle Throttle", fmt.Sprintf("%.2f", p.turbIdleThrottle), fl)
			if ch {
				p.turbIdleThrottle = components.SliderValue(fl, 0.10, 0.50)
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			fl := p.slider("turb_hpt_" + itemID)
			components.SetSliderNorm(fl, p.turbHPTPR, 0.15, 0.60)
			d, ch := components.FlyoutSliderRow(gtx, th, "HPT PR", fmt.Sprintf("%.2f", p.turbHPTPR), fl)
			if ch {
				p.turbHPTPR = components.SliderValue(fl, 0.15, 0.60)
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			fl := p.slider("turb_lpt_" + itemID)
			components.SetSliderNorm(fl, p.turbLPTPR, 0.15, 0.65)
			d, ch := components.FlyoutSliderRow(gtx, th, "LPT PR", fmt.Sprintf("%.2f", p.turbLPTPR), fl)
			if ch {
				p.turbLPTPR = components.SliderValue(fl, 0.15, 0.65)
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.FlyoutCategoryHeader(gtx, th, nil, "Utility Drive & Afterburner", true, nil)
		},
		func(gtx layout.Context) layout.Dimensions {
			fl := p.slider("turb_hyd_" + itemID)
			components.SetSliderNorm(fl, p.turbHydraulic, 0.0, 1.0)
			d, ch := components.FlyoutSliderRow(gtx, th, "Hydraulic", fmt.Sprintf("%.2f", p.turbHydraulic), fl)
			if ch {
				p.turbHydraulic = components.SliderValue(fl, 0.0, 1.0)
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			fl := p.slider("turb_alt_" + itemID)
			components.SetSliderNorm(fl, p.turbAlternator, 0.0, 1.0)
			d, ch := components.FlyoutSliderRow(gtx, th, "Alternator", fmt.Sprintf("%.2f", p.turbAlternator), fl)
			if ch {
				p.turbAlternator = components.SliderValue(fl, 0.0, 1.0)
				c.UpdateHardwareItem(itemID, func(h *hardware.HardwareItem) {
					h.PowerGenKW = 20.0 + p.turbAlternator*120.0
				})
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowToggle(gtx, th, "Afterburner Enable", p.turbParams.Afterburner, false, p.click("turb_ab_en_"+itemID), func() {
				p.turbParams.Afterburner = !p.turbParams.Afterburner
				commitCycle()
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			fl := p.slider("turb_ab_t7_" + itemID)
			components.SetSliderNorm(fl, p.turbParams.ABTempK, 1550.0, 2400.0)
			d, ch := components.FlyoutSliderRow(gtx, th, "AB Temp (K)", fmt.Sprintf("%.0f K", p.turbParams.ABTempK), fl)
			if ch {
				p.turbParams.ABTempK = components.SliderValue(fl, 1550.0, 2400.0)
				commitCycle()
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			fl := p.slider("turb_ab_far_" + itemID)
			components.SetSliderNorm(fl, p.turbABFAR, 0.020, 0.120)
			d, ch := components.FlyoutSliderRow(gtx, th, "AB FAR", fmt.Sprintf("%.3f", p.turbABFAR), fl)
			if ch {
				p.turbABFAR = components.SliderValue(fl, 0.020, 0.120)
			}
			return d
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.FlyoutCategoryHeader(gtx, th, nil, "Live Cycle Output", true, nil)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Dry / AB Thrust", fmt.Sprintf("%.1f / %.1f kN", est.DryThrustKN, est.ABThrustKN), false)
		},
		func(gtx layout.Context) layout.Dimensions {
			abTSFC := "—"
			if p.turbParams.Afterburner && est.TSFCAB > 0 {
				abTSFC = fmt.Sprintf("%.1f", est.TSFCAB)
			}
			return components.PropRowText(gtx, th, "TSFC (Dry / AB)", fmt.Sprintf("%.1f / %s g/kN·s", est.TSFCDry, abTSFC), true)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "OPR / Mass Flow", fmt.Sprintf("%.1f / %.1f kg/s", est.OPR, est.MassFlowKgS), false)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Est. Dry Mass", fmt.Sprintf("%.0f kg", est.DryMassKg), true)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Size (L × W × H)", fmt.Sprintf("%.2f × %.2f × %.2f m", est.LengthM, p.turbParams.DiameterM, p.turbParams.DiameterM), false)
		},
	}
	return rows
}

// EditWingStation mutates a single spanwise station of wing wIdx with single
// Undo support and recalculates aerodynamic reference geometry.
func EditWingStation(ctrl *app.Controller, wIdx, sIdx int, field string, mut func(*model.WingSection)) bool {
	if ctrl == nil || mut == nil {
		return false
	}
	cur := ctrl.Store.Snapshot()
	if cur == nil || wIdx < 0 || wIdx >= len(cur.Geometry.Wings) {
		return false
	}
	orig := cloneWingSpec(cur.Geometry.Wings[wIdx])
	if sIdx < 0 || sIdx >= len(orig.Sections) {
		return false
	}
	next := cloneWingSpec(orig)
	mut(&next.Sections[sIdx])
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("wing-sta-%d-%d-%s", wIdx, sIdx, field),
		Desc:  fmt.Sprintf("Edit %s Station %d %s", orig.Name, sIdx+1, field),
		Paths: []string{"geometry.wings", "ref"},
		DoFn: func(m *model.AircraftModel) error {
			if wIdx < len(m.Geometry.Wings) {
				m.Geometry.Wings[wIdx] = cloneWingSpec(next)
			}
			app.RecomputeReferenceGeom(m)
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if wIdx < len(m.Geometry.Wings) {
				m.Geometry.Wings[wIdx] = cloneWingSpec(orig)
			}
			app.RecomputeReferenceGeom(m)
			return nil
		},
	}
	if err := ctrl.CommitEditInteractive(cmd); err != nil {
		return false
	}
	ctrl.RebuildScene()
	return true
}

// RemoveWingStation deletes spanwise station sIdx from wing wIdx when more than
// 2 stations exist, preserving single Undo and recomputing reference geometry.
func RemoveWingStation(ctrl *app.Controller, wIdx, sIdx int) bool {
	if ctrl == nil {
		return false
	}
	cur := ctrl.Store.Snapshot()
	if cur == nil || wIdx < 0 || wIdx >= len(cur.Geometry.Wings) {
		return false
	}
	orig := cloneWingSpec(cur.Geometry.Wings[wIdx])
	if len(orig.Sections) <= 2 || sIdx < 0 || sIdx >= len(orig.Sections) {
		return false
	}
	next := cloneWingSpec(orig)
	next.Sections = append(next.Sections[:sIdx], next.Sections[sIdx+1:]...)
	if len(next.Sections) > 0 && sIdx == 0 {
		next.Sections[0].SpanY = 0
	}
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("wing-sta-rm-%d-%d", wIdx, sIdx),
		Desc:  fmt.Sprintf("Remove %s Station %d", orig.Name, sIdx+1),
		Paths: []string{"geometry.wings", "ref"},
		DoFn: func(m *model.AircraftModel) error {
			if wIdx < len(m.Geometry.Wings) {
				m.Geometry.Wings[wIdx] = cloneWingSpec(next)
			}
			app.RecomputeReferenceGeom(m)
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if wIdx < len(m.Geometry.Wings) {
				m.Geometry.Wings[wIdx] = cloneWingSpec(orig)
			}
			app.RecomputeReferenceGeom(m)
			return nil
		},
	}
	if err := ctrl.CommitEditInteractive(cmd); err != nil {
		return false
	}
	ctrl.ActiveWingStation = clampInt(sIdx, 0, len(next.Sections)-1)
	ctrl.RebuildScene()
	return true
}
