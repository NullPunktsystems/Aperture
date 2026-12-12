package cycles

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/livery"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/colab"
)

const (
	videoFrameMarker  = "APERTURE_VIDEO_FRAME="
	colabVideoDir     = "/content/aperture_video"
	colabBundleTar    = "/content/aperture_video_bundle.tar.gz"
	colabRemoteMP4    = "/content/aperture_video/showcase.mp4"
	colabCleanupLimit = 15 * time.Second
)

// ColabVideoBootstrapScript returns the remote Python bootstrap script executed
// on Google Colab GPU VMs to unpack the uploaded bundle, ensure headless
// Blender 4.2 LTS + ffmpeg are installed, run Cycles OptiX/CUDA GPU rendering,
// and emit APERTURE_VIDEO_FRAME=<i>/<total> progress lines.
func ColabVideoBootstrapScript() string {
	return `import os, shutil, subprocess, sys, tarfile, urllib.request

BUNDLE_TAR = "/content/aperture_video_bundle.tar.gz"
WORK_DIR = "/content/aperture_video"
BLENDER_DIR = "/content/blender-4.2.7-linux-x64"
BLENDER_BIN = os.path.join(BLENDER_DIR, "blender")
BLENDER_URL = "https://download.blender.org/release/Blender4.2/blender-4.2.7-linux-x64.tar.xz"

def ensure_ffmpeg():
    if shutil.which("ffmpeg"):
        return
    subprocess.run(["apt-get", "update", "-qq"], check=True)
    subprocess.run(["apt-get", "install", "-y", "-qq", "ffmpeg"], check=True)

def ensure_blender():
    if os.path.isfile(BLENDER_BIN):
        return BLENDER_BIN
    sys_b = shutil.which("blender")
    if sys_b:
        return sys_b
    print("APERTURE_VIDEO_STAGE=downloading_blender_4.2", flush=True)
    tar_path = "/content/blender.tar.xz"
    urllib.request.urlretrieve(BLENDER_URL, tar_path)
    print("APERTURE_VIDEO_STAGE=extracting_blender_4.2", flush=True)
    subprocess.run(["tar", "-xf", tar_path, "-C", "/content"], check=True)
    os.remove(tar_path)
    return BLENDER_BIN

ensure_ffmpeg()
blender = ensure_blender()
if os.path.isdir(WORK_DIR):
    shutil.rmtree(WORK_DIR)
os.makedirs(WORK_DIR, exist_ok=True)
with tarfile.open(BUNDLE_TAR, "r:gz") as tf:
    tf.extractall(WORK_DIR)

print("APERTURE_VIDEO_STAGE=rendering_cycles_gpu", flush=True)
proc = subprocess.Popen(
    [
        blender,
        "--background",
        "--factory-startup",
        "--python", os.path.join(WORK_DIR, "render_video.py"),
        "--",
        os.path.join(WORK_DIR, "video_manifest.json"),
    ],
    stdout=subprocess.PIPE,
    stderr=subprocess.STDOUT,
    text=True,
    bufsize=1,
)
assert proc.stdout is not None
for line in proc.stdout:
    s = line.strip()
    if s.startswith("APERTURE_"):
        print(s, flush=True)
rc = proc.wait()
if rc != 0:
    sys.exit(rc)
`
}

func renderVideoColab(
	ctx context.Context,
	m *model.AircraftModel,
	hw *hardware.HardwareLayout,
	liv *livery.LiverySpec,
	norm VideoOptions,
	start time.Time,
) (*VideoResult, error) {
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

	client := colab.NewClient()
	if client.BinPath == "" {
		return nil, fmt.Errorf("cycles colab video: google-colab-cli (`colab`) not found in PATH")
	}

	workDir, err := os.MkdirTemp("", "aperture-colab-video-*")
	if err != nil {
		return nil, fmt.Errorf("cycles colab video: create work dir: %w", err)
	}
	defer func() {
		_ = os.RemoveAll(workDir)
	}()

	bundleDir := filepath.Join(workDir, "bundle")
	info, err := ExportVideoBundle(bundleDir, m, hw, liv, norm)
	if err != nil {
		return nil, err
	}

	tarPath := filepath.Join(workDir, "bundle.tar.gz")
	if err := packDirTarGz(bundleDir, tarPath); err != nil {
		return nil, fmt.Errorf("cycles colab video: pack bundle: %w", err)
	}

	bootPath := filepath.Join(workDir, "colab_video_runner.py")
	if err := os.WriteFile(bootPath, []byte(ColabVideoBootstrapScript()), 0o600); err != nil {
		return nil, fmt.Errorf("cycles colab video: write bootstrap script: %w", err)
	}

	var rnd [4]byte
	_, _ = rand.Read(rnd[:])
	sessionName := "aperture-video-" + hex.EncodeToString(rnd[:])
	if err := colab.ValidateSessionName(sessionName); err != nil {
		return nil, err
	}

	if norm.OnProgress != nil {
		norm.OnProgress(0, info.FrameCount, "provisioning_colab_"+string(norm.ColabGPU))
	}

	if _, stderr, err := client.Runner.Run(ctx, client.BinPath, []string{
		"new", "-s", sessionName, "--gpu", string(norm.ColabGPU),
	}); err != nil {
		return nil, fmt.Errorf("cycles colab video: colab new (%s): %w (%s)", norm.ColabGPU, err, strings.TrimSpace(stderr))
	}

	// Always release the billable Colab GPU session immediately when done or on error.
	defer func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), colabCleanupLimit)
		defer cancel()
		_, _, _ = client.Runner.Run(stopCtx, client.BinPath, []string{"stop", "-s", sessionName})
	}()

	if norm.OnProgress != nil {
		norm.OnProgress(0, info.FrameCount, "uploading_bundle")
	}
	if _, stderr, err := client.Runner.Run(ctx, client.BinPath, []string{
		"upload", "-s", sessionName, tarPath, colabBundleTar,
	}); err != nil {
		return nil, fmt.Errorf("cycles colab video: upload bundle: %w (%s)", err, strings.TrimSpace(stderr))
	}

	deviceUsed := "Colab " + string(norm.ColabGPU)
	stderr, err := client.Runner.RunStreaming(ctx, client.BinPath, []string{
		"exec", "-s", sessionName, "--timeout", "0", "-f", bootPath,
	}, func(line string) {
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trimmed, deviceMarker):
			deviceUsed = strings.TrimSpace(strings.TrimPrefix(trimmed, deviceMarker))
		case strings.HasPrefix(trimmed, videoFrameMarker):
			if norm.OnProgress != nil {
				cur, tot := parseFrameProgress(strings.TrimPrefix(trimmed, videoFrameMarker))
				if cur > 0 {
					norm.OnProgress(cur, max(tot, info.FrameCount), "rendering")
				}
			}
		case strings.HasPrefix(trimmed, "APERTURE_VIDEO_STAGE="):
			if norm.OnProgress != nil {
				norm.OnProgress(0, info.FrameCount, strings.TrimPrefix(trimmed, "APERTURE_VIDEO_STAGE="))
			}
		}
	})
	if err != nil {
		return nil, fmt.Errorf("cycles colab video: remote render failed: %w (%s)", err, lastLines(stderr, 12))
	}

	if norm.OnProgress != nil {
		norm.OnProgress(info.FrameCount, info.FrameCount, "downloading_mp4")
	}
	if _, stderr, err := client.Runner.Run(ctx, client.BinPath, []string{
		"download", "-s", sessionName, colabRemoteMP4, absOut,
	}); err != nil {
		return nil, fmt.Errorf("cycles colab video: download mp4: %w (%s)", err, strings.TrimSpace(stderr))
	}

	return &VideoResult{
		MP4Path:       absOut,
		Backend:       VideoBackendColab,
		DeviceUsed:    deviceUsed,
		FrameCount:    info.FrameCount,
		SurfaceCount:  info.SurfaceCount,
		TriangleCount: info.TriangleCount,
		Duration:      time.Since(start),
	}, nil
}

func parseFrameProgress(raw string) (cur, total int) {
	parts := strings.SplitN(strings.TrimSpace(raw), "/", 2)
	if len(parts) != 2 {
		return 0, 0
	}
	cur, _ = strconv.Atoi(strings.TrimSpace(parts[0]))
	total, _ = strconv.Atoi(strings.TrimSpace(parts[1]))
	return cur, total
}

func packDirTarGz(srcDir, dstTarGz string) error {
	f, err := os.Create(dstTarGz)
	if err != nil {
		return err
	}
	defer func() {
		_ = f.Close()
	}()
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)

	err = filepath.Walk(srcDir, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if info.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(srcDir, path)
		if err != nil {
			return err
		}
		hdr, err := tar.FileInfoHeader(info, "")
		if err != nil {
			return err
		}
		hdr.Name = filepath.ToSlash(rel)
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(tw, in)
		closeErr := in.Close()
		if copyErr != nil {
			return copyErr
		}
		return closeErr
	})
	if err != nil {
		_ = tw.Close()
		_ = gz.Close()
		return err
	}
	if err := tw.Close(); err != nil {
		_ = gz.Close()
		return err
	}
	return gz.Close()
}
