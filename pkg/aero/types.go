// Package aero defines shared aerodynamic types, decoupled geometry inputs,
// solver options, visualization buffers, and multi-fidelity solver contracts.
package aero

import (
	"math"

	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

// AeroFlag bitmask constants reported in AeroCoeffs.Flags.
const (
	AeroFlagExtrapolated    uint32 = 1 << iota
	AeroFlagStall
	AeroFlagBuffet
	AeroFlagVortexBreakdown
	AeroFlagTransonic
	AeroFlagSupersonic
	AeroFlagGroundEffect
)

// RefGeometry aliases canonical SI aerodynamic reference geometry from pkg/model.
type RefGeometry = model.ReferenceGeom

// AirfoilSection is the decoupled 2D airfoil polyline consumed by pkg/aero/l1
// and pkg/aero/highspeed (ordered TE-upper -> LE -> TE-lower, normalized chord [0,1]).
type AirfoilSection struct {
	ID             string
	Points         []math3d.Vec2 // Ordered TE-upper -> LE -> TE-lower
	Chord          float64
	ThicknessRatio float64 // Max t/c
	MaxThickXC     float64 // x/c of max thickness (e.g. 0.30)
	CamberRatio    float64 // Max camber / c
	TEGap          float64 // Trailing-edge gap / c
	Supercritical  bool    // True for SC(2) supercritical sections (kappa_A = 0.95)
}

// VLMPanel represents a single lifting-surface quadrilateral panel in CAD frame (+X aft, +Y right, +Z up).
type VLMPanel struct {
	SurfaceID      int
	SpanIdx        int
	ChordIdx       int
	P0, P1, P2, P3 math3d.Vec3 // Corners: P0(LE-in), P1(LE-out), P2(TE-out), P3(TE-in)
	BoundA, BoundB math3d.Vec3 // 1/4-chord bound vortex endpoints
	Collocation    math3d.Vec3 // 3/4-chord collocation point
	Normal         math3d.Vec3 // Unit upward/outward normal in CAD frame
	Area           float64
	Chord          float64
	Span           float64
	ControlSlot    int         // -1 if fixed surface, else model.ControlSlot index [0..15]
	ControlGain    float64     // +1 or -1 (e.g. asymmetric aileron)
	HingePoint     math3d.Vec3 // Point on hinge line in CAD frame
	HingeAxis      math3d.Vec3 // Unit hinge axis vector in CAD frame
	IsTrailingEdge bool
}

// VLMMesh is a decoupled multi-surface vortex lattice mesh in CAD frame.
type VLMMesh struct {
	Name   string
	Ref    RefGeometry
	Panels []VLMPanel
	// Optional spanwise strip metadata for Trefftz-plane & viscous coupling
	NumStrips int
}

// AreaDistribution holds Mach-cut cross-sectional areas A(x, theta) for Supersonic Area Rule.
type AreaDistribution struct {
	Mach       float64
	RollAngles []float64   // theta in [0, 2*pi) [rad]
	XStations  []float64   // x in [x_min, x_max] [m]
	Areas      [][]float64 // Areas[rollIdx][xIdx] in [m^2]
	MaxArea    float64
	Length     float64
	Volume     float64
}

// AeroFieldMesh carries flat []float32 SoA surface geometry & scalar overlays
// for zero-copy upload to pkg/render/gpu and pkg/render/swrast (@lead-ui #10/#15).
type AeroFieldMesh struct {
	Positions []float32 // 3*N_vert (X,Y,Z in CAD frame)
	Normals   []float32 // 3*N_vert
	Indices   []uint32  // 3*N_tri
	PanelID   []uint32  // Per-triangle source panel ID for viewport picking
	Cp        []float32
	Cf        []float32
	Gamma     []float32
	MachLocal []float32
	Vorticity []float32
	HeatFlux  []float32 // Convective heat flux q_w [W/m^2]
}

// StreamlineSet uses CSR-packed polylines (zero per-point allocations).
type StreamlineSet struct {
	Points  []float32 // 3*N_pts (X,Y,Z)
	Scalars []float32 // N_pts
	Offsets []uint32  // len = N_lines + 1
}

// SpanLoad holds spanwise aerodynamic load distributions along a lifting surface.
type SpanLoad struct {
	SurfaceID string
	Y         []float64 // Spanwise coordinate [m]
	Chord     []float64 // Local chord [m]
	Cl        []float64
	Cdi       []float64
	Cm        []float64
	Gamma     []float64
}

// MachCone defines a supersonic Mach cone for 3D viewport rendering.
type MachCone struct {
	Apex      [3]float32
	Axis      [3]float32
	HalfAngle float32 // mu = arcsin(1/M) [rad]
	Length    float32
}

// SolveOptions configures solver execution, cancellation progress, concurrency, and determinism.
type SolveOptions struct {
	Progress   func(model.ProgressEvent)
	MaxWorkers int
	UseGPU     bool
	Seed       uint64
	RunID      string
}

type SolveOption func(*SolveOptions)

func WithProgress(fn func(model.ProgressEvent)) SolveOption {
	return func(o *SolveOptions) { o.Progress = fn }
}
func WithWorkers(n int) SolveOption   { return func(o *SolveOptions) { o.MaxWorkers = n } }
func WithGPU(enable bool) SolveOption { return func(o *SolveOptions) { o.UseGPU = enable } }
func WithSeed(seed uint64) SolveOption { return func(o *SolveOptions) { o.Seed = seed } }
func WithRunID(id string) SolveOption  { return func(o *SolveOptions) { o.RunID = id } }

func ApplyOptions(opts []SolveOption) SolveOptions {
	var o SolveOptions
	for _, fn := range opts {
		if fn != nil {
			fn(&o)
		}
	}
	return o
}

// GenerateNACA4 generates a cosine-spaced NACA 4-digit airfoil section (TE-upper -> LE -> TE-lower).
// Useful for built-in V&V tests and decoupled Level-1 testing.
func GenerateNACA4(m, p, t float64, nPerSide int) *AirfoilSection {
	if nPerSide < 16 {
		nPerSide = 80
	}
	nTot := 2*nPerSide - 1
	pts := make([]math3d.Vec2, nTot)
	evalSide := func(x float64) (yt, yc, dyc float64) {
		yt = 5.0 * t * (0.2969*math.Sqrt(x) - 0.1260*x - 0.3516*x*x + 0.2843*x*x*x - 0.1036*x*x*x*x)
		if m > 0 && p > 0 && p < 1 {
			if x < p {
				yc = (m / (p * p)) * (2*p*x - x*x)
				dyc = (2 * m / (p * p)) * (p - x)
			} else {
				yc = (m / ((1 - p) * (1 - p))) * ((1 - 2*p) + 2*p*x - x*x)
				dyc = (2 * m / ((1 - p) * (1 - p))) * (p - x)
			}
		}
		return
	}
	// Upper surface: TE (i=0) -> LE (i=nPerSide-1)
	for i := 0; i < nPerSide; i++ {
		beta := math.Pi * float64(i) / float64(nPerSide-1)
		x := 0.5 * (1.0 + math.Cos(beta)) // 1 -> 0
		yt, yc, dyc := evalSide(x)
		theta := math.Atan(dyc)
		pts[i] = math3d.Vec2{X: x - yt*math.Sin(theta), Y: yc + yt*math.Cos(theta)}
	}
	// Lower surface: LE+1 -> TE
	for i := 1; i < nPerSide; i++ {
		beta := math.Pi * float64(i) / float64(nPerSide-1)
		x := 0.5 * (1.0 - math.Cos(beta)) // 0 -> 1
		yt, yc, dyc := evalSide(x)
		theta := math.Atan(dyc)
		pts[nPerSide-1+i] = math3d.Vec2{X: x + yt*math.Sin(theta), Y: yc - yt*math.Cos(theta)}
	}
	// Exact sharp TE closure
	pts[0] = math3d.Vec2{X: 1.0, Y: 0.0}
	pts[nTot-1] = math3d.Vec2{X: 1.0, Y: 0.0}
	return &AirfoilSection{
		Chord:          1.0,
		ThicknessRatio: t,
		MaxThickXC:     0.30,
		CamberRatio:    m,
		Points:         pts,
	}
}
