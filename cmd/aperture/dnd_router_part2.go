package main

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"

	gioapp "gioui.org/app"
	gioevent "gioui.org/io/event"
	"gioui.org/io/transfer"
	"gioui.org/layout"
	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/panels"
	cadimport "github.com/NullPunktsystems/Aperture/pkg/cad/import"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// DropHandlers binds validated background drop jobs to IDE/controller actions.
type DropHandlers struct {
	OnOpenProject       func(ctx context.Context, drop ValidatedDrop) error
	OnImportAirfoil     func(ctx context.Context, drop ValidatedDrop) error
	OnImportMotor       func(ctx context.Context, drop ValidatedDrop) error
	OnImportCADEnvelope func(ctx context.Context, drop ValidatedDrop) error
	OnCalibrateBackdrop func(ctx context.Context, drop ValidatedDrop) error
	OnInvalidate        func()
	OnDropDone          func(drop ValidatedDrop, err error)
}

// DnDRouterConfig configures the bounded non-blocking OS drag-and-drop router.
type DnDRouterConfig struct {
	QueueCapacity int
	Validation    DropValidationOptions
	Handlers      DropHandlers
}

// DnDRouterSnapshot exposes thread-safe router telemetry for UI feedback and -race tests.
type DnDRouterSnapshot struct {
	Queued     int
	InFlight   int
	Completed  uint64
	Rejected   uint64
	Canceled   uint64
	LastAction DropActionKind
	LastPath   string
	LastError  string
}

type dropJob struct {
	gen     uint64
	rawPath string
	opts    DropValidationOptions
}

// DnDRouter validates and dispatches native OS file drops on a bounded background
// worker queue with cancellation so the Gio UI event loop never blocks (#150).
type DnDRouter struct {
	queue     chan dropJob
	baseOpts  DropValidationOptions
	handlers  DropHandlers
	closed    atomic.Bool
	activeGen atomic.Uint64
	inFlight  atomic.Int32
	completed atomic.Uint64
	rejected  atomic.Uint64
	canceled  atomic.Uint64

	mu         sync.Mutex
	jobCancel  context.CancelFunc
	rootCtx    context.Context
	rootCancel context.CancelFunc
	lastAction DropActionKind
	lastPath   string
	lastErr    string
	wg         sync.WaitGroup
}

// NewDnDRouter starts a bounded asynchronous drag-and-drop router.
func NewDnDRouter(cfg DnDRouterConfig) *DnDRouter {
	qCap := cfg.QueueCapacity
	if qCap <= 0 {
		qCap = defaultDropQueueCap
	}
	rootCtx, rootCancel := context.WithCancel(context.Background())
	r := &DnDRouter{
		queue:      make(chan dropJob, qCap),
		baseOpts:   cfg.Validation,
		handlers:   cfg.Handlers,
		rootCtx:    rootCtx,
		rootCancel: rootCancel,
	}
	r.activeGen.Store(1)
	r.wg.Add(1)
	go r.workerLoop()
	return r
}

// EnqueueFileDrop routes a single native OS dropped path, file:// URI, or
// multiline text/uri-list payload asynchronously onto the bounded drop worker (#150).
func (r *DnDRouter) EnqueueFileDrop(uriOrPath string) error {
	if r == nil || r.closed.Load() {
		return ErrDropRouterClosed
	}
	trimmed := strings.TrimSpace(uriOrPath)
	if trimmed == "" {
		err := errors.New("dnd: empty drop payload")
		r.recordFailure("", uriOrPath, err)
		return err
	}
	if strings.ContainsAny(trimmed, "\r\n") {
		_, err := r.EnqueuePayload(trimmed)
		return err
	}
	return r.EnqueuePath(trimmed)
}

const maxDropEventPayloadBytes = 64 << 10 // 64 KiB cap for OS drop URI-list payloads

var acceptedDropMIMETypes = []string{
	"text/uri-list",
	"text/plain",
	"public.file-url",
	"application/x-gio-file-drop",
}

func isAcceptedDropMIME(mime string) bool {
	norm := strings.ToLower(strings.TrimSpace(mime))
	if norm == "" {
		return true
	}
	if idx := strings.IndexByte(norm, ';'); idx >= 0 {
		norm = strings.TrimSpace(norm[:idx])
	}
	for _, m := range acceptedDropMIMETypes {
		if norm == m {
			return true
		}
	}
	return false
}

// dispatchOSWindowEventToDnD inspects a Gio window/app/transfer event and routes
// OS file-drop payloads into DnDRouter.EnqueueFileDrop without blocking the UI thread (#150).
// Ready for a 1-line hook inside cmd/aperture/main_part2.go's window event switch.
func dispatchOSWindowEventToDnD(router *DnDRouter, ev gioevent.Event) bool {
	if router == nil || ev == nil {
		return false
	}
	switch e := ev.(type) {
	case gioapp.URLEvent:
		if e.URL == nil {
			return false
		}
		_ = router.EnqueueFileDrop(e.URL.String())
		return true
	case *gioapp.URLEvent:
		if e == nil || e.URL == nil {
			return false
		}
		_ = router.EnqueueFileDrop(e.URL.String())
		return true
	case transfer.DataEvent:
		return dispatchTransferDataEventToDnD(router, e)
	case *transfer.DataEvent:
		if e == nil {
			return false
		}
		return dispatchTransferDataEventToDnD(router, *e)
	default:
		return false
	}
}

func dispatchTransferDataEventToDnD(router *DnDRouter, e transfer.DataEvent) bool {
	if !isAcceptedDropMIME(e.Type) || e.Open == nil {
		return false
	}
	rc := e.Open()
	if rc == nil {
		return false
	}
	raw, err := io.ReadAll(io.LimitReader(rc, maxDropEventPayloadBytes+1))
	_ = rc.Close()
	if err != nil {
		router.recordFailure("", "", fmt.Errorf("dnd: read transfer payload: %w", err))
		return true
	}
	if len(raw) > maxDropEventPayloadBytes {
		router.recordFailure("", "", fmt.Errorf("dnd: transfer payload exceeds %d byte cap", maxDropEventPayloadBytes))
		return true
	}
	_ = router.EnqueueFileDrop(string(raw))
	return true
}

// pumpGioTransferFileDrops registers Gio transfer.TargetFilter MIME handlers on tag
// and routes any delivered OS drag-and-drop DataEvents into DnDRouter.EnqueueFileDrop (#150).
func pumpGioTransferFileDrops(gtx layout.Context, tag gioevent.Tag, router *DnDRouter) int {
	if router == nil || tag == nil {
		return 0
	}
	filters := make([]gioevent.Filter, len(acceptedDropMIMETypes))
	for i, mime := range acceptedDropMIMETypes {
		filters[i] = transfer.TargetFilter{Target: tag, Type: mime}
	}
	handled := 0
	for {
		ev, ok := gtx.Event(filters...)
		if !ok {
			break
		}
		if dispatchOSWindowEventToDnD(router, ev) {
			handled++
		}
	}
	return handled
}

// EnqueuePayload parses a raw OS drop payload (text/uri-list or path list) and enqueues
// all paths onto the bounded background worker without blocking the UI goroutine.
func (r *DnDRouter) EnqueuePayload(rawPayload string) (int, error) {
	if r == nil || r.closed.Load() {
		return 0, ErrDropRouterClosed
	}
	paths, err := ParseDropPayload(rawPayload)
	if err != nil {
		r.recordFailure("", rawPayload, err)
		return 0, err
	}
	accepted := 0
	for _, p := range paths {
		if err := r.EnqueuePath(p); err != nil {
			if accepted > 0 {
				return accepted, err
			}
			return 0, err
		}
		accepted++
	}
	return accepted, nil
}

// EnqueuePath performs O(1) non-blocking syntax/extension screening and submits rawPath
// to the bounded background import worker.
func (r *DnDRouter) EnqueuePath(rawPath string) error {
	return r.EnqueuePathWithOptions(rawPath, r.baseOpts)
}

// EnqueuePathWithOptions enqueues a single dropped path with per-drop validation overrides.
func (r *DnDRouter) EnqueuePathWithOptions(rawPath string, opts DropValidationOptions) error {
	if r == nil || r.closed.Load() {
		return ErrDropRouterClosed
	}
	decoded := strings.TrimSpace(rawPath)
	if strings.HasPrefix(strings.ToLower(decoded), "file://") {
		var err error
		decoded, err = decodeDropEntry(decoded)
		if err != nil {
			r.recordFailure("", rawPath, err)
			return err
		}
	} else if err := rejectControlAndTraversal(decoded); err != nil {
		r.recordFailure("", rawPath, err)
		return err
	}
	if _, _, err := ClassifyDropExtension(decoded); err != nil {
		r.recordFailure("", decoded, err)
		return err
	}

	job := dropJob{
		gen:     r.activeGen.Load(),
		rawPath: decoded,
		opts:    opts,
	}
	select {
	case r.queue <- job:
		return nil
	default:
		r.recordFailure("", decoded, ErrDropQueueFull)
		return ErrDropQueueFull
	}
}

// CancelActive aborts any in-flight import and invalidates queued drops from the prior generation.
func (r *DnDRouter) CancelActive() {
	if r == nil {
		return
	}
	r.activeGen.Add(1)
	r.mu.Lock()
	cancel := r.jobCancel
	r.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// Close cancels active work and waits for the background worker goroutine to exit cleanly.
func (r *DnDRouter) Close() {
	if r == nil || !r.closed.CompareAndSwap(false, true) {
		return
	}
	r.CancelActive()
	r.rootCancel()
	close(r.queue)
	r.wg.Wait()
}

// Snapshot returns a race-free view of queue depth and import counters.
func (r *DnDRouter) Snapshot() DnDRouterSnapshot {
	if r == nil {
		return DnDRouterSnapshot{}
	}
	r.mu.Lock()
	lastAction := r.lastAction
	lastPath := r.lastPath
	lastErr := r.lastErr
	r.mu.Unlock()
	return DnDRouterSnapshot{
		Queued:     len(r.queue),
		InFlight:   int(r.inFlight.Load()),
		Completed:  r.completed.Load(),
		Rejected:   r.rejected.Load(),
		Canceled:   r.canceled.Load(),
		LastAction: lastAction,
		LastPath:   lastPath,
		LastError:  lastErr,
	}
}

func (r *DnDRouter) workerLoop() {
	defer r.wg.Done()
	for job := range r.queue {
		if r.rootCtx.Err() != nil {
			r.canceled.Add(1)
			continue
		}
		if job.gen != r.activeGen.Load() {
			r.canceled.Add(1)
			continue
		}

		ctx, cancel := context.WithCancel(r.rootCtx)
		r.mu.Lock()
		r.jobCancel = cancel
		r.mu.Unlock()

		r.inFlight.Add(1)
		drop, err := r.executeJob(ctx, job)
		r.inFlight.Add(-1)
		cancel()

		r.mu.Lock()
		r.jobCancel = nil
		if drop.Action != "" {
			r.lastAction = drop.Action
		}
		if drop.CleanPath != "" {
			r.lastPath = drop.CleanPath
		} else {
			r.lastPath = job.rawPath
		}
		if err != nil {
			r.lastErr = err.Error()
		} else {
			r.lastErr = ""
		}
		r.mu.Unlock()

		if r.handlers.OnDropDone != nil {
			r.handlers.OnDropDone(drop, err)
		}
		if r.handlers.OnInvalidate != nil {
			r.handlers.OnInvalidate()
		}

		switch {
		case errors.Is(err, context.Canceled):
			r.canceled.Add(1)
		case err != nil:
			r.rejected.Add(1)
		default:
			r.completed.Add(1)
		}
	}
}

func (r *DnDRouter) executeJob(ctx context.Context, job dropJob) (ValidatedDrop, error) {
	if err := ctx.Err(); err != nil {
		return ValidatedDrop{}, err
	}
	if job.gen != r.activeGen.Load() {
		return ValidatedDrop{}, context.Canceled
	}

	drop, err := ValidateAndClassifyDrop(job.rawPath, job.opts)
	if err != nil {
		return drop, err
	}
	if err := ctx.Err(); err != nil {
		return drop, err
	}
	if job.gen != r.activeGen.Load() {
		return drop, context.Canceled
	}

	switch drop.Action {
	case DropActionOpenProject:
		if r.handlers.OnOpenProject != nil {
			err = r.handlers.OnOpenProject(ctx, drop)
		}
	case DropActionImportAirfoil:
		if r.handlers.OnImportAirfoil != nil {
			err = r.handlers.OnImportAirfoil(ctx, drop)
		}
	case DropActionImportMotor:
		if r.handlers.OnImportMotor != nil {
			err = r.handlers.OnImportMotor(ctx, drop)
		}
	case DropActionImportCADEnvelope:
		if r.handlers.OnImportCADEnvelope != nil {
			err = r.handlers.OnImportCADEnvelope(ctx, drop)
		}
	case DropActionCalibrateBackdrop:
		if r.handlers.OnCalibrateBackdrop != nil {
			err = r.handlers.OnCalibrateBackdrop(ctx, drop)
		}
	}
	return drop, err
}

func (r *DnDRouter) recordFailure(action DropActionKind, path string, err error) {
	r.rejected.Add(1)
	r.mu.Lock()
	if action != "" {
		r.lastAction = action
	}
	r.lastPath = path
	if err != nil {
		r.lastErr = err.Error()
	}
	r.mu.Unlock()
}

// NewControllerDropHandlers builds production DropHandlers wired to an Aperture
// Controller (and optional MissionPanel) ready for Stage 2 ideShell hookup.
func NewControllerDropHandlers(ctrl *uiapp.Controller, mp *panels.MissionPanel, onInvalidate func()) DropHandlers {
	return DropHandlers{
		OnOpenProject: func(ctx context.Context, drop ValidatedDrop) error {
			if ctrl == nil || ctx.Err() != nil {
				return ctx.Err()
			}
			if err := ctrl.OpenLocalProject(drop.CleanPath, ""); err != nil {
				return err
			}
			panels.SyncThreeViewFromBundle(ctrl)
			ctrl.SetStartScreenOpen(false)
			ctrl.MarkDirty(uiapp.DirtyLayout | uiapp.DirtySceneGeom)
			return nil
		},
		OnImportAirfoil: func(ctx context.Context, drop ValidatedDrop) error {
			if ctrl == nil || drop.AirfoilSpec == nil || ctx.Err() != nil {
				return ctx.Err()
			}
			m, _ := ctrl.ModelAndHardwareSnapshot()
			if m == nil {
				return errors.New("dnd: no active aircraft model for airfoil import")
			}
			cp, err := m.Clone()
			if err != nil {
				return err
			}
			if len(cp.Geometry.Wings) == 0 {
				cp.Geometry.Wings = []model.WingSpec{{
					ID:        "main_wing",
					Name:      "Main Wing",
					Role:      "main_wing",
					Symmetric: true,
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 0.30, Airfoil: *drop.AirfoilSpec},
						{SpanY: 1.0, Chord: 0.24, Airfoil: *drop.AirfoilSpec},
					},
				}}
			} else {
				for i := range cp.Geometry.Wings[0].Sections {
					cp.Geometry.Wings[0].Sections[i].Airfoil = *drop.AirfoilSpec
				}
			}
			uiapp.RecomputeReferenceGeom(cp)
			return ctrl.SetModel(cp)
		},
		OnImportMotor: func(ctx context.Context, drop ValidatedDrop) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if mp != nil {
				return mp.LoadMotorBytes(filepath.Base(drop.CleanPath), drop.MotorRaw)
			}
			if ctrl == nil || drop.Motor == nil {
				return nil
			}
			m, _ := ctrl.ModelAndHardwareSnapshot()
			if m == nil {
				return nil
			}
			cp, err := m.Clone()
			if err != nil {
				return err
			}
			isp := drop.Motor.SpecificImpulseS
			if isp <= 0 && drop.Motor.PropMassKg > 0 {
				isp = drop.Motor.TotalImpulseNs / (drop.Motor.PropMassKg * 9.80665)
			}
			spec := model.PropulsionSpec{
				ID:         "dropped_motor",
				Name:       drop.Motor.Name,
				Type:       "rocket",
				Count:      1,
				MaxThrustN: drop.Motor.PeakThrustN,
				IspS:       isp,
				BurnTimeS:  drop.Motor.BurnTimeS,
				PropMassKg: drop.Motor.PropMassKg,
				IsSolid:    true,
			}
			if len(cp.Propulsion) == 0 {
				cp.Propulsion = []model.PropulsionSpec{spec}
			} else {
				cp.Propulsion[0] = spec
			}
			return ctrl.SetModel(cp)
		},
		OnImportCADEnvelope: func(ctx context.Context, drop ValidatedDrop) error {
			if ctrl == nil || ctx.Err() != nil {
				return ctx.Err()
			}
			_, err := ctrl.ImportReferenceEnvelopeFile(drop.CleanPath, cadimport.ImportOptions{
				Name: filepath.Base(drop.CleanPath),
				Kind: drop.Envelope,
			})
			return err
		},
		OnCalibrateBackdrop: func(ctx context.Context, drop ValidatedDrop) error {
			if ctrl == nil || ctx.Err() != nil {
				return ctx.Err()
			}
			f, err := os.Open(drop.CleanPath)
			if err != nil {
				return err
			}
			defer f.Close()
			img, err := png.Decode(io.LimitReader(f, MaxDropPNGBytes))
			if err != nil {
				return fmt.Errorf("dnd: decode PNG backdrop: %w", err)
			}
			b := img.Bounds()
			nrgba := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
			draw.Draw(nrgba, nrgba.Bounds(), img, b.Min, draw.Src)
			plane := panels.GetThreeViewPlane(ctrl, drop.PlaneAxis)
			plane.Active = true
			plane.Path = drop.CleanPath
			plane.Image = nrgba
			if plane.MetersPerPixel <= 0 {
				plane.ApplyTwoPointCalibration([2]float64{0, 0}, [2]float64{float64(max(1, b.Dx())), 0}, 5.0, math3d.Vec3{})
			}
			panels.SetThreeViewPlane(ctrl, drop.PlaneAxis, plane)
			return nil
		},
		OnInvalidate: onInvalidate,
	}
}
