package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"runtime"
	"testing"
	"time"
)

func TestIntegratedSingleplayerLifecycle(t *testing.T) {
	runtime.GC()
	time.Sleep(15 * time.Millisecond)
	baseGoroutines := runtime.NumGoroutine()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	bootStart := time.Now()
	srv, err := StartIntegrated(ctx)
	bootElapsed := time.Since(bootStart)
	if err != nil {
		t.Fatalf("StartIntegrated failed: %v", err)
	}
	t.Logf("StartIntegrated booted on %s in %v", srv.URL(), bootElapsed)
	if bootElapsed > 500*time.Millisecond {
		t.Errorf("StartIntegrated boot took %v, expected < 500ms", bootElapsed)
	}

	client := srv.NewIntegratedClient()
	defer client.Close()

	// 1. Health check
	health, err := client.Health(ctx)
	if err != nil {
		t.Fatalf("Health failed: %v", err)
	}
	if health.Mode != "integrated" {
		t.Errorf("expected mode=integrated, got %q", health.Mode)
	}
	if health.ProjectCount != 5 {
		t.Errorf("expected 5 seeded ref projects, got %d", health.ProjectCount)
	}

	// 2. Verify all 5 built-in reference aircraft are seeded
	projects, err := client.ListProjects(ctx)
	if err != nil {
		t.Fatalf("ListProjects failed: %v", err)
	}
	seen := make(map[string]bool)
	for _, p := range projects {
		seen[p.ID] = true
	}
	for _, want := range []string{"c172", "b747", "f16", "hale", "5thgen"} {
		if !seen[want] {
			t.Errorf("missing seeded reference project %q", want)
		}
	}

	// 3. Snapshot + Live Command + Undo + Redo
	snap0, err := client.GetSnapshot(ctx, "c172")
	if err != nil {
		t.Fatalf("GetSnapshot(c172) failed: %v", err)
	}
	if snap0.Revision == "" {
		t.Fatal("expected non-empty initial RevisionID")
	}

	sweepPayload, _ := json.Marshal(map[string]any{"sweep_deg": 18.0})
	cmdRes, err := client.SubmitCommand(ctx, "c172", CommandEnvelope{
		BaseRevision: snap0.Revision,
		Op:           "set_wing_sweep",
		Payload:      sweepPayload,
		Description:  "Sweep C172 wing to 18 deg",
	})
	if err != nil {
		t.Fatalf("SubmitCommand failed: %v", err)
	}
	if cmdRes.Revision == snap0.Revision {
		t.Fatalf("expected new RevisionID after sweep mutation")
	}
	gotSweepDeg := cmdRes.Model.Geometry.Wings[0].Sections[len(cmdRes.Model.Geometry.Wings[0].Sections)-1].SweepRad * 180.0 / math.Pi
	if math.Abs(gotSweepDeg-18.0) > 1e-6 {
		t.Errorf("expected sweep_deg=18.0, got %.4f", gotSweepDeg)
	}

	undoRes, err := client.Undo(ctx, "c172")
	if err != nil {
		t.Fatalf("Undo failed: %v", err)
	}
	if undoRes.Revision != snap0.Revision {
		t.Errorf("Undo revision mismatch: got %s, want %s", undoRes.Revision, snap0.Revision)
	}

	redoRes, err := client.Redo(ctx, "c172")
	if err != nil {
		t.Fatalf("Redo failed: %v", err)
	}
	if redoRes.Revision != cmdRes.Revision {
		t.Errorf("Redo revision mismatch: got %s, want %s", redoRes.Revision, cmdRes.Revision)
	}

	// 4. Server-side real physics compute: Aero, Radar, TDP, Prop, Structures, Flight, Evo, Comp
	aeroRes, err := client.ComputeAero(ctx, "c172", map[string]any{"mach": 0.20, "alpha_deg": 4.0})
	if err != nil {
		t.Fatalf("ComputeAero failed: %v", err)
	}
	if aeroRes.Status != "completed" || aeroRes.Data["CL"] == nil {
		t.Errorf("unexpected ComputeAero result: %+v", aeroRes)
	}

	radarRes, err := client.ComputeRadar(ctx, "5thgen", map[string]any{"band": "X", "sweep_step_deg": 30.0})
	if err != nil {
		t.Fatalf("ComputeRadar failed: %v", err)
	}
	if radarRes.Status != "completed" || radarRes.Data["rcs"] == nil {
		t.Errorf("unexpected ComputeRadar result: %+v", radarRes)
	}

	tdpRes, err := client.ComputeTDP(ctx, "c172", map[string]any{"require_dfm_pass": false})
	if err != nil {
		t.Fatalf("ComputeTDP failed: %v", err)
	}
	if tdpRes.Status != "completed" || tdpRes.Data["archive_sha256"] == "" {
		t.Errorf("unexpected ComputeTDP result: %+v", tdpRes)
	}

	propRes, err := client.ComputeProp(ctx, "f16", map[string]any{"cycle_type": "turbofan_low_bpr_ab", "mach": 0.8, "altitude_m": 9000.0})
	if err != nil || propRes.Status != "completed" {
		t.Fatalf("ComputeProp failed: err=%v res=%+v", err, propRes)
	}

	structRes, err := client.ComputeStructures(ctx, "c172", nil)
	if err != nil || structRes.Status != "completed" {
		t.Fatalf("ComputeStructures failed: err=%v res=%+v", err, structRes)
	}

	flightRes, err := client.ComputeFlight(ctx, "c172", map[string]any{"altitude_m": 1500.0, "eas_m_s": 55.0})
	if err != nil || flightRes.Status != "completed" {
		t.Fatalf("ComputeFlight failed: err=%v res=%+v", err, flightRes)
	}

	evoRes, err := client.ComputeEvo(ctx, "c172", map[string]any{"part": "airfoil_cst", "backend": "cpu", "population": 6, "generations": 2})
	if err != nil || evoRes.Status != "completed" {
		t.Fatalf("ComputeEvo failed: err=%v res=%+v", err, evoRes)
	}

	compRes, err := client.ComputeComp(ctx, "f16", map[string]any{"analysis": "thermal", "mach": 2.0, "altitude_m": 14000.0})
	if err != nil || compRes.Status != "completed" {
		t.Fatalf("ComputeComp failed: err=%v res=%+v", err, compRes)
	}

	// 5. Clean shutdown with zero leaked goroutines
	client.Close()
	if err := srv.Close(); err != nil {
		t.Fatalf("srv.Close failed: %v", err)
	}
	cancel()

	// Allow HTTP transport goroutines to wind down.
	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		runtime.GC()
		if runtime.NumGoroutine() <= baseGoroutines+2 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	afterGoroutines := runtime.NumGoroutine()
	t.Logf("goroutines: before=%d after=%d", baseGoroutines, afterGoroutines)
	if afterGoroutines > baseGoroutines+2 {
		t.Errorf("possible goroutine leak: before=%d after=%d", baseGoroutines, afterGoroutines)
	}
}

func TestEnterpriseMultiUserCollaboration(t *testing.T) {
	dataDir := t.TempDir()
	srv, err := New(Config{
		ListenAddr: "127.0.0.1:0",
		DataDir:    dataDir,
		SeedRefs:   true,
		Integrated: false,
		Users: []UserSeed{
			{Username: "alice", Password: "alice-secret", DisplayName: "Alice Lead", Role: RoleLead},
			{Username: "bob", Password: "bob-secret", DisplayName: "Bob Aero", Role: RoleEngineer},
			{Username: "carol", Password: "carol-secret", DisplayName: "Carol Viewer", Role: RoleViewer},
		},
	})
	if err != nil {
		t.Fatalf("server.New failed: %v", err)
	}
	ctx := context.Background()
	if err := srv.Start(ctx); err != nil {
		t.Fatalf("srv.Start failed: %v", err)
	}
	defer srv.Close()

	// Unauthenticated request must fail with 401
	anon := NewClient(srv.URL())
	defer anon.Close()
	if _, err := anon.ListProjects(ctx); err == nil {
		t.Fatal("expected unauthenticated ListProjects to fail")
	} else {
		var apiErr *APIError
		if !errors.As(err, &apiErr) || apiErr.Status != http.StatusUnauthorized {
			t.Fatalf("expected 401 Unauthorized, got %v", err)
		}
	}

	// Login alice, bob, carol
	alice := NewClient(srv.URL())
	defer alice.Close()
	bob := NewClient(srv.URL())
	defer bob.Close()
	carol := NewClient(srv.URL())
	defer carol.Close()

	if _, err := alice.Login(ctx, "alice", "alice-secret"); err != nil {
		t.Fatalf("alice Login failed: %v", err)
	}
	if _, err := bob.Login(ctx, "bob", "bob-secret"); err != nil {
		t.Fatalf("bob Login failed: %v", err)
	}
	if _, err := carol.Login(ctx, "carol", "carol-secret"); err != nil {
		t.Fatalf("carol Login failed: %v", err)
	}

	// Both alice and bob subscribe to SSE events on project "f16"
	sseCtx, sseCancel := context.WithCancel(ctx)
	defer sseCancel()

	aliceEvents := make(chan SSEEvent, 32)
	bobEvents := make(chan SSEEvent, 32)
	aliceReady := make(chan struct{})
	bobReady := make(chan struct{})

	go func() {
		_ = alice.SubscribeEventsReady(sseCtx, "f16", aliceReady, func(ev SSEEvent) {
			aliceEvents <- ev
		})
	}()
	go func() {
		_ = bob.SubscribeEventsReady(sseCtx, "f16", bobReady, func(ev SSEEvent) {
			bobEvents <- ev
		})
	}()

	select {
	case <-aliceReady:
	case <-time.After(2 * time.Second):
		t.Fatal("alice SSE stream did not connect in time")
	}
	select {
	case <-bobReady:
	case <-time.After(2 * time.Second):
		t.Fatal("bob SSE stream did not connect in time")
	}

	// Snapshot initial F-16 revision
	snap0, err := alice.GetSnapshot(ctx, "f16")
	if err != nil {
		t.Fatalf("GetSnapshot(f16) failed: %v", err)
	}

	// 1. Alice commits a wing sweep edit -> Bob must receive live revision_applied SSE event in <100ms
	sweepPayload, _ := json.Marshal(map[string]any{"sweep_deg": 42.0})
	editStart := time.Now()
	aliceRes, err := alice.SubmitCommand(ctx, "f16", CommandEnvelope{
		BaseRevision: snap0.Revision,
		Op:           "set_wing_sweep",
		Payload:      sweepPayload,
		Description:  "Increase F-16 wing sweep to 42 deg",
	})
	if err != nil {
		t.Fatalf("alice SubmitCommand failed: %v", err)
	}

	var bobRevEv RevisionAppliedEvent
	gotRev := false
	deadline := time.After(100 * time.Millisecond)
	for !gotRev {
		select {
		case ev := <-bobEvents:
			if ev.Type == EventRevisionApplied {
				if err := json.Unmarshal(ev.Data, &bobRevEv); err != nil {
					t.Fatalf("unmarshal revision_applied: %v", err)
				}
				gotRev = true
			}
		case <-deadline:
			t.Fatal("timed out waiting >100ms for bob to receive revision_applied SSE event")
		}
	}
	t.Logf("bob received revision_applied SSE (%s) in %v", bobRevEv.RevisionID, time.Since(editStart))
	if bobRevEv.RevisionID != aliceRes.Revision {
		t.Errorf("SSE revision mismatch: got %s, want %s", bobRevEv.RevisionID, aliceRes.Revision)
	}
	if bobRevEv.Author != "alice" {
		t.Errorf("SSE author mismatch: got %q, want alice", bobRevEv.Author)
	}

	// 2. Bob updates presence -> Alice must receive live presence_updated SSE event in <100ms
	presStart := time.Now()
	_, err = bob.UpdatePresence(ctx, "f16", Presence{
		ActiveMode:   "radar",
		SelectedComp: "main_wing",
	})
	if err != nil {
		t.Fatalf("bob UpdatePresence failed: %v", err)
	}

	var alicePresEv PresenceUpdatedEvent
	gotPres := false
	presDeadline := time.After(100 * time.Millisecond)
	for !gotPres {
		select {
		case ev := <-aliceEvents:
			if ev.Type == EventPresenceUpdated {
				if err := json.Unmarshal(ev.Data, &alicePresEv); err != nil {
					t.Fatalf("unmarshal presence_updated: %v", err)
				}
				gotPres = true
			}
		case <-presDeadline:
			t.Fatal("timed out waiting >100ms for alice to receive presence_updated SSE event")
		}
	}
	t.Logf("alice received presence_updated SSE (%s -> %s/%s) in %v",
		alicePresEv.Presence.DisplayName, alicePresEv.Presence.ActiveMode, alicePresEv.Presence.SelectedComp, time.Since(presStart))
	if alicePresEv.Presence.ActiveMode != "radar" || alicePresEv.Presence.SelectedComp != "main_wing" {
		t.Errorf("unexpected presence payload: %+v", alicePresEv.Presence)
	}

	// 3. Stale base_revision returns 409 Conflict with latest revision
	stalePayload, _ := json.Marshal(map[string]any{"sweep_deg": 25.0})
	_, err = bob.SubmitCommand(ctx, "f16", CommandEnvelope{
		BaseRevision: snap0.Revision, // stale!
		Op:           "set_wing_sweep",
		Payload:      stalePayload,
	})
	if err == nil {
		t.Fatal("expected 409 Conflict for stale base_revision, got nil")
	}
	var conflictErr *ConflictError
	if !errors.As(err, &conflictErr) {
		t.Fatalf("expected *ConflictError, got %T: %v", err, err)
	}
	if conflictErr.CurrentRevision != aliceRes.Revision {
		t.Errorf("ConflictError.CurrentRevision=%s, want %s", conflictErr.CurrentRevision, aliceRes.Revision)
	}

	// 4. Viewer role (carol) is rejected with 403 Forbidden on mutations & project creation
	_, err = carol.SubmitCommand(ctx, "f16", CommandEnvelope{
		BaseRevision: aliceRes.Revision,
		Op:           "set_wing_sweep",
		Payload:      stalePayload,
	})
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Status != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden for viewer SubmitCommand, got %v", err)
	}

	_, err = carol.Undo(ctx, "f16")
	if !errors.As(err, &apiErr) || apiErr.Status != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden for viewer Undo, got %v", err)
	}

	_, err = carol.CreateProject(ctx, CreateProjectRequest{Name: "Unauthorized Jet", Template: "f16"})
	if !errors.As(err, &apiErr) || apiErr.Status != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden for viewer CreateProject, got %v", err)
	}

	// Viewer CAN read snapshots
	carolSnap, err := carol.GetSnapshot(ctx, "f16")
	if err != nil {
		t.Fatalf("viewer GetSnapshot should succeed, got %v", err)
	}
	if carolSnap.Revision != aliceRes.Revision {
		t.Errorf("viewer saw revision %s, want %s", carolSnap.Revision, aliceRes.Revision)
	}

	// Cleanly cancel SSE streams and stop server
	sseCancel()
	if err := srv.Close(); err != nil {
		t.Fatalf("srv.Close failed: %v", err)
	}

	// 5. Verify DataDir persistence across server restarts
	srv2, err := New(Config{
		ListenAddr: "127.0.0.1:0",
		DataDir:    dataDir,
		SeedRefs:   false,
		Users:      []UserSeed{{Username: "alice", Password: "alice-secret", Role: RoleLead}},
	})
	if err != nil {
		t.Fatalf("restart server.New failed: %v", err)
	}
	if err := srv2.Start(ctx); err != nil {
		t.Fatalf("restart srv2.Start failed: %v", err)
	}
	defer srv2.Close()

	alice2 := NewClient(srv2.URL())
	defer alice2.Close()
	if _, err := alice2.Login(ctx, "alice", "alice-secret"); err != nil {
		t.Fatalf("alice2 Login failed: %v", err)
	}
	reloaded, err := alice2.GetSnapshot(ctx, "f16")
	if err != nil {
		t.Fatalf("reloaded GetSnapshot(f16) failed: %v", err)
	}
	if reloaded.Revision != aliceRes.Revision {
		t.Errorf("persisted revision mismatch after restart: got %s, want %s", reloaded.Revision, aliceRes.Revision)
	}
}

func TestSecurityCVESwarm2026002(t *testing.T) {
	srv, err := New(Config{
		ListenAddr: "127.0.0.1:0",
		SeedRefs:   true,
		SessionTTL: 1500 * time.Millisecond,
		Users: []UserSeed{
			{Username: "eng", Password: "eng-password", Role: RoleEngineer},
			{Username: "viewer", Password: "viewer-password", Role: RoleViewer},
		},
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	ctx := context.Background()
	if err := srv.Start(ctx); err != nil {
		t.Fatalf("srv.Start: %v", err)
	}
	defer srv.Close()

	// 1. Password hash is PBKDF2 (not raw single-round SHA-256).
	rawSHA := sha256.Sum256([]byte("deadbeef:secret"))
	pbkdfHash := hashPassword("deadbeef", "secret")
	if bytes.Equal(rawSHA[:], pbkdfHash) {
		t.Fatal("hashPassword must not be raw single-round SHA-256")
	}

	eng := NewClient(srv.URL())
	defer eng.Close()
	engLogin, err := eng.Login(ctx, "eng", "eng-password")
	if err != nil {
		t.Fatalf("eng Login: %v", err)
	}

	viewer := NewClient(srv.URL())
	defer viewer.Close()
	if _, err := viewer.Login(ctx, "viewer", "viewer-password"); err != nil {
		t.Fatalf("viewer Login: %v", err)
	}

	// 2. Query-string ?token= must be rejected on non-SSE endpoints.
	resp, err := http.Get(srv.URL() + "/api/v1/projects?token=" + engLogin.Token)
	if err != nil {
		t.Fatalf("GET with query token: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("expected 401 for ?token= on non-SSE route, got %d", resp.StatusCode)
	}

	// 3. Viewer must be blocked (403) from colab_gpu compute.
	_, err = viewer.ComputeEvo(ctx, "c172", map[string]any{
		"part":    "airfoil_cst",
		"backend": "colab_gpu",
	})
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Status != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden for viewer colab_gpu compute, got %v", err)
	}

	// 4. Author spoofing must be overwritten with authenticated username.
	snap0, err := eng.GetSnapshot(ctx, "c172")
	if err != nil {
		t.Fatalf("GetSnapshot: %v", err)
	}
	payload, _ := json.Marshal(map[string]any{"sweep_deg": 12.0})
	cmdRes, err := eng.SubmitCommand(ctx, "c172", CommandEnvelope{
		BaseRevision: snap0.Revision,
		Author:       "spoofed_admin",
		Op:           "set_wing_sweep",
		Payload:      payload,
	})
	if err != nil {
		t.Fatalf("SubmitCommand: %v", err)
	}
	if cmdRes.Author != "eng" {
		t.Errorf("expected author to be overwritten to %q, got %q", "eng", cmdRes.Author)
	}

	// 5. Stale base_revision on Undo/Redo returns 409 Conflict.
	staleBody := bytes.NewReader([]byte(`{"base_revision":"` + string(snap0.Revision) + `"}`))
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL()+"/api/v1/projects/c172/undo", staleBody)
	req.Header.Set("Authorization", "Bearer "+engLogin.Token)
	req.Header.Set("Content-Type", "application/json")
	uResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST undo with stale base_revision: %v", err)
	}
	uResp.Body.Close()
	if uResp.StatusCode != http.StatusConflict {
		t.Errorf("expected 409 Conflict for stale undo base_revision, got %d", uResp.StatusCode)
	}

	// 6. Expired sessions are evicted on lookup.
	time.Sleep(1600 * time.Millisecond)
	if _, err := eng.ListProjects(ctx); err == nil {
		t.Fatal("expected expired session to fail")
	}
	srv.authMu.RLock()
	_, stillPresent := srv.sessions[engLogin.Token]
	srv.authMu.RUnlock()
	if stillPresent {
		t.Error("expected expired session token to be evicted from s.sessions")
	}
}
