package main

import (
	"testing"

	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestClipboardCopyPasteNacelle(t *testing.T) {
	ctrl, err := uiapp.NewControllerWithOptions(nil, uiapp.ControllerOptions{
		SkipDefaultBuild: true,
		AsyncEvoInit:     true,
	})
	if err != nil {
		t.Fatalf("NewControllerWithOptions: %v", err)
	}
	t.Cleanup(func() {
		ctrl.CancelBackgroundRefresh()
		ctrl.CancelAllAsyncWorkers()
	})

	// Add a nacelle to the model.
	addNac := &model.FuncCommand{
		CmdID: "add-nac-test",
		Desc:  "Add Nacelle",
		DoFn: func(m *model.AircraftModel) error {
			m.Geometry.Nacelles = append(m.Geometry.Nacelles, model.NacelleSpec{
				ID:        "nac_1",
				Name:      "Port Nacelle",
				OriginCAD: math3d.Vec3{X: 1.0, Y: 0.8, Z: -0.2},
				Length:    1.2,
				MaxDia:    0.35,
			})
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if len(m.Geometry.Nacelles) > 0 {
				m.Geometry.Nacelles = m.Geometry.Nacelles[:len(m.Geometry.Nacelles)-1]
			}
			return nil
		},
	}
	if err := ctrl.CommitEditInteractive(addNac); err != nil {
		t.Fatalf("CommitEditInteractive: %v", err)
	}

	snap := ctrl.Store.Snapshot()
	nacCompID := uint32(len(snap.Geometry.Fuselages) + len(snap.Geometry.Wings) + 1)
	ctrl.SetSelection(nacCompID, "", true)

	sh := &ideShell{ctrl: ctrl}
	if !sh.CopySelectedToClipboard() {
		t.Fatalf("CopySelectedToClipboard returned false for selected nacelle")
	}
	if !sh.PasteFromClipboard() {
		t.Fatalf("PasteFromClipboard returned false for copied nacelle")
	}
	after := ctrl.Store.Snapshot()
	if len(after.Geometry.Nacelles) != len(snap.Geometry.Nacelles)+1 {
		t.Fatalf("expected nacelle count %d, got %d", len(snap.Geometry.Nacelles)+1, len(after.Geometry.Nacelles))
	}
}
