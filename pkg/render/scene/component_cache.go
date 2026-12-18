package scene

import (
	"math"
	"sync"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

const (
	fnvOffset64A uint64 = 14695981039346656037
	fnvPrime64A  uint64 = 1099511628211
	fnvOffset64B uint64 = 0x9e3779b97f4a7c15
	fnvPrime64B  uint64 = 0xbf58476d1ce4e5b9

	previewCompCacheCap      = 256
	previewCompCacheMaxBytes = 48 << 20
	previewCompMaxEntryBytes = 24 << 20
)

type compHash128 [2]uint64

type compHasher struct {
	h1 uint64
	h2 uint64
}

func newCompHasher(tag uint64) compHasher {
	h := compHasher{h1: fnvOffset64A, h2: fnvOffset64B}
	h.u64(tag)
	return h
}

func (h *compHasher) u64(v uint64) {
	h.h1 ^= v
	h.h1 *= fnvPrime64A
	h.h2 ^= v + 0x9e3779b97f4a7c15 + (h.h2 << 6) + (h.h2 >> 2)
	h.h2 *= fnvPrime64B
}

func (h *compHasher) u32(v uint32) {
	h.u64(uint64(v))
}

func (h *compHasher) boolVal(b bool) {
	if b {
		h.u64(1)
	} else {
		h.u64(0)
	}
}

func (h *compHasher) f64(v float64) {
	if math.IsNaN(v) {
		h.u64(0x7ff8000000000001)
		return
	}
	if v == 0 {
		h.u64(0)
		return
	}
	h.u64(math.Float64bits(v))
}

func (h *compHasher) str(s string) {
	h.u64(uint64(len(s)))
	for i := 0; i < len(s); i++ {
		h.h1 ^= uint64(s[i])
		h.h1 *= fnvPrime64A
		h.h2 ^= uint64(s[i]) + uint64(i)*31
		h.h2 *= fnvPrime64B
	}
}

func (h *compHasher) vec3(v math3d.Vec3) {
	h.f64(v.X)
	h.f64(v.Y)
	h.f64(v.Z)
}

func (h *compHasher) sum() compHash128 {
	return compHash128{h.h1, h.h2}
}

func (h *compHasher) hashAirfoil(a model.AirfoilSpec) {
	h.str(a.Type)
	h.str(a.Code)
	h.str(a.FileRef)
	h.u64(uint64(len(a.UpperCST)))
	for _, v := range a.UpperCST {
		h.f64(v)
	}
	h.u64(uint64(len(a.LowerCST)))
	for _, v := range a.LowerCST {
		h.f64(v)
	}
	h.f64(a.ThickMax)
	h.f64(a.TEGap)
}

func hashPreviewComponentJob(
	job previewCompJob,
	controls []model.ControlSurfaceSpec,
	defl ControlDeflections,
) compHash128 {
	h := newCompHasher(uint64(job.kind)<<32 | uint64(job.compID))
	switch job.kind {
	case previewCompFuselage:
		f := job.fuse
		h.str(f.ID)
		h.str(f.Name)
		h.str(f.Role)
		h.boolVal(f.Symmetric)
		h.str(f.NoseconeLaw)
		h.f64(f.NoseconeLengthM)
		h.f64(f.NoseconeBaseDiaM)
		h.vec3(f.OriginCAD)
		h.vec3(f.RotationDeg)
		h.boolVal(f.OpenLoop)
		h.f64(f.OpenArcStartDeg)
		h.f64(f.OpenArcEndDeg)
		h.f64(f.ShellThicknessM)
		h.f64(f.SkinThicknessMM)
		h.boolVal(f.OpenAft)
		h.boolVal(f.OpenNose)
		h.str(f.FrontCapType)
		h.str(f.RearCapType)
		h.f64(f.FrontCapLenM)
		h.f64(f.RearCapLenM)
		h.u64(uint64(len(f.Sections)))
		for _, s := range f.Sections {
			h.f64(s.StationX)
			h.f64(s.CenterZ)
			h.f64(s.OffsetY)
			h.f64(s.RotateDeg)
			h.f64(s.Width)
			h.f64(s.Height)
			h.str(s.Shape)
			h.f64(s.ExpTop)
			h.f64(s.ExpBot)
			h.str(s.PanelMaterial)
			h.boolVal(s.OpenLoop)
			h.f64(s.OpenArcStartDeg)
			h.f64(s.OpenArcEndDeg)
			h.u64(uint64(len(s.ContourYZ)))
			for _, pt := range s.ContourYZ {
				h.f64(pt[0])
				h.f64(pt[1])
			}
		}

	case previewCompWing:
		w := job.wing
		h.str(w.ID)
		h.str(w.Name)
		h.str(w.Role)
		h.boolVal(w.Symmetric)
		h.u64(uint64(w.RadialCount))
		h.vec3(w.OriginCAD)
		h.vec3(w.RotationDeg)
		h.f64(w.Incidence)
		h.f64(w.SkinThicknessMM)
		h.boolVal(w.FuelTank)
		h.boolVal(w.ControlResponses.LeadingEdge)
		h.boolVal(w.ControlResponses.TrailingEdge)
		h.f64(w.ControlResponses.Pitch)
		h.f64(w.ControlResponses.Roll)
		h.f64(w.ControlResponses.Yaw)
		h.f64(w.ControlResponses.Flap)
		h.f64(w.ControlResponses.Airbrake)
		h.u64(uint64(len(w.Sections)))
		for _, s := range w.Sections {
			h.f64(s.SpanY)
			h.f64(s.Chord)
			h.f64(s.SweepRad)
			h.f64(s.Dihedral)
			h.f64(s.TwistRad)
			h.hashAirfoil(s.Airfoil)
			h.f64(s.SweepFrac)
			h.vec3(s.OffsetCAD)
		}
		// Include control surfaces and deflections since wing meshing cuts/rotates them.
		h.u64(uint64(len(controls)))
		for _, c := range controls {
			h.str(c.ID)
			h.str(c.ParentID)
			h.str(c.Type)
			h.str(string(c.Slot))
			h.f64(c.EtaIn)
			h.f64(c.EtaOut)
			h.f64(c.HingeFracIn)
			h.f64(c.HingeFracOut)
			h.f64(c.MinDeflRad)
			h.f64(c.MaxDeflRad)
			h.boolVal(c.Symmetric)
			h.boolVal(c.AntiSym)
		}
		h.f64(defl.FlapDeg)
		h.f64(defl.SlatDeg)
		h.f64(defl.AileronDeg)
		h.f64(defl.ElevatorDeg)
		h.f64(defl.RudderDeg)
		h.f64(defl.SpeedbrakeDeg)
		h.str(defl.SelectedControlID)

	case previewCompNacelle:
		n := job.nacelle
		h.str(n.ID)
		h.str(n.Name)
		h.vec3(n.OriginCAD)
		h.vec3(n.RotationDeg)
		h.f64(n.Length)
		h.f64(n.InletDia)
		h.f64(n.MaxDia)
		h.f64(n.ExitDia)
		h.str(n.InletType)
		h.str(n.NozzleType)
		h.boolVal(n.Symmetric)
		h.f64(n.ShellThicknessM)
		h.f64(n.SkinThicknessMM)
	}
	return h.sum()
}

type previewCompCache struct {
	mu         sync.RWMutex
	entries    map[compHash128]previewCompResult
	entryBytes map[compHash128]int
	totalBytes int
	ring       [previewCompCacheCap]compHash128
	ringPos    int
	ringTail   int
	count      int
}

var globalPreviewCompCache = &previewCompCache{
	entries:    make(map[compHash128]previewCompResult, previewCompCacheCap),
	entryBytes: make(map[compHash128]int, previewCompCacheCap),
}

func estimatePreviewResultBytes(v previewCompResult) int {
	if v.mb == nil {
		return 0
	}
	return len(v.mb.Positions)*4 + len(v.mb.Normals)*4 + len(v.mb.SmoothNormals)*12 +
		len(v.mb.Indices)*4 + len(v.mb.ComponentID)*4 + len(v.mb.PanelID)*4
}

func (c *previewCompCache) get(k compHash128) (previewCompResult, bool) {
	c.mu.RLock()
	v, ok := c.entries[k]
	c.mu.RUnlock()
	return v, ok
}

func (c *previewCompCache) evictOldestLocked() {
	if c.count == 0 {
		return
	}
	oldKey := c.ring[c.ringTail]
	c.ringTail = (c.ringTail + 1) % previewCompCacheCap
	c.count--
	if sz, ok := c.entryBytes[oldKey]; ok {
		c.totalBytes -= sz
		delete(c.entryBytes, oldKey)
	}
	delete(c.entries, oldKey)
}

func (c *previewCompCache) put(k compHash128, v previewCompResult) {
	sz := estimatePreviewResultBytes(v)
	if sz > previewCompMaxEntryBytes {
		return
	}
	c.mu.Lock()
	if oldSz, exists := c.entryBytes[k]; exists {
		c.totalBytes += sz - oldSz
		c.entryBytes[k] = sz
		c.entries[k] = v
		for c.totalBytes > previewCompCacheMaxBytes && c.count > 1 {
			c.evictOldestLocked()
		}
		c.mu.Unlock()
		return
	}
	for (c.count >= previewCompCacheCap || c.totalBytes+sz > previewCompCacheMaxBytes) && c.count > 0 {
		c.evictOldestLocked()
	}
	c.ring[c.ringPos] = k
	c.ringPos = (c.ringPos + 1) % previewCompCacheCap
	c.count++
	c.entries[k] = v
	c.entryBytes[k] = sz
	c.totalBytes += sz
	c.mu.Unlock()
}

// ResetPreviewComponentCache clears the per-component preview mesh cache.
func ResetPreviewComponentCache() {
	globalPreviewCompCache.mu.Lock()
	clear(globalPreviewCompCache.entries)
	clear(globalPreviewCompCache.entryBytes)
	globalPreviewCompCache.totalBytes = 0
	globalPreviewCompCache.ringPos = 0
	globalPreviewCompCache.ringTail = 0
	globalPreviewCompCache.count = 0
	globalPreviewCompCache.mu.Unlock()
}
