// Package bridge wires Aperture's geometry, atmosphere, propulsion, and reference
// aircraft models into the complete military Radar, LO Stealth RCS, IR Signature,
// AESA, IWB, and BVR Engagement analysis pipeline.
package bridge

import (
	"context"
	"fmt"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/prop"
	"github.com/NullPunktsystems/Aperture/pkg/radar/aesa"
	"github.com/NullPunktsystems/Aperture/pkg/radar/engagement"
	"github.com/NullPunktsystems/Aperture/pkg/radar/ir"
	"github.com/NullPunktsystems/Aperture/pkg/radar/iwb"
	"github.com/NullPunktsystems/Aperture/pkg/radar/ram"
	"github.com/NullPunktsystems/Aperture/pkg/radar/rcs"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

const deg2Rad = math.Pi / 180.0

// stealthTwinHumpContour generates a 32-point symmetric CCW (Y, Z) cross-section
// for a 5th-gen blended stealth fuselage: sharp lateral radar-deflecting chines,
// flat ventral IWB belly, and C2-smooth sculpted twin dorsal engine humps with a
// gentle blended spine (zero centerline V-crease or harsh reflection trench).
func stealthTwinHumpContour(halfW, humpZ, valleyZ, bellyZ, humpYFrac, chineZ float64) [][2]float64 {
	// Upper half from +Y chine (0 deg) across right hump, dorsal saddle, left hump to -Y chine (180 deg),
	// then lower half across flat stealth belly back to +Y chine.
	const nHalf = 16
	const humpSigma = 0.34
	pts := make([][2]float64, 0, 2*nHalf)

	gPeak := 1.0 + math.Exp(-math.Pow(2.0*humpYFrac/humpSigma, 2.0))
	gCenter := 2.0 * math.Exp(-math.Pow(humpYFrac/humpSigma, 2.0))
	gSpan := math.Max(1e-6, gPeak-gCenter)

	// Upper deck: 16 points from +halfW to -halfW (excluding -halfW which starts lower half)
	for i := 0; i < nHalf; i++ {
		u := float64(i) / float64(nHalf) // 0 .. 15/16
		// Cosine spacing clusters points smoothly near chines
		yFrac := math.Cos(u * math.Pi) // +1 -> ~-0.98
		y := halfW * yFrac
		ay := math.Abs(yFrac)

		// C2-smooth symmetric twin-Gaussian humps (zero derivative at yFrac=0).
		edgeFalloff := math.Max(0, 1.0-math.Pow(ay, 2.2))
		gSum := math.Exp(-math.Pow((yFrac-humpYFrac)/humpSigma, 2.0)) +
			math.Exp(-math.Pow((yFrac+humpYFrac)/humpSigma, 2.0))
		humpBell := math.Max(0, (gSum-gCenter)/gSpan)
		baseZ := chineZ + (valleyZ-chineZ)*edgeFalloff
		z := baseZ + (humpZ-valleyZ)*humpBell*edgeFalloff
		if i == 0 {
			y = halfW
			z = chineZ
		}
		pts = append(pts, [2]float64{y, z})
	}

	// Lower belly: 16 points from -halfW to +halfW (excluding +halfW)
	for i := 0; i < nHalf; i++ {
		u := float64(i) / float64(nHalf)
		yFrac := -math.Cos(u * math.Pi) // -1 -> ~+0.98
		y := halfW * yFrac
		ay := math.Abs(yFrac)
		// Flat stealth belly across |yFrac| <= 0.62, canting cleanly up to chineZ at |yFrac| = 1
		var z float64
		if i == 0 {
			y = -halfW
			z = chineZ
		} else if ay <= 0.62 {
			z = -bellyZ
		} else {
			t := (ay - 0.62) / 0.38
			// Smooth C1 bevel up to sharp chine
			s := t * t * (3.0 - 2.0*t)
			z = -bellyZ + s*(chineZ-(-bellyZ))
		}
		pts = append(pts, [2]float64{y, z})
	}
	return pts
}

func buildStealthNacelleSections() []model.FuselageSection {
	// Sleek blended Caret/DSI side intake & engine nacelles seated cleanly along the
	// lower-flank fuselage shoulders with zero coplanar Z-fighting against chined_fuselage.
	return []model.FuselageSection{
		// Caret/DSI canted stealth intake mouth (world X = 5.60 m)
		{StationX: 0.00, CenterZ: -0.08, Width: 0.86, Height: 0.78, Shape: "superellipse", ExpTop: 2.8, ExpBot: 2.6},
		// Diffuser throat (world X = 6.90 m)
		{StationX: 1.30, CenterZ: -0.08, Width: 0.96, Height: 0.84, Shape: "superellipse", ExpTop: 2.5, ExpBot: 2.4},
		// Serpentine S-duct mid-fairing (world X = 10.00 m)
		{StationX: 4.40, CenterZ: -0.06, Width: 1.00, Height: 0.88, Shape: "superellipse", ExpTop: 2.3, ExpBot: 2.2},
		// F119 engine bay shroud (world X = 14.40 m)
		{StationX: 8.80, CenterZ: -0.04, Width: 0.98, Height: 0.86, Shape: "superellipse", ExpTop: 2.3, ExpBot: 2.2},
		// 2D TVC nozzle transition (world X = 17.30 m)
		{StationX: 11.70, CenterZ: -0.02, Width: 0.90, Height: 0.72, Shape: "superellipse", ExpTop: 2.6, ExpBot: 2.6},
		// Beveled 2D stealth exhaust shroud exit (world X = 18.70 m)
		{StationX: 13.10, CenterZ: 0.00, Width: 0.82, Height: 0.54, Shape: "superellipse", ExpTop: 3.0, ExpBot: 3.0},
	}
}

// Build5thGenStealthFighter constructs Aperture's built-in parametric 5th-generation
// air-superiority stealth fighter (F-22/NGAD-class) in SI CAD coordinates (+X aft, +Y right, +Z up):
//   - 3-section blended LERX + planform-aligned diamond main wing (+42 deg LE, -17 deg TE)
//   - Planform-aligned horizontal stabilators (+42 deg LE, -17 deg TE) embedded in aft engine shoulders
//   - Twin canted V-tails (28 deg outward cant from vertical, zero 90-deg dihedral!)
//   - 12-station sculpted chined ContourYZ blended stealth fuselage with open-loop recessed cockpit bay
//     and twin sculpted dorsal engine humps + flat ventral IWB belly
//   - Twin visible Caret/DSI side air-intake & engine nacelles (OpenNose + OpenAft)
//   - Frameless stealth bubble canopy seated cleanly on the recessed cockpit coaming sill
//   - Twin F119-class supercruise turbofans.
func Build5thGenStealthFighter() (*model.AircraftModel, error) {
	m := &model.AircraftModel{
		Schema: model.SchemaAircraft,
		Meta: model.AircraftMetadata{
			ID:             "ref5_stealth_fighter_5g",
			Name:           "Ref-5: 5th-Gen Air Superiority Stealth Fighter (LO/Supercruise)",
			Classification: "fighter",
			Author:         "Aperture Military & LO Engineering Library",
			Description:    "Planform-aligned diamond/trapezoidal 5th-gen fighter with sculpted 12-station chined fuselage, recessed open-loop cockpit bay, twin dorsal engine humps, visible Caret/DSI side intake nacelles, twin 28-deg canted V-tails, 2D serrated stealth nozzles, and internal weapons bays.",
			Tags:           []string{"reference", "fighter", "stealth", "5th-gen", "supercruise", "lo", "aesa", "iwb"},
		},
		Ref: model.ReferenceGeom{
			SRef:   78.04,
			BRef:   13.56,
			CRef:   6.20,
			MRCCAD: math3d.Vec3{X: 10.2, Y: 0, Z: 0.0},
		},
		Geometry: model.GeometryTree{
			Wings: []model.WingSpec{
				{
					ID:        "main_wing",
					Name:      "Blended LERX + Planform-Aligned Diamond Stealth Wing",
					Role:      "main_wing",
					Symmetric: true,
					OriginCAD: math3d.Vec3{X: 6.40, Y: 0.0, Z: 0.05},
					Incidence: 0.8 * deg2Rad,
					// 3-section blended LERX + trapezoidal diamond wing:
					// Keeps LE sweep = +42 deg and TE sweep = -17 deg across all spans for 100% planform alignment.
					// Span 0.00 -> 1.75 m (blended chine/LERX root): chord 9.60 -> 7.49 m
					// Span 1.75 -> 6.78 m (main diamond panel):      chord 7.49 -> 1.42 m
					Sections: []model.WingSection{
						{SpanY: 0.00, Chord: 9.60, SweepRad: 42.0 * deg2Rad, Dihedral: -1.5 * deg2Rad, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "3405", ThickMax: 0.052}, SweepFrac: 0.0},
						{SpanY: 1.75, Chord: 7.49, SweepRad: 42.0 * deg2Rad, Dihedral: -1.5 * deg2Rad, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "3404", ThickMax: 0.044}, SweepFrac: 0.0},
						{SpanY: 6.78, Chord: 1.42, SweepRad: 42.0 * deg2Rad, Dihedral: -1.5 * deg2Rad, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "3404", ThickMax: 0.038}, SweepFrac: 0.0},
					},
				},
				{
					ID:        "hstab",
					Name:      "Planform-Aligned All-Moving Stabilator",
					Role:      "hstab",
					Symmetric: true,
					// Mounted cleanly into the outer sculpted aft engine shoulder (Y=1.62m), clear of OpenAft exhaust mouth.
					OriginCAD: math3d.Vec3{X: 14.3, Y: 1.62, Z: -0.02},
					// Parallel to main wing: LE = +42 deg, TE = -17 deg!
					// dy = 3.15 m -> dxLE = 2.836 m, dxTE = -0.963 m -> chord drops by 3.80 m (4.80 -> 1.00 m)
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 4.80, SweepRad: 42.0 * deg2Rad, Dihedral: -3.0 * deg2Rad, Airfoil: model.AirfoilSpec{Type: "biconvex", ThickMax: 0.04}, SweepFrac: 0.0},
						{SpanY: 3.15, Chord: 1.00, SweepRad: 42.0 * deg2Rad, Dihedral: -3.0 * deg2Rad, Airfoil: model.AirfoilSpec{Type: "biconvex", ThickMax: 0.035}, SweepFrac: 0.0},
					},
				},
				{
					ID:        "vtail",
					Name:      "Twin Canted Stealth V-Tails (28 deg Cant)",
					Role:      "vtail",
					Symmetric: true,
					// Seated directly onto the twin sculpted dorsal engine humps (Y=±1.18m).
					OriginCAD: math3d.Vec3{X: 13.5, Y: 1.18, Z: 0.48},
					// Dihedral = 62 deg from horizontal => 28 deg cant outward from vertical!
					// Parallel LE = +42 deg, TE = -17 deg!
					// dy = 1.85 m -> dxLE = 1.666 m, dxTE = -0.566 m -> chord 3.60 -> 1.37 m
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 3.60, SweepRad: 42.0 * deg2Rad, Dihedral: 62.0 * deg2Rad, Airfoil: model.AirfoilSpec{Type: "biconvex", ThickMax: 0.04}, SweepFrac: 0.0},
						{SpanY: 1.85, Chord: 1.37, SweepRad: 42.0 * deg2Rad, Dihedral: 62.0 * deg2Rad, Airfoil: model.AirfoilSpec{Type: "biconvex", ThickMax: 0.035}, SweepFrac: 0.0},
					},
				},
			},
			Fuselages: []model.FuselageSpec{
				{
					ID:              "chined_fuselage",
					Name:            "Chined Blended Stealth Fuselage",
					Role:            "fuselage",
					ShellThicknessM: 0.045,
					// 14-station sculpted stealth airframe:
					//   X=0.0..3.0m:  smoothly lofted chined radome forebody (zero polygon crease)
					//   X=3.3..6.3m:  recessed open-loop cockpit bay (beveled coaming collar)
					//   X=7.2..18.9m: C2-smooth chined ContourYZ mid-body with twin dorsal engine humps + flat stealth belly
					Sections: []model.FuselageSection{
						{StationX: 0.00, CenterZ: -0.04, Width: 0.02, Height: 0.02, Shape: "point"},
						{StationX: 0.65, CenterZ: -0.03, Width: 0.54, Height: 0.42, Shape: "chine", ExpTop: 1.65, ExpBot: 1.35},
						{StationX: 1.45, CenterZ: -0.01, Width: 1.04, Height: 0.76, Shape: "chine", ExpTop: 1.68, ExpBot: 1.32},
						{StationX: 2.30, CenterZ: 0.02, Width: 1.46, Height: 1.00, Shape: "chine", ExpTop: 1.70, ExpBot: 1.30},
						{StationX: 3.00, CenterZ: 0.05, Width: 1.74, Height: 1.14, Shape: "chine", ExpTop: 1.70, ExpBot: 1.30},
						{StationX: 3.30, CenterZ: 0.06, Width: 1.88, Height: 1.22, Shape: "chine", ExpTop: 1.70, ExpBot: 1.30, OpenLoop: true, OpenArcStartDeg: 128, OpenArcEndDeg: 412},
						{StationX: 4.80, CenterZ: 0.08, Width: 2.16, Height: 1.36, Shape: "chine", ExpTop: 1.70, ExpBot: 1.30, OpenLoop: true, OpenArcStartDeg: 128, OpenArcEndDeg: 412},
						{StationX: 6.30, CenterZ: 0.10, Width: 2.48, Height: 1.44, Shape: "chine", ExpTop: 1.70, ExpBot: 1.30, OpenLoop: true, OpenArcStartDeg: 120, OpenArcEndDeg: 420},
						{StationX: 7.20, CenterZ: 0.12, Width: 2.76, Height: 1.52, Shape: "chine", ExpTop: 1.50, ExpBot: 1.20, ContourYZ: stealthTwinHumpContour(1.38, 0.76, 0.72, 0.76, 0.40, -0.04)},
						{StationX: 9.40, CenterZ: 0.10, Width: 3.28, Height: 1.64, Shape: "chine", ExpTop: 1.45, ExpBot: 1.20, ContourYZ: stealthTwinHumpContour(1.64, 0.82, 0.74, 0.82, 0.44, -0.05)},
						{StationX: 12.20, CenterZ: 0.08, Width: 3.44, Height: 1.64, Shape: "chine", ExpTop: 1.45, ExpBot: 1.20, ContourYZ: stealthTwinHumpContour(1.72, 0.82, 0.72, 0.82, 0.46, -0.05)},
						{StationX: 15.00, CenterZ: 0.06, Width: 3.28, Height: 1.52, Shape: "chine", ExpTop: 1.45, ExpBot: 1.20, ContourYZ: stealthTwinHumpContour(1.64, 0.76, 0.64, 0.76, 0.48, -0.04)},
						{StationX: 17.60, CenterZ: 0.02, Width: 3.04, Height: 1.24, Shape: "chine", ExpTop: 1.45, ExpBot: 1.20, ContourYZ: stealthTwinHumpContour(1.52, 0.62, 0.50, 0.62, 0.52, -0.02)},
						{StationX: 18.90, CenterZ: 0.00, Width: 2.76, Height: 0.82, Shape: "chine", ExpTop: 1.45, ExpBot: 1.20, ContourYZ: stealthTwinHumpContour(1.38, 0.42, 0.34, 0.42, 0.54, 0.00)},
					},
				},
				{
					ID:        "canopy",
					Name:      "Frameless Stealth Bubble Canopy",
					Role:      "canopy",
					OriginCAD: math3d.Vec3{X: 2.85, Y: 0.0, Z: 0.0},
					Sections: []model.FuselageSection{
						{StationX: 0.00, CenterZ: 0.46, Width: 0.24, Height: 0.14, Shape: "ellipse"},
						{StationX: 0.45, CenterZ: 0.46, Width: 1.04, Height: 0.78, Shape: "superellipse", ExpTop: 2.2, ExpBot: 2.0},
						{StationX: 1.25, CenterZ: 0.50, Width: 1.24, Height: 1.16, Shape: "superellipse", ExpTop: 2.1, ExpBot: 2.0},
						{StationX: 2.15, CenterZ: 0.52, Width: 1.28, Height: 1.22, Shape: "superellipse", ExpTop: 2.1, ExpBot: 2.0},
						{StationX: 3.45, CenterZ: 0.56, Width: 1.14, Height: 0.90, Shape: "superellipse", ExpTop: 2.1, ExpBot: 2.0},
						{StationX: 4.10, CenterZ: 0.62, Width: 0.20, Height: 0.12, Shape: "ellipse"},
					},
				},
				{
					ID:              "nacelle_right",
					Name:            "Right Caret/DSI Stealth Intake & Engine Nacelle",
					Role:            "nacelle",
					OriginCAD:       math3d.Vec3{X: 5.60, Y: 1.18, Z: 0.02},
					OpenNose:        true,
					OpenAft:         true,
					ShellThicknessM: 0.045,
					Sections:        buildStealthNacelleSections(),
				},
				{
					ID:              "nacelle_left",
					Name:            "Left Caret/DSI Stealth Intake & Engine Nacelle",
					Role:            "nacelle",
					OriginCAD:       math3d.Vec3{X: 5.60, Y: -1.18, Z: 0.02},
					OpenNose:        true,
					OpenAft:         true,
					ShellThicknessM: 0.045,
					Sections:        buildStealthNacelleSections(),
				},
			},
			Nacelles: []model.NacelleSpec{
				{
					ID: "sduct_nacelle", Name: "Twin S-Duct Caret/DSI Stealth Nacelles",
					OriginCAD: math3d.Vec3{X: 5.6, Y: 1.18, Z: 0.02},
					Length:    12.8, InletDia: 0.94, MaxDia: 1.18, ExitDia: 0.90,
					InletType: "caret", NozzleType: "tvc_2d", Symmetric: true,
				},
			},
		},
		MassItems: []model.MassItem{
			{
				ID:          "stealth_5g_combat",
				Name:        "5th-Gen Combat Weight (50% Internal Fuel + 6x Internal AAM)",
				Category:    "structure",
				MassKg:      24500.0,
				CGCAD:       math3d.Vec3{X: 10.1, Y: 0, Z: 0.0},
				InertiaKgM2: math3d.Mat3{45000, 0, -2400, 0, 220000, 0, -2400, 0, 255000},
			},
		},
		Propulsion: []model.PropulsionSpec{
			{
				ID:             "f119_class_twin",
				Name:           "Twin F119-PW-100 Class Supercruise Turbofans",
				Type:           "turbofan",
				Count:          2,
				ThrustPointCAD: math3d.Vec3{X: 18.8, Y: 0, Z: 0.0},
				MaxThrustN:     232000.0,
				MaxABThrustN:   312000.0,
				BypassRatio:    0.30,
				OPR:            35.0,
				TITMaxK:        1920.0,
			},
		},
		Structure: model.StructureSpec{
			NLimitPos:     9.0,
			NLimitNeg:     -3.0,
			SafetyFactor:  1.5,
			FrontSparFrac: 0.16,
			RearSparFrac:  0.66,
			MaterialSpec:  "IM7/8552 Carbon-Epoxy + Ti-6Al-4V",
		},
		FCS: model.FCSSpec{
			Architecture: "fbw_ndi",
		},
		Manufacturing: model.ManufacturingSpec{
			PartNumberPrefix:  "AS-REF5",
			CageCode:          "AERO5",
			Standard:          "ASME_Y14_5_2018",
			MinTEThicknessM:   0.0008,
			DefaultProfileTol: 0.00025,
		},
	}
	if err := m.Finalize(); err != nil {
		return nil, err
	}
	return m, nil
}

// BuildAircraftPanelMesh converts an AircraftModel's fuselages, wings (including symmetric
// left/right halves and vertical fins), and external stores into a combined PanelMesh in CAD frame.
func BuildAircraftPanelMesh(m *model.AircraftModel) (*mesh.PanelMesh, error) {
	if m == nil {
		return nil, fmt.Errorf("bridge: nil AircraftModel")
	}
	combined := &mesh.PanelMesh{}
	var compID uint32 = 1

	appendMesh := func(sub *mesh.PanelMesh) {
		if sub == nil || len(sub.Faces) == 0 {
			return
		}
		vOff := uint32(len(combined.Vertices))
		combined.Vertices = append(combined.Vertices, sub.Vertices...)
		for i, f := range sub.Faces {
			nf := [4]uint32{f[0] + vOff, f[1] + vOff, f[2] + vOff, f[3] + vOff}
			combined.Faces = append(combined.Faces, nf)
			isTri := i < len(sub.FaceIsTri) && sub.FaceIsTri[i]
			combined.FaceIsTri = append(combined.FaceIsTri, isTri)
			var norm math3d.Vec3
			if i < len(sub.Normals) {
				norm = sub.Normals[i]
			}
			combined.Normals = append(combined.Normals, norm)
			var area float64
			if i < len(sub.Areas) {
				area = sub.Areas[i]
			}
			combined.Areas = append(combined.Areas, area)
			var cID, sID uint32
			if i < len(sub.ComponentID) {
				cID = sub.ComponentID[i]
			}
			if i < len(sub.SurfaceID) {
				sID = sub.SurfaceID[i]
			}
			combined.ComponentID = append(combined.ComponentID, cID)
			combined.SurfaceID = append(combined.SurfaceID, sID)
		}
	}

	// 1. Fuselages
	for _, fus := range m.Geometry.Fuselages {
		// For exterior OML RCS meshing, evaluate recessed cockpit open-loop cutouts
		// as closed exterior skins (sealed by the ITO canopy) so double-sided inner
		// shell walls do not produce artificial internal specular reflections.
		evalSpec := fus
		if evalSpec.OpenLoop {
			evalSpec.OpenLoop = false
		}
		hasOpenSec := false
		for _, s := range evalSpec.Sections {
			if s.OpenLoop {
				hasOpenSec = true
				break
			}
		}
		if hasOpenSec {
			secs := make([]model.FuselageSection, len(evalSpec.Sections))
			copy(secs, evalSpec.Sections)
			for i := range secs {
				secs[i].OpenLoop = false
			}
			evalSpec.Sections = secs
		}
		ef, err := component.EvaluateFuselage(evalSpec, 24)
		if err != nil {
			return nil, fmt.Errorf("bridge: fuselage %q: %w", fus.ID, err)
		}
		rings := make([][]math3d.Vec3, len(ef.Rings))
		for i, r := range ef.Rings {
			// Drop duplicate closing point for BuildClosedLoftMesh
			if len(r.Ring3D) > 1 {
				rings[i] = r.Ring3D[:len(r.Ring3D)-1]
			} else {
				rings[i] = r.Ring3D
			}
		}
		fm := mesh.BuildClosedLoftMesh(rings, compID, 1)
		if (fus.OpenNose || fus.OpenAft) && len(rings) >= 2 && len(rings[0]) >= 3 {
			nLoop := len(rings[0])
			nSide := (len(rings) - 1) * nLoop
			// BuildClosedLoftMesh appends nSide side quads, then nLoop start-cap tris, then nLoop end-cap tris.
			// Strip open intake/exhaust end-caps so open serpentine S-ducts do not act as flat frontal PEC mirrors.
			keep := make([]int, 0, len(fm.Faces))
			for fi := range fm.Faces {
				isNoseCap := fi >= nSide && fi < nSide+nLoop
				isAftCap := fi >= nSide+nLoop && fi < nSide+2*nLoop
				if (fus.OpenNose && isNoseCap) || (fus.OpenAft && isAftCap) {
					continue
				}
				keep = append(keep, fi)
			}
			filtered := &mesh.PanelMesh{
				Vertices:    fm.Vertices,
				Faces:       make([][4]uint32, len(keep)),
				FaceIsTri:   make([]bool, len(keep)),
				Normals:     make([]math3d.Vec3, len(keep)),
				Areas:       make([]float64, len(keep)),
				ComponentID: make([]uint32, len(keep)),
				SurfaceID:   make([]uint32, len(keep)),
			}
			for dst, src := range keep {
				filtered.Faces[dst] = fm.Faces[src]
				filtered.FaceIsTri[dst] = fm.FaceIsTri[src]
				filtered.Normals[dst] = fm.Normals[src]
				filtered.Areas[dst] = fm.Areas[src]
				filtered.ComponentID[dst] = fm.ComponentID[src]
				filtered.SurfaceID[dst] = fm.SurfaceID[src]
			}
			fm = filtered
		}
		appendMesh(fm)
		compID++
	}

	// 2. Wings, stabilators, vertical fins, and canted V-tails
	for _, w := range m.Geometry.Wings {
		ew, err := component.EvaluateWing(w, 19)
		if err != nil {
			return nil, fmt.Errorf("bridge: wing %q: %w", w.ID, err)
		}
		for _, wm := range mesh.BuildFullWingMeshes(ew, compID, 2) {
			appendMesh(wm)
			compID++
		}
	}

	return combined, nil
}

// FighterEvalConfig configures the integrated military radar/stealth/IR/BVR evaluation.
type FighterEvalConfig struct {
	FreqHz        float64                 `json:"freq_hz"`        // RCS/AESA frequency [Hz] (default 10 GHz)
	AltM          float64                 `json:"alt_m"`          // Evaluation altitude [m] (default 10000 m)
	Mach          float64                 `json:"mach"`           // Evaluation Mach (default 0.90)
	PLA           float64                 `json:"pla"`            // Throttle PLA [0..1 dry, 1..2 AB] (default 1.0 Mil)
	SweepStepDeg  float64                 `json:"sweep_step_deg"` // Azimuth sweep step [deg] (default 5.0)
	RAMStack      *ram.Stack              `json:"-"`              // Airframe RAM coating (nil => PEC)
	EdgeRAMFactor float64                 `json:"edge_ram_factor"`
	RadarOverride *aesa.RadarSpec         `json:"-"` // Optional override; auto-fitted if nil
	IWB           *iwb.BaySpec            `json:"-"`
	Loadout       []iwb.LoadoutEntry      `json:"-"`
	Threats       []engagement.ThreatSpec `json:"-"`
}

// DefaultStealthEvalConfig returns a 5th-gen X-band broadband RAM + GaN LPI AESA evaluation config.
func DefaultStealthEvalConfig() FighterEvalConfig {
	lib := iwb.OrdnanceLibrary()
	return FighterEvalConfig{
		FreqHz:        10e9,
		AltM:          10000,
		Mach:          1.50, // Supercruise
		PLA:           1.0,  // Mil power (dry)
		SweepStepDeg:  5.0,
		RAMStack:      ram.BroadbandStealthRAM(),
		EdgeRAMFactor: 0.20,
		IWB: &iwb.BaySpec{
			ID: "main_iwb", Name: "Ventral Main Weapons Bay",
			OriginCAD: math3d.Vec3{X: 7.2, Y: 0, Z: -0.65},
			LengthM:   4.30, WidthM: 2.35, DepthM: 0.65, ClearanceM: 0.05, MaxPayloadKg: 2500,
		},
		Loadout: []iwb.LoadoutEntry{{Ordnance: lib["AIM-120D"], Count: 4}},
	}
}

// Default4thGenEvalConfig returns a 4th-gen untreated PEC airframe + MSA radar evaluation config.
func Default4thGenEvalConfig() FighterEvalConfig {
	return FighterEvalConfig{
		FreqHz:        10e9,
		AltM:          10000,
		Mach:          0.90,
		PLA:           1.0,
		SweepStepDeg:  5.0,
		RAMStack:      nil, // Bare metal PEC airframe
		EdgeRAMFactor: 1.0,
	}
}

// FighterEvalReport is the unified military stealth, IR, AESA, IWB, and BVR engagement output.
type FighterEvalReport struct {
	AircraftID   string                  `json:"aircraft_id"`
	AircraftName string                  `json:"aircraft_name"`
	PanelCount   int                     `json:"panel_count"`
	RCS          *rcs.SweepResult        `json:"rcs"`
	StealthAudit rcs.StealthAudit        `json:"stealth_audit"`
	ExhaustTempK float64                 `json:"exhaust_temp_k"`
	IRMWIR       ir.SignatureReport      `json:"ir_mwir"`
	IRLWIR       ir.SignatureReport      `json:"ir_lwir"`
	RadomeFit    aesa.RadomeFit          `json:"radome_fit"`
	Radar        aesa.RadarSpec          `json:"radar"`
	RadarMetrics aesa.DerivedMetrics     `json:"radar_metrics"`
	IWBReport    *iwb.FitReport          `json:"iwb_report,omitempty"`
	Engagements  []engagement.DuelResult `json:"engagements"`
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

// EvaluateFighterRadarStealth runs Aperture's end-to-end military radar, stealth RCS,
// IR thermal signature, AESA fire-control, IWB packaging, and BVR First-Look pipeline.
func EvaluateFighterRadarStealth(ctx context.Context, m *model.AircraftModel, cfg FighterEvalConfig) (*FighterEvalReport, error) {
	if m == nil {
		return nil, fmt.Errorf("bridge: nil AircraftModel")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if !isFinite(cfg.FreqHz) || cfg.FreqHz <= 0 {
		cfg.FreqHz = 10e9
	}
	if !isFinite(cfg.AltM) {
		cfg.AltM = 10000.0
	} else if cfg.AltM < -5000.0 {
		cfg.AltM = -5000.0
	} else if cfg.AltM > 86000.0 {
		cfg.AltM = 86000.0
	}
	if !isFinite(cfg.SweepStepDeg) || cfg.SweepStepDeg <= 0 {
		cfg.SweepStepDeg = 5.0
	} else if cfg.SweepStepDeg < 0.5 {
		cfg.SweepStepDeg = 0.5
	} else if cfg.SweepStepDeg > 90.0 {
		cfg.SweepStepDeg = 90.0
	}
	if !isFinite(cfg.Mach) || cfg.Mach <= 0 {
		cfg.Mach = 0.9
	} else if cfg.Mach > 10.0 {
		cfg.Mach = 10.0
	}
	if !isFinite(cfg.PLA) || cfg.PLA <= 0 {
		cfg.PLA = 1.0
	} else if cfg.PLA > 2.0 {
		cfg.PLA = 2.0
	}
	if !isFinite(cfg.EdgeRAMFactor) {
		cfg.EdgeRAMFactor = 1.0
	} else if cfg.EdgeRAMFactor < 0 {
		cfg.EdgeRAMFactor = 0
	}

	// 1. Build 3D PanelMesh from AircraftModel
	pm, err := BuildAircraftPanelMesh(m)
	if err != nil {
		return nil, err
	}

	// 2. Run 3D PO + SBR + PTD 360-degree RCS Sweep
	rcsCfg := rcs.DefaultConfig()
	rcsCfg.FreqHz = cfg.FreqHz
	rcsCfg.DefaultRAM = cfg.RAMStack
	rcsCfg.EdgeRAMFactor = cfg.EdgeRAMFactor
	rcsCfg.SBRGridN = 32 // Fast & accurate for full aircraft sweeps
	solver := rcs.NewSolver(pm, rcsCfg)
	sw, err := solver.Sweep360(ctx, 0.0, cfg.SweepStepDeg)
	if err != nil {
		return nil, err
	}

	// 3. Run LO Stealth Planform / Canted-Tail / S-Duct LOS / IWB Door-Delta Audit
	hasSDuct := false
	hasStealthNoz := false
	for _, nac := range m.Geometry.Nacelles {
		if nac.InletType == "dsi" || nac.InletType == "caret" {
			hasSDuct = true
		}
		if nac.NozzleType == "tvc_2d" {
			hasStealthNoz = true
		}
	}
	audit := rcs.AuditStealth(m, pm, rcs.AuditConfig{
		FreqHz:          cfg.FreqHz,
		HasSDuctOffset:  hasSDuct,
		FrontalBaseDBSM: sw.Frontal.MedianDBSM,
	})

	// Add exposed compressor-face cavity RCS onto frontal/all-aspect sweep if direct LOS exists!
	var cavityAddM2 float64
	for _, ic := range audit.IntakeLOSChecks {
		if ic.HasDirectLOS {
			cavityAddM2 += rcs.DBSMToM2(ic.EstCavityDBSM)
		}
	}
	if isFinite(cavityAddM2) && cavityAddM2 > 0 {
		// Exposed compressor face dominates frontal +/-45 deg sector
		for i := range sw.Samples {
			az := sw.Samples[i].AzDeg
			if az <= 45.0 || az >= 315.0 {
				cosAz := math.Cos(az * deg2Rad)
				sw.Samples[i].TotalM2 += cavityAddM2 * cosAz * cosAz
				sw.Samples[i].TotalDBSM = rcs.M2ToDBSM(sw.Samples[i].TotalM2)
			}
		}
		// Recompute frontal sector budget with cavity return included
		var front []rcs.AspectResult
		for _, sm := range sw.Samples {
			if sm.AzDeg <= 30.0 || sm.AzDeg >= 330.0 {
				front = append(front, sm)
			}
		}
		sw.Frontal = recomputeBudget("Frontal (±30°)", front)
		audit.IWBDoorClosedDBSM = sw.Frontal.MedianDBSM
		audit.IWBDoorOpenDBSM = rcs.M2ToDBSM(rcs.DBSMToM2(audit.IWBDoorClosedDBSM) + 0.12*2.4)
		audit.IWBDoorSpikeDeltaDB = audit.IWBDoorOpenDBSM - audit.IWBDoorClosedDBSM
	}

	// 4. Propulsion exhaust temperature via pkg/prop Brayton solver + IR MWIR/LWIR Signature
	exhaustTempK := estimateExhaustTempK(m, cfg.AltM, cfg.Mach, cfg.PLA)
	nozType := ir.NozzleAxisymmetric
	skinEmiss := 0.85
	if hasStealthNoz {
		nozType = ir.NozzleStealth2D
		skinEmiss = 0.60
	}
	irCfg := ir.TargetConfig{
		AltM:           cfg.AltM,
		Mach:           cfg.Mach,
		RelHumidity:    0.30,
		WetAreaM2:      pm.WetArea(),
		SkinEmissivity: skinEmiss,
		NozzleType:     nozType,
		NozzleExitArea: 0.75,
		NozzleTempK:    0.82 * exhaustTempK,
		PlumeTempK:     exhaustTempK,
		AfterburnerOn:  cfg.PLA > 1.05,
	}
	irMWIR := ir.EvaluateSignature(irCfg, ir.DefaultFighterIRST(ir.BandMWIR))
	irLWIR := ir.EvaluateSignature(irCfg, ir.DefaultFighterIRST(ir.BandLWIR))

	// 5. Nose Radome AESA Fit & Fire-Control Radar Design
	fit := aesa.FitNoseAperture(m, 0.14, 0.08)
	var radarSpec aesa.RadarSpec
	if cfg.RadarOverride != nil {
		radarSpec = *cfg.RadarOverride
	} else if cfg.RAMStack != nil {
		radarSpec = aesa.Default5thGenAESA(fit)
	} else {
		radarSpec = aesa.Default4thGenMSA(fit)
	}
	radarMetrics := radarSpec.Derive()

	// 6. Internal Weapons Bay Packaging (if configured)
	var iwbRep *iwb.FitReport
	if cfg.IWB != nil {
		r := iwb.ValidateLoadout(m, *cfg.IWB, cfg.Loadout, sw.Frontal.MedianM2)
		iwbRep = &r
	}

	// 7. BVR First-Look / First-Shot & Survivability Engagement Analysis
	duels := engagement.EvaluateEngagement(
		radarSpec, sw, &irMWIR, engagement.DefaultSelfScreenECM(), cfg.AltM, cfg.Threats,
	)

	return &FighterEvalReport{
		AircraftID:   m.Meta.ID,
		AircraftName: m.Meta.Name,
		PanelCount:   len(pm.Faces),
		RCS:          sw,
		StealthAudit: audit,
		ExhaustTempK: exhaustTempK,
		IRMWIR:       irMWIR,
		IRLWIR:       irLWIR,
		RadomeFit:    fit,
		Radar:        radarSpec,
		RadarMetrics: radarMetrics,
		IWBReport:    iwbRep,
		Engagements:  duels,
	}, nil
}

func estimateExhaustTempK(m *model.AircraftModel, altM, mach, pla float64) float64 {
	if !isFinite(altM) {
		altM = 10000.0
	} else if altM < -5000.0 {
		altM = -5000.0
	} else if altM > 86000.0 {
		altM = 86000.0
	}
	if !isFinite(mach) || mach < 0 {
		mach = 0.9
	} else if mach > 10.0 {
		mach = 10.0
	}
	if !isFinite(pla) || pla <= 0 {
		pla = 1.0
	} else if pla > 2.0 {
		pla = 2.0
	}
	st := atmo.DefaultISA().Sample(altM)
	opr := 30.0
	bpr := 0.35
	tit := 1750.0
	if m != nil && len(m.Propulsion) > 0 {
		p := m.Propulsion[0]
		if isFinite(p.OPR) && p.OPR > 0 {
			opr = p.OPR
		}
		if isFinite(p.BypassRatio) && p.BypassRatio > 0 {
			bpr = p.BypassRatio
		}
		if isFinite(p.TITMaxK) && p.TITMaxK > 0 {
			tit = p.TITMaxK
		}
	}
	cy := prop.CycleConfig{
		Name:              "FighterCycle",
		Arch:              prop.ArchMixedTurbofanAB,
		DesignMassFlowKgS: 105.0,
		BPR:               bpr,
		FPR:               3.6,
		OPR:               opr,
		Tt4MaxK:           tit,
		Tt7MaxK:           2150.0,
		HasAfterburner:    true,
	}
	res, err := prop.SolveBraytonPoint(cy, mach, st.T, st.P, pla, 0.02, 0)
	if err == nil && res != nil && len(res.Stations) > 0 {
		last := res.Stations[len(res.Stations)-1]
		if isFinite(last.Ts) && last.Ts > 350.0 && last.Ts < 5000.0 {
			return last.Ts
		}
		if isFinite(last.Tt) && last.Tt > 350.0 && last.Tt < 5000.0 {
			return last.Tt
		}
	}
	if pla > 1.05 {
		return 1750.0
	}
	return 850.0
}

func recomputeBudget(name string, samples []rcs.AspectResult) rcs.SectorBudget {
	b := rcs.SectorBudget{Name: name}
	if len(samples) == 0 {
		b.MedianDBSM = -80
		b.MeanDBSM = -80
		b.PeakDBSM = -80
		return b
	}
	vals := make([]float64, len(samples))
	sum := 0.0
	peak := 0.0
	peakAz := samples[0].AzDeg
	for i, s := range samples {
		v := s.TotalM2
		if !isFinite(v) || v < 0 {
			v = 0
		}
		vals[i] = v
		sum += v
		if v > peak {
			peak = v
			peakAz = s.AzDeg
		}
	}
	// Simple insertion sort for small slice
	for i := 1; i < len(vals); i++ {
		v := vals[i]
		j := i - 1
		for j >= 0 && vals[j] > v {
			vals[j+1] = vals[j]
			j--
		}
		vals[j+1] = v
	}
	mid := len(vals) / 2
	med := vals[mid]
	if len(vals)%2 == 0 {
		med = 0.5 * (vals[mid-1] + vals[mid])
	}
	mean := sum / float64(len(samples))
	b.MedianM2 = med
	b.MedianDBSM = rcs.M2ToDBSM(med)
	b.MeanM2 = mean
	b.MeanDBSM = rcs.M2ToDBSM(mean)
	b.PeakM2 = peak
	b.PeakDBSM = rcs.M2ToDBSM(peak)
	b.PeakAzDeg = peakAz
	return b
}
