package mcp

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/NullPunktsystems/Gongjang-core/pkg/mcpcore"
	"github.com/NullPunktsystems/Gongjang-core/pkg/mcpcore/packs"
	"github.com/NullPunktsystems/Gongjang-core/pkg/userplugin"
)

// RegisterDefaultBuiltins registers Aperture's 3 preinstalled opt-in built-in
// workspace modules (disabled by default, enabled on demand in Plugins Manager
// or CLI). Placed in headless pkg/mcp so both cmd/aperture-cli and internal/ui
// share one definition without violating the headless-layer DAG.
func RegisterDefaultBuiltins(mgr *userplugin.Manager) {
	if mgr == nil {
		return
	}
	mgr.RegisterBuiltin(
		userplugin.BuiltinSpec{
			Manifest: userplugin.Manifest{
				SchemaVersion: 1,
				ID:            "observables-suite",
				Name:          "RF, RCS & LiDAR Observables",
				Version:       "1.6.0",
				Author:        "Nullpunkt Systems",
				Description:   "Physical Optics RCS polar analysis, BVR detection envelopes, and 905/1064/1550 nm LiDAR optical observables.",
				Apps:          []string{"aperture"},
				Runtime:       userplugin.RuntimeBuiltin,
				Permissions:   []userplugin.Permission{userplugin.PermReadModel, userplugin.PermRegisterPanel},
			},
			DefaultEnabled: false,
			Contributes:    []string{"Simulate → Observables"},
		},
		userplugin.BuiltinSpec{
			Manifest: userplugin.Manifest{
				SchemaVersion: 1,
				ID:            "evo-mdao-studio",
				Name:          "Evolutionary MDAO & GPU Optimizer",
				Version:       "1.6.0",
				Author:        "Nullpunkt Systems",
				Description:   "MAP-Elites airfoil/wingbox evolution, SIMP rib topology optimization, and neural surrogate sweeps.",
				Apps:          []string{"aperture"},
				Runtime:       userplugin.RuntimeBuiltin,
				Permissions:   []userplugin.Permission{userplugin.PermReadModel, userplugin.PermWriteModel, userplugin.PermRegisterPanel},
			},
			DefaultEnabled: false,
			Contributes:    []string{"Optimize"},
		},
		userplugin.BuiltinSpec{
			Manifest: userplugin.Manifest{
				SchemaVersion: 1,
				ID:            "plm-compliance",
				Name:          "PLM & Certification Compliance",
				Version:       "1.6.0",
				Author:        "Nullpunkt Systems",
				Description:   "Requirements traceability matrix, FAR/MIL-STD verification gates, and engineering change compliance.",
				Apps:          []string{"aperture"},
				Runtime:       userplugin.RuntimeBuiltin,
				Permissions:   []userplugin.Permission{userplugin.PermReadModel, userplugin.PermRegisterPanel},
			},
			DefaultEnabled: false,
			Contributes:    []string{"Release → Compliance"},
		},
	)
}

// RegisterPluginTools registers Gongjang-core's 9 User Plugin Platform MCP tools
// (plugins_list, plugins_inspect, plugins_enable, plugins_disable, plugins_reload,
// plugins_run_command, plugins_scaffold, etc.) onto a Gongjang-core mcpcore.Server.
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

// RegisterPluginTools exposes Gongjang-core's User Plugin Platform MCP tools
// and enabled user plugin MCPToolContribs on this Aperture MCP Server via
// mcpcore.PluginToolBridge.
func (s *Server) RegisterPluginTools(mgr *userplugin.Manager) error {
	if s == nil {
		return fmt.Errorf("mcp: nil Server")
	}
	bridge, err := mcpcore.NewPluginToolBridge(s.name, s.version, mgr, func(srv *mcpcore.Server, m *userplugin.Manager) error {
		return RegisterPluginTools(srv, m, "")
	})
	if err != nil {
		return fmt.Errorf("mcp: register plugin tools: %w", err)
	}

	s.invalidateToolsListCache()
	for _, sp := range bridge.Specs() {
		name := sp.Name
		if err := s.core.RegisterTool(sp, func(ctx context.Context, rawArgs json.RawMessage) (any, error) {
			res, err := bridge.Call(ctx, name, rawArgs)
			if err != nil {
				return ErrorResult(&DomainError{Code: ErrInvalidParameter, Message: err.Error()}), nil
			}
			return TextResult(res)
		}); err != nil {
			s.invalidateToolsListCache()
			return fmt.Errorf("mcp: register plugin tool %q: %w", name, err)
		}
	}
	s.invalidateToolsListCache()
	return nil
}
