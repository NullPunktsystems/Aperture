package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
)

func TestFreeEvalExportC172AllowedWhilePaidPresetsAndBatchRemainGated(t *testing.T) {
	evalgate.Reset()
	t.Cleanup(evalgate.Reset)
	evalgate.EnforceInTests(true)
	t.Setenv("NULLPUNKT_LICENSE", "")
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	ctx := context.Background()
	tmpDir := t.TempDir()

	// 1. Free-eval unmodified C172 STEP AP242 export must succeed without a Pro license.
	stepOut := filepath.Join(tmpDir, "c172.step")
	var outBuf, errBuf bytes.Buffer
	code := run(ctx, []string{"export", "--ref", "c172", "--format", "step_ap242", "--out", stepOut}, &outBuf, &errBuf)
	if code != 0 {
		t.Fatalf("expected free-eval c172 STEP export to succeed (exit 0), got exit %d; stdout=%s stderr=%s", code, outBuf.String(), errBuf.String())
	}
	info, err := os.Stat(stepOut)
	if err != nil || info.Size() == 0 {
		t.Fatalf("expected non-empty exported STEP file at %s, err=%v", stepOut, err)
	}

	// 2. Non-C172 preset export must stay locked in Free Evaluation Mode.
	outBuf.Reset()
	errBuf.Reset()
	code = run(ctx, []string{"export", "--ref", "b747_100", "--format", "step_ap242", "--out", filepath.Join(tmpDir, "b747.step")}, &outBuf, &errBuf)
	if code == 0 {
		t.Fatalf("expected b747_100 STEP export to be blocked in Free Evaluation Mode")
	}
	if !strings.Contains(errBuf.String(), "license") {
		t.Fatalf("expected license error for b747_100 export, got: %s", errBuf.String())
	}

	// 3. Non-STEP/DXF formats (e.g. csv) on c172 must stay locked in Free Evaluation Mode.
	outBuf.Reset()
	errBuf.Reset()
	code = run(ctx, []string{"export", "--ref", "c172", "--format", "csv", "--out", filepath.Join(tmpDir, "c172.csv")}, &outBuf, &errBuf)
	if code == 0 {
		t.Fatalf("expected csv export to be blocked in Free Evaluation Mode")
	}

	// 4. Other batch subcommands (e.g. optimize) must stay locked in Free Evaluation Mode.
	outBuf.Reset()
	errBuf.Reset()
	code = run(ctx, []string{"optimize", "--ref", "c172"}, &outBuf, &errBuf)
	if code == 0 {
		t.Fatalf("expected optimize subcommand to be blocked in Free Evaluation Mode")
	}
}
