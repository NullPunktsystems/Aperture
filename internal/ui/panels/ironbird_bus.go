package panels

import (
	"strings"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Gongjang-core/pkg/controller"
	"github.com/NullPunktsystems/Gongjang-core/pkg/hwproto"
	"github.com/NullPunktsystems/Gongjang-core/pkg/mechatronics"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/systems"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

// IronBirdBusPanel provides Aperture's machined industrial Control, Real Hardware
// Bus API, Iron-Bird Bench, and C99 HAL Firmware Studio backed by
// Gongjang-core/pkg/ui/systems.IronBirdPanel.
type IronBirdBusPanel struct {
	ctrl  *app.Controller
	inner *systems.IronBirdPanel
}

// NewIronBirdBusPanel initializes the in-IDE Hardware Bus, Iron-Bird & C99 HAL panel.
func NewIronBirdBusPanel(ctrl *app.Controller) *IronBirdBusPanel {
	p := &IronBirdBusPanel{ctrl: ctrl}
	p.inner = systems.NewIronBirdPanel(systems.IronBirdSource{
		Title:        "Iron-Bird & Bus Studio",
		ExportPrefix: "aperture_firmware_",
		Telemetry:    p.telemetry,
		ControlAPIs: func() []hwproto.HardwareControlAPI {
			if ctrl == nil {
				return nil
			}
			_, hw := ctrl.ModelAndHardwareSnapshot()
			return hardware.ControlAPIsForLayout(hw)
		},
		BuildFirmware: func(prog *controller.Program) (*hwproto.FirmwareBundle, error) {
			acName := "Aperture Aircraft"
			var hw *hardware.HardwareLayout
			if ctrl != nil {
				m, h := ctrl.ModelAndHardwareSnapshot()
				if m != nil && strings.TrimSpace(m.Meta.Name) != "" {
					acName = m.Meta.Name
				}
				hw = h
			}
			bundle, err := hardware.ExportLayoutFirmwareC99(acName, hw, prog, 400)
			if err != nil {
				return nil, err
			}
			return &bundle, nil
		},
		OnEditPCB:     p.EditPCBInTrace,
		OnInspectWire: p.InspectHarnessInTrace,
		OnSyncBoard:   p.SyncBoardToTrace,
		OnPushEnv:     p.PushBayEnvToTrace,
		OnLog: func(tag, msg string) {
			if ctrl != nil {
				ctrl.LogConsole(tag, "%s", msg)
			}
		},
	})
	return p
}

func (p *IronBirdBusPanel) ID() dock.PanelID { return "ironbird_studio" }
func (p *IronBirdBusPanel) Title() string    { return "Iron-Bird & Bus Studio" }

// SetActiveSubTab selects sub-tab 0 (Bus APIs), 1 (Iron-Bird), or 2 (C99 HAL).
func (p *IronBirdBusPanel) SetActiveSubTab(idx int) {
	p.inner.SetActiveSubTab(idx)
}

// RunIronBird executes the current controller script against the mounted .np-board
// and kinematic actuators and stores the latest oscilloscope trace.
func (p *IronBirdBusPanel) RunIronBird() (*controller.BenchReport, error) {
	return p.inner.RunIronBird()
}

// ExportFirmwareToDir writes np_hw_hal.h and np_vehicle_firmware.c for the active
// aircraft's installed hardware layout and returns the output directory path.
func (p *IronBirdBusPanel) ExportFirmwareToDir(dir string) (string, error) {
	return p.inner.ExportFirmwareToDir(dir)
}

// LastBenchReport returns the most recent Iron-Bird bench simulation report.
func (p *IronBirdBusPanel) LastBenchReport() *controller.BenchReport {
	return p.inner.LastBenchReport()
}

// EditPCBInTrace asks Trace to open/focus the active mounted .np-board for PCB editing.
func (p *IronBirdBusPanel) EditPCBInTrace() {
	if p.ctrl == nil {
		return
	}
	snap := p.ctrl.SyncedBoardSnapshot()
	p.ctrl.InvokeForeignApp("trace.edit_pcb", "np-board", snap.Mounted.Board.ID)
}

// InspectHarnessInTrace asks Trace to open/focus the active wire harness view.
func (p *IronBirdBusPanel) InspectHarnessInTrace() {
	if p.ctrl == nil {
		return
	}
	snap := p.ctrl.SyncedBoardSnapshot()
	p.ctrl.InvokeForeignApp("trace.open_harness", "np-board", snap.Mounted.Board.ID)
}

// SyncBoardToTrace broadcasts Aperture's mounted .np-board into Trace over the live mesh.
func (p *IronBirdBusPanel) SyncBoardToTrace() {
	if p.ctrl == nil {
		return
	}
	p.ctrl.SyncBoardToTrace()
}

// PushBayEnvToTrace broadcasts Aperture's live avionics bay envelope and flight
// condition to Trace over airframe-env/v1.
func (p *IronBirdBusPanel) PushBayEnvToTrace() {
	if p.ctrl == nil {
		return
	}
	p.ctrl.PublishAirframeEnvToTrace()
}

func (p *IronBirdBusPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	if p.ctrl != nil && p.ctrl.ConsumePendingIronBirdRun() {
		_, _ = p.inner.RunIronBird()
	}
	return p.inner.Layout(gtx, th)
}

func (p *IronBirdBusPanel) telemetry() systems.MeshTelemetry {
	if p.ctrl == nil {
		bp := mechatronics.DefaultFlightControllerBoard()
		return systems.MeshTelemetry{
			Source:          "default",
			Board:           bp,
			TotalBoardMassG: bp.MassG,
		}
	}
	snap := p.ctrl.SyncedBoardSnapshot()
	return systems.MeshTelemetry{
		Source:          snap.Source,
		Board:           snap.Mounted.Board,
		BoardSeq:        snap.Seq,
		StandoffCount:   len(snap.Standoffs),
		TotalBoardMassG: snap.TotalMassG,
	}
}
