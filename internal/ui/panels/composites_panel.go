package panels

import (
	"math"
	"sync"
	"time"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	cadimport "github.com/NullPunktsystems/Aperture/pkg/cad/import"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/geom/tanks"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/structures/composites"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/appbase"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/engpanels"
)

// TankBoundsConfig stores user-authored conformal wingbox and fuselage tank bounds (#174).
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

// CompositesPanel adapts Gongjang-core/pkg/ui/engpanels.CompositesPanel to Aperture's
// AircraftModel, conformal wingbox/fuselage tanks, reference envelopes, and evalgate.
type CompositesPanel struct {
	*engpanels.CompositesPanel
	ctrl *app.Controller

	burnMu        sync.RWMutex
	lastBurnCurve tanks.BurnCurveResult
}

// NewCompositesPanel constructs a CompositesPanel backed by Gongjang-core/pkg/ui/engpanels.
func NewCompositesPanel(ctrl *app.Controller) *CompositesPanel {
	p := &CompositesPanel{ctrl: ctrl}
	hooks := engpanels.CompositesHooks{
		DefaultPartID:      "wing_upper_skin",
		DefaultExportName:  "aperture_composite_ply_book.json",
		DefaultPanelAreaM2: 4.2,
		CheckExportAllowed: evalgate.CheckASMETDPExport,
		NotifyLicense: func(cat, msg string) {
			if ctrl != nil {
				ctrl.NotifyLicenseRequired(cat, msg)
			}
		},
		PartAreaAndID: func() (string, float64) {
			if m := p.snapshotModel(); m != nil && m.Ref.SRef > 0.1 {
				id := "wing_upper_skin"
				if len(m.Geometry.Wings) > 0 && m.Geometry.Wings[0].ID != "" {
					id = m.Geometry.Wings[0].ID + "_skin"
				}
				return id, 0.5 * m.Ref.SRef
			}
			return "wing_upper_skin", 4.2
		},
		OnLaminateChanged: func(lam composites.Laminate) {
			if ctrl != nil {
				ctrl.SetWave6Laminate("main_wing", lam)
			}
		},
		OnMarkDirty: func() {
			if ctrl != nil {
				ctrl.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
			}
		},
		Log: func(cat, format string, args ...any) {
			if ctrl != nil {
				ctrl.LogConsole(cat, format, args...)
			}
		},
		PushToast: func(sev appbase.ToastSeverity, msg string, dur time.Duration) {
			if ctrl != nil {
				ctrl.PushToast(sev, msg, dur)
			}
		},
		ModelRevision: func() string {
			if m := p.snapshotModel(); m != nil {
				return string(m.Revision)
			}
			return ""
		},
		EvaluateFluidBurn: func(rb engpanels.ReservoirBoundsConfig, pitchDeg, rollDeg float64) engpanels.FluidBurnSummary {
			res := computeLiveOrFallbackBurnCurveW8(p.snapshotModel(), fromReservoirBounds(rb), pitchDeg, rollDeg)
			p.burnMu.Lock()
			p.lastBurnCurve = res
			p.burnMu.Unlock()
			steps := make([]engpanels.FluidBurnStep, len(res.Steps))
			for i, st := range res.Steps {
				steps[i] = engpanels.FluidBurnStep{
					FillFraction: st.SystemFillFraction,
					VolumeLiters: st.FuelVolumeLiters,
					MassKg:       st.FuelMassKg,
					CGCAD:        st.FuelCGCAD,
				}
			}
			return engpanels.FluidBurnSummary{
				FullLiters: res.FullFuelLiters,
				FullMassKg: res.FullFuelMassKg,
				CGTravelXM: res.FuelCGTravelXM,
				CGTravelYM: res.FuelCGTravelYM,
				CGTravelZM: res.FuelCGTravelZM,
				Steps:      steps,
			}
		},
		OnBoundsChanged: func(rb engpanels.ReservoirBoundsConfig, pitchDeg, rollDeg float64) {
			p.syncTanksConfigToController(fromReservoirBounds(rb), pitchDeg, rollDeg)
		},
		ReferenceEnvelopes: func() []engpanels.ReferenceEnvelopeSummary {
			if ctrl == nil {
				return nil
			}
			envs := ctrl.ReferenceEnvelopesSnapshot()
			out := make([]engpanels.ReferenceEnvelopeSummary, 0, len(envs))
			for _, e := range envs {
				if e == nil {
					continue
				}
				out = append(out, engpanels.ReferenceEnvelopeSummary{
					ID:          e.ID,
					Name:        e.Name,
					IsKeepOut:   e.Kind == cadimport.EnvelopeKeepOut,
					VolumeM3:    e.VolumeM3,
					TriangleCnt: e.TriangleCnt,
				})
			}
			return out
		},
		DeleteEnvelope: func(id string) bool {
			if ctrl == nil || id == "" {
				return false
			}
			return ctrl.RemoveReferenceEnvelope(id)
		},
		ClearEnvelopes: func() int {
			if ctrl == nil {
				return 0
			}
			before := ctrl.ReferenceEnvelopesSnapshot()
			if len(before) == 0 {
				return 0
			}
			ctrl.ClearReferenceEnvelopes()
			ctrl.RecordReferenceEnvelopeUndo("Clear reference envelopes", before, nil)
			return len(before)
		},
	}
	p.CompositesPanel = engpanels.NewCompositesPanel(hooks)

	// Hydrate initial tank bounds from controller if previously configured.
	if ctrl != nil {
		cfg := ctrl.Wave6TanksConfig()
		if len(cfg.Wingbox) > 0 {
			wb := cfg.Wingbox[0]
			if wb.EtaIn >= 0 && wb.EtaOut > wb.EtaIn+0.04 {
				p.SetPrimaryReservoirBounds(wb.EtaIn, wb.EtaOut, wb.FrontSparFrac, wb.RearSparFrac)
			}
			if wb.Medium != "" {
				p.SetTankMedium(wb.Medium)
			}
		}
		if cfg.BurnOpts != nil {
			p.SetSloshAttitude(cfg.BurnOpts.Attitude.PitchDeg, cfg.BurnOpts.Attitude.BankDeg)
		}
	}
	return p
}

func (p *CompositesPanel) snapshotModel() *model.AircraftModel {
	if p.ctrl != nil && p.ctrl.Store != nil {
		return p.ctrl.Store.Snapshot()
	}
	return nil
}

// ShowWingboxTanks reports whether the 3D conformal tanks overlay (#174) is active.
func (p *CompositesPanel) ShowWingboxTanks() bool {
	return p != nil && p.CompositesPanel != nil && p.CompositesPanel.ShowConformalTanks()
}

// SetShowWingboxTanks toggles the 3D conformal tanks overlay (#174).
func (p *CompositesPanel) SetShowWingboxTanks(on bool) {
	if p != nil && p.CompositesPanel != nil {
		p.CompositesPanel.SetShowConformalTanks(on)
	}
}

// TankBounds returns the current user-authored conformal tank bounds (#174).
func (p *CompositesPanel) TankBounds() TankBoundsConfig {
	return fromReservoirBounds(p.CompositesPanel.ReservoirBounds())
}

// SetWingboxTankBounds updates conformal wingbox tank span and spar fractions (#174).
func (p *CompositesPanel) SetWingboxTankBounds(etaIn, etaOut, frontSpar, rearSpar float64) {
	p.CompositesPanel.SetPrimaryReservoirBounds(etaIn, etaOut, frontSpar, rearSpar)
}

// SetFuselageTankBounds updates conformal fuselage tank axial and vertical fractions (#174).
func (p *CompositesPanel) SetFuselageTankBounds(xStartFrac, xEndFrac, floorZFrac, ceilZFrac float64) {
	p.CompositesPanel.SetBodyReservoirBounds(xStartFrac, xEndFrac, floorZFrac, ceilZFrac)
}

// SetTankMedium updates the fluid/payload medium for volumetric fuel-burn calculations.
func (p *CompositesPanel) SetTankMedium(med tanks.FluidMedium) {
	p.CompositesPanel.SetReservoirMedium(string(med))
}

// BurnCurve refreshes calculations if needed and returns the current burn-curve result.
func (p *CompositesPanel) BurnCurve() tanks.BurnCurveResult {
	_ = p.CompositesPanel.BurnSummary()
	p.burnMu.RLock()
	defer p.burnMu.RUnlock()
	return p.lastBurnCurve
}

func fromReservoirBounds(rb engpanels.ReservoirBoundsConfig) TankBoundsConfig {
	med := tanks.FluidMedium(rb.MediumID)
	if med == "" {
		med = tanks.MediumJetA
	}
	return TankBoundsConfig{
		WingEtaIn:     rb.PrimaryEtaIn,
		WingEtaOut:    rb.PrimaryEtaOut,
		FrontSparFrac: rb.FrontBoundFrac,
		RearSparFrac:  rb.RearBoundFrac,
		FusXStartFrac: rb.BodyXStartFrac,
		FusXEndFrac:   rb.BodyXEndFrac,
		FusFloorZFrac: rb.BodyFloorZFrac,
		FusCeilZFrac:  rb.BodyCeilZFrac,
		Medium:        med,
	}
}

func (p *CompositesPanel) syncTanksConfigToController(b TankBoundsConfig, pitchDeg, rollDeg float64) {
	if p.ctrl == nil {
		return
	}
	wbSpec := tanks.WingboxTankSpec{
		ID: "main_wing_wb", EtaIn: b.WingEtaIn, EtaOut: b.WingEtaOut,
		FrontSparFrac: b.FrontSparFrac, RearSparFrac: b.RearSparFrac,
		SkinAllowanceM: 0.004, UsableFactor: 0.95, Medium: b.Medium,
		FeedPriority: 2, SpanSubdivs: 10, ChordSubdivs: 20,
	}
	fusSpec := tanks.FuselageTankSpec{
		ID: "fuselage_conformal_tank", XStart: b.FusXStartFrac * 7.5, XEnd: b.FusXEndFrac * 7.5,
		FloorZ: -0.70 + b.FusFloorZFrac*1.40, CeilingZ: -0.70 + b.FusCeilZFrac*1.40,
		WallAllowanceM: 0.015, UsableFactor: 0.96, Medium: b.Medium,
		FeedPriority: 1, AxialSubdivs: 10, CircSubdivs: 48,
	}
	if m := p.snapshotModel(); m != nil {
		for _, f := range m.Geometry.Fuselages {
			if f.IsCanopy() || len(f.Sections) < 2 {
				continue
			}
			x0, x1 := f.Sections[0].StationX, f.Sections[len(f.Sections)-1].StationX
			if spanX := x1 - x0; spanX > 0.4 {
				minZ, maxZ := math.Inf(1), math.Inf(-1)
				for _, s := range f.Sections {
					minZ = math.Min(minZ, s.CenterZ-0.5*s.Height)
					maxZ = math.Max(maxZ, s.CenterZ+0.5*s.Height)
				}
				if spanZ := maxZ - minZ; spanZ > 0.15 {
					fusSpec.ID = f.ID + "_aux_tank"
					fusSpec.XStart = x0 + b.FusXStartFrac*spanX
					fusSpec.XEnd = x0 + b.FusXEndFrac*spanX
					fusSpec.FloorZ = minZ + b.FusFloorZFrac*spanZ
					fusSpec.CeilingZ = minZ + b.FusCeilZFrac*spanZ
					break
				}
			}
		}
	}
	p.ctrl.SetWave6TanksConfig(app.Wave6TanksBundle{
		Wingbox:  []tanks.WingboxTankSpec{wbSpec},
		Fuselage: []tanks.FuselageTankSpec{fusSpec},
		BurnOpts: &tanks.BurnSequenceOptions{
			Attitude: tanks.AttitudeDeg{PitchDeg: pitchDeg, BankDeg: rollDeg},
			Steps:    5,
		},
	})
}

func computeLiveOrFallbackBurnCurveW8(m *model.AircraftModel, b TankBoundsConfig, pitchDeg, rollDeg float64) tanks.BurnCurveResult {
	var volTanks []*tanks.VolumetricTank
	if m != nil {
		for _, f := range m.Geometry.Fuselages {
			if f.IsCanopy() || len(f.Sections) < 2 {
				continue
			}
			x0, x1 := f.Sections[0].StationX, f.Sections[len(f.Sections)-1].StationX
			spanX := x1 - x0
			if spanX <= 0.4 {
				continue
			}
			maxH, minZ, maxZ := 0.0, math.Inf(1), math.Inf(-1)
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
			if tk, err := tanks.BuildFuselageConformalTank(f, tanks.FuselageTankSpec{
				ID: f.ID + "_aux_tank", XStart: x0 + b.FusXStartFrac*spanX, XEnd: x0 + b.FusXEndFrac*spanX,
				FloorZ: minZ + b.FusFloorZFrac*spanZ, CeilingZ: minZ + b.FusCeilZFrac*spanZ,
				WallAllowanceM: 0.015, UsableFactor: 0.96, Medium: b.Medium,
				FeedPriority: 1, AxialSubdivs: 10, CircSubdivs: 48,
			}); err == nil {
				volTanks = append(volTanks, tk)
				break
			}
		}
		for _, w := range m.Geometry.Wings {
			if len(w.Sections) < 2 || (w.Role != "" && w.Role != "main_wing") {
				continue
			}
			spec := tanks.WingboxTankSpec{
				ID: w.ID + "_wb", EtaIn: b.WingEtaIn, EtaOut: b.WingEtaOut,
				FrontSparFrac: b.FrontSparFrac, RearSparFrac: b.RearSparFrac,
				SkinAllowanceM: 0.004, UsableFactor: 0.95, Medium: b.Medium,
				FeedPriority: 2, SpanSubdivs: 10, ChordSubdivs: 20,
			}
			if w.Symmetric {
				if tL, tR, err := tanks.BuildSymmetricWingboxTanks(w, spec); err == nil {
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
			ID: "fus_belly_tank", XStart: b.FusXStartFrac * 7.5, XEnd: b.FusXEndFrac * 7.5,
			FloorZ: -0.70 + b.FusFloorZFrac*1.40, CeilingZ: -0.70 + b.FusCeilZFrac*1.40,
			UsableFactor: 0.96, Medium: b.Medium, FeedPriority: 1, AxialSubdivs: 10, CircSubdivs: 48,
		}); err == nil {
			volTanks = append(volTanks, aux)
		}
		refWing := model.WingSpec{
			ID: "wing_ref", Role: "main_wing", Symmetric: true,
			OriginCAD: math3d.Vec3{X: 3.4, Y: 0, Z: 0.1},
			Sections: []model.WingSection{
				{SpanY: 0.5, Chord: 1.9, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2415"}},
				{SpanY: 5.5, Chord: 1.1, SweepRad: 18.0 * math.Pi / 180.0, Dihedral: 3.0 * math.Pi / 180.0, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
			},
		}
		if tL, tR, err := tanks.BuildSymmetricWingboxTanks(refWing, tanks.WingboxTankSpec{
			ID: "wingbox_main", EtaIn: b.WingEtaIn, EtaOut: b.WingEtaOut,
			FrontSparFrac: b.FrontSparFrac, RearSparFrac: b.RearSparFrac,
			UsableFactor: 0.95, Medium: b.Medium, FeedPriority: 2, SpanSubdivs: 10, ChordSubdivs: 20,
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
