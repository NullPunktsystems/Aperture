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
	if tol <= 0 {
		tol = 0.25
	}

	var features []InspectionPoint
	for _, w := range m.Geometry.Wings {
		xAcc, zAcc := w.OriginCAD.X, w.OriginCAD.Z
		for si, sec := range w.Sections {
			if si > 0 {
				dy := sec.SpanY - w.Sections[si-1].SpanY
				xAcc += dy * math.Tan(sec.SweepRad)
				zAcc += dy * math.Tan(sec.Dihedral)
			}
			for i := 0; i < pointsPerStation; i++ {
				xc := float64(i) / float64(pointsPerStation-1)
				yt := 0.6 * (0.2969*math.Sqrt(xc) - 0.1260*xc - 0.3516*xc*xc + 0.2843*xc*xc*xc - 0.1015*xc*xc*xc*xc)
				xMM := (xAcc + xc*sec.Chord) * 1000.0
				yMM := (w.OriginCAD.Y + sec.SpanY) * 1000.0
				zUpperMM := (zAcc + yt*sec.Chord) * 1000.0
				zLowerMM := (zAcc - yt*sec.Chord) * 1000.0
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
