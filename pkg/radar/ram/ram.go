// Package ram delegates Aperture's multilayer Radar Absorbent Material (RAM)
// and dielectric radome 2x2 Transfer-Matrix Method (TMM) solver and IEEE band
// presets to Gongjang-core/pkg/em/ram.
package ram

import (
	"math"

	coreram "github.com/NullPunktsystems/Gongjang-core/pkg/em/ram"
)

const (
	SpeedOfLight = coreram.SpeedOfLight
	Mu0          = coreram.Mu0
	Eps0         = coreram.Eps0
	Eta0         = coreram.Eta0
)

type (
	Band        = coreram.Band
	BandSpec    = coreram.BandSpec
	Material    = coreram.Material
	Layer       = coreram.Layer
	BackingType = coreram.BackingType
	Stack       = coreram.Stack
	Response    = coreram.Response
)

const (
	BandVHF = coreram.BandVHF
	BandUHF = coreram.BandUHF
	BandL   = coreram.BandL
	BandS   = coreram.BandS
	BandC   = coreram.BandC
	BandX   = coreram.BandX
	BandKu  = coreram.BandKu
	BandKa  = coreram.BandKa

	BackingPEC       = coreram.BackingPEC
	BackingFreeSpace = coreram.BackingFreeSpace
)

var (
	IEEEBands           = coreram.IEEEBands
	PEC                 = coreram.PEC
	SalisburyScreen     = coreram.SalisburyScreen
	JaumannAbsorber     = coreram.JaumannAbsorber
	CarbonylIronRAM     = coreram.CarbonylIronRAM
	BroadbandStealthRAM = coreram.BroadbandStealthRAM
	ITOGoldCanopy       = coreram.ITOGoldCanopy
	QuartzRadome        = coreram.QuartzRadome
)

// Wavelength returns free-space wavelength [m] for freqHz, or 0 for non-positive/non-finite inputs.
func Wavelength(freqHz float64) float64 {
	if math.IsNaN(freqHz) || math.IsInf(freqHz, 0) || freqHz <= 0 {
		return 0
	}
	return coreram.Wavelength(freqHz)
}

// WaveNumber returns free-space wave number k0 [rad/m] for freqHz, or 0 for non-positive/non-finite inputs.
func WaveNumber(freqHz float64) float64 {
	if math.IsNaN(freqHz) || math.IsInf(freqHz, 0) || freqHz <= 0 {
		return 0
	}
	return coreram.WaveNumber(freqHz)
}

// BandForFreq returns the IEEE radar band for freqHz, defaulting to BandX for non-positive/non-finite inputs.
func BandForFreq(freqHz float64) Band {
	if math.IsNaN(freqHz) || math.IsInf(freqHz, 0) || freqHz <= 0 {
		return BandX
	}
	return coreram.BandForFreq(freqHz)
}
