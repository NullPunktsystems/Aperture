package panels

import (
	"context"
	"time"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	coresrv "github.com/NullPunktsystems/Gongjang-core/pkg/server"
	srvclient "github.com/NullPunktsystems/Gongjang-core/pkg/server/client"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/appbase"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	coreent "github.com/NullPunktsystems/Gongjang-core/pkg/ui/enterprise"
)

// Enterprise panel type aliases backed by Gongjang-core/pkg/ui/enterprise.
type (
	EnterpriseReviewsPanel    = coreent.ReviewsPanel
	EnterpriseReviewsSnapshot = coreent.ReviewsSnapshot
	EnterpriseSignOffPanel    = coreent.SignOffPanel
	EnterpriseSignOffSnapshot = coreent.SignOffSnapshot
	SignOffBadgeState         = coreent.SignOffBadgeState
	EnterpriseLibraryPanel    = coreent.LibraryPanel
	EnterpriseLibrarySnapshot = coreent.LibrarySnapshot
)

const (
	SignOffBadgeUnsigned = coreent.SignOffBadgeUnsigned
	SignOffBadgeVerified = coreent.SignOffBadgeVerified
	SignOffBadgeTampered = coreent.SignOffBadgeTampered
)

var apertureEnterpriseLibCategories = []coreent.LibraryCategoryTab{
	{Label: "All", Category: ""},
	{Label: "Airfoil", Category: coresrv.LibraryCategoryAirfoil},
	{Label: "Motor", Category: coresrv.LibraryCategoryMotor},
	{Label: "Battery", Category: coresrv.LibraryCategoryBattery},
	{Label: "Material", Category: coresrv.LibraryCategoryMaterial},
	{Label: "Template", Category: coresrv.LibraryCategoryDrawingTemplate},
}

func newEnterpriseHostHooks(ctrl *app.Controller) coreent.HostHooks {
	return coreent.HostHooks{
		AppName:                  "Aperture",
		LibraryTitle:             "Org Component & Airfoil Library",
		LibrarySearchPlaceholder: "Search airfoils, motors, batteries, materials, templates...",
		BranchPlaceholder:        "Source branch (e.g. feat/wing-sweep)",
		LibraryCategories:        apertureEnterpriseLibCategories,
		Client: func() *srvclient.EnterpriseClient {
			if ctrl == nil || !ctrl.EnterpriseAvailable() {
				return nil
			}
			return srvclient.NewEnterpriseClient(
				ctrl.ServerClient.Client,
				srvclient.WithProjectIDResolver(ctrl.EnterpriseProjectID),
			)
		},
		MarkDirty: func() {
			if ctrl != nil {
				ctrl.MarkDirty(app.DirtyLayout)
			}
		},
		Log: func(cat, format string, args ...any) {
			if ctrl != nil {
				ctrl.LogConsole(cat, format, args...)
			}
		},
		PushToast: func(sev appbase.ToastSeverity, msg string, dur time.Duration) {
			if ctrl != nil {
				ctrl.PushToast(sev, msg, dur)
			}
		},
		ComputeActiveBundleDigests: func(ctx context.Context) (*srvclient.SignOffDigestBundle, error) {
			if ctrl == nil {
				return nil, srvclient.ErrNotConnected
			}
			b, err := ctrl.ComputeActiveBundleDigests(ctx)
			if err != nil || b == nil {
				return nil, err
			}
			return &srvclient.SignOffDigestBundle{
				ProjectID:    b.ProjectID,
				Revision:     b.Revision,
				StepSHA256:   b.StepSHA256,
				TDPSHA256:    b.TDPSHA256,
				BundleSHA256: b.BundleSHA256,
				StepBytes:    b.StepBytes,
				TDPBytes:     b.TDPBytes,
			}, nil
		},
		InsertLibraryEntry: func(entry *coresrv.OrgLibraryEntry) (string, error) {
			if ctrl == nil {
				return "", srvclient.ErrNotConnected
			}
			return ctrl.InsertOrgLibraryItemUndoable(entry)
		},
	}
}

// RegisterEnterprisePanels mounts the optional Enterprise Collab desktop panels into reg.
func RegisterEnterprisePanels(reg map[dock.PanelID]dock.Panel, ctrl *app.Controller) {
	coreent.RegisterPanels(reg, newEnterpriseHostHooks(ctrl))
}

// NewEnterpriseReviewsPanel constructs the Collab RBAC Reviews & Audit Log panel/modal.
func NewEnterpriseReviewsPanel(ctrl *app.Controller) *EnterpriseReviewsPanel {
	return coreent.NewReviewsPanel(newEnterpriseHostHooks(ctrl))
}

// NewEnterpriseSignOffPanel constructs the Cryptographic Design Sign-Off panel/modal.
func NewEnterpriseSignOffPanel(ctrl *app.Controller) *EnterpriseSignOffPanel {
	return coreent.NewSignOffPanel(newEnterpriseHostHooks(ctrl))
}

// NewEnterpriseLibraryPanel constructs the Org Component & Airfoil Library Browser panel/modal.
func NewEnterpriseLibraryPanel(ctrl *app.Controller) *EnterpriseLibraryPanel {
	return coreent.NewLibraryPanel(newEnterpriseHostHooks(ctrl))
}
