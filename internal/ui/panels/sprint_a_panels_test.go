package panels

import (
	"errors"
	"image"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/NullPunktsystems/santokki/io/input"
	"github.com/NullPunktsystems/santokki/io/key"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/appbase"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/filedialog"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func TestLicenseModalAllowFreeEvaluationAndContinueCallback(t *testing.T) {
	ctrl, err := app.NewControllerWithOptions(nil, app.ControllerOptions{
		SkipDefaultBuild: true,
		AsyncEvoInit:     false,
	})
	if err != nil {
		t.Fatalf("NewControllerWithOptions: %v", err)
	}
	m := NewLicenseModal()
	if !m.modal.AllowFreeEvaluation {
		t.Fatal("expected NewLicenseModal to default AllowFreeEvaluation=true")
	}

	var continued atomic.Int32
	m.SetAllowFreeEvaluation(false)
	if m.modal.AllowFreeEvaluation {
		t.Fatal("expected SetAllowFreeEvaluation(false) to disable free evaluation")
	}
	m.SetAllowFreeEvaluation(true)
	m.SetOnContinueFree(func() {
		continued.Add(1)
	})
	m.SetBlocking(true)
	m.Open()

	th := theme.New()
	var router input.Router
	render := func() {
		var ops op.Ops
		gtx := layout.Context{
			Ops:         &ops,
			Source:      router.Source(),
			Constraints: layout.Exact(image.Pt(1024, 720)),
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		}
		_ = m.Layout(gtx, th, ctrl)
		router.Frame(&ops)
	}
	render()
	router.Queue(key.Event{Name: key.NameEscape, State: key.Press})
	render()

	if m.IsModalOpen() {
		t.Fatal("expected Escape to dismiss ActivationModal when AllowFreeEvaluation=true")
	}
	if got := continued.Load(); got != 1 {
		t.Fatalf("OnContinueFree calls = %d, want 1", got)
	}
}

func TestRenderStudioSaveSnapshotPNGAsyncPicker(t *testing.T) {
	ctrl, err := app.NewControllerWithOptions(nil, app.ControllerOptions{
		SkipDefaultBuild: true,
		AsyncEvoInit:     false,
	})
	if err != nil {
		t.Fatalf("NewControllerWithOptions: %v", err)
	}
	p := NewRenderStudioPanel(ctrl)
	p.renderMu.Lock()
	p.lastImg = image.NewRGBA(image.Rect(0, 0, 8, 8))
	p.renderMu.Unlock()

	origSave := pickSaveFile
	t.Cleanup(func() { pickSaveFile = origSave })

	// 1. Canceled dialog does not write or push error toast.
	doneCancel := make(chan struct{})
	pickSaveFile = func(title, defaultName, filterLabel, pattern string) (string, error) {
		defer close(doneCancel)
		return "", filedialog.ErrCanceled
	}
	p.saveSnapshotPNG()
	select {
	case <-doneCancel:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for canceled pickSaveFile")
	}
	time.Sleep(20 * time.Millisecond)
	if len(ctrl.ActiveToasts()) != 0 {
		t.Fatalf("expected 0 toasts on canceled save, got %d", len(ctrl.ActiveToasts()))
	}

	// 2. Dialog error pushes error toast.
	doneErr := make(chan struct{})
	pickSaveFile = func(title, defaultName, filterLabel, pattern string) (string, error) {
		defer close(doneErr)
		return "", errors.New("picker unavailable")
	}
	p.saveSnapshotPNG()
	select {
	case <-doneErr:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for error pickSaveFile")
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		toasts := ctrl.ActiveToasts()
		if len(toasts) > 0 && toasts[len(toasts)-1].Severity == appbase.ToastError {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	toasts := ctrl.ActiveToasts()
	if len(toasts) == 0 || toasts[len(toasts)-1].Severity != appbase.ToastError {
		t.Fatalf("expected ToastError after picker failure, got %+v", toasts)
	}

	// 3. Valid path encodes PNG and pushes success toast.
	outPath := filepath.Join(t.TempDir(), "studio_out.png")
	pickSaveFile = func(title, defaultName, filterLabel, pattern string) (string, error) {
		return outPath, nil
	}
	p.saveSnapshotPNG()
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		p.renderMu.Lock()
		msg := p.lastSaveMsg
		p.renderMu.Unlock()
		if msg == outPath {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	p.renderMu.Lock()
	gotMsg := p.lastSaveMsg
	p.renderMu.Unlock()
	if gotMsg != outPath {
		t.Fatalf("lastSaveMsg = %q, want %q", gotMsg, outPath)
	}
	st, statErr := os.Stat(outPath)
	if statErr != nil || st.Size() == 0 {
		t.Fatalf("expected non-empty PNG at %s, err=%v", outPath, statErr)
	}
}
