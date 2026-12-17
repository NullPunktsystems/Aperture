package tanks

import (
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// BuildFuselageConformalTank builds an exact 3D conformal fuselage fuel/payload
// tank clipped to axial range [XStart, XEnd] and [FloorZ, CeilingZ] planes.
func BuildFuselageConformalTank(fus model.FuselageSpec, cfg FuselageTankSpec) (*VolumetricTank, error) {
	if len(fus.Sections) < 2 {
		return nil, fmt.Errorf("tanks: fuselage %q requires at least 2 sections", fus.ID)
	}
	if !fus.OriginCAD.IsFinite() || !fus.RotationDeg.IsFinite() {
		return nil, fmt.Errorf("tanks: fuselage %q has non-finite origin or rotation", fus.ID)
	}
	if !isFinite(cfg.XStart) || !isFinite(cfg.XEnd) || cfg.XEnd <= cfg.XStart+1e-5 {
		return nil, fmt.Errorf("tanks: invalid axial bounds [%g, %g] (want x_start < x_end)", cfg.XStart, cfg.XEnd)
	}
	if !isFinite(cfg.FloorZ) || !isFinite(cfg.CeilingZ) || cfg.CeilingZ <= cfg.FloorZ+1e-5 {
		return nil, fmt.Errorf("tanks: invalid floor/ceiling Z bounds [%g, %g] (want floor_z < ceiling_z)", cfg.FloorZ, cfg.CeilingZ)
	}
	if !isFinite(cfg.WallAllowanceM) || cfg.WallAllowanceM < 0 {
		return nil, errors.New("tanks: wall_allowance_m must be finite and >= 0")
	}
	rho, err := ResolveDensityKgM3(cfg.Medium, cfg.DensityKgL, cfg.DensityKgM3)
	if err != nil {
		return nil, err
	}
	uf, err := resolveUsableFactor(cfg.UsableFactor)
	if err != nil {
		return nil, err
	}

	secs := append([]model.FuselageSection(nil), fus.Sections...)
	for i, s := range secs {
		if !isFinite(s.StationX) || !isFinite(s.CenterZ) || !isFinite(s.Width) || !isFinite(s.Height) ||
			!isFinite(s.OffsetY) || !isFinite(s.RotateDeg) || s.Width < 0 || s.Height < 0 {
			return nil, fmt.Errorf("tanks: fuselage %q section %d has invalid/non-finite dimensions", fus.ID, i)
		}
		if i > 0 && s.StationX < secs[i-1].StationX {
			return nil, fmt.Errorf("tanks: fuselage %q sections must have non-decreasing station_x", fus.ID)
		}
	}
	minX := secs[0].StationX
	maxX := secs[len(secs)-1].StationX
	x0 := math.Max(cfg.XStart, minX)
	x1 := math.Min(cfg.XEnd, maxX)
	if x1 <= x0+1e-5 {
		return nil, fmt.Errorf("tanks: [x_start=%g, x_end=%g] does not overlap fuselage span [%g, %g]", cfg.XStart, cfg.XEnd, minX, maxX)
	}

	nAxial := cfg.AxialSubdivs
	if nAxial < 8 {
		nAxial = 24
	}
	nCirc := cfg.CircSubdivs
	if nCirc < 32 {
		nCirc = 128
	}

	var kinks []float64
	for _, s := range secs {
		if s.StationX > x0+1e-6 && s.StationX < x1-1e-6 {
			kinks = append(kinks, s.StationX)
		}
	}
	xSamples := buildSortedSamplesWithKinks(x0, x1, nAxial, kinks)

	var validRings [][]math3d.Vec3
	for _, xs := range xSamples {
		sec := interpFuselageSection(secs, xs)
		polyYZ := sampleFuselageInnerPolygonYZ(sec, nCirc, cfg.WallAllowanceM)
		if len(polyYZ) < 3 {
			continue
		}
		// Clip in local fuselage Z (relative to fus.OriginCAD.Z) against [FloorZ, CeilingZ].
		clipped := clipPolygonHalfPlaneZ(polyYZ, cfg.FloorZ, true)
		clipped = clipPolygonHalfPlaneZ(clipped, cfg.CeilingZ, false)
		if len(clipped) < 3 || math.Abs(polygonSignedArea2D(clipped)) <= 1e-7 {
			continue
		}
		if polygonSignedArea2D(clipped) < 0 {
			reverse2D(clipped)
		}
		resampled := resampleClosedLoop2D(clipped, nCirc)
		ring3D := make([]math3d.Vec3, nCirc)
		xCAD := fus.OriginCAD.X + xs
		for j, yz := range resampled {
			ring3D[j] = math3d.Vec3{
				X: xCAD,
				Y: fus.OriginCAD.Y + yz[0],
				Z: fus.OriginCAD.Z + yz[1],
			}
		}
		validRings = append(validRings, ring3D)
	}
	if len(validRings) < 2 {
		return nil, errors.New("tanks: clipped fuselage tank cavity has insufficient non-empty cross-sections")
	}

	if fus.RotationDeg.X != 0 || fus.RotationDeg.Y != 0 || fus.RotationDeg.Z != 0 {
		cx := 0.5 * (secs[0].StationX + secs[len(secs)-1].StationX)
		cz := 0.5 * (secs[0].CenterZ + secs[len(secs)-1].CenterZ)
		pivot := math3d.Vec3{X: fus.OriginCAD.X + cx, Y: fus.OriginCAD.Y, Z: fus.OriginCAD.Z + cz}
		for i := range validRings {
			for j := range validRings[i] {
				validRings[i][j] = model.RotatePointAboutEulerDeg(validRings[i][j], pivot, fus.RotationDeg)
			}
		}
	}

	m := len(validRings)
	verts := make([]math3d.Vec3, 0, m*nCirc+2)
	for _, r := range validRings {
		verts = append(verts, r...)
	}
	vFront := uint32(len(verts))
	verts = append(verts, ringAverage3D(validRings[0]))
	vRear := uint32(len(verts))
	verts = append(verts, ringAverage3D(validRings[m-1]))

	tris := make([][3]uint32, 0, (m-1)*nCirc*2+2*nCirc)
	for k := 0; k < m-1; k++ {
		b0 := uint32(k * nCirc)
		b1 := uint32((k + 1) * nCirc)
		for j := 0; j < nCirc; j++ {
			ju := uint32(j)
			jn := uint32((j + 1) % nCirc)
			tris = append(tris,
				[3]uint32{b0 + ju, b0 + jn, b1 + jn},
				[3]uint32{b0 + ju, b1 + jn, b1 + ju},
			)
		}
	}
	bFirst := uint32(0)
	bLast := uint32((m - 1) * nCirc)
	for j := 0; j < nCirc; j++ {
		ju := uint32(j)
		jn := uint32((j + 1) % nCirc)
		tris = append(tris,
			[3]uint32{vFront, bFirst + jn, bFirst + ju},
			[3]uint32{vRear, bLast + ju, bLast + jn},
		)
	}

	ensureOutwardMeshOrientation(verts, tris)

	props, err := ComputeMeshMassProperties(verts, tris, rho, uf)
	if err != nil {
		return nil, err
	}
	id := strings.TrimSpace(cfg.ID)
	if id == "" {
		id = fus.ID + "_conformal_tank"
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
		Kind:         "fuselage",
		Medium:       med,
		DensityKgM3:  rho,
		UsableFactor: uf,
		FeedPriority: cfg.FeedPriority,
		Mesh:         TankMesh{Vertices: verts, Triangles: tris},
		Full:         props,
	}, nil
}

func interpFuselageSection(secs []model.FuselageSection, x float64) model.FuselageSection {
	if x <= secs[0].StationX {
		s := secs[0]
		s.StationX = x
		return s
	}
	last := len(secs) - 1
	if x >= secs[last].StationX {
		s := secs[last]
		s.StationX = x
		return s
	}
	idx := 0
	for idx < last-1 && x > secs[idx+1].StationX {
		idx++
	}
	a, b := secs[idx], secs[idx+1]
	dx := b.StationX - a.StationX
	t := 0.0
	if dx > 1e-12 {
		t = (x - a.StationX) / dx
	}
	etA, ebA := a.ExpTop, a.ExpBot
	if etA <= 0 {
		etA = 2.0
	}
	if ebA <= 0 {
		ebA = 2.0
	}
	etB, ebB := b.ExpTop, b.ExpBot
	if etB <= 0 {
		etB = 2.0
	}
	if ebB <= 0 {
		ebB = 2.0
	}
	shape := a.Shape
	if a.Shape == "chine" || b.Shape == "chine" {
		shape = "chine"
	}
	out := model.FuselageSection{
		StationX:  x,
		CenterZ:   a.CenterZ + t*(b.CenterZ-a.CenterZ),
		OffsetY:   a.OffsetY + t*(b.OffsetY-a.OffsetY),
		RotateDeg: a.RotateDeg + t*(b.RotateDeg-a.RotateDeg),
		Width:     a.Width + t*(b.Width-a.Width),
		Height:    a.Height + t*(b.Height-a.Height),
		Shape:     shape,
		ExpTop:    etA + t*(etB-etA),
		ExpBot:    ebA + t*(ebB-ebA),
	}
	if len(a.ContourYZ) >= 3 && len(b.ContourYZ) == len(a.ContourYZ) {
		out.ContourYZ = make([][2]float64, len(a.ContourYZ))
		for k := range a.ContourYZ {
			out.ContourYZ[k] = [2]float64{
				a.ContourYZ[k][0] + t*(b.ContourYZ[k][0]-a.ContourYZ[k][0]),
				a.ContourYZ[k][1] + t*(b.ContourYZ[k][1]-a.ContourYZ[k][1]),
			}
		}
	}
	return out
}

func sampleFuselageInnerPolygonYZ(sec model.FuselageSection, nCirc int, wallAllowM float64) [][2]float64 {
	if len(sec.ContourYZ) >= 3 {
		pts := make([][2]float64, len(sec.ContourYZ))
		var cy, cz float64
		for i, p := range sec.ContourYZ {
			y, z := rotateOffsetYZ(sec, p[0], p[1])
			pts[i] = [2]float64{y, sec.CenterZ + z}
			cy += pts[i][0]
			cz += pts[i][1]
		}
		cy /= float64(len(pts))
		cz /= float64(len(pts))
		if wallAllowM > 0 {
			for i := range pts {
				dy := pts[i][0] - cy
				dz := pts[i][1] - cz
				r := math.Hypot(dy, dz)
				if r <= wallAllowM+1e-6 {
					return nil
				}
				scale := (r - wallAllowM) / r
				pts[i][0] = cy + dy*scale
				pts[i][1] = cz + dz*scale
			}
		}
		return pts
	}
	a := 0.5*sec.Width - wallAllowM
	b := 0.5*sec.Height - wallAllowM
	if sec.Shape == "point" || a <= 1e-5 || b <= 1e-5 {
		return nil
	}
	pts := make([][2]float64, nCirc)
	for j := 0; j < nCirc; j++ {
		theta := 2.0 * math.Pi * float64(j) / float64(nCirc)
		ct, st := math.Cos(theta), math.Sin(theta)
		var y, z float64
		if sec.Shape == "chine" {
			k := sec.ExpTop
			if st < 0 {
				k = sec.ExpBot
			}
			if k <= 0 {
				k = 2.0
			}
			k = math.Max(1.0, k)
			y = a * ct
			mag := math.Max(0, 1.0-math.Pow(math.Abs(ct), k))
			if st < 0 {
				z = -b * mag
			} else {
				z = b * mag
			}
		} else {
			exp := sec.ExpTop
			if st < 0 {
				exp = sec.ExpBot
			}
			if exp <= 0 {
				exp = 2.0
			}
			inv := 2.0 / exp
			y = a * signedPow(ct, inv)
			z = b * signedPow(st, inv)
		}
		yr, zr := rotateOffsetYZ(sec, y, z)
		pts[j] = [2]float64{yr, sec.CenterZ + zr}
	}
	return pts
}

func rotateOffsetYZ(sec model.FuselageSection, y, z float64) (float64, float64) {
	if sec.RotateDeg != 0 {
		rad := sec.RotateDeg * math.Pi / 180.0
		sr, cr := math.Sincos(rad)
		y, z = y*cr-z*sr, y*sr+z*cr
	}
	return y + sec.OffsetY, z
}

func signedPow(x, p float64) float64 {
	if x < 0 {
		return -math.Pow(-x, p)
	}
	return math.Pow(x, p)
}

func clipPolygonHalfPlaneZ(poly [][2]float64, zBound float64, keepAbove bool) [][2]float64 {
	n := len(poly)
	if n == 0 {
		return nil
	}
	inside := func(p [2]float64) bool {
		if keepAbove {
			return p[1] >= zBound
		}
		return p[1] <= zBound
	}
	out := make([][2]float64, 0, n+2)
	for i := 0; i < n; i++ {
		cur := poly[i]
		nxt := poly[(i+1)%n]
		inCur := inside(cur)
		inNxt := inside(nxt)
		if inCur {
			out = append(out, cur)
		}
		if inCur != inNxt {
			dz := nxt[1] - cur[1]
			t := 0.5
			if math.Abs(dz) > 1e-15 {
				t = (zBound - cur[1]) / dz
			}
			out = append(out, [2]float64{
				cur[0] + t*(nxt[0]-cur[0]),
				zBound,
			})
		}
	}
	return dedupPolygon2D(out)
}

func dedupPolygon2D(pts [][2]float64) [][2]float64 {
	if len(pts) == 0 {
		return nil
	}
	out := make([][2]float64, 0, len(pts))
	for _, p := range pts {
		if len(out) > 0 && math.Hypot(p[0]-out[len(out)-1][0], p[1]-out[len(out)-1][1]) <= 1e-9 {
			continue
		}
		out = append(out, p)
	}
	for len(out) > 1 && math.Hypot(out[0][0]-out[len(out)-1][0], out[0][1]-out[len(out)-1][1]) <= 1e-9 {
		out = out[:len(out)-1]
	}
	return out
}

func polygonSignedArea2D(pts [][2]float64) float64 {
	n := len(pts)
	if n < 3 {
		return 0
	}
	var sum float64
	for i := 0; i < n; i++ {
		j := (i + 1) % n
		sum += pts[i][0]*pts[j][1] - pts[j][0]*pts[i][1]
	}
	return 0.5 * sum
}

func reverse2D(pts [][2]float64) {
	for l, r := 0, len(pts)-1; l < r; l, r = l+1, r-1 {
		pts[l], pts[r] = pts[r], pts[l]
	}
}

// resampleClosedLoop2D resamples a CCW 2D polygon uniformly by arc length into
// m vertices anchored at top-dead-center (highest Z crossing near polygon Y centroid)
// so adjacent axial loft rings connect without circumferential twist.
func resampleClosedLoop2D(pts [][2]float64, m int) [][2]float64 {
	n := len(pts)
	var cy, cz float64
	for _, p := range pts {
		cy += p[0]
		cz += p[1]
	}
	cy /= float64(n)
	cz /= float64(n)

	bestIdx := 0
	bestScore := math.Inf(1)
	for i, p := range pts {
		ang := math.Atan2(p[1]-cz, p[0]-cy)
		diff := math.Abs(ang - 0.5*math.Pi)
		if diff > math.Pi {
			diff = 2*math.Pi - diff
		}
		if diff < bestScore {
			bestScore = diff
			bestIdx = i
		}
	}

	ordered := make([][2]float64, n+1)
	for i := 0; i < n; i++ {
		ordered[i] = pts[(bestIdx+i)%n]
	}
	ordered[n] = ordered[0]

	cum := make([]float64, n+1)
	for i := 0; i < n; i++ {
		cum[i+1] = cum[i] + math.Hypot(ordered[i+1][0]-ordered[i][0], ordered[i+1][1]-ordered[i][1])
	}
	perim := cum[n]
	if perim <= 1e-12 {
		return pts
	}

	out := make([][2]float64, m)
	seg := 0
	for k := 0; k < m; k++ {
		target := (float64(k) / float64(m)) * perim
		for seg < n-1 && cum[seg+1] < target {
			seg++
		}
		ds := cum[seg+1] - cum[seg]
		t := 0.0
		if ds > 1e-15 {
			t = (target - cum[seg]) / ds
		}
		out[k] = [2]float64{
			ordered[seg][0] + t*(ordered[seg+1][0]-ordered[seg][0]),
			ordered[seg][1] + t*(ordered[seg+1][1]-ordered[seg][1]),
		}
	}
	return out
}

func ringAverage3D(ring []math3d.Vec3) math3d.Vec3 {
	if len(ring) == 0 {
		return math3d.Vec3{}
	}
	var c math3d.Vec3
	for _, p := range ring {
		c = c.Add(p)
	}
	return c.Scale(1.0 / float64(len(ring)))
}
