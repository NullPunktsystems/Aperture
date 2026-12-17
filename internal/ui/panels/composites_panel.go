package panels

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/composite"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/geom/tanks"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/structures/composites"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/appbase"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/filedialog"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

var (
	compMatLabels = []string{"CFK IM7", "CFK T700", "GFK E-Glass", "GFK S-2"}
	compMatIDs    = []string{"CFK_IM7_8552_UD", "CFK_T700_UD", "GFK_EGLASS_UD", "GFK_S2GLASS_UD"}

	compCoreLabels = []string{"Monolithic", "Nomex 48", "Rohacell 71", "PVC H80"}
	compCoreIDs    = []string{"", "CORE_NOMEX_HRH10_48", "CORE_ROHACELL_71WF", "CORE_PVC_H80"}
)

// CompositesPanel provides Aperture's interactive CFK/GFK/Core laminate stack
// editor, Classical Laminate Theory [A B; B D] + Tsai-Wu + sandwich buckling
// sizing readout, volumetric fuel-burn slosh CG-shift inspector, and ASME Y14.5
// TDP ply-book exporter.
type CompositesPanel struct {
	ctrl *app.Controller

	scrollList   widget.List
	plyTableList widget.List
	burnList     widget.List

	matIdx     int
	matClicks  [4]widget.Clickable
	coreIdx    int
	coreClicks [4]widget.Clickable

	btnAdd0     widget.Clickable
	btnAdd45    widget.Clickable
	btnAddNeg45 widget.Clickable
	btnAdd90    widget.Clickable
	btnQuasiIso widget.Clickable
	btnPopPly   widget.Clickable
	btnSymmetry widget.Clickable
	btnExport   widget.Clickable

	slCoreThick widget.Float
	slNxLoad    widget.Float
	slPanelLen  widget.Float
	slTankPitch widget.Float

	plies         []composites.PlyLayer
	symmetric     bool
	coreThickMM   float64
	appliedNxKNm  float64
	panelLengthM  float64
	sloshPitchDeg float64

	lamDirty  bool
	lamCache  composites.CLTProperties
	strCache  composites.StrengthAnalysis
	buckCache composites.SandwichStabilityResult

	burnDirty   bool
	lastModelID model.RevisionID
	lastPitch   float64
	burnCache   tanks.BurnCurveResult

	mu             sync.Mutex
	ExportDir      string
	SaveFileFn     func(title, defaultName, filterName, pattern string) (string, error)
	LastExportPath string

	lastPlyBook  composite.PlyBook
	lastCutTable composites.CutPatternTable
	exportStatus string
	exportTone   components.Tone
	initialized  bool
}

// NewCompositesPanel constructs a ready-to-render CompositesPanel with a
// balanced symmetric [0 / +45 / -45 / 90]s CFK IM7/8552 baseline stack.
func NewCompositesPanel(ctrl *app.Controller) *CompositesPanel {
	p := &CompositesPanel{ctrl: ctrl}
	p.ensureInit()
	return p
}

func (p *CompositesPanel) ID() dock.PanelID { return "composites" }
func (p *CompositesPanel) Title() string    { return "Composites & Tanks" }

func (p *CompositesPanel) ensureInit() {
	if p.initialized {
		return
	}
	p.initialized = true
	p.scrollList.Axis = layout.Vertical
	p.plyTableList.Axis = layout.Vertical
	p.burnList.Axis = layout.Vertical
	p.matIdx = 0
	p.coreIdx = 1 // Default Nomex HRH-10 48 kg/m^3 sandwich core
	p.symmetric = true
	p.coreThickMM = 8.0
	p.appliedNxKNm = -160.0
	p.panelLengthM = 0.75
	p.sloshPitchDeg = 4.0
	p.resetQuasiIsotropic()
	p.burnDirty = true
}

func (p *CompositesPanel) activeMaterialID() string {
	if p.matIdx < 0 || p.matIdx >= len(compMatIDs) {
		return compMatIDs[0]
	}
	return compMatIDs[p.matIdx]
}

func (p *CompositesPanel) syncLaminateToController() {
	if p.ctrl != nil && len(p.plies) > 0 {
		p.ctrl.SetWave6Laminate("main_wing", p.snapshotLaminate())
	}
}

func (p *CompositesPanel) snapshotLaminate() composites.Laminate {
	var core *composites.SandwichCoreLayer
	if p.coreIdx > 0 && p.coreIdx < len(compCoreIDs) {
		core = &composites.SandwichCoreLayer{
			MaterialID:  compCoreIDs[p.coreIdx],
			ThicknessMM: p.coreThickMM,
		}
	}
	cp := make([]composites.PlyLayer, len(p.plies))
	copy(cp, p.plies)
	return composites.Laminate{
		ID:        "wing_upper_skin",
		Name:      "Primary Composite Skin",
		Plies:     cp,
		Symmetric: p.symmetric,
		Core:      core,
	}
}

func (p *CompositesPanel) resetQuasiIsotropic() {
	matID := p.activeMaterialID()
	p.plies = []composites.PlyLayer{
		{MaterialID: matID, AngleDeg: 0},
		{MaterialID: matID, AngleDeg: 45},
		{MaterialID: matID, AngleDeg: -45},
		{MaterialID: matID, AngleDeg: 90},
	}
	p.lamDirty = true
	p.syncLaminateToController()
}

// AddPly appends a ply with the active lamina material and fiber angle (deg).
func (p *CompositesPanel) AddPly(angleDeg float64) {
	p.ensureInit()
	if len(p.plies) >= 64 {
		return
	}
	p.plies = append(p.plies, composites.PlyLayer{
		MaterialID: p.activeMaterialID(),
		AngleDeg:   angleDeg,
	})
	p.lamDirty = true
	p.syncLaminateToController()
}

// PopPly removes the last editable ply while keeping at least 1 lamina in the stack.
func (p *CompositesPanel) PopPly() {
	p.ensureInit()
	if len(p.plies) <= 1 {
		return
	}
	p.plies = p.plies[:len(p.plies)-1]
	p.lamDirty = true
	p.syncLaminateToController()
}

// SetSymmetric sets whether the layup mirrors symmetrically about the mid-plane.
func (p *CompositesPanel) SetSymmetric(sym bool) {
	p.ensureInit()
	if p.symmetric != sym {
		p.symmetric = sym
		p.lamDirty = true
		p.syncLaminateToController()
	}
}

// Laminate returns a snapshot of the panel's current composite Laminate specification.
func (p *CompositesPanel) Laminate() composites.Laminate {
	p.ensureInit()
	return p.snapshotLaminate()
}

func (p *CompositesPanel) setExportStatus(msg string, tone components.Tone) {
	p.mu.Lock()
	p.exportStatus = msg
	p.exportTone = tone
	p.mu.Unlock()
	if p.ctrl != nil {
		p.ctrl.MarkDirty(app.DirtyLayout)
	}
}

func (p *CompositesPanel) exportStatusSnapshot() (string, components.Tone) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.exportStatus, p.exportTone
}

// ExportTDPPlyBook generates the ASME Y14.5 / ISO 128 TDP PlyBook and 2D flat
// cut-pattern schedule, enforcing evalgate commercial export rules and writing
// to disk via p.ExportDir or p.SaveFileFn when configured.
func (p *CompositesPanel) ExportTDPPlyBook() (composite.PlyBook, composites.CutPatternTable, error) {
	return p.exportTDPPlyBookWithSaver(p.SaveFileFn)
}

func (p *CompositesPanel) startExportTDPPlyBookDialog() {
	saveFn := p.SaveFileFn
	if saveFn == nil {
		saveFn = pickSaveFile
	}
	go func() {
		_, _, _ = p.exportTDPPlyBookWithSaver(saveFn)
	}()
}

func (p *CompositesPanel) exportTDPPlyBookWithSaver(
	saveFn func(title, defaultName, filterName, pattern string) (string, error),
) (composite.PlyBook, composites.CutPatternTable, error) {
	p.ensureInit()
	if err := evalgate.CheckASMETDPExport(); err != nil {
		if p.ctrl != nil {
			p.ctrl.NotifyLicenseRequired("EXPORT", err.Error())
		}
		p.setExportStatus("License required for ASME Y14.5 TDP Ply-Book export", components.ToneCaution)
		return composite.PlyBook{}, composites.CutPatternTable{}, err
	}
	areaM2 := 4.2
	partID := "wing_upper_skin"
	if m := p.snapshotModel(); m != nil && m.Ref.SRef > 0.1 {
		areaM2 = 0.5 * m.Ref.SRef
		if len(m.Geometry.Wings) > 0 && m.Geometry.Wings[0].ID != "" {
			partID = m.Geometry.Wings[0].ID + "_skin"
		}
	}
	pb, cut := composites.BuildTDPPlyBook(partID, p.Laminate(), areaM2)

	payload := struct {
		Standard string                     `json:"standard"`
		PlyBook  composite.PlyBook          `json:"ply_book"`
		CutTable composites.CutPatternTable `json:"cut_table"`
	}{
		Standard: "ASME Y14.5 / ISO 128",
		PlyBook:  pb,
		CutTable: cut,
	}
	raw, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		p.setExportStatus(fmt.Sprintf("Marshal failed: %v", err), components.ToneCritical)
		return composite.PlyBook{}, composites.CutPatternTable{}, err
	}

	defaultName := "aperture_composite_ply_book.json"
	var outPath string
	if p.ExportDir != "" {
		outPath = filepath.Join(p.ExportDir, defaultName)
	} else if saveFn != nil {
		chosen, sErr := saveFn(
			"Export ASME Y14.5 / ISO 128 Composite TDP Ply-Book (.json)",
			defaultName,
			"Composite Ply-Book JSON (*.json)",
			"*.json",
		)
		if sErr != nil {
			if errors.Is(sErr, filedialog.ErrCanceled) {
				return pb, cut, sErr
			}
			p.setExportStatus(fmt.Sprintf("Save dialog failed: %v", sErr), components.ToneCritical)
			return pb, cut, sErr
		}
		chosen = strings.TrimSpace(chosen)
		if chosen == "" {
			return pb, cut, filedialog.ErrCanceled
		}
		outPath = filedialog.EnforceSaveExtension(chosen, "*.json")
	}

	p.mu.Lock()
	p.lastPlyBook = pb
	p.lastCutTable = cut
	p.mu.Unlock()

	if outPath != "" {
		if wErr := os.WriteFile(outPath, raw, 0o600); wErr != nil {
			p.setExportStatus(fmt.Sprintf("Write failed: %v", wErr), components.ToneCritical)
			return pb, cut, wErr
		}
		p.mu.Lock()
		p.LastExportPath = outPath
		p.mu.Unlock()
		p.setExportStatus(fmt.Sprintf("Exported %s (%d plies, %.2f kg)", filepath.Base(outPath), cut.TotalPlies, cut.TotalMassKg), components.ToneNominal)
		if p.ctrl != nil {
			p.ctrl.LogConsole("EXPORT", "Exported ASME Y14.5 composite TDP ply-book to %s (%d bytes)", filepath.Base(outPath), len(raw))
			p.ctrl.PushToast(appbase.ToastSuccess, fmt.Sprintf("Exported %s", filepath.Base(outPath)), 4*time.Second)
		}
	} else {
		p.setExportStatus(fmt.Sprintf("Generated %s (%d plies, %.2f mm, %.2f kg)", pb.PartNumber, cut.TotalPlies, cut.TotalThicknessMM, cut.TotalMassKg), components.ToneAccent)
	}
	return pb, cut, nil
}

// LastExportedPlyBook returns the most recently generated TDP PlyBook and CutPatternTable.
func (p *CompositesPanel) LastExportedPlyBook() (composite.PlyBook, composites.CutPatternTable) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.lastPlyBook, p.lastCutTable
}

func (p *CompositesPanel) snapshotModel() *model.AircraftModel {
	if p.ctrl != nil && p.ctrl.Store != nil {
		return p.ctrl.Store.Snapshot()
	}
	return nil
}

func (p *CompositesPanel) refreshCalculations() {
	if p.lamDirty {
		lam := p.Laminate()
		p.syncLaminateToController()
		if clt, err := composites.EvaluateCLT(lam); err == nil {
			p.lamCache = clt
		}
		nxNm := p.appliedNxKNm * 1000.0
		if str, err := composites.EvaluateStrength(lam, composites.InPlaneAndBendingLoad{
			Nx:  nxNm,
			Ny:  0.15 * nxNm,
			Nxy: 0.10 * math.Abs(nxNm),
		}); err == nil {
			p.strCache = str
		}
		compLoad := math.Max(1000.0, -nxNm)
		if nxNm > 0 {
			compLoad = 0.25 * nxNm
		}
		if buck, err := composites.EvaluatePanelBuckling(lam, composites.PanelBucklingInput{
			LengthAM: p.panelLengthM,
			WidthBM:  0.60 * p.panelLengthM,
			NxCompNm: compLoad,
		}); err == nil {
			p.buckCache = buck
		}
		p.lamDirty = false
	}

	m := p.snapshotModel()
	var rev model.RevisionID
	if m != nil {
		rev = m.Revision
	}
	if p.burnDirty || rev != p.lastModelID || math.Abs(p.sloshPitchDeg-p.lastPitch) > 1e-4 {
		p.lastModelID = rev
		p.lastPitch = p.sloshPitchDeg
		p.burnCache = computeLiveOrFallbackBurnCurve(m, p.sloshPitchDeg)
		p.burnDirty = false
	}
}

func computeLiveOrFallbackBurnCurve(m *model.AircraftModel, pitchDeg float64) tanks.BurnCurveResult {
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
			if maxH <= 0.15 {
				continue
			}
			tk, err := tanks.BuildFuselageConformalTank(f, tanks.FuselageTankSpec{
				ID:             f.ID + "_aux_tank",
				XStart:         x0 + 0.30*spanX,
				XEnd:           x0 + 0.62*spanX,
				FloorZ:         minZ + 0.05*maxH,
				CeilingZ:       minZ + 0.55*(maxZ-minZ),
				WallAllowanceM: 0.015,
				UsableFactor:   0.96,
				Medium:         tanks.MediumJetA,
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
			if w.Symmetric {
				tL, tR, err := tanks.BuildSymmetricWingboxTanks(w, tanks.WingboxTankSpec{
					ID:             w.ID + "_wb",
					EtaIn:          0.12,
					EtaOut:         0.78,
					FrontSparFrac:  0.18,
					RearSparFrac:   0.66,
					SkinAllowanceM: 0.004,
					UsableFactor:   0.95,
					Medium:         tanks.MediumJetA,
					FeedPriority:   2,
					SpanSubdivs:    10,
					ChordSubdivs:   20,
				})
				if err == nil {
					volTanks = append(volTanks, tL, tR)
					break
				}
			} else {
				tk, err := tanks.BuildWingboxTank(w, tanks.WingboxTankSpec{
					ID:             w.ID + "_wb",
					EtaIn:          0.12,
					EtaOut:         0.78,
					FrontSparFrac:  0.18,
					RearSparFrac:   0.66,
					SkinAllowanceM: 0.004,
					UsableFactor:   0.95,
					Medium:         tanks.MediumJetA,
					FeedPriority:   2,
					SpanSubdivs:    10,
					ChordSubdivs:   20,
				})
				if err == nil {
					volTanks = append(volTanks, tk)
					break
				}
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
			XStart:       2.0,
			XEnd:         4.2,
			FloorZ:       -0.65,
			CeilingZ:     -0.05,
			UsableFactor: 0.96,
			Medium:       tanks.MediumJetA,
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
			EtaIn:         0.08,
			EtaOut:        0.82,
			FrontSparFrac: 0.18,
			RearSparFrac:  0.66,
			UsableFactor:  0.95,
			Medium:        tanks.MediumJetA,
			FeedPriority:  2,
			SpanSubdivs:   10,
			ChordSubdivs:  20,
		}); err == nil {
			volTanks = append(volTanks, tL, tR)
		}
	}

	res, err := tanks.EvaluateBurnCurve(volTanks, tanks.BurnSequenceOptions{
		Attitude:  tanks.AttitudeDeg{PitchDeg: pitchDeg, BankDeg: 0},
		Steps:     5, // 100%, 75%, 50%, 25%, 0%
		DryMassKg: 1450.0,
		DryCGCAD:  math3d.Vec3{X: 3.75, Y: 0, Z: 0.05},
	})
	if err != nil {
		return tanks.BurnCurveResult{}
	}
	return res
}

// Layout renders the Composites & Volumetric Tanks inspector and analysis panel.
func (p *CompositesPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	if th == nil {
		return layout.Dimensions{}
	}
	p.ensureInit()
	p.refreshCalculations()

	sections := []layout.Widget{
		func(gtx layout.Context) layout.Dimensions { return p.layoutStackEditorCard(gtx, th) },
		func(gtx layout.Context) layout.Dimensions { return p.layoutCLTKPIsCard(gtx, th) },
		func(gtx layout.Context) layout.Dimensions { return p.layoutPlyScheduleCard(gtx, th) },
		func(gtx layout.Context) layout.Dimensions { return p.layoutVolumetricTanksCard(gtx, th) },
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.DockHeader(gtx, th, "Composite Laminates (CLT) & Volumetric Fuel Slosh", func(gtx layout.Context) layout.Dimensions {
				symTxt := "Unsymmetric"
				tone := components.ToneCaution
				if p.lamCache.IsSymmetric && p.lamCache.IsBalanced {
					symTxt = "Sym + Balanced"
					tone = components.ToneNominal
				} else if p.lamCache.IsSymmetric {
					symTxt = "Symmetric"
					tone = components.ToneNominal
				}
				return components.Badge(gtx, th, symTxt, tone)
			})
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return panelScrollList(gtx, th, &p.scrollList, len(sections), func(gtx layout.Context, idx int) layout.Dimensions {
				return layout.Inset{
					Left:   unit.Dp(10),
					Right:  unit.Dp(10),
					Top:    unit.Dp(6),
					Bottom: unit.Dp(6),
				}.Layout(gtx, sections[idx])
			})
		}),
	)
}

func (p *CompositesPanel) layoutStackEditorCard(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	return components.Card(gtx, th, "Laminate & Sandwich Layup Schedule", func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				lbl := panelLabel(th, "Lamina Material (CFK / GFK)")
				lbl.Color = th.Pal.TextSecondary
				lbl.TextSize = unit.Sp(12)
				return layout.Inset{Bottom: unit.Dp(4)}.Layout(gtx, lbl.Layout)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.SegmentedControl(gtx, th, compMatLabels, p.matIdx, p.matClicks[:], components.SegmentedOpts{
						FullWidth: true,
						HeightDp:  unit.Dp(24),
					}, func(idx int) {
						p.matIdx = idx
						matID := p.activeMaterialID()
						for i := range p.plies {
							p.plies[i].MaterialID = matID
						}
						p.lamDirty = true
						p.syncLaminateToController()
					})
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				lbl := panelLabel(th, "Sandwich Core")
				lbl.Color = th.Pal.TextSecondary
				lbl.TextSize = unit.Sp(12)
				return layout.Inset{Bottom: unit.Dp(4)}.Layout(gtx, lbl.Layout)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.SegmentedControl(gtx, th, compCoreLabels, p.coreIdx, p.coreClicks[:], components.SegmentedOpts{
						FullWidth: true,
						HeightDp:  unit.Dp(24),
					}, func(idx int) {
						p.coreIdx = idx
						p.lamDirty = true
						p.syncLaminateToController()
					})
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return components.Button(gtx, th, &p.btnAdd0, "+ 0 deg", components.ButtonSecondary, components.ButtonCompact, false, func() {
									p.AddPly(0)
								})
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return components.Button(gtx, th, &p.btnAdd45, "+45 deg", components.ButtonSecondary, components.ButtonCompact, false, func() {
									p.AddPly(45)
								})
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return components.Button(gtx, th, &p.btnAddNeg45, "-45 deg", components.ButtonSecondary, components.ButtonCompact, false, func() {
									p.AddPly(-45)
								})
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return components.Button(gtx, th, &p.btnAdd90, "+90 deg", components.ButtonSecondary, components.ButtonCompact, false, func() {
									p.AddPly(90)
								})
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return components.Button(gtx, th, &p.btnPopPly, "Pop", components.ButtonGhost, components.ButtonCompact, false, func() {
									p.PopPly()
								})
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return components.Button(gtx, th, &p.btnQuasiIso, "Quasi-Iso", components.ButtonGhost, components.ButtonCompact, false, func() {
									p.resetQuasiIsotropic()
								})
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							symLabel := "Sym: OFF"
							if p.symmetric {
								symLabel = "Sym: ON"
							}
							return components.Button(gtx, th, &p.btnSymmetry, symLabel, components.ButtonSecondary, components.ButtonCompact, p.symmetric, func() {
								p.SetSymmetric(!p.symmetric)
							}, components.ButtonOpts{AccentTint: true})
						}),
					)
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if p.coreIdx == 0 {
					return layout.Dimensions{}
				}
				dims, ev := components.FlyoutSliderRowCoalesced(
					gtx, th, "Core Thickness", fmt.Sprintf("%.1f mm", p.coreThickMM),
					&p.slCoreThick, p.coreThickMM, 2.0, 25.0,
				)
				if ev.Changed {
					p.coreThickMM = ev.Value
					p.lamDirty = true
					p.syncLaminateToController()
				}
				return layout.Inset{Bottom: unit.Dp(4)}.Layout(gtx, func(layout.Context) layout.Dimensions { return dims })
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(
					gtx, th, "Running Load Nx", fmt.Sprintf("%+.0f kN/m", p.appliedNxKNm),
					&p.slNxLoad, p.appliedNxKNm, -600.0, 600.0,
				)
				if ev.Changed {
					p.appliedNxKNm = ev.Value
					p.lamDirty = true
				}
				return layout.Inset{Bottom: unit.Dp(4)}.Layout(gtx, func(layout.Context) layout.Dimensions { return dims })
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(
					gtx, th, "Bay Length a", fmt.Sprintf("%.2f m", p.panelLengthM),
					&p.slPanelLen, p.panelLengthM, 0.25, 2.50,
				)
				if ev.Changed {
					p.panelLengthM = ev.Value
					p.lamDirty = true
				}
				return dims
			}),
		)
	})
}

func (p *CompositesPanel) layoutCLTKPIsCard(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	c := p.lamCache
	s := p.strCache
	b := p.buckCache

	twTone := components.ToneNominal
	twBadge := "PASS"
	if s.FirstPlyFailed || s.MinTsaiWuRF < 1.0 {
		twTone = components.ToneCritical
		twBadge = "FPF"
	} else if s.MinTsaiWuRF < 1.5 {
		twTone = components.ToneCaution
		twBadge = "LOW"
	}

	buckTone := components.ToneNominal
	buckBadge := "STABLE"
	if b.ReserveFactor < 1.0 {
		buckTone = components.ToneCritical
		buckBadge = "BUCKLE"
	} else if b.ReserveFactor < 1.5 {
		buckTone = components.ToneCaution
		buckBadge = "MARGIN"
	}

	warpBadge := "FLAT"
	warpTone := components.ToneNominal
	if c.CureWarpageRisk {
		warpBadge = "WARP"
		warpTone = components.ToneCaution
	}

	modEx, modEy, modGxy := c.FacesheetExGPa, c.FacesheetEyGPa, c.FacesheetGxyGPa
	if c.CoreThicknessMM <= 0 {
		modEx, modEy, modGxy = c.ExGPa, c.EyGPa, c.GxyGPa
	}

	kpis := []components.KPI{
		{
			Label: "Moduli Ex / Ey / Gxy",
			Value: fmt.Sprintf("%.1f / %.1f / %.1f GPa", modEx, modEy, modGxy),
		},
		{
			Label: "Areal Weight & Gauge",
			Value: fmt.Sprintf("%.0f g/m^2 (%.2f mm)", c.ArealDensityGm2, c.TotalThicknessMM),
			Badge: fmt.Sprintf("%d plies", c.NumStructuralPlies),
			Tone:  components.ToneNeutral,
		},
		{
			Label: "Tsai-Wu Reserve Factor",
			Value: fmt.Sprintf("RF %.2f (FI %.3f)", s.MinTsaiWuRF, s.MaxTsaiWuFI),
			Badge: twBadge,
			Tone:  twTone,
		},
		{
			Label: "Panel Buckling & Wrinkling",
			Value: fmt.Sprintf("RF %.2f (%.0f kN/m)", b.ReserveFactor, b.GoverningCriticalLoadNm/1000.0),
			Badge: buckBadge,
			Tone:  buckTone,
		},
		{
			Label: "ABD Stiffness A11 / D11",
			Value: fmt.Sprintf("%.1f MN/m | %.0f N*m", c.A[0][0]*1e-6, c.D[0][0]),
			Badge: warpBadge,
			Tone:  warpTone,
		},
		{
			Label: "Fuel Burn CG Excursion",
			Value: fmt.Sprintf("%.1f kg | dX %.0f mm", p.burnCache.FullFuelMassKg, p.burnCache.FuelCGTravelXM*1000.0),
		},
	}

	return components.Card(gtx, th, "Classical Laminate Theory (ABD) & Stability Margins", func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.KPIGrid(gtx, th, 3, kpis)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.Divider(gtx, th)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.Button(gtx, th, &p.btnExport, "Export ASME Y14.5 TDP Ply-Book", components.ButtonPrimary, components.ButtonStandard, false, func() {
							p.startExportTDPPlyBookDialog()
						})
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						expStatus, expTone := p.exportStatusSnapshot()
						if expStatus == "" {
							return layout.Dimensions{}
						}
						return layout.Inset{Left: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							lbl := panelLabel(th, expStatus)
							lbl.TextSize = unit.Sp(12)
							lbl.Font.Weight = font.Medium
							if expTone == components.ToneCaution {
								lbl.Color = th.Pal.StatusCaution
							} else if expTone == components.ToneCritical {
								lbl.Color = th.Pal.StatusCritical
							} else {
								lbl.Color = th.Pal.TextSecondary
							}
							lbl.MaxLines = 1
							return lbl.Layout(gtx)
						})
					}),
				)
			}),
		)
	})
}

func (p *CompositesPanel) layoutPlyScheduleCard(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	headers := []string{"#", "Zone", "Material", "Angle", "Sig1 (MPa)", "Tsai-Wu RF"}
	weights := []float32{0.08, 0.18, 0.24, 0.14, 0.18, 0.18}
	rows := make([][]components.TableCell, 0, len(p.strCache.Plies))
	for _, pl := range p.strCache.Plies {
		tone := components.ToneNominal
		if pl.TsaiWuRF < 1.0 {
			tone = components.ToneCritical
		} else if pl.TsaiWuRF < 1.5 {
			tone = components.ToneCaution
		}
		rows = append(rows, []components.TableCell{
			{Text: fmt.Sprintf("%d", pl.PlyIndex+1)},
			{Text: pl.Zone},
			{Text: pl.MaterialID},
			{Text: fmt.Sprintf("%+.0f deg", pl.AngleDeg)},
			{Text: fmt.Sprintf("%+.1f", pl.Sigma1MPa)},
			{Text: fmt.Sprintf("%.2f", pl.TsaiWuRF), IsBadge: true, Tone: tone},
		})
	}
	return components.Card(gtx, th, "Ply-by-Ply Stress Recovery & First-Ply Failure Schedule", func(gtx layout.Context) layout.Dimensions {
		maxH := gtx.Dp(unit.Dp(190))
		tgtx := gtx
		if tgtx.Constraints.Max.Y > maxH {
			tgtx.Constraints.Max.Y = maxH
		}
		tgtx.Constraints.Min.Y = 0
		return components.DataTableVirtual(tgtx, th, &p.plyTableList, headers, weights, rows)
	})
}

func (p *CompositesPanel) layoutVolumetricTanksCard(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	headers := []string{"System Fill", "Volume (L)", "Fuel Mass (kg)", "Fuel X_CG (m)", "Fuel Z_CG (m)"}
	weights := []float32{0.18, 0.20, 0.22, 0.20, 0.20}
	rows := make([][]components.TableCell, 0, len(p.burnCache.Steps))
	for _, st := range p.burnCache.Steps {
		rows = append(rows, []components.TableCell{
			{Text: fmt.Sprintf("%.0f%%", st.SystemFillFraction*100.0)},
			{Text: fmt.Sprintf("%.1f", st.FuelVolumeLiters)},
			{Text: fmt.Sprintf("%.1f", st.FuelMassKg)},
			{Text: fmt.Sprintf("%.3f", st.FuelCGCAD.X)},
			{Text: fmt.Sprintf("%+.3f", st.FuelCGCAD.Z)},
		})
	}

	return components.Card(gtx, th, "Volumetric Conformal Fuel Burn (100% -> 0%) & Attitude Slosh", func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(
					gtx, th, "Pitch Attitude", fmt.Sprintf("%+.1f deg", p.sloshPitchDeg),
					&p.slTankPitch, p.sloshPitchDeg, -20.0, 20.0,
				)
				if ev.Changed {
					p.sloshPitchDeg = ev.Value
					p.burnDirty = true
				}
				return layout.Inset{Bottom: unit.Dp(8)}.Layout(gtx, func(layout.Context) layout.Dimensions { return dims })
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
