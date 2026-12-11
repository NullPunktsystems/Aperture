package app

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/Ingeniumware/gongjang-core/pkg/discordrpc"
)

type discordRPCState struct {
	mu           sync.Mutex
	mgr          *discordrpc.Manager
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

// InitDiscordRPC initializes the non-blocking Discord Rich Presence manager
// with NullPunkt multi-app suite coordination.
func (c *Controller) InitDiscordRPC(enabled bool, extraOpts ...discordrpc.Option) {
	if c == nil {
		return
	}
	opts := make([]discordrpc.Option, 0, 2+len(extraOpts))
	opts = append(opts,
		discordrpc.WithEnabled(enabled),
		discordrpc.WithSuiteCoordination(discordrpc.SuiteConfig{
			AppName:       "Aperture",
			SuiteClientID: discordrpc.AppIDNullpunktSuite,
		}),
	)
	opts = append(opts, extraOpts...)

	mgr := discordrpc.NewManager(discordrpc.AppIDAperture, opts...)

	c.discord.mu.Lock()
	old := c.discord.mgr
	c.discord.mgr = mgr
	c.discord.sessionStart = time.Now()
	c.discord.lastDetails = ""
	c.discord.lastState = ""
	c.discord.lastProject = ""
	c.discord.mu.Unlock()

	if old != nil {
		_ = old.Close()
	}
	c.SyncDiscordPresence()
}

// SetDiscordRPCEnabled toggles Discord Rich Presence at runtime.
func (c *Controller) SetDiscordRPCEnabled(enabled bool) {
	if c == nil {
		return
	}
	c.discord.mu.Lock()
	mgr := c.discord.mgr
	c.discord.mu.Unlock()
	if mgr != nil {
		mgr.SetEnabled(enabled)
		if enabled {
			c.SyncDiscordPresence()
		}
	}
}

// DiscordRPCEnabled reports whether Discord Rich Presence is currently enabled.
func (c *Controller) DiscordRPCEnabled() bool {
	if c == nil {
		return false
	}
	c.discord.mu.Lock()
	mgr := c.discord.mgr
	c.discord.mu.Unlock()
	if mgr == nil {
		return false
	}
	return mgr.Enabled()
}

// CloseDiscordRPC shuts down the Discord Rich Presence IPC manager cleanly.
func (c *Controller) CloseDiscordRPC() {
	if c == nil {
		return
	}
	c.discord.mu.Lock()
	mgr := c.discord.mgr
	c.discord.mgr = nil
	c.discord.mu.Unlock()
	if mgr != nil {
		_ = mgr.Close()
	}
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

// SyncDiscordPresence pushes updated presence to the Discord IPC manager
// only when the formatted Details, State, or Project have changed.
func (c *Controller) SyncDiscordPresence() {
	if c == nil {
		return
	}
	c.discord.mu.Lock()
	mgr := c.discord.mgr
	c.discord.mu.Unlock()
	if mgr == nil || !mgr.Enabled() {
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
	mgr = c.discord.mgr
	c.discord.mu.Unlock()

	if changed && mgr != nil {
		mgr.SetActivity(act)
	}
}
