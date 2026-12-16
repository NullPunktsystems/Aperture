package geombridge

import (
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/aero/highspeed"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	coremass "github.com/NullPunktsystems/Gongjang-core/pkg/mass"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// IsRocketModel reports whether m should activate Rocket Barrowman aero mode:
// true when Classification == "rocket" OR when the vehicle has at least one
// fuselage/nosecone and fins (RadialCount >= 2 or only fin/vstab roles) with no main_wing.
func IsRocketModel(m *model.AircraftModel) bool {
	if m == nil {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(m.Meta.Classification), "rocket") {
		return true
	}
	if len(m.Geometry.Fuselages) == 0 || len(m.Geometry.Wings) == 0 {
		return false
	}
	hasMainWing := false
	hasRadialOrFin := false
	for _, w := range m.Geometry.Wings {
		role := strings.ToLower(strings.TrimSpace(w.Role))
		if w.RadialCount >= 2 {
			hasRadialOrFin = true
		} else if role == "main_wing" || role == "wing" {
			hasMainWing = true
		} else if role == "vstab" || role == "fin" {
			hasRadialOrFin = true
		}
	}
	return !hasMainWing && hasRadialOrFin
}

// ComputeRocketWetDryCG computes total Wet mass/X_CG (with fuel & rocket propellant)
// and Dry burnout mass/X_CG (with fuel/propellant depleted) via Gongjang-core/pkg/mass.
func ComputeRocketWetDryCG(m *model.AircraftModel) (wetMassKg, wetCGX, dryMassKg, dryCGX float64) {
	if m == nil {
		return 0, 0, 0, 0
	}
	items := make([]coremass.WetDryItem, 0, len(m.MassItems)+len(m.Propulsion))
	for _, it := range m.MassItems {
		items = append(items, coremass.WetDryItem{
			ID:         it.ID,
			Name:       it.Name,
			Category:   it.Category,
			DryMassKg:  it.MassKg,
			FuelMassKg: it.FuelMassKg,
			CGCAD:      it.CGCAD,
		})
	}
	for _, ps := range m.Propulsion {
		if ps.PropMassKg > 0 {
			cnt := ps.Count
			if cnt <= 0 {
				cnt = 1
			}
			px := ps.ThrustPointCAD.X
			if px == 0 && len(m.Geometry.Fuselages) > 0 {
				_, maxX := fuselageAxialExtent(m.Geometry.Fuselages)
				px = 0.85 * maxX
			}
			items = append(items, coremass.WetDryItem{
				ID:         ps.ID + "_prop",
				Name:       ps.Name,
				Category:   "fuel",
				FuelMassKg: ps.PropMassKg * float64(cnt),
				CGCAD:      math3d.Vec3{X: px, Y: ps.ThrustPointCAD.Y, Z: ps.ThrustPointCAD.Z},
			})
		}
	}
	sum := coremass.ComputeWetDryBalance(items)
	if sum.WetMassKg <= 0 {
		return 0, m.Ref.MRCCAD.X, 0, m.Ref.MRCCAD.X
	}
	return sum.WetMassKg, sum.WetCG.X, sum.DryMassKg, sum.DryCG.X
}

func fuselageAxialExtent(fuses []model.FuselageSpec) (minX, maxX float64) {
	minX = math.Inf(1)
	maxX = math.Inf(-1)
	for _, f := range fuses {
		for _, s := range f.Sections {
			x := f.OriginCAD.X + s.StationX
			if x < minX {
				minX = x
			}
			if x > maxX {
				maxX = x
			}
		}
	}
	if math.IsInf(minX, 1) {
		return 0, 1
	}
	return minX, maxX
}

// EvaluateRocketBarrowman extracts a RocketBodySpec from m and evaluates Barrowman + supersonic CP & drag.
func EvaluateRocketBarrowman(m *model.AircraftModel, mach, altM float64) (*highspeed.RocketAeroResult, bool) {
	if m == nil || len(m.Geometry.Fuselages) == 0 {
		return nil, false
	}
	minX, maxX := fuselageAxialExtent(m.Geometry.Fuselages)
	totalLen := math.Max(maxX-minX, 0.1)

	var noseLaw string
	var noseLen, maxDia float64
	var transitions []highspeed.RocketTransitionSpec

	for _, f := range m.Geometry.Fuselages {
		fMaxD := 0.0
		for _, s := range f.Sections {
			d := 0.5 * (s.Width + s.Height)
			if d > fMaxD {
				fMaxD = d
			}
		}
		if fMaxD > maxDia {
			maxDia = fMaxD
		}
		frontCap := f.EffectiveFrontCapType()
		frontCapLen := f.EffectiveFrontCapLenM()
		isNose := strings.EqualFold(f.Role, "nosecone") || f.NoseconeLaw != ""
		if isNose && len(f.Sections) >= 2 {
			noseLaw = f.NoseconeLaw
			if noseLaw == "" {
				noseLaw = "von_karman"
			}
			l := math.Abs(f.Sections[len(f.Sections)-1].StationX - f.Sections[0].StationX)
			if l > noseLen {
				noseLen = l
			}
		} else {
			// Honor explicit FuselageSpec front nose cap (FrontCapType / FrontCapLenM) (#99).
			if noseLen <= 1e-4 && frontCapLen > 1e-4 && model.FuselageCapHasLength(frontCap) {
				noseLen = frontCapLen
				switch frontCap {
				case model.FuselageCapPoint:
					noseLaw = "conical"
				case model.FuselageCapOgive:
					noseLaw = "tangent_ogive"
				case model.FuselageCapRound:
					noseLaw = "von_karman"
				}
				minX = math.Min(minX, f.OriginCAD.X+f.Sections[0].StationX-frontCapLen)
				totalLen = math.Max(maxX-minX, 0.1)
			}
			if len(f.Sections) >= 2 {
				// Detect non-nose transitions (shoulders / boattails).
				for i := 0; i < len(f.Sections)-1; i++ {
					s0, s1 := f.Sections[i], f.Sections[i+1]
					d0 := 0.5 * (s0.Width + s0.Height)
					d1 := 0.5 * (s1.Width + s1.Height)
					dx := s1.StationX - s0.StationX
					if dx > 1e-4 && d0 > 1e-4 && d1 > 1e-4 && math.Abs(d1-d0) > 1e-3 {
						transitions = append(transitions, highspeed.RocketTransitionSpec{
							XStartM: (f.OriginCAD.X + s0.StationX) - minX,
							LengthM: dx,
							Dia1M:   d0,
							Dia2M:   d1,
						})
					}
				}
			}
		}
	}
	if maxDia <= 1e-4 {
		maxDia = 0.10
	}
	if noseLen <= 1e-4 {
		// Fallback: infer nosecone from first fuselage's leading taper.
		f0 := m.Geometry.Fuselages[0]
		for i := 1; i < len(f0.Sections); i++ {
			d := 0.5 * (f0.Sections[i].Width + f0.Sections[i].Height)
			if d >= 0.95*maxDia {
				noseLen = math.Max(0, f0.Sections[i].StationX-f0.Sections[0].StationX)
				break
			}
		}
		noseLaw = "tangent_ogive"
	}

	var finSets []highspeed.RocketFinSetSpec
	for _, w := range m.Geometry.Wings {
		if len(w.Sections) < 2 {
			continue
		}
		s0 := w.Sections[0]
		sLast := w.Sections[len(w.Sections)-1]
		semiSpan := math.Abs(sLast.SpanY - s0.SpanY)
		if semiSpan <= 1e-4 {
			continue
		}
		nFins := w.RadialCount
		if nFins < 2 {
			if w.Symmetric {
				nFins = 2
			} else {
				nFins = 1
			}
		}
		// Compute root-to-tip LE sweep distance Xr.
		xr := 0.0
		for i := 1; i < len(w.Sections); i++ {
			prev, cur := w.Sections[i-1], w.Sections[i]
			ds := cur.SpanY - prev.SpanY
			xr += ds*math.Tan(cur.SweepRad) + cur.SweepFrac*(prev.Chord-cur.Chord)
		}
		finSets = append(finSets, highspeed.RocketFinSetSpec{
			Count:      nFins,
			RootChordM: s0.Chord,
			TipChordM:  sLast.Chord,
			SemiSpanM:  semiSpan,
			SweepDistM: xr,
			XRootLEM:   w.OriginCAD.X - minX,
			BodyRadM:   0.5 * maxDia,
		})
	}

	_, wetCGX, _, dryCGX := ComputeRocketWetDryCG(m)
	powered := false
	for _, ps := range m.Propulsion {
		if strings.EqualFold(ps.Type, "rocket") && ps.PropMassKg > 0 {
			powered = true
			break
		}
	}

	res := highspeed.EvaluateBarrowmanRocket(highspeed.RocketBodySpec{
		NoseLaw:      noseLaw,
		NoseLengthM:  noseLen,
		BodyDiaM:     maxDia,
		TotalLengthM: totalLen,
		Transitions:  transitions,
		FinSets:      finSets,
		XCGWetM:      wetCGX - minX,
		XCGDryM:      dryCGX - minX,
		PoweredBurn:  powered,
	}, mach, altM)
	// Convert XCP / XCG back to CAD X coordinates (offset by minX).
	res.XCP += minX
	res.XCPNose += minX
	res.XCPFins += minX
	res.XCGWet = wetCGX
	res.XCGDry = dryCGX
	return &res, true
}

// RocketAlphaPoint holds one angle-of-attack point of a rocket CN(alpha) polar (#99).
type RocketAlphaPoint struct {
	AlphaDeg float64 `json:"alpha_deg"`
	CN       float64 `json:"cn"`
	CA       float64 `json:"ca"`
	CL       float64 `json:"cl"`
	CD       float64 `json:"cd"`
	CM       float64 `json:"cm"`
}

// RocketMachPoint holds one Mach point of rocket CD(M) and X_CP(M) curves (#99).
type RocketMachPoint struct {
	Mach               float64 `json:"mach"`
	CNAlpha            float64 `json:"cn_alpha"`
	CDTotal            float64 `json:"cd_total"`
	CDFriction         float64 `json:"cd_friction"`
	CDBase             float64 `json:"cd_base"`
	CDWave             float64 `json:"cd_wave"`
	XCPM               float64 `json:"x_cp_m"`
	StaticMarginWetCal float64 `json:"static_margin_wet_cal"`
	StaticMarginDryCal float64 `json:"static_margin_dry_cal"`
}

// RocketPolarSweep bundles Rocket-mode CN(alpha), CD(M), and X_CP(M) curves (#99).
type RocketPolarSweep struct {
	RefMach    float64            `json:"ref_mach"`
	AltitudeM  float64            `json:"altitude_m"`
	CaliberDM  float64            `json:"caliber_d_m"`
	XCGWetM    float64            `json:"x_cg_wet_m"`
	XCGDryM    float64            `json:"x_cg_dry_m"`
	AlphaCurve []RocketAlphaPoint `json:"alpha_curve"`
	MachCurve  []RocketMachPoint  `json:"mach_curve"`
}

// EvaluateRocketPolarSweep generates Rocket-mode CN(alpha) (Barrowman linear + Jorgensen
// crossflow viscous normal force) and CD(M), X_CP(M) Mach sweeps (#99).
func EvaluateRocketPolarSweep(m *model.AircraftModel, altM float64, alphasDeg, machs []float64) (*RocketPolarSweep, bool) {
	if m == nil || len(m.Geometry.Fuselages) == 0 {
		return nil, false
	}
	if !finiteFloat(altM) || altM < 0 {
		altM = 0
	}
	if len(alphasDeg) == 0 {
		alphasDeg = []float64{-12, -8, -4, 0, 2, 4, 6, 8, 10, 12, 16, 20}
	}
	if len(machs) == 0 {
		machs = []float64{0.2, 0.4, 0.6, 0.8, 0.95, 1.05, 1.2, 1.5, 2.0, 2.5, 3.0}
	}

	refMach := 0.50
	refRes, ok := EvaluateRocketBarrowman(m, refMach, altM)
	if !ok || refRes == nil {
		return nil, false
	}
	minX, maxX := fuselageAxialExtent(m.Geometry.Fuselages)
	totalLen := math.Max(maxX-minX, 0.1)
	d := math.Max(refRes.CaliberD, 1e-3)
	aRef := 0.25 * math.Pi * d * d
	planformBody := d * totalLen
	// Jorgensen crossflow drag coefficient Cd_c ~ 1.2 for circular cylinder at subsonic Re.
	const cdCrossflow = 1.2
	smWetCal := refRes.StaticMarginWetCal

	alphaCurve := make([]RocketAlphaPoint, len(alphasDeg))
	for i, aDeg := range alphasDeg {
		if !finiteFloat(aDeg) {
			aDeg = 0
		}
		aRad := aDeg * math.Pi / 180.0
		sinA, cosA := math.Sin(aRad), math.Cos(aRad)
		cnLin := refRes.CNAlphaTotal * sinA * cosA
		cnVisc := cdCrossflow * (planformBody / aRef) * sinA * math.Abs(sinA)
		cn := cnLin + cnVisc
		ca := refRes.CDTotal
		cl := cn*cosA - ca*sinA
		cd := ca*cosA + cn*sinA
		// Pitching moment about wet CG referenced to caliber D: Cm = -CN * (X_CP - X_CG) / D.
		cm := -cn * smWetCal
		alphaCurve[i] = RocketAlphaPoint{
			AlphaDeg: aDeg,
			CN:       cn,
			CA:       ca,
			CL:       cl,
			CD:       cd,
			CM:       cm,
		}
	}

	machCurve := make([]RocketMachPoint, 0, len(machs))
	for _, mach := range machs {
		if !finiteFloat(mach) || mach <= 0 {
			continue
		}
		r, okM := EvaluateRocketBarrowman(m, mach, altM)
		if !okM || r == nil {
			continue
		}
		machCurve = append(machCurve, RocketMachPoint{
			Mach:               mach,
			CNAlpha:            r.CNAlphaTotal,
			CDTotal:            r.CDTotal,
			CDFriction:         r.CDFriction,
			CDBase:             r.CDBase,
			CDWave:             r.CDWave,
			XCPM:               r.XCP,
			StaticMarginWetCal: r.StaticMarginWetCal,
			StaticMarginDryCal: r.StaticMarginDryCal,
		})
	}

	return &RocketPolarSweep{
		RefMach:    refMach,
		AltitudeM:  altM,
		CaliberDM:  refRes.CaliberD,
		XCGWetM:    refRes.XCGWet,
		XCGDryM:    refRes.XCGDry,
		AlphaCurve: alphaCurve,
		MachCurve:  machCurve,
	}, true
}
