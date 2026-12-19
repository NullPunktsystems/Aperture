package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/panels"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l3"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/cad"
	cadimport "github.com/NullPunktsystems/Aperture/pkg/cad/import"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/appbase"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/filedialog"
)

// initWave4Seams wires Wave 4 cross-blob runtime seams on ideShell:
//   - D2 Keep-In/Keep-Out ReferenceEnvelopes -> D6 PackagingCheckPanel auto-sync
//   - D5 Shared Vulkan device verification between ViewportPanel & RenderStudioPanel
//   - D1 CompGeom initial async wetted-area / internal-volume refresh
func (s *ideShell) initWave4Seams() {
	if s == nil || s.ctrl == nil {
		return
	}
	if pkgPanel, ok := s.registry["packaging_check"].(*panels.PackagingCheckPanel); ok && pkgPanel != nil {
		s.ctrl.SetReferenceEnvelopeListener(func(_ []*cadimport.ReferenceEnvelope) {
			panels.SyncReferenceEnvelopesToPackaging(s.ctrl, pkgPanel)
		})
		panels.SyncReferenceEnvelopesToPackaging(s.ctrl, pkgPanel)
	}
	if vp, ok := s.registry["viewport"].(*panels.ViewportPanel); ok && vp != nil {
		if studio, ok := s.registry["render_studio"].(*panels.RenderStudioPanel); ok && studio != nil {
			panels.AttachSharedStudioVulkan(vp, studio)
		}
	}
	s.ctrl.RefreshCompGeomAsync()
}

// dispatchWave4Command routes Wave 4 File -> Import / Export (D2, D3) and L3 panel
// commands asynchronously so the Gio UI thread never blocks.
func (s *ideShell) dispatchWave4Command(cmdID string) bool {
	if s == nil || s.ctrl == nil {
		return false
	}
	switch cmdID {
	case "export_vsp3":
		s.startWave4ExportVSP3()
		return true
	case "import_vsp3":
		s.startWave4ImportVSP3()
		return true
	case "export_cpacs":
		s.startWave4ExportCPACS()
		return true
	case "import_cpacs":
		s.startWave4ImportCPACS()
		return true
	case "step_mode_solid":
		s.ctrl.SetSTEPExportMode(cad.STEPModeSolidBRepDFM)
		s.ctrl.LogConsole("EXPORT", "STEP AP242 mode set to Solid B-Rep (DFM)")
		s.ctrl.PushToast(appbase.ToastInfo, "STEP mode: Solid B-Rep (DFM)", 3*time.Second)
		return true
	case "step_mode_nurbs":
		s.ctrl.SetSTEPExportMode(cad.STEPModeNURBSPatches)
		s.ctrl.LogConsole("EXPORT", "STEP AP242 mode set to NURBS Surface Patches")
		s.ctrl.PushToast(appbase.ToastInfo, "STEP mode: NURBS Surface Patches", 3*time.Second)
		return true
	case "export_step_solid":
		s.startWave4ExportSTEPWithMode(cad.STEPModeSolidBRepDFM)
		return true
	case "export_step_nurbs":
		s.startWave4ExportSTEPExtended()
		return true
	case "import_ref_keepin":
		s.startWave4ImportReferenceEnvelope(cadimport.EnvelopeKeepIn)
		return true
	case "import_ref_keepout":
		s.startWave4ImportReferenceEnvelope(cadimport.EnvelopeKeepOut)
		return true
	case "import_rocket_motor":
		s.startWave4ImportRocketMotor()
		return true
	case "run_l3_panel":
		if pg, ok := s.registry["ide_propgrid"].(*panels.IDEPropertyGridPanel); ok && pg != nil {
			pg.SetShowL3CpOverlay(true)
			pg.StartInteractiveL3Panel(0.25, 2.86, 1500, true, false)
		} else {
			s.ctrl.StartL3PanelAnalysis(l3.PanelRunConfig{
				Mach:      0.25,
				AlphaRad:  0.05,
				AltitudeM: 1500,
			})
		}
		panels.NotifyViewportWave56Dirty(s.ctrl)
		s.ctrl.LogConsole("AERO", "Started interactive L3 3D Morino panel solver")
		return true
	default:
		return false
	}
}

func (s *ideShell) startWave4ExportVSP3() {
	if err := evalgate.CheckFeature(evalgate.FeatureCADExport); err != nil {
		s.ctrl.NotifyLicenseRequired("EXPORT", err.Error())
		return
	}
	defaultName := fmt.Sprintf("aperture_%s.vsp3", time.Now().Format("20060102_150405"))
	go func() {
		path, err := pickSaveFile("Export OpenVSP (.vsp3)", defaultName, "OpenVSP (*.vsp3)", "*.vsp3")
		if err != nil {
			if !errors.Is(err, filedialog.ErrCanceled) {
				s.ctrl.PushToast(appbase.ToastError, fmt.Sprintf("OpenVSP export failed: %v", err), 5*time.Second)
			}
			return
		}
		path = strings.TrimSpace(path)
		if path == "" {
			return
		}
		s.ctrl.ExportOpenVSP3Async(context.Background(), path, func(err error) {
			if err != nil {
				s.ctrl.LogConsole("EXPORT", "OpenVSP export failed: %v", err)
				s.ctrl.PushToast(appbase.ToastError, fmt.Sprintf("OpenVSP export failed: %v", err), 5*time.Second)
				return
			}
			s.ctrl.LogConsole("EXPORT", "Exported OpenVSP -> %s", path)
			s.ctrl.PushToast(appbase.ToastSuccess, fmt.Sprintf("Exported %s", filepath.Base(path)), 4*time.Second)
		})
	}()
}

func (s *ideShell) startWave4ImportVSP3() {
	go func() {
		path, err := pickOpenFile("Import OpenVSP (.vsp3)", "OpenVSP (*.vsp3)", "*.vsp3")
		if err != nil {
			if !errors.Is(err, filedialog.ErrCanceled) {
				s.ctrl.PushToast(appbase.ToastError, fmt.Sprintf("OpenVSP import failed: %v", err), 5*time.Second)
			}
			return
		}
		path = strings.TrimSpace(path)
		if path == "" {
			return
		}
		s.ctrl.ImportOpenVSP3Async(context.Background(), path, func(_ *model.AircraftModel, err error) {
			if err != nil {
				s.ctrl.LogConsole("IMPORT", "OpenVSP import failed: %v", err)
				s.ctrl.PushToast(appbase.ToastError, fmt.Sprintf("OpenVSP import failed: %v", err), 5*time.Second)
				return
			}
			s.ctrl.RefreshCompGeomAsync()
			s.ctrl.LogConsole("IMPORT", "Imported OpenVSP .vsp3 <- %s", path)
			s.ctrl.PushToast(appbase.ToastSuccess, fmt.Sprintf("Imported %s", filepath.Base(path)), 4*time.Second)
		})
	}()
}

func (s *ideShell) startWave4ExportCPACS() {
	if err := evalgate.CheckFeature(evalgate.FeatureCADExport); err != nil {
		s.ctrl.NotifyLicenseRequired("EXPORT", err.Error())
		return
	}
	defaultName := fmt.Sprintf("aperture_%s.cpacs.xml", time.Now().Format("20060102_150405"))
	go func() {
		path, err := pickSaveFile("Export DLR CPACS (.xml)", defaultName, "CPACS XML (*.xml)", "*.xml")
		if err != nil {
			if !errors.Is(err, filedialog.ErrCanceled) {
				s.ctrl.PushToast(appbase.ToastError, fmt.Sprintf("CPACS export failed: %v", err), 5*time.Second)
			}
			return
		}
		path = strings.TrimSpace(path)
		if path == "" {
			return
		}
		s.ctrl.ExportCPACSAsync(context.Background(), path, func(err error) {
			if err != nil {
				s.ctrl.LogConsole("EXPORT", "CPACS export failed: %v", err)
				s.ctrl.PushToast(appbase.ToastError, fmt.Sprintf("CPACS export failed: %v", err), 5*time.Second)
				return
			}
			s.ctrl.LogConsole("EXPORT", "Exported CPACS XML -> %s", path)
			s.ctrl.PushToast(appbase.ToastSuccess, fmt.Sprintf("Exported %s", filepath.Base(path)), 4*time.Second)
		})
	}()
}

func (s *ideShell) startWave4ImportCPACS() {
	go func() {
		path, err := pickOpenFile("Import DLR CPACS (.xml)", "CPACS XML (*.xml)", "*.xml")
		if err != nil {
			if !errors.Is(err, filedialog.ErrCanceled) {
				s.ctrl.PushToast(appbase.ToastError, fmt.Sprintf("CPACS import failed: %v", err), 5*time.Second)
			}
			return
		}
		path = strings.TrimSpace(path)
		if path == "" {
			return
		}
		s.ctrl.ImportCPACSAsync(context.Background(), path, func(_ *model.AircraftModel, err error) {
			if err != nil {
				s.ctrl.LogConsole("IMPORT", "CPACS import failed: %v", err)
				s.ctrl.PushToast(appbase.ToastError, fmt.Sprintf("CPACS import failed: %v", err), 5*time.Second)
				return
			}
			s.ctrl.RefreshCompGeomAsync()
			s.ctrl.LogConsole("IMPORT", "Imported CPACS XML <- %s", path)
			s.ctrl.PushToast(appbase.ToastSuccess, fmt.Sprintf("Imported %s", filepath.Base(path)), 4*time.Second)
		})
	}()
}

func (s *ideShell) startWave4ExportSTEPExtended() {
	s.startWave4ExportSTEPWithMode(s.ctrl.STEPExportMode())
}

func (s *ideShell) startWave4ExportSTEPWithMode(mode cad.STEPExportMode) {
	if err := s.ctrl.CheckExportLicense("step"); err != nil {
		if errors.Is(err, evalgate.ErrLicenseRequired) {
			s.ctrl.NotifyLicenseRequired("EXPORT", err.Error())
		} else {
			s.ctrl.LogConsole("EXPORT", "STEP AP242 export unavailable: %v", err)
			s.ctrl.PushToast(appbase.ToastError, fmt.Sprintf("STEP export failed: %v", err), 5*time.Second)
		}
		return
	}
	suffix := "solid"
	dialogTitle := "Export STEP AP242 Solid B-Rep (.step)"
	if mode == cad.STEPModeNURBSPatches {
		suffix = "nurbs"
		dialogTitle = "Export NURBS STEP AP242 (.step)"
	}
	defaultName := fmt.Sprintf("aperture_%s_%s.step", suffix, time.Now().Format("20060102_150405"))
	go func() {
		path, err := pickSaveFile(dialogTitle, defaultName, "STEP CAD (*.step;*.stp)", "*.step")
		if err != nil {
			if !errors.Is(err, filedialog.ErrCanceled) {
				s.ctrl.PushToast(appbase.ToastError, fmt.Sprintf("STEP export failed: %v", err), 5*time.Second)
			}
			return
		}
		path = strings.TrimSpace(path)
		if path == "" {
			return
		}
		opts := cad.STEPExportOptions{
			PMI: cad.STEPPMIOptions{
				IncludePMI: true,
				Mode:       mode,
			},
			IncludeNURBSPatches:   mode == cad.STEPModeNURBSPatches,
			IncludeControlCutouts: mode == cad.STEPModeNURBSPatches,
		}
		s.ctrl.ExportSTEPExtendedAsync(context.Background(), path, opts, true, func(err error) {
			if err != nil {
				s.ctrl.LogConsole("EXPORT", "STEP AP242 export failed: %v", err)
				s.ctrl.PushToast(appbase.ToastError, fmt.Sprintf("STEP export failed: %v", err), 5*time.Second)
				return
			}
			s.ctrl.LogConsole("EXPORT", "Exported STEP AP242 (%s) -> %s", mode.String(), path)
			s.ctrl.PushToast(appbase.ToastSuccess, fmt.Sprintf("Exported %s", filepath.Base(path)), 4*time.Second)
		})
	}()
}

func (s *ideShell) startWave4ImportReferenceEnvelope(kind cadimport.EnvelopeKind) {
	title := "Import Keep-Out Reference (STEP/STL)"
	if kind == cadimport.EnvelopeKeepIn {
		title = "Import Keep-In Bay Reference (STEP/STL)"
	}
	go func() {
		path, err := pickOpenFile(title, "STEP/STL Geometry (*.step;*.stp;*.stl)", "*.stl")
		if err != nil {
			if !errors.Is(err, filedialog.ErrCanceled) {
				s.ctrl.PushToast(appbase.ToastError, fmt.Sprintf("Reference import failed: %v", err), 5*time.Second)
			}
			return
		}
		path = strings.TrimSpace(path)
		if path == "" {
			return
		}
		opts := cadimport.ImportOptions{
			Name: filepath.Base(path),
			Kind: kind,
		}
		s.ctrl.ImportReferenceEnvelopeAsync(context.Background(), path, opts, func(env *cadimport.ReferenceEnvelope, err error) {
			if err != nil {
				s.ctrl.LogConsole("IMPORT", "Reference envelope import failed: %v", err)
				s.ctrl.PushToast(appbase.ToastError, fmt.Sprintf("Reference import failed: %v", err), 5*time.Second)
				return
			}
			s.ctrl.LogConsole("IMPORT", "Imported %s reference envelope %q (%d tris)", kind, env.Name, env.TriangleCnt)
			s.ctrl.PushToast(appbase.ToastSuccess, fmt.Sprintf("Imported %s: %s", kind, env.Name), 4*time.Second)
			toggles := panels.ControllerWave56Toggles(s.ctrl)
			toggles.ShowEnvelopes = true
			panels.SetControllerWave56Toggles(s.ctrl, toggles)
		})
	}()
}

func (s *ideShell) startWave4ImportRocketMotor() {
	go func() {
		path, err := pickOpenFile("Import Rocket Motor (.eng / .rse)", "Rocket Motor (*.eng;*.rse)", "*.eng")
		if err != nil {
			if !errors.Is(err, filedialog.ErrCanceled) {
				s.ctrl.PushToast(appbase.ToastError, fmt.Sprintf("Motor import failed: %v", err), 5*time.Second)
			}
			return
		}
		path = strings.TrimSpace(path)
		if path == "" {
			return
		}
		if mp, ok := s.registry["mission_perf"].(*panels.MissionPanel); ok && mp != nil {
			data, readErr := os.ReadFile(path)
			if readErr != nil {
				s.ctrl.LogConsole("MISSION", "Motor read failed: %v", readErr)
				s.ctrl.PushToast(appbase.ToastError, fmt.Sprintf("Motor read failed: %v", readErr), 5*time.Second)
				return
			}
			if err := mp.LoadMotorBytes(filepath.Base(path), data); err != nil {
				s.ctrl.LogConsole("MISSION", "Motor parse failed: %v", err)
				s.ctrl.PushToast(appbase.ToastError, fmt.Sprintf("Motor parse failed: %v", err), 5*time.Second)
				return
			}
			s.ctrl.LogConsole("MISSION", "Imported rocket motor <- %s", path)
			s.ctrl.PushToast(appbase.ToastSuccess, fmt.Sprintf("Loaded motor %s", filepath.Base(path)), 4*time.Second)
			s.ctrl.MarkDirty(uiapp.DirtyLayout)
		}
	}()
}
