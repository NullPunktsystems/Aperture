package busbridge

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/NullPunktsystems/Gongjang-core/pkg/appmesh"
	"github.com/NullPunktsystems/Gongjang-core/pkg/mechatronics"
)

// LiveMeshOptions configures Aperture's zero-daemon cross-app live mesh node.
type LiveMeshOptions struct {
	SocketPath        string
	RegistryDir       string
	Version           string
	DisableAutoLaunch bool
}

// LiveMesh wraps gongjang-core's zero-daemon appmesh.Node with Aperture's
// cross-app menu contributions, one-click peer launching, and live .np-board
// bidirectional synchronization.
type LiveMesh struct {
	node *appmesh.Node

	mu              sync.RWMutex
	latestBoards    map[string]mechatronics.BoardPackage
	foreignMenus    []appmesh.ResolvedMenu
	onBoardLive     func(mechatronics.BoardPackage)
	onMenusLive     func([]appmesh.ResolvedMenu)
	onAction        func(appmesh.ActionInvocation) (appmesh.ActionResult, error)
	latestHarness   AirframeHarnessPayload
	hasHarness      bool
	lastHarnessHash string
	onHarnessLive   func(AirframeHarnessPayload)
	latestEnv       AirframeEnvPayload
	hasEnv          bool
	onEnvLive       func(AirframeEnvPayload)
	latestHIL       HILTelemetryPayload
	hasHIL          bool
	onHILLive       func(HILTelemetryPayload)
}

// DefaultApertureMenus returns the cross-app menu entries Aperture contributes
// into sibling Nullpunkt apps (such as PCB/electronics or firmware tools).
func DefaultApertureMenus() []appmesh.MenuContribution {
	return []appmesh.MenuContribution{
		{
			ID:           "aperture.open_airframe",
			Label:        "Open in Aperture (3D Airframe)",
			MenuPath:     "Apps",
			TargetAppID:  "aperture",
			Action:       "open_airframe",
			AcceptsTypes: []string{"*"},
			Description:  "Focus or launch Aperture Aerospace IDE",
		},
		{
			ID:           "aperture.iron_bird",
			Label:        "Sync & Run Iron-Bird Bench in Aperture",
			MenuPath:     "Apps",
			TargetAppID:  "aperture",
			Action:       "run_iron_bird",
			AcceptsTypes: []string{"np-board", "controller"},
			Description:  "Hot-sync this board/controller into Aperture and run live 200-1000 Hz coupled flight bench",
		},
	}
}

// JoinLiveMesh connects Aperture to the zero-daemon live cross-app mesh.
// If no other Nullpunkt app is open yet, Aperture silently bootstraps an
// embedded local broker so users never have to run a separate daemon.
func JoinLiveMesh(ctx context.Context, opts LiveMeshOptions) (*LiveMesh, error) {
	ver := strings.TrimSpace(opts.Version)
	if ver == "" {
		ver = "1.0.0"
	}
	node, err := appmesh.Join(ctx, appmesh.Options{
		SocketPath:        opts.SocketPath,
		RegistryDir:       opts.RegistryDir,
		DisableAutoLaunch: opts.DisableAutoLaunch,
		Manifest: appmesh.AppManifest{
			AppID:       "aperture",
			DisplayName: "Aperture Aerospace IDE",
			Version:     ver,
			Domain:      "aerospace",
			Menus:       DefaultApertureMenus(),
		},
	})
	if err != nil {
		return nil, err
	}

	lm := &LiveMesh{
		node:         node,
		latestBoards: map[string]mechatronics.BoardPackage{},
	}

	node.OnAction(func(_ context.Context, inv appmesh.ActionInvocation) (appmesh.ActionResult, error) {
		lm.mu.RLock()
		h := lm.onAction
		lm.mu.RUnlock()
		if h != nil {
			return h(inv)
		}
		return appmesh.ActionResult{
			OK:      true,
			Focused: true,
			Message: fmt.Sprintf("Aperture received %q for %q", inv.Action, inv.TargetID),
		}, nil
	})

	node.OnStateUpdate("np-board", func(upd appmesh.StateUpdate) {
		var bp mechatronics.BoardPackage
		if err := json.Unmarshal(upd.Payload, &bp); err != nil || strings.TrimSpace(bp.ID) == "" {
			return
		}
		lm.mu.Lock()
		lm.latestBoards[bp.ID] = bp
		cb := lm.onBoardLive
		lm.mu.Unlock()
		if cb != nil {
			cb(bp)
		}
	})

	node.OnMenuChange(func(menus []appmesh.ResolvedMenu) {
		lm.mu.Lock()
		lm.foreignMenus = append([]appmesh.ResolvedMenu(nil), menus...)
		cb := lm.onMenusLive
		lm.mu.Unlock()
		if cb != nil {
			cb(menus)
		}
	})

	lm.registerCosimHandlers()

	// Populate initial foreign menu snapshot immediately.
	qctx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	lm.mu.Lock()
	lm.foreignMenus = node.ForeignMenus(qctx, "")
	lm.mu.Unlock()
	cancel()

	return lm, nil
}

// Close leaves the live mesh cleanly (peer apps auto-failover if we were host).
func (lm *LiveMesh) Close() error {
	if lm == nil || lm.node == nil {
		return nil
	}
	return lm.node.Close()
}

// Node returns the underlying gongjang-core appmesh node.
func (lm *LiveMesh) Node() *appmesh.Node {
	if lm == nil {
		return nil
	}
	return lm.node
}

// SetBoardLiveHandler registers a callback triggered immediately when a peer app
// edits a .np-board live (e.g., to rebuild 3D standoffs and invalidate the UI).
func (lm *LiveMesh) SetBoardLiveHandler(fn func(mechatronics.BoardPackage)) {
	if lm == nil {
		return
	}
	lm.mu.Lock()
	lm.onBoardLive = fn
	lm.mu.Unlock()
}

// SetMenusLiveHandler registers a callback fired when sibling apps join/leave.
func (lm *LiveMesh) SetMenusLiveHandler(fn func([]appmesh.ResolvedMenu)) {
	if lm == nil {
		return
	}
	lm.mu.Lock()
	lm.onMenusLive = fn
	lm.mu.Unlock()
}

// SetActionHandler handles incoming cross-app menu invocations targeting Aperture.
func (lm *LiveMesh) SetActionHandler(fn func(appmesh.ActionInvocation) (appmesh.ActionResult, error)) {
	if lm == nil {
		return
	}
	lm.mu.Lock()
	lm.onAction = fn
	lm.mu.Unlock()
}

// ForeignMenus returns the latest cached foreign menu contributions (or queries
// live if acceptType is specific).
func (lm *LiveMesh) ForeignMenus(acceptType string) []appmesh.ResolvedMenu {
	if lm == nil || lm.node == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	menus := lm.node.ForeignMenus(ctx, acceptType)
	if acceptType == "" || acceptType == "*" {
		lm.mu.Lock()
		lm.foreignMenus = append([]appmesh.ResolvedMenu(nil), menus...)
		lm.mu.Unlock()
	}
	return menus
}

// CachedForeignMenus returns the last snapshot without blocking the UI thread.
func (lm *LiveMesh) CachedForeignMenus() []appmesh.ResolvedMenu {
	if lm == nil {
		return nil
	}
	lm.mu.RLock()
	defer lm.mu.RUnlock()
	return append([]appmesh.ResolvedMenu(nil), lm.foreignMenus...)
}

// InvokeForeignMenu opens or focuses the sibling app owning menuID on targetID.
func (lm *LiveMesh) InvokeForeignMenu(ctx context.Context, menuID, targetType, targetID string) (appmesh.ActionResult, error) {
	if lm == nil || lm.node == nil {
		return appmesh.ActionResult{}, fmt.Errorf("busbridge: live mesh not active")
	}
	return lm.node.InvokeMenu(ctx, menuID, appmesh.ActionInvocation{
		TargetType: targetType,
		TargetID:   targetID,
	})
}

// PublishBoardLive broadcasts an updated .np-board from Aperture to sibling apps.
func (lm *LiveMesh) PublishBoardLive(ctx context.Context, bp mechatronics.BoardPackage) error {
	if lm == nil || lm.node == nil {
		return fmt.Errorf("busbridge: live mesh not active")
	}
	_, err := lm.node.PublishState(ctx, "np-board", bp.ID, bp)
	return err
}

// LatestBoard returns the most recently live-synced .np-board by ID.
func (lm *LiveMesh) LatestBoard(id string) (mechatronics.BoardPackage, bool) {
	if lm == nil {
		return mechatronics.BoardPackage{}, false
	}
	lm.mu.RLock()
	defer lm.mu.RUnlock()
	bp, ok := lm.latestBoards[id]
	return bp, ok
}
