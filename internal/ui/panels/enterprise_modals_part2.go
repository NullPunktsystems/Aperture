package panels

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"strings"
	"sync"
	"time"

	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	coresrv "github.com/NullPunktsystems/Gongjang-core/pkg/server"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/appbase"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

// SignOffBadgeState represents the tamper-evident verification badge state (#157).
type SignOffBadgeState string

const (
	SignOffBadgeUnsigned SignOffBadgeState = "UNSIGNED"
	SignOffBadgeVerified SignOffBadgeState = "VERIFIED"
	SignOffBadgeTampered SignOffBadgeState = "TAMPERED"
)

// EnterpriseSignOffSnapshot is a thread-safe readout of #157 Cryptographic Design Sign-Off state.
type EnterpriseSignOffSnapshot struct {
	Connected       bool
	ProjectID       string
	Digests         *app.SignOffDigestBundle
	ActiveEnvelope  *coresrv.DesignSignOffEnvelope
	BadgeState      SignOffBadgeState
	VerifyError     string
	RecordedHistory []coresrv.DesignSignOffEnvelope
	Busy            bool
	StatusMsg       string
	StatusTone      components.Tone
}

// EnterpriseSignOffPanel implements the optional Cryptographic Design Sign-Off modal/panel (#157):
// computes STEP AP242 + TDP bundle digests, triggers Ed25519 sign-off, records envelopes on
// Collab Server when connected, and renders a tamper-evident verification badge.
type EnterpriseSignOffPanel struct {
	enterpriseModalBase

	mu              sync.RWMutex
	projectID       string
	digests         *app.SignOffDigestBundle
	activeEnvelope  *coresrv.DesignSignOffEnvelope
	badgeState      SignOffBadgeState
	verifyError     string
	recordedHistory []coresrv.DesignSignOffEnvelope
	signingKey      ed25519.PrivateKey
	trustedPub      ed25519.PublicKey
	statusMsg       string
	statusTone      components.Tone

	scrollList   widget.List
	edSignerID   widget.Editor
	edSignerRole widget.Editor
	btnCompute   widget.Clickable
	btnSign      widget.Clickable
	btnVerify    widget.Clickable
	btnRefresh   widget.Clickable
}

// NewEnterpriseSignOffPanel constructs the #157 Cryptographic Design Sign-Off panel/modal.
func NewEnterpriseSignOffPanel(ctrl *app.Controller) *EnterpriseSignOffPanel {
	p := &EnterpriseSignOffPanel{
		enterpriseModalBase: enterpriseModalBase{ctrl: ctrl},
		badgeState:          SignOffBadgeUnsigned,
	}
	p.scrollList.Axis = layout.Vertical
	p.edSignerID.SingleLine = true
	p.edSignerID.SetText("chief-engineer")
	p.edSignerRole.SingleLine = true
	p.edSignerRole.SetText("lead-reviewer")
	return p
}

// ID implements dock.Panel.
func (p *EnterpriseSignOffPanel) ID() dock.PanelID { return "enterprise_signoff" }

// Title implements dock.Panel.
func (p *EnterpriseSignOffPanel) Title() string { return "Design Sign-Off" }

// SetProjectID overrides the target Collab Server project ID.
func (p *EnterpriseSignOffPanel) SetProjectID(id string) {
	p.mu.Lock()
	p.projectID = strings.TrimSpace(id)
	p.mu.Unlock()
}

// SetSigningKey configures an explicit Ed25519 private key and optional trusted public key.
func (p *EnterpriseSignOffPanel) SetSigningKey(priv ed25519.PrivateKey, trustedPub ed25519.PublicKey) {
	p.mu.Lock()
	if len(priv) == ed25519.PrivateKeySize {
		p.signingKey = append(ed25519.PrivateKey(nil), priv...)
	}
	if len(trustedPub) == ed25519.PublicKeySize {
		p.trustedPub = append(ed25519.PublicKey(nil), trustedPub...)
	}
	p.mu.Unlock()
}

func (p *EnterpriseSignOffPanel) effectiveProjectID() string {
	p.mu.RLock()
	id := p.projectID
	p.mu.RUnlock()
	if id != "" {
		return id
	}
	if p.ctrl != nil {
		return p.ctrl.EnterpriseProjectID()
	}
	return "default"
}

// Snapshot returns a thread-safe copy of the sign-off panel state.
func (p *EnterpriseSignOffPanel) Snapshot() EnterpriseSignOffSnapshot {
	p.mu.RLock()
	defer p.mu.RUnlock()
	var dig *app.SignOffDigestBundle
	if p.digests != nil {
		cp := *p.digests
		dig = &cp
	}
	var env *coresrv.DesignSignOffEnvelope
	if p.activeEnvelope != nil {
		cp := *p.activeEnvelope
		env = &cp
	}
	hist := make([]coresrv.DesignSignOffEnvelope, len(p.recordedHistory))
	copy(hist, p.recordedHistory)
	projID := p.projectID
	if projID == "" && p.ctrl != nil {
		projID = p.ctrl.EnterpriseProjectID()
	}
	return EnterpriseSignOffSnapshot{
		Connected:       p.ctrl != nil && p.ctrl.EnterpriseAvailable(),
		ProjectID:       projID,
		Digests:         dig,
		ActiveEnvelope:  env,
		BadgeState:      p.badgeState,
		VerifyError:     p.verifyError,
		RecordedHistory: hist,
		Busy:            p.busy.Load(),
		StatusMsg:       p.statusMsg,
		StatusTone:      p.statusTone,
	}
}

func (p *EnterpriseSignOffPanel) setStatus(msg string, tone components.Tone) {
	p.mu.Lock()
	p.statusMsg = msg
	p.statusTone = tone
	p.mu.Unlock()
	if p.ctrl != nil {
		p.ctrl.MarkDirty(app.DirtyLayout)
	}
}

// ComputeDigests computes STEP AP242 + TDP SHA-256 digests for the active AircraftModel.
func (p *EnterpriseSignOffPanel) ComputeDigests(ctx context.Context) (*app.SignOffDigestBundle, error) {
	if p.ctrl == nil {
		return nil, fmt.Errorf("signoff: nil controller")
	}
	bundle, err := p.ctrl.ComputeActiveBundleDigests(ctx)
	if err != nil {
		p.setStatus("Digest computation failed: "+err.Error(), components.ToneCritical)
		return nil, err
	}
	p.mu.Lock()
	if p.projectID != "" {
		bundle.ProjectID = p.projectID
	}
	p.digests = bundle
	p.statusMsg = fmt.Sprintf("Computed STEP (%d B) + TDP (%d B) digests", bundle.StepBytes, bundle.TDPBytes)
	p.statusTone = components.ToneNominal
	p.mu.Unlock()
	p.ctrl.MarkDirty(app.DirtyLayout)
	return bundle, nil
}

// ComputeDigestsFromBytes sets deterministic in-memory STEP + TDP bundle digests.
func (p *EnterpriseSignOffPanel) ComputeDigestsFromBytes(projectID, revision string, stepBytes, tdpBytes []byte) *app.SignOffDigestBundle {
	bundle := app.ComputeSignOffDigestsFromBytes(projectID, revision, stepBytes, tdpBytes)
	p.mu.Lock()
	p.digests = bundle
	p.statusMsg = fmt.Sprintf("Computed bundle digest %.16s...", bundle.BundleSHA256)
	p.statusTone = components.ToneNominal
	p.mu.Unlock()
	if p.ctrl != nil {
		p.ctrl.MarkDirty(app.DirtyLayout)
	}
	return bundle
}

// SignAndRecord signs the current STEP + TDP digests with Ed25519, verifies the envelope,
// and records it on Collab Server when connected.
func (p *EnterpriseSignOffPanel) SignAndRecord(ctx context.Context, signerID, signerRole string) (*coresrv.DesignSignOffEnvelope, error) {
	p.mu.Lock()
	dig := p.digests
	priv := p.signingKey
	trusted := p.trustedPub
	p.mu.Unlock()

	if dig == nil {
		var err error
		dig, err = p.ComputeDigests(ctx)
		if err != nil {
			return nil, err
		}
	}
	if len(priv) != ed25519.PrivateKeySize {
		pub, genPriv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			p.setStatus("Generate Ed25519 key failed: "+err.Error(), components.ToneCritical)
			return nil, err
		}
		priv = genPriv
		if len(trusted) == 0 {
			trusted = pub
		}
		p.mu.Lock()
		p.signingKey = priv
		p.trustedPub = trusted
		p.mu.Unlock()
	}
	if strings.TrimSpace(signerID) == "" {
		signerID = "chief-engineer"
	}
	if strings.TrimSpace(signerRole) == "" {
		signerRole = "lead-reviewer"
	}
	projID := dig.ProjectID
	if projID == "" {
		projID = p.effectiveProjectID()
	}
	rev := dig.Revision
	if rev == "" {
		rev = "rev:local"
	}

	env, err := app.SignDesignBundleLocal(priv, coresrv.SignDesignBundleInput{
		ProjectID:  projID,
		Revision:   rev,
		Standard:   coresrv.DefaultSignOffStandard,
		StepSHA256: dig.StepSHA256,
		TDPSHA256:  dig.TDPSHA256,
		SignerID:   signerID,
		SignerRole: signerRole,
		AuthMethod: coresrv.SignOffAuthEd25519,
	})
	if err != nil {
		p.setStatus("Ed25519 sign failed: "+err.Error(), components.ToneCritical)
		return nil, err
	}

	recorded := &env
	if p.ctrl != nil && p.ctrl.EnterpriseAvailable() {
		rec, err := p.ctrl.RecordDesignSignOff(ctx, projID, env)
		if err != nil {
			p.setStatus("Server sign-off record failed: "+err.Error(), components.ToneCritical)
			return nil, err
		}
		recorded = rec
	}

	if err := p.VerifyEnvelope(*recorded, dig.StepSHA256, dig.TDPSHA256, trusted); err != nil {
		return nil, err
	}

	p.mu.Lock()
	p.recordedHistory = append(p.recordedHistory, *recorded)
	p.statusMsg = fmt.Sprintf("Signed and verified bundle %.16s... (%s)", recorded.BundleSHA256, recorded.Standard)
	p.statusTone = components.ToneNominal
	p.mu.Unlock()
	if p.ctrl != nil {
		p.ctrl.LogConsole("SIGNOFF", "Ed25519 sign-off recorded for %s rev %s", projID, rev)
		p.ctrl.MarkDirty(app.DirtyLayout)
	}
	return recorded, nil
}

// VerifyEnvelope validates a Contract B sign-off envelope and updates the tamper-evident badge state.
func (p *EnterpriseSignOffPanel) VerifyEnvelope(env coresrv.DesignSignOffEnvelope, expectedStepSHA, expectedTDPSHA string, trustedPub ed25519.PublicKey) error {
	err := app.VerifyDesignSignOffLocal(env, expectedStepSHA, expectedTDPSHA, trustedPub)
	p.mu.Lock()
	cp := env
	p.activeEnvelope = &cp
	if err != nil {
		p.badgeState = SignOffBadgeTampered
		p.verifyError = err.Error()
		p.statusMsg = "Tamper check failed: " + err.Error()
		p.statusTone = components.ToneCritical
	} else {
		p.badgeState = SignOffBadgeVerified
		p.verifyError = ""
		p.statusMsg = fmt.Sprintf("Ed25519 signature VERIFIED for signer %s", env.SignerID)
		p.statusTone = components.ToneNominal
	}
	p.mu.Unlock()
	if p.ctrl != nil {
		p.ctrl.MarkDirty(app.DirtyLayout)
	}
	return err
}

// RefreshSignOffs loads recorded design sign-offs from the Collab Server.
func (p *EnterpriseSignOffPanel) RefreshSignOffs(ctx context.Context) ([]coresrv.DesignSignOffEnvelope, error) {
	if p.ctrl == nil || !p.ctrl.EnterpriseAvailable() {
		return nil, app.ErrEnterpriseNotConnected
	}
	projID := p.effectiveProjectID()
	list, err := p.ctrl.ListDesignSignOffs(ctx, projID)
	if err != nil {
		p.setStatus("List sign-offs failed: "+err.Error(), components.ToneCritical)
		return nil, err
	}
	p.mu.Lock()
	p.recordedHistory = list
	p.statusMsg = fmt.Sprintf("Loaded %d recorded sign-off(s)", len(list))
	p.statusTone = components.ToneNominal
	p.mu.Unlock()
	p.ctrl.MarkDirty(app.DirtyLayout)
	return list, nil
}

// LayoutModal renders the floating Liquid Glass V4 modal when open.
func (p *EnterpriseSignOffPanel) LayoutModal(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	return layoutEnterpriseModalShell(
		gtx, th, &p.open, &p.backdropClk, &p.cardClk, &p.closeClk,
		"Cryptographic Design Sign-Off (Ed25519)",
		unit.Dp(720), unit.Dp(560),
		func(gtx layout.Context) layout.Dimensions {
			return p.layoutContent(gtx, th)
		},
	)
}

// Layout implements dock.Panel.
func (p *EnterpriseSignOffPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	if th == nil {
		return layout.Dimensions{}
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.DockHeader(gtx, th, "Cryptographic Design Sign-Off", func(gtx layout.Context) layout.Dimensions {
				return components.ToolButton(gtx, th, &p.btnRefresh, "Refresh", false, func() {
					p.runAsync(func(ctx context.Context) { _, _ = p.RefreshSignOffs(ctx) })
				})
			})
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.UniformInset(unit.Dp(8)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return p.layoutContent(gtx, th)
			})
		}),
	)
}

func (p *EnterpriseSignOffPanel) layoutContent(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	snap := p.Snapshot()
	badgeTone := components.ToneNeutral
	badgeLabel := "UNSIGNED"
	switch snap.BadgeState {
	case SignOffBadgeVerified:
		badgeTone = components.ToneNominal
		badgeLabel = "ED25519 VERIFIED"
	case SignOffBadgeTampered:
		badgeTone = components.ToneCritical
		badgeLabel = "TAMPERED / INVALID"
	}

	stepSHA := "-"
	tdpSHA := "-"
	bundleSHA := "-"
	if snap.Digests != nil {
		stepSHA = snap.Digests.StepSHA256
		tdpSHA = snap.Digests.TDPSHA256
		bundleSHA = snap.Digests.BundleSHA256
	}

	histRows := make([][]components.TableCell, 0, len(snap.RecordedHistory))
	for _, h := range snap.RecordedHistory {
		histRows = append(histRows, []components.TableCell{
			{Text: h.Revision},
			{Text: h.SignerID + " (" + h.SignerRole + ")"},
			{Text: h.Standard},
			{Text: shortHex16(h.BundleSHA256)},
			{Text: h.SignedAt},
		})
	}

	rows := []layout.Widget{
		func(gtx layout.Context) layout.Dimensions {
			return layoutEnterpriseStatusBanner(gtx, th, snap.StatusMsg, snap.StatusTone)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.TonalCard(gtx, th, layout.UniformInset(unit.Dp(10)), func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.Badge(gtx, th, badgeLabel, badgeTone)
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						modeTxt := "Collab Server Connected"
						if !snap.Connected {
							modeTxt = "Offline Local Verification Mode (Collab Server Optional)"
						}
						lbl := components.Label(th, modeTxt)
						lbl.TextSize = unit.Sp(12)
						lbl.Color = th.Pal.TextSecondary
						return lbl.Layout(gtx, th)
					}),
				)
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, "Frozen STEP AP242 + TDP Bundle Digests", true, nil)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.TonalCard(gtx, th, layout.UniformInset(unit.Dp(10)), func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.PropRowText(gtx, th, "STEP SHA-256", shortHex24(stepSHA), false)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.PropRowText(gtx, th, "TDP SHA-256", shortHex24(tdpSHA), true)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.PropRowText(gtx, th, "Bundle SHA-256", shortHex24(bundleSHA), false)
					}),
				)
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.TonalCard(gtx, th, layout.UniformInset(unit.Dp(10)), func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return components.TextInput(gtx, th, &p.edSignerID, "Signer ID")
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
					layout.Flexed(0.8, func(gtx layout.Context) layout.Dimensions {
						return components.TextInput(gtx, th, &p.edSignerRole, "Signer Role")
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, &p.btnCompute, "Compute Digests", false, func() {
							p.runAsync(func(ctx context.Context) { _, _ = p.ComputeDigests(ctx) })
						})
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, &p.btnSign, "Sign Ed25519", true, func() {
							sid := strings.TrimSpace(p.edSignerID.Text())
							srole := strings.TrimSpace(p.edSignerRole.Text())
							p.runAsync(func(ctx context.Context) { _, _ = p.SignAndRecord(ctx, sid, srole) })
						})
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, &p.btnVerify, "Verify", false, func() {
							if snap.ActiveEnvelope == nil {
								p.setStatus("No signed envelope to verify yet", components.ToneCaution)
								return
							}
							var expStep, expTDP string
							if snap.Digests != nil {
								expStep = snap.Digests.StepSHA256
								expTDP = snap.Digests.TDPSHA256
							}
							p.mu.RLock()
							tp := p.trustedPub
							p.mu.RUnlock()
							_ = p.VerifyEnvelope(*snap.ActiveEnvelope, expStep, expTDP, tp)
						})
					}),
				)
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, fmt.Sprintf("Recorded Sign-Off Ledger (%d)", len(snap.RecordedHistory)), true, nil)
		},
		func(gtx layout.Context) layout.Dimensions {
			if len(histRows) == 0 {
				lbl := components.Label(th, "No recorded sign-offs yet. Compute digests and click Sign Ed25519.")
				lbl.TextSize = unit.Sp(12)
				lbl.Color = th.Pal.TextMuted
				return lbl.Layout(gtx, th)
			}
			return components.DenseGridTable(gtx, th,
				[]string{"Revision", "Signer", "Standard", "Bundle SHA-256", "Signed At"},
				[]float32{0.9, 1.15, 0.9, 0.95, 1.1},
				histRows,
			)
		},
	}

	return p.scrollList.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
		return layout.Inset{Bottom: unit.Dp(6)}.Layout(gtx, rows[i])
	})
}

func shortHex16(s string) string {
	if len(s) <= 16 {
		return s
	}
	return s[:16] + "..."
}

func shortHex24(s string) string {
	if len(s) <= 24 {
		return s
	}
	return s[:24] + "..."
}

// EnterpriseLibrarySnapshot is a thread-safe readout of #158 Org Component & Airfoil Library state.
type EnterpriseLibrarySnapshot struct {
	Connected       bool
	ActiveCategory  coresrv.LibraryCategory
	SearchQuery     string
	Items           []coresrv.OrgLibraryEntry
	SelectedKey     string
	LastVerifiedSHA string
	IntegrityError  string
	LastInserted    string
	Busy            bool
	StatusMsg       string
	StatusTone      components.Tone
}

var enterpriseLibCategories = []struct {
	label string
	cat   coresrv.LibraryCategory
}{
	{label: "All", cat: ""},
	{label: "Airfoil", cat: coresrv.LibraryCategoryAirfoil},
	{label: "Motor", cat: coresrv.LibraryCategoryMotor},
	{label: "Battery", cat: coresrv.LibraryCategoryBattery},
	{label: "Material", cat: coresrv.LibraryCategoryMaterial},
	{label: "Template", cat: coresrv.LibraryCategoryDrawingTemplate},
}

// EnterpriseLibraryPanel implements the optional Org Component & Airfoil Library Browser (#158):
// browse/search centrally versioned .dat airfoils, motors, batteries, materials, and ASME/ISO
// templates from Collab Server with client-side SHA-256 verification and 1-click Undo-safe insert.
type EnterpriseLibraryPanel struct {
	enterpriseModalBase

	mu              sync.RWMutex
	activeCatIdx    int
	searchQuery     string
	items           []coresrv.OrgLibraryEntry
	selectedKey     string
	lastVerifiedSHA string
	integrityError  string
	lastInserted    string
	statusMsg       string
	statusTone      components.Tone

	scrollList widget.List
	itemList   widget.List
	edSearch   widget.Editor
	catClicks  [6]widget.Clickable
	btnRefresh widget.Clickable
	btnInsert  widget.Clickable
	rowClicks  map[string]*widget.Clickable
}

// NewEnterpriseLibraryPanel constructs the #158 Org Component & Airfoil Library Browser panel/modal.
func NewEnterpriseLibraryPanel(ctrl *app.Controller) *EnterpriseLibraryPanel {
	p := &EnterpriseLibraryPanel{
		enterpriseModalBase: enterpriseModalBase{ctrl: ctrl},
		rowClicks:           make(map[string]*widget.Clickable),
	}
	p.scrollList.Axis = layout.Vertical
	p.itemList.Axis = layout.Vertical
	p.edSearch.SingleLine = true
	return p
}

// ID implements dock.Panel.
func (p *EnterpriseLibraryPanel) ID() dock.PanelID { return "enterprise_library" }

// Title implements dock.Panel.
func (p *EnterpriseLibraryPanel) Title() string { return "Org Library" }

func libraryItemKey(e coresrv.OrgLibraryEntry) string {
	return string(e.Category) + "/" + e.Slug + "@" + e.Version
}

// SetSearchQuery updates the live search filter.
func (p *EnterpriseLibraryPanel) SetSearchQuery(q string) {
	p.mu.Lock()
	p.searchQuery = strings.TrimSpace(q)
	p.mu.Unlock()
}

// Snapshot returns a thread-safe copy of the library browser state.
func (p *EnterpriseLibraryPanel) Snapshot() EnterpriseLibrarySnapshot {
	p.mu.RLock()
	defer p.mu.RUnlock()
	items := make([]coresrv.OrgLibraryEntry, len(p.items))
	copy(items, p.items)
	return EnterpriseLibrarySnapshot{
		Connected:       p.ctrl != nil && p.ctrl.EnterpriseAvailable(),
		ActiveCategory:  enterpriseLibCategories[p.activeCatIdx].cat,
		SearchQuery:     p.searchQuery,
		Items:           items,
		SelectedKey:     p.selectedKey,
		LastVerifiedSHA: p.lastVerifiedSHA,
		IntegrityError:  p.integrityError,
		LastInserted:    p.lastInserted,
		Busy:            p.busy.Load(),
		StatusMsg:       p.statusMsg,
		StatusTone:      p.statusTone,
	}
}

// FilteredItems returns items matching the current search query.
func (p *EnterpriseLibraryPanel) FilteredItems() []coresrv.OrgLibraryEntry {
	snap := p.Snapshot()
	q := strings.ToLower(strings.TrimSpace(snap.SearchQuery))
	if q == "" {
		return snap.Items
	}
	out := make([]coresrv.OrgLibraryEntry, 0, len(snap.Items))
	for _, it := range snap.Items {
		if strings.Contains(strings.ToLower(it.Name), q) ||
			strings.Contains(strings.ToLower(it.Slug), q) ||
			strings.Contains(strings.ToLower(string(it.Category)), q) ||
			strings.Contains(strings.ToLower(it.Standard), q) {
			out = append(out, it)
		}
	}
	return out
}

func (p *EnterpriseLibraryPanel) setStatus(msg string, tone components.Tone) {
	p.mu.Lock()
	p.statusMsg = msg
	p.statusTone = tone
	p.mu.Unlock()
	if p.ctrl != nil {
		p.ctrl.MarkDirty(app.DirtyLayout)
	}
}

// RefreshLibrary fetches versioned items from Collab Server for the selected category.
func (p *EnterpriseLibraryPanel) RefreshLibrary(ctx context.Context, cat coresrv.LibraryCategory) ([]coresrv.OrgLibraryEntry, error) {
	if p.ctrl == nil || !p.ctrl.EnterpriseAvailable() {
		p.setStatus("Collab Server not connected (Solo/Pro offline mode)", components.ToneNeutral)
		return nil, app.ErrEnterpriseNotConnected
	}
	items, err := p.ctrl.ListOrgLibraryItems(ctx, cat)
	if err != nil {
		p.setStatus("Library refresh failed: "+err.Error(), components.ToneCritical)
		return nil, err
	}
	p.mu.Lock()
	p.items = items
	if len(items) > 0 {
		found := false
		for _, it := range items {
			if libraryItemKey(it) == p.selectedKey {
				found = true
				break
			}
		}
		if !found {
			p.selectedKey = libraryItemKey(items[0])
		}
	}
	p.statusMsg = fmt.Sprintf("Loaded %d org library item(s)", len(items))
	p.statusTone = components.ToneNominal
	p.mu.Unlock()
	p.ctrl.MarkDirty(app.DirtyLayout)
	return items, nil
}

// FetchAndInsert downloads a pinned library item, verifies its SHA-256 digest client-side,
// and inserts it into the active project via Controller's Undo-safe commit path.
func (p *EnterpriseLibraryPanel) FetchAndInsert(ctx context.Context, cat coresrv.LibraryCategory, slug, version string) (string, error) {
	if p.ctrl == nil || !p.ctrl.EnterpriseAvailable() {
		return "", app.ErrEnterpriseNotConnected
	}
	entry, err := p.ctrl.FetchOrgLibraryItem(ctx, cat, slug, version)
	if err != nil {
		p.mu.Lock()
		p.integrityError = err.Error()
		p.statusMsg = "SHA-256 fetch/verify rejected: " + err.Error()
		p.statusTone = components.ToneCritical
		p.mu.Unlock()
		p.ctrl.MarkDirty(app.DirtyLayout)
		return "", err
	}
	desc, err := p.ctrl.InsertOrgLibraryItemUndoable(entry)
	if err != nil {
		p.setStatus("Insert failed: "+err.Error(), components.ToneCritical)
		return "", err
	}
	p.mu.Lock()
	p.lastVerifiedSHA = entry.SHA256
	p.integrityError = ""
	p.lastInserted = desc
	p.statusMsg = fmt.Sprintf("SHA-256 verified & inserted: %s (Undo-safe)", desc)
	p.statusTone = components.ToneNominal
	p.mu.Unlock()
	p.ctrl.LogConsole("ORGLIB", "%s (sha256 %.16s)", desc, entry.SHA256)
	p.ctrl.PushToast(appbase.ToastSuccess, desc, 3*time.Second)
	p.ctrl.MarkDirty(app.DirtyLayout)
	return desc, nil
}

// LayoutModal renders the floating Liquid Glass V4 modal when open.
func (p *EnterpriseLibraryPanel) LayoutModal(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	return layoutEnterpriseModalShell(
		gtx, th, &p.open, &p.backdropClk, &p.cardClk, &p.closeClk,
		"Org Component & Airfoil Library",
		unit.Dp(760), unit.Dp(600),
		func(gtx layout.Context) layout.Dimensions {
			return p.layoutContent(gtx, th)
		},
	)
}

// Layout implements dock.Panel.
func (p *EnterpriseLibraryPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	if th == nil {
		return layout.Dimensions{}
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.DockHeader(gtx, th, "Org Component & Airfoil Library", func(gtx layout.Context) layout.Dimensions {
				return components.ToolButton(gtx, th, &p.btnRefresh, "Refresh", false, func() {
					p.mu.RLock()
					cat := enterpriseLibCategories[p.activeCatIdx].cat
					p.mu.RUnlock()
					p.runAsync(func(ctx context.Context) { _, _ = p.RefreshLibrary(ctx, cat) })
				})
			})
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.UniformInset(unit.Dp(8)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return p.layoutContent(gtx, th)
			})
		}),
	)
}

func (p *EnterpriseLibraryPanel) layoutContent(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	snap := p.Snapshot()
	if !snap.Connected {
		return layoutEnterpriseOfflineCard(
			gtx, th,
			"Optional Org Component & Airfoil Library Not Connected",
			"Connect to an Enterprise Collab Server (-server http://host:port) to browse SHA-256 verified company .dat airfoils, motors, batteries, materials, and ASME Y14.5 / ISO 128 templates. Local Solo and Pro libraries remain 100% available.",
		)
	}

	if q := strings.TrimSpace(p.edSearch.Text()); q != snap.SearchQuery {
		p.SetSearchQuery(q)
	}
	filtered := p.FilteredItems()
	var selectedItem *coresrv.OrgLibraryEntry
	for i := range filtered {
		if libraryItemKey(filtered[i]) == snap.SelectedKey {
			selectedItem = &filtered[i]
			break
		}
	}
	if selectedItem == nil && len(filtered) > 0 {
		selectedItem = &filtered[0]
	}

	clicks := make([]*widget.Clickable, len(enterpriseLibCategories))
	labels := make([]string, len(enterpriseLibCategories))
	active := make([]bool, len(enterpriseLibCategories))
	p.mu.RLock()
	curIdx := p.activeCatIdx
	p.mu.RUnlock()
	for i, c := range enterpriseLibCategories {
		clicks[i] = &p.catClicks[i]
		labels[i] = c.label
		active[i] = i == curIdx
	}

	rows := []layout.Widget{
		func(gtx layout.Context) layout.Dimensions {
			return layoutEnterpriseStatusBanner(gtx, th, snap.StatusMsg, snap.StatusTone)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.SegmentedStrip(gtx, th, clicks, labels, active, gtx.Dp(unit.Dp(26)), func(idx int) {
				p.mu.Lock()
				p.activeCatIdx = idx
				cat := enterpriseLibCategories[idx].cat
				p.mu.Unlock()
				p.runAsync(func(ctx context.Context) { _, _ = p.RefreshLibrary(ctx, cat) })
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.TextInput(gtx, th, &p.edSearch, "Search airfoils, motors, batteries, materials, templates...")
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, fmt.Sprintf("Versioned Org Catalog (%d)", len(filtered)), true, nil)
		},
		func(gtx layout.Context) layout.Dimensions {
			if len(filtered) == 0 {
				lbl := components.Label(th, "No matching library entries. Click Refresh or clear your search filter.")
				lbl.TextSize = unit.Sp(12)
				lbl.Color = th.Pal.TextMuted
				return lbl.Layout(gtx, th)
			}
			cgtx := gtx
			cgtx.Constraints.Max.Y = gtx.Dp(unit.Dp(200))
			return p.itemList.Layout(cgtx, len(filtered), func(gtx layout.Context, idx int) layout.Dimensions {
				it := filtered[idx]
				keyStr := libraryItemKey(it)
				clk := p.rowClicks[keyStr]
				if clk == nil {
					clk = new(widget.Clickable)
					p.rowClicks[keyStr] = clk
				}
				if clk.Clicked(gtx) {
					p.mu.Lock()
					p.selectedKey = keyStr
					p.mu.Unlock()
				}
				isSel := selectedItem != nil && libraryItemKey(*selectedItem) == keyStr
				return components.SelectableListRow(gtx, th, clk, components.SelectableListRowOpts{
					Selected: isSel,
					HeightDp: unit.Dp(28),
				}, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							lbl := components.Label(th, fmt.Sprintf("%s  v%s", it.Name, it.Version))
							lbl.TextSize = unit.Sp(12)
							return lbl.Layout(gtx, th)
						}),
						layout.Flexed(1, layout.Spacer{}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return components.Badge(gtx, th, strings.ToUpper(string(it.Category)), components.ToneAccent)
						}),
					)
				})
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			if selectedItem == nil {
				return layout.Dimensions{}
			}
			sel := *selectedItem
			return components.TonalCard(gtx, th, layout.UniformInset(unit.Dp(10)), func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.PropRowText(gtx, th, "Selected Item", fmt.Sprintf("%s (%s@%s)", sel.Name, sel.Slug, sel.Version), false)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.PropRowText(gtx, th, "SHA-256 Digest", shortHex24(sel.SHA256), true)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.PropRowText(gtx, th, "Published By", sel.PublishedBy, false)
					}),
					layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								if snap.IntegrityError != "" {
									return components.Badge(gtx, th, "SHA-256 MISMATCH", components.ToneCritical)
								}
								if snap.LastVerifiedSHA != "" && snap.LastVerifiedSHA == sel.SHA256 {
									return components.Badge(gtx, th, "SHA-256 VERIFIED", components.ToneNominal)
								}
								return components.Badge(gtx, th, "VERIFY ON INSERT", components.ToneNeutral)
							}),
							layout.Flexed(1, layout.Spacer{}.Layout),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return components.ToolButton(gtx, th, &p.btnInsert, "Insert into Project (Undo-Safe)", true, func() {
									p.runAsync(func(ctx context.Context) {
										_, _ = p.FetchAndInsert(ctx, sel.Category, sel.Slug, sel.Version)
									})
								})
							}),
						)
					}),
				)
			})
		},
	}

	return p.scrollList.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
		return layout.Inset{Bottom: unit.Dp(6)}.Layout(gtx, rows[i])
	})
}
