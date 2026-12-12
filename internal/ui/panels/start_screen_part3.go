package panels

import (
	"context"
	"errors"
	"fmt"
	"gioui.org/f32"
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
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/gpuvk"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"github.com/NullPunktsystems/Gongjang-core/pkg/units"
	"image"
	"image/color"
	"path/filepath"
	"strings"
)

func (s *StartScreen) layoutDockedUnlockPanel(gtx layout.Context, th *theme.Theme, title, pathReadout, errMsg string) layout.Dimensions {
	w := gtx.Constraints.Max.X
	showLbl := "Show"
	if s.showUnlockPassword {
		showLbl = "Hide"
	}
	unlockLbl := "Unlock & Open"
	if s.busy.Load() {
		unlockLbl = "Deriving Key..."
	}

	macro := op.Record(gtx.Ops)
	dims := layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			sz := image.Pt(w, 1)
			paint.FillShape(gtx.Ops, th.Pal.BorderStrong, clip.Rect{Max: sz}.Op())
			return layout.Dimensions{Size: sz}
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.DockHeader(gtx, th, "Unlock Vault: "+title, func(gtx layout.Context) layout.Dimensions {
				return industrialBadge(gtx, th, "AES-256-GCM", components.ToneAccent)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(12), Right: unit.Dp(12), Top: unit.Dp(10), Bottom: unit.Dp(12)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				rows := []layout.FlexChild{
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						lbl := material.Body2(th.Mat, "File: "+pathReadout)
						lbl.TextSize = unit.Sp(12)
						lbl.MaxLines = 1
						lbl.Color = th.Pal.TextSecondary
						return lbl.Layout(gtx)
					}),
					layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								return industrialInput(gtx, th, &s.unlockPassEd, "Enter vault passphrase...", 34)
							}),
							layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return industrialButton(gtx, th, &s.showUnlockPassBtn, showLbl, false, false, 34)
							}),
							layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return industrialButton(gtx, th, &s.unlockBtn, unlockLbl, true, s.busy.Load(), 34)
							}),
							layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return industrialButton(gtx, th, &s.cancelUnlockBtn, "Cancel", false, s.busy.Load(), 34)
							}),
						)
					}),
				}
				if errMsg != "" {
					rows = append(rows,
						layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return statusBanner(gtx, th, errMsg, components.ToneCritical)
						}),
					)
				}
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
			})
		}),
	)
	call := macro.Stop()
	paint.FillShape(gtx.Ops, th.Pal.BgPanel, clip.Rect{Max: image.Pt(w, dims.Size.Y)}.Op())
	call.Add(gtx.Ops)
	return layout.Dimensions{Size: image.Pt(w, dims.Size.Y)}
}

func (s *StartScreen) layoutNewProjectInspector(gtx layout.Context, th *theme.Theme, ctrl *app.Controller) layout.Dimensions {
	paint.FillShape(gtx.Ops, th.Pal.BgPanel, clip.Rect{Max: gtx.Constraints.Max}.Op())

	encryptOn, pass, validationErr, canCreate, createErr, statusMsg := s.processCreateFormState(gtx, ctrl)

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.DockHeader(gtx, th, "New Project", func(gtx layout.Context) layout.Dimensions {
				return industrialBadge(gtx, th, "BLANK", components.ToneNeutral)
			})
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return s.inspectorList.Layout(gtx, 1, func(gtx layout.Context, _ int) layout.Dimensions {
				return s.layoutInspectorRows(gtx, th, ctrl, encryptOn, canCreate, pass, validationErr, createErr, statusMsg)
			})
		}),
	)
}

func (s *StartScreen) layoutNewProjectInspectorInline(gtx layout.Context, th *theme.Theme, ctrl *app.Controller) layout.Dimensions {
	encryptOn, pass, validationErr, canCreate, createErr, statusMsg := s.processCreateFormState(gtx, ctrl)
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.DockHeader(gtx, th, "New Project", func(gtx layout.Context) layout.Dimensions {
				return industrialBadge(gtx, th, "BLANK", components.ToneNeutral)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return s.layoutInspectorRows(gtx, th, ctrl, encryptOn, canCreate, pass, validationErr, createErr, statusMsg)
		}),
	)
}

func (s *StartScreen) processCreateFormState(
	gtx layout.Context,
	ctrl *app.Controller,
) (encryptOn bool, pass, validationErr string, canCreate bool, createErr, statusMsg string) {
	for s.showPassBtn.Clicked(gtx) {
		s.showPassword = !s.showPassword
		if s.showPassword {
			s.passEd.Mask = 0
			s.confirmEd.Mask = 0
		} else {
			s.passEd.Mask = '•'
			s.confirmEd.Mask = '•'
		}
	}

	encryptOn = s.encryptCheck.Value
	pass = s.passEd.Text()
	confirm := s.confirmEd.Text()
	canCreate = !s.busy.Load()
	if encryptOn {
		switch {
		case strings.TrimSpace(pass) == "":
			validationErr = "Enter a passphrase to lock this project vault."
			canCreate = false
		case pass != confirm:
			validationErr = "Passphrases do not match."
			canCreate = false
		}
	}

	submitted := false
	for s.createBtn.Clicked(gtx) {
		submitted = true
	}
	for {
		ev, ok := s.confirmEd.Update(gtx)
		if !ok {
			break
		}
		if _, ok := ev.(widget.SubmitEvent); ok {
			submitted = true
		}
	}
	for {
		ev, ok := s.nameEd.Update(gtx)
		if !ok {
			break
		}
		if _, ok := ev.(widget.SubmitEvent); ok && !encryptOn {
			submitted = true
		}
	}
	if submitted && canCreate {
		s.triggerCreateProject(ctrl)
	}

	s.mu.Lock()
	createErr = s.createErr
	statusMsg = s.statusMsg
	s.mu.Unlock()
	return encryptOn, pass, validationErr, canCreate, createErr, statusMsg
}

func (s *StartScreen) layoutInspectorRows(
	gtx layout.Context,
	th *theme.Theme,
	ctrl *app.Controller,
	encryptOn, canCreate bool,
	pass, validationErr, createErr, statusMsg string,
) layout.Dimensions {
	unitIdx := 0
	if th.Units == units.SystemImperial {
		unitIdx = 1
	}

	outputReadout := filepath.Join(s.projectsDir, app.SlugifyProjectName(s.nameEd.Text())+".aperture")
	if s.storageTarget == 1 {
		outputReadout = strings.TrimSpace(s.serverURLEd.Text())
		if outputReadout == "" {
			outputReadout = "http://127.0.0.1:8443"
		}
	}

	children := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return propSectionHeader(gtx, th, "PROJECT DEFINITION")
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return propGridRow(gtx, th, 44, "Name", false, func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(5), Bottom: unit.Dp(5)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return industrialInput(gtx, th, &s.nameEd, "yf-29-block1", 34)
				})
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return propGridRow(gtx, th, 44, "Target", true, func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(5), Bottom: unit.Dp(5)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return industrialSegment(gtx, th, []string{"Local .aperture", "Remote Server"}, s.storageTarget, s.targetClicks[:], func(idx int) {
						s.storageTarget = idx
					})
				})
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return propGridRow(gtx, th, 36, "Output", false, func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(10), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.W.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						gtx.Constraints.Min = image.Point{}
						lbl := material.Body2(th.Mat, ShortenPath(outputReadout, 32))
						lbl.TextSize = unit.Sp(12)
						lbl.MaxLines = 1
						lbl.Color = th.Pal.TextSecondary
						return lbl.Layout(gtx)
					})
				})
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return propGridRow(gtx, th, 44, "Units", true, func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(5), Bottom: unit.Dp(5)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return industrialSegment(gtx, th, []string{"SI (m, kg, N)", "Imperial (ft, lb)"}, unitIdx, s.unitClicks[:], func(idx int) {
						if idx == 0 {
							th.Units = units.SystemSI
						} else {
							th.Units = units.SystemImperial
						}
						ctrl.MarkDirty(app.DirtyTheme)
					})
				})
			})
		}),
	}

	if s.storageTarget == 1 {
		children = append(children,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return propSectionHeader(gtx, th, "REMOTE ENDPOINT")
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return propGridRow(gtx, th, 44, "Server URL", false, func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(5), Bottom: unit.Dp(5)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return industrialInput(gtx, th, &s.serverURLEd, "http://127.0.0.1:8443", 34)
					})
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return propGridRow(gtx, th, 44, "Auth", true, func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(5), Bottom: unit.Dp(5)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return industrialInput(gtx, th, &s.serverAuthEd, "Token or user:pass", 34)
					})
				})
			}),
		)
	}

	children = append(children,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return propSectionHeader(gtx, th, "SECURITY & VAULT")
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return propGridRow(gtx, th, 40, "Encryption", false, func(gtx layout.Context) layout.Dimensions {
				return s.encryptCheck.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					boxPx := gtx.Dp(unit.Dp(16))
					return layout.Inset{Left: unit.Dp(10), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.W.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							gtx.Constraints.Min = image.Point{}
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									rect := image.Rect(0, 0, boxPx, boxPx)
									if s.encryptCheck.Value {
										paint.FillShape(gtx.Ops, th.Pal.TextSecondary, clip.Rect(rect).Op())
										var p clip.Path
										p.Begin(gtx.Ops)
										p.MoveTo(f32.Pt(float32(boxPx)*0.20, float32(boxPx)*0.52))
										p.LineTo(f32.Pt(float32(boxPx)*0.43, float32(boxPx)*0.75))
										p.LineTo(f32.Pt(float32(boxPx)*0.82, float32(boxPx)*0.26))
										paint.FillShape(
											gtx.Ops,
											color.NRGBA{R: 255, G: 255, B: 255, A: 255},
											clip.Stroke{Path: p.End(), Width: 2.0}.Op(),
										)
									} else {
										paint.FillShape(gtx.Ops, th.Pal.BgCanvas, clip.Rect(rect).Op())
										paint.FillShape(gtx.Ops, th.Pal.BorderStrong, clip.Stroke{Path: clip.Rect(rect).Path(), Width: 1}.Op())
									}
									return layout.Dimensions{Size: rect.Max}
								}),
								layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									lbl := material.Body2(th.Mat, "Zero-Knowledge AES-256-GCM")
									lbl.TextSize = unit.Sp(13)
									lbl.MaxLines = 1
									if s.encryptCheck.Value {
										lbl.Font.Weight = font.SemiBold
										lbl.Color = th.Pal.TextPrimary
									} else {
										lbl.Color = th.Pal.TextSecondary
									}
									return lbl.Layout(gtx)
								}),
							)
						})
					})
				})
			})
		}),
	)

	if s.encryptCheck.Value {
		score, strengthLbl, strengthTone := PasswordStrength(pass)
		showLabel := "Show"
		if s.showPassword {
			showLabel = "Hide"
		}
		children = append(children,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return propGridRow(gtx, th, 44, "Passphrase", true, func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(5), Bottom: unit.Dp(5)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								return industrialInput(gtx, th, &s.passEd, "Vault passphrase", 34)
							}),
							layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return industrialButton(gtx, th, &s.showPassBtn, showLabel, false, false, 34)
							}),
						)
					})
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return propGridRow(gtx, th, 44, "Confirm", false, func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(5), Bottom: unit.Dp(5)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return industrialInput(gtx, th, &s.confirmEd, "Confirm passphrase", 34)
					})
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return propGridRow(gtx, th, 34, "Strength", true, func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layoutStrengthBar(gtx, th, score, strengthLbl, strengthTone)
					})
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				w := gtx.Constraints.Max.X
				macro := op.Record(gtx.Ops)
				dims := layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10), Top: unit.Dp(8), Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					lbl := material.Body2(th.Mat, "PBKDF2-SHA512 600k · HKDF · bucket-padded · RAM-locked")
					lbl.TextSize = unit.Sp(12)
					lbl.Color = th.Pal.TextSecondary
					return lbl.Layout(gtx)
				})
				call := macro.Stop()
				paint.FillShape(gtx.Ops, th.Pal.BgPanel, clip.Rect{Max: image.Pt(w, dims.Size.Y)}.Op())
				paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, dims.Size.Y-1), Max: image.Pt(w, dims.Size.Y)}.Op())
				call.Add(gtx.Ops)
				return layout.Dimensions{Size: image.Pt(w, dims.Size.Y)}
			}),
		)
		if validationErr != "" {
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return statusBanner(gtx, th, validationErr, components.ToneCritical)
				})
			}))
		}
	}

	if createErr != "" {
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return statusBanner(gtx, th, createErr, components.ToneCritical)
			})
		}))
	} else if statusMsg != "" {
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return statusBanner(gtx, th, statusMsg, components.ToneAccent)
			})
		}))
	}

	// Keep the primary create CTA directly attached beneath the form rows.
	children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return s.layoutInspectorActionBlock(gtx, th, encryptOn, canCreate)
	}))

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

func (s *StartScreen) layoutInspectorActionBlock(gtx layout.Context, th *theme.Theme, encryptOn, canCreate bool) layout.Dimensions {
	w := gtx.Constraints.Max.X
	btnLabel := "Create Blank Project"
	if s.busy.Load() {
		btnLabel = "Sealing Vault..."
	} else if encryptOn {
		btnLabel = "Create Encrypted Vault"
	}

	macro := op.Record(gtx.Ops)
	dims := layout.Inset{Left: unit.Dp(12), Right: unit.Dp(12), Top: unit.Dp(14), Bottom: unit.Dp(14)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		bgtx := gtx
		bgtx.Constraints.Min.X = gtx.Constraints.Max.X
		return industrialButton(bgtx, th, &s.createBtn, btnLabel, true, !canCreate, 38)
	})
	call := macro.Stop()
	paint.FillShape(gtx.Ops, th.Pal.BgPanel, clip.Rect{Max: image.Pt(w, dims.Size.Y)}.Op())
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, dims.Size.Y-1), Max: image.Pt(w, dims.Size.Y)}.Op())
	call.Add(gtx.Ops)
	return layout.Dimensions{Size: image.Pt(w, dims.Size.Y)}
}

func (s *StartScreen) layoutStatusBar(gtx layout.Context, th *theme.Theme, ctrl *app.Controller) layout.Dimensions {
	barH := gtx.Dp(unit.Dp(28))
	totalW := gtx.Constraints.Max.X
	paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect{Max: image.Pt(totalW, barH)}.Op())
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Max: image.Pt(totalW, 1)}.Op())

	sgtx := gtx
	sgtx.Constraints = layout.Exact(image.Pt(totalW, barH))

	ramLabel := "RAM Guard: Unprotected"
	ramCol := th.Pal.StatusCaution
	if s.ramGuardActive {
		ramLabel = "RAM Guard: PR_SET_DUMPABLE=0"
		ramCol = th.Pal.TextSecondary
	}

	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(sgtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.StatusCell(gtx, th, "Aperture Project Manager", th.Pal.AccentPrimary)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.StatusCell(gtx, th, "Vault: APTVLT01 (AES-256-GCM)", color.NRGBA{})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.StatusCell(gtx, th, ramLabel, ramCol)
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, 0)}
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.StatusCell(gtx, th, "Units: "+th.Units.String(), color.NRGBA{})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			vkReady := false
			if ctrl != nil && ctrl.RenderBackendLabel != "" {
				vkReady = strings.HasPrefix(ctrl.RenderBackendLabel, "Vulkan:")
			} else {
				vkReady = gpuvk.Available()
			}
			vkLabel := "CPU Renderer"
			vkCol := th.Pal.TextSecondary
			if vkReady {
				vkLabel = "Vulkan Ready"
				vkCol = th.Pal.AccentPrimary
			}
			return components.StatusCell(gtx, th, vkLabel, vkCol)
		}),
	)
}

// LayoutLockModal renders the in-IDE modal dialog for File -> Lock / Change Password.
func (s *StartScreen) LayoutLockModal(gtx layout.Context, th *theme.Theme, ctrl *app.Controller) layout.Dimensions {
	if !ctrl.IsLockModalOpen() {
		return layout.Dimensions{}
	}
	for s.modalBackdropBtn.Clicked(gtx) {
		s.ClearPasswordEditors()
		ctrl.SetLockModalOpen(false)
	}
	for s.modalCancelBtn.Clicked(gtx) {
		s.ClearPasswordEditors()
		ctrl.SetLockModalOpen(false)
	}
	for s.showModalPassBtn.Clicked(gtx) {
		s.showModalPassword = !s.showModalPassword
		if s.showModalPassword {
			s.modalPassEd.Mask = 0
			s.modalConfirmEd.Mask = 0
		} else {
			s.modalPassEd.Mask = '•'
			s.modalConfirmEd.Mask = '•'
		}
	}

	pass := s.modalPassEd.Text()
	confirm := s.modalConfirmEd.Text()
	canApply := !s.busy.Load() && strings.TrimSpace(pass) != "" && pass == confirm
	submit := false
	for s.modalApplyBtn.Clicked(gtx) {
		submit = true
	}
	for {
		ev, ok := s.modalConfirmEd.Update(gtx)
		if !ok {
			break
		}
		if _, ok := ev.(widget.SubmitEvent); ok {
			submit = true
		}
	}
	if submit && canApply {
		pw := pass
		s.ClearPasswordEditors()
		s.busy.Store(true)
		s.mu.Lock()
		s.modalErr = ""
		s.mu.Unlock()
		go func() {
			defer s.busy.Store(false)
			err := ctrl.SetOrChangeVaultPassword(context.Background(), pw)
			s.mu.Lock()
			if err != nil {
				s.modalErr = err.Error()
			}
			s.mu.Unlock()
			ctrl.MarkDirty(app.DirtyLayout)
		}()
	}

	s.mu.Lock()
	modalErr := s.modalErr
	s.mu.Unlock()

	return layout.Stack{Alignment: layout.Center}.Layout(gtx,
		layout.Expanded(func(gtx layout.Context) layout.Dimensions {
			return s.modalBackdropBtn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				paint.FillShape(gtx.Ops, color.NRGBA{R: 0, G: 0, B: 0, A: 145}, clip.Rect{Max: gtx.Constraints.Max}.Op())
				return layout.Dimensions{Size: gtx.Constraints.Max}
			})
		}),
		layout.Stacked(func(gtx layout.Context) layout.Dimensions {
			modalW := min(gtx.Dp(unit.Dp(460)), gtx.Constraints.Max.X-gtx.Dp(unit.Dp(32)))
			mgtx := gtx
			mgtx.Constraints.Min.X = modalW
			mgtx.Constraints.Max.X = modalW

			title := "Lock & Encrypt Active Project"
			if ctrl.IsProjectEncrypted() {
				title = "Change Project Vault Passphrase"
			}
			showLbl := "Show"
			if s.showModalPassword {
				showLbl = "Hide"
			}
			score, strengthLbl, strengthTone := PasswordStrength(pass)
			applyLbl := "Apply & Save Vault"
			if s.busy.Load() {
				applyLbl = "Sealing Vault..."
			}

			macro := op.Record(mgtx.Ops)
			dims := layout.Flex{Axis: layout.Vertical}.Layout(mgtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return components.DockHeader(gtx, th, title, func(gtx layout.Context) layout.Dimensions {
						return industrialBadge(gtx, th, "AES-256-GCM", components.ToneAccent)
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Left: unit.Dp(16), Right: unit.Dp(16), Top: unit.Dp(14), Bottom: unit.Dp(16)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						children := []layout.FlexChild{
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
									layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
										return industrialInput(gtx, th, &s.modalPassEd, "New vault passphrase", 34)
									}),
									layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return industrialButton(gtx, th, &s.showModalPassBtn, showLbl, false, false, 34)
									}),
								)
							}),
							layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return industrialInput(gtx, th, &s.modalConfirmEd, "Confirm new passphrase", 34)
							}),
							layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return layoutStrengthBar(gtx, th, score, strengthLbl, strengthTone)
							}),
							layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								lbl := material.Body2(th.Mat, "Re-seals with fresh 32-byte salt + 12-byte nonce (AES-256-GCM, PBKDF2-SHA512 600k).")
								lbl.TextSize = unit.Sp(12)
								lbl.Color = th.Pal.TextSecondary
								return lbl.Layout(gtx)
							}),
						}
						if modalErr != "" {
							children = append(children,
								layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return statusBanner(gtx, th, modalErr, components.ToneCritical)
								}),
							)
						}
						children = append(children,
							layout.Rigid(layout.Spacer{Height: unit.Dp(14)}.Layout),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return industrialButton(gtx, th, &s.modalApplyBtn, applyLbl, true, !canApply, 34)
									}),
									layout.Rigid(layout.Spacer{Width: unit.Dp(10)}.Layout),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return industrialButton(gtx, th, &s.modalCancelBtn, "Cancel", false, s.busy.Load(), 34)
									}),
								)
							}),
						)
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
					})
				}),
			)
			call := macro.Stop()
			box := image.Rect(0, 0, modalW, dims.Size.Y)
			paint.FillShape(mgtx.Ops, th.Pal.BgPanel, clip.Rect(box).Op())
			paint.FillShape(mgtx.Ops, th.Pal.BorderStrong, clip.Stroke{Path: clip.Rect(box).Path(), Width: 1}.Op())
			call.Add(mgtx.Ops)
			return layout.Dimensions{Size: box.Max}
		}),
	)
}

func (s *StartScreen) newRemoteClient(ctx context.Context, srvURL, srvAuth string) (*server.Client, error) {
	if srvURL == "" {
		return nil, errors.New("enter a remote server URL")
	}
	client := server.NewClient(srvURL)
	if strings.Contains(srvAuth, ":") {
		parts := strings.SplitN(srvAuth, ":", 2)
		if _, err := client.Login(ctx, parts[0], parts[1]); err != nil {
			return nil, err
		}
	} else if srvAuth != "" {
		client.SetToken(srvAuth)
	}
	return client, nil
}

func (s *StartScreen) triggerConnectRemote(ctrl *app.Controller) {
	srvURL := strings.TrimSpace(s.serverURLEd.Text())
	srvAuth := strings.TrimSpace(s.serverAuthEd.Text())

	s.busy.Store(true)
	s.mu.Lock()
	s.remoteErr = ""
	s.remoteStatus = "Connecting..."
	s.mu.Unlock()
	ctrl.MarkDirty(app.DirtyLayout)

	go func() {
		defer s.busy.Store(false)
		ctx := context.Background()
		client, err := s.newRemoteClient(ctx, srvURL, srvAuth)
		var vaults []server.BlindVaultSummary
		var projs []server.ProjectSummary
		var projErr error
		if err == nil {
			vaults, err = client.ListEncryptedVaults(ctx)
		}
		if err == nil {
			projs, projErr = client.ListProjects(ctx)
		}

		s.mu.Lock()
		if err != nil {
			s.remoteErr = err.Error()
			s.remoteStatus = "Connection failed"
			s.remoteConnected = false
		} else if projErr != nil {
			s.remoteVaults = vaults
			s.remoteProjects = nil
			s.remoteErr = fmt.Sprintf("Listed %d vaults, but listing team projects failed: %v", len(vaults), projErr)
			s.remoteConnected = true
			s.remoteStatus = fmt.Sprintf("%d vaults · projects error", len(vaults))
		} else {
			s.remoteVaults = vaults
			s.remoteProjects = projs
			s.remoteErr = ""
			s.remoteConnected = true
			s.remoteStatus = fmt.Sprintf("%d vaults · %d projects", len(vaults), len(projs))
		}
		s.mu.Unlock()
		ctrl.MarkDirty(app.DirtyLayout)
	}()
}

func (s *StartScreen) triggerOpenRemoteProject(ctrl *app.Controller, projectID string) {
	srvURL := strings.TrimSpace(s.serverURLEd.Text())
	srvAuth := strings.TrimSpace(s.serverAuthEd.Text())

	s.busy.Store(true)
	ctrl.MarkDirty(app.DirtyLayout)

	go func() {
		defer s.busy.Store(false)
		ctx := context.Background()
		client, err := s.newRemoteClient(ctx, srvURL, srvAuth)
		if err == nil {
			var snap *server.ProjectSnapshot
			snap, err = client.GetSnapshot(ctx, projectID)
			if err == nil {
				if snap == nil || snap.Model == nil {
					err = fmt.Errorf("remote project %q returned an empty snapshot", projectID)
				} else {
					bundle := &storage.ProjectBundle{
						Schema: storage.SchemaProjectBundle,
						Manifest: storage.ProjectManifest{
							Name: snap.Name,
						},
						Aircraft: snap.Model,
					}
					err = ctrl.ApplyProjectBundle(bundle, "", "", 0, false, nil)
				}
			}
		}
		s.mu.Lock()
		if err != nil {
			s.remoteErr = err.Error()
		} else {
			s.remoteErr = ""
		}
		s.mu.Unlock()
		ctrl.MarkDirty(app.DirtyLayout)
	}()
}
