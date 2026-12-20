package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/storage"
)

func resolveProjectInDir(projectsDir, targetPath string) (string, string, error) {
	if strings.TrimSpace(projectsDir) == "" {
		return "", "", errors.New("projects directory is required")
	}
	if strings.TrimSpace(targetPath) == "" {
		return "", "", errors.New("project path is required")
	}
	absDir, err := filepath.Abs(projectsDir)
	if err != nil {
		return "", "", fmt.Errorf("resolve projects dir: %w", err)
	}
	absTarget, err := filepath.Abs(targetPath)
	if err != nil {
		return "", "", fmt.Errorf("resolve project path: %w", err)
	}
	if evalDir, err := filepath.EvalSymlinks(absDir); err == nil {
		absDir = evalDir
	}
	if evalTarget, err := filepath.EvalSymlinks(absTarget); err == nil {
		absTarget = evalTarget
	}
	rel, err := filepath.Rel(absDir, absTarget)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", "", errors.New("project path escapes local projects directory")
	}
	if !strings.HasSuffix(strings.ToLower(absTarget), ".aperture") {
		return "", "", errors.New("only .aperture project files can be managed here")
	}
	fi, err := os.Lstat(absTarget)
	if err != nil {
		return "", "", fmt.Errorf("stat project: %w", err)
	}
	if !fi.Mode().IsRegular() {
		return "", "", errors.New("target is not a regular project file")
	}
	return absDir, absTarget, nil
}

// RenameLocalProject renames a .aperture file strictly inside projectsDir to a
// slug derived from newName, atomically synchronizing Manifest.Name and
// Aircraft.Meta.Name for plaintext bundles, and refusing to overwrite an existing project.
func RenameLocalProject(projectsDir, oldPath, newName string) (string, error) {
	absDir, absOld, err := resolveProjectInDir(projectsDir, oldPath)
	if err != nil {
		return "", err
	}
	trimmed := strings.TrimSpace(newName)
	if trimmed == "" {
		return "", errors.New("project name is required")
	}
	slug := SlugifyProjectName(trimmed)
	newPath := filepath.Join(absDir, slug+".aperture")
	if newPath != absOld {
		if _, err := os.Lstat(newPath); err == nil {
			return "", fmt.Errorf("a project named %q already exists", slug)
		}
	}

	enc, _ := storage.IsEncryptedVaultFile(absOld)
	if !enc {
		if bundle, loadErr := storage.LoadProjectBundleFile(absOld); loadErr == nil && bundle != nil && bundle.Aircraft != nil {
			bundle.Manifest.Name = trimmed
			bundle.Aircraft.Meta.Name = trimmed
			bundle.Aircraft.Revision = ""
			data, err := storage.MarshalProjectBundle(bundle)
			if err != nil {
				return "", fmt.Errorf("marshal renamed project: %w", err)
			}
			perm := os.FileMode(0o600)
			if fi, statErr := os.Lstat(absOld); statErr == nil {
				perm = fi.Mode().Perm()
			}
			if err := writeFileAtomicFsync(newPath, data, perm); err != nil {
				return "", fmt.Errorf("write renamed project: %w", err)
			}
			if newPath != absOld {
				_ = os.Remove(absOld)
			}
			return newPath, nil
		}
	}

	if newPath == absOld {
		return absOld, nil
	}
	if err := os.Rename(absOld, newPath); err != nil {
		return "", fmt.Errorf("rename project: %w", err)
	}
	return newPath, nil
}

// HumanProjectTitle resolves a consistent human-readable project title from
// manifest/controller name, aircraft metadata name, or fallback file path.
func HumanProjectTitle(projectName, aircraftName, fallbackPath string) string {
	if s := strings.TrimSpace(projectName); s != "" {
		return s
	}
	if s := strings.TrimSpace(aircraftName); s != "" {
		return s
	}
	if p := strings.TrimSpace(fallbackPath); p != "" {
		stem := strings.TrimSuffix(filepath.Base(p), filepath.Ext(p))
		stem = strings.TrimSpace(stem)
		if stem != "" {
			return stem
		}
	}
	return "Untitled Airframe"
}

// HumanProjectTitle returns the active project's human-readable title.
func (c *Controller) HumanProjectTitle() string {
	if c == nil {
		return "Untitled Airframe"
	}
	c.mu.RLock()
	projName := c.ProjectName
	projPath := c.ProjectPath
	st := c.Store
	c.mu.RUnlock()
	var acName string
	if st != nil {
		if snap := st.Snapshot(); snap != nil {
			acName = snap.Meta.Name
		}
	}
	return HumanProjectTitle(projName, acName, projPath)
}

// RenameActiveProject atomically synchronizes Controller.ProjectName,
// Aircraft.Meta.Name, and Manifest.Name (and renames/re-saves the local
// .aperture file when ProjectPath is set).
func (c *Controller) RenameActiveProject(ctx context.Context, newName string) (string, error) {
	if c == nil || c.Store == nil {
		return "", errors.New("app: controller not initialized")
	}
	trimmed := strings.TrimSpace(newName)
	if trimmed == "" {
		return "", errors.New("project name is required")
	}

	prevSnap := c.Store.Snapshot()
	prevACName := ""
	if prevSnap != nil {
		prevACName = prevSnap.Meta.Name
	}
	c.mu.RLock()
	prevProjectName := c.ProjectName
	c.mu.RUnlock()
	didModelCommit := false
	var renameDesc string
	if prevACName != trimmed {
		renameDesc = fmt.Sprintf("Rename project to %s", trimmed)
		cmd := &model.FuncCommand{
			CmdID: "project.rename",
			Desc:  renameDesc,
			Paths: []string{"meta.name"},
			DoFn: func(m *model.AircraftModel) error {
				m.Meta.Name = trimmed
				c.mu.Lock()
				c.ProjectName = trimmed
				c.mu.Unlock()
				return nil
			},
			UndoFn: func(m *model.AircraftModel) error {
				m.Meta.Name = prevACName
				c.mu.Lock()
				c.ProjectName = prevProjectName
				c.mu.Unlock()
				return nil
			},
		}
		if _, _, err := c.Store.Commit(cmd); err != nil {
			return "", err
		}
		didModelCommit = true
	}

	c.mu.Lock()
	if didModelCommit {
		beforeRev, afterRev := c.advanceRevLocked()
		c.undoStack = append(c.undoStack, editRecord{
			kind:      editKindModel,
			desc:      renameDesc,
			beforeRev: beforeRev,
			afterRev:  afterRev,
		})
		c.trimUndoStackLocked()
		c.clearRedoStackLocked()
	}
	oldPath := strings.TrimSpace(c.ProjectPath)
	enc := c.projectEncrypted.Load()
	sb := c.vaultSecret
	c.ProjectName = trimmed
	c.mu.Unlock()

	if oldPath == "" {
		c.MarkDirty(DirtyLayout)
		return "", nil
	}

	dir := filepath.Dir(oldPath)
	newPath := filepath.Join(dir, SlugifyProjectName(trimmed)+".aperture")
	if newPath != oldPath {
		if _, err := os.Lstat(newPath); err == nil {
			return "", fmt.Errorf("a project named %q already exists", SlugifyProjectName(trimmed))
		}
	}

	bundle := c.BuildProjectBundle()
	bundle.Manifest.Name = trimmed
	if bundle.Aircraft != nil {
		bundle.Aircraft.Meta.Name = trimmed
	}

	if enc {
		if sb == nil || sb.Destroyed() {
			return "", storage.ErrVaultLocked
		}
		if err := storage.SaveProjectEncryptedWithSecret(newPath, bundle, sb); err != nil {
			return "", err
		}
	} else {
		data, err := storage.MarshalProjectBundle(bundle)
		if err != nil {
			return "", err
		}
		if err := writeFileAtomicFsync(newPath, data, 0o600); err != nil {
			return "", err
		}
	}

	if newPath != oldPath {
		_ = os.Remove(oldPath)
		_ = os.Remove(AutosavePathFor(oldPath))
	}

	c.mu.Lock()
	c.ProjectPath = newPath
	c.mu.Unlock()
	c.CleanupAutosave()
	c.MarkSaved()
	c.MarkDirty(DirtyLayout)
	return newPath, nil
}

// DuplicateLocalProject atomically copies a .aperture file inside projectsDir
// to a unique "<name>-copy.aperture" (or numbered) sibling file.
func DuplicateLocalProject(projectsDir, srcPath string) (string, error) {
	absDir, absSrc, err := resolveProjectInDir(projectsDir, srcPath)
	if err != nil {
		return "", err
	}
	base := strings.TrimSuffix(filepath.Base(absSrc), filepath.Ext(absSrc))
	var dstPath string
	for i := 1; i <= 999; i++ {
		candidate := base + "-copy.aperture"
		if i > 1 {
			candidate = fmt.Sprintf("%s-copy-%d.aperture", base, i)
		}
		full := filepath.Join(absDir, candidate)
		if _, err := os.Lstat(full); errors.Is(err, os.ErrNotExist) {
			dstPath = full
			break
		}
	}
	if dstPath == "" {
		return "", errors.New("could not allocate unique duplicate filename")
	}

	in, err := os.OpenFile(absSrc, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		if errors.Is(err, syscall.ELOOP) {
			return "", fmt.Errorf("refusing to duplicate symlink %q", absSrc)
		}
		return "", fmt.Errorf("open source project: %w", err)
	}
	defer in.Close()

	srcFi, err := in.Stat()
	if err != nil {
		return "", fmt.Errorf("stat source project: %w", err)
	}
	if !srcFi.Mode().IsRegular() {
		return "", fmt.Errorf("source project %q is not a regular file", absSrc)
	}

	tmp, err := os.CreateTemp(absDir, ".dup-*.aperture.tmp")
	if err != nil {
		return "", fmt.Errorf("create temp copy: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := io.Copy(tmp, in); err != nil {
		_ = tmp.Close()
		return "", fmt.Errorf("copy project bytes: %w", err)
	}
	if err := tmp.Chmod(srcFi.Mode().Perm()); err != nil {
		_ = tmp.Close()
		return "", fmt.Errorf("set copy permissions: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return "", fmt.Errorf("close temp copy: %w", err)
	}
	if err := os.Rename(tmpPath, dstPath); err != nil {
		return "", fmt.Errorf("commit project copy: %w", err)
	}
	cleanup = false
	return dstPath, nil
}

// DeleteLocalProject permanently deletes a regular .aperture file inside projectsDir.
func DeleteLocalProject(projectsDir, targetPath string) error {
	_, absTarget, err := resolveProjectInDir(projectsDir, targetPath)
	if err != nil {
		return err
	}
	if err := os.Remove(absTarget); err != nil {
		return fmt.Errorf("delete project: %w", err)
	}
	return nil
}

// RevealLocalProjectDir opens the projects directory containing targetPath in
// the OS file manager without blocking the UI thread.
func RevealLocalProjectDir(projectsDir, targetPath string) error {
	absDir, _, err := resolveProjectInDir(projectsDir, targetPath)
	if err != nil {
		return err
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", absDir)
	case "windows":
		cmd = exec.Command("explorer", absDir)
	default:
		cmd = exec.Command("xdg-open", absDir)
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("open folder: %w", err)
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
