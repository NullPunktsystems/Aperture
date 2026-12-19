package io

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	stdIO "io"
	"math"
	"strconv"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/units"
)

// MaxVSP3Bytes caps incoming OpenVSP .vsp3 XML payload size to prevent memory exhaustion.
const MaxVSP3Bytes = 16 << 20 // 16 MiB

// VSP3Document is an OpenVSP v3 XML interchange document (<Vsp_Geometry>).
type VSP3Document struct {
	XMLName xml.Name    `xml:"Vsp_Geometry"`
	Version int         `xml:"Version"`
	Vehicle VSP3Vehicle `xml:"Vehicle"`
}

// VSP3Vehicle is the root vehicle container inside a .vsp3 file.
type VSP3Vehicle struct {
	ParmContainer VSP3VehicleParmContainer `xml:"ParmContainer"`
	Geoms         []VSP3Geom               `xml:"Geom"`
}

// VSP3VehicleParmContainer stores vehicle identity and aerodynamic reference parms.
type VSP3VehicleParmContainer struct {
	ID     string        `xml:"ID,omitempty"`
	Name   string        `xml:"Name"`
	Design VSP3ParmGroup `xml:"Design,omitempty"`
}

// VSP3Parm represents a standard OpenVSP named parameter element.
type VSP3Parm struct {
	Name  string `xml:"Name,attr"`
	Value string `xml:"Value,attr"`
}

// VSP3ParmGroup holds a list of OpenVSP <Parm Name="..." Value="..."/> entries.
type VSP3ParmGroup struct {
	Parms []VSP3Parm `xml:"Parm,omitempty"`
}

// VSP3GeomBase identifies the OpenVSP geometry type (Wing, Fuselage, Pod).
type VSP3GeomBase struct {
	TypeName string `xml:"TypeName"`
	TypeID   int    `xml:"TypeID"`
}

// VSP3GeomParmContainer holds component identity, XForm, and type-specific parms.
type VSP3GeomParmContainer struct {
	ID           string        `xml:"ID,omitempty"`
	Name         string        `xml:"Name"`
	XForm        VSP3ParmGroup `xml:"XForm,omitempty"`
	Design       VSP3ParmGroup `xml:"Design,omitempty"`
	WingGeom     VSP3ParmGroup `xml:"WingGeom,omitempty"`
	FuselageGeom VSP3ParmGroup `xml:"FuselageGeom,omitempty"`
	PodGeom      VSP3ParmGroup `xml:"PodGeom,omitempty"`
}

// VSP3Geom represents one OpenVSP component (Wing, Fuselage, or Pod).
type VSP3Geom struct {
	ParmContainer VSP3GeomParmContainer `xml:"ParmContainer"`
	GeomBase      VSP3GeomBase          `xml:"GeomBase"`
	WingGeom      *VSP3WingGeom         `xml:"WingGeom,omitempty"`
	FuselageGeom  *VSP3FuselageGeom     `xml:"FuselageGeom,omitempty"`
	PodGeom       *VSP3PodGeom          `xml:"PodGeom,omitempty"`
}

// VSP3WingGeom contains the wing cross-section surface (<XSecSurf>).
type VSP3WingGeom struct {
	XSecSurf VSP3XSecSurf `xml:"XSecSurf"`
}

// VSP3FuselageGeom contains the fuselage cross-section surface (<XSecSurf>).
type VSP3FuselageGeom struct {
	XSecSurf VSP3XSecSurf `xml:"XSecSurf"`
}

// VSP3PodGeom contains pod/nacelle design parameters.
type VSP3PodGeom struct {
	ParmContainer *VSP3PodParmContainer `xml:"ParmContainer,omitempty"`
	Design        VSP3ParmGroup         `xml:"Design,omitempty"`
}

// VSP3PodParmContainer wraps pod parameters under <PodGeom><ParmContainer>.
type VSP3PodParmContainer struct {
	Design VSP3ParmGroup `xml:"Design,omitempty"`
}

// VSP3XSecSurf holds an ordered sequence of <XSec> stations.
type VSP3XSecSurf struct {
	XSecs []VSP3XSec `xml:"XSec"`
}

// VSP3XSec represents one wing or fuselage cross-section station.
type VSP3XSec struct {
	ParmContainer VSP3XSecParmContainer `xml:"ParmContainer"`
	XSecCurve     VSP3XSecCurve         `xml:"XSecCurve"`
}

// VSP3XSecParmContainer holds <XSec> station parameters.
type VSP3XSecParmContainer struct {
	XSec VSP3ParmGroup `xml:"XSec,omitempty"`
}

// VSP3XSecCurve holds the cross-section curve definition (airfoil or fuselage profile).
type VSP3XSecCurve struct {
	ParmContainer VSP3XSecCurveParmContainer `xml:"ParmContainer"`
}

// VSP3XSecCurveParmContainer holds <XSecCurve> parameters.
type VSP3XSecCurveParmContainer struct {
	XSecCurve VSP3ParmGroup `xml:"XSecCurve,omitempty"`
}

func vsp3Finite(vals ...float64) bool {
	for _, v := range vals {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return false
		}
	}
	return true
}

func vsp3FloatParm(name string, v float64) VSP3Parm {
	if math.Abs(v) < 1e-15 {
		v = 0
	}
	return VSP3Parm{Name: name, Value: strconv.FormatFloat(v, 'g', 12, 64)}
}

func vsp3IntParm(name string, v int) VSP3Parm {
	return VSP3Parm{Name: name, Value: strconv.Itoa(v)}
}

func vsp3StrParm(name, v string) VSP3Parm {
	return VSP3Parm{Name: name, Value: v}
}

func vsp3FormatFloatSlice(vals []float64) string {
	if len(vals) == 0 {
		return ""
	}
	parts := make([]string, len(vals))
	for i, v := range vals {
		parts[i] = strconv.FormatFloat(v, 'g', 12, 64)
	}
	return strings.Join(parts, ",")
}

func vsp3NACA4Parms(code string) (camber, camberLoc, thick float64, ok bool) {
	c := strings.TrimSpace(code)
	c = strings.TrimPrefix(strings.ToUpper(c), "NACA")
	c = strings.TrimSpace(c)
	if len(c) != 4 {
		return 0, 0, 0, false
	}
	d0, err0 := strconv.Atoi(c[0:1])
	d1, err1 := strconv.Atoi(c[1:2])
	d23, err23 := strconv.Atoi(c[2:4])
	if err0 != nil || err1 != nil || err23 != nil {
		return 0, 0, 0, false
	}
	return float64(d0) / 100.0, float64(d1) / 10.0, float64(d23) / 100.0, true
}

func vsp3AirfoilCurveType(af model.AirfoilSpec) string {
	switch strings.ToLower(strings.TrimSpace(af.Type)) {
	case "naca4", "":
		return "FOUR_SERIES"
	case "naca5":
		return "FIVE_DIGIT"
	case "naca6":
		return "SIX_SERIES"
	case "cst":
		return "CST_AIRFOIL"
	case "biconvex":
		return "BICONVEX"
	case "diamond", "wedge":
		return "WEDGE"
	case "selig", "sc2":
		return "FILE_AIRFOIL"
	default:
		return "FOUR_SERIES"
	}
}

// ExportOpenVSP3 serializes an AircraftModel into a schema-compliant OpenVSP v3
// (.vsp3) XML document with <Vsp_Geometry>/<Vehicle>/<Geom>/<ParmContainer>
// and <WingGeom>/<FuselageGeom>/<PodGeom>/<XSecSurf>/<XSec>/<XSecCurve> nodes.
func ExportOpenVSP3(ac *model.AircraftModel) ([]byte, error) {
	if ac == nil {
		return nil, errors.New("geom/io: nil AircraftModel for OpenVSP .vsp3 export")
	}
	if !vsp3Finite(ac.Ref.SRef, ac.Ref.BRef, ac.Ref.CRef, ac.Ref.MRCCAD.X, ac.Ref.MRCCAD.Y, ac.Ref.MRCCAD.Z) {
		return nil, errors.New("geom/io: non-finite reference geometry in OpenVSP .vsp3 export")
	}

	name := strings.TrimSpace(ac.Meta.Name)
	if name == "" {
		name = "ApertureAircraft"
	}

	geoms := make([]VSP3Geom, 0, len(ac.Geometry.Fuselages)+len(ac.Geometry.Wings)+len(ac.Geometry.Nacelles))

	for i, f := range ac.Geometry.Fuselages {
		if !vsp3Finite(f.OriginCAD.X, f.OriginCAD.Y, f.OriginCAD.Z, f.RotationDeg.X, f.RotationDeg.Y, f.RotationDeg.Z) {
			return nil, fmt.Errorf("geom/io: non-finite fuselage %q transform", f.ID)
		}
		id := strings.TrimSpace(f.ID)
		if id == "" {
			id = fmt.Sprintf("fuselage_%d", i+1)
		}
		gName := strings.TrimSpace(f.Name)
		if gName == "" {
			gName = id
		}
		minX, maxX := 0.0, 0.0
		if len(f.Sections) > 0 {
			minX, maxX = f.Sections[0].StationX, f.Sections[0].StationX
			for _, s := range f.Sections[1:] {
				if s.StationX < minX {
					minX = s.StationX
				}
				if s.StationX > maxX {
					maxX = s.StationX
				}
			}
		}
		fuseLen := maxX - minX
		if fuseLen < 1e-9 {
			fuseLen = 1.0
		}

		xsecs := make([]VSP3XSec, 0, len(f.Sections))
		for _, s := range f.Sections {
			if !vsp3Finite(s.StationX, s.CenterZ, s.OffsetY, s.Width, s.Height, s.ExpTop, s.ExpBot, s.RotateDeg) {
				return nil, fmt.Errorf("geom/io: non-finite fuselage section in %q", id)
			}
			xPct := (s.StationX - minX) / fuseLen
			zPct := s.CenterZ / fuseLen
			curveParms := []VSP3Parm{
				vsp3StrParm("Shape", s.Shape),
				vsp3FloatParm("Width", s.Width),
				vsp3FloatParm("Height", s.Height),
			}
			if s.ExpTop > 0 {
				curveParms = append(curveParms, vsp3FloatParm("ExpTop", s.ExpTop))
			}
			if s.ExpBot > 0 {
				curveParms = append(curveParms, vsp3FloatParm("ExpBot", s.ExpBot))
			}
			if s.RotateDeg != 0 {
				curveParms = append(curveParms, vsp3FloatParm("RotateDeg", s.RotateDeg))
			}
			xsecs = append(xsecs, VSP3XSec{
				ParmContainer: VSP3XSecParmContainer{
					XSec: VSP3ParmGroup{Parms: []VSP3Parm{
						vsp3FloatParm("XLocPercent", xPct),
						vsp3FloatParm("ZLocPercent", zPct),
						vsp3FloatParm("StationX", s.StationX),
						vsp3FloatParm("CenterZ", s.CenterZ),
						vsp3FloatParm("OffsetY", s.OffsetY),
					}},
				},
				XSecCurve: VSP3XSecCurve{
					ParmContainer: VSP3XSecCurveParmContainer{
						XSecCurve: VSP3ParmGroup{Parms: curveParms},
					},
				},
			})
		}

		symFlag := 0
		if f.Symmetric {
			symFlag = 2
		}
		fuseParms := []VSP3Parm{
			vsp3FloatParm("Length", maxX-minX),
		}
		if f.Role != "" {
			fuseParms = append(fuseParms, vsp3StrParm("Role", f.Role))
		}
		if f.FrontCapType != "" {
			fuseParms = append(fuseParms, vsp3StrParm("FrontCapType", f.FrontCapType))
		}
		if f.RearCapType != "" {
			fuseParms = append(fuseParms, vsp3StrParm("RearCapType", f.RearCapType))
		}
		if f.OpenNose {
			fuseParms = append(fuseParms, vsp3IntParm("OpenNose", 1))
		}
		if f.OpenAft {
			fuseParms = append(fuseParms, vsp3IntParm("OpenAft", 1))
		}
		if f.ShellThicknessM > 0 {
			fuseParms = append(fuseParms, vsp3FloatParm("ShellThicknessM", f.ShellThicknessM))
		}

		geoms = append(geoms, VSP3Geom{
			ParmContainer: VSP3GeomParmContainer{
				ID:   id,
				Name: gName,
				XForm: VSP3ParmGroup{Parms: []VSP3Parm{
					vsp3FloatParm("X_Location", f.OriginCAD.X),
					vsp3FloatParm("Y_Location", f.OriginCAD.Y),
					vsp3FloatParm("Z_Location", f.OriginCAD.Z),
					vsp3FloatParm("X_Rotation", f.RotationDeg.X),
					vsp3FloatParm("Y_Rotation", f.RotationDeg.Y),
					vsp3FloatParm("Z_Rotation", f.RotationDeg.Z),
					vsp3IntParm("Sym_Planar_Flag", symFlag),
				}},
				FuselageGeom: VSP3ParmGroup{Parms: fuseParms},
			},
			GeomBase:     VSP3GeomBase{TypeName: "Fuselage", TypeID: 2},
			FuselageGeom: &VSP3FuselageGeom{XSecSurf: VSP3XSecSurf{XSecs: xsecs}},
		})
	}

	for i, w := range ac.Geometry.Wings {
		if !vsp3Finite(w.OriginCAD.X, w.OriginCAD.Y, w.OriginCAD.Z, w.RotationDeg.X, w.RotationDeg.Y, w.RotationDeg.Z, w.Incidence) {
			return nil, fmt.Errorf("geom/io: non-finite wing %q transform", w.ID)
		}
		id := strings.TrimSpace(w.ID)
		if id == "" {
			id = fmt.Sprintf("wing_%d", i+1)
		}
		gName := strings.TrimSpace(w.Name)
		if gName == "" {
			gName = id
		}

		xsecs := make([]VSP3XSec, 0, len(w.Sections))
		for si, s := range w.Sections {
			if !vsp3Finite(s.SpanY, s.Chord, s.SweepRad, s.SweepFrac, s.Dihedral, s.TwistRad, s.Airfoil.ThickMax, s.Airfoil.TEGap) {
				return nil, fmt.Errorf("geom/io: non-finite wing section in %q", id)
			}
			segSpan := 0.0
			rootChord := s.Chord
			if si > 0 {
				segSpan = s.SpanY - w.Sections[si-1].SpanY
				rootChord = w.Sections[si-1].Chord
			}
			secParms := []VSP3Parm{
				vsp3FloatParm("Span", segSpan),
				vsp3FloatParm("SpanY", s.SpanY),
				vsp3FloatParm("Root_Chord", rootChord),
				vsp3FloatParm("Tip_Chord", s.Chord),
				vsp3FloatParm("Chord", s.Chord),
				vsp3FloatParm("Sweep", units.RadToDeg(s.SweepRad)),
				vsp3FloatParm("Sweep_Location", s.SweepFrac),
				vsp3FloatParm("Dihedral", units.RadToDeg(s.Dihedral)),
				vsp3FloatParm("Twist", units.RadToDeg(s.TwistRad)),
			}

			curveParms := []VSP3Parm{
				vsp3StrParm("Type", vsp3AirfoilCurveType(s.Airfoil)),
				vsp3StrParm("Airfoil_Type", s.Airfoil.Type),
				vsp3StrParm("Airfoil_Code", s.Airfoil.Code),
			}
			if cam, cloc, tc, ok := vsp3NACA4Parms(s.Airfoil.Code); ok {
				curveParms = append(curveParms,
					vsp3FloatParm("Camber", cam),
					vsp3FloatParm("CamberLoc", cloc),
					vsp3FloatParm("ThickChord", tc),
				)
			} else if s.Airfoil.ThickMax > 0 {
				curveParms = append(curveParms, vsp3FloatParm("ThickChord", s.Airfoil.ThickMax))
			}
			if len(s.Airfoil.UpperCST) > 0 {
				curveParms = append(curveParms, vsp3StrParm("UpperCST", vsp3FormatFloatSlice(s.Airfoil.UpperCST)))
			}
			if len(s.Airfoil.LowerCST) > 0 {
				curveParms = append(curveParms, vsp3StrParm("LowerCST", vsp3FormatFloatSlice(s.Airfoil.LowerCST)))
			}
			if s.Airfoil.FileRef != "" {
				curveParms = append(curveParms, vsp3StrParm("FileRef", s.Airfoil.FileRef))
			}
			if s.Airfoil.TEGap != 0 {
				curveParms = append(curveParms, vsp3FloatParm("TEGap", s.Airfoil.TEGap))
			}

			xsecs = append(xsecs, VSP3XSec{
				ParmContainer: VSP3XSecParmContainer{
					XSec: VSP3ParmGroup{Parms: secParms},
				},
				XSecCurve: VSP3XSecCurve{
					ParmContainer: VSP3XSecCurveParmContainer{
						XSecCurve: VSP3ParmGroup{Parms: curveParms},
					},
				},
			})
		}

		symFlag := 0
		if w.Symmetric {
			symFlag = 2
		}
		wingParms := []VSP3Parm{
			vsp3StrParm("Role", w.Role),
			vsp3FloatParm("Incidence", units.RadToDeg(w.Incidence)),
		}
		if w.RadialCount > 0 {
			wingParms = append(wingParms, vsp3IntParm("RadialCount", w.RadialCount))
		}
		geoms = append(geoms, VSP3Geom{
			ParmContainer: VSP3GeomParmContainer{
				ID:   id,
				Name: gName,
				XForm: VSP3ParmGroup{Parms: []VSP3Parm{
					vsp3FloatParm("X_Location", w.OriginCAD.X),
					vsp3FloatParm("Y_Location", w.OriginCAD.Y),
					vsp3FloatParm("Z_Location", w.OriginCAD.Z),
					vsp3FloatParm("X_Rotation", w.RotationDeg.X),
					vsp3FloatParm("Y_Rotation", w.RotationDeg.Y),
					vsp3FloatParm("Z_Rotation", w.RotationDeg.Z),
					vsp3IntParm("Sym_Planar_Flag", symFlag),
					vsp3IntParm("Sym_Rotor_N", max(1, w.RadialCount)),
				}},
				WingGeom: VSP3ParmGroup{Parms: wingParms},
			},
			GeomBase: VSP3GeomBase{TypeName: "Wing", TypeID: 6},
			WingGeom: &VSP3WingGeom{XSecSurf: VSP3XSecSurf{XSecs: xsecs}},
		})
	}

	for i, n := range ac.Geometry.Nacelles {
		if !vsp3Finite(n.OriginCAD.X, n.OriginCAD.Y, n.OriginCAD.Z, n.RotationDeg.X, n.RotationDeg.Y, n.RotationDeg.Z, n.Length, n.MaxDia, n.InletDia, n.ExitDia) {
			return nil, fmt.Errorf("geom/io: non-finite nacelle %q", n.ID)
		}
		id := strings.TrimSpace(n.ID)
		if id == "" {
			id = fmt.Sprintf("nacelle_%d", i+1)
		}
		gName := strings.TrimSpace(n.Name)
		if gName == "" {
			gName = id
		}
		symFlag := 0
		if n.Symmetric {
			symFlag = 2
		}
		fineRatio := 0.0
		if n.MaxDia > 1e-9 {
			fineRatio = n.Length / n.MaxDia
		}
		podParms := []VSP3Parm{
			vsp3FloatParm("Length", n.Length),
			vsp3FloatParm("Diameter", n.MaxDia),
			vsp3FloatParm("FineRatio", fineRatio),
			vsp3FloatParm("InletDia", n.InletDia),
			vsp3FloatParm("ExitDia", n.ExitDia),
		}
		if n.InletType != "" {
			podParms = append(podParms, vsp3StrParm("InletType", n.InletType))
		}
		if n.NozzleType != "" {
			podParms = append(podParms, vsp3StrParm("NozzleType", n.NozzleType))
		}
		if n.ShellThicknessM > 0 {
			podParms = append(podParms, vsp3FloatParm("ShellThicknessM", n.ShellThicknessM))
		}
		geoms = append(geoms, VSP3Geom{
			ParmContainer: VSP3GeomParmContainer{
				ID:   id,
				Name: gName,
				XForm: VSP3ParmGroup{Parms: []VSP3Parm{
					vsp3FloatParm("X_Location", n.OriginCAD.X),
					vsp3FloatParm("Y_Location", n.OriginCAD.Y),
					vsp3FloatParm("Z_Location", n.OriginCAD.Z),
					vsp3FloatParm("X_Rotation", n.RotationDeg.X),
					vsp3FloatParm("Y_Rotation", n.RotationDeg.Y),
					vsp3FloatParm("Z_Rotation", n.RotationDeg.Z),
					vsp3IntParm("Sym_Planar_Flag", symFlag),
				}},
				PodGeom: VSP3ParmGroup{Parms: podParms},
			},
			GeomBase: VSP3GeomBase{TypeName: "Pod", TypeID: 1},
			PodGeom: &VSP3PodGeom{
				Design: VSP3ParmGroup{Parms: podParms},
			},
		})
	}

	doc := VSP3Document{
		Version: 5,
		Vehicle: VSP3Vehicle{
			ParmContainer: VSP3VehicleParmContainer{
				ID:   strings.TrimSpace(ac.Meta.ID),
				Name: name,
				Design: VSP3ParmGroup{Parms: []VSP3Parm{
					vsp3FloatParm("SRef", ac.Ref.SRef),
					vsp3FloatParm("BRef", ac.Ref.BRef),
					vsp3FloatParm("CRef", ac.Ref.CRef),
					vsp3FloatParm("MRC_X", ac.Ref.MRCCAD.X),
					vsp3FloatParm("MRC_Y", ac.Ref.MRCCAD.Y),
					vsp3FloatParm("MRC_Z", ac.Ref.MRCCAD.Z),
				}},
			},
			Geoms: geoms,
		},
	}

	raw, err := xml.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("geom/io: marshal vsp3 xml: %w", err)
	}
	var out bytes.Buffer
	out.WriteString(xml.Header)
	out.Write(raw)
	out.WriteByte('\n')
	return out.Bytes(), nil
}

// WriteOpenVSP3Full writes the full XML-escaped OpenVSP .vsp3 document to w.
func WriteOpenVSP3Full(w stdIO.Writer, ac *model.AircraftModel) error {
	raw, err := ExportOpenVSP3(ac)
	if err != nil {
		return err
	}
	_, err = w.Write(raw)
	return err
}
