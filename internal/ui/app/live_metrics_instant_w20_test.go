package app

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
)

func TestW20_06_InstantLiveMassCGOnPreviewCommitUndoRedo(t *testing.T) {
	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	_, baseCG := ctrl.LiveHWMassCG()
	cur := ctrl.Store.Snapshot()
	if cur == nil || len(cur.Geometry.Fuselages) == 0 {
		t.Fatal("expected default model with fuselage")
	}

	// 1. Live preview drag must update LiveHWMass CG synchronously before commit.
	preview, err := cur.Clone()
	if err != nil {
		t.Fatalf("Clone: %v", err)
	}
	for i := range preview.Geometry.Fuselages[0].Sections {
		preview.Geometry.Fuselages[0].Sections[i].StationX += 3.0
	}
	ctrl.SetPreviewModel(preview)
	_, previewCG := ctrl.LiveHWMassCG()
	if math.Abs(previewCG.X-baseCG.X) < 0.05 {
		t.Fatalf("SetPreviewModel did not update LiveHWMass CG immediately: base=%.3f preview=%.3f", baseCG.X, previewCG.X)
	}

	// 2. ClearPreview must immediately restore committed CG.
	ctrl.ClearPreview()
	_, clearedCG := ctrl.LiveHWMassCG()
	if math.Abs(clearedCG.X-baseCG.X) > 1e-4 {
		t.Fatalf("ClearPreview did not restore LiveHWMass CG: want %.3f got %.3f", baseCG.X, clearedCG.X)
	}

	// 3. CommitEditInteractive must update LiveHWMass CG synchronously without waiting for RefreshLivePhysics.
	cmd := &model.FuncCommand{
		CmdID: "w20-06-shift-fuselage",
		Desc:  "Shift Fuselage +3m",
		Paths: []string{"geometry.fuselages.0"},
		DoFn: func(m *model.AircraftModel) error {
			for i := range m.Geometry.Fuselages[0].Sections {
				m.Geometry.Fuselages[0].Sections[i].StationX += 3.0
			}
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			for i := range m.Geometry.Fuselages[0].Sections {
				m.Geometry.Fuselages[0].Sections[i].StationX -= 3.0
			}
			return nil
		},
	}
	if err := ctrl.CommitEditInteractive(cmd); err != nil {
		t.Fatalf("CommitEditInteractive: %v", err)
	}
	ctrl.CancelBackgroundRefresh()
	_, committedCG := ctrl.LiveHWMassCG()
	if math.Abs(committedCG.X-baseCG.X) < 0.05 {
		t.Fatalf("CommitEditInteractive did not update LiveHWMass CG synchronously: base=%.3f committed=%.3f", baseCG.X, committedCG.X)
	}

	// 4. Undo must restore LiveHWMass CG synchronously.
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo: %v", err)
	}
	ctrl.CancelBackgroundRefresh()
	_, undoneCG := ctrl.LiveHWMassCG()
	if math.Abs(undoneCG.X-baseCG.X) > 1e-4 {
		t.Fatalf("Undo did not restore LiveHWMass CG synchronously: want %.3f got %.3f", baseCG.X, undoneCG.X)
	}

	// 5. Redo must reapply LiveHWMass CG synchronously.
	if err := ctrl.Redo(); err != nil {
		t.Fatalf("Redo: %v", err)
	}
	ctrl.CancelBackgroundRefresh()
	_, redoneCG := ctrl.LiveHWMassCG()
	if math.Abs(redoneCG.X-committedCG.X) > 1e-4 {
		t.Fatalf("Redo did not reapply LiveHWMass CG synchronously: want %.3f got %.3f", committedCG.X, redoneCG.X)
	}
}
