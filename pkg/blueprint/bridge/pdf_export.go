package bridge

import (
	"errors"
	"fmt"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/partplans"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/vector"
)

// ExportMultiSheetPDF renders all non-nil blueprint sheets (for example
// LiveTDP.Sheets or BuildCompleteDrawingSet) into a single deterministic
// multi-page ASME Y14.5 / ISO 128 vector PDF.
//
// Preserves the commercial evalgate boundary via evalgate.CheckASMETDPExport.
func ExportMultiSheetPDF(docs []*vector.SheetDocument) ([]byte, error) {
	if err := evalgate.CheckASMETDPExport(); err != nil {
		return nil, err
	}
	valid := make([]*vector.SheetDocument, 0, len(docs))
	for i, doc := range docs {
		if doc == nil {
			continue
		}
		if err := partplans.ValidateSheetFinite(doc); err != nil {
			return nil, fmt.Errorf("blueprint/bridge: sheet %d (%s) non-finite: %w", i, doc.SheetID, err)
		}
		valid = append(valid, doc)
	}
	if len(valid) == 0 {
		return nil, errors.New("blueprint/bridge: no blueprint sheets to export")
	}
	raw, err := partplans.ExportPDF(valid)
	if err != nil {
		return nil, fmt.Errorf("blueprint/bridge: export multi-sheet pdf: %w", err)
	}
	return evalgate.WatermarkPDF(raw), nil
}

// ExportModelMultiSheetPDF builds the complete master + per-part ASME/ISO
// drawing set for m and exports every sheet into one multi-page vector PDF.
func ExportModelMultiSheetPDF(m *model.AircraftModel, hw *hardware.HardwareLayout) ([]byte, error) {
	if m == nil {
		return nil, errors.New("blueprint/bridge: nil AircraftModel")
	}
	if err := evalgate.CheckASMETDPExport(); err != nil {
		return nil, err
	}
	docs, err := BuildCompleteDrawingSet(m, hw)
	if err != nil {
		return nil, err
	}
	return ExportMultiSheetPDF(docs)
}
