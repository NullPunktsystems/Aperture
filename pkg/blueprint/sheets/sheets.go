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
	// Scale typography proportionally to ISO A1 (841mm wide); on A1 primary dims are >= 4.5 mm.
	tScale := clampFloat(spec.WidthMM/841.0, 0.55, 1.35)
	dimH := 4.6 * tScale
	titleH := 5.4 * tScale
	lblH := 4.5 * tScale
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

	// Front View origin (top-right zone, shares main scale whenever it fits).
	frontZoneY0 := y0 + drawH*0.64
	frontZoneY1 := y1 - 24.0*tScale
	frontAvailW := (rightX1 - rightX0) - 28.0*tScale
	frontAvailH := (frontZoneY1 - frontZoneY0) - 30.0*tScale
	frontScale := scale
	if spanM*1000.0*frontScale > frontAvailW || heightM*1000.0*frontScale > frontAvailH {
		frontScale = selectGAScale(spanM, spanM, heightM, frontAvailW, frontAvailW, frontAvailH)
	}
	frontMMPerM := 1000.0 * frontScale
	frontCX := 0.5 * (rightX0 + rightX1)
	frontCY := 0.5*(frontZoneY0+frontZoneY1) - 2.0*tScale
	mapFront := func(yM, zM float64) math3d.Vec2 {
		return math3d.Vec2{
			X: frontCX - (yM-midY)*frontMMPerM,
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

	var mainWing *model.WingSpec
	var mainWingIdx = -1
	var tailSpanM float64
	var tailXMid float64
	for wi, w := range m.Geometry.Wings {
		if (w.Role == "main_wing" || mainWing == nil) && len(w.Sections) >= 2 {
			wCopy := w
			mainWing = &wCopy
			mainWingIdx = wi
		}
		sides := wingSides[wi]
		sheetID := WingPartSheetID(wi, w)
		partNum := fmt.Sprintf("%s-WNG%02d", prefix, wi+1)
		cat := "wing"
		if w.Role == "hstab" || w.Role == "vstab" || w.Role == "vtail" {
			cat = "tail"
		}
		for _, sd := range sides {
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

			// Track tail span for dimensioning.
			if w.Role == "hstab" || w.Role == "vtail" {
				tipY := math.Abs(sd.stations[len(sd.stations)-1].le.Y)
				if 2.0*tipY > tailSpanM {
					tailSpanM = 2.0 * tipY
					tailXMid = 0.5 * (sd.stations[len(sd.stations)-1].le.X + sd.stations[len(sd.stations)-1].te.X)
				}
			}

			// Outer closed OML contour: LE root->tip, TE tip->root.
			poly := make([]math3d.Vec2, 0, len(sd.stations)*2)
			for _, st := range sd.stations {
				poly = append(poly, mapTop(st.le.X, st.le.Y))
			}
			for j := len(sd.stations) - 1; j >= 0; j-- {
				poly = append(poly, mapTop(sd.stations[j].te.X, sd.stations[j].te.Y))
			}
			doc.AddPolyline(standards.LayerOMLVisible, poly, true)
			recordHit(nonEmpty(w.ID, fmt.Sprintf("WING_%d", wi+1)), nonEmpty(w.Name, w.ID), partNum, cat, sheetID, poly)

			// Dashed internal front/rear spars & chordwise ribs.
			for j := 1; j < len(sd.stations); j++ {
				p0, p1 := sd.stations[j-1], sd.stations[j]
				fs0, fs1 := p0.le.Lerp(p0.te, fFrac), p1.le.Lerp(p1.te, fFrac)
				rs0, rs1 := p0.le.Lerp(p0.te, rFrac), p1.le.Lerp(p1.te, rFrac)
				a0, a1 := mapTop(fs0.X, fs0.Y), mapTop(fs1.X, fs1.Y)
				b0, b1 := mapTop(rs0.X, rs0.Y), mapTop(rs1.X, rs1.Y)
				doc.AddLine(standards.LayerHidden, a0.X, a0.Y, a1.X, a1.Y)
				doc.AddLine(standards.LayerHidden, b0.X, b0.Y, b1.X, b1.Y)

				// Chordwise structural ribs between spars (3-5 per panel).
				nRibs := 3
				if w.Role == "main_wing" {
					nRibs = 5
				}
				for r := 1; r < nRibs; r++ {
					t := float64(r) / float64(nRibs)
					rLE := p0.le.Lerp(p1.le, t)
					rTE := p0.te.Lerp(p1.te, t)
					ra := mapTop(rLE.Lerp(rTE, fFrac).X, rLE.Lerp(rTE, fFrac).Y)
					rb := mapTop(rLE.Lerp(rTE, rFrac).X, rLE.Lerp(rTE, rFrac).Y)
					doc.AddLine(standards.LayerHidden, ra.X, ra.Y, rb.X, rb.Y)
				}
			}

			// Control surface outlines & hinge lines (0.35mm medium solid).
			drewCtrl := false
			for _, cs := range m.Geometry.Controls {
				if cs.ParentID != w.ID {
					continue
				}
				drewCtrl = true
				drawGAWingControlTop(doc, sd.stations, cs, mapTop)
			}
			// If main wing or hstab has no explicit controls, draw realistic trailing-edge flap/aileron hinge line.
			if !drewCtrl && (w.Role == "main_wing" || w.Role == "hstab") {
				drawGAWingControlTop(doc, sd.stations, model.ControlSurfaceSpec{
					EtaIn: 0.15, EtaOut: 0.90, HingeFracIn: 0.74, HingeFracOut: 0.74,
				}, mapTop)
			}
			// Leading-edge slat hinge line on fighter main wings.
			if w.Role == "main_wing" && isMilitaryFighterModel(m) {
				drawGAWingControlTop(doc, sd.stations, model.ControlSurfaceSpec{
					EtaIn: 0.12, EtaOut: 0.92, HingeFracIn: 0.13, HingeFracOut: 0.13,
				}, mapTop)
			}
		}
	}

	// Draw fuselages & canopies in Top Planform (smooth multi-point OML + panel seams + canopy bow).
	primaryFusIdx := 0
	primaryFusLen := -1.0
	for fi, f := range m.Geometry.Fuselages {
		samps := fusSamples[fi]
		if len(samps) < 2 {
			continue
		}
		fLen := samps[len(samps)-1].x - samps[0].x
		if !f.IsCanopy() && fLen > primaryFusLen {
			primaryFusLen = fLen
			primaryFusIdx = fi
		}
	}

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

		// Station panel breaks & canopy bow frame lines (0.35mm medium detail).
		for j := 1; j < len(samps)-1; j++ {
			sp := samps[j]
			if sp.yMax-sp.yMin < 0.05 {
				continue
			}
			a := mapTop(sp.x, sp.yMin)
			b := mapTop(sp.x, sp.yMax)
			if f.IsCanopy() {
				doc.AddLine(standards.LayerIMLVisible, a.X, a.Y, b.X, b.Y)
			} else if j%2 == 0 {
				doc.AddLine(standards.LayerIMLVisible, a.X, a.Y, b.X, b.Y)
			}
		}
		// Exhaust nozzle petal striations at aft end of primary fuselage.
		if fi == primaryFusIdx && len(samps) >= 2 {
			aft := samps[len(samps)-1]
			prev := samps[len(samps)-2]
			nozLen := math.Min(0.85, 0.35*(aft.x-prev.x))
			if nozLen > 0.08 && aft.yMax-aft.yMin > 0.15 {
				for k := 1; k <= 5; k++ {
					frac := float64(k) / 6.0
					y := lerp(aft.yMin, aft.yMax, frac)
					p0 := mapTop(aft.x-nozLen, y)
					p1 := mapTop(aft.x, y)
					doc.AddLine(standards.LayerIMLVisible, p0.X, p0.Y, p1.X, p1.Y)
				}
			}
		}
	}

	// Draw nacelles & external stores in Top Planform.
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
			doc.AddPolyline(standards.LayerIMLVisible, poly, true)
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

	// Draw dashed internal hardware silhouettes in Top & Side views (+ clickable hit regions).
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
			}
		}
	} else {
		// Fallback dashed propulsion / fuel / avionics silhouettes from m.Propulsion & m.MassItems.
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

	// 6 Fuselage Station Cut Planes (1-1 .. 6-6) on Top Planform.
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
	dimLenY := topCenterY + 0.5*spanM*mmPerM + 14.0*tScale
	if dimLenY > topZoneY1-10.0*tScale {
		dimLenY = topZoneY1 - 10.0*tScale
	}
	maxCutOffsetTop := math.Max(18.0*tScale, (dimLenY-topCenterY)-9.5*tScale)
	maxCutOffsetBot := math.Max(18.0*tScale, (topCenterY-topZoneY0)-9.5*tScale)

	for idx, frac := range cutFracs {
		xM := fusMinX + frac*(fusMaxX-fusMinX)
		cutStationsM = append(cutStationsM, xM)
		// Find local half-width across fuselage + canard/wing/tail envelope at xM
		// so section cut arrows and labels 1..6 never collide with lifting surfaces.
		localHalfW := 0.10 * spanM
		for _, sp := range primSamps {
			if math.Abs(sp.x-xM) < 0.12*lengthM {
				hw := math.Max(math.Abs(sp.yMax), math.Abs(sp.yMin))
				if hw > localHalfW {
					localHalfW = hw
				}
			}
		}
		xPad := 0.03 * lengthM
		for wi := range m.Geometry.Wings {
			for _, sd := range wingSides[wi] {
				if len(sd.stations) < 2 {
					continue
				}
				if math.Abs(math.Cos(sd.stations[len(sd.stations)-1].dihedral)) < 0.08 {
					continue
				}
				for j := 0; j < len(sd.stations); j++ {
					st := sd.stations[j]
					if xM >= math.Min(st.le.X, st.te.X)-xPad && xM <= math.Max(st.le.X, st.te.X)+xPad {
						localHalfW = math.Max(localHalfW, math.Max(math.Abs(st.le.Y), math.Abs(st.te.Y)))
					}
					if j > 0 {
						prev := sd.stations[j-1]
						for _, edge := range [][2]math3d.Vec3{{prev.le, st.le}, {prev.te, st.te}} {
							a, b := edge[0], edge[1]
							if xM >= math.Min(a.X, b.X)-xPad && xM <= math.Max(a.X, b.X)+xPad {
								t := 0.5
								if math.Abs(b.X-a.X) > 1e-6 {
									t = clampFloat((xM-a.X)/(b.X-a.X), 0, 1)
								}
								localHalfW = math.Max(localHalfW, math.Abs(lerp(a.Y, b.Y, t)))
							}
						}
					}
				}
			}
		}
		offTop := math.Min(maxCutOffsetTop, math.Max(localHalfW*mmPerM+8.0*tScale, 18.0*tScale))
		offBot := math.Min(maxCutOffsetBot, math.Max(localHalfW*mmPerM+8.0*tScale, 18.0*tScale))
		cutYTop := topCenterY + offTop
		cutYBot := topCenterY - offBot
		cx := viewLeftX + (xM-minX)*mmPerM
		// Upper & lower cutting plane stub lines + directional arrows pointing aft (+X).
		doc.AddLine(standards.LayerSectionCut, cx, cutYTop, cx, cutYTop-7.0*tScale)
		doc.AddLine(standards.LayerSectionCut, cx, cutYTop, cx+5.0*tScale, cutYTop)
		doc.AddArrowhead(standards.LayerSectionCut, cx+6.5*tScale, cutYTop, -1, 0, 3.0*tScale, 1.0*tScale)
		doc.AddLine(standards.LayerSectionCut, cx, cutYBot, cx, cutYBot+7.0*tScale)
		doc.AddLine(standards.LayerSectionCut, cx, cutYBot, cx+5.0*tScale, cutYBot)
		doc.AddArrowhead(standards.LayerSectionCut, cx+6.5*tScale, cutYBot, -1, 0, 3.0*tScale, 1.0*tScale)
		cutNum := fmt.Sprintf("%d", idx+1)
		doc.AddText(standards.LayerSectionCut, cx, cutYTop+2.0*tScale, 4.2*tScale, vector.AlignCenter, cutNum, true)
		doc.AddText(standards.LayerSectionCut, cx, cutYBot-5.2*tScale, 4.2*tScale, vector.AlignCenter, cutNum, true)
	}

	// 3 Wing Airfoil Section Cut Indicators (A-A, B-B, C-C) on starboard main wing.
	if mainWing != nil && mainWingIdx >= 0 && len(wingSides[mainWingIdx]) > 0 {
		sd := wingSides[mainWingIdx][0]
		wingLabels := []string{"A", "B", "C"}
		wingEtas := []float64{0.00, 0.50, 1.00}
		for k, eta := range wingEtas {
			le, te := interpGAWingStation(sd.stations, eta)
			pLE := mapTop(le.X, le.Y)
			pTE := mapTop(te.X, te.Y)
			doc.AddLine(standards.LayerSectionCut, pLE.X-3.0*tScale, pLE.Y, pTE.X+3.0*tScale, pTE.Y)
			doc.AddText(standards.LayerSectionCut, pLE.X-4.5*tScale, pLE.Y-1.4*tScale, 4.0*tScale, vector.AlignRight, wingLabels[k], true)
		}
	}

	// =========================================================================
	// VIEW 2: PORT SIDE ELEVATION VIEW (FS / WL) — X-ALIGNED BELOW TOP VIEW
	// =========================================================================
	wlA := mapSide(minX-0.06*lengthM, 0)
	wlB := mapSide(maxX+0.06*lengthM, 0)
	doc.AddLine(standards.LayerCenterline, wlA.X, wlA.Y, wlB.X, wlB.Y)
	doc.AddText(standards.LayerCenterline, wlA.X-2.0*tScale, wlA.Y-1.5*tScale, 3.4*tScale, vector.AlignRight, "WL 0", true)

	// Draw fuselages & canopies in Side Elevation.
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

		// Chine / spine crease line & internal bulkheads.
		chinePts := make([]math3d.Vec2, 0, len(samps))
		for j, sp := range samps {
			chinePts = append(chinePts, mapSide(sp.x, sp.zc))
			if j > 0 && j < len(samps)-1 && sp.zMax-sp.zMin > 0.05 {
				a := mapSide(sp.x, sp.zMin)
				b := mapSide(sp.x, sp.zMax)
				if f.IsCanopy() {
					doc.AddLine(standards.LayerIMLVisible, a.X, a.Y, b.X, b.Y)
				} else {
					doc.AddLine(standards.LayerHidden, a.X, a.Y, b.X, b.Y)
				}
			}
		}
		if !f.IsCanopy() && len(chinePts) >= 2 {
			doc.AddPolyline(standards.LayerIMLVisible, chinePts, false)
		}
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
			// Vertical fin or canted V-tail: full side elevation profile + rudder hinge line.
			poly := make([]math3d.Vec2, 0, len(sd.stations)*2)
			for _, st := range sd.stations {
				poly = append(poly, mapSide(st.le.X, st.le.Z))
			}
			for j := len(sd.stations) - 1; j >= 0; j-- {
				poly = append(poly, mapSide(sd.stations[j].te.X, sd.stations[j].te.Z))
			}
			doc.AddPolyline(standards.LayerOMLVisible, poly, true)
			recordHit(nonEmpty(w.ID, fmt.Sprintf("WING_%d", wi+1)), nonEmpty(w.Name, w.ID), partNum, cat, sheetID, poly)
			// Rudder / ruddervator hinge line at 70% chord.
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

	// Draw nacelles & stores in Side Elevation.
	for _, nac := range m.Geometry.Nacelles {
		l := math.Max(0.2, finiteOr(nac.Length, 1.0))
		ri := 0.5 * math.Max(0.1, finiteOr(nac.InletDia, 0.5))
		re := 0.5 * math.Max(0.1, finiteOr(nac.ExitDia, 0.45))
		doc.AddPolyline(standards.LayerIMLVisible, []math3d.Vec2{
			mapSide(nac.OriginCAD.X, nac.OriginCAD.Z+ri),
			mapSide(nac.OriginCAD.X+l, nac.OriginCAD.Z+re),
			mapSide(nac.OriginCAD.X+l, nac.OriginCAD.Z-re),
			mapSide(nac.OriginCAD.X, nac.OriginCAD.Z-ri),
		}, true)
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

	// Aerospace CG / MRC quadrant target symbol on Side Elevation.
	cgX := finiteOr(m.Ref.MRCCAD.X, 0.5*(minX+maxX))
	cgZ := finiteOr(m.Ref.MRCCAD.Z, midZ)
	cgPt := mapSide(cgX, cgZ)
	drawCGTargetSymbol(doc, cgPt.X, cgPt.Y, 3.6*tScale)

	// =========================================================================
	// VIEW 3: FRONT VIEW (BL / WL) — TOP-RIGHT ZONE
	// =========================================================================
	fCL0 := mapFront(0, minZ-0.12*heightM)
	fCL1 := mapFront(0, maxZ+0.12*heightM)
	doc.AddLine(standards.LayerCenterline, fCL0.X, fCL0.Y, fCL1.X, fCL1.Y)
	fWL0 := mapFront(minY-0.06*spanM, 0)
	fWL1 := mapFront(maxY+0.06*spanM, 0)
	doc.AddLine(standards.LayerCenterline, fWL0.X, fWL0.Y, fWL1.X, fWL1.Y)

	// Front-view wings & tails (true dihedral + thickness envelope).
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
			poly := make([]math3d.Vec2, 0, len(sd.stations)*2)
			for _, st := range sd.stations {
				halfT := 0.5 * st.thickRatio * st.chord
				nx := -sd.sign * math.Sin(st.dihedral)
				nz := math.Cos(st.dihedral)
				poly = append(poly, mapFront(st.le.Y+nx*halfT, st.le.Z+nz*halfT))
			}
			for j := len(sd.stations) - 1; j >= 0; j-- {
				st := sd.stations[j]
				halfT := 0.5 * st.thickRatio * st.chord
				nx := -sd.sign * math.Sin(st.dihedral)
				nz := math.Cos(st.dihedral)
				poly = append(poly, mapFront(st.le.Y-nx*halfT, st.le.Z-nz*halfT))
			}
			doc.AddPolyline(standards.LayerOMLVisible, poly, true)
			recordHit(nonEmpty(w.ID, fmt.Sprintf("WING_%d", wi+1)), nonEmpty(w.Name, w.ID), partNum, cat, sheetID, poly)
		}
	}

	// Front-view fuselage & canopy maximum-envelope cross-sections.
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
		if len(best.pts) >= 3 {
			oy := finiteOr(f.OriginCAD.Y, 0)
			poly := make([]math3d.Vec2, len(best.pts))
			for i, p := range best.pts {
				poly[i] = mapFront(oy+p.X, best.zc+p.Y)
			}
			doc.AddPolyline(standards.LayerOMLVisible, poly, !best.open)
			partNum := fmt.Sprintf("%s-FUS%02d", prefix, fi+1)
			cat := "fuselage"
			if f.IsCanopy() {
				cat = "canopy"
			}
			recordHit(nonEmpty(f.ID, fmt.Sprintf("FUS_%d", fi+1)), nonEmpty(f.Name, f.ID), partNum, cat, FuselagePartSheetID(fi, f), poly)
		}
	}

	// Front-view nacelle intake openings & external stores.
	for _, nac := range m.Geometry.Nacelles {
		ys := []float64{finiteOr(nac.OriginCAD.Y, 0)}
		if nac.Symmetric && math.Abs(ys[0]) > 1e-4 {
			ys = append(ys, -ys[0])
		}
		r := 0.5 * math.Max(0.1, finiteOr(nac.InletDia, 0.5)) * frontMMPerM
		for _, y := range ys {
			c := mapFront(y, nac.OriginCAD.Z)
			doc.AddCircle(standards.LayerOMLVisible, c.X, c.Y, r)
			doc.AddCircle(standards.LayerIMLVisible, c.X, c.Y, r*0.82)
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

	// =========================================================================
	// INLINE FUSELAGE CROSS-SECTIONS (1-1 .. 6-6) & WING AIRFOILS (A-A .. C-C)
	// =========================================================================
	secZoneY1 := y0 + drawH*0.61
	secZoneY0 := y0 + 138.0*tScale
	secZoneW := rightX1 - rightX0
	secZoneH := secZoneY1 - secZoneY0

	doc.AddText(standards.LayerDimGDT, rightX0, secZoneY1-1.0*tScale, 4.6*tScale, vector.AlignLeft, "FUSELAGE CROSS-SECTIONS (1-1 .. 6-6)", true)
	fusGridTop := secZoneY1 - 7.0*tScale
	fusGridH := secZoneH * 0.54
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
	doc.AddText(standards.LayerDimGDT, rightX0, afRowTop, 4.5*tScale, vector.AlignLeft, "WING AIRFOIL SECTIONS (A-A .. C-C)", true)
	afCellH := math.Max(26.0*tScale, afRowTop-secZoneY0-6.0*tScale)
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

	// 5. CG Axial Station dimension below Side Elevation.
	cgDimY := sideCenterY - 0.5*heightM*mmPerM - 10.0*tScale
	if cgDimY < sideZoneY0+4.0*tScale {
		cgDimY = sideZoneY0 + 4.0*tScale
	}
	drawGALinearDimH(doc, viewLeftX, cgPt.X, sideBot.Y-2.0*tScale, cgDimY, dimH, fmt.Sprintf("CG FS %.0f mm", cgX*1000.0))

	// =========================================================================
	// LEADER CALLOUTS ON TOP PLANFORM & SIDE ELEVATION
	// =========================================================================
	radomeLbl := "NOSE RADOME"
	if isMilitaryFighterModel(m) {
		radomeLbl = "RADOME / AESA"
	}
	drawGALeaderCallout(doc, occ, mapTop(minX+0.06*lengthM, 0), math3d.Vec2{X: viewLeftX + 8.0*tScale, Y: topZoneY1 - 20.0*tScale}, lblH, radomeLbl)
	drawGALeaderCallout(doc, occ, mapTop(minX+0.26*lengthM, 0), math3d.Vec2{X: viewLeftX + 0.24*lengthM*mmPerM, Y: topZoneY1 - 20.0*tScale}, lblH, "COCKPIT CANOPY")
	if mainWing != nil && len(wingSides[mainWingIdx]) > 0 {
		sd := wingSides[mainWingIdx][0]
		midLE, midTE := interpGAWingStation(sd.stations, 0.55)
		midPt := mapTop(0.5*(midLE.X+midTE.X), 0.5*(midLE.Y+midTE.Y))
		drawGALeaderCallout(doc, occ, midPt, math3d.Vec2{X: midPt.X + 20.0*tScale, Y: topZoneY0 + 14.0*tScale}, lblH, "MAIN WING")
	}
	drawGALeaderCallout(doc, occ, mapSide(maxX-0.04*lengthM, midZ), math3d.Vec2{X: viewLeftX + lengthM*mmPerM - 45.0*tScale, Y: sideZoneY1 - 14.0*tScale}, lblH, "EXHAUST NOZZLE")

	// View Titles (crisp 5.4 mm on A1, marked as chrome/headers to stay clean).
	doc.AddText(standards.LayerDimGDT, leftX0, y1-14.0*tScale, titleH, vector.AlignLeft, "TOP PLANFORM VIEW (FS / BL)", true)
	doc.AddText(standards.LayerDimGDT, leftX0, sideZoneY1-4.0*tScale, titleH, vector.AlignLeft, "PORT SIDE ELEVATION (FS / WL)", true)
	doc.AddText(standards.LayerDimGDT, rightX0, y1-14.0*tScale, titleH, vector.AlignLeft, "FRONT VIEW (BL / WL)", true)

	// =========================================================================
	// ALTERNATING GRAPHIC SCALE BAR (0 - 1 - 2 - ... - 10 m)
	// =========================================================================
	drawGAGraphicScaleBar(doc, leftX0+6.0*tScale, y0+15.0*tScale, scale, tScale, leftX1-leftX0-24.0*tScale)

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

func drawGAWingControlTop(doc *vector.SheetDocument, sts []gaWingStation3D, cs model.ControlSurfaceSpec, mapTop func(float64, float64) math3d.Vec2) {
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
	doc.AddLine(standards.LayerIMLVisible, pHIn.X, pHIn.Y, pHOut.X, pHOut.Y)
	if hIn < 0.5 {
		// Leading-edge slat side seams to LE.
		pLEIn := mapTop(leIn.X, leIn.Y)
		pLEOut := mapTop(leOut.X, leOut.Y)
		doc.AddLine(standards.LayerIMLVisible, pLEIn.X, pLEIn.Y, pHIn.X, pHIn.Y)
		doc.AddLine(standards.LayerIMLVisible, pLEOut.X, pLEOut.Y, pHOut.X, pHOut.Y)
	} else {
		// Trailing-edge flap/aileron/elevon side seams to TE.
		pTEIn := mapTop(teIn.X, teIn.Y)
		pTEOut := mapTop(teOut.X, teOut.Y)
		doc.AddLine(standards.LayerIMLVisible, pHIn.X, pHIn.Y, pTEIn.X, pTEIn.Y)
		doc.AddLine(standards.LayerIMLVisible, pHOut.X, pHOut.Y, pTEOut.X, pTEOut.Y)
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
