package main

import (
	"context"
	"errors"
	"fmt"
	"image"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/NullPunktsystems/santokki/io/system"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/op/paint"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/santokki/widget"
	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/panels"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/storage"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/appbase"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/filedialog"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

var (
	pickOpenFile = filedialog.PickOpenFile
	pickSaveFile = filedialog.PickSaveFile

	fallbackFileBrowserMu  sync.Mutex
	fallbackFileBrowser    *filedialog.Browser
	fallbackBrowserInvalid func()
)

func init() {
	registerFallbackFileBrowser(nil)
}

func invokeFallbackFileBrowserInvalidate() {
	fallbackFileBrowserMu.Lock()
	fn := fallbackBrowserInvalid
	fallbackFileBrowserMu.Unlock()
	if fn != nil {
		fn()
	}
}

// registerFallbackFileBrowser instantiates (once) and registers the native Gio
// filedialog.Browser fallback via Gongjang-core filedialog.RegisterFallbackPicker (#115).
func registerFallbackFileBrowser(onInvalidate func()) *filedialog.Browser {
	fallbackFileBrowserMu.Lock()
	if onInvalidate != nil {
		fallbackBrowserInvalid = onInvalidate
	}
	if fallbackFileBrowser == nil {
		fallbackFileBrowser = filedialog.NewBrowser(invokeFallbackFileBrowserInvalidate)
	}
	b := fallbackFileBrowser
	fallbackFileBrowserMu.Unlock()
	filedialog.RegisterFallbackPicker(b.Pick)
	return b
}

func activeFallbackFileBrowser() *filedialog.Browser {
	fallbackFileBrowserMu.Lock()
	b := fallbackFileBrowser
	fallbackFileBrowserMu.Unlock()
	return b
}

func (s *ideShell) initFallbackFileBrowser() *filedialog.Browser {
	return registerFallbackFileBrowser(func() {
		if s == nil {
			return
		}
		if s.ctrl != nil {
			s.ctrl.MarkDirty(uiapp.DirtyLayout)
		}
		if s.w != nil {
			s.w.Invalidate()
		}
	})
}

func (s *ideShell) layoutFallbackFileDialog(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	b := activeFallbackFileBrowser()
	if b == nil || !b.IsOpen() || th == nil {
		return layout.Dimensions{}
	}
	return b.Layout(gtx, th)
}

type pendingConfirmAction struct {
	title        string
	body         string
	confirmLabel string
	proceed      func()
}

func (s *ideShell) isTextInputFocused() bool {
	return (s.wb != nil && s.wb.AnyTextInputFocused()) || components.AnyTextInputFocused()
}

func (s *ideShell) confirmIfDirty(title, body, confirmLabel string, proceed func()) {
	if proceed == nil {
		return
	}
	if s.ctrl == nil || !s.ctrl.Dirty() {
		proceed()
		return
	}
	s.pendingConfirm = &pendingConfirmAction{
		title:        title,
		body:         body,
		confirmLabel: confirmLabel,
		proceed:      proceed,
	}
	s.ctrl.MarkDirty(uiapp.DirtyLayout)
}

func (s *ideShell) requestWindowClose() {
	s.confirmIfDirty(
		"Unsaved Changes",
		"You have unsaved changes. Quit Aperture and discard unsaved edits?",
		"Discard & Quit",
		func() {
			s.forceClosing = true
			if s.ctrl != nil {
				s.ctrl.StopAutosave(true)
			}
			if s.onWindowClose != nil {
				s.onWindowClose()
				return
			}
			if s.w != nil {
				s.w.Perform(system.ActionClose)
			}
		},
	)
}

func (s *ideShell) applyPendingUnlockTarget() {
	s.pendingMu.Lock()
	target := s.pendingUnlock
	s.pendingUnlock = nil
	s.pendingMu.Unlock()
	if target != nil && s.startScreen != nil {
		s.startScreen.SelectUnlockTarget(*target, "")
	}
}

func (s *ideShell) startOpenProjectDialog() {
	s.initFallbackFileBrowser()
	go func() {
		path, err := pickOpenFile("Open Aperture Project", "Aperture Project (*.aperture)", "*.aperture")
		if err != nil {
			if errors.Is(err, filedialog.ErrCanceled) {
				return
			}
			s.ctrl.LogConsole("FILE", "Open project dialog failed: %v", err)
			s.ctrl.PushToast(appbase.ToastError, fmt.Sprintf("Open failed: %v", err), 5*time.Second)
			return
		}
		if err := s.ctrl.OpenLocalProject(path, ""); err != nil {
			if errors.Is(err, storage.ErrVaultLocked) {
				s.pendingMu.Lock()
				s.pendingUnlock = &uiapp.LocalProjectEntry{
					Name:      strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)),
					Path:      path,
					Encrypted: true,
				}
				s.pendingMu.Unlock()
				s.ctrl.SetStartScreenOpen(true)
				s.ctrl.PushToast(appbase.ToastInfo, "Encrypted vault selected; enter passphrase to unlock", 5*time.Second)
				s.ctrl.MarkDirty(uiapp.DirtyLayout)
				return
			}
			s.ctrl.LogConsole("FILE", "Open project failed: %v", err)
			s.ctrl.PushToast(appbase.ToastError, fmt.Sprintf("Open failed: %v", err), 5*time.Second)
			return
		}
		panels.SyncThreeViewFromBundle(s.ctrl)
		s.RecordRecentProject(path)
		s.ctrl.SetStartScreenOpen(false)
		s.ctrl.LogConsole("FILE", "Opened project %s", path)
		s.ctrl.PushToast(appbase.ToastSuccess, fmt.Sprintf("Opened %s", filepath.Base(path)), 4*time.Second)
		s.ctrl.MarkDirty(uiapp.DirtyLayout | uiapp.DirtySceneGeom)
	}()
}

func (s *ideShell) startSaveProjectAsDialog() {
	s.initFallbackFileBrowser()
	defaultName := s.ctrl.DefaultProjectSaveName()
	go func() {
		path, err := pickSaveFile("Save Aperture Project As", defaultName, "Aperture Project (*.aperture)", "*.aperture")
		if err != nil {
			if errors.Is(err, filedialog.ErrCanceled) {
				return
			}
			s.ctrl.LogConsole("FILE", "Save As dialog failed: %v", err)
			s.ctrl.PushToast(appbase.ToastError, fmt.Sprintf("Save As failed: %v", err), 5*time.Second)
			return
		}
		_ = panels.SyncThreeViewToBundle(s.ctrl)
		dest, err := s.ctrl.SaveActiveProjectAs(context.Background(), path)
		if err != nil {
			s.ctrl.LogConsole("FILE", "Save As failed: %v", err)
			s.ctrl.PushToast(appbase.ToastError, fmt.Sprintf("Save As failed: %v", err), 5*time.Second)
			return
		}
		s.RecordRecentProject(dest)
		s.ctrl.LogConsole("FILE", "Saved project to %s", dest)
		s.ctrl.MarkDirty(uiapp.DirtyLayout)
	}()
}

func (s *ideShell) startExportDialog(fmtID string) {
	s.initFallbackFileBrowser()
	id := strings.ToLower(strings.TrimSpace(fmtID))
	if err := s.ctrl.CheckExportLicense(id); err != nil {
		if errors.Is(err, evalgate.ErrLicenseRequired) {
			if id == "" || id == "tdp" || id == "tdp_zip" {
				s.ctrl.NotifyLicenseRequired("TDP", "ASME Y14.5 / ISO 128 TDP export requires an offline .nplic license.")
			} else {
				s.ctrl.NotifyLicenseRequired("EXPORT", err.Error())
			}
		} else {
			s.ctrl.LogConsole("EXPORT", "Export %s unavailable: %v", strings.ToUpper(id), err)
			s.ctrl.PushToast(appbase.ToastError, fmt.Sprintf("Export %s failed: %v", strings.ToUpper(id), err), 5*time.Second)
		}
		return
	}
	go func() {
		defaultName, filterLabel, pattern, err := s.ctrl.ExportSpec(id)
		if err != nil {
			s.ctrl.LogConsole("EXPORT", "Export %s failed: %v", strings.ToUpper(id), err)
			s.ctrl.PushToast(appbase.ToastError, fmt.Sprintf("Export failed: %v", err), 5*time.Second)
			return
		}
		title := fmt.Sprintf("Export %s", strings.ToUpper(id))
		if id == "" || id == "tdp" || id == "tdp_zip" {
			title = "Export Engineering TDP (ZIP)"
		}
		outPath, err := pickSaveFile(title, defaultName, filterLabel, pattern)
		if err != nil {
			if errors.Is(err, filedialog.ErrCanceled) {
				return
			}
			s.ctrl.LogConsole("EXPORT", "Export dialog failed: %v", err)
			s.ctrl.PushToast(appbase.ToastError, fmt.Sprintf("Export failed: %v", err), 5*time.Second)
			return
		}
		var saved string
		if id == "" || id == "tdp" || id == "tdp_zip" {
			saved, err = s.ctrl.ExportTDPToPath(outPath)
		} else {
			saved, err = s.ctrl.ExportFormatToPath(id, outPath)
		}
		if err != nil {
			if errors.Is(err, evalgate.ErrLicenseRequired) {
				s.ctrl.NotifyLicenseRequired("EXPORT", err.Error())
			} else {
				s.ctrl.LogConsole("EXPORT", "Export %s failed: %v", strings.ToUpper(id), err)
				s.ctrl.PushToast(appbase.ToastError, fmt.Sprintf("Export %s failed: %v", strings.ToUpper(id), err), 5*time.Second)
			}
		} else {
			s.ctrl.LogConsole("EXPORT", "Exported %s to %s", strings.ToUpper(id), saved)
		}
		s.ctrl.MarkDirty(uiapp.DirtyLayout)
	}()
}

func (s *ideShell) layoutConfirmModal(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	p := s.pendingConfirm
	if p == nil {
		return s.layoutFallbackFileDialog(gtx, th)
	}
	dims, action := s.confirmModal.Layout(gtx, th, components.ConfirmModalOpts{
		HeaderTitle:  "CONFIRMATION",
		BadgeLabel:   "UNSAVED",
		BadgeTone:    components.ToneCaution,
		Title:        p.title,
		Body:         p.body,
		ConfirmLabel: p.confirmLabel,
		CancelLabel:  "Cancel",
		Destructive:  true,
		WidthDp:      440,
	})
	switch action {
	case components.ConfirmModalConfirmed:
		proceed := p.proceed
		s.pendingConfirm = nil
		if proceed != nil {
			proceed()
		}
		if s.ctrl != nil {
			s.ctrl.MarkDirty(uiapp.DirtyLayout)
		}
	case components.ConfirmModalCanceled:
		s.pendingConfirm = nil
		if s.ctrl != nil {
			s.ctrl.MarkDirty(uiapp.DirtyLayout)
		}
	}
	return dims
}

func (s *ideShell) layoutToastOverlay(gtx layout.Context) layout.Dimensions {
	if s.ctrl == nil || s.th == nil {
		return layout.Dimensions{}
	}
	toasts := s.ctrl.ActiveToasts()
	if len(toasts) == 0 {
		return layout.Dimensions{}
	}
	if s.toastCloseClks == nil {
		s.toastCloseClks = make(map[uint64]*widget.Clickable)
	}
	activeIDs := make(map[uint64]struct{}, len(toasts))
	var earliestExpiry time.Time
	for _, t := range toasts {
		activeIDs[t.ID] = struct{}{}
		if !t.ExpiresAt.IsZero() && (earliestExpiry.IsZero() || t.ExpiresAt.Before(earliestExpiry)) {
			earliestExpiry = t.ExpiresAt
		}
	}
	for id := range s.toastCloseClks {
		if _, ok := activeIDs[id]; !ok {
			delete(s.toastCloseClks, id)
		}
	}
	if !earliestExpiry.IsZero() {
		gtx.Execute(op.InvalidateCmd{At: earliestExpiry})
	}

	return layout.SE.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Right: unit.Dp(12), Bottom: unit.Dp(32)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			list := layout.List{Axis: layout.Vertical, Alignment: layout.End}
			return list.Layout(gtx, len(toasts), func(gtx layout.Context, i int) layout.Dimensions {
				toast := toasts[i]
				clk, ok := s.toastCloseClks[toast.ID]
				if !ok {
					clk = &widget.Clickable{}
					s.toastCloseClks[toast.ID] = clk
				}
				topGap := unit.Dp(0)
				if i > 0 {
					topGap = unit.Dp(6)
				}
				return layout.Inset{Top: topGap}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					maxW := min(gtx.Dp(unit.Dp(380)), max(gtx.Dp(unit.Dp(200)), gtx.Constraints.Max.X-gtx.Dp(unit.Dp(24))))
					tgtx := gtx
					tgtx.Constraints.Min.X = min(gtx.Dp(unit.Dp(240)), maxW)
					tgtx.Constraints.Max.X = maxW
					tgtx.Constraints.Min.Y = 0
					accent := s.th.Pal.AccentPrimary
					switch toast.Severity {
					case appbase.ToastSuccess:
						accent = s.th.Pal.StatusNominal
					case appbase.ToastWarning:
						accent = s.th.Pal.StatusCaution
					case appbase.ToastError:
						accent = s.th.Pal.StatusCritical
					}
					return components.GlassSurface(tgtx, s.th, components.GlassOpts{
						Radius:   s.th.RadiusCard,
						Elevated: true,
					}, func(gtx layout.Context) layout.Dimensions {
						barW := max(gtx.Dp(unit.Dp(3)), 2)
						macro := op.Record(gtx.Ops)
						dims := layout.Inset{Left: unit.Dp(10), Right: unit.Dp(6), Top: unit.Dp(7), Bottom: unit.Dp(7)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
								layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
									lbl := components.Label(s.th, toast.Message)
									lbl.Color = s.th.Pal.TextPrimary
									lbl.MaxLines = 3
									return lbl.Layout(gtx, s.th)
								}),
								layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return components.Button(gtx, s.th, clk, "×", components.ButtonGhost, components.ButtonCompact, false, func() {
										s.ctrl.DismissToast(toast.ID)
									})
								}),
							)
						})
						call := macro.Stop()
						paint.FillShape(gtx.Ops, accent, clip.Rect{Max: image.Pt(barW, dims.Size.Y)}.Op())
						call.Add(gtx.Ops)
						return dims
					})
				})
			})
		})
	})
}
