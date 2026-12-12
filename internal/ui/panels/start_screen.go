package panels

import (
	"fmt"
	"gioui.org/f32"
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
	"github.com/NullPunktsystems/Aperture/internal/ui/assets"
	"github.com/NullPunktsystems/Aperture/internal/ui/manifest"
	"github.com/NullPunktsystems/Aperture/pkg/server"
	"github.com/NullPunktsystems/Aperture/pkg/storage"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"image"
	"strings"
	"sync"
	"sync/atomic"
	"unicode"
)

const (
	// StartSectionLocal displays the local .aperture project browser.
	StartSectionLocal = 0
	// StartSectionRemote displays the remote aperture-server vault & project browser.
	StartSectionRemote = 1
	// StartSectionQuickTest displays reference solver benchmarks for quick testing only.
	StartSectionQuickTest = 2
)

var quickTestRefs = manifest.StartScreenPresets()

// StartScreen renders Aperture's full-bleed industrial Project Manager and
// zero-knowledge encrypted vault unlock / creation workflow in native Gio.
type StartScreen struct {
	appIconOp   paint.ImageOp
	appIconSize image.Point

	// Retained form editors (never created inside Layout)
	nameEd         widget.Editor
	customPathEd   widget.Editor
	filterEd       widget.Editor
	serverURLEd    widget.Editor
	serverAuthEd   widget.Editor
	passEd         widget.Editor
	confirmEd      widget.Editor
	unlockPassEd   widget.Editor
	modalPassEd    widget.Editor
	modalConfirmEd widget.Editor

	// Retained interactive controls
	navClicks         [3]widget.Clickable
	narrowTabClicks   [3]widget.Clickable
	targetClicks      [2]widget.Clickable
	unitClicks        [2]widget.Clickable
	quickTestClicks   [8]widget.Clickable
	encryptCheck      widget.Bool
	newProjectBtn     widget.Clickable
	showPassBtn       widget.Clickable
	showUnlockPassBtn widget.Clickable
	showModalPassBtn  widget.Clickable
	createBtn         widget.Clickable
	blankWorkspaceBtn widget.Clickable
	themeBtn          widget.Clickable
	refreshBtn        widget.Clickable
	openCustomBtn     widget.Clickable
	connectRemoteBtn  widget.Clickable
	unlockBtn         widget.Clickable
	cancelUnlockBtn   widget.Clickable
	modalApplyBtn     widget.Clickable
	modalCancelBtn    widget.Clickable
	modalBackdropBtn  widget.Clickable
	emptyNewProjBtn   widget.Clickable
	emptyQuickTestBtn widget.Clickable

	projectList       widget.List
	remoteList        widget.List
	quickTestList     widget.List
	inspectorList     widget.List
	narrowList        widget.List
	rowClicks         []widget.Clickable
	remoteVaultClicks []widget.Clickable
	remoteProjClicks  []widget.Clickable

	// Navigation & form state
	activeSection      atomic.Int32 // 0=Local Projects, 1=Remote Server, 2=Quick Test
	storageTarget      int          // 0=Local .aperture, 1=Remote Server
	showPassword       bool
	showUnlockPassword bool
	showModalPassword  bool
	projectsDir        string
	ramGuardActive     bool

	mu              sync.Mutex
	localProjects   []app.LocalProjectEntry
	remoteVaults    []server.BlindVaultSummary
	remoteProjects  []server.ProjectSummary
	remoteConnected bool
	remoteErr       string
	remoteStatus    string
	quickTestErr    string
	unlockTarget    *app.LocalProjectEntry
	remoteUnlockID  string
	createErr       string
	unlockErr       string
	modalErr        string
	statusMsg       string
	busy            atomic.Bool
}

// NewStartScreen initializes the Start Screen and scans the local projects directory.
func NewStartScreen(projectsDir string) *StartScreen {
	if strings.TrimSpace(projectsDir) == "" {
		projectsDir = app.DefaultProjectsDir()
	}
	dumpable, dumpErr := storage.ProcessDumpable()
	s := &StartScreen{
		projectsDir:    projectsDir,
		ramGuardActive: dumpErr == nil && dumpable == 0,
		projectList:    widget.List{List: layout.List{Axis: layout.Vertical}},
		remoteList:     widget.List{List: layout.List{Axis: layout.Vertical}},
		quickTestList:  widget.List{List: layout.List{Axis: layout.Vertical}},
		inspectorList:  widget.List{List: layout.List{Axis: layout.Vertical}},
		narrowList:     widget.List{List: layout.List{Axis: layout.Vertical}},
	}
	s.nameEd.SingleLine = true
	s.nameEd.Submit = true
	s.customPathEd.SingleLine = true
	s.customPathEd.Submit = true
	s.filterEd.SingleLine = true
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
		s.rowClicks = append(s.rowClicks, make([]widget.Clickable, len(entries)-len(s.rowClicks))...)
	}
	s.mu.Unlock()
}

// SetActiveSection switches the active left-rail section (0=Local, 1=Remote, 2=Quick Test).
func (s *StartScreen) SetActiveSection(section int) {
	if section < StartSectionLocal || section > StartSectionQuickTest {
		section = StartSectionLocal
	}
	s.activeSection.Store(int32(section))
}

// SetEncryptEnabled configures the Zero-Knowledge AES-256-GCM toggle.
func (s *StartScreen) SetEncryptEnabled(on bool) {
	s.encryptCheck.Value = on
}

// SetProjectName sets the New Project name editor text.
func (s *StartScreen) SetProjectName(name string) {
	s.nameEd.SetText(name)
}

// SetDraftPasswords populates the New Project password editors.
func (s *StartScreen) SetDraftPasswords(pass, confirm string) {
	s.passEd.SetText(pass)
	s.confirmEd.SetText(confirm)
}

// SelectUnlockTarget opens the docked Vault Unlock Strip for entry.
func (s *StartScreen) SelectUnlockTarget(entry app.LocalProjectEntry, errMsg string) {
	cp := entry
	s.mu.Lock()
	s.unlockTarget = &cp
	s.remoteUnlockID = ""
	s.unlockErr = errMsg
	s.mu.Unlock()
	s.activeSection.Store(StartSectionLocal)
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

// HasDraftText reports whether any cleared form or secret editor still holds text.
func (s *StartScreen) HasDraftText() bool {
	return s.passEd.Text() != "" ||
		s.confirmEd.Text() != "" ||
		s.unlockPassEd.Text() != "" ||
		s.modalPassEd.Text() != "" ||
		s.modalConfirmEd.Text() != "" ||
		s.serverAuthEd.Text() != "" ||
		s.nameEd.Text() != "" ||
		s.customPathEd.Text() != ""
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
		return 3, "Strong", components.ToneNeutral
	default:
		return 4, "Very Strong", components.ToneNeutral
	}
}

// Layout renders the full-bleed 3-zone industrial Aperture Project Manager.
func (s *StartScreen) Layout(gtx layout.Context, th *theme.Theme, ctrl *app.Controller) layout.Dimensions {
	paint.FillShape(gtx.Ops, th.Pal.BgPanel, clip.Rect{Max: gtx.Constraints.Max}.Op())

	openCustom := false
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
		if p := strings.TrimSpace(s.customPathEd.Text()); p != "" {
			s.openOrPromptLocalPath(ctrl, p)
		}
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return s.layoutTitleBar(gtx, th, ctrl)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return s.layoutToolStrip(gtx, th, ctrl)
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return s.layoutSplitBody(gtx, th, ctrl)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return s.layoutStatusBar(gtx, th, ctrl)
		}),
	)
}

func (s *StartScreen) layoutTitleBar(gtx layout.Context, th *theme.Theme, ctrl *app.Controller) layout.Dimensions {
	barH := gtx.Dp(unit.Dp(38))
	totalW := gtx.Constraints.Max.X
	paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect{Max: image.Pt(totalW, barH)}.Op())
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{
		Min: image.Pt(0, barH-1),
		Max: image.Pt(totalW, barH),
	}.Op())

	hgtx := gtx
	hgtx.Constraints = layout.Exact(image.Pt(totalW, barH))

	themeLabel := "Light"
	if !th.Dark {
		themeLabel = "Dark"
	}

	for s.themeBtn.Clicked(gtx) {
		th.ToggleTheme()
		ctrl.MarkDirty(app.DirtyTheme)
	}
	for s.blankWorkspaceBtn.Clicked(gtx) {
		if err := ctrl.LoadReferenceAircraft("blank"); err != nil {
			s.mu.Lock()
			s.createErr = fmt.Sprintf("Failed to open blank workspace: %v", err)
			s.mu.Unlock()
			ctrl.MarkDirty(app.DirtyLayout)
		} else {
			s.ClearPasswordEditors()
			ctrl.SetStartScreenOpen(false)
			ctrl.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
		}
	}

	return layout.Inset{Left: unit.Dp(12), Right: unit.Dp(12)}.Layout(hgtx, func(gtx layout.Context) layout.Dimensions {
		return layout.W.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min = image.Pt(gtx.Constraints.Max.X, 0)
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					iconPx := gtx.Dp(unit.Dp(22))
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
				layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					lbl := material.Body2(th.Mat, "APERTURE")
					lbl.TextSize = unit.Sp(15)
					lbl.Font.Weight = font.Bold
					lbl.MaxLines = 1
					lbl.Color = th.Pal.TextPrimary
					return lbl.Layout(gtx)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						sz := image.Pt(1, gtx.Dp(unit.Dp(18)))
						paint.FillShape(gtx.Ops, th.Pal.BorderStrong, clip.Rect{Max: sz}.Op())
						return layout.Dimensions{Size: sz}
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					lbl := material.Body2(th.Mat, "Project Manager")
					lbl.TextSize = unit.Sp(13)
					lbl.MaxLines = 1
					lbl.Color = th.Pal.TextSecondary
					return lbl.Layout(gtx)
				}),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, 0)}
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return industrialButton(gtx, th, &s.themeBtn, themeLabel, false, false, 30)
				}),
				layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return industrialButton(gtx, th, &s.blankWorkspaceBtn, "Open Blank Workspace", false, false, 30)
				}),
			)
		})
	})
}

func (s *StartScreen) layoutToolStrip(gtx layout.Context, th *theme.Theme, ctrl *app.Controller) layout.Dimensions {
	barH := gtx.Dp(unit.Dp(44))
	totalW := gtx.Constraints.Max.X
	paint.FillShape(gtx.Ops, th.Pal.BgPanel, clip.Rect{Max: image.Pt(totalW, barH)}.Op())
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{
		Min: image.Pt(0, barH-1),
		Max: image.Pt(totalW, barH),
	}.Op())

	for s.newProjectBtn.Clicked(gtx) {
		gtx.Execute(key.FocusCmd{Tag: &s.nameEd})
	}
	for s.openCustomBtn.Clicked(gtx) {
		if p := strings.TrimSpace(s.customPathEd.Text()); p != "" && !s.busy.Load() {
			s.openOrPromptLocalPath(ctrl, p)
		}
	}
	for s.refreshBtn.Clicked(gtx) {
		if int(s.activeSection.Load()) == StartSectionRemote {
			s.triggerConnectRemote(ctrl)
		} else {
			s.RefreshProjects()
		}
	}

	tgtx := gtx
	tgtx.Constraints = layout.Exact(image.Pt(totalW, barH))

	winDp := float32(totalW) / max(gtx.Metric.PxPerDp, 1)
	pathW := gtx.Dp(unit.Dp(320))
	filterW := gtx.Dp(unit.Dp(220))
	if winDp < 760 {
		pathW = gtx.Dp(unit.Dp(130))
		filterW = gtx.Dp(unit.Dp(110))
	} else if winDp < 1024 {
		pathW = gtx.Dp(unit.Dp(200))
		filterW = gtx.Dp(unit.Dp(150))
	}

	return layout.Inset{Left: unit.Dp(12), Right: unit.Dp(12)}.Layout(tgtx, func(gtx layout.Context) layout.Dimensions {
		return layout.W.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min = image.Pt(gtx.Constraints.Max.X, 0)
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return industrialButton(gtx, th, &s.newProjectBtn, "+ New Project", false, false, 32)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return components.ToolSep(gtx, th)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					egtx := gtx
					egtx.Constraints.Min.X = pathW
					egtx.Constraints.Max.X = pathW
					return industrialInput(egtx, th, &s.customPathEd, "Open Path... (.aperture)", 32)
				}),
				layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return industrialButton(gtx, th, &s.openCustomBtn, "Open", false, false, 32)
				}),
				layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return industrialButton(gtx, th, &s.refreshBtn, "Refresh", false, false, 32)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return components.ToolSep(gtx, th)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					egtx := gtx
					egtx.Constraints.Min.X = filterW
					egtx.Constraints.Max.X = filterW
					return industrialInput(egtx, th, &s.filterEd, "Filter projects...", 32)
				}),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, 0)}
				}),
			)
		})
	})
}

func (s *StartScreen) layoutSplitBody(gtx layout.Context, th *theme.Theme, ctrl *app.Controller) layout.Dimensions {
	availW := gtx.Constraints.Max.X
	winDp := float32(availW) / max(gtx.Metric.PxPerDp, 1)

	if winDp < 900 {
		return s.layoutNarrowBody(gtx, th, ctrl)
	}

	leftDp := 240
	rightDp := 440
	if winDp < 1200 {
		leftDp = 210
		rightDp = 380
	}
	leftPx := gtx.Dp(unit.Dp(leftDp))
	rightPx := gtx.Dp(unit.Dp(rightDp))

	return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			lgtx := gtx
			lgtx.Constraints.Min.X = leftPx
			lgtx.Constraints.Max.X = leftPx
			return s.layoutLeftRail(lgtx, th)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return drawVHairline(gtx, th)
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return s.layoutCenterExplorer(gtx, th, ctrl)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return drawVHairline(gtx, th)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			rgtx := gtx
			rgtx.Constraints.Min.X = rightPx
			rgtx.Constraints.Max.X = rightPx
			return s.layoutNewProjectInspector(rgtx, th, ctrl)
		}),
	)
}

func (s *StartScreen) layoutNarrowBody(gtx layout.Context, th *theme.Theme, ctrl *app.Controller) layout.Dimensions {
	tabs := []string{"Local Projects", "Remote Server", "Quick Test"}
	active := int(s.activeSection.Load())
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.DocTabBar(gtx, th, tabs, active, s.narrowTabClicks[:], func(idx int) {
				s.SetActiveSection(idx)
				ctrl.MarkDirty(app.DirtyLayout)
			})
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return s.narrowList.Layout(gtx, 2, func(gtx layout.Context, idx int) layout.Dimensions {
				if idx == 0 {
					egtx := gtx
					egtx.Constraints.Min.Y = gtx.Dp(unit.Dp(260))
					egtx.Constraints.Max.Y = gtx.Dp(unit.Dp(360))
					return s.layoutCenterExplorer(egtx, th, ctrl)
				}
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return drawHHairline(gtx, th)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return s.layoutNewProjectInspectorInline(gtx, th, ctrl)
					}),
				)
			})
		}),
	)
}

func (s *StartScreen) layoutLeftRail(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	paint.FillShape(gtx.Ops, th.Pal.BgPanel, clip.Rect{Max: gtx.Constraints.Max}.Op())

	s.mu.Lock()
	localCount := len(s.localProjects)
	remoteCount := len(s.remoteVaults) + len(s.remoteProjects)
	remoteConn := s.remoteConnected
	s.mu.Unlock()

	active := int(s.activeSection.Load())
	remoteMeta := "—"
	if remoteConn {
		remoteMeta = fmt.Sprintf("%d", remoteCount)
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.DockHeader(gtx, th, "Explorer", nil)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return s.layoutRailItem(gtx, th, &s.navClicks[StartSectionLocal], "Local Projects", fmt.Sprintf("%d", localCount), active == StartSectionLocal, func() {
				s.SetActiveSection(StartSectionLocal)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return s.layoutRailItem(gtx, th, &s.navClicks[StartSectionRemote], "Remote Server", remoteMeta, active == StartSectionRemote, func() {
				s.SetActiveSection(StartSectionRemote)
			})
		}),
		layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return s.layoutRailDividerHeader(gtx, th, "DIAGNOSTICS / QUICK TEST")
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return s.layoutRailItem(gtx, th, &s.navClicks[StartSectionQuickTest], "Quick Test", fmt.Sprintf("%d", len(quickTestRefs)), active == StartSectionQuickTest, func() {
				s.SetActiveSection(StartSectionQuickTest)
			})
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.Dimensions{Size: gtx.Constraints.Max}
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return s.layoutRailEnvFooter(gtx, th)
		}),
	)
}

func (s *StartScreen) layoutRailItem(
	gtx layout.Context,
	th *theme.Theme,
	clk *widget.Clickable,
	label, meta string,
	active bool,
	onClick func(),
) layout.Dimensions {
	for clk.Clicked(gtx) {
		if onClick != nil {
			onClick()
		}
	}
	h := gtx.Dp(unit.Dp(36))
	w := gtx.Constraints.Max.X

	return clk.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		rect := image.Rect(0, 0, w, h)
		if active {
			paint.FillShape(gtx.Ops, th.Pal.BgSelection, clip.Rect(rect).Op())
			paint.FillShape(gtx.Ops, th.Pal.AccentPrimary, clip.Rect{Max: image.Pt(3, h)}.Op())
		} else if clk.Hovered() {
			paint.FillShape(gtx.Ops, th.Pal.BgHover, clip.Rect(rect).Op())
		}

		rgtx := gtx
		rgtx.Constraints = layout.Exact(rect.Max)
		layout.Inset{Left: unit.Dp(12), Right: unit.Dp(10)}.Layout(rgtx, func(gtx layout.Context) layout.Dimensions {
			return layout.W.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min = image.Pt(gtx.Constraints.Max.X, 0)
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						lbl := material.Body2(th.Mat, label)
						lbl.TextSize = unit.Sp(13)
						lbl.MaxLines = 1
						if active {
							lbl.Font.Weight = font.SemiBold
							lbl.Color = th.Pal.TextPrimary
						} else {
							lbl.Color = th.Pal.TextSecondary
						}
						return lbl.Layout(gtx)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if meta == "" {
							return layout.Dimensions{}
						}
						lbl := material.Body2(th.Mat, meta)
						lbl.TextSize = unit.Sp(12)
						lbl.MaxLines = 1
						lbl.Color = th.Pal.TextSecondary
						return lbl.Layout(gtx)
					}),
				)
			})
		})
		return layout.Dimensions{Size: rect.Max}
	})
}

func (s *StartScreen) layoutRailDividerHeader(gtx layout.Context, th *theme.Theme, title string) layout.Dimensions {
	h := gtx.Dp(unit.Dp(28))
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
			lbl.Color = th.Pal.TextSecondary
			return lbl.Layout(gtx)
		})
	})
	return layout.Dimensions{Size: image.Pt(w, h)}
}

func (s *StartScreen) layoutRailEnvFooter(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	dirLeaf := shortDirLeaf(s.projectsDir, 15)
	ramVal := "Inactive"
	ramCol := th.Pal.StatusCaution
	if s.ramGuardActive {
		ramVal = "Active"
		ramCol = th.Pal.TextSecondary
	}
	return layout.Inset{Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return s.layoutRailDividerHeader(gtx, th, "ENVIRONMENT")
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return s.layoutEnvTextRow(gtx, th, "Projects Dir", dirLeaf, false)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return s.layoutEnvTextRow(gtx, th, "Vault Format", "APTVLT01", true)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return s.layoutEnvStatusRow(gtx, th, "RAM Guard", ramVal, ramCol, false)
			}),
		)
	})
}

func (s *StartScreen) layoutEnvTextRow(gtx layout.Context, th *theme.Theme, label, val string, even bool) layout.Dimensions {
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
				lbl := material.Body2(th.Mat, val)
				lbl.TextSize = unit.Sp(12)
				lbl.MaxLines = 1
				lbl.Color = th.Pal.TextPrimary
				return lbl.Layout(gtx)
			})
		})
		off.Pop()
	}
	return layout.Dimensions{Size: image.Pt(w, h)}
}
