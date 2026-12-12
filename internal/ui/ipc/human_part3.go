package ipc

import (
	"bytes"
	"errors"
	"fmt"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
	"image"
	"image/png"
	"math"
	"os"
	"strings"
)

func hasPathTraversal(p string) bool {
	if strings.Contains(p, "\x00") {
		return true
	}
	for _, seg := range strings.FieldsFunc(p, func(r rune) bool { return r == '/' || r == '\\' }) {
		if seg == ".." {
			return true
		}
	}
	return false
}

func saveAndAnalyzePNG(img *image.RGBA, path, step string) (HumanScreenshotInfo, error) {
	if img == nil {
		return HumanScreenshotInfo{}, errors.New("nil viewport image")
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return HumanScreenshotInfo{}, fmt.Errorf("encode png: %w", err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		return HumanScreenshotInfo{}, fmt.Errorf("write png %q: %w", path, err)
	}
	stddev, distinct := analyzeImageVariance(img)
	return HumanScreenshotInfo{
		Step:           step,
		Path:           path,
		Width:          img.Bounds().Dx(),
		Height:         img.Bounds().Dy(),
		PNGBytes:       buf.Len(),
		NonBlank:       stddev > 2.0 && distinct > 4,
		PixelStdDev:    stddev,
		DistinctColors: distinct,
	}, nil
}

func analyzeImageVariance(img *image.RGBA) (float64, int) {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return 0, 0
	}
	stepX := max(1, w/96)
	stepY := max(1, h/96)
	var sum, sumSq float64
	var count int
	colors := make(map[uint32]struct{}, 64)
	for y := b.Min.Y; y < b.Max.Y; y += stepY {
		for x := b.Min.X; x < b.Max.X; x += stepX {
			off := img.PixOffset(x, y)
			r := float64(img.Pix[off])
			g := float64(img.Pix[off+1])
			bl := float64(img.Pix[off+2])
			lum := 0.299*r + 0.587*g + 0.114*bl
			sum += lum
			sumSq += lum * lum
			count++
			// Quantize to 5-bit RGB for distinct color count.
			q := (uint32(img.Pix[off]>>3) << 10) | (uint32(img.Pix[off+1]>>3) << 5) | uint32(img.Pix[off+2]>>3)
			colors[q] = struct{}{}
		}
	}
	if count == 0 {
		return 0, 0
	}
	mean := sum / float64(count)
	variance := math.Max(0, sumSq/float64(count)-mean*mean)
	return math.Sqrt(variance), len(colors)
}

func resolvePixelCoord(x, y float64, norm *bool, physW, physH int) (int, int) {
	fx, fy := resolveFloatCoord(x, y, norm, physW, physH)
	px := max(0, min(physW-1, int(math.Round(fx))))
	py := max(0, min(physH-1, int(math.Round(fy))))
	return px, py
}

func resolveFloatCoord(x, y float64, norm *bool, physW, physH int) (float64, float64) {
	useNorm := false
	if norm != nil {
		useNorm = *norm
	} else if x >= 0 && x <= 1.0 && y >= 0 && y <= 1.0 {
		useNorm = true
	}
	if useNorm {
		return x * float64(physW), y * float64(physH)
	}
	return x, y
}

func clampDragSteps(steps int) int {
	if steps <= 0 {
		return 10
	}
	if steps > maxHumanDragSteps {
		return maxHumanDragSteps
	}
	return steps
}

func parseGizmoAxis(raw string) (int, error) {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "X", "0":
		return 0, nil
	case "Y", "1":
		return 1, nil
	case "Z", "2":
		return 2, nil
	default:
		return -1, fmt.Errorf("invalid gizmo axis %q (expected X, Y, or Z)", raw)
	}
}

func applyDocTab(ctrl *app.Controller, raw string) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "aero", "analyze", "2":
		ctrl.SetAnalyzeSubTab(0)
		ctrl.SetActiveDocTab(1)
	case "prop":
		ctrl.SetAnalyzeSubTab(1)
		ctrl.SetActiveDocTab(2)
	case "struct", "struct_prop", "3":
		ctrl.SetAnalyzeSubTab(2)
		ctrl.SetActiveDocTab(3)
	case "radar", "stealth", "stealth_radar", "7":
		ctrl.SetAnalyzeSubTab(3)
		ctrl.SetActiveDocTab(4)
	case "fly", "flight", "flight_fbw", "fbw", "4":
		ctrl.SetWorkspace(app.WorkspaceFly)
		ctrl.SetActiveDocTab(5)
	case "evo", "optimize", "evolution", "gpu", "8":
		ctrl.SetWorkspace(app.WorkspaceOptimize)
		ctrl.SetActiveDocTab(6)
	case "blueprint", "export", "bp", "dfm", "tdp", "5":
		ctrl.SetExportSubTab(0)
		ctrl.SetActiveDocTab(7)
	case "plm", "requirements", "req", "mcp", "ai_mcp", "6":
		ctrl.SetExportSubTab(2)
		ctrl.SetActiveDocTab(8)
	default:
		ctrl.SetWorkspace(app.WorkspaceModel)
		ctrl.SetActiveDocTab(0)
	}
}

func applyShading(ctrl *app.Controller, raw string) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "wire", "hlr", "wireframe":
		ctrl.ShowRCSOverlay = false
		ctrl.Shading = swrast.ShadingWireframeHLR
	case "cp", "colormap":
		ctrl.ShowRCSOverlay = false
		ctrl.Colormap = "coolwarm"
		ctrl.Shading = swrast.ShadingColormap
	case "rcs":
		ctrl.ShowRCSOverlay = true
		ctrl.Colormap = "turbo"
		ctrl.Shading = swrast.ShadingColormap
	case "xray", "x-ray", "cutaway":
		ctrl.ShowRCSOverlay = false
		ctrl.Shading = swrast.ShadingXRay
	case "pathtrace", "raytrace", "rt", "live_rt":
		ctrl.ShowRCSOverlay = false
		ctrl.Shading = swrast.ShadingPathTrace
	default:
		ctrl.ShowRCSOverlay = false
		ctrl.Shading = swrast.ShadingMatte
	}
	ctrl.RebuildScene()
}

func shadingName(mode swrast.ShadingMode, rcs bool) string {
	switch mode {
	case swrast.ShadingWireframeHLR:
		return "wire"
	case swrast.ShadingColormap:
		if rcs {
			return "rcs"
		}
		return "cp"
	case swrast.ShadingXRay:
		return "xray"
	case swrast.ShadingPathTrace:
		return "pathtrace"
	default:
		return "matte"
	}
}

func passFail(ok bool) string {
	if ok {
		return "PASS"
	}
	return "FAIL"
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func allFinite(vals ...float64) bool {
	for _, v := range vals {
		if !isFinite(v) {
			return false
		}
	}
	return true
}

func sanitizeFinite(v float64) float64 {
	if !isFinite(v) {
		return 0
	}
	return v
}
