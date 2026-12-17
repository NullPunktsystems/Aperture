package panels

import (
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	flightfcs "github.com/NullPunktsystems/Aperture/pkg/flight/fcs"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
)

// ID implements dock.Panel for KinematicsPanel (#164-#167).
func (p *KinematicsPanel) ID() dock.PanelID { return "kinematics" }

// Title implements dock.Panel for KinematicsPanel (#164-#167).
func (p *KinematicsPanel) Title() string { return "Kinematics & Ducted" }

// SetFlightPhaseIdx switches FCSMixerPanel's active canonical flight phase and
// syncs preview flight condition from the active PhaseBook.
func (p *FCSMixerPanel) SetFlightPhaseIdx(idx int) {
	p.ensureInit()
	if idx < 0 || idx >= len(flightfcs.CanonicalPhases) {
		return
	}
	p.prevPhaseID = flightfcs.CanonicalPhases[p.activePhaseIdx]
	p.activePhaseIdx = idx
	p.blendFrac = 1.0
	sched := p.ActiveSchedule()
	p.PreviewCond.DynamicPressurePa = sched.EffectiveDynamicPressurePa()
	p.PreviewCond.AlphaDeg = sched.Trim.AlphaTrimDeg
}

// RegisterWave6Panels mounts all four Wave 6 engineering workbench panels into
// the shared dock registry:
//   - "high_lift":  Blob F1 High-Lift, Spoilers & 3D Hinge Clearance (#161-#163)
//   - "kinematics": Blob F2 3D Joints, Variable-Sweep/Fold, Tilt/TVC & EDF (#164-#167)
//   - "fcs_mixer":  Blob F3 Switchable Flight Phases, Control Mixer & Sim Export (#168-#170)
//   - "composites": Blob F5 Volumetric Slosh Tanks, CLT Composites & Ply-Book (#174-#177)
func RegisterWave6Panels(reg map[dock.PanelID]dock.Panel, ctrl *app.Controller) {
	if reg == nil {
		return
	}
	fcsPanel := NewFCSMixerPanel(ctrl)
	compPanel := NewCompositesPanel(ctrl)
	if ctrl != nil {
		fcsPanel.Phases = ctrl.Wave6PhaseBook()
		fcsPanel.Mixer = ctrl.Wave6MixerConfig()
		ctrl.SetWave6Laminate("main_wing", compPanel.Laminate())
	}
	reg["high_lift"] = NewHighLiftPanel(ctrl)
	reg["kinematics"] = NewKinematicsPanel(ctrl)
	reg["fcs_mixer"] = fcsPanel
	reg["composites"] = compPanel
}
