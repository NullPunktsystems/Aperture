//go:build darwin

package panels

import "os"

func newNativePlatformBackend() ViewportBackendResolution {
	return ResolveViewportBackend("darwin", os.Getenv(envViewportRenderBackend), DefaultViewportBackendFactory())
}
