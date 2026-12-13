//go:build internal_research

package refdata

import (
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// Ref3F16 builds the built-in Ref-3 Supersonic Relaxed-Static-Stability Fighter
// (F-16 NASA TP-1538, Nguyen et al.) validated reference aircraft model in SI units.
func Ref3F16() (*model.AircraftModel, error) {
	m := &model.AircraftModel{
		Schema: model.SchemaAircraft,
		Meta: model.AircraftMetadata{
			ID:             "ref3_fighter_f16_tp1538",
			Name:           "Ref-3: Supersonic Fighter (F-16 NASA TP-1538)",
			Classification: "fighter",
			Author:         "Aperture V&V Reference Library",
			Description:    "Validated MIL-STD-1797A Class IV RSS supersonic fighter with LERX and FBW pitch-rate/alpha-limiter CAS.",
			Tags:           []string{"reference", "fighter", "supersonic", "rss", "fbw"},
		},
		Ref: model.ReferenceGeom{
			SRef:   27.8709,
			BRef:   9.144,
			CRef:   3.4503,
			MRCCAD: math3d.Vec3{X: 7.75, Y: 0, Z: 0.0},
		},
		Geometry: model.GeometryTree{
			Wings: []model.WingSpec{
				{
					ID:        "main_wing",
					Name:      "Cropped-Delta Wing + LERX",
					Role:      "main_wing",
					Symmetric: true,
					OriginCAD: math3d.Vec3{X: 5.50, Y: 0, Z: 0.0},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 5.05, SweepRad: 40.0 * deg2Rad, Airfoil: model.AirfoilSpec{Type: "naca6", Code: "64A204"}, SweepFrac: 0.0},
						{SpanY: 1.25, Chord: 4.10, SweepRad: 40.0 * deg2Rad, Airfoil: model.AirfoilSpec{Type: "naca6", Code: "64A204"}, SweepFrac: 0.0},
						{SpanY: 4.572, Chord: 1.15, SweepRad: 40.0 * deg2Rad, Airfoil: model.AirfoilSpec{Type: "naca6", Code: "64A204"}, SweepFrac: 0.0},
					},
				},
				{
					ID:        "lerx",
					Name:      "Leading-Edge Root Extension",
					Role:      "lerx",
					Symmetric: true,
					OriginCAD: math3d.Vec3{X: 3.10, Y: 0.55, Z: 0.0},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 2.55, SweepRad: 72.0 * deg2Rad, Airfoil: model.AirfoilSpec{Type: "biconvex", ThickMax: 0.04}, SweepFrac: 0.0},
						{SpanY: 0.70, Chord: 0.35, SweepRad: 72.0 * deg2Rad, Airfoil: model.AirfoilSpec{Type: "biconvex", ThickMax: 0.04}, SweepFrac: 0.0},
					},
				},
				{
					ID:        "hstab",
					Name:      "All-Moving Horizontal Stabilator",
					Role:      "hstab",
					Symmetric: true,
					OriginCAD: math3d.Vec3{X: 11.4, Y: 0.72, Z: -0.15},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 2.55, SweepRad: 40.0 * deg2Rad, Dihedral: -10.0 * deg2Rad, Airfoil: model.AirfoilSpec{Type: "biconvex", ThickMax: 0.045}, SweepFrac: 0.0},
						{SpanY: 2.08, Chord: 0.85, SweepRad: 40.0 * deg2Rad, Dihedral: -10.0 * deg2Rad, Airfoil: model.AirfoilSpec{Type: "biconvex", ThickMax: 0.045}, SweepFrac: 0.0},
					},
				},
				{
					ID:        "vstab",
					Name:      "Vertical Fin",
					Role:      "vstab",
					Symmetric: false,
					OriginCAD: math3d.Vec3{X: 10.6, Y: 0, Z: 0.45},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 3.45, SweepRad: 47.5 * deg2Rad, Airfoil: model.AirfoilSpec{Type: "biconvex", ThickMax: 0.05}, SweepFrac: 0.0},
						{SpanY: 3.25, Chord: 0.85, SweepRad: 47.5 * deg2Rad, Airfoil: model.AirfoilSpec{Type: "biconvex", ThickMax: 0.05}, SweepFrac: 0.0},
					},
				},
			},
			Fuselages: []model.FuselageSpec{
				{
					ID:              "fuselage",
					Name:            "Blended Fighter Fuselage",
					OpenAft:         true,
					ShellThicknessM: 0.04,
					Sections: []model.FuselageSection{
						{StationX: 0.0, CenterZ: 0.0, Width: 0.02, Height: 0.02, Shape: "point"},
						{StationX: 3.2, CenterZ: 0.15, Width: 1.25, Height: 1.15, Shape: "ellipse"},
						{StationX: 7.5, CenterZ: 0.10, Width: 2.15, Height: 1.55, Shape: "superellipse", ExpTop: 2.0, ExpBot: 2.5},
						{StationX: 13.5, CenterZ: 0.0, Width: 1.45, Height: 1.35, Shape: "ellipse"},
						{StationX: 14.8, CenterZ: 0.0, Width: 1.10, Height: 1.10, Shape: "ellipse"},
					},
				},
			},
			Nacelles: []model.NacelleSpec{
				{ID: "chin_inlet", Name: "Ventral Supersonic Inlet", OriginCAD: math3d.Vec3{X: 4.1, Y: 0, Z: -0.75}, Length: 10.5, InletDia: 0.95, MaxDia: 1.18, ExitDia: 1.02, InletType: "ramp", NozzleType: "condi"},
			},
			Controls: []model.ControlSurfaceSpec{
				{ID: "flaperon", ParentID: "main_wing", Type: "aileron", Slot: model.SlotAileron, EtaIn: 0.30, EtaOut: 0.90, HingeFracIn: 0.72, HingeFracOut: 0.72, MinDeflRad: -21.5 * deg2Rad, MaxDeflRad: 21.5 * deg2Rad, Symmetric: true, AntiSym: true},
				{ID: "lef", ParentID: "main_wing", Type: "slat", Slot: model.SlotSlat, EtaIn: 0.28, EtaOut: 0.98, HingeFracIn: 0.20, HingeFracOut: 0.20, MinDeflRad: -2 * deg2Rad, MaxDeflRad: 25 * deg2Rad, Symmetric: true},
				{ID: "stabilator", ParentID: "hstab", Type: "elevator", Slot: model.SlotElevator, EtaIn: 0.0, EtaOut: 1.0, HingeFracIn: 0.40, HingeFracOut: 0.40, MinDeflRad: -25 * deg2Rad, MaxDeflRad: 25 * deg2Rad, Symmetric: true},
				{ID: "rudder", ParentID: "vstab", Type: "rudder", Slot: model.SlotRudder, EtaIn: 0.08, EtaOut: 0.92, HingeFracIn: 0.65, HingeFracOut: 0.65, MinDeflRad: -30 * deg2Rad, MaxDeflRad: 30 * deg2Rad},
			},
		},
		MassItems: []model.MassItem{
			{
				ID:          "fighter_rss_combat",
				Name:        "NASA TP-1538 Combat Weight (x_cg=0.35 MAC)",
				Category:    "structure",
				MassKg:      9295.44,
				CGCAD:       math3d.Vec3{X: 7.75, Y: 0, Z: 0.0},
				InertiaKgM2: inertiaDiag(12874.8, 75673.6, 85552.1, 1331.4),
			},
		},
		Propulsion: []model.PropulsionSpec{
			{
				ID:             "f100_pw_229",
				Name:           "F100-PW-229 Class Afterburning Turbofan",
				Type:           "turbofan",
				Count:          1,
				ThrustPointCAD: math3d.Vec3{X: 14.8, Y: 0, Z: 0.0},
				MaxThrustN:     79180.0,
				MaxABThrustN:   129440.0,
				BypassRatio:    0.36,
				OPR:            32.0,
				TITMaxK:        1750.0,
			},
		},
		Structure: model.StructureSpec{
			NLimitPos:     9.0,
			NLimitNeg:     -3.0,
			SafetyFactor:  1.5,
			FrontSparFrac: 0.18,
			RearSparFrac:  0.68,
			MaterialSpec:  "AMS-4911 (Ti-6Al-4V) / 7075-T6",
		},
		FCS: model.FCSSpec{
			Architecture: "fbw_cas",
			Gains: map[string]float64{
				"kq_pitch":        0.32,
				"kalpha_limiter":  0.50,
				"alpha_limit_rad": 25.0 * deg2Rad,
				"nz_limit_g":      9.0,
			},
		},
		Manufacturing: model.ManufacturingSpec{
			PartNumberPrefix:  "AS-REF3",
			CageCode:          "AERO3",
			Standard:          "ASME_Y14_5_2018",
			MinTEThicknessM:   0.0010,
			DefaultProfileTol: 0.0004,
		},
	}
	if err := m.Finalize(); err != nil {
		return nil, err
	}
	return m, nil
}
