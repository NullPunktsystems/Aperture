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
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/Ingeniumware/aperture/internal/ui/app"
	"github.com/Ingeniumware/aperture/internal/ui/assets"
	"github.com/Ingeniumware/gongjang-core/pkg/ui/components"
	"github.com/Ingeniumware/gongjang-core/pkg/ui/theme"
	"github.com/Ingeniumware/gongjang-core/pkg/render/gpuvk"
	"github.com/Ingeniumware/aperture/pkg/server"
	"github.com/Ingeniumware/aperture/pkg/storage"
	"github.com/Ingeniumware/gongjang-core/pkg/units"
)

const (
	// StartSectionLocal displays the local .aperture project browser.
	StartSectionLocal = 0
	// StartSectionRemote displays the remote aperture-server vault & project browser.
	StartSectionRemote = 1
	// StartSectionQuickTest displays reference solver benchmarks for quick testing only.
	StartSectionQuickTest = 2
)

type quickTestRef struct {
	ID     string
	Name   string
	Regime string
	Notes  string
}

var quickTestRefs = []quickTestRef{
	{ID: "arrow-x1", Name: "The Arrow (Arrow-X1)", Regime: "Supersonic / VLO", Notes: "Cranked-arrow delta stealth interceptor"},
	{ID: "5thgen", Name: "5th-Gen Stealth", Regime: "Supersonic / VLO", Notes: "Low-RCS twin-tail fighter"},
	{ID: "ref3_f16", Name: "F-16 Agile", Regime: "Mach 2.0 Fighter", Notes: "Blended wing-body baseline"},
	{ID: "ref1_c172", Name: "Cessna 172", Regime: "Subsonic GA", Notes: "High-wing trainer"},
	{ID: "ref2_b747", Name: "Boeing 747", Regime: "Transonic Widebody", Notes: "4-engine heavy transport"},
	{ID: "ref4_hale", Name: "HALE UAV", Regime: "High-Altitude", Notes: "High-aspect endurance"},
}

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
		ref     quickTestRef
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
