package panels

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/santokki/widget"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	flightexport "github.com/NullPunktsystems/Aperture/pkg/flight/export"
	flightfcs "github.com/NullPunktsystems/Aperture/pkg/flight/fcs"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/appbase"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/filedialog"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

var fcsPhaseLabels = []string{"Takeoff", "Cruise", "Landing", "Transition"}

// FCSMixerPanel provides an interactive Flight Control System phase switcher,
// nonlinear control-mixer & Q-feel gain-scheduling inspector, live physical
// effector table, and PX4 / ArduPilot / JSBSim export bar.
type FCSMixerPanel struct {
	ctrl   *app.Controller
	inited bool

	Phases *flightfcs.PhaseBook
	Mixer  flightfcs.MixerConfig

	// Interactive test stick & flight-condition preview inputs.
	PreviewCmd  flightfcs.CommandVector
	PreviewCond flightfcs.FlightCondition

	// Export destination directory or injectable Save dialog callback for disk writes.
	mu              sync.Mutex
	ExportDir       string
	SaveFileFn      func(title, defaultName, filterName, pattern string) (string, error)
	LastExportBytes []byte
	LastExportName  string
	LastExportPath  string
	LastStatusMsg   string
	LastStatusTone  components.Tone

	activePhaseIdx int
	prevPhaseID    flightfcs.PhaseID
	blendFrac      float64

	scrollList  widget.List
	tableList   widget.List
	phaseClicks [4]widget.Clickable

	phaseOpen   bool
	lawsOpen    bool
	previewOpen bool
	phaseHdrClk widget.Clickable
	lawsHdrClk  widget.Clickable
	prevHdrClk  widget.Clickable

	slBlend    widget.Float
	slDiff     widget.Float
	slFlapComp widget.Float
	slARI      widget.Float
	slQCorner  widget.Float
	slQExp     widget.Float
	slRollCmd  widget.Float
	slPitchCmd widget.Float
	slFlapCmd  widget.Float
	slQCond    widget.Float

	btnExportPX4       widget.Clickable
	btnExportArduPilot widget.Clickable
	btnExportJSBSim    widget.Clickable
}

// NewFCSMixerPanel constructs an initialized FCSMixerPanel bound to ctrl.
func NewFCSMixerPanel(ctrl *app.Controller) *FCSMixerPanel {
	p := &FCSMixerPanel{ctrl: ctrl}
	p.ensureInit()
	return p
}

func (p *FCSMixerPanel) ID() dock.PanelID { return "fcs_mixer" }
func (p *FCSMixerPanel) Title() string    { return "FCS Phases & Control Mixer" }

// SetController binds an app.Controller for aircraft model lookup during export.
func (p *FCSMixerPanel) SetController(ctrl *app.Controller) {
	p.ctrl = ctrl
}

func (p *FCSMixerPanel) ensureInit() {
	if p.inited {
		return
	}
	p.Phases = flightfcs.DefaultPhaseBook()
	p.Mixer = flightfcs.DefaultMixerConfig()
	p.activePhaseIdx = 1 // Cruise
	p.prevPhaseID = flightfcs.PhaseCruise
	p.blendFrac = 1.0
	_ = p.Phases.SwitchTo(flightfcs.PhaseCruise, 0)

	p.PreviewCmd = flightfcs.CommandVector{
		Roll:     0.40,
		Pitch:    0.20,
		Yaw:      0.00,
		Flaps:    0.00,
		Airbrake: 0.00,
		Throttle: 0.62,
	}
	p.PreviewCond = flightfcs.FlightCondition{
		DynamicPressurePa: 2400.0,
		AlphaDeg:          2.5,
	}
	p.scrollList.Axis = layout.Vertical
	p.tableList.Axis = layout.Vertical
	p.phaseOpen = true
	p.lawsOpen = true
	p.previewOpen = true
	p.inited = true
}

// ActiveSchedule returns the currently blended flight-phase schedule.
func (p *FCSMixerPanel) ActiveSchedule() flightfcs.PhaseSchedule {
	p.ensureInit()
	targetID := flightfcs.CanonicalPhases[p.activePhaseIdx]
	_ = p.Phases.SetTransitionProgress(p.prevPhaseID, targetID, p.blendFrac)
	sched, err := p.Phases.CurrentBlended()
	if err != nil {
		fallback, _ := p.Phases.Phase(targetID)
		return fallback
	}
	return sched
}

// EvaluateCurrent computes the instantaneous MixerOutput for the active phase
// and preview flight condition.
func (p *FCSMixerPanel) EvaluateCurrent() flightfcs.MixerOutput {
	sched := p.ActiveSchedule()
	out, err := flightfcs.EvaluateMixer(p.Mixer, p.PreviewCmd, p.PreviewCond, &sched)
	if err != nil {
		return flightfcs.MixerOutput{}
	}
	return out
}

func (p *FCSMixerPanel) resolveAircraftModel() *model.AircraftModel {
	if p.ctrl != nil && p.ctrl.Store != nil {
		if snap := p.ctrl.Store.Snapshot(); snap != nil {
			return snap
		}
	}
	ref, _ := refdata.Ref1C172()
	return ref
}

// SetMixerConfig updates the panel's mixer configuration and syncs it to Controller.
func (p *FCSMixerPanel) SetMixerConfig(cfg flightfcs.MixerConfig) {
	p.ensureInit()
	p.Mixer = cfg
	p.syncMixerToController()
}

func (p *FCSMixerPanel) syncMixerToController() {
	if p.ctrl != nil {
		_ = p.ctrl.SetWave6MixerConfig(p.Mixer)
	}
}

// SelectFlightPhase switches the active canonical flight phase and syncs it back
// to Controller's Wave 6 multi-system coupling pipeline (#168).
func (p *FCSMixerPanel) SelectFlightPhase(idx int) {
	p.ensureInit()
	if idx < 0 || idx >= len(flightfcs.CanonicalPhases) {
		return
	}
	p.SetFlightPhaseIdx(idx)
	p.syncPhaseToController()
}

func (p *FCSMixerPanel) syncPhaseToController() {
	if p.ctrl == nil {
		return
	}
	targetID := flightfcs.CanonicalPhases[p.activePhaseIdx]
	p.ctrl.RunWave6PhaseCoupledAsync(targetID, p.blendFrac, p.PreviewCmd, nil)
}

func fcsExportDialogMeta(target string) (title, filename, filter, pattern string, err error) {
	switch target {
	case "px4":
		return "Export PX4 Control Allocation Script", "1001_aperture_px4_fw", "PX4 Airframe Script (*)", "*", nil
	case "ardupilot":
		return "Export ArduPilot Parameters (.param)", "aperture_arduplane.param", "ArduPilot Params (*.param)", "*.param", nil
	case "jsbsim":
		return "Export JSBSim v2.0 Flight Model (.xml)", "aperture_jsbsim_fdm.xml", "JSBSim XML (*.xml)", "*.xml", nil
	default:
		return "", "", "", "", fmt.Errorf("unsupported export target %q", target)
	}
}

func (p *FCSMixerPanel) setStatus(msg string, tone components.Tone) {
	p.mu.Lock()
	p.LastStatusMsg = msg
	p.LastStatusTone = tone
	p.mu.Unlock()
	if p.ctrl != nil {
		p.ctrl.MarkDirty(app.DirtyLayout)
	}
}

func (p *FCSMixerPanel) statusSnapshot() (string, components.Tone) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.LastStatusMsg, p.LastStatusTone
}

// TriggerExport runs one of "px4", "ardupilot", or "jsbsim", enforcing evalgate
// and writing the artifact to p.ExportDir or p.SaveFileFn when configured.
func (p *FCSMixerPanel) TriggerExport(target string) error {
	return p.triggerExportWithSaver(target, p.SaveFileFn)
}

func (p *FCSMixerPanel) startExportDialog(target string) {
	saveFn := p.SaveFileFn
	if saveFn == nil {
		saveFn = pickSaveFile
	}
	go func() {
		_ = p.triggerExportWithSaver(target, saveFn)
	}()
}

func (p *FCSMixerPanel) triggerExportWithSaver(
	target string,
	saveFn func(title, defaultName, filterName, pattern string) (string, error),
) error {
	p.ensureInit()
	p.syncMixerToController()
	title, filename, filter, pattern, metaErr := fcsExportDialogMeta(target)
	if metaErr != nil {
		p.setStatus(fmt.Sprintf("Export failed: %v", metaErr), components.ToneCritical)
		return metaErr
	}
	ac := p.resolveAircraftModel()
	in, err := flightexport.BuildExportInputFromModel(ac, &p.Mixer, p.Phases)
	if err != nil {
		p.setStatus(fmt.Sprintf("Export input error: %v", err), components.ToneCritical)
		return err
	}

	var payload []byte
	switch target {
	case "px4":
		payload, err = flightexport.ExportPX4(in)
	case "ardupilot":
		payload, err = flightexport.ExportArduPilot(in)
	case "jsbsim":
		payload, err = flightexport.ExportJSBSim(in)
	}
	if err != nil {
		if errors.Is(err, evalgate.ErrLicenseRequired) {
			if p.ctrl != nil {
				p.ctrl.NotifyLicenseRequired("EXPORT", err.Error())
			}
			p.setStatus("Pro license required to export modified or custom aircraft.", components.ToneCaution)
		} else {
			p.setStatus(fmt.Sprintf("Export failed: %v", err), components.ToneCritical)
		}
		return err
	}

	var outPath string
	if p.ExportDir != "" {
		outPath = filepath.Join(p.ExportDir, filename)
	} else if saveFn != nil {
		chosen, sErr := saveFn(title, filename, filter, pattern)
		if sErr != nil {
			if errors.Is(sErr, filedialog.ErrCanceled) {
				return sErr
			}
			p.setStatus(fmt.Sprintf("Save dialog failed: %v", sErr), components.ToneCritical)
			return sErr
		}
		chosen = strings.TrimSpace(chosen)
		if chosen == "" {
			return filedialog.ErrCanceled
		}
		if pattern != "*" {
			chosen = filedialog.EnforceSaveExtension(chosen, pattern)
		}
		outPath = chosen
	}

	p.mu.Lock()
	p.LastExportBytes = payload
	p.LastExportName = filename
	p.mu.Unlock()

	if outPath != "" {
		if wErr := os.WriteFile(outPath, payload, 0o600); wErr != nil {
			p.setStatus(fmt.Sprintf("Write failed: %v", wErr), components.ToneCritical)
			return wErr
		}
		p.mu.Lock()
		p.LastExportPath = outPath
		p.mu.Unlock()
		p.setStatus(fmt.Sprintf("Exported %s (%d bytes)", filepath.Base(outPath), len(payload)), components.ToneNominal)
		if p.ctrl != nil {
			p.ctrl.LogConsole("EXPORT", "Exported %s autopilot config to %s (%d bytes)", target, filepath.Base(outPath), len(payload))
			p.ctrl.PushToast(appbase.ToastSuccess, fmt.Sprintf("Exported %s", filepath.Base(outPath)), 4*time.Second)
		}
	} else {
		p.setStatus(fmt.Sprintf("Generated %s (%d bytes)", filename, len(payload)), components.ToneNominal)
	}
	return nil
}

func (p *FCSMixerPanel) fullFlapCompDeg() float64 {
	if n := len(p.Mixer.FlapPitch.Knots); n > 0 {
		return p.Mixer.FlapPitch.Knots[n-1].ElevatorCompDeg
	}
	return p.Mixer.FlapPitch.Evaluate(35.0)
}

func (p *FCSMixerPanel) setFullFlapCompDeg(comp35 float64) {
	p.Mixer.FlapPitch.Knots = []flightfcs.FlapPitchKnot{
		{FlapDeg: 0.0, ElevatorCompDeg: 0.0},
		{FlapDeg: 15.0, ElevatorCompDeg: comp35 * (15.0 / 35.0)},
		{FlapDeg: 35.0, ElevatorCompDeg: comp35},
	}
}

// Layout renders the FCS Phases & Dynamic Control Mixer panel.
func (p *FCSMixerPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	p.ensureInit()
	sched := p.ActiveSchedule()
	out := p.EvaluateCurrent()

	sections := p.buildSections(th, sched, out)
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.DockHeader(gtx, th, "Flight Phases, Dynamic Control Mixer & Sim Export", func(gtx layout.Context) layout.Dimensions {
				return components.Badge(gtx, th, fmt.Sprintf("q-Scale %.2fx", out.QFeelScale), components.ToneAccent)
			})
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return panelScrollList(gtx, th, &p.scrollList, len(sections), func(gtx layout.Context, idx int) layout.Dimensions {
				return sections[idx](gtx)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return p.layoutExportBar(gtx, th)
		}),
	)
}

func (p *FCSMixerPanel) buildSections(
	th *theme.Theme,
	sched flightfcs.PhaseSchedule,
	out flightfcs.MixerOutput,
) []layout.Widget {
	var rows []layout.Widget

	// 1. Flight Phase Switcher + Blend Progress
	rows = append(rows,
		func(gtx layout.Context) layout.Dimensions {
			return components.CategoryHeader(gtx, th, &p.phaseHdrClk, "Flight Phase Schedule (#168)", p.phaseOpen, func() {
				p.phaseOpen = !p.phaseOpen
			})
		},
	)
	if p.phaseOpen {
		rows = append(rows,
			func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Top: unit.Dp(6), Bottom: unit.Dp(6), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.SegmentedControl(
						gtx, th,
						fcsPhaseLabels,
						p.activePhaseIdx,
						p.phaseClicks[:],
						components.SegmentedOpts{FullWidth: true, HeightDp: unit.Dp(26)},
						func(idx int) {
							if idx >= 0 && idx < len(flightfcs.CanonicalPhases) && idx != p.activePhaseIdx {
								p.SelectFlightPhase(idx)
							}
						},
					)
				})
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(
					gtx, th,
					"Phase Transition Blend",
					fmt.Sprintf("%.0f%%", p.blendFrac*100.0),
					&p.slBlend,
					p.blendFrac, 0.0, 1.0,
				)
				if ev.Changed {
					p.blendFrac = ev.Value
					p.syncPhaseToController()
				}
				return dims
			},
			func(gtx layout.Context) layout.Dimensions {
				return components.PropRowText(gtx, th, "High-Lift (Flap / Slat / Ext)",
					fmt.Sprintf("%.1f deg / %.1f deg / +%.0f%% c",
						sched.FlapDeflectDeg, sched.SlatDeflectDeg, sched.ChordExtensionFrac*100.0), false)
			},
			func(gtx layout.Context) layout.Dimensions {
				spStr := "Stowed"
				if sched.SpoilerArmed {
					spStr = "Armed"
				}
				return components.PropRowText(gtx, th, "Gear / Spoilers / Tilt",
					fmt.Sprintf("%s (%.0f%%) · %s · Tilt %.1f deg",
						string(sched.Gear), sched.EffectiveGearFrac()*100.0, spStr, sched.NacelleTiltDeg), true)
			},
			func(gtx layout.Context) layout.Dimensions {
				return components.PropRowText(gtx, th, "Ref Speed / Alt / q",
					fmt.Sprintf("%.1f m/s · %.0f m · %.0f Pa",
						sched.RefSpeedMS, sched.RefAltitudeM, sched.EffectiveDynamicPressurePa()), false)
			},
			func(gtx layout.Context) layout.Dimensions {
				return components.PropRowText(gtx, th, "Trim (AoA / Elev / Thr)",
					fmt.Sprintf("%+.1f deg / %+.1f deg / %.0f%%",
						sched.Trim.AlphaTrimDeg, sched.Trim.ElevatorTrimDeg, sched.Trim.ThrottleTrim*100.0), true)
			},
		)
	}

	// 2. Nonlinear Mixing Laws & Q-Feel Gain Scheduling Sliders
	rows = append(rows,
		func(gtx layout.Context) layout.Dimensions {
			return components.CategoryHeader(gtx, th, &p.lawsHdrClk, "Nonlinear Mixer & Gain Scheduling (#169)", p.lawsOpen, func() {
				p.lawsOpen = !p.lawsOpen
			})
		},
	)
	if p.lawsOpen {
		comp35 := p.fullFlapCompDeg()
		rows = append(rows,
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(
					gtx, th,
					"Aileron Differential (k_diff)",
					fmt.Sprintf("%.2f", p.Mixer.AileronDifferential),
					&p.slDiff,
					p.Mixer.AileronDifferential, 0.0, 0.80,
				)
				if ev.Changed {
					p.Mixer.AileronDifferential = ev.Value
					p.syncMixerToController()
				}
				return dims
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(
					gtx, th,
					"Flap -> Elevator Comp (35 deg)",
					fmt.Sprintf("%+.1f deg", comp35),
					&p.slFlapComp,
					comp35, -12.0, 12.0,
				)
				if ev.Changed {
					p.setFullFlapCompDeg(ev.Value)
					p.syncMixerToController()
				}
				return dims
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(
					gtx, th,
					"Rudder-Aileron Interconnect (ARI)",
					fmt.Sprintf("%+.2f (eff %+.2f)", p.Mixer.ARI.KARI, out.EffectiveARIGain),
					&p.slARI,
					p.Mixer.ARI.KARI, -0.60, 0.80,
				)
				if ev.Changed {
					p.Mixer.ARI.KARI = ev.Value
					p.syncMixerToController()
				}
				return dims
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(
					gtx, th,
					"Q-Feel Corner Pressure (q_corner)",
					fmt.Sprintf("%.0f Pa", p.Mixer.QFeel.QCornerPa),
					&p.slQCorner,
					p.Mixer.QFeel.QCornerPa, 300.0, 12000.0,
				)
				if ev.Changed {
					p.Mixer.QFeel.QCornerPa = ev.Value
					p.syncMixerToController()
				}
				return dims
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(
					gtx, th,
					"Q-Feel Attenuation Exponent",
					fmt.Sprintf("%.2f", p.Mixer.QFeel.Exponent),
					&p.slQExp,
					p.Mixer.QFeel.Exponent, 0.25, 2.00,
				)
				if ev.Changed {
					p.Mixer.QFeel.Exponent = ev.Value
					p.syncMixerToController()
				}
				return dims
			},
		)
	}

	// 3. Interactive Test Stick & Airspeed Condition Scrubbers
	rows = append(rows,
		func(gtx layout.Context) layout.Dimensions {
			return components.CategoryHeader(gtx, th, &p.prevHdrClk, "Test Command & Dynamic Pressure Preview", p.previewOpen, func() {
				p.previewOpen = !p.previewOpen
			})
		},
	)
	if p.previewOpen {
		rows = append(rows,
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(
					gtx, th,
					"Pilot Roll Command",
					fmt.Sprintf("%+.2f", p.PreviewCmd.Roll),
					&p.slRollCmd,
					p.PreviewCmd.Roll, -1.0, 1.0,
				)
				if ev.Changed {
					p.PreviewCmd.Roll = ev.Value
				}
				return dims
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(
					gtx, th,
					"Pilot Pitch Command",
					fmt.Sprintf("%+.2f", p.PreviewCmd.Pitch),
					&p.slPitchCmd,
					p.PreviewCmd.Pitch, -1.0, 1.0,
				)
				if ev.Changed {
					p.PreviewCmd.Pitch = ev.Value
				}
				return dims
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(
					gtx, th,
					"Pilot Flap Lever",
					fmt.Sprintf("%.0f%%", p.PreviewCmd.Flaps*100.0),
					&p.slFlapCmd,
					p.PreviewCmd.Flaps, 0.0, 1.0,
				)
				if ev.Changed {
					p.PreviewCmd.Flaps = ev.Value
				}
				return dims
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(
					gtx, th,
					"Flight Dynamic Pressure (q)",
					fmt.Sprintf("%.0f Pa", p.PreviewCond.DynamicPressurePa),
					&p.slQCond,
					p.PreviewCond.DynamicPressurePa, 200.0, 40000.0,
				)
				if ev.Changed {
					p.PreviewCond.DynamicPressurePa = ev.Value
				}
				return dims
			},
		)
	}

	// 4. Live Physical Effector Surface Table
	tableRows := make([][]components.TableCell, 0, len(out.Effectors))
	for _, ef := range out.Effectors {
		valFmt := fmt.Sprintf("%+.1f deg", ef.FinalOutput)
		rawFmt := fmt.Sprintf("%+.1f deg", ef.RawDemand)
		limFmt := fmt.Sprintf("[%.0f, %+.0f]", ef.MinLimit, ef.MaxLimit)
		if ef.Unit == "norm" {
			valFmt = fmt.Sprintf("%.0f%%", ef.FinalOutput*100.0)
			rawFmt = fmt.Sprintf("%.0f%%", ef.RawDemand*100.0)
			limFmt = "[0%, 100%]"
		}
		status := "NOMINAL"
		tone := components.ToneNeutral
		if ef.HingeMomentClamped {
			status = "BLOWDOWN"
			tone = components.ToneCaution
		} else if ef.MechanicalClamped {
			status = "STOP"
			tone = components.ToneCaution
		}
		tableRows = append(tableRows, []components.TableCell{
			{Text: ef.Name},
			{Text: rawFmt},
			{Text: valFmt},
			{Text: limFmt},
			{Text: status, IsBadge: true, Tone: tone},
		})
	}

	rows = append(rows,
		func(gtx layout.Context) layout.Dimensions {
			return components.CategoryHeader(gtx, th, nil, "Live Physical Surface Outputs", true, nil)
		},
		func(gtx layout.Context) layout.Dimensions {
			// Bound virtualized table height cleanly inside outer scroll list.
			h := gtx.Dp(unit.Dp(26 + 24*len(tableRows) + 4))
			tgtx := gtx
			if tgtx.Constraints.Max.Y > h {
				tgtx.Constraints.Max.Y = h
			}
			return components.DenseGridTableVirtual(
				tgtx, th, &p.tableList,
				[]string{"Effector", "Raw", "Scheduled", "Travel", "Limit"},
				[]float32{1.35, 0.85, 0.90, 0.95, 0.75},
				tableRows,
			)
		},
	)

	return rows
}

func (p *FCSMixerPanel) layoutExportBar(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	return layout.Inset{Top: unit.Dp(6), Bottom: unit.Dp(6), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.Button(gtx, th, &p.btnExportPX4, "Export PX4", components.ButtonSecondary, components.ButtonCompact, false, func() {
							p.startExportDialog("px4")
						})
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.Button(gtx, th, &p.btnExportArduPilot, "Export ArduPilot (.param)", components.ButtonSecondary, components.ButtonCompact, false, func() {
							p.startExportDialog("ardupilot")
						})
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.Button(gtx, th, &p.btnExportJSBSim, "Export JSBSim (.xml)", components.ButtonPrimary, components.ButtonCompact, false, func() {
							p.startExportDialog("jsbsim")
						})
					}),
				)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				statusMsg, statusTone := p.statusSnapshot()
				if statusMsg == "" {
					return layout.Dimensions{}
				}
				return layout.Inset{Top: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					lbl := panelLabel(th, statusMsg)
					lbl.TextSize = unit.Sp(12)
					lbl.Color = th.Pal.TextSecondary
					if statusTone == components.ToneCaution {
						lbl.Color = th.Pal.StatusCaution
					} else if statusTone == components.ToneCritical {
						lbl.Color = th.Pal.StatusCritical
					}
					return lbl.Layout(gtx)
				})
			}),
		)
	})
}
