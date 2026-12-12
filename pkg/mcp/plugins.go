package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/NullPunktsystems/Gongjang-core/pkg/mcpcore"
	"github.com/NullPunktsystems/Gongjang-core/pkg/mcpcore/packs"
	"github.com/NullPunktsystems/Gongjang-core/pkg/userplugin"
)

// RegisterPluginTools registers Gongjang-core's 7 User Plugin Platform MCP tools
// (plugins_list, plugins_inspect, plugins_enable, plugins_disable, plugins_reload,
// plugins_run_command, plugins_scaffold) onto a Gongjang-core mcpcore.Server.
func RegisterPluginTools(srv *mcpcore.Server, mgr *userplugin.Manager, prefix string) error {
	if srv == nil {
		return fmt.Errorf("mcp: nil mcpcore.Server")
	}
	if mgr == nil {
		return fmt.Errorf("mcp: nil userplugin.Manager")
	}
	return packs.RegisterPlugins(srv, packs.PackConfig{
		Prefix:        prefix,
		PluginManager: mgr,
	})
}

// RegisterPluginTools exposes Gongjang-core's 7 User Plugin Platform MCP tools
// on this Aperture MCP Server backed by mgr.
func (s *Server) RegisterPluginTools(mgr *userplugin.Manager) error {
	if s == nil {
		return fmt.Errorf("mcp: nil Server")
	}
	if mgr == nil {
		return fmt.Errorf("mcp: nil userplugin.Manager")
	}
	coreSrv := mcpcore.NewServer(mcpcore.ServerConfig{
		Name:    s.name,
		Version: s.version,
	})
	if err := RegisterPluginTools(coreSrv, mgr, ""); err != nil {
		return fmt.Errorf("mcp: register plugin tools: %w", err)
	}

	specs := coreSrv.Registry().List()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pluginSrv = coreSrv
	if s.pluginTools == nil {
		s.pluginTools = make(map[string]bool, len(specs))
	}
	for _, sp := range specs {
		var schemaMap map[string]any
		if len(sp.InputSchema) > 0 {
			_ = json.Unmarshal(sp.InputSchema, &schemaMap)
		}
		if schemaMap == nil {
			schemaMap = map[string]any{"type": "object", "properties": map[string]any{}}
		}
		risk := RiskMutate
		if sp.Name == "plugins_list" || sp.Name == "plugins_inspect" {
			risk = RiskRead
		}
		td := ToolDescriptor{
			Name:        sp.Name,
			Category:    "plugins",
			Risk:        risk,
			Description: sp.Description,
			InputSchema: schemaMap,
			Annotations: makeAnnotations(risk),
		}
		if _, exists := s.toolMap[td.Name]; !exists {
			s.tools = append(s.tools, td)
		}
		s.toolMap[td.Name] = td
		s.pluginTools[td.Name] = true
	}
	sort.Slice(s.tools, func(i, j int) bool { return s.tools[i].Name < s.tools[j].Name })
	return nil
}

func (s *Server) isPluginTool(name string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.pluginSrv != nil && s.pluginTools[name]
}

func (s *Server) callPluginTool(ctx context.Context, name string, args map[string]any) *CallToolResult {
	s.mu.RLock()
	coreSrv := s.pluginSrv
	s.mu.RUnlock()
	if coreSrv == nil {
		return ErrorResult(&DomainError{
			Code:    ErrBackendUnavailable,
			Message: "plugin manager not registered",
		})
	}
	rawArgs, err := json.Marshal(args)
	if err != nil {
		return ErrorResult(&DomainError{
			Code:    ErrInvalidParameter,
			Message: err.Error(),
		})
	}
	res, err := coreSrv.Registry().Call(ctx, name, rawArgs)
	if err != nil {
		return ErrorResult(&DomainError{
			Code:    ErrInvalidParameter,
			Message: err.Error(),
		})
	}
	out, err := TextResult(res)
	if err != nil {
		return ErrorResult(&DomainError{
			Code:    ErrBackendUnavailable,
			Message: err.Error(),
		})
	}
	return out
}
