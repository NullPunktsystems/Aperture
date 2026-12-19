package panels

import (
	"fmt"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/systems"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

// CockpitSystemsPanel provides Aperture's interactive Cockpit, Electrical Power Grid,
// Fuel & Hydraulic Piping, and Articulated Mechanisms Studio backed by
// Gongjang-core/pkg/ui/systems.SystemsPanel.
type CockpitSystemsPanel struct {
	ctrl  *app.Controller
	inner *systems.SystemsPanel
}

// NewCockpitSystemsPanel constructs the interactive Cockpit & Vehicle Systems Studio panel.
func NewCockpitSystemsPanel(ctrl *app.Controller) *CockpitSystemsPanel {
	p := &CockpitSystemsPanel{ctrl: ctrl}
	p.inner = systems.NewSystemsPanel("Cockpit & Systems", p.snapshot, systems.PlantCallbacks{
		OnColdDark: func() {
			if ctrl != nil {
				_ = ctrl.VehicleColdAndDark()
			}
		},
		OnQuickStart: func() {
			if ctrl != nil {
				_ = ctrl.VehicleQuickStart()
			}
		},
		OnStep: func(dtSec float64) {
			if ctrl != nil {
				_, _ = ctrl.StepVehiclePlant(dtSec)
			}
		},
		OnSetAutoSim: func(on bool) {
			if ctrl != nil {
				ctrl.SetVehicleAutoSim(on)
			}
		},
		OnToggleSwitch: func(id string, on bool) {
			if ctrl != nil {
				_ = ctrl.SetCockpitToggle(id, on)
			}
		},
		OnSetDetent: func(id string, idx int) {
			if ctrl != nil {
				_ = ctrl.SetCockpitDetent(id, idx)
			}
		},
		OnSetAnalog: func(id string, val float64) {
			if ctrl != nil {
				_ = ctrl.SetCockpitAnalog(id, val)
			}
		},
		OnSetAxis2D: func(_ string, x, y float64) {
			if ctrl != nil {
				_ = ctrl.SetCockpitAnalog("roll", x)
				_ = ctrl.SetCockpitAnalog("pitch", y)
			}
		},
		OnToggleBreaker: func(id string) {
			if ctrl != nil {
				_, _ = ctrl.ToggleBreaker(id)
			}
		},
		OnInjectFault: func(id string) {
			if ctrl != nil {
				_ = ctrl.InjectPlantFault(id)
			}
		},
		OnRepairFaults: func() {
			if ctrl != nil {
				_ = ctrl.InjectPlantFault("clear_faults")
			}
		},
	})
	return p
}

func (p *CockpitSystemsPanel) ID() dock.PanelID { return "cockpit_systems" }
func (p *CockpitSystemsPanel) Title() string    { return "Cockpit & Systems" }

func (p *CockpitSystemsPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	return p.inner.Layout(gtx, th)
}

func (p *CockpitSystemsPanel) snapshot() systems.Snapshot {
	if p.ctrl == nil {
		return systems.Snapshot{}
	}
	s := p.ctrl.VehicleSystemsSnapshot()
	out := systems.Snapshot{
		SimTimeSec:       s.SimTimeSec,
		AutoSim:          s.AutoSim,
		ControllerOnline: s.ComputerOnline,
		LastActionMsg:    s.LastActionMsg,
		Power:            s.Power,
		Fluid:            s.Fluid,
		Deck:             s.Deck,
		Annunciators:     s.Annunciators,
		Events:           s.Events,
		Mesh: systems.MeshTelemetry{
			HILActive:      s.HILActive,
			HILFaultActive: s.HILFaultActive,
		},
	}
	for _, e := range s.Engines {
		st := "OFF"
		switch {
		case e.Flameout:
			st = "FLAMEOUT"
		case e.Running:
			st = "RUN"
		case e.Starting:
			st = "START"
		}
		out.Propulsion = append(out.Propulsion, systems.PropulsionUnit{
			ID:       e.ID,
			Name:     e.Name,
			Status:   st,
			RPM:      e.CurrentRPM,
			TempC:    e.EGT_C,
			OutputKN: e.ThrustN / 1000.0,
			Running:  e.Running,
			Starting: e.Starting,
			Fault:    e.Flameout,
		})
	}
	if s.Kinematics != nil {
		for _, j := range s.Kinematics.Joints {
			out.Mechanisms = append(out.Mechanisms, systems.MechanismReadout{
				Name:   j.ID,
				Value:  fmt.Sprintf("%+.1f°", j.AngleDeg),
				Active: j.ActuatorActive,
			})
		}
	}
	var hydRuptured, cableSevered, fuelShutoff bool
	if s.Fluid != nil {
		if pipe, ok := s.Fluid.Pipes["pipe_hyd_main"]; ok {
			hydRuptured = pipe.Ruptured
		}
		if v, ok := s.Fluid.Valves["valve_fuel_shutoff_l"]; ok && v.OpenFraction < 0.05 {
			fuelShutoff = true
		}
	}
	if s.Power != nil {
		if cab, ok := s.Power.Cables["cable_batt_main"]; ok {
			cableSevered = cab.Severed
		}
	}
	out.Faults = []systems.FaultControl{
		{ID: "rupture_hyd_pipe", Label: "Rupture Hyd Pipe", Active: hydRuptured},
		{ID: "sever_main_cable", Label: "Sever Main Cable", Active: cableSevered},
		{ID: "fuel_shutoff", Label: "Fuel Shutoff", Active: fuelShutoff},
	}
	return out
}
