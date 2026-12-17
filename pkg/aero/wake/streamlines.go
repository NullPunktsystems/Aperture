package wake

import (
	"context"
	"errors"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/aero/linalg"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/scene"
)

// IntegratorMethod selects the ODE time/arc-length integration scheme.
type IntegratorMethod uint8

const (
	MethodRK4 IntegratorMethod = iota // 4th-order Runge-Kutta (default)
	MethodRK2                         // 2nd-order midpoint Runge-Kutta
)

// ScalarMode selects which physical field is normalized to [0..1] for colormap shading.
type ScalarMode uint8

const (
	ScalarSpeed     ScalarMode = iota // Local flow speed |V| [m/s]
	ScalarVorticity                   // Local vorticity magnitude |curl V| [1/s]
)

// TraceConfig configures 3D streamline integration from a seed rake.
type TraceConfig struct {
	Seeds            []math3d.Vec3
	Method           IntegratorMethod
	StepSizeM        float64      // Spatial step size ds [m] (default 0.08)
	MaxSteps         int          // Max steps per streamline (default 160)
	Bounds           math3d.BBox3 // Domain clip box (auto-sized if empty)
	ComputeVorticity bool         // Evaluate |curl V| along streamline points
	MaxWorkers       int
}

// Streamline holds a single integrated 3D streamline trajectory and physical scalars.
type Streamline struct {
	Points      []math3d.Vec3
	SpeedMS     []float64
	VorticityS1 []float64
	NormScalar  []float32 // Normalized [0..1] scalar populated by NormalizeScalars / BuildVulkanBuffers
}

// StreamlineVertex packs direct Vulkan-ready vertex attributes for polyline or
// 3D ribbon rendering with [0..1] colormap scalar shading.
type StreamlineVertex struct {
	Position [3]float32
	Normal   [3]float32
	Tangent  [3]float32
	Scalar   float32 // Normalized in [0..1]
}

// RibbonConfig configures Vulkan vertex/ribbon buffer and scene.MeshBuffer generation.
type RibbonConfig struct {
	HalfWidthM  float64    // Ribbon half-width in meters (default 0.03)
	Mode        ScalarMode // ScalarSpeed or ScalarVorticity
	ComponentID uint32     // Optional scene ComponentID tag
}

// VulkanStreamlineBuffers bundles interleaved Vulkan vertex/index buffers with
// CSR polyline sets and a scene.MeshBuffer + AeroOverlay for viewport rendering.
type VulkanStreamlineBuffers struct {
	Vertices        []StreamlineVertex
	PolylineIndices []uint32 // Line-list index pairs (2 per segment)
	RibbonIndices   []uint32 // Triangle-list indices (6 per quad segment)
	MinRawScalar    float32
	MaxRawScalar    float32
	BBox            math3d.BBox3
	SceneStreamline *scene.StreamlineSet
	AeroStreamline  aero.StreamlineSet
	SceneMesh       *scene.MeshBuffer
	SceneOverlay    *scene.AeroOverlay
}

// BuildSpanwiseRake generates a multi-row spanwise seed rake at axial coordinate xM.
func BuildSpanwiseRake(xM, yMin, yMax float64, nSpan int, zOffsets []float64) []math3d.Vec3 {
	if !isFinite(xM) || !isFinite(yMin) || !isFinite(yMax) || nSpan < 1 {
		return nil
	}
	if len(zOffsets) == 0 {
		zOffsets = []float64{0}
	}
	seeds := make([]math3d.Vec3, 0, nSpan*len(zOffsets))
	for _, z := range zOffsets {
		if !isFinite(z) {
			continue
		}
		for i := 0; i < nSpan; i++ {
			t := 0.5
			if nSpan > 1 {
				t = float64(i) / float64(nSpan-1)
			}
			y := yMin + t*(yMax-yMin)
			seeds = append(seeds, math3d.Vec3{X: xM, Y: y, Z: z})
		}
	}
	return seeds
}

// TraceStreamlines integrates 3D streamlines through field in parallel across seeds.
func TraceStreamlines(ctx context.Context, field *VelocityField, cfg TraceConfig) ([]Streamline, error) {
	if field == nil {
		return nil, errors.New("wake: nil VelocityField")
	}
	if len(cfg.Seeds) == 0 {
		return nil, errors.New("wake: at least one seed point is required")
	}
	ds := cfg.StepSizeM
	if !isFinite(ds) || ds <= 0 {
		ds = 0.08
	}
	maxSteps := cfg.MaxSteps
	if maxSteps <= 0 {
		maxSteps = 160
	}

	bounds := cfg.Bounds
	if bounds.IsEmpty() || bounds.Min.Dist(bounds.Max) < 1e-9 {
		bounds = math3d.EmptyBBox3()
		for _, s := range cfg.Seeds {
			if isFiniteVec(s) {
				bounds.Expand(s)
			}
		}
		pad := math.Max(20.0, float64(maxSteps)*ds*1.5)
		bounds.Min = bounds.Min.Sub(math3d.Vec3{X: pad, Y: pad, Z: pad})
		bounds.Max = bounds.Max.Add(math3d.Vec3{X: pad, Y: pad, Z: pad})
	}

	lines := make([]Streamline, len(cfg.Seeds))
	unitDir := func(p math3d.Vec3) (dir math3d.Vec3, speed float64, ok bool) {
		v := field.VelocityAt(p)
		sp := v.Norm()
		if !isFinite(sp) || sp < 1e-7 {
			return math3d.Vec3{}, 0, false
		}
		return v.Scale(1.0 / sp), sp, true
	}

	linalg.ParallelFor(ctx, 0, len(cfg.Seeds), cfg.MaxWorkers, func(i0, i1 int) {
		for idx := i0; idx < i1; idx++ {
			seed := cfg.Seeds[idx]
			if !isFiniteVec(seed) || !bboxContains(bounds, seed) {
				continue
			}
			pts := make([]math3d.Vec3, 0, maxSteps+1)
			spd := make([]float64, 0, maxSteps+1)
			var vort []float64
			if cfg.ComputeVorticity {
				vort = make([]float64, 0, maxSteps+1)
			}

			cur := seed
			for step := 0; step <= maxSteps; step++ {
				k1, sp, ok := unitDir(cur)
				if !ok {
					break
				}
				pts = append(pts, cur)
				spd = append(spd, sp)
				if cfg.ComputeVorticity {
					vort = append(vort, field.VorticityMagAt(cur))
				}
				if step == maxSteps {
					break
				}

				var next math3d.Vec3
				if cfg.Method == MethodRK2 {
					k2, _, ok2 := unitDir(cur.Add(k1.Scale(0.5 * ds)))
					if !ok2 {
						break
					}
					next = cur.Add(k2.Scale(ds))
				} else {
					k2, _, ok2 := unitDir(cur.Add(k1.Scale(0.5 * ds)))
					if !ok2 {
						break
					}
					k3, _, ok3 := unitDir(cur.Add(k2.Scale(0.5 * ds)))
					if !ok3 {
						break
					}
					k4, _, ok4 := unitDir(cur.Add(k3.Scale(ds)))
					if !ok4 {
						break
					}
					comb := k1.Add(k2.Scale(2)).Add(k3.Scale(2)).Add(k4).Scale(ds / 6.0)
					next = cur.Add(comb)
				}
				if !isFiniteVec(next) || !bboxContains(bounds, next) {
					break
				}
				cur = next
			}

			lines[idx] = Streamline{
				Points:      pts,
				SpeedMS:     spd,
				VorticityS1: vort,
			}
		}
	})
	if ctx != nil && ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return lines, nil
}

// BuildVulkanBuffers packs integrated 3D streamlines into Vulkan polyline/ribbon
// buffers, CSR StreamlineSets, and a scene.MeshBuffer + scene.AeroOverlay with
// scalar values normalized to [0..1].
func BuildVulkanBuffers(lines []Streamline, cfg RibbonConfig) VulkanStreamlineBuffers {
	halfW := cfg.HalfWidthM
	if !isFinite(halfW) || halfW <= 0 {
		halfW = 0.03
	}

	// 1. Determine raw scalar min/max across all valid vertices.
	minVal := math.Inf(1)
	maxVal := math.Inf(-1)
	totalPts := 0
	validLines := 0
	for i := range lines {
		n := len(lines[i].Points)
		if n < 2 {
			continue
		}
		validLines++
		totalPts += n
		for k := 0; k < n; k++ {
			v := rawScalarAt(&lines[i], k, cfg.Mode)
			if v < minVal {
				minVal = v
			}
			if v > maxVal {
				maxVal = v
			}
		}
	}
	if totalPts == 0 || !isFinite(minVal) || !isFinite(maxVal) {
		return VulkanStreamlineBuffers{
			BBox:            math3d.EmptyBBox3(),
			SceneStreamline: &scene.StreamlineSet{Offsets: []uint32{0}},
			AeroStreamline:  aero.StreamlineSet{Offsets: []uint32{0}},
			SceneMesh:       &scene.MeshBuffer{BBox: math3d.EmptyBBox3()},
			SceneOverlay:    &scene.AeroOverlay{MinVal: 0, MaxVal: 1},
		}
	}
	spanVal := maxVal - minVal

	normVal := func(v float64) float32 {
		if spanVal <= 1e-12 {
			return 0.5
		}
		t := (v - minVal) / spanVal
		if t < 0 {
			t = 0
		} else if t > 1 {
			t = 1
		}
		return float32(t)
	}

	// 2. Build CSR polyline sets + ribbon triangle mesh & Vulkan vertices.
	csrPts := make([]float32, 0, 3*totalPts)
	csrScalars := make([]float32, 0, totalPts)
	csrOffsets := make([]uint32, 0, validLines+1)
	csrOffsets = append(csrOffsets, 0)

	vkVerts := make([]StreamlineVertex, 0, 2*totalPts)
	polyIdx := make([]uint32, 0, 2*totalPts)
	ribIdx := make([]uint32, 0, 6*totalPts)

	meshPos := make([]float32, 0, 6*totalPts)
	meshNrm := make([]float32, 0, 6*totalPts)
	meshOverlay := make([]float32, 0, 2*totalPts)
	bbox := math3d.EmptyBBox3()

	for i := range lines {
		ln := &lines[i]
		n := len(ln.Points)
		if n < 2 {
			continue
		}
		ln.NormScalar = make([]float32, n)
		baseRibbonVert := uint32(len(vkVerts))

		for k := 0; k < n; k++ {
			p := ln.Points[k]
			bbox.Expand(p)
			sc := normVal(rawScalarAt(ln, k, cfg.Mode))
			ln.NormScalar[k] = sc

			csrPts = append(csrPts, float32(p.X), float32(p.Y), float32(p.Z))
			csrScalars = append(csrScalars, sc)

			var tang math3d.Vec3
			if k == 0 {
				tang = ln.Points[1].Sub(p)
			} else if k == n-1 {
				tang = p.Sub(ln.Points[k-1])
			} else {
				tang = ln.Points[k+1].Sub(ln.Points[k-1])
			}
			if tang.NormSq() < 1e-18 {
				tang = math3d.Vec3{X: 1, Y: 0, Z: 0}
			} else {
				tang = tang.Normalized()
			}

			// Construct stable ribbon binormal perpendicular to tangent.
			up := math3d.Vec3{X: 0, Y: 0, Z: 1}
			if math.Abs(tang.Dot(up)) > 0.92 {
				up = math3d.Vec3{X: 0, Y: 1, Z: 0}
			}
			side := tang.Cross(up).Normalized()
			nrm := side.Cross(tang).Normalized()

			pL := p.Sub(side.Scale(halfW))
			pR := p.Add(side.Scale(halfW))
			bbox.Expand(pL)
			bbox.Expand(pR)

			n32 := [3]float32{float32(nrm.X), float32(nrm.Y), float32(nrm.Z)}
			t32 := [3]float32{float32(tang.X), float32(tang.Y), float32(tang.Z)}

			vkVerts = append(vkVerts,
				StreamlineVertex{Position: [3]float32{float32(pL.X), float32(pL.Y), float32(pL.Z)}, Normal: n32, Tangent: t32, Scalar: sc},
				StreamlineVertex{Position: [3]float32{float32(pR.X), float32(pR.Y), float32(pR.Z)}, Normal: n32, Tangent: t32, Scalar: sc},
			)

			meshPos = append(meshPos,
				float32(pL.X), float32(pL.Y), float32(pL.Z),
				float32(pR.X), float32(pR.Y), float32(pR.Z),
			)
			meshNrm = append(meshNrm,
				n32[0], n32[1], n32[2],
				n32[0], n32[1], n32[2],
			)
			meshOverlay = append(meshOverlay, sc, sc)

			if k < n-1 {
				v0 := baseRibbonVert + uint32(2*k)
				v1 := v0 + 1
				v2 := v0 + 2
				v3 := v0 + 3
				// Polyline uses left-rail/center vertex pairs (v0 -> v2)
				polyIdx = append(polyIdx, v0, v2)
				// Two CCW triangles forming the ribbon quad segment
				ribIdx = append(ribIdx, v0, v1, v3, v0, v3, v2)
			}
		}
		csrOffsets = append(csrOffsets, uint32(len(csrScalars)))
	}

	nTri := len(ribIdx) / 3
	compIDs := make([]uint32, nTri)
	panelIDs := make([]uint32, nTri)
	for t := 0; t < nTri; t++ {
		compIDs[t] = cfg.ComponentID
	}

	mb := &scene.MeshBuffer{
		Positions:   meshPos,
		Normals:     meshNrm,
		Indices:     ribIdx,
		ComponentID: compIDs,
		PanelID:     panelIDs,
		BBox:        bbox,
	}
	mb.ComputeSmoothNormals(42.0)

	ch := scene.ChannelMachLocal
	if cfg.Mode == ScalarVorticity {
		ch = scene.ChannelVorticity
	}
	ov := &scene.AeroOverlay{
		Channel:  ch,
		Values:   meshOverlay,
		PerPanel: false,
		MinVal:   0.0,
		MaxVal:   1.0,
	}

	return VulkanStreamlineBuffers{
		Vertices:        vkVerts,
		PolylineIndices: polyIdx,
		RibbonIndices:   ribIdx,
		MinRawScalar:    float32(minVal),
		MaxRawScalar:    float32(maxVal),
		BBox:            bbox,
		SceneStreamline: &scene.StreamlineSet{
			Points:  csrPts,
			Scalars: csrScalars,
			Offsets: csrOffsets,
		},
		AeroStreamline: aero.StreamlineSet{
			Points:  append([]float32(nil), csrPts...),
			Scalars: append([]float32(nil), csrScalars...),
			Offsets: append([]uint32(nil), csrOffsets...),
		},
		SceneMesh:    mb,
		SceneOverlay: ov,
	}
}

// BuildSceneVortexSheet converts a rolled-up wake trajectory into a scene.VortexSheet
// quad mesh ready for 3D viewport rendering.
func BuildSceneVortexSheet(ru *WakeRollUpResult) *scene.VortexSheet {
	if ru == nil || len(ru.NodeX) < 2 || len(ru.NodeY) < 2 {
		return &scene.VortexSheet{}
	}
	nSteps := len(ru.NodeX)
	nCols := len(ru.NodeY[0])
	if nCols < 2 {
		return &scene.VortexSheet{}
	}

	pos := make([]float32, 0, 3*nSteps*nCols)
	gam := make([]float32, 0, nSteps*nCols)
	for k := 0; k < nSteps; k++ {
		x := float32(ru.NodeX[k])
		for m := 0; m < nCols; m++ {
			pos = append(pos, x, float32(ru.NodeY[k][m]), float32(ru.NodeZ[k][m]))
			var g float64
			if m < len(ru.StripGamma) {
				g = ru.StripGamma[m]
			} else if len(ru.StripGamma) > 0 {
				g = ru.StripGamma[len(ru.StripGamma)-1]
			}
			gam = append(gam, float32(g))
		}
	}

	quads := make([]uint32, 0, 4*(nSteps-1)*(nCols-1))
	for k := 0; k < nSteps-1; k++ {
		for m := 0; m < nCols-1; m++ {
			i0 := uint32(k*nCols + m)
			i1 := i0 + 1
			i2 := uint32((k+1)*nCols + m + 1)
			i3 := uint32((k+1)*nCols + m)
			quads = append(quads, i0, i1, i2, i3)
		}
	}
	return &scene.VortexSheet{
		Positions: pos,
		Gamma:     gam,
		Quads:     quads,
	}
}

func bboxContains(b math3d.BBox3, p math3d.Vec3) bool {
	return p.X >= b.Min.X && p.X <= b.Max.X &&
		p.Y >= b.Min.Y && p.Y <= b.Max.Y &&
		p.Z >= b.Min.Z && p.Z <= b.Max.Z
}

func rawScalarAt(ln *Streamline, k int, mode ScalarMode) float64 {
	if mode == ScalarVorticity && k < len(ln.VorticityS1) {
		v := ln.VorticityS1[k]
		if isFinite(v) {
			return v
		}
	}
	if k < len(ln.SpeedMS) && isFinite(ln.SpeedMS[k]) {
		return ln.SpeedMS[k]
	}
	return 0
}
