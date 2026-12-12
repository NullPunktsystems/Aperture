package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/NullPunktsystems/Gongjang-core/pkg/userplugin"
)

func runPluginCLI(ctx context.Context, args []string) {
	if len(args) == 0 {
		fatalf("plugin subcommand required: list | inspect | scaffold | run | enable | disable")
	}
	sub := args[0]
	rest := args[1:]

	fs := flag.NewFlagSet("plugin "+sub, flag.ExitOnError)
	dir := fs.String("dir", "", "Optional extra plugin root directory")
	allowRPC := fs.Bool("allow-exec-rpc", false, "Allow opt-in out-of-process exec-rpc plugins")
	runtimeKind := fs.String("runtime", string(userplugin.RuntimeScript), "Scaffold runtime (script|json-pack|exec-rpc)")
	name := fs.String("name", "", "Scaffold plugin display name")
	author := fs.String("author", "Aperture User", "Scaffold plugin author")
	desc := fs.String("desc", "Custom Aperture user plugin", "Scaffold plugin description")
	_ = fs.Parse(rest)

	roots := userplugin.DefaultPluginRoots(".")
	if strings.TrimSpace(*dir) != "" {
		roots = append([]string{*dir}, roots...)
	}
	mgr := userplugin.NewManager(userplugin.ManagerConfig{
		AppID:        "aperture",
		Roots:        roots,
		AllowExecRPC: *allowRPC,
	})
	if err := mgr.Discover(); err != nil {
		fatalf("discover plugins: %v", err)
	}

	pos := fs.Args()
	printJSON := func(v any) {
		raw, err := json.MarshalIndent(v, "", "  ")
		if err != nil {
			fatalf("encode json: %v", err)
		}
		fmt.Println(string(raw))
	}

	switch sub {
	case "list":
		printJSON(map[string]any{
			"count":   len(mgr.List()),
			"plugins": mgr.List(),
		})

	case "inspect":
		if len(pos) < 1 {
			fatalf("usage: aperture-cli plugin inspect <plugin-id>")
		}
		rec, ok := mgr.Get(pos[0])
		if !ok {
			fatalf("plugin %q not found", pos[0])
		}
		audit, _ := mgr.AuditPermissions(pos[0])
		printJSON(map[string]any{"plugin": rec, "audit": audit})

	case "scaffold":
		if len(pos) < 1 {
			fatalf("usage: aperture-cli plugin scaffold <plugin-id> [--dir path] [--runtime script|json-pack|exec-rpc]")
		}
		targetDir := strings.TrimSpace(*dir)
		if targetDir == "" && len(roots) > 0 {
			targetDir = roots[len(roots)-1]
		}
		if targetDir == "" {
			targetDir = ".nullpunkt/plugins"
		}
		pDir, err := mgr.Scaffold(targetDir, userplugin.ScaffoldSpec{
			ID:          pos[0],
			Name:        *name,
			Author:      *author,
			Description: *desc,
			Apps:        []string{"aperture"},
			Runtime:     userplugin.RuntimeKind(*runtimeKind),
		})
		if err != nil {
			fatalf("scaffold plugin: %v", err)
		}
		printJSON(map[string]any{"ok": true, "id": pos[0], "dir": pDir})

	case "run":
		if len(pos) < 2 {
			fatalf("usage: aperture-cli plugin run <plugin-id> <command-id>")
		}
		res, err := mgr.RunCommand(ctx, pos[0], pos[1], json.RawMessage(`{}`), nil)
		if err != nil {
			fatalf("run plugin %s/%s: %v", pos[0], pos[1], err)
		}
		printJSON(res)

	case "enable":
		if len(pos) < 1 {
			fatalf("usage: aperture-cli plugin enable <plugin-id>")
		}
		if err := mgr.Enable(pos[0]); err != nil {
			fatalf("enable plugin %s: %v", pos[0], err)
		}
		printJSON(map[string]any{"ok": true, "id": pos[0], "enabled": true})

	case "disable":
		if len(pos) < 1 {
			fatalf("usage: aperture-cli plugin disable <plugin-id>")
		}
		if err := mgr.Disable(pos[0]); err != nil {
			fatalf("disable plugin %s: %v", pos[0], err)
		}
		printJSON(map[string]any{"ok": true, "id": pos[0], "enabled": false})

	default:
		fatalf("unknown plugin subcommand %q (expected list|inspect|scaffold|run|enable|disable)", sub)
	}
	_ = os.Stdout.Sync()
}
