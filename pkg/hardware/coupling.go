package hardware

import (
	"fmt"
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Gongjang-core/pkg/materials"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

// IssueKind classifies a packaging or subsystem-balance audit defect.
type IssueKind string

const (
	IssueProtrusion     IssueKind = "PROTRUSION"
	IssueClash          IssueKind = "CLASH"
	IssuePowerDeficit   IssueKind = "POWER_DEFICIT"
	IssueThermalDeficit IssueKind = "THERMAL_DEFICIT"
	IssueInvalidData    IssueKind = "INVALID_DATA"
)

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func sanitizeNonNeg(v float64) float64 {
	if !isFinite(v) || v < 0 {
		return 0
	}
	return v
}

// PackagingIssue describes a single geometric or subsystem packaging violation.
type PackagingIssue struct {
	Kind         IssueKind `json:"kind"`
	ItemID       string    `json:"item_id"`
	OtherItemID  string    `json:"other_item_id,omitempty"`
	OverlapVolM3 float64   `json:"overlap_vol_m3,omitempty"`
	DeficitKW    float64   `json:"deficit_kw,omitempty"`
	Message      string    `json:"message"`
}

// PackagingReport summarizes OML containment, pairwise 3D AABB interference,
// electrical power balance, and thermal ECS balance.
type PackagingReport struct {
	Pass            bool             `json:"pass"`
	ClearanceM      float64          `json:"clearance_m"`
	Issues          []PackagingIssue `json:"issues,omitempty"`
	Protrusions     []PackagingIssue `json:"protrusions,omitempty"`
	Clashes         []PackagingIssue `json:"clashes,omitempty"`
	ClashIDs        map[string]bool  `json:"clash_ids,omitempty"`
	PowerGenKW      float64          `json:"power_gen_kw"`
	PowerDrawKW     float64          `json:"power_draw_kw"`
	PowerMarginKW   float64          `json:"power_margin_kw"`
	CoolingCapKW    float64          `json:"cooling_cap_kw"`
	HeatRejectKW    float64          `json:"heat_reject_kw"`
	ThermalMarginKW float64          `json:"thermal_margin_kw"`
}

// AuditPackaging audits internal OML containment (default 0.01 m clearance),
// pairwise 3D AABB clashes, electrical power balance, and thermal ECS balance.
func AuditPackaging(m *model.AircraftModel, layout *HardwareLayout) PackagingReport {
	return AuditPackagingWithClearance(m, layout, 0.01)
}

// AuditPackagingWithClearance runs the full packaging audit with a caller-specified
// OML inward clearance margin in meters.
func AuditPackagingWithClearance(m *model.AircraftModel, layout *HardwareLayout, clearanceM float64) PackagingReport {
	rep := PackagingReport{
		Pass:       true,
		ClearanceM: clearanceM,
		ClashIDs:   make(map[string]bool),
	}
	if layout == nil {
		return rep
	}

	if !isFinite(clearanceM) {
		iss := PackagingIssue{
			Kind:    IssueInvalidData,
			Message: fmt.Sprintf("non-finite clearance margin: %v", clearanceM),
		}
		rep.Issues = append(rep.Issues, iss)
		rep.Pass = false
		clearanceM = 0
	}

	type placedBox struct {
		itemID string
		idx    int
		bbox   math3d.BBox3
	}
	var allBoxes []placedBox

	for _, it := range layout.Items {
		itemInvalid := !isFinite(it.PositionCAD.X) || !isFinite(it.PositionCAD.Y) || !isFinite(it.PositionCAD.Z) ||
			!isFinite(it.RotationDeg.X) || !isFinite(it.RotationDeg.Y) || !isFinite(it.RotationDeg.Z) ||
			!isFinite(it.LengthM) || !isFinite(it.WidthM) || !isFinite(it.HeightM) ||
			it.LengthM <= 0 || it.WidthM <= 0 || it.HeightM <= 0 ||
			!isFinite(it.DryMassKg) || it.DryMassKg < 0 ||
			!isFinite(it.FuelCapacityKg) || it.FuelCapacityKg < 0 ||
			!isFinite(it.PowerGenKW) || it.PowerGenKW < 0 ||
			!isFinite(it.PowerDrawKW) || it.PowerDrawKW < 0 ||
			!isFinite(it.CoolingCapKW) || it.CoolingCapKW < 0 ||
			!isFinite(it.HeatRejectKW) || it.HeatRejectKW < 0
		if itemInvalid {
			iss := PackagingIssue{
				Kind:    IssueInvalidData,
				ItemID:  it.ID,
				Message: fmt.Sprintf("item %q (%s) has non-finite or non-positive/negative physical properties", it.ID, it.Name),
			}
			rep.Issues = append(rep.Issues, iss)
			rep.ClashIDs[it.ID] = true
			rep.Pass = false
		}

		cnt := float64(it.InstanceCount())
		rep.PowerGenKW += it.PowerGenKW * cnt
		rep.PowerDrawKW += it.PowerDrawKW * cnt
		rep.CoolingCapKW += it.CoolingCapKW * cnt
		rep.HeatRejectKW += it.HeatRejectKW * cnt

		boxes := it.InstanceBBoxes()
		for bi, bb := range boxes {
			allBoxes = append(allBoxes, placedBox{itemID: it.ID, idx: bi, bbox: bb})
		}

		// 1. Check OML containment for internal items against fuselages and wings,
		// using the exact 8 rotated OBB corners for each instance.
		if it.Mount == MountInternal && m != nil && (len(m.Geometry.Fuselages) > 0 || len(m.Geometry.Wings) > 0) {
			protrudes := false
			for _, corners := range it.InstanceOBBCorners() {
				for _, pt := range corners {
					if !pointInsideAircraftOML(m, pt, clearanceM) {
						protrudes = true
						break
					}
				}
				if protrudes {
					break
				}
			}
			if protrudes {
				iss := PackagingIssue{
					Kind:    IssueProtrusion,
					ItemID:  it.ID,
					Message: fmt.Sprintf("internal item %q (%s) protrudes outside OML skin (clearance %.3fm)", it.ID, it.Name, clearanceM),
				}
				rep.Protrusions = append(rep.Protrusions, iss)
				rep.Issues = append(rep.Issues, iss)
				rep.ClashIDs[it.ID] = true
				rep.Pass = false
			}
		}
	}

	// 2. Pairwise 3D AABB overlap detection across all distinct placed boxes.
	for i := 0; i < len(allBoxes); i++ {
		for j := i + 1; j < len(allBoxes); j++ {
			a, b := allBoxes[i], allBoxes[j]
			vol := aabbOverlapVolume(a.bbox, b.bbox)
			if vol > 1e-6 {
				iss := PackagingIssue{
					Kind:         IssueClash,
					ItemID:       a.itemID,
					OtherItemID:  b.itemID,
					OverlapVolM3: vol,
					Message:      fmt.Sprintf("3D AABB clash between %q and %q (overlap %.4f m^3)", a.itemID, b.itemID, vol),
				}
				rep.Clashes = append(rep.Clashes, iss)
				rep.Issues = append(rep.Issues, iss)
				rep.ClashIDs[a.itemID] = true
				rep.ClashIDs[b.itemID] = true
				rep.Pass = false
			}
		}
	}

	// 3. Electrical power balance
	rep.PowerMarginKW = rep.PowerGenKW - rep.PowerDrawKW
	if !isFinite(rep.PowerMarginKW) || rep.PowerMarginKW < -1e-6 {
		deficit := 0.0
		if isFinite(rep.PowerMarginKW) {
			deficit = -rep.PowerMarginKW
		}
		iss := PackagingIssue{
			Kind:      IssuePowerDeficit,
			DeficitKW: deficit,
			Message:   fmt.Sprintf("electrical power deficit: draw %.1f kW exceeds generation %.1f kW by %.1f kW", rep.PowerDrawKW, rep.PowerGenKW, deficit),
		}
		rep.Issues = append(rep.Issues, iss)
		rep.Pass = false
	}

	// 4. Thermal ECS balance
	rep.ThermalMarginKW = rep.CoolingCapKW - rep.HeatRejectKW
	if !isFinite(rep.ThermalMarginKW) || rep.ThermalMarginKW < -1e-6 {
		deficit := 0.0
		if isFinite(rep.ThermalMarginKW) {
			deficit = -rep.ThermalMarginKW
		}
		iss := PackagingIssue{
			Kind:      IssueThermalDeficit,
			DeficitKW: deficit,
			Message:   fmt.Sprintf("thermal ECS deficit: heat rejection %.1f kW exceeds cooling capacity %.1f kW by %.1f kW", rep.HeatRejectKW, rep.CoolingCapKW, deficit),
		}
		rep.Issues = append(rep.Issues, iss)
		rep.Pass = false
	}

	return rep
}

func bboxCorners(b math3d.BBox3) [8]math3d.Vec3 {
	return [8]math3d.Vec3{
		{X: b.Min.X, Y: b.Min.Y, Z: b.Min.Z},
		{X: b.Max.X, Y: b.Min.Y, Z: b.Min.Z},
		{X: b.Min.X, Y: b.Max.Y, Z: b.Min.Z},
		{X: b.Max.X, Y: b.Max.Y, Z: b.Min.Z},
		{X: b.Min.X, Y: b.Min.Y, Z: b.Max.Z},
		{X: b.Max.X, Y: b.Min.Y, Z: b.Max.Z},
		{X: b.Min.X, Y: b.Max.Y, Z: b.Max.Z},
		{X: b.Max.X, Y: b.Max.Y, Z: b.Max.Z},
	}
}

func aabbOverlapVolume(a, b math3d.BBox3) float64 {
	dx := math.Min(a.Max.X, b.Max.X) - math.Max(a.Min.X, b.Min.X)
	if dx <= 0 {
		return 0
	}
	dy := math.Min(a.Max.Y, b.Max.Y) - math.Max(a.Min.Y, b.Min.Y)
	if dy <= 0 {
		return 0
	}
	dz := math.Min(a.Max.Z, b.Max.Z) - math.Max(a.Min.Z, b.Min.Z)
	if dz <= 0 {
		return 0
	}
	return dx * dy * dz
}

func pointInsideAircraftOML(m *model.AircraftModel, pt math3d.Vec3, clearance float64) bool {
	for _, f := range m.Geometry.Fuselages {
		if pointInsideFuselage(f, pt, clearance) {
			return true
		}
	}
	for _, w := range m.Geometry.Wings {
		if pointInsideWing(w, pt, clearance) {
			return true
		}
	}
	return false
}

// pointInsideWing checks whether point pt lies inside a WingSpec's lofted airfoil volume.
func pointInsideWing(w model.WingSpec, pt math3d.Vec3, clearance float64) bool {
	if len(w.Sections) < 2 || w.Role == "vstab" || w.Role == "vtail" {
		return false
	}
	dy := pt.Y - w.OriginCAD.Y
	if w.Symmetric {
		dy = math.Abs(pt.Y) - w.OriginCAD.Y
	}
	if dy < -1e-6 {
		return false
	}

	// Walk spanwise sections matching component.EvaluateWing's cos/sin dihedral geometry.
	sinD0, cosD0 := math.Sincos(w.Sections[0].Dihedral)
	xLE := w.OriginCAD.X
	yLE := w.Sections[0].SpanY * cosD0
	zLE := w.OriginCAD.Z + w.Sections[0].SpanY*sinD0
	for i := 0; i < len(w.Sections)-1; i++ {
		s0, s1 := w.Sections[i], w.Sections[i+1]
		sinD, cosD := math.Sincos(s1.Dihedral)
		if math.Abs(cosD) < 0.2 {
			return false
		}
		ds := s1.SpanY - s0.SpanY
		dxLE := ds*math.Tan(s1.SweepRad) + s1.SweepFrac*(s0.Chord-s1.Chord)
		dySeg := ds * cosD
		dzLE := ds * sinD

		if dy >= yLE-1e-9 && dy <= yLE+dySeg+1e-9 {
			t := 0.0
			if math.Abs(dySeg) > 1e-9 {
				t = (dy - yLE) / dySeg
			}
			x0 := xLE + t*dxLE
			z0 := zLE + t*dzLE
			chord := s0.Chord + t*(s1.Chord-s0.Chord)
			if chord <= 2*clearance {
				return false
			}
			u := (pt.X - x0) / chord
			if u < clearance/chord || u > 1.0-clearance/chord {
				return false
			}
			tc := airfoilThickRatio(s0.Airfoil)
			// Parabolic/biconvex conservative thickness envelope: 4*u*(1-u)
			halfT := 0.5*chord*tc*4.0*u*(1.0-u) - clearance
			if halfT <= 0 {
				return false
			}
			return math.Abs(pt.Z-z0) <= halfT
		}
		xLE += dxLE
		yLE += dySeg
		zLE += dzLE
	}
	return false
}

func airfoilThickRatio(af model.AirfoilSpec) float64 {
	if af.ThickMax > 0.01 && af.ThickMax < 0.40 {
		return af.ThickMax
	}
	code := strings.TrimSpace(af.Code)
	if len(code) >= 2 {
		// Parse last 2 digits of NACA / SC(2) codes (e.g., "2412" -> 0.12, "SC(2)-0714" -> 0.14)
		d1 := code[len(code)-2]
		d0 := code[len(code)-1]
		if d1 >= '0' && d1 <= '9' && d0 >= '0' && d0 <= '9' {
			val := float64((d1-'0')*10+(d0-'0')) / 100.0
			if val >= 0.03 && val <= 0.30 {
				return val
			}
		}
	}
	return 0.10
}

// CGEnvelopePoint captures total mass and CG at a specific mission fuel fraction.
type CGEnvelopePoint struct {
	FuelFraction float64     `json:"fuel_fraction"`
	TotalMassKg  float64     `json:"total_mass_kg"`
	CG           math3d.Vec3 `json:"cg"`
}

// BuiltUpMassReport contains the complete built-up mass breakdown, CG,
// parallel-axis inertia tensor (about aircraft CG), and 5-point CG travel envelope.
type BuiltUpMassReport struct {
	MaterialID          string            `json:"material_id"`
	MaterialDensityKgM3 float64           `json:"material_density_kg_m3"`
	WettedAreaM2        float64           `json:"wetted_area_m2"`
	AirframeStructKg    float64           `json:"airframe_struct_kg"`
	HardwareDryKg       float64           `json:"hardware_dry_kg"`
	FuelMassKg          float64           `json:"fuel_mass_kg"`
	OEWKg               float64           `json:"oew_kg"`
	TotalMassKg         float64           `json:"total_mass_kg"`
	CG                  math3d.Vec3       `json:"cg"`
	Ixx                 float64           `json:"ixx"`
	Iyy                 float64           `json:"iyy"`
	Izz                 float64           `json:"izz"`
	Ixz                 float64           `json:"ixz"`
	PotatoEnvelope      []CGEnvelopePoint `json:"potato_envelope"`
	CGShiftM            float64           `json:"cg_shift_m"`
	ForwardCGX          float64           `json:"forward_cg_x"`
	AftCGX              float64           `json:"aft_cg_x"`
}

type massElement struct {
	massKg     float64
	cg         math3d.Vec3
	lx, ly, lz float64 // bounding dimensions for local cuboid inertia
}

// ComputeBuiltUpMass computes airframe structural mass from evaluated OML wetted
// area + material density, combined with every placed HardwareItem (honoring
// Symmetric doubling and FuelFraction), inertia tensor via parallel-axis theorem,
// and a 5-point CG Travel ("Potato") Envelope at FuelFraction = 0, 0.25, 0.5, 0.75, 1.0.
func ComputeBuiltUpMass(m *model.AircraftModel, layout *HardwareLayout, matID string) BuiltUpMassReport {
	mat, ok := materials.Lookup(matID)
	if !ok {
		cls := ""
		if m != nil {
			cls = m.Meta.Classification
		}
		mat = materials.DefaultForComponent("fuselage", cls)
	}
	if mat.DensityKgM3 <= 0 {
		mat.DensityKgM3 = 2780.0
	}

	// Equivalent structural gauge (skin + frames/spars/ribs) scales with limit load factor.
	nLimit := 3.8
	if m != nil && m.Structure.NLimitPos > 1.0 {
		nLimit = m.Structure.NLimitPos
	}
	eqThickM := 0.0045 + 0.00075*nLimit // ~6.4 mm airliner, ~7.4 mm GA, ~11.2 mm 9g fighter

	var structElements []massElement
	var totalWetArea float64
	var airframeMass float64

	if m != nil {
		evalFuses := make([]*component.EvaluatedFuselage, 0, len(m.Geometry.Fuselages))
		for i, f := range m.Geometry.Fuselages {
			ef, err := component.EvaluateFuselage(f, 20)
			if err != nil || ef.WetArea <= 0 {
				continue
			}
			wetArea := ef.WetArea
			role := strings.ToLower(strings.TrimSpace(f.Role))
			isSecondary := i > 0 || (role != "" && role != "fuselage")
			if isSecondary && len(evalFuses) > 0 {
				wetArea = exposedFuselageWetArea(ef, evalFuses) * 1.05
			}
			evalFuses = append(evalFuses, ef)
			totalWetArea += wetArea
			fusThickM := eqThickM
			if tMM := f.EffectiveWallThicknessMM(); tMM > 0 {
				fusThickM = math.Max(0.0005, math.Min(tMM/1000.0, 0.25))
			}
			mass := wetArea * fusThickM * mat.DensityKgM3
			airframeMass += mass
			bb := ef.BRep.BBox
			c := math3d.Vec3{
				X: 0.5 * (bb.Min.X + bb.Max.X),
				Y: 0.5 * (bb.Min.Y + bb.Max.Y),
				Z: 0.5 * (bb.Min.Z + bb.Max.Z),
			}
			structElements = append(structElements, massElement{
				massKg: mass,
				cg:     c,
				lx:     math.Max(bb.Max.X-bb.Min.X, 0.2),
				ly:     math.Max(bb.Max.Y-bb.Min.Y, 0.2),
				lz:     math.Max(bb.Max.Z-bb.Min.Z, 0.2),
			})
		}
		for _, w := range m.Geometry.Wings {
			ew, err := component.EvaluateWing(w, 21)
			if err != nil || ew.Metrics.WetArea <= 0 {
				continue
			}
			totalWetArea += ew.Metrics.WetArea
			// Wings carry bending spars, slightly higher areal gauge than fuselage skin
			wingThickM := eqThickM * 1.15
			if tMM := w.EffectiveSkinThicknessMM(); tMM > 0 {
				wingThickM = math.Max(0.0005, math.Min(tMM/1000.0, 0.25)) * 1.15
			}
			mass := ew.Metrics.WetArea * wingThickM * mat.DensityKgM3
			airframeMass += mass
			bb := ew.BRep.BBox
			c := math3d.Vec3{
				X: 0.5 * (bb.Min.X + bb.Max.X),
				Y: 0.0,
				Z: 0.5 * (bb.Min.Z + bb.Max.Z),
			}
			if !w.Symmetric {
				c.Y = 0.5 * (bb.Min.Y + bb.Max.Y)
			}
			structElements = append(structElements, massElement{
				massKg: mass,
				cg:     c,
				lx:     math.Max(bb.Max.X-bb.Min.X, 0.2),
				ly:     math.Max(ew.Metrics.Span, 0.2),
				lz:     math.Max(bb.Max.Z-bb.Min.Z, 0.1),
			})
		}
	}

	// Fallback if model has no evaluatable geometry
	if airframeMass <= 0 && m != nil && len(m.MassItems) > 0 {
		for _, mi := range m.MassItems {
			airframeMass += mi.MassKg * 0.45
			structElements = append(structElements, massElement{
				massKg: mi.MassKg * 0.45,
				cg:     mi.CGCAD,
				lx:     2.0, ly: 2.0, lz: 1.0,
			})
		}
	}

	evalAtFuel := func(fuelOverride float64) (hwDry, fuelKg, totalKg float64, cg math3d.Vec3, ixx, iyy, izz, ixz float64) {
		elems := make([]massElement, 0, len(structElements)+16)
		elems = append(elems, structElements...)

		if layout != nil {
			for _, it := range layout.Items {
				centers := it.InstanceCenters()
				ff := fuelOverride
				if !isFinite(ff) || ff < 0 {
					ff = it.FuelFraction
				}
				if !isFinite(ff) || ff < 0 {
					ff = 0
				} else if ff > 1 {
					ff = 1
				}
				dryMass := sanitizeNonNeg(it.DryMassKg)
				fuelCap := sanitizeNonNeg(it.FuelCapacityKg)
				lx := math.Max(sanitizeNonNeg(it.LengthM), 0.05)
				ly := math.Max(sanitizeNonNeg(it.WidthM), 0.05)
				lz := math.Max(sanitizeNonNeg(it.HeightM), 0.05)
				if it.RotationDeg.X != 0 || it.RotationDeg.Y != 0 || it.RotationDeg.Z != 0 {
					if bbs := it.RotatedAABB(); len(bbs) > 0 {
						lx = math.Max(bbs[0].Max.X-bbs[0].Min.X, 0.05)
						ly = math.Max(bbs[0].Max.Y-bbs[0].Min.Y, 0.05)
						lz = math.Max(bbs[0].Max.Z-bbs[0].Min.Z, 0.05)
					}
				}
				for _, c := range centers {
					if !isFinite(c.X) || !isFinite(c.Y) || !isFinite(c.Z) {
						continue
					}
					hwDry += dryMass
					fMass := fuelCap * ff
					fuelKg += fMass
					mTot := dryMass + fMass
					if mTot > 0 {
						elems = append(elems, massElement{
							massKg: mTot,
							cg:     c,
							lx:     lx,
							ly:     ly,
							lz:     lz,
						})
					}
				}
			}
		}

		totalKg = 0
		for _, e := range elems {
			totalKg += e.massKg
		}
		if !isFinite(totalKg) || totalKg <= 1e-9 {
			return
		}
		var sumPos math3d.Vec3
		for _, e := range elems {
			sumPos = sumPos.Add(e.cg.Scale(e.massKg))
		}
		cg = sumPos.Scale(1.0 / totalKg)

		// Parallel-axis theorem in Body/CAD frame:
		// Ixx = sum(Ixx_local + m*(dy^2 + dz^2))
		// Iyy = sum(Iyy_local + m*(dx^2 + dz^2))
		// Izz = sum(Izz_local + m*(dx^2 + dy^2))
		// Ixz = sum(m * dx * dz)  (product of inertia in X-Z plane)
		for _, e := range elems {
			dx := e.cg.X - cg.X
			dy := e.cg.Y - cg.Y
			dz := e.cg.Z - cg.Z
			ixxLocal := (e.massKg / 12.0) * (e.ly*e.ly + e.lz*e.lz)
			iyyLocal := (e.massKg / 12.0) * (e.lx*e.lx + e.lz*e.lz)
			izzLocal := (e.massKg / 12.0) * (e.lx*e.lx + e.ly*e.ly)
			ixx += ixxLocal + e.massKg*(dy*dy+dz*dz)
			iyy += iyyLocal + e.massKg*(dx*dx+dz*dz)
			izz += izzLocal + e.massKg*(dx*dx+dy*dy)
			ixz += e.massKg * dx * dz
		}
		return
	}

	// Evaluate nominal state using current layout fuel fractions
	nominalFrac := -1.0
	if layout != nil && layout.FuelFraction >= 0 && layout.FuelFraction <= 1.0 {
		nominalFrac = layout.FuelFraction
	}
	hwDry, fuelKg, totalKg, cg, ixx, iyy, izz, ixz := evalAtFuel(nominalFrac)

	// 5-point CG Travel ("Potato") Envelope at FuelFraction = 0.0, 0.25, 0.50, 0.75, 1.0
	fracs := [5]float64{0.0, 0.25, 0.50, 0.75, 1.0}
	envelope := make([]CGEnvelopePoint, 5)
	fwdX := math.Inf(1)
	aftX := math.Inf(-1)
	for i, ff := range fracs {
		_, _, mTot, ptCG, _, _, _, _ := evalAtFuel(ff)
		envelope[i] = CGEnvelopePoint{
			FuelFraction: ff,
			TotalMassKg:  mTot,
			CG:           ptCG,
		}
		if ptCG.X < fwdX {
			fwdX = ptCG.X
		}
		if ptCG.X > aftX {
			aftX = ptCG.X
		}
	}
	if math.IsInf(fwdX, 1) {
		fwdX, aftX = 0, 0
	}

	return BuiltUpMassReport{
		MaterialID:          mat.ID,
		MaterialDensityKgM3: mat.DensityKgM3,
		WettedAreaM2:        totalWetArea,
		AirframeStructKg:    airframeMass,
		HardwareDryKg:       hwDry,
		FuelMassKg:          fuelKg,
		OEWKg:               airframeMass + hwDry,
		TotalMassKg:         totalKg,
		CG:                  cg,
		Ixx:                 ixx,
		Iyy:                 iyy,
		Izz:                 izz,
		Ixz:                 ixz,
		PotatoEnvelope:      envelope,
		CGShiftM:            aftX - fwdX,
		ForwardCGX:          fwdX,
		AftCGX:              aftX,
	}
}

// CoupledAeroPropDeltas summarizes aerodynamic, propulsive, stealth/RCS, and
// radome-aperture coupling deltas produced by the current hardware packaging.
type CoupledAeroPropDeltas struct {
	Mach                 float64  `json:"mach"`
	DeltaCD0             float64  `json:"delta_cd0"`
	DeltaCDWave          float64  `json:"delta_cd_wave"`
	DeltaRCSdB           float64  `json:"delta_rcs_db"`
	DeltaCmThrust        float64  `json:"delta_cm_thrust"`
	TotalThrustSLkN      float64  `json:"total_thrust_sl_kn"`
	InstalledTWR         float64  `json:"installed_twr"`
	RadomeMaxTRM         int      `json:"radome_max_trm"`
	InletRecoveryEta     float64  `json:"inlet_recovery_eta"`
	InstalledThrustScale float64  `json:"installed_thrust_scale"`
	TSFCFactor           float64  `json:"tsfc_factor"`
	PlumbingSummary      []string `json:"plumbing_summary,omitempty"`
	Summary              []string `json:"summary"`
}

// ComputeCoupledDeltas computes coupled drag, transonic external-store wave drag,
// RCS penalties, thrust-line pitching moment, installed T/W, and nose radome TRM capacity.
func ComputeCoupledDeltas(m *model.AircraftModel, layout *HardwareLayout, mach float64) CoupledAeroPropDeltas {
	if !isFinite(mach) || mach < 0 {
		mach = 0
	}
	sRef := 25.0
	cRef := 3.0
	mrc := math3d.Vec3{}
	if m != nil {
		if m.Ref.SRef > 0.1 {
			sRef = m.Ref.SRef
		}
		if m.Ref.CRef > 0.1 {
			cRef = m.Ref.CRef
		}
		mrc = m.Ref.MRCCAD
	}

	massRep := ComputeBuiltUpMass(m, layout, "")
	if massRep.TotalMassKg > 1.0 && mrc.NormSq() == 0 {
		mrc = massRep.CG
	}

	var deltaCD0 float64
	var extFrontalArea float64
	var deltaRCS float64
	var totalThrustKN float64
	var thrustPitchMomentNm float64
	extStoreCount := 0

	if layout != nil {
		for _, it := range layout.Items {
			cnt := float64(it.InstanceCount())

			// Parasitic drag increment from external stores, inlets (spillage), and nozzles (boattail)
			if it.DragAreaM2 > 0 {
				scale := 1.0
				if it.Category == CategoryInletNozzle && mach > 0.85 {
					// Supersonic spillage & boattail drag rise
					scale = 1.0 + 0.35*math.Min(mach-0.85, 1.2)
				}
				deltaCD0 += (it.DragAreaM2 * cnt * scale) / sRef
			}

			// External store cross-sectional area for transonic area-rule wave drag
			if it.Mount == MountExternal {
				extStoreCount += it.InstanceCount()
				area := (math.Pi * 0.25) * it.WidthM * it.HeightM
				extFrontalArea += area * cnt
			}

			// RCS penalty from inlet cavities, non-stealth nozzles, and external stores
			if it.RCSBoostDBsm > 0 {
				deltaRCS += it.RCSBoostDBsm * cnt
			}

			// Propulsion thrust and vertical thrust-line pitching moment
			if it.ThrustSLkN > 0 {
				tN := it.ThrustSLkN * 1000.0 * cnt
				totalThrustKN += it.ThrustSLkN * cnt
				// In CAD (+Z up): thrust below CG (z < z_ref) produces nose-up (+Cm) moment
				dz := mrc.Z - it.PositionCAD.Z
				thrustPitchMomentNm += tN * dz
			}
		}
	}

	// Transonic / supersonic area-rule wave drag penalty for external stores
	var deltaCDWave float64
	if extFrontalArea > 0 && mach > 0.72 {
		// Smooth transonic drag-rise bell peaking near Mach 1.05-1.20, tapering slowly in supersonic
		var kWave float64
		if mach <= 1.10 {
			u := (mach - 0.72) / (1.10 - 0.72)
			kWave = 0.55 * u * u * (3.0 - 2.0*u)
		} else {
			kWave = 0.55 / math.Sqrt(1.0+0.6*(mach-1.10))
		}
		deltaCDWave = kWave * (extFrontalArea / sRef)
	}

	plumbing := ComputePropulsionPlumbing(m, layout, mach)
	if plumbing.AirBreathingCount > 0 {
		totalThrustKN *= plumbing.InstalledThrustScale
		thrustPitchMomentNm *= plumbing.InstalledThrustScale
	}

	// Thrust-line pitching moment coefficient at reference sea-level dynamic pressure
	vRef := math.Max(mach*340.294, 80.0)
	qRef := 0.5 * 1.225 * vRef * vRef
	deltaCmThrust := thrustPitchMomentNm / (qRef * sRef * cRef)

	// Installed Sea-Level Static Thrust-to-Weight Ratio
	var twr float64
	if massRep.TotalMassKg > 1.0 {
		twr = (totalThrustKN * 1000.0) / (massRep.TotalMassKg * 9.80665)
	}

	// Radome max AESA T/R module count from nose fuselage cross-section diameter (~12% station)
	radomeTRM := estimateRadomeMaxTRM(m)

	summary := []string{
		fmt.Sprintf("Installed Thrust: %.1f kN SL (T/W = %.2f at %.0f kg)", totalThrustKN, twr, massRep.TotalMassKg),
		fmt.Sprintf("Drag Deltas (M=%.2f): dCD0 = +%.5f, dCD_wave = +%.5f (%d ext stores)", mach, deltaCD0, deltaCDWave, extStoreCount),
		fmt.Sprintf("Signature & Trim: dRCS = +%.1f dB, dCm_thrust = %+.5f", deltaRCS, deltaCmThrust),
		fmt.Sprintf("Nose Radome Capacity: ~%d X-band AESA T/R modules", radomeTRM),
	}
	if plumbing.AirBreathingCount > 0 {
		summary = append(summary, fmt.Sprintf(
			"Inlet Breathing: eta_R=%.3f, ThrustScale=%.3f, TSFC=%.3fx",
			plumbing.InletRecoveryEta,
			plumbing.InstalledThrustScale,
			plumbing.TSFCFactor,
		))
	}

	return CoupledAeroPropDeltas{
		Mach:                 mach,
		DeltaCD0:             deltaCD0,
		DeltaCDWave:          deltaCDWave,
		DeltaRCSdB:           deltaRCS,
		DeltaCmThrust:        deltaCmThrust,
		TotalThrustSLkN:      totalThrustKN,
		InstalledTWR:         twr,
		RadomeMaxTRM:         radomeTRM,
		InletRecoveryEta:     plumbing.InletRecoveryEta,
		InstalledThrustScale: plumbing.InstalledThrustScale,
		TSFCFactor:           plumbing.TSFCFactor,
		PlumbingSummary:      plumbing.Summary,
		Summary:              summary,
	}
}

func estimateRadomeMaxTRM(m *model.AircraftModel) int {
	f, x0, _, fLen, ok := primaryFuselageBounds(m)
	if !ok || fLen < 1.0 {
		return 0
	}
	ev := evalFuselageAt(f, x0+0.12*fLen)
	if !ev.valid {
		return 0
	}
	// Effective circular antenna aperture fits inside 75% of local nose min(W, H)
	dia := 0.75 * 2.0 * math.Min(ev.halfW, ev.halfH)
	if dia <= 0.15 {
		return 0
	}
	apertureArea := math.Pi * 0.25 * dia * dia
	// X-band (~10 GHz) half-wavelength triangular lattice pitch ~0.0175 m -> ~3200 TRMs/m^2
	trm := int(math.Round(apertureArea * 3200.0))
	if trm > 4000 {
		trm = 4000
	}
	return trm
}

// exposedFuselageWetArea integrates only the portion of ef's surface quads whose
// centroids lie outside all earlier evaluated fuselage envelopes.
func exposedFuselageWetArea(ef *component.EvaluatedFuselage, earlier []*component.EvaluatedFuselage) float64 {
	if ef == nil || len(ef.Rings) < 2 {
		return 0
	}
	if len(earlier) == 0 {
		return ef.WetArea
	}
	var exposed float64
	for i := 1; i < len(ef.Rings); i++ {
		r0, r1 := ef.Rings[i-1], ef.Rings[i]
		nSeg := len(r0.Ring3D) - 1
		if nSeg <= 0 || len(r1.Ring3D) != len(r0.Ring3D) {
			continue
		}
		for j := 0; j < nSeg; j++ {
			p00, p01 := r0.Ring3D[j], r0.Ring3D[j+1]
			p10, p11 := r1.Ring3D[j], r1.Ring3D[j+1]
			c := math3d.Vec3{
				X: 0.25 * (p00.X + p01.X + p10.X + p11.X),
				Y: 0.25 * (p00.Y + p01.Y + p10.Y + p11.Y),
				Z: 0.25 * (p00.Z + p01.Z + p10.Z + p11.Z),
			}
			buried := false
			for _, prev := range earlier {
				if pointInsideEvaluatedFuselage(prev, c) {
					buried = true
					break
				}
			}
			if !buried {
				e1 := p10.Sub(p00)
				e2 := p01.Sub(p00)
				e3 := p11.Sub(p10)
				e4 := p01.Sub(p11)
				exposed += 0.5*e1.Cross(e2).Norm() + 0.5*e3.Cross(e4).Norm()
			}
		}
	}
	return exposed
}

func pointInsideEvaluatedFuselage(prev *component.EvaluatedFuselage, pt math3d.Vec3) bool {
	if prev == nil || len(prev.Rings) < 2 {
		return false
	}
	ox := prev.Spec.OriginCAD.X
	xMin := ox + prev.Rings[0].StationX
	xMax := ox + prev.Rings[len(prev.Rings)-1].StationX
	if pt.X < xMin-1e-6 || pt.X > xMax+1e-6 {
		return false
	}
	idx := 0
	for k := 0; k < len(prev.Rings)-1; k++ {
		x0 := ox + prev.Rings[k].StationX
		x1 := ox + prev.Rings[k+1].StationX
		if pt.X >= x0-1e-9 && pt.X <= x1+1e-9 {
			idx = k
			break
		}
	}
	r0, r1 := prev.Rings[idx], prev.Rings[idx+1]
	if len(r0.Ring3D) < 3 || len(r0.Ring3D) != len(r1.Ring3D) {
		return false
	}
	dx := r1.StationX - r0.StationX
	t := 0.0
	if math.Abs(dx) > 1e-9 {
		t = (pt.X - (ox + r0.StationX)) / dx
		if t < 0 {
			t = 0
		} else if t > 1 {
			t = 1
		}
	}
	n := len(r0.Ring3D)
	inside := false
	for j := 0; j < n; j++ {
		k := (j + 1) % n
		y0 := r0.Ring3D[j].Y + t*(r1.Ring3D[j].Y-r0.Ring3D[j].Y)
		z0 := r0.Ring3D[j].Z + t*(r1.Ring3D[j].Z-r0.Ring3D[j].Z)
		y1 := r0.Ring3D[k].Y + t*(r1.Ring3D[k].Y-r0.Ring3D[k].Y)
		z1 := r0.Ring3D[k].Z + t*(r1.Ring3D[k].Z-r0.Ring3D[k].Z)
		if (z0 > pt.Z) != (z1 > pt.Z) {
			yCross := y0 + (pt.Z-z0)*(y1-y0)/(z1-z0)
			if pt.Y < yCross {
				inside = !inside
			}
		}
	}
	return inside
}
