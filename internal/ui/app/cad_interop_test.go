package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/blueprint/cad"
	cadimport "github.com/NullPunktsystems/Aperture/pkg/cad/import"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

func TestCADInterop_VSP3_CPACS_STEP_And_ReferenceEnvelopes(t *testing.T) {
	evalgate.Reset()
	t.Cleanup(evalgate.Reset)

	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	if err := ctrl.LoadReferenceAircraft("c172"); err != nil {
		t.Fatalf("LoadReferenceAircraft(c172): %v", err)
	}

	dir := t.TempDir()

	// 1. OpenVSP .vsp3 export (async).
	vspPath := filepath.Join(dir, "c172.vsp3")
	vspDone := make(chan error, 1)
	ctrl.ExportOpenVSP3Async(context.Background(), vspPath, func(err error) { vspDone <- err })
	if err := <-vspDone; err != nil {
		t.Fatalf("ExportOpenVSP3Async: %v", err)
	}
	vspRaw, err := os.ReadFile(vspPath)
	if err != nil || !strings.Contains(string(vspRaw), "<Vsp_Geometry>") {
		t.Fatalf("invalid .vsp3 output: err=%v len=%d", err, len(vspRaw))
	}

	// 2. CPACS v3.5 XML export + import round-trip (async).
	cpacsPath := filepath.Join(dir, "c172.cpacs")
	cpacsExpDone := make(chan error, 1)
	ctrl.ExportCPACSAsync(context.Background(), cpacsPath, func(err error) { cpacsExpDone <- err })
	if err := <-cpacsExpDone; err != nil {
		t.Fatalf("ExportCPACSAsync: %v", err)
	}
	type cpacsImpRes struct {
		err  error
		name string
	}
	cpacsImpDone := make(chan cpacsImpRes, 1)
	ctrl.ImportCPACSAsync(context.Background(), cpacsPath, func(m *model.AircraftModel, err error) {
		name := ""
		if m != nil {
			name = m.Meta.Name
		}
		cpacsImpDone <- cpacsImpRes{err: err, name: name}
	})
	impRes := <-cpacsImpDone
	if impRes.err != nil || impRes.name == "" {
		t.Fatalf("ImportCPACSAsync: err=%v name=%q", impRes.err, impRes.name)
	}

	// 3. Extended STEP AP242 export with NURBS patches + LiveHardware solids.
	stepPath := filepath.Join(dir, "c172_nurbs.step")
	stepDone := make(chan error, 1)
	ctrl.ExportSTEPExtendedAsync(context.Background(), stepPath, cad.STEPExportOptions{
		PMI:                   cad.STEPPMIOptions{IncludePMI: true},
		IncludeNURBSPatches:   true,
		IncludeControlCutouts: true,
	}, true, func(err error) { stepDone <- err })
	if err := <-stepDone; err != nil {
		t.Fatalf("ExportSTEPExtendedAsync: %v", err)
	}
	stepRaw, err := os.ReadFile(stepPath)
	if err != nil || !strings.Contains(string(stepRaw), "B_SPLINE_SURFACE_WITH_KNOTS(") {
		t.Fatalf("extended STEP missing NURBS patches: err=%v", err)
	}

	// 4. Import STEP Keep-Out and ASCII STL Keep-In reference envelopes.
	stlPath := filepath.Join(dir, "payload_bay.stl")
	asciiSTL := "solid payload_bay\nfacet normal 0 0 1\nouter loop\nvertex 0 0 0\nvertex 250 0 0\nvertex 250 200 150\nendloop\nendfacet\nendsolid payload_bay\n"
	if err := os.WriteFile(stlPath, []byte(asciiSTL), 0o600); err != nil {
		t.Fatal(err)
	}
	envDone := make(chan error, 1)
	ctrl.ImportReferenceEnvelopeAsync(context.Background(), stlPath, cadimport.ImportOptions{
		Name: "Payload Bay",
		Kind: cadimport.EnvelopeKeepIn,
	}, func(_ *cadimport.ReferenceEnvelope, err error) { envDone <- err })
	if err := <-envDone; err != nil {
		t.Fatalf("ImportReferenceEnvelopeAsync(STL): %v", err)
	}
	if _, err := ctrl.ImportReferenceEnvelopeFile(stepPath, cadimport.ImportOptions{
		Name: "Airframe Reference",
		Kind: cadimport.EnvelopeKeepOut,
	}); err != nil {
		t.Fatalf("ImportReferenceEnvelopeFile(STEP): %v", err)
	}

	envs := ctrl.ReferenceEnvelopesSnapshot()
	if len(envs) != 2 {
		t.Fatalf("expected 2 reference envelopes, got %d", len(envs))
	}
	status := ctrl.CADInteropStatusSnapshot()
	if status.Busy || status.EnvelopeCount != 2 {
		t.Fatalf("unexpected interop status: %+v", status)
	}
	if !ctrl.RemoveReferenceEnvelope(envs[0].ID) {
		t.Fatal("RemoveReferenceEnvelope returned false")
	}
	if len(ctrl.ReferenceEnvelopesSnapshot()) != 1 {
		t.Fatal("expected 1 envelope after removal")
	}
	ctrl.ClearReferenceEnvelopes()
	if len(ctrl.ReferenceEnvelopesSnapshot()) != 0 {
		t.Fatal("expected 0 envelopes after clear")
	}

	// 5. Verify cancelled context returns context.Canceled without blocking.
	cctx, cancel := context.WithCancel(context.Background())
	cancel()
	cancelDone := make(chan error, 1)
	ctrl.ExportOpenVSP3Async(cctx, filepath.Join(dir, "cancelled.vsp3"), func(err error) { cancelDone <- err })
	if err := <-cancelDone; err != context.Canceled {
		t.Fatalf("expected context.Canceled, got %v", err)
	}

	// 6. Verify OpenVSP .vsp3 import round-trip & STEPExportMode selector.
	vspImpDone := make(chan error, 1)
	ctrl.ImportOpenVSP3Async(context.Background(), vspPath, func(_ *model.AircraftModel, err error) { vspImpDone <- err })
	if err := <-vspImpDone; err != nil {
		t.Fatalf("ImportOpenVSP3Async: %v", err)
	}
	if ctrl.STEPExportMode() != cad.STEPModeSolidBRepDFM {
		t.Fatalf("default STEPExportMode = %v, want SolidBRepDFM", ctrl.STEPExportMode())
	}
	ctrl.SetSTEPExportMode(cad.STEPModeNURBSPatches)
	if ctrl.STEPExportMode() != cad.STEPModeNURBSPatches {
		t.Fatalf("updated STEPExportMode = %v, want NURBSPatches", ctrl.STEPExportMode())
	}
}
