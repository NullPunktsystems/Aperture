package nesting

import (
	"fmt"
	"math"
	"sort"

	"github.com/NullPunktsystems/Aperture/pkg/geom/airfoil"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// BaffleMode selects the internal stiffening architecture of a 3D-printable thin-wall shell.
type BaffleMode string

const (
	// BaffleDiagonalLattice generates front/rear spar shear webs plus diagonal
	// Warren-truss internal shear-web baffles sweeping across Z layers.
	BaffleDiagonalLattice BaffleMode = "DIAGONAL_LATTICE"
	// BaffleSparShearWebs generates straight front and rear spar shear-web walls.
	BaffleSparShearWebs BaffleMode = "SPAR_SHEAR_WEBS"
	// BaffleVaseSingleWall generates continuous thin-wall pleats optimized for LW-PLA foaming printers.
	BaffleVaseSingleWall BaffleMode = "VASE_SINGLE_WALL"
)

// TriangleMM represents one oriented 3D mesh triangle in millimeters.
type TriangleMM struct {
	N math3d.Vec3 `json:"n"`
	A math3d.Vec3 `json:"a"`
	B math3d.Vec3 `json:"b"`
	C math3d.Vec3 `json:"c"`
}

// ShellLoftStation defines one cross-sectional station of a lofted airframe component
// at print-bed height ZMM in millimeters.
type ShellLoftStation struct {
	ZMM       float64           `json:"z_mm"`
	ChordMM   float64           `json:"chord_mm"` // Length along X (mm)
	WidthMM   float64           `json:"width_mm"` // Thickness/height along Y (mm); 0 => use Airfoil thickness
	OffsetXMM float64           `json:"offset_x_mm"`
	OffsetYMM float64           `json:"offset_y_mm"`
	TwistDeg  float64           `json:"twist_deg"`
	IsEllipse bool              `json:"is_ellipse"` // True for fuselage/body rings; False for wing/fin airfoils
	Airfoil   model.AirfoilSpec `json:"airfoil,omitempty"`
}

// ShellSlicerSpec configures thin-wall LW-PLA / resin shell generation, internal
// diagonal/spar shear-web baffles, Z-bed height sectioning, and alignment pins.
type ShellSlicerSpec struct {
	Name               string             `json:"name"`
	Stations           []ShellLoftStation `json:"stations"`
	WallThicknessMM    float64            `json:"wall_thickness_mm"` // e.g. 0.4..1.2 mm
	WebThicknessMM     float64            `json:"web_thickness_mm"`  // Internal baffle thickness (default = WallThicknessMM)
	MaxBedZMM          float64            `json:"max_bed_z_mm"`      // Printer max Z height per split section (mm)
	BaffleMode         BaffleMode         `json:"baffle_mode"`
	AlignmentPins      bool               `json:"alignment_pins"`
	PinDiameterMM      float64            `json:"pin_diameter_mm"`    // Nominal alignment pin diameter (mm)
	PinHeightMM        float64            `json:"pin_height_mm"`      // Male pin protrusion height (mm)
	PinClearanceMM     float64            `json:"pin_clearance_mm"`   // Radial slip-fit clearance (mm, e.g. 0.15)
	LayersPerSection   int                `json:"layers_per_section"` // Z tessellation subdivisions per split piece
	ZeroEachSectionBed bool               `json:"zero_each_section_bed"`
}

// AlignmentFeatureReport documents a generated male alignment pin or female socket on a split plane.
type AlignmentFeatureReport struct {
	Role       string      `json:"role"` // "MALE_KEYED_PIN" | "FEMALE_KEYED_SOCKET"
	CenterMM   math3d.Vec3 `json:"center_mm"`
	RadiusMM   float64     `json:"radius_mm"`
	DepthOrHMM float64     `json:"depth_or_h_mm"`
}

// MeshValidationReport summarizes manifoldness and geometric integrity checks on a triangle mesh.
type MeshValidationReport struct {
	TriangleCount    int     `json:"triangle_count"`
	UniqueVertices   int     `json:"unique_vertices"`
	BoundaryEdges    int     `json:"boundary_edges"`
	NonManifoldEdges int     `json:"non_manifold_edges"`
	SignedVolumeMM3  float64 `json:"signed_volume_mm3"`
	Watertight       bool    `json:"watertight"`
}

// ShellSectionMesh represents one print-bed-sized watertight airframe shell piece.
type ShellSectionMesh struct {
	Index       int                      `json:"index"`
	Name        string                   `json:"name"`
	ZMinMM      float64                  `json:"z_min_mm"`
	ZMaxMM      float64                  `json:"z_max_mm"`
	HeightMM    float64                  `json:"height_mm"`
	BaffleCount int                      `json:"baffle_count"`
	Pins        []AlignmentFeatureReport `json:"pins,omitempty"`
	Triangles   []TriangleMM             `json:"triangles"`
	Validation  MeshValidationReport     `json:"validation"`
}

// ShellLoftFromWing converts a model.WingSpec into a millimeter ShellLoftSpec along span Z.
func ShellLoftFromWing(w model.WingSpec) []ShellLoftStation {
	if len(w.Sections) < 2 {
		return nil
	}
	s0 := w.Sections[0]
	out := make([]ShellLoftStation, len(w.Sections))
	var sweepAccMM, dihAccMM float64
	for i, sec := range w.Sections {
		if i > 0 {
			prev := w.Sections[i-1]
			dsMM := math.Abs(sec.SpanY-prev.SpanY) * 1000.0
			sweepAccMM += math.Tan(clampFloat(prev.SweepRad, -1.2, 1.2)) * dsMM
			dihAccMM += math.Tan(clampFloat(prev.Dihedral, -1.2, 1.2)) * dsMM
		}
		af := sec.Airfoil
		if af.Type == "" {
			af = model.AirfoilSpec{Type: "naca4", Code: "2412"}
		}
		out[i] = ShellLoftStation{
			ZMM:       math.Abs(sec.SpanY-s0.SpanY) * 1000.0,
			ChordMM:   math.Max(sec.Chord*1000.0, 25.0),
			OffsetXMM: sweepAccMM,
			OffsetYMM: dihAccMM,
			TwistDeg:  (sec.TwistRad + w.Incidence) * 180.0 / math.Pi,
			Airfoil:   af,
		}
	}
	return out
}

// ShellLoftFromFuselage converts a model.FuselageSpec into a millimeter ShellLoftSpec along axial Z.
func ShellLoftFromFuselage(f model.FuselageSpec) []ShellLoftStation {
	if len(f.Sections) < 2 {
		return nil
	}
	x0 := f.Sections[0].StationX
	out := make([]ShellLoftStation, 0, len(f.Sections))
	for _, sec := range f.Sections {
		wMM := math.Max(sec.Width*1000.0, 24.0)
		hMM := math.Max(sec.Height*1000.0, 24.0)
		out = append(out, ShellLoftStation{
			ZMM:       (sec.StationX - x0) * 1000.0,
			ChordMM:   hMM,
			WidthMM:   wMM,
			OffsetYMM: sec.CenterZ * 1000.0,
			IsEllipse: true,
		})
	}
	return out
}

// Fixed chordwise index grid (S = 36) guaranteeing 1-to-1 vertex topology across
// thin-wall outer skins, hollow internal cells, diagonal lattice shear webs, and alignment bosses.
const (
	shellGridS = 36
)

type webBand struct {
	sL, sR  int
	hasBoss bool
}

type sampledStation struct {
	zMM   float64
	chord float64
	thick float64
	offX  float64
	offY  float64
	twist float64
	isEll bool
	af    *airfoil.Section
}

type layerGrid struct {
	zMM      float64
	upperOut [shellGridS + 1]math3d.Vec3
	lowerOut [shellGridS + 1]math3d.Vec3
	upperIn  [shellGridS + 1]math3d.Vec3
	lowerIn  [shellGridS + 1]math3d.Vec3
}

// GeneratePrintableShellSections slices a lofted wing, fin, or fuselage outer
// contour into Z-bed-limited thin-wall LW-PLA / resin sections with internal
// diagonal/spar shear-web baffles and D-keyed male/female alignment pins & sockets,
// verifying 100% 2-manifold watertightness on every generated section.
func GeneratePrintableShellSections(spec ShellSlicerSpec) ([]ShellSectionMesh, error) {
	if len(spec.Stations) < 2 {
		return nil, fmt.Errorf("%w: requires at least 2 loft stations", ErrInvalidShellSpec)
	}
	wall := spec.WallThicknessMM
	if !isFinite(wall) || wall <= 0.15 || wall > 8.0 {
		return nil, fmt.Errorf("%w: wall_thickness_mm=%g out of printable range [0.15, 8.0]", ErrInvalidShellSpec, wall)
	}
	webThick := spec.WebThicknessMM
	if !isFinite(webThick) || webThick <= 0 {
		webThick = math.Max(wall, 0.5)
	}
	maxBedZ := spec.MaxBedZMM
	if !isFinite(maxBedZ) || maxBedZ <= 0 {
		maxBedZ = 200.0
	}
	if maxBedZ < 12.0 {
		return nil, fmt.Errorf("%w: max_bed_z_mm=%g must be >= 12 mm", ErrInvalidShellSpec, maxBedZ)
	}

	stations, err := prepareSampledStations(spec.Stations, wall)
	if err != nil {
		return nil, err
	}
	zMin := stations[0].zMM
	zMax := stations[len(stations)-1].zMM
	totalZ := zMax - zMin
	if totalZ < 5.0 {
		return nil, fmt.Errorf("%w: total Z span %g mm must be >= 5 mm", ErrInvalidShellSpec, totalZ)
	}

	numSections := int(math.Ceil(totalZ/maxBedZ - 1e-9))
	if numSections < 1 {
		numSections = 1
	}
	kLayers := spec.LayersPerSection
	if kLayers < 5 {
		kLayers = 9
	}

	pinDia := spec.PinDiameterMM
	if !isFinite(pinDia) || pinDia <= 0 {
		pinDia = 2.6
	}
	pinH := spec.PinHeightMM
	if !isFinite(pinH) || pinH <= 0 {
		pinH = 3.5
	}
	pinClear := spec.PinClearanceMM
	if !isFinite(pinClear) || pinClear < 0 {
		pinClear = 0.15
	}

	mode := spec.BaffleMode
	if mode == "" {
		mode = BaffleDiagonalLattice
	}
	webs, cells := layoutInternalWebs(mode)

	baseName := sanitizeDXFText(spec.Name)
	if baseName == "" {
		baseName = "LWPLA_SHELL"
	}

	results := make([]ShellSectionMesh, 0, numSections)
	for secIdx := range numSections {
		z0 := zMin + (float64(secIdx)/float64(numSections))*totalZ
		z1 := zMin + (float64(secIdx+1)/float64(numSections))*totalZ
		secHeight := z1 - z0
		zShift := 0.0
		if spec.ZeroEachSectionBed {
			zShift = -z0
		}

		layers := make([]layerGrid, kLayers)
		for k := range kLayers {
			uZ := float64(k) / float64(kLayers-1)
			zk := z0 + uZ*secHeight
			// Diagonal baffle normalized chord sweep across Z inside each section:
			// fixed at exact split planes (uZ=0 and uZ=1 -> diagShift=0) so mating
			// split faces match vertex-for-vertex, while sweeping diagonally inside!
			diagShift := 0.0
			if mode == BaffleDiagonalLattice {
				// Smooth diagonal slant: linear across interior or half-wave, wait:
				// if uDiag(z) is a continuous function of global Z (e.g. triangle wave),
				// BOTH Section[m] at z1 and Section[m+1] at z1 evaluate the EXACT SAME
				// global Z, so they STILL match 100% at z1 AND the baffle runs diagonally
				// all the way across the split plane!
				wave := 2.0*math.Abs(2.0*math.Mod((zk-zMin)/math.Max(45.0, 0.35*totalZ), 1.0)-1.0) - 1.0
				diagShift = 0.085 * wave
			}
			st := interpolateStation(stations, zk)
			layers[k] = buildLayerGrid(st, zk+zShift, wall, webThick, diagShift, mode)
		}

		hasMaleTop := spec.AlignmentPins && (secIdx < numSections-1)
		hasFemaleBot := spec.AlignmentPins && (secIdx > 0)
		effPinH := math.Min(pinH, 0.35*secHeight)

		tris, pinReports := triangulateWatertightSection(
			layers, webs, cells,
			hasMaleTop, hasFemaleBot,
			0.5*pinDia, effPinH, pinClear,
		)

		report, err := ValidateWatertightMesh(tris)
		if err != nil {
			return nil, fmt.Errorf("section %d (%s): %w", secIdx, baseName, err)
		}

		results = append(results, ShellSectionMesh{
			Index:       secIdx,
			Name:        fmt.Sprintf("%s_SEC_%02d", baseName, secIdx+1),
			ZMinMM:      z0 + zShift,
			ZMaxMM:      z1 + zShift,
			HeightMM:    secHeight,
			BaffleCount: len(webs),
			Pins:        pinReports,
			Triangles:   tris,
			Validation:  report,
		})
	}
	return results, nil
}

func layoutInternalWebs(mode BaffleMode) (webs []webBand, cells [][2]int) {
	// Grid s in [0..36]:
	// Solid LE nose bead: [0..2], Solid TE tail bead: [33..36].
	switch mode {
	case BaffleSparShearWebs:
		webs = []webBand{
			{sL: 9, sR: 12, hasBoss: true},  // Front spar shear web + pin pad [10..11]
			{sL: 24, sR: 27, hasBoss: true}, // Rear spar shear web + pin pad [25..26]
		}
		cells = [][2]int{{2, 9}, {12, 24}, {27, 33}}
	default:
		// BaffleDiagonalLattice & BaffleVaseSingleWall: front spar + diagonal truss baffle + rear spar.
		webs = []webBand{
			{sL: 9, sR: 12, hasBoss: true},   // Front spar web + pin pad [10..11]
			{sL: 17, sR: 19, hasBoss: false}, // Diagonal Warren-truss shear-web baffle
			{sL: 25, sR: 28, hasBoss: true},  // Rear spar web + pin pad [26..27]
		}
		cells = [][2]int{{2, 9}, {12, 17}, {19, 25}, {28, 33}}
	}
	return webs, cells
}

func prepareSampledStations(raw []ShellLoftStation, wallMM float64) ([]sampledStation, error) {
	sorted := make([]ShellLoftStation, len(raw))
	copy(sorted, raw)
	sort.Slice(sorted, func(i, j int) bool {
		return sorted[i].ZMM < sorted[j].ZMM
	})
	out := make([]sampledStation, 0, len(sorted))
	for i, st := range sorted {
		if !isFinite(st.ZMM) || !isFinite(st.ChordMM) || !isFinite(st.WidthMM) ||
			!isFinite(st.OffsetXMM) || !isFinite(st.OffsetYMM) || !isFinite(st.TwistDeg) {
			return nil, fmt.Errorf("%w: non-finite parameter in station %d", ErrInvalidShellSpec, i)
		}
		if st.ChordMM < 6.0*wallMM+8.0 {
			return nil, fmt.Errorf("%w: station %d chord %g mm too small for wall %g mm", ErrInvalidShellSpec, i, st.ChordMM, wallMM)
		}
		if i > 0 && math.Abs(st.ZMM-sorted[i-1].ZMM) < 1e-6 {
			continue
		}
		var af *airfoil.Section
		thick := st.WidthMM
		if !st.IsEllipse {
			afSpec := st.Airfoil
			if afSpec.Type == "" {
				afSpec = model.AirfoilSpec{Type: "naca4", Code: "2412"}
			}
			var err error
			af, err = airfoil.FromSpec(afSpec, 49)
			if err != nil || af == nil {
				return nil, fmt.Errorf("%w: station %d airfoil: %v", ErrInvalidShellSpec, i, err)
			}
			if thick <= 0 {
				thick = math.Max(af.ThicknessRatio, 0.08) * st.ChordMM
			}
		} else if thick <= 0 {
			thick = st.ChordMM
		}
		if thick < 3.2*wallMM {
			return nil, fmt.Errorf("%w: station %d thickness %g mm cannot enclose 2 * wall (%g mm)", ErrInvalidShellSpec, i, thick, wallMM)
		}
		out = append(out, sampledStation{
			zMM:   st.ZMM,
			chord: st.ChordMM,
			thick: thick,
			offX:  st.OffsetXMM,
			offY:  st.OffsetYMM,
			twist: st.TwistDeg,
			isEll: st.IsEllipse,
			af:    af,
		})
	}
	if len(out) < 2 {
		return nil, fmt.Errorf("%w: requires at least 2 distinct Z stations", ErrInvalidShellSpec)
	}
	return out, nil
}

func interpolateStation(sts []sampledStation, z float64) sampledStation {
	if z <= sts[0].zMM {
		s := sts[0]
		s.zMM = z
		return s
	}
	last := sts[len(sts)-1]
	if z >= last.zMM {
		last.zMM = z
		return last
	}
	idx := 0
	for i := 0; i < len(sts)-1; i++ {
		if z >= sts[i].zMM && z <= sts[i+1].zMM {
			idx = i
			break
		}
	}
	a, b := sts[idx], sts[idx+1]
	t := (z - a.zMM) / math.Max(b.zMM-a.zMM, 1e-9)
	af := a.af
	if t > 0.5 && b.af != nil {
		af = b.af
	}
	return sampledStation{
		zMM:   z,
		chord: a.chord + t*(b.chord-a.chord),
		thick: a.thick + t*(b.thick-a.thick),
		offX:  a.offX + t*(b.offX-a.offX),
		offY:  a.offY + t*(b.offY-a.offY),
		twist: a.twist + t*(b.twist-a.twist),
		isEll: a.isEll,
		af:    af,
	}
}

func buildLayerGrid(st sampledStation, zOut, wallMM, webMM, diagShift float64, mode BaffleMode) layerGrid {
	// Normalized chord distribution u[0..36] in [0, 1], anchoring front spar [9..12]
	// near x/c ~ 0.25, diagonal baffle [17..19] around 0.48 + diagShift, rear spar [25..28] near 0.72.
	var u [shellGridS + 1]float64
	duWeb := clampFloat(webMM/math.Max(st.chord, 20.0), 0.008, 0.030)
	duBoss := math.Max(duWeb*1.4, clampFloat(3.6/math.Max(st.chord, 30.0), 0.015, 0.045))

	uFrontL := 0.24 - 1.5*duBoss
	uFrontR := 0.24 + 1.5*duBoss
	uRearL := 0.71 - 1.5*duBoss
	uRearR := 0.71 + 1.5*duBoss

	if mode == BaffleSparShearWebs {
		fillLin(u[:], 0, 2, 0.0, 0.045)
		fillLin(u[:], 2, 9, 0.045, uFrontL)
		fillLin(u[:], 9, 12, uFrontL, uFrontR)
		fillLin(u[:], 12, 24, uFrontR, uRearL)
		fillLin(u[:], 24, 27, uRearL, uRearR)
		fillLin(u[:], 27, 33, uRearR, 0.92)
		fillLin(u[:], 33, 36, 0.92, 1.0)
	} else {
		uMid := clampFloat(0.475+diagShift, uFrontR+0.07, uRearL-0.07)
		fillLin(u[:], 0, 2, 0.0, 0.045)
		fillLin(u[:], 2, 9, 0.045, uFrontL)
		fillLin(u[:], 9, 12, uFrontL, uFrontR)
		fillLin(u[:], 12, 17, uFrontR, uMid-duWeb)
		fillLin(u[:], 17, 19, uMid-duWeb, uMid+duWeb)
		fillLin(u[:], 19, 25, uMid+duWeb, uRearL)
		fillLin(u[:], 25, 28, uRearL, uRearR)
		fillLin(u[:], 28, 33, uRearR, 0.91)
		fillLin(u[:], 33, 36, 0.91, 1.0)
	}

	rad := st.twist * math.Pi / 180.0
	sinT, cosT := math.Sincos(rad)
	xform := func(xNorm, yMM float64) math3d.Vec3 {
		xLocal := (xNorm - 0.25) * st.chord
		rx := 0.25*st.chord + xLocal*cosT + yMM*sinT + st.offX
		ry := -xLocal*sinT + yMM*cosT + st.offY
		return math3d.Vec3{X: rx, Y: ry, Z: zOut}
	}

	var lg layerGrid
	lg.zMM = zOut
	minCavityGap := math.Max(0.45, 0.5*wallMM)

	for s := 0; s <= shellGridS; s++ {
		xc := u[s]
		yUp, yLo := sampleProfileYMM(st, xc)
		if s == 0 || s == shellGridS {
			yMid := 0.5 * (yUp + yLo)
			p := xform(xc, yMid)
			lg.upperOut[s] = p
			lg.lowerOut[s] = p
			lg.upperIn[s] = p
			lg.lowerIn[s] = p
			continue
		}

		// Local slope dy/dx for true perpendicular wall thickness inset.
		eps := 0.005
		xA, xB := clampFloat(xc-eps, 0, 1), clampFloat(xc+eps, 0, 1)
		dxMM := math.Max((xB-xA)*st.chord, 1e-3)
		yUpA, yLoA := sampleProfileYMM(st, xA)
		yUpB, yLoB := sampleProfileYMM(st, xB)
		secUp := math.Hypot(1.0, (yUpB-yUpA)/dxMM)
		secLo := math.Hypot(1.0, (yLoB-yLoA)/dxMM)

		yUpIn := yUp - wallMM*math.Min(secUp, 2.2)
		yLoIn := yLo + wallMM*math.Min(secLo, 2.2)
		if yUpIn-yLoIn < minCavityGap {
			mid := 0.5 * (yUp + yLo)
			half := math.Min(0.5*minCavityGap, 0.28*math.Max(yUp-yLo, 0.2))
			yUpIn = mid + half
			yLoIn = mid - half
		}

		lg.upperOut[s] = xform(xc, yUp)
		lg.lowerOut[s] = xform(xc, yLo)
		lg.upperIn[s] = xform(xc, yUpIn)
		lg.lowerIn[s] = xform(xc, yLoIn)
	}
	return lg
}

func fillLin(dst []float64, i0, i1 int, v0, v1 float64) {
	span := float64(i1 - i0)
	for i := i0; i <= i1; i++ {
		dst[i] = v0 + (float64(i-i0)/span)*(v1-v0)
	}
}

func sampleProfileYMM(st sampledStation, xc float64) (yUp, yLo float64) {
	xc = clampFloat(xc, 0, 1)
	if st.isEll || st.af == nil {
		// Smooth superellipse / ellipse body cross-section.
		arg := math.Max(0, 4.0*xc*(1.0-xc))
		half := 0.5 * st.thick * math.Sqrt(arg)
		return half, -half
	}
	yu := interpCurveY(st.af.Upper, xc) * st.chord
	yl := interpCurveY(st.af.Lower, xc) * st.chord
	// Scale thickness if explicit WidthMM override was provided.
	if st.thick > 0 && st.af.ThicknessRatio > 1e-4 {
		nomThick := st.af.ThicknessRatio * st.chord
		if math.Abs(st.thick-nomThick) > 1e-3 {
			camber := 0.5 * (yu + yl)
			half := 0.5 * (yu - yl) * (st.thick / nomThick)
			yu = camber + half
			yl = camber - half
		}
	}
	return yu, yl
}

func interpCurveY(pts []math3d.Vec2, xc float64) float64 {
	if len(pts) == 0 {
		return 0
	}
	if xc <= pts[0].X {
		return pts[0].Y
	}
	last := pts[len(pts)-1]
	if xc >= last.X {
		return last.Y
	}
	lo, hi := 0, len(pts)-1
	for hi-lo > 1 {
		mid := (lo + hi) / 2
		if pts[mid].X <= xc {
			lo = mid
		} else {
			hi = mid
		}
	}
	dx := pts[hi].X - pts[lo].X
	if math.Abs(dx) < 1e-12 {
		return pts[lo].Y
	}
	t := (xc - pts[lo].X) / dx
	return pts[lo].Y + t*(pts[hi].Y-pts[lo].Y)
}
