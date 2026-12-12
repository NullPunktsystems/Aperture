// Package cmm adapts AircraftModel OML geometry to Gongjang-core/pkg/blueprint/cmm
// for QIF 3.0 XML (ISO 23952), DMIS 5.3, and CSV CMM inspection exports.
package cmm

import (
	"fmt"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	corecmm "github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/cmm"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

type (
	InspectionPoint   = corecmm.InspectionPoint
	InspectionSpec    = corecmm.InspectionSpec
	InspectionPackage = corecmm.InspectionPackage
)

// Generate creates nominal OML, datum bore, and hinge-axis CMM inspection points.
func Generate(m *model.AircraftModel, pointsPerStation int) InspectionPackage {
	if m == nil {
		return InspectionPackage{}
	}
	if pointsPerStation < 4 {
		pointsPerStation = 10
	}
	tol := m.Manufacturing.DefaultProfileTol * 1000.0
	if math.IsNaN(tol) || math.IsInf(tol, 0) || tol <= 0 {
		tol = 0.25
	}

	totalStations := 0
	for _, w := range m.Geometry.Wings {
		totalStations += len(w.Sections)
	}
	features := make([]InspectionPoint, 0, totalStations*pointsPerStation*2)
	for _, w := range m.Geometry.Wings {
		if len(w.Sections) == 0 {
			continue
		}
		allZero := true
		for _, sec := range w.Sections {
			if math.Abs(sec.Dihedral) >= 1e-9 {
				allZero = false
				break
			}
		}
		xAcc, yAcc, zAcc := finiteOrZero(w.OriginCAD.X), finiteOrZero(w.OriginCAD.Y), finiteOrZero(w.OriginCAD.Z)
		for si, sec := range w.Sections {
			spanY := finiteOrZero(sec.SpanY)
			chord := finiteOrZero(sec.Chord)
			if chord < 0 {
				chord = 0
			}
			dih := finiteOrZero(sec.Dihedral)
			if w.Role == "vstab" && allZero {
				dih = math.Pi * 0.5
			} else if si == 0 && len(w.Sections) >= 2 && math.Abs(dih) < 1e-9 && math.Abs(w.Sections[1].Dihedral) >= 1e-9 {
				dih = finiteOrZero(w.Sections[1].Dihedral)
			}
			sinD, cosD := math.Sincos(dih)
			ny, nz := -sinD, cosD
			if si > 0 {
				prev := w.Sections[si-1]
				ds := spanY - finiteOrZero(prev.SpanY)
				sweep := finiteOrZero(sec.SweepRad)
				if sweep < -1.45 {
					sweep = -1.45
				} else if sweep > 1.45 {
					sweep = 1.45
				}
				prevChord := math.Max(0, finiteOrZero(prev.Chord))
				xAcc += ds*math.Tan(sweep) + finiteOrZero(sec.SweepFrac)*(prevChord-chord)
				yAcc += ds * cosD
				zAcc += ds * sinD
			} else {
				yAcc += spanY * cosD
				zAcc += spanY * sinD
			}
			featUpper := fmt.Sprintf("%s_STA%02d_UPPER", w.ID, si)
			featLower := fmt.Sprintf("%s_STA%02d_LOWER", w.ID, si)
			normUpper := math3d.Vec3{Y: ny, Z: nz}
			normLower := math3d.Vec3{Y: -ny, Z: -nz}
			for i := 0; i < pointsPerStation; i++ {
				xc := float64(i) / float64(pointsPerStation-1)
				yt := 0.6 * (0.2969*math.Sqrt(xc) - 0.1260*xc - 0.3516*xc*xc + 0.2843*xc*xc*xc - 0.1015*xc*xc*xc*xc)
				off := yt * chord
				xMM := (xAcc + xc*chord) * 1000.0
				yUpperMM := (yAcc + ny*off) * 1000.0
				zUpperMM := (zAcc + nz*off) * 1000.0
				yLowerMM := (yAcc - ny*off) * 1000.0
				zLowerMM := (zAcc - nz*off) * 1000.0
				features = append(features,
					InspectionPoint{FeatureID: featUpper, DatumFrame: "A|B|C", PosMM: math3d.Vec3{X: xMM, Y: yUpperMM, Z: zUpperMM}, Normal: normUpper, TolPlusMM: tol, TolMinusMM: -tol, Method: "LASER_TRACKER"},
					InspectionPoint{FeatureID: featLower, DatumFrame: "A|B|C", PosMM: math3d.Vec3{X: xMM, Y: yLowerMM, Z: zLowerMM}, Normal: normLower, TolPlusMM: tol, TolMinusMM: -tol, Method: "LASER_TRACKER"},
				)
			}
		}
	}

	return corecmm.Generate(corecmm.InspectionSpec{
		AssemblyID:          m.Meta.ID,
		RevisionID:          string(m.Revision),
		DefaultProfileTolMM: tol,
		Features:            features,
	})
}

func finiteOrZero(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return v
}
