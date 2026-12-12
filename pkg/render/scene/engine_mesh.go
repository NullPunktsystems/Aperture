package scene

import (
	"image/color"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

var (
	colorEngineCasing   = color.RGBA{R: 84, G: 92, B: 102, A: 255}
	colorEngineFan      = color.RGBA{R: 196, G: 206, B: 218, A: 255}
	colorEngineGearbox  = color.RGBA{R: 52, G: 58, B: 68, A: 255}
	colorEngineHotDuct  = color.RGBA{R: 76, G: 58, B: 48, A: 255}
	colorEngineFuelPipe = color.RGBA{R: 198, G: 158, B: 88, A: 255}
	colorEngineNozzle   = color.RGBA{R: 34, G: 38, B: 44, A: 255}
	colorEngineCowl     = color.RGBA{R: 194, G: 202, B: 212, A: 255}
	colorEngineProp     = color.RGBA{R: 43, G: 48, B: 56, A: 255}
	colorEngineSpinner  = color.RGBA{R: 208, G: 216, B: 224, A: 255}
)

type axialStation struct {
	x   float64
	ry  float64
	rz  float64
	exp float64 // <= 2 gives ellipse, > 2 gives superellipse (rounded rectangle)
}

type annularStation struct {
	x    float64
	outY float64
	outZ float64
	inY  float64
	inZ  float64
	exp  float64 // <= 2 gives ellipse, > 2 gives superellipse (rounded rectangle)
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

	// Resolve embedded Blender 5.1.1 multi-material asset for every engine architecture
	// (turbofan, stealth 2D/3D TVC, high-BPR, VTOL Pegasus, turboprop, piston-prop, ramjet).
	embeddedAsset := ResolveEmbeddedAssetForHardware(
		item.CatalogID,
		string(hardware.CategoryEngine),
		string(style),
	)

	centers := item.InstanceCenters()
	rots := item.InstanceRotations()
	parts := make([]MovingPartMesh, 0, len(centers)*6)

	for i, c := range centers {
		rot := rots[i]
		if embeddedAsset != "" {
			if embParts, err := LoadEmbeddedAssetParts(
				embeddedAsset,
				math3d.Vec3{X: L, Y: W, Z: H},
				c,
				rot,
				compID,
				external,
			); err == nil && len(embParts) > 0 {
				parts = append(parts, embParts...)
				continue
			}
		}

		var proc []MovingPartMesh
		switch style {
		case hardware.NozzleHighBPRCowl:
			proc = buildHighBPRParts(c, L, W, H, compID, external)
		case hardware.NozzleVTOL4Nozzle:
			proc = buildVTOL4NozzleParts(c, L, W, H, compID, external)
		case hardware.NozzleTurboprop, hardware.NozzlePistonProp:
			proc = buildPropEngineParts(c, L, W, H, spec, style, compID, external)
		default:
			proc = buildFighterTurbofanParts(c, L, W, H, style, compID, external)
		}
		if rot.X != 0 || rot.Y != 0 || rot.Z != 0 {
			for j := range proc {
				rotateMeshBufferAbout(proc[j].Mesh, c, rot)
			}
		}
		parts = append(parts, proc...)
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
	out.ComputeSmoothNormals(defaultSmoothCreaseAngleDeg)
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
	mb.ComputeSmoothNormals(defaultSmoothCreaseAngleDeg)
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
	panelID := uint32(1)

	// 1. Fan & Intake: tangent-ogive conical spinner, 20 twisted wide-chord
	//    titanium fan blades, and 16 counter-pitched outlet guide stator vanes.
	fanMB := &MeshBuffer{BBox: math3d.EmptyBBox3()}
	appendLoft(fanMB, c.Y, c.Z, []axialStation{
		{x: x0 + 0.010*L, ry: 0.014 * ry, rz: 0.014 * rz, exp: 2},
		{x: x0 + 0.036*L, ry: 0.135 * ry, rz: 0.135 * rz, exp: 2},
		{x: x0 + 0.072*L, ry: 0.235 * ry, rz: 0.235 * rz, exp: 2},
		{x: x0 + 0.114*L, ry: 0.295 * ry, rz: 0.295 * rz, exp: 2},
	}, 18, compID, &panelID)
	appendTwistedFanBlades(
		fanMB,
		x0+0.074*L, c.Y, c.Z,
		0.26*rMean, 0.87*rMean, 0.052*L,
		20,
		52.0*math.Pi/180.0, 24.0*math.Pi/180.0,
		compID, &panelID,
	)
	appendFanBlades(
		fanMB,
		x0+0.126*L, c.Y, c.Z,
		0.33*rMean, 0.87*rMean, 0.025*L,
		16,
		-18.0*math.Pi/180.0,
		compID, &panelID,
	)

	// 2. Stepped Titanium/Inconel Split-Flange Cases: rolled aerodynamic intake
	//    lip + hollow flanged fan containment shroud + stepped LPC/HPC/Combustor/
	//    HPT/LPT cases + hollow afterburner augmentation case.
	caseMB := &MeshBuffer{BBox: math3d.EmptyBBox3()}
	appendAnnularLoft(caseMB, c.Y, c.Z, []annularStation{
		{x: x0 + 0.000*L, outY: 0.94 * ry, outZ: 0.94 * rz, inY: 0.90 * ry, inZ: 0.90 * rz},
		{x: x0 + 0.012*L, outY: 0.99 * ry, outZ: 0.99 * rz, inY: 0.88 * ry, inZ: 0.88 * rz},
		{x: x0 + 0.032*L, outY: 0.99 * ry, outZ: 0.99 * rz, inY: 0.88 * ry, inZ: 0.88 * rz},
		{x: x0 + 0.040*L, outY: 0.94 * ry, outZ: 0.94 * rz, inY: 0.88 * ry, inZ: 0.88 * rz},
		{x: x0 + 0.144*L, outY: 0.95 * ry, outZ: 0.95 * rz, inY: 0.88 * ry, inZ: 0.88 * rz},
		{x: x0 + 0.150*L, outY: 1.02 * ry, outZ: 1.02 * rz, inY: 0.88 * ry, inZ: 0.88 * rz},
		{x: x0 + 0.164*L, outY: 1.02 * ry, outZ: 1.02 * rz, inY: 0.88 * ry, inZ: 0.88 * rz},
	}, 24, compID, &panelID)
	appendLoft(caseMB, c.Y, c.Z, []axialStation{
		{x: x0 + 0.156*L, ry: 0.90 * ry, rz: 0.90 * rz, exp: 2}, // LPC front bulkhead behind OGVs
		{x: x0 + 0.252*L, ry: 0.86 * ry, rz: 0.86 * rz, exp: 2}, // LPC aft
		{x: x0 + 0.258*L, ry: 0.95 * ry, rz: 0.95 * rz, exp: 2}, // LPC/HPC bolted flange
		{x: x0 + 0.272*L, ry: 0.95 * ry, rz: 0.95 * rz, exp: 2},
		{x: x0 + 0.278*L, ry: 0.82 * ry, rz: 0.82 * rz, exp: 2}, // HPC front
		{x: x0 + 0.330*L, ry: 0.85 * ry, rz: 0.85 * rz, exp: 2}, // HPC stiffening rib 1
		{x: x0 + 0.340*L, ry: 0.80 * ry, rz: 0.80 * rz, exp: 2},
		{x: x0 + 0.380*L, ry: 0.83 * ry, rz: 0.83 * rz, exp: 2}, // HPC stiffening rib 2
		{x: x0 + 0.390*L, ry: 0.78 * ry, rz: 0.78 * rz, exp: 2},
		{x: x0 + 0.428*L, ry: 0.79 * ry, rz: 0.79 * rz, exp: 2}, // HPC aft
		{x: x0 + 0.434*L, ry: 0.93 * ry, rz: 0.93 * rz, exp: 2}, // HPC/Combustor bolted flange
		{x: x0 + 0.448*L, ry: 0.93 * ry, rz: 0.93 * rz, exp: 2},
		{x: x0 + 0.456*L, ry: 0.84 * ry, rz: 0.84 * rz, exp: 2}, // Combustor diffuser
		{x: x0 + 0.512*L, ry: 0.88 * ry, rz: 0.88 * rz, exp: 2}, // Combustor bulge
		{x: x0 + 0.562*L, ry: 0.85 * ry, rz: 0.85 * rz, exp: 2},
		{x: x0 + 0.568*L, ry: 0.94 * ry, rz: 0.94 * rz, exp: 2}, // Combustor/HPT bolted flange
		{x: x0 + 0.582*L, ry: 0.94 * ry, rz: 0.94 * rz, exp: 2},
		{x: x0 + 0.588*L, ry: 0.86 * ry, rz: 0.86 * rz, exp: 2}, // HPT case
		{x: x0 + 0.642*L, ry: 0.86 * ry, rz: 0.86 * rz, exp: 2},
		{x: x0 + 0.648*L, ry: 0.94 * ry, rz: 0.94 * rz, exp: 2}, // HPT/LPT bolted flange
		{x: x0 + 0.662*L, ry: 0.94 * ry, rz: 0.94 * rz, exp: 2},
		{x: x0 + 0.668*L, ry: 0.88 * ry, rz: 0.88 * rz, exp: 2}, // LPT case
		{x: x0 + 0.710*L, ry: 0.88 * ry, rz: 0.88 * rz, exp: 2},
		{x: x0 + 0.716*L, ry: 0.95 * ry, rz: 0.95 * rz, exp: 2}, // LPT/AB bolted flange
		{x: x0 + 0.728*L, ry: 0.95 * ry, rz: 0.95 * rz, exp: 2},
	}, 24, compID, &panelID)
	appendAnnularLoft(caseMB, c.Y, c.Z, []annularStation{
		{x: x0 + 0.724*L, outY: 0.88 * ry, outZ: 0.88 * rz, inY: 0.80 * ry, inZ: 0.80 * rz}, // Afterburner case
		{x: x0 + 0.758*L, outY: 0.91 * ry, outZ: 0.91 * rz, inY: 0.80 * ry, inZ: 0.80 * rz}, // AB stiffening rib
		{x: x0 + 0.768*L, outY: 0.88 * ry, outZ: 0.88 * rz, inY: 0.80 * ry, inZ: 0.80 * rz},
		{x: x0 + 0.784*L, outY: 0.95 * ry, outZ: 0.95 * rz, inY: 0.80 * ry, inZ: 0.80 * rz}, // AB/Nozzle flange
		{x: x0 + 0.798*L, outY: 0.95 * ry, outZ: 0.95 * rz, inY: 0.80 * ry, inZ: 0.80 * rz},
	}, 24, compID, &panelID)
	appendFlangeBoltBosses(caseMB, x0+0.157*L, c.Y, c.Z, 1.01*ry, 1.01*rz, 0.013*L, 10, compID, &panelID)
	appendFlangeBoltBosses(caseMB, x0+0.265*L, c.Y, c.Z, 0.94*ry, 0.94*rz, 0.012*L, 10, compID, &panelID)
	appendFlangeBoltBosses(caseMB, x0+0.441*L, c.Y, c.Z, 0.92*ry, 0.92*rz, 0.012*L, 10, compID, &panelID)
	appendFlangeBoltBosses(caseMB, x0+0.575*L, c.Y, c.Z, 0.93*ry, 0.93*rz, 0.012*L, 10, compID, &panelID)
	appendFlangeBoltBosses(caseMB, x0+0.722*L, c.Y, c.Z, 0.94*ry, 0.94*rz, 0.012*L, 10, compID, &panelID)
	for _, side := range []float64{-1.0, 1.0} {
		railCenter := math3d.Vec3{X: x0 + 0.34*L, Y: c.Y + side*0.84*ry, Z: c.Z}
		appendBox(caseMB, railCenter, 0.16*L, 0.05*ry, 0.045*rz, compID, &panelID)
	}

	// 3. Afterburner Interior & Flameholder (Dark Inconel): deep recessed
	//    corrugated cooling liner, central LPT turbine exhaust bullet cone,
	//    2 concentric V-gutter flameholder rings, and 8 radial spraybar struts.
	hotMB := &MeshBuffer{BBox: math3d.EmptyBBox3()}
	appendAfterburnerInterior(hotMB, x0, L, c.Y, c.Z, 0.88*ry, 0.88*rz, compID, &panelID)

	// 4. External Plumbing & VSV Hardware: combustor & AB fuel manifold rings,
	//    contoured longitudinal bleed-air / oil transfer tubes with clamp collars,
	//    and HPC Variable Stator Vane (VSV) actuator rings & linkage bars.
	pipeMB := &MeshBuffer{BBox: math3d.EmptyBBox3()}
	appendExternalPlumbingAndVSV(pipeMB, x0, L, c.Y, c.Z, ry, rz, compID, &panelID)

	// 5. Accessory Gearbox (AGB) & FADEC: contoured ventral cast housing, radial
	//    tower shaft, starter-generator drum, dual pump canisters, finned FADEC.
	gbMB := &MeshBuffer{BBox: math3d.EmptyBBox3()}
	appendAccessoryGearboxAndFADEC(gbMB, x0, L, c.Y, c.Z, ry, rz, compID, &panelID)

	// 6. Articulated Exhaust Nozzle Mechanism: 2D stealth thrust-vectoring or
	//    16-petal articulated overlapping convergent-divergent nozzle with
	//    master actuator sync ring and 16 slender hydraulic pushrods.
	nozMB := &MeshBuffer{BBox: math3d.EmptyBBox3()}
	switch style {
	case hardware.NozzleStealthSawtooth:
		appendSawtoothNozzle(nozMB, x0+0.785*L, x0+L, c.Y, c.Z, 0.90*ry, 0.90*rz, 16, compID, &panelID)
	case hardware.NozzleStealth2D:
		appendStealth2DNozzle(nozMB, x0+0.780*L, x0+L, c.Y, c.Z, 0.92*ry, 0.92*rz, compID, &panelID)
	case hardware.NozzleTVC3D:
		appendTVC3DNozzle(nozMB, x0+0.785*L, x0+L, c.Y, c.Z, 0.90*ry, 0.90*rz, 16, compID, &panelID)
	default:
		appendTurkeyFeatherNozzle(nozMB, x0+0.785*L, x0+L, c.Y, c.Z, 0.90*ry, 0.90*rz, 16, compID, &panelID)
	}

	return []MovingPartMesh{
		makePart(fanMB, "hw_engine_fan", colorEngineFan, external),
		makePart(caseMB, "hw_engine_core", colorEngineCasing, external),
		makePart(hotMB, "hw_engine_flameholder", colorEngineHotDuct, external),
		makePart(pipeMB, "hw_engine_pipes", colorEngineFuelPipe, external),
		makePart(gbMB, "hw_engine_gearbox", colorEngineGearbox, external),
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

// appendAnnularLoft builds a closed, thick-walled hollow outward-CCW-wound
// shell connecting outer and inner concentric rings with forward and aft rims.
func appendAnnularLoft(
	mb *MeshBuffer,
	cy, cz float64,
	stations []annularStation,
	nSeg int,
	compID uint32,
	panelID *uint32,
) {
	if len(stations) < 2 || nSeg < 3 {
		return
	}
	outRings := make([][]math3d.Vec3, len(stations))
	inRings := make([][]math3d.Vec3, len(stations))
	for i, st := range stations {
		exp := st.exp
		if exp < 2.0 {
			exp = 2.0
		}
		outRings[i] = evalStationRing(st.x, cy, cz, st.outY, st.outZ, exp, nSeg)
		inRings[i] = evalStationRing(st.x, cy, cz, st.inY, st.inZ, exp, nSeg)
	}
	for i := 0; i < len(stations)-1; i++ {
		o0, o1 := outRings[i], outRings[i+1]
		n0, n1 := inRings[i], inRings[i+1]
		for k := 0; k < nSeg; k++ {
			kn := (k + 1) % nSeg
			// Outer wall (+radial outward)
			appendQuad(mb, o0[k], o0[kn], o1[kn], o1[k], compID, panelID)
			// Inner wall (-radial outward into bore)
			appendQuad(mb, n0[k], n1[k], n1[kn], n0[kn], compID, panelID)
		}
	}
	// Forward annular rim (-X outward): (+theta) x (+radial) = -X.
	oFirst, nFirst := outRings[0], inRings[0]
	for k := 0; k < nSeg; k++ {
		kn := (k + 1) % nSeg
		appendQuad(mb, nFirst[k], nFirst[kn], oFirst[kn], oFirst[k], compID, panelID)
	}
	// Aft annular rim (+X outward): (+theta) x (-radial) = +X.
	last := len(stations) - 1
	oLast, nLast := outRings[last], inRings[last]
	for k := 0; k < nSeg; k++ {
		kn := (k + 1) % nSeg
		appendQuad(mb, oLast[k], oLast[kn], nLast[kn], nLast[k], compID, panelID)
	}
}

// appendTorusRing builds a closed outward-CCW-wound elliptical torus centered at
// (x, cy, cz) with major radii (majorRY, majorRZ) and circular tube radius minorR.
func appendTorusRing(
	mb *MeshBuffer,
	x, cy, cz, majorRY, majorRZ, minorR float64,
	nRing, nTube int,
	compID uint32,
	panelID *uint32,
) {
	if nRing < 3 || nTube < 3 || minorR <= 1e-6 {
		return
	}
	pts := make([][]math3d.Vec3, nRing)
	for i := 0; i < nRing; i++ {
		th := 2.0 * math.Pi * float64(i) / float64(nRing)
		ct, st := math.Cos(th), math.Sin(th)
		cx := x
		cyRing := cy + majorRY*ct
		czRing := cz + majorRZ*st

		pts[i] = make([]math3d.Vec3, nTube)
		for j := 0; j < nTube; j++ {
			phi := 2.0 * math.Pi * float64(j) / float64(nTube)
			cp, sp := math.Cos(phi), math.Sin(phi)
			pts[i][j] = math3d.Vec3{
				X: cx + minorR*sp,
				Y: cyRing + minorR*cp*ct,
				Z: czRing + minorR*cp*st,
			}
		}
	}
	for i := 0; i < nRing; i++ {
		in := (i + 1) % nRing
		for j := 0; j < nTube; j++ {
			jn := (j + 1) % nTube
			// (+dtheta) x (+dphi) = outward surface normal.
			appendQuad(mb, pts[i][j], pts[in][j], pts[in][jn], pts[i][jn], compID, panelID)
		}
	}
}

// appendFlangeBoltBosses places nBosses radial bolt lugs around a circumferential
// split flange at axial station x.
func appendFlangeBoltBosses(
	mb *MeshBuffer,
	x, cy, cz, ry, rz, axialW float64,
	nBosses int,
	compID uint32,
	panelID *uint32,
) {
	if nBosses < 1 {
		return
	}
	rMean := 0.5 * (ry + rz)
	halfX := 0.52 * axialW
	halfT := math.Max(0.036*rMean, 0.005)
	radialH := math.Max(0.042*rMean, 0.006)
	embed := 0.015 * rMean
	ax := math3d.Vec3{X: 1, Y: 0, Z: 0}

	for i := 0; i < nBosses; i++ {
		th := 2.0 * math.Pi * float64(i) / float64(nBosses)
		ct, st := math.Cos(th), math.Sin(th)
		tan := math3d.Vec3{X: 0, Y: -st, Z: ct}

		baseC := math3d.Vec3{X: x, Y: cy + (ry-embed)*ct, Z: cz + (rz-embed)*st}
		topC := math3d.Vec3{X: x, Y: cy + (ry+radialH)*ct, Z: cz + (rz+radialH)*st}

		// Right-handed: (+tan) x (+ax) = +rad (base -> top).
		b0 := baseC.Add(tan.Scale(-halfT)).Add(ax.Scale(-halfX))
		b1 := baseC.Add(tan.Scale(+halfT)).Add(ax.Scale(-halfX))
		b2 := baseC.Add(tan.Scale(+halfT)).Add(ax.Scale(+halfX))
		b3 := baseC.Add(tan.Scale(-halfT)).Add(ax.Scale(+halfX))

		t0 := topC.Add(tan.Scale(-0.82 * halfT)).Add(ax.Scale(-0.85 * halfX))
		t1 := topC.Add(tan.Scale(+0.82 * halfT)).Add(ax.Scale(-0.85 * halfX))
		t2 := topC.Add(tan.Scale(+0.82 * halfT)).Add(ax.Scale(+0.85 * halfX))
		t3 := topC.Add(tan.Scale(-0.82 * halfT)).Add(ax.Scale(+0.85 * halfX))

		appendOrientedPrism(mb, b0, b1, b2, b3, t0, t1, t2, t3, compID, panelID)
	}
}

// appendTwistedFanBlades appends nBlades wide-chord, spanwise-twisted titanium
// fan blades radiating from rHub to rTip with 2 spanwise segments (root/mid/tip).
func appendTwistedFanBlades(
	mb *MeshBuffer,
	x, cy, cz, rHub, rTip, chord float64,
	nBlades int,
	rootPitchRad, tipPitchRad float64,
	compID uint32,
	panelID *uint32,
) {
	if nBlades < 1 || rTip <= rHub+1e-4 {
		return
	}
	const nSpan = 2
	center := math3d.Vec3{X: x, Y: cy, Z: cz}
	ax := math3d.Vec3{X: 1, Y: 0, Z: 0}

	for i := 0; i < nBlades; i++ {
		th := 2.0 * math.Pi * float64(i) / float64(nBlades)
		rad := math3d.Vec3{X: 0, Y: math.Cos(th), Z: math.Sin(th)}
		tan := math3d.Vec3{X: 0, Y: -math.Sin(th), Z: math.Cos(th)}

		var loops [nSpan + 1][4]math3d.Vec3
		for s := 0; s <= nSpan; s++ {
			u := float64(s) / float64(nSpan)
			r := rHub + u*(rTip-rHub)
			pitch := rootPitchRad + u*(tipPitchRad-rootPitchRad)
			cp, sp := math.Cos(pitch), math.Sin(pitch)

			// Right-handed frame: chordDir x thickDir = +rad.
			chordDir := ax.Scale(cp).Add(tan.Scale(sp))
			thickDir := ax.Scale(sp).Add(tan.Scale(-cp))

			// Wide-chord profile widest at mid-span with subtle forward sweep.
			hc := 0.5 * chord * (0.86 + 0.28*math.Sin(math.Pi*u))
			ht := 0.5 * math.Max(chord*(0.15-0.08*u), 0.0035)
			sweepX := -0.14 * chord * math.Sin(math.Pi*u)
			secC := center.Add(rad.Scale(r)).Add(ax.Scale(sweepX))

			loops[s][0] = secC.Add(chordDir.Scale(-hc)).Add(thickDir.Scale(-ht))
			loops[s][1] = secC.Add(chordDir.Scale(+hc)).Add(thickDir.Scale(-ht))
			loops[s][2] = secC.Add(chordDir.Scale(+hc)).Add(thickDir.Scale(+ht))
			loops[s][3] = secC.Add(chordDir.Scale(-hc)).Add(thickDir.Scale(+ht))
		}
		// Root cap (-rad) and tip cap (+rad).
		b := loops[0]
		appendQuad(mb, b[0], b[3], b[2], b[1], compID, panelID)
		t := loops[nSpan]
		appendQuad(mb, t[0], t[1], t[2], t[3], compID, panelID)
		// Side skins connecting root -> mid -> tip without internal cap faces.
		for s := 0; s < nSpan; s++ {
			l0, l1 := loops[s], loops[s+1]
			for k := 0; k < 4; k++ {
				kn := (k + 1) % 4
				appendQuad(mb, l0[k], l0[kn], l1[kn], l1[k], compID, panelID)
			}
		}
	}
}

// appendExternalPlumbingAndVSV builds combustor & afterburner fuel manifold rings,
// contoured longitudinal bleed-air / oil transfer tubes with clamp collars, and
// HPC Variable Stator Vane (VSV) actuator sync rings & linkage bars.
func appendExternalPlumbingAndVSV(
	mb *MeshBuffer,
	x0, L, cy, cz, ry, rz float64,
	compID uint32,
	panelID *uint32,
) {
	rMean := 0.5 * (ry + rz)
	manifoldR := math.Max(0.020*rMean, 0.004)

	// Combustor and Afterburner circumferential fuel manifold rings hugging casing.
	appendTorusRing(mb, x0+0.505*L, cy, cz, 0.90*ry, 0.90*rz, manifoldR, 20, 5, compID, panelID)
	appendTorusRing(mb, x0+0.748*L, cy, cz, 0.91*ry, 0.91*rz, manifoldR, 20, 5, compID, panelID)

	// 4 contoured longitudinal bleed-air / fuel / oil transfer tubes hugging the
	// stepped compressor and combustor flanks with clamp collars.
	tubeR := math.Max(0.015*rMean, 0.0035)
	clampSize := 2.2 * tubeR
	tubeAngles := []float64{
		34.0 * math.Pi / 180.0,
		146.0 * math.Pi / 180.0,
		214.0 * math.Pi / 180.0,
		326.0 * math.Pi / 180.0,
	}
	for _, th := range tubeAngles {
		ct, st := math.Cos(th), math.Sin(th)
		p0 := math3d.Vec3{X: x0 + 0.175*L, Y: cy + 0.92*ry*ct, Z: cz + 0.92*rz*st}
		p1 := math3d.Vec3{X: x0 + 0.345*L, Y: cy + 0.85*ry*ct, Z: cz + 0.85*rz*st}
		p2 := math3d.Vec3{X: x0 + 0.505*L, Y: cy + 0.90*ry*ct, Z: cz + 0.90*rz*st}
		p3 := math3d.Vec3{X: x0 + 0.748*L, Y: cy + 0.91*ry*ct, Z: cz + 0.91*rz*st}
		appendTubeSegment(mb, p0, p1, tubeR, tubeR, 5, compID, panelID)
		appendTubeSegment(mb, p1, p2, tubeR, tubeR, 5, compID, panelID)
		appendTubeSegment(mb, p2, p3, tubeR, tubeR, 5, compID, panelID)

		// Clamp collars securing each transfer line to the casing.
		for _, pt := range []math3d.Vec3{p1, {X: x0 + 0.625*L, Y: cy + 0.905*ry*ct, Z: cz + 0.905*rz*st}} {
			appendBox(mb, pt, clampSize*1.2, clampSize, clampSize, compID, panelID)
		}
	}

	// Variable Stator Vane (VSV) actuator sync rings hugging the HPC waist.
	vsvR := math.Max(0.012*rMean, 0.003)
	vsvStations := []struct {
		xFrac float64
		rFrac float64
	}{
		{xFrac: 0.305, rFrac: 0.84},
		{xFrac: 0.356, rFrac: 0.82},
		{xFrac: 0.408, rFrac: 0.82},
	}
	for _, st := range vsvStations {
		appendTorusRing(mb, x0+st.xFrac*L, cy, cz, st.rFrac*ry, st.rFrac*rz, vsvR, 20, 4, compID, panelID)
	}

	// Port & starboard VSV linkage bars + hydraulic bellcrank actuators.
	for _, side := range []float64{-1.0, 1.0} {
		barC := math3d.Vec3{
			X: x0 + 0.356*L,
			Y: cy + side*0.86*ry,
			Z: cz + 0.22*rz,
		}
		appendBox(mb, barC, 0.13*L, 0.030*ry, 0.034*rz, compID, panelID)

		actP0 := math3d.Vec3{X: x0 + 0.26*L, Y: cy + side*0.89*ry, Z: cz + 0.22*rz}
		actP1 := math3d.Vec3{X: x0 + 0.34*L, Y: cy + side*0.87*ry, Z: cz + 0.22*rz}
		appendTubeSegment(mb, actP0, actP1, 0.024*rMean, 0.020*rMean, 5, compID, panelID)
	}
}

// appendAccessoryGearboxAndFADEC builds a contoured ventral cast AGB housing,
// radial tower shaft, starter-generator drum, dual fuel/hydraulic pump canisters,
// and a finned FADEC electronics module hugging the casing.
func appendAccessoryGearboxAndFADEC(
	mb *MeshBuffer,
	x0, L, cy, cz, ry, rz float64,
	compID uint32,
	panelID *uint32,
) {
	rMean := 0.5 * (ry + rz)

	// Contoured ventral cast AGB housing (superellipse saddle flush under compressor waist).
	appendLoft(mb, cy, cz-0.84*rz, []axialStation{
		{x: x0 + 0.19*L, ry: 0.32 * ry, rz: 0.12 * rz, exp: 3.5},
		{x: x0 + 0.25*L, ry: 0.46 * ry, rz: 0.17 * rz, exp: 3.5},
		{x: x0 + 0.36*L, ry: 0.44 * ry, rz: 0.17 * rz, exp: 3.5},
		{x: x0 + 0.43*L, ry: 0.30 * ry, rz: 0.12 * rz, exp: 3.5},
	}, 14, compID, panelID)

	// Vertical radial tower shaft driving the AGB from the high-pressure spool.
	appendTubeSegment(
		mb,
		math3d.Vec3{X: x0 + 0.30*L, Y: cy, Z: cz - 0.62*rz},
		math3d.Vec3{X: x0 + 0.30*L, Y: cy, Z: cz - 0.85*rz},
		0.072*rMean, 0.082*rMean,
		8, compID, panelID,
	)

	// Starter-generator drum mounted on the aft-port pad of the AGB.
	appendTubeSegment(
		mb,
		math3d.Vec3{X: x0 + 0.34*L, Y: cy - 0.32*ry, Z: cz - 0.84*rz},
		math3d.Vec3{X: x0 + 0.47*L, Y: cy - 0.32*ry, Z: cz - 0.84*rz},
		0.12*rMean, 0.11*rMean,
		10, compID, panelID,
	)

	// Fuel and hydraulic pump canisters on the forward/aft starboard AGB pads.
	appendTubeSegment(
		mb,
		math3d.Vec3{X: x0 + 0.21*L, Y: cy + 0.30*ry, Z: cz - 0.85*rz},
		math3d.Vec3{X: x0 + 0.31*L, Y: cy + 0.30*ry, Z: cz - 0.85*rz},
		0.090*rMean, 0.085*rMean,
		8, compID, panelID,
	)
	appendTubeSegment(
		mb,
		math3d.Vec3{X: x0 + 0.35*L, Y: cy + 0.28*ry, Z: cz - 0.85*rz},
		math3d.Vec3{X: x0 + 0.45*L, Y: cy + 0.28*ry, Z: cz - 0.85*rz},
		0.100*rMean, 0.090*rMean,
		8, compID, panelID,
	)

	// Finned FADEC electronics module hugging the lower-port fan/LPC flank.
	fadecC := math3d.Vec3{X: x0 + 0.24*L, Y: cy - 0.80*ry, Z: cz - 0.38*rz}
	fadecL, fadecW, fadecH := 0.13*L, 0.10*ry, 0.30*rz
	appendBox(mb, fadecC, fadecL, fadecW, fadecH, compID, panelID)
	for i := 0; i < 4; i++ {
		zOff := (-0.36 + 0.24*float64(i)) * fadecH
		finC := math3d.Vec3{
			X: fadecC.X,
			Y: fadecC.Y - 0.62*fadecW,
			Z: fadecC.Z + zOff,
		}
		appendBox(mb, finC, 0.90*fadecL, 0.32*fadecW, 0.09*fadecH, compID, panelID)
	}
}

// appendAfterburnerInterior builds real 3D jet afterburner hardware recessed
// inside the hollow exhaust duct: a dark corrugated cooling liner, central LPT
// turbine exhaust bullet cone, 2 concentric V-gutter flameholder rings, and 8
// radial fuel spraybar struts connecting the cone to the outer flameholder.
func appendAfterburnerInterior(
	mb *MeshBuffer,
	x0, L, cy, cz, ry, rz float64,
	compID uint32,
	panelID *uint32,
) {
	rMean := 0.5 * (ry + rz)

	// 1. Deep recessed dark corrugated afterburner cooling liner extending forward
	//    from the nozzle throat to the LPT exit bulkhead.
	appendAnnularLoft(mb, cy, cz, []annularStation{
		{x: x0 + 0.720*L, outY: 0.88 * ry, outZ: 0.88 * rz, inY: 0.81 * ry, inZ: 0.81 * rz},
		{x: x0 + 0.744*L, outY: 0.88 * ry, outZ: 0.88 * rz, inY: 0.77 * ry, inZ: 0.77 * rz},
		{x: x0 + 0.768*L, outY: 0.88 * ry, outZ: 0.88 * rz, inY: 0.81 * ry, inZ: 0.81 * rz},
		{x: x0 + 0.792*L, outY: 0.88 * ry, outZ: 0.88 * rz, inY: 0.77 * ry, inZ: 0.77 * rz},
		{x: x0 + 0.816*L, outY: 0.88 * ry, outZ: 0.88 * rz, inY: 0.80 * ry, inZ: 0.80 * rz},
	}, 20, compID, panelID)

	// 2. Central LPT turbine exhaust bullet cone (ogive/teardrop centerbody).
	appendLoft(mb, cy, cz, []axialStation{
		{x: x0 + 0.720*L, ry: 0.30 * ry, rz: 0.30 * rz, exp: 2},
		{x: x0 + 0.758*L, ry: 0.31 * ry, rz: 0.31 * rz, exp: 2},
		{x: x0 + 0.800*L, ry: 0.22 * ry, rz: 0.22 * rz, exp: 2},
		{x: x0 + 0.838*L, ry: 0.11 * ry, rz: 0.11 * rz, exp: 2},
		{x: x0 + 0.862*L, ry: 0.015 * ry, rz: 0.015 * rz, exp: 2},
	}, 16, compID, panelID)

	// 3. Two concentric chamfered V-gutter flameholder rings (inner & outer).
	innerRingR := math.Max(0.034*rMean, 0.006)
	outerRingR := math.Max(0.040*rMean, 0.007)
	appendTorusRing(mb, x0+0.776*L, cy, cz, 0.44*ry, 0.44*rz, innerRingR, 18, 4, compID, panelID)
	appendTorusRing(mb, x0+0.798*L, cy, cz, 0.64*ry, 0.64*rz, outerRingR, 20, 4, compID, panelID)

	// 4. Eight radial fuel spraybar struts linking the exhaust bullet cone to the
	//    outer flameholder ring and cooling liner.
	strutR := math.Max(0.020*rMean, 0.004)
	xStrut := x0 + 0.785*L
	const nStruts = 8
	for i := 0; i < nStruts; i++ {
		th := 2.0 * math.Pi * float64(i) / float64(nStruts)
		ct, st := math.Cos(th), math.Sin(th)
		p0 := math3d.Vec3{X: xStrut, Y: cy + 0.22*ry*ct, Z: cz + 0.22*rz*st}
		p1 := math3d.Vec3{X: xStrut + 0.012*L, Y: cy + 0.75*ry*ct, Z: cz + 0.75*rz*st}
		appendTubeSegment(mb, p0, p1, strutR, strutR*0.85, 5, compID, panelID)
	}
}

// appendNozzleActuatorsAndUnisonRing builds the circular master actuator sync
// ring and nRams slender external hydraulic actuator rams & pushrods linking
// the afterburner flange to the outer nozzle petals.
func appendNozzleActuatorsAndUnisonRing(
	mb *MeshBuffer,
	xStart, xEnd, cy, cz, ry, rz float64,
	nRams int,
	compID uint32,
	panelID *uint32,
) {
	nozLen := xEnd - xStart
	rMean := 0.5 * (ry + rz)
	xRing := xStart + 0.16*nozLen

	// Smooth circular master actuator sync/unison ring.
	appendTorusRing(
		mb, xRing, cy, cz,
		1.03*ry, 1.03*rz,
		math.Max(0.022*rMean, 0.0045),
		24, 5,
		compID, panelID,
	)

	if nRams < 1 {
		return
	}
	cylR := math.Max(0.022*rMean, 0.004)
	rodR := math.Max(0.011*rMean, 0.0025)
	xCyl0 := xStart - 0.24*nozLen
	xRod1 := xStart + 0.40*nozLen

	for i := 0; i < nRams; i++ {
		th := 2.0 * math.Pi * float64(i) / float64(nRams)
		ct, st := math.Cos(th), math.Sin(th)
		p0 := math3d.Vec3{X: xCyl0, Y: cy + 1.01*ry*ct, Z: cz + 1.01*rz*st}
		pMid := math3d.Vec3{X: xRing, Y: cy + 1.01*ry*ct, Z: cz + 1.01*rz*st}
		pEnd := math3d.Vec3{X: xRod1, Y: cy + 0.85*ry*ct, Z: cz + 0.85*rz*st}
		appendTubeSegment(mb, p0, pMid, cylR, cylR*0.92, 5, compID, panelID)
		appendTubeSegment(mb, pMid, pEnd, rodR, rodR, 5, compID, panelID)
	}
}

// appendTurkeyFeatherNozzle builds a high-craft 16-petal articulated overlapping
// convergent-divergent ("turkey-feather") fighter nozzle (F414 / F110 / F100 /
// EJ200) with outer titanium collar, master sync ring, 16 slender external
// hydraulic actuator pushrods, 16 proud outer primary petals, 16 recessed inner
// secondary seal petals, and a recessed hollow ceramic/Inconel liner.
func appendTurkeyFeatherNozzle(
	mb *MeshBuffer,
	xStart, xEnd, cy, cz, ry, rz float64,
	nPetals int,
	compID uint32,
	panelID *uint32,
) {
	nozLen := xEnd - xStart
	xCollar := xStart + 0.22*nozLen
	xThroat := xStart + 0.62*nozLen

	// Outer titanium actuator collar mating flush with the afterburner flange.
	appendAnnularLoft(mb, cy, cz, []annularStation{
		{x: xStart, outY: ry * 1.01, outZ: rz * 1.01, inY: ry * 0.84, inZ: rz * 0.84},
		{x: xCollar, outY: ry * 0.96, outZ: rz * 0.96, inY: ry * 0.80, inZ: rz * 0.80},
	}, 24, compID, panelID)

	// Recessed hollow C-D inner ceramic/Inconel liner tucked strictly inside inner seal petals.
	appendAnnularLoft(mb, cy, cz, []annularStation{
		{x: xStart + 0.04*nozLen, outY: ry * 0.82, outZ: rz * 0.82, inY: ry * 0.76, inZ: rz * 0.76},
		{x: xThroat, outY: ry * 0.69, outZ: rz * 0.69, inY: ry * 0.63, inZ: rz * 0.63},
		{x: xEnd - 0.06*nozLen, outY: ry * 0.71, outZ: rz * 0.71, inY: ry * 0.66, inZ: rz * 0.66},
	}, 20, compID, panelID)

	appendNozzleActuatorsAndUnisonRing(mb, xStart, xEnd, cy, cz, ry, rz, nPetals, compID, panelID)
	appendMasterSlavePetals(mb, xCollar-0.02*nozLen, xEnd, cy, cz, ry*0.92, rz*0.92, 0.78, nPetals, 0.0, false, compID, panelID)
}

// appendSawtoothNozzle builds a low-observable 16-petal serrated chevron/sawtooth
// nozzle (F135 / XA100) with outer collar, master sync ring, 16 hydraulic rams,
// 16 proud outer beveled chevron petals, and 16 recessed inner seal petals.
func appendSawtoothNozzle(
	mb *MeshBuffer,
	xStart, xEnd, cy, cz, ry, rz float64,
	nPetals int,
	compID uint32,
	panelID *uint32,
) {
	nozLen := xEnd - xStart
	xCollar := xStart + 0.22*nozLen
	xThroat := xStart + 0.60*nozLen

	appendAnnularLoft(mb, cy, cz, []annularStation{
		{x: xStart, outY: ry * 1.01, outZ: rz * 1.01, inY: ry * 0.84, inZ: rz * 0.84},
		{x: xCollar, outY: ry * 0.96, outZ: rz * 0.96, inY: ry * 0.80, inZ: rz * 0.80},
	}, 24, compID, panelID)

	appendAnnularLoft(mb, cy, cz, []annularStation{
		{x: xStart + 0.04*nozLen, outY: ry * 0.82, outZ: rz * 0.82, inY: ry * 0.76, inZ: rz * 0.76},
		{x: xThroat, outY: ry * 0.69, outZ: rz * 0.69, inY: ry * 0.63, inZ: rz * 0.63},
		{x: xEnd - 0.14*nozLen, outY: ry * 0.70, outZ: rz * 0.70, inY: ry * 0.65, inZ: rz * 0.65},
	}, 20, compID, panelID)

	appendNozzleActuatorsAndUnisonRing(mb, xStart, xEnd, cy, cz, ry, rz, nPetals, compID, panelID)
	appendMasterSlavePetals(mb, xCollar-0.02*nozLen, xEnd, cy, cz, ry*0.92, rz*0.92, 0.77, nPetals, 0.0, true, compID, panelID)
}

// appendTVC3DNozzle builds a 16-petal stealth/TVC-3D nozzle (F135 / AL-41F1S)
// with serrated stealth chevrons, outer gimbal collar, master sync ring, and 16
// hydraulic actuator rams.
func appendTVC3DNozzle(
	mb *MeshBuffer,
	xStart, xEnd, cy, cz, ry, rz float64,
	nPetals int,
	compID uint32,
	panelID *uint32,
) {
	appendSawtoothNozzle(mb, xStart, xEnd, cy, cz, ry, rz, nPetals, compID, panelID)
}

// appendStealth2DNozzle builds a genuine F-22 F119-PW-100 2D stealth
// thrust-vectoring exhaust nozzle with:
//   - Smoothly lofted circular-to-beveled-rectangular titanium transition duct
//     (blending cross-section exponent 2.0 -> 7.0 over the forward 36% of nozzle)
//   - Flush sculpted trapezoidal wedge side cheeks with beveled outer armor and
//     classic F-22 sawtooth stealth aft edges
//   - Recessed upper & lower convergent-divergent pitch-vectoring flaps with
//     angled inner acoustic/ceramic liners and compact dorsal/ventral hinge ribs
//   - Completely hollow open aft exit revealing the afterburner flameholder
func appendStealth2DNozzle(
	mb *MeshBuffer,
	xStart, xEnd, cy, cz, ry, rz float64,
	compID uint32,
	panelID *uint32,
) {
	nozLen := xEnd - xStart
	xTrans := xStart + 0.36*nozLen

	// 1. Smoothly lofted circular-to-beveled-rectangular titanium transition duct.
	appendAnnularLoft(mb, cy, cz, []annularStation{
		{x: xStart + 0.00*nozLen, outY: 0.96 * ry, outZ: 0.96 * rz, inY: 0.83 * ry, inZ: 0.83 * rz, exp: 2.0},
		{x: xStart + 0.09*nozLen, outY: 0.97 * ry, outZ: 0.89 * rz, inY: 0.84 * ry, inZ: 0.76 * rz, exp: 2.6},
		{x: xStart + 0.18*nozLen, outY: 0.97 * ry, outZ: 0.80 * rz, inY: 0.84 * ry, inZ: 0.67 * rz, exp: 3.6},
		{x: xStart + 0.27*nozLen, outY: 0.97 * ry, outZ: 0.71 * rz, inY: 0.84 * ry, inZ: 0.58 * rz, exp: 5.0},
		{x: xTrans, outY: 0.96 * ry, outZ: 0.64 * rz, inY: 0.83 * ry, inZ: 0.51 * rz, exp: 7.0},
	}, 24, compID, panelID)

	// 2. Flush sculpted port (-Y) & starboard (+Y) trapezoidal wedge side cheeks
	//    with beveled outer stealth armor and sawtooth chevron aft trailing points.
	type cheekStation struct {
		x      float64
		yIn    float64
		yMid   float64
		yOut   float64
		zInner float64
		zOuter float64
		zChamf float64
	}
	cheekProfile := []cheekStation{
		{x: xStart + 0.20*nozLen, yIn: 0.84 * ry, yMid: 0.91 * ry, yOut: 0.95 * ry, zInner: 0.50 * rz, zOuter: 0.55 * rz, zChamf: 0.44 * rz},
		{x: xTrans, yIn: 0.82 * ry, yMid: 0.93 * ry, yOut: 1.00 * ry, zInner: 0.58 * rz, zOuter: 0.63 * rz, zChamf: 0.50 * rz},
		{x: xTrans + 0.44*(xEnd-xTrans), yIn: 0.82 * ry, yMid: 0.92 * ry, yOut: 0.99 * ry, zInner: 0.54 * rz, zOuter: 0.59 * rz, zChamf: 0.45 * rz},
		{x: xTrans + 0.76*(xEnd-xTrans), yIn: 0.83 * ry, yMid: 0.89 * ry, yOut: 0.94 * ry, zInner: 0.36 * rz, zOuter: 0.40 * rz, zChamf: 0.28 * rz},
		{x: xEnd, yIn: 0.84 * ry, yMid: 0.86 * ry, yOut: 0.88 * ry, zInner: 0.06 * rz, zOuter: 0.07 * rz, zChamf: 0.04 * rz},
	}
	for _, side := range []float64{-1.0, 1.0} {
		rings := make([][]math3d.Vec3, len(cheekProfile))
		for i, st := range cheekProfile {
			pts := []math3d.Vec3{
				{X: st.x, Y: cy + side*st.yIn, Z: cz - st.zInner},
				{X: st.x, Y: cy + side*st.yMid, Z: cz - st.zOuter},
				{X: st.x, Y: cy + side*st.yOut, Z: cz - st.zChamf},
				{X: st.x, Y: cy + side*st.yOut, Z: cz + st.zChamf},
				{X: st.x, Y: cy + side*st.yMid, Z: cz + st.zOuter},
				{X: st.x, Y: cy + side*st.yIn, Z: cz + st.zInner},
			}
			if side < 0 {
				// Mirroring Y flips 2D orientation; reverse ring order to stay outward CCW.
				for l, r := 0, len(pts)-1; l < r; l, r = l+1, r-1 {
					pts[l], pts[r] = pts[r], pts[l]
				}
			}
			rings[i] = pts
		}
		appendLoftedRings(mb, rings, compID, panelID, true, true)
	}

	// 3. Recessed upper (+Z) & lower (-Z) convergent-divergent pitch-vectoring
	//    flaps spanning cleanly between the side cheeks with angled inner liners.
	type flapStation struct {
		x    float64
		yW   float64
		zIn  float64
		zOut float64
	}
	xFlap0 := xTrans - 0.04*nozLen
	xFlapEnd := xEnd - 0.04*nozLen
	flapLen := xFlapEnd - xFlap0
	flapProfile := []flapStation{
		{x: xFlap0, yW: 0.83 * ry, zIn: 0.50 * rz, zOut: 0.63 * rz},
		{x: xFlap0 + 0.34*flapLen, yW: 0.82 * ry, zIn: 0.35 * rz, zOut: 0.56 * rz}, // convergent throat crest
		{x: xFlap0 + 0.74*flapLen, yW: 0.82 * ry, zIn: 0.39 * rz, zOut: 0.49 * rz}, // divergent ramp
		{x: xFlapEnd, yW: 0.81 * ry, zIn: 0.42 * rz, zOut: 0.45 * rz},              // beveled trailing lip
	}
	for _, signZ := range []float64{-1.0, 1.0} {
		rings := make([][]math3d.Vec3, len(flapProfile))
		for i, st := range flapProfile {
			yBevel := st.yW * 0.94
			zMid := 0.5 * (st.zIn + st.zOut)
			// Ordered CCW in (+Y, +Z) plane for +Z upper flap.
			pts := []math3d.Vec3{
				{X: st.x, Y: cy - st.yW, Z: cz + signZ*st.zIn},
				{X: st.x, Y: cy + st.yW, Z: cz + signZ*st.zIn},
				{X: st.x, Y: cy + st.yW, Z: cz + signZ*zMid},
				{X: st.x, Y: cy + yBevel, Z: cz + signZ*st.zOut},
				{X: st.x, Y: cy - yBevel, Z: cz + signZ*st.zOut},
				{X: st.x, Y: cy - st.yW, Z: cz + signZ*zMid},
			}
			if signZ < 0 {
				// Mirroring Z flips 2D orientation; reverse ring order to stay outward CCW.
				for l, r := 0, len(pts)-1; l < r; l, r = l+1, r-1 {
					pts[l], pts[r] = pts[r], pts[l]
				}
			}
			rings[i] = pts
		}
		appendLoftedRings(mb, rings, compID, panelID, true, true)

		// 3 compact sculpted dorsal/ventral hydraulic hinge ribs seated flush on the flap back.
		ribW := 0.078 * ry
		for _, yFrac := range []float64{-0.50, 0.0, 0.50} {
			yc := cy + yFrac*ry
			ribRings := [][]math3d.Vec3{
				hwSuperEllipseRing(xStart+0.24*nozLen, yc, cz+signZ*0.64*rz, ribW*0.65, 0.036*rz, 3.0, 8),
				hwSuperEllipseRing(xTrans+0.06*nozLen, yc, cz+signZ*0.60*rz, ribW, 0.052*rz, 3.0, 8),
				hwSuperEllipseRing(xTrans+0.28*nozLen, yc, cz+signZ*0.54*rz, ribW*0.78, 0.038*rz, 3.0, 8),
				hwSuperEllipseRing(xTrans+0.44*nozLen, yc, cz+signZ*0.50*rz, ribW*0.40, 0.022*rz, 3.0, 8),
			}
			appendLoftedRings(mb, ribRings, compID, panelID, true, true)
		}
	}
}

// appendMasterSlavePetals emits nPetals proud outer primary petals and nPetals
// recessed inner secondary seal petals with clean radial separation (zero
// z-fighting) and a 3-station convergent-divergent profile.
func appendMasterSlavePetals(
	mb *MeshBuffer,
	xStart, xEnd, cy, cz, ry, rz, exitScale float64,
	nPetals int,
	cantPitchRad float64,
	sawtooth bool,
	compID uint32,
	panelID *uint32,
) {
	rMean := 0.5 * (ry + rz)
	thick := math.Max(0.042*rMean, 0.007)
	// Proud outer primary petals (wide overlapping turkey-feather or stealth chevron).
	appendPetalRing(
		mb, xStart, xEnd, cy, cz,
		ry, rz, exitScale,
		nPetals, 0.0, 0.39, cantPitchRad, sawtooth,
		compID, panelID,
	)
	// Recessed inner secondary seal petals offset by half a pitch with clean radial clearance.
	dTheta := 2.0 * math.Pi / float64(nPetals)
	radInset := 1.28 * thick
	innerShorten := 0.04 * (xEnd - xStart)
	if sawtooth {
		innerShorten = 0.16 * (xEnd - xStart)
	}
	appendPetalRing(
		mb, xStart, xEnd-innerShorten, cy, cz,
		ry-radInset, rz-radInset, exitScale*0.99,
		nPetals, 0.5*dTheta, 0.44, cantPitchRad, false,
		compID, panelID,
	)
}

func appendPetalRing(
	mb *MeshBuffer,
	xStart, xEnd, cy, cz, ry, rz, exitScale float64,
	nPetals int,
	thetaOffset, halfSpanFrac, cantPitchRad float64,
	sawtooth bool,
	compID uint32,
	panelID *uint32,
) {
	dTheta := 2.0 * math.Pi / float64(nPetals)
	thick := math.Max(0.042*math.Min(ry, rz), 0.007)
	midFrac := 0.58
	if sawtooth {
		// Taper into crisp triangular F135 stealth chevrons only over the aft 28%.
		midFrac = 0.72
	}
	xMid := xStart + midFrac*(xEnd-xStart)
	throatScale := exitScale * 0.96
	dzMid := (xMid - xStart) * math.Sin(cantPitchRad)
	dzEnd := (xEnd - xStart) * math.Sin(cantPitchRad)

	for i := 0; i < nPetals; i++ {
		thMid := float64(i)*dTheta + thetaOffset
		th0 := thMid - halfSpanFrac*dTheta
		th1 := thMid + halfSpanFrac*dTheta

		c0, s0 := math.Cos(th0), math.Sin(th0)
		c1, s1 := math.Cos(th1), math.Sin(th1)

		// Station 0: hinge collar at xStart.
		bIn0 := math3d.Vec3{X: xStart, Y: cy + ry*c0, Z: cz + rz*s0}
		bOut0 := math3d.Vec3{X: xStart, Y: cy + (ry+thick)*c0, Z: cz + (rz+thick)*s0}
		bOut1 := math3d.Vec3{X: xStart, Y: cy + (ry+thick)*c1, Z: cz + (rz+thick)*s1}
		bIn1 := math3d.Vec3{X: xStart, Y: cy + ry*c1, Z: cz + rz*s1}

		// Station 1: convergent throat crease at xMid.
		mIn0 := math3d.Vec3{X: xMid, Y: cy + ry*throatScale*c0, Z: cz + rz*throatScale*s0 + dzMid}
		mOut0 := math3d.Vec3{X: xMid, Y: cy + (ry*throatScale+thick*0.88)*c0, Z: cz + (rz*throatScale+thick*0.88)*s0 + dzMid}
		mOut1 := math3d.Vec3{X: xMid, Y: cy + (ry*throatScale+thick*0.88)*c1, Z: cz + (rz*throatScale+thick*0.88)*s1 + dzMid}
		mIn1 := math3d.Vec3{X: xMid, Y: cy + ry*throatScale*c1, Z: cz + rz*throatScale*s1 + dzMid}

		appendOrientedPrism(mb, bIn0, bOut0, bOut1, bIn1, mIn0, mOut0, mOut1, mIn1, compID, panelID)

		// Station 2: divergent trailing lip (or wide triangular sawtooth stealth chevron).
		if sawtooth {
			tipSpan := 0.04 * dTheta
			tc0, ts0 := math.Cos(thMid-tipSpan), math.Sin(thMid-tipSpan)
			tc1, ts1 := math.Cos(thMid+tipSpan), math.Sin(thMid+tipSpan)
			tIn0 := math3d.Vec3{X: xEnd, Y: cy + ry*exitScale*tc0, Z: cz + rz*exitScale*ts0 + dzEnd}
			tOut0 := math3d.Vec3{X: xEnd, Y: cy + (ry*exitScale+thick*0.48)*tc0, Z: cz + (rz*exitScale+thick*0.48)*ts0 + dzEnd}
			tOut1 := math3d.Vec3{X: xEnd, Y: cy + (ry*exitScale+thick*0.48)*tc1, Z: cz + (rz*exitScale+thick*0.48)*ts1 + dzEnd}
			tIn1 := math3d.Vec3{X: xEnd, Y: cy + ry*exitScale*tc1, Z: cz + rz*exitScale*ts1 + dzEnd}
			appendOrientedPrism(mb, mIn0, mOut0, mOut1, mIn1, tIn0, tOut0, tOut1, tIn1, compID, panelID)
			continue
		}

		tIn0 := math3d.Vec3{X: xEnd, Y: cy + ry*exitScale*c0, Z: cz + rz*exitScale*s0 + dzEnd}
		tOut0 := math3d.Vec3{X: xEnd, Y: cy + (ry*exitScale+thick*0.60)*c0, Z: cz + (rz*exitScale+thick*0.60)*s0 + dzEnd}
		tOut1 := math3d.Vec3{X: xEnd, Y: cy + (ry*exitScale+thick*0.60)*c1, Z: cz + (rz*exitScale+thick*0.60)*s1 + dzEnd}
		tIn1 := math3d.Vec3{X: xEnd, Y: cy + ry*exitScale*c1, Z: cz + rz*exitScale*s1 + dzEnd}
		appendOrientedPrism(mb, mIn0, mOut0, mOut1, mIn1, tIn0, tOut0, tOut1, tIn1, compID, panelID)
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
