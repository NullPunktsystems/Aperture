//go:build !internal_research

package mcp

import (
	_ "embed"

	"github.com/NullPunktsystems/Aperture/pkg/model"
)

//go:embed data/commercial/tools.json
var toolsJSON []byte

//go:embed data/commercial/prompts.json
var promptsJSON []byte

//go:embed data/commercial/resources.json
var resourcesJSON []byte

func expectedCatalogToolCount() int { return 104 }

func handleResearchMCPTool(_ *model.AircraftModel, _ string, _ map[string]any) (*CallToolResult, bool) {
	return nil, false
}
