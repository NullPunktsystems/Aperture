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

	var features []InspectionPoint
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
			}
			sinD, cosD := math.Sincos(dih)
			if si > 0 {
				ds := spanY - finiteOrZero(w.Sections[si-1].SpanY)
				sweep := finiteOrZero(sec.SweepRad)
				if sweep < -1.45 {
					sweep = -1.45
				} else if sweep > 1.45 {
					sweep = 1.45
				}
				xAcc += ds * math.Tan(sweep)
				yAcc += ds * cosD
				zAcc += ds * sinD
			} else {
				yAcc += spanY * cosD
				zAcc += spanY * sinD
			}
			for i := 0; i < pointsPerStation; i++ {
				xc := float64(i) / float64(pointsPerStation-1)
				yt := 0.6 * (0.2969*math.Sqrt(xc) - 0.1260*xc - 0.3516*xc*xc + 0.2843*xc*xc*xc - 0.1015*xc*xc*xc*xc)
				xMM := (xAcc + xc*chord) * 1000.0
				yMM := yAcc * 1000.0
				zUpperMM := (zAcc + yt*chord) * 1000.0
				zLowerMM := (zAcc - yt*chord) * 1000.0
				feat := fmt.Sprintf("%s_STA%02d", w.ID, si)
				features = append(features,
					InspectionPoint{FeatureID: feat + "_UPPER", DatumFrame: "A|B|C", PosMM: math3d.Vec3{X: xMM, Y: yMM, Z: zUpperMM}, Normal: math3d.Vec3{Z: 1}, TolPlusMM: tol, TolMinusMM: -tol, Method: "LASER_TRACKER"},
					InspectionPoint{FeatureID: feat + "_LOWER", DatumFrame: "A|B|C", PosMM: math3d.Vec3{X: xMM, Y: yMM, Z: zLowerMM}, Normal: math3d.Vec3{Z: -1}, TolPlusMM: tol, TolMinusMM: -tol, Method: "LASER_TRACKER"},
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
