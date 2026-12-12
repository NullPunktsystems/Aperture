// Package visual delegates headless PNG perceptual diffing to
// github.com/NullPunktsystems/Gongjang-core/pkg/vv/visual.
package visual

import (
	corevisual "github.com/NullPunktsystems/Gongjang-core/pkg/vv/visual"
)

type (
	// DiffOptions configures the perceptual visual regression gate.
	DiffOptions = corevisual.DiffOptions
	// DiffResult summarizes a PNG visual comparison.
	DiffResult = corevisual.DiffResult
)

// DefaultDiffOptions returns the locked CI visual regression thresholds.
func DefaultDiffOptions() DiffOptions {
	return corevisual.DefaultDiffOptions()
}

// ComparePNGBytes compares two PNG-encoded images using SHA-256 fast-path and
// luminance-weighted 8x8 windowed SSIM plus per-channel delta bounds.
func ComparePNGBytes(expectedPNG, actualPNG []byte, opts DiffOptions) (DiffResult, error) {
	return corevisual.ComparePNGBytes(expectedPNG, actualPNG, opts)
}
