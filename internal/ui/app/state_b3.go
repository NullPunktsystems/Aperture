package app

import (
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
	"weak"

	"github.com/NullPunktsystems/Aperture/pkg/airframevcs"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/appbase"
)

type b3ControllerState struct {
	mu             sync.RWMutex
	lockedFeatures map[string]bool
}

var (
	b3RegistryMu sync.Mutex
	b3Registry   = make(map[weak.Pointer[Controller]]*b3ControllerState)
)

func cleanupB3State(wp weak.Pointer[Controller]) {
	b3RegistryMu.Lock()
	delete(b3Registry, wp)
	b3RegistryMu.Unlock()
}

func (c *Controller) b3State() *b3ControllerState {
	if c == nil {
		return nil
	}
	wp := weak.Make(c)
	b3RegistryMu.Lock()
	st, ok := b3Registry[wp]
	if !ok {
		st = &b3ControllerState{
			lockedFeatures: make(map[string]bool),
		}
		b3Registry[wp] = st
		runtime.AddCleanup(c, cleanupB3State, wp)
	}
	b3RegistryMu.Unlock()
	return st
}

// IsFeatureLocked reports whether a feature key ("fus:0", "wing:1", "hw:<id>", "pcb:<id>") is locked.
func (c *Controller) IsFeatureLocked(key string) bool {
	st := c.b3State()
	if st == nil || key == "" {
		return false
	}
	st.mu.RLock()
	locked := st.lockedFeatures[key]
	st.mu.RUnlock()
	return locked
}

// SetFeatureLocked sets the lock state for a feature key and rebuilds the scene gizmo state.
func (c *Controller) SetFeatureLocked(key string, locked bool, label string) {
	st := c.b3State()
	if st == nil || key == "" {
		return
	}
	st.mu.Lock()
	if locked {
		st.lockedFeatures[key] = true
	} else {
		delete(st.lockedFeatures, key)
	}
	st.mu.Unlock()
	if label != "" {
		if locked {
			c.LogConsole("TREE", "Locked %s", label)
		} else {
			c.LogConsole("TREE", "Unlocked %s", label)
		}
	}
	c.rebuildSceneSelectionOnly()
	c.MarkDirty(DirtyLayout | DirtySceneGeom)
}

// ToggleFeatureLocked flips the lock state of a feature key and returns the new locked state.
func (c *Controller) ToggleFeatureLocked(key, label string) bool {
	next := !c.IsFeatureLocked(key)
	c.SetFeatureLocked(key, next, label)
	return next
}

// ResetFeatureLocks unlocks all features on this controller.
func (c *Controller) ResetFeatureLocks() {
	st := c.b3State()
	if st == nil {
		return
	}
	st.mu.Lock()
	clear(st.lockedFeatures)
	st.mu.Unlock()
	c.rebuildSceneSelectionOnly()
	c.MarkDirty(DirtyLayout | DirtySceneGeom)
}

// FeatureKeyForComp maps a 1-based 3D airframe ComponentID to its feature tree key ("fus:<i>" or "wing:<i>").
func (c *Controller) FeatureKeyForComp(compID uint32) string {
	if c == nil || compID == 0 {
		return ""
	}
	c.mu.RLock()
	store := c.Store
	c.mu.RUnlock()
	if store == nil {
		return ""
	}
	m := store.Snapshot()
	if m == nil {
		return ""
	}
	sel := int(compID)
	nFus := len(m.Geometry.Fuselages)
	if sel <= nFus {
		return fmt.Sprintf("fus:%d", sel-1)
	}
	wIdx := sel - nFus - 1
	if wIdx >= 0 && wIdx < len(m.Geometry.Wings) {
		return fmt.Sprintf("wing:%d", wIdx)
	}
	return ""
}

// IsCompOrHardwareLocked reports whether a specific airframe component or hardware item is locked.
func (c *Controller) IsCompOrHardwareLocked(compID uint32, hwID string) bool {
	if c == nil {
		return false
	}
	if hwID != "" {
		if strings.HasPrefix(hwID, "pcb:") {
			return c.IsFeatureLocked(hwID)
		}
		return c.IsFeatureLocked("hw:" + hwID)
	}
	if compID > 0 {
		if key := c.FeatureKeyForComp(compID); key != "" {
			return c.IsFeatureLocked(key)
		}
	}
	return false
}

// IsSelectionLocked reports whether any currently selected airframe or hardware part is locked.
func (c *Controller) IsSelectionLocked() bool {
	if c == nil {
		return false
	}
	comps, hws := c.SelectedSnapshots()
	for _, cid := range comps {
		if c.IsCompOrHardwareLocked(cid, "") {
			return true
		}
	}
	for _, id := range hws {
		if c.IsCompOrHardwareLocked(0, id) {
			return true
		}
	}
	return false
}

// DeleteSelectedIfUnlocked deletes the active selection unless any selected part is locked.
func (c *Controller) DeleteSelectedIfUnlocked() bool {
	if c == nil {
		return false
	}
	if c.IsSelectionLocked() {
		c.LogConsole("CAD", "Cannot delete locked part (unlock in Feature Tree first)")
		c.PushToast(appbase.ToastWarning, "Part is locked - unlock in Feature Tree to delete", 3*time.Second)
		return false
	}
	return c.DeleteSelectedComponent()
}

// FeatureKeyForSelection returns the feature tree key and current display label for the primary selection.
func (c *Controller) FeatureKeyForSelection() (key, label string, ok bool) {
	if c == nil || c.Store == nil {
		return "", "", false
	}
	compID, hwID := c.GetSelection()
	if hwID != "" {
		_, hw := c.ModelAndHardwareSnapshot()
		if hw != nil {
			if it := hw.Find(hwID); it != nil {
				return "hw:" + it.ID, it.Name, true
			}
		}
		return "", "", false
	}
	if compID > 0 {
		m := c.Store.Snapshot()
		if m == nil {
			return "", "", false
		}
		sel := int(compID)
		nFus := len(m.Geometry.Fuselages)
		if sel <= nFus {
			f := m.Geometry.Fuselages[sel-1]
			return fmt.Sprintf("fus:%d", sel-1), f.Name, true
		}
		wIdx := sel - nFus - 1
		if wIdx >= 0 && wIdx < len(m.Geometry.Wings) {
			w := m.Geometry.Wings[wIdx]
			return fmt.Sprintf("wing:%d", wIdx), w.Name, true
		}
	}
	return "", "", false
}

// RenameFeature renames a fuselage, wing, or hardware item with full Undo/Redo support.
func (c *Controller) RenameFeature(key, newName string) bool {
	if c == nil || c.Store == nil {
		return false
	}
	trimmed := strings.TrimSpace(newName)
	if trimmed == "" {
		return false
	}
	if c.IsFeatureLocked(key) {
		c.LogConsole("TREE", "Cannot rename locked feature %s", key)
		c.PushToast(appbase.ToastWarning, "Part is locked - unlock in Feature Tree to rename", 3*time.Second)
		return false
	}

	switch {
	case strings.HasPrefix(key, "fus:"):
		idx, err := strconv.Atoi(strings.TrimPrefix(key, "fus:"))
		if err != nil || idx < 0 {
			return false
		}
		cur := c.Store.Snapshot()
		if cur == nil || idx >= len(cur.Geometry.Fuselages) {
			return false
		}
		oldName := cur.Geometry.Fuselages[idx].Name
		if oldName == trimmed {
			return false
		}
		cmd := &model.FuncCommand{
			CmdID: fmt.Sprintf("rename-fus-%d", idx),
			Desc:  fmt.Sprintf("Rename %s -> %s", oldName, trimmed),
			Paths: []string{"geometry.fuselages"},
			DoFn: func(m *model.AircraftModel) error {
				if idx < len(m.Geometry.Fuselages) {
					m.Geometry.Fuselages[idx].Name = trimmed
				}
				return nil
			},
			UndoFn: func(m *model.AircraftModel) error {
				if idx < len(m.Geometry.Fuselages) {
					m.Geometry.Fuselages[idx].Name = oldName
				}
				return nil
			},
		}
		if err := c.CommitEditInteractive(cmd); err != nil {
			return false
		}
		c.RebuildScene()
		c.LogConsole("TREE", "Renamed fuselage %q -> %q", oldName, trimmed)
		return true

	case strings.HasPrefix(key, "wing:"):
		idx, err := strconv.Atoi(strings.TrimPrefix(key, "wing:"))
		if err != nil || idx < 0 {
			return false
		}
		cur := c.Store.Snapshot()
		if cur == nil || idx >= len(cur.Geometry.Wings) {
			return false
		}
		oldName := cur.Geometry.Wings[idx].Name
		if oldName == trimmed {
			return false
		}
		cmd := &model.FuncCommand{
			CmdID: fmt.Sprintf("rename-wing-%d", idx),
			Desc:  fmt.Sprintf("Rename %s -> %s", oldName, trimmed),
			Paths: []string{"geometry.wings"},
			DoFn: func(m *model.AircraftModel) error {
				if idx < len(m.Geometry.Wings) {
					m.Geometry.Wings[idx].Name = trimmed
				}
				return nil
			},
			UndoFn: func(m *model.AircraftModel) error {
				if idx < len(m.Geometry.Wings) {
					m.Geometry.Wings[idx].Name = oldName
				}
				return nil
			},
		}
		if err := c.CommitEditInteractive(cmd); err != nil {
			return false
		}
		c.RebuildScene()
		c.LogConsole("TREE", "Renamed wing %q -> %q", oldName, trimmed)
		return true

	case strings.HasPrefix(key, "hw:"):
		hwID := strings.TrimPrefix(key, "hw:")
		if hwID == "" {
			return false
		}
		ok := c.commitHardwareEdit("Rename Hardware", func(layout *hardware.HardwareLayout) bool {
			if layout == nil {
				return false
			}
			it := layout.Find(hwID)
			if it == nil || it.Name == trimmed {
				return false
			}
			it.Name = trimmed
			return true
		}, nil)
		if ok {
			c.LogConsole("TREE", "Renamed hardware %s -> %q", hwID, trimmed)
		}
		return ok
	}
	return false
}

// IsFeatureIsolated reports whether the specified airframe component or hardware item
// is currently the active Focus/Isolate target.
func (c *Controller) IsFeatureIsolated(compID uint32, hwID string) bool {
	if c == nil {
		return false
	}
	snap := c.FocusSnapshot()
	if !snap.Active || snap.Exiting {
		return false
	}
	if hwID != "" {
		return snap.HardwareID == hwID
	}
	return compID > 0 && snap.CompID == compID
}

// IsolateSelected toggles Part Focus Isolation on the currently selected component or hardware item.
func (c *Controller) IsolateSelected() bool {
	if c == nil {
		return false
	}
	compID, hwID := c.GetSelection()
	if compID == 0 && hwID == "" {
		if c.IsFocusActive() {
			c.UnfocusPart()
			return true
		}
		return false
	}
	label := c.SelectedComponentLabel()
	c.IsolateFeature(compID, hwID, label)
	return true
}

// AddSpatialComment persists a user-authored 3D spatial comment anchored to a part
// and opens the Hardware Git / Comments drawer tab. Rejects blank text.
func (c *Controller) AddSpatialComment(partID string, anchor math3d.Vec3, title, body string) (airframevcs.SpatialComment, bool) {
	if c == nil {
		return airframevcs.SpatialComment{}, false
	}
	title = strings.TrimSpace(title)
	body = strings.TrimSpace(body)
	if title == "" {
		return airframevcs.SpatialComment{}, false
	}
	partID = strings.TrimSpace(partID)
	if partID == "" {
		partID = "airframe_root"
	}
	if body == "" {
		body = title
	}
	store := c.CommentStore()
	added, err := store.AddComment(airframevcs.SpatialComment{
		PartID:    partID,
		AnchorCAD: anchor,
		Author:    "engineer",
		Title:     title,
		Body:      body,
		Severity:  airframevcs.SeverityInfo,
	})
	if err != nil {
		return airframevcs.SpatialComment{}, false
	}
	c.MarkUnsaved()
	c.LogConsole("GIT", "Added spatial comment on %s: %s", partID, title)
	c.OpenBottomDrawerTab(DrawerTabGitComments)
	c.MarkDirty(DirtyLayout)
	return added, true
}

// SpatialCommentsSnapshot returns all persisted spatial comments for this project.
func (c *Controller) SpatialCommentsSnapshot() []airframevcs.SpatialComment {
	if c == nil {
		return nil
	}
	return c.CommentStore().List()
}
