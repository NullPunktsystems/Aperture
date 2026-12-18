package nesting

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"fmt"
	"sort"
	"strconv"
	"time"

	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/safeio"
)

var fixed3MFEpoch = time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)

// ExportShellBinarySTL validates watertight manifoldness and writes a binary STL
// mesh in millimeter units.
func ExportShellBinarySTL(headerLabel string, tris []TriangleMM) ([]byte, error) {
	if _, err := ValidateWatertightMesh(tris); err != nil {
		return nil, err
	}
	clean := sanitizeDXFText(headerLabel)
	if clean == "" {
		clean = "Aperture LW-PLA Thin-Wall Shell (mm)"
	}
	// Binary STL header must not start with "solid " so slicers do not confuse it with ASCII STL.
	if len(clean) >= 5 && (clean[:5] == "solid" || clean[:5] == "SOLID") {
		clean = "Aperture_" + clean
	}
	header := make([]byte, 80)
	copy(header, clean)

	var b bytes.Buffer
	b.Grow(84 + 50*len(tris))
	b.Write(header)
	_ = binary.Write(&b, binary.LittleEndian, uint32(len(tris)))

	for _, tr := range tris {
		n := tr.N
		if n.Norm() < 1e-12 {
			n = tr.B.Sub(tr.A).Cross(tr.C.Sub(tr.A)).Normalized()
		}
		for _, v := range [4]math3d.Vec3{n, tr.A, tr.B, tr.C} {
			_ = binary.Write(&b, binary.LittleEndian, float32(v.X))
			_ = binary.Write(&b, binary.LittleEndian, float32(v.Y))
			_ = binary.Write(&b, binary.LittleEndian, float32(v.Z))
		}
		_ = binary.Write(&b, binary.LittleEndian, uint16(0))
	}
	return b.Bytes(), nil
}

// ExportShellASCIISTL validates watertight manifoldness and writes an ASCII STL
// solid in millimeter units.
func ExportShellASCIISTL(solidName string, tris []TriangleMM) ([]byte, error) {
	if _, err := ValidateWatertightMesh(tris); err != nil {
		return nil, err
	}
	name := sanitizeDXFText(solidName)
	if name == "" {
		name = "aperture_shell"
	}
	var b bytes.Buffer
	fmt.Fprintf(&b, "solid %s\n", name)
	for _, tr := range tris {
		n := tr.N
		if n.Norm() < 1e-12 {
			n = tr.B.Sub(tr.A).Cross(tr.C.Sub(tr.A)).Normalized()
		}
		fmt.Fprintf(&b, "  facet normal %.6e %.6e %.6e\n    outer loop\n", n.X, n.Y, n.Z)
		fmt.Fprintf(&b, "      vertex %.6e %.6e %.6e\n", tr.A.X, tr.A.Y, tr.A.Z)
		fmt.Fprintf(&b, "      vertex %.6e %.6e %.6e\n", tr.B.X, tr.B.Y, tr.B.Z)
		fmt.Fprintf(&b, "      vertex %.6e %.6e %.6e\n", tr.C.X, tr.C.Y, tr.C.Z)
		b.WriteString("    endloop\n  endfacet\n")
	}
	fmt.Fprintf(&b, "endsolid %s\n", name)
	return b.Bytes(), nil
}

// ExportShell3MF validates watertight manifoldness of every section in sections
// and packages them into a pure-Go OPC .3mf archive with deduplicated indexed
// millimeter vertices in 3D/3dmodel.model, [Content_Types].xml, and _rels/.rels.
func ExportShell3MF(title string, sections []ShellSectionMesh, metadata map[string]string) ([]byte, error) {
	if len(sections) == 0 {
		return nil, fmt.Errorf("%w: no shell sections to export", ErrInvalidShellSpec)
	}
	for i := range sections {
		if _, err := ValidateWatertightMesh(sections[i].Triangles); err != nil {
			return nil, fmt.Errorf("3mf object %d (%s): %w", i+1, sections[i].Name, err)
		}
	}

	if title == "" {
		title = "Aperture LW-PLA Airframe Shell"
	}

	totalTris := 0
	for i := range sections {
		totalTris += len(sections[i].Triangles)
	}
	var modelXML bytes.Buffer
	modelXML.Grow(totalTris*110 + 1024)
	modelXML.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	modelXML.WriteString(`<model unit="millimeter" xml:lang="en-US" xmlns="http://schemas.microsoft.com/3dmanufacturing/core/2015/02">` + "\n")
	fmt.Fprintf(&modelXML, `  <metadata name="Title">%s</metadata>`+"\n", xmlEscape(title))
	fmt.Fprintf(&modelXML, `  <metadata name="Application">Aperture</metadata>`+"\n")

	metaKeys := make([]string, 0, len(metadata))
	for k := range metadata {
		metaKeys = append(metaKeys, k)
	}
	sort.Strings(metaKeys)
	for _, k := range metaKeys {
		fmt.Fprintf(&modelXML, `  <metadata name="%s">%s</metadata>`+"\n", xmlEscape(k), xmlEscape(metadata[k]))
	}

	modelXML.WriteString("  <resources>\n")
	for idx, sec := range sections {
		objID := idx + 1
		objName := sec.Name
		if objName == "" {
			objName = fmt.Sprintf("section_%02d", objID)
		}
		verts, idxTris := indexDeduplicatedTriangles(sec.Triangles)
		fmt.Fprintf(&modelXML, `    <object id="%d" name="%s" type="model">`+"\n      <mesh>\n        <vertices>\n",
			objID, xmlEscape(objName))
		lineBuf := make([]byte, 0, 96)
		for _, v := range verts {
			lineBuf = append(lineBuf[:0], `          <vertex x="`...)
			lineBuf = strconv.AppendFloat(lineBuf, v.X, 'f', 4, 64)
			lineBuf = append(lineBuf, `" y="`...)
			lineBuf = strconv.AppendFloat(lineBuf, v.Y, 'f', 4, 64)
			lineBuf = append(lineBuf, `" z="`...)
			lineBuf = strconv.AppendFloat(lineBuf, v.Z, 'f', 4, 64)
			lineBuf = append(lineBuf, `"/>`+"\n"...)
			modelXML.Write(lineBuf)
		}
		modelXML.WriteString("        </vertices>\n        <triangles>\n")
		for _, ft := range idxTris {
			lineBuf = append(lineBuf[:0], `          <triangle v1="`...)
			lineBuf = strconv.AppendInt(lineBuf, int64(ft[0]), 10)
			lineBuf = append(lineBuf, `" v2="`...)
			lineBuf = strconv.AppendInt(lineBuf, int64(ft[1]), 10)
			lineBuf = append(lineBuf, `" v3="`...)
			lineBuf = strconv.AppendInt(lineBuf, int64(ft[2]), 10)
			lineBuf = append(lineBuf, `"/>`+"\n"...)
			modelXML.Write(lineBuf)
		}
		modelXML.WriteString("        </triangles>\n      </mesh>\n    </object>\n")
	}
	modelXML.WriteString("  </resources>\n  <build>\n")
	for idx := range sections {
		fmt.Fprintf(&modelXML, `    <item objectid="%d"/>`+"\n", idx+1)
	}
	modelXML.WriteString("  </build>\n</model>\n")

	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	addEntry := func(name string, payload []byte) error {
		hdr := &zip.FileHeader{
			Name:     name,
			Method:   zip.Deflate,
			Modified: fixed3MFEpoch,
		}
		hdr.SetMode(0o644)
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			return err
		}
		_, err = w.Write(payload)
		return err
	}

	const contentTypesXML = `<?xml version="1.0" encoding="UTF-8"?>` +
		`<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">` +
		`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>` +
		`<Default Extension="model" ContentType="application/vnd.ms-package.3dmanufacturing-3dmodel+xml"/>` +
		`</Types>`
	const relsXML = `<?xml version="1.0" encoding="UTF-8"?>` +
		`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
		`<Relationship Target="/3D/3dmodel.model" Id="rel0" Type="http://schemas.microsoft.com/3dmanufacturing/2013/01/3dmodel"/>` +
		`</Relationships>`

	if err := addEntry("[Content_Types].xml", []byte(contentTypesXML)); err != nil {
		_ = zw.Close()
		return nil, err
	}
	if err := addEntry("_rels/.rels", []byte(relsXML)); err != nil {
		_ = zw.Close()
		return nil, err
	}
	if err := addEntry("3D/3dmodel.model", modelXML.Bytes()); err != nil {
		_ = zw.Close()
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return zipBuf.Bytes(), nil
}

func indexDeduplicatedTriangles(tris []TriangleMM) ([]math3d.Vec3, [][3]int) {
	vertMap := make(map[qVert]int, len(tris)/2)
	verts := make([]math3d.Vec3, 0, len(tris)/2)
	outTris := make([][3]int, 0, len(tris))

	lookup := func(v math3d.Vec3) int {
		q := quantizeVert(v)
		if idx, ok := vertMap[q]; ok {
			return idx
		}
		idx := len(verts)
		vertMap[q] = idx
		verts = append(verts, v)
		return idx
	}
	for _, tr := range tris {
		outTris = append(outTris, [3]int{
			lookup(tr.A),
			lookup(tr.B),
			lookup(tr.C),
		})
	}
	return verts, outTris
}

// WriteShellBinarySTL writes a binary STL file atomically after safeio path validation.
func WriteShellBinarySTL(outPath, headerLabel string, tris []TriangleMM) error {
	if err := validateSafeOutputPath(outPath); err != nil {
		return err
	}
	data, err := ExportShellBinarySTL(headerLabel, tris)
	if err != nil {
		return err
	}
	return safeio.WriteFileAtomic(outPath, data, 0o644)
}

// WriteShell3MF writes a 3MF slicer package atomically after safeio path validation.
func WriteShell3MF(outPath, title string, sections []ShellSectionMesh, metadata map[string]string) error {
	if err := validateSafeOutputPath(outPath); err != nil {
		return err
	}
	data, err := ExportShell3MF(title, sections, metadata)
	if err != nil {
		return err
	}
	return safeio.WriteFileAtomic(outPath, data, 0o644)
}
