package livebackend

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/mcp"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/render/cycles"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/colab"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
)

const (
	cyclesMinDim     = 320
	cyclesMaxDim     = 3840
	cyclesMinSamples = 16
	cyclesMaxSamples = 512
)

func (lb *LiveBackend) handleRenderCyclesStudio(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	presetStr := strings.TrimSpace(strArg(args, "preset", string(cycles.PresetStudioDark)))
	preset := cycles.Preset(presetStr)
	switch preset {
	case cycles.PresetStudioDark, cycles.PresetHangarDaylight, cycles.PresetTarmacSunset, cycles.PresetXRayCutaway:
	default:
		return nil, &mcp.DomainError{
			Code:    mcp.ErrInvalidParameter,
			Message: fmt.Sprintf("invalid preset %q (want studio_dark, hangar_daylight, tarmac_sunset, or xray_cutaway)", presetStr),
		}
	}

	width := intArg(args, "width", 1280)
	if width < cyclesMinDim || width > cyclesMaxDim {
		return nil, &mcp.DomainError{
			Code:    mcp.ErrInvalidParameter,
			Message: fmt.Sprintf("width %d out of range [%d..%d]", width, cyclesMinDim, cyclesMaxDim),
		}
	}
	height := intArg(args, "height", 720)
	if height < cyclesMinDim || height > cyclesMaxDim {
		return nil, &mcp.DomainError{
			Code:    mcp.ErrInvalidParameter,
			Message: fmt.Sprintf("height %d out of range [%d..%d]", height, cyclesMinDim, cyclesMaxDim),
		}
	}
	samples := intArg(args, "samples", 64)
	if samples < cyclesMinSamples || samples > cyclesMaxSamples {
		return nil, &mcp.DomainError{
			Code:    mcp.ErrInvalidParameter,
			Message: fmt.Sprintf("samples %d out of range [%d..%d]", samples, cyclesMinSamples, cyclesMaxSamples),
		}
	}

	outPath := ""
	if rawOut, ok := args["output_path"].(string); ok && strings.TrimSpace(rawOut) != "" {
		safeOut, err := resolveCyclesOutputPath(rawOut)
		if err != nil {
			return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: err.Error()}
		}
		outPath = safeOut
	}

	hasYaw := false
	var yawDeg float64
	if _, exists := args["yaw_deg"]; exists {
		yawDeg = floatArg(args, "yaw_deg", 0)
		if !isFiniteNum(yawDeg) || math.Abs(yawDeg) > 360 {
			return nil, &mcp.DomainError{
				Code:    mcp.ErrInvalidParameter,
				Message: fmt.Sprintf("invalid yaw_deg %v (must be finite in [-360, 360])", yawDeg),
			}
		}
		hasYaw = true
	}

	hasPitch := false
	var pitchDeg float64
	if _, exists := args["pitch_deg"]; exists {
		pitchDeg = floatArg(args, "pitch_deg", 0)
		if !isFiniteNum(pitchDeg) || pitchDeg < -85 || pitchDeg > 85 {
			return nil, &mcp.DomainError{
				Code:    mcp.ErrInvalidParameter,
				Message: fmt.Sprintf("invalid pitch_deg %v (must be finite in [-85, 85])", pitchDeg),
			}
		}
		hasPitch = true
	}

	lb.mu.RLock()
	var hw *hardware.HardwareLayout
	if lb.activeHardware != nil {
		hw = lb.activeHardware.Clone()
	}
	lb.mu.RUnlock()
	if hw == nil {
		hw = hardware.DefaultLayoutForModel(m)
	}

	var clashIDs map[string]bool
	if hw != nil && len(hw.Items) > 0 {
		pack := hardware.AuditPackaging(m, hw)
		clashIDs = pack.ClashIDs
	}

	primaryMesh := scene.BuildAircraftPreviewMesh(m)
	hwParts := scene.BuildHardwareParts(hw, clashIDs)

	sc := &scene.Scene{
		Primary:       primaryMesh,
		HardwareParts: hwParts,
		Livery:        lb.getOrInitLivery(m),
		CompNames:     scene.BuildComponentNames(m),
	}

	var cam camera.State
	if hasYaw || hasPitch {
		cam = camera.DefaultIso()
		bbox := primaryMesh.BBox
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
		if !bbox.IsEmpty() {
			cam.FitBBoxAspect(bbox, float64(width)/float64(height))
		}
		if hasYaw {
			cam.YawRad = yawDeg * math.Pi / 180.0
		}
		if hasPitch {
			cam.PitchRad = pitchDeg * math.Pi / 180.0
		}
	}

	opts := cycles.DefaultOptions()
	opts.Preset = preset
	opts.Width = width
	opts.Height = height
	opts.Samples = samples
	opts.Camera = cam
	opts.OutPath = outPath

	res, err := cycles.RenderScene(ctx, sc, opts)
	if err != nil {
		if errors.Is(err, cycles.ErrBlenderNotFound) {
			return nil, &mcp.DomainError{
				Code:        mcp.ErrBackendUnavailable,
				Message:     err.Error(),
				Remediation: "Install Blender 5.1+ in PATH to enable Cycles Studio PBR rendering.",
			}
		}
		if errors.Is(err, cycles.ErrInvalidOptions) || errors.Is(err, cycles.ErrEmptyScene) {
			return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: err.Error()}
		}
		return nil, fmt.Errorf("render_cycles_studio: %w", err)
	}

	pngBytes, err := os.ReadFile(res.PNGPath)
	if err != nil {
		return nil, fmt.Errorf("render_cycles_studio: read png %q: %w", res.PNGPath, err)
	}
	sum := sha256.Sum256(pngBytes)

	payload := map[string]any{
		"revision_id":     m.Revision,
		"preset":          string(preset),
		"width":           width,
		"height":          height,
		"samples":         samples,
		"png_path":        res.PNGPath,
		"png_bytes":       len(pngBytes),
		"png_sha256":      hex.EncodeToString(sum[:]),
		"device_used":     res.DeviceUsed,
		"blender_version": res.BlenderVersion,
		"duration_ms":     res.Duration.Milliseconds(),
		"triangle_count":  res.TriangleCount,
	}

	if boolArg(args, "return_inline_base64", false) {
		metaJSON, err := model.CanonicalJSON(payload)
		if err != nil {
			return nil, fmt.Errorf("encode cycles metadata: %w", err)
		}
		return &mcp.CallToolResult{
			Content: []mcp.ContentBlock{
				{Type: "text", Text: string(metaJSON)},
				{
					Type:     "image",
					MimeType: "image/png",
					Data:     base64.StdEncoding.EncodeToString(pngBytes),
				},
			},
		}, nil
	}

	return payload, nil
}

func resolveCyclesOutputPath(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	if strings.ContainsAny(trimmed, "\x00\r\n") || certifyHasPathTraversal(trimmed) {
		return "", fmt.Errorf("unsafe output_path %q: path traversal or control character rejected", raw)
	}
	clean := filepath.Clean(trimmed)
	if !filepath.IsAbs(clean) {
		clean = filepath.Join(os.TempDir(), "aperture-cycles", clean)
	}
	if strings.ToLower(filepath.Ext(clean)) != ".png" {
		return "", fmt.Errorf("unsafe output_path %q: must end in .png", raw)
	}
	safePath, err := verifyCertifyTempContainedPath(clean)
	if err != nil {
		return "", fmt.Errorf("unsafe output_path %q: %w", raw, err)
	}
	if fi, err := os.Lstat(safePath); err == nil {
		if fi.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("refusing to overwrite symlink %q", safePath)
		}
		if fi.IsDir() {
			return "", fmt.Errorf("output_path %q is a directory", safePath)
		}
	}
	return safePath, nil
}

func (lb *LiveBackend) handleRenderShowcaseVideo(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	opts := cycles.DefaultVideoOptions()
	opts.Backend = cycles.VideoBackend(strings.TrimSpace(strArg(args, "backend", string(cycles.VideoBackendColab))))
	opts.ColabGPU = colab.GPU(strings.TrimSpace(strArg(args, "colab_gpu", string(colab.GPUL4))))
	opts.Choreography = cycles.Choreography(strings.TrimSpace(strArg(args, "choreography", string(cycles.ChoreographyShowcase360))))
	opts.Preset = cycles.Preset(strings.TrimSpace(strArg(args, "preset", string(cycles.PresetStudioDark))))
	opts.Width = intArg(args, "width", opts.Width)
	opts.Height = intArg(args, "height", opts.Height)
	opts.FPS = intArg(args, "fps", opts.FPS)
	opts.DurationSec = floatArg(args, "duration_sec", opts.DurationSec)
	opts.Samples = intArg(args, "samples", opts.Samples)
	opts.IncludeGear = boolArg(args, "include_gear", false)

	if rawOut, ok := args["output_path"].(string); ok && strings.TrimSpace(rawOut) != "" {
		safeOut, err := resolveVideoOutputPath(rawOut, opts.Backend == cycles.VideoBackendBundle)
		if err != nil {
			return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: err.Error()}
		}
		opts.OutPath = safeOut
	} else if opts.Backend != cycles.VideoBackendBundle {
		opts.OutPath = filepath.Join(os.TempDir(), "aperture-video", fmt.Sprintf("showcase_%d.mp4", os.Getpid()))
	}

	lb.mu.RLock()
	var hw *hardware.HardwareLayout
	if lb.activeHardware != nil {
		hw = lb.activeHardware.Clone()
	}
	lb.mu.RUnlock()
	if hw == nil {
		hw = hardware.DefaultLayoutForModel(m)
	}
	liv := lb.getOrInitLivery(m)

	res, err := cycles.RenderVideo(ctx, m, hw, liv, opts)
	if err != nil {
		if errors.Is(err, cycles.ErrBlenderNotFound) {
			return nil, &mcp.DomainError{
				Code:        mcp.ErrBackendUnavailable,
				Message:     err.Error(),
				Remediation: "Install Blender 4.2+/5.1+ in PATH or set backend='colab' to render on Google Colab GPU.",
			}
		}
		if errors.Is(err, cycles.ErrInvalidOptions) || errors.Is(err, cycles.ErrEmptyScene) {
			return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: err.Error()}
		}
		return nil, fmt.Errorf("render_showcase_video: %w", err)
	}

	return map[string]any{
		"revision_id":    m.Revision,
		"backend":        string(res.Backend),
		"choreography":   string(opts.Choreography),
		"preset":         string(opts.Preset),
		"width":          opts.Width,
		"height":         opts.Height,
		"fps":            opts.FPS,
		"frame_count":    res.FrameCount,
		"surface_count":  res.SurfaceCount,
		"triangle_count": res.TriangleCount,
		"device_used":    res.DeviceUsed,
		"mp4_path":       res.MP4Path,
		"bundle_dir":     res.BundleDir,
		"duration_ms":    res.Duration.Milliseconds(),
	}, nil
}

func resolveVideoOutputPath(raw string, allowDir bool) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	if strings.ContainsAny(trimmed, "\x00\r\n") || certifyHasPathTraversal(trimmed) {
		return "", fmt.Errorf("unsafe output_path %q: path traversal or control character rejected", raw)
	}
	clean := filepath.Clean(trimmed)
	if !filepath.IsAbs(clean) {
		clean = filepath.Join(os.TempDir(), "aperture-video", clean)
	}
	if !allowDir && strings.ToLower(filepath.Ext(clean)) != ".mp4" {
		return "", fmt.Errorf("unsafe output_path %q: must end in .mp4", raw)
	}
	safePath, err := verifyCertifyTempContainedPath(clean)
	if err != nil {
		return "", fmt.Errorf("unsafe output_path %q: %w", raw, err)
	}
	if fi, err := os.Lstat(safePath); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("refusing to overwrite symlink %q", safePath)
	}
	return safePath, nil
}

func strArg(args map[string]any, key, def string) string {
	if v, ok := args[key].(string); ok && v != "" {
		return v
	}
	return def
}
