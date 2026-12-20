// Command aperture-mcp runs the Aperture Model Context Protocol (MCP 2025-03-26)
// server in either Headless Standalone Mode or Live IDE Attached Mode over stdio
// or Streamable HTTP/SSE.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/mcp"
	"github.com/NullPunktsystems/Aperture/pkg/mcp/livebackend"
	"github.com/NullPunktsystems/Gongjang-core/pkg/mcpcore/uiplay"
	"github.com/NullPunktsystems/Gongjang-core/pkg/userplugin"
)

func main() {
	// Strictly route all logs to stderr so stdio JSON-RPC stdout is never polluted.
	log.SetOutput(os.Stderr)
	log.SetFlags(log.LstdFlags | log.Lmicroseconds)
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {

	var (
		useStdio  = flag.Bool("stdio", true, "Serve MCP over newline-delimited stdio")
		httpAddr  = flag.String("http", "", "Serve Streamable HTTP/SSE on address (e.g. 127.0.0.1:8765); disables stdio")
		authToken = flag.String("auth-token", os.Getenv("APERTURE_MCP_TOKEN"), "Bearer auth token for Streamable HTTP transport")
		attachIDE = flag.Bool("attach-ide", false, "Attach to a running Aperture Native IDE via Unix domain socket")
		ideSocket = flag.String("socket", "", "Explicit IDE Unix socket path (auto-discovered if empty)")
		project   = flag.String("project", "", "Optional .aperture project directory to open at startup")
		maxJobs   = flag.Int("max-jobs", 4, "Maximum concurrent async compute jobs")
		humanMode  = flag.Bool("human-mode", false, "Enable Human-Interaction MCP Usability Testing Mode (ide_human_interact / ide_human_usability_audit)")
		uiIPC      = flag.String("ui-ipc", "", "Optional live Aperture IDE Unix socket path to register real-user GUI playtest MCP tools (ui_*)")
		enablePlug  = flag.Bool("plugins", false, "Enable User Plugin Platform MCP tools (plugins_*)")
		pluginsDir  = flag.String("plugins-dir", "", "Optional extra user plugins directory (implies --plugins)")
		licensePath = flag.String("license", "", "Optional explicit path to .nplic offline license file")
	)
	flag.Parse()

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
				return fmt.Errorf("aperture-mcp: %w", err)
			}
		}
		resolvedIDESock = sock
		log.Printf("aperture-mcp: attaching to Aperture IDE at %s", sock)
		backend = mcp.NewIDEAttachedBackendWithBase(sock, livebackend.New())
	} else {
		hb := livebackend.New()
		if *project != "" {
			if _, err := hb.OpenProject(ctx, *project); err != nil {
				return fmt.Errorf("aperture-mcp: open project %s: %w", *project, err)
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
	defer srv.Shutdown() //syubil:ignore SYUBIL031 reason="mcp.Server.Shutdown has no error return"

	uiPlaySock := *uiIPC
	if uiPlaySock == "" && *attachIDE && *humanMode {
		uiPlaySock = resolvedIDESock
	}
	if uiPlaySock != "" {
		if err := srv.RegisterUIPlayTools(uiplay.NewIPCDriver(uiPlaySock)); err != nil {
			return fmt.Errorf("aperture-mcp: register uiplay tools: %w", err)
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
			return fmt.Errorf("aperture-mcp: register plugin tools: %w", err)
		}
		log.Printf("aperture-mcp: registered 7 user plugin MCP tools (%d discovered)", len(mgr.List()))
	}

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
			if err := httpSrv.Shutdown(shCtx); err != nil {
				log.Printf("aperture-mcp: http shutdown: %v", err)
			}
		}()
		log.Printf("aperture-mcp: listening on http://%s/mcp (mode=%s)", *httpAddr, backend.Mode())
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			return fmt.Errorf("aperture-mcp: http server error: %w", err)
		}
		return nil
	}

	if *useStdio {
		tr := mcp.NewStdioTransport(os.Stdin, os.Stdout)
		if err := tr.Serve(ctx, srv); err != nil && err != context.Canceled {
			return fmt.Errorf("aperture-mcp: stdio error: %w", err)
		}
	}
	return nil
}
