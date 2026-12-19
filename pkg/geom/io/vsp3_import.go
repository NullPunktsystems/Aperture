package io

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	stdIO "io"
	"math"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/safeio"
	"github.com/NullPunktsystems/Gongjang-core/pkg/units"
)

// vsp3Node is a lightweight generic XML node used to parse both OpenVSP v3
// <Parm Name="..." Value="..."/> trees and native OpenVSP <ParamName Value="..."/> trees.
type vsp3Node struct {
	XMLName  xml.Name
	Attrs    []xml.Attr `xml:",any,attr"`
	Text     string     `xml:",chardata"`
	Children []vsp3Node `xml:",any"`
}

func (n *vsp3Node) attr(name string) (string, bool) {
	for _, a := range n.Attrs {
		if strings.EqualFold(a.Name.Local, name) {
			return a.Value, true
		}
	}
	return "", false
}

func (n *vsp3Node) child(name string) *vsp3Node {
	for i := range n.Children {
		if strings.EqualFold(n.Children[i].XMLName.Local, name) {
			return &n.Children[i]
		}
	}
	return nil
}

func (n *vsp3Node) children(name string) []*vsp3Node {
	var out []*vsp3Node
	for i := range n.Children {
		if strings.EqualFold(n.Children[i].XMLName.Local, name) {
			out = append(out, &n.Children[i])
		}
	}
	return out
}

func (n *vsp3Node) collectParms(dst map[string]string) {
	if n == nil {
		return
	}
	if strings.EqualFold(n.XMLName.Local, "Parm") {
		if name, ok := n.attr("Name"); ok {
			if val, ok2 := n.attr("Value"); ok2 {
				dst[name] = val
			}
		}
		return
	}
	if val, ok := n.attr("Value"); ok && len(n.Children) == 0 {
		dst[n.XMLName.Local] = val
	}
	for i := range n.Children {
		n.Children[i].collectParms(dst)
	}
}

func vsp3GetFloat(m map[string]string, keys ...string) (float64, bool, error) {
	for _, k := range keys {
		if raw, ok := m[k]; ok {
			raw = strings.TrimSpace(raw)
			if raw == "" {
				continue
			}
			v, err := strconv.ParseFloat(raw, 64)
			if err != nil || !vsp3Finite(v) {
				return 0, true, fmt.Errorf("geom/io: invalid float parm %q=%q", k, raw)
			}
			return v, true, nil
		}
	}
	return 0, false, nil
}

func vsp3GetInt(m map[string]string, keys ...string) (int, bool, error) {
	for _, k := range keys {
		if raw, ok := m[k]; ok {
			raw = strings.TrimSpace(raw)
			if raw == "" {
				continue
			}
			if v, err := strconv.Atoi(raw); err == nil {
				return v, true, nil
			}
			f, err := strconv.ParseFloat(raw, 64)
			if err != nil || !vsp3Finite(f) {
				return 0, true, fmt.Errorf("geom/io: invalid int parm %q=%q", k, raw)
			}
			return int(math.Round(f)), true, nil
		}
	}
	return 0, false, nil
}

func vsp3GetStr(m map[string]string, keys ...string) string {
	for _, k := range keys {
		if raw, ok := m[k]; ok && strings.TrimSpace(raw) != "" {
			return strings.TrimSpace(raw)
		}
	}
	return ""
}

func vsp3ParseFloatSlice(raw string) ([]float64, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	fields := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ';' || r == ' ' || r == '\t' || r == '\n'
	})
	out := make([]float64, 0, len(fields))
	for _, f := range fields {
		v, err := strconv.ParseFloat(f, 64)
		if err != nil || !vsp3Finite(v) {
			return nil, fmt.Errorf("geom/io: non-finite float list entry %q", f)
		}
		out = append(out, v)
	}
	return out, nil
}

func vsp3DecodeXML(raw []byte) (*vsp3Node, error) {
	dec := xml.NewDecoder(bytes.NewReader(raw))
	for {
		tok, err := dec.Token()
		if err != nil {
			if errors.Is(err, stdIO.EOF) {
				return nil, errors.New("geom/io: empty vsp3 xml document")
			}
			return nil, fmt.Errorf("geom/io: parse vsp3 xml: %w", err)
		}
		if se, ok := tok.(xml.StartElement); ok {
			var root vsp3Node
			if err := dec.DecodeElement(&root, &se); err != nil {
				return nil, fmt.Errorf("geom/io: decode vsp3 xml: %w", err)
			}
			return &root, nil
		}
	}
}

// ImportOpenVSP3 parses a real OpenVSP v3 (.vsp3) XML payload into a finalized
// AircraftModel supporting wings, fuselages, and nacelles/pods.
func ImportOpenVSP3(raw []byte) (*model.AircraftModel, error) {
	if len(raw) == 0 {
		return nil, errors.New("geom/io: empty vsp3 payload")
	}
	if len(raw) > MaxVSP3Bytes {
		return nil, fmt.Errorf("geom/io: vsp3 payload size %d exceeds %d byte limit", len(raw), MaxVSP3Bytes)
	}
	root, err := vsp3DecodeXML(raw)
	if err != nil {
		return nil, err
	}
	if !strings.EqualFold(root.XMLName.Local, "Vsp_Geometry") {
		return nil, fmt.Errorf("geom/io: unexpected root element <%s> (expected <Vsp_Geometry>)", root.XMLName.Local)
	}
	veh := root.child("Vehicle")
	if veh == nil {
		return nil, errors.New("geom/io: missing <Vehicle> element in .vsp3")
	}

	out := &model.AircraftModel{
		Schema: model.SchemaAircraft,
		Meta:   model.AircraftMetadata{ID: "vsp3_import", Name: "OpenVSP Aircraft"},
	}

	if pc := veh.child("ParmContainer"); pc != nil {
		if idNode := pc.child("ID"); idNode != nil && strings.TrimSpace(idNode.Text) != "" {
			out.Meta.ID = strings.TrimSpace(idNode.Text)
		}
		if nameNode := pc.child("Name"); nameNode != nil && strings.TrimSpace(nameNode.Text) != "" {
			out.Meta.Name = strings.TrimSpace(nameNode.Text)
		}
		refParms := make(map[string]string)
		if design := pc.child("Design"); design != nil {
			design.collectParms(refParms)
		}
		if v, ok, err := vsp3GetFloat(refParms, "SRef", "SRef_m2"); err != nil {
			return nil, err
		} else if ok {
			out.Ref.SRef = v
		}
		if v, ok, err := vsp3GetFloat(refParms, "BRef", "BRef_m"); err != nil {
			return nil, err
		} else if ok {
			out.Ref.BRef = v
		}
		if v, ok, err := vsp3GetFloat(refParms, "CRef", "CRef_m"); err != nil {
			return nil, err
		} else if ok {
			out.Ref.CRef = v
		}
		if v, ok, err := vsp3GetFloat(refParms, "MRC_X"); err != nil {
			return nil, err
		} else if ok {
			out.Ref.MRCCAD.X = v
		}
		if v, ok, err := vsp3GetFloat(refParms, "MRC_Y"); err != nil {
			return nil, err
		} else if ok {
			out.Ref.MRCCAD.Y = v
		}
		if v, ok, err := vsp3GetFloat(refParms, "MRC_Z"); err != nil {
			return nil, err
		} else if ok {
			out.Ref.MRCCAD.Z = v
		}
	}

	for idx, g := range veh.children("Geom") {
		if err := importVSP3Geom(out, g, idx); err != nil {
			return nil, err
		}
	}

	if out.Ref.SRef <= 0 || out.Ref.BRef <= 0 || out.Ref.CRef <= 0 {
		recomputeVSP3Reference(out)
	}
	if err := out.Finalize(); err != nil {
		return nil, fmt.Errorf("geom/io: finalize imported vsp3 aircraft: %w", err)
	}
	return out, nil
}

func importVSP3Geom(out *model.AircraftModel, g *vsp3Node, idx int) error {
	pc := g.child("ParmContainer")
	id := fmt.Sprintf("geom_%d", idx+1)
	name := id
	xformParms := make(map[string]string)
	metaParms := make(map[string]string)
	if pc != nil {
		if n := pc.child("ID"); n != nil && strings.TrimSpace(n.Text) != "" {
			id = strings.TrimSpace(n.Text)
		}
		if n := pc.child("Name"); n != nil && strings.TrimSpace(n.Text) != "" {
			name = strings.TrimSpace(n.Text)
		}
		if xf := pc.child("XForm"); xf != nil {
			xf.collectParms(xformParms)
		}
		for _, grpName := range []string{"Design", "WingGeom", "FuselageGeom", "PodGeom"} {
			if grp := pc.child(grpName); grp != nil {
				grp.collectParms(metaParms)
			}
		}
	}

	origin := math3d.Vec3{}
	rot := math3d.Vec3{}
	for _, pair := range []struct {
		dst *float64
		k   string
	}{
		{&origin.X, "X_Location"},
		{&origin.Y, "Y_Location"},
		{&origin.Z, "Z_Location"},
		{&rot.X, "X_Rotation"},
		{&rot.Y, "Y_Rotation"},
		{&rot.Z, "Z_Rotation"},
	} {
		v, ok, err := vsp3GetFloat(xformParms, pair.k)
		if err != nil {
			return err
		}
		if ok {
			*pair.dst = v
		}
	}
	symFlag, hasSym, err := vsp3GetInt(xformParms, "Sym_Planar_Flag")
	if err != nil {
		return err
	}
	symmetric := symFlag == 2
	rotorN, _, err := vsp3GetInt(xformParms, "Sym_Rotor_N")
	if err != nil {
		return err
	}

	typeName := ""
	if gb := g.child("GeomBase"); gb != nil {
		if tn := gb.child("TypeName"); tn != nil {
			typeName = strings.TrimSpace(tn.Text)
		}
	}
	if typeName == "" {
		switch {
		case g.child("WingGeom") != nil:
			typeName = "Wing"
		case g.child("FuselageGeom") != nil:
			typeName = "Fuselage"
		case g.child("PodGeom") != nil:
			typeName = "Pod"
		}
	}

	switch strings.ToLower(typeName) {
	case "wing":
		if !hasSym {
			symmetric = true
		}
		return importVSP3Wing(out, g, id, name, origin, rot, symmetric, rotorN, metaParms)
	case "fuselage":
		return importVSP3Fuselage(out, g, id, name, origin, rot, symmetric, metaParms)
	case "pod":
		return importVSP3Pod(out, g, id, name, origin, rot, symmetric, metaParms)
	default:
		return nil
	}
}

func importVSP3Wing(out *model.AircraftModel, g *vsp3Node, id, name string, origin, rot math3d.Vec3, symmetric bool, rotorN int, metaParms map[string]string) error {
	wg := g.child("WingGeom")
	if wg == nil {
		return nil
	}
	surf := wg.child("XSecSurf")
	if surf == nil {
		return nil
	}
	xsecs := surf.children("XSec")
	if len(xsecs) == 0 {
		return nil
	}

	role := vsp3GetStr(metaParms, "Role")
	if role == "" {
		role = "main_wing"
	}
	incDeg, _, err := vsp3GetFloat(metaParms, "Incidence")
	if err != nil {
		return err
	}
	radialCount, _, err := vsp3GetInt(metaParms, "RadialCount")
	if err != nil {
		return err
	}
	if radialCount == 0 && rotorN >= 2 {
		radialCount = rotorN
	}

	sections := make([]model.WingSection, 0, len(xsecs))
	cumSpan := 0.0
	for i, xs := range xsecs {
		secParms := make(map[string]string)
		if spc := xs.child("ParmContainer"); spc != nil {
			spc.collectParms(secParms)
		}
		xs.collectParms(secParms)

		curveParms := make(map[string]string)
		if curve := xs.child("XSecCurve"); curve != nil {
			curve.collectParms(curveParms)
		}

		spanY, hasSpanY, err := vsp3GetFloat(secParms, "SpanY")
		if err != nil {
			return err
		}
		segSpan, hasSpan, err := vsp3GetFloat(secParms, "Span")
		if err != nil {
			return err
		}
		if hasSpanY {
			cumSpan = spanY
		} else if i > 0 && hasSpan {
			cumSpan += segSpan
			spanY = cumSpan
		} else if i == 0 {
			spanY = 0
		}

		chord, hasChord, err := vsp3GetFloat(secParms, "Chord", "Tip_Chord", "Root_Chord")
		if err != nil {
			return err
		}
		if !hasChord || chord <= 0 {
			chord = 1.0
		}
		// Handle OpenVSP multi-segment XSec where XSec[0] holds segment 0's Root_Chord and Tip_Chord.
		if i == 0 && !hasSpanY {
			if rc, okRC, errRC := vsp3GetFloat(secParms, "Root_Chord"); errRC != nil {
				return errRC
			} else if okRC && rc > 0 {
				chord = rc
			}
		}

		sweepDeg, _, err := vsp3GetFloat(secParms, "Sweep")
		if err != nil {
			return err
		}
		sweepFrac, hasSF, err := vsp3GetFloat(secParms, "Sweep_Location")
		if err != nil {
			return err
		}
		if !hasSF {
			sweepFrac = 0.25
		}
		dihedralDeg, _, err := vsp3GetFloat(secParms, "Dihedral")
		if err != nil {
			return err
		}
		twistDeg, _, err := vsp3GetFloat(secParms, "Twist")
		if err != nil {
			return err
		}

		af, err := parseVSP3Airfoil(curveParms)
		if err != nil {
			return err
		}

		sections = append(sections, model.WingSection{
			SpanY:     spanY,
			Chord:     chord,
			SweepRad:  units.DegToRad(sweepDeg),
			SweepFrac: sweepFrac,
			Dihedral:  units.DegToRad(dihedralDeg),
			TwistRad:  units.DegToRad(twistDeg),
			Airfoil:   af,
		})
	}

	out.Geometry.Wings = append(out.Geometry.Wings, model.WingSpec{
		ID:          id,
		Name:        name,
		Role:        role,
		Symmetric:   symmetric,
		RadialCount: radialCount,
		Incidence:   units.DegToRad(incDeg),
		OriginCAD:   origin,
		RotationDeg: rot,
		Sections:    sections,
	})
	return nil
}

func parseVSP3Airfoil(parms map[string]string) (model.AirfoilSpec, error) {
	af := model.AirfoilSpec{
		Type:    vsp3GetStr(parms, "Airfoil_Type"),
		Code:    vsp3GetStr(parms, "Airfoil_Code"),
		FileRef: vsp3GetStr(parms, "FileRef"),
	}
	if te, ok, err := vsp3GetFloat(parms, "TEGap"); err != nil {
		return af, err
	} else if ok {
		af.TEGap = te
	}
	if upRaw := vsp3GetStr(parms, "UpperCST"); upRaw != "" {
		up, err := vsp3ParseFloatSlice(upRaw)
		if err != nil {
			return af, err
		}
		af.UpperCST = up
	}
	if loRaw := vsp3GetStr(parms, "LowerCST"); loRaw != "" {
		lo, err := vsp3ParseFloatSlice(loRaw)
		if err != nil {
			return af, err
		}
		af.LowerCST = lo
	}
	if ptsRaw := vsp3GetStr(parms, "Points"); ptsRaw != "" && af.Type == "" {
		af.Type = "selig"
		if af.Code == "" {
			af.Code = "vsp3_points"
		}
		if tc, ok := estimateAirfoilTCFromPoints(ptsRaw); ok {
			af.ThickMax = tc
		}
	}

	if af.Type == "" {
		switch strings.ToUpper(vsp3GetStr(parms, "Type")) {
		case "CST_AIRFOIL":
			af.Type = "cst"
		case "FIVE_DIGIT":
			af.Type = "naca5"
		case "SIX_SERIES":
			af.Type = "naca6"
		case "BICONVEX":
			af.Type = "biconvex"
		case "WEDGE":
			af.Type = "diamond"
		case "FILE_AIRFOIL":
			af.Type = "selig"
		default:
			af.Type = "naca4"
		}
	}
	if af.Type == "naca4" && af.Code == "" {
		cam, _, err := vsp3GetFloat(parms, "Camber")
		if err != nil {
			return af, err
		}
		cloc, _, err := vsp3GetFloat(parms, "CamberLoc")
		if err != nil {
			return af, err
		}
		tc, hasTC, err := vsp3GetFloat(parms, "ThickChord")
		if err != nil {
			return af, err
		}
		if !hasTC || tc <= 0 {
			tc = 0.12
		}
		mDigit := int(math.Round(math.Max(0, math.Min(9, cam*100.0))))
		pDigit := int(math.Round(math.Max(0, math.Min(9, cloc*10.0))))
		tDigits := int(math.Round(math.Max(1, math.Min(40, tc*100.0))))
		af.Code = fmt.Sprintf("%d%d%02d", mDigit, pDigit, tDigits)
	}
	if af.ThickMax == 0 {
		if tc, ok, err := vsp3GetFloat(parms, "ThickChord"); err != nil {
			return af, err
		} else if ok && (af.Type == "biconvex" || af.Type == "diamond") {
			af.ThickMax = tc
		}
	}
	return af, nil
}

func estimateAirfoilTCFromPoints(raw string) (float64, bool) {
	pairs := strings.Split(raw, ";")
	minY, maxY := math.Inf(1), math.Inf(-1)
	count := 0
	for _, pair := range pairs {
		xy := strings.Split(strings.TrimSpace(pair), ",")
		if len(xy) < 2 {
			continue
		}
		y, err := strconv.ParseFloat(strings.TrimSpace(xy[1]), 64)
		if err != nil || !vsp3Finite(y) {
			continue
		}
		if y < minY {
			minY = y
		}
		if y > maxY {
			maxY = y
		}
		count++
	}
	if count < 3 || maxY <= minY {
		return 0, false
	}
	return maxY - minY, true
}

func importVSP3Fuselage(out *model.AircraftModel, g *vsp3Node, id, name string, origin, rot math3d.Vec3, symmetric bool, metaParms map[string]string) error {
	fg := g.child("FuselageGeom")
	if fg == nil {
		return nil
	}
	surf := fg.child("XSecSurf")
	if surf == nil {
		return nil
	}
	xsecs := surf.children("XSec")
	if len(xsecs) == 0 {
		return nil
	}

	fuseLen, _, err := vsp3GetFloat(metaParms, "Length")
	if err != nil {
		return err
	}
	if fuseLen <= 0 {
		fuseLen = 1.0
	}
	role := vsp3GetStr(metaParms, "Role")
	if role == "" {
		role = "fuselage"
	}
	openNose, _, err := vsp3GetInt(metaParms, "OpenNose")
	if err != nil {
		return err
	}
	openAft, _, err := vsp3GetInt(metaParms, "OpenAft")
	if err != nil {
		return err
	}
	shellT, _, err := vsp3GetFloat(metaParms, "ShellThicknessM")
	if err != nil {
		return err
	}

	sections := make([]model.FuselageSection, 0, len(xsecs))
	for _, xs := range xsecs {
		secParms := make(map[string]string)
		if spc := xs.child("ParmContainer"); spc != nil {
			spc.collectParms(secParms)
		}
		curveParms := make(map[string]string)
		if curve := xs.child("XSecCurve"); curve != nil {
			curve.collectParms(curveParms)
		}

		stationX, hasSX, err := vsp3GetFloat(secParms, "StationX")
		if err != nil {
			return err
		}
		if !hasSX {
			if xPct, okXP, errXP := vsp3GetFloat(secParms, "XLocPercent"); errXP != nil {
				return errXP
			} else if okXP {
				stationX = xPct * fuseLen
			}
		}
		centerZ, hasCZ, err := vsp3GetFloat(secParms, "CenterZ")
		if err != nil {
			return err
		}
		if !hasCZ {
			if zPct, okZP, errZP := vsp3GetFloat(secParms, "ZLocPercent"); errZP != nil {
				return errZP
			} else if okZP {
				centerZ = zPct * fuseLen
			}
		}
		offsetY, _, err := vsp3GetFloat(secParms, "OffsetY")
		if err != nil {
			return err
		}
		width, hasW, err := vsp3GetFloat(curveParms, "Width", "Ellipse_Width", "Diameter")
		if err != nil {
			return err
		}
		height, hasH, err := vsp3GetFloat(curveParms, "Height", "Ellipse_Height", "Diameter")
		if err != nil {
			return err
		}
		if hasW && !hasH {
			height = width
		} else if hasH && !hasW {
			width = height
		}
		expTop, _, err := vsp3GetFloat(curveParms, "ExpTop")
		if err != nil {
			return err
		}
		expBot, _, err := vsp3GetFloat(curveParms, "ExpBot")
		if err != nil {
			return err
		}
		rotDeg, _, err := vsp3GetFloat(curveParms, "RotateDeg")
		if err != nil {
			return err
		}
		shape := vsp3GetStr(curveParms, "Shape")
		if shape == "" {
			if width <= 1e-4 && height <= 1e-4 {
				shape = "point"
			} else {
				shape = "ellipse"
			}
		}
		sections = append(sections, model.FuselageSection{
			StationX:  stationX,
			CenterZ:   centerZ,
			OffsetY:   offsetY,
			Width:     width,
			Height:    height,
			Shape:     shape,
			ExpTop:    expTop,
			ExpBot:    expBot,
			RotateDeg: rotDeg,
		})
	}

	out.Geometry.Fuselages = append(out.Geometry.Fuselages, model.FuselageSpec{
		ID:              id,
		Name:            name,
		Role:            role,
		Symmetric:       symmetric,
		OriginCAD:       origin,
		RotationDeg:     rot,
		Sections:        sections,
		OpenNose:        openNose != 0,
		OpenAft:         openAft != 0,
		FrontCapType:    vsp3GetStr(metaParms, "FrontCapType"),
		RearCapType:     vsp3GetStr(metaParms, "RearCapType"),
		ShellThicknessM: shellT,
	})
	return nil
}

func importVSP3Pod(out *model.AircraftModel, g *vsp3Node, id, name string, origin, rot math3d.Vec3, symmetric bool, metaParms map[string]string) error {
	parms := make(map[string]string, len(metaParms))
	for k, v := range metaParms {
		parms[k] = v
	}
	if pg := g.child("PodGeom"); pg != nil {
		pg.collectParms(parms)
	}
	length, _, err := vsp3GetFloat(parms, "Length")
	if err != nil {
		return err
	}
	dia, hasDia, err := vsp3GetFloat(parms, "Diameter", "MaxDia")
	if err != nil {
		return err
	}
	if !hasDia || dia <= 0 {
		if fr, okFR, errFR := vsp3GetFloat(parms, "FineRatio"); errFR != nil {
			return errFR
		} else if okFR && fr > 0 && length > 0 {
			dia = length / fr
		}
	}
	inletDia, _, err := vsp3GetFloat(parms, "InletDia")
	if err != nil {
		return err
	}
	exitDia, _, err := vsp3GetFloat(parms, "ExitDia")
	if err != nil {
		return err
	}
	shellT, _, err := vsp3GetFloat(parms, "ShellThicknessM")
	if err != nil {
		return err
	}
	out.Geometry.Nacelles = append(out.Geometry.Nacelles, model.NacelleSpec{
		ID:              id,
		Name:            name,
		OriginCAD:       origin,
		RotationDeg:     rot,
		Length:          length,
		InletDia:        inletDia,
		MaxDia:          dia,
		ExitDia:         exitDia,
		InletType:       vsp3GetStr(parms, "InletType"),
		NozzleType:      vsp3GetStr(parms, "NozzleType"),
		Symmetric:       symmetric,
		ShellThicknessM: shellT,
	})
	return nil
}

func recomputeVSP3Reference(out *model.AircraftModel) {
	var bestWing *model.WingSpec
	for i := range out.Geometry.Wings {
		w := &out.Geometry.Wings[i]
		if len(w.Sections) < 2 {
			continue
		}
		if w.Role == "main_wing" {
			bestWing = w
			break
		}
		if bestWing == nil {
			bestWing = w
		}
	}
	if bestWing == nil {
		return
	}
	var halfArea, macNum, xMacNum float64
	maxY := 0.0
	for i := 1; i < len(bestWing.Sections); i++ {
		s0, s1 := bestWing.Sections[i-1], bestWing.Sections[i]
		dy := math.Abs(s1.SpanY - s0.SpanY)
		c0, c1 := s0.Chord, s1.Chord
		segA := 0.5 * (c0 + c1) * dy
		halfArea += segA
		macNum += (c0*c0 + c0*c1 + c1*c1) / 3.0 * dy
		xMacNum += segA * (bestWing.OriginCAD.X + 0.25*0.5*(c0+c1))
		if math.Abs(s1.SpanY) > maxY {
			maxY = math.Abs(s1.SpanY)
		}
	}
	mult := 1.0
	if bestWing.Symmetric {
		mult = 2.0
	}
	if out.Ref.SRef <= 0 && halfArea > 0 {
		out.Ref.SRef = halfArea * mult
	}
	if out.Ref.BRef <= 0 && maxY > 0 {
		out.Ref.BRef = maxY * mult
	}
	if out.Ref.CRef <= 0 && halfArea > 0 {
		out.Ref.CRef = macNum / halfArea
	}
	if halfArea > 0 && out.Ref.MRCCAD == (math3d.Vec3{}) {
		out.Ref.MRCCAD = math3d.Vec3{X: xMacNum / halfArea, Y: 0, Z: bestWing.OriginCAD.Z}
	}
}

// ImportOpenVSP3File safely reads and parses a local .vsp3 file with path
// traversal, symlink, and 16 MiB size caps.
func ImportOpenVSP3File(path string) (*model.AircraftModel, error) {
	if err := safeio.ValidateSafePath(path); err != nil {
		return nil, fmt.Errorf("geom/io: invalid vsp3 path: %w", err)
	}
	clean := filepath.Clean(strings.TrimSpace(path))
	ext := strings.ToLower(filepath.Ext(clean))
	if ext != ".vsp3" && ext != ".xml" {
		return nil, fmt.Errorf("geom/io: unsupported extension %q (expected .vsp3)", ext)
	}
	if err := safeio.RejectSymlinkAncestors(clean); err != nil {
		return nil, fmt.Errorf("geom/io: symlink ancestor rejected: %w", err)
	}
	raw, err := safeio.ReadFileBounded(clean, MaxVSP3Bytes)
	if err != nil {
		return nil, fmt.Errorf("geom/io: read vsp3 file %q: %w", clean, err)
	}
	return ImportOpenVSP3(raw)
}
