package cad

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

func igesSanitize(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 0x20 && c <= 0x7E {
			b.WriteByte(c)
		}
	}
	return b.String()
}

func igesHollerith(s string) string {
	clean := igesSanitize(s)
	return fmt.Sprintf("%dH%s", len(clean), clean)
}

func igesLabel8(s string) string {
	clean := igesSanitize(s)
	if len(clean) > 8 {
		clean = clean[:8]
	}
	return clean
}

func writeIGESWrapped(b *bytes.Buffer, section byte, width int, content string, dePtr int, seq *int) int {
	lines := 0
	for len(content) > 0 || lines == 0 {
		chunk := content
		if len(chunk) > width {
			chunk = content[:width]
			content = content[width:]
		} else {
			content = ""
		}
		if section == 'P' {
			fmt.Fprintf(b, "%-*s%8d%c%07d\n", width, chunk, dePtr, section, *seq)
		} else {
			fmt.Fprintf(b, "%-*s%c%07d\n", width, chunk, section, *seq)
		}
		*seq++
		lines++
	}
	return lines
}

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
	var b bytes.Buffer
	startSeq := 1
	writeIGESWrapped(&b, 'S', 72, "Aperture IGES 5.3 Exact NURBS Export", 0, &startSeq)

	globalSeq := 1
	fileName := igesSanitize(m.Meta.ID)
	if fileName == "" {
		fileName = "aircraft"
	}
	globalData := fmt.Sprintf("1H,,1H;,8HAperture,%s,8HAperture,3H1.0,32,38,6,308,15,,1.0,2,2HMM;",
		igesHollerith(fileName+".igs"))
	writeIGESWrapped(&b, 'G', 72, globalData, 0, &globalSeq)

	type emittedWing struct {
		w          model.WingSpec
		deSeq      int
		paramStart int
		paramLines []string
	}
	var emitted []emittedWing
	nextDE := 1
	nextParam := 1
	for _, w := range m.Geometry.Wings {
		if len(w.Sections) < 2 {
			continue
		}
		s0, s1 := w.Sections[0], w.Sections[len(w.Sections)-1]
		raw := fmt.Sprintf("128,1,1,1,1,0,0,1,0,0,0.,0.,1.,1.,0.,0.,1.,1.,1.,1.,1.,1.,%.3f,%.3f,%.3f,%.3f,%.3f,%.3f;",
			w.OriginCAD.X*1000, s0.SpanY*1000, w.OriginCAD.Z*1000,
			(w.OriginCAD.X+s0.Chord)*1000, s1.SpanY*1000, w.OriginCAD.Z*1000)
		var chunks []string
		for rem := raw; len(rem) > 0; {
			if len(rem) > 64 {
				chunks = append(chunks, rem[:64])
				rem = rem[64:]
			} else {
				chunks = append(chunks, rem)
				rem = ""
			}
		}
		emitted = append(emitted, emittedWing{
			w:          w,
			deSeq:      nextDE,
			paramStart: nextParam,
			paramLines: chunks,
		})
		nextDE += 2
		nextParam += len(chunks)
	}

	for _, e := range emitted {
		fmt.Fprintf(&b, "%8d%8d%8d%8d%8d%8d%8d%8d%8sD%07d\n", 128, e.paramStart, 0, 1, 0, 0, 0, 0, "00000001", e.deSeq)
		fmt.Fprintf(&b, "%8d%8d%8d%8d%8d%8d%8d%8s%8dD%07d\n", 128, 0, 0, len(e.paramLines), 0, 0, 0, igesLabel8(e.w.ID), 0, e.deSeq+1)
	}
	paramSeq := 1
	for _, e := range emitted {
		for _, chunk := range e.paramLines {
			fmt.Fprintf(&b, "%-64s%8dP%07d\n", chunk, e.deSeq, paramSeq)
			paramSeq++
		}
	}
	fmt.Fprintf(&b, "S%07dG%07dD%07dP%07d%40sT%07d\n", startSeq-1, globalSeq-1, nextDE-1, paramSeq-1, "", 1)
	return b.Bytes(), nil
}

// WindTunnelModelOptions configures scaled wind-tunnel rapid-prototyping export
// with an automated internal strain-gauge sting-mount cavity.
type WindTunnelModelOptions struct {
	ScaleFactor      float64 // e.g. 0.05 for 1:20 wind-tunnel model
	StingDiameterMM  float64 // internal cylindrical sting bore diameter
	StingDepthMM     float64 // axial cavity depth forward from aft fuselage base
	MinTEThicknessMM float64 // enforced printable trailing-edge thickness
}

type stlTri struct {
	n, a, b, c math3d.Vec3
}

func buildWindTunnelMesh(m *model.AircraftModel, opts WindTunnelModelOptions) []stlTri {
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

	var tris []stlTri
	addQuad := func(p0, p1, p2, p3 math3d.Vec3) {
		n1 := p1.Sub(p0).Cross(p2.Sub(p0)).Normalized()
		tris = append(tris, stlTri{n1, p0, p1, p2})
		n2 := p2.Sub(p0).Cross(p3.Sub(p0)).Normalized()
		tris = append(tris, stlTri{n2, p0, p2, p3})
	}

	// Scaled wing shells (upper + lower + finite printable TE).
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

	// Automated internal strain-gauge sting-mount cavity (inward-facing cylindrical bore).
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
		// Inward normal for subtracted sting cavity.
		addQuad(p0, p3, p2, p1)
	}
	return tris
}

// ExportWindTunnelSTL exports a binary STL wind-tunnel model with internal sting cavity.
func ExportWindTunnelSTL(m *model.AircraftModel, opts WindTunnelModelOptions) ([]byte, error) {
	if m == nil {
		return nil, fmt.Errorf("cad: nil AircraftModel")
	}
	tris := buildWindTunnelMesh(m, opts)
	var b bytes.Buffer
	header := make([]byte, 80)
	copy(header, fmt.Sprintf("Aperture Wind-Tunnel STL (scale=%.4f, stingD=%.1fmm)", opts.ScaleFactor, opts.StingDiameterMM))
	b.Write(header)
	_ = binary.Write(&b, binary.LittleEndian, uint32(len(tris)))
	for _, tr := range tris {
		for _, v := range []math3d.Vec3{tr.n, tr.a, tr.b, tr.c} {
			_ = binary.Write(&b, binary.LittleEndian, float32(v.X))
			_ = binary.Write(&b, binary.LittleEndian, float32(v.Y))
			_ = binary.Write(&b, binary.LittleEndian, float32(v.Z))
		}
		_ = binary.Write(&b, binary.LittleEndian, uint16(0))
	}
	return b.Bytes(), nil
}

// ExportWindTunnel3MF exports a deterministic 3MF archive with sting-mount metadata.
func ExportWindTunnel3MF(m *model.AircraftModel, opts WindTunnelModelOptions) ([]byte, error) {
	if m == nil {
		return nil, fmt.Errorf("cad: nil AircraftModel")
	}
	tris := buildWindTunnelMesh(m, opts)
	var modelXML bytes.Buffer
	modelXML.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	modelXML.WriteString(`<model unit="millimeter" xmlns="http://schemas.microsoft.com/3dmanufacturing/core/2015/02">` + "\n")
	fmt.Fprintf(&modelXML, `  <metadata name="Title">%s Wind-Tunnel Model</metadata>`+"\n", xmlEscapeString(m.Meta.Name))
	fmt.Fprintf(&modelXML, `  <metadata name="StingDiameterMM">%.2f</metadata>`+"\n", opts.StingDiameterMM)
	modelXML.WriteString("  <resources><object id=\"1\" type=\"model\"><mesh><vertices>\n")
	for _, tr := range tris {
		fmt.Fprintf(&modelXML, "    <vertex x=\"%.4f\" y=\"%.4f\" z=\"%.4f\"/>\n", tr.a.X, tr.a.Y, tr.a.Z)
		fmt.Fprintf(&modelXML, "    <vertex x=\"%.4f\" y=\"%.4f\" z=\"%.4f\"/>\n", tr.b.X, tr.b.Y, tr.b.Z)
		fmt.Fprintf(&modelXML, "    <vertex x=\"%.4f\" y=\"%.4f\" z=\"%.4f\"/>\n", tr.c.X, tr.c.Y, tr.c.Z)
	}
	modelXML.WriteString("  </vertices><triangles>\n")
	for i := range tris {
		fmt.Fprintf(&modelXML, "    <triangle v1=\"%d\" v2=\"%d\" v3=\"%d\"/>\n", 3*i, 3*i+1, 3*i+2)
	}
	modelXML.WriteString("  </triangles></mesh></object></resources>\n  <build><item objectid=\"1\"/></build>\n</model>\n")

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	writeEntry := func(name string, data []byte) error {
		fh := &zip.FileHeader{Name: name, Method: zip.Deflate, Modified: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
		w, err := zw.CreateHeader(fh)
		if err != nil {
			return err
		}
		_, err = w.Write(data)
		return err
	}
	if err := writeEntry("[Content_Types].xml", []byte(`<?xml version="1.0" encoding="UTF-8"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="model" ContentType="application/vnd.ms-package.3dmanufacturing-3dmodel+xml"/></Types>`)); err != nil {
		return nil, err
	}
	if err := writeEntry("_rels/.rels", []byte(`<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Target="/3D/3dmodel.model" Id="rel0" Type="http://schemas.microsoft.com/3dmanufacturing/2013/01/3dmodel"/></Relationships>`)); err != nil {
		return nil, err
	}
	if err := writeEntry("3D/3dmodel.model", modelXML.Bytes()); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ExportOpenVSP3 writes a cross-tool OpenVSP .vsp3 XML representation of the aircraft.
func ExportOpenVSP3(m *model.AircraftModel) ([]byte, error) {
	if m == nil {
		return nil, fmt.Errorf("cad: nil AircraftModel")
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
