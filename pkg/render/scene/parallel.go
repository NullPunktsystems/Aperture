package scene

import (
	"math"
	"sync"
	"unsafe"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/compute"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

const panelFlagMask uint32 = 0xFF000000

func resolveWorkerCount(n, workers int) int {
	return compute.ResolveWorkerCount(n, workers)
}

func runIndexedParallel(n, workers int, fn func(i int)) {
	compute.RunIndexedParallel(n, workers, fn)
}

type previewCompKind uint8

const (
	previewCompFuselage previewCompKind = iota
	previewCompWing
	previewCompNacelle
)

type previewCompJob struct {
	compID  uint32
	kind    previewCompKind
	fuse    model.FuselageSpec
	wing    model.WingSpec
	nacelle model.NacelleSpec
}

type previewCompResult struct {
	positions     []float32
	normals       []float32 // nil when identity-indexed and 1:1 with smoothNormals
	smoothNormals [][3]float32
	indices       []uint32 // nil when identity-indexed (0..nCorners-1)
	panelID       []uint32
	bbox          math3d.BBox3
	compID        uint32
	panelCount    uint32
	isWing        bool
}

type compBuildScratch struct {
	normals []float32
	indices []uint32
	compID  []uint32
}

const compBuildScratchMaxTris = 256 << 10

var compBuildScratchPool = sync.Pool{
	New: func() any {
		return &compBuildScratch{}
	},
}

func getCompBuildScratch(estTris int) *compBuildScratch {
	sc := compBuildScratchPool.Get().(*compBuildScratch)
	if cap(sc.normals) < estTris*9 {
		sc.normals = make([]float32, 0, estTris*9)
	} else {
		sc.normals = sc.normals[:0]
	}
	if cap(sc.indices) < estTris*3 {
		sc.indices = make([]uint32, 0, estTris*3)
	} else {
		sc.indices = sc.indices[:0]
	}
	if cap(sc.compID) < estTris {
		sc.compID = make([]uint32, 0, estTris)
	} else {
		sc.compID = sc.compID[:0]
	}
	return sc
}

func putCompBuildScratch(sc *compBuildScratch) {
	if cap(sc.compID) <= compBuildScratchMaxTris && cap(sc.normals) <= compBuildScratchMaxTris*9 {
		sc.normals = sc.normals[:0]
		sc.indices = sc.indices[:0]
		sc.compID = sc.compID[:0]
		compBuildScratchPool.Put(sc)
	}
}

func smoothNormalsAsFloat32(sn [][3]float32) []float32 {
	if len(sn) == 0 || len(sn) > math.MaxInt/3 {
		return nil
	}
	return unsafe.Slice((*float32)(unsafe.Pointer(&sn[0][0])), len(sn)*3)
}

func estimatePreviewMeshTriangles(m *model.AircraftModel) int {
	if m == nil {
		return 0
	}
	est := 0
	for _, f := range m.Geometry.Fuselages {
		est += estimateFuselageTriangles(f)
	}
	for _, w := range m.Geometry.Wings {
		est += estimateWingTriangles(w)
	}
	for _, n := range m.Geometry.Nacelles {
		est += estimateNacelleTriangles(n)
	}
	return est
}

func estimateNacelleTriangles(n model.NacelleSpec) int {
	sides := 1
	if n.Symmetric && math.Abs(n.OriginCAD.Y) > 1e-4 {
		sides = 2
	}
	return sides * 16384
}

func estimateFuselageTriangles(f model.FuselageSpec) int {
	nSec := len(f.Sections)
	if nSec < 2 {
		return 0
	}
	sides := 1
	if f.Symmetric && math.Abs(f.OriginCAD.Y) > 1e-4 {
		sides = 2
	}
	if f.IsCanopy() {
		return 0
	}
	if f.OpenLoop {
		return sides * ((nSec-1)*10*fuselageOpenSegs*4 + fuselageOpenSegs*8)
	}
	wallMult := 2
	if f.OpenNose || f.OpenAft {
		wallMult = 4
	}
	return sides * ((nSec-1)*9*fuselageClosedSegs*wallMult + fuselageClosedSegs*16)
}

func estimateWingTriangles(w model.WingSpec) int {
	nSec := len(w.Sections)
	if nSec < 2 {
		return 0
	}
	sides := 1
	if w.RadialCount >= 2 {
		sides = w.RadialCount
	} else if w.Symmetric {
		sides = 2
	}
	return sides * ((nSec*wingSpanSubdivs+8)*wingAirfoilChordPts*4 + 2400)
}

func buildPreviewComponentJob(
	job previewCompJob,
	controls []model.ControlSurfaceSpec,
	defl ControlDeflections,
) previewCompResult {
	var estTris int
	switch job.kind {
	case previewCompWing:
		estTris = estimateWingTriangles(job.wing)
	case previewCompNacelle:
		estTris = estimateNacelleTriangles(job.nacelle)
	default:
		estTris = estimateFuselageTriangles(job.fuse)
	}
	sc := getCompBuildScratch(estTris)
	mb := &MeshBuffer{
		Positions:   make([]float32, 0, estTris*9),
		Normals:     sc.normals,
		Indices:     sc.indices,
		ComponentID: sc.compID,
		PanelID:     make([]uint32, 0, estTris),
		BBox:        math3d.EmptyBBox3(),
	}
	localPanelID := uint32(0)
	var poleRecs []poleFanRecord

	switch job.kind {
	case previewCompFuselage:
		f := job.fuse
		appendOneFuse := func(fs model.FuselageSpec) {
			startTri := mb.TriangleCount()
			startPole := len(poleRecs)
			appendFuselageWithPoleRecs(mb, fs, job.compID, &localPanelID, &poleRecs)
			if fs.RotationDeg.X != 0 || fs.RotationDeg.Y != 0 || fs.RotationDeg.Z != 0 {
				pivot := fs.OriginCAD
				if len(fs.Sections) >= 2 {
					cx := 0.5 * (fs.Sections[0].StationX + fs.Sections[len(fs.Sections)-1].StationX)
					cz := 0.5 * (fs.Sections[0].CenterZ + fs.Sections[len(fs.Sections)-1].CenterZ)
					pivot = math3d.Vec3{X: fs.OriginCAD.X + cx, Y: fs.OriginCAD.Y, Z: fs.OriginCAD.Z + cz}
				}
				rotateMeshRangeAbout(mb, startTri, mb.TriangleCount(), pivot, fs.RotationDeg, false)
				for r := startPole; r < len(poleRecs); r++ {
					poleRecs[r].axialDir = model.RotatePointEulerDeg(poleRecs[r].axialDir, fs.RotationDeg).Normalized()
				}
			}
		}
		appendOneFuse(f)
		if f.Symmetric && math.Abs(f.OriginCAD.Y) > 1e-4 {
			mir := f
			mir.Symmetric = false
			mir.OriginCAD = math3d.Vec3{X: f.OriginCAD.X, Y: -f.OriginCAD.Y, Z: f.OriginCAD.Z}
			mir.RotationDeg = math3d.Vec3{X: -f.RotationDeg.X, Y: f.RotationDeg.Y, Z: -f.RotationDeg.Z}
			appendOneFuse(mir)
		}
	case previewCompWing:
		w := job.wing
		if w.RadialCount >= 2 {
			wSingle := w
			wSingle.Symmetric = false
			radialPivot := math3d.Vec3{X: w.OriginCAD.X, Y: 0, Z: 0}
			for k := 0; k < w.RadialCount; k++ {
				startTri := mb.TriangleCount()
				appendWingWithControls(mb, wSingle, controls, job.compID, &localPanelID, defl)
				if w.RotationDeg.X != 0 || w.RotationDeg.Y != 0 || w.RotationDeg.Z != 0 {
					rotateMeshRangeAbout(mb, startTri, mb.TriangleCount(), w.OriginCAD, w.RotationDeg, false)
				}
				if k > 0 {
					rollDeg := float64(k) * 360.0 / float64(w.RadialCount)
					rotateMeshRangeAbout(mb, startTri, mb.TriangleCount(), radialPivot, math3d.Vec3{X: rollDeg}, false)
				}
			}
		} else {
			startTri := mb.TriangleCount()
			appendWingWithControls(mb, w, controls, job.compID, &localPanelID, defl)
			if w.RotationDeg.X != 0 || w.RotationDeg.Y != 0 || w.RotationDeg.Z != 0 {
				rotateMeshRangeAbout(mb, startTri, mb.TriangleCount(), w.OriginCAD, w.RotationDeg, w.Symmetric)
			}
		}
	case previewCompNacelle:
		appendNacelleWithPoleRecs(mb, job.nacelle, job.compID, &localPanelID, &poleRecs)
	}

	// Each component owns a unique ComponentID, and ComputeSmoothNormals buckets
	// vertices by (ComponentID, quantized XYZ), so per-component smooth normals
	// and pole overrides are bit-for-bit identical to running them post-merge.
	nCorners := mb.TriangleCount() * 3
	isIdentity := len(mb.Indices) == nCorners && len(mb.Positions) == nCorners*3
	if isIdentity {
		for j := 0; j < nCorners; j++ {
			if mb.Indices[j] != uint32(j) {
				isIdentity = false
				break
			}
		}
	}

	var savedNormals []float32
	var savedIndices []uint32
	if isIdentity && len(poleRecs) == 0 {
		recalcSmoothNormalsFastSerialNoFlatWithBBox(mb, 0)
		sc.normals = mb.Normals
		sc.indices = mb.Indices
		sc.compID = mb.ComponentID
		putCompBuildScratch(sc)
	} else {
		mb.ComputeBBox()
		recalcSmoothNormalsFastSerial(mb, 0)
		if len(poleRecs) > 0 {
			applyPoleNormalsAndSyncFlat(mb, poleRecs)
		}
		savedNormals = make([]float32, len(mb.Normals))
		copy(savedNormals, mb.Normals)
		if !isIdentity {
			savedIndices = make([]uint32, len(mb.Indices))
			copy(savedIndices, mb.Indices)
		}
		sc.normals = mb.Normals
		sc.indices = mb.Indices
		sc.compID = mb.ComponentID
		putCompBuildScratch(sc)
	}

	return previewCompResult{
		positions:     mb.Positions,
		normals:       savedNormals,
		smoothNormals: mb.SmoothNormals,
		indices:       savedIndices,
		panelID:       mb.PanelID,
		bbox:          mb.BBox,
		compID:        job.compID,
		panelCount:    localPanelID,
		isWing:        job.kind == previewCompWing,
	}
}

// BuildAircraftPreviewMeshWithWorkers constructs a 3D CAD preview mesh while
// skipping any 1-based ComponentID in skipCompIDs and parallelizing per-component
// lofting, smooth-normal computation, and pole-normal sync across workers goroutines
// (workers <= 0 uses runtime.GOMAXPROCS(0); workers == 1 runs sequentially).
// Output is strictly deterministic and bit-for-bit identical regardless of workers.
func BuildAircraftPreviewMeshWithWorkers(
	m *model.AircraftModel,
	defl ControlDeflections,
	skipCompIDs map[uint32]bool,
	workers int,
) *MeshBuffer {
	if m == nil {
		return &MeshBuffer{BBox: math3d.EmptyBBox3()}
	}

	jobs := make([]previewCompJob, 0, len(m.Geometry.Fuselages)+len(m.Geometry.Wings)+len(m.Geometry.Nacelles))
	compID := uint32(1)
	for _, f := range m.Geometry.Fuselages {
		if !f.IsCanopy() && (skipCompIDs == nil || !skipCompIDs[compID]) {
			jobs = append(jobs, previewCompJob{
				compID: compID,
				kind:   previewCompFuselage,
				fuse:   f,
			})
		}
		compID++
	}
	for _, w := range m.Geometry.Wings {
		if skipCompIDs == nil || !skipCompIDs[compID] {
			jobs = append(jobs, previewCompJob{
				compID: compID,
				kind:   previewCompWing,
				wing:   w,
			})
		}
		compID++
	}
	for _, n := range m.Geometry.Nacelles {
		if skipCompIDs == nil || !skipCompIDs[compID] {
			jobs = append(jobs, previewCompJob{
				compID:  compID,
				kind:    previewCompNacelle,
				nacelle: n,
			})
		}
		compID++
	}
	if len(jobs) == 0 {
		return &MeshBuffer{
			RevisionID: string(m.Revision),
			BBox:       math3d.EmptyBBox3(),
		}
	}

	results := make([]previewCompResult, len(jobs))
	missIdx := make([]int, 0, len(jobs))
	missKeys := make([]compHash128, 0, len(jobs))
	for i := range jobs {
		key := hashPreviewComponentJob(jobs[i], m.Geometry.Controls, defl)
		if cached, ok := globalPreviewCompCache.get(key); ok {
			results[i] = cached
		} else {
			missIdx = append(missIdx, i)
			missKeys = append(missKeys, key)
		}
	}
	if len(missIdx) == 1 {
		i := missIdx[0]
		res := buildPreviewComponentJob(jobs[i], m.Geometry.Controls, defl)
		results[i] = res
		globalPreviewCompCache.put(missKeys[0], res)
	} else if len(missIdx) > 1 {
		runIndexedParallel(len(missIdx), workers, func(k int) {
			i := missIdx[k]
			res := buildPreviewComponentJob(jobs[i], m.Geometry.Controls, defl)
			results[i] = res
			globalPreviewCompCache.put(missKeys[k], res)
		})
	}

	// Deterministic parallel merge into exact-sized SoA slices via precomputed offsets.
	type mergeOffset struct {
		posOff      int
		idxOff      int
		triOff      int
		smOff       int
		vertOffset  uint32
		basePanelID uint32
	}
	offsets := make([]mergeOffset, len(results))
	var totalPos, totalIdx, totalTri, totalSmooth int
	basePanelID := uint32(1)
	vertOffset := uint32(0)
	allNormalsFromSmooth := true
	for i, res := range results {
		offsets[i] = mergeOffset{
			posOff:      totalPos,
			idxOff:      totalIdx,
			triOff:      totalTri,
			smOff:       totalSmooth,
			vertOffset:  vertOffset,
			basePanelID: basePanelID,
		}
		if nTri := len(res.panelID); nTri > 0 {
			if res.normals != nil || len(res.positions) != len(res.smoothNormals)*3 {
				allNormalsFromSmooth = false
			}
			totalPos += len(res.positions)
			totalIdx += nTri * 3
			totalTri += nTri
			totalSmooth += len(res.smoothNormals)
			vertOffset += uint32(len(res.positions) / 3)
		}
		basePanelID += res.panelCount
	}

	smoothOut := make([][3]float32, totalSmooth)
	var normalsOut []float32
	if allNormalsFromSmooth && totalPos == totalSmooth*3 {
		normalsOut = smoothNormalsAsFloat32(smoothOut)
	} else {
		normalsOut = make([]float32, totalPos)
	}

	out := &MeshBuffer{
		RevisionID:    string(m.Revision),
		Positions:     make([]float32, totalPos),
		Normals:       normalsOut,
		SmoothNormals: smoothOut,
		Indices:       make([]uint32, totalIdx),
		ComponentID:   make([]uint32, totalTri),
		PanelID:       make([]uint32, totalTri),
		BBox:          math3d.EmptyBBox3(),
	}

	copyOne := func(i int) {
		res := results[i]
		nTri := len(res.panelID)
		if nTri == 0 {
			return
		}
		off := offsets[i]
		copy(out.Positions[off.posOff:], res.positions)
		copy(out.SmoothNormals[off.smOff:], res.smoothNormals)
		if !allNormalsFromSmooth {
			dstNorm := out.Normals[off.posOff : off.posOff+len(res.positions)]
			if res.normals != nil {
				copy(dstNorm, res.normals)
			} else {
				copy(dstNorm, smoothNormalsAsFloat32(res.smoothNormals))
			}
		}

		dstComp := out.ComponentID[off.triOff : off.triOff+nTri]
		cid := res.compID
		j := 0
		for ; j+3 < nTri; j += 4 {
			dstComp[j] = cid
			dstComp[j+1] = cid
			dstComp[j+2] = cid
			dstComp[j+3] = cid
		}
		for ; j < nTri; j++ {
			dstComp[j] = cid
		}

		nIdx := nTri * 3
		dstIdx := out.Indices[off.idxOff : off.idxOff+nIdx]
		vo := off.vertOffset
		if res.indices != nil {
			if vo == 0 {
				copy(dstIdx, res.indices)
			} else {
				for k, idx := range res.indices {
					dstIdx[k] = idx + vo
				}
			}
		} else {
			k := 0
			for ; k+3 < nIdx; k += 4 {
				base := vo + uint32(k)
				dstIdx[k] = base
				dstIdx[k+1] = base + 1
				dstIdx[k+2] = base + 2
				dstIdx[k+3] = base + 3
			}
			for ; k < nIdx; k++ {
				dstIdx[k] = vo + uint32(k)
			}
		}

		dstPID := out.PanelID[off.triOff : off.triOff+nTri]
		bp := off.basePanelID
		if res.isWing {
			for j, pid := range res.panelID {
				flags := pid & panelFlagMask
				dstPID[j] = ((pid + bp) & 0xFFFF) | flags
			}
		} else {
			for j, pid := range res.panelID {
				flags := pid & panelFlagMask
				local := pid &^ panelFlagMask
				dstPID[j] = (local + bp) | flags
			}
		}
	}

	if len(results) > 1 && totalTri >= 8192 {
		runIndexedParallel(len(results), workers, copyOne)
	} else {
		for i := range results {
			copyOne(i)
		}
	}

	for _, res := range results {
		if len(res.panelID) > 0 && res.bbox.Min.X <= res.bbox.Max.X {
			out.BBox.Expand(res.bbox.Min)
			out.BBox.Expand(res.bbox.Max)
		}
	}
	return out
}
