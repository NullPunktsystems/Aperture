package panels

import (
	"fmt"
	"math"
	"sync"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/santokki/widget"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/aero/highlift"
	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/geom/controlmesh"
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

// HighLiftEvalSnapshot holds the computed high-lift aerodynamic increments,
// spoileron roll/drag coupling, and 3D hinge-axis clearance report.
type HighLiftEvalSnapshot struct {
	ModelRevision model.RevisionID
	Wing          highlift.WingConfig
	Aero          highlift.ConfigResult
	Spoiler       highlift.SpoilerResult
	Spoileron     highlift.SpoileronMixResult
	Clearance     controlmesh.ClearanceReport
	DeflectedCount int
	LastError     string
}

// HighLiftPanel provides interactive parametric controls and live readouts for
// Wave 6 Blob F1 (#161 high-lift flaps & slats, #162 spoilers/speedbrakes &
// spoileron mixing, and #163 3D hinge-axis deflection & clearance preview).
type HighLiftPanel struct {
	ctrl   *app.Controller
	inited bool
	list   widget.List

	resetBtn  widget.Clickable
	togShow3D widget.Clickable

	// Collapsible section headers
	catFlapClick      widget.Clickable
	catSpoilerClick   widget.Clickable
	catClearanceClick widget.Clickable
	flapOpen          bool
	spoilerOpen       bool
	clearanceOpen     bool

	// High-lift device selector & sliders
	deviceEnum     components.PropEnumState
	slDeflectDeg   widget.Float
	slFowlerPct    widget.Float
	slChordPct     widget.Float
	slEtaIn        widget.Float
	slEtaOut       widget.Float
	togCompanionLE widget.Clickable

	// Spoiler / speedbrake & spoileron mix controls
	spoilerEnum    components.PropEnumState
	slSymDumpPct   widget.Float
	slAileronDeg   widget.Float
	slSafeMarginMM widget.Float

	mu             sync.RWMutex
	OnSceneDirty   func()
	showControl3D  bool
	deviceSpec     highlift.DeviceSpec
	companionSlat  bool
	spoilerKind    highlift.SpoilerKind
	symDumpFrac    float64
	aileronRollDeg float64
	safeMarginM    float64
	snap           HighLiftEvalSnapshot
}

// NewHighLiftPanel constructs a self-contained HighLiftPanel bound to ctrl
// (ctrl may be nil for standalone headless testing).
func NewHighLiftPanel(ctrl *app.Controller) *HighLiftPanel {
	p := &HighLiftPanel{
		ctrl:          ctrl,
		flapOpen:      true,
		spoilerOpen:   true,
		clearanceOpen: true,
	}
	p.resetDefaultsLocked()
	p.Recompute()
	p.inited = true
	return p
}

// ID implements dock.Panel.
func (p *HighLiftPanel) ID() dock.PanelID { return "high_lift" }

// Title implements dock.Panel.
func (p *HighLiftPanel) Title() string { return "High-Lift & Control Clearance" }

// SetOnSceneDirty registers the Stage 2 viewport scene-rebuild callback.
func (p *HighLiftPanel) SetOnSceneDirty(fn func()) {
	p.mu.Lock()
	p.OnSceneDirty = fn
	p.mu.Unlock()
}

// ShowControlMesh reports whether the 3D controlmesh overlay (#163) is active.
func (p *HighLiftPanel) ShowControlMesh() bool {
	if p == nil {
		return false
	}
	p.mu.RLock()
	on := p.showControl3D
	p.mu.RUnlock()
	return on
}

// SetShowControlMesh toggles the 3D controlmesh overlay (#163) and notifies OnSceneDirty.
func (p *HighLiftPanel) SetShowControlMesh(on bool) {
	if p == nil {
		return
	}
	p.mu.Lock()
	p.showControl3D = on
	cb := p.OnSceneDirty
	p.mu.Unlock()
	if cb != nil {
		cb()
	}
}

func (p *HighLiftPanel) notifySceneDirty() {
	p.mu.RLock()
	cb := p.OnSceneDirty
	p.mu.RUnlock()
	if cb != nil {
		cb()
	}
}

func (p *HighLiftPanel) resetDefaultsLocked() {
	p.deviceSpec = highlift.DeviceSpec{
		ID:                  "primary_highlift",
		Name:                "Inboard Fowler Flap",
		Kind:                highlift.Fowler,
		EtaIn:               0.14,
		EtaOut:              0.56,
		ChordRatio:          0.28,
		ChordExtensionRatio: 0.22,
		DeflectionDeg:       32.0,
		HingeSweepDeg:       12.0,
	}
	p.companionSlat = true
	p.spoilerKind = highlift.FlightSpoiler
	p.symDumpFrac = 0.20
	p.aileronRollDeg = 12.0
	p.safeMarginM = 0.008
}

// Snapshot returns a thread-safe copy of the latest aerodynamic and 3D clearance state.
func (p *HighLiftPanel) Snapshot() HighLiftEvalSnapshot {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.snap
}

// SetDeviceKind updates the active high-lift device type and recomputes live metrics.
func (p *HighLiftPanel) SetDeviceKind(kind highlift.DeviceKind) {
	if !kind.IsValid() {
		return
	}
	p.mu.Lock()
	p.deviceSpec.Kind = kind
	if kind.IsLeadingEdge() && p.deviceSpec.DeflectionDeg < 0 {
		p.deviceSpec.DeflectionDeg = 22.0
	}
	if kind == highlift.Plain || kind == highlift.Split {
		p.deviceSpec.ChordExtensionRatio = 0
	}
	p.mu.Unlock()
	p.Recompute()
}

// SetDeflectionAndExtension updates flap/slat deflection [deg] and Fowler chord extension [0..0.50].
func (p *HighLiftPanel) SetDeflectionAndExtension(deflectDeg, extRatio float64) {
	if math.IsNaN(deflectDeg) || math.IsInf(deflectDeg, 0) || math.IsNaN(extRatio) || math.IsInf(extRatio, 0) {
		return
	}
	p.mu.Lock()
	if deflectDeg < 0 && p.deviceSpec.Kind.IsLeadingEdge() {
		deflectDeg = 0
	}
	p.deviceSpec.DeflectionDeg = clampPanelFloat(deflectDeg, -15, 65)
	p.deviceSpec.ChordExtensionRatio = clampPanelFloat(extRatio, 0, 0.45)
	p.mu.Unlock()
	p.Recompute()
}

// SetSpanRange updates [etaIn, etaOut] span stations and recomputes 3D clearance.
func (p *HighLiftPanel) SetSpanRange(etaIn, etaOut float64) {
	if math.IsNaN(etaIn) || math.IsInf(etaIn, 0) || math.IsNaN(etaOut) || math.IsInf(etaOut, 0) {
		return
	}
	p.mu.Lock()
	in := clampPanelFloat(etaIn, 0.0, 0.85)
	out := clampPanelFloat(etaOut, in+0.08, 0.98)
	p.deviceSpec.EtaIn = in
	p.deviceSpec.EtaOut = out
	p.mu.Unlock()
	p.Recompute()
}

// SetSpoilerCommands updates spoiler mode, symmetric dump fraction [0,1], and aileron roll input [deg].
func (p *HighLiftPanel) SetSpoilerCommands(kind highlift.SpoilerKind, dumpFrac, aileronDeg float64) {
	if !kind.IsValid() || math.IsNaN(dumpFrac) || math.IsInf(dumpFrac, 0) || math.IsNaN(aileronDeg) || math.IsInf(aileronDeg, 0) {
		return
	}
	p.mu.Lock()
	p.spoilerKind = kind
	p.symDumpFrac = clampPanelFloat(dumpFrac, 0, 1)
	p.aileronRollDeg = clampPanelFloat(aileronDeg, -30, 30)
	p.mu.Unlock()
	p.Recompute()
}

func (p *HighLiftPanel) currentModel() *model.AircraftModel {
	if p.ctrl == nil || p.ctrl.Store == nil {
		return nil
	}
	return p.ctrl.Store.Snapshot()
}

// Recompute evaluates high-lift aerodynamics, spoiler/spoileron increments, and
// 3D swept+dihedral hinge clearance collisions against neighbor surfaces and fuselage OML.
func (p *HighLiftPanel) Recompute() {
	cur := p.currentModel()

	p.mu.RLock()
	dev := p.deviceSpec
	withSlat := p.companionSlat
	spKind := p.spoilerKind
	dumpFrac := p.symDumpFrac
	ailDeg := p.aileronRollDeg
	safeMarginM := p.safeMarginM
	p.mu.RUnlock()

	wingCfg := highlift.WingConfigFromModel(cur)
	dev.HingeSweepDeg = wingCfg.SweepQuarterChordDeg

	devices := []highlift.DeviceSpec{dev}
	if withSlat && !dev.Kind.IsLeadingEdge() {
		devices = append(devices, highlift.DeviceSpec{
			ID:                  "companion_le_slat",
			Name:                "Outboard LE Slat",
			Kind:                highlift.LeadingEdgeSlat,
			EtaIn:               0.18,
			EtaOut:              0.94,
			ChordRatio:          0.16,
			ChordExtensionRatio: 0.08,
			DeflectionDeg:       24.0,
			HingeSweepDeg:       wingCfg.SweepQuarterChordDeg + 2.0,
		})
	}

	var errs []string
	aeroRes, err := highlift.EvaluateConfiguration(wingCfg, devices)
	if err != nil {
		errs = append(errs, err.Error())
	}

	spMaxDeg := 45.0
	if spKind == highlift.GroundLiftDump {
		spMaxDeg = 62.0
	} else if spKind == highlift.FuselageSpeedbrake {
		spMaxDeg = 55.0
	}
	spSpec := highlift.SpoilerSpec{
		ID:            "active_spoiler",
		Name:          spKind.Label(),
		Kind:          spKind,
		EtaIn:         0.36,
		EtaOut:        0.74,
		ChordRatio:    0.15,
		HingeXFrac:    0.66,
		HingeSweepDeg: wingCfg.SweepQuarterChordDeg,
		AreaRatio:     0.055,
		DeflectionDeg: dumpFrac * spMaxDeg,
	}
	spRes, serr := highlift.EvaluateSpoiler(wingCfg, spSpec)
	if serr != nil {
		errs = append(errs, serr.Error())
	}

	spOnCfg := highlift.DefaultSpoileronConfig()
	spOnCfg.Wing = wingCfg
	spOnCfg.HingeSweepDeg = wingCfg.SweepQuarterChordDeg
	mixRes, merr := highlift.ComputeSpoileronMixWithConfig(spOnCfg, ailDeg, dumpFrac)
	if merr != nil {
		errs = append(errs, merr.Error())
	}

	combinedAero := highlift.ApplySpoilersToConfig(aeroRes, spRes)
	clearRep, surfCount, cerr := evaluate3DHingeClearance(cur, dev, mixRes, ailDeg, safeMarginM)
	if cerr != nil {
		errs = append(errs, cerr.Error())
	}

	var rev model.RevisionID
	if cur != nil {
		rev = cur.Revision
	}
	errStr := ""
	if len(errs) > 0 {
		errStr = errs[0]
	}

	p.mu.Lock()
	p.snap = HighLiftEvalSnapshot{
		ModelRevision:  rev,
		Wing:           wingCfg,
		Aero:           combinedAero,
		Spoiler:        spRes,
		Spoileron:      mixRes,
		Clearance:      clearRep,
		DeflectedCount: surfCount,
		LastError:      errStr,
	}
	p.mu.Unlock()
	if p.ctrl != nil {
		p.ctrl.SetWave6HighLiftConfig(app.Wave6HighLiftBundle{
			Devices:  devices,
			Spoilers: []highlift.SpoilerSpec{spSpec},
		})
	}
	if p.inited {
		p.notifySceneDirty()
	}
}

func evaluate3DHingeClearance(
	m *model.AircraftModel,
	dev highlift.DeviceSpec,
	mix highlift.SpoileronMixResult,
	aileronRollDeg float64,
	safeMarginM float64,
) (controlmesh.ClearanceReport, int, error) {
	ew, fuseMesh := resolvePreviewGeometry(m)
	if ew == nil {
		return controlmesh.ClearanceReport{}, 0, nil
	}

	surfKind := controlmesh.SurfaceFlap
	if dev.Kind.IsLeadingEdge() {
		surfKind = controlmesh.SurfaceSlat
	}
	extRatio := dev.ChordExtensionRatio
	if dev.Kind == highlift.Plain || dev.Kind == highlift.Split {
		extRatio = 0
	}

	var bodies []controlmesh.ColliderBody
	surfCount := 0

	primarySurf, err := controlmesh.BuildWingControlSurface(ew, controlmesh.ControlSurfaceSpec3D{
		ID:                   "highlift_right",
		Name:                 dev.Kind.Label(),
		Kind:                 surfKind,
		Side:                 controlmesh.SideRight,
		EtaIn:                dev.EtaIn,
		EtaOut:               dev.EtaOut,
		ChordRatio:           dev.ChordRatio,
		DeflectionDeg:        dev.DeflectionDeg,
		FowlerExtensionRatio: extRatio,
		TrackDroopDeg:        5.0,
	}, 701)
	if err != nil {
		return controlmesh.ClearanceReport{}, 0, err
	}
	bodies = append(bodies, controlmesh.ColliderFromSurface(primarySurf))
	surfCount++

	// Adjacent outboard starboard aileron [0.60, 0.94] deflecting opposite to roll-right command.
	ailSurf, err := controlmesh.BuildWingControlSurface(ew, controlmesh.ControlSurfaceSpec3D{
		ID:            "aileron_right",
		Name:          "Outboard Aileron",
		Kind:          controlmesh.SurfaceAileron,
		Side:          controlmesh.SideRight,
		EtaIn:         0.60,
		EtaOut:        0.94,
		ChordRatio:    0.24,
		DeflectionDeg: -aileronRollDeg,
	}, 702)
	if err == nil {
		bodies = append(bodies, controlmesh.ColliderFromSurface(ailSurf))
		surfCount++
	}

	// Upper-surface starboard spoileron when deployed above 1 deg.
	if mix.RightDeflectDeg > 1.0 {
		spSurf, serr := controlmesh.BuildWingControlSurface(ew, controlmesh.ControlSurfaceSpec3D{
			ID:            "spoiler_right",
			Name:          "Starboard Spoileron",
			Kind:          controlmesh.SurfaceSpoiler,
			Side:          controlmesh.SideRight,
			EtaIn:         0.38,
			EtaOut:        0.58,
			ChordRatio:    0.14,
			HingeFracIn:   0.52,
			HingeFracOut:  0.52,
			DeflectionDeg: mix.RightDeflectDeg,
		}, 703)
		if serr == nil {
			bodies = append(bodies, controlmesh.ColliderFromSurface(spSurf))
			surfCount++
		}
	}

	if fuseMesh != nil && len(fuseMesh.Faces) > 0 {
		bodies = append(bodies, controlmesh.ColliderFromOMLMesh("fuselage_oml", "Fuselage OML", fuseMesh))
	}

	rep, err := controlmesh.DetectClearanceCollisions(bodies, controlmesh.ClearanceOptions{
		MinSafeClearanceM: safeMarginM,
	})
	return rep, surfCount, err
}

func resolvePreviewGeometry(m *model.AircraftModel) (*component.EvaluatedWing, *mesh.PanelMesh) {
	if m != nil {
		var ew *component.EvaluatedWing
		for _, ws := range m.Geometry.Wings {
			if evalW, err := component.EvaluateWing(ws, 25); err == nil && evalW != nil {
				ew = evalW
				if ws.Role == "main_wing" || ws.Role == "wing" {
					break
				}
			}
		}
		var fm *mesh.PanelMesh
		for _, fs := range m.Geometry.Fuselages {
			if fs.IsCanopy() {
				continue
			}
			if ef, err := component.EvaluateFuselage(fs, 20); err == nil && ef != nil {
				fm = mesh.BuildFuselageMesh(ef, 1, 0)
				if fm != nil && len(fm.Faces) > 0 {
					break
				}
			}
		}
		if ew != nil {
			return ew, fm
		}
	}

	// Default swept-dihedral reference wing + fuselage OML when model has 0 wings.
	const d2r = math.Pi / 180.0
	ws := model.WingSpec{
		ID:        "ref_main_wing",
		Name:      "Reference Swept Wing",
		Role:      "main_wing",
		Symmetric: true,
		OriginCAD: math3d.Vec3{X: 3.0, Y: 0.62, Z: 0.0},
		Sections: []model.WingSection{
			{SpanY: 0.0, Chord: 2.10, SweepRad: 16 * d2r, Dihedral: 4 * d2r, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
			{SpanY: 5.2, Chord: 1.05, SweepRad: 16 * d2r, Dihedral: 4 * d2r, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2410"}},
		},
	}
	ew, _ := component.EvaluateWing(ws, 25)

	fs := model.FuselageSpec{
		ID:   "ref_fuselage",
		Name: "Reference Fuselage",
		Sections: []model.FuselageSection{
			{StationX: 0.0, Width: 0.20, Height: 0.20, Shape: "ellipse"},
			{StationX: 2.0, Width: 1.44, Height: 1.52, Shape: "ellipse"},
			{StationX: 6.4, Width: 1.44, Height: 1.52, Shape: "ellipse"},
			{StationX: 9.6, Width: 0.26, Height: 0.26, Shape: "ellipse"},
		},
	}
	var fm *mesh.PanelMesh
	if ef, err := component.EvaluateFuselage(fs, 20); err == nil && ef != nil {
		fm = mesh.BuildFuselageMesh(ef, 1, 0)
	}
	return ew, fm
}

// Layout renders the complete HighLiftPanel using Gongjang-core/pkg/ui/components
// and active theme tokens in both Precision Dark and Technical Daylight modes.
func (p *HighLiftPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	if !p.inited {
		p.mu.Lock()
		p.resetDefaultsLocked()
		p.inited = true
		p.mu.Unlock()
		p.Recompute()
	}

	if cur := p.currentModel(); cur != nil && cur.Revision != p.Snapshot().ModelRevision {
		p.Recompute()
	}

	snap := p.Snapshot()
	var rows []layout.Widget

	rows = append(rows, func(gtx layout.Context) layout.Dimensions {
		return p.layoutSummaryHeader(gtx, th, snap)
	})
	rows = append(rows, func(gtx layout.Context) layout.Dimensions {
		return p.layoutAeroKPIGrid(gtx, th, snap)
	})
	rows = append(rows, p.layoutHighLiftControls(th)...)
	rows = append(rows, p.layoutSpoilerControls(th, snap)...)
	rows = append(rows, p.layoutClearanceSection(th, snap)...)

	p.list.Axis = layout.Vertical
	return panelScrollList(gtx, th, &p.list, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
		return rows[i](gtx)
	})
}

func (p *HighLiftPanel) layoutSummaryHeader(gtx layout.Context, th *theme.Theme, snap HighLiftEvalSnapshot) layout.Dimensions {
	badgeTxt, badgeTone := clearanceStatusBadge(snap.Clearance)
	headline := fmt.Sprintf("CLmax %.2f (%+.2f) | Stall %.1f deg | Min 3D Gap %+.1f mm",
		snap.Aero.EffectiveCLMax, snap.Aero.DeltaCLMax,
		snap.Aero.EffectiveAlphaStallDeg, snap.Clearance.MinClearanceM*1000.0)
	if snap.LastError != "" {
		headline = snap.LastError
	}

	return layout.Inset{Top: unit.Dp(6), Bottom: unit.Dp(6), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return components.TonalCard(gtx, th, layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10), Top: unit.Dp(8), Bottom: unit.Dp(8)}, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							lbl := panelLabel(th, "High-Lift & 3D Hinge Preview")
							lbl.TextSize = unit.Sp(13)
							lbl.Color = th.Pal.TextPrimary
							return lbl.Layout(gtx)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return components.Badge(gtx, th, badgeTxt, badgeTone)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Inset{Left: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								on := p.ShowControlMesh()
								return components.ToolButton(gtx, th, &p.togShow3D, "3D Mesh", on, func() {
									p.SetShowControlMesh(!on)
								})
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Inset{Left: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return components.Button(gtx, th, &p.resetBtn, "Reset", components.ButtonSecondary, components.ButtonCompact, false, func() {
									p.mu.Lock()
									p.resetDefaultsLocked()
									p.mu.Unlock()
									p.Recompute()
								})
							})
						}),
					)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Top: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						lbl := panelLabel(th, headline)
						lbl.TextSize = unit.Sp(12)
						lbl.Color = th.Pal.TextSecondary
						return lbl.Layout(gtx)
					})
				}),
			)
		})
	})
}

func (p *HighLiftPanel) layoutAeroKPIGrid(gtx layout.Context, th *theme.Theme, snap HighLiftEvalSnapshot) layout.Dimensions {
	clTone := components.ToneNominal
	if snap.Aero.DeltaCLMax < 0 {
		clTone = components.ToneCaution
	}
	metrics := []components.KPI{
		{
			Label: "Delta CL_max",
			Value: fmt.Sprintf("%+.3f", snap.Aero.DeltaCLMax),
			Tone:  clTone,
		},
		{
			Label: "Delta CD_0",
			Value: fmt.Sprintf("%+.4f", snap.Aero.DeltaCD0),
			Tone:  components.ToneNeutral,
		},
		{
			Label: "Delta Cm_0",
			Value: fmt.Sprintf("%+.3f", snap.Aero.DeltaCm0),
			Tone:  components.ToneNeutral,
		},
	}
	return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return components.KPIGrid(gtx, th, 3, metrics)
	})
}

func (p *HighLiftPanel) layoutHighLiftControls(th *theme.Theme) []layout.Widget {
	p.mu.RLock()
	dev := p.deviceSpec
	withSlat := p.companionSlat
	p.mu.RUnlock()

	extPct := dev.ChordExtensionRatio * 100.0
	chordPct := dev.ChordRatio * 100.0
	minDefl := -10.0
	if dev.Kind.IsLeadingEdge() {
		minDefl = 0.0
	}
	components.SetSliderNorm(&p.slDeflectDeg, dev.DeflectionDeg, minDefl, 60.0)
	components.SetSliderNorm(&p.slFowlerPct, extPct, 0.0, 40.0)
	components.SetSliderNorm(&p.slChordPct, chordPct, 10.0, 45.0)
	components.SetSliderNorm(&p.slEtaIn, dev.EtaIn, 0.00, 0.55)
	components.SetSliderNorm(&p.slEtaOut, dev.EtaOut, 0.30, 0.96)

	deviceLabels := make([]string, 0, len(highlift.AllDeviceKinds()))
	labelToKind := make(map[string]highlift.DeviceKind, len(highlift.AllDeviceKinds()))
	for _, k := range highlift.AllDeviceKinds() {
		lbl := k.Label()
		deviceLabels = append(deviceLabels, lbl)
		labelToKind[lbl] = k
	}

	var rows []layout.Widget
	rows = append(rows, func(gtx layout.Context) layout.Dimensions {
		return components.PropCategoryHeader(gtx, th, &p.catFlapClick, "High-Lift Flaps & Slats", p.flapOpen, func() {
			p.flapOpen = !p.flapOpen
		})
	})
	if !p.flapOpen {
		return rows
	}

	rows = append(rows,
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowEnum(gtx, th, &p.deviceEnum, "Device Type", dev.Kind.Label(), deviceLabels, false, func(sel string) {
				if k, ok := labelToKind[sel]; ok {
					p.SetDeviceKind(k)
				}
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Deflection", fmt.Sprintf("%.1f deg", dev.DeflectionDeg), &p.slDeflectDeg, dev.DeflectionDeg, minDefl, 60.0)
			if ev.Changed || ev.DragEnd {
				p.SetDeflectionAndExtension(ev.Value, dev.ChordExtensionRatio)
			}
			return dims
		},
		func(gtx layout.Context) layout.Dimensions {
			dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Fowler Extension", fmt.Sprintf("%.1f%% c", extPct), &p.slFowlerPct, extPct, 0.0, 40.0)
			if ev.Changed || ev.DragEnd {
				p.SetDeflectionAndExtension(dev.DeflectionDeg, ev.Value/100.0)
			}
			return dims
		},
		func(gtx layout.Context) layout.Dimensions {
			dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Chord Ratio", fmt.Sprintf("%.0f%% c", chordPct), &p.slChordPct, chordPct, 10.0, 45.0)
			if ev.Changed || ev.DragEnd {
				p.mu.Lock()
				p.deviceSpec.ChordRatio = clampPanelFloat(ev.Value/100.0, 0.10, 0.45)
				p.mu.Unlock()
				p.Recompute()
			}
			return dims
		},
		func(gtx layout.Context) layout.Dimensions {
			dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Inboard Eta", fmt.Sprintf("%.2f", dev.EtaIn), &p.slEtaIn, dev.EtaIn, 0.00, 0.55)
			if ev.Changed || ev.DragEnd {
				p.SetSpanRange(ev.Value, math.Max(dev.EtaOut, ev.Value+0.08))
			}
			return dims
		},
		func(gtx layout.Context) layout.Dimensions {
			dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Outboard Eta", fmt.Sprintf("%.2f", dev.EtaOut), &p.slEtaOut, dev.EtaOut, 0.30, 0.96)
			if ev.Changed || ev.DragEnd {
				p.SetSpanRange(math.Min(dev.EtaIn, ev.Value-0.08), ev.Value)
			}
			return dims
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowToggle(gtx, th, "Companion LE Slat", withSlat, true, &p.togCompanionLE, func() {
				p.mu.Lock()
				p.companionSlat = !p.companionSlat
				p.mu.Unlock()
				p.Recompute()
			})
		},
	)
	return rows
}

func (p *HighLiftPanel) layoutSpoilerControls(th *theme.Theme, snap HighLiftEvalSnapshot) []layout.Widget {
	p.mu.RLock()
	spKind := p.spoilerKind
	dumpPct := p.symDumpFrac * 100.0
	ailDeg := p.aileronRollDeg
	p.mu.RUnlock()

	components.SetSliderNorm(&p.slSymDumpPct, dumpPct, 0.0, 100.0)
	components.SetSliderNorm(&p.slAileronDeg, ailDeg, -25.0, 25.0)

	spLabels := make([]string, 0, len(highlift.AllSpoilerKinds()))
	labelToSp := make(map[string]highlift.SpoilerKind, len(highlift.AllSpoilerKinds()))
	for _, k := range highlift.AllSpoilerKinds() {
		lbl := k.Label()
		spLabels = append(spLabels, lbl)
		labelToSp[lbl] = k
	}

	var rows []layout.Widget
	rows = append(rows, func(gtx layout.Context) layout.Dimensions {
		return components.PropCategoryHeader(gtx, th, &p.catSpoilerClick, "Spoilers, Speedbrake & Spoileron Mix", p.spoilerOpen, func() {
			p.spoilerOpen = !p.spoilerOpen
		})
	})
	if !p.spoilerOpen {
		return rows
	}

	mix := snap.Spoileron
	rows = append(rows,
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowEnum(gtx, th, &p.spoilerEnum, "Spoiler Mode", spKind.Label(), spLabels, false, func(sel string) {
				if k, ok := labelToSp[sel]; ok {
					p.SetSpoilerCommands(k, dumpPct/100.0, ailDeg)
				}
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Symmetric Dump", fmt.Sprintf("%.0f%%", dumpPct), &p.slSymDumpPct, dumpPct, 0.0, 100.0)
			if ev.Changed || ev.DragEnd {
				p.SetSpoilerCommands(spKind, ev.Value/100.0, ailDeg)
			}
			return dims
		},
		func(gtx layout.Context) layout.Dimensions {
			dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Roll Aileron Cmd", fmt.Sprintf("%+.1f deg", ailDeg), &p.slAileronDeg, ailDeg, -25.0, 25.0)
			if ev.Changed || ev.DragEnd {
				p.SetSpoilerCommands(spKind, dumpPct/100.0, ev.Value)
			}
			return dims
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Spoileron L / R",
				fmt.Sprintf("%.1f deg / %.1f deg", mix.LeftDeflectDeg, mix.RightDeflectDeg), false)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Roll Cl / Yaw Cn",
				fmt.Sprintf("%+.4f / %+.4f", mix.DeltaCl, mix.DeltaCn), true)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Dump dCL / dCD0",
				fmt.Sprintf("%+.3f / %+.4f", snap.Spoiler.DeltaCL, snap.Spoiler.DeltaCD0), false)
		},
	)
	return rows
}

func (p *HighLiftPanel) layoutClearanceSection(th *theme.Theme, snap HighLiftEvalSnapshot) []layout.Widget {
	p.mu.RLock()
	marginMM := p.safeMarginM * 1000.0
	p.mu.RUnlock()
	components.SetSliderNorm(&p.slSafeMarginMM, marginMM, 1.0, 40.0)

	var rows []layout.Widget
	rows = append(rows, func(gtx layout.Context) layout.Dimensions {
		return components.PropCategoryHeader(gtx, th, &p.catClearanceClick, "3D Hinge Clearance & Collision Check", p.clearanceOpen, func() {
			p.clearanceOpen = !p.clearanceOpen
		})
	})
	if !p.clearanceOpen {
		return rows
	}

	rows = append(rows,
		func(gtx layout.Context) layout.Dimensions {
			dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Safe Gap Limit", fmt.Sprintf("%.1f mm", marginMM), &p.slSafeMarginMM, marginMM, 1.0, 40.0)
			if ev.Changed || ev.DragEnd {
				p.mu.Lock()
				p.safeMarginM = clampPanelFloat(ev.Value/1000.0, 0.001, 0.040)
				p.mu.Unlock()
				p.Recompute()
			}
			return dims
		},
		func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(10), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layoutClearanceTable(gtx, th, snap.Clearance)
			})
		},
	)
	return rows
}

func clearanceStatusBadge(rep controlmesh.ClearanceReport) (string, components.Tone) {
	if rep.HasCollision {
		return fmt.Sprintf("%d CLASH", rep.CollisionCount), components.ToneCritical
	}
	if rep.WarningCount > 0 {
		return fmt.Sprintf("%d MARGIN", rep.WarningCount), components.ToneCaution
	}
	if rep.CheckedPairs == 0 {
		return "IDLE", components.ToneNeutral
	}
	return "CLEAR", components.ToneNominal
}

func layoutClearanceTable(gtx layout.Context, th *theme.Theme, rep controlmesh.ClearanceReport) layout.Dimensions {
	if len(rep.Pairs) == 0 {
		lbl := panelLabel(th, "No control-surface clearance pairs available.")
		lbl.TextSize = unit.Sp(12)
		lbl.Color = th.Pal.TextMuted
		return lbl.Layout(gtx)
	}
	tableRows := make([][]components.TableCell, 0, len(rep.Pairs))
	for _, pr := range rep.Pairs {
		status := "CLEAR"
		tone := components.ToneNominal
		if pr.Colliding {
			status = "CLASH"
			tone = components.ToneCritical
		} else if pr.MarginWarning {
			status = "WARN"
			tone = components.ToneCaution
		}
		pairName := pr.NameA + " vs " + pr.NameB
		if pr.NameA == "" || pr.NameB == "" {
			pairName = pr.IDA + " vs " + pr.IDB
		}
		hlInfo := fmt.Sprintf("%d seg / %d tri", len(pr.HighlightSegments), len(pr.HighlightTriangles))
		tableRows = append(tableRows, []components.TableCell{
			{Text: status, IsBadge: true, Tone: tone},
			{Text: pairName},
			{Text: fmt.Sprintf("%+.1f mm", pr.ClearanceM*1000.0)},
			{Text: hlInfo},
		})
	}
	return components.DenseGridTable(
		gtx, th,
		[]string{"State", "Surface Pair", "Min Gap", "Preview"},
		[]float32{0.75, 1.85, 0.85, 1.05},
		tableRows,
	)
}

func clampPanelFloat(v, lo, hi float64) float64 {
	if math.IsNaN(v) {
		return lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
