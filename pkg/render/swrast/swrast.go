// Package swrast implements AeroSym's deterministic, zero-CGO, tile-binned
// parallel pure-Go 3D CAD/CAE software rasterizer.
//
// Each 32x32 pixel tile is rasterized in deterministic triangle index order by
// a worker goroutine owning disjoint pixels, guaranteeing bit-exact identical
// output across Linux, macOS, and Windows CPUs for CI golden-image visual
// regression and headless MCP render_viewport snapshots.
package swrast

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"runtime"
	"sync"
	"sync/atomic"

	"github.com/cinderflaer/aerosym/pkg/livery"
	"github.com/cinderflaer/aerosym/pkg/math3d"
	"github.com/cinderflaer/aerosym/pkg/render/camera"
	"github.com/cinderflaer/aerosym/pkg/render/colormap"
	"github.com/cinderflaer/aerosym/pkg/render/pick"
	"github.com/cinderflaer/aerosym/pkg/render/scene"
)

// ShadingMode selects the engineering surface shading pipeline.
type ShadingMode uint8

const (
	ShadingMatte ShadingMode = iota
	ShadingWireframeHLR
	ShadingColormap
	ShadingXRay
)

// Options controls a single deterministic software render pass.
type Options struct {
	Width, Height int
	Camera        camera.State
	Shading       ShadingMode
	ColormapName  string
	ShowColorbar  bool
	ShowMarkers   bool
	ShowTriad     bool
	SlicePlane    *[4]float32 // Optional (nx, ny, nz, d): clips dot(n,p)+d < 0
	DarkTheme     bool
}

// Framebuffer holds the rendered RGBA image, IEEE-754 depth buffer, and R32_UINT picking buffer.
type Framebuffer struct {
	Image          *image.RGBA
	Depth          []float32
	PickIDs        []uint32
	Width          int
	Height         int
	DecalHitPixels int
}

// NewFramebuffer allocates a Framebuffer of exact physical dimensions (w, h).
func NewFramebuffer(w, h int) *Framebuffer {
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	return &Framebuffer{
		Image:   image.NewRGBA(image.Rect(0, 0, w, h)),
		Depth:   make([]float32, w*h),
		PickIDs: make([]uint32, w*h),
		Width:   w,
		Height:  h,
	}
}

// PickAt returns (componentID, panelID) at physical pixel (x, y).
func (fb *Framebuffer) PickAt(x, y int) (uint32, uint32) {
	if fb == nil || x < 0 || y < 0 || x >= fb.Width || y >= fb.Height {
		return 0, 0
	}
	return pick.DecodePickID(fb.PickIDs[y*fb.Width+x])
}

type projTri struct {
	sx0, sy0, sz0       float32
	sx1, sy1, sz1       float32
	sx2, sy2, sz2       float32
	c0, c1, c2          color.RGBA
	pickID              uint32
	minX, minY          int
	maxX, maxY          int
	wireframe           bool
	alpha               float32
	wireColor           color.RGBA
	p0x, p0y, p0z       float32
	p1x, p1y, p1z       float32
	p2x, p2y, p2z       float32
	n0x, n0y, n0z       float32
	n1x, n1y, n1z       float32
	n2x, n2y, n2z       float32
	invW0, invW1, invW2 float32
	s0, s1, s2          float32
	baseR, baseG, baseB float32
	compName            string
	useLivery           bool
	smoothScalar        bool
	smoothPhong         bool
}

type shadeRenderCtx struct {
	liv  *livery.LiverySpec
	lut  *colormap.LUT
	bbox math3d.BBox3
	eyeX float32
	eyeY float32
	eyeZ float32
}

// Render rasterizes s into fb deterministically.
func Render(fb *Framebuffer, s *scene.Scene, opts Options) {
	w, h := fb.Width, fb.Height
	clearBackground(fb, opts.DarkTheme)
	if s == nil {
		return
	}

	aspect := float64(w) / float64(h)
	vp := opts.Camera.ViewProj(aspect)
	lut := colormap.Lookup(opts.ColormapName)

	// 1. Project & shade primary mesh triangles
	var tris []projTri
	eye := opts.Camera.Eye()
	sctx := shadeRenderCtx{
		lut:  lut,
		eyeX: float32(eye.X),
		eyeY: float32(eye.Y),
		eyeZ: float32(eye.Z),
	}
	if s.Livery != nil && opts.Shading == ShadingMatte {
		sctx.liv = s.Livery
	}
	if s.Primary != nil {
		sctx.bbox = s.Primary.BBox
	}
	if s.Primary != nil && s.Primary.TriangleCount() > 0 {
		tris = projectMesh(s.Primary, s.Aero, s.SelectedComp, s.Livery, s.CompNames, vp, w, h, opts, lut, false)
	}

	// 2. Project vortex sheet quads (translucent wake)
	if s.VortexSheet != nil && len(s.VortexSheet.Quads) >= 4 {
		tris = append(tris, projectVortexSheet(s.VortexSheet, vp, w, h, lut)...)
	}

	// 3. Project translucent Mach cone shells (capped to 1.3 * aircraftLength)
	var maxConeLen float32
	if s.Primary != nil && !s.Primary.BBox.IsEmpty() {
		if acLen := float32(s.Primary.BBox.Max.X - s.Primary.BBox.Min.X); acLen > 0.1 {
			maxConeLen = 1.3 * acLen
		}
	}
	for _, mc := range s.MachCones {
		tris = append(tris, projectMachCone(mc, maxConeLen, vp, w, h)...)
	}

	// 4. Project AI-proposed Ghost Diff mesh (translucent violet wireframe)
	if s.Ghost != nil && s.Ghost.TriangleCount() > 0 {
		tris = append(tris, projectMesh(s.Ghost, nil, 0, nil, nil, vp, w, h, opts, lut, true)...)
	}

	// 5. Tile-binned parallel deterministic rasterization (32x32 tiles)
	rasterizeTiles(fb, tris, sctx)

	// 5a. Subtle 3D CAD Ground Reference Grid below aircraft (depth-tested against mesh)
	if s.Primary != nil && !s.Primary.BBox.IsEmpty() {
		drawGroundGrid(fb, s.Primary.BBox, vp, opts.DarkTheme)
	}

	// 5b. Overlay crisp thin cyan Mach cone wireframe generators and rings
	for _, mc := range s.MachCones {
		drawMachConeWireframe(fb, mc, maxConeLen, vp)
	}

	// 6. Overlay 3D streamlines (CSR polylines)
	if s.Streamlines != nil && len(s.Streamlines.Offsets) >= 2 {
		drawStreamlines(fb, s.Streamlines, vp, lut)
	}

	// 7. Overlay engineering reference markers (CG, NP, AC, DFM)
	if opts.ShowMarkers {
		drawMarkers(fb, s.Markers, vp)
	}

	// 8. Overlay CAD coordinate triad in bottom-left corner
	if opts.ShowTriad {
		drawTriad(fb, opts.Camera)
	}

	// 9. Overlay calibrated colorbar legend if colormap active
	if opts.ShowColorbar && s.Aero != nil && opts.Shading == ShadingColormap {
		drawColorbar(fb, lut, s.Aero.MinVal, s.Aero.MaxVal, opts.DarkTheme)
	}
}

func clearBackground(fb *Framebuffer, dark bool) {
	fb.DecalHitPixels = 0
	w, h := fb.Width, fb.Height
	pix := fb.Image.Pix
	stride := fb.Image.Stride
	for y := 0; y < h; y++ {
		t := float32(y) / float32(max(h-1, 1))
		var r, g, b uint8
		if dark {
			// Precision Dark subtle vertical engineering gradient (#0F1216 -> #161C24)
			r = uint8(15 + t*7)
			g = uint8(18 + t*10)
			b = uint8(22 + t*14)
		} else {
			// Technical Daylight (#E8ECF1 -> #DCE3EC)
			r = uint8(232 - t*12)
			g = uint8(236 - t*9)
			b = uint8(241 - t*5)
		}
		row := y * stride
		dRow := y * w
		for x := 0; x < w; x++ {
			off := row + x*4
			pix[off] = r
			pix[off+1] = g
			pix[off+2] = b
			pix[off+3] = 255
			fb.Depth[dRow+x] = 1.0
			fb.PickIDs[dRow+x] = 0
		}
	}
}

func projectMesh(
	m *scene.MeshBuffer,
	aero *scene.AeroOverlay,
	selectedComp uint32,
	liv *livery.LiverySpec,
	compNames map[uint32]string,
	vp camera.Mat4,
	w, h int,
	opts Options,
	lut *colormap.LUT,
	isGhost bool,
) []projTri {
	nTris := m.TriangleCount()
	out := make([]projTri, 0, nTris)

	eye := opts.Camera.Eye()
	eyeX, eyeY, eyeZ := float32(eye.X), float32(eye.Y), float32(eye.Z)

	valSpan := float32(1.0)
	if aero != nil && aero.MaxVal > aero.MinVal {
		valSpan = aero.MaxVal - aero.MinVal
	}

	// Pre-average PerPanel scalars (e.g. Cp / RCS) onto spatially welded vertices
	// so ShadingColormap renders silky-smooth continuous contour gradients instead
	// of flat faceted triangle stripes.
	type posKey [3]int32
	quantPos := func(x, y, z float32) posKey {
		return posKey{
			int32(math.Round(float64(x) * 1000.0)),
			int32(math.Round(float64(y) * 1000.0)),
			int32(math.Round(float64(z) * 1000.0)),
		}
	}
	var smoothVertScalar map[posKey]float32
	if !isGhost && opts.Shading == ShadingColormap && aero != nil && aero.PerPanel && len(aero.Values) > 0 {
		sums := make(map[posKey]float64, nTris)
		cnts := make(map[posKey]int32, nTris)
		for t := 0; t < nTris && t < len(aero.Values); t++ {
			v := float64(aero.Values[t])
			for k := 0; k < 3; k++ {
				vi := m.Indices[t*3+k]
				pk := quantPos(m.Positions[vi*3], m.Positions[vi*3+1], m.Positions[vi*3+2])
				sums[pk] += v
				cnts[pk]++
			}
		}
		smoothVertScalar = make(map[posKey]float32, len(sums))
		for pk, sum := range sums {
			smoothVertScalar[pk] = float32(sum / float64(cnts[pk]))
		}
	}

	halfW := float32(w) * 0.5
	halfH := float32(h) * 0.5

	for t := 0; t < nTris; t++ {
		vi0 := m.Indices[t*3]
		vi1 := m.Indices[t*3+1]
		vi2 := m.Indices[t*3+2]

		p0x, p0y, p0z := m.Positions[vi0*3], m.Positions[vi0*3+1], m.Positions[vi0*3+2]
		p1x, p1y, p1z := m.Positions[vi1*3], m.Positions[vi1*3+1], m.Positions[vi1*3+2]
		p2x, p2y, p2z := m.Positions[vi2*3], m.Positions[vi2*3+1], m.Positions[vi2*3+2]

		// Optional cross-section slicing plane clip
		if opts.SlicePlane != nil {
			pl := *opts.SlicePlane
			d0 := pl[0]*p0x + pl[1]*p0y + pl[2]*p0z + pl[3]
			d1 := pl[0]*p1x + pl[1]*p1y + pl[2]*p1z + pl[3]
			d2 := pl[0]*p2x + pl[1]*p2y + pl[2]*p2z + pl[3]
			if d0 < 0 && d1 < 0 && d2 < 0 {
				continue
			}
		}

		c0x, c0y, c0z, c0w := vp.TransformPoint(p0x, p0y, p0z)
		c1x, c1y, c1z, c1w := vp.TransformPoint(p1x, p1y, p1z)
		c2x, c2y, c2z, c2w := vp.TransformPoint(p2x, p2y, p2z)
		if c0w <= 1e-4 || c1w <= 1e-4 || c2w <= 1e-4 {
			continue
		}

		sx0 := (c0x/c0w + 1.0) * halfW
		sy0 := (1.0 - c0y/c0w) * halfH
		sz0 := c0z / c0w
		sx1 := (c1x/c1w + 1.0) * halfW
		sy1 := (1.0 - c1y/c1w) * halfH
		sz1 := c1z / c1w
		sx2 := (c2x/c2w + 1.0) * halfW
		sy2 := (1.0 - c2y/c2w) * halfH
		sz2 := c2z / c2w

		minX := max(0, int(math.Floor(float64(min3(sx0, sx1, sx2)))))
		minY := max(0, int(math.Floor(float64(min3(sy0, sy1, sy2)))))
		maxX := min(w-1, int(math.Ceil(float64(max3(sx0, sx1, sx2)))))
		maxY := min(h-1, int(math.Ceil(float64(max3(sy0, sy1, sy2)))))
		if minX > maxX || minY > maxY {
			continue
		}

		// Compute geometric flat face normal and crease-aware per-vertex smooth normals.
		// When a vertex normal deviates > 42 deg from the geometric face normal
		// (sharp wing LE/TE, tip caps, stealth chines), fall back to the flat face
		// normal for that vertex so curved skins shade butter-smooth while sharp
		// edges stay razor-crisp.
		e1x, e1y, e1z := p1x-p0x, p1y-p0y, p1z-p0z
		e2x, e2y, e2z := p2x-p0x, p2y-p0y, p2z-p0z
		fnx := e1y*e2z - e1z*e2y
		fny := e1z*e2x - e1x*e2z
		fnz := e1x*e2y - e1y*e2x
		fnLen := float32(math.Sqrt(float64(fnx*fnx + fny*fny + fnz*fnz)))
		if fnLen > 1e-6 {
			invFN := 1.0 / fnLen
			fnx, fny, fnz = fnx*invFN, fny*invFN, fnz*invFN
		} else {
			fnx, fny, fnz = 0, 0, 1
		}

		// View vector from triangle centroid toward camera eye for two-sided orientation
		vx := eyeX - (p0x+p1x+p2x)*(1.0/3.0)
		vy := eyeY - (p0y+p1y+p2y)*(1.0/3.0)
		vz := eyeZ - (p0z+p1z+p2z)*(1.0/3.0)
		vLen := float32(math.Sqrt(float64(vx*vx + vy*vy + vz*vz)))
		if vLen > 1e-6 {
			invV := 1.0 / vLen
			vx, vy, vz = vx*invV, vy*invV, vz*invV
		} else {
			vx, vy, vz = 0, 0, 1
		}
		if fnx*vx+fny*vy+fnz*vz < 0 {
			fnx, fny, fnz = -fnx, -fny, -fnz
		}

		resolveVertNormal := func(vi uint32) (float32, float32, float32) {
			if int(vi*3+2) >= len(m.Normals) {
				return fnx, fny, fnz
			}
			vnx, vny, vnz := m.Normals[vi*3], m.Normals[vi*3+1], m.Normals[vi*3+2]
			vl := float32(math.Sqrt(float64(vnx*vnx + vny*vny + vnz*vnz)))
			if vl <= 1e-6 {
				return fnx, fny, fnz
			}
			inv := 1.0 / vl
			vnx, vny, vnz = vnx*inv, vny*inv, vnz*inv
			dot := vnx*fnx + vny*fny + vnz*fnz
			if dot < 0 {
				vnx, vny, vnz = -vnx, -vny, -vnz
				dot = -dot
			}
			// cos(42 deg) ~= 0.74314: crease-split sharp edges while preserving smooth curvature
			if dot < 0.74314 {
				return fnx, fny, fnz
			}
			return vnx, vny, vnz
		}
		n0x, n0y, n0z := resolveVertNormal(vi0)
		n1x, n1y, n1z := resolveVertNormal(vi1)
		n2x, n2y, n2z := resolveVertNormal(vi2)

		var compID, panelID uint32
		if t < len(m.ComponentID) {
			compID = m.ComponentID[t]
		}
		if t < len(m.PanelID) {
			panelID = m.PanelID[t]
		}

		var baseCol color.RGBA
		rBase, gBase, bBase := float32(188), float32(198), float32(212)
		alpha := float32(1.0)
		wire := opts.Shading == ShadingWireframeHLR
		wireCol := color.RGBA{R: 35, G: 44, B: 56, A: 255}
		if opts.DarkTheme {
			wireCol = color.RGBA{R: 165, G: 185, B: 210, A: 255}
		}

		var s0, s1, s2 float32
		smoothScalar := false
		smoothPhong := !isGhost

		if isGhost {
			baseCol = color.RGBA{R: 168, G: 85, B: 247, A: 255} // AIGhostAccent
			wireCol = color.RGBA{R: 56, G: 189, B: 248, A: 255}
			alpha = 0.28
			wire = true
		} else if opts.Shading == ShadingColormap && aero != nil && len(aero.Values) > 0 {
			smoothScalar = true
			if aero.PerPanel && smoothVertScalar != nil {
				v0 := smoothVertScalar[quantPos(p0x, p0y, p0z)]
				v1 := smoothVertScalar[quantPos(p1x, p1y, p1z)]
				v2 := smoothVertScalar[quantPos(p2x, p2y, p2z)]
				s0 = (v0 - aero.MinVal) / valSpan
				s1 = (v1 - aero.MinVal) / valSpan
				s2 = (v2 - aero.MinVal) / valSpan
			} else {
				var v0, v1, v2 float32
				if int(vi0) < len(aero.Values) {
					v0 = aero.Values[vi0]
				}
				if int(vi1) < len(aero.Values) {
					v1 = aero.Values[vi1]
				}
				if int(vi2) < len(aero.Values) {
					v2 = aero.Values[vi2]
				}
				s0 = (v0 - aero.MinVal) / valSpan
				s1 = (v1 - aero.MinVal) / valSpan
				s2 = (v2 - aero.MinVal) / valSpan
			}
		} else {
			if selectedComp != 0 && compID == selectedComp {
				rBase, gBase, bBase = 245, 158, 11 // SelectionCAD amber
			}
			if opts.Shading == ShadingXRay {
				alpha = 0.35
				wire = true
			}
		}

		pid := uint32(0)
		if !isGhost {
			pid = pick.EncodePickID(compID, panelID)
		}

		useLiv := !isGhost && liv != nil && opts.Shading == ShadingMatte && !(selectedComp != 0 && compID == selectedComp)
		var compName string
		if useLiv && compNames != nil {
			compName = compNames[compID]
		}

		out = append(out, projTri{
			sx0: sx0, sy0: sy0, sz0: sz0,
			sx1: sx1, sy1: sy1, sz1: sz1,
			sx2: sx2, sy2: sy2, sz2: sz2,
			c0: baseCol, c1: baseCol, c2: baseCol,
			pickID:    pid,
			minX:      minX, minY: minY,
			maxX:      maxX, maxY: maxY,
			wireframe: wire,
			alpha:     alpha,
			wireColor: wireCol,
			p0x: p0x, p0y: p0y, p0z: p0z,
			p1x: p1x, p1y: p1y, p1z: p1z,
			p2x: p2x, p2y: p2y, p2z: p2z,
			n0x: n0x, n0y: n0y, n0z: n0z,
			n1x: n1x, n1y: n1y, n1z: n1z,
			n2x: n2x, n2y: n2y, n2z: n2z,
			invW0: 1.0 / c0w, invW1: 1.0 / c1w, invW2: 1.0 / c2w,
			s0: s0, s1: s1, s2: s2,
			baseR: rBase, baseG: gBase, baseB: bBase,
			compName:     compName,
			useLivery:    useLiv,
			smoothScalar: smoothScalar,
			smoothPhong:  smoothPhong,
		})
	}
	return out
}

func projectVortexSheet(vs *scene.VortexSheet, vp camera.Mat4, w, h int, lut *colormap.LUT) []projTri {
	nQuads := len(vs.Quads) / 4
	out := make([]projTri, 0, nQuads*2)
	halfW, halfH := float32(w)*0.5, float32(h)*0.5
	for q := 0; q < nQuads; q++ {
		idx := [4]uint32{vs.Quads[q*4], vs.Quads[q*4+1], vs.Quads[q*4+2], vs.Quads[q*4+3]}
		var sx, sy, sz [4]float32
		ok := true
		for k := 0; k < 4; k++ {
			vi := idx[k] * 3
			cx, cy, cz, cw := vp.TransformPoint(vs.Positions[vi], vs.Positions[vi+1], vs.Positions[vi+2])
			if cw <= 1e-4 {
				ok = false
				break
			}
			sx[k] = (cx/cw + 1.0) * halfW
			sy[k] = (1.0 - cy/cw) * halfH
			sz[k] = cz / cw
		}
		if !ok {
			continue
		}
		col := color.RGBA{R: 56, G: 189, B: 248, A: 255}
		if int(idx[0]) < len(vs.Gamma) {
			col = lut.Sample(clamp01(0.5 + vs.Gamma[idx[0]]*0.25))
		}
		for _, tri := range [2][3]int{{0, 1, 2}, {0, 2, 3}} {
			a, b, c := tri[0], tri[1], tri[2]
			minX := max(0, int(math.Floor(float64(min3(sx[a], sx[b], sx[c])))))
			minY := max(0, int(math.Floor(float64(min3(sy[a], sy[b], sy[c])))))
			maxX := min(w-1, int(math.Ceil(float64(max3(sx[a], sx[b], sx[c])))))
			maxY := min(h-1, int(math.Ceil(float64(max3(sy[a], sy[b], sy[c])))))
			if minX <= maxX && minY <= maxY {
				out = append(out, projTri{
					sx0: sx[a], sy0: sy[a], sz0: sz[a],
					sx1: sx[b], sy1: sy[b], sz1: sz[b],
					sx2: sx[c], sy2: sy[c], sz2: sz[c],
					c0: col, c1: col, c2: col,
					minX: minX, minY: minY, maxX: maxX, maxY: maxY,
					alpha: 0.28,
				})
			}
		}
	}
	return out
}

func machConeBasis(mc scene.MachCone, maxLen float32) (coneLen, radius float32, ax, ay, az, ux, uy, uz, vx, vy, vz float32, ok bool) {
	if mc.HalfAngle <= 0.01 || mc.Length <= 0.01 {
		return
	}
	coneLen = mc.Length
	if maxLen > 0.1 && coneLen > maxLen {
		coneLen = maxLen
	}
	radius = coneLen * float32(math.Tan(float64(mc.HalfAngle)))
	ax, ay, az = mc.Axis[0], mc.Axis[1], mc.Axis[2]
	aLen := float32(math.Sqrt(float64(ax*ax + ay*ay + az*az)))
	if aLen < 1e-6 {
		ax, ay, az = 1, 0, 0
	} else {
		ax, ay, az = ax/aLen, ay/aLen, az/aLen
	}
	// Construct orthonormal basis (u, v) perpendicular to cone axis
	ux, uy, uz = 0, 1, 0
	if abs32(ay) > 0.9 {
		ux, uy, uz = 0, 0, 1
	}
	vx = ay*uz - az*uy
	vy = az*ux - ax*uz
	vz = ax*uy - ay*ux
	vLen := float32(math.Sqrt(float64(vx*vx + vy*vy + vz*vz)))
	if vLen < 1e-6 {
		return
	}
	vx, vy, vz = vx/vLen, vy/vLen, vz/vLen
	ux = vy*az - vz*ay
	uy = vz*ax - vx*az
	uz = vx*ay - vy*ax
	ok = true
	return
}

func projectMachCone(mc scene.MachCone, maxLen float32, vp camera.Mat4, w, h int) []projTri {
	const segs = 32
	coneLen, radius, ax, ay, az, ux, uy, uz, vx, vy, vz, ok := machConeBasis(mc, maxLen)
	if !ok {
		return nil
	}

	halfW, halfH := float32(w)*0.5, float32(h)*0.5
	cAx, cAy, cAz, cAw := vp.TransformPoint(mc.Apex[0], mc.Apex[1], mc.Apex[2])
	if cAw <= 1e-4 {
		return nil
	}
	aSX, aSY, aSZ := (cAx/cAw+1)*halfW, (1-cAy/cAw)*halfH, cAz/cAw

	// Clean subtle translucent cyan cone shell (no blobby barycentric triangle edges)
	col := color.RGBA{R: 34, G: 211, B: 238, A: 255}
	out := make([]projTri, 0, segs)
	for k := 0; k < segs; k++ {
		t0 := 2.0 * math.Pi * float64(k) / float64(segs)
		t1 := 2.0 * math.Pi * float64(k+1) / float64(segs)
		c0, s0 := float32(math.Cos(t0)), float32(math.Sin(t0))
		c1, s1 := float32(math.Cos(t1)), float32(math.Sin(t1))

		b0x := mc.Apex[0] + ax*coneLen + radius*(c0*ux+s0*vx)
		b0y := mc.Apex[1] + ay*coneLen + radius*(c0*uy+s0*vy)
		b0z := mc.Apex[2] + az*coneLen + radius*(c0*uz+s0*vz)
		b1x := mc.Apex[0] + ax*coneLen + radius*(c1*ux+s1*vx)
		b1y := mc.Apex[1] + ay*coneLen + radius*(c1*uy+s1*vy)
		b1z := mc.Apex[2] + az*coneLen + radius*(c1*uz+s1*vz)

		p0x, p0y, p0z, p0w := vp.TransformPoint(b0x, b0y, b0z)
		p1x, p1y, p1z, p1w := vp.TransformPoint(b1x, b1y, b1z)
		if p0w <= 1e-4 || p1w <= 1e-4 {
			continue
		}
		sx1, sy1, sz1 := (p0x/p0w+1)*halfW, (1-p0y/p0w)*halfH, p0z/p0w
		sx2, sy2, sz2 := (p1x/p1w+1)*halfW, (1-p1y/p1w)*halfH, p1z/p1w
		minX := max(0, int(math.Floor(float64(min3(aSX, sx1, sx2)))))
		minY := max(0, int(math.Floor(float64(min3(aSY, sy1, sy2)))))
		maxX := min(w-1, int(math.Ceil(float64(max3(aSX, sx1, sx2)))))
		maxY := min(h-1, int(math.Ceil(float64(max3(aSY, sy1, sy2)))))
		if minX <= maxX && minY <= maxY {
			out = append(out, projTri{
				sx0: aSX, sy0: aSY, sz0: aSZ,
				sx1: sx1, sy1: sy1, sz1: sz1,
				sx2: sx2, sy2: sy2, sz2: sz2,
				c0: col, c1: col, c2: col,
				minX: minX, minY: minY, maxX: maxX, maxY: maxY,
				alpha: 0.12, wireframe: false,
			})
		}
	}
	return out
}

func drawMachConeWireframe(fb *Framebuffer, mc scene.MachCone, maxLen float32, vp camera.Mat4) {
	coneLen, radius, ax, ay, az, ux, uy, uz, vx, vy, vz, ok := machConeBasis(mc, maxLen)
	if !ok {
		return
	}
	halfW, halfH := float32(fb.Width)*0.5, float32(fb.Height)*0.5
	wireCol := color.RGBA{R: 56, G: 224, B: 248, A: 255}

	projectPt := func(x, y, z float32) (int, int, float32, bool) {
		cx, cy, cz, cw := vp.TransformPoint(x, y, z)
		if cw <= 1e-4 {
			return 0, 0, 0, false
		}
		return int((cx/cw + 1) * halfW), int((1 - cy/cw) * halfH), cz / cw, true
	}

	// 1. Crisp thin cyan generator lines (8 evenly spaced rays from apex to base)
	ax0, ay0, az0, okA := projectPt(mc.Apex[0], mc.Apex[1], mc.Apex[2])
	if okA {
		const nGen = 8
		for k := 0; k < nGen; k++ {
			th := 2.0 * math.Pi * float64(k) / float64(nGen)
			ct, st := float32(math.Cos(th)), float32(math.Sin(th))
			bx := mc.Apex[0] + ax*coneLen + radius*(ct*ux+st*vx)
			by := mc.Apex[1] + ay*coneLen + radius*(ct*uy+st*vy)
			bz := mc.Apex[2] + az*coneLen + radius*(ct*uz+st*vz)
			if bx0, by0, bz0, okB := projectPt(bx, by, bz); okB {
				drawLineDepthAlpha(fb, ax0, ay0, az0, bx0, by0, bz0, wireCol, 0.45, true)
			}
		}
	}

	// 2. Crisp thin cyan circular rings at 33%, 66%, and 100% of cone length
	const ringSegs = 36
	for _, frac := range [3]float32{0.33, 0.66, 1.0} {
		l := coneLen * frac
		r := radius * frac
		alpha := float32(0.42)
		if frac > 0.99 {
			alpha = 0.60
		}
		for k := 0; k < ringSegs; k++ {
			t0 := 2.0 * math.Pi * float64(k) / float64(ringSegs)
			t1 := 2.0 * math.Pi * float64(k+1) / float64(ringSegs)
			c0, s0 := float32(math.Cos(t0)), float32(math.Sin(t0))
			c1, s1 := float32(math.Cos(t1)), float32(math.Sin(t1))
			p0x := mc.Apex[0] + ax*l + r*(c0*ux+s0*vx)
			p0y := mc.Apex[1] + ay*l + r*(c0*uy+s0*vy)
			p0z := mc.Apex[2] + az*l + r*(c0*uz+s0*vz)
			p1x := mc.Apex[0] + ax*l + r*(c1*ux+s1*vx)
			p1y := mc.Apex[1] + ay*l + r*(c1*uy+s1*vy)
			p1z := mc.Apex[2] + az*l + r*(c1*uz+s1*vz)
			x0, y0, z0, ok0 := projectPt(p0x, p0y, p0z)
			x1, y1, z1, ok1 := projectPt(p1x, p1y, p1z)
			if ok0 && ok1 {
				drawLineDepthAlpha(fb, x0, y0, z0, x1, y1, z1, wireCol, alpha, true)
			}
		}
	}
}

func rasterizeTiles(fb *Framebuffer, tris []projTri, sctx shadeRenderCtx) {
	if len(tris) == 0 {
		return
	}
	const tileSize = 32
	tilesX := (fb.Width + tileSize - 1) / tileSize
	tilesY := (fb.Height + tileSize - 1) / tileSize
	numTiles := tilesX * tilesY

	bins := make([][]int, numTiles)
	for ti := range tris {
		tr := &tris[ti]
		tx0 := tr.minX / tileSize
		ty0 := tr.minY / tileSize
		tx1 := tr.maxX / tileSize
		ty1 := tr.maxY / tileSize
		for ty := ty0; ty <= ty1; ty++ {
			for tx := tx0; tx <= tx1; tx++ {
				id := ty*tilesX + tx
				bins[id] = append(bins[id], ti)
			}
		}
	}

	workers := runtime.GOMAXPROCS(0)
	if workers > numTiles {
		workers = numTiles
	}
	var totalDecalHits atomic.Int64
	var wg sync.WaitGroup
	wg.Add(workers)
	for wi := 0; wi < workers; wi++ {
		go func(workerID int) {
			defer wg.Done()
			var localHits int64
			for tileID := workerID; tileID < numTiles; tileID += workers {
				list := bins[tileID]
				if len(list) == 0 {
					continue
				}
				tx := tileID % tilesX
				ty := tileID / tilesX
				xStart := tx * tileSize
				yStart := ty * tileSize
				xEnd := min(fb.Width-1, xStart+tileSize-1)
				yEnd := min(fb.Height-1, yStart+tileSize-1)
				for _, ti := range list {
					localHits += rasterTriInTile(fb, &tris[ti], xStart, yStart, xEnd, yEnd, sctx)
				}
			}
			if localHits > 0 {
				totalDecalHits.Add(localHits)
			}
		}(wi)
	}
	wg.Wait()
	fb.DecalHitPixels = int(totalDecalHits.Load())
}

func edgeFn(ax, ay, bx, by, px, py float32) float32 {
	return (px-ax)*(by-ay) - (py-ay)*(bx-ax)
}

func rasterTriInTile(fb *Framebuffer, tr *projTri, x0, y0, x1, y1 int, sctx shadeRenderCtx) int64 {
	area := edgeFn(tr.sx0, tr.sy0, tr.sx1, tr.sy1, tr.sx2, tr.sy2)
	if abs32(area) < 1e-4 {
		return 0
	}
	invArea := 1.0 / area
	minX := max(x0, tr.minX)
	minY := max(y0, tr.minY)
	maxX := min(x1, tr.maxX)
	maxY := min(y1, tr.maxY)

	pix := fb.Image.Pix
	stride := fb.Image.Stride
	w := fb.Width
	var decalHits int64

	for y := minY; y <= maxY; y++ {
		py := float32(y) + 0.5
		rowOff := y * stride
		dRow := y * w
		for x := minX; x <= maxX; x++ {
			px := float32(x) + 0.5
			w0 := edgeFn(tr.sx1, tr.sy1, tr.sx2, tr.sy2, px, py) * invArea
			w1 := edgeFn(tr.sx2, tr.sy2, tr.sx0, tr.sy0, px, py) * invArea
			w2 := 1.0 - w0 - w1
			if w0 < 0 || w1 < 0 || w2 < 0 {
				continue
			}
			z := w0*tr.sz0 + w1*tr.sz1 + w2*tr.sz2
			if z < 0 || z >= fb.Depth[dRow+x] {
				continue
			}
			col := tr.c0
			if tr.smoothPhong {
				var hit bool
				col, hit = shadeSmoothPixel(tr, w0, w1, w2, sctx)
				if hit {
					decalHits++
				}
			}
			if tr.wireframe && (w0 < 0.03 || w1 < 0.03 || w2 < 0.03) {
				col = tr.wireColor
			}
			off := rowOff + x*4
			if tr.alpha >= 0.999 {
				fb.Depth[dRow+x] = z
				if tr.pickID != 0 {
					fb.PickIDs[dRow+x] = tr.pickID
				}
				pix[off] = col.R
				pix[off+1] = col.G
				pix[off+2] = col.B
				pix[off+3] = 255
			} else {
				a := tr.alpha
				inv := 1.0 - a
				pix[off] = clampU8f(float32(col.R)*a + float32(pix[off])*inv)
				pix[off+1] = clampU8f(float32(col.G)*a + float32(pix[off+1])*inv)
				pix[off+2] = clampU8f(float32(col.B)*a + float32(pix[off+2])*inv)
			}
		}
	}
	return decalHits
}

func shadeSmoothPixel(tr *projTri, w0, w1, w2 float32, sctx shadeRenderCtx) (color.RGBA, bool) {
	// Perspective-correct barycentric weights for warp-free normal, scalar & decal interpolation.
	pw0 := w0 * tr.invW0
	pw1 := w1 * tr.invW1
	pw2 := w2 * tr.invW2
	pSum := pw0 + pw1 + pw2
	var bw0, bw1, bw2 float32
	if pSum > 1e-9 {
		invSum := 1.0 / pSum
		bw0, bw1, bw2 = pw0*invSum, pw1*invSum, pw2*invSum
	} else {
		bw0, bw1, bw2 = w0, w1, w2
	}

	// Interpolate 3D CAD world position
	px := bw0*tr.p0x + bw1*tr.p1x + bw2*tr.p2x
	py := bw0*tr.p0y + bw1*tr.p1y + bw2*tr.p2y
	pz := bw0*tr.p0z + bw1*tr.p1z + bw2*tr.p2z

	// Interpolate smooth vertex normal and re-normalize per pixel (true Phong shading)
	nx := bw0*tr.n0x + bw1*tr.n1x + bw2*tr.n2x
	ny := bw0*tr.n0y + bw1*tr.n1y + bw2*tr.n2y
	nz := bw0*tr.n0z + bw1*tr.n1z + bw2*tr.n2z
	nLen := float32(math.Sqrt(float64(nx*nx + ny*ny + nz*nz)))
	if nLen > 1e-6 {
		invN := 1.0 / nLen
		nx, ny, nz = nx*invN, ny*invN, nz*invN
	} else {
		nx, ny, nz = 0, 0, 1
	}

	// Per-pixel view direction toward camera eye
	vx, vy, vz := sctx.eyeX-px, sctx.eyeY-py, sctx.eyeZ-pz
	vLen := float32(math.Sqrt(float64(vx*vx + vy*vy + vz*vz)))
	if vLen > 1e-6 {
		invV := 1.0 / vLen
		vx, vy, vz = vx*invV, vy*invV, vz*invV
	} else {
		vx, vy, vz = 0, 0, 1
	}
	ndotv := nx*vx + ny*vy + nz*vz
	if ndotv < 0 {
		nx, ny, nz = -nx, -ny, -nz
		ndotv = -ndotv
	}
	ndotv = clamp01(ndotv)

	// Studio 3-point lighting: key (warm overhead-front), cool fill, crisp top-back rim
	const (
		lx0, ly0, lz0 float32 = -0.4513, 0.5516, 0.7021
		lx1, ly1, lz1 float32 = 0.7171, -0.5976, -0.3586
		lx2, ly2, lz2 float32 = 0.3536, 0.3536, 0.8660
	)
	diff0 := max32(0, nx*lx0+ny*ly0+nz*lz0)
	diff1 := max32(0, nx*lx1+ny*ly1+nz*lz1)
	diff2 := max32(0, nx*lx2+ny*ly2+nz*lz2)
	hemi := 0.5 + 0.5*nz

	// Halfway vector for Blinn-Phong key specular
	hx, hy, hz := lx0+vx, ly0+vy, lz0+vz
	hLen := float32(math.Sqrt(float64(hx*hx + hy*hy + hz*hz)))
	var ndoth float32
	if hLen > 1e-6 {
		ndoth = max32(0, (nx*hx+ny*hy+nz*hz)/hLen)
	}

	// Case 1: Full PBR Materials + Livery + 3D UV-projected Decals/Logos
	if tr.useLivery && sctx.liv != nil {
		albedo, metallic, roughness, hit := livery.SampleLiveryAt(
			sctx.liv,
			tr.compName,
			math3d.Vec3{X: float64(px), Y: float64(py), Z: float64(pz)},
			math3d.Vec3{X: float64(nx), Y: float64(ny), Z: float64(nz)},
			sctx.bbox,
		)
		kd := 1.0 - 0.58*metallic
		diffTerm := clamp01(0.18+0.14*hemi+0.58*diff0+0.16*diff1+0.12*diff2) * kd

		rClamped := roughness
		if rClamped < 0.10 {
			rClamped = 0.10
		}
		if rClamped > 0.96 {
			rClamped = 0.96
		}
		shininess := float64(2.0/(rClamped*rClamped) - 2.0)
		if shininess > 128.0 {
			shininess = 128.0
		}
		var spec float32
		if ndoth > 1e-4 {
			spec = float32(math.Pow(float64(ndoth), shininess))
		}
		specStrength := (0.28 + 0.72*(1.0-rClamped)) * (0.45 + 0.85*metallic)

		oneMinusV := 1.0 - ndotv
		fresnelPow := oneMinusV * oneMinusV * oneMinusV * oneMinusV
		f0 := 0.04 + 0.52*metallic
		fresnel := (f0 + (1.0-f0)*fresnelPow) * (0.35 + 0.45*(1.0-rClamped))

		ar, ag, ab := float32(albedo.R), float32(albedo.G), float32(albedo.B)
		specR := 255.0*(1.0-metallic) + ar*metallic
		specG := 255.0*(1.0-metallic) + ag*metallic
		specB := 255.0*(1.0-metallic) + ab*metallic

		return color.RGBA{
			R: clampU8f(ar*diffTerm + specR*spec*specStrength + (170.0*(1.0-metallic)+ar*metallic)*fresnel*0.35),
			G: clampU8f(ag*diffTerm + specG*spec*specStrength + (185.0*(1.0-metallic)+ag*metallic)*fresnel*0.35),
			B: clampU8f(ab*diffTerm + specB*spec*specStrength + (205.0*(1.0-metallic)+ab*metallic)*fresnel*0.35),
			A: 255,
		}, hit
	}

	// Fast Blinn-Phong ndoth^36 specular + cubic Fresnel rim for Colormap & Matte CAD
	s2 := ndoth * ndoth
	s4 := s2 * s2
	s8 := s4 * s4
	s16 := s8 * s8
	spec := s16 * s16 * s4
	oneMinusV := 1.0 - ndotv
	rim := oneMinusV * oneMinusV * oneMinusV
	shade := clamp01(0.20 + 0.13*hemi + 0.54*diff0 + 0.16*diff1 + 0.12*diff2)

	// Case 2: Smooth continuous aerodynamic/RCS scalar colormap (Cp / RCS) x per-pixel Phong
	if tr.smoothScalar && sctx.lut != nil {
		sv := bw0*tr.s0 + bw1*tr.s1 + bw2*tr.s2
		raw := sctx.lut.Sample(sv)
		lit := 0.52 + 0.48*shade
		return color.RGBA{
			R: clampU8f(float32(raw.R)*lit + 48*spec + 18*rim),
			G: clampU8f(float32(raw.G)*lit + 48*spec + 20*rim),
			B: clampU8f(float32(raw.B)*lit + 48*spec + 24*rim),
			A: 255,
		}, false
	}

	// Case 3: Industrial CAD MatCap matte aluminum/titanium with smooth per-pixel Phong
	return color.RGBA{
		R: clampU8f(tr.baseR*shade + 76*spec + 34*rim),
		G: clampU8f(tr.baseG*shade + 80*spec + 40*rim),
		B: clampU8f(tr.baseB*shade + 86*spec + 48*rim),
		A: 255,
	}, false
}

func drawStreamlines(fb *Framebuffer, sl *scene.StreamlineSet, vp camera.Mat4, lut *colormap.LUT) {
	halfW, halfH := float32(fb.Width)*0.5, float32(fb.Height)*0.5
	for li := 0; li < len(sl.Offsets)-1; li++ {
		start := int(sl.Offsets[li])
		end := int(sl.Offsets[li+1])
		for i := start; i < end-1; i++ {
			p0 := i * 3
			p1 := (i + 1) * 3
			c0x, c0y, c0z, c0w := vp.TransformPoint(sl.Points[p0], sl.Points[p0+1], sl.Points[p0+2])
			c1x, c1y, c1z, c1w := vp.TransformPoint(sl.Points[p1], sl.Points[p1+1], sl.Points[p1+2])
			if c0w <= 1e-4 || c1w <= 1e-4 {
				continue
			}
			col := color.RGBA{R: 56, G: 189, B: 248, A: 255}
			if i < len(sl.Scalars) {
				col = lut.Sample(clamp01(sl.Scalars[i]))
			}
			drawLineDepth(fb,
				int((c0x/c0w+1)*halfW), int((1-c0y/c0w)*halfH), c0z/c0w,
				int((c1x/c1w+1)*halfW), int((1-c1y/c1w)*halfH), c1z/c1w,
				col, true)
		}
	}
}

func drawMarkers(fb *Framebuffer, markers []scene.Marker, vp camera.Mat4) {
	halfW, halfH := float32(fb.Width)*0.5, float32(fb.Height)*0.5
	for _, mk := range markers {
		cx, cy, _, cw := vp.TransformPoint(float32(mk.Position.X), float32(mk.Position.Y), float32(mk.Position.Z))
		if cw <= 1e-4 {
			continue
		}
		px := int((cx/cw + 1) * halfW)
		py := int((1 - cy/cw) * halfH)
		col := mk.Color
		if col.A == 0 {
			col = color.RGBA{R: 234, G: 179, B: 8, A: 255}
		}
		const r = 5
		for dy := -r; dy <= r; dy++ {
			for dx := -r; dx <= r; dx++ {
				if dx*dx+dy*dy > r*r {
					continue
				}
				x, y := px+dx, py+dy
				if x < 0 || y < 0 || x >= fb.Width || y >= fb.Height {
					continue
				}
				c := col
				if mk.Kind == scene.MarkerCG && ((dx >= 0 && dy < 0) || (dx < 0 && dy >= 0)) {
					c = color.RGBA{R: 15, G: 18, B: 22, A: 255} // Standard aerospace CG quadrant symbol
				}
				fb.Image.SetRGBA(x, y, c)
			}
		}
	}
}

func drawTriad(fb *Framebuffer, cam camera.State) {
	if fb.Width < 80 || fb.Height < 80 {
		return
	}
	r, u, _ := cam.Basis()
	ox, oy := 36, fb.Height-36
	const L = 24.0
	axes := [3]struct {
		v   [3]float64
		col color.RGBA
	}{
		{[3]float64{1, 0, 0}, color.RGBA{R: 224, G: 82, B: 82, A: 255}},  // +X aft
		{[3]float64{0, 1, 0}, color.RGBA{R: 76, G: 185, B: 99, A: 255}},  // +Y right
		{[3]float64{0, 0, 1}, color.RGBA{R: 74, G: 144, B: 226, A: 255}}, // +Z up
	}
	for _, ax := range axes {
		dx := r.X*ax.v[0] + r.Y*ax.v[1] + r.Z*ax.v[2]
		dy := u.X*ax.v[0] + u.Y*ax.v[1] + u.Z*ax.v[2]
		drawLineDepth(fb, ox, oy, 0, ox+int(dx*L), oy-int(dy*L), 0, ax.col, false)
	}
}

func drawGroundGrid(fb *Framebuffer, bb math3d.BBox3, vp camera.Mat4, dark bool) {
	if fb.Width < 64 || fb.Height < 64 || bb.IsEmpty() {
		return
	}
	z := float32(bb.Min.Z - 0.15)
	cx := 0.5 * (bb.Min.X + bb.Max.X)
	cy := 0.5 * (bb.Min.Y + bb.Max.Y)
	span := math.Max(bb.Max.X-bb.Min.X, bb.Max.Y-bb.Min.Y)
	if span < 2.0 {
		span = 2.0
	}
	// Choose clean engineering datum grid spacing (1m, 2m, 5m, 10m, ...)
	rawStep := span / 8.0
	step := 1.0
	switch {
	case rawStep <= 0.75:
		step = 0.5
	case rawStep <= 1.5:
		step = 1.0
	case rawStep <= 3.5:
		step = 2.0
	case rawStep <= 7.5:
		step = 5.0
	default:
		step = 10.0
	}

	halfExt := math.Ceil((span*0.85)/step) * step
	xMin := math.Floor((cx-halfExt)/step) * step
	xMax := math.Ceil((cx+halfExt)/step) * step
	yMin := math.Floor((cy-halfExt)/step) * step
	yMax := math.Ceil((cy+halfExt)/step) * step

	minorCol := color.RGBA{R: 78, G: 96, B: 118, A: 255}
	minorAlpha := float32(0.18)
	axisXCol := color.RGBA{R: 185, G: 92, B: 96, A: 255}
	axisYCol := color.RGBA{R: 86, G: 165, B: 110, A: 255}
	axisAlpha := float32(0.32)
	if !dark {
		minorCol = color.RGBA{R: 115, G: 130, B: 150, A: 255}
		minorAlpha = 0.22
		axisAlpha = 0.36
	}

	halfW, halfH := float32(fb.Width)*0.5, float32(fb.Height)*0.5
	drawSeg3D := func(ax, ay, az, bx, by, bz float32, col color.RGBA, alpha float32) {
		const subs = 8
		for s := 0; s < subs; s++ {
			t0 := float32(s) / float32(subs)
			t1 := float32(s+1) / float32(subs)
			p0x, p0y, p0z := ax+(bx-ax)*t0, ay+(by-ay)*t0, az+(bz-az)*t0
			p1x, p1y, p1z := ax+(bx-ax)*t1, ay+(by-ay)*t1, az+(bz-az)*t1
			c0x, c0y, c0z, c0w := vp.TransformPoint(p0x, p0y, p0z)
			c1x, c1y, c1z, c1w := vp.TransformPoint(p1x, p1y, p1z)
			if c0w <= 1e-4 || c1w <= 1e-4 {
				continue
			}
			drawLineDepthAlpha(fb,
				int((c0x/c0w+1)*halfW), int((1-c0y/c0w)*halfH), c0z/c0w,
				int((c1x/c1w+1)*halfW), int((1-c1y/c1w)*halfH), c1z/c1w,
				col, alpha, true)
		}
	}

	for x := xMin; x <= xMax+1e-6; x += step {
		col, a := minorCol, minorAlpha
		if math.Abs(x) < 1e-4 {
			col, a = axisYCol, axisAlpha
		}
		drawSeg3D(float32(x), float32(yMin), z, float32(x), float32(yMax), z, col, a)
	}
	for y := yMin; y <= yMax+1e-6; y += step {
		col, a := minorCol, minorAlpha
		if math.Abs(y) < 1e-4 {
			col, a = axisXCol, axisAlpha
		}
		drawSeg3D(float32(xMin), float32(y), z, float32(xMax), float32(y), z, col, a)
	}
}

func drawColorbar(fb *Framebuffer, lut *colormap.LUT, minVal, maxVal float32, dark bool) {
	if fb.Width < 100 || fb.Height < 140 {
		return
	}
	barW := 14
	barH := min(220, fb.Height-60)
	x0 := fb.Width - barW - 18
	y0 := (fb.Height - barH) / 2
	border := color.RGBA{R: 60, G: 72, B: 88, A: 255}
	textCol := color.RGBA{R: 214, G: 224, B: 236, A: 255}
	if !dark {
		border = color.RGBA{R: 120, G: 132, B: 148, A: 255}
		textCol = color.RGBA{R: 32, G: 42, B: 56, A: 255}
	}
	for y := 0; y < barH; y++ {
		t := 1.0 - float32(y)/float32(max(barH-1, 1))
		c := lut.Sample(t)
		for x := 0; x < barW; x++ {
			col := c
			if x == 0 || x == barW-1 || y == 0 || y == barH-1 {
				col = border
			}
			fb.Image.SetRGBA(x0+x, y0+y, col)
		}
	}

	// Crisp minimal 3x5 bitmap numeric labels (max, mid, min) right-aligned to the left of the bar
	midVal := 0.5 * (minVal + maxVal)
	labels := [3]struct {
		text string
		y    int
	}{
		{formatScaleVal(maxVal), y0},
		{formatScaleVal(midVal), y0 + barH/2 - 2},
		{formatScaleVal(minVal), y0 + barH - 5},
	}
	for _, lb := range labels {
		drawBitmapTextRight(fb, x0-5, lb.y, lb.text, textCol)
	}
}

func formatScaleVal(v float32) string {
	av := abs32(v)
	switch {
	case av >= 100:
		return fmt.Sprintf("%.0f", v)
	case av >= 10:
		return fmt.Sprintf("%.1f", v)
	default:
		return fmt.Sprintf("%.2f", v)
	}
}

// 3x5 bitmap glyphs (each row is 3 bits MSB-first) for crisp numeric legend labels.
var miniFont3x5 = map[byte][5]uint8{
	'0': {0b111, 0b101, 0b101, 0b101, 0b111},
	'1': {0b010, 0b110, 0b010, 0b010, 0b111},
	'2': {0b111, 0b001, 0b111, 0b100, 0b111},
	'3': {0b111, 0b001, 0b111, 0b001, 0b111},
	'4': {0b101, 0b101, 0b111, 0b001, 0b001},
	'5': {0b111, 0b100, 0b111, 0b001, 0b111},
	'6': {0b111, 0b100, 0b111, 0b101, 0b111},
	'7': {0b111, 0b001, 0b010, 0b010, 0b010},
	'8': {0b111, 0b101, 0b111, 0b101, 0b111},
	'9': {0b111, 0b101, 0b111, 0b001, 0b111},
	'-': {0b000, 0b000, 0b111, 0b000, 0b000},
	'+': {0b000, 0b010, 0b111, 0b010, 0b000},
	'.': {0b000, 0b000, 0b000, 0b000, 0b010},
}

func drawBitmapTextRight(fb *Framebuffer, rightX, topY int, text string, col color.RGBA) {
	if len(text) == 0 {
		return
	}
	totalW := len(text)*4 - 1
	startX := rightX - totalW
	for i := 0; i < len(text); i++ {
		glyph, ok := miniFont3x5[text[i]]
		if !ok {
			continue
		}
		gx := startX + i*4
		for row := 0; row < 5; row++ {
			bits := glyph[row]
			py := topY + row
			if py < 0 || py >= fb.Height {
				continue
			}
			for colIdx := 0; colIdx < 3; colIdx++ {
				if (bits>>(2-colIdx))&1 != 0 {
					px := gx + colIdx
					if px >= 0 && px < fb.Width {
						fb.Image.SetRGBA(px, py, col)
					}
				}
			}
		}
	}
}

func drawLineDepthAlpha(fb *Framebuffer, x0, y0 int, z0 float32, x1, y1 int, z1 float32, col color.RGBA, alpha float32, depthTest bool) {
	dx := absInt(x1 - x0)
	dy := absInt(y1 - y0)
	steps := max(dx, dy)
	if steps == 0 {
		return
	}
	inv := 1.0 - alpha
	pix := fb.Image.Pix
	stride := fb.Image.Stride
	for i := 0; i <= steps; i++ {
		t := float32(i) / float32(steps)
		x := x0 + int(float32(x1-x0)*t+0.5)
		y := y0 + int(float32(y1-y0)*t+0.5)
		if x < 0 || y < 0 || x >= fb.Width || y >= fb.Height {
			continue
		}
		z := z0 + (z1-z0)*t
		if depthTest && z > fb.Depth[y*fb.Width+x]+0.002 {
			continue
		}
		off := y*stride + x*4
		pix[off] = clampU8f(float32(col.R)*alpha + float32(pix[off])*inv)
		pix[off+1] = clampU8f(float32(col.G)*alpha + float32(pix[off+1])*inv)
		pix[off+2] = clampU8f(float32(col.B)*alpha + float32(pix[off+2])*inv)
	}
}

func drawLineDepth(fb *Framebuffer, x0, y0 int, z0 float32, x1, y1 int, z1 float32, col color.RGBA, depthTest bool) {
	dx := absInt(x1 - x0)
	dy := absInt(y1 - y0)
	steps := max(dx, dy)
	if steps == 0 {
		return
	}
	for i := 0; i <= steps; i++ {
		t := float32(i) / float32(steps)
		x := x0 + int(float32(x1-x0)*t+0.5)
		y := y0 + int(float32(y1-y0)*t+0.5)
		if x < 0 || y < 0 || x >= fb.Width || y >= fb.Height {
			continue
		}
		z := z0 + (z1-z0)*t
		if depthTest && z > fb.Depth[y*fb.Width+x]+0.002 {
			continue
		}
		fb.Image.SetRGBA(x, y, col)
	}
}

func abs32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}
func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
func max32(a, b float32) float32 {
	if a > b {
		return a
	}
	return b
}
func min3(a, b, c float32) float32 {
	m := a
	if b < m {
		m = b
	}
	if c < m {
		m = c
	}
	return m
}
func max3(a, b, c float32) float32 {
	m := a
	if b > m {
		m = b
	}
	if c > m {
		m = c
	}
	return m
}
func clamp01(v float32) float32 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}
func clampU8f(v float32) uint8 {
	if v <= 0 {
		return 0
	}
	if v >= 255 {
		return 255
	}
	return uint8(v + 0.5)
}
