package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/storage"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// BackendMode identifies Headless Standalone vs Live IDE Attached mode.
type BackendMode string

const (
	ModeHeadless    BackendMode = "headless"
	ModeIDEAttached BackendMode = "ide_attached"
)

// SnapshotTag records a named checkpoint in workspace revision history.
type SnapshotTag struct {
	Label     string           `json:"label"`
	Revision  model.RevisionID `json:"revision_id"`
	Notes     string           `json:"notes,omitempty"`
	Timestamp string           `json:"timestamp_utc"`
}

// EngineBackend decouples pkg/mcp protocol & tool routing from execution mode
// (HeadlessBackend vs IDEAttachedBackend) and allows Wave 2 solver wiring.
type EngineBackend interface {
	Mode() BackendMode
	ProjectPath() string
	CreateProject(ctx context.Context, path, name, template, class, desc string) (*model.AircraftModel, error)
	OpenProject(ctx context.Context, path string) (*model.AircraftModel, error)
	CurrentModel(ctx context.Context) (*model.AircraftModel, model.RevisionID, error)
	CommitCommand(ctx context.Context, cmd model.Command, rationale string) (*model.AircraftModel, model.DiffSummary, error)
	Rollback(ctx context.Context, target model.RevisionID) (*model.AircraftModel, error)
	TagSnapshot(ctx context.Context, label, notes string) (SnapshotTag, error)
	ListRevisions(ctx context.Context) []SnapshotTag
	// ExecuteTool delegates specialized solver tools (aero/prop/struct/flight/render/blueprint)
	// once Wave 2 wires concrete physics backends. Returning (nil, nil) falls back to built-in handlers.
	ExecuteTool(ctx context.Context, name string, args map[string]any, m *model.AircraftModel) (any, error)
}

// HeadlessBackend executes directly in-process using pkg/model.Store and pkg/storage.
type HeadlessBackend struct {
	mu          sync.RWMutex
	projectPath string
	store       *model.Store
	snapshots   map[string]SnapshotTag
	revisions   []SnapshotTag
	extHandler  func(ctx context.Context, name string, args map[string]any, m *model.AircraftModel) (any, error)
}

// NewHeadlessBackend constructs a headless backend with a default blank AircraftModel.
func NewHeadlessBackend() *HeadlessBackend {
	def := defaultBlankAircraft("Untitled Aircraft", "ga")
	st, _ := model.NewStore(def)
	return &HeadlessBackend{
		store:     st,
		snapshots: make(map[string]SnapshotTag),
		revisions: []SnapshotTag{{
			Label:     "initial",
			Revision:  def.Revision,
			Timestamp: time.Now().UTC().Format(time.RFC3339),
		}},
	}
}

// SetExtensionHandler registers a Wave 2 physics/render/blueprint dispatcher.
func (h *HeadlessBackend) SetExtensionHandler(fn func(ctx context.Context, name string, args map[string]any, m *model.AircraftModel) (any, error)) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.extHandler = fn
}

func (h *HeadlessBackend) Mode() BackendMode { return ModeHeadless }

func (h *HeadlessBackend) ProjectPath() string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.projectPath
}

func (h *HeadlessBackend) CreateProject(ctx context.Context, path, name, template, class, desc string) (*model.AircraftModel, error) {
	if class == "" {
		class = "ga"
	}
	ac := defaultBlankAircraft(name, class)
	ac.Meta.Description = desc
	if template != "" && template != "blank" {
		ac.Meta.Tags = append(ac.Meta.Tags, "template:"+template)
	}
	if err := ac.Finalize(); err != nil {
		return nil, err
	}
	if path != "" {
		manifest := storage.ProjectManifest{
			Schema:       model.SchemaProject,
			Name:         name,
			AircraftFile: "aircraft.json",
		}
		if err := storage.SaveProject(path, manifest, ac); err != nil {
			return nil, err
		}
	}
	st, err := model.NewStore(ac)
	if err != nil {
		return nil, err
	}
	h.mu.Lock()
	h.projectPath = path
	h.store = st
	h.snapshots = make(map[string]SnapshotTag)
	h.revisions = []SnapshotTag{{
		Label:     "created",
		Revision:  ac.Revision,
		Timestamp: time.Now().UTC().Format(time.RFC3339),
	}}
	h.mu.Unlock()
	return ac, nil
}

func (h *HeadlessBackend) OpenProject(ctx context.Context, path string) (*model.AircraftModel, error) {
	_, ac, err := storage.LoadProject(path)
	if err != nil {
		return nil, err
	}
	st, err := model.NewStore(ac)
	if err != nil {
		return nil, err
	}
	h.mu.Lock()
	h.projectPath = path
	h.store = st
	h.snapshots = make(map[string]SnapshotTag)
	h.revisions = []SnapshotTag{{
		Label:     "opened",
		Revision:  ac.Revision,
		Timestamp: time.Now().UTC().Format(time.RFC3339),
	}}
	h.mu.Unlock()
	return ac, nil
}

func (h *HeadlessBackend) CurrentModel(ctx context.Context) (*model.AircraftModel, model.RevisionID, error) {
	h.mu.RLock()
	st := h.store
	h.mu.RUnlock()
	if st == nil {
		return nil, "", &DomainError{Code: ErrProjectNotOpen, Message: "no active aircraft project"}
	}
	snap := st.Snapshot()
	return snap, snap.Revision, nil
}

func (h *HeadlessBackend) CommitCommand(ctx context.Context, cmd model.Command, rationale string) (*model.AircraftModel, model.DiffSummary, error) {
	h.mu.Lock()
	st := h.store
	path := h.projectPath
	h.mu.Unlock()
	if st == nil {
		return nil, model.DiffSummary{}, &DomainError{Code: ErrProjectNotOpen, Message: "no active aircraft project"}
	}
	next, diff, err := st.Commit(cmd)
	if err != nil {
		return nil, model.DiffSummary{}, err
	}
	if path != "" {
		_ = storage.SaveProject(path, storage.ProjectManifest{Name: next.Meta.Name}, next)
	}
	h.mu.Lock()
	h.revisions = append(h.revisions, SnapshotTag{
		Label:     cmd.Description(),
		Revision:  next.Revision,
		Notes:     rationale,
		Timestamp: time.Now().UTC().Format(time.RFC3339),
	})
	h.mu.Unlock()
	return next, diff, nil
}

func (h *HeadlessBackend) Rollback(ctx context.Context, target model.RevisionID) (*model.AircraftModel, error) {
	h.mu.Lock()
	st := h.store
	if snap, ok := h.snapshots[string(target)]; ok {
		target = snap.Revision
	}
	h.mu.Unlock()
	if st == nil {
		return nil, &DomainError{Code: ErrProjectNotOpen, Message: "no active aircraft project"}
	}
	m, err := st.Checkout(target)
	if err != nil {
		return nil, &DomainError{Code: ErrRevisionNotFound, Message: err.Error()}
	}
	return m, nil
}

func (h *HeadlessBackend) TagSnapshot(ctx context.Context, label, notes string) (SnapshotTag, error) {
	_, rev, err := h.CurrentModel(ctx)
	if err != nil {
		return SnapshotTag{}, err
	}
	tag := SnapshotTag{
		Label:     label,
		Revision:  rev,
		Notes:     notes,
		Timestamp: time.Now().UTC().Format(time.RFC3339),
	}
	h.mu.Lock()
	h.snapshots[label] = tag
	h.revisions = append(h.revisions, tag)
	h.mu.Unlock()
	return tag, nil
}

func (h *HeadlessBackend) ListRevisions(ctx context.Context) []SnapshotTag {
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := make([]SnapshotTag, len(h.revisions))
	copy(out, h.revisions)
	return out
}

// ReplaceModel replaces the active model store with a clone of m, preserving projectPath.
func (h *HeadlessBackend) ReplaceModel(m *model.AircraftModel) error {
	if m == nil {
		return &DomainError{Code: ErrInvalidParameter, Message: "cannot replace model with nil"}
	}
	cp, err := m.Clone()
	if err != nil {
		return fmt.Errorf("clone model: %w", err)
	}
	if err := cp.Finalize(); err != nil {
		return fmt.Errorf("finalize model: %w", err)
	}
	st, err := model.NewStore(cp)
	if err != nil {
		return fmt.Errorf("create store: %w", err)
	}
	h.mu.Lock()
	h.store = st
	h.revisions = append(h.revisions, SnapshotTag{
		Label:     "ide_sync",
		Revision:  cp.Revision,
		Timestamp: time.Now().UTC().Format(time.RFC3339),
	})
	h.mu.Unlock()
	return nil
}

func (h *HeadlessBackend) ExecuteTool(ctx context.Context, name string, args map[string]any, m *model.AircraftModel) (any, error) {
	h.mu.RLock()
	fn := h.extHandler
	h.mu.RUnlock()
	if fn != nil {
		return fn(ctx, name, args, m)
	}
	return nil, nil
}

func defaultBlankAircraft(name, class string) *model.AircraftModel {
	ac := &model.AircraftModel{
		Schema: model.SchemaAircraft,
		Meta: model.AircraftMetadata{
			ID:             "aperture-aircraft",
			Name:           name,
			Classification: class,
		},
		Ref: model.ReferenceGeom{
			SRef:   16.0,
			BRef:   11.0,
			CRef:   1.45,
			MRCCAD: math3d.Vec3{X: 1.8, Y: 0, Z: 0},
		},
		Geometry: model.GeometryTree{
			Wings: []model.WingSpec{
				{
					ID:        "main",
					Name:      "Main Wing",
					Role:      "main_wing",
					Symmetric: true,
					OriginCAD: math3d.Vec3{X: 1.4, Y: 0, Z: 0},
					Sections: []model.WingSection{
						{SpanY: 0, Chord: 1.6, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412", ThickMax: 0.12}},
						{SpanY: 5.5, Chord: 1.1, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412", ThickMax: 0.12}},
					},
				},
			},
		},
		Structure: model.StructureSpec{
			NLimitPos:     3.8,
			NLimitNeg:     -1.52,
			SafetyFactor:  1.5,
			FrontSparFrac: 0.15,
			RearSparFrac:  0.65,
			MaterialSpec:  "AMS-4045 (7075-T6)",
		},
		FCS: model.FCSSpec{Architecture: "mechanical"},
	}
	_ = ac.Finalize()
	return ac
}

type modelReplacer interface {
	ReplaceModel(m *model.AircraftModel) error
}

type hardwareReplacer interface {
	ReplaceHardwareJSON(raw json.RawMessage) error
}

// IDEAttachedBackend connects over a local Unix domain socket
// ($XDG_RUNTIME_DIR/aperture/ide-<pid>.sock) using NDJSON JSON-RPC 2.0 so AI
// tools execute on a full EngineBackend while syncing models bidirectionally
// with the running cmd/aperture desktop IDE.
type IDEAttachedBackend struct {
	base          EngineBackend
	socketPath    string
	mu            sync.Mutex
	reqSeq        int64
	lastSyncedRev model.RevisionID
	syncProbed    bool
	syncSupported bool
}

// NewIDEAttachedBackend creates an IDE-attached backend backed by HeadlessBackend.
func NewIDEAttachedBackend(socketPath string) *IDEAttachedBackend {
	return NewIDEAttachedBackendWithBase(socketPath, NewHeadlessBackend())
}

// NewIDEAttachedBackendWithBase creates an IDE-attached backend delegating tool
// execution to base (e.g. livebackend.New()) and syncing mutations to socketPath.
func NewIDEAttachedBackendWithBase(socketPath string, base EngineBackend) *IDEAttachedBackend {
	if base == nil {
		base = NewHeadlessBackend()
	}
	return &IDEAttachedBackend{
		base:       base,
		socketPath: socketPath,
	}
}

// DiscoverIDESocket locates an active Aperture IDE Unix socket in XDG_RUNTIME_DIR
// or the platform temporary directory fallback.
func DiscoverIDESocket() (string, error) {
	return discoverIDESocketIn(runtime.GOOS, os.Getenv("XDG_RUNTIME_DIR"), os.TempDir(), os.Getuid())
}

func discoverIDESocketIn(goos, runtimeDir, tempDir string, uid int) (string, error) {
	var patterns []string
	if rd := strings.TrimSpace(runtimeDir); rd != "" {
		patterns = append(patterns, filepath.Join(rd, "aperture", "ide-*.sock"))
	}
	if td := strings.TrimSpace(tempDir); td != "" {
		if goos != "windows" && uid >= 0 {
			patterns = append(patterns, filepath.Join(td, fmt.Sprintf("aperture-%d", uid), "ide-*.sock"))
		} else {
			patterns = append(patterns, filepath.Join(td, "aperture-local", "ide-*.sock"))
		}
		patterns = append(patterns, filepath.Join(td, "aperture", "ide-*.sock"))
	}
	for _, pat := range patterns {
		matches, err := filepath.Glob(pat)
		if err == nil && len(matches) > 0 {
			return matches[0], nil
		}
	}
	return "", errors.New("mcp: no running Aperture IDE socket found")
}

func (b *IDEAttachedBackend) Mode() BackendMode { return ModeIDEAttached }

// SocketPath returns the configured Aperture IDE Unix domain socket path.
func (b *IDEAttachedBackend) SocketPath() string { return b.socketPath }

func (b *IDEAttachedBackend) ProjectPath() string { return b.base.ProjectPath() }

func (b *IDEAttachedBackend) CreateProject(ctx context.Context, path, name, template, class, desc string) (*model.AircraftModel, error) {
	ac, err := b.base.CreateProject(ctx, path, name, template, class, desc)
	if err != nil {
		return nil, err
	}
	if err := b.pushToIDE(ctx, ac, nil, "project_create"); err != nil {
		return nil, err
	}
	return ac, nil
}

func (b *IDEAttachedBackend) OpenProject(ctx context.Context, path string) (*model.AircraftModel, error) {
	ac, err := b.base.OpenProject(ctx, path)
	if err != nil {
		return nil, err
	}
	if err := b.pushToIDE(ctx, ac, nil, "project_open"); err != nil {
		return nil, err
	}
	return ac, nil
}

func (b *IDEAttachedBackend) CurrentModel(ctx context.Context) (*model.AircraftModel, model.RevisionID, error) {
	if _, err := b.syncFromIDE(ctx); err != nil {
		return nil, "", err
	}
	return b.base.CurrentModel(ctx)
}

func (b *IDEAttachedBackend) Rollback(ctx context.Context, target model.RevisionID) (*model.AircraftModel, error) {
	ac, err := b.base.Rollback(ctx, target)
	if err != nil {
		return nil, err
	}
	if err := b.pushToIDE(ctx, ac, nil, "project_rollback"); err != nil {
		return nil, err
	}
	return ac, nil
}

func (b *IDEAttachedBackend) TagSnapshot(ctx context.Context, label, notes string) (SnapshotTag, error) {
	return b.base.TagSnapshot(ctx, label, notes)
}

func (b *IDEAttachedBackend) ListRevisions(ctx context.Context) []SnapshotTag {
	return b.base.ListRevisions(ctx)
}

// AttachSpatialFeedback forwards spatial feedback attachment to the wrapped base backend when supported.
func (b *IDEAttachedBackend) AttachSpatialFeedback(out map[string]any, m *model.AircraftModel, targetCompID string) {
	if sfp, ok := b.base.(interface {
		AttachSpatialFeedback(out map[string]any, m *model.AircraftModel, targetCompID string)
	}); ok {
		sfp.AttachSpatialFeedback(out, m, targetCompID)
	}
}

func (b *IDEAttachedBackend) ExecuteTool(ctx context.Context, name string, args map[string]any, m *model.AircraftModel) (any, error) {
	if _, syncErr := b.syncFromIDE(ctx); syncErr != nil {
		return nil, syncErr
	}
	cur, revBefore, err := b.base.CurrentModel(ctx)
	if err != nil || cur == nil {
		cur = m
		if cur != nil {
			revBefore = cur.Revision
		}
	}

	callArgs := args
	if b.socketPath != "" && strings.HasPrefix(name, "ide_debug_") {
		if existing, _ := args["socket_path"].(string); strings.TrimSpace(existing) == "" {
			cloned := make(map[string]any, len(args)+1)
			for k, v := range args {
				cloned[k] = v
			}
			cloned["socket_path"] = b.socketPath
			callArgs = cloned
		}
	}

	res, err := b.base.ExecuteTool(ctx, name, callArgs, cur)
	if err != nil {
		return res, err
	}

	afterModel, revAfter, _ := b.base.CurrentModel(ctx)
	var hwPayload any
	switch name {
	case "hardware_place_or_move":
		if resMap, ok := res.(map[string]any); ok && resMap["items"] != nil {
			hwPayload = map[string]any{
				"items":         resMap["items"],
				"fuel_fraction": resMap["fuel_fraction"],
			}
		}
	case "aircraft_new_blank":
		hwPayload = map[string]any{
			"items":         []any{},
			"fuel_fraction": 1.0,
		}
	}
	if revAfter != revBefore || hwPayload != nil {
		if syncErr := b.pushToIDE(ctx, afterModel, hwPayload, name); syncErr != nil {
			return nil, syncErr
		}
	}
	return res, nil
}

// CommitCommand syncs edits directly into the running IDE when ide.sync_model is
// supported, or falls back to ide.propose_diff on legacy proposal-only servers.
func (b *IDEAttachedBackend) CommitCommand(ctx context.Context, cmd model.Command, rationale string) (*model.AircraftModel, model.DiffSummary, error) {
	synced, syncErr := b.syncFromIDE(ctx)
	if syncErr != nil {
		return nil, model.DiffSummary{}, syncErr
	}
	if synced {
		next, diff, err := b.base.CommitCommand(ctx, cmd, rationale)
		if err != nil {
			return nil, model.DiffSummary{}, err
		}
		if err := b.pushToIDE(ctx, next, nil, rationale); err != nil {
			return nil, model.DiffSummary{}, err
		}
		return next, diff, nil
	}

	cur, rev, err := b.base.CurrentModel(ctx)
	if err != nil {
		return nil, model.DiffSummary{}, err
	}
	preview, diff, err := cmd.Apply(cur)
	if err != nil {
		return nil, model.DiffSummary{}, err
	}

	decision, feedback, err := b.proposeDiffRPC(ctx, rev, preview.Revision, cmd.Description(), rationale, diff)
	if err != nil {
		return nil, model.DiffSummary{}, err
	}
	if decision != "accepted" {
		return nil, model.DiffSummary{}, &DomainError{
			Code:        ErrProposalRejected,
			Message:     fmt.Sprintf("IDE engineer rejected proposal %q", cmd.Description()),
			Details:     map[string]any{"feedback": feedback},
			Remediation: "Revise parameters according to engineer feedback and re-propose.",
		}
	}
	return b.base.CommitCommand(ctx, cmd, rationale)
}

func isRPCMethodNotFound(err error) bool {
	var rpcErr *RPCError
	return errors.As(err, &rpcErr) && rpcErr.Code == CodeMethodNotFound
}

func (b *IDEAttachedBackend) syncFromIDE(ctx context.Context) (bool, error) {
	b.mu.Lock()
	if b.syncProbed && !b.syncSupported {
		b.mu.Unlock()
		return false, nil
	}
	b.mu.Unlock()

	m, rev, rawHW, err := GetIDEModelWithHardware(ctx, b.socketPath)
	if err != nil {
		if isRPCMethodNotFound(err) {
			b.mu.Lock()
			b.syncProbed = true
			b.syncSupported = false
			b.mu.Unlock()
		}
		return false, nil
	}

	b.mu.Lock()
	b.syncProbed = true
	b.syncSupported = true
	needReplace := rev != b.lastSyncedRev
	b.mu.Unlock()

	if needReplace {
		if replacer, ok := b.base.(modelReplacer); ok {
			if err := replacer.ReplaceModel(m); err != nil {
				return true, fmt.Errorf("mcp: sync model from IDE: %w", err)
			}
		}
		if len(rawHW) > 0 && string(rawHW) != "null" {
			if hwReplacer, ok := b.base.(hardwareReplacer); ok {
				if err := hwReplacer.ReplaceHardwareJSON(rawHW); err != nil {
					return true, fmt.Errorf("mcp: sync hardware from IDE: %w", err)
				}
			}
		}
		b.mu.Lock()
		b.lastSyncedRev = rev
		b.mu.Unlock()
	}
	return true, nil
}

func (b *IDEAttachedBackend) pushToIDE(ctx context.Context, m *model.AircraftModel, hardwarePayload any, rationale string) error {
	b.mu.Lock()
	if b.syncProbed && !b.syncSupported {
		b.mu.Unlock()
		return nil
	}
	b.mu.Unlock()

	if err := SyncIDEModel(ctx, b.socketPath, m, hardwarePayload, rationale); err != nil {
		if isRPCMethodNotFound(err) {
			b.mu.Lock()
			b.syncProbed = true
			b.syncSupported = false
			b.mu.Unlock()
			return nil
		}
		return err
	}

	b.mu.Lock()
	b.syncProbed = true
	b.syncSupported = true
	if m != nil {
		b.lastSyncedRev = m.Revision
	}
	b.mu.Unlock()
	return nil
}

func (b *IDEAttachedBackend) proposeDiffRPC(ctx context.Context, baseRev, proposedRev model.RevisionID, label, rationale string, diff model.DiffSummary) (string, string, error) {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "unix", b.socketPath)
	if err != nil {
		return "", "", &DomainError{
			Code:    ErrBackendUnavailable,
			Message: fmt.Sprintf("failed to reach Aperture IDE socket %s: %v", b.socketPath, err),
		}
	}
	defer conn.Close()
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}

	b.mu.Lock()
	b.reqSeq++
	id := b.reqSeq
	b.mu.Unlock()

	req := map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"method":  "ide.propose_diff",
		"params": map[string]any{
			"base_rev":     baseRev,
			"proposed_rev": proposedRev,
			"label":        label,
			"rationale":    rationale,
			"diff":         diff,
		},
	}
	raw, err := json.Marshal(req)
	if err != nil {
		return "", "", err
	}
	raw = append(raw, '\n')
	if _, err := conn.Write(raw); err != nil {
		return "", "", err
	}

	line, err := bufio.NewReader(conn).ReadBytes('\n')
	if err != nil {
		return "", "", err
	}
	var resp struct {
		Result struct {
			Decision string `json:"decision"`
			Feedback string `json:"feedback"`
		} `json:"result"`
		Error *RPCError `json:"error"`
	}
	if err := json.Unmarshal(line, &resp); err != nil {
		return "", "", err
	}
	if resp.Error != nil {
		return "", "", resp.Error
	}
	return resp.Result.Decision, resp.Result.Feedback, nil
}
