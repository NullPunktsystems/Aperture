package app

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Gongjang-core/pkg/discordrpc"
)

func TestDiscordRPCActivityFormattingAndLifecycle(t *testing.T) {
	ctrl, err := NewControllerWithOptions(nil, ControllerOptions{SkipDefaultBuild: true})
	if err != nil {
		t.Fatalf("NewControllerWithOptions: %v", err)
	}

	// Point socket and presence dir at an isolated temp dir so the test never
	// touches a real Discord client or user runtime directory.
	tmp := t.TempDir()
	ctrl.InitDiscordRPC(true,
		discordrpc.WithSocketPath(filepath.Join(tmp, "nonexistent-discord.sock")),
		discordrpc.WithPresenceDir(filepath.Join(tmp, "presence")),
	)
	defer ctrl.CloseDiscordRPC()

	if !ctrl.DiscordRPCEnabled() {
		t.Fatal("expected Discord RPC enabled after InitDiscordRPC(true)")
	}

	// Start Screen activity.
	ctrl.SetStartScreenOpen(true)
	actStart := ctrl.BuildDiscordActivity()
	if actStart.Details != "Exploring Aperture" || actStart.State != "Project Manager" || actStart.Project != "" {
		t.Fatalf("unexpected Start Screen activity: %+v", actStart)
	}

	// Active CAD aircraft activity.
	ctrl.SetStartScreenOpen(false)
	if err := ctrl.LoadReferenceAircraft("arrow-x1"); err != nil {
		t.Fatalf("LoadReferenceAircraft(arrow-x1): %v", err)
	}
	ctrl.Mode = ModeCAD
	ctrl.SetViewportLayoutMode(ViewModeSingle)
	actCAD := ctrl.BuildDiscordActivity()
	if !strings.HasPrefix(actCAD.Details, "Designing ") {
		t.Fatalf("expected Details to start with 'Designing ', got %q", actCAD.Details)
	}
	if !strings.HasPrefix(actCAD.State, "3D CAD · ") || !strings.HasSuffix(actCAD.State, " Parts") {
		t.Fatalf("expected 3D CAD parts state, got %q", actCAD.State)
	}
	if actCAD.Project == "" {
		t.Fatal("expected non-empty Project name for multi-app suite coordination")
	}

	// Split Cockpit mode.
	ctrl.SetViewportLayoutMode(ViewModeSplitCockpit)
	actCockpit := ctrl.BuildDiscordActivity()
	if actCockpit.State != "Cockpit & 28V Systems" {
		t.Fatalf("expected Cockpit & 28V Systems, got %q", actCockpit.State)
	}
	ctrl.SetViewportLayoutMode(ViewModeSingle)

	// Flight Test mode.
	ctrl.Mode = ModeFlightFBW
	ctrl.LatestTelem.Mach = 0.85
	ctrl.AeroMach = 0.85
	actFlight := ctrl.BuildDiscordActivity()
	if actFlight.State != "Flight Test · M0.85" {
		t.Fatalf("expected Flight Test · M0.85, got %q", actFlight.State)
	}

	// Blueprints, Aero, Stealth modes.
	cases := []struct {
		mode EngineeringMode
		want string
	}{
		{ModeBlueprint, "Blueprints · MIL-DTL-31000B"},
		{ModeAero, "Aerodynamics"},
		{ModeStealthRadar, "Stealth RCS"},
	}
	for _, tc := range cases {
		ctrl.Mode = tc.mode
		got := ctrl.BuildDiscordActivity().State
		if got != tc.want {
			t.Errorf("mode %v: got %q, want %q", tc.mode, got, tc.want)
		}
	}

	// Runtime toggle & clean close.
	ctrl.SyncDiscordPresence()
	ctrl.SetDiscordRPCEnabled(false)
	if ctrl.DiscordRPCEnabled() {
		t.Fatal("expected Discord RPC disabled after SetDiscordRPCEnabled(false)")
	}
	ctrl.CloseDiscordRPC()
	ctrl.CloseDiscordRPC() // idempotent
}
