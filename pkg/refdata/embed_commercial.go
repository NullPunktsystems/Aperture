//go:build !internal_research

package refdata

import (
	"embed"
	"errors"
	"fmt"

	"github.com/NullPunktsystems/Aperture/pkg/model"
)

//go:embed data/airfoils_validation.json data/isa1976_checkpoints.json data/propulsion_validation.json data/ref_aircraft_b747.json data/ref_aircraft_c172.json data/ref_aircraft_hale.json data/wings_validation.json
var embeddedFS embed.FS

func researchRefSpecFile(_ string) (string, bool) {
	return "", false
}

// Ref3F16 is unavailable in commercial builds (compile with -tags internal_research).
func Ref3F16() (*model.AircraftModel, error) {
	return nil, errors.New("refdata: preset unavailable in commercial build")
}

// ArrowX1 is unavailable in commercial builds (compile with -tags internal_research).
func ArrowX1() (*model.AircraftModel, error) {
	return nil, errors.New("refdata: preset unavailable in commercial build")
}

// ArrowFinLogoPNG returns nil in commercial builds.
func ArrowFinLogoPNG() []byte {
	return nil
}

// IsArrowPresetID returns false in commercial builds.
func IsArrowPresetID(_ string) bool {
	return false
}

func loadResearchReferenceAircraft(id string) (*model.AircraftModel, error) {
	return nil, fmt.Errorf("refdata: unknown reference aircraft %q", id)
}

func researchReferenceAircraftBuilders() []func() (*model.AircraftModel, error) {
	return nil
}
