package scene

import (
	"image/color"
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/mechatronics"
)

// BuildHardwareMesh constructs a millimeter-accurate, outward-CCW-wound multi-part
// 3D MeshBuffer for a single hardware item centered at center (CAD meters: +X aft,
// +Y right, +Z up).
func BuildHardwareMesh(item hardware.HardwareItem, center math3d.Vec3, compID uint32) *MeshBuffer {
	entry, _ := hardware.Lookup(item.CatalogID)
	return buildHardwareMeshWithEntry(item, entry, center, compID)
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
		if customMB, err := LoadCustomHardwareMesh(customPath, math3d.Vec3{X: L, Y: W, Z: H}, center, compID); err == nil && customMB != nil && customMB.TriangleCount() > 0 {
			rotateMeshBufferAbout(customMB, center, item.RotationDeg)
			return customMB
		}
	}

	if spec, ok := mechatronics.LookupOpenPart(item.CatalogID); ok {
		opL := item.LengthM
		if opL <= 0 {
			opL = spec.LengthM
		}
		opW := item.WidthM
		if opW <= 0 {
			opW = spec.WidthM
		}
		opH := item.HeightM
		if opH <= 0 {
			opH = spec.HeightM
		}
		openMB := BuildOpenPartMesh(spec, center, opL, opW, opH, compID)
		rotateMeshBufferAbout(openMB, center, item.RotationDeg)
		return openMB
	}

	if item.Category != hardware.CategoryEngine {
		if assetName := ResolveEmbeddedAssetForHardware(item.CatalogID, string(item.Category), string(entry.NozzleStyle)); assetName != "" {
			if embMB, err := LoadEmbeddedAssetMesh(assetName, math3d.Vec3{X: L, Y: W, Z: H}, center, item.RotationDeg, compID); err == nil && embMB != nil && embMB.TriangleCount() > 0 {
				return embMB
			}
		}
	}

	mb := &MeshBuffer{BBox: math3d.EmptyBBox3()}
	panelID := uint32(1)

	catID := strings.ToLower(strings.TrimSpace(item.CatalogID))
	switch {
	case strings.Contains(catID, "intake_duct_cheek"):
		appendCheekIntakeDuct(mb, center, L, W, H, compID, &panelID)
	case strings.Contains(catID, "intake_duct_pitot") || strings.Contains(catID, "pitot_inlet"):
		appendPitotIntakeDuct(mb, center, L, W, H, compID, &panelID)
	case strings.Contains(catID, "s_duct_dsi_inlet") || strings.Contains(catID, "dsi_s_duct") || strings.Contains(catID, "caret_inlet"):
		appendSDuctDSIInlet(mb, center, L, W, H, compID, &panelID)
	case strings.Contains(catID, "exhaust_tailpipe_shroud") || strings.Contains(catID, "tailpipe"):
		appendExhaustTailpipeShroud(mb, center, L, W, H, compID, &panelID)
	case strings.Contains(catID, "fuel_pipe_manifold") || strings.Contains(catID, "fuel_manifold"):
		appendFuelPipeManifold(mb, center, L, W, H, compID, &panelID)
	case isStealthCruiseID(catID):
		appendStealthCruiseMissile(mb, center, L, W, H, compID, &panelID)
	case isAAMOrTacticalMissileID(catID):
		hasRamjet := strings.Contains(catID, "meteor")
		hasPylon := strings.Contains(catID, "pylon")
		appendTacticalMissile(mb, center, L, W, H, hasRamjet, hasPylon, compID, &panelID)
	case strings.Contains(catID, "gbu39") || strings.Contains(catID, "sdb"):
		appendSDBBomb(mb, center, L, W, H, compID, &panelID)
	case strings.Contains(catID, "bru61") || strings.Contains(catID, "rack"):
		appendBRU61Rack(mb, center, L, W, H, compID, &panelID)
	case strings.Contains(catID, "jdam") || strings.Contains(catID, "gbu31") || strings.Contains(catID, "gbu32") || strings.Contains(catID, "gbu38"):
		appendJDAMBomb(mb, center, L, W, H, compID, &panelID)
	case strings.Contains(catID, "drop_tank") || strings.Contains(catID, "370gal") || strings.Contains(catID, "600gal"):
		appendDropTank(mb, center, L, W, H, compID, &panelID)
	case strings.Contains(catID, "wing_pylon_launcher") || strings.Contains(catID, "pylon"):
		appendUnderwingPylonRail(mb, center, L, W, H, compID, &panelID)
	case strings.Contains(catID, "lau128") || strings.Contains(catID, "lau129") || strings.Contains(catID, "rail"):
		appendLaunchRail(mb, center, L, W, H, compID, &panelID)
	case isTargetingPodID(catID):
		appendTargetingPod(mb, center, L, W, H, compID, &panelID)
	case isEjectionSeatID(catID) || item.Category == hardware.CategoryCockpit:
		appendEjectionSeat(mb, center, L, W, H, compID, &panelID)
	case isAESARadarID(catID):
		appendAESARadar(mb, center, L, W, H, compID, &panelID)
	case item.Category == hardware.CategoryGear || strings.Contains(catID, "gear"):
		twinWheel := strings.Contains(catID, "nose")
		appendLandingGear(mb, center, L, W, H, twinWheel, compID, &panelID)
	case item.Category == hardware.CategoryEngine:
		single := item
		single.PositionCAD = center
		single.Symmetric = false
		if engMB := BuildEngineMesh(single, entry, compID); engMB != nil && engMB.TriangleCount() > 0 {
			return engMB
		}
		appendTurbofanFallback(mb, center, L, W, H, compID, &panelID)
	case item.Category == hardware.CategoryInletNozzle:
		appendInletOrNozzle(mb, center, L, W, H, strings.Contains(catID, "nozzle"), strings.Contains(catID, "2d"), compID, &panelID)
	case item.Category == hardware.CategoryWeapons:
		appendWeaponsBay(mb, center, L, W, H, compID, &panelID)
	default:
		appendChamferedModule(mb, center, L, W, H, compID, &panelID)
	}

	mb.ComputeBBox()
	mb.ComputeSmoothNormals(defaultSmoothCreaseAngleDeg)
	rotateMeshBufferAbout(mb, center, item.RotationDeg)
	return mb
}

// HardwarePartsOptions controls optional diagnostic overlays emitted by
// BuildHardwarePartsWithOptions.
type HardwarePartsOptions struct {
	// IncludeExhaustPlumes includes the 3.5 m translucent thermal clearance cone
	// even for cold, non-clashing jet engines (used for X-Ray thermal clearance
	// checks or active throttle visualization).
	IncludeExhaustPlumes bool
}

// BuildHardwareParts builds renderable MovingPartMesh slices for every item in
// layout (accounting for symmetric twins and clash highlighting). Cold,
// non-clashing engines omit the translucent thermal exhaust plume cone so CAD
// viewports show the unobstructed 3D exhaust nozzle.
func BuildHardwareParts(layout *hardware.HardwareLayout, clashIDs map[string]bool) []MovingPartMesh {
	return BuildHardwarePartsWithOptions(layout, clashIDs, HardwarePartsOptions{})
}

// BuildHardwarePartsWithOptions builds renderable MovingPartMesh slices for
// every item in layout with configurable diagnostic overlay options.
func BuildHardwarePartsWithOptions(
	layout *hardware.HardwareLayout,
	clashIDs map[string]bool,
	opts HardwarePartsOptions,
) []MovingPartMesh {
	if layout == nil || len(layout.Items) == 0 {
		return nil
	}
	parts := make([]MovingPartMesh, 0, len(layout.Items)*2)
	compID := uint32(1000)

	for _, it := range layout.Items {
		isClash := clashIDs != nil && clashIDs[it.ID]
		role := hardware.RoleForItem(it, isClash)
		entry, _ := hardware.Lookup(it.CatalogID)

		customPath := strings.TrimSpace(GetCustomHardwareMeshOverride(it.ID))
		if customPath == "" {
			customPath = strings.TrimSpace(entry.CustomMeshPath)
		}
		centers := it.InstanceCenters()
		rots := it.InstanceRotations()

		if it.Category == hardware.CategoryEngine && customPath == "" {
			isJet := isJetHardwareEngine(it, entry)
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
				parts = append(parts, engParts...)
				if isJet && (isClash || opts.IncludeExhaustPlumes) {
					if plumePart, ok := buildExhaustPlumePart(single, c, compID, isClash); ok {
						rotateMeshBufferAbout(plumePart.Mesh, c, rot)
						parts = append(parts, plumePart)
					}
				}
				compID++
			}
			continue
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
						parts = append(parts, MovingPartMesh{
							Mesh:     mb,
							Role:     opRole,
							Color:    opCol,
							External: it.Mount == hardware.MountExternal,
						})
					}
					compID++
				}
				continue
			}
			if assetName := ResolveEmbeddedAssetForHardware(it.CatalogID, string(it.Category), string(entry.NozzleStyle)); assetName != "" {
				L := math.Max(it.LengthM, 0.05)
				W := math.Max(it.WidthM, 0.05)
				H := math.Max(it.HeightM, 0.05)
				external := it.Mount == hardware.MountExternal
				allLoaded := true
				var itemParts []MovingPartMesh
				baseCompID := compID
				for idx, c := range centers {
					embParts, err := LoadEmbeddedAssetParts(
						assetName,
						math3d.Vec3{X: L, Y: W, Z: H},
						c,
						rots[idx],
						baseCompID+uint32(idx),
						external,
					)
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
					parts = append(parts, itemParts...)
					compID += uint32(len(centers))
					continue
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
			rot := rots[idx]
			single := it
			single.PositionCAD = c
			single.RotationDeg = rot
			single.Symmetric = false
			mb := buildHardwareMeshWithEntry(single, entry, c, compID)
			if mb == nil || mb.TriangleCount() == 0 {
				continue
			}
			parts = append(parts, MovingPartMesh{
				Mesh:     mb,
				Role:     role,
				External: it.Mount == hardware.MountExternal,
			})
			if it.Category == hardware.CategoryEngine && isJetHardwareEngine(it, entry) && (isClash || opts.IncludeExhaustPlumes) {
				if plumePart, ok := buildExhaustPlumePart(single, c, compID, isClash); ok {
					rotateMeshBufferAbout(plumePart.Mesh, c, rot)
					parts = append(parts, plumePart)
				}
			}
			compID++
		}
	}

	// Auto-generate 3D tubular fuel pipes connecting fuel tanks to non-electric engines,
	// and curved 3D air intake tunnels connecting intake items to nearest engine faces.
	parts = appendAutoPlumbingParts(parts, layout, &compID)
	for i := range parts {
		if parts[i].Mesh != nil && len(parts[i].Mesh.SmoothNormals) != len(parts[i].Mesh.Indices) {
			parts[i].Mesh.ComputeSmoothNormals(defaultSmoothCreaseAngleDeg)
		}
	}
	return parts
}

func isStealthCruiseID(id string) bool {
	return strings.Contains(id, "jassm") || strings.Contains(id, "lrasm") ||
		strings.Contains(id, "storm_shadow") || strings.Contains(id, "jsow")
}

func isAAMOrTacticalMissileID(id string) bool {
	return strings.Contains(id, "aim120") || strings.Contains(id, "amraam") ||
		strings.Contains(id, "aim9") || strings.Contains(id, "sidewinder") ||
		strings.Contains(id, "meteor") || strings.Contains(id, "iris_t") ||
		strings.Contains(id, "hellfire") || strings.Contains(id, "brimstone")
}

func isTargetingPodID(id string) bool {
	return strings.Contains(id, "sniper") || strings.Contains(id, "legion") ||
		strings.Contains(id, "eots") || strings.Contains(id, "irst") ||
		strings.Contains(id, "litening")
}

func isEjectionSeatID(id string) bool {
	return strings.Contains(id, "martin_baker") || strings.Contains(id, "us16e") ||
		strings.Contains(id, "aces_") || strings.Contains(id, "k36d")
}

func isAESARadarID(id string) bool {
	return strings.Contains(id, "apg77") || strings.Contains(id, "apg_77") ||
		strings.Contains(id, "apg81") || strings.Contains(id, "apg83") ||
		strings.Contains(id, "captor_e") || strings.Contains(id, "rbe2") ||
		strings.Contains(id, "aesa") || strings.Contains(id, "radar")
}

func hwEllipseRing(x, cy, cz, ry, rz float64, nSeg int) []math3d.Vec3 {
	ring := make([]math3d.Vec3, nSeg)
	for k := 0; k < nSeg; k++ {
		th := 2.0 * math.Pi * float64(k) / float64(nSeg)
		ring[k] = math3d.Vec3{X: x, Y: cy + ry*math.Cos(th), Z: cz + rz*math.Sin(th)}
	}
	return ring
}

func hwSuperEllipseRing(x, cy, cz, ry, rz, exp float64, nSeg int) []math3d.Vec3 {
	ring := make([]math3d.Vec3, nSeg)
	inv := 2.0 / exp
	for k := 0; k < nSeg; k++ {
		th := 2.0 * math.Pi * float64(k) / float64(nSeg)
		ring[k] = math3d.Vec3{
			X: x,
			Y: cy + ry*signPow(math.Cos(th), inv),
			Z: cz + rz*signPow(math.Sin(th), inv),
		}
	}
	return ring
}

func hwChinedRing(x, cy, cz, ry, rz float64) []math3d.Vec3 {
	// 8-point stealth faceted trapezoidal cross-section ordered CCW in (+Y, +Z) plane.
	return []math3d.Vec3{
		{X: x, Y: cy + ry, Z: cz - rz*0.15},
		{X: x, Y: cy + ry*0.72, Z: cz + rz*0.78},
		{X: x, Y: cy + ry*0.25, Z: cz + rz},
		{X: x, Y: cy - ry*0.25, Z: cz + rz},
		{X: x, Y: cy - ry*0.72, Z: cz + rz*0.78},
		{X: x, Y: cy - ry, Z: cz - rz*0.15},
		{X: x, Y: cy - ry*0.80, Z: cz - rz},
		{X: x, Y: cy + ry*0.80, Z: cz - rz},
	}
}

func appendLoftedRings(mb *MeshBuffer, rings [][]math3d.Vec3, compID uint32, panelID *uint32, capFront, capBack bool) {
	if len(rings) < 2 || len(rings[0]) < 3 {
		return
	}
	nSeg := len(rings[0])
	for i := 1; i < len(rings); i++ {
		prev, cur := rings[i-1], rings[i]
		for k := 0; k < nSeg; k++ {
			kn := (k + 1) % nSeg
			appendQuad(mb, prev[k], prev[kn], cur[kn], cur[k], compID, panelID)
		}
	}
	if capFront {
		r0 := rings[0]
		var c math3d.Vec3
		for _, p := range r0 {
			c = c.Add(p)
		}
		c = c.Scale(1.0 / float64(nSeg))
		pid := *panelID
		for k := 0; k < nSeg; k++ {
			kn := (k + 1) % nSeg
			// Front cap faces -X: (c, r0[kn], r0[k])
			appendTri(mb, c, r0[kn], r0[k], compID, pid)
		}
		*panelID++
	}
	if capBack {
		rN := rings[len(rings)-1]
		var c math3d.Vec3
		for _, p := range rN {
			c = c.Add(p)
		}
		c = c.Scale(1.0 / float64(nSeg))
		pid := *panelID
		for k := 0; k < nSeg; k++ {
			kn := (k + 1) % nSeg
			// Aft cap faces +X: (c, rN[k], rN[kn])
			appendTri(mb, c, rN[k], rN[kn], compID, pid)
		}
		*panelID++
	}
}

func appendHWBox(mb *MeshBuffer, center, size math3d.Vec3, compID uint32, panelID *uint32) {
	appendCanopyBox(mb, center, size, compID, panelID)
}

func appendOrientedCylinder(mb *MeshBuffer, p0, p1 math3d.Vec3, r0, r1 float64, nSeg int, compID uint32, panelID *uint32) {
	axis := p1.Sub(p0)
	length := axis.Norm()
	if length < 1e-6 {
		return
	}
	ax := axis.Scale(1.0 / length)
	ref := math3d.Vec3{X: 0, Y: 0, Z: 1}
	if math.Abs(ax.Z) > 0.9 {
		ref = math3d.Vec3{X: 1, Y: 0, Z: 0}
	}
	u := ref.Cross(ax).Normalized()
	v := ax.Cross(u).Normalized()

	ring0 := make([]math3d.Vec3, nSeg)
	ring1 := make([]math3d.Vec3, nSeg)
	for k := 0; k < nSeg; k++ {
		th := 2.0 * math.Pi * float64(k) / float64(nSeg)
		ct, st := math.Cos(th), math.Sin(th)
		dir := u.Scale(ct).Add(v.Scale(st))
		ring0[k] = p0.Add(dir.Scale(r0))
		ring1[k] = p1.Add(dir.Scale(r1))
	}
	appendLoftedRings(mb, [][]math3d.Vec3{ring0, ring1}, compID, panelID, true, true)
}

func appendOrientedStrut(mb *MeshBuffer, p0, p1 math3d.Vec3, halfW, halfT float64, compID uint32, panelID *uint32) {
	axis := p1.Sub(p0)
	length := axis.Norm()
	if length < 1e-6 {
		return
	}
	ax := axis.Scale(1.0 / length)
	ref := math3d.Vec3{X: 0, Y: 1, Z: 0}
	if math.Abs(ax.Y) > 0.9 {
		ref = math3d.Vec3{X: 0, Y: 0, Z: 1}
	}
	u := ref.Cross(ax).Normalized()
	v := ax.Cross(u).Normalized()

	mkRing := func(p math3d.Vec3) []math3d.Vec3 {
		return []math3d.Vec3{
			p.Add(u.Scale(halfW)).Add(v.Scale(halfT)),
			p.Add(u.Scale(-halfW)).Add(v.Scale(halfT)),
			p.Add(u.Scale(-halfW)).Add(v.Scale(-halfT)),
			p.Add(u.Scale(halfW)).Add(v.Scale(-halfT)),
		}
	}
	appendLoftedRings(mb, [][]math3d.Vec3{mkRing(p0), mkRing(p1)}, compID, panelID, true, true)
}

// appendAerodynamicFin appends a double-wedge / diamond-profiled fin or wing surface.
func appendAerodynamicFin(mb *MeshBuffer, rootLE, rootTE, tipLE, tipTE math3d.Vec3, halfThick float64, compID uint32, panelID *uint32) {
	chordRoot := rootTE.Sub(rootLE)
	spanVec := tipLE.Sub(rootLE)
	normal := chordRoot.Cross(spanVec).Normalized()
	if normal.Norm() < 1e-6 {
		return
	}
	rootMid := rootLE.Add(chordRoot.Scale(0.35))
	tipMid := tipLE.Add(tipTE.Sub(tipLE).Scale(0.35))
	tVec := normal.Scale(halfThick)

	rMidU, rMidL := rootMid.Add(tVec), rootMid.Sub(tVec)
	tMidU, tMidL := tipMid.Add(tVec), tipMid.Sub(tVec)

	// Upper surface (+normal)
	appendQuad(mb, rootLE, rMidU, tMidU, tipLE, compID, panelID)
	appendQuad(mb, rMidU, rootTE, tipTE, tMidU, compID, panelID)
	// Lower surface (-normal)
	appendQuad(mb, tipLE, tMidL, rMidL, rootLE, compID, panelID)
	appendQuad(mb, tMidL, tipTE, rootTE, rMidL, compID, panelID)
	// Tip cap
	pid := *panelID
	appendTri(mb, tipLE, tMidU, tMidL, compID, pid)
	appendTri(mb, tMidU, tipTE, tMidL, compID, pid)
	*panelID++
}

func appendGroovedTire(mb *MeshBuffer, center math3d.Vec3, outerR, innerR, width float64, nSeg int, compID uint32, panelID *uint32) {
	halfW := width * 0.5
	midR := 0.5 * (outerR + innerR)
	// 5 rings across tire width Y: left sidewall, left shoulder, tread center groove, right shoulder, right sidewall
	profile := []struct {
		dy, r float64
	}{
		{-halfW, innerR},
		{-halfW * 0.92, outerR * 0.94},
		{-halfW * 0.35, outerR},
		{0.0, outerR * 0.97}, // center tread groove
		{halfW * 0.35, outerR},
		{halfW * 0.92, outerR * 0.94},
		{halfW, innerR},
	}
	rings := make([][]math3d.Vec3, len(profile))
	for i, pr := range profile {
		ring := make([]math3d.Vec3, nSeg)
		for k := 0; k < nSeg; k++ {
			th := 2.0 * math.Pi * float64(k) / float64(nSeg)
			// Wheel rotates around Y axis (X-Z circle)
			ring[k] = math3d.Vec3{
				X: center.X + pr.r*math.Cos(th),
				Y: center.Y + pr.dy,
				Z: center.Z + pr.r*math.Sin(th),
			}
		}
		rings[i] = ring
	}
	appendLoftedRings(mb, rings, compID, panelID, true, true)
	// Hub cylinder
	appendOrientedCylinder(
		mb,
		math3d.Vec3{X: center.X, Y: center.Y - halfW*0.75, Z: center.Z},
		math3d.Vec3{X: center.X, Y: center.Y + halfW*0.75, Z: center.Z},
		midR*0.48,
		midR*0.48,
		10,
		compID,
		panelID,
	)
}

// Stealth cruise / standoff missiles (JASSM, LRASM, Storm Shadow, JSOW).
func appendStealthCruiseMissile(mb *MeshBuffer, c math3d.Vec3, L, W, H float64, compID uint32, panelID *uint32) {
	x0 := c.X - 0.5*L
	ry, rz := 0.5*W, 0.5*H
	stations := []struct {
		frac, sy, sz float64
	}{
		{0.00, 0.06, 0.06},
		{0.10, 0.62, 0.58},
		{0.22, 0.96, 0.94},
		{0.35, 1.00, 1.00},
		{0.78, 0.98, 0.95},
		{0.92, 0.68, 0.64},
		{1.00, 0.32, 0.30},
	}
	rings := make([][]math3d.Vec3, len(stations))
	for i, st := range stations {
		rings[i] = hwChinedRing(x0+st.frac*L, c.Y, c.Z, ry*st.sy, rz*st.sz)
	}
	appendLoftedRings(mb, rings, compID, panelID, true, true)

	// Swept folding main wings (stowed-compact or semi-deployed stealth planform)
	wingSpan := math.Max(W*1.85, L*0.28)
	for _, side := range [2]float64{-1, 1} {
		rootLE := math3d.Vec3{X: x0 + 0.36*L, Y: c.Y + side*ry*0.85, Z: c.Z - rz*0.45}
		rootTE := math3d.Vec3{X: x0 + 0.58*L, Y: c.Y + side*ry*0.85, Z: c.Z - rz*0.45}
		tipLE := math3d.Vec3{X: x0 + 0.56*L, Y: c.Y + side*(ry*0.85+wingSpan), Z: c.Z - rz*0.45}
		tipTE := math3d.Vec3{X: x0 + 0.68*L, Y: c.Y + side*(ry*0.85+wingSpan), Z: c.Z - rz*0.45}
		appendAerodynamicFin(mb, rootLE, rootTE, tipLE, tipTE, math.Max(0.012, H*0.04), compID, panelID)
	}
	// Vertical dorsal tail fin + horizontal tail stabilizers
	appendAerodynamicFin(
		mb,
		math3d.Vec3{X: x0 + 0.80*L, Y: c.Y, Z: c.Z + rz*0.80},
		math3d.Vec3{X: x0 + 0.96*L, Y: c.Y, Z: c.Z + rz*0.65},
		math3d.Vec3{X: x0 + 0.91*L, Y: c.Y, Z: c.Z + rz*0.80 + H*0.95},
		math3d.Vec3{X: x0 + 0.99*L, Y: c.Y, Z: c.Z + rz*0.80 + H*0.95},
		math.Max(0.008, W*0.03),
		compID,
		panelID,
	)
	for _, side := range [2]float64{-1, 1} {
		appendAerodynamicFin(
			mb,
			math3d.Vec3{X: x0 + 0.82*L, Y: c.Y + side*ry*0.65, Z: c.Z},
			math3d.Vec3{X: x0 + 0.96*L, Y: c.Y + side*ry*0.50, Z: c.Z},
			math3d.Vec3{X: x0 + 0.91*L, Y: c.Y + side*(ry*0.65+W*0.65), Z: c.Z - H*0.18},
			math3d.Vec3{X: x0 + 0.98*L, Y: c.Y + side*(ry*0.65+W*0.65), Z: c.Z - H*0.18},
			math.Max(0.007, H*0.03),
			compID,
			panelID,
		)
	}
}

// 2. AAMs & Tactical Missiles (AMRAAM, Sidewinder, Meteor, IRIS-T, Hellfire, Brimstone)
func appendTacticalMissile(mb *MeshBuffer, c math3d.Vec3, L, W, H float64, hasRamjet, hasPylon bool, compID uint32, panelID *uint32) {
	x0 := c.X - 0.5*L
	bodyR := math.Min(W, H) * 0.44
	bodyZ := c.Z
	if hasPylon {
		bodyR = math.Min(W, H) * 0.28
		bodyZ = c.Z - H*0.20
		// Dorsal pylon + launch rail above missile
		appendHWBox(mb, math3d.Vec3{X: c.X - 0.04*L, Y: c.Y, Z: c.Z + H*0.24}, math3d.Vec3{X: L * 0.72, Y: W * 0.26, Z: H * 0.32}, compID, panelID)
	}
	const nSeg = 14
	stations := []struct {
		frac, s float64
	}{
		{0.00, 0.04},
		{0.05, 0.46},
		{0.11, 0.82},
		{0.17, 1.00},
		{0.93, 1.00},
		{1.00, 0.78},
	}
	rings := make([][]math3d.Vec3, len(stations))
	for i, st := range stations {
		rings[i] = hwEllipseRing(x0+st.frac*L, c.Y, bodyZ, bodyR*st.s, bodyR*st.s, nSeg)
	}
	appendLoftedRings(mb, rings, compID, panelID, true, true)

	// Cruciform mid-body clipped-delta fins (at 45, 135, 225, 315 deg)
	finSpan := bodyR * 2.15
	finThick := math.Max(0.004, bodyR*0.07)
	for _, deg := range [4]float64{45, 135, 225, 315} {
		rad := deg * math.Pi / 180.0
		dy, dz := math.Cos(rad), math.Sin(rad)
		rootLE := math3d.Vec3{X: x0 + 0.44*L, Y: c.Y + dy*bodyR*0.92, Z: bodyZ + dz*bodyR*0.92}
		rootTE := math3d.Vec3{X: x0 + 0.56*L, Y: c.Y + dy*bodyR*0.92, Z: bodyZ + dz*bodyR*0.92}
		tipLE := math3d.Vec3{X: x0 + 0.50*L, Y: c.Y + dy*(bodyR+finSpan), Z: bodyZ + dz*(bodyR+finSpan)}
		tipTE := math3d.Vec3{X: x0 + 0.57*L, Y: c.Y + dy*(bodyR+finSpan), Z: bodyZ + dz*(bodyR+finSpan)}
		appendAerodynamicFin(mb, rootLE, rootTE, tipLE, tipTE, finThick, compID, panelID)

		// Cruciform tail control fins
		tRootLE := math3d.Vec3{X: x0 + 0.87*L, Y: c.Y + dy*bodyR*0.92, Z: bodyZ + dz*bodyR*0.92}
		tRootTE := math3d.Vec3{X: x0 + 0.97*L, Y: c.Y + dy*bodyR*0.92, Z: bodyZ + dz*bodyR*0.92}
		tTipLE := math3d.Vec3{X: x0 + 0.92*L, Y: c.Y + dy*(bodyR+finSpan*0.95), Z: bodyZ + dz*(bodyR+finSpan*0.95)}
		tTipTE := math3d.Vec3{X: x0 + 0.98*L, Y: c.Y + dy*(bodyR+finSpan*0.95), Z: bodyZ + dz*(bodyR+finSpan*0.95)}
		appendAerodynamicFin(mb, tRootLE, tRootTE, tTipLE, tTipTE, finThick, compID, panelID)
	}

	// Twin ventral chin ramjet intakes for MBDA Meteor
	if hasRamjet {
		for _, side := range [2]float64{-1, 1} {
			appendHWBox(
				mb,
				math3d.Vec3{X: x0 + 0.62*L, Y: c.Y + side*bodyR*0.72, Z: bodyZ - bodyR*0.78},
				math3d.Vec3{X: L * 0.44, Y: bodyR * 0.62, Z: bodyR * 0.54},
				compID,
				panelID,
			)
		}
	}
}

// 3a. GBU-39 Small Diameter Bomb (diamond-back folding wings)
func appendSDBBomb(mb *MeshBuffer, c math3d.Vec3, L, W, H float64, compID uint32, panelID *uint32) {
	x0 := c.X - 0.5*L
	r := math.Min(W, H) * 0.48
	stations := []struct{ frac, s float64 }{
		{0.00, 0.08}, {0.10, 0.72}, {0.22, 1.00}, {0.82, 1.00}, {0.95, 0.72}, {1.00, 0.45},
	}
	rings := make([][]math3d.Vec3, len(stations))
	for i, st := range stations {
		rings[i] = hwEllipseRing(x0+st.frac*L, c.Y, c.Z, r*st.s, r*st.s, 14)
	}
	appendLoftedRings(mb, rings, compID, panelID, true, true)
	// Dorsal diamond-back wing fairing + swept glide wings
	appendHWBox(mb, math3d.Vec3{X: x0 + 0.48*L, Y: c.Y, Z: c.Z + r*0.92}, math3d.Vec3{X: L * 0.56, Y: r * 0.9, Z: r * 0.45}, compID, panelID)
	for _, side := range [2]float64{-1, 1} {
		appendAerodynamicFin(
			mb,
			math3d.Vec3{X: x0 + 0.34*L, Y: c.Y + side*r*0.5, Z: c.Z + r*0.95},
			math3d.Vec3{X: x0 + 0.50*L, Y: c.Y + side*r*0.5, Z: c.Z + r*0.95},
			math3d.Vec3{X: x0 + 0.56*L, Y: c.Y + side*(r*0.5+L*0.36), Z: c.Z + r*0.95},
			math3d.Vec3{X: x0 + 0.65*L, Y: c.Y + side*(r*0.5+L*0.36), Z: c.Z + r*0.95},
			math.Max(0.005, r*0.08),
			compID,
			panelID,
		)
	}
	// 4 tail fins
	for _, deg := range [4]float64{45, 135, 225, 315} {
		rad := deg * math.Pi / 180.0
		dy, dz := math.Cos(rad), math.Sin(rad)
		appendAerodynamicFin(
			mb,
			math3d.Vec3{X: x0 + 0.84*L, Y: c.Y + dy*r*0.85, Z: c.Z + dz*r*0.85},
			math3d.Vec3{X: x0 + 0.98*L, Y: c.Y + dy*r*0.60, Z: c.Z + dz*r*0.60},
			math3d.Vec3{X: x0 + 0.91*L, Y: c.Y + dy*r*2.2, Z: c.Z + dz*r*2.2},
			math3d.Vec3{X: x0 + 0.99*L, Y: c.Y + dy*r*2.2, Z: c.Z + dz*r*2.2},
			math.Max(0.004, r*0.06),
			compID,
			panelID,
		)
	}
}

// 3b. BRU-61 4-place SDB pneumatic carriage rack
func appendBRU61Rack(mb *MeshBuffer, c math3d.Vec3, L, W, H float64, compID uint32, panelID *uint32) {
	// Main tapered aerodynamic spine
	appendHWBox(mb, math3d.Vec3{X: c.X, Y: c.Y, Z: c.Z + H*0.18}, math3d.Vec3{X: L * 0.92, Y: W * 0.42, Z: H * 0.42}, compID, panelID)
	// Forward & aft nose/tail fairings
	appendOrientedCylinder(mb, math3d.Vec3{X: c.X - 0.5*L, Y: c.Y, Z: c.Z + H*0.18}, math3d.Vec3{X: c.X - 0.44*L, Y: c.Y, Z: c.Z + H*0.18}, W*0.08, W*0.21, 10, compID, panelID)
	appendOrientedCylinder(mb, math3d.Vec3{X: c.X + 0.44*L, Y: c.Y, Z: c.Z + H*0.18}, math3d.Vec3{X: c.X + 0.5*L, Y: c.Y, Z: c.Z + H*0.18}, W*0.21, W*0.08, 10, compID, panelID)
	// 4 ejector carriage stations (2 forward left/right, 2 aft left/right)
	for _, xf := range [2]float64{-0.22, 0.22} {
		for _, side := range [2]float64{-1, 1} {
			appendHWBox(
				mb,
				math3d.Vec3{X: c.X + xf*L, Y: c.Y + side*W*0.30, Z: c.Z - H*0.18},
				math3d.Vec3{X: L * 0.36, Y: W * 0.26, Z: H * 0.32},
				compID,
				panelID,
			)
		}
	}
}

// 3c. JDAM Guided Bombs (GBU-31/32/38 with strakes + tail kit)
func appendJDAMBomb(mb *MeshBuffer, c math3d.Vec3, L, W, H float64, compID uint32, panelID *uint32) {
	x0 := c.X - 0.5*L
	r := math.Min(W, H) * 0.48
	stations := []struct{ frac, s float64 }{
		{0.00, 0.10}, {0.08, 0.58}, {0.20, 0.94}, {0.34, 1.00},
		{0.62, 0.96}, {0.74, 0.72}, {0.94, 0.64}, {1.00, 0.48},
	}
	rings := make([][]math3d.Vec3, len(stations))
	for i, st := range stations {
		rings[i] = hwEllipseRing(x0+st.frac*L, c.Y, c.Z, r*st.s, r*st.s, 16)
	}
	appendLoftedRings(mb, rings, compID, panelID, true, true)
	// 4 longitudinal JDAM strakes + 4 tail guidance fins
	for _, deg := range [4]float64{45, 135, 225, 315} {
		rad := deg * math.Pi / 180.0
		dy, dz := math.Cos(rad), math.Sin(rad)
		appendAerodynamicFin(
			mb,
			math3d.Vec3{X: x0 + 0.36*L, Y: c.Y + dy*r*0.92, Z: c.Z + dz*r*0.92},
			math3d.Vec3{X: x0 + 0.64*L, Y: c.Y + dy*r*0.86, Z: c.Z + dz*r*0.86},
			math3d.Vec3{X: x0 + 0.46*L, Y: c.Y + dy*r*1.38, Z: c.Z + dz*r*1.38},
			math3d.Vec3{X: x0 + 0.64*L, Y: c.Y + dy*r*1.38, Z: c.Z + dz*r*1.38},
			math.Max(0.006, r*0.05),
			compID,
			panelID,
		)
		appendAerodynamicFin(
			mb,
			math3d.Vec3{X: x0 + 0.80*L, Y: c.Y + dy*r*0.66, Z: c.Z + dz*r*0.66},
			math3d.Vec3{X: x0 + 0.98*L, Y: c.Y + dy*r*0.52, Z: c.Z + dz*r*0.52},
			math3d.Vec3{X: x0 + 0.89*L, Y: c.Y + dy*r*1.95, Z: c.Z + dz*r*1.95},
			math3d.Vec3{X: x0 + 0.99*L, Y: c.Y + dy*r*1.95, Z: c.Z + dz*r*1.95},
			math.Max(0.006, r*0.05),
			compID,
			panelID,
		)
	}
}

// 3d. Supersonic Drop Tanks (370-gal, 600-gal)
func appendDropTank(mb *MeshBuffer, c math3d.Vec3, L, W, H float64, compID uint32, panelID *uint32) {
	x0 := c.X - 0.5*L
	ry, rz := 0.5*W, 0.5*H
	stations := []struct{ frac, s float64 }{
		{0.00, 0.04}, {0.08, 0.44}, {0.18, 0.82}, {0.30, 1.00},
		{0.68, 1.00}, {0.82, 0.80}, {0.93, 0.42}, {1.00, 0.06},
	}
	rings := make([][]math3d.Vec3, len(stations))
	for i, st := range stations {
		rings[i] = hwEllipseRing(x0+st.frac*L, c.Y, c.Z, ry*st.s, rz*st.s, 18)
	}
	appendLoftedRings(mb, rings, compID, panelID, true, true)
	// Dorsal pylon fairings + aft stabilizing fins
	appendHWBox(mb, math3d.Vec3{X: x0 + 0.48*L, Y: c.Y, Z: c.Z + rz*1.08}, math3d.Vec3{X: L * 0.34, Y: ry * 0.32, Z: rz * 0.42}, compID, panelID)
	for _, side := range [2]float64{-1, 1} {
		appendAerodynamicFin(
			mb,
			math3d.Vec3{X: x0 + 0.80*L, Y: c.Y + side*ry*0.72, Z: c.Z},
			math3d.Vec3{X: x0 + 0.95*L, Y: c.Y + side*ry*0.32, Z: c.Z},
			math3d.Vec3{X: x0 + 0.88*L, Y: c.Y + side*ry*1.45, Z: c.Z - rz*0.20},
			math3d.Vec3{X: x0 + 0.96*L, Y: c.Y + side*ry*1.45, Z: c.Z - rz*0.20},
			math.Max(0.006, rz*0.04),
			compID,
			panelID,
		)
	}
}

// 3e. LAU-128 / LAU-129 Machined Guided Missile Slider Launch Rail
func appendLaunchRail(mb *MeshBuffer, c math3d.Vec3, L, W, H float64, compID uint32, panelID *uint32) {
	x0 := c.X - 0.5*L

	// Main machined aluminum rail housing beam.
	appendHWBox(
		mb,
		math3d.Vec3{X: x0 + 0.52*L, Y: c.Y, Z: c.Z + 0.08*H},
		math3d.Vec3{X: L * 0.80, Y: W * 0.68, Z: H * 0.44},
		compID,
		panelID,
	)

	// Beveled forward aero nose fairing lofted from sharp tip into housing cross-section.
	noseRings := [][]math3d.Vec3{
		hwSuperEllipseRing(x0, c.Y, c.Z+0.04*H, W*0.07, H*0.08, 2.2, 12),
		hwSuperEllipseRing(x0+0.05*L, c.Y, c.Z+0.06*H, W*0.24, H*0.18, 2.6, 12),
		hwSuperEllipseRing(x0+0.12*L, c.Y, c.Z+0.08*H, W*0.34, H*0.22, 3.0, 12),
	}
	appendLoftedRings(mb, noseRings, compID, panelID, true, true)

	// Machined lower T-slot missile slider track: central web + split left/right slider lips.
	appendHWBox(
		mb,
		math3d.Vec3{X: x0 + 0.51*L, Y: c.Y, Z: c.Z - 0.22*H},
		math3d.Vec3{X: L * 0.86, Y: W * 0.34, Z: H * 0.18},
		compID,
		panelID,
	)
	for _, side := range [2]float64{-1, 1} {
		// Upper T-slot rail shoulder lip.
		appendHWBox(
			mb,
			math3d.Vec3{X: x0 + 0.51*L, Y: c.Y + side*W*0.34, Z: c.Z - 0.34*H},
			math3d.Vec3{X: L * 0.88, Y: W * 0.26, Z: H * 0.14},
			compID,
			panelID,
		)
		// Lower slider shoe guide flange leaving a crisp central T-slot groove.
		appendHWBox(
			mb,
			math3d.Vec3{X: x0 + 0.51*L, Y: c.Y + side*W*0.28, Z: c.Z - 0.44*H},
			math3d.Vec3{X: L * 0.88, Y: W * 0.16, Z: H * 0.10},
			compID,
			panelID,
		)
	}

	// 3 forward/mid/aft structural hanger lugs along the dorsal face.
	for _, xf := range [3]float64{0.22, 0.50, 0.78} {
		appendHWBox(
			mb,
			math3d.Vec3{X: x0 + xf*L, Y: c.Y, Z: c.Z + 0.39*H},
			math3d.Vec3{X: L * 0.065, Y: W * 0.44, Z: H * 0.20},
			compID,
			panelID,
		)
	}

	// Forward and aft lateral sway-brace clamp pads.
	for _, xf := range [2]float64{0.28, 0.72} {
		for _, side := range [2]float64{-1, 1} {
			pTop := math3d.Vec3{X: x0 + xf*L, Y: c.Y + side*W*0.32, Z: c.Z - 0.06*H}
			pBot := math3d.Vec3{X: x0 + xf*L, Y: c.Y + side*W*0.50, Z: c.Z - 0.28*H}
			appendOrientedStrut(mb, pTop, pBot, W*0.07, L*0.028, compID, panelID)
		}
	}

	// Aft MIL-STD-1760 umbilical connector block.
	appendHWBox(
		mb,
		math3d.Vec3{X: x0 + 0.94*L, Y: c.Y, Z: c.Z + 0.04*H},
		math3d.Vec3{X: L * 0.10, Y: W * 0.54, Z: H * 0.34},
		compID,
		panelID,
	)
}

// 3f. Aerodynamic Underwing Weapons Pylon + Integrated LAU-128 Slider Rail
func appendUnderwingPylonRail(mb *MeshBuffer, c math3d.Vec3, L, W, H float64, compID uint32, panelID *uint32) {
	x0 := c.X - 0.5*L

	// 1. Upper structural mounting shoe / wing-box saddle flange (bolts cleanly into wing underside).
	zShoeTop := c.Z + 0.50*H
	zShoeBot := c.Z + 0.38*H
	appendHWBox(
		mb,
		math3d.Vec3{X: x0 + 0.45*L, Y: c.Y, Z: 0.5 * (zShoeTop + zShoeBot)},
		math3d.Vec3{X: L * 0.74, Y: W * 0.96, Z: zShoeTop - zShoeBot},
		compID,
		panelID,
	)
	for _, xf := range [2]float64{0.20, 0.68} {
		appendHWBox(
			mb,
			math3d.Vec3{X: x0 + xf*L, Y: c.Y, Z: zShoeTop - 0.02*H},
			math3d.Vec3{X: L * 0.09, Y: W * 1.00, Z: H * 0.08},
			compID,
			panelID,
		)
	}

	// 2. Swept trapezoidal airfoil-cross-section vertical pylon strut (~38 deg LE sweep, beveled TE).
	zStrutTop := c.Z + 0.40*H
	zStrutBot := c.Z - 0.14*H
	strutH := zStrutTop - zStrutBot
	tanSweep := math.Tan(38.0 * math.Pi / 180.0)

	// Loft bottom -> top with CCW-in-XY airfoil contour so outward normals face cleanly outward.
	type pylonStation struct {
		zFrac     float64 // 0 at bottom (rail junction), 1 at top (wing saddle)
		halfThick float64 // half-width as fraction of W
	}
	strutStations := []pylonStation{
		{0.00, 0.28},
		{0.25, 0.24},
		{0.70, 0.27},
		{1.00, 0.42},
	}
	pylonAirfoilRing := func(xLE, xTE, z, halfW float64) []math3d.Vec3 {
		chord := math.Max(xTE-xLE, 0.05)
		// Symmetric biconvex/beveled airfoil profile in XY, ordered CCW viewed from +Z.
		type pt2 struct{ u, v float64 }
		profile := []pt2{
			{0.00, 0.00},
			{0.08, -0.42},
			{0.22, -0.86},
			{0.42, -1.00},
			{0.68, -0.84},
			{0.88, -0.44},
			{1.00, -0.06},
			{1.00, 0.06},
			{0.88, 0.44},
			{0.68, 0.84},
			{0.42, 1.00},
			{0.22, 0.86},
			{0.08, 0.42},
		}
		ring := make([]math3d.Vec3, len(profile))
		for i, p := range profile {
			ring[i] = math3d.Vec3{
				X: xLE + p.u*chord,
				Y: c.Y + p.v*halfW,
				Z: z,
			}
		}
		return ring
	}

	strutRings := make([][]math3d.Vec3, len(strutStations))
	for i, st := range strutStations {
		z := zStrutBot + st.zFrac*strutH
		dropFromTop := zStrutTop - z
		xLE := x0 + 0.06*L + dropFromTop*tanSweep
		xTE := x0 + 0.88*L - (1.0-st.zFrac)*0.04*L
		strutRings[i] = pylonAirfoilRing(xLE, xTE, z, W*st.halfThick)
	}
	appendLoftedRings(mb, strutRings, compID, panelID, true, true)

	// 3. Lower machined LAU-128 missile slider rail with T-slot groove and forward aero nose cone.
	railH := 0.36 * H
	railCenter := math3d.Vec3{X: c.X + 0.02*L, Y: c.Y, Z: c.Z - 0.32*H}
	appendLaunchRail(mb, railCenter, L*0.94, W*0.78, railH, compID, panelID)

	// 4. Dual angled sway-brace clamp arms bracing the suspended store on both sides.
	for _, xf := range [2]float64{0.34, 0.68} {
		for _, side := range [2]float64{-1, 1} {
			pRoot := math3d.Vec3{X: x0 + xf*L, Y: c.Y + side*W*0.24, Z: c.Z - 0.10*H}
			pTip := math3d.Vec3{X: x0 + xf*L, Y: c.Y + side*W*0.50, Z: c.Z - 0.34*H}
			appendOrientedStrut(mb, pRoot, pTip, W*0.075, L*0.026, compID, panelID)
			// Clamping foot pad at tip of sway brace.
			appendHWBox(
				mb,
				pTip,
				math3d.Vec3{X: L * 0.055, Y: W * 0.14, Z: H * 0.06},
				compID,
				panelID,
			)
		}
	}
}

// 4. Targeting & EW Pods (Sniper ATP, Legion IRST, AN/AAQ-40 EOTS, LITENING G4)
func appendTargetingPod(mb *MeshBuffer, c math3d.Vec3, L, W, H float64, compID uint32, panelID *uint32) {
	x0 := c.X - 0.5*L
	ry, rz := 0.5*W, 0.5*H
	// Faceted 6-sided sapphire-window electro-optical nose turret
	turretRings := [][]math3d.Vec3{
		hwEllipseRing(x0, c.Y, c.Z, ry*0.18, rz*0.18, 6),
		hwEllipseRing(x0+0.12*L, c.Y, c.Z, ry*0.84, rz*0.84, 6),
		hwEllipseRing(x0+0.24*L, c.Y, c.Z, ry*0.96, rz*0.96, 6),
	}
	appendLoftedRings(mb, turretRings, compID, panelID, true, false)

	// Main cylindrical/chined electronics pod body
	bodyStations := []struct{ frac, s float64 }{
		{0.22, 0.96}, {0.32, 1.00}, {0.80, 1.00}, {0.92, 0.78}, {1.00, 0.25},
	}
	bodyRings := make([][]math3d.Vec3, len(bodyStations))
	for i, st := range bodyStations {
		bodyRings[i] = hwSuperEllipseRing(x0+st.frac*L, c.Y, c.Z, ry*st.s, rz*st.s, 2.8, 16)
	}
	appendLoftedRings(mb, bodyRings, compID, panelID, false, true)

	// Dorsal pylon adapter + cooling intake scoop
	appendHWBox(mb, math3d.Vec3{X: x0 + 0.55*L, Y: c.Y, Z: c.Z + rz*1.05}, math3d.Vec3{X: L * 0.42, Y: ry * 0.45, Z: rz * 0.35}, compID, panelID)
	appendHWBox(mb, math3d.Vec3{X: x0 + 0.65*L, Y: c.Y + ry*0.95, Z: c.Z}, math3d.Vec3{X: L * 0.24, Y: ry * 0.22, Z: rz * 0.48}, compID, panelID)
}

// 5. Ejection Seats & Cockpit Interiors (Martin-Baker US16E, ACES II, ACES 5, K-36D-3.5)
func appendEjectionSeat(mb *MeshBuffer, c math3d.Vec3, L, W, H float64, compID uint32, panelID *uint32) {
	// Reclined ejection seat back frame (tilted ~18 deg aft)
	pBot := math3d.Vec3{X: c.X + 0.08*L, Y: c.Y, Z: c.Z - 0.42*H}
	pTop := math3d.Vec3{X: c.X + 0.28*L, Y: c.Y, Z: c.Z + 0.34*H}
	appendOrientedStrut(mb, pBot, pTop, W*0.36, L*0.08, compID, panelID)

	// Angled parachute headbox + dual pitot horns
	headC := math3d.Vec3{X: c.X + 0.30*L, Y: c.Y, Z: c.Z + 0.40*H}
	appendHWBox(mb, headC, math3d.Vec3{X: L * 0.22, Y: W * 0.46, Z: H * 0.18}, compID, panelID)
	for _, side := range [2]float64{-1, 1} {
		appendHWBox(mb, math3d.Vec3{X: headC.X + 0.04*L, Y: c.Y + side*W*0.20, Z: headC.Z + 0.11*H}, math3d.Vec3{X: L * 0.06, Y: W * 0.06, Z: H * 0.08}, compID, panelID)
	}

	// Seat pan + side bolsters + ejection handle
	panC := math3d.Vec3{X: c.X - 0.08*L, Y: c.Y, Z: c.Z - 0.36*H}
	appendHWBox(mb, panC, math3d.Vec3{X: L * 0.48, Y: W * 0.72, Z: H * 0.14}, compID, panelID)
	for _, side := range [2]float64{-1, 1} {
		appendHWBox(mb, math3d.Vec3{X: c.X - 0.02*L, Y: c.Y + side*W*0.38, Z: c.Z - 0.20*H}, math3d.Vec3{X: L * 0.44, Y: W * 0.10, Z: H * 0.28}, compID, panelID)
	}
	// Yellow/black center ejection pull handle at front of seat pan
	appendHWBox(mb, math3d.Vec3{X: c.X - 0.34*L, Y: c.Y, Z: c.Z - 0.34*H}, math3d.Vec3{X: L * 0.06, Y: W * 0.18, Z: H * 0.06}, compID, panelID)

	// Seated pilot torso & helmet silhouette
	appendHWBox(mb, math3d.Vec3{X: c.X + 0.02*L, Y: c.Y, Z: c.Z - 0.06*H}, math3d.Vec3{X: L * 0.22, Y: W * 0.48, Z: H * 0.42}, compID, panelID)
	appendOrientedCylinder(
		mb,
		math3d.Vec3{X: c.X + 0.08*L, Y: c.Y, Z: c.Z + 0.18*H},
		math3d.Vec3{X: c.X + 0.12*L, Y: c.Y, Z: c.Z + 0.38*H},
		math.Min(W, H)*0.16,
		math.Min(W, H)*0.14,
		12,
		compID,
		panelID,
	)
}

// 6. AESA Radars (AN/APG-77, AN/APG-81, AN/APG-83, CAPTOR-E, RBE2-AA)
func appendAESARadar(mb *MeshBuffer, c math3d.Vec3, L, W, H float64, compID uint32, panelID *uint32) {
	x0 := c.X - 0.5*L
	ry, rz := 0.5*W, 0.5*H
	const nSeg = 20
	tiltSin := math.Sin(15.0 * math.Pi / 180.0) // 15-deg upward stealth RCS tilt

	tiltedRing := func(xBase, sy, sz float64) []math3d.Vec3 {
		ring := make([]math3d.Vec3, nSeg)
		for k := 0; k < nSeg; k++ {
			th := 2.0 * math.Pi * float64(k) / float64(nSeg)
			y := ry * sy * math.Cos(th)
			z := rz * sz * math.Sin(th)
			ring[k] = math3d.Vec3{
				X: xBase + z*tiltSin,
				Y: c.Y + y,
				Z: c.Z + z,
			}
		}
		return ring
	}

	rings := [][]math3d.Vec3{
		tiltedRing(x0+0.12*L, 0.90, 0.90), // Flat T/R module phased array face
		tiltedRing(x0+0.20*L, 1.00, 1.00), // Aperture rim ring
		tiltedRing(x0+0.36*L, 0.96, 0.96), // Liquid-cooled PAO cold-plate backplane
		hwEllipseRing(x0+0.62*L, c.Y, c.Z, ry*0.76, rz*0.76, nSeg),
		hwEllipseRing(x0+1.00*L, c.Y, c.Z, ry*0.52, rz*0.52, nSeg),
	}
	appendLoftedRings(mb, rings, compID, panelID, true, true)
}

// 7. Landing Gear (telescoping oleo strut, drag brace, torque scissor link, grooved tire(s))
func appendLandingGear(mb *MeshBuffer, c math3d.Vec3, L, W, H float64, twinWheel bool, compID uint32, panelID *uint32) {
	topZ := c.Z + 0.46*H
	botZ := c.Z - 0.46*H
	tireR := math.Min(0.24*H, 0.42*L)
	axleZ := botZ + tireR
	strutR := math.Max(0.025, math.Min(W, L)*0.11)

	// Upper outer oleo barrel + lower chrome piston
	midZ := 0.5*(topZ+axleZ) - 0.05*H
	appendOrientedCylinder(mb, math3d.Vec3{X: c.X, Y: c.Y, Z: topZ}, math3d.Vec3{X: c.X, Y: c.Y, Z: midZ}, strutR*1.25, strutR*1.15, 12, compID, panelID)
	appendOrientedCylinder(mb, math3d.Vec3{X: c.X, Y: c.Y, Z: midZ}, math3d.Vec3{X: c.X, Y: c.Y, Z: axleZ}, strutR*0.85, strutR*0.85, 12, compID, panelID)

	// Diagonal folding drag brace strut
	appendOrientedCylinder(
		mb,
		math3d.Vec3{X: c.X - 0.32*L, Y: c.Y, Z: topZ},
		math3d.Vec3{X: c.X, Y: c.Y, Z: midZ + 0.08*H},
		strutR*0.55,
		strutR*0.55,
		8,
		compID,
		panelID,
	)

	// V-shaped torque scissor link on aft face of oleo
	knee := math3d.Vec3{X: c.X + strutR*3.2, Y: c.Y, Z: 0.5 * (midZ + axleZ)}
	appendOrientedStrut(mb, math3d.Vec3{X: c.X + strutR, Y: c.Y, Z: midZ + 0.04*H}, knee, strutR*0.32, strutR*0.25, compID, panelID)
	appendOrientedStrut(mb, knee, math3d.Vec3{X: c.X + strutR, Y: c.Y, Z: axleZ + 0.03*H}, strutR*0.32, strutR*0.25, compID, panelID)

	// Axle + grooved tire(s)
	if twinWheel {
		tireW := math.Min(0.32*W, tireR*0.62)
		offsetY := tireW*0.75 + strutR
		appendOrientedCylinder(mb, math3d.Vec3{X: c.X, Y: c.Y - offsetY, Z: axleZ}, math3d.Vec3{X: c.X, Y: c.Y + offsetY, Z: axleZ}, strutR*0.65, strutR*0.65, 10, compID, panelID)
		appendGroovedTire(mb, math3d.Vec3{X: c.X, Y: c.Y - offsetY, Z: axleZ}, tireR, tireR*0.48, tireW, 18, compID, panelID)
		appendGroovedTire(mb, math3d.Vec3{X: c.X, Y: c.Y + offsetY, Z: axleZ}, tireR, tireR*0.48, tireW, 18, compID, panelID)
	} else {
		tireW := math.Min(0.55*W, tireR*0.78)
		appendGroovedTire(mb, math3d.Vec3{X: c.X, Y: c.Y, Z: axleZ}, tireR, tireR*0.48, tireW, 18, compID, panelID)
	}
}

// 8. Multi-stage turbofan fallback
func appendTurbofanFallback(mb *MeshBuffer, c math3d.Vec3, L, W, H float64, compID uint32, panelID *uint32) {
	x0 := c.X - 0.5*L
	ry, rz := 0.5*W, 0.5*H
	stations := []struct{ frac, s float64 }{
		{0.00, 0.88}, {0.08, 1.00}, {0.30, 0.96}, {0.40, 0.84},
		{0.58, 0.90}, {0.78, 0.88}, {0.88, 0.84}, {1.00, 0.66},
	}
	rings := make([][]math3d.Vec3, len(stations))
	for i, st := range stations {
		rings[i] = hwEllipseRing(x0+st.frac*L, c.Y, c.Z, ry*st.s, rz*st.s, 20)
	}
	appendLoftedRings(mb, rings, compID, panelID, true, true)
	// Forward nose spinner cone
	appendOrientedCylinder(mb, math3d.Vec3{X: x0 - 0.08*L, Y: c.Y, Z: c.Z}, math3d.Vec3{X: x0 + 0.02*L, Y: c.Y, Z: c.Z}, ry*0.04, ry*0.26, 12, compID, panelID)
}

func appendInletOrNozzle(mb *MeshBuffer, c math3d.Vec3, L, W, H float64, isNozzle, is2D bool, compID uint32, panelID *uint32) {
	x0 := c.X - 0.5*L
	ry, rz := 0.5*W, 0.5*H
	exp := 2.0
	if is2D {
		exp = 6.0
	}
	if isNozzle {
		rings := [][]math3d.Vec3{
			hwSuperEllipseRing(x0, c.Y, c.Z, ry, rz, exp, 16),
			hwSuperEllipseRing(x0+0.45*L, c.Y, c.Z, ry*0.92, rz*0.82, exp, 16),
			hwSuperEllipseRing(x0+L, c.Y, c.Z, ry*0.86, rz*0.58, exp, 16),
		}
		appendLoftedRings(mb, rings, compID, panelID, true, true)
		return
	}
	const nStations = 8
	rings := make([][]math3d.Vec3, nStations)
	for i := 0; i < nStations; i++ {
		u := float64(i) / float64(nStations-1)
		cy := c.Y + 0.14*W*math.Cos(u*math.Pi)
		cz := c.Z - 0.08*H*math.Sin(u*math.Pi)
		rings[i] = hwSuperEllipseRing(x0+u*L, cy, cz, 0.42*W, 0.44*H, 4.0-2.0*u, 16)
	}
	appendLoftedRings(mb, rings, compID, panelID, true, true)
}

func appendWeaponsBay(mb *MeshBuffer, c math3d.Vec3, L, W, H float64, compID uint32, panelID *uint32) {
	appendChamferedModule(mb, c, L, W, H, compID, panelID)
	// Twin internal rail ribs inside bay
	for _, side := range [2]float64{-1, 1} {
		appendHWBox(mb, math3d.Vec3{X: c.X, Y: c.Y + side*W*0.24, Z: c.Z - H*0.42}, math3d.Vec3{X: L * 0.82, Y: W * 0.10, Z: H * 0.14}, compID, panelID)
	}
}

func appendChamferedModule(mb *MeshBuffer, c math3d.Vec3, L, W, H float64, compID uint32, panelID *uint32) {
	x0 := c.X - 0.5*L
	ry, rz := 0.5*W, 0.5*H
	const b = 0.08
	rings := [][]math3d.Vec3{
		hwSuperEllipseRing(x0, c.Y, c.Z, ry*(1-b), rz*(1-b), 6.0, 16),
		hwSuperEllipseRing(x0+b*L, c.Y, c.Z, ry, rz, 6.0, 16),
		hwSuperEllipseRing(x0+(1-b)*L, c.Y, c.Z, ry, rz, 6.0, 16),
		hwSuperEllipseRing(x0+L, c.Y, c.Z, ry*(1-b), rz*(1-b), 6.0, 16),
	}
	appendLoftedRings(mb, rings, compID, panelID, true, true)
}

// 9. Procedural Air Intake Tunnels, Exhaust Tailpipe Shrouds & Fuel Pipe Manifolds

func appendCheekIntakeDuct(mb *MeshBuffer, c math3d.Vec3, L, W, H float64, compID uint32, panelID *uint32) {
	x0 := c.X - 0.5*L
	const nStations = 8
	rings := make([][]math3d.Vec3, nStations)
	sideSign := 1.0
	if c.Y < 0 {
		sideSign = -1.0
	}
	for i := 0; i < nStations; i++ {
		u := float64(i) / float64(nStations-1)
		sCurve := u * u * (3 - 2*u)
		cy := c.Y - sideSign*0.18*W*sCurve
		cz := c.Z - 0.04*H*math.Sin(u*math.Pi)
		ry := (0.48 - 0.06*u) * W
		rz := (0.46 - 0.04*u) * H
		exp := 5.0 - 3.0*u
		rings[i] = hwSuperEllipseRing(x0+u*L, cy, cz, ry, rz, exp, 16)
	}
	appendLoftedRings(mb, rings, compID, panelID, false, false)
	appendLoftedRings(mb, [][]math3d.Vec3{
		hwSuperEllipseRing(x0-0.02*L, c.Y, c.Z, 0.52*W, 0.50*H, 5.0, 16),
		hwSuperEllipseRing(x0+0.04*L, c.Y, c.Z, 0.50*W, 0.48*H, 5.0, 16),
	}, compID, panelID, true, true)
	endY := c.Y - sideSign*0.18*W
	appendLoftedRings(mb, [][]math3d.Vec3{
		hwEllipseRing(x0+0.95*L, endY, c.Z, 0.48*W, 0.48*H, 16),
		hwEllipseRing(x0+L, endY, c.Z, 0.48*W, 0.48*H, 16),
	}, compID, panelID, true, true)
}

func appendPitotIntakeDuct(mb *MeshBuffer, c math3d.Vec3, L, W, H float64, compID uint32, panelID *uint32) {
	x0 := c.X - 0.5*L
	const nStations = 7
	rings := make([][]math3d.Vec3, nStations)
	for i := 0; i < nStations; i++ {
		u := float64(i) / float64(nStations-1)
		ry := (0.46 + 0.04*math.Sin(u*math.Pi)) * W
		rz := (0.46 + 0.04*math.Sin(u*math.Pi)) * H
		rings[i] = hwEllipseRing(x0+u*L, c.Y, c.Z, ry, rz, 18)
	}
	appendLoftedRings(mb, rings, compID, panelID, false, false)
	appendLoftedRings(mb, [][]math3d.Vec3{
		hwEllipseRing(x0-0.02*L, c.Y, c.Z, 0.50*W, 0.50*H, 18),
		hwEllipseRing(x0+0.05*L, c.Y, c.Z, 0.48*W, 0.48*H, 18),
	}, compID, panelID, true, true)
	appendLoftedRings(mb, [][]math3d.Vec3{
		hwEllipseRing(x0+0.94*L, c.Y, c.Z, 0.50*W, 0.50*H, 18),
		hwEllipseRing(x0+L, c.Y, c.Z, 0.50*W, 0.50*H, 18),
	}, compID, panelID, true, true)
}

func appendSDuctDSIInlet(mb *MeshBuffer, c math3d.Vec3, L, W, H float64, compID uint32, panelID *uint32) {
	x0 := c.X - 0.5*L
	const nStations = 10
	rings := make([][]math3d.Vec3, nStations)
	for i := 0; i < nStations; i++ {
		u := float64(i) / float64(nStations-1)
		cy := c.Y + 0.16*W*math.Cos(u*math.Pi)
		cz := c.Z - 0.10*H*math.Sin(u*math.Pi)
		ry := (0.44 - 0.02*u) * W
		rz := (0.44 - 0.02*u) * H
		exp := 4.5 - 2.5*u
		rings[i] = hwSuperEllipseRing(x0+u*L, cy, cz, ry, rz, exp, 16)
	}
	appendLoftedRings(mb, rings, compID, panelID, false, false)
	appendHWBox(mb, math3d.Vec3{X: x0 + 0.08*L, Y: c.Y + 0.14*W, Z: c.Z + 0.24*H}, math3d.Vec3{X: 0.22 * L, Y: 0.26 * W, Z: 0.18 * H}, compID, panelID)
	appendLoftedRings(mb, [][]math3d.Vec3{
		hwEllipseRing(x0+0.95*L, c.Y-0.16*W, c.Z, 0.48*W, 0.48*H, 16),
		hwEllipseRing(x0+L, c.Y-0.16*W, c.Z, 0.48*W, 0.48*H, 16),
	}, compID, panelID, true, true)
}

// appendExhaustTailpipeShroud builds a realistic Eurojet EJ200 / F110
// convergent-divergent 16-petal turkey-feather afterburner nozzle with an outer
// titanium actuator collar, unison ring + 16 linkage rods, overlapping primary
// and recessed secondary seal petals, and a completely hollow open aft exit
// revealing a deep corrugated flame-liner, 2 V-gutter flameholder rings, 6
// radial spraybar spokes, and a central turbine exhaust centerbody cone.
func appendExhaustTailpipeShroud(mb *MeshBuffer, c math3d.Vec3, L, W, H float64, compID uint32, panelID *uint32) {
	x0 := c.X - 0.5*L
	xCollar := x0 + 0.32*L
	xThroat := x0 + 0.66*L
	xExit := x0 + L

	ryCollar, rzCollar := 0.54*W, 0.54*H
	rMean := 0.5 * (ryCollar + rzCollar)

	// 1. Front 32%: Outer titanium collar & actuator ring mating against aft nacelle lip (strictly hollow).
	appendAnnularLoft(mb, c.Y, c.Z, []annularStation{
		{x: x0, outY: 1.00 * ryCollar, outZ: 1.00 * rzCollar, inY: 0.82 * ryCollar, inZ: 0.82 * rzCollar},
		{x: x0 + 0.16*L, outY: 1.01 * ryCollar, outZ: 1.01 * rzCollar, inY: 0.80 * ryCollar, inZ: 0.80 * rzCollar},
		{x: xCollar, outY: 0.94 * ryCollar, outZ: 0.94 * rzCollar, inY: 0.78 * ryCollar, inZ: 0.78 * rzCollar},
	}, 24, compID, panelID)

	// Circumferential actuator sync/unison ring + 16 radial actuator linkage rods.
	const nPetals = 16
	xRing := x0 + 0.24*L
	ringMinor := math.Max(0.024*rMean, 0.005)
	appendTorusRing(mb, xRing, c.Y, c.Z, 1.03*ryCollar, 1.03*rzCollar, ringMinor, 24, 6, compID, panelID)

	cylR := math.Max(0.024*rMean, 0.0045)
	rodR := math.Max(0.013*rMean, 0.003)
	for i := 0; i < nPetals; i++ {
		th := 2.0 * math.Pi * float64(i) / float64(nPetals)
		ct, st := math.Cos(th), math.Sin(th)
		p0 := math3d.Vec3{X: x0 + 0.06*L, Y: c.Y + 1.02*ryCollar*ct, Z: c.Z + 1.02*rzCollar*st}
		pMid := math3d.Vec3{X: xRing, Y: c.Y + 1.02*ryCollar*ct, Z: c.Z + 1.02*rzCollar*st}
		pEnd := math3d.Vec3{X: x0 + 0.48*L, Y: c.Y + 0.88*ryCollar*ct, Z: c.Z + 0.88*rzCollar*st}
		appendTubeSegment(mb, p0, pMid, cylR, cylR*0.94, 5, compID, panelID)
		appendTubeSegment(mb, pMid, pEnd, rodR, rodR, 5, compID, panelID)
	}

	// 2. Aft 68%: 16 proud outer primary turkey-feather petals + 16 recessed inner secondary seal petals.
	thick := math.Max(0.048*rMean, 0.007)
	dTheta := 2.0 * math.Pi / float64(nPetals)
	appendCDPetalLayer := func(thetaOffset, halfSpanFrac, radInset, exitShorten float64) {
		xEnd := xExit - exitShorten
		xMid := xThroat
		if xMid > xEnd-0.05*L {
			xMid = 0.5 * (xCollar + xEnd)
		}
		for i := 0; i < nPetals; i++ {
			thMid := float64(i)*dTheta + thetaOffset
			th0 := thMid - halfSpanFrac*dTheta
			th1 := thMid + halfSpanFrac*dTheta
			c0, s0 := math.Cos(th0), math.Sin(th0)
			c1, s1 := math.Cos(th1), math.Sin(th1)

			// 3 axial stations: collar hinge -> convergent throat -> slight divergent exit lip.
			ry0, rz0 := 0.86*ryCollar-radInset, 0.86*rzCollar-radInset
			ry1, rz1 := 0.74*ryCollar-radInset, 0.74*rzCollar-radInset
			ry2, rz2 := 0.76*ryCollar-radInset, 0.76*rzCollar-radInset

			t0, t1, t2 := thick, thick*0.92, thick*0.64

			p0In0 := math3d.Vec3{X: xCollar, Y: c.Y + ry0*c0, Z: c.Z + rz0*s0}
			p0Out0 := math3d.Vec3{X: xCollar, Y: c.Y + (ry0+t0)*c0, Z: c.Z + (rz0+t0)*s0}
			p0Out1 := math3d.Vec3{X: xCollar, Y: c.Y + (ry0+t0)*c1, Z: c.Z + (rz0+t0)*s1}
			p0In1 := math3d.Vec3{X: xCollar, Y: c.Y + ry0*c1, Z: c.Z + rz0*s1}

			p1In0 := math3d.Vec3{X: xMid, Y: c.Y + ry1*c0, Z: c.Z + rz1*s0}
			p1Out0 := math3d.Vec3{X: xMid, Y: c.Y + (ry1+t1)*c0, Z: c.Z + (rz1+t1)*s0}
			p1Out1 := math3d.Vec3{X: xMid, Y: c.Y + (ry1+t1)*c1, Z: c.Z + (rz1+t1)*s1}
			p1In1 := math3d.Vec3{X: xMid, Y: c.Y + ry1*c1, Z: c.Z + rz1*s1}

			p2In0 := math3d.Vec3{X: xEnd, Y: c.Y + ry2*c0, Z: c.Z + rz2*s0}
			p2Out0 := math3d.Vec3{X: xEnd, Y: c.Y + (ry2+t2)*c0, Z: c.Z + (rz2+t2)*s0}
			p2Out1 := math3d.Vec3{X: xEnd, Y: c.Y + (ry2+t2)*c1, Z: c.Z + (rz2+t2)*s1}
			p2In1 := math3d.Vec3{X: xEnd, Y: c.Y + ry2*c1, Z: c.Z + rz2*s1}

			appendOrientedPrism(mb, p0In0, p0Out0, p0Out1, p0In1, p1In0, p1Out0, p1Out1, p1In1, compID, panelID)
			appendOrientedPrism(mb, p1In0, p1Out0, p1Out1, p1In1, p2In0, p2Out0, p2Out1, p2In1, compID, panelID)
		}
	}
	// Proud outer primary petals + recessed inner secondary seal petals.
	appendCDPetalLayer(0.0, 0.34, 0.0, 0.0)
	appendCDPetalLayer(0.5*dTheta, 0.32, 0.58*thick, 0.03*L)

	// 3. Completely hollow open aft exit: deep recessed corrugated inner flame-liner wall.
	appendAnnularLoft(mb, c.Y, c.Z, []annularStation{
		{x: x0 + 0.04*L, outY: 0.79 * ryCollar, outZ: 0.79 * rzCollar, inY: 0.72 * ryCollar, inZ: 0.72 * rzCollar},
		{x: x0 + 0.24*L, outY: 0.79 * ryCollar, outZ: 0.79 * rzCollar, inY: 0.68 * ryCollar, inZ: 0.68 * rzCollar},
		{x: x0 + 0.44*L, outY: 0.78 * ryCollar, outZ: 0.78 * rzCollar, inY: 0.71 * ryCollar, inZ: 0.71 * rzCollar},
		{x: x0 + 0.64*L, outY: 0.74 * ryCollar, outZ: 0.74 * rzCollar, inY: 0.66 * ryCollar, inZ: 0.66 * rzCollar},
		{x: x0 + 0.84*L, outY: 0.73 * ryCollar, outZ: 0.73 * rzCollar, inY: 0.67 * ryCollar, inZ: 0.67 * rzCollar},
	}, 20, compID, panelID)

	// 4. Central pointed turbine exhaust centerbody cone recessed deep inside the bore.
	appendLoft(mb, c.Y, c.Z, []axialStation{
		{x: x0 + 0.06*L, ry: 0.25 * ryCollar, rz: 0.25 * rzCollar, exp: 2},
		{x: x0 + 0.22*L, ry: 0.27 * ryCollar, rz: 0.27 * rzCollar, exp: 2},
		{x: x0 + 0.40*L, ry: 0.17 * ryCollar, rz: 0.17 * rzCollar, exp: 2},
		{x: x0 + 0.56*L, ry: 0.015 * ryCollar, rz: 0.015 * rzCollar, exp: 2},
	}, 16, compID, panelID)

	// 5. Two concentric V-gutter flameholder rings + 6 radial fuel spraybar spokes.
	innerGutterR := math.Max(0.032*rMean, 0.0055)
	outerGutterR := math.Max(0.036*rMean, 0.006)
	appendTorusRing(mb, x0+0.34*L, c.Y, c.Z, 0.36*ryCollar, 0.36*rzCollar, innerGutterR, 16, 4, compID, panelID)
	appendTorusRing(mb, x0+0.42*L, c.Y, c.Z, 0.54*ryCollar, 0.54*rzCollar, outerGutterR, 18, 4, compID, panelID)

	spokeR := math.Max(0.020*rMean, 0.004)
	const nSpokes = 6
	for i := 0; i < nSpokes; i++ {
		th := 2.0 * math.Pi * float64(i) / float64(nSpokes)
		ct, st := math.Cos(th), math.Sin(th)
		p0 := math3d.Vec3{X: x0 + 0.35*L, Y: c.Y + 0.18*ryCollar*ct, Z: c.Z + 0.18*rzCollar*st}
		p1 := math3d.Vec3{X: x0 + 0.39*L, Y: c.Y + 0.67*ryCollar*ct, Z: c.Z + 0.67*rzCollar*st}
		appendTubeSegment(mb, p0, p1, spokeR, spokeR*0.86, 5, compID, panelID)
	}
}

func appendFuelPipeManifold(mb *MeshBuffer, c math3d.Vec3, L, W, H float64, compID uint32, panelID *uint32) {
	appendHWBox(mb, c, math3d.Vec3{X: 0.28 * L, Y: 0.45 * W, Z: 0.42 * H}, compID, panelID)
	pipeR := math.Max(0.018, math.Min(W, H)*0.11)
	for _, yf := range [3]float64{-0.32, 0.0, 0.32} {
		y := c.Y + yf*W
		appendOrientedCylinder(mb,
			math3d.Vec3{X: c.X - 0.5*L, Y: y, Z: c.Z},
			math3d.Vec3{X: c.X + 0.5*L, Y: y, Z: c.Z},
			pipeR, pipeR, 10, compID, panelID,
		)
	}
	appendOrientedCylinder(mb,
		math3d.Vec3{X: c.X - 0.35*L, Y: c.Y - 0.36*W, Z: c.Z},
		math3d.Vec3{X: c.X - 0.35*L, Y: c.Y + 0.36*W, Z: c.Z},
		pipeR*1.15, pipeR*1.15, 10, compID, panelID,
	)
	appendOrientedCylinder(mb,
		math3d.Vec3{X: c.X + 0.35*L, Y: c.Y - 0.36*W, Z: c.Z},
		math3d.Vec3{X: c.X + 0.35*L, Y: c.Y + 0.36*W, Z: c.Z},
		pipeR*1.15, pipeR*1.15, 10, compID, panelID,
	)
}

func appendPipePolyline(mb *MeshBuffer, pts []math3d.Vec3, radius float64, compID uint32, panelID *uint32) {
	if len(pts) < 2 {
		return
	}
	for i := 1; i < len(pts); i++ {
		if pts[i].Sub(pts[i-1]).Norm() < 1e-4 {
			continue
		}
		appendOrientedCylinder(mb, pts[i-1], pts[i], radius, radius, 10, compID, panelID)
	}
	for i := 1; i < len(pts)-1; i++ {
		dPrev := pts[i].Sub(pts[i-1])
		dNext := pts[i+1].Sub(pts[i])
		if dPrev.Norm() < 1e-4 || dNext.Norm() < 1e-4 {
			continue
		}
		pA := pts[i].Sub(dPrev.Normalized().Scale(math.Min(radius*1.4, dPrev.Norm()*0.3)))
		pB := pts[i].Add(dNext.Normalized().Scale(math.Min(radius*1.4, dNext.Norm()*0.3)))
		appendOrientedCylinder(mb, pA, pB, radius*1.18, radius*1.18, 10, compID, panelID)
	}
}

func appendCurvedAirTunnel(
	mb *MeshBuffer,
	pStart, pEnd math3d.Vec3,
	ryStart, rzStart, rEnd float64,
	compID uint32,
	panelID *uint32,
) {
	if pEnd.Sub(pStart).Norm() < 0.05 {
		return
	}
	const nStations = 8
	const nSeg = 16
	rings := make([][]math3d.Vec3, nStations)
	for i := 0; i < nStations; i++ {
		u := float64(i) / float64(nStations-1)
		s := u * u * (3 - 2*u)
		x := pStart.X + (pEnd.X-pStart.X)*u
		y := pStart.Y + (pEnd.Y-pStart.Y)*s
		z := pStart.Z + (pEnd.Z-pStart.Z)*s
		ry := ryStart + (rEnd-ryStart)*u
		rz := rzStart + (rEnd-rzStart)*u
		exp := 4.0 - 2.0*u
		rings[i] = hwSuperEllipseRing(x, y, z, ry, rz, exp, nSeg)
	}
	appendLoftedRings(mb, rings, compID, panelID, false, false)
}

func appendAutoPlumbingParts(parts []MovingPartMesh, layout *hardware.HardwareLayout, compID *uint32) []MovingPartMesh {
	type engineInst struct {
		center math3d.Vec3
		length float64
		width  float64
		height float64
		elec   bool
	}
	type fuelInst struct {
		center math3d.Vec3
		length float64
		height float64
	}
	type inletInst struct {
		center   math3d.Vec3
		length   float64
		width    float64
		height   float64
		external bool
	}

	var engines []engineInst
	var fuels []fuelInst
	var inlets []inletInst

	for _, it := range layout.Items {
		catID := strings.ToLower(strings.TrimSpace(it.CatalogID))
		name := strings.ToLower(strings.TrimSpace(it.Name))
		switch it.Category {
		case hardware.CategoryEngine:
			isElec := strings.Contains(catID, "electric") || strings.Contains(name, "electric")
			for _, c := range it.InstanceCenters() {
				engines = append(engines, engineInst{
					center: c,
					length: math.Max(it.LengthM, 0.3),
					width:  math.Max(it.WidthM, 0.2),
					height: math.Max(it.HeightM, 0.2),
					elec:   isElec,
				})
			}
		case hardware.CategoryFuel:
			if it.FuelCapacityKg <= 0 || strings.Contains(catID, "manifold") || strings.Contains(catID, "pipe") {
				continue
			}
			for _, c := range it.InstanceCenters() {
				fuels = append(fuels, fuelInst{
					center: c,
					length: math.Max(it.LengthM, 0.2),
					height: math.Max(it.HeightM, 0.2),
				})
			}
		case hardware.CategoryInletNozzle:
			if strings.Contains(catID, "nozzle") || strings.Contains(catID, "exhaust") || strings.Contains(catID, "tailpipe") {
				continue
			}
			for _, c := range it.InstanceCenters() {
				inlets = append(inlets, inletInst{
					center:   c,
					length:   math.Max(it.LengthM, 0.2),
					width:    math.Max(it.WidthM, 0.2),
					height:   math.Max(it.HeightM, 0.2),
					external: it.Mount == hardware.MountExternal,
				})
			}
		}
	}

	// 1. Auto-generated 3D tubular Fuel Pipes (OD ~36mm -> radius 0.018m)
	if len(fuels) > 0 && len(engines) > 0 {
		pipeMB := &MeshBuffer{BBox: math3d.EmptyBBox3()}
		pid := uint32(1)
		const pipeRadius = 0.018
		for _, fl := range fuels {
			for _, eng := range engines {
				if eng.elec {
					continue
				}
				pStart := math3d.Vec3{X: fl.center.X + 0.35*fl.length, Y: fl.center.Y, Z: fl.center.Z - 0.22*fl.height}
				pEnd := math3d.Vec3{X: eng.center.X - 0.28*eng.length, Y: eng.center.Y, Z: eng.center.Z - 0.32*eng.height}
				midX := 0.5 * (pStart.X + pEnd.X)
				if pEnd.X < pStart.X {
					pStart.X = fl.center.X - 0.35*fl.length
					midX = 0.5 * (pStart.X + pEnd.X)
				}
				route := []math3d.Vec3{
					pStart,
					{X: midX, Y: pStart.Y, Z: pStart.Z},
					{X: midX, Y: pEnd.Y, Z: pEnd.Z},
					pEnd,
				}
				appendPipePolyline(pipeMB, route, pipeRadius, *compID, &pid)
			}
		}
		if pipeMB.TriangleCount() > 0 {
			pipeMB.ComputeBBox()
			parts = append(parts, MovingPartMesh{
				Mesh:     pipeMB,
				Role:     "hw_fuel_pipe",
				External: false,
			})
			*compID++
		}
	}

	// 2. Auto-generated visible Air Intake Tunnel ducts from each intake to nearest engine intake face
	if len(inlets) > 0 && len(engines) > 0 {
		for _, in := range inlets {
			bestIdx := -1
			bestDist := math.Inf(1)
			for ei, eng := range engines {
				d := in.center.Sub(eng.center).Norm()
				if d < bestDist {
					bestDist = d
					bestIdx = ei
				}
			}
			if bestIdx < 0 {
				continue
			}
			eng := engines[bestIdx]
			pStart := math3d.Vec3{X: in.center.X + 0.45*in.length, Y: in.center.Y, Z: in.center.Z}
			pEnd := math3d.Vec3{X: eng.center.X - 0.48*eng.length, Y: eng.center.Y, Z: eng.center.Z}
			if pEnd.X <= pStart.X+0.04 {
				continue
			}
			ductMB := &MeshBuffer{BBox: math3d.EmptyBBox3()}
			pid := uint32(1)
			rEnd := math.Min(eng.width, eng.height) * 0.44
			appendCurvedAirTunnel(ductMB, pStart, pEnd, 0.42*in.width, 0.42*in.height, rEnd, *compID, &pid)
			if ductMB.TriangleCount() > 0 {
				ductMB.ComputeBBox()
				parts = append(parts, MovingPartMesh{
					Mesh:     ductMB,
					Role:     "hw_inlet_duct",
					External: in.external,
				})
				*compID++
			}
		}
	}

	return parts
}

func isJetHardwareEngine(it hardware.HardwareItem, entry hardware.CatalogEntry) bool {
	if entry.NozzleStyle == hardware.NozzleTurboprop || entry.NozzleStyle == hardware.NozzlePistonProp {
		return false
	}
	s := strings.ToLower(it.CatalogID + " " + it.ID + " " + it.Name)
	for _, tok := range []string{"electric", "emrax", "brushless", "evtol", "piston", "turboprop", "rotax", "pt6"} {
		if strings.Contains(s, tok) {
			return false
		}
	}
	return true
}

// buildExhaustPlumePart constructs a 2-stage translucent Direct Exhaust Heatbeam Path
// cone (inner bright core + outer expanding 7.5 deg thermal plume path) extending
// straight aft (+X) 3.5 m from the engine nozzle exit.
func buildExhaustPlumePart(it hardware.HardwareItem, center math3d.Vec3, compID uint32, hazard bool) (MovingPartMesh, bool) {
	L := math.Max(it.LengthM, 0.25)
	W := math.Max(it.WidthM, 0.15)
	H := math.Max(it.HeightM, 0.15)
	diam := math.Max(0.15, math.Min(W, H))
	r0 := 0.42 * diam

	const (
		plumeLenM = 3.5
		nSeg      = 24
	)
	tanHalf := math.Tan(7.5 * math.Pi / 180.0)
	xExit := center.X + 0.5*L

	mb := &MeshBuffer{BBox: math3d.EmptyBBox3()}
	panelID := uint32(1)

	// Stage 1: Inner high-temperature core lance (tapers from 0.58*r0 to 0.14*r0 over 55% plume length).
	coreLen := 0.55 * plumeLenM
	coreRings := [][]math3d.Vec3{
		hwEllipseRing(xExit, center.Y, center.Z, 0.58*r0, 0.58*r0, nSeg),
		hwEllipseRing(xExit+0.35*coreLen, center.Y, center.Z, 0.44*r0, 0.44*r0, nSeg),
		hwEllipseRing(xExit+0.72*coreLen, center.Y, center.Z, 0.28*r0, 0.28*r0, nSeg),
		hwEllipseRing(xExit+coreLen, center.Y, center.Z, 0.14*r0, 0.14*r0, nSeg),
	}
	appendLoftedRings(mb, coreRings, compID, &panelID, false, false)

	// Stage 2: Outer expanding 7.5 deg direct heatbeam path cone running straight aft 3.5 m.
	outerRings := make([][]math3d.Vec3, 5)
	for i := range outerRings {
		dx := plumeLenM * float64(i) / float64(len(outerRings)-1)
		r := r0 + dx*tanHalf
		outerRings[i] = hwEllipseRing(xExit+dx, center.Y, center.Z, r, r, nSeg)
	}
	appendLoftedRings(mb, outerRings, compID, &panelID, false, false)

	if mb.TriangleCount() == 0 {
		return MovingPartMesh{}, false
	}
	mb.ComputeBBox()
	mb.ComputeSmoothNormals(defaultSmoothCreaseAngleDeg)
	return MovingPartMesh{
		Mesh:      mb,
		Role:      "hw_exhaust_plume",
		External:  false,
		Deflected: hazard,
	}, true
}
