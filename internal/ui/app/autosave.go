package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/airframevcs"
	"github.com/NullPunktsystems/Aperture/pkg/storage"
)

const (
	// DefaultAutosaveInterval is the default periodic background autosave cadence (#72).
	DefaultAutosaveInterval = 60 * time.Second
	autosaveSuffix          = ".autosave"
	scratchAutosaveFilename = ".scratch.aperture.autosave"
)

// writeFileAtomicFsync writes data to a sibling temp file, fsyncs it, sets perm,
// and atomically renames it onto dstPath.
func writeFileAtomicFsync(dstPath string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(dstPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("autosave: mkdir %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, ".aperture-atomic-*.tmp")
	if err != nil {
		return fmt.Errorf("autosave: create temp: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("autosave: write temp: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("autosave: fsync temp: %w", err)
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("autosave: chmod temp: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("autosave: close temp: %w", err)
	}
	if err := os.Rename(tmpPath, dstPath); err != nil {
		return fmt.Errorf("autosave: rename temp: %w", err)
	}
	cleanup = false
	return nil
}

// AutosavePathFor returns the .aperture.autosave sidecar path for projectPath,
// or the safe scratch autosave path when projectPath is empty.
func AutosavePathFor(projectPath string) string {
	p := strings.TrimSpace(projectPath)
	if p == "" {
		return filepath.Join(DefaultProjectsDir(), scratchAutosaveFilename)
	}
	return p + autosaveSuffix
}

// SetAutosaveDir overrides the scratch autosave directory (useful for tests).
func (c *Controller) SetAutosaveDir(dir string) {
	if c == nil {
		return
	}
	st := c.ensureB5State()
	st.mu.Lock()
	st.autosaveDir = strings.TrimSpace(dir)
	st.mu.Unlock()
}

// AutosavePath returns the active autosave destination for this controller.
func (c *Controller) AutosavePath() string {
	if c == nil {
		return ""
	}
	c.mu.RLock()
	projPath := strings.TrimSpace(c.ProjectPath)
	c.mu.RUnlock()
	if projPath != "" {
		return projPath + autosaveSuffix
	}
	st := c.ensureB5State()
	st.mu.RLock()
	dir := st.autosaveDir
	st.mu.RUnlock()
	if dir == "" {
		dir = DefaultProjectsDir()
	}
	return filepath.Join(dir, scratchAutosaveFilename)
}

// SetPreAutosaveHook registers a callback invoked before AutosaveNow builds the
// ProjectBundle (used to flush UI-side 3-view calibration state into the bundle).
func (c *Controller) SetPreAutosaveHook(fn func()) {
	if c == nil {
		return
	}
	st := c.ensureB5State()
	st.mu.Lock()
	st.preAutosaveHook = fn
	st.mu.Unlock()
}

// AutosaveNow atomically writes the active project bundle to its .aperture.autosave path.
func (c *Controller) AutosaveNow() (string, error) {
	if c == nil || c.Store == nil {
		return "", errors.New("app: controller not initialized")
	}
	st := c.ensureB5State()
	st.mu.RLock()
	preHook := st.preAutosaveHook
	st.mu.RUnlock()
	if preHook != nil {
		preHook()
	}
	dst := c.AutosavePath()
	bundle := c.BuildProjectBundle()

	c.mu.RLock()
	enc := c.projectEncrypted.Load()
	sb := c.vaultSecret
	curRev := c.currentRev
	c.mu.RUnlock()

	if enc {
		if sb == nil || sb.Destroyed() {
			return "", storage.ErrVaultLocked
		}
		if err := storage.SaveProjectEncryptedWithSecret(dst, bundle, sb); err != nil {
			return "", err
		}
	} else {
		data, err := storage.MarshalProjectBundle(bundle)
		if err != nil {
			return "", err
		}
		if err := writeFileAtomicFsync(dst, data, 0o600); err != nil {
			return "", err
		}
	}

	st.mu.Lock()
	st.lastAutosaveRev = curRev
	st.mu.Unlock()
	return dst, nil
}

// StartAutosave launches a cancellable periodic background autosave goroutine (#72).
func (c *Controller) StartAutosave(interval time.Duration) {
	if c == nil {
		return
	}
	if interval <= 0 {
		interval = DefaultAutosaveInterval
	}
	c.StopAutosave(false)

	st := c.ensureB5State()
	ctx, cancel := context.WithCancel(context.Background())
	st.mu.Lock()
	st.autosaveCancel = cancel
	st.autosaveRunning = true
	st.autosaveWG.Add(1)
	st.mu.Unlock()

	go func() {
		defer st.autosaveWG.Done()
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if c.HasCrashRecovery() || !c.Dirty() {
					continue
				}
				c.mu.RLock()
				curRev := c.currentRev
				c.mu.RUnlock()
				st.mu.RLock()
				lastRev := st.lastAutosaveRev
				st.mu.RUnlock()
				if curRev == lastRev {
					continue
				}
				_, _ = c.AutosaveNow()
			}
		}
	}()
}

// StopAutosave cancels the background autosave goroutine and waits for it to exit.
// When cleanClose is true, any active .aperture.autosave file is removed.
func (c *Controller) StopAutosave(cleanClose bool) {
	if c == nil {
		return
	}
	st := c.ensureB5State()
	st.mu.Lock()
	cancel := st.autosaveCancel
	st.autosaveCancel = nil
	st.autosaveRunning = false
	st.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	st.autosaveWG.Wait()
	if cleanClose {
		c.CleanupAutosave()
	}
}

// CleanupAutosave deletes the active .aperture.autosave file on explicit save or clean close.
func (c *Controller) CleanupAutosave() {
	if c == nil {
		return
	}
	dst := c.AutosavePath()
	if dst != "" {
		_ = os.Remove(dst)
	}
}

// DetectCrashRecovery inspects projectPath (or the scratch autosave path if empty)
// for a stale .aperture.autosave file left behind by an unclean exit.
func (c *Controller) DetectCrashRecovery(projectPath string) bool {
	if c == nil {
		return false
	}
	candidate := strings.TrimSpace(projectPath)
	if candidate != "" {
		candidate += autosaveSuffix
	} else {
		st := c.ensureB5State()
		st.mu.RLock()
		dir := st.autosaveDir
		st.mu.RUnlock()
		if dir == "" {
			dir = DefaultProjectsDir()
		}
		candidate = filepath.Join(dir, scratchAutosaveFilename)
	}
	fi, err := os.Lstat(candidate)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() == 0 {
		return false
	}
	st := c.ensureB5State()
	st.mu.Lock()
	st.recoveryPath = candidate
	st.mu.Unlock()
	c.MarkDirty(DirtyLayout)
	return true
}

// HasCrashRecovery reports whether a stale .aperture.autosave file is awaiting user recovery.
func (c *Controller) HasCrashRecovery() bool {
	if c == nil {
		return false
	}
	st := c.ensureB5State()
	st.mu.RLock()
	p := st.recoveryPath
	st.mu.RUnlock()
	if p == "" {
		return false
	}
	fi, err := os.Lstat(p)
	return err == nil && fi.Mode().IsRegular() && fi.Size() > 0
}

// CrashRecoveryPath returns the detected stale .aperture.autosave path, if any.
func (c *Controller) CrashRecoveryPath() string {
	if c == nil {
		return ""
	}
	st := c.ensureB5State()
	st.mu.RLock()
	p := st.recoveryPath
	st.mu.RUnlock()
	return p
}

// RecoverAutosave restores a detected plaintext .aperture.autosave file into the controller.
func (c *Controller) RecoverAutosave() error {
	return c.RecoverAutosaveWithPassword("")
}

// RecoverAutosaveWithPassword restores a detected .aperture.autosave file (plaintext or encrypted).
func (c *Controller) RecoverAutosaveWithPassword(password string) error {
	if c == nil {
		return errors.New("app: nil controller")
	}
	st := c.ensureB5State()
	st.mu.RLock()
	recPath := st.recoveryPath
	st.mu.RUnlock()
	if recPath == "" {
		return errors.New("app: no crash recovery autosave available")
	}

	targetProjPath := ""
	if filepath.Base(recPath) != scratchAutosaveFilename && strings.HasSuffix(recPath, autosaveSuffix) {
		targetProjPath = strings.TrimSuffix(recPath, autosaveSuffix)
	}

	locked, err := storage.IsEncryptedVaultFile(recPath)
	if err != nil {
		return err
	}
	if locked {
		if strings.TrimSpace(password) == "" {
			return storage.ErrVaultLocked
		}
		sb, err := storage.NewSecretBufFromString(password)
		if err != nil {
			return err
		}
		bundle, err := storage.LoadProjectEncryptedWithSecret(recPath, sb)
		if err != nil {
			sb.Destroy()
			return err
		}
		if err := c.ApplyProjectBundle(bundle, targetProjPath, "", 0, true, sb); err != nil {
			sb.Destroy()
			return err
		}
	} else {
		bundle, err := storage.LoadProjectBundleFile(recPath)
		if err != nil {
			return err
		}
		if err := c.ApplyProjectBundle(bundle, targetProjPath, "", 0, false, nil); err != nil {
			return err
		}
	}

	_ = os.Remove(recPath)
	st.mu.Lock()
	st.recoveryPath = ""
	st.mu.Unlock()
	c.MarkUnsaved()
	c.LogConsole("RECOVERY", "Recovered autosave from %s", recPath)
	return nil
}

// DiscardAutosave permanently deletes the detected stale .aperture.autosave file.
func (c *Controller) DiscardAutosave() error {
	if c == nil {
		return nil
	}
	st := c.ensureB5State()
	st.mu.Lock()
	recPath := st.recoveryPath
	st.recoveryPath = ""
	st.mu.Unlock()
	if recPath == "" {
		return nil
	}
	if err := os.Remove(recPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	c.MarkDirty(DirtyLayout)
	return nil
}

// AddCustomMeshAsset validates and registers a custom imported .STL/.OBJ mesh on the controller (#87).
func (c *Controller) AddCustomMeshAsset(asset CustomMeshAsset) error {
	if c == nil {
		return errors.New("app: nil controller")
	}
	if err := ValidateCustomMeshAsset(asset); err != nil {
		return err
	}
	asset.Format = strings.ToLower(strings.TrimSpace(asset.Format))
	st := c.ensureB5State()
	st.mu.Lock()
	replaced := false
	for i := range st.customMeshes {
		if st.customMeshes[i].ID == asset.ID {
			st.customMeshes[i] = asset
			replaced = true
			break
		}
	}
	if !replaced {
		st.customMeshes = append(st.customMeshes, asset)
	}
	st.mu.Unlock()
	c.MarkUnsaved()
	c.MarkDirty(DirtyLayout | DirtySceneGeom)
	return nil
}

// CustomMeshAssets returns a concurrency-safe copy of registered custom STL/OBJ mesh assets.
func (c *Controller) CustomMeshAssets() []CustomMeshAsset {
	if c == nil {
		return nil
	}
	st := c.ensureB5State()
	st.mu.RLock()
	out := append([]CustomMeshAsset(nil), st.customMeshes...)
	st.mu.RUnlock()
	return out
}

// RemoveCustomMeshAsset removes a custom imported mesh asset by ID.
func (c *Controller) RemoveCustomMeshAsset(id string) bool {
	if c == nil || id == "" {
		return false
	}
	st := c.ensureB5State()
	st.mu.Lock()
	defer st.mu.Unlock()
	for i := range st.customMeshes {
		if st.customMeshes[i].ID == id {
			st.customMeshes = append(st.customMeshes[:i], st.customMeshes[i+1:]...)
			c.MarkUnsaved()
			c.MarkDirty(DirtyLayout | DirtySceneGeom)
			return true
		}
	}
	return false
}

// SetThreeViewOverlay sets calibrated 3-view reference PNG planes (Stage-2 B2 seam).
func (c *Controller) SetThreeViewOverlay(overlay ThreeViewOverlayBundle) error {
	if c == nil {
		return errors.New("app: nil controller")
	}
	validPlanes := make([]ThreeViewPlane, 0, len(overlay.Planes))
	for _, pl := range overlay.Planes {
		if pl.PNGDataBase64 != "" {
			if base64.StdEncoding.DecodedLen(len(pl.PNGDataBase64)) > MaxThreeViewPNGBytes+4 {
				return fmt.Errorf("app: 3-view plane %q exceeds %d byte limit", pl.View, MaxThreeViewPNGBytes)
			}
			raw, err := base64.StdEncoding.DecodeString(pl.PNGDataBase64)
			if err != nil {
				return fmt.Errorf("app: invalid base64 in 3-view plane %q: %w", pl.View, err)
			}
			if len(raw) > MaxThreeViewPNGBytes {
				return fmt.Errorf("app: 3-view plane %q exceeds %d byte limit", pl.View, MaxThreeViewPNGBytes)
			}
		}
		validPlanes = append(validPlanes, pl)
	}
	st := c.ensureB5State()
	st.mu.Lock()
	st.threeView = ThreeViewOverlayBundle{
		Visible: overlay.Visible,
		Planes:  validPlanes,
	}
	st.mu.Unlock()
	c.MarkUnsaved()
	c.MarkDirty(DirtyLayout | DirtySceneGeom)
	return nil
}

// ThreeViewOverlay returns a concurrency-safe copy of the 3-view reference overlay bundle.
func (c *Controller) ThreeViewOverlay() ThreeViewOverlayBundle {
	if c == nil {
		return ThreeViewOverlayBundle{}
	}
	st := c.ensureB5State()
	st.mu.RLock()
	out := ThreeViewOverlayBundle{
		Visible: st.threeView.Visible,
		Planes:  append([]ThreeViewPlane(nil), st.threeView.Planes...),
	}
	st.mu.RUnlock()
	return out
}

func (c *Controller) restoreB5BundleExtras(settings map[string]string) {
	st := c.ensureB5State()
	st.mu.Lock()
	st.customMeshes = nil
	st.threeView = ThreeViewOverlayBundle{}
	st.mu.Unlock()

	c.workstationMu.Lock()
	ws := c.workstationStateLocked()
	clear(ws.HiddenFeatures)
	clear(ws.SuppressedFeatures)
	ws.Comments = airframevcs.NewCommentStore()
	c.workstationMu.Unlock()

	if len(settings) == 0 {
		return
	}

	if raw, ok := settings[bundleKeyCustomMeshes]; ok && strings.TrimSpace(raw) != "" {
		var meshes []CustomMeshAsset
		if err := json.Unmarshal([]byte(raw), &meshes); err == nil {
			valid := make([]CustomMeshAsset, 0, len(meshes))
			for _, m := range meshes {
				if ValidateCustomMeshAsset(m) == nil {
					m.Format = strings.ToLower(strings.TrimSpace(m.Format))
					valid = append(valid, m)
				}
			}
			st.mu.Lock()
			st.customMeshes = valid
			st.mu.Unlock()
		}
	}

	if raw, ok := settings[bundleKeyThreeView]; ok && strings.TrimSpace(raw) != "" {
		var tv ThreeViewOverlayBundle
		if err := json.Unmarshal([]byte(raw), &tv); err == nil {
			_ = c.SetThreeViewOverlay(tv)
		}
	}

	if raw, ok := settings[bundleKeyMasks]; ok && strings.TrimSpace(raw) != "" {
		var masks workstationMaskBundle
		if err := json.Unmarshal([]byte(raw), &masks); err == nil {
			c.workstationMu.Lock()
			ws := c.workstationStateLocked()
			for k, v := range masks.Hidden {
				if v {
					ws.HiddenFeatures[k] = true
				}
			}
			for k, v := range masks.Suppressed {
				if v {
					ws.SuppressedFeatures[k] = true
				}
			}
			c.workstationMu.Unlock()
		}
	}

	if raw, ok := settings[bundleKeyComments]; ok && strings.TrimSpace(raw) != "" {
		cs := airframevcs.NewCommentStore()
		if err := cs.UnmarshalJSON([]byte(raw)); err == nil {
			c.workstationMu.Lock()
			c.workstationStateLocked().Comments = cs
			c.workstationMu.Unlock()
		}
	}
}
