package mcp

import (
	_ "embed"
	"fmt"
	"sort"
	"strings"
	"sync"
)

// RiskClass classifies a tool's side-effect profile for IDE approval & MCP annotations.
type RiskClass string

const (
	RiskRead     RiskClass = "read"
	RiskMutate   RiskClass = "mutate"
	RiskCompute  RiskClass = "compute"
	RiskExternal RiskClass = "external"
)

// ToolAnnotations follows MCP 2025-03-26 tool annotation hints.
type ToolAnnotations struct {
	ReadOnlyHint    bool `json:"readOnlyHint"`
	DestructiveHint bool `json:"destructiveHint"`
	IdempotentHint  bool `json:"idempotentHint"`
	OpenWorldHint   bool `json:"openWorldHint"`
}

// ToolDescriptor is the canonical machine-readable specification of one MCP tool.
type ToolDescriptor struct {
	Name        string          `json:"name"`
	Category    string          `json:"-"`
	Risk        RiskClass       `json:"-"`
	Description string          `json:"description"`
	InputSchema map[string]any  `json:"inputSchema"`
	Annotations ToolAnnotations `json:"annotations"`
}

func makeAnnotations(risk RiskClass) ToolAnnotations {
	switch risk {
	case RiskRead:
		return ToolAnnotations{ReadOnlyHint: true, DestructiveHint: false, IdempotentHint: true, OpenWorldHint: false}
	case RiskCompute:
		return ToolAnnotations{ReadOnlyHint: true, DestructiveHint: false, IdempotentHint: true, OpenWorldHint: false}
	case RiskMutate:
		return ToolAnnotations{ReadOnlyHint: false, DestructiveHint: false, IdempotentHint: false, OpenWorldHint: false}
	case RiskExternal:
		return ToolAnnotations{ReadOnlyHint: false, DestructiveHint: false, IdempotentHint: false, OpenWorldHint: true}
	default:
		return ToolAnnotations{}
	}
}

//go:embed data/tools.json
var toolsJSON []byte

var loadToolSchemaRegistry = sync.OnceValue(func() []ToolDescriptor {
	reg, err := decodeToolSpecs(toolsJSON)
	if err != nil {
		panic(fmt.Sprintf("mcp: invalid data/tools.json: %v", err))
	}
	sort.Slice(reg, func(i, j int) bool { return reg[i].Name < reg[j].Name })
	return reg
})

// ToolSchemaRegistry returns the complete, deterministically ordered registry of
// all Aperture MCP tools with full JSON Schemas and SI x-unit annotations,
// decoded from the embedded data/tools.json catalog.
func ToolSchemaRegistry() []ToolDescriptor {
	return append([]ToolDescriptor(nil), loadToolSchemaRegistry()...)
}

// ValidateToolArgs checks required fields and basic JSON Schema types against a ToolDescriptor.
func ValidateToolArgs(desc ToolDescriptor, args map[string]any) error {
	reqRaw, ok := desc.InputSchema["required"]
	if ok {
		if reqs, ok := reqRaw.([]string); ok {
			for _, field := range reqs {
				if _, exists := args[field]; !exists {
					return fmt.Errorf("missing required parameter %q", field)
				}
			}
		}
	}
	props, _ := desc.InputSchema["properties"].(map[string]any)
	for k, v := range args {
		propRaw, known := props[k]
		if !known {
			continue
		}
		prop, ok := propRaw.(map[string]any)
		if !ok {
			continue
		}
		if enumVals, ok := prop["enum"].([]string); ok {
			s, isStr := v.(string)
			if !isStr {
				return fmt.Errorf("parameter %q must be a string enum", k)
			}
			caseInsensitive := desc.Name == "ide_human_interact" && k == "key"
			found := false
			for _, ev := range enumVals {
				if ev == s || (caseInsensitive && strings.EqualFold(ev, strings.TrimSpace(s))) {
					found = true
					break
				}
			}
			if !found {
				return fmt.Errorf("parameter %q value %q not in enum %v", k, s, enumVals)
			}
		}
	}
	return nil
}
