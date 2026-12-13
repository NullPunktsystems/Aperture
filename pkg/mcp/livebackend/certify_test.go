//go:build internal_research

package livebackend_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/blueprint/dfm"
	"github.com/NullPunktsystems/Aperture/pkg/mcp"
	"github.com/NullPunktsystems/Aperture/pkg/mcp/livebackend"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	radarbridge "github.com/NullPunktsystems/Aperture/pkg/radar/bridge"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
)

func decodeToolJSON(t *testing.T, ctr *mcp.CallToolResult) map[string]any {
	t.Helper()
	if ctr == nil || len(ctr.Content) == 0 {
		t.Fatal("empty tool result")
	}
	if ctr.IsError {
		t.Fatalf("unexpected tool error: %s", ctr.Content[0].Text)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(ctr.Content[0].Text), &out); err != nil {
		t.Fatalf("unmarshal tool JSON: %v\nraw: %s", err, ctr.Content[0].Text)
	}
	return out
}

func assertSpatialFeedbackPresent(t *testing.T, toolName string, out map[string]any) {
	t.Helper()
	for _, key := range []string{"part_bbox_m", "fuselage_envelope_at_x", "buildability", "physics_pulse"} {
		if _, ok := out[key]; !ok {
			t.Fatalf("%s missing %q in response: %+v", toolName, key, out)
		}
	}
}

func verifyContactSheetPNG(t *testing.T, path string, expectCrimson bool) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read contact sheet %q: %v", path, err)
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("decode contact sheet PNG %q: %v", path, err)
	}
	b := img.Bounds()
	if b.Dx() != 1280 || b.Dy() != 720 {
		t.Fatalf("contact sheet dims = %dx%d, want 1280x720", b.Dx(), b.Dy())
	}

	colors := make(map[uint32]struct{})
	crimsonPixels := 0
	for y := b.Min.Y; y < b.Max.Y; y += 2 {
		for x := b.Min.X; x < b.Max.X; x += 2 {
			r, g, bl, _ := img.At(x, y).RGBA()
			r8, g8, b8 := uint8(r>>8), uint8(g>>8), uint8(bl>>8)
			colors[uint32(r8)<<16|uint32(g8)<<8|uint32(b8)] = struct{}{}
			if r8 > 150 && g8 < 95 && b8 < 95 {
				crimsonPixels++
			}
		}
	}
	if len(colors) < 12 {
		t.Fatalf("contact sheet appears blank/flat: only %d distinct colors", len(colors))
	}
	if expectCrimson && crimsonPixels < 15 {
		t.Fatalf("expected crimson-red highlight pixels for failing component, found only %d", crimsonPixels)
	}
}

func TestClosedLoopDetachedWingFeedbackAndCertify(t *testing.T) {
	srv := mcp.NewServer(mcp.ServerConfig{Backend: livebackend.New()})
	defer srv.Shutdown()

	// Start from a validated F-16 fighter baseline so fuselage, empennage, propulsion,
	// mass, and controls are physically complete, then test every mutation feedback loop.
	callMCPTool(t, srv, "project_create", map[string]any{
		"path":           filepath.Join(t.TempDir(), "f16_certify.aperture"),
		"name":           "Certify Test Fighter",
		"template":       "f16_tp1538",
		"aircraft_class": "fighter",
	})

	// 1. Verify fuselage_upsert, engine_configure_cycle, control_surface_upsert,
	// and hardware_place_or_move all auto-return SpatialFeedback.
	fusOut := decodeToolJSON(t, callMCPTool(t, srv, "fuselage_upsert", map[string]any{
		"id":           "fuselage",
		"role":         "fuselage",
		"origin_cad_m": []any{0.0, 0.0, 0.0},
		"stations": []any{
			map[string]any{"x_m": 0.0, "z_center_m": 0.0, "width_m": 0.16, "height_m": 0.16},
			map[string]any{"x_m": 3.0, "z_center_m": 0.08, "width_m": 1.30, "height_m": 1.25},
			map[string]any{"x_m": 7.5, "z_center_m": 0.05, "width_m": 1.70, "height_m": 1.50},
			map[string]any{"x_m": 12.0, "z_center_m": 0.0, "width_m": 1.40, "height_m": 1.30},
			map[string]any{"x_m": 15.0, "z_center_m": 0.0, "width_m": 0.90, "height_m": 0.90},
		},
	}))
	assertSpatialFeedbackPresent(t, "fuselage_upsert", fusOut)

	engOut := decodeToolJSON(t, callMCPTool(t, srv, "engine_configure_cycle", map[string]any{
		"id":            "f110_ge",
		"cycle_type":    "turbofan_low_bpr_ab",
		"count":         1,
		"station_cad_m": []any{11.5, 0.0, 0.0},
		"design_point": map[string]any{
			"mass_flow_kg_s": 115.0,
			"opr":            28.0,
			"bpr":            0.75,
			"tit_k":          1720.0,
			"afterburner":    true,
		},
	}))
	assertSpatialFeedbackPresent(t, "engine_configure_cycle", engOut)

	ctrlOut := decodeToolJSON(t, callMCPTool(t, srv, "control_surface_upsert", map[string]any{
		"id":                 "aileron_main",
		"parent_wing_id":     "main_wing",
		"type":               "aileron",
		"symmetry_mode":      "antisymmetric",
		"eta_inboard":        0.35,
		"eta_outboard":       0.90,
		"chord_fraction":     0.25,
		"min_deflection_deg": -21.5,
		"max_deflection_deg": 21.5,
	}))
	assertSpatialFeedbackPresent(t, "control_surface_upsert", ctrlOut)

	hwOut := decodeToolJSON(t, callMCPTool(t, srv, "hardware_place_or_move", map[string]any{
		"action": "clear_all",
	}))
	assertSpatialFeedbackPresent(t, "hardware_place_or_move", hwOut)

	// 2. Deliberately detach the main_wing far outboard (Y=2.60m where fuselage half-width is ~0.85m).
	detachedOut := decodeToolJSON(t, callMCPTool(t, srv, "wing_upsert", map[string]any{
		"id":           "main_wing",
		"role":         "main_wing",
		"symmetry":     "xz_mirror",
		"origin_cad_m": []any{5.2, 2.60, 0.05},
		"sections": []any{
			map[string]any{"span_m": 0.0, "chord_m": 4.2, "sweep_le_deg": 40.0, "dihedral_deg": 0.0, "twist_deg": 0.0, "airfoil_id": "NACA 64A204"},
			map[string]any{"span_m": 4.72, "chord_m": 0.92, "sweep_le_deg": 40.0, "dihedral_deg": 0.0, "twist_deg": -2.0, "airfoil_id": "NACA 64A204"},
		},
	}))
	assertSpatialFeedbackPresent(t, "wing_upsert(detached)", detachedOut)

	buildDetached := detachedOut["buildability"].(map[string]any)
	if buildDetached["status"] != "UNBUILDABLE" {
		t.Fatalf("detached wing buildability.status = %v, want UNBUILDABLE", buildDetached["status"])
	}
	if buildDetached["buildable"] != false {
		t.Fatalf("detached wing buildability.buildable = %v, want false", buildDetached["buildable"])
	}
	envSamples := detachedOut["fuselage_envelope_at_x"].([]any)
	if len(envSamples) != 3 {
		t.Fatalf("expected 3 fuselage_envelope_at_x samples (root_le, mid_chord, root_te), got %d", len(envSamples))
	}
	midSample := envSamples[1].(map[string]any)
	halfWidthY := midSample["half_width_y_m"].(float64)
	if halfWidthY < 0.70 || halfWidthY > 0.95 {
		t.Fatalf("unexpected fuselage half_width_y_m at mid_chord: %.3f", halfWidthY)
	}

	// Extract concrete numeric origin_cad_m[1] <= X.XXm guidance from fix_hint.
	blockers := buildDetached["blockers"].([]any)
	if len(blockers) == 0 {
		t.Fatal("expected at least 1 buildability blocker for detached wing")
	}
	var wingFixHint string
	for _, rawB := range blockers {
		bm := rawB.(map[string]any)
		if bm["component_id"] == "main_wing" {
			wingFixHint, _ = bm["fix_hint"].(string)
			break
		}
	}
	if wingFixHint == "" {
		t.Fatalf("missing fix_hint for detached main_wing in blockers: %+v", blockers)
	}
	reY := regexp.MustCompile(`origin_cad_m\[1\] <= ([0-9]+\.[0-9]+)m`)
	mY := reY.FindStringSubmatch(wingFixHint)
	if len(mY) != 2 {
		t.Fatalf("fix_hint missing concrete numeric origin_cad_m[1] <= X.XXm guidance: %q", wingFixHint)
	}
	suggestedY, err := strconv.ParseFloat(mY[1], 64)
	if err != nil {
		t.Fatalf("parse suggestedY from %q: %v", wingFixHint, err)
	}

	// 3. Certify detached fighter -> must return certifiable=false and a 4-view PNG with crimson highlight.
	detachedProofDir := "/tmp/aperture-certify-proof/detached"
	certDetached := decodeToolJSON(t, callMCPTool(t, srv, "aircraft_certify_build", map[string]any{
		"output_dir": detachedProofDir,
	}))
	if certDetached["certifiable"] != false {
		t.Fatalf("detached fighter certifiable = %v, want false", certDetached["certifiable"])
	}
	detachedPNG, _ := certDetached["contact_sheet_png"].(string)
	verifyContactSheetPNG(t, detachedPNG, true)

	// 4. Move main_wing into the exact Y coordinate suggested by fix_hint -> BUILDABLE & certifiable=true!
	attachedOut := decodeToolJSON(t, callMCPTool(t, srv, "wing_upsert", map[string]any{
		"id":           "main_wing",
		"role":         "main_wing",
		"symmetry":     "xz_mirror",
		"origin_cad_m": []any{5.2, suggestedY, 0.05},
		"sections": []any{
			map[string]any{"span_m": 0.0, "chord_m": 4.2, "sweep_le_deg": 40.0, "dihedral_deg": 0.0, "twist_deg": 0.0, "airfoil_id": "NACA 64A204"},
			map[string]any{"span_m": 4.72, "chord_m": 0.92, "sweep_le_deg": 40.0, "dihedral_deg": 0.0, "twist_deg": -2.0, "airfoil_id": "NACA 64A204"},
		},
	}))
	buildAttached := attachedOut["buildability"].(map[string]any)
	if buildAttached["status"] != "BUILDABLE" {
		t.Fatalf("attached wing buildability.status = %v (blockers=%+v), want BUILDABLE", buildAttached["status"], buildAttached["blockers"])
	}
	if buildAttached["buildable"] != true {
		t.Fatalf("attached wing buildability.buildable = %v, want true", buildAttached["buildable"])
	}

	proofDir := "/tmp/aperture-certify-proof"
	certFixed := decodeToolJSON(t, callMCPTool(t, srv, "aircraft_certify_build", map[string]any{
		"output_dir": proofDir,
	}))
	if certFixed["certifiable"] != true {
		t.Fatalf("fixed fighter certifiable = %v, want true; checks=%+v hints=%+v",
			certFixed["certifiable"], certFixed["checks"], certFixed["fix_hints"])
	}
	if int(certFixed["passed_checks"].(float64)) != 3 || int(certFixed["total_checks"].(float64)) != 3 {
		t.Fatalf("expected 3/3 passed checks, got %v/%v", certFixed["passed_checks"], certFixed["total_checks"])
	}
	fixedPNG, _ := certFixed["contact_sheet_png"].(string)
	wantPath := filepath.Join(proofDir, "contact_sheet.png")
	if fixedPNG != wantPath {
		t.Fatalf("contact_sheet_png = %q, want %q", fixedPNG, wantPath)
	}
	verifyContactSheetPNG(t, fixedPNG, false)
}

func TestAircraftCertifyBuildSecurityAndInlineBase64(t *testing.T) {
	srv := mcp.NewServer(mcp.ServerConfig{Backend: livebackend.New()})
	defer srv.Shutdown()

	callMCPTool(t, srv, "project_create", map[string]any{
		"path":           filepath.Join(t.TempDir(), "c172.aperture"),
		"name":           "C172 Certify",
		"template":       "c172",
		"aircraft_class": "ga",
	})

	// Reject path traversal and outside-temp paths.
	badDirs := []string{
		"../escape",
		"/etc/aperture-certify",
		os.TempDir() + "/../etc",
	}
	for _, bad := range badDirs {
		t.Run("reject_"+bad, func(t *testing.T) {
			paramsBytes, _ := json.Marshal(map[string]any{
				"name": "aircraft_certify_build",
				"arguments": map[string]any{
					"output_dir": bad,
				},
			})
			resp := srv.HandleRequest(context.Background(), &mcp.Request{
				JSONRPC: "2.0",
				ID:      json.RawMessage(`99`),
				Method:  "tools/call",
				Params:  paramsBytes,
			})
			if resp.Error != nil {
				return
			}
			ctr := resp.Result.(*mcp.CallToolResult)
			if !ctr.IsError {
				t.Fatalf("expected error for unsafe output_dir %q, got success: %s", bad, ctr.Content[0].Text)
			}
		})
	}

	// Verify inline base64 mode returns valid PNG image block.
	ctr := callMCPTool(t, srv, "aircraft_certify_build", map[string]any{
		"output_dir":           filepath.Join(t.TempDir(), "inline"),
		"return_inline_base64": true,
	})
	if len(ctr.Content) != 2 {
		t.Fatalf("expected 2 content blocks with return_inline_base64=true, got %d", len(ctr.Content))
	}
	if ctr.Content[1].Type != "image" || ctr.Content[1].MimeType != "image/png" {
		t.Fatalf("unexpected image block metadata: %+v", ctr.Content[1])
	}
	decoded, err := base64.StdEncoding.DecodeString(ctr.Content[1].Data)
	if err != nil {
		t.Fatalf("base64 decode inline PNG: %v", err)
	}
	if !strings.HasPrefix(string(decoded), "\x89PNG") {
		t.Fatal("decoded inline bytes do not start with PNG signature")
	}
}

func TestAllFiveReferencePresetsCertifyCleanly(t *testing.T) {
	presets := []struct {
		name     string
		template string
		class    string
		build    func() (*model.AircraftModel, error)
	}{
		{"Ref1C172", "c172", "ga", refdata.Ref1C172},
		{"Ref2B747", "b747_100", "transport", refdata.Ref2B747},
		{"Ref3F16", "f16_tp1538", "fighter", refdata.Ref3F16},
		{"Ref4HALE", "hale_uav", "uav", refdata.Ref4HALE},
		{"Ref5Stealth", "5thgen_stealth", "fighter", radarbridge.Build5thGenStealthFighter},
	}

	for _, tc := range presets {
		t.Run(tc.name, func(t *testing.T) {
			ac, err := tc.build()
			if err != nil {
				t.Fatalf("build %s: %v", tc.name, err)
			}
			// 1. Verify DFM buildability passes with 0 blockers.
			rep := dfm.EvaluateBuildability(ac, nil)
			if rep.BlockerCount != 0 {
				t.Errorf("%s DFM blockers = %d, want 0; report=%+v", tc.name, rep.BlockerCount, rep)
			}
			if tc.name == "Ref5Stealth" {
				foundCanopy := false
				for _, f := range ac.Geometry.Fuselages {
					if f.IsCanopy() && len(f.Sections) >= 3 {
						foundCanopy = true
						break
					}
				}
				if !foundCanopy {
					t.Errorf("Ref5Stealth missing 3D canopy FuselageSpec with Role=canopy")
				}
			}

			// 2. Verify MCP aircraft_certify_build certifies cleanly with positive Dutch Roll & realistic L/D.
			srv := mcp.NewServer(mcp.ServerConfig{Backend: livebackend.New()})
			defer srv.Shutdown()
			callMCPTool(t, srv, "project_create", map[string]any{
				"path":           filepath.Join(t.TempDir(), tc.name+".aperture"),
				"name":           tc.name,
				"template":       tc.template,
				"aircraft_class": tc.class,
			})
			cert := decodeToolJSON(t, callMCPTool(t, srv, "aircraft_certify_build", map[string]any{
				"output_dir": filepath.Join(t.TempDir(), "cert"),
			}))
			if cert["certifiable"] != true {
				t.Fatalf("%s certifiable = %v, want true; checks=%+v hints=%+v",
					tc.name, cert["certifiable"], cert["checks"], cert["fix_hints"])
			}
			if fq, ok := cert["flying_qualities"].(map[string]any); ok {
				if avail, _ := fq["available"].(bool); avail {
					if drZeta, ok := fq["dutch_roll_zeta"].(float64); ok && drZeta < 0 {
						t.Errorf("%s divergent Dutch Roll zeta=%.4f < 0", tc.name, drZeta)
					}
				}
			}
			if checks, ok := cert["checks"].([]any); ok {
				for _, raw := range checks {
					cm := raw.(map[string]any)
					if cm["id"] == "aero_stability" {
						metrics := cm["metrics"].(map[string]any)
						ld := metrics["lift_to_drag"].(float64)
						t.Logf("%s aero_stability: L/D=%.2f, summary=%s", tc.name, ld, cm["summary"])
						if ld < 5.0 {
							t.Errorf("%s L/D = %.2f < 5.0", tc.name, ld)
						}
					}
				}
			}
		})
	}
}

func TestBuiltUpHardwareMassAndLowLDTruthGate(t *testing.T) {
	srv := mcp.NewServer(mcp.ServerConfig{Backend: livebackend.New()})
	defer srv.Shutdown()

	callMCPTool(t, srv, "aircraft_new_blank", map[string]any{
		"name":  "Blank Hardware Mass Truth Fighter",
		"class": "fighter",
	})
	callMCPTool(t, srv, "fuselage_upsert", map[string]any{
		"id":           "fuselage",
		"role":         "fuselage",
		"origin_cad_m": []any{0.0, 0.0, 0.0},
		"stations": []any{
			map[string]any{"x_m": 0.0, "z_center_m": 0.0, "width_m": 0.12, "height_m": 0.12},
			map[string]any{"x_m": 4.0, "z_center_m": 0.05, "width_m": 1.80, "height_m": 1.45},
			map[string]any{"x_m": 11.0, "z_center_m": 0.05, "width_m": 2.00, "height_m": 1.50},
			map[string]any{"x_m": 16.0, "z_center_m": 0.0, "width_m": 1.10, "height_m": 1.00},
		},
	})
	callMCPTool(t, srv, "wing_upsert", map[string]any{
		"id":           "main_wing",
		"role":         "main_wing",
		"symmetry":     "xz_mirror",
		"origin_cad_m": []any{6.0, 0.5, 0.0},
		"sections": []any{
			map[string]any{"span_m": 0.0, "chord_m": 4.5, "sweep_le_deg": 35.0, "dihedral_deg": 0.0, "airfoil_id": "NACA 0006"},
			map[string]any{"span_m": 5.0, "chord_m": 1.2, "sweep_le_deg": 35.0, "dihedral_deg": 0.0, "airfoil_id": "NACA 0006"},
		},
	})
	// Install real heavy hardware inside the blank plane (which has empty m.MassItems).
	callMCPTool(t, srv, "hardware_place_or_move", map[string]any{
		"action":       "add",
		"id":           "main_engine",
		"catalog_id":   "f119_pw_100",
		"position_cad": []any{11.5, 0.0, 0.0},
	})

	massOut := decodeToolJSON(t, callMCPTool(t, srv, "mass_compute_cg_inertia", map[string]any{}))
	totalMass := massOut["total_mass_kg"].(float64)
	cg := massOut["cg_cad_m"].([]any)
	cgX := cg[0].(float64)
	if totalMass < 2000.0 {
		t.Fatalf("blank aircraft with F119 hardware reported mass=%.1f kg (looks like bogus 1000kg fallback)", totalMass)
	}
	if cgX < 4.0 || cgX > 14.0 {
		t.Fatalf("blank aircraft with F119 hardware reported CG X=%.2f m (looks like bogus X=0 fallback)", cgX)
	}

	// Certify should evaluate aero_stability against the real built-up CG & mass, not 1000 kg / X=0.
	cert := decodeToolJSON(t, callMCPTool(t, srv, "aircraft_certify_build", map[string]any{
		"output_dir": filepath.Join(t.TempDir(), "cert_hw"),
	}))
	checks := cert["checks"].([]any)
	for _, raw := range checks {
		cm := raw.(map[string]any)
		if cm["id"] == "aero_stability" {
			metrics := cm["metrics"].(map[string]any)
			evalMass := metrics["eval_mass_kg"].(float64)
			evalCGX := metrics["eval_cg_x_m"].(float64)
			if evalMass < 2000.0 {
				t.Errorf("aero_stability eval_mass_kg = %.1f, want built-up hardware mass > 2000 kg", evalMass)
			}
			if evalCGX < 4.0 {
				t.Errorf("aero_stability eval_cg_x_m = %.2f, want built-up CG X > 4.0 m", evalCGX)
			}
		}
	}
}
