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
	"os"
	"path/filepath"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/safeio"
)

// MaxCPACSBytes caps incoming CPACS XML payload size to prevent memory exhaustion.
const MaxCPACSBytes = 16 << 20 // 16 MiB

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

type FuselagesXML struct {
	Items []FuselageXML `xml:"fuselage"`
}

type FuselageXML struct {
	UID      string           `xml:"uID,attr"`
	Name     string           `xml:"name"`
	Role     string           `xml:"role,attr,omitempty"`
	Symmetry string           `xml:"symmetry,attr,omitempty"`
	Origin   Point3XML        `xml:"transformation>translation"`
	Rotation *Point3XML       `xml:"transformation>rotation,omitempty"`
	Sections []FuselageSecXML `xml:"sections>section"`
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
	UID          string       `xml:"uID,attr"`
	Name         string       `xml:"name"`
	Role         string       `xml:"role,attr,omitempty"`
	Symmetry     string       `xml:"symmetry,attr,omitempty"`
	RadialCount  int          `xml:"radialCount,attr,omitempty"`
	IncidenceDeg float64      `xml:"incidenceDeg,attr,omitempty"`
	Origin       Point3XML    `xml:"transformation>translation"`
	Rotation     *Point3XML   `xml:"transformation>rotation,omitempty"`
	Sections     []WingSecXML `xml:"sections>section"`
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
	if err := evalgate.CheckFeature(evalgate.FeatureCADExport); err != nil {
		return nil, err
	}
	if !allFinite(m.Ref.SRef, m.Ref.CRef, m.Ref.BRef, m.Ref.MRCCAD.X, m.Ref.MRCCAD.Y, m.Ref.MRCCAD.Z) {
		return nil, errors.New("cpacs: non-finite reference geometry")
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
			sym := ""
			if f.Symmetric {
				sym = "x-z-plane"
			}
			var rot *Point3XML
			if f.RotationDeg.X != 0 || f.RotationDeg.Y != 0 || f.RotationDeg.Z != 0 {
				rot = &Point3XML{X: f.RotationDeg.X, Y: f.RotationDeg.Y, Z: f.RotationDeg.Z}
			}
			fx.Items = append(fx.Items, FuselageXML{
				UID:      f.ID,
				Name:     f.Name,
				Role:     f.Role,
				Symmetry: sym,
				Origin:   Point3XML{X: f.OriginCAD.X, Y: f.OriginCAD.Y, Z: f.OriginCAD.Z},
				Rotation: rot,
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
			var rot *Point3XML
			if w.RotationDeg.X != 0 || w.RotationDeg.Y != 0 || w.RotationDeg.Z != 0 {
				rot = &Point3XML{X: w.RotationDeg.X, Y: w.RotationDeg.Y, Z: w.RotationDeg.Z}
			}
			wx.Items = append(wx.Items, WingXML{
				UID:          w.ID,
				Name:         w.Name,
				Role:         w.Role,
				Symmetry:     sym,
				RadialCount:  w.RadialCount,
				IncidenceDeg: w.Incidence * (180.0 / math.Pi),
				Origin:       Point3XML{X: w.OriginCAD.X, Y: w.OriginCAD.Y, Z: w.OriginCAD.Z},
				Rotation:     rot,
				Sections:     secs,
			})
		}
		am.Wings = wx
	}

	if len(m.Geometry.Controls) > 0 {
		const rad2deg = 180.0 / math.Pi
		cx := &ControlsXML{Items: make([]ControlSurfaceXML, 0, len(m.Geometry.Controls))}
		for _, cs := range m.Geometry.Controls {
			cx.Items = append(cx.Items, ControlSurfaceXML{
				UID:          cs.ID,
				ParentUID:    cs.ParentID,
				Type:         cs.Type,
				EtaIn:        cs.EtaIn,
				EtaOut:       cs.EtaOut,
				HingeFracIn:  cs.HingeFracIn,
				HingeFracOut: cs.HingeFracOut,
				MinDeflDeg:   cs.MinDeflRad * rad2deg,
				MaxDeflDeg:   cs.MaxDeflRad * rad2deg,
				Symmetric:    cs.Symmetric,
				AntiSym:      cs.AntiSym,
			})
		}
		am.Controls = cx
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
	if len(raw) > MaxCPACSBytes {
		return nil, fmt.Errorf("cpacs: payload size %d exceeds %d byte limit", len(raw), MaxCPACSBytes)
	}
	var doc Document
	if err := xml.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("cpacs: unmarshal xml: %w", err)
	}
	if len(doc.Vehicles.Aircraft.Models) == 0 {
		return nil, errors.New("cpacs: no aircraft model element found")
	}
	am := doc.Vehicles.Aircraft.Models[0]
	if !allFinite(am.Reference.Area, am.Reference.Length, am.Reference.Span, am.Reference.Point.X, am.Reference.Point.Y, am.Reference.Point.Z) {
		return nil, errors.New("cpacs: non-finite reference geometry")
	}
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
			var rot math3d.Vec3
			if f.Rotation != nil {
				if !allFinite(f.Rotation.X, f.Rotation.Y, f.Rotation.Z) {
					return nil, fmt.Errorf("cpacs: non-finite fuselage rotation in %q", f.UID)
				}
				rot = math3d.Vec3{X: f.Rotation.X, Y: f.Rotation.Y, Z: f.Rotation.Z}
			}
			out.Geometry.Fuselages = append(out.Geometry.Fuselages, model.FuselageSpec{
				ID:          f.UID,
				Name:        f.Name,
				Role:        f.Role,
				Symmetric:   strings.EqualFold(f.Symmetry, "x-z-plane"),
				OriginCAD:   math3d.Vec3{X: f.Origin.X, Y: f.Origin.Y, Z: f.Origin.Z},
				RotationDeg: rot,
				Sections:    secs,
			})
		}
	}

	if am.Wings != nil {
		for _, w := range am.Wings.Items {
			if !allFinite(w.Origin.X, w.Origin.Y, w.Origin.Z, w.IncidenceDeg) {
				return nil, fmt.Errorf("cpacs: non-finite wing origin/incidence in %q", w.UID)
			}
			var rot math3d.Vec3
			if w.Rotation != nil {
				if !allFinite(w.Rotation.X, w.Rotation.Y, w.Rotation.Z) {
					return nil, fmt.Errorf("cpacs: non-finite wing rotation in %q", w.UID)
				}
				rot = math3d.Vec3{X: w.Rotation.X, Y: w.Rotation.Y, Z: w.Rotation.Z}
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
				ID:          w.UID,
				Name:        w.Name,
				Role:        w.Role,
				Symmetric:   strings.EqualFold(w.Symmetry, "x-z-plane"),
				RadialCount: w.RadialCount,
				Incidence:   w.IncidenceDeg * (math.Pi / 180.0),
				OriginCAD:   math3d.Vec3{X: w.Origin.X, Y: w.Origin.Y, Z: w.Origin.Z},
				RotationDeg: rot,
				Sections:    secs,
			})
		}
	}

	if am.Controls != nil {
		const deg2rad = math.Pi / 180.0
		for _, cs := range am.Controls.Items {
			if !allFinite(cs.EtaIn, cs.EtaOut, cs.HingeFracIn, cs.HingeFracOut, cs.MinDeflDeg, cs.MaxDeflDeg) {
				return nil, fmt.Errorf("cpacs: non-finite control surface %q", cs.UID)
			}
			out.Geometry.Controls = append(out.Geometry.Controls, model.ControlSurfaceSpec{
				ID:           cs.UID,
				ParentID:     cs.ParentUID,
				Type:         cs.Type,
				EtaIn:        cs.EtaIn,
				EtaOut:       cs.EtaOut,
				HingeFracIn:  cs.HingeFracIn,
				HingeFracOut: cs.HingeFracOut,
				MinDeflRad:   cs.MinDeflDeg * deg2rad,
				MaxDeflRad:   cs.MaxDeflDeg * deg2rad,
				Symmetric:    cs.Symmetric,
				AntiSym:      cs.AntiSym,
			})
		}
	}

	if err := out.Finalize(); err != nil {
		return nil, fmt.Errorf("cpacs: finalize imported aircraft: %w", err)
	}
	return out, nil
}

// ImportFile safely reads and parses a local .xml/.cpacs file with path traversal,
// symlink, and 16 MiB size caps.
func ImportFile(path string) (*model.AircraftModel, error) {
	if err := safeio.ValidateSafePath(path); err != nil {
		return nil, fmt.Errorf("cpacs: invalid path: %w", err)
	}
	clean := filepath.Clean(strings.TrimSpace(path))
	ext := strings.ToLower(filepath.Ext(clean))
	if ext != ".xml" && ext != ".cpacs" {
		return nil, fmt.Errorf("cpacs: unsupported extension %q (expected .xml or .cpacs)", ext)
	}
	if err := safeio.RejectSymlinkAncestors(clean); err != nil {
		return nil, fmt.Errorf("cpacs: symlink ancestor rejected: %w", err)
	}
	raw, err := safeio.ReadFileBounded(clean, MaxCPACSBytes)
	if err != nil {
		return nil, fmt.Errorf("cpacs: read file %q: %w", clean, err)
	}
	return ImportXML(raw)
}

// ExportFile writes an AircraftModel as CPACS v3.5 XML to a validated local path.
func ExportFile(path string, m *model.AircraftModel) error {
	if err := evalgate.CheckFeature(evalgate.FeatureCADExport); err != nil {
		return err
	}
	if err := safeio.ValidateSafePath(path); err != nil {
		return fmt.Errorf("cpacs: invalid path: %w", err)
	}
	clean := filepath.Clean(strings.TrimSpace(path))
	if err := safeio.RejectSymlinkAncestors(clean); err != nil {
		return fmt.Errorf("cpacs: symlink ancestor rejected: %w", err)
	}
	raw, err := ExportXML(m)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(clean), 0o750); err != nil {
		return fmt.Errorf("cpacs: mkdir: %w", err)
	}
	return os.WriteFile(clean, raw, 0o600)
}

func allFinite(vals ...float64) bool {
	for _, v := range vals {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return false
		}
	}
	return true
}
