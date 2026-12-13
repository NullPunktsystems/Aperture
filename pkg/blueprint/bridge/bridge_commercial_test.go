//go:build !internal_research

package bridge

import (
	"context"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/standards"
)

func TestExportModelTDP_CommercialCivilianAircraft(t *testing.T) {
	c172, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}
	b747, err := refdata.Ref2B747()
	if err != nil {
		t.Fatalf("Ref2B747: %v", err)
	}

	opts := ExportOptions{
		SheetFormat: standards.FormatISOA1,
		Units:       standards.UnitsMM,
		Projection:  standards.ProjectionThirdAngle,
	}
	for _, tc := range []struct {
		name string
		m    *model.AircraftModel
	}{
		{"Ref1C172", c172},
		{"Ref2B747", b747},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res, err := ExportModelTDP(context.Background(), tc.m, opts)
			if err != nil {
				t.Fatalf("ExportModelTDP(%s): %v", tc.name, err)
			}
			if res == nil || res.Bundle == nil || len(res.Bundle.ArchiveBytes) == 0 {
				t.Fatalf("empty TDP ZIP for %s", tc.name)
			}
			for _, item := range res.Package.BOM.Items {
				if strings.Contains(strings.ToUpper(item.PartNumber), "RAM") || strings.Contains(strings.ToUpper(item.Description), "STEALTH") {
					t.Errorf("commercial BOM for %s leaked LO/RAM item: %+v", tc.name, item)
				}
			}
		})
	}
}
