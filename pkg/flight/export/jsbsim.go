package export

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"math"
	"strings"

	flightfcs "github.com/NullPunktsystems/Aperture/pkg/flight/fcs"
)

// JSBSimConfig models a complete JSBSim v2.0 <fdm_config> XML document.
type JSBSimConfig struct {
	XMLName         xml.Name              `xml:"fdm_config"`
	Name            string                `xml:"name,attr"`
	Version         string                `xml:"version,attr"`
	Release         string                `xml:"release,attr"`
	FileHeader      JSBSimFileHeader      `xml:"fileheader"`
	Metrics         JSBSimMetrics         `xml:"metrics"`
	MassBalance     JSBSimMassBalance     `xml:"mass_balance"`
	GroundReactions JSBSimGroundReactions `xml:"ground_reactions"`
	Propulsion      JSBSimPropulsion      `xml:"propulsion"`
	FlightControl   JSBSimFlightControl   `xml:"flight_control"`
	Aerodynamics    JSBSimAerodynamics    `xml:"aerodynamics"`
}

type JSBSimFileHeader struct {
	Author      string `xml:"author"`
	FileDate    string `xml:"filecreationdate"`
	Version     string `xml:"version"`
	Description string `xml:"description"`
}

type JSBSimUnitFloat struct {
	Unit  string `xml:"unit,attr,omitempty"`
	Value string `xml:",chardata"`
}

type JSBSimLocation struct {
	Name string `xml:"name,attr,omitempty"`
	Unit string `xml:"unit,attr"`
	X    string `xml:"x"`
	Y    string `xml:"y"`
	Z    string `xml:"z"`
}

type JSBSimMetrics struct {
	WingArea JSBSimUnitFloat  `xml:"wingarea"`
	WingSpan JSBSimUnitFloat  `xml:"wingspan"`
	Chord    JSBSimUnitFloat  `xml:"chord"`
	Locations []JSBSimLocation `xml:"location"`
}

type JSBSimMassBalance struct {
	Ixx     JSBSimUnitFloat `xml:"ixx"`
	Iyy     JSBSimUnitFloat `xml:"iyy"`
	Izz     JSBSimUnitFloat `xml:"izz"`
	Ixz     JSBSimUnitFloat `xml:"ixz"`
	EmptyWt JSBSimUnitFloat `xml:"emptywt"`
	CG      JSBSimLocation  `xml:"location"`
}

type JSBSimContact struct {
	Type        string          `xml:"type,attr"`
	Name        string          `xml:"name,attr"`
	Location    JSBSimLocation  `xml:"location"`
	StaticFric  string          `xml:"static_friction"`
	DynamicFric string          `xml:"dynamic_friction"`
	RollingFric string          `xml:"rolling_friction"`
	Spring      JSBSimUnitFloat `xml:"spring_coeff"`
	Damping     JSBSimUnitFloat `xml:"damping_coeff"`
	MaxSteer    JSBSimUnitFloat `xml:"max_steer"`
	BrakeGroup  string          `xml:"brake_group"`
	Retractable int             `xml:"retractable"`
}

type JSBSimGroundReactions struct {
	Contacts []JSBSimContact `xml:"contact"`
}

type JSBSimThruster struct {
	File     string         `xml:"file,attr"`
	Location JSBSimLocation `xml:"location"`
	Orient   JSBSimLocation `xml:"orient"`
}

type JSBSimEngine struct {
	File     string         `xml:"file,attr"`
	Location JSBSimLocation `xml:"location"`
	Feed     int            `xml:"feed"`
	Thruster JSBSimThruster `xml:"thruster"`
}

type JSBSimTank struct {
	Type     string          `xml:"type,attr"`
	Location JSBSimLocation  `xml:"location"`
	Capacity JSBSimUnitFloat `xml:"capacity"`
	Contents JSBSimUnitFloat `xml:"contents"`
}

type JSBSimPropulsion struct {
	Engines []JSBSimEngine `xml:"engine"`
	Tanks   []JSBSimTank   `xml:"tank"`
}

type JSBSimFCSTableVar struct {
	Lookup string `xml:"lookup,attr,omitempty"`
	Value  string `xml:",chardata"`
}

type JSBSimFCSTable struct {
	IndependentVar JSBSimFCSTableVar `xml:"independentVar"`
	TableData      string            `xml:"tableData"`
}

type JSBSimFCSComponent struct {
	XMLName xml.Name
	Name    string          `xml:"name,attr"`
	Inputs  []string        `xml:"input,omitempty"`
	Gain    string          `xml:"gain,omitempty"`
	Table   *JSBSimFCSTable `xml:"table,omitempty"`
	Clipto  *JSBSimClip     `xml:"clipto,omitempty"`
	Output  string          `xml:"output,omitempty"`
}

type JSBSimClip struct {
	Min string `xml:"min"`
	Max string `xml:"max"`
}

type JSBSimChannel struct {
	Name       string               `xml:"name,attr"`
	Components []JSBSimFCSComponent `xml:",any"`
}

type JSBSimFlightControl struct {
	Name     string          `xml:"name,attr"`
	Channels []JSBSimChannel `xml:"channel"`
}

type JSBSimProduct struct {
	Properties []string `xml:"property,omitempty"`
	Values     []string `xml:"value,omitempty"`
}

type JSBSimAeroFunction struct {
	Name        string        `xml:"name,attr"`
	Description string        `xml:"description"`
	Product     JSBSimProduct `xml:"product"`
}

type JSBSimAeroAxis struct {
	Name      string               `xml:"name,attr"`
	Functions []JSBSimAeroFunction `xml:"function"`
}

type JSBSimAerodynamics struct {
	Axes []JSBSimAeroAxis `xml:"axis"`
}

func fmtF(v float64) string {
	return fmt.Sprintf("%.5f", v)
}

// ExportJSBSim generates a complete, schema-valid JSBSim v2.0 (<fdm_config>)
// XML model containing <metrics>, <mass_balance>, <ground_reactions>,
// <propulsion>, <flight_control> (with differential, ARI, flap-pitch trim, and
// Q-feel gain scheduling), and 6-axis <aerodynamics>.
func ExportJSBSim(in ExportInput) ([]byte, error) {
	if err := CheckLicenseGate(in.Model); err != nil {
		return nil, err
	}
	if err := ValidateExportInput(in); err != nil {
		return nil, err
	}

	_, _, _, _, landFlapDeg, _ := phaseSpeeds(in.Phases)
	const deg2rad = math.Pi / 180.0
	kDiff := in.Mixer.AileronDifferential
	leftAilMaxRad := 22.0 * deg2rad / math.Max(0.25, 1.0+0.65*kDiff)
	rightAilUpMaxRad := 22.0 * deg2rad * (1.0 + 0.35*kDiff)
	flapCompGain := 0.0
	if landFlapDeg > 1e-3 {
		flapCompGain = in.Mixer.FlapPitch.Evaluate(landFlapDeg) / landFlapDeg
	}

	contacts := make([]JSBSimContact, 0, len(in.GearContacts))
	for _, gc := range in.GearContacts {
		steer := "0.0"
		brake := "MAIN"
		if gc.Steerable {
			steer = "25.0"
			brake = "NONE"
		}
		retract := 0
		if gc.Retractable {
			retract = 1
		}
		contacts = append(contacts, JSBSimContact{
			Type: "BOGEY",
			Name: gc.Name,
			Location: JSBSimLocation{
				Unit: "M",
				X:    fmtF(gc.LocationCAD.X),
				Y:    fmtF(gc.LocationCAD.Y),
				Z:    fmtF(gc.LocationCAD.Z),
			},
			StaticFric:  "0.80",
			DynamicFric: "0.50",
			RollingFric: "0.02",
			Spring:      JSBSimUnitFloat{Unit: "N/M", Value: fmt.Sprintf("%.2f", math.Max(1000.0, gc.SpringNPerM))},
			Damping:     JSBSimUnitFloat{Unit: "N/M/SEC", Value: fmt.Sprintf("%.2f", math.Max(100.0, gc.DampingNSm))},
			MaxSteer:    JSBSimUnitFloat{Unit: "DEG", Value: steer},
			BrakeGroup:  brake,
			Retractable: retract,
		})
	}
	if len(contacts) == 0 {
		contacts = append(contacts, JSBSimContact{
			Type:        "BOGEY",
			Name:        "NOSE",
			Location:    JSBSimLocation{Unit: "M", X: fmtF(in.CGCAD.X - 1.2), Y: "0.00000", Z: fmtF(in.CGCAD.Z - 1.0)},
			StaticFric:  "0.80",
			DynamicFric: "0.50",
			RollingFric: "0.02",
			Spring:      JSBSimUnitFloat{Unit: "N/M", Value: "45000.00"},
			Damping:     JSBSimUnitFloat{Unit: "N/M/SEC", Value: "4500.00"},
			MaxSteer:    JSBSimUnitFloat{Unit: "DEG", Value: "25.0"},
			BrakeGroup:  "NONE",
		})
	}

	engFile := sanitizeSlug(in.Propulsion.Type)
	thrusterFile := "direct_thruster"
	if in.Propulsion.PropDiamM > 0 {
		thrusterFile = "fixed_pitch_prop"
	}
	engPts := in.Propulsion.ThrusterPoints
	if len(engPts) == 0 {
		engPts = append(engPts, in.CGCAD)
	}
	engines := make([]JSBSimEngine, 0, len(engPts))
	for _, pt := range engPts {
		loc := JSBSimLocation{Unit: "M", X: fmtF(pt.X), Y: fmtF(pt.Y), Z: fmtF(pt.Z)}
		engines = append(engines, JSBSimEngine{
			File:     engFile,
			Location: loc,
			Feed:     0,
			Thruster: JSBSimThruster{
				File:     thrusterFile,
				Location: loc,
				Orient:   JSBSimLocation{Unit: "DEG", X: "0.0", Y: "0.0", Z: "0.0"},
			},
		})
	}

	fuelKg := math.Max(1.0, in.FuelMassKg)
	tanks := []JSBSimTank{
		{
			Type:     "FUEL",
			Location: JSBSimLocation{Unit: "M", X: fmtF(in.CGCAD.X), Y: fmtF(in.CGCAD.Y), Z: fmtF(in.CGCAD.Z)},
			Capacity: JSBSimUnitFloat{Unit: "KG", Value: fmt.Sprintf("%.3f", fuelKg)},
			Contents: JSBSimUnitFloat{Unit: "KG", Value: fmt.Sprintf("%.3f", fuelKg)},
		},
	}

	qFeelTable := buildJSBSimQFeelTable(in.Mixer.QFeel)
	channels := []JSBSimChannel{
		{
			Name: "Flaps",
			Components: []JSBSimFCSComponent{
				{
					XMLName: xml.Name{Local: "pure_gain"},
					Name:    "fcs/flap-schedule-deg",
					Inputs:  []string{"fcs/flap-cmd-norm"},
					Gain:    fmt.Sprintf("%.2f", math.Max(15.0, landFlapDeg)),
					Clipto:  &JSBSimClip{Min: "0.0", Max: "40.0"},
					Output:  "fcs/flap-pos-deg",
				},
			},
		},
		{
			Name: "Pitch",
			Components: []JSBSimFCSComponent{
				{
					XMLName: xml.Name{Local: "scheduled_gain"},
					Name:    "fcs/elevator-qfeel-norm",
					Inputs:  []string{"fcs/elevator-cmd-norm"},
					Table:   qFeelTable,
				},
				{
					XMLName: xml.Name{Local: "pure_gain"},
					Name:    "fcs/elevator-stick-rad",
					Inputs:  []string{"fcs/elevator-qfeel-norm"},
					Gain:    fmtF(-25.0 * deg2rad),
				},
				{
					XMLName: xml.Name{Local: "pure_gain"},
					Name:    "fcs/flap-pitch-comp-rad",
					Inputs:  []string{"fcs/flap-pos-deg"},
					Gain:    fmtF(flapCompGain * deg2rad),
				},
				{
					XMLName: xml.Name{Local: "summer"},
					Name:    "fcs/elevator-sum-rad",
					Inputs:  []string{"fcs/elevator-stick-rad", "fcs/flap-pitch-comp-rad"},
					Clipto:  &JSBSimClip{Min: fmtF(-26.0 * deg2rad), Max: fmtF(20.0 * deg2rad)},
					Output:  "fcs/elevator-pos-rad",
				},
			},
		},
		{
			Name: "Roll",
			Components: []JSBSimFCSComponent{
				{
					XMLName: xml.Name{Local: "scheduled_gain"},
					Name:    "fcs/aileron-qfeel-norm",
					Inputs:  []string{"fcs/aileron-cmd-norm"},
					Table:   qFeelTable,
				},
				{
					XMLName: xml.Name{Local: "pure_gain"},
					Name:    "fcs/left-aileron-differential",
					Inputs:  []string{"fcs/aileron-qfeel-norm"},
					Gain:    fmtF(leftAilMaxRad),
					Clipto:  &JSBSimClip{Min: fmtF(-rightAilUpMaxRad), Max: fmtF(leftAilMaxRad)},
					Output:  "fcs/left-aileron-pos-rad",
				},
				{
					XMLName: xml.Name{Local: "pure_gain"},
					Name:    "fcs/right-aileron-differential",
					Inputs:  []string{"fcs/aileron-qfeel-norm"},
					Gain:    fmtF(-rightAilUpMaxRad),
					Clipto:  &JSBSimClip{Min: fmtF(-rightAilUpMaxRad), Max: fmtF(leftAilMaxRad)},
					Output:  "fcs/right-aileron-pos-rad",
				},
			},
		},
		{
			Name: "Yaw",
			Components: []JSBSimFCSComponent{
				{
					XMLName: xml.Name{Local: "scheduled_gain"},
					Name:    "fcs/rudder-qfeel-norm",
					Inputs:  []string{"fcs/rudder-cmd-norm"},
					Table:   qFeelTable,
				},
				{
					XMLName: xml.Name{Local: "pure_gain"},
					Name:    "fcs/rudder-pedal-rad",
					Inputs:  []string{"fcs/rudder-qfeel-norm"},
					Gain:    fmtF(25.0 * deg2rad),
				},
				{
					XMLName: xml.Name{Local: "pure_gain"},
					Name:    "fcs/ari-feedforward-rad",
					Inputs:  []string{"fcs/left-aileron-pos-rad"},
					Gain:    fmtF(in.Mixer.ARI.KARI),
				},
				{
					XMLName: xml.Name{Local: "summer"},
					Name:    "fcs/rudder-sum-rad",
					Inputs:  []string{"fcs/rudder-pedal-rad", "fcs/ari-feedforward-rad"},
					Clipto:  &JSBSimClip{Min: fmtF(-26.0 * deg2rad), Max: fmtF(26.0 * deg2rad)},
					Output:  "fcs/rudder-pos-rad",
				},
			},
		},
	}

	switch in.Topology {
	case TopologyFlyingWing:
		channels = append(channels, JSBSimChannel{
			Name: "Elevon Mixing",
			Components: []JSBSimFCSComponent{
				{
					XMLName: xml.Name{Local: "summer"},
					Name:    "fcs/left-elevon-mix-rad",
					Inputs:  []string{"fcs/elevator-pos-rad", "fcs/left-aileron-pos-rad"},
					Clipto:  &JSBSimClip{Min: fmtF(-28.0 * deg2rad), Max: fmtF(28.0 * deg2rad)},
					Output:  "fcs/left-elevon-pos-rad",
				},
				{
					XMLName: xml.Name{Local: "summer"},
					Name:    "fcs/right-elevon-mix-rad",
					Inputs:  []string{"fcs/elevator-pos-rad", "fcs/right-aileron-pos-rad"},
					Clipto:  &JSBSimClip{Min: fmtF(-28.0 * deg2rad), Max: fmtF(28.0 * deg2rad)},
					Output:  "fcs/right-elevon-pos-rad",
				},
			},
		})
	case TopologyVTail:
		channels = append(channels, JSBSimChannel{
			Name: "V-Tail Ruddervator Mixing",
			Components: []JSBSimFCSComponent{
				{
					XMLName: xml.Name{Local: "summer"},
					Name:    "fcs/vtail-left-mix-rad",
					Inputs:  []string{"fcs/elevator-pos-rad", "fcs/rudder-pos-rad"},
					Clipto:  &JSBSimClip{Min: fmtF(-28.0 * deg2rad), Max: fmtF(28.0 * deg2rad)},
					Output:  "fcs/vtail-left-pos-rad",
				},
				{
					XMLName: xml.Name{Local: "summer"},
					Name:    "fcs/vtail-right-mix-rad",
					Inputs:  []string{"fcs/elevator-pos-rad", "-fcs/rudder-pos-rad"},
					Clipto:  &JSBSimClip{Min: fmtF(-28.0 * deg2rad), Max: fmtF(28.0 * deg2rad)},
					Output:  "fcs/vtail-right-pos-rad",
				},
			},
		})
	case TopologyCanard:
		channels = append(channels, JSBSimChannel{
			Name: "Canard Pitch Control",
			Components: []JSBSimFCSComponent{
				{
					XMLName: xml.Name{Local: "pure_gain"},
					Name:    "fcs/canard-pitch-rad",
					Inputs:  []string{"fcs/elevator-pos-rad"},
					Gain:    "-1.000000",
					Clipto:  &JSBSimClip{Min: fmtF(-22.0 * deg2rad), Max: fmtF(22.0 * deg2rad)},
					Output:  "fcs/canard-pos-rad",
				},
			},
		})
	}

	a := in.Aero
	axes := []JSBSimAeroAxis{
		{
			Name: "LIFT",
			Functions: []JSBSimAeroFunction{
				aeroTerm("aero/force/Lift_zero", "Zero-alpha lift", []string{"aero/qbar-psf", "metrics/Sw-sqft"}, fmtF(a.CL0)),
				aeroTerm("aero/force/Lift_alpha", "Lift due to alpha", []string{"aero/qbar-psf", "metrics/Sw-sqft", "aero/alpha-rad"}, fmtF(a.CLa)),
				aeroTerm("aero/force/Lift_elevator", "Lift due to elevator", []string{"aero/qbar-psf", "metrics/Sw-sqft", "fcs/elevator-pos-rad"}, fmtF(a.CLde)),
				aeroTerm("aero/force/Lift_flaps", "Lift increment due to flaps", []string{"aero/qbar-psf", "metrics/Sw-sqft", "fcs/flap-pos-deg"}, fmtF(a.CLdf*deg2rad)),
			},
		},
		{
			Name: "DRAG",
			Functions: []JSBSimAeroFunction{
				aeroTerm("aero/force/Drag_zero", "Zero-lift parasitic drag", []string{"aero/qbar-psf", "metrics/Sw-sqft"}, fmtF(a.CD0)),
				aeroTerm("aero/force/Drag_induced", "Quadratic induced drag", []string{"aero/qbar-psf", "metrics/Sw-sqft", "aero/cl-squared"}, fmtF(a.KInduced)),
				aeroTerm("aero/force/Drag_flaps", "Flap profile drag increment", []string{"aero/qbar-psf", "metrics/Sw-sqft", "fcs/flap-pos-deg"}, fmtF(a.CDdf*deg2rad)),
			},
		},
		{
			Name: "SIDE",
			Functions: []JSBSimAeroFunction{
				aeroTerm("aero/force/Side_beta", "Sideforce due to sideslip", []string{"aero/qbar-psf", "metrics/Sw-sqft", "aero/beta-rad"}, fmtF(a.CYb)),
				aeroTerm("aero/force/Side_rudder", "Sideforce due to rudder", []string{"aero/qbar-psf", "metrics/Sw-sqft", "fcs/rudder-pos-rad"}, fmtF(a.CYdr)),
			},
		},
		{
			Name: "ROLL",
			Functions: []JSBSimAeroFunction{
				aeroTerm("aero/moment/Roll_beta", "Dihedral effect", []string{"aero/qbar-psf", "metrics/Sw-sqft", "metrics/bw-ft", "aero/beta-rad"}, fmtF(a.Clb)),
				aeroTerm("aero/moment/Roll_damp", "Roll damping", []string{"aero/qbar-psf", "metrics/Sw-sqft", "metrics/bw-ft", "aero/bi2vel", "velocities/p-aero-rad_sec"}, fmtF(a.Clp)),
				aeroTerm("aero/moment/Roll_aileron", "Roll control effectiveness", []string{"aero/qbar-psf", "metrics/Sw-sqft", "metrics/bw-ft", "fcs/left-aileron-pos-rad"}, fmtF(-a.Clda)),
			},
		},
		{
			Name: "PITCH",
			Functions: []JSBSimAeroFunction{
				aeroTerm("aero/moment/Pitch_zero", "Zero-alpha pitching moment", []string{"aero/qbar-psf", "metrics/Sw-sqft", "metrics/cbarw-ft"}, fmtF(a.Cm0)),
				aeroTerm("aero/moment/Pitch_alpha", "Static longitudinal stability", []string{"aero/qbar-psf", "metrics/Sw-sqft", "metrics/cbarw-ft", "aero/alpha-rad"}, fmtF(a.Cma)),
				aeroTerm("aero/moment/Pitch_damp", "Pitch rate damping", []string{"aero/qbar-psf", "metrics/Sw-sqft", "metrics/cbarw-ft", "aero/ci2vel", "velocities/q-aero-rad_sec"}, fmtF(a.Cmq)),
				aeroTerm("aero/moment/Pitch_elevator", "Elevator pitch authority", []string{"aero/qbar-psf", "metrics/Sw-sqft", "metrics/cbarw-ft", "fcs/elevator-pos-rad"}, fmtF(a.Cmde)),
				aeroTerm("aero/moment/Pitch_flaps", "Flap pitching moment increment", []string{"aero/qbar-psf", "metrics/Sw-sqft", "metrics/cbarw-ft", "fcs/flap-pos-deg"}, fmtF(a.Cmdf*deg2rad)),
			},
		},
		{
			Name: "YAW",
			Functions: []JSBSimAeroFunction{
				aeroTerm("aero/moment/Yaw_beta", "Weathercock directional stability", []string{"aero/qbar-psf", "metrics/Sw-sqft", "metrics/bw-ft", "aero/beta-rad"}, fmtF(a.Cnb)),
				aeroTerm("aero/moment/Yaw_damp", "Yaw rate damping", []string{"aero/qbar-psf", "metrics/Sw-sqft", "metrics/bw-ft", "aero/bi2vel", "velocities/r-aero-rad_sec"}, fmtF(a.Cnr)),
				aeroTerm("aero/moment/Yaw_rudder", "Rudder directional authority", []string{"aero/qbar-psf", "metrics/Sw-sqft", "metrics/bw-ft", "fcs/rudder-pos-rad"}, fmtF(a.Cndr)),
			},
		},
	}

	cfg := JSBSimConfig{
		Name:    sanitizeSlug(in.AircraftName),
		Version: "2.0",
		Release: "PRODUCTION",
		FileHeader: JSBSimFileHeader{
			Author:      "Nullpunkt Aperture Flight Export",
			FileDate:    "2026-01-01",
			Version:     "2.0",
			Description: fmt.Sprintf("%s 6-DOF Flight Dynamics & FCS Mixer Export (QCorner=%.0f Pa)", in.AircraftName, in.Mixer.QFeel.QCornerPa),
		},
		Metrics: JSBSimMetrics{
			WingArea: JSBSimUnitFloat{Unit: "M2", Value: fmtF(in.SRefM2)},
			WingSpan: JSBSimUnitFloat{Unit: "M", Value: fmtF(in.BRefM)},
			Chord:    JSBSimUnitFloat{Unit: "M", Value: fmtF(in.CRefM)},
			Locations: []JSBSimLocation{
				{Name: "AERORP", Unit: "M", X: fmtF(in.AeroRPCAD.X), Y: fmtF(in.AeroRPCAD.Y), Z: fmtF(in.AeroRPCAD.Z)},
				{Name: "EYEPOINT", Unit: "M", X: fmtF(in.CGCAD.X - 0.45), Y: "0.00000", Z: fmtF(in.CGCAD.Z + 0.55)},
				{Name: "VRP", Unit: "M", X: "0.00000", Y: "0.00000", Z: "0.00000"},
			},
		},
		MassBalance: JSBSimMassBalance{
			Ixx:     JSBSimUnitFloat{Unit: "KG*M2", Value: fmtF(in.IxxKgM2)},
			Iyy:     JSBSimUnitFloat{Unit: "KG*M2", Value: fmtF(in.IyyKgM2)},
			Izz:     JSBSimUnitFloat{Unit: "KG*M2", Value: fmtF(in.IzzKgM2)},
			Ixz:     JSBSimUnitFloat{Unit: "KG*M2", Value: fmtF(in.IxzKgM2)},
			EmptyWt: JSBSimUnitFloat{Unit: "KG", Value: fmtF(math.Max(1.0, in.DryMassKg))},
			CG:      JSBSimLocation{Name: "CG", Unit: "M", X: fmtF(in.CGCAD.X), Y: fmtF(in.CGCAD.Y), Z: fmtF(in.CGCAD.Z)},
		},
		GroundReactions: JSBSimGroundReactions{Contacts: contacts},
		Propulsion:      JSBSimPropulsion{Engines: engines, Tanks: tanks},
		FlightControl:   JSBSimFlightControl{Name: "FCS: " + in.AircraftName, Channels: channels},
		Aerodynamics:    JSBSimAerodynamics{Axes: axes},
	}

	raw, err := xml.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("flight/export: marshal JSBSim XML: %w", err)
	}
	var out bytes.Buffer
	out.WriteString(xml.Header)
	out.Write(raw)
	out.WriteByte('\n')
	return out.Bytes(), nil
}

func aeroTerm(name, desc string, props []string, coeff string) JSBSimAeroFunction {
	return JSBSimAeroFunction{
		Name:        name,
		Description: desc,
		Product: JSBSimProduct{
			Properties: props,
			Values:     []string{coeff},
		},
	}
}

func buildJSBSimQFeelTable(qf flightfcs.QFeelLaw) *JSBSimFCSTable {
	const paPerPsf = 47.88025898
	qCorner := qf.QCornerPa
	if qCorner <= 0 || math.IsNaN(qCorner) || math.IsInf(qCorner, 0) {
		qCorner = 1800.0
	}
	multipliers := [...]float64{0.0, 1.0, 1.5, 2.5, 4.0, 8.0, 16.0}
	var sb strings.Builder
	sb.WriteByte('\n')
	for _, mult := range multipliers {
		qPa := mult * qCorner
		qPsf := qPa / paPerPsf
		scale := qf.Evaluate(qPa)
		sb.WriteString(fmt.Sprintf("              %9.3f  %.5f\n", qPsf, scale))
	}
	sb.WriteString("            ")
	return &JSBSimFCSTable{
		IndependentVar: JSBSimFCSTableVar{
			Lookup: "row",
			Value:  "aero/qbar-psf",
		},
		TableData: sb.String(),
	}
}
