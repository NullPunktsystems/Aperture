package tdp

import (
	"testing"

	"github.com/cinderflaer/aperture/pkg/blueprint/standards"
)

func TestBuildDeterministicZIPRejectsZipSlipAndManifestInjection(t *testing.T) {
	badKeys := []string{
		"../evil.txt",
		"a/../../evil.txt",
		"/etc/passwd",
		"foo\\bar.txt",
		"01_CAD/part.step\n0000000000000000000000000000000000000000000000000000000000000000  fake.txt",
		"01_CAD/part\r.step",
		"01_CAD/part\x00.step",
		"00_MANIFEST/TDP_MANIFEST.json",
		"00_MANIFEST/SHA256SUMS.txt",
		"00_MANIFEST",
		"",
		".",
	}

	for _, k := range badKeys {
		_, err := BuildDeterministicZIP("ac-1", "rev-1", "prov-1", standards.ReleasePreliminary, 0, 0, map[string][]byte{
			k: []byte("payload"),
		}, nil)
		if err == nil {
			t.Errorf("BuildDeterministicZIP accepted unsafe key %q", k)
		}
	}

	// Valid payload must still succeed.
	res, err := BuildDeterministicZIP("ac-1", "rev-1", "prov-1", standards.ReleasePreliminary, 0, 0, map[string][]byte{
		"01_CAD/wing.step": []byte("ISO-10303-21;"),
	}, nil)
	if err != nil {
		t.Fatalf("valid BuildDeterministicZIP failed: %v", err)
	}
	if len(res.ArchiveBytes) == 0 || res.Manifest.FileCount != 1 {
		t.Fatalf("unexpected bundle result: len=%d count=%d", len(res.ArchiveBytes), res.Manifest.FileCount)
	}
}
