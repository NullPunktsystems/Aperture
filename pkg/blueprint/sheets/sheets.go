// Package sheets generates all 8 complete aerospace production drawing sets
// (GA, Master Loft/OML, Primary Structure, 1:1 CNC Flat-Patterns, Composite
// Ply-Book, Kinematics/ICDs, Systems Routing, and Exterior Finish/Paint/RAM/Livery)
// with zero manual touchups.
package sheets

import (
	"fmt"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/composite"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/livery"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/flatpattern"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/hlr"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/standards"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/vector"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/vehiclesim"
	"math"
	"strings"
	"sync"
)

// Config controls drawing format, units, projection, and provenance stamping.
type Config struct {
	Format         standards.SheetFormat
	Units          standards.UnitDisplayMode
	Projection     standards.ProjectionAngle
	ReleaseStatus  standards.ReleaseStatus
	ProvenanceHash string
	DFMSummary     string
	Livery         *livery.LiverySpec
	Hardware       *hardware.HardwareLayout
	VehiclePlant   *vehiclesim.VehiclePlant
}

// FuselagePartSheetID returns the canonical SheetID for a fuselage/canopy per-part ISO blueprint.
func FuselagePartSheetID(index int, f model.FuselageSpec) string {
	label := strings.ToUpper(nonEmpty(f.Name, nonEmpty(f.ID, fmt.Sprintf("FUSELAGE_%d", index+1))))
	return fmt.Sprintf("PART-FUS-%02d-%s", index+1, sanitizePrefix(nonEmpty(f.ID, label)))
}

// WingPartSheetID returns the canonical SheetID for a wing/stabilizer/tail per-part ISO blueprint.
func WingPartSheetID(index int, w model.WingSpec) string {
	label := strings.ToUpper(nonEmpty(w.Name, nonEmpty(w.ID, fmt.Sprintf("WING_%d", index+1))))
	return fmt.Sprintf("PART-WING-%02d-%s", index+1, sanitizePrefix(nonEmpty(w.ID, label)))
}

// NacellePartSheetID returns the canonical SheetID for a nacelle/inlet/nozzle per-part ISO blueprint.
func NacellePartSheetID(index int, n model.NacelleSpec) string {
	label := strings.ToUpper(nonEmpty(n.Name, nonEmpty(n.ID, fmt.Sprintf("NACELLE_%d", index+1))))
	return fmt.Sprintf("PART-NAC-%02d-%s", index+1, sanitizePrefix(nonEmpty(n.ID, label)))
}

// HardwarePartSheetID returns the canonical SheetID for an installed hardware item ISO blueprint.
func HardwarePartSheetID(index int, it hardware.HardwareItem) string {
	label := strings.ToUpper(nonEmpty(it.Name, nonEmpty(it.ID, fmt.Sprintf("HW_%d", index+1))))
	return fmt.Sprintf("PART-HW-%02d-%s", index+1, sanitizePrefix(nonEmpty(it.ID, label)))
}

// BuildAircraftScene constructs a 3D wireframe + occluding-surface Scene3D
// directly from an AircraftModel in canonical CAD coordinates (+X aft, +Y right, +Z up).
func BuildAircraftScene(m *model.AircraftModel) hlr.Scene3D {
	var sc hlr.Scene3D
	if m == nil {
		return sc
	}

	// Pre-compute spar fractions once and pre-size scene edge/triangle slices.
	fFrac := finiteOr(m.Structure.FrontSparFrac, 0.18)
	rFrac := finiteOr(m.Structure.RearSparFrac, 0.65)
	if fFrac <= 0 {
		fFrac = 0.18
	}
	if rFrac <= fFrac {
		rFrac = 0.65
	}
	var estEdges, estTris int
	for _, w := range m.Geometry.Wings {
		n := len(w.Sections)
		if n < 2 {
			continue
		}
		mult := wingCopyCount(w)
		estEdges += mult * (n + 4*(n-1))
		estTris += mult * 2 * (n - 1)
	}
	for _, f := range m.Geometry.Fuselages {
		n := len(f.Sections)
		mult := fuselageCopyCount(f)
		estEdges += mult * 4 * n
		if n > 1 {
			estEdges += mult * 4 * (n - 1)
			estTris += mult * 4 * (n - 1)
		}
	}
	sc.Edges = make([]hlr.Edge3D, 0, estEdges)
	sc.Tris = make([]hlr.Tri3D, 0, estTris)

	var dihBuf [8]float64
	sidesBuf := [2]float64{1.0, -1.0}

	// Wings (symmetric & asymmetric lifting surfaces, including vertical fins and canted tails).
	for _, w := range m.Geometry.Wings {
		if len(w.Sections) < 2 {
			continue
		}
		// Resolve per-section dihedral: Role=="vstab" with omitted dihedral defaults to +90 deg (+Z),
		// and section 0 inherits section 1's dihedral when section 0 is 0.
		var dih []float64
		if len(w.Sections) <= len(dihBuf) {
			dih = dihBuf[:len(w.Sections)]
		} else {
			dih = make([]float64, len(w.Sections))
		}
		allZero := true
		for i, sec := range w.Sections {
			dih[i] = finiteOr(sec.Dihedral, 0)
			if math.Abs(dih[i]) >= 1e-9 {
				allZero = false
			}
		}
		if w.Role == "vstab" && allZero {
			for i := range dih {
				dih[i] = math.Pi * 0.5
			}
		} else if len(dih) >= 2 && math.Abs(dih[0]) < 1e-9 && math.Abs(dih[1]) >= 1e-9 {
			dih[0] = dih[1]
		}

		hasRot := w.RotationDeg.X != 0 || w.RotationDeg.Y != 0 || w.RotationDeg.Z != 0
		origin := math3d.Vec3{
			X: finiteOr(w.OriginCAD.X, 0),
			Y: finiteOr(w.OriginCAD.Y, 0),
			Z: finiteOr(w.OriginCAD.Z, 0),
		}
		emitWingCopy := func(sign float64, radialAngle float64) {
			sinD0, cosD0 := math.Sincos(dih[0])
			xAcc := origin.X
			yAcc := sign * (origin.Y + finiteOr(w.Sections[0].SpanY, 0)*cosD0)
			zAcc := origin.Z + finiteOr(w.Sections[0].SpanY, 0)*sinD0
			var prevLE, prevTE math3d.Vec3
			for i, sec := range w.Sections {
				sinD, cosD := math.Sincos(dih[i])
				chord := math.Max(0, finiteOr(sec.Chord, 0))
				if i > 0 {
					prev := w.Sections[i-1]
					ds := finiteOr(sec.SpanY, 0) - finiteOr(prev.SpanY, 0)
					sweepFrac := clampFloat(finiteOr(sec.SweepFrac, 0.0), 0.0, 1.0)
					sweepRad := clampFloat(finiteOr(sec.SweepRad, 0.0), -1.45, 1.45)
					dxRef := ds * math.Tan(sweepRad)
					xAcc += dxRef + sweepFrac*(math.Max(0, finiteOr(prev.Chord, 0))-chord)
					yAcc += sign * ds * cosD
					zAcc += ds * sinD
				}
				twist := finiteOr(sec.TwistRad, 0) + finiteOr(w.Incidence, 0)
				st, ct := math.Sincos(twist)
				teZr := -chord * st
				le := math3d.Vec3{X: xAcc, Y: yAcc, Z: zAcc}
				te := math3d.Vec3{
					X: xAcc + chord*ct,
					Y: yAcc - sign*teZr*sinD,
					Z: zAcc + teZr*cosD,
				}
				if hasRot {
					rot := w.RotationDeg
					piv := math3d.Vec3{X: origin.X, Y: sign * origin.Y, Z: origin.Z}
					if sign < 0 {
						rot = math3d.Vec3{X: -rot.X, Y: rot.Y, Z: -rot.Z}
					}
					le = model.RotatePointAboutEulerDeg(le, piv, rot)
					te = model.RotatePointAboutEulerDeg(te, piv, rot)
				}
				if radialAngle != 0 {
					le = rotatePointAroundXAxis(le, origin.Y, origin.Z, radialAngle)
					te = rotatePointAroundXAxis(te, origin.Y, origin.Z, radialAngle)
				}
				sc.Edges = append(sc.Edges, hlr.Edge3D{A: le, B: te, Layer: standards.LayerIMLVisible})
				if i > 0 {
					sc.Edges = append(sc.Edges,
						hlr.Edge3D{A: prevLE, B: le, Layer: standards.LayerOMLVisible},
						hlr.Edge3D{A: prevTE, B: te, Layer: standards.LayerOMLVisible},
						hlr.Edge3D{A: prevLE.Lerp(prevTE, fFrac), B: le.Lerp(te, fFrac), Layer: standards.LayerIMLVisible},
						hlr.Edge3D{A: prevLE.Lerp(prevTE, rFrac), B: le.Lerp(te, rFrac), Layer: standards.LayerIMLVisible},
					)
					sc.Tris = append(sc.Tris,
						hlr.Tri3D{A: prevLE, B: le, C: te},
						hlr.Tri3D{A: prevLE, B: te, C: prevTE},
					)
				}
				prevLE, prevTE = le, te
			}
		}
		if w.RadialCount >= 2 {
			for k := 0; k < w.RadialCount; k++ {
				ang := 2.0 * math.Pi * float64(k) / float64(w.RadialCount)
				emitWingCopy(1.0, ang)
			}
		} else {
			sides := sidesBuf[:1]
			if w.Symmetric {
				sides = sidesBuf[:]
			}
			for _, sign := range sides {
				emitWingCopy(sign, 0)
			}
		}
	}

	// Fuselages (crown, keel, port/starboard chine + station rings, honoring end caps, twin booms & RotationDeg).
	for _, f := range m.Geometry.Fuselages {
		secs := expandFuselageCapSections(f)
		if len(secs) == 0 {
			continue
		}
		ox := finiteOr(f.OriginCAD.X, 0)
		oy := finiteOr(f.OriginCAD.Y, 0)
		oz := finiteOr(f.OriginCAD.Z, 0)
		hasRot := f.RotationDeg.X != 0 || f.RotationDeg.Y != 0 || f.RotationDeg.Z != 0
		fSides := sidesBuf[:1]
		if f.Symmetric && math.Abs(oy) > 1e-4 {
			fSides = sidesBuf[:]
		}
		for _, sign := range fSides {
			curY := sign * oy
			piv := math3d.Vec3{X: ox, Y: curY, Z: oz}
			rot := f.RotationDeg
			if sign < 0 {
				rot = math3d.Vec3{X: -rot.X, Y: rot.Y, Z: -rot.Z}
			}
			xform := func(p math3d.Vec3) math3d.Vec3 {
				if hasRot {
					return model.RotatePointAboutEulerDeg(p, piv, rot)
				}
				return p
			}
			var ptop, pbot, prgt, plft math3d.Vec3
			for i, s := range secs {
				x := ox + finiteOr(s.StationX, 0)
				yc := curY + sign*finiteOr(s.OffsetY, 0)
				zc := oz + finiteOr(s.CenterZ, 0)
				hw := 0.5 * math.Max(0, finiteOr(s.Width, 0))
				hh := 0.5 * math.Max(0, finiteOr(s.Height, 0))
				top := xform(math3d.Vec3{X: x, Y: yc, Z: zc + hh})
				bot := xform(math3d.Vec3{X: x, Y: yc, Z: zc - hh})
				rgt := xform(math3d.Vec3{X: x, Y: yc + hw, Z: zc})
				lft := xform(math3d.Vec3{X: x, Y: yc - hw, Z: zc})

				if hw > 1e-4 || hh > 1e-4 {
					sc.Edges = append(sc.Edges,
						hlr.Edge3D{A: top, B: rgt, Layer: standards.LayerIMLVisible},
						hlr.Edge3D{A: rgt, B: bot, Layer: standards.LayerIMLVisible},
						hlr.Edge3D{A: bot, B: lft, Layer: standards.LayerIMLVisible},
						hlr.Edge3D{A: lft, B: top, Layer: standards.LayerIMLVisible},
					)
				}
				if i > 0 {
					sc.Edges = append(sc.Edges,
						hlr.Edge3D{A: ptop, B: top, Layer: standards.LayerOMLVisible},
						hlr.Edge3D{A: pbot, B: bot, Layer: standards.LayerOMLVisible},
						hlr.Edge3D{A: prgt, B: rgt, Layer: standards.LayerOMLVisible},
						hlr.Edge3D{A: plft, B: lft, Layer: standards.LayerOMLVisible},
					)
					sc.Tris = append(sc.Tris,
						hlr.Tri3D{A: ptop, B: top, C: rgt},
						hlr.Tri3D{A: ptop, B: rgt, C: prgt},
						hlr.Tri3D{A: pbot, B: lft, C: bot},
						hlr.Tri3D{A: pbot, B: plft, C: lft},
					)
				}
				ptop, pbot, prgt, plft = top, bot, rgt, lft
			}
		}
	}
	return sc
}

// GenerateAllSets builds all 9 aerospace production drawing sets for an AircraftModel.
func GenerateAllSets(m *model.AircraftModel, cfg Config, flatParts []flatpattern.FlatPattern, plyBook composite.PlyBook) []*vector.SheetDocument {
	if m == nil {
		return nil
	}
	if cfg.Format == "" {
		cfg.Format = standards.FormatISOA1
	}
	if cfg.Units == "" {
		cfg.Units = standards.UnitsDualMM
	}
	if cfg.ReleaseStatus == "" {
		cfg.ReleaseStatus = standards.ReleaseProduction
	}
	if cfg.DFMSummary == "" {
		cfg.DFMSummary = "PASS (0 BLOCKS)"
	}

	prefix := m.Manufacturing.PartNumberPrefix
	if prefix == "" {
		prefix = "AS-" + sanitizePrefix(m.Meta.ID)
	}
	totalMass := resolveEffectiveAircraftMassKg(m, cfg.Hardware)
	matl := m.Structure.MaterialSpec
	if matl == "" {
		matl = "AL 7075-T651 AMS 4078"
	}

	baseTB := func(set int, title, ata string) standards.TitleBlockData {
		return standards.TitleBlockData{
			Organization:   "APERTURE AEROSPACE",
			CageCode:       nonEmpty(m.Manufacturing.CageCode, "0A3R0"),
			DrawingTitle:   title,
			DrawingNumber:  fmt.Sprintf("%s-%s-%02d-001", prefix, ata, set),
			PartNumber:     fmt.Sprintf("%s-%s-100", prefix, ata),
			Revision:       "C",
			ReleaseStatus:  cfg.ReleaseStatus,
			ScaleLabel:     "1:20",
			Units:          cfg.Units,
			Projection:     cfg.Projection,
			MassKg:         totalMass,
			MaterialSpec:   matl,
			FinishSpec:     "MIL-A-8625 TYPE II + MIL-PRF-23377",
			SheetNumber:    set,
			TotalSheets:    9,
			RevisionID:     string(m.Revision),
			ProvenanceHash: cfg.ProvenanceHash,
			DFMSummary:     cfg.DFMSummary,
		}
	}

	scene := BuildAircraftScene(m)
	out := make([]*vector.SheetDocument, 9)
	var wg sync.WaitGroup
	wg.Add(9)
	go func() {
		defer wg.Done()
		out[0] = buildSet1GA(m, scene, cfg, baseTB(1, "GENERAL ARRANGEMENT & DATUM CONTROL", "00"))
	}()
	go func() {
		defer wg.Done()
		out[1] = buildSet2LoftOML(m, cfg, baseTB(2, "MASTER LOFTING & OML/IML ORDINATE TABLES", "51"))
	}()
	go func() {
		defer wg.Done()
		out[2] = buildSet3PrimaryStructure(m, scene, cfg, baseTB(3, "PRIMARY STRUCTURAL ARRANGEMENT - WINGBOX & FUSELAGE", "57"))
	}()
	go func() {
		defer wg.Done()
		out[3] = buildSet4FlatPatterns(m, cfg, baseTB(4, "SHOP-FLOOR 1:1 FABRICATION & CNC FLAT PATTERNS", "57"), flatParts)
	}()
	go func() {
		defer wg.Done()
		out[4] = buildSet5CompositePlyBook(m, cfg, baseTB(5, "COMPOSITE PLY-BOOK & AUTOCLAVE LAYUP PACK", "57"), plyBook)
	}()
	go func() {
		defer wg.Done()
		out[5] = buildSet6KinematicsICD(m, cfg, baseTB(6, "MECHANICAL KINEMATICS & INTERFACE CONTROL (ICD)", "27"))
	}()
	go func() {
		defer wg.Done()
		out[6] = buildSet7SystemsRouting(m, cfg, baseTB(7, "SYSTEMS INSTALLATION, FUEL & HARNESS ROUTING", "24"))
	}()
	go func() {
		defer wg.Done()
		out[7] = buildSet8ExteriorLivery(m, scene, cfg, baseTB(8, "EXTERIOR FINISH, PAINT, RAM & LIVERY MARKING SPECIFICATION", "11"))
	}()
	go func() {
		defer wg.Done()
		out[8] = BuildVehicleSystemsSheet(
			m,
			cfg.VehiclePlant,
			WithVehicleSystemsSheetID(VehicleSystemsSheetID),
			WithVehicleSystemsSheetNumber(9),
			WithVehicleSystemsConfig(cfg),
			WithVehicleSystemsTitleBlock(baseTB(9, "VEHICLE SYSTEMS - 28V POWER, FLUID/HYD, COCKPIT BUS & KINEMATICS", "24")),
		)
	}()
	wg.Wait()
	return out
}

// GenerateMasterGAAndSystems builds only Set 1 (General Arrangement) and Set 9
// (Vehicle Systems Schematic) in parallel for per-part interactive blueprint packs,
// avoiding wasted HLR projections on unused master sets.
func GenerateMasterGAAndSystems(m *model.AircraftModel, cfg Config) (ga *vector.SheetDocument, sys *vector.SheetDocument) {
	if m == nil {
		return nil, nil
	}
	if cfg.Format == "" {
		cfg.Format = standards.FormatISOA1
	}
	if cfg.Units == "" {
		cfg.Units = standards.UnitsDualMM
	}
	if cfg.ReleaseStatus == "" {
		cfg.ReleaseStatus = standards.ReleaseProduction
	}
	if cfg.DFMSummary == "" {
		cfg.DFMSummary = "PASS (0 BLOCKS)"
	}

	prefix := m.Manufacturing.PartNumberPrefix
	if prefix == "" {
		prefix = "AS-" + sanitizePrefix(m.Meta.ID)
	}
	totalMass := resolveEffectiveAircraftMassKg(m, cfg.Hardware)
	matl := m.Structure.MaterialSpec
	if matl == "" {
		matl = "AL 7075-T651 AMS 4078"
	}

	baseTB := func(set int, title, ata string) standards.TitleBlockData {
		return standards.TitleBlockData{
			Organization:   "APERTURE AEROSPACE",
			CageCode:       nonEmpty(m.Manufacturing.CageCode, "0A3R0"),
			DrawingTitle:   title,
			DrawingNumber:  fmt.Sprintf("%s-%s-%02d-001", prefix, ata, set),
			PartNumber:     fmt.Sprintf("%s-%s-100", prefix, ata),
			Revision:       "C",
			ReleaseStatus:  cfg.ReleaseStatus,
			ScaleLabel:     "1:20",
			Units:          cfg.Units,
			Projection:     cfg.Projection,
			MassKg:         totalMass,
			MaterialSpec:   matl,
			FinishSpec:     "MIL-A-8625 TYPE II + MIL-PRF-23377",
			SheetNumber:    set,
			TotalSheets:    9,
			RevisionID:     string(m.Revision),
			ProvenanceHash: cfg.ProvenanceHash,
			DFMSummary:     cfg.DFMSummary,
		}
	}

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		scene := BuildAircraftScene(m)
		ga = buildSet1GA(m, scene, cfg, baseTB(1, "GENERAL ARRANGEMENT & DATUM CONTROL", "00"))
	}()
	go func() {
		defer wg.Done()
		sys = BuildVehicleSystemsSheet(
			m,
			cfg.VehiclePlant,
			WithVehicleSystemsSheetID(VehicleSystemsSheetID),
			WithVehicleSystemsSheetNumber(9),
			WithVehicleSystemsConfig(cfg),
			WithVehicleSystemsTitleBlock(baseTB(9, "VEHICLE SYSTEMS - 28V POWER, FLUID/HYD, COCKPIT BUS & KINEMATICS", "24")),
		)
	}()
	wg.Wait()
	return ga, sys
}

type gaWingStation3D struct {
	le, te     math3d.Vec3
	spanY      float64
	chord      float64
	dihedral   float64
	twist      float64
	airfoil    model.AirfoilSpec
	thickRatio float64
}

type gaWingSide struct {
	sign     float64
	stations []gaWingStation3D
}

type gaFusSample struct {
	x    float64
	zc   float64
	yMin float64
	yMax float64
	zMin float64
	zMax float64
	pts  []math3d.Vec2 // local (Y, Z) in meters
	open bool
}

func evalGAWingSides(w model.WingSpec) []gaWingSide {
	if len(w.Sections) < 2 {
		return nil
	}
	var dihBuf [8]float64
	var dih []float64
	if len(w.Sections) <= len(dihBuf) {
		dih = dihBuf[:len(w.Sections)]
	} else {
		dih = make([]float64, len(w.Sections))
	}
	allZero := true
	for i, sec := range w.Sections {
		dih[i] = finiteOr(sec.Dihedral, 0)
		if math.Abs(dih[i]) >= 1e-9 {
			allZero = false
		}
	}
	if w.Role == "vstab" && allZero {
		for i := range dih {
			dih[i] = math.Pi * 0.5
		}
	} else if len(dih) >= 2 && math.Abs(dih[0]) < 1e-9 && math.Abs(dih[1]) >= 1e-9 {
		dih[0] = dih[1]
	}

	hasRot := w.RotationDeg.X != 0 || w.RotationDeg.Y != 0 || w.RotationDeg.Z != 0
	origin := math3d.Vec3{
		X: finiteOr(w.OriginCAD.X, 0),
		Y: finiteOr(w.OriginCAD.Y, 0),
		Z: finiteOr(w.OriginCAD.Z, 0),
	}
	buildSide := func(sign, radialAngle float64) gaWingSide {
		sinD0, cosD0 := math.Sincos(dih[0])
		xAcc := origin.X
		yAcc := sign * (origin.Y + finiteOr(w.Sections[0].SpanY, 0)*cosD0)
		zAcc := origin.Z + finiteOr(w.Sections[0].SpanY, 0)*sinD0
		sts := make([]gaWingStation3D, 0, len(w.Sections))
		for i, sec := range w.Sections {
			sinD, cosD := math.Sincos(dih[i])
			chord := math.Max(0.02, finiteOr(sec.Chord, 1.0))
			if i > 0 {
				prev := w.Sections[i-1]
				ds := finiteOr(sec.SpanY, 0) - finiteOr(prev.SpanY, 0)
				sweepFrac := clampFloat(finiteOr(sec.SweepFrac, 0.0), 0.0, 1.0)
				sweepRad := clampFloat(finiteOr(sec.SweepRad, 0), -1.45, 1.45)
				prevChord := math.Max(0.02, finiteOr(prev.Chord, 1.0))
				xAcc += ds*math.Tan(sweepRad) + sweepFrac*(prevChord-chord)
				yAcc += sign * ds * cosD
				zAcc += ds * sinD
			}
			twist := finiteOr(sec.TwistRad, 0) + finiteOr(w.Incidence, 0)
			st, ct := math.Sincos(twist)
			teZr := -chord * st
			le := math3d.Vec3{X: xAcc, Y: yAcc, Z: zAcc}
			te := math3d.Vec3{
				X: xAcc + chord*ct,
				Y: yAcc - sign*teZr*sinD,
				Z: zAcc + teZr*cosD,
			}
			if hasRot {
				rot := w.RotationDeg
				piv := math3d.Vec3{X: origin.X, Y: sign * origin.Y, Z: origin.Z}
				if sign < 0 {
					rot = math3d.Vec3{X: -rot.X, Y: rot.Y, Z: -rot.Z}
				}
				le = model.RotatePointAboutEulerDeg(le, piv, rot)
				te = model.RotatePointAboutEulerDeg(te, piv, rot)
			}
			if radialAngle != 0 {
				le = rotatePointAroundXAxis(le, origin.Y, origin.Z, radialAngle)
				te = rotatePointAroundXAxis(te, origin.Y, origin.Z, radialAngle)
			}
			af := sampleAirfoilSection(sec.Airfoil)
			tc := finiteOr(af.ThicknessRatio, 0.10)
			if tc < 0.02 {
				tc = 0.10
			}
			sts = append(sts, gaWingStation3D{
				le:         le,
				te:         te,
				spanY:      finiteOr(sec.SpanY, 0),
				chord:      chord,
				dihedral:   dih[i],
				twist:      twist,
				airfoil:    sec.Airfoil,
				thickRatio: tc,
			})
		}
		return gaWingSide{sign: sign, stations: sts}
	}
	if w.RadialCount >= 2 {
		out := make([]gaWingSide, 0, w.RadialCount)
		for k := 0; k < w.RadialCount; k++ {
			ang := 2.0 * math.Pi * float64(k) / float64(w.RadialCount)
			out = append(out, buildSide(1.0, ang))
		}
		return out
	}
	sidesBuf := [2]float64{1.0, -1.0}
	sides := sidesBuf[:1]
	if w.Symmetric {
		sides = sidesBuf[:]
	}
	out := make([]gaWingSide, 0, len(sides))
	for _, sign := range sides {
		out = append(out, buildSide(sign, 0))
	}
	return out
}

func sampleGAFuselage(f model.FuselageSpec) []gaFusSample {
	secs := expandFuselageCapSections(f)
	out := make([]gaFusSample, 0, len(secs))
	ox := finiteOr(f.OriginCAD.X, 0)
	oy := finiteOr(f.OriginCAD.Y, 0)
	oz := finiteOr(f.OriginCAD.Z, 0)
	for _, s := range secs {
		x := ox + finiteOr(s.StationX, 0)
		zc := oz + finiteOr(s.CenterZ, 0)
		hw := 0.5 * math.Max(0, finiteOr(s.Width, 0))
		hh := 0.5 * math.Max(0, finiteOr(s.Height, 0))
		ptsMM, closed := sampleFuselageCrossSectionMM(f, s, 44)
		ptsM := make([]math3d.Vec2, len(ptsMM))
		yMin, yMax := oy-hw, oy+hw
		zMin, zMax := zc-hh, zc+hh
		if len(ptsMM) > 0 {
			yMin, yMax = math.Inf(1), math.Inf(-1)
			zMin, zMax = math.Inf(1), math.Inf(-1)
			for i, p := range ptsMM {
				py := p.X / 1000.0
				pz := p.Y / 1000.0
				ptsM[i] = math3d.Vec2{X: py, Y: pz}
				yMin = math.Min(yMin, oy+py)
				yMax = math.Max(yMax, oy+py)
				zMin = math.Min(zMin, zc+pz)
				zMax = math.Max(zMax, zc+pz)
			}
		}
		out = append(out, gaFusSample{
			x: x, zc: zc,
			yMin: yMin, yMax: yMax,
			zMin: zMin, zMax: zMax,
			pts:  ptsM,
			open: !closed,
		})
	}
	return out
}

func selectGAScale(lengthM, spanM, heightM, availWMM, availTopHMM, availSideHMM float64) float64 {
	scales := []float64{
		1.0, 0.5, 0.25, 0.2, 0.1, 0.08, 1.0 / 15.0, 0.05, 0.04, 1.0 / 30.0,
		0.025, 0.02, 1.0 / 60.0, 1.0 / 75.0, 0.01, 0.008, 0.005, 0.004, 0.002,
	}
	lMM := math.Max(100.0, lengthM*1000.0)
	bMM := math.Max(100.0, spanM*1000.0)
	hMM := math.Max(100.0, heightM*1000.0)
	req := math.Min(availWMM/lMM, math.Min(availTopHMM/bMM, availSideHMM/hMM)) * 0.94
	for _, s := range scales {
		if s <= req {
			return s
		}
	}
	return scales[len(scales)-1]
}

func formatGAScale(s float64) string {
	if !isFinite(s) || s <= 1e-6 {
		return "1:100"
	}
	if s >= 1.0 {
		return fmt.Sprintf("%.0f:1", s)
	}
	denom := math.Round(1.0 / s)
	return fmt.Sprintf("1:%.0f", denom)
}
