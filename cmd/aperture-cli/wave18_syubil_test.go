package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestWave18SyubilSignoffSymlinkNoFollowRace(t *testing.T) {
	dir := t.TempDir()
	realFile := filepath.Join(dir, "real.step")
	if err := os.WriteFile(realFile, []byte("ISO-10303-21;"), 0o600); err != nil {
		t.Fatal(err)
	}
	linkFile := filepath.Join(dir, "link.step")
	if err := os.Symlink(realFile, linkFile); err != nil {
		t.Skipf("symlinks unsupported: %v", err)
	}

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := sha256FileHex(linkFile); err == nil || !strings.Contains(err.Error(), "symlink") {
				t.Errorf("expected symlink refusal error, got %v", err)
			}
			if h, err := sha256FileHex(realFile); err != nil || len(h) != 64 {
				t.Errorf("expected valid sha256 for regular file, got h=%q err=%v", h, err)
			}
		}()
	}
	wg.Wait()
}

func TestWave18SyubilCISweepGridCap(t *testing.T) {
	machs := make([]string, 400)
	alphas := make([]string, 400)
	for i := range machs {
		machs[i] = fmt.Sprintf("%.4f", 0.10+float64(i)*0.002)
		alphas[i] = fmt.Sprintf("%.4f", -10.0+float64(i)*0.05)
	}
	var stdout, stderr bytes.Buffer
	code := runCISweepCLI(
		context.Background(),
		[]string{
			"--ref", "ref1_ga_c172_navion",
			"--mach", strings.Join(machs, ","),
			"--alpha", strings.Join(alphas, ","),
		},
		nil, true, time.Now,
		&stdout, &stderr,
	)
	if code != 2 {
		t.Fatalf("expected exit code 2 for oversized sweep grid, got %d (stderr=%q)", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "exceeds limit") {
		t.Fatalf("expected limit error in stderr, got %q", stderr.String())
	}
}
