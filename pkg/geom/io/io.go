// Package io implements pure-Go industrial CAD and aerospace geometry
// importers/exporters: Binary & ASCII STL, Wavefront OBJ, glTF 2.0,
// Mark Drela AVL (.avl), OpenVSP (.vsp3), and JSBSim XML geometry metrics.
package io

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/xml"
	"fmt"
	stdIO "io"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/fastjson"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/units"
)

// WriteSTLBinary writes a PanelMesh as an IEEE-754 little-endian binary STL file.
func WriteSTLBinary(w stdIO.Writer, m *mesh.PanelMesh, headerText string) error {
	var hdr [80]byte
	if headerText == "" {
		headerText = "Aperture Binary STL (SI meters, CAD frame)"
	}
	copy(hdr[:], headerText)
	if _, err := w.Write(hdr[:]); err != nil {
		return err
	}

	triCount := uint32(0)
	for i := range m.Faces {
		if m.FaceIsTri[i] {
			triCount++
		} else {
			triCount += 2
		}
	}
	if err := binary.Write(w, binary.LittleEndian, triCount); err != nil {
		return err
	}

	writeTri := func(n, a, b, c math3d.Vec3) error {
		var rec [50]byte
		putVec3 := func(off int, v math3d.Vec3) {
			binary.LittleEndian.PutUint32(rec[off+0:off+4], math.Float32bits(float32(v.X)))
			binary.LittleEndian.PutUint32(rec[off+4:off+8], math.Float32bits(float32(v.Y)))
			binary.LittleEndian.PutUint32(rec[off+8:off+12], math.Float32bits(float32(v.Z)))
		}
		putVec3(0, n)
		putVec3(12, a)
		putVec3(24, b)
		putVec3(36, c)
		_, err := w.Write(rec[:])
		return err
	}

	for i, f := range m.Faces {
		n := m.Normals[i]
		if err := writeTri(n, m.Vertices[f[0]], m.Vertices[f[1]], m.Vertices[f[2]]); err != nil {
			return err
		}
		if !m.FaceIsTri[i] {
			if err := writeTri(n, m.Vertices[f[0]], m.Vertices[f[2]], m.Vertices[f[3]]); err != nil {
				return err
			}
		}
	}
	return nil
}

// WriteSTLAscii writes a PanelMesh in human-readable ASCII STL format.
func WriteSTLAscii(w stdIO.Writer, m *mesh.PanelMesh, solidName string) error {
	if solidName == "" {
		solidName = "aperture_solid"
	}
	if _, err := fmt.Fprintf(w, "solid %s\n", solidName); err != nil {
		return err
	}
	writeTri := func(n, a, b, c math3d.Vec3) error {
		_, err := fmt.Fprintf(w, "  facet normal %.7g %.7g %.7g\n    outer loop\n      vertex %.7g %.7g %.7g\n      vertex %.7g %.7g %.7g\n      vertex %.7g %.7g %.7g\n    endloop\n  endfacet\n",
			n.X, n.Y, n.Z, a.X, a.Y, a.Z, b.X, b.Y, b.Z, c.X, c.Y, c.Z)
		return err
	}
	for i, f := range m.Faces {
		n := m.Normals[i]
		if err := writeTri(n, m.Vertices[f[0]], m.Vertices[f[1]], m.Vertices[f[2]]); err != nil {
			return err
		}
		if !m.FaceIsTri[i] {
			if err := writeTri(n, m.Vertices[f[0]], m.Vertices[f[2]], m.Vertices[f[3]]); err != nil {
				return err
			}
		}
	}
	_, err := fmt.Fprintf(w, "endsolid %s\n", solidName)
	return err
}

// WriteOBJ writes a PanelMesh as a Wavefront OBJ file preserving quads and triangles.
func WriteOBJ(w stdIO.Writer, m *mesh.PanelMesh, groupName string) error {
	if groupName == "" {
		groupName = "aperture_mesh"
	}
	if _, err := fmt.Fprintf(w, "# Aperture OBJ Export (SI meters, CAD frame)\ng %s\n", groupName); err != nil {
		return err
	}
	for _, v := range m.Vertices {
		if _, err := fmt.Fprintf(w, "v %.8g %.8g %.8g\n", v.X, v.Y, v.Z); err != nil {
			return err
		}
	}
	for i, f := range m.Faces {
		if m.FaceIsTri[i] {
			if _, err := fmt.Fprintf(w, "f %d %d %d\n", f[0]+1, f[1]+1, f[2]+1); err != nil {
				return err
			}
		} else {
			if _, err := fmt.Fprintf(w, "f %d %d %d %d\n", f[0]+1, f[1]+1, f[2]+1, f[3]+1); err != nil {
				return err
			}
		}
	}
	return nil
}

// WriteGLTF2 writes a self-contained glTF 2.0 JSON file with embedded base64 position/normal/index buffers.
func WriteGLTF2(w stdIO.Writer, m *mesh.PanelMesh, name string) error {
	if name == "" {
		name = "ApertureAircraft"
	}
	rb := m.ToRenderBuffers()

	var bin bytes.Buffer
	posOff := 0
	for _, v := range rb.Positions {
		_ = binary.Write(&bin, binary.LittleEndian, v)
	}
	posLen := bin.Len() - posOff

	nrmOff := bin.Len()
	for _, v := range rb.Normals {
		_ = binary.Write(&bin, binary.LittleEndian, v)
	}
	nrmLen := bin.Len() - nrmOff

	idxOff := bin.Len()
	for _, idx := range rb.Indices {
		_ = binary.Write(&bin, binary.LittleEndian, idx)
	}
	idxLen := bin.Len() - idxOff

	// Compute bounding box for glTF POSITION accessor min/max requirement.
	bb := math3d.EmptyBBox3()
	for _, v := range m.Vertices {
		bb.Expand(v)
	}

	uri := "data:application/octet-stream;base64," + base64.StdEncoding.EncodeToString(bin.Bytes())
	doc := map[string]any{
		"asset": map[string]any{"version": "2.0", "generator": "Aperture pkg/geom/io"},
		"scene": 0,
		"scenes": []map[string]any{{"nodes": []int{0}}},
		"nodes":  []map[string]any{{"name": name, "mesh": 0}},
		"meshes": []map[string]any{{
			"name": name,
			"primitives": []map[string]any{{
				"attributes": map[string]int{"POSITION": 0, "NORMAL": 1},
				"indices":    2,
				"mode":       4, // TRIANGLES
			}},
		}},
		"buffers": []map[string]any{{"byteLength": bin.Len(), "uri": uri}},
		"bufferViews": []map[string]any{
			{"buffer": 0, "byteOffset": posOff, "byteLength": posLen, "target": 34962},
			{"buffer": 0, "byteOffset": nrmOff, "byteLength": nrmLen, "target": 34962},
			{"buffer": 0, "byteOffset": idxOff, "byteLength": idxLen, "target": 34963},
		},
		"accessors": []map[string]any{
			{
				"bufferView": 0, "componentType": 5126, "count": len(m.Vertices), "type": "VEC3",
				"min": []float64{bb.Min.X, bb.Min.Y, bb.Min.Z},
				"max": []float64{bb.Max.X, bb.Max.Y, bb.Max.Z},
			},
			{"bufferView": 1, "componentType": 5126, "count": len(m.Vertices), "type": "VEC3"},
			{"bufferView": 2, "componentType": 5125, "count": len(rb.Indices), "type": "SCALAR"},
		},
	}
	raw, err := fastjson.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	if _, err := w.Write(raw); err != nil {
		return err
	}
	_, err = w.Write([]byte{'\n'})
	return err
}

// WriteAVL exports an aircraft's lifting surfaces in Mark Drela's AVL (.avl) geometry format.
func WriteAVL(w stdIO.Writer, ac *model.AircraftModel, wings []*component.EvaluatedWing) error {
	if _, err := fmt.Fprintf(w, "%s\n# Mach\n0.0\n# IYsym IZsym Zsym\n0 0 0.0\n# Sref Cref Bref\n%.6f %.6f %.6f\n# Xref Yref Zref\n%.6f %.6f %.6f\n\n",
		ac.Meta.Name, ac.Ref.SRef, ac.Ref.CRef, ac.Ref.BRef, ac.Ref.MRCCAD.X, ac.Ref.MRCCAD.Y, ac.Ref.MRCCAD.Z); err != nil {
		return err
	}
	for _, ew := range wings {
		if _, err := fmt.Fprintf(w, "SURFACE\n%s\n8 1.0 12 1.0\n", ew.Spec.Name); err != nil {
			return err
		}
		if ew.Spec.Symmetric {
			if _, err := fmt.Fprintf(w, "YDUPLICATE\n0.0\n"); err != nil {
				return err
			}
		}
		for _, st := range ew.Stations {
			if _, err := fmt.Fprintf(w, "SECTION\n%.6f %.6f %.6f %.6f %.4f\n",
				st.LE.X, st.LE.Y, st.LE.Z, st.Chord, units.RadToDeg(st.Twist)); err != nil {
				return err
			}
			if ew.Spec.Sections[0].Airfoil.Type == "naca4" && ew.Spec.Sections[0].Airfoil.Code != "" {
				if _, err := fmt.Fprintf(w, "NACA\n%s\n", ew.Spec.Sections[0].Airfoil.Code); err != nil {
					return err
				}
			}
		}
		if _, err := fmt.Fprintln(w); err != nil {
			return err
		}
	}
	return nil
}

func xmlEscape(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

// WriteOpenVSP3 exports a minimal, schema-valid OpenVSP .vsp3 XML geometry tree.
func WriteOpenVSP3(w stdIO.Writer, ac *model.AircraftModel) error {
	if _, err := fmt.Fprintf(w, "<?xml version=\"1.0\"?>\n<Vsp_Geometry>\n  <Version>5</Version>\n  <Vehicle>\n    <Name>%s</Name>\n", xmlEscape(ac.Meta.Name)); err != nil {
		return err
	}
	for _, wing := range ac.Geometry.Wings {
		if _, err := fmt.Fprintf(w, "    <Geom type=\"WING\" id=\"%s\" name=\"%s\" symmetric=\"%t\">\n", xmlEscape(wing.ID), xmlEscape(wing.Name), wing.Symmetric); err != nil {
			return err
		}
		for _, sec := range wing.Sections {
			if _, err := fmt.Fprintf(w, "      <XSec span_y=\"%.6f\" chord=\"%.6f\" sweep_deg=\"%.4f\" dihedral_deg=\"%.4f\" twist_deg=\"%.4f\" airfoil=\"%s\"/>\n",
				sec.SpanY, sec.Chord, units.RadToDeg(sec.SweepRad), units.RadToDeg(sec.Dihedral), units.RadToDeg(sec.TwistRad), xmlEscape(sec.Airfoil.Code)); err != nil {
				return err
			}
		}
		if _, err := fmt.Fprintf(w, "    </Geom>\n"); err != nil {
			return err
		}
	}
	_, err := fmt.Fprintf(w, "  </Vehicle>\n</Vsp_Geometry>\n")
	return err
}

// WriteJSBSimMetrics exports the <metrics> block of a JSBSim FDM XML definition.
func WriteJSBSimMetrics(w stdIO.Writer, ac *model.AircraftModel) error {
	_, err := fmt.Fprintf(w, `<?xml version="1.0"?>
<fdm_config name="%s" version="2.0">
  <metrics>
    <wingarea unit="M2">%.6f</wingarea>
    <wingspan unit="M">%.6f</wingspan>
    <chord unit="M">%.6f</chord>
    <location name="AERORP" unit="M">
      <x>%.6f</x>
      <y>%.6f</y>
      <z>%.6f</z>
    </location>
  </metrics>
</fdm_config>
`, xmlEscape(ac.Meta.Name), ac.Ref.SRef, ac.Ref.BRef, ac.Ref.CRef, ac.Ref.MRCCAD.X, ac.Ref.MRCCAD.Y, ac.Ref.MRCCAD.Z)
	return err
}
