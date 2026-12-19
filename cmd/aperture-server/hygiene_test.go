package main

import (
	"os"
	"strings"
	"testing"
)

func TestApertureServerMainHasZeroFighterPresetLeaks(t *testing.T) {
	raw, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatalf("read main.go: %v", err)
	}
	src := strings.ToLower(string(raw))
	for _, banned := range []string{"5thgen", "f16"} {
		if strings.Contains(src, banned) {
			t.Fatalf("cmd/aperture-server/main.go must not contain fighter preset reference %q", banned)
		}
	}
}
