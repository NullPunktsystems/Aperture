package panels

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"math"
	"sync"
	"time"

	"github.com/NullPunktsystems/santokki/f32"
	"github.com/NullPunktsystems/santokki/font"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/op/paint"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/santokki/widget"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l1"
	"github.com/NullPunktsystems/Aperture/pkg/geom/airfoil"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

// AirfoilCSTParams holds parametric CST/spline shaping controls for the 2D Airfoil Editor (#129).
type AirfoilCSTParams struct {
	Code         string     `json:"code"`
	Upper        [4]float64 `json:"upper_cst"`
	Lower        [4]float64 `json:"lower_cst"`
	ThicknessPct float64    `json:"thickness_pct"` // Target max t/c [%]
	CamberPct    float64    `json:"camber_pct"`    // Mean camber [%]
	ReflexPct    float64    `json:"reflex_pct"`    // Aft TE reflex [%] (+ raises aft TE)
	TEGap        float64    `json:"te_gap"`        // Trailing-edge gap / chord
	Mach         float64    `json:"mach"`
	Re           float64    `json:"re"`
}

// AirfoilPolarPoint is one evaluated AoA point from the L1 viscous airfoil solver.
type AirfoilPolarPoint struct {
	AlphaDeg float64 `json:"alpha_deg"`
	Cl       float64 `json:"cl"`
	Cd       float64 `json:"cd"`
	CmC4     float64 `json:"cm_c4"`
	LD       float64 `json:"l_over_d"`
}

// AirfoilPolarFeedback summarizes live L1 viscous polar metrics for the shaped airfoil.
type AirfoilPolarFeedback struct {
	ClMax          float64             `json:"cl_max"`
	CdMin          float64             `json:"cd_min"`
	MaxLD          float64             `json:"max_l_over_d"`
	AlphaAtMaxLD   float64             `json:"alpha_at_max_ld_deg"`
	Cm0            float64             `json:"cm0"`
	ThicknessRatio float64             `json:"thickness_ratio"`
	CamberRatio    float64             `json:"camber_ratio"`
	Points         []AirfoilPolarPoint `json:"points"`
}

// DefaultAirfoilCSTParams returns a clean cambered subsonic CST baseline (~12% t/c, 2% camber).
func DefaultAirfoilCSTParams() AirfoilCSTParams {
	return AirfoilCSTParams{
		Code:         "CST-2412",
		Upper:        [4]float64{0.19, 0.22, 0.20, 0.16},
		Lower:        [4]float64{-0.15, -0.13, -0.10, -0.07},
		ThicknessPct: 12.0,
		CamberPct:    2.0,
		ReflexPct:    0.0,
		TEGap:        0.002,
		Mach:         0.20,
		Re:           2.0e6,
	}
}

// AirfoilCSTParamsFromSpec converts any model.AirfoilSpec into editable CST parameters.
func AirfoilCSTParamsFromSpec(spec model.AirfoilSpec) AirfoilCSTParams {
	p := DefaultAirfoilCSTParams()
	if spec.Code != "" {
		p.Code = spec.Code
	}
	if len(spec.UpperCST) >= 4 && len(spec.LowerCST) >= 4 {
		for i := 0; i < 4; i++ {
			p.Upper[i] = spec.UpperCST[i]
			p.Lower[i] = spec.LowerCST[i]
		}
		if spec.TEGap >= 0 && spec.TEGap <= 0.05 {
			p.TEGap = spec.TEGap
		}
		if sec, err := airfoil.FromCST(p.Code, p.Upper[:], p.Lower[:], 0.5, 1.0, p.TEGap, 49); err == nil && sec != nil {
			p.ThicknessPct = clampF64(sec.ThicknessRatio*100.0, 4.0, 24.0)
			p.CamberPct = clampF64(sec.CamberRatio*100.0, -6.0, 10.0)
		}
		return p
	}
	sec, err := airfoil.FromSpec(spec, 49)
	if err != nil || sec == nil {
		return p
	}
	if uw, err := airfoil.FitCST(sec.Upper, 3, 0.5, 1.0, 0.5*sec.TEGap); err == nil && len(uw) >= 4 {
		for i := 0; i < 4; i++ {
			p.Upper[i] = uw[i]
		}
	}
	if lw, err := airfoil.FitCST(sec.Lower, 3, 0.5, 1.0, -0.5*sec.TEGap); err == nil && len(lw) >= 4 {
		for i := 0; i < 4; i++ {
			p.Lower[i] = lw[i]
		}
	}
	p.ThicknessPct = clampF64(sec.ThicknessRatio*100.0, 4.0, 24.0)
	p.CamberPct = clampF64(sec.CamberRatio*100.0, -6.0, 10.0)
	p.TEGap = clampF64(sec.TEGap, 0.0, 0.02)
	return p
}

// EffectiveCSTWeights combines the base CST control weights with Thickness, Camber, and Reflex tuning.
func EffectiveCSTWeights(p AirfoilCSTParams) (upper, lower []float64) {
	upper = make([]float64, 4)
	lower = make([]float64, 4)
	// Decompose base weights into symmetric thickness and camber components.
	var sym [4]float64
	var cam [4]float64
	var baseThickSum float64
	for i := 0; i < 4; i++ {
		u := p.Upper[i]
		l := p.Lower[i]
		if math.IsNaN(u) || math.IsInf(u, 0) {
			u = 0.16
		}
		if math.IsNaN(l) || math.IsInf(l, 0) {
			l = -0.14
		}
		sym[i] = math.Max(0.02, 0.5*(u-l))
		cam[i] = 0.5 * (u + l)
		baseThickSum += sym[i]
	}
	targetScale := 1.0
	if baseThickSum > 1e-4 && !math.IsNaN(p.ThicknessPct) && p.ThicknessPct > 0 {
		// Nominal sum of 4 Bernstein half-thickness weights for 12% t/c is ~0.64.
		targetScale = clampF64((p.ThicknessPct/12.0)*(0.64/baseThickSum), 0.35, 2.2)
	}
	camTarget := clampF64(p.CamberPct, -6.0, 10.0) / 100.0
	reflex := clampF64(p.ReflexPct, -6.0, 8.0) / 100.0
	// Mid-chord camber shaping + aft reflex shaping (negative aft camber produces upward TE slope and nose-up Cm0).
	camShape := [4]float64{0.6, 1.35, 1.25, 0.7}
	reflexShape := [4]float64{0.0, 0.30, -0.85, -1.65}

	for i := 0; i < 4; i++ {
		t := sym[i] * targetScale
		c := 0.35*cam[i] + camTarget*camShape[i] + reflex*reflexShape[i]
		upper[i] = c + t
		lower[i] = c - t
	}
	return upper, lower
}

// BuildCSTAirfoilSection evaluates the shaped CST airfoil and returns its Section and portable AirfoilSpec.
func BuildCSTAirfoilSection(p AirfoilCSTParams) (*airfoil.Section, model.AirfoilSpec, error) {
	for _, v := range []float64{p.ThicknessPct, p.CamberPct, p.ReflexPct, p.TEGap, p.Mach, p.Re} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return nil, model.AirfoilSpec{}, errors.New("airfoil_editor: non-finite CST parameter")
		}
	}
	teGap := clampF64(p.TEGap, 0.0, 0.025)
	upper, lower := EffectiveCSTWeights(p)
	code := p.Code
	if code == "" {
		code = "CST-CUSTOM"
	}
	sec, err := airfoil.FromCST(code, upper, lower, 0.5, 1.0, teGap, 57)
	if err != nil {
		return nil, model.AirfoilSpec{}, err
	}
	spec := model.AirfoilSpec{
		Type:     "cst",
		Code:     code,
		UpperCST: upper,
		LowerCST: lower,
		TEGap:    teGap,
		ThickMax: sec.ThicknessRatio,
	}
	return sec, spec, nil
}

// EvaluateAirfoilL1Polar runs the pure-Go Level-1 viscous airfoil solver on the shaped CST section.
func EvaluateAirfoilL1Polar(ctx context.Context, p AirfoilCSTParams) (*AirfoilPolarFeedback, error) {
	sec, _, err := BuildCSTAirfoilSection(p)
	if err != nil {
		return nil, err
	}
	mach := clampF64(p.Mach, 0.05, 0.78)
	re := p.Re
	if re <= 1e4 {
		re = 2.0e6
	}
	alphasDeg := []float64{-4, -2, 0, 2, 4, 6, 8, 10, 12}
	alphasRad := make([]float64, len(alphasDeg))
	for i, a := range alphasDeg {
		alphasRad[i] = a * math.Pi / 180.0
	}
	aeroSec := &aero.AirfoilSection{
		ID:             sec.ID,
		Points:         sec.Points,
		Chord:          1.0,
		ThicknessRatio: sec.ThicknessRatio,
		MaxThickXC:     sec.MaxThickX,
		CamberRatio:    sec.CamberRatio,
		TEGap:          sec.TEGap,
	}
	cfg := l1.DefaultConfig()
	cfg.Viscous = true
	polar, err := l1.SolvePolar(ctx, aeroSec, mach, re, alphasRad, cfg)
	if err != nil {
		return nil, err
	}
	fb := &AirfoilPolarFeedback{
		ClMax:          math.Inf(-1),
		CdMin:          math.Inf(1),
		MaxLD:          math.Inf(-1),
		ThicknessRatio: sec.ThicknessRatio,
		CamberRatio:    sec.CamberRatio,
		Points:         make([]AirfoilPolarPoint, 0, len(polar.Points)),
	}
	for i, pt := range polar.Points {
		if math.IsNaN(pt.Cl) || math.IsInf(pt.Cl, 0) || math.IsNaN(pt.Cd) || math.IsInf(pt.Cd, 0) {
			continue
		}
		cd := math.Max(0.0025, pt.Cd)
		ld := pt.Cl / cd
		aDeg := alphasDeg[i]
		fb.Points = append(fb.Points, AirfoilPolarPoint{
			AlphaDeg: aDeg,
			Cl:       pt.Cl,
			Cd:       cd,
			CmC4:     pt.CmC4,
			LD:       ld,
		})
		if pt.Cl > fb.ClMax {
			fb.ClMax = pt.Cl
		}
		if cd < fb.CdMin {
			fb.CdMin = cd
		}
		if ld > fb.MaxLD {
			fb.MaxLD = ld
			fb.AlphaAtMaxLD = aDeg
		}
		if math.Abs(aDeg) < 0.01 {
			fb.Cm0 = pt.CmC4
		}
	}
	if len(fb.Points) == 0 {
		return nil, errors.New("airfoil_editor: L1 polar produced zero finite points")
	}
	return fb, nil
}

var airfoilPresetLabels = []string{"NACA 2412", "Reflex Plank", "Laminar 15%", "Sym 0012"}

// AirfoilEditorPanel renders the 2D Airfoil CST/Spline Editor with async L1 polar feedback (#129).
type AirfoilEditorPanel struct {
	ctrl              *app.Controller
	OnApply           func(model.AirfoilSpec)
	OnPolarImported   func(*l1.MultiRePolarSet)
	OnRequestPolarDoc func(apply func(path string))

	mu            sync.Mutex
	params        AirfoilCSTParams
	section       *airfoil.Section
	spec          model.AirfoilSpec
	feedback      *AirfoilPolarFeedback
	evalRunning   bool
	evalErr       string
	cancelEval    context.CancelFunc
	activePreset  int
	importedPolar *l1.MultiRePolarSet
	polarStatus   string
	polarErr      string

	presetClicks   [4]widget.Clickable
	slThick        widget.Float
	slCamber       widget.Float
	slReflex       widget.Float
	slTEGap        widget.Float
	slMach         widget.Float
	btnApply       widget.Clickable
	btnImportPolar widget.Clickable
	btnClearPolar  widget.Clickable
	list           widget.List
}

// NewAirfoilEditorPanel initializes an AirfoilEditorPanel with default CST parameters.
func NewAirfoilEditorPanel(ctrl *app.Controller) *AirfoilEditorPanel {
	p := &AirfoilEditorPanel{
		ctrl:   ctrl,
		params: DefaultAirfoilCSTParams(),
	}
	p.list.Axis = layout.Vertical
	p.rebuildSectionLocked()
	return p
}

func (p *AirfoilEditorPanel) ID() dock.PanelID { return "airfoil_editor" }
func (p *AirfoilEditorPanel) Title() string    { return "Airfoil Editor" }

// Close cancels any in-flight background L1 polar computation.
func (p *AirfoilEditorPanel) Close() {
	p.mu.Lock()
	if p.cancelEval != nil {
		p.cancelEval()
		p.cancelEval = nil
	}
	p.mu.Unlock()
}

// Params returns a snapshot of the current CST parameters.
func (p *AirfoilEditorPanel) Params() AirfoilCSTParams {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.params
}

// Feedback returns the latest completed L1 polar feedback (nil if not yet evaluated).
func (p *AirfoilEditorPanel) Feedback() *AirfoilPolarFeedback {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.feedback
}

// SetParams updates CST shaping parameters, rebuilds the 2D section, and triggers async L1 polar evaluation.
func (p *AirfoilEditorPanel) SetParams(params AirfoilCSTParams) {
	p.mu.Lock()
	p.params = params
	p.rebuildSectionLocked()
	p.mu.Unlock()
	p.TriggerPolarEval()
}

func (p *AirfoilEditorPanel) rebuildSectionLocked() {
	sec, spec, err := BuildCSTAirfoilSection(p.params)
	if err == nil {
		p.section = sec
		p.spec = spec
	}
}

// TriggerPolarEval launches a cancellable background L1 polar solve without blocking Gio Layout.
func (p *AirfoilEditorPanel) TriggerPolarEval() {
	p.mu.Lock()
	if p.cancelEval != nil {
		p.cancelEval()
	}
	ctx, cancel := context.WithCancel(context.Background())
	p.cancelEval = cancel
	p.evalRunning = true
	p.evalErr = ""
	paramsCopy := p.params
	p.mu.Unlock()

	go func() {
		defer cancel()
		fb, err := EvaluateAirfoilL1Polar(ctx, paramsCopy)
		if ctx.Err() != nil {
			return
		}
		p.mu.Lock()
		p.evalRunning = false
		if err != nil {
			p.evalErr = err.Error()
		} else {
			p.feedback = fb
			p.evalErr = ""
		}
		p.mu.Unlock()
	}()
}

func (p *AirfoilEditorPanel) applyPreset(idx int) {
	base := DefaultAirfoilCSTParams()
	switch idx {
	case 1:
		base.Code = "CST-REFLEX"
		base.ThicknessPct = 11.0
		base.CamberPct = 1.8
		base.ReflexPct = 3.2
	case 2:
		base.Code = "CST-LAM15"
		base.ThicknessPct = 15.0
		base.CamberPct = 2.6
		base.ReflexPct = 0.0
	case 3:
		base.Code = "CST-0012"
		base.Upper = [4]float64{0.17, 0.16, 0.14, 0.11}
		base.Lower = [4]float64{-0.17, -0.16, -0.14, -0.11}
		base.ThicknessPct = 12.0
		base.CamberPct = 0.0
		base.ReflexPct = 0.0
	}
	p.mu.Lock()
	p.activePreset = idx
	p.mu.Unlock()
	p.SetParams(base)
}

// Layout renders the 2D Airfoil CST/Spline Editor panel using Gongjang-core design primitives.
func (p *AirfoilEditorPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	p.mu.Lock()
	params := p.params
	sec := p.section
	spec := p.spec
	fb := p.feedback
	running := p.evalRunning
	evalErr := p.evalErr
	activePreset := p.activePreset
	p.mu.Unlock()

	if running {
		gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(40 * time.Millisecond)})
	}

	components.SetSliderNorm(&p.slThick, params.ThicknessPct, 4.0, 24.0)
	components.SetSliderNorm(&p.slCamber, params.CamberPct, -6.0, 10.0)
	components.SetSliderNorm(&p.slReflex, params.ReflexPct, -6.0, 8.0)
	components.SetSliderNorm(&p.slTEGap, params.TEGap*100.0, 0.0, 2.0)
	components.SetSliderNorm(&p.slMach, params.Mach, 0.08, 0.75)

	items := []layout.Widget{
		func(gtx layout.Context) layout.Dimensions {
			return components.TonalCard(gtx, th, layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10), Top: unit.Dp(8), Bottom: unit.Dp(10)}, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return components.PropCategoryHeader(gtx, th, nil, "2D Airfoil CST / Spline Shaper", true, nil)
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.SegmentedControl(gtx, th, airfoilPresetLabels, activePreset, p.presetClicks[:], components.SegmentedOpts{FullWidth: true}, func(idx int) {
							p.applyPreset(idx)
						})
					}),
					layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return drawAirfoilProfileCanvas(gtx, th, sec)
					}),
					layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						d, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Max Thickness", fmt.Sprintf("%.1f%% c", params.ThicknessPct), &p.slThick, params.ThicknessPct, 4.0, 24.0)
						if ev.Changed || ev.DragEnd {
							params.ThicknessPct = ev.Value
							p.SetParams(params)
						}
						return d
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						d, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Mean Camber", fmt.Sprintf("%+.1f%% c", params.CamberPct), &p.slCamber, params.CamberPct, -6.0, 10.0)
						if ev.Changed || ev.DragEnd {
							params.CamberPct = ev.Value
							p.SetParams(params)
						}
						return d
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						d, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Aft Reflex", fmt.Sprintf("%+.1f%% c", params.ReflexPct), &p.slReflex, params.ReflexPct, -6.0, 8.0)
						if ev.Changed || ev.DragEnd {
							params.ReflexPct = ev.Value
							p.SetParams(params)
						}
						return d
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						d, ev := components.FlyoutSliderRowCoalesced(gtx, th, "TE Gap", fmt.Sprintf("%.2f%% c", params.TEGap*100.0), &p.slTEGap, params.TEGap*100.0, 0.0, 2.0)
						if ev.Changed || ev.DragEnd {
							params.TEGap = ev.Value / 100.0
							p.SetParams(params)
						}
						return d
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						d, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Eval Mach", fmt.Sprintf("M %.2f", params.Mach), &p.slMach, params.Mach, 0.08, 0.75)
						if ev.Changed || ev.DragEnd {
							params.Mach = ev.Value
							p.SetParams(params)
						}
						return d
					}),
					layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layoutAirfoilPolarSummary(gtx, th, fb, running, evalErr)
					}),
					layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						gtxBtn := gtx
						gtxBtn.Constraints.Min.X = gtx.Constraints.Max.X
						return components.ActionButton(gtxBtn, th, &p.btnApply, "Apply CST Airfoil to Wing", true, color.NRGBA{}, func() {
							if p.OnApply != nil {
								p.OnApply(spec)
							}
						})
					}),
				)
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			return p.layoutImportedPolarCard(gtx, th, params, fb)
		},
	}

	return p.list.Layout(gtx, len(items), func(gtx layout.Context, i int) layout.Dimensions {
		return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(6), Bottom: unit.Dp(6)}.Layout(gtx, items[i])
	})
}

func drawAirfoilProfileCanvas(gtx layout.Context, th *theme.Theme, sec *airfoil.Section) layout.Dimensions {
	w := gtx.Constraints.Max.X
	if w < 120 {
		w = 120
	}
	h := gtx.Dp(unit.Dp(130))
	sz := image.Pt(w, h)
	paint.FillShape(gtx.Ops, th.Pal.BgCardInset, clip.Rect{Max: sz}.Op())

	if sec == nil || len(sec.Upper) < 2 || len(sec.Lower) < 2 {
		return layout.Dimensions{Size: sz}
	}
	padX := float32(gtx.Dp(unit.Dp(16)))
	chordPx := float32(w) - 2*padX
	if chordPx < 40 {
		chordPx = 40
	}
	midY := float32(h) * 0.52
	scaleY := chordPx * 0.85
	maxH := float32(h) * 0.38
	if scaleY*0.18 > maxH {
		scaleY = maxH / 0.18
	}

	// Chord reference axis
	var axis clip.Path
	axis.Begin(gtx.Ops)
	axis.MoveTo(f32.Pt(padX, midY))
	axis.LineTo(f32.Pt(padX+chordPx, midY))
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Stroke{Path: axis.End(), Width: 1}.Op())

	// Airfoil outer contour
	var contour clip.Path
	contour.Begin(gtx.Ops)
	for i, pt := range sec.Upper {
		px := padX + float32(pt.X)*chordPx
		py := midY - float32(pt.Y)*scaleY
		if i == 0 {
			contour.MoveTo(f32.Pt(px, py))
		} else {
			contour.LineTo(f32.Pt(px, py))
		}
	}
	for i := len(sec.Lower) - 1; i >= 0; i-- {
		pt := sec.Lower[i]
		px := padX + float32(pt.X)*chordPx
		py := midY - float32(pt.Y)*scaleY
		contour.LineTo(f32.Pt(px, py))
	}
	contour.Close()
	paint.FillShape(gtx.Ops, th.Pal.AccentPrimary, clip.Stroke{Path: contour.End(), Width: 2}.Op())

	return layout.Dimensions{Size: sz}
}

func layoutAirfoilPolarSummary(gtx layout.Context, th *theme.Theme, fb *AirfoilPolarFeedback, running bool, evalErr string) layout.Dimensions {
	if running {
		lbl := panelLabel(th, "Solving L1 viscous polar...")
		lbl.TextSize = unit.Sp(12)
		lbl.Color = th.Pal.TextSecondary
		return lbl.Layout(gtx)
	}
	if evalErr != "" {
		lbl := panelLabel(th, "L1 Polar: "+evalErr)
		lbl.TextSize = unit.Sp(12)
		lbl.Color = th.Pal.StatusCritical
		return lbl.Layout(gtx)
	}
	if fb == nil {
		lbl := panelLabel(th, "Adjust CST controls to evaluate live L1 viscous polar.")
		lbl.TextSize = unit.Sp(12)
		lbl.Color = th.Pal.TextMuted
		return lbl.Layout(gtx)
	}
	summary := fmt.Sprintf("L1 Polar  |  Cl_max %.2f  |  Cd_min %.4f  |  L/D_max %.1f @ %.0f deg  |  Cm0 %+.3f",
		fb.ClMax, fb.CdMin, fb.MaxLD, fb.AlphaAtMaxLD, fb.Cm0)
	lbl := panelLabel(th, summary)
	lbl.Font.Typeface = "monospace"
	lbl.Font.Weight = font.Medium
	lbl.TextSize = unit.Sp(12)
	lbl.Color = th.Pal.TextPrimary
	return lbl.Layout(gtx)
}
