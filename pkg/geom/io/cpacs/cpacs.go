// Package cpacs implements bidirectional TiGL / TiXI DLR CPACS v3.5 XML
// interchange (Common Parametric Aircraft Configuration Schema) preserving
// persistent uIDs, profiles, positionings, sections, elements, segments,
// engine nacelles, ContourYZ, end caps, CST airfoils, and superellipse
// exponents within <1e-6 geometric invariance.
package cpacs

import (
	"encoding/xml"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/safeio"
)

// MaxCPACSBytes caps incoming CPACS XML payload size to prevent memory exhaustion.
const MaxCPACSBytes = 16 << 20 // 16 MiB

// ExportXML serializes an Aperture AircraftModel into TiGL/TiXI-compatible DLR CPACS v3.5 XML.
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

	var wingAirfoils []WingAirfoilProfileXML
	var fuseProfiles []FuselageProfileXML

	if len(m.Geometry.Fuselages) > 0 {
		fx := &FuselagesXML{Items: make([]FuselageXML, 0, len(m.Geometry.Fuselages))}
		for fi, f := range m.Geometry.Fuselages {
			fUID := strings.TrimSpace(f.ID)
			if fUID == "" {
				fUID = cpacsIndexedUID("fuselage_", fi+1)
			}
			secs := make([]FuselageSecXML, 0, len(f.Sections))
			pos := make([]PositioningXML, 0, len(f.Sections))
			segs := make([]SegmentXML, 0, max(0, len(f.Sections)-1))

			var prevSecUID, prevElemUID string
			for idx, s := range f.Sections {
				if !allFinite(s.StationX, s.CenterZ, s.OffsetY, s.RotateDeg, s.Width, s.Height, s.ExpTop, s.ExpBot) {
					return nil, fmt.Errorf("cpacs: non-finite fuselage section in %q", fUID)
				}
				secUID := cpacsPad2UID(fUID, "_sec_", idx)
				elemUID := cpacsPad2UID(fUID, "_elem_", idx)
				profUID := cpacsPad2UID(fUID, "_prof_", idx)

				fuseProfiles = append(fuseProfiles, FuselageProfileXML{
					UID:       profUID,
					Name:      profUID,
					Shape:     s.Shape,
					ExpTop:    s.ExpTop,
					ExpBot:    s.ExpBot,
					PointList: contourYZToPointList(s.ContourYZ),
				})

				var fromSec string
				dx := s.StationX
				if idx > 0 {
					fromSec = prevSecUID
					dx = s.StationX - f.Sections[idx-1].StationX
					segUID := cpacsPad2UID(fUID, "_seg_", idx)
					segs = append(segs, SegmentXML{
						UID:            segUID,
						Name:           segUID,
						FromElementUID: prevElemUID,
						ToElementUID:   elemUID,
					})
				}
				posUID := cpacsPad2UID(fUID, "_pos_", idx)
				pos = append(pos, PositioningXML{
					UID:            posUID,
					Name:           posUID,
					Length:         dx,
					SweepAngle:     90.0,
					DihedralAngle:  0.0,
					FromSectionUID: fromSec,
					ToSectionUID:   secUID,
				})
				prevSecUID = secUID
				prevElemUID = elemUID

				var elemRot *Point3XML
				if s.RotateDeg != 0 {
					elemRot = &Point3XML{X: s.RotateDeg}
				}
				secs = append(secs, FuselageSecXML{
					UID:  secUID,
					Name: secUID,
					Transformation: &TransformationXML{
						Translation: &Point3XML{X: s.StationX, Y: s.OffsetY, Z: s.CenterZ},
					},
					Elements: []FuselageElementXML{{
						UID:        elemUID,
						Name:       elemUID,
						ProfileUID: profUID,
						Transformation: &TransformationXML{
							Scaling:  &Point3XML{X: 1, Y: s.Width, Z: s.Height},
							Rotation: elemRot,
						},
					}},
					StationX:        s.StationX,
					CenterZ:         s.CenterZ,
					OffsetY:         s.OffsetY,
					RotateDeg:       s.RotateDeg,
					Width:           s.Width,
					Height:          s.Height,
					Shape:           s.Shape,
					ExpTop:          s.ExpTop,
					ExpBot:          s.ExpBot,
					PanelMaterial:   s.PanelMaterial,
					OpenLoop:        s.OpenLoop,
					OpenArcStartDeg: s.OpenArcStartDeg,
					OpenArcEndDeg:   s.OpenArcEndDeg,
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
				UID:              fUID,
				Name:             f.Name,
				Role:             f.Role,
				Symmetry:         sym,
				NoseconeLaw:      f.NoseconeLaw,
				NoseconeLengthM:  f.NoseconeLengthM,
				NoseconeBaseDiaM: f.NoseconeBaseDiaM,
				OpenLoop:         f.OpenLoop,
				OpenArcStartDeg:  f.OpenArcStartDeg,
				OpenArcEndDeg:    f.OpenArcEndDeg,
				ShellThicknessM:  f.ShellThicknessM,
				SkinThicknessMM:  f.SkinThicknessMM,
				OpenAft:          f.OpenAft,
				OpenNose:         f.OpenNose,
				FrontCapType:     f.FrontCapType,
				RearCapType:      f.RearCapType,
				FrontCapLenM:     f.FrontCapLenM,
				RearCapLenM:      f.RearCapLenM,
				Transformation: TransformationXML{
					Translation: &Point3XML{X: f.OriginCAD.X, Y: f.OriginCAD.Y, Z: f.OriginCAD.Z},
					Rotation:    rot,
				},
				Positionings: pos,
				Sections:     secs,
				Segments:     segs,
			})
		}
		am.Fuselages = fx
	}

	if len(m.Geometry.Wings) > 0 {
		const rad2deg = 180.0 / math.Pi
		wx := &WingsXML{Items: make([]WingXML, 0, len(m.Geometry.Wings))}
		for wi, w := range m.Geometry.Wings {
			wUID := strings.TrimSpace(w.ID)
			if wUID == "" {
				wUID = cpacsIndexedUID("wing_", wi+1)
			}
			sym := "none"
			if w.Symmetric {
				sym = "x-z-plane"
			}
			secs := make([]WingSecXML, 0, len(w.Sections))
			pos := make([]PositioningXML, 0, len(w.Sections))
			segs := make([]SegmentXML, 0, max(0, len(w.Sections)-1))

			var prevSecUID, prevElemUID string
			for idx, s := range w.Sections {
				if !allFinite(s.SpanY, s.Chord, s.TwistRad, s.Dihedral, s.SweepRad, s.SweepFrac, s.OffsetCAD.X, s.OffsetCAD.Y, s.OffsetCAD.Z) {
					return nil, fmt.Errorf("cpacs: non-finite wing section in %q", wUID)
				}
				secUID := cpacsPad2UID(wUID, "_sec_", idx)
				elemUID := cpacsPad2UID(wUID, "_elem_", idx)
				afUID := cpacsPad2UID(wUID, "_af_", idx)

				var cst *CST2DXML
				if len(s.Airfoil.UpperCST) > 0 || len(s.Airfoil.LowerCST) > 0 {
					cst = &CST2DXML{
						UpperN1:               0.5,
						UpperN2:               1.0,
						UpperB:                formatCPACSVector(s.Airfoil.UpperCST),
						LowerN1:               0.5,
						LowerN2:               1.0,
						LowerB:                formatCPACSVector(s.Airfoil.LowerCST),
						TrailingEdgeThickness: s.Airfoil.TEGap,
					}
				}
				wingAirfoils = append(wingAirfoils, WingAirfoilProfileXML{
					UID:      afUID,
					Name:     s.Airfoil.Code,
					Type:     s.Airfoil.Type,
					Code:     s.Airfoil.Code,
					FileRef:  s.Airfoil.FileRef,
					ThickMax: s.Airfoil.ThickMax,
					TEGap:    s.Airfoil.TEGap,
					CST2D:    cst,
				})

				var fromSec string
				segLen := s.SpanY
				if idx > 0 {
					fromSec = prevSecUID
					segLen = s.SpanY - w.Sections[idx-1].SpanY
					segUID := cpacsPad2UID(wUID, "_seg_", idx)
					segs = append(segs, SegmentXML{
						UID:            segUID,
						Name:           segUID,
						FromElementUID: prevElemUID,
						ToElementUID:   elemUID,
					})
				}
				posUID := cpacsPad2UID(wUID, "_pos_", idx)
				pos = append(pos, PositioningXML{
					UID:            posUID,
					Name:           posUID,
					Length:         segLen,
					SweepAngle:     s.SweepRad * rad2deg,
					DihedralAngle:  s.Dihedral * rad2deg,
					FromSectionUID: fromSec,
					ToSectionUID:   secUID,
				})
				prevSecUID = secUID
				prevElemUID = elemUID

				var offPtr *Point3XML
				if s.OffsetCAD.X != 0 || s.OffsetCAD.Y != 0 || s.OffsetCAD.Z != 0 {
					offPtr = &Point3XML{X: s.OffsetCAD.X, Y: s.OffsetCAD.Y, Z: s.OffsetCAD.Z}
				}
				secs = append(secs, WingSecXML{
					UID:  secUID,
					Name: secUID,
					Transformation: &TransformationXML{
						Translation: &Point3XML{X: s.OffsetCAD.X, Y: s.SpanY, Z: s.OffsetCAD.Z},
					},
					Elements: []WingElementXML{{
						UID:        elemUID,
						Name:       elemUID,
						AirfoilUID: afUID,
						Transformation: &TransformationXML{
							Scaling:  &Point3XML{X: s.Chord, Y: s.Chord, Z: s.Chord},
							Rotation: &Point3XML{Y: s.TwistRad * rad2deg},
						},
					}},
					SpanY:       s.SpanY,
					Chord:       s.Chord,
					TwistDeg:    s.TwistRad * rad2deg,
					DihedralDeg: s.Dihedral * rad2deg,
					SweepDeg:    s.SweepRad * rad2deg,
					SweepFrac:   s.SweepFrac,
					OffsetCAD:   offPtr,
					AirfoilType: s.Airfoil.Type,
					AirfoilCode: s.Airfoil.Code,
				})
			}

			var rot *Point3XML
			if w.RotationDeg.X != 0 || w.RotationDeg.Y != 0 || w.RotationDeg.Z != 0 {
				rot = &Point3XML{X: w.RotationDeg.X, Y: w.RotationDeg.Y, Z: w.RotationDeg.Z}
			}
			wx.Items = append(wx.Items, WingXML{
				UID:             wUID,
				Name:            w.Name,
				Role:            w.Role,
				Symmetry:        sym,
				RadialCount:     w.RadialCount,
				IncidenceDeg:    w.Incidence * rad2deg,
				SkinThicknessMM: w.SkinThicknessMM,
				FuelTank:        w.FuelTank,
				Transformation: TransformationXML{
					Translation: &Point3XML{X: w.OriginCAD.X, Y: w.OriginCAD.Y, Z: w.OriginCAD.Z},
					Rotation:    rot,
				},
				Positionings: pos,
				Sections:     secs,
				Segments:     segs,
			})
		}
		am.Wings = wx
	}

	if len(m.Geometry.Nacelles) > 0 {
		ex := &EnginesXML{Items: make([]EngineNacelleXML, 0, len(m.Geometry.Nacelles))}
		for ni, n := range m.Geometry.Nacelles {
			if !allFinite(n.OriginCAD.X, n.OriginCAD.Y, n.OriginCAD.Z, n.RotationDeg.X, n.RotationDeg.Y, n.RotationDeg.Z, n.Length, n.InletDia, n.MaxDia, n.ExitDia, n.ShellThicknessM, n.SkinThicknessMM) {
				return nil, fmt.Errorf("cpacs: non-finite nacelle %q", n.ID)
			}
			nUID := strings.TrimSpace(n.ID)
			if nUID == "" {
				nUID = cpacsIndexedUID("nacelle_", ni+1)
			}
			sym := "none"
			if n.Symmetric {
				sym = "x-z-plane"
			}
			var rot *Point3XML
			if n.RotationDeg.X != 0 || n.RotationDeg.Y != 0 || n.RotationDeg.Z != 0 {
				rot = &Point3XML{X: n.RotationDeg.X, Y: n.RotationDeg.Y, Z: n.RotationDeg.Z}
			}
			ex.Items = append(ex.Items, EngineNacelleXML{
				UID:      nUID,
				Name:     n.Name,
				Symmetry: sym,
				Transformation: TransformationXML{
					Translation: &Point3XML{X: n.OriginCAD.X, Y: n.OriginCAD.Y, Z: n.OriginCAD.Z},
					Rotation:    rot,
				},
				Length:          n.Length,
				InletDia:        n.InletDia,
				MaxDia:          n.MaxDia,
				ExitDia:         n.ExitDia,
				InletType:       n.InletType,
				NozzleType:      n.NozzleType,
				ShellThicknessM: n.ShellThicknessM,
				SkinThicknessMM: n.SkinThicknessMM,
			})
		}
		am.Engines = ex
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

	var profiles *ProfilesXML
	if len(wingAirfoils) > 0 || len(fuseProfiles) > 0 {
		profiles = &ProfilesXML{}
		if len(wingAirfoils) > 0 {
			profiles.WingAirfoils = &WingAirfoilsXML{Items: wingAirfoils}
		}
		if len(fuseProfiles) > 0 {
			profiles.FuselageProfiles = &FuselageProfilesXML{Items: fuseProfiles}
		}
	}

	doc := Document{
		Version: "3.5",
		Header: Header{
			Name:        m.Meta.Name,
			Creator:     "Aperture Aerospace IDE",
			Version:     "3.5",
			Description: "TiGL/TiXI DLR CPACS v3.5 parametric aircraft interchange",
		},
		Vehicles: Vehicles{
			Aircraft: AircraftList{Models: []AircraftModelXML{am}},
			Profiles: profiles,
		},
	}

	raw, err := xml.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("cpacs: marshal xml: %w", err)
	}
	return append([]byte(xml.Header), append(raw, '\n')...), nil
}

// ImportXML parses a TiGL/TiXI DLR CPACS v3.5 XML payload back into a finalized AircraftModel.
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

	afProfiles := make(map[string]WingAirfoilProfileXML)
	fuseProfiles := make(map[string]FuselageProfileXML)
	if doc.Vehicles.Profiles != nil {
		if doc.Vehicles.Profiles.WingAirfoils != nil {
			for _, af := range doc.Vehicles.Profiles.WingAirfoils.Items {
				afProfiles[af.UID] = af
			}
		}
		if doc.Vehicles.Profiles.FuselageProfiles != nil {
			for _, fp := range doc.Vehicles.Profiles.FuselageProfiles.Items {
				fuseProfiles[fp.UID] = fp
			}
		}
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
			posByTo := make(map[string]PositioningXML, len(f.Positionings))
			for _, p := range f.Positionings {
				posByTo[p.ToSectionUID] = p
			}
			secs := make([]model.FuselageSection, 0, len(f.Sections))
			cumX := 0.0
			for idx, s := range f.Sections {
				stX, cz, offY, rotDeg := s.StationX, s.CenterZ, s.OffsetY, s.RotateDeg
				w, h := s.Width, s.Height
				shape, expTop, expBot := s.Shape, s.ExpTop, s.ExpBot
				var contour [][2]float64

				if len(s.Elements) > 0 {
					el := s.Elements[0]
					if el.Transformation != nil {
						if el.Transformation.Scaling != nil {
							if w == 0 {
								w = el.Transformation.Scaling.Y
							}
							if h == 0 {
								h = el.Transformation.Scaling.Z
							}
						}
						if el.Transformation.Rotation != nil && rotDeg == 0 {
							rotDeg = el.Transformation.Rotation.X
						}
					}
					if fp, ok := fuseProfiles[el.ProfileUID]; ok {
						if shape == "" {
							shape = fp.Shape
						}
						if expTop == 0 {
							expTop = fp.ExpTop
						}
						if expBot == 0 {
							expBot = fp.ExpBot
						}
						var err error
						contour, err = pointListToContourYZ(fp.PointList)
						if err != nil {
							return nil, fmt.Errorf("cpacs: fuselage %q profile %q: %w", f.UID, el.ProfileUID, err)
						}
					}
				}
				if s.Transformation != nil && s.Transformation.Translation != nil {
					if stX == 0 && idx > 0 {
						stX = s.Transformation.Translation.X
					}
					if offY == 0 {
						offY = s.Transformation.Translation.Y
					}
					if cz == 0 {
						cz = s.Transformation.Translation.Z
					}
				}
				if stX == 0 && idx > 0 {
					if p, ok := posByTo[s.UID]; ok {
						cumX += p.Length
						stX = cumX
					}
				} else {
					cumX = stX
				}
				if !allFinite(stX, cz, offY, rotDeg, w, h, expTop, expBot) {
					return nil, fmt.Errorf("cpacs: non-finite fuselage section in %q", f.UID)
				}
				secs = append(secs, model.FuselageSection{
					StationX:        stX,
					CenterZ:         cz,
					OffsetY:         offY,
					RotateDeg:       rotDeg,
					Width:           w,
					Height:          h,
					Shape:           shape,
					ExpTop:          expTop,
					ExpBot:          expBot,
					ContourYZ:       contour,
					PanelMaterial:   s.PanelMaterial,
					OpenLoop:        s.OpenLoop,
					OpenArcStartDeg: s.OpenArcStartDeg,
					OpenArcEndDeg:   s.OpenArcEndDeg,
				})
			}

			var orig, rot math3d.Vec3
			if f.Transformation.Translation != nil {
				orig = math3d.Vec3{X: f.Transformation.Translation.X, Y: f.Transformation.Translation.Y, Z: f.Transformation.Translation.Z}
			}
			if f.Transformation.Rotation != nil {
				rot = math3d.Vec3{X: f.Transformation.Rotation.X, Y: f.Transformation.Rotation.Y, Z: f.Transformation.Rotation.Z}
			}
			if !allFinite(orig.X, orig.Y, orig.Z, rot.X, rot.Y, rot.Z, f.ShellThicknessM, f.SkinThicknessMM, f.FrontCapLenM, f.RearCapLenM) {
				return nil, fmt.Errorf("cpacs: non-finite fuselage transform in %q", f.UID)
			}
			out.Geometry.Fuselages = append(out.Geometry.Fuselages, model.FuselageSpec{
				ID:               f.UID,
				Name:             f.Name,
				Role:             f.Role,
				Symmetric:        strings.EqualFold(f.Symmetry, "x-z-plane"),
				NoseconeLaw:      f.NoseconeLaw,
				NoseconeLengthM:  f.NoseconeLengthM,
				NoseconeBaseDiaM: f.NoseconeBaseDiaM,
				OriginCAD:        orig,
				RotationDeg:      rot,
				Sections:         secs,
				OpenLoop:         f.OpenLoop,
				OpenArcStartDeg:  f.OpenArcStartDeg,
				OpenArcEndDeg:    f.OpenArcEndDeg,
				ShellThicknessM:  f.ShellThicknessM,
				SkinThicknessMM:  f.SkinThicknessMM,
				OpenAft:          f.OpenAft,
				OpenNose:         f.OpenNose,
				FrontCapType:     f.FrontCapType,
				RearCapType:      f.RearCapType,
				FrontCapLenM:     f.FrontCapLenM,
				RearCapLenM:      f.RearCapLenM,
			})
		}
	}

	if am.Wings != nil {
		const deg2rad = math.Pi / 180.0
		for _, w := range am.Wings.Items {
			var orig, rot math3d.Vec3
			if w.Transformation.Translation != nil {
				orig = math3d.Vec3{X: w.Transformation.Translation.X, Y: w.Transformation.Translation.Y, Z: w.Transformation.Translation.Z}
			}
			if w.Transformation.Rotation != nil {
				rot = math3d.Vec3{X: w.Transformation.Rotation.X, Y: w.Transformation.Rotation.Y, Z: w.Transformation.Rotation.Z}
			}
			if !allFinite(orig.X, orig.Y, orig.Z, rot.X, rot.Y, rot.Z, w.IncidenceDeg, w.SkinThicknessMM) {
				return nil, fmt.Errorf("cpacs: non-finite wing transform in %q", w.UID)
			}
			posByTo := make(map[string]PositioningXML, len(w.Positionings))
			for _, p := range w.Positionings {
				posByTo[p.ToSectionUID] = p
			}

			secs := make([]model.WingSection, 0, len(w.Sections))
			cumY := 0.0
			for idx, s := range w.Sections {
				spanY, chord := s.SpanY, s.Chord
				twistDeg, dihDeg, sweepDeg, sweepFrac := s.TwistDeg, s.DihedralDeg, s.SweepDeg, s.SweepFrac
				af := model.AirfoilSpec{Type: s.AirfoilType, Code: s.AirfoilCode}

				if len(s.Elements) > 0 {
					el := s.Elements[0]
					if el.Transformation != nil {
						if el.Transformation.Scaling != nil && chord == 0 {
							chord = el.Transformation.Scaling.X
						}
						if el.Transformation.Rotation != nil && twistDeg == 0 {
							twistDeg = el.Transformation.Rotation.Y
						}
					}
					if prof, ok := afProfiles[el.AirfoilUID]; ok {
						if af.Type == "" {
							af.Type = prof.Type
						}
						if af.Code == "" {
							af.Code = prof.Code
						}
						af.FileRef = prof.FileRef
						af.ThickMax = prof.ThickMax
						af.TEGap = prof.TEGap
						if prof.CST2D != nil {
							up, err := parseCPACSVector(prof.CST2D.UpperB)
							if err != nil {
								return nil, fmt.Errorf("cpacs: wing %q cst upper: %w", w.UID, err)
							}
							lo, err := parseCPACSVector(prof.CST2D.LowerB)
							if err != nil {
								return nil, fmt.Errorf("cpacs: wing %q cst lower: %w", w.UID, err)
							}
							af.UpperCST = up
							af.LowerCST = lo
							if af.Type == "" {
								af.Type = "cst"
							}
							if prof.CST2D.TrailingEdgeThickness != 0 && af.TEGap == 0 {
								af.TEGap = prof.CST2D.TrailingEdgeThickness
							}
						}
					}
				}
				if p, ok := posByTo[s.UID]; ok {
					if spanY == 0 && idx > 0 {
						cumY += p.Length
						spanY = cumY
					} else {
						cumY = spanY
					}
					if sweepDeg == 0 {
						sweepDeg = p.SweepAngle
					}
					if dihDeg == 0 {
						dihDeg = p.DihedralAngle
					}
				}
				var off math3d.Vec3
				if s.OffsetCAD != nil {
					off = math3d.Vec3{X: s.OffsetCAD.X, Y: s.OffsetCAD.Y, Z: s.OffsetCAD.Z}
				}
				if !allFinite(spanY, chord, twistDeg, dihDeg, sweepDeg, sweepFrac, off.X, off.Y, off.Z) {
					return nil, fmt.Errorf("cpacs: non-finite wing section in %q", w.UID)
				}
				secs = append(secs, model.WingSection{
					SpanY:     spanY,
					Chord:     chord,
					TwistRad:  twistDeg * deg2rad,
					Dihedral:  dihDeg * deg2rad,
					SweepRad:  sweepDeg * deg2rad,
					SweepFrac: sweepFrac,
					OffsetCAD: off,
					Airfoil:   af,
				})
			}
			out.Geometry.Wings = append(out.Geometry.Wings, model.WingSpec{
				ID:              w.UID,
				Name:            w.Name,
				Role:            w.Role,
				Symmetric:       strings.EqualFold(w.Symmetry, "x-z-plane"),
				RadialCount:     w.RadialCount,
				Incidence:       w.IncidenceDeg * deg2rad,
				SkinThicknessMM: w.SkinThicknessMM,
				FuelTank:        w.FuelTank,
				OriginCAD:       orig,
				RotationDeg:     rot,
				Sections:        secs,
			})
		}
	}

	if am.Engines != nil {
		for _, n := range am.Engines.Items {
			var orig, rot math3d.Vec3
			if n.Transformation.Translation != nil {
				orig = math3d.Vec3{X: n.Transformation.Translation.X, Y: n.Transformation.Translation.Y, Z: n.Transformation.Translation.Z}
			}
			if n.Transformation.Rotation != nil {
				rot = math3d.Vec3{X: n.Transformation.Rotation.X, Y: n.Transformation.Rotation.Y, Z: n.Transformation.Rotation.Z}
			}
			if !allFinite(orig.X, orig.Y, orig.Z, rot.X, rot.Y, rot.Z, n.Length, n.InletDia, n.MaxDia, n.ExitDia, n.ShellThicknessM, n.SkinThicknessMM) {
				return nil, fmt.Errorf("cpacs: non-finite nacelle %q", n.UID)
			}
			out.Geometry.Nacelles = append(out.Geometry.Nacelles, model.NacelleSpec{
				ID:              n.UID,
				Name:            n.Name,
				OriginCAD:       orig,
				RotationDeg:     rot,
				Length:          n.Length,
				InletDia:        n.InletDia,
				MaxDia:          n.MaxDia,
				ExitDia:         n.ExitDia,
				InletType:       n.InletType,
				NozzleType:      n.NozzleType,
				Symmetric:       strings.EqualFold(n.Symmetry, "x-z-plane"),
				ShellThicknessM: n.ShellThicknessM,
				SkinThicknessMM: n.SkinThicknessMM,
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

func cpacsIndexedUID(prefix string, idx int) string {
	var buf [64]byte
	b := append(buf[:0], prefix...)
	b = strconv.AppendInt(b, int64(idx), 10)
	return string(b)
}

func cpacsPad2UID(base, kind string, idx int) string {
	var buf [96]byte
	b := append(buf[:0], base...)
	b = append(b, kind...)
	if idx >= 0 && idx < 10 {
		b = append(b, '0', byte('0'+idx))
	} else {
		b = strconv.AppendInt(b, int64(idx), 10)
	}
	return string(b)
}

func allFinite(vals ...float64) bool {
	for _, v := range vals {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return false
		}
	}
	return true
}
