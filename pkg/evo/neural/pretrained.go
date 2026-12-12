package neural

import (
	"embed"
	"errors"
	"io/fs"
	"path"

	corefleet "github.com/NullPunktsystems/Gongjang-core/pkg/neural/fleet"
)

// ErrNotTrained is returned when a pretrained Colab L4 surrogate checkpoint
// has not yet been dropped into pkg/evo/neural/weights/.
var ErrNotTrained = corefleet.ErrNotTrained

//go:embed weights/*.json.gz
var pretrainedFS embed.FS

// LoadPretrainedAirfoil loads the embedded Colab L4 pretrained AirfoilSurrogate-v1
// checkpoint (`weights/airfoil_surrogate_v1.json.gz`), or returns ErrNotTrained if
// weights have not been generated yet. The returned ensemble is cached and shared
// with DefaultSuite() for read-only inference.
func LoadPretrainedAirfoil() (*ResNetEnsemble, error) {
	return DefaultSuite().Model(ModelAirfoil)
}

// LoadPretrainedFighterWing loads the embedded Colab L4 pretrained
// FighterWingStealthSurrogate-v1 checkpoint (`weights/fighter_wing_surrogate_v1.json.gz`),
// or returns ErrNotTrained if weights have not been generated yet. The returned
// ensemble is cached and shared with DefaultSuite() for read-only inference.
func LoadPretrainedFighterWing() (*ResNetEnsemble, error) {
	return DefaultSuite().Model(ModelFighterWing)
}

func loadPretrainedGZ(filename string) (*ResNetEnsemble, error) {
	data, err := pretrainedFS.ReadFile(path.Join("weights", filename))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, ErrNotTrained
		}
		return nil, err
	}
	return LoadResNetCheckpointGZ(data)
}
