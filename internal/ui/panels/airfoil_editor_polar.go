package panels

import (
	"fmt"
	"image/color"
	"math"
	"strings"

	"github.com/NullPunktsystems/santokki/font"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l1"
	"github.com/NullPunktsystems/Aperture/pkg/aero/strip"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

// ImportXFOILPolarText parses XFOIL or XFLR5 .polar text (single or multi-Re)
// and merges it into the panel's imported polar set.
func (p *AirfoilEditorPanel) ImportXFOILPolarText(name, content string) error {
	parsed, err := l1.ParseXFOILPolarSet(strings.NewReader(content))
	if err != nil {
		p.mu.Lock()
		p.polarErr = err.Error()
		p.mu.Unlock()
		return err
	}
	if parsed.AirfoilName == "" && name != "" {
		parsed.AirfoilName = name
	}
	p.mu.Lock()
	if p.importedPolar == nil {
		p.importedPolar = parsed
	} else {
		p.importedPolar.Merge(parsed)
	}
	minRe, maxRe := p.importedPolar.ReRange()
	minA, maxA := p.importedPolar.AlphaRangeDeg()
	p.polarStatus = fmt.Sprintf("%s | %d Re curve(s) [%.0fk..%.0fk] | AoA [%.1f..%.1f deg]",
		polarDisplayName(p.importedPolar.AirfoilName), p.importedPolar.Len(), minRe/1e3, maxRe/1e3, minA, maxA)
	p.polarErr = ""
	setSnap := p.importedPolar
	cb := p.OnPolarImported
	p.mu.Unlock()

	if cb != nil {
		cb(setSnap)
	}
	return nil
}

// ImportXFOILPolarFile loads an XFOIL or XFLR5 .polar file from disk into the panel.
func (p *AirfoilEditorPanel) ImportXFOILPolarFile(path string) error {
	parsed, err := l1.LoadXFOILPolarFile(path)
	if err != nil {
		p.mu.Lock()
		p.polarErr = err.Error()
		p.mu.Unlock()
		return err
	}
	p.mu.Lock()
	if p.importedPolar == nil {
		p.importedPolar = parsed
	} else {
		p.importedPolar.Merge(parsed)
	}
	minRe, maxRe := p.importedPolar.ReRange()
	minA, maxA := p.importedPolar.AlphaRangeDeg()
	p.polarStatus = fmt.Sprintf("%s | %d Re curve(s) [%.0fk..%.0fk] | AoA [%.1f..%.1f deg]",
		polarDisplayName(p.importedPolar.AirfoilName), p.importedPolar.Len(), minRe/1e3, maxRe/1e3, minA, maxA)
	p.polarErr = ""
	setSnap := p.importedPolar
	cb := p.OnPolarImported
	p.mu.Unlock()

	if cb != nil {
		cb(setSnap)
	}
	return nil
}

// ImportedPolarSet returns the currently imported multi-Re XFOIL/XFLR5 polar set.
func (p *AirfoilEditorPanel) ImportedPolarSet() *l1.MultiRePolarSet {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.importedPolar
}

// ImportedSectionPolar converts the imported multi-Re polar set into a strip.SectionPolar
// consumable directly by the 3D viscous strip solver.
func (p *AirfoilEditorPanel) ImportedSectionPolar() (*strip.SectionPolar, error) {
	p.mu.Lock()
	set := p.importedPolar
	p.mu.Unlock()
	return strip.NewMultiReSectionPolar(set)
}

// ClearImportedPolars removes all imported XFOIL/XFLR5 polars from the editor.
func (p *AirfoilEditorPanel) ClearImportedPolars() {
	p.mu.Lock()
	p.importedPolar = nil
	p.polarStatus = ""
	p.polarErr = ""
	p.mu.Unlock()
}

func polarDisplayName(name string) string {
	if strings.TrimSpace(name) == "" {
		return "Imported Polar"
	}
	return name
}

func (p *AirfoilEditorPanel) layoutImportedPolarCard(gtx layout.Context, th *theme.Theme, params AirfoilCSTParams, fb *AirfoilPolarFeedback) layout.Dimensions {
	p.mu.Lock()
	set := p.importedPolar
	status := p.polarStatus
	errMsg := p.polarErr
	reqDoc := p.OnRequestPolarDoc
	p.mu.Unlock()

	return components.TonalCard(gtx, th, layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10), Top: unit.Dp(8), Bottom: unit.Dp(10)}, func(gtx layout.Context) layout.Dimensions {
		children := []layout.FlexChild{
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.PropCategoryHeader(gtx, th, nil, "XFOIL / XFLR5 Multi-Re Polar Import", true, nil)
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Spacing: layout.SpaceBetween}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return components.ActionButton(gtx, th, &p.btnImportPolar, "Import .polar", false, color.NRGBA{}, func() {
							if reqDoc != nil {
								reqDoc(func(path string) {
									if path != "" {
										_ = p.ImportXFOILPolarFile(path)
									}
								})
							}
						})
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return components.ActionButton(gtx, th, &p.btnClearPolar, "Clear Polar", false, color.NRGBA{}, func() {
							p.ClearImportedPolars()
						})
					}),
				)
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
		}

		if errMsg != "" {
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				lbl := panelLabel(th, "Import Error: "+errMsg)
				lbl.TextSize = unit.Sp(12)
				lbl.Color = th.Pal.StatusCritical
				return lbl.Layout(gtx)
			}))
		} else if status != "" {
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				lbl := panelLabel(th, status)
				lbl.Font.Typeface = "monospace"
				lbl.TextSize = unit.Sp(12)
				lbl.Color = th.Pal.TextPrimary
				return lbl.Layout(gtx)
			}))
		} else {
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				lbl := panelLabel(th, "No external .polar imported. Load Type 1 (fixed Re) or Type 2 (fixed lift) XFOIL/XFLR5 polars for overlay and 3D strip coupling.")
				lbl.TextSize = unit.Sp(12)
				lbl.Color = th.Pal.TextMuted
				return lbl.Layout(gtx)
			}))
		}

		if set != nil && set.Len() > 0 {
			re := params.Re
			if re <= 1e4 {
				re = 2.0e6
			}
			children = append(children,
				layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layoutPolarOverlayTable(gtx, th, set, re, fb)
				}),
			)
		}

		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
	})
}

func layoutPolarOverlayTable(gtx layout.Context, th *theme.Theme, set *l1.MultiRePolarSet, re float64, fb *AirfoilPolarFeedback) layout.Dimensions {
	l1ByAlpha := make(map[int]AirfoilPolarPoint)
	if fb != nil {
		for _, pt := range fb.Points {
			l1ByAlpha[int(math.Round(pt.AlphaDeg))] = pt
		}
	}
	var b strings.Builder
	b.WriteString(fmt.Sprintf("%-5s  %7s  %7s  %7s  %7s", "AoA", "XF Cl", "XF Cd", "L1 Cl", "L1 Cd"))
	sampleAlphas := [7]float64{-2, 0, 2, 4, 6, 8, 10}
	for i := 0; i < len(sampleAlphas); i++ {
		aDeg := sampleAlphas[i]
		smp := set.Eval(aDeg*math.Pi/180.0, re)
		l1ClStr, l1CdStr := "   --  ", "   --  "
		if pt, ok := l1ByAlpha[int(math.Round(aDeg))]; ok {
			l1ClStr = fmt.Sprintf("%+7.3f", pt.Cl)
			l1CdStr = fmt.Sprintf("%7.4f", pt.Cd)
		}
		b.WriteByte('\n')
		b.WriteString(fmt.Sprintf("%+5.1f  %+7.3f  %7.4f  %s  %s", aDeg, smp.Cl, smp.Cd, l1ClStr, l1CdStr))
	}
	lbl := panelLabel(th, b.String())
	lbl.Font.Typeface = "monospace"
	lbl.Font.Weight = font.Medium
	lbl.TextSize = unit.Sp(12)
	lbl.Color = th.Pal.TextPrimary
	return lbl.Layout(gtx)
}
