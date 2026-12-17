package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/NullPunktsystems/Aperture/internal/ui/panels"
	cadimport "github.com/NullPunktsystems/Aperture/pkg/cad/import"
	"github.com/NullPunktsystems/Aperture/pkg/geom/airfoil"
	"github.com/NullPunktsystems/Aperture/pkg/mission"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

// Per-extension hard byte caps for native OS drag-and-drop payloads (#150).
const (
	MaxDropTextAssetBytes = 8 << 20   // 8 MiB (.dat, .eng, .rse)
	MaxDropPNGBytes       = 64 << 20  // 64 MiB (.png 3-view calibration backdrop)
	MaxDropCADBytes       = 256 << 20 // 256 MiB (.step, .stp, .stl)
	MaxDropProjectBytes   = 512 << 20 // 512 MiB (.aperture archive/vault file)

	maxDropPNGDimensionPx = 16384
	maxDropPNGTotalPixels = 64_000_000
	defaultDropQueueCap   = 16
)

var (
	// ErrDropQueueFull is returned when the bounded async drop queue is at capacity.
	ErrDropQueueFull = errors.New("dnd: background import queue is full")
	// ErrDropRouterClosed is returned when submitting drops to a closed router.
	ErrDropRouterClosed = errors.New("dnd: router is closed")
	// ErrUnsupportedDropExt is returned for unrecognized dropped file extensions.
	ErrUnsupportedDropExt = errors.New("dnd: unsupported file extension")
)

var pngMagicHeader = [8]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}

// DropActionKind identifies the semantic IDE import action triggered by a dropped file (#150).
type DropActionKind string

const (
	DropActionOpenProject       DropActionKind = "open_project"        // .aperture
	DropActionImportAirfoil     DropActionKind = "import_airfoil"      // .dat
	DropActionImportMotor       DropActionKind = "import_motor"        // .eng, .rse
	DropActionImportCADEnvelope DropActionKind = "import_cad_envelope" // .step, .stp, .stl
	DropActionCalibrateBackdrop DropActionKind = "calibrate_backdrop"  // .png
)

// MaxDropBytes returns the maximum allowed file size in bytes for a supported extension,
// or 0 if the extension is unsupported.
func MaxDropBytes(ext string) int64 {
	switch strings.ToLower(strings.TrimSpace(ext)) {
	case ".aperture":
		return MaxDropProjectBytes
	case ".dat", ".eng", ".rse":
		return MaxDropTextAssetBytes
	case ".png":
		return MaxDropPNGBytes
	case ".step", ".stp", ".stl":
		return MaxDropCADBytes
	default:
		return 0
	}
}

// ClassifyDropExtension maps a filename extension to its canonical DropActionKind.
func ClassifyDropExtension(path string) (DropActionKind, string, error) {
	ext := strings.ToLower(strings.TrimSpace(filepath.Ext(strings.TrimSpace(path))))
	switch ext {
	case ".aperture":
		return DropActionOpenProject, ext, nil
	case ".dat":
		return DropActionImportAirfoil, ext, nil
	case ".eng", ".rse":
		return DropActionImportMotor, ext, nil
	case ".step", ".stp", ".stl":
		return DropActionImportCADEnvelope, ext, nil
	case ".png":
		return DropActionCalibrateBackdrop, ext, nil
	default:
		return "", ext, fmt.Errorf("%w: %q", ErrUnsupportedDropExt, ext)
	}
}

// DropValidationOptions configures filesystem containment rules for dropped paths.
type DropValidationOptions struct {
	// AllowedRoot restricts resolved files and symlinks to stay inside this root directory
	// when non-empty. When empty, symlinks are still confined to their parent directory
	// unless AllowUnconfinedSymlinks is true.
	AllowedRoot             string
	AllowUnconfinedSymlinks bool
	TargetBackdropPlane     panels.RefPlaneAxis
	TargetEnvelopeKind      cadimport.EnvelopeKind
}

// ValidatedDrop holds the sanitized metadata and pre-validated domain payload of a dropped file.
type ValidatedDrop struct {
	Action      DropActionKind
	Extension   string
	CleanPath   string
	SizeBytes   int64
	IsDirectory bool

	// Pre-parsed domain artifacts populated during background validation:
	AirfoilSpec *model.AirfoilSpec
	Motor       *mission.RocketMotor
	MotorRaw    []byte
	PNGConfig   image.Config
	Envelope    cadimport.EnvelopeKind
	PlaneAxis   panels.RefPlaneAxis
}

// ParseDropPayload decodes XDND / Wayland text/uri-list payloads and newline-separated
// macOS / Windows / Linux path lists into clean filesystem paths, rejecting NUL bytes,
// non-file URI schemes, and '..' traversal tokens before touching disk.
func ParseDropPayload(raw string) ([]string, error) {
	if strings.ContainsRune(raw, 0) {
		return nil, errors.New("dnd: payload contains NUL byte")
	}
	lowerRaw := strings.ToLower(raw)
	if strings.Contains(lowerRaw, "%00") {
		return nil, errors.New("dnd: payload contains percent-encoded NUL byte")
	}

	var out []string
	sc := bufio.NewScanner(strings.NewReader(raw))
	for sc.Scan() {
		line := strings.TrimSpace(strings.TrimRight(sc.Text(), "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		decoded, err := decodeDropEntry(line)
		if err != nil {
			return nil, err
		}
		if decoded != "" {
			out = append(out, decoded)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("dnd: scan drop payload: %w", err)
	}
	if len(out) == 0 {
		return nil, errors.New("dnd: empty drop payload")
	}
	return out, nil
}

func decodeDropEntry(entry string) (string, error) {
	if err := rejectControlAndTraversal(entry); err != nil {
		return "", err
	}
	// Native Windows drive path (e.g. C:\foo\bar.dat or C:/foo/bar.dat) is not a URI scheme.
	if isWindowsDrivePath(entry) {
		return entry, nil
	}
	if idx := strings.Index(entry, "://"); idx > 0 {
		scheme := strings.ToLower(entry[:idx])
		if scheme != "file" {
			return "", fmt.Errorf("dnd: unsupported URI scheme %q (only file:// allowed)", scheme)
		}
		u, err := url.Parse(entry)
		if err != nil {
			return "", fmt.Errorf("dnd: malformed file URI %q: %w", entry, err)
		}
		if u.Host != "" && !strings.EqualFold(u.Host, "localhost") {
			return "", fmt.Errorf("dnd: remote file URI host %q is not permitted", u.Host)
		}
		unescaped, err := url.PathUnescape(u.Path)
		if err != nil {
			return "", fmt.Errorf("dnd: invalid percent-encoding in URI %q: %w", entry, err)
		}
		// Normalize file:///C:/path -> C:/path on Windows drive URIs.
		if len(unescaped) >= 3 && unescaped[0] == '/' && isWindowsDrivePath(unescaped[1:]) {
			unescaped = unescaped[1:]
		}
		if err := rejectControlAndTraversal(unescaped); err != nil {
			return "", err
		}
		return unescaped, nil
	}
	if strings.HasPrefix(strings.ToLower(entry), "javascript:") || strings.HasPrefix(strings.ToLower(entry), "data:") {
		return "", fmt.Errorf("dnd: unsupported URI %q", entry)
	}
	return entry, nil
}

func isWindowsDrivePath(p string) bool {
	if len(p) < 3 {
		return false
	}
	c := p[0]
	isAlpha := (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')
	return isAlpha && p[1] == ':' && (p[2] == '/' || p[2] == '\\')
}

func rejectControlAndTraversal(p string) error {
	if strings.TrimSpace(p) == "" {
		return errors.New("dnd: empty file path")
	}
	for i := 0; i < len(p); i++ {
		if p[i] < 0x20 || p[i] == 0x7f {
			return errors.New("dnd: control character in file path")
		}
	}
	slash := strings.ReplaceAll(p, "\\", "/")
	for _, seg := range strings.Split(slash, "/") {
		if seg == ".." {
			return fmt.Errorf("dnd: path traversal ('..') rejected in %q", p)
		}
	}
	return nil
}

// ValidateAndClassifyDrop enforces path safety, symlink containment, per-extension size caps,
// and deep header/content validation for a dropped path without touching UI state.
func ValidateAndClassifyDrop(rawPath string, opts DropValidationOptions) (ValidatedDrop, error) {
	trimmed := strings.TrimSpace(rawPath)
	if strings.HasPrefix(strings.ToLower(trimmed), "file://") {
		var err error
		trimmed, err = decodeDropEntry(trimmed)
		if err != nil {
			return ValidatedDrop{}, err
		}
	} else if err := rejectControlAndTraversal(trimmed); err != nil {
		return ValidatedDrop{}, err
	}

	action, ext, err := ClassifyDropExtension(trimmed)
	if err != nil {
		return ValidatedDrop{}, err
	}

	absPath, err := filepath.Abs(filepath.Clean(trimmed))
	if err != nil {
		return ValidatedDrop{}, fmt.Errorf("dnd: resolve path %q: %w", trimmed, err)
	}

	linfo, err := os.Lstat(absPath)
	if err != nil {
		return ValidatedDrop{}, fmt.Errorf("dnd: stat %q: %w", absPath, err)
	}
	isSymlink := linfo.Mode()&os.ModeSymlink != 0

	resolvedPath, err := filepath.EvalSymlinks(absPath)
	if err != nil {
		return ValidatedDrop{}, fmt.Errorf("dnd: unresolved or broken symlink %q: %w", absPath, err)
	}

	if root := strings.TrimSpace(opts.AllowedRoot); root != "" {
		absRoot, err := filepath.Abs(filepath.Clean(root))
		if err != nil {
			return ValidatedDrop{}, fmt.Errorf("dnd: invalid allowed root: %w", err)
		}
		resolvedRoot, err := filepath.EvalSymlinks(absRoot)
		if err != nil {
			return ValidatedDrop{}, fmt.Errorf("dnd: resolve allowed root: %w", err)
		}
		if !isPathWithinBase(resolvedPath, resolvedRoot) {
			return ValidatedDrop{}, fmt.Errorf("dnd: target %q escapes allowed root %q", absPath, resolvedRoot)
		}
	} else if isSymlink && !opts.AllowUnconfinedSymlinks {
		parentResolved, err := filepath.EvalSymlinks(filepath.Dir(absPath))
		if err != nil || !isPathWithinBase(resolvedPath, parentResolved) {
			return ValidatedDrop{}, fmt.Errorf("dnd: symlink %q points outside target directory", absPath)
		}
	}

	info, err := os.Stat(resolvedPath)
	if err != nil {
		return ValidatedDrop{}, fmt.Errorf("dnd: stat target %q: %w", resolvedPath, err)
	}

	envKind := opts.TargetEnvelopeKind
	if envKind == "" {
		envKind = cadimport.EnvelopeKeepOut
	}
	out := ValidatedDrop{
		Action:    action,
		Extension: ext,
		CleanPath: resolvedPath,
		Envelope:  envKind,
		PlaneAxis: opts.TargetBackdropPlane,
	}

	if info.IsDir() {
		if action != DropActionOpenProject {
			return ValidatedDrop{}, fmt.Errorf("dnd: expected regular file for %s, got directory", ext)
		}
		if err := validateApertureProjectDir(resolvedPath); err != nil {
			return ValidatedDrop{}, err
		}
		out.IsDirectory = true
		return out, nil
	}

	if !info.Mode().IsRegular() {
		return ValidatedDrop{}, fmt.Errorf("dnd: %q is not a regular file", resolvedPath)
	}
	maxBytes := MaxDropBytes(ext)
	if info.Size() <= 0 {
		return ValidatedDrop{}, fmt.Errorf("dnd: file %q is empty", filepath.Base(resolvedPath))
	}
	if info.Size() > maxBytes {
		return ValidatedDrop{}, fmt.Errorf("dnd: %s (%d bytes) exceeds %d byte limit for %s", filepath.Base(resolvedPath), info.Size(), maxBytes, ext)
	}
	out.SizeBytes = info.Size()

	switch action {
	case DropActionOpenProject:
		if err := validateApertureProjectFile(resolvedPath, maxBytes); err != nil {
			return ValidatedDrop{}, err
		}
	case DropActionImportAirfoil:
		raw, err := readBoundedFile(resolvedPath, maxBytes)
		if err != nil {
			return ValidatedDrop{}, err
		}
		spec, _, err := ParseAirfoilDatBytes(filepath.Base(resolvedPath), raw)
		if err != nil {
			return ValidatedDrop{}, err
		}
		out.AirfoilSpec = &spec
	case DropActionImportMotor:
		raw, err := readBoundedFile(resolvedPath, maxBytes)
		if err != nil {
			return ValidatedDrop{}, err
		}
		motor, err := ParseAndValidateMotorBytes(filepath.Base(resolvedPath), raw)
		if err != nil {
			return ValidatedDrop{}, err
		}
		out.Motor = motor
		out.MotorRaw = raw
	case DropActionImportCADEnvelope:
		if err := validateCADEnvelopeHeader(resolvedPath, ext, maxBytes); err != nil {
			return ValidatedDrop{}, err
		}
	case DropActionCalibrateBackdrop:
		cfg, err := validatePNGFile(resolvedPath, maxBytes)
		if err != nil {
			return ValidatedDrop{}, err
		}
		out.PNGConfig = cfg
	}

	return out, nil
}

func isPathWithinBase(target, base string) bool {
	rel, err := filepath.Rel(base, target)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	slash := filepath.ToSlash(rel)
	return slash != ".." && !strings.HasPrefix(slash, "../") && !filepath.IsAbs(rel)
}

func readBoundedFile(path string, maxBytes int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("dnd: open %q: %w", filepath.Base(path), err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("dnd: read %q: %w", filepath.Base(path), err)
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("dnd: %q exceeds %d byte limit", filepath.Base(path), maxBytes)
	}
	if len(data) == 0 {
		return nil, fmt.Errorf("dnd: %q is empty", filepath.Base(path))
	}
	return data, nil
}

func rejectBinaryTextBytes(label string, data []byte) error {
	if bytes.IndexByte(data, 0) >= 0 {
		return fmt.Errorf("dnd: binary NUL byte rejected in %s", label)
	}
	if !utf8.Valid(data) {
		return fmt.Errorf("dnd: invalid UTF-8 bytes rejected in %s", label)
	}
	for _, b := range data {
		if b < 0x20 && b != '\n' && b != '\r' && b != '\t' {
			return fmt.Errorf("dnd: binary control byte 0x%02x rejected in %s", b, label)
		}
	}
	return nil
}

func validateApertureProjectDir(dir string) error {
	markers := []string{
		"project.json",
		"aircraft.json",
		"model.json",
		"manifest.json",
		"vault.header",
		"vault.json",
	}
	for _, name := range markers {
		if st, err := os.Stat(filepath.Join(dir, name)); err == nil && st.Mode().IsRegular() {
			return nil
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("dnd: read .aperture directory: %w", err)
	}
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), ".json") {
			return nil
		}
	}
	return errors.New("dnd: .aperture directory contains no recognized Aperture project manifest or vault")
}

func validateApertureProjectFile(path string, maxBytes int64) error {
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("dnd: open .aperture file: %w", err)
	}
	defer f.Close()

	head := make([]byte, 4096)
	n, err := io.ReadFull(f, head)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return fmt.Errorf("dnd: read .aperture header: %w", err)
	}
	head = head[:n]
	if len(head) < 4 {
		return errors.New("dnd: .aperture file too short")
	}

	// Accept ZIP container ("PK\x03\x04"), Aperture/Nullpunkt encrypted vault magic ("NPVL"/"APVL"/"APERTURE"),
	// or UTF-8 JSON project/vault envelope starting with '{'.
	if bytes.HasPrefix(head, []byte{'P', 'K', 0x03, 0x04}) ||
		bytes.HasPrefix(head, []byte("NPVL")) ||
		bytes.HasPrefix(head, []byte("APVL")) ||
		bytes.HasPrefix(head, []byte("APERTURE")) ||
		bytes.HasPrefix(head, []byte("NPVAULT")) {
		return nil
	}

	trimmed := bytes.TrimSpace(head)
	if len(trimmed) > 0 && trimmed[0] == '{' {
		raw, err := readBoundedFile(path, min(maxBytes, 32<<20))
		if err != nil {
			return err
		}
		var probe map[string]any
		if err := json.Unmarshal(raw, &probe); err != nil {
			return fmt.Errorf("dnd: corrupt JSON in .aperture project: %w", err)
		}
		if len(probe) == 0 {
			return errors.New("dnd: empty JSON object in .aperture project")
		}
		return nil
	}

	return errors.New("dnd: unrecognized or corrupt .aperture container header")
}

// ParseAirfoilDatBytes validates and parses either Selig (TE->LE->TE) or Lednicer
// (count header + upper LE->TE + lower LE->TE) airfoil .dat files into a portable AirfoilSpec.
func ParseAirfoilDatBytes(filename string, data []byte) (model.AirfoilSpec, *airfoil.Section, error) {
	if err := rejectBinaryTextBytes("airfoil .dat", data); err != nil {
		return model.AirfoilSpec{}, nil, err
	}

	sc := bufio.NewScanner(bytes.NewReader(data))
	var header string
	var pairs [][2]float64
	headerDone := false

	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) == 2 {
			x, errX := strconv.ParseFloat(fields[0], 64)
			y, errY := strconv.ParseFloat(fields[1], 64)
			if errX == nil && errY == nil {
				if math.IsNaN(x) || math.IsInf(x, 0) || math.IsNaN(y) || math.IsInf(y, 0) {
					return model.AirfoilSpec{}, nil, errors.New("dnd: non-finite coordinate in airfoil .dat")
				}
				pairs = append(pairs, [2]float64{x, y})
				headerDone = true
				continue
			}
		}
		if !headerDone && header == "" {
			header = line
			continue
		}
		return model.AirfoilSpec{}, nil, fmt.Errorf("dnd: malformed coordinate line %q in airfoil .dat", line)
	}
	if err := sc.Err(); err != nil {
		return model.AirfoilSpec{}, nil, fmt.Errorf("dnd: scan airfoil .dat: %w", err)
	}
	if len(pairs) < 6 {
		return model.AirfoilSpec{}, nil, errors.New("dnd: insufficient coordinate pairs in airfoil .dat")
	}

	name := strings.TrimSpace(header)
	if name == "" {
		name = strings.TrimSuffix(filepath.Base(filename), filepath.Ext(filename))
	}
	if name == "" {
		name = "ImportedAirfoil"
	}

	canonicalText := normalizeSeligOrLednicer(name, pairs)
	if canonicalText == "" {
		return model.AirfoilSpec{}, nil, errors.New("dnd: airfoil coordinates out of physical bounds")
	}

	sec, err := airfoil.ParseSelig(strings.NewReader(canonicalText))
	if err != nil {
		return model.AirfoilSpec{}, nil, fmt.Errorf("dnd: parse airfoil .dat: %w", err)
	}
	if sec.ThicknessRatio <= 1e-4 || sec.ThicknessRatio > 0.60 || math.IsNaN(sec.ThicknessRatio) {
		return model.AirfoilSpec{}, nil, fmt.Errorf("dnd: implausible airfoil thickness ratio %.4f", sec.ThicknessRatio)
	}

	code := strings.TrimSpace(sec.ID)
	if code == "" {
		code = name
	}
	return model.AirfoilSpec{
		Type:     "selig",
		Code:     code,
		FileRef:  canonicalText,
		ThickMax: sec.ThicknessRatio,
	}, sec, nil
}

func normalizeSeligOrLednicer(name string, pairs [][2]float64) string {
	// Detect Lednicer count line: first numeric pair is integer (N_upper, N_lower) >= 3
	// whose sum equals len(pairs)-1, followed by LE->TE upper and LE->TE lower blocks.
	first := pairs[0]
	nu := int(math.Round(first[0]))
	nl := int(math.Round(first[1]))
	if nu >= 3 && nl >= 3 &&
		math.Abs(first[0]-float64(nu)) < 1e-9 &&
		math.Abs(first[1]-float64(nl)) < 1e-9 &&
		nu+nl == len(pairs)-1 {
		upper := pairs[1 : 1+nu]
		lower := pairs[1+nu:]
		if validAirfoilCoordRange(upper) && validAirfoilCoordRange(lower) {
			var b strings.Builder
			b.WriteString(name)
			b.WriteByte('\n')
			for i := len(upper) - 1; i >= 0; i-- {
				fmt.Fprintf(&b, " %10.6f %10.6f\n", upper[i][0], upper[i][1])
			}
			startLower := 0
			if len(lower) > 0 && math.Hypot(lower[0][0]-upper[0][0], lower[0][1]-upper[0][1]) < 1e-6 {
				startLower = 1
			}
			for i := startLower; i < len(lower); i++ {
				fmt.Fprintf(&b, " %10.6f %10.6f\n", lower[i][0], lower[i][1])
			}
			return strings.TrimSpace(b.String())
		}
	}

	if !validAirfoilCoordRange(pairs) {
		return ""
	}
	var b strings.Builder
	b.WriteString(name)
	b.WriteByte('\n')
	for _, pt := range pairs {
		fmt.Fprintf(&b, " %10.6f %10.6f\n", pt[0], pt[1])
	}
	return strings.TrimSpace(b.String())
}

func validAirfoilCoordRange(pts [][2]float64) bool {
	if len(pts) < 3 {
		return false
	}
	minX, maxX := pts[0][0], pts[0][0]
	for _, p := range pts {
		if math.IsNaN(p[0]) || math.IsInf(p[0], 0) || math.IsNaN(p[1]) || math.IsInf(p[1], 0) {
			return false
		}
		if p[0] < -0.5 || p[0] > 2.0 || math.Abs(p[1]) > 1.0 {
			return false
		}
		minX = math.Min(minX, p[0])
		maxX = math.Max(maxX, p[0])
	}
	return (maxX - minX) >= 0.5
}

// ParseAndValidateMotorBytes validates a RASP (.eng) or RockSim (.rse) thrust curve,
// rejecting binary garbage, negative time/thrust, or zero-impulse curves.
func ParseAndValidateMotorBytes(filename string, data []byte) (*mission.RocketMotor, error) {
	if err := rejectBinaryTextBytes("motor file", data); err != nil {
		return nil, err
	}
	ext := strings.ToLower(filepath.Ext(filename))
	trimmed := bytes.TrimSpace(data)
	if ext == ".rse" && !bytes.HasPrefix(trimmed, []byte("<")) {
		return nil, errors.New("dnd: .rse file must be valid RockSim XML")
	}
	if ext == ".eng" && bytes.HasPrefix(trimmed, []byte("<")) {
		return nil, errors.New("dnd: .eng file contains XML instead of RASP motor table")
	}

	motor, err := mission.ParseMotorFile(filename, data)
	if err != nil {
		return nil, fmt.Errorf("dnd: parse motor %q: %w", filename, err)
	}
	if motor == nil || len(motor.Samples) < 2 {
		return nil, errors.New("dnd: motor curve requires at least 2 time/thrust samples")
	}
	if math.IsNaN(motor.BurnTimeS) || math.IsInf(motor.BurnTimeS, 0) || motor.BurnTimeS <= 0 {
		return nil, errors.New("dnd: motor burn time must be finite and positive")
	}
	if math.IsNaN(motor.PeakThrustN) || math.IsInf(motor.PeakThrustN, 0) || motor.PeakThrustN <= 0 {
		return nil, errors.New("dnd: motor peak thrust must be finite and positive")
	}

	prevT := -1.0
	hasPositiveThrust := false
	for _, s := range motor.Samples {
		if math.IsNaN(s.TimeS) || math.IsInf(s.TimeS, 0) || s.TimeS < 0 {
			return nil, fmt.Errorf("dnd: invalid sample time %v in motor file", s.TimeS)
		}
		if math.IsNaN(s.ThrustN) || math.IsInf(s.ThrustN, 0) || s.ThrustN < 0 {
			return nil, fmt.Errorf("dnd: invalid sample thrust %v in motor file", s.ThrustN)
		}
		if s.TimeS < prevT {
			return nil, errors.New("dnd: motor sample timestamps must be non-decreasing")
		}
		if s.ThrustN > 0 {
			hasPositiveThrust = true
		}
		prevT = s.TimeS
	}
	if !hasPositiveThrust {
		return nil, errors.New("dnd: motor thrust curve has zero positive thrust samples")
	}
	return motor, nil
}

func validateCADEnvelopeHeader(path, ext string, maxBytes int64) error {
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("dnd: open CAD file: %w", err)
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return fmt.Errorf("dnd: stat CAD file: %w", err)
	}
	if info.Size() > maxBytes {
		return fmt.Errorf("dnd: CAD file exceeds %d byte limit", maxBytes)
	}

	head := make([]byte, min(int64(8192), info.Size()))
	n, err := io.ReadFull(f, head)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return fmt.Errorf("dnd: read CAD header: %w", err)
	}
	head = head[:n]

	switch ext {
	case ".step", ".stp":
		if bytes.IndexByte(head, 0) >= 0 {
			return errors.New("dnd: binary NUL byte rejected in STEP file")
		}
		text := string(head)
		if !strings.Contains(text, "ISO-10303-21;") || !strings.Contains(text, "HEADER;") {
			return errors.New("dnd: missing ISO-10303-21 STEP header")
		}
		return nil
	case ".stl":
		// Check binary STL exact size relation first: 80-byte header + uint32 count + 50*count bytes.
		if info.Size() >= 84 && len(head) >= 84 {
			triCount := uint64(binary.LittleEndian.Uint32(head[80:84]))
			if triCount > 0 && triCount <= cadimport.MaxTriangles && int64(84+50*triCount) == info.Size() {
				// Validate finite float32 coordinates on the first triangle in the header buffer.
				if len(head) >= 134 {
					for off := 84; off < 120; off += 4 {
						v := math.Float32frombits(binary.LittleEndian.Uint32(head[off : off+4]))
						if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
							return errors.New("dnd: non-finite float32 vertex in binary STL")
						}
					}
				}
				return nil
			}
		}
		// Otherwise require valid ASCII STL text ("solid" + "facet" + "vertex").
		if err := rejectBinaryTextBytes("ASCII STL", head); err != nil {
			return errors.New("dnd: corrupt STL header (neither valid binary STL nor ASCII STL)")
		}
		lower := strings.ToLower(strings.TrimSpace(string(head)))
		if !strings.HasPrefix(lower, "solid") || !strings.Contains(lower, "facet") || !strings.Contains(lower, "vertex") {
			return errors.New("dnd: missing facet/vertex records in ASCII STL")
		}
		return nil
	default:
		return fmt.Errorf("dnd: unsupported CAD extension %q", ext)
	}
}

func validatePNGFile(path string, maxBytes int64) (image.Config, error) {
	f, err := os.Open(path)
	if err != nil {
		return image.Config{}, fmt.Errorf("dnd: open PNG: %w", err)
	}
	defer f.Close()

	var magic [8]byte
	if _, err := io.ReadFull(f, magic[:]); err != nil {
		return image.Config{}, fmt.Errorf("dnd: PNG too short: %w", err)
	}
	if magic != pngMagicHeader {
		return image.Config{}, errors.New("dnd: invalid PNG magic signature")
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return image.Config{}, fmt.Errorf("dnd: seek PNG: %w", err)
	}

	cfg, err := png.DecodeConfig(io.LimitReader(f, maxBytes))
	if err != nil {
		return image.Config{}, fmt.Errorf("dnd: corrupt PNG header: %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxDropPNGDimensionPx || cfg.Height > maxDropPNGDimensionPx {
		return image.Config{}, fmt.Errorf("dnd: PNG dimensions %dx%d out of bounds (max %d)", cfg.Width, cfg.Height, maxDropPNGDimensionPx)
	}
	if int64(cfg.Width)*int64(cfg.Height) > maxDropPNGTotalPixels {
		return image.Config{}, fmt.Errorf("dnd: PNG pixel count %dx%d exceeds safety cap", cfg.Width, cfg.Height)
	}
	return cfg, nil
}
