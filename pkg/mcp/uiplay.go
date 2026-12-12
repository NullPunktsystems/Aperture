package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/NullPunktsystems/Gongjang-core/pkg/mcpcore"
	"github.com/NullPunktsystems/Gongjang-core/pkg/mcpcore/uiplay"
)

// RegisterUIPlayTools registers Gongjang-core's 8 real-user GUI playtest MCP tools
// (ui_list_widgets, ui_click, ui_swipe, ui_scroll, ui_type, ui_key, ui_screenshot,
// ui_playtest_journey) onto a Gongjang-core mcpcore.Server.
func RegisterUIPlayTools(srv *mcpcore.Server, drv uiplay.PlayDriver, prefix string) error {
	return uiplay.RegisterTools(srv, drv, prefix)
}

// RegisterUIPlayTools exposes Gongjang-core's 8 real-user GUI playtest MCP tools on
// this Aperture MCP Server backed by drv (either uiplay.NewIPCDriver for a live IDE
// socket or uiplay.NewHeadlessGioDriver for in-process testing).
func (s *Server) RegisterUIPlayTools(drv uiplay.PlayDriver) error {
	if s == nil {
		return fmt.Errorf("mcp: nil Server")
	}
	if drv == nil {
		return fmt.Errorf("mcp: nil uiplay.PlayDriver")
	}
	coreSrv := mcpcore.NewServer(mcpcore.ServerConfig{
		Name:    s.name,
		Version: s.version,
	})
	if err := uiplay.RegisterTools(coreSrv, drv, ""); err != nil {
		return fmt.Errorf("mcp: register uiplay tools: %w", err)
	}

	specs := coreSrv.Registry().List()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.uiPlaySrv = coreSrv
	if s.uiPlayTools == nil {
		s.uiPlayTools = make(map[string]bool, len(specs))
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
		if sp.Name == "ui_list_widgets" || sp.Name == "ui_screenshot" {
			risk = RiskRead
		}
		td := ToolDescriptor{
			Name:        sp.Name,
			Category:    "uiplay",
			Risk:        risk,
			Description: sp.Description,
			InputSchema: schemaMap,
			Annotations: makeAnnotations(risk),
		}
		if _, exists := s.toolMap[td.Name]; !exists {
			s.tools = append(s.tools, td)
		}
		s.toolMap[td.Name] = td
		s.uiPlayTools[td.Name] = true
	}
	sort.Slice(s.tools, func(i, j int) bool { return s.tools[i].Name < s.tools[j].Name })
	return nil
}

func (s *Server) isUIPlayTool(name string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.uiPlaySrv != nil && s.uiPlayTools[name]
}

func (s *Server) callUIPlayTool(ctx context.Context, name string, args map[string]any) *CallToolResult {
	s.mu.RLock()
	coreSrv := s.uiPlaySrv
	s.mu.RUnlock()
	if coreSrv == nil {
		return ErrorResult(&DomainError{
			Code:    ErrBackendUnavailable,
			Message: "uiplay driver not registered",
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
