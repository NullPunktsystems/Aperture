// Package wake implements regularized 3D Biot-Savart velocity/vorticity field
// evaluation (Vatistas and Rankine viscous cores), RK2/RK4 3D streamline
// integration, spatial-marching Trefftz-plane wake roll-up with tip-vortex core
// tracking, and direct Vulkan/scene geometry buffer builders.
package wake

import (
	"context"
	"errors"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l2"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

const (
	inv4Pi = 1.0 / (4.0 * math.Pi)
	inv2Pi = 1.0 / (2.0 * math.Pi)
)

// CoreModel selects the viscous vortex-core regularization profile eliminating 1/r singularities.
type CoreModel uint8

const (
	CoreVatistas CoreModel = iota // Algebraic Vatistas (n=2) smooth viscous core
	CoreRankine                   // Solid-body rotation inside r < r_c, potential 1/r outside
)

// FieldConfig configures a 3D vortex-filament velocity field.
type FieldConfig struct {
	VInfMS      float64   // Freestream speed [m/s] (default 1.0 if <= 0)
	Alpha       float64   // Freestream angle of attack [rad]
	Beta        float64   // Freestream sideslip angle [rad]
	CoreRadiusM float64   // Viscous core radius r_c [m] (default 0.025 * mean panel span)
	CoreModel   CoreModel // CoreVatistas (default) or CoreRankine
}

type vortexSegment struct {
	a, b  math3d.Vec3
	gamma float64
	rc    float64
}

type semiInfFilament struct {
	origin math3d.Vec3
	dir    math3d.Vec3
	gamma  float64
	rc     float64
}

// VelocityField evaluates regularized 3D Biot-Savart induced velocities and
// vorticity over bound wing filaments and trailing horseshoe or rolled-up wakes.
type VelocityField struct {
	cfg      FieldConfig
	vInfVec  math3d.Vec3
	eWake    math3d.Vec3
	rcDef    float64
	segments []vortexSegment
	trails   []semiInfFilament
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func isFiniteVec(v math3d.Vec3) bool {
	return isFinite(v.X) && isFinite(v.Y) && isFinite(v.Z)
}

// NewField constructs a regularized 3D Biot-Savart velocity field from a VLM
// mesh and solved panel circulations gamma. Note: if gamma comes from unit-V
// l2.Solve, pass FieldConfig.VInfMS to scale dimensional velocities [m/s].
func NewField(mesh *aero.VLMMesh, gamma []float64, cfg FieldConfig) (*VelocityField, error) {
	if mesh == nil || len(mesh.Panels) == 0 {
		return nil, errors.New("wake: empty VLM mesh")
	}
	if len(gamma) != len(mesh.Panels) {
		return nil, errors.New("wake: gamma length must match len(mesh.Panels)")
	}
	for _, v := range [4]float64{cfg.VInfMS, cfg.Alpha, cfg.Beta, cfg.CoreRadiusM} {
		if !isFinite(v) {
			return nil, errors.New("wake: non-finite FieldConfig parameter")
		}
	}
	for _, g := range gamma {
		if !isFinite(g) {
			return nil, errors.New("wake: non-finite circulation value in gamma")
		}
	}

	vInf := cfg.VInfMS
	if vInf <= 0 {
		vInf = 1.0
	}
	cfg.VInfMS = vInf

	cosA, sinA := math.Cos(cfg.Alpha), math.Sin(cfg.Alpha)
	cosB, sinB := math.Cos(cfg.Beta), math.Sin(cfg.Beta)
	eWake := math3d.Vec3{X: cosA * cosB, Y: -sinB, Z: sinA * cosB}.Normalized()
	vInfVec := eWake.Scale(vInf)

	var spanSum float64
	for _, p := range mesh.Panels {
		spanSum += math.Max(1e-3, p.Span)
	}
	meanSpan := spanSum / float64(len(mesh.Panels))
	rcDef := cfg.CoreRadiusM
	if rcDef <= 0 {
		rcDef = math.Max(1e-3, 0.03*meanSpan)
	}
	cfg.CoreRadiusM = rcDef

	segs := make([]vortexSegment, 0, 3*len(mesh.Panels))
	trails := make([]semiInfFilament, 0, 2*len(mesh.Panels))

	for i, p := range mesh.Panels {
		gDim := gamma[i] * vInf
		if math.Abs(gDim) < 1e-14 {
			continue
		}
		rc := math.Max(1e-4, rcDef)
		// Bound segment A -> B
		segs = append(segs, vortexSegment{a: p.BoundA, b: p.BoundB, gamma: gDim, rc: rc})

		// Chordwise side legs from 1/4-chord bound endpoints to panel TE corners (P3, P2),
		// then semi-infinite trailing wake filaments convecting downstream along eWake.
		if p.BoundA.Dist(p.P3) > 1e-9 {
			segs = append(segs, vortexSegment{a: p.P3, b: p.BoundA, gamma: gDim, rc: rc})
		}
		if p.BoundB.Dist(p.P2) > 1e-9 {
			segs = append(segs, vortexSegment{a: p.BoundB, b: p.P2, gamma: gDim, rc: rc})
		}
		trails = append(trails,
			semiInfFilament{origin: p.P2, dir: eWake, gamma: +gDim, rc: rc},
			semiInfFilament{origin: p.P3, dir: eWake, gamma: -gDim, rc: rc},
		)
	}

	return &VelocityField{
		cfg:      cfg,
		vInfVec:  vInfVec,
		eWake:    eWake,
		rcDef:    rcDef,
		segments: segs,
		trails:   trails,
	}, nil
}

// NewFieldFromSolve runs l2.Solve and builds the corresponding 3D VelocityField.
func NewFieldFromSolve(ctx context.Context, mesh *aero.VLMMesh, l2Cfg l2.Config, fieldCfg FieldConfig) (*VelocityField, *l2.Solution, error) {
	sol, err := l2.Solve(ctx, mesh, l2Cfg)
	if err != nil {
		return nil, nil, err
	}
	fieldCfg.Alpha = l2Cfg.Alpha
	fieldCfg.Beta = l2Cfg.Beta
	f, err := NewField(mesh, sol.Gamma, fieldCfg)
	if err != nil {
		return nil, nil, err
	}
	return f, sol, nil
}

// AttachRolledWake replaces straight trailing wake rays with the spatially
// marched rolled-up vortex wake segments + far-field semi-infinite continuations.
func (f *VelocityField) AttachRolledWake(ru *WakeRollUpResult) {
	if f == nil || ru == nil || len(ru.NodeX) < 2 || len(ru.TrailGamma) == 0 {
		return
	}
	// Keep bound + chordwise wing segments, replace free wake trails.
	nSteps := len(ru.NodeX)
	nVort := len(ru.TrailGamma)
	newSegs := make([]vortexSegment, len(f.segments), len(f.segments)+(nSteps-1)*nVort)
	copy(newSegs, f.segments)
	newTrails := make([]semiInfFilament, 0, nVort)

	vInf := f.cfg.VInfMS
	for m := 0; m < nVort; m++ {
		gDim := ru.TrailGamma[m] * vInf
		if math.Abs(gDim) < 1e-14 {
			continue
		}
		for k := 0; k < nSteps-1; k++ {
			p0 := math3d.Vec3{X: ru.NodeX[k], Y: ru.NodeY[k][m], Z: ru.NodeZ[k][m]}
			p1 := math3d.Vec3{X: ru.NodeX[k+1], Y: ru.NodeY[k+1][m], Z: ru.NodeZ[k+1][m]}
			newSegs = append(newSegs, vortexSegment{a: p0, b: p1, gamma: gDim, rc: f.rcDef})
		}
		last := nSteps - 1
		pEnd := math3d.Vec3{X: ru.NodeX[last], Y: ru.NodeY[last][m], Z: ru.NodeZ[last][m]}
		newTrails = append(newTrails, semiInfFilament{origin: pEnd, dir: f.eWake, gamma: gDim, rc: f.rcDef})
	}
	f.segments = newSegs
	f.trails = newTrails
}

// FreestreamVelocity returns the freestream velocity vector in CAD frame [m/s].
func (f *VelocityField) FreestreamVelocity() math3d.Vec3 {
	if f == nil {
		return math3d.Vec3{X: 1, Y: 0, Z: 0}
	}
	return f.vInfVec
}

// InducedVelocityAt evaluates regularized Biot-Savart induced velocity at p [m/s].
// Guaranteed strictly finite even directly on vortex endpoints or filament axes.
func (f *VelocityField) InducedVelocityAt(p math3d.Vec3) math3d.Vec3 {
	if f == nil || !isFiniteVec(p) {
		return math3d.Vec3{}
	}
	var vx, vy, vz float64
	model := f.cfg.CoreModel

	for i := range f.segments {
		s := &f.segments[i]
		dx, dy, dz := segmentVelocity(p, s.a, s.b, s.rc, model)
		vx += s.gamma * dx
		vy += s.gamma * dy
		vz += s.gamma * dz
	}
	for i := range f.trails {
		tr := &f.trails[i]
		dx, dy, dz := semiInfVelocity(p, tr.origin, tr.dir, tr.rc, model)
		vx += tr.gamma * dx
		vy += tr.gamma * dy
		vz += tr.gamma * dz
	}
	if !isFinite(vx) || !isFinite(vy) || !isFinite(vz) {
		return math3d.Vec3{}
	}
	return math3d.Vec3{X: vx, Y: vy, Z: vz}
}

// VelocityAt returns total velocity V_inf + V_induced at p [m/s].
func (f *VelocityField) VelocityAt(p math3d.Vec3) math3d.Vec3 {
	if f == nil || !isFiniteVec(p) {
		return math3d.Vec3{}
	}
	v := f.vInfVec.Add(f.InducedVelocityAt(p))
	if !isFiniteVec(v) {
		return f.vInfVec
	}
	return v
}

// VorticityMagAt estimates local vorticity magnitude |curl V| [1/s] using a
// regularized central-difference curl stencil scaled to the viscous core radius.
func (f *VelocityField) VorticityMagAt(p math3d.Vec3) float64 {
	if f == nil || !isFiniteVec(p) {
		return 0
	}
	h := math.Max(1e-3, 0.35*f.rcDef)
	inv2H := 1.0 / (2.0 * h)

	vxP := f.InducedVelocityAt(math3d.Vec3{X: p.X + h, Y: p.Y, Z: p.Z})
	vxM := f.InducedVelocityAt(math3d.Vec3{X: p.X - h, Y: p.Y, Z: p.Z})
	vyP := f.InducedVelocityAt(math3d.Vec3{X: p.X, Y: p.Y + h, Z: p.Z})
	vyM := f.InducedVelocityAt(math3d.Vec3{X: p.X, Y: p.Y - h, Z: p.Z})
	vzP := f.InducedVelocityAt(math3d.Vec3{X: p.X, Y: p.Y, Z: p.Z + h})
	vzM := f.InducedVelocityAt(math3d.Vec3{X: p.X, Y: p.Y, Z: p.Z - h})

	wx := (vyP.Z-vyM.Z)*inv2H - (vzP.Y-vzM.Y)*inv2H
	wy := (vzP.X-vzM.X)*inv2H - (vxP.Z-vxM.Z)*inv2H
	wz := (vxP.Y-vxM.Y)*inv2H - (vyP.X-vyM.X)*inv2H
	mag := math.Sqrt(wx*wx + wy*wy + wz*wz)
	if !isFinite(mag) {
		return 0
	}
	return mag
}

func segmentVelocity(p, a, b math3d.Vec3, rc float64, model CoreModel) (vx, vy, vz float64) {
	r0 := b.Sub(a)
	r02 := r0.NormSq()
	if r02 < 1e-20 {
		return 0, 0, 0
	}
	r1 := p.Sub(a)
	r2 := p.Sub(b)
	r1Len := r1.Norm()
	r2Len := r2.Norm()
	c := r1.Cross(r2)
	c2 := c.NormSq()
	rc2 := rc * rc

	// Perpendicular distance squared from infinite line A-B is h^2 = c^2 / r0^2.
	if model == CoreRankine {
		h2 := c2 / r02
		r1Safe := math.Max(1e-9, math.Hypot(r1Len, 0.1*rc))
		r2Safe := math.Max(1e-9, math.Hypot(r2Len, 0.1*rc))
		dot := r0.Dot(r1)/r1Safe - r0.Dot(r2)/r2Safe
		denom := math.Max(c2, rc2*r02)
		if denom < 1e-24 {
			return 0, 0, 0
		}
		_ = h2
		fac := dot * inv4Pi / denom
		return c.X * fac, c.Y * fac, c.Z * fac
	}

	// Vatistas (n=2) smooth algebraic core: denom = sqrt(c^4 + (rc^2 * r0^2)^2) or smooth quadratic core.
	r1Safe := math.Sqrt(r1Len*r1Len + 0.25*rc2)
	r2Safe := math.Sqrt(r2Len*r2Len + 0.25*rc2)
	dot := r0.Dot(r1)/r1Safe - r0.Dot(r2)/r2Safe
	rc2r02 := rc2 * r02
	denom := math.Sqrt(c2*c2 + rc2r02*rc2r02)
	if denom < 1e-24 {
		return 0, 0, 0
	}
	fac := dot * inv4Pi / denom
	return c.X * fac, c.Y * fac, c.Z * fac
}

func semiInfVelocity(p, origin, dir math3d.Vec3, rc float64, model CoreModel) (vx, vy, vz float64) {
	r := p.Sub(origin)
	rc2 := rc * rc
	rLen := math.Sqrt(r.NormSq() + 0.25*rc2)
	if rLen < 1e-12 {
		return 0, 0, 0
	}
	uCrossR := dir.Cross(r)
	d2 := uCrossR.NormSq()
	var denom float64
	if model == CoreRankine {
		denom = math.Max(d2, rc2)
	} else {
		denom = math.Sqrt(d2*d2 + rc2*rc2)
	}
	if denom < 1e-24 {
		return 0, 0, 0
	}
	fac := (1.0 + dir.Dot(r)/rLen) * inv4Pi / denom
	return uCrossR.X * fac, uCrossR.Y * fac, uCrossR.Z * fac
}
