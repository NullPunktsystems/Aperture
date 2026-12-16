package l1

import (
	"context"
	"errors"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
)

// SolveSectionPolarDeg runs SolvePolar over angles of attack specified in degrees
// using DefaultConfig() (viscous IBL enabled).
func SolveSectionPolarDeg(ctx context.Context, sec *aero.AirfoilSection, mach, re float64, alphasDeg []float64) (*PolarResult, error) {
	if sec == nil {
		return nil, errors.New("l1: nil airfoil section")
	}
	if len(alphasDeg) == 0 {
		alphasDeg = []float64{-4, -2, 0, 2, 4, 6, 8, 10, 12, 14, 16}
	}
	alphasRad := make([]float64, len(alphasDeg))
	for i, a := range alphasDeg {
		if math.IsNaN(a) || math.IsInf(a, 0) {
			return nil, errors.New("l1: non-finite alpha degree value")
		}
		alphasRad[i] = a * math.Pi / 180.0
	}
	return SolvePolar(ctx, sec, mach, re, alphasRad, DefaultConfig())
}

// EstimateSectionClMax evaluates the 2D viscous airfoil solver on a compact high-AoA grid
// to determine the local section Cl_max(Re, Mach) and stall angle [deg] (#97).
func EstimateSectionClMax(ctx context.Context, sec *aero.AirfoilSection, mach, re float64) (clMax, alphaStallDeg float64, err error) {
	if sec == nil {
		return 1.35, 14.0, errors.New("l1: nil airfoil section")
	}
	alphasDeg := []float64{6, 9, 11, 13, 15, 17, 19}
	pol, err := SolveSectionPolarDeg(ctx, sec, mach, re, alphasDeg)
	if err != nil || pol == nil {
		return 1.35, 14.0, err
	}
	clMax = pol.ClMax
	alphaStallDeg = pol.AlphaStall * 180.0 / math.Pi
	if math.IsNaN(clMax) || math.IsInf(clMax, 0) || clMax < 0.4 {
		clMax = 1.35
	}
	if clMax > 2.4 {
		clMax = 2.4
	}
	if math.IsNaN(alphaStallDeg) || math.IsInf(alphaStallDeg, 0) || alphaStallDeg <= 2.0 {
		alphaStallDeg = 14.0
	}
	return clMax, alphaStallDeg, nil
}
