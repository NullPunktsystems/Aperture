package highspeed

import "math"

// EvaluateBarrowmanAtBurn evaluates Barrowman rocket aerodynamics at a given
// propellant burn fraction in [0, 1] (0 = wet liftoff, 1 = dry burnout),
// linearly shifting CG from XCGWetM to XCGDryM and setting PoweredBurn.
func EvaluateBarrowmanAtBurn(spec RocketBodySpec, mach, altM, burnFrac float64, powered bool) RocketAeroResult {
	if math.IsNaN(burnFrac) || math.IsInf(burnFrac, 0) {
		burnFrac = 0
	}
	if burnFrac < 0 {
		burnFrac = 0
	} else if burnFrac > 1 {
		burnFrac = 1
	}
	s := spec
	s.PoweredBurn = powered
	res := EvaluateBarrowmanRocket(s, mach, altM)
	xcg := spec.XCGWetM + burnFrac*(spec.XCGDryM-spec.XCGWetM)
	if !math.IsNaN(xcg) && !math.IsInf(xcg, 0) && res.CaliberD > 1e-6 {
		res.XCGWet = xcg
		res.StaticMarginWetCal = (res.XCP - xcg) / res.CaliberD
	}
	return res
}

// RocketRefAreaM2 returns the reference body cross-sectional area pi*D^2/4 [m^2].
func RocketRefAreaM2(spec RocketBodySpec) float64 {
	d := spec.BodyDiaM
	if math.IsNaN(d) || math.IsInf(d, 0) || d < 1e-3 {
		d = 1e-3
	}
	return 0.25 * math.Pi * d * d
}
