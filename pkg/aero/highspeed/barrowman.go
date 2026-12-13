package highspeed

import (
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/atmo"
)

// RocketTransitionSpec describes an axial diameter transition (shoulder or boattail).
type RocketTransitionSpec struct {
	XStartM float64 // Axial start from nose tip (m)
	LengthM float64 // Transition axial length (m)
	Dia1M   float64 // Forward diameter (m)
	Dia2M   float64 // Aft diameter (m)
}

// RocketFinSetSpec describes a set of N equally spaced radial trapezoidal fins.
type RocketFinSetSpec struct {
	Count      int     // Number of fins N (typically 3 or 4, >= 2)
	RootChordM float64 // Root chord Cr (m)
	TipChordM  float64 // Tip chord Ct (m)
	SemiSpanM  float64 // Exposed fin semi-span s (m)
	SweepDistM float64 // Root-to-tip LE sweep distance Xr (m)
	XRootLEM   float64 // Axial position of fin root LE from nose tip (m)
	BodyRadM   float64 // Local body radius R at fin station (m)
}

// RocketBodySpec defines an axisymmetric sounding rocket for Barrowman + supersonic evaluation.
type RocketBodySpec struct {
	NoseLaw      string                 // "conical", "tangent_ogive", "secant_ogive", "von_karman"
	NoseLengthM  float64                // Nosecone length Ln (m)
	NoseVolumeM3 float64                // Optional exact nosecone volume for L - V/A CP
	BodyDiaM     float64                // Reference caliber diameter D = 2R (m)
	TotalLengthM float64                // Total vehicle length (m)
	WetAreaM2    float64                // Total wetted area (body + fins)
	Transitions  []RocketTransitionSpec // Optional shoulders / boattails
	FinSets      []RocketFinSetSpec     // One or more radial fin sets
	XCGWetM      float64                // Wet CG from nose tip (m)
	XCGDryM      float64                // Dry burnout CG from nose tip (m)
	PoweredBurn  bool                   // True during active motor burn (reduces base drag)
}

// RocketAeroResult holds Barrowman + supersonic CP, CNalpha, static margin in calibers, and drag breakdown.
type RocketAeroResult struct {
	Mach               float64
	CaliberD           float64
	CNAlphaTotal       float64
	CNAlphaNose        float64
	CNAlphaFins        float64
	XCP                float64 // Center of pressure from nose tip (m)
	XCPNose            float64
	XCPFins            float64
	XCGWet             float64
	XCGDry             float64
	StaticMarginWetCal float64 // (XCP - XCGWet) / D
	StaticMarginDryCal float64 // (XCP - XCGDry) / D
	CDFriction         float64
	CDWave             float64
	CDBase             float64
	CDTotal            float64
}

// EvaluateBarrowmanRocket computes exact subsonic Barrowman CNalpha and XCP with smooth
// supersonic Ackeret/Busemann fin slope + CP aft-shift blending and compressible base/wave drag.
func EvaluateBarrowmanRocket(spec RocketBodySpec, mach, altM float64) RocketAeroResult {
	d := math.Max(spec.BodyDiaM, 1e-3)
	aRef := 0.25 * math.Pi * d * d
	if math.IsNaN(mach) || math.IsInf(mach, 0) || mach < 0.01 {
		mach = 0.01
	}
	if math.IsNaN(altM) || math.IsInf(altM, 0) || altM < 0 {
		altM = 0
	}

	// 1. Nosecone Barrowman normal-force slope & CP.
	cnNose := 2.0
	lN := math.Max(spec.NoseLengthM, 0.0)
	var xcpNose float64
	if spec.NoseVolumeM3 > 0 && aRef > 1e-9 {
		xcpNose = math.Max(0, math.Min(lN, lN-spec.NoseVolumeM3/aRef))
	} else {
		kN := 0.50
		switch strings.ToLower(strings.TrimSpace(spec.NoseLaw)) {
		case "conical":
			kN = 2.0 / 3.0
		case "tangent_ogive":
			kN = 0.466
		case "secant_ogive":
			kN = 0.50
		case "von_karman":
			kN = 0.50
		}
		xcpNose = kN * lN
	}

	cnTotal := cnNose
	momentSum := cnNose * xcpNose

	// 2. Body transitions (shoulders / boattails).
	for _, tr := range spec.Transitions {
		if tr.LengthM <= 1e-6 || math.Abs(tr.Dia2M-tr.Dia1M) < 1e-6 {
			continue
		}
		r1 := tr.Dia1M / d
		r2 := tr.Dia2M / d
		cnT := 2.0 * (r2*r2 - r1*r1)
		ratio := tr.Dia1M / math.Max(tr.Dia2M, 1e-6)
		denom := 1.0 - ratio*ratio
		frac := 0.5
		if math.Abs(denom) > 1e-6 {
			frac = (1.0 / 3.0) * (1.0 + (1.0-ratio)/denom)
		}
		xcpT := tr.XStartM + tr.LengthM*frac
		cnTotal += cnT
		momentSum += cnT * xcpT
	}

	// 3. Radial fin sets (subsonic Barrowman + smooth supersonic Ackeret/Busemann blend).
	// Blend parameter u in [0, 1] across M in [0.95, 2.0].
	uSup := 0.0
	if mach > 0.95 {
		t := math.Min(1.0, (mach-0.95)/1.05)
		uSup = t * t * (3.0 - 2.0*t)
	}
	var cnFinsTotal, finMomentSum float64
	for _, fs := range spec.FinSets {
		n := fs.Count
		if n < 2 || fs.SemiSpanM <= 1e-5 || fs.RootChordM <= 1e-5 {
			continue
		}
		s := fs.SemiSpanM
		cr := fs.RootChordM
		ct := math.Max(fs.TipChordM, 0.0)
		xr := fs.SweepDistM
		rBody := fs.BodyRadM
		if rBody <= 0 {
			rBody = 0.5 * d
		}
		// Mid-chord length L_F = hypot(s, Xr + 0.5*(Ct - Cr)).
		dxMid := xr + 0.5*(ct-cr)
		lF := math.Hypot(s, dxMid)
		kFB := 1.0 + rBody/(s+rBody)
		denom := 1.0 + math.Sqrt(1.0+math.Pow(2.0*lF/(cr+ct), 2))
		cnFinSub := kFB * (4.0 * float64(n) * (s / d) * (s / d)) / denom

		cnFin := cnFinSub
		if mach > 1.05 {
			beta := math.Sqrt(mach*mach - 1.0)
			areaFin := 0.5 * (cr + ct) * s
			// Ackeret supersonic normal-force slope for N radial fins (half effective projected N/2):
			cnFinSup := kFB * (0.5 * float64(n)) * (4.0 / math.Max(beta, 0.35)) * (areaFin / aRef)
			// Cap supersonic CNalpha at subsonic value near transonic peak for smooth continuity.
			cnFin = (1.0-uSup)*cnFinSub + uSup*math.Min(cnFinSub*1.25, cnFinSup)
		}

		// Barrowman subsonic fin CP:
		xcpSub := fs.XRootLEM + (xr*(cr+2.0*ct))/(3.0*(cr+ct)) +
			(1.0/6.0)*(cr+ct-(cr*ct)/(cr+ct))
		// Supersonic CP shifts aft from ~0.25*MAC toward ~0.50*MAC:
		macFin := (2.0 / 3.0) * (cr*cr + cr*ct + ct*ct) / math.Max(cr+ct, 1e-6)
		xcpFin := xcpSub + uSup*(0.25*macFin)

		cnFinsTotal += cnFin
		finMomentSum += cnFin * xcpFin
	}

	cnTotal += cnFinsTotal
	momentSum += finMomentSum

	xcpTotal := xcpNose
	if math.Abs(cnTotal) > 1e-9 {
		xcpTotal = momentSum / cnTotal
	}
	xcpFins := 0.0
	if math.Abs(cnFinsTotal) > 1e-9 {
		xcpFins = finMomentSum / cnFinsTotal
	}

	// 4. Drag breakdown referenced to body cross-sectional area A_ref = pi*D^2/4:
	// Skin friction (turbulent Prandtl-Schlichting):
	st := atmo.DefaultISA().Sample(altM)
	vel := mach * st.SpeedOfSound
	lTot := math.Max(spec.TotalLengthM, lN+d)
	re := math.Max(1e4, st.Rho*vel*lTot/math.Max(st.Mu, 1e-9))
	cf := 0.455 / math.Pow(math.Log10(re), 2.58)
	cf /= math.Pow(1.0+0.144*mach*mach, 0.65)
	wet := spec.WetAreaM2
	if wet <= 0 {
		wet = math.Pi * d * lTot
	}
	cdFric := cf * (wet / aRef)

	// Compressible base drag:
	var cdBase float64
	if mach < 1.0 {
		cdBase = 0.12 + 0.13*mach*mach
	} else {
		cdBase = 0.25 / mach
	}
	if spec.PoweredBurn {
		cdBase *= 0.60
	}

	// Nose wave drag (supersonic slender-body approximation):
	cdWave := 0.0
	if mach > 0.90 && lN > 1e-4 {
		finenessN := lN / d
		u := math.Min(1.0, (mach-0.90)/0.40)
		// Von Karman / ogive slender nose wave drag ~ 1.0 / (2 * fineness^2) scaled by Mach factor.
		waveScale := 0.55
		if strings.EqualFold(spec.NoseLaw, "conical") {
			waveScale = 0.95
		}
		cdWave = u * u * waveScale / math.Max(finenessN*finenessN, 0.5)
	}

	return RocketAeroResult{
		Mach:               mach,
		CaliberD:           d,
		CNAlphaTotal:       cnTotal,
		CNAlphaNose:        cnNose,
		CNAlphaFins:        cnFinsTotal,
		XCP:                xcpTotal,
		XCPNose:            xcpNose,
		XCPFins:            xcpFins,
		XCGWet:             spec.XCGWetM,
		XCGDry:             spec.XCGDryM,
		StaticMarginWetCal: (xcpTotal - spec.XCGWetM) / d,
		StaticMarginDryCal: (xcpTotal - spec.XCGDryM) / d,
		CDFriction:         cdFric,
		CDWave:             cdWave,
		CDBase:             cdBase,
		CDTotal:            cdFric + cdBase + cdWave,
	}
}
