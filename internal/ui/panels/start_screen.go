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

	"github.com/cinderflaer/aperture/internal/ui/app"
	"github.com/cinderflaer/aperture/internal/ui/assets"
	"github.com/cinderflaer/aperture/internal/ui/components"
	"github.com/cinderflaer/aperture/internal/ui/theme"
	"github.com/cinderflaer/aperture/pkg/server"
	"github.com/cinderflaer/aperture/pkg/storage"
	"github.com/cinderflaer/aperture/pkg/units"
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
	quickTestClicks   [5]widget.Clickable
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

	projectList        widget.List
	remoteList         widget.List
	quickTestList      widget.List
	inspectorList      widget.List
	narrowList         widget.List
	rowClicks          []widget.Clickable
	remoteVaultClicks  []widget.Clickable
	remoteProjClicks   []widget.Clickable

	// Navigation & form state
	activeSection      int // 0=Local Projects, 1=Remote Server, 2=Quick Test
	storageTarget      int // 0=Local .aperture, 1=Remote Server
	showPassword       bool
	showUnlockPassword bool
	showModalPassword  bool
	projectsDir        string

	mu              sync.Mutex
	localProjects   []app.LocalProjectEntry
	remoteVaults    []server.BlindVaultSummary
	remoteProjects  []server.ProjectSummary
	remoteConnected bool
	remoteErr       string
	remoteStatus    string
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
	s := &StartScreen{
		projectsDir:   projectsDir,
		projectList:   widget.List{List: layout.List{Axis: layout.Vertical}},
		remoteList:    widget.List{List: layout.List{Axis: layout.Vertical}},
		quickTestList: widget.List{List: layout.List{Axis: layout.Vertical}},
		inspectorList: widget.List{List: layout.List{Axis: layout.Vertical}},
		narrowList:    widget.List{List: layout.List{Axis: layout.Vertical}},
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
		s.rowClicks = make([]widget.Clickable, len(entries))
	}
	s.mu.Unlock()
}

// SetActiveSection switches the active left-rail section (0=Local, 1=Remote, 2=Quick Test).
func (s *StartScreen) SetActiveSection(section int) {
	if section < StartSectionLocal || section > StartSectionQuickTest {
		section = StartSectionLocal
	}
	s.activeSection = section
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

// Layout renders the full-bleed 3-zone industrial Aperture Project Manager.
func (s *StartScreen) Layout(gtx layout.Context, th *theme.Theme, ctrl *app.Controller) layout.Dimensions {
	paint.FillShape(gtx.Ops, th.Pal.BgPanel, clip.Rect{Max: gtx.Constraints.Max}.Op())

	// Drain toolbar / submit events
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
		// Row 1: 24dp Industrial Title Bar
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return s.layoutTitleBar(gtx, th, ctrl)
		}),
		// Row 2: 28dp Docked Action Tool Strip
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return s.layoutToolStrip(gtx, th, ctrl)
		}),
		// Row 3: Full-Bleed 3-Zone Docked Split Body
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return s.layoutSplitBody(gtx, th, ctrl)
		}),
		// Row 4: 22dp Hairline Status Bar
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return s.layoutStatusBar(gtx, th)
		}),
	)
}

func (s *StartScreen) layoutTitleBar(gtx layout.Context, th *theme.Theme, ctrl *app.Controller) layout.Dimensions {
	barH := gtx.Dp(unit.Dp(24))
	totalW := gtx.Constraints.Max.X
	paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect{Max: image.Pt(totalW, barH)}.Op())
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{
		Min: image.Pt(0, barH-1),
		Max: image.Pt(totalW, barH),
	}.Op())

	hgtx := gtx
	hgtx.Constraints.Min = image.Pt(totalW, 0)
	hgtx.Constraints.Max = image.Pt(totalW, barH)

	themeLabel := "Light"
	if !th.Dark {
		themeLabel = "Dark"
	}

	return layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6)}.Layout(hgtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Dimensions{Size: image.Pt(0, barH)}
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				iconPx := gtx.Dp(unit.Dp(16))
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
			layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(th.Mat, "APERTURE")
				lbl.TextSize = unit.Sp(10.5)
				lbl.Font.Weight = font.Bold
				lbl.MaxLines = 1
				lbl.Color = th.Pal.TextPrimary
				return lbl.Layout(gtx)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					sz := image.Pt(1, gtx.Dp(unit.Dp(13)))
					paint.FillShape(gtx.Ops, th.Pal.BorderStrong, clip.Rect{Max: sz}.Op())
					return layout.Dimensions{Size: sz}
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(th.Mat, "Project Manager")
				lbl.TextSize = unit.Sp(10.5)
				lbl.MaxLines = 1
				lbl.Color = th.Pal.TextSecondary
				return lbl.Layout(gtx)
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, 0)}
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.ToolButton(gtx, th, &s.themeBtn, themeLabel, false, func() {
					th.ToggleTheme()
					ctrl.MarkDirty(app.DirtyTheme)
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.ToolSep(gtx, th)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.ToolButton(gtx, th, &s.blankWorkspaceBtn, "Open Blank Workspace", false, func() {
					s.ClearPasswordEditors()
					_ = ctrl.LoadReferenceAircraft("blank")
					ctrl.SetStartScreenOpen(false)
					ctrl.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
				})
			}),
		)
	})
}

func (s *StartScreen) layoutToolStrip(gtx layout.Context, th *theme.Theme, ctrl *app.Controller) layout.Dimensions {
	barH := gtx.Dp(unit.Dp(28))
	totalW := gtx.Constraints.Max.X
	paint.FillShape(gtx.Ops, th.Pal.BgPanel, clip.Rect{Max: image.Pt(totalW, barH)}.Op())
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{
		Min: image.Pt(0, barH-1),
		Max: image.Pt(totalW, barH),
	}.Op())

	tgtx := gtx
	tgtx.Constraints.Min = image.Pt(totalW, 0)
	tgtx.Constraints.Max = image.Pt(totalW, barH)

	winDp := float32(totalW) / max(gtx.Metric.PxPerDp, 1)
	pathW := gtx.Dp(unit.Dp(240))
	filterW := gtx.Dp(unit.Dp(180))
	if winDp < 900 {
		pathW = gtx.Dp(unit.Dp(150))
		filterW = gtx.Dp(unit.Dp(110))
	}

	return layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6)}.Layout(tgtx, func(gtx layout.Context) layout.Dimensions {
		children := []layout.FlexChild{
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Dimensions{Size: image.Pt(0, barH)}
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.ToolButton(gtx, th, &s.newProjectBtn, "+ New Project", false, func() {
					gtx.Execute(key.FocusCmd{Tag: &s.nameEd})
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.ToolSep(gtx, th)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				egtx := gtx
				egtx.Constraints.Min.X = pathW
				egtx.Constraints.Max.X = pathW
				return industrialInput(egtx, th, &s.customPathEd, "Open Path... (.aperture)", 21)
			}),
			layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.ToolButton(gtx, th, &s.openCustomBtn, "Open", false, func() {
					if p := strings.TrimSpace(s.customPathEd.Text()); p != "" && !s.busy.Load() {
						s.openOrPromptLocalPath(ctrl, p)
					}
				})
			}),
			layout.Rigid(layout.Spacer{Width: unit.Dp(2)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.ToolButton(gtx, th, &s.refreshBtn, "Refresh", false, func() {
					if s.activeSection == StartSectionRemote {
						s.triggerConnectRemote(ctrl)
					} else {
						s.RefreshProjects()
					}
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.ToolSep(gtx, th)
			}),
		}

		if winDp >= 720 {
			children = append(children,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					egtx := gtx
					egtx.Constraints.Min.X = filterW
					egtx.Constraints.Max.X = filterW
					return industrialInput(egtx, th, &s.filterEd, "Filter projects...", 21)
				}),
			)
		}

		children = append(children, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, 0)}
		}))

		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, children...)
	})
}

func (s *StartScreen) layoutSplitBody(gtx layout.Context, th *theme.Theme, ctrl *app.Controller) layout.Dimensions {
	availW := gtx.Constraints.Max.X
	winDp := float32(availW) / max(gtx.Metric.PxPerDp, 1)

	if winDp < 900 {
		return s.layoutNarrowBody(gtx, th, ctrl)
	}

	leftDp := 200
	rightDp := 380
	if winDp < 1160 {
		leftDp = 180
		rightDp = 340
	}
	leftPx := gtx.Dp(unit.Dp(leftDp))
	rightPx := gtx.Dp(unit.Dp(rightDp))

	return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
		// Zone 1: Left Navigation Rail
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			lgtx := gtx
			lgtx.Constraints.Min.X = leftPx
			lgtx.Constraints.Max.X = leftPx
			return s.layoutLeftRail(lgtx, th)
		}),
		// 1px vertical hairline
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return drawVHairline(gtx, th)
		}),
		// Zone 2: Center Explorer Pane
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return s.layoutCenterExplorer(gtx, th, ctrl)
		}),
		// 1px vertical hairline
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return drawVHairline(gtx, th)
		}),
		// Zone 3: Right Docked New Project Inspector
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
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.DocTabBar(gtx, th, tabs, s.activeSection, s.narrowTabClicks[:], func(idx int) {
				s.activeSection = idx
				ctrl.MarkDirty(app.DirtyLayout)
			})
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return s.narrowList.Layout(gtx, 2, func(gtx layout.Context, idx int) layout.Dimensions {
				if idx == 0 {
					egtx := gtx
					egtx.Constraints.Min.Y = gtx.Dp(unit.Dp(280))
					egtx.Constraints.Max.Y = gtx.Dp(unit.Dp(380))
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

	remoteMeta := "—"
	if remoteConn {
		remoteMeta = fmt.Sprintf("%d", remoteCount)
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.DockHeader(gtx, th, "Explorer", nil)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return s.layoutRailItem(gtx, th, &s.navClicks[StartSectionLocal], "Local Projects", fmt.Sprintf("%d", localCount), s.activeSection == StartSectionLocal, func() {
				s.activeSection = StartSectionLocal
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return s.layoutRailItem(gtx, th, &s.navClicks[StartSectionRemote], "Remote Server", remoteMeta, s.activeSection == StartSectionRemote, func() {
				s.activeSection = StartSectionRemote
			})
		}),
		layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return s.layoutRailDividerHeader(gtx, th, "DIAGNOSTICS / QUICK TEST")
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return s.layoutRailItem(gtx, th, &s.navClicks[StartSectionQuickTest], "Quick Test", fmt.Sprintf("%d", len(quickTestRefs)), s.activeSection == StartSectionQuickTest, func() {
				s.activeSection = StartSectionQuickTest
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
	h := gtx.Dp(unit.Dp(26))
	w := gtx.Constraints.Max.X

	return clk.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		rect := image.Rect(0, 0, w, h)
		if active {
			paint.FillShape(gtx.Ops, th.Pal.BgSelection, clip.Rect(rect).Op())
			paint.FillShape(gtx.Ops, th.Pal.AccentPrimary, clip.Rect{Max: image.Pt(2, h)}.Op())
		} else if clk.Hovered() {
			paint.FillShape(gtx.Ops, th.Pal.BgHover, clip.Rect(rect).Op())
		}

		rgtx := gtx
		rgtx.Constraints = layout.Exact(rect.Max)
		layout.Inset{Left: unit.Dp(10), Right: unit.Dp(8)}.Layout(rgtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					lbl := material.Body2(th.Mat, label)
					lbl.TextSize = unit.Sp(10.5)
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
					lbl.TextSize = unit.Sp(9.5)
					lbl.MaxLines = 1
					lbl.Color = th.Pal.TextMuted
					return lbl.Layout(gtx)
				}),
			)
		})
		return layout.Dimensions{Size: rect.Max}
	})
}

func (s *StartScreen) layoutRailDividerHeader(gtx layout.Context, th *theme.Theme, title string) layout.Dimensions {
	h := gtx.Dp(unit.Dp(20))
	w := gtx.Constraints.Max.X
	paint.FillShape(gtx.Ops, th.Pal.BgCategory, clip.Rect{Max: image.Pt(w, h)}.Op())
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Max: image.Pt(w, 1)}.Op())
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, h-1), Max: image.Pt(w, h)}.Op())

	rgtx := gtx
	rgtx.Constraints = layout.Exact(image.Pt(w, h))
	layout.Inset{Left: unit.Dp(8), Right: unit.Dp(6)}.Layout(rgtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(th.Mat, title)
				lbl.TextSize = unit.Sp(8.5)
				lbl.Font.Weight = font.SemiBold
				lbl.MaxLines = 1
				lbl.Color = th.Pal.TextMuted
				return lbl.Layout(gtx)
			}),
		)
	})
	return layout.Dimensions{Size: image.Pt(w, h)}
}

func (s *StartScreen) layoutRailEnvFooter(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	shortDir := shortenPath(s.projectsDir, 22)
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return s.layoutRailDividerHeader(gtx, th, "ENVIRONMENT")
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Projects Dir", shortDir, false)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Vault Format", "APTVLT01", true)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return s.layoutEnvStatusRow(gtx, th, "RAM Guard", "Active", th.Pal.StatusNominal, false)
		}),
	)
}

func (s *StartScreen) layoutEnvStatusRow(gtx layout.Context, th *theme.Theme, label, val string, col color.NRGBA, even bool) layout.Dimensions {
	h := gtx.Dp(unit.Dp(22))
	w := gtx.Constraints.Max.X
	bg := th.Pal.BgPanel
	if even {
		bg = th.Pal.BgRowAlt
	}
	paint.FillShape(gtx.Ops, bg, clip.Rect{Max: image.Pt(w, h)}.Op())
	labelW := int(float32(w) * 0.48)
	valW := max(0, w-labelW-1)
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(labelW, 0), Max: image.Pt(labelW+1, h)}.Op())
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, h-1), Max: image.Pt(w, h)}.Op())

	lgtx := gtx
	lgtx.Constraints = layout.Exact(image.Pt(labelW, h))
	layout.Inset{Left: unit.Dp(8), Right: unit.Dp(4)}.Layout(lgtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(th.Mat, label)
				lbl.TextSize = unit.Sp(10)
				lbl.MaxLines = 1
				lbl.Color = th.Pal.TextSecondary
				return lbl.Layout(gtx)
			}),
		)
	})

	if valW > 0 {
		off := op.Offset(image.Pt(labelW+1, 0)).Push(gtx.Ops)
		vgtx := gtx
		vgtx.Constraints = layout.Exact(image.Pt(valW, h))
		dotSz := gtx.Dp(unit.Dp(6))
		layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6)}.Layout(vgtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					rect := image.Rect(0, 0, dotSz, dotSz)
					paint.FillShape(gtx.Ops, col, clip.Rect(rect).Op())
					return layout.Dimensions{Size: rect.Max}
				}),
				layout.Rigid(layout.Spacer{Width: unit.Dp(5)}.Layout),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					lbl := material.Body2(th.Mat, val)
					lbl.TextSize = unit.Sp(10)
					lbl.Font.Weight = font.SemiBold
					lbl.MaxLines = 1
					lbl.Color = col
					return lbl.Layout(gtx)
				}),
			)
		})
		off.Pop()
	}
	return layout.Dimensions{Size: image.Pt(w, h)}
}

func (s *StartScreen) layoutCenterExplorer(gtx layout.Context, th *theme.Theme, ctrl *app.Controller) layout.Dimensions {
	paint.FillShape(gtx.Ops, th.Pal.BgCanvas, clip.Rect{Max: gtx.Constraints.Max}.Op())

	switch s.activeSection {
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
	weights := []float32{0.25, 0.13, 0.11, 0.18, 0.33}

	children := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.DockHeader(gtx, th, "Local Projects", func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(th.Mat, shortenPath(s.projectsDir, 44))
				lbl.TextSize = unit.Sp(9.5)
				lbl.MaxLines = 1
				lbl.Color = th.Pal.TextMuted
				return lbl.Layout(gtx)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layoutTableHeader(gtx, th, headers, weights)
		}),
	}

	if len(filtered) == 0 {
		children = append(children, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			msg := fmt.Sprintf("No .aperture projects in %s — create one in the New Project inspector or open an existing path above.", s.projectsDir)
			if filter != "" {
				msg = fmt.Sprintf("No local projects match %q — clear the filter or refresh.", filter)
			}
			return layoutTableEmptyRow(gtx, th, msg)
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

	rowH := gtx.Dp(unit.Dp(26))
	totalW := gtx.Constraints.Max.X
	colWidths := computeColWidths(totalW, weights)

	return clk.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		bg := th.Pal.BgPanel
		if idx%2 == 1 {
			bg = th.Pal.BgRowAlt
		}
		if selected {
			bg = th.Pal.BgSelection
		} else if clk.Hovered() {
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
						switch cIdx {
						case 0:
							lbl := material.Body2(th.Mat, ent.Name)
							lbl.TextSize = unit.Sp(10.5)
							lbl.Font.Weight = font.SemiBold
							lbl.MaxLines = 1
							lbl.Color = th.Pal.TextPrimary
							return lbl.Layout(gtx)
						case 1:
							if ent.Encrypted {
								return industrialBadge(gtx, th, "LOCKED", components.ToneCaution)
							}
							return industrialBadge(gtx, th, "OPEN", components.ToneNominal)
						case 2:
							lbl := material.Body2(th.Mat, formatBytes(ent.SizeBytes))
							lbl.TextSize = unit.Sp(10)
							lbl.MaxLines = 1
							lbl.Color = th.Pal.TextSecondary
							return lbl.Layout(gtx)
						case 3:
							lbl := material.Body2(th.Mat, ent.ModTime.Format("2006-01-02 15:04"))
							lbl.TextSize = unit.Sp(10)
							lbl.MaxLines = 1
							lbl.Color = th.Pal.TextSecondary
							return lbl.Layout(gtx)
						default:
							lbl := material.Body2(th.Mat, ent.Path)
							lbl.TextSize = unit.Sp(9.5)
							lbl.MaxLines = 1
							lbl.Color = th.Pal.TextMuted
							return lbl.Layout(gtx)
						}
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
				lbl.TextSize = unit.Sp(9.5)
				lbl.MaxLines = 1
				lbl.Color = th.Pal.TextMuted
				return lbl.Layout(gtx)
			})
		}),
		// Server connection bar
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			w := gtx.Constraints.Max.X
			macro := op.Record(gtx.Ops)
			dims := layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(6), Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1.1, func(gtx layout.Context) layout.Dimensions {
						return industrialInput(gtx, th, &s.serverURLEd, "Server URL (http://127.0.0.1:8443)", 24)
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
					layout.Flexed(0.9, func(gtx layout.Context) layout.Dimensions {
						return industrialInput(gtx, th, &s.serverAuthEd, "Bearer token or user:pass", 24)
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						lbl := "Connect & List Vaults"
						if s.busy.Load() {
							lbl = "Connecting..."
						}
						return industrialButton(gtx, th, &s.connectRemoteBtn, lbl, true, s.busy.Load(), 24)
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

	rowH := gtx.Dp(unit.Dp(26))
	totalW := gtx.Constraints.Max.X
	colWidths := computeColWidths(totalW, weights)

	bg := th.Pal.BgPanel
	if idx%2 == 1 {
		bg = th.Pal.BgRowAlt
	}
	if selected {
		bg = th.Pal.BgSelection
	}
	paint.FillShape(gtx.Ops, bg, clip.Rect{Max: image.Pt(totalW, rowH)}.Op())
	if selected {
		paint.FillShape(gtx.Ops, th.Pal.AccentPrimary, clip.Rect{Max: image.Pt(2, rowH)}.Op())
	}

	x := 0
	for cIdx, cw := range colWidths {
		if cIdx > 0 && x < totalW {
			paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(x, 0), Max: image.Pt(x+1, rowH)}.Op())
		}
		if cw > 0 {
			off := op.Offset(image.Pt(x, 0)).Push(gtx.Ops)
			cClip := clip.Rect{Max: image.Pt(cw, rowH)}.Push(gtx.Ops)
			cgtx := gtx
			cgtx.Constraints = layout.Exact(image.Pt(cw, rowH))
			layout.Inset{Left: unit.Dp(8), Right: unit.Dp(6)}.Layout(cgtx, func(gtx layout.Context) layout.Dimensions {
				return layout.W.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Min = image.Point{}
					switch cIdx {
					case 0:
						lbl := material.Body2(th.Mat, v.VaultID)
						lbl.TextSize = unit.Sp(10)
						lbl.Font.Weight = font.SemiBold
						lbl.MaxLines = 1
						lbl.Color = th.Pal.TextPrimary
						return lbl.Layout(gtx)
					case 1:
						return industrialBadge(gtx, th, "BLIND VAULT", components.ToneCaution)
					case 2:
						lbl := material.Body2(th.Mat, fmt.Sprintf("r%d", v.Revision))
						lbl.TextSize = unit.Sp(10)
						lbl.MaxLines = 1
						lbl.Color = th.Pal.TextSecondary
						return lbl.Layout(gtx)
					case 3:
						lbl := material.Body2(th.Mat, formatBytes(int64(v.BucketSize)))
						lbl.TextSize = unit.Sp(10)
						lbl.MaxLines = 1
						lbl.Color = th.Pal.TextSecondary
						return lbl.Layout(gtx)
					case 4:
						lbl := material.Body2(th.Mat, v.UpdatedAt.Format("2006-01-02 15:04"))
						lbl.TextSize = unit.Sp(10)
						lbl.MaxLines = 1
						lbl.Color = th.Pal.TextMuted
						return lbl.Layout(gtx)
					default:
						return industrialButton(gtx, th, clk, "Unlock", false, s.busy.Load(), 20)
					}
				})
			})
			cClip.Pop()
			off.Pop()
		}
		x += cw
	}
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, rowH-1), Max: image.Pt(totalW, rowH)}.Op())
	return layout.Dimensions{Size: image.Pt(totalW, rowH)}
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

	rowH := gtx.Dp(unit.Dp(26))
	totalW := gtx.Constraints.Max.X
	colWidths := computeColWidths(totalW, weights)

	bg := th.Pal.BgPanel
	if rowIdx%2 == 1 {
		bg = th.Pal.BgRowAlt
	}
	paint.FillShape(gtx.Ops, bg, clip.Rect{Max: image.Pt(totalW, rowH)}.Op())

	x := 0
	for cIdx, cw := range colWidths {
		if cIdx > 0 && x < totalW {
			paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(x, 0), Max: image.Pt(x+1, rowH)}.Op())
		}
		if cw > 0 {
			off := op.Offset(image.Pt(x, 0)).Push(gtx.Ops)
			cClip := clip.Rect{Max: image.Pt(cw, rowH)}.Push(gtx.Ops)
			cgtx := gtx
			cgtx.Constraints = layout.Exact(image.Pt(cw, rowH))
			layout.Inset{Left: unit.Dp(8), Right: unit.Dp(6)}.Layout(cgtx, func(gtx layout.Context) layout.Dimensions {
				return layout.W.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Min = image.Point{}
					switch cIdx {
					case 0:
						lbl := material.Body2(th.Mat, p.Name)
						lbl.TextSize = unit.Sp(10)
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
						lbl.TextSize = unit.Sp(10)
						lbl.MaxLines = 1
						lbl.Color = th.Pal.TextSecondary
						return lbl.Layout(gtx)
					case 3:
						lbl := material.Body2(th.Mat, fmt.Sprintf("%d online", p.ActiveUsers))
						lbl.TextSize = unit.Sp(10)
						lbl.MaxLines = 1
						lbl.Color = th.Pal.TextSecondary
						return lbl.Layout(gtx)
					case 4:
						lbl := material.Body2(th.Mat, p.UpdatedAt.Format("2006-01-02 15:04"))
						lbl.TextSize = unit.Sp(10)
						lbl.MaxLines = 1
						lbl.Color = th.Pal.TextMuted
						return lbl.Layout(gtx)
					default:
						return industrialButton(gtx, th, clk, "Open", false, s.busy.Load(), 20)
					}
				})
			})
			cClip.Pop()
			off.Pop()
		}
		x += cw
	}
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, rowH-1), Max: image.Pt(totalW, rowH)}.Op())
	return layout.Dimensions{Size: image.Pt(totalW, rowH)}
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

	headers := []string{"REF ID", "AIRFRAME", "REGIME", "NOTES", "ACTION"}
	weights := []float32{0.14, 0.20, 0.20, 0.31, 0.15}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.DockHeader(gtx, th, "Quick Test — Solver Reference Airframes", nil)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			w := gtx.Constraints.Max.X
			macro := op.Record(gtx.Ops)
			dims := layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(5), Bottom: unit.Dp(5)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(th.Mat, "Prebuilt validation airframes for solver verification and quick testing only.")
				lbl.TextSize = unit.Sp(10)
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
						s.ClearPasswordEditors()
						_ = ctrl.LoadReferenceAircraft(item.ref.ID)
						ctrl.SetStartScreenOpen(false)
						ctrl.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
					}
				}
				return layoutQuickTestRow(gtx, th, idx, item.ref, weights, clk, s.busy.Load())
			})
		}),
	)
}

func layoutQuickTestRow(
	gtx layout.Context,
	th *theme.Theme,
	idx int,
	ref quickTestRef,
	weights []float32,
	clk *widget.Clickable,
	disabled bool,
) layout.Dimensions {
	rowH := gtx.Dp(unit.Dp(28))
	totalW := gtx.Constraints.Max.X
	colWidths := computeColWidths(totalW, weights)

	bg := th.Pal.BgPanel
	if idx%2 == 1 {
		bg = th.Pal.BgRowAlt
	}
	paint.FillShape(gtx.Ops, bg, clip.Rect{Max: image.Pt(totalW, rowH)}.Op())

	x := 0
	for cIdx, cw := range colWidths {
		if cIdx > 0 && x < totalW {
			paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(x, 0), Max: image.Pt(x+1, rowH)}.Op())
		}
		if cw > 0 {
			off := op.Offset(image.Pt(x, 0)).Push(gtx.Ops)
			cClip := clip.Rect{Max: image.Pt(cw, rowH)}.Push(gtx.Ops)
			cgtx := gtx
			cgtx.Constraints = layout.Exact(image.Pt(cw, rowH))
			layout.Inset{Left: unit.Dp(8), Right: unit.Dp(6)}.Layout(cgtx, func(gtx layout.Context) layout.Dimensions {
				return layout.W.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Min = image.Point{}
					switch cIdx {
					case 0:
						lbl := material.Body2(th.Mat, ref.ID)
						lbl.TextSize = unit.Sp(10)
						lbl.MaxLines = 1
						lbl.Color = th.Pal.TextMuted
						return lbl.Layout(gtx)
					case 1:
						lbl := material.Body2(th.Mat, ref.Name)
						lbl.TextSize = unit.Sp(10.5)
						lbl.Font.Weight = font.SemiBold
						lbl.MaxLines = 1
						lbl.Color = th.Pal.TextPrimary
						return lbl.Layout(gtx)
					case 2:
						lbl := material.Body2(th.Mat, ref.Regime)
						lbl.TextSize = unit.Sp(10)
						lbl.MaxLines = 1
						lbl.Color = th.Pal.TextSecondary
						return lbl.Layout(gtx)
					case 3:
						lbl := material.Body2(th.Mat, ref.Notes)
						lbl.TextSize = unit.Sp(10)
						lbl.MaxLines = 1
						lbl.Color = th.Pal.TextSecondary
						return lbl.Layout(gtx)
					default:
						return industrialButton(gtx, th, clk, "Load Test", false, disabled, 20)
					}
				})
			})
			cClip.Pop()
			off.Pop()
		}
		x += cw
	}
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, rowH-1), Max: image.Pt(totalW, rowH)}.Op())
	return layout.Dimensions{Size: image.Pt(totalW, rowH)}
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
			return layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10), Top: unit.Dp(8), Bottom: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				rows := []layout.FlexChild{
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						lbl := material.Body2(th.Mat, "File: "+pathReadout)
						lbl.TextSize = unit.Sp(9.5)
						lbl.MaxLines = 1
						lbl.Color = th.Pal.TextMuted
						return lbl.Layout(gtx)
					}),
					layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								return industrialInput(gtx, th, &s.unlockPassEd, "Enter vault passphrase...", 26)
							}),
							layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return industrialButton(gtx, th, &s.showUnlockPassBtn, showLbl, false, false, 26)
							}),
							layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return industrialButton(gtx, th, &s.unlockBtn, unlockLbl, true, s.busy.Load(), 26)
							}),
							layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return industrialButton(gtx, th, &s.cancelUnlockBtn, "Cancel", false, s.busy.Load(), 26)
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
				return s.layoutInspectorRows(gtx, th, ctrl, pass, validationErr, createErr, statusMsg)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return s.layoutInspectorFooter(gtx, th, encryptOn, canCreate)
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
			return s.layoutInspectorRows(gtx, th, ctrl, pass, validationErr, createErr, statusMsg)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return s.layoutInspectorFooter(gtx, th, encryptOn, canCreate)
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
			return propGridRow(gtx, th, 30, "Name", false, func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(4), Right: unit.Dp(4), Top: unit.Dp(3), Bottom: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return industrialInput(gtx, th, &s.nameEd, "yf-29-block1", 24)
				})
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return propGridRow(gtx, th, 30, "Target", true, func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(4), Right: unit.Dp(4), Top: unit.Dp(4), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return industrialSegment(gtx, th, []string{"Local .aperture", "Remote Server"}, s.storageTarget, s.targetClicks[:], func(idx int) {
						s.storageTarget = idx
					})
				})
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return propGridRow(gtx, th, 24, "Output", false, func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							lbl := material.Body2(th.Mat, shortenPath(outputReadout, 34))
							lbl.TextSize = unit.Sp(9.5)
							lbl.MaxLines = 1
							lbl.Color = th.Pal.TextMuted
							return lbl.Layout(gtx)
						}),
					)
				})
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return propGridRow(gtx, th, 30, "Units", true, func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(4), Right: unit.Dp(4), Top: unit.Dp(4), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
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
				return propGridRow(gtx, th, 30, "Server URL", false, func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Left: unit.Dp(4), Right: unit.Dp(4), Top: unit.Dp(3), Bottom: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return industrialInput(gtx, th, &s.serverURLEd, "http://127.0.0.1:8443", 24)
					})
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return propGridRow(gtx, th, 30, "Auth", true, func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Left: unit.Dp(4), Right: unit.Dp(4), Top: unit.Dp(3), Bottom: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return industrialInput(gtx, th, &s.serverAuthEd, "Token or user:pass", 24)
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
			return propGridRow(gtx, th, 28, "Encryption", false, func(gtx layout.Context) layout.Dimensions {
				return s.encryptCheck.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					boxPx := gtx.Dp(unit.Dp(14))
					return layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.W.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							gtx.Constraints.Min = image.Point{}
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									rect := image.Rect(0, 0, boxPx, boxPx)
									if s.encryptCheck.Value {
										paint.FillShape(gtx.Ops, th.Pal.StatusNominal, clip.Rect(rect).Op())
										var p clip.Path
										p.Begin(gtx.Ops)
										p.MoveTo(f32.Pt(float32(boxPx)*0.20, float32(boxPx)*0.52))
										p.LineTo(f32.Pt(float32(boxPx)*0.43, float32(boxPx)*0.75))
										p.LineTo(f32.Pt(float32(boxPx)*0.82, float32(boxPx)*0.26))
										paint.FillShape(
											gtx.Ops,
											color.NRGBA{R: 255, G: 255, B: 255, A: 255},
											clip.Stroke{Path: p.End(), Width: 1.8}.Op(),
										)
									} else {
										paint.FillShape(gtx.Ops, th.Pal.BgCanvas, clip.Rect(rect).Op())
										paint.FillShape(gtx.Ops, th.Pal.BorderStrong, clip.Stroke{Path: clip.Rect(rect).Path(), Width: 1}.Op())
									}
									return layout.Dimensions{Size: rect.Max}
								}),
								layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									lbl := material.Body2(th.Mat, "Zero-Knowledge AES-256-GCM")
									lbl.TextSize = unit.Sp(10)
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
				return propGridRow(gtx, th, 30, "Passphrase", true, func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Left: unit.Dp(4), Right: unit.Dp(4), Top: unit.Dp(3), Bottom: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								return industrialInput(gtx, th, &s.passEd, "Vault passphrase", 24)
							}),
							layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return industrialButton(gtx, th, &s.showPassBtn, showLabel, false, false, 24)
							}),
						)
					})
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return propGridRow(gtx, th, 30, "Confirm", false, func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Left: unit.Dp(4), Right: unit.Dp(4), Top: unit.Dp(3), Bottom: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return industrialInput(gtx, th, &s.confirmEd, "Confirm passphrase", 24)
					})
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return propGridRow(gtx, th, 24, "Strength", true, func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layoutStrengthBar(gtx, th, score, strengthLbl, strengthTone)
					})
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				w := gtx.Constraints.Max.X
				macro := op.Record(gtx.Ops)
				dims := layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(6), Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					lbl := material.Body2(th.Mat, "PBKDF2-SHA512 600k · HKDF · bucket-padded · RAM-locked")
					lbl.TextSize = unit.Sp(9.5)
					lbl.Color = th.Pal.TextMuted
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

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

func (s *StartScreen) layoutInspectorFooter(gtx layout.Context, th *theme.Theme, encryptOn, canCreate bool) layout.Dimensions {
	w := gtx.Constraints.Max.X
	btnLabel := "Create Blank Project"
	if s.busy.Load() {
		btnLabel = "Sealing Vault..."
	} else if encryptOn {
		btnLabel = "Create Encrypted Vault"
	}

	macro := op.Record(gtx.Ops)
	dims := layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(8), Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		bgtx := gtx
		bgtx.Constraints.Min.X = gtx.Constraints.Max.X
		return industrialButton(bgtx, th, &s.createBtn, btnLabel, true, !canCreate, 28)
	})
	call := macro.Stop()
	paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect{Max: image.Pt(w, dims.Size.Y)}.Op())
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Max: image.Pt(w, 1)}.Op())
	call.Add(gtx.Ops)
	return layout.Dimensions{Size: image.Pt(w, dims.Size.Y)}
}

func (s *StartScreen) layoutStatusBar(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	barH := gtx.Dp(unit.Dp(22))
	totalW := gtx.Constraints.Max.X
	paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect{Max: image.Pt(totalW, barH)}.Op())
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Max: image.Pt(totalW, 1)}.Op())

	sgtx := gtx
	sgtx.Constraints.Min = image.Pt(totalW, 0)
	sgtx.Constraints.Max = image.Pt(totalW, barH)

	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(sgtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Dimensions{Size: image.Pt(0, barH)}
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.StatusCell(gtx, th, "Aperture Project Manager", th.Pal.AccentPrimary)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.StatusCell(gtx, th, "Vault: APTVLT01 (AES-256-GCM)", color.NRGBA{})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.StatusCell(gtx, th, "RAM Guard: PR_SET_DUMPABLE=0", th.Pal.StatusNominal)
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, 0)}
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.StatusCell(gtx, th, "Units: "+th.Units.String(), color.NRGBA{})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.StatusCell(gtx, th, "Vulkan Ready", th.Pal.AccentPrimary)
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
					return layout.Inset{Left: unit.Dp(12), Right: unit.Dp(12), Top: unit.Dp(10), Bottom: unit.Dp(12)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						children := []layout.FlexChild{
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
									layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
										return industrialInput(gtx, th, &s.modalPassEd, "New vault passphrase", 26)
									}),
									layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return industrialButton(gtx, th, &s.showModalPassBtn, showLbl, false, false, 26)
									}),
								)
							}),
							layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return industrialInput(gtx, th, &s.modalConfirmEd, "Confirm new passphrase", 26)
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
							layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return industrialButton(gtx, th, &s.modalApplyBtn, applyLbl, true, !canApply, 26)
									}),
									layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return industrialButton(gtx, th, &s.modalCancelBtn, "Cancel", false, s.busy.Load(), 26)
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
		if err == nil {
			vaults, err = client.ListEncryptedVaults(ctx)
		}
		if err == nil {
			projs, _ = client.ListProjects(ctx)
		}

		s.mu.Lock()
		if err != nil {
			s.remoteErr = err.Error()
			s.remoteStatus = "Connection failed"
			s.remoteConnected = false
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
			if err == nil && snap != nil && snap.Model != nil {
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

func propSectionHeader(gtx layout.Context, th *theme.Theme, title string) layout.Dimensions {
	h := gtx.Dp(unit.Dp(22))
	w := gtx.Constraints.Max.X
	paint.FillShape(gtx.Ops, th.Pal.BgCategory, clip.Rect{Max: image.Pt(w, h)}.Op())
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Max: image.Pt(w, 1)}.Op())
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, h-1), Max: image.Pt(w, h)}.Op())

	rgtx := gtx
	rgtx.Constraints = layout.Exact(image.Pt(w, h))
	layout.Inset{Left: unit.Dp(8), Right: unit.Dp(6)}.Layout(rgtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(th.Mat, title)
				lbl.TextSize = unit.Sp(9.5)
				lbl.Font.Weight = font.SemiBold
				lbl.MaxLines = 1
				lbl.Color = th.Pal.TextPrimary
				return lbl.Layout(gtx)
			}),
		)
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

	labelW := int(float32(w) * 0.32)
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
	layout.Inset{Left: unit.Dp(8), Right: unit.Dp(4)}.Layout(lgtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(th.Mat, label)
				lbl.TextSize = unit.Sp(10)
				lbl.MaxLines = 1
				lbl.Color = th.Pal.TextSecondary
				return lbl.Layout(gtx)
			}),
		)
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
	layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6)}.Layout(egtx, func(gtx layout.Context) layout.Dimensions {
		return layout.W.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.Y = 0
			e := material.Editor(th.Mat, ed, hint)
			e.TextSize = unit.Sp(10.5)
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
		dims := layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10)}.Layout(igtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(th.Mat, label)
				lbl.TextSize = unit.Sp(10.5)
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
		h = gtx.Dp(unit.Dp(22))
	}
	w := gtx.Constraints.Max.X
	rect := image.Rect(0, 0, w, h)
	paint.FillShape(gtx.Ops, th.Pal.BgCanvas, clip.Rect(rect).Op())

	drawOpt := func(gtx layout.Context, idx int, txt string, clk *widget.Clickable) layout.Dimensions {
		for clk.Clicked(gtx) {
			if onSelect != nil {
				onSelect(idx)
			}
		}
		return clk.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			cw := gtx.Constraints.Max.X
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
			tgtx := gtx
			tgtx.Constraints = layout.Exact(crect.Max)
			layout.Center.Layout(tgtx, func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(th.Mat, txt)
				lbl.TextSize = unit.Sp(9.5)
				lbl.MaxLines = 1
				if idx == activeIdx {
					lbl.Font.Weight = font.SemiBold
					lbl.Color = th.Pal.TextPrimary
				} else {
					lbl.Color = th.Pal.TextSecondary
				}
				return lbl.Layout(gtx)
			})
			return layout.Dimensions{Size: crect.Max}
		})
	}

	layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return drawOpt(gtx, 0, labels[0], &clicks[0])
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return drawOpt(gtx, 1, labels[1], &clicks[1])
		}),
	)
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Stroke{Path: clip.Rect(rect).Path(), Width: 1}.Op())
	return layout.Dimensions{Size: rect.Max}
}

func industrialBadge(gtx layout.Context, th *theme.Theme, text string, tone components.Tone) layout.Dimensions {
	bg, fg := components.ToneColors(th, tone)
	if th.Dark {
		switch tone {
		case components.ToneCritical:
			bg = color.NRGBA{R: 0x5C, G: 0x1D, B: 0x1D, A: 0xFF}
			fg = color.NRGBA{R: 0xFC, G: 0xA5, B: 0xA5, A: 0xFF}
		case components.ToneCaution:
			bg = color.NRGBA{R: 0x52, G: 0x3D, B: 0x16, A: 0xFF}
			fg = color.NRGBA{R: 0xFA, G: 0xD8, B: 0x82, A: 0xFF}
		case components.ToneNominal:
			bg = color.NRGBA{R: 0x1A, G: 0x45, B: 0x2D, A: 0xFF}
			fg = color.NRGBA{R: 0x86, G: 0xE6, B: 0xAD, A: 0xFF}
		case components.ToneAccent:
			bg = color.NRGBA{R: 0x1D, G: 0x3A, B: 0x62, A: 0xFF}
			fg = color.NRGBA{R: 0x9C, G: 0xC8, B: 0xFF, A: 0xFF}
		}
	} else {
		switch tone {
		case components.ToneCritical:
			bg = color.NRGBA{R: 0xFE, G: 0xE2, B: 0xE2, A: 0xFF}
			fg = color.NRGBA{R: 0x99, G: 0x1B, B: 0x1B, A: 0xFF}
		case components.ToneCaution:
			bg = color.NRGBA{R: 0xFE, G: 0xF3, B: 0xC7, A: 0xFF}
			fg = color.NRGBA{R: 0x92, G: 0x40, B: 0x0E, A: 0xFF}
		case components.ToneNominal:
			bg = color.NRGBA{R: 0xDC, G: 0xFC, B: 0xE7, A: 0xFF}
			fg = color.NRGBA{R: 0x16, G: 0x65, B: 0x34, A: 0xFF}
		case components.ToneAccent:
			bg = color.NRGBA{R: 0xDB, G: 0xEA, B: 0xFE, A: 0xFF}
			fg = color.NRGBA{R: 0x1E, G: 0x40, B: 0xAF, A: 0xFF}
		}
	}

	macro := op.Record(gtx.Ops)
	dims := layout.Inset{Left: unit.Dp(5), Right: unit.Dp(5), Top: unit.Dp(1), Bottom: unit.Dp(1)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		lbl := material.Body2(th.Mat, text)
		lbl.TextSize = unit.Sp(8.5)
		lbl.Font.Weight = font.SemiBold
		lbl.MaxLines = 1
		lbl.Color = fg
		return lbl.Layout(gtx)
	})
	call := macro.Stop()
	rect := image.Rect(0, 0, dims.Size.X, dims.Size.Y)
	paint.FillShape(gtx.Ops, bg, clip.UniformRRect(rect, gtx.Dp(unit.Dp(1))).Op(gtx.Ops))
	call.Add(gtx.Ops)
	return dims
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
	hdrH := gtx.Dp(unit.Dp(22))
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
			layout.Inset{Left: unit.Dp(8), Right: unit.Dp(4)}.Layout(cgtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						lbl := material.Body2(th.Mat, headers[i])
						lbl.TextSize = unit.Sp(9.5)
						lbl.Font.Weight = font.SemiBold
						lbl.MaxLines = 1
						lbl.Color = th.Pal.TextSecondary
						return lbl.Layout(gtx)
					}),
				)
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
	dims := layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10), Top: unit.Dp(10), Bottom: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		lbl := material.Body2(th.Mat, msg)
		lbl.TextSize = unit.Sp(10)
		lbl.Color = th.Pal.TextMuted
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
	barH := gtx.Dp(unit.Dp(4))
	return layout.W.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.Y = 0
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				var segs []layout.FlexChild
				for i := 1; i <= 4; i++ {
					segIdx := i
					rightPad := unit.Dp(3)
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
			layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(th.Mat, label)
				lbl.TextSize = unit.Sp(9.5)
				lbl.Font.Weight = font.SemiBold
				lbl.MaxLines = 1
				lbl.Color = fg
				return lbl.Layout(gtx)
			}),
		)
	})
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
	} else {
		switch tone {
		case components.ToneCritical:
			bg = color.NRGBA{R: 0xFE, G: 0xE2, B: 0xE2, A: 0xFF}
			fg = color.NRGBA{R: 0x99, G: 0x1B, B: 0x1B, A: 0xFF}
			borderCol = color.NRGBA{R: 0xDC, G: 0x26, B: 0x26, A: 0xFF}
		}
	}
	rad := gtx.Dp(unit.Dp(2))
	macro := op.Record(gtx.Ops)
	dims := layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(6), Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		lbl := material.Body2(th.Mat, text)
		lbl.TextSize = unit.Sp(10)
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
}

func shortenPath(p string, maxLen int) string {
	if len(p) <= maxLen || maxLen < 8 {
		return p
	}
	return "…" + p[len(p)-(maxLen-1):]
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
