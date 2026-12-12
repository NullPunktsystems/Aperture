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

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/storage"
)

func newTestVCSServer(t *testing.T, dataDir string, cfgMod func(*Config)) (*Server, *Client, *Client, *Client, *Client) {
	t.Helper()
	cfg := Config{
		ListenAddr: "127.0.0.1:0",
		DataDir:    dataDir,
		Users: []UserSeed{
			{Username: "alice", Password: "alice-password", Role: RoleEngineer},
			{Username: "bob", Password: "bob-password", Role: RoleEngineer},
			{Username: "charlie", Password: "charlie-password", Role: RoleEngineer},
			{Username: "viewer", Password: "viewer-password", Role: RoleViewer},
		},
		SeedRefs:   false,
		Integrated: false,
	}
	if cfgMod != nil {
		cfgMod(&cfg)
	}

	srv, err := New(cfg)
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	if err := srv.Start(context.Background()); err != nil {
		t.Fatalf("server.Start: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })

	login := func(user, pass string) *Client {
		c := NewClient(srv.URL())
		t.Cleanup(c.Close)
		if _, err := c.Login(t.Context(), user, pass); err != nil {
			t.Fatalf("login %s: %v", user, err)
		}
		return c
	}

	return srv, login("alice", "alice-password"), login("bob", "bob-password"), login("charlie", "charlie-password"), login("viewer", "viewer-password")
}

func cloneModel(t *testing.T, m *model.AircraftModel) *model.AircraftModel {
	t.Helper()
	cp, err := m.Clone()
	if err != nil {
		t.Fatalf("model.Clone: %v", err)
	}
	return cp
}

func decodeCommitModel(t *testing.T, c VCSCommit) *model.AircraftModel {
	t.Helper()
	var m model.AircraftModel
	if err := json.Unmarshal(c.SnapshotJSON, &m); err != nil {
		t.Fatalf("unmarshal commit snapshot: %v", err)
	}
	return &m
}

func TestVCSConcurrentDifferentComponentsAutoMerge(t *testing.T) {
	ctx := t.Context()
	_, alice, bob, _, _ := newTestVCSServer(t, "", nil)

	snap, err := alice.CreateProject(ctx, CreateProjectRequest{
		ID:       "vcs-comp-merge",
		Name:     "VCS Component Merge",
		Template: "f16",
	})
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}

	commits, rootID, err := alice.ListCommits(ctx, snap.ID, "main", 10)
	if err != nil || len(commits) != 1 {
		t.Fatalf("ListCommits initial: len=%d err=%v", len(commits), err)
	}

	// Worker A (alice) edits Wing sweep.
	aliceModel := cloneModel(t, snap.Model)
	aliceModel.Geometry.Wings[0].Sections[1].SweepRad = 0.72
	resA, err := alice.PushCommit(ctx, snap.ID, CreateCommitRequest{
		Branch:   "main",
		ParentID: rootID,
		Message:  "Alice increases main wing sweep",
		Snapshot: aliceModel,
	})
	if err != nil {
		t.Fatalf("alice PushCommit: %v", err)
	}
	if resA.AutoMerged {
		t.Fatalf("expected fast-forward commit, got auto_merged=true")
	}
	if len(resA.Commit.ParentIDs) != 1 || resA.Commit.ParentIDs[0] != rootID {
		t.Fatalf("unexpected alice parents: %v", resA.Commit.ParentIDs)
	}

	// Worker B (bob) concurrently edits Engine thrust and Vertical Tail from the same root commit.
	bobModel := cloneModel(t, snap.Model)
	bobModel.Propulsion[0].MaxThrustN = 98500.0
	if len(bobModel.Geometry.Wings) > 1 {
		bobModel.Geometry.Wings[len(bobModel.Geometry.Wings)-1].Sections[1].Chord = 1.65
	}
	resB, err := bob.PushCommit(ctx, snap.ID, CreateCommitRequest{
		Branch:   "main",
		ParentID: rootID,
		Message:  "Bob upgrades engine thrust and tail chord",
		Snapshot: bobModel,
	})
	if err != nil {
		t.Fatalf("bob PushCommit (expected clean auto-merge): %v", err)
	}
	if !resB.AutoMerged {
		t.Fatalf("expected auto_merged=true on concurrent non-overlapping edits")
	}
	if len(resB.Commit.ParentIDs) != 2 {
		t.Fatalf("expected 2-parent merge commit, got %v", resB.Commit.ParentIDs)
	}
	if resB.Commit.ParentIDs[0] != resA.Commit.CommitID || resB.Commit.ParentIDs[1] != resB.WorkerCommitID {
		t.Fatalf("unexpected merge parents: got %v, want [%s, %s]", resB.Commit.ParentIDs, resA.Commit.CommitID, resB.WorkerCommitID)
	}

	merged := decodeCommitModel(t, resB.Commit)
	if merged.Geometry.Wings[0].Sections[1].SweepRad != 0.72 {
		t.Fatalf("alice sweep lost in merge: got %v, want 0.72", merged.Geometry.Wings[0].Sections[1].SweepRad)
	}
	if merged.Propulsion[0].MaxThrustN != 98500.0 {
		t.Fatalf("bob thrust lost in merge: got %v, want 98500", merged.Propulsion[0].MaxThrustN)
	}
	if len(merged.Geometry.Wings) > 1 && merged.Geometry.Wings[len(merged.Geometry.Wings)-1].Sections[1].Chord != 1.65 {
		t.Fatalf("bob tail chord lost in merge: got %v, want 1.65", merged.Geometry.Wings[len(merged.Geometry.Wings)-1].Sections[1].Chord)
	}
}

func TestVCSConcurrentDifferentFieldsSameComponentAutoMerge(t *testing.T) {
	ctx := t.Context()
	_, alice, bob, _, _ := newTestVCSServer(t, "", nil)

	snap, err := alice.CreateProject(ctx, CreateProjectRequest{
		ID:       "vcs-field-merge",
		Name:     "VCS Field Merge",
		Template: "f16",
	})
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	_, rootID, err := alice.ListCommits(ctx, snap.ID, "main", 10)
	if err != nil {
		t.Fatalf("ListCommits: %v", err)
	}

	// Alice edits SweepRad on main wing section 1.
	aliceModel := cloneModel(t, snap.Model)
	aliceModel.Geometry.Wings[0].Sections[1].SweepRad = 0.68
	if _, err := alice.PushCommit(ctx, snap.ID, CreateCommitRequest{
		Branch:   "main",
		ParentID: rootID,
		Message:  "Alice adjusts sweep",
		Snapshot: aliceModel,
	}); err != nil {
		t.Fatalf("alice PushCommit: %v", err)
	}

	// Bob concurrently edits Dihedral on the exact same wing section 1.
	bobModel := cloneModel(t, snap.Model)
	bobModel.Geometry.Wings[0].Sections[1].Dihedral = 0.12
	resB, err := bob.PushCommit(ctx, snap.ID, CreateCommitRequest{
		Branch:   "main",
		ParentID: rootID,
		Message:  "Bob adjusts dihedral",
		Snapshot: bobModel,
	})
	if err != nil {
		t.Fatalf("bob PushCommit: %v", err)
	}
	if !resB.AutoMerged || len(resB.Commit.ParentIDs) != 2 {
		t.Fatalf("expected 2-parent auto-merge, got auto_merged=%v parents=%v", resB.AutoMerged, resB.Commit.ParentIDs)
	}

	merged := decodeCommitModel(t, resB.Commit)
	sec := merged.Geometry.Wings[0].Sections[1]
	if sec.SweepRad != 0.68 || sec.Dihedral != 0.12 {
		t.Fatalf("merged wing section mismatch: sweep=%v dihedral=%v, want 0.68 & 0.12", sec.SweepRad, sec.Dihedral)
	}
}

func TestVCSConflictAndExplicitResolution(t *testing.T) {
	ctx := t.Context()
	_, alice, bob, _, _ := newTestVCSServer(t, "", nil)

	snap, err := alice.CreateProject(ctx, CreateProjectRequest{
		ID:       "vcs-conflict",
		Name:     "VCS Conflict Test",
		Template: "f16",
	})
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	_, rootID, err := alice.ListCommits(ctx, snap.ID, "main", 10)
	if err != nil {
		t.Fatalf("ListCommits: %v", err)
	}

	origSweep := snap.Model.Geometry.Wings[0].Sections[1].SweepRad
	wingID := snap.Model.Geometry.Wings[0].ID

	// Alice pushes SweepRad = 0.62.
	aliceModel := cloneModel(t, snap.Model)
	aliceModel.Geometry.Wings[0].Sections[1].SweepRad = 0.62
	resA, err := alice.PushCommit(ctx, snap.ID, CreateCommitRequest{
		Branch:   "main",
		ParentID: rootID,
		Message:  "Alice sets sweep 0.62",
		Snapshot: aliceModel,
	})
	if err != nil {
		t.Fatalf("alice PushCommit: %v", err)
	}

	// Bob concurrently sets the exact same SweepRad = 0.85 -> 409 Conflict.
	bobModel := cloneModel(t, snap.Model)
	bobModel.Geometry.Wings[0].Sections[1].SweepRad = 0.85
	_, err = bob.PushCommit(ctx, snap.ID, CreateCommitRequest{
		Branch:   "main",
		ParentID: rootID,
		Message:  "Bob sets sweep 0.85",
		Snapshot: bobModel,
	})
	var mce *MergeConflictError
	if !errors.As(err, &mce) {
		t.Fatalf("expected *MergeConflictError on conflicting field, got %T: %v", err, err)
	}
	if mce.BaseCommitID != rootID || mce.TheirsCommitID != rootID || len(mce.OursSnapshot) == 0 {
		t.Fatalf("incomplete conflict metadata: base=%s theirs=%s oursSnapLen=%d",
			mce.BaseCommitID, mce.TheirsCommitID, len(mce.OursSnapshot))
	}

	wantPath := "geometry.wings[id=" + wingID + "].sections[1].sweep_rad"
	if len(mce.Conflicts) != 1 || mce.Conflicts[0].Path != wantPath {
		t.Fatalf("expected single conflict at %q, got %+v", wantPath, mce.Conflicts)
	}
	c := mce.Conflicts[0]
	var baseV, oursV, theirsV float64
	_ = json.Unmarshal(c.BaseValue, &baseV)
	_ = json.Unmarshal(c.OursValue, &oursV)
	_ = json.Unmarshal(c.TheirsValue, &theirsV)
	if baseV != origSweep || oursV != 0.62 || theirsV != 0.85 {
		t.Fatalf("unexpected conflict values: base=%v ours=%v theirs=%v", baseV, oursV, theirsV)
	}

	// Explicit resolution via POST /api/v1/projects/{id}/merge -> 2-parent merge commit with 0.75.
	resolved, err := bob.MergeBranch(ctx, snap.ID, MergeBranchRequest{
		SourceCommit:   rootID,
		TargetBranch:   "main",
		Message:        "Resolve sweep conflict at 0.75 rad",
		Strategy:       "manual",
		TheirsSnapshot: bobModel,
		Resolutions: map[string]json.RawMessage{
			wantPath: json.RawMessage(`0.75`),
		},
	})
	if err != nil {
		t.Fatalf("MergeBranch with resolution: %v", err)
	}
	if len(resolved.Commit.ParentIDs) != 2 || resolved.Commit.ParentIDs[0] != resA.Commit.CommitID {
		t.Fatalf("expected 2-parent merge commit off alice head, got %v", resolved.Commit.ParentIDs)
	}
	merged := decodeCommitModel(t, resolved.Commit)
	if merged.Geometry.Wings[0].Sections[1].SweepRad != 0.75 {
		t.Fatalf("resolved sweep mismatch: got %v, want 0.75", merged.Geometry.Wings[0].Sections[1].SweepRad)
	}
}

func TestVCSBranchingDiffLogRBACAndAuthorBinding(t *testing.T) {
	ctx := t.Context()
	_, alice, _, _, viewer := newTestVCSServer(t, "", func(cfg *Config) {
		cfg.MaxCommitsPerProject = 5
	})

	snap, err := alice.CreateProject(ctx, CreateProjectRequest{
		ID:       "vcs-branch-rbac",
		Name:     "VCS Branch RBAC",
		Template: "f16",
	})
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	_, rootID, err := alice.ListCommits(ctx, snap.ID, "main", 10)
	if err != nil {
		t.Fatalf("ListCommits: %v", err)
	}

	// Create feature branch feat/wing.
	br, err := alice.CreateBranch(ctx, snap.ID, CreateBranchRequest{
		Name:       "feat/wing",
		FromBranch: "main",
	})
	if err != nil {
		t.Fatalf("CreateBranch: %v", err)
	}
	if br.Name != "feat/wing" || br.HeadCommitID != rootID {
		t.Fatalf("unexpected branch info: %+v", br)
	}

	// Reject invalid branch names (path traversal, double slash, leading slash).
	for _, bad := range []string{"../escape", "feat//wing", "/leading", "bad space", strings.Repeat("a", 65)} {
		if _, err := alice.CreateBranch(ctx, snap.ID, CreateBranchRequest{Name: bad}); err == nil {
			t.Fatalf("expected bad branch name %q to be rejected", bad)
		}
	}

	// Commit via Command with spoofed Author -> server MUST bind Author to sess.User.ID ("usr_alice").
	resCmd, err := alice.PushCommit(ctx, snap.ID, CreateCommitRequest{
		Branch:   "feat/wing",
		ParentID: rootID,
		Message:  "Sweep via command",
		Command: &CommandEnvelope{
			Op:      "set_wing_sweep",
			Author:  "usr_spoofed_admin",
			Payload: json.RawMessage(`{"sweep_deg": 42}`),
		},
	})
	if err != nil {
		t.Fatalf("PushCommit with command: %v", err)
	}
	if resCmd.Commit.Author != "usr_alice" {
		t.Fatalf("author spoofing vulnerability: got %q, want %q", resCmd.Commit.Author, "usr_alice")
	}

	// Fetch single commit & diff between main and feat/wing.
	fetched, err := viewer.GetCommit(ctx, snap.ID, resCmd.Commit.CommitID)
	if err != nil || fetched.CommitID != resCmd.Commit.CommitID {
		t.Fatalf("viewer GetCommit failed: %v", err)
	}
	diff, err := viewer.DiffCommits(ctx, snap.ID, "main", "feat/wing")
	if err != nil {
		t.Fatalf("viewer DiffCommits failed: %v", err)
	}
	if len(diff.Changes) == 0 {
		t.Fatalf("expected non-empty diff between main and feat/wing")
	}

	// Viewer RBAC rejection (403 Forbidden) on all mutating VCS endpoints.
	var apiErr *APIError
	if _, err := viewer.CreateBranch(ctx, snap.ID, CreateBranchRequest{Name: "feat/viewer"}); !errors.As(err, &apiErr) || apiErr.Status != http.StatusForbidden {
		t.Fatalf("expected 403 for viewer CreateBranch, got %v", err)
	}
	if err := viewer.DeleteBranch(ctx, snap.ID, "feat/wing"); !errors.As(err, &apiErr) || apiErr.Status != http.StatusForbidden {
		t.Fatalf("expected 403 for viewer DeleteBranch, got %v", err)
	}
	if _, err := viewer.PushCommit(ctx, snap.ID, CreateCommitRequest{
		Branch:   "main",
		ParentID: rootID,
		Snapshot: snap.Model,
	}); !errors.As(err, &apiErr) || apiErr.Status != http.StatusForbidden {
		t.Fatalf("expected 403 for viewer PushCommit, got %v", err)
	}
	if _, err := viewer.MergeBranch(ctx, snap.ID, MergeBranchRequest{
		SourceBranch: "feat/wing",
		TargetBranch: "main",
	}); !errors.As(err, &apiErr) || apiErr.Status != http.StatusForbidden {
		t.Fatalf("expected 403 for viewer MergeBranch, got %v", err)
	}

	// Deleting "main" must be rejected.
	if err := alice.DeleteBranch(ctx, snap.ID, "main"); !errors.As(err, &apiErr) || apiErr.Status != http.StatusBadRequest {
		t.Fatalf("expected 400 when deleting main branch, got %v", err)
	}

	// Deleting feat/wing succeeds.
	if err := alice.DeleteBranch(ctx, snap.ID, "feat/wing"); err != nil {
		t.Fatalf("DeleteBranch feat/wing: %v", err)
	}
	branches, err := alice.ListBranches(ctx, snap.ID)
	if err != nil || len(branches) != 1 || branches[0].Name != "main" {
		t.Fatalf("expected only main branch remaining, got %+v (err=%v)", branches, err)
	}

	// Quota enforcement: MaxCommitsPerProject = 5 (currently 2 commits exist: root + feat/wing commit).
	curHead := rootID
	for i := range 3 {
		m := cloneModel(t, snap.Model)
		m.Meta.Description = "iter-" + string(rune('a'+i))
		r, err := alice.PushCommit(ctx, snap.ID, CreateCommitRequest{
			Branch:   "main",
			ParentID: curHead,
			Message:  "fill quota",
			Snapshot: m,
		})
		if err != nil {
			t.Fatalf("commit %d under quota failed: %v", i, err)
		}
		curHead = r.Commit.CommitID
	}
	mOver := cloneModel(t, snap.Model)
	mOver.Meta.Description = "over-quota"
	if _, err := alice.PushCommit(ctx, snap.ID, CreateCommitRequest{
		Branch:   "main",
		ParentID: curHead,
		Message:  "over quota",
		Snapshot: mOver,
	}); !errors.As(err, &apiErr) || apiErr.Status != http.StatusTooManyRequests {
		t.Fatalf("expected 429 on commit quota exceeded, got %v", err)
	}
}

func TestEncryptedVaultVCSAutoMergeZeroKnowledgeAndACL(t *testing.T) {
	ctx := t.Context()
	dataDir := t.TempDir()
	srv, alice, bob, charlie, viewer := newTestVCSServer(t, dataDir, nil)

	const (
		sharedPass     = "shared-aero-secret-2026"
		secretProjName = "TopSecret-VCS-Vehicle"
		secretWingName = "Classified-Wing-X9"
	)
	secretAlice, err := storage.NewSecretBuf([]byte(sharedPass))
	if err != nil {
		t.Fatalf("NewSecretBuf alice: %v", err)
	}
	t.Cleanup(secretAlice.Destroy)

	secretBob, err := storage.NewSecretBuf([]byte(sharedPass))
	if err != nil {
		t.Fatalf("NewSecretBuf bob: %v", err)
	}
	t.Cleanup(secretBob.Destroy)

	baseBundle := makeSecretBundle(t, secretProjName, "XF-99-Shadow", secretWingName)
	summary, err := alice.CreateEncryptedVaultWithSecret(ctx, baseBundle, secretAlice)
	if err != nil {
		t.Fatalf("CreateEncryptedVaultWithSecret: %v", err)
	}
	if !isValidCommitID(summary.HeadCommitID) {
		t.Fatalf("expected valid root head_commit_id, got %q", summary.HeadCommitID)
	}
	rootCommitID := summary.HeadCommitID

	// Owner authorizes bob as explicit collaborator.
	collabs, err := alice.SetVaultCollaborators(ctx, summary.VaultID, []string{"usr_bob"})
	if err != nil {
		t.Fatalf("SetVaultCollaborators: %v", err)
	}
	if len(collabs) != 1 || collabs[0] != "usr_bob" {
		t.Fatalf("unexpected collaborators: %v", collabs)
	}

	// Unauthorized charlie gets 404 on every vault & vault-VCS endpoint (zero IDOR / existence leak).
	var apiErr *APIError
	if _, _, err := charlie.LoadEncryptedVaultWithSecret(ctx, summary.VaultID, secretBob); !errors.As(err, &apiErr) || apiErr.Status != http.StatusNotFound {
		t.Fatalf("expected 404 for charlie LoadEncryptedVault, got %v", err)
	}
	if _, err := charlie.ListVaultBranches(ctx, summary.VaultID); !errors.As(err, &apiErr) || apiErr.Status != http.StatusNotFound {
		t.Fatalf("expected 404 for charlie ListVaultBranches, got %v", err)
	}
	if _, _, err := charlie.ListVaultCommits(ctx, summary.VaultID, "main", 10); !errors.As(err, &apiErr) || apiErr.Status != http.StatusNotFound {
		t.Fatalf("expected 404 for charlie ListVaultCommits, got %v", err)
	}
	if _, err := charlie.SetVaultCollaborators(ctx, summary.VaultID, []string{"usr_charlie"}); !errors.As(err, &apiErr) || apiErr.Status != http.StatusNotFound {
		t.Fatalf("expected 404 for charlie SetVaultCollaborators, got %v", err)
	}
	if _, err := charlie.PushEncryptedVaultWithAutoMerge(ctx, summary.VaultID, "main", rootCommitID, baseBundle, secretBob); !errors.As(err, &apiErr) || apiErr.Status != http.StatusNotFound {
		t.Fatalf("expected 404 for charlie PushEncryptedVaultWithAutoMerge, got %v", err)
	}

	// Collaborator bob cannot manage collaborators or delete the vault (403 Forbidden).
	if _, err := bob.SetVaultCollaborators(ctx, summary.VaultID, []string{}); !errors.As(err, &apiErr) || apiErr.Status != http.StatusForbidden {
		t.Fatalf("expected 403 for collaborator SetVaultCollaborators, got %v", err)
	}
	if err := bob.DeleteEncryptedVault(ctx, summary.VaultID); !errors.As(err, &apiErr) || apiErr.Status != http.StatusForbidden {
		t.Fatalf("expected 403 for collaborator DeleteEncryptedVault, got %v", err)
	}

	// Viewer cannot push commits (403 Forbidden).
	if _, err := viewer.PushEncryptedVaultWithAutoMerge(ctx, summary.VaultID, "main", rootCommitID, baseBundle, secretAlice); !errors.As(err, &apiErr) || apiErr.Status != http.StatusForbidden {
		t.Fatalf("expected 403 for viewer PushEncryptedVaultWithAutoMerge, got %v", err)
	}

	// Alice edits Wing sweep and pushes fast-forward.
	aliceBundle := makeSecretBundle(t, secretProjName, "XF-99-Shadow", secretWingName)
	aliceBundle.Aircraft.Geometry.Wings[0].Sections[1].SweepRad = 0.71
	if err := aliceBundle.Aircraft.Finalize(); err != nil {
		t.Fatalf("alice finalize: %v", err)
	}
	resAlice, err := alice.PushEncryptedVaultWithAutoMerge(ctx, summary.VaultID, "main", rootCommitID, aliceBundle, secretAlice)
	if err != nil {
		t.Fatalf("alice PushEncryptedVaultWithAutoMerge: %v", err)
	}
	if resAlice.AutoMerged || len(resAlice.Commit.ParentIDs) != 1 || resAlice.Commit.ParentIDs[0] != rootCommitID {
		t.Fatalf("expected fast-forward vault commit for alice, got %+v", resAlice)
	}

	// Bob concurrently (from rootCommitID) edits Engine thrust -> client-side decrypt, 3-way merge, fresh re-encrypt, 2-parent merge commit!
	bobBundle := makeSecretBundle(t, secretProjName, "XF-99-Shadow", secretWingName)
	bobBundle.Aircraft.Propulsion[0].MaxThrustN = 105000.0
	if err := bobBundle.Aircraft.Finalize(); err != nil {
		t.Fatalf("bob finalize: %v", err)
	}
	resBob, err := bob.PushEncryptedVaultWithAutoMerge(ctx, summary.VaultID, "main", rootCommitID, bobBundle, secretBob)
	if err != nil {
		t.Fatalf("bob PushEncryptedVaultWithAutoMerge: %v", err)
	}
	if !resBob.AutoMerged {
		t.Fatalf("expected AutoMerged=true for bob's concurrent encrypted vault push")
	}
	if len(resBob.Commit.ParentIDs) != 2 || resBob.Commit.ParentIDs[0] != resAlice.Commit.CommitID || resBob.Commit.ParentIDs[1] != rootCommitID {
		t.Fatalf("unexpected 2-parent vault merge commit parents: %v", resBob.Commit.ParentIDs)
	}

	// Load and decrypt latest vault head as alice: must contain BOTH alice's sweep and bob's thrust.
	mergedBundle, _, err := alice.LoadEncryptedVaultWithSecret(ctx, summary.VaultID, secretAlice)
	if err != nil {
		t.Fatalf("LoadEncryptedVaultWithSecret after auto-merge: %v", err)
	}
	if mergedBundle.Aircraft.Geometry.Wings[0].Sections[1].SweepRad != 0.71 {
		t.Fatalf("alice sweep lost in encrypted vault merge: got %v, want 0.71", mergedBundle.Aircraft.Geometry.Wings[0].Sections[1].SweepRad)
	}
	if mergedBundle.Aircraft.Propulsion[0].MaxThrustN != 105000.0 {
		t.Fatalf("bob thrust lost in encrypted vault merge: got %v, want 105000", mergedBundle.Aircraft.Propulsion[0].MaxThrustN)
	}

	// Verify fresh salt + nonce between alice's commit and the merged commit.
	srv.vaultsMu.RLock()
	rec := srv.vaults[summary.VaultID]
	hdrAlice, err := storage.ParseVaultHeader(rec.Commits[resAlice.Commit.CommitID].Ciphertext)
	if err != nil {
		srv.vaultsMu.RUnlock()
		t.Fatalf("ParseVaultHeader alice: %v", err)
	}
	hdrMerge, err := storage.ParseVaultHeader(rec.Commits[resBob.Commit.CommitID].Ciphertext)
	if err != nil {
		srv.vaultsMu.RUnlock()
		t.Fatalf("ParseVaultHeader merge: %v", err)
	}
	if hdrAlice.Salt == hdrMerge.Salt || hdrAlice.Nonce == hdrMerge.Nonce {
		srv.vaultsMu.RUnlock()
		t.Fatalf("re-encrypted merge commit reused salt or nonce")
	}

	// Verify ZERO plaintext in server RAM across all stored commits and metadata.
	forbidden := [][]byte{
		[]byte(sharedPass),
		[]byte(secretProjName),
		[]byte(secretWingName),
		[]byte("XF-99-Shadow"),
	}
	for cid, c := range rec.Commits {
		for _, tok := range forbidden {
			if bytes.Contains(c.Ciphertext, tok) {
				srv.vaultsMu.RUnlock()
				t.Fatalf("plaintext leak %q in vault RAM commit %s", string(tok), cid)
			}
		}
	}
	srv.vaultsMu.RUnlock()

	// Verify ZERO plaintext anywhere on disk under DataDir/vaults.
	vaultsRoot := filepath.Join(dataDir, "vaults")
	if err := filepath.WalkDir(vaultsRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() {
			return walkErr
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, tok := range forbidden {
			if bytes.Contains(raw, tok) {
				t.Errorf("plaintext leak %q on disk at %s", string(tok), path)
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("WalkDir vaults: %v", err)
	}

	// True field conflict on encrypted vault returns *MergeConflictError locally without leaking plaintext.
	conflictBundle := makeSecretBundle(t, secretProjName, "XF-99-Shadow", secretWingName)
	conflictBundle.Aircraft.Geometry.Wings[0].Sections[1].SweepRad = 0.91
	if err := conflictBundle.Aircraft.Finalize(); err != nil {
		t.Fatalf("conflict finalize: %v", err)
	}
	_, err = bob.PushEncryptedVaultWithAutoMerge(ctx, summary.VaultID, "main", rootCommitID, conflictBundle, secretBob)
	var mce *MergeConflictError
	if !errors.As(err, &mce) || len(mce.Conflicts) == 0 {
		t.Fatalf("expected *MergeConflictError on conflicting encrypted vault edit, got %T: %v", err, err)
	}

	// Verify vault branches & commits listing.
	vBranches, err := bob.ListVaultBranches(ctx, summary.VaultID)
	if err != nil || len(vBranches) != 1 || vBranches[0].HeadCommitID != resBob.Commit.CommitID {
		t.Fatalf("unexpected vault branches: %+v (err=%v)", vBranches, err)
	}
	vCommits, vHead, err := bob.ListVaultCommits(ctx, summary.VaultID, "main", 10)
	if err != nil || vHead != resBob.Commit.CommitID || len(vCommits) != 3 {
		t.Fatalf("unexpected vault commits: head=%s len=%d err=%v", vHead, len(vCommits), err)
	}

	// Verify persistence across server restart preserves collaborators and DAG.
	restarted, err := New(Config{
		ListenAddr: "127.0.0.1:0",
		DataDir:    dataDir,
		Users: []UserSeed{
			{Username: "alice", Password: "alice-password", Role: RoleEngineer},
			{Username: "bob", Password: "bob-password", Role: RoleEngineer},
		},
	})
	if err != nil {
		t.Fatalf("restarted server.New: %v", err)
	}
	if err := restarted.Start(context.Background()); err != nil {
		t.Fatalf("restarted server.Start: %v", err)
	}
	t.Cleanup(func() { _ = restarted.Close() })

	bob2 := NewClient(restarted.URL())
	t.Cleanup(bob2.Close)
	if _, err := bob2.Login(ctx, "bob", "bob-password"); err != nil {
		t.Fatalf("bob2 login: %v", err)
	}
	vCommits2, vHead2, err := bob2.ListVaultCommits(ctx, summary.VaultID, "main", 10)
	if err != nil || vHead2 != resBob.Commit.CommitID || len(vCommits2) != 3 {
		t.Fatalf("persisted vault DAG mismatch after restart: head=%s len=%d err=%v", vHead2, len(vCommits2), err)
	}
}
