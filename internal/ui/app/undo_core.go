package app

import (
	"errors"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/kinematics"
)

// Undo reverts the last committed model or hardware mutation and refreshes live physics.
func (c *Controller) Undo() error {
	_, _, err := c.undoInternal(false)
	return err
}

func (c *Controller) undoInternal(allowB5 bool) (editRecord, bool, error) {
	c.mu.Lock()
	n := len(c.undoStack)
	if allowB5 && n == 0 {
		c.mu.Unlock()
		return editRecord{}, false, errors.New("app: nothing to undo")
	}
	if n > 0 && c.undoStack[n-1].kind == editKindB5 {
		if allowB5 {
			top := c.undoStack[n-1]
			c.undoStack = c.undoStack[:n-1]
			c.redoStack = append(c.redoStack, top)
			c.currentRev = top.beforeRev
			c.mu.Unlock()
			return top, true, nil
		}
		// Legacy Undo() reverts the latest model/hardware mutation without deadlocking on B5 entries.
		idx := n - 1
		for idx >= 0 && c.undoStack[idx].kind == editKindB5 {
			idx--
		}
		if idx >= 0 {
			rec := c.undoStack[idx]
			c.undoStack = append(c.undoStack[:idx], c.undoStack[idx+1:]...)
			if rec.kind == editKindHardware {
				c.redoStack = append(c.redoStack, rec)
				c.currentRev = rec.beforeRev
				c.LiveHardware = rec.hwBefore.Clone()
				c.setSingleSelectionLocked(0, rec.selBefore)
				c.mu.Unlock()
				c.refreshHardwareCoupling(c.Store.Snapshot())
				return rec, false, nil
			}
			isCombined := rec.kind == editKindCombined
			c.mu.Unlock()
			cur, err := c.Store.Undo()
			if err != nil {
				c.mu.Lock()
				c.undoStack = append(c.undoStack, editRecord{})
				copy(c.undoStack[idx+1:], c.undoStack[idx:])
				c.undoStack[idx] = rec
				c.mu.Unlock()
				return editRecord{}, false, err
			}
			c.mu.Lock()
			c.previewModel = nil
			c.previewHardware = nil
			c.previewBaseScene = nil
			c.redoStack = append(c.redoStack, rec)
			c.currentRev = rec.beforeRev
			if isCombined && rec.hwBefore != nil {
				c.LiveHardware = rec.hwBefore.Clone()
			}
			if cur != nil && len(cur.Geometry.Fuselages) > 0 {
				fIdx := 0
				if sel := int(c.SelectedComp); sel >= 1 && sel <= len(cur.Geometry.Fuselages) {
					fIdx = sel - 1
				}
				nSta := len(cur.Geometry.Fuselages[fIdx].Sections)
				if nSta == 0 {
					c.ActiveStation = 0
				} else if c.ActiveStation >= nSta {
					c.ActiveStation = nSta - 1
				} else if c.ActiveStation < 0 {
					c.ActiveStation = 0
				}
			}
			c.physicsGen.Add(1)
			c.mu.Unlock()
			c.updateFastHardwareCoupling(cur)
			c.RebuildScene()
			c.ScheduleBackgroundRefresh(150 * time.Millisecond)
			c.MarkDirty(DirtyLayout | DirtySceneGeom | DirtySceneAero | DirtyCharts)
			return rec, false, nil
		}
	}
	if n > 0 && c.undoStack[n-1].kind == editKindHardware {
		rec := c.undoStack[n-1]
		c.undoStack = c.undoStack[:n-1]
		c.redoStack = append(c.redoStack, rec)
		c.currentRev = rec.beforeRev
		c.LiveHardware = rec.hwBefore.Clone()
		c.setSingleSelectionLocked(0, rec.selBefore)
		c.mu.Unlock()
		c.refreshHardwareCoupling(c.Store.Snapshot())
		return rec, false, nil
	}
	isCombined := n > 0 && c.undoStack[n-1].kind == editKindCombined
	hasModelRec := n > 0 && (c.undoStack[n-1].kind == editKindModel || isCombined)
	var popped editRecord
	if hasModelRec {
		popped = c.undoStack[n-1]
		c.undoStack = c.undoStack[:n-1]
	}
	c.mu.Unlock()

	cur, err := c.Store.Undo()
	if err != nil {
		if hasModelRec {
			c.mu.Lock()
			c.undoStack = append(c.undoStack, popped)
			c.mu.Unlock()
		}
		return editRecord{}, false, err
	}
	c.mu.Lock()
	c.previewModel = nil
	c.previewHardware = nil
	c.previewBaseScene = nil
	if hasModelRec {
		c.redoStack = append(c.redoStack, popped)
		c.currentRev = popped.beforeRev
	} else {
		c.advanceRevLocked()
	}
	if isCombined && popped.hwBefore != nil {
		c.LiveHardware = popped.hwBefore.Clone()
	}
	if cur != nil && len(cur.Geometry.Fuselages) > 0 {
		fIdx := 0
		if sel := int(c.SelectedComp); sel >= 1 && sel <= len(cur.Geometry.Fuselages) {
			fIdx = sel - 1
		}
		nSta := len(cur.Geometry.Fuselages[fIdx].Sections)
		if nSta == 0 {
			c.ActiveStation = 0
		} else if c.ActiveStation >= nSta {
			c.ActiveStation = nSta - 1
		} else if c.ActiveStation < 0 {
			c.ActiveStation = 0
		}
	}
	c.LiveRig = kinematics.DefaultRigForModel(cur)
	c.physicsGen.Add(1)
	c.mu.Unlock()
	c.updateFastHardwareCoupling(cur)
	c.RebuildScene()
	c.MarkDirty(DirtyLayout | DirtySceneGeom | DirtyCharts)
	c.ScheduleBackgroundRefresh(120 * time.Millisecond)
	return popped, false, nil
}

// Redo reapplies the last undone model or hardware mutation and schedules background physics refresh.
func (c *Controller) Redo() error {
	_, _, err := c.redoInternal(false)
	return err
}

func (c *Controller) redoInternal(allowB5 bool) (editRecord, bool, error) {
	c.mu.Lock()
	n := len(c.redoStack)
	if allowB5 && n == 0 {
		c.mu.Unlock()
		return editRecord{}, false, errors.New("app: nothing to redo")
	}
	if n > 0 && c.redoStack[n-1].kind == editKindB5 {
		if !allowB5 {
			c.mu.Unlock()
			return editRecord{}, false, errors.New("app: top redo step requires RedoAny")
		}
		top := c.redoStack[n-1]
		c.redoStack = c.redoStack[:n-1]
		c.undoStack = append(c.undoStack, top)
		c.trimUndoStackLocked()
		c.currentRev = top.afterRev
		c.mu.Unlock()
		return top, true, nil
	}
	if n > 0 && c.redoStack[n-1].kind == editKindHardware {
		rec := c.redoStack[n-1]
		c.redoStack = c.redoStack[:n-1]
		c.undoStack = append(c.undoStack, rec)
		c.currentRev = rec.afterRev
		c.LiveHardware = rec.hwAfter.Clone()
		c.setSingleSelectionLocked(0, rec.selAfter)
		c.mu.Unlock()
		c.refreshHardwareCoupling(c.Store.Snapshot())
		return rec, false, nil
	}
	isCombined := n > 0 && c.redoStack[n-1].kind == editKindCombined
	hasModelRec := n > 0 && (c.redoStack[n-1].kind == editKindModel || isCombined)
	var popped editRecord
	if hasModelRec {
		popped = c.redoStack[n-1]
		c.redoStack = c.redoStack[:n-1]
	}
	c.mu.Unlock()

	cur, err := c.Store.Redo()
	if err != nil {
		if hasModelRec {
			c.mu.Lock()
			c.redoStack = append(c.redoStack, popped)
			c.mu.Unlock()
		}
		return editRecord{}, false, err
	}
	c.mu.Lock()
	c.previewModel = nil
	c.previewHardware = nil
	c.previewBaseScene = nil
	if hasModelRec {
		c.undoStack = append(c.undoStack, popped)
		c.currentRev = popped.afterRev
	} else {
		c.advanceRevLocked()
	}
	if isCombined && popped.hwAfter != nil {
		c.LiveHardware = popped.hwAfter.Clone()
	}
	if cur != nil && len(cur.Geometry.Fuselages) > 0 {
		fIdx := 0
		if sel := int(c.SelectedComp); sel >= 1 && sel <= len(cur.Geometry.Fuselages) {
			fIdx = sel - 1
		}
		nSta := len(cur.Geometry.Fuselages[fIdx].Sections)
		if nSta == 0 {
			c.ActiveStation = 0
		} else if c.ActiveStation >= nSta {
			c.ActiveStation = nSta - 1
		} else if c.ActiveStation < 0 {
			c.ActiveStation = 0
		}
	}
	c.LiveRig = kinematics.DefaultRigForModel(cur)
	c.physicsGen.Add(1)
	c.mu.Unlock()
	c.updateFastHardwareCoupling(cur)
	c.RebuildScene()
	c.MarkDirty(DirtyLayout | DirtySceneGeom | DirtyCharts)
	c.ScheduleBackgroundRefresh(120 * time.Millisecond)
	return popped, false, nil
}
