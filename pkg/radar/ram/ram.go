// Package ram delegates Aperture's multilayer Radar Absorbent Material (RAM)
// and dielectric radome 2x2 Transfer-Matrix Method (TMM) solver and IEEE band
// presets to Gongjang-core/pkg/em/ram.
package ram

import coreram "github.com/NullPunktsystems/Gongjang-core/pkg/em/ram"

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
	Wavelength          = coreram.Wavelength
	WaveNumber          = coreram.WaveNumber
	BandForFreq         = coreram.BandForFreq
	PEC                 = coreram.PEC
	SalisburyScreen     = coreram.SalisburyScreen
	JaumannAbsorber     = coreram.JaumannAbsorber
	CarbonylIronRAM     = coreram.CarbonylIronRAM
	BroadbandStealthRAM = coreram.BroadbandStealthRAM
	ITOGoldCanopy       = coreram.ITOGoldCanopy
	QuartzRadome        = coreram.QuartzRadome
)
