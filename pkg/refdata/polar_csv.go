package refdata

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	// MaxPolarCSVBytes caps external wind-tunnel/flight-test CSV imports to 4 MiB.
	MaxPolarCSVBytes = 4 << 20
	// MaxPolarCSVRows caps parsed polar samples per dataset.
	MaxPolarCSVRows = 20000
)

// PolarDataset holds a validated wind-tunnel or flight-test aerodynamic polar
// (alpha, CL, CD, optional Cm, and derived L/D) for live chart overlay.
type PolarDataset struct {
	Name     string    `json:"name"`
	AlphaDeg []float64 `json:"alpha_deg"`
	CL       []float64 `json:"cl"`
	CD       []float64 `json:"cd"`
	Cm       []float64 `json:"cm,omitempty"`
	LD       []float64 `json:"ld,omitempty"`
	HasCm    bool      `json:"has_cm"`
}

// Valid reports whether the dataset contains at least two finite polar points.
func (d *PolarDataset) Valid() bool {
	return d != nil && len(d.AlphaDeg) >= 2 && len(d.CL) == len(d.AlphaDeg) && len(d.CD) == len(d.AlphaDeg)
}

// LoadPolarCSVFile reads and parses a bounded CSV polar file from disk.
func LoadPolarCSVFile(path string) (*PolarDataset, error) {
	clean := filepath.Clean(strings.TrimSpace(path))
	if clean == "" || clean == "." {
		return nil, errors.New("refdata: empty polar CSV path")
	}
	f, err := os.Open(clean)
	if err != nil {
		return nil, fmt.Errorf("refdata: open polar CSV: %w", err)
	}
	defer f.Close()
	name := strings.TrimSuffix(filepath.Base(clean), filepath.Ext(clean))
	return ParsePolarCSV(name, f)
}

// ParsePolarCSV parses an external wind-tunnel or flight-test CSV polar with
// flexible header matching (alpha, CL, CD, optional Cm), finite-value validation,
// and strict size/row caps.
func ParsePolarCSV(name string, r io.Reader) (*PolarDataset, error) {
	if r == nil {
		return nil, errors.New("refdata: nil polar CSV reader")
	}
	limited := io.LimitReader(r, MaxPolarCSVBytes+1)
	raw, err := io.ReadAll(limited)
	if err != nil {
		return nil, fmt.Errorf("refdata: read polar CSV: %w", err)
	}
	if len(raw) > MaxPolarCSVBytes {
		return nil, fmt.Errorf("refdata: polar CSV exceeds %d byte limit", MaxPolarCSVBytes)
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, errors.New("refdata: empty polar CSV")
	}

	cr := csv.NewReader(bytes.NewReader(raw))
	cr.Comment = '#'
	cr.FieldsPerRecord = -1
	cr.TrimLeadingSpace = true

	var (
		colAlpha = -1
		colCL    = -1
		colCD    = -1
		colCm    = -1
		headerOK bool
		ds       = &PolarDataset{Name: strings.TrimSpace(name)}
	)
	if ds.Name == "" {
		ds.Name = "Ref Polar"
	}

	for {
		rec, rerr := cr.Read()
		if errors.Is(rerr, io.EOF) {
			break
		}
		if rerr != nil {
			return nil, fmt.Errorf("refdata: parse polar CSV: %w", rerr)
		}
		if len(rec) == 0 {
			continue
		}
		if !headerOK {
			aIdx, clIdx, cdIdx, cmIdx := matchPolarHeaders(rec)
			if aIdx >= 0 && clIdx >= 0 && cdIdx >= 0 {
				colAlpha, colCL, colCD, colCm = aIdx, clIdx, cdIdx, cmIdx
				headerOK = true
				continue
			}
			// Allow headerless 3- or 4-column numeric CSV: alpha, CL, CD [, Cm].
			if len(rec) >= 3 && isNumericToken(rec[0]) && isNumericToken(rec[1]) && isNumericToken(rec[2]) {
				colAlpha, colCL, colCD = 0, 1, 2
				if len(rec) >= 4 && isNumericToken(rec[3]) {
					colCm = 3
				}
				headerOK = true
			} else {
				continue
			}
		}

		if len(ds.AlphaDeg) >= MaxPolarCSVRows {
			return nil, fmt.Errorf("refdata: polar CSV exceeds %d row limit", MaxPolarCSVRows)
		}
		a, err := parseFiniteCSVCell(rec, colAlpha)
		if err != nil {
			return nil, fmt.Errorf("refdata: alpha row %d: %w", len(ds.AlphaDeg)+1, err)
		}
		cl, err := parseFiniteCSVCell(rec, colCL)
		if err != nil {
			return nil, fmt.Errorf("refdata: CL row %d: %w", len(ds.AlphaDeg)+1, err)
		}
		cd, err := parseFiniteCSVCell(rec, colCD)
		if err != nil {
			return nil, fmt.Errorf("refdata: CD row %d: %w", len(ds.AlphaDeg)+1, err)
		}
		if cd < 0 {
			return nil, fmt.Errorf("refdata: negative CD %g at row %d", cd, len(ds.AlphaDeg)+1)
		}

		ds.AlphaDeg = append(ds.AlphaDeg, a)
		ds.CL = append(ds.CL, cl)
		ds.CD = append(ds.CD, cd)
		ld := 0.0
		if cd > 1e-6 {
			ld = cl / cd
		}
		ds.LD = append(ds.LD, ld)

		if colCm >= 0 && colCm < len(rec) && strings.TrimSpace(rec[colCm]) != "" {
			cm, cmErr := parseFiniteCSVCell(rec, colCm)
			if cmErr != nil {
				return nil, fmt.Errorf("refdata: Cm row %d: %w", len(ds.AlphaDeg), cmErr)
			}
			ds.Cm = append(ds.Cm, cm)
			ds.HasCm = true
		}
	}

	if !headerOK {
		return nil, errors.New("refdata: polar CSV missing required columns (alpha, CL, CD)")
	}
	if len(ds.AlphaDeg) < 2 {
		return nil, errors.New("refdata: polar CSV requires at least 2 valid data rows")
	}
	if ds.HasCm && len(ds.Cm) != len(ds.AlphaDeg) {
		ds.HasCm = false
		ds.Cm = nil
	}
	return ds, nil
}

func normalizePolarHeader(s string) string {
	s = strings.TrimSpace(strings.TrimPrefix(s, "\uFEFF"))
	s = strings.ToLower(s)
	repl := strings.NewReplacer(" ", "", "_", "", "-", "", "(deg)", "", "[deg]", "", "(", "", ")", "")
	return repl.Replace(s)
}

func matchPolarHeaders(rec []string) (alphaIdx, clIdx, cdIdx, cmIdx int) {
	alphaIdx, clIdx, cdIdx, cmIdx = -1, -1, -1, -1
	for i, raw := range rec {
		h := normalizePolarHeader(raw)
		switch h {
		case "alpha", "alphadeg", "aoa", "aoadeg", "angleofattack", "a":
			if alphaIdx < 0 {
				alphaIdx = i
			}
		case "cl", "cltotal", "liftcoeff", "liftcoefficient":
			if clIdx < 0 {
				clIdx = i
			}
		case "cd", "cdtotal", "dragcoeff", "dragcoefficient":
			if cdIdx < 0 {
				cdIdx = i
			}
		case "cm", "cmpitch", "cm0", "pitchingmoment", "momentcoeff":
			if cmIdx < 0 {
				cmIdx = i
			}
		}
	}
	return
}

func isNumericToken(s string) bool {
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return err == nil && !math.IsNaN(v) && !math.IsInf(v, 0)
}

func parseFiniteCSVCell(rec []string, idx int) (float64, error) {
	if idx < 0 || idx >= len(rec) {
		return 0, errors.New("missing column")
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(rec[idx]), 64)
	if err != nil {
		return 0, err
	}
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, errors.New("non-finite value")
	}
	return v, nil
}
