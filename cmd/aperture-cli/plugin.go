package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/mcp"
	"github.com/NullPunktsystems/Gongjang-core/pkg/userplugin"
)

func runPluginCLI(ctx context.Context, args []string) {
	if len(args) == 0 {
		fatalf("plugin subcommand required: list | inspect | scaffold | run | enable | disable | hook | set-param")
	}
	sub := args[0]
	rest := args[1:]

	fs := flag.NewFlagSet("plugin "+sub, flag.ExitOnError)
	dir := fs.String("dir", "", "Optional extra plugin root directory")
	allowRPC := fs.Bool("allow-exec-rpc", false, "Allow opt-in out-of-process exec-rpc plugins")
	runtimeKind := fs.String("runtime", string(userplugin.RuntimeScript), "Scaffold runtime (script|json-pack|exec-rpc)")
	preset := fs.String("preset", "", "Optional domain starter preset (aero-check|pcb-drc-hook|material-pack|python-rpc)")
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
	mcp.RegisterDefaultBuiltins(mgr)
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
		params, _ := mgr.GetParams(pos[0])
		printJSON(map[string]any{"plugin": rec, "audit": audit, "params": params})

	case "scaffold":
		if len(pos) < 1 {
			fatalf("usage: aperture-cli plugin scaffold <plugin-id> [--preset aero-check|...] [--dir path] [--runtime script|json-pack|exec-rpc]")
		}
		targetDir := strings.TrimSpace(*dir)
		if targetDir == "" && len(roots) > 0 {
			targetDir = roots[len(roots)-1]
		}
		if targetDir == "" {
			targetDir = ".nullpunkt/plugins"
		}
		var (
			pDir string
			err  error
		)
		if strings.TrimSpace(*preset) != "" {
			pDir, err = mgr.ScaffoldPreset(targetDir, pos[0], *preset)
		} else {
			pDir, err = mgr.Scaffold(targetDir, userplugin.ScaffoldSpec{
				ID:          pos[0],
				Name:        *name,
				Author:      *author,
				Description: *desc,
				Apps:        []string{"aperture"},
				Runtime:     userplugin.RuntimeKind(*runtimeKind),
			})
		}
		if err != nil {
			fatalf("scaffold plugin: %v", err)
		}
		printJSON(map[string]any{"ok": true, "id": pos[0], "preset": *preset, "dir": pDir})

	case "run":
		if len(pos) < 2 {
			fatalf("usage: aperture-cli plugin run <plugin-id> <command-id>")
		}
		res, err := mgr.RunCommand(ctx, pos[0], pos[1], json.RawMessage(`{}`), nil)
		if err != nil {
			fatalf("run plugin %s/%s: %v", pos[0], pos[1], err)
		}
		printJSON(res)

	case "hook":
		if len(pos) < 1 {
			fatalf("usage: aperture-cli plugin hook <event>")
		}
		results, err := mgr.DispatchHook(ctx, userplugin.HookEvent(pos[0]), json.RawMessage(`{}`))
		if err != nil {
			fatalf("dispatch hook %s: %v", pos[0], err)
		}
		printJSON(map[string]any{"event": pos[0], "count": len(results), "results": results})

	case "set-param":
		if len(pos) < 3 {
			fatalf("usage: aperture-cli plugin set-param <plugin-id> <key> <val>")
		}
		var val any = pos[2]
		if b, err := strconv.ParseBool(pos[2]); err == nil {
			val = b
		} else if f, err := strconv.ParseFloat(pos[2], 64); err == nil {
			val = f
		}
		if err := mgr.SetParam(pos[0], pos[1], val); err != nil {
			fatalf("set-param %s.%s: %v", pos[0], pos[1], err)
		}
		params, _ := mgr.GetParams(pos[0])
		printJSON(map[string]any{"ok": true, "id": pos[0], "key": pos[1], "params": params})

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
		fatalf("unknown plugin subcommand %q (expected list|inspect|scaffold|run|enable|disable|hook|set-param)", sub)
	}
	_ = os.Stdout.Sync()
}
