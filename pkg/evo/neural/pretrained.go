package neural

import (
	"embed"
	"errors"
	"io/fs"
	"path"
)

// ErrNotTrained is returned when a pretrained Colab L4 surrogate checkpoint
// has not yet been dropped into pkg/evo/neural/weights/.
var ErrNotTrained = errors.New("neural: pretrained surrogate weights not yet trained")

//go:embed weights/*.json.gz
var pretrainedFS embed.FS

// LoadPretrainedAirfoil loads the embedded Colab L4 pretrained AirfoilSurrogate-v1
// checkpoint (`weights/airfoil_surrogate_v1.json.gz`), or returns ErrNotTrained if
// weights have not been generated yet.
func LoadPretrainedAirfoil() (*ResNetEnsemble, error) {
	return loadPretrainedGZ("airfoil_surrogate_v1.json.gz")
}

// LoadPretrainedFighterWing loads the embedded Colab L4 pretrained
// FighterWingStealthSurrogate-v1 checkpoint (`weights/fighter_wing_surrogate_v1.json.gz`),
// or returns ErrNotTrained if weights have not been generated yet.
func LoadPretrainedFighterWing() (*ResNetEnsemble, error) {
	return loadPretrainedGZ("fighter_wing_surrogate_v1.json.gz")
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
