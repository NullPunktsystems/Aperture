// Package stkui implements Aperture's multi-file .stk UI powered by santokki/stk v2
// with zero-copy DMABUF GPU Liquid Glass refraction and live hot-reload support.
package stkui

import (
	"embed"
	"strings"

	"github.com/NullPunktsystems/santokki/stk"
)

//go:embed views
var ViewsFS embed.FS

// LoadProject loads the Aperture .stk UI project from devDir on disk when non-empty
// (enabling automatic per-file mtime hot-reload), or from the embedded ViewsFS otherwise.
func LoadProject(devDir string) (*stk.Project, error) {
	if dir := strings.TrimSpace(devDir); dir != "" {
		return stk.LoadDir(dir)
	}
	return stk.LoadFS(ViewsFS, "views")
}
