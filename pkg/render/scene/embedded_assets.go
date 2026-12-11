package scene

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"embed"
	"errors"
	"fmt"
	"image/color"
	"io"
	"io/fs"
	"math"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/cinderflaer/aperture/pkg/math3d"
)

//go:embed assets/*.obj.gz
var embeddedAssetsFS embed.FS

// EmbeddedAssetInfo summarizes a parsed embedded Blender 3D aerospace asset.
type EmbeddedAssetInfo struct {
	Name            string
	Roles           []string
	Triangles       int
	Vertices        int
	BBoxSize        math3d.Vec3
	CompressedBytes int
}

type parsedRoleGroup struct {
	role string
	tris [][3]int
}

type parsedEmbeddedAsset struct {
	name            string
	verts           []math3d.Vec3
	groups          []parsedRoleGroup
	bboxMin         math3d.Vec3
	bboxMax         math3d.Vec3
	totalTris       int
	compressedBytes int
}

type embeddedAssetSlot struct {
	once  sync.Once
	asset *parsedEmbeddedAsset
	err   error
}

var (
	errUnknownEmbeddedAsset = errors.New("scene: unknown embedded aerospace asset")

	embeddedCatalogOnce sync.Once
	embeddedCatalogList []string
	embeddedCatalogMap  map[string]*embeddedAssetSlot
)

func initEmbeddedCatalog() {
	embeddedCatalogOnce.Do(func() {
		embeddedCatalogMap = map[string]*embeddedAssetSlot{}
		entries, err := fs.ReadDir(embeddedAssetsFS, "assets")
		if err != nil {
			return
		}
		names := make([]string, 0, len(entries))
		for _, ent := range entries {
			if ent.IsDir() {
				continue
			}
			fn := ent.Name()
			if !strings.HasSuffix(fn, ".obj.gz") {
				continue
			}
			canonical := strings.TrimSuffix(fn, ".obj.gz")
			names = append(names, canonical)
			embeddedCatalogMap[canonical] = &embeddedAssetSlot{}
		}
		slices.Sort(names)
		embeddedCatalogList = names
	})
}

func normalizeAssetKey(name string) string {
	k := strings.ToLower(strings.TrimSpace(name))
	k = strings.TrimPrefix(k, "assets/")
	k = strings.TrimSuffix(k, ".obj.gz")
	k = strings.TrimSuffix(k, ".obj")
	return k
}

// ListEmbeddedAssets returns the sorted canonical names of all embedded
// Blender-generated aerospace 3D assets.
func ListEmbeddedAssets() []string {
	initEmbeddedCatalog()
	out := make([]string, len(embeddedCatalogList))
	copy(out, embeddedCatalogList)
	return out
}

// HasEmbeddedAsset reports whether an embedded aerospace asset with the given
// name exists.
func HasEmbeddedAsset(name string) bool {
	initEmbeddedCatalog()
	_, ok := embeddedCatalogMap[normalizeAssetKey(name)]
	return ok
}

// EmbeddedAssetCatalogInfo returns parsed metadata for an embedded asset.
func EmbeddedAssetCatalogInfo(name string) (EmbeddedAssetInfo, error) {
	parsed, err := loadParsedEmbeddedAsset(name)
	if err != nil {
		return EmbeddedAssetInfo{}, err
	}
	roles := make([]string, 0, len(parsed.groups))
	for _, g := range parsed.groups {
		roles = append(roles, g.role)
	}
	return EmbeddedAssetInfo{
		Name:      parsed.name,
		Roles:     roles,
		Triangles: parsed.totalTris,
		Vertices:  len(parsed.verts),
		BBoxSize: math3d.Vec3{
			X: parsed.bboxMax.X - parsed.bboxMin.X,
			Y: parsed.bboxMax.Y - parsed.bboxMin.Y,
			Z: parsed.bboxMax.Z - parsed.bboxMin.Z,
		},
		CompressedBytes: parsed.compressedBytes,
	}, nil
}

// LoadEmbeddedAssetParts loads a cached multi-object .obj.gz aerospace asset,
// normalizes its bounding box to targetSize (L=X, W=Y, H=Z), applies the Euler
// rotationDeg (X=roll, Y=pitch, Z=yaw in degrees), translates to center, and
// returns one PBR-tagged MovingPartMesh per `o <role>` group.
func LoadEmbeddedAssetParts(
	name string,
	targetSize math3d.Vec3,
	center math3d.Vec3,
	rotationDeg math3d.Vec3,
	compID uint32,
	external bool,
) ([]MovingPartMesh, error) {
	parsed, err := loadParsedEmbeddedAsset(name)
	if err != nil {
		return nil, err
	}

	rawCenter := math3d.Vec3{
		X: 0.5 * (parsed.bboxMin.X + parsed.bboxMax.X),
		Y: 0.5 * (parsed.bboxMin.Y + parsed.bboxMax.Y),
		Z: 0.5 * (parsed.bboxMin.Z + parsed.bboxMax.Z),
	}
	scale := computeAxisScale(parsed.bboxMin, parsed.bboxMax, targetSize)
	rot := eulerRotationMatrix(rotationDeg)

	xformed := make([]math3d.Vec3, len(parsed.verts))
	for i, v := range parsed.verts {
		local := math3d.Vec3{
			X: (v.X - rawCenter.X) * scale.X,
			Y: (v.Y - rawCenter.Y) * scale.Y,
			Z: (v.Z - rawCenter.Z) * scale.Z,
		}
		rotated := rot.mulVec(local)
		xformed[i] = math3d.Vec3{
			X: rotated.X + center.X,
			Y: rotated.Y + center.Y,
			Z: rotated.Z + center.Z,
		}
	}

	parts := make([]MovingPartMesh, 0, len(parsed.groups))
	panelID := uint32(1)
	for _, g := range parsed.groups {
		if len(g.tris) == 0 {
			continue
		}
		mb := buildRoleMeshBuffer(xformed, g.tris, compID, &panelID)
		if mb.TriangleCount() == 0 {
			continue
		}
		parts = append(parts, MovingPartMesh{
			Mesh:     mb,
			Role:     g.role,
			Color:    embeddedRoleColor(g.role),
			External: external,
		})
	}
	return parts, nil
}

// LoadEmbeddedAssetMesh loads an embedded aerospace asset and merges all role
// groups into a single outward-CCW MeshBuffer.
func LoadEmbeddedAssetMesh(
	name string,
	targetSize math3d.Vec3,
	center math3d.Vec3,
	rotationDeg math3d.Vec3,
	compID uint32,
) (*MeshBuffer, error) {
	parts, err := LoadEmbeddedAssetParts(
		name,
		targetSize,
		center,
		rotationDeg,
		compID,
		false,
	)
	if err != nil {
		return nil, err
	}

	out := &MeshBuffer{BBox: math3d.EmptyBBox3()}
	for _, p := range parts {
		if p.Mesh == nil || len(p.Mesh.Indices) == 0 {
			continue
		}
		base := uint32(len(out.Positions) / 3)
		out.Positions = append(out.Positions, p.Mesh.Positions...)
		out.Normals = append(out.Normals, p.Mesh.Normals...)
		for _, idx := range p.Mesh.Indices {
			out.Indices = append(out.Indices, base+idx)
		}
		out.ComponentID = append(out.ComponentID, p.Mesh.ComponentID...)
		out.PanelID = append(out.PanelID, p.Mesh.PanelID...)
	}
	out.ComputeBBox()
	out.ComputeSmoothNormals(defaultSmoothCreaseAngleDeg)
	return out, nil
}

// ResolveEmbeddedAssetForHardware maps an Aperture hardware catalogID,
// category, and optional nozzleStyle to the closest embedded Blender 3D asset
// name, or "" if no embedded asset matches.
func ResolveEmbeddedAssetForHardware(catalogID, category, nozzleStyle string) string {
	id := strings.ToLower(strings.TrimSpace(catalogID))
	cat := strings.ToLower(strings.TrimSpace(category))
	noz := strings.ToLower(strings.TrimSpace(nozzleStyle))

	isEngineID := cat == "engine" ||
		strings.Contains(id, "turbofan") || strings.Contains(id, "turboprop") ||
		strings.Contains(id, "piston_prop") || strings.Contains(id, "ramjet") ||
		strings.Contains(id, "scramjet") || strings.Contains(id, "pegasus") ||
		strings.Contains(id, "ej200") || strings.Contains(id, "f119") ||
		strings.Contains(id, "f135") || strings.Contains(id, "f414") ||
		strings.Contains(id, "pt6a") || strings.Contains(id, "tpe331") ||
		strings.Contains(id, "rotax") || strings.Contains(id, "emrax") ||
		strings.Contains(id, "al_41")
	if isEngineID && cat != "weapons" {
		return resolveEngineEmbeddedAsset(id, noz)
	}

	switch {
	case strings.Contains(id, "exhaust_tailpipe") || strings.Contains(id, "tailpipe") ||
		strings.Contains(id, "nozzle_cd") || strings.Contains(id, "axisym_ab_nozzle") ||
		strings.Contains(id, "tvc_2d_stealth_nozzle"):
		return "exhaust_nozzle_cd"
	case strings.Contains(id, "caret_inlet") || strings.Contains(id, "dsi_s_duct") ||
		strings.Contains(id, "s_duct_dsi") || strings.Contains(id, "intake_duct_cheek"):
		return "caret_inlet_duct"
	case strings.Contains(id, "pitot_inlet") || strings.Contains(id, "intake_duct_pitot"):
		return "pitot_intake_duct"
	case strings.Contains(id, "fuel_pipe_manifold") || strings.Contains(id, "fuel_manifold") ||
		strings.Contains(id, "bleed_air_duct") || strings.Contains(id, "hydraulic_reservoir"):
		return "fuel_manifold_pipes"
	case strings.Contains(id, "iwb_") || strings.Contains(id, "weapons_bay"):
		return "iwb_weapons_bay"
	case strings.Contains(id, "jassm") || strings.Contains(id, "lrasm") ||
		strings.Contains(id, "storm_shadow") || strings.Contains(id, "jsow"):
		return "jassm_cruise"
	case strings.Contains(id, "gbu39") || strings.Contains(id, "sdb"):
		return "gbu39_sdb"
	case strings.Contains(id, "jdam") || strings.Contains(id, "gbu31") ||
		strings.Contains(id, "gbu32") || strings.Contains(id, "gbu38"):
		return "jdam_gbu31"
	case strings.Contains(id, "aim120") || strings.Contains(id, "amraam"):
		return "aim120_amraam"
	case strings.Contains(id, "aim9") || strings.Contains(id, "sidewinder") ||
		strings.Contains(id, "iris_t") || strings.Contains(id, "hellfire") ||
		strings.Contains(id, "brimstone"):
		return "aim9x_sidewinder"
	case strings.Contains(id, "meteor"):
		return "meteor_bvraam"
	case strings.Contains(id, "lau128") || strings.Contains(id, "lau129") ||
		strings.Contains(id, "launch_rail") || strings.Contains(id, "wing_pylon_launcher") ||
		strings.Contains(id, "bru61"):
		return "lau128_rail"
	case strings.Contains(id, "m61") || strings.Contains(id, "vulcan") ||
		strings.Contains(id, "cannon") || strings.Contains(id, "gun"):
		return "m61a2_vulcan"
	case strings.Contains(id, "drop_tank") || strings.Contains(id, "370gal") ||
		strings.Contains(id, "600gal") || strings.Contains(id, "drag_chute"):
		return "drop_tank_370gal"
	case strings.Contains(id, "eots") || strings.Contains(id, "irst") ||
		strings.Contains(id, "flir") || strings.Contains(id, "sniper") ||
		strings.Contains(id, "legion") || strings.Contains(id, "litening"):
		return "eots_turret"
	case strings.Contains(id, "aesa") || strings.Contains(id, "apg") ||
		strings.Contains(id, "captor_e") || strings.Contains(id, "rbe2") ||
		strings.Contains(id, "satcom") || strings.Contains(id, "radar"):
		return "aesa_radar"
	case strings.Contains(id, "tailhook") || strings.Contains(id, "arrest"):
		return "tailhook_assembly"
	case strings.Contains(id, "speedbrake") || strings.Contains(id, "airbrake"):
		return "dorsal_speedbrake"
	case strings.Contains(id, "refuel") || strings.Contains(id, "probe") ||
		strings.Contains(id, "uarrsi") || strings.Contains(id, "pitot_aoa"):
		return "refueling_probe"
	case strings.Contains(id, "conformal") || strings.Contains(id, "cft") ||
		strings.Contains(id, "wingbox_integral") || strings.Contains(id, "battery_pack") ||
		strings.Contains(id, "obiggs") || cat == "fuel":
		return "conformal_fuel_tank"
	case strings.Contains(id, "eha") || strings.Contains(id, "actuator") ||
		strings.Contains(id, "moog") || strings.Contains(id, "volz") ||
		strings.Contains(id, "wing_fold"):
		return "eha_actuator"
	case strings.Contains(id, "aces") || strings.Contains(id, "martin_baker") ||
		strings.Contains(id, "us16e") || strings.Contains(id, "k36d") ||
		strings.Contains(id, "ejection") || strings.Contains(id, "cockpit") ||
		cat == "cockpit":
		return "aces_ii_cockpit"
	case strings.Contains(id, "bogie") || strings.Contains(id, "4w") || strings.Contains(id, "heavy_bogie"):
		return "landing_gear_heavy_bogie"
	case strings.Contains(id, "tailwheel") || strings.Contains(id, "gear_uav"):
		return "landing_gear_tailwheel"
	case strings.Contains(id, "nose_gear") || (strings.Contains(id, "gear") && strings.Contains(id, "nose")):
		return "landing_gear_nose"
	case strings.Contains(id, "main_gear") || strings.Contains(id, "gear") || cat == "gear":
		return "landing_gear_main"
	case strings.Contains(id, "avionics") || strings.Contains(id, "ecs") ||
		strings.Contains(id, "atr_rack") || strings.Contains(id, "fcc_") ||
		strings.Contains(id, "ins_egi") || strings.Contains(id, "apu_") ||
		strings.Contains(id, "rat_") || strings.Contains(id, "hyd_pack") ||
		strings.Contains(id, "idg_") || strings.Contains(id, "ale47") ||
		cat == "avionics" || cat == "weapons" || cat == "inlet_nozzle":
		return "avionics_ecs_rack"
	default:
		return ""
	}
}

func resolveEngineEmbeddedAsset(id, noz string) string {
	if strings.Contains(id, "ramjet") || strings.Contains(id, "scramjet") {
		return "ramjet_scramjet"
	}
	switch noz {
	case "turboprop":
		return "turboprop_engine"
	case "piston_prop":
		return "piston_prop_engine"
	case "vtol_4nozzle":
		return "vtol_pegasus_turbofan"
	case "tvc_3d", "stealth_sawtooth":
		return "turbofan_tvc_3d"
	case "stealth_2d":
		return "turbofan_stealth_2d"
	case "high_bpr_cowl":
		return "turbofan_high_bpr"
	default:
		switch {
		case strings.Contains(id, "turboprop") || strings.Contains(id, "pt6") ||
			strings.Contains(id, "tpe331") || strings.Contains(id, "tp400"):
			return "turboprop_engine"
		case strings.Contains(id, "piston") || strings.Contains(id, "rotax") ||
			strings.Contains(id, "io540") || strings.Contains(id, "emrax"):
			return "piston_prop_engine"
		case strings.Contains(id, "vtol") || strings.Contains(id, "pegasus"):
			return "vtol_pegasus_turbofan"
		case strings.Contains(id, "tvc_3d") || strings.Contains(id, "al_41") ||
			strings.Contains(id, "117s") || strings.Contains(id, "sawtooth") ||
			strings.Contains(id, "f135") || strings.Contains(id, "xa100"):
			return "turbofan_tvc_3d"
		case strings.Contains(id, "f119") || strings.Contains(id, "f118") || strings.Contains(id, "2d"):
			return "turbofan_stealth_2d"
		case strings.Contains(id, "leap") || strings.Contains(id, "ge9x") ||
			strings.Contains(id, "pw1000") || strings.Contains(id, "cfm56") ||
			strings.Contains(id, "fj44") || strings.Contains(id, "ae_3007") ||
			strings.Contains(id, "high_bpr"):
			return "turbofan_high_bpr"
		default:
			return "turbofan_afterburner"
		}
	}
}

func loadParsedEmbeddedAsset(name string) (*parsedEmbeddedAsset, error) {
	initEmbeddedCatalog()
	key := normalizeAssetKey(name)
	slot, ok := embeddedCatalogMap[key]
	if !ok {
		return nil, fmt.Errorf("%w: %q", errUnknownEmbeddedAsset, name)
	}

	slot.once.Do(func() {
		assetPath := path.Join("assets", key+".obj.gz")
		gzData, err := embeddedAssetsFS.ReadFile(assetPath)
		if err != nil {
			slot.err = fmt.Errorf("read embedded asset %q: %w", assetPath, err)
			return
		}
		parsed, err := parseEmbeddedOBJGzip(key, gzData)
		if err != nil {
			slot.err = fmt.Errorf("parse embedded asset %q: %w", assetPath, err)
			return
		}
		slot.asset = parsed
	})

	if slot.err != nil {
		return nil, slot.err
	}
	return slot.asset, nil
}

func parseEmbeddedOBJGzip(name string, gzData []byte) (*parsedEmbeddedAsset, error) {
	gzr, err := gzip.NewReader(bytes.NewReader(gzData))
	if err != nil {
		return nil, fmt.Errorf("gzip reader: %w", err)
	}
	defer gzr.Close()

	raw, err := io.ReadAll(io.LimitReader(gzr, maxImportedFileBytes+1))
	if err != nil {
		return nil, fmt.Errorf("decompress: %w", err)
	}
	if int64(len(raw)) > maxImportedFileBytes {
		return nil, fmt.Errorf("decompressed asset exceeds %d bytes", maxImportedFileBytes)
	}

	verts := make([]math3d.Vec3, 0, 1024)
	groupIndex := map[string]int{}
	groups := make([]parsedRoleGroup, 0, 8)
	curRole := "hw_generic"

	ensureGroup := func(role string) int {
		if idx, ok := groupIndex[role]; ok {
			return idx
		}
		idx := len(groups)
		groupIndex[role] = idx
		groups = append(groups, parsedRoleGroup{
			role: role,
			tris: make([][3]int, 0, 128),
		})
		return idx
	}

	bboxMin := math3d.Vec3{X: math.Inf(1), Y: math.Inf(1), Z: math.Inf(1)}
	bboxMax := math3d.Vec3{X: math.Inf(-1), Y: math.Inf(-1), Z: math.Inf(-1)}
	totalTris := 0

	scanner := bufio.NewScanner(bytes.NewReader(raw))
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || line[0] == '#' {
			continue
		}

		switch {
		case strings.HasPrefix(line, "v "):
			fields := strings.Fields(line[2:])
			if len(fields) < 3 {
				continue
			}
			x, errX := strconv.ParseFloat(fields[0], 64)
			y, errY := strconv.ParseFloat(fields[1], 64)
			z, errZ := strconv.ParseFloat(fields[2], 64)
			if errX != nil || errY != nil || errZ != nil {
				continue
			}
			v := math3d.Vec3{X: x, Y: y, Z: z}
			if !isFiniteVec3(v) {
				return nil, errNonFiniteVertex
			}
			if len(verts) >= maxImportedVertices {
				return nil, errVertexCap
			}
			verts = append(verts, v)
			bboxMin.X = math.Min(bboxMin.X, v.X)
			bboxMin.Y = math.Min(bboxMin.Y, v.Y)
			bboxMin.Z = math.Min(bboxMin.Z, v.Z)
			bboxMax.X = math.Max(bboxMax.X, v.X)
			bboxMax.Y = math.Max(bboxMax.Y, v.Y)
			bboxMax.Z = math.Max(bboxMax.Z, v.Z)

		case strings.HasPrefix(line, "o ") || strings.HasPrefix(line, "g "):
			role := strings.TrimSpace(line[2:])
			if role != "" {
				curRole = role
				ensureGroup(curRole)
			}

		case strings.HasPrefix(line, "f "):
			fields := strings.Fields(line[2:])
			if len(fields) < 3 {
				continue
			}
			faceIdx := make([]int, 0, len(fields))
			valid := true
			for _, tok := range fields {
				idxStr := tok
				if slash := strings.IndexByte(tok, '/'); slash >= 0 {
					idxStr = tok[:slash]
				}
				rawIdx, errIdx := strconv.Atoi(idxStr)
				if errIdx != nil || rawIdx == 0 {
					valid = false
					break
				}
				var vi int
				if rawIdx > 0 {
					vi = rawIdx - 1
				} else {
					vi = len(verts) + rawIdx
				}
				if vi < 0 || vi >= len(verts) {
					valid = false
					break
				}
				faceIdx = append(faceIdx, vi)
			}
			if !valid || len(faceIdx) < 3 {
				continue
			}

			gi := ensureGroup(curRole)
			for k := 1; k+1 < len(faceIdx); k++ {
				if totalTris >= maxImportedTriangles {
					return nil, errTriangleCap
				}
				groups[gi].tris = append(groups[gi].tris, [3]int{
					faceIdx[0],
					faceIdx[k],
					faceIdx[k+1],
				})
				totalTris++
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("scan obj: %w", err)
	}
	if len(verts) == 0 || totalTris == 0 {
		return nil, errEmptyMesh
	}

	return &parsedEmbeddedAsset{
		name:            name,
		verts:           verts,
		groups:          groups,
		bboxMin:         bboxMin,
		bboxMax:         bboxMax,
		totalTris:       totalTris,
		compressedBytes: len(gzData),
	}, nil
}

func computeAxisScale(bmin, bmax, targetSize math3d.Vec3) math3d.Vec3 {
	rawX := math.Max(bmax.X-bmin.X, 1e-6)
	rawY := math.Max(bmax.Y-bmin.Y, 1e-6)
	rawZ := math.Max(bmax.Z-bmin.Z, 1e-6)

	sx := 1.0
	sy := 1.0
	sz := 1.0
	if targetSize.X > 0 && !math.IsNaN(targetSize.X) && !math.IsInf(targetSize.X, 0) {
		sx = targetSize.X / rawX
	}
	if targetSize.Y > 0 && !math.IsNaN(targetSize.Y) && !math.IsInf(targetSize.Y, 0) {
		sy = targetSize.Y / rawY
	}
	if targetSize.Z > 0 && !math.IsNaN(targetSize.Z) && !math.IsInf(targetSize.Z, 0) {
		sz = targetSize.Z / rawZ
	}
	return math3d.Vec3{X: sx, Y: sy, Z: sz}
}

type mat3 [9]float64

func eulerRotationMatrix(rotDeg math3d.Vec3) mat3 {
	rx := rotDeg.X * math.Pi / 180.0
	ry := rotDeg.Y * math.Pi / 180.0
	rz := rotDeg.Z * math.Pi / 180.0

	cx, sx := math.Cos(rx), math.Sin(rx)
	cy, sy := math.Cos(ry), math.Sin(ry)
	cz, sz := math.Cos(rz), math.Sin(rz)

	// R = Rz(yaw) * Ry(pitch) * Rx(roll)
	return mat3{
		cz * cy, cz*sy*sx - sz*cx, cz*sy*cx + sz*sx,
		sz * cy, sz*sy*sx + cz*cx, sz*sy*cx - cz*sx,
		-sy, cy * sx, cy * cx,
	}
}

func (m mat3) mulVec(v math3d.Vec3) math3d.Vec3 {
	return math3d.Vec3{
		X: m[0]*v.X + m[1]*v.Y + m[2]*v.Z,
		Y: m[3]*v.X + m[4]*v.Y + m[5]*v.Z,
		Z: m[6]*v.X + m[7]*v.Y + m[8]*v.Z,
	}
}

func buildRoleMeshBuffer(
	verts []math3d.Vec3,
	tris [][3]int,
	compID uint32,
	panelID *uint32,
) *MeshBuffer {
	mb := &MeshBuffer{
		Positions:   make([]float32, 0, len(tris)*9),
		Normals:     make([]float32, 0, len(tris)*9),
		Indices:     make([]uint32, 0, len(tris)*3),
		ComponentID: make([]uint32, 0, len(tris)),
		PanelID:     make([]uint32, 0, len(tris)),
		BBox:        math3d.EmptyBBox3(),
	}

	for _, t := range tris {
		a, b, c := verts[t[0]], verts[t[1]], verts[t[2]]
		ab := math3d.Vec3{X: b.X - a.X, Y: b.Y - a.Y, Z: b.Z - a.Z}
		ac := math3d.Vec3{X: c.X - a.X, Y: c.Y - a.Y, Z: c.Z - a.Z}
		n := math3d.Vec3{
			X: ab.Y*ac.Z - ab.Z*ac.Y,
			Y: ab.Z*ac.X - ab.X*ac.Z,
			Z: ab.X*ac.Y - ab.Y*ac.X,
		}
		nLen := math.Sqrt(n.X*n.X + n.Y*n.Y + n.Z*n.Z)
		if nLen < 1e-12 {
			continue
		}
		nx, ny, nz := float32(n.X/nLen), float32(n.Y/nLen), float32(n.Z/nLen)

		base := uint32(len(mb.Positions) / 3)
		for _, p := range [3]math3d.Vec3{a, b, c} {
			mb.Positions = append(mb.Positions, float32(p.X), float32(p.Y), float32(p.Z))
			mb.Normals = append(mb.Normals, nx, ny, nz)
		}
		mb.Indices = append(mb.Indices, base, base+1, base+2)
		mb.ComponentID = append(mb.ComponentID, compID)
		mb.PanelID = append(mb.PanelID, *panelID)
		*panelID++
	}

	mb.ComputeBBox()
	mb.ComputeSmoothNormals(defaultSmoothCreaseAngleDeg)
	return mb
}

func embeddedRoleColor(role string) color.RGBA {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "hw_engine_fan":
		return color.RGBA{R: 194, G: 204, B: 214, A: 255}
	case "hw_engine_core":
		return color.RGBA{R: 132, G: 142, B: 154, A: 255}
	case "hw_engine_cowl":
		return color.RGBA{R: 202, G: 210, B: 218, A: 255}
	case "hw_engine_nozzle":
		return color.RGBA{R: 54, G: 58, B: 66, A: 255}
	case "hw_engine_flameholder":
		return color.RGBA{R: 112, G: 84, B: 68, A: 255}
	case "hw_engine_gearbox":
		return color.RGBA{R: 68, G: 76, B: 86, A: 255}
	case "hw_engine_pipes":
		return color.RGBA{R: 206, G: 168, B: 96, A: 255}
	case "hw_engine_prop":
		return color.RGBA{R: 43, G: 48, B: 56, A: 255}
	case "hw_engine_spinner":
		return color.RGBA{R: 214, G: 222, B: 232, A: 255}
	case "hw_inlet_duct":
		return color.RGBA{R: 118, G: 128, B: 142, A: 255}
	case "hw_intake_lip":
		return color.RGBA{R: 176, G: 186, B: 198, A: 255}
	case "hw_fuel_pipe":
		return color.RGBA{R: 208, G: 168, B: 88, A: 255}
	case "hw_cockpit_tub":
		return color.RGBA{R: 62, G: 70, B: 80, A: 255}
	case "hw_cockpit_seat":
		return color.RGBA{R: 76, G: 86, B: 74, A: 255}
	case "hw_cockpit_harness":
		return color.RGBA{R: 108, G: 102, B: 86, A: 255}
	case "hw_cockpit_handle":
		return color.RGBA{R: 236, G: 196, B: 32, A: 255}
	case "hw_cockpit_hud":
		return color.RGBA{R: 64, G: 218, B: 148, A: 110}
	case "hw_radar_face":
		return color.RGBA{R: 196, G: 154, B: 72, A: 255}
	case "hw_radar_feed":
		return color.RGBA{R: 138, G: 148, B: 162, A: 255}
	case "hw_radar_gimbal":
		return color.RGBA{R: 78, G: 86, B: 98, A: 255}
	case "hw_eots_prism":
		return color.RGBA{R: 58, G: 104, B: 148, A: 185}
	case "hw_eots_lens":
		return color.RGBA{R: 28, G: 38, B: 56, A: 255}
	case "hw_eots_housing":
		return color.RGBA{R: 84, G: 92, B: 102, A: 255}
	case "hw_gear_tire":
		return color.RGBA{R: 32, G: 36, B: 42, A: 255}
	case "hw_gear_strut":
		return color.RGBA{R: 210, G: 218, B: 226, A: 255}
	case "hw_gear_hub":
		return color.RGBA{R: 152, G: 162, B: 174, A: 255}
	case "hw_weapon_body":
		return color.RGBA{R: 186, G: 192, B: 198, A: 255}
	case "hw_weapon_fins":
		return color.RGBA{R: 68, G: 74, B: 84, A: 255}
	case "hw_weapon_nozzle":
		return color.RGBA{R: 52, G: 56, B: 64, A: 255}
	case "hw_weapon_rail":
		return color.RGBA{R: 118, G: 128, B: 140, A: 255}
	case "hw_gun_barrels":
		return color.RGBA{R: 82, G: 90, B: 102, A: 255}
	case "hw_gun_breech":
		return color.RGBA{R: 120, G: 130, B: 142, A: 255}
	case "hw_gun_drum":
		return color.RGBA{R: 168, G: 146, B: 84, A: 255}
	case "hw_fuel_cell":
		return color.RGBA{R: 162, G: 172, B: 182, A: 255}
	case "hw_fuel_pump":
		return color.RGBA{R: 202, G: 156, B: 64, A: 255}
	case "hw_actuator_body":
		return color.RGBA{R: 96, G: 106, B: 120, A: 255}
	case "hw_actuator_piston":
		return color.RGBA{R: 214, G: 222, B: 230, A: 255}
	case "hw_avionics_rack":
		return color.RGBA{R: 68, G: 76, B: 88, A: 255}
	case "hw_avionics_fins":
		return color.RGBA{R: 142, G: 156, B: 170, A: 255}
	case "hw_probe_boom":
		return color.RGBA{R: 184, G: 194, B: 204, A: 255}
	case "hw_probe_drogue":
		return color.RGBA{R: 212, G: 118, B: 46, A: 255}
	case "hw_tailhook_beam":
		return color.RGBA{R: 112, G: 122, B: 136, A: 255}
	case "hw_tailhook_shoe":
		return color.RGBA{R: 212, G: 180, B: 56, A: 255}
	case "hw_speedbrake_panel":
		return color.RGBA{R: 148, G: 160, B: 174, A: 255}
	case "hw_speedbrake_strut":
		return color.RGBA{R: 204, G: 214, B: 224, A: 255}
	default:
		return color.RGBA{R: 156, G: 168, B: 182, A: 255}
	}
}
