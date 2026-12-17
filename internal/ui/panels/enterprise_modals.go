package panels

import (
	"context"
	"errors"
	"fmt"
	"image"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	coresrv "github.com/NullPunktsystems/Gongjang-core/pkg/server"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/appbase"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

const enterpriseCallTimeout = 15 * time.Second

// RegisterEnterprisePanels mounts the optional Enterprise Collab desktop panels
// (#156-#158) into the shared dock registry so Stage 2 menus and narrow layouts
// can open them on demand without impacting Solo/Pro offline workflows:
//   - "enterprise_reviews": Collab RBAC, Approval Reviews & Audit Log (#156)
//   - "enterprise_signoff": Cryptographic Design Sign-Off (#157)
//   - "enterprise_library": Org Component & Airfoil Library Browser (#158)
func RegisterEnterprisePanels(reg map[dock.PanelID]dock.Panel, ctrl *app.Controller) {
	if reg == nil {
		return
	}
	reg["enterprise_reviews"] = NewEnterpriseReviewsPanel(ctrl)
	reg["enterprise_signoff"] = NewEnterpriseSignOffPanel(ctrl)
	reg["enterprise_library"] = NewEnterpriseLibraryPanel(ctrl)
}

// enterpriseModalBase provides shared modal open/close/toggle state and single-flight
// async dispatch for optional Enterprise desktop modals (#156-#158).
type enterpriseModalBase struct {
	ctrl        *app.Controller
	open        atomic.Bool
	backdropClk widget.Clickable
	cardClk     widget.Clickable
	closeClk    widget.Clickable
	busy        atomic.Bool
}

// Open shows the panel as a floating Liquid Glass V4 modal.
func (b *enterpriseModalBase) Open() {
	b.open.Store(true)
	if b.ctrl != nil {
		b.ctrl.MarkDirty(app.DirtyLayout)
	}
}

// Close hides the floating modal.
func (b *enterpriseModalBase) Close() {
	b.open.Store(false)
	if b.ctrl != nil {
		b.ctrl.MarkDirty(app.DirtyLayout)
	}
}

// Toggle toggles modal visibility.
func (b *enterpriseModalBase) Toggle() {
	if b.open.Load() {
		b.Close()
		return
	}
	b.Open()
}

// IsOpen reports whether the floating modal is visible.
func (b *enterpriseModalBase) IsOpen() bool { return b.open.Load() }

func (b *enterpriseModalBase) runAsync(fn func(ctx context.Context)) {
	if !b.busy.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer func() {
			b.busy.Store(false)
			if b.ctrl != nil {
				b.ctrl.MarkDirty(app.DirtyLayout)
			}
		}()
		ctx, cancel := context.WithTimeout(context.Background(), enterpriseCallTimeout)
		defer cancel()
		fn(ctx)
	}()
}

// enterpriseModalShell renders a centered Liquid Glass V4 floating modal dialog
// using Gongjang-core primitives only (zero allocations when closed, Escape closes).
func layoutEnterpriseModalShell(
	gtx layout.Context,
	th *theme.Theme,
	open *atomic.Bool,
	backdropClk *widget.Clickable,
	cardClk *widget.Clickable,
	closeClk *widget.Clickable,
	title string,
	maxWdp, maxHdp unit.Dp,
	body layout.Widget,
) layout.Dimensions {
	if th == nil || open == nil || !open.Load() {
		return layout.Dimensions{}
	}
	for {
		ev, ok := gtx.Event(key.Filter{Name: key.NameEscape})
		if !ok {
			break
		}
		if ke, ok := ev.(key.Event); ok && ke.State == key.Press {
			open.Store(false)
			return layout.Dimensions{}
		}
	}
	if backdropClk.Clicked(gtx) {
		open.Store(false)
		return layout.Dimensions{}
	}
	for cardClk.Clicked(gtx) {
	}

	return layout.Stack{Alignment: layout.Center}.Layout(gtx,
		layout.Expanded(func(gtx layout.Context) layout.Dimensions {
			return backdropClk.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				sz := gtx.Constraints.Max
				paint.FillShape(gtx.Ops, th.Pal.GlassShadow, clip.Rect{Max: sz}.Op())
				return layout.Dimensions{Size: sz}
			})
		}),
		layout.Stacked(func(gtx layout.Context) layout.Dimensions {
			return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				maxW := gtx.Dp(maxWdp)
				maxH := gtx.Dp(maxHdp)
				margin := gtx.Dp(unit.Dp(32))
				if availW := gtx.Constraints.Max.X - margin; availW > 0 && availW < maxW {
					maxW = availW
				}
				if availH := gtx.Constraints.Max.Y - margin; availH > 0 && availH < maxH {
					maxH = availH
				}
				cgtx := gtx
				cgtx.Constraints = layout.Exact(image.Pt(maxW, maxH))
				return cardClk.Layout(cgtx, func(gtx layout.Context) layout.Dimensions {
					return components.GlassSurface(gtx, th, components.GlassOpts{
						Elevated: true,
						Padding:  layout.UniformInset(unit.Dp(12)),
					}, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return components.DockHeader(gtx, th, title, func(gtx layout.Context) layout.Dimensions {
									return components.ToolButton(gtx, th, closeClk, "Close", false, func() {
										open.Store(false)
									})
								})
							}),
							layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
							layout.Flexed(1, body),
						)
					})
				})
			})
		}),
	)
}

func layoutEnterpriseOfflineCard(gtx layout.Context, th *theme.Theme, heading, detail string) layout.Dimensions {
	return components.TonalCard(gtx, th, layout.UniformInset(unit.Dp(12)), func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.Badge(gtx, th, "SOLO / PRO OFFLINE", components.ToneNeutral)
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						lbl := components.Label(th, heading)
						lbl.TextSize = unit.Sp(13)
						return lbl.Layout(gtx, th)
					}),
				)
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				lbl := components.Label(th, detail)
				lbl.TextSize = unit.Sp(12)
				lbl.Color = th.Pal.TextSecondary
				return lbl.Layout(gtx, th)
			}),
		)
	})
}

func layoutEnterpriseStatusBanner(gtx layout.Context, th *theme.Theme, msg string, tone components.Tone) layout.Dimensions {
	if strings.TrimSpace(msg) == "" {
		return layout.Dimensions{}
	}
	return components.TonalCard(gtx, th, layout.Inset{Top: unit.Dp(6), Bottom: unit.Dp(6), Left: unit.Dp(10), Right: unit.Dp(10)}, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				tag := "INFO"
				switch tone {
				case components.ToneNominal:
					tag = "OK"
				case components.ToneCaution:
					tag = "WARN"
				case components.ToneCritical:
					tag = "ERROR"
				}
				return components.Badge(gtx, th, tag, tone)
			}),
			layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				lbl := components.Label(th, msg)
				lbl.TextSize = unit.Sp(12)
				return lbl.Layout(gtx, th)
			}),
		)
	})
}

// EnterpriseReviewsSnapshot is a thread-safe readout of #156 RBAC review & audit state.
type EnterpriseReviewsSnapshot struct {
	Connected       bool
	ProjectID       string
	ProtectedMain   bool
	Reviews         []coresrv.ReviewRequest
	SelectedID      string
	AuditEvents     []coresrv.AuditEvent
	AuditChainValid bool
	AuditHeadHash   string
	LastAuditJSON   []byte
	LastAuditCSV    []byte
	Busy            bool
	StatusMsg       string
	StatusTone      components.Tone
}

// EnterpriseReviewsPanel implements the optional Enterprise Collab RBAC,
// Production-Branch Approval Reviews, and Tamper-Evident Audit Log modal/panel (#156).
type EnterpriseReviewsPanel struct {
	enterpriseModalBase

	mu              sync.RWMutex
	projectID       string
	protectedMain   bool
	reviews         []coresrv.ReviewRequest
	selectedID      string
	auditEvents     []coresrv.AuditEvent
	auditChainValid bool
	auditHeadHash   string
	lastAuditJSON   []byte
	lastAuditCSV    []byte
	statusMsg       string
	statusTone      components.Tone

	// UI widgets
	scrollList     widget.List
	reviewList     widget.List
	edSourceBranch widget.Editor
	edTargetBranch widget.Editor
	edTitle        widget.Editor
	edComment      widget.Editor
	btnRefresh     widget.Clickable
	btnToggleProt  widget.Clickable
	btnCreate      widget.Clickable
	btnApprove     widget.Clickable
	btnReject      widget.Clickable
	btnMerge       widget.Clickable
	btnAuditJSON   widget.Clickable
	btnAuditCSV    widget.Clickable
	rowClicks      map[string]*widget.Clickable
}

// NewEnterpriseReviewsPanel constructs the #156 Collab RBAC Reviews & Audit Log panel/modal.
func NewEnterpriseReviewsPanel(ctrl *app.Controller) *EnterpriseReviewsPanel {
	p := &EnterpriseReviewsPanel{
		enterpriseModalBase: enterpriseModalBase{ctrl: ctrl},
		rowClicks:           make(map[string]*widget.Clickable),
	}
	p.scrollList.Axis = layout.Vertical
	p.reviewList.Axis = layout.Vertical
	p.edSourceBranch.SingleLine = true
	p.edTargetBranch.SingleLine = true
	p.edTargetBranch.SetText("main")
	p.edTitle.SingleLine = true
	p.edComment.SingleLine = true
	return p
}

// ID implements dock.Panel.
func (p *EnterpriseReviewsPanel) ID() dock.PanelID { return "enterprise_reviews" }

// Title implements dock.Panel.
func (p *EnterpriseReviewsPanel) Title() string { return "Collab Reviews & Audit" }

// SetProjectID overrides the target Collab Server project ID.
func (p *EnterpriseReviewsPanel) SetProjectID(id string) {
	p.mu.Lock()
	p.projectID = strings.TrimSpace(id)
	p.mu.Unlock()
}

func (p *EnterpriseReviewsPanel) effectiveProjectID() string {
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

// Snapshot returns a thread-safe copy of the panel state.
func (p *EnterpriseReviewsPanel) Snapshot() EnterpriseReviewsSnapshot {
	p.mu.RLock()
	defer p.mu.RUnlock()
	revs := make([]coresrv.ReviewRequest, len(p.reviews))
	copy(revs, p.reviews)
	evs := make([]coresrv.AuditEvent, len(p.auditEvents))
	copy(evs, p.auditEvents)
	return EnterpriseReviewsSnapshot{
		Connected:       p.ctrl != nil && p.ctrl.EnterpriseAvailable(),
		ProjectID:       p.effectiveProjectIDLocked(),
		ProtectedMain:   p.protectedMain,
		Reviews:         revs,
		SelectedID:      p.selectedID,
		AuditEvents:     evs,
		AuditChainValid: p.auditChainValid,
		AuditHeadHash:   p.auditHeadHash,
		LastAuditJSON:   append([]byte(nil), p.lastAuditJSON...),
		LastAuditCSV:    append([]byte(nil), p.lastAuditCSV...),
		Busy:            p.busy.Load(),
		StatusMsg:       p.statusMsg,
		StatusTone:      p.statusTone,
	}
}

func (p *EnterpriseReviewsPanel) effectiveProjectIDLocked() string {
	if p.projectID != "" {
		return p.projectID
	}
	if p.ctrl != nil {
		return p.ctrl.EnterpriseProjectID()
	}
	return "default"
}

func (p *EnterpriseReviewsPanel) setStatus(msg string, tone components.Tone) {
	p.mu.Lock()
	p.statusMsg = msg
	p.statusTone = tone
	p.mu.Unlock()
	if p.ctrl != nil {
		p.ctrl.MarkDirty(app.DirtyLayout)
	}
}

// RefreshReviews fetches branch governance and review requests from the Collab Server.
func (p *EnterpriseReviewsPanel) RefreshReviews(ctx context.Context) error {
	if p.ctrl == nil || !p.ctrl.EnterpriseAvailable() {
		p.setStatus("Collab Server not connected (Solo/Pro offline mode)", components.ToneNeutral)
		return app.ErrEnterpriseNotConnected
	}
	projID := p.effectiveProjectID()
	gov, govErr := p.ctrl.GetProjectGovernance(ctx, projID)
	revs, err := p.ctrl.ListReviews(ctx, projID, "")
	if err != nil {
		p.setStatus("Refresh reviews failed: "+err.Error(), components.ToneCritical)
		return err
	}
	p.mu.Lock()
	if govErr == nil && gov != nil {
		p.protectedMain = gov.ProtectedMain
	}
	p.reviews = revs
	if p.selectedID == "" && len(revs) > 0 {
		p.selectedID = revs[0].ID
	}
	p.statusMsg = fmt.Sprintf("Loaded %d review request(s) for %s", len(revs), projID)
	p.statusTone = components.ToneNominal
	p.mu.Unlock()
	p.ctrl.MarkDirty(app.DirtyLayout)
	return nil
}

// ToggleProtectedMain flips the RBAC protected-main governance setting (Lead-Reviewer/Admin).
func (p *EnterpriseReviewsPanel) ToggleProtectedMain(ctx context.Context, enabled bool) (*coresrv.ProjectGovernanceConfig, error) {
	if p.ctrl == nil || !p.ctrl.EnterpriseAvailable() {
		return nil, app.ErrEnterpriseNotConnected
	}
	projID := p.effectiveProjectID()
	cfg, err := p.ctrl.SetProjectGovernance(ctx, projID, enabled)
	if err != nil {
		p.setStatus("Governance update failed: "+err.Error(), components.ToneCritical)
		return nil, err
	}
	p.mu.Lock()
	p.protectedMain = cfg.ProtectedMain
	p.statusMsg = fmt.Sprintf("Protected main set to %v", cfg.ProtectedMain)
	p.statusTone = components.ToneNominal
	p.mu.Unlock()
	p.ctrl.MarkDirty(app.DirtyLayout)
	return cfg, nil
}

// CreateReview opens a new production-branch review request.
func (p *EnterpriseReviewsPanel) CreateReview(ctx context.Context, req coresrv.CreateReviewRequestInput) (*coresrv.ReviewRequest, error) {
	if p.ctrl == nil || !p.ctrl.EnterpriseAvailable() {
		return nil, app.ErrEnterpriseNotConnected
	}
	projID := p.effectiveProjectID()
	rr, err := p.ctrl.CreateReview(ctx, projID, req)
	if err != nil {
		p.setStatus("Open review failed: "+err.Error(), components.ToneCritical)
		return nil, err
	}
	p.mu.Lock()
	p.reviews = append(p.reviews, *rr)
	p.selectedID = rr.ID
	p.statusMsg = fmt.Sprintf("Opened review %s (%s -> %s)", rr.ID, rr.SourceBranch, rr.TargetBranch)
	p.statusTone = components.ToneNominal
	p.mu.Unlock()
	p.ctrl.LogConsole("ENTERPRISE", "Opened review %s on %s", rr.ID, projID)
	p.ctrl.MarkDirty(app.DirtyLayout)
	return rr, nil
}

// DecideReview submits an approval or rejection decision (Lead-Reviewer/Admin).
func (p *EnterpriseReviewsPanel) DecideReview(ctx context.Context, reviewID, decision, comment string, autoMerge bool) (*coresrv.ReviewRequest, error) {
	if p.ctrl == nil || !p.ctrl.EnterpriseAvailable() {
		return nil, app.ErrEnterpriseNotConnected
	}
	projID := p.effectiveProjectID()
	rr, err := p.ctrl.DecideReview(ctx, projID, reviewID, coresrv.ReviewDecisionInput{
		Decision:  decision,
		Comment:   comment,
		AutoMerge: autoMerge,
	})
	if err != nil {
		p.setStatus("Review decision failed: "+err.Error(), components.ToneCritical)
		return nil, err
	}
	p.upsertReview(*rr)
	p.setStatus(fmt.Sprintf("Review %s marked %s", rr.ID, rr.Status), components.ToneNominal)
	return rr, nil
}

// MergeReview merges an approved review request into its target branch.
func (p *EnterpriseReviewsPanel) MergeReview(ctx context.Context, reviewID string) (*coresrv.ReviewRequest, error) {
	if p.ctrl == nil || !p.ctrl.EnterpriseAvailable() {
		return nil, app.ErrEnterpriseNotConnected
	}
	projID := p.effectiveProjectID()
	rr, err := p.ctrl.MergeApprovedReview(ctx, projID, reviewID)
	if err != nil {
		p.setStatus("Merge review failed: "+err.Error(), components.ToneCritical)
		return nil, err
	}
	p.upsertReview(*rr)
	p.setStatus(fmt.Sprintf("Merged review %s (commit %.10s)", rr.ID, rr.MergeCommitID), components.ToneNominal)
	return rr, nil
}

// FetchAuditLog downloads the audit log in "json" or "csv" format and verifies hash-chain integrity.
func (p *EnterpriseReviewsPanel) FetchAuditLog(ctx context.Context, format string) ([]byte, error) {
	if p.ctrl == nil || !p.ctrl.EnterpriseAvailable() {
		return nil, app.ErrEnterpriseNotConnected
	}
	projID := p.effectiveProjectID()
	raw, env, chainValid, err := p.ctrl.FetchAuditLog(ctx, format, projID)
	if err != nil {
		p.setStatus("Audit export failed: "+err.Error(), components.ToneCritical)
		return nil, err
	}
	p.mu.Lock()
	if strings.EqualFold(strings.TrimSpace(format), "csv") {
		p.lastAuditCSV = append([]byte(nil), raw...)
		p.statusMsg = fmt.Sprintf("Exported CSV audit log (%d bytes)", len(raw))
		p.statusTone = components.ToneNominal
	} else {
		p.lastAuditJSON = append([]byte(nil), raw...)
		if env != nil {
			p.auditEvents = env.Events
			p.auditHeadHash = env.HeadHash
		}
		p.auditChainValid = chainValid
		if chainValid {
			p.statusMsg = fmt.Sprintf("Audit log verified (%d events, chain intact)", len(p.auditEvents))
			p.statusTone = components.ToneNominal
		} else {
			p.statusMsg = "Audit log hash-chain verification FAILED"
			p.statusTone = components.ToneCritical
		}
	}
	p.mu.Unlock()
	p.ctrl.MarkDirty(app.DirtyLayout)
	return raw, nil
}

func (p *EnterpriseReviewsPanel) upsertReview(rr coresrv.ReviewRequest) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for i := range p.reviews {
		if p.reviews[i].ID == rr.ID {
			p.reviews[i] = rr
			return
		}
	}
	p.reviews = append(p.reviews, rr)
}

// LayoutModal renders the floating Liquid Glass V4 modal when open.
func (p *EnterpriseReviewsPanel) LayoutModal(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	return layoutEnterpriseModalShell(
		gtx, th, &p.open, &p.backdropClk, &p.cardClk, &p.closeClk,
		"Collab RBAC, Approval Reviews & Audit Log",
		unit.Dp(760), unit.Dp(600),
		func(gtx layout.Context) layout.Dimensions {
			return p.layoutContent(gtx, th)
		},
	)
}

// Layout implements dock.Panel.
func (p *EnterpriseReviewsPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	if th == nil {
		return layout.Dimensions{}
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.DockHeader(gtx, th, "Collab RBAC Reviews & Audit Log", func(gtx layout.Context) layout.Dimensions {
				return components.ToolButton(gtx, th, &p.btnRefresh, "Refresh", false, func() {
					p.runAsync(func(ctx context.Context) { _ = p.RefreshReviews(ctx) })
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

func (p *EnterpriseReviewsPanel) layoutContent(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	snap := p.Snapshot()
	if !snap.Connected {
		return layoutEnterpriseOfflineCard(
			gtx, th,
			"Optional Enterprise Collab Server Not Connected",
			"Launch Aperture with -server http://host:port to manage RBAC branch protection, Lead-Reviewer approvals, and tamper-evident JSON/CSV audit logs. Local Solo and Pro workflows remain 100% unrestricted.",
		)
	}

	protLabel := "Protected Main: OFF"
	if snap.ProtectedMain {
		protLabel = "Protected Main: ON"
	}

	auditRows := make([][]components.TableCell, 0, len(snap.AuditEvents))
	for _, ev := range snap.AuditEvents {
		tone := components.ToneNominal
		if ev.Outcome == "deny" || ev.Outcome == "error" {
			tone = components.ToneCritical
		}
		auditRows = append(auditRows, []components.TableCell{
			{Text: fmt.Sprintf("#%d", ev.Seq)},
			{Text: ev.ActorID + " (" + ev.ActorRole + ")"},
			{Text: ev.Action},
			{Text: ev.Target},
			{Text: strings.ToUpper(ev.Outcome), IsBadge: true, Tone: tone},
		})
	}

	rows := []layout.Widget{
		func(gtx layout.Context) layout.Dimensions {
			return layoutEnterpriseStatusBanner(gtx, th, snap.StatusMsg, snap.StatusTone)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.TonalCard(gtx, th, layout.UniformInset(unit.Dp(10)), func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return components.PropRowText(gtx, th, "Project Governance", snap.ProjectID, false)
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, &p.btnToggleProt, protLabel, snap.ProtectedMain, func() {
							next := !snap.ProtectedMain
							p.runAsync(func(ctx context.Context) { _, _ = p.ToggleProtectedMain(ctx, next) })
						})
					}),
				)
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, "Open Branch Review Request (Engineer / Lead-Reviewer)", true, nil)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.TonalCard(gtx, th, layout.UniformInset(unit.Dp(10)), func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								return components.TextInput(gtx, th, &p.edSourceBranch, "Source branch (e.g. feat/wing-sweep)")
							}),
							layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
							layout.Flexed(0.6, func(gtx layout.Context) layout.Dimensions {
								return components.TextInput(gtx, th, &p.edTargetBranch, "Target (main)")
							}),
						)
					}),
					layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								return components.TextInput(gtx, th, &p.edTitle, "Review title")
							}),
							layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return components.ToolButton(gtx, th, &p.btnCreate, "Open Review", true, func() {
									req := coresrv.CreateReviewRequestInput{
										SourceBranch: strings.TrimSpace(p.edSourceBranch.Text()),
										TargetBranch: strings.TrimSpace(p.edTargetBranch.Text()),
										Title:        strings.TrimSpace(p.edTitle.Text()),
									}
									p.runAsync(func(ctx context.Context) { _, _ = p.CreateReview(ctx, req) })
								})
							}),
						)
					}),
				)
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, fmt.Sprintf("Review Requests (%d)", len(snap.Reviews)), true, nil)
		},
		func(gtx layout.Context) layout.Dimensions {
			if len(snap.Reviews) == 0 {
				lbl := components.Label(th, "No review requests yet. Open a feature-branch review above.")
				lbl.TextSize = unit.Sp(12)
				lbl.Color = th.Pal.TextMuted
				return lbl.Layout(gtx, th)
			}
			cgtx := gtx
			cgtx.Constraints.Max.Y = gtx.Dp(unit.Dp(180))
			return p.reviewList.Layout(cgtx, len(snap.Reviews), func(gtx layout.Context, idx int) layout.Dimensions {
				rev := snap.Reviews[idx]
				clk := p.rowClicks[rev.ID]
				if clk == nil {
					clk = new(widget.Clickable)
					p.rowClicks[rev.ID] = clk
				}
				if clk.Clicked(gtx) {
					p.mu.Lock()
					p.selectedID = rev.ID
					p.mu.Unlock()
				}
				selected := rev.ID == snap.SelectedID
				tone := components.ToneAccent
				switch rev.Status {
				case coresrv.ReviewStatusApproved, coresrv.ReviewStatusMerged:
					tone = components.ToneNominal
				case coresrv.ReviewStatusRejected:
					tone = components.ToneCritical
				}
				return components.SelectableListRow(gtx, th, clk, components.SelectableListRowOpts{
					Selected: selected,
					HeightDp: unit.Dp(28),
				}, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							lbl := components.Label(th, fmt.Sprintf("%s  %s -> %s  %s", rev.ID, rev.SourceBranch, rev.TargetBranch, rev.Title))
							lbl.TextSize = unit.Sp(12)
							return lbl.Layout(gtx, th)
						}),
						layout.Flexed(1, layout.Spacer{}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return components.Badge(gtx, th, strings.ToUpper(string(rev.Status)), tone)
						}),
					)
				})
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.TonalCard(gtx, th, layout.UniformInset(unit.Dp(8)), func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return components.TextInput(gtx, th, &p.edComment, "Lead-Reviewer decision comment")
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, &p.btnApprove, "Approve", true, func() {
							selID := snap.SelectedID
							cmt := strings.TrimSpace(p.edComment.Text())
							if selID == "" {
								p.setStatus("Select a review request first", components.ToneCaution)
								return
							}
							p.runAsync(func(ctx context.Context) { _, _ = p.DecideReview(ctx, selID, "approved", cmt, false) })
						})
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, &p.btnReject, "Reject", false, func() {
							selID := snap.SelectedID
							cmt := strings.TrimSpace(p.edComment.Text())
							if selID == "" {
								p.setStatus("Select a review request first", components.ToneCaution)
								return
							}
							p.runAsync(func(ctx context.Context) { _, _ = p.DecideReview(ctx, selID, "rejected", cmt, false) })
						})
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, &p.btnMerge, "Merge", false, func() {
							selID := snap.SelectedID
							if selID == "" {
								p.setStatus("Select an approved review first", components.ToneCaution)
								return
							}
							p.runAsync(func(ctx context.Context) {
								if _, err := p.MergeReview(ctx, selID); err == nil && p.ctrl != nil {
									p.ctrl.PushToast(appbase.ToastSuccess, "Merged review "+selID, 3*time.Second)
								}
							})
						})
					}),
				)
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, fmt.Sprintf("Tamper-Evident Audit Log (%d events)", len(snap.AuditEvents)), true, nil)
		},
		func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if len(snap.AuditEvents) == 0 {
						return components.Badge(gtx, th, "NOT LOADED", components.ToneNeutral)
					}
					if snap.AuditChainValid {
						return components.Badge(gtx, th, "HASH CHAIN VALID", components.ToneNominal)
					}
					return components.Badge(gtx, th, "CHAIN TAMPERED", components.ToneCritical)
				}),
				layout.Flexed(1, layout.Spacer{}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return components.ToolButton(gtx, th, &p.btnAuditJSON, "Load JSON", false, func() {
						p.runAsync(func(ctx context.Context) { _, _ = p.FetchAuditLog(ctx, "json") })
					})
				}),
				layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return components.ToolButton(gtx, th, &p.btnAuditCSV, "Export CSV", false, func() {
						p.runAsync(func(ctx context.Context) { _, _ = p.FetchAuditLog(ctx, "csv") })
					})
				}),
			)
		},
		func(gtx layout.Context) layout.Dimensions {
			if len(auditRows) == 0 {
				lbl := components.Label(th, "Click Load JSON or Export CSV to inspect the hash-chained audit ledger.")
				lbl.TextSize = unit.Sp(12)
				lbl.Color = th.Pal.TextMuted
				return lbl.Layout(gtx, th)
			}
			return components.DenseGridTable(gtx, th,
				[]string{"Seq", "Actor", "Action", "Target", "Outcome"},
				[]float32{0.45, 1.25, 1.15, 1.0, 0.7},
				auditRows,
			)
		},
	}

	return p.scrollList.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
		return layout.Inset{Bottom: unit.Dp(6)}.Layout(gtx, rows[i])
	})
}

var _ = errors.New
