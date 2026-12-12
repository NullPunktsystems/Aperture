package mcp

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"sync"
)

// PromptArgument describes one typed argument to an MCP prompt template.
type PromptArgument struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Required    bool   `json:"required,omitempty"`
}

// PromptDescriptor is returned by prompts/list.
type PromptDescriptor struct {
	Name        string           `json:"name"`
	Description string           `json:"description,omitempty"`
	Arguments   []PromptArgument `json:"arguments,omitempty"`
}

// PromptMessage is one role/content message returned by prompts/get.
type PromptMessage struct {
	Role    string       `json:"role"`
	Content ContentBlock `json:"content"`
}

// PromptGetResult is the response payload for prompts/get.
type PromptGetResult struct {
	Description string          `json:"description,omitempty"`
	Messages    []PromptMessage `json:"messages"`
}

//go:embed data/prompts.json
var promptsJSON []byte

type promptSpec struct {
	Name              string          `json:"name"`
	Description       string          `json:"description"`
	Arguments         []promptSpecArg `json:"arguments"`
	ResultDescription string          `json:"result_description"`
	Template          string          `json:"template"`
	TemplateArgs      []string        `json:"template_args"`
}

type promptSpecArg struct {
	PromptArgument
	Default string `json:"default"`
}

var loadPromptSpecs = sync.OnceValue(func() []promptSpec {
	var specs []promptSpec
	if err := json.Unmarshal(promptsJSON, &specs); err != nil {
		panic(fmt.Sprintf("mcp: invalid data/prompts.json: %v", err))
	}
	return specs
})

// BuiltinPrompts returns the 5 industrial aerospace engineering MCP prompt templates.
func BuiltinPrompts() []PromptDescriptor {
	specs := loadPromptSpecs()
	out := make([]PromptDescriptor, len(specs))
	for i, s := range specs {
		d := PromptDescriptor{Name: s.Name, Description: s.Description}
		for _, a := range s.Arguments {
			d.Arguments = append(d.Arguments, a.PromptArgument)
		}
		out[i] = d
	}
	return out
}

func renderPrompt(name string, args map[string]string) (*PromptGetResult, error) {
	for _, s := range loadPromptSpecs() {
		if s.Name != name {
			continue
		}
		defaults := make(map[string]string, len(s.Arguments))
		for _, a := range s.Arguments {
			defaults[a.Name] = a.Default
		}
		vals := make([]any, len(s.TemplateArgs))
		for i, k := range s.TemplateArgs {
			if v, ok := args[k]; ok && v != "" {
				vals[i] = v
			} else {
				vals[i] = defaults[k]
			}
		}
		text := fmt.Sprintf(s.Template, vals...)
		return &PromptGetResult{
			Description: s.ResultDescription,
			Messages:    []PromptMessage{{Role: "user", Content: ContentBlock{Type: "text", Text: text}}},
		}, nil
	}
	return nil, &RPCError{Code: CodeInvalidParams, Message: fmt.Sprintf("unknown prompt %q", name)}
}
