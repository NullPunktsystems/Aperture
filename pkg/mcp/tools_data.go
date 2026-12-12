package mcp

import (
	"encoding/json"
	"fmt"
)

type toolSpec struct {
	Name        string         `json:"name"`
	Category    string         `json:"category"`
	Risk        RiskClass      `json:"risk"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

// decodeToolSpecs parses the embedded tool catalog and restores the Go types
// (int, []string) that ValidateToolArgs and schema consumers rely on.
func decodeToolSpecs(raw []byte) ([]ToolDescriptor, error) {
	var specs []toolSpec
	if err := json.Unmarshal(raw, &specs); err != nil {
		return nil, fmt.Errorf("decode tool catalog: %w", err)
	}
	out := make([]ToolDescriptor, len(specs))
	for i, s := range specs {
		schema, _ := normalizeSchema(s.InputSchema).(map[string]any)
		out[i] = ToolDescriptor{
			Name:        s.Name,
			Category:    s.Category,
			Risk:        s.Risk,
			Description: s.Description,
			InputSchema: schema,
			Annotations: makeAnnotations(s.Risk),
		}
	}
	return out, nil
}

func normalizeSchema(v any) any {
	switch t := v.(type) {
	case map[string]any:
		for k, child := range t {
			if list, ok := child.([]any); ok && (k == "required" || k == "enum") {
				if strs, ok := toStrings(list); ok {
					t[k] = strs
					continue
				}
			}
			t[k] = normalizeSchema(child)
		}
		return t
	case []any:
		for i, child := range t {
			t[i] = normalizeSchema(child)
		}
		return t
	case float64:
		if t == float64(int(t)) {
			return int(t)
		}
	}
	return v
}

func toStrings(list []any) ([]string, bool) {
	out := make([]string, len(list))
	for i, e := range list {
		s, ok := e.(string)
		if !ok {
			return nil, false
		}
		out[i] = s
	}
	return out, true
}
