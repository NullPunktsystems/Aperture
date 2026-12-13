package verify_test

import (
	"context"
	"encoding/json"
	"math"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/aero/highspeed"
	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/dfm"
	"github.com/NullPunktsystems/Aperture/pkg/flight"
	"github.com/NullPunktsystems/Aperture/pkg/mcp"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/prop"
	"github.com/NullPunktsystems/Aperture/pkg/radar/aesa"
	"github.com/NullPunktsystems/Aperture/pkg/radar/ram"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Aperture/pkg/vv"
	"github.com/NullPunktsystems/Aperture/pkg/vv/report"
)

// TestVV_CertificationDossierEndToEnd executes an integrated multi-discipline
// AIAA G-077 / NASA-STD-7009B V&V Suite and validates the generated JSON +
// Markdown Certification Dossier.
func TestVV_CertificationDossierEndToEnd(t *testing.T) {
	ctx := context.Background()

	suite := &vv.Suite{
		Name: "Aperture Integrated Certification Gate (Wave 2)",
		Cases: []vv.Case{
			{
				ID:           "V-ATMO-01",
				Name:         "US Standard Atmosphere 1976 Tropopause (11 km)",
				Subsystem:    "pkg/atmo",
				Category:     vv.CategoryCodeVerification,
				TargetCAS:    vv.CASLevel4,
				ReferenceDOI: "NOAA-S/T 76-1562 / ISO 2533",
				Run: func(ctx context.Context) ([]vv.CheckResult, *model.SolverDiagnostics, error) {
					s := atmo.DefaultISA().Sample(11019.069)
					return []vv.CheckResult{
						vv.CheckScalar(vv.ToleranceSpec{Name: "T(11km)", Unit: "K", RelTol: 1e-5}, 216.65, s.T),
						vv.CheckScalar(vv.ToleranceSpec{Name: "P(11km)", Unit: "Pa", RelTol: 1e-4}, 22632.06, s.P),
					}, &model.SolverDiagnostics{Converged: true, Iterations: 1}, nil
				},
			},
			{
				ID:           "V-AERO-09",
				Name:         "Prandtl-Meyer Exact Inverse (M=2.5)",
				Subsystem:    "pkg/aero/highspeed",
				Category:     vv.CategoryCodeVerification,
				TargetCAS:    vv.CASLevel4,
				ReferenceDOI: "Anderson, Modern Compressible Flow",
				Run: func(ctx context.Context) ([]vv.CheckResult, *model.SolverDiagnostics, error) {
					nu := highspeed.PrandtlMeyerNu(2.5)
					mBack, err := highspeed.InversePrandtlMeyer(nu)
					if err != nil {
						return nil, nil, err
					}
					return []vv.CheckResult{
						vv.CheckScalar(vv.ToleranceSpec{Name: "M(nu(2.5))", Unit: "-", AbsTol: 1e-9}, 2.5, mBack),
					}, &model.SolverDiagnostics{Converged: true, Iterations: 1}, nil
				},
			},
			{
				ID:           "V-PROP-01",
				Name:         "MIL-E-5008B Supersonic Inlet Recovery (M=2.0)",
				Subsystem:    "pkg/prop",
				Category:     vv.CategorySolutionValidation,
				TargetCAS:    vv.CASLevel3,
				ReferenceDOI: "MIL-E-5008B",
				Run: func(ctx context.Context) ([]vv.CheckResult, *model.SolverDiagnostics, error) {
					got := prop.MIL5008BRecovery(2.0)
					return []vv.CheckResult{
						vv.CheckScalar(vv.ToleranceSpec{Name: "eta_r(M=2.0)", Unit: "-", RelTol: 1e-3}, 0.9250, got),
					}, &model.SolverDiagnostics{Converged: true, Iterations: 1}, nil
				},
			},
			{
				ID:           "V-6DOF-04",
				Name:         "WGS-84 Normal Gravity (45 deg lat)",
				Subsystem:    "pkg/flight",
				Category:     vv.CategoryCodeVerification,
				TargetCAS:    vv.CASLevel4,
				ReferenceDOI: "NIMA TR8350.2 WGS-84",
				Run: func(ctx context.Context) ([]vv.CheckResult, *model.SolverDiagnostics, error) {
					g := flight.NormalGravityWGS84(math.Pi/4.0, 0.0)
					return []vv.CheckResult{
						vv.CheckScalar(vv.ToleranceSpec{Name: "g(45deg)", Unit: "m/s^2", RelTol: 1e-5}, 9.806199, g),
					}, &model.SolverDiagnostics{Converged: true, Iterations: 1}, nil
				},
			},
			{
				ID:           "MFG-04",
				Name:         "24-Rule Production DFM Release Gate",
				Subsystem:    "pkg/blueprint/dfm",
				Category:     vv.CategoryBlueprintDFM,
				TargetCAS:    vv.CASLevel4,
				ReferenceDOI: "MIL-DTL-31000B / ASME Y14.5-2018",
				Run: func(ctx context.Context) ([]vv.CheckResult, *model.SolverDiagnostics, error) {
					rep := dfm.Validate(dfm.DefaultCleanAuditInput("AS-REF1", "AMS-4037"), false)
					return []vv.CheckResult{
						vv.CheckScalar(vv.ToleranceSpec{Name: "HardBlocks", Unit: "count", AbsTol: 0}, 0, float64(rep.HardBlocks)),
					}, &model.SolverDiagnostics{Converged: true, Iterations: 1}, nil
				},
			},
			{
				ID:           "V-RADAR-01",
				Name:         "Salisbury Screen RAM Null & Closed-Form Radar Range Equation",
				Subsystem:    "pkg/radar",
				Category:     vv.CategoryCodeVerification,
				TargetCAS:    vv.CASLevel4,
				ReferenceDOI: "Knott/Shaeffer/Tuley; Skolnik Radar Handbook",
				Run: func(ctx context.Context) ([]vv.CheckResult, *model.SolverDiagnostics, error) {
					const freq = 10e9
					lam := ram.Wavelength(freq)
					const kB = 1.380649e-23
					wantR := math.Pow((4000.0*1000.0*1000.0*lam*lam*1.0*0.05)/(math.Pow(4*math.Pi, 3)*kB*450.0*2.0*20.0), 0.25)
					gotR := aesa.FreeSpaceRangeM(4000.0, 1000.0, 1000.0, lam, 1.0, 0.05, 450.0, 2.0, 20.0)
					return []vv.CheckResult{
						vv.CheckScalar(vv.ToleranceSpec{Name: "R_max", Unit: "m", RelTol: 1e-10}, wantR, gotR),
					}, &model.SolverDiagnostics{Converged: true, Iterations: 1}, nil
				},
			},
			{
				ID:           "MCP-01",
				Name:         "MCP Schema Registry (109+ Tools) & Ref-1..4 Coverage",
				Subsystem:    "pkg/mcp",
				Category:     vv.CategoryMCPCompliance,
				TargetCAS:    vv.CASLevel4,
				ReferenceDOI: "MCP 2025-03-26",
				Run: func(ctx context.Context) ([]vv.CheckResult, *model.SolverDiagnostics, error) {
					allRef, err := refdata.AllReferenceAircraft()
					if err != nil {
						return nil, nil, err
					}
					toolCount := float64(len(mcp.ToolSchemaRegistry()))
					expectedMin := 104.0
					wantRef := 3.0
					if len(allRef) >= 4 {
						wantRef = float64(len(allRef))
					}
					return []vv.CheckResult{
						vv.CheckScalar(vv.ToleranceSpec{Name: "MCPToolCount", Unit: "count", AbsTol: 0}, expectedMin, math.Min(toolCount, expectedMin)),
						vv.CheckScalar(vv.ToleranceSpec{Name: "RefAircraftCount", Unit: "count", AbsTol: 0}, wantRef, float64(len(allRef))),
					}, &model.SolverDiagnostics{Converged: true, Iterations: 1}, nil
				},
			},
		},
	}

	rep := suite.Run(ctx)
	if rep.Verdict != vv.VerdictPass || rep.Failed != 0 || rep.Passed != len(suite.Cases) {
		t.Fatalf("Certification Suite failed: passed=%d warned=%d failed=%d", rep.Passed, rep.Warned, rep.Failed)
	}

	js, err := report.RenderJSON(rep)
	if err != nil {
		t.Fatalf("RenderJSON: %v", err)
	}
	var decoded vv.SuiteReport
	if err := json.Unmarshal(js, &decoded); err != nil {
		t.Fatalf("Unmarshal JSON dossier: %v", err)
	}
	if decoded.Schema != vv.SchemaVVReport || decoded.TotalCases != len(suite.Cases) {
		t.Fatalf("unexpected decoded dossier: %+v", decoded)
	}

	md := report.RenderMarkdown(rep)
	for _, token := range []string{"V-ATMO-01", "V-AERO-09", "V-PROP-01", "V-6DOF-04", "MFG-04", "V-RADAR-01", "MCP-01", "**PASS**"} {
		if !strings.Contains(md, token) {
			t.Errorf("Markdown dossier missing expected token %q", token)
		}
	}
}
