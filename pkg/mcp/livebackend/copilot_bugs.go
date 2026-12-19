package livebackend

import (
	"context"
	"fmt"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/airframevcs"
	"github.com/NullPunktsystems/Aperture/pkg/evo/neural"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func (lb *LiveBackend) handleAirframeCopilotAndBugs(
	ctx context.Context,
	m *model.AircraftModel,
	args map[string]any,
) (any, error) {
	action := strings.ToLower(strings.TrimSpace(strArg(args, "action", "scan")))

	lb.mu.RLock()
	hw := lb.activeHardware
	if hw != nil {
		hw = hw.Clone()
	}
	comments := lb.airframeComments
	lb.mu.RUnlock()
	if comments == nil {
		comments = airframevcs.NewCommentStore()
		lb.mu.Lock()
		if lb.airframeComments == nil {
			lb.airframeComments = comments
		}
		comments = lb.airframeComments
		lb.mu.Unlock()
	}

	switch action {
	case "add_comment":
		sev := airframevcs.Severity(strings.ToUpper(strings.TrimSpace(strArg(args, "severity", "WARN"))))
		cmt, err := comments.AddComment(airframevcs.SpatialComment{
			PartID: strArg(args, "part_id", "wing_main"),
			AnchorCAD: math3d.Vec3{
				X: floatArg(args, "x_m", 0),
				Y: floatArg(args, "y_m", 0),
				Z: floatArg(args, "z_m", 0),
			},
			Author:   strArg(args, "author", "mcp-agent"),
			Title:    strArg(args, "title", ""),
			Body:     strArg(args, "body", ""),
			Severity: sev,
		})
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"action":  "add_comment",
			"comment": cmt,
			"focus":   cmt.FocusTarget(),
		}, nil

	case "resolve_comment":
		cid := strings.TrimSpace(strArg(args, "comment_id", ""))
		if err := comments.Resolve(cid, strArg(args, "author", "mcp-agent")); err != nil {
			return nil, err
		}
		return map[string]any{
			"action":     "resolve_comment",
			"comment_id": cid,
			"resolved":   true,
		}, nil

	case "jump_to_comment":
		cid := strings.TrimSpace(strArg(args, "comment_id", ""))
		focus, err := comments.JumpToComment(cid)
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"action": "jump_to_comment",
			"focus":  focus,
		}, nil

	case "auto_fix":
		bugID := strings.TrimSpace(strArg(args, "bug_id", ""))
		if bugID == "" {
			return nil, fmt.Errorf("airframe_copilot_and_bugs: bug_id is required for action=auto_fix")
		}
		cloned, err := m.Clone()
		if err != nil {
			return nil, fmt.Errorf("clone model for auto_fix: %w", err)
		}
		scanCfg := airframevcs.ScanConfig{
			Model:    cloned,
			Layout:   hw,
			Comments: comments,
		}
		fixRes, err := airframevcs.ApplyAirframeAutoFix(&scanCfg, bugID)
		if err != nil {
			return nil, err
		}
		if err := cloned.Finalize(); err != nil {
			return nil, fmt.Errorf("finalize fixed model: %w", err)
		}
		if err := lb.ReplaceModel(cloned); err != nil {
			return nil, fmt.Errorf("apply fixed model: %w", err)
		}
		afterScan := airframevcs.ScanAirframeBugs(scanCfg)
		copIn := airframevcs.BuildCopilotInput(scanCfg, afterScan)
		copRep := neural.EvaluateAirframeCopilot(copIn)
		return map[string]any{
			"action":   "auto_fix",
			"fix":      fixRes,
			"bugs":     afterScan,
			"copilot":  copRep,
			"comments": comments.List(),
		}, nil

	default: // "scan"
		scanCfg := airframevcs.ScanConfig{
			Model:    m,
			Layout:   hw,
			Comments: comments,
		}
		scanRep := airframevcs.ScanAirframeBugs(scanCfg)
		copIn := airframevcs.BuildCopilotInput(scanCfg, scanRep)
		copRep := neural.EvaluateAirframeCopilot(copIn)
		return map[string]any{
			"action":       "scan",
			"bugs":         scanRep,
			"copilot":      copRep,
			"fleet_status": neural.DefaultCopilotFleet().Status(),
			"comments":     comments.List(),
		}, nil
	}
}
