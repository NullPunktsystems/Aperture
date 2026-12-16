package component

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/geom/loft"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

const (
	PropConfigTractor = "tractor"
	PropConfigPusher  = "pusher"
)

// PropellerSpec defines a parametric 3D propeller or rotor component
// (spinner nosecone + N twisted airfoil blades) in Aperture's CAD frame.
type PropellerSpec struct {
	ID          string      `json:"id"`
	Name        string      `json:"name"`
	OriginCAD   math3d.Vec3 `json:"origin_cad"`
	RotationDeg math3d.Vec3 `json:"rotation_deg,omitempty"`
	DiameterM   float64     `json:"diameter_m"`
	PitchM      float64     `json:"pitch_m"`
	Blades      int         `json:"blades"`
	SpinnerDiaM float64     `json:"spinner_dia_m"`
	SpinnerLenM float64     `json:"spinner_len_m"`
	Config      string      `json:"config"` // "tractor" or "pusher"
	Symmetric   bool        `json:"symmetric,omitempty"`
}

// BladeStation3D is one radial airfoil cross-section along blade 0 (+Z axis).
type BladeStation3D struct {
	RadiusM    float64
	ChordM     float64
	PitchRad   float64
	ThickRatio float64
	Ring3D     []math3d.Vec3
}

// EvaluatedPropeller holds the lofted spinner rings, N twisted blade station
// loops, disk/solidity metrics, and 3D bounding box of a PropellerSpec.
type EvaluatedPropeller struct {
	Spec         PropellerSpec
	SpinnerRings []FuselageRing3D
	Blade0       []BladeStation3D
	Blades       [][][]math3d.Vec3 // [bladeIdx][stationIdx][ptIdx]
	DiskAreaM2   float64
	BladeAreaM2  float64
	Solidity     float64
	BBox         math3d.BBox3
}

// NormalizePropellerSpec fills safe physical defaults and validates finite values.
func NormalizePropellerSpec(spec PropellerSpec) (PropellerSpec, error) {
	if !isFinite(spec.OriginCAD.X) || !isFinite(spec.OriginCAD.Y) || !isFinite(spec.OriginCAD.Z) ||
		!isFinite(spec.RotationDeg.X) || !isFinite(spec.RotationDeg.Y) || !isFinite(spec.RotationDeg.Z) ||
		!isFinite(spec.DiameterM) || !isFinite(spec.PitchM) ||
		!isFinite(spec.SpinnerDiaM) || !isFinite(spec.SpinnerLenM) {
		return PropellerSpec{}, fmt.Errorf("component: propeller %q has non-finite parameter", spec.ID)
	}
	if spec.DiameterM <= 0.02 {
		return PropellerSpec{}, fmt.Errorf("component: propeller %q diameter must be > 0.02 m (got %g)", spec.ID, spec.DiameterM)
	}
	if spec.PitchM <= 0 {
		spec.PitchM = 0.60 * spec.DiameterM
	}
	if spec.Blades < 2 {
		spec.Blades = 2
	} else if spec.Blades > 8 {
		spec.Blades = 8
	}
	if spec.SpinnerDiaM <= 0 {
		spec.SpinnerDiaM = 0.16 * spec.DiameterM
	}
	if spec.SpinnerDiaM > 0.45*spec.DiameterM {
		spec.SpinnerDiaM = 0.45 * spec.DiameterM
	}
	if spec.SpinnerLenM <= 0 {
		spec.SpinnerLenM = 1.25 * spec.SpinnerDiaM
	}
	cfg := strings.ToLower(strings.TrimSpace(spec.Config))
	if cfg != PropConfigPusher {
		cfg = PropConfigTractor
	}
	spec.Config = cfg
	return spec, nil
}

// EvaluatePropeller generates exact 3D spinner rings and N twisted airfoil blade
// station loops for spec. Pure and race-free.
func EvaluatePropeller(spec PropellerSpec, nRadial int) (*EvaluatedPropeller, error) {
	spec, err := NormalizePropellerSpec(spec)
	if err != nil {
		return nil, err
	}
	if nRadial < 6 {
		nRadial = 10
	}

	rTip := 0.5 * spec.DiameterM
	rSpin := 0.5 * spec.SpinnerDiaM
	rHub := math.Max(0.01*spec.DiameterM, 0.72*rSpin)
	if rHub >= 0.85*rTip {
		rHub = 0.20 * rTip
	}

	// Build smooth parabolic/ogive spinner rings along X.
	const nSpinAx = 9
	const nSpinCirc = 24
	spinRings := make([]FuselageRing3D, nSpinAx+1)
	isPusher := spec.Config == PropConfigPusher
	dirX := -1.0 // tractor nose points forward (-X)
	if isPusher {
		dirX = 1.0 // pusher nose points aft (+X)
	}
	backLen := 0.22 * spec.SpinnerLenM
	bbox := math3d.EmptyBBox3()
	hasRot := spec.RotationDeg.X != 0 || spec.RotationDeg.Y != 0 || spec.RotationDeg.Z != 0

	for i := 0; i <= nSpinAx; i++ {
		var xLocal, r float64
		if i == 0 {
			// Flat backing cap behind the blade hub plane.
			xLocal = -dirX * backLen
			r = 0.0
		} else if i == 1 {
			xLocal = -dirX * backLen
			r = 0.92 * rSpin
		} else if i == 2 {
			xLocal = 0.0
			r = rSpin
		} else {
			t := float64(i-2) / float64(nSpinAx-2) // 0 at base -> 1 at apex
			xLocal = dirX * t * spec.SpinnerLenM
			// Smooth tangent-ogive-like parabolic nose profile.
			r = rSpin * math.Pow(math.Max(0, 1.0-t*t), 0.62)
			if i == nSpinAx {
				r = 0.0
			}
		}
		pts := make([]math3d.Vec3, nSpinCirc+1)
		for k := 0; k <= nSpinCirc; k++ {
			th := 2.0 * math.Pi * float64(k) / float64(nSpinCirc)
			p := math3d.Vec3{
				X: spec.OriginCAD.X + xLocal,
				Y: spec.OriginCAD.Y + r*math.Cos(th),
				Z: spec.OriginCAD.Z + r*math.Sin(th),
			}
			if hasRot {
				p = model.RotatePointAboutEulerDeg(p, spec.OriginCAD, spec.RotationDeg)
			}
			pts[k] = p
			bbox.Expand(p)
		}
		spinRings[i] = FuselageRing3D{
			StationX: xLocal,
			Width:    2 * r,
			Height:   2 * r,
			Area:     math.Pi * r * r,
			Ring3D:   pts,
		}
	}
	// Ensure monotonic ascending StationX so loft mesh outward normals stay consistent.
	if spinRings[0].StationX > spinRings[len(spinRings)-1].StationX {
		for i, j := 0, len(spinRings)-1; i < j; i, j = i+1, j-1 {
			spinRings[i], spinRings[j] = spinRings[j], spinRings[i]
		}
	}

	// Build reference blade 0 extending radially along +Z from rHub to rTip.
	// Cosine-spaced airfoil section (17 pts: TE-upper -> LE -> TE-lower).
	const nHalf = 8
	uPts := make([]float64, nHalf+1)
	for j := 0; j <= nHalf; j++ {
		uPts[j] = 0.5 * (1.0 - math.Cos(math.Pi*float64(j)/float64(nHalf)))
	}

	bladeScale := math.Sqrt(2.0 / float64(spec.Blades))
	maxChord := 0.115 * spec.DiameterM * bladeScale
	blade0 := make([]BladeStation3D, nRadial)
	singleBladeArea := 0.0
	pitchSign := 1.0
	if isPusher {
		pitchSign = -1.0
	}

	for i := 0; i < nRadial; i++ {
		eta := float64(i) / float64(nRadial-1) // 0 at hub -> 1 at tip
		r := rHub + eta*(rTip-rHub)
		// Smooth elliptical-paddle blade planform with reinforced root shank.
		planform := 0.36 + 0.64*math.Sin(math.Pi*math.Pow(0.12+0.84*eta, 0.78))
		if i == nRadial-1 {
			planform *= 0.45
		}
		chord := math.Max(0.004, maxChord*planform)
		tc := 0.18 - 0.11*eta // thicker at root (18%), thinner at tip (7%)

		// Geometric blade pitch angle beta(r) = atan(Pitch / (2*pi*r)).
		beta := math.Atan2(spec.PitchM, 2.0*math.Pi*math.Max(r, 1e-4))
		beta = math.Max(5.0*math.Pi/180.0, math.Min(65.0*math.Pi/180.0, beta))
		sb, cb := math.Sincos(pitchSign * beta)

		// Closed airfoil loop: upper (TE -> LE) then lower (LE -> TE).
		ring := make([]math3d.Vec3, 0, 2*nHalf+1)
		evalAirfoilLocal := func(u float64, upper bool) math3d.Vec3 {
			// NACA 4-digit thickness + 3% camber (Clark-Y-like prop section).
			yt := 5.0 * tc * (0.2969*math.Sqrt(u) - 0.1260*u - 0.3516*u*u + 0.2843*u*u*u - 0.1036*u*u*u*u)
			yc := 0.03 * 4.0 * u * (1.0 - u)
			s := yc + yt
			if !upper {
				s = yc - yt
			}
			// Chord centered around 0.35c pitch axis; rotate into (Y=tangential, X=axial).
			cLoc := (u - 0.35) * chord
			tLoc := s * chord
			// In blade plane (X axial, Y tangential): pitch beta rotates chord from Y toward +X.
			xLocal := cLoc*sb - tLoc*cb
			yLocal := cLoc*cb + tLoc*sb
			return math3d.Vec3{
				X: spec.OriginCAD.X + xLocal,
				Y: spec.OriginCAD.Y + yLocal,
				Z: spec.OriginCAD.Z + r,
			}
		}
		for j := nHalf; j >= 0; j-- {
			ring = append(ring, evalAirfoilLocal(uPts[j], true))
		}
		for j := 1; j <= nHalf; j++ {
			ring = append(ring, evalAirfoilLocal(uPts[j], false))
		}

		blade0[i] = BladeStation3D{
			RadiusM:    r,
			ChordM:     chord,
			PitchRad:   beta,
			ThickRatio: tc,
			Ring3D:     ring,
		}
		if i > 0 {
			dr := r - blade0[i-1].RadiusM
			singleBladeArea += 0.5 * (chord + blade0[i-1].ChordM) * dr
		}
	}

	// Replicate blade0 uniformly around the hub X axis for all N blades, then apply RotationDeg.
	blades := make([][][]math3d.Vec3, spec.Blades)
	angles := loft.RadialRollAnglesDeg(spec.Blades)
	for b := 0; b < spec.Blades; b++ {
		angRad := angles[b] * math.Pi / 180.0
		bStations := make([][]math3d.Vec3, nRadial)
		for s := 0; s < nRadial; s++ {
			src := blade0[s].Ring3D
			dst := make([]math3d.Vec3, len(src))
			for j, p := range src {
				rp := p
				if b > 0 {
					rp = RotatePointAboutXAxis(p, spec.OriginCAD, angRad)
				}
				if hasRot {
					rp = model.RotatePointAboutEulerDeg(rp, spec.OriginCAD, spec.RotationDeg)
				}
				dst[j] = rp
				bbox.Expand(rp)
			}
			bStations[s] = dst
		}
		blades[b] = bStations
	}

	diskArea := math.Pi * rTip * rTip
	totalBladeArea := singleBladeArea * float64(spec.Blades)
	solidity := 0.0
	if diskArea > 1e-12 {
		solidity = totalBladeArea / diskArea
	}

	return &EvaluatedPropeller{
		Spec:         spec,
		SpinnerRings: spinRings,
		Blade0:       blade0,
		Blades:       blades,
		DiskAreaM2:   diskArea,
		BladeAreaM2:  totalBladeArea,
		Solidity:     solidity,
		BBox:         bbox,
	}, nil
}

// EncodePropellerNacelleParams encodes parametric propeller settings into
// NacelleSpec.NozzleType without breaking backwards compatibility.
func EncodePropellerNacelleParams(diamM, pitchM float64, blades int) string {
	if !isFinite(diamM) || diamM <= 0.05 {
		diamM = 0.45
	}
	if !isFinite(pitchM) || pitchM <= 0.02 {
		pitchM = 0.60 * diamM
	}
	if blades < 2 {
		blades = 2
	} else if blades > 8 {
		blades = 8
	}
	return fmt.Sprintf("prop:d=%.4f;p=%.4f;b=%d", diamM, pitchM, blades)
}

// IsPropellerNacelle reports whether nac represents a parametric propeller/rotor drive.
func IsPropellerNacelle(nac model.NacelleSpec) bool {
	inlet := strings.ToLower(strings.TrimSpace(nac.InletType))
	if inlet == PropConfigTractor || inlet == PropConfigPusher || inlet == "propeller" {
		return true
	}
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(nac.NozzleType)), "prop:") {
		return true
	}
	return strings.Contains(strings.ToLower(nac.ID), "propeller") ||
		strings.Contains(strings.ToLower(nac.Name), "propeller")
}

// PropellerSpecFromNacelle derives a PropellerSpec from a propeller-drive NacelleSpec.
func PropellerSpecFromNacelle(nac model.NacelleSpec) (PropellerSpec, bool) {
	if !IsPropellerNacelle(nac) {
		return PropellerSpec{}, false
	}
	cfg := PropConfigTractor
	if strings.EqualFold(strings.TrimSpace(nac.InletType), PropConfigPusher) {
		cfg = PropConfigPusher
	}
	spinDia := nac.InletDia
	if !isFinite(spinDia) || spinDia <= 0.01 {
		spinDia = math.Max(0.06, nac.MaxDia*0.75)
	}
	diamM := math.Max(0.36, spinDia*4.5)
	pitchM := 0.60 * diamM
	blades := 2

	raw := strings.TrimSpace(nac.NozzleType)
	if strings.HasPrefix(strings.ToLower(raw), "prop:") {
		for _, tok := range strings.Split(raw[5:], ";") {
			kv := strings.SplitN(strings.TrimSpace(tok), "=", 2)
			if len(kv) != 2 {
				continue
			}
			switch strings.ToLower(kv[0]) {
			case "d", "diam":
				if v, err := strconv.ParseFloat(kv[1], 64); err == nil && isFinite(v) && v > 0.02 {
					diamM = v
				}
			case "p", "pitch":
				if v, err := strconv.ParseFloat(kv[1], 64); err == nil && isFinite(v) && v > 0.01 {
					pitchM = v
				}
			case "b", "blades":
				if v, err := strconv.Atoi(kv[1]); err == nil && v >= 2 && v <= 8 {
					blades = v
				}
			}
		}
	}

	// Hub sits at front (-X) of nacelle for tractor, or aft (+X) for pusher.
	hubOrigin := nac.OriginCAD
	nacLen := nac.Length
	if !isFinite(nacLen) || nacLen <= 0 {
		nacLen = 0.35
	}
	if cfg == PropConfigPusher {
		hubOrigin.X += nacLen
	}
	return PropellerSpec{
		ID:          nac.ID,
		Name:        nac.Name,
		OriginCAD:   hubOrigin,
		RotationDeg: nac.RotationDeg,
		DiameterM:   diamM,
		PitchM:      pitchM,
		Blades:      blades,
		SpinnerDiaM: spinDia,
		SpinnerLenM: 1.25 * spinDia,
		Config:      cfg,
		Symmetric:   nac.Symmetric,
	}, true
}

// NacelleToFuselageSpec converts a parametric NacelleSpec into an equivalent
// lofted FuselageSpec for CAD evaluation, meshing, and scene rendering.
func NacelleToFuselageSpec(nac model.NacelleSpec) model.FuselageSpec {
	length := nac.Length
	if !isFinite(length) || length <= 0.02 {
		length = 1.0
	}
	inletD := nac.InletDia
	maxD := nac.MaxDia
	exitD := nac.ExitDia
	if !isFinite(maxD) || maxD <= 0.01 {
		maxD = 0.35
	}
	if !isFinite(inletD) || inletD <= 0.01 {
		inletD = 0.82 * maxD
	}
	if !isFinite(exitD) || exitD <= 0.01 {
		exitD = 0.70 * maxD
	}
	shape := "ellipse"
	expTop, expBot := 2.0, 2.0
	switch strings.ToLower(strings.TrimSpace(nac.InletType)) {
	case "caret", "ramp":
		expTop, expBot = 2.6, 2.6
	}
	secs := []model.FuselageSection{
		{StationX: 0.0, Width: inletD, Height: inletD, Shape: shape, ExpTop: expTop, ExpBot: expBot},
		{StationX: 0.18 * length, Width: 0.96 * maxD, Height: 0.96 * maxD, Shape: shape, ExpTop: expTop, ExpBot: expBot},
		{StationX: 0.45 * length, Width: maxD, Height: maxD, Shape: shape, ExpTop: expTop, ExpBot: expBot},
		{StationX: 0.78 * length, Width: 0.90 * maxD, Height: 0.90 * maxD, Shape: shape, ExpTop: expTop, ExpBot: expBot},
		{StationX: length, Width: exitD, Height: exitD, Shape: shape, ExpTop: expTop, ExpBot: expBot},
	}
	return model.FuselageSpec{
		ID:              nac.ID,
		Name:            nac.Name,
		Role:            "nacelle",
		OriginCAD:       nac.OriginCAD,
		RotationDeg:     nac.RotationDeg,
		Symmetric:       nac.Symmetric,
		ShellThicknessM: nac.ShellThicknessM,
		SkinThicknessMM: nac.SkinThicknessMM,
		Sections:        secs,
	}
}

// EvaluateNacelle evaluates a model.NacelleSpec into a lofted EvaluatedFuselage.
func EvaluateNacelle(nac model.NacelleSpec, nCirc int) (*EvaluatedFuselage, error) {
	return EvaluateFuselage(NacelleToFuselageSpec(nac), nCirc)
}
