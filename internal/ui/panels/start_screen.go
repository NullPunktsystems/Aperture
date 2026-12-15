package panels

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"gioui.org/layout"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/manifest"
	"github.com/NullPunktsystems/Aperture/pkg/storage"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/appbase"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/filedialog"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/startscreen"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

var (
	pickOpenFile = filedialog.PickOpenFile
	pickSaveFile = filedialog.PickSaveFile
)

const (
	// StartSectionLocal displays the local .aperture project browser.
	StartSectionLocal = 0
	// StartSectionRemote displays the remote aperture-server vault & project browser.
	StartSectionRemote = 1
	// StartSectionQuickTest displays reference solver benchmarks for quick testing only.
	StartSectionQuickTest = 2
)

// StartScreen renders Aperture's industrial Project Manager and zero-knowledge
// encrypted vault unlock / creation workflow via Gongjang-core/pkg/ui/startscreen.
type StartScreen struct {
	projectsDir string
	hub         *startscreen.Hub

	mu            sync.Mutex
	ctrl          *app.Controller
	headerRight   func(gtx layout.Context, th *theme.Theme) layout.Dimensions
	appIcon       func(gtx layout.Context, sizePx int) layout.Dimensions
	pendingUnlock *startscreen.ProjectEntry
	draftName     string
	draftPass     string
	draftConfirm  string
}

// NewStartScreen initializes the Start Screen and scans the local projects directory.
func NewStartScreen(projectsDir string) *StartScreen {
	if strings.TrimSpace(projectsDir) == "" {
		projectsDir = app.DefaultProjectsDir()
	}
	presets := manifest.StartScreenPresets()
	templates := make([]startscreen.TemplateCard, 0, len(presets)+1)
	templates = append(templates, startscreen.TemplateCard{
		ID:          "blank",
		Title:       "Blank Airframe Workspace",
		Description: "Start from a clean parametric airframe canvas with default reference dimensions.",
		Tag:         "BLANK",
	})
	for _, p := range presets {
		templates = append(templates, startscreen.TemplateCard{
			ID:          p.ID,
			Title:       p.ShortName,
			Description: p.Name,
			Tag:         "PRESET",
		})
	}

	s := &StartScreen{projectsDir: projectsDir}
	s.hub = startscreen.New(startscreen.Config{
		AppName:    "APERTURE",
		FileExt:    ".aperture",
		Subtitle:   "Project Hub",
		StorageDir: projectsDir,
		Templates:  templates,
		AppIcon: func(gtx layout.Context, sizePx int) layout.Dimensions {
			s.mu.Lock()
			fn := s.appIcon
			s.mu.Unlock()
			if fn == nil {
				return layout.Dimensions{}
			}
			return fn(gtx, sizePx)
		},
		HeaderRight: func(gtx layout.Context, th *theme.Theme) layout.Dimensions {
			s.mu.Lock()
			fn := s.headerRight
			s.mu.Unlock()
			if fn == nil {
				return layout.Dimensions{}
			}
			return fn(gtx, th)
		},
		OnOpenLocal: func(entry startscreen.ProjectEntry) error {
			ctrl := s.boundCtrl()
			if ctrl == nil {
				return nil
			}
			err := ctrl.OpenLocalProject(entry.Path, "")
			ctrl.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
			return err
		},
		OnCreateProject: func(req startscreen.CreateRequest) error {
			ctrl := s.boundCtrl()
			if ctrl == nil {
				return nil
			}
			tmpl := strings.TrimSpace(req.TemplateID)
			if tmpl == "" {
				tmpl = "blank"
			}
			slug := app.SlugifyProjectName(req.Name)
			path := filepath.Join(s.projectsDir, slug+".aperture")
			err := ctrl.CreateNewProjectLocal(req.Name, tmpl, path, req.Encrypt, req.Password)
			if err == nil {
				s.RefreshProjects()
			}
			ctrl.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
			return err
		},
		OnRenameProject: func(entry startscreen.ProjectEntry, newName string) error {
			if _, err := app.RenameLocalProject(s.projectsDir, entry.Path, newName); err != nil {
				return err
			}
			s.RefreshProjects()
			if ctrl := s.boundCtrl(); ctrl != nil {
				ctrl.MarkDirty(app.DirtyLayout)
			}
			return nil
		},
		OnDuplicateProject: func(entry startscreen.ProjectEntry) error {
			if _, err := app.DuplicateLocalProject(s.projectsDir, entry.Path); err != nil {
				return err
			}
			s.RefreshProjects()
			if ctrl := s.boundCtrl(); ctrl != nil {
				ctrl.MarkDirty(app.DirtyLayout)
			}
			return nil
		},
		OnDeleteProject: func(entry startscreen.ProjectEntry) error {
			if err := app.DeleteLocalProject(s.projectsDir, entry.Path); err != nil {
				return err
			}
			s.RefreshProjects()
			if ctrl := s.boundCtrl(); ctrl != nil {
				ctrl.MarkDirty(app.DirtyLayout)
			}
			return nil
		},
		OnRevealProject: func(entry startscreen.ProjectEntry) error {
			return app.RevealLocalProjectDir(s.projectsDir, entry.Path)
		},
		OnUnlock: func(entry startscreen.ProjectEntry, password string) error {
			ctrl := s.boundCtrl()
			if ctrl == nil {
				return nil
			}
			err := ctrl.OpenLocalProject(entry.Path, password)
			ctrl.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
			return err
		},
		OnLock: func(_ startscreen.ProjectEntry, password string) error {
			ctrl := s.boundCtrl()
			if ctrl == nil {
				return nil
			}
			err := ctrl.SetOrChangeVaultPassword(context.Background(), password)
			ctrl.MarkDirty(app.DirtyLayout)
			return err
		},
		OnRefresh: func() []startscreen.ProjectEntry {
			return toStartScreenEntries(app.ScanLocalProjects(s.projectsDir))
		},
		OnOpenFile: func() {
			ctrl := s.boundCtrl()
			if ctrl == nil {
				return
			}
			go func() {
				path, err := pickOpenFile("Open Aperture Project", "Aperture Project (*.aperture)", "*.aperture")
				if err != nil {
					if errors.Is(err, filedialog.ErrCanceled) {
						return
					}
					ctrl.PushToast(appbase.ToastError, fmt.Sprintf("Open project failed: %v", err), 5*time.Second)
					return
				}
				path = strings.TrimSpace(path)
				if path == "" {
					return
				}
				queueUnlock := func() {
					entry := startscreen.ProjectEntry{
						Name:      strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)),
						Path:      path,
						Encrypted: true,
					}
					if fi, statErr := os.Stat(path); statErr == nil {
						entry.Modified = fi.ModTime()
						entry.SizeBytes = fi.Size()
					}
					s.mu.Lock()
					s.pendingUnlock = &entry
					s.mu.Unlock()
					ctrl.MarkDirty(app.DirtyLayout)
				}
				if locked, encErr := storage.IsEncryptedVaultFile(path); encErr == nil && locked {
					queueUnlock()
					return
				}
				if err := ctrl.OpenLocalProject(path, ""); err != nil {
					if errors.Is(err, storage.ErrVaultLocked) {
						queueUnlock()
						return
					}
					ctrl.PushToast(appbase.ToastError, fmt.Sprintf("Open project failed: %v", err), 5*time.Second)
					return
				}
				ctrl.PushToast(appbase.ToastSuccess, fmt.Sprintf("Opened %s", filepath.Base(path)), 3*time.Second)
				ctrl.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
			}()
		},
		OnBlankWorkspace: func() error {
			ctrl := s.boundCtrl()
			if ctrl == nil {
				return nil
			}
			if err := ctrl.LoadReferenceAircraft("blank"); err != nil {
				return err
			}
			s.ClearPasswordEditors()
			ctrl.SetStartScreenOpen(false)
			ctrl.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
			return nil
		},
		OnThemeToggle: func(_ bool) {
			if ctrl := s.boundCtrl(); ctrl != nil {
				ctrl.MarkDirty(app.DirtyTheme)
			}
		},
	})
	s.RefreshProjects()
	return s
}

func (s *StartScreen) bindCtrl(ctrl *app.Controller) {
	s.mu.Lock()
	s.ctrl = ctrl
	s.mu.Unlock()
}

// SetHeaderRight registers an optional right-aligned status widget (such as the
// live license/account StatusPill) rendered inside the Start Screen top bar.
func (s *StartScreen) SetHeaderRight(fn func(gtx layout.Context, th *theme.Theme) layout.Dimensions) {
	s.mu.Lock()
	s.headerRight = fn
	s.mu.Unlock()
}

// SetAppIcon registers an optional application logo renderer (drawn at sizePx x sizePx)
// in the Start Screen top bar.
func (s *StartScreen) SetAppIcon(fn func(gtx layout.Context, sizePx int) layout.Dimensions) {
	s.mu.Lock()
	s.appIcon = fn
	s.mu.Unlock()
}

func (s *StartScreen) boundCtrl() *app.Controller {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ctrl
}

// RefreshProjects rescans the local projects directory for .aperture files.
func (s *StartScreen) RefreshProjects() {
	entries := app.ScanLocalProjects(s.projectsDir)
	s.hub.SetProjects(toStartScreenEntries(entries))
}

// SetActiveSection switches the active left-rail section (0=Local, 1=Remote, 2=Quick Test).
func (s *StartScreen) SetActiveSection(section int) {
	if section == StartSectionQuickTest {
		s.hub.SetActiveSection(startscreen.SectionTemplates)
		return
	}
	s.hub.SetActiveSection(startscreen.SectionProjects)
}

// SetEncryptEnabled configures the Zero-Knowledge AES-256-GCM toggle.
func (s *StartScreen) SetEncryptEnabled(on bool) {
	s.hub.SetEncryptEnabled(on)
}

// SetProjectName sets the New Project draft name.
func (s *StartScreen) SetProjectName(name string) {
	s.mu.Lock()
	s.draftName = name
	s.mu.Unlock()
}

// SetDraftPasswords records draft passphrase fields for test harnesses.
func (s *StartScreen) SetDraftPasswords(pass, confirm string) {
	s.mu.Lock()
	s.draftPass = pass
	s.draftConfirm = confirm
	s.mu.Unlock()
}

// SelectUnlockTarget opens the docked Vault Unlock Strip for entry.
func (s *StartScreen) SelectUnlockTarget(entry app.LocalProjectEntry, errMsg string) {
	s.hub.OpenUnlockPrompt(startscreen.ProjectEntry{
		Name:      entry.Name,
		Path:      entry.Path,
		Modified:  entry.ModTime,
		SizeBytes: entry.SizeBytes,
		Encrypted: entry.Encrypted,
	}, errMsg)
}

// ClearPasswordEditors wipes all sensitive Gio editor buffers immediately.
func (s *StartScreen) ClearPasswordEditors() {
	s.hub.ClearSecrets()
	s.mu.Lock()
	s.draftName = ""
	s.draftPass = ""
	s.draftConfirm = ""
	s.mu.Unlock()
}

// HasDraftText reports whether any cleared form or secret editor still holds text.
func (s *StartScreen) HasDraftText() bool {
	s.mu.Lock()
	hasDraft := s.draftName != "" || s.draftPass != "" || s.draftConfirm != ""
	s.mu.Unlock()
	return hasDraft || s.hub.HasDraftSecrets()
}

// PasswordStrength returns (score 0..4, label, semantic tone) for a candidate passphrase.
func PasswordStrength(pw string) (int, string, components.Tone) {
	score, lbl, tone := startscreen.PasswordStrength(pw)
	if lbl == "Very strong" {
		lbl = "Very Strong"
	}
	return score, lbl, tone
}

// ShortenPath left-truncates p to at most maxRunes runes while preserving the trailing
// filename/extension and UTF-8 validity.
func ShortenPath(p string, maxRunes int) string {
	return startscreen.ShortenPath(p, maxRunes)
}

// Layout renders the full-bleed industrial Aperture Project Manager via startscreen.Hub.
func (s *StartScreen) Layout(gtx layout.Context, th *theme.Theme, ctrl *app.Controller) layout.Dimensions {
	s.bindCtrl(ctrl)
	s.mu.Lock()
	pending := s.pendingUnlock
	s.pendingUnlock = nil
	s.mu.Unlock()
	if pending != nil {
		s.hub.OpenUnlockPrompt(*pending, "")
	}
	return s.hub.Layout(gtx, th)
}

// LayoutLockModal renders the centered AES-256-GCM vault lock / passphrase-change modal.
func (s *StartScreen) LayoutLockModal(gtx layout.Context, th *theme.Theme, ctrl *app.Controller) layout.Dimensions {
	s.bindCtrl(ctrl)
	if ctrl == nil || !ctrl.IsLockModalOpen() {
		if s.hub.IsLockModalOpen() {
			s.hub.CloseLockModal()
		}
		return layout.Dimensions{}
	}
	if !s.hub.IsLockModalOpen() {
		s.hub.OpenLockModal(startscreen.ProjectEntry{
			Name:      ctrl.ProjectName,
			Path:      ctrl.ProjectPath,
			Encrypted: ctrl.IsProjectEncrypted(),
		}, ctrl.IsProjectEncrypted())
	}
	dims := s.hub.LayoutLockModal(gtx, th)
	if !s.hub.IsLockModalOpen() {
		ctrl.SetLockModalOpen(false)
	}
	return dims
}

func toStartScreenEntries(entries []app.LocalProjectEntry) []startscreen.ProjectEntry {
	out := make([]startscreen.ProjectEntry, len(entries))
	for i, e := range entries {
		out[i] = startscreen.ProjectEntry{
			Name:      e.Name,
			Path:      e.Path,
			Modified:  e.ModTime,
			SizeBytes: e.SizeBytes,
			Encrypted: e.Encrypted,
		}
	}
	return out
}
