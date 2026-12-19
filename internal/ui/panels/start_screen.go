package panels

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
	"weak"

	"github.com/NullPunktsystems/santokki/layout"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/manifest"
	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/storage"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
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

	mu                 sync.Mutex
	ctrl               *app.Controller
	headerRight        func(gtx layout.Context, th *theme.Theme) layout.Dimensions
	appIcon            func(gtx layout.Context, sizePx int) layout.Dimensions
	onStartWalkthrough func(WalkthroughID)
	pendingUnlock      *startscreen.ProjectEntry
	draftName          string
	draftPass          string
	draftConfirm       string
}

const walkthroughTemplatePrefix = "walkthrough:"

// IsWalkthroughTemplateID reports whether id refers to a StartScreen guided
// 5-minute blank-canvas walkthrough template and returns its WalkthroughID.
func IsWalkthroughTemplateID(id string) (WalkthroughID, bool) {
	trimmed := strings.TrimSpace(id)
	if !strings.HasPrefix(trimmed, walkthroughTemplatePrefix) {
		return "", false
	}
	wid := WalkthroughID(strings.TrimPrefix(trimmed, walkthroughTemplatePrefix))
	switch wid {
	case WalkthroughUAV2M, WalkthroughFlyingWing, WalkthroughSoundingRocket:
		return wid, true
	default:
		return "", false
	}
}

// SetOnStartWalkthrough registers a callback invoked when the user launches one
// of the 5-minute guided blank-canvas walkthroughs from the Start Screen.
func (s *StartScreen) SetOnStartWalkthrough(fn func(WalkthroughID)) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.onStartWalkthrough = fn
	s.mu.Unlock()
}

// NewStartScreen initializes the Start Screen and scans the local projects directory.
func NewStartScreen(projectsDir string) *StartScreen {
	if strings.TrimSpace(projectsDir) == "" {
		projectsDir = app.DefaultProjectsDir()
	}
	presets := manifest.StartScreenPresets()
	wizards := ScaleProjectWizards()
	templates := make([]startscreen.TemplateCard, 0, len(presets)+len(wizards)+4)
	templates = append(templates,
		startscreen.TemplateCard{
			ID:          "blank",
			Title:       "Blank Airframe Workspace",
			Description: "Start from a clean parametric airframe canvas with default reference dimensions.",
			Tag:         "BLANK",
		},
		startscreen.TemplateCard{
			ID:          walkthroughTemplatePrefix + string(WalkthroughUAV2M),
			Title:       "Guided: 2m UAV (5-Min Walkthrough)",
			Description: "Interactive blank-canvas guide: build, stabilize, and verify a 2 m electric fixed-wing UAV.",
			Tag:         "GUIDE",
		},
		startscreen.TemplateCard{
			ID:          walkthroughTemplatePrefix + string(WalkthroughFlyingWing),
			Title:       "Guided: Flying Wing (5-Min Walkthrough)",
			Description: "Interactive blank-canvas guide: design a swept tailless wing with reflex camber and elevons.",
			Tag:         "GUIDE",
		},
		startscreen.TemplateCard{
			ID:          walkthroughTemplatePrefix + string(WalkthroughSoundingRocket),
			Title:       "Guided: Sounding Rocket (5-Min Walkthrough)",
			Description: "Interactive blank-canvas guide: assemble a 4-fin Von Karman rocket and verify Barrowman stability.",
			Tag:         "GUIDE",
		},
	)
	for _, w := range wizards {
		templates = append(templates, startscreen.TemplateCard{
			ID:          w.ID,
			Title:       w.Name,
			Description: w.Description,
			Tag:         w.Tag,
		})
	}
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
			baseTmpl := tmpl
			walkID, isWalk := IsWalkthroughTemplateID(tmpl)
			if IsScaleWizardID(tmpl) || isWalk {
				baseTmpl = "blank"
			}
			err := ctrl.CreateNewProjectLocal(req.Name, baseTmpl, path, req.Encrypt, req.Password)
			if err == nil && IsScaleWizardID(tmpl) {
				if wErr := ApplyScaleProjectWizard(ctrl, tmpl, req.Name); wErr != nil {
					err = wErr
				} else {
					_, _ = ctrl.SaveActiveProject(context.Background())
				}
			}
			if err == nil {
				s.RefreshProjects()
				if isWalk {
					s.mu.Lock()
					cb := s.onStartWalkthrough
					s.mu.Unlock()
					if cb != nil {
						cb(walkID)
					}
				}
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

// ScaleWizardSpec defines one scale-aware New-Project Wizard on the Start Screen
// (#90), configuring initial airframe geometry, reference flight condition,
// viewport grid scale, slider bounds metadata, and propulsion defaults.
type ScaleWizardSpec struct {
	ID          string
	Name        string
	Tag         string
	Description string
	Category    string
	SpanM       float64
	LengthM     float64
	CruiseMS    float64
	CruiseMach  float64
	CruiseAltM  float64
	GridScaleM  float64
	MinSliderM  float64
	MaxSliderM  float64
	PropType    string
}

var scaleProjectWizards = []ScaleWizardSpec{
	{
		ID: "wizard_micro_uav", Name: "Micro / 2m UAV", Tag: "WIZARD", Category: "uav",
		Description: "2.0 m span electric UAV (18 m/s cruise, 0.25 m grid, sub-meter bounds, 4S LiPo + BEMT prop).",
		SpanM: 2.0, LengthM: 1.15, CruiseMS: 18.0, CruiseAltM: 150.0,
		GridScaleM: 0.25, MinSliderM: 0.02, MaxSliderM: 3.0, PropType: "electric",
	},
	{
		ID: "wizard_glider", Name: "Glider", Tag: "WIZARD", Category: "glider",
		Description: "15.0 m high-AR sailplane (28 m/s cruise, 0.50 m grid, electric sustainer defaults).",
		SpanM: 15.0, LengthM: 6.8, CruiseMS: 28.0, CruiseAltM: 1200.0,
		GridScaleM: 0.50, MinSliderM: 0.05, MaxSliderM: 20.0, PropType: "electric",
	},
	{
		ID: "wizard_ga", Name: "General Aviation", Tag: "WIZARD", Category: "ga",
		Description: "11.0 m span GA aircraft (65 m/s cruise, 1.0 m grid, piston + BEMT propeller defaults).",
		SpanM: 11.0, LengthM: 8.2, CruiseMS: 65.0, CruiseAltM: 2400.0,
		GridScaleM: 1.0, MinSliderM: 0.10, MaxSliderM: 18.0, PropType: "piston_prop",
	},
	{
		ID: "wizard_transport", Name: "Transport", Tag: "WIZARD", Category: "airliner",
		Description: "35.0 m span transport airliner (Mach 0.80 cruise, 2.0 m grid, twin high-BPR turbofans).",
		SpanM: 35.0, LengthM: 37.5, CruiseMach: 0.80, CruiseAltM: 10600.0,
		GridScaleM: 2.0, MinSliderM: 0.25, MaxSliderM: 60.0, PropType: "turbofan",
	},
	{
		ID: "wizard_sounding_rocket", Name: "Sounding Rocket", Tag: "WIZARD", Category: "rocket",
		Description: "2.4 m axisymmetric rocket + 4 radial fins (Mach 1.8, 0.25 m grid, solid motor + Barrowman CP).",
		SpanM: 0.42, LengthM: 2.4, CruiseMach: 1.80, CruiseAltM: 3000.0,
		GridScaleM: 0.25, MinSliderM: 0.01, MaxSliderM: 6.0, PropType: "rocket",
	},
}

// ScaleProjectWizards returns the 5 scale-aware Start Screen project wizards.
func ScaleProjectWizards() []ScaleWizardSpec {
	out := make([]ScaleWizardSpec, len(scaleProjectWizards))
	copy(out, scaleProjectWizards)
	return out
}

// IsScaleWizardID reports whether id matches one of the 5 scale-aware wizards.
func IsScaleWizardID(id string) bool {
	_, ok := lookupScaleWizard(id)
	return ok
}

func lookupScaleWizard(id string) (ScaleWizardSpec, bool) {
	id = strings.TrimSpace(id)
	for _, w := range scaleProjectWizards {
		if w.ID == id {
			return w, true
		}
	}
	return ScaleWizardSpec{}, false
}

var (
	scaleWizardMu  sync.RWMutex
	scaleWizardMap = make(map[weak.Pointer[app.Controller]]ScaleWizardSpec)
)

func setActiveScaleWizard(ctrl *app.Controller, spec ScaleWizardSpec) {
	if ctrl == nil {
		return
	}
	wp := weak.Make(ctrl)
	scaleWizardMu.Lock()
	_, existed := scaleWizardMap[wp]
	scaleWizardMap[wp] = spec
	scaleWizardMu.Unlock()
	if !existed {
		runtime.AddCleanup(ctrl, func(k weak.Pointer[app.Controller]) {
			scaleWizardMu.Lock()
			delete(scaleWizardMap, k)
			scaleWizardMu.Unlock()
		}, wp)
	}
}

// ActiveScaleWizard returns the active scale-wizard metadata for ctrl, if any.
func ActiveScaleWizard(ctrl *app.Controller) (ScaleWizardSpec, bool) {
	if ctrl == nil {
		return ScaleWizardSpec{}, false
	}
	wp := weak.Make(ctrl)
	scaleWizardMu.RLock()
	spec, ok := scaleWizardMap[wp]
	scaleWizardMu.RUnlock()
	return spec, ok
}

// BuildScaleWizardModel constructs a valid, finite AircraftModel for one of the
// 5 scale-aware project wizards (#90).
func BuildScaleWizardModel(wizardID, projectName string) (*model.AircraftModel, ScaleWizardSpec, error) {
	spec, ok := lookupScaleWizard(wizardID)
	if !ok {
		return nil, ScaleWizardSpec{}, fmt.Errorf("unknown scale wizard %q", wizardID)
	}
	name := strings.TrimSpace(projectName)
	if name == "" {
		name = spec.Name
	}
	var m *model.AircraftModel
	switch spec.ID {
	case "wizard_micro_uav":
		m = buildMicroUAVWizardModel(name)
	case "wizard_glider":
		m = buildGliderWizardModel(name)
	case "wizard_ga":
		m = buildGAWizardModel(name)
	case "wizard_transport":
		m = buildTransportWizardModel(name)
	case "wizard_sounding_rocket":
		m = buildSoundingRocketWizardModel(name)
	}
	return m, spec, nil
}

// ApplyScaleProjectWizard loads the chosen scale-aware wizard model into ctrl,
// applies its reference flight condition, and records its grid/slider metadata.
func ApplyScaleProjectWizard(ctrl *app.Controller, wizardID, projectName string) error {
	if ctrl == nil {
		return fmt.Errorf("controller is nil")
	}
	m, spec, err := BuildScaleWizardModel(wizardID, projectName)
	if err != nil {
		return err
	}
	if err := ctrl.SetModel(m); err != nil {
		return err
	}
	ctrl.SetAeroAltM(spec.CruiseAltM)
	if spec.CruiseMach > 0 {
		ctrl.SetAeroMach(spec.CruiseMach)
	} else if spec.CruiseMS > 0 {
		ctrl.SetAeroVelocityMS(spec.CruiseMS)
	}
	setActiveScaleWizard(ctrl, spec)
	return nil
}

func makeEllipticFuse(id, name string, stations [][4]float64) model.FuselageSpec {
	secs := make([]model.FuselageSection, len(stations))
	for i, s := range stations {
		shape := "ellipse"
		if s[2] <= 0.002 && s[3] <= 0.002 {
			shape = "point"
		}
		secs[i] = model.FuselageSection{StationX: s[0], CenterZ: s[1], Width: s[2], Height: s[3], Shape: shape}
	}
	return model.FuselageSpec{ID: id, Name: name, Role: "fuselage", Sections: secs}
}

func diagInertia(ixx, iyy, izz float64) math3d.Mat3 {
	return math3d.Mat3{ixx, 0, 0, 0, iyy, 0, 0, 0, izz}
}

func buildMicroUAVWizardModel(name string) *model.AircraftModel {
	afMain := model.AirfoilSpec{Type: "naca4", Code: "2412"}
	afTail := model.AirfoilSpec{Type: "naca4", Code: "0010"}
	return &model.AircraftModel{
		Schema: model.SchemaAircraft,
		Meta:   model.AircraftMetadata{ID: "wizard-micro-uav", Name: name, Classification: "uav", Description: "2m Electric Reconnaissance UAV"},
		Ref:    model.ReferenceGeom{SRef: 0.42, BRef: 2.00, CRef: 0.21, MRCCAD: math3d.Vec3{X: 0.42, Y: 0, Z: 0.02}},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{
				makeEllipticFuse("fuse_uav", "UAV Fuselage", [][4]float64{
					{0.00, 0.00, 0.001, 0.001}, {0.12, 0.00, 0.09, 0.09}, {0.45, 0.01, 0.12, 0.11}, {0.82, 0.01, 0.07, 0.07}, {1.15, 0.02, 0.025, 0.025},
				}),
			},
			Wings: []model.WingSpec{
				{
					ID: "wing_main", Name: "Main Wing", Role: "main_wing", Symmetric: true,
					OriginCAD: math3d.Vec3{X: 0.34, Y: 0, Z: 0.04}, Incidence: 0.035,
					ControlResponses: model.WingControlResponses{TrailingEdge: true, Roll: 0.85, Flap: 0.40},
					Sections: []model.WingSection{
						{SpanY: 0.00, Chord: 0.24, Dihedral: 0.04, Airfoil: afMain},
						{SpanY: 0.65, Chord: 0.21, Dihedral: 0.04, TwistRad: -0.02, Airfoil: afMain},
						{SpanY: 1.00, Chord: 0.15, Dihedral: 0.06, TwistRad: -0.035, Airfoil: afMain},
					},
				},
				{
					ID: "hstab", Name: "Horizontal Stabilizer", Role: "hstab", Symmetric: true,
					OriginCAD: math3d.Vec3{X: 0.98, Y: 0, Z: 0.03},
					ControlResponses: model.WingControlResponses{TrailingEdge: true, Pitch: 1.0},
					Sections: []model.WingSection{{SpanY: 0.00, Chord: 0.12, Airfoil: afTail}, {SpanY: 0.32, Chord: 0.09, Airfoil: afTail}},
				},
				{
					ID: "vstab", Name: "Vertical Fin", Role: "vstab", Symmetric: false,
					OriginCAD: math3d.Vec3{X: 0.96, Y: 0, Z: 0.03},
					ControlResponses: model.WingControlResponses{TrailingEdge: true, Yaw: 1.0},
					Sections: []model.WingSection{
						{SpanY: 0.00, Chord: 0.14, Dihedral: math.Pi / 2, Airfoil: afTail},
						{SpanY: 0.22, Chord: 0.09, Dihedral: math.Pi / 2, SweepRad: 0.22, Airfoil: afTail},
					},
				},
			},
		},
		Propulsion: []model.PropulsionSpec{{
			ID: "prop_uav_1", Name: "Brushless Outrunner + 14x7 Prop", Type: "electric", Count: 1,
			ThrustPointCAD: math3d.Vec3{X: 0.02, Y: 0, Z: 0.0}, MaxThrustN: 28.0, PowerW: 420.0,
			PropDiamM: 0.3556, PropBlades: 2, BatteryCapacityAh: 5.0, BatteryCellsS: 4,
		}},
		MassItems: []model.MassItem{
			{ID: "airframe", Name: "Airframe Structure", Category: "structure", MassKg: 1.15, CGCAD: math3d.Vec3{X: 0.45, Y: 0, Z: 0.02}, InertiaKgM2: diagInertia(0.14, 0.10, 0.22)},
			{ID: "battery", Name: "4S 5000mAh LiPo", Category: "systems", MassKg: 0.55, CGCAD: math3d.Vec3{X: 0.32, Y: 0, Z: 0.0}, InertiaKgM2: diagInertia(0.02, 0.02, 0.04)},
			{ID: "avionics", Name: "Autopilot + EO Payload", Category: "payload", MassKg: 0.50, CGCAD: math3d.Vec3{X: 0.26, Y: 0, Z: 0.0}, InertiaKgM2: diagInertia(0.02, 0.02, 0.04)},
		},
		Structure: model.StructureSpec{NLimitPos: 4.0, NLimitNeg: -2.0, SafetyFactor: 1.5, FrontSparFrac: 0.22, RearSparFrac: 0.65, MaterialSpec: "Carbon/Epoxy Prepreg"},
		FCS:       model.FCSSpec{Architecture: "sas"},
	}
}

func buildGliderWizardModel(name string) *model.AircraftModel {
	afMain := model.AirfoilSpec{Type: "naca4", Code: "2414"}
	afTail := model.AirfoilSpec{Type: "naca4", Code: "0010"}
	return &model.AircraftModel{
		Schema: model.SchemaAircraft,
		Meta:   model.AircraftMetadata{ID: "wizard-glider", Name: name, Classification: "glider", Description: "15m High-AR Sailplane with Electric Sustainer"},
		Ref:    model.ReferenceGeom{SRef: 10.2, BRef: 15.0, CRef: 0.70, MRCCAD: math3d.Vec3{X: 2.35, Y: 0, Z: 0.05}},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{
				makeEllipticFuse("fuse_glider", "Sailplane Pod & Boom", [][4]float64{
					{0.00, 0.00, 0.001, 0.001}, {0.55, 0.02, 0.52, 0.62}, {1.90, 0.04, 0.64, 0.78},
					{3.20, 0.06, 0.32, 0.36}, {5.80, 0.09, 0.16, 0.18}, {6.80, 0.10, 0.10, 0.12},
				}),
			},
			Wings: []model.WingSpec{
				{
					ID: "wing_main", Name: "High-AR Sailplane Wing", Role: "main_wing", Symmetric: true,
					OriginCAD: math3d.Vec3{X: 2.05, Y: 0, Z: 0.15}, Incidence: 0.025,
					ControlResponses: model.WingControlResponses{TrailingEdge: true, Roll: 0.80, Flap: 0.50},
					Sections: []model.WingSection{
						{SpanY: 0.00, Chord: 0.88, Dihedral: 0.045, Airfoil: afMain},
						{SpanY: 4.50, Chord: 0.68, Dihedral: 0.045, TwistRad: -0.015, Airfoil: afMain},
						{SpanY: 7.50, Chord: 0.38, Dihedral: 0.065, TwistRad: -0.03, Airfoil: afMain},
					},
				},
				{
					ID: "hstab", Name: "T-Tail Stabilizer", Role: "hstab", Symmetric: true,
					OriginCAD: math3d.Vec3{X: 6.25, Y: 0, Z: 1.15},
					ControlResponses: model.WingControlResponses{TrailingEdge: true, Pitch: 1.0},
					Sections: []model.WingSection{{SpanY: 0.00, Chord: 0.48, Airfoil: afTail}, {SpanY: 1.35, Chord: 0.32, Airfoil: afTail}},
				},
				{
					ID: "vstab", Name: "Vertical Fin", Role: "vstab", Symmetric: false,
					OriginCAD: math3d.Vec3{X: 5.95, Y: 0, Z: 0.10},
					ControlResponses: model.WingControlResponses{TrailingEdge: true, Yaw: 1.0},
					Sections: []model.WingSection{
						{SpanY: 0.00, Chord: 0.72, Dihedral: math.Pi / 2, Airfoil: afTail},
						{SpanY: 1.15, Chord: 0.46, Dihedral: math.Pi / 2, SweepRad: 0.25, Airfoil: afTail},
					},
				},
			},
		},
		Propulsion: []model.PropulsionSpec{{
			ID: "prop_sustainer", Name: "Electric Sustainer + Folding Prop", Type: "electric", Count: 1,
			ThrustPointCAD: math3d.Vec3{X: 2.90, Y: 0, Z: 0.65}, MaxThrustN: 180.0, PowerW: 6000.0,
			PropDiamM: 0.68, PropBlades: 2, BatteryCapacityAh: 20.0, BatteryCellsS: 12,
		}},
		MassItems: []model.MassItem{
			{ID: "airframe", Name: "Composite Sailplane Airframe", Category: "structure", MassKg: 235.0, CGCAD: math3d.Vec3{X: 2.45, Y: 0, Z: 0.10}, InertiaKgM2: diagInertia(900, 290, 1140)},
			{ID: "pilot", Name: "Pilot + Parachute", Category: "payload", MassKg: 85.0, CGCAD: math3d.Vec3{X: 1.85, Y: 0, Z: 0.05}, InertiaKgM2: diagInertia(20, 20, 40)},
		},
		Structure: model.StructureSpec{NLimitPos: 5.3, NLimitNeg: -2.65, SafetyFactor: 1.5, FrontSparFrac: 0.25, RearSparFrac: 0.60, MaterialSpec: "CFRP Spar / GFRP Skin"},
		FCS:       model.FCSSpec{Architecture: "mechanical"},
	}
}

func buildGAWizardModel(name string) *model.AircraftModel {
	afMain := model.AirfoilSpec{Type: "naca4", Code: "2412"}
	afTail := model.AirfoilSpec{Type: "naca4", Code: "0012"}
	return &model.AircraftModel{
		Schema: model.SchemaAircraft,
		Meta:   model.AircraftMetadata{ID: "wizard-ga", Name: name, Classification: "ga", Description: "Single-Engine 4-Seat General Aviation Trainer"},
		Ref:    model.ReferenceGeom{SRef: 16.2, BRef: 11.0, CRef: 1.49, MRCCAD: math3d.Vec3{X: 2.65, Y: 0, Z: 0.10}},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{
				makeEllipticFuse("fuse_ga", "GA Fuselage", [][4]float64{
					{0.00, 0.00, 0.001, 0.001}, {0.35, 0.00, 0.85, 0.78}, {1.55, 0.08, 1.24, 1.32},
					{3.65, 0.12, 1.18, 1.26}, {6.40, 0.15, 0.42, 0.56}, {8.20, 0.18, 0.14, 0.22},
				}),
			},
			Wings: []model.WingSpec{
				{
					ID: "wing_main", Name: "Main Wing", Role: "main_wing", Symmetric: true, FuelTank: true,
					OriginCAD: math3d.Vec3{X: 2.20, Y: 0, Z: 0.58}, Incidence: 0.03,
					ControlResponses: model.WingControlResponses{TrailingEdge: true, Roll: 0.85, Flap: 0.60},
					Sections: []model.WingSection{
						{SpanY: 0.00, Chord: 1.62, Dihedral: 0.03, Airfoil: afMain},
						{SpanY: 2.80, Chord: 1.56, Dihedral: 0.03, Airfoil: afMain},
						{SpanY: 5.50, Chord: 1.15, Dihedral: 0.03, TwistRad: -0.025, Airfoil: afMain},
					},
				},
				{
					ID: "hstab", Name: "Horizontal Stabilizer", Role: "hstab", Symmetric: true,
					OriginCAD: math3d.Vec3{X: 7.05, Y: 0, Z: 0.24},
					ControlResponses: model.WingControlResponses{TrailingEdge: true, Pitch: 1.0},
					Sections: []model.WingSection{{SpanY: 0.00, Chord: 1.05, Airfoil: afTail}, {SpanY: 1.75, Chord: 0.68, Airfoil: afTail}},
				},
				{
					ID: "vstab", Name: "Vertical Fin", Role: "vstab", Symmetric: false,
					OriginCAD: math3d.Vec3{X: 6.75, Y: 0, Z: 0.25},
					ControlResponses: model.WingControlResponses{TrailingEdge: true, Yaw: 1.0},
					Sections: []model.WingSection{
						{SpanY: 0.00, Chord: 1.35, Dihedral: math.Pi / 2, Airfoil: afTail},
						{SpanY: 1.55, Chord: 0.62, Dihedral: math.Pi / 2, SweepRad: 0.42, Airfoil: afTail},
					},
				},
			},
		},
		Propulsion: []model.PropulsionSpec{{
			ID: "prop_ga_piston", Name: "180 hp Boxer Piston + 1.90m Prop", Type: "piston_prop", Count: 1,
			ThrustPointCAD: math3d.Vec3{X: 0.05, Y: 0, Z: 0.0}, MaxThrustN: 2800.0, PowerW: 134226.0, PropDiamM: 1.90, PropBlades: 2,
		}},
		MassItems: []model.MassItem{
			{ID: "airframe", Name: "GA Airframe & Engine", Category: "structure", MassKg: 760.0, FuelMassKg: 155.0, CGCAD: math3d.Vec3{X: 2.55, Y: 0, Z: 0.12}, InertiaKgM2: diagInertia(1200, 1700, 2500)},
			{ID: "occupants", Name: "Crew & Baggage", Category: "payload", MassKg: 195.0, CGCAD: math3d.Vec3{X: 2.75, Y: 0, Z: 0.10}, InertiaKgM2: diagInertia(85, 124, 166)},
		},
		Structure: model.StructureSpec{NLimitPos: 3.8, NLimitNeg: -1.52, SafetyFactor: 1.5, FrontSparFrac: 0.18, RearSparFrac: 0.62, MaterialSpec: "AMS-4037 (2024-T3)"},
		FCS:       model.FCSSpec{Architecture: "mechanical"},
	}
}

func buildTransportWizardModel(name string) *model.AircraftModel {
	afMain := model.AirfoilSpec{Type: "sc2", Code: "SC(2)-0714"}
	afTail := model.AirfoilSpec{Type: "naca4", Code: "0012"}
	return &model.AircraftModel{
		Schema: model.SchemaAircraft,
		Meta:   model.AircraftMetadata{ID: "wizard-transport", Name: name, Classification: "airliner", Description: "Single-Aisle Transonic Transport (Mach 0.80)"},
		Ref:    model.ReferenceGeom{SRef: 124.0, BRef: 35.0, CRef: 3.85, MRCCAD: math3d.Vec3{X: 17.8, Y: 0, Z: 0.0}},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{
				makeEllipticFuse("fuse_transport", "Pressurized Cabin Fuselage", [][4]float64{
					{0.00, -0.30, 0.001, 0.001}, {2.40, -0.10, 2.70, 2.85}, {5.50, 0.00, 3.95, 4.10},
					{27.50, 0.00, 3.95, 4.10}, {33.50, 0.55, 2.20, 2.35}, {37.50, 0.95, 0.45, 0.55},
				}),
			},
			Wings: []model.WingSpec{
				{
					ID: "wing_main", Name: "Swept Supercritical Wing", Role: "main_wing", Symmetric: true, FuelTank: true,
					OriginCAD: math3d.Vec3{X: 13.8, Y: 0, Z: -0.75}, Incidence: 0.025,
					ControlResponses: model.WingControlResponses{TrailingEdge: true, Roll: 0.80, Flap: 0.75, Airbrake: 0.60},
					Sections: []model.WingSection{
						{SpanY: 0.00, Chord: 6.20, SweepRad: 0.44, Dihedral: 0.09, SweepFrac: 0.25, Airfoil: afMain},
						{SpanY: 6.50, Chord: 4.10, SweepRad: 0.44, Dihedral: 0.09, SweepFrac: 0.25, TwistRad: -0.02, Airfoil: afMain},
						{SpanY: 17.50, Chord: 1.65, SweepRad: 0.44, Dihedral: 0.09, SweepFrac: 0.25, TwistRad: -0.05, Airfoil: afMain},
					},
				},
				{
					ID: "hstab", Name: "Horizontal Tailplane", Role: "hstab", Symmetric: true,
					OriginCAD: math3d.Vec3{X: 31.8, Y: 0, Z: 0.70},
					ControlResponses: model.WingControlResponses{TrailingEdge: true, Pitch: 1.0},
					Sections: []model.WingSection{
						{SpanY: 0.00, Chord: 3.60, SweepRad: 0.52, Dihedral: 0.10, SweepFrac: 0.25, Airfoil: afTail},
						{SpanY: 6.20, Chord: 1.45, SweepRad: 0.52, Dihedral: 0.10, SweepFrac: 0.25, Airfoil: afTail},
					},
				},
				{
					ID: "vstab", Name: "Vertical Stabilizer", Role: "vstab", Symmetric: false,
					OriginCAD: math3d.Vec3{X: 29.8, Y: 0, Z: 1.25},
					ControlResponses: model.WingControlResponses{TrailingEdge: true, Yaw: 1.0},
					Sections: []model.WingSection{
						{SpanY: 0.00, Chord: 5.20, Dihedral: math.Pi / 2, SweepRad: 0.58, SweepFrac: 0.25, Airfoil: afTail},
						{SpanY: 6.10, Chord: 1.85, Dihedral: math.Pi / 2, SweepRad: 0.58, SweepFrac: 0.25, Airfoil: afTail},
					},
				},
			},
		},
		Propulsion: []model.PropulsionSpec{
			{ID: "eng_port", Name: "High-BPR Turbofan (Port)", Type: "turbofan", Count: 1, ThrustPointCAD: math3d.Vec3{X: 15.2, Y: -5.6, Z: -1.45}, MaxThrustN: 120000.0, BypassRatio: 9.0, OPR: 38.0, TITMaxK: 1650.0},
			{ID: "eng_stbd", Name: "High-BPR Turbofan (Starboard)", Type: "turbofan", Count: 1, ThrustPointCAD: math3d.Vec3{X: 15.2, Y: 5.6, Z: -1.45}, MaxThrustN: 120000.0, BypassRatio: 9.0, OPR: 38.0, TITMaxK: 1650.0},
		},
		MassItems: []model.MassItem{
			{ID: "oew", Name: "Operating Empty Weight + Wing Fuel", Category: "structure", MassKg: 42500.0, FuelMassKg: 18500.0, CGCAD: math3d.Vec3{X: 17.6, Y: 0, Z: -0.15}, InertiaKgM2: diagInertia(1.65e6, 3.50e6, 4.95e6)},
			{ID: "payload", Name: "Passengers & Cargo", Category: "payload", MassKg: 14000.0, CGCAD: math3d.Vec3{X: 17.4, Y: 0, Z: 0.0}, InertiaKgM2: diagInertia(2.0e5, 4.0e5, 5.0e5)},
		},
		Structure: model.StructureSpec{NLimitPos: 2.5, NLimitNeg: -1.0, SafetyFactor: 1.5, FrontSparFrac: 0.15, RearSparFrac: 0.65, MaterialSpec: "AMS-4045 (7075-T6)"},
		FCS:       model.FCSSpec{Architecture: "fbw_cas"},
	}
}

func buildSoundingRocketWizardModel(name string) *model.AircraftModel {
	const (
		noseLen = 0.55
		bodyDia = 0.14
		bodyLen = 2.40
	)
	noseSecs := component.BuildNoseconeSections("von_karman", noseLen, bodyDia, 10)
	secs := make([]model.FuselageSection, 0, len(noseSecs)+2)
	secs = append(secs, noseSecs...)
	secs = append(secs,
		model.FuselageSection{StationX: bodyLen - 0.12, Width: bodyDia, Height: bodyDia, Shape: "ellipse"},
		model.FuselageSection{StationX: bodyLen, Width: bodyDia * 0.85, Height: bodyDia * 0.85, Shape: "ellipse"},
	)
	afFin := model.AirfoilSpec{Type: "biconvex", ThickMax: 0.04}
	return &model.AircraftModel{
		Schema: model.SchemaAircraft,
		Meta:   model.AircraftMetadata{ID: "wizard-sounding-rocket", Name: name, Classification: "rocket", Description: "Axisymmetric Sounding Rocket with 4 Radial Fins & Solid Motor"},
		Ref:    model.ReferenceGeom{SRef: math.Pi * (bodyDia * 0.5) * (bodyDia * 0.5), BRef: 0.42, CRef: bodyDia, MRCCAD: math3d.Vec3{X: 1.32, Y: 0, Z: 0}},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{{
				ID: "rocket_body", Name: "Axisymmetric Airframe", Role: "fuselage",
				NoseconeLaw: "von_karman", NoseconeLengthM: noseLen, NoseconeBaseDiaM: bodyDia,
				Sections: secs, OpenAft: true,
			}},
			Wings: []model.WingSpec{{
				ID: "fins_radial", Name: "4-Fold Radial Stabilizer Fins", Role: "vstab", Symmetric: false, RadialCount: 4,
				OriginCAD: math3d.Vec3{X: 1.96, Y: bodyDia * 0.5, Z: 0},
				Sections: []model.WingSection{
					{SpanY: 0.00, Chord: 0.34, SweepRad: 0.58, SweepFrac: 0.0, Airfoil: afFin},
					{SpanY: 0.14, Chord: 0.14, SweepRad: 0.58, SweepFrac: 0.0, Airfoil: afFin},
				},
			}},
		},
		Propulsion: []model.PropulsionSpec{{
			ID: "stage1_solid", Name: "Stage 1 Solid APCP Motor", Type: "rocket", Count: 1,
			ThrustPointCAD: math3d.Vec3{X: bodyLen, Y: 0, Z: 0}, MaxThrustN: 3000.0,
			IspS: 245.0, BurnTimeS: 8.0, PropMassKg: 10.0, IsSolid: true,
		}},
		MassItems: []model.MassItem{
			{ID: "payload", Name: "Nose Avionics & Recovery", Category: "payload", MassKg: 4.5, CGCAD: math3d.Vec3{X: 0.65, Y: 0, Z: 0}, InertiaKgM2: diagInertia(0.02, 0.5, 0.5)},
			{ID: "airframe", Name: "Composite Airframe & Fins", Category: "structure", MassKg: 7.5, CGCAD: math3d.Vec3{X: 1.35, Y: 0, Z: 0}, InertiaKgM2: diagInertia(0.06, 4.8, 4.8)},
			{ID: "motor", Name: "Solid Motor Casing + APCP Grain", Category: "propulsion", MassKg: 3.5, FuelMassKg: 10.0, CGCAD: math3d.Vec3{X: 1.82, Y: 0, Z: 0}, InertiaKgM2: diagInertia(0.06, 4.5, 4.5)},
		},
		Structure: model.StructureSpec{NLimitPos: 18.0, NLimitNeg: -4.0, SafetyFactor: 1.5, FrontSparFrac: 0.25, RearSparFrac: 0.70, MaterialSpec: "Carbon/Epoxy Filament Wound"},
		FCS:       model.FCSSpec{Architecture: "mechanical"},
	}
}
