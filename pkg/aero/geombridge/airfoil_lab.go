package geombridge

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l1"
	"github.com/NullPunktsystems/Aperture/pkg/geom/airfoil"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

// WingAirfoilLabResult holds L1 viscous polars for the active wing's root and tip airfoils (#100).
type WingAirfoilLabResult struct {
	WingID      string            `json:"wing_id"`
	WingName    string            `json:"wing_name"`
	Mach        float64           `json:"mach"`
	RootRe      float64           `json:"root_re"`
	TipRe       float64           `json:"tip_re"`
	RootSpec    model.AirfoilSpec `json:"root_spec"`
	TipSpec     model.AirfoilSpec `json:"tip_spec"`
	RootLabel   string            `json:"root_label"`
	TipLabel    string            `json:"tip_label"`
	RootPolar   *l1.PolarResult   `json:"root_polar"`
	TipPolar    *l1.PolarResult   `json:"tip_polar"`
	SameSection bool              `json:"same_section"`
}

func airfoilSpecLabel(spec model.AirfoilSpec) string {
	t := strings.ToUpper(strings.TrimSpace(spec.Type))
	if t == "" {
		t = "NACA4"
	}
	if spec.Code != "" {
		return fmt.Sprintf("%s %s", t, spec.Code)
	}
	if spec.FileRef != "" {
		return spec.FileRef
	}
	return t
}

func airfoilSpecToAeroSection(spec model.AirfoilSpec) (*aero.AirfoilSection, error) {
	sec, err := airfoil.FromSpec(spec, 65)
	if err != nil {
		return nil, err
	}
	return &aero.AirfoilSection{
		ID:             airfoilSpecLabel(spec),
		Points:         sec.Points,
		Chord:          1.0,
		ThicknessRatio: sec.ThicknessRatio,
		MaxThickXC:     sec.MaxThickX,
		CamberRatio:    sec.CamberRatio,
		TEGap:          sec.TEGap,
		Supercritical:  strings.EqualFold(spec.Type, "sc2"),
	}, nil
}

func selectActiveWing(m *model.AircraftModel, wingIdx int) (model.WingSpec, bool) {
	if m == nil || len(m.Geometry.Wings) == 0 {
		return model.WingSpec{}, false
	}
	if wingIdx >= 0 && wingIdx < len(m.Geometry.Wings) {
		return m.Geometry.Wings[wingIdx], true
	}
	for _, w := range m.Geometry.Wings {
		role := strings.ToLower(strings.TrimSpace(w.Role))
		if role == "main_wing" || role == "wing" {
			return w, true
		}
	}
	return m.Geometry.Wings[0], true
}

// RunActiveWingAirfoilLab runs l1.SolvePolar on the active wing's root and tip airfoils
// (supporting NACA, CST, SC(2), biconvex, diamond, and imported Selig .dat airfoils) (#100).
func RunActiveWingAirfoilLab(ctx context.Context, m *model.AircraftModel, wingIdx int, mach, re float64, alphasDeg []float64) (*WingAirfoilLabResult, error) {
	if m == nil {
		return nil, errors.New("geombridge: nil AircraftModel")
	}
	if !finiteFloat(mach) || !finiteFloat(re) {
		return nil, errors.New("geombridge: non-finite Mach or Reynolds number")
	}
	w, ok := selectActiveWing(m, wingIdx)
	if !ok || len(w.Sections) == 0 {
		return nil, errors.New("geombridge: no active wing sections for Airfoil Lab")
	}
	if re <= 0 {
		re = 1e6
	}
	if mach < 0 {
		mach = 0
	}
	if mach > 0.85 {
		mach = 0.85
	}
	if len(alphasDeg) == 0 {
		alphasDeg = []float64{-4, -2, 0, 2, 4, 6, 8, 10, 12, 14, 16}
	}

	rootSecSpec := w.Sections[0].Airfoil
	tipSecSpec := w.Sections[len(w.Sections)-1].Airfoil
	rootChord := math.Max(1e-3, w.Sections[0].Chord)
	tipChord := math.Max(1e-3, w.Sections[len(w.Sections)-1].Chord)
	tipRe := math.Max(2e4, re*(tipChord/rootChord))

	rootAeroSec, err := airfoilSpecToAeroSection(rootSecSpec)
	if err != nil {
		return nil, fmt.Errorf("geombridge: root airfoil %q: %w", airfoilSpecLabel(rootSecSpec), err)
	}
	rootPolar, err := l1.SolveSectionPolarDeg(ctx, rootAeroSec, mach, re, alphasDeg)
	if err != nil {
		return nil, fmt.Errorf("geombridge: root l1.SolvePolar: %w", err)
	}

	sameSpec := rootSecSpec.Type == tipSecSpec.Type &&
		rootSecSpec.Code == tipSecSpec.Code &&
		rootSecSpec.FileRef == tipSecSpec.FileRef &&
		len(rootSecSpec.UpperCST) == len(tipSecSpec.UpperCST) &&
		len(rootSecSpec.LowerCST) == len(tipSecSpec.LowerCST)
	sameRe := math.Abs(tipRe-re) <= 0.05*re

	var tipPolar *l1.PolarResult
	if sameSpec && sameRe {
		tipPolar = rootPolar
	} else {
		tipAeroSec, err := airfoilSpecToAeroSection(tipSecSpec)
		if err != nil {
			return nil, fmt.Errorf("geombridge: tip airfoil %q: %w", airfoilSpecLabel(tipSecSpec), err)
		}
		tipPolar, err = l1.SolveSectionPolarDeg(ctx, tipAeroSec, mach, tipRe, alphasDeg)
		if err != nil {
			return nil, fmt.Errorf("geombridge: tip l1.SolvePolar: %w", err)
		}
	}

	return &WingAirfoilLabResult{
		WingID:      w.ID,
		WingName:    w.Name,
		Mach:        mach,
		RootRe:      re,
		TipRe:       tipRe,
		RootSpec:    rootSecSpec,
		TipSpec:     tipSecSpec,
		RootLabel:   airfoilSpecLabel(rootSecSpec),
		TipLabel:    airfoilSpecLabel(tipSecSpec),
		RootPolar:   rootPolar,
		TipPolar:    tipPolar,
		SameSection: sameSpec && sameRe,
	}, nil
}
