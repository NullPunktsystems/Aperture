package panels

import (
	"context"
	"errors"
	"fmt"
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/server"
	"github.com/NullPunktsystems/Aperture/pkg/storage"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"image"
	"image/color"
	"path/filepath"
	"strings"
)

func (s *StartScreen) triggerCreateProject(ctrl *app.Controller) {
	name := strings.TrimSpace(s.nameEd.Text())
	encrypt := s.encryptCheck.Value
	pass := s.passEd.Text()
	target := s.storageTarget
	srvURL := strings.TrimSpace(s.serverURLEd.Text())
	srvAuth := strings.TrimSpace(s.serverAuthEd.Text())

	// Wipe Gio password editors immediately so no plaintext remains in UI buffers.
	s.ClearPasswordEditors()

	s.busy.Store(true)
	s.mu.Lock()
	s.createErr = ""
	if encrypt {
		s.statusMsg = "Deriving PBKDF2-SHA512 key (600,000 rounds) and sealing vault..."
	} else {
		s.statusMsg = "Creating blank project..."
	}
	s.mu.Unlock()
	ctrl.MarkDirty(app.DirtyLayout)

	go func() {
		defer s.busy.Store(false)
		var err error
		if target == 0 {
			slug := app.SlugifyProjectName(name)
			path := filepath.Join(s.projectsDir, slug+".aperture")
			err = ctrl.CreateNewProjectLocal(name, "blank", path, encrypt, pass)
		} else {
			var client *server.Client
			client, err = s.newRemoteClient(context.Background(), srvURL, srvAuth)
			if err == nil {
				err = ctrl.CreateNewProjectRemote(context.Background(), client, name, "blank", encrypt, pass)
			}
		}

		s.mu.Lock()
		s.statusMsg = ""
		if err != nil {
			s.createErr = err.Error()
		} else {
			s.createErr = ""
		}
		s.mu.Unlock()
		s.RefreshProjects()
		ctrl.MarkDirty(app.DirtyLayout)
	}()
}

func (s *StartScreen) openOrPromptLocalPath(ctrl *app.Controller, path string) {
	locked, err := storage.IsEncryptedVaultFile(path)
	if err != nil {
		s.mu.Lock()
		s.unlockErr = fmt.Sprintf("Cannot read file: %v", err)
		s.mu.Unlock()
		s.activeSection.Store(StartSectionLocal)
		ctrl.MarkDirty(app.DirtyLayout)
		return
	}
	if locked {
		s.unlockPassEd.SetText("")
		s.mu.Lock()
		s.unlockTarget = &app.LocalProjectEntry{
			Name:      strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)),
			Path:      path,
			Encrypted: true,
		}
		s.remoteUnlockID = ""
		s.unlockErr = ""
		s.mu.Unlock()
		s.activeSection.Store(StartSectionLocal)
		ctrl.MarkDirty(app.DirtyLayout)
		return
	}

	s.busy.Store(true)
	go func() {
		defer s.busy.Store(false)
		err := ctrl.OpenLocalProject(path, "")
		s.mu.Lock()
		if err != nil {
			s.unlockErr = err.Error()
			s.activeSection.Store(StartSectionLocal)
		} else {
			s.unlockTarget = nil
			s.unlockErr = ""
		}
		s.mu.Unlock()
		ctrl.MarkDirty(app.DirtyLayout)
	}()
}

func (s *StartScreen) triggerUnlockVault(ctrl *app.Controller) {
	s.mu.Lock()
	var targetPath, remoteID string
	if s.unlockTarget != nil {
		targetPath = s.unlockTarget.Path
	}
	remoteID = s.remoteUnlockID
	s.unlockErr = ""
	s.mu.Unlock()

	if targetPath == "" && remoteID == "" {
		return
	}

	pass := s.unlockPassEd.Text()
	s.unlockPassEd.SetText("")

	if strings.TrimSpace(pass) == "" {
		s.mu.Lock()
		s.unlockErr = "Enter the vault passphrase."
		s.mu.Unlock()
		return
	}

	srvURL := strings.TrimSpace(s.serverURLEd.Text())
	srvAuth := strings.TrimSpace(s.serverAuthEd.Text())

	s.busy.Store(true)
	ctrl.MarkDirty(app.DirtyLayout)

	go func() {
		defer s.busy.Store(false)
		var err error
		if remoteID != "" {
			var client *server.Client
			client, err = s.newRemoteClient(context.Background(), srvURL, srvAuth)
			if err == nil {
				err = ctrl.OpenRemoteVault(context.Background(), client, remoteID, pass)
			}
		} else {
			err = ctrl.OpenLocalProject(targetPath, pass)
		}
		s.mu.Lock()
		if err != nil {
			if errors.Is(err, storage.ErrVaultAuthFailed) {
				s.unlockErr = "Incorrect password or tampered file"
			} else {
				s.unlockErr = err.Error()
			}
		} else {
			s.unlockTarget = nil
			s.remoteUnlockID = ""
			s.unlockErr = ""
		}
		s.mu.Unlock()
		ctrl.MarkDirty(app.DirtyLayout)
	}()
}

// ============================================================================
// Industrial Workstation Primitives (Hairline 1px borders, 0-2dp sharp corners)
// ============================================================================

func drawVHairline(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	sz := image.Pt(1, gtx.Constraints.Max.Y)
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Max: sz}.Op())
	return layout.Dimensions{Size: sz}
}

func drawHHairline(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	sz := image.Pt(gtx.Constraints.Max.X, 1)
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Max: sz}.Op())
	return layout.Dimensions{Size: sz}
}

func layoutTableRow(
	gtx layout.Context,
	th *theme.Theme,
	heightDp int,
	rowIdx int,
	weights []float32,
	selected, hovered bool,
	renderCell func(gtx layout.Context, cIdx, cw int) layout.Dimensions,
) layout.Dimensions {
	rowH := gtx.Dp(unit.Dp(heightDp))
	totalW := gtx.Constraints.Max.X
	colWidths := computeColWidths(totalW, weights)

	bg := th.Pal.BgPanel
	if rowIdx%2 == 1 {
		bg = th.Pal.BgRowAlt
	}
	if selected {
		bg = th.Pal.BgSelection
	} else if hovered {
		bg = th.Pal.BgHover
	}

	paint.FillShape(gtx.Ops, bg, clip.Rect{Max: image.Pt(totalW, rowH)}.Op())
	if selected {
		paint.FillShape(gtx.Ops, th.Pal.AccentPrimary, clip.Rect{Max: image.Pt(2, rowH)}.Op())
	}

	x := 0
	for cIdx, cw := range colWidths {
		if cIdx > 0 && x < totalW {
			paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{
				Min: image.Pt(x, 0),
				Max: image.Pt(x+1, rowH),
			}.Op())
		}
		if cw > 0 {
			off := op.Offset(image.Pt(x, 0)).Push(gtx.Ops)
			cClip := clip.Rect{Max: image.Pt(cw, rowH)}.Push(gtx.Ops)
			cgtx := gtx
			cgtx.Constraints = layout.Exact(image.Pt(cw, rowH))
			layout.Inset{Left: unit.Dp(8), Right: unit.Dp(6)}.Layout(cgtx, func(gtx layout.Context) layout.Dimensions {
				return layout.W.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Min = image.Point{}
					return renderCell(gtx, cIdx, cw)
				})
			})
			cClip.Pop()
			off.Pop()
		}
		x += cw
	}

	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{
		Min: image.Pt(0, rowH-1),
		Max: image.Pt(totalW, rowH),
	}.Op())
	return layout.Dimensions{Size: image.Pt(totalW, rowH)}
}

func propSectionHeader(gtx layout.Context, th *theme.Theme, title string) layout.Dimensions {
	h := gtx.Dp(unit.Dp(30))
	w := gtx.Constraints.Max.X
	paint.FillShape(gtx.Ops, th.Pal.BgCategory, clip.Rect{Max: image.Pt(w, h)}.Op())
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Max: image.Pt(w, 1)}.Op())
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, h-1), Max: image.Pt(w, h)}.Op())

	rgtx := gtx
	rgtx.Constraints = layout.Exact(image.Pt(w, h))
	layout.Inset{Left: unit.Dp(10), Right: unit.Dp(8)}.Layout(rgtx, func(gtx layout.Context) layout.Dimensions {
		return layout.W.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min = image.Point{}
			lbl := material.Body2(th.Mat, title)
			lbl.TextSize = unit.Sp(12)
			lbl.Font.Weight = font.SemiBold
			lbl.MaxLines = 1
			lbl.Color = th.Pal.TextPrimary
			return lbl.Layout(gtx)
		})
	})
	return layout.Dimensions{Size: image.Pt(w, h)}
}

func propGridRow(
	gtx layout.Context,
	th *theme.Theme,
	heightDp int,
	label string,
	even bool,
	valueWidget func(layout.Context) layout.Dimensions,
) layout.Dimensions {
	h := gtx.Dp(unit.Dp(heightDp))
	w := gtx.Constraints.Max.X
	bg := th.Pal.BgPanel
	if even {
		bg = th.Pal.BgRowAlt
	}
	paint.FillShape(gtx.Ops, bg, clip.Rect{Max: image.Pt(w, h)}.Op())

	labelW := min(gtx.Dp(unit.Dp(110)), int(float32(w)*0.34))
	valW := max(0, w-labelW-1)

	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{
		Min: image.Pt(labelW, 0),
		Max: image.Pt(labelW+1, h),
	}.Op())
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{
		Min: image.Pt(0, h-1),
		Max: image.Pt(w, h),
	}.Op())

	leftClip := clip.Rect{Max: image.Pt(labelW, h)}.Push(gtx.Ops)
	lgtx := gtx
	lgtx.Constraints = layout.Exact(image.Pt(labelW, h))
	layout.Inset{Left: unit.Dp(10), Right: unit.Dp(6)}.Layout(lgtx, func(gtx layout.Context) layout.Dimensions {
		return layout.W.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min = image.Point{}
			lbl := material.Body2(th.Mat, label)
			lbl.TextSize = unit.Sp(13)
			lbl.MaxLines = 1
			lbl.Color = th.Pal.TextSecondary
			return lbl.Layout(gtx)
		})
	})
	leftClip.Pop()

	if valW > 0 {
		off := op.Offset(image.Pt(labelW+1, 0)).Push(gtx.Ops)
		rightClip := clip.Rect{Max: image.Pt(valW, h)}.Push(gtx.Ops)
		vgtx := gtx
		vgtx.Constraints = layout.Exact(image.Pt(valW, h))
		valueWidget(vgtx)
		rightClip.Pop()
		off.Pop()
	}
	return layout.Dimensions{Size: image.Pt(w, h)}
}

func industrialInput(gtx layout.Context, th *theme.Theme, ed *widget.Editor, hint string, heightDp int) layout.Dimensions {
	h := gtx.Dp(unit.Dp(heightDp))
	w := gtx.Constraints.Max.X
	bg := th.Pal.BgCanvas
	border := th.Pal.BorderSubtle
	if gtx.Focused(ed) {
		border = th.Pal.AccentPrimary
	}
	rad := gtx.Dp(unit.Dp(2))

	rect := image.Rect(0, 0, w, h)
	rr := clip.UniformRRect(rect, rad)
	paint.FillShape(gtx.Ops, bg, rr.Op(gtx.Ops))
	paint.FillShape(gtx.Ops, border, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())

	egtx := gtx
	egtx.Constraints = layout.Exact(rect.Max)
	cStack := clip.Rect(rect).Push(gtx.Ops)
	layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10)}.Layout(egtx, func(gtx layout.Context) layout.Dimensions {
		return layout.W.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.Y = 0
			e := material.Editor(th.Mat, ed, hint)
			e.TextSize = unit.Sp(13)
			e.Color = th.Pal.TextPrimary
			e.HintColor = th.Pal.TextMuted
			return e.Layout(gtx)
		})
	})
	cStack.Pop()
	return layout.Dimensions{Size: rect.Max}
}

func industrialButton(
	gtx layout.Context,
	th *theme.Theme,
	clk *widget.Clickable,
	label string,
	primary, disabled bool,
	heightDp int,
) layout.Dimensions {
	h := gtx.Dp(unit.Dp(heightDp))
	rad := gtx.Dp(unit.Dp(2))
	textSp := unit.Sp(13)
	if heightDp >= 36 {
		textSp = unit.Sp(13.5)
	}
	return clk.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		bg := th.Pal.BgElevated
		fg := th.Pal.TextPrimary
		border := th.Pal.BorderStrong
		if primary {
			bg = th.Pal.AccentPrimary
			fg = color.NRGBA{R: 255, G: 255, B: 255, A: 255}
			border = th.Pal.AccentPrimary
		} else if clk.Hovered() && !disabled {
			bg = th.Pal.BgHover
		}
		if disabled {
			bg = th.Pal.BgPanel
			fg = th.Pal.TextMuted
			border = th.Pal.BorderSubtle
		}

		macro := op.Record(gtx.Ops)
		igtx := gtx
		igtx.Constraints.Min.Y = h
		igtx.Constraints.Max.Y = h
		dims := layout.Inset{Left: unit.Dp(12), Right: unit.Dp(12)}.Layout(igtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(th.Mat, label)
				lbl.TextSize = textSp
				lbl.Font.Weight = font.SemiBold
				lbl.MaxLines = 1
				lbl.Color = fg
				return lbl.Layout(gtx)
			})
		})
		call := macro.Stop()

		w := max(dims.Size.X, gtx.Constraints.Min.X)
		rect := image.Rect(0, 0, w, h)
		rr := clip.UniformRRect(rect, rad)
		paint.FillShape(gtx.Ops, bg, rr.Op(gtx.Ops))
		paint.FillShape(gtx.Ops, border, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())
		call.Add(gtx.Ops)
		return layout.Dimensions{Size: rect.Max}
	})
}

func industrialSegment(
	gtx layout.Context,
	th *theme.Theme,
	labels []string,
	activeIdx int,
	clicks []widget.Clickable,
	onSelect func(int),
) layout.Dimensions {
	if len(labels) < 2 || len(clicks) < 2 {
		return layout.Dimensions{}
	}
	h := gtx.Constraints.Max.Y
	if h <= 0 {
		h = gtx.Dp(unit.Dp(34))
	}
	w := gtx.Constraints.Max.X
	rect := image.Rect(0, 0, w, h)
	paint.FillShape(gtx.Ops, th.Pal.BgCanvas, clip.Rect(rect).Op())

	halfW := w / 2
	rightW := max(0, w-halfW)

	drawOpt := func(gtx layout.Context, idx, cw int, txt string, clk *widget.Clickable) layout.Dimensions {
		for clk.Clicked(gtx) {
			if onSelect != nil {
				onSelect(idx)
			}
		}
		ogtx := gtx
		ogtx.Constraints = layout.Exact(image.Pt(cw, h))
		return clk.Layout(ogtx, func(gtx layout.Context) layout.Dimensions {
			crect := image.Rect(0, 0, cw, h)
			if idx == activeIdx {
				paint.FillShape(gtx.Ops, th.Pal.BgSelection, clip.Rect(crect).Op())
				paint.FillShape(gtx.Ops, th.Pal.AccentPrimary, clip.Rect{Min: image.Pt(0, h-2), Max: image.Pt(cw, h)}.Op())
			} else if clk.Hovered() {
				paint.FillShape(gtx.Ops, th.Pal.BgHover, clip.Rect(crect).Op())
			}
			if idx > 0 {
				paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Max: image.Pt(1, h)}.Op())
			}
			cStack := clip.Rect(crect).Push(gtx.Ops)
			tgtx := gtx
			tgtx.Constraints = layout.Exact(crect.Max)
			layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6)}.Layout(tgtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Min = image.Point{}
					lbl := material.Body2(th.Mat, txt)
					lbl.TextSize = unit.Sp(12.5)
					lbl.MaxLines = 1
					if idx == activeIdx {
						lbl.Font.Weight = font.SemiBold
						lbl.Color = th.Pal.TextPrimary
					} else {
						lbl.Color = th.Pal.TextSecondary
					}
					return lbl.Layout(gtx)
				})
			})
			cStack.Pop()
			return layout.Dimensions{Size: crect.Max}
		})
	}

	// Draw exact equal-width halves so both fill and text stay dead-center.
	drawOpt(gtx, 0, halfW, labels[0], &clicks[0])
	if rightW > 0 {
		off := op.Offset(image.Pt(halfW, 0)).Push(gtx.Ops)
		drawOpt(gtx, 1, rightW, labels[1], &clicks[1])
		off.Pop()
	}
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Stroke{Path: clip.Rect(rect).Path(), Width: 1}.Op())
	return layout.Dimensions{Size: rect.Max}
}

func industrialBadge(gtx layout.Context, th *theme.Theme, text string, tone components.Tone) layout.Dimensions {
	return components.Badge(gtx, th, text, tone)
}

func computeColWidths(totalW int, weights []float32) []int {
	var sum float32
	for _, wt := range weights {
		sum += wt
	}
	if sum <= 0 {
		sum = 1
	}
	out := make([]int, len(weights))
	used := 0
	for i, wt := range weights {
		if i == len(weights)-1 {
			out[i] = max(0, totalW-used)
		} else {
			cw := int(float32(totalW) * (wt / sum))
			out[i] = cw
			used += cw
		}
	}
	return out
}

func layoutTableHeader(gtx layout.Context, th *theme.Theme, headers []string, weights []float32) layout.Dimensions {
	hdrH := gtx.Dp(unit.Dp(34))
	totalW := gtx.Constraints.Max.X
	colWidths := computeColWidths(totalW, weights)

	paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect{Max: image.Pt(totalW, hdrH)}.Op())
	x := 0
	for i, cw := range colWidths {
		if i > 0 && x < totalW {
			paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{
				Min: image.Pt(x, 0),
				Max: image.Pt(x+1, hdrH),
			}.Op())
		}
		if cw > 0 {
			off := op.Offset(image.Pt(x, 0)).Push(gtx.Ops)
			cClip := clip.Rect{Max: image.Pt(cw, hdrH)}.Push(gtx.Ops)
			cgtx := gtx
			cgtx.Constraints = layout.Exact(image.Pt(cw, hdrH))
			layout.Inset{Left: unit.Dp(10), Right: unit.Dp(6)}.Layout(cgtx, func(gtx layout.Context) layout.Dimensions {
				return layout.W.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Min = image.Point{}
					lbl := material.Body2(th.Mat, headers[i])
					lbl.TextSize = unit.Sp(12)
					lbl.Font.Weight = font.SemiBold
					lbl.MaxLines = 1
					lbl.Color = th.Pal.TextSecondary
					return lbl.Layout(gtx)
				})
			})
			cClip.Pop()
			off.Pop()
		}
		x += cw
	}
	paint.FillShape(gtx.Ops, th.Pal.BorderStrong, clip.Rect{
		Min: image.Pt(0, hdrH-1),
		Max: image.Pt(totalW, hdrH),
	}.Op())
	return layout.Dimensions{Size: image.Pt(totalW, hdrH)}
}

func layoutTableEmptyRow(gtx layout.Context, th *theme.Theme, msg string) layout.Dimensions {
	w := gtx.Constraints.Max.X
	macro := op.Record(gtx.Ops)
	dims := layout.Inset{Left: unit.Dp(14), Right: unit.Dp(14), Top: unit.Dp(14), Bottom: unit.Dp(14)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		lbl := material.Body2(th.Mat, msg)
		lbl.TextSize = unit.Sp(13)
		lbl.Color = th.Pal.TextSecondary
		return lbl.Layout(gtx)
	})
	call := macro.Stop()
	paint.FillShape(gtx.Ops, th.Pal.BgPanel, clip.Rect{Max: image.Pt(w, dims.Size.Y)}.Op())
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{
		Min: image.Pt(0, dims.Size.Y-1),
		Max: image.Pt(w, dims.Size.Y),
	}.Op())
	call.Add(gtx.Ops)
	return layout.Dimensions{Size: image.Pt(w, max(dims.Size.Y, gtx.Constraints.Min.Y))}
}

func layoutStrengthBar(gtx layout.Context, th *theme.Theme, score int, label string, tone components.Tone) layout.Dimensions {
	_, fg := components.ToneColors(th, tone)
	barH := gtx.Dp(unit.Dp(6))
	return layout.W.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.Y = 0
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				var segs []layout.FlexChild
				for i := 1; i <= 4; i++ {
					segIdx := i
					rightPad := unit.Dp(4)
					if segIdx == 4 {
						rightPad = 0
					}
					segs = append(segs, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Right: rightPad}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							col := th.Pal.BorderSubtle
							if segIdx <= score {
								col = fg
							}
							w := max(gtx.Constraints.Max.X, 1)
							paint.FillShape(gtx.Ops, col, clip.Rect{Max: image.Pt(w, barH)}.Op())
							return layout.Dimensions{Size: image.Pt(w, barH)}
						})
					}))
				}
				return layout.Flex{Axis: layout.Horizontal}.Layout(gtx, segs...)
			}),
			layout.Rigid(layout.Spacer{Width: unit.Dp(10)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(th.Mat, label)
				lbl.TextSize = unit.Sp(12)
				lbl.Font.Weight = font.SemiBold
				lbl.MaxLines = 1
				lbl.Color = fg
				return lbl.Layout(gtx)
			}),
		)
	})
}

func statusBanner(gtx layout.Context, th *theme.Theme, text string, tone components.Tone) layout.Dimensions {
	bg, borderCol, accent, fg := components.IndustrialToneStyle(th, tone)
	rad := gtx.Dp(unit.Dp(2))
	macro := op.Record(gtx.Ops)
	dims := layout.Inset{Left: unit.Dp(12), Right: unit.Dp(10), Top: unit.Dp(8), Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		lbl := material.Body2(th.Mat, text)
		lbl.TextSize = unit.Sp(12.5)
		lbl.Font.Weight = font.Medium
		lbl.Color = fg
		return lbl.Layout(gtx)
	})
	call := macro.Stop()

	rect := image.Rect(0, 0, max(dims.Size.X, gtx.Constraints.Max.X), dims.Size.Y)
	rr := clip.UniformRRect(rect, rad)
	paint.FillShape(gtx.Ops, bg, rr.Op(gtx.Ops))
	if accent.A > 0 && rect.Dy() > 2 {
		barW := max(3, gtx.Dp(unit.Dp(3)))
		paint.FillShape(gtx.Ops, accent, clip.Rect{Min: image.Pt(1, 1), Max: image.Pt(1+barW, rect.Max.Y-1)}.Op())
	}
	paint.FillShape(gtx.Ops, borderCol, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())
	call.Add(gtx.Ops)
	return layout.Dimensions{Size: rect.Max}
}

// ShortenPath left-truncates p to at most maxRunes runes while preserving the trailing
// filename/extension and UTF-8 validity.
func ShortenPath(p string, maxRunes int) string {
	runes := []rune(p)
	if len(runes) <= maxRunes || maxRunes < 4 {
		return p
	}
	return "…" + string(runes[len(runes)-(maxRunes-1):])
}

func shortDirLeaf(dir string, maxRunes int) string {
	base := filepath.Base(filepath.Clean(dir))
	if base == "" || base == "." || base == string(filepath.Separator) {
		return ShortenPath(dir, maxRunes)
	}
	return ShortenPath("…/"+base, maxRunes)
}

func formatBytes(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MiB", float64(n)/float64(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KiB", float64(n)/float64(1<<10))
	default:
		return fmt.Sprintf("%d B", n)
	}
}
