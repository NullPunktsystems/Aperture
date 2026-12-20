package cad

import (
	"fmt"
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/geom/intake"
	"github.com/NullPunktsystems/Aperture/pkg/livery"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/cadexport"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

const (
	bodyNURBSCircSamples = 16
	annularCircSamples   = 24
)

func uniformWeightsGrid(nU, nV int) [][]float64 {
	w := make([][]float64, nU)
	for u := 0; u < nU; u++ {
		row := make([]float64, nV)
		for v := 0; v < nV; v++ {
			row[v] = 1.0
		}
		w[u] = row
	}
	return w
}

func buildNURBSSurfaceFromRingsMM(label string, ringsM [][]math3d.Vec3, closedV bool) (cadexport.NURBSSurface, bool) {
	if len(ringsM) < 2 {
		return cadexport.NURBSSurface{}, false
	}
	nU := len(ringsM)
	nSamples := bodyNURBSCircSamples
	nV := nSamples
	if closedV {
		nV = nSamples + 1
	}

	ctrl := make([][]math3d.Vec3, nU)
	for u, rawRing := range ringsM {
		clean := rawRing
		if len(clean) > 3 && clean[0].Dist(clean[len(clean)-1]) < 1e-9 {
			clean = clean[:len(clean)-1]
		}
		if len(clean) < 3 {
			return cadexport.NURBSSurface{}, false
		}
		row := make([]math3d.Vec3, nV)
		for j := 0; j < nSamples; j++ {
			srcIdx := (j * len(clean)) / nSamples
			p := clean[srcIdx].Scale(1000.0)
			if !vec3Finite(p) {
				return cadexport.NURBSSurface{}, false
			}
			row[j] = p
		}
		if closedV {
			row[nSamples] = row[0]
		}
		ctrl[u] = row
	}

	degU := min(3, nU-1)
	degV := min(3, nV-1)
	return cadexport.NURBSSurface{
		Label:         sanitizeLabel(label),
		DegreeU:       degU,
		DegreeV:       degV,
		ClosedV:       closedV,
		KnotsU:        clampedUniformKnots(nU, degU),
		KnotsV:        clampedUniformKnots(nV, degV),
		Weights:       uniformWeightsGrid(nU, nV),
		ControlPoints: ctrl,
	}, true
}

// BuildFuselageNURBSSurface builds a valid millimeter-scale rational B-spline
// surface (IGES Entity 128 / STEP B_SPLINE_SURFACE_WITH_KNOTS) from an
// evaluated fuselage or canopy loft.
func BuildFuselageNURBSSurface(label string, ef *component.EvaluatedFuselage, openLoop bool) (cadexport.NURBSSurface, bool) {
	if ef == nil || len(ef.Rings) < 2 {
		return cadexport.NURBSSurface{}, false
	}
	rings := make([][]math3d.Vec3, 0, len(ef.Rings))
	for _, r := range ef.Rings {
		if len(r.Ring3D) >= 3 {
			rings = append(rings, r.Ring3D)
		}
	}
	return buildNURBSSurfaceFromRingsMM(label, rings, !openLoop)
}

// BuildBodyOfRevolutionNURBSSurface builds a valid millimeter-scale rational
// B-spline surface for a nacelle, payload pod, or external store.
func BuildBodyOfRevolutionNURBSSurface(label string, origin math3d.Vec3, length, maxDia, inletDia, exitDia float64, rotDeg math3d.Vec3) (cadexport.NURBSSurface, bool) {
	if !vec3Finite(origin) || !isFiniteFloat(length) || !isFiniteFloat(maxDia) || length <= 1e-4 || maxDia <= 1e-4 {
		return cadexport.NURBSSurface{}, false
	}
	rMax := 0.5 * maxDia
	rIn := 0.20 * rMax
	if isFiniteFloat(inletDia) && inletDia > 1e-4 {
		rIn = math.Min(rMax, 0.5*inletDia)
	}
	rEx := 0.35 * rMax
	if isFiniteFloat(exitDia) && exitDia > 1e-4 {
		rEx = math.Min(rMax, 0.5*exitDia)
	}
	stations := [5]struct{ frac, r float64 }{
		{0.00, rIn},
		{0.15, math.Max(rIn, 0.88*rMax)},
		{0.50, rMax},
		{0.85, math.Max(rEx, 0.88*rMax)},
		{1.00, rEx},
	}
	hasRot := rotDeg.X != 0 || rotDeg.Y != 0 || rotDeg.Z != 0
	rings := make([][]math3d.Vec3, len(stations))
	for i, st := range stations {
		x := origin.X + st.frac*length
		ring := make([]math3d.Vec3, bodyNURBSCircSamples)
		for k := 0; k < bodyNURBSCircSamples; k++ {
			theta := 2.0 * math.Pi * float64(k) / float64(bodyNURBSCircSamples)
			p := math3d.Vec3{
				X: x,
				Y: origin.Y + st.r*math.Sin(theta),
				Z: origin.Z + st.r*math.Cos(theta),
			}
			if hasRot {
				p = model.RotatePointAboutEulerDeg(p, origin, rotDeg)
			}
			ring[k] = p
		}
		rings[i] = ring
	}
	return buildNURBSSurfaceFromRingsMM(label, rings, true)
}

func scaleRingsToAnnularStationsMM(outerRingsM, innerRingsM [][]math3d.Vec3) ([]cadexport.AnnularStation, error) {
	if len(outerRingsM) < 2 || len(outerRingsM) != len(innerRingsM) {
		return nil, fmt.Errorf("cad: annular rings mismatch (%d outer vs %d inner)", len(outerRingsM), len(innerRingsM))
	}
	stations := make([]cadexport.AnnularStation, len(outerRingsM))
	for i := range outerRingsM {
		outR := outerRingsM[i]
		inR := innerRingsM[i]
		if len(outR) < 3 || len(outR) != len(inR) {
			return nil, fmt.Errorf("cad: annular station %d invalid ring size (%d vs %d)", i, len(outR), len(inR))
		}
		oMM := make([]math3d.Vec3, len(outR))
		iMM := make([]math3d.Vec3, len(inR))
		for j := range outR {
			oMM[j] = outR[j].Scale(1000.0)
			iMM[j] = inR[j].Scale(1000.0)
		}
		stations[i] = cadexport.AnnularStation{Outer: oMM, Inner: iMM}
	}
	return stations, nil
}

func buildAnnularOpenFuselageTrianglesMM(ef *component.EvaluatedFuselage, wallM float64) ([]cadexport.Triangle, error) {
	if ef == nil || len(ef.Rings) < 2 || !isFiniteFloat(wallM) || wallM <= 1e-5 {
		return nil, fmt.Errorf("cad: invalid open-duct fuselage wall")
	}
	stations := make([]cadexport.AnnularStation, 0, len(ef.Rings))
	for _, r := range ef.Rings {
		raw := r.Ring3D
		n := len(raw)
		if n > 3 && raw[0].Dist(raw[n-1]) < 1e-9 {
			n--
		}
		if n < 3 {
			continue
		}
		var centroid math3d.Vec3
		for j := 0; j < n; j++ {
			centroid = centroid.Add(raw[j])
		}
		centroid = centroid.Scale(1.0 / float64(n))

		outer := make([]math3d.Vec3, n)
		inner := make([]math3d.Vec3, n)
		for j := 0; j < n; j++ {
			radial := raw[j].Sub(centroid)
			radLen := radial.Norm()
			t := wallM
			if t >= 0.85*radLen {
				t = 0.45 * radLen
			}
			inPt := raw[j]
			if radLen > 1e-6 {
				inPt = raw[j].Sub(radial.Scale(t / radLen))
			}
			outer[j] = raw[j].Scale(1000.0)
			inner[j] = inPt.Scale(1000.0)
		}
		stations = append(stations, cadexport.AnnularStation{Outer: outer, Inner: inner})
	}
	return cadexport.LoftAnnularDuctTriangles(stations)
}

func buildAnnularNacellePart(id, name string, origin math3d.Vec3, length, maxDia, inletDia, exitDia, wallM float64, rotDeg math3d.Vec3) (cadexport.AssemblyPart, error) {
	if !vec3Finite(origin) || !isFiniteFloat(length) || !isFiniteFloat(maxDia) || length <= 1e-4 || maxDia <= 1e-4 {
		return cadexport.AssemblyPart{}, fmt.Errorf("cad: invalid nacelle %q dimensions", id)
	}
	rMax := 0.5 * maxDia
	rOutIn := 0.88 * rMax
	if isFiniteFloat(inletDia) && inletDia > 1e-4 {
		rOutIn = math.Max(0.5*inletDia+0.01, math.Min(rMax, 0.5*inletDia*1.12))
	}
	rOutEx := 0.84 * rMax
	if isFiniteFloat(exitDia) && exitDia > 1e-4 {
		rOutEx = math.Max(0.5*exitDia+0.01, math.Min(rMax, 0.5*exitDia*1.10))
	}
	if !isFiniteFloat(wallM) || wallM <= 1e-4 {
		wallM = math.Max(0.015, 0.06*maxDia)
	}

	stationsSpec := [5]struct{ frac, rOut float64 }{
		{0.00, rOutIn},
		{0.15, math.Max(rOutIn, 0.96*rMax)},
		{0.50, rMax},
		{0.85, math.Max(rOutEx, 0.94*rMax)},
		{1.00, rOutEx},
	}
	hasRot := rotDeg.X != 0 || rotDeg.Y != 0 || rotDeg.Z != 0
	stations := make([]cadexport.AnnularStation, len(stationsSpec))
	for i, st := range stationsSpec {
		x := origin.X + st.frac*length
		rIn := math.Max(0.25*st.rOut, st.rOut-wallM)
		outer := make([]math3d.Vec3, annularCircSamples)
		inner := make([]math3d.Vec3, annularCircSamples)
		for k := 0; k < annularCircSamples; k++ {
			theta := 2.0 * math.Pi * float64(k) / float64(annularCircSamples)
			sn, cs := math.Sincos(theta)
			pOut := math3d.Vec3{X: x, Y: origin.Y + st.rOut*cs, Z: origin.Z + st.rOut*sn}
			pIn := math3d.Vec3{X: x, Y: origin.Y + rIn*cs, Z: origin.Z + rIn*sn}
			if hasRot {
				pOut = model.RotatePointAboutEulerDeg(pOut, origin, rotDeg)
				pIn = model.RotatePointAboutEulerDeg(pIn, origin, rotDeg)
			}
			outer[k] = pOut.Scale(1000.0)
			inner[k] = pIn.Scale(1000.0)
		}
		stations[i] = cadexport.AnnularStation{Outer: outer, Inner: inner}
	}
	return cadexport.LoftAnnularDuctPart(id, name, stations)
}

func appendIntakeParts(parts []cadexport.AssemblyPart, m *model.AircraftModel, liv *livery.LiverySpec, bbox math3d.BBox3) []cadexport.AssemblyPart {
	for i, spec := range m.Geometry.Intakes {
		ev, err := intake.EvaluateIntake(spec)
		if err != nil || ev == nil {
			continue
		}
		stations, err := scaleRingsToAnnularStationsMM(ev.OuterRings, ev.InnerRings)
		if err != nil {
			continue
		}
		id := fmt.Sprintf("intake_%d", i+1)
		name := fmt.Sprintf("Air Intake %d (%s)", i+1, spec.Kind)
		part, err := cadexport.LoftAnnularDuctPart(id, name, stations)
		if err != nil {
			continue
		}
		if surf, ok := buildNURBSSurfaceFromRingsMM(id+"_outer_nurbs", ev.OuterRings, true); ok {
			part.HasNURBS = true
			part.NURBSSurfaces = []cadexport.NURBSSurface{surf}
		}
		applyPartAppearance(&part, liv, "nacelle", m.Structure.MaterialSpec, spec.OriginCAD, bbox)
		parts = append(parts, part)
	}
	for i, spec := range m.Geometry.SDucts {
		ev, err := intake.SDuctLoft(spec)
		if err != nil || ev == nil {
			continue
		}
		stations, err := scaleRingsToAnnularStationsMM(ev.OuterRings, ev.InnerRings)
		if err != nil {
			continue
		}
		id := fmt.Sprintf("sduct_%d", i+1)
		name := fmt.Sprintf("S-Duct Diffuser %d", i+1)
		part, err := cadexport.LoftAnnularDuctPart(id, name, stations)
		if err != nil {
			continue
		}
		if surf, ok := buildNURBSSurfaceFromRingsMM(id+"_outer_nurbs", ev.OuterRings, true); ok {
			part.HasNURBS = true
			part.NURBSSurfaces = []cadexport.NURBSSurface{surf}
		}
		applyPartAppearance(&part, liv, "nacelle", m.Structure.MaterialSpec, spec.OriginCAD, bbox)
		parts = append(parts, part)
	}
	for i, spec := range m.Geometry.Nozzles {
		ev, err := intake.EvaluateNozzle(spec)
		if err != nil || ev == nil {
			continue
		}
		stations, err := scaleRingsToAnnularStationsMM(ev.OuterRings, ev.InnerRings)
		if err != nil {
			continue
		}
		id := fmt.Sprintf("nozzle_%d", i+1)
		name := fmt.Sprintf("Exhaust Nozzle %d (%s)", i+1, spec.Kind)
		part, err := cadexport.LoftAnnularDuctPart(id, name, stations)
		if err != nil {
			continue
		}
		if surf, ok := buildNURBSSurfaceFromRingsMM(id+"_outer_nurbs", ev.OuterRings, true); ok {
			part.HasNURBS = true
			part.NURBSSurfaces = []cadexport.NURBSSurface{surf}
		}
		applyPartAppearance(&part, liv, "nozzle", m.Structure.MaterialSpec, spec.OriginCAD, bbox)
		parts = append(parts, part)
	}
	return parts
}

func aircraftRoughBBox(m *model.AircraftModel) math3d.BBox3 {
	bb := math3d.EmptyBBox3()
	for _, f := range m.Geometry.Fuselages {
		if f.IsCanopy() {
			continue
		}
		for _, s := range f.Sections {
			bb.Expand(math3d.Vec3{X: f.OriginCAD.X + s.StationX, Y: f.OriginCAD.Y + 0.5*s.Width, Z: f.OriginCAD.Z + s.CenterZ + 0.5*s.Height})
			bb.Expand(math3d.Vec3{X: f.OriginCAD.X + s.StationX, Y: f.OriginCAD.Y - 0.5*s.Width, Z: f.OriginCAD.Z + s.CenterZ - 0.5*s.Height})
		}
	}
	for _, w := range m.Geometry.Wings {
		for _, s := range w.Sections {
			bb.Expand(math3d.Vec3{X: w.OriginCAD.X + s.Chord, Y: w.OriginCAD.Y + s.SpanY, Z: w.OriginCAD.Z})
			if w.Symmetric {
				bb.Expand(math3d.Vec3{X: w.OriginCAD.X, Y: -(w.OriginCAD.Y + s.SpanY), Z: w.OriginCAD.Z})
			}
		}
	}
	if bb.Min.X > bb.Max.X {
		return math3d.BBox3{Min: math3d.Vec3{X: -1, Y: -1, Z: -1}, Max: math3d.Vec3{X: 1, Y: 1, Z: 1}}
	}
	return bb
}

func applyPartAppearance(part *cadexport.AssemblyPart, liv *livery.LiverySpec, compKey, defaultMat string, posCAD math3d.Vec3, bbox math3d.BBox3) {
	if part == nil {
		return
	}
	matLabel := strings.TrimSpace(defaultMat)
	if liv != nil {
		albedo, _, _, _ := livery.SampleLiveryAt(liv, compKey, posCAD, math3d.Vec3{Z: 1}, bbox)
		part.ColorRGB = [3]float64{
			float64(albedo.R) / 255.0,
			float64(albedo.G) / 255.0,
			float64(albedo.B) / 255.0,
		}
		part.HasColor = true
		mat := livery.ResolveMaterial(liv, compKey, posCAD, math3d.Vec3{Z: 1}, bbox)
		if strings.TrimSpace(mat.Name) != "" {
			part.Material = strings.TrimSpace(mat.Name)
			if matLabel == "" {
				matLabel = part.Material
			}
		}
	}
	if part.MaterialSpec == "" {
		part.MaterialSpec = matLabel
	}
	if part.Material == "" {
		part.Material = part.MaterialSpec
	}
}
