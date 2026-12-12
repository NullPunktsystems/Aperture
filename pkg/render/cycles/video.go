package cycles

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/livery"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/colab"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
)

// VideoBackend identifies where a 360-degree articulated showcase video is rendered.
type VideoBackend string

const (
	VideoBackendCycles VideoBackend = "cycles" // Local headless Blender Cycles GPU/CPU
	VideoBackendColab  VideoBackend = "colab"  // Google Colab NVIDIA GPU (T4/L4/A100/H100) Blender Cycles
	VideoBackendBundle VideoBackend = "bundle" // Export self-contained bundle + render_video.py without invoking Blender
)

// Choreography selects the camera motion and control-surface animation sequence.
type Choreography string

const (
	ChoreographyShowcase360  Choreography = "showcase_360"  // Full 360° orbit + multi-axis control-surface dance
	ChoreographyControlSweep Choreography = "control_sweep" // Sequential control check (flaps -> slats -> roll -> pitch -> yaw)
	ChoreographyTurntable360 Choreography = "turntable_360" // Clean 360° studio turntable in parked droop
)

const (
	defaultVideoWidth    = 1920
	defaultVideoHeight   = 1080
	defaultVideoFPS      = 30
	defaultVideoDuration = 8.0
	defaultVideoSamples  = 48
	minVideoFPS          = 12
	maxVideoFPS          = 60
	minVideoDurationSec  = 2.0
	maxVideoDurationSec  = 30.0
)

// VideoOptions configures an articulated 360-degree showcase video render.
type VideoOptions struct {
	Width        int
	Height       int
	FPS          int
	DurationSec  float64
	Samples      int
	Preset       Preset
	Backend      VideoBackend
	ColabGPU     colab.GPU
	Device       string // "auto", "optix", "cuda", "hip", "cpu"
	Choreography Choreography
	OutPath      string // Destination .mp4 path (or directory when Backend == VideoBackendBundle)
	Denoise      bool
	IncludeGear  bool // Keep landing gear hardware visible during video
	OnProgress   func(frame, total int, stage string)
}

// DefaultVideoOptions returns 1080p 30fps 8s showcase_360 studio_dark options.
func DefaultVideoOptions() VideoOptions {
	return VideoOptions{
		Width:        defaultVideoWidth,
		Height:       defaultVideoHeight,
		FPS:          defaultVideoFPS,
		DurationSec:  defaultVideoDuration,
		Samples:      defaultVideoSamples,
		Preset:       PresetStudioDark,
		Backend:      VideoBackendColab,
		ColabGPU:     colab.GPUL4,
		Device:       "auto",
		Choreography: ChoreographyShowcase360,
		Denoise:      true,
		IncludeGear:  false,
	}
}

// ValidateVideoOptions validates and normalizes video render options.
func ValidateVideoOptions(opts VideoOptions) (VideoOptions, error) {
	out := opts
	if out.Width < 0 || out.Height < 0 {
		return VideoOptions{}, fmt.Errorf("%w: negative video dimensions %dx%d", ErrInvalidOptions, out.Width, out.Height)
	}
	if out.Width > maxDim || out.Height > maxDim {
		return VideoOptions{}, fmt.Errorf("%w: video dimensions %dx%d exceed max %d", ErrInvalidOptions, out.Width, out.Height, maxDim)
	}
	if out.Width == 0 {
		out.Width = defaultVideoWidth
	} else if out.Width < minDim {
		out.Width = minDim
	}
	if out.Height == 0 {
		out.Height = defaultVideoHeight
	} else if out.Height < minDim {
		out.Height = minDim
	}
	// libx264 yuv420p requires even width and height.
	out.Width &^= 1
	out.Height &^= 1

	if out.FPS == 0 {
		out.FPS = defaultVideoFPS
	}
	if out.FPS < minVideoFPS || out.FPS > maxVideoFPS {
		return VideoOptions{}, fmt.Errorf("%w: fps %d outside [%d,%d]", ErrInvalidOptions, out.FPS, minVideoFPS, maxVideoFPS)
	}

	if out.DurationSec == 0 {
		out.DurationSec = defaultVideoDuration
	}
	if math.IsNaN(out.DurationSec) || math.IsInf(out.DurationSec, 0) ||
		out.DurationSec < minVideoDurationSec || out.DurationSec > maxVideoDurationSec {
		return VideoOptions{}, fmt.Errorf("%w: duration %.2fs outside [%.1f,%.1f]", ErrInvalidOptions, out.DurationSec, minVideoDurationSec, maxVideoDurationSec)
	}

	if out.Samples == 0 {
		out.Samples = defaultVideoSamples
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
		return VideoOptions{}, fmt.Errorf("%w: unknown preset %q", ErrInvalidOptions, out.Preset)
	}

	if out.Backend == "" {
		out.Backend = VideoBackendColab
	}
	switch out.Backend {
	case VideoBackendCycles, VideoBackendColab, VideoBackendBundle:
	default:
		return VideoOptions{}, fmt.Errorf("%w: unknown video backend %q", ErrInvalidOptions, out.Backend)
	}

	if out.Backend == VideoBackendColab {
		if out.ColabGPU == "" {
			out.ColabGPU = colab.GPUL4
		}
		if err := colab.ValidateGPU(out.ColabGPU); err != nil {
			return VideoOptions{}, fmt.Errorf("%w: %v", ErrInvalidOptions, err)
		}
	}

	if out.Choreography == "" {
		out.Choreography = ChoreographyShowcase360
	}
	switch out.Choreography {
	case ChoreographyShowcase360, ChoreographyControlSweep, ChoreographyTurntable360:
	default:
		return VideoOptions{}, fmt.Errorf("%w: unknown choreography %q", ErrInvalidOptions, out.Choreography)
	}

	dev := strings.ToLower(strings.TrimSpace(out.Device))
	if dev == "" {
		dev = "auto"
	}
	switch dev {
	case "auto", "optix", "cuda", "hip", "cpu":
		out.Device = dev
	default:
		return VideoOptions{}, fmt.Errorf("%w: unknown video device %q", ErrInvalidOptions, out.Device)
	}

	if out.OutPath != "" {
		cleaned, err := validateVideoOutPath(out.OutPath, out.Backend == VideoBackendBundle)
		if err != nil {
			return VideoOptions{}, err
		}
		out.OutPath = cleaned
	}

	return out, nil
}

func validateVideoOutPath(p string, allowDir bool) (string, error) {
	if strings.ContainsAny(p, "\x00\r\n") {
		return "", fmt.Errorf("%w: output path contains control characters", ErrInvalidOptions)
	}
	for _, seg := range strings.Split(filepath.ToSlash(p), "/") {
		if seg == ".." {
			return "", fmt.Errorf("%w: output path traversal rejected: %q", ErrInvalidOptions, p)
		}
	}
	cleaned := filepath.Clean(p)
	if cleaned == "." || cleaned == string(filepath.Separator) {
		return "", fmt.Errorf("%w: invalid output path %q", ErrInvalidOptions, p)
	}
	if !allowDir && strings.ToLower(filepath.Ext(cleaned)) != ".mp4" {
		return "", fmt.Errorf("%w: video output path must end in .mp4: %q", ErrInvalidOptions, p)
	}
	return cleaned, nil
}

// ShowcaseFrameState holds the exact camera orbit coordinates and live
// aerodynamic control-surface deflections at normalized timeline position tNorm in [0, 1).
type ShowcaseFrameState struct {
	YawDeg   float64
	PitchDeg float64
	ZoomMult float64 // Distance multiplier relative to auto-fitted bounding-box radius
	Controls scene.ControlDeflections
}

// smoothPulse returns a smooth C^1 raised-cosine pulse in [0, 1] over [t0, t1].
func smoothPulse(t, t0, t1 float64) float64 {
	if t <= t0 || t >= t1 || t1 <= t0 {
		return 0
	}
	u := (t - t0) / (t1 - t0)
	return 0.5 * (1.0 - math.Cos(2.0*math.Pi*u))
}

// smoothWave returns a smooth signed sine cycle over [t0, t1] with gentle endpoints.
func smoothWave(t, t0, t1, cycles float64) float64 {
	if t <= t0 || t >= t1 || t1 <= t0 {
		return 0
	}
	u := (t - t0) / (t1 - t0)
	env := math.Sin(math.Pi * u)
	return env * math.Sin(2.0*math.Pi*cycles*u)
}

// EvaluateShowcaseFrame evaluates the camera orbit and full multi-axis control-surface
// choreography at normalized time tNorm in [0, 1).
func EvaluateShowcaseFrame(tNorm float64, mode Choreography) ShowcaseFrameState {
	t := tNorm - math.Floor(tNorm)
	if t < 0 {
		t += 1.0
	}

	// Seamless 360-degree orbit starting at hero front-right 3/4 view (nose & canopy forward).
	yaw := 142.0 + 360.0*t

	switch mode {
	case ChoreographyTurntable360:
		return ShowcaseFrameState{
			YawDeg:   yaw,
			PitchDeg: 18.0 + 5.0*math.Sin(2.0*math.Pi*t),
			ZoomMult: 1.0,
			Controls: scene.ControlDeflections{
				FlapDeg: 3.0,
				SlatDeg: 1.5,
			},
		}

	case ChoreographyControlSweep:
		// Slow-motion sequential showcase of every axis while orbiting 360 degrees.
		pitch := 20.0 + 10.0*math.Sin(2.0*math.Pi*t)
		return ShowcaseFrameState{
			YawDeg:   yaw,
			PitchDeg: pitch,
			ZoomMult: 0.96,
			Controls: scene.ControlDeflections{
				FlapDeg:       35.0*smoothPulse(t, 0.02, 0.28) - 10.0*smoothPulse(t, 0.24, 0.36),
				SlatDeg:       24.0 * smoothPulse(t, 0.04, 0.30),
				AileronDeg:    28.0 * smoothWave(t, 0.28, 0.56, 1.5),
				ElevatorDeg:   24.0 * smoothWave(t, 0.50, 0.78, 1.5),
				RudderDeg:     28.0 * smoothWave(t, 0.62, 0.90, 1.5),
				SpeedbrakeDeg: 52.0 * smoothPulse(t, 0.38, 0.68),
			},
		}

	default: // ChoreographyShowcase360
		// Cinematic elevation sweep: climbs over the diamond joined-wing planform,
		// drops low around the aft nozzles & ventral DSI intakes, returns seamlessly.
		pitch := 17.5 + 13.5*math.Sin(2.0*math.Pi*t) - 4.0*math.Sin(4.0*math.Pi*t)
		zoom := 0.96 - 0.06*math.Sin(2.0*math.Pi*t+0.4)

		// Bold, overlapping multi-axis articulation so flaps, slats, differential ailerons,
		// aft joined-wing elevators, and twin V-tail ruddervators are visibly flexing from
		// every quadrant of the 360-degree turn, ending smoothly back at neutral.
		flap := 35.0*smoothPulse(t, 0.03, 0.36) - 10.0*smoothPulse(t, 0.34, 0.52) + 30.0*smoothPulse(t, 0.58, 0.90)
		slat := 24.0*smoothPulse(t, 0.05, 0.38) + 22.0*smoothPulse(t, 0.56, 0.90)
		aileron := 27.0*smoothWave(t, 0.10, 0.58, 2.0) + 25.0*smoothWave(t, 0.54, 0.94, 2.0)
		elevator := 24.0*smoothWave(t, 0.18, 0.64, 2.0) + 23.0*smoothWave(t, 0.60, 0.95, 1.0)
		rudder := 28.0*smoothWave(t, 0.26, 0.76, 2.0) + 24.0*smoothWave(t, 0.72, 0.96, 1.0)
		speedbrake := 52.0 * smoothPulse(t, 0.34, 0.72)

		return ShowcaseFrameState{
			YawDeg:   yaw,
			PitchDeg: pitch,
			ZoomMult: zoom,
			Controls: scene.ControlDeflections{
				FlapDeg:       flap,
				SlatDeg:       slat,
				AileronDeg:    aileron,
				ElevatorDeg:   elevator,
				RudderDeg:     rudder,
				SpeedbrakeDeg: speedbrake,
			},
		}
	}
}

// VideoManifest is serialized as video_manifest.json inside the exported animation bundle
// and consumed directly by render_video.py on either local Blender or Google Colab GPU.
type VideoManifest struct {
	AircraftName string                 `json:"aircraft_name"`
	OBJFile      string                 `json:"obj_file"`
	OutMP4       string                 `json:"out_mp4"`
	Width        int                    `json:"width"`
	Height       int                    `json:"height"`
	FPS          int                    `json:"fps"`
	Samples      int                    `json:"samples"`
	Preset       string                 `json:"preset"`
	Device       string                 `json:"device"`
	Denoise      bool                   `json:"denoise"`
	Choreography string                 `json:"choreography"`
	BBoxMin      [3]float64             `json:"bbox_min"`
	BBoxMax      [3]float64             `json:"bbox_max"`
	Surfaces     []VideoSurfaceManifest `json:"surfaces"`
	Decals       []VideoDecalManifest   `json:"decals"`
	Frames       []VideoFrameManifest   `json:"frames"`
}

// VideoSurfaceManifest describes one articulated control surface OBJ object and its 3D hinge.
type VideoSurfaceManifest struct {
	ObjectName  string     `json:"object_name"`
	Material    string     `json:"material"`
	Kind        string     `json:"kind"`
	Side        float64    `json:"side"`
	HingeOrigin [3]float64 `json:"hinge_origin"`
	HingeAxis   [3]float64 `json:"hinge_axis"`
}

// VideoDecalManifest describes a world-projected PNG livery emblem bundled into decals/.
type VideoDecalManifest struct {
	ID          string     `json:"id"`
	ImageFile   string     `json:"image_file"`
	Surface     string     `json:"surface"`
	AnchorCAD   [3]float64 `json:"anchor_cad"`
	SizeM       [2]float64 `json:"size_m"`
	RotationDeg float64    `json:"rotation_deg"`
	MirrorLR    bool       `json:"mirror_lr"`
	Opacity     float64    `json:"opacity"`
}

// VideoFrameManifest stores exact camera basis and surface hinge angles for one frame.
type VideoFrameManifest struct {
	Index            int                `json:"index"`
	Eye              [3]float64         `json:"eye"`
	Right            [3]float64         `json:"right"`
	Up               [3]float64         `json:"up"`
	Forward          [3]float64         `json:"forward"`
	FOVDeg           float64            `json:"fov_deg"`
	SurfaceAnglesDeg map[string]float64 `json:"surface_angles_deg"`
}

// VideoBundleInfo summarizes an exported self-contained video animation bundle.
type VideoBundleInfo struct {
	Dir           string
	OBJPath       string
	ManifestPath  string
	ScriptPath    string
	FrameCount    int
	SurfaceCount  int
	DecalCount    int
	TriangleCount int
}

// VideoResult summarizes a completed MP4 showcase render.
type VideoResult struct {
	MP4Path       string
	BundleDir     string
	Backend       VideoBackend
	DeviceUsed    string
	FrameCount    int
	SurfaceCount  int
	TriangleCount int
	Duration      time.Duration
}

// ExportVideoBundle exports an aircraft model, optional hardware layout, and livery
// decals into a self-contained Blender Cycles articulated animation directory.
func ExportVideoBundle(
	dir string,
	m *model.AircraftModel,
	hw *hardware.HardwareLayout,
	liv *livery.LiverySpec,
	opts VideoOptions,
) (*VideoBundleInfo, error) {
	if m == nil {
		return nil, ErrEmptyScene
	}
	norm, err := ValidateVideoOptions(opts)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("cycles video: create bundle dir: %w", err)
	}

	rig := scene.BuildArticulatedAircraftRig(m)
	if rig == nil {
		return nil, ErrEmptyScene
	}

	// Build hardware parts (engines, nozzles, cockpit seat, radar, ducts, optional landing gear).
	var hwParts []scene.MovingPartMesh
	if hw != nil && len(hw.Items) > 0 {
		filtered := filterVideoHardwareLayout(hw, norm.IncludeGear)
		hwParts = scene.BuildHardwareParts(filtered, nil)
	}
	bbox := rig.BBox
	for _, hp := range hwParts {
		if hp.Mesh != nil && !hp.Mesh.BBox.IsEmpty() {
			if bbox.IsEmpty() {
				bbox = hp.Mesh.BBox
			} else {
				bbox.Expand(hp.Mesh.BBox.Min)
				bbox.Expand(hp.Mesh.BBox.Max)
			}
		}
	}
	rig.BBox = bbox
	if rig.Static.TriangleCount() == 0 && len(rig.Surfaces) == 0 && len(hwParts) == 0 {
		return nil, ErrEmptyScene
	}

	// Export multi-material static airframe + hardware + independently named articulated surfaces.
	objName := "airframe.obj"
	objPath := filepath.Join(dir, objName)
	xray := norm.Preset == PresetXRayCutaway
	triCount, surfManifests, err := exportArticulatedOBJ(objPath, rig, hwParts, liv, xray)
	if err != nil {
		return nil, fmt.Errorf("cycles video: export articulated obj: %w", err)
	}

	// Export livery PNG decals into decals/.
	decalManifests, err := exportVideoDecals(dir, liv)
	if err != nil {
		return nil, fmt.Errorf("cycles video: export decals: %w", err)
	}

	// Compute frame-by-frame camera matrices and exact control-surface rotation angles.
	frameCount := int(math.Round(norm.DurationSec * float64(norm.FPS)))
	if frameCount < 2 {
		frameCount = 2
	}
	aspect := float64(norm.Width) / float64(max(norm.Height, 1))
	baseCam := camera.DefaultIso()
	baseCam.FOVDeg = 32.0
	baseCam.FitBBoxAspect(rig.BBox, aspect)
	baseDist := baseCam.Distance * 0.72

	frames := make([]VideoFrameManifest, frameCount)
	for i := 0; i < frameCount; i++ {
		tNorm := float64(i) / float64(frameCount)
		st := EvaluateShowcaseFrame(tNorm, norm.Choreography)

		cam := baseCam
		cam.YawRad = st.YawDeg * math.Pi / 180.0
		cam.PitchRad = st.PitchDeg * math.Pi / 180.0
		cam.Distance = baseDist * st.ZoomMult
		right, up, fwd := cam.Basis()
		eye := cam.Eye()

		angles := make(map[string]float64, len(rig.Surfaces))
		for _, s := range rig.Surfaces {
			angles[s.Name] = math.Round(s.SignedRotationDeg(st.Controls)*1000.0) / 1000.0
		}

		frames[i] = VideoFrameManifest{
			Index:            i,
			Eye:              [3]float64{eye.X, eye.Y, eye.Z},
			Right:            [3]float64{right.X, right.Y, right.Z},
			Up:               [3]float64{up.X, up.Y, up.Z},
			Forward:          [3]float64{fwd.X, fwd.Y, fwd.Z},
			FOVDeg:           cam.FOVDeg,
			SurfaceAnglesDeg: angles,
		}
	}

	acName := strings.TrimSpace(m.Meta.Name)
	if acName == "" {
		acName = "Aperture Aircraft"
	}

	outMP4 := "showcase.mp4"
	if norm.Backend == VideoBackendCycles && norm.OutPath != "" {
		outMP4 = norm.OutPath
	}

	manifest := VideoManifest{
		AircraftName: acName,
		OBJFile:      objName,
		OutMP4:       outMP4,
		Width:        norm.Width,
		Height:       norm.Height,
		FPS:          norm.FPS,
		Samples:      norm.Samples,
		Preset:       string(norm.Preset),
		Device:       norm.Device,
		Denoise:      norm.Denoise,
		Choreography: string(norm.Choreography),
		BBoxMin:      [3]float64{rig.BBox.Min.X, rig.BBox.Min.Y, rig.BBox.Min.Z},
		BBoxMax:      [3]float64{rig.BBox.Max.X, rig.BBox.Max.Y, rig.BBox.Max.Z},
		Surfaces:     surfManifests,
		Decals:       decalManifests,
		Frames:       frames,
	}

	manifestPath := filepath.Join(dir, "video_manifest.json")
	rawManifest, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("cycles video: marshal manifest: %w", err)
	}
	if err := os.WriteFile(manifestPath, rawManifest, 0o600); err != nil {
		return nil, fmt.Errorf("cycles video: write manifest: %w", err)
	}

	scriptPath := filepath.Join(dir, "render_video.py")
	if err := os.WriteFile(scriptPath, []byte(buildVideoBlenderScript()), 0o600); err != nil {
		return nil, fmt.Errorf("cycles video: write blender video script: %w", err)
	}

	return &VideoBundleInfo{
		Dir:           dir,
		OBJPath:       objPath,
		ManifestPath:  manifestPath,
		ScriptPath:    scriptPath,
		FrameCount:    frameCount,
		SurfaceCount:  len(surfManifests),
		DecalCount:    len(decalManifests),
		TriangleCount: triCount,
	}, nil
}

func filterVideoHardwareLayout(hw *hardware.HardwareLayout, includeGear bool) *hardware.HardwareLayout {
	if hw == nil {
		return nil
	}
	items := make([]hardware.HardwareItem, 0, len(hw.Items))
	for _, it := range hw.Items {
		catID := strings.ToLower(it.CatalogID)
		if !includeGear && (it.Category == hardware.CategoryGear || strings.Contains(catID, "gear")) {
			continue
		}
		items = append(items, it)
	}
	return &hardware.HardwareLayout{Items: items}
}

func exportVideoDecals(dir string, liv *livery.LiverySpec) ([]VideoDecalManifest, error) {
	if liv == nil || len(liv.Decals) == 0 {
		return []VideoDecalManifest{}, nil
	}
	decalDir := filepath.Join(dir, "decals")
	out := make([]VideoDecalManifest, 0, len(liv.Decals))
	for i, d := range liv.Decals {
		raw := d.CustomPNG
		if len(raw) == 0 {
			continue
		}
		if err := os.MkdirAll(decalDir, 0o755); err != nil {
			return nil, err
		}
		relName := filepath.ToSlash(filepath.Join("decals", fmt.Sprintf("decal_%02d.png", i)))
		if err := os.WriteFile(filepath.Join(dir, relName), raw, 0o600); err != nil {
			return nil, err
		}
		op := float64(d.Opacity)
		if op <= 0 {
			op = 1.0
		}
		out = append(out, VideoDecalManifest{
			ID:          d.ID,
			ImageFile:   relName,
			Surface:     string(d.Surface),
			AnchorCAD:   [3]float64{d.AnchorCAD.X, d.AnchorCAD.Y, d.AnchorCAD.Z},
			SizeM:       d.SizeM,
			RotationDeg: d.RotationDeg,
			MirrorLR:    d.MirrorLR,
			Opacity:     op,
		})
	}
	return out, nil
}

func exportArticulatedOBJ(
	objPath string,
	rig *scene.ArticulatedAircraftRig,
	hwParts []scene.MovingPartMesh,
	liv *livery.LiverySpec,
	xray bool,
) (int, []VideoSurfaceManifest, error) {
	f, err := os.Create(objPath)
	if err != nil {
		return 0, nil, err
	}
	defer func() {
		_ = f.Close()
	}()

	groups := make(map[string]*objMaterialGroup, 13)
	getGroup := func(mat string) *objMaterialGroup {
		g, ok := groups[mat]
		if !ok {
			g = newOBJMaterialGroup()
			groups[mat] = g
		}
		return g
	}

	hasDedicatedCanopy := hasCanopyComponent(rig.CompNames)
	bbox := rig.BBox
	exportMeshBuffer(rig.Static, func(triIdx int, p0, p1, p2 math3d.Vec3) string {
		var compID uint32
		if triIdx < len(rig.Static.ComponentID) {
			compID = rig.Static.ComponentID[triIdx]
		}
		compName := rig.CompNames[compID]
		centroid := p0.Add(p1).Add(p2).Scale(1.0 / 3.0)
		normal := p1.Sub(p0).Cross(p2.Sub(p0)).Normalized()
		return primaryMaterialForTri(liv, compName, centroid, normal, bbox, xray, hasDedicatedCanopy)
	}, getGroup)

	for _, hp := range hwParts {
		if hp.Mesh == nil || hp.Mesh.TriangleCount() == 0 {
			continue
		}
		roleLow := strings.ToLower(hp.Role)
		if strings.Contains(roleLow, "plume") || strings.Contains(roleLow, "flame") {
			continue
		}
		mat := hardwarePartMaterial(hp.Role)
		exportMeshBuffer(hp.Mesh, func(_ int, _, _, _ math3d.Vec3) string {
			return mat
		}, getGroup)
	}

	matNames := make([]string, 0, len(groups))
	for name, g := range groups {
		if len(g.faces) > 0 {
			matNames = append(matNames, name)
		}
	}
	sort.Strings(matNames)

	bw := bufio.NewWriterSize(f, 64*1024)
	if _, err := bw.WriteString("# Aperture Articulated 360 Showcase OBJ (CAD meters: +X aft, +Y right, +Z up)\n"); err != nil {
		return 0, nil, err
	}

	vertOffset := 1
	triCount := 0
	for _, name := range matNames {
		g := groups[name]
		if _, err := fmt.Fprintf(bw, "o %s\nusemtl %s\ns 1\n", name, name); err != nil {
			return 0, nil, err
		}
		for _, v := range g.verts {
			if _, err := fmt.Fprintf(bw, "v %.6f %.6f %.6f\n", v[0], v[1], v[2]); err != nil {
				return 0, nil, err
			}
		}
		for _, fc := range g.faces {
			if _, err := fmt.Fprintf(bw, "f %d %d %d\n", fc[0]+vertOffset, fc[1]+vertOffset, fc[2]+vertOffset); err != nil {
				return 0, nil, err
			}
		}
		vertOffset += len(g.verts)
		triCount += len(g.faces)
	}

	// Write each articulated control surface as its own uniquely named OBJ object.
	surfManifests := make([]VideoSurfaceManifest, 0, len(rig.Surfaces))
	for _, surf := range rig.Surfaces {
		if surf.Mesh == nil || surf.Mesh.TriangleCount() == 0 {
			continue
		}
		mat := movingPartMaterial(surf.WingRole, liv, xray)
		g := newOBJMaterialGroup()
		exportMeshBuffer(surf.Mesh, func(_ int, _, _, _ math3d.Vec3) string {
			return mat
		}, func(_ string) *objMaterialGroup {
			return g
		})
		if len(g.faces) == 0 {
			continue
		}
		if _, err := fmt.Fprintf(bw, "o %s\nusemtl %s\ns 1\n", surf.Name, mat); err != nil {
			return 0, nil, err
		}
		for _, v := range g.verts {
			if _, err := fmt.Fprintf(bw, "v %.6f %.6f %.6f\n", v[0], v[1], v[2]); err != nil {
				return 0, nil, err
			}
		}
		for _, fc := range g.faces {
			if _, err := fmt.Fprintf(bw, "f %d %d %d\n", fc[0]+vertOffset, fc[1]+vertOffset, fc[2]+vertOffset); err != nil {
				return 0, nil, err
			}
		}
		vertOffset += len(g.verts)
		triCount += len(g.faces)

		surfManifests = append(surfManifests, VideoSurfaceManifest{
			ObjectName:  surf.Name,
			Material:    mat,
			Kind:        surf.Kind,
			Side:        surf.Side,
			HingeOrigin: [3]float64{surf.HingeOrigin.X, surf.HingeOrigin.Y, surf.HingeOrigin.Z},
			HingeAxis:   [3]float64{surf.HingeAxis.X, surf.HingeAxis.Y, surf.HingeAxis.Z},
		})
	}

	if err := bw.Flush(); err != nil {
		return 0, nil, err
	}
	if triCount == 0 {
		return 0, nil, ErrEmptyScene
	}
	return triCount, surfManifests, nil
}

// RenderVideo dispatches an articulated 360-degree showcase video render to
// either Google Colab GPU Cycles, local Blender Cycles, or bundle-only export.
func RenderVideo(
	ctx context.Context,
	m *model.AircraftModel,
	hw *hardware.HardwareLayout,
	liv *livery.LiverySpec,
	opts VideoOptions,
) (*VideoResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("cycles video: %w", err)
	}
	norm, err := ValidateVideoOptions(opts)
	if err != nil {
		return nil, err
	}

	start := time.Now()
	switch norm.Backend {
	case VideoBackendBundle:
		outDir := norm.OutPath
		if outDir == "" {
			tmpDir, err := os.MkdirTemp("", "aperture-video-bundle-*")
			if err != nil {
				return nil, fmt.Errorf("cycles video: create bundle dir: %w", err)
			}
			outDir = tmpDir
		}
		info, err := ExportVideoBundle(outDir, m, hw, liv, norm)
		if err != nil {
			return nil, err
		}
		return &VideoResult{
			BundleDir:     info.Dir,
			Backend:       VideoBackendBundle,
			DeviceUsed:    "bundle_only",
			FrameCount:    info.FrameCount,
			SurfaceCount:  info.SurfaceCount,
			TriangleCount: info.TriangleCount,
			Duration:      time.Since(start),
		}, nil

	case VideoBackendCycles:
		return renderVideoLocalCycles(ctx, m, hw, liv, norm, start)

	case VideoBackendColab:
		return renderVideoColab(ctx, m, hw, liv, norm, start)

	default:
		return nil, fmt.Errorf("%w: unsupported video backend %q", ErrInvalidOptions, norm.Backend)
	}
}

func renderVideoLocalCycles(
	ctx context.Context,
	m *model.AircraftModel,
	hw *hardware.HardwareLayout,
	liv *livery.LiverySpec,
	norm VideoOptions,
	start time.Time,
) (*VideoResult, error) {
	bin, _, ok := Available()
	if !ok {
		return nil, ErrBlenderNotFound
	}
	if norm.OutPath == "" {
		return nil, fmt.Errorf("%w: OutPath (.mp4) is required for video render", ErrInvalidOptions)
	}
	absOut, err := filepath.Abs(norm.OutPath)
	if err != nil {
		return nil, fmt.Errorf("cycles video: resolve output path: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(absOut), 0o755); err != nil {
		return nil, fmt.Errorf("cycles video: create output dir: %w", err)
	}
	norm.OutPath = absOut

	workDir, err := os.MkdirTemp("", "aperture-video-local-*")
	if err != nil {
		return nil, fmt.Errorf("cycles video: create work dir: %w", err)
	}
	defer func() {
		_ = os.RemoveAll(workDir)
	}()

	info, err := ExportVideoBundle(workDir, m, hw, liv, norm)
	if err != nil {
		return nil, err
	}

	cmd := exec.CommandContext(
		ctx,
		bin,
		"--background",
		"--factory-startup",
		"--python", info.ScriptPath,
		"--",
		info.ManifestPath,
	)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		tail := lastLines(stderr.String(), 15)
		if tail == "" {
			tail = lastLines(stdout.String(), 15)
		}
		return nil, fmt.Errorf("cycles video: blender failed: %w (output: %s)", err, tail)
	}

	return &VideoResult{
		MP4Path:       absOut,
		Backend:       VideoBackendCycles,
		DeviceUsed:    parseDeviceUsed(stdout.String()),
		FrameCount:    info.FrameCount,
		SurfaceCount:  info.SurfaceCount,
		TriangleCount: info.TriangleCount,
		Duration:      time.Since(start),
	}, nil
}
