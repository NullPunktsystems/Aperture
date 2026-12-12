// Package neural bridges gongjang-core's neural surrogate engine with
// Aperture's embedded multi-physics aerospace weights and inference suite.
package neural

import (
	gjneural "github.com/NullPunktsystems/Gongjang-core/pkg/neural"
)

type (
	LayerNormParams     = gjneural.LayerNormParams
	DenseParams         = gjneural.DenseParams
	ResNetBlock         = gjneural.ResNetBlock
	ResNetMember        = gjneural.ResNetMember
	ResNetCheckpoint    = gjneural.ResNetCheckpoint
	SurrogateCheckpoint = gjneural.SurrogateCheckpoint
	ResNetPrediction    = gjneural.ResNetPrediction
	ResNetConfig        = gjneural.ResNetConfig
	ResNetEnsemble      = gjneural.ResNetEnsemble

	Config       = gjneural.Config
	TrainMetrics = gjneural.TrainMetrics
	Layer        = gjneural.Layer
	MLP          = gjneural.MLP
	Ensemble     = gjneural.Ensemble
)

func NewResNetEnsemble(cfg ResNetConfig) *ResNetEnsemble {
	return gjneural.NewResNetEnsemble(cfg)
}

func LoadResNetCheckpoint(data []byte) (*ResNetEnsemble, error) {
	return gjneural.LoadResNetCheckpoint(data)
}

func LoadCheckpoint(data []byte) (*ResNetEnsemble, error) {
	return gjneural.LoadCheckpoint(data)
}

func LoadResNetCheckpointGZ(gzData []byte) (*ResNetEnsemble, error) {
	return gjneural.LoadResNetCheckpointGZ(gzData)
}

func NewEnsemble(cfg Config) *Ensemble {
	return gjneural.NewEnsemble(cfg)
}

func LoadJSON(data []byte) (*Ensemble, error) {
	return gjneural.LoadJSON(data)
}
