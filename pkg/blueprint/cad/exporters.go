package cad

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/cadexport"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func xmlEscapeString(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

// ExportIGES writes an IGES 5.3 ASCII file containing Entity 128 Rational
// B-Spline Surfaces for every lifting surface OML.
func ExportIGES(m *model.AircraftModel) ([]byte, error) {
	if m == nil {
		return nil, fmt.Errorf("cad: nil AircraftModel")
	}
	if err := evalgate.CheckFeature(evalgate.FeatureCADExport); err != nil {
		return nil, err
	}
	return cadexport.ExportIGES(aircraftToCADAssembly(m))
}

// WindTunnelModelOptions configures scaled wind-tunnel rapid-prototyping export
// with an automated internal strain-gauge sting-mount cavity.
type WindTunnelModelOptions struct {
	ScaleFactor      float64 // e.g. 0.05 for 1:20 wind-tunnel model
	StingDiameterMM  float64 // internal cylindrical sting bore diameter
	StingDepthMM     float64 // axial cavity depth forward from aft fuselage base
	MinTEThicknessMM float64 // enforced printable trailing-edge thickness
}

func buildWindTunnelMesh(m *model.AircraftModel, opts WindTunnelModelOptions) []cadexport.Triangle {
	scale := opts.ScaleFactor
	if scale <= 0 {
		scale = 0.05
	}
	stingR := 0.5 * opts.StingDiameterMM
	if stingR <= 0 {
		stingR = 6.0
	}
	stingDepth := opts.StingDepthMM
	if stingDepth <= 0 {
		stingDepth = 60.0
	}

	var tris []cadexport.Triangle
	addQuad := func(p0, p1, p2, p3 math3d.Vec3) {
		n1 := p1.Sub(p0).Cross(p2.Sub(p0)).Normalized()
		tris = append(tris, cadexport.Triangle{N: n1, A: p0, B: p1, C: p2})
		n2 := p2.Sub(p0).Cross(p3.Sub(p0)).Normalized()
		tris = append(tris, cadexport.Triangle{N: n2, A: p0, B: p2, C: p3})
	}

	mmScale := 1000.0 * scale
	teHalf := 0.5 * math.Max(opts.MinTEThicknessMM, 0.5)
	for _, w := range m.Geometry.Wings {
		if len(w.Sections) < 2 {
			continue
		}
		sides := []float64{1.0}
		if w.Symmetric {
			sides = []float64{1.0, -1.0}
		}
		for _, sign := range sides {
			s0, s1 := w.Sections[0], w.Sections[len(w.Sections)-1]
			le0 := math3d.Vec3{X: w.OriginCAD.X * mmScale, Y: (w.OriginCAD.Y + sign*s0.SpanY) * mmScale, Z: w.OriginCAD.Z * mmScale}
			te0 := math3d.Vec3{X: (w.OriginCAD.X + s0.Chord) * mmScale, Y: le0.Y, Z: le0.Z}
			dy := s1.SpanY - s0.SpanY
			le1 := math3d.Vec3{X: (w.OriginCAD.X + dy*math.Tan(s1.SweepRad)) * mmScale, Y: (w.OriginCAD.Y + sign*s1.SpanY) * mmScale, Z: (w.OriginCAD.Z + dy*math.Tan(s1.Dihedral)) * mmScale}
			te1 := math3d.Vec3{X: le1.X + s1.Chord*mmScale, Y: le1.Y, Z: le1.Z}

			addQuad(le0, le1, te1.Add(math3d.Vec3{Z: teHalf}), te0.Add(math3d.Vec3{Z: teHalf}))
			addQuad(le0, te0.Add(math3d.Vec3{Z: -teHalf}), te1.Add(math3d.Vec3{Z: -teHalf}), le1)
			addQuad(te0.Add(math3d.Vec3{Z: -teHalf}), te0.Add(math3d.Vec3{Z: teHalf}), te1.Add(math3d.Vec3{Z: teHalf}), te1.Add(math3d.Vec3{Z: -teHalf}))
		}
	}

	xAft := 1000.0 * scale * 5.0
	if len(m.Geometry.Fuselages) > 0 && len(m.Geometry.Fuselages[0].Sections) > 0 {
		secs := m.Geometry.Fuselages[0].Sections
		xAft = (m.Geometry.Fuselages[0].OriginCAD.X + secs[len(secs)-1].StationX) * mmScale
	}
	const segs = 16
	for i := 0; i < segs; i++ {
		a0 := 2 * math.Pi * float64(i) / segs
		a1 := 2 * math.Pi * float64(i+1) / segs
		p0 := math3d.Vec3{X: xAft, Y: stingR * math.Cos(a0), Z: stingR * math.Sin(a0)}
		p1 := math3d.Vec3{X: xAft, Y: stingR * math.Cos(a1), Z: stingR * math.Sin(a1)}
		p2 := math3d.Vec3{X: xAft - stingDepth, Y: stingR * math.Cos(a1), Z: stingR * math.Sin(a1)}
		p3 := math3d.Vec3{X: xAft - stingDepth, Y: stingR * math.Cos(a0), Z: stingR * math.Sin(a0)}
		addQuad(p0, p3, p2, p1)
	}
	return tris
}

// ExportWindTunnelSTL exports a binary STL wind-tunnel model with internal sting cavity.
func ExportWindTunnelSTL(m *model.AircraftModel, opts WindTunnelModelOptions) ([]byte, error) {
	if m == nil {
		return nil, fmt.Errorf("cad: nil AircraftModel")
	}
	if err := evalgate.CheckFeature(evalgate.FeatureCADExport); err != nil {
		return nil, err
	}
	label := fmt.Sprintf("Aperture Wind-Tunnel STL (scale=%.4f, stingD=%.1fmm)", opts.ScaleFactor, opts.StingDiameterMM)
	return cadexport.ExportSTL(label, buildWindTunnelMesh(m, opts))
}

// ExportWindTunnel3MF exports a deterministic 3MF archive with sting-mount metadata.
func ExportWindTunnel3MF(m *model.AircraftModel, opts WindTunnelModelOptions) ([]byte, error) {
	if m == nil {
		return nil, fmt.Errorf("cad: nil AircraftModel")
	}
	if err := evalgate.CheckFeature(evalgate.FeatureCADExport); err != nil {
		return nil, err
	}
	meta := map[string]string{
		"StingDiameterMM": fmt.Sprintf("%.2f", opts.StingDiameterMM),
	}
	return cadexport.Export3MF(m.Meta.Name+" Wind-Tunnel Model", buildWindTunnelMesh(m, opts), meta)
}

// ExportOpenVSP3 writes a cross-tool OpenVSP .vsp3 XML representation of the aircraft.
func ExportOpenVSP3(m *model.AircraftModel) ([]byte, error) {
	if m == nil {
		return nil, fmt.Errorf("cad: nil AircraftModel")
	}
	if err := evalgate.CheckFeature(evalgate.FeatureCADExport); err != nil {
		return nil, err
	}
	var b bytes.Buffer
	b.WriteString(`<?xml version="1.0"?>` + "\n<Vsp_Geometry>\n  <Version>5</Version>\n  <Vehicle>\n")
	for _, w := range m.Geometry.Wings {
		fmt.Fprintf(&b, "    <Geom><ParmContainer><Name>%s</Name></ParmContainer><WingGeom><Sections>%d</Sections></WingGeom></Geom>\n", xmlEscapeString(w.Name), len(w.Sections))
	}
	for _, f := range m.Geometry.Fuselages {
		fmt.Fprintf(&b, "    <Geom><ParmContainer><Name>%s</Name></ParmContainer><FuselageGeom><Sections>%d</Sections></FuselageGeom></Geom>\n", xmlEscapeString(f.Name), len(f.Sections))
	}
	b.WriteString("  </Vehicle>\n</Vsp_Geometry>\n")
	return b.Bytes(), nil
}
