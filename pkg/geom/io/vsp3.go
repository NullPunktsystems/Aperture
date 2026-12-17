package io

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	stdIO "io"
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/units"
)

// VSP3Document is a schema-valid, XML-escaped OpenVSP .vsp3 interchange document.
type VSP3Document struct {
	XMLName xml.Name    `xml:"Vsp_Geometry"`
	Version int         `xml:"Version"`
	Vehicle VSP3Vehicle `xml:"Vehicle"`
}

// VSP3Vehicle is the root vehicle container inside a .vsp3 file.
type VSP3Vehicle struct {
	ID        string        `xml:"ID,attr,omitempty"`
	Name      string        `xml:"Name"`
	Reference VSP3Reference `xml:"Reference"`
	Geoms     []VSP3Geom    `xml:"Geom"`
}

// VSP3Reference stores aircraft aerodynamic reference metrics in SI meters.
type VSP3Reference struct {
	SRefM2 float64 `xml:"SRef_m2,attr"`
	BRefM  float64 `xml:"BRef_m,attr"`
	CRefM  float64 `xml:"CRef_m,attr"`
	MRCX   float64 `xml:"MRC_X,attr"`
	MRCY   float64 `xml:"MRC_Y,attr"`
	MRCZ   float64 `xml:"MRC_Z,attr"`
}

// VSP3Transform stores component origin (meters) and Euler rotation (degrees).
type VSP3Transform struct {
	XLoc float64 `xml:"X_Location,attr"`
	YLoc float64 `xml:"Y_Location,attr"`
	ZLoc float64 `xml:"Z_Location,attr"`
	XRot float64 `xml:"X_Rotation_deg,attr,omitempty"`
	YRot float64 `xml:"Y_Rotation_deg,attr,omitempty"`
	ZRot float64 `xml:"Z_Rotation_deg,attr,omitempty"`
}

// VSP3Geom represents one OpenVSP component (FUSELAGE, WING, or POD).
type VSP3Geom struct {
	Type         string         `xml:"type,attr"`
	ID           string         `xml:"id,attr"`
	Name         string         `xml:"name,attr"`
	Role         string         `xml:"role,attr,omitempty"`
	Symmetric    bool           `xml:"symmetric,attr"`
	RadialCount  int            `xml:"radial_count,attr,omitempty"`
	IncidenceDeg float64        `xml:"incidence_deg,attr,omitempty"`
	LengthM      float64        `xml:"length_m,attr,omitempty"`
	DiameterM    float64        `xml:"diameter_m,attr,omitempty"`
	Transform    VSP3Transform  `xml:"Transform"`
	WingXSecs    []VSP3WingXSec `xml:"WingXSec,omitempty"`
	FuseXSecs    []VSP3FuseXSec `xml:"FuseXSec,omitempty"`
}

// VSP3WingXSec is one spanwise wing cross-section in a .vsp3 WING component.
type VSP3WingXSec struct {
	SpanY       float64 `xml:"span_y,attr"`
	Chord       float64 `xml:"chord,attr"`
	SweepDeg    float64 `xml:"sweep_deg,attr"`
	SweepFrac   float64 `xml:"sweep_frac,attr"`
	DihedralDeg float64 `xml:"dihedral_deg,attr"`
	TwistDeg    float64 `xml:"twist_deg,attr"`
	AirfoilType string  `xml:"airfoil_type,attr,omitempty"`
	AirfoilCode string  `xml:"airfoil_code,attr,omitempty"`
}

// VSP3FuseXSec is one axial fuselage cross-section in a .vsp3 FUSELAGE component.
type VSP3FuseXSec struct {
	StationX float64 `xml:"station_x,attr"`
	CenterZ  float64 `xml:"center_z,attr"`
	OffsetY  float64 `xml:"offset_y,attr,omitempty"`
	Width    float64 `xml:"width,attr"`
	Height   float64 `xml:"height,attr"`
	Shape    string  `xml:"shape,attr,omitempty"`
}

func vsp3Finite(vals ...float64) bool {
	for _, v := range vals {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return false
		}
	}
	return true
}

// ExportOpenVSP3 serializes an AircraftModel into a properly escaped OpenVSP .vsp3
// XML document including fuselages, multi-section wings, nacelles, and reference metrics.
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
		xsecs := make([]VSP3FuseXSec, 0, len(f.Sections))
		for _, s := range f.Sections {
			if !vsp3Finite(s.StationX, s.CenterZ, s.OffsetY, s.Width, s.Height) {
				return nil, fmt.Errorf("geom/io: non-finite fuselage section in %q", id)
			}
			xsecs = append(xsecs, VSP3FuseXSec{
				StationX: s.StationX,
				CenterZ:  s.CenterZ,
				OffsetY:  s.OffsetY,
				Width:    s.Width,
				Height:   s.Height,
				Shape:    s.Shape,
			})
		}
		geoms = append(geoms, VSP3Geom{
			Type:      "FUSELAGE",
			ID:        id,
			Name:      gName,
			Role:      f.Role,
			Symmetric: f.Symmetric,
			Transform: VSP3Transform{
				XLoc: f.OriginCAD.X,
				YLoc: f.OriginCAD.Y,
				ZLoc: f.OriginCAD.Z,
				XRot: f.RotationDeg.X,
				YRot: f.RotationDeg.Y,
				ZRot: f.RotationDeg.Z,
			},
			FuseXSecs: xsecs,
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
		xsecs := make([]VSP3WingXSec, 0, len(w.Sections))
		for _, s := range w.Sections {
			if !vsp3Finite(s.SpanY, s.Chord, s.SweepRad, s.SweepFrac, s.Dihedral, s.TwistRad) {
				return nil, fmt.Errorf("geom/io: non-finite wing section in %q", id)
			}
			xsecs = append(xsecs, VSP3WingXSec{
				SpanY:       s.SpanY,
				Chord:       s.Chord,
				SweepDeg:    units.RadToDeg(s.SweepRad),
				SweepFrac:   s.SweepFrac,
				DihedralDeg: units.RadToDeg(s.Dihedral),
				TwistDeg:    units.RadToDeg(s.TwistRad),
				AirfoilType: s.Airfoil.Type,
				AirfoilCode: s.Airfoil.Code,
			})
		}
		geoms = append(geoms, VSP3Geom{
			Type:         "WING",
			ID:           id,
			Name:         gName,
			Role:         w.Role,
			Symmetric:    w.Symmetric,
			RadialCount:  w.RadialCount,
			IncidenceDeg: units.RadToDeg(w.Incidence),
			Transform: VSP3Transform{
				XLoc: w.OriginCAD.X,
				YLoc: w.OriginCAD.Y,
				ZLoc: w.OriginCAD.Z,
				XRot: w.RotationDeg.X,
				YRot: w.RotationDeg.Y,
				ZRot: w.RotationDeg.Z,
			},
			WingXSecs: xsecs,
		})
	}

	for i, n := range ac.Geometry.Nacelles {
		if !vsp3Finite(n.OriginCAD.X, n.OriginCAD.Y, n.OriginCAD.Z, n.Length, n.MaxDia) {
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
		geoms = append(geoms, VSP3Geom{
			Type:      "POD",
			ID:        id,
			Name:      gName,
			Role:      "nacelle",
			Symmetric: n.Symmetric,
			LengthM:   n.Length,
			DiameterM: n.MaxDia,
			Transform: VSP3Transform{
				XLoc: n.OriginCAD.X,
				YLoc: n.OriginCAD.Y,
				ZLoc: n.OriginCAD.Z,
			},
		})
	}

	doc := VSP3Document{
		Version: 5,
		Vehicle: VSP3Vehicle{
			ID:   strings.TrimSpace(ac.Meta.ID),
			Name: name,
			Reference: VSP3Reference{
				SRefM2: ac.Ref.SRef,
				BRefM:  ac.Ref.BRef,
				CRefM:  ac.Ref.CRef,
				MRCX:   ac.Ref.MRCCAD.X,
				MRCY:   ac.Ref.MRCCAD.Y,
				MRCZ:   ac.Ref.MRCCAD.Z,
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
