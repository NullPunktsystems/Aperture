package kinematics

import (
	"github.com/NullPunktsystems/Aperture/pkg/model"
	corekin "github.com/NullPunktsystems/Gongjang-core/pkg/kinematics"
)

type (
	InputChannel  = corekin.InputChannel
	CustomSwitch  = corekin.CustomSwitch
	CustomSlider  = corekin.CustomSlider
	SurfaceLink   = corekin.SurfaceLink
	SurfaceLimits = corekin.SurfaceLimits
	ControlMixer  = corekin.ControlMixer
)

const (
	ChannelPitch    = corekin.ChannelPitch
	ChannelRoll     = corekin.ChannelRoll
	ChannelYaw      = corekin.ChannelYaw
	ChannelThrottle = corekin.ChannelThrottle
	ChannelFlaps    = corekin.ChannelFlaps
	ChannelAirbrake = corekin.ChannelAirbrake
	ChannelGear     = corekin.ChannelGear

	ChannelSW1 = corekin.ChannelSW1
	ChannelSW2 = corekin.ChannelSW2
	ChannelSW3 = corekin.ChannelSW3
	ChannelSW4 = corekin.ChannelSW4
	ChannelSW5 = corekin.ChannelSW5
	ChannelSW6 = corekin.ChannelSW6
	ChannelSW7 = corekin.ChannelSW7
	ChannelSW8 = corekin.ChannelSW8

	ChannelSL1 = corekin.ChannelSL1
	ChannelSL2 = corekin.ChannelSL2
	ChannelSL3 = corekin.ChannelSL3
	ChannelSL4 = corekin.ChannelSL4
	ChannelSL5 = corekin.ChannelSL5
	ChannelSL6 = corekin.ChannelSL6
	ChannelSL7 = corekin.ChannelSL7
	ChannelSL8 = corekin.ChannelSL8
)

var (
	AllStandardChannels = corekin.AllStandardChannels
	NewControlMixer     = corekin.NewControlMixer
	DefaultMixerForRig  = corekin.DefaultMixerForRig
)

// DefaultMixerForModel builds a ready-to-fly ControlMixer with starter custom switches,
// starter custom sliders, and automatic links for all control surfaces and articulated parts.
func DefaultMixerForModel(ac *model.AircraftModel) *ControlMixer {
	if ac == nil {
		return corekin.DefaultMixerForRig(nil)
	}
	return corekin.DefaultMixerForRig(DefaultRigForModel(ac))
}
