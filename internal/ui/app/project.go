package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/NullPunktsystems/Aperture/internal/ui/manifest"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/kinematics"
	"github.com/NullPunktsystems/Aperture/pkg/livery"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/server"
	"github.com/NullPunktsystems/Aperture/pkg/storage"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/appbase"
	"github.com/NullPunktsystems/Gongjang-core/pkg/userplugin"
)

// LocalProjectEntry describes a discovered .aperture project on disk.
type LocalProjectEntry struct {
	Name      string
	Path      string
	Encrypted bool
	SizeBytes int64
	ModTime   time.Time
}

// DefaultProjectsDir returns the platform-idiomatic local projects directory
// (honoring XDG_DATA_HOME when explicitly set).
func DefaultProjectsDir() string {
	cfgDir, _ := os.UserConfigDir()
	homeDir, _ := os.UserHomeDir()
	return defaultProjectsDirFor(runtime.GOOS, os.Getenv("XDG_DATA_HOME"), cfgDir, homeDir)
}

func defaultProjectsDirFor(goos, xdgDataHome, configDir, homeDir string) string {
	if xdg := strings.TrimSpace(xdgDataHome); xdg != "" {
		return filepath.Join(xdg, "aperture", "projects")
	}
	cfg := strings.TrimSpace(configDir)
	home := strings.TrimSpace(homeDir)
	switch goos {
	case "windows", "darwin":
		if cfg != "" {
			return filepath.Join(cfg, "Aperture", "projects")
		}
		if home != "" {
			return filepath.Join(home, "Aperture", "projects")
		}
	default:
		if home != "" {
			return filepath.Join(home, ".local", "share", "aperture", "projects")
		}
	}
	return filepath.Join(".", ".aperture-projects")
}

// SlugifyProjectName converts a human project name into a safe filesystem slug.
func SlugifyProjectName(name string) string {
	s := strings.ToLower(strings.TrimSpace(name))
	if s == "" {
		return "untitled-project"
	}
	var b strings.Builder
	lastDash := false
	for _, r := range s {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			lastDash = false
		case r == '-' || r == '_' || r == ' ':
			if !lastDash && b.Len() > 0 {
				b.WriteByte('-')
				lastDash = true
			}
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "untitled-project"
	}
	if len(out) > 64 {
		out = out[:64]
	}
	return out
}

// ScanLocalProjects lists .aperture files and workspace directories in dir, sorted newest first.
func ScanLocalProjects(dir string) []LocalProjectEntry {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return []LocalProjectEntry{}
	}
	out := make([]LocalProjectEntry, 0, len(entries))
	for _, ent := range entries {
		name := ent.Name()
		if !strings.HasSuffix(strings.ToLower(name), ".aperture") {
			continue
		}
		fullPath := filepath.Join(dir, name)
		fi, err := os.Stat(fullPath)
		if err != nil {
			continue
		}
		enc, _ := storage.IsEncryptedVaultFile(fullPath)
		displayName := strings.TrimSuffix(name, filepath.Ext(name))
		out = append(out, LocalProjectEntry{
			Name:      displayName,
			Path:      fullPath,
			Encrypted: enc,
			SizeBytes: fi.Size(),
			ModTime:   fi.ModTime(),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].ModTime.After(out[j].ModTime)
	})
	return out
}

// BuildProjectBundle snapshots the active aircraft, hardware, livery, and settings.
func (c *Controller) BuildProjectBundle() *storage.ProjectBundle {
	c.mu.RLock()
	snap := c.Store.Snapshot()
	var hw *hardware.HardwareLayout
	if c.LiveHardware != nil {
		hw = c.LiveHardware.Clone()
	}
	var liv *livery.LiverySpec
	if c.ActiveLivery != nil {
		cp := c.ActiveLivery.Clone()
		liv = &cp
	}
	name := c.ProjectName
	if strings.TrimSpace(name) == "" {
		name = snap.Meta.Name
	}
	c.mu.RUnlock()

	return &storage.ProjectBundle{
		Schema: storage.SchemaProjectBundle,
		Manifest: storage.ProjectManifest{
			Schema:       model.SchemaProject,
			Name:         name,
			AircraftFile: "aircraft.json",
		},
		Aircraft: snap,
		Hardware: hw,
		Livery:   liv,
		SavedAt:  time.Now().UTC(),
	}
}

// IsStartScreenOpen reports whether the Start Screen is currently active.
func (c *Controller) IsStartScreenOpen() bool {
	return c.showStartScreen.Load()
}

// SetStartScreenOpen updates whether the Start Screen is active (thread-safe).
func (c *Controller) SetStartScreenOpen(open bool) {
	c.showStartScreen.Store(open)
}

// IsLockModalOpen reports whether the in-IDE Lock / Change Password modal is open.
func (c *Controller) IsLockModalOpen() bool {
	return c.showLockModal.Load()
}

// SetLockModalOpen updates whether the Lock / Change Password modal is open (thread-safe).
func (c *Controller) SetLockModalOpen(open bool) {
	c.showLockModal.Store(open)
}

// IsProjectEncrypted reports whether the active project is vault-encrypted (thread-safe).
func (c *Controller) IsProjectEncrypted() bool {
	return c.projectEncrypted.Load()
}

// HasProjectPath reports whether the active project has an associated local file
// path or remote vault ID (as opposed to an unsaved scratch workspace).
func (c *Controller) HasProjectPath() bool {
	if c == nil {
		return false
	}
	c.mu.RLock()
	has := strings.TrimSpace(c.ProjectPath) != "" || strings.TrimSpace(c.RemoteVaultID) != ""
	c.mu.RUnlock()
	return has
}

// DefaultProjectSaveName returns a safe default filename ("<slug>.aperture") for Save As dialogs.
func (c *Controller) DefaultProjectSaveName() string {
	var name string
	if c != nil {
		c.mu.RLock()
		name = strings.TrimSpace(c.ProjectName)
		c.mu.RUnlock()
		if name == "" && c.Store != nil {
			if snap := c.Store.Snapshot(); snap != nil {
				name = strings.TrimSpace(snap.Meta.Name)
			}
		}
	}
	return SlugifyProjectName(name) + ".aperture"
}

func (c *Controller) replaceVaultSecretLocked(next *storage.SecretBuf) {
	if c.vaultSecret != nil && c.vaultSecret != next {
		c.vaultSecret.Destroy()
	}
	c.vaultSecret = next
}

func isBuiltInRefID(id string) bool {
	return manifest.IsBuiltInRefID(id)
}

func customRefIDForModel(m *model.AircraftModel) string {
	if m != nil {
		id := strings.TrimSpace(m.Meta.ID)
		if id != "" && !isBuiltInRefID(id) {
			return id
		}
	}
	return "custom"
}

// ApplyProjectBundle loads a decrypted or plaintext ProjectBundle into the IDE.
func (c *Controller) ApplyProjectBundle(
	bundle *storage.ProjectBundle,
	localPath string,
	remoteVaultID string,
	remoteVaultRev int64,
	encrypted bool,
	secret *storage.SecretBuf,
) error {
	if bundle == nil || bundle.Aircraft == nil {
		return errors.New("app: nil project bundle")
	}
	store, err := model.NewStore(bundle.Aircraft)
	if err != nil {
		return err
	}

	c.mu.Lock()
	c.Store = store
	c.ActiveRefID = customRefIDForModel(bundle.Aircraft)
	c.ProjectPath = localPath
	c.ProjectName = bundle.Manifest.Name
	if c.ProjectName == "" {
		c.ProjectName = bundle.Aircraft.Meta.Name
	}
	c.projectEncrypted.Store(encrypted)
	c.RemoteVaultID = remoteVaultID
	c.RemoteVaultRev = remoteVaultRev
	c.replaceVaultSecretLocked(secret)
	if bundle.Livery != nil {
		cp := bundle.Livery.Clone()
		c.ActiveLivery = &cp
	} else {
		c.ActiveLivery = defaultLiveryForRef("custom", bundle.Aircraft)
	}
	if bundle.Hardware != nil {
		c.LiveHardware = bundle.Hardware.Clone()
		c.setHardwareAutoDefault(false)
	} else {
		c.LiveHardware = hardware.DefaultLayoutForModel(bundle.Aircraft)
		c.setHardwareAutoDefault(true)
	}
	c.LiveRig = kinematics.DefaultRigForModel(bundle.Aircraft)
	c.baseHWCGValid = false
	c.SelectedComp = 0
	c.SelectedHardwareID = ""
	c.clearMultiSelectionLocked()
	c.resetUndoAndDirtyLocked()
	c.showStartScreen.Store(false)
	c.showLockModal.Store(false)
	c.mu.Unlock()

	c.RefreshLivePhysics(context.Background())
	if sc := c.Scene(); sc != nil && sc.Primary != nil {
		c.Camera.FitBBox(sc.Primary.BBox)
	}
	c.MarkDirty(DirtyLayout | DirtySceneGeom | DirtySceneAero | DirtyCamera | DirtyCharts)
	return nil
}

// CreateNewProjectLocal creates a new project from a template and persists it locally
// as either an encrypted zero-knowledge vault or a plaintext .aperture bundle.
func (c *Controller) CreateNewProjectLocal(
	name string,
	templateID string,
	targetPath string,
	encrypt bool,
	password string,
) error {
	cleanName := strings.TrimSpace(name)
	if cleanName == "" {
		cleanName = "Untitled Airframe"
	}
	targetPath = strings.TrimSpace(targetPath)
	if targetPath == "" {
		targetPath = filepath.Join(DefaultProjectsDir(), SlugifyProjectName(cleanName)+".aperture")
	}
	if _, err := os.Lstat(targetPath); err == nil {
		return fmt.Errorf("project %q already exists at %s; choose a different name", cleanName, targetPath)
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("inspect project path: %w", err)
	}
	if err := c.LoadReferenceAircraft(templateID); err != nil {
		return err
	}

	snap := c.Store.Snapshot()
	snap.Meta.Name = cleanName
	snap.Revision = ""
	store, err := model.NewStore(snap)
	if err != nil {
		return err
	}

	c.mu.Lock()
	c.Store = store
	c.ActiveRefID = "custom"
	c.ProjectName = cleanName
	c.ProjectPath = targetPath
	c.RemoteVaultID = ""
	c.RemoteVaultRev = 0
	c.mu.Unlock()

	bundle := c.BuildProjectBundle()
	if encrypt {
		sb, err := storage.NewSecretBufFromString(password)
		if err != nil {
			return err
		}
		if err := storage.SaveProjectEncryptedWithSecret(targetPath, bundle, sb); err != nil {
			sb.Destroy()
			return err
		}
		c.mu.Lock()
		c.replaceVaultSecretLocked(sb)
		c.projectEncrypted.Store(true)
		c.resetUndoAndDirtyLocked()
		c.showStartScreen.Store(false)
		c.mu.Unlock()
		c.LogConsole("VAULT", "Created encrypted project vault: %s", targetPath)
	} else {
		if err := storage.SaveProjectBundleFile(targetPath, bundle); err != nil {
			return err
		}
		c.mu.Lock()
		c.replaceVaultSecretLocked(nil)
		c.projectEncrypted.Store(false)
		c.resetUndoAndDirtyLocked()
		c.showStartScreen.Store(false)
		c.mu.Unlock()
		c.LogConsole("FILE", "Created project: %s", targetPath)
	}
	c.MarkDirty(DirtyLayout | DirtySceneGeom)
	return nil
}

// CreateNewProjectRemote creates a new project on a remote Aperture Server.
// When encrypt is true, encryption happens strictly client-side via Blind Vaults.
func (c *Controller) CreateNewProjectRemote(
	ctx context.Context,
	client *server.Client,
	name string,
	templateID string,
	encrypt bool,
	password string,
) error {
	if client == nil {
		return errors.New("app: no remote server client configured")
	}
	cleanName := strings.TrimSpace(name)
	if cleanName == "" {
		cleanName = "Untitled Airframe"
	}
	if err := c.LoadReferenceAircraft(templateID); err != nil {
		return err
	}
	snap := c.Store.Snapshot()
	snap.Meta.Name = cleanName
	snap.Revision = ""
	store, err := model.NewStore(snap)
	if err != nil {
		return err
	}

	c.mu.Lock()
	c.Store = store
	c.ActiveRefID = "custom"
	c.ProjectName = cleanName
	c.ProjectPath = ""
	c.ServerClient = client
	c.ServerLabel = client.BaseURL()
	c.mu.Unlock()

	bundle := c.BuildProjectBundle()
	if encrypt {
		sb, err := storage.NewSecretBufFromString(password)
		if err != nil {
			return err
		}
		sum, err := client.CreateEncryptedVaultWithSecret(ctx, bundle, sb)
		if err != nil {
			sb.Destroy()
			return err
		}
		c.mu.Lock()
		c.replaceVaultSecretLocked(sb)
		c.projectEncrypted.Store(true)
		c.RemoteVaultID = sum.VaultID
		c.RemoteVaultRev = sum.Revision
		c.resetUndoAndDirtyLocked()
		c.showStartScreen.Store(false)
		c.mu.Unlock()
		c.LogConsole("VAULT", "Created remote blind vault %s (rev %d)", sum.VaultID, sum.Revision)
		c.MarkDirty(DirtyLayout | DirtySceneGeom)
		return nil
	}

	projSnap, err := client.CreateProject(ctx, server.CreateProjectRequest{
		Name:  cleanName,
		Model: bundle.Aircraft,
	})
	if err != nil {
		return err
	}
	c.mu.Lock()
	c.replaceVaultSecretLocked(nil)
	c.projectEncrypted.Store(false)
	c.RemoteVaultID = ""
	c.RemoteVaultRev = 0
	c.resetUndoAndDirtyLocked()
	c.showStartScreen.Store(false)
	c.mu.Unlock()
	c.LogConsole("SERVER", "Created remote project %s (%s)", projSnap.Name, projSnap.ID)
	c.MarkDirty(DirtyLayout | DirtySceneGeom)
	return nil
}

// OpenLocalProject opens a local .aperture file or directory, decrypting if locked.
func (c *Controller) OpenLocalProject(path string, password string) error {
	locked, err := storage.IsEncryptedVaultFile(path)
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
		bundle, err := storage.LoadProjectEncryptedWithSecret(path, sb)
		if err != nil {
			sb.Destroy()
			return err
		}
		if err := c.ApplyProjectBundle(bundle, path, "", 0, true, sb); err != nil {
			sb.Destroy()
			return err
		}
		c.LogConsole("VAULT", "Unlocked encrypted project vault: %s", path)
		return nil
	}

	fi, err := os.Stat(path)
	if err != nil {
		return err
	}
	var bundle *storage.ProjectBundle
	if fi.IsDir() {
		manifest, ac, err := storage.LoadProject(path)
		if err != nil {
			return err
		}
		bundle = &storage.ProjectBundle{
			Schema:   storage.SchemaProjectBundle,
			Manifest: manifest,
			Aircraft: ac,
		}
	} else {
		bundle, err = storage.LoadProjectBundleFile(path)
		if err != nil {
			return err
		}
	}
	if err := c.ApplyProjectBundle(bundle, path, "", 0, false, nil); err != nil {
		return err
	}
	c.LogConsole("FILE", "Opened project: %s", path)
	return nil
}

// OpenRemoteVault downloads an opaque blind vault from client and decrypts it locally.
func (c *Controller) OpenRemoteVault(ctx context.Context, client *server.Client, vaultID, password string) error {
	if client == nil {
		return errors.New("app: no remote server client configured")
	}
	sb, err := storage.NewSecretBufFromString(password)
	if err != nil {
		return err
	}
	bundle, rev, err := client.LoadEncryptedVaultWithSecret(ctx, vaultID, sb)
	if err != nil {
		sb.Destroy()
		return err
	}
	c.mu.Lock()
	c.ServerClient = client
	c.ServerLabel = client.BaseURL()
	c.mu.Unlock()
	if err := c.ApplyProjectBundle(bundle, "", vaultID, rev, true, sb); err != nil {
		sb.Destroy()
		return err
	}
	c.LogConsole("VAULT", "Unlocked remote blind vault %s (rev %d)", vaultID, rev)
	return nil
}

// SaveActiveProject persists the current project. Encrypted projects are always
// re-sealed with a fresh CSPRNG salt and nonce using the off-heap SecretBuf.
func (c *Controller) SaveActiveProject(ctx context.Context) (string, error) {
	bundle := c.BuildProjectBundle()

	c.mu.RLock()
	enc := c.projectEncrypted.Load()
	localPath := c.ProjectPath
	remoteID := c.RemoteVaultID
	remoteRev := c.RemoteVaultRev
	client := c.ServerClient
	sb := c.vaultSecret
	name := c.ProjectName
	c.mu.RUnlock()

	if remoteID != "" && client != nil && enc {
		if sb == nil || sb.Destroyed() {
			return "", storage.ErrVaultLocked
		}
		sum, err := client.UpdateEncryptedVaultWithSecret(ctx, remoteID, remoteRev, bundle, sb)
		if err != nil {
			return "", err
		}
		c.mu.Lock()
		c.RemoteVaultRev = sum.Revision
		c.mu.Unlock()
		c.MarkSaved()
		return fmt.Sprintf("remote:%s@r%d", sum.VaultID, sum.Revision), nil
	}

	if strings.TrimSpace(localPath) == "" {
		if strings.TrimSpace(name) == "" {
			name = bundle.Manifest.Name
		}
		localPath = filepath.Join(DefaultProjectsDir(), SlugifyProjectName(name)+".aperture")
		c.mu.Lock()
		c.ProjectPath = localPath
		c.mu.Unlock()
	}

	if enc {
		if sb == nil || sb.Destroyed() {
			return "", storage.ErrVaultLocked
		}
		if err := storage.SaveProjectEncryptedWithSecret(localPath, bundle, sb); err != nil {
			return "", err
		}
		c.MarkSaved()
		_, _ = c.DispatchPluginHook(ctx, userplugin.EventOnSave, map[string]any{"path": localPath, "encrypted": true})
		return localPath, nil
	}

	if err := storage.SaveProjectBundleFile(localPath, bundle); err != nil {
		return "", err
	}
	c.MarkSaved()
	_, _ = c.DispatchPluginHook(ctx, userplugin.EventOnSave, map[string]any{"path": localPath, "encrypted": false})
	return localPath, nil
}

// SaveActiveProjectAs saves the active project to targetPath (appending ".aperture"
// if absent), updates the active local ProjectPath, clears dirty state, and pushes a toast.
func (c *Controller) SaveActiveProjectAs(ctx context.Context, targetPath string) (string, error) {
	if c == nil || c.Store == nil {
		return "", errors.New("app: controller not initialized")
	}
	targetPath = strings.TrimSpace(targetPath)
	if targetPath == "" {
		return "", errors.New("app: save path must not be empty")
	}
	if !strings.HasSuffix(strings.ToLower(targetPath), ".aperture") {
		targetPath += ".aperture"
	}

	bundle := c.BuildProjectBundle()

	c.mu.RLock()
	enc := c.projectEncrypted.Load()
	sb := c.vaultSecret
	c.mu.RUnlock()

	if enc {
		if sb == nil || sb.Destroyed() {
			return "", storage.ErrVaultLocked
		}
		if err := storage.SaveProjectEncryptedWithSecret(targetPath, bundle, sb); err != nil {
			return "", err
		}
	} else {
		if err := storage.SaveProjectBundleFile(targetPath, bundle); err != nil {
			return "", err
		}
	}

	c.mu.Lock()
	c.ProjectPath = targetPath
	c.RemoteVaultID = ""
	c.RemoteVaultRev = 0
	c.mu.Unlock()

	c.MarkSaved()
	_, _ = c.DispatchPluginHook(ctx, userplugin.EventOnSave, map[string]any{"path": targetPath, "encrypted": enc})
	if enc {
		c.LogConsole("VAULT", "Saved encrypted project vault to %s", targetPath)
	} else {
		c.LogConsole("FILE", "Saved project to %s", targetPath)
	}
	c.PushToast(appbase.ToastSuccess, fmt.Sprintf("Saved %s", filepath.Base(targetPath)), 4*time.Second)
	return targetPath, nil
}

// SetOrChangeVaultPassword encrypts the active project (or rotates its password)
// using a fresh off-heap SecretBuf and immediately persists the new vault.
func (c *Controller) SetOrChangeVaultPassword(ctx context.Context, newPassword string) error {
	if strings.TrimSpace(newPassword) == "" {
		return storage.ErrEmptyPassword
	}
	newSB, err := storage.NewSecretBufFromString(newPassword)
	if err != nil {
		return err
	}

	bundle := c.BuildProjectBundle()

	c.mu.RLock()
	localPath := c.ProjectPath
	remoteID := c.RemoteVaultID
	remoteRev := c.RemoteVaultRev
	client := c.ServerClient
	name := c.ProjectName
	c.mu.RUnlock()

	if remoteID != "" && client != nil {
		sum, err := client.UpdateEncryptedVaultWithSecret(ctx, remoteID, remoteRev, bundle, newSB)
		if err != nil {
			newSB.Destroy()
			return err
		}
		c.mu.Lock()
		c.replaceVaultSecretLocked(newSB)
		c.projectEncrypted.Store(true)
		c.RemoteVaultRev = sum.Revision
		c.showLockModal.Store(false)
		c.mu.Unlock()
		c.LogConsole("VAULT", "Rotated password on remote blind vault %s (rev %d)", sum.VaultID, sum.Revision)
		return nil
	}

	if strings.TrimSpace(localPath) == "" {
		if strings.TrimSpace(name) == "" {
			name = bundle.Manifest.Name
		}
		localPath = filepath.Join(DefaultProjectsDir(), SlugifyProjectName(name)+".aperture")
	}
	if err := storage.SaveProjectEncryptedWithSecret(localPath, bundle, newSB); err != nil {
		newSB.Destroy()
		return err
	}

	c.mu.Lock()
	c.replaceVaultSecretLocked(newSB)
	c.ProjectPath = localPath
	c.projectEncrypted.Store(true)
	c.showLockModal.Store(false)
	c.mu.Unlock()
	c.LogConsole("VAULT", "Locked & encrypted project vault: %s", localPath)
	c.MarkDirty(DirtyLayout)
	return nil
}

// LockVaultAndReturnToStart destroys the off-heap SecretBuf, clears console/activity
// history and telemetry buffers, replaces active in-memory aircraft geometry with an
// empty blank stub, triggers runtime.GC(), and returns to the Start Screen.
func (c *Controller) LockVaultAndReturnToStart() {
	c.mu.Lock()
	c.replaceVaultSecretLocked(nil)
	c.ProjectPath = ""
	c.ProjectName = ""
	c.projectEncrypted.Store(false)
	c.RemoteVaultID = ""
	c.RemoteVaultRev = 0
	c.TelemHistory = nil
	c.LatestTelem = TelemetryFrame{}
	c.Proposals = nil
	c.Activity = nil
	c.DFMFindings = nil
	c.LiveBlueprint = LiveBlueprintState{}
	c.clearObservablesLocked()
	c.LiveStruct = nil
	if c.Ring != nil {
		clear(c.Ring.buf)
		c.Ring.head.Store(0)
		c.Ring.tail.Store(0)
	}
	c.showLockModal.Store(false)
	c.showStartScreen.Store(true)
	c.mu.Unlock()

	_ = c.LoadReferenceAircraft("blank")
	c.ClearConsole()
	runtime.GC()
	c.MarkDirty(DirtyLayout | DirtySceneGeom)
}

// WipeSecretsOnShutdown destroys any active off-heap SecretBuf on application exit.
func (c *Controller) WipeSecretsOnShutdown() {
	c.mu.Lock()
	c.replaceVaultSecretLocked(nil)
	c.mu.Unlock()
	runtime.GC()
}
