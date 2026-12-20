package stkui

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/NullPunktsystems/santokki/stk"

	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/filedialog"
)

// Injectable native file picker seams (Contract C3). Tests swap these vars to
// exercise File Open / Save As / Export / Selig .dat flows without OS GUI.
var (
	pickOpenFileFn = filedialog.PickOpenFile
	pickSaveFileFn = filedialog.PickSaveFile
)

type pendingDirtyAction uint8

const (
	pendingNone pendingDirtyAction = iota
	pendingNewBlank
	pendingOpen
	pendingLoadRef
	pendingQuit
)

type shellDialogState struct {
	mu sync.Mutex

	showUnsavedModal bool
	unsavedTitle     string
	unsavedMessage   string
	unsavedSaveLabel string
	pendingKind      pendingDirtyAction
	pendingArg       string

	showFilePathModal   bool
	filePathModalMode   string
	filePathModalTitle  string
	filePathModalHint   string
	filePathModalValue  string
	filePathModalAction string

	toastVisible bool
	toastLevel   string
	toastBadge   string
	toastMessage string
}

var (
	dialogStateMu  sync.Mutex
	dialogStateMap = make(map[*Shell]*shellDialogState)
)

func (s *Shell) dialogState() *shellDialogState {
	if s == nil {
		return nil
	}
	dialogStateMu.Lock()
	defer dialogStateMu.Unlock()
	st, ok := dialogStateMap[s]
	if !ok {
		st = &shellDialogState{
			unsavedTitle:        "Unsaved Changes",
			unsavedMessage:      "Save changes before continuing?",
			unsavedSaveLabel:    "Save & Continue",
			filePathModalTitle:  "Select File",
			filePathModalHint:   "Enter file path:",
			filePathModalAction: "Confirm",
			toastLevel:          "info",
			toastBadge:          "INFO",
		}
		dialogStateMap[s] = st
	}
	return st
}

func (s *Shell) cleanupDialogState() {
	if s == nil {
		return
	}
	dialogStateMu.Lock()
	delete(dialogStateMap, s)
	dialogStateMu.Unlock()
}

func invokeOpenPicker(title, filterLabel, pattern string) (string, error) {
	fn := pickOpenFileFn
	if fn == nil {
		return "", filedialog.ErrUnavailable
	}
	if testing.Testing() && reflect.ValueOf(fn).Pointer() == reflect.ValueOf(filedialog.PickOpenFile).Pointer() {
		return "", filedialog.ErrUnavailable
	}
	return fn(title, filterLabel, pattern)
}

func invokeSavePicker(title, defaultName, filterLabel, pattern string) (string, error) {
	fn := pickSaveFileFn
	if fn == nil {
		return "", filedialog.ErrUnavailable
	}
	if testing.Testing() && reflect.ValueOf(fn).Pointer() == reflect.ValueOf(filedialog.PickSaveFile).Pointer() {
		return "", filedialog.ErrUnavailable
	}
	return fn(title, defaultName, filterLabel, pattern)
}

func normalizeToastLevel(level string) (norm, badge string) {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "ok", "success":
		return "ok", "OK"
	case "warn", "warning":
		return "warn", "WARN"
	case "error", "err":
		return "error", "ERROR"
	default:
		return "info", "INFO"
	}
}

// setStatusToast displays a non-blocking status/toast banner in .stk (Contract C3).
// Supported levels: "info", "ok", "warn", "error".
func (s *Shell) setStatusToast(level, msg string) {
	if s == nil {
		return
	}
	norm, badge := normalizeToastLevel(level)
	trimmed := strings.TrimSpace(msg)
	ds := s.dialogState()
	ds.mu.Lock()
	ds.toastVisible = trimmed != ""
	ds.toastLevel = norm
	ds.toastBadge = badge
	ds.toastMessage = trimmed
	ds.mu.Unlock()
	if trimmed != "" {
		s.setAsyncStatusHint(trimmed)
	}
}

func (s *Shell) statusToastSnapshot() (visible bool, level, msg string) {
	if s == nil {
		return false, "", ""
	}
	ds := s.dialogState()
	ds.mu.Lock()
	defer ds.mu.Unlock()
	return ds.toastVisible, ds.toastLevel, ds.toastMessage
}

func (s *Shell) dismissStatusToast() {
	if s == nil {
		return
	}
	ds := s.dialogState()
	ds.mu.Lock()
	ds.toastVisible = false
	ds.mu.Unlock()
}

func (s *Shell) isUnsavedModalOpen() bool {
	if s == nil {
		return false
	}
	ds := s.dialogState()
	ds.mu.Lock()
	defer ds.mu.Unlock()
	return ds.showUnsavedModal
}

func (s *Shell) hasDialogModalOpen() bool {
	if s == nil {
		return false
	}
	ds := s.dialogState()
	ds.mu.Lock()
	defer ds.mu.Unlock()
	return ds.showUnsavedModal || ds.showFilePathModal
}

func (s *Shell) closeDialogModals() {
	if s == nil {
		return
	}
	ds := s.dialogState()
	ds.mu.Lock()
	ds.showUnsavedModal = false
	ds.pendingKind = pendingNone
	ds.pendingArg = ""
	ds.showFilePathModal = false
	ds.filePathModalMode = ""
	ds.mu.Unlock()
}

func (s *Shell) syncDialogAndToastState(st map[string]any) {
	if s == nil || st == nil {
		return
	}
	ds := s.dialogState()
	ds.mu.Lock()
	defer ds.mu.Unlock()
	st["showUnsavedModal"] = ds.showUnsavedModal
	st["unsavedTitle"] = ds.unsavedTitle
	st["unsavedMessage"] = ds.unsavedMessage
	st["unsavedSaveLabel"] = ds.unsavedSaveLabel
	st["showFilePathModal"] = ds.showFilePathModal
	st["filePathModalTitle"] = ds.filePathModalTitle
	st["filePathModalHint"] = ds.filePathModalHint
	st["filePathModalValue"] = ds.filePathModalValue
	st["filePathModalAction"] = ds.filePathModalAction
	st["showToast"] = ds.toastVisible
	st["toastLevel"] = ds.toastLevel
	st["toastBadge"] = ds.toastBadge
	st["toastMessage"] = ds.toastMessage
}

func (s *Shell) guardUnsavedChanges(kind pendingDirtyAction, arg string) bool {
	if s == nil || s.ctrl == nil || !s.ctrl.Dirty() {
		return false
	}
	name := strings.TrimSpace(s.ctrl.ActiveAircraftShortName())
	if name == "" {
		name = "current project"
	}
	title := "Unsaved Changes"
	saveLbl := "Save & Continue"
	var msg string
	switch kind {
	case pendingNewBlank:
		msg = fmt.Sprintf("Unsaved changes to %s. Save before creating a new blank aircraft?", name)
	case pendingOpen:
		msg = fmt.Sprintf("Unsaved changes to %s. Save before opening another project?", name)
	case pendingLoadRef:
		msg = fmt.Sprintf("Unsaved changes to %s. Save before loading reference %s?", name, strings.ToUpper(strings.TrimSpace(arg)))
	case pendingQuit:
		title = "Confirm Quit"
		saveLbl = "Save & Quit"
		msg = fmt.Sprintf("Unsaved changes to %s. Save before quitting?", name)
	default:
		msg = fmt.Sprintf("Unsaved changes to %s. Save before continuing?", name)
	}
	s.closePopups()
	s.showHardwareModal = false
	s.showCmdPalette = false
	s.showQuitModal = false
	s.showSaveAsModal = false
	ds := s.dialogState()
	ds.mu.Lock()
	ds.showUnsavedModal = true
	ds.unsavedTitle = title
	ds.unsavedMessage = msg
	ds.unsavedSaveLabel = saveLbl
	ds.pendingKind = kind
	ds.pendingArg = arg
	ds.showFilePathModal = false
	ds.mu.Unlock()
	return true
}

func (s *Shell) takePendingDirtyAction() (pendingDirtyAction, string) {
	ds := s.dialogState()
	ds.mu.Lock()
	defer ds.mu.Unlock()
	kind := ds.pendingKind
	arg := ds.pendingArg
	ds.pendingKind = pendingNone
	ds.pendingArg = ""
	return kind, arg
}

func (s *Shell) executePendingDirtyAction(kind pendingDirtyAction, arg string) {
	switch kind {
	case pendingNewBlank:
		s.loadRefAircraftNow("blank")
	case pendingLoadRef:
		s.loadRefAircraftNow(arg)
	case pendingOpen:
		s.runOpenProjectDialog()
	case pendingQuit:
		s.performQuitNow()
	}
}

func (s *Shell) performQuitNow() {
	if s == nil {
		return
	}
	s.showQuitModal = false
	s.forceQuit = true
	if s.customOnQuit && s.onQuit != nil {
		s.onQuit(false)
		return
	}
	if s.app != nil {
		s.app.Close()
	}
}

func (s *Shell) requestQuit() {
	if s == nil {
		return
	}
	if s.guardUnsavedChanges(pendingQuit, "") {
		return
	}
	s.performQuitNow()
}

func (s *Shell) loadRefAircraftNow(ref string) {
	if s == nil || s.ctrl == nil {
		return
	}
	s.closePopups()
	if err := s.ctrl.LoadReferenceAircraft(ref); err != nil {
		s.setStatusToast("error", fmt.Sprintf("Load failed: %v", err))
		return
	}
	s.showProjectHub = false
	s.ctrl.SetStartScreenOpen(false)
	s.centerCameraOnAircraft()
	s.fitCamera()
	s.setStatusToast("ok", "Loaded "+s.ctrl.ActiveAircraftShortName())
	s.ctrl.MarkDirty(uiapp.DirtyLayout | uiapp.DirtyCamera | uiapp.DirtySceneGeom)
}

func (s *Shell) openFilePathModal(mode, title, hint, defaultPath, actionLabel string) {
	if s == nil {
		return
	}
	s.closePopups()
	s.showHardwareModal = false
	s.showCmdPalette = false
	s.showQuitModal = false
	s.showSaveAsModal = false
	ds := s.dialogState()
	ds.mu.Lock()
	ds.showUnsavedModal = false
	ds.showFilePathModal = true
	ds.filePathModalMode = mode
	ds.filePathModalTitle = title
	ds.filePathModalHint = hint
	ds.filePathModalValue = defaultPath
	ds.filePathModalAction = actionLabel
	ds.mu.Unlock()
}

func (s *Shell) runOpenProjectDialog() {
	if s == nil || s.ctrl == nil {
		return
	}
	s.closePopups()
	chosen, err := invokeOpenPicker("Open Aperture Project", "Aperture Project (*.aperture)", "*.aperture")
	if err != nil {
		if errors.Is(err, filedialog.ErrCanceled) {
			s.setStatusToast("info", "Open cancelled")
			return
		}
		if errors.Is(err, filedialog.ErrUnavailable) {
			defPath := filepath.Join(uiapp.DefaultProjectsDir(), s.ctrl.DefaultProjectSaveName())
			s.openFilePathModal("open", "Open Project (.aperture)", "Enter path to an .aperture project file:", defPath, "Open")
			return
		}
		s.setStatusToast("error", fmt.Sprintf("Open dialog failed: %v", err))
		return
	}
	s.openProjectFromPath(chosen)
}

func (s *Shell) openProjectFromPath(path string) {
	if s == nil || s.ctrl == nil {
		return
	}
	clean := strings.TrimSpace(path)
	if clean == "" {
		s.setStatusToast("error", "Open failed: empty path")
		return
	}
	if err := s.ctrl.OpenLocalProject(clean, ""); err != nil {
		s.setStatusToast("error", fmt.Sprintf("Open failed: %v", err))
		return
	}
	s.showProjectHub = false
	s.ctrl.SetStartScreenOpen(false)
	s.centerCameraOnAircraft()
	s.fitCamera()
	s.setStatusToast("ok", "Opened "+filepath.Base(clean))
	s.ctrl.MarkDirty(uiapp.DirtyLayout | uiapp.DirtyCamera | uiapp.DirtySceneGeom)
}

func (s *Shell) triggerFileOpen() {
	if s == nil {
		return
	}
	s.closePopups()
	if s.guardUnsavedChanges(pendingOpen, "") {
		return
	}
	s.runOpenProjectDialog()
}

func (s *Shell) saveProjectAsDialog(quitAfter bool) bool {
	if s == nil || s.ctrl == nil {
		return false
	}
	s.closePopups()
	defaultName := s.ctrl.DefaultProjectSaveName()
	chosen, err := invokeSavePicker("Save Aperture Project As", defaultName, "Aperture Project (*.aperture)", "*.aperture")
	if err != nil {
		if errors.Is(err, filedialog.ErrCanceled) {
			s.setStatusToast("info", "Save cancelled")
			return false
		}
		if errors.Is(err, filedialog.ErrUnavailable) {
			s.openSaveAsModal(quitAfter)
			return false
		}
		s.setStatusToast("error", fmt.Sprintf("Save dialog failed: %v", err))
		return false
	}
	outPath := filedialog.EnforceSaveExtension(chosen, "*.aperture")
	return s.persistSaveAsPath(outPath, quitAfter)
}

func (s *Shell) persistSaveAsPath(path string, quitAfter bool) bool {
	if s == nil || s.ctrl == nil {
		return false
	}
	dest, err := s.ctrl.SaveActiveProjectAs(context.Background(), path)
	if err != nil {
		s.setStatusToast("error", fmt.Sprintf("Save failed: %v", err))
		return false
	}
	s.showSaveAsModal = false
	s.pendingQuitAfterSave = false
	s.setStatusToast("ok", "Saved "+filepath.Base(dest))
	s.dispatch("save_project")
	kind, arg := s.takePendingDirtyAction()
	if quitAfter || kind == pendingQuit {
		s.performQuitNow()
		return true
	}
	if kind != pendingNone {
		s.executePendingDirtyAction(kind, arg)
	}
	return true
}

func (s *Shell) triggerFileSaveAs() {
	if s == nil {
		return
	}
	s.closePopups()
	s.saveProjectAsDialog(false)
	s.dispatch("save_as")
}

// importSeligDatForSelectedWing imports a portable Selig .dat airfoil onto the
// currently selected wing (Contract C3 shared helper).
func (s *Shell) importSeligDatForSelectedWing(path string) error {
	if s == nil || s.ctrl == nil || s.ctrl.Store == nil {
		err := errors.New("controller not initialized")
		s.setStatusToast("error", "Airfoil import failed: "+err.Error())
		return err
	}
	snap := s.ctrl.Store.Snapshot()
	if snap == nil || len(snap.Geometry.Wings) == 0 {
		err := errors.New("no wing available for airfoil import")
		s.setStatusToast("error", "Airfoil import failed: "+err.Error())
		return err
	}
	wIdx := s.activeWingIndex(snap)
	if wIdx < 0 || wIdx >= len(snap.Geometry.Wings) {
		wIdx = 0
	}
	if err := s.ctrl.ImportWingSeligDatFromPath(wIdx, path); err != nil {
		s.setStatusToast("error", fmt.Sprintf("Airfoil import failed: %v", err))
		return err
	}
	s.setStatusToast("ok", "Imported Selig airfoil "+filepath.Base(strings.TrimSpace(path)))
	return nil
}

func (s *Shell) triggerImportSeligDat(explicitPath string) {
	if s == nil {
		return
	}
	s.closePopups()
	if p := strings.TrimSpace(explicitPath); p != "" {
		_ = s.importSeligDatForSelectedWing(p)
		return
	}
	chosen, err := invokeOpenPicker("Import Selig Airfoil (.dat)", "Selig Airfoil (*.dat)", "*.dat")
	if err != nil {
		if errors.Is(err, filedialog.ErrCanceled) {
			s.setStatusToast("info", "Airfoil import cancelled")
			return
		}
		if errors.Is(err, filedialog.ErrUnavailable) {
			s.openFilePathModal("import_dat", "Import Selig Airfoil (.dat)", "Enter path to a Selig .dat coordinate file:", "", "Import")
			return
		}
		s.setStatusToast("error", fmt.Sprintf("Airfoil dialog failed: %v", err))
		return
	}
	_ = s.importSeligDatForSelectedWing(chosen)
}

func exportTitleForFormat(formatID string) string {
	switch strings.ToLower(strings.TrimSpace(formatID)) {
	case "step":
		return "Export STEP AP242 (.step)"
	case "dxf":
		return "Export 1:1 DXF (.dxf)"
	case "stl":
		return "Export STL Mesh (.stl)"
	case "3mf":
		return "Export 3MF Mesh (.3mf)"
	case "iges":
		return "Export IGES (.igs)"
	case "pdf":
		return "Export ASME Y14.5 Blueprint (.pdf)"
	case "tdp_zip":
		return "Export Technical Data Package (.zip)"
	default:
		return "Export " + strings.ToUpper(strings.TrimSpace(formatID))
	}
}

func (s *Shell) triggerExportFormat(formatID string) {
	if s == nil || s.ctrl == nil {
		return
	}
	s.closePopups()
	id := strings.ToLower(strings.TrimSpace(formatID))

	// Mandatory: enforce evalgate Pro-gate BEFORE opening any native save dialog.
	if err := s.ctrl.CheckExportLicense(id); err != nil {
		s.ctrl.NotifyLicenseRequired("EXPORT", err.Error())
		s.setStatusToast("warn", fmt.Sprintf("%s export locked: %v", strings.ToUpper(id), err))
		return
	}

	defaultName, filterLabel, pattern, err := s.ctrl.ExportSpec(id)
	if err != nil {
		s.setStatusToast("error", fmt.Sprintf("Export failed: %v", err))
		return
	}

	title := exportTitleForFormat(id)
	chosen, err := invokeSavePicker(title, defaultName, filterLabel, pattern)
	if err != nil {
		if errors.Is(err, filedialog.ErrCanceled) {
			s.setStatusToast("info", fmt.Sprintf("%s export cancelled", strings.ToUpper(id)))
			return
		}
		if errors.Is(err, filedialog.ErrUnavailable) {
			defPath := filepath.Join(uiapp.DefaultProjectsDir(), defaultName)
			s.openFilePathModal("export:"+id, title, "Enter destination file path:", defPath, "Export")
			return
		}
		s.setStatusToast("error", fmt.Sprintf("Export dialog failed: %v", err))
		return
	}
	outPath := filedialog.EnforceSaveExtension(chosen, pattern)
	s.runExportToPath(id, outPath)
}

func (s *Shell) runExportToPath(formatID, outPath string) {
	if s == nil || s.ctrl == nil {
		return
	}
	id := strings.ToLower(strings.TrimSpace(formatID))
	if err := s.ctrl.CheckExportLicense(id); err != nil {
		s.ctrl.NotifyLicenseRequired("EXPORT", err.Error())
		s.setStatusToast("warn", fmt.Sprintf("%s export locked: %v", strings.ToUpper(id), err))
		return
	}
	dest, err := s.ctrl.ExportFormatToPath(id, outPath)
	if err != nil {
		s.setStatusToast("error", fmt.Sprintf("%s export failed: %v", strings.ToUpper(id), err))
		return
	}
	s.setStatusToast("ok", fmt.Sprintf("Exported %s: %s", strings.ToUpper(id), filepath.Base(dest)))
}

func (s *Shell) confirmFilePathModal() {
	ds := s.dialogState()
	ds.mu.Lock()
	mode := ds.filePathModalMode
	val := strings.TrimSpace(ds.filePathModalValue)
	ds.showFilePathModal = false
	ds.filePathModalMode = ""
	ds.mu.Unlock()

	if val == "" {
		s.setStatusToast("error", "File path must not be empty")
		return
	}
	switch {
	case mode == "open":
		s.openProjectFromPath(val)
	case mode == "import_dat":
		_ = s.importSeligDatForSelectedWing(val)
	case strings.HasPrefix(mode, "export:"):
		formatID := strings.TrimPrefix(mode, "export:")
		if _, _, pattern, err := s.ctrl.ExportSpec(formatID); err == nil {
			val = filedialog.EnforceSaveExtension(val, pattern)
		}
		s.runExportToPath(formatID, val)
	}
}

func (s *Shell) registerDialogAndIOActions(a stk.Actions) {
	a["file_new_blank"] = func(stk.Event) {
		s.closePopups()
		if s.guardUnsavedChanges(pendingNewBlank, "blank") {
			return
		}
		s.loadRefAircraftNow("blank")
	}
	a["file_open"] = func(stk.Event) {
		s.triggerFileOpen()
	}
	a["file_save"] = func(stk.Event) {
		s.closePopups()
		s.saveProject(false)
	}
	a["file_save_as"] = func(stk.Event) {
		s.triggerFileSaveAs()
	}
	a["file_quit"] = func(stk.Event) {
		s.closePopups()
		s.requestQuit()
	}

	a["export_step"] = func(stk.Event) {
		s.triggerExportFormat("step")
		s.dispatch("export_step")
	}
	a["export_dxf"] = func(stk.Event) {
		s.triggerExportFormat("dxf")
		s.dispatch("export_dxf")
	}
	a["export_stl"] = func(stk.Event) {
		s.triggerExportFormat("stl")
		s.dispatch("export_stl")
	}
	a["export_3mf"] = func(stk.Event) {
		s.triggerExportFormat("3mf")
		s.dispatch("export_3mf")
	}
	a["export_iges"] = func(stk.Event) {
		s.triggerExportFormat("iges")
		s.dispatch("export_iges")
	}
	a["export_blueprint"] = func(stk.Event) {
		s.triggerExportFormat("pdf")
		s.dispatch("export_blueprint_pdf")
	}
	a["export_tdp"] = func(stk.Event) {
		s.triggerExportFormat("tdp_zip")
		s.dispatch("export_tdp")
	}

	a["wing_import_selig_dat"] = func(ev stk.Event) {
		path, _ := ev.Value.(string)
		s.triggerImportSeligDat(path)
	}

	a["confirm_unsaved_save"] = func(stk.Event) {
		ds := s.dialogState()
		ds.mu.Lock()
		ds.showUnsavedModal = false
		kind := ds.pendingKind
		ds.mu.Unlock()

		quitAfter := kind == pendingQuit
		if s.ctrl != nil && s.ctrl.HasProjectPath() {
			if s.saveProject(quitAfter) && !quitAfter {
				k, arg := s.takePendingDirtyAction()
				s.executePendingDirtyAction(k, arg)
			}
			return
		}
		// Unsaved project has no path yet: trigger Save As (native picker or fallback modal).
		// If native picker succeeds, persistSaveAsPath executes the pending action.
		// If fallback modal opens, pendingKind/pendingArg stay queued until save_as_confirm.
		s.saveProjectAsDialog(quitAfter)
	}
	a["confirm_unsaved_discard"] = func(stk.Event) {
		ds := s.dialogState()
		ds.mu.Lock()
		ds.showUnsavedModal = false
		ds.mu.Unlock()
		kind, arg := s.takePendingDirtyAction()
		s.executePendingDirtyAction(kind, arg)
	}
	a["confirm_unsaved_cancel"] = func(stk.Event) {
		s.closeDialogModals()
		s.setStatusToast("info", "Cancelled")
	}

	a["file_path_modal_change"] = func(ev stk.Event) {
		if str, ok := ev.Value.(string); ok {
			ds := s.dialogState()
			ds.mu.Lock()
			ds.filePathModalValue = str
			ds.mu.Unlock()
		}
	}
	a["file_path_modal_confirm"] = func(stk.Event) {
		s.confirmFilePathModal()
	}
	a["file_path_modal_cancel"] = func(stk.Event) {
		s.closeDialogModals()
	}
	a["dismiss_toast"] = func(stk.Event) {
		s.dismissStatusToast()
	}
}
