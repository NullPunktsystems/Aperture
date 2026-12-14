package scene

import (
	"image/color"
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/mechatronics"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/cadmesh"
	gjscene "github.com/NullPunktsystems/Gongjang-core/pkg/render/scene"
)

// HardwarePartsOptions controls optional diagnostic overlays and visibility
// filtering emitted by BuildHardwarePartsWithOptions.
type HardwarePartsOptions struct {
	IncludeExhaustPlumes bool
	SkipHardwareIDs      map[string]bool
	// Workers controls per-item parallel mesh generation (<=0 uses runtime.GOMAXPROCS(0), 1 runs sequentially).
	Workers int
}

// BuildHardwareMesh constructs a 3D MeshBuffer for a single HardwareItem centered at center.
func BuildHardwareMesh(item hardware.HardwareItem, center math3d.Vec3, compID uint32) *MeshBuffer {
	entry, _ := hardware.Lookup(item.CatalogID)
	return buildHardwareMeshWithEntry(item, entry, center, compID)
}

func hardwareItemToSpec(item hardware.HardwareItem, entry hardware.CatalogEntry) cadmesh.HardwareSpec {
	return cadmesh.HardwareSpec{
		ID:          item.ID,
		CatalogID:   item.CatalogID,
		Category:    string(item.Category),
		PositionCAD: item.PositionCAD,
		RotationDeg: item.RotationDeg,
		LengthM:     item.LengthM,
		WidthM:      item.WidthM,
		HeightM:     item.HeightM,
		Symmetric:   item.Symmetric,
		External:    item.Mount == hardware.MountExternal,
		NozzleStyle: cadmesh.NozzleStyle(entry.NozzleStyle),
		PropBlades:  entry.PropBlades,
		PropDiamM:   entry.PropDiamM,
	}
}

func buildHardwareMeshWithEntry(item hardware.HardwareItem, entry hardware.CatalogEntry, center math3d.Vec3, compID uint32) *MeshBuffer {
	L := math.Max(item.LengthM, 0.05)
	W := math.Max(item.WidthM, 0.05)
	H := math.Max(item.HeightM, 0.05)

	customPath := strings.TrimSpace(GetCustomHardwareMeshOverride(item.ID))
	if customPath == "" {
		customPath = strings.TrimSpace(entry.CustomMeshPath)
	}
	if customPath != "" {
		if imported, err := gjscene.LoadCustomHardwareMesh(customPath, math3d.Vec3{X: L, Y: W, Z: H}, center, compID); err == nil && imported != nil && imported.TriangleCount() > 0 {
			return imported
		}
	}

	if item.Category == hardware.CategoryEngine {
		single := item
		single.PositionCAD = center
		single.Symmetric = false
		return BuildEngineMesh(single, entry, compID)
	}

	return cadmesh.BuildHardwareMesh(hardwareItemToSpec(item, entry), center, compID)
}

// BuildHardwareParts builds renderable MovingPartMesh slices for every item in layout.
func BuildHardwareParts(layout *hardware.HardwareLayout, clashIDs map[string]bool) []MovingPartMesh {
	return BuildHardwarePartsWithOptions(layout, clashIDs, HardwarePartsOptions{})
}

type hardwareItemJob struct {
	item       hardware.HardwareItem
	baseCompID uint32
}

func buildHardwareItemParts(
	it hardware.HardwareItem,
	baseCompID uint32,
	clashIDs map[string]bool,
	opts HardwarePartsOptions,
) []MovingPartMesh {
	centers := it.InstanceCenters()
	isClash := clashIDs != nil && clashIDs[it.ID]
	role := hardware.RoleForItem(it, isClash)
	entry, _ := hardware.Lookup(it.CatalogID)

	customPath := strings.TrimSpace(GetCustomHardwareMeshOverride(it.ID))
	if customPath == "" {
		customPath = strings.TrimSpace(entry.CustomMeshPath)
	}
	rots := it.InstanceRotations()
	compID := baseCompID
	var out []MovingPartMesh

	if it.Category == hardware.CategoryEngine && customPath == "" {
		for idx, c := range centers {
			rot := rots[idx]
			single := it
			single.PositionCAD = c
			single.RotationDeg = rot
			single.Symmetric = false
			engParts := BuildEngineParts(single, entry, compID)
			for i := range engParts {
				if isClash {
					engParts[i].Role = role
					engParts[i].Color = color.RGBA{}
				}
			}
			out = append(out, engParts...)
			if isJetHardwareEngine(it, entry) && (isClash || opts.IncludeExhaustPlumes) {
				if plumePart, ok := buildExhaustPlumePart(single, c, compID, isClash); ok {
					out = append(out, plumePart)
				}
			}
			compID++
		}
		ensureSmoothNormals(out)
		return out
	}

	if customPath == "" {
		if spec, ok := mechatronics.LookupOpenPart(it.CatalogID); ok {
			opRole := role
			var opCol color.RGBA
			if !isClash {
				opRole = OpenPartRole(spec)
				opCol = OpenPartColor(spec)
			}
			for idx, c := range centers {
				single := it
				single.PositionCAD = c
				single.RotationDeg = rots[idx]
				single.Symmetric = false
				mb := buildHardwareMeshWithEntry(single, entry, c, compID)
				if mb != nil && mb.TriangleCount() > 0 {
					out = append(out, MovingPartMesh{
						Mesh:     mb,
						Role:     opRole,
						Color:    opCol,
						External: it.Mount == hardware.MountExternal,
					})
				}
				compID++
			}
			ensureSmoothNormals(out)
			return out
		}
		if assetName := ResolveEmbeddedAssetForHardware(it.CatalogID, string(it.Category), string(entry.NozzleStyle)); assetName != "" {
			L := math.Max(it.LengthM, 0.05)
			W := math.Max(it.WidthM, 0.05)
			H := math.Max(it.HeightM, 0.05)
			external := it.Mount == hardware.MountExternal
			allLoaded := true
			var itemParts []MovingPartMesh
			for idx, c := range centers {
				embParts, err := LoadEmbeddedAssetParts(assetName, math3d.Vec3{X: L, Y: W, Z: H}, c, rots[idx], baseCompID+uint32(idx), external)
				if err != nil || len(embParts) == 0 {
					allLoaded = false
					break
				}
				for i := range embParts {
					if isClash {
						embParts[i].Role = role
						embParts[i].Color = color.RGBA{}
					} else if assetName == "exhaust_nozzle_cd" && embParts[i].Role == "hw_engine_nozzle" {
						embParts[i].Role = "hw_exhaust_shroud"
					}
				}
				itemParts = append(itemParts, embParts...)
			}
			if allLoaded && len(itemParts) > 0 {
				ensureSmoothNormals(itemParts)
				return itemParts
			}
		}
	}

	catID := strings.ToLower(strings.TrimSpace(it.CatalogID))
	if !isClash {
		switch {
		case strings.Contains(catID, "exhaust_tailpipe_shroud") || strings.Contains(catID, "tailpipe"):
			role = "hw_exhaust_shroud"
		case strings.Contains(catID, "intake_duct") || strings.Contains(catID, "s_duct_dsi"):
			role = "hw_inlet_duct"
		case strings.Contains(catID, "fuel_pipe_manifold") || strings.Contains(catID, "fuel_manifold"):
			role = "hw_fuel_pipe"
		}
	}

	for idx, c := range centers {
		single := it
		single.PositionCAD = c
		single.RotationDeg = rots[idx]
		single.Symmetric = false
		mb := buildHardwareMeshWithEntry(single, entry, c, compID)
		if mb == nil || mb.TriangleCount() == 0 {
			continue
		}
		out = append(out, MovingPartMesh{
			Mesh:     mb,
			Role:     role,
			External: it.Mount == hardware.MountExternal,
		})
		compID++
	}
	ensureSmoothNormals(out)
	return out
}

func ensureSmoothNormals(parts []MovingPartMesh) {
	for i := range parts {
		if parts[i].Mesh != nil && len(parts[i].Mesh.SmoothNormals) != len(parts[i].Mesh.Indices) {
			gjscene.RecalcSmoothNormals(parts[i].Mesh, 0)
		}
	}
}

// BuildHardwarePartsWithOptions builds renderable MovingPartMesh slices for
// every item in layout with configurable diagnostic overlay options.
// Per-item mesh generation and smooth-normal computation run in parallel into
// index-addressed slots and merge in canonical layout order for bit-for-bit determinism.
func BuildHardwarePartsWithOptions(
	layout *hardware.HardwareLayout,
	clashIDs map[string]bool,
	opts HardwarePartsOptions,
) []MovingPartMesh {
	if layout == nil || len(layout.Items) == 0 {
		return nil
	}

	jobs := make([]hardwareItemJob, 0, len(layout.Items))
	compID := uint32(1000)
	for _, it := range layout.Items {
		itemCount := uint32(len(it.InstanceCenters()))
		if itemCount == 0 {
			itemCount = 1
		}
		if opts.SkipHardwareIDs != nil && opts.SkipHardwareIDs[it.ID] {
			compID += itemCount
			continue
		}
		jobs = append(jobs, hardwareItemJob{
			item:       it,
			baseCompID: compID,
		})
		compID += itemCount
	}

	slotParts := make([][]MovingPartMesh, len(jobs))
	runIndexedParallel(len(jobs), opts.Workers, func(i int) {
		slotParts[i] = buildHardwareItemParts(jobs[i].item, jobs[i].baseCompID, clashIDs, opts)
	})

	total := 0
	for _, sp := range slotParts {
		total += len(sp)
	}
	parts := make([]MovingPartMesh, 0, total)
	for _, sp := range slotParts {
		parts = append(parts, sp...)
	}

	plumbingStart := len(parts)
	parts = appendAutoPlumbingParts(parts, layout, &compID)
	if len(parts) > plumbingStart {
		plumbing := parts[plumbingStart:]
		runIndexedParallel(len(plumbing), opts.Workers, func(i int) {
			if plumbing[i].Mesh != nil && len(plumbing[i].Mesh.SmoothNormals) != len(plumbing[i].Mesh.Indices) {
				gjscene.RecalcSmoothNormals(plumbing[i].Mesh, 0)
			}
		})
	}
	return parts
}

func isJetHardwareEngine(it hardware.HardwareItem, entry hardware.CatalogEntry) bool {
	if it.Category != hardware.CategoryEngine {
		return false
	}
	switch entry.NozzleStyle {
	case hardware.NozzleTurboprop, hardware.NozzlePistonProp:
		return false
	}
	id := strings.ToLower(it.CatalogID + " " + it.Name)
	return !strings.Contains(id, "electric") && !strings.Contains(id, "prop") && !strings.Contains(id, "piston")
}

func buildExhaustPlumePart(it hardware.HardwareItem, center math3d.Vec3, compID uint32, isClash bool) (MovingPartMesh, bool) {
	L := math.Max(it.LengthM, 0.5)
	r0 := math.Max(0.25*math.Min(it.WidthM, it.HeightM), 0.12)
	x0 := center.X + 0.5*L
	xMid := x0 + 1.4
	x1 := x0 + 3.5
	mb := &MeshBuffer{BBox: math3d.EmptyBBox3()}
	pid := uint32(1)
	p0 := math3d.Vec3{X: x0, Y: center.Y, Z: center.Z}
	pMid := math3d.Vec3{X: xMid, Y: center.Y, Z: center.Z}
	p1 := math3d.Vec3{X: x1, Y: center.Y, Z: center.Z}
	cadmesh.AppendCurvedAirTunnel(mb, p0, pMid, r0, r0, r0*0.85, compID, &pid)
	cadmesh.AppendCurvedAirTunnel(mb, pMid, p1, r0*0.85, r0*0.85, r0*0.35, compID, &pid)
	mb.ComputeBBox()
	return MovingPartMesh{Mesh: mb, Role: "hw_exhaust_plume", External: false, Deflected: isClash}, mb.TriangleCount() > 0
}

func appendAutoPlumbingParts(parts []MovingPartMesh, layout *hardware.HardwareLayout, compID *uint32) []MovingPartMesh {
	var engines, tanks, intakes []hardware.HardwareItem
	for _, it := range layout.Items {
		switch it.Category {
		case hardware.CategoryEngine:
			engines = append(engines, it)
		case hardware.CategoryFuel:
			tanks = append(tanks, it)
		case hardware.CategoryInletNozzle:
			intakes = append(intakes, it)
		}
	}
	if len(engines) == 0 {
		return parts
	}
	for _, t := range tanks {
		for _, tc := range t.InstanceCenters() {
			bestE := engines[0].PositionCAD
			bestD := math.Inf(1)
			for _, e := range engines {
				for _, ec := range e.InstanceCenters() {
					if d := tc.Dist(ec); d < bestD {
						bestD, bestE = d, ec
					}
				}
			}
			mid := math3d.Vec3{X: 0.5 * (tc.X + bestE.X), Y: 0.5 * (tc.Y + bestE.Y), Z: math.Min(tc.Z, bestE.Z) - 0.08}
			mb := &MeshBuffer{BBox: math3d.EmptyBBox3()}
			pid := uint32(1)
			cadmesh.AppendPipePolyline(mb, []math3d.Vec3{tc, mid, bestE}, 0.022, *compID, &pid)
			mb.ComputeBBox()
			if mb.TriangleCount() > 0 {
				parts = append(parts, MovingPartMesh{Mesh: mb, Role: "hw_fuel_pipe"})
				*compID++
			}
		}
	}
	for _, in := range intakes {
		for _, ic := range in.InstanceCenters() {
			bestE := engines[0].PositionCAD
			bestD := math.Inf(1)
			for _, e := range engines {
				for _, ec := range e.InstanceCenters() {
					if d := ic.Dist(ec); d < bestD {
						bestD, bestE = d, ec
					}
				}
			}
			mb := &MeshBuffer{BBox: math3d.EmptyBBox3()}
			pid := uint32(1)
			r := math.Max(0.25*math.Min(in.WidthM, in.HeightM), 0.12)
			cadmesh.AppendCurvedAirTunnel(mb, ic, bestE, r, r, r, *compID, &pid)
			mb.ComputeBBox()
			if mb.TriangleCount() > 0 {
				parts = append(parts, MovingPartMesh{Mesh: mb, Role: "hw_inlet_duct"})
				*compID++
			}
		}
	}
	return parts
}
