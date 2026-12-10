package panels

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"unicode"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/cinderflaer/aperture/internal/ui/app"
	"github.com/cinderflaer/aperture/internal/ui/assets"
	"github.com/cinderflaer/aperture/internal/ui/components"
	"github.com/cinderflaer/aperture/internal/ui/theme"
	"github.com/cinderflaer/aperture/pkg/server"
	"github.com/cinderflaer/aperture/pkg/storage"
)

type startTemplate struct {
	ID       string
	Name     string
	Subtitle string
}

var startTemplates = []startTemplate{
	{ID: "blank", Name: "Blank Airframe", Subtitle: "Clean fuselage stub"},
	{ID: "5thgen", Name: "5th-Gen Stealth", Subtitle: "Low-RCS twin-tail"},
	{ID: "ref3_f16", Name: "F-16 Agile", Subtitle: "Mach 2.0 fighter"},
	{ID: "ref1_c172", Name: "Cessna 172", Subtitle: "High-wing trainer"},
	{ID: "ref2_b747", Name: "Boeing 747", Subtitle: "Widebody 4-engine"},
	{ID: "ref4_hale", Name: "HALE UAV", Subtitle: "High-aspect endurance"},
}

// StartScreen renders Aperture's industrial project launcher and zero-knowledge
// encrypted vault unlock / creation workflow in native Gio.
type StartScreen struct {
	appIconOp   paint.ImageOp
	appIconSize image.Point

	// Retained form editors (never created inside Layout)
	nameEd         widget.Editor
	customPathEd   widget.Editor
	serverURLEd    widget.Editor
	serverAuthEd   widget.Editor
	passEd         widget.Editor
	confirmEd      widget.Editor
	unlockPassEd   widget.Editor
	modalPassEd    widget.Editor
	modalConfirmEd widget.Editor

	// Retained interactive controls
	templateClicks    [6]widget.Clickable
	targetClicks      [2]widget.Clickable
	encryptCheck      widget.Bool
	showPassBtn       widget.Clickable
	showUnlockPassBtn widget.Clickable
	showModalPassBtn  widget.Clickable
	createBtn         widget.Clickable
	skipBtn           widget.Clickable
	themeBtn          widget.Clickable
	refreshBtn        widget.Clickable
	openCustomBtn     widget.Clickable
	unlockBtn         widget.Clickable
	cancelUnlockBtn   widget.Clickable
	modalApplyBtn     widget.Clickable
	modalCancelBtn    widget.Clickable
	modalBackdropBtn  widget.Clickable

	leftList    widget.List
	projectList widget.List
	rowClicks   []widget.Clickable

	// Selection & UI state
	selectedTemplate   int
	storageTarget      int // 0 = Local .aperture File, 1 = Remote Aperture Server
	showPassword       bool
	showUnlockPassword bool
	showModalPassword  bool
	projectsDir        string

	mu            sync.Mutex
	localProjects []app.LocalProjectEntry
	unlockTarget  *app.LocalProjectEntry
	createErr     string
	unlockErr     string
	modalErr      string
	statusMsg     string
	busy          atomic.Bool
}

// NewStartScreen initializes the Start Screen and scans the local projects directory.
func NewStartScreen(projectsDir string) *StartScreen {
	if strings.TrimSpace(projectsDir) == "" {
		projectsDir = app.DefaultProjectsDir()
	}
	s := &StartScreen{
		selectedTemplate: 2, // Default to F-16 Agile
		projectsDir:      projectsDir,
		leftList:         widget.List{List: layout.List{Axis: layout.Vertical}},
		projectList:      widget.List{List: layout.List{Axis: layout.Vertical}},
	}
	s.nameEd.SingleLine = true
	s.nameEd.Submit = true
	s.customPathEd.SingleLine = true
	s.customPathEd.Submit = true
	s.serverURLEd.SingleLine = true
	s.serverURLEd.SetText("http://127.0.0.1:8443")
	s.serverAuthEd.SingleLine = true
	s.serverAuthEd.Mask = '•'
	s.passEd.SingleLine = true
	s.passEd.Mask = '•'
	s.passEd.Submit = true
	s.confirmEd.SingleLine = true
	s.confirmEd.Mask = '•'
	s.confirmEd.Submit = true
	s.unlockPassEd.SingleLine = true
	s.unlockPassEd.Mask = '•'
	s.unlockPassEd.Submit = true
	s.modalPassEd.SingleLine = true
	s.modalPassEd.Mask = '•'
	s.modalPassEd.Submit = true
	s.modalConfirmEd.SingleLine = true
	s.modalConfirmEd.Mask = '•'
	s.modalConfirmEd.Submit = true

	if img := assets.AppIconImage(); img != nil {
		s.appIconOp = paint.NewImageOp(img)
		s.appIconSize = img.Bounds().Size()
	}
	s.RefreshProjects()
	return s
}

// RefreshProjects rescans the local projects directory for .aperture files.
func (s *StartScreen) RefreshProjects() {
	entries := app.ScanLocalProjects(s.projectsDir)
	s.mu.Lock()
	s.localProjects = entries
	if len(s.rowClicks) < len(entries) {
		s.rowClicks = make([]widget.Clickable, len(entries))
	}
	s.mu.Unlock()
}

// SetEncryptEnabled configures the Lock & Encrypt toggle (useful for tests & screenshots).
func (s *StartScreen) SetEncryptEnabled(on bool) {
	s.encryptCheck.Value = on
}

// SetProjectName sets the project name editor text (useful for tests & screenshots).
func (s *StartScreen) SetProjectName(name string) {
	s.nameEd.SetText(name)
}

// SetDraftPasswords populates the create-form password editors (useful for tests & screenshots).
func (s *StartScreen) SetDraftPasswords(pass, confirm string) {
	s.passEd.SetText(pass)
	s.confirmEd.SetText(confirm)
}

// SelectUnlockTarget opens the inline Unlock Project Vault dialog for entry (useful for tests & screenshots).
func (s *StartScreen) SelectUnlockTarget(entry app.LocalProjectEntry, errMsg string) {
	cp := entry
	s.mu.Lock()
	s.unlockTarget = &cp
	s.unlockErr = errMsg
	s.mu.Unlock()
}

// ClearPasswordEditors wipes all sensitive Gio editor buffers immediately.
func (s *StartScreen) ClearPasswordEditors() {
	s.passEd.SetText("")
	s.confirmEd.SetText("")
	s.unlockPassEd.SetText("")
	s.modalPassEd.SetText("")
	s.modalConfirmEd.SetText("")
	s.serverAuthEd.SetText("")
	s.nameEd.SetText("")
	s.customPathEd.SetText("")
}

// PasswordStrength returns (score 0..4, label, semantic tone) for a candidate passphrase.
func PasswordStrength(pw string) (int, string, components.Tone) {
	if len(pw) == 0 {
		return 0, "Empty", components.ToneNeutral
	}
	var hasLower, hasUpper, hasDigit, hasSymbol bool
	for _, r := range pw {
		switch {
		case unicode.IsLower(r):
			hasLower = true
		case unicode.IsUpper(r):
			hasUpper = true
		case unicode.IsDigit(r):
			hasDigit = true
		default:
			hasSymbol = true
		}
	}
	classes := 0
	for _, ok := range []bool{hasLower, hasUpper, hasDigit, hasSymbol} {
		if ok {
			classes++
		}
	}
	score := 1
	if len(pw) >= 8 && classes >= 2 {
		score = 2
	}
	if len(pw) >= 12 && classes >= 3 {
		score = 3
	}
	if len(pw) >= 16 && classes >= 3 {
		score = 4
	}
	switch score {
	case 1:
		return 1, "Weak", components.ToneCritical
	case 2:
		return 2, "Fair", components.ToneCaution
	case 3:
		return 3, "Strong", components.ToneNominal
	default:
		return 4, "Very Strong", components.ToneNominal
	}
}

// Layout renders the full-window Aperture Start Screen.
func (s *StartScreen) Layout(gtx layout.Context, th *theme.Theme, ctrl *app.Controller) layout.Dimensions {
	paint.FillShape(gtx.Ops, th.Pal.BgCanvas, clip.Rect{Max: gtx.Constraints.Max}.Op())

	// Handle header button clicks
	for s.themeBtn.Clicked(gtx) {
		th.ToggleTheme()
		ctrl.MarkDirty(app.DirtyTheme)
	}
	for s.skipBtn.Clicked(gtx) {
		s.ClearPasswordEditors()
		ctrl.SetStartScreenOpen(false)
		ctrl.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
	}
	for s.refreshBtn.Clicked(gtx) {
		s.RefreshProjects()
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return s.layoutHeader(gtx, th)
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return s.layoutBody(gtx, th, ctrl)
		}),
	)
}

func (s *StartScreen) layoutHeader(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	barH := gtx.Dp(unit.Dp(52))
	totalW := gtx.Constraints.Max.X
	paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect{Max: image.Pt(totalW, barH)}.Op())
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{
		Min: image.Pt(0, barH-1),
		Max: image.Pt(totalW, barH),
	}.Op())

	hgtx := gtx
	hgtx.Constraints.Min = image.Pt(totalW, 0)
	hgtx.Constraints.Max = image.Pt(totalW, barH)

	themeLabel := "Daylight Theme"
	if !th.Dark {
		themeLabel = "Precision Dark"
	}

	return layout.Inset{Left: unit.Dp(20), Right: unit.Dp(20)}.Layout(hgtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Dimensions{Size: image.Pt(0, barH)}
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				iconPx := gtx.Dp(unit.Dp(28))
				if s.appIconSize.X > 0 && s.appIconSize.Y > 0 {
					sx := float32(iconPx) / float32(s.appIconSize.X)
					sy := float32(iconPx) / float32(s.appIconSize.Y)
					st := op.Affine(f32.Affine2D{}.Scale(f32.Pt(0, 0), f32.Pt(sx, sy))).Push(gtx.Ops)
					s.appIconOp.Add(gtx.Ops)
					paint.PaintOp{}.Add(gtx.Ops)
					st.Pop()
				}
				return layout.Dimensions{Size: image.Pt(iconPx, iconPx)}
			}),
			layout.Rigid(layout.Spacer{Width: unit.Dp(10)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body1(th.Mat, "APERTURE")
				lbl.TextSize = unit.Sp(15)
				lbl.Font.Weight = font.Bold
				lbl.Color = th.Pal.TextPrimary
				return lbl.Layout(gtx)
			}),
			layout.Rigid(layout.Spacer{Width: unit.Dp(10)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				h := gtx.Dp(unit.Dp(16))
				paint.FillShape(gtx.Ops, th.Pal.BorderStrong, clip.Rect{Max: image.Pt(1, h)}.Op())
				return layout.Dimensions{Size: image.Pt(1, h)}
			}),
			layout.Rigid(layout.Spacer{Width: unit.Dp(10)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(th.Mat, "Aerospace Engineering Workstation")
				lbl.TextSize = unit.Sp(11.5)
				lbl.Color = th.Pal.TextSecondary
				lbl.MaxLines = 1
				return lbl.Layout(gtx)
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, 0)}
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return startButton(gtx, th, &s.themeBtn, themeLabel, false, false)
			}),
			layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return startButton(gtx, th, &s.skipBtn, "Skip to Workspace", false, false)
			}),
		)
	})
}

func (s *StartScreen) layoutBody(gtx layout.Context, th *theme.Theme, ctrl *app.Controller) layout.Dimensions {
	maxContentW := gtx.Dp(unit.Dp(1180))
	padX := gtx.Dp(unit.Dp(24))
	availW := gtx.Constraints.Max.X
	if availW > maxContentW+padX*2 {
		padX = (availW - maxContentW) / 2
	}

	inset := layout.Inset{
		Left:   unit.Dp(float32(padX) / max(gtx.Metric.PxPerDp, 1)),
		Right:  unit.Dp(float32(padX) / max(gtx.Metric.PxPerDp, 1)),
		Top:    unit.Dp(20),
		Bottom: unit.Dp(20),
	}

	winDp := float32(availW) / max(gtx.Metric.PxPerDp, 1)
	if winDp < 820 {
		return inset.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return s.leftList.Layout(gtx, 2, func(gtx layout.Context, idx int) layout.Dimensions {
				if idx == 0 {
					return layout.Inset{Bottom: unit.Dp(16)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return s.layoutCreatePanel(gtx, th, ctrl)
					})
				}
				return s.layoutOpenPanel(gtx, th, ctrl)
			})
		})
	}

	return inset.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Spacing: layout.SpaceBetween}.Layout(gtx,
			layout.Flexed(0.57, func(gtx layout.Context) layout.Dimensions {
				return s.leftList.Layout(gtx, 1, func(gtx layout.Context, _ int) layout.Dimensions {
					return s.layoutCreatePanel(gtx, th, ctrl)
				})
			}),
			layout.Rigid(layout.Spacer{Width: unit.Dp(18)}.Layout),
			layout.Flexed(0.43, func(gtx layout.Context) layout.Dimensions {
				return s.layoutOpenPanel(gtx, th, ctrl)
			}),
		)
	})
}

func (s *StartScreen) layoutCreatePanel(gtx layout.Context, th *theme.Theme, ctrl *app.Controller) layout.Dimensions {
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

	// Drain template clicks
	for i := range startTemplates {
		for s.templateClicks[i].Clicked(gtx) {
			s.selectedTemplate = i
		}
	}

	// Check validation for Create button
	encryptOn := s.encryptCheck.Value
	pass := s.passEd.Text()
	confirm := s.confirmEd.Text()
	var validationErr string
	canCreate := !s.busy.Load()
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

	// Handle Create click or Enter submit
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
	if submitted && canCreate {
		s.triggerCreateProject(ctrl)
	}

	s.mu.Lock()
	createErr := s.createErr
	statusMsg := s.statusMsg
	s.mu.Unlock()

	return components.Card(gtx, th, "Create New Project", func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			// Project Name
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return fieldLabel(gtx, th, "Project Name")
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return styledEditor(gtx, th, &s.nameEd, "e.g. X-59 Quiet Supersonic")
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(14)}.Layout),

			// Airframe Template Grid (2 rows x 3 cols)
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return fieldLabel(gtx, th, "Starting Airframe Template")
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return s.layoutTemplateGrid(gtx, th)
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(14)}.Layout),

			// Storage Target
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return fieldLabel(gtx, th, "Storage Target")
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.SegmentedControl(
					gtx,
					th,
					[]string{"Local .aperture File", "Remote Aperture Server"},
					s.storageTarget,
					s.targetClicks[:],
					func(idx int) { s.storageTarget = idx },
				)
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if s.storageTarget == 0 {
					slug := app.SlugifyProjectName(s.nameEd.Text())
					targetPath := filepath.Join(s.projectsDir, slug+".aperture")
					lbl := material.Body2(th.Mat, "Path: "+targetPath)
					lbl.TextSize = unit.Sp(10)
					lbl.Color = th.Pal.TextMuted
					lbl.MaxLines = 1
					return lbl.Layout(gtx)
				}
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return styledEditor(gtx, th, &s.serverURLEd, "Server URL (e.g. http://127.0.0.1:8443)")
					}),
					layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return styledEditor(gtx, th, &s.serverAuthEd, "Bearer token or username:password")
					}),
				)
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(14)}.Layout),

			// Lock & Encrypt Project Sub-Panel
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return s.layoutEncryptionBox(gtx, th, pass, validationErr)
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(14)}.Layout),

			// Error or status banner
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if createErr != "" {
					return statusBanner(gtx, th, createErr, components.ToneCritical)
				}
				if statusMsg != "" {
					return statusBanner(gtx, th, statusMsg, components.ToneAccent)
				}
				return layout.Dimensions{}
			}),

			// Primary CTA
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				btnLabel := "Create Project"
				if s.busy.Load() {
					btnLabel = "Sealing Vault..."
				} else if encryptOn {
					btnLabel = "Create Encrypted Vault Project"
				}
				return startButton(gtx, th, &s.createBtn, btnLabel, true, !canCreate)
			}),
		)
	})
}

func (s *StartScreen) layoutTemplateGrid(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	gap := unit.Dp(8)
	var rows []layout.FlexChild
	for r := 0; r < len(startTemplates); r += 3 {
		rowStart := r
		rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			var cols []layout.FlexChild
			for c := range 3 {
				idx := rowStart + c
				if idx >= len(startTemplates) {
					break
				}
				tmpl := startTemplates[idx]
				rightPad := gap
				if c == 2 {
					rightPad = 0
				}
				cols = append(cols, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Right: rightPad}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return s.layoutTemplateCard(gtx, th, idx, tmpl)
					})
				}))
			}
			bottomPad := gap
			if rowStart+3 >= len(startTemplates) {
				bottomPad = 0
			}
			return layout.Inset{Bottom: bottomPad}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal}.Layout(gtx, cols...)
			})
		}))
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
}

func (s *StartScreen) layoutTemplateCard(gtx layout.Context, th *theme.Theme, idx int, tmpl startTemplate) layout.Dimensions {
	selected := s.selectedTemplate == idx
	return s.templateClicks[idx].Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		bg := th.Pal.BgPanel
		border := th.Pal.BorderSubtle
		titleCol := th.Pal.TextPrimary
		if selected {
			bg = th.Pal.BgSelection
			border = th.Pal.AccentPrimary
			if !th.Dark {
				titleCol = th.Pal.AccentPrimary
			}
		}
		rad := gtx.Dp(unit.Dp(6))

		macro := op.Record(gtx.Ops)
		dims := layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10), Top: unit.Dp(8), Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					lbl := material.Body2(th.Mat, tmpl.Name)
					lbl.TextSize = unit.Sp(11)
					lbl.Font.Weight = font.SemiBold
					lbl.MaxLines = 1
					lbl.Color = titleCol
					return lbl.Layout(gtx)
				}),
				layout.Rigid(layout.Spacer{Height: unit.Dp(2)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					lbl := material.Body2(th.Mat, tmpl.Subtitle)
					lbl.TextSize = unit.Sp(9.5)
					lbl.MaxLines = 1
					lbl.Color = th.Pal.TextSecondary
					return lbl.Layout(gtx)
				}),
			)
		})
		call := macro.Stop()

		rect := image.Rect(0, 0, max(dims.Size.X, gtx.Constraints.Max.X), dims.Size.Y)
		rr := clip.UniformRRect(rect, rad)
		paint.FillShape(gtx.Ops, bg, rr.Op(gtx.Ops))
		strokeW := float32(1)
		if selected {
			strokeW = 1.5
		}
		paint.FillShape(gtx.Ops, border, clip.Stroke{Path: rr.Path(gtx.Ops), Width: strokeW}.Op())
		call.Add(gtx.Ops)
		return layout.Dimensions{Size: rect.Max}
	})
}

func (s *StartScreen) layoutEncryptionBox(gtx layout.Context, th *theme.Theme, pass, validationErr string) layout.Dimensions {
	bg := th.Pal.BgPanel
	border := th.Pal.BorderSubtle
	if s.encryptCheck.Value {
		border = th.Pal.StatusNominal
	}
	rad := gtx.Dp(unit.Dp(6))

	macro := op.Record(gtx.Ops)
	dims := layout.UniformInset(unit.Dp(12)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		children := []layout.FlexChild{
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return s.encryptCheck.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							boxPx := gtx.Dp(unit.Dp(18))
							rad := gtx.Dp(unit.Dp(4))
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									rect := image.Rect(0, 0, boxPx, boxPx)
									rr := clip.UniformRRect(rect, rad)
									if s.encryptCheck.Value {
										paint.FillShape(gtx.Ops, th.Pal.StatusNominal, rr.Op(gtx.Ops))
										var p clip.Path
										p.Begin(gtx.Ops)
										p.MoveTo(f32.Pt(float32(boxPx)*0.22, float32(boxPx)*0.52))
										p.LineTo(f32.Pt(float32(boxPx)*0.43, float32(boxPx)*0.73))
										p.LineTo(f32.Pt(float32(boxPx)*0.78, float32(boxPx)*0.28))
										paint.FillShape(
											gtx.Ops,
											color.NRGBA{R: 255, G: 255, B: 255, A: 255},
											clip.Stroke{Path: p.End(), Width: 2.2}.Op(),
										)
									} else {
										paint.FillShape(gtx.Ops, th.Pal.BgCanvas, rr.Op(gtx.Ops))
										paint.FillShape(gtx.Ops, th.Pal.BorderStrong, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1.5}.Op())
									}
									return layout.Dimensions{Size: image.Pt(boxPx, boxPx)}
								}),
								layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									lbl := material.Body2(th.Mat, "Lock & Encrypt Project")
									lbl.TextSize = unit.Sp(11.5)
									lbl.Font.Weight = font.SemiBold
									lbl.Color = th.Pal.TextPrimary
									return lbl.Layout(gtx)
								}),
							)
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if s.encryptCheck.Value {
							return components.Badge(gtx, th, "ZERO-KNOWLEDGE", components.ToneNominal)
						}
						return components.Badge(gtx, th, "PLAINTEXT", components.ToneNeutral)
					}),
				)
			}),
		}

		if s.encryptCheck.Value {
			score, strengthLbl, strengthTone := PasswordStrength(pass)
			showLabel := "Show"
			if s.showPassword {
				showLabel = "Hide"
			}
			children = append(children,
				layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return styledEditor(gtx, th, &s.passEd, "Vault passphrase")
						}),
						layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return startButton(gtx, th, &s.showPassBtn, showLabel, false, false)
						}),
					)
				}),
				layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return styledEditor(gtx, th, &s.confirmEd, "Confirm vault passphrase")
				}),
				layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layoutStrengthBar(gtx, th, score, strengthLbl, strengthTone)
				}),
			)
			if validationErr != "" {
				children = append(children,
					layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						lbl := material.Body2(th.Mat, validationErr)
						lbl.TextSize = unit.Sp(10)
						lbl.Color = th.Pal.StatusCritical
						return lbl.Layout(gtx)
					}),
				)
			}
			children = append(children,
				layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					lbl := material.Body2(th.Mat, "Zero-knowledge AES-256-GCM · PBKDF2-SHA512 (600k) · bucket-padded · server never sees keys or plaintext")
					lbl.TextSize = unit.Sp(9.5)
					lbl.Color = th.Pal.TextSecondary
					return lbl.Layout(gtx)
				}),
			)
		}

		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
	})
	call := macro.Stop()

	rect := image.Rect(0, 0, max(dims.Size.X, gtx.Constraints.Max.X), dims.Size.Y)
	rr := clip.UniformRRect(rect, rad)
	paint.FillShape(gtx.Ops, bg, rr.Op(gtx.Ops))
	paint.FillShape(gtx.Ops, border, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())
	call.Add(gtx.Ops)
	return layout.Dimensions{Size: rect.Max}
}

func (s *StartScreen) layoutOpenPanel(gtx layout.Context, th *theme.Theme, ctrl *app.Controller) layout.Dimensions {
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
		s.unlockErr = ""
		s.mu.Unlock()
	}

	openCustom := false
	for s.openCustomBtn.Clicked(gtx) {
		openCustom = true
	}
	for {
		ev, ok := s.customPathEd.Update(gtx)
		if !ok {
			break
		}
		if _, ok := ev.(widget.SubmitEvent); ok {
			openCustom = true
		}
	}
	if openCustom {
		p := strings.TrimSpace(s.customPathEd.Text())
		if p != "" {
			s.openOrPromptLocalPath(ctrl, p)
		}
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

	s.mu.Lock()
	entries := append([]app.LocalProjectEntry(nil), s.localProjects...)
	var unlockTarget *app.LocalProjectEntry
	if s.unlockTarget != nil {
		cp := *s.unlockTarget
		unlockTarget = &cp
	}
	unlockErr := s.unlockErr
	s.mu.Unlock()

	return components.Card(gtx, th, "Open / Unlock Existing Projects", func(gtx layout.Context) layout.Dimensions {
		children := []layout.FlexChild{
			// Custom path row
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return styledEditor(gtx, th, &s.customPathEd, "Open .aperture file path...")
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return startButton(gtx, th, &s.openCustomBtn, "Open", false, s.busy.Load())
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return startButton(gtx, th, &s.refreshBtn, "Refresh", false, false)
					}),
				)
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
		}

		// Inline Unlock Project Vault Panel when a LOCKED project is selected
		if unlockTarget != nil {
			children = append(children,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return s.layoutUnlockDialog(gtx, th, *unlockTarget, unlockErr)
				}),
				layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
			)
		}

		if len(entries) == 0 {
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Top: unit.Dp(18), Bottom: unit.Dp(18)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							lbl := material.Body2(th.Mat, "No saved .aperture projects found in local library.")
							lbl.TextSize = unit.Sp(11)
							lbl.Font.Weight = font.SemiBold
							lbl.Color = th.Pal.TextSecondary
							return lbl.Layout(gtx)
						}),
						layout.Rigid(layout.Spacer{Height: unit.Dp(4)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							lbl := material.Body2(th.Mat, "Create a new project on the left or open a .aperture file path above.")
							lbl.TextSize = unit.Sp(10)
							lbl.Color = th.Pal.TextMuted
							return lbl.Layout(gtx)
						}),
					)
				})
			}))
		} else {
			children = append(children, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return s.projectList.Layout(gtx, len(entries), func(gtx layout.Context, idx int) layout.Dimensions {
					ent := entries[idx]
					return s.layoutProjectRow(gtx, th, ctrl, idx, ent, unlockTarget != nil && unlockTarget.Path == ent.Path)
				})
			}))
		}

		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
	})
}

func (s *StartScreen) layoutProjectRow(
	gtx layout.Context,
	th *theme.Theme,
	ctrl *app.Controller,
	idx int,
	ent app.LocalProjectEntry,
	isSelected bool,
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

	return layout.Inset{Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return clk.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			bg := th.Pal.BgPanel
			border := th.Pal.BorderSubtle
			if isSelected {
				bg = th.Pal.BgSelection
				border = th.Pal.AccentPrimary
			}
			rad := gtx.Dp(unit.Dp(6))

			macro := op.Record(gtx.Ops)
			dims := layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10), Top: unit.Dp(8), Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								lbl := material.Body2(th.Mat, ent.Name)
								lbl.TextSize = unit.Sp(11.5)
								lbl.Font.Weight = font.SemiBold
								lbl.MaxLines = 1
								lbl.Color = th.Pal.TextPrimary
								return lbl.Layout(gtx)
							}),
							layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								if ent.Encrypted {
									return components.Badge(gtx, th, "LOCKED", components.ToneCaution)
								}
								return components.Badge(gtx, th, "OPEN", components.ToneNominal)
							}),
						)
					}),
					layout.Rigid(layout.Spacer{Height: unit.Dp(3)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						meta := fmt.Sprintf("%s  ·  %s", formatBytes(ent.SizeBytes), ent.ModTime.Format("2006-01-02 15:04"))
						lbl := material.Body2(th.Mat, meta)
						lbl.TextSize = unit.Sp(9.5)
						lbl.MaxLines = 1
						lbl.Color = th.Pal.TextMuted
						return lbl.Layout(gtx)
					}),
				)
			})
			call := macro.Stop()

			rect := image.Rect(0, 0, max(dims.Size.X, gtx.Constraints.Max.X), dims.Size.Y)
			rr := clip.UniformRRect(rect, rad)
			paint.FillShape(gtx.Ops, bg, rr.Op(gtx.Ops))
			paint.FillShape(gtx.Ops, border, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())
			call.Add(gtx.Ops)
			return layout.Dimensions{Size: rect.Max}
		})
	})
}

func (s *StartScreen) layoutUnlockDialog(gtx layout.Context, th *theme.Theme, target app.LocalProjectEntry, errMsg string) layout.Dimensions {
	bg := th.Pal.BgPanel
	border := th.Pal.AccentPrimary
	rad := gtx.Dp(unit.Dp(6))

	showLbl := "Show"
	if s.showUnlockPassword {
		showLbl = "Hide"
	}

	macro := op.Record(gtx.Ops)
	dims := layout.UniformInset(unit.Dp(12)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		children := []layout.FlexChild{
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						lbl := material.Body2(th.Mat, "Unlock Project Vault: "+target.Name)
						lbl.TextSize = unit.Sp(11.5)
						lbl.Font.Weight = font.SemiBold
						lbl.MaxLines = 1
						lbl.Color = th.Pal.TextPrimary
						return lbl.Layout(gtx)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.Badge(gtx, th, "AES-256-GCM", components.ToneAccent)
					}),
				)
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return styledEditor(gtx, th, &s.unlockPassEd, "Enter vault passphrase...")
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return startButton(gtx, th, &s.showUnlockPassBtn, showLbl, false, false)
					}),
				)
			}),
		}
		if errMsg != "" {
			children = append(children,
				layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return statusBanner(gtx, th, errMsg, components.ToneCritical)
				}),
			)
		}
		children = append(children,
			layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				unlockLabel := "Unlock Vault"
				if s.busy.Load() {
					unlockLabel = "Deriving Key..."
				}
				return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return startButton(gtx, th, &s.unlockBtn, unlockLabel, true, s.busy.Load())
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return startButton(gtx, th, &s.cancelUnlockBtn, "Cancel", false, s.busy.Load())
					}),
				)
			}),
		)
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
	})
	call := macro.Stop()

	rect := image.Rect(0, 0, max(dims.Size.X, gtx.Constraints.Max.X), dims.Size.Y)
	rr := clip.UniformRRect(rect, rad)
	paint.FillShape(gtx.Ops, bg, rr.Op(gtx.Ops))
	paint.FillShape(gtx.Ops, border, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1.5}.Op())
	call.Add(gtx.Ops)
	return layout.Dimensions{Size: rect.Max}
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

			return components.Card(mgtx, th, title, func(gtx layout.Context) layout.Dimensions {
				children := []layout.FlexChild{
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								return styledEditor(gtx, th, &s.modalPassEd, "New vault passphrase")
							}),
							layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return startButton(gtx, th, &s.showModalPassBtn, showLbl, false, false)
							}),
						)
					}),
					layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return styledEditor(gtx, th, &s.modalConfirmEd, "Confirm new passphrase")
					}),
					layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layoutStrengthBar(gtx, th, score, strengthLbl, strengthTone)
					}),
					layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						lbl := material.Body2(th.Mat, "Re-seals with fresh 32-byte salt + 12-byte nonce (AES-256-GCM, PBKDF2-SHA512 600k).")
						lbl.TextSize = unit.Sp(9.5)
						lbl.Color = th.Pal.TextSecondary
						return lbl.Layout(gtx)
					}),
				}
				if modalErr != "" {
					children = append(children,
						layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return statusBanner(gtx, th, modalErr, components.ToneCritical)
						}),
					)
				}
				children = append(children,
					layout.Rigid(layout.Spacer{Height: unit.Dp(12)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						applyLbl := "Apply & Save Vault"
						if s.busy.Load() {
							applyLbl = "Sealing Vault..."
						}
						return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return startButton(gtx, th, &s.modalApplyBtn, applyLbl, true, !canApply)
							}),
							layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return startButton(gtx, th, &s.modalCancelBtn, "Cancel", false, s.busy.Load())
							}),
						)
					}),
				)
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
			})
		}),
	)
}

func (s *StartScreen) triggerCreateProject(ctrl *app.Controller) {
	name := strings.TrimSpace(s.nameEd.Text())
	tmplID := startTemplates[s.selectedTemplate].ID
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
		s.statusMsg = "Creating project..."
	}
	s.mu.Unlock()
	ctrl.MarkDirty(app.DirtyLayout)

	go func() {
		defer s.busy.Store(false)
		var err error
		if target == 0 {
			slug := app.SlugifyProjectName(name)
			path := filepath.Join(s.projectsDir, slug+".aperture")
			err = ctrl.CreateNewProjectLocal(name, tmplID, path, encrypt, pass)
		} else {
			client := server.NewClient(srvURL)
			if strings.Contains(srvAuth, ":") {
				parts := strings.SplitN(srvAuth, ":", 2)
				_, err = client.Login(context.Background(), parts[0], parts[1])
			} else if srvAuth != "" {
				client.SetToken(srvAuth)
			}
			if err == nil {
				err = ctrl.CreateNewProjectRemote(context.Background(), client, name, tmplID, encrypt, pass)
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
		s.unlockErr = ""
		s.mu.Unlock()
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
	if s.unlockTarget == nil {
		s.mu.Unlock()
		return
	}
	targetPath := s.unlockTarget.Path
	s.unlockErr = ""
	s.mu.Unlock()

	pass := s.unlockPassEd.Text()
	// Wipe Gio password editor immediately after submit.
	s.unlockPassEd.SetText("")

	if strings.TrimSpace(pass) == "" {
		s.mu.Lock()
		s.unlockErr = "Enter the vault passphrase."
		s.mu.Unlock()
		return
	}

	s.busy.Store(true)
	ctrl.MarkDirty(app.DirtyLayout)

	go func() {
		defer s.busy.Store(false)
		err := ctrl.OpenLocalProject(targetPath, pass)
		s.mu.Lock()
		if err != nil {
			if errors.Is(err, storage.ErrVaultAuthFailed) {
				s.unlockErr = "Incorrect password or tampered file"
			} else {
				s.unlockErr = err.Error()
			}
		} else {
			s.unlockTarget = nil
			s.unlockErr = ""
		}
		s.mu.Unlock()
		ctrl.MarkDirty(app.DirtyLayout)
	}()
}

func fieldLabel(gtx layout.Context, th *theme.Theme, text string) layout.Dimensions {
	lbl := material.Body2(th.Mat, text)
	lbl.TextSize = unit.Sp(10.5)
	lbl.Font.Weight = font.SemiBold
	lbl.Color = th.Pal.TextSecondary
	return layout.Inset{Bottom: unit.Dp(5)}.Layout(gtx, lbl.Layout)
}

func styledEditor(gtx layout.Context, th *theme.Theme, ed *widget.Editor, hint string) layout.Dimensions {
	bg := th.Pal.BgCanvas
	border := th.Pal.BorderSubtle
	if gtx.Focused(ed) {
		border = th.Pal.AccentPrimary
	}
	rad := gtx.Dp(unit.Dp(5))

	macro := op.Record(gtx.Ops)
	dims := layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10), Top: unit.Dp(7), Bottom: unit.Dp(7)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		e := material.Editor(th.Mat, ed, hint)
		e.TextSize = unit.Sp(11.5)
		e.Color = th.Pal.TextPrimary
		e.HintColor = th.Pal.TextMuted
		return e.Layout(gtx)
	})
	call := macro.Stop()

	rect := image.Rect(0, 0, max(dims.Size.X, gtx.Constraints.Max.X), dims.Size.Y)
	rr := clip.UniformRRect(rect, rad)
	paint.FillShape(gtx.Ops, bg, rr.Op(gtx.Ops))
	paint.FillShape(gtx.Ops, border, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())
	call.Add(gtx.Ops)
	return layout.Dimensions{Size: rect.Max}
}

func startButton(gtx layout.Context, th *theme.Theme, clk *widget.Clickable, label string, primary, disabled bool) layout.Dimensions {
	gtx.Constraints.Min.Y = 0
	return clk.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		bg := th.Pal.BgElevated
		fg := th.Pal.TextPrimary
		border := th.Pal.BorderStrong
		if primary {
			bg = th.Pal.AccentPrimary
			fg = color.NRGBA{R: 255, G: 255, B: 255, A: 255}
			border = th.Pal.AccentPrimary
		}
		if disabled {
			bg = th.Pal.BgPanel
			fg = th.Pal.TextMuted
			border = th.Pal.BorderSubtle
		}
		rad := gtx.Dp(unit.Dp(5))

		macro := op.Record(gtx.Ops)
		dims := layout.Inset{Left: unit.Dp(14), Right: unit.Dp(14), Top: unit.Dp(7), Bottom: unit.Dp(7)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			lbl := material.Body2(th.Mat, label)
			lbl.TextSize = unit.Sp(11)
			lbl.Font.Weight = font.SemiBold
			lbl.MaxLines = 1
			lbl.Color = fg
			return layout.Center.Layout(gtx, lbl.Layout)
		})
		call := macro.Stop()

		rect := image.Rect(0, 0, dims.Size.X, dims.Size.Y)
		rr := clip.UniformRRect(rect, rad)
		paint.FillShape(gtx.Ops, bg, rr.Op(gtx.Ops))
		paint.FillShape(gtx.Ops, border, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())
		call.Add(gtx.Ops)
		return dims
	})
}

func layoutStrengthBar(gtx layout.Context, th *theme.Theme, score int, label string, tone components.Tone) layout.Dimensions {
	_, fg := components.ToneColors(th, tone)
	barH := gtx.Dp(unit.Dp(4))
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
						paint.FillShape(gtx.Ops, col, clip.UniformRRect(image.Rect(0, 0, w, barH), barH/2).Op(gtx.Ops))
						return layout.Dimensions{Size: image.Pt(w, barH)}
					})
				}))
			}
			return layout.Flex{Axis: layout.Horizontal}.Layout(gtx, segs...)
		}),
		layout.Rigid(layout.Spacer{Width: unit.Dp(10)}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			lbl := material.Body2(th.Mat, label)
			lbl.TextSize = unit.Sp(9.5)
			lbl.Font.Weight = font.SemiBold
			lbl.Color = fg
			return lbl.Layout(gtx)
		}),
	)
}

func statusBanner(gtx layout.Context, th *theme.Theme, text string, tone components.Tone) layout.Dimensions {
	bg, fg := components.ToneColors(th, tone)
	borderCol := fg
	if th.Dark {
		switch tone {
		case components.ToneCritical:
			bg = color.NRGBA{R: 0x52, G: 0x1B, B: 0x1B, A: 0xFF}
			fg = color.NRGBA{R: 0xFE, G: 0xCA, B: 0xCA, A: 0xFF}
			borderCol = color.NRGBA{R: 0xDC, G: 0x52, B: 0x52, A: 0xFF}
		case components.ToneAccent:
			bg = color.NRGBA{R: 0x1D, G: 0x35, B: 0x57, A: 0xFF}
			fg = color.NRGBA{R: 0xBF, G: 0xDB, B: 0xFE, A: 0xFF}
			borderCol = th.Pal.AccentPrimary
		case components.ToneNominal:
			bg = color.NRGBA{R: 0x16, G: 0x3B, B: 0x26, A: 0xFF}
			fg = color.NRGBA{R: 0xBB, G: 0xF7, B: 0xD0, A: 0xFF}
			borderCol = th.Pal.StatusNominal
		}
	}
	rad := gtx.Dp(unit.Dp(5))
	return layout.Inset{Bottom: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		macro := op.Record(gtx.Ops)
		dims := layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10), Top: unit.Dp(7), Bottom: unit.Dp(7)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			lbl := material.Body2(th.Mat, text)
			lbl.TextSize = unit.Sp(10.5)
			lbl.Font.Weight = font.Medium
			lbl.Color = fg
			return lbl.Layout(gtx)
		})
		call := macro.Stop()

		rect := image.Rect(0, 0, max(dims.Size.X, gtx.Constraints.Max.X), dims.Size.Y)
		rr := clip.UniformRRect(rect, rad)
		paint.FillShape(gtx.Ops, bg, rr.Op(gtx.Ops))
		paint.FillShape(gtx.Ops, borderCol, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())
		call.Add(gtx.Ops)
		return layout.Dimensions{Size: rect.Max}
	})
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
