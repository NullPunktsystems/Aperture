// Command aperture-server runs Aperture's standalone CGO_ENABLED=0 enterprise
// multi-user HTTP + SSE aerospace engineering backend server.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/server"
	"github.com/NullPunktsystems/Aperture/pkg/storage"
)

func main() {
	if st := storage.HardenProcessMemory(); st.Err != nil {
		log.Printf("aperture-server: process memory hardening warning: %v", st.Err)
	}
	listenAddr := flag.String("listen", ":8443", "TCP listen address (e.g. :8443 or 127.0.0.1:8080)")
	dataDir := flag.String("data", "./aperture-data", "Persistent directory for .aperture project workspaces")
	devUsers := flag.String("dev-users", "", "Comma-separated user specs user:pass:role (e.g. alice:pass:lead,bob:pass:engineer)")
	seedRefs := flag.Bool("seed-refs", true, "Seed built-in reference aircraft (c172, b747, hale, uav)")
	tlsCert := flag.String("tls-cert", "", "Optional TLS certificate PEM path")
	tlsKey := flag.String("tls-key", "", "Optional TLS private key PEM path")
	licensePath := flag.String("license", "", "Path to signed Nullpunkt .nplic license file (Enterprise for hosted; Pro/Enterprise for --local-peer)")
	localPeer := flag.Bool("local-peer", false, "Enable Pro 3-peer local LAN/SSH-tunnel collaboration mode (loopback/LAN bind only; Enterprise-only endpoints disabled)")
	showVersion := flag.Bool("version", false, "Print version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Printf("aperture-server %s (%s/%s, %s)\n", server.ServerVersion, runtime.GOOS, runtime.GOARCH, runtime.Version())
		return
	}

	listenExplicit := false
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "listen" {
			listenExplicit = true
		}
	})

	evalgate.InitFromDiscovery(*licensePath)

	users, err := parseDevUsers(*devUsers)
	if err != nil {
		log.Fatalf("aperture-server: invalid --dev-users: %v", err)
	}

	cfg := buildServerConfig(*listenAddr, listenExplicit, *dataDir, users, *seedRefs, *localPeer, *licensePath)
	srv, err := server.New(cfg)
	if err != nil {
		log.Fatalf("aperture-server: init failed: %v", err)
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	mode := "enterprise"
	if cfg.LocalPeerMode {
		mode = "local-peer"
	}

	errCh := make(chan error, 1)
	go func() {
		log.Printf("aperture-server %s listening on %s (mode=%s, data=%s, users=%d, seed-refs=%v)",
			server.ServerVersion, cfg.ListenAddr, mode, cfg.DataDir, len(users), cfg.SeedRefs)
		errCh <- srv.ListenAndServeTLS(*tlsCert, *tlsKey)
	}()

	select {
	case sig := <-sigCh:
		log.Printf("aperture-server: received %s, shutting down...", sig)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = ctx
		if err := srv.Close(); err != nil {
			log.Printf("aperture-server: shutdown error: %v", err)
		}
	case err := <-errCh:
		if err != nil {
			log.Fatalf("aperture-server: serve error: %v", err)
		}
	}
}

func parseDevUsers(spec string) ([]server.UserSeed, error) {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return nil, nil
	}
	parts := strings.Split(spec, ",")
	out := make([]server.UserSeed, 0, len(parts))
	for _, raw := range parts {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		fields := strings.Split(raw, ":")
		if len(fields) < 2 || len(fields) > 3 {
			return nil, fmt.Errorf("expected username:password[:role], got %q", raw)
		}
		role := server.RoleEngineer
		if len(fields) == 3 && strings.TrimSpace(fields[2]) != "" {
			role = server.Role(strings.ToLower(strings.TrimSpace(fields[2])))
		}
		if !role.IsValid() {
			return nil, fmt.Errorf("invalid role %q for user %q", role, fields[0])
		}
		out = append(out, server.UserSeed{
			Username:    strings.TrimSpace(fields[0]),
			Password:    fields[1],
			DisplayName: strings.TrimSpace(fields[0]),
			Role:        role,
		})
	}
	return out, nil
}

func buildServerConfig(listenAddr string, listenExplicit bool, dataDir string, users []server.UserSeed, seedRefs, localPeer bool, licensePath string) server.Config {
	addr := strings.TrimSpace(listenAddr)
	if localPeer && !listenExplicit && (addr == "" || addr == ":8443") {
		addr = "127.0.0.1:8443"
	}
	return server.Config{
		ListenAddr:     addr,
		DataDir:        dataDir,
		Users:          users,
		SeedRefs:       seedRefs,
		Integrated:     false,
		LocalPeerMode:  localPeer,
		RequireLicense: true,
		LicensePath:    licensePath,
	}
}
