// Package blueprint is Aperture's industrial-grade Production Blueprint, CAD+PMI,
// DFM Release Gate, and MIL-DTL-31000B Technical Data Package (TDP) engine.
package blueprint

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/blueprint/bom"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/cad"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/cmm"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/composite"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/dfm"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/flatpattern"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/sheets"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/standards"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/tdp"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/vector"
	"github.com/NullPunktsystems/Gongjang-core/pkg/vehiclesim"
	"github.com/NullPunktsystems/Aperture/pkg/livery"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

// TDPConfig configures a full MIL-DTL-31000B Technical Data Package export.
type TDPConfig struct {
	SheetFormat          standards.SheetFormat
	Units                standards.UnitDisplayMode
	Projection           standards.ProjectionAngle
	AllowPrototypeWaiver bool
	DFMOverride          *dfm.AuditInput
	FastenerJoints       []bom.FastenerJointInput
	WindTunnelScale      float64
	SigningKey           ed25519.PrivateKey
	Livery          *livery.LiverySpec
	VehiclePlant    *vehiclesim.VehiclePlant
	ExtraSheetsFunc func(revID model.RevisionID, provHash model.ProvenanceHash, dfmReport dfm.Report) ([]*vector.SheetDocument, error)
}

// TDPPackage is the complete in-memory and archived production TDP output.
type TDPPackage struct {
	RevisionID     model.RevisionID
	ProvenanceHash model.ProvenanceHash
	DFMReport      dfm.Report
	Sheets         []*vector.SheetDocument
	BOM            bom.ProductionBOM
	PlyBook        composite.PlyBook
	Nesting        flatpattern.NestResult
	CMM            cmm.InspectionPackage
	Bundle         *tdp.BundleResult
}

// ExportTDP executes the complete pure-Go aerospace blueprint pipeline:
// 1) DFM 24-rule validation gate, 2) 1:1 CNC flat-pattern unfolding & nesting,
// 3) Composite ply-book generation, 4) All 7 production drawing sets (PDF/A-1b,
// DXF AC1032, SVG), 5) STEP AP242 Ed.3 + PMI, IGES, wind-tunnel 3MF/STL, VSP3,
// 6) Indented BOM & fastener schedule, 7) CMM QIF/DMIS/CSV, 8) Deterministic
// MIL-DTL-31000B SHA-256 ZIP archive.
func ExportTDP(ctx context.Context, m *model.AircraftModel, cfg TDPConfig) (*TDPPackage, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if m == nil {
		return nil, fmt.Errorf("blueprint: nil AircraftModel")
	}
	if err := evalgate.CheckASMETDPExport(); err != nil {
		return nil, err
	}
	if m.Revision == "" {
		if err := m.Finalize(); err != nil {
			return nil, err
		}
	}
	if cfg.SheetFormat == "" {
		cfg.SheetFormat = standards.FormatISOA1
	}
	if cfg.Units == "" {
		cfg.Units = standards.UnitsDualMM
	}
	if cfg.WindTunnelScale <= 0 {
		cfg.WindTunnelScale = 0.05
	}

	prov, err := model.ComputeProvenanceHash(model.ProvenanceInput{
		AircraftRev:   m.Revision,
		SolverID:      "pkg/blueprint/tdp",
		SolverVersion: "1.0.0",
		SolverConfig: map[string]any{
			"sheet_format": string(cfg.SheetFormat),
			"units":        string(cfg.Units),
			"projection":   string(cfg.Projection),
		},
	})
	if err != nil {
		return nil, err
	}

	// 1. Synthesize representative wingbox ribs & CNC flat patterns + nesting.
	safeID := sanitizeFilenameSlug(m.Meta.ID)
	matl := m.Structure.MaterialSpec
	if matl == "" {
		matl = "AL 7075-T6"
	}
	flatParts := buildWingboxFlatPatterns(safeID, matl)
	nest := flatpattern.NestParts(flatParts, 2438.4, 1219.2, 1.5, true)

	// 2. Composite Ply-Book.
	span := m.Ref.BRef * 0.5
	if span <= 0 {
		span = 5.0
	}
	rootC := m.Ref.CRef * 1.2
	if rootC <= 0 {
		rootC = 2.0
	}
	plyBook := composite.BuildDefaultWingSkinPlyBook(fmt.Sprintf("AS-%s-SKIN-U", m.Meta.ID), span, rootC, rootC*0.45, 12)

	// 3. Indented BOM & Fastener Schedule.
	prodBOM := bom.Generate(m, cfg.FastenerJoints)

	// 4. DFM Release Gate (24 manufacturing rules + physical buildability gate).
	auditIn := dfm.DefaultCleanAuditInput(fmt.Sprintf("AS-%s-00-000", safeID), matl)
	auditIn.PlyDropOffRatio = plyBook.MaxDropOffRatio
	auditIn.MaxBuyToFlyRatio = prodBOM.AvgBuyToFly
	if cfg.DFMOverride != nil {
		auditIn = *cfg.DFMOverride
	}
	dfmReport := dfm.Audit(m, nil, auditIn, cfg.AllowPrototypeWaiver)

	// 5. Generate all 9 Production Sheet Sets (including Set 8 Exterior Livery & Set 9 Vehicle Systems).
	sheetDocs := sheets.GenerateAllSets(m, sheets.Config{
		Format:         cfg.SheetFormat,
		Units:          cfg.Units,
		Projection:     cfg.Projection,
		ReleaseStatus:  dfmReport.ReleaseStatus,
		ProvenanceHash: string(prov),
		DFMSummary:     dfmReport.SummaryLine(),
		Livery:         cfg.Livery,
		VehiclePlant:   cfg.VehiclePlant,
	}, flatParts, plyBook)

	// 5b. Optionally generate extra sheets (e.g., per-part manufacturing plans)
	// before assembling the payload so the deterministic ZIP is built once.
	var extraSheets []*vector.SheetDocument
	if cfg.ExtraSheetsFunc != nil {
		rawExtra, err := cfg.ExtraSheetsFunc(m.Revision, prov, dfmReport)
		if err != nil {
			return nil, err
		}
		for _, doc := range rawExtra {
			if doc != nil {
				extraSheets = append(extraSheets, doc)
			}
		}
	}

	allSheets := sheetDocs
	if len(extraSheets) > 0 {
		allSheets = make([]*vector.SheetDocument, 0, len(sheetDocs)+len(extraSheets))
		for _, doc := range sheetDocs {
			if doc != nil {
				allSheets = append(allSheets, doc)
			}
		}
		allSheets = append(allSheets, extraSheets...)
		totalSheets := len(allSheets)
		for i, doc := range allSheets {
			doc.TitleBlock.SheetNumber = i + 1
			doc.TitleBlock.TotalSheets = totalSheets
		}
	}

	// 6. CMM Inspection Pack.
	cmmPkg := cmm.Generate(m, 8)

	// 7. Assemble MIL-DTL-31000B payload map.
	payload := make(map[string][]byte, len(allSheets)*3+len(flatParts)+16)
	for idx, doc := range allSheets {
		if doc == nil {
			continue
		}
		isExtra := idx >= len(sheetDocs)
		pdfBytes, err := vector.ExportPDFA(doc)
		if err != nil {
			if isExtra {
				return nil, fmt.Errorf("blueprint: export extra sheet pdf %s: %w", doc.SheetID, err)
			}
			return nil, err
		}
		dxfBytes, err := vector.ExportDXF(doc)
		if err != nil {
			if isExtra {
				return nil, fmt.Errorf("blueprint: export extra sheet dxf %s: %w", doc.SheetID, err)
			}
			return nil, err
		}
		svgBytes, err := vector.ExportSVG(doc)
		if err != nil {
			if isExtra {
				return nil, fmt.Errorf("blueprint: export extra sheet svg %s: %w", doc.SheetID, err)
			}
			return nil, err
		}
		payload["01_DRAWINGS_PDF/"+doc.SheetID+".pdf"] = evalgate.WatermarkPDF(pdfBytes)
		payload["02_DRAWINGS_DXF/"+doc.SheetID+".dxf"] = evalgate.WatermarkDXF(dxfBytes)
		payload["02_DRAWINGS_DXF/"+doc.SheetID+".svg"] = evalgate.WatermarkSVG(svgBytes)
	}

	// Exact B-Rep CAD + PMI + Wind-Tunnel models.
	stpBytes, err := cad.ExportSTEPAP242(m, cad.STEPPMIOptions{IncludePMI: true, IncludeInternalStructure: true, ProvenanceHash: string(prov)})
	if err != nil {
		return nil, err
	}
	igesBytes, err := cad.ExportIGES(m)
	if err != nil {
		return nil, err
	}
	wtOpts := cad.WindTunnelModelOptions{ScaleFactor: cfg.WindTunnelScale, StingDiameterMM: 12.0, StingDepthMM: 60.0, MinTEThicknessMM: 0.6}
	stlBytes, err := cad.ExportWindTunnelSTL(m, wtOpts)
	if err != nil {
		return nil, err
	}
	tmfBytes, err := cad.ExportWindTunnel3MF(m, wtOpts)
	if err != nil {
		return nil, err
	}
	vspBytes, err := cad.ExportOpenVSP3(m)
	if err != nil {
		return nil, err
	}
	payload["03_CAD_STEP_AP242/"+safeID+"_AP242_PMI.stp"] = stpBytes
	payload["03_CAD_STEP_AP242/"+safeID+".igs"] = igesBytes
	payload["03_CAD_STEP_AP242/"+safeID+"_windtunnel_sting.stl"] = stlBytes
	payload["03_CAD_STEP_AP242/"+safeID+"_windtunnel_sting.3mf"] = tmfBytes
	payload["03_CAD_STEP_AP242/"+safeID+".vsp3"] = vspBytes

	// 1:1 CNC Flat-Pattern DXFs + Nesting JSON.
	for _, fp := range flatParts {
		cncDXF, err := flatpattern.ExportPartCNC1To1DXF(fp, string(m.Revision), string(prov))
		if err != nil {
			return nil, err
		}
		payload["04_CNC_FLAT_PATTERNS/"+sanitizeFilenameSlug(fp.PartNumber)+"_1to1.dxf"] = evalgate.WatermarkDXF(cncDXF)
	}
	nestJSON, err := json.MarshalIndent(nest, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("blueprint: marshal sheet nesting: %w", err)
	}
	payload["04_CNC_FLAT_PATTERNS/SHEET_NESTING.json"] = nestJSON

	// Composite Ply-Book JSON.
	plyJSON, err := json.MarshalIndent(plyBook, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("blueprint: marshal ply book: %w", err)
	}
	payload["05_COMPOSITE_PLYBOOK/PLY_BOOK.json"] = plyJSON

	// Indented BOM & Fastener Schedule.
	bomCSV, err := prodBOM.ExportCSV()
	if err != nil {
		return nil, fmt.Errorf("blueprint: export BOM CSV: %w", err)
	}
	fastCSV, err := prodBOM.ExportFastenersCSV()
	if err != nil {
		return nil, fmt.Errorf("blueprint: export fasteners CSV: %w", err)
	}
	bomJSON, err := prodBOM.ExportJSON()
	if err != nil {
		return nil, fmt.Errorf("blueprint: export BOM JSON: %w", err)
	}
	payload["06_BOM_AND_FASTENERS/BOM.csv"] = bomCSV
	payload["06_BOM_AND_FASTENERS/FASTENERS.csv"] = fastCSV
	payload["06_BOM_AND_FASTENERS/BOM.json"] = bomJSON

	// DFM Audit Report.
	dfmJSON, err := json.MarshalIndent(dfmReport, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("blueprint: marshal DFM report: %w", err)
	}
	payload["07_DFM_AUDIT/DFM_REPORT.json"] = dfmJSON

	// CMM QA Inspection Pack (QIF 3.0, DMIS 5.3, CSV).
	cmmQIF, err := cmmPkg.ExportQIF()
	if err != nil {
		return nil, fmt.Errorf("blueprint: export CMM QIF: %w", err)
	}
	cmmDMIS, err := cmmPkg.ExportDMIS()
	if err != nil {
		return nil, fmt.Errorf("blueprint: export CMM DMIS: %w", err)
	}
	cmmCSV, err := cmmPkg.ExportCSV()
	if err != nil {
		return nil, fmt.Errorf("blueprint: export CMM CSV: %w", err)
	}
	payload["08_CMM_QA_INSPECTION/INSPECTION_PLAN.qif"] = cmmQIF
	payload["08_CMM_QA_INSPECTION/INSPECTION_PLAN.dmi"] = cmmDMIS
	payload["08_CMM_QA_INSPECTION/INSPECTION_POINTS.csv"] = cmmCSV

	// Certification Dossier summary stub linked to RevisionID & ProvenanceHash.
	certSummary := struct {
		AircraftID     string                  `json:"aircraft_id"`
		RevisionID     model.RevisionID        `json:"revision_id"`
		ProvenanceHash model.ProvenanceHash    `json:"provenance_hash"`
		DFMStatus      standards.ReleaseStatus `json:"dfm_status"`
		SheetSets      int                     `json:"sheet_sets"`
	}{
		AircraftID:     m.Meta.ID,
		RevisionID:     m.Revision,
		ProvenanceHash: prov,
		DFMStatus:      dfmReport.ReleaseStatus,
		SheetSets:      len(allSheets),
	}
	certJSON, err := json.MarshalIndent(certSummary, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("blueprint: marshal certification summary: %w", err)
	}
	payload["09_CERTIFICATION_DOSSIER/PROVENANCE_SUMMARY.json"] = certJSON

	bundle, err := tdp.BuildDeterministicZIP(
		m.Meta.ID, string(m.Revision), string(prov),
		dfmReport.ReleaseStatus, dfmReport.HardBlocks, dfmReport.Warnings,
		payload, cfg.SigningKey,
	)
	if err != nil {
		return nil, err
	}

	return &TDPPackage{
		RevisionID:     m.Revision,
		ProvenanceHash: prov,
		DFMReport:      dfmReport,
		Sheets:         allSheets,
		BOM:            prodBOM,
		PlyBook:        plyBook,
		Nesting:        nest,
		CMM:            cmmPkg,
		Bundle:         bundle,
	}, nil
}

func buildWingboxFlatPatterns(safeID, matl string) []flatpattern.FlatPattern {
	flatParts := make([]flatpattern.FlatPattern, 0, 4)
	for i := 1; i <= 4; i++ {
		chord := 0.60 - 0.08*float64(i-1)
		part := flatpattern.PartSpec{
			PartNumber:   fmt.Sprintf("AS-%s-RIB-%02d", safeID, i),
			Name:         fmt.Sprintf("WING RIB STA %d", i),
			MaterialSpec: matl,
			ThicknessM:   0.002,
			WebLengthM:   chord,
			WebHeightM:   0.18 * chord,
			Bends: []flatpattern.BendSpec{
				{ID: "B-BOT", Direction: "UP", AngleDeg: 90, InsideRadiusM: 0.0085, FlangeLengthM: 0.024, KFactor: 0.42},
				{ID: "B-TOP", Direction: "UP", AngleDeg: 90, InsideRadiusM: 0.0085, FlangeLengthM: 0.024, KFactor: 0.42},
			},
			AddReliefs:      true,
			AddToolingHoles: true,
		}
		flatParts = append(flatParts, flatpattern.Unfold(part))
	}
	return flatParts
}

// ExportFlatPatternsDXF exports 1:1 CNC flat-pattern DXF files keyed by
// filename. In Free Evaluation Mode this is permitted only for the exact
// unmodified built-in Cessna 172 reference model; user or modified models
// require FeatureCADExport.
func ExportFlatPatternsDXF(m *model.AircraftModel) (map[string][]byte, error) {
	if m == nil {
		return nil, fmt.Errorf("blueprint: nil AircraftModel")
	}
	if err := evalgate.CheckSTEPOrDXFExport(m); err != nil {
		return nil, err
	}
	if m.Revision == "" {
		if err := m.Finalize(); err != nil {
			return nil, err
		}
	}
	prov, err := model.ComputeProvenanceHash(model.ProvenanceInput{
		AircraftRev:   m.Revision,
		SolverID:      "pkg/blueprint/flatpattern_dxf",
		SolverVersion: "1.0.0",
	})
	if err != nil {
		return nil, err
	}
	safeID := sanitizeFilenameSlug(m.Meta.ID)
	matl := m.Structure.MaterialSpec
	if matl == "" {
		matl = "AL 7075-T6"
	}
	flatParts := buildWingboxFlatPatterns(safeID, matl)
	out := make(map[string][]byte, len(flatParts))
	for _, fp := range flatParts {
		cncDXF, err := flatpattern.ExportPartCNC1To1DXF(fp, string(m.Revision), string(prov))
		if err != nil {
			return nil, err
		}
		out[sanitizeFilenameSlug(fp.PartNumber)+"_1to1.dxf"] = evalgate.WatermarkDXF(cncDXF)
	}
	return out, nil
}

// sanitizeFilenameSlug converts an arbitrary aircraft or part identifier into a
// flat, deterministic, path-traversal-safe ZIP entry slug.
func sanitizeFilenameSlug(id string) string {
	trimmed := strings.TrimSpace(id)
	if trimmed == "" {
		return "aircraft"
	}
	var b strings.Builder
	b.Grow(len(trimmed))
	for i := 0; i < len(trimmed); i++ {
		c := trimmed[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' {
			b.WriteByte(c)
		} else {
			b.WriteByte('_')
		}
	}
	slug := strings.Trim(b.String(), "_")
	if slug == "" || slug == "." || slug == ".." {
		return "aircraft"
	}
	return slug
}
