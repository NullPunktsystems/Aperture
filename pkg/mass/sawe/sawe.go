// Package sawe implements SAWE RP7 (Weight Control Targets), SAWE RP8
// (Hierarchical Group Weight Statement & Maturity Uncertainty), SAWE RP A-13
// (Physical 3-Point Scale Weighing Reconciliation), and Operational BOW/ZFW/MTOW/MLW
// CG Envelope generation for Aperture aircraft models.
package sawe

import (
	"errors"
	"fmt"
	"math"
	"sort"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// MaturityTag classifies the engineering pedigree and 1-sigma mass uncertainty
// of a weight-statement line item per SAWE RP7/RP8.
type MaturityTag string

const (
	MaturityConceptual       MaturityTag = "conceptual"        // +-12.0%
	MaturityParametric       MaturityTag = "parametric"        // +-7.0%
	MaturityAnalyticalCAD    MaturityTag = "analytical_cad"    // +-3.0%
	MaturityVendorGuaranteed MaturityTag = "vendor_guaranteed" // +-1.5%
	MaturityWeighed          MaturityTag = "weighed"           // +-0.25%
)

// DefaultRelSigma returns the standard 1-sigma fractional mass uncertainty for tag.
func (t MaturityTag) DefaultRelSigma() float64 {
	switch t {
	case MaturityWeighed:
		return 0.0025
	case MaturityVendorGuaranteed:
		return 0.015
	case MaturityAnalyticalCAD:
		return 0.030
	case MaturityParametric:
		return 0.070
	default:
		return 0.120
	}
}

// Group identifies a canonical SAWE RP8 Group Weight Statement bucket.
type Group string

const (
	GroupWing          Group = "wing"
	GroupEmpennage     Group = "empennage"
	GroupFuselage      Group = "fuselage"
	GroupAlightingGear Group = "alighting_gear"
	GroupPropulsion    Group = "propulsion"
	GroupSystems       Group = "systems"
	GroupUsefulLoad    Group = "useful_load"
)

// Item represents a single traceable entry in the SAWE RP8 weight ledger.
type Item struct {
	ID       string      `json:"id"`
	Name     string      `json:"name"`
	Group    Group       `json:"group"`
	MassKg   float64     `json:"mass_kg"`
	CGCAD    math3d.Vec3 `json:"cg_cad"`
	Maturity MaturityTag `json:"maturity"`
	SigmaKg  float64     `json:"sigma_kg"`
	TargetKg float64     `json:"target_kg,omitempty"`
}

// GroupSummary aggregates mass, CG, uncertainty, and target margin for one SAWE group.
type GroupSummary struct {
	Group    Group       `json:"group"`
	MassKg   float64     `json:"mass_kg"`
	TargetKg float64     `json:"target_kg"`
	MarginKg float64     `json:"margin_kg"` // Target - Actual (>=0 under budget)
	SigmaKg  float64     `json:"sigma_kg"`
	CGCAD    math3d.Vec3 `json:"cg_cad"`
	PctOfBOW float64     `json:"pct_of_bow"`
}

// Ledger holds the complete SAWE RP7/RP8 Group Weight Statement, 3D parallel-axis
// inertia tensor, maturity breakdown, and target margin rollups.
type Ledger struct {
	AircraftName       string                   `json:"aircraft_name"`
	Items              []Item                   `json:"items"`
	Groups             []GroupSummary           `json:"groups"`
	BOWKg              float64                  `json:"bow_kg"`
	UsefulLoadKg       float64                  `json:"useful_load_kg"`
	TotalMassKg        float64                  `json:"total_mass_kg"`
	TotalSigmaKg       float64                  `json:"total_sigma_kg"` // RSS uncertainty
	CGCAD              math3d.Vec3              `json:"cg_cad"`
	IxxKgM2            float64                  `json:"ixx_kg_m2"`
	IyyKgM2            float64                  `json:"iyy_kg_m2"`
	IzzKgM2            float64                  `json:"izz_kg_m2"`
	IxzKgM2            float64                  `json:"ixz_kg_m2"`
	MaturityBreakdown  map[MaturityTag]float64  `json:"maturity_breakdown_pct"`
	TargetBOWKg        float64                  `json:"target_bow_kg"`
	BOWMarginKg        float64                  `json:"bow_margin_kg"`
}

// EnvelopePoint is one operational loading state (BOW, ZFW, MTOW, MLW, or burn step).
type EnvelopePoint struct {
	Label   string      `json:"label"`
	MassKg  float64     `json:"mass_kg"`
	CGCAD   math3d.Vec3 `json:"cg_cad"`
	CGPctMAC float64    `json:"cg_pct_mac"`
}

// OperationalEnvelope captures BOW, ZFW, MTOW, MLW, fuel-burn CG trajectory,
// and forward/aft CG excursion bounds.
type OperationalEnvelope struct {
	BOW          EnvelopePoint   `json:"bow"`
	ZFW          EnvelopePoint   `json:"zfw"`
	MTOW         EnvelopePoint   `json:"mtow"`
	MLW          EnvelopePoint   `json:"mlw"`
	FuelBurnPath []EnvelopePoint `json:"fuel_burn_path"`
	FwdLimitXM   float64         `json:"fwd_limit_x_m"`
	AftLimitXM   float64         `json:"aft_limit_x_m"`
	CGTravelM    float64         `json:"cg_travel_m"`
	CGTravelMAC  float64         `json:"cg_travel_pct_mac"`
}

// WeighingReconciliation captures a SAWE RP A-13 3-point physical scale weighing check.
type WeighingReconciliation struct {
	MeasuredMassKg  float64     `json:"measured_mass_kg"`
	PredictedBOWKg  float64     `json:"predicted_bow_kg"`
	DeltaMassKg     float64     `json:"delta_mass_kg"`
	DeltaMassPct    float64     `json:"delta_mass_pct"`
	MeasuredCGCAD   math3d.Vec3 `json:"measured_cg_cad"`
	DeltaCGXM       float64     `json:"delta_cg_x_m"`
	DeltaCGYM       float64     `json:"delta_cg_y_m"`
	WithinTolerance bool        `json:"within_tolerance"`
}

// BuildFromAircraft constructs a SAWE RP7/RP8 Group Weight Statement directly
// from an AircraftModel and optional HardwareLayout.
func BuildFromAircraft(m *model.AircraftModel, hw *hardware.HardwareLayout) (*Ledger, error) {
	if m == nil {
		return nil, errors.New("sawe: nil aircraft model")
	}
	items := make([]Item, 0, 32)

	// 1. Structural Wing & Empennage groups derived from planform geometry.
	for _, w := range m.Geometry.Wings {
		if len(w.Sections) < 2 {
			continue
		}
		area := estimateWingArea(w)
		mult := 1.0
		if w.RadialCount > 1 {
			mult = float64(w.RadialCount)
		} else if w.Symmetric {
			mult = 2.0
		}
		area *= mult
		grp := GroupEmpennage
		arealDensity := 22.0 // kg/m^2 structural tail box
		if w.Role == "main_wing" {
			grp = GroupWing
			arealDensity = 34.0 // kg/m^2 primary carry-through wingbox
		}
		if tMM := w.EffectiveSkinThicknessMM(); tMM > 0 {
			arealDensity = 2.04 * (tMM / 1000.0) * 2780.0
		} else if area < 2.0 {
			arealDensity = 1.6 // light UAV/rocket composite shell
		}
		massKg := area * arealDensity
		if massKg <= 0 || math.IsNaN(massKg) || math.IsInf(massKg, 0) {
			continue
		}
		cg := estimateWingCG(w)
		items = append(items, Item{
			ID:       "struct_" + w.ID,
			Name:     w.Name + " Primary Structure",
			Group:    grp,
			MassKg:   massKg,
			CGCAD:    cg,
			Maturity: MaturityAnalyticalCAD,
			TargetKg: massKg * 1.02,
		})
	}

	// 2. Structural Fuselage group from lofted fuselage shell volume/wetted area.
	for _, f := range m.Geometry.Fuselages {
		if len(f.Sections) < 2 {
			continue
		}
		x0 := f.OriginCAD.X + f.Sections[0].StationX
		x1 := f.OriginCAD.X + f.Sections[len(f.Sections)-1].StationX
		length := math.Abs(x1 - x0)
		maxPerim := 0.0
		for _, s := range f.Sections {
			p := math.Pi * 0.5 * (s.Width + s.Height)
			if p > maxPerim {
				maxPerim = p
			}
		}
		wet := math.Max(0.05, 0.72*length*maxPerim)
		if f.Symmetric && math.Abs(f.OriginCAD.Y) > 1e-4 {
			wet *= 2.0
		}
		arealDensity := 24.0
		if tMM := f.EffectiveWallThicknessMM(); tMM > 0 {
			arealDensity = (tMM / 1000.0) * 2780.0
		} else if wet < 3.0 {
			arealDensity = 1.4 // light UAV/rocket fuselage shell
		}
		massKg := wet * arealDensity
		if massKg <= 0 || math.IsNaN(massKg) || math.IsInf(massKg, 0) {
			continue
		}
		cgY := f.OriginCAD.Y
		if f.Symmetric && math.Abs(cgY) > 1e-4 {
			cgY = 0
		}
		cg := math3d.Vec3{X: 0.5 * (x0 + x1), Y: cgY, Z: f.OriginCAD.Z}
		items = append(items, Item{
			ID:       "struct_" + f.ID,
			Name:     f.Name + " Fuselage Shell & Frames",
			Group:    GroupFuselage,
			MassKg:   massKg,
			CGCAD:    cg,
			Maturity: MaturityAnalyticalCAD,
			TargetKg: massKg * 1.03,
		})
	}

	// 3. Installed Hardware items (Propulsion, Alighting Gear, Systems, Useful Load).
	if hw != nil {
		for _, it := range hw.Items {
			centers := it.InstanceCenters()
			n := float64(len(centers))
			if n == 0 {
				n = 1
				centers = []math3d.Vec3{it.PositionCAD}
			}
			var cg math3d.Vec3
			for _, c := range centers {
				cg = cg.Add(c)
			}
			cg = cg.Scale(1.0 / n)

			grp := GroupSystems
			mat := MaturityVendorGuaranteed
			switch it.Category {
			case hardware.CategoryEngine, hardware.CategoryInletNozzle:
				grp = GroupPropulsion
			case hardware.CategoryGear:
				grp = GroupAlightingGear
			case hardware.CategoryWeapons:
				grp = GroupUsefulLoad
			case hardware.CategoryFuel:
				grp = GroupSystems
			}
			dryKg := math.Max(0.05, it.DryMassKg*n)
			items = append(items, Item{
				ID:       it.ID,
				Name:     it.Name,
				Group:    grp,
				MassKg:   dryKg,
				CGCAD:    cg,
				Maturity: mat,
				TargetKg: dryKg * 1.01,
			})
			if it.FuelCapacityKg > 0 {
				fuelKg := it.FuelCapacityKg * n * math.Max(0, math.Min(1, hw.FuelFraction))
				if fuelKg > 0 {
					items = append(items, Item{
						ID:       it.ID + "_fuel",
						Name:     it.Name + " Usable Fuel",
						Group:    GroupUsefulLoad,
						MassKg:   fuelKg,
						CGCAD:    cg,
						Maturity: MaturityWeighed,
						TargetKg: fuelKg,
					})
				}
			}
		}
	}

	// 4. Discrete Mass Items & 3D Stores (when not already covered by built-up defaults).
	for _, st := range m.Geometry.Stores {
		if st.MassKg <= 0 || math.IsNaN(st.MassKg) || math.IsInf(st.MassKg, 0) || !st.MountCAD.IsFinite() {
			continue
		}
		mult := 1.0
		cg := st.MountCAD
		if st.Symmetric && math.Abs(st.MountCAD.Y) > 1e-4 {
			mult = 2.0
			cg.Y = 0
		}
		items = append(items, Item{
			ID:       "store_" + st.ID,
			Name:     st.Name,
			Group:    GroupUsefulLoad,
			MassKg:   st.MassKg * mult,
			CGCAD:    cg,
			Maturity: MaturityVendorGuaranteed,
			TargetKg: st.MassKg * mult,
		})
	}
	for _, ps := range m.Propulsion {
		if ps.PropMassKg <= 0 || math.IsNaN(ps.PropMassKg) || math.IsInf(ps.PropMassKg, 0) {
			continue
		}
		cnt := ps.Count
		if cnt <= 0 {
			cnt = 1
		}
		pos := ps.ThrustPointCAD
		if !pos.IsFinite() {
			pos = math3d.Vec3{}
		}
		frac := 0.15
		if ps.IsSolid {
			frac = 0.18
		}
		dryKg := math.Max(0.05, ps.PropMassKg*frac) * float64(cnt)
		items = append(items, Item{
			ID:       ps.ID + "_dry",
			Name:     ps.Name + " Motor Casing",
			Group:    GroupPropulsion,
			MassKg:   dryKg,
			CGCAD:    pos,
			Maturity: MaturityVendorGuaranteed,
			TargetKg: dryKg,
		})
		propKg := ps.PropMassKg * float64(cnt)
		items = append(items, Item{
			ID:       ps.ID + "_prop",
			Name:     ps.Name + " Propellant",
			Group:    GroupUsefulLoad,
			MassKg:   propKg,
			CGCAD:    pos,
			Maturity: MaturityWeighed,
			TargetKg: propKg,
		})
	}

	return EvaluateLedger(m.Meta.Name, items)
}

// EvaluateLedger computes exact group totals, RSS uncertainty, 3D parallel-axis
// inertia tensor, maturity breakdown, and SAWE RP7 target margins.
func EvaluateLedger(aircraftName string, items []Item) (*Ledger, error) {
	if len(items) == 0 {
		return nil, errors.New("sawe: empty weight ledger")
	}
	out := &Ledger{
		AircraftName:      aircraftName,
		Items:             make([]Item, len(items)),
		MaturityBreakdown: map[MaturityTag]float64{},
	}

	grpMap := map[Group]*GroupSummary{}
	grpVar := map[Group]float64{}
	grpMom := map[Group]math3d.Vec3{}

	var totalMass, bowMass, usefulMass, targetBOW, totalVar float64
	var totalMom math3d.Vec3
	matMass := map[MaturityTag]float64{}

	for i, it := range items {
		if it.MassKg < 0 || math.IsNaN(it.MassKg) || math.IsInf(it.MassKg, 0) {
			return nil, fmt.Errorf("sawe: invalid mass on item %q", it.ID)
		}
		if it.Maturity == "" {
			it.Maturity = MaturityParametric
		}
		if it.SigmaKg <= 0 {
			it.SigmaKg = it.MassKg * it.Maturity.DefaultRelSigma()
		}
		if it.TargetKg <= 0 {
			it.TargetKg = it.MassKg
		}
		out.Items[i] = it

		totalMass += it.MassKg
		totalMom = totalMom.Add(it.CGCAD.Scale(it.MassKg))
		totalVar += it.SigmaKg * it.SigmaKg
		matMass[it.Maturity] += it.MassKg

		if it.Group == GroupUsefulLoad {
			usefulMass += it.MassKg
		} else {
			bowMass += it.MassKg
			targetBOW += it.TargetKg
		}

		gs, ok := grpMap[it.Group]
		if !ok {
			gs = &GroupSummary{Group: it.Group}
			grpMap[it.Group] = gs
		}
		gs.MassKg += it.MassKg
		gs.TargetKg += it.TargetKg
		grpVar[it.Group] += it.SigmaKg * it.SigmaKg
		grpMom[it.Group] = grpMom[it.Group].Add(it.CGCAD.Scale(it.MassKg))
	}

	if totalMass <= 0 {
		return nil, errors.New("sawe: total mass must be positive")
	}
	cg := totalMom.Scale(1.0 / totalMass)
	out.BOWKg = bowMass
	out.UsefulLoadKg = usefulMass
	out.TotalMassKg = totalMass
	out.TotalSigmaKg = math.Sqrt(totalVar)
	out.CGCAD = cg
	out.TargetBOWKg = targetBOW
	out.BOWMarginKg = targetBOW - bowMass

	// Exact parallel-axis 3x3 inertia tensor composition about combined CG.
	for _, it := range out.Items {
		r := it.CGCAD.Sub(cg)
		out.IxxKgM2 += it.MassKg * (r.Y*r.Y + r.Z*r.Z)
		out.IyyKgM2 += it.MassKg * (r.X*r.X + r.Z*r.Z)
		out.IzzKgM2 += it.MassKg * (r.X*r.X + r.Y*r.Y)
		out.IxzKgM2 += it.MassKg * (r.X * r.Z)
	}

	for tag, m := range matMass {
		out.MaturityBreakdown[tag] = (m / totalMass) * 100.0
	}

	order := []Group{
		GroupWing, GroupEmpennage, GroupFuselage,
		GroupAlightingGear, GroupPropulsion, GroupSystems, GroupUsefulLoad,
	}
	for _, g := range order {
		gs, ok := grpMap[g]
		if !ok {
			continue
		}
		gs.MarginKg = gs.TargetKg - gs.MassKg
		gs.SigmaKg = math.Sqrt(grpVar[g])
		if gs.MassKg > 0 {
			gs.CGCAD = grpMom[g].Scale(1.0 / gs.MassKg)
		}
		if bowMass > 0 {
			gs.PctOfBOW = (gs.MassKg / bowMass) * 100.0
		}
		out.Groups = append(out.Groups, *gs)
	}
	sort.Slice(out.Groups, func(i, j int) bool { return out.Groups[i].Group < out.Groups[j].Group })
	return out, nil
}

// ComputeOperationalEnvelope computes BOW, ZFW, MTOW, MLW, and a 6-step fuel-burn
// CG trajectory along MAC.
func ComputeOperationalEnvelope(
	ledger *Ledger,
	maxFuelKg, maxPayloadKg float64,
	fuelCG, payloadCG math3d.Vec3,
	leMACX, macM float64,
) (OperationalEnvelope, error) {
	if ledger == nil || ledger.BOWKg <= 0 {
		return OperationalEnvelope{}, errors.New("sawe: valid ledger with positive BOW required")
	}
	if macM <= 0 {
		macM = 2.5
	}
	// Compute BOW CG excluding useful load.
	var bowMass float64
	var bowMom math3d.Vec3
	for _, it := range ledger.Items {
		if it.Group != GroupUsefulLoad {
			bowMass += it.MassKg
			bowMom = bowMom.Add(it.CGCAD.Scale(it.MassKg))
		}
	}
	bowCG := bowMom.Scale(1.0 / math.Max(bowMass, 1e-6))

	mkPt := func(label string, m float64, c math3d.Vec3) EnvelopePoint {
		return EnvelopePoint{
			Label:    label,
			MassKg:   m,
			CGCAD:    c,
			CGPctMAC: ((c.X - leMACX) / macM) * 100.0,
		}
	}

	combine := func(m1 float64, c1 math3d.Vec3, m2 float64, c2 math3d.Vec3) (float64, math3d.Vec3) {
		tot := m1 + m2
		if tot <= 0 {
			return 0, c1
		}
		return tot, c1.Scale(m1).Add(c2.Scale(m2)).Scale(1.0 / tot)
	}

	bowPt := mkPt("BOW", bowMass, bowCG)
	zfwM, zfwCG := combine(bowMass, bowCG, maxPayloadKg, payloadCG)
	zfwPt := mkPt("ZFW", zfwM, zfwCG)
	mtowM, mtowCG := combine(zfwM, zfwCG, maxFuelKg, fuelCG)
	mtowPt := mkPt("MTOW", mtowM, mtowCG)
	mlwM, mlwCG := combine(zfwM, zfwCG, 0.25*maxFuelKg, fuelCG)
	mlwPt := mkPt("MLW", mlwM, mlwCG)

	burn := make([]EnvelopePoint, 0, 6)
	minX, maxX := bowPt.CGCAD.X, bowPt.CGCAD.X
	updateBounds := func(x float64) {
		if x < minX {
			minX = x
		}
		if x > maxX {
			maxX = x
		}
	}
	updateBounds(zfwPt.CGCAD.X)
	updateBounds(mtowPt.CGCAD.X)
	updateBounds(mlwPt.CGCAD.X)
	for i := 0; i <= 5; i++ {
		frac := 1.0 - 0.2*float64(i)
		bm, bc := combine(zfwM, zfwCG, frac*maxFuelKg, fuelCG)
		pt := mkPt(fmt.Sprintf("Fuel %d%%", int(math.Round(frac*100))), bm, bc)
		burn = append(burn, pt)
		updateBounds(pt.CGCAD.X)
	}

	travel := maxX - minX
	return OperationalEnvelope{
		BOW:          bowPt,
		ZFW:          zfwPt,
		MTOW:         mtowPt,
		MLW:          mlwPt,
		FuelBurnPath: burn,
		FwdLimitXM:   minX,
		AftLimitXM:   maxX,
		CGTravelM:    travel,
		CGTravelMAC:  (travel / macM) * 100.0,
	}, nil
}

// ReconcileWeighing performs a SAWE RP A-13 physical 3-point scale weighing
// reconciliation (nose gear + left/right main gear load cells) against ledger BOW.
func ReconcileWeighing(
	ledger *Ledger,
	noseScaleKg, leftMainKg, rightMainKg float64,
	noseX, mainX, mainHalfTrackY float64,
	tolMassPct float64,
) (WeighingReconciliation, error) {
	if ledger == nil || ledger.BOWKg <= 0 {
		return WeighingReconciliation{}, errors.New("sawe: valid ledger required")
	}
	meas := noseScaleKg + leftMainKg + rightMainKg
	if meas <= 0 {
		return WeighingReconciliation{}, errors.New("sawe: total scale mass must be positive")
	}
	if tolMassPct <= 0 {
		tolMassPct = 2.0
	}
	cgX := (noseScaleKg*noseX + (leftMainKg+rightMainKg)*mainX) / meas
	cgY := (rightMainKg - leftMainKg) * mainHalfTrackY / meas
	measCG := math3d.Vec3{X: cgX, Y: cgY, Z: ledger.CGCAD.Z}

	deltaM := meas - ledger.BOWKg
	deltaPct := (deltaM / ledger.BOWKg) * 100.0
	return WeighingReconciliation{
		MeasuredMassKg:  meas,
		PredictedBOWKg:  ledger.BOWKg,
		DeltaMassKg:     deltaM,
		DeltaMassPct:    deltaPct,
		MeasuredCGCAD:   measCG,
		DeltaCGXM:       cgX - ledger.CGCAD.X,
		DeltaCGYM:       cgY - ledger.CGCAD.Y,
		WithinTolerance: math.Abs(deltaPct) <= tolMassPct,
	}, nil
}

func estimateWingArea(w model.WingSpec) float64 {
	area := 0.0
	for i := 1; i < len(w.Sections); i++ {
		dy := math.Abs(w.Sections[i].SpanY - w.Sections[i-1].SpanY)
		area += 0.5 * (w.Sections[i-1].Chord + w.Sections[i].Chord) * dy
	}
	return math.Max(area, 0.1)
}

func estimateWingCG(w model.WingSpec) math3d.Vec3 {
	if len(w.Sections) == 0 {
		return w.OriginCAD
	}
	root := w.Sections[0]
	tip := w.Sections[len(w.Sections)-1]
	yMean := 0.42 * (root.SpanY + tip.SpanY)
	if w.Symmetric {
		yMean = 0
	}
	xMean := w.OriginCAD.X + 0.42*root.Chord + 0.35*tip.SpanY*math.Tan(tip.SweepRad)
	return math3d.Vec3{X: xMean, Y: w.OriginCAD.Y + yMean, Z: w.OriginCAD.Z}
}
