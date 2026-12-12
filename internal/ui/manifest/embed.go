// Package manifest embeds Aperture's modular JSON UI manifest and loads user
// overrides via gongjang-core/pkg/ui/schema.
package manifest

import (
	"embed"

	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/schema"
)

//go:embed *.json
var FS embed.FS

// LoadDefault loads the embedded Aperture AppManifest without user overrides.
func LoadDefault() (*schema.AppManifest, error) {
	return schema.LoadManifestFS(FS, ".")
}

// Load loads the embedded Aperture AppManifest and merges any user override from
// overridePath, $APERTURE_UI_SCHEMA, or ~/.config/aperture/manifest.json.
func Load(overridePath string) (*schema.AppManifest, error) {
	return schema.LoadManifestWithOverride(FS, ".", "aperture", overridePath)
}
