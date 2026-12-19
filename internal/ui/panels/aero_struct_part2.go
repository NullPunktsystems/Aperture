package panels

import (
	"errors"
	"fmt"
	"image"
	"strings"
	"sync"
	"time"

	"github.com/NullPunktsystems/santokki/font"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/op/paint"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/santokki/widget"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Gongjang-core/pkg/plot"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/appbase"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/filedialog"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

// aeroExportSection provides a Law-10 unified dataset + format selector and
// single Export action inside AeroDeckPanel (zero button walls).
type aeroExportSection struct {
	catClick     widget.Clickable
	datasetEnum  components.PropEnumState
	formatEnum   components.PropEnumState
	exportClick  widget.Clickable
	open         bool
	inited       bool
	datasetLabel string
	formatLabel  string

	mu        sync.Mutex
	exporting bool
	lastMsg   string
}

func (s *aeroExportSection) ensureInit() {
	if s.inited {
		return
	}
	s.open = true
	s.datasetLabel = app.ExportDatasetMenuOptions()[0]
	s.formatLabel = "CSV"
	s.inited = true
}

func (s *aeroExportSection) layoutRows(th *theme.Theme, ctrl *app.Controller) []layout.Widget {
	s.ensureInit()
	kind := app.ExportDatasetFromLabel(s.datasetLabel)
	formats := app.ExportFormatsForDataset(kind)
	validFmt := false
	for _, f := range formats {
		if f == s.formatLabel {
			validFmt = true
			break
		}
	}
	if !validFmt && len(formats) > 0 {
		s.formatLabel = formats[0]
	}

	s.mu.Lock()
	busy := s.exporting
	lastMsg := s.lastMsg
	s.mu.Unlock()

	rows := []layout.Widget{
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, &s.catClick, "Data & Report Export", s.open, func() {
				s.open = !s.open
			})
		},
	}
	if !s.open {
		return rows
	}

	datasetOpts := app.ExportDatasetMenuOptions()
	rows = append(rows,
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowEnum(gtx, th, &s.datasetEnum, "Dataset", s.datasetLabel, datasetOpts, false, func(sel string) {
				s.datasetLabel = sel
				nextKind := app.ExportDatasetFromLabel(sel)
				nextFmts := app.ExportFormatsForDataset(nextKind)
				if len(nextFmts) > 0 {
					s.formatLabel = nextFmts[0]
				}
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowEnum(gtx, th, &s.formatEnum, "Format", s.formatLabel, formats, true, func(sel string) {
				s.formatLabel = sel
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			btnLabel := fmt.Sprintf("Export %s...", s.formatLabel)
			if busy {
				btnLabel = "Exporting..."
			}
			return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.Button(gtx, th, &s.exportClick, btnLabel, components.ButtonSecondary, components.ButtonCompact, false, func() {
					if !busy {
						s.triggerExport(ctrl, kind, s.formatLabel)
					}
				})
			})
		},
	)
	if lastMsg != "" {
		msg := lastMsg
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Last Export", msg, false)
		})
	}
	return rows
}

func (s *aeroExportSection) triggerExport(ctrl *app.Controller, kind app.ExportDatasetKind, fmtLabel string) {
	if ctrl == nil {
		return
	}
	if err := evalgate.CheckFeature(evalgate.FeatureAeroReport); err != nil {
		ctrl.NotifyLicenseRequired("EXPORT", err.Error())
		return
	}
	format, ext, filterLabel, pattern := app.ExportFormatFromLabel(fmtLabel)
	defaultName := fmt.Sprintf("aperture_%s_%s.%s", string(kind), time.Now().Format("20060102_150405"), ext)

	s.mu.Lock()
	if s.exporting {
		s.mu.Unlock()
		return
	}
	s.exporting = true
	s.mu.Unlock()
	ctrl.MarkDirty(app.DirtyLayout)

	go func() {
		defer func() {
			s.mu.Lock()
			s.exporting = false
			s.mu.Unlock()
			ctrl.MarkDirty(app.DirtyLayout)
		}()
		outPath, err := pickSaveFile("Export "+s.datasetLabel, defaultName, filterLabel, pattern)
		if err != nil {
			if errors.Is(err, filedialog.ErrCanceled) {
				return
			}
			ctrl.LogConsole("EXPORT", "Save dialog failed: %v", err)
			ctrl.PushToast(appbase.ToastError, fmt.Sprintf("Export canceled: %v", err), 4*time.Second)
			return
		}
		outPath = filedialog.EnforceSaveExtension(strings.TrimSpace(outPath), pattern)
		if outPath == "" {
			return
		}
		if err := ctrl.ExportDatasetToPath(kind, format, outPath); err != nil {
			return
		}
		s.mu.Lock()
		s.lastMsg = fmt.Sprintf("%s (%s)", string(kind), strings.ToUpper(string(format)))
		s.mu.Unlock()
	}()
}

// polarOverlayState manages Baseline Polar A pinning and live Polar B
// comparison inside AeroPolarPanel.
type polarOverlayState struct {
	mu             sync.RWMutex
	baseline       *app.PolarSnapshot
	pinClick       widget.Clickable
	clearClick     widget.Clickable
	refPolar       *refdata.PolarDataset
	refVisible     bool
	refImportClick widget.Clickable
	refToggleClick widget.Clickable
	refClearClick  widget.Clickable
}

// PinBaseline captures the active LiveAero polar as Baseline Polar A.
func (o *polarOverlayState) PinBaseline(ctrl *app.Controller, label string) bool {
	if ctrl == nil {
		return false
	}
	snap := ctrl.CapturePolarSnapshot(label)
	if !snap.Valid() {
		return false
	}
	o.mu.Lock()
	o.baseline = &snap
	o.mu.Unlock()
	ctrl.MarkDirty(app.DirtyCharts)
	return true
}

// ClearBaseline removes the pinned Baseline Polar A overlay.
func (o *polarOverlayState) ClearBaseline(ctrl *app.Controller) {
	o.mu.Lock()
	o.baseline = nil
	o.mu.Unlock()
	if ctrl != nil {
		ctrl.MarkDirty(app.DirtyCharts)
	}
}

// HasBaseline reports whether a valid Baseline Polar A is currently pinned.
func (o *polarOverlayState) HasBaseline() bool {
	o.mu.RLock()
	ok := o.baseline != nil && o.baseline.Valid()
	o.mu.RUnlock()
	return ok
}

// Snapshot returns a copy of the pinned Baseline Polar A, if present.
func (o *polarOverlayState) Snapshot() (app.PolarSnapshot, bool) {
	o.mu.RLock()
	defer o.mu.RUnlock()
	if o.baseline == nil || !o.baseline.Valid() {
		return app.PolarSnapshot{}, false
	}
	return *o.baseline, true
}

func (o *polarOverlayState) layoutToolbarControls(gtx layout.Context, th *theme.Theme, ctrl *app.Controller) layout.Dimensions {
	hasBase := o.HasBaseline()
	children := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				lbl := "Pin Base A"
				if hasBase {
					lbl = "Re-Pin A"
				}
				return components.ToolButton(gtx, th, &o.pinClick, lbl, hasBase, func() {
					o.PinBaseline(ctrl, "")
				})
			})
		}),
	}
	if hasBase {
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.ToolButton(gtx, th, &o.clearClick, "Clear A", false, func() {
					o.ClearBaseline(ctrl)
				})
			})
		}))
	}
	children = append(children, o.layoutRefCSVControls(gtx, th, ctrl)...)
	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, children...)
}

func (o *polarOverlayState) layoutDeltaStrip(gtx layout.Context, th *theme.Theme, live app.LiveAeroState) layout.Dimensions {
	base, ok := o.Snapshot()
	if !ok {
		return layout.Dimensions{}
	}
	h := gtx.Dp(unit.Dp(22))
	w := gtx.Constraints.Max.X
	paint.FillShape(gtx.Ops, th.Pal.BgPanel, clip.Rect{Max: image.Pt(w, h)}.Op())
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, h-1), Max: image.Pt(w, h)}.Op())

	dLD := live.LDMax - base.LDMax
	dCD0 := live.CD0Total - base.CD0Total
	dSM := live.StaticMarginPct - base.StaticMarginPct
	dE := live.OswaldE - base.OswaldE

	sgtx := gtx
	sgtx.Constraints = layout.Exact(image.Pt(w, h))
	layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(sgtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.StatusCell(gtx, th, "Overlay: "+base.Label+" vs Live B", th.Pal.TextPrimary)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.StatusCell(gtx, th, fmt.Sprintf("dL/D %+.2f", dLD), th.Pal.TextSecondary)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.StatusCell(gtx, th, fmt.Sprintf("dCD0 %+.4f", dCD0), th.Pal.TextSecondary)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.StatusCell(gtx, th, fmt.Sprintf("dSM %+.1f%%", dSM), th.Pal.TextMuted)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.StatusCell(gtx, th, fmt.Sprintf("de %+.3f", dE), th.Pal.TextMuted)
		}),
	)
	return layout.Dimensions{Size: image.Pt(w, h)}
}

// buildPolarOverlaySeries appends Baseline Polar A as a dashed comparison curve
// to the active live Polar B series for the selected chart kind.
func (o *polarOverlayState) mergeSeries(chartKind int, live []plot.SeriesData) []plot.SeriesData {
	out := make([]plot.SeriesData, 0, len(live)+2)
	out = append(out, live...)
	if base, ok := o.Snapshot(); ok {
		switch chartKind {
		case 0: // CL vs Alpha
			out = append(out, plot.SeriesData{
				Name:   base.Label + " CL(a)",
				X:      base.AlphaDeg,
				Y:      base.CL,
				Dashed: true,
			})
		case 1: // Drag Polar
			if len(base.CDTotal) >= 2 && len(base.CL) >= 2 {
				out = append(out, plot.SeriesData{
					Name:   base.Label + " CD_total",
					X:      base.CDTotal,
					Y:      base.CL,
					Dashed: true,
				})
			}
		case 2: // Spanload Cl(y)
			if len(base.SpanY) >= 2 && len(base.SpanCl) >= 2 {
				out = append(out, plot.SeriesData{
					Name:   base.Label + " Cl(y)",
					X:      base.SpanY,
					Y:      base.SpanCl,
					Dashed: true,
				})
			}
		}
	}
	return o.mergeReferenceSeries(chartKind, out)
}

// PinBaseline pins the active LiveAero polar as Baseline Polar A for overlay comparison.
func (p *AeroPolarPanel) PinBaseline(label string) bool {
	if p == nil {
		return false
	}
	return p.overlay.PinBaseline(p.ctrl, label)
}

// ClearBaseline clears the pinned Baseline Polar A overlay.
func (p *AeroPolarPanel) ClearBaseline() {
	if p == nil {
		return
	}
	p.overlay.ClearBaseline(p.ctrl)
}

// HasBaseline reports whether Baseline Polar A is currently pinned.
func (p *AeroPolarPanel) HasBaseline() bool {
	if p == nil {
		return false
	}
	return p.overlay.HasBaseline()
}

// BaselineSnapshot returns the pinned Baseline Polar A snapshot if active.
func (p *AeroPolarPanel) BaselineSnapshot() (app.PolarSnapshot, bool) {
	if p == nil {
		return app.PolarSnapshot{}, false
	}
	return p.overlay.Snapshot()
}

// MergePolarSeriesForTest returns the plotted series list for chartKind with
// Baseline Polar A overlay applied when pinned.
func (p *AeroPolarPanel) MergePolarSeries(chartKind int) []plot.SeriesData {
	if p == nil || p.ctrl == nil {
		return nil
	}
	a, _ := p.ctrl.LiveAeroMassSnapshot()
	var live []plot.SeriesData
	switch chartKind {
	case 1:
		live = []plot.SeriesData{
			{Name: "Live B CD_total", X: a.CDTotal, Y: a.CL},
			{Name: "Live B CDi (Trefftz)", X: a.CDi, Y: a.CL},
		}
	case 2:
		live = []plot.SeriesData{
			{Name: "Live B VLM Cl(y)", X: a.SpanY, Y: a.SpanCl},
		}
	default:
		live = []plot.SeriesData{
			{Name: "Live B L2 VLM", X: a.AlphaDeg, Y: a.CL},
		}
	}
	return p.overlay.mergeSeries(chartKind, live)
}

// layoutSolverDiagnosticBanner renders a hairline Industrial CAD solver error or
// warning strip using theme tokens (StatusCritical for ERROR/FAULT, StatusCaution for WARN).
func layoutSolverDiagnosticBanner(gtx layout.Context, th *theme.Theme, isError bool, badge, msg string) layout.Dimensions {
	if strings.TrimSpace(msg) == "" {
		return layout.Dimensions{}
	}
	accent := th.Pal.StatusCaution
	if isError {
		accent = th.Pal.StatusCritical
	}
	if badge == "" {
		if isError {
			badge = "FAULT"
		} else {
			badge = "WARN"
		}
	}
	return layout.Background{}.Layout(gtx,
		func(gtx layout.Context) layout.Dimensions {
			sz := gtx.Constraints.Min
			if sz.X <= 0 || sz.Y <= 0 {
				return layout.Dimensions{Size: sz}
			}
			paint.FillShape(gtx.Ops, th.Pal.BgElevated, clip.Rect{Max: sz}.Op())
			barW := max(2, gtx.Dp(unit.Dp(2)))
			paint.FillShape(gtx.Ops, accent, clip.Rect{Max: image.Pt(barW, sz.Y)}.Op())
			paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, sz.Y-1), Max: sz}.Op())
			return layout.Dimensions{Size: sz}
		},
		func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.Y = 0
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						lbl := components.Label(th, badge)
						lbl.TextSize = unit.Sp(12)
						lbl.Font.Weight = font.SemiBold
						lbl.Color = accent
						lbl.MaxLines = 1
						return lbl.Layout(gtx, th)
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						lbl := components.Label(th, msg)
						lbl.TextSize = unit.Sp(12)
						lbl.Color = th.Pal.TextPrimary
						return lbl.Layout(gtx, th)
					}),
				)
			})
		},
	)
}
