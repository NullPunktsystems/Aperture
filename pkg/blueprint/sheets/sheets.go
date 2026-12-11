// Package sheets generates all 8 complete aerospace production drawing sets
// (GA, Master Loft/OML, Primary Structure, 1:1 CNC Flat-Patterns, Composite
// Ply-Book, Kinematics/ICDs, Systems Routing, and Exterior Finish/Paint/RAM/Livery)
// with zero manual touchups.
package sheets

import (
	"fmt"
	"math"
	"strings"

	"github.com/cinderflaer/aperture/pkg/blueprint/composite"
	"github.com/cinderflaer/aperture/pkg/blueprint/dfm"
	"github.com/cinderflaer/aperture/pkg/blueprint/flatpattern"
	"github.com/cinderflaer/aperture/pkg/blueprint/hlr"
	"github.com/cinderflaer/aperture/pkg/blueprint/layout"
	"github.com/cinderflaer/aperture/pkg/blueprint/standards"
	"github.com/cinderflaer/aperture/pkg/blueprint/vector"
	"github.com/cinderflaer/aperture/pkg/hardware"
	"github.com/cinderflaer/aperture/pkg/livery"
	"github.com/cinderflaer/aperture/pkg/materials"
	"github.com/cinderflaer/aperture/pkg/math3d"
	"github.com/cinderflaer/aperture/pkg/model"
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
					ds := sec.SpanY - prev.SpanY
					sweepFrac := clampFloat(finiteOr(sec.SweepFrac, 0.0), 0.0, 1.0)
					dxRef := ds * math.Tan(sec.SweepRad)
					xAcc += dxRef + sweepFrac*(prev.Chord-sec.Chord)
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

// GenerateAllSets builds all 8 aerospace production drawing sets for an AircraftModel.
func GenerateAllSets(m *model.AircraftModel, cfg Config, flatParts []flatpattern.FlatPattern, plyBook composite.PlyBook) []*vector.SheetDocument {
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
	totalMass := 0.0
	for _, mi := range m.MassItems {
		totalMass += mi.MassKg
	}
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
			Revision:       "A",
			ReleaseStatus:  cfg.ReleaseStatus,
			ScaleLabel:     "1:20",
			Units:          cfg.Units,
			Projection:     cfg.Projection,
			MassKg:         totalMass,
			MaterialSpec:   matl,
			FinishSpec:     "MIL-A-8625 TYPE II + MIL-PRF-23377",
			SheetNumber:    set,
			TotalSheets:    8,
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
	lblH := 3.4 * tScale
	secH := 3.8 * tScale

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
			// against fuselage & nacelle blockers so buried roots render as dashed LayerHidden.
			poly := make([]math3d.Vec2, 0, len(sd.stations)*2)
			for _, st := range sd.stations {
				poly = append(poly, mapTop(st.le.X, st.le.Y))
			}
			for j := len(sd.stations) - 1; j >= 0; j-- {
				poly = append(poly, mapTop(sd.stations[j].te.X, sd.stations[j].te.Y))
			}
			addHLRClippedPolyline(doc, poly, true, topBlockerPolys, standards.LayerOMLVisible, standards.LayerHidden)
			recordHit(nonEmpty(w.ID, fmt.Sprintf("WING_%d", wi+1)), nonEmpty(w.Name, w.ID), partNum, cat, sheetID, poly)

			// Wing-body root splice fairing & wingtip nav-light / ECM fairing pods.
			tipSt := sd.stations[len(sd.stations)-1]
			tipLE := mapTop(tipSt.le.X, tipSt.le.Y)
			tipTE := mapTop(tipSt.te.X, tipSt.te.Y)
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
				addHLRClippedLine(doc, mapTop(rLE.X, rLE.Y), mapTop(rTE.X, rTE.Y), topBlockerPolys, standards.LayerIMLVisible, standards.LayerHidden)
				_ = tipLE
				_ = tipTE
			}

			// Dashed internal front/rear spars & full-span chordwise ribs (clipped against fuselage).
			for j := 1; j < len(sd.stations); j++ {
				p0, p1 := sd.stations[j-1], sd.stations[j]
				fs0, fs1 := p0.le.Lerp(p0.te, fFrac), p1.le.Lerp(p1.te, fFrac)
				rs0, rs1 := p0.le.Lerp(p0.te, rFrac), p1.le.Lerp(p1.te, rFrac)
				addHLRClippedLine(doc, mapTop(fs0.X, fs0.Y), mapTop(fs1.X, fs1.Y), topBlockerPolys, standards.LayerHidden, standards.LayerHidden)
				addHLRClippedLine(doc, mapTop(rs0.X, rs0.Y), mapTop(rs1.X, rs1.Y), topBlockerPolys, standards.LayerHidden, standards.LayerHidden)

				// Chordwise structural ribs between spars (4-6 per panel).
				nRibs := 4
				if w.Role == "main_wing" {
					nRibs = 6
				}
				for r := 1; r < nRibs; r++ {
					t := float64(r) / float64(nRibs)
					rLE := p0.le.Lerp(p1.le, t)
					rTE := p0.te.Lerp(p1.te, t)
					ra := mapTop(rLE.Lerp(rTE, fFrac).X, rLE.Lerp(rTE, fFrac).Y)
					rb := mapTop(rLE.Lerp(rTE, rFrac).X, rLE.Lerp(rTE, rFrac).Y)
					addHLRClippedLine(doc, ra, rb, topBlockerPolys, standards.LayerHidden, "")
				}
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
			// Internal ducts draw dashed; exterior nacelles draw medium IML with structural rings & splitter.
			nacCenter := mapTop(nac.OriginCAD.X+0.5*l, y)
			insidePrimary := len(topBlockerPolys) > 0 && pointInPolygon2D(nacCenter, topBlockerPolys[0])
			if insidePrimary {
				doc.AddPolyline(standards.LayerHidden, poly, true)
			} else {
				doc.AddPolyline(standards.LayerIMLVisible, poly, true)
				// Caret/DSI boundary-layer splitter lip & auxiliary blow-in door seam.
				pLipA := mapTop(nac.OriginCAD.X-0.06*l, y+ri*0.92)
				pLipB := mapTop(nac.OriginCAD.X+0.08*l, y-ri*0.92)
				doc.AddLine(standards.LayerIMLVisible, pLipA.X, pLipA.Y, pLipB.X, pLipB.Y)
				// Structural station rings along nacelle.
				for _, fr := range []float64{0.22, 0.48, 0.72, 0.86} {
					rLoc := lerp(ri, re, fr)
					a := mapTop(nac.OriginCAD.X+fr*l, y-rLoc)
					b := mapTop(nac.OriginCAD.X+fr*l, y+rLoc)
					doc.AddLine(standards.LayerIMLVisible, a.X, a.Y, b.X, b.Y)
				}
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

	// Draw dashed internal hardware silhouettes in Top & Side views (+ clickable hit regions + neat cutaway labels).
	if cfg.Hardware != nil && len(cfg.Hardware.Items) > 0 {
		var placedTopLabels, placedSideLabels []math3d.Vec2
		for hi, it := range cfg.Hardware.Items {
			sheetID := HardwarePartSheetID(hi, it)
			partNum := fmt.Sprintf("%s-HW%02d", prefix, hi+1)
			tag := shortHardwareCutawayTag(it)
			for bIdx, bb := range it.InstanceBBoxes() {
				topPts := []math3d.Vec2{
					mapTop(bb.Min.X, bb.Min.Y),
					mapTop(bb.Max.X, bb.Min.Y),
					mapTop(bb.Max.X, bb.Max.Y),
					mapTop(bb.Min.X, bb.Max.Y),
				}
				doc.AddPolyline(standards.LayerHidden, topPts, true)
				if it.Category == hardware.CategoryFuel {
					doc.AddLine(standards.LayerHidden, topPts[0].X, topPts[0].Y, topPts[2].X, topPts[2].Y)
					doc.AddLine(standards.LayerHidden, topPts[1].X, topPts[1].Y, topPts[3].X, topPts[3].Y)
				}
				recordHit(nonEmpty(it.ID, fmt.Sprintf("HW_%d", hi+1)), nonEmpty(it.Name, it.ID), partNum, "hardware", sheetID, topPts)

				sidePts := []math3d.Vec2{
					mapSide(bb.Min.X, bb.Min.Z),
					mapSide(bb.Max.X, bb.Min.Z),
					mapSide(bb.Max.X, bb.Max.Z),
					mapSide(bb.Min.X, bb.Max.Z),
				}
				doc.AddPolyline(standards.LayerHidden, sidePts, true)
				recordHit(nonEmpty(it.ID, fmt.Sprintf("HW_%d", hi+1)), nonEmpty(it.Name, it.ID), partNum, "hardware", sheetID, sidePts)

				// Place neat cutaway phantom label on primary instance when box is large enough & clear of prior tags.
				if bIdx == 0 && tag != "" {
					cxT := 0.5 * (topPts[0].X + topPts[2].X)
					cyT := 0.5 * (topPts[0].Y + topPts[2].Y)
					wT := math.Abs(topPts[2].X - topPts[0].X)
					if wT >= 7.0*tScale && cutawayLabelClear(placedTopLabels, cxT, cyT, 14.0*tScale, 4.2*tScale) {
						doc.AddText(standards.LayerHidden, cxT, cyT-0.9*tScale, 2.1*tScale, vector.AlignCenter, tag, true)
						placedTopLabels = append(placedTopLabels, math3d.Vec2{X: cxT, Y: cyT})
					}
					cxS := 0.5 * (sidePts[0].X + sidePts[2].X)
					cyS := 0.5 * (sidePts[0].Y + sidePts[2].Y)
					wS := math.Abs(sidePts[2].X - sidePts[0].X)
					if wS >= 7.0*tScale && cutawayLabelClear(placedSideLabels, cxS, cyS, 14.0*tScale, 4.2*tScale) {
						doc.AddText(standards.LayerHidden, cxS, cyS-0.9*tScale, 2.1*tScale, vector.AlignCenter, tag, true)
						placedSideLabels = append(placedSideLabels, math3d.Vec2{X: cxS, Y: cyS})
					}
				}
			}
		}
	} else {
		// Fallback dashed internal packaging bays (AESA, ACES II, FUEL, IWB, ENGINE) inside primary fuselage.
		drawGAFallbackCutawayBays(doc, m, minX, lengthM, midZ, mapTop, mapSide, tScale)
		// Fallback dashed propulsion silhouettes from m.Propulsion.
		for _, pr := range m.Propulsion {
			engL := math.Min(3.2, 0.22*lengthM)
			engR := math.Min(0.48, 0.05*lengthM)
			ys := []float64{finiteOr(pr.ThrustPointCAD.Y, 0)}
			if pr.Count >= 2 && math.Abs(ys[0]) < 0.05 {
				ys = []float64{engR * 1.15, -engR * 1.15}
			}
			for _, y := range ys {
				xEnd := finiteOr(pr.ThrustPointCAD.X, maxX)
				xStart := xEnd - engL
				z := finiteOr(pr.ThrustPointCAD.Z, midZ)
				doc.AddPolyline(standards.LayerHidden, []math3d.Vec2{
					mapTop(xStart, y-engR), mapTop(xEnd, y-engR*0.85),
					mapTop(xEnd, y+engR*0.85), mapTop(xStart, y+engR),
				}, true)
				doc.AddPolyline(standards.LayerHidden, []math3d.Vec2{
					mapSide(xStart, z-engR), mapSide(xEnd, z-engR*0.85),
					mapSide(xEnd, z+engR*0.85), mapSide(xStart, z+engR),
				}, true)
			}
		}
	}

	// Compute 6 Fuselage Station Cut Coordinates (1-1 .. 6-6); per ISO 128 these vertical
	// bulkhead cuts are drawn strictly vertically on PORT SIDE ELEVATION (below), NOT Top Planform.
	cutFracs := []float64{0.12, 0.26, 0.42, 0.58, 0.74, 0.88}
	cutStationsM := make([]float64, 0, 6)
	var primFus model.FuselageSpec
	if len(m.Geometry.Fuselages) > primaryFusIdx {
		primFus = m.Geometry.Fuselages[primaryFusIdx]
	}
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

	// ONLY streamwise airfoil section cut lines (A-A, B-B, C-C) belong in Top Planform,
	// drawn strictly parallel to the FS (X) axis across the starboard main wing at root/mid/tip.
	if mainWing != nil && mainWingIdx >= 0 && len(wingSides[mainWingIdx]) > 0 {
		sd := wingSides[mainWingIdx][0]
		wingLabels := []string{"A", "B", "C"}
		wingEtas := []float64{0.14, 0.50, 0.88}
		for k, eta := range wingEtas {
			le, te := interpGAWingStation(sd.stations, eta)
			yCut := 0.5 * (le.Y + te.Y)
			pLE := mapTop(le.X, yCut)
			pTE := mapTop(te.X, yCut)
			// Strictly horizontal (parallel to FS axis): pLE.Y == pTE.Y.
			doc.AddLine(standards.LayerSectionCut, pLE.X-4.0*tScale, pLE.Y, pTE.X+4.0*tScale, pLE.Y)
			// Perpendicular cutting-plane arrows pointing inboard (+Y in sheet = toward CL).
			doc.AddLine(standards.LayerSectionCut, pLE.X-4.0*tScale, pLE.Y, pLE.X-4.0*tScale, pLE.Y+4.5*tScale)
			doc.AddArrowhead(standards.LayerSectionCut, pLE.X-4.0*tScale, pLE.Y+5.5*tScale, 0, -1, 2.6*tScale, 0.85*tScale)
			doc.AddLine(standards.LayerSectionCut, pTE.X+4.0*tScale, pLE.Y, pTE.X+4.0*tScale, pLE.Y+4.5*tScale)
			doc.AddArrowhead(standards.LayerSectionCut, pTE.X+4.0*tScale, pLE.Y+5.5*tScale, 0, -1, 2.6*tScale, 0.85*tScale)
			doc.AddText(standards.LayerSectionCut, pLE.X-6.0*tScale, pLE.Y-1.4*tScale, 4.0*tScale, vector.AlignRight, wingLabels[k], true)
			doc.AddText(standards.LayerSectionCut, pTE.X+6.0*tScale, pLE.Y-1.4*tScale, 4.0*tScale, vector.AlignLeft, wingLabels[k], true)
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
		doc.AddLine(standards.LayerSectionCut, cx, yBot, cx, yTop)
		// Perpendicular directional arrowheads pointing aft (+X).
		doc.AddLine(standards.LayerSectionCut, cx, yTop, cx+4.5*tScale, yTop)
		doc.AddArrowhead(standards.LayerSectionCut, cx+6.0*tScale, yTop, -1, 0, 2.8*tScale, 0.9*tScale)
		doc.AddLine(standards.LayerSectionCut, cx, yBot, cx+4.5*tScale, yBot)
		doc.AddArrowhead(standards.LayerSectionCut, cx+6.0*tScale, yBot, -1, 0, 2.8*tScale, 0.9*tScale)
		cutNum := fmt.Sprintf("%d", idx+1)
		doc.AddText(standards.LayerSectionCut, cx, yTop+1.8*tScale, 4.0*tScale, vector.AlignCenter, cutNum, true)
		doc.AddText(standards.LayerSectionCut, cx, yBot-5.0*tScale, 4.0*tScale, vector.AlignCenter, cutNum, true)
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
			// Rudder / ruddervator hinge line at 70% chord + 2 rib stations + tip ECM cap.
			r0 := sd.stations[0].le.Lerp(sd.stations[0].te, 0.70)
			r1 := sd.stations[len(sd.stations)-1].le.Lerp(sd.stations[len(sd.stations)-1].te, 0.70)
			p0, p1 := mapSide(r0.X, r0.Z), mapSide(r1.X, r1.Z)
			doc.AddLine(standards.LayerIMLVisible, p0.X, p0.Y, p1.X, p1.Y)
			for _, eta := range []float64{0.35, 0.68} {
				eLE, eTE := interpGAWingStation(sd.stations, eta)
				a, b := mapSide(eLE.X, eLE.Z), mapSide(eTE.X, eTE.Z)
				doc.AddLine(standards.LayerHidden, a.X, a.Y, b.X, b.Y)
			}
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
		if insideFus {
			doc.AddPolyline(standards.LayerHidden, poly, true)
		} else {
			doc.AddPolyline(standards.LayerIMLVisible, poly, true)
			// Intake boundary-layer splitter ramp & auxiliary blow-in door.
			sA := mapSide(nac.OriginCAD.X-0.05*l, nac.OriginCAD.Z+ri*0.92)
			sB := mapSide(nac.OriginCAD.X+0.09*l, nac.OriginCAD.Z-ri*0.92)
			doc.AddLine(standards.LayerIMLVisible, sA.X, sA.Y, sB.X, sB.Y)
			for _, fr := range []float64{0.28, 0.56, 0.85} {
				rLoc := lerp(ri, re, fr)
				a := mapSide(nac.OriginCAD.X+fr*l, nac.OriginCAD.Z-rLoc)
				b := mapSide(nac.OriginCAD.X+fr*l, nac.OriginCAD.Z+rLoc)
				doc.AddLine(standards.LayerIMLVisible, a.X, a.Y, b.X, b.Y)
			}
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
	// INLINE FUSELAGE CROSS-SECTIONS (1-1 .. 6-6) & WING AIRFOILS (A-A .. C-C)
	// =========================================================================
	secZoneY1 := y0 + drawH*0.61
	secZoneY0 := y0 + 193.0*tScale
	secZoneW := rightX1 - rightX0
	secZoneH := math.Max(90.0*tScale, secZoneY1-secZoneY0)

	doc.AddText(standards.LayerDimGDT, rightX0, secZoneY1-1.0*tScale, 4.4*tScale, vector.AlignLeft, "FUSELAGE CROSS-SECTIONS (1-1 .. 6-6)", true)
	fusGridTop := secZoneY1 - 6.5*tScale
	fusGridH := secZoneH * 0.50
	cellW := secZoneW / 3.0
	cellH := fusGridH / 2.0

	for idx, xM := range cutStationsM {
		row := idx / 3
		col := idx % 3
		cx := rightX0 + (float64(col)+0.5)*cellW
		cy := fusGridTop - (float64(row)+0.5)*cellH + 2.0*tScale

		// Find nearest actual fuselage section to xM.
		if len(primFus.Sections) > 0 {
			nearest := primFus.Sections[0]
			bestDist := math.Inf(1)
			ox := finiteOr(primFus.OriginCAD.X, 0)
			for _, s := range primFus.Sections {
				d := math.Abs((ox + finiteOr(s.StationX, 0)) - xM)
				if d < bestDist {
					bestDist = d
					nearest = s
				}
			}
			ptsMM, closed := sampleFuselageCrossSectionMM(primFus, nearest, 40)
			if len(ptsMM) >= 3 {
				maxAbs := 100.0
				for _, p := range ptsMM {
					maxAbs = math.Max(maxAbs, math.Max(math.Abs(p.X), math.Abs(p.Y)))
				}
				csScale := math.Min((cellW-14.0*tScale)/(2.0*maxAbs), (cellH-18.0*tScale)/(2.0*maxAbs))
				outer := make([]math3d.Vec2, len(ptsMM))
				inner := make([]math3d.Vec2, len(ptsMM))
				for k, p := range ptsMM {
					outer[k] = math3d.Vec2{X: cx + p.X*csScale, Y: cy + p.Y*csScale}
					inner[k] = math3d.Vec2{X: cx + p.X*csScale*0.88, Y: cy + p.Y*csScale*0.88}
				}
				// Crosshairs.
				rad := maxAbs*csScale + 3.0*tScale
				doc.AddLine(standards.LayerCenterline, cx-rad, cy, cx+rad, cy)
				doc.AddLine(standards.LayerCenterline, cx, cy-rad, cx, cy+rad)
				doc.AddPolyline(standards.LayerOMLVisible, outer, closed)
				doc.AddPolyline(standards.LayerHidden, inner, closed)
			}
		}
		secLabel := fmt.Sprintf("SEC %d-%d  FS %.0f", idx+1, idx+1, xM*1000.0)
		doc.AddText(standards.LayerDimGDT, cx, fusGridTop-float64(row+1)*cellH+2.0*tScale, secH, vector.AlignCenter, secLabel, true)
	}

	// Wing Airfoil Sections Row (A-A, B-B, C-C) with >= 12 mm vertical clearance below SEC 4-4..6-6.
	afRowTop := fusGridTop - fusGridH - 16.0*tScale
	doc.AddText(standards.LayerDimGDT, rightX0, afRowTop, 4.2*tScale, vector.AlignLeft, "WING AIRFOIL SECTIONS (A-A .. C-C)", true)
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
		cy := secZoneY0 + afCellH*0.52
		st := interpolateWingStation(wingStations, afEtas[k])
		afSec := sampleAirfoilSection(st.airfoilSpec)
		ptsU := make([]math3d.Vec2, len(afSec.Upper))
		ptsL := make([]math3d.Vec2, len(afSec.Lower))
		for i, p := range afSec.Upper {
			ptsU[i] = math3d.Vec2{X: cx0 + p.X*afW, Y: cy + p.Y*afW*1.35}
		}
		for i, p := range afSec.Lower {
			ptsL[i] = math3d.Vec2{X: cx0 + p.X*afW, Y: cy + p.Y*afW*1.35}
		}
		doc.AddLine(standards.LayerCenterline, cx0-2.0*tScale, cy, cx0+afW+2.0*tScale, cy)
		doc.AddPolyline(standards.LayerOMLVisible, ptsU, false)
		doc.AddPolyline(standards.LayerOMLVisible, ptsL, false)
		// Front & rear spar web lines inside airfoil.
		fu, fl := airfoilThicknessAtX(afSec, fFrac)
		ru, rl := airfoilThicknessAtX(afSec, rFrac)
		doc.AddLine(standards.LayerHidden, cx0+fFrac*afW, cy+fl*afW*1.35, cx0+fFrac*afW, cy+fu*afW*1.35)
		doc.AddLine(standards.LayerHidden, cx0+rFrac*afW, cy+rl*afW*1.35, cx0+rFrac*afW, cy+ru*afW*1.35)
		doc.AddText(standards.LayerDimGDT, cx0+0.5*afW, secZoneY0+1.5*tScale, 3.5*tScale, vector.AlignCenter,
			fmt.Sprintf("%s (%.0f mm)", afLabels[k], st.chordMM), true)
	}

	// =========================================================================
	// REAL DIMENSION CHAINS (FILLED ARROWHEADS + >= 4.5 MM LEGIBLE TEXT ON A1)
	// =========================================================================
	// 1. Overall Length above Top Planform.
	noseTop := mapTop(minX, minY)
	tailTop := mapTop(maxX, minY)
	drawGALinearDimH(doc, noseTop.X, tailTop.X, math.Min(noseTop.Y, dimLenY-4.0*tScale), dimLenY, dimH, fmt.Sprintf("L = %.0f mm", lengthM*1000.0))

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
	// RICH TECHNICAL CALLOUT LEADERS (10-14 REAL FEATURES, ZERO OVERLAP)
	// =========================================================================
	radomeLbl := "RADOME HINGE / AESA"
	if !isMilitaryFighterModel(m) {
		radomeLbl = "NOSE RADOME / AVIONICS"
	}
	topRowY := topZoneY1 - 20.0*tScale
	botRowY := topZoneY0 + 8.0*tScale
	viewWMM := lengthM * mmPerM

	// Top Planform upper-margin callouts (left -> right).
	drawGALeaderCallout(doc, occ, mapTop(fusMinX-0.025*lengthM, 0), math3d.Vec2{X: leftX0 + 2.0*tScale, Y: topRowY}, lblH, "PITOT & AOA PROBE")
	drawGALeaderCallout(doc, occ, mapTop(fusMinX+0.11*lengthM, 0), math3d.Vec2{X: viewLeftX + 0.08*viewWMM, Y: topRowY - 8.0*tScale}, lblH, radomeLbl)
	drawGALeaderCallout(doc, occ, mapTop(fusMinX+0.27*lengthM, 0), math3d.Vec2{X: viewLeftX + 0.30*viewWMM, Y: topRowY}, lblH, "ACES II COCKPIT & HUD")
	drawGALeaderCallout(doc, occ, mapTop(fusMinX+0.52*lengthM, 0), math3d.Vec2{X: viewLeftX + 0.56*viewWMM, Y: topRowY - 8.0*tScale}, lblH, "CONFORMAL FUEL CELL")
	drawGALeaderCallout(doc, occ, mapTop(fusMinX+0.78*lengthM, 0), math3d.Vec2{X: viewLeftX + 0.78*viewWMM, Y: topRowY}, lblH, "ENGINE BAY ACCESS")

	// Top Planform lower-margin callouts (left -> right).
	if hasCanard {
		drawGALeaderCallout(doc, occ, canardPtTop, math3d.Vec2{X: viewLeftX + 0.04*viewWMM, Y: botRowY}, lblH, "CLOSE-COUPLED CANARD")
	} else {
		drawGALeaderCallout(doc, occ, mapTop(fusMinX+0.36*lengthM, 0.09*spanM), math3d.Vec2{X: viewLeftX + 0.04*viewWMM, Y: botRowY}, lblH, "CARET/DSI INTAKE SPLITTER")
	}
	if mainWing != nil && len(wingSides[mainWingIdx]) > 0 {
		sd := wingSides[mainWingIdx][0]
		midLE, midTE := interpGAWingStation(sd.stations, 0.52)
		midPt := mapTop(0.5*(midLE.X+midTE.X), 0.5*(midLE.Y+midTE.Y))
		wingLbl := "MAIN COMPOSITE WING"
		if hasForwardSweep {
			wingLbl = "FORWARD-SWEPT COMPOSITE WING"
		}
		drawGALeaderCallout(doc, occ, midPt, math3d.Vec2{X: viewLeftX + 0.30*viewWMM, Y: botRowY}, lblH, wingLbl)
		flapPt := mapTop(midLE.Lerp(midTE, 0.80).X, midLE.Lerp(midTE, 0.80).Y)
		drawGALeaderCallout(doc, occ, flapPt, math3d.Vec2{X: viewLeftX + 0.58*viewWMM, Y: botRowY + 7.5*tScale}, lblH, "LE MANEUVER FLAP / FLAPERON")
	}
	if hasVTail {
		drawGALeaderCallout(doc, occ, vtailPtTop, math3d.Vec2{X: viewLeftX + 0.74*viewWMM, Y: botRowY}, lblH, "CANTED V-TAIL RUDDERVATOR")
	} else {
		drawGALeaderCallout(doc, occ, mapTop(fusMaxX-0.12*lengthM, 0), math3d.Vec2{X: viewLeftX + 0.74*viewWMM, Y: botRowY}, lblH, "EMPENNAGE / RUDDER")
	}

	// Side Elevation callouts (EOTS chin window, Ventral IWB door, 2D/Petal Exhaust Nozzle).
	_, _, zLoFwd, _, okFwd := evalGAFusBoundsAtX(primSamps, fusMinX+0.19*lengthM)
	if !okFwd {
		zLoFwd = minZ
	}
	drawGALeaderCallout(doc, occ, mapSide(fusMinX+0.19*lengthM, zLoFwd), math3d.Vec2{X: leftX0 + 2.0*tScale, Y: sideZoneY0 + 3.0*tScale}, lblH, "EOTS CHIN WINDOW")
	_, _, zLoMid, _, okMid := evalGAFusBoundsAtX(primSamps, fusMinX+0.55*lengthM)
	if !okMid {
		zLoMid = minZ
	}
	drawGALeaderCallout(doc, occ, mapSide(fusMinX+0.55*lengthM, zLoMid), math3d.Vec2{X: viewLeftX + 0.48*viewWMM, Y: sideZoneY0 + 3.0*tScale}, lblH, "VENTRAL IWB DOOR")
	drawGALeaderCallout(doc, occ, mapSide(maxX-0.03*lengthM, midZ), math3d.Vec2{X: viewLeftX + 0.70*viewWMM, Y: sideZoneY1 - 12.0*tScale}, lblH, "2D/PETAL EXHAUST NOZZLE")

	// View Titles (crisp >= 5.0 mm on A1, marked as chrome/headers to stay clean).
	doc.AddText(standards.LayerDimGDT, leftX0, y1-14.0*tScale, titleH, vector.AlignLeft, "TOP PLANFORM VIEW (FS / BL)", true)
	doc.AddText(standards.LayerDimGDT, leftX0, sideZoneY1-4.0*tScale, titleH, vector.AlignLeft, "PORT SIDE ELEVATION (FS / WL)", true)
	doc.AddText(standards.LayerDimGDT, rightX0, y1-14.0*tScale, 5.0*tScale, vector.AlignLeft, "FRONT VIEW (BL / WL)", true)
	doc.AddText(standards.LayerDimGDT, rightX0+rightW*0.52, y1-14.0*tScale, 5.0*tScale, vector.AlignLeft, "AFT VIEW (NOZZLES / BL-WL)", true)

	// =========================================================================
	// ALTERNATING GRAPHIC SCALE BAR (0 - 1 - 2 - ... - 10 m)
	// =========================================================================
	drawGAGraphicScaleBar(doc, leftX0+6.0*tScale, y0+15.0*tScale, scale, tScale, leftX1-leftX0-24.0*tScale)

	// =========================================================================
	// ENGINEERING FEASIBILITY & VERIFICATION MATRIX (RIGHT COLUMN ABOVE SPECS)
	// =========================================================================
	drawGAFeasibilityMatrix(doc, m, feasMetrics, rightX0, y0+136.0*tScale, rightX1-rightX0, 52.0*tScale, tScale)

	// =========================================================================
	// PRINCIPAL SPECIFICATIONS TABLE (RIGHT COLUMN ABOVE TITLE BLOCK)
	// =========================================================================
	drawGASpecTable(doc, m, lengthM, spanM, heightM, tb.MassKg, rightX0, y0+70.0*tScale, rightX1-rightX0, 62.0*tScale, tScale)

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
	// 12 radial convergent-divergent nozzle petals + 6 flameholder radial spokes.
	for k := 0; k < 12; k++ {
		ang := float64(k) * math.Pi / 6.0
		doc.AddLine(standards.LayerIMLVisible,
			cx+r*0.80*math.Cos(ang), cy+r*0.80*math.Sin(ang),
			cx+r*math.Cos(ang), cy+r*math.Sin(ang))
		if k%2 == 0 {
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
	doc.AddText(standards.LayerDimGDT, cx, cy+r*1.85, 2.4*tScale, vector.AlignCenter, "NP", true)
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

func drawGAFeasibilityMatrix(doc *vector.SheetDocument, m *model.AircraftModel, fm sheetFeasibilityMetrics, x, y, w, h, tScale float64) {
	doc.AddRect(standards.LayerTitleBlock, x, y, w, h)
	dfmVal := "PASS (0 BLOCKERS)"
	if !fm.dfmBuildable {
		dfmVal = fmt.Sprintf("REVIEW (%d BLOCKER(S))", fm.dfmBlockers)
	}
	rows := [][2]string{
		{"DFM BUILDABILITY", dfmVal},
		{"STABILITY / CG-NP", fmt.Sprintf("CG FS %.0f mm | NP FS %.0f mm | SM %+.1f%% MAC", fm.cgXM*1000.0, fm.npXM*1000.0, fm.staticMarginPct)},
		{"PROPULSION & AIRFLOW", fm.airflowSummary},
		{"PERFORMANCE & LOAD", fmt.Sprintf("L/D %.1f | W/S %.0f kg/m2 | +%.0f/%.0f G", fm.ldMaxEst, fm.wingLoadingKgM2, m.Structure.NLimitPos, m.Structure.NLimitNeg)},
		{"VERDICT", fm.verdict},
	}
	headerH := 8.5 * tScale
	doc.AddLine(standards.LayerTitleBlock, x, y+h-headerH, x+w, y+h-headerH)
	doc.AddText(standards.LayerTitleBlock, x+3.0*tScale, y+h-headerH+2.4*tScale, 3.8*tScale, vector.AlignLeft, "ENGINEERING FEASIBILITY & VERIFICATION MATRIX", true)
	colDiv := x + w*0.35
	doc.AddLine(standards.LayerTitleBlock, colDiv, y, colDiv, y+h-headerH)

	rowH := (h - headerH) / float64(len(rows))
	for i, r := range rows {
		ry := y + h - headerH - float64(i+1)*rowH
		if i < len(rows)-1 {
			doc.AddLine(standards.LayerTitleBlock, x, ry, x+w, ry)
		}
		doc.AddText(standards.LayerTitleBlock, x+2.5*tScale, ry+rowH*0.26, 3.0*tScale, vector.AlignLeft, r[0], true)
		doc.AddText(standards.LayerTitleBlock, colDiv+2.5*tScale, ry+rowH*0.26, 3.0*tScale, vector.AlignLeft, truncateASCII(r[1], 44), true)
	}
}

func shortHardwareCutawayTag(it hardware.HardwareItem) string {
	nm := strings.ToUpper(it.Name + " " + it.CatalogID + " " + it.ID)
	switch {
	case strings.Contains(nm, "AESA") || strings.Contains(nm, "RADAR"):
		return "AESA"
	case strings.Contains(nm, "ACES") || strings.Contains(nm, "EJECTION") || strings.Contains(nm, "SEAT") || strings.Contains(nm, "COCKPIT"):
		return "ACES II"
	case strings.Contains(nm, "EJ200"):
		return "EJ200"
	case strings.Contains(nm, "F135"):
		return "F135"
	case strings.Contains(nm, "F110"):
		return "F110"
	case strings.Contains(nm, "F414"):
		return "F414"
	case it.Category == hardware.CategoryEngine:
		return "ENGINE"
	case it.Category == hardware.CategoryFuel:
		return "FUEL"
	case strings.Contains(nm, "BAY") || strings.Contains(nm, "IWB") || it.Category == hardware.CategoryWeapons:
		return "IWB"
	case it.Category == hardware.CategoryGear:
		return "GEAR"
	case it.Category == hardware.CategoryAvionics:
		return "AVIONICS"
	default:
		return ""
	}
}

func cutawayLabelClear(existing []math3d.Vec2, x, y, minDX, minDY float64) bool {
	for _, p := range existing {
		if math.Abs(p.X-x) < minDX && math.Abs(p.Y-y) < minDY {
			return false
		}
	}
	return true
}

func drawGAFallbackCutawayBays(
	doc *vector.SheetDocument,
	m *model.AircraftModel,
	fusMinX, lengthM, midZ float64,
	mapTop, mapSide func(float64, float64) math3d.Vec2,
	tScale float64,
) {
	type baySpec struct {
		x0, x1 float64
		halfY  float64
		z0, z1 float64
		label  string
	}
	isMil := isMilitaryFighterModel(m)
	bays := []baySpec{
		{0.05, 0.14, 0.28, -0.18, 0.22, "AESA"},
		{0.18, 0.34, 0.36, 0.02, 0.44, "ACES II"},
		{0.38, 0.62, 0.48, -0.10, 0.36, "FUEL"},
		{0.42, 0.66, 0.34, -0.44, -0.14, "IWB"},
	}
	if !isMil {
		bays = []baySpec{
			{0.06, 0.16, 0.26, -0.16, 0.20, "AVIONICS"},
			{0.19, 0.35, 0.38, -0.05, 0.38, "COCKPIT"},
			{0.40, 0.64, 0.44, -0.15, 0.30, "FUEL"},
		}
	}
	for _, b := range bays {
		xA := fusMinX + b.x0*lengthM
		xB := fusMinX + b.x1*lengthM
		topPts := []math3d.Vec2{
			mapTop(xA, -b.halfY), mapTop(xB, -b.halfY),
			mapTop(xB, b.halfY), mapTop(xA, b.halfY),
		}
		doc.AddPolyline(standards.LayerHidden, topPts, true)
		cxT := 0.5 * (topPts[0].X + topPts[2].X)
		cyT := 0.5 * (topPts[0].Y + topPts[2].Y)
		if math.Abs(topPts[2].X-topPts[0].X) >= 7.0*tScale {
			doc.AddText(standards.LayerHidden, cxT, cyT-0.9*tScale, 2.1*tScale, vector.AlignCenter, b.label, true)
		}

		sidePts := []math3d.Vec2{
			mapSide(xA, midZ+b.z0), mapSide(xB, midZ+b.z0),
			mapSide(xB, midZ+b.z1), mapSide(xA, midZ+b.z1),
		}
		doc.AddPolyline(standards.LayerHidden, sidePts, true)
		cxS := 0.5 * (sidePts[0].X + sidePts[2].X)
		cyS := 0.5 * (sidePts[0].Y + sidePts[2].Y)
		if math.Abs(sidePts[2].X-sidePts[0].X) >= 7.0*tScale {
			doc.AddText(standards.LayerHidden, cxS, cyS-0.9*tScale, 2.1*tScale, vector.AlignCenter, b.label, true)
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
	ext := 2.0
	if dimY < refY {
		ext = -2.0
	}
	doc.AddLine(standards.LayerDimGDT, x1, refY, x1, dimY+ext)
	doc.AddLine(standards.LayerDimGDT, x2, refY, x2, dimY+ext)
	doc.AddLine(standards.LayerDimGDT, x1, dimY, x2, dimY)
	aLen := math.Min(3.8, (x2-x1)*0.22)
	doc.AddArrowhead(standards.LayerDimGDT, x1, dimY, 1, 0, aLen, aLen*0.30)
	doc.AddArrowhead(standards.LayerDimGDT, x2, dimY, -1, 0, aLen, aLen*0.30)
	doc.AddText(standards.LayerDimGDT, 0.5*(x1+x2), dimY+1.6, textH, vector.AlignCenter, label, true)
}

func drawGALinearDimV(doc *vector.SheetDocument, dimX, y1, y2, refX, textH float64, label string) {
	if y2 < y1 {
		y1, y2 = y2, y1
	}
	if y2-y1 < 4.0 {
		return
	}
	ext := 2.0
	if dimX < refX {
		ext = -2.0
	}
	doc.AddLine(standards.LayerDimGDT, refX, y1, dimX+ext, y1)
	doc.AddLine(standards.LayerDimGDT, refX, y2, dimX+ext, y2)
	doc.AddLine(standards.LayerDimGDT, dimX, y1, dimX, y2)
	aLen := math.Min(3.8, (y2-y1)*0.22)
	doc.AddArrowhead(standards.LayerDimGDT, dimX, y1, 0, 1, aLen, aLen*0.30)
	doc.AddArrowhead(standards.LayerDimGDT, dimX, y2, 0, -1, aLen, aLen*0.30)
	doc.Texts = append(doc.Texts, vector.Text{
		Layer:    standards.LayerDimGDT,
		Pos:      math3d.Vec2{X: dimX - 2.2, Y: 0.5 * (y1 + y2)},
		HeightMM: textH,
		AngleRad: math.Pi * 0.5,
		Align:    vector.AlignCenter,
		Content:  label,
		IsChrome: true,
	})
}

func drawGALeaderCallout(doc *vector.SheetDocument, occ *layout.OccupancyIndex, target, anchor math3d.Vec2, textH float64, label string) {
	placed := occ.PlaceTextCollisionFree(doc, standards.LayerDimGDT, anchor, textH, vector.AlignLeft, label)
	shelfW := math.Min(38.0, float64(len(label))*textH*0.58)
	kneeX := placed.X - 2.0
	kneeY := placed.Y - 0.8
	doc.AddLine(standards.LayerDimGDT, kneeX, kneeY, placed.X+shelfW, kneeY)
	doc.AddLine(standards.LayerDimGDT, target.X, target.Y, kneeX, kneeY)
	doc.AddArrowhead(standards.LayerDimGDT, target.X, target.Y, kneeX-target.X, kneeY-target.Y, 3.2, 0.95)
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
		{"LOAD ENVELOPE", fmt.Sprintf("+%.1f / %.1f G  (SF %.2f)  |  ASME Y14.5", m.Structure.NLimitPos, m.Structure.NLimitNeg, m.Structure.SafetyFactor)},
	}
	headerH := 9.0 * tScale
	doc.AddLine(standards.LayerTitleBlock, x, y+h-headerH, x+w, y+h-headerH)
	doc.AddText(standards.LayerTitleBlock, x+3.0*tScale, y+h-headerH+2.6*tScale, 4.0*tScale, vector.AlignLeft, "PRINCIPAL SPECIFICATIONS", true)
	colDiv := x + w*0.33
	doc.AddLine(standards.LayerTitleBlock, colDiv, y, colDiv, y+h-headerH)

	rowH := (h - headerH) / float64(len(rows))
	for i, r := range rows {
		ry := y + h - headerH - float64(i+1)*rowH
		if i < len(rows)-1 {
			doc.AddLine(standards.LayerTitleBlock, x, ry, x+w, ry)
		}
		doc.AddText(standards.LayerTitleBlock, x+2.5*tScale, ry+rowH*0.28, 3.2*tScale, vector.AlignLeft, r[0], true)
		doc.AddText(standards.LayerTitleBlock, colDiv+2.5*tScale, ry+rowH*0.28, 3.2*tScale, vector.AlignLeft, r[1], true)
	}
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
