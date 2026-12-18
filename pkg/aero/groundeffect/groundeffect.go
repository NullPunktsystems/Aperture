// Package groundeffect implements Aperture's Mirror-VLM ground-effect aerodynamic
// solver (#178) using the method of images across the ground plane z = 0.
//
// The aircraft VLM lattice is pitched by angle of attack alpha about its moment
// reference center at reference height h_AGL > 0 above the ground plane z = 0.
// Every real surface-conforming horseshoe filament (+Gamma_j) is paired with a
// reflected image filament at (x, y, -z) carrying opposite circulation (-Gamma_j)
// inside the aerodynamic influence matrix [A_real + A_image] * Gamma = RHS,
// enforcing exact zero normal flow (w_ground = 0) on z = 0 while capturing lift
// slope augmentation, induced-drag reduction, and tailplane/aft-chord nose-down
// pitching-moment shifts during takeoff rotation and landing flare.
package groundeffect

import (
	"context"
	"errors"
	"fmt"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/aero/linalg"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

var (
	ErrEmptyMesh          = errors.New("groundeffect: empty VLM mesh")
	ErrNonFiniteInput     = errors.New("groundeffect: non-finite input parameter")
	ErrInvalidRefGeometry = errors.New("groundeffect: invalid reference geometry")
	ErrInvalidHeightAGL   = errors.New("groundeffect: height AGL must be strictly positive")
	ErrInvalidMach        = errors.New("groundeffect: Mach must be in [0, 0.85]")
	ErrGroundIntersection = errors.New("groundeffect: pitched airframe intersects or touches ground plane z = 0")
)

const (
	inv4Pi               = 1.0 / (4.0 * math.Pi)
	inv2Pi               = 1.0 / (2.0 * math.Pi)
	minGroundClearanceM  = 1e-4
	defaultCoreRadiusFrc = 1e-3
)

// Config configures a single Mirror-VLM ground-effect solve.
type Config struct {
	HeightAGL      float64 // Reference height of PivotCAD (or mesh.Ref.MRCCAD) above ground z = 0 [m]
	Alpha          float64 // Pitch / angle of attack relative to ground-parallel freestream [rad]
	Beta           float64 // Sideslip angle [rad]
	Mach           float64 // Subsonic Mach number in [0, 0.85]
	CoreRadiusFrac float64 // Vatistas vortex core radius fraction of panel span (default 1e-3)
	Controls       [model.NumControlSlots]float64
	HasCustomPivot bool        // When true, pitch/height reference uses PivotCAD instead of mesh.Ref.MRCCAD
	PivotCAD       math3d.Vec3 // Custom pitch pivot in CAD frame [m]
	DisableImage   bool        // When true, omits ground image vortices (free-air OGE baseline)
	ComputeDerivs  bool        // Compute dCL/dAlpha and dCm/dAlpha via central finite differences
}

// Result holds the Mirror-VLM aerodynamic coefficients, circulation distribution,
// and ground boundary diagnostics at a single (HeightAGL, Alpha) state.
type Result struct {
	HeightAGL               float64
	HeightOverSpan          float64
	CL                      float64
	CDi                     float64
	CDiNearField            float64
	CY                      float64
	Cl                      float64
	Cm                      float64
	Cn                      float64
	EffectiveSpanEfficiency float64
	CLAlpha                 float64
	CmAlpha                 float64
	MinGroundClearanceM     float64
	MaxGroundNormalVel      float64
	Gamma                   []float64
	PanelDCp                []float64
	SpanLoad                aero.SpanLoad
}

// Comparison pairs an in-ground-effect (IGE) solve with its out-of-ground-effect
// (OGE) baseline at identical attitude, Mach, and control deflections.
type Comparison struct {
	HeightAGL      float64
	HeightOverSpan float64
	IGE            *Result
	OGE            *Result
	CLRatio        float64 // CL_IGE / CL_OGE
	CDiRatio       float64 // CDi_IGE / CDi_OGE (ground-effect induced-drag factor)
	DeltaCL        float64 // CL_IGE - CL_OGE
	DeltaCDi       float64 // CDi_IGE - CDi_OGE (< 0 in ground effect)
	DeltaCm        float64 // Cm_IGE - Cm_OGE (pitching-moment shift in ground effect)
	DeltaCLAlpha   float64 // CLAlpha_IGE - CLAlpha_OGE
}

type groundPanel struct {
	surfID         int
	spanIdx        int
	ax, ay, az     float64 // Quarter-chord BoundA in Gothert-scaled Ground Frame
	bx, by, bz     float64 // Quarter-chord BoundB in Gothert-scaled Ground Frame
	txa, tya, tza  float64 // Strip trailing-edge A in Gothert-scaled Ground Frame
	txb, tyb, tzb  float64 // Strip trailing-edge B in Gothert-scaled Ground Frame
	cx, cy, cz     float64 // Collocation point in Gothert-scaled Ground Frame
	nx, ny, nz     float64 // Outward unit normal in Ground Frame
	rc2            float64
	span           float64
	chord          float64
	area           float64
	boundAG        math3d.Vec3 // Unscaled Ground-Frame BoundA
	boundBG        math3d.Vec3 // Unscaled Ground-Frame BoundB
	teAG           math3d.Vec3 // Unscaled Ground-Frame strip TE_A
	teBG           math3d.Vec3 // Unscaled Ground-Frame strip TE_B
}

type stripKey struct {
	surf int
	span int
}

type stripTE struct {
	maxOrder float64
	teA      math3d.Vec3
	teB      math3d.Vec3
}

func validateInputs(mesh *aero.VLMMesh, cfg Config) error {
	if mesh == nil || len(mesh.Panels) == 0 {
		return ErrEmptyMesh
	}
	if !isFinite(mesh.Ref.SRef) || !isFinite(mesh.Ref.BRef) || !isFinite(mesh.Ref.CRef) ||
		mesh.Ref.SRef <= 0 || mesh.Ref.BRef <= 0 || mesh.Ref.CRef <= 0 || !mesh.Ref.MRCCAD.IsFinite() {
		return fmt.Errorf("%w: SRef=%.4f BRef=%.4f CRef=%.4f", ErrInvalidRefGeometry, mesh.Ref.SRef, mesh.Ref.BRef, mesh.Ref.CRef)
	}
	for _, v := range [5]float64{cfg.HeightAGL, cfg.Alpha, cfg.Beta, cfg.Mach, cfg.CoreRadiusFrac} {
		if !isFinite(v) {
			return ErrNonFiniteInput
		}
	}
	if math.Abs(cfg.Alpha) > 0.5*math.Pi || math.Abs(cfg.Beta) >= 0.5*math.Pi {
		return fmt.Errorf("%w: alpha=%.4f rad, beta=%.4f rad outside valid aerodynamic range", ErrNonFiniteInput, cfg.Alpha, cfg.Beta)
	}
	for _, c := range cfg.Controls {
		if !isFinite(c) {
			return ErrNonFiniteInput
		}
	}
	if cfg.HasCustomPivot && !cfg.PivotCAD.IsFinite() {
		return ErrNonFiniteInput
	}
	if !cfg.DisableImage && cfg.HeightAGL <= 0 {
		return fmt.Errorf("%w: got %.6f m", ErrInvalidHeightAGL, cfg.HeightAGL)
	}
	if cfg.Mach < 0 || cfg.Mach > 0.85 {
		return fmt.Errorf("%w: got %.4f", ErrInvalidMach, cfg.Mach)
	}
	for i, p := range mesh.Panels {
		if !p.BoundA.IsFinite() || !p.BoundB.IsFinite() || !p.Collocation.IsFinite() || !p.Normal.IsFinite() ||
			!isFinite(p.Area) || !isFinite(p.Chord) || !isFinite(p.Span) {
			return fmt.Errorf("%w: panel %d contains non-finite geometry", ErrNonFiniteInput, i)
		}
	}
	return nil
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func rotateRodrigues(v, axis math3d.Vec3, angle float64) math3d.Vec3 {
	k := axis.Normalized()
	if k.NormSq() == 0 {
		return v
	}
	c, s := math.Cos(angle), math.Sin(angle)
	return v.Scale(c).Add(k.Cross(v).Scale(s)).Add(k.Scale(k.Dot(v) * (1.0 - c)))
}

// panelTECorners extracts the trailing-edge endpoints aligned with BoundA and BoundB
// in CAD frame, handling both populated P0..P3 quads and minimal synthetic VLMPanels.
func panelTECorners(p aero.VLMPanel) (teA, teB math3d.Vec3) {
	hasCorners := p.P0.NormSq() > 0 || p.P1.NormSq() > 0 || p.P2.NormSq() > 0 || p.P3.NormSq() > 0
	if !hasCorners {
		dx := 0.75 * math.Max(1e-3, p.Chord)
		return p.BoundA.Add(math3d.Vec3{X: dx}), p.BoundB.Add(math3d.Vec3{X: dx})
	}
	// Check whether BoundA lies on edge P0->P3 or P1->P2.
	mid03 := p.P0.Lerp(p.P3, 0.25)
	mid12 := p.P1.Lerp(p.P2, 0.25)
	if p.BoundA.Sub(mid03).NormSq() <= p.BoundA.Sub(mid12).NormSq() {
		return p.P3, p.P2
	}
	return p.P2, p.P3
}

// transformPanels pitches the CAD VLM lattice by alpha around pivotCAD at heightAGL
// above the ground plane z = 0 and applies Gothert subsonic compressibility scaling.
func transformPanels(mesh *aero.VLMMesh, cfg Config, alpha float64) ([]groundPanel, math3d.Vec3, float64, error) {
	pivot := mesh.Ref.MRCCAD
	if cfg.HasCustomPivot {
		pivot = cfg.PivotCAD
	}
	hAGL := cfg.HeightAGL
	if cfg.DisableImage && hAGL <= 0 {
		hAGL = 10.0 * mesh.Ref.BRef
	}
	cosA, sinA := math.Cos(alpha), math.Sin(alpha)
	toGroundPt := func(p math3d.Vec3) math3d.Vec3 {
		rel := p.Sub(pivot)
		return math3d.Vec3{
			X: pivot.X + rel.X*cosA + rel.Z*sinA,
			Y: pivot.Y + rel.Y,
			Z: hAGL - rel.X*sinA + rel.Z*cosA,
		}
	}
	toGroundVec := func(v math3d.Vec3) math3d.Vec3 {
		return math3d.Vec3{
			X: v.X*cosA + v.Z*sinA,
			Y: v.Y,
			Z: -v.X*sinA + v.Z*cosA,
		}
	}

	// Locate trailing-edge segment per spanwise strip in CAD frame.
	strips := make(map[stripKey]stripTE, len(mesh.Panels))
	for _, p := range mesh.Panels {
		k := stripKey{surf: p.SurfaceID, span: p.SpanIdx}
		teA, teB := panelTECorners(p)
		order := float64(p.ChordIdx)*1e3 + 0.5*(teA.X+teB.X)
		if p.IsTrailingEdge {
			order += 1e6
		}
		if cur, ok := strips[k]; !ok || order > cur.maxOrder {
			strips[k] = stripTE{maxOrder: order, teA: teA, teB: teB}
		}
	}

	betaPrandtl := math.Sqrt(1.0 - cfg.Mach*cfg.Mach)
	invBeta := 1.0 / betaPrandtl
	coreFrac := cfg.CoreRadiusFrac
	if coreFrac <= 0 {
		coreFrac = defaultCoreRadiusFrc
	}

	minZ := math.Inf(1)
	updateMinZ := func(z float64) {
		if z < minZ {
			minZ = z
		}
	}

	out := make([]groundPanel, len(mesh.Panels))
	for i, p := range mesh.Panels {
		bAG := toGroundPt(p.BoundA)
		bBG := toGroundPt(p.BoundB)
		colG := toGroundPt(p.Collocation)
		st := strips[stripKey{surf: p.SurfaceID, span: p.SpanIdx}]
		teAG := toGroundPt(st.teA)
		teBG := toGroundPt(st.teB)

		updateMinZ(bAG.Z)
		updateMinZ(bBG.Z)
		updateMinZ(colG.Z)
		updateMinZ(teAG.Z)
		updateMinZ(teBG.Z)
		if p.P0.NormSq() > 0 || p.P1.NormSq() > 0 || p.P2.NormSq() > 0 || p.P3.NormSq() > 0 {
			updateMinZ(toGroundPt(p.P0).Z)
			updateMinZ(toGroundPt(p.P1).Z)
			updateMinZ(toGroundPt(p.P2).Z)
			updateMinZ(toGroundPt(p.P3).Z)
		}

		nCAD := p.Normal
		if p.ControlSlot >= 0 && p.ControlSlot < model.NumControlSlots {
			delta := cfg.Controls[p.ControlSlot] * p.ControlGain
			if delta != 0 {
				nCAD = rotateRodrigues(nCAD, p.HingeAxis, delta)
			}
		}
		nG := toGroundVec(nCAD).Normalized()

		span := math.Max(1e-3, p.Span)
		rc := coreFrac * span
		out[i] = groundPanel{
			surfID:  p.SurfaceID,
			spanIdx: p.SpanIdx,
			ax:      bAG.X * invBeta, ay: bAG.Y, az: bAG.Z,
			bx:      bBG.X * invBeta, by: bBG.Y, bz: bBG.Z,
			txa:     teAG.X * invBeta, tya: teAG.Y, tza: teAG.Z,
			txb:     teBG.X * invBeta, tyb: teBG.Y, tzb: teBG.Z,
			cx:      colG.X * invBeta, cy: colG.Y, cz: colG.Z,
			nx:      nG.X, ny: nG.Y, nz: nG.Z,
			rc2:     rc * rc,
			span:    span,
			chord:   p.Chord,
			area:    p.Area,
			boundAG: bAG,
			boundBG: bBG,
			teAG:    teAG,
			teBG:    teBG,
		}
	}

	if !cfg.DisableImage && minZ <= minGroundClearanceM {
		return nil, math3d.Vec3{}, minZ, fmt.Errorf(
			"%w: min z_ground=%.5f m at h_AGL=%.3f m, alpha=%.2f deg",
			ErrGroundIntersection, minZ, cfg.HeightAGL, alpha*180.0/math.Pi,
		)
	}
	mrcG := toGroundPt(mesh.Ref.MRCCAD)
	return out, mrcG, minZ, nil
}

// biotSavartSegment computes unit-circulation velocity induced at P by finite segment A->B
// with Vatistas core regularization rc2.
func biotSavartSegment(px, py, pz, ax, ay, az, bx, by, bz, rc2 float64) (vx, vy, vz float64) {
	r0x, r0y, r0z := bx-ax, by-ay, bz-az
	r02 := r0x*r0x + r0y*r0y + r0z*r0z
	if r02 < 1e-24 {
		return 0, 0, 0
	}
	r1x, r1y, r1z := px-ax, py-ay, pz-az
	r2x, r2y, r2z := px-bx, py-by, pz-bz

	cx := r1y*r2z - r1z*r2y
	cy := r1z*r2x - r1x*r2z
	cz := r1x*r2y - r1y*r2x
	denom := cx*cx + cy*cy + cz*cz + rc2*r02
	if denom < 1e-24 {
		return 0, 0, 0
	}
	r1 := math.Sqrt(r1x*r1x + r1y*r1y + r1z*r1z)
	r2 := math.Sqrt(r2x*r2x + r2y*r2y + r2z*r2z)
	if r1 < 1e-12 || r2 < 1e-12 {
		return 0, 0, 0
	}
	dot1 := (r0x*r1x + r0y*r1y + r0z*r1z) / r1
	dot2 := (r0x*r2x + r0y*r2y + r0z*r2z) / r2
	fac := (dot1 - dot2) * inv4Pi / denom
	return cx * fac, cy * fac, cz * fac
}

// biotSavartSemiInfX computes unit-circulation velocity induced at P by a semi-infinite
// trailing wake filament starting at (ax, ay, az) and extending downstream along +X_ground.
func biotSavartSemiInfX(px, py, pz, ax, ay, az, rc2 float64) (vx, vy, vz float64) {
	rx, ry, rz := px-ax, py-ay, pz-az
	r := math.Sqrt(rx*rx + ry*ry + rz*rz)
	if r < 1e-12 {
		return 0, 0, 0
	}
	d2 := ry*ry + rz*rz + rc2
	fac := (1.0 + rx/r) * inv4Pi / d2
	return 0, -rz * fac, ry * fac
}

func biotSavartSegmentPreDist(
	r1x, r1y, r1z, r1 float64,
	r2x, r2y, r2z, r2 float64,
	r0x, r0y, r0z, r02, rc2 float64,
) (vx, vy, vz float64) {
	if r02 < 1e-24 || r1 < 1e-12 || r2 < 1e-12 {
		return 0, 0, 0
	}
	cx := r1y*r2z - r1z*r2y
	cy := r1z*r2x - r1x*r2z
	cz := r1x*r2y - r1y*r2x
	denom := cx*cx + cy*cy + cz*cz + rc2*r02
	if denom < 1e-24 {
		return 0, 0, 0
	}
	dot1 := (r0x*r1x + r0y*r1y + r0z*r1z) / r1
	dot2 := (r0x*r2x + r0y*r2y + r0z*r2z) / r2
	fac := (dot1 - dot2) * inv4Pi / denom
	return cx * fac, cy * fac, cz * fac
}

// surfaceHorseshoeVel evaluates the unit-circulation induced velocity at P from a
// surface-conforming 5-segment horseshoe (+inf -> TE_A -> BoundA -> BoundB -> TE_B -> +inf).
// Setting zSign = -1 reflects all vortex coordinates across the ground plane z = 0 (x, y, -z).
// Shares the 4 vertex distances across all 5 segments (4 sqrts instead of 8).
func surfaceHorseshoeVel(px, py, pz float64, gp *groundPanel, zSign, rc2 float64) (vx, vy, vz float64) {
	az := zSign * gp.az
	bz := zSign * gp.bz
	tza := zSign * gp.tza
	tzb := zSign * gp.tzb

	rAx, rAy, rAz := px-gp.ax, py-gp.ay, pz-az
	rBx, rBy, rBz := px-gp.bx, py-gp.by, pz-bz
	rTAx, rTAy, rTAz := px-gp.txa, py-gp.tya, pz-tza
	rTBx, rTBy, rTBz := px-gp.txb, py-gp.tyb, pz-tzb

	dA := math.Sqrt(rAx*rAx + rAy*rAy + rAz*rAz)
	dB := math.Sqrt(rBx*rBx + rBy*rBy + rBz*rBz)
	dTA := math.Sqrt(rTAx*rTAx + rTAy*rTAy + rTAz*rTAz)
	dTB := math.Sqrt(rTBx*rTBx + rTBy*rTBy + rTBz*rTBz)

	// 1. Quarter-chord bound segment BoundA -> BoundB
	abx, aby, abz := gp.bx-gp.ax, gp.by-gp.ay, bz-az
	vx, vy, vz = biotSavartSegmentPreDist(rAx, rAy, rAz, dA, rBx, rBy, rBz, dB, abx, aby, abz, abx*abx+aby*aby+abz*abz, rc2)

	// 2. Chordwise side segments TE_A -> BoundA and BoundB -> TE_B
	s1x0, s1y0, s1z0 := gp.ax-gp.txa, gp.ay-gp.tya, az-tza
	s1x, s1y, s1z := biotSavartSegmentPreDist(rTAx, rTAy, rTAz, dTA, rAx, rAy, rAz, dA, s1x0, s1y0, s1z0, s1x0*s1x0+s1y0*s1y0+s1z0*s1z0, rc2)
	s2x0, s2y0, s2z0 := gp.txb-gp.bx, gp.tyb-gp.by, tzb-bz
	s2x, s2y, s2z := biotSavartSegmentPreDist(rBx, rBy, rBz, dB, rTBx, rTBy, rTBz, dTB, s2x0, s2y0, s2z0, s2x0*s2x0+s2y0*s2y0+s2z0*s2z0, rc2)
	vx += s1x + s2x
	vy += s1y + s2y
	vz += s1z + s2z

	// 3. Ground-parallel semi-infinite wake legs (+inf -> TE_A and TE_B -> +inf)
	if dTA >= 1e-12 {
		facA := (1.0 + rTAx/dTA) * inv4Pi / (rTAy*rTAy + rTAz*rTAz + rc2)
		vy += rTAz * facA
		vz -= rTAy * facA
	}
	if dTB >= 1e-12 {
		facB := (1.0 + rTBx/dTB) * inv4Pi / (rTBy*rTBy + rTBz*rTBz + rc2)
		vy -= rTBz * facB
		vz += rTBy * facB
	}
	return vx, vy, vz
}

type solveScratch struct {
	aic   []float64
	rhs   []float64
	gamma []float64
}

// Solve executes the Mirror-VLM ground-effect solver on mesh for cfg.
func Solve(ctx context.Context, mesh *aero.VLMMesh, cfg Config, opts ...aero.SolveOption) (*Result, error) {
	if err := validateInputs(mesh, cfg); err != nil {
		return nil, err
	}
	o := aero.ApplyOptions(opts)
	var scratch solveScratch
	res, err := solveAtAlpha(ctx, mesh, cfg, cfg.Alpha, o.MaxWorkers, true, &scratch)
	if err != nil {
		return nil, err
	}
	if cfg.ComputeDerivs {
		const dAlpha = 1e-3
		// Clamp step if very close to ground so alpha+dAlpha stays clear when possible.
		resP, errP := solveAtAlpha(ctx, mesh, cfg, cfg.Alpha+dAlpha, o.MaxWorkers, false, &scratch)
		resM, errM := solveAtAlpha(ctx, mesh, cfg, cfg.Alpha-dAlpha, o.MaxWorkers, false, &scratch)
		switch {
		case errP == nil && errM == nil:
			res.CLAlpha = (resP.CL - resM.CL) / (2.0 * dAlpha)
			res.CmAlpha = (resP.Cm - resM.Cm) / (2.0 * dAlpha)
		case errM == nil:
			res.CLAlpha = (res.CL - resM.CL) / dAlpha
			res.CmAlpha = (res.Cm - resM.Cm) / dAlpha
		case errP == nil:
			res.CLAlpha = (resP.CL - res.CL) / dAlpha
			res.CmAlpha = (resP.Cm - res.Cm) / dAlpha
		}
	}
	return res, nil
}

func solveAtAlpha(ctx context.Context, mesh *aero.VLMMesh, cfg Config, alpha float64, maxWorkers int, fullDiag bool, scratch *solveScratch) (*Result, error) {
	panels, mrcG, minZ, err := transformPanels(mesh, cfg, alpha)
	if err != nil {
		return nil, err
	}
	n := len(panels)
	hasImage := !cfg.DisableImage

	// Assemble [A_real + A_image] where image filaments at (x, y, -z) carry opposite sign (-Gamma_j).
	var aic []float64
	if scratch != nil && cap(scratch.aic) >= n*n {
		aic = scratch.aic[:n*n]
	} else {
		aic = make([]float64, n*n)
		if scratch != nil {
			scratch.aic = aic
		}
	}
	linalg.ParallelFor(ctx, 0, n, maxWorkers, func(iStart, iEnd int) {
		for i := iStart; i < iEnd; i++ {
			pi := &panels[i]
			row := aic[i*n : (i+1)*n]
			for j := 0; j < n; j++ {
				pj := &panels[j]
				rc2 := pj.rc2
				if pj.surfID != pi.surfID {
					rcCross := 0.25 * pj.span
					if rcCross*rcCross > rc2 {
						rc2 = rcCross * rcCross
					}
				}
				vx, vy, vz := surfaceHorseshoeVel(pi.cx, pi.cy, pi.cz, pj, 1.0, rc2)
				if hasImage {
					ivx, ivy, ivz := surfaceHorseshoeVel(pi.cx, pi.cy, pi.cz, pj, -1.0, rc2)
					vx -= ivx
					vy -= ivy
					vz -= ivz
				}
				row[j] = vx*pi.nx + vy*pi.ny + vz*pi.nz
			}
		}
	})
	if ctx != nil && ctx.Err() != nil {
		return nil, ctx.Err()
	}

	lu, err := linalg.FactorLUInPlace(n, aic)
	if err != nil {
		return nil, fmt.Errorf("groundeffect: AIC LU factorization failed: %w", err)
	}

	// Ground-parallel freestream in Ground Frame (+X_g aft, +Y_g right, +Z_g up): w_inf = 0 on z = 0.
	cosB, sinB := math.Cos(cfg.Beta), math.Sin(cfg.Beta)
	vInfG := math3d.Vec3{X: cosB, Y: -sinB, Z: 0}

	var rhs []float64
	if scratch != nil && cap(scratch.rhs) >= n {
		rhs = scratch.rhs[:n]
	} else {
		rhs = make([]float64, n)
		if scratch != nil {
			scratch.rhs = rhs
		}
	}
	for i := range panels {
		pi := &panels[i]
		rhs[i] = -(vInfG.X*pi.nx + vInfG.Y*pi.ny + vInfG.Z*pi.nz)
	}

	var gamma []float64
	if !fullDiag && scratch != nil && cap(scratch.gamma) >= n {
		gamma = scratch.gamma[:n]
	} else if !fullDiag && scratch != nil {
		gamma = make([]float64, n)
		scratch.gamma = gamma
	} else {
		gamma = make([]float64, n)
	}
	lu.SolveInto(rhs, gamma)

	var dcp []float64
	if fullDiag {
		dcp = make([]float64, n)
	}
	cl, cdiT, cdiNF, cy, cRoll, cPitch, cYaw, eEff := integrateGroundForces(
		mesh, panels, gamma, alpha, cfg.Beta, mrcG, hasImage, dcp,
	)

	var maxWGround float64
	if fullDiag && hasImage {
		maxWGround = sampleGroundNormalVelocity(panels, gamma)
	}

	res := &Result{
		HeightAGL:               cfg.HeightAGL,
		HeightOverSpan:          cfg.HeightAGL / mesh.Ref.BRef,
		CL:                      cl,
		CDi:                     cdiT,
		CDiNearField:            cdiNF,
		CY:                      cy,
		Cl:                      cRoll,
		Cm:                      cPitch,
		Cn:                      cYaw,
		EffectiveSpanEfficiency: eEff,
		MinGroundClearanceM:     minZ,
		MaxGroundNormalVel:      maxWGround,
		Gamma:                   gamma,
		PanelDCp:                dcp,
	}
	if fullDiag {
		res.SpanLoad = extractSpanLoad(mesh, gamma)
	}
	return res, nil
}

func integrateGroundForces(
	mesh *aero.VLMMesh,
	panels []groundPanel,
	gamma []float64,
	alpha, betaAng float64,
	mrcG math3d.Vec3,
	hasImage bool,
	dcp []float64,
) (cl, cdiTrefftz, cdiNF, cy, cRoll, cPitch, cYaw, eEff float64) {
	sRef := mesh.Ref.SRef
	bRef := mesh.Ref.BRef
	cRef := mesh.Ref.CRef

	cosB, sinB := math.Cos(betaAng), math.Sin(betaAng)
	vInfG := math3d.Vec3{X: cosB, Y: -sinB, Z: 0}

	var fTotG, mTotG math3d.Vec3
	var fNearDrag float64
	eDrag := vInfG
	eSide := math3d.Vec3{X: sinB, Y: cosB, Z: 0}
	eLift := math3d.Vec3{X: 0, Y: 0, Z: 1}

	for i := range panels {
		pi := &panels[i]
		midG := pi.boundAG.Lerp(pi.boundBG, 0.5)
		lVecG := pi.boundBG.Sub(pi.boundAG)
		rRelG := midG.Sub(mrcG)
		gi := gamma[i]

		fi := vInfG.Cross(lVecG).Scale(gi)
		fTotG = fTotG.Add(fi)
		mTotG = mTotG.Add(rRelG.Cross(fi))

		if dcp != nil {
			if pi.area > 1e-12 {
				val := 2.0 * fi.Norm() / pi.area
				if gi < 0 {
					val = -val
				}
				dcp[i] = val
			}
		}

		// Near-field induced drag from trailing + image velocity at bound midpoint.
		var vIndX, vIndY, vIndZ float64
		for j := range panels {
			gj := gamma[j]
			if gj == 0 {
				continue
			}
			pj := &panels[j]
			rc2 := pj.rc2
			if pj.surfID != pi.surfID {
				rcCross := 0.25 * pj.span
				if rcCross*rcCross > rc2 {
					rc2 = rcCross * rcCross
				}
			}
			if i != j {
				vx, vy, vz := surfaceHorseshoeVel(pi.ax*0.5+pi.bx*0.5, pi.ay*0.5+pi.by*0.5, pi.az*0.5+pi.bz*0.5, pj, 1.0, rc2)
				vIndX += gj * vx
				vIndY += gj * vy
				vIndZ += gj * vz
			} else {
				// Self trailing legs without singular self quarter-chord bound segment.
				_, wAy, wAz := biotSavartSemiInfX(pi.ax*0.5+pi.bx*0.5, pi.ay*0.5+pi.by*0.5, pi.az*0.5+pi.bz*0.5, pj.txa, pj.tya, pj.tza, rc2)
				_, wBy, wBz := biotSavartSemiInfX(pi.ax*0.5+pi.bx*0.5, pi.ay*0.5+pi.by*0.5, pi.az*0.5+pi.bz*0.5, pj.txb, pj.tyb, pj.tzb, rc2)
				vIndY += gj * (wBy - wAy)
				vIndZ += gj * (wBz - wAz)
			}
			if hasImage {
				ivx, ivy, ivz := surfaceHorseshoeVel(pi.ax*0.5+pi.bx*0.5, pi.ay*0.5+pi.by*0.5, pi.az*0.5+pi.bz*0.5, pj, -1.0, rc2)
				vIndX -= gj * ivx
				vIndY -= gj * ivy
				vIndZ -= gj * ivz
			}
		}
		fInd := math3d.Vec3{X: vIndX, Y: vIndY, Z: vIndZ}.Cross(lVecG).Scale(gi)
		fNearDrag += fInd.Dot(eDrag)
	}

	qS := 0.5 * sRef
	invQS := 1.0 / qS
	cl = fTotG.Dot(eLift) * invQS
	cy = fTotG.Dot(eSide) * invQS
	cdiNF = fNearDrag * invQS

	// Rotate moments back from Ground Frame to CAD Frame (R_y(-alpha)), then to Body FRD.
	cosA, sinA := math.Cos(alpha), math.Sin(alpha)
	mCAD := math3d.Vec3{
		X: mTotG.X*cosA - mTotG.Z*sinA,
		Y: mTotG.Y,
		Z: mTotG.X*sinA + mTotG.Z*cosA,
	}
	cRoll = -mCAD.X * invQS / bRef
	cPitch = mCAD.Y * invQS / cRef
	cYaw = -mCAD.Z * invQS / bRef

	// Far-field Trefftz-plane induced drag in Ground (Y_g, Z_g) plane with reflected image wake pairs at z = -z_TE.
	type tStrip struct {
		surf           int
		ay, az, by, bz float64
		my, mz         float64
		ny, nz         float64
		ds             float64
		gamma          float64
	}
	idxMap := make(map[stripKey]int, len(panels))
	tStrips := make([]tStrip, 0, len(panels))
	for i := range panels {
		pi := &panels[i]
		k := stripKey{surf: pi.surfID, span: pi.spanIdx}
		idx, ok := idxMap[k]
		if !ok {
			ay, az := pi.teAG.Y, pi.teAG.Z
			by, bz := pi.teBG.Y, pi.teBG.Z
			dy, dz := by-ay, bz-az
			ds := math.Hypot(dy, dz)
			var ny, nz float64
			if ds >= 1e-12 {
				ny = -dz / ds
				nz = dy / ds
			}
			idx = len(tStrips)
			idxMap[k] = idx
			tStrips = append(tStrips, tStrip{
				surf: pi.surfID,
				ay:   ay, az: az,
				by:   by, bz: bz,
				my:   0.5 * (ay + by),
				mz:   0.5 * (az + bz),
				ny:   ny, nz: nz,
				ds:   ds,
			})
		}
		tStrips[idx].gamma += gamma[i]
	}

	var diTrefftz float64
	for k := range tStrips {
		sk := &tStrips[k]
		if sk.ds < 1e-12 {
			continue
		}
		var wn float64
		for m := range tStrips {
			sm := &tStrips[m]
			if sm.gamma == 0 {
				continue
			}
			core2 := 1e-12
			if sk.surf != sm.surf {
				rc := 0.15 * math.Max(sk.ds, sm.ds)
				core2 = math.Max(1e-6, rc*rc)
			}
			gmInv2Pi := sm.gamma * inv2Pi

			// Real trailing vortex pair: +Gamma at B_m, -Gamma at A_m
			dyB, dzB := sk.my-sm.by, sk.mz-sm.bz
			gB := gmInv2Pi / (dyB*dyB + dzB*dzB + core2)
			vyB, vzB := -gB*dzB, gB*dyB

			dyA, dzA := sk.my-sm.ay, sk.mz-sm.az
			gA := gmInv2Pi / (dyA*dyA + dzA*dzA + core2)
			vyA, vzA := gA*dzA, -gA*dyA

			wn += (vyB+vyA)*sk.ny + (vzB+vzA)*sk.nz

			if hasImage {
				// Reflected image wake pair across z = 0: -Gamma at (by, -bz), +Gamma at (ay, -az)
				dzBi := sk.mz + sm.bz
				gBi := gmInv2Pi / (dyB*dyB + dzBi*dzBi + core2)
				vyBi, vzBi := gBi*dzBi, -gBi*dyB

				dzAi := sk.mz + sm.az
				gAi := gmInv2Pi / (dyA*dyA + dzAi*dzAi + core2)
				vyAi, vzAi := -gAi*dzAi, gAi*dyA

				wn += (vyBi+vyAi)*sk.ny + (vzBi+vzAi)*sk.nz
			}
		}
		diTrefftz += -0.5 * sk.gamma * wn * sk.ds
	}
	cdiTrefftz = diTrefftz * invQS
	ar := (bRef * bRef) / sRef
	if cdiTrefftz > 1e-12 && ar > 0 {
		eEff = (cl * cl) / (math.Pi * ar * cdiTrefftz)
		if !hasImage && eEff > 1.0 {
			eEff = 1.0
		}
	}
	return
}

// InducedVelocityGround evaluates the total induced velocity (real + image filaments)
// in Gothert-scaled Ground Frame at point (x, y, z) for a solved circulation vector.
func InducedVelocityGround(mesh *aero.VLMMesh, cfg Config, gamma []float64, pt math3d.Vec3) (math3d.Vec3, error) {
	if err := validateInputs(mesh, cfg); err != nil {
		return math3d.Vec3{}, err
	}
	if len(gamma) != len(mesh.Panels) {
		return math3d.Vec3{}, errors.New("groundeffect: gamma length mismatch")
	}
	if !pt.IsFinite() {
		return math3d.Vec3{}, ErrNonFiniteInput
	}
	panels, _, _, err := transformPanels(mesh, cfg, cfg.Alpha)
	if err != nil {
		return math3d.Vec3{}, err
	}
	betaPrandtl := math.Sqrt(1.0 - cfg.Mach*cfg.Mach)
	px := pt.X / betaPrandtl
	py, pz := pt.Y, pt.Z

	var vx, vy, vz float64
	hasImage := !cfg.DisableImage
	for j := range panels {
		gj := gamma[j]
		if gj == 0 {
			continue
		}
		pj := &panels[j]
		rx, ry, rz := surfaceHorseshoeVel(px, py, pz, pj, 1.0, pj.rc2)
		if hasImage {
			ix, iy, iz := surfaceHorseshoeVel(px, py, pz, pj, -1.0, pj.rc2)
			rx -= ix
			ry -= iy
			rz -= iz
		}
		vx += gj * rx
		vy += gj * ry
		vz += gj * rz
	}
	return math3d.Vec3{X: vx * betaPrandtl, Y: vy, Z: vz}, nil
}

func sampleGroundNormalVelocity(panels []groundPanel, gamma []float64) float64 {
	var maxW float64
	step := 1
	if len(panels) > 32 {
		step = len(panels) / 16
	}
	for i := 0; i < len(panels); i += step {
		px, py := panels[i].cx, panels[i].cy
		var wz float64
		for j := range panels {
			gj := gamma[j]
			if gj == 0 {
				continue
			}
			pj := &panels[j]
			_, _, rz := surfaceHorseshoeVel(px, py, 0.0, pj, 1.0, pj.rc2)
			_, _, iz := surfaceHorseshoeVel(px, py, 0.0, pj, -1.0, pj.rc2)
			wz += gj * (rz - iz)
		}
		if math.Abs(wz) > maxW {
			maxW = math.Abs(wz)
		}
	}
	return maxW
}

func extractSpanLoad(mesh *aero.VLMMesh, gamma []float64) aero.SpanLoad {
	type acc struct {
		y, chord, gamma float64
	}
	idxMap := make(map[stripKey]int, len(mesh.Panels))
	accs := make([]acc, 0, math.MaxInt16)
	if mesh.NumStrips > 0 {
		accs = make([]acc, 0, mesh.NumStrips)
	} else {
		accs = make([]acc, 0, len(mesh.Panels))
	}
	for i, p := range mesh.Panels {
		k := stripKey{surf: p.SurfaceID, span: p.SpanIdx}
		idx, ok := idxMap[k]
		if !ok {
			idx = len(accs)
			idxMap[k] = idx
			accs = append(accs, acc{y: 0.5 * (p.BoundA.Y + p.BoundB.Y)})
		}
		accs[idx].chord += p.Chord
		accs[idx].gamma += gamma[i]
	}
	sl := aero.SpanLoad{
		SurfaceID: mesh.Name,
		Y:         make([]float64, len(accs)),
		Chord:     make([]float64, len(accs)),
		Cl:        make([]float64, len(accs)),
		Gamma:     make([]float64, len(accs)),
	}
	for i, a := range accs {
		sl.Y[i] = a.y
		sl.Chord[i] = a.chord
		sl.Gamma[i] = a.gamma
		if a.chord > 1e-9 {
			sl.Cl[i] = 2.0 * a.gamma / a.chord
		}
	}
	return sl
}

// CompareIGE evaluates both in-ground-effect (IGE) and free-air out-of-ground-effect
// (OGE) solutions at cfg and returns aerodynamic ratios and pitching-moment shifts.
func CompareIGE(ctx context.Context, mesh *aero.VLMMesh, cfg Config, opts ...aero.SolveOption) (*Comparison, error) {
	igeCfg := cfg
	igeCfg.DisableImage = false
	ige, err := Solve(ctx, mesh, igeCfg, opts...)
	if err != nil {
		return nil, err
	}

	ogeCfg := cfg
	ogeCfg.DisableImage = true
	oge, err := Solve(ctx, mesh, ogeCfg, opts...)
	if err != nil {
		return nil, err
	}

	var clRatio, cdiRatio float64
	if math.Abs(oge.CL) > 1e-9 {
		clRatio = ige.CL / oge.CL
	}
	if oge.CDi > 1e-12 {
		cdiRatio = ige.CDi / oge.CDi
	}
	return &Comparison{
		HeightAGL:      cfg.HeightAGL,
		HeightOverSpan: cfg.HeightAGL / mesh.Ref.BRef,
		IGE:            ige,
		OGE:            oge,
		CLRatio:        clRatio,
		CDiRatio:       cdiRatio,
		DeltaCL:        ige.CL - oge.CL,
		DeltaCDi:       ige.CDi - oge.CDi,
		DeltaCm:        ige.Cm - oge.Cm,
		DeltaCLAlpha:   ige.CLAlpha - oge.CLAlpha,
	}, nil
}

// SweepHeight evaluates a ground-effect height sweep across heightsAGL [m],
// computing the OGE baseline once and pairing each height with its IGE result.
func SweepHeight(ctx context.Context, mesh *aero.VLMMesh, baseCfg Config, heightsAGL []float64, opts ...aero.SolveOption) ([]Comparison, error) {
	if len(heightsAGL) == 0 {
		return nil, errors.New("groundeffect: heightsAGL sweep slice is empty")
	}
	for _, h := range heightsAGL {
		if !isFinite(h) || h <= 0 {
			return nil, fmt.Errorf("%w: sweep height %.6f m", ErrInvalidHeightAGL, h)
		}
	}

	ogeCfg := baseCfg
	ogeCfg.DisableImage = true
	if ogeCfg.HeightAGL <= 0 {
		ogeCfg.HeightAGL = heightsAGL[0]
	}
	oge, err := Solve(ctx, mesh, ogeCfg, opts...)
	if err != nil {
		return nil, err
	}

	results := make([]Comparison, len(heightsAGL))
	for idx, h := range heightsAGL {
		c := baseCfg
		c.HeightAGL = h
		c.DisableImage = false
		ige, err := Solve(ctx, mesh, c, opts...)
		if err != nil {
			return nil, err
		}
		var clRatio, cdiRatio float64
		if math.Abs(oge.CL) > 1e-9 {
			clRatio = ige.CL / oge.CL
		}
		if oge.CDi > 1e-12 {
			cdiRatio = ige.CDi / oge.CDi
		}
		results[idx] = Comparison{
			HeightAGL:      h,
			HeightOverSpan: h / mesh.Ref.BRef,
			IGE:            ige,
			OGE:            oge,
			CLRatio:        clRatio,
			CDiRatio:       cdiRatio,
			DeltaCL:        ige.CL - oge.CL,
			DeltaCDi:       ige.CDi - oge.CDi,
			DeltaCm:        ige.Cm - oge.Cm,
			DeltaCLAlpha:   ige.CLAlpha - oge.CLAlpha,
		}
	}
	return results, nil
}
