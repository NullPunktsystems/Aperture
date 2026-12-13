package component

import "github.com/NullPunktsystems/Aperture/pkg/model"

const fuselagePoleMaxDimM = 0.002

func isFuselagePoleSection(sec model.FuselageSection) bool {
	if sec.Shape == "point" {
		return true
	}
	if len(sec.ContourYZ) >= 3 {
		return model.FuselageSectionMaxRadius(sec) <= fuselagePoleMaxDimM
	}
	return sec.Width <= fuselagePoleMaxDimM && sec.Height <= fuselagePoleMaxDimM
}
