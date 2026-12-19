package mass

import (
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/materials"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// OMLMassOptions configures OML structural shell mass auto-estimation from
// explicit areal density (g/m^2) or wall/skin thickness * material density.
type OMLMassOptions struct {
	MaterialID              string             `json:"material_id,omitempty"`
	DensityKgM3             float64            `json:"density_kg_m3,omitempty"`
	DefaultFuselageArealGm2 float64            `json:"default_fuselage_areal_gm2,omitempty"`
	DefaultWingArealGm2     float64            `json:"default_wing_areal_gm2,omitempty"`
	ComponentArealGm2       map[string]float64 `json:"component_areal_gm2,omitempty"`
	IncludeDefaultAutoShell bool               `json:"include_default_auto_shell,omitempty"`
}

// OMLComponentMass holds the estimated structural shell mass, wetted area,
// areal density (g/m^2), wall thickness (mm), 3D centroid, and local inertia
// tensor for one fuselage, wing, or nacelle component.
type OMLComponentMass struct {
	ID                   string      `json:"id"`
	Name                 string      `json:"name"`
	Kind                 string      `json:"kind"` // "fuselage", "wing", "nacelle"
	Role                 string      `json:"role,omitempty"`
	WetAreaM2            float64     `json:"wet_area_m2"`
	ThicknessMM          float64     `json:"thickness_mm"`
	ArealDensityGm2      float64     `json:"areal_density_gm2"`
	MassKg               float64     `json:"mass_kg"`
	CGCAD                math3d.Vec3 `json:"cg_cad"`
	LocalI               math3d.Mat3 `json:"local_i"`
	EstimatedFromDefault bool        `json:"estimated_from_default,omitempty"`
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func finitePositive(v float64) float64 {
	if !isFinite(v) || v <= 0 {
		return 0
	}
	return v
}

//syubil:no_nan
func clampFinite(v, lo, hi float64) float64 {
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

func resolveOMLDensityKgM3(m *model.AircraftModel, opts OMLMassOptions) float64 {
	if d := finitePositive(opts.DensityKgM3); d > 0 {
		return d
	}
	matID := strings.TrimSpace(opts.MaterialID)
	if matID == "" && m != nil {
		matID = strings.TrimSpace(m.Structure.MaterialSpec)
	}
	if matID != "" {
		if mat, ok := materials.Lookup(matID); ok && finitePositive(mat.DensityKgM3) > 0 {
			return mat.DensityKgM3
		}
	}
	cls := ""
	if m != nil {
		cls = m.Meta.Classification
	}
	if mat := materials.DefaultForComponent("fuselage", cls); finitePositive(mat.DensityKgM3) > 0 {
		return mat.DensityKgM3
	}
	return 2780.0
}

func defaultAutoShellThickM(m *model.AircraftModel, wetAreaM2 float64) float64 {
	nLimit := 3.8
	if m != nil && isFinite(m.Structure.NLimitPos) && m.Structure.NLimitPos > 1.0 {
		nLimit = m.Structure.NLimitPos
	}
	isSmall := wetAreaM2 < 4.0 && (m == nil || m.Ref.SRef <= 0 || m.Ref.SRef < 2.0)
	if isSmall {
		return 0.0006 // 0.6 mm light composite/foam-core UAV or sounding-rocket skin
	}
	return 0.0045 + 0.00075*nLimit
}

func shellBoxInertia(massKg, lx, ly, lz float64) math3d.Mat3 {
	if !isFinite(massKg) || massKg <= 0 {
		return math3d.Mat3{}
	}
	lx = math.Max(finitePositive(lx), 0.05)
	ly = math.Max(finitePositive(ly), 0.05)
	lz = math.Max(finitePositive(lz), 0.05)
	// Thin-walled shell inertia about component CG.
	ixx := massKg * (ly*ly + lz*lz) / 8.0
	iyy := massKg * (lx*lx + lz*lz) / 10.0
	izz := massKg * (lx*lx + ly*ly) / 10.0
	return math3d.Mat3{
		ixx, 0, 0,
		0, iyy, 0,
		0, 0, izz,
	}
}

// EstimateOMLMass computes structural shell mass per fuselage, wing, and nacelle
// using either explicit areal density (g/m^2), wall/skin thickness * material
// density, or optional scale-aware default shell estimation.
func EstimateOMLMass(m *model.AircraftModel, opts OMLMassOptions) []OMLComponentMass {
	if m == nil {
		return nil
	}
	rho := resolveOMLDensityKgM3(m, opts)
	out := make([]OMLComponentMass, 0, len(m.Geometry.Fuselages)+len(m.Geometry.Wings)+len(m.Geometry.Nacelles))

	for i, f := range m.Geometry.Fuselages {
		wet, cg, lx, ly, lz, ok := fuselageWetAreaAndCG(f)
		if !ok || wet <= 0 {
			continue
		}
		arealGm2, thickMM, fromDefault := resolveComponentArealDensity(
			f.ID, f.EffectiveWallThicknessMM(), opts.ComponentArealGm2, opts.DefaultFuselageArealGm2,
			rho, 1.0, opts.IncludeDefaultAutoShell, m, wet,
		)
		if arealGm2 <= 0 {
			continue
		}
		symDouble := f.Symmetric && math.Abs(f.OriginCAD.Y) > 1e-4
		mult := 1.0
		if symDouble {
			mult = 2.0
		}
		totalWet := wet * mult
		massKg := totalWet * (arealGm2 / 1000.0)
		if !isFinite(massKg) || massKg <= 0 {
			continue
		}
		localI := shellBoxInertia(massKg, lx, ly, lz)
		if symDouble {
			yOff := cg.Y
			cg.Y = 0
			// Parallel-axis shift for symmetric +/-Y twin booms.
			localI[0] += massKg * yOff * yOff
			localI[8] += massKg * yOff * yOff
		}
		id := strings.TrimSpace(f.ID)
		if id == "" {
			id = "fuselage"
		}
		name := strings.TrimSpace(f.Name)
		if name == "" {
			name = id
		}
		if i > 0 && id == "fuselage" {
			id = "fuselage_" + itoa(i)
		}
		out = append(out, OMLComponentMass{
			ID:                   id,
			Name:                 name,
			Kind:                 "fuselage",
			Role:                 f.Role,
			WetAreaM2:            totalWet,
			ThicknessMM:          thickMM,
			ArealDensityGm2:      arealGm2,
			MassKg:               massKg,
			CGCAD:                cg,
			LocalI:               localI,
			EstimatedFromDefault: fromDefault,
		})
	}

	for i, w := range m.Geometry.Wings {
		wet, cg, lx, ly, lz, yPanelMean, ok := wingWetAreaAndCG(w)
		if !ok || wet <= 0 {
			continue
		}
		arealGm2, thickMM, fromDefault := resolveComponentArealDensity(
			w.ID, w.EffectiveSkinThicknessMM(), opts.ComponentArealGm2, opts.DefaultWingArealGm2,
			rho, 1.15, opts.IncludeDefaultAutoShell, m, wet,
		)
		if arealGm2 <= 0 {
			continue
		}
		mult := 1.0
		radial := w.RadialCount
		if radial > 1 {
			mult = float64(radial)
		} else if w.Symmetric {
			mult = 2.0
		}
		totalWet := wet * mult
		massKg := totalWet * (arealGm2 / 1000.0)
		if !isFinite(massKg) || massKg <= 0 {
			continue
		}
		spanEff := ly
		if w.Symmetric && radial <= 1 {
			spanEff = math.Max(2.0*ly, 0.05)
		}
		localI := shellBoxInertia(massKg, lx, spanEff, lz)
		if radial > 1 {
			cg.Y = w.OriginCAD.Y
			cg.Z = w.OriginCAD.Z
		} else if w.Symmetric {
			cg.Y = 0
			localI[0] += massKg * yPanelMean * yPanelMean * 0.5
			localI[8] += massKg * yPanelMean * yPanelMean * 0.5
		}
		id := strings.TrimSpace(w.ID)
		if id == "" {
			id = "wing_" + itoa(i)
		}
		name := strings.TrimSpace(w.Name)
		if name == "" {
			name = id
		}
		out = append(out, OMLComponentMass{
			ID:                   id,
			Name:                 name,
			Kind:                 "wing",
			Role:                 w.Role,
			WetAreaM2:            totalWet,
			ThicknessMM:          thickMM,
			ArealDensityGm2:      arealGm2,
			MassKg:               massKg,
			CGCAD:                cg,
			LocalI:               localI,
			EstimatedFromDefault: fromDefault,
		})
	}

	for i, n := range m.Geometry.Nacelles {
		if !n.OriginCAD.IsFinite() || !isFinite(n.Length) || !isFinite(n.MaxDia) || n.Length <= 0 || n.MaxDia <= 0 {
			continue
		}
		wet := math.Pi * n.MaxDia * n.Length * 0.85
		arealGm2, thickMM, fromDefault := resolveComponentArealDensity(
			n.ID, n.EffectiveWallThicknessMM(), opts.ComponentArealGm2, opts.DefaultFuselageArealGm2,
			rho, 1.0, opts.IncludeDefaultAutoShell, m, wet,
		)
		if arealGm2 <= 0 {
			continue
		}
		mult := 1.0
		if n.Symmetric && math.Abs(n.OriginCAD.Y) > 1e-4 {
			mult = 2.0
		}
		totalWet := wet * mult
		massKg := totalWet * (arealGm2 / 1000.0)
		if !isFinite(massKg) || massKg <= 0 {
			continue
		}
		cg := math3d.Vec3{
			X: n.OriginCAD.X + 0.5*n.Length,
			Y: n.OriginCAD.Y,
			Z: n.OriginCAD.Z,
		}
		localI := shellBoxInertia(massKg, n.Length, n.MaxDia, n.MaxDia)
		if mult == 2.0 {
			yOff := cg.Y
			cg.Y = 0
			localI[0] += massKg * yOff * yOff
			localI[8] += massKg * yOff * yOff
		}
		id := strings.TrimSpace(n.ID)
		if id == "" {
			id = "nacelle_" + itoa(i)
		}
		out = append(out, OMLComponentMass{
			ID:                   id,
			Name:                 id,
			Kind:                 "nacelle",
			Role:                 "nacelle",
			WetAreaM2:            totalWet,
			ThicknessMM:          thickMM,
			ArealDensityGm2:      arealGm2,
			MassKg:               massKg,
			CGCAD:                cg,
			LocalI:               localI,
			EstimatedFromDefault: fromDefault,
		})
	}

	return out
}

func resolveComponentArealDensity(
	compID string,
	explicitThickMM float64,
	byID map[string]float64,
	defaultOverrideGm2 float64,
	rhoKgM3 float64,
	autoThickScale float64,
	includeDefault bool,
	m *model.AircraftModel,
	wetAreaM2 float64,
) (arealGm2, thickMM float64, fromDefault bool) {
	if byID != nil && compID != "" {
		if g := finitePositive(byID[compID]); g > 0 {
			return g, g / math.Max(rhoKgM3, 1.0), false
		}
	}
	if tMM := finitePositive(explicitThickMM); tMM > 0 {
		tMM = clampFinite(tMM, 0.05, 250.0)
		// (tMM / 1000 m) * rhoKgM3 * 1000 g/kg = tMM * rhoKgM3 g/m^2.
		return tMM * rhoKgM3, tMM, false
	}
	if g := finitePositive(defaultOverrideGm2); g > 0 {
		return g, g / math.Max(rhoKgM3, 1.0), false
	}
	if includeDefault {
		thickM := defaultAutoShellThickM(m, wetAreaM2) * autoThickScale
		tMM := thickM * 1000.0
		return tMM * rhoKgM3, tMM, true
	}
	return 0, 0, false
}

func fuselageWetAreaAndCG(f model.FuselageSpec) (wetArea float64, cg math3d.Vec3, lx, ly, lz float64, ok bool) {
	if len(f.Sections) < 2 || !f.OriginCAD.IsFinite() {
		return 0, math3d.Vec3{}, 0, 0, 0, false
	}
	bb := math3d.EmptyBBox3()
	var areaSum float64
	var mom math3d.Vec3
	for i, s := range f.Sections {
		if !isFinite(s.StationX) || !isFinite(s.CenterZ) || !isFinite(s.Width) || !isFinite(s.Height) {
			return 0, math3d.Vec3{}, 0, 0, 0, false
		}
		x := f.OriginCAD.X + s.StationX
		cz := f.OriginCAD.Z + s.CenterZ
		hw, hh := 0.5*math.Abs(s.Width), 0.5*math.Abs(s.Height)
		bb.Expand(math3d.Vec3{X: x, Y: f.OriginCAD.Y - hw, Z: cz - hh})
		bb.Expand(math3d.Vec3{X: x, Y: f.OriginCAD.Y + hw, Z: cz + hh})
		if i > 0 {
			p := f.Sections[i-1]
			dx := math.Abs(s.StationX - p.StationX)
			p0 := math.Pi * (0.5*(math.Abs(p.Width)+math.Abs(p.Height)) + 0.15*math.Abs(p.Width-p.Height))
			p1 := math.Pi * (0.5*(math.Abs(s.Width)+math.Abs(s.Height)) + 0.15*math.Abs(s.Width-s.Height))
			segArea := 0.5 * (p0 + p1) * dx
			if segArea > 0 {
				areaSum += segArea
				segMid := math3d.Vec3{
					X: f.OriginCAD.X + 0.5*(p.StationX+s.StationX),
					Y: f.OriginCAD.Y,
					Z: f.OriginCAD.Z + 0.5*(p.CenterZ+s.CenterZ),
				}
				mom = mom.Add(segMid.Scale(segArea))
			}
		}
	}
	if areaSum <= 0 {
		return 0, math3d.Vec3{}, 0, 0, 0, false
	}
	return areaSum, mom.Scale(1.0 / areaSum), bb.Max.X - bb.Min.X, bb.Max.Y - bb.Min.Y, bb.Max.Z - bb.Min.Z, true
}

func wingWetAreaAndCG(w model.WingSpec) (wetArea float64, cg math3d.Vec3, lx, ly, lz, yMean float64, ok bool) {
	if len(w.Sections) < 2 || !w.OriginCAD.IsFinite() {
		return 0, math3d.Vec3{}, 0, 0, 0, 0, false
	}
	const maxSweepRad = 88.0 * math.Pi / 180.0
	bb := math3d.EmptyBBox3()
	var areaSum, yMom float64
	var mom math3d.Vec3
	curX := w.OriginCAD.X
	curY := w.OriginCAD.Y
	curZ := w.OriginCAD.Z
	for i := 0; i < len(w.Sections); i++ {
		s := w.Sections[i]
		if !isFinite(s.SpanY) || !isFinite(s.Chord) || !isFinite(s.SweepRad) || !isFinite(s.Dihedral) || !s.OffsetCAD.IsFinite() {
			return 0, math3d.Vec3{}, 0, 0, 0, 0, false
		}
		if i == 0 {
			sx := curX + s.OffsetCAD.X
			sy := curY + s.SpanY + s.OffsetCAD.Y
			sz := curZ + s.OffsetCAD.Z
			bb.Expand(math3d.Vec3{X: sx, Y: sy, Z: sz})
			bb.Expand(math3d.Vec3{X: sx + math.Max(s.Chord, 0.01), Y: sy, Z: sz})
			continue
		}
		p := w.Sections[i-1]
		ds := math.Abs(s.SpanY - p.SpanY)
		c0 := math.Max(p.Chord, 0.01)
		c1 := math.Max(s.Chord, 0.01)
		sweep := clampFinite(s.SweepRad, -maxSweepRad, maxSweepRad)
		dx := ds*math.Tan(sweep) + s.SweepFrac*(c0-c1)
		dy := ds * math.Cos(s.Dihedral)
		dz := ds * math.Sin(s.Dihedral)

		x0 := curX + p.OffsetCAD.X
		y0 := curY + p.OffsetCAD.Y
		z0 := curZ + p.OffsetCAD.Z
		curX += dx
		curY += dy
		curZ += dz
		x1 := curX + s.OffsetCAD.X
		y1 := curY + s.OffsetCAD.Y
		z1 := curZ + s.OffsetCAD.Z

		bb.Expand(math3d.Vec3{X: x1, Y: y1, Z: z1})
		bb.Expand(math3d.Vec3{X: x1 + c1, Y: y1, Z: z1})

		panelWet := 2.04 * 0.5 * (c0 + c1) * ds
		if panelWet > 0 {
			midC := 0.5 * (c0 + c1)
			pm := math3d.Vec3{
				X: 0.5*(x0+x1) + 0.42*midC,
				Y: 0.5 * (y0 + y1),
				Z: 0.5 * (z0 + z1),
			}
			areaSum += panelWet
			mom = mom.Add(pm.Scale(panelWet))
			yMom += math.Abs(pm.Y) * panelWet
		}
	}
	if areaSum <= 0 {
		return 0, math3d.Vec3{}, 0, 0, 0, 0, false
	}
	return areaSum, mom.Scale(1.0 / areaSum), bb.Max.X - bb.Min.X, bb.Max.Y - bb.Min.Y, bb.Max.Z - bb.Min.Z, yMom / areaSum, true
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
