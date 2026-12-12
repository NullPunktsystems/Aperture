package livebackend

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/aero/cfd"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l3"
	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	geomio "github.com/NullPunktsystems/Aperture/pkg/geom/io"
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/mcp"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func vec3Arg(args map[string]any, key string) math3d.Vec3 {
	if arr, ok := args[key].([]any); ok && len(arr) >= 3 {
		x, _ := arr[0].(float64)
		y, _ := arr[1].(float64)
		z, _ := arr[2].(float64)
		return math3d.Vec3{X: x, Y: y, Z: z}
	}
	if arr, ok := args[key].([]float64); ok && len(arr) >= 3 {
		return math3d.Vec3{X: arr[0], Y: arr[1], Z: arr[2]}
	}
	return math3d.Vec3{}
}

func buildFuselagePanelMesh(ef *component.EvaluatedFuselage, compID, surfID uint32) *mesh.PanelMesh {
	if ef == nil || len(ef.Rings) < 2 {
		return nil
	}
	rings := make([][]math3d.Vec3, len(ef.Rings))
	for i, r := range ef.Rings {
		n := len(r.Ring3D)
		if n > 3 && r.Ring3D[0].Dist(r.Ring3D[n-1]) < 1e-9 {
			n--
		}
		rings[i] = r.Ring3D[:n]
	}
	return mesh.BuildClosedLoftMesh(rings, compID, surfID)
}

func mergePanelMeshes(meshes ...*mesh.PanelMesh) *mesh.PanelMesh {
	out := &mesh.PanelMesh{}
	for _, src := range meshes {
		if src == nil || len(src.Faces) == 0 {
			continue
		}
		vBase := uint32(len(out.Vertices))
		fBase := uint32(len(out.Faces))
		out.Vertices = append(out.Vertices, src.Vertices...)
		for i, f := range src.Faces {
			out.Faces = append(out.Faces, [4]uint32{f[0] + vBase, f[1] + vBase, f[2] + vBase, f[3] + vBase})
			out.FaceIsTri = append(out.FaceIsTri, src.FaceIsTri[i])
			out.Normals = append(out.Normals, src.Normals[i])
			out.Areas = append(out.Areas, src.Areas[i])
			if i < len(src.ComponentID) {
				out.ComponentID = append(out.ComponentID, src.ComponentID[i])
			}
			if i < len(src.SurfaceID) {
				out.SurfaceID = append(out.SurfaceID, src.SurfaceID[i])
			}
		}
		for _, te := range src.TEEdges {
			out.TEEdges = append(out.TEEdges, mesh.Edge{
				V0:         te.V0 + vBase,
				V1:         te.V1 + vBase,
				FaceUpper:  te.FaceUpper + fBase,
				FaceLower:  te.FaceLower + fBase,
				WakeBisect: te.WakeBisect,
			})
		}
	}
	return out
}

func (lb *LiveBackend) recordRevisionModel(m *model.AircraftModel) {
	if m == nil || m.Revision == "" {
		return
	}
	cp := *m
	lb.mu.Lock()
	if lb.revModels == nil {
		lb.revModels = make(map[model.RevisionID]*model.AircraftModel)
	}
	lb.revModels[m.Revision] = &cp
	lb.mu.Unlock()
}

func (lb *LiveBackend) resolveRevisionModel(ctx context.Context, key string, fallback *model.AircraftModel) (model.RevisionID, *model.AircraftModel) {
	rev := model.RevisionID(key)
	for _, tag := range lb.ListRevisions(ctx) {
		if tag.Label == key || string(tag.Revision) == key {
			rev = tag.Revision
			break
		}
	}
	lb.mu.RLock()
	m := lb.revModels[rev]
	lb.mu.RUnlock()
	if m == nil {
		m = fallback
	}
	return rev, m
}

func (lb *LiveBackend) handleProjectDiff(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	fromKey, _ := args["from_rev"].(string)
	toKey, _ := args["to_rev"].(string)
	includeMass := boolArg(args, "include_mass_delta", true)

	fromRev, fromM := lb.resolveRevisionModel(ctx, fromKey, m)
	toRev, toM := lb.resolveRevisionModel(ctx, toKey, m)

	res := map[string]any{
		"from_rev": fromRev,
		"to_rev":   toRev,
		"equal":    fromRev == toRev,
		"geometry_delta": map[string]any{
			"wings_delta":     len(toM.Geometry.Wings) - len(fromM.Geometry.Wings),
			"fuselages_delta": len(toM.Geometry.Fuselages) - len(fromM.Geometry.Fuselages),
			"controls_delta":  len(toM.Geometry.Controls) - len(fromM.Geometry.Controls),
			"stores_delta":    len(toM.Geometry.Stores) - len(fromM.Geometry.Stores),
			"s_ref_delta_m2":  toM.Ref.SRef - fromM.Ref.SRef,
			"b_ref_delta_m":   toM.Ref.BRef - fromM.Ref.BRef,
			"mac_delta_m":     toM.Ref.CRef - fromM.Ref.CRef,
		},
	}
	if includeMass {
		msFrom, _ := buildMassModel(fromM).Compute()
		msTo, _ := buildMassModel(toM).Compute()
		res["mass_delta"] = map[string]any{
			"mass_delta_kg": msTo.MassKg - msFrom.MassKg,
			"cg_delta_cad_m": []float64{
				msTo.CGCAD.X - msFrom.CGCAD.X,
				msTo.CGCAD.Y - msFrom.CGCAD.Y,
				msTo.CGCAD.Z - msFrom.CGCAD.Z,
			},
		}
	}
	return res, nil
}

func parseContourYZ(raw any) ([][2]float64, error) {
	if raw == nil {
		return nil, nil
	}
	if typed, ok := raw.([][2]float64); ok {
		if len(typed) < 3 {
			return nil, &mcp.DomainError{
				Code:    mcp.ErrInvalidParameter,
				Message: fmt.Sprintf("fuselage_upsert: contour_yz requires at least 3 [y, z] vertices (got %d)", len(typed)),
			}
		}
		out := make([][2]float64, len(typed))
		for i, pt := range typed {
			if !isFiniteNum(pt[0]) || !isFiniteNum(pt[1]) {
				return nil, &mcp.DomainError{
					Code:    mcp.ErrInvalidParameter,
					Message: fmt.Sprintf("fuselage_upsert: contour_yz vertex %d has non-finite coordinate", i),
				}
			}
			out[i] = pt
		}
		return out, nil
	}
	arr, ok := raw.([]any)
	if !ok {
		return nil, &mcp.DomainError{
			Code:    mcp.ErrInvalidParameter,
			Message: "fuselage_upsert: contour_yz must be an array of [y, z] pairs",
		}
	}
	if len(arr) < 3 {
		return nil, &mcp.DomainError{
			Code:    mcp.ErrInvalidParameter,
			Message: fmt.Sprintf("fuselage_upsert: contour_yz requires at least 3 [y, z] vertices (got %d)", len(arr)),
		}
	}
	out := make([][2]float64, 0, len(arr))
	for i, elem := range arr {
		var y, z float64
		var okY, okZ bool
		switch pt := elem.(type) {
		case []any:
			if len(pt) == 2 {
				y, okY = toFloat(pt[0])
				z, okZ = toFloat(pt[1])
			}
		case []float64:
			if len(pt) == 2 {
				y, z, okY, okZ = pt[0], pt[1], true, true
			}
		case [2]float64:
			y, z, okY, okZ = pt[0], pt[1], true, true
		}
		if !okY || !okZ || !isFiniteNum(y) || !isFiniteNum(z) {
			return nil, &mcp.DomainError{
				Code:    mcp.ErrInvalidParameter,
				Message: fmt.Sprintf("fuselage_upsert: contour_yz vertex %d must be a finite [y, z] pair", i),
			}
		}
		out = append(out, [2]float64{y, z})
	}
	return out, nil
}

func mirrorFuselageSpec(src model.FuselageSpec, mirrorID string) model.FuselageSpec {
	dst := src
	dst.ID = mirrorID
	dst.OriginCAD.Y = -src.OriginCAD.Y
	dst.Sections = make([]model.FuselageSection, len(src.Sections))
	for i, s := range src.Sections {
		ms := s
		if len(s.ContourYZ) > 0 {
			mc := make([][2]float64, len(s.ContourYZ))
			for j, pt := range s.ContourYZ {
				mc[len(s.ContourYZ)-1-j] = [2]float64{-pt[0], pt[1]}
			}
			ms.ContourYZ = mc
		}
		dst.Sections[i] = ms
	}
	return dst
}

func upsertFuselageByID(dst *model.AircraftModel, spec model.FuselageSpec) {
	for i := range dst.Geometry.Fuselages {
		if dst.Geometry.Fuselages[i].ID == spec.ID {
			dst.Geometry.Fuselages[i] = spec
			return
		}
	}
	dst.Geometry.Fuselages = append(dst.Geometry.Fuselages, spec)
}

func (lb *LiveBackend) handleFuselageUpsert(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	id, _ := args["id"].(string)
	role, _ := args["role"].(string)
	symStr := strings.ToLower(strings.TrimSpace(stringArg(args, "symmetry")))
	rationale, _ := args["rationale"].(string)
	orig := vec3Arg(args, "origin_cad_m")
	recomputeRef := boolArg(args, "recompute_ref", true)

	name := id
	if trimmedRole := strings.TrimSpace(role); trimmedRole != "" {
		name = trimmedRole
	}

	var secs []model.FuselageSection
	if rawSecs, ok := args["stations"].([]any); ok {
		for _, item := range rawSecs {
			sm, _ := item.(map[string]any)
			xM, _ := toFloat(sm["x_m"])
			zM, _ := toFloat(sm["z_center_m"])
			wM, _ := toFloat(sm["width_m"])
			hM, _ := toFloat(sm["height_m"])
			exp, _ := toFloat(sm["superellipse_n"])
			chineDeg, _ := toFloat(sm["chine_angle_deg"])
			contourYZ, err := parseContourYZ(sm["contour_yz"])
			if err != nil {
				return nil, err
			}
			if len(contourYZ) >= 3 && (wM <= 0 || hM <= 0) {
				minY, maxY := math.Inf(1), math.Inf(-1)
				minZ, maxZ := math.Inf(1), math.Inf(-1)
				for _, pt := range contourYZ {
					minY, maxY = math.Min(minY, pt[0]), math.Max(maxY, pt[0])
					minZ, maxZ = math.Min(minZ, pt[1]), math.Max(maxZ, pt[1])
				}
				if wM <= 0 && maxY > minY {
					wM = maxY - minY
				}
				if hM <= 0 && maxZ > minZ {
					hM = maxZ - minZ
				}
			}
			shape := "ellipse"
			expTop, expBot := exp, exp
			if chineDeg > 0 {
				shape = "chine"
				// Steeper chine angle yields sharper lateral crease exponents in [1.20, 1.85].
				frac := math.Min(1.0, chineDeg/60.0)
				expTop = 1.85 - 0.55*frac
				expBot = 1.75 - 0.55*frac
			} else if exp > 0 && math.Abs(exp-2.0) > 1e-3 {
				shape = "superellipse"
			}
			openLoopSec, _ := sm["open_loop"].(bool)
			openStartDeg, _ := toFloat(sm["open_arc_start_deg"])
			openEndDeg, _ := toFloat(sm["open_arc_end_deg"])
			secs = append(secs, model.FuselageSection{
				StationX:        xM,
				CenterZ:         zM,
				Width:           wM,
				Height:          hM,
				Shape:           shape,
				ExpTop:          expTop,
				ExpBot:          expBot,
				ContourYZ:       contourYZ,
				OpenLoop:        openLoopSec,
				OpenArcStartDeg: openStartDeg,
				OpenArcEndDeg:   openEndDeg,
			})
		}
	}
	shellThick, _ := toFloat(args["shell_thickness_m"])
	spec := model.FuselageSpec{
		ID:              id,
		Name:            name,
		Role:            strings.TrimSpace(role),
		OriginCAD:       orig,
		Sections:        secs,
		OpenLoop:        boolArg(args, "open_loop", false),
		ShellThicknessM: shellThick,
		OpenAft:         boolArg(args, "open_aft", false),
		OpenNose:        boolArg(args, "open_nose", false),
	}
	if spec.IsCanopy() {
		spec.OpenLoop = true
		spec.OpenArcStartDeg = 0
		spec.OpenArcEndDeg = 180
		if spec.ShellThicknessM <= 0 {
			spec.ShellThicknessM = 0.03
		}
	}

	var mirrorSpec *model.FuselageSpec
	paths := []string{"geometry.fuselages[" + id + "]"}
	if symStr == "xz_mirror" && math.Abs(orig.Y) > 0.01 {
		ms := mirrorFuselageSpec(spec, id+"_mirror")
		mirrorSpec = &ms
		paths = append(paths, "geometry.fuselages["+ms.ID+"]")
	}

	cmd := &model.FuncCommand{
		CmdID: "fuselage_upsert:" + id,
		Desc:  "Upsert fuselage " + id,
		Paths: paths,
		DoFn: func(dst *model.AircraftModel) error {
			upsertFuselageByID(dst, spec)
			if mirrorSpec != nil {
				upsertFuselageByID(dst, *mirrorSpec)
			}
			if recomputeRef {
				mcp.RecomputeReferenceGeom(dst)
			}
			return nil
		},
	}
	next, _, err := lb.CommitCommand(ctx, cmd, rationale)
	if err != nil {
		return nil, err
	}
	lb.recordRevisionModel(next)
	out := map[string]any{
		"revision_id":   next.Revision,
		"component_id":  id,
		"station_count": len(secs),
		"reference": map[string]any{
			"s_ref_m2":       next.Ref.SRef,
			"b_ref_m":        next.Ref.BRef,
			"mac_m":          next.Ref.CRef,
			"moment_ref_cad": []float64{next.Ref.MRCCAD.X, next.Ref.MRCCAD.Y, next.Ref.MRCCAD.Z},
		},
	}
	if mirrorSpec != nil {
		out["symmetry"] = "xz_mirror"
		out["mirrored_component_id"] = mirrorSpec.ID
	}
	lb.AttachSpatialFeedback(out, next, id)
	return out, nil
}

func defaultControlSlotForType(surfType string) model.ControlSlot {
	switch strings.ToLower(strings.TrimSpace(surfType)) {
	case "elevator", "stabilator":
		return model.SlotElevator
	case "aileron", "flaperon":
		return model.SlotAileron
	case "rudder", "ruddervator":
		return model.SlotRudder
	case "flap", "plain_flap", "slotted_flap", "fowler_flap":
		return model.SlotFlap
	case "slat", "leading_edge_flap":
		return model.SlotSlat
	case "speedbrake", "airbrake":
		return model.SlotSpeedbrake
	case "canard":
		return model.SlotCanard
	case "elevon", "left_elevon":
		return model.SlotLeftElevon
	case "right_elevon":
		return model.SlotRightElevon
	case "spoiler", "left_spoiler":
		return model.SlotLeftSpoiler
	case "right_spoiler":
		return model.SlotRightSpoiler
	case "tvc_pitch":
		return model.SlotTVCPitch
	case "tvc_yaw":
		return model.SlotTVCYaw
	case "gear":
		return model.SlotGear
	default:
		return model.SlotElevator
	}
}

func (lb *LiveBackend) handleControlSurfaceUpsert(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	id, _ := args["id"].(string)
	parentID, _ := args["parent_wing_id"].(string)
	cType, _ := args["type"].(string)
	symMode, _ := args["symmetry_mode"].(string)
	etaIn := floatArg(args, "eta_inboard", 0.1)
	etaOut := floatArg(args, "eta_outboard", 0.8)
	chordFrac := floatArg(args, "chord_fraction", 0.25)
	minDeg := floatArg(args, "min_deflection_deg", -25.0)
	maxDeg := floatArg(args, "max_deflection_deg", 25.0)

	slot := defaultControlSlotForType(cType)
	if _, hasSlot := args["control_slot"]; hasSlot {
		slot = model.ControlSlot(intArg(args, "control_slot", int(slot)))
	}

	hinge := math.Max(0.05, math.Min(0.95, 1.0-chordFrac))
	spec := model.ControlSurfaceSpec{
		ID:           id,
		ParentID:     parentID,
		Type:         cType,
		Slot:         slot,
		EtaIn:        etaIn,
		EtaOut:       etaOut,
		HingeFracIn:  hinge,
		HingeFracOut: hinge,
		MinDeflRad:   minDeg * math.Pi / 180.0,
		MaxDeflRad:   maxDeg * math.Pi / 180.0,
		Symmetric:    symMode != "single",
		AntiSym:      symMode == "antisymmetric" || cType == "aileron",
	}
	cmd := &model.FuncCommand{
		CmdID: "control_surface_upsert:" + id,
		Desc:  "Upsert control surface " + id,
		Paths: []string{"geometry.controls[" + id + "]"},
		DoFn: func(dst *model.AircraftModel) error {
			for i := range dst.Geometry.Controls {
				if dst.Geometry.Controls[i].ID == id {
					dst.Geometry.Controls[i] = spec
					return nil
				}
			}
			dst.Geometry.Controls = append(dst.Geometry.Controls, spec)
			return nil
		},
	}
	next, _, err := lb.CommitCommand(ctx, cmd, "upsert control surface "+id)
	if err != nil {
		return nil, err
	}
	lb.recordRevisionModel(next)
	out := map[string]any{
		"revision_id":    next.Revision,
		"component_id":   id,
		"parent_wing_id": parentID,
		"type":           cType,
		"control_slot":   int(slot),
	}
	lb.AttachSpatialFeedback(out, next, id)
	return out, nil
}

func (lb *LiveBackend) handleStoreUpsert(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	id, _ := args["id"].(string)
	symStr, _ := args["symmetry"].(string)
	spec := model.StoreSpec{
		ID:           id,
		Name:         id,
		MountCAD:     vec3Arg(args, "station_cad_m"),
		Length:       floatArg(args, "length_m", 2.5),
		Diameter:     floatArg(args, "diameter_m", 0.35),
		MassKg:       floatArg(args, "mass_kg", 150.0),
		Jettisonable: boolArg(args, "jettisonable", true),
		Symmetric:    symStr != "none",
	}
	cmd := &model.FuncCommand{
		CmdID: "store_upsert:" + id,
		Desc:  "Upsert store " + id,
		Paths: []string{"geometry.stores[" + id + "]"},
		DoFn: func(dst *model.AircraftModel) error {
			for i := range dst.Geometry.Stores {
				if dst.Geometry.Stores[i].ID == id {
					dst.Geometry.Stores[i] = spec
					return nil
				}
			}
			dst.Geometry.Stores = append(dst.Geometry.Stores, spec)
			return nil
		},
	}
	next, _, err := lb.CommitCommand(ctx, cmd, "upsert store "+id)
	if err != nil {
		return nil, err
	}
	lb.recordRevisionModel(next)
	return map[string]any{
		"revision_id":  next.Revision,
		"component_id": id,
		"mass_kg":      spec.MassKg,
		"symmetric":    spec.Symmetric,
	}, nil
}

func (lb *LiveBackend) handleComponentRemove(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	id, _ := args["id"].(string)
	cascade := boolArg(args, "cascade", false)
	rationale, _ := args["rationale"].(string)
	var removed []string

	cmd := &model.FuncCommand{
		CmdID: "remove:" + id,
		Desc:  "Remove component " + id,
		Paths: []string{"geometry." + id},
		DoFn: func(dst *model.AircraftModel) error {
			found := false
			for i, w := range dst.Geometry.Wings {
				if w.ID == id {
					dst.Geometry.Wings = append(dst.Geometry.Wings[:i], dst.Geometry.Wings[i+1:]...)
					removed = append(removed, id)
					found = true
					break
				}
			}
			if !found {
				for i, f := range dst.Geometry.Fuselages {
					if f.ID == id {
						dst.Geometry.Fuselages = append(dst.Geometry.Fuselages[:i], dst.Geometry.Fuselages[i+1:]...)
						removed = append(removed, id)
						found = true
						break
					}
				}
			}
			if !found {
				for i, c := range dst.Geometry.Controls {
					if c.ID == id {
						dst.Geometry.Controls = append(dst.Geometry.Controls[:i], dst.Geometry.Controls[i+1:]...)
						removed = append(removed, id)
						found = true
						break
					}
				}
			}
			if !found {
				for i, s := range dst.Geometry.Stores {
					if s.ID == id {
						dst.Geometry.Stores = append(dst.Geometry.Stores[:i], dst.Geometry.Stores[i+1:]...)
						removed = append(removed, id)
						found = true
						break
					}
				}
			}
			if !found {
				for i, p := range dst.Propulsion {
					if p.ID == id {
						dst.Propulsion = append(dst.Propulsion[:i], dst.Propulsion[i+1:]...)
						removed = append(removed, id)
						found = true
						break
					}
				}
			}
			if !found {
				return &mcp.DomainError{Code: mcp.ErrComponentNotFound, Message: fmt.Sprintf("component %q not found", id)}
			}
			if cascade {
				kept := dst.Geometry.Controls[:0]
				for _, c := range dst.Geometry.Controls {
					if c.ParentID == id {
						removed = append(removed, c.ID)
						continue
					}
					kept = append(kept, c)
				}
				dst.Geometry.Controls = kept
			}
			return nil
		},
	}
	next, _, err := lb.CommitCommand(ctx, cmd, rationale)
	if err != nil {
		return nil, err
	}
	lb.recordRevisionModel(next)
	return map[string]any{
		"revision_id": next.Revision,
		"removed_ids": removed,
	}, nil
}

func subdivideWingSections(w model.WingSpec, minStations int) model.WingSpec {
	if len(w.Sections) < 2 || len(w.Sections) >= minStations {
		return w
	}
	out := w
	out.Sections = make([]model.WingSection, 0, minStations)
	nSeg := len(w.Sections) - 1
	subPerSeg := (minStations-1)/nSeg + 1
	for i := 0; i < nSeg; i++ {
		a, b := w.Sections[i], w.Sections[i+1]
		for k := 0; k < subPerSeg; k++ {
			t := float64(k) / float64(subPerSeg)
			out.Sections = append(out.Sections, model.WingSection{
				SpanY:    a.SpanY + t*(b.SpanY-a.SpanY),
				Chord:    a.Chord + t*(b.Chord-a.Chord),
				SweepRad: a.SweepRad + t*(b.SweepRad-a.SweepRad),
				Dihedral: a.Dihedral + t*(b.Dihedral-a.Dihedral),
				TwistRad: a.TwistRad + t*(b.TwistRad-a.TwistRad),
				Airfoil:  a.Airfoil,
			})
		}
	}
	out.Sections = append(out.Sections, w.Sections[len(w.Sections)-1])
	return out
}

// handleAeroPanel runs Level-3 3D thick-body Morino source-doublet panel solver (pkg/aero/l3.Solve)
// on a watertight pkg/geom/mesh.BuildWingMesh surface.
func (lb *LiveBackend) handleAeroPanel(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	mach := floatArg(args, "mach", 0.25)
	alphaDeg := floatArg(args, "alpha_deg", 4.0)
	betaDeg := floatArg(args, "beta_deg", 0.0)
	solverStr, _ := args["solver"].(string)
	gmresTol := floatArg(args, "gmres_tol", 1e-6)
	resStr, _ := args["mesh_resolution"].(string)

	nAirfoil := 21
	minSpan := 5
	switch resStr {
	case "coarse":
		nAirfoil = 15
		minSpan = 4
	case "fine":
		nAirfoil = 31
		minSpan = 7
	}

	var pm *mesh.PanelMesh
	for i, w := range m.Geometry.Wings {
		ew, err := component.EvaluateWing(subdivideWingSections(w, minSpan), nAirfoil)
		if err != nil {
			continue
		}
		pm = mesh.BuildWingMesh(ew, uint32(i+1), uint32(i+1))
		if pm != nil && len(pm.Faces) > 0 {
			break
		}
	}
	if pm == nil || len(pm.Faces) == 0 {
		pm = mesh.BuildSphereMesh(1.0, 10, 14)
	}

	st := (atmo.ISA1976{}).Sample(0)
	sol, err := l3.Solve(ctx, pm, l3.Config{
		Mach:     math.Min(0.84, mach),
		Alpha:    alphaDeg * math.Pi / 180.0,
		Beta:     betaDeg * math.Pi / 180.0,
		Re:       3e6,
		Atmo:     st,
		Ref:      aero.RefGeometry{SRef: math.Max(1.0, m.Ref.SRef), BRef: math.Max(2.0, m.Ref.BRef), CRef: math.Max(0.5, m.Ref.CRef), MRCCAD: m.Ref.MRCCAD},
		UseGMRES: solverStr == "gmres",
		GMRESTol: gmresTol,
	})
	if err != nil {
		return nil, err
	}

	cpMin, cpMax := math.Inf(1), math.Inf(-1)
	for _, cp := range sol.Cp {
		if cp < cpMin {
			cpMin = cp
		}
		if cp > cpMax {
			cpMax = cp
		}
	}
	if math.IsInf(cpMin, 1) {
		cpMin, cpMax = 0, 0
	}

	lb.mu.RLock()
	var hw *hardware.HardwareLayout
	if lb.activeHardware != nil {
		hw = lb.activeHardware.Clone()
	}
	lb.mu.RUnlock()
	rt := computeRichTelemetry(m, hw)

	return map[string]any{
		"revision_id": m.Revision,
		"mach":        mach,
		"alpha_deg":   alphaDeg,
		"beta_deg":    betaDeg,
		"face_count":  len(pm.Faces),
		"watertight":  pm.IsWatertight(),
		"cp_min":      cpMin,
		"cp_max":      cpMax,
		"coeffs": map[string]any{
			"CL":  sol.CL,
			"CDp": sol.CDp,
			"CY":  sol.CY,
			"Cl":  sol.Cl,
			"Cm":  sol.Cm,
			"Cn":  sol.Cn,
		},
		"diagnostics":              sol.Diag,
		"aero_stability_breakdown": rt.AeroStabilityBreakdown,
		"feasibility_summary":      rt.FeasibilitySummary,
	}, nil
}

// handleAeroCFDSubmit generates a real SU2 (.cfg) or OpenFOAM (system/controlDict)
// CFD case directory on disk with exported watertight STL mesh and SHA-256 manifest.
func (lb *LiveBackend) handleAeroCFDSubmit(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	backendStr, _ := args["backend"].(string)
	if backendStr == "" {
		backendStr = "su2"
	}
	turbStr, _ := args["turbulence_model"].(string)
	if turbStr == "" {
		turbStr = "sa"
	}
	mach := floatArg(args, "mach", 0.78)
	alphaDeg := floatArg(args, "alpha_deg", 2.5)
	betaDeg := floatArg(args, "beta_deg", 0.0)
	altM := floatArg(args, "altitude_m", 10000.0)
	maxIter := intArg(args, "max_iterations", 500)
	resTol := floatArg(args, "residual_target", 1e-6)

	revShort := string(m.Revision)
	if len(revShort) > 12 {
		revShort = revShort[:12]
	}
	if revShort == "" {
		revShort = "head"
	}
	runID := fmt.Sprintf("cfd_%s_%s_m%.2f_a%.1f", backendStr, revShort, mach, alphaDeg)

	baseDir := lb.ProjectPath()
	if baseDir == "" {
		baseDir = filepath.Join(os.TempDir(), "aperture-cfd")
	} else {
		baseDir = filepath.Join(baseDir, "cfd_cases")
	}
	caseDir := filepath.Join(baseDir, runID)
	if err := os.MkdirAll(caseDir, 0o755); err != nil {
		return nil, err
	}

	// Build watertight aircraft surface mesh and export binary STL into case directory.
	var meshes []*mesh.PanelMesh
	for i, w := range m.Geometry.Wings {
		if ew, err := component.EvaluateWing(w, 25); err == nil {
			if pm := mesh.BuildWingMesh(ew, uint32(i+1), uint32(i+1)); pm != nil {
				meshes = append(meshes, pm)
			}
		}
	}
	for i, f := range m.Geometry.Fuselages {
		if ef, err := component.EvaluateFuselage(f, 20); err == nil {
			if pm := buildFuselagePanelMesh(ef, uint32(100+i+1), uint32(100+i+1)); pm != nil {
				meshes = append(meshes, pm)
			}
		}
	}
	combined := mergePanelMeshes(meshes...)
	if len(combined.Faces) == 0 {
		combined = mesh.BuildSphereMesh(1.0, 12, 16)
	}
	var stlBuf bytes.Buffer
	if err := geomio.WriteSTLBinary(&stlBuf, combined, m.Meta.Name); err != nil {
		return nil, err
	}
	meshPath := filepath.Join(caseDir, "aircraft.stl")
	if err := os.WriteFile(meshPath, stlBuf.Bytes(), 0o644); err != nil {
		return nil, err
	}

	st := (atmo.ISA1976{}).Sample(altM)
	tas := atmo.TASFromMach(mach, st)
	cRef := math.Max(0.5, m.Ref.CRef)
	re := 3e6
	if st.Mu > 0 {
		re = st.Rho * tas * cRef / st.Mu
	}

	spec := cfd.CFDCaseSpec{
		RunID:       runID,
		Backend:     cfd.SolverBackend(backendStr),
		Turbulence:  strings.ToUpper(turbStr),
		Mach:        mach,
		AlphaRad:    alphaDeg * math.Pi / 180.0,
		BetaRad:     betaDeg * math.Pi / 180.0,
		Re:          re,
		Atmo:        st,
		Ref:         aero.RefGeometry{SRef: math.Max(1.0, m.Ref.SRef), BRef: math.Max(2.0, m.Ref.BRef), CRef: cRef, MRCCAD: m.Ref.MRCCAD},
		MaxIter:     maxIter,
		ResidualTol: resTol,
		WorkDir:     caseDir,
	}

	var cfgPath string
	var err error
	if backendStr == "openfoam" {
		if _, err = cfd.ExportOpenFOAMCase(spec); err != nil {
			return nil, err
		}
		cfgPath = filepath.Join(caseDir, "system", "controlDict")
	} else {
		cfgPath, err = cfd.ExportSU2Case(spec)
		if err != nil {
			return nil, err
		}
	}

	cfgBytes, _ := os.ReadFile(cfgPath)
	cfgSum := sha256.Sum256(cfgBytes)
	meshSum := sha256.Sum256(stlBuf.Bytes())

	manifest := []map[string]any{
		{"path": cfgPath, "bytes": len(cfgBytes), "sha256": hex.EncodeToString(cfgSum[:])},
		{"path": meshPath, "bytes": stlBuf.Len(), "sha256": hex.EncodeToString(meshSum[:])},
	}
	manifestJSON, _ := model.CanonicalJSON(map[string]any{
		"run_id":           runID,
		"revision_id":      m.Revision,
		"backend":          backendStr,
		"turbulence_model": turbStr,
		"mach":             mach,
		"alpha_deg":        alphaDeg,
		"altitude_m":       altM,
		"reynolds":         re,
		"files":            manifest,
	})
	manifestPath := filepath.Join(caseDir, "manifest.json")
	if err := os.WriteFile(manifestPath, manifestJSON, 0o644); err != nil {
		return nil, err
	}

	return map[string]any{
		"revision_id":      m.Revision,
		"run_id":           runID,
		"backend":          backendStr,
		"turbulence_model": turbStr,
		"case_dir":         caseDir,
		"config_path":      cfgPath,
		"mesh_path":        meshPath,
		"manifest_path":    manifestPath,
		"mesh_faces":       len(combined.Faces),
		"mesh_watertight":  combined.IsWatertight(),
		"reynolds":         re,
		"status":           "case_exported",
		"manifest":         manifest,
	}, nil
}
