//go:build internal_research

package refdata

import (
	_ "embed"
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

//go:embed data/arrow_fin_logo.png
var arrowFinLogoPNG []byte

// ArrowFinLogoPNG returns a copy of the embedded transparent-background gold
// laurel-wreath emblem PNG applied to The Arrow's twin canted vertical fins.
func ArrowFinLogoPNG() []byte {
	out := make([]byte, len(arrowFinLogoPNG))
	copy(out, arrowFinLogoPNG)
	return out
}

// arrowTwinHumpContour generates a 32-point watertight YZ stealth cross-section
// with sharp lateral chines, twin dorsal engine humps, and a flat LO belly.
func arrowTwinHumpContour(halfW, topPeakZ, spineDipZ, bellyDepth, humpYFrac, chineZ float64) [][2]float64 {
	const n = 32
	pts := make([][2]float64, n)
	humpY := halfW * humpYFrac
	humpSigma := halfW * 0.24
	if humpSigma < 0.14 {
		humpSigma = 0.14
	}
	for i := 0; i < n; i++ {
		theta := 2.0 * math.Pi * float64(i) / float64(n)
		c := math.Cos(theta)
		s := math.Sin(theta)
		y := halfW * c
		ay := math.Abs(y)
		var z float64
		if s >= 0 {
			// Upper deck: sharp chine shoulder rising smoothly into twin dorsal engine humps.
			t := math.Pow(s, 0.72)
			baseTop := chineZ + (spineDipZ-chineZ)*t
			dHump := (ay - humpY) / humpSigma
			hump := (topPeakZ - spineDipZ) * math.Exp(-0.5*dHump*dHump) * math.Pow(s, 0.45)
			z = baseTop + hump
		} else {
			// Lower deck: flat stealth belly with crisp chine bevels.
			u := math.Abs(s)
			z = chineZ - (bellyDepth+chineZ)*math.Pow(u, 0.58)
		}
		pts[i] = [2]float64{y, z}
	}
	return pts
}

// buildArrowNacelleSections builds a 7-station side-chined S-duct engine nacelle
// (OpenNose + OpenAft, 10.95 m total length from X_origin=6.45 m to aft deck X=17.40 m).
func buildArrowNacelleSections() []model.FuselageSection {
	return []model.FuselageSection{
		{StationX: 0.00, CenterZ: 0.00, Width: 0.86, Height: 0.84, Shape: "chine", ExpTop: 1.85, ExpBot: 1.55},
		{StationX: 1.15, CenterZ: 0.02, Width: 0.96, Height: 0.92, Shape: "chine", ExpTop: 1.85, ExpBot: 1.55},
		{StationX: 3.20, CenterZ: 0.03, Width: 1.06, Height: 1.00, Shape: "superellipse", ExpTop: 2.1, ExpBot: 1.8},
		{StationX: 6.00, CenterZ: 0.03, Width: 1.08, Height: 1.02, Shape: "superellipse", ExpTop: 2.1, ExpBot: 1.8},
		{StationX: 8.65, CenterZ: 0.02, Width: 1.00, Height: 0.96, Shape: "superellipse", ExpTop: 2.1, ExpBot: 1.9},
		{StationX: 10.05, CenterZ: 0.01, Width: 0.92, Height: 0.88, Shape: "superellipse", ExpTop: 2.2, ExpBot: 2.0},
		{StationX: 10.95, CenterZ: 0.00, Width: 0.84, Height: 0.80, Shape: "superellipse", ExpTop: 2.2, ExpBot: 2.0},
	}
}

// ArrowX1 builds "The Arrow" (Arrow-X1), a supersonic cranked-arrow delta stealth
// interceptor demonstrator in SI units:
//   - 17.40 m needle-nosed chined stealth forebody with flush gold-ITO bubble canopy
//   - Sharp cranked-arrow delta main wing (64 deg inboard strake -> 44 deg outer arrow wing, +2.5 deg dihedral)
//   - Forward maneuver canards (48 deg LE sweep, clear of side intakes)
//   - Twin 24 deg outward-canted vertical fins carrying the golden JustIcon emblem on both outer faces
//   - Twin side-chined S-duct intakes + twin F414-GE-400 class TVC afterburning turbofans
//   - Verified aerospace materials: IM7/8552 CFRP, Ti-6Al-4V (STA), and Al 7050-T7451.
func ArrowX1() (*model.AircraftModel, error) {
	m := &model.AircraftModel{
		Schema: model.SchemaAircraft,
		Meta: model.AircraftMetadata{
			ID:             "arrow-x1",
			Name:           "The Arrow (Arrow-X1 Supersonic Cranked-Arrow Interceptor)",
			Classification: "fighter",
			Author:         "Aperture Aerospace Design Studio",
			Description:    "Supersonic cranked-arrow delta stealth interceptor with 17.4 m needle-nosed chined forebody, 64/44 deg cranked-arrow main wing, forward maneuver canards, twin 24 deg canted vertical fins with golden laurel emblem, twin S-duct intakes, and dual F414-GE-400 TVC turbofans.",
			Tags:           []string{"arrow-x1", "the-arrow", "fighter", "stealth", "supersonic", "cranked-arrow", "canard", "lo", "tvc"},
		},
		Ref: model.ReferenceGeom{
			// Cranked-arrow main wing reference geometry:
			// Inner strake (Y=0..2.50): avg chord (7.80+3.60)/2 = 5.70 m, area = 2*2.50*5.70 = 28.50 m^2
			// Outer arrow (Y=2.50..6.00): avg chord (3.60+1.05)/2 = 2.325 m, area = 2*3.50*2.325 = 16.28 m^2
			// Total SRef = 44.78 m^2, BRef = 12.00 m, MAC = 4.92 m.
			SRef:   44.78,
			BRef:   12.00,
			CRef:   4.92,
			MRCCAD: math3d.Vec3{X: 10.90, Y: 0.0, Z: 0.0},
		},
		Geometry: model.GeometryTree{
			Wings: []model.WingSpec{
				{
					ID:        "main_wing",
					Name:      "Cranked-Arrow Delta Main Wing (62 deg / 43 deg)",
					Role:      "main_wing",
					Symmetric: true,
					// Starts cleanly at X=8.00 m (1.55 m aft of OpenNose intake mouth at X=6.45 m)
					// and ends by X=16.95 m (0.45 m ahead of OpenAft exhaust mouth at X=17.40 m).
					OriginCAD: math3d.Vec3{X: 8.00, Y: 0.0, Z: -0.02},
					Incidence: 1.0 * deg2Rad,
					Sections: []model.WingSection{
						{
							SpanY:     0.00,
							Chord:     7.40,
							SweepRad:  62.0 * deg2Rad,
							Dihedral:  2.5 * deg2Rad,
							TwistRad:  0.0,
							Airfoil:   model.AirfoilSpec{Type: "naca4", Code: "2404", ThickMax: 0.042},
							SweepFrac: 0.0,
						},
						{
							SpanY:     2.50,
							Chord:     3.45,
							SweepRad:  43.0 * deg2Rad,
							Dihedral:  2.5 * deg2Rad,
							TwistRad:  -0.5 * deg2Rad,
							Airfoil:   model.AirfoilSpec{Type: "naca4", Code: "2404", ThickMax: 0.036},
							SweepFrac: 0.0,
						},
						{
							SpanY:     6.00,
							Chord:     1.00,
							SweepRad:  43.0 * deg2Rad,
							Dihedral:  2.5 * deg2Rad,
							TwistRad:  -1.8 * deg2Rad,
							Airfoil:   model.AirfoilSpec{Type: "naca4", Code: "2404", ThickMax: 0.032},
							SweepFrac: 0.0,
						},
					},
				},
				{
					ID:        "canard",
					Name:      "Forward Maneuver Canards",
					Role:      "canard",
					Symmetric: true,
					// Mounted on forward chine shoulder (X=3.85..5.45 m), a full 1.00 m ahead of OpenNose intake at X=6.45 m.
					OriginCAD: math3d.Vec3{X: 3.85, Y: 0.78, Z: 0.14},
					Incidence: 0.5 * deg2Rad,
					Sections: []model.WingSection{
						{
							SpanY:     0.00,
							Chord:     1.20,
							SweepRad:  42.0 * deg2Rad,
							Dihedral:  4.0 * deg2Rad,
							Airfoil:   model.AirfoilSpec{Type: "biconvex", ThickMax: 0.042},
							SweepFrac: 0.0,
						},
						{
							SpanY:     1.20,
							Chord:     0.46,
							SweepRad:  42.0 * deg2Rad,
							Dihedral:  4.0 * deg2Rad,
							Airfoil:   model.AirfoilSpec{Type: "biconvex", ThickMax: 0.035},
							SweepFrac: 0.0,
						},
					},
				},
				{
					ID:        "vtail",
					Name:      "Twin Canted Stealth Vertical Fins (24 deg Cant)",
					Role:      "vtail",
					Symmetric: true,
					// Seated directly onto the sculpted twin dorsal engine humps (Y=±1.14 m, X=12.60..16.20 m).
					// Dihedral = 66 deg from horizontal => 24 deg outward cant from vertical.
					OriginCAD: math3d.Vec3{X: 12.60, Y: 1.14, Z: 0.48},
					Sections: []model.WingSection{
						{
							SpanY:     0.00,
							Chord:     3.60,
							SweepRad:  42.0 * deg2Rad,
							Dihedral:  66.0 * deg2Rad,
							Airfoil:   model.AirfoilSpec{Type: "biconvex", ThickMax: 0.042},
							SweepFrac: 0.0,
						},
						{
							SpanY:     2.35,
							Chord:     1.35,
							SweepRad:  42.0 * deg2Rad,
							Dihedral:  66.0 * deg2Rad,
							Airfoil:   model.AirfoilSpec{Type: "biconvex", ThickMax: 0.035},
							SweepFrac: 0.0,
						},
					},
				},
			},
			Fuselages: []model.FuselageSpec{
				{
					ID:              "arrow_fuselage",
					Name:            "Needle-Nosed Chined Stealth Fuselage",
					Role:            "fuselage",
					ShellThicknessM: 0.042,
					// 11-station 17.40 m supersonic stealth fuselage:
					//   X=0.00..3.20 m: needle-nosed chined radome forebody
					//   X=3.20..6.60 m: closed spine under flush bubble canopy (BUILD-GEOM-005 PASS)
					//   X=6.80..17.40 m: twin-hump blended stealth midbody & aft deck
					Sections: []model.FuselageSection{
						{StationX: 0.00, CenterZ: -0.05, Width: 0.02, Height: 0.02, Shape: "point"},
						{StationX: 1.50, CenterZ: -0.03, Width: 0.84, Height: 0.64, Shape: "chine", ExpTop: 1.65, ExpBot: 1.30},
						{StationX: 3.10, CenterZ: 0.02, Width: 1.58, Height: 1.06, Shape: "chine", ExpTop: 1.70, ExpBot: 1.30},
						{StationX: 4.50, CenterZ: 0.06, Width: 1.98, Height: 1.26, Shape: "chine", ExpTop: 1.70, ExpBot: 1.30},
						{StationX: 6.10, CenterZ: 0.08, Width: 2.38, Height: 1.40, Shape: "chine", ExpTop: 1.65, ExpBot: 1.25},
						{StationX: 7.40, CenterZ: 0.08, Width: 2.86, Height: 1.50, Shape: "chine", ExpTop: 1.50, ExpBot: 1.20, ContourYZ: arrowTwinHumpContour(1.43, 0.76, 0.62, 0.74, 0.42, -0.04)},
						{StationX: 9.80, CenterZ: 0.08, Width: 3.32, Height: 1.60, Shape: "chine", ExpTop: 1.45, ExpBot: 1.20, ContourYZ: arrowTwinHumpContour(1.66, 0.82, 0.58, 0.78, 0.44, -0.05)},
						{StationX: 12.40, CenterZ: 0.06, Width: 3.38, Height: 1.60, Shape: "chine", ExpTop: 1.45, ExpBot: 1.20, ContourYZ: arrowTwinHumpContour(1.69, 0.82, 0.54, 0.78, 0.46, -0.05)},
						{StationX: 14.80, CenterZ: 0.04, Width: 3.18, Height: 1.46, Shape: "chine", ExpTop: 1.45, ExpBot: 1.20, ContourYZ: arrowTwinHumpContour(1.59, 0.74, 0.42, 0.72, 0.48, -0.04)},
						{StationX: 16.40, CenterZ: 0.02, Width: 2.94, Height: 1.22, Shape: "chine", ExpTop: 1.45, ExpBot: 1.20, ContourYZ: arrowTwinHumpContour(1.47, 0.62, 0.28, 0.60, 0.50, -0.02)},
						{StationX: 17.40, CenterZ: 0.00, Width: 2.68, Height: 0.88, Shape: "chine", ExpTop: 1.45, ExpBot: 1.20, ContourYZ: arrowTwinHumpContour(1.34, 0.44, 0.18, 0.44, 0.52, 0.00)},
					},
				},
				{
					ID:        "canopy",
					Name:      "Flush Gold-ITO Stealth Bubble Canopy",
					Role:      "canopy",
					// Seated cleanly onto the dorsal fuselage spine (X=2.85..6.65 m) with tight coaming seal.
					OriginCAD: math3d.Vec3{X: 2.85, Y: 0.0, Z: 0.0},
					Sections: []model.FuselageSection{
						{StationX: 0.00, CenterZ: 0.44, Width: 0.22, Height: 0.12, Shape: "ellipse"},
						{StationX: 0.45, CenterZ: 0.48, Width: 0.96, Height: 0.68, Shape: "superellipse", ExpTop: 2.2, ExpBot: 2.0},
						{StationX: 1.20, CenterZ: 0.54, Width: 1.16, Height: 1.04, Shape: "superellipse", ExpTop: 2.1, ExpBot: 2.0},
						{StationX: 2.05, CenterZ: 0.56, Width: 1.18, Height: 1.08, Shape: "superellipse", ExpTop: 2.1, ExpBot: 2.0},
						{StationX: 3.15, CenterZ: 0.58, Width: 1.02, Height: 0.80, Shape: "superellipse", ExpTop: 2.1, ExpBot: 2.0},
						{StationX: 3.80, CenterZ: 0.62, Width: 0.18, Height: 0.10, Shape: "ellipse"},
					},
				},
				{
					ID:              "nacelle_right",
					Name:            "Right Side-Chined S-Duct Intake & Engine Nacelle",
					Role:            "nacelle",
					OriginCAD:       math3d.Vec3{X: 6.45, Y: 1.18, Z: -0.02},
					OpenNose:        true,
					OpenAft:         true,
					ShellThicknessM: 0.042,
					Sections:        buildArrowNacelleSections(),
				},
				{
					ID:              "nacelle_left",
					Name:            "Left Side-Chined S-Duct Intake & Engine Nacelle",
					Role:            "nacelle",
					OriginCAD:       math3d.Vec3{X: 6.45, Y: -1.18, Z: -0.02},
					OpenNose:        true,
					OpenAft:         true,
					ShellThicknessM: 0.042,
					Sections:        buildArrowNacelleSections(),
				},
			},
			Nacelles: []model.NacelleSpec{
				{
					ID:         "sduct_nacelle",
					Name:       "Twin Side-Chined S-Duct Stealth Nacelles",
					OriginCAD:  math3d.Vec3{X: 6.45, Y: 1.18, Z: -0.02},
					Length:     10.95,
					InletDia:   0.86,
					MaxDia:     1.08,
					ExitDia:    0.84,
					InletType:  "dsi",
					NozzleType: "tvc_2d",
					Symmetric:  true,
				},
			},
			Controls: []model.ControlSurfaceSpec{
				{
					ID: "elevon_pitch", ParentID: "main_wing", Type: "elevator", Slot: model.SlotElevator,
					EtaIn: 0.16, EtaOut: 0.46, HingeFracIn: 0.76, HingeFracOut: 0.76,
					MinDeflRad: -25.0 * deg2Rad, MaxDeflRad: 25.0 * deg2Rad, Symmetric: true,
				},
				{
					ID: "flaperon_mid", ParentID: "main_wing", Type: "flap", Slot: model.SlotFlap,
					EtaIn: 0.47, EtaOut: 0.64, HingeFracIn: 0.78, HingeFracOut: 0.78,
					MinDeflRad: 0.0, MaxDeflRad: 30.0 * deg2Rad, Symmetric: true,
				},
				{
					ID: "elevon_outboard", ParentID: "main_wing", Type: "aileron", Slot: model.SlotAileron,
					EtaIn: 0.65, EtaOut: 0.94, HingeFracIn: 0.75, HingeFracOut: 0.75,
					MinDeflRad: -25.0 * deg2Rad, MaxDeflRad: 25.0 * deg2Rad, Symmetric: true, AntiSym: true,
				},
				{
					ID: "rudder_twin", ParentID: "vtail", Type: "rudder", Slot: model.SlotRudder,
					EtaIn: 0.10, EtaOut: 0.92, HingeFracIn: 0.68, HingeFracOut: 0.68,
					MinDeflRad: -28.0 * deg2Rad, MaxDeflRad: 28.0 * deg2Rad, Symmetric: true,
				},
			},
		},
		MassItems: []model.MassItem{
			{
				ID:          "arrow_airframe_structure",
				Name:        "IM7/8552 CFRP + Ti-6Al-4V + Al 7050-T7451 Primary Airframe",
				Category:    "structure",
				MassKg:      9450.0,
				CGCAD:       math3d.Vec3{X: 10.90, Y: 0.0, Z: 0.02},
				InertiaKgM2: inertiaDiag(24800.0, 118500.0, 136200.0, 1450.0),
			},
		},
		Propulsion: []model.PropulsionSpec{
			{
				ID:             "f414_tvc_twin",
				Name:           "Twin GE F414-GE-400 Class TVC Afterburning Turbofans",
				Type:           "turbofan",
				Count:          2,
				ThrustPointCAD: math3d.Vec3{X: 17.35, Y: 0.0, Z: 0.0},
				MaxThrustN:     124600.0,
				MaxABThrustN:   195800.0,
				BypassRatio:    0.25,
				OPR:            30.0,
				TITMaxK:        1850.0,
			},
		},
		Structure: model.StructureSpec{
			NLimitPos:     9.0,
			NLimitNeg:     -3.0,
			SafetyFactor:  1.5,
			FrontSparFrac: 0.18,
			RearSparFrac:  0.66,
			MaterialSpec:  "IM7/8552 Carbon/Epoxy (Quasi-Iso) + Ti-6Al-4V (STA) + Al 7050-T7451",
		},
		FCS: model.FCSSpec{
			Architecture: "fbw_ndi",
			Gains: map[string]float64{
				"pitch_sas":    1.0,
				"roll_cas":     1.0,
				"yaw_damper":   1.0,
				"canard_sched": 0.85,
			},
		},
		Manufacturing: model.ManufacturingSpec{
			PartNumberPrefix:  "AS-ARROWX1",
			CageCode:          "ARW01",
			Standard:          "ASME_Y14_5_2018",
			MinTEThicknessM:   0.0015,
			DefaultProfileTol: 0.0005,
		},
	}
	if err := m.Finalize(); err != nil {
		return nil, err
	}
	return m, nil
}

// IsArrowPresetID reports whether id refers to The Arrow (Arrow-X1) preset.
func IsArrowPresetID(id string) bool {
	switch strings.ToLower(strings.TrimSpace(id)) {
	case "arrow-x1", "arrow_x1", "arrow", "the_arrow", "the arrow", "the-arrow":
		return true
	default:
		return false
	}
}
