package panels

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"strings"
	"sync"
	"time"

	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/license"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

// LicenseModal renders a monochrome Industrial CAD modal displaying the active
// offline .nplic verification status and an explicit manual token refresh form.
// Zero background network traffic is ever initiated; RefreshFromAPI runs only
// when the user explicitly clicks "Refresh License".
type LicenseModal struct {
	open        bool
	closeClk    widget.Clickable
	backdropClk widget.Clickable
	cardClk     widget.Clickable
	refreshClk  widget.Clickable
	reloadClk   widget.Clickable

	tokenEd widget.Editor
	apiEd   widget.Editor

	mu         sync.Mutex
	refreshing bool
	feedback   string
	isErr      bool
}

// NewLicenseModal constructs a retained LicenseModal initialized with the
// default refresh API endpoint and single-line inputs.
func NewLicenseModal() *LicenseModal {
	m := &LicenseModal{}
	m.tokenEd.SingleLine = true
	m.apiEd.SingleLine = true
	m.apiEd.SetText(uiapp.DefaultLicenseRefreshAPI)
	return m
}

// IsOpen reports whether the License modal is currently visible.
func (m *LicenseModal) IsOpen() bool { return m != nil && m.open }

// Open displays the License modal.
func (m *LicenseModal) Open() {
	if m != nil {
		m.open = true
	}
}

// Close hides the License modal.
func (m *LicenseModal) Close() {
	if m != nil {
		m.open = false
	}
}

// Toggle flips the visibility of the License modal.
func (m *LicenseModal) Toggle() {
	if m != nil {
		m.open = !m.open
	}
}

// Layout renders the centered Industrial CAD License Settings modal.
func (m *LicenseModal) Layout(gtx layout.Context, th *theme.Theme, ctrl *uiapp.Controller) layout.Dimensions {
	if m == nil || !m.open || th == nil || ctrl == nil {
		return layout.Dimensions{}
	}

	scope := clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops)
	event.Op(gtx.Ops, m)
	scope.Pop()
	for {
		ev, ok := gtx.Event(key.Filter{Name: key.NameEscape})
		if !ok {
			break
		}
		if ke, ok := ev.(key.Event); ok && ke.State == key.Press {
			m.open = false
			return layout.Dimensions{}
		}
	}

	if m.closeClk.Clicked(gtx) || m.backdropClk.Clicked(gtx) {
		m.open = false
		return layout.Dimensions{}
	}
	for m.cardClk.Clicked(gtx) {
	}

	st := ctrl.LicenseStatus()
	flagPath := ctrl.LicenseFlagPath()

	scrim := th.Pal.BgCanvas
	scrim.A = 0x96

	return layout.Stack{}.Layout(gtx,
		layout.Expanded(func(gtx layout.Context) layout.Dimensions {
			paint.FillShape(gtx.Ops, scrim, clip.Rect{Max: gtx.Constraints.Max}.Op())
			return m.backdropClk.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Dimensions{Size: gtx.Constraints.Max}
			})
		}),
		layout.Expanded(func(gtx layout.Context) layout.Dimensions {
			maxW := gtx.Dp(unit.Dp(580))
			maxH := gtx.Dp(unit.Dp(460))
			if w := gtx.Constraints.Max.X - gtx.Dp(unit.Dp(48)); w > 280 && w < maxW {
				maxW = w
			}
			if h := gtx.Constraints.Max.Y - gtx.Dp(unit.Dp(64)); h > 260 && h < maxH {
				maxH = h
			}
			return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				mgtx := gtx
				mgtx.Constraints = layout.Exact(image.Pt(maxW, maxH))
				return m.cardClk.Layout(mgtx, func(gtx layout.Context) layout.Dimensions {
					rect := image.Rectangle{Max: image.Pt(maxW, maxH)}
					rr := clip.UniformRRect(rect, gtx.Dp(unit.Dp(2)))
					paint.FillShape(gtx.Ops, th.Pal.BgPanel, rr.Op(gtx.Ops))
					paint.FillShape(gtx.Ops, th.Pal.BorderStrong, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())

					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return m.layoutHeader(gtx, th)
						}),
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return m.layoutBody(gtx, th, ctrl, st, flagPath)
						}),
					)
				})
			})
		}),
	)
}

func (m *LicenseModal) layoutHeader(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	hdrH := gtx.Dp(unit.Dp(32))
	w := gtx.Constraints.Max.X
	paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect{Max: image.Pt(w, hdrH)}.Op())
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, hdrH-1), Max: image.Pt(w, hdrH)}.Op())

	hgtx := gtx
	hgtx.Constraints = layout.Exact(image.Pt(w, hdrH))
	return layout.Inset{Left: unit.Dp(12), Right: unit.Dp(8)}.Layout(hgtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(th.Mat, "OFFLINE LICENSE & ACTIVATION")
				lbl.Color = th.Pal.TextPrimary
				lbl.TextSize = unit.Sp(12)
				lbl.Font.Weight = font.Bold
				lbl.MaxLines = 1
				return components.CenteredLabel(gtx, hdrH, layout.W, lbl)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return m.closeClk.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						lbl := material.Body2(th.Mat, "Close [Esc]")
						lbl.Color = th.Pal.TextSecondary
						lbl.TextSize = unit.Sp(12)
						lbl.MaxLines = 1
						return components.CenteredLabel(gtx, hdrH, layout.Center, lbl)
					})
				})
			}),
		)
	})
}

func (m *LicenseModal) layoutBody(
	gtx layout.Context,
	th *theme.Theme,
	ctrl *uiapp.Controller,
	st license.Status,
	flagPath string,
) layout.Dimensions {
	modeLabel := "PUBLIC FREE EVALUATION MODE"
	if st.Valid && st.Unlocked {
		if st.PerpetualFallback {
			modeLabel = "LICENSED (PERPETUAL FALLBACK)"
		} else {
			modeLabel = "LICENSED"
		}
	}

	tierVal := "evaluation"
	licenseID := "none"
	expiryVal := "—"
	perpetualVal := "—"
	if st.Payload != nil {
		tierVal = fmt.Sprintf("%s (seats: %d, server: %v)", st.Payload.Tier, st.Payload.Seats, st.Payload.ServerEnabled)
		licenseID = st.Payload.LicenseID
		expiryVal = st.Payload.ValidUntil
		if st.Payload.PerpetualMaxBuildDate != nil && strings.TrimSpace(*st.Payload.PerpetualMaxBuildDate) != "" {
			perpetualVal = "builds <= " + *st.Payload.PerpetualMaxBuildDate
		}
	}
	sourceVal := st.Source
	if sourceVal == "" {
		if defPath, err := license.DefaultLicensePath(); err == nil {
			sourceVal = defPath + " (not found)"
		} else {
			sourceVal = "none"
		}
	}
	if flagPath != "" {
		sourceVal = flagPath + " (--license)"
	}

	watermarkVal := "NO (Clean Commercial Exports)"
	if st.RequiresWatermark() {
		watermarkVal = "YES (Evaluation Watermark Active)"
	}
	featuresVal := fmt.Sprintf("MCP=%v  Neural=%v  OEMCatalog=%v",
		st.Allows(license.FeatureMCP),
		st.Allows(license.FeatureNeural),
		st.Allows(license.FeatureOEMCatalog),
	)

	m.mu.Lock()
	refreshing := m.refreshing
	feedback := m.feedback
	isErr := m.isErr
	m.mu.Unlock()

	return layout.Inset{Top: unit.Dp(12), Bottom: unit.Dp(12), Left: unit.Dp(14), Right: unit.Dp(14)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return m.kvRow(gtx, th, "MODE", fmt.Sprintf("%s  [%s]", modeLabel, st.Code), true)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return m.kvRow(gtx, th, "TIER", tierVal, false)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return m.kvRow(gtx, th, "LICENSE ID", licenseID, false)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return m.kvRow(gtx, th, "VALID UNTIL", expiryVal, false)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return m.kvRow(gtx, th, "PERPETUAL", perpetualVal, false)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return m.kvRow(gtx, th, "SOURCE", sourceVal, false)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return m.kvRow(gtx, th, "WATERMARK", watermarkVal, false)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return m.kvRow(gtx, th, "FEATURES", featuresVal, false)
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Max: image.Pt(gtx.Constraints.Max.X, 1)}.Op())
				return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, 1)}
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(th.Mat, "MANUAL TOKEN REFRESH (ZERO BACKGROUND TRAFFIC)")
				lbl.TextSize = unit.Sp(12)
				lbl.Font.Weight = font.Bold
				lbl.Color = th.Pal.TextPrimary
				return lbl.Layout(gtx)
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return m.inputRow(gtx, th, "TOKEN", &m.tokenEd, "NP-PRO-...")
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return m.inputRow(gtx, th, "API URL", &m.apiEd, uiapp.DefaultLicenseRefreshAPI)
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				btnLabel := "Refresh License"
				if refreshing {
					btnLabel = "Refreshing..."
				}
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.ActionButton(gtx, th, &m.refreshClk, btnLabel, true, color.NRGBA{}, func() {
							m.triggerManualRefresh(ctrl)
						})
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.ActionButton(gtx, th, &m.reloadClk, "Re-Verify Disk", false, color.NRGBA{}, func() {
							reloaded := ctrl.ReloadLicenseFromDisk()
							m.mu.Lock()
							m.feedback = fmt.Sprintf("Disk check: %s (%s)", reloaded.Code, reloaded.Message)
							m.isErr = !reloaded.Valid
							m.mu.Unlock()
						})
					}),
				)
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				msg := feedback
				if msg == "" {
					msg = st.Message
				}
				if msg == "" {
					return layout.Dimensions{}
				}
				lbl := material.Body2(th.Mat, msg)
				lbl.TextSize = unit.Sp(12)
				lbl.Color = th.Pal.TextSecondary
				if isErr {
					lbl.Color = th.Pal.AccentPrimary
				}
				return lbl.Layout(gtx)
			}),
		)
	})
}

func (m *LicenseModal) triggerManualRefresh(ctrl *uiapp.Controller) {
	tok := strings.TrimSpace(m.tokenEd.Text())
	api := strings.TrimSpace(m.apiEd.Text())
	if tok == "" {
		m.mu.Lock()
		m.feedback = "Enter a Nullpunkt license refresh token (e.g. NP-PRO-...)."
		m.isErr = true
		m.mu.Unlock()
		return
	}
	m.mu.Lock()
	if m.refreshing {
		m.mu.Unlock()
		return
	}
	m.refreshing = true
	m.feedback = "Contacting license refresh endpoint..."
	m.isErr = false
	m.mu.Unlock()

	go func(apiURL, token string) {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		res, err := ctrl.RefreshLicenseManual(ctx, apiURL, token)
		m.mu.Lock()
		m.refreshing = false
		if err != nil {
			m.feedback = err.Error()
			m.isErr = true
		} else {
			m.feedback = fmt.Sprintf("Activated %s license -> %s (valid until %s)", res.Tier, res.DestPath, res.ValidUntil)
			m.isErr = false
		}
		m.mu.Unlock()
	}(api, tok)
}

func (m *LicenseModal) kvRow(gtx layout.Context, th *theme.Theme, label, value string, emphasize bool) layout.Dimensions {
	rowH := gtx.Dp(unit.Dp(20))
	rgtx := gtx
	rgtx.Constraints = layout.Exact(image.Pt(gtx.Constraints.Max.X, rowH))
	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(rgtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			lgtx := gtx
			lgtx.Constraints = layout.Exact(image.Pt(gtx.Dp(unit.Dp(96)), rowH))
			lbl := material.Body2(th.Mat, label)
			lbl.TextSize = unit.Sp(12)
			lbl.Font.Weight = font.SemiBold
			lbl.Color = th.Pal.TextMuted
			lbl.MaxLines = 1
			return components.CenteredLabel(lgtx, rowH, layout.W, lbl)
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			lbl := material.Body2(th.Mat, value)
			lbl.TextSize = unit.Sp(12)
			lbl.Color = th.Pal.TextPrimary
			if emphasize {
				lbl.Font.Weight = font.Bold
			}
			lbl.MaxLines = 1
			return components.CenteredLabel(gtx, rowH, layout.W, lbl)
		}),
	)
}

func (m *LicenseModal) inputRow(gtx layout.Context, th *theme.Theme, label string, ed *widget.Editor, hint string) layout.Dimensions {
	rowH := gtx.Dp(unit.Dp(26))
	rgtx := gtx
	rgtx.Constraints = layout.Exact(image.Pt(gtx.Constraints.Max.X, rowH))
	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(rgtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			lgtx := gtx
			lgtx.Constraints = layout.Exact(image.Pt(gtx.Dp(unit.Dp(64)), rowH))
			lbl := material.Body2(th.Mat, label)
			lbl.TextSize = unit.Sp(12)
			lbl.Font.Weight = font.SemiBold
			lbl.Color = th.Pal.TextMuted
			lbl.MaxLines = 1
			return components.CenteredLabel(lgtx, rowH, layout.W, lbl)
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			egtx := gtx
			egtx.Constraints = layout.Exact(image.Pt(gtx.Constraints.Max.X, rowH))
			rect := image.Rect(0, 0, egtx.Constraints.Max.X, rowH)
			paint.FillShape(egtx.Ops, th.Pal.BgCanvas, clip.Rect(rect).Op())
			paint.FillShape(egtx.Ops, th.Pal.BorderStrong, clip.Stroke{Path: clip.Rect(rect).Path(), Width: 1}.Op())
			return layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6), Top: unit.Dp(4), Bottom: unit.Dp(4)}.Layout(egtx, func(gtx layout.Context) layout.Dimensions {
				w := material.Editor(th.Mat, ed, hint)
				w.TextSize = unit.Sp(12)
				w.Color = th.Pal.TextPrimary
				w.HintColor = th.Pal.TextMuted
				return w.Layout(gtx)
			})
		}),
	)
}
