// Native OS drag-and-drop validation and domain parsing for Aperture,
// backed by Gongjang-core/pkg/ui/dnd.
package main

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"image"
	"math"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/NullPunktsystems/Aperture/internal/ui/panels"
	cadimport "github.com/NullPunktsystems/Aperture/pkg/cad/import"
	"github.com/NullPunktsystems/Aperture/pkg/geom/airfoil"
	"github.com/NullPunktsystems/Aperture/pkg/mission"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	corednd "github.com/NullPunktsystems/Gongjang-core/pkg/ui/dnd"
)

const (
	MaxDropTextAssetBytes = corednd.MaxDropTextAssetBytes
	MaxDropPNGBytes       = corednd.MaxDropPNGBytes
	MaxDropCADBytes       = corednd.MaxDropCADBytes
	MaxDropProjectBytes   = corednd.MaxDropProjectBytes

	MaxDropPNGDimensionPx    = corednd.MaxDropPNGDimensionPx
	MaxDropPNGTotalPixels    = corednd.MaxDropPNGTotalPixels
	defaultDropQueueCap      = corednd.DefaultDropQueueCap
	maxDropEventPayloadBytes = corednd.MaxDropEventPayloadBytes
)

var pngMagicHeader = [8]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}

var (
	ErrDropQueueFull      = corednd.ErrDropQueueFull
	ErrDropRouterClosed   = corednd.ErrDropRouterClosed
	ErrUnsupportedDropExt = corednd.ErrUnsupportedDropExt

	ParseDropPayload = corednd.ParseDropPayload
)

type DropActionKind = corednd.DropActionKind

const (
	DropActionOpenProject       DropActionKind = "open_project"        // .aperture
	DropActionImportAirfoil     DropActionKind = "import_airfoil"      // .dat
	DropActionImportMotor       DropActionKind = "import_motor"        // .eng, .rse
	DropActionImportCADEnvelope DropActionKind = "import_cad_envelope" // .step, .stp, .stl
	DropActionCalibrateBackdrop DropActionKind = "calibrate_backdrop"  // .png
)

type DropValidationOptions struct {
	AllowedRoot             string
	AllowUnconfinedSymlinks bool
	TargetBackdropPlane     panels.RefPlaneAxis
	TargetEnvelopeKind      cadimport.EnvelopeKind
}

type ValidatedDrop struct {
	Action      DropActionKind
	Extension   string
	CleanPath   string
	SizeBytes   int64
	IsDirectory bool

	AirfoilSpec *model.AirfoilSpec
	Motor       *mission.RocketMotor
	MotorRaw    []byte
	PNGConfig   image.Config
	Envelope    cadimport.EnvelopeKind
	PlaneAxis   panels.RefPlaneAxis
}

type parsedMotorDrop struct {
	motor *mission.RocketMotor
	raw   []byte
}

type apertureDropMeta struct {
	plane    panels.RefPlaneAxis
	envelope cadimport.EnvelopeKind
}

var apertureProjectMarkers = []string{
	"project.json", "aircraft.json", "model.json", "manifest.json", "vault.header", "vault.json",
}

var apertureProjectMagic = [][]byte{
	{'P', 'K', 0x03, 0x04},
	[]byte("NPVL"),
	[]byte("APVL"),
	[]byte("APERTURE"),
	[]byte("NPVAULT"),
}

func apertureDropExtensions() corednd.ExtensionRegistry {
	motorRule := corednd.ExtensionRule{
		Action:   DropActionImportMotor,
		MaxBytes: MaxDropTextAssetBytes,
		Validate: func(path string, maxBytes int64, _ bool) (any, error) {
			raw, err := corednd.ReadBoundedFile(path, maxBytes)
			if err != nil {
				return nil, err
			}
			m, err := ParseAndValidateMotorBytes(filepath.Base(path), raw)
			if err != nil {
				return nil, err
			}
			return parsedMotorDrop{motor: m, raw: raw}, nil
		},
	}
	cadRule := func(ext string) corednd.ExtensionRule {
		return corednd.ExtensionRule{
			Action:   DropActionImportCADEnvelope,
			MaxBytes: MaxDropCADBytes,
			Validate: func(path string, maxBytes int64, _ bool) (any, error) {
				return nil, corednd.ValidateCADHeader(path, ext, maxBytes, corednd.DefaultMaxSTLTris)
			},
		}
	}
	return corednd.ExtensionRegistry{
		".aperture": {
			Action:         DropActionOpenProject,
			MaxBytes:       MaxDropProjectBytes,
			AllowDirectory: true,
			Validate: func(path string, maxBytes int64, isDir bool) (any, error) {
				if isDir {
					return nil, corednd.ValidateProjectDir(path, apertureProjectMarkers)
				}
				return nil, corednd.ValidateContainerHeader(path, maxBytes, apertureProjectMagic, true)
			},
		},
		".dat": {
			Action:   DropActionImportAirfoil,
			MaxBytes: MaxDropTextAssetBytes,
			Validate: func(path string, maxBytes int64, _ bool) (any, error) {
				raw, err := corednd.ReadBoundedFile(path, maxBytes)
				if err != nil {
					return nil, err
				}
				spec, _, err := ParseAirfoilDatBytes(filepath.Base(path), raw)
				if err != nil {
					return nil, err
				}
				return &spec, nil
			},
		},
		".eng":  motorRule,
		".rse":  motorRule,
		".step": cadRule(".step"),
		".stp":  cadRule(".stp"),
		".stl":  cadRule(".stl"),
		".png": {
			Action:   DropActionCalibrateBackdrop,
			MaxBytes: MaxDropPNGBytes,
			Validate: func(path string, maxBytes int64, _ bool) (any, error) {
				return corednd.ValidatePNGFile(path, maxBytes)
			},
		},
	}
}

func toCoreValidationOptions(opts DropValidationOptions) corednd.DropValidationOptions {
	env := opts.TargetEnvelopeKind
	if env == "" {
		env = cadimport.EnvelopeKeepOut
	}
	return corednd.DropValidationOptions{
		AllowedRoot:             opts.AllowedRoot,
		AllowUnconfinedSymlinks: opts.AllowUnconfinedSymlinks,
		Extensions:              apertureDropExtensions(),
		Metadata:                apertureDropMeta{plane: opts.TargetBackdropPlane, envelope: env},
	}
}

func fromCoreValidatedDrop(d corednd.ValidatedDrop) ValidatedDrop {
	out := ValidatedDrop{
		Action:      d.Action,
		Extension:   d.Extension,
		CleanPath:   d.CleanPath,
		SizeBytes:   d.SizeBytes,
		IsDirectory: d.IsDirectory,
		Envelope:    cadimport.EnvelopeKeepOut,
	}
	if meta, ok := d.Metadata.(apertureDropMeta); ok {
		out.PlaneAxis = meta.plane
		if meta.envelope != "" {
			out.Envelope = meta.envelope
		}
	}
	switch p := d.Parsed.(type) {
	case *model.AirfoilSpec:
		out.AirfoilSpec = p
	case parsedMotorDrop:
		out.Motor = p.motor
		out.MotorRaw = p.raw
	case image.Config:
		out.PNGConfig = p
	}
	return out
}

func MaxDropBytes(ext string) int64 {
	if rule, ok := apertureDropExtensions()[strings.ToLower(strings.TrimSpace(ext))]; ok {
		return rule.MaxBytes
	}
	return 0
}

func ClassifyDropExtension(path string) (DropActionKind, string, error) {
	rule, ext, err := apertureDropExtensions().Lookup(path)
	if err != nil {
		return "", ext, err
	}
	return rule.Action, ext, nil
}

func ValidateAndClassifyDrop(rawPath string, opts DropValidationOptions) (ValidatedDrop, error) {
	res, err := corednd.ValidateAndClassifyDrop(rawPath, toCoreValidationOptions(opts))
	if err != nil {
		return ValidatedDrop{}, err
	}
	return fromCoreValidatedDrop(res), nil
}

// ParseAirfoilDatBytes validates and parses either Selig (TE->LE->TE) or Lednicer
// (count header + upper LE->TE + lower LE->TE) airfoil .dat files into a portable AirfoilSpec.
func ParseAirfoilDatBytes(filename string, data []byte) (model.AirfoilSpec, *airfoil.Section, error) {
	if err := corednd.RejectBinaryTextBytes("airfoil .dat", data); err != nil {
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
	if err := corednd.RejectBinaryTextBytes("motor file", data); err != nil {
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
