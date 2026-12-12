package sheets

import (
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/syssheet"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/vector"
	"github.com/NullPunktsystems/Gongjang-core/pkg/vehiclesim"
)

// VehicleSystemsSheetID is the canonical SheetID for the Vehicle Systems master blueprint.
const VehicleSystemsSheetID = syssheet.DefaultSheetID

// VehicleSystemsOption configures BuildVehicleSystemsSheet.
type VehicleSystemsOption = syssheet.Option

// WithVehicleSystemsSheetID overrides the output SheetID.
var WithVehicleSystemsSheetID = syssheet.WithSheetID

// WithVehicleSystemsSheetNumber overrides the 1-based sheet number.
var WithVehicleSystemsSheetNumber = syssheet.WithSheetNumber

// WithVehicleSystemsTitleBlock overrides title block metadata.
var WithVehicleSystemsTitleBlock = syssheet.WithTitleBlock

// WithVehicleSystemsConfig supplies drawing format, units, release status, and provenance.
func WithVehicleSystemsConfig(cfg Config) VehicleSystemsOption {
	return syssheet.WithConfig(syssheet.Config{
		Format:         cfg.Format,
		Units:          cfg.Units,
		ReleaseStatus:  cfg.ReleaseStatus,
		DFMSummary:     cfg.DFMSummary,
		ProvenanceHash: cfg.ProvenanceHash,
	})
}

// BuildVehicleSystemsSheet delegates ISO A1 4-zone Vehicle Systems blueprint
// generation to Gongjang-core/pkg/blueprint/syssheet.
func BuildVehicleSystemsSheet(
	m *model.AircraftModel,
	plant *vehiclesim.VehiclePlant,
	opts ...VehicleSystemsOption,
) *vector.SheetDocument {
	meta := syssheet.VehicleMeta{
		ID:           "APERTURE",
		Name:         "AIRCRAFT",
		Revision:     "A",
		MaterialSpec: "AL 7075-T651 AMS 4078",
		Organization: "NULLPUNKT APERTURE",
	}
	if m != nil {
		meta.ID = m.Meta.ID
		meta.Name = m.Meta.Name
		meta.PartNumberPrefix = m.Manufacturing.PartNumberPrefix
		if m.Revision != "" {
			meta.Revision = string(m.Revision)
		}
		if m.Structure.MaterialSpec != "" {
			meta.MaterialSpec = m.Structure.MaterialSpec
		}
		meta.MassKg = resolveEffectiveAircraftMassKg(m, nil)
	}
	return syssheet.BuildVehicleSystemsSheet(meta, plant, opts...)
}
