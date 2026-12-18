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
	a, b     math3d.Vec3
	r0       math3d.Vec3
	r02      float64
	gamma    float64
	rc       float64
	rc2      float64
	qRc2     float64
	rc2r02sq float64
}

func makeVortexSegment(a, b math3d.Vec3, gamma, rc float64) vortexSegment {
	r0 := b.Sub(a)
	r02 := r0.NormSq()
	rc2 := rc * rc
	rc2r02 := rc2 * r02
	return vortexSegment{
		a:        a,
		b:        b,
		r0:       r0,
		r02:      r02,
		gamma:    gamma,
		rc:       rc,
		rc2:      rc2,
		qRc2:     0.25 * rc2,
		rc2r02sq: rc2r02 * rc2r02,
	}
}

type semiInfFilament struct {
	origin math3d.Vec3
	dir    math3d.Vec3
	gamma  float64
	rc     float64
	rc2    float64
	qRc2   float64
	rc4    float64
}

func makeSemiInfFilament(origin, dir math3d.Vec3, gamma, rc float64) semiInfFilament {
	rc2 := rc * rc
	return semiInfFilament{
		origin: origin,
		dir:    dir,
		gamma:  gamma,
		rc:     rc,
		rc2:    rc2,
		qRc2:   0.25 * rc2,
		rc4:    rc2 * rc2,
	}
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
		segs = append(segs, makeVortexSegment(p.BoundA, p.BoundB, gDim, rc))

		// Chordwise side legs from 1/4-chord bound endpoints to panel TE corners (P3, P2),
		// then semi-infinite trailing wake filaments convecting downstream along eWake.
		if p.BoundA.Dist(p.P3) > 1e-9 {
			segs = append(segs, makeVortexSegment(p.P3, p.BoundA, gDim, rc))
		}
		if p.BoundB.Dist(p.P2) > 1e-9 {
			segs = append(segs, makeVortexSegment(p.BoundB, p.P2, gDim, rc))
		}
		trails = append(trails,
			makeSemiInfFilament(p.P2, eWake, +gDim, rc),
			makeSemiInfFilament(p.P3, eWake, -gDim, rc),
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
			newSegs = append(newSegs, makeVortexSegment(p0, p1, gDim, f.rcDef))
		}
		last := nSteps - 1
		pEnd := math3d.Vec3{X: ru.NodeX[last], Y: ru.NodeY[last][m], Z: ru.NodeZ[last][m]}
		newTrails = append(newTrails, makeSemiInfFilament(pEnd, f.eWake, gDim, f.rcDef))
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

	if model == CoreRankine {
		for i := range f.segments {
			s := &f.segments[i]
			dx, dy, dz := segmentVelocityPrecomp(p, s, CoreRankine)
			vx += s.gamma * dx
			vy += s.gamma * dy
			vz += s.gamma * dz
		}
		for i := range f.trails {
			tr := &f.trails[i]
			dx, dy, dz := semiInfVelocityPrecomp(p, tr, CoreRankine)
			vx += tr.gamma * dx
			vy += tr.gamma * dy
			vz += tr.gamma * dz
		}
	} else {
		px, py, pz := p.X, p.Y, p.Z
		for i := range f.segments {
			s := &f.segments[i]
			if s.r02 < 1e-20 {
				continue
			}
			r1x, r1y, r1z := px-s.a.X, py-s.a.Y, pz-s.a.Z
			r2x, r2y, r2z := px-s.b.X, py-s.b.Y, pz-s.b.Z
			cx := r1y*r2z - r1z*r2y
			cy := r1z*r2x - r1x*r2z
			cz := r1x*r2y - r1y*r2x
			c2 := cx*cx + cy*cy + cz*cz
			denom := math.Sqrt(c2*c2 + s.rc2r02sq)
			if denom < 1e-24 {
				continue
			}
			r1Safe := math.Sqrt(r1x*r1x + r1y*r1y + r1z*r1z + s.qRc2)
			r2Safe := math.Sqrt(r2x*r2x + r2y*r2y + r2z*r2z + s.qRc2)
			dot := (s.r0.X*r1x+s.r0.Y*r1y+s.r0.Z*r1z)/r1Safe - (s.r0.X*r2x+s.r0.Y*r2y+s.r0.Z*r2z)/r2Safe
			fac := s.gamma * dot * inv4Pi / denom
			vx += cx * fac
			vy += cy * fac
			vz += cz * fac
		}
		for i := range f.trails {
			tr := &f.trails[i]
			rx, ry, rz := px-tr.origin.X, py-tr.origin.Y, pz-tr.origin.Z
			rLen := math.Sqrt(rx*rx + ry*ry + rz*rz + tr.qRc2)
			if rLen < 1e-12 {
				continue
			}
			ux := tr.dir.Y*rz - tr.dir.Z*ry
			uy := tr.dir.Z*rx - tr.dir.X*rz
			uz := tr.dir.X*ry - tr.dir.Y*rx
			d2 := ux*ux + uy*uy + uz*uz
			denom := math.Sqrt(d2*d2 + tr.rc4)
			if denom < 1e-24 {
				continue
			}
			fac := tr.gamma * (1.0 + (tr.dir.X*rx+tr.dir.Y*ry+tr.dir.Z*rz)/rLen) * inv4Pi / denom
			vx += ux * fac
			vy += uy * fac
			vz += uz * fac
		}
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

func segmentVelocityPrecomp(p math3d.Vec3, s *vortexSegment, model CoreModel) (vx, vy, vz float64) {
	if s.r02 < 1e-20 {
		return 0, 0, 0
	}
	r1 := p.Sub(s.a)
	r2 := p.Sub(s.b)
	c := r1.Cross(r2)
	c2 := c.NormSq()

	if model == CoreRankine {
		r1Safe := math.Max(1e-9, math.Hypot(r1.Norm(), 0.1*s.rc))
		r2Safe := math.Max(1e-9, math.Hypot(r2.Norm(), 0.1*s.rc))
		dot := s.r0.Dot(r1)/r1Safe - s.r0.Dot(r2)/r2Safe
		denom := math.Max(c2, s.rc2*s.r02)
		if denom < 1e-24 {
			return 0, 0, 0
		}
		fac := dot * inv4Pi / denom
		return c.X * fac, c.Y * fac, c.Z * fac
	}

	r1Safe := math.Sqrt(r1.NormSq() + s.qRc2)
	r2Safe := math.Sqrt(r2.NormSq() + s.qRc2)
	dot := s.r0.Dot(r1)/r1Safe - s.r0.Dot(r2)/r2Safe
	denom := math.Sqrt(c2*c2 + s.rc2r02sq)
	if denom < 1e-24 {
		return 0, 0, 0
	}
	fac := dot * inv4Pi / denom
	return c.X * fac, c.Y * fac, c.Z * fac
}

func semiInfVelocityPrecomp(p math3d.Vec3, tr *semiInfFilament, model CoreModel) (vx, vy, vz float64) {
	r := p.Sub(tr.origin)
	rLen := math.Sqrt(r.NormSq() + tr.qRc2)
	if rLen < 1e-12 {
		return 0, 0, 0
	}
	uCrossR := tr.dir.Cross(r)
	d2 := uCrossR.NormSq()
	var denom float64
	if model == CoreRankine {
		denom = math.Max(d2, tr.rc2)
	} else {
		denom = math.Sqrt(d2*d2 + tr.rc4)
	}
	if denom < 1e-24 {
		return 0, 0, 0
	}
	fac := (1.0 + tr.dir.Dot(r)/rLen) * inv4Pi / denom
	return uCrossR.X * fac, uCrossR.Y * fac, uCrossR.Z * fac
}
