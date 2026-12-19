package mcp

import (
	"fmt"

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
	s.invalidateToolsListCache()
	if err := uiplay.RegisterTools(s.core, drv, ""); err != nil {
		s.invalidateToolsListCache()
		return fmt.Errorf("mcp: register uiplay tools: %w", err)
	}
	s.invalidateToolsListCache()
	return nil
}
