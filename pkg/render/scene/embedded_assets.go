package scene

import (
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

	"github.com/Ingeniumware/gongjang-core/pkg/math3d"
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

func parseEmbeddedOBJGzip(name string, gzData []byte) (*parsedEmbeddedAsset, error) {
	gzr, err := gzip.NewReader(bytes.NewReader(gzData))
	if err != nil {
		return nil, fmt.Errorf("gzip reader: %w", err)
	}
	defer gzr.Close()

	// Pre-size decompression buffer (~5x gzip ratio) to avoid io.ReadAll doubling.
	estRaw := len(gzData)*5 + 4096
	if estRaw > maxImportedFileBytes+1 {
		estRaw = maxImportedFileBytes + 1
	}
	var rawBuf bytes.Buffer
	rawBuf.Grow(estRaw)
	if _, err := io.Copy(&rawBuf, io.LimitReader(gzr, maxImportedFileBytes+1)); err != nil {
		return nil, fmt.Errorf("decompress: %w", err)
	}
	raw := rawBuf.Bytes()
	if int64(len(raw)) > maxImportedFileBytes {
		return nil, fmt.Errorf("decompressed asset exceeds %d bytes", maxImportedFileBytes)
	}

	estVerts := len(raw) / 64
	if estVerts < 256 {
		estVerts = 256
	}
	verts := make([]math3d.Vec3, 0, estVerts)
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
			tris: make([][3]uint32, 0, 256),
		})
		return idx
	}

	bboxMin := math3d.Vec3{X: math.Inf(1), Y: math.Inf(1), Z: math.Inf(1)}
	bboxMax := math3d.Vec3{X: math.Inf(-1), Y: math.Inf(-1), Z: math.Inf(-1)}
	totalTris := 0
	faceIdx := make([]uint32, 0, 8)

	rem := raw
	for len(rem) > 0 {
		var line []byte
		if nl := bytes.IndexByte(rem, '\n'); nl >= 0 {
			line = rem[:nl]
			rem = rem[nl+1:]
		} else {
			line = rem
			rem = nil
		}
		line = trimASCIIBytes(line)
		if len(line) < 2 || line[0] == '#' {
			continue
		}

		switch {
		case line[0] == 'v' && line[1] == ' ':
			t0, r := nextASCIIToken(line[2:])
			t1, r := nextASCIIToken(r)
			t2, _ := nextASCIIToken(r)
			if len(t0) == 0 || len(t1) == 0 || len(t2) == 0 {
				continue
			}
			x, errX := parseFloatFastBytes(t0)
			y, errY := parseFloatFastBytes(t1)
			z, errZ := parseFloatFastBytes(t2)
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
			if v.X < bboxMin.X {
				bboxMin.X = v.X
			}
			if v.Y < bboxMin.Y {
				bboxMin.Y = v.Y
			}
			if v.Z < bboxMin.Z {
				bboxMin.Z = v.Z
			}
			if v.X > bboxMax.X {
				bboxMax.X = v.X
			}
			if v.Y > bboxMax.Y {
				bboxMax.Y = v.Y
			}
			if v.Z > bboxMax.Z {
				bboxMax.Z = v.Z
			}

		case (line[0] == 'o' || line[0] == 'g') && line[1] == ' ':
			roleBytes := trimASCIIBytes(line[2:])
			if len(roleBytes) > 0 {
				curRole = string(roleBytes)
				ensureGroup(curRole)
			}

		case line[0] == 'f' && line[1] == ' ':
			faceIdx = faceIdx[:0]
			r := line[2:]
			valid := true
			for len(r) > 0 {
				var tok []byte
				tok, r = nextASCIIToken(r)
				if len(tok) == 0 {
					break
				}
				if slash := bytes.IndexByte(tok, '/'); slash >= 0 {
					tok = tok[:slash]
				}
				rawIdx, ok := parseIntBytes(tok)
				if !ok || rawIdx == 0 {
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
				faceIdx = append(faceIdx, uint32(vi))
			}
			if !valid || len(faceIdx) < 3 {
				continue
			}

			gi := ensureGroup(curRole)
			for k := 1; k+1 < len(faceIdx); k++ {
				if totalTris >= maxImportedTriangles {
					return nil, errTriangleCap
				}
				groups[gi].tris = append(groups[gi].tris, [3]uint32{
					faceIdx[0],
					faceIdx[k],
					faceIdx[k+1],
				})
				totalTris++
			}
		}
	}
	if len(verts) == 0 || totalTris == 0 {
		return nil, errEmptyMesh
	}

	// Precompute centered local float32 vertices and per-group auto-smooth normals
	// once at load time so warm instancing only applies the 3x3 linear transform.
	rawCenter := math3d.Vec3{
		X: 0.5 * (bboxMin.X + bboxMax.X),
		Y: 0.5 * (bboxMin.Y + bboxMax.Y),
		Z: 0.5 * (bboxMin.Z + bboxMax.Z),
	}
	centeredVerts := make([][3]float32, len(verts))
	for i, v := range verts {
		centeredVerts[i] = [3]float32{
			float32(v.X - rawCenter.X),
			float32(v.Y - rawCenter.Y),
			float32(v.Z - rawCenter.Z),
		}
	}
	for gi := range groups {
		precomputeRoleGroupSmoothNormals(centeredVerts, &groups[gi])
	}

	return &parsedEmbeddedAsset{
		name:            name,
		verts:           verts,
		centeredVerts:   centeredVerts,
		groups:          groups,
		bboxMin:         bboxMin,
		bboxMax:         bboxMax,
		totalTris:       totalTris,
		compressedBytes: len(gzData),
	}, nil
}

func precomputeRoleGroupSmoothNormals(centeredVerts [][3]float32, g *parsedRoleGroup) {
	if len(g.tris) == 0 {
		return
	}
	validTris := make([][3]uint32, 0, len(g.tris))
	positions := make([]float32, 0, len(g.tris)*9)
	indices := make([]uint32, 0, len(g.tris)*3)
	for _, t := range g.tris {
		a, b, c := centeredVerts[t[0]], centeredVerts[t[1]], centeredVerts[t[2]]
		e1x, e1y, e1z := float64(b[0]-a[0]), float64(b[1]-a[1]), float64(b[2]-a[2])
		e2x, e2y, e2z := float64(c[0]-a[0]), float64(c[1]-a[1]), float64(c[2]-a[2])
		nx := e1y*e2z - e1z*e2y
		ny := e1z*e2x - e1x*e2z
		nz := e1x*e2y - e1y*e2x
		if nx*nx+ny*ny+nz*nz < 1e-24 {
			continue
		}
		base := uint32(len(positions) / 3)
		positions = append(positions, a[0], a[1], a[2], b[0], b[1], b[2], c[0], c[1], c[2])
		indices = append(indices, base, base+1, base+2)
		validTris = append(validTris, t)
	}
	g.tris = validTris
	if len(validTris) == 0 {
		return
	}
	tmp := &MeshBuffer{
		Positions: positions,
		Indices:   indices,
	}
	tmp.ComputeSmoothNormals(defaultSmoothCreaseAngleDeg)
	g.smoothNormals = tmp.SmoothNormals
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

func buildRoleMeshBufferFast(
	verts [][3]float32,
	g *parsedRoleGroup,
	nMat [9]float32,
	uniformScale bool,
	compID uint32,
	panelID *uint32,
) *MeshBuffer {
	tris := g.tris
	srcNormals := g.smoothNormals
	nTris := len(tris)
	if nTris == 0 {
		return &MeshBuffer{BBox: math3d.EmptyBBox3()}
	}

	positions := make([]float32, nTris*9)
	normals := make([]float32, nTris*9)
	smoothNormals := make([][3]float32, nTris*3)
	indices := make([]uint32, nTris*3)
	compIDs := make([]uint32, nTris)
	panelIDs := make([]uint32, nTris)

	n00, n01, n02 := nMat[0], nMat[1], nMat[2]
	n10, n11, n12 := nMat[3], nMat[4], nMat[5]
	n20, n21, n22 := nMat[6], nMat[7], nMat[8]

	minX, minY, minZ := float32(math.Inf(1)), float32(math.Inf(1)), float32(math.Inf(1))
	maxX, maxY, maxZ := float32(math.Inf(-1)), float32(math.Inf(-1)), float32(math.Inf(-1))
	pid := *panelID

	for ti, t := range tris {
		a, b, c := verts[t[0]], verts[t[1]], verts[t[2]]
		pBase := ti * 9
		positions[pBase] = a[0]
		positions[pBase+1] = a[1]
		positions[pBase+2] = a[2]
		positions[pBase+3] = b[0]
		positions[pBase+4] = b[1]
		positions[pBase+5] = b[2]
		positions[pBase+6] = c[0]
		positions[pBase+7] = c[1]
		positions[pBase+8] = c[2]

		for _, p := range [3][3]float32{a, b, c} {
			if p[0] < minX {
				minX = p[0]
			}
			if p[0] > maxX {
				maxX = p[0]
			}
			if p[1] < minY {
				minY = p[1]
			}
			if p[1] > maxY {
				maxY = p[1]
			}
			if p[2] < minZ {
				minZ = p[2]
			}
			if p[2] > maxZ {
				maxZ = p[2]
			}
		}

		cBase := ti * 3
		indices[cBase] = uint32(cBase)
		indices[cBase+1] = uint32(cBase + 1)
		indices[cBase+2] = uint32(cBase + 2)
		compIDs[ti] = compID
		panelIDs[ti] = pid
		pid++

		for k := range 3 {
			sn := srcNormals[cBase+k]
			nx := n00*sn[0] + n01*sn[1] + n02*sn[2]
			ny := n10*sn[0] + n11*sn[1] + n12*sn[2]
			nz := n20*sn[0] + n21*sn[1] + n22*sn[2]
			if !uniformScale {
				if l := float32(math.Sqrt(float64(nx*nx + ny*ny + nz*nz))); l > 1e-6 {
					invL := 1.0 / l
					nx *= invL
					ny *= invL
					nz *= invL
				}
			}
			smoothNormals[cBase+k] = [3]float32{nx, ny, nz}
			nb := pBase + k*3
			normals[nb] = nx
			normals[nb+1] = ny
			normals[nb+2] = nz
		}
	}
	*panelID = pid

	return &MeshBuffer{
		Positions:     positions,
		Normals:       normals,
		SmoothNormals: smoothNormals,
		Indices:       indices,
		ComponentID:   compIDs,
		PanelID:       panelIDs,
		BBox: math3d.BBox3{
			Min: math3d.Vec3{X: float64(minX), Y: float64(minY), Z: float64(minZ)},
			Max: math3d.Vec3{X: float64(maxX), Y: float64(maxY), Z: float64(maxZ)},
		},
	}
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
