package main

import (
	"context"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	gioapp "github.com/NullPunktsystems/santokki/app"
	"github.com/NullPunktsystems/santokki/io/input"
	"github.com/NullPunktsystems/santokki/io/transfer"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"

	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/filedialog"
)

func TestW7_4_FallbackFileDialogBrowserRegistration(t *testing.T) {
	var invalidated atomic.Int32
	b := registerFallbackFileBrowser(func() {
		invalidated.Add(1)
	})
	if b == nil {
		t.Fatalf("registerFallbackFileBrowser returned nil")
	}
	if activeFallbackFileBrowser() != b {
		t.Fatalf("activeFallbackFileBrowser() did not return registered browser")
	}

	tmpDir := t.TempDir()
	doneCh := make(chan struct {
		path string
		err  error
	}, 1)
	go func() {
		p, err := b.Pick(filedialog.Request{
			Mode:        filedialog.ModeSave,
			Title:       "Save Test Project",
			InitialDir:  tmpDir,
			DefaultName: "demo_jet",
			FilterLabel: "Aperture Project (*.aperture)",
			Pattern:     "*.aperture",
		})
		doneCh <- struct {
			path string
			err  error
		}{path: p, err: err}
	}()

	deadline := time.Now().Add(2 * time.Second)
	for !b.IsOpen() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if !b.IsOpen() {
		t.Fatalf("fallback filedialog.Browser did not open after Pick()")
	}
	if invalidated.Load() == 0 {
		t.Fatalf("expected onInvalidate callback to fire when fallback browser opened")
	}

	// Cancel cleanly via Close() and verify Pick unblocks with filedialog.ErrCanceled.
	b.Close()
	select {
	case res := <-doneCh:
		if res.err != filedialog.ErrCanceled {
			t.Fatalf("expected filedialog.ErrCanceled on Close(), got path=%q err=%v", res.path, res.err)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for fallback filedialog.Browser.Pick to return")
	}
}

func TestW7_4_OSWindowEventToDnDRouterEnqueueFileDrop(t *testing.T) {
	tmpDir := t.TempDir()
	datPath := filepath.Join(tmpDir, "naca2412.dat")
	datContent := "NACA 2412\n" +
		"1.0000 0.0013\n0.7500 0.0420\n0.5000 0.0724\n0.2500 0.0782\n0.0000 0.0000\n" +
		"0.2500 -0.0386\n0.5000 -0.0334\n0.7500 -0.0180\n1.0000 -0.0013\n"
	if err := os.WriteFile(datPath, []byte(datContent), 0o600); err != nil {
		t.Fatalf("write test airfoil: %v", err)
	}

	importedCh := make(chan ValidatedDrop, 4)
	router := NewDnDRouter(DnDRouterConfig{
		QueueCapacity: 8,
		Validation: DropValidationOptions{
			AllowedRoot: tmpDir,
		},
		Handlers: DropHandlers{
			OnImportAirfoil: func(_ context.Context, drop ValidatedDrop) error {
				importedCh <- drop
				return nil
			},
		},
	})
	defer router.Close()

	// 1. Non-drop window event returns false and does not enqueue.
	if dispatchOSWindowEventToDnD(router, gioapp.ConfigEvent{}) {
		t.Fatalf("ConfigEvent should not be handled as a file drop")
	}

	// 2. gioapp.URLEvent -> DnDRouter.EnqueueFileDrop
	fileURL := &url.URL{Scheme: "file", Path: datPath}
	if !dispatchOSWindowEventToDnD(router, gioapp.URLEvent{URL: fileURL}) {
		t.Fatalf("expected URLEvent to be handled by dispatchOSWindowEventToDnD")
	}
	select {
	case drop := <-importedCh:
		if drop.Action != DropActionImportAirfoil || drop.AirfoilSpec == nil {
			t.Fatalf("unexpected URLEvent drop result: %+v", drop)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for URLEvent airfoil drop")
	}

	// 3. Gio transfer.DataEvent (text/uri-list) -> DnDRouter.EnqueueFileDrop
	uriPayload := "file://" + datPath + "\r\n"
	dataEv := transfer.DataEvent{
		Type: "text/uri-list",
		Open: func() io.ReadCloser {
			return io.NopCloser(strings.NewReader(uriPayload))
		},
	}
	if !dispatchOSWindowEventToDnD(router, dataEv) {
		t.Fatalf("expected transfer.DataEvent(text/uri-list) to be handled")
	}
	select {
	case drop := <-importedCh:
		if drop.Action != DropActionImportAirfoil {
			t.Fatalf("unexpected DataEvent drop action: %s", drop.Action)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for transfer.DataEvent airfoil drop")
	}

	// 4. pumpGioTransferFileDrops registers TargetFilter cleanly without panic on empty queue.
	var inputRouter input.Router
	var ops op.Ops
	var dropTag int
	gtx := layout.Context{
		Ops:    &ops,
		Source: inputRouter.Source(),
	}
	if n := pumpGioTransferFileDrops(gtx, &dropTag, router); n != 0 {
		t.Fatalf("expected 0 drops on idle pumpGioTransferFileDrops, got %d", n)
	}

	// 5. Reject oversized transfer payload safely without blocking or crashing.
	beforeRej := router.Snapshot().Rejected
	oversized := transfer.DataEvent{
		Type: "text/uri-list",
		Open: func() io.ReadCloser {
			return io.NopCloser(strings.NewReader(strings.Repeat("a", maxDropEventPayloadBytes+64)))
		},
	}
	if !dispatchOSWindowEventToDnD(router, oversized) {
		t.Fatalf("expected oversized transfer.DataEvent to be consumed and rejected")
	}
	if afterRej := router.Snapshot().Rejected; afterRej <= beforeRej {
		t.Fatalf("expected rejected count to increment for oversized payload: before=%d after=%d", beforeRej, afterRej)
	}
}
