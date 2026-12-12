package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Aperture/pkg/storage"
)

func TestChaosB1_ConcurrentCommitAndComputeNoRace(t *testing.T) {
	srv, err := New(Config{
		SeedRefs: true,
		Users:    []UserSeed{{Username: "lead", Password: "secret-password", Role: RoleLead}},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	defer srv.Close()

	client := NewClient(ts.URL)
	if _, err := client.Login(context.Background(), "lead", "secret-password"); err != nil {
		t.Fatalf("Login: %v", err)
	}

	m, err := refdata.Ref1C172()
	if err != nil {
		t.Fatal(err)
	}

	commits, parentID, err := client.ListCommits(context.Background(), "c172", "main", 5)
	if err != nil || parentID == "" {
		t.Fatalf("ListCommits: %v (len=%d, head=%q)", err, len(commits), parentID)
	}

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 6; i++ {
			cp, _ := m.Clone()
			cp.Meta.Description = "race-check-" + string(rune('a'+i))
			_ = cp.Finalize()
			resp, err := client.PushCommit(context.Background(), "c172", CreateCommitRequest{
				Branch:   "main",
				ParentID: parentID,
				Message:  "concurrent commit",
				Snapshot: cp,
			})
			if err == nil && resp != nil {
				parentID = resp.Commit.CommitID
			}
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 6; i++ {
			_, _ = client.ComputeAero(context.Background(), "c172", map[string]any{"mach": 0.18})
		}
	}()
	wg.Wait()
}

func TestChaosM7M8_VaultRollbackNoOrphansAndBodyLimit(t *testing.T) {
	// M8: maxVaultBodyBytes must accommodate base64-encoded 64 MiB VaultMaxFileSize (~85.4 MiB).
	base64Max := ((storage.VaultMaxFileSize + 2) / 3) * 4
	if maxVaultBodyBytes < base64Max {
		t.Fatalf("maxVaultBodyBytes (%d) < base64(VaultMaxFileSize) (%d)", maxVaultBodyBytes, base64Max)
	}

	dataDir := t.TempDir()
	srv, err := New(Config{
		DataDir: dataDir,
		Users:   []UserSeed{{Username: "owner", Password: "secret-password", Role: RoleLead}},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	defer srv.Close()

	client := NewClient(ts.URL)
	if _, err := client.Login(context.Background(), "owner", "secret-password"); err != nil {
		t.Fatalf("Login: %v", err)
	}

	m, _ := refdata.Ref1C172()
	bundle := &storage.ProjectBundle{
		Manifest: storage.ProjectManifest{Name: "vault-chaos", ActiveRev: m.Revision},
		Aircraft: m,
	}
	created, err := client.CreateEncryptedVault(context.Background(), bundle, "passphrase-one")
	if err != nil {
		t.Fatalf("CreateEncryptedVault: %v", err)
	}

	// Make vaultsDir read-only (0500) while <id>.commits stays writable, then attempt PUT.
	vaultsDir := filepath.Join(dataDir, "vaults")
	if err := os.Chmod(vaultsDir, 0o500); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(vaultsDir, 0o700) }()

	if _, err := client.UpdateEncryptedVault(context.Background(), created.VaultID, created.Revision, bundle, "passphrase-two"); err == nil {
		t.Fatal("expected UpdateEncryptedVault to fail when vaultsDir is read-only")
	}

	// Verify NO orphan commit file was left behind in <id>.commits.
	entries, err := os.ReadDir(filepath.Join(vaultsDir, created.VaultID+".commits"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("expected exactly 1 commit file after rollback (no orphan), got %d", len(entries))
	}

	// Restore permissions and verify orphan .vault without .meta.json is ignored on reload.
	_ = os.Chmod(vaultsDir, 0o700)
	validVaultBytes, err := os.ReadFile(filepath.Join(vaultsDir, created.VaultID+".vault"))
	if err != nil {
		t.Fatal(err)
	}
	orphanID := "vlt_0123456789abcdef0123456789abcdef"
	if err := os.WriteFile(filepath.Join(vaultsDir, orphanID+".vault"), validVaultBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	srv2, err := New(Config{
		DataDir: dataDir,
		Users:   []UserSeed{{Username: "owner", Password: "secret-password", Role: RoleLead}},
	})
	if err != nil {
		t.Fatalf("reload server: %v", err)
	}
	defer srv2.Close()
	if _, exists := srv2.vaults[orphanID]; exists {
		t.Fatalf("orphan vault %s without .meta.json should not be loaded", orphanID)
	}
}

func TestChaosM9_Merge3WayAndApplyResolutionsFixes(t *testing.T) {
	// 1. Multi-index delete must remove [0] and [1], leaving ["C","D"].
	doc := []byte(`{"arr":["A","B","C","D"]}`)
	out, err := ApplyResolutions(doc, map[string]json.RawMessage{
		"arr[0]": nil,
		"arr[1]": nil,
	})
	if err != nil {
		t.Fatalf("ApplyResolutions multi-index delete: %v", err)
	}
	if string(out) != `{"arr":["C","D"]}` {
		t.Fatalf("multi-index delete got %s, want {\"arr\":[\"C\",\"D\"]}", string(out))
	}

	// 2. 64-bit integer precision preservation (> 2^53).
	base := []byte(`{"id":9007199254740992}`)
	ours := []byte(`{"id":9007199254740992}`)
	theirs := []byte(`{"id":9007199254740993}`)
	res, err := Merge3Way(base, ours, theirs)
	if err != nil {
		t.Fatalf("Merge3Way int64: %v", err)
	}
	if !bytes.Contains(res.Merged, []byte("9007199254740993")) {
		t.Fatalf("Merge3Way lost 64-bit int precision: %s", string(res.Merged))
	}

	// 3. Root path "" resolution works.
	rootOut, err := ApplyResolutions([]byte(`{"a":1}`), map[string]json.RawMessage{
		"": json.RawMessage(`{"b":2}`),
	})
	if err != nil || string(rootOut) != `{"b":2}` {
		t.Fatalf("root resolution failed: out=%s err=%v", string(rootOut), err)
	}

	// 4. Component ID containing ']' round-trips through Merge3Way -> ApplyResolutions.
	bArr := []byte(`{"w":[{"id":"wing[1]","x":1}]}`)
	oArr := []byte(`{"w":[{"id":"wing[1]","x":2}]}`)
	tArr := []byte(`{"w":[{"id":"wing[1]","x":3}]}`)
	mRes, err := Merge3Way(bArr, oArr, tArr)
	if err != nil || len(mRes.Conflicts) != 1 {
		t.Fatalf("expected 1 conflict for wing[1], got %+v err=%v", mRes, err)
	}
	resolved, err := ApplyResolutions(mRes.Merged, map[string]json.RawMessage{
		mRes.Conflicts[0].Path: mRes.Conflicts[0].TheirsValue,
	})
	if err != nil || !bytes.Contains(resolved, []byte(`"x":3`)) {
		t.Fatalf("ApplyResolutions failed on escaped ] ID path %q: out=%s err=%v",
			mRes.Conflicts[0].Path, string(resolved), err)
	}

	// 5. Trailing garbage rejected.
	if _, err := Merge3Way([]byte(`{"a":1} GARBAGE`), []byte(`{"a":2}`), []byte(`{"a":1}`)); err == nil {
		t.Fatal("expected error for trailing JSON garbage in Merge3Way")
	}

	// Sanity check unused import guard.
	_ = http.StatusOK
}
