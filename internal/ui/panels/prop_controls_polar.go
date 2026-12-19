package panels

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/santokki/widget"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/prop"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/appbase"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/filedialog"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

// PropPolarImportState holds retained widget & async import state for loading
// measured APC .dat or UIUC wind-tunnel propeller tables onto a PropulsionSpec.
type PropPolarImportState struct {
	mu        sync.Mutex
	importing bool
	lastErr   string
	importClk widget.Clickable
	clearClk  widget.Clickable
}

// LoadPropPolarBytes parses an APC .dat or UIUC propeller polar table and binds
// it to the selected propulsion unit key (updating diameter/pitch when parsed).
func (p *PropPolarImportState) LoadPropPolarBytes(ctrl *app.Controller, unitIdx int, spec model.PropulsionSpec, filename string, data []byte) (*prop.MeasuredPropTable, error) {
	tbl, err := prop.ParsePropPolarAuto(filename, data)
	if err != nil {
		p.mu.Lock()
		p.lastErr = err.Error()
		p.mu.Unlock()
		return nil, err
	}
	key := propTableKey(spec)
	prop.RegisterMeasuredProp(key, tbl)
	p.mu.Lock()
	p.lastErr = ""
	p.mu.Unlock()
	if ctrl != nil {
		if tbl.DiameterM > 0 || tbl.PitchM > 0 {
			UpdatePropulsionUnit(ctrl, unitIdx, func(ps *model.PropulsionSpec) {
				if tbl.DiameterM > 0 {
					ps.PropDiamM = tbl.DiameterM
				}
				if tbl.PitchM > 0 {
					ps.PropPitchM = tbl.PitchM
				}
			})
		}
		ctrl.MarkDirty(app.DirtyCharts)
	}
	return tbl, nil
}

// ImportPropPolarAsync opens the native file dialog off the UI thread to load
// an APC .dat or UIUC wind-tunnel propeller file for the selected unit.
func (p *PropPolarImportState) ImportPropPolarAsync(ctrl *app.Controller, unitIdx int, spec model.PropulsionSpec) {
	p.mu.Lock()
	if p.importing {
		p.mu.Unlock()
		return
	}
	p.importing = true
	p.mu.Unlock()

	go func() {
		defer func() {
			p.mu.Lock()
			p.importing = false
			p.mu.Unlock()
			if ctrl != nil {
				ctrl.MarkDirty(app.DirtyLayout)
			}
		}()
		path, err := pickOpenFile("Import APC .dat / UIUC Prop Polar", "Propeller Polars (*.dat *.txt)", "*.dat;*.txt")
		if err != nil {
			if errors.Is(err, filedialog.ErrCanceled) {
				return
			}
			if ctrl != nil {
				ctrl.PushToast(appbase.ToastError, fmt.Sprintf("Prop polar import failed: %v", err), 4*time.Second)
			}
			return
		}
		clean := filepath.Clean(strings.TrimSpace(path))
		if clean == "" {
			return
		}
		raw, err := os.ReadFile(clean)
		if err != nil {
			if ctrl != nil {
				ctrl.PushToast(appbase.ToastError, fmt.Sprintf("Read prop polar: %v", err), 4*time.Second)
			}
			return
		}
		tbl, err := p.LoadPropPolarBytes(ctrl, unitIdx, spec, filepath.Base(clean), raw)
		if err != nil {
			if ctrl != nil {
				ctrl.PushToast(appbase.ToastError, fmt.Sprintf("Invalid prop polar: %v", err), 4*time.Second)
			}
			return
		}
		if ctrl != nil {
			ctrl.PushToast(appbase.ToastSuccess, fmt.Sprintf("Loaded %s (%d RPM curves)", tbl.Name, len(tbl.Curves)), 3*time.Second)
		}
	}()
}

// LayoutRows renders measured propeller polar import controls and status rows for
// electric/piston/turboprop units inside PropulsionListState.
func (p *PropPolarImportState) LayoutRows(th *theme.Theme, ctrl *app.Controller, unitIdx int, spec model.PropulsionSpec) []layout.Widget {
	pt := strings.ToLower(strings.TrimSpace(spec.Type))
	if pt != "electric" && pt != "piston_prop" && pt != "turboprop" {
		return nil
	}
	key := propTableKey(spec)
	tbl := prop.LookupMeasuredProp(key)

	p.mu.Lock()
	importing := p.importing
	lastErr := p.lastErr
	p.mu.Unlock()

	statusText := "BEMT Analytical (no table loaded)"
	if tbl != nil {
		minRPM, maxRPM := tbl.RPMRange()
		minJ, maxJ := tbl.JRange()
		statusText = fmt.Sprintf("%s [%s] | %d curves (%.0f-%.0f RPM) | J %.2f..%.2f",
			tbl.Name, strings.ToUpper(tbl.Format), len(tbl.Curves), minRPM, maxRPM, minJ, maxJ)
	}

	rows := []layout.Widget{
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, "Measured Propeller Polar (APC .dat / UIUC)", true, nil)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Active Model", statusText, false)
		},
		func(gtx layout.Context) layout.Dimensions {
			lbl := "Import APC/UIUC..."
			if importing {
				lbl = "Importing..."
			}
			children := []layout.FlexChild{
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, &p.importClk, lbl, false, func() {
							if !importing {
								p.ImportPropPolarAsync(ctrl, unitIdx, spec)
							}
						})
					})
				}),
			}
			if tbl != nil {
				children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return components.ToolButton(gtx, th, &p.clearClk, "Revert to BEMT", false, func() {
						prop.UnregisterMeasuredProp(key)
						if ctrl != nil {
							ctrl.MarkDirty(app.DirtyCharts)
						}
					})
				}))
			}
			return flatToolbar(gtx, th, 26, children...)
		},
	}
	if lastErr != "" {
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Import Error", lastErr, true)
		})
	}
	return rows
}

func propTableKey(spec model.PropulsionSpec) string {
	if strings.TrimSpace(spec.ID) != "" {
		return strings.TrimSpace(spec.ID)
	}
	if strings.TrimSpace(spec.Name) != "" {
		return strings.TrimSpace(spec.Name)
	}
	return "primary_prop"
}
