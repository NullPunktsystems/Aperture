//go:build internal_research

package refdata

import (
	"embed"
	"fmt"

	"github.com/NullPunktsystems/Aperture/pkg/model"
)

//go:embed data/*.json
var embeddedFS embed.FS

func researchRefSpecFile(id string) (string, bool) {
	switch id {
	case "ref3", "f16", "ref3_fighter_f16_tp1538":
		return "ref_aircraft_f16.json", true
	default:
		return "", false
	}
}

func loadResearchReferenceAircraft(id string) (*model.AircraftModel, error) {
	switch id {
	case "ref3", "f16", "ref3_fighter_f16_tp1538":
		return Ref3F16()
	case "arrow-x1", "arrow_x1", "arrow", "the_arrow", "the arrow", "the-arrow":
		return ArrowX1()
	default:
		return nil, fmt.Errorf("refdata: unknown reference aircraft %q", id)
	}
}

func researchReferenceAircraftBuilders() []func() (*model.AircraftModel, error) {
	return []func() (*model.AircraftModel, error){Ref3F16}
}
