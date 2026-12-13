// Package cpacs implements bidirectional DLR CPACS v3.5 XML interchange
// (Common Parametric Aircraft Configuration Schema) preserving persistent uIDs,
// reference geometry, wing sections/airfoils/sweep/dihedral, and fuselage
// cross-section loft stations within <1e-6 geometric invariance.
package cpacs

import (
	"encoding/xml"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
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

type FuselagesXML struct {
	Items []FuselageXML `xml:"fuselage"`
}

type FuselageXML struct {
	UID      string             `xml:"uID,attr"`
	Name     string             `xml:"name"`
	Role     string             `xml:"role,attr,omitempty"`
	Origin   Point3XML          `xml:"transformation>translation"`
	Sections []FuselageSecXML   `xml:"sections>section"`
}

type FuselageSecXML struct {
	UID      string  `xml:"uID,attr"`
	StationX float64 `xml:"stationX"`
	CenterZ  float64 `xml:"centerZ"`
	Width    float64 `xml:"width"`
	Height   float64 `xml:"height"`
	Shape    string  `xml:"shape,omitempty"`
}

type WingsXML struct {
	Items []WingXML `xml:"wing"`
}

type WingXML struct {
	UID       string          `xml:"uID,attr"`
	Name      string          `xml:"name"`
	Role      string          `xml:"role,attr,omitempty"`
	Symmetry  string          `xml:"symmetry,attr,omitempty"`
	Origin    Point3XML       `xml:"transformation>translation"`
	Sections  []WingSecXML    `xml:"sections>section"`
}

type WingSecXML struct {
	UID         string  `xml:"uID,attr"`
	SpanY       float64 `xml:"spanY"`
	Chord       float64 `xml:"chord"`
	TwistDeg    float64 `xml:"twistDeg"`
	DihedralDeg float64 `xml:"dihedralDeg"`
	SweepDeg    float64 `xml:"sweepDeg"`
	SweepFrac   float64 `xml:"sweepFrac"`
	AirfoilType string  `xml:"airfoil>type"`
	AirfoilCode string  `xml:"airfoil>code"`
}

// ExportXML serializes an Aperture AircraftModel into DLR CPACS v3.5 XML.
func ExportXML(m *model.AircraftModel) ([]byte, error) {
	if m == nil {
		return nil, errors.New("cpacs: nil aircraft model")
	}
	uid := strings.TrimSpace(m.Meta.ID)
	if uid == "" {
		uid = "aperture_aircraft"
	}
	am := AircraftModelXML{
		UID:            uid,
		Name:           m.Meta.Name,
		Classification: m.Meta.Classification,
		Reference: ReferenceXML{
			Area:   m.Ref.SRef,
			Length: m.Ref.CRef,
			Span:   m.Ref.BRef,
			Point:  Point3XML{X: m.Ref.MRCCAD.X, Y: m.Ref.MRCCAD.Y, Z: m.Ref.MRCCAD.Z},
		},
	}

	if len(m.Geometry.Fuselages) > 0 {
		fx := &FuselagesXML{Items: make([]FuselageXML, 0, len(m.Geometry.Fuselages))}
		for _, f := range m.Geometry.Fuselages {
			secs := make([]FuselageSecXML, 0, len(f.Sections))
			for idx, s := range f.Sections {
				secs = append(secs, FuselageSecXML{
					UID:      fmt.Sprintf("%s_sec_%02d", f.ID, idx),
					StationX: s.StationX,
					CenterZ:  s.CenterZ,
					Width:    s.Width,
					Height:   s.Height,
					Shape:    s.Shape,
				})
			}
			fx.Items = append(fx.Items, FuselageXML{
				UID:      f.ID,
				Name:     f.Name,
				Role:     f.Role,
				Origin:   Point3XML{X: f.OriginCAD.X, Y: f.OriginCAD.Y, Z: f.OriginCAD.Z},
				Sections: secs,
			})
		}
		am.Fuselages = fx
	}

	if len(m.Geometry.Wings) > 0 {
		wx := &WingsXML{Items: make([]WingXML, 0, len(m.Geometry.Wings))}
		for _, w := range m.Geometry.Wings {
			sym := "none"
			if w.Symmetric {
				sym = "x-z-plane"
			}
			secs := make([]WingSecXML, 0, len(w.Sections))
			for idx, s := range w.Sections {
				const rad2deg = 180.0 / math.Pi
				secs = append(secs, WingSecXML{
					UID:         fmt.Sprintf("%s_sec_%02d", w.ID, idx),
					SpanY:       s.SpanY,
					Chord:       s.Chord,
					TwistDeg:    s.TwistRad * rad2deg,
					DihedralDeg: s.Dihedral * rad2deg,
					SweepDeg:    s.SweepRad * rad2deg,
					SweepFrac:   s.SweepFrac,
					AirfoilType: s.Airfoil.Type,
					AirfoilCode: s.Airfoil.Code,
				})
			}
			wx.Items = append(wx.Items, WingXML{
				UID:      w.ID,
				Name:     w.Name,
				Role:     w.Role,
				Symmetry: sym,
				Origin:   Point3XML{X: w.OriginCAD.X, Y: w.OriginCAD.Y, Z: w.OriginCAD.Z},
				Sections: secs,
			})
		}
		am.Wings = wx
	}

	doc := Document{
		Version: "3.5",
		Header: Header{
			Name:        m.Meta.Name,
			Creator:     "Aperture Aerospace IDE",
			Version:     "3.5",
			Description: "DLR CPACS v3.5 parametric aircraft interchange",
		},
		Vehicles: Vehicles{
			Aircraft: AircraftList{Models: []AircraftModelXML{am}},
		},
	}

	raw, err := xml.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("cpacs: marshal xml: %w", err)
	}
	return append([]byte(xml.Header), append(raw, '\n')...), nil
}

// ImportXML parses a DLR CPACS v3.5 XML payload back into a finalized AircraftModel.
func ImportXML(raw []byte) (*model.AircraftModel, error) {
	if len(raw) == 0 {
		return nil, errors.New("cpacs: empty xml payload")
	}
	var doc Document
	if err := xml.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("cpacs: unmarshal xml: %w", err)
	}
	if len(doc.Vehicles.Aircraft.Models) == 0 {
		return nil, errors.New("cpacs: no aircraft model element found")
	}
	am := doc.Vehicles.Aircraft.Models[0]
	out := &model.AircraftModel{
		Schema: model.SchemaAircraft,
		Meta: model.AircraftMetadata{
			ID:             am.UID,
			Name:           am.Name,
			Classification: am.Classification,
		},
		Ref: model.ReferenceGeom{
			SRef:   am.Reference.Area,
			CRef:   am.Reference.Length,
			BRef:   am.Reference.Span,
			MRCCAD: math3d.Vec3{X: am.Reference.Point.X, Y: am.Reference.Point.Y, Z: am.Reference.Point.Z},
		},
	}

	if am.Fuselages != nil {
		for _, f := range am.Fuselages.Items {
			secs := make([]model.FuselageSection, 0, len(f.Sections))
			for _, s := range f.Sections {
				if !allFinite(s.StationX, s.CenterZ, s.Width, s.Height) {
					return nil, fmt.Errorf("cpacs: non-finite fuselage section in %q", f.UID)
				}
				secs = append(secs, model.FuselageSection{
					StationX: s.StationX,
					CenterZ:  s.CenterZ,
					Width:    s.Width,
					Height:   s.Height,
					Shape:    s.Shape,
				})
			}
			if !allFinite(f.Origin.X, f.Origin.Y, f.Origin.Z) {
				return nil, fmt.Errorf("cpacs: non-finite fuselage origin in %q", f.UID)
			}
			out.Geometry.Fuselages = append(out.Geometry.Fuselages, model.FuselageSpec{
				ID:        f.UID,
				Name:      f.Name,
				Role:      f.Role,
				OriginCAD: math3d.Vec3{X: f.Origin.X, Y: f.Origin.Y, Z: f.Origin.Z},
				Sections:  secs,
			})
		}
	}

	if am.Wings != nil {
		for _, w := range am.Wings.Items {
			if !allFinite(w.Origin.X, w.Origin.Y, w.Origin.Z) {
				return nil, fmt.Errorf("cpacs: non-finite wing origin in %q", w.UID)
			}
			secs := make([]model.WingSection, 0, len(w.Sections))
			for _, s := range w.Sections {
				if !allFinite(s.SpanY, s.Chord, s.TwistDeg, s.DihedralDeg, s.SweepDeg, s.SweepFrac) {
					return nil, fmt.Errorf("cpacs: non-finite wing section in %q", w.UID)
				}
				const deg2rad = math.Pi / 180.0
				secs = append(secs, model.WingSection{
					SpanY:     s.SpanY,
					Chord:     s.Chord,
					TwistRad:  s.TwistDeg * deg2rad,
					Dihedral:  s.DihedralDeg * deg2rad,
					SweepRad:  s.SweepDeg * deg2rad,
					SweepFrac: s.SweepFrac,
					Airfoil: model.AirfoilSpec{
						Type: s.AirfoilType,
						Code: s.AirfoilCode,
					},
				})
			}
			out.Geometry.Wings = append(out.Geometry.Wings, model.WingSpec{
				ID:        w.UID,
				Name:      w.Name,
				Role:      w.Role,
				Symmetric: strings.EqualFold(w.Symmetry, "x-z-plane"),
				OriginCAD: math3d.Vec3{X: w.Origin.X, Y: w.Origin.Y, Z: w.Origin.Z},
				Sections:  secs,
			})
		}
	}

	if err := out.Finalize(); err != nil {
		return nil, fmt.Errorf("cpacs: finalize imported aircraft: %w", err)
	}
	return out, nil
}

func allFinite(vals ...float64) bool {
	for _, v := range vals {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return false
		}
	}
	return true
}
