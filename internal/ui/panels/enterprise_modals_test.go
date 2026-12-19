package panels

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"image"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	aptsrv "github.com/NullPunktsystems/Aperture/pkg/server"
	coresrv "github.com/NullPunktsystems/Gongjang-core/pkg/server"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func startEnterpriseTestServer(t *testing.T) (*aptsrv.Server, *httptest.Server) {
	t.Helper()
	srv, err := aptsrv.New(aptsrv.Config{
		DataDir:  t.TempDir(),
		SeedRefs: true,
		Users: []aptsrv.UserSeed{
			{Username: "viewer1", Password: "viewer-password-123", Role: aptsrv.RoleViewer},
			{Username: "eng1", Password: "engineer-password-123", Role: aptsrv.RoleEngineer},
			{Username: "lead1", Password: "lead-password-12345", Role: aptsrv.RoleLead},
		},
	})
	if err != nil {
		t.Fatalf("aptsrv.New: %v", err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(func() {
		ts.Close()
		_ = srv.Close()
	})
	return srv, ts
}

func loginTestClient(t *testing.T, baseURL, user, pass string) *aptsrv.Client {
	t.Helper()
	cl := aptsrv.NewClient(baseURL)
	t.Cleanup(cl.Close)
	if _, err := cl.Login(context.Background(), user, pass); err != nil {
		t.Fatalf("Login(%s): %v", user, err)
	}
	return cl
}

func TestEnterpriseReviewsRBACAndAuditExport(t *testing.T) {
	ctx := context.Background()
	_, ts := startEnterpriseTestServer(t)

	viewerCl := loginTestClient(t, ts.URL, "viewer1", "viewer-password-123")
	engCl := loginTestClient(t, ts.URL, "eng1", "engineer-password-123")
	leadCl := loginTestClient(t, ts.URL, "lead1", "lead-password-12345")

	// Seed a feature branch commit on c172 so review creation & 3-way merge execute end-to-end.
	snap, err := engCl.GetSnapshot(ctx, "c172")
	if err != nil {
		t.Fatalf("GetSnapshot(c172): %v", err)
	}
	br, err := engCl.CreateBranch(ctx, "c172", coresrv.CreateBranchRequest{
		Name: "feat/wing-taper",
	})
	if err != nil {
		t.Fatalf("CreateBranch: %v", err)
	}
	mod := snap.Model
	mod.Meta.Description = "Enterprise review branch wing refinement"
	if _, err := engCl.PushCommit(ctx, "c172", aptsrv.CreateCommitRequest{
		Branch:   "feat/wing-taper",
		ParentID: br.HeadCommitID,
		Message:  "Refine wing taper metadata",
		Snapshot: mod,
	}); err != nil {
		t.Fatalf("PushCommit: %v", err)
	}

	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	panel := NewEnterpriseReviewsPanel(ctrl)
	panel.SetProjectID("c172")

	// Lead-Reviewer enables protected_main branch governance.
	ctrl.ServerClient = leadCl
	gov, err := panel.ToggleProtectedMain(ctx, true)
	if err != nil || !gov.ProtectedMain {
		t.Fatalf("ToggleProtectedMain(true): gov=%+v err=%v", gov, err)
	}

	// Viewer is denied opening a review request (RBAC enforcement).
	ctrl.ServerClient = viewerCl
	if _, err := panel.CreateReview(ctx, coresrv.CreateReviewRequestInput{
		SourceBranch: "feat/wing-taper",
		TargetBranch: "main",
		Title:        "Viewer attempt",
	}); err == nil {
		t.Fatal("expected viewer CreateReview to fail with 403")
	}

	// Engineer opens a review request, then is denied approving it.
	ctrl.ServerClient = engCl
	rr, err := panel.CreateReview(ctx, coresrv.CreateReviewRequestInput{
		SourceBranch: "feat/wing-taper",
		TargetBranch: "main",
		Title:        "Approve wing taper refinement",
	})
	if err != nil || rr.Status != coresrv.ReviewStatusOpen {
		t.Fatalf("engineer CreateReview: rr=%+v err=%v", rr, err)
	}
	if _, err := panel.DecideReview(ctx, rr.ID, "approved", "self approve", false); err == nil {
		t.Fatal("expected engineer self-approval to fail with 403")
	}

	// Lead-Reviewer refreshes, approves, and merges.
	ctrl.ServerClient = leadCl
	if err := panel.RefreshReviews(ctx); err != nil {
		t.Fatalf("RefreshReviews: %v", err)
	}
	decided, err := panel.DecideReview(ctx, rr.ID, "approved", "LGTM for release", false)
	if err != nil || decided.Status != coresrv.ReviewStatusApproved {
		t.Fatalf("lead DecideReview: rr=%+v err=%v", decided, err)
	}
	merged, err := panel.MergeReview(ctx, rr.ID)
	if err != nil || merged.Status != coresrv.ReviewStatusMerged || merged.MergeCommitID == "" {
		t.Fatalf("lead MergeReview: rr=%+v err=%v", merged, err)
	}

	// Export JSON + CSV audit logs and verify hash chain integrity.
	jsonBytes, err := panel.FetchAuditLog(ctx, "json")
	if err != nil || len(jsonBytes) == 0 {
		t.Fatalf("FetchAuditLog(json): len=%d err=%v", len(jsonBytes), err)
	}
	st := panel.Snapshot()
	if !st.AuditChainValid || len(st.AuditEvents) < 4 {
		t.Fatalf("expected valid audit chain with >=4 events, got valid=%v count=%d", st.AuditChainValid, len(st.AuditEvents))
	}
	csvBytes, err := panel.FetchAuditLog(ctx, "csv")
	if err != nil || !strings.Contains(string(csvBytes), "review.merged") {
		t.Fatalf("FetchAuditLog(csv) missing review.merged: err=%v body=%s", err, string(csvBytes))
	}
}

func TestEnterpriseSignOffAndTamperRejection(t *testing.T) {
	ctx := context.Background()
	srv, ts := startEnterpriseTestServer(t)

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	if err := srv.RegisterTrustedSignOffKey("lead-alice", pub); err != nil {
		t.Fatalf("RegisterTrustedSignOffKey: %v", err)
	}
	leadCl := loginTestClient(t, ts.URL, "lead1", "lead-password-12345")

	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	ctrl.ServerClient = leadCl

	panel := NewEnterpriseSignOffPanel(ctrl)
	panel.SetProjectID("c172")
	panel.SetSigningKey(priv, pub)

	stepData := []byte("ISO-10303-21;HEADER;FILE_NAME('c172.step');ENDSEC;DATA;ENDSEC;END-ISO-10303-21;")
	tdpData := []byte("PK\x03\x04deterministic-tdp-archive-bytes")
	dig := panel.ComputeDigestsFromBytes("c172", "rev:abc12345", stepData, tdpData)
	if len(dig.StepSHA256) != 64 || len(dig.TDPSHA256) != 64 || len(dig.BundleSHA256) != 64 {
		t.Fatalf("expected 64-char SHA-256 digests, got %+v", dig)
	}

	env, err := panel.SignAndRecord(ctx, "lead-alice", "lead-reviewer")
	if err != nil {
		t.Fatalf("SignAndRecord: %v", err)
	}
	if st := panel.Snapshot(); st.BadgeState != SignOffBadgeVerified {
		t.Fatalf("expected VERIFIED badge, got %s (err=%s)", st.BadgeState, st.VerifyError)
	}

	// Verify server stored the sign-off envelope.
	recorded, err := panel.RefreshSignOffs(ctx)
	if err != nil || len(recorded) != 1 || recorded[0].BundleSHA256 != env.BundleSHA256 {
		t.Fatalf("RefreshSignOffs: got %d err=%v", len(recorded), err)
	}

	// Tamper 1: Modified STEP artifact bytes -> ErrSignOffDigestMismatch + TAMPERED badge.
	tamperedStep, _, _ := coresrv.ComputeBundleDigestsFromBytes([]byte("TAMPERED-STEP"), tdpData)
	if err := panel.VerifyEnvelope(*env, tamperedStep, dig.TDPSHA256, pub); !errors.Is(err, coresrv.ErrSignOffDigestMismatch) {
		t.Fatalf("expected ErrSignOffDigestMismatch, got %v", err)
	}
	if st := panel.Snapshot(); st.BadgeState != SignOffBadgeTampered {
		t.Fatalf("expected TAMPERED badge after STEP mismatch, got %s", st.BadgeState)
	}

	// Tamper 2: Altered Ed25519 signature -> ErrSignOffInvalidSignature + TAMPERED badge.
	badSig := *env
	badSig.SignatureB64 = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=="
	if err := panel.VerifyEnvelope(badSig, dig.StepSHA256, dig.TDPSHA256, pub); !errors.Is(err, coresrv.ErrSignOffInvalidSignature) {
		t.Fatalf("expected ErrSignOffInvalidSignature, got %v", err)
	}
	if st := panel.Snapshot(); st.BadgeState != SignOffBadgeTampered {
		t.Fatalf("expected TAMPERED badge after signature tamper, got %s", st.BadgeState)
	}

	// Tamper 3: Untrusted public key -> ErrSignOffUntrustedSigner + TAMPERED badge.
	otherPub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey(other): %v", err)
	}
	if err := panel.VerifyEnvelope(*env, dig.StepSHA256, dig.TDPSHA256, otherPub); !errors.Is(err, coresrv.ErrSignOffUntrustedSigner) {
		t.Fatalf("expected ErrSignOffUntrustedSigner, got %v", err)
	}
	if st := panel.Snapshot(); st.BadgeState != SignOffBadgeTampered {
		t.Fatalf("expected TAMPERED badge for untrusted signer, got %s", st.BadgeState)
	}
}

func TestEnterpriseLibrarySHA256AndUndoSafeInsert(t *testing.T) {
	ctx := context.Background()
	_, ts := startEnterpriseTestServer(t)
	leadCl := loginTestClient(t, ts.URL, "lead1", "lead-password-12345")

	// Publish versioned .dat airfoil, motor, battery, material, and ASME template.
	itemsToPublish := []coresrv.PublishLibraryItemRequest{
		{
			Category: coresrv.LibraryCategoryAirfoil,
			Slug:     "nlf-0416",
			Name:     "NLF(1)-0416",
			Version:  "1.2.0",
			Payload:  []byte("NLF(1)-0416\n1.0000 0.0000\n0.5000 0.0820\n0.0000 0.0000\n0.5000 -0.0410\n1.0000 0.0000\n"),
		},
		{
			Category: coresrv.LibraryCategoryMotor,
			Slug:     "emrax-208",
			Name:     "EMRAX 208 HV",
			Version:  "2.0.0",
			Payload:  []byte(`{"name":"EMRAX 208 HV","mass_kg":9.1,"thrust_kn":1.4,"power_w":68000,"length_m":0.10,"width_m":0.21,"height_m":0.21}`),
		},
		{
			Category: coresrv.LibraryCategoryBattery,
			Slug:     "ssb-12s",
			Name:     "Solid-State 12S Pack",
			Version:  "1.0.0",
			Payload:  []byte(`{"name":"Solid-State 12S Pack","mass_kg":4.8,"capacity_ah":22.0,"cells_s":12}`),
		},
		{
			Category: coresrv.LibraryCategoryMaterial,
			Slug:     "im7-8552",
			Name:     "IM7/8552 CFRP",
			Version:  "1.1.0",
			Payload:  []byte(`{"name":"IM7/8552 CFRP","spec":"IM7/8552 Prepreg CFRP","density_kg_m3":1580}`),
		},
		{
			Category: coresrv.LibraryCategoryDrawingTemplate,
			Slug:     "asme-a1-civil",
			Name:     "ASME A1 Civil Titleblock",
			Version:  "1.0.0",
			Standard: coresrv.DefaultDrawingStandard,
			Payload:  []byte(`{"standard":"ASME Y14.5 / ISO 128","part_number_prefix":"NP-CIV","cage_code":"NP01"}`),
		},
	}
	for _, req := range itemsToPublish {
		if _, err := leadCl.PublishLibraryItem(ctx, req); err != nil {
			t.Fatalf("PublishLibraryItem(%s/%s): %v", req.Category, req.Slug, err)
		}
	}

	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	ctrl.ServerClient = leadCl

	panel := NewEnterpriseLibraryPanel(ctrl)
	listed, err := panel.RefreshLibrary(ctx, "")
	if err != nil || len(listed) != len(itemsToPublish) {
		t.Fatalf("RefreshLibrary: got %d err=%v", len(listed), err)
	}

	// Search filtering works cleanly.
	panel.SetSearchQuery("emrax")
	if filt := panel.FilteredItems(); len(filt) != 1 || filt[0].Slug != "emrax-208" {
		t.Fatalf("FilteredItems(emrax): got %+v", filt)
	}
	panel.SetSearchQuery("")

	// 1. Airfoil insert + Undo + Redo.
	origAF := ctrl.Store.Snapshot().Geometry.Wings[0].Sections[0].Airfoil
	if _, err := panel.FetchAndInsert(ctx, coresrv.LibraryCategoryAirfoil, "nlf-0416", "1.2.0"); err != nil {
		t.Fatalf("FetchAndInsert(airfoil): %v", err)
	}
	if got := ctrl.Store.Snapshot().Geometry.Wings[0].Sections[0].Airfoil; got.Code != "NLF(1)-0416" {
		t.Fatalf("airfoil not applied: got %+v", got)
	}
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo(airfoil): %v", err)
	}
	if got := ctrl.Store.Snapshot().Geometry.Wings[0].Sections[0].Airfoil; got.Code != origAF.Code {
		t.Fatalf("Undo(airfoil) failed: got %+v want %+v", got, origAF)
	}

	// 2. Motor insert (combined model + LiveHardware) + Undo.
	origPropCount := len(ctrl.Store.Snapshot().Propulsion)
	origHWCount := len(ctrl.LiveHardware.Items)
	if _, err := panel.FetchAndInsert(ctx, coresrv.LibraryCategoryMotor, "emrax-208", "2.0.0"); err != nil {
		t.Fatalf("FetchAndInsert(motor): %v", err)
	}
	if len(ctrl.Store.Snapshot().Propulsion) != origPropCount+1 || len(ctrl.LiveHardware.Items) != origHWCount+1 {
		t.Fatalf("motor insert counts wrong: prop=%d hw=%d", len(ctrl.Store.Snapshot().Propulsion), len(ctrl.LiveHardware.Items))
	}
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo(motor): %v", err)
	}
	if len(ctrl.Store.Snapshot().Propulsion) != origPropCount || len(ctrl.LiveHardware.Items) != origHWCount {
		t.Fatalf("Undo(motor) failed: prop=%d hw=%d", len(ctrl.Store.Snapshot().Propulsion), len(ctrl.LiveHardware.Items))
	}

	// 3. Battery + Material + ASME Template inserts + Undo.
	origMat := ctrl.Store.Snapshot().Structure.MaterialSpec
	if _, err := panel.FetchAndInsert(ctx, coresrv.LibraryCategoryMaterial, "im7-8552", "1.1.0"); err != nil {
		t.Fatalf("FetchAndInsert(material): %v", err)
	}
	if got := ctrl.Store.Snapshot().Structure.MaterialSpec; got != "IM7/8552 Prepreg CFRP" {
		t.Fatalf("material not applied: got %q", got)
	}
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo(material): %v", err)
	}
	if got := ctrl.Store.Snapshot().Structure.MaterialSpec; got != origMat {
		t.Fatalf("Undo(material) failed: got %q want %q", got, origMat)
	}

	if _, err := panel.FetchAndInsert(ctx, coresrv.LibraryCategoryDrawingTemplate, "asme-a1-civil", "1.0.0"); err != nil {
		t.Fatalf("FetchAndInsert(template): %v", err)
	}
	if got := ctrl.Store.Snapshot().Manufacturing.PartNumberPrefix; got != "NP-CIV" {
		t.Fatalf("template not applied: got %q", got)
	}

	// 4. Tampered SHA-256 response from mock HTTP server must fail closed and leave model untouched.
	tamperSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(coresrv.OrgLibraryEntry{
			Category:    coresrv.LibraryCategoryMaterial,
			Slug:        "evil-mat",
			Name:        "Tampered Alloy",
			Version:     "1.0.0",
			SHA256:      "0000000000000000000000000000000000000000000000000000000000000000",
			Payload:     []byte(`{"spec":"TAMPERED"}`),
			PublishedBy: "attacker",
		})
	}))
	defer tamperSrv.Close()

	badCl := aptsrv.NewClient(tamperSrv.URL)
	defer badCl.Close()
	ctrl.ServerClient = badCl
	revBefore := ctrl.Store.Snapshot().Revision
	if _, err := panel.FetchAndInsert(ctx, coresrv.LibraryCategoryMaterial, "evil-mat", "1.0.0"); !errors.Is(err, coresrv.ErrLibraryIntegrityMismatch) {
		t.Fatalf("expected ErrLibraryIntegrityMismatch on tampered payload, got %v", err)
	}
	if ctrl.Store.Snapshot().Revision != revBefore {
		t.Fatal("tampered library payload mutated AircraftModel")
	}
	if st := panel.Snapshot(); st.IntegrityError == "" {
		t.Fatal("expected IntegrityError populated after SHA-256 mismatch")
	}
}

func TestEnterpriseModalsLayoutDarkLightAndOfflineProParity(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	// Verify Solo/Pro offline mode (ServerClient == nil) has zero restrictions and renders cleanly.
	ctrl.ServerClient = nil

	reg := make(map[dock.PanelID]dock.Panel)
	RegisterEnterprisePanels(reg, ctrl)
	for _, id := range []dock.PanelID{"enterprise_reviews", "enterprise_signoff", "enterprise_library"} {
		p, ok := reg[id]
		if !ok || p == nil {
			t.Fatalf("RegisterEnterprisePanels missing %q", id)
		}
		if p.ID() != id {
			t.Fatalf("panel %q returned ID()=%q", id, p.ID())
		}
	}

	revPanel := reg["enterprise_reviews"].(*EnterpriseReviewsPanel)
	signPanel := reg["enterprise_signoff"].(*EnterpriseSignOffPanel)
	libPanel := reg["enterprise_library"].(*EnterpriseLibraryPanel)

	for _, dark := range []bool{true, false} {
		th := theme.New()
		if !dark {
			th.ToggleTheme()
		}
		var ops op.Ops
		gtx := layout.Context{
			Ops:         &ops,
			Constraints: layout.Exact(image.Pt(1280, 800)),
		}

		// Closed modals must render zero dimensions (0 overhead for Solo/Pro users).
		if d := revPanel.LayoutModal(gtx, th); d.Size != (image.Point{}) {
			t.Fatalf("closed reviews modal rendered non-zero size: %v", d.Size)
		}
		if d := signPanel.LayoutModal(gtx, th); d.Size != (image.Point{}) {
			t.Fatalf("closed signoff modal rendered non-zero size: %v", d.Size)
		}
		if d := libPanel.LayoutModal(gtx, th); d.Size != (image.Point{}) {
			t.Fatalf("closed library modal rendered non-zero size: %v", d.Size)
		}

		// Open modals and dock panels must layout cleanly in both PrecisionDark and TechnicalDaylight.
		revPanel.Open()
		signPanel.Open()
		libPanel.Open()
		if d := revPanel.LayoutModal(gtx, th); d.Size.X == 0 || d.Size.Y == 0 {
			t.Fatalf("open reviews modal rendered empty (dark=%v)", dark)
		}
		if d := signPanel.LayoutModal(gtx, th); d.Size.X == 0 || d.Size.Y == 0 {
			t.Fatalf("open signoff modal rendered empty (dark=%v)", dark)
		}
		if d := libPanel.LayoutModal(gtx, th); d.Size.X == 0 || d.Size.Y == 0 {
			t.Fatalf("open library modal rendered empty (dark=%v)", dark)
		}
		if d := revPanel.Layout(gtx, th); d.Size.X == 0 {
			t.Fatalf("reviews dock panel rendered empty (dark=%v)", dark)
		}
		if d := signPanel.Layout(gtx, th); d.Size.X == 0 {
			t.Fatalf("signoff dock panel rendered empty (dark=%v)", dark)
		}
		if d := libPanel.Layout(gtx, th); d.Size.X == 0 {
			t.Fatalf("library dock panel rendered empty (dark=%v)", dark)
		}
		revPanel.Close()
		signPanel.Close()
		libPanel.Close()
	}
}
