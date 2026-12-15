package app

import (
	"time"

	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/appbase"
)

// EditHistory returns Aperture's bounded undo/redo edit label timeline backed by
// Gongjang-core/pkg/ui/appbase.History.
func (c *Controller) EditHistory() *appbase.History[string] {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.editHistory == nil {
		c.editHistory = appbase.NewHistory("initial", "Initial State", appbase.WithMaxCapacity[string](128))
	}
	return c.editHistory
}

// ToastQueue returns Aperture's expiring status notification queue backed by
// Gongjang-core/pkg/ui/appbase.ToastQueue.
func (c *Controller) ToastQueue() *appbase.ToastQueue {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.toasts == nil {
		c.toasts = appbase.NewToastQueue(5)
	}
	return c.toasts
}

// PushToast enqueues an expiring toast notification and marks the layout dirty.
func (c *Controller) PushToast(sev appbase.ToastSeverity, msg string, ttl time.Duration) uint64 {
	q := c.ToastQueue()
	if q == nil {
		return 0
	}
	id := q.Push(sev, msg, ttl)
	c.MarkDirty(DirtyLayout)
	return id
}

// ActiveToasts returns all non-expired toast notifications.
func (c *Controller) ActiveToasts() []appbase.Toast {
	q := c.ToastQueue()
	if q == nil {
		return nil
	}
	return q.Active()
}

// DismissToast removes a toast notification by ID and marks layout dirty.
func (c *Controller) DismissToast(id uint64) {
	q := c.ToastQueue()
	if q == nil {
		return
	}
	q.Dismiss(id)
	c.MarkDirty(DirtyLayout)
}

// LoadUserPreferences loads persisted Aperture workstation preferences via appbase.
func LoadUserPreferences(path string) (appbase.Preferences, error) {
	return appbase.LoadPreferences(path)
}

// SaveUserPreferences atomically saves Aperture workstation preferences via appbase.
func SaveUserPreferences(path string, prefs appbase.Preferences) error {
	return appbase.SavePreferences(path, prefs)
}
