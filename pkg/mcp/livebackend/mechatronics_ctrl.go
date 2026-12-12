package livebackend

import (
	"context"
	"fmt"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/mcp"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/controller"
	"github.com/NullPunktsystems/Gongjang-core/pkg/hwproto"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/mechatronics"
)

func (lb *LiveBackend) handleMechatronicsAssemblyEdit(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	action := strings.ToLower(strings.TrimSpace(strArg(args, "action", "inspect")))
	asm := scene.GenerateDefaultStructuralAssembly(m)

	switch action {
	case "inspect", "auto_generate":
		// Return full auto-generated structural frame, detail fastener, joint, and .np-board inventory.
	case "add_fastener_circle":
		std := strArg(args, "standard_id", "M6")
		if _, ok := mechatronics.LookupFastener(std); !ok {
			return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: fmt.Sprintf("unknown fastener standard %q", std)}
		}
		count := intArg(args, "count", 8)
		if count < 1 || count > 64 {
			return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: "fastener count must be in [1..64]"}
		}
		radiusM := floatArg(args, "radius_m", 0.25)
		lengthMM := floatArg(args, "length_mm", 20.0)
		cx := floatArg(args, "x_m", 6.0)
		cy := floatArg(args, "y_m", 0.0)
		cz := floatArg(args, "z_m", 0.0)
		bolts := mechatronics.BoltCirclePattern(
			strArg(args, "id", "custom_bolt"),
			std,
			strArg(args, "parent_id", "bulkhead_wing_carrythrough"),
			math3d.Vec3{X: cx, Y: cy, Z: cz},
			math3d.Vec3{X: 1, Y: 0, Z: 0},
			radiusM,
			lengthMM,
			count,
			0.0,
		)
		asm.Fasteners = append(asm.Fasteners, bolts...)

	case "add_frame":
		kind := mechatronics.FrameMemberKind(strArg(args, "frame_kind", string(mechatronics.FrameBulkhead)))
		asm.Frames = append(asm.Frames, mechatronics.FrameMember{
			ID:             strArg(args, "id", "custom_frame"),
			Name:           strArg(args, "name", "Custom Structural Frame"),
			Kind:           kind,
			CenterCAD:      math3d.Vec3{X: floatArg(args, "x_m", 5.0), Y: floatArg(args, "y_m", 0.0), Z: floatArg(args, "z_m", 0.0)},
			SizeM:          math3d.Vec3{X: floatArg(args, "length_m", 0.04), Y: floatArg(args, "width_m", 1.2), Z: floatArg(args, "height_m", 0.9)},
			WebThicknessMM: floatArg(args, "web_thickness_mm", 4.0),
			FlangeWidthMM:  floatArg(args, "flange_width_mm", 24.0),
			MaterialID:     strArg(args, "material_id", "al_7075_t6"),
		})

	case "add_joint":
		kind := mechatronics.JointKind(strArg(args, "joint_kind", string(mechatronics.JointRevoluteMotor)))
		asm.Joints = append(asm.Joints, mechatronics.KinematicJoint{
			ID:             strArg(args, "id", "custom_joint"),
			Name:           strArg(args, "name", "Custom Actuated Joint"),
			Kind:           kind,
			ParentID:       strArg(args, "parent_id", "bulkhead_wing_carrythrough"),
			ChildID:        strArg(args, "child_id", "payload"),
			OriginCAD:      math3d.Vec3{X: floatArg(args, "x_m", 6.0), Y: floatArg(args, "y_m", 0.0), Z: floatArg(args, "z_m", 0.0)},
			AxisCAD:        math3d.Vec3{X: 0, Y: 1, Z: 0},
			MinLimit:       floatArg(args, "min_limit", -30.0),
			MaxLimit:       floatArg(args, "max_limit", 30.0),
			MaxSlewRate:    floatArg(args, "max_slew_rate", 90.0),
			MaxRPM:         floatArg(args, "max_rpm", 10000.0),
			StallTorqueNm:  floatArg(args, "stall_torque_nm", 25.0),
			NominalVoltV:   28.0,
			NoLoadCurrentA: 0.4,
			PeakCurrentA:   14.0,
			MassKg:         floatArg(args, "mass_kg", 1.2),
		})
	default:
		return nil, &mcp.DomainError{
			Code:    mcp.ErrInvalidParameter,
			Message: fmt.Sprintf("unknown mechatronics action %q (want inspect|auto_generate|add_fastener_circle|add_frame|add_joint)", action),
		}
	}

	bom := mechatronics.BuildFastenerBOM(asm.Fasteners)
	meshParts := scene.BuildMechatronicsAssemblyParts(asm)
	totalTris := 0
	for _, p := range meshParts {
		if p.Mesh != nil {
			totalTris += p.Mesh.TriangleCount()
		}
	}

	sampleSpec, _ := mechatronics.LookupFastener("HL10-6")
	sampleLoad := mechatronics.AnalyzeFastenerLoad(sampleSpec, "ti_6al_4v", 2400.0, 1200.0)

	return map[string]any{
		"revision_id":            m.Revision,
		"action":                 action,
		"assembly_id":            asm.ID,
		"frame_count":            len(asm.Frames),
		"fastener_count":         len(asm.Fasteners),
		"joint_count":            len(asm.Joints),
		"mounted_board_count":    len(asm.Boards),
		"total_assembly_mass_kg": asm.TotalMassKg(),
		"mesh_triangles":         totalTris,
		"fastener_bom":           bom,
		"sample_fastener_check":  sampleLoad,
		"available_fasteners":    len(mechatronics.ListFastenerSpecs()),
	}, nil
}

func (lb *LiveBackend) handleControllerBenchTest(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	script := strings.TrimSpace(strArg(args, "script", ""))
	if script == "" {
		script = controller.DefaultControlScript()
	}
	scenario := strArg(args, "scenario", "multi_axis_check")
	durS := floatArg(args, "duration_s", 4.0)
	if durS <= 0 || durS > 20.0 {
		return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: "duration_s must be in (0, 20]"}
	}
	rateHz := intArg(args, "rate_hz", 200)
	if rateHz < 50 || rateHz > 1000 {
		return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: "rate_hz must be in [50..1000]"}
	}

	prog, err := controller.Compile(script)
	if err != nil {
		return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: err.Error()}
	}
	board := mechatronics.DefaultFlightControllerBoard()
	rep, err := controller.RunIronBirdBench(prog, &board, scenario, durS, rateHz)
	if err != nil {
		return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: err.Error()}
	}
	return map[string]any{
		"revision_id":         m.Revision,
		"board_id":            board.ID,
		"scenario":            rep.Scenario,
		"rate_hz":             rep.RateHz,
		"ticks_executed":      rep.TicksExecuted,
		"peak_current_a":      rep.PeakCurrentA,
		"min_bus_volt_v":      rep.MinBusVoltV,
		"peak_board_temp_c":   rep.PeakBoardTempC,
		"brownout_detected":   rep.BrownoutDetected,
		"thermal_fault":       rep.ThermalFault,
		"final_pitch_err_deg": rep.FinalPitchErrDeg,
		"final_roll_err_deg":  rep.FinalRollErrDeg,
		"pass":                rep.Pass,
		"alerts":              rep.Alerts,
		"trace_samples":       len(rep.Trace),
	}, nil
}

func (lb *LiveBackend) handleControllerExportC99(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	script := strings.TrimSpace(strArg(args, "script", ""))
	if script == "" {
		script = controller.DefaultControlScript()
	}
	prefix := strArg(args, "func_prefix", "np_ctrl")
	rateHz := intArg(args, "rate_hz", 400)
	includeDrivers := boolArg(args, "include_real_drivers", true)

	prog, err := controller.Compile(script)
	if err != nil {
		return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: err.Error()}
	}
	cSrc, err := controller.ExportC99(prog, prefix)
	if err != nil {
		return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: err.Error()}
	}
	out := map[string]any{
		"revision_id": m.Revision,
		"func_prefix": prefix,
		"statements":  len(prog.Statements),
		"c99_bytes":   len(cSrc),
		"c99_source":  cSrc,
	}
	if includeDrivers {
		layout := lb.getOrInitHardware(m)
		devs := hardware.ControlAPIsForLayout(layout)
		fw := hwproto.GenerateHardwareFirmwareC99(m.Meta.Name, cSrc, devs, rateHz)
		out["driver_header"] = fw.DriverHeader
		out["vehicle_firmware_c"] = fw.FirmwareC
		out["device_count"] = fw.DeviceCount
		out["channel_count"] = fw.ChannelCount
		out["protocols"] = fw.Protocols
	}
	return out, nil
}

func (lb *LiveBackend) handleHardwareControlAPI(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	catID := strings.TrimSpace(strArg(args, "catalog_id", ""))
	if catID != "" {
		api, ok := hardware.ControlAPIForCatalogID(catID)
		if !ok {
			return nil, &mcp.DomainError{
				Code:    mcp.ErrInvalidParameter,
				Message: fmt.Sprintf("unknown catalog_id %q", catID),
			}
		}
		return map[string]any{
			"revision_id": m.Revision,
			"mode":        "catalog_part",
			"part":        api,
		}, nil
	}

	layout := lb.getOrInitHardware(m)
	apis := hardware.ControlAPIsForLayout(layout)
	protoCounts := map[string]int{}
	activeCount := 0
	for _, a := range apis {
		protoCounts[string(a.PrimaryProtocol)]++
		if a.PrimaryProtocol != hwproto.ProtocolPassive {
			activeCount++
		}
	}
	return map[string]any{
		"revision_id":      m.Revision,
		"mode":             "active_aircraft_layout",
		"aircraft_name":    m.Meta.Name,
		"installed_parts":  len(apis),
		"active_bus_parts": activeCount,
		"protocol_summary": protoCounts,
		"parts":            apis,
	}, nil
}
