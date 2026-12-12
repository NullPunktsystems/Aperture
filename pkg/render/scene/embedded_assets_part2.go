package scene

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	gjscene "github.com/NullPunktsystems/Gongjang-core/pkg/render/scene"
	"image/color"
	"io"
	"math"
	"strings"
)

func parseEmbeddedOBJGzip(name string, gzData []byte) (*parsedEmbeddedAsset, error) {
	gzr, err := gzip.NewReader(bytes.NewReader(gzData))
	if err != nil {
		return nil, fmt.Errorf("gzip reader: %w", err)
	}
	defer gzr.Close()

	// Pre-size decompression buffer (~5x gzip ratio) to avoid io.ReadAll doubling.
	estRaw := len(gzData)*5 + 4096
	if estRaw > maxImportedFileBytes+1 {
		estRaw = maxImportedFileBytes + 1
	}
	var rawBuf bytes.Buffer
	rawBuf.Grow(estRaw)
	if _, err := io.Copy(&rawBuf, io.LimitReader(gzr, maxImportedFileBytes+1)); err != nil {
		return nil, fmt.Errorf("decompress: %w", err)
	}
	raw := rawBuf.Bytes()
	if int64(len(raw)) > maxImportedFileBytes {
		return nil, fmt.Errorf("decompressed asset exceeds %d bytes", maxImportedFileBytes)
	}

	estVerts := len(raw) / 64
	if estVerts < 256 {
		estVerts = 256
	}
	verts := make([]math3d.Vec3, 0, estVerts)
	groupIndex := map[string]int{}
	groups := make([]parsedRoleGroup, 0, 8)
	curRole := "hw_generic"

	ensureGroup := func(role string) int {
		if idx, ok := groupIndex[role]; ok {
			return idx
		}
		idx := len(groups)
		groupIndex[role] = idx
		groups = append(groups, parsedRoleGroup{
			role: role,
			tris: make([][3]uint32, 0, 256),
		})
		return idx
	}

	bboxMin := math3d.Vec3{X: math.Inf(1), Y: math.Inf(1), Z: math.Inf(1)}
	bboxMax := math3d.Vec3{X: math.Inf(-1), Y: math.Inf(-1), Z: math.Inf(-1)}
	totalTris := 0
	faceIdx := make([]uint32, 0, 8)

	rem := raw
	for len(rem) > 0 {
		var line []byte
		if nl := bytes.IndexByte(rem, '\n'); nl >= 0 {
			line = rem[:nl]
			rem = rem[nl+1:]
		} else {
			line = rem
			rem = nil
		}
		line = trimASCIIBytes(line)
		if len(line) < 2 || line[0] == '#' {
			continue
		}

		switch {
		case line[0] == 'v' && line[1] == ' ':
			t0, r := nextASCIIToken(line[2:])
			t1, r := nextASCIIToken(r)
			t2, _ := nextASCIIToken(r)
			if len(t0) == 0 || len(t1) == 0 || len(t2) == 0 {
				continue
			}
			x, errX := parseFloatFastBytes(t0)
			y, errY := parseFloatFastBytes(t1)
			z, errZ := parseFloatFastBytes(t2)
			if errX != nil || errY != nil || errZ != nil {
				continue
			}
			v := math3d.Vec3{X: x, Y: y, Z: z}
			if !isFiniteVec3(v) {
				return nil, errNonFiniteVertex
			}
			if len(verts) >= maxImportedVertices {
				return nil, errVertexCap
			}
			verts = append(verts, v)
			if v.X < bboxMin.X {
				bboxMin.X = v.X
			}
			if v.Y < bboxMin.Y {
				bboxMin.Y = v.Y
			}
			if v.Z < bboxMin.Z {
				bboxMin.Z = v.Z
			}
			if v.X > bboxMax.X {
				bboxMax.X = v.X
			}
			if v.Y > bboxMax.Y {
				bboxMax.Y = v.Y
			}
			if v.Z > bboxMax.Z {
				bboxMax.Z = v.Z
			}

		case (line[0] == 'o' || line[0] == 'g') && line[1] == ' ':
			roleBytes := trimASCIIBytes(line[2:])
			if len(roleBytes) > 0 {
				curRole = string(roleBytes)
				ensureGroup(curRole)
			}

		case line[0] == 'f' && line[1] == ' ':
			faceIdx = faceIdx[:0]
			r := line[2:]
			valid := true
			for len(r) > 0 {
				var tok []byte
				tok, r = nextASCIIToken(r)
				if len(tok) == 0 {
					break
				}
				if slash := bytes.IndexByte(tok, '/'); slash >= 0 {
					tok = tok[:slash]
				}
				rawIdx, ok := parseIntBytes(tok)
				if !ok || rawIdx == 0 {
					valid = false
					break
				}
				var vi int
				if rawIdx > 0 {
					vi = rawIdx - 1
				} else {
					vi = len(verts) + rawIdx
				}
				if vi < 0 || vi >= len(verts) {
					valid = false
					break
				}
				faceIdx = append(faceIdx, uint32(vi))
			}
			if !valid || len(faceIdx) < 3 {
				continue
			}

			gi := ensureGroup(curRole)
			for k := 1; k+1 < len(faceIdx); k++ {
				if totalTris >= maxImportedTriangles {
					return nil, errTriangleCap
				}
				groups[gi].tris = append(groups[gi].tris, [3]uint32{
					faceIdx[0],
					faceIdx[k],
					faceIdx[k+1],
				})
				totalTris++
			}
		}
	}
	if len(verts) == 0 || totalTris == 0 {
		return nil, errEmptyMesh
	}

	// Precompute centered local float32 vertices and per-group auto-smooth normals
	// once at load time so warm instancing only applies the 3x3 linear transform.
	rawCenter := math3d.Vec3{
		X: 0.5 * (bboxMin.X + bboxMax.X),
		Y: 0.5 * (bboxMin.Y + bboxMax.Y),
		Z: 0.5 * (bboxMin.Z + bboxMax.Z),
	}
	centeredVerts := make([][3]float32, len(verts))
	for i, v := range verts {
		centeredVerts[i] = [3]float32{
			float32(v.X - rawCenter.X),
			float32(v.Y - rawCenter.Y),
			float32(v.Z - rawCenter.Z),
		}
	}
	for gi := range groups {
		precomputeRoleGroupSmoothNormals(centeredVerts, &groups[gi])
	}

	return &parsedEmbeddedAsset{
		name:            name,
		verts:           verts,
		centeredVerts:   centeredVerts,
		groups:          groups,
		bboxMin:         bboxMin,
		bboxMax:         bboxMax,
		totalTris:       totalTris,
		compressedBytes: len(gzData),
	}, nil
}

func precomputeRoleGroupSmoothNormals(centeredVerts [][3]float32, g *parsedRoleGroup) {
	if len(g.tris) == 0 {
		return
	}
	validTris := make([][3]uint32, 0, len(g.tris))
	positions := make([]float32, 0, len(g.tris)*9)
	indices := make([]uint32, 0, len(g.tris)*3)
	for _, t := range g.tris {
		a, b, c := centeredVerts[t[0]], centeredVerts[t[1]], centeredVerts[t[2]]
		e1x, e1y, e1z := float64(b[0]-a[0]), float64(b[1]-a[1]), float64(b[2]-a[2])
		e2x, e2y, e2z := float64(c[0]-a[0]), float64(c[1]-a[1]), float64(c[2]-a[2])
		nx := e1y*e2z - e1z*e2y
		ny := e1z*e2x - e1x*e2z
		nz := e1x*e2y - e1y*e2x
		if nx*nx+ny*ny+nz*nz < 1e-24 {
			continue
		}
		base := uint32(len(positions) / 3)
		positions = append(positions, a[0], a[1], a[2], b[0], b[1], b[2], c[0], c[1], c[2])
		indices = append(indices, base, base+1, base+2)
		validTris = append(validTris, t)
	}
	g.tris = validTris
	if len(validTris) == 0 {
		return
	}
	tmp := &MeshBuffer{
		Positions: positions,
		Indices:   indices,
	}
	gjscene.RecalcSmoothNormals(tmp, 0)
	g.smoothNormals = tmp.SmoothNormals
}

func computeAxisScale(bmin, bmax, targetSize math3d.Vec3) math3d.Vec3 {
	rawX := math.Max(bmax.X-bmin.X, 1e-6)
	rawY := math.Max(bmax.Y-bmin.Y, 1e-6)
	rawZ := math.Max(bmax.Z-bmin.Z, 1e-6)

	sx := 1.0
	sy := 1.0
	sz := 1.0
	if targetSize.X > 0 && !math.IsNaN(targetSize.X) && !math.IsInf(targetSize.X, 0) {
		sx = targetSize.X / rawX
	}
	if targetSize.Y > 0 && !math.IsNaN(targetSize.Y) && !math.IsInf(targetSize.Y, 0) {
		sy = targetSize.Y / rawY
	}
	if targetSize.Z > 0 && !math.IsNaN(targetSize.Z) && !math.IsInf(targetSize.Z, 0) {
		sz = targetSize.Z / rawZ
	}
	return math3d.Vec3{X: sx, Y: sy, Z: sz}
}

type mat3 [9]float64

func eulerRotationMatrix(rotDeg math3d.Vec3) mat3 {
	rx := rotDeg.X * math.Pi / 180.0
	ry := rotDeg.Y * math.Pi / 180.0
	rz := rotDeg.Z * math.Pi / 180.0

	cx, sx := math.Cos(rx), math.Sin(rx)
	cy, sy := math.Cos(ry), math.Sin(ry)
	cz, sz := math.Cos(rz), math.Sin(rz)

	// R = Rz(yaw) * Ry(pitch) * Rx(roll)
	return mat3{
		cz * cy, cz*sy*sx - sz*cx, cz*sy*cx + sz*sx,
		sz * cy, sz*sy*sx + cz*cx, sz*sy*cx - cz*sx,
		-sy, cy * sx, cy * cx,
	}
}

func (m mat3) mulVec(v math3d.Vec3) math3d.Vec3 {
	return math3d.Vec3{
		X: m[0]*v.X + m[1]*v.Y + m[2]*v.Z,
		Y: m[3]*v.X + m[4]*v.Y + m[5]*v.Z,
		Z: m[6]*v.X + m[7]*v.Y + m[8]*v.Z,
	}
}

func buildRoleMeshBufferFast(
	verts [][3]float32,
	g *parsedRoleGroup,
	nMat [9]float32,
	uniformScale bool,
	compID uint32,
	panelID *uint32,
) *MeshBuffer {
	tris := g.tris
	srcNormals := g.smoothNormals
	nTris := len(tris)
	if nTris == 0 {
		return &MeshBuffer{BBox: math3d.EmptyBBox3()}
	}

	positions := make([]float32, nTris*9)
	normals := make([]float32, nTris*9)
	smoothNormals := make([][3]float32, nTris*3)
	indices := make([]uint32, nTris*3)
	compIDs := make([]uint32, nTris)
	panelIDs := make([]uint32, nTris)

	n00, n01, n02 := nMat[0], nMat[1], nMat[2]
	n10, n11, n12 := nMat[3], nMat[4], nMat[5]
	n20, n21, n22 := nMat[6], nMat[7], nMat[8]

	minX, minY, minZ := float32(math.Inf(1)), float32(math.Inf(1)), float32(math.Inf(1))
	maxX, maxY, maxZ := float32(math.Inf(-1)), float32(math.Inf(-1)), float32(math.Inf(-1))
	pid := *panelID

	for ti, t := range tris {
		a, b, c := verts[t[0]], verts[t[1]], verts[t[2]]
		pBase := ti * 9
		positions[pBase] = a[0]
		positions[pBase+1] = a[1]
		positions[pBase+2] = a[2]
		positions[pBase+3] = b[0]
		positions[pBase+4] = b[1]
		positions[pBase+5] = b[2]
		positions[pBase+6] = c[0]
		positions[pBase+7] = c[1]
		positions[pBase+8] = c[2]

		for _, p := range [3][3]float32{a, b, c} {
			if p[0] < minX {
				minX = p[0]
			}
			if p[0] > maxX {
				maxX = p[0]
			}
			if p[1] < minY {
				minY = p[1]
			}
			if p[1] > maxY {
				maxY = p[1]
			}
			if p[2] < minZ {
				minZ = p[2]
			}
			if p[2] > maxZ {
				maxZ = p[2]
			}
		}

		cBase := ti * 3
		indices[cBase] = uint32(cBase)
		indices[cBase+1] = uint32(cBase + 1)
		indices[cBase+2] = uint32(cBase + 2)
		compIDs[ti] = compID
		panelIDs[ti] = pid
		pid++

		for k := range 3 {
			sn := srcNormals[cBase+k]
			nx := n00*sn[0] + n01*sn[1] + n02*sn[2]
			ny := n10*sn[0] + n11*sn[1] + n12*sn[2]
			nz := n20*sn[0] + n21*sn[1] + n22*sn[2]
			if !uniformScale {
				if l := float32(math.Sqrt(float64(nx*nx + ny*ny + nz*nz))); l > 1e-6 {
					invL := 1.0 / l
					nx *= invL
					ny *= invL
					nz *= invL
				}
			}
			smoothNormals[cBase+k] = [3]float32{nx, ny, nz}
			nb := pBase + k*3
			normals[nb] = nx
			normals[nb+1] = ny
			normals[nb+2] = nz
		}
	}
	*panelID = pid

	return &MeshBuffer{
		Positions:     positions,
		Normals:       normals,
		SmoothNormals: smoothNormals,
		Indices:       indices,
		ComponentID:   compIDs,
		PanelID:       panelIDs,
		BBox: math3d.BBox3{
			Min: math3d.Vec3{X: float64(minX), Y: float64(minY), Z: float64(minZ)},
			Max: math3d.Vec3{X: float64(maxX), Y: float64(maxY), Z: float64(maxZ)},
		},
	}
}

func embeddedRoleColor(role string) color.RGBA {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "hw_engine_fan":
		return color.RGBA{R: 196, G: 206, B: 218, A: 255}
	case "hw_engine_core":
		return color.RGBA{R: 84, G: 92, B: 102, A: 255}
	case "hw_engine_cowl":
		return color.RGBA{R: 194, G: 202, B: 212, A: 255}
	case "hw_engine_nozzle":
		return color.RGBA{R: 34, G: 38, B: 44, A: 255}
	case "hw_engine_flameholder":
		return color.RGBA{R: 76, G: 58, B: 48, A: 255}
	case "hw_engine_gearbox":
		return color.RGBA{R: 52, G: 58, B: 68, A: 255}
	case "hw_engine_pipes":
		return color.RGBA{R: 198, G: 158, B: 88, A: 255}
	case "hw_engine_prop":
		return color.RGBA{R: 43, G: 48, B: 56, A: 255}
	case "hw_engine_spinner":
		return color.RGBA{R: 214, G: 222, B: 232, A: 255}
	case "hw_inlet_duct":
		return color.RGBA{R: 118, G: 128, B: 142, A: 255}
	case "hw_intake_lip":
		return color.RGBA{R: 176, G: 186, B: 198, A: 255}
	case "hw_fuel_pipe":
		return color.RGBA{R: 208, G: 168, B: 88, A: 255}
	case "hw_cockpit_tub":
		return color.RGBA{R: 34, G: 38, B: 44, A: 255}
	case "hw_cockpit_seat":
		return color.RGBA{R: 48, G: 52, B: 50, A: 255}
	case "hw_cockpit_harness":
		return color.RGBA{R: 68, G: 66, B: 60, A: 255}
	case "hw_cockpit_handle":
		return color.RGBA{R: 218, G: 178, B: 34, A: 255}
	case "hw_cockpit_hud":
		return color.RGBA{R: 52, G: 178, B: 132, A: 72}
	case "hw_radar_face":
		return color.RGBA{R: 196, G: 154, B: 72, A: 255}
	case "hw_radar_feed":
		return color.RGBA{R: 138, G: 148, B: 162, A: 255}
	case "hw_radar_gimbal":
		return color.RGBA{R: 78, G: 86, B: 98, A: 255}
	case "hw_eots_prism":
		return color.RGBA{R: 58, G: 104, B: 148, A: 185}
	case "hw_eots_lens":
		return color.RGBA{R: 28, G: 38, B: 56, A: 255}
	case "hw_eots_housing":
		return color.RGBA{R: 84, G: 92, B: 102, A: 255}
	case "hw_gear_tire":
		return color.RGBA{R: 32, G: 36, B: 42, A: 255}
	case "hw_gear_strut":
		return color.RGBA{R: 210, G: 218, B: 226, A: 255}
	case "hw_gear_hub":
		return color.RGBA{R: 152, G: 162, B: 174, A: 255}
	case "hw_weapon_body":
		return color.RGBA{R: 186, G: 192, B: 198, A: 255}
	case "hw_weapon_fins":
		return color.RGBA{R: 68, G: 74, B: 84, A: 255}
	case "hw_weapon_nozzle":
		return color.RGBA{R: 52, G: 56, B: 64, A: 255}
	case "hw_weapon_rail":
		return color.RGBA{R: 118, G: 128, B: 140, A: 255}
	case "hw_gun_barrels":
		return color.RGBA{R: 82, G: 90, B: 102, A: 255}
	case "hw_gun_breech":
		return color.RGBA{R: 120, G: 130, B: 142, A: 255}
	case "hw_gun_drum":
		return color.RGBA{R: 168, G: 146, B: 84, A: 255}
	case "hw_fuel_cell":
		return color.RGBA{R: 162, G: 172, B: 182, A: 255}
	case "hw_fuel_pump":
		return color.RGBA{R: 202, G: 156, B: 64, A: 255}
	case "hw_actuator_body":
		return color.RGBA{R: 96, G: 106, B: 120, A: 255}
	case "hw_actuator_piston":
		return color.RGBA{R: 214, G: 222, B: 230, A: 255}
	case "hw_avionics_rack":
		return color.RGBA{R: 68, G: 76, B: 88, A: 255}
	case "hw_avionics_fins":
		return color.RGBA{R: 142, G: 156, B: 170, A: 255}
	case "hw_probe_boom":
		return color.RGBA{R: 184, G: 194, B: 204, A: 255}
	case "hw_probe_drogue":
		return color.RGBA{R: 212, G: 118, B: 46, A: 255}
	case "hw_tailhook_beam":
		return color.RGBA{R: 112, G: 122, B: 136, A: 255}
	case "hw_tailhook_shoe":
		return color.RGBA{R: 212, G: 180, B: 56, A: 255}
	case "hw_speedbrake_panel":
		return color.RGBA{R: 148, G: 160, B: 174, A: 255}
	case "hw_speedbrake_strut":
		return color.RGBA{R: 204, G: 214, B: 224, A: 255}
	default:
		return color.RGBA{R: 156, G: 168, B: 182, A: 255}
	}
}
