// Package tanks computes exact 3D conformal wingbox and fuselage volumetric
// fuel and payload cavities, watertight triangle meshes, Divergence-Theorem
// volume, centroid, 3x3 inertia tensors, attitude-dependent free-surface slosh,
// and multi-tank fuel-burn CG migration curves.
package tanks

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/geom/airfoil"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// FluidMedium identifies standard aviation fuel and payload media.
type FluidMedium string

const (
	MediumJetA         FluidMedium = "jet_a"
	MediumJetA1        FluidMedium = "jet_a1"
	MediumAvgas100LL   FluidMedium = "avgas_100ll"
	MediumLH2          FluidMedium = "lh2"
	MediumWaterBallast FluidMedium = "water_ballast"
	MediumLiIonPack    FluidMedium = "li_ion_pack"
	MediumCustom       FluidMedium = "custom"
)

// Standard fluid/payload densities in kg/L (1 kg/L = 1000 kg/m^3).
const (
	DensityJetAKgL         = 0.804
	DensityJetA1KgL        = 0.800
	DensityAvgas100LLKgL   = 0.720
	DensityLH2KgL          = 0.0708
	DensityWaterBallastKgL = 1.000
	DensityLiIonPackKgL    = 2.150
)

// ResolveDensityKgM3 resolves fluid/payload density in kg/m^3 from an explicit
// DensityKgL override, DensityKgM3 override, or standard FluidMedium preset.
func ResolveDensityKgM3(medium FluidMedium, densityKgL, densityKgM3 float64) (float64, error) {
	if !isFinite(densityKgL) || !isFinite(densityKgM3) {
		return 0, errors.New("tanks: non-finite fluid density")
	}
	if densityKgL < 0 || densityKgM3 < 0 {
		return 0, errors.New("tanks: fluid density must be > 0")
	}
	if densityKgL > 0 {
		return densityKgL * 1000.0, nil
	}
	if densityKgM3 > 0 {
		return densityKgM3, nil
	}
	switch FluidMedium(strings.ToLower(strings.TrimSpace(string(medium)))) {
	case "", MediumJetA:
		return DensityJetAKgL * 1000.0, nil
	case MediumJetA1:
		return DensityJetA1KgL * 1000.0, nil
	case MediumAvgas100LL:
		return DensityAvgas100LLKgL * 1000.0, nil
	case MediumLH2:
		return DensityLH2KgL * 1000.0, nil
	case MediumWaterBallast:
		return DensityWaterBallastKgL * 1000.0, nil
	case MediumLiIonPack:
		return DensityLiIonPackKgL * 1000.0, nil
	default:
		return 0, fmt.Errorf("tanks: unknown medium %q without explicit positive density", medium)
	}
}

// TankMesh holds an outward-oriented closed 3D triangle mesh in CAD coordinates (m).
type TankMesh struct {
	Vertices  []math3d.Vec3 `json:"vertices"`
	Triangles [][3]uint32   `json:"triangles"`
}

// BBox returns the axis-aligned bounding box of the tank mesh in CAD meters.
func (m TankMesh) BBox() math3d.BBox3 {
	bb := math3d.EmptyBBox3()
	for _, v := range m.Vertices {
		bb.Expand(v)
	}
	return bb
}

// MassProperties holds exact 3D integrated geometric volume, usable volume,
// fluid/payload mass, centroid in CAD coordinates, and 3x3 inertia tensor
// about CGCAD (kg*m^2).
type MassProperties struct {
	GeometricVolumeM3 float64     `json:"geometric_volume_m3"`
	UsableVolumeM3    float64     `json:"usable_volume_m3"`
	UsableLiters      float64     `json:"usable_liters"`
	MassKg            float64     `json:"mass_kg"`
	CGCAD             math3d.Vec3 `json:"cg_cad"`
	InertiaCG         math3d.Mat3 `json:"inertia_cg"`
}

// VolumetricTank represents an evaluated 3D conformal wingbox or fuselage tank.
type VolumetricTank struct {
	ID           string         `json:"id"`
	Name         string         `json:"name"`
	Kind         string         `json:"kind"` // "wingbox" | "fuselage" | "box"
	Medium       FluidMedium    `json:"medium"`
	DensityKgM3  float64        `json:"density_kg_m3"`
	UsableFactor float64        `json:"usable_factor"`
	FeedPriority int            `json:"feed_priority"` // Smaller priority value burns earlier; equal values burn symmetrically
	Mesh         TankMesh       `json:"mesh"`
	Full         MassProperties `json:"full"`
}

// WingboxTankSpec configures a 3D conformal wingbox tank clipped to spanwise
// fraction [EtaIn, EtaOut], chordwise spar bounds [FrontSparFrac, RearSparFrac],
// and structural skin/spar/rib allowances.
type WingboxTankSpec struct {
	ID             string      `json:"id"`
	Name           string      `json:"name,omitempty"`
	Side           string      `json:"side,omitempty"` // "right" (default) or "left" (mirrored across Y=0)
	EtaIn          float64     `json:"eta_in"`         // Inboard half-span fraction [0, 1)
	EtaOut         float64     `json:"eta_out"`        // Outboard half-span fraction (EtaIn, 1]
	FrontSparFrac  float64     `json:"front_spar_frac"`
	RearSparFrac   float64     `json:"rear_spar_frac"`
	SkinAllowanceM float64     `json:"skin_allowance_m,omitempty"` // Upper/lower skin + stringer offset (m)
	SparAllowanceM float64     `json:"spar_allowance_m,omitempty"` // Front/rear spar web offset (m)
	RibAllowanceM  float64     `json:"rib_allowance_m,omitempty"`  // Root/tip closing rib inset (m)
	UsableFactor   float64     `json:"usable_factor,omitempty"`    // Internal baffle/unusable allowance in (0, 1], default 1.0
	Medium         FluidMedium `json:"medium,omitempty"`
	DensityKgL     float64     `json:"density_kg_l,omitempty"`
	DensityKgM3    float64     `json:"density_kg_m3,omitempty"`
	FeedPriority   int         `json:"feed_priority,omitempty"`
	SpanSubdivs    int         `json:"span_subdivs,omitempty"`
	ChordSubdivs   int         `json:"chord_subdivs,omitempty"`
}

// FuselageTankSpec configures a 3D conformal fuselage tank clipped to axial
// stations [XStart, XEnd] (local fuselage StationX meters) and [FloorZ, CeilingZ]
// horizontal planes (local to FuselageSpec.OriginCAD.Z).
type FuselageTankSpec struct {
	ID             string      `json:"id"`
	Name           string      `json:"name,omitempty"`
	XStart         float64     `json:"x_start"`
	XEnd           float64     `json:"x_end"`
	FloorZ         float64     `json:"floor_z"`
	CeilingZ       float64     `json:"ceiling_z"`
	WallAllowanceM float64     `json:"wall_allowance_m,omitempty"` // Radial/frame wall clearance inset (m)
	UsableFactor   float64     `json:"usable_factor,omitempty"`    // Internal bladder/baffle factor in (0, 1], default 1.0
	Medium         FluidMedium `json:"medium,omitempty"`
	DensityKgL     float64     `json:"density_kg_l,omitempty"`
	DensityKgM3    float64     `json:"density_kg_m3,omitempty"`
	FeedPriority   int         `json:"feed_priority,omitempty"`
	AxialSubdivs   int         `json:"axial_subdivs,omitempty"`
	CircSubdivs    int         `json:"circ_subdivs,omitempty"`
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func resolveUsableFactor(f float64) (float64, error) {
	if !isFinite(f) {
		return 0, errors.New("tanks: non-finite usable_factor")
	}
	if f == 0 {
		return 1.0, nil
	}
	if f < 0 || f > 1.0 {
		return 0, fmt.Errorf("tanks: usable_factor must be in (0, 1] (got %g)", f)
	}
	return f, nil
}

// ComputeMeshMassProperties integrates exact closed-polyhedron volume, centroid,
// and 3x3 inertia tensor about CG using shifted signed tetrahedra (Divergence Theorem).
func ComputeMeshMassProperties(verts []math3d.Vec3, tris [][3]uint32, densityKgM3, usableFactor float64) (MassProperties, error) {
	if !isFinite(densityKgM3) || densityKgM3 <= 0 {
		return MassProperties{}, fmt.Errorf("tanks: density_kg_m3 must be finite and > 0 (got %g)", densityKgM3)
	}
	uf, err := resolveUsableFactor(usableFactor)
	if err != nil {
		return MassProperties{}, err
	}
	if len(verts) < 4 || len(tris) < 4 {
		return MassProperties{}, errors.New("tanks: closed mesh requires at least 4 vertices and 4 triangles")
	}
	var ref math3d.Vec3
	for i, v := range verts {
		if !v.IsFinite() {
			return MassProperties{}, fmt.Errorf("tanks: vertex %d has non-finite coordinates", i)
		}
		ref = ref.Add(v)
	}
	ref = ref.Scale(1.0 / float64(len(verts)))

	nVerts := uint32(len(verts))
	var vol6 float64
	var cgRelNum math3d.Vec3
	for i, t := range tris {
		if t[0] >= nVerts || t[1] >= nVerts || t[2] >= nVerts {
			return MassProperties{}, fmt.Errorf("tanks: triangle %d index out of range", i)
		}
		a := verts[t[0]].Sub(ref)
		b := verts[t[1]].Sub(ref)
		c := verts[t[2]].Sub(ref)
		dv6 := a.Dot(b.Cross(c))
		vol6 += dv6
		cgRelNum = cgRelNum.Add(a.Add(b).Add(c).Scale(dv6))
	}
	geomVol := vol6 / 6.0
	if !isFinite(geomVol) || geomVol <= 1e-12 {
		return MassProperties{}, fmt.Errorf("tanks: non-positive or degenerate enclosed volume (%g m^3)", geomVol)
	}
	cg := ref.Add(cgRelNum.Scale(1.0 / (4.0 * vol6)))

	// Integrate exact second moments \int r_p r_q dV about CG across signed tetrahedra.
	var intXX, intYY, intZZ, intXY, intXZ, intYZ float64
	for _, t := range tris {
		u := verts[t[0]].Sub(cg)
		v := verts[t[1]].Sub(cg)
		w := verts[t[2]].Sub(cg)
		vt := u.Dot(v.Cross(w)) / 6.0
		w20 := vt / 20.0

		intXX += w20 * (2*(u.X*u.X+v.X*v.X+w.X*w.X) + 2*(u.X*v.X+u.X*w.X+v.X*w.X))
		intYY += w20 * (2*(u.Y*u.Y+v.Y*v.Y+w.Y*w.Y) + 2*(u.Y*v.Y+u.Y*w.Y+v.Y*w.Y))
		intZZ += w20 * (2*(u.Z*u.Z+v.Z*v.Z+w.Z*w.Z) + 2*(u.Z*v.Z+u.Z*w.Z+v.Z*w.Z))
		intXY += w20 * (2*(u.X*u.Y+v.X*v.Y+w.X*w.Y) + (u.X*v.Y + v.X*u.Y) + (u.X*w.Y + w.X*u.Y) + (v.X*w.Y + w.X*v.Y))
		intXZ += w20 * (2*(u.X*u.Z+v.X*v.Z+w.X*w.Z) + (u.X*v.Z + v.X*u.Z) + (u.X*w.Z + w.X*u.Z) + (v.X*w.Z + w.X*v.Z))
		intYZ += w20 * (2*(u.Y*u.Z+v.Y*v.Z+w.Y*w.Z) + (u.Y*v.Z + v.Y*u.Z) + (u.Y*w.Z + w.Y*u.Z) + (v.Y*w.Z + w.Y*v.Z))
	}

	effRho := densityKgM3 * uf
	ixx := math.Max(0, effRho*(intYY+intZZ))
	iyy := math.Max(0, effRho*(intXX+intZZ))
	izz := math.Max(0, effRho*(intXX+intYY))
	ixy := -effRho * intXY
	ixz := -effRho * intXZ
	iyz := -effRho * intYZ

	usableVol := geomVol * uf
	return MassProperties{
		GeometricVolumeM3: geomVol,
		UsableVolumeM3:    usableVol,
		UsableLiters:      usableVol * 1000.0,
		MassKg:            usableVol * densityKgM3,
		CGCAD:             cg,
		InertiaCG: math3d.Mat3{
			ixx, ixy, ixz,
			ixy, iyy, iyz,
			ixz, iyz, izz,
		},
	}, nil
}

type wingStationEval struct {
	spanY    float64
	le       math3d.Vec3
	chord    float64
	twist    float64
	dihedral float64
	af       *airfoil.Section
}

func resolveWingDihedrals(spec model.WingSpec) []float64 {
	dih := make([]float64, len(spec.Sections))
	allZero := true
	for i, sec := range spec.Sections {
		dih[i] = sec.Dihedral
		if math.Abs(sec.Dihedral) >= 1e-9 {
			allZero = false
		}
	}
	if allZero {
		if spec.Role == "vstab" || (spec.Role == "vtail" && !spec.Symmetric) {
			for i := range dih {
				dih[i] = math.Pi * 0.5
			}
			return dih
		}
		if spec.Role == "vtail" && spec.Symmetric {
			for i := range dih {
				dih[i] = math.Pi * 0.25
			}
			return dih
		}
	}
	if len(dih) >= 2 && math.Abs(dih[0]) < 1e-9 && math.Abs(dih[1]) >= 1e-9 {
		dih[0] = dih[1]
	}
	if len(dih) == 2 && math.Abs(dih[1]) < 1e-9 && math.Abs(dih[0]) >= 1e-9 {
		dih[1] = dih[0]
	}
	return dih
}

// BuildWingboxTank builds an exact 3D conformal wingbox fuel/payload tank
// clipped to [EtaIn, EtaOut], [FrontSparFrac, RearSparFrac], and skin/spar/rib allowances.
func BuildWingboxTank(wing model.WingSpec, cfg WingboxTankSpec) (*VolumetricTank, error) {
	if len(wing.Sections) < 2 {
		return nil, fmt.Errorf("tanks: wing %q requires at least 2 sections", wing.ID)
	}
	if !wing.OriginCAD.IsFinite() || !wing.RotationDeg.IsFinite() || !isFinite(wing.Incidence) {
		return nil, fmt.Errorf("tanks: wing %q has non-finite origin, rotation, or incidence", wing.ID)
	}
	if !isFinite(cfg.EtaIn) || !isFinite(cfg.EtaOut) || cfg.EtaIn < 0 || cfg.EtaOut > 1 || cfg.EtaIn >= cfg.EtaOut {
		return nil, fmt.Errorf("tanks: invalid span bounds eta_in=%g eta_out=%g (want 0 <= eta_in < eta_out <= 1)", cfg.EtaIn, cfg.EtaOut)
	}
	if !isFinite(cfg.FrontSparFrac) || !isFinite(cfg.RearSparFrac) ||
		cfg.FrontSparFrac <= 0 || cfg.RearSparFrac >= 1 || cfg.FrontSparFrac >= cfg.RearSparFrac {
		return nil, fmt.Errorf("tanks: invalid spar chord bounds [%g, %g] (want 0 < front < rear < 1)", cfg.FrontSparFrac, cfg.RearSparFrac)
	}
	if !isFinite(cfg.SkinAllowanceM) || !isFinite(cfg.SparAllowanceM) || !isFinite(cfg.RibAllowanceM) ||
		cfg.SkinAllowanceM < 0 || cfg.SparAllowanceM < 0 || cfg.RibAllowanceM < 0 {
		return nil, errors.New("tanks: skin, spar, and rib allowances must be finite and >= 0")
	}
	side := strings.ToLower(strings.TrimSpace(cfg.Side))
	if side == "" {
		side = "right"
	}
	if side != "right" && side != "left" {
		return nil, fmt.Errorf("tanks: side must be \"right\" or \"left\" (got %q)", cfg.Side)
	}
	rho, err := ResolveDensityKgM3(cfg.Medium, cfg.DensityKgL, cfg.DensityKgM3)
	if err != nil {
		return nil, err
	}
	uf, err := resolveUsableFactor(cfg.UsableFactor)
	if err != nil {
		return nil, err
	}

	const maxSweepRad = 85.0 * math.Pi / 180.0
	dihedrals := resolveWingDihedrals(wing)
	baseStations := make([]wingStationEval, len(wing.Sections))
	curLE := wing.OriginCAD
	for i, sec := range wing.Sections {
		if !isFinite(sec.SpanY) || !isFinite(sec.Chord) || !isFinite(sec.SweepRad) ||
			!isFinite(sec.Dihedral) || !isFinite(sec.TwistRad) || !isFinite(sec.SweepFrac) || !sec.OffsetCAD.IsFinite() {
			return nil, fmt.Errorf("tanks: wing %q section %d has non-finite parameter", wing.ID, i)
		}
		if sec.Chord <= 0 {
			return nil, fmt.Errorf("tanks: wing %q section %d chord must be > 0", wing.ID, i)
		}
		if math.Abs(sec.SweepRad) >= maxSweepRad {
			return nil, fmt.Errorf("tanks: wing %q section %d |sweep| must be < 85 deg", wing.ID, i)
		}
		if i > 0 && sec.SpanY <= wing.Sections[i-1].SpanY {
			return nil, fmt.Errorf("tanks: wing %q section %d span_y must strictly increase", wing.ID, i)
		}
		af, err := airfoil.FromSpec(sec.Airfoil, 65)
		if err != nil {
			return nil, fmt.Errorf("tanks: wing %q section %d airfoil: %w", wing.ID, i, err)
		}
		sinD, cosD := math.Sincos(dihedrals[i])
		if i > 0 {
			prev := wing.Sections[i-1]
			ds := sec.SpanY - prev.SpanY
			dxLE := ds*math.Tan(sec.SweepRad) + sec.SweepFrac*(prev.Chord-sec.Chord)
			curLE = math3d.Vec3{
				X: curLE.X + dxLE,
				Y: curLE.Y + ds*cosD,
				Z: curLE.Z + ds*sinD,
			}
		} else {
			curLE = math3d.Vec3{
				X: wing.OriginCAD.X,
				Y: wing.OriginCAD.Y + sec.SpanY*cosD,
				Z: wing.OriginCAD.Z + sec.SpanY*sinD,
			}
		}
		baseStations[i] = wingStationEval{
			spanY:    sec.SpanY,
			le:       curLE.Add(sec.OffsetCAD),
			chord:    sec.Chord,
			twist:    wing.Incidence + sec.TwistRad,
			dihedral: dihedrals[i],
			af:       af,
		}
	}

	sRoot := baseStations[0].spanY
	sTip := baseStations[len(baseStations)-1].spanY
	halfSpan := sTip - sRoot
	sStart := sRoot + cfg.EtaIn*halfSpan + cfg.RibAllowanceM
	sEnd := sRoot + cfg.EtaOut*halfSpan - cfg.RibAllowanceM
	if sEnd <= sStart+1e-5 {
		return nil, fmt.Errorf("tanks: rib allowance (%g m) collapses spanwise tank bay [%g, %g]", cfg.RibAllowanceM, sStart, sEnd)
	}

	nSpan := cfg.SpanSubdivs
	if nSpan < 8 {
		nSpan = 16
	}
	nChord := cfg.ChordSubdivs
	if nChord < 12 {
		nChord = 32
	}

	spanSamples := buildSortedSamplesWithKinks(sStart, sEnd, nSpan, func() []float64 {
		var kinks []float64
		for _, st := range baseStations {
			if st.spanY > sStart+1e-6 && st.spanY < sEnd-1e-6 {
				kinks = append(kinks, st.spanY)
			}
		}
		return kinks
	}())

	// Evaluate upper and lower skin points at each spanwise station.
	// Ring ordering at each station k:
	//   [0 .. nChord-1]          -> lower skin from front spar to rear spar
	//   [nChord .. 2*nChord-1]   -> upper skin from rear spar back to front spar
	ringLen := 2 * nChord
	verts := make([]math3d.Vec3, 0, len(spanSamples)*ringLen)
	hasRot := wing.RotationDeg.X != 0 || wing.RotationDeg.Y != 0 || wing.RotationDeg.Z != 0

	for _, sVal := range spanSamples {
		seg := 0
		for seg < len(baseStations)-2 && sVal > baseStations[seg+1].spanY {
			seg++
		}
		stA, stB := baseStations[seg], baseStations[seg+1]
		tSpan := (sVal - stA.spanY) / math.Max(stB.spanY-stA.spanY, 1e-12)
		tSpan = math.Max(0, math.Min(1, tSpan))

		cA, cB := stA.chord, stB.chord
		cLocal := (1.0-tSpan)*cA + tSpan*cB
		xf0 := cfg.FrontSparFrac + cfg.SparAllowanceM/cLocal
		xf1 := cfg.RearSparFrac - cfg.SparAllowanceM/cLocal
		if xf1 <= xf0+1e-4 {
			return nil, fmt.Errorf("tanks: spar allowance (%g m) exceeds local spar bay at span %g m", cfg.SparAllowanceM, sVal)
		}

		lowerPts := make([]math3d.Vec3, nChord)
		upperPts := make([]math3d.Vec3, nChord)
		maxGap := 0.0

		for j := 0; j < nChord; j++ {
			u := float64(j) / float64(nChord-1)
			xf := xf0 + u*(xf1-xf0)

			ycA, thA := stA.af.CamberAt(xf)
			ycB, thB := stB.af.CamberAt(xf)
			yuA, ylA := (ycA+0.5*thA)*cA, (ycA-0.5*thA)*cA
			yuB, ylB := (ycB+0.5*thB)*cB, (ycB-0.5*thB)*cB

			pUpperA := evalWingPoint3D(stA, xf*cA, yuA-cfg.SkinAllowanceM)
			pUpperB := evalWingPoint3D(stB, xf*cB, yuB-cfg.SkinAllowanceM)
			pLowerA := evalWingPoint3D(stA, xf*cA, ylA+cfg.SkinAllowanceM)
			pLowerB := evalWingPoint3D(stB, xf*cB, ylB+cfg.SkinAllowanceM)

			yuInterp := (1.0-tSpan)*(yuA-cfg.SkinAllowanceM) + tSpan*(yuB-cfg.SkinAllowanceM)
			ylInterp := (1.0-tSpan)*(ylA+cfg.SkinAllowanceM) + tSpan*(ylB+cfg.SkinAllowanceM)
			gap := yuInterp - ylInterp
			if gap > maxGap {
				maxGap = gap
			}
			if gap < 1e-4 {
				// Pinch gracefully to local mid-camber if skin allowance touches near thin spar corner,
				// while verifying positive overall cross-sectional cavity below.
				pMid := pUpperA.Lerp(pUpperB, tSpan).Add(pLowerA.Lerp(pLowerB, tSpan)).Scale(0.5)
				upperPts[j] = pMid
				lowerPts[j] = pMid
			} else {
				upperPts[j] = pUpperA.Lerp(pUpperB, tSpan)
				lowerPts[j] = pLowerA.Lerp(pLowerB, tSpan)
			}

			if hasRot {
				upperPts[j] = model.RotatePointAboutEulerDeg(upperPts[j], wing.OriginCAD, wing.RotationDeg)
				lowerPts[j] = model.RotatePointAboutEulerDeg(lowerPts[j], wing.OriginCAD, wing.RotationDeg)
			}
			if side == "left" {
				upperPts[j].Y = -upperPts[j].Y
				lowerPts[j].Y = -lowerPts[j].Y
			}
		}
		if maxGap <= 2e-4 {
			return nil, fmt.Errorf("tanks: skin allowance (%g m) exceeds airfoil thickness at span %g m", cfg.SkinAllowanceM, sVal)
		}
		for j := 0; j < nChord; j++ {
			verts = append(verts, lowerPts[j])
		}
		for j := 0; j < nChord; j++ {
			verts = append(verts, upperPts[nChord-1-j])
		}
	}

	nRings := len(spanSamples)
	tris := make([][3]uint32, 0, (nRings-1)*ringLen*2+4*(nChord-1))

	// Side walls connecting ring k to ring k+1.
	for k := 0; k < nRings-1; k++ {
		b0 := uint32(k * ringLen)
		b1 := uint32((k + 1) * ringLen)
		for j := 0; j < ringLen; j++ {
			jn := uint32((j + 1) % ringLen)
			ju := uint32(j)
			tris = append(tris,
				[3]uint32{b0 + ju, b1 + ju, b1 + jn},
				[3]uint32{b0 + ju, b1 + jn, b0 + jn},
			)
		}
	}

	// Exact x-monotone chordwise strip triangulation on inboard (k=0) and outboard (k=nRings-1) rib end-caps.
	// Lower vertex j is at offset j; corresponding upper vertex at same chordwise station j is at offset (2*nChord - 1 - j).
	bIn := uint32(0)
	bOut := uint32((nRings - 1) * ringLen)
	for j := 0; j < nChord-1; j++ {
		l0 := uint32(j)
		l1 := uint32(j + 1)
		u0 := uint32(ringLen - 1 - j)
		u1 := uint32(ringLen - 2 - j)

		// Inboard rib cap (outward normal -span for right wing).
		tris = append(tris,
			[3]uint32{bIn + l0, bIn + l1, bIn + u1},
			[3]uint32{bIn + l0, bIn + u1, bIn + u0},
		)
		// Outboard rib cap (outward normal +span for right wing).
		tris = append(tris,
			[3]uint32{bOut + l0, bOut + u1, bOut + l1},
			[3]uint32{bOut + l0, bOut + u0, bOut + u1},
		)
	}

	ensureOutwardMeshOrientation(verts, tris)

	props, err := ComputeMeshMassProperties(verts, tris, rho, uf)
	if err != nil {
		return nil, err
	}
	id := strings.TrimSpace(cfg.ID)
	if id == "" {
		id = wing.ID + "_tank_" + side
	}
	name := strings.TrimSpace(cfg.Name)
	if name == "" {
		name = id
	}
	med := cfg.Medium
	if med == "" {
		med = MediumJetA
	}
	return &VolumetricTank{
		ID:           id,
		Name:         name,
		Kind:         "wingbox",
		Medium:       med,
		DensityKgM3:  rho,
		UsableFactor: uf,
		FeedPriority: cfg.FeedPriority,
		Mesh:         TankMesh{Vertices: verts, Triangles: tris},
		Full:         props,
	}, nil
}

// BuildSymmetricWingboxTanks builds matched left and right conformal wingbox
// tanks with equal FeedPriority so multi-tank burn depletes them symmetrically.
func BuildSymmetricWingboxTanks(wing model.WingSpec, cfg WingboxTankSpec) (left, right *VolumetricTank, err error) {
	baseID := strings.TrimSpace(cfg.ID)
	if baseID == "" {
		baseID = wing.ID + "_wingbox"
	}
	baseName := strings.TrimSpace(cfg.Name)
	if baseName == "" {
		baseName = baseID
	}
	cfgR := cfg
	cfgR.Side = "right"
	cfgR.ID = baseID + "_r"
	cfgR.Name = baseName + " (Right)"
	right, err = BuildWingboxTank(wing, cfgR)
	if err != nil {
		return nil, nil, err
	}
	cfgL := cfg
	cfgL.Side = "left"
	cfgL.ID = baseID + "_l"
	cfgL.Name = baseName + " (Left)"
	left, err = BuildWingboxTank(wing, cfgL)
	if err != nil {
		return nil, nil, err
	}
	return left, right, nil
}

func evalWingPoint3D(st wingStationEval, xc, zc float64) math3d.Vec3 {
	sinT, cosT := math.Sincos(st.twist)
	sinD, cosD := math.Sincos(st.dihedral)
	xr := xc*cosT + zc*sinT
	zr := -xc*sinT + zc*cosT
	return math3d.Vec3{
		X: st.le.X + xr,
		Y: st.le.Y - zr*sinD,
		Z: st.le.Z + zr*cosD,
	}
}


func ensureOutwardMeshOrientation(verts []math3d.Vec3, tris [][3]uint32) {
	if len(verts) == 0 || len(tris) == 0 {
		return
	}
	ref := verts[0]
	var vol6 float64
	for _, t := range tris {
		a := verts[t[0]].Sub(ref)
		b := verts[t[1]].Sub(ref)
		c := verts[t[2]].Sub(ref)
		vol6 += a.Dot(b.Cross(c))
	}
	if vol6 < 0 {
		for i := range tris {
			tris[i][1], tris[i][2] = tris[i][2], tris[i][1]
		}
	}
}

func buildSortedSamplesWithKinks(a, b float64, nDivs int, kinks []float64) []float64 {
	pts := make([]float64, 0, nDivs+1+len(kinks))
	for i := 0; i <= nDivs; i++ {
		u := float64(i) / float64(nDivs)
		pts = append(pts, a+u*(b-a))
	}
	pts = append(pts, kinks...)
	sort.Float64s(pts)
	out := make([]float64, 0, len(pts))
	for _, v := range pts {
		if len(out) == 0 || v-out[len(out)-1] > 1e-6*(b-a) {
			out = append(out, v)
		}
	}
	out[0] = a
	out[len(out)-1] = b
	return out
}

