package airfoil

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSecurity_SEC_APT_002_SeligDatSizeCap(t *testing.T) {
	p := filepath.Join(t.TempDir(), "oversized.dat")
	big := make([]byte, MaxSeligDatFileBytes+1024)
	for i := range big {
		big[i] = ' '
	}
	if err := os.WriteFile(p, big, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ImportSeligDatFromPath(p); err == nil {
		t.Fatalf("expected oversized .dat file (> %d bytes) to be rejected", MaxSeligDatFileBytes)
	}
}
