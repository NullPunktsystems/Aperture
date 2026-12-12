package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/storage"
)

func newTestVaultServer(t *testing.T, dataDir string) (*Server, *Client, *Client) {
	t.Helper()
	srv, err := New(Config{
		ListenAddr: "127.0.0.1:0",
		DataDir:    dataDir,
		Users: []UserSeed{
			{Username: "eng", Password: "eng-password", Role: RoleEngineer},
			{Username: "view", Password: "view-password", Role: RoleViewer},
		},
		SeedRefs:   false,
		Integrated: false,
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	if err := srv.Start(context.Background()); err != nil {
		t.Fatalf("server.Start: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })

	eng := NewClient(srv.URL())
	t.Cleanup(eng.Close)
	if _, err := eng.Login(t.Context(), "eng", "eng-password"); err != nil {
		t.Fatalf("engineer login: %v", err)
	}

	viewer := NewClient(srv.URL())
	t.Cleanup(viewer.Close)
	if _, err := viewer.Login(t.Context(), "view", "view-password"); err != nil {
		t.Fatalf("viewer login: %v", err)
	}

	return srv, eng, viewer
}

func makeSecretBundle(t *testing.T, projName, aircraftName, compName string) *storage.ProjectBundle {
	t.Helper()
	ac, err := buildTemplateModel("f16", aircraftName, "classified test vehicle")
	if err != nil {
		t.Fatalf("buildTemplateModel: %v", err)
	}
	if len(ac.Geometry.Wings) > 0 {
		ac.Geometry.Wings[0].Name = compName
	}
	if err := ac.Finalize(); err != nil {
		t.Fatalf("aircraft.Finalize: %v", err)
	}
	return &storage.ProjectBundle{
		Schema: storage.SchemaProjectBundle,
		Manifest: storage.ProjectManifest{
			Schema:       model.SchemaProject,
			Name:         projName,
			AircraftFile: "aircraft.json",
		},
		Aircraft: ac,
		Settings: map[string]string{
			"codename": projName,
		},
	}
}

func TestBlindVaultCRUDAndOCC(t *testing.T) {
	ctx := t.Context()
	dataDir := t.TempDir()
	_, eng, _ := newTestVaultServer(t, dataDir)

	// Empty list must return non-nil slice and valid JSON [].
	initial, err := eng.ListEncryptedVaults(ctx)
	if err != nil {
		t.Fatalf("ListEncryptedVaults (empty): %v", err)
	}
	if initial == nil || len(initial) != 0 {
		t.Fatalf("expected empty non-nil slice, got %#v", initial)
	}

	bundleV1 := makeSecretBundle(t, "Obsidian-One", "XF-99-Obsidian", "Wing-Alpha-1")
	sum1, err := eng.CreateEncryptedVault(ctx, bundleV1, "vault-pass-1")
	if err != nil {
		t.Fatalf("CreateEncryptedVault #1: %v", err)
	}
	if !isValidVaultID(sum1.VaultID) {
		t.Fatalf("invalid vault_id %q", sum1.VaultID)
	}
	if sum1.Revision != 1 {
		t.Fatalf("expected revision 1, got %d", sum1.Revision)
	}
	if sum1.BucketSize < storage.VaultMinBucketSize {
		t.Fatalf("unexpected bucket size %d", sum1.BucketSize)
	}
	if sum1.BlobBytes != storage.VaultHeaderSize+int(sum1.BucketSize)+storage.VaultGCMTagSize {
		t.Fatalf("unexpected blob_bytes %d for bucket %d", sum1.BlobBytes, sum1.BucketSize)
	}

	time.Sleep(5 * time.Millisecond)
	bundleOther := makeSecretBundle(t, "Obsidian-Two", "XF-100-Other", "Wing-Beta-2")
	sum2, err := eng.CreateEncryptedVault(ctx, bundleOther, "vault-pass-2")
	if err != nil {
		t.Fatalf("CreateEncryptedVault #2: %v", err)
	}

	// List must be sorted by UpdatedAt descending.
	list, err := eng.ListEncryptedVaults(ctx)
	if err != nil {
		t.Fatalf("ListEncryptedVaults: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("expected 2 vaults, got %d", len(list))
	}
	if list[0].VaultID != sum2.VaultID || list[1].VaultID != sum1.VaultID {
		t.Fatalf("expected descending UpdatedAt order [%s, %s], got [%s, %s]",
			sum2.VaultID, sum1.VaultID, list[0].VaultID, list[1].VaultID)
	}

	// Load and verify round-trip.
	loaded1, rev1, err := eng.LoadEncryptedVault(ctx, sum1.VaultID, "vault-pass-1")
	if err != nil {
		t.Fatalf("LoadEncryptedVault: %v", err)
	}
	if rev1 != 1 {
		t.Fatalf("expected revision 1, got %d", rev1)
	}
	if loaded1.Manifest.Name != "Obsidian-One" || loaded1.Aircraft.Meta.Name != "XF-99-Obsidian" {
		t.Fatalf("loaded bundle mismatch: manifest=%q aircraft=%q", loaded1.Manifest.Name, loaded1.Aircraft.Meta.Name)
	}

	// Update with matching OCC revision -> revision 2.
	bundleV2 := makeSecretBundle(t, "Obsidian-One-Rev2", "XF-99-Obsidian-Mk2", "Wing-Alpha-2")
	updated, err := eng.UpdateEncryptedVault(ctx, sum1.VaultID, 1, bundleV2, "vault-pass-1")
	if err != nil {
		t.Fatalf("UpdateEncryptedVault: %v", err)
	}
	if updated.Revision != 2 {
		t.Fatalf("expected revision 2, got %d", updated.Revision)
	}

	// Stale OCC revision must return HTTP 409 Conflict.
	_, err = eng.UpdateEncryptedVault(ctx, sum1.VaultID, 1, bundleV2, "vault-pass-1")
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Status != http.StatusConflict {
		t.Fatalf("expected 409 APIError on stale OCC revision, got %v", err)
	}

	loaded2, rev2, err := eng.LoadEncryptedVault(ctx, sum1.VaultID, "vault-pass-1")
	if err != nil {
		t.Fatalf("LoadEncryptedVault rev 2: %v", err)
	}
	if rev2 != 2 || loaded2.Aircraft.Meta.Name != "XF-99-Obsidian-Mk2" {
		t.Fatalf("unexpected rev 2 load: rev=%d name=%q", rev2, loaded2.Aircraft.Meta.Name)
	}

	// Delete removes from memory and disk.
	if err := eng.DeleteEncryptedVault(ctx, sum1.VaultID); err != nil {
		t.Fatalf("DeleteEncryptedVault: %v", err)
	}
	if _, _, err := eng.LoadEncryptedVault(ctx, sum1.VaultID, "vault-pass-1"); !errors.As(err, &apiErr) || apiErr.Status != http.StatusNotFound {
		t.Fatalf("expected 404 after delete, got %v", err)
	}
	for _, suffix := range []string{".vault", ".meta.json"} {
		p := filepath.Join(dataDir, "vaults", sum1.VaultID+suffix)
		if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("expected %s to be deleted, stat err=%v", p, err)
		}
	}
}

func TestBlindVaultRBACViewerRejected(t *testing.T) {
	ctx := t.Context()
	_, eng, viewer := newTestVaultServer(t, t.TempDir())
	bundle := makeSecretBundle(t, "RBAC-Proj", "RBAC-Craft", "RBAC-Wing")

	// Viewer cannot create.
	_, err := viewer.CreateEncryptedVault(ctx, bundle, "pass-rbac")
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Status != http.StatusForbidden {
		t.Fatalf("expected 403 for viewer create, got %v", err)
	}

	// Engineer creates vault; viewer must not enumerate or read engineer's vault (owner isolation),
	// and cannot update or delete it (403 RBAC).
	created, err := eng.CreateEncryptedVault(ctx, bundle, "pass-rbac")
	if err != nil {
		t.Fatalf("engineer create: %v", err)
	}

	list, err := viewer.ListEncryptedVaults(ctx)
	if err != nil || len(list) != 0 {
		t.Fatalf("expected viewer to see 0 vaults owned by engineer, got len=%d err=%v", len(list), err)
	}
	if _, _, err := viewer.LoadEncryptedVault(ctx, created.VaultID, "pass-rbac"); !errors.As(err, &apiErr) || apiErr.Status != http.StatusNotFound {
		t.Fatalf("expected 404 for viewer load of engineer's vault, got %v", err)
	}

	_, err = viewer.UpdateEncryptedVault(ctx, created.VaultID, 1, bundle, "pass-rbac")
	if !errors.As(err, &apiErr) || apiErr.Status != http.StatusForbidden {
		t.Fatalf("expected 403 for viewer update, got %v", err)
	}

	err = viewer.DeleteEncryptedVault(ctx, created.VaultID)
	if !errors.As(err, &apiErr) || apiErr.Status != http.StatusForbidden {
		t.Fatalf("expected 403 for viewer delete, got %v", err)
	}
}

func TestBlindVaultPathTraversalAndInvalidIDs(t *testing.T) {
	srv, eng, _ := newTestVaultServer(t, t.TempDir())
	httpClient := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	tests := []struct {
		name   string
		method string
		path   string
		body   []byte
	}{
		{name: "get dotdot escaped", method: http.MethodGet, path: "/api/v1/vaults/..%2F..%2Fetc%2Fpasswd"},
		{name: "get dotdot raw", method: http.MethodGet, path: "/api/v1/vaults/../../etc/passwd"},
		{name: "get short id", method: http.MethodGet, path: "/api/v1/vaults/vlt_1234"},
		{name: "get uppercase hex", method: http.MethodGet, path: "/api/v1/vaults/vlt_0123456789ABCDEF0123456789ABCDEF"},
		{name: "get non-hex char", method: http.MethodGet, path: "/api/v1/vaults/vlt_0123456789abcdef0123456789abcdeg"},
		{name: "put traversal", method: http.MethodPut, path: "/api/v1/vaults/..%2Fevil", body: []byte(`{"expected_revision":1,"ciphertext":"YWJj"}`)},
		{name: "delete bad prefix", method: http.MethodDelete, path: "/api/v1/vaults/proj_0123456789abcdef0123456789abcdef"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req, err := http.NewRequestWithContext(t.Context(), tt.method, srv.URL()+tt.path, bytes.NewReader(tt.body))
			if err != nil {
				t.Fatalf("NewRequest: %v", err)
			}
			req.Header.Set("Authorization", "Bearer "+eng.Token())
			if len(tt.body) > 0 {
				req.Header.Set("Content-Type", "application/json")
			}
			resp, err := httpClient.Do(req)
			if err != nil {
				t.Fatalf("http Do: %v", err)
			}
			defer resp.Body.Close()

			if resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusCreated || resp.StatusCode == http.StatusNoContent || resp.StatusCode >= 500 {
				t.Fatalf("unexpected status %d for %s %s", resp.StatusCode, tt.method, tt.path)
			}
		})
	}
}

func TestBlindVaultRejectsPlaintextAndCorruptBlobs(t *testing.T) {
	srv, eng, _ := newTestVaultServer(t, t.TempDir())
	bundle := makeSecretBundle(t, "Plaintext-Test", "Plaintext-Craft", "Plaintext-Wing")
	valid, err := eng.CreateEncryptedVault(t.Context(), bundle, "good-pass")
	if err != nil {
		t.Fatalf("CreateEncryptedVault: %v", err)
	}

	badPayloads := []struct {
		name string
		blob []byte
	}{
		{name: "plaintext json", blob: []byte(`{"aircraft":"unencrypted secret"}`)},
		{name: "empty blob", blob: []byte{}},
		{name: "truncated magic", blob: []byte(storage.VaultMagic + "short")},
	}

	for _, tt := range badPayloads {
		t.Run("create/"+tt.name, func(t *testing.T) {
			raw, _ := json.Marshal(CreateBlindVaultRequest{Ciphertext: tt.blob})
			req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL()+"/api/v1/vaults", bytes.NewReader(raw))
			req.Header.Set("Authorization", "Bearer "+eng.Token())
			req.Header.Set("Content-Type", "application/json")
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatalf("POST: %v", err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusBadRequest {
				t.Fatalf("expected 400 Bad Request, got %d", resp.StatusCode)
			}
		})

		t.Run("update/"+tt.name, func(t *testing.T) {
			raw, _ := json.Marshal(UpdateBlindVaultRequest{ExpectedRevision: 1, Ciphertext: tt.blob})
			req, _ := http.NewRequestWithContext(t.Context(), http.MethodPut, srv.URL()+"/api/v1/vaults/"+valid.VaultID, bytes.NewReader(raw))
			req.Header.Set("Authorization", "Bearer "+eng.Token())
			req.Header.Set("Content-Type", "application/json")
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatalf("PUT: %v", err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusBadRequest {
				t.Fatalf("expected 400 Bad Request, got %d", resp.StatusCode)
			}
		})
	}
}

func TestBlindVaultPersistenceAndPermissions(t *testing.T) {
	ctx := t.Context()
	dataDir := t.TempDir()

	srv1, err := New(Config{
		ListenAddr: "127.0.0.1:0",
		DataDir:    dataDir,
		Users:      []UserSeed{{Username: "eng", Password: "pw", Role: RoleEngineer}},
	})
	if err != nil {
		t.Fatalf("srv1 New: %v", err)
	}
	if err := srv1.Start(context.Background()); err != nil {
		t.Fatalf("srv1 Start: %v", err)
	}
	c1 := NewClient(srv1.URL())
	if _, err := c1.Login(ctx, "eng", "pw"); err != nil {
		t.Fatalf("c1 Login: %v", err)
	}

	b1 := makeSecretBundle(t, "Persist-Proj", "Persist-Craft-V1", "Persist-Wing")
	created, err := c1.CreateEncryptedVault(ctx, b1, "persist-secret-pass")
	if err != nil {
		t.Fatalf("CreateEncryptedVault: %v", err)
	}
	b2 := makeSecretBundle(t, "Persist-Proj", "Persist-Craft-V2", "Persist-Wing-Rev2")
	if _, err := c1.UpdateEncryptedVault(ctx, created.VaultID, 1, b2, "persist-secret-pass"); err != nil {
		t.Fatalf("UpdateEncryptedVault: %v", err)
	}

	// Verify 0600 permissions on both .vault and .meta.json.
	for _, suffix := range []string{".vault", ".meta.json"} {
		p := filepath.Join(dataDir, "vaults", created.VaultID+suffix)
		fi, err := os.Stat(p)
		if err != nil {
			t.Fatalf("stat %s: %v", p, err)
		}
		if fi.Mode().Perm() != 0o600 {
			t.Fatalf("expected 0600 perms on %s, got %04o", p, fi.Mode().Perm())
		}
	}

	c1.Close()
	_ = srv1.Close()

	// Restart a fresh server on the same DataDir.
	srv2, err := New(Config{
		ListenAddr: "127.0.0.1:0",
		DataDir:    dataDir,
		Users:      []UserSeed{{Username: "eng", Password: "pw", Role: RoleEngineer}},
	})
	if err != nil {
		t.Fatalf("srv2 New: %v", err)
	}
	if err := srv2.Start(context.Background()); err != nil {
		t.Fatalf("srv2 Start: %v", err)
	}
	defer func() { _ = srv2.Close() }()

	c2 := NewClient(srv2.URL())
	defer c2.Close()
	if _, err := c2.Login(ctx, "eng", "pw"); err != nil {
		t.Fatalf("c2 Login: %v", err)
	}

	loaded, rev, err := c2.LoadEncryptedVault(ctx, created.VaultID, "persist-secret-pass")
	if err != nil {
		t.Fatalf("LoadEncryptedVault after restart: %v", err)
	}
	if rev != 2 {
		t.Fatalf("expected persisted revision 2, got %d", rev)
	}
	if loaded.Aircraft.Meta.Name != "Persist-Craft-V2" {
		t.Fatalf("expected Persist-Craft-V2, got %q", loaded.Aircraft.Meta.Name)
	}
}

func TestBlindVaultZeroKnowledgeAndWrongPassword(t *testing.T) {
	ctx := t.Context()
	dataDir := t.TempDir()
	srv, eng, _ := newTestVaultServer(t, dataDir)

	const (
		secretProject   = "TOPSECRET-PROJECT-OBSIDIAN-771"
		secretAircraft  = "TOPSECRET-AIRCRAFT-NIGHTHAWK-992"
		secretComponent = "TOPSECRET-WING-STEALTH-883"
		secretPassword  = "UltraSecretVaultPassphrase!445"
	)
	forbidden := []string{secretProject, secretAircraft, secretComponent, secretPassword}

	bundle := makeSecretBundle(t, secretProject, secretAircraft, secretComponent)
	sum, err := eng.CreateEncryptedVault(ctx, bundle, secretPassword)
	if err != nil {
		t.Fatalf("CreateEncryptedVault: %v", err)
	}

	// 1. Inspect every file in DataDir for any plaintext leak.
	var fileCount int
	err = filepath.WalkDir(dataDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		fileCount++
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, needle := range forbidden {
			if bytes.Contains(raw, []byte(needle)) || strings.Contains(strings.ToLower(string(raw)), strings.ToLower(needle)) {
				t.Errorf("zero-knowledge violation: file %s contains %q", path, needle)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("WalkDir: %v", err)
	}
	if fileCount < 2 {
		t.Fatalf("expected at least 2 persisted vault files, found %d", fileCount)
	}

	// 2. Inspect every in-memory vault record for any plaintext leak.
	srv.vaultsMu.RLock()
	for id, rec := range srv.vaults {
		metaJSON, _ := json.Marshal(rec.summary())
		for _, needle := range forbidden {
			if strings.Contains(id, needle) ||
				bytes.Contains(metaJSON, []byte(needle)) ||
				bytes.Contains(rec.Ciphertext, []byte(needle)) {
				t.Errorf("zero-knowledge violation: in-memory record %s contains %q", id, needle)
			}
		}
	}
	srv.vaultsMu.RUnlock()

	// 3. Wrong password must return storage.ErrVaultAuthFailed.
	_, _, err = eng.LoadEncryptedVault(ctx, sum.VaultID, "wrong-password-123")
	if !errors.Is(err, storage.ErrVaultAuthFailed) {
		t.Fatalf("expected storage.ErrVaultAuthFailed on wrong password, got %v", err)
	}
}

func TestBlindVaultWithSecretBufRoundTrip(t *testing.T) {
	ctx := t.Context()
	_, eng, _ := newTestVaultServer(t, t.TempDir())

	secret, err := storage.NewSecretBufFromString("guarded-secret-buf-pass-99")
	if err != nil {
		t.Fatalf("NewSecretBufFromString: %v", err)
	}
	defer secret.Destroy()

	wrongSecret, err := storage.NewSecretBufFromString("wrong-guarded-secret-buf")
	if err != nil {
		t.Fatalf("NewSecretBufFromString (wrong): %v", err)
	}
	defer wrongSecret.Destroy()

	b1 := makeSecretBundle(t, "Memguard-Proj", "Memguard-Craft-V1", "Memguard-Wing-1")
	sum, err := eng.CreateEncryptedVaultWithSecret(ctx, b1, secret)
	if err != nil {
		t.Fatalf("CreateEncryptedVaultWithSecret: %v", err)
	}

	got1, rev1, err := eng.LoadEncryptedVaultWithSecret(ctx, sum.VaultID, secret)
	if err != nil {
		t.Fatalf("LoadEncryptedVaultWithSecret: %v", err)
	}
	if rev1 != 1 || got1.Aircraft.Meta.Name != "Memguard-Craft-V1" {
		t.Fatalf("unexpected load #1: rev=%d name=%q", rev1, got1.Aircraft.Meta.Name)
	}

	b2 := makeSecretBundle(t, "Memguard-Proj", "Memguard-Craft-V2", "Memguard-Wing-2")
	sum2, err := eng.UpdateEncryptedVaultWithSecret(ctx, sum.VaultID, 1, b2, secret)
	if err != nil {
		t.Fatalf("UpdateEncryptedVaultWithSecret: %v", err)
	}
	if sum2.Revision != 2 {
		t.Fatalf("expected revision 2, got %d", sum2.Revision)
	}

	got2, rev2, err := eng.LoadEncryptedVaultWithSecret(ctx, sum.VaultID, secret)
	if err != nil {
		t.Fatalf("LoadEncryptedVaultWithSecret #2: %v", err)
	}
	if rev2 != 2 || got2.Aircraft.Meta.Name != "Memguard-Craft-V2" {
		t.Fatalf("unexpected load #2: rev=%d name=%q", rev2, got2.Aircraft.Meta.Name)
	}

	if _, _, err := eng.LoadEncryptedVaultWithSecret(ctx, sum.VaultID, wrongSecret); !errors.Is(err, storage.ErrVaultAuthFailed) {
		t.Fatalf("expected ErrVaultAuthFailed with wrong SecretBuf, got %v", err)
	}
}

func TestBlindVaultOwnerIsolationCVESwarm2026004(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()

	startSrv := func() (*Server, *Client, *Client) {
		srv, err := New(Config{
			ListenAddr: "127.0.0.1:0",
			DataDir:    dataDir,
			Users: []UserSeed{
				{Username: "alice", Password: "alice-password", Role: RoleEngineer},
				{Username: "charlie", Password: "charlie-password", Role: RoleEngineer},
			},
		})
		if err != nil {
			t.Fatalf("server.New: %v", err)
		}
		if err := srv.Start(ctx); err != nil {
			t.Fatalf("srv.Start: %v", err)
		}
		alice := NewClient(srv.URL())
		if _, err := alice.Login(ctx, "alice", "alice-password"); err != nil {
			t.Fatalf("alice Login: %v", err)
		}
		charlie := NewClient(srv.URL())
		if _, err := charlie.Login(ctx, "charlie", "charlie-password"); err != nil {
			t.Fatalf("charlie Login: %v", err)
		}
		return srv, alice, charlie
	}

	srv1, alice1, charlie1 := startSrv()
	bundle := makeSecretBundle(t, "Alice-Secret", "Alice-Jet", "Alice-Wing")
	sum, err := alice1.CreateEncryptedVault(ctx, bundle, "AlicePass!2026")
	if err != nil {
		t.Fatalf("alice CreateEncryptedVault: %v", err)
	}

	// Charlie must NOT see Alice's vault in list, nor read, overwrite, or delete it.
	if list, err := charlie1.ListEncryptedVaults(ctx); err != nil || len(list) != 0 {
		t.Fatalf("expected charlie to see 0 vaults, got len=%d err=%v", len(list), err)
	}
	if _, _, err := charlie1.LoadEncryptedVault(ctx, sum.VaultID, "AlicePass!2026"); err == nil {
		t.Fatal("expected charlie GET on alice's vault to fail")
	}
	if _, err := charlie1.UpdateEncryptedVault(ctx, sum.VaultID, 1, bundle, "AttackerPass!2026"); err == nil {
		t.Fatal("expected charlie PUT on alice's vault to fail")
	}
	if err := charlie1.DeleteEncryptedVault(ctx, sum.VaultID); err == nil {
		t.Fatal("expected charlie DELETE on alice's vault to fail")
	}
	alice1.Close()
	charlie1.Close()
	_ = srv1.Close()

	// Restart server from DataDir and verify OwnerID isolation persists across restarts.
	srv2, alice2, charlie2 := startSrv()
	defer srv2.Close()
	defer alice2.Close()
	defer charlie2.Close()

	if list, err := charlie2.ListEncryptedVaults(ctx); err != nil || len(list) != 0 {
		t.Fatalf("after restart: expected charlie to see 0 vaults, got len=%d err=%v", len(list), err)
	}
	if _, err := charlie2.UpdateEncryptedVault(ctx, sum.VaultID, 1, bundle, "AttackerPass!2026"); err == nil {
		t.Fatal("after restart: expected charlie PUT on alice's vault to fail")
	}
	loaded, rev, err := alice2.LoadEncryptedVault(ctx, sum.VaultID, "AlicePass!2026")
	if err != nil || rev != 1 || loaded.Aircraft.Meta.Name != "Alice-Jet" {
		t.Fatalf("after restart: alice load failed: rev=%d err=%v", rev, err)
	}
}

func TestBlindVaultQuotaLimitsCVESwarm2026005(t *testing.T) {
	ctx := context.Background()
	bundle := makeSecretBundle(t, "Quota-Proj", "Quota-Craft", "Quota-Wing")

	// 1. Per-user vault count cap -> 429 Too Many Requests.
	srvCount, err := New(Config{
		ListenAddr:       "127.0.0.1:0",
		MaxVaultsPerUser: 2,
		Users:            []UserSeed{{Username: "eng", Password: "eng-password", Role: RoleEngineer}},
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	if err := srvCount.Start(ctx); err != nil {
		t.Fatalf("srvCount.Start: %v", err)
	}
	defer srvCount.Close()

	eng := NewClient(srvCount.URL())
	defer eng.Close()
	if _, err := eng.Login(ctx, "eng", "eng-password"); err != nil {
		t.Fatalf("Login: %v", err)
	}
	blob, err := storage.SealProjectBundle(bundle, "QuotaPass!2026")
	if err != nil {
		t.Fatalf("SealProjectBundle: %v", err)
	}
	if _, err := eng.createBlindVault(ctx, blob); err != nil {
		t.Fatalf("vault #1 failed: %v", err)
	}
	if _, err := eng.createBlindVault(ctx, blob); err != nil {
		t.Fatalf("vault #2 failed: %v", err)
	}
	_, err = eng.createBlindVault(ctx, blob)
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Status != http.StatusTooManyRequests {
		t.Fatalf("expected 429 Too Many Requests on 3rd vault, got %v", err)
	}

	// 2. Global byte cap -> 507 Insufficient Storage.
	srvBytes, err := New(Config{
		ListenAddr:         "127.0.0.1:0",
		MaxTotalVaultBytes: int64(len(blob)) + 1024,
		Users:              []UserSeed{{Username: "eng", Password: "eng-password", Role: RoleEngineer}},
	})
	if err != nil {
		t.Fatalf("server.New(bytes): %v", err)
	}
	if err := srvBytes.Start(ctx); err != nil {
		t.Fatalf("srvBytes.Start: %v", err)
	}
	defer srvBytes.Close()

	eng2 := NewClient(srvBytes.URL())
	defer eng2.Close()
	if _, err := eng2.Login(ctx, "eng", "eng-password"); err != nil {
		t.Fatalf("Login(bytes): %v", err)
	}
	if _, err := eng2.createBlindVault(ctx, blob); err != nil {
		t.Fatalf("vault #1 (bytes) failed: %v", err)
	}
	_, err = eng2.createBlindVault(ctx, blob)
	if !errors.As(err, &apiErr) || apiErr.Status != http.StatusInsufficientStorage {
		t.Fatalf("expected 507 Insufficient Storage on byte quota breach, got %v", err)
	}
}
