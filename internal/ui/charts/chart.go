// Package charts delegates interactive GPU chart rendering to
// github.com/NullPunktsystems/Gongjang-core/pkg/ui/charts.
package charts

import (
	"github.com/NullPunktsystems/santokki/layout"

	"github.com/NullPunktsystems/Gongjang-core/pkg/plot"
	corecharts "github.com/NullPunktsystems/Gongjang-core/pkg/ui/charts"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

type (
	// SnappedPoint holds one snapped series sample at a hover or pinned crosshair.
	SnappedPoint = corecharts.SnappedPoint
	// SnapResult describes the resolved data point(s) under a cursor or pin.
	SnapResult = corecharts.SnapResult
	// DeltaMeasurement holds the delta between a hovered point and a pinned reference.
	DeltaMeasurement = corecharts.DeltaMeasurement
	// ViewRange is an explicit data-space window overriding the spec's axis ranges.
	ViewRange = corecharts.ViewRange
	// State retains hover, click-to-pin, and pan/zoom interaction state for a single chart.
	State = corecharts.State
)

// ComputeDelta returns ΔX, ΔY, and ΔY/ΔX between a pinned reference and a hovered snap.
func ComputeDelta(pin, hover SnapResult) DeltaMeasurement {
	return corecharts.ComputeDelta(pin, hover)
}

// Layout renders spec into the available Gio constraints without interactive state.
func Layout(gtx layout.Context, th *theme.Theme, spec plot.PlotSpec) layout.Dimensions {
	return corecharts.Layout(gtx, th, spec)
}

// LayoutInteractive renders spec with hover crosshairs, tooltips, pin, and pan/zoom.
func LayoutInteractive(gtx layout.Context, th *theme.Theme, state *State, spec plot.PlotSpec) layout.Dimensions {
	return corecharts.LayoutInteractive(gtx, th, state, spec)
}
