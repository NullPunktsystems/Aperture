package scene

import (
	"embed"
	"errors"
	"fmt"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"io/fs"
	"math"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
)

//go:embed assets/*.obj.gz
var embeddedAssetsFS embed.FS

const (
	maxImportedTriangles = 100_000
	maxImportedVertices  = 300_000
	maxImportedFileBytes = 64 << 20 // 64 MiB
)

var (
	errTriangleCap     = errors.New("scene: mesh exceeds 100000 triangle limit")
	errVertexCap       = errors.New("scene: mesh exceeds 300000 vertex limit")
	errNonFiniteVertex = errors.New("scene: mesh contains non-finite vertex coordinate")
	errEmptyMesh       = errors.New("scene: mesh contains no triangles")
)

func isFiniteVec3(v math3d.Vec3) bool {
	return !math.IsNaN(v.X) && !math.IsInf(v.X, 0) &&
		!math.IsNaN(v.Y) && !math.IsInf(v.Y, 0) &&
		!math.IsNaN(v.Z) && !math.IsInf(v.Z, 0)
}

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
	role          string
	tris          [][3]uint32
	smoothNormals [][3]float32 // 3*len(tris) precomputed auto-smooth normals in centered local space
}

type parsedEmbeddedAsset struct {
	name            string
	verts           []math3d.Vec3
	centeredVerts   [][3]float32 // (v - rawCenter) precomputed once as float32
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

	scale := computeAxisScale(parsed.bboxMin, parsed.bboxMax, targetSize)
	rot := eulerRotationMatrix(rotationDeg)

	// Fold R * diag(sx, sy, sz) into a single float32 3x3 matrix for positions.
	m00, m01, m02 := float32(rot[0]*scale.X), float32(rot[1]*scale.Y), float32(rot[2]*scale.Z)
	m10, m11, m12 := float32(rot[3]*scale.X), float32(rot[4]*scale.Y), float32(rot[5]*scale.Z)
	m20, m21, m22 := float32(rot[6]*scale.X), float32(rot[7]*scale.Y), float32(rot[8]*scale.Z)
	cx, cy, cz := float32(center.X), float32(center.Y), float32(center.Z)

	cVerts := parsed.centeredVerts
	xformed := make([][3]float32, len(cVerts))
	for i, v := range cVerts {
		x, y, z := v[0], v[1], v[2]
		xformed[i] = [3]float32{
			m00*x + m01*y + m02*z + cx,
			m10*x + m11*y + m12*z + cy,
			m20*x + m21*y + m22*z + cz,
		}
	}

	// Normal matrix N = R * diag(1/sx, 1/sy, 1/sz). When scale is uniform,
	// N = R is orthogonal and preserves unit length without per-vertex Sqrt.
	uniformScale := math.Abs(scale.X-scale.Y) <= 1e-4*scale.X &&
		math.Abs(scale.X-scale.Z) <= 1e-4*scale.X
	var nMat [9]float32
	if uniformScale {
		nMat = [9]float32{
			float32(rot[0]), float32(rot[1]), float32(rot[2]),
			float32(rot[3]), float32(rot[4]), float32(rot[5]),
			float32(rot[6]), float32(rot[7]), float32(rot[8]),
		}
	} else {
		invSX, invSY, invSZ := 1.0/scale.X, 1.0/scale.Y, 1.0/scale.Z
		nMat = [9]float32{
			float32(rot[0] * invSX), float32(rot[1] * invSY), float32(rot[2] * invSZ),
			float32(rot[3] * invSX), float32(rot[4] * invSY), float32(rot[5] * invSZ),
			float32(rot[6] * invSX), float32(rot[7] * invSY), float32(rot[8] * invSZ),
		}
	}

	parts := make([]MovingPartMesh, 0, len(parsed.groups))
	panelID := uint32(1)
	for i := range parsed.groups {
		g := &parsed.groups[i]
		if len(g.tris) == 0 {
			continue
		}
		mb := buildRoleMeshBufferFast(xformed, g, nMat, uniformScale, compID, &panelID)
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

	var totalVerts, totalIndices, totalTris int
	for _, p := range parts {
		if p.Mesh == nil || len(p.Mesh.Indices) == 0 {
			continue
		}
		totalVerts += len(p.Mesh.Positions)
		totalIndices += len(p.Mesh.Indices)
		totalTris += len(p.Mesh.ComponentID)
	}
	out := &MeshBuffer{
		Positions:   make([]float32, 0, totalVerts),
		Normals:     make([]float32, 0, totalVerts),
		Indices:     make([]uint32, 0, totalIndices),
		ComponentID: make([]uint32, 0, totalTris),
		PanelID:     make([]uint32, 0, totalTris),
		BBox:        math3d.EmptyBBox3(),
	}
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

func trimASCIIBytes(b []byte) []byte {
	start := 0
	for start < len(b) && (b[start] == ' ' || b[start] == '\t' || b[start] == '\r' || b[start] == '\n') {
		start++
	}
	end := len(b)
	for end > start && (b[end-1] == ' ' || b[end-1] == '\t' || b[end-1] == '\r' || b[end-1] == '\n') {
		end--
	}
	return b[start:end]
}

func nextASCIIToken(b []byte) (tok, rest []byte) {
	i := 0
	for i < len(b) && (b[i] == ' ' || b[i] == '\t') {
		i++
	}
	if i >= len(b) {
		return nil, nil
	}
	start := i
	for i < len(b) && b[i] != ' ' && b[i] != '\t' {
		i++
	}
	return b[start:i], b[i:]
}

func parseIntBytes(b []byte) (int, bool) {
	if len(b) == 0 {
		return 0, false
	}
	neg := false
	i := 0
	if b[0] == '-' {
		neg = true
		i = 1
	} else if b[0] == '+' {
		i = 1
	}
	if i >= len(b) {
		return 0, false
	}
	val := 0
	for ; i < len(b); i++ {
		c := b[i]
		if c < '0' || c > '9' {
			return 0, false
		}
		val = val*10 + int(c-'0')
	}
	if neg {
		return -val, true
	}
	return val, true
}

var fastPow10 = [19]float64{
	1e0, 1e1, 1e2, 1e3, 1e4, 1e5, 1e6, 1e7, 1e8, 1e9,
	1e10, 1e11, 1e12, 1e13, 1e14, 1e15, 1e16, 1e17, 1e18,
}

func parseFloatFastBytes(b []byte) (float64, error) {
	if len(b) == 0 || len(b) > 18 {
		return strconv.ParseFloat(string(b), 64)
	}
	i := 0
	neg := false
	if b[0] == '-' {
		neg = true
		i = 1
	} else if b[0] == '+' {
		i = 1
	}
	if i >= len(b) {
		return strconv.ParseFloat(string(b), 64)
	}
	var mant uint64
	digits := 0
	fracDigits := 0
	seenDot := false
	for ; i < len(b); i++ {
		c := b[i]
		if c >= '0' && c <= '9' {
			if digits >= 15 {
				return strconv.ParseFloat(string(b), 64)
			}
			mant = mant*10 + uint64(c-'0')
			digits++
			if seenDot {
				fracDigits++
			}
			continue
		}
		if c == '.' && !seenDot {
			seenDot = true
			continue
		}
		return strconv.ParseFloat(string(b), 64)
	}
	if digits == 0 {
		return strconv.ParseFloat(string(b), 64)
	}
	v := float64(mant)
	if fracDigits > 0 {
		v /= fastPow10[fracDigits]
	}
	if neg {
		return -v, nil
	}
	return v, nil
}
