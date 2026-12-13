//go:build !internal_research

package manifest

import (
	"embed"
	"io/fs"
)

//go:embed commercial/*.json
var commercialFS embed.FS

// FS exposes the commercial manifest JSON files at root.
var FS fs.FS = mustSubCommercial()

//go:embed commercial/presets.json
var presetsJSON []byte

//go:embed commercial/liveries.json
var liveriesJSON []byte

//go:embed commercial/copilot_tips.json
var copilotTipsJSON []byte

func mustSubCommercial() fs.FS {
	sub, err := fs.Sub(commercialFS, "commercial")
	if err != nil {
		panic("manifest: commercial embed sub: " + err.Error())
	}
	return sub
}
