package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/NullPunktsystems/Aperture/internal/ui/manifest"
	"github.com/NullPunktsystems/Aperture/pkg/airframevcs"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/kinematics"
	"github.com/NullPunktsystems/Aperture/pkg/livery"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/server"
	"github.com/NullPunktsystems/Aperture/pkg/storage"
	"github.com/NullPunktsystems/Gongjang-core/pkg/mechatronics"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/appbase"
	"github.com/NullPunktsystems/Gongjang-core/pkg/userplugin"
)

const (
	bundleKeyControlMixer = "b5.control_mixer"
	bundleKeyCustomMeshes = "b5.custom_meshes"
	bundleKeyThreeView    = "b5.three_view"
	bundleKeyMasks        = "b5.masks"
	bundleKeyComments     = "b5.comments"
	bundleKeyAeroProp     = "b5.aero_prop"
	bundleKeyBoardSync    = "b5.board_sync"

	// MaxEmbeddedMeshBytes caps embedded STL/OBJ payload size per mesh asset (16 MiB).
	MaxEmbeddedMeshBytes = 16 << 20
	// MaxThreeViewPNGBytes caps embedded 3-view reference PNG payload size per plane (8 MiB).
	MaxThreeViewPNGBytes = 8 << 20
)

// CustomMeshAsset stores a custom imported .STL or .OBJ mesh reference and optional embedded bytes.
type CustomMeshAsset struct {
	ID         string      `json:"id"`
	Name       string      `json:"name"`
	Format     string      `json:"format"` // "stl" | "obj"
	SourcePath string      `json:"source_path,omitempty"`
	DataBase64 string      `json:"data_base64,omitempty"`
	Transform  [16]float64 `json:"transform,omitempty"`
}

// ValidateCustomMeshAsset checks format, path traversal, and embedded byte size bounds.
func ValidateCustomMeshAsset(a CustomMeshAsset) error {
	if strings.TrimSpace(a.ID) == "" {
		return errors.New("app: custom mesh id is required")
	}
	f := strings.ToLower(strings.TrimSpace(a.Format))
	if f != "stl" && f != "obj" {
		return fmt.Errorf("app: unsupported custom mesh format %q (must be stl or obj)", a.Format)
	}
	if p := strings.TrimSpace(a.SourcePath); p != "" {
		if strings.ContainsAny(p, "\x00\r\n") {
			return errors.New("app: invalid control character in custom mesh path")
		}
		clean := filepath.ToSlash(filepath.Clean(p))
		for _, seg := range strings.Split(clean, "/") {
			if seg == ".." {
				return fmt.Errorf("app: path traversal rejected in custom mesh path %q", p)
			}
		}
	}
	if a.DataBase64 != "" {
		if base64.StdEncoding.DecodedLen(len(a.DataBase64)) > MaxEmbeddedMeshBytes+4 {
			return fmt.Errorf("app: custom mesh %q exceeds %d byte limit", a.ID, MaxEmbeddedMeshBytes)
		}
		raw, err := base64.StdEncoding.DecodeString(a.DataBase64)
		if err != nil {
			return fmt.Errorf("app: invalid base64 in custom mesh %q: %w", a.ID, err)
		}
		if len(raw) > MaxEmbeddedMeshBytes {
			return fmt.Errorf("app: custom mesh %q exceeds %d byte limit", a.ID, MaxEmbeddedMeshBytes)
		}
	}
	return nil
}

// ThreeViewPlane stores a calibrated 3-view reference PNG plane for CAD tracing (Stage-2 B2 seam).
type ThreeViewPlane struct {
	View          string  `json:"view"` // "top" | "side" | "front"
	Name          string  `json:"name,omitempty"`
	PNGDataBase64 string  `json:"png_data_base64,omitempty"`
	WidthPx       int     `json:"width_px,omitempty"`
	HeightPx      int     `json:"height_px,omitempty"`
	OriginX       float64 `json:"origin_x,omitempty"`
	OriginY       float64 `json:"origin_y,omitempty"`
	OriginZ       float64 `json:"origin_z,omitempty"`
	ScaleMPerPx   float64 `json:"scale_m_per_px,omitempty"`
	Opacity       float64 `json:"opacity,omitempty"`
	Visible       bool    `json:"visible"`
}

// ThreeViewOverlayBundle holds calibrated 3-view reference planes serialized in .aperture bundles.
type ThreeViewOverlayBundle struct {
	Visible bool             `json:"visible"`
	Planes  []ThreeViewPlane `json:"planes,omitempty"`
}

type aeroPropSettingsBundle struct {
	AeroMach     float64 `json:"aero_mach"`
	AeroAltM     float64 `json:"aero_alt_m"`
	PropPLA      float64 `json:"prop_pla"`
	PropAltM     float64 `json:"prop_alt_m"`
	FuelFraction float64 `json:"fuel_fraction"`
}

type workstationMaskBundle struct {
	Hidden     map[string]bool `json:"hidden,omitempty"`
	Suppressed map[string]bool `json:"suppressed,omitempty"`
}

type boardSyncBundle struct {
	Board     mechatronics.MountedBoard       `json:"board"`
	Standoffs []mechatronics.FastenerInstance `json:"standoffs,omitempty"`
	Source    string                          `json:"source,omitempty"`
	Summary   string                          `json:"summary,omitempty"`
	MassG     float64                         `json:"mass_g,omitempty"`
	PowerW    float64                         `json:"power_w,omitempty"`
}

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
		if !enc && !fi.IsDir() {
			if b, loadErr := storage.LoadProjectBundleFile(fullPath); loadErr == nil && b != nil {
				var acName string
				if b.Aircraft != nil {
					acName = b.Aircraft.Meta.Name
				}
				displayName = HumanProjectTitle(b.Manifest.Name, acName, fullPath)
			}
		}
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

// BuildProjectBundle snapshots the active aircraft, hardware, livery, and all #87 project state.
func (c *Controller) BuildProjectBundle() *storage.ProjectBundle {
	c.mu.RLock()
	snap := c.Store.Snapshot()
	if snap != nil {
		if cp, err := snap.Clone(); err == nil {
			snap = cp
		}
	}
	var hw *hardware.HardwareLayout
	if c.LiveHardware != nil {
		hw = c.LiveHardware.Clone()
	}
	var liv *livery.LiverySpec
	if c.ActiveLivery != nil {
		cp := c.ActiveLivery.Clone()
		liv = &cp
	}
	name := HumanProjectTitle(c.ProjectName, snap.Meta.Name, c.ProjectPath)
	mixer := c.ControlMixer
	aeroProp := aeroPropSettingsBundle{
		AeroMach:     c.AeroMach,
		AeroAltM:     c.AeroAltM,
		PropPLA:      c.PropPLA,
		PropAltM:     c.PropAltM,
		FuelFraction: c.FuelFraction,
	}
	boardPayload := boardSyncBundle{
		Board:     c.SyncedBoard,
		Standoffs: append([]mechatronics.FastenerInstance(nil), c.SyncedStandoffs...),
		Source:    c.BoardSyncSource,
		Summary:   c.LastBoardSyncSummary,
		MassG:     c.SyncedBoardMassG,
		PowerW:    c.SyncedBoardPowerW,
	}
	hasBoard := strings.TrimSpace(c.SyncedBoard.Board.ID) != "" || len(c.SyncedStandoffs) > 0 || strings.TrimSpace(c.BoardSyncSource) != ""
	c.mu.RUnlock()

	st := c.ensureB5State()
	st.mu.RLock()
	meshes := append([]CustomMeshAsset(nil), st.customMeshes...)
	threeView := ThreeViewOverlayBundle{
		Visible: st.threeView.Visible,
		Planes:  append([]ThreeViewPlane(nil), st.threeView.Planes...),
	}
	st.mu.RUnlock()

	c.workstationMu.RLock()
	var masks workstationMaskBundle
	var commentStore *airframevcs.CommentStore
	if c.workstation != nil {
		if len(c.workstation.HiddenFeatures) > 0 {
			masks.Hidden = make(map[string]bool, len(c.workstation.HiddenFeatures))
			for k, v := range c.workstation.HiddenFeatures {
				if v {
					masks.Hidden[k] = true
				}
			}
		}
		if len(c.workstation.SuppressedFeatures) > 0 {
			masks.Suppressed = make(map[string]bool, len(c.workstation.SuppressedFeatures))
			for k, v := range c.workstation.SuppressedFeatures {
				if v {
					masks.Suppressed[k] = true
				}
			}
		}
		commentStore = c.workstation.Comments
	}
	c.workstationMu.RUnlock()

	settings := make(map[string]string, 7)
	if mixer != nil {
		if b, err := json.Marshal(mixer); err == nil {
			settings[bundleKeyControlMixer] = string(b)
		}
	}
	if len(meshes) > 0 {
		if b, err := json.Marshal(meshes); err == nil {
			settings[bundleKeyCustomMeshes] = string(b)
		}
	}
	if threeView.Visible || len(threeView.Planes) > 0 {
		if b, err := json.Marshal(threeView); err == nil {
			settings[bundleKeyThreeView] = string(b)
		}
	}
	if len(masks.Hidden) > 0 || len(masks.Suppressed) > 0 {
		if b, err := json.Marshal(masks); err == nil {
			settings[bundleKeyMasks] = string(b)
		}
	}
	if commentStore != nil && len(commentStore.List()) > 0 {
		if b, err := json.Marshal(commentStore); err == nil {
			settings[bundleKeyComments] = string(b)
		}
	}
	if b, err := json.Marshal(aeroProp); err == nil {
		settings[bundleKeyAeroProp] = string(b)
	}
	if hasBoard {
		if b, err := json.Marshal(boardPayload); err == nil {
			settings[bundleKeyBoardSync] = string(b)
		}
	}
	c.marshalWave46Settings(settings)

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
		Settings: settings,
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
	c.ProjectName = HumanProjectTitle(bundle.Manifest.Name, bundle.Aircraft.Meta.Name, localPath)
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
	c.ControlMixer = kinematics.DefaultMixerForModel(bundle.Aircraft)
	if raw, ok := bundle.Settings[bundleKeyControlMixer]; ok && strings.TrimSpace(raw) != "" {
		var mx kinematics.ControlMixer
		if err := json.Unmarshal([]byte(raw), &mx); err == nil {
			c.ControlMixer = &mx
		}
	}
	if raw, ok := bundle.Settings[bundleKeyAeroProp]; ok && strings.TrimSpace(raw) != "" {
		var ap aeroPropSettingsBundle
		if err := json.Unmarshal([]byte(raw), &ap); err == nil {
			if !math.IsNaN(ap.AeroMach) && !math.IsInf(ap.AeroMach, 0) && ap.AeroMach > 0 {
				c.AeroMach = math.Max(0.02, math.Min(5.0, ap.AeroMach))
			}
			if !math.IsNaN(ap.AeroAltM) && !math.IsInf(ap.AeroAltM, 0) {
				c.AeroAltM = math.Max(0.0, math.Min(25000.0, ap.AeroAltM))
			}
			if !math.IsNaN(ap.PropPLA) && !math.IsInf(ap.PropPLA, 0) {
				c.PropPLA = math.Max(0.0, math.Min(1.5, ap.PropPLA))
			}
			if !math.IsNaN(ap.PropAltM) && !math.IsInf(ap.PropAltM, 0) {
				c.PropAltM = math.Max(0.0, math.Min(25000.0, ap.PropAltM))
			}
			if !math.IsNaN(ap.FuelFraction) && !math.IsInf(ap.FuelFraction, 0) {
				c.FuelFraction = math.Max(0.0, math.Min(1.0, ap.FuelFraction))
			}
		}
	}
	if raw, ok := bundle.Settings[bundleKeyBoardSync]; ok && strings.TrimSpace(raw) != "" {
		var bs boardSyncBundle
		if err := json.Unmarshal([]byte(raw), &bs); err == nil {
			c.SyncedBoard = bs.Board
			c.SyncedStandoffs = append([]mechatronics.FastenerInstance(nil), bs.Standoffs...)
			c.BoardSyncSource = bs.Source
			c.LastBoardSyncSummary = bs.Summary
			c.SyncedBoardMassG = bs.MassG
			c.SyncedBoardPowerW = bs.PowerW
		}
	}
	c.baseHWCGValid = false
	c.SelectedComp = 0
	c.SelectedHardwareID = ""
	c.clearMultiSelectionLocked()
	c.resetUndoAndDirtyLocked()
	c.showStartScreen.Store(false)
	c.showLockModal.Store(false)
	c.mu.Unlock()

	c.clearWave46Stores()
	c.restoreB5BundleExtras(bundle.Settings)
	c.restoreWave46Settings(bundle.Settings)

	c.mu.Lock()
	c.resetUndoAndDirtyLocked()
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
		c.CleanupAutosave()
		c.MarkSaved()
		_, _ = c.DispatchPluginHook(ctx, userplugin.EventOnSave, map[string]any{"path": localPath, "encrypted": true})
		return localPath, nil
	}

	if err := storage.SaveProjectBundleFile(localPath, bundle); err != nil {
		return "", err
	}
	c.CleanupAutosave()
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

	c.CleanupAutosave()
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
	c.StopAutosave(true)
	c.CancelAllAsyncWorkers()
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

	c.clearWave46Stores()
	_ = c.LoadReferenceAircraft("blank")
	c.ClearConsole()
	runtime.GC()
	c.MarkDirty(DirtyLayout | DirtySceneGeom)
}

// WipeSecretsOnShutdown destroys any active off-heap SecretBuf on application exit.
func (c *Controller) WipeSecretsOnShutdown() {
	c.StopAutosave(true)
	c.CancelAllAsyncWorkers()
	c.mu.Lock()
	c.replaceVaultSecretLocked(nil)
	c.mu.Unlock()
	runtime.GC()
}
