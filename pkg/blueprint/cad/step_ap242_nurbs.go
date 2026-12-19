package cad

import (
	"bytes"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/livery"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/cadexport"
	"github.com/NullPunktsystems/Gongjang-core/pkg/compute"
	"github.com/NullPunktsystems/Gongjang-core/pkg/geom/loft"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// STEPExportOptions configures extended STEP AP242 export with multi-segment
// true-airfoil NURBS patches, optional control-surface cutouts, and placed
// LiveHardware B-Rep solids.
type STEPExportOptions struct {
	PMI                   STEPPMIOptions
	IncludeNURBSPatches   bool
	IncludeControlCutouts bool
	Hardware              *hardware.HardwareLayout
	Livery                *livery.LiverySpec
}

const (
	nurbsChordSamples = 13 // degree-3 B-spline control points per airfoil surface (upper/lower)
	nurbsWingSamples  = 41 // chordwise airfoil samples per station
)

// ExportSTEPAP242Extended writes an ISO 10303-21 / STEP AP242 Ed.3 assembly
// containing watertight B-Rep solids, optional placed LiveHardware solids,
// multi-segment true-airfoil NURBS surface patches, and optional control-surface
// cutout partitions.
func ExportSTEPAP242Extended(m *model.AircraftModel, opts STEPExportOptions) ([]byte, error) {
	if m == nil {
		return nil, fmt.Errorf("cad: nil AircraftModel")
	}
	if err := evalgate.CheckSTEPOrDXFExport(m); err != nil {
		return nil, err
	}

	asm := aircraftToCADAssemblyWithAppearance(m, opts.PMI, opts.Livery)
	if opts.Hardware != nil && len(opts.Hardware.Items) > 0 {
		asm.Parts = append(asm.Parts, hardwareLayoutToCADParts(opts.Hardware, m.Structure.MaterialSpec)...)
	}

	var (
		raw        []byte
		exportErr  error
		patches    []cadexport.NURBSSurface
		wingDoneCh chan struct{}
	)
	wantAppendedNURBS := (opts.IncludeNURBSPatches || opts.IncludeControlCutouts) &&
		(opts.PMI.Mode != cadexport.NURBSPatches || opts.IncludeControlCutouts)
	if wantAppendedNURBS && len(m.Geometry.Wings) > 0 {
		wingDoneCh = make(chan struct{})
		go func() {
			defer close(wingDoneCh)
			perWing := make([][]cadexport.NURBSSurface, len(m.Geometry.Wings))
			compute.RunIndexedParallel(len(m.Geometry.Wings), 0, func(i int) {
				w := m.Geometry.Wings[i]
				if len(w.Sections) < 2 {
					return
				}
				if wp, err := BuildWingMultiSegmentNURBSPatches(w, m.Geometry.Controls, opts.IncludeControlCutouts); err == nil {
					perWing[i] = wp
				}
			})
			total := 0
			for _, wp := range perWing {
				total += len(wp)
			}
			patches = make([]cadexport.NURBSSurface, 0, total)
			for _, wp := range perWing {
				patches = append(patches, wp...)
			}
		}()
	}

	raw, exportErr = cadexport.ExportSTEPAP242(asm, opts.PMI)
	if wingDoneCh != nil {
		<-wingDoneCh
	}
	if exportErr != nil {
		return nil, exportErr
	}

	if len(patches) > 0 {
		var err error
		raw, err = appendNURBSSurfacesToSTEP(raw, m.Meta.ID, patches)
		if err != nil {
			return nil, err
		}
	}

	return evalgate.WatermarkSTEP(raw), nil
}

// hardwareLayoutToCADParts converts placed LiveHardware items into watertight
// millimeter AssemblyPart solids for STEP AP242 export.
func hardwareLayoutToCADParts(layout *hardware.HardwareLayout, defaultMat string) []cadexport.AssemblyPart {
	hwMeshes := hardware.BuildHardwareMeshes(layout, nil)
	if len(hwMeshes) == 0 {
		return nil
	}
	if strings.TrimSpace(defaultMat) == "" {
		defaultMat = "AL 7075-T651"
	}
	seenID := make(map[string]int, len(hwMeshes))
	parts := make([]cadexport.AssemblyPart, 0, len(hwMeshes))
	for i, hm := range hwMeshes {
		if hm.Mesh == nil || len(hm.Mesh.Faces) == 0 {
			continue
		}
		tris := panelMeshToMMTriangles(hm.Mesh)
		if len(tris) == 0 {
			continue
		}
		baseID := strings.TrimSpace(hm.ItemID)
		if baseID == "" {
			baseID = fmt.Sprintf("item_%02d", i+1)
		}
		seenID[baseID]++
		partID := "hw_" + baseID
		partName := strings.TrimSpace(hm.Name)
		if partName == "" {
			partName = baseID
		}
		if seenID[baseID] > 1 {
			partID = fmt.Sprintf("hw_%s_port", baseID)
			partName = partName + " (Port)"
		}
		parts = append(parts, cadexport.AssemblyPart{
			ID:           partID,
			Name:         partName,
			Description:  "LiveHardware " + hm.Role,
			MaterialSpec: defaultMat,
			Triangles:    tris,
		})
	}
	return parts
}

type spanInterval struct {
	eta0, eta1     float64
	controlID      string
	hingeFracStart float64
	hingeFracEnd   float64
}

// BuildWingMultiSegmentNURBSPatches builds degree-(1,3) true-airfoil NURBS
// surface patches (in millimeters) for every spanwise wing segment, including
// mirrored port or radial-fin copies. When withCutouts is true, segments
// overlapped by model.ControlSurfaceSpec entries are partitioned at [EtaIn,
// EtaOut] and split chordwise along the hinge line into fixed-wingbox and
// control-surface patches.
func BuildWingMultiSegmentNURBSPatches(w model.WingSpec, controls []model.ControlSurfaceSpec, withCutouts bool) ([]cadexport.NURBSSurface, error) {
	if len(w.Sections) < 2 {
		return nil, fmt.Errorf("cad: wing %q needs >= 2 sections", w.ID)
	}
	ew, err := component.EvaluateWing(w, nurbsWingSamples)
	if err != nil {
		return nil, err
	}
	if len(ew.Stations) < 2 {
		return nil, fmt.Errorf("cad: wing %q evaluated < 2 stations", w.ID)
	}

	wingID := strings.TrimSpace(w.ID)
	if wingID == "" {
		wingID = "wing"
	}

	var wingCtrls []model.ControlSurfaceSpec
	if withCutouts {
		for _, cs := range controls {
			if strings.EqualFold(strings.TrimSpace(cs.ParentID), wingID) {
				if isFiniteFloat(cs.EtaIn) && isFiniteFloat(cs.EtaOut) && cs.EtaOut > cs.EtaIn+1e-4 {
					wingCtrls = append(wingCtrls, cs)
				}
			}
		}
	}

	rootY := ew.Stations[0].SpanY
	tipY := ew.Stations[len(ew.Stations)-1].SpanY
	spanLen := math.Abs(tipY - rootY)
	if !isFiniteFloat(spanLen) || spanLen <= 1e-6 {
		spanLen = 1.0
	}

	buildSide := func(sideSuffix string, xform func(math3d.Vec3) math3d.Vec3) []cadexport.NURBSSurface {
		var sidePatches []cadexport.NURBSSurface
		for si := 0; si < len(ew.Stations)-1; si++ {
			st0 := ew.Stations[si]
			st1 := ew.Stations[si+1]
			up0, lo0 := splitAirfoilUpperLower(st0.Ring3D, nurbsChordSamples)
			up1, lo1 := splitAirfoilUpperLower(st1.Ring3D, nurbsChordSamples)
			if len(up0) < 4 || len(up1) < 4 || len(lo0) < 4 || len(lo1) < 4 {
				continue
			}

			segEta0 := clamp01(math.Abs(st0.SpanY-rootY) / spanLen)
			segEta1 := clamp01(math.Abs(st1.SpanY-rootY) / spanLen)
			if segEta1 < segEta0 {
				segEta0, segEta1 = segEta1, segEta0
			}
			intervals := partitionSegmentIntervals(segEta0, segEta1, wingCtrls)

			for ii, iv := range intervals {
				t0, t1 := 0.0, 1.0
				if segEta1-segEta0 > 1e-6 {
					t0 = clamp01((iv.eta0 - segEta0) / (segEta1 - segEta0))
					t1 = clamp01((iv.eta1 - segEta0) / (segEta1 - segEta0))
				}
				if t1-t0 < 1e-5 {
					continue
				}
				subUp0 := lerpCurve(up0, up1, t0)
				subUp1 := lerpCurve(up0, up1, t1)
				subLo0 := lerpCurve(lo0, lo1, t0)
				subLo1 := lerpCurve(lo0, lo1, t1)

				segTag := fmt.Sprintf("%s%s_seg%d", wingID, sideSuffix, si)
				if len(intervals) > 1 {
					segTag = fmt.Sprintf("%s_sub%d", segTag, ii)
				}

				if iv.controlID == "" {
					if p, ok := makeNURBSPatchMM(segTag+"_upper", subUp0, subUp1, xform); ok {
						sidePatches = append(sidePatches, p)
					}
					if p, ok := makeNURBSPatchMM(segTag+"_lower", subLo0, subLo1, xform); ok {
						sidePatches = append(sidePatches, p)
					}
					continue
				}

				// Split chordwise at hinge fraction into fixed forward wingbox (cutout)
				// and aft articulated control surface.
				h0 := clampRange(iv.hingeFracStart, 0.15, 0.92)
				h1 := clampRange(iv.hingeFracEnd, 0.15, 0.92)
				fwdUp0, aftUp0 := splitChordCurve(subUp0, h0, nurbsChordSamples)
				fwdUp1, aftUp1 := splitChordCurve(subUp1, h1, nurbsChordSamples)
				fwdLo0, aftLo0 := splitChordCurve(subLo0, h0, nurbsChordSamples)
				fwdLo1, aftLo1 := splitChordCurve(subLo1, h1, nurbsChordSamples)

				if p, ok := makeNURBSPatchMM(segTag+"_cutout_fwd_upper", fwdUp0, fwdUp1, xform); ok {
					sidePatches = append(sidePatches, p)
				}
				if p, ok := makeNURBSPatchMM(segTag+"_cutout_fwd_lower", fwdLo0, fwdLo1, xform); ok {
					sidePatches = append(sidePatches, p)
				}
				ctrlTag := fmt.Sprintf("%s%s_ctrl_%s_seg%d", wingID, sideSuffix, sanitizeLabel(iv.controlID), si)
				if p, ok := makeNURBSPatchMM(ctrlTag+"_upper", aftUp0, aftUp1, xform); ok {
					sidePatches = append(sidePatches, p)
				}
				if p, ok := makeNURBSPatchMM(ctrlTag+"_lower", aftLo0, aftLo1, xform); ok {
					sidePatches = append(sidePatches, p)
				}
			}
		}
		return sidePatches
	}

	identity := func(p math3d.Vec3) math3d.Vec3 { return p }
	out := buildSide("", identity)

	if w.RadialCount >= 2 {
		angles := loft.RadialRollAnglesDeg(w.RadialCount)
		for k := 1; k < len(angles); k++ {
			ang := angles[k]
			rot := func(p math3d.Vec3) math3d.Vec3 {
				return loft.RotatePointAroundXAxisDeg(p, w.OriginCAD.X, ang)
			}
			out = append(out, buildSide(fmt.Sprintf("_fin%d", k+1), rot)...)
		}
	} else if w.Symmetric {
		out = append(out, buildSide("_port", loft.MirrorPointY)...)
	}

	return out, nil
}

func partitionSegmentIntervals(segEta0, segEta1 float64, ctrls []model.ControlSurfaceSpec) []spanInterval {
	if len(ctrls) == 0 || segEta1 <= segEta0+1e-6 {
		return []spanInterval{{eta0: segEta0, eta1: segEta1}}
	}
	breaks := []float64{segEta0, segEta1}
	for _, cs := range ctrls {
		e0 := math.Max(segEta0, clamp01(cs.EtaIn))
		e1 := math.Min(segEta1, clamp01(cs.EtaOut))
		if e1 > e0+1e-4 {
			breaks = append(breaks, e0, e1)
		}
	}
	sort.Float64s(breaks)
	uniq := breaks[:0]
	for _, b := range breaks {
		if len(uniq) == 0 || b-uniq[len(uniq)-1] > 1e-4 {
			uniq = append(uniq, b)
		}
	}
	out := make([]spanInterval, 0, len(uniq))
	for i := 0; i < len(uniq)-1; i++ {
		a, b := uniq[i], uniq[i+1]
		mid := 0.5 * (a + b)
		iv := spanInterval{eta0: a, eta1: b}
		for _, cs := range ctrls {
			if mid >= cs.EtaIn-1e-6 && mid <= cs.EtaOut+1e-6 && cs.EtaOut > cs.EtaIn+1e-6 {
				iv.controlID = cs.ID
				if iv.controlID == "" {
					iv.controlID = cs.Type
				}
				hIn := finiteOrCAD(cs.HingeFracIn, 0.75)
				hOut := finiteOrCAD(cs.HingeFracOut, hIn)
				fa := clamp01((a - cs.EtaIn) / (cs.EtaOut - cs.EtaIn))
				fb := clamp01((b - cs.EtaIn) / (cs.EtaOut - cs.EtaIn))
				iv.hingeFracStart = hIn + fa*(hOut-hIn)
				iv.hingeFracEnd = hIn + fb*(hOut-hIn)
				break
			}
		}
		out = append(out, iv)
	}
	return out
}

// splitAirfoilUpperLower separates a closed TE-upper -> LE -> TE-lower ring
// into two LE -> TE curves resampled to nPts each.
func splitAirfoilUpperLower(ring []math3d.Vec3, nPts int) ([]math3d.Vec3, []math3d.Vec3) {
	if len(ring) < 5 || nPts < 4 {
		return nil, nil
	}
	// Find leading-edge index (minimum X in CAD frame).
	leIdx := 0
	minX := ring[0].X
	for i := 1; i < len(ring); i++ {
		if ring[i].X < minX {
			minX = ring[i].X
			leIdx = i
		}
	}
	if leIdx == 0 || leIdx >= len(ring)-1 {
		leIdx = len(ring) / 2
	}

	// Upper surface: ring[leIdx] down to ring[0] (LE -> TE).
	upperRaw := make([]math3d.Vec3, 0, leIdx+1)
	for i := leIdx; i >= 0; i-- {
		upperRaw = append(upperRaw, ring[i])
	}
	// Lower surface: ring[leIdx] up to ring[len-1] (LE -> TE).
	lowerRaw := make([]math3d.Vec3, 0, len(ring)-leIdx)
	for i := leIdx; i < len(ring); i++ {
		lowerRaw = append(lowerRaw, ring[i])
	}
	return resamplePolyline(upperRaw, nPts), resamplePolyline(lowerRaw, nPts)
}

func resamplePolyline(pts []math3d.Vec3, n int) []math3d.Vec3 {
	if len(pts) < 2 || n < 2 {
		return nil
	}
	cum := make([]float64, len(pts))
	for i := 1; i < len(pts); i++ {
		cum[i] = cum[i-1] + pts[i].Dist(pts[i-1])
	}
	total := cum[len(cum)-1]
	if !isFiniteFloat(total) || total <= 1e-12 {
		return nil
	}
	out := make([]math3d.Vec3, n)
	out[0] = pts[0]
	out[n-1] = pts[len(pts)-1]
	seg := 0
	for k := 1; k < n-1; k++ {
		target := total * float64(k) / float64(n-1)
		for seg < len(pts)-2 && cum[seg+1] < target {
			seg++
		}
		denom := cum[seg+1] - cum[seg]
		if denom <= 1e-12 {
			out[k] = pts[seg]
		} else {
			out[k] = pts[seg].Lerp(pts[seg+1], (target-cum[seg])/denom)
		}
	}
	return out
}

func splitChordCurve(curve []math3d.Vec3, frac float64, nPts int) ([]math3d.Vec3, []math3d.Vec3) {
	if len(curve) < 2 {
		return nil, nil
	}
	cum := make([]float64, len(curve))
	for i := 1; i < len(curve); i++ {
		cum[i] = cum[i-1] + curve[i].Dist(curve[i-1])
	}
	total := cum[len(cum)-1]
	if total <= 1e-12 {
		return nil, nil
	}
	splitDist := total * clampRange(frac, 0.1, 0.95)
	seg := 0
	for seg < len(curve)-2 && cum[seg+1] < splitDist {
		seg++
	}
	denom := cum[seg+1] - cum[seg]
	t := 0.0
	if denom > 1e-12 {
		t = (splitDist - cum[seg]) / denom
	}
	splitPt := curve[seg].Lerp(curve[seg+1], t)

	fwd := make([]math3d.Vec3, 0, seg+2)
	fwd = append(fwd, curve[:seg+1]...)
	fwd = append(fwd, splitPt)

	aft := make([]math3d.Vec3, 0, len(curve)-seg+1)
	aft = append(aft, splitPt)
	aft = append(aft, curve[seg+1:]...)

	return resamplePolyline(fwd, nPts), resamplePolyline(aft, nPts)
}

func lerpCurve(a, b []math3d.Vec3, t float64) []math3d.Vec3 {
	n := len(a)
	if len(b) < n {
		n = len(b)
	}
	out := make([]math3d.Vec3, n)
	for i := 0; i < n; i++ {
		out[i] = a[i].Lerp(b[i], t)
	}
	return out
}

func makeNURBSPatchMM(label string, row0, row1 []math3d.Vec3, xform func(math3d.Vec3) math3d.Vec3) (cadexport.NURBSSurface, bool) {
	if len(row0) < 4 || len(row0) != len(row1) {
		return cadexport.NURBSSurface{}, false
	}
	nV := len(row0)
	ctrl := make([][]math3d.Vec3, 2)
	ctrl[0] = make([]math3d.Vec3, nV)
	ctrl[1] = make([]math3d.Vec3, nV)
	for j := 0; j < nV; j++ {
		p0 := xform(row0[j]).Scale(1000.0)
		p1 := xform(row1[j]).Scale(1000.0)
		if !vec3Finite(p0) || !vec3Finite(p1) {
			return cadexport.NURBSSurface{}, false
		}
		ctrl[0][j] = p0
		ctrl[1][j] = p1
	}
	return cadexport.NURBSSurface{
		Label:         label,
		DegreeU:       1,
		DegreeV:       3,
		KnotsU:        clampedUniformKnots(2, 1),
		KnotsV:        clampedUniformKnots(nV, 3),
		ControlPoints: ctrl,
	}, true
}

func clampedUniformKnots(nCtrl, deg int) []float64 {
	m := nCtrl + deg + 1
	knots := make([]float64, m)
	nInterior := nCtrl - deg - 1
	for i := 0; i <= deg; i++ {
		knots[i] = 0.0
		knots[m-1-i] = 1.0
	}
	for k := 1; k <= nInterior; k++ {
		knots[deg+k] = float64(k) / float64(nInterior+1)
	}
	return knots
}

func clampedUniqueKnotsAndMults(nCtrl, deg int) ([]int, []float64) {
	nInterior := nCtrl - deg - 1
	if nInterior < 0 {
		nInterior = 0
	}
	mults := make([]int, 0, nInterior+2)
	knots := make([]float64, 0, nInterior+2)
	mults = append(mults, deg+1)
	knots = append(knots, 0.0)
	for k := 1; k <= nInterior; k++ {
		mults = append(mults, 1)
		knots = append(knots, float64(k)/float64(nInterior+1))
	}
	mults = append(mults, deg+1)
	knots = append(knots, 1.0)
	return mults, knots
}

var (
	reSTEPEntityID = regexp.MustCompile(`(?m)^#(\d+)=`)
	reSTEPGeomCtx  = regexp.MustCompile(`#(\d+)=\(GEOMETRIC_REPRESENTATION_CONTEXT\(3\)`)
	reSTEPRootShp  = regexp.MustCompile(`#(\d+)=PRODUCT_DEFINITION_SHAPE\(`)
	reSTEPWorldAx  = regexp.MustCompile(`#(\d+)=AXIS2_PLACEMENT_3D\('CAD_ORIGIN'`)
)

func appendNURBSSurfacesToSTEP(baseSTEP []byte, modelID string, patches []cadexport.NURBSSurface) ([]byte, error) {
	endIdx := bytes.LastIndex(baseSTEP, []byte("ENDSEC;\nEND-ISO-10303-21;"))
	if endIdx < 0 {
		return nil, fmt.Errorf("cad: malformed base STEP AP242 trailer")
	}

	maxID := maxSTEPEntityID(baseSTEP)
	geomCtxID := extractFirstID(reSTEPGeomCtx, baseSTEP)
	rootShapeID := extractFirstID(reSTEPRootShp, baseSTEP)
	worldAxisID := extractFirstID(reSTEPWorldAx, baseSTEP)

	nextID := ((maxID / 10) + 2) * 10
	alloc := func() int {
		id := nextID
		nextID += 10
		return id
	}

	var buf bytes.Buffer
	buf.Grow(len(patches) * 8192)
	surfModels := make([]int, 0, len(patches))

	for pi, patch := range patches {
		if len(patch.ControlPoints) != 2 || len(patch.ControlPoints[0]) < 4 || len(patch.ControlPoints[0]) != len(patch.ControlPoints[1]) {
			continue
		}
		nV := len(patch.ControlPoints[0])
		degV := patch.DegreeV
		if degV < 1 || degV >= nV {
			degV = 3
		}
		multsV, knotsV := clampedUniqueKnotsAndMults(nV, degV)

		rowIDs := [2][]int{make([]int, nV), make([]int, nV)}
		for u := 0; u < 2; u++ {
			for v := 0; v < nV; v++ {
				p := patch.ControlPoints[u][v]
				pid := alloc()
				fmt.Fprintf(&buf, "#%d=CARTESIAN_POINT('',(%.9f,%.9f,%.9f));\n", pid, cleanZero(p.X), cleanZero(p.Y), cleanZero(p.Z))
				rowIDs[u][v] = pid
			}
		}

		label := sanitizeLabel(patch.Label)
		if label == "" {
			label = fmt.Sprintf("NURBS_PATCH_%02d", pi+1)
		}

		surfID := alloc()
		fmt.Fprintf(&buf, "#%d=B_SPLINE_SURFACE_WITH_KNOTS('%s',1,%d,(%s,%s),.UNSPECIFIED.,.F.,.F.,.F.,(2,2),(%s),(0.,1.),(%s),.UNSPECIFIED.);\n",
			surfID, label, degV,
			formatIDList(rowIDs[0]), formatIDList(rowIDs[1]),
			formatIntList(multsV), formatFloatList(knotsV))

		// Boundary vertices: (0,0), (0,nV-1), (1,nV-1), (1,0).
		v00, v01, v11, v10 := alloc(), alloc(), alloc(), alloc()
		fmt.Fprintf(&buf, "#%d=VERTEX_POINT('',#%d);\n", v00, rowIDs[0][0])
		fmt.Fprintf(&buf, "#%d=VERTEX_POINT('',#%d);\n", v01, rowIDs[0][nV-1])
		fmt.Fprintf(&buf, "#%d=VERTEX_POINT('',#%d);\n", v11, rowIDs[1][nV-1])
		fmt.Fprintf(&buf, "#%d=VERTEX_POINT('',#%d);\n", v10, rowIDs[1][0])

		e0 := emitSTEPLineEdge(&buf, alloc, v00, v10, rowIDs[0][0], patch.ControlPoints[0][0], patch.ControlPoints[1][0])

		c1 := alloc()
		fmt.Fprintf(&buf, "#%d=B_SPLINE_CURVE_WITH_KNOTS('',%d,%s,.UNSPECIFIED.,.F.,.F.,(%s),(%s),.UNSPECIFIED.);\n",
			c1, degV, formatIDList(rowIDs[1]), formatIntList(multsV), formatFloatList(knotsV))
		e1 := alloc()
		fmt.Fprintf(&buf, "#%d=EDGE_CURVE('',#%d,#%d,#%d,.T.);\n", e1, v10, v11, c1)

		e2 := emitSTEPLineEdge(&buf, alloc, v11, v01, rowIDs[1][nV-1], patch.ControlPoints[1][nV-1], patch.ControlPoints[0][nV-1])

		revRow0 := make([]int, nV)
		for j := 0; j < nV; j++ {
			revRow0[j] = rowIDs[0][nV-1-j]
		}
		c3 := alloc()
		fmt.Fprintf(&buf, "#%d=B_SPLINE_CURVE_WITH_KNOTS('',%d,%s,.UNSPECIFIED.,.F.,.F.,(%s),(%s),.UNSPECIFIED.);\n",
			c3, degV, formatIDList(revRow0), formatIntList(multsV), formatFloatList(knotsV))
		e3 := alloc()
		fmt.Fprintf(&buf, "#%d=EDGE_CURVE('',#%d,#%d,#%d,.T.);\n", e3, v01, v00, c3)

		oe0, oe1, oe2, oe3 := alloc(), alloc(), alloc(), alloc()
		fmt.Fprintf(&buf, "#%d=ORIENTED_EDGE('',*,*,#%d,.T.);\n", oe0, e0)
		fmt.Fprintf(&buf, "#%d=ORIENTED_EDGE('',*,*,#%d,.T.);\n", oe1, e1)
		fmt.Fprintf(&buf, "#%d=ORIENTED_EDGE('',*,*,#%d,.T.);\n", oe2, e2)
		fmt.Fprintf(&buf, "#%d=ORIENTED_EDGE('',*,*,#%d,.T.);\n", oe3, e3)

		loopID := alloc()
		fmt.Fprintf(&buf, "#%d=EDGE_LOOP('',(#%d,#%d,#%d,#%d));\n", loopID, oe0, oe1, oe2, oe3)
		boundID := alloc()
		fmt.Fprintf(&buf, "#%d=FACE_OUTER_BOUND('',#%d,.T.);\n", boundID, loopID)
		faceID := alloc()
		fmt.Fprintf(&buf, "#%d=ADVANCED_FACE('%s_FACE',(#%d),#%d,.T.);\n", faceID, label, boundID, surfID)
		shellID := alloc()
		fmt.Fprintf(&buf, "#%d=OPEN_SHELL('%s_SHELL',(#%d));\n", shellID, label, faceID)
		modelItemID := alloc()
		fmt.Fprintf(&buf, "#%d=SHELL_BASED_SURFACE_MODEL('%s_NURBS',(#%d));\n", modelItemID, label, shellID)
		surfModels = append(surfModels, modelItemID)
	}

	if len(surfModels) > 0 && geomCtxID > 0 && rootShapeID > 0 {
		repID := alloc()
		fmt.Fprintf(&buf, "#%d=MANIFOLD_SURFACE_SHAPE_REPRESENTATION('%s_NURBS_OML',(", repID, sanitizeLabel(modelID))
		if worldAxisID > 0 {
			fmt.Fprintf(&buf, "#%d", worldAxisID)
			for _, id := range surfModels {
				fmt.Fprintf(&buf, ",#%d", id)
			}
		} else {
			for i, id := range surfModels {
				if i > 0 {
					buf.WriteByte(',')
				}
				fmt.Fprintf(&buf, "#%d", id)
			}
		}
		fmt.Fprintf(&buf, "),#%d);\n", geomCtxID)
		sdrID := alloc()
		fmt.Fprintf(&buf, "#%d=SHAPE_DEFINITION_REPRESENTATION(#%d,#%d);\n", sdrID, rootShapeID, repID)
	}

	var out bytes.Buffer
	out.Grow(len(baseSTEP) + buf.Len())
	out.Write(baseSTEP[:endIdx])
	out.Write(buf.Bytes())
	out.Write(baseSTEP[endIdx:])
	return out.Bytes(), nil
}

func emitSTEPLineEdge(buf *bytes.Buffer, alloc func() int, vStart, vEnd, ptStart int, pStart, pEnd math3d.Vec3) int {
	dir := pEnd.Sub(pStart).Normalized()
	if dir.NormSq() == 0 {
		dir = math3d.Vec3{X: 1}
	}
	dirID := alloc()
	fmt.Fprintf(buf, "#%d=DIRECTION('',(%.12f,%.12f,%.12f));\n", dirID, cleanZero(dir.X), cleanZero(dir.Y), cleanZero(dir.Z))
	vecID := alloc()
	fmt.Fprintf(buf, "#%d=VECTOR('',#%d,1.);\n", vecID, dirID)
	lineID := alloc()
	fmt.Fprintf(buf, "#%d=LINE('',#%d,#%d);\n", lineID, ptStart, vecID)
	edgeID := alloc()
	fmt.Fprintf(buf, "#%d=EDGE_CURVE('',#%d,#%d,#%d,.T.);\n", edgeID, vStart, vEnd, lineID)
	return edgeID
}

func maxSTEPEntityID(data []byte) int {
	maxID := 100
	n := len(data)
	for i := 0; i < n; {
		if data[i] == '#' {
			j := i + 1
			val := 0
			for j < n && data[j] >= '0' && data[j] <= '9' {
				val = val*10 + int(data[j]-'0')
				j++
			}
			if j > i+1 && j < n && data[j] == '=' && val > maxID {
				maxID = val
			}
		}
		nl := bytes.IndexByte(data[i:], '\n')
		if nl < 0 {
			break
		}
		i += nl + 1
	}
	return maxID
}

func extractFirstID(re *regexp.Regexp, data []byte) int {
	m := re.FindSubmatch(data)
	if len(m) < 2 {
		return 0
	}
	id, _ := strconv.Atoi(string(m[1]))
	return id
}

func formatIDList(ids []int) string {
	var b strings.Builder
	b.WriteByte('(')
	for i, id := range ids {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, "#%d", id)
	}
	b.WriteByte(')')
	return b.String()
}

func formatIntList(vals []int) string {
	var b strings.Builder
	for i, v := range vals {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.Itoa(v))
	}
	return b.String()
}

func formatFloatList(vals []float64) string {
	var b strings.Builder
	for i, v := range vals {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, "%.6f", cleanZero(v))
	}
	return b.String()
}

func sanitizeLabel(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-' {
			b.WriteByte(c)
		} else if c == ' ' {
			b.WriteByte('_')
		}
	}
	return b.String()
}

func cleanZero(v float64) float64 {
	if math.Abs(v) < 1e-12 || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return v
}

func clamp01(v float64) float64 {
	return clampRange(v, 0, 1)
}

func clampRange(v, lo, hi float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
