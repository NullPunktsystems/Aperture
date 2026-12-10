// Command aerosym-mcp runs the AeroSym Model Context Protocol (MCP 2025-03-26)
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

	"github.com/cinderflaer/aerosym/pkg/mcp"
	"github.com/cinderflaer/aerosym/pkg/mcp/livebackend"
)

func main() {
	// Strictly route all logs to stderr so stdio JSON-RPC stdout is never polluted.
	log.SetOutput(os.Stderr)
	log.SetFlags(log.LstdFlags | log.Lmicroseconds)

	var (
		useStdio  = flag.Bool("stdio", true, "Serve MCP over newline-delimited stdio")
		httpAddr  = flag.String("http", "", "Serve Streamable HTTP/SSE on address (e.g. 127.0.0.1:8765); disables stdio")
		authToken = flag.String("auth-token", os.Getenv("AEROSYM_MCP_TOKEN"), "Bearer auth token for Streamable HTTP transport")
		attachIDE = flag.Bool("attach-ide", false, "Attach to a running AeroSym Native IDE via Unix domain socket")
		ideSocket = flag.String("socket", "", "Explicit IDE Unix socket path (auto-discovered if empty)")
		project   = flag.String("project", "", "Optional .aerosym project directory to open at startup")
		maxJobs   = flag.Int("max-jobs", 4, "Maximum concurrent async compute jobs")
	)
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var backend mcp.EngineBackend
	if *attachIDE {
		sock := *ideSocket
		if sock == "" {
			var err error
			sock, err = mcp.DiscoverIDESocket()
			if err != nil {
				log.Fatalf("aerosym-mcp: %v", err)
			}
		}
		log.Printf("aerosym-mcp: attaching to AeroSym IDE at %s", sock)
		backend = mcp.NewIDEAttachedBackend(sock)
	} else {
		hb := livebackend.New()
		if *project != "" {
			if _, err := hb.OpenProject(ctx, *project); err != nil {
				log.Fatalf("aerosym-mcp: open project %s: %v", *project, err)
			}
			log.Printf("aerosym-mcp: opened project %s", *project)
		}
		backend = hb
	}

	budget := mcp.DefaultBudgetConfig()
	budget.MaxConcurrentJobs = *maxJobs

	srv := mcp.NewServer(mcp.ServerConfig{
		Name:    "aerosym-mcp",
		Version: "1.0.0",
		Backend: backend,
		Budget:  budget,
	})
	defer srv.Shutdown()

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
		log.Printf("aerosym-mcp: listening on http://%s/mcp (mode=%s)", *httpAddr, backend.Mode())
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("aerosym-mcp: http server error: %v", err)
		}
		return
	}

	if *useStdio {
		tr := mcp.NewStdioTransport(os.Stdin, os.Stdout)
		if err := tr.Serve(ctx, srv); err != nil && err != context.Canceled {
			fmt.Fprintf(os.Stderr, "aerosym-mcp: stdio error: %v\n", err)
			os.Exit(1)
		}
	}
}
