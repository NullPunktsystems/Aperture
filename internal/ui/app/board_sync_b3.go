package app

import (
	"strings"
	"time"

	"github.com/NullPunktsystems/Gongjang-core/pkg/mechatronics"
)

func (c *Controller) isBlankSceneLocked() bool {
	if c == nil {
		return true
	}
	if strings.EqualFold(strings.TrimSpace(c.ActiveRefID), "blank") {
		return true
	}
	if c.Store != nil {
		if m := c.Store.Snapshot(); m != nil && len(m.Geometry.Fuselages) == 0 && len(m.Geometry.Wings) == 0 {
			return true
		}
	}
	return false
}

func (c *Controller) shouldSkipDefaultSyncedBoard() bool {
	return c.isBlankSceneLocked()
}

func (c *Controller) initEmptySyncedBoardLocked() {
	c.SyncedBoard = mechatronics.MountedBoard{}
	c.SyncedStandoffs = nil
	c.BoardSyncSeq = 0
	c.BoardSyncSource = ""
	c.BoardSyncAt = time.Time{}
	c.SyncedBoardMassG = 0
	c.SyncedBoardPowerW = 0
	c.LiveHILBusVoltV = 28.0
	c.LiveHILActuatorAuthority = 1.0
	c.LastBoardSyncSummary = ""
}

func (c *Controller) isBlankDefaultBoardLocked() bool {
	return c.BoardSyncSource == "default" && c.isBlankSceneLocked()
}

// ClearSyncedBoard removes any mounted or auto-defaulted .np-board from the controller.
func (c *Controller) ClearSyncedBoard() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.initEmptySyncedBoardLocked()
	if c.LiveHardware != nil {
		for i := len(c.LiveHardware.Items) - 1; i >= 0; i-- {
			if c.LiveHardware.Items[i].ID == syncedBoardHardwareID {
				c.LiveHardware.Items = append(c.LiveHardware.Items[:i], c.LiveHardware.Items[i+1:]...)
			}
		}
		c.cachedHWValid = false
	}
	c.mu.Unlock()
	c.RebuildScene()
	c.MarkDirty(DirtyLayout | DirtySceneGeom)
}
