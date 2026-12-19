package panels_test

import (
	"image"
	"math"
	"sync/atomic"
	"testing"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/panels"
	cadimport "github.com/NullPunktsystems/Aperture/pkg/cad/import"
	"github.com/NullPunktsystems/Aperture/pkg/geom/tanks"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func TestCompositesPanelCustomTankBounds(t *testing.T) {
	ctrl, err := app.NewControllerWithOptions(nil, app.ControllerOptions{SkipDefaultBuild: true})
	if err != nil {
		t.Fatalf("NewControllerWithOptions: %v", err)
	}
	p := panels.NewCompositesPanel(ctrl)

	var dirtyCount atomic.Int32
	p.SetOnSceneDirty(func() { dirtyCount.Add(1) })

	baseBurn := p.BurnCurve()
	if baseBurn.FullFuelLiters <= 0 || baseBurn.FullFuelMassKg <= 0 {
		t.Fatalf("expected positive baseline fuel volume/mass, got %+v", baseBurn)
	}

	// Shrink wingbox and fuselage tank bounds -> volume must decrease strictly.
	p.SetWingboxTankBounds(0.25, 0.55, 0.25, 0.55)
	p.SetFuselageTankBounds(0.35, 0.50, 0.15, 0.40)
	shrunkBurn := p.BurnCurve()
	if shrunkBurn.FullFuelLiters >= baseBurn.FullFuelLiters {
		t.Fatalf("expected shrunk tank bounds volume (%.2f L) < baseline (%.2f L)",
			shrunkBurn.FullFuelLiters, baseBurn.FullFuelLiters)
	}

	// Verify persisted Wave6TanksConfig reflects authored bounds.
	stored := ctrl.Wave6TanksConfig()
	if len(stored.Wingbox) == 0 || math.Abs(stored.Wingbox[0].EtaIn-0.25) > 1e-6 || math.Abs(stored.Wingbox[0].EtaOut-0.55) > 1e-6 {
		t.Fatalf("expected persisted Wingbox bounds [0.25, 0.55], got %+v", stored.Wingbox)
	}

	// Switch fluid medium to LH2 -> mass drops dramatically at same volume.
	p.SetTankMedium(tanks.MediumLH2)
	lh2Burn := p.BurnCurve()
	if lh2Burn.FullFuelMassKg >= shrunkBurn.FullFuelMassKg*0.25 {
		t.Fatalf("expected LH2 mass (%.2f kg) << Jet-A mass (%.2f kg)",
			lh2Burn.FullFuelMassKg, shrunkBurn.FullFuelMassKg)
	}

	if dirtyCount.Load() < 3 {
		t.Fatalf("expected OnSceneDirty to fire on tank bound/medium edits, got %d", dirtyCount.Load())
	}
}

func TestCompositesPanelRollSloshCurve(t *testing.T) {
	ctrl, err := app.NewControllerWithOptions(nil, app.ControllerOptions{SkipDefaultBuild: true})
	if err != nil {
		t.Fatalf("NewControllerWithOptions: %v", err)
	}
	p := panels.NewCompositesPanel(ctrl)

	// Level roll = 0 deg -> symmetric tanks should have ~0 lateral CG offset.
	p.SetSloshAttitude(4.0, 0.0)
	levelBurn := p.BurnCurve()
	if len(levelBurn.Steps) < 3 {
		t.Fatalf("expected >= 3 burn steps, got %d", len(levelBurn.Steps))
	}
	midLevelY := levelBurn.Steps[len(levelBurn.Steps)/2].FuelCGCAD.Y

	// Right-wing-down roll (+30 deg) -> gravity pulls fuel toward +Y_CAD.
	p.SetSloshAttitude(4.0, 30.0)
	pitch, roll := p.SloshAttitude()
	if math.Abs(pitch-4.0) > 1e-6 || math.Abs(roll-30.0) > 1e-6 {
		t.Fatalf("unexpected SloshAttitude (%.2f, %.2f)", pitch, roll)
	}
	rightBankBurn := p.BurnCurve()
	midRightY := rightBankBurn.Steps[len(rightBankBurn.Steps)/2].FuelCGCAD.Y

	// Left-wing-down roll (-30 deg) -> gravity pulls fuel toward -Y_CAD.
	p.SetSloshAttitude(4.0, -30.0)
	leftBankBurn := p.BurnCurve()
	midLeftY := leftBankBurn.Steps[len(leftBankBurn.Steps)/2].FuelCGCAD.Y

	if !(midRightY > midLevelY+1e-4 && midLeftY < midLevelY-1e-4) {
		t.Fatalf("expected opposite lateral slosh CG shift under +/-30 deg roll: left=%.5f level=%.5f right=%.5f",
			midLeftY, midLevelY, midRightY)
	}
}

func TestCompositesPanelKeepInKeepOutDeleteAndUndo(t *testing.T) {
	ctrl, err := app.NewControllerWithOptions(nil, app.ControllerOptions{SkipDefaultBuild: true})
	if err != nil {
		t.Fatalf("NewControllerWithOptions: %v", err)
	}
	p := panels.NewCompositesPanel(ctrl)

	var dirtyCount atomic.Int32
	p.SetOnSceneDirty(func() { dirtyCount.Add(1) })

	ctrl.AddReferenceEnvelope(&cadimport.ReferenceEnvelope{
		ID:          "env_payload_keepin",
		Name:        "Payload Bay Keep-In",
		Kind:        cadimport.EnvelopeKeepIn,
		VolumeM3:    0.42,
		TriangleCnt: 120,
	})
	ctrl.AddReferenceEnvelope(&cadimport.ReferenceEnvelope{
		ID:          "env_avionics_keepout",
		Name:        "Avionics Keep-Out",
		Kind:        cadimport.EnvelopeKeepOut,
		VolumeM3:    0.18,
		TriangleCnt: 64,
	})

	// Render panel with envelopes present in both Dark and Daylight themes.
	th := theme.New()
	for _, dark := range []bool{true, false} {
		if th.Dark != dark {
			th.ToggleTheme()
		}
		var ops op.Ops
		gtx := layout.Context{
			Ops:         &ops,
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(1100, 860)),
		}
		if dims := p.Layout(gtx, th); dims.Size.X <= 0 || dims.Size.Y <= 0 {
			t.Fatalf("CompositesPanel with envelopes dark=%v rendered empty dims %+v", dark, dims.Size)
		}
	}

	// Delete one envelope and verify Undo restores it and Redo removes it again.
	if !p.DeleteEnvelope("env_avionics_keepout") {
		t.Fatal("expected DeleteEnvelope to return true")
	}
	if got := ctrl.ReferenceEnvelopesSnapshot(); len(got) != 1 || got[0].ID != "env_payload_keepin" {
		t.Fatalf("expected 1 remaining envelope after delete, got %+v", got)
	}
	if err := ctrl.UndoAny(); err != nil {
		t.Fatalf("expected UndoAny to succeed after DeleteEnvelope: %v", err)
	}
	if got := ctrl.ReferenceEnvelopesSnapshot(); len(got) != 2 {
		t.Fatalf("expected 2 envelopes restored after UndoAny, got %d", len(got))
	}
	if err := ctrl.RedoAny(); err != nil {
		t.Fatalf("expected RedoAny to succeed after UndoAny: %v", err)
	}
	if got := ctrl.ReferenceEnvelopesSnapshot(); len(got) != 1 {
		t.Fatalf("expected 1 envelope after RedoAny, got %d", len(got))
	}

	// Clear All and verify atomic UndoAny restores remaining envelope.
	if cleared := p.ClearEnvelopesUndoable(); cleared != 1 {
		t.Fatalf("expected ClearEnvelopesUndoable to clear 1 envelope, got %d", cleared)
	}
	if got := ctrl.ReferenceEnvelopesSnapshot(); len(got) != 0 {
		t.Fatalf("expected 0 envelopes after ClearEnvelopesUndoable, got %d", len(got))
	}
	if err := ctrl.UndoAny(); err != nil {
		t.Fatalf("expected UndoAny to succeed after ClearEnvelopesUndoable: %v", err)
	}
	if got := ctrl.ReferenceEnvelopesSnapshot(); len(got) != 1 || got[0].ID != "env_payload_keepin" {
		t.Fatalf("expected payload keep-in restored after Undo of Clear All, got %+v", got)
	}
	if dirtyCount.Load() < 2 {
		t.Fatalf("expected OnSceneDirty on delete & clear, got %d", dirtyCount.Load())
	}
}
