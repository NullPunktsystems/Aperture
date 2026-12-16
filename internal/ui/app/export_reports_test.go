package app

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
)

func TestTabularExportsCSVAndJSONRoundTrip(t *testing.T) {
	evalgate.Reset()
	t.Cleanup(evalgate.Reset)

	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	// Seed telemetry history with a sample + NaN guard check.
	ctrl.mu.Lock()
	ctrl.TelemHistory = []TelemetryFrame{
		{
			TimeSec: 1.5,
			PosLLA:  [3]float64{37.6, -122.4, 1500.0},
			VelNED:  [3]float64{55.0, 0.0, -0.5},
			Vtas:    55.0,
			Vcas:    52.0,
			Mach:    0.16,
			Alpha:   0.05,
			Beta:    0.0,
			Nz:      1.02,
			Thrust:  1800.0,
			Mass:    1043.0,
			CG:      [3]float64{2.1, 0.0, 0.1},
		},
		{
			TimeSec: 2.0,
			Vtas:    math.NaN(),
			Mach:    math.Inf(1),
		},
	}
	ctrl.mu.Unlock()

	cases := []struct {
		kind    ExportDatasetKind
		minCols int
	}{
		{ExportDatasetPolars, 5},
		{ExportDatasetStability, 3},
		{ExportDatasetMassSAWE, 13},
		{ExportDatasetTelemetry, 22},
	}

	for _, tc := range cases {
		t.Run(string(tc.kind)+"_csv", func(t *testing.T) {
			raw, err := ctrl.ExportDatasetBytes(tc.kind, ExportFormatCSV)
			if err != nil {
				t.Fatalf("ExportDatasetBytes(%s, csv): %v", tc.kind, err)
			}
			rows, err := csv.NewReader(bytes.NewReader(raw)).ReadAll()
			if err != nil {
				t.Fatalf("parse CSV %s: %v", tc.kind, err)
			}
			if len(rows) < 2 {
				t.Fatalf("expected header + >=1 data row for %s, got %d rows", tc.kind, len(rows))
			}
			if len(rows[0]) < tc.minCols {
				t.Fatalf("expected >=%d columns for %s, got %d", tc.minCols, tc.kind, len(rows[0]))
			}
			if bytes.Contains(raw, []byte("NaN")) || bytes.Contains(raw, []byte("Inf")) {
				t.Fatalf("CSV %s contains non-finite values", tc.kind)
			}
		})

		t.Run(string(tc.kind)+"_json", func(t *testing.T) {
			raw, err := ctrl.ExportDatasetBytes(tc.kind, ExportFormatJSON)
			if err != nil {
				t.Fatalf("ExportDatasetBytes(%s, json): %v", tc.kind, err)
			}
			var decoded map[string]any
			if err := json.Unmarshal(raw, &decoded); err != nil {
				t.Fatalf("unmarshal JSON %s: %v", tc.kind, err)
			}
			if _, ok := decoded["schema_version"]; !ok {
				t.Fatalf("JSON %s missing schema_version", tc.kind)
			}
		})
	}

	// Verify typed round-trip on AeroPolarsExport and SAWEMassExport.
	polRaw, err := ctrl.ExportDatasetBytes(ExportDatasetPolars, ExportFormatJSON)
	if err != nil {
		t.Fatalf("polars json: %v", err)
	}
	var pol AeroPolarsExport
	if err := json.Unmarshal(polRaw, &pol); err != nil {
		t.Fatalf("unmarshal polars: %v", err)
	}
	if len(pol.Points) < 2 {
		t.Fatalf("expected >=2 polar points, got %d", len(pol.Points))
	}

	saweRaw, err := ctrl.ExportDatasetBytes(ExportDatasetMassSAWE, ExportFormatJSON)
	if err != nil {
		t.Fatalf("sawe json: %v", err)
	}
	var sawe SAWEMassExport
	if err := json.Unmarshal(saweRaw, &sawe); err != nil {
		t.Fatalf("unmarshal sawe: %v", err)
	}
	if sawe.TotalMassKg <= 0 {
		t.Fatalf("expected positive TotalMassKg, got %v", sawe.TotalMassKg)
	}
}

func TestAeroStabilitySummaryReportMarkdownAndPDF(t *testing.T) {
	evalgate.Reset()
	t.Cleanup(evalgate.Reset)

	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}

	mdBytes, err := ctrl.ExportDatasetBytes(ExportDatasetSummaryReport, ExportFormatMarkdown)
	if err != nil {
		t.Fatalf("Markdown report: %v", err)
	}
	md := string(mdBytes)
	for _, want := range []string{
		"# Aperture Aero & Stability Summary Report:",
		"## 1. 3-View Principal Dimensions",
		"## 2. Mass, CG & SAWE RP-8A Inertia Breakdown",
		"## 3. Aerodynamic Polars",
		"## 4. Stability Derivatives & Trim",
		"## 5. Flight Control & Structural Margins",
	} {
		if !strings.Contains(md, want) {
			t.Fatalf("Markdown report missing section %q", want)
		}
	}

	pdfBytes, err := ctrl.ExportDatasetBytes(ExportDatasetSummaryReport, ExportFormatPDF)
	if err != nil {
		t.Fatalf("PDF report: %v", err)
	}
	if !bytes.HasPrefix(pdfBytes, []byte("%PDF-")) {
		t.Fatalf("PDF report missing %%PDF- header, got %q", pdfBytes[:min(16, len(pdfBytes))])
	}
	if len(pdfBytes) < 1024 {
		t.Fatalf("PDF report unexpectedly small: %d bytes", len(pdfBytes))
	}

	// Verify atomic write via ExportDatasetToPath.
	outPath := filepath.Join(t.TempDir(), "summary_report.pdf")
	if err := ctrl.ExportDatasetToPath(ExportDatasetSummaryReport, ExportFormatPDF, outPath); err != nil {
		t.Fatalf("ExportDatasetToPath: %v", err)
	}
	diskBytes, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if !bytes.HasPrefix(diskBytes, []byte("%PDF-")) {
		t.Fatalf("written PDF missing header")
	}
}

func TestExportsEnforceProEvalGate(t *testing.T) {
	evalgate.Reset()
	t.Cleanup(evalgate.Reset)
	evalgate.EnforceInTests(true)

	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}

	pairs := []struct {
		kind ExportDatasetKind
		fmt  ExportDataFormat
	}{
		{ExportDatasetPolars, ExportFormatCSV},
		{ExportDatasetPolars, ExportFormatJSON},
		{ExportDatasetStability, ExportFormatCSV},
		{ExportDatasetMassSAWE, ExportFormatJSON},
		{ExportDatasetTelemetry, ExportFormatCSV},
		{ExportDatasetSummaryReport, ExportFormatMarkdown},
		{ExportDatasetSummaryReport, ExportFormatPDF},
	}
	for _, p := range pairs {
		if _, err := ctrl.ExportDatasetBytes(p.kind, p.fmt); !errors.Is(err, evalgate.ErrLicenseRequired) {
			t.Fatalf("ExportDatasetBytes(%s, %s) expected ErrLicenseRequired, got %v", p.kind, p.fmt, err)
		}
	}

	outPath := filepath.Join(t.TempDir(), "blocked.csv")
	if err := ctrl.ExportDatasetToPath(ExportDatasetPolars, ExportFormatCSV, outPath); !errors.Is(err, evalgate.ErrLicenseRequired) {
		t.Fatalf("ExportDatasetToPath expected ErrLicenseRequired, got %v", err)
	}
	if !ctrl.ConsumeLicenseModalRequest() {
		t.Fatalf("expected ExportDatasetToPath license denial to request License modal")
	}
	if _, err := os.Stat(outPath); !os.IsNotExist(err) {
		t.Fatalf("blocked export must not create file on disk")
	}
}
