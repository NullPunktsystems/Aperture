package app

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/NullPunktsystems/Gongjang-core/pkg/discordrpc"
)

type discordRPCState struct {
	mu           sync.Mutex
	sessionStart time.Time
	lastDetails  string
	lastState    string
	lastProject  string
}

// DiscordRPCDisabledByEnv reports whether APERTURE_NO_DISCORD_RPC disables
// Discord Rich Presence via environment variable.
func DiscordRPCDisabledByEnv() bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv("APERTURE_NO_DISCORD_RPC")))
	return v == "1" || v == "true" || v == "yes" || v == "on"
}

// InitDiscordRPC configures Discord Rich Presence on Controller.Runtime using
// manifest.Discord (with Nullpunkt multi-app suite coordination).
func (c *Controller) InitDiscordRPC(enabled bool, extraOpts ...discordrpc.Option) {
	if c == nil {
		return
	}
	var m = c.Runtime.Manifest
	c.discord.mu.Lock()
	c.discord.sessionStart = time.Now()
	c.discord.mu.Unlock()
	c.ConfigureRuntime(m, enabled, extraOpts...)
	c.SyncDiscordPresence()
}

// SetDiscordRPCEnabled toggles Discord Rich Presence at runtime.
func (c *Controller) SetDiscordRPCEnabled(enabled bool) {
	if c == nil || c.Runtime == nil {
		return
	}
	c.Runtime.SetDiscordEnabled(enabled)
	if enabled {
		c.SyncDiscordPresence()
	}
}

// DiscordRPCEnabled reports whether Discord Rich Presence is currently enabled.
func (c *Controller) DiscordRPCEnabled() bool {
	if c == nil || c.Runtime == nil {
		return false
	}
	return c.Runtime.DiscordEnabled()
}

// CloseDiscordRPC shuts down the Runtime's Discord Rich Presence IPC manager cleanly.
func (c *Controller) CloseDiscordRPC() {
	if c == nil || c.Runtime == nil {
		return
	}
	_ = c.Runtime.Close()
}

// BuildDiscordActivity constructs the current Discord Rich Presence payload
// from Aperture's active aircraft, workspace mode, and flight/cockpit state.
func (c *Controller) BuildDiscordActivity() discordrpc.Activity {
	c.discord.mu.Lock()
	start := c.discord.sessionStart
	c.discord.mu.Unlock()
	if start.IsZero() {
		start = time.Now()
	}
	ts := &discordrpc.Timestamps{Start: start.Unix()}

	if c == nil || c.IsStartScreenOpen() {
		return discordrpc.Activity{
			Details:    "Exploring Aperture",
			State:      "Project Manager",
			Timestamps: ts,
		}
	}

	c.mu.RLock()
	mode := c.Mode
	vpMode := c.Viewport.LayoutMode
	showHUD := c.Viewport.ShowFlightHUD
	liveFly := c.LiveFly.Initialized
	flyMach := c.LatestTelem.Mach
	aeroMach := c.AeroMach
	var hwCount int
	if c.LiveHardware != nil {
		hwCount = len(c.LiveHardware.Items)
	}
	st := c.Store
	c.mu.RUnlock()

	aircraftName := "Custom Aircraft"
	partCount := hwCount
	if st != nil {
		if m := st.Snapshot(); m != nil {
			if name := strings.TrimSpace(m.Meta.Name); name != "" {
				aircraftName = name
			} else if id := strings.TrimSpace(m.Meta.ID); id != "" {
				aircraftName = id
			}
			partCount += len(m.Geometry.Fuselages) + len(m.Geometry.Wings) + len(m.Geometry.Nacelles)
		}
	}

	details := "Designing " + aircraftName
	var state string
	switch {
	case vpMode == ViewModeSplitCockpit:
		state = "Cockpit & 28V Systems"
	case mode == ModeFlightFBW || liveFly || showHUD:
		mach := flyMach
		if mach <= 0.01 {
			mach = aeroMach
		}
		if mach <= 0.01 {
			mach = 0.85
		}
		state = fmt.Sprintf("Flight Test · M%.2f", mach)
	case mode == ModeBlueprint:
		state = "Blueprints · MIL-DTL-31000B"
	case mode == ModeAero:
		state = "Aerodynamics"
	case mode == ModeStructProp:
		state = "Structures & Propulsion"
	case mode == ModeStealthRadar:
		state = "Stealth RCS"
	case mode == ModeEvolution:
		state = "Evolutionary Optimizer"
	case mode == ModeAIMCP:
		state = "PLM & AI Copilot"
	default:
		state = fmt.Sprintf("3D CAD · %d Parts", partCount)
	}

	return discordrpc.Activity{
		Details:    details,
		State:      state,
		Project:    aircraftName,
		Timestamps: ts,
	}
}

// SyncDiscordPresence pushes updated presence to Controller.Runtime only when
// the formatted Details, State, or Project have changed.
func (c *Controller) SyncDiscordPresence() {
	if c == nil || c.Runtime == nil || !c.Runtime.DiscordEnabled() {
		return
	}
	act := c.BuildDiscordActivity()

	c.discord.mu.Lock()
	changed := act.Details != c.discord.lastDetails ||
		act.State != c.discord.lastState ||
		act.Project != c.discord.lastProject
	if changed {
		c.discord.lastDetails = act.Details
		c.discord.lastState = act.State
		c.discord.lastProject = act.Project
	}
	c.discord.mu.Unlock()

	if changed {
		c.Runtime.UpdatePresence(act.Details, act.State, act.Project)
	}
}
