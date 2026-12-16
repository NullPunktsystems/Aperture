// Command aperture-mcp runs the Aperture Model Context Protocol (MCP 2025-03-26)
// server in either Headless Standalone Mode or Live IDE Attached Mode over stdio
// or Streamable HTTP/SSE, plus an embedded Code-Mode CLI (`aperture-mcp cli ...`).
package main

import (
	"context"
	"crypto/subtle"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/mcp"
	"github.com/NullPunktsystems/Aperture/pkg/mcp/livebackend"
	codemodecli "github.com/NullPunktsystems/Gongjang-core/pkg/codemode/cli"
	codemodemcp "github.com/NullPunktsystems/Gongjang-core/pkg/codemode/mcp"
	"github.com/NullPunktsystems/Gongjang-core/pkg/mcpcore/uiplay"
	"github.com/NullPunktsystems/Gongjang-core/pkg/userplugin"
)

func main() {
	// Strictly route all logs to stderr so stdio JSON-RPC stdout is never polluted.
	log.SetOutput(os.Stderr)
	log.SetFlags(log.LstdFlags | log.Lmicroseconds)

	// Direct `aperture-mcp cli ...` dispatch before top-level flag.Parse so
	// subcommand flags like `--help` and `--json` pass through untouched.
	if len(os.Args) > 1 && os.Args[1] == "cli" {
		os.Exit(runDirectCLI(os.Args[2:]))
	}

	var (
		useStdio    = flag.Bool("stdio", true, "Serve MCP over newline-delimited stdio")
		httpAddr    = flag.String("http", "", "Serve Streamable HTTP/SSE on address (e.g. 127.0.0.1:8765); disables stdio")
		authToken   = flag.String("auth-token", os.Getenv("APERTURE_MCP_TOKEN"), "Bearer auth token for Streamable HTTP transport")
		modeFlag    = flag.String("mode", string(codemodemcp.ModeClassic), "MCP server mode: classic (default, full catalog) or codemode (3-tool search/execute/info)")
		enablePlan  = flag.Bool("enable-plan", false, "Enable JS-free multi-step plan tool in Code-Mode MCP server")
		readOnly    = flag.Bool("read-only", false, "Block mutating tools and allow only read-only/compute tools")
		attachIDE   = flag.Bool("attach-ide", false, "Attach to a running Aperture Native IDE via Unix domain socket")
		ideSocket   = flag.String("socket", "", "Explicit IDE Unix socket path (auto-discovered if empty)")
		project     = flag.String("project", "", "Optional .aperture project directory to open at startup")
		maxJobs     = flag.Int("max-jobs", 4, "Maximum concurrent async compute jobs")
		humanMode   = flag.Bool("human-mode", false, "Enable Human-Interaction MCP Usability Testing Mode (ide_human_interact / ide_human_usability_audit)")
		uiIPC       = flag.String("ui-ipc", "", "Optional live Aperture IDE Unix socket path to register real-user GUI playtest MCP tools (ui_*)")
		enablePlug  = flag.Bool("plugins", false, "Enable User Plugin Platform MCP tools (plugins_*)")
		pluginsDir  = flag.String("plugins-dir", "", "Optional extra user plugins directory (implies --plugins)")
		licensePath = flag.String("license", "", "Optional explicit path to .nplic offline license file")
	)
	flag.Parse()

	mode, err := parseMode(*modeFlag)
	if err != nil {
		log.Fatalf("aperture-mcp: %v", err)
	}

	licSt := evalgate.InitFromDiscovery(*licensePath)
	log.Printf("aperture-mcp: license status=%s unlocked=%v", licSt.Code, licSt.Unlocked)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var backend mcp.EngineBackend
	var resolvedIDESock string
	if *attachIDE {
		sock := *ideSocket
		if sock == "" {
			var err error
			sock, err = mcp.DiscoverIDESocket()
			if err != nil {
				log.Fatalf("aperture-mcp: %v", err)
			}
		}
		resolvedIDESock = sock
		log.Printf("aperture-mcp: attaching to Aperture IDE at %s", sock)
		backend = mcp.NewIDEAttachedBackendWithBase(sock, livebackend.New())
	} else {
		hb := livebackend.New()
		if *project != "" {
			if _, err := hb.OpenProject(ctx, *project); err != nil {
				log.Fatalf("aperture-mcp: open project %s: %v", *project, err)
			}
			log.Printf("aperture-mcp: opened project %s", *project)
		}
		backend = hb
	}

	budget := mcp.DefaultBudgetConfig()
	budget.MaxConcurrentJobs = *maxJobs

	srv := mcp.NewServer(mcp.ServerConfig{
		Name:      "aperture-mcp",
		Version:   "1.0.0",
		Backend:   backend,
		Budget:    budget,
		HumanMode: *humanMode,
	})
	defer srv.Shutdown()

	uiPlaySock := *uiIPC
	if uiPlaySock == "" && *attachIDE && *humanMode {
		uiPlaySock = resolvedIDESock
	}
	if uiPlaySock != "" {
		if err := srv.RegisterUIPlayTools(uiplay.NewIPCDriver(uiPlaySock)); err != nil {
			log.Fatalf("aperture-mcp: register uiplay tools: %v", err)
		}
		log.Printf("aperture-mcp: registered 9 uiplay GUI tools via IPC %s", uiPlaySock)
	}
	if *enablePlug || *pluginsDir != "" {
		roots := userplugin.DefaultPluginRoots(*project)
		if *pluginsDir != "" {
			roots = append([]string{*pluginsDir}, roots...)
		}
		mgr := userplugin.NewManager(userplugin.ManagerConfig{
			AppID: "aperture",
			Roots: roots,
		})
		_ = mgr.Discover()
		if err := srv.RegisterPluginTools(mgr); err != nil {
			log.Fatalf("aperture-mcp: register plugin tools: %v", err)
		}
		log.Printf("aperture-mcp: registered 7 user plugin MCP tools (%d discovered)", len(mgr.List()))
	}

	if flag.NArg() > 0 && flag.Arg(0) == "cli" {
		runner, err := srv.CodeModeCLIRunner(codemodecli.Config{
			AppName:   "aperture-mcp cli",
			Version:   "1.0.0",
			TierLabel: string(licSt.Code),
			ReadOnly:  *readOnly,
			Stdin:     os.Stdin,
			Stdout:    os.Stdout,
			Stderr:    os.Stderr,
		})
		if err != nil {
			log.Fatalf("aperture-mcp: init cli runner: %v", err)
		}
		os.Exit(runner.Run(ctx, flag.Args()[1:]))
	}

	// Classic mode without --read-only uses the native Aperture MCP transport
	// directly so resources, prompts, and -32001 license RPC codes stay 100%
	// backwards-compatible with existing clients and external V&V oracles.
	if mode == codemodemcp.ModeClassic && !*readOnly {
		if *httpAddr != "" {
			mux := http.NewServeMux()
			mux.Handle("/mcp", mcp.NewHTTPHandler(srv, mcp.HTTPTransportOptions{
				AuthToken: *authToken,
			}))
			httpSrv := &http.Server{
				Addr:              *httpAddr,
				Handler:           mux,
				ReadHeaderTimeout: 10 * time.Second,
			}
			go func() {
				<-ctx.Done()
				shCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				_ = httpSrv.Shutdown(shCtx)
			}()
			log.Printf("aperture-mcp: listening on http://%s/mcp (backend=%s, mode=classic)", *httpAddr, backend.Mode())
			if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
				log.Fatalf("aperture-mcp: http server error: %v", err)
			}
			return
		}
		if *useStdio {
			tr := mcp.NewStdioTransport(os.Stdin, os.Stdout)
			if err := tr.Serve(ctx, srv); err != nil && err != context.Canceled {
				fmt.Fprintf(os.Stderr, "aperture-mcp: stdio error: %v\n", err)
				os.Exit(1)
			}
		}
		return
	}

	cmSrv, err := srv.CodeModeMCPServer(codemodemcp.ServerConfig{
		AppName:           "aperture-mcp",
		Version:           "1.0.0",
		Mode:              mode,
		ReadOnly:          *readOnly,
		TierLabel:         string(licSt.Code),
		ClassicUseAliases: true,
		EnablePlanTool:    *enablePlan,
	})
	if err != nil {
		log.Fatalf("aperture-mcp: init codemode server: %v", err)
	}

	if *httpAddr != "" {
		mux := http.NewServeMux()
		mux.Handle("/mcp", withBearerAuth(cmSrv.HTTPHandler(), *authToken))
		httpSrv := &http.Server{
			Addr:              *httpAddr,
			Handler:           mux,
			ReadHeaderTimeout: 10 * time.Second,
		}
		go func() {
			<-ctx.Done()
			shCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = httpSrv.Shutdown(shCtx)
		}()
		log.Printf("aperture-mcp: listening on http://%s/mcp (backend=%s, mode=%s, read_only=%v)", *httpAddr, backend.Mode(), mode, *readOnly)
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("aperture-mcp: http server error: %v", err)
		}
		return
	}

	if *useStdio {
		if err := cmSrv.ServeStdio(ctx, os.Stdin, os.Stdout); err != nil && err != context.Canceled {
			fmt.Fprintf(os.Stderr, "aperture-mcp: stdio error: %v\n", err)
			os.Exit(1)
		}
	}
}

func runDirectCLI(args []string) int {
	licSt := evalgate.InitFromDiscovery("")
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	srv := mcp.NewServer(mcp.ServerConfig{
		Name:    "aperture-mcp",
		Version: "1.0.0",
		Backend: livebackend.New(),
	})
	defer srv.Shutdown()

	runner, err := srv.CodeModeCLIRunner(codemodecli.Config{
		AppName:   "aperture-mcp cli",
		Version:   "1.0.0",
		TierLabel: string(licSt.Code),
		Stdin:     os.Stdin,
		Stdout:    os.Stdout,
		Stderr:    os.Stderr,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "aperture-mcp: init cli runner: %v\n", err)
		return codemodecli.ExitError
	}
	return runner.Run(ctx, args)
}

func parseMode(raw string) (codemodemcp.Mode, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", string(codemodemcp.ModeCodeMode):
		return codemodemcp.ModeCodeMode, nil
	case string(codemodemcp.ModeClassic):
		return codemodemcp.ModeClassic, nil
	default:
		return "", fmt.Errorf("invalid --mode %q (expected codemode or classic)", raw)
	}
}

func withBearerAuth(next http.Handler, token string) http.Handler {
	token = strings.TrimSpace(token)
	if token == "" {
		return next
	}
	expected := "Bearer " + token
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got := r.Header.Get("Authorization")
		if subtle.ConstantTimeCompare([]byte(got), []byte(expected)) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}
