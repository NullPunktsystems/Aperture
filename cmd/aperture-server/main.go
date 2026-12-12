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
	seedRefs := flag.Bool("seed-refs", true, "Seed built-in reference aircraft (c172, b747, f16, hale, 5thgen)")
	tlsCert := flag.String("tls-cert", "", "Optional TLS certificate PEM path")
	tlsKey := flag.String("tls-key", "", "Optional TLS private key PEM path")
	licensePath := flag.String("license", "", "Path to .nplic Enterprise license file (required when --dev-users is empty)")
	showVersion := flag.Bool("version", false, "Print version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Printf("aperture-server %s (%s/%s, %s)\n", server.ServerVersion, runtime.GOOS, runtime.GOARCH, runtime.Version())
		return
	}

	evalgate.InitFromDiscovery(*licensePath)

	users, err := parseDevUsers(*devUsers)
	if err != nil {
		log.Fatalf("aperture-server: invalid --dev-users: %v", err)
	}

	srv, err := server.New(server.Config{
		ListenAddr:     *listenAddr,
		DataDir:        *dataDir,
		Users:          users,
		SeedRefs:       *seedRefs,
		Integrated:     false,
		RequireLicense: strings.TrimSpace(*devUsers) == "",
		LicensePath:    *licensePath,
	})
	if err != nil {
		log.Fatalf("aperture-server: init failed: %v", err)
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	errCh := make(chan error, 1)
	go func() {
		log.Printf("aperture-server %s listening on %s (data=%s, users=%d, seed-refs=%v)",
			server.ServerVersion, *listenAddr, *dataDir, len(users), *seedRefs)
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
