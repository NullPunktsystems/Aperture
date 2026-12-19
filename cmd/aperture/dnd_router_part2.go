// Asynchronous drag-and-drop router and Aperture controller drop handlers,
// backed by Gongjang-core/pkg/ui/dnd.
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

	gioevent "github.com/NullPunktsystems/santokki/io/event"
	"github.com/NullPunktsystems/santokki/layout"

	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/panels"
	cadimport "github.com/NullPunktsystems/Aperture/pkg/cad/import"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	corednd "github.com/NullPunktsystems/Gongjang-core/pkg/ui/dnd"
)

type DropHandlers struct {
	OnOpenProject       func(ctx context.Context, drop ValidatedDrop) error
	OnImportAirfoil     func(ctx context.Context, drop ValidatedDrop) error
	OnImportMotor       func(ctx context.Context, drop ValidatedDrop) error
	OnImportCADEnvelope func(ctx context.Context, drop ValidatedDrop) error
	OnCalibrateBackdrop func(ctx context.Context, drop ValidatedDrop) error
	OnInvalidate        func()
	OnDropDone          func(drop ValidatedDrop, err error)
}

type DnDRouterConfig struct {
	QueueCapacity int
	Validation    DropValidationOptions
	Handlers      DropHandlers
}

type DnDRouterSnapshot = corednd.RouterSnapshot

// DnDRouter wraps Gongjang-core/pkg/ui/dnd.Router with Aperture domain drop types.
type DnDRouter struct {
	core *corednd.Router
}

func NewDnDRouter(cfg DnDRouterConfig) *DnDRouter {
	wrap := func(fn func(context.Context, ValidatedDrop) error) corednd.DropHandler {
		if fn == nil {
			return nil
		}
		return func(ctx context.Context, d corednd.ValidatedDrop) error {
			return fn(ctx, fromCoreValidatedDrop(d))
		}
	}
	byAction := map[DropActionKind]corednd.DropHandler{}
	if h := wrap(cfg.Handlers.OnOpenProject); h != nil {
		byAction[DropActionOpenProject] = h
	}
	if h := wrap(cfg.Handlers.OnImportAirfoil); h != nil {
		byAction[DropActionImportAirfoil] = h
	}
	if h := wrap(cfg.Handlers.OnImportMotor); h != nil {
		byAction[DropActionImportMotor] = h
	}
	if h := wrap(cfg.Handlers.OnImportCADEnvelope); h != nil {
		byAction[DropActionImportCADEnvelope] = h
	}
	if h := wrap(cfg.Handlers.OnCalibrateBackdrop); h != nil {
		byAction[DropActionCalibrateBackdrop] = h
	}
	var onDone func(corednd.ValidatedDrop, error)
	if cfg.Handlers.OnDropDone != nil {
		cb := cfg.Handlers.OnDropDone
		onDone = func(d corednd.ValidatedDrop, err error) {
			cb(fromCoreValidatedDrop(d), err)
		}
	}
	return &DnDRouter{
		core: corednd.NewRouter(corednd.RouterConfig{
			QueueCapacity: cfg.QueueCapacity,
			Validation:    toCoreValidationOptions(cfg.Validation),
			Handlers: corednd.DropHandlers{
				ByAction:     byAction,
				OnInvalidate: cfg.Handlers.OnInvalidate,
				OnDropDone:   onDone,
			},
		}),
	}
}

func (r *DnDRouter) EnqueueFileDrop(uriOrPath string) error {
	if r == nil || r.core == nil {
		return ErrDropRouterClosed
	}
	return r.core.EnqueueFileDrop(uriOrPath)
}

func (r *DnDRouter) EnqueuePayload(rawPayload string) (int, error) {
	if r == nil || r.core == nil {
		return 0, ErrDropRouterClosed
	}
	return r.core.EnqueuePayload(rawPayload)
}

func (r *DnDRouter) EnqueuePath(rawPath string) error {
	if r == nil || r.core == nil {
		return ErrDropRouterClosed
	}
	return r.core.EnqueuePath(rawPath)
}

func (r *DnDRouter) EnqueuePathWithOptions(rawPath string, opts DropValidationOptions) error {
	if r == nil || r.core == nil {
		return ErrDropRouterClosed
	}
	return r.core.EnqueuePathWithOptions(rawPath, toCoreValidationOptions(opts))
}

func (r *DnDRouter) CancelActive() {
	if r != nil && r.core != nil {
		r.core.CancelActive()
	}
}

func (r *DnDRouter) Close() {
	if r != nil && r.core != nil {
		r.core.Close()
	}
}

func (r *DnDRouter) Snapshot() DnDRouterSnapshot {
	if r == nil || r.core == nil {
		return DnDRouterSnapshot{}
	}
	return r.core.Snapshot()
}

func isAcceptedDropMIME(mime string) bool {
	return corednd.IsAcceptedDropMIME(mime)
}

func dispatchOSWindowEventToDnD(router *DnDRouter, ev gioevent.Event) bool {
	if router == nil || router.core == nil {
		return false
	}
	return corednd.DispatchOSWindowEvent(router.core, ev)
}

func pumpGioTransferFileDrops(gtx layout.Context, tag gioevent.Tag, router *DnDRouter) int {
	if router == nil || router.core == nil {
		return 0
	}
	return corednd.PumpGioTransferFileDrops(gtx, tag, router.core)
}

// NewControllerDropHandlers builds production DropHandlers wired to an Aperture
// Controller (and optional MissionPanel) ready for ideShell hookup.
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
