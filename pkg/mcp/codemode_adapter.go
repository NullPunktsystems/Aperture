package mcp

import (
	"errors"
	"strings"

	"github.com/NullPunktsystems/Gongjang-core/pkg/codemode"
	codemodecli "github.com/NullPunktsystems/Gongjang-core/pkg/codemode/cli"
	codemodemcp "github.com/NullPunktsystems/Gongjang-core/pkg/codemode/mcp"
	"github.com/NullPunktsystems/Gongjang-core/pkg/mcpcore"
)

// CodeModeRegistry exports all Aperture MCP tools registered on s into a
// Gongjang-core codemode.Registry. Legacy underscore tool names are preserved
// as Aliases, canonical names use category.action dotted notation, ReadOnly is
// derived from RiskClass (RiskRead/RiskCompute) or readOnlyHint, and existing
// beforeToolCall + human-mode gates are enforced inside each tool handler.
func (s *Server) CodeModeRegistry() (*codemode.Registry, error) {
	if s == nil || s.core == nil {
		return nil, errors.New("mcp: nil server")
	}
	reg, err := s.core.ToCodeModeRegistry(s.codeModeOptions()...)
	if err != nil {
		return nil, err
	}
	if err := s.registerAeroPolicyTools(reg); err != nil {
		return nil, err
	}
	return reg, nil
}

// CodeModeMCPServer builds a Gongjang-core Code-Mode (or Classic) MCP server
// backed by all tools registered on s.
func (s *Server) CodeModeMCPServer(cfg codemodemcp.ServerConfig) (*codemodemcp.Server, error) {
	if s == nil || s.core == nil {
		return nil, errors.New("mcp: nil server")
	}
	reg, err := s.CodeModeRegistry()
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(cfg.AppName) == "" {
		cfg.AppName = s.name
	}
	if strings.TrimSpace(cfg.Version) == "" {
		cfg.Version = s.version
	}
	if cfg.Mode == "" {
		cfg.Mode = codemodemcp.ModeCodeMode
	}
	return codemodemcp.NewServer(reg, cfg), nil
}

// CodeModeCLIRunner builds a Gongjang-core CLI runner backed by all tools
// registered on s, enabling typed subcommand execution, shell completions,
// and Markdown docs generation while honoring existing gating hooks.
func (s *Server) CodeModeCLIRunner(cfg codemodecli.Config) (*codemodecli.Runner, error) {
	if s == nil || s.core == nil {
		return nil, errors.New("mcp: nil server")
	}
	reg, err := s.CodeModeRegistry()
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(cfg.AppName) == "" {
		cfg.AppName = s.name
	}
	if strings.TrimSpace(cfg.Version) == "" {
		cfg.Version = s.version
	}
	if strings.TrimSpace(cfg.Description) == "" {
		cfg.Description = "Aperture aerospace engineering CLI & MCP tool runner"
	}
	return codemodecli.New(reg, cfg), nil
}

func (s *Server) codeModeOptions() []mcpcore.CodeModeOption {
	byName := make(map[string]ToolDescriptor)
	for _, td := range ToolSchemaRegistry() {
		byName[td.Name] = td
	}
	return []mcpcore.CodeModeOption{
		mcpcore.WithCodeModeReadOnly(func(spec mcpcore.ToolSpec) bool {
			if td, ok := byName[spec.Name]; ok {
				return td.Risk == RiskRead || td.Risk == RiskCompute || td.Annotations.ReadOnlyHint
			}
			if spec.Annotations != nil {
				if ro, ok := spec.Annotations["readOnlyHint"].(bool); ok {
					return ro
				}
			}
			return false
		}),
		mcpcore.WithCodeModeGateFeature(func(spec mcpcore.ToolSpec) string {
			return spec.Name
		}),
	}
}
