package panels

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/unit"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Gongjang-core/pkg/plot"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/appbase"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/filedialog"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

// LoadReferencePolarCSV parses raw CSV bytes and attaches the external
// wind-tunnel/flight-test polar dataset to AeroPolarPanel for live overlay.
func (p *AeroPolarPanel) LoadReferencePolarCSV(name string, raw []byte) error {
	if p == nil {
		return errors.New("aero: nil AeroPolarPanel")
	}
	ds, err := refdata.ParsePolarCSV(name, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	p.overlay.setReferencePolar(p.ctrl, ds)
	return nil
}

// LoadReferencePolarFile loads a wind-tunnel/flight-test CSV polar from path.
func (p *AeroPolarPanel) LoadReferencePolarFile(path string) error {
	if p == nil {
		return errors.New("aero: nil AeroPolarPanel")
	}
	ds, err := refdata.LoadPolarCSVFile(path)
	if err != nil {
		return err
	}
	p.overlay.setReferencePolar(p.ctrl, ds)
	return nil
}

// SetReferencePolarVisible toggles visibility of the loaded CSV polar overlay.
func (p *AeroPolarPanel) SetReferencePolarVisible(visible bool) {
	if p == nil {
		return
	}
	p.overlay.setReferenceVisible(p.ctrl, visible)
}

// ClearReferencePolar removes any loaded wind-tunnel/flight-test CSV overlay.
func (p *AeroPolarPanel) ClearReferencePolar() {
	if p == nil {
		return
	}
	p.overlay.clearReferencePolar(p.ctrl)
}

// ReferencePolar returns the loaded external polar dataset and whether it is visible.
func (p *AeroPolarPanel) ReferencePolar() (*refdata.PolarDataset, bool) {
	if p == nil {
		return nil, false
	}
	return p.overlay.referencePolar()
}

// MergeCmAlphaWithRef appends the external CSV Cm(alpha) curve when loaded and visible.
func (p *AeroPolarPanel) MergeCmAlphaWithRef(live []plot.SeriesData) []plot.SeriesData {
	if p == nil {
		return live
	}
	return p.overlay.mergeReferenceSeries(4, live)
}

// MergeLDWithRef appends the external CSV L/D(alpha) curve when loaded and visible.
func (p *AeroPolarPanel) MergeLDWithRef(live []plot.SeriesData) []plot.SeriesData {
	if p == nil {
		return live
	}
	return p.overlay.mergeReferenceSeries(3, live)
}

func (o *polarOverlayState) setReferencePolar(ctrl *app.Controller, ds *refdata.PolarDataset) {
	o.mu.Lock()
	o.refPolar = ds
	o.refVisible = ds != nil && ds.Valid()
	o.mu.Unlock()
	if ctrl != nil {
		ctrl.MarkDirty(app.DirtyCharts)
	}
}

func (o *polarOverlayState) setReferenceVisible(ctrl *app.Controller, visible bool) {
	o.mu.Lock()
	if o.refPolar != nil && o.refPolar.Valid() {
		o.refVisible = visible
	} else {
		o.refVisible = false
	}
	o.mu.Unlock()
	if ctrl != nil {
		ctrl.MarkDirty(app.DirtyCharts)
	}
}

func (o *polarOverlayState) clearReferencePolar(ctrl *app.Controller) {
	o.mu.Lock()
	o.refPolar = nil
	o.refVisible = false
	o.mu.Unlock()
	if ctrl != nil {
		ctrl.MarkDirty(app.DirtyCharts)
	}
}

func (o *polarOverlayState) referencePolar() (*refdata.PolarDataset, bool) {
	o.mu.RLock()
	defer o.mu.RUnlock()
	if o.refPolar == nil || !o.refPolar.Valid() {
		return nil, false
	}
	return o.refPolar, o.refVisible
}

func (o *polarOverlayState) triggerImportRefCSV(ctrl *app.Controller) {
	go func() {
		path, err := pickOpenFile("Import Wind-Tunnel / Flight-Test Polar CSV", "CSV Polar Data", "*.csv")
		if err != nil {
			if errors.Is(err, filedialog.ErrCanceled) {
				return
			}
			if ctrl != nil {
				ctrl.PushToast(appbase.ToastError, fmt.Sprintf("CSV import failed: %v", err), 4*time.Second)
			}
			return
		}
		path = strings.TrimSpace(path)
		if path == "" {
			return
		}
		ds, err := refdata.LoadPolarCSVFile(path)
		if err != nil {
			if ctrl != nil {
				ctrl.PushToast(appbase.ToastError, fmt.Sprintf("Invalid polar CSV: %v", err), 4*time.Second)
			}
			return
		}
		o.setReferencePolar(ctrl, ds)
		if ctrl != nil {
			ctrl.LogConsole("AERO", "Loaded reference polar CSV %q (%d pts, hasCm=%v)", ds.Name, len(ds.AlphaDeg), ds.HasCm)
		}
	}()
}

func (o *polarOverlayState) layoutRefCSVControls(gtx layout.Context, th *theme.Theme, ctrl *app.Controller) []layout.FlexChild {
	ds, vis := o.referencePolar()
	hasRef := ds != nil
	children := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.ToolButton(gtx, th, &o.refImportClick, "Ref CSV...", hasRef, func() {
					o.triggerImportRefCSV(ctrl)
				})
			})
		}),
	}
	if hasRef {
		children = append(children,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					lbl := "Show CSV"
					if vis {
						lbl = "Hide CSV"
					}
					return components.ToolButton(gtx, th, &o.refToggleClick, lbl, vis, func() {
						o.setReferenceVisible(ctrl, !vis)
					})
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.ToolButton(gtx, th, &o.refClearClick, "Clear CSV", false, func() {
						o.clearReferencePolar(ctrl)
					})
				})
			}),
		)
	}
	return children
}

// mergeReferenceSeries appends the loaded external wind-tunnel/flight-test CSV
// curve onto polar (CL vs alpha, CD vs CL, L/D) and stability (Cm vs alpha) charts.
func (o *polarOverlayState) mergeReferenceSeries(chartKind int, live []plot.SeriesData) []plot.SeriesData {
	ds, vis := o.referencePolar()
	if !vis || ds == nil || !ds.Valid() {
		return live
	}
	out := make([]plot.SeriesData, 0, len(live)+1)
	out = append(out, live...)
	switch chartKind {
	case 0: // CL vs Alpha
		out = append(out, plot.SeriesData{
			Name:   "Ref: " + ds.Name + " CL(a)",
			X:      ds.AlphaDeg,
			Y:      ds.CL,
			Dashed: true,
		})
	case 1: // Drag Polar CD vs CL
		out = append(out, plot.SeriesData{
			Name:   "Ref: " + ds.Name + " CD(CL)",
			X:      ds.CD,
			Y:      ds.CL,
			Dashed: true,
		})
	case 3: // L/D vs Alpha
		if len(ds.LD) == len(ds.AlphaDeg) {
			out = append(out, plot.SeriesData{
				Name:   "Ref: " + ds.Name + " L/D(a)",
				X:      ds.AlphaDeg,
				Y:      ds.LD,
				Dashed: true,
			})
		}
	case 4: // Cm vs Alpha
		if ds.HasCm && len(ds.Cm) == len(ds.AlphaDeg) {
			out = append(out, plot.SeriesData{
				Name:   "Ref: " + ds.Name + " Cm(a)",
				X:      ds.AlphaDeg,
				Y:      ds.Cm,
				Dashed: true,
			})
		}
	}
	return out
}
