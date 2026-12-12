package manifest

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"sync"
)

//go:embed copilot_tips.json
var copilotTipsJSON []byte

// CopilotTip is one row of the bottom-drawer Copilot tab: a label plus a
// fmt format string whose verbs are filled from the named Args, in order.
type CopilotTip struct {
	Label  string   `json:"label"`
	Format string   `json:"format"`
	Args   []string `json:"args"`
}

var loadCopilotTips = sync.OnceValue(func() []CopilotTip {
	var tips []CopilotTip
	if err := json.Unmarshal(copilotTipsJSON, &tips); err != nil {
		panic(fmt.Sprintf("manifest: invalid embedded copilot_tips.json: %v", err))
	}
	return tips
})

// CopilotTips returns the Copilot tab row templates from copilot_tips.json.
func CopilotTips() []CopilotTip {
	return append([]CopilotTip(nil), loadCopilotTips()...)
}

// FormatCopilotTip renders tip.Format with values looked up by name in args.
func FormatCopilotTip(tip CopilotTip, args map[string]any) string {
	vals := make([]any, len(tip.Args))
	for i, name := range tip.Args {
		vals[i] = args[name]
	}
	return fmt.Sprintf(tip.Format, vals...)
}
