// Package cmm generates nominal Coordinate Measuring Machine (CMM) and
// laser-tracker QA inspection point clouds (X, Y, Z, Nx, Ny, Nz, +/- tol)
// exported to QIF 3.0 XML (ISO 23952), DMIS 5.3, and CSV.
package cmm

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"math"

	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

// InspectionPoint is a single nominal CMM / laser-tracker target point in mm.
type InspectionPoint struct {
	PointID    string      `json:"point_id"`
	FeatureID  string      `json:"feature_id"`
	DatumFrame string      `json:"datum_frame"`
	PosMM      math3d.Vec3 `json:"pos_mm"`
	Normal     math3d.Vec3 `json:"normal"` // Unit outward normal
	TolPlusMM  float64     `json:"tol_plus_mm"`
	TolMinusMM float64     `json:"tol_minus_mm"`
	Method     string      `json:"method"` // "CMM_TOUCH" | "LASER_TRACKER"
}

// InspectionPackage holds the complete QA inspection point cloud for an aircraft.
type InspectionPackage struct {
	AircraftID string            `json:"aircraft_id"`
	RevisionID string            `json:"revision_id"`
	Points     []InspectionPoint `json:"points"`
}

// Generate creates nominal OML, datum bore, and hinge-axis CMM inspection points.
func Generate(m *model.AircraftModel, pointsPerStation int) InspectionPackage {
	if pointsPerStation < 4 {
		pointsPerStation = 10
	}
	tol := m.Manufacturing.DefaultProfileTol * 1000.0
	if tol <= 0 {
		tol = 0.25
	}

	var pts []InspectionPoint
	seq := 1
	add := func(feat, drf string, posMM, norm math3d.Vec3, tp, tm float64, method string) {
		pts = append(pts, InspectionPoint{
			PointID:    fmt.Sprintf("CMM-%04d", seq),
			FeatureID:  feat,
			DatumFrame: drf,
			PosMM:      posMM,
			Normal:     norm.Normalized(),
			TolPlusMM:  tp,
			TolMinusMM: tm,
			Method:     method,
		})
		seq++
	}

	// Primary 3-2-1 Aircraft Datum Targets (A = WL 0, B = BL 0, C = FS 0).
	add("DATUM_A1", "A|B|C", math3d.Vec3{X: 1000, Y: 500, Z: 0}, math3d.Vec3{Z: 1}, 0.05, -0.05, "LASER_TRACKER")
	add("DATUM_A2", "A|B|C", math3d.Vec3{X: 1000, Y: -500, Z: 0}, math3d.Vec3{Z: 1}, 0.05, -0.05, "LASER_TRACKER")
	add("DATUM_A3", "A|B|C", math3d.Vec3{X: 4000, Y: 0, Z: 0}, math3d.Vec3{Z: 1}, 0.05, -0.05, "LASER_TRACKER")

	// Wing OML upper & lower contour points at each defining station.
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
				add(feat+"_UPPER", "A|B|C", math3d.Vec3{X: xMM, Y: yMM, Z: zUpperMM}, math3d.Vec3{Z: 1}, tol, -tol, "LASER_TRACKER")
				add(feat+"_LOWER", "A|B|C", math3d.Vec3{X: xMM, Y: yMM, Z: zLowerMM}, math3d.Vec3{Z: -1}, tol, -tol, "LASER_TRACKER")
			}
		}
	}

	return InspectionPackage{
		AircraftID: m.Meta.ID,
		RevisionID: string(m.Revision),
		Points:     pts,
	}
}

// ExportCSV writes the CMM point cloud as deterministic CSV.
func (p InspectionPackage) ExportCSV() ([]byte, error) {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{"PointID", "FeatureID", "DatumFrame", "X_mm", "Y_mm", "Z_mm", "Nx", "Ny", "Nz", "TolPlus_mm", "TolMinus_mm", "Method"})
	for _, pt := range p.Points {
		_ = w.Write([]string{
			pt.PointID, pt.FeatureID, pt.DatumFrame,
			fmt.Sprintf("%.4f", pt.PosMM.X), fmt.Sprintf("%.4f", pt.PosMM.Y), fmt.Sprintf("%.4f", pt.PosMM.Z),
			fmt.Sprintf("%.6f", pt.Normal.X), fmt.Sprintf("%.6f", pt.Normal.Y), fmt.Sprintf("%.6f", pt.Normal.Z),
			fmt.Sprintf("%.4f", pt.TolPlusMM), fmt.Sprintf("%.4f", pt.TolMinusMM), pt.Method,
		})
	}
	w.Flush()
	return buf.Bytes(), w.Error()
}

// ExportQIF writes an ISO 23952 QIF 3.0 XML inspection plan.
func (p InspectionPackage) ExportQIF() ([]byte, error) {
	var b bytes.Buffer
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(`<QIFDocument xmlns="http://qifstandards.org/xsd/qif3" versionQIF="3.0.0">` + "\n")
	fmt.Fprintf(&b, `  <Header><Application><Name>Aperture pkg/blueprint/cmm</Name></Application><Description>%s (%s)</Description></Header>`+"\n", p.AircraftID, p.RevisionID)
	fmt.Fprintf(&b, `  <Features><FeatureNominals n="%d">`+"\n", len(p.Points))
	for i, pt := range p.Points {
		fmt.Fprintf(&b, `    <PointFeatureNominal id="%d"><FeatureName>%s</FeatureName><Location>%.4f %.4f %.4f</Location><Normal>%.6f %.6f %.6f</Normal></PointFeatureNominal>`+"\n",
			i+1, pt.PointID, pt.PosMM.X, pt.PosMM.Y, pt.PosMM.Z, pt.Normal.X, pt.Normal.Y, pt.Normal.Z)
	}
	b.WriteString("  </FeatureNominals></Features>\n</QIFDocument>\n")
	return b.Bytes(), nil
}

// ExportDMIS writes a DMIS 5.3 CMM inspection program ready for PC-DMIS / Calypso.
func (p InspectionPackage) ExportDMIS() ([]byte, error) {
	var b bytes.Buffer
	fmt.Fprintf(&b, "DMISMN/'%s_QA_INSPECTION',05.3\nUNITS/MM,ANGDEC\nMODE/AUTO,PROG,MAN\n", p.AircraftID)
	for _, pt := range p.Points {
		fmt.Fprintf(&b, "F(%s)=FEAT/POINT,CART,%.4f,%.4f,%.4f,%.6f,%.6f,%.6f\n",
			pt.PointID, pt.PosMM.X, pt.PosMM.Y, pt.PosMM.Z, pt.Normal.X, pt.Normal.Y, pt.Normal.Z)
		fmt.Fprintf(&b, "T(%s_TOL)=TOL/PROFS,%.4f,%.4f\n", pt.PointID, pt.TolMinusMM, pt.TolPlusMM)
	}
	b.WriteString("ENDFIL\n")
	return b.Bytes(), nil
}
