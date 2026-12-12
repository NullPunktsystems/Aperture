// Package sheets generates all 8 complete aerospace production drawing sets
// (GA, Master Loft/OML, Primary Structure, 1:1 CNC Flat-Patterns, Composite
// Ply-Book, Kinematics/ICDs, Systems Routing, and Exterior Finish/Paint/RAM/Livery)
// with zero manual touchups.
package sheets

import (
	"fmt"
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/blueprint/composite"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/dfm"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/flatpattern"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/hlr"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/layout"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/standards"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/vector"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/livery"
	"github.com/NullPunktsystems/Gongjang-core/pkg/materials"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/vehiclesim"
	"github.com/NullPunktsystems/Aperture/pkg/model"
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

	// Wings (symmetric & asymmetric lifting surfaces, including vertical fins and canted tails).
	for _, w := range m.Geometry.Wings {
		if len(w.Sections) < 2 {
			continue
		}
		// Resolve per-section dihedral: Role=="vstab" with omitted dihedral defaults to +90 deg (+Z),
		// and section 0 inherits section 1's dihedral when section 0 is 0.
		dih := make([]float64, len(w.Sections))
		allZero := true
		for i, sec := range w.Sections {
			dih[i] = sec.Dihedral
			if math.Abs(sec.Dihedral) >= 1e-9 {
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

		sides := []float64{1.0}
		if w.Symmetric {
			sides = []float64{1.0, -1.0}
		}
		for _, sign := range sides {
			sinD0, cosD0 := math.Sincos(dih[0])
			xAcc := w.OriginCAD.X
			yAcc := sign * (w.OriginCAD.Y + w.Sections[0].SpanY*cosD0)
			zAcc := w.OriginCAD.Z + w.Sections[0].SpanY*sinD0
			var prevLE, prevTE math3d.Vec3
			for i, sec := range w.Sections {
				sinD, cosD := math.Sincos(dih[i])
				if i > 0 {
					prev := w.Sections[i-1]
					ds := finiteOr(sec.SpanY, 0) - finiteOr(prev.SpanY, 0)
					sweepFrac := clampFloat(finiteOr(sec.SweepFrac, 0.0), 0.0, 1.0)
					sweepRad := clampFloat(finiteOr(sec.SweepRad, 0.0), -1.45, 1.45)
					dxRef := ds * math.Tan(sweepRad)
					xAcc += dxRef + sweepFrac*(finiteOr(prev.Chord, 0)-finiteOr(sec.Chord, 0))
					yAcc += sign * ds * cosD
					zAcc += ds * sinD
				}
				twist := sec.TwistRad + w.Incidence
				st, ct := math.Sincos(twist)
				teZr := -sec.Chord * st
				le := math3d.Vec3{X: xAcc, Y: yAcc, Z: zAcc}
				te := math3d.Vec3{
					X: xAcc + sec.Chord*ct,
					Y: yAcc - sign*teZr*sinD,
					Z: zAcc + teZr*cosD,
				}
				sc.Edges = append(sc.Edges, hlr.Edge3D{A: le, B: te, Layer: standards.LayerIMLVisible})
				if i > 0 {
					sc.Edges = append(sc.Edges,
						hlr.Edge3D{A: prevLE, B: le, Layer: standards.LayerOMLVisible},
						hlr.Edge3D{A: prevTE, B: te, Layer: standards.LayerOMLVisible},
					)
					// Front & rear spar lines on IML layer.
					fFrac := m.Structure.FrontSparFrac
					rFrac := m.Structure.RearSparFrac
					if fFrac <= 0 {
						fFrac = 0.18
					}
					if rFrac <= fFrac {
						rFrac = 0.65
					}
					sc.Edges = append(sc.Edges,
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
	}

	// Fuselages (crown, keel, port/starboard chine + station rings).
	for _, f := range m.Geometry.Fuselages {
		for i, s := range f.Sections {
			x := f.OriginCAD.X + s.StationX
			zc := f.OriginCAD.Z + s.CenterZ
			hw := 0.5 * s.Width
			hh := 0.5 * s.Height
			top := math3d.Vec3{X: x, Y: f.OriginCAD.Y, Z: zc + hh}
			bot := math3d.Vec3{X: x, Y: f.OriginCAD.Y, Z: zc - hh}
			rgt := math3d.Vec3{X: x, Y: f.OriginCAD.Y + hw, Z: zc}
			lft := math3d.Vec3{X: x, Y: f.OriginCAD.Y - hw, Z: zc}

			if hw > 1e-4 || hh > 1e-4 {
				sc.Edges = append(sc.Edges,
					hlr.Edge3D{A: top, B: rgt, Layer: standards.LayerIMLVisible},
					hlr.Edge3D{A: rgt, B: bot, Layer: standards.LayerIMLVisible},
					hlr.Edge3D{A: bot, B: lft, Layer: standards.LayerIMLVisible},
					hlr.Edge3D{A: lft, B: top, Layer: standards.LayerIMLVisible},
				)
			}
			if i > 0 {
				ps := f.Sections[i-1]
				px := f.OriginCAD.X + ps.StationX
				pzc := f.OriginCAD.Z + ps.CenterZ
				phw, phh := 0.5*ps.Width, 0.5*ps.Height
				ptop := math3d.Vec3{X: px, Y: f.OriginCAD.Y, Z: pzc + phh}
				pbot := math3d.Vec3{X: px, Y: f.OriginCAD.Y, Z: pzc - phh}
				prgt := math3d.Vec3{X: px, Y: f.OriginCAD.Y + phw, Z: pzc}
				plft := math3d.Vec3{X: px, Y: f.OriginCAD.Y - phw, Z: pzc}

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
	return []*vector.SheetDocument{
		buildSet1GA(m, scene, cfg, baseTB(1, "GENERAL ARRANGEMENT & DATUM CONTROL", "00")),
		buildSet2LoftOML(m, cfg, baseTB(2, "MASTER LOFTING & OML/IML ORDINATE TABLES", "51")),
		buildSet3PrimaryStructure(m, scene, cfg, baseTB(3, "PRIMARY STRUCTURAL ARRANGEMENT - WINGBOX & FUSELAGE", "57")),
		buildSet4FlatPatterns(m, cfg, baseTB(4, "SHOP-FLOOR 1:1 FABRICATION & CNC FLAT PATTERNS", "57"), flatParts),
		buildSet5CompositePlyBook(m, cfg, baseTB(5, "COMPOSITE PLY-BOOK & AUTOCLAVE LAYUP PACK", "57"), plyBook),
		buildSet6KinematicsICD(m, cfg, baseTB(6, "MECHANICAL KINEMATICS & INTERFACE CONTROL (ICD)", "27")),
		buildSet7SystemsRouting(m, cfg, baseTB(7, "SYSTEMS INSTALLATION, FUEL & HARNESS ROUTING", "24")),
		buildSet8ExteriorLivery(m, scene, cfg, baseTB(8, "EXTERIOR FINISH, PAINT, RAM & LIVERY MARKING SPECIFICATION", "11")),
		BuildVehicleSystemsSheet(
			m,
			cfg.VehiclePlant,
			WithVehicleSystemsSheetID(VehicleSystemsSheetID),
			WithVehicleSystemsSheetNumber(9),
			WithVehicleSystemsConfig(cfg),
			WithVehicleSystemsTitleBlock(baseTB(9, "VEHICLE SYSTEMS - 28V POWER, FLUID/HYD, COCKPIT BUS & KINEMATICS", "24")),
		),
	}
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
	dih := make([]float64, len(w.Sections))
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

	sides := []float64{1.0}
	if w.Symmetric {
		sides = []float64{1.0, -1.0}
	}
	out := make([]gaWingSide, 0, len(sides))
	for _, sign := range sides {
		sinD0, cosD0 := math.Sincos(dih[0])
		xAcc := finiteOr(w.OriginCAD.X, 0)
		yAcc := sign * (finiteOr(w.OriginCAD.Y, 0) + finiteOr(w.Sections[0].SpanY, 0)*cosD0)
		zAcc := finiteOr(w.OriginCAD.Z, 0) + finiteOr(w.Sections[0].SpanY, 0)*sinD0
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
		out = append(out, gaWingSide{sign: sign, stations: sts})
	}
	return out
}

func sampleGAFuselage(f model.FuselageSpec) []gaFusSample {
	secs := sortedFuselageSections(f.Sections)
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

func buildSet1GA(m *model.AircraftModel, _ hlr.Scene3D, cfg Config, tb standards.TitleBlockData) *vector.SheetDocument {
	spec := standards.GetSheetSpec(cfg.Format)
	x0, y0, x1, y1 := spec.PrintableRect()
	drawW := x1 - x0
	drawH := y1 - y0
	// Scale typography proportionally to ISO A1 (841mm wide); on A1 primary dims are >= 5.0 mm.
	tScale := clampFloat(spec.WidthMM/841.0, 0.55, 1.35)
	dimH := 5.0 * tScale
	titleH := 5.6 * tScale
	lblH := 3.6 * tScale

	// 1. Sample full airframe geometry and exact 3D bounding box.
	fusSamples := make([][]gaFusSample, len(m.Geometry.Fuselages))
	wingSides := make([][]gaWingSide, len(m.Geometry.Wings))

	minX, maxX := math.Inf(1), math.Inf(-1)
	minY, maxY := math.Inf(1), math.Inf(-1)
	minZ, maxZ := math.Inf(1), math.Inf(-1)
	expand := func(x, y, z float64) {
		if !isFinite(x) || !isFinite(y) || !isFinite(z) {
			return
		}
		minX = math.Min(minX, x)
		maxX = math.Max(maxX, x)
		minY = math.Min(minY, y)
		maxY = math.Max(maxY, y)
		minZ = math.Min(minZ, z)
		maxZ = math.Max(maxZ, z)
	}

	for i, f := range m.Geometry.Fuselages {
		samps := sampleGAFuselage(f)
		fusSamples[i] = samps
		for _, sp := range samps {
			expand(sp.x, sp.yMin, sp.zMin)
			expand(sp.x, sp.yMax, sp.zMax)
		}
	}
	for i, w := range m.Geometry.Wings {
		sides := evalGAWingSides(w)
		wingSides[i] = sides
		for _, sd := range sides {
			for _, st := range sd.stations {
				expand(st.le.X, st.le.Y, st.le.Z)
				expand(st.te.X, st.te.Y, st.te.Z)
			}
		}
	}
	for _, nac := range m.Geometry.Nacelles {
		ys := []float64{finiteOr(nac.OriginCAD.Y, 0)}
		if nac.Symmetric && math.Abs(ys[0]) > 1e-4 {
			ys = append(ys, -ys[0])
		}
		r := 0.5 * math.Max(finiteOr(nac.MaxDia, 0.5), math.Max(finiteOr(nac.InletDia, 0.4), finiteOr(nac.ExitDia, 0.4)))
		for _, y := range ys {
			expand(nac.OriginCAD.X, y-r, nac.OriginCAD.Z-r)
			expand(nac.OriginCAD.X+math.Max(0.2, finiteOr(nac.Length, 1.0)), y+r, nac.OriginCAD.Z+r)
		}
	}
	for _, st := range m.Geometry.Stores {
		ys := []float64{finiteOr(st.MountCAD.Y, 0)}
		if st.Symmetric && math.Abs(ys[0]) > 1e-4 {
			ys = append(ys, -ys[0])
		}
		r := 0.5 * math.Max(0.05, finiteOr(st.Diameter, 0.2))
		for _, y := range ys {
			expand(st.MountCAD.X, y-r, st.MountCAD.Z-r)
			expand(st.MountCAD.X+math.Max(0.2, finiteOr(st.Length, 1.0)), y+r, st.MountCAD.Z+r)
		}
	}
	if math.IsInf(minX, 1) {
		minX, maxX, minY, maxY, minZ, maxZ = 0, 14, -5, 5, -1.5, 3.0
	}

	lengthM := math.Max(0.5, maxX-minX)
	spanM := math.Max(0.5, maxY-minY)
	heightM := math.Max(0.3, maxZ-minZ)
	midY := 0.5 * (minY + maxY)
	midZ := 0.5 * (minZ + maxZ)

	// 2. Partition ISO A1 sheet into rich non-overlapping zones (~72% active drawing coverage).
	// Left column: Top Planform (upper), Port Side Elevation (lower, X-aligned), Graphic Scale Bar (bottom).
	// Right column: Front View (upper), Fuselage Cross-Sections 1-1..6-6 & Wing Airfoils A-A..C-C (mid), Spec Table (above Title Block).
	leftX0 := x0 + 22.0*tScale
	leftX1 := x0 + drawW*0.585
	rightX0 := x0 + drawW*0.605
	rightX1 := x1 - 6.0*tScale

	topZoneY0 := y0 + drawH*0.43
	topZoneY1 := y1 - 24.0*tScale
	sideZoneY0 := y0 + 44.0*tScale
	sideZoneY1 := y0 + drawH*0.40

	availW := (leftX1 - leftX0) - 48.0*tScale
	availTopH := (topZoneY1 - topZoneY0) - 34.0*tScale
	availSideH := (sideZoneY1 - sideZoneY0) - 34.0*tScale

	scale := selectGAScale(lengthM, spanM, heightM, availW, availTopH, availSideH)
	mmPerM := 1000.0 * scale
	tb.ScaleLabel = formatGAScale(scale)

	doc := vector.NewSheetDocument("SET01-GA-001", 1, cfg.Format, tb)
	occ := &layout.OccupancyIndex{}

	// Light zone divider hairline separating orthographic main views (left) from front/sections/specs (right).
	doc.AddLine(standards.LayerHatch, x0+drawW*0.595, y0+70.0*tScale, x0+drawW*0.595, y1-18.0*tScale)

	// Exact aligned origins for Top and Side views (same X so nose & tail line up vertically).
	viewLeftX := leftX0 + 26.0*tScale + 0.5*(availW-lengthM*mmPerM)
	topCenterY := 0.5*(topZoneY0+topZoneY1) - 2.0*tScale
	sideCenterY := 0.5*(sideZoneY0+sideZoneY1) - 1.0*tScale

	mapTop := func(xM, yM float64) math3d.Vec2 {
		return math3d.Vec2{
			X: viewLeftX + (xM-minX)*mmPerM,
			Y: topCenterY - (yM-midY)*mmPerM,
		}
	}
	mapSide := func(xM, zM float64) math3d.Vec2 {
		return math3d.Vec2{
			X: viewLeftX + (xM-minX)*mmPerM,
			Y: sideCenterY + (zM-midZ)*mmPerM,
		}
	}

	// Front View & Aft View origins (top-right zone split cleanly into Front + Aft side-by-side).
	frontZoneY0 := y0 + drawH*0.64
	frontZoneY1 := y1 - 24.0*tScale
	rightW := rightX1 - rightX0
	faBoxW := rightW*0.48 - 10.0*tScale
	frontAvailH := (frontZoneY1 - frontZoneY0) - 28.0*tScale
	frontScale := selectGAScale(spanM, spanM, heightM, faBoxW, faBoxW, frontAvailH)
	frontMMPerM := 1000.0 * frontScale
	frontCX := rightX0 + rightW*0.24
	aftCX := rightX0 + rightW*0.76
	frontCY := 0.5*(frontZoneY0+frontZoneY1) - 2.0*tScale
	mapFront := func(yM, zM float64) math3d.Vec2 {
		return math3d.Vec2{
			X: frontCX - (yM-midY)*frontMMPerM,
			Y: frontCY + (zM-midZ)*frontMMPerM,
		}
	}
	mapAft := func(yM, zM float64) math3d.Vec2 {
		return math3d.Vec2{
			X: aftCX + (yM-midY)*frontMMPerM,
			Y: frontCY + (zM-midZ)*frontMMPerM,
		}
	}

	// Helper to register clickable hit regions with a small padding margin for easy clicking.
	prefix := m.Manufacturing.PartNumberPrefix
	if prefix == "" {
		prefix = "AS-" + sanitizePrefix(m.Meta.ID)
	}
	recordHit := func(partID, partName, partNum, category, sheetID string, pts []math3d.Vec2) {
		if len(pts) == 0 {
			return
		}
		bb := vector.BBox2D{MinX: math.Inf(1), MinY: math.Inf(1), MaxX: math.Inf(-1), MaxY: math.Inf(-1)}
		for _, p := range pts {
			bb.MinX = math.Min(bb.MinX, p.X)
			bb.MinY = math.Min(bb.MinY, p.Y)
			bb.MaxX = math.Max(bb.MaxX, p.X)
			bb.MaxY = math.Max(bb.MaxY, p.Y)
		}
		pad := 2.0 * tScale
		bb.MinX -= pad
		bb.MinY -= pad
		bb.MaxX += pad
		bb.MaxY += pad
		doc.AddPartHitRegion(vector.PartHitRegion{
			PartID:        partID,
			PartName:      partName,
			PartNumber:    partNum,
			Category:      category,
			TargetSheetID: sheetID,
			BoundsMM:      bb,
		})
	}

	// =========================================================================
	// VIEW 1: TOP PLANFORM VIEW (FS / BL)
	// =========================================================================
	// Longitudinal centerline CL (dash-dot).
	clA := mapTop(minX-0.06*lengthM, 0)
	clB := mapTop(maxX+0.06*lengthM, 0)
	doc.AddLine(standards.LayerCenterline, clA.X, clA.Y, clB.X, clB.Y)
	doc.AddText(standards.LayerCenterline, clA.X-2.0*tScale, clA.Y-1.5*tScale, 3.6*tScale, vector.AlignRight, "CL", true)

	// Draw wings in Top Planform (bold 0.70mm OML + dashed spars/ribs + 0.35mm control surfaces).
	fFrac := m.Structure.FrontSparFrac
	rFrac := m.Structure.RearSparFrac
	if fFrac <= 0 || fFrac >= 0.5 {
		fFrac = 0.18
	}
	if rFrac <= fFrac || rFrac >= 0.9 {
		rFrac = 0.65
	}

	// Pre-build fuselage & nacelle 2D blocker polygons in Top Planform for true Hidden-Line Removal (HLR)
	// at wing/canard/tail roots so OML wing edges clip cleanly at the fuselage-wing junction instead of
	// running solid through the fuselage centerline.
	primaryFusIdx := 0
	primaryFusLen := -1.0
	var topBlockerPolys [][]math3d.Vec2
	var canopyFusIdx = -1
	for fi, f := range m.Geometry.Fuselages {
		samps := fusSamples[fi]
		if len(samps) < 2 {
			continue
		}
		if f.IsCanopy() {
			if canopyFusIdx < 0 {
				canopyFusIdx = fi
			}
			continue
		}
		fLen := samps[len(samps)-1].x - samps[0].x
		if fLen > primaryFusLen {
			primaryFusLen = fLen
			primaryFusIdx = fi
		}
		poly := make([]math3d.Vec2, 0, len(samps)*2)
		for _, sp := range samps {
			poly = append(poly, mapTop(sp.x, sp.yMax))
		}
		for j := len(samps) - 1; j >= 0; j-- {
			poly = append(poly, mapTop(samps[j].x, samps[j].yMin))
		}
		if len(poly) >= 3 {
			topBlockerPolys = append(topBlockerPolys, poly)
		}
	}
	for _, nac := range m.Geometry.Nacelles {
		ys := []float64{finiteOr(nac.OriginCAD.Y, 0)}
		if nac.Symmetric && math.Abs(ys[0]) > 1e-4 {
			ys = append(ys, -ys[0])
		}
		l := math.Max(0.2, finiteOr(nac.Length, 1.0))
		ri := 0.5 * math.Max(0.1, finiteOr(nac.InletDia, 0.5))
		re := 0.5 * math.Max(0.1, finiteOr(nac.ExitDia, 0.45))
		for _, y := range ys {
			topBlockerPolys = append(topBlockerPolys, []math3d.Vec2{
				mapTop(nac.OriginCAD.X, y+ri),
				mapTop(nac.OriginCAD.X+l, y+re),
				mapTop(nac.OriginCAD.X+l, y-re),
				mapTop(nac.OriginCAD.X, y-ri),
			})
		}
	}

	var mainWing *model.WingSpec
	var mainWingIdx = -1
	var hasCanard, hasVTail, hasForwardSweep bool
	var canardPtTop, vtailPtTop math3d.Vec2
	var tailSpanM float64
	var tailXMid float64
	for wi, w := range m.Geometry.Wings {
		if (w.Role == "main_wing" || mainWing == nil) && len(w.Sections) >= 2 {
			wCopy := w
			mainWing = &wCopy
			mainWingIdx = wi
			if len(w.Sections) >= 2 && w.Sections[1].SweepRad < -0.05 {
				hasForwardSweep = true
			}
		}
		sides := wingSides[wi]
		sheetID := WingPartSheetID(wi, w)
		partNum := fmt.Sprintf("%s-WNG%02d", prefix, wi+1)
		cat := "wing"
		if w.Role == "hstab" || w.Role == "vstab" || w.Role == "vtail" {
			cat = "tail"
		}
		for sideIdx, sd := range sides {
			if len(sd.stations) < 2 {
				continue
			}
			// Skip pure 90-deg vertical fin in top planform (only draw spine line).
			if math.Abs(math.Cos(sd.stations[len(sd.stations)-1].dihedral)) < 0.08 {
				a := mapTop(sd.stations[0].le.X, sd.stations[0].le.Y)
				b := mapTop(sd.stations[0].te.X, sd.stations[0].te.Y)
				doc.AddLine(standards.LayerOMLVisible, a.X, a.Y, b.X, b.Y)
				continue
			}

			// Track canard & V-tail/hstab locations for dimensioning & callouts.
			if sideIdx == 0 && w.Role == "canard" {
				hasCanard = true
				cLE, cTE := interpGAWingStation(sd.stations, 0.55)
				canardPtTop = mapTop(0.5*(cLE.X+cTE.X), 0.5*(cLE.Y+cTE.Y))
			}
			if w.Role == "hstab" || w.Role == "vtail" {
				tipY := math.Abs(sd.stations[len(sd.stations)-1].le.Y)
				if 2.0*tipY > tailSpanM {
					tailSpanM = 2.0 * tipY
					tailXMid = 0.5 * (sd.stations[len(sd.stations)-1].le.X + sd.stations[len(sd.stations)-1].te.X)
				}
				if sideIdx == 0 && (w.Role == "vtail" || math.Abs(sd.stations[len(sd.stations)-1].dihedral) > 0.25) {
					hasVTail = true
					tLE, tTE := interpGAWingStation(sd.stations, 0.55)
					vtailPtTop = mapTop(0.5*(tLE.X+tTE.X), 0.5*(tLE.Y+tTE.Y))
				}
			}

			// Outer closed OML contour: LE root->tip, TE tip->root, with true HLR clipping
			// against fuselage & nacelle blockers (buried roots suppressed on clean external GA).
			poly := make([]math3d.Vec2, 0, len(sd.stations)*2)
			for _, st := range sd.stations {
				poly = append(poly, mapTop(st.le.X, st.le.Y))
			}
			for j := len(sd.stations) - 1; j >= 0; j-- {
				poly = append(poly, mapTop(sd.stations[j].te.X, sd.stations[j].te.Y))
			}
			addHLRClippedPolyline(doc, poly, true, topBlockerPolys, standards.LayerOMLVisible, "")
			recordHit(nonEmpty(w.ID, fmt.Sprintf("WING_%d", wi+1)), nonEmpty(w.Name, w.ID), partNum, cat, sheetID, poly)

			// Wing-body root splice fairing & wingtip nav-light / ECM fairing pods.
			tipSt := sd.stations[len(sd.stations)-1]
			if w.Role == "main_wing" {
				// Wingtip ECM/nav-light fairing rail parallel to tip chord.
				tipDir := sd.sign
				ecmRail := []math3d.Vec2{
					mapTop(tipSt.le.X-0.08*tipSt.chord, tipSt.le.Y+tipDir*0.03),
					mapTop(tipSt.le.X+0.12*tipSt.chord, tipSt.le.Y+tipDir*0.09),
					mapTop(tipSt.te.X+0.10*tipSt.chord, tipSt.te.Y+tipDir*0.09),
					mapTop(tipSt.te.X+0.18*tipSt.chord, tipSt.te.Y+tipDir*0.03),
				}
				doc.AddPolyline(standards.LayerIMLVisible, ecmRail, false)
				// Root splice fillet seam parallel to fuselage junction.
				rLE, rTE := interpGAWingStation(sd.stations, 0.06)
				addHLRClippedLine(doc, mapTop(rLE.X, rLE.Y), mapTop(rTE.X, rTE.Y), topBlockerPolys, standards.LayerIMLVisible, "")
			}

			// Control surface outlines, hinge lines, and actuator fairing teardrops (0.35mm medium solid).
			drewCtrl := false
			for _, cs := range m.Geometry.Controls {
				if cs.ParentID != w.ID {
					continue
				}
				drewCtrl = true
				drawGAWingControlTopClipped(doc, sd.stations, cs, mapTop, topBlockerPolys)
			}
			// If main wing or hstab/vtail has no explicit controls, draw realistic trailing-edge flaperon/ruddervator hinge line.
			if !drewCtrl && (w.Role == "main_wing" || w.Role == "hstab" || w.Role == "vtail") {
				drawGAWingControlTopClipped(doc, sd.stations, model.ControlSurfaceSpec{
					EtaIn: 0.14, EtaOut: 0.90, HingeFracIn: 0.74, HingeFracOut: 0.74,
				}, mapTop, topBlockerPolys)
			}
			// Leading-edge maneuver flap/slat hinge line + chordwise break on fighter main wings.
			if w.Role == "main_wing" && isMilitaryFighterModel(m) {
				drawGAWingControlTopClipped(doc, sd.stations, model.ControlSurfaceSpec{
					EtaIn: 0.12, EtaOut: 0.92, HingeFracIn: 0.14, HingeFracOut: 0.14,
				}, mapTop, topBlockerPolys)
				// Mid-span slat/flaperon panel split seams & 3 actuator fairing teardrops along TE hinge.
				for _, etaAct := range []float64{0.28, 0.54, 0.78} {
					aLE, aTE := interpGAWingStation(sd.stations, etaAct)
					hPt := aLE.Lerp(aTE, 0.74)
					cLen := math.Hypot(aTE.X-aLE.X, aTE.Y-aLE.Y)
					pH := mapTop(hPt.X, hPt.Y)
					if !pointInAnyPoly2D(pH, topBlockerPolys) {
						fLen := math.Max(2.2*tScale, cLen*0.09*mmPerM)
						fWid := math.Max(0.75*tScale, fLen*0.24)
						doc.AddPolyline(standards.LayerIMLVisible, []math3d.Vec2{
							{X: pH.X - fLen*0.35, Y: pH.Y},
							{X: pH.X + fLen*0.10, Y: pH.Y + fWid},
							{X: pH.X + fLen*0.75, Y: pH.Y},
							{X: pH.X + fLen*0.10, Y: pH.Y - fWid},
						}, true)
					}
				}
			}
		}
	}

	// Draw fuselages & canopies in Top Planform (smooth multi-point OML + dense skin panel seams,
	// radome hinge, pitot probe, dorsal access hatches, NACA cooling louvres, cockpit interior & nozzle petals).
	for fi, f := range m.Geometry.Fuselages {
		samps := fusSamples[fi]
		if len(samps) < 2 {
			continue
		}
		poly := make([]math3d.Vec2, 0, len(samps)*2)
		for _, sp := range samps {
			poly = append(poly, mapTop(sp.x, sp.yMax))
		}
		for j := len(samps) - 1; j >= 0; j-- {
			poly = append(poly, mapTop(samps[j].x, samps[j].yMin))
		}
		layer := standards.LayerOMLVisible
		cat := "fuselage"
		if f.IsCanopy() {
			layer = standards.LayerIMLVisible
			cat = "canopy"
		}
		doc.AddPolyline(layer, poly, true)
		partNum := fmt.Sprintf("%s-FUS%02d", prefix, fi+1)
		recordHit(nonEmpty(f.ID, fmt.Sprintf("FUS_%d", fi+1)), nonEmpty(f.Name, f.ID), partNum, cat, FuselagePartSheetID(fi, f), poly)

		if f.IsCanopy() {
			// Canopy windshield arch bow, sill latch line, ACES II headrest & HUD combiner in Top Planform.
			drawGACanopyInteriorTop(doc, samps, mapTop)
			continue
		}

		// Dense structural station frame seams every ~1.35 m along primary fuselage & radome hinge seam.
		drawGAFuselageSkinDetailTop(doc, samps, fi == primaryFusIdx, isMilitaryFighterModel(m), mapTop, tScale)
	}
	// If no separate canopy fuselage exists on a fighter, draw crisp cockpit sill + ACES II + HUD on primary fuselage.
	if canopyFusIdx < 0 && isMilitaryFighterModel(m) && primaryFusIdx < len(fusSamples) && len(fusSamples[primaryFusIdx]) >= 2 {
		drawGAFallbackCockpitTop(doc, fusSamples[primaryFusIdx], mapTop)
	}

	// Draw nacelles & external stores in Top Planform (with Caret/DSI splitter plates & nozzle petals).
	for ni, nac := range m.Geometry.Nacelles {
		ys := []float64{finiteOr(nac.OriginCAD.Y, 0)}
		if nac.Symmetric && math.Abs(ys[0]) > 1e-4 {
			ys = append(ys, -ys[0])
		}
		l := math.Max(0.2, finiteOr(nac.Length, 1.0))
		ri := 0.5 * math.Max(0.1, finiteOr(nac.InletDia, 0.5))
		re := 0.5 * math.Max(0.1, finiteOr(nac.ExitDia, 0.45))
		partNum := fmt.Sprintf("%s-NAC%02d", prefix, ni+1)
		sheetID := NacellePartSheetID(ni, nac)
		for _, y := range ys {
			poly := []math3d.Vec2{
				mapTop(nac.OriginCAD.X, y+ri),
				mapTop(nac.OriginCAD.X+l, y+re),
				mapTop(nac.OriginCAD.X+l, y-re),
				mapTop(nac.OriginCAD.X, y-ri),
			}
			// Exterior nacelles draw OML/IML with intake splitter & exhaust petals;
			// buried internal ducts are suppressed on Sheet 1 GA (shown in SEC 1-1..6-6 & Sheet 32).
			nacCenter := mapTop(nac.OriginCAD.X+0.5*l, y)
			insidePrimary := len(topBlockerPolys) > 0 && pointInPolygon2D(nacCenter, topBlockerPolys[0])
			if !insidePrimary {
				doc.AddPolyline(standards.LayerOMLVisible, poly, true)
				// Caret/DSI boundary-layer splitter lip.
				pLipA := mapTop(nac.OriginCAD.X-0.06*l, y+ri*0.92)
				pLipB := mapTop(nac.OriginCAD.X+0.08*l, y-ri*0.92)
				doc.AddLine(standards.LayerIMLVisible, pLipA.X, pLipA.Y, pLipB.X, pLipB.Y)
				// Aft turkey-feather nozzle petals on nacelle.
				for k := 1; k <= 4; k++ {
					fr := float64(k) / 5.0
					y0n := lerp(y-lerp(ri, re, 0.86), y+lerp(ri, re, 0.86), fr)
					y1n := lerp(y-re, y+re, fr)
					a := mapTop(nac.OriginCAD.X+0.86*l, y0n)
					b := mapTop(nac.OriginCAD.X+l, y1n)
					doc.AddLine(standards.LayerIMLVisible, a.X, a.Y, b.X, b.Y)
				}
			}
			recordHit(nonEmpty(nac.ID, fmt.Sprintf("NAC_%d", ni+1)), nonEmpty(nac.Name, nac.ID), partNum, "nacelle", sheetID, poly)
		}
	}
	for _, st := range m.Geometry.Stores {
		ys := []float64{finiteOr(st.MountCAD.Y, 0)}
		if st.Symmetric && math.Abs(ys[0]) > 1e-4 {
			ys = append(ys, -ys[0])
		}
		l := math.Max(0.2, finiteOr(st.Length, 1.0))
		r := 0.5 * math.Max(0.05, finiteOr(st.Diameter, 0.2))
		for _, y := range ys {
			poly := []math3d.Vec2{
				mapTop(st.MountCAD.X, y),
				mapTop(st.MountCAD.X+0.15*l, y+r),
				mapTop(st.MountCAD.X+l, y+r*0.85),
				mapTop(st.MountCAD.X+l, y-r*0.85),
				mapTop(st.MountCAD.X+0.15*l, y-r),
			}
			doc.AddPolyline(standards.LayerIMLVisible, poly, true)
		}
	}

	// Register clickable PartHitRegions for installed hardware items (interactive drill-down to
	// per-part ISO sheets) WITHOUT cluttering Sheet 1 GA with internal wireframe bleed-through.
	if cfg.Hardware != nil && len(cfg.Hardware.Items) > 0 {
		for hi, it := range cfg.Hardware.Items {
			sheetID := HardwarePartSheetID(hi, it)
			partNum := fmt.Sprintf("%s-HW%02d", prefix, hi+1)
			for _, bb := range it.InstanceBBoxes() {
				topPts := []math3d.Vec2{
					mapTop(bb.Min.X, bb.Min.Y),
					mapTop(bb.Max.X, bb.Min.Y),
					mapTop(bb.Max.X, bb.Max.Y),
					mapTop(bb.Min.X, bb.Max.Y),
				}
				recordHit(nonEmpty(it.ID, fmt.Sprintf("HW_%d", hi+1)), nonEmpty(it.Name, it.ID), partNum, "hardware", sheetID, topPts)

				sidePts := []math3d.Vec2{
					mapSide(bb.Min.X, bb.Min.Z),
					mapSide(bb.Max.X, bb.Min.Z),
					mapSide(bb.Max.X, bb.Max.Z),
					mapSide(bb.Min.X, bb.Max.Z),
				}
				recordHit(nonEmpty(it.ID, fmt.Sprintf("HW_%d", hi+1)), nonEmpty(it.Name, it.ID), partNum, "hardware", sheetID, sidePts)
			}
		}
	}

	// Compute 6 Fuselage Station Cut Coordinates (1-1 .. 6-6); per ISO 128 these vertical
	// bulkhead cuts are drawn strictly vertically on PORT SIDE ELEVATION (below), NOT Top Planform.
	cutFracs := []float64{0.12, 0.26, 0.42, 0.58, 0.74, 0.88}
	cutStationsM := make([]float64, 0, 6)
	primSamps := []gaFusSample(nil)
	if len(fusSamples) > primaryFusIdx {
		primSamps = fusSamples[primaryFusIdx]
	}
	fusMinX, fusMaxX := minX, maxX
	if len(primSamps) >= 2 {
		fusMinX = primSamps[0].x
		fusMaxX = primSamps[len(primSamps)-1].x
	}
	for _, frac := range cutFracs {
		cutStationsM = append(cutStationsM, fusMinX+frac*(fusMaxX-fusMinX))
	}
	dimLenY := topCenterY + 0.5*spanM*mmPerM + 14.0*tScale
	if dimLenY > topZoneY1-10.0*tScale {
		dimLenY = topZoneY1 - 10.0*tScale
	}

	// Streamwise airfoil cutting-plane lines (A-A, B-B, C-C) on Top Planform,
	// drawn strictly parallel to the FS (X) axis across the starboard main wing at root/mid/tip.
	if mainWing != nil && mainWingIdx >= 0 && len(wingSides[mainWingIdx]) > 0 {
		sd := wingSides[mainWingIdx][0]
		wingLabels := []string{"A", "B", "C"}
		wingEtas := []float64{0.00, 0.50, 1.00}
		for k, eta := range wingEtas {
			le, te := interpGAWingStation(sd.stations, eta)
			yCut := 0.5 * (le.Y + te.Y)
			pLE := mapTop(le.X, yCut)
			pTE := mapTop(te.X, yCut)
			doc.AddCuttingPlaneLine(
				math3d.Vec2{X: pLE.X - 4.0*tScale, Y: pLE.Y},
				math3d.Vec2{X: pTE.X + 4.0*tScale, Y: pLE.Y},
				math3d.Vec2{X: 0, Y: 1}, // look inboard toward CL
				wingLabels[k], 4.0*tScale,
			)
		}
	}

	// =========================================================================
	// VIEW 2: PORT SIDE ELEVATION VIEW (FS / WL) — X-ALIGNED BELOW TOP VIEW
	// =========================================================================
	wlA := mapSide(minX-0.06*lengthM, 0)
	wlB := mapSide(maxX+0.06*lengthM, 0)
	doc.AddLine(standards.LayerCenterline, wlA.X, wlA.Y, wlB.X, wlB.Y)
	doc.AddText(standards.LayerCenterline, wlA.X-2.0*tScale, wlA.Y-1.5*tScale, 3.4*tScale, vector.AlignRight, "WL 0", true)

	// Draw fuselages & canopies in Side Elevation with rich aerospace skin, cockpit, and mechanical detail.
	for fi, f := range m.Geometry.Fuselages {
		samps := fusSamples[fi]
		if len(samps) < 2 {
			continue
		}
		poly := make([]math3d.Vec2, 0, len(samps)*2)
		for _, sp := range samps {
			poly = append(poly, mapSide(sp.x, sp.zMax))
		}
		for j := len(samps) - 1; j >= 0; j-- {
			poly = append(poly, mapSide(samps[j].x, samps[j].zMin))
		}
		doc.AddPolyline(standards.LayerOMLVisible, poly, true)
		partNum := fmt.Sprintf("%s-FUS%02d", prefix, fi+1)
		cat := "fuselage"
		if f.IsCanopy() {
			cat = "canopy"
		}
		recordHit(nonEmpty(f.ID, fmt.Sprintf("FUS_%d", fi+1)), nonEmpty(f.Name, f.ID), partNum, cat, FuselagePartSheetID(fi, f), poly)

		if f.IsCanopy() {
			drawGACanopyInteriorSide(doc, samps, mapSide)
			continue
		}
		drawGAFuselageSkinDetailSide(doc, samps, fi == primaryFusIdx, isMilitaryFighterModel(m), mapSide, tScale)
	}
	if canopyFusIdx < 0 && isMilitaryFighterModel(m) && primaryFusIdx < len(fusSamples) && len(fusSamples[primaryFusIdx]) >= 2 {
		drawGAFallbackCockpitSide(doc, fusSamples[primaryFusIdx], mapSide)
	}

	// ISO 128 Vertical Fuselage Section-Cut Planes (1-1 .. 6-6) strictly vertical on Port Side Elevation.
	sideCutMaxTop := sideZoneY1 - 10.0*tScale
	sideCutMinBot := sideZoneY0 + 13.0*tScale
	minCutLabelY := sideCutMinBot - 5.0*tScale
	for idx, xM := range cutStationsM {
		_, _, zLo, zHi, ok := evalGAFusBoundsAtX(primSamps, xM)
		if !ok {
			zLo, zHi = minZ, maxZ
		}
		// Account for canopy / vertical tail height near xM so arrows clear OML cleanly.
		for fi, f := range m.Geometry.Fuselages {
			if fi == primaryFusIdx {
				continue
			}
			if _, _, cLo, cHi, okC := evalGAFusBoundsAtX(fusSamples[fi], xM); okC && f.IsCanopy() {
				zHi = math.Max(zHi, cHi)
				zLo = math.Min(zLo, cLo)
			}
		}
		cx := viewLeftX + (xM-minX)*mmPerM
		yTop := math.Min(sideCutMaxTop, mapSide(xM, zHi).Y+9.0*tScale)
		yBot := math.Max(sideCutMinBot, mapSide(xM, zLo).Y-9.0*tScale)
		if lblY := yBot - 5.0*tScale; lblY < minCutLabelY {
			minCutLabelY = lblY
		}
		doc.AddCuttingPlaneLine(
			math3d.Vec2{X: cx, Y: yBot},
			math3d.Vec2{X: cx, Y: yTop},
			math3d.Vec2{X: 1, Y: 0}, // look aft (+X)
			fmt.Sprintf("%d", idx+1), 4.0*tScale,
		)
	}

	// Draw wings & tails in Side Elevation.
	for wi, w := range m.Geometry.Wings {
		sides := wingSides[wi]
		if len(sides) == 0 || len(sides[0].stations) < 2 {
			continue
		}
		sd := sides[0]
		sheetID := WingPartSheetID(wi, w)
		partNum := fmt.Sprintf("%s-WNG%02d", prefix, wi+1)
		cat := "wing"
		if w.Role == "hstab" || w.Role == "vstab" || w.Role == "vtail" {
			cat = "tail"
		}
		tipDih := math.Abs(sd.stations[len(sd.stations)-1].dihedral)
		if tipDih > 0.25 {
			// Vertical fin or canted V-tail: full side elevation profile + rudder hinge line + rib lines.
			poly := make([]math3d.Vec2, 0, len(sd.stations)*2)
			for _, st := range sd.stations {
				poly = append(poly, mapSide(st.le.X, st.le.Z))
			}
			for j := len(sd.stations) - 1; j >= 0; j-- {
				poly = append(poly, mapSide(sd.stations[j].te.X, sd.stations[j].te.Z))
			}
			doc.AddPolyline(standards.LayerOMLVisible, poly, true)
			recordHit(nonEmpty(w.ID, fmt.Sprintf("WING_%d", wi+1)), nonEmpty(w.Name, w.ID), partNum, cat, sheetID, poly)
			// Rudder / ruddervator hinge line at 70% chord (exterior functional seam only).
			r0 := sd.stations[0].le.Lerp(sd.stations[0].te, 0.70)
			r1 := sd.stations[len(sd.stations)-1].le.Lerp(sd.stations[len(sd.stations)-1].te, 0.70)
			p0, p1 := mapSide(r0.X, r0.Z), mapSide(r1.X, r1.Z)
			doc.AddLine(standards.LayerIMLVisible, p0.X, p0.Y, p1.X, p1.Y)
		} else {
			// Horizontal wing / stabilator: exact root airfoil contour in side elevation.
			root := sd.stations[0]
			af := sampleAirfoilSection(root.airfoil)
			afPoly := make([]math3d.Vec2, 0, len(af.Upper)+len(af.Lower))
			for _, pt := range af.Upper {
				afPoly = append(afPoly, mapSide(root.le.X+pt.X*root.chord, root.le.Z+pt.Y*root.chord))
			}
			for j := len(af.Lower) - 1; j >= 0; j-- {
				pt := af.Lower[j]
				afPoly = append(afPoly, mapSide(root.le.X+pt.X*root.chord, root.le.Z+pt.Y*root.chord))
			}
			doc.AddPolyline(standards.LayerOMLVisible, afPoly, true)
			recordHit(nonEmpty(w.ID, fmt.Sprintf("WING_%d", wi+1)), nonEmpty(w.Name, w.ID), partNum, cat, sheetID, afPoly)
		}
	}

	// Draw nacelles & stores in Side Elevation (internal ducts dashed; exterior nacelles medium IML with splitter & petals).
	for _, nac := range m.Geometry.Nacelles {
		l := math.Max(0.2, finiteOr(nac.Length, 1.0))
		ri := 0.5 * math.Max(0.1, finiteOr(nac.InletDia, 0.5))
		re := 0.5 * math.Max(0.1, finiteOr(nac.ExitDia, 0.45))
		poly := []math3d.Vec2{
			mapSide(nac.OriginCAD.X, nac.OriginCAD.Z+ri),
			mapSide(nac.OriginCAD.X+l, nac.OriginCAD.Z+re),
			mapSide(nac.OriginCAD.X+l, nac.OriginCAD.Z-re),
			mapSide(nac.OriginCAD.X, nac.OriginCAD.Z-ri),
		}
		_, _, zLo, zHi, okZ := evalGAFusBoundsAtX(primSamps, nac.OriginCAD.X+0.5*l)
		insideFus := okZ && nac.OriginCAD.Z > zLo+0.15 && nac.OriginCAD.Z < zHi-0.15 && math.Abs(nac.OriginCAD.Y) < 0.35
		if !insideFus {
			doc.AddPolyline(standards.LayerOMLVisible, poly, true)
			// Intake boundary-layer splitter ramp.
			sA := mapSide(nac.OriginCAD.X-0.05*l, nac.OriginCAD.Z+ri*0.92)
			sB := mapSide(nac.OriginCAD.X+0.09*l, nac.OriginCAD.Z-ri*0.92)
			doc.AddLine(standards.LayerIMLVisible, sA.X, sA.Y, sB.X, sB.Y)
			for k := 1; k <= 3; k++ {
				fr := float64(k) / 4.0
				z0n := lerp(nac.OriginCAD.Z-lerp(ri, re, 0.85), nac.OriginCAD.Z+lerp(ri, re, 0.85), fr)
				z1n := lerp(nac.OriginCAD.Z-re, nac.OriginCAD.Z+re, fr)
				a := mapSide(nac.OriginCAD.X+0.85*l, z0n)
				b := mapSide(nac.OriginCAD.X+l, z1n)
				doc.AddLine(standards.LayerIMLVisible, a.X, a.Y, b.X, b.Y)
			}
		}
	}
	for _, st := range m.Geometry.Stores {
		l := math.Max(0.2, finiteOr(st.Length, 1.0))
		r := 0.5 * math.Max(0.05, finiteOr(st.Diameter, 0.2))
		doc.AddPolyline(standards.LayerIMLVisible, []math3d.Vec2{
			mapSide(st.MountCAD.X, st.MountCAD.Z),
			mapSide(st.MountCAD.X+0.15*l, st.MountCAD.Z+r),
			mapSide(st.MountCAD.X+l, st.MountCAD.Z+r*0.85),
			mapSide(st.MountCAD.X+l, st.MountCAD.Z-r*0.85),
			mapSide(st.MountCAD.X+0.15*l, st.MountCAD.Z-r),
		}, true)
	}

	// Aerospace CG / MRC quadrant target symbol AND Aerodynamic Neutral Point (NP) triangle marker on Side Elevation.
	feasMetrics := computeSheetFeasibilityMetrics(m, cfg.Hardware, tb.MassKg)
	cgX := feasMetrics.cgXM
	cgZ := finiteOr(m.Ref.MRCCAD.Z, midZ)
	cgPt := mapSide(cgX, cgZ)
	drawCGTargetSymbol(doc, cgPt.X, cgPt.Y, 3.6*tScale)

	npX := feasMetrics.npXM
	npPt := mapSide(npX, cgZ)
	drawNPMarkerSymbol(doc, npPt.X, npPt.Y, 3.6*tScale, tScale)

	// =========================================================================
	// VIEW 3: FRONT VIEW (BL / WL) & VIEW 4: AFT VIEW (NOZZLES / BL-WL)
	// WITH TRUE DEPTH-ORDERED 2D POLYGON OCCLUSION (ZERO BLEED-THROUGH NOZZLES)
	// =========================================================================
	// Vertical separator hairline between Front View and Aft View.
	doc.AddLine(standards.LayerHatch, rightX0+rightW*0.50, frontZoneY0+4.0*tScale, rightX0+rightW*0.50, frontZoneY1-4.0*tScale)

	// Shared crosshairs for Front View & Aft View.
	fCL0 := mapFront(0, minZ-0.12*heightM)
	fCL1 := mapFront(0, maxZ+0.12*heightM)
	doc.AddLine(standards.LayerCenterline, fCL0.X, fCL0.Y, fCL1.X, fCL1.Y)
	fWL0 := mapFront(minY-0.06*spanM, 0)
	fWL1 := mapFront(maxY+0.06*spanM, 0)
	doc.AddLine(standards.LayerCenterline, fWL0.X, fWL0.Y, fWL1.X, fWL1.Y)

	aCL0 := mapAft(0, minZ-0.12*heightM)
	aCL1 := mapAft(0, maxZ+0.12*heightM)
	doc.AddLine(standards.LayerCenterline, aCL0.X, aCL0.Y, aCL1.X, aCL1.Y)
	aWL0 := mapAft(minY-0.06*spanM, 0)
	aWL1 := mapAft(maxY+0.06*spanM, 0)
	doc.AddLine(standards.LayerCenterline, aWL0.X, aWL0.Y, aWL1.X, aWL1.Y)

	// Build primary fuselage & canopy 2D occlusion polygons in Front View & Aft View.
	var frontFusBlockers [][]math3d.Vec2
	var aftFusBlockers [][]math3d.Vec2
	var primFrontMaxSample gaFusSample
	var primFrontMaxFound bool
	var primOriginY float64
	for fi, f := range m.Geometry.Fuselages {
		samps := fusSamples[fi]
		if len(samps) == 0 {
			continue
		}
		best := samps[0]
		bestArea := -1.0
		for _, sp := range samps {
			a := (sp.yMax - sp.yMin) * (sp.zMax - sp.zMin)
			if a > bestArea {
				bestArea = a
				best = sp
			}
		}
		if len(best.pts) < 3 {
			continue
		}
		oy := finiteOr(f.OriginCAD.Y, 0)
		fPoly := make([]math3d.Vec2, len(best.pts))
		aPoly := make([]math3d.Vec2, len(best.pts))
		for i, p := range best.pts {
			fPoly[i] = mapFront(oy+p.X, best.zc+p.Y)
			aPoly[i] = mapAft(oy+p.X, best.zc+p.Y)
		}
		if !f.IsCanopy() {
			frontFusBlockers = append(frontFusBlockers, fPoly)
			aftFusBlockers = append(aftFusBlockers, aPoly)
			if fi == primaryFusIdx {
				primFrontMaxSample = best
				primFrontMaxFound = true
				primOriginY = oy
			}
		}
	}

	// Front & Aft View wings, canards, and tails — clipped against cumulative fuselage occlusion polygons!
	for wi, w := range m.Geometry.Wings {
		sheetID := WingPartSheetID(wi, w)
		partNum := fmt.Sprintf("%s-WNG%02d", prefix, wi+1)
		cat := "wing"
		if w.Role == "hstab" || w.Role == "vstab" || w.Role == "vtail" {
			cat = "tail"
		}
		for _, sd := range wingSides[wi] {
			if len(sd.stations) < 2 {
				continue
			}
			fPoly := make([]math3d.Vec2, 0, len(sd.stations)*2)
			aPoly := make([]math3d.Vec2, 0, len(sd.stations)*2)
			for _, st := range sd.stations {
				halfT := 0.5 * st.thickRatio * st.chord
				nx := -sd.sign * math.Sin(st.dihedral)
				nz := math.Cos(st.dihedral)
				fPoly = append(fPoly, mapFront(st.le.Y+nx*halfT, st.le.Z+nz*halfT))
				aPoly = append(aPoly, mapAft(st.le.Y+nx*halfT, st.le.Z+nz*halfT))
			}
			for j := len(sd.stations) - 1; j >= 0; j-- {
				st := sd.stations[j]
				halfT := 0.5 * st.thickRatio * st.chord
				nx := -sd.sign * math.Sin(st.dihedral)
				nz := math.Cos(st.dihedral)
				fPoly = append(fPoly, mapFront(st.le.Y-nx*halfT, st.le.Z-nz*halfT))
				aPoly = append(aPoly, mapAft(st.le.Y-nx*halfT, st.le.Z-nz*halfT))
			}
			addHLRClippedPolyline(doc, fPoly, true, frontFusBlockers, standards.LayerOMLVisible, "")
			addHLRClippedPolyline(doc, aPoly, true, aftFusBlockers, standards.LayerOMLVisible, "")
			recordHit(nonEmpty(w.ID, fmt.Sprintf("WING_%d", wi+1)), nonEmpty(w.Name, w.ID), partNum, cat, sheetID, fPoly)
		}
	}

	// Draw Front & Aft fuselage + canopy OML silhouettes (canopy clipped outside fuselage body).
	for fi, f := range m.Geometry.Fuselages {
		samps := fusSamples[fi]
		if len(samps) == 0 {
			continue
		}
		best := samps[0]
		bestArea := -1.0
		for _, sp := range samps {
			a := (sp.yMax - sp.yMin) * (sp.zMax - sp.zMin)
			if a > bestArea {
				bestArea = a
				best = sp
			}
		}
		if len(best.pts) < 3 {
			continue
		}
		oy := finiteOr(f.OriginCAD.Y, 0)
		fPoly := make([]math3d.Vec2, len(best.pts))
		aPoly := make([]math3d.Vec2, len(best.pts))
		for i, p := range best.pts {
			fPoly[i] = mapFront(oy+p.X, best.zc+p.Y)
			aPoly[i] = mapAft(oy+p.X, best.zc+p.Y)
		}
		if f.IsCanopy() {
			addHLRClippedPolyline(doc, fPoly, !best.open, frontFusBlockers, standards.LayerOMLVisible, "")
			addHLRClippedPolyline(doc, aPoly, !best.open, aftFusBlockers, standards.LayerOMLVisible, "")
			// Canopy windshield arch bow + HUD glass combiner inside Front View canopy.
			cCenter := mapFront(oy, best.zc)
			cH := (best.zMax - best.zc) * frontMMPerM
			cW := 0.5 * (best.yMax - best.yMin) * frontMMPerM
			if cH > 2.0*tScale && cW > 2.0*tScale {
				doc.AddArc(standards.LayerIMLVisible, cCenter.X, cCenter.Y, math.Min(cW, cH)*0.72, 0.25*math.Pi, 0.75*math.Pi)
				// HUD combiner trapezoid.
				doc.AddRect(standards.LayerIMLVisible, cCenter.X-cW*0.26, cCenter.Y+cH*0.18, cW*0.52, cH*0.36)
			}
		} else {
			doc.AddPolyline(standards.LayerOMLVisible, fPoly, !best.open)
			doc.AddPolyline(standards.LayerOMLVisible, aPoly, !best.open)
		}
		partNum := fmt.Sprintf("%s-FUS%02d", prefix, fi+1)
		cat := "fuselage"
		if f.IsCanopy() {
			cat = "canopy"
		}
		recordHit(nonEmpty(f.ID, fmt.Sprintf("FUS_%d", fi+1)), nonEmpty(f.Name, f.ID), partNum, cat, FuselagePartSheetID(fi, f), fPoly)
	}

	// Front View forward fuselage details (nose radome seam, EOTS chin window, ventral IWB & gear doors,
	// and forward intake openings with concentric fan/compressor spinner rings — NEVER aft nozzles!).
	if primFrontMaxFound {
		fw := (primFrontMaxSample.yMax - primFrontMaxSample.yMin) * frontMMPerM
		fh := (primFrontMaxSample.zMax - primFrontMaxSample.zMin) * frontMMPerM
		fc := mapFront(primOriginY, primFrontMaxSample.zc)
		// Forward nose radome concentric contour (solid forward bulkhead).
		radR := math.Min(fw, fh) * 0.24
		if radR > 1.8*tScale {
			doc.AddCircle(standards.LayerIMLVisible, fc.X, fc.Y, radR)
			doc.AddCircle(standards.LayerIMLVisible, fc.X, fc.Y, radR*0.25)
		}
		if isMilitaryFighterModel(m) {
			// EOTS chin sensor diamond bezel & ventral weapons bay / gear door seams.
			eotsY := fc.Y - fh*0.36
			eotsW := math.Max(1.8*tScale, fw*0.12)
			eotsH := math.Max(1.4*tScale, fh*0.09)
			doc.AddPolyline(standards.LayerIMLVisible, []math3d.Vec2{
				{X: fc.X, Y: eotsY + eotsH},
				{X: fc.X + eotsW, Y: eotsY},
				{X: fc.X, Y: eotsY - eotsH},
				{X: fc.X - eotsW, Y: eotsY},
			}, true)
			// Ventral weapons bay / main gear door seam lines.
			doc.AddLine(standards.LayerIMLVisible, fc.X-fw*0.24, fc.Y-fh*0.46, fc.X-fw*0.24, fc.Y-fh*0.26)
			doc.AddLine(standards.LayerIMLVisible, fc.X+fw*0.24, fc.Y-fh*0.46, fc.X+fw*0.24, fc.Y-fh*0.26)
			doc.AddLine(standards.LayerIMLVisible, fc.X-fw*0.24, fc.Y-fh*0.34, fc.X+fw*0.24, fc.Y-fh*0.34)
		}
	}

	// Front-view forward nacelle intake openings (clipped so only exterior/forward mouths render;
	// concentric compressor spinner rings + radial fan blades inside open intakes).
	for _, nac := range m.Geometry.Nacelles {
		// Skip pure aft exhaust shrouds in Front View (depth occlusion behind fuselage).
		if nac.OriginCAD.X > minX+0.68*lengthM && math.Abs(nac.OriginCAD.Y) < 0.35*spanM {
			continue
		}
		ys := []float64{finiteOr(nac.OriginCAD.Y, 0)}
		if nac.Symmetric && math.Abs(ys[0]) > 1e-4 {
			ys = append(ys, -ys[0])
		}
		r := 0.5 * math.Max(0.1, finiteOr(nac.InletDia, 0.5)) * frontMMPerM
		for _, y := range ys {
			c := mapFront(y, nac.OriginCAD.Z)
			// If intake is strictly inside the solid fuselage nose centerline, skip to prevent bleed-through.
			if math.Abs(y) < 0.12 && pointInAnyPoly2D(c, frontFusBlockers) {
				continue
			}
			doc.AddCircle(standards.LayerOMLVisible, c.X, c.Y, r)
			doc.AddCircle(standards.LayerIMLVisible, c.X, c.Y, r*0.80)
			doc.AddCircle(standards.LayerIMLVisible, c.X, c.Y, r*0.28)
			// Radial fan/IGV blades inside open intake mouth.
			for k := 0; k < 8; k++ {
				ang := float64(k) * math.Pi / 4.0
				doc.AddLine(standards.LayerIMLVisible,
					c.X+r*0.28*math.Cos(ang), c.Y+r*0.28*math.Sin(ang),
					c.X+r*0.80*math.Cos(ang), c.Y+r*0.80*math.Sin(ang))
			}
		}
	}
	for _, st := range m.Geometry.Stores {
		ys := []float64{finiteOr(st.MountCAD.Y, 0)}
		if st.Symmetric && math.Abs(ys[0]) > 1e-4 {
			ys = append(ys, -ys[0])
		}
		r := 0.5 * math.Max(0.05, finiteOr(st.Diameter, 0.2)) * frontMMPerM
		for _, y := range ys {
			c := mapFront(y, st.MountCAD.Z)
			doc.AddCircle(standards.LayerIMLVisible, c.X, c.Y, r)
		}
	}

	// Aft View exhaust nozzles (twin or single concentric afterburner flameholder rings + radial petals).
	// Determined from Propulsion count / Hardware engines / Nacelles, placed strictly on the aft face.
	drewAftNozzle := false
	for _, pr := range m.Propulsion {
		nozR := math.Min(0.42, 0.042*lengthM) * frontMMPerM
		if nozR < 3.0*tScale {
			nozR = 3.0 * tScale
		}
		cnt := pr.Count
		if cnt <= 0 {
			cnt = 1
		}
		ys := []float64{finiteOr(pr.ThrustPointCAD.Y, 0)}
		if cnt >= 2 && math.Abs(ys[0]) < 0.05 {
			sepM := math.Max(0.44, 0.046*lengthM)
			ys = []float64{-sepM, sepM}
		} else if cnt >= 2 && math.Abs(ys[0]) >= 0.05 {
			ys = []float64{ys[0], -ys[0]}
		}
		zNoz := finiteOr(pr.ThrustPointCAD.Z, midZ)
		for _, y := range ys {
			c := mapAft(y, zNoz)
			drawAftNozzleRings(doc, c.X, c.Y, nozR)
			drewAftNozzle = true
		}
	}
	if !drewAftNozzle && primFrontMaxFound {
		aftSamp := primSamps[len(primSamps)-1]
		nozR := math.Max(3.0*tScale, 0.28*(aftSamp.yMax-aftSamp.yMin)*frontMMPerM)
		c := mapAft(primOriginY, aftSamp.zc)
		drawAftNozzleRings(doc, c.X, c.Y, nozR)
	}

	// =========================================================================
	// TRUE MULTI-BODY CROSS-SECTIONS (1-1 .. 6-6) & WING AIRFOILS (A-A .. C-C)
	// =========================================================================
	secZoneY1 := y0 + drawH*0.615
	secZoneY0 := y0 + 193.0*tScale
	secZoneW := rightX1 - rightX0
	secZoneH := math.Max(96.0*tScale, secZoneY1-secZoneY0)

	// Slice ALL bodies (primary fuselage, bubble canopy, twin nacelles, dorsal spines,
	// and wing/canard/V-tail root stubs) at the exact 6 station cuts.
	slices := make([]gaMultiBodySlice, len(cutStationsM))
	maxHalfYM := 0.25
	maxHeightZM := 0.25
	zCenterSum, zCenterCnt := 0.0, 0.0
	for idx, xM := range cutStationsM {
		sl := sliceAllBodiesAtStationX(m, fusSamples, wingSides, xM)
		slices[idx] = sl
		if sl.hasBody {
			maxHalfYM = math.Max(maxHalfYM, math.Max(math.Abs(sl.minY), math.Abs(sl.maxY)))
			maxHeightZM = math.Max(maxHeightZM, sl.maxZ-sl.minZ)
			zCenterSum += 0.5 * (sl.minZ + sl.maxZ)
			zCenterCnt++
		}
	}
	sharedMidZ := midZ
	if zCenterCnt > 0 {
		sharedMidZ = zCenterSum / zCenterCnt
	}

	fusGridTop := secZoneY1 - 6.5*tScale
	fusGridH := secZoneH * 0.52
	cellW := secZoneW / 3.0
	cellH := fusGridH / 2.0

	// Select ONE shared clean engineering scale across all 6 stations so section sizes
	// correspond 1:1 to true aircraft proportions (including twin nacelles and canopy).
	availCellW := cellW - 10.0*tScale
	availCellH := cellH - 15.0*tScale
	reqCS := math.Min(availCellW/(2.0*(maxHalfYM+0.35)*1000.0), availCellH/((maxHeightZM+0.20)*1000.0))
	csScales := []float64{
		0.1, 1.0 / 15.0, 0.05, 0.04, 1.0 / 30.0, 1.0 / 35.0, 0.025, 1.0 / 45.0,
		0.02, 1.0 / 60.0, 1.0 / 75.0, 0.01, 1.0 / 125.0, 1.0 / 150.0, 0.005,
	}
	csScale := csScales[len(csScales)-1]
	for _, sc := range csScales {
		if sc <= reqCS {
			csScale = sc
			break
		}
	}
	csMMPerM := csScale * 1000.0

	doc.AddText(standards.LayerDimGDT, rightX0, secZoneY1-1.0*tScale, 3.8*tScale, vector.AlignLeft,
		fmt.Sprintf("FUSELAGE & NACELLE CROSS-SECTIONS (1-1 .. 6-6)  [SCALE %s]", formatGAScale(csScale)), true)
	doc.AddText(standards.LayerDimGDT, rightX0, secZoneY1-4.8*tScale, 2.2*tScale, vector.AlignLeft,
		"HATCH KEY:  [/] 7050-T7451 AL   [//] TI-6AL-4V   [X] IM7/8552 CFRP   [- -] INCONEL 718   [::] QUARTZ RADOME", true)

	secMaterials := []struct {
		pattern standards.HatchPattern
		tag     string
		sysNote string
	}{
		{standards.HatchDielectricStipple, "QUARTZ/EPOXY", "P:PAO COOL | S:1553B"},
		{standards.HatchAluminum45, "7050-T7451 AL", "P:ECS Ø64 | S:OBOGS"},
		{standards.HatchCFRPCross, "IM7/8552 CFRP", "P:HYD A 5K | S:FUEL+270V"},
		{standards.HatchTitaniumPaired, "TI-6AL-4V", "P:EHA/HYD | S:XFER+BUS"},
		{standards.HatchInconelAltDash, "INCONEL 718", "P:BLEED/FIRE | S:BOOST"},
		{standards.HatchTitaniumPaired, "TI-6AL-4V", "P:APU DUCT | S:TAIL EHA"},
	}

	for idx, sl := range slices {
		row := idx / 3
		col := idx % 3
		cx := rightX0 + (float64(col)+0.5)*cellW
		cellBot := fusGridTop - float64(row+1)*cellH
		cy := cellBot + 11.5*tScale + (cellH-13.5*tScale)*0.5

		// Crosshairs (BL 0 vertical, WL 0 horizontal).
		halfCrossX := math.Min(cellW*0.44, (maxHalfYM+0.35)*csMMPerM+3.0*tScale)
		halfCrossY := math.Min((cellH-14.0*tScale)*0.48, 0.5*maxHeightZM*csMMPerM+3.0*tScale)
		wl0Y := cy + (0.0-sharedMidZ)*csMMPerM
		if wl0Y < cellBot+10.5*tScale || wl0Y > fusGridTop-float64(row)*cellH-2.0*tScale {
			wl0Y = cy
		}
		doc.AddLine(standards.LayerCenterline, cx-halfCrossX, wl0Y, cx+halfCrossX, wl0Y)
		doc.AddLine(standards.LayerCenterline, cx, cy-halfCrossY, cx, cy+halfCrossY)

		sm := secMaterials[idx%len(secMaterials)]
		for cIdx, c := range sl.contours {
			if len(c.ptsM) < 2 {
				continue
			}
			pts := make([]math3d.Vec2, len(c.ptsM))
			for k, p := range c.ptsM {
				pts[k] = math3d.Vec2{
					X: cx + p.X*csMMPerM,
					Y: cy + (p.Y-sharedMidZ)*csMMPerM,
				}
			}
			var inPts []math3d.Vec2
			if len(c.innerPtsM) >= 3 {
				inPts = make([]math3d.Vec2, len(c.innerPtsM))
				for k, p := range c.innerPtsM {
					inPts[k] = math3d.Vec2{
						X: cx + p.X*csMMPerM,
						Y: cy + (p.Y-sharedMidZ)*csMMPerM,
					}
				}
				if c.closed && len(pts) >= 3 {
					pat := sm.pattern
					if cIdx > 0 {
						pat = standards.HatchTitaniumPaired
					}
					addAnnularMaterialHatch(doc, pts, inPts, pat, 1.8*tScale)
				}
			}
			doc.AddPolyline(standards.LayerOMLVisible, pts, c.closed)
			if len(inPts) >= 3 {
				doc.AddPolyline(standards.LayerIMLVisible, inPts, c.closed)
			}
		}

		// Draw realistic asymmetric internal systems routing (hydraulics, fuel lines,
		// 270VDC/1553B wire bundles, avionics racks, ECS ducts) inside the primary cavity.
		if sl.hasBody {
			bodyW := (sl.maxY - sl.minY) * csMMPerM
			bodyH := (sl.maxZ - sl.minZ) * csMMPerM
			bodyMidX := cx + 0.5*(sl.minY+sl.maxY)*csMMPerM
			bodyMidY := cy + (0.5*(sl.minZ+sl.maxZ)-sharedMidZ)*csMMPerM
			drawAsymmetricInternalSystems(doc, bodyMidX, bodyMidY, bodyW*0.62, bodyH*0.56, idx, tScale)
		}

		// Two-line crisp section caption: Station + material + asymmetric routing tag.
		secLine1 := fmt.Sprintf("SEC %d-%d  FS %.0f  [%s]", idx+1, idx+1, sl.xM*1000.0, sm.tag)
		doc.AddText(standards.LayerDimGDT, cx, cellBot+5.4*tScale, 2.5*tScale, vector.AlignCenter, secLine1, true)
		if sl.hasBody {
			envW := (sl.maxY - sl.minY) * 1000.0
			envH := (sl.maxZ - sl.minZ) * 1000.0
			secLine2 := fmt.Sprintf("%.0fx%.0f mm | %s", envW, envH, sm.sysNote)
			doc.AddText(standards.LayerDimGDT, cx, cellBot+1.6*tScale, 2.2*tScale, vector.AlignCenter, secLine2, true)
		}
	}

	// Wing Airfoil Sections Row (A-A, B-B, C-C) at exact Top Planform cut stations with true t/c,
	// chord line, mean camber line, incidence reference, 22%/68% spars, GD&T Profile FCF & Ra 1.6 finish.
	afRowTop := fusGridTop - fusGridH - 13.5*tScale
	doc.AddText(standards.LayerDimGDT, rightX0, afRowTop, 4.0*tScale, vector.AlignLeft, "WING AIRFOIL SECTIONS (A-A .. C-C)", true)
	doc.AddFeatureControlFrame(rightX0+118.0*tScale, afRowTop-0.8*tScale, 5.4*tScale, standards.FeatureControlFrame{
		Symbol:      standards.GDTProfileLine,
		ToleranceMM: 0.20,
		Datums:      []standards.DatumRef{{Label: "A"}},
	})
	doc.AddSurfaceFinish(rightX0+168.0*tScale, afRowTop-0.4*tScale, 4.6*tScale, standards.SurfaceFinish{
		RaMicron:      1.6,
		MachiningReqd: true,
	})
	afCellH := math.Max(22.0*tScale, afRowTop-secZoneY0-5.0*tScale)
	afLabels := []string{"A-A ROOT", "B-B MID", "C-C TIP"}
	afEtas := []float64{0.00, 0.50, 1.00}
	var wingStations []wingStationMetrics
	if mainWing != nil {
		wingStations = evaluateWingStations(*mainWing, fFrac, rFrac)
	}
	for k := 0; k < 3; k++ {
		cx0 := rightX0 + float64(k)*cellW + 6.0*tScale
		afW := cellW - 12.0*tScale
		cy := secZoneY0 + 10.5*tScale + (afCellH-12.0*tScale)*0.52
		st := interpolateWingStation(wingStations, afEtas[k])
		afSec := sampleAirfoilSection(st.airfoilSpec)
		ptsU := make([]math3d.Vec2, len(afSec.Upper))
		ptsL := make([]math3d.Vec2, len(afSec.Lower))
		for i, p := range afSec.Upper {
			ptsU[i] = math3d.Vec2{X: cx0 + p.X*afW, Y: cy + p.Y*afW}
		}
		for i, p := range afSec.Lower {
			ptsL[i] = math3d.Vec2{X: cx0 + p.X*afW, Y: cy + p.Y*afW}
		}
		// Thin chain-dot chord line extending past LE and TE.
		doc.AddLine(standards.LayerCenterline, cx0-3.0*tScale, cy, cx0+afW+3.0*tScale, cy)
		// Thin dashed mean camber line (0.5 * (z_up + z_lo)) across chord.
		camberPts := make([]math3d.Vec2, 0, 21)
		for sIdx := 0; sIdx <= 20; sIdx++ {
			xc := float64(sIdx) / 20.0
			zu, zl := airfoilThicknessAtX(afSec, xc)
			camberPts = append(camberPts, math3d.Vec2{X: cx0 + xc*afW, Y: cy + 0.5*(zu+zl)*afW})
		}
		doc.AddPolyline(standards.LayerHidden, camberPts, false)
		// Thick OML airfoil profile.
		doc.AddPolyline(standards.LayerOMLVisible, ptsU, false)
		doc.AddPolyline(standards.LayerOMLVisible, ptsL, false)
		// Vertical front-spar (22%c) and rear-spar (68%c) web lines in LayerIMLVisible.
		const afFrontSpar, afRearSpar = 0.22, 0.68
		fu, fl := airfoilThicknessAtX(afSec, afFrontSpar)
		ru, rl := airfoilThicknessAtX(afSec, afRearSpar)
		doc.AddLine(standards.LayerIMLVisible, cx0+afFrontSpar*afW, cy+fl*afW, cx0+afFrontSpar*afW, cy+fu*afW)
		doc.AddLine(standards.LayerIMLVisible, cx0+afRearSpar*afW, cy+rl*afW, cx0+afRearSpar*afW, cy+ru*afW)

		blMM := st.spanYMM
		incDeg := st.twistDeg
		if mainWing != nil && mainWingIdx >= 0 && len(wingSides[mainWingIdx]) > 0 {
			le, te := interpGAWingStation(wingSides[mainWingIdx][0].stations, afEtas[k])
			blMM = math.Abs(0.5*(le.Y+te.Y)) * 1000.0
			incDeg = mainWing.Incidence*180.0/math.Pi + st.twistDeg
		}
		// Incidence / AoA reference tag above TE.
		doc.AddText(standards.LayerDimGDT, cx0+afW+1.5*tScale, cy+2.2*tScale, 2.3*tScale, vector.AlignRight,
			fmt.Sprintf("INC %+.1f°", incDeg), true)

		afName := strings.ToUpper(strings.TrimSpace(nonEmpty(st.airfoilCode, nonEmpty(st.airfoilSpec.Code, nonEmpty(st.airfoilSpec.Type, "NACA")))))
		if len(afName) > 12 {
			afName = afName[:12]
		}
		thickMM := st.chordMM * afSec.ThicknessRatio
		line1 := fmt.Sprintf("%s (%.0f mm)", afLabels[k], st.chordMM)
		line2 := fmt.Sprintf("BL %.0f | %s | t=%.0f (%.1f%%)", blMM, afName, thickMM, afSec.ThicknessRatio*100.0)
		l2H := 2.7 * tScale
		if maxW := cellW - 4.0*tScale; float64(len(line2))*l2H*0.65 > maxW {
			l2H = math.Max(2.2*tScale, maxW/(float64(len(line2))*0.65))
		}
		doc.AddText(standards.LayerDimGDT, cx0+0.5*afW, secZoneY0+5.2*tScale, 2.9*tScale, vector.AlignCenter, line1, true)
		doc.AddText(standards.LayerDimGDT, cx0+0.5*afW, secZoneY0+1.4*tScale, l2H, vector.AlignCenter, line2, true)
	}

	// =========================================================================
	// REAL FEATURE-TIED DIMENSION CHAINS (3:1 ARROWHEADS + DATUM A/B/C + GD&T)
	// =========================================================================
	// 1. Overall Length above Top Planform (Datum A = FS 0 nose -> tail).
	noseTop := mapTop(minX, minY)
	tailTop := mapTop(maxX, minY)
	drawGALinearDimH(doc, noseTop.X, tailTop.X, math.Min(noseTop.Y, dimLenY-4.0*tScale), dimLenY, dimH, fmt.Sprintf("L = %.0f mm", lengthM*1000.0))

	// 1b. Feature-tied Datum A baseline dimension chain: FS 0 -> Cockpit/Canopy, FS 0 -> Wing Root LE, FS 0 -> Overall L.
	if mainWing != nil && mainWingIdx >= 0 && len(wingSides[mainWingIdx]) > 0 {
		wRootLE := wingSides[mainWingIdx][0].stations[0].le
		wRootPt := mapTop(wRootLE.X, wRootLE.Y)
		wingDimY := dimLenY - 8.5*tScale
		if wRootPt.X-noseTop.X > 18.0*tScale {
			drawGALinearDimH(doc, noseTop.X, wRootPt.X, math.Min(wRootPt.Y, wingDimY-3.0*tScale), wingDimY, 3.6*tScale,
				fmt.Sprintf("FS 0 - WING LE = %.0f mm", (wRootLE.X-minX)*1000.0))
		}
		// Attach a crisp GD&T Position Feature Control Frame leader directly to the Wing Root Datum,
		// placed cleanly to the left of the swept wing tip so it never touches upper callouts.
		fcfX := wRootPt.X - 58.0*tScale
		fcfY := dimLenY - 12.5*tScale
		if fcfX > leftX0+4.0*tScale && fcfY > topCenterY+10.0*tScale {
			doc.AddLine(standards.LayerDimGDT, wRootPt.X, wRootPt.Y, fcfX+46.0*tScale, fcfY+2.5*tScale)
			doc.AddArrowhead(standards.LayerDimGDT, wRootPt.X, wRootPt.Y, (fcfX+46.0*tScale)-wRootPt.X, (fcfY+2.5*tScale)-wRootPt.Y, 3.2, 0.52)
			doc.AddFeatureControlFrame(fcfX, fcfY, 4.8*tScale, standards.FeatureControlFrame{
				Symbol:       standards.GDTPosition,
				DiameterZone: true,
				ToleranceMM:  0.25,
				Modifier:     standards.ModMMC,
				Datums:       []standards.DatumRef{{Label: "A"}, {Label: "B"}, {Label: "C"}},
			})
		}
	}
	// Baseline sub-dimension from Datum A (FS 0) to Canopy / Cockpit Station when canopy exists.
	for _, f := range m.Geometry.Fuselages {
		if f.IsCanopy() && len(f.Sections) > 0 {
			canX := finiteOr(f.OriginCAD.X, 0) + finiteOr(f.Sections[0].StationX, 0)
			canPt := mapTop(canX, 0)
			canDimY := dimLenY - 16.0*tScale
			if canPt.X-noseTop.X > 20.0*tScale {
				drawGALinearDimH(doc, noseTop.X, canPt.X, math.Min(canPt.Y, canDimY-3.0*tScale), canDimY, 3.4*tScale,
					fmt.Sprintf("FS 0 - CANOPY = %.0f mm", (canX-minX)*1000.0))
			}
			break
		}
	}

	// Real ASME Y14.5 Datum Symbols: Datum A (FS 0 nose), Datum B (BL 0 CL), Datum C (WL 0).
	doc.AddDatumSymbolDirected(noseTop.X, dimLenY+2.0*tScale, 0, 1, 5.8*tScale, "A")
	doc.AddDatumSymbolDirected(clB.X, clB.Y, 1, 0, 5.8*tScale, "B")
	doc.AddDatumSymbolDirected(wlA.X, wlA.Y, 0, -1, 5.8*tScale, "C")

	// ASME Y14.5 GD&T Feature Control Frames on Sheet 1 GA.
	// OML Surface Profile tolerance on Top Planform upper right.
	doc.AddFeatureControlFrame(leftX1-62.0*tScale, y1-14.5*tScale, 5.8*tScale, standards.FeatureControlFrame{
		Symbol:      standards.GDTProfileSurface,
		ToleranceMM: 0.50,
		Datums:      []standards.DatumRef{{Label: "A"}, {Label: "B"}, {Label: "C"}},
	})
	// Wing/Engine Datum Position tolerance & Canopy Sill Flatness on Side Elevation header bar.
	doc.AddFeatureControlFrame(leftX1-96.0*tScale, sideZoneY1-5.0*tScale, 5.4*tScale, standards.FeatureControlFrame{
		Symbol:       standards.GDTPosition,
		DiameterZone: true,
		ToleranceMM:  0.25,
		Modifier:     standards.ModMMC,
		Datums:       []standards.DatumRef{{Label: "A"}, {Label: "B"}, {Label: "C"}},
	})
	doc.AddFeatureControlFrame(leftX1-30.0*tScale, sideZoneY1-5.0*tScale, 5.4*tScale, standards.FeatureControlFrame{
		Symbol:      standards.GDTFlatness,
		ToleranceMM: 0.15,
	})

	// 2. Overall Wingspan left of Top Planform.
	portTip := mapTop(minX, minY)
	stbdTip := mapTop(minX, maxY)
	dimSpanX := viewLeftX - 13.0*tScale
	drawGALinearDimV(doc, dimSpanX, stbdTip.Y, portTip.Y, viewLeftX-3.0*tScale, dimH, fmt.Sprintf("B = %.0f mm", spanM*1000.0))

	// 3. Tail Span right of Top Planform (when hstab/vtail exists).
	if tailSpanM > 0.2 {
		tPort := mapTop(tailXMid, -0.5*tailSpanM)
		tStbd := mapTop(tailXMid, 0.5*tailSpanM)
		dimTailX := viewLeftX + lengthM*mmPerM + 12.0*tScale
		if dimTailX < leftX1-8.0*tScale {
			drawGALinearDimV(doc, dimTailX, tStbd.Y, tPort.Y, viewLeftX+lengthM*mmPerM+3.0*tScale, dimH, fmt.Sprintf("B_T = %.0f mm", tailSpanM*1000.0))
		}
	}

	// 4. Overall Height right of Side Elevation.
	sideBot := mapSide(maxX, minZ)
	sideTop := mapSide(maxX, maxZ)
	dimHtX := viewLeftX + lengthM*mmPerM + 12.0*tScale
	drawGALinearDimV(doc, dimHtX, sideBot.Y, sideTop.Y, viewLeftX+lengthM*mmPerM+3.0*tScale, dimH, fmt.Sprintf("H = %.0f mm", heightM*1000.0))

	// 5. CG & NP Axial Station dimension below Side Elevation (shifted 10-12 mm lower
	//    so it clears the vertical section-cut arrow labels 2 & 3 with zero stem crossings).
	cgDimY := sideCenterY - 0.5*heightM*mmPerM - 22.0*tScale
	if maxBelowCuts := minCutLabelY - dimH - 4.0*tScale; cgDimY > maxBelowCuts {
		cgDimY = maxBelowCuts
	}
	if maxBelowCallouts := sideZoneY0 - 9.0*tScale; cgDimY > maxBelowCallouts {
		cgDimY = maxBelowCallouts
	}
	if cgDimY < y0+30.0*tScale {
		cgDimY = y0 + 30.0*tScale
	}
	drawGALinearDimH(doc, viewLeftX, cgPt.X, sideBot.Y-2.0*tScale, cgDimY, dimH,
		fmt.Sprintf("CG FS %.0f | NP FS %.0f (SM %+.1f%%)", cgX*1000.0, npX*1000.0, feasMetrics.staticMarginPct))

	// =========================================================================
	// EXACT FEATURE-ANCHORED CALLOUT LEADERS, SURFACE FINISH & WELD SYMBOLS
	// =========================================================================
	radomeLbl := "RADOME BULKHEAD · QUARTZ/EPOXY"
	if !isMilitaryFighterModel(m) {
		radomeLbl = "NOSE RADOME · QUARTZ/EPOXY"
	}
	// Top Planform upper-margin callouts placed cleanly below the FS 0 -> Wing LE dimension line.
	topRowY := dimLenY - 18.0*tScale
	botRowY := topZoneY0 + 8.0*tScale
	viewWMM := lengthM * mmPerM

	// Compute exact fuselage upper/lower OML boundary edges at each callout X so every
	// leader arrow lands precisely on the true structural edge/centerline (zero chaotic float).
	edgeTopAt := func(xM float64, upper bool) math3d.Vec2 {
		yMinE, yMaxE, _, _, ok := evalGAFusBoundsAtX(primSamps, xM)
		if !ok {
			return mapTop(xM, 0)
		}
		if upper {
			return mapTop(xM, yMinE)
		}
		return mapTop(xM, yMaxE)
	}

	canopyAnchorX := fusMinX + 0.26*lengthM
	for _, f := range m.Geometry.Fuselages {
		if f.IsCanopy() && len(f.Sections) > 0 {
			cFirst := finiteOr(f.OriginCAD.X, 0) + finiteOr(f.Sections[0].StationX, 0)
			cLast := finiteOr(f.OriginCAD.X, 0) + finiteOr(f.Sections[len(f.Sections)-1].StationX, 0)
			canopyAnchorX = 0.5 * (cFirst + cLast)
			break
		}
	}

	// Top Planform upper-margin callouts (left -> right, strictly ordered outside wing silhouette).
	drawGALeaderCallout(doc, occ, mapTop(minX, 0), math3d.Vec2{X: leftX0 + 2.0*tScale, Y: topRowY}, lblH, "PITOT & AOA PROBE · TI-6AL-4V")
	drawGALeaderCallout(doc, occ, edgeTopAt(fusMinX+0.12*lengthM, true), math3d.Vec2{X: leftX0 + 2.0*tScale, Y: topRowY - 14.0*tScale}, lblH, radomeLbl)
	drawGALeaderCallout(doc, occ, edgeTopAt(canopyAnchorX, true), math3d.Vec2{X: viewLeftX + 0.14*viewWMM, Y: topRowY - 22.0*tScale}, lblH, "CANOPY SILL · TI-6AL-4V · Ra 1.6")
	drawGALeaderCallout(doc, occ, edgeTopAt(fusMinX+0.50*lengthM, true), math3d.Vec2{X: viewLeftX + 0.36*viewWMM, Y: topRowY - 28.0*tScale}, lblH, "WING BOX · 7050-T7451 AL")
	drawGALeaderCallout(doc, occ, edgeTopAt(fusMinX+0.82*lengthM, true), math3d.Vec2{X: viewLeftX + 0.86*viewWMM, Y: topRowY - 6.0*tScale}, lblH, "ENGINE BAY · INCONEL 718")

	// Engineering grit: AWS A2.4 Electron-Beam Weld symbol on wing-root Ti carry-through splice
	// + ISO 1302 Ra 1.6 surface finish symbol on the machined fuselage-wing interface.
	weldRootPt := edgeTopAt(fusMinX+0.44*lengthM, true)
	doc.AddWeldSymbol(weldRootPt, math3d.Vec2{X: weldRootPt.X + 10.0*tScale, Y: weldRootPt.Y + 14.0*tScale}, "EBW", "4.0", "TI-6AL-4V", false, 2.3*tScale)

	// Top Planform lower-margin callouts (left -> right, anchored to exact component edges).
	if hasCanard {
		drawGALeaderCallout(doc, occ, canardPtTop, math3d.Vec2{X: viewLeftX + 0.02*viewWMM, Y: botRowY}, lblH, "CANARD · IM7/8552 CFRP")
	} else {
		drawGALeaderCallout(doc, occ, edgeTopAt(fusMinX+0.34*lengthM, false), math3d.Vec2{X: viewLeftX + 0.02*viewWMM, Y: botRowY}, lblH, "DSI INTAKE LIP · TI-6AL-4V")
	}
	if mainWing != nil && len(wingSides[mainWingIdx]) > 0 {
		sd := wingSides[mainWingIdx][0]
		midLE, midTE := interpGAWingStation(sd.stations, 0.54)
		leEdgePt := mapTop(midLE.X, midLE.Y)
		wingLbl := "MAIN WING · IM7/8552 CFRP"
		if hasForwardSweep {
			wingLbl = "FWD-SWEPT WING · IM7/8552 CFRP"
		}
		drawGALeaderCallout(doc, occ, leEdgePt, math3d.Vec2{X: viewLeftX + 0.28*viewWMM, Y: botRowY}, lblH, wingLbl)
		teEdgePt := mapTop(midTE.X, midTE.Y)
		drawGALeaderCallout(doc, occ, teEdgePt, math3d.Vec2{X: viewLeftX + 0.55*viewWMM, Y: botRowY + 7.5*tScale}, lblH, "FLAPERON HINGE · 7050-T7451 · Ra 1.6")
	}
	if hasVTail {
		drawGALeaderCallout(doc, occ, vtailPtTop, math3d.Vec2{X: viewLeftX + 0.76*viewWMM, Y: botRowY}, lblH, "V-TAIL FIN · TI-6AL-4V")
	} else {
		drawGALeaderCallout(doc, occ, edgeTopAt(fusMaxX-0.12*lengthM, false), math3d.Vec2{X: viewLeftX + 0.76*viewWMM, Y: botRowY}, lblH, "EMPENNAGE · TI-6AL-4V")
	}

	// Side Elevation callouts anchored precisely to ventral/aft OML contour + Ra 0.8 finish & fillet weld.
	_, _, zLoFwd, _, okFwd := evalGAFusBoundsAtX(primSamps, fusMinX+0.19*lengthM)
	if !okFwd {
		zLoFwd = minZ
	}
	drawGALeaderCallout(doc, occ, mapSide(fusMinX+0.19*lengthM, zLoFwd), math3d.Vec2{X: leftX0 + 2.0*tScale, Y: sideZoneY0 + 3.0*tScale}, lblH, "EOTS CHIN WINDOW · SAPPHIRE")
	_, _, zLoMid, _, okMid := evalGAFusBoundsAtX(primSamps, fusMinX+0.55*lengthM)
	if !okMid {
		zLoMid = minZ
	}
	iwbPt := mapSide(fusMinX+0.55*lengthM, zLoMid)
	drawGALeaderCallout(doc, occ, iwbPt, math3d.Vec2{X: viewLeftX + 0.46*viewWMM, Y: sideZoneY0 + 3.0*tScale}, lblH, "VENTRAL IWB DOOR · 7050-T7451")
	doc.AddSurfaceFinish(iwbPt.X-16.0*tScale, sideZoneY0+10.5*tScale, 4.4*tScale, standards.SurfaceFinish{
		RaMicron:      0.8,
		MachiningReqd: true,
	})
	nozPt := mapSide(maxX-0.02*lengthM, midZ)
	drawGALeaderCallout(doc, occ, nozPt, math3d.Vec2{X: viewLeftX + 0.68*viewWMM, Y: sideZoneY1 - 12.0*tScale}, lblH, "2D/PETAL NOZZLE · INCONEL 718")
	doc.AddWeldSymbol(mapSide(maxX-0.07*lengthM, midZ+0.12*heightM), math3d.Vec2{X: viewLeftX + 0.78*viewWMM, Y: sideZoneY1 - 22.0*tScale}, "FILLET", "3.0", "INCONEL 718", true, 2.2*tScale)

	// View Titles (crisp >= 5.0 mm on A1; Front/Aft titles placed cleanly below 3-row top-right Revision Block).
	doc.AddText(standards.LayerDimGDT, leftX0, y1-14.0*tScale, titleH, vector.AlignLeft, "TOP PLANFORM VIEW (FS / BL)", true)
	doc.AddText(standards.LayerDimGDT, leftX0, sideZoneY1-4.0*tScale, titleH, vector.AlignLeft, "PORT SIDE ELEVATION (FS / WL)", true)
	doc.AddText(standards.LayerDimGDT, rightX0, y1-29.0*tScale, 5.0*tScale, vector.AlignLeft, "FRONT VIEW (BL / WL)", true)
	doc.AddText(standards.LayerDimGDT, rightX0+rightW*0.52, y1-29.0*tScale, 5.0*tScale, vector.AlignLeft, "AFT VIEW (NOZZLES / BL-WL)", true)

	// =========================================================================
	// ALTERNATING GRAPHIC SCALE BAR (0 - 1 - 2 - ... - 10 m)
	// =========================================================================
	drawGAGraphicScaleBar(doc, leftX0+6.0*tScale, y0+15.0*tScale, scale, tScale, leftX1-leftX0-24.0*tScale)

	// =========================================================================
	// PRINCIPAL SPECIFICATIONS & MANUFACTURING NOTES (RIGHT COLUMN ABOVE BOM)
	// =========================================================================
	drawGASpecTable(doc, m, lengthM, spanM, heightM, tb.MassKg, rightX0, y0+136.0*tScale, rightX1-rightX0, 54.0*tScale, tScale)

	// =========================================================================
	// BILL OF MATERIALS — TOP-LEVEL ASSEMBLIES (DIRECTLY ABOVE TITLE BLOCK)
	// =========================================================================
	drawGABillOfMaterials(doc, m, cfg.Hardware, prefix, rightX0, y0+70.0*tScale, rightX1-rightX0, 62.0*tScale, tScale)

	return doc
}

func interpGAWingStation(sts []gaWingStation3D, eta float64) (math3d.Vec3, math3d.Vec3) {
	if len(sts) == 0 {
		return math3d.Vec3{}, math3d.Vec3{}
	}
	if len(sts) == 1 || eta <= 0 {
		return sts[0].le, sts[0].te
	}
	if eta >= 1 {
		last := sts[len(sts)-1]
		return last.le, last.te
	}
	y0 := sts[0].spanY
	y1 := sts[len(sts)-1].spanY
	target := y0 + eta*(y1-y0)
	for i := 0; i < len(sts)-1; i++ {
		a, b := sts[i], sts[i+1]
		if target >= a.spanY-1e-6 && target <= b.spanY+1e-6 {
			dy := b.spanY - a.spanY
			t := 0.0
			if math.Abs(dy) > 1e-6 {
				t = clampFloat((target-a.spanY)/dy, 0, 1)
			}
			return a.le.Lerp(b.le, t), a.te.Lerp(b.te, t)
		}
	}
	last := sts[len(sts)-1]
	return last.le, last.te
}

func drawGAWingControlTopClipped(
	doc *vector.SheetDocument,
	sts []gaWingStation3D,
	cs model.ControlSurfaceSpec,
	mapTop func(float64, float64) math3d.Vec2,
	blockers [][]math3d.Vec2,
) {
	etaIn := clampFloat(finiteOr(cs.EtaIn, 0.2), 0.02, 0.96)
	etaOut := clampFloat(finiteOr(cs.EtaOut, 0.85), etaIn+0.02, 0.98)
	hIn := clampFloat(finiteOr(cs.HingeFracIn, 0.74), 0.08, 0.90)
	hOut := clampFloat(finiteOr(cs.HingeFracOut, hIn), 0.08, 0.90)
	leIn, teIn := interpGAWingStation(sts, etaIn)
	leOut, teOut := interpGAWingStation(sts, etaOut)
	hingeIn := leIn.Lerp(teIn, hIn)
	hingeOut := leOut.Lerp(teOut, hOut)
	pHIn := mapTop(hingeIn.X, hingeIn.Y)
	pHOut := mapTop(hingeOut.X, hingeOut.Y)
	addHLRClippedLine(doc, pHIn, pHOut, blockers, standards.LayerIMLVisible, standards.LayerHidden)
	if hIn < 0.5 {
		pLEIn := mapTop(leIn.X, leIn.Y)
		pLEOut := mapTop(leOut.X, leOut.Y)
		addHLRClippedLine(doc, pLEIn, pHIn, blockers, standards.LayerIMLVisible, "")
		addHLRClippedLine(doc, pLEOut, pHOut, blockers, standards.LayerIMLVisible, "")
	} else {
		pTEIn := mapTop(teIn.X, teIn.Y)
		pTEOut := mapTop(teOut.X, teOut.Y)
		addHLRClippedLine(doc, pHIn, pTEIn, blockers, standards.LayerIMLVisible, "")
		addHLRClippedLine(doc, pHOut, pTEOut, blockers, standards.LayerIMLVisible, "")
	}
}

func pointInPolygon2D(pt math3d.Vec2, poly []math3d.Vec2) bool {
	n := len(poly)
	if n < 3 {
		return false
	}
	inside := false
	j := n - 1
	for i := 0; i < n; i++ {
		pi, pj := poly[i], poly[j]
		if (pi.Y > pt.Y) != (pj.Y > pt.Y) {
			xInt := pi.X + (pt.Y-pi.Y)*(pj.X-pi.X)/(pj.Y-pi.Y)
			if pt.X < xInt {
				inside = !inside
			}
		}
		j = i
	}
	return inside
}

func pointInAnyPoly2D(pt math3d.Vec2, polys [][]math3d.Vec2) bool {
	for _, p := range polys {
		if pointInPolygon2D(pt, p) {
			return true
		}
	}
	return false
}

// clipSegmentOutsidePolys splits segment A->B against closed 2D blocker polygons,
// returning exact sub-segments outside all blockers (visible) and inside any blocker (hidden).
func clipSegmentOutsidePolys(a, b math3d.Vec2, blockers [][]math3d.Vec2) (visible, hidden [][2]math3d.Vec2) {
	dx, dy := b.X-a.X, b.Y-a.Y
	if math.Hypot(dx, dy) < 1e-6 {
		return nil, nil
	}
	if len(blockers) == 0 {
		return [][2]math3d.Vec2{{a, b}}, nil
	}
	ts := []float64{0.0, 1.0}
	for _, poly := range blockers {
		n := len(poly)
		if n < 3 {
			continue
		}
		for i := 0; i < n; i++ {
			c := poly[i]
			d := poly[(i+1)%n]
			ex, ey := d.X-c.X, d.Y-c.Y
			denom := dx*ey - dy*ex
			if math.Abs(denom) < 1e-9 {
				continue
			}
			cx, cy := c.X-a.X, c.Y-a.Y
			t := (cx*ey - cy*ex) / denom
			u := (cx*dy - cy*dx) / denom
			if t > 1e-6 && t < 1.0-1e-6 && u >= -1e-6 && u <= 1.0+1e-6 {
				ts = append(ts, t)
			}
		}
	}
	// Insertion sort small parameter slice.
	for i := 1; i < len(ts); i++ {
		v := ts[i]
		j := i - 1
		for j >= 0 && ts[j] > v {
			ts[j+1] = ts[j]
			j--
		}
		ts[j+1] = v
	}
	for i := 0; i < len(ts)-1; i++ {
		t0, t1 := ts[i], ts[i+1]
		if t1-t0 < 1e-5 {
			continue
		}
		tm := 0.5 * (t0 + t1)
		mid := math3d.Vec2{X: a.X + tm*dx, Y: a.Y + tm*dy}
		p0 := math3d.Vec2{X: a.X + t0*dx, Y: a.Y + t0*dy}
		p1 := math3d.Vec2{X: a.X + t1*dx, Y: a.Y + t1*dy}
		if pointInAnyPoly2D(mid, blockers) {
			hidden = append(hidden, [2]math3d.Vec2{p0, p1})
		} else {
			visible = append(visible, [2]math3d.Vec2{p0, p1})
		}
	}
	return visible, hidden
}

func addHLRClippedLine(doc *vector.SheetDocument, a, b math3d.Vec2, blockers [][]math3d.Vec2, visLayer, hidLayer standards.LayerID) {
	vis, hid := clipSegmentOutsidePolys(a, b, blockers)
	if visLayer != "" {
		for _, seg := range vis {
			doc.AddLine(visLayer, seg[0].X, seg[0].Y, seg[1].X, seg[1].Y)
		}
	}
	if hidLayer != "" {
		for _, seg := range hid {
			doc.AddLine(hidLayer, seg[0].X, seg[0].Y, seg[1].X, seg[1].Y)
		}
	}
}

func addHLRClippedPolyline(doc *vector.SheetDocument, pts []math3d.Vec2, closed bool, blockers [][]math3d.Vec2, visLayer, hidLayer standards.LayerID) {
	if len(pts) < 2 {
		return
	}
	for i := 0; i < len(pts)-1; i++ {
		addHLRClippedLine(doc, pts[i], pts[i+1], blockers, visLayer, hidLayer)
	}
	if closed && len(pts) >= 3 {
		addHLRClippedLine(doc, pts[len(pts)-1], pts[0], blockers, visLayer, hidLayer)
	}
}

func evalGAFusBoundsAtX(samps []gaFusSample, xM float64) (yMin, yMax, zMin, zMax float64, ok bool) {
	if len(samps) < 2 {
		return 0, 0, 0, 0, false
	}
	if xM < samps[0].x-1e-4 || xM > samps[len(samps)-1].x+1e-4 {
		return 0, 0, 0, 0, false
	}
	for i := 0; i < len(samps)-1; i++ {
		a, b := samps[i], samps[i+1]
		if xM >= a.x-1e-5 && xM <= b.x+1e-5 {
			dx := b.x - a.x
			t := 0.0
			if math.Abs(dx) > 1e-6 {
				t = clampFloat((xM-a.x)/dx, 0, 1)
			}
			return lerp(a.yMin, b.yMin, t), lerp(a.yMax, b.yMax, t), lerp(a.zMin, b.zMin, t), lerp(a.zMax, b.zMax, t), true
		}
	}
	last := samps[len(samps)-1]
	return last.yMin, last.yMax, last.zMin, last.zMax, true
}

func drawChamferedHatch(doc *vector.SheetDocument, layer standards.LayerID, x0, y0, w, h, ch float64) {
	if w <= 0.6 || h <= 0.6 {
		return
	}
	ch = math.Min(ch, math.Min(w, h)*0.28)
	doc.AddPolyline(layer, []math3d.Vec2{
		{X: x0 + ch, Y: y0},
		{X: x0 + w - ch, Y: y0},
		{X: x0 + w, Y: y0 + ch},
		{X: x0 + w, Y: y0 + h - ch},
		{X: x0 + w - ch, Y: y0 + h},
		{X: x0 + ch, Y: y0 + h},
		{X: x0, Y: y0 + h - ch},
		{X: x0, Y: y0 + ch},
	}, true)
}

func drawGAFuselageSkinDetailTop(
	doc *vector.SheetDocument,
	samps []gaFusSample,
	isPrimary bool,
	isFighter bool,
	mapTop func(float64, float64) math3d.Vec2,
	tScale float64,
) {
	if len(samps) < 2 {
		return
	}
	xStart := samps[0].x
	xEnd := samps[len(samps)-1].x
	fLen := xEnd - xStart
	if fLen < 0.5 {
		return
	}
	// 1. Nose pitot / air-data probe extending forward of primary fuselage nose.
	if isPrimary {
		pNose := mapTop(xStart, 0.5*(samps[0].yMin+samps[0].yMax))
		pTip := mapTop(xStart-math.Min(0.75, 0.045*fLen), 0.5*(samps[0].yMin+samps[0].yMax))
		doc.AddLine(standards.LayerIMLVisible, pNose.X, pNose.Y, pTip.X, pTip.Y)
		// Dielectric radome hinge seam at ~13% fuselage length.
		if yLo, yHi, _, _, ok := evalGAFusBoundsAtX(samps, xStart+0.13*fLen); ok && yHi-yLo > 0.08 {
			a, b := mapTop(xStart+0.13*fLen, yLo), mapTop(xStart+0.13*fLen, yHi)
			doc.AddLine(standards.LayerIMLVisible, a.X, a.Y, b.X, b.Y)
		}
	}

	// 2. Circumferential structural station frame seams every ~1.35 m along fuselage.
	frameStep := clampFloat(fLen/12.0, 1.15, 1.50)
	for xM := xStart + frameStep; xM < xEnd-0.35*frameStep; xM += frameStep {
		yLo, yHi, _, _, ok := evalGAFusBoundsAtX(samps, xM)
		if !ok || yHi-yLo < 0.08 {
			continue
		}
		a, b := mapTop(xM, yLo), mapTop(xM, yHi)
		doc.AddLine(standards.LayerIMLVisible, a.X, a.Y, b.X, b.Y)
	}

	// 3. Dorsal spine longitudinal fairing lines, chamfered service hatches, NACA cooling louvres,
	// and engine bay maintenance door seams on primary fuselage.
	if isPrimary {
		// Dorsal spine access hatches at 44%, 56%, 68% length.
		for _, frac := range []float64{0.44, 0.56, 0.68} {
			x0M := xStart + frac*fLen
			x1M := x0M + 0.055*fLen
			yLo, yHi, _, _, ok := evalGAFusBoundsAtX(samps, 0.5*(x0M+x1M))
			if !ok || yHi-yLo < 0.35 {
				continue
			}
			halfW := 0.20 * (yHi - yLo)
			p0 := mapTop(x0M, halfW)
			p1 := mapTop(x1M, -halfW)
			drawChamferedHatch(doc, standards.LayerIMLVisible,
				math.Min(p0.X, p1.X), math.Min(p0.Y, p1.Y),
				math.Abs(p1.X-p0.X), math.Abs(p1.Y-p0.Y), 0.7*tScale)
		}
		// Aft engine bay maintenance doors (port & starboard) + NACA flush cooling louvres.
		if isFighter {
			xBay0 := xStart + 0.72*fLen
			xBay1 := xStart + 0.88*fLen
			if yLo, yHi, _, _, ok := evalGAFusBoundsAtX(samps, 0.5*(xBay0+xBay1)); ok && yHi-yLo > 0.45 {
				hw := 0.42 * (yHi - yLo)
				for _, sign := range []float64{1.0, -1.0} {
					pA := mapTop(xBay0, sign*hw*0.22)
					pB := mapTop(xBay1, sign*hw*0.86)
					drawChamferedHatch(doc, standards.LayerIMLVisible,
						math.Min(pA.X, pB.X), math.Min(pA.Y, pB.Y),
						math.Abs(pB.X-pA.X), math.Abs(pB.Y-pA.Y), 0.8*tScale)
					// 3 NACA cooling louvre slats forward of engine bay.
					for k := 0; k < 3; k++ {
						xl := xBay0 - (0.045-float64(k)*0.011)*fLen
						la := mapTop(xl, sign*hw*0.38)
						lb := mapTop(xl+0.008*fLen, sign*hw*0.64)
						doc.AddLine(standards.LayerIMLVisible, la.X, la.Y, lb.X, lb.Y)
					}
				}
			}
		}
		// Convergent-divergent exhaust nozzle turkey-feather radial petals at aft end.
		aft := samps[len(samps)-1]
		nozLen := math.Min(0.95, 0.065*fLen)
		if nozLen > 0.08 && aft.yMax-aft.yMin > 0.15 {
			nA, nB := mapTop(aft.x-nozLen, aft.yMin), mapTop(aft.x-nozLen, aft.yMax)
			doc.AddLine(standards.LayerIMLVisible, nA.X, nA.Y, nB.X, nB.Y)
			for k := 1; k <= 7; k++ {
				frac := float64(k) / 8.0
				y0 := lerp(aft.yMin, aft.yMax, frac)
				y1 := lerp(aft.yMin*0.92, aft.yMax*0.92, frac)
				p0 := mapTop(aft.x-nozLen, y0)
				p1 := mapTop(aft.x, y1)
				doc.AddLine(standards.LayerIMLVisible, p0.X, p0.Y, p1.X, p1.Y)
			}
		}
	}
}

func drawGACanopyInteriorTop(doc *vector.SheetDocument, samps []gaFusSample, mapTop func(float64, float64) math3d.Vec2) {
	if len(samps) < 2 {
		return
	}
	x0, x1 := samps[0].x, samps[len(samps)-1].x
	cLen := x1 - x0
	if cLen < 0.3 {
		return
	}
	// Windshield arch bow at 24% & aft canopy latch frame at 76%.
	for _, fr := range []float64{0.24, 0.76} {
		if yLo, yHi, _, _, ok := evalGAFusBoundsAtX(samps, x0+fr*cLen); ok && yHi-yLo > 0.08 {
			a, b := mapTop(x0+fr*cLen, yLo), mapTop(x0+fr*cLen, yHi)
			doc.AddLine(standards.LayerIMLVisible, a.X, a.Y, b.X, b.Y)
		}
	}
	// Instrument glare shield + HUD combiner glass + ACES II ejection seat headrest & back.
	yLo, yHi, _, _, ok := evalGAFusBoundsAtX(samps, x0+0.48*cLen)
	if !ok || yHi-yLo < 0.15 {
		return
	}
	yc := 0.5 * (yLo + yHi)
	hw := 0.5 * (yHi - yLo)
	// HUD combiner rectangle.
	hA, hB := mapTop(x0+0.18*cLen, yc-hw*0.26), mapTop(x0+0.28*cLen, yc+hw*0.26)
	doc.AddRect(standards.LayerIMLVisible, math.Min(hA.X, hB.X), math.Min(hA.Y, hB.Y), math.Abs(hB.X-hA.X), math.Abs(hB.Y-hA.Y))
	// ACES II seat headrest & shoulder bolster.
	sA, sB := mapTop(x0+0.44*cLen, yc-hw*0.42), mapTop(x0+0.64*cLen, yc+hw*0.42)
	doc.AddRect(standards.LayerIMLVisible, math.Min(sA.X, sB.X), math.Min(sA.Y, sB.Y), math.Abs(sB.X-sA.X), math.Abs(sB.Y-sA.Y))
	hrA, hrB := mapTop(x0+0.55*cLen, yc-hw*0.24), mapTop(x0+0.63*cLen, yc+hw*0.24)
	doc.AddRect(standards.LayerIMLVisible, math.Min(hrA.X, hrB.X), math.Min(hrA.Y, hrB.Y), math.Abs(hrB.X-hrA.X), math.Abs(hrB.Y-hrA.Y))
}

func drawGAFallbackCockpitTop(doc *vector.SheetDocument, samps []gaFusSample, mapTop func(float64, float64) math3d.Vec2) {
	xStart, xEnd := samps[0].x, samps[len(samps)-1].x
	fLen := xEnd - xStart
	x0, x1 := xStart+0.17*fLen, xStart+0.36*fLen
	yLo, yHi, _, _, ok := evalGAFusBoundsAtX(samps, 0.5*(x0+x1))
	if !ok || yHi-yLo < 0.3 {
		return
	}
	yc := 0.5 * (yLo + yHi)
	hw := 0.28 * (yHi - yLo)
	poly := []math3d.Vec2{
		mapTop(x0, yc),
		mapTop(x0+0.25*(x1-x0), yc+hw),
		mapTop(x0+0.78*(x1-x0), yc+hw*0.85),
		mapTop(x1, yc),
		mapTop(x0+0.78*(x1-x0), yc-hw*0.85),
		mapTop(x0+0.25*(x1-x0), yc-hw),
	}
	doc.AddPolyline(standards.LayerIMLVisible, poly, true)
	a, b := mapTop(x0+0.25*(x1-x0), yc-hw), mapTop(x0+0.25*(x1-x0), yc+hw)
	doc.AddLine(standards.LayerIMLVisible, a.X, a.Y, b.X, b.Y)
}

func drawGAFuselageSkinDetailSide(
	doc *vector.SheetDocument,
	samps []gaFusSample,
	isPrimary bool,
	isFighter bool,
	mapSide func(float64, float64) math3d.Vec2,
	tScale float64,
) {
	if len(samps) < 2 {
		return
	}
	xStart, xEnd := samps[0].x, samps[len(samps)-1].x
	fLen := xEnd - xStart
	if fLen < 0.5 {
		return
	}
	// Longitudinal chine / spine crease line.
	chinePts := make([]math3d.Vec2, 0, len(samps))
	for _, sp := range samps {
		chinePts = append(chinePts, mapSide(sp.x, sp.zc))
	}
	doc.AddPolyline(standards.LayerIMLVisible, chinePts, false)

	// Nose pitot probe & radome hinge seam.
	if isPrimary {
		pNose := mapSide(xStart, samps[0].zc)
		pTip := mapSide(xStart-math.Min(0.75, 0.045*fLen), samps[0].zc)
		doc.AddLine(standards.LayerIMLVisible, pNose.X, pNose.Y, pTip.X, pTip.Y)
		if _, _, zLo, zHi, ok := evalGAFusBoundsAtX(samps, xStart+0.13*fLen); ok && zHi-zLo > 0.08 {
			a, b := mapSide(xStart+0.13*fLen, zLo), mapSide(xStart+0.13*fLen, zHi)
			doc.AddLine(standards.LayerIMLVisible, a.X, a.Y, b.X, b.Y)
		}
	}

	// Circumferential structural station frame seams every ~1.35 m.
	frameStep := clampFloat(fLen/12.0, 1.15, 1.50)
	for xM := xStart + frameStep; xM < xEnd-0.35*frameStep; xM += frameStep {
		_, _, zLo, zHi, ok := evalGAFusBoundsAtX(samps, xM)
		if !ok || zHi-zLo < 0.08 {
			continue
		}
		a, b := mapSide(xM, zLo), mapSide(xM, zHi)
		doc.AddLine(standards.LayerIMLVisible, a.X, a.Y, b.X, b.Y)
	}

	if isPrimary && isFighter {
		// EOTS chin sensor window under forward fuselage (~18-22% length).
		xE0, xE1 := xStart+0.17*fLen, xStart+0.22*fLen
		if _, _, zLo, zHi, ok := evalGAFusBoundsAtX(samps, 0.5*(xE0+xE1)); ok && zHi-zLo > 0.25 {
			drop := math.Min(0.18, 0.14*(zHi-zLo))
			doc.AddPolyline(standards.LayerIMLVisible, []math3d.Vec2{
				mapSide(xE0, zLo),
				mapSide(xE0+0.25*(xE1-xE0), zLo-drop),
				mapSide(xE1-0.20*(xE1-xE0), zLo-drop),
				mapSide(xE1, zLo),
			}, false)
		}
		// Side avionics / gun / engine-bay maintenance hatches & NACA cooling louvres.
		for _, frac := range []float64{0.38, 0.54, 0.74} {
			hx0 := xStart + frac*fLen
			hx1 := hx0 + 0.07*fLen
			_, _, zLo, zHi, ok := evalGAFusBoundsAtX(samps, 0.5*(hx0+hx1))
			if !ok || zHi-zLo < 0.35 {
				continue
			}
			zc := 0.5 * (zLo + zHi)
			hh := 0.22 * (zHi - zLo)
			pA, pB := mapSide(hx0, zc-hh), mapSide(hx1, zc+hh)
			drawChamferedHatch(doc, standards.LayerIMLVisible,
				math.Min(pA.X, pB.X), math.Min(pA.Y, pB.Y),
				math.Abs(pB.X-pA.X), math.Abs(pB.Y-pA.Y), 0.7*tScale)
		}
		// Convergent-divergent exhaust nozzle petals at aft fuselage.
		aft := samps[len(samps)-1]
		nozLen := math.Min(0.95, 0.065*fLen)
		if nozLen > 0.08 && aft.zMax-aft.zMin > 0.15 {
			nA, nB := mapSide(aft.x-nozLen, aft.zMin), mapSide(aft.x-nozLen, aft.zMax)
			doc.AddLine(standards.LayerIMLVisible, nA.X, nA.Y, nB.X, nB.Y)
			for k := 1; k <= 5; k++ {
				fr := float64(k) / 6.0
				z0 := lerp(aft.zMin, aft.zMax, fr)
				z1 := lerp(aft.zMin+0.08*(aft.zMax-aft.zMin), aft.zMax-0.08*(aft.zMax-aft.zMin), fr)
				p0, p1 := mapSide(aft.x-nozLen, z0), mapSide(aft.x, z1)
				doc.AddLine(standards.LayerIMLVisible, p0.X, p0.Y, p1.X, p1.Y)
			}
		}
	}
}

func drawGACanopyInteriorSide(doc *vector.SheetDocument, samps []gaFusSample, mapSide func(float64, float64) math3d.Vec2) {
	if len(samps) < 2 {
		return
	}
	x0, x1 := samps[0].x, samps[len(samps)-1].x
	cLen := x1 - x0
	if cLen < 0.3 {
		return
	}
	// Canopy sill latch line along lower rim.
	sillPts := make([]math3d.Vec2, 0, len(samps))
	for _, sp := range samps {
		sillPts = append(sillPts, mapSide(sp.x, sp.zMin+0.08*(sp.zMax-sp.zMin)))
	}
	doc.AddPolyline(standards.LayerIMLVisible, sillPts, false)
	// Windshield arch bow (24%) & aft frame (78%).
	for _, fr := range []float64{0.24, 0.78} {
		if _, _, zLo, zHi, ok := evalGAFusBoundsAtX(samps, x0+fr*cLen); ok && zHi-zLo > 0.08 {
			a, b := mapSide(x0+fr*cLen, zLo), mapSide(x0+(fr+0.04)*cLen, zHi)
			doc.AddLine(standards.LayerIMLVisible, a.X, a.Y, b.X, b.Y)
		}
	}
	// Instrument glare shield, HUD glass combiner (angled 45 deg), and inclined ACES II ejection seat.
	_, _, zLo, zHi, ok := evalGAFusBoundsAtX(samps, x0+0.48*cLen)
	if !ok || zHi-zLo < 0.15 {
		return
	}
	h := zHi - zLo
	// Instrument glare shield & angled HUD combiner glass.
	gA := mapSide(x0+0.12*cLen, zLo+0.12*h)
	gB := mapSide(x0+0.27*cLen, zLo+0.34*h)
	doc.AddLine(standards.LayerIMLVisible, gA.X, gA.Y, gB.X, gB.Y)
	hudA := mapSide(x0+0.20*cLen, zLo+0.32*h)
	hudB := mapSide(x0+0.28*cLen, zLo+0.64*h)
	doc.AddLine(standards.LayerIMLVisible, hudA.X, hudA.Y, hudB.X, hudB.Y)
	// ACES II ejection seat inclined seat back + headrest box.
	seatBot := mapSide(x0+0.46*cLen, zLo+0.10*h)
	seatTop := mapSide(x0+0.58*cLen, zLo+0.80*h)
	seatHead := mapSide(x0+0.64*cLen, zLo+0.78*h)
	seatBack := mapSide(x0+0.54*cLen, zLo+0.10*h)
	doc.AddPolyline(standards.LayerIMLVisible, []math3d.Vec2{seatBot, seatTop, seatHead, seatBack}, true)
}

func drawGAFallbackCockpitSide(doc *vector.SheetDocument, samps []gaFusSample, mapSide func(float64, float64) math3d.Vec2) {
	xStart, xEnd := samps[0].x, samps[len(samps)-1].x
	fLen := xEnd - xStart
	x0, x1 := xStart+0.17*fLen, xStart+0.36*fLen
	_, _, _, zHi, ok := evalGAFusBoundsAtX(samps, 0.5*(x0+x1))
	if !ok {
		return
	}
	// Draw crisp windshield bow + HUD + headrest inside upper forward fuselage.
	hudA := mapSide(x0+0.22*(x1-x0), zHi-0.18)
	hudB := mapSide(x0+0.30*(x1-x0), zHi-0.04)
	doc.AddLine(standards.LayerIMLVisible, hudA.X, hudA.Y, hudB.X, hudB.Y)
	seatA := mapSide(x0+0.52*(x1-x0), zHi-0.22)
	seatB := mapSide(x0+0.62*(x1-x0), zHi-0.03)
	doc.AddLine(standards.LayerIMLVisible, seatA.X, seatA.Y, seatB.X, seatB.Y)
}

func drawAftNozzleRings(doc *vector.SheetDocument, cx, cy, r float64) {
	if r <= 0.8 {
		return
	}
	// Outer turkey-feather shroud, nozzle throat ring, afterburner flameholder ring, & center cone.
	doc.AddCircle(standards.LayerOMLVisible, cx, cy, r)
	doc.AddCircle(standards.LayerIMLVisible, cx, cy, r*0.80)
	doc.AddCircle(standards.LayerIMLVisible, cx, cy, r*0.52)
	doc.AddCircle(standards.LayerIMLVisible, cx, cy, r*0.22)
	// 18 radial convergent-divergent nozzle petals + 6 flameholder radial spokes.
	for k := 0; k < 18; k++ {
		ang := float64(k) * 2.0 * math.Pi / 18.0
		doc.AddLine(standards.LayerIMLVisible,
			cx+r*0.80*math.Cos(ang), cy+r*0.80*math.Sin(ang),
			cx+r*math.Cos(ang), cy+r*math.Sin(ang))
		if k%3 == 0 {
			doc.AddLine(standards.LayerIMLVisible,
				cx+r*0.22*math.Cos(ang), cy+r*0.22*math.Sin(ang),
				cx+r*0.52*math.Cos(ang), cy+r*0.52*math.Sin(ang))
		}
	}
}

func drawCGTargetSymbol(doc *vector.SheetDocument, cx, cy, r float64) {
	doc.AddCircle(standards.LayerDimGDT, cx, cy, r)
	doc.AddLine(standards.LayerDimGDT, cx-r*1.5, cy, cx+r*1.5, cy)
	doc.AddLine(standards.LayerDimGDT, cx, cy-r*1.5, cx, cy+r*1.5)
	// Fill top-right (0..90 deg) and bottom-left (180..270 deg) quadrants.
	for _, startDeg := range []float64{0, 180} {
		pts := make([]math3d.Vec2, 0, 10)
		pts = append(pts, math3d.Vec2{X: cx, Y: cy})
		for i := 0; i <= 8; i++ {
			ang := (startDeg + float64(i)*90.0/8.0) * math.Pi / 180.0
			pts = append(pts, math3d.Vec2{X: cx + r*math.Cos(ang), Y: cy + r*math.Sin(ang)})
		}
		doc.AddFilledPolygon(standards.LayerDimGDT, pts)
	}
}

// drawNPMarkerSymbol draws a crisp aerospace Aerodynamic Neutral Point (NP)
// triangle datum symbol with vertical reference crosshair and "NP" tag.
func drawNPMarkerSymbol(doc *vector.SheetDocument, cx, cy, r, tScale float64) {
	tri := []math3d.Vec2{
		{X: cx, Y: cy + r*1.15},
		{X: cx - r*0.95, Y: cy - r*0.85},
		{X: cx + r*0.95, Y: cy - r*0.85},
	}
	doc.AddPolyline(standards.LayerDimGDT, tri, true)
	doc.AddLine(standards.LayerDimGDT, cx, cy-r*1.55, cx, cy+r*1.55)
	doc.AddLine(standards.LayerDimGDT, cx-r*1.3, cy, cx+r*1.3, cy)
	doc.AddText(standards.LayerDimGDT, cx, cy+r*1.85, 3.2*tScale, vector.AlignCenter, "NP", true)
}

type sheetFeasibilityMetrics struct {
	dfmBuildable     bool
	dfmBlockers      int
	cgXM             float64
	npXM             float64
	staticMarginPct  float64
	twDry            float64
	twAB             float64
	airflowOK        bool
	airflowSummary   string
	ldMaxEst         float64
	wingLoadingKgM2  float64
	verdict          string
}

func estimateSheetNeutralPointX(m *model.AircraftModel) float64 {
	if m == nil {
		return 0
	}
	fallback := finiteOr(m.Ref.MRCCAD.X, 0)
	var sumW, sumWX float64
	for _, w := range m.Geometry.Wings {
		if len(w.Sections) < 2 {
			continue
		}
		role := strings.ToLower(strings.TrimSpace(w.Role))
		if role == "vstab" || role == "winglet" {
			continue
		}
		var halfArea, macNum, macXNum float64
		curX := w.OriginCAD.X
		for i := 1; i < len(w.Sections); i++ {
			prev := w.Sections[i-1]
			sec := w.Sections[i]
			ds := sec.SpanY - prev.SpanY
			cosD := math.Cos(sec.Dihedral)
			if role == "vtail" && math.Abs(sec.Dihedral) < 1e-6 {
				cosD = math.Cos(math.Pi * 0.25)
			}
			tanSw := math.Tan(clampFloat(sec.SweepRad, -1.5, 1.5))
			nextX := curX + ds*tanSw + sec.SweepFrac*(prev.Chord-sec.Chord)
			projH := math.Abs(ds * cosD)
			if projH > 1e-9 && prev.Chord > 1e-9 {
				c0, c1 := prev.Chord, sec.Chord
				segArea := 0.5 * (c0 + c1) * projH
				lam := c1 / c0
				segMAC := (2.0 / 3.0) * c0 * (1.0 + lam + lam*lam) / (1.0 + lam)
				etaMAC := (1.0 + 2.0*lam) / (3.0 * (1.0 + lam))
				leX := curX + etaMAC*(nextX-curX)
				halfArea += segArea
				macNum += segArea * segMAC
				macXNum += segArea * leX
			}
			curX = nextX
		}
		if halfArea <= 1e-9 {
			continue
		}
		area := halfArea
		if w.Symmetric {
			area *= 2.0
		}
		surfMAC := macNum / halfArea
		surfACX := (macXNum / halfArea) + 0.25*surfMAC
		eff := 1.0
		if role == "hstab" || role == "vtail" {
			eff = 0.85
		}
		sumW += eff * area
		sumWX += eff * area * surfACX
	}
	if sumW > 1e-9 {
		return finiteOr(sumWX/sumW, fallback)
	}
	return fallback
}

func computeSheetFeasibilityMetrics(m *model.AircraftModel, hw *hardware.HardwareLayout, massKg float64) sheetFeasibilityMetrics {
	out := sheetFeasibilityMetrics{
		dfmBuildable: true,
		airflowOK:    true,
		verdict:      "FLIGHT-READY / CERTIFIABLE",
	}
	if m == nil {
		out.dfmBuildable = false
		out.verdict = "DESIGN REVIEW REQUIRED"
		return out
	}
	rep := dfm.EvaluateBuildability(m, hw)
	out.dfmBuildable = rep.Buildable && rep.BlockerCount == 0
	out.dfmBlockers = rep.BlockerCount

	cgX := finiteOr(m.Ref.MRCCAD.X, 0)
	if hw != nil && len(hw.Items) > 0 {
		hm := hardware.ComputeBuiltUpMass(m, hw, "")
		if hm.TotalMassKg > 1.0 && !math.IsNaN(hm.TotalMassKg) {
			massKg = hm.TotalMassKg
			cgX = hm.CG.X
		}
	}
	npX := estimateSheetNeutralPointX(m)
	out.cgXM = cgX
	out.npXM = npX
	if m.Ref.CRef > 1e-6 {
		out.staticMarginPct = ((npX - cgX) / m.Ref.CRef) * 100.0
	}

	var dryN, abN float64
	for _, pr := range m.Propulsion {
		cnt := float64(max(1, pr.Count))
		dryN += pr.MaxThrustN * cnt
		ab := pr.MaxABThrustN
		if ab <= 0 {
			ab = pr.MaxThrustN
		}
		abN += ab * cnt
	}
	if hw != nil {
		var hwDry, hwAB float64
		for _, it := range hw.Items {
			if it.Category != hardware.CategoryEngine {
				continue
			}
			cnt := float64(it.InstanceCount())
			dKN, aKN := it.ThrustSLkN, it.ThrustSLkN
			if entry, ok := hardware.Lookup(it.CatalogID); ok {
				if entry.DryThrustKN > 0 {
					dKN = entry.DryThrustKN
				}
				if entry.ABThrustKN > 0 {
					aKN = entry.ABThrustKN
				}
			}
			if aKN < dKN {
				aKN = dKN
			}
			hwDry += dKN * 1000.0 * cnt
			hwAB += aKN * 1000.0 * cnt
		}
		if hwDry > dryN {
			dryN = hwDry
		}
		if hwAB > abN {
			abN = hwAB
		}
	}
	if massKg > 1.0 {
		out.twDry = dryN / (massKg * 9.80665)
		out.twAB = abN / (massKg * 9.80665)
	}
	if m.Ref.SRef > 1e-6 {
		out.wingLoadingKgM2 = massKg / m.Ref.SRef
		ar := (m.Ref.BRef * m.Ref.BRef) / m.Ref.SRef
		// Classic aerodynamic estimate L/D_max = 0.5 * sqrt(pi * e * AR / CD0).
		cd0 := 0.022
		if isMilitaryFighterModel(m) {
			cd0 = 0.019
		}
		out.ldMaxEst = 0.5 * math.Sqrt(math.Pi*0.80*math.Max(1.5, ar)/cd0)
	}

	plumb := hardware.ComputePropulsionPlumbing(m, hw, 0.85)
	conn := 0
	for _, t := range plumb.AirTunnels {
		if t.Connected {
			conn++
		}
	}
	unob := 0
	for _, e := range plumb.Exhausts {
		if e.Unobstructed {
			unob++
		}
	}
	if len(plumb.AirTunnels) > 0 && conn < len(plumb.AirTunnels) {
		out.airflowOK = false
	}
	if len(plumb.Exhausts) > 0 && unob < len(plumb.Exhausts) {
		out.airflowOK = false
	}
	if len(plumb.PlumeHazards) > 0 {
		out.airflowOK = false
	}
	if len(plumb.Exhausts) == 0 && len(m.Propulsion) == 0 {
		out.airflowSummary = "UNPOWERED / GLIDER"
	} else if out.airflowOK {
		out.airflowSummary = fmt.Sprintf("T/W %.2f/%.2f | INTAKE->ENG->EXH OK", out.twDry, out.twAB)
	} else {
		out.airflowSummary = fmt.Sprintf("T/W %.2f/%.2f | AIRFLOW/PLUME CHECK", out.twDry, out.twAB)
	}

	if !out.dfmBuildable || !out.airflowOK || out.staticMarginPct < -8.0 {
		out.verdict = "DESIGN REVIEW REQUIRED"
	}
	return out
}

// drawGABillOfMaterials renders a shop-floor aerospace Bill of Materials (top-level
// assemblies) directly above the Title Block, populated from the aircraft's airframe
// bodies, lifting surfaces, nacelles, and major OEM hardware assemblies.
func drawGABillOfMaterials(
	doc *vector.SheetDocument,
	m *model.AircraftModel,
	hw *hardware.HardwareLayout,
	prefix string,
	x, y, w, h, tScale float64,
) {
	type bomRow struct {
		item   string
		partNo string
		desc   string
		matl   string
		qty    string
		mass   string
	}
	matlAirframe := nonEmpty(m.Structure.MaterialSpec, "IM7/8552 CFRP")
	if len(matlAirframe) > 16 {
		matlAirframe = matlAirframe[:16]
	}
	var rows []bomRow
	itemNo := 1
	addRow := func(partNo, desc, matl string, qty int, massKg float64) {
		if len(rows) >= 7 {
			return
		}
		massStr := "-"
		if massKg > 0.05 {
			massStr = fmt.Sprintf("%.0f", massKg)
		}
		rows = append(rows, bomRow{
			item:   fmt.Sprintf("%02d", itemNo),
			partNo: partNo,
			desc:   strings.ToUpper(desc),
			matl:   strings.ToUpper(matl),
			qty:    fmt.Sprintf("%d", max(1, qty)),
			mass:   massStr,
		})
		itemNo++
	}

	for i, f := range m.Geometry.Fuselages {
		mat := matlAirframe
		if f.IsCanopy() {
			mat = "POLYCARB / ITO"
		}
		addRow(fmt.Sprintf("%s-FUS%02d", prefix, i+1), nonEmpty(f.Name, f.ID), mat, 1, 0)
	}
	for i, wg := range m.Geometry.Wings {
		qty := 1
		if wg.Symmetric {
			qty = 2
		}
		addRow(fmt.Sprintf("%s-WNG%02d", prefix, i+1), nonEmpty(wg.Name, wg.ID), matlAirframe, qty, 0)
	}
	for i, nac := range m.Geometry.Nacelles {
		qty := 1
		if nac.Symmetric {
			qty = 2
		}
		addRow(fmt.Sprintf("%s-NAC%02d", prefix, i+1), nonEmpty(nac.Name, nac.ID), "TI-6AL-4V AMS4911", qty, 0)
	}
	if hw != nil {
		for i, it := range hw.Items {
			if it.Category == hardware.CategoryEngine || it.Category == hardware.CategoryAvionics || it.Category == hardware.CategoryCockpit {
				addRow(fmt.Sprintf("%s-HW%02d", prefix, i+1), nonEmpty(it.Name, it.ID), "OEM / MIL-STD", it.InstanceCount(), it.DryMassKg*float64(it.InstanceCount()))
			}
		}
	} else if len(m.Propulsion) > 0 {
		pr := m.Propulsion[0]
		addRow(fmt.Sprintf("%s-ENG01", prefix), nonEmpty(pr.Name, pr.Type), "INCONEL 718 / TI", max(1, pr.Count), 0)
	}
	if len(rows) == 0 {
		addRow(prefix+"-00-100", "AIRFRAME PRIMARY ASSEMBLY", matlAirframe, 1, 0)
	}

	doc.AddRect(standards.LayerTitleBlock, x, y, w, h)
	titleH := 7.8 * tScale
	colHdrH := 6.6 * tScale
	doc.AddLine(standards.LayerTitleBlock, x, y+h-titleH, x+w, y+h-titleH)
	doc.AddText(standards.LayerTitleBlock, x+3.0*tScale, y+h-titleH+2.1*tScale, 3.6*tScale, vector.AlignLeft, "BILL OF MATERIALS (TOP-LEVEL ASSEMBLIES)", true)

	hdrBotY := y + h - titleH - colHdrH
	doc.AddLine(standards.LayerTitleBlock, x, hdrBotY, x+w, hdrBotY)

	// Column right edges: ITEM | PART NO. | DESCRIPTION | MATERIAL / SPEC | QTY | MASS kg
	colFrac := []float64{0.07, 0.27, 0.57, 0.81, 0.89, 1.00}
	colX := make([]float64, len(colFrac)+1)
	colX[0] = x
	for i, f := range colFrac {
		colX[i+1] = x + w*f
		if i < len(colFrac)-1 {
			doc.AddLine(standards.LayerTitleBlock, colX[i+1], y, colX[i+1], y+h-titleH)
		}
	}
	headers := []string{"ITEM", "PART NO.", "DESCRIPTION", "MATERIAL / SPEC", "QTY", "MASS"}
	for i, hdr := range headers {
		cx := colX[i] + 1.8*tScale
		align := vector.AlignLeft
		if i == 0 || i >= 4 {
			cx = 0.5 * (colX[i] + colX[i+1])
			align = vector.AlignCenter
		}
		doc.AddText(standards.LayerTitleBlock, cx, hdrBotY+1.9*tScale, 2.6*tScale, align, hdr, true)
	}

	rowH := (hdrBotY - y) / float64(len(rows))
	for i, r := range rows {
		ry := hdrBotY - float64(i+1)*rowH
		if i < len(rows)-1 {
			doc.AddLine(standards.LayerTitleBlock, x, ry, x+w, ry)
		}
		vals := []string{r.item, r.partNo, r.desc, r.matl, r.qty, r.mass}
		for c, val := range vals {
			cw := (colX[c+1] - colX[c]) - 3.0*tScale
			vh := 2.7 * tScale
			if float64(len(val))*vh*0.60 > cw && len(val) > 0 {
				vh = math.Max(2.1*tScale, cw/(float64(len(val))*0.60))
			}
			maxCh := max(3, int(math.Floor(cw/(vh*0.60))))
			val = truncateASCII(val, maxCh)
			tx := colX[c] + 1.6*tScale
			align := vector.AlignLeft
			if c == 0 || c >= 4 {
				tx = 0.5 * (colX[c] + colX[c+1])
				align = vector.AlignCenter
			}
			doc.AddText(standards.LayerTitleBlock, tx, ry+rowH*0.26, vh, align, val, true)
		}
	}
}

func drawGALinearDimH(doc *vector.SheetDocument, x1, x2, refY, dimY, textH float64, label string) {
	if x2 < x1 {
		x1, x2 = x2, x1
	}
	if x2-x1 < 4.0 {
		return
	}
	dir := 1.0
	if dimY < refY {
		dir = -1.0
	}
	// ISO 129-1 / DIN 406 / GB/T 4458.4: 1.5 mm gap from feature, 2.0 mm overshoot,
	// unbroken continuous dimension line, 15-degree (3:1) filled arrowheads, text ABOVE line.
	gap := 1.5 * dir
	overshoot := 2.0 * dir
	startY := refY + gap
	if (dir > 0 && startY > dimY) || (dir < 0 && startY < dimY) {
		startY = refY
	}
	doc.AddLine(standards.LayerDimGDT, x1, startY, x1, dimY+overshoot)
	doc.AddLine(standards.LayerDimGDT, x2, startY, x2, dimY+overshoot)
	doc.AddLine(standards.LayerDimGDT, x1, dimY, x2, dimY)
	aLen := math.Min(3.2, (x2-x1)*0.22)
	doc.AddArrowhead(standards.LayerDimGDT, x1, dimY, 1, 0, aLen, aLen/6.0)
	doc.AddArrowhead(standards.LayerDimGDT, x2, dimY, -1, 0, aLen, aLen/6.0)
	doc.AddText(standards.LayerDimGDT, 0.5*(x1+x2), dimY+1.3, textH, vector.AlignCenter, label, true)
}

func drawGALinearDimV(doc *vector.SheetDocument, dimX, y1, y2, refX, textH float64, label string) {
	if y2 < y1 {
		y1, y2 = y2, y1
	}
	if y2-y1 < 4.0 {
		return
	}
	dir := 1.0
	if dimX < refX {
		dir = -1.0
	}
	gap := 1.5 * dir
	overshoot := 2.0 * dir
	startX := refX + gap
	if (dir > 0 && startX > dimX) || (dir < 0 && startX < dimX) {
		startX = refX
	}
	doc.AddLine(standards.LayerDimGDT, startX, y1, dimX+overshoot, y1)
	doc.AddLine(standards.LayerDimGDT, startX, y2, dimX+overshoot, y2)
	doc.AddLine(standards.LayerDimGDT, dimX, y1, dimX, y2)
	aLen := math.Min(3.2, (y2-y1)*0.22)
	doc.AddArrowhead(standards.LayerDimGDT, dimX, y1, 0, 1, aLen, aLen/6.0)
	doc.AddArrowhead(standards.LayerDimGDT, dimX, y2, 0, -1, aLen, aLen/6.0)
	doc.Texts = append(doc.Texts, vector.Text{
		Layer:    standards.LayerDimGDT,
		Pos:      math3d.Vec2{X: dimX - 1.6, Y: 0.5 * (y1 + y2)},
		HeightMM: textH,
		AngleRad: math.Pi * 0.5,
		Align:    vector.AlignCenter,
		Content:  label,
		IsChrome: true,
	})
}

func drawGALeaderCallout(doc *vector.SheetDocument, occ *layout.OccupancyIndex, target, anchor math3d.Vec2, textH float64, label string) {
	placed := occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT, anchor, textH, vector.AlignLeft, label)
	textW := float64(len(label)) * textH * 0.54
	// ISO 129 / GB/T 4458.4 leader: straight diagonal stem with 15-degree filled arrowhead
	// touching the exact target feature + horizontal landing shoulder directly under text.
	shoulderY := placed.Y - 1.0
	if target.X >= placed.X+textW*0.5 {
		elbow := math3d.Vec2{X: placed.X + textW + 2.2, Y: shoulderY}
		shoulderStart := placed.X - 0.6
		doc.AddLine(standards.LayerDimGDT, target.X, target.Y, elbow.X, elbow.Y)
		doc.AddLine(standards.LayerDimGDT, shoulderStart, shoulderY, elbow.X, elbow.Y)
		doc.AddArrowhead(standards.LayerDimGDT, target.X, target.Y, elbow.X-target.X, elbow.Y-target.Y, 3.2, 0.52)
		return
	}
	elbow := math3d.Vec2{X: placed.X - 2.2, Y: shoulderY}
	shoulderEnd := placed.X + textW + 0.6
	doc.AddLine(standards.LayerDimGDT, target.X, target.Y, elbow.X, elbow.Y)
	doc.AddLine(standards.LayerDimGDT, elbow.X, elbow.Y, shoulderEnd, shoulderY)
	doc.AddArrowhead(standards.LayerDimGDT, target.X, target.Y, elbow.X-target.X, elbow.Y-target.Y, 3.2, 0.52)
}

// addAnnularMaterialHatch constructs a slit-connected annular polygon between outer OML
// and inner IML contours and fills ONLY the structural wall thickness with an ISO 128-50
// material-specific hatch pattern, leaving the interior cabin/systems bay clean.
func addAnnularMaterialHatch(doc *vector.SheetDocument, outer, inner []math3d.Vec2, pattern standards.HatchPattern, spacingMM float64) {
	if len(outer) < 3 || len(inner) < 3 {
		return
	}
	ring := make([]math3d.Vec2, 0, len(outer)+len(inner)+2)
	ring = append(ring, outer...)
	ring = append(ring, outer[0])
	for i := len(inner) - 1; i >= 0; i-- {
		ring = append(ring, inner[i])
	}
	ring = append(ring, inner[len(inner)-1])
	doc.AddHatchPolygon(standards.LayerHatch, ring, pattern, spacingMM)
}

// drawAsymmetricInternalSystems renders realistic, non-mirrored aerospace internal
// system routings inside a fuselage cross-section cavity: port hydraulic & ECS ducts,
// starboard fuel transfer manifolds & 270VDC/1553B avionics wire harnesses, offset
// keel webs, and station-specific mission avionics LRU racks.
func drawAsymmetricInternalSystems(doc *vector.SheetDocument, cx, cy, cavW, cavH float64, stationIdx int, tScale float64) {
	if cavW < 5.0*tScale || cavH < 4.0*tScale {
		return
	}
	// Offset asymmetric structural floor / shelf + vertical keel web (shifted slightly port).
	keelX := cx - cavW*0.06
	shelfY := cy - cavH*0.08
	doc.AddLine(standards.LayerIMLVisible, cx-cavW*0.44, shelfY, cx+cavW*0.44, shelfY)
	doc.AddLine(standards.LayerIMLVisible, keelX, cy-cavH*0.42, keelX, shelfY)

	rSmall := math.Max(0.75*tScale, math.Min(cavW, cavH)*0.055)
	rMed := rSmall * 1.45

	switch stationIdx % 6 {
	case 0: // Forward Radome / Avionics bay: port liquid-cooling manifold, stbd AESA power rack
		doc.AddCircle(standards.LayerIMLVisible, cx-cavW*0.24, cy+cavH*0.08, rMed)
		doc.AddCircle(standards.LayerIMLVisible, cx-cavW*0.24, cy-cavH*0.18, rSmall)
		doc.AddRect(standards.LayerIMLVisible, cx+cavW*0.06, cy-cavH*0.04, cavW*0.28, cavH*0.26)
		doc.AddLine(standards.LayerHidden, cx+cavW*0.06, cy+cavH*0.09, cx+cavW*0.34, cy+cavH*0.09)
	case 1: // Cockpit / Forward Fuselage: port ECS bleed duct, stbd OBOGS + avionics console
		doc.AddCircle(standards.LayerIMLVisible, cx-cavW*0.30, cy-cavH*0.22, rMed*1.15)
		doc.AddRect(standards.LayerIMLVisible, cx-cavW*0.20, cy+cavH*0.02, cavW*0.34, cavH*0.28)
		doc.AddRect(standards.LayerIMLVisible, cx+cavW*0.18, cy-cavH*0.28, cavW*0.18, cavH*0.18)
		doc.AddCircle(standards.LayerIMLVisible, cx+cavW*0.28, cy+cavH*0.14, rSmall)
		doc.AddCircle(standards.LayerIMLVisible, cx+cavW*0.22, cy+cavH*0.20, rSmall)
	case 2: // Forward Weapons Bay & Fuel: port 5000 PSI HYD A twin lines, stbd fuel xfer + 270VDC harness
		doc.AddCircle(standards.LayerIMLVisible, cx-cavW*0.32, cy+cavH*0.14, rSmall)
		doc.AddCircle(standards.LayerIMLVisible, cx-cavW*0.24, cy+cavH*0.14, rSmall)
		doc.AddRect(standards.LayerIMLVisible, cx-cavW*0.24, cy-cavH*0.38, cavW*0.42, cavH*0.26)
		doc.AddCircle(standards.LayerIMLVisible, cx+cavW*0.26, cy+cavH*0.16, rMed*1.2)
		doc.AddRect(standards.LayerHidden, cx+cavW*0.22, cy-cavH*0.26, cavW*0.16, cavH*0.14)
	case 3: // Wing Carry-Through Titanium Box: asymmetric webs, port HYD/EHA servo bay, stbd fuel collector + 1553B
		doc.AddLine(standards.LayerIMLVisible, cx-cavW*0.26, cy-cavH*0.38, cx-cavW*0.26, cy+cavH*0.34)
		doc.AddLine(standards.LayerIMLVisible, cx+cavW*0.18, cy-cavH*0.38, cx+cavW*0.18, cy+cavH*0.34)
		doc.AddRect(standards.LayerIMLVisible, cx-cavW*0.40, cy-cavH*0.02, cavW*0.12, cavH*0.22)
		doc.AddCircle(standards.LayerIMLVisible, cx-cavW*0.34, cy-cavH*0.20, rSmall)
		doc.AddCircle(standards.LayerIMLVisible, cx+cavW*0.28, cy+cavH*0.14, rMed*1.1)
		doc.AddCircle(standards.LayerIMLVisible, cx+cavW*0.30, cy-cavH*0.18, rSmall)
		doc.AddCircle(standards.LayerIMLVisible, cx+cavW*0.23, cy-cavH*0.24, rSmall)
	case 4: // Engine Bay / Twin Firewall: central firewall shifted slightly + port fire bottle/bleed + stbd fuel boost
		doc.AddLine(standards.LayerOMLVisible, cx-cavW*0.03, cy-cavH*0.40, cx-cavW*0.03, cy+cavH*0.38)
		doc.AddCircle(standards.LayerIMLVisible, cx-cavW*0.26, cy+cavH*0.04, rMed*1.4)
		doc.AddCircle(standards.LayerIMLVisible, cx-cavW*0.32, cy-cavH*0.24, rSmall)
		doc.AddCircle(standards.LayerIMLVisible, cx+cavW*0.24, cy+cavH*0.02, rMed*1.4)
		doc.AddRect(standards.LayerIMLVisible, cx+cavW*0.04, cy+cavH*0.18, cavW*0.16, cavH*0.14)
		doc.AddCircle(standards.LayerIMLVisible, cx+cavW*0.30, cy-cavH*0.22, rMed)
	default: // Aft Tail / Exhaust Frame: port APU exhaust/bleed duct, stbd tail-actuator EHA manifold
		doc.AddCircle(standards.LayerIMLVisible, cx-cavW*0.24, cy+cavH*0.12, rMed*1.25)
		doc.AddRect(standards.LayerIMLVisible, cx+cavW*0.10, cy-cavH*0.04, cavW*0.24, cavH*0.24)
		doc.AddCircle(standards.LayerIMLVisible, cx+cavW*0.28, cy-cavH*0.22, rSmall)
		doc.AddCircle(standards.LayerIMLVisible, cx+cavW*0.20, cy-cavH*0.22, rSmall)
	}
}

func drawGAGraphicScaleBar(doc *vector.SheetDocument, x, y, scale, tScale, maxWidthMM float64) {
	mmPerM := 1000.0 * scale
	if mmPerM <= 0 {
		return
	}
	// Choose clean total bar length in meters (2, 5, 10, 20, 50m) fitting inside maxWidthMM.
	totalM := 10.0
	for _, cand := range []float64{50, 20, 10, 5, 2, 1} {
		if cand*mmPerM <= maxWidthMM*0.82 && cand*mmPerM >= 45.0*tScale {
			totalM = cand
			break
		}
	}
	stepM := totalM / 5.0
	if totalM == 10 {
		stepM = 1.0
	} else if totalM == 5 {
		stepM = 1.0
	}
	barW := totalM * mmPerM
	if barW > maxWidthMM {
		barW = maxWidthMM
		stepM = totalM / 5.0
	}
	barH := 4.2 * tScale
	nSegs := int(math.Round(totalM / stepM))
	if nSegs < 2 {
		nSegs = 5
	}
	segW := barW / float64(nSegs)

	doc.AddRect(standards.LayerTitleBlock, x, y, barW, barH)
	for i := 0; i < nSegs; i++ {
		sx := x + float64(i)*segW
		if i%2 == 0 {
			doc.AddFilledRect(standards.LayerTitleBlock, sx, y, segW, barH)
		}
		if i == 0 || i == nSegs || i%2 == 0 || nSegs <= 5 {
			doc.AddLine(standards.LayerTitleBlock, sx, y+barH, sx, y+barH+2.0*tScale)
			valM := float64(i) * stepM
			lbl := fmt.Sprintf("%.0f", valM)
			if i == nSegs {
				lbl = fmt.Sprintf("%.0f m", valM)
			}
			doc.AddText(standards.LayerTitleBlock, sx, y+barH+3.0*tScale, 3.8*tScale, vector.AlignCenter, lbl, true)
		}
	}
	doc.AddLine(standards.LayerTitleBlock, x+barW, y+barH, x+barW, y+barH+2.0*tScale)
	doc.AddText(standards.LayerTitleBlock, x+barW, y+barH+3.0*tScale, 3.8*tScale, vector.AlignCenter, fmt.Sprintf("%.0f m", totalM), true)
	doc.AddText(standards.LayerTitleBlock, x+barW+12.0*tScale, y+0.6*tScale, 4.0*tScale, vector.AlignLeft,
		fmt.Sprintf("SCALE %s", formatGAScale(scale)), true)
}

// resolveEffectiveAircraftMassKg returns the summed explicit MassItems mass,
// falling back to the built-up hardware mass report when MassItems is empty
// (e.g. hardware-packaged aircraft built from scratch or MCP).
func resolveEffectiveAircraftMassKg(m *model.AircraftModel, hw *hardware.HardwareLayout) float64 {
	if m == nil {
		return 0
	}
	totalMass := 0.0
	for _, mi := range m.MassItems {
		if isFinite(mi.MassKg) && mi.MassKg > 0 {
			totalMass += mi.MassKg
		}
	}
	if totalMass <= 0 && hw != nil && len(hw.Items) > 0 {
		rep := hardware.ComputeBuiltUpMass(m, hw, "")
		if isFinite(rep.TotalMassKg) && rep.TotalMassKg > 0 {
			totalMass = rep.TotalMassKg
		}
	}
	return totalMass
}

func drawGASpecTable(doc *vector.SheetDocument, m *model.AircraftModel, lengthM, spanM, heightM, massKg, x, y, w, h, tScale float64) {
	doc.AddRect(standards.LayerTitleBlock, x, y, w, h)
	powerplant := "UNPOWERED / GLIDER"
	if len(m.Propulsion) > 0 {
		pr := m.Propulsion[0]
		cnt := pr.Count
		if cnt <= 0 {
			cnt = 1
		}
		powerplant = fmt.Sprintf("%dx %s (%.1f kN)", cnt, strings.ToUpper(nonEmpty(pr.Name, pr.Type)), pr.MaxThrustN/1000.0)
	}
	rows := [][2]string{
		{"AIRCRAFT", strings.ToUpper(nonEmpty(m.Meta.Name, m.Meta.ID))},
		{"WINGSPAN / LENGTH", fmt.Sprintf("%.2f m (%.0f mm)  /  %.2f m (%.0f mm)", spanM, spanM*1000.0, lengthM, lengthM*1000.0)},
		{"HEIGHT / WING AREA", fmt.Sprintf("%.2f m (%.0f mm)  /  S_REF %.2f m2", heightM, heightM*1000.0, m.Ref.SRef)},
		{"MASS / CG DATUM", fmt.Sprintf("%.0f kg  /  FS %.0f mm  MAC %.3f m", massKg, m.Ref.MRCCAD.X*1000.0, m.Ref.CRef)},
		{"POWERPLANT", truncateASCII(powerplant, 40)},
		{"MFG / TOLERANCES", "ISO 2768-mK | ASME Y14.5-2018 | FINISH Ra 1.6 UM"},
	}
	headerH := 8.5 * tScale
	doc.AddLine(standards.LayerTitleBlock, x, y+h-headerH, x+w, y+h-headerH)
	doc.AddText(standards.LayerTitleBlock, x+3.0*tScale, y+h-headerH+2.4*tScale, 3.8*tScale, vector.AlignLeft, "PRINCIPAL SPECIFICATIONS & MANUFACTURING NOTES", true)
	colDiv := x + w*0.33
	doc.AddLine(standards.LayerTitleBlock, colDiv, y, colDiv, y+h-headerH)

	rowH := (h - headerH) / float64(len(rows))
	valAvailW := (x + w) - (colDiv + 4.5*tScale)
	for i, r := range rows {
		ry := y + h - headerH - float64(i+1)*rowH
		if i < len(rows)-1 {
			doc.AddLine(standards.LayerTitleBlock, x, ry, x+w, ry)
		}
		doc.AddText(standards.LayerTitleBlock, x+2.5*tScale, ry+rowH*0.28, 3.2*tScale, vector.AlignLeft, r[0], true)
		vh := 3.2 * tScale
		if float64(len(r[1]))*vh*0.65 > valAvailW {
			vh = math.Max(2.6*tScale, valAvailW/(float64(len(r[1]))*0.65))
		}
		doc.AddText(standards.LayerTitleBlock, colDiv+2.5*tScale, ry+rowH*0.28, vh, vector.AlignLeft, r[1], true)
	}
}

type gaSectionContour struct {
	ptsM      []math3d.Vec2 // world (Y, Z) in meters
	innerPtsM []math3d.Vec2 // optional inward offset wall/duct contour in meters
	closed    bool
	isWing    bool
}

type gaMultiBodySlice struct {
	xM         float64
	contours   []gaSectionContour
	minY, maxY float64
	minZ, maxZ float64
	hasBody    bool
}

// sliceAllBodiesAtStationX slices EVERY FuselageSpec (primary fuselage, bubble canopy,
// flanking engine nacelles, dorsal spines), EVERY NacelleSpec outer/inner duct circle,
// and intersecting wing/canard/V-tail root stubs at the exact axial station xM (meters).
func sliceAllBodiesAtStationX(
	m *model.AircraftModel,
	fusSamples [][]gaFusSample,
	wingSides [][]gaWingSide,
	xM float64,
) gaMultiBodySlice {
	sl := gaMultiBodySlice{
		xM:   xM,
		minY: math.Inf(1), maxY: math.Inf(-1),
		minZ: math.Inf(1), maxZ: math.Inf(-1),
	}
	expandBody := func(pts []math3d.Vec2) {
		for _, p := range pts {
			if !isFinite(p.X) || !isFinite(p.Y) {
				continue
			}
			sl.minY = math.Min(sl.minY, p.X)
			sl.maxY = math.Max(sl.maxY, p.X)
			sl.minZ = math.Min(sl.minZ, p.Y)
			sl.maxZ = math.Max(sl.maxZ, p.Y)
			sl.hasBody = true
		}
	}

	// 1. Every FuselageSpec (main body, canopy dome, side nacelle fuselages, etc.).
	for fi, f := range m.Geometry.Fuselages {
		if fi >= len(fusSamples) {
			continue
		}
		pts, closed, ok := interpGAFuselageContourAtX(f, fusSamples[fi], xM)
		if !ok || len(pts) < 3 {
			continue
		}
		expandBody(pts)
		var inner []math3d.Vec2
		if closed && !f.IsCanopy() {
			inner = offsetContourInward(pts, 0.88)
		}
		sl.contours = append(sl.contours, gaSectionContour{
			ptsM:      pts,
			innerPtsM: inner,
			closed:    closed,
		})
	}

	// 2. Every NacelleSpec whose axial span intersects xM.
	for _, nac := range m.Geometry.Nacelles {
		x0 := finiteOr(nac.OriginCAD.X, 0)
		l := math.Max(0.2, finiteOr(nac.Length, 1.0))
		if xM < x0-1e-4 || xM > x0+l+1e-4 {
			continue
		}
		u := clampFloat((xM-x0)/l, 0, 1)
		ri := 0.5 * math.Max(0.1, finiteOr(nac.InletDia, 0.5))
		rm := 0.5 * math.Max(finiteOr(nac.MaxDia, 0.5), math.Max(finiteOr(nac.InletDia, 0.4), finiteOr(nac.ExitDia, 0.4)))
		re := 0.5 * math.Max(0.1, finiteOr(nac.ExitDia, 0.45))
		var rOuter float64
		if u <= 0.4 {
			rOuter = lerp(ri, rm, u/0.4)
		} else {
			rOuter = lerp(rm, re, (u-0.4)/0.6)
		}
		rInner := rOuter * 0.82
		zc := finiteOr(nac.OriginCAD.Z, 0)
		ys := []float64{finiteOr(nac.OriginCAD.Y, 0)}
		if nac.Symmetric && math.Abs(ys[0]) > 1e-4 {
			ys = append(ys, -ys[0])
		}
		for _, yc := range ys {
			outer := sampleCircleYZ(yc, zc, rOuter, 36)
			inner := sampleCircleYZ(yc, zc, rInner, 36)
			expandBody(outer)
			sl.contours = append(sl.contours, gaSectionContour{
				ptsM:      outer,
				innerPtsM: inner,
				closed:    true,
			})
		}
	}

	// 3. Intersecting wing / canard / V-tail root stubs clipped cleanly near the body envelope.
	yStubLimit := 1.4
	if sl.hasBody {
		yStubLimit = math.Max(1.0, math.Max(math.Abs(sl.minY), math.Abs(sl.maxY))+0.55)
	}
	for wi := range m.Geometry.Wings {
		if wi >= len(wingSides) {
			continue
		}
		for _, sd := range wingSides[wi] {
			for j := 1; j < len(sd.stations); j++ {
				st0, st1 := sd.stations[j-1], sd.stations[j]
				var upper, lower []math3d.Vec2
				const nSub = 24
				for k := 0; k <= nSub; k++ {
					s := float64(k) / float64(nSub)
					le := st0.le.Lerp(st1.le, s)
					te := st0.te.Lerp(st1.te, s)
					dx := te.X - le.X
					if math.Abs(dx) < 1e-5 {
						continue
					}
					xc := (xM - le.X) / dx
					if xc < 0.0 || xc > 1.0 {
						continue
					}
					pt := le.Lerp(te, xc)
					if math.Abs(pt.Y) > yStubLimit {
						continue
					}
					chord := lerp(st0.chord, st1.chord, s)
					tc := lerp(st0.thickRatio, st1.thickRatio, s)
					dih := lerp(st0.dihedral, st1.dihedral, s)
					// NACA 4-digit half-thickness distribution normalized to max 0.5 * tc * chord.
					yt := 5.0 * tc * chord * (0.2969*math.Sqrt(xc) - 0.1260*xc - 0.3516*xc*xc + 0.2843*xc*xc*xc - 0.1015*xc*xc*xc*xc)
					if yt < 0.004 {
						yt = 0.004
					}
					ny := -sd.sign * math.Sin(dih)
					nz := math.Cos(dih)
					upper = append(upper, math3d.Vec2{X: pt.Y + ny*yt, Y: pt.Z + nz*yt})
					lower = append(lower, math3d.Vec2{X: pt.Y - ny*yt, Y: pt.Z - nz*yt})
				}
				if len(upper) >= 2 {
					poly := make([]math3d.Vec2, 0, len(upper)+len(lower))
					poly = append(poly, upper...)
					for k := len(lower) - 1; k >= 0; k-- {
						poly = append(poly, lower[k])
					}
					sl.contours = append(sl.contours, gaSectionContour{
						ptsM:   poly,
						closed: true,
						isWing: true,
					})
				}
			}
		}
	}

	if !sl.hasBody {
		sl.minY, sl.maxY, sl.minZ, sl.maxZ = -0.5, 0.5, -0.5, 0.5
	}
	return sl
}

func interpGAFuselageContourAtX(f model.FuselageSpec, samps []gaFusSample, xM float64) ([]math3d.Vec2, bool, bool) {
	if len(samps) < 2 {
		return nil, false, false
	}
	if xM < samps[0].x-1e-4 || xM > samps[len(samps)-1].x+1e-4 {
		return nil, false, false
	}
	oy := finiteOr(f.OriginCAD.Y, 0)
	for i := 0; i < len(samps)-1; i++ {
		a, b := samps[i], samps[i+1]
		if xM < a.x-1e-5 || xM > b.x+1e-5 {
			continue
		}
		dx := b.x - a.x
		t := 0.0
		if math.Abs(dx) > 1e-6 {
			t = clampFloat((xM-a.x)/dx, 0, 1)
		}
		closed := !(a.open || b.open)
		// Handle degenerate point station at nose or tail tip.
		if len(a.pts) < 3 && len(b.pts) >= 3 {
			if t < 1e-3 {
				return nil, false, false
			}
			out := make([]math3d.Vec2, len(b.pts))
			for k, pb := range b.pts {
				out[k] = math3d.Vec2{X: oy + t*pb.X, Y: lerp(a.zc, b.zc+pb.Y, t)}
			}
			return out, !b.open, true
		}
		if len(b.pts) < 3 && len(a.pts) >= 3 {
			if t > 1.0-1e-3 {
				return nil, false, false
			}
			out := make([]math3d.Vec2, len(a.pts))
			for k, pa := range a.pts {
				out[k] = math3d.Vec2{X: oy + (1.0-t)*pa.X, Y: lerp(a.zc+pa.Y, b.zc, t)}
			}
			return out, !a.open, true
		}
		if len(a.pts) < 3 || len(b.pts) < 3 {
			return nil, false, false
		}
		pa, pb := a.pts, b.pts
		if len(pa) != len(pb) {
			pa = resamplePolyline2D(pa, 48, !a.open)
			pb = resamplePolyline2D(pb, 48, !b.open)
		}
		out := make([]math3d.Vec2, len(pa))
		for k := range pa {
			out[k] = math3d.Vec2{
				X: oy + lerp(pa[k].X, pb[k].X, t),
				Y: lerp(a.zc+pa[k].Y, b.zc+pb[k].Y, t),
			}
		}
		return out, closed, true
	}
	return nil, false, false
}

func resamplePolyline2D(pts []math3d.Vec2, n int, closed bool) []math3d.Vec2 {
	if len(pts) < 2 || n < 3 {
		return pts
	}
	segs := len(pts) - 1
	if closed {
		segs = len(pts)
	}
	cum := make([]float64, segs+1)
	for i := 0; i < segs; i++ {
		a := pts[i]
		b := pts[(i+1)%len(pts)]
		cum[i+1] = cum[i] + math.Hypot(b.X-a.X, b.Y-a.Y)
	}
	total := cum[segs]
	if total < 1e-9 {
		return pts
	}
	out := make([]math3d.Vec2, n)
	denom := float64(n - 1)
	if closed {
		denom = float64(n)
	}
	idx := 0
	for k := 0; k < n; k++ {
		target := total * float64(k) / denom
		for idx < segs-1 && cum[idx+1] < target {
			idx++
		}
		segLen := cum[idx+1] - cum[idx]
		u := 0.0
		if segLen > 1e-9 {
			u = clampFloat((target-cum[idx])/segLen, 0, 1)
		}
		a := pts[idx]
		b := pts[(idx+1)%len(pts)]
		out[k] = math3d.Vec2{X: lerp(a.X, b.X, u), Y: lerp(a.Y, b.Y, u)}
	}
	return out
}

func offsetContourInward(pts []math3d.Vec2, scale float64) []math3d.Vec2 {
	if len(pts) < 3 {
		return nil
	}
	var cx, cy float64
	for _, p := range pts {
		cx += p.X
		cy += p.Y
	}
	cx /= float64(len(pts))
	cy /= float64(len(pts))
	out := make([]math3d.Vec2, len(pts))
	for i, p := range pts {
		out[i] = math3d.Vec2{
			X: cx + (p.X-cx)*scale,
			Y: cy + (p.Y-cy)*scale,
		}
	}
	return out
}

func sampleCircleYZ(cy, cz, r float64, n int) []math3d.Vec2 {
	pts := make([]math3d.Vec2, n)
	for i := 0; i < n; i++ {
		ang := float64(i) * 2.0 * math.Pi / float64(n)
		pts[i] = math3d.Vec2{X: cy + r*math.Cos(ang), Y: cz + r*math.Sin(ang)}
	}
	return pts
}

func buildSet2LoftOML(m *model.AircraftModel, cfg Config, tb standards.TitleBlockData) *vector.SheetDocument {
	tb.ScaleLabel = "1:5"
	doc := vector.NewSheetDocument("SET02-LOFT-001", 2, cfg.Format, tb)
	spec := doc.Spec
	x0, _, _, y1 := spec.PrintableRect()
	occ := &layout.OccupancyIndex{}

	occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT, math3d.Vec2{X: x0 + 10, Y: y1 - 12}, 3.5, vector.AlignLeft, "MASTER LOFTING - OML AIRFOIL ORDINATES & FUSELAGE STATIONS")
	doc.AddGDTFrame(x0+10, y1-24, standards.FeatureControlFrame{
		Symbol:      standards.GDTProfileSurface,
		ToleranceMM: 0.25,
		Datums:      []standards.DatumRef{{Label: "A"}, {Label: "B"}, {Label: "C"}},
	})

	// Draw representative NACA 4-digit cross-section + ordinate table.
	var ptsU, ptsL []math3d.Vec2
	ox, oy, chordMM := x0+30, y1-110, 260.0
	for i := 0; i <= 20; i++ {
		xc := 0.5 * (1.0 - math.Cos(math.Pi*float64(i)/20.0))
		yt := 0.6 * (0.2969*math.Sqrt(xc) - 0.1260*xc - 0.3516*xc*xc + 0.2843*xc*xc*xc - 0.1015*xc*xc*xc*xc)
		ptsU = append(ptsU, math3d.Vec2{X: ox + xc*chordMM, Y: oy + yt*chordMM})
		ptsL = append(ptsL, math3d.Vec2{X: ox + xc*chordMM, Y: oy - yt*chordMM})
	}
	doc.AddPolyline(standards.LayerOMLVisible, ptsU, false)
	doc.AddPolyline(standards.LayerOMLVisible, ptsL, false)
	doc.AddLine(standards.LayerCenterline, ox-10, oy, ox+chordMM+10, oy)

	// Ordinate table (normalized & dimensional).
	rowY := y1 - 165
	occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT, math3d.Vec2{X: x0 + 15, Y: rowY}, 2.4, vector.AlignLeft, "STATION  X/C      Z_UPPER/C   Z_LOWER/C   MAX_CURVE_FIT_TOL <= 0.05 MM")
	for i := 0; i <= 10; i++ {
		xc := float64(i) * 0.1
		yt := 0.6 * (0.2969*math.Sqrt(xc) - 0.1260*xc - 0.3516*xc*xc + 0.2843*xc*xc*xc - 0.1015*xc*xc*xc*xc)
		rowY -= 6.0
		line := fmt.Sprintf("PT-%02d    %.4f   +%.5f    -%.5f", i, xc, yt, yt)
		occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT, math3d.Vec2{X: x0 + 15, Y: rowY}, 2.2, vector.AlignLeft, line)
	}
	return doc
}

func buildSet3PrimaryStructure(m *model.AircraftModel, scene hlr.Scene3D, cfg Config, tb standards.TitleBlockData) *vector.SheetDocument {
	tb.ScaleLabel = "1:15"
	doc := vector.NewSheetDocument("SET03-STRUCT-001", 3, cfg.Format, tb)
	spec := doc.Spec
	x0, y0, x1, y1 := spec.PrintableRect()
	occ := &layout.OccupancyIndex{}

	topSegs := hlr.ProjectWithHLR(scene, hlr.StandardCamera(hlr.ViewTop), 4)
	bb := hlr.BBoxOfSegments(topSegs)
	scale := layout.SelectPreferredScale(math.Max(1, bb.MaxX-bb.MinX), math.Max(1, bb.MaxY-bb.MinY), (x1-x0)*0.65, (y1-y0)*0.55)
	hlr.RenderSegmentsToSheet(doc, topSegs, math3d.Vec2{X: x0 + 50 - bb.MinX*1000*scale, Y: y0 + (y1-y0)*0.55}, scale)

	occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT, math3d.Vec2{X: x0 + 15, Y: y1 - 14}, 3.2, vector.AlignLeft, "PRIMARY WINGBOX & FUSELAGE STRUCTURAL ARRANGEMENT")
	occ.PlaceTextCollisionFree(doc, standards.LayerFastenerCallout, math3d.Vec2{X: x0 + 15, Y: y0 + 100}, 2.5, vector.AlignLeft, "FASTENER RULE: HI-LOK HL18PB-6 / MS20470AD4 | EDGE DIST >= 2.0D | PITCH 4.0D-6.0D | MOS >= 0.00")
	doc.AddGDTFrame(x0+15, y0+112, standards.FeatureControlFrame{
		Symbol:       standards.GDTPosition,
		DiameterZone: true,
		ToleranceMM:  0.08,
		Modifier:     standards.ModMMC,
		Datums:       []standards.DatumRef{{Label: "A"}, {Label: "B", Modifier: standards.ModMMC}, {Label: "C"}},
	})
	return doc
}

func buildSet4FlatPatterns(m *model.AircraftModel, cfg Config, tb standards.TitleBlockData, parts []flatpattern.FlatPattern) *vector.SheetDocument {
	tb.ScaleLabel = "1:2"
	doc := vector.NewSheetDocument("SET04-FAB-001", 4, cfg.Format, tb)
	x0, y0, x1, y1 := doc.Spec.PrintableRect()
	occ := &layout.OccupancyIndex{}

	occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT, math3d.Vec2{X: x0 + 15, Y: y1 - 14}, 3.2, vector.AlignLeft, "SHOP-FLOOR CNC FLAT PATTERNS (K-FACTOR UNFOLDED + 3-2-1 TOOLING HOLES)")
	curX, curY := x0+20, y1-140
	for i, fp := range parts {
		if i >= 6 {
			break
		}
		flatpattern.RenderToSheet(doc, fp, math3d.Vec2{X: curX, Y: curY}, 0.25)
		occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT, math3d.Vec2{X: curX, Y: curY - 8}, 2.4, vector.AlignLeft, fmt.Sprintf("%s (%.0fX%.0f MM)", fp.PartNumber, fp.FlatWidthM*1000, fp.FlatHeightM*1000))
		curX += fp.FlatWidthM*250 + 35
		if curX > x1-160 {
			curX = x0 + 20
			curY -= 110
		}
	}
	_ = y0
	return doc
}

func buildSet5CompositePlyBook(m *model.AircraftModel, cfg Config, tb standards.TitleBlockData, pb composite.PlyBook) *vector.SheetDocument {
	tb.ScaleLabel = "1:10"
	tb.MaterialSpec = "IM7/8552-1 CFRP PREPREG (BMS 8-276)"
	doc := vector.NewSheetDocument("SET05-COMP-001", 5, cfg.Format, tb)
	x0, _, _, y1 := doc.Spec.PrintableRect()
	occ := &layout.OccupancyIndex{}

	occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT, math3d.Vec2{X: x0 + 15, Y: y1 - 14}, 3.2, vector.AlignLeft, "COMPOSITE PLY-BOOK, ROSETTE DATUM & AUTOCLAVE CURE SPECIFICATION")
	occ.PlaceTextCollisionFree(doc, standards.LayerPlyBoundary, math3d.Vec2{X: x0 + 15, Y: y1 - 24}, 2.6, vector.AlignLeft, pb.SummaryString())

	// Draw rosette datum symbol.
	rx, ry := x0+55, y1-65
	doc.AddCircle(standards.LayerPlyBoundary, rx, ry, 18)
	doc.AddLine(standards.LayerPlyBoundary, rx, ry, rx+22, ry)
	doc.AddLine(standards.LayerPlyBoundary, rx, ry, rx, ry+22)
	doc.AddLine(standards.LayerPlyBoundary, rx, ry, rx+15, ry+15)
	occ.PlaceTextCollisionFree(doc, standards.LayerPlyBoundary, math3d.Vec2{X: rx + 24, Y: ry - 1}, 2.2, vector.AlignLeft, "0 DEG ROSETTE")

	// Ply schedule & cure table.
	rowY := y1 - 115
	for i, p := range pb.Plies {
		if i >= 10 {
			break
		}
		occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT, math3d.Vec2{X: x0 + 15, Y: rowY}, 2.2, vector.AlignLeft,
			fmt.Sprintf("PLY %02d | %+5.0f DEG | t=%.3f MM | STA 0.000-%.3f M | AREA %.3f M2", p.PlyNumber, p.AngleDeg, p.CuredThickMM, p.EndStationM, p.AreaM2))
		rowY -= 6.5
	}
	rowY -= 8.0
	for _, st := range pb.CureCycle {
		occ.PlaceTextCollisionFree(doc, standards.LayerCoreChamfer, math3d.Vec2{X: x0 + 15, Y: rowY}, 2.2, vector.AlignLeft,
			fmt.Sprintf("CURE %-15s | T=%.0f C | RAMP=%.1f C/MIN | DWELL=%.0f MIN | P=%.0f KPA", st.StepName, st.TargetTempC, st.RampRateCMin, st.DwellMin, st.AutoclaveKPa))
		rowY -= 6.5
	}
	if isMilitaryFighterModel(m) {
		rowY -= 8.0
		occ.PlaceTextCollisionFree(doc, standards.LayerPlyBoundary, math3d.Vec2{X: x0 + 15, Y: rowY}, 2.3, vector.AlignLeft,
			"RADOME EM TRANSPARENCY: QUARTZ-CYANATE ESTER A-SANDWICH (EPS_R=3.8, TAN_D=0.004) >= 92% X-BAND ONE-WAY")
		rowY -= 6.5
		occ.PlaceTextCollisionFree(doc, standards.LayerPlyBoundary, math3d.Vec2{X: x0 + 15, Y: rowY}, 2.3, vector.AlignLeft,
			"RAM COATING ZONES: LE/CHINE/INLET 1.8MM MAGNETIC FERRITE RAM (3.6 KG/M2); SAWTOOTH SEAM GAP <= 0.15MM")
	}
	return doc
}

func buildSet6KinematicsICD(m *model.AircraftModel, cfg Config, tb standards.TitleBlockData) *vector.SheetDocument {
	tb.ScaleLabel = "1:5"
	doc := vector.NewSheetDocument("SET06-KIN-001", 6, cfg.Format, tb)
	x0, _, _, y1 := doc.Spec.PrintableRect()
	occ := &layout.OccupancyIndex{}

	occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT, math3d.Vec2{X: x0 + 15, Y: y1 - 14}, 3.2, vector.AlignLeft, "MECHANICAL KINEMATICS, HINGE LINES & INTERFACE CONTROL DRAWINGS")
	doc.AddGDTFrame(x0+15, y1-26, standards.FeatureControlFrame{
		Symbol:       standards.GDTConcentricity,
		DiameterZone: true,
		ToleranceMM:  0.08,
		Datums:       []standards.DatumRef{{Label: "D"}},
	})
	rowY := y1 - 45
	for _, cs := range m.Geometry.Controls {
		occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT, math3d.Vec2{X: x0 + 15, Y: rowY}, 2.4, vector.AlignLeft,
			fmt.Sprintf("CTRL %-12s | TYPE %-10s | ETA [%.2f..%.2f] | DEFL [%+.1f..%+.1f] DEG | HARD STOP +1.5 DEG",
				cs.ID, cs.Type, cs.EtaIn, cs.EtaOut, cs.MinDeflRad*180/math.Pi, cs.MaxDeflRad*180/math.Pi))
		rowY -= 7.0
	}
	if len(m.Geometry.Stores) > 0 {
		occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT, math3d.Vec2{X: x0 + 15, Y: rowY - 6}, 2.4, vector.AlignLeft, "HARDPOINT LUG ICD: MIL-STD-8591 14-INCH / 30-INCH SUSPENSION LUGS & SWAYBRACE PADS")
		rowY -= 12
	}
	if isMilitaryFighterModel(m) {
		occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT, math3d.Vec2{X: x0 + 15, Y: rowY - 6}, 2.4, vector.AlignLeft,
			"AESA RADAR BULKHEAD ICD: 18 DEG LO CANT, FLATNESS 0.10MM, EMI GASKET MIL-DTL-83528, PAO COOLING 12 KW")
	}
	return doc
}

func buildSet7SystemsRouting(m *model.AircraftModel, cfg Config, tb standards.TitleBlockData) *vector.SheetDocument {
	tb.ScaleLabel = "1:10"
	doc := vector.NewSheetDocument("SET07-SYS-001", 7, cfg.Format, tb)
	x0, _, _, y1 := doc.Spec.PrintableRect()
	occ := &layout.OccupancyIndex{}

	occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT, math3d.Vec2{X: x0 + 15, Y: y1 - 14}, 3.2, vector.AlignLeft, "SYSTEMS INSTALLATION, WET-WING FUEL SEALING & HARNESS/PLUMBING ROUTING")
	notes := []string{
		"1. WET-WING INTEGRAL FUEL BAYS: FAY-SURFACE & FILLET SEAL PER AMS-S-8802 CLASS B-2.",
		"2. RIGID HYDRAULIC/FUEL TUBING MIN BEND RADIUS >= 3.0D; CLAMP SPACING <= 300 MM.",
		"3. SHIELDED ELECTRICAL HARNESS MIN BEND RADIUS >= 6.0D; SEPARATION FROM FUEL >= 50 MM.",
		"4. PITOT-STATIC & AOA PROBES: SKIN FLUSHNESS +/-0.10 MM; NO FASTENERS WITHIN 150 MM RADIUS.",
		"5. AVIONICS RACK: ARINC 404A/600 ATR TRAY ENVELOPE; ELECTRICAL BONDING <= 2.5 MILLIOHM.",
	}
	for i, n := range notes {
		occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT, math3d.Vec2{X: x0 + 15, Y: y1 - 36 - float64(i)*9.0}, 2.5, vector.AlignLeft, n)
	}
	return doc
}

func buildSet8ExteriorLivery(m *model.AircraftModel, scene hlr.Scene3D, cfg Config, tb standards.TitleBlockData) *vector.SheetDocument {
	liv := livery.DefaultForAircraft(m)
	if cfg.Livery != nil {
		liv = cfg.Livery.Clone()
	}

	topSegs := hlr.ProjectWithHLR(scene, hlr.StandardCamera(hlr.ViewTop), 4)
	sideSegs := hlr.ProjectWithHLR(scene, hlr.StandardCamera(hlr.ViewSide), 4)
	frontSegs := hlr.ProjectWithHLR(scene, hlr.StandardCamera(hlr.ViewFront), 4)

	bbTop := hlr.BBoxOfSegments(topSegs)
	spec := standards.GetSheetSpec(cfg.Format)
	x0, y0, x1, y1 := spec.PrintableRect()
	modelW := math.Max(1.0, bbTop.MaxX-bbTop.MinX)
	modelH := math.Max(1.0, bbTop.MaxY-bbTop.MinY)
	scale := layout.SelectPreferredScale(modelW, modelH, (x1-x0)*0.40, (y1-y0)*0.36)
	tb.ScaleLabel = standards.FormatScale(scale)
	tb.FinishSpec = "MIL-PRF-85285 / AMS-STD-595 / LO RAM SPEC"

	doc := vector.NewSheetDocument("SET08-LIV-001", 8, cfg.Format, tb)
	occ := &layout.OccupancyIndex{}

	// 3-view exterior marking & paint callout layout.
	topOrg := math3d.Vec2{X: x0 + 55 - bbTop.MinX*1000*scale, Y: y0 + (y1-y0)*0.72}
	sideOrg := math3d.Vec2{X: topOrg.X, Y: y0 + (y1-y0)*0.34}
	frontOrg := math3d.Vec2{X: x0 + (x1-x0)*0.56, Y: sideOrg.Y}

	hlr.RenderSegmentsToSheet(doc, topSegs, topOrg, scale)
	hlr.RenderSegmentsToSheet(doc, sideSegs, sideOrg, scale)
	hlr.RenderSegmentsToSheet(doc, frontSegs, frontOrg, scale)

	occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT, math3d.Vec2{X: x0 + 15, Y: y1 - 12}, 3.2, vector.AlignLeft,
		fmt.Sprintf("EXTERIOR FINISH, PAINT, RAM & LIVERY SPEC: %s", strings.ToUpper(liv.Name)))
	occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT, math3d.Vec2{X: x0 + 55, Y: y0 + (y1-y0)*0.90}, 2.8, vector.AlignLeft, "TOP PLANFORM MARKING & RAM ZONES (FS/BL)")
	occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT, math3d.Vec2{X: x0 + 55, Y: y0 + (y1-y0)*0.49}, 2.8, vector.AlignLeft, "PORT ELEVATION LIVERY & TAIL SERIAL (FS/WL)")
	occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT, math3d.Vec2{X: x0 + (x1-x0)*0.50, Y: y0 + (y1-y0)*0.49}, 2.8, vector.AlignLeft, "FRONT VIEW RAM/RADOME ZONES (BL/WL)")

	// Right-side column: Exterior Finish Notes, RAM Zone Boundaries & Material Schedule.
	colX := x0 + (x1-x0)*0.56
	curY := y1 - 28.0
	headerLines := []string{
		fmt.Sprintf("LIVERY SCHEME: %s (%s)", strings.ToUpper(liv.Name), strings.ToUpper(liv.BaseScheme)),
		fmt.Sprintf("TAIL NUMBER: %s   UNIT/OPERATOR: %s", nonEmpty(liv.TailNumber, "TBD"), nonEmpty(liv.AirlineOrSquadron, "APERTURE")),
		"FINISH STD: MIL-PRF-85285 TOPCOAT OVER MIL-PRF-23377 PRIMER; COLOR PER AMS-STD-595.",
		"RAM ZONES: NOSE RADOME FS 0-13% QUARTZ DIELECTRIC | CANOPY FS 18-36% ITO GOLD | AFT DECK FS 88-100% TI-6AL-4V.",
	}
	for _, line := range headerLines {
		occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT, math3d.Vec2{X: colX, Y: curY}, 2.2, vector.AlignLeft, line)
		curY -= 6.5
	}

	curY -= 4.0
	occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT, math3d.Vec2{X: colX, Y: curY}, 2.3, vector.AlignLeft, "COMPONENT COATING & MATERIAL SCHEDULE:")
	curY -= 6.0
	compOrder := []string{"fuselage", "main_wing", "hstab", "vstab", "canopy", "radome", "aft_deck"}
	for _, role := range compOrder {
		matID := liv.ComponentMaterials[role]
		mat, ok := materials.Lookup(matID)
		if !ok {
			mat = materials.DefaultForComponent(role, m.Meta.Classification)
		}
		line := fmt.Sprintf("%-10s | %-10s | %-26s | RAM=%s",
			strings.ToUpper(role), mat.AMS595ColorCode, strings.ToUpper(mat.AMSSpec), mat.RAMClass)
		occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT, math3d.Vec2{X: colX, Y: curY}, 2.0, vector.AlignLeft, line)
		curY -= 5.8
	}

	// Bottom-left Decal & Marking Placement Coordinate Schedule (FS/BL/WL).
	decX := x0 + 15.0
	decY := y0 + 108.0
	occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT, math3d.Vec2{X: decX, Y: decY}, 2.4, vector.AlignLeft,
		"DECAL & MARKING PLACEMENT SCHEDULE (CAD DATUM FS / BL / WL METERS):")
	decY -= 6.2
	for i, d := range liv.Decals {
		if i >= 8 {
			break
		}
		mirrorStr := "SINGLE"
		if d.MirrorLR {
			mirrorStr = "MIRROR L/R"
		}
		extra := ""
		if d.Text != "" {
			extra = fmt.Sprintf(" TEXT=%q", d.Text)
		} else if len(d.CustomPNG) > 0 {
			extra = fmt.Sprintf(" LOGO_PNG=%dB", len(d.CustomPNG))
		}
		line := fmt.Sprintf("%-18s | %-20s | %-13s | FS %.2f BL %.2f WL %.2f | %.2fX%.2fM | %s%s",
			strings.ToUpper(d.ID), strings.ToUpper(d.Kind), strings.ToUpper(d.Surface),
			d.AnchorCAD.X, d.AnchorCAD.Y, d.AnchorCAD.Z,
			d.SizeM[0], d.SizeM[1], mirrorStr, extra)
		occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT, math3d.Vec2{X: decX, Y: decY}, 2.0, vector.AlignLeft, line)
		decY -= 5.8
	}
	return doc
}

func sanitizePrefix(id string) string {
	if id == "" {
		return "AC01"
	}
	out := make([]byte, 0, len(id))
	for i := 0; i < len(id) && len(out) < 8; i++ {
		c := id[i]
		if (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') {
			out = append(out, c)
		} else if c >= 'a' && c <= 'z' {
			out = append(out, c-32)
		}
	}
	if len(out) == 0 {
		return "AC01"
	}
	return string(out)
}

func nonEmpty(s, fallback string) string {
	if s != "" {
		return s
	}
	return fallback
}

func isMilitaryFighterModel(m *model.AircraftModel) bool {
	if m == nil {
		return false
	}
	if m.Meta.Classification == "fighter" || m.Meta.Classification == "FIGHTER" {
		return true
	}
	for _, tag := range m.Meta.Tags {
		if tag == "stealth" || tag == "fighter" || tag == "military" {
			return true
		}
	}
	return false
}
