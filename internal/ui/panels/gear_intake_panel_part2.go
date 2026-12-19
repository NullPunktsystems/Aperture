package panels

import (
	"fmt"
	"math"

	"github.com/NullPunktsystems/santokki/font"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/santokki/widget"

	"github.com/NullPunktsystems/Aperture/pkg/geom/intake"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

// Layout renders the Wave 6 F4 Landing Gear, Air Intakes/S-Ducts/Nozzles, and
// Propulsion Installation Drag panel.
func (p *GearIntakePanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	if th == nil {
		return layout.Dimensions{}
	}
	p.ensureInit()

	if p.ctrl != nil && p.ctrl.Store != nil {
		if m := p.ctrl.Store.Snapshot(); m != nil {
			p.mu.RLock()
			prevRev := p.lastModelRev
			p.mu.RUnlock()
			if m.Revision != prevRev {
				p.mu.Lock()
				p.lastModelRev = m.Revision
				p.mu.Unlock()
				p.RecomputeAsync()
			}
		}
	}

	snap := p.Snapshot()
	sections := []layout.Widget{
		func(gtx layout.Context) layout.Dimensions { return p.layoutLandingGearCard(gtx, th, snap) },
		func(gtx layout.Context) layout.Dimensions { return p.layoutIntakeNozzleCard(gtx, th, snap) },
		func(gtx layout.Context) layout.Dimensions { return p.layoutInstallDragCard(gtx, th, snap) },
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.DockHeader(gtx, th, "Landing Gear, Intakes & Installation Drag", func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						badgeTxt, tone := "READY", components.ToneNominal
						if snap.Busy {
							badgeTxt, tone = "SOLVING", components.ToneAccent
						} else if snap.LastError != "" {
							badgeTxt, tone = "CHECK", components.ToneCaution
						} else if snap.GroundHandling != nil && !snap.GroundHandling.Pass {
							badgeTxt, tone = "GROUND WARN", components.ToneCaution
						}
						return layout.Inset{Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return components.Badge(gtx, th, badgeTxt, tone)
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							on := p.ShowLandingGear()
							return components.ToolButton(gtx, th, &p.togShowGear3D, "3D Gear", on, func() {
								p.SetShowLandingGear(!on)
							})
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							on := p.ShowIntakes()
							return components.ToolButton(gtx, th, &p.togShowIntakes3D, "3D Intakes", on, func() {
								p.SetShowIntakes(!on)
							})
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.Button(gtx, th, &p.btnReset, "Reset", components.ButtonGhost, components.ButtonCompact, false, func() {
							p.mu.Lock()
							p.resetDefaultsLocked()
							p.mu.Unlock()
							p.syncToControllerAndNotify()
							p.RecomputeAsync()
						})
					}),
				)
			})
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return panelScrollList(gtx, th, &p.scrollList, len(sections), func(gtx layout.Context, idx int) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10), Top: unit.Dp(6), Bottom: unit.Dp(6)}.Layout(gtx, sections[idx])
			})
		}),
	)
}

func rigidSlider(
	th *theme.Theme,
	label, valStr string,
	fl *widget.Float,
	val, lo, hi float64,
	bottomDp unit.Dp,
	onChange func(float64),
) layout.FlexChild {
	return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, label, valStr, fl, val, lo, hi)
		if ev.Changed && onChange != nil {
			onChange(ev.Value)
		}
		return layout.Inset{Bottom: bottomDp}.Layout(gtx, func(layout.Context) layout.Dimensions { return dims })
	})
}

func (p *GearIntakePanel) layoutLandingGearCard(gtx layout.Context, th *theme.Theme, snap GearIntakeEvalSnapshot) layout.Dimensions {
	p.mu.RLock()
	arrIdx, deploy := p.arrIdx, p.deployFrac
	strutLen, oleo, tireDiam, bayMM := p.strutLenM, p.oleoStrokeM, p.tireDiamM, p.bayMarginMM
	p.mu.RUnlock()

	return components.Card(gtx, th, "3D Landing Gear & Ground Handling", func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.SegmentedControl(gtx, th, gearArrLabels, arrIdx, p.arrClicks[:], components.SegmentedOpts{
						FullWidth: true, HeightDp: unit.Dp(24),
					}, func(idx int) {
						if idx >= 0 && idx < len(gearArrKinds) {
							p.SetArrangement(gearArrKinds[idx])
						}
					})
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							lbl, active := "Gear: DEPLOYED", true
							if deploy < 0.05 {
								lbl, active = "Gear: RETRACTED", false
							} else if deploy < 0.95 {
								lbl = fmt.Sprintf("Gear: TRANSIT %.0f%%", deploy*100.0)
							}
							return layout.Inset{Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return components.Button(gtx, th, &p.btnRetract, lbl, components.ButtonSecondary, components.ButtonCompact, active, func() {
									if deploy > 0.5 {
										p.SetGearDeployFrac(0.0)
									} else {
										p.SetGearDeployFrac(1.0)
									}
								}, components.ButtonOpts{AccentTint: true})
							})
						}),
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Deploy", fmt.Sprintf("%.0f%%", deploy*100.0), &p.slDeployFrac, deploy*100.0, 0.0, 100.0)
							if ev.Changed {
								p.SetGearDeployFrac(ev.Value / 100.0)
							}
							return dims
						}),
					)
				})
			}),
			rigidSlider(th, "Strut Length", fmt.Sprintf("%.2f m", strutLen), &p.slStrutLen, strutLen, 0.25, 2.40, unit.Dp(4), func(v float64) {
				p.SetGearDimensions(v, oleo, tireDiam, bayMM)
			}),
			rigidSlider(th, "Oleo Static Stroke", fmt.Sprintf("%.0f mm", oleo*1000.0), &p.slOleoStroke, oleo*1000.0, 20.0, 400.0, unit.Dp(4), func(v float64) {
				p.SetGearDimensions(strutLen, v/1000.0, tireDiam, bayMM)
			}),
			rigidSlider(th, "Tire Diameter", fmt.Sprintf("%.2f m", tireDiam), &p.slTireDiam, tireDiam, 0.15, 1.20, unit.Dp(4), func(v float64) {
				p.SetGearDimensions(strutLen, oleo, v, bayMM)
			}),
			rigidSlider(th, "Bay Wall Margin", fmt.Sprintf("%.0f mm", bayMM), &p.slBayMargin, bayMM, 5.0, 100.0, unit.Dp(8), func(v float64) {
				p.SetGearDimensions(strutLen, oleo, tireDiam, v)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return p.layoutGearKPIs(gtx, th, snap) }),
		)
	})
}

func (p *GearIntakePanel) layoutGearKPIs(gtx layout.Context, th *theme.Theme, snap GearIntakeEvalSnapshot) layout.Dimensions {
	tipVal, turnVal, auxVal, propVal := "n/a", "n/a", "n/a", "n/a"
	ghTone, ghBadge := components.ToneNeutral, "N/A"
	gh := snap.GroundHandling
	if gh == nil && snap.Wave6GearGround != nil {
		gh = snap.Wave6GearGround.GroundHandling
	}
	if gh != nil && gh.StaticReport != nil {
		sr := gh.StaticReport
		tipVal = fmt.Sprintf("%.1f deg (TS %.1f)", sr.TipbackAngleDeg, sr.TailStrikeAngleDeg)
		turnVal = fmt.Sprintf("%.1f deg (WB %.2f m)", sr.TurnoverAngleDeg, sr.WheelbaseM)
		auxVal = fmt.Sprintf("%.1f%% / %.1f%%", sr.AuxGearLoadPct, sr.MainGearLoadPct)
		propVal = fmt.Sprintf("%.2f m (comp %.2f)", sr.PropClearanceM, gh.CompressedPropClearanceM)
		if gh.Pass {
			ghTone, ghBadge = components.ToneNominal, "PASS"
		} else {
			ghTone, ghBadge = components.ToneCaution, "WARN"
		}
	}

	bayVal, bayBadge, bayTone := "Fixed / No Bay", "FIXED", components.ToneNeutral
	if snap.BayStowage != nil && len(snap.BayStowage.Checks) > 0 {
		bayVal = fmt.Sprintf("%.1f mm min", snap.BayStowage.MinClearanceMargin*1000.0)
		if snap.BayStowage.AllContained {
			bayBadge, bayTone = "STOWED", components.ToneNominal
		} else {
			bayBadge, bayTone = "CLASH", components.ToneCritical
		}
	}

	cgShiftVal := fmt.Sprintf("%d tris", snap.GearMeshPanels)
	if snap.MassShift != nil {
		cgShiftVal = fmt.Sprintf("dX %+.1f / dZ %+.1f mm", snap.MassShift.CoupledCGDeltaCAD.X*1000.0, snap.MassShift.CoupledCGDeltaCAD.Z*1000.0)
	}

	return components.KPIGrid(gtx, th, 3, []components.KPI{
		{Label: "Tipback / Tail-Strike", Value: tipVal, Badge: ghBadge, Tone: ghTone},
		{Label: "Turnover & Wheelbase", Value: turnVal},
		{Label: "Aux / Main Gear Load", Value: auxVal},
		{Label: "Propeller Clearance", Value: propVal},
		{Label: "Wheel-Bay Stowage", Value: bayVal, Badge: bayBadge, Tone: bayTone},
		{Label: "Retract CG Shift", Value: cgShiftVal, Badge: fmt.Sprintf("%d tris", snap.GearMeshPanels), Tone: components.ToneNeutral},
	})
}

func (p *GearIntakePanel) layoutIntakeNozzleCard(gtx layout.Context, th *theme.Theme, snap GearIntakeEvalSnapshot) layout.Dimensions {
	p.mu.RLock()
	inIdx, inSpec := p.inKindIdx, p.intakeSpec
	sdOn, sdSpec, diffIdx := p.sductEnabled, p.sductSpec, p.diffIdx
	nozIdx, nozSpec := p.nozIdx, p.nozzleSpec
	p.mu.RUnlock()

	hVal := inSpec.CaptureHeightM
	if hVal <= 0 {
		hVal = inSpec.CaptureWidthM
	}
	exitD := nozSpec.ExitDiameterM
	if exitD <= 0 {
		exitD = nozSpec.ThroatDiameterM
	}

	return components.Card(gtx, th, "Air Intakes, S-Ducts & Exhaust Nozzles", func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.SegmentedControl(gtx, th, intakeKindLabels, inIdx, p.inClicks[:], components.SegmentedOpts{
						FullWidth: true, HeightDp: unit.Dp(24),
					}, func(idx int) {
						if idx >= 0 && idx < len(intakeKinds) {
							p.SetIntakeKind(intakeKinds[idx])
						}
					})
				})
			}),
			rigidSlider(th, "Capture Width", fmt.Sprintf("%.2f m", inSpec.CaptureWidthM), &p.slCaptureW, inSpec.CaptureWidthM, 0.08, 1.80, unit.Dp(4), func(v float64) {
				p.mu.Lock()
				p.intakeSpec.CaptureWidthM = v
				if p.intakeSpec.Kind == intake.PitotIntake {
					p.intakeSpec.CaptureHeightM = v
				}
				p.mu.Unlock()
				p.syncToControllerAndNotify()
				p.RecomputeAsync()
			}),
			rigidSlider(th, "Capture Height", fmt.Sprintf("%.2f m", hVal), &p.slCaptureH, hVal, 0.05, 1.50, unit.Dp(4), func(v float64) {
				p.mu.Lock()
				p.intakeSpec.CaptureHeightM = v
				p.mu.Unlock()
				p.syncToControllerAndNotify()
				p.RecomputeAsync()
			}),
			rigidSlider(th, "Cowl Length", fmt.Sprintf("%.2f m", inSpec.LengthM), &p.slIntakeLen, inSpec.LengthM, 0.15, 2.50, unit.Dp(4), func(v float64) {
				p.mu.Lock()
				p.intakeSpec.LengthM = v
				p.mu.Unlock()
				p.syncToControllerAndNotify()
				p.RecomputeAsync()
			}),
			rigidSlider(th, "Highlight Lip Radius", fmt.Sprintf("%.1f mm", inSpec.LipRadiusM*1000.0), &p.slLipRadMM, inSpec.LipRadiusM*1000.0, 2.0, 60.0, unit.Dp(6), func(v float64) {
				p.mu.Lock()
				p.intakeSpec.LipRadiusM = v / 1000.0
				p.mu.Unlock()
				p.syncToControllerAndNotify()
				p.RecomputeAsync()
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							lbl := "S-Duct: OFF"
							if sdOn {
								lbl = "S-Duct: ON"
							}
							return layout.Inset{Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return components.Button(gtx, th, &p.btnSDuctTog, lbl, components.ButtonSecondary, components.ButtonCompact, sdOn, func() {
									p.mu.Lock()
									p.sductEnabled = !p.sductEnabled
									p.mu.Unlock()
									p.syncToControllerAndNotify()
									p.RecomputeAsync()
								}, components.ButtonOpts{AccentTint: true})
							})
						}),
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return components.SegmentedControl(gtx, th, sductDiffLabels, diffIdx, p.diffClicks[:], components.SegmentedOpts{
								FullWidth: true, HeightDp: unit.Dp(24),
							}, func(idx int) {
								if idx >= 0 && idx < len(sductDiffKinds) {
									p.mu.Lock()
									p.diffIdx = idx
									p.sductSpec.DiffusionSchedule = sductDiffKinds[idx]
									p.mu.Unlock()
									p.syncToControllerAndNotify()
									p.RecomputeAsync()
								}
							})
						}),
					)
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if !sdOn {
					return layout.Dimensions{}
				}
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					rigidSlider(th, "S-Duct Length", fmt.Sprintf("%.2f m", sdSpec.LengthM), &p.slSDuctLen, sdSpec.LengthM, 0.40, 4.00, unit.Dp(4), func(v float64) {
						p.mu.Lock()
						p.sductSpec.LengthM = v
						p.mu.Unlock()
						p.syncToControllerAndNotify()
						p.RecomputeAsync()
					}),
					rigidSlider(th, "S-Duct Offset Z", fmt.Sprintf("%+.2f m", sdSpec.OffsetZM), &p.slSDuctOffZ, sdSpec.OffsetZM, -0.80, 0.80, unit.Dp(6), func(v float64) {
						p.mu.Lock()
						p.sductSpec.OffsetZM = v
						p.mu.Unlock()
						p.syncToControllerAndNotify()
						p.RecomputeAsync()
					}),
				)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.SegmentedControl(gtx, th, nozzleKindLabels, nozIdx, p.nozClicks[:], components.SegmentedOpts{
						FullWidth: true, HeightDp: unit.Dp(24),
					}, func(idx int) {
						if idx >= 0 && idx < len(nozzleKinds) {
							p.SetNozzleKind(nozzleKinds[idx])
						}
					})
				})
			}),
			rigidSlider(th, "Nozzle Throat D", fmt.Sprintf("%.2f m", nozSpec.ThroatDiameterM), &p.slNozThroat, nozSpec.ThroatDiameterM, 0.12, 1.20, unit.Dp(4), func(v float64) {
				p.mu.Lock()
				p.nozzleSpec.ThroatDiameterM = v
				if p.nozzleSpec.InletDiameterM < v+0.02 {
					p.nozzleSpec.InletDiameterM = v + 0.06
				}
				if p.nozzleSpec.Kind == intake.ConvergentNozzle {
					p.nozzleSpec.ExitDiameterM = v
				} else if p.nozzleSpec.ExitDiameterM < v {
					p.nozzleSpec.ExitDiameterM = v * 1.15
				}
				if p.nozzleSpec.OuterExitDiameterM < p.nozzleSpec.ExitDiameterM+0.02 {
					p.nozzleSpec.OuterExitDiameterM = p.nozzleSpec.ExitDiameterM + 0.04
				}
				if p.nozzleSpec.OuterNacelleDiameterM < p.nozzleSpec.OuterExitDiameterM+0.02 {
					p.nozzleSpec.OuterNacelleDiameterM = p.nozzleSpec.OuterExitDiameterM + 0.12
				}
				p.mu.Unlock()
				p.syncToControllerAndNotify()
				p.RecomputeAsync()
			}),
			rigidSlider(th, "Nozzle Exit D", fmt.Sprintf("%.2f m", exitD), &p.slNozExit, exitD, 0.12, 1.40, unit.Dp(8), func(v float64) {
				p.mu.Lock()
				if p.nozzleSpec.Kind == intake.ConvergentNozzle {
					p.nozzleSpec.ThroatDiameterM = v
					p.nozzleSpec.ExitDiameterM = v
				} else {
					p.nozzleSpec.ExitDiameterM = math.Max(p.nozzleSpec.ThroatDiameterM, v)
				}
				if p.nozzleSpec.OuterExitDiameterM < p.nozzleSpec.ExitDiameterM+0.02 {
					p.nozzleSpec.OuterExitDiameterM = p.nozzleSpec.ExitDiameterM + 0.04
				}
				if p.nozzleSpec.OuterNacelleDiameterM < p.nozzleSpec.OuterExitDiameterM+0.02 {
					p.nozzleSpec.OuterNacelleDiameterM = p.nozzleSpec.OuterExitDiameterM + 0.12
				}
				p.mu.Unlock()
				p.syncToControllerAndNotify()
				p.RecomputeAsync()
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return p.layoutIntakeNozzleKPIs(gtx, th, snap) }),
		)
	})
}

func (p *GearIntakePanel) layoutIntakeNozzleKPIs(gtx layout.Context, th *theme.Theme, snap GearIntakeEvalSnapshot) layout.Dimensions {
	etaRVal, etaBadge, etaTone := "n/a", "N/A", components.ToneNeutral
	if snap.InstallDrag != nil && snap.InstallDrag.InletRecovery != nil {
		rec := snap.InstallDrag.InletRecovery
		etaRVal = fmt.Sprintf("%.3f (Dean %.0f)", rec.EtaR, rec.DeanNumber)
		if rec.EtaR >= 0.94 {
			etaBadge, etaTone = "HIGH", components.ToneNominal
		} else if rec.EtaR >= 0.85 {
			etaBadge, etaTone = "MOD", components.ToneCaution
		} else {
			etaBadge, etaTone = "LOW", components.ToneCritical
		}
	}

	inAreaVal, inTris := "n/a", 0
	if snap.EvaluatedIntake != nil {
		inAreaVal = fmt.Sprintf("Ac %.3f / At %.3f m^2", snap.EvaluatedIntake.CaptureAreaM2, snap.EvaluatedIntake.ThroatAreaM2)
		if snap.EvaluatedIntake.ShellMesh != nil {
			inTris = len(snap.EvaluatedIntake.ShellMesh.Faces)
		}
	}

	sdVal := "Disabled"
	if snap.EvaluatedSDuct != nil {
		sdVal = fmt.Sprintf("DR %.2f | Rmin %.2f m", snap.EvaluatedSDuct.DiffusionRatio, snap.EvaluatedSDuct.MinBendRadiusM)
	}

	nozVal := "n/a"
	if snap.EvaluatedNozzle != nil {
		nozVal = fmt.Sprintf("Ae/At %.2f | BT %.1f deg", snap.EvaluatedNozzle.ExpansionRatio, snap.EvaluatedNozzle.BoattailAngleDeg)
	}

	return components.KPIGrid(gtx, th, 2, []components.KPI{
		{Label: "Total Pressure Recovery", Value: etaRVal, Badge: etaBadge, Tone: etaTone},
		{Label: "Intake Capture / Throat", Value: inAreaVal, Badge: fmt.Sprintf("%d tris", inTris), Tone: components.ToneNeutral},
		{Label: "S-Duct Diffusion & Bend", Value: sdVal},
		{Label: "Nozzle Expansion & Boattail", Value: nozVal},
	})
}

func (p *GearIntakePanel) layoutInstallDragCard(gtx layout.Context, th *theme.Theme, snap GearIntakeEvalSnapshot) layout.Dimensions {
	p.mu.RLock()
	mach, mfr, npr := p.flightMach, p.massFlowRatio, p.jetNPR
	coolIdx, heatKW, cowlFlap := p.coolIdx, p.coolHeatKW, p.cowlFlapDeg
	p.mu.RUnlock()

	var totCD, gearCD, spillCD, nozCD, coolCD, meredithN float64
	if d := snap.InstallDrag; d != nil {
		totCD = d.TotalDeltaCD0
		if d.Gear != nil {
			gearCD = d.Gear.TotalDeltaCD0
		}
		if d.Spillage != nil {
			spillCD = d.Spillage.DeltaCDSpillage
		}
		if d.Nozzle != nil {
			nozCD = d.Nozzle.DeltaCDNozzle
		}
		if d.Cooling != nil {
			coolCD = d.Cooling.DeltaCDCooling
			meredithN = d.Cooling.MeredithThrustRecoveryN
		}
	}

	headers := []string{"Source", "dCD0", "Counts", "Share", "Notes"}
	weights := []float32{0.24, 0.16, 0.14, 0.14, 0.32}
	pct := func(v float64) string {
		if totCD <= 1e-9 {
			return "0%"
		}
		return fmt.Sprintf("%.1f%%", 100.0*v/totCD)
	}
	rows := [][]components.TableCell{
		{{Text: "Landing Gear"}, {Text: fmt.Sprintf("%.5f", gearCD)}, {Text: fmt.Sprintf("%.1f", gearCD*1e4)}, {Text: pct(gearCD)}, {Text: fmt.Sprintf("Deploy %.0f%%", snap.GearDeployFrac*100.0)}},
		{{Text: "Intake Spillage"}, {Text: fmt.Sprintf("%.5f", spillCD)}, {Text: fmt.Sprintf("%.1f", spillCD*1e4)}, {Text: pct(spillCD)}, {Text: fmt.Sprintf("MFR %.2f", mfr)}},
		{{Text: "Nozzle Boattail/Base"}, {Text: fmt.Sprintf("%.5f", nozCD)}, {Text: fmt.Sprintf("%.1f", nozCD*1e4)}, {Text: pct(nozCD)}, {Text: fmt.Sprintf("NPR %.2f", npr)}},
		{{Text: "Cooling System"}, {Text: fmt.Sprintf("%.5f", coolCD)}, {Text: fmt.Sprintf("%.1f", coolCD*1e4)}, {Text: pct(coolCD)}, {Text: fmt.Sprintf("Meredith %.0f N", meredithN)}},
		{{Text: "Total Installation"}, {Text: fmt.Sprintf("%.5f", totCD)}, {Text: fmt.Sprintf("%.1f cts", totCD*1e4), IsBadge: true, Tone: components.ToneAccent}, {Text: "100%"}, {Text: fmt.Sprintf("SRef %.2f m^2", snap.SRefM2)}},
	}

	return components.Card(gtx, th, "Propulsion Installation Drag Breakdown (dCD0_inst)", func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			rigidSlider(th, "Flight Mach", fmt.Sprintf("M %.2f", mach), &p.slMach, mach, 0.08, 2.20, unit.Dp(4), func(v float64) {
				p.SetFlightCondition(v, mfr, npr)
			}),
			rigidSlider(th, "Mass Flow Ratio", fmt.Sprintf("%.2f", mfr), &p.slMFR, mfr, 0.40, 1.05, unit.Dp(4), func(v float64) {
				p.SetFlightCondition(mach, v, npr)
			}),
			rigidSlider(th, "Nozzle Pressure Ratio", fmt.Sprintf("%.2f", npr), &p.slNPR, npr, 1.10, 6.00, unit.Dp(6), func(v float64) {
				p.SetFlightCondition(mach, mfr, v)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.SegmentedControl(gtx, th, coolingKindLabels, coolIdx, p.coolClicks[:], components.SegmentedOpts{
						FullWidth: true, HeightDp: unit.Dp(24),
					}, func(idx int) {
						p.mu.Lock()
						p.coolIdx = idx
						p.mu.Unlock()
						p.RecomputeAsync()
					})
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if coolIdx == 2 {
					return layout.Dimensions{}
				}
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					rigidSlider(th, "Heat Rejected", fmt.Sprintf("%.0f kW", heatKW), &p.slHeatKW, heatKW, 5.0, 250.0, unit.Dp(4), func(v float64) {
						p.mu.Lock()
						p.coolHeatKW = v
						p.mu.Unlock()
						p.RecomputeAsync()
					}),
					rigidSlider(th, "Cowl Flap Angle", fmt.Sprintf("%.0f deg", cowlFlap), &p.slCowlFlap, cowlFlap, 0.0, 45.0, unit.Dp(8), func(v float64) {
						p.mu.Lock()
						p.cowlFlapDeg = v
						p.mu.Unlock()
						p.RecomputeAsync()
					}),
				)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if snap.LastError == "" {
					return layout.Dimensions{}
				}
				lbl := panelLabel(th, snap.LastError)
				lbl.TextSize = unit.Sp(12)
				lbl.Font.Weight = font.Medium
				lbl.Color = th.Pal.StatusCaution
				return layout.Inset{Bottom: unit.Dp(6)}.Layout(gtx, lbl.Layout)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				maxH := gtx.Dp(unit.Dp(175))
				tgtx := gtx
				if tgtx.Constraints.Max.Y > maxH {
					tgtx.Constraints.Max.Y = maxH
				}
				tgtx.Constraints.Min.Y = 0
				return components.DataTableVirtual(tgtx, th, &p.dragTableList, headers, weights, rows)
			}),
		)
	})
}
