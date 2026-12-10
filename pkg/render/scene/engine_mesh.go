package scene

import (
	"image/color"
	"math"

	"github.com/cinderflaer/aperture/pkg/hardware"
	"github.com/cinderflaer/aperture/pkg/math3d"
)

var (
	colorEngineCasing  = color.RGBA{R: 138, G: 148, B: 160, A: 255}
	colorEngineFan     = color.RGBA{R: 184, G: 194, B: 204, A: 255}
	colorEngineGearbox = color.RGBA{R: 74, G: 82, B: 92, A: 255}
	colorEngineHotDuct = color.RGBA{R: 124, G: 104, B: 88, A: 255}
	colorEngineNozzle  = color.RGBA{R: 54, G: 60, B: 68, A: 255}
	colorEngineCowl    = color.RGBA{R: 200, G: 208, B: 216, A: 255}
	colorEngineProp    = color.RGBA{R: 43, G: 48, B: 56, A: 255}
	colorEngineSpinner = color.RGBA{R: 208, G: 216, B: 224, A: 255}
)

type axialStation struct {
	x   float64
	ry  float64
	rz  float64
	exp float64 // <= 2 gives ellipse, > 2 gives superellipse (rounded rectangle)
}

// BuildEngineParts constructs multi-part procedural 3D meshes for an engine
// HardwareItem using its CatalogEntry architecture (nozzle style, bypass cowl,
// VTOL elbows, or twisted propeller blades). Symmetric items emit mirrored twins.
func BuildEngineParts(
	item hardware.HardwareItem,
	spec hardware.CatalogEntry,
	compID uint32,
) []MovingPartMesh {
	if spec.NozzleStyle == "" && item.CatalogID != "" {
		if looked, ok := hardware.Lookup(item.CatalogID); ok {
			spec = looked
		}
	}
	style := spec.NozzleStyle
	if !hardware.ValidNozzleStyle(style) {
		style = hardware.NozzleTurkeyFeather
	}

	L := sanitizeDim(item.LengthM, spec.LengthM, 2.0)
	W := sanitizeDim(item.WidthM, spec.WidthM, 0.8)
	H := sanitizeDim(item.HeightM, spec.HeightM, 0.8)
	external := item.Mount == hardware.MountExternal

	centers := item.InstanceCenters()
	parts := make([]MovingPartMesh, 0, len(centers)*5)

	for _, c := range centers {
		switch style {
		case hardware.NozzleHighBPRCowl:
			parts = append(parts, buildHighBPRParts(c, L, W, H, compID, external)...)
		case hardware.NozzleVTOL4Nozzle:
			parts = append(parts, buildVTOL4NozzleParts(c, L, W, H, compID, external)...)
		case hardware.NozzleTurboprop, hardware.NozzlePistonProp:
			parts = append(parts, buildPropEngineParts(c, L, W, H, spec, style, compID, external)...)
		default:
			parts = append(parts, buildFighterTurbofanParts(c, L, W, H, style, compID, external)...)
		}
	}
	return parts
}

// BuildEngineMesh constructs a single combined outward-CCW-wound MeshBuffer
// for an engine HardwareItem, merging all sub-assemblies from BuildEngineParts.
func BuildEngineMesh(
	item hardware.HardwareItem,
	spec hardware.CatalogEntry,
	compID uint32,
) *MeshBuffer {
	parts := BuildEngineParts(item, spec, compID)
	out := &MeshBuffer{BBox: math3d.EmptyBBox3()}
	for _, p := range parts {
		if p.Mesh == nil || len(p.Mesh.Indices) == 0 {
			continue
		}
		base := uint32(len(out.Positions) / 3)
		out.Positions = append(out.Positions, p.Mesh.Positions...)
		out.Normals = append(out.Normals, p.Mesh.Normals...)
		for _, idx := range p.Mesh.Indices {
			out.Indices = append(out.Indices, base+idx)
		}
		out.ComponentID = append(out.ComponentID, p.Mesh.ComponentID...)
		out.PanelID = append(out.PanelID, p.Mesh.PanelID...)
	}
	out.ComputeBBox()
	return out
}

func sanitizeDim(itemVal, specVal, fallback float64) float64 {
	if !math.IsNaN(itemVal) && !math.IsInf(itemVal, 0) && itemVal > 0.05 {
		return itemVal
	}
	if !math.IsNaN(specVal) && !math.IsInf(specVal, 0) && specVal > 0.05 {
		return specVal
	}
	return fallback
}

func makePart(mb *MeshBuffer, role string, col color.RGBA, external bool) MovingPartMesh {
	mb.ComputeBBox()
	return MovingPartMesh{
		Mesh:     mb,
		Role:     role,
		Color:    col,
		External: external,
	}
}

func buildFighterTurbofanParts(
	c math3d.Vec3,
	L, W, H float64,
	style hardware.NozzleStyle,
	compID uint32,
	external bool,
) []MovingPartMesh {
	x0 := c.X - 0.5*L
	ry := 0.5 * W
	rz := 0.5 * H
	rMean := 0.5 * (ry + rz)

	// Conical intake spinner and angled fan blades.
	fanMB := &MeshBuffer{BBox: math3d.EmptyBBox3()}
	panelID := uint32(1)
	appendLoft(fanMB, c.Y, c.Z, []axialStation{
		{x: x0 + 0.00*L, ry: 0.02 * ry, rz: 0.02 * rz, exp: 2},
		{x: x0 + 0.05*L, ry: 0.16 * ry, rz: 0.16 * rz, exp: 2},
		{x: x0 + 0.11*L, ry: 0.28 * ry, rz: 0.28 * rz, exp: 2},
	}, 14, compID, &panelID)
	appendFanBlades(fanMB, x0+0.08*L, c.Y, c.Z, 0.26*rMean, 0.88*rMean, 0.045*L, 12, 0.62, compID, &panelID)

	// Stepped compressor/combustor casing with circumferential stiffening rings.
	caseMB := &MeshBuffer{BBox: math3d.EmptyBBox3()}
	appendLoft(caseMB, c.Y, c.Z, []axialStation{
		{x: x0 + 0.04*L, ry: 0.90 * ry, rz: 0.90 * rz, exp: 2},
		{x: x0 + 0.11*L, ry: 0.98 * ry, rz: 0.98 * rz, exp: 2},
		{x: x0 + 0.16*L, ry: 1.00 * ry, rz: 1.00 * rz, exp: 2}, // Fan/LPC flange
		{x: x0 + 0.18*L, ry: 0.93 * ry, rz: 0.93 * rz, exp: 2},
		{x: x0 + 0.33*L, ry: 0.90 * ry, rz: 0.90 * rz, exp: 2},
		{x: x0 + 0.35*L, ry: 0.96 * ry, rz: 0.96 * rz, exp: 2}, // HPC flange
		{x: x0 + 0.37*L, ry: 0.84 * ry, rz: 0.84 * rz, exp: 2}, // Combustor waist
		{x: x0 + 0.50*L, ry: 0.88 * ry, rz: 0.88 * rz, exp: 2},
		{x: x0 + 0.52*L, ry: 0.94 * ry, rz: 0.94 * rz, exp: 2}, // Turbine flange
		{x: x0 + 0.60*L, ry: 0.88 * ry, rz: 0.88 * rz, exp: 2},
	}, 20, compID, &panelID)

	// Ventral accessory gearbox mounted cleanly under the compressor waist.
	gbMB := &MeshBuffer{BBox: math3d.EmptyBBox3()}
	gbCenter := math3d.Vec3{X: x0 + 0.32*L, Y: c.Y, Z: c.Z - 0.82*rz}
	appendBox(gbMB, gbCenter, 0.26*L, 0.52*ry, 0.30*rz, compID, &panelID)

	// Heat-tinted aft turbine / afterburner duct.
	hotMB := &MeshBuffer{BBox: math3d.EmptyBBox3()}
	appendLoft(hotMB, c.Y, c.Z, []axialStation{
		{x: x0 + 0.60*L, ry: 0.88 * ry, rz: 0.88 * rz, exp: 2},
		{x: x0 + 0.72*L, ry: 0.90 * ry, rz: 0.90 * rz, exp: 2},
		{x: x0 + 0.82*L, ry: 0.86 * ry, rz: 0.86 * rz, exp: 2},
	}, 20, compID, &panelID)

	// Architecture-specific exhaust nozzle.
	nozMB := &MeshBuffer{BBox: math3d.EmptyBBox3()}
	switch style {
	case hardware.NozzleStealthSawtooth:
		appendSawtoothNozzle(nozMB, x0+0.82*L, x0+L, c.Y, c.Z, 0.86*ry, 0.86*rz, 10, compID, &panelID)
	case hardware.NozzleStealth2D:
		appendStealth2DNozzle(nozMB, x0+0.82*L, x0+L, c.Y, c.Z, 0.86*ry, 0.86*rz, compID, &panelID)
	case hardware.NozzleTVC3D:
		appendTVC3DNozzle(nozMB, x0+0.82*L, x0+L, c.Y, c.Z, 0.86*ry, 0.86*rz, 12, compID, &panelID)
	default:
		appendTurkeyFeatherNozzle(nozMB, x0+0.82*L, x0+L, c.Y, c.Z, 0.86*ry, 0.86*rz, 12, compID, &panelID)
	}

	return []MovingPartMesh{
		makePart(fanMB, "hw_engine_fan", colorEngineFan, external),
		makePart(caseMB, "hw_engine", colorEngineCasing, external),
		makePart(gbMB, "hw_engine_gearbox", colorEngineGearbox, external),
		makePart(hotMB, "hw_engine_hot", colorEngineHotDuct, external),
		makePart(nozMB, "hw_engine_nozzle", colorEngineNozzle, external),
	}
}

func buildHighBPRParts(
	c math3d.Vec3,
	L, W, H float64,
	compID uint32,
	external bool,
) []MovingPartMesh {
	x0 := c.X - 0.5*L
	ry := 0.5 * W
	rz := 0.5 * H
	rMean := 0.5 * (ry + rz)
	panelID := uint32(1)

	// Contoured outer fan cowl / nacelle.
	cowlMB := &MeshBuffer{BBox: math3d.EmptyBBox3()}
	appendLoft(cowlMB, c.Y, c.Z, []axialStation{
		{x: x0 + 0.00*L, ry: 0.84 * ry, rz: 0.84 * rz, exp: 2},
		{x: x0 + 0.08*L, ry: 0.96 * ry, rz: 0.96 * rz, exp: 2},
		{x: x0 + 0.28*L, ry: 1.00 * ry, rz: 1.00 * rz, exp: 2},
		{x: x0 + 0.55*L, ry: 0.95 * ry, rz: 0.95 * rz, exp: 2},
		{x: x0 + 0.72*L, ry: 0.82 * ry, rz: 0.82 * rz, exp: 2},
	}, 24, compID, &panelID)

	// Spinner and wide-chord fan blades inside inlet.
	fanMB := &MeshBuffer{BBox: math3d.EmptyBBox3()}
	appendLoft(fanMB, c.Y, c.Z, []axialStation{
		{x: x0 + 0.03*L, ry: 0.02 * ry, rz: 0.02 * rz, exp: 2},
		{x: x0 + 0.10*L, ry: 0.18 * ry, rz: 0.18 * rz, exp: 2},
		{x: x0 + 0.18*L, ry: 0.26 * ry, rz: 0.26 * rz, exp: 2},
	}, 14, compID, &panelID)
	appendFanBlades(fanMB, x0+0.13*L, c.Y, c.Z, 0.24*rMean, 0.84*rMean, 0.06*L, 14, 0.55, compID, &panelID)

	// Tapered inner core bypass cowl.
	coreMB := &MeshBuffer{BBox: math3d.EmptyBBox3()}
	appendLoft(coreMB, c.Y, c.Z, []axialStation{
		{x: x0 + 0.58*L, ry: 0.62 * ry, rz: 0.62 * rz, exp: 2},
		{x: x0 + 0.76*L, ry: 0.52 * ry, rz: 0.52 * rz, exp: 2},
		{x: x0 + 0.88*L, ry: 0.40 * ry, rz: 0.40 * rz, exp: 2},
	}, 20, compID, &panelID)

	// Central acoustic exhaust plug.
	plugMB := &MeshBuffer{BBox: math3d.EmptyBBox3()}
	appendLoft(plugMB, c.Y, c.Z, []axialStation{
		{x: x0 + 0.82*L, ry: 0.26 * ry, rz: 0.26 * rz, exp: 2},
		{x: x0 + 0.92*L, ry: 0.16 * ry, rz: 0.16 * rz, exp: 2},
		{x: x0 + 1.00*L, ry: 0.03 * ry, rz: 0.03 * rz, exp: 2},
	}, 16, compID, &panelID)

	return []MovingPartMesh{
		makePart(cowlMB, "hw_engine", colorEngineCowl, external),
		makePart(fanMB, "hw_engine_fan", colorEngineFan, external),
		makePart(coreMB, "hw_engine_hot", colorEngineHotDuct, external),
		makePart(plugMB, "hw_engine_nozzle", colorEngineNozzle, external),
	}
}

func buildVTOL4NozzleParts(
	c math3d.Vec3,
	L, W, H float64,
	compID uint32,
	external bool,
) []MovingPartMesh {
	x0 := c.X - 0.5*L
	ry := 0.5 * W
	rz := 0.5 * H
	rMean := 0.5 * (ry + rz)
	panelID := uint32(1)

	// Intake spinner and fan blades.
	fanMB := &MeshBuffer{BBox: math3d.EmptyBBox3()}
	appendLoft(fanMB, c.Y, c.Z, []axialStation{
		{x: x0 + 0.00*L, ry: 0.02 * ry, rz: 0.02 * rz, exp: 2},
		{x: x0 + 0.10*L, ry: 0.26 * ry, rz: 0.26 * rz, exp: 2},
	}, 14, compID, &panelID)
	appendFanBlades(fanMB, x0+0.08*L, c.Y, c.Z, 0.24*rMean, 0.86*rMean, 0.05*L, 12, 0.60, compID, &panelID)

	// Central vectored-thrust core casing and closed tailcone.
	coreMB := &MeshBuffer{BBox: math3d.EmptyBBox3()}
	appendLoft(coreMB, c.Y, c.Z, []axialStation{
		{x: x0 + 0.04*L, ry: 0.90 * ry, rz: 0.90 * rz, exp: 2},
		{x: x0 + 0.24*L, ry: 0.98 * ry, rz: 0.98 * rz, exp: 2},
		{x: x0 + 0.50*L, ry: 0.88 * ry, rz: 0.88 * rz, exp: 2},
		{x: x0 + 0.82*L, ry: 0.84 * ry, rz: 0.84 * rz, exp: 2},
		{x: x0 + 1.00*L, ry: 0.24 * ry, rz: 0.24 * rz, exp: 2},
	}, 20, compID, &panelID)

	// Four side-mounted swiveling elbow nozzles (2 forward cold, 2 aft hot).
	nozMB := &MeshBuffer{BBox: math3d.EmptyBBox3()}
	elbowR := 0.24 * rMean
	elbowLen := 0.17 * L
	for _, xFrac := range []float64{0.34, 0.68} {
		for _, side := range []float64{-1.0, 1.0} {
			origin := math3d.Vec3{
				X: x0 + xFrac*L,
				Y: c.Y + side*0.78*ry,
				Z: c.Z - 0.08*rz,
			}
			// Outward-and-aft elbow collar + downward-vectored nozzle lip.
			dirOut := math3d.Vec3{X: 0.35, Y: side * 0.88, Z: -0.32}.Normalized()
			dirExit := math3d.Vec3{X: 0.72, Y: side * 0.22, Z: -0.66}.Normalized()
			mid := origin.Add(dirOut.Scale(0.45 * elbowLen))
			end := mid.Add(dirExit.Scale(0.75 * elbowLen))
			appendTubeSegment(nozMB, origin, mid, elbowR, elbowR*0.92, 10, compID, &panelID)
			appendTubeSegment(nozMB, mid, end, elbowR*0.92, elbowR*0.72, 10, compID, &panelID)
		}
	}

	return []MovingPartMesh{
		makePart(fanMB, "hw_engine_fan", colorEngineFan, external),
		makePart(coreMB, "hw_engine", colorEngineCasing, external),
		makePart(nozMB, "hw_engine_nozzle", colorEngineNozzle, external),
	}
}

func buildPropEngineParts(
	c math3d.Vec3,
	L, W, H float64,
	spec hardware.CatalogEntry,
	style hardware.NozzleStyle,
	compID uint32,
	external bool,
) []MovingPartMesh {
	x0 := c.X - 0.5*L
	ry := 0.5 * W
	rz := 0.5 * H
	panelID := uint32(1)

	// Conical nose spinner.
	spinMB := &MeshBuffer{BBox: math3d.EmptyBBox3()}
	appendLoft(spinMB, c.Y, c.Z, []axialStation{
		{x: x0 + 0.00*L, ry: 0.02 * ry, rz: 0.02 * rz, exp: 2},
		{x: x0 + 0.11*L, ry: 0.36 * ry, rz: 0.36 * rz, exp: 2},
		{x: x0 + 0.22*L, ry: 0.56 * ry, rz: 0.56 * rz, exp: 2},
	}, 16, compID, &panelID)

	// Engine casing (turboprop reduction gearbox + gas generator OR piston crankcase).
	caseMB := &MeshBuffer{BBox: math3d.EmptyBBox3()}
	if style == hardware.NozzlePistonProp {
		appendLoft(caseMB, c.Y, c.Z, []axialStation{
			{x: x0 + 0.22*L, ry: 0.65 * ry, rz: 0.65 * rz, exp: 4},
			{x: x0 + 0.40*L, ry: 0.96 * ry, rz: 0.88 * rz, exp: 4},
			{x: x0 + 0.85*L, ry: 0.96 * ry, rz: 0.88 * rz, exp: 4},
			{x: x0 + 1.00*L, ry: 0.72 * ry, rz: 0.70 * rz, exp: 4},
		}, 16, compID, &panelID)
	} else {
		appendLoft(caseMB, c.Y, c.Z, []axialStation{
			{x: x0 + 0.22*L, ry: 0.62 * ry, rz: 0.62 * rz, exp: 2},
			{x: x0 + 0.38*L, ry: 0.88 * ry, rz: 0.88 * rz, exp: 2},
			{x: x0 + 0.62*L, ry: 0.98 * ry, rz: 0.98 * rz, exp: 2},
			{x: x0 + 0.86*L, ry: 0.86 * ry, rz: 0.86 * rz, exp: 2},
			{x: x0 + 1.00*L, ry: 0.66 * ry, rz: 0.66 * rz, exp: 2},
		}, 18, compID, &panelID)
	}

	// Dual side exhaust stubs angled aft.
	exhMB := &MeshBuffer{BBox: math3d.EmptyBBox3()}
	stubR := 0.16 * math.Min(ry, rz)
	for _, side := range []float64{-1.0, 1.0} {
		p0 := math3d.Vec3{X: x0 + 0.42*L, Y: c.Y + side*0.72*ry, Z: c.Z - 0.10*rz}
		p1 := math3d.Vec3{X: x0 + 0.58*L, Y: c.Y + side*1.02*ry, Z: c.Z - 0.16*rz}
		appendTubeSegment(exhMB, p0, p1, stubR, stubR*0.85, 8, compID, &panelID)
	}

	// Multi-blade twisted airfoil propeller.
	nBlades := spec.PropBlades
	if nBlades < 2 {
		if style == hardware.NozzlePistonProp {
			nBlades = 3
		} else {
			nBlades = 4
		}
	}
	if nBlades > 6 {
		nBlades = 6
	}
	propDiam := spec.PropDiamM
	if math.IsNaN(propDiam) || math.IsInf(propDiam, 0) || propDiam <= 0.1 {
		propDiam = 2.2 * math.Max(W, H)
	}
	propRadius := 0.5 * propDiam
	hubRadius := math.Min(0.45*math.Min(ry, rz), 0.22*propRadius)

	propMB := &MeshBuffer{BBox: math3d.EmptyBBox3()}
	appendTwistedPropeller(propMB, x0+0.14*L, c.Y, c.Z, hubRadius, propRadius, nBlades, compID, &panelID)

	return []MovingPartMesh{
		makePart(spinMB, "hw_engine_spinner", colorEngineSpinner, external),
		makePart(caseMB, "hw_engine", colorEngineCasing, external),
		makePart(exhMB, "hw_engine_hot", colorEngineHotDuct, external),
		makePart(propMB, "hw_engine_prop", colorEngineProp, external),
	}
}

// appendLoft builds a closed, outward-CCW-wound loft through axial stations with
// forward (-X) and aft (+X) end caps.
func appendLoft(
	mb *MeshBuffer,
	cy, cz float64,
	stations []axialStation,
	nSeg int,
	compID uint32,
	panelID *uint32,
) {
	if len(stations) < 2 || nSeg < 3 {
		return
	}
	rings := make([][]math3d.Vec3, len(stations))
	for i, st := range stations {
		rings[i] = evalStationRing(st.x, cy, cz, st.ry, st.rz, st.exp, nSeg)
	}
	for i := 0; i < len(rings)-1; i++ {
		r0, r1 := rings[i], rings[i+1]
		for k := 0; k < nSeg; k++ {
			kn := (k + 1) % nSeg
			// Outward normal: (a1-a0) x (b1-a0) = (+theta) x (+X) = outward radial.
			appendQuad(mb, r0[k], r0[kn], r1[kn], r1[k], compID, panelID)
		}
	}
	// Forward cap (-X outward): (center, ring[kn], ring[k]).
	fwdC := math3d.Vec3{X: stations[0].x, Y: cy, Z: cz}
	rFirst := rings[0]
	for k := 0; k < nSeg; k++ {
		kn := (k + 1) % nSeg
		appendTri(mb, fwdC, rFirst[kn], rFirst[k], compID, *panelID)
		*panelID++
	}
	// Aft cap (+X outward): (center, ring[k], ring[kn]).
	aftC := math3d.Vec3{X: stations[len(stations)-1].x, Y: cy, Z: cz}
	rLast := rings[len(rings)-1]
	for k := 0; k < nSeg; k++ {
		kn := (k + 1) % nSeg
		appendTri(mb, aftC, rLast[k], rLast[kn], compID, *panelID)
		*panelID++
	}
}

func evalStationRing(x, cy, cz, ry, rz, exp float64, nSeg int) []math3d.Vec3 {
	ring := make([]math3d.Vec3, nSeg)
	useSuper := exp > 2.01
	inv := 2.0 / math.Max(exp, 2.0)
	for k := 0; k < nSeg; k++ {
		th := 2.0 * math.Pi * float64(k) / float64(nSeg)
		ct, st := math.Cos(th), math.Sin(th)
		if useSuper {
			ring[k] = math3d.Vec3{
				X: x,
				Y: cy + ry*signPow(ct, inv),
				Z: cz + rz*signPow(st, inv),
			}
		} else {
			ring[k] = math3d.Vec3{
				X: x,
				Y: cy + ry*ct,
				Z: cz + rz*st,
			}
		}
	}
	return ring
}

// appendBox appends a closed axis-aligned outward-CCW-wound box centered at c.
func appendBox(mb *MeshBuffer, c math3d.Vec3, lx, ly, lz float64, compID uint32, panelID *uint32) {
	hx, hy, hz := 0.5*lx, 0.5*ly, 0.5*lz
	x0, x1 := c.X-hx, c.X+hx
	y0, y1 := c.Y-hy, c.Y+hy
	z0, z1 := c.Z-hz, c.Z+hz

	// -X face
	appendQuad(mb,
		math3d.Vec3{X: x0, Y: y0, Z: z0},
		math3d.Vec3{X: x0, Y: y0, Z: z1},
		math3d.Vec3{X: x0, Y: y1, Z: z1},
		math3d.Vec3{X: x0, Y: y1, Z: z0},
		compID, panelID)
	// +X face
	appendQuad(mb,
		math3d.Vec3{X: x1, Y: y0, Z: z0},
		math3d.Vec3{X: x1, Y: y1, Z: z0},
		math3d.Vec3{X: x1, Y: y1, Z: z1},
		math3d.Vec3{X: x1, Y: y0, Z: z1},
		compID, panelID)
	// -Y face
	appendQuad(mb,
		math3d.Vec3{X: x0, Y: y0, Z: z0},
		math3d.Vec3{X: x1, Y: y0, Z: z0},
		math3d.Vec3{X: x1, Y: y0, Z: z1},
		math3d.Vec3{X: x0, Y: y0, Z: z1},
		compID, panelID)
	// +Y face
	appendQuad(mb,
		math3d.Vec3{X: x0, Y: y1, Z: z0},
		math3d.Vec3{X: x0, Y: y1, Z: z1},
		math3d.Vec3{X: x1, Y: y1, Z: z1},
		math3d.Vec3{X: x1, Y: y1, Z: z0},
		compID, panelID)
	// -Z face
	appendQuad(mb,
		math3d.Vec3{X: x0, Y: y0, Z: z0},
		math3d.Vec3{X: x0, Y: y1, Z: z0},
		math3d.Vec3{X: x1, Y: y1, Z: z0},
		math3d.Vec3{X: x1, Y: y0, Z: z0},
		compID, panelID)
	// +Z face
	appendQuad(mb,
		math3d.Vec3{X: x0, Y: y0, Z: z1},
		math3d.Vec3{X: x1, Y: y0, Z: z1},
		math3d.Vec3{X: x1, Y: y1, Z: z1},
		math3d.Vec3{X: x0, Y: y1, Z: z1},
		compID, panelID)
}

// appendOrientedPrism appends a closed outward-CCW-wound hexahedron connecting
// a 4-vertex base loop (b0..b3) and a 4-vertex top loop (t0..t3).
// The loops must be ordered CCW when viewed from the outside of the top face
// (i.e., (t1-t0) x (t2-t0) points from base toward top).
func appendOrientedPrism(
	mb *MeshBuffer,
	b0, b1, b2, b3 math3d.Vec3,
	t0, t1, t2, t3 math3d.Vec3,
	compID uint32,
	panelID *uint32,
) {
	// Top face (+outward)
	appendQuad(mb, t0, t1, t2, t3, compID, panelID)
	// Base face (-outward)
	appendQuad(mb, b0, b3, b2, b1, compID, panelID)
	// Four side faces
	appendQuad(mb, b0, b1, t1, t0, compID, panelID)
	appendQuad(mb, b1, b2, t2, t1, compID, panelID)
	appendQuad(mb, b2, b3, t3, t2, compID, panelID)
	appendQuad(mb, b3, b0, t0, t3, compID, panelID)
}

// appendFanBlades appends nBlades pitched 3D fan blades radiating from rHub to rTip.
func appendFanBlades(
	mb *MeshBuffer,
	x, cy, cz, rHub, rTip, chord float64,
	nBlades int,
	pitchRad float64,
	compID uint32,
	panelID *uint32,
) {
	thick := math.Max(chord*0.16, 0.004)
	cp, sp := math.Cos(pitchRad), math.Sin(pitchRad)
	for i := 0; i < nBlades; i++ {
		th := 2.0 * math.Pi * float64(i) / float64(nBlades)
		rad := math3d.Vec3{X: 0, Y: math.Cos(th), Z: math.Sin(th)}
		tan := math3d.Vec3{X: 0, Y: -math.Sin(th), Z: math.Cos(th)}
		ax := math3d.Vec3{X: 1, Y: 0, Z: 0}

		// Right-handed frame: chordDir x thickDir = +rad.
		chordDir := ax.Scale(cp).Add(tan.Scale(sp))
		thickDir := ax.Scale(sp).Add(tan.Scale(-cp))

		center := math3d.Vec3{X: x, Y: cy, Z: cz}
		root := center.Add(rad.Scale(rHub))
		tip := center.Add(rad.Scale(rTip))

		hc := 0.5 * chord
		ht := 0.5 * thick
		b0 := root.Add(chordDir.Scale(-hc)).Add(thickDir.Scale(-ht))
		b1 := root.Add(chordDir.Scale(+hc)).Add(thickDir.Scale(-ht))
		b2 := root.Add(chordDir.Scale(+hc)).Add(thickDir.Scale(+ht))
		b3 := root.Add(chordDir.Scale(-hc)).Add(thickDir.Scale(+ht))

		hcTip := 0.62 * chord
		htTip := 0.35 * thick
		t0 := tip.Add(chordDir.Scale(-hcTip)).Add(thickDir.Scale(-htTip))
		t1 := tip.Add(chordDir.Scale(+hcTip)).Add(thickDir.Scale(-htTip))
		t2 := tip.Add(chordDir.Scale(+hcTip)).Add(thickDir.Scale(+htTip))
		t3 := tip.Add(chordDir.Scale(-hcTip)).Add(thickDir.Scale(+htTip))

		appendOrientedPrism(mb, b0, b1, b2, b3, t0, t1, t2, t3, compID, panelID)
	}
}

// appendTurkeyFeatherNozzle builds a convergent-divergent axisymmetric fighter
// nozzle with overlapping variable turkey-feather petals.
func appendTurkeyFeatherNozzle(
	mb *MeshBuffer,
	xStart, xEnd, cy, cz, ry, rz float64,
	nPetals int,
	compID uint32,
	panelID *uint32,
) {
	// Inner convergent-divergent core liner.
	xMid := xStart + 0.55*(xEnd-xStart)
	appendLoft(mb, cy, cz, []axialStation{
		{x: xStart, ry: ry * 0.96, rz: rz * 0.96, exp: 2},
		{x: xMid, ry: ry * 0.78, rz: rz * 0.78, exp: 2},
		{x: xEnd, ry: ry * 0.70, rz: rz * 0.70, exp: 2},
	}, nPetals*2, compID, panelID)

	// Overlapping articulated external turkey-feather petals.
	appendPetalRing(mb, xStart, xEnd, cy, cz, ry, rz, 0.76, nPetals, 0.0, false, compID, panelID)
}

// appendSawtoothNozzle builds a low-observable chevron/sawtooth serrated nozzle
// (e.g., F135 / XA100) with alternating pointed trailing petals.
func appendSawtoothNozzle(
	mb *MeshBuffer,
	xStart, xEnd, cy, cz, ry, rz float64,
	nPetals int,
	compID uint32,
	panelID *uint32,
) {
	xNeck := xStart + 0.52*(xEnd-xStart)
	appendLoft(mb, cy, cz, []axialStation{
		{x: xStart, ry: ry * 0.96, rz: rz * 0.96, exp: 2},
		{x: xNeck, ry: ry * 0.80, rz: rz * 0.80, exp: 2},
		{x: xEnd - 0.18*(xEnd-xStart), ry: ry * 0.72, rz: rz * 0.72, exp: 2},
	}, nPetals*2, compID, panelID)

	appendPetalRing(mb, xStart, xEnd, cy, cz, ry, rz, 0.74, nPetals, 0.0, true, compID, panelID)
}

// appendTVC3DNozzle builds a gimbaled 3D thrust-vectoring nozzle (e.g., AL-41F1S)
// with a spherical gimbal collar and subtly canted vectoring petals.
func appendTVC3DNozzle(
	mb *MeshBuffer,
	xStart, xEnd, cy, cz, ry, rz float64,
	nPetals int,
	compID uint32,
	panelID *uint32,
) {
	xGimbal := xStart + 0.25*(xEnd-xStart)
	appendLoft(mb, cy, cz, []axialStation{
		{x: xStart, ry: ry * 1.00, rz: rz * 1.00, exp: 2},
		{x: xGimbal, ry: ry * 0.94, rz: rz * 0.94, exp: 2},
		{x: xEnd - 0.05*(xEnd-xStart), ry: ry * 0.70, rz: rz * 0.70, exp: 2},
	}, nPetals*2, compID, panelID)

	// 6-degree downward pitch cant on the aft petals.
	appendPetalRing(mb, xGimbal, xEnd, cy, cz, ry*0.94, rz*0.94, 0.74, nPetals, -0.105, false, compID, panelID)
}

// appendStealth2DNozzle builds a rectangular 2D pitch-vectoring stealth nozzle
// (e.g., F119 / F118) with transition duct, upper/lower vectoring wedges, and side cheeks.
func appendStealth2DNozzle(
	mb *MeshBuffer,
	xStart, xEnd, cy, cz, ry, rz float64,
	compID uint32,
	panelID *uint32,
) {
	xMid := xStart + 0.45*(xEnd-xStart)
	// Transition from circular turbine duct to rectangular 2D box.
	appendLoft(mb, cy, cz, []axialStation{
		{x: xStart, ry: ry * 0.96, rz: rz * 0.96, exp: 2},
		{x: xMid, ry: ry * 0.98, rz: rz * 0.78, exp: 5},
		{x: xEnd - 0.12*(xEnd-xStart), ry: ry * 0.96, rz: rz * 0.56, exp: 7},
	}, 20, compID, panelID)

	// Upper and lower tapered 2D vectoring wedges.
	wedgeLen := xEnd - xMid
	wedgeW := 1.72 * ry
	wedgeH := 0.16 * rz
	for _, signZ := range []float64{-1.0, 1.0} {
		wc := math3d.Vec3{
			X: xMid + 0.52*wedgeLen,
			Y: cy,
			Z: cz + signZ*0.64*rz,
		}
		appendBox(mb, wc, 0.96*wedgeLen, wedgeW, wedgeH, compID, panelID)
	}
	// Left and right flat side-cheek fairings.
	for _, signY := range []float64{-1.0, 1.0} {
		sc := math3d.Vec3{
			X: xMid + 0.45*wedgeLen,
			Y: cy + signY*0.90*ry,
			Z: cz,
		}
		appendBox(mb, sc, 0.85*wedgeLen, 0.14*ry, 1.12*rz, compID, panelID)
	}
}

func appendPetalRing(
	mb *MeshBuffer,
	xStart, xEnd, cy, cz, ry, rz, exitScale float64,
	nPetals int,
	cantPitchRad float64,
	sawtooth bool,
	compID uint32,
	panelID *uint32,
) {
	dTheta := 2.0 * math.Pi / float64(nPetals)
	thick := math.Max(0.05*math.Min(ry, rz), 0.008)
	dzCant := (xEnd - xStart) * math.Sin(cantPitchRad)

	for i := 0; i < nPetals; i++ {
		th0 := float64(i)*dTheta - 0.42*dTheta
		th1 := float64(i)*dTheta + 0.42*dTheta
		thMid := float64(i) * dTheta

		c0, s0 := math.Cos(th0), math.Sin(th0)
		c1, s1 := math.Cos(th1), math.Sin(th1)
		cm, sm := math.Cos(thMid), math.Sin(thMid)

		// Base quad at xStart (outer & inner edges).
		bOut0 := math3d.Vec3{X: xStart, Y: cy + (ry+thick)*c0, Z: cz + (rz+thick)*s0}
		bOut1 := math3d.Vec3{X: xStart, Y: cy + (ry+thick)*c1, Z: cz + (rz+thick)*s1}
		bIn0 := math3d.Vec3{X: xStart, Y: cy + ry*c0, Z: cz + rz*s0}
		bIn1 := math3d.Vec3{X: xStart, Y: cy + ry*c1, Z: cz + rz*s1}

		if sawtooth {
			// Tapered chevron tip at xEnd centered on thMid.
			tOut0 := math3d.Vec3{X: xEnd, Y: cy + (ry*exitScale+thick*0.5)*math.Cos(thMid-0.08*dTheta), Z: cz + (rz*exitScale+thick*0.5)*math.Sin(thMid-0.08*dTheta) + dzCant}
			tOut1 := math3d.Vec3{X: xEnd, Y: cy + (ry*exitScale+thick*0.5)*math.Cos(thMid+0.08*dTheta), Z: cz + (rz*exitScale+thick*0.5)*math.Sin(thMid+0.08*dTheta) + dzCant}
			tIn0 := math3d.Vec3{X: xEnd, Y: cy + ry*exitScale*cm, Z: cz + rz*exitScale*sm + dzCant}
			tIn1 := tIn0.Add(math3d.Vec3{X: 0, Y: -sm * thick * 0.25, Z: cm * thick * 0.25})
			// Ensure positive outward orientation: (b0..b3) -> (t0..t3) along +X.
			appendOrientedPrism(mb, bIn0, bOut0, bOut1, bIn1, tIn0, tOut0, tOut1, tIn1, compID, panelID)
			continue
		}

		tOut0 := math3d.Vec3{X: xEnd, Y: cy + (ry*exitScale+thick*0.7)*c0, Z: cz + (rz*exitScale+thick*0.7)*s0 + dzCant}
		tOut1 := math3d.Vec3{X: xEnd, Y: cy + (ry*exitScale+thick*0.7)*c1, Z: cz + (rz*exitScale+thick*0.7)*s1 + dzCant}
		tIn0 := math3d.Vec3{X: xEnd, Y: cy + ry*exitScale*c0, Z: cz + rz*exitScale*s0 + dzCant}
		tIn1 := math3d.Vec3{X: xEnd, Y: cy + ry*exitScale*c1, Z: cz + rz*exitScale*s1 + dzCant}

		appendOrientedPrism(mb, bIn0, bOut0, bOut1, bIn1, tIn0, tOut0, tOut1, tIn1, compID, panelID)
	}
}

// appendTubeSegment builds a closed outward-CCW-wound frustum tube from p0 to p1.
func appendTubeSegment(
	mb *MeshBuffer,
	p0, p1 math3d.Vec3,
	r0, r1 float64,
	nSeg int,
	compID uint32,
	panelID *uint32,
) {
	axis := p1.Sub(p0)
	if axis.Dot(axis) < 1e-12 || nSeg < 3 {
		return
	}
	u := axis.Normalized()
	ref := math3d.Vec3{X: 0, Y: 0, Z: 1}
	if math.Abs(u.Dot(ref)) > 0.9 {
		ref = math3d.Vec3{X: 0, Y: 1, Z: 0}
	}
	v := ref.Cross(u).Normalized()
	w := u.Cross(v).Normalized()
	// Right-handed: v x w = u (along p0 -> p1).

	ring0 := make([]math3d.Vec3, nSeg)
	ring1 := make([]math3d.Vec3, nSeg)
	for k := 0; k < nSeg; k++ {
		th := 2.0 * math.Pi * float64(k) / float64(nSeg)
		dir := v.Scale(math.Cos(th)).Add(w.Scale(math.Sin(th)))
		ring0[k] = p0.Add(dir.Scale(r0))
		ring1[k] = p1.Add(dir.Scale(r1))
	}
	for k := 0; k < nSeg; k++ {
		kn := (k + 1) % nSeg
		appendQuad(mb, ring0[k], ring0[kn], ring1[kn], ring1[k], compID, panelID)
		appendTri(mb, p0, ring0[kn], ring0[k], compID, *panelID)
		*panelID++
		appendTri(mb, p1, ring1[k], ring1[kn], compID, *panelID)
		*panelID++
	}
}

// appendTwistedPropeller builds nBlades multi-station twisted airfoil propeller blades.
func appendTwistedPropeller(
	mb *MeshBuffer,
	x, cy, cz, rHub, rTip float64,
	nBlades int,
	compID uint32,
	panelID *uint32,
) {
	if rTip <= rHub+1e-4 {
		return
	}
	const nSpan = 4
	center := math3d.Vec3{X: x, Y: cy, Z: cz}
	maxChord := 0.14 * rTip

	for i := 0; i < nBlades; i++ {
		th := 2.0 * math.Pi * float64(i) / float64(nBlades)
		rad := math3d.Vec3{X: 0, Y: math.Cos(th), Z: math.Sin(th)}
		tan := math3d.Vec3{X: 0, Y: -math.Sin(th), Z: math.Cos(th)}
		ax := math3d.Vec3{X: 1, Y: 0, Z: 0}

		var loops [nSpan + 1][4]math3d.Vec3
		for s := 0; s <= nSpan; s++ {
			u := float64(s) / float64(nSpan)
			r := rHub + u*(rTip-rHub)
			// Elliptic-tapered chord distribution peaking at 45% span.
			chordFrac := 0.52 + 0.55*math.Sin(math.Pi*math.Pow(u, 0.72))
			if s == nSpan {
				chordFrac = 0.34
			}
			hc := 0.5 * maxChord * chordFrac
			ht := 0.5 * math.Max(maxChord*(0.16-0.11*u), 0.004)
			// Blade twist from 42 deg at root down to 18 deg at tip.
			pitch := (42.0 - 24.0*u) * math.Pi / 180.0
			cp, sp := math.Cos(pitch), math.Sin(pitch)

			chordDir := ax.Scale(cp).Add(tan.Scale(sp))
			thickDir := ax.Scale(sp).Add(tan.Scale(-cp))
			secCenter := center.Add(rad.Scale(r))

			loops[s][0] = secCenter.Add(chordDir.Scale(-hc)).Add(thickDir.Scale(-ht))
			loops[s][1] = secCenter.Add(chordDir.Scale(+hc)).Add(thickDir.Scale(-ht))
			loops[s][2] = secCenter.Add(chordDir.Scale(+hc)).Add(thickDir.Scale(+ht))
			loops[s][3] = secCenter.Add(chordDir.Scale(-hc)).Add(thickDir.Scale(+ht))
		}
		for s := 0; s < nSpan; s++ {
			b, t := loops[s], loops[s+1]
			appendOrientedPrism(mb, b[0], b[1], b[2], b[3], t[0], t[1], t[2], t[3], compID, panelID)
		}
	}
}
