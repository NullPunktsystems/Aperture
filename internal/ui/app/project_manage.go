package app

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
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
// slug derived from newName, refusing to overwrite an existing project.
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
	if newPath == absOld {
		return absOld, nil
	}
	if _, err := os.Lstat(newPath); err == nil {
		return "", fmt.Errorf("a project named %q already exists", slug)
	}
	if err := os.Rename(absOld, newPath); err != nil {
		return "", fmt.Errorf("rename project: %w", err)
	}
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

	srcFi, err := os.Lstat(absSrc)
	if err != nil {
		return "", fmt.Errorf("stat source project: %w", err)
	}
	in, err := os.Open(absSrc)
	if err != nil {
		return "", fmt.Errorf("open source project: %w", err)
	}
	defer in.Close()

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
