package panels

import (
	"fmt"
	"gioui.org/font"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/manifest"
	"github.com/NullPunktsystems/Aperture/pkg/server"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"image"
	"image/color"
	"strings"
)

func (s *StartScreen) layoutEnvStatusRow(gtx layout.Context, th *theme.Theme, label, val string, col color.NRGBA, even bool) layout.Dimensions {
	h := gtx.Dp(unit.Dp(30))
	w := gtx.Constraints.Max.X
	bg := th.Pal.BgPanel
	if even {
		bg = th.Pal.BgRowAlt
	}
	paint.FillShape(gtx.Ops, bg, clip.Rect{Max: image.Pt(w, h)}.Op())
	labelW := int(float32(w) * 0.46)
	valW := max(0, w-labelW-1)
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(labelW, 0), Max: image.Pt(labelW+1, h)}.Op())
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, h-1), Max: image.Pt(w, h)}.Op())

	lgtx := gtx
	lgtx.Constraints = layout.Exact(image.Pt(labelW, h))
	layout.Inset{Left: unit.Dp(10), Right: unit.Dp(6)}.Layout(lgtx, func(gtx layout.Context) layout.Dimensions {
		return layout.W.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min = image.Point{}
			lbl := material.Body2(th.Mat, label)
			lbl.TextSize = unit.Sp(12)
			lbl.MaxLines = 1
			lbl.Color = th.Pal.TextSecondary
			return lbl.Layout(gtx)
		})
	})

	if valW > 0 {
		off := op.Offset(image.Pt(labelW+1, 0)).Push(gtx.Ops)
		vgtx := gtx
		vgtx.Constraints = layout.Exact(image.Pt(valW, h))
		layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(vgtx, func(gtx layout.Context) layout.Dimensions {
			return layout.W.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min = image.Point{}
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.StatusDot(gtx, col, unit.Dp(7))
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						lbl := material.Body2(th.Mat, val)
						lbl.TextSize = unit.Sp(12)
						lbl.Font.Weight = font.SemiBold
						lbl.MaxLines = 1
						lbl.Color = col
						return lbl.Layout(gtx)
					}),
				)
			})
		})
		off.Pop()
	}
	return layout.Dimensions{Size: image.Pt(w, h)}
}

func (s *StartScreen) layoutCenterExplorer(gtx layout.Context, th *theme.Theme, ctrl *app.Controller) layout.Dimensions {
	paint.FillShape(gtx.Ops, th.Pal.BgCanvas, clip.Rect{Max: gtx.Constraints.Max}.Op())

	switch int(s.activeSection.Load()) {
	case StartSectionRemote:
		return s.layoutRemoteExplorer(gtx, th, ctrl)
	case StartSectionQuickTest:
		return s.layoutQuickTestExplorer(gtx, th, ctrl)
	default:
		return s.layoutLocalExplorer(gtx, th, ctrl)
	}
}

func (s *StartScreen) layoutLocalExplorer(gtx layout.Context, th *theme.Theme, ctrl *app.Controller) layout.Dimensions {
	s.drainUnlockEvents(gtx, ctrl)

	filter := strings.ToLower(strings.TrimSpace(s.filterEd.Text()))

	s.mu.Lock()
	allEntries := append([]app.LocalProjectEntry(nil), s.localProjects...)
	var unlockTarget *app.LocalProjectEntry
	if s.unlockTarget != nil {
		cp := *s.unlockTarget
		unlockTarget = &cp
	}
	unlockErr := s.unlockErr
	s.mu.Unlock()

	filtered := make([]app.LocalProjectEntry, 0, len(allEntries))
	for _, ent := range allEntries {
		if filter == "" ||
			strings.Contains(strings.ToLower(ent.Name), filter) ||
			strings.Contains(strings.ToLower(ent.Path), filter) {
			filtered = append(filtered, ent)
		}
	}

	headers := []string{"NAME", "SECURITY", "SIZE", "MODIFIED", "PATH"}
	weights := []float32{0.24, 0.12, 0.11, 0.17, 0.36}

	children := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return s.layoutQuickStartGuide(gtx, th)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.DockHeader(gtx, th, "Local Projects", func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(th.Mat, ShortenPath(s.projectsDir, 44))
				lbl.TextSize = unit.Sp(12)
				lbl.MaxLines = 1
				lbl.Color = th.Pal.TextSecondary
				return lbl.Layout(gtx)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layoutTableHeader(gtx, th, headers, weights)
		}),
	}

	if len(filtered) == 0 {
		children = append(children, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return s.layoutLocalEmptyState(gtx, th, filter)
		}))
	} else {
		children = append(children, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return s.projectList.Layout(gtx, len(filtered), func(gtx layout.Context, idx int) layout.Dimensions {
				ent := filtered[idx]
				selected := unlockTarget != nil && unlockTarget.Path == ent.Path
				return s.layoutLocalProjectRow(gtx, th, ctrl, idx, ent, weights, selected)
			})
		}))
	}

	if unlockTarget != nil {
		children = append(children,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return s.layoutDockedUnlockPanel(gtx, th, unlockTarget.Name, unlockTarget.Path, unlockErr)
			}),
		)
	} else if unlockErr != "" {
		children = append(children,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(6), Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return statusBanner(gtx, th, unlockErr, components.ToneCritical)
				})
			}),
		)
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

func (s *StartScreen) layoutQuickStartGuide(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	w := gtx.Constraints.Max.X
	steps := [3]struct {
		num   string
		title string
	}{
		{"1", "Pick a template or blank canvas"},
		{"2", "Shape & pack systems in 3D"},
		{"3", "Simulate, verify & export drawings"},
	}

	macro := op.Record(gtx.Ops)
	dims := layout.Inset{Top: unit.Dp(8), Bottom: unit.Dp(8), Left: unit.Dp(12), Right: unit.Dp(12)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return layoutQuickStepCell(gtx, th, steps[0].num, steps[0].title)
			}),
			layout.Rigid(layout.Spacer{Width: unit.Dp(10)}.Layout),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return layoutQuickStepCell(gtx, th, steps[1].num, steps[1].title)
			}),
			layout.Rigid(layout.Spacer{Width: unit.Dp(10)}.Layout),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return layoutQuickStepCell(gtx, th, steps[2].num, steps[2].title)
			}),
		)
	})
	call := macro.Stop()

	h := dims.Size.Y
	paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect{Max: image.Pt(w, h)}.Op())
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, h-1), Max: image.Pt(w, h)}.Op())
	call.Add(gtx.Ops)
	return layout.Dimensions{Size: image.Pt(w, h)}
}

func layoutQuickStepCell(gtx layout.Context, th *theme.Theme, num, text string) layout.Dimensions {
	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			sz := gtx.Dp(unit.Dp(18))
			rect := image.Rect(0, 0, sz, sz)
			rr := clip.UniformRRect(rect, gtx.Dp(unit.Dp(1)))
			paint.FillShape(gtx.Ops, th.Pal.BgElevated, rr.Op(gtx.Ops))
			paint.FillShape(gtx.Ops, th.Pal.BorderStrong, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())
			cgtx := gtx
			cgtx.Constraints = layout.Exact(image.Pt(sz, sz))
			return layout.Center.Layout(cgtx, func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(th.Mat, num)
				lbl.TextSize = unit.Sp(12)
				lbl.Font.Weight = font.SemiBold
				lbl.Color = th.Pal.TextPrimary
				return lbl.Layout(gtx)
			})
		}),
		layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			lbl := material.Body2(th.Mat, text)
			lbl.TextSize = unit.Sp(12)
			lbl.Color = th.Pal.TextSecondary
			lbl.MaxLines = 1
			return lbl.Layout(gtx)
		}),
	)
}

func (s *StartScreen) layoutLocalEmptyState(gtx layout.Context, th *theme.Theme, filter string) layout.Dimensions {
	for s.emptyNewProjBtn.Clicked(gtx) {
		gtx.Execute(key.FocusCmd{Tag: &s.nameEd})
	}
	for s.emptyQuickTestBtn.Clicked(gtx) {
		s.SetActiveSection(StartSectionQuickTest)
	}

	title := "No Saved Projects Yet"
	body := fmt.Sprintf("No .aperture projects found in %s. Create a new blank or encrypted project in the right inspector, or load a Quick Test reference airframe.", ShortenPath(s.projectsDir, 42))
	if filter != "" {
		title = "No Matching Projects"
		body = fmt.Sprintf("No local projects match %q. Clear the filter above or create a new project in the right inspector.", filter)
	}

	return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		maxW := min(gtx.Dp(unit.Dp(500)), max(gtx.Dp(unit.Dp(260)), gtx.Constraints.Max.X-gtx.Dp(unit.Dp(48))))
		cgtx := gtx
		cgtx.Constraints.Min = image.Pt(maxW, 0)
		cgtx.Constraints.Max.X = maxW

		macro := op.Record(cgtx.Ops)
		dims := layout.UniformInset(unit.Dp(24)).Layout(cgtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					lbl := material.Body1(th.Mat, title)
					lbl.TextSize = unit.Sp(15)
					lbl.Font.Weight = font.SemiBold
					lbl.Color = th.Pal.TextPrimary
					return lbl.Layout(gtx)
				}),
				layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					lbl := material.Body2(th.Mat, body)
					lbl.TextSize = unit.Sp(13)
					lbl.LineHeight = unit.Sp(19)
					lbl.Color = th.Pal.TextSecondary
					return lbl.Layout(gtx)
				}),
				layout.Rigid(layout.Spacer{Height: unit.Dp(18)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return industrialButton(gtx, th, &s.emptyNewProjBtn, "Focus New Project", false, false, 32)
						}),
						layout.Rigid(layout.Spacer{Width: unit.Dp(10)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return industrialButton(gtx, th, &s.emptyQuickTestBtn, "Open Quick Test Benchmarks", false, false, 32)
						}),
					)
				}),
			)
		})
		call := macro.Stop()
		box := image.Rect(0, 0, maxW, dims.Size.Y)
		rr := clip.UniformRRect(box, gtx.Dp(unit.Dp(2)))
		paint.FillShape(cgtx.Ops, th.Pal.BgPanel, rr.Op(cgtx.Ops))
		paint.FillShape(cgtx.Ops, th.Pal.BorderSubtle, clip.Stroke{Path: rr.Path(cgtx.Ops), Width: 1}.Op())
		call.Add(cgtx.Ops)
		return layout.Dimensions{Size: box.Max}
	})
}

func (s *StartScreen) layoutLocalProjectRow(
	gtx layout.Context,
	th *theme.Theme,
	ctrl *app.Controller,
	idx int,
	ent app.LocalProjectEntry,
	weights []float32,
	selected bool,
) layout.Dimensions {
	s.mu.Lock()
	if idx >= len(s.rowClicks) {
		s.rowClicks = append(s.rowClicks, make([]widget.Clickable, idx-len(s.rowClicks)+1)...)
	}
	clk := &s.rowClicks[idx]
	s.mu.Unlock()

	for clk.Clicked(gtx) {
		if !s.busy.Load() {
			s.openOrPromptLocalPath(ctrl, ent.Path)
		}
	}

	return clk.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layoutTableRow(gtx, th, 38, idx, weights, selected, clk.Hovered(), func(gtx layout.Context, cIdx, cw int) layout.Dimensions {
			switch cIdx {
			case 0:
				lbl := material.Body2(th.Mat, ent.Name)
				lbl.TextSize = unit.Sp(13)
				lbl.Font.Weight = font.SemiBold
				lbl.MaxLines = 1
				lbl.Color = th.Pal.TextPrimary
				return lbl.Layout(gtx)
			case 1:
				if ent.Encrypted {
					return industrialBadge(gtx, th, "LOCKED", components.ToneCaution)
				}
				return industrialBadge(gtx, th, "OPEN", components.ToneNeutral)
			case 2:
				lbl := material.Body2(th.Mat, formatBytes(ent.SizeBytes))
				lbl.TextSize = unit.Sp(12.5)
				lbl.MaxLines = 1
				lbl.Color = th.Pal.TextSecondary
				return lbl.Layout(gtx)
			case 3:
				lbl := material.Body2(th.Mat, ent.ModTime.Format("2006-01-02 15:04"))
				lbl.TextSize = unit.Sp(12.5)
				lbl.MaxLines = 1
				lbl.Color = th.Pal.TextSecondary
				return lbl.Layout(gtx)
			default:
				maxChars := max(18, (cw-gtx.Dp(unit.Dp(20)))/7)
				lbl := material.Body2(th.Mat, ShortenPath(ent.Path, maxChars))
				lbl.TextSize = unit.Sp(12.5)
				lbl.MaxLines = 1
				lbl.Color = th.Pal.TextSecondary
				return lbl.Layout(gtx)
			}
		})
	})
}

func (s *StartScreen) layoutRemoteExplorer(gtx layout.Context, th *theme.Theme, ctrl *app.Controller) layout.Dimensions {
	s.drainUnlockEvents(gtx, ctrl)

	for s.connectRemoteBtn.Clicked(gtx) {
		if !s.busy.Load() {
			s.triggerConnectRemote(ctrl)
		}
	}

	filter := strings.ToLower(strings.TrimSpace(s.filterEd.Text()))

	s.mu.Lock()
	vaults := append([]server.BlindVaultSummary(nil), s.remoteVaults...)
	projs := append([]server.ProjectSummary(nil), s.remoteProjects...)
	remoteErr := s.remoteErr
	remoteStatus := s.remoteStatus
	remoteUnlockID := s.remoteUnlockID
	unlockErr := s.unlockErr
	s.mu.Unlock()

	filteredVaults := make([]server.BlindVaultSummary, 0, len(vaults))
	for _, v := range vaults {
		if filter == "" || strings.Contains(strings.ToLower(v.VaultID), filter) {
			filteredVaults = append(filteredVaults, v)
		}
	}
	filteredProjs := make([]server.ProjectSummary, 0, len(projs))
	for _, p := range projs {
		if filter == "" ||
			strings.Contains(strings.ToLower(p.Name), filter) ||
			strings.Contains(strings.ToLower(p.ID), filter) {
			filteredProjs = append(filteredProjs, p)
		}
	}

	headers := []string{"VAULT / PROJECT ID", "TYPE", "REV", "BUCKET / USERS", "UPDATED", "ACTION"}
	weights := []float32{0.28, 0.13, 0.10, 0.14, 0.20, 0.15}

	children := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.DockHeader(gtx, th, "Remote Server — Blind Vaults & Team Git Projects", func(gtx layout.Context) layout.Dimensions {
				if remoteStatus == "" {
					return layout.Dimensions{}
				}
				lbl := material.Body2(th.Mat, remoteStatus)
				lbl.TextSize = unit.Sp(12)
				lbl.MaxLines = 1
				lbl.Color = th.Pal.TextSecondary
				return lbl.Layout(gtx)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			w := gtx.Constraints.Max.X
			macro := op.Record(gtx.Ops)
			dims := layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10), Top: unit.Dp(8), Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1.1, func(gtx layout.Context) layout.Dimensions {
						return industrialInput(gtx, th, &s.serverURLEd, "Server URL (http://127.0.0.1:8443)", 34)
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
					layout.Flexed(0.9, func(gtx layout.Context) layout.Dimensions {
						return industrialInput(gtx, th, &s.serverAuthEd, "Bearer token or user:pass", 34)
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						lbl := "Connect & List Vaults"
						if s.busy.Load() {
							lbl = "Connecting..."
						}
						return industrialButton(gtx, th, &s.connectRemoteBtn, lbl, true, s.busy.Load(), 34)
					}),
				)
			})
			call := macro.Stop()
			paint.FillShape(gtx.Ops, th.Pal.BgPanel, clip.Rect{Max: image.Pt(w, dims.Size.Y)}.Op())
			paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{
				Min: image.Pt(0, dims.Size.Y-1),
				Max: image.Pt(w, dims.Size.Y),
			}.Op())
			call.Add(gtx.Ops)
			return layout.Dimensions{Size: image.Pt(w, dims.Size.Y)}
		}),
	}

	if remoteErr != "" {
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return statusBanner(gtx, th, remoteErr, components.ToneCritical)
			})
		}))
	}

	children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return layoutTableHeader(gtx, th, headers, weights)
	}))

	totalRows := len(filteredVaults) + len(filteredProjs)
	if totalRows == 0 {
		children = append(children, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layoutTableEmptyRow(gtx, th, "No remote vaults loaded — enter an aperture-server URL and credentials above, then click Connect & List Vaults.")
		}))
	} else {
		children = append(children, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return s.remoteList.Layout(gtx, totalRows, func(gtx layout.Context, idx int) layout.Dimensions {
				if idx < len(filteredVaults) {
					v := filteredVaults[idx]
					return s.layoutRemoteVaultRow(gtx, th, idx, v, weights, remoteUnlockID == v.VaultID)
				}
				pIdx := idx - len(filteredVaults)
				return s.layoutRemoteProjectRow(gtx, th, ctrl, pIdx, idx, filteredProjs[pIdx], weights)
			})
		}))
	}

	if remoteUnlockID != "" {
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			srvURL := strings.TrimSpace(s.serverURLEd.Text())
			return s.layoutDockedUnlockPanel(gtx, th, "Remote Vault "+remoteUnlockID, srvURL+"/api/v1/vaults/"+remoteUnlockID, unlockErr)
		}))
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

func (s *StartScreen) layoutRemoteVaultRow(
	gtx layout.Context,
	th *theme.Theme,
	idx int,
	v server.BlindVaultSummary,
	weights []float32,
	selected bool,
) layout.Dimensions {
	s.mu.Lock()
	if idx >= len(s.remoteVaultClicks) {
		s.remoteVaultClicks = append(s.remoteVaultClicks, make([]widget.Clickable, idx-len(s.remoteVaultClicks)+1)...)
	}
	clk := &s.remoteVaultClicks[idx]
	s.mu.Unlock()

	for clk.Clicked(gtx) {
		s.unlockPassEd.SetText("")
		s.mu.Lock()
		s.remoteUnlockID = v.VaultID
		s.unlockTarget = nil
		s.unlockErr = ""
		s.mu.Unlock()
	}

	return layoutTableRow(gtx, th, 38, idx, weights, selected, false, func(gtx layout.Context, cIdx, _ int) layout.Dimensions {
		switch cIdx {
		case 0:
			lbl := material.Body2(th.Mat, v.VaultID)
			lbl.TextSize = unit.Sp(13)
			lbl.Font.Weight = font.SemiBold
			lbl.MaxLines = 1
			lbl.Color = th.Pal.TextPrimary
			return lbl.Layout(gtx)
		case 1:
			return industrialBadge(gtx, th, "BLIND VAULT", components.ToneCaution)
		case 2:
			lbl := material.Body2(th.Mat, fmt.Sprintf("r%d", v.Revision))
			lbl.TextSize = unit.Sp(12.5)
			lbl.MaxLines = 1
			lbl.Color = th.Pal.TextSecondary
			return lbl.Layout(gtx)
		case 3:
			lbl := material.Body2(th.Mat, formatBytes(int64(v.BucketSize)))
			lbl.TextSize = unit.Sp(12.5)
			lbl.MaxLines = 1
			lbl.Color = th.Pal.TextSecondary
			return lbl.Layout(gtx)
		case 4:
			lbl := material.Body2(th.Mat, v.UpdatedAt.Format("2006-01-02 15:04"))
			lbl.TextSize = unit.Sp(12.5)
			lbl.MaxLines = 1
			lbl.Color = th.Pal.TextSecondary
			return lbl.Layout(gtx)
		default:
			return industrialButton(gtx, th, clk, "Unlock", false, s.busy.Load(), 28)
		}
	})
}

func (s *StartScreen) layoutRemoteProjectRow(
	gtx layout.Context,
	th *theme.Theme,
	ctrl *app.Controller,
	pIdx, rowIdx int,
	p server.ProjectSummary,
	weights []float32,
) layout.Dimensions {
	s.mu.Lock()
	if pIdx >= len(s.remoteProjClicks) {
		s.remoteProjClicks = append(s.remoteProjClicks, make([]widget.Clickable, pIdx-len(s.remoteProjClicks)+1)...)
	}
	clk := &s.remoteProjClicks[pIdx]
	s.mu.Unlock()

	for clk.Clicked(gtx) {
		if !s.busy.Load() {
			s.triggerOpenRemoteProject(ctrl, p.ID)
		}
	}

	return layoutTableRow(gtx, th, 38, rowIdx, weights, false, false, func(gtx layout.Context, cIdx, _ int) layout.Dimensions {
		switch cIdx {
		case 0:
			lbl := material.Body2(th.Mat, p.Name)
			lbl.TextSize = unit.Sp(13)
			lbl.Font.Weight = font.SemiBold
			lbl.MaxLines = 1
			lbl.Color = th.Pal.TextPrimary
			return lbl.Layout(gtx)
		case 1:
			return industrialBadge(gtx, th, "TEAM GIT", components.ToneAccent)
		case 2:
			rev := string(p.Revision)
			if len(rev) > 8 {
				rev = rev[:8]
			}
			lbl := material.Body2(th.Mat, rev)
			lbl.TextSize = unit.Sp(12.5)
			lbl.MaxLines = 1
			lbl.Color = th.Pal.TextSecondary
			return lbl.Layout(gtx)
		case 3:
			lbl := material.Body2(th.Mat, fmt.Sprintf("%d online", p.ActiveUsers))
			lbl.TextSize = unit.Sp(12.5)
			lbl.MaxLines = 1
			lbl.Color = th.Pal.TextSecondary
			return lbl.Layout(gtx)
		case 4:
			lbl := material.Body2(th.Mat, p.UpdatedAt.Format("2006-01-02 15:04"))
			lbl.TextSize = unit.Sp(12.5)
			lbl.MaxLines = 1
			lbl.Color = th.Pal.TextSecondary
			return lbl.Layout(gtx)
		default:
			return industrialButton(gtx, th, clk, "Open", false, s.busy.Load(), 28)
		}
	})
}

func (s *StartScreen) layoutQuickTestExplorer(gtx layout.Context, th *theme.Theme, ctrl *app.Controller) layout.Dimensions {
	filter := strings.ToLower(strings.TrimSpace(s.filterEd.Text()))
	type indexedRef struct {
		origIdx int
		ref     manifest.AircraftPreset
	}
	var filtered []indexedRef
	for i, r := range quickTestRefs {
		if filter == "" ||
			strings.Contains(strings.ToLower(r.ID), filter) ||
			strings.Contains(strings.ToLower(r.Name), filter) ||
			strings.Contains(strings.ToLower(r.Regime), filter) {
			filtered = append(filtered, indexedRef{origIdx: i, ref: r})
		}
	}

	s.mu.Lock()
	qtErr := s.quickTestErr
	s.mu.Unlock()

	headers := []string{"REF ID", "AIRFRAME", "REGIME", "NOTES", "ACTION"}
	weights := []float32{0.14, 0.20, 0.20, 0.31, 0.15}

	children := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.DockHeader(gtx, th, "Quick Test — Solver Reference Airframes", nil)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			w := gtx.Constraints.Max.X
			macro := op.Record(gtx.Ops)
			dims := layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10), Top: unit.Dp(8), Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(th.Mat, "Prebuilt validation airframes for solver verification and quick testing only.")
				lbl.TextSize = unit.Sp(12.5)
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
			return layout.Dimensions{Size: image.Pt(w, dims.Size.Y)}
		}),
	}

	if qtErr != "" {
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return statusBanner(gtx, th, qtErr, components.ToneCritical)
			})
		}))
	}

	children = append(children,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layoutTableHeader(gtx, th, headers, weights)
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			if len(filtered) == 0 {
				return layoutTableEmptyRow(gtx, th, fmt.Sprintf("No quick-test benchmarks match %q.", filter))
			}
			return s.quickTestList.Layout(gtx, len(filtered), func(gtx layout.Context, idx int) layout.Dimensions {
				item := filtered[idx]
				clk := &s.quickTestClicks[item.origIdx]
				for clk.Clicked(gtx) {
					if !s.busy.Load() {
						if err := ctrl.LoadReferenceAircraft(item.ref.ID); err != nil {
							s.mu.Lock()
							s.quickTestErr = fmt.Sprintf("Failed to load %s: %v", item.ref.Name, err)
							s.mu.Unlock()
							ctrl.MarkDirty(app.DirtyLayout)
							continue
						}
						s.mu.Lock()
						s.quickTestErr = ""
						s.mu.Unlock()
						s.ClearPasswordEditors()
						ctrl.SetStartScreenOpen(false)
						ctrl.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
					}
				}
				return layoutTableRow(gtx, th, 40, idx, weights, false, false, func(gtx layout.Context, cIdx, _ int) layout.Dimensions {
					switch cIdx {
					case 0:
						lbl := material.Body2(th.Mat, item.ref.ID)
						lbl.TextSize = unit.Sp(12.5)
						lbl.MaxLines = 1
						lbl.Color = th.Pal.TextSecondary
						return lbl.Layout(gtx)
					case 1:
						lbl := material.Body2(th.Mat, item.ref.Name)
						lbl.TextSize = unit.Sp(13)
						lbl.Font.Weight = font.SemiBold
						lbl.MaxLines = 1
						lbl.Color = th.Pal.TextPrimary
						return lbl.Layout(gtx)
					case 2:
						lbl := material.Body2(th.Mat, item.ref.Regime)
						lbl.TextSize = unit.Sp(12.5)
						lbl.MaxLines = 1
						lbl.Color = th.Pal.TextSecondary
						return lbl.Layout(gtx)
					case 3:
						lbl := material.Body2(th.Mat, item.ref.Notes)
						lbl.TextSize = unit.Sp(12.5)
						lbl.MaxLines = 1
						lbl.Color = th.Pal.TextSecondary
						return lbl.Layout(gtx)
					default:
						return industrialButton(gtx, th, clk, "Load Test", false, s.busy.Load(), 28)
					}
				})
			})
		}),
	)

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

func (s *StartScreen) drainUnlockEvents(gtx layout.Context, ctrl *app.Controller) {
	for s.showUnlockPassBtn.Clicked(gtx) {
		s.showUnlockPassword = !s.showUnlockPassword
		if s.showUnlockPassword {
			s.unlockPassEd.Mask = 0
		} else {
			s.unlockPassEd.Mask = '•'
		}
	}
	for s.cancelUnlockBtn.Clicked(gtx) {
		s.unlockPassEd.SetText("")
		s.mu.Lock()
		s.unlockTarget = nil
		s.remoteUnlockID = ""
		s.unlockErr = ""
		s.mu.Unlock()
	}

	unlockSubmit := false
	for s.unlockBtn.Clicked(gtx) {
		unlockSubmit = true
	}
	for {
		ev, ok := s.unlockPassEd.Update(gtx)
		if !ok {
			break
		}
		if _, ok := ev.(widget.SubmitEvent); ok {
			unlockSubmit = true
		}
	}
	if unlockSubmit && !s.busy.Load() {
		s.triggerUnlockVault(ctrl)
	}
}
