package cycles

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/livery"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	corevideo "github.com/NullPunktsystems/Gongjang-core/pkg/render/video"
)

const (
	colabVideoDir  = "/content/aperture_video"
	colabBundleTar = "/content/aperture_video_bundle.tar.gz"
)

// ColabVideoBootstrapScript returns the remote Python bootstrap script executed
// on Google Colab GPU VMs, delegated to Gongjang-core/pkg/render/video.
func ColabVideoBootstrapScript() string {
	return corevideo.ColabVideoBootstrapScript(colabBundleTar, colabVideoDir)
}

func packDirTarGz(srcDir, dstTarGz string) error {
	return corevideo.PackBundleTarGz(srcDir, dstTarGz)
}

func renderVideoColab(
	ctx context.Context,
	m *model.AircraftModel,
	hw *hardware.HardwareLayout,
	liv *livery.LiverySpec,
	norm VideoOptions,
	start time.Time,
) (*VideoResult, error) {
	if err := evalgate.CheckFeature(evalgate.FeatureStudioRender); err != nil {
		return nil, err
	}
	if norm.OutPath == "" {
		return nil, fmt.Errorf("%w: OutPath (.mp4) is required for Colab video render", ErrInvalidOptions)
	}
	absOut, err := filepath.Abs(norm.OutPath)
	if err != nil {
		return nil, fmt.Errorf("cycles colab video: resolve output path: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(absOut), 0o755); err != nil {
		return nil, fmt.Errorf("cycles colab video: create output dir: %w", err)
	}

	workDir, err := os.MkdirTemp("", "aperture-colab-video-*")
	if err != nil {
		return nil, fmt.Errorf("cycles colab video: create work dir: %w", err)
	}
	defer func() { _ = os.RemoveAll(workDir) }()

	bundleDir := filepath.Join(workDir, "bundle")
	info, err := ExportVideoBundle(bundleDir, m, hw, liv, norm)
	if err != nil {
		return nil, err
	}

	res, err := corevideo.RunColabCyclesVideo(ctx, corevideo.ColabCyclesRequest{
		BundleDir:     bundleDir,
		OutMP4Path:    absOut,
		GPU:           norm.ColabGPU,
		SessionPrefix: "aperture-vid",
		FrameCount:    info.FrameCount,
		OnProgress:    norm.OnProgress,
	})
	if err != nil {
		return nil, fmt.Errorf("cycles colab video: %w", err)
	}
	return &VideoResult{
		MP4Path:       res.MP4Path,
		Backend:       VideoBackendColab,
		DeviceUsed:    res.DeviceUsed,
		FrameCount:    info.FrameCount,
		SurfaceCount:  info.SurfaceCount,
		TriangleCount: info.TriangleCount,
		Duration:      time.Since(start),
	}, nil
}
