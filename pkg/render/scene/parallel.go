package scene

import (
	"math"
	"runtime"
	"sync"
	"sync/atomic"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	gjscene "github.com/NullPunktsystems/Gongjang-core/pkg/render/scene"
)

const panelFlagMask uint32 = 0xFF000000

// resolveWorkerCount clamps a requested worker count against n items and GOMAXPROCS.
// workers <= 0 defaults to runtime.GOMAXPROCS(0); workers == 1 forces sequential execution.
func resolveWorkerCount(n, workers int) int {
	if n <= 1 || workers == 1 {
		return 1
	}
	if workers <= 0 {
		workers = runtime.GOMAXPROCS(0)
	}
	if workers < 1 {
		return 1
	}
	if workers > n {
		return n
	}
	return workers
}

// runIndexedParallel executes fn(0..n-1) across a bounded worker pool using
// atomic dynamic work-stealing so uneven components stay load-balanced.
// Every worker writes only to its own index-addressed slot.
func runIndexedParallel(n, workers int, fn func(i int)) {
	if n <= 0 {
		return
	}
	w := resolveWorkerCount(n, workers)
	if w <= 1 {
		for i := 0; i < n; i++ {
			fn(i)
		}
		return
	}
	var next atomic.Int64
	var wg sync.WaitGroup
	wg.Add(w)
	for g := 0; g < w; g++ {
		go func() {
			defer wg.Done()
			for {
				i := int(next.Add(1) - 1)
				if i >= n {
					return
				}
				fn(i)
			}
		}()
	}
	wg.Wait()
}

type previewCompJob struct {
	compID uint32
	isWing bool
	fuse   model.FuselageSpec
	wing   model.WingSpec
}

type previewCompResult struct {
	mb         *MeshBuffer
	panelCount uint32
	isWing     bool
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
	return est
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
	if f.IsCanopy() || f.OpenLoop {
		return sides * ((nSec-1)*6*fuselageOpenSegs*4 + fuselageOpenSegs*8)
	}
	return sides * ((nSec-1)*6*fuselageClosedSegs*2 + fuselageClosedSegs*16)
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
	if job.isWing {
		estTris = estimateWingTriangles(job.wing)
	} else {
		estTris = estimateFuselageTriangles(job.fuse)
	}
	mb := &MeshBuffer{
		Positions:   make([]float32, 0, estTris*9),
		Normals:     make([]float32, 0, estTris*9),
		Indices:     make([]uint32, 0, estTris*3),
		ComponentID: make([]uint32, 0, estTris),
		PanelID:     make([]uint32, 0, estTris),
		BBox:        math3d.EmptyBBox3(),
	}
	localPanelID := uint32(0)
	var poleRecs []poleFanRecord

	if !job.isWing {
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
	} else {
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
	}

	// Each component owns a unique ComponentID, and ComputeSmoothNormals buckets
	// vertices by (ComponentID, quantized XYZ), so per-component smooth normals
	// and pole overrides are bit-for-bit identical to running them post-merge.
	mb.ComputeBBox()
	gjscene.RecalcSmoothNormals(mb, 0)
	if len(poleRecs) > 0 {
		applyPoleNormalsAndSyncFlat(mb, poleRecs)
	}

	return previewCompResult{
		mb:         mb,
		panelCount: localPanelID,
		isWing:     job.isWing,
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

	jobs := make([]previewCompJob, 0, len(m.Geometry.Fuselages)+len(m.Geometry.Wings))
	compID := uint32(1)
	for _, f := range m.Geometry.Fuselages {
		if skipCompIDs == nil || !skipCompIDs[compID] {
			jobs = append(jobs, previewCompJob{
				compID: compID,
				isWing: false,
				fuse:   f,
			})
		}
		compID++
	}
	for _, w := range m.Geometry.Wings {
		if skipCompIDs == nil || !skipCompIDs[compID] {
			jobs = append(jobs, previewCompJob{
				compID: compID,
				isWing: true,
				wing:   w,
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
	runIndexedParallel(len(jobs), workers, func(i int) {
		results[i] = buildPreviewComponentJob(jobs[i], m.Geometry.Controls, defl)
	})

	// Deterministic sequential merge into exact-sized SoA slices.
	var totalPos, totalIdx, totalTri, totalSmooth int
	for _, res := range results {
		if res.mb == nil || res.mb.TriangleCount() == 0 {
			continue
		}
		totalPos += len(res.mb.Positions)
		totalIdx += len(res.mb.Indices)
		totalTri += res.mb.TriangleCount()
		totalSmooth += len(res.mb.SmoothNormals)
	}

	out := &MeshBuffer{
		RevisionID:    string(m.Revision),
		Positions:     make([]float32, 0, totalPos),
		Normals:       make([]float32, 0, totalPos),
		SmoothNormals: make([][3]float32, 0, totalSmooth),
		Indices:       make([]uint32, 0, totalIdx),
		ComponentID:   make([]uint32, 0, totalTri),
		PanelID:       make([]uint32, 0, totalTri),
		BBox:          math3d.EmptyBBox3(),
	}

	basePanelID := uint32(1)
	vertOffset := uint32(0)
	for _, res := range results {
		cb := res.mb
		if cb != nil && cb.TriangleCount() > 0 {
			out.Positions = append(out.Positions, cb.Positions...)
			out.Normals = append(out.Normals, cb.Normals...)
			out.SmoothNormals = append(out.SmoothNormals, cb.SmoothNormals...)
			out.ComponentID = append(out.ComponentID, cb.ComponentID...)

			for _, idx := range cb.Indices {
				out.Indices = append(out.Indices, idx+vertOffset)
			}
			if res.isWing {
				for _, pid := range cb.PanelID {
					flags := pid & panelFlagMask
					out.PanelID = append(out.PanelID, ((pid+basePanelID)&0xFFFF)|flags)
				}
			} else {
				for _, pid := range cb.PanelID {
					flags := pid & panelFlagMask
					local := pid &^ panelFlagMask
					out.PanelID = append(out.PanelID, (local+basePanelID)|flags)
				}
			}
			if cb.BBox.Min.X <= cb.BBox.Max.X {
				out.BBox.Expand(cb.BBox.Min)
				out.BBox.Expand(cb.BBox.Max)
			}
			vertOffset += uint32(len(cb.Positions) / 3)
		}
		basePanelID += res.panelCount
	}
	return out
}
