// Package cycles provides a headless Blender 5.1+ Cycles PBR photorealistic
// renderer for Aperture 3D scenes, supporting multi-material aerospace meshes,
// studio/hangar/tarmac/X-Ray lighting rigs, and exact camera matching.
package cycles

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/livery"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
)

// Preset identifies a Cycles studio lighting and material environment.
type Preset string

const (
	PresetStudioDark     Preset = "studio_dark"
	PresetHangarDaylight Preset = "hangar_daylight"
	PresetTarmacSunset   Preset = "tarmac_sunset"
	PresetXRayCutaway    Preset = "xray_cutaway"
)

// Canonical Cycles PBR material group identifiers emitted in OBJ exports.
const (
	MatBrushedAl       = "mat_brushed_al"
	MatStealthRAM      = "mat_stealth_ram"
	MatTitaniumDark    = "mat_titanium_dark"
	MatInconelHot      = "mat_inconel_hot"
	MatGoldITOGlass    = "mat_gold_ito_glass"
	MatFuelAmber       = "mat_fuel_amber"
	MatEngineFan       = "mat_engine_fan"
	MatGearboxCast     = "mat_gearbox_cast"
	MatCockpitInterior = "mat_cockpit_interior"
	MatAvionicAnodized = "mat_avionic_anodized"
	MatGlassXRay       = "mat_glass_xray"
	MatNoseRadome      = "mat_nose_radome"
	MatClashCrimson    = "mat_clash_crimson"
)

const (
	defaultWidth   = 1280
	defaultHeight  = 720
	minDim         = 320
	maxDim         = 3840
	defaultSamples = 64
	minSamples     = 16
	maxSamples     = 512

	versionTimeout = 5 * time.Second
	deviceMarker   = "APERTURE_CYCLES_DEVICE="
)

// Sentinel errors returned by validation and rendering operations.
var (
	ErrBlenderNotFound = errors.New("cycles: blender executable not found in PATH")
	ErrEmptyScene      = errors.New("cycles: scene contains no finite triangles")
	ErrInvalidOptions  = errors.New("cycles: invalid render options")
)

// Options configures a headless Blender Cycles render invocation.
type Options struct {
	Width   int
	Height  int
	Samples int
	Camera  camera.State
	Preset  Preset
	Device  string // "auto", "hip", or "cpu"
	OutPath string // Optional destination PNG path; temp file used when empty
	Denoise bool
}

// DefaultOptions returns standard 1280x720 studio_dark Cycles render options
// with OpenImageDenoise enabled.
func DefaultOptions() Options {
	return Options{
		Width:   defaultWidth,
		Height:  defaultHeight,
		Samples: defaultSamples,
		Camera:  camera.DefaultIso(),
		Preset:  PresetStudioDark,
		Device:  "auto",
		Denoise: true,
	}
}

// Result holds the rendered image and execution metadata from RenderScene.
type Result struct {
	PNGPath        string
	Image          *image.RGBA
	DeviceUsed     string
	BlenderVersion string
	Duration       time.Duration
	TriangleCount  int
}

// Available locates the system blender binary and queries its version with a
// short timeout.
func Available() (binPath, version string, ok bool) {
	bin, err := exec.LookPath("blender")
	if err != nil {
		return "", "", false
	}

	ctx, cancel := context.WithTimeout(context.Background(), versionTimeout)
	defer cancel()

	out, err := exec.CommandContext(ctx, bin, "--version").Output()
	if err != nil {
		return "", "", false
	}

	for _, line := range strings.Split(string(out), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			return bin, trimmed, true
		}
	}
	return bin, "Blender", true
}

// ValidateOptions validates and normalizes render options, returning an error
// for invalid presets, unsupported devices, negative/oversized dimensions, or
// unsafe output paths.
func ValidateOptions(opts Options) (Options, error) {
	out := opts

	if out.Width < 0 || out.Height < 0 {
		return Options{}, fmt.Errorf("%w: negative dimensions %dx%d", ErrInvalidOptions, out.Width, out.Height)
	}
	if out.Width > maxDim || out.Height > maxDim {
		return Options{}, fmt.Errorf("%w: dimensions %dx%d exceed maximum %d", ErrInvalidOptions, out.Width, out.Height, maxDim)
	}
	if out.Width == 0 {
		out.Width = defaultWidth
	} else if out.Width < minDim {
		out.Width = minDim
	}
	if out.Height == 0 {
		out.Height = defaultHeight
	} else if out.Height < minDim {
		out.Height = minDim
	}

	if out.Samples < 0 {
		return Options{}, fmt.Errorf("%w: negative samples %d", ErrInvalidOptions, out.Samples)
	}
	if out.Samples == 0 {
		out.Samples = defaultSamples
	} else if out.Samples < minSamples {
		out.Samples = minSamples
	} else if out.Samples > maxSamples {
		out.Samples = maxSamples
	}

	if out.Preset == "" {
		out.Preset = PresetStudioDark
	}
	switch out.Preset {
	case PresetStudioDark, PresetHangarDaylight, PresetTarmacSunset, PresetXRayCutaway:
	default:
		return Options{}, fmt.Errorf("%w: unknown preset %q", ErrInvalidOptions, out.Preset)
	}

	dev := strings.ToLower(strings.TrimSpace(out.Device))
	if dev == "" {
		dev = "auto"
	}
	switch dev {
	case "auto", "hip", "cpu":
		out.Device = dev
	default:
		return Options{}, fmt.Errorf("%w: unknown device %q", ErrInvalidOptions, out.Device)
	}

	if out.OutPath != "" {
		cleanPath, err := validateOutPath(out.OutPath)
		if err != nil {
			return Options{}, err
		}
		out.OutPath = cleanPath
	}

	return out, nil
}

func validateOutPath(p string) (string, error) {
	if strings.ContainsAny(p, "\x00\r\n") {
		return "", fmt.Errorf("%w: output path contains control characters", ErrInvalidOptions)
	}
	slashed := filepath.ToSlash(p)
	for _, seg := range strings.Split(slashed, "/") {
		if seg == ".." {
			return "", fmt.Errorf("%w: output path traversal rejected: %q", ErrInvalidOptions, p)
		}
	}
	cleaned := filepath.Clean(p)
	if cleaned == "." || cleaned == string(filepath.Separator) {
		return "", fmt.Errorf("%w: output path must name a file: %q", ErrInvalidOptions, p)
	}
	if strings.ToLower(filepath.Ext(cleaned)) != ".png" {
		return "", fmt.Errorf("%w: output path must end in .png: %q", ErrInvalidOptions, p)
	}
	return cleaned, nil
}

type quantKey struct {
	x, y, z int64
}

type objMaterialGroup struct {
	verts [][3]float64
	index map[quantKey]int
	faces [][3]int
}

func newOBJMaterialGroup() *objMaterialGroup {
	return &objMaterialGroup{
		verts: make([][3]float64, 0, 256),
		index: make(map[quantKey]int, 256),
		faces: make([][3]int, 0, 256),
	}
}

func (g *objMaterialGroup) addTri(p0, p1, p2 math3d.Vec3) bool {
	if !vecFinite(p0) || !vecFinite(p1) || !vecFinite(p2) {
		return false
	}
	// Reject degenerate zero-area triangles.
	area2 := p1.Sub(p0).Cross(p2.Sub(p0)).Norm()
	if math.IsNaN(area2) || math.IsInf(area2, 0) || area2 < 1e-12 {
		return false
	}
	i0 := g.internVertex(p0)
	i1 := g.internVertex(p1)
	i2 := g.internVertex(p2)
	if i0 == i1 || i1 == i2 || i2 == i0 {
		return false
	}
	g.faces = append(g.faces, [3]int{i0, i1, i2})
	return true
}

func (g *objMaterialGroup) internVertex(p math3d.Vec3) int {
	const quantScale = 1e4 // 0.1 mm weld tolerance for smooth shading across shared edges
	k := quantKey{
		x: int64(math.Round(p.X * quantScale)),
		y: int64(math.Round(p.Y * quantScale)),
		z: int64(math.Round(p.Z * quantScale)),
	}
	if idx, ok := g.index[k]; ok {
		return idx
	}
	idx := len(g.verts)
	g.verts = append(g.verts, [3]float64{p.X, p.Y, p.Z})
	g.index[k] = idx
	return idx
}

func vecFinite(v math3d.Vec3) bool {
	return !math.IsNaN(v.X) && !math.IsInf(v.X, 0) &&
		!math.IsNaN(v.Y) && !math.IsInf(v.Y, 0) &&
		!math.IsNaN(v.Z) && !math.IsInf(v.Z, 0)
}

// ExportSceneOBJ writes sc (Primary, MovingParts, and HardwareParts) as a
// multi-material Wavefront OBJ with welded finite vertices in CAD coordinates
// (+X aft, +Y right, +Z up).
func ExportSceneOBJ(w io.Writer, sc *scene.Scene, xray bool) (triCount int, matNames []string, err error) {
	if w == nil {
		return 0, nil, fmt.Errorf("%w: nil writer", ErrInvalidOptions)
	}
	if sc == nil {
		return 0, nil, ErrEmptyScene
	}

	groups := make(map[string]*objMaterialGroup, 13)
	getGroup := func(mat string) *objMaterialGroup {
		g, ok := groups[mat]
		if !ok {
			g = newOBJMaterialGroup()
			groups[mat] = g
		}
		return g
	}

	failing := sc.ResolvedFailingComps()
	hasDedicatedCanopy := hasCanopyComponent(sc.CompNames)
	if sc.Primary != nil && sc.Primary.TriangleCount() > 0 {
		bbox := sc.Primary.BBox
		if bbox.IsEmpty() {
			bbox = computeMeshBBox(sc.Primary)
		}
		exportMeshBuffer(sc.Primary, func(triIdx int, p0, p1, p2 math3d.Vec3) string {
			var compID uint32
			if triIdx < len(sc.Primary.ComponentID) {
				compID = sc.Primary.ComponentID[triIdx]
			}
			if failing != nil && failing[compID] {
				return MatClashCrimson
			}
			compName := ""
			if sc.CompNames != nil {
				compName = sc.CompNames[compID]
			}
			centroid := p0.Add(p1).Add(p2).Scale(1.0 / 3.0)
			normal := p1.Sub(p0).Cross(p2.Sub(p0)).Normalized()
			return primaryMaterialForTri(sc.Livery, compName, centroid, normal, bbox, xray, hasDedicatedCanopy)
		}, getGroup)
	}

	for _, mp := range sc.MovingParts {
		if mp.Mesh == nil || mp.Mesh.TriangleCount() == 0 {
			continue
		}
		mat := movingPartMaterial(mp.Role, sc.Livery, xray)
		exportMeshBuffer(mp.Mesh, func(_ int, _, _, _ math3d.Vec3) string {
			return mat
		}, getGroup)
	}

	for _, hp := range sc.HardwareParts {
		if hp.Mesh == nil || hp.Mesh.TriangleCount() == 0 {
			continue
		}
		mat := hardwarePartMaterial(hp.Role)
		exportMeshBuffer(hp.Mesh, func(_ int, _, _, _ math3d.Vec3) string {
			return mat
		}, getGroup)
	}

	matNames = make([]string, 0, len(groups))
	for name, g := range groups {
		if len(g.faces) > 0 {
			matNames = append(matNames, name)
		}
	}
	sort.Strings(matNames)
	if len(matNames) == 0 {
		return 0, nil, ErrEmptyScene
	}

	bw := bufio.NewWriterSize(w, 64*1024)
	if _, err := bw.WriteString("# Aperture Cycles Studio Multi-Material OBJ (CAD meters: +X aft, +Y right, +Z up)\n"); err != nil {
		return 0, nil, fmt.Errorf("write obj header: %w", err)
	}

	vertOffset := 1
	for _, name := range matNames {
		g := groups[name]
		if _, err := fmt.Fprintf(bw, "o %s\nusemtl %s\ns 1\n", name, name); err != nil {
			return 0, nil, fmt.Errorf("write obj group %s: %w", name, err)
		}
		for _, v := range g.verts {
			if _, err := fmt.Fprintf(bw, "v %.6f %.6f %.6f\n", v[0], v[1], v[2]); err != nil {
				return 0, nil, fmt.Errorf("write obj vertex: %w", err)
			}
		}
		for _, f := range g.faces {
			if _, err := fmt.Fprintf(bw, "f %d %d %d\n", f[0]+vertOffset, f[1]+vertOffset, f[2]+vertOffset); err != nil {
				return 0, nil, fmt.Errorf("write obj face: %w", err)
			}
		}
		vertOffset += len(g.verts)
		triCount += len(g.faces)
	}

	if err := bw.Flush(); err != nil {
		return 0, nil, fmt.Errorf("flush obj: %w", err)
	}
	return triCount, matNames, nil
}

func exportMeshBuffer(
	mb *scene.MeshBuffer,
	matFn func(triIdx int, p0, p1, p2 math3d.Vec3) string,
	getGroup func(string) *objMaterialGroup,
) {
	nVerts := len(mb.Positions) / 3
	nTris := len(mb.Indices) / 3
	for t := 0; t < nTris; t++ {
		i0 := int(mb.Indices[t*3])
		i1 := int(mb.Indices[t*3+1])
		i2 := int(mb.Indices[t*3+2])
		if i0 >= nVerts || i1 >= nVerts || i2 >= nVerts {
			continue
		}
		p0 := math3d.Vec3{
			X: float64(mb.Positions[i0*3]),
			Y: float64(mb.Positions[i0*3+1]),
			Z: float64(mb.Positions[i0*3+2]),
		}
		p1 := math3d.Vec3{
			X: float64(mb.Positions[i1*3]),
			Y: float64(mb.Positions[i1*3+1]),
			Z: float64(mb.Positions[i1*3+2]),
		}
		p2 := math3d.Vec3{
			X: float64(mb.Positions[i2*3]),
			Y: float64(mb.Positions[i2*3+1]),
			Z: float64(mb.Positions[i2*3+2]),
		}
		mat := matFn(t, p0, p1, p2)
		getGroup(mat).addTri(p0, p1, p2)
	}
}

func hasCanopyComponent(compNames map[uint32]string) bool {
	for _, name := range compNames {
		if livery.NormalizeComponentRole(name) == "canopy" {
			return true
		}
		low := strings.ToLower(name)
		if strings.Contains(low, "canopy") || strings.Contains(low, "cockpit") {
			return true
		}
	}
	return false
}

func primaryMaterialForTri(
	liv *livery.LiverySpec,
	compName string,
	posCAD, normalCAD math3d.Vec3,
	bbox math3d.BBox3,
	xray bool,
	hasDedicatedCanopy bool,
) string {
	role := livery.NormalizeComponentRole(compName)
	if role == "fuselage" && !bbox.IsEmpty() {
		acLen := bbox.Max.X - bbox.Min.X
		acH := bbox.Max.Z - bbox.Min.Z
		if acLen > 1e-3 {
			xFrac := (posCAD.X - bbox.Min.X) / acLen
			zFrac := 0.5
			if acH > 1e-3 {
				zFrac = (posCAD.Z - bbox.Min.Z) / acH
			}
			isDorsalCanopy := !hasDedicatedCanopy && xFrac >= 0.18 && xFrac <= 0.36 &&
				normalCAD.Z > 0.35 && zFrac > 0.52 && math.Abs(posCAD.Y) < 0.75
			switch {
			case xFrac < 0.13:
				role = "radome"
			case isDorsalCanopy:
				role = "canopy"
			case xFrac > 0.88:
				role = "aft_deck"
			}
		}
	}

	if role == "canopy" {
		return MatGoldITOGlass
	}
	if xray {
		return MatGlassXRay
	}

	switch role {
	case "radome":
		return MatNoseRadome
	case "aft_deck":
		return MatTitaniumDark
	}

	if liv != nil {
		matSpec := livery.ResolveMaterial(liv, compName, posCAD, normalCAD, bbox)
		id := strings.ToLower(matSpec.ID)
		switch {
		case strings.Contains(id, "ito") || strings.Contains(id, "canopy"):
			return MatGoldITOGlass
		case strings.Contains(id, "radome") || strings.Contains(id, "quartz"):
			return MatNoseRadome
		case strings.Contains(id, "inconel"):
			return MatInconelHot
		case strings.Contains(id, "ti_") || strings.Contains(id, "titanium"):
			return MatTitaniumDark
		case strings.Contains(id, "ram") || strings.Contains(id, "have_glass") ||
			strings.Contains(id, "stealth") || strings.Contains(id, "ghost") ||
			strings.Contains(id, "cfrp"):
			return MatStealthRAM
		}
	}
	return MatBrushedAl
}

func movingPartMaterial(role string, liv *livery.LiverySpec, xray bool) string {
	r := strings.ToLower(strings.TrimSpace(role))
	switch {
	case strings.Contains(r, "clash"):
		return MatClashCrimson
	case strings.Contains(r, "canopy"):
		return MatGoldITOGlass
	case strings.Contains(r, "cockpit") || strings.Contains(r, "seat") || strings.Contains(r, "interior"):
		return MatCockpitInterior
	case strings.Contains(r, "nozzle") || strings.Contains(r, "tvc") || strings.Contains(r, "exhaust"):
		return MatInconelHot
	case strings.Contains(r, "gear") || strings.Contains(r, "strut") || strings.Contains(r, "wheel"):
		return MatTitaniumDark
	case xray:
		return MatGlassXRay
	case liv != nil && (strings.Contains(strings.ToLower(liv.ID), "have_glass") ||
		strings.Contains(strings.ToLower(liv.ID), "raptor") ||
		strings.Contains(strings.ToLower(liv.ID), "ghost")):
		return MatStealthRAM
	default:
		return MatBrushedAl
	}
}

func hardwarePartMaterial(role string) string {
	r := strings.ToLower(strings.TrimSpace(role))
	switch {
	case strings.Contains(r, "clash"):
		return MatClashCrimson
	case strings.Contains(r, "fan") || strings.Contains(r, "spinner"):
		return MatEngineFan
	case strings.Contains(r, "gearbox"):
		return MatGearboxCast
	case strings.Contains(r, "hot") || strings.Contains(r, "nozzle"):
		return MatInconelHot
	case strings.Contains(r, "fuel"):
		return MatFuelAmber
	case strings.Contains(r, "cockpit") || strings.Contains(r, "seat"):
		return MatCockpitInterior
	case strings.Contains(r, "avionic") || strings.Contains(r, "radar"):
		return MatAvionicAnodized
	case strings.Contains(r, "engine") || strings.Contains(r, "duct") || strings.Contains(r, "gear"):
		return MatTitaniumDark
	case strings.Contains(r, "open_valve"):
		return MatInconelHot
	case strings.Contains(r, "open_pipe") || strings.Contains(r, "open_bearing") || strings.Contains(r, "open_thermal") || strings.Contains(r, "structural_frame"):
		return MatBrushedAl
	case strings.Contains(r, "fastener"):
		return MatFuelAmber
	case strings.Contains(r, "open_sensor") || strings.Contains(r, "np_board"):
		return MatTitaniumDark
	case strings.Contains(r, "open_pump") || strings.Contains(r, "open_connector") || strings.Contains(r, "actuator_eha"):
		return MatAvionicAnodized
	case strings.Contains(r, "weapon") || strings.Contains(r, "pylon"):
		return MatBrushedAl
	default:
		return MatAvionicAnodized
	}
}

// sceneBounds computes the combined finite bounding box across Primary,
// MovingParts, and HardwareParts.
func sceneBounds(sc *scene.Scene) math3d.BBox3 {
	b := math3d.EmptyBBox3()
	expandMesh := func(mb *scene.MeshBuffer) {
		if mb == nil {
			return
		}
		if !mb.BBox.IsEmpty() && vecFinite(mb.BBox.Min) && vecFinite(mb.BBox.Max) {
			b.Expand(mb.BBox.Min)
			b.Expand(mb.BBox.Max)
			return
		}
		mbBBox := computeMeshBBox(mb)
		if !mbBBox.IsEmpty() {
			b.Expand(mbBBox.Min)
			b.Expand(mbBBox.Max)
		}
	}
	if sc == nil {
		return b
	}
	expandMesh(sc.Primary)
	for _, mp := range sc.MovingParts {
		expandMesh(mp.Mesh)
	}
	for _, hp := range sc.HardwareParts {
		expandMesh(hp.Mesh)
	}
	return b
}

func computeMeshBBox(mb *scene.MeshBuffer) math3d.BBox3 {
	b := math3d.EmptyBBox3()
	if mb == nil {
		return b
	}
	for i := 0; i+2 < len(mb.Positions); i += 3 {
		v := math3d.Vec3{
			X: float64(mb.Positions[i]),
			Y: float64(mb.Positions[i+1]),
			Z: float64(mb.Positions[i+2]),
		}
		if vecFinite(v) {
			b.Expand(v)
		}
	}
	return b
}

// CameraParams holds exact world-space camera basis and projection parameters
// transferred to Blender so Cycles frames the scene identically to Aperture.
type CameraParams struct {
	Eye        math3d.Vec3
	Target     math3d.Vec3
	Right      math3d.Vec3
	Up         math3d.Vec3
	Forward    math3d.Vec3
	FOVDeg     float64
	OrthoHalfH float64
	Near       float64
	Far        float64
	IsOrtho    bool
}

// ResolveCamera computes the exact camera parameters matching Aperture's
// camera.State, auto-fitting to bbox when the provided camera has zero distance.
func ResolveCamera(cam camera.State, bbox math3d.BBox3, width, height int) CameraParams {
	if cam.Distance <= 0 && cam.OrthoHalfH <= 0 {
		cam = camera.DefaultIso()
		if !bbox.IsEmpty() {
			aspect := float64(width) / float64(max(height, 1))
			cam.FitBBoxAspect(bbox, aspect)
		}
	}
	if cam.FOVDeg <= 1.0 {
		cam.FOVDeg = 38.0
	}
	if cam.OrthoHalfH <= 0 {
		cam.OrthoHalfH = 8.0
	}
	near := cam.Near
	if near <= 0 {
		near = 0.05
	}
	far := cam.Far
	if far <= near+1.0 {
		far = 5000.0
	}
	right, up, fwd := cam.Basis()
	return CameraParams{
		Eye:        cam.Eye(),
		Target:     cam.Target,
		Right:      right,
		Up:         up,
		Forward:    fwd,
		FOVDeg:     cam.FOVDeg,
		OrthoHalfH: cam.OrthoHalfH,
		Near:       near,
		Far:        far,
		IsOrtho:    cam.Proj == camera.Orthographic,
	}
}

// RenderScene exports sc to a multi-material OBJ, invokes Blender 5.1+ Cycles
// in headless background mode, and returns the decoded RGBA image and metadata.
func RenderScene(ctx context.Context, sc *scene.Scene, opts Options) (*Result, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("cycles: %w", err)
	}
	if sc == nil {
		return nil, ErrEmptyScene
	}
	norm, err := ValidateOptions(opts)
	if err != nil {
		return nil, err
	}

	bin, version, ok := Available()
	if !ok {
		return nil, ErrBlenderNotFound
	}

	workDir, err := os.MkdirTemp("", "aperture-cycles-*")
	if err != nil {
		return nil, fmt.Errorf("cycles: create temp dir: %w", err)
	}
	defer func() {
		_ = os.RemoveAll(workDir)
	}()

	objPath := filepath.Join(workDir, "scene.obj")
	objFile, err := os.Create(objPath)
	if err != nil {
		return nil, fmt.Errorf("cycles: create obj file: %w", err)
	}
	xray := norm.Preset == PresetXRayCutaway
	triCount, _, exportErr := ExportSceneOBJ(objFile, sc, xray)
	closeErr := objFile.Close()
	if exportErr != nil {
		return nil, exportErr
	}
	if closeErr != nil {
		return nil, fmt.Errorf("cycles: close obj file: %w", closeErr)
	}

	outPath := norm.OutPath
	createdTempOut := false
	if outPath == "" {
		tmpPNG, err := os.CreateTemp("", "aperture-cycles-render-*.png")
		if err != nil {
			return nil, fmt.Errorf("cycles: create output png: %w", err)
		}
		outPath = tmpPNG.Name()
		createdTempOut = true
		if err := tmpPNG.Close(); err != nil {
			_ = os.Remove(outPath)
			return nil, fmt.Errorf("cycles: close temp png: %w", err)
		}
	} else {
		if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
			return nil, fmt.Errorf("cycles: create output dir: %w", err)
		}
	}
	cleanupTempOut := func() {
		if createdTempOut {
			_ = os.Remove(outPath)
		}
	}

	bbox := sceneBounds(sc)
	camParams := ResolveCamera(norm.Camera, bbox, norm.Width, norm.Height)
	scriptSrc := buildBlenderScript(scriptConfig{
		OBJPath: objPath,
		OutPath: outPath,
		Width:   norm.Width,
		Height:  norm.Height,
		Samples: norm.Samples,
		Preset:  norm.Preset,
		Device:  norm.Device,
		Denoise: norm.Denoise,
		Camera:  camParams,
		BBox:    bbox,
	})

	scriptPath := filepath.Join(workDir, "render_cycles.py")
	if err := os.WriteFile(scriptPath, []byte(scriptSrc), 0o600); err != nil {
		cleanupTempOut()
		return nil, fmt.Errorf("cycles: write blender script: %w", err)
	}

	start := time.Now()
	cmd := exec.CommandContext(
		ctx,
		bin,
		"--background",
		"--factory-startup",
		"--python", scriptPath,
	)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		cleanupTempOut()
		tail := lastLines(stderr.String(), 12)
		if tail == "" {
			tail = lastLines(stdout.String(), 12)
		}
		return nil, fmt.Errorf("cycles: blender failed: %w (output: %s)", err, tail)
	}
	elapsed := time.Since(start)

	img, err := decodePNGToRGBA(outPath)
	if err != nil {
		cleanupTempOut()
		return nil, fmt.Errorf("cycles: decode rendered png %q: %w", outPath, err)
	}

	deviceUsed := parseDeviceUsed(stdout.String())
	return &Result{
		PNGPath:        outPath,
		Image:          img,
		DeviceUsed:     deviceUsed,
		BlenderVersion: version,
		Duration:       elapsed,
		TriangleCount:  triCount,
	}, nil
}

func decodePNGToRGBA(path string) (*image.RGBA, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = f.Close()
	}()

	src, err := png.Decode(f)
	if err != nil {
		return nil, err
	}
	if rgba, ok := src.(*image.RGBA); ok {
		return rgba, nil
	}
	bounds := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
	draw.Draw(dst, dst.Bounds(), src, bounds.Min, draw.Src)
	return dst, nil
}

func parseDeviceUsed(stdout string) string {
	for _, line := range strings.Split(stdout, "\n") {
		if idx := strings.Index(line, deviceMarker); idx >= 0 {
			val := strings.TrimSpace(line[idx+len(deviceMarker):])
			if val != "" {
				return val
			}
		}
	}
	return "CPU"
}

func lastLines(s string, maxLines int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) <= maxLines {
		return strings.Join(lines, " | ")
	}
	return strings.Join(lines[len(lines)-maxLines:], " | ")
}
