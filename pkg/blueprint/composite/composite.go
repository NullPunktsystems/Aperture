// Package composite delegates aerospace composite ply-book generation, drop-off
// ramp verification, cure cycles, and NDI maps to Gongjang-core/pkg/blueprint/composite.
package composite

import (
	corecomp "github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/composite"
)

type (
	PlySpec      = corecomp.PlySpec
	CoreZone     = corecomp.CoreZone
	CureRampStep = corecomp.CureRampStep
	NDIZone      = corecomp.NDIZone
	PlyBook      = corecomp.PlyBook
)

var (
	BuildDefaultWingSkinPlyBook = corecomp.BuildDefaultWingSkinPlyBook
	BuildTaperedPanelPlyBook    = corecomp.BuildTaperedPanelPlyBook
)
