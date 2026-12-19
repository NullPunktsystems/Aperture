package panels

import (
	"errors"
	"fmt"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/op/paint"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/santokki/widget"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/appbase"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/filedialog"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"math"
	"path/filepath"
	"strings"
	"time"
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
			return components.PropRowStepperEditable(gtx, th, "Position X", fmt.Sprintf("%.3f m", it.PositionCAD.X), false,
				p.click("hw_dec_x_"+itemID), p.click("hw_inc_x_"+itemID),
				it.PositionCAD.X, -50.0, 50.0, it.PositionCAD.X, "m",
				func() { c.MoveHardware(itemID, math3d.Vec3{X: -0.001}) },
				func() { c.MoveHardware(itemID, math3d.Vec3{X: 0.001}) },
				func(v float64) {
					if d := v - it.PositionCAD.X; math.Abs(d) > 1e-6 {
						c.MoveHardware(itemID, math3d.Vec3{X: d})
					}
				},
			)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowStepperEditable(gtx, th, "Position Y", fmt.Sprintf("%.3f m", it.PositionCAD.Y), true,
				p.click("hw_dec_y_"+itemID), p.click("hw_inc_y_"+itemID),
				it.PositionCAD.Y, -50.0, 50.0, it.PositionCAD.Y, "m",
				func() { c.MoveHardware(itemID, math3d.Vec3{Y: -0.001}) },
				func() { c.MoveHardware(itemID, math3d.Vec3{Y: 0.001}) },
				func(v float64) {
					if d := v - it.PositionCAD.Y; math.Abs(d) > 1e-6 {
						c.MoveHardware(itemID, math3d.Vec3{Y: d})
					}
				},
			)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowStepperEditable(gtx, th, "Position Z", fmt.Sprintf("%.3f m", it.PositionCAD.Z), false,
				p.click("hw_dec_z_"+itemID), p.click("hw_inc_z_"+itemID),
				it.PositionCAD.Z, -50.0, 50.0, it.PositionCAD.Z, "m",
				func() { c.MoveHardware(itemID, math3d.Vec3{Z: -0.001}) },
				func() { c.MoveHardware(itemID, math3d.Vec3{Z: 0.001}) },
				func(v float64) {
					if d := v - it.PositionCAD.Z; math.Abs(d) > 1e-6 {
						c.MoveHardware(itemID, math3d.Vec3{Z: d})
					}
				},
			)
		},
		func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.PropCategoryHeader(gtx, th, nil, "Scale & Dimensions", true, nil)
			})
		},
		p.flyoutSliderRowPreview(th, "sl_hw_len_"+itemID, "Length (X)", th.FormatLength(it.LengthM), it.LengthM, MinInspectorDimM, max(12.0, math.Ceil(it.LengthM/12.0)*12.0),
			func(v float64) {
				v = math.Max(MinInspectorDimM, v)
				p.previewHardwareEdit(itemID, func(h *hardware.HardwareItem) { h.LengthM = v })
			},
			func(v float64) {
				if v = math.Max(MinInspectorDimM, v); math.Abs(v-it.LengthM) > 1e-5 {
					c.UpdateHardwareItem(itemID, func(h *hardware.HardwareItem) { h.LengthM = v })
				}
			},
		),
		p.flyoutSliderRowPreview(th, "sl_hw_wid_"+itemID, "Width (Y)", th.FormatLength(it.WidthM), it.WidthM, MinInspectorDimM, max(6.0, math.Ceil(it.WidthM/6.0)*6.0),
			func(v float64) {
				v = math.Max(MinInspectorDimM, v)
				p.previewHardwareEdit(itemID, func(h *hardware.HardwareItem) { h.WidthM = v })
			},
			func(v float64) {
				if v = math.Max(MinInspectorDimM, v); math.Abs(v-it.WidthM) > 1e-5 {
					c.UpdateHardwareItem(itemID, func(h *hardware.HardwareItem) { h.WidthM = v })
				}
			},
		),
		p.flyoutSliderRowPreview(th, "sl_hw_hgt_"+itemID, "Height (Z)", th.FormatLength(it.HeightM), it.HeightM, MinInspectorDimM, max(6.0, math.Ceil(it.HeightM/6.0)*6.0),
			func(v float64) {
				v = math.Max(MinInspectorDimM, v)
				p.previewHardwareEdit(itemID, func(h *hardware.HardwareItem) { h.HeightM = v })
			},
			func(v float64) {
				if v = math.Max(MinInspectorDimM, v); math.Abs(v-it.HeightM) > 1e-5 {
					c.UpdateHardwareItem(itemID, func(h *hardware.HardwareItem) { h.HeightM = v })
				}
			},
		),
		func(gtx layout.Context) layout.Dimensions {
			baseLen := 1.0
			if ent, ok := hardware.Lookup(it.CatalogID); ok && ent.LengthM > MinInspectorDimM {
				baseLen = ent.LengthM
			}
			curScale := clampF64(it.LengthM/baseLen, 0.05, 3.0)
			return p.flyoutSliderRowPreview(th, "sl_hw_scale_"+itemID, "Scale All", fmt.Sprintf("%.0f%%", curScale*100.0), curScale*100.0, 5.0, 300.0,
				func(v float64) {
					if ratio := (v / 100.0) / math.Max(curScale, 1e-3); math.Abs(ratio-1.0) > 1e-3 {
						p.previewHardwareEdit(itemID, func(h *hardware.HardwareItem) {
							h.LengthM = math.Max(MinInspectorDimM, h.LengthM*ratio)
							h.WidthM = math.Max(MinInspectorDimM, h.WidthM*ratio)
							h.HeightM = math.Max(MinInspectorDimM, h.HeightM*ratio)
						})
					}
				},
				func(v float64) {
					if ratio := (v / 100.0) / math.Max(curScale, 1e-3); math.Abs(ratio-1.0) > 1e-3 {
						c.UpdateHardwareItem(itemID, func(h *hardware.HardwareItem) {
							h.LengthM = math.Max(MinInspectorDimM, h.LengthM*ratio)
							h.WidthM = math.Max(MinInspectorDimM, h.WidthM*ratio)
							h.HeightM = math.Max(MinInspectorDimM, h.HeightM*ratio)
						})
					}
				},
			)(gtx)
		},
		func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.PropCategoryHeader(gtx, th, nil, "Rotation (Euler XYZ)", true, nil)
			})
		},
	)
	rowFns = append(rowFns, p.rotationRowsPreview(th, "hw_"+itemID, it.RotationDeg,
		func(next math3d.Vec3) {
			p.previewHardwareEdit(itemID, func(h *hardware.HardwareItem) { h.RotationDeg = next })
		},
		func(next math3d.Vec3) {
			c.SetHardwareRotation(itemID, next)
		},
	)...)
	if it.FuelCapacityKg > 0 {
		rowFns = append(rowFns, func(gtx layout.Context) layout.Dimensions {
			fl := p.slider("sl_hw_fuel_" + itemID)
			dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Fuel Level", fmt.Sprintf("%.0f%%", fuelFrac*100.0), fl, fuelFrac*100.0, 0, 100)
			if ev.DragEnd {
				c.SetPreviewHardware(nil)
				c.SetHardwareFuelFraction(ev.Value / 100.0)
			} else if ev.Changed && ev.Dragging {
				if hw := c.ActiveHardwareSnapshot(); hw != nil {
					frac := clampF64(ev.Value/100.0, 0, 1)
					hw.FuelFraction = frac
					for i := range hw.Items {
						hw.Items[i].FuelFraction = frac
					}
					c.SetPreviewHardware(hw)
				}
			}
			return dims
		})
	}
	rowFns = append(rowFns,
		func(gtx layout.Context) layout.Dimensions {
			maxDry := 50.0
			if it.DryMassKg > 25.0 {
				maxDry = it.DryMassKg * 2.0
			}
			fl := p.slider("sl_hw_drymass_" + itemID)
			dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Dry Mass", fmt.Sprintf("%.3f kg (x%.0f)", it.DryMassKg, cnt), fl, it.DryMassKg, 0.001, maxDry)
			if ev.DragEnd {
				c.SetPreviewHardware(nil)
				c.SetHardwareDryMass(itemID, ev.Value)
			} else if ev.Changed && ev.Dragging {
				if hw := c.ActiveHardwareSnapshot(); hw != nil {
					if h := hw.Find(itemID); h != nil {
						h.DryMassKg = math.Max(0.001, ev.Value)
						c.SetPreviewHardware(hw)
					}
				}
			}
			return dims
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
			return layout.Inset{Top: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.PropCategoryHeader(gtx, th, nil, "Built-Up Mass, CG & Packaging", true, nil)
			})
		},
	)
	rowFns = append(rowFns, p.builtUpMassRows(th)...)

	dims := p.list.Layout(gtx, len(rowFns), func(gtx layout.Context, i int) layout.Dimensions {
		return layout.Inset{Right: unit.Dp(6)}.Layout(gtx, rowFns[i])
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
			return layout.Inset{Top: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.PropCategoryHeader(gtx, th, nil, "Custom CAD Mesh (.STL / .OBJ)", true, nil)
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			p.cadMeshPickMu.Lock()
			if p.cadMeshPendingPath != "" && (p.cadMeshPendingItem == "" || p.cadMeshPendingItem == itemID) {
				p.cadMeshEd.SetText(p.cadMeshPendingPath)
				p.cadMeshPendingPath = ""
				p.cadMeshPendingItem = ""
			}
			if p.cadMeshPendingErr != "" {
				p.cadMeshStatus = p.cadMeshPendingErr
				p.cadMeshPendingErr = ""
			}
			p.cadMeshPickMu.Unlock()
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
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								return layout.Stack{}.Layout(gtx,
									layout.Expanded(func(gtx layout.Context) layout.Dimensions {
										sz := gtx.Constraints.Min
										paint.FillShape(gtx.Ops, th.Pal.BgElevated, clip.Rect{Max: sz}.Op())
										paint.FillShape(gtx.Ops, th.Pal.BorderStrong, clip.Stroke{
											Path:  clip.Rect{Max: sz}.Path(),
											Width: 1,
										}.Op())
										return layout.Dimensions{Size: sz}
									}),
									layout.Stacked(func(gtx layout.Context) layout.Dimensions {
										return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(6), Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
											ed := panelEditor(th, &p.cadMeshEd, "/path/to/engine.stl or .obj")
											ed.TextSize = unit.Sp(12)
											ed.Color = th.Pal.TextPrimary
											ed.HintColor = th.Pal.TextMuted
											return ed.Layout(gtx)
										})
									}),
								)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return layout.Inset{Left: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return components.Button(gtx, th, p.click("hw_cad_browse_"+itemID), "Browse...", components.ButtonSecondary, components.ButtonCompact, false, func() {
										targetItem := itemID
										go func() {
											picked, err := pickOpenFile("Select Custom Hardware Mesh", "3D Mesh (*.stl *.obj)", "*.stl *.obj")
											if err != nil {
												if errors.Is(err, filedialog.ErrCanceled) {
													return
												}
												p.cadMeshPickMu.Lock()
												p.cadMeshPendingErr = fmt.Sprintf("Browse error: %v", err)
												p.cadMeshPickMu.Unlock()
												c.PushToast(appbase.ToastError, fmt.Sprintf("Mesh picker failed: %v", err), 4*time.Second)
												return
											}
											if strings.TrimSpace(picked) == "" {
												return
											}
											p.cadMeshPickMu.Lock()
											p.cadMeshPendingPath = picked
											p.cadMeshPendingItem = targetItem
											p.cadMeshPickMu.Unlock()
											c.MarkDirty(app.DirtyLayout)
										}()
									})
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
							lbl := panelLabel(th, p.cadMeshStatus)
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
			dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Fuel Fraction", fmt.Sprintf("%.0f%%", fuelFrac*100.0), fl, fuelFrac*100.0, 0, 100)
			if ev.Changed || ev.DragEnd {
				c.SetHardwareFuelFraction(ev.Value / 100.0)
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
	alt := 0.40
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
		if entry.AlternatorLoad > 0 {
			alt = entry.AlternatorLoad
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
	p.turbAlternator = clampF64(alt, 0.0, 1.0)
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
			return components.CategoryHeader(gtx, th, nil, "Turbine Customizer", true, nil)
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
			return components.CategoryHeader(gtx, th, nil, "General & Compression", true, nil)
		},
		p.flyoutSliderRow(th, "turb_diam_"+itemID, "Diameter (m)", fmt.Sprintf("%.2f m", p.turbParams.DiameterM), p.turbParams.DiameterM, 0.25, 3.50, func(v float64) { p.turbParams.DiameterM = v; commitCycle() }),
		p.flyoutSliderRow(th, "turb_bpr_"+itemID, "Bypass Ratio", fmt.Sprintf("%.2f", p.turbParams.BPR), p.turbParams.BPR, 0.0, 12.0, func(v float64) { p.turbParams.BPR = v; commitCycle() }),
		p.flyoutSliderRow(th, "turb_lpc_"+itemID, "LPC Stages", fmt.Sprintf("%d", p.turbParams.LPCStages), float64(p.turbParams.LPCStages), 1.0, 6.0, func(v float64) { p.turbParams.LPCStages = int(math.Round(v)); commitCycle() }),
		p.flyoutSliderRow(th, "turb_hpc_"+itemID, "HPC Stages", fmt.Sprintf("%d", p.turbParams.HPCStages), float64(p.turbParams.HPCStages), 1.0, 14.0, func(v float64) { p.turbParams.HPCStages = int(math.Round(v)); commitCycle() }),
		func(gtx layout.Context) layout.Dimensions {
			return components.CategoryHeader(gtx, th, nil, "Combustor & Turbine", true, nil)
		},
		p.flyoutSliderRow(th, "turb_t4_"+itemID, "Combustor Temp (K)", fmt.Sprintf("%.0f K", p.turbParams.CombustorTempK), p.turbParams.CombustorTempK, 1050.0, 2250.0, func(v float64) { p.turbParams.CombustorTempK = v; commitCycle() }),
		func(gtx layout.Context) layout.Dimensions {
			return components.CategoryHeader(gtx, th, nil, "Utility Drive & Afterburner", true, nil)
		},
		p.flyoutSliderRow(th, "turb_alt_"+itemID, "Alternator", fmt.Sprintf("%.2f", p.turbAlternator), p.turbAlternator, 0.0, 1.0, func(v float64) {
			p.turbAlternator = v
			c.UpdateHardwareItem(itemID, func(h *hardware.HardwareItem) { h.PowerGenKW = 20.0 + p.turbAlternator*120.0 })
		}),
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowToggle(gtx, th, "Afterburner Enable", p.turbParams.Afterburner, false, p.click("turb_ab_en_"+itemID), func() {
				p.turbParams.Afterburner = !p.turbParams.Afterburner
				commitCycle()
			})
		},
		p.flyoutSliderRow(th, "turb_ab_t7_"+itemID, "AB Temp (K)", fmt.Sprintf("%.0f K", p.turbParams.ABTempK), p.turbParams.ABTempK, 1550.0, 2400.0, func(v float64) { p.turbParams.ABTempK = v; commitCycle() }),
		func(gtx layout.Context) layout.Dimensions {
			return components.CategoryHeader(gtx, th, nil, "Live Cycle Output", true, nil)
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
