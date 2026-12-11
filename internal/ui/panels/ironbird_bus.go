package panels

import (
	"fmt"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"strings"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/Ingeniumware/aperture/internal/ui/app"
	"github.com/Ingeniumware/aperture/internal/ui/charts"
	"github.com/Ingeniumware/aperture/pkg/hardware"
	"github.com/Ingeniumware/gongjang-core/pkg/controller"
	"github.com/Ingeniumware/gongjang-core/pkg/hwproto"
	"github.com/Ingeniumware/gongjang-core/pkg/mechatronics"
	"github.com/Ingeniumware/gongjang-core/pkg/plot"
	"github.com/Ingeniumware/gongjang-core/pkg/ui/components"
	"github.com/Ingeniumware/gongjang-core/pkg/ui/dock"
	"github.com/Ingeniumware/gongjang-core/pkg/ui/theme"
)

// IronBirdBusPanel provides Aperture's machined industrial Control, Real Hardware
// Bus API, Iron-Bird Bench, and C99 HAL Firmware Studio directly inside the IDE.
type IronBirdBusPanel struct {
	ctrl *app.Controller

	activeSubTab int // 0=Hardware Bus APIs, 1=Controller & Iron-Bird, 2=C99 Firmware HAL
	subTabClicks [3]widget.Clickable

	filterIdx    int // 0=All, 1=Engines, 2=Fluid/Valves, 3=Actuators, 4=Sensors/Avionics
	filterClicks [5]widget.Clickable

	scenarioIdx    int
	scenarioClicks [5]widget.Clickable

	traceIdx    int // 0=Pitch Tracking, 1=28V Bus Voltage, 2=Board Temp & Current
	traceClicks [3]widget.Clickable

	scriptEditor widget.Editor
	scriptInit   bool

	btnRunBench  widget.Clickable
	btnResetCode widget.Clickable
	btnExportC99 widget.Clickable
	btnWriteDisk widget.Clickable

	list widget.List

	lastBench       *controller.BenchReport
	lastBenchErr    string
	lastExportPath  string
	lastExportErr   string
	lastFirmware    *hwproto.FirmwareBundle
	lastFirmwareRev string

	chartStates [3]charts.State
}

var ironBirdScenarios = []struct {
	label string
	id    string
}{
	{"Multi-Axis", "multi_axis_check"},
	{"Step Pitch", "step_pitch"},
	{"Step Roll", "step_roll"},
	{"Flap Sweep", "flap_sweep"},
	{"Brownout", "brownout_stress"},
}

// NewIronBirdBusPanel initializes the in-IDE Hardware Bus, Iron-Bird & C99 HAL panel.
func NewIronBirdBusPanel(ctrl *app.Controller) *IronBirdBusPanel {
	p := &IronBirdBusPanel{
		ctrl: ctrl,
		list: widget.List{List: layout.List{Axis: layout.Vertical}},
	}
	p.ensureInitialized()
	return p
}

func (p *IronBirdBusPanel) ID() dock.PanelID { return "ironbird_studio" }
func (p *IronBirdBusPanel) Title() string    { return "Iron-Bird & Bus Studio" }

// SetActiveSubTab selects sub-tab 0 (Bus APIs), 1 (Iron-Bird), or 2 (C99 HAL).
func (p *IronBirdBusPanel) SetActiveSubTab(idx int) {
	if idx < 0 || idx > 2 {
		return
	}
	p.ensureInitialized()
	p.activeSubTab = idx
	if idx == 2 {
		_, _ = p.buildCurrentFirmware()
	}
}

func (p *IronBirdBusPanel) ensureInitialized() {
	if !p.scriptInit {
		p.scriptEditor.SingleLine = false
		p.scriptEditor.Submit = false
		p.scriptEditor.SetText(controller.DefaultControlScript())
		p.scriptInit = true
		p.runIronBirdNow()
	}
}

// RunIronBird executes the current controller script against the mounted .np-board
// and kinematic actuators and stores the latest oscilloscope trace.
func (p *IronBirdBusPanel) RunIronBird() (*controller.BenchReport, error) {
	p.ensureInitialized()
	p.runIronBirdNow()
	if p.lastBenchErr != "" {
		return nil, fmt.Errorf("%s", p.lastBenchErr)
	}
	return p.lastBench, nil
}

// ExportFirmwareToDir writes np_hw_hal.h and np_vehicle_firmware.c for the active
// aircraft's installed hardware layout and returns the output directory path.
func (p *IronBirdBusPanel) ExportFirmwareToDir(dir string) (string, error) {
	p.ensureInitialized()
	fw, err := p.buildCurrentFirmware()
	if err != nil {
		p.lastExportErr = err.Error()
		return "", err
	}
	if strings.TrimSpace(dir) == "" {
		safeID := "aircraft"
		if p.ctrl != nil {
			if m, _ := p.ctrl.ModelAndHardwareSnapshot(); m != nil && strings.TrimSpace(m.Meta.ID) != "" {
				safeID = sanitizeFilenameToken(m.Meta.ID)
			}
		}
		dir = filepath.Join(os.TempDir(), "aperture_firmware_"+safeID)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		p.lastExportErr = err.Error()
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, "np_hw_hal.h"), []byte(fw.DriverHeader), 0o600); err != nil {
		p.lastExportErr = err.Error()
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, "np_vehicle_firmware.c"), []byte(fw.FirmwareC), 0o600); err != nil {
		p.lastExportErr = err.Error()
		return "", err
	}
	p.lastExportPath = dir
	p.lastExportErr = ""
	if p.ctrl != nil {
		p.ctrl.LogConsole("FW", "Exported real-life C99 HAL firmware (%d devices, %d wire channels) to %s",
			fw.DeviceCount, fw.ChannelCount, dir)
	}
	return dir, nil
}

func (p *IronBirdBusPanel) runIronBirdNow() {
	src := strings.TrimSpace(p.scriptEditor.Text())
	if src == "" {
		src = controller.DefaultControlScript()
	}
	prog, err := controller.Compile(src)
	if err != nil {
		p.lastBenchErr = err.Error()
		return
	}
	board := mechatronics.DefaultFlightControllerBoard()
	sc := ironBirdScenarios[p.scenarioIdx].id
	rep, err := controller.RunIronBirdBench(prog, &board, sc, 4.0, 200)
	if err != nil {
		p.lastBenchErr = err.Error()
		return
	}
	p.lastBench = rep
	p.lastBenchErr = ""
	if p.ctrl != nil {
		status := "PASS"
		if !rep.Pass {
			status = "FAULT"
		}
		p.ctrl.LogConsole("BENCH", "Iron-Bird [%s] %s | MinBus=%.2fV Peak=%.1fA Temp=%.1fC PitchErr=%.2fdeg",
			sc, status, rep.MinBusVoltV, rep.PeakCurrentA, rep.PeakBoardTempC, rep.FinalPitchErrDeg)
	}
}

func (p *IronBirdBusPanel) buildCurrentFirmware() (*hwproto.FirmwareBundle, error) {
	src := strings.TrimSpace(p.scriptEditor.Text())
	if src == "" {
		src = controller.DefaultControlScript()
	}
	prog, err := controller.Compile(src)
	if err != nil {
		return nil, err
	}
	acName := "Aperture Aircraft"
	var hw *hardware.HardwareLayout
	if p.ctrl != nil {
		m, h := p.ctrl.ModelAndHardwareSnapshot()
		if m != nil && strings.TrimSpace(m.Meta.Name) != "" {
			acName = m.Meta.Name
		}
		hw = h
	}
	bundle, err := hardware.ExportLayoutFirmwareC99(acName, hw, prog, 400)
	if err != nil {
		return nil, err
	}
	p.lastFirmware = &bundle
	return p.lastFirmware, nil
}

func (p *IronBirdBusPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	p.ensureInitialized()
	paint.FillShape(gtx.Ops, th.Pal.BgPanel, clip.Rect{Max: gtx.Constraints.Max}.Op())

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		// Flush top industrial mode strip (0-1dp corners, 1px hairline bottom rule).
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: unit.Dp(6), Bottom: unit.Dp(6), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.SegmentedControlFull(
					gtx, th,
					[]string{"Hardware Bus APIs", "Controller & Iron-Bird", "C99 Firmware HAL"},
					p.activeSubTab,
					p.subTabClicks[:],
					func(idx int) {
						p.activeSubTab = idx
						if idx == 2 {
							_, _ = p.buildCurrentFirmware()
						}
					},
				)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.Divider(gtx, th)
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return material.List(th.Mat, &p.list).Layout(gtx, 1, func(gtx layout.Context, _ int) layout.Dimensions {
				return layout.Inset{Top: unit.Dp(8), Bottom: unit.Dp(12), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					switch p.activeSubTab {
					case 0:
						return p.layoutBusAPIsTab(gtx, th)
					case 1:
						return p.layoutIronBirdTab(gtx, th)
					default:
						return p.layoutFirmwareTab(gtx, th)
					}
				})
			})
		}),
	)
}

func (p *IronBirdBusPanel) layoutBusAPIsTab(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	var hw *hardware.HardwareLayout
	if p.ctrl != nil {
		_, hw = p.ctrl.ModelAndHardwareSnapshot()
	}
	apis := hardware.ControlAPIsForLayout(hw)
	activeBus := 0
	protoSet := map[hwproto.Protocol]bool{}
	for _, a := range apis {
		if a.PrimaryProtocol != hwproto.ProtocolPassive {
			activeBus++
			protoSet[a.PrimaryProtocol] = true
		}
	}

	filtered := make([]hwproto.HardwareControlAPI, 0, len(apis))
	for _, a := range apis {
		switch p.filterIdx {
		case 1:
			if a.Category != string(hardware.CategoryEngine) {
				continue
			}
		case 2:
			if a.Category != string(hardware.CategoryFuel) && !strings.Contains(a.PartID, "pump") && !strings.Contains(a.PartID, "valve") {
				continue
			}
		case 3:
			if a.Category != string(hardware.CategoryGear) && !strings.Contains(a.PartID, "actuator") && !strings.Contains(a.PartID, "servo") {
				continue
			}
		case 4:
			if a.Category != string(hardware.CategoryAvionics) && a.Category != string(hardware.CategoryCockpit) {
				continue
			}
		}
		filtered = append(filtered, a)
	}

	rows := make([][]components.TableCell, 0, len(filtered))
	for _, a := range filtered {
		addr := "—"
		rateStr := "—"
		if len(a.Channels) > 0 {
			addr = a.Channels[0].Address
			if a.Channels[0].RateHz > 0 {
				rateStr = fmt.Sprintf("%d Hz", a.Channels[0].RateHz)
			}
		}
		protoTone := components.ToneAccent
		if a.PrimaryProtocol == hwproto.ProtocolPassive {
			protoTone = components.ToneNeutral
		} else if a.PrimaryProtocol == hwproto.ProtocolMIL1553B || a.PrimaryProtocol == hwproto.ProtocolMIL1760E {
			protoTone = components.ToneCaution
		}
		name := a.DisplayName
		if len(name) > 28 {
			name = name[:27] + "…"
		}
		rows = append(rows, []components.TableCell{
			{Text: name},
			{Text: strings.ToUpper(string(a.PrimaryProtocol)), IsBadge: true, Tone: protoTone},
			{Text: addr},
			{Text: rateStr},
			{Text: a.FailSafeMode},
		})
	}
	if len(rows) == 0 {
		rows = append(rows, []components.TableCell{
			{Text: "No installed parts match this filter", Tone: components.ToneNeutral},
			{Text: "—"}, {Text: "—"}, {Text: "—"}, {Text: "—"},
		})
	}

	kpis := []components.KPI{
		{Label: "Installed Parts", Value: fmt.Sprintf("%d", len(apis)), Tone: components.ToneNeutral},
		{Label: "Active Bus Nodes", Value: fmt.Sprintf("%d", activeBus), Tone: components.ToneNominal},
		{Label: "Wire Protocols", Value: fmt.Sprintf("%d", len(protoSet)), Tone: components.ToneAccent},
		{Label: "Mounted .np-board", Value: "FC-H7 28V", Tone: components.ToneNominal},
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.KPIGrid(gtx, th, 4, kpis)
		}),
		layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.SegmentedControl(
				gtx, th,
				[]string{"All", "Engines", "Fuel & Valves", "Gear & Actuators", "Avionics"},
				p.filterIdx,
				p.filterClicks[:],
				func(idx int) { p.filterIdx = idx },
			)
		}),
		layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.DenseGridTable(
				gtx, th,
				[]string{"Component", "Protocol", "Primary Wire Addr", "Rate", "FailSafe"},
				[]float32{0.28, 0.18, 0.24, 0.10, 0.20},
				rows,
			)
		}),
		layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			lbl := material.Body2(th.Mat, "All 154 catalog parts bind to real physical protocols (ARINC 429, MIL-STD-1553B/1760E, DroneCAN, DShot600, SAE J1939, CiA-402, 4-20 mA, PWM). Use Apps menu to live-link mounted .np-board PCBs.")
			lbl.TextSize = unit.Sp(11.5)
			lbl.Color = th.Pal.TextSecondary
			return lbl.Layout(gtx)
		}),
	)
}

func (p *IronBirdBusPanel) layoutIronBirdTab(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	scenLabels := make([]string, len(ironBirdScenarios))
	for i, s := range ironBirdScenarios {
		scenLabels[i] = s.label
	}

	var kpis []components.KPI
	if p.lastBench != nil {
		verdict := "PASS"
		vTone := components.ToneNominal
		if !p.lastBench.Pass {
			verdict = "FAULT"
			vTone = components.ToneCritical
		}
		kpis = []components.KPI{
			{Label: "Bench Verdict", Value: verdict, Tone: vTone},
			{Label: "Min 28V Bus", Value: fmt.Sprintf("%.2f V", p.lastBench.MinBusVoltV), Tone: components.ToneAccent},
			{Label: "Peak Load", Value: fmt.Sprintf("%.1f A", p.lastBench.PeakCurrentA), Tone: components.ToneNeutral},
			{Label: "Peak PCB Temp", Value: fmt.Sprintf("%.1f °C", p.lastBench.PeakBoardTempC), Tone: components.ToneNeutral},
		}
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return components.ActionButton(gtx, th, &p.btnRunBench, "Run Iron-Bird", true, color.NRGBA{}, func() {
						p.runIronBirdNow()
					})
				}),
				layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return components.ActionButton(gtx, th, &p.btnExportC99, "Build C99 + HAL", false, color.NRGBA{}, func() {
						_, _ = p.buildCurrentFirmware()
						p.activeSubTab = 2
					})
				}),
				layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return components.ActionButton(gtx, th, &p.btnResetCode, "Reset Script", false, color.NRGBA{}, func() {
						p.scriptEditor.SetText(controller.DefaultControlScript())
						p.runIronBirdNow()
					})
				}),
			)
		}),
		layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.SegmentedControl(gtx, th, scenLabels, p.scenarioIdx, p.scenarioClicks[:], func(idx int) {
				p.scenarioIdx = idx
				p.runIronBirdNow()
			})
		}),
		layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if len(kpis) == 0 {
				return layout.Dimensions{}
			}
			return components.KPIGrid(gtx, th, 4, kpis)
		}),
		layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if p.lastBenchErr == "" {
				return layout.Dimensions{}
			}
			lbl := material.Body2(th.Mat, "Compile/Bench Error: "+p.lastBenchErr)
			lbl.TextSize = unit.Sp(11.5)
			lbl.Color = th.Pal.StatusCritical
			return lbl.Layout(gtx)
		}),
		// Recessed 1px-bordered monospace controller script well.
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			boxH := gtx.Dp(unit.Dp(188))
			cgtx := gtx
			cgtx.Constraints.Min.Y = boxH
			cgtx.Constraints.Max.Y = boxH
			sz := image.Pt(cgtx.Constraints.Max.X, boxH)
			rect := image.Rect(0, 0, sz.X, sz.Y)
			rr := clip.UniformRRect(rect, gtx.Dp(unit.Dp(1)))
			paint.FillShape(gtx.Ops, th.Pal.BgCanvas, rr.Op(gtx.Ops))
			cl := clip.Rect(rect).Push(gtx.Ops)
			ed := material.Editor(th.Mat, &p.scriptEditor, "# Controller script (200-1000 Hz)...")
			ed.TextSize = unit.Sp(11.5)
			ed.Color = th.Pal.TextPrimary
			ed.HintColor = th.Pal.TextMuted
			ed.Font.Typeface = font.Typeface("monospace")
			layout.UniformInset(unit.Dp(6)).Layout(cgtx, ed.Layout)
			cl.Pop()
			paint.FillShape(gtx.Ops, th.Pal.BorderStrong, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())
			return layout.Dimensions{Size: sz}
		}),
		layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.SegmentedControl(
				gtx, th,
				[]string{"Pitch Tracking (deg)", "28V Bus Voltage (V)", "PCB Temp (C) & Current (A)"},
				p.traceIdx,
				p.traceClicks[:],
				func(idx int) { p.traceIdx = idx },
			)
		}),
		layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return p.layoutIronBirdPlot(gtx, th)
		}),
	)
}

func (p *IronBirdBusPanel) layoutIronBirdPlot(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	if p.lastBench == nil || len(p.lastBench.Trace) < 2 {
		return layout.Dimensions{}
	}
	plotH := gtx.Dp(unit.Dp(180))
	pgtx := gtx
	pgtx.Constraints.Min.Y = plotH
	pgtx.Constraints.Max.Y = plotH

	n := len(p.lastBench.Trace)
	xs := make([]float64, n)
	var spec plot.PlotSpec
	switch p.traceIdx {
	case 0:
		cmdY := make([]float64, n)
		actY := make([]float64, n)
		for i, s := range p.lastBench.Trace {
			xs[i] = s.TimeS
			cmdY[i] = s.PitchCmdDeg
			actY[i] = s.PitchDeg
		}
		spec = plot.PlotSpec{
			Kind:  plot.KindLine,
			Title: fmt.Sprintf("Iron-Bird Closed-Loop Pitch (%s, %d Hz)", p.lastBench.Scenario, p.lastBench.RateHz),
			XAxis: plot.AxisSpec{Label: "Time", Unit: "s"},
			YAxis: plot.AxisSpec{Label: "Pitch", Unit: "deg"},
			Series: []plot.SeriesData{
				{Name: "Pitch Cmd", X: xs, Y: cmdY},
				{Name: "Pitch Actual", X: xs, Y: actY},
			},
		}
	case 1:
		vY := make([]float64, n)
		for i, s := range p.lastBench.Trace {
			xs[i] = s.TimeS
			vY[i] = s.BusVoltV
		}
		spec = plot.PlotSpec{
			Kind:   plot.KindLine,
			Title:  "Mounted .np-board 28V Rail Voltage Under Actuator Load",
			XAxis:  plot.AxisSpec{Label: "Time", Unit: "s"},
			YAxis:  plot.AxisSpec{Label: "Bus Voltage", Unit: "V"},
			Series: []plot.SeriesData{{Name: "28V Rail", X: xs, Y: vY}},
		}
	default:
		curY := make([]float64, n)
		tmpY := make([]float64, n)
		for i, s := range p.lastBench.Trace {
			xs[i] = s.TimeS
			curY[i] = s.TotalCurrA
			tmpY[i] = s.PeakBoardC
		}
		spec = plot.PlotSpec{
			Kind:  plot.KindLine,
			Title: "Actuator Load Current (A) & Peak MOSFET Temp (C)",
			XAxis: plot.AxisSpec{Label: "Time", Unit: "s"},
			YAxis: plot.AxisSpec{Label: "Value", Unit: "A / C"},
			Series: []plot.SeriesData{
				{Name: "Current (A)", X: xs, Y: curY},
				{Name: "Temp (C)", X: xs, Y: tmpY},
			},
		}
	}
	return charts.LayoutInteractive(pgtx, th, &p.chartStates[p.traceIdx], spec)
}

func (p *IronBirdBusPanel) layoutFirmwareTab(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	if p.lastFirmware == nil {
		_, _ = p.buildCurrentFirmware()
	}
	fw := p.lastFirmware

	kpis := []components.KPI{
		{Label: "Bound Devices", Value: "0", Tone: components.ToneNeutral},
		{Label: "Wire Channels", Value: "0", Tone: components.ToneNeutral},
		{Label: "HAL Header", Value: "0 B", Tone: components.ToneAccent},
		{Label: "Vehicle C99", Value: "0 B", Tone: components.ToneAccent},
	}
	preview := "// Click 'Write C99 + HAL to Disk' to generate firmware."
	if fw != nil {
		kpis[0].Value = fmt.Sprintf("%d", fw.DeviceCount)
		kpis[0].Tone = components.ToneNominal
		kpis[1].Value = fmt.Sprintf("%d", fw.ChannelCount)
		kpis[1].Tone = components.ToneNominal
		kpis[2].Value = fmt.Sprintf("%.1f KB", float64(len(fw.DriverHeader))/1024.0)
		kpis[3].Value = fmt.Sprintf("%.1f KB", float64(len(fw.FirmwareC))/1024.0)
		lines := strings.Split(fw.FirmwareC, "\n")
		if len(lines) > 28 {
			lines = append(lines[:28], fmt.Sprintf("/* ... %d more lines of real-life C99 HAL dispatch ... */", len(lines)-28))
		}
		preview = strings.Join(lines, "\n")
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.KPIGrid(gtx, th, 4, kpis)
		}),
		layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return components.ActionButton(gtx, th, &p.btnWriteDisk, "Write C99 + HAL to Disk", true, color.NRGBA{}, func() {
						_, _ = p.ExportFirmwareToDir("")
					})
				}),
				layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					msg := "Generates zero-dependency np_hw_hal.h + np_vehicle_firmware.c (-std=c99 -Werror clean)"
					col := th.Pal.TextSecondary
					if p.lastExportErr != "" {
						msg = "Export failed: " + p.lastExportErr
						col = th.Pal.StatusCritical
					} else if p.lastExportPath != "" {
						msg = "Saved to " + p.lastExportPath
						col = th.Pal.StatusNominal
					}
					lbl := material.Body2(th.Mat, msg)
					lbl.TextSize = unit.Sp(11.5)
					lbl.Color = col
					return lbl.Layout(gtx)
				}),
			)
		}),
		layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.Card(gtx, th, "GENERATED REAL-LIFE C99 VEHICLE DISPATCH PREVIEW", func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(th.Mat, preview)
				lbl.TextSize = unit.Sp(11.0)
				lbl.Font.Typeface = font.Typeface("monospace")
				lbl.Color = th.Pal.TextPrimary
				return lbl.Layout(gtx)
			})
		}),
	)
}

func sanitizeFilenameToken(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "aircraft"
	}
	return b.String()
}
