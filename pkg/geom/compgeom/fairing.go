package compgeom

import (
	"errors"
	"fmt"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// FairingSpec configures a parametric wing-body Karman fairing and fillet loft.
type FairingSpec struct {
	ID                string  `json:"id"`
	WingID            string  `json:"wing_id"`
	FuselageID        string  `json:"fuselage_id"`
	Side              int     `json:"side,omitempty"`                // +1 starboard, -1 port, 0 both if symmetric
	ForwardExtensionM float64 `json:"forward_extension_m"`           // Forward nose blend ahead of wing root LE (m)
	AftExtensionM     float64 `json:"aft_extension_m"`               // Aft tail blend behind wing root TE (m)
	FilletRadiusM     float64 `json:"fillet_radius_m"`               // Outboard fillet blend radius onto wing (m)
	VerticalBlendM    float64 `json:"vertical_blend_m"`              // Vertical blend height on fuselage wall (m)
	AxialStations     int     `json:"axial_stations,omitempty"`      // Longitudinal loft rings (default 24)
	ProfilePoints     int     `json:"profile_points,omitempty"`      // Points per cross-section ring (default 20)
	BlendPower        float64 `json:"blend_power,omitempty"`         // Cross-section fillet fullness exponent (default 2.0)
	ComponentID       uint32  `json:"component_id,omitempty"`        // Mesh component ID tag
	SurfaceID         uint32  `json:"surface_id,omitempty"`          // Mesh surface ID tag
}

// FairingResult holds the generated Karman fairing loft rings, watertight PanelMeshes,
// geometric integrals, and axial smoothness diagnostics.
type FairingResult struct {
	Spec          FairingSpec
	Rings         [][]math3d.Vec3
	MirrorRings   [][]math3d.Vec3
	Meshes        []*mesh.PanelMesh
	WetAreaM2     float64
	VolumeM3      float64
	MaxRadiusM    float64
	MaxSlopeDelta float64
}

// DefaultFairingSpec derives physically proportioned Karman fairing dimensions
// from a wing's root chord and fuselage width.
func DefaultFairingSpec(wing model.WingSpec, fuse model.FuselageSpec) FairingSpec {
	rootChord := 1.0
	if len(wing.Sections) > 0 && wing.Sections[0].Chord > 0 {
		rootChord = wing.Sections[0].Chord
	}
	side := 1
	if wing.Symmetric {
		side = 0
	}
	return FairingSpec{
		ID:                fmt.Sprintf("fairing_%s_%s", fuse.ID, wing.ID),
		WingID:            wing.ID,
		FuselageID:        fuse.ID,
		Side:              side,
		ForwardExtensionM: 0.35 * rootChord,
		AftExtensionM:     0.45 * rootChord,
		FilletRadiusM:     0.18 * rootChord,
		VerticalBlendM:    0.14 * rootChord,
		AxialStations:     24,
		ProfilePoints:     20,
		BlendPower:        2.0,
	}
}

// BuildKarmanFairing builds a parametric Karman wing-body fairing between the
// wing and fuselage referenced by spec.WingID and spec.FuselageID in m.
func BuildKarmanFairing(m *model.AircraftModel, spec FairingSpec) (*FairingResult, error) {
	if m == nil {
		return nil, errors.New("compgeom: nil AircraftModel")
	}
	var wing *model.WingSpec
	for i := range m.Geometry.Wings {
		if m.Geometry.Wings[i].ID == spec.WingID {
			wing = &m.Geometry.Wings[i]
			break
		}
	}
	if wing == nil {
		return nil, fmt.Errorf("compgeom: fairing wing %q not found", spec.WingID)
	}
	var fuse *model.FuselageSpec
	for i := range m.Geometry.Fuselages {
		if m.Geometry.Fuselages[i].ID == spec.FuselageID {
			fuse = &m.Geometry.Fuselages[i]
			break
		}
	}
	if fuse == nil {
		return nil, fmt.Errorf("compgeom: fairing fuselage %q not found", spec.FuselageID)
	}
	return BuildKarmanFairingDirect(*wing, *fuse, spec)
}

// BuildAllKarmanFairings evaluates a slice of Karman fairing specs against m,
// returning deterministic FairingResult entries and their flattened watertight
// PanelMeshes for 3D scene rendering. Invalid specs are skipped and reported
// via a joined error when any fail.
func BuildAllKarmanFairings(m *model.AircraftModel, specs []FairingSpec) ([]*FairingResult, []*mesh.PanelMesh, error) {
	if m == nil || len(specs) == 0 {
		return nil, nil, nil
	}
	results := make([]*FairingResult, 0, len(specs))
	meshes := make([]*mesh.PanelMesh, 0, len(specs)*2)
	var errs []error
	for i, sp := range specs {
		if sp.ComponentID == 0 {
			sp.ComponentID = uint32(900 + i)
		}
		if sp.SurfaceID == 0 {
			sp.SurfaceID = uint32(900 + i*2)
		}
		res, err := BuildKarmanFairing(m, sp)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		results = append(results, res)
		for _, pm := range res.Meshes {
			if pm != nil && len(pm.Faces) > 0 {
				meshes = append(meshes, pm)
			}
		}
	}
	return results, meshes, errors.Join(errs...)
}

// BuildKarmanFairingDirect builds a smooth C1/C2-blended Karman wing-body
// fairing loft directly from wing and fuse specs.
func BuildKarmanFairingDirect(wing model.WingSpec, fuse model.FuselageSpec, spec FairingSpec) (*FairingResult, error) {
	if err := validateFairingSpec(spec); err != nil {
		return nil, err
	}
	ew, err := component.EvaluateWing(wing, 25)
	if err != nil {
		return nil, fmt.Errorf("compgeom: fairing wing eval: %w", err)
	}
	ef, err := component.EvaluateFuselage(fuse, 32)
	if err != nil {
		return nil, fmt.Errorf("compgeom: fairing fuselage eval: %w", err)
	}

	nAxial := spec.AxialStations
	if nAxial <= 0 {
		nAxial = 24
	}
	if nAxial < 8 {
		nAxial = 8
	}
	nProf := spec.ProfilePoints
	if nProf <= 0 {
		nProf = 20
	}
	if nProf < 8 {
		nProf = 8
	}
	power := spec.BlendPower
	if power <= 0 {
		power = 2.0
	}

	rootSt := ew.Stations[0]
	xLE := rootSt.LE.X
	xTE := rootSt.TE.X
	if xTE <= xLE {
		xTE = xLE + math.Max(rootSt.Chord, 0.1)
	}
	zRoot := 0.5 * (rootSt.LE.Z + rootSt.TE.Z)
	rootThick := 0.12 * rootSt.Chord
	if rootSt.Airfoil != nil && len(rootSt.Airfoil.Points) > 4 {
		var zMin, zMax float64
		for i, p := range rootSt.Airfoil.Points {
			if i == 0 || p.Y < zMin {
				zMin = p.Y
			}
			if i == 0 || p.Y > zMax {
				zMax = p.Y
			}
		}
		if t := (zMax - zMin) * rootSt.Chord; isFinite(t) && t > 1e-4 {
			rootThick = t
		}
	}

	xStart := xLE - spec.ForwardExtensionM
	xEnd := xTE + spec.AftExtensionM
	totalLen := xEnd - xStart
	if totalLen <= 1e-6 {
		return nil, errors.New("compgeom: fairing longitudinal extent must be > 0")
	}

	// Evaluate smooth axial stations (uniform interior with gentle cosine clustering at ends).
	xs := make([]float64, nAxial)
	envs := make([]float64, nAxial)
	for i := 0; i < nAxial; i++ {
		u := float64(i) / float64(nAxial-1)
		// Blend 50% linear + 50% cosine spacing for smooth end resolution without clustering spikes.
		s := 0.5*u + 0.5*(0.5*(1.0-math.Cos(math.Pi*u)))
		x := xStart + s*totalLen
		xs[i] = x
		envs[i] = karmanEnvelope(x, xStart, xLE, xTE, xEnd)
	}

	// Measure physical G1/C1 continuity: max adjacent radial slope delta |dr/dx(i+1) - dr/dx(i)|.
	var maxSlopeDelta float64
	if nAxial >= 3 {
		prevSlope := spec.FilletRadiusM * (envs[1] - envs[0]) / math.Max(xs[1]-xs[0], 1e-9)
		for i := 1; i < nAxial-1; i++ {
			curSlope := spec.FilletRadiusM * (envs[i+1] - envs[i]) / math.Max(xs[i+1]-xs[i], 1e-9)
			delta := math.Abs(curSlope - prevSlope)
			if delta > maxSlopeDelta {
				maxSlopeDelta = delta
			}
			prevSlope = curSlope
		}
	}

	buildSide := func(signY float64) ([][]math3d.Vec3, float64, float64, float64) {
		rings := make([][]math3d.Vec3, nAxial)
		var maxR float64
		for i, x := range xs {
			env := envs[i]
			yWall, zWall := sampleFuselageWallYZ(ef, x, zRoot, signY)
			halfT := 0.0
			if x >= xLE && x <= xTE {
				uc := (x - xLE) / (xTE - xLE)
				// Smooth NACA-like thickness distribution peaking near 30% chord.
				halfT = 0.5 * rootThick * math.Sin(math.Pi*math.Pow(uc, 0.72))
			}

			// Minimum non-zero radius at apexes so loft normals stay well-conditioned and finite.
			const apexEps = 2e-3
			rx := apexEps + spec.FilletRadiusM*env
			rz := apexEps + (halfT+spec.VerticalBlendM)*env
			if rx > maxR {
				maxR = rx
			}
			if rz > maxR {
				maxR = rz
			}

			// Anchor fairing root slightly inside fuselage wall so it seals cleanly without gaps.
			inwardEmbed := 0.18 * rx
			yBase := yWall - signY*inwardEmbed
			zBase := zRoot
			if math.Abs(zWall-zRoot) < spec.VerticalBlendM*0.5 {
				zBase = 0.7*zRoot + 0.3*zWall
			}

			ring := make([]math3d.Vec3, nProf)
			for j := 0; j < nProf; j++ {
				theta := 2.0 * math.Pi * float64(j) / float64(nProf)
				// Superellipse cross-section for smooth tangential blend into fuselage & wing.
				ct := math.Cos(theta)
				st := math.Sin(theta)
				pExp := 2.0 / power
				// Map ct in [-1, 1] -> outboard reach in [0, rx] with rounded fuselage-side cap.
				outboard := 0.5 * (1.0 + signedPow(ct, pExp)) * (rx + inwardEmbed)
				vertical := signedPow(st, pExp) * rz
				ring[j] = math3d.Vec3{
					X: x,
					Y: yBase + signY*outboard,
					Z: zBase + vertical,
				}
			}
			if signY < 0 {
				// Reverse ring winding on port side so surface normals stay outward-facing.
				for l, r := 0, len(ring)-1; l < r; l, r = l+1, r-1 {
					ring[l], ring[r] = ring[r], ring[l]
				}
			}
			rings[i] = ring
		}
		wet, vol := integrateLoftMetrics(rings)
		return rings, wet, vol, maxR
	}

	res := &FairingResult{
		Spec:          spec,
		MaxSlopeDelta: maxSlopeDelta,
	}

	switch {
	case spec.Side < 0:
		rings, wet, vol, maxR := buildSide(-1.0)
		res.Rings = rings
		res.Meshes = []*mesh.PanelMesh{mesh.BuildClosedLoftMesh(rings, spec.ComponentID, spec.SurfaceID)}
		res.WetAreaM2 = clampNonNeg(wet)
		res.VolumeM3 = clampNonNeg(vol)
		res.MaxRadiusM = maxR
	case spec.Side > 0 || !wing.Symmetric:
		rings, wet, vol, maxR := buildSide(1.0)
		res.Rings = rings
		res.Meshes = []*mesh.PanelMesh{mesh.BuildClosedLoftMesh(rings, spec.ComponentID, spec.SurfaceID)}
		res.WetAreaM2 = clampNonNeg(wet)
		res.VolumeM3 = clampNonNeg(vol)
		res.MaxRadiusM = maxR
	default: // Side == 0 && wing.Symmetric -> bilateral starboard + port fairings
		ringsR, wetR, volR, maxRR := buildSide(1.0)
		ringsL, wetL, volL, maxRL := buildSide(-1.0)
		res.Rings = ringsR
		res.MirrorRings = ringsL
		res.Meshes = []*mesh.PanelMesh{
			mesh.BuildClosedLoftMesh(ringsR, spec.ComponentID, spec.SurfaceID),
			mesh.BuildClosedLoftMesh(ringsL, spec.ComponentID, spec.SurfaceID+1),
		}
		res.WetAreaM2 = clampNonNeg(wetR + wetL)
		res.VolumeM3 = clampNonNeg(volR + volL)
		res.MaxRadiusM = math.Max(maxRR, maxRL)
	}

	return res, nil
}

func validateFairingSpec(spec FairingSpec) error {
	if !isFinite(spec.ForwardExtensionM) || !isFinite(spec.AftExtensionM) ||
		!isFinite(spec.FilletRadiusM) || !isFinite(spec.VerticalBlendM) ||
		!isFinite(spec.BlendPower) {
		return errors.New("compgeom: fairing spec has non-finite parameter")
	}
	if spec.ForwardExtensionM < 0 || spec.AftExtensionM < 0 {
		return errors.New("compgeom: fairing forward/aft extensions must be >= 0")
	}
	if spec.FilletRadiusM <= 0 || spec.VerticalBlendM <= 0 {
		return errors.New("compgeom: fairing fillet_radius_m and vertical_blend_m must be > 0")
	}
	if spec.BlendPower < 0 {
		return errors.New("compgeom: fairing blend_power must be >= 0")
	}
	return nil
}

// karmanEnvelope evaluates a C1/C2-smooth longitudinal blending envelope over
// [xStart .. xLE .. xTE .. xEnd] with zero value and zero slope at both ends.
func karmanEnvelope(x, xStart, xLE, xTE, xEnd float64) float64 {
	if x <= xStart || x >= xEnd {
		return 0
	}
	if x < xLE {
		if xLE-xStart < 1e-9 {
			return 1
		}
		return quinticSmoothstep((x - xStart) / (xLE - xStart))
	}
	if x > xTE {
		if xEnd-xTE < 1e-9 {
			return 1
		}
		return quinticSmoothstep((xEnd - x) / (xEnd - xTE))
	}
	// Over the wing root [xLE, xTE], add a gentle C1-smooth Karman bulge peaking at mid-chord.
	u := (x - xLE) / math.Max(xTE-xLE, 1e-9)
	s := math.Sin(math.Pi * u)
	return 1.0 + 0.10*s*s
}

func quinticSmoothstep(t float64) float64 {
	if t <= 0 {
		return 0
	}
	if t >= 1 {
		return 1
	}
	return t * t * t * (t*(t*6.0-15.0) + 10.0)
}

func signedPow(v, exp float64) float64 {
	if v == 0 {
		return 0
	}
	if v < 0 {
		return -math.Pow(-v, exp)
	}
	return math.Pow(v, exp)
}

func sampleFuselageWallYZ(ef *component.EvaluatedFuselage, worldX, targetZ, signY float64) (yWall, zWall float64) {
	if ef == nil || len(ef.Rings) < 2 {
		return 0, targetZ
	}
	localX := worldX - ef.Spec.OriginCAD.X
	i0 := 0
	for i := 0; i < len(ef.Rings)-1; i++ {
		if ef.Rings[i+1].StationX >= localX {
			i0 = i
			break
		}
		i0 = i
	}
	i1 := i0 + 1
	if i1 >= len(ef.Rings) {
		i1 = len(ef.Rings) - 1
	}
	alpha := 0.0
	if dx := ef.Rings[i1].StationX - ef.Rings[i0].StationX; math.Abs(dx) > 1e-9 {
		alpha = (localX - ef.Rings[i0].StationX) / dx
		if alpha < 0 {
			alpha = 0
		} else if alpha > 1 {
			alpha = 1
		}
	}

	r0, r1 := ef.Rings[i0].Ring3D, ef.Rings[i1].Ring3D
	n := len(r0)
	if len(r1) < n {
		n = len(r1)
	}
	if n == 0 {
		return ef.Spec.OriginCAD.Y, targetZ
	}

	bestScore := math.Inf(1)
	bestY := ef.Spec.OriginCAD.Y
	bestZ := targetZ
	for j := 0; j < n; j++ {
		p := r0[j].Add(r1[j].Sub(r0[j]).Scale(alpha))
		dy := (p.Y - ef.Spec.OriginCAD.Y) * signY
		if dy < -1e-4 {
			continue
		}
		score := math.Abs(p.Z - targetZ)
		if score < bestScore {
			bestScore = score
			bestY = p.Y
			bestZ = p.Z
		}
	}
	return bestY, bestZ
}

func integrateLoftMetrics(rings [][]math3d.Vec3) (wetArea, volume float64) {
	if len(rings) < 2 {
		return 0, 0
	}
	for i := 0; i < len(rings)-1; i++ {
		r0, r1 := rings[i], rings[i+1]
		n := len(r0)
		if n < 3 || len(r1) != n {
			continue
		}
		for j := 0; j < n; j++ {
			jn := (j + 1) % n
			wetArea += quadArea3D(r0[j], r0[jn], r1[jn], r1[j])
		}
		a0, n0 := ringAreaAndNormal(r0)
		a1, _ := ringAreaAndNormal(r1)
		c0 := ringCentroid3D(r0)
		c1 := ringCentroid3D(r1)
		dx := math.Abs(c1.Sub(c0).Dot(n0))
		if dx < 1e-9 {
			dx = math.Abs(c1.X - c0.X)
		}
		volume += (dx / 3.0) * (a0 + a1 + math.Sqrt(math.Max(0, a0*a1)))
	}
	return wetArea, volume
}
