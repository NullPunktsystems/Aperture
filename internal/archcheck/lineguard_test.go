package archcheck_test

import (
	"testing"

	"github.com/NullPunktsystems/Gongjang-core/pkg/archguard"
)

func TestLineGuardStrict1000(t *testing.T) {
	cfg := archguard.DefaultConfig()
	cfg.MaxLines = 1000
	cfg.Budget = nil

	violations, err := archguard.CheckDir(repoRoot(t), cfg)
	if err != nil {
		t.Fatalf("archguard.CheckDir: %v", err)
	}
	if len(violations) > 0 {
		t.Fatalf("source files exceed 1,000-line hard cap:\n%s", archguard.FormatViolations(violations))
	}
}
