//go:build internal_research

package manifest

import (
	"embed"
	"io/fs"
)

//go:embed *.json
var researchFS embed.FS

// FS exposes the full research manifest JSON files at root.
var FS fs.FS = researchFS

//go:embed presets.json
var presetsJSON []byte

//go:embed liveries.json
var liveriesJSON []byte

//go:embed copilot_tips.json
var copilotTipsJSON []byte
