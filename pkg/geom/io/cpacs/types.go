package cpacs

import (
	"encoding/xml"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Document is the root DLR CPACS v3.5 XML document structure.
type Document struct {
	XMLName  xml.Name `xml:"cpacs"`
	Version  string   `xml:"version,attr"`
	Header   Header   `xml:"header"`
	Vehicles Vehicles `xml:"vehicles"`
}

type Header struct {
	Name        string `xml:"name"`
	Creator     string `xml:"creator"`
	Version     string `xml:"version"`
	Description string `xml:"description,omitempty"`
}

type Vehicles struct {
	Aircraft AircraftList `xml:"aircraft"`
	Profiles *ProfilesXML `xml:"profiles,omitempty"`
}

type ProfilesXML struct {
	WingAirfoils     *WingAirfoilsXML     `xml:"wingAirfoils,omitempty"`
	FuselageProfiles *FuselageProfilesXML `xml:"fuselageProfiles,omitempty"`
}

type WingAirfoilsXML struct {
	Items []WingAirfoilProfileXML `xml:"wingAirfoil"`
}

type WingAirfoilProfileXML struct {
	UID       string        `xml:"uID,attr"`
	Name      string        `xml:"name"`
	Type      string        `xml:"type,attr,omitempty"`
	Code      string        `xml:"code,attr,omitempty"`
	FileRef   string        `xml:"fileRef,attr,omitempty"`
	ThickMax  float64       `xml:"thickMax,attr,omitempty"`
	TEGap     float64       `xml:"teGap,attr,omitempty"`
	CST2D     *CST2DXML     `xml:"cst2D,omitempty"`
	PointList *PointListXML `xml:"pointList,omitempty"`
}

type CST2DXML struct {
	Psi                   string  `xml:"psi,omitempty"`
	UpperN1               float64 `xml:"upperN1"`
	UpperN2               float64 `xml:"upperN2"`
	UpperB                string  `xml:"upperB"`
	LowerN1               float64 `xml:"lowerN1"`
	LowerN2               float64 `xml:"lowerN2"`
	LowerB                string  `xml:"lowerB"`
	TrailingEdgeThickness float64 `xml:"trailingEdgeThickness,omitempty"`
}

type FuselageProfilesXML struct {
	Items []FuselageProfileXML `xml:"fuselageProfile"`
}

type FuselageProfileXML struct {
	UID       string        `xml:"uID,attr"`
	Name      string        `xml:"name"`
	Shape     string        `xml:"shape,attr,omitempty"`
	ExpTop    float64       `xml:"expTop,attr,omitempty"`
	ExpBot    float64       `xml:"expBot,attr,omitempty"`
	PointList *PointListXML `xml:"pointList,omitempty"`
}

// PointListXML stores CPACS v3.5 semicolon-separated coordinate vectors (<x>, <y>, <z>).
type PointListXML struct {
	X string `xml:"x"`
	Y string `xml:"y"`
	Z string `xml:"z"`
}

type AircraftList struct {
	Models []AircraftModelXML `xml:"model"`
}

type AircraftModelXML struct {
	UID            string        `xml:"uID,attr"`
	Name           string        `xml:"name"`
	Classification string        `xml:"classification,omitempty"`
	Reference      ReferenceXML  `xml:"reference"`
	Fuselages      *FuselagesXML `xml:"fuselages,omitempty"`
	Wings          *WingsXML     `xml:"wings,omitempty"`
	Engines        *EnginesXML   `xml:"engines,omitempty"`
	Controls       *ControlsXML  `xml:"controls,omitempty"`
}

type ReferenceXML struct {
	Area   float64   `xml:"area"`
	Length float64   `xml:"length"` // MAC
	Span   float64   `xml:"span"`
	Point  Point3XML `xml:"point"`
}

type Point3XML struct {
	X float64 `xml:"x"`
	Y float64 `xml:"y"`
	Z float64 `xml:"z"`
}

type TransformationXML struct {
	Scaling     *Point3XML `xml:"scaling,omitempty"`
	Rotation    *Point3XML `xml:"rotation,omitempty"`
	Translation *Point3XML `xml:"translation,omitempty"`
}

type PositioningXML struct {
	UID            string  `xml:"uID,attr"`
	Name           string  `xml:"name"`
	Length         float64 `xml:"length"`
	SweepAngle     float64 `xml:"sweepAngle"`
	DihedralAngle  float64 `xml:"dihedralAngle"`
	FromSectionUID string  `xml:"fromSectionUID,omitempty"`
	ToSectionUID   string  `xml:"toSectionUID"`
}

type SegmentXML struct {
	UID            string `xml:"uID,attr"`
	Name           string `xml:"name"`
	FromElementUID string `xml:"fromElementUID"`
	ToElementUID   string `xml:"toElementUID"`
}

type FuselagesXML struct {
	Items []FuselageXML `xml:"fuselage"`
}

type FuselageXML struct {
	UID              string            `xml:"uID,attr"`
	Name             string            `xml:"name"`
	Role             string            `xml:"role,attr,omitempty"`
	Symmetry         string            `xml:"symmetry,attr,omitempty"`
	NoseconeLaw      string            `xml:"noseconeLaw,attr,omitempty"`
	NoseconeLengthM  float64           `xml:"noseconeLengthM,attr,omitempty"`
	NoseconeBaseDiaM float64           `xml:"noseconeBaseDiaM,attr,omitempty"`
	OpenLoop         bool              `xml:"openLoop,attr,omitempty"`
	OpenArcStartDeg  float64           `xml:"openArcStartDeg,attr,omitempty"`
	OpenArcEndDeg    float64           `xml:"openArcEndDeg,attr,omitempty"`
	ShellThicknessM  float64           `xml:"shellThicknessM,attr,omitempty"`
	SkinThicknessMM  float64           `xml:"skinThicknessMM,attr,omitempty"`
	OpenAft          bool              `xml:"openAft,attr,omitempty"`
	OpenNose         bool              `xml:"openNose,attr,omitempty"`
	FrontCapType     string            `xml:"frontCapType,attr,omitempty"`
	RearCapType      string            `xml:"rearCapType,attr,omitempty"`
	FrontCapLenM     float64           `xml:"frontCapLenM,attr,omitempty"`
	RearCapLenM      float64           `xml:"rearCapLenM,attr,omitempty"`
	Transformation   TransformationXML `xml:"transformation"`
	Positionings     []PositioningXML  `xml:"positionings>positioning,omitempty"`
	Sections         []FuselageSecXML  `xml:"sections>section"`
	Segments         []SegmentXML      `xml:"segments>segment,omitempty"`
}

type FuselageSecXML struct {
	UID             string               `xml:"uID,attr"`
	Name            string               `xml:"name,omitempty"`
	Transformation  *TransformationXML   `xml:"transformation,omitempty"`
	Elements        []FuselageElementXML `xml:"elements>element,omitempty"`
	StationX        float64              `xml:"stationX,omitempty"`
	CenterZ         float64              `xml:"centerZ,omitempty"`
	OffsetY         float64              `xml:"offsetY,omitempty"`
	RotateDeg       float64              `xml:"rotateDeg,omitempty"`
	Width           float64              `xml:"width,omitempty"`
	Height          float64              `xml:"height,omitempty"`
	Shape           string               `xml:"shape,omitempty"`
	ExpTop          float64              `xml:"expTop,omitempty"`
	ExpBot          float64              `xml:"expBot,omitempty"`
	PanelMaterial   string               `xml:"panelMaterial,omitempty"`
	OpenLoop        bool                 `xml:"openLoop,attr,omitempty"`
	OpenArcStartDeg float64              `xml:"openArcStartDeg,attr,omitempty"`
	OpenArcEndDeg   float64              `xml:"openArcEndDeg,attr,omitempty"`
}

type FuselageElementXML struct {
	UID            string             `xml:"uID,attr"`
	Name           string             `xml:"name"`
	ProfileUID     string             `xml:"profileUID"`
	Transformation *TransformationXML `xml:"transformation,omitempty"`
}

type WingsXML struct {
	Items []WingXML `xml:"wing"`
}

type WingXML struct {
	UID             string            `xml:"uID,attr"`
	Name            string            `xml:"name"`
	Role            string            `xml:"role,attr,omitempty"`
	Symmetry        string            `xml:"symmetry,attr,omitempty"`
	RadialCount     int               `xml:"radialCount,attr,omitempty"`
	IncidenceDeg    float64           `xml:"incidenceDeg,attr,omitempty"`
	SkinThicknessMM float64           `xml:"skinThicknessMM,attr,omitempty"`
	FuelTank        bool              `xml:"fuelTank,attr,omitempty"`
	Transformation  TransformationXML `xml:"transformation"`
	Positionings    []PositioningXML  `xml:"positionings>positioning,omitempty"`
	Sections        []WingSecXML      `xml:"sections>section"`
	Segments        []SegmentXML      `xml:"segments>segment,omitempty"`
}

type WingSecXML struct {
	UID            string             `xml:"uID,attr"`
	Name           string             `xml:"name,omitempty"`
	Transformation *TransformationXML `xml:"transformation,omitempty"`
	Elements       []WingElementXML   `xml:"elements>element,omitempty"`
	SpanY          float64            `xml:"spanY,omitempty"`
	Chord          float64            `xml:"chord,omitempty"`
	TwistDeg       float64            `xml:"twistDeg,omitempty"`
	DihedralDeg    float64            `xml:"dihedralDeg,omitempty"`
	SweepDeg       float64            `xml:"sweepDeg,omitempty"`
	SweepFrac      float64            `xml:"sweepFrac,omitempty"`
	OffsetCAD      *Point3XML         `xml:"offsetCAD,omitempty"`
	AirfoilType    string             `xml:"airfoil>type,omitempty"`
	AirfoilCode    string             `xml:"airfoil>code,omitempty"`
}

type WingElementXML struct {
	UID            string             `xml:"uID,attr"`
	Name           string             `xml:"name"`
	AirfoilUID     string             `xml:"airfoilUID"`
	Transformation *TransformationXML `xml:"transformation,omitempty"`
}

type EnginesXML struct {
	Items []EngineNacelleXML `xml:"engine"`
}

type EngineNacelleXML struct {
	UID             string            `xml:"uID,attr"`
	Name            string            `xml:"name"`
	Symmetry        string            `xml:"symmetry,attr,omitempty"`
	Transformation  TransformationXML `xml:"transformation"`
	Length          float64           `xml:"nacelle>length"`
	InletDia        float64           `xml:"nacelle>inletDiameter,omitempty"`
	MaxDia          float64           `xml:"nacelle>maxDiameter"`
	ExitDia         float64           `xml:"nacelle>exitDiameter,omitempty"`
	InletType       string            `xml:"nacelle>inletType,omitempty"`
	NozzleType      string            `xml:"nacelle>nozzleType,omitempty"`
	ShellThicknessM float64           `xml:"nacelle>shellThicknessM,omitempty"`
	SkinThicknessMM float64           `xml:"nacelle>skinThicknessMM,omitempty"`
}

type ControlsXML struct {
	Items []ControlSurfaceXML `xml:"controlSurface"`
}

type ControlSurfaceXML struct {
	UID          string  `xml:"uID,attr"`
	ParentUID    string  `xml:"parentUID,attr"`
	Type         string  `xml:"type,attr"`
	EtaIn        float64 `xml:"etaIn"`
	EtaOut       float64 `xml:"etaOut"`
	HingeFracIn  float64 `xml:"hingeFracIn"`
	HingeFracOut float64 `xml:"hingeFracOut"`
	MinDeflDeg   float64 `xml:"minDeflDeg"`
	MaxDeflDeg   float64 `xml:"maxDeflDeg"`
	Symmetric    bool    `xml:"symmetric,attr,omitempty"`
	AntiSym      bool    `xml:"antiSym,attr,omitempty"`
}

func formatCPACSVector(vals []float64) string {
	if len(vals) == 0 {
		return ""
	}
	buf := make([]byte, 0, len(vals)*14)
	for i, v := range vals {
		if i > 0 {
			buf = append(buf, ';')
		}
		if math.Abs(v) < 1e-15 {
			v = 0
		}
		buf = strconv.AppendFloat(buf, v, 'g', 12, 64)
	}
	return string(buf)
}

func parseCPACSVector(raw string) ([]float64, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	parts := strings.Split(raw, ";")
	out := make([]float64, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		v, err := strconv.ParseFloat(p, 64)
		if err != nil || !allFinite(v) {
			return nil, fmt.Errorf("cpacs: non-finite vector entry %q", p)
		}
		out = append(out, v)
	}
	return out, nil
}

func contourYZToPointList(contour [][2]float64) *PointListXML {
	if len(contour) == 0 {
		return nil
	}
	xs := make([]float64, len(contour))
	ys := make([]float64, len(contour))
	zs := make([]float64, len(contour))
	for i, pt := range contour {
		xs[i] = 0
		ys[i] = pt[0]
		zs[i] = pt[1]
	}
	return &PointListXML{
		X: formatCPACSVector(xs),
		Y: formatCPACSVector(ys),
		Z: formatCPACSVector(zs),
	}
}

func pointListToContourYZ(pl *PointListXML) ([][2]float64, error) {
	if pl == nil {
		return nil, nil
	}
	ys, err := parseCPACSVector(pl.Y)
	if err != nil {
		return nil, err
	}
	zs, err := parseCPACSVector(pl.Z)
	if err != nil {
		return nil, err
	}
	if len(ys) == 0 || len(ys) != len(zs) {
		return nil, nil
	}
	out := make([][2]float64, len(ys))
	for i := range ys {
		out[i] = [2]float64{ys[i], zs[i]}
	}
	return out, nil
}
