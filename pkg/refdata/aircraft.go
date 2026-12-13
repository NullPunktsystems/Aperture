package refdata

import (
	"math"

	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

const deg2Rad = math.Pi / 180.0

// inertiaDiag builds a symmetric body-frame inertia tensor with optional Ixz product.
func inertiaDiag(ixx, iyy, izz, ixz float64) math3d.Mat3 {
	return math3d.Mat3{
		ixx, 0, -ixz,
		0, iyy, 0,
		-ixz, 0, izz,
	}
}

// Ref1C172 builds the built-in Ref-1 General Aviation (Cessna 172 / Navion)
// validated reference aircraft model in SI units.
func Ref1C172() (*model.AircraftModel, error) {
	m := &model.AircraftModel{
		Schema: model.SchemaAircraft,
		Meta: model.AircraftMetadata{
			ID:             "ref1_ga_c172_navion",
			Name:           "Ref-1: General Aviation (Cessna 172 / Navion)",
			Classification: "ga",
			Author:         "Aperture V&V Reference Library",
			Description:    "Validated FAR Part 23 General Aviation baseline aligned with Roskam/Nelson Appendix B.",
			Tags:           []string{"reference", "ga", "far23", "subsonic"},
		},
		Ref: model.ReferenceGeom{
			SRef:   17.09,
			BRef:   10.18,
			CRef:   1.737,
			MRCCAD: math3d.Vec3{X: 2.85, Y: 0, Z: 0.0},
		},
		Geometry: model.GeometryTree{
			Wings: []model.WingSpec{
				{
					ID:        "main_wing",
					Name:      "Main Wing",
					Role:      "main_wing",
					Symmetric: true,
					OriginCAD: math3d.Vec3{X: 2.34, Y: 0, Z: -0.25},
					Incidence: 2.0 * deg2Rad,
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 2.18, SweepRad: 0.0, Dihedral: 7.5 * deg2Rad, TwistRad: 0.0, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "4415"}, SweepFrac: 0.25},
						{SpanY: 5.09, Chord: 1.18, SweepRad: 0.0, Dihedral: 7.5 * deg2Rad, TwistRad: -2.0 * deg2Rad, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "6410"}, SweepFrac: 0.25},
					},
				},
				{
					ID:        "hstab",
					Name:      "Horizontal Stabilizer",
					Role:      "hstab",
					Symmetric: true,
					OriginCAD: math3d.Vec3{X: 7.15, Y: 0, Z: 0.25},
					Incidence: -1.5 * deg2Rad,
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 1.22, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}, SweepFrac: 0.25},
						{SpanY: 1.98, Chord: 0.80, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}, SweepFrac: 0.25},
					},
				},
				{
					ID:        "vstab",
					Name:      "Vertical Stabilizer",
					Role:      "vstab",
					Symmetric: false,
					OriginCAD: math3d.Vec3{X: 6.95, Y: 0, Z: 0.30},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 1.35, SweepRad: 22.0 * deg2Rad, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}, SweepFrac: 0.25},
						{SpanY: 1.52, Chord: 0.72, SweepRad: 22.0 * deg2Rad, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}, SweepFrac: 0.25},
					},
				},
			},
			Fuselages: []model.FuselageSpec{
				{
					ID:   "fuselage",
					Name: "Main Fuselage",
					Sections: []model.FuselageSection{
						{StationX: 0.0, CenterZ: 0.0, Width: 0.02, Height: 0.02, Shape: "point"},
						{StationX: 1.4, CenterZ: 0.05, Width: 1.15, Height: 1.10, Shape: "superellipse", ExpTop: 2.2, ExpBot: 2.2},
						{StationX: 3.4, CenterZ: 0.15, Width: 1.24, Height: 1.38, Shape: "superellipse", ExpTop: 2.4, ExpBot: 2.0},
						{StationX: 6.2, CenterZ: 0.10, Width: 0.65, Height: 0.78, Shape: "ellipse"},
						{StationX: 8.35, CenterZ: 0.18, Width: 0.12, Height: 0.35, Shape: "ellipse"},
					},
				},
			},
			Controls: []model.ControlSurfaceSpec{
				{ID: "aileron", ParentID: "main_wing", Type: "aileron", Slot: model.SlotAileron, EtaIn: 0.58, EtaOut: 0.96, HingeFracIn: 0.75, HingeFracOut: 0.75, MinDeflRad: -20 * deg2Rad, MaxDeflRad: 20 * deg2Rad, Symmetric: true, AntiSym: true},
				{ID: "flap", ParentID: "main_wing", Type: "flap", Slot: model.SlotFlap, EtaIn: 0.14, EtaOut: 0.56, HingeFracIn: 0.72, HingeFracOut: 0.72, MinDeflRad: 0, MaxDeflRad: 40 * deg2Rad, Symmetric: true},
				{ID: "elevator", ParentID: "hstab", Type: "elevator", Slot: model.SlotElevator, EtaIn: 0.08, EtaOut: 0.98, HingeFracIn: 0.60, HingeFracOut: 0.60, MinDeflRad: -28 * deg2Rad, MaxDeflRad: 23 * deg2Rad, Symmetric: true},
				{ID: "rudder", ParentID: "vstab", Type: "rudder", Slot: model.SlotRudder, EtaIn: 0.08, EtaOut: 0.96, HingeFracIn: 0.60, HingeFracOut: 0.60, MinDeflRad: -25 * deg2Rad, MaxDeflRad: 25 * deg2Rad},
			},
		},
		MassItems: []model.MassItem{
			{
				ID:          "airframe_nominal",
				Name:        "Nominal Cruise Weight & Inertia (Nelson App. B)",
				Category:    "structure",
				MassKg:      1247.38,
				CGCAD:       math3d.Vec3{X: 2.85, Y: 0, Z: 0.0},
				InertiaKgM2: inertiaDiag(1420.9, 4067.5, 4786.0, 0.0),
			},
		},
		Propulsion: []model.PropulsionSpec{
			{
				ID:             "piston_engine",
				Name:           "Continental O-470 / IO-360 Class Piston-Prop",
				Type:           "piston_prop",
				Count:          1,
				ThrustPointCAD: math3d.Vec3{X: 0.15, Y: 0, Z: 0.05},
				MaxThrustN:     3800.0,
			},
		},
		Structure: model.StructureSpec{
			NLimitPos:     3.8,
			NLimitNeg:     -1.52,
			SafetyFactor:  1.5,
			FrontSparFrac: 0.20,
			RearSparFrac:  0.65,
			MaterialSpec:  "AMS-4037 (2024-T3)",
		},
		FCS: model.FCSSpec{
			Architecture: "mechanical",
		},
		Manufacturing: model.ManufacturingSpec{
			PartNumberPrefix:  "AS-REF1",
			CageCode:          "AERO1",
			Standard:          "ASME_Y14_5_2018",
			MinTEThicknessM:   0.0012,
			DefaultProfileTol: 0.0005,
		},
	}
	if err := m.Finalize(); err != nil {
		return nil, err
	}
	return m, nil
}

// Ref2B747 builds the built-in Ref-2 Transonic Commercial Airliner (Boeing 747-100 / NASA CRM)
// validated reference aircraft model in SI units.
func Ref2B747() (*model.AircraftModel, error) {
	m := &model.AircraftModel{
		Schema: model.SchemaAircraft,
		Meta: model.AircraftMetadata{
			ID:             "ref2_airliner_b747_crm",
			Name:           "Ref-2: Transonic Airliner (Boeing 747-100 / NASA CRM)",
			Classification: "airliner",
			Author:         "Aperture V&V Reference Library",
			Description:    "Validated FAR Part 25 transonic widebody aligned with Heffley & Jewell NASA CR-2144.",
			Tags:           []string{"reference", "airliner", "far25", "transonic"},
		},
		Ref: model.ReferenceGeom{
			SRef:   510.97,
			BRef:   59.64,
			CRef:   8.324,
			MRCCAD: math3d.Vec3{X: 34.4, Y: 0, Z: 0.0},
		},
		Geometry: model.GeometryTree{
			Wings: []model.WingSpec{
				{
					ID:        "main_wing",
					Name:      "Swept Transonic Wing",
					Role:      "main_wing",
					Symmetric: true,
					OriginCAD: math3d.Vec3{X: 21.5, Y: 0, Z: -1.4},
					Incidence: 2.0 * deg2Rad,
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 15.2, SweepRad: 37.5 * deg2Rad, Dihedral: 7.0 * deg2Rad, TwistRad: 2.0 * deg2Rad, Airfoil: model.AirfoilSpec{Type: "sc2", Code: "SC(2)-0714"}, SweepFrac: 0.25},
						{SpanY: 11.2, Chord: 9.8, SweepRad: 37.5 * deg2Rad, Dihedral: 7.0 * deg2Rad, TwistRad: 0.0, Airfoil: model.AirfoilSpec{Type: "sc2", Code: "SC(2)-0712"}, SweepFrac: 0.25},
						{SpanY: 29.82, Chord: 4.03, SweepRad: 37.5 * deg2Rad, Dihedral: 7.0 * deg2Rad, TwistRad: -3.5 * deg2Rad, Airfoil: model.AirfoilSpec{Type: "sc2", Code: "SC(2)-0710"}, SweepFrac: 0.25},
					},
				},
				{
					ID:        "hstab",
					Name:      "Horizontal Stabilizer",
					Role:      "hstab",
					Symmetric: true,
					OriginCAD: math3d.Vec3{X: 59.5, Y: 0, Z: 1.2},
					Incidence: -1.0 * deg2Rad,
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 8.6, SweepRad: 34.0 * deg2Rad, Dihedral: 7.0 * deg2Rad, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0010"}, SweepFrac: 0.25},
						{SpanY: 11.08, Chord: 3.7, SweepRad: 34.0 * deg2Rad, Dihedral: 7.0 * deg2Rad, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0009"}, SweepFrac: 0.25},
					},
				},
				{
					ID:        "vstab",
					Name:      "Vertical Stabilizer",
					Role:      "vstab",
					Symmetric: false,
					OriginCAD: math3d.Vec3{X: 54.0, Y: 0, Z: 2.8},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 11.5, SweepRad: 43.0 * deg2Rad, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0011"}, SweepFrac: 0.25},
						{SpanY: 9.85, Chord: 4.15, SweepRad: 43.0 * deg2Rad, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0009"}, SweepFrac: 0.25},
					},
				},
			},
			Fuselages: []model.FuselageSpec{
				{
					ID:   "fuselage",
					Name: "Widebody Fuselage",
					Sections: []model.FuselageSection{
						{StationX: 0.0, CenterZ: -0.4, Width: 0.05, Height: 0.05, Shape: "point"},
						{StationX: 6.5, CenterZ: 0.0, Width: 5.4, Height: 5.6, Shape: "ellipse"},
						{StationX: 16.0, CenterZ: 0.4, Width: 6.5, Height: 7.8, Shape: "superellipse", ExpTop: 2.1, ExpBot: 2.0},
						{StationX: 50.0, CenterZ: 0.0, Width: 6.5, Height: 6.5, Shape: "ellipse"},
						{StationX: 68.6, CenterZ: 1.3, Width: 0.8, Height: 1.2, Shape: "ellipse"},
					},
				},
			},
			Nacelles: []model.NacelleSpec{
				{ID: "nacelle_inb", Name: "Inboard Turbofan Nacelle", OriginCAD: math3d.Vec3{X: 25.0, Y: 11.8, Z: -2.4}, Length: 5.2, InletDia: 2.35, MaxDia: 2.65, ExitDia: 1.85, InletType: "pitot", NozzleType: "convergent", Symmetric: true},
				{ID: "nacelle_outb", Name: "Outboard Turbofan Nacelle", OriginCAD: math3d.Vec3{X: 32.5, Y: 20.8, Z: -1.8}, Length: 5.2, InletDia: 2.35, MaxDia: 2.65, ExitDia: 1.85, InletType: "pitot", NozzleType: "convergent", Symmetric: true},
			},
			Controls: []model.ControlSurfaceSpec{
				{ID: "aileron", ParentID: "main_wing", Type: "aileron", Slot: model.SlotAileron, EtaIn: 0.72, EtaOut: 0.96, HingeFracIn: 0.75, HingeFracOut: 0.75, MinDeflRad: -25 * deg2Rad, MaxDeflRad: 25 * deg2Rad, Symmetric: true, AntiSym: true},
				{ID: "flap", ParentID: "main_wing", Type: "flap", Slot: model.SlotFlap, EtaIn: 0.14, EtaOut: 0.70, HingeFracIn: 0.74, HingeFracOut: 0.74, MinDeflRad: 0, MaxDeflRad: 30 * deg2Rad, Symmetric: true},
				{ID: "elevator", ParentID: "hstab", Type: "elevator", Slot: model.SlotElevator, EtaIn: 0.10, EtaOut: 0.95, HingeFracIn: 0.65, HingeFracOut: 0.65, MinDeflRad: -23 * deg2Rad, MaxDeflRad: 17 * deg2Rad, Symmetric: true},
				{ID: "rudder", ParentID: "vstab", Type: "rudder", Slot: model.SlotRudder, EtaIn: 0.08, EtaOut: 0.94, HingeFracIn: 0.65, HingeFracOut: 0.65, MinDeflRad: -25 * deg2Rad, MaxDeflRad: 25 * deg2Rad},
			},
		},
		MassItems: []model.MassItem{
			{
				ID:          "airframe_cruise",
				Name:        "NASA CR-2144 Cruise Mass & Inertia",
				Category:    "structure",
				MassKg:      288773.0,
				CGCAD:       math3d.Vec3{X: 34.4, Y: 0, Z: 0.0},
				InertiaKgM2: inertiaDiag(24675886.0, 44877574.0, 67384152.0, 1315143.0),
			},
		},
		Propulsion: []model.PropulsionSpec{
			{
				ID:             "high_bpr_turbofans",
				Name:           "4x JT9D / CFM56-Class High-Bypass Turbofan",
				Type:           "turbofan",
				Count:          4,
				ThrustPointCAD: math3d.Vec3{X: 28.5, Y: 0, Z: -2.1},
				MaxThrustN:     209000.0,
				BypassRatio:    5.1,
				OPR:            24.5,
				TITMaxK:        1550.0,
			},
		},
		Structure: model.StructureSpec{
			NLimitPos:     2.5,
			NLimitNeg:     -1.0,
			SafetyFactor:  1.5,
			FrontSparFrac: 0.15,
			RearSparFrac:  0.65,
			MaterialSpec:  "AMS-4045 (7075-T6)",
		},
		FCS: model.FCSSpec{
			Architecture: "sas",
			Gains: map[string]float64{
				"yaw_damper_kr": 2.4,
			},
		},
		Manufacturing: model.ManufacturingSpec{
			PartNumberPrefix:  "AS-REF2",
			CageCode:          "AERO2",
			Standard:          "ASME_Y14_5_2018",
			MinTEThicknessM:   0.0020,
			DefaultProfileTol: 0.0010,
		},
	}
	if err := m.Finalize(); err != nil {
		return nil, err
	}
	return m, nil
}

// Ref4HALE builds the built-in Ref-4 High-Altitude Long-Endurance Civil UAV
// validated reference aircraft model in SI units.
func Ref4HALE() (*model.AircraftModel, error) {
	m := &model.AircraftModel{
		Schema: model.SchemaAircraft,
		Meta: model.AircraftMetadata{
			ID:             "ref4_hale_uav",
			Name:           "Ref-4: High-Aspect-Ratio HALE UAV",
			Classification: "uav",
			Author:         "Aperture V&V Reference Library",
			Description:    "High-AR=22 low-Reynolds composite HALE UAV for laminar separation bubble & p-k flutter screening.",
			Tags:           []string{"reference", "uav", "hale", "low-re", "aeroelastic"},
		},
		Ref: model.ReferenceGeom{
			SRef:   55.68,
			BRef:   35.0,
			CRef:   1.66,
			MRCCAD: math3d.Vec3{X: 7.0, Y: 0, Z: 0.0},
		},
		Geometry: model.GeometryTree{
			Wings: []model.WingSpec{
				{
					ID:        "main_wing",
					Name:      "High-AR Composite Wing",
					Role:      "main_wing",
					Symmetric: true,
					OriginCAD: math3d.Vec3{X: 5.80, Y: 0, Z: -0.20},
					Incidence: 3.0 * deg2Rad,
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 2.20, SweepRad: 5.0 * deg2Rad, Dihedral: 3.0 * deg2Rad, Airfoil: model.AirfoilSpec{Type: "naca6", Code: "64418"}, SweepFrac: 0.25},
						{SpanY: 17.5, Chord: 0.99, SweepRad: 5.0 * deg2Rad, Dihedral: 3.0 * deg2Rad, TwistRad: -2.0 * deg2Rad, Airfoil: model.AirfoilSpec{Type: "naca6", Code: "64415"}, SweepFrac: 0.25},
					},
				},
				{
					ID:        "vtail",
					Name:      "V-Tail Empennage",
					Role:      "vtail",
					Symmetric: true,
					OriginCAD: math3d.Vec3{X: 11.8, Y: 0, Z: 0.35},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 1.50, SweepRad: 25.0 * deg2Rad, Dihedral: 38.0 * deg2Rad, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}, SweepFrac: 0.25},
						{SpanY: 3.10, Chord: 0.78, SweepRad: 25.0 * deg2Rad, Dihedral: 38.0 * deg2Rad, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0010"}, SweepFrac: 0.25},
					},
				},
			},
			Fuselages: []model.FuselageSpec{
				{
					ID:   "fuselage",
					Name: "SATCOM Pod & Slender Boom",
					Sections: []model.FuselageSection{
						{StationX: 0.0, CenterZ: 0.0, Width: 0.04, Height: 0.04, Shape: "point"},
						{StationX: 2.5, CenterZ: 0.25, Width: 1.45, Height: 1.55, Shape: "ellipse"},
						{StationX: 6.5, CenterZ: 0.05, Width: 1.30, Height: 1.25, Shape: "ellipse"},
						{StationX: 13.5, CenterZ: 0.20, Width: 0.55, Height: 0.65, Shape: "ellipse"},
					},
				},
			},
			Controls: []model.ControlSurfaceSpec{
				{ID: "aileron", ParentID: "main_wing", Type: "aileron", Slot: model.SlotAileron, EtaIn: 0.65, EtaOut: 0.95, HingeFracIn: 0.78, HingeFracOut: 0.78, MinDeflRad: -20 * deg2Rad, MaxDeflRad: 20 * deg2Rad, Symmetric: true, AntiSym: true},
				{ID: "ruddervator", ParentID: "vtail", Type: "elevator", Slot: model.SlotElevator, EtaIn: 0.10, EtaOut: 0.95, HingeFracIn: 0.68, HingeFracOut: 0.68, MinDeflRad: -25 * deg2Rad, MaxDeflRad: 25 * deg2Rad, Symmetric: true},
				{ID: "ruddervator_yaw", ParentID: "vtail", Type: "rudder", Slot: model.SlotRudder, EtaIn: 0.10, EtaOut: 0.95, HingeFracIn: 0.68, HingeFracOut: 0.68, MinDeflRad: -25 * deg2Rad, MaxDeflRad: 25 * deg2Rad, Symmetric: true, AntiSym: true},
			},
		},
		MassItems: []model.MassItem{
			{
				ID:          "uav_nominal",
				Name:        "HALE Mission Gross Weight",
				Category:    "structure",
				MassKg:      4200.0,
				CGCAD:       math3d.Vec3{X: 7.0, Y: 0, Z: 0.0},
				InertiaKgM2: inertiaDiag(145000.0, 22000.0, 162000.0, 420.0),
			},
		},
		Propulsion: []model.PropulsionSpec{
			{
				ID:             "hale_turbofan",
				Name:           "High-Altitude Efficient Turbofan",
				Type:           "turbofan",
				Count:          1,
				ThrustPointCAD: math3d.Vec3{X: 11.2, Y: 0, Z: 0.95},
				MaxThrustN:     33000.0,
				BypassRatio:    4.2,
				OPR:            22.0,
				TITMaxK:        1480.0,
			},
		},
		Structure: model.StructureSpec{
			NLimitPos:     2.5,
			NLimitNeg:     -1.0,
			SafetyFactor:  1.5,
			FrontSparFrac: 0.18,
			RearSparFrac:  0.60,
			MaterialSpec:  "IM7/8552 CFRP Quasi-Isotropic",
		},
		FCS: model.FCSSpec{
			Architecture: "fbw_cas",
			Gains: map[string]float64{
				"gust_load_alleviation": 1.0,
			},
		},
		Manufacturing: model.ManufacturingSpec{
			PartNumberPrefix:  "AS-REF4",
			CageCode:          "AERO4",
			Standard:          "ASME_Y14_5_2018",
			MinTEThicknessM:   0.0010,
			DefaultProfileTol: 0.0005,
		},
	}
	if err := m.Finalize(); err != nil {
		return nil, err
	}
	return m, nil
}

// LoadReferenceAircraft loads a built-in Reference AircraftModel by canonical ID or alias.
func LoadReferenceAircraft(id string) (*model.AircraftModel, error) {
	switch id {
	case "ref1", "c172", "navion", "ref1_ga_c172_navion":
		return Ref1C172()
	case "ref2", "b747", "crm", "ref2_airliner_b747_crm":
		return Ref2B747()
	case "ref4", "hale", "uav", "ref4_hale_uav":
		return Ref4HALE()
	default:
		return loadResearchReferenceAircraft(id)
	}
}

// AllReferenceAircraft returns all built-in validated Reference Aircraft in canonical order.
func AllReferenceAircraft() ([]*model.AircraftModel, error) {
	builders := []func() (*model.AircraftModel, error){
		Ref1C172,
		Ref2B747,
		Ref4HALE,
	}
	builders = append(builders, researchReferenceAircraftBuilders()...)
	out := make([]*model.AircraftModel, 0, len(builders))
	for _, fn := range builders {
		m, err := fn()
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}
