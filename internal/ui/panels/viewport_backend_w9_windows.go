//go:build windows

package panels

import "os"

func newNativePlatformBackend() ViewportBackendResolution {
	return ResolveViewportBackend("windows", os.Getenv(envViewportRenderBackend), DefaultViewportBackendFactory())
}
