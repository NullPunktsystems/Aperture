//go:build !darwin && !windows

package panels

import (
	"os"
	"runtime"
)

func newNativePlatformBackend() ViewportBackendResolution {
	return ResolveViewportBackend(runtime.GOOS, os.Getenv(envViewportRenderBackend), DefaultViewportBackendFactory())
}
