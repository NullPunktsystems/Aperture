package panels

import (
	"fmt"
	"math"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	cadimport "github.com/NullPunktsystems/Aperture/pkg/cad/import"
	"github.com/NullPunktsystems/Aperture/pkg/geom/tanks"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

var (
	tankMediumLabels = []string{"Jet-A", "Avgas 100LL", "LH2", "Water Ballast"}
	tankMediumKinds  = []tanks.FluidMedium{
		tanks.MediumJetA,
		tanks.MediumAvgas100LL,
		tanks.MediumLH2,
		tanks.MediumWaterBallast,
	}
)

// TankBoundsConfig stores user-authored conformal wingbox and fuselage tank
// bounds (#174) replacing fixed defaults.
type TankBoundsConfig struct {
	WingEtaIn     float64
	WingEtaOut    float64
	FrontSparFrac float64
	RearSparFrac  float64
	FusXStartFrac float64
	FusXEndFrac   float64
	FusFloorZFrac float64
	FusCeilZFrac  float64
	Medium        tanks.FluidMedium
}

type compositesW8State struct {
	bounds       TankBoundsConfig
	sloshRollDeg float64
	lastRoll     float64
	medIdx       int
	medClicks    [4]widget.Clickable

	slWingEtaIn  widget.Float
	slWingEtaOut widget.Float
	slFrontSpar  widget.Float
	slRearSpar   widget.Float
	slFusXStart  widget.Float
	slFusXEnd    widget.Float
	slFusFloorZ  widget.Float
	slFusCeilZ   widget.Float
	slTankRoll   widget.Float

	envList        widget.List
	envDelClicks   map[string]*widget.Clickable
	btnClearEnvs   widget.Clickable
	togShowTanks3D widget.Clickable
	showTanks3D    bool
}

func defaultTankBoundsConfig() TankBoundsConfig {
	return TankBoundsConfig{
		WingEtaIn:     0.12,
		WingEtaOut:    0.78,
		FrontSparFrac: 0.18,
		RearSparFrac:  0.66,
		FusXStartFrac: 0.30,
		FusXEndFrac:   0.62,
		FusFloorZFrac: 0.05,
		FusCeilZFrac:  0.55,
		Medium:        tanks.MediumJetA,
	}
}

func (p *CompositesPanel) initW8() {
	p.w8.bounds = defaultTankBoundsConfig()
	p.w8.sloshRollDeg = 0.0
	p.w8.medIdx = 0
	p.w8.envList.Axis = layout.Vertical
	p.w8.envDelClicks = make(map[string]*widget.Clickable)

	if p.ctrl != nil {
		cfg := p.ctrl.Wave6TanksConfig()
		if len(cfg.Wingbox) > 0 {
			wb := cfg.Wingbox[0]
			if wb.EtaIn >= 0 && wb.EtaOut > wb.EtaIn+0.04 {
				p.w8.bounds.WingEtaIn = clampPanelFloat(wb.EtaIn, 0.02, 0.70)
				p.w8.bounds.WingEtaOut = clampPanelFloat(wb.EtaOut, p.w8.bounds.WingEtaIn+0.05, 0.95)
			}
			if wb.FrontSparFrac > 0 && wb.RearSparFrac > wb.FrontSparFrac+0.06 {
				p.w8.bounds.FrontSparFrac = clampPanelFloat(wb.FrontSparFrac, 0.10, 0.45)
				p.w8.bounds.RearSparFrac = clampPanelFloat(wb.RearSparFrac, p.w8.bounds.FrontSparFrac+0.08, 0.85)
			}
			if wb.Medium != "" {
				p.w8.bounds.Medium = wb.Medium
				for i, mk := range tankMediumKinds {
					if mk == wb.Medium {
						p.w8.medIdx = i
						break
					}
				}
			}
		}
		if cfg.BurnOpts != nil {
			p.sloshPitchDeg = clampPanelFloat(cfg.BurnOpts.Attitude.PitchDeg, -20.0, 20.0)
			p.w8.sloshRollDeg = clampPanelFloat(cfg.BurnOpts.Attitude.BankDeg, -45.0, 45.0)
		}
	}
}

// SetOnSceneDirty registers the Stage 2 viewport scene-rebuild callback.
func (p *CompositesPanel) SetOnSceneDirty(fn func()) {
	p.mu.Lock()
	p.OnSceneDirty = fn
	p.mu.Unlock()
}

// ShowWingboxTanks reports whether the 3D conformal tanks overlay (#174) is active.
func (p *CompositesPanel) ShowWingboxTanks() bool {
	if p == nil {
		return false
	}
	p.mu.Lock()
	on := p.w8.showTanks3D
	p.mu.Unlock()
	return on
}

// SetShowWingboxTanks toggles the 3D conformal tanks overlay (#174) and notifies OnSceneDirty.
func (p *CompositesPanel) SetShowWingboxTanks(on bool) {
	if p == nil {
		return
	}
	p.mu.Lock()
	p.w8.showTanks3D = on
	p.mu.Unlock()
	p.notifySceneDirty()
}

func (p *CompositesPanel) notifySceneDirty() {
	p.mu.Lock()
	fn := p.OnSceneDirty
	p.mu.Unlock()
	if fn != nil {
		fn()
	}
}

// TankBounds returns the current user-authored conformal tank bounds (#174).
func (p *CompositesPanel) TankBounds() TankBoundsConfig {
	p.ensureInit()
	return p.w8.bounds
}

// SetWingboxTankBounds updates conformal wingbox tank span and spar fractions (#174).
func (p *CompositesPanel) SetWingboxTankBounds(etaIn, etaOut, frontSpar, rearSpar float64) {
	p.ensureInit()
	if !isFinitePanelVal(etaIn) || !isFinitePanelVal(etaOut) ||
		!isFinitePanelVal(frontSpar) || !isFinitePanelVal(rearSpar) {
		return
	}
	in := clampPanelFloat(etaIn, 0.02, 0.70)
	out := clampPanelFloat(etaOut, in+0.05, 0.95)
	fs := clampPanelFloat(frontSpar, 0.10, 0.45)
	rs := clampPanelFloat(rearSpar, fs+0.08, 0.85)
	p.w8.bounds.WingEtaIn = in
	p.w8.bounds.WingEtaOut = out
	p.w8.bounds.FrontSparFrac = fs
	p.w8.bounds.RearSparFrac = rs
	p.burnDirty = true
	p.syncTanksConfigToController()
	p.notifySceneDirty()
}

// SetFuselageTankBounds updates conformal fuselage tank axial and vertical fractions (#174).
func (p *CompositesPanel) SetFuselageTankBounds(xStartFrac, xEndFrac, floorZFrac, ceilZFrac float64) {
	p.ensureInit()
	if !isFinitePanelVal(xStartFrac) || !isFinitePanelVal(xEndFrac) ||
		!isFinitePanelVal(floorZFrac) || !isFinitePanelVal(ceilZFrac) {
		return
	}
	xs := clampPanelFloat(xStartFrac, 0.05, 0.75)
	xe := clampPanelFloat(xEndFrac, xs+0.08, 0.95)
	fz := clampPanelFloat(floorZFrac, 0.02, 0.60)
	cz := clampPanelFloat(ceilZFrac, fz+0.10, 0.95)
	p.w8.bounds.FusXStartFrac = xs
	p.w8.bounds.FusXEndFrac = xe
	p.w8.bounds.FusFloorZFrac = fz
	p.w8.bounds.FusCeilZFrac = cz
	p.burnDirty = true
	p.syncTanksConfigToController()
	p.notifySceneDirty()
}

// SetTankMedium updates the fluid/payload medium for volumetric fuel-burn calculations.
func (p *CompositesPanel) SetTankMedium(med tanks.FluidMedium) {
	p.ensureInit()
	for i, mk := range tankMediumKinds {
		if mk == med {
			p.w8.medIdx = i
			p.w8.bounds.Medium = med
			p.burnDirty = true
			p.syncTanksConfigToController()
			p.notifySceneDirty()
			return
		}
	}
}

// SetSloshAttitude updates both Pitch and Roll (Bank) attitude angles in degrees (#175).
func (p *CompositesPanel) SetSloshAttitude(pitchDeg, rollDeg float64) {
	p.ensureInit()
	if !isFinitePanelVal(pitchDeg) || !isFinitePanelVal(rollDeg) {
		return
	}
	p.sloshPitchDeg = clampPanelFloat(pitchDeg, -20.0, 20.0)
	p.w8.sloshRollDeg = clampPanelFloat(rollDeg, -45.0, 45.0)
	p.burnDirty = true
	p.syncTanksConfigToController()
}

// SloshAttitude returns the current (pitchDeg, rollDeg) slosh attitude.
func (p *CompositesPanel) SloshAttitude() (float64, float64) {
	p.ensureInit()
	return p.sloshPitchDeg, p.w8.sloshRollDeg
}

// BurnCurve refreshes calculations if needed and returns the current burn-curve result.
func (p *CompositesPanel) BurnCurve() tanks.BurnCurveResult {
	p.ensureInit()
	p.refreshCalculations()
	return p.burnCache
}

// DeleteEnvelope removes a Keep-In / Keep-Out reference envelope by ID through
// the Undo-safe controller command (#120) and signals a viewport scene refresh.
func (p *CompositesPanel) DeleteEnvelope(id string) bool {
	p.ensureInit()
	if p.ctrl == nil || id == "" {
		return false
	}
	removed := p.ctrl.RemoveReferenceEnvelope(id)
	if removed {
		delete(p.w8.envDelClicks, id)
		p.ctrl.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
		p.notifySceneDirty()
	}
	return removed
}

// ClearEnvelopesUndoable clears all Keep-In / Keep-Out envelopes as a single
// Undo-safe action (#120) and returns the number of envelopes cleared.
func (p *CompositesPanel) ClearEnvelopesUndoable() int {
	p.ensureInit()
	if p.ctrl == nil {
		return 0
	}
	before := p.ctrl.ReferenceEnvelopesSnapshot()
	if len(before) == 0 {
		return 0
	}
	p.ctrl.ClearReferenceEnvelopes()
	p.ctrl.RecordReferenceEnvelopeUndo("Clear reference envelopes", before, nil)
	clear(p.w8.envDelClicks)
	p.ctrl.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
	p.notifySceneDirty()
	return len(before)
}

func (p *CompositesPanel) syncTanksConfigToController() {
	if p.ctrl == nil {
		return
	}
	b := p.w8.bounds
	wbSpec := tanks.WingboxTankSpec{
		ID:             "main_wing_wb",
		EtaIn:          b.WingEtaIn,
		EtaOut:         b.WingEtaOut,
		FrontSparFrac:  b.FrontSparFrac,
		RearSparFrac:   b.RearSparFrac,
		SkinAllowanceM: 0.004,
		UsableFactor:   0.95,
		Medium:         b.Medium,
		FeedPriority:   2,
		SpanSubdivs:    10,
		ChordSubdivs:   20,
	}
	fusSpec := tanks.FuselageTankSpec{
		ID:             "fuselage_conformal_tank",
		XStart:         b.FusXStartFrac * 7.5,
		XEnd:           b.FusXEndFrac * 7.5,
		FloorZ:         -0.70 + b.FusFloorZFrac*1.40,
		CeilingZ:       -0.70 + b.FusCeilZFrac*1.40,
		WallAllowanceM: 0.015,
		UsableFactor:   0.96,
		Medium:         b.Medium,
		FeedPriority:   1,
		AxialSubdivs:   10,
		CircSubdivs:    48,
	}
	if m := p.snapshotModel(); m != nil {
		for _, f := range m.Geometry.Fuselages {
			if f.IsCanopy() || len(f.Sections) < 2 {
				continue
			}
			x0 := f.Sections[0].StationX
			x1 := f.Sections[len(f.Sections)-1].StationX
			spanX := x1 - x0
			if spanX <= 0.4 {
				continue
			}
			minZ, maxZ := math.Inf(1), math.Inf(-1)
			for _, s := range f.Sections {
				minZ = math.Min(minZ, s.CenterZ-0.5*s.Height)
				maxZ = math.Max(maxZ, s.CenterZ+0.5*s.Height)
			}
			spanZ := maxZ - minZ
			if spanZ > 0.15 {
				fusSpec.ID = f.ID + "_aux_tank"
				fusSpec.XStart = x0 + b.FusXStartFrac*spanX
				fusSpec.XEnd = x0 + b.FusXEndFrac*spanX
				fusSpec.FloorZ = minZ + b.FusFloorZFrac*spanZ
				fusSpec.CeilingZ = minZ + b.FusCeilZFrac*spanZ
				break
			}
		}
	}
	p.ctrl.SetWave6TanksConfig(app.Wave6TanksBundle{
		Wingbox:  []tanks.WingboxTankSpec{wbSpec},
		Fuselage: []tanks.FuselageTankSpec{fusSpec},
		BurnOpts: &tanks.BurnSequenceOptions{
			Attitude: tanks.AttitudeDeg{
				PitchDeg: p.sloshPitchDeg,
				BankDeg:  p.w8.sloshRollDeg,
			},
			Steps: 5,
		},
	})
	p.ctrl.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
}

func computeLiveOrFallbackBurnCurveW8(
	m *model.AircraftModel,
	b TankBoundsConfig,
	pitchDeg, rollDeg float64,
) tanks.BurnCurveResult {
	var volTanks []*tanks.VolumetricTank
	if m != nil {
		for _, f := range m.Geometry.Fuselages {
			if f.IsCanopy() || len(f.Sections) < 2 {
				continue
			}
			x0 := f.Sections[0].StationX
			x1 := f.Sections[len(f.Sections)-1].StationX
			spanX := x1 - x0
			if spanX <= 0.4 {
				continue
			}
			maxH := 0.0
			minZ, maxZ := math.Inf(1), math.Inf(-1)
			for _, s := range f.Sections {
				if s.Height > maxH {
					maxH = s.Height
				}
				minZ = math.Min(minZ, s.CenterZ-0.5*s.Height)
				maxZ = math.Max(maxZ, s.CenterZ+0.5*s.Height)
			}
			spanZ := maxZ - minZ
			if maxH <= 0.15 || spanZ <= 0.15 {
				continue
			}
			tk, err := tanks.BuildFuselageConformalTank(f, tanks.FuselageTankSpec{
				ID:             f.ID + "_aux_tank",
				XStart:         x0 + b.FusXStartFrac*spanX,
				XEnd:           x0 + b.FusXEndFrac*spanX,
				FloorZ:         minZ + b.FusFloorZFrac*spanZ,
				CeilingZ:       minZ + b.FusCeilZFrac*spanZ,
				WallAllowanceM: 0.015,
				UsableFactor:   0.96,
				Medium:         b.Medium,
				FeedPriority:   1,
				AxialSubdivs:   10,
				CircSubdivs:    48,
			})
			if err == nil {
				volTanks = append(volTanks, tk)
				break
			}
		}
		for _, w := range m.Geometry.Wings {
			if len(w.Sections) < 2 || (w.Role != "" && w.Role != "main_wing") {
				continue
			}
			spec := tanks.WingboxTankSpec{
				ID:             w.ID + "_wb",
				EtaIn:          b.WingEtaIn,
				EtaOut:         b.WingEtaOut,
				FrontSparFrac:  b.FrontSparFrac,
				RearSparFrac:   b.RearSparFrac,
				SkinAllowanceM: 0.004,
				UsableFactor:   0.95,
				Medium:         b.Medium,
				FeedPriority:   2,
				SpanSubdivs:    10,
				ChordSubdivs:   20,
			}
			if w.Symmetric {
				tL, tR, err := tanks.BuildSymmetricWingboxTanks(w, spec)
				if err == nil {
					volTanks = append(volTanks, tL, tR)
					break
				}
			} else if tk, err := tanks.BuildWingboxTank(w, spec); err == nil {
				volTanks = append(volTanks, tk)
				break
			}
		}
	}

	if len(volTanks) == 0 {
		refFus := model.FuselageSpec{
			ID: "fus_ref",
			Sections: []model.FuselageSection{
				{StationX: 0.0, Width: 1.3, Height: 1.4, Shape: "ellipse"},
				{StationX: 7.5, Width: 1.3, Height: 1.4, Shape: "ellipse"},
			},
		}
		if aux, err := tanks.BuildFuselageConformalTank(refFus, tanks.FuselageTankSpec{
			ID:           "fus_belly_tank",
			XStart:       b.FusXStartFrac * 7.5,
			XEnd:         b.FusXEndFrac * 7.5,
			FloorZ:       -0.70 + b.FusFloorZFrac*1.40,
			CeilingZ:     -0.70 + b.FusCeilZFrac*1.40,
			UsableFactor: 0.96,
			Medium:       b.Medium,
			FeedPriority: 1,
			AxialSubdivs: 10,
			CircSubdivs:  48,
		}); err == nil {
			volTanks = append(volTanks, aux)
		}
		refWing := model.WingSpec{
			ID:        "wing_ref",
			Role:      "main_wing",
			Symmetric: true,
			OriginCAD: math3d.Vec3{X: 3.4, Y: 0, Z: 0.1},
			Sections: []model.WingSection{
				{SpanY: 0.5, Chord: 1.9, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2415"}},
				{SpanY: 5.5, Chord: 1.1, SweepRad: 18.0 * math.Pi / 180.0, Dihedral: 3.0 * math.Pi / 180.0, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
			},
		}
		if tL, tR, err := tanks.BuildSymmetricWingboxTanks(refWing, tanks.WingboxTankSpec{
			ID:            "wingbox_main",
			EtaIn:         b.WingEtaIn,
			EtaOut:        b.WingEtaOut,
			FrontSparFrac: b.FrontSparFrac,
			RearSparFrac:  b.RearSparFrac,
			UsableFactor:  0.95,
			Medium:        b.Medium,
			FeedPriority:  2,
			SpanSubdivs:   10,
			ChordSubdivs:  20,
		}); err == nil {
			volTanks = append(volTanks, tL, tR)
		}
	}

	res, err := tanks.EvaluateBurnCurve(volTanks, tanks.BurnSequenceOptions{
		Attitude:  tanks.AttitudeDeg{PitchDeg: pitchDeg, BankDeg: rollDeg},
		Steps:     5,
		DryMassKg: 1450.0,
		DryCGCAD:  math3d.Vec3{X: 3.75, Y: 0, Z: 0.05},
	})
	if err != nil {
		return tanks.BurnCurveResult{}
	}
	return res
}

func (p *CompositesPanel) layoutVolumetricTanksCardW8(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	b := p.w8.bounds
	headers := []string{"Fill", "Vol (L)", "Mass (kg)", "X_CG (m)", "Y_CG (m)", "Z_CG (m)"}
	weights := []float32{0.13, 0.17, 0.18, 0.18, 0.17, 0.17}
	rows := make([][]components.TableCell, 0, len(p.burnCache.Steps))
	for _, st := range p.burnCache.Steps {
		rows = append(rows, []components.TableCell{
			{Text: fmt.Sprintf("%.0f%%", st.SystemFillFraction*100.0)},
			{Text: fmt.Sprintf("%.1f", st.FuelVolumeLiters)},
			{Text: fmt.Sprintf("%.1f", st.FuelMassKg)},
			{Text: fmt.Sprintf("%.3f", st.FuelCGCAD.X)},
			{Text: fmt.Sprintf("%+.3f", st.FuelCGCAD.Y)},
			{Text: fmt.Sprintf("%+.3f", st.FuelCGCAD.Z)},
		})
	}

	return components.Card(gtx, th, "Conformal Tank Bounds & Attitude Slosh (100% -> 0%)", func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					on := p.ShowWingboxTanks()
					return components.ToolButton(gtx, th, &p.w8.togShowTanks3D, "Show 3D Conformal Tanks", on, func() {
						p.SetShowWingboxTanks(!on)
					})
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.SegmentedControl(gtx, th, tankMediumLabels, p.w8.medIdx, p.w8.medClicks[:], components.SegmentedOpts{
						FullWidth: true,
						HeightDp:  unit.Dp(24),
					}, func(idx int) {
						if idx >= 0 && idx < len(tankMediumKinds) {
							p.SetTankMedium(tankMediumKinds[idx])
						}
					})
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(
					gtx, th, "Wingbox Eta In", fmt.Sprintf("%.2f", b.WingEtaIn),
					&p.w8.slWingEtaIn, b.WingEtaIn, 0.02, 0.70,
				)
				if ev.Changed {
					p.SetWingboxTankBounds(ev.Value, b.WingEtaOut, b.FrontSparFrac, b.RearSparFrac)
				}
				return layout.Inset{Bottom: unit.Dp(4)}.Layout(gtx, func(layout.Context) layout.Dimensions { return dims })
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(
					gtx, th, "Wingbox Eta Out", fmt.Sprintf("%.2f", b.WingEtaOut),
					&p.w8.slWingEtaOut, b.WingEtaOut, 0.20, 0.95,
				)
				if ev.Changed {
					p.SetWingboxTankBounds(b.WingEtaIn, ev.Value, b.FrontSparFrac, b.RearSparFrac)
				}
				return layout.Inset{Bottom: unit.Dp(4)}.Layout(gtx, func(layout.Context) layout.Dimensions { return dims })
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(
					gtx, th, "Front Spar x/c", fmt.Sprintf("%.2f", b.FrontSparFrac),
					&p.w8.slFrontSpar, b.FrontSparFrac, 0.10, 0.45,
				)
				if ev.Changed {
					p.SetWingboxTankBounds(b.WingEtaIn, b.WingEtaOut, ev.Value, b.RearSparFrac)
				}
				return layout.Inset{Bottom: unit.Dp(4)}.Layout(gtx, func(layout.Context) layout.Dimensions { return dims })
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(
					gtx, th, "Rear Spar x/c", fmt.Sprintf("%.2f", b.RearSparFrac),
					&p.w8.slRearSpar, b.RearSparFrac, 0.40, 0.85,
				)
				if ev.Changed {
					p.SetWingboxTankBounds(b.WingEtaIn, b.WingEtaOut, b.FrontSparFrac, ev.Value)
				}
				return layout.Inset{Bottom: unit.Dp(4)}.Layout(gtx, func(layout.Context) layout.Dimensions { return dims })
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(
					gtx, th, "Fuselage X Start", fmt.Sprintf("%.0f%%", b.FusXStartFrac*100.0),
					&p.w8.slFusXStart, b.FusXStartFrac*100.0, 5.0, 75.0,
				)
				if ev.Changed {
					p.SetFuselageTankBounds(ev.Value/100.0, b.FusXEndFrac, b.FusFloorZFrac, b.FusCeilZFrac)
				}
				return layout.Inset{Bottom: unit.Dp(4)}.Layout(gtx, func(layout.Context) layout.Dimensions { return dims })
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(
					gtx, th, "Fuselage X End", fmt.Sprintf("%.0f%%", b.FusXEndFrac*100.0),
					&p.w8.slFusXEnd, b.FusXEndFrac*100.0, 20.0, 95.0,
				)
				if ev.Changed {
					p.SetFuselageTankBounds(b.FusXStartFrac, ev.Value/100.0, b.FusFloorZFrac, b.FusCeilZFrac)
				}
				return layout.Inset{Bottom: unit.Dp(4)}.Layout(gtx, func(layout.Context) layout.Dimensions { return dims })
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(
					gtx, th, "Fuselage Floor Z", fmt.Sprintf("%.0f%%", b.FusFloorZFrac*100.0),
					&p.w8.slFusFloorZ, b.FusFloorZFrac*100.0, 2.0, 60.0,
				)
				if ev.Changed {
					p.SetFuselageTankBounds(b.FusXStartFrac, b.FusXEndFrac, ev.Value/100.0, b.FusCeilZFrac)
				}
				return layout.Inset{Bottom: unit.Dp(4)}.Layout(gtx, func(layout.Context) layout.Dimensions { return dims })
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(
					gtx, th, "Fuselage Ceiling Z", fmt.Sprintf("%.0f%%", b.FusCeilZFrac*100.0),
					&p.w8.slFusCeilZ, b.FusCeilZFrac*100.0, 25.0, 95.0,
				)
				if ev.Changed {
					p.SetFuselageTankBounds(b.FusXStartFrac, b.FusXEndFrac, b.FusFloorZFrac, ev.Value/100.0)
				}
				return layout.Inset{Bottom: unit.Dp(6)}.Layout(gtx, func(layout.Context) layout.Dimensions { return dims })
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.Divider(gtx, th)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(
					gtx, th, "Pitch Attitude", fmt.Sprintf("%+.1f deg", p.sloshPitchDeg),
					&p.slTankPitch, p.sloshPitchDeg, -20.0, 20.0,
				)
				if ev.Changed {
					p.SetSloshAttitude(ev.Value, p.w8.sloshRollDeg)
				}
				return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4)}.Layout(gtx, func(layout.Context) layout.Dimensions { return dims })
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(
					gtx, th, "Roll Attitude (Bank)", fmt.Sprintf("%+.1f deg", p.w8.sloshRollDeg),
					&p.w8.slTankRoll, p.w8.sloshRollDeg, -45.0, 45.0,
				)
				if ev.Changed {
					p.SetSloshAttitude(p.sloshPitchDeg, ev.Value)
				}
				return layout.Inset{Bottom: unit.Dp(6)}.Layout(gtx, func(layout.Context) layout.Dimensions { return dims })
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				summary := fmt.Sprintf(
					"Slosh CG Travel: dX %.0f mm | dY %.0f mm | dZ %.0f mm (Full %.1f L / %.1f kg)",
					p.burnCache.FuelCGTravelXM*1000.0,
					p.burnCache.FuelCGTravelYM*1000.0,
					p.burnCache.FuelCGTravelZM*1000.0,
					p.burnCache.FullFuelLiters,
					p.burnCache.FullFuelMassKg,
				)
				lbl := panelLabel(th, summary)
				lbl.TextSize = unit.Sp(12)
				lbl.Font.Weight = font.Medium
				lbl.Color = th.Pal.TextSecondary
				return layout.Inset{Bottom: unit.Dp(6)}.Layout(gtx, lbl.Layout)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				maxH := gtx.Dp(unit.Dp(170))
				tgtx := gtx
				if tgtx.Constraints.Max.Y > maxH {
					tgtx.Constraints.Max.Y = maxH
				}
				tgtx.Constraints.Min.Y = 0
				return components.DataTableVirtual(tgtx, th, &p.burnList, headers, weights, rows)
			}),
		)
	})
}

func (p *CompositesPanel) layoutReferenceEnvelopesCardW8(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	var envs []*cadimport.ReferenceEnvelope
	if p.ctrl != nil {
		envs = p.ctrl.ReferenceEnvelopesSnapshot()
	}

	// Keep persistent clickables synced with active envelope IDs.
	activeIDs := make(map[string]struct{}, len(envs))
	for _, env := range envs {
		if env == nil {
			continue
		}
		activeIDs[env.ID] = struct{}{}
		if _, ok := p.w8.envDelClicks[env.ID]; !ok {
			p.w8.envDelClicks[env.ID] = new(widget.Clickable)
		}
	}
	for id := range p.w8.envDelClicks {
		if _, ok := activeIDs[id]; !ok {
			delete(p.w8.envDelClicks, id)
		}
	}

	return components.Card(gtx, th, "Keep-In / Keep-Out Reference Envelopes", func(gtx layout.Context) layout.Dimensions {
		if len(envs) == 0 {
			lbl := panelLabel(th, "No Keep-In or Keep-Out STEP/STL envelopes attached. Import via File -> Import Reference Envelope.")
			lbl.TextSize = unit.Sp(12)
			lbl.Color = th.Pal.TextSecondary
			return lbl.Layout(gtx)
		}

		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							lbl := panelLabel(th, fmt.Sprintf("%d envelope(s) active (deletions are Undo-safe)", len(envs)))
							lbl.TextSize = unit.Sp(12)
							lbl.Color = th.Pal.TextSecondary
							return lbl.Layout(gtx)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return components.Button(gtx, th, &p.w8.btnClearEnvs, "Clear All", components.ButtonGhost, components.ButtonCompact, false, func() {
								p.ClearEnvelopesUndoable()
							})
						}),
					)
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				maxH := gtx.Dp(unit.Dp(180))
				lgtx := gtx
				if lgtx.Constraints.Max.Y > maxH {
					lgtx.Constraints.Max.Y = maxH
				}
				lgtx.Constraints.Min.Y = 0
				return p.w8.envList.Layout(lgtx, len(envs), func(gtx layout.Context, idx int) layout.Dimensions {
					env := envs[idx]
					if env == nil {
						return layout.Dimensions{}
					}
					clk := p.w8.envDelClicks[env.ID]
					badgeTxt := "KEEP-IN"
					tone := components.ToneNominal
					if env.Kind == cadimport.EnvelopeKeepOut {
						badgeTxt = "KEEP-OUT"
						tone = components.ToneCaution
					}
					name := env.Name
					if name == "" {
						name = env.ID
					}
					meta := fmt.Sprintf("%.3f m^3 | %d tris", env.VolumeM3, env.TriangleCnt)
					return layout.Inset{Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return layout.Inset{Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return components.Badge(gtx, th, badgeTxt, tone)
								})
							}),
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								lbl := panelLabel(th, fmt.Sprintf("%s (%s)", name, meta))
								lbl.TextSize = unit.Sp(12)
								lbl.MaxLines = 1
								return lbl.Layout(gtx)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								id := env.ID
								return layout.Inset{Left: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return components.Button(gtx, th, clk, "Delete", components.ButtonGhost, components.ButtonCompact, false, func() {
										p.DeleteEnvelope(id)
									})
								})
							}),
						)
					})
				})
			}),
		)
	})
}
