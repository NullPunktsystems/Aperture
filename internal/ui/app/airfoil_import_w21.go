package app

import (
	"errors"
	"fmt"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/geom/airfoil"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

// ImportWingSeligDatFromPath reads and validates a Selig .dat airfoil file via
// airfoil.ImportSeligDatFromPath (embedding raw coordinates inline in
// AirfoilSpec.FileRef with the CWE-770 4 MiB cap), applies the airfoil to all
// sections of wing wIdx via CommitEditInteractive with Undo/Redo support, and
// guarantees saved .aperture bundles remain portable after the source .dat file
// is deleted.
func (c *Controller) ImportWingSeligDatFromPath(wIdx int, path string) error {
	if c == nil || c.Store == nil {
		return errors.New("airfoil import: controller not initialized")
	}
	cleanPath := strings.TrimSpace(path)
	if cleanPath == "" {
		return errors.New("airfoil import: empty path")
	}
	snap := c.Store.Snapshot()
	if snap == nil {
		return errors.New("airfoil import: no active aircraft model")
	}
	if wIdx < 0 || wIdx >= len(snap.Geometry.Wings) {
		return fmt.Errorf("airfoil import: wing index %d out of range (count=%d)", wIdx, len(snap.Geometry.Wings))
	}
	if len(snap.Geometry.Wings[wIdx].Sections) == 0 {
		return fmt.Errorf("airfoil import: wing %d has no sections", wIdx)
	}
	spec, err := airfoil.ImportSeligDatFromPath(cleanPath)
	if err != nil {
		return err
	}
	if !strings.Contains(spec.FileRef, "\n") {
		return errors.New("airfoil import: parsed Selig .dat missing inline coordinates")
	}
	prevSnap, err := snap.Clone()
	if err != nil {
		return fmt.Errorf("airfoil import: clone snapshot: %w", err)
	}
	cmd := &model.FuncCommand{
		CmdID: "import_wing_selig_dat",
		Desc:  fmt.Sprintf("Import Selig Airfoil (%s)", spec.Code),
		DoFn: func(m *model.AircraftModel) error {
			if wIdx < 0 || wIdx >= len(m.Geometry.Wings) {
				return fmt.Errorf("airfoil import: wing index %d out of range", wIdx)
			}
			w := &m.Geometry.Wings[wIdx]
			for i := range w.Sections {
				w.Sections[i].Airfoil = spec
			}
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if wIdx < len(prevSnap.Geometry.Wings) && wIdx < len(m.Geometry.Wings) {
				cp, cloneErr := prevSnap.Clone()
				if cloneErr != nil {
					return cloneErr
				}
				m.Geometry.Wings[wIdx] = cp.Geometry.Wings[wIdx]
			}
			return nil
		},
	}
	if err := c.CommitEditInteractive(cmd); err != nil {
		return fmt.Errorf("airfoil import: commit: %w", err)
	}
	c.MarkDirty(DirtySceneGeom | DirtySceneAero | DirtyLayout)
	c.LogConsole("AIRFOIL", "Imported portable Selig .dat %q onto wing %d", spec.Code, wIdx)
	return nil
}
