package hardware

import (
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// HardwareMesh holds a watertight procedural 3D PanelMesh for a single hardware
// instance along with its X-Ray rendering role and mount metadata.
type HardwareMesh struct {
	ItemID string
	Name   string
	Role   string // hw_engine, hw_duct, hw_fuel, hw_avionics, hw_cockpit, hw_weapons, hw_gear, hw_pylon, hw_clash
	Mount  MountType
	Clash  bool
	Mesh   *mesh.PanelMesh
}

// RoleForItem returns the canonical swrast industrial color-coding role for an item.
func RoleForItem(it HardwareItem, isClash bool) string {
	if isClash {
		return "hw_clash"
	}
	switch it.Category {
	case CategoryEngine:
		return "hw_engine"
	case CategoryInletNozzle:
		return "hw_duct"
	case CategoryFuel:
		return "hw_fuel"
	case CategoryAvionics:
		return "hw_avionics"
	case CategoryCockpit:
		return "hw_cockpit"
	case CategoryWeapons:
		if it.Mount == MountExternal {
			return "hw_pylon"
		}
		return "hw_weapons"
	case CategoryGear:
		return "hw_gear"
	default:
		if it.Mount == MountExternal {
			return "hw_pylon"
		}
		return "hw_avionics"
	}
}

// BuildHardwareMeshes constructs watertight 3D procedural PanelMesh geometry for
// every item in layout, mirrored across Y=0 when Symmetric == true, with role
// tagging and clash highlighting when an item ID is in clashIDs.
func BuildHardwareMeshes(layout *HardwareLayout, clashIDs map[string]bool) []HardwareMesh {
	if layout == nil || len(layout.Items) == 0 {
		return nil
	}
	out := make([]HardwareMesh, 0, len(layout.Items)*2)
	compID := uint32(1000)

	for _, it := range layout.Items {
		isClash := clashIDs != nil && clashIDs[it.ID]
		role := RoleForItem(it, isClash)
		centers := it.InstanceCenters()
		for idx, c := range centers {
			if !isFinite(c.X) || !isFinite(c.Y) || !isFinite(c.Z) {
				continue
			}
			signY := 1.0
			if idx == 1 {
				signY = -1.0
			}
			pm := buildItemPanelMesh(it, c, signY, compID, compID)
			if pm == nil || len(pm.Faces) == 0 {
				continue
			}
			out = append(out, HardwareMesh{
				ItemID: it.ID,
				Name:   it.Name,
				Role:   role,
				Mount:  it.Mount,
				Clash:  isClash,
				Mesh:   pm,
			})
			compID++
		}
	}
	return out
}

func sanitizeMeshDim(v float64) float64 {
	if !isFinite(v) || v < 0.05 {
		return 0.05
	}
	return v
}

func buildItemPanelMesh(it HardwareItem, center math3d.Vec3, signY float64, compID, surfID uint32) *mesh.PanelMesh {
	L := sanitizeMeshDim(it.LengthM)
	W := sanitizeMeshDim(it.WidthM)
	H := sanitizeMeshDim(it.HeightM)
	catID := strings.ToLower(it.CatalogID)

	switch it.Category {
	case CategoryEngine:
		return buildEngineMesh(center, L, W, H, compID, surfID)
	case CategoryInletNozzle:
		if strings.Contains(catID, "nozzle") {
			return buildNozzleMesh(center, L, W, H, strings.Contains(catID, "2d"), compID, surfID)
		}
		return buildSDuctMesh(center, L, W, H, signY, compID, surfID)
	case CategoryFuel:
		if it.Mount == MountExternal || strings.Contains(catID, "drop_tank") {
			return buildPodMesh(center, L, W, H, compID, surfID)
		}
		return buildChamferedBoxMesh(center, L, W, H, 0.14, compID, surfID)
	case CategoryAvionics:
		if strings.Contains(catID, "aesa") || strings.Contains(catID, "radar") {
			return buildRadarDishMesh(center, L, W, H, compID, surfID)
		}
		if strings.Contains(catID, "eots") || strings.Contains(catID, "irst") {
			return buildPodMesh(center, L, W, H, compID, surfID)
		}
		return buildChamferedBoxMesh(center, L, W, H, 0.08, compID, surfID)
	case CategoryCockpit:
		return buildCockpitProfileMesh(center, L, W, H, compID, surfID)
	case CategoryWeapons:
		if it.Mount == MountExternal {
			return buildPodMesh(center, L, W, H, compID, surfID)
		}
		return buildChamferedBoxMesh(center, L, W, H, 0.06, compID, surfID)
	case CategoryGear:
		return buildGearBayMesh(center, L, W, H, compID, surfID)
	default:
		return buildChamferedBoxMesh(center, L, W, H, 0.10, compID, surfID)
	}
}

// ellipseRing builds a closed ring of nSeg points in the Y-Z plane at axial station x.
func ellipseRing(x, cy, cz, ry, rz float64, nSeg int) []math3d.Vec3 {
	ring := make([]math3d.Vec3, nSeg)
	for k := 0; k < nSeg; k++ {
		th := 2.0 * math.Pi * float64(k) / float64(nSeg)
		ring[k] = math3d.Vec3{
			X: x,
			Y: cy + ry*math.Cos(th),
			Z: cz + rz*math.Sin(th),
		}
	}
	return ring
}

// superEllipseRing builds a closed superellipse ring (rounded box for exp > 2).
func superEllipseRing(x, cy, cz, ry, rz, exp float64, nSeg int) []math3d.Vec3 {
	ring := make([]math3d.Vec3, nSeg)
	inv := 2.0 / exp
	for k := 0; k < nSeg; k++ {
		th := 2.0 * math.Pi * float64(k) / float64(nSeg)
		ct, st := math.Cos(th), math.Sin(th)
		ring[k] = math3d.Vec3{
			X: x,
			Y: cy + ry*signedPow(ct, inv),
			Z: cz + rz*signedPow(st, inv),
		}
	}
	return ring
}

func signedPow(v, p float64) float64 {
	if v < 0 {
		return -math.Pow(-v, p)
	}
	return math.Pow(v, p)
}

// buildEngineMesh creates a stepped turbofan/turbine cylinder with fan face,
// compressor casing, combustor bulge, afterburner duct, and convergent nozzle cone.
func buildEngineMesh(c math3d.Vec3, L, W, H float64, compID, surfID uint32) *mesh.PanelMesh {
	const nSeg = 16
	x0 := c.X - 0.5*L
	ry := 0.5 * W
	rz := 0.5 * H

	stations := []struct {
		frac float64
		sy   float64
		sz   float64
	}{
		{0.00, 0.88, 0.88}, // Fan intake lip
		{0.10, 1.00, 1.00}, // Fan shroud
		{0.35, 0.96, 0.96}, // Core compressor
		{0.42, 0.84, 0.84}, // Combustor waist
		{0.68, 0.90, 0.90}, // Turbine / AB casing
		{0.84, 0.86, 0.86}, // Nozzle hinge ring
		{1.00, 0.66, 0.66}, // Convergent exhaust exit
	}
	rings := make([][]math3d.Vec3, len(stations))
	for i, st := range stations {
		rings[i] = ellipseRing(x0+st.frac*L, c.Y, c.Z, ry*st.sy, rz*st.sz, nSeg)
	}
	return mesh.BuildClosedLoftMesh(rings, compID, surfID)
}

// buildNozzleMesh creates a convergent-divergent axisymmetric or 2D rectangular stealth nozzle.
func buildNozzleMesh(c math3d.Vec3, L, W, H float64, is2D bool, compID, surfID uint32) *mesh.PanelMesh {
	const nSeg = 16
	x0 := c.X - 0.5*L
	ry := 0.5 * W
	rz := 0.5 * H
	exp := 2.0
	if is2D {
		exp = 6.0 // Crisp rectangular 2D stealth nozzle cross-section
	}
	stations := []struct {
		frac, sy, sz float64
	}{
		{0.00, 1.00, 1.00},
		{0.45, 0.92, 0.82},
		{1.00, 0.86, 0.58},
	}
	rings := make([][]math3d.Vec3, len(stations))
	for i, st := range stations {
		rings[i] = superEllipseRing(x0+st.frac*L, c.Y, c.Z, ry*st.sy, rz*st.sz, exp, nSeg)
	}
	return mesh.BuildClosedLoftMesh(rings, compID, surfID)
}

// buildSDuctMesh creates a lofted serpentine S-duct intake tube curving laterally
// and slightly vertically to shield the compressor face from direct radar LOS.
func buildSDuctMesh(c math3d.Vec3, L, W, H, signY float64, compID, surfID uint32) *mesh.PanelMesh {
	const nSeg = 16
	const nStations = 8
	x0 := c.X - 0.5*L
	ry := 0.42 * W
	rz := 0.44 * H
	latAmp := 0.14 * W * signY
	vertAmp := 0.08 * H

	rings := make([][]math3d.Vec3, nStations)
	for i := 0; i < nStations; i++ {
		u := float64(i) / float64(nStations-1)
		// Smooth cosine S-curve from outboard intake lip -> inboard engine face
		sCurve := math.Cos(u * math.Pi)
		cy := c.Y + latAmp*sCurve
		cz := c.Z - vertAmp*math.Sin(u*math.Pi)
		// Transition from rounded-rectangular intake lip (exp=4) to circular fan face (exp=2)
		exp := 4.0 - 2.0*u
		rings[i] = superEllipseRing(x0+u*L, cy, cz, ry, rz, exp, nSeg)
	}
	return mesh.BuildClosedLoftMesh(rings, compID, surfID)
}

// buildRadarDishMesh creates a bulkhead-mounted circular AESA radar array with
// a flat tilted antenna face and conical rear T/R module housing.
func buildRadarDishMesh(c math3d.Vec3, L, W, H float64, compID, surfID uint32) *mesh.PanelMesh {
	const nSeg = 16
	x0 := c.X - 0.5*L
	ry := 0.5 * W
	rz := 0.5 * H
	stations := []struct {
		frac, sy, sz float64
	}{
		{0.00, 0.92, 0.92}, // Forward flat AESA face
		{0.18, 1.00, 1.00}, // Aperture rim
		{0.55, 0.85, 0.85}, // T/R module cooling bulkhead
		{1.00, 0.55, 0.55}, // Rear power/processor housing
	}
	rings := make([][]math3d.Vec3, len(stations))
	for i, st := range stations {
		rings[i] = ellipseRing(x0+st.frac*L, c.Y, c.Z, ry*st.sy, rz*st.sz, nSeg)
	}
	return mesh.BuildClosedLoftMesh(rings, compID, surfID)
}

// buildCockpitProfileMesh creates a contoured pressurized cockpit tub and
// reclined ejection-seat headrest profile.
func buildCockpitProfileMesh(c math3d.Vec3, L, W, H float64, compID, surfID uint32) *mesh.PanelMesh {
	const nSeg = 16
	x0 := c.X - 0.5*L
	ry := 0.5 * W
	rz := 0.5 * H
	stations := []struct {
		frac, sy, sz, zOff float64
	}{
		{0.00, 0.65, 0.55, -0.18 * H}, // Forward instrument glare shield
		{0.25, 0.92, 0.78, -0.08 * H}, // HUD / rudder pedal bay
		{0.58, 1.00, 0.92, 0.02 * H},  // Pilot torso / side consoles
		{0.82, 0.90, 1.00, 0.08 * H},  // Reclined ACES II headrest
		{1.00, 0.75, 0.78, 0.00},      // Aft pressure bulkhead
	}
	rings := make([][]math3d.Vec3, len(stations))
	for i, st := range stations {
		rings[i] = superEllipseRing(x0+st.frac*L, c.Y, c.Z+st.zOff, ry*st.sy, rz*st.sz, 3.2, nSeg)
	}
	return mesh.BuildClosedLoftMesh(rings, compID, surfID)
}

// buildPodMesh creates an aerodynamic ogive-cylinder-boattail pod for external
// drop tanks, missile pylons, and EOTS/IRST sensor turrets.
func buildPodMesh(c math3d.Vec3, L, W, H float64, compID, surfID uint32) *mesh.PanelMesh {
	const nSeg = 14
	x0 := c.X - 0.5*L
	ry := 0.5 * W
	rz := 0.5 * H
	stations := []struct {
		frac, s float64
	}{
		{0.00, 0.14},
		{0.14, 0.78},
		{0.28, 1.00},
		{0.76, 1.00},
		{0.90, 0.72},
		{1.00, 0.18},
	}
	rings := make([][]math3d.Vec3, len(stations))
	for i, st := range stations {
		rings[i] = ellipseRing(x0+st.frac*L, c.Y, c.Z, ry*st.s, rz*st.s, nSeg)
	}
	return mesh.BuildClosedLoftMesh(rings, compID, surfID)
}

// buildGearBayMesh creates a wheel-well & stowed tire/strut cylinder housing.
func buildGearBayMesh(c math3d.Vec3, L, W, H float64, compID, surfID uint32) *mesh.PanelMesh {
	const nSeg = 14
	x0 := c.X - 0.5*L
	ry := 0.5 * W
	rz := 0.5 * H
	stations := []struct {
		frac, sy, sz float64
	}{
		{0.00, 0.78, 0.78},
		{0.20, 1.00, 1.00},
		{0.80, 1.00, 1.00},
		{1.00, 0.78, 0.78},
	}
	rings := make([][]math3d.Vec3, len(stations))
	for i, st := range stations {
		rings[i] = superEllipseRing(x0+st.frac*L, c.Y, c.Z, ry*st.sy, rz*st.sz, 3.5, nSeg)
	}
	return mesh.BuildClosedLoftMesh(rings, compID, surfID)
}

// buildChamferedBoxMesh creates a watertight chamfered rectangular prism (for
// conformal fuel tanks, avionics/ECS racks, and internal weapons bays).
func buildChamferedBoxMesh(c math3d.Vec3, L, W, H, bevelFrac float64, compID, surfID uint32) *mesh.PanelMesh {
	const nSeg = 16
	x0 := c.X - 0.5*L
	ry := 0.5 * W
	rz := 0.5 * H
	b := bevelFrac
	if b < 0.02 {
		b = 0.02
	}
	if b > 0.25 {
		b = 0.25
	}
	stations := []struct {
		frac, s float64
	}{
		{0.00, 1.0 - b},
		{b, 1.0},
		{1.0 - b, 1.0},
		{1.00, 1.0 - b},
	}
	rings := make([][]math3d.Vec3, len(stations))
	for i, st := range stations {
		rings[i] = superEllipseRing(x0+st.frac*L, c.Y, c.Z, ry*st.s, rz*st.s, 6.0, nSeg)
	}
	return mesh.BuildClosedLoftMesh(rings, compID, surfID)
}
