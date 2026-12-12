package scene

import (
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/mechatronics"
	"image/color"
	"math"
	"strings"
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
