package mass

import (
	"fmt"
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// RollupOptions configures unified additive mass, CG, SAWE RP-8A inertia,
// and CG-burn envelope computation.
type RollupOptions struct {
	OML                 OMLMassOptions     `json:"oml,omitempty"`
	PropulsionDryMassKg map[string]float64 `json:"propulsion_dry_mass_kg,omitempty"`
	FuelFraction        float64            `json:"fuel_fraction"` // < 0 uses hw.FuelFraction or 1.0
	FwdLimitMAC         float64            `json:"fwd_limit_mac,omitempty"`
	AftLimitMAC         float64            `json:"aft_limit_mac,omitempty"`
	EnvelopeSteps       int                `json:"envelope_steps,omitempty"` // default 10
}

// SAWERow is a single traceable line item in the SAWE RP-8A Weight, CG & Inertia table.
type SAWERow struct {
	ID      string      `json:"id"`
	Name    string      `json:"name"`
	Group   string      `json:"group"`  // "wing", "empennage", "fuselage", "alighting_gear", "propulsion", "systems", "useful_load"
	Source  string      `json:"source"` // "oml_shell", "store_3d", "hardware", "mass_item", "propulsion"
	MassKg  float64     `json:"mass_kg"`
	PctMTOW float64     `json:"pct_mtow"`
	CGCAD   math3d.Vec3 `json:"cg_cad"`
	IxxKgM2 float64     `json:"ixx_kg_m2"`
	IyyKgM2 float64     `json:"iyy_kg_m2"`
	IzzKgM2 float64     `json:"izz_kg_m2"`
	IxzKgM2 float64     `json:"ixz_kg_m2"`
}

// SAWEGroupRow aggregates a canonical SAWE RP-8A weight group.
type SAWEGroupRow struct {
	Group   string      `json:"group"`
	MassKg  float64     `json:"mass_kg"`
	PctMTOW float64     `json:"pct_mtow"`
	CGCAD   math3d.Vec3 `json:"cg_cad"`
	IxxKgM2 float64     `json:"ixx_kg_m2"`
	IyyKgM2 float64     `json:"iyy_kg_m2"`
	IzzKgM2 float64     `json:"izz_kg_m2"`
	IxzKgM2 float64     `json:"ixz_kg_m2"`
}

// SAWEBreakdownTable is the SAWE RP-8A Weight, CG & Inertia breakdown table
// (mass, % MTOW, X/Y/Z, Ixx/Iyy/Izz/Ixz) for UI inspection and CSV/JSON/Report export.
type SAWEBreakdownTable struct {
	AircraftName string         `json:"aircraft_name"`
	Rows         []SAWERow      `json:"rows"`
	Groups       []SAWEGroupRow `json:"groups"`
	DryMassKg    float64        `json:"dry_mass_kg"`
	FuelMassKg   float64        `json:"fuel_mass_kg"`
	PayloadKg    float64        `json:"payload_kg"`
	TotalMassKg  float64        `json:"total_mass_kg"`
	CGCAD        math3d.Vec3    `json:"cg_cad"`
	DryCGCAD     math3d.Vec3    `json:"dry_cg_cad"`
	CGPctMAC     float64        `json:"cg_pct_mac"`
	IxxKgM2      float64        `json:"ixx_kg_m2"`
	IyyKgM2      float64        `json:"iyy_kg_m2"`
	IzzKgM2      float64        `json:"izz_kg_m2"`
	IxzKgM2      float64        `json:"ixz_kg_m2"`
}

// UnifiedMassRollup bundles the runnable MassModel, InertiaState, OML shell
// estimates, SAWE RP-8A breakdown table, and fuel/propellant/payload CG-burn envelope.
type UnifiedMassRollup struct {
	MassModel  *MassModel         `json:"-"`
	Inertia    InertiaState       `json:"inertia"`
	OMLParts   []OMLComponentMass `json:"oml_parts,omitempty"`
	SAWE       SAWEBreakdownTable `json:"sawe"`
	CGEnvelope CGEnvelopeReport   `json:"cg_envelope"`
	HasMass    bool               `json:"has_mass"`
}

// RocketMotorDryMassKg returns the dry casing/nozzle mass for a rocket propulsion
// spec. If overrideKg > 0 it is returned directly; otherwise a realistic dry
// structural fraction of propellant mass is estimated (0.18 solid, 0.15 liquid).
func RocketMotorDryMassKg(ps model.PropulsionSpec, overrideKg float64) float64 {
	if d := finitePositive(overrideKg); d > 0 {
		return d
	}
	propKg := finitePositive(ps.PropMassKg)
	if propKg <= 0 {
		return 0
	}
	frac := 0.15
	if ps.IsSolid {
		frac = 0.18
	}
	return math.Max(0.05, propKg*frac)
}

type rawRollupEntry struct {
	id       string
	name     string
	group    string
	source   string
	massKg   float64
	cg       math3d.Vec3
	localI   math3d.Mat3
	isFuel   bool
	isPay    bool
}

// BuildUnifiedMassRollup computes the unified additive Mass & CG rollup summing
// OML shell + 3D stores + Hardware + Discrete Mass Items + Propulsion dry/wet mass,
// with zero 1,000 kg fallback and zero silent hardware drop.
func BuildUnifiedMassRollup(m *model.AircraftModel, hw *hardware.HardwareLayout, opts RollupOptions) UnifiedMassRollup {
	if m == nil {
		return UnifiedMassRollup{
			MassModel: &MassModel{MAC: 1.0},
		}
	}
	mac := finitePositive(m.Ref.CRef)
	if mac <= 0 {
		mac = 1.0
	}
	leMAC := m.Ref.MRCCAD.X - 0.25*mac
	if !isFinite(leMAC) {
		leMAC = 0
	}
	mm := &MassModel{
		MAC:       mac,
		LEMACXCAD: leMAC,
		GearPos:   0,
	}

	omlOpts := opts.OML
	if !omlOpts.IncludeDefaultAutoShell && len(m.MassItems) == 0 && hw != nil && len(hw.Items) > 0 {
		omlOpts.IncludeDefaultAutoShell = true
	}
	omlParts := EstimateOMLMass(m, omlOpts)

	raw := make([]rawRollupEntry, 0, len(omlParts)+len(m.MassItems)+len(m.Geometry.Stores)+16)
	hwHasEngine := false
	existingPropIDs := make(map[string]bool)

	// 1. OML structural shell mass (per fuselage, wing, nacelle).
	for _, part := range omlParts {
		grp := "fuselage"
		switch part.Kind {
		case "wing":
			if part.Role == "main_wing" {
				grp = "wing"
			} else {
				grp = "empennage"
			}
		case "nacelle":
			grp = "propulsion"
		}
		mm.Items = append(mm.Items, MassItem{
			ID:       "oml_" + part.ID,
			Category: "structure",
			MassKg:   part.MassKg,
			PosCAD:   part.CGCAD,
			LocalI:   part.LocalI,
			Active:   true,
		})
		raw = append(raw, rawRollupEntry{
			id:     "oml_" + part.ID,
			name:   part.Name + " OML Shell",
			group:  grp,
			source: "oml_shell",
			massKg: part.MassKg,
			cg:     part.CGCAD,
			localI: part.LocalI,
		})
	}

	// 2. 3D Geometry Stores (m.Geometry.Stores).
	for i, st := range m.Geometry.Stores {
		massKg := finitePositive(st.MassKg)
		if massKg <= 0 || !st.MountCAD.IsFinite() {
			continue
		}
		lx := math.Max(finitePositive(st.Length), 0.1)
		ly := math.Max(finitePositive(st.Diameter), 0.05)
		localI := boxInertia(massKg, lx, ly, ly)
		id := strings.TrimSpace(st.ID)
		if id == "" {
			id = fmt.Sprintf("store_%d", i)
		}
		name := strings.TrimSpace(st.Name)
		if name == "" {
			name = id
		}
		positions := []math3d.Vec3{st.MountCAD}
		if st.Symmetric && math.Abs(st.MountCAD.Y) > 1e-4 {
			positions = append(positions, math3d.Vec3{X: st.MountCAD.X, Y: -st.MountCAD.Y, Z: st.MountCAD.Z})
		}
		for idx, pos := range positions {
			itemID := id
			itemName := name
			if len(positions) == 2 {
				side := "R"
				if idx == 1 {
					side = "L"
				}
				itemID = id + "_" + side
				itemName = name + " (" + side + ")"
			}
			mm.Items = append(mm.Items, MassItem{
				ID:           itemID,
				Category:     "payload",
				MassKg:       massKg,
				PosCAD:       pos,
				LocalI:       localI,
				Jettisonable: st.Jettisonable,
				Active:       true,
			})
			raw = append(raw, rawRollupEntry{
				id:     itemID,
				name:   itemName,
				group:  "useful_load",
				source: "store_3d",
				massKg: massKg,
				cg:     pos,
				localI: localI,
				isPay:  true,
			})
		}
	}

	// 3. Installed Hardware items (NEVER dropped even when m.MassItems is non-empty).
	if hw != nil {
		hwFuelFrac := 1.0
		if isFinite(hw.FuelFraction) && hw.FuelFraction >= 0 {
			hwFuelFrac = clampFinite(hw.FuelFraction, 0, 1)
		}
		for i, it := range hw.Items {
			if it.Category == hardware.CategoryEngine {
				hwHasEngine = true
			}
			centers := it.InstanceCenters()
			if len(centers) == 0 && it.PositionCAD.IsFinite() {
				centers = []math3d.Vec3{it.PositionCAD}
			}
			dryKg := finitePositive(it.DryMassKg)
			fuelCap := finitePositive(it.FuelCapacityKg)
			ff := hwFuelFrac
			if opts.FuelFraction >= 0 && isFinite(opts.FuelFraction) {
				ff = clampFinite(opts.FuelFraction, 0, 1)
			} else if isFinite(it.FuelFraction) && it.FuelFraction >= 0 {
				ff = clampFinite(it.FuelFraction, 0, 1)
			}
			lx := math.Max(finitePositive(it.LengthM), 0.05)
			ly := math.Max(finitePositive(it.WidthM), 0.05)
			lz := math.Max(finitePositive(it.HeightM), 0.05)
			if it.RotationDeg.X != 0 || it.RotationDeg.Y != 0 || it.RotationDeg.Z != 0 {
				if bbs := it.RotatedAABB(); len(bbs) > 0 {
					lx = math.Max(bbs[0].Max.X-bbs[0].Min.X, 0.05)
					ly = math.Max(bbs[0].Max.Y-bbs[0].Min.Y, 0.05)
					lz = math.Max(bbs[0].Max.Z-bbs[0].Min.Z, 0.05)
				}
			}
			id := strings.TrimSpace(it.ID)
			if id == "" {
				id = fmt.Sprintf("hw_%d", i)
			}
			name := strings.TrimSpace(it.Name)
			if name == "" {
				name = id
			}
			grp, cat := saweGroupFromHardware(it.Category)
			isPay := grp == "useful_load"
			for idx, c := range centers {
				if !c.IsFinite() {
					continue
				}
				instID := id
				instName := name
				if len(centers) > 1 {
					instID = fmt.Sprintf("%s_%d", id, idx+1)
					instName = fmt.Sprintf("%s #%d", name, idx+1)
				}
				if dryKg > 0 {
					locI := boxInertia(dryKg, lx, ly, lz)
					mm.Items = append(mm.Items, MassItem{
						ID:       instID,
						Category: cat,
						MassKg:   dryKg,
						PosCAD:   c,
						LocalI:   locI,
						Active:   true,
					})
					raw = append(raw, rawRollupEntry{
						id:     instID,
						name:   instName,
						group:  grp,
						source: "hardware",
						massKg: dryKg,
						cg:     c,
						localI: locI,
						isPay:  isPay,
					})
				}
				if fuelCap > 0 {
					curFuel := fuelCap * ff
					mm.Tanks = append(mm.Tanks, FuelTank{
						ID:          instID + "_fuel",
						CapacityKg:  fuelCap,
						CurrentKg:   curFuel,
						Priority:    1,
						CGFullCAD:   c,
						CGEmptyCAD:  c,
						DimensionsM: math3d.Vec3{X: lx, Y: ly, Z: lz},
					})
					if curFuel > 0 {
						locI := boxInertia(curFuel, lx, ly, lz)
						raw = append(raw, rawRollupEntry{
							id:     instID + "_fuel",
							name:   instName + " Fuel",
							group:  "useful_load",
							source: "hardware",
							massKg: curFuel,
							cg:     c,
							localI: locI,
							isFuel: true,
						})
					}
				}
			}
		}
	}

	// 4. Discrete Mass Items (m.MassItems).
	for i, mi := range m.MassItems {
		if !mi.CGCAD.IsFinite() {
			continue
		}
		id := strings.TrimSpace(mi.ID)
		if id == "" {
			id = fmt.Sprintf("mass_%d", i)
		}
		name := strings.TrimSpace(mi.Name)
		if name == "" {
			name = id
		}
		catLower := strings.ToLower(strings.TrimSpace(mi.Category))
		if catLower == "propulsion" {
			existingPropIDs[id] = true
		}
		dryKg := finitePositive(mi.MassKg)
		fuelKg := finitePositive(mi.FuelMassKg)
		fuelScale := 1.0
		if opts.FuelFraction >= 0 && isFinite(opts.FuelFraction) {
			fuelScale = clampFinite(opts.FuelFraction, 0, 1)
		}

		if catLower == "fuel" {
			capFuel := dryKg + fuelKg
			curFuel := capFuel * fuelScale
			if capFuel > 0 {
				mm.Tanks = append(mm.Tanks, FuelTank{
					ID:          id,
					CapacityKg:  capFuel,
					CurrentKg:   curFuel,
					Priority:    1,
					CGFullCAD:   mi.CGCAD,
					CGEmptyCAD:  mi.CGCAD,
					DimensionsM: math3d.Vec3{X: 0.3, Y: 0.3, Z: 0.2},
				})
				if curFuel > 0 {
					locI := mi.InertiaKgM2
					if !mat3IsFiniteNonZero(locI) {
						locI = boxInertia(curFuel, 0.3, 0.3, 0.2)
					}
					raw = append(raw, rawRollupEntry{
						id:     id,
						name:   name,
						group:  "useful_load",
						source: "mass_item",
						massKg: curFuel,
						cg:     mi.CGCAD,
						localI: locI,
						isFuel: true,
					})
				}
			}
			continue
		}

		if dryKg > 0 {
			locI := mi.InertiaKgM2
			if !mat3IsFiniteNonZero(locI) {
				locI = math3d.Mat3{}
			}
			mm.Items = append(mm.Items, MassItem{
				ID:       id,
				Category: catLower,
				MassKg:   dryKg,
				PosCAD:   mi.CGCAD,
				LocalI:   locI,
				Active:   true,
			})
			grp := saweGroupFromCategory(catLower)
			raw = append(raw, rawRollupEntry{
				id:     id,
				name:   name,
				group:  grp,
				source: "mass_item",
				massKg: dryKg,
				cg:     mi.CGCAD,
				localI: locI,
				isPay:  catLower == "payload" || catLower == "store",
			})
		}
		if fuelKg > 0 {
			curFuel := fuelKg * fuelScale
			mm.Tanks = append(mm.Tanks, FuelTank{
				ID:          id + "_fuel",
				CapacityKg:  fuelKg,
				CurrentKg:   curFuel,
				Priority:    1,
				CGFullCAD:   mi.CGCAD,
				CGEmptyCAD:  mi.CGCAD,
				DimensionsM: math3d.Vec3{X: 0.3, Y: 0.3, Z: 0.2},
			})
			if curFuel > 0 {
				locI := boxInertia(curFuel, 0.3, 0.3, 0.2)
				raw = append(raw, rawRollupEntry{
					id:     id + "_fuel",
					name:   name + " Fuel",
					group:  "useful_load",
					source: "mass_item",
					massKg: curFuel,
					cg:     mi.CGCAD,
					localI: locI,
					isFuel: true,
				})
			}
		}
	}

	// 5. Propulsion Specs (rocket motor DryMassKg + PropMassKg, plus any explicit propulsion dry overrides).
	for i, ps := range m.Propulsion {
		cnt := ps.Count
		if cnt <= 0 {
			cnt = 1
		}
		id := strings.TrimSpace(ps.ID)
		if id == "" {
			id = fmt.Sprintf("prop_%d", i)
		}
		name := strings.TrimSpace(ps.Name)
		if name == "" {
			name = id
		}
		pos := ps.ThrustPointCAD
		if !pos.IsFinite() {
			pos = math3d.Vec3{}
		}
		if pos.X == 0 && pos.Y == 0 && pos.Z == 0 && len(m.Geometry.Fuselages) > 0 {
			pos.X = 0.85 * maxFuselageX(m.Geometry.Fuselages)
		}
		isRocket := strings.Contains(strings.ToLower(ps.Type), "rocket") || ps.PropMassKg > 0
		var overrideDry float64
		if opts.PropulsionDryMassKg != nil {
			overrideDry = finitePositive(opts.PropulsionDryMassKg[id])
		}
		alreadyHasDry := existingPropIDs[id] || (hwHasEngine && overrideDry == 0)

		if isRocket {
			dryEach := RocketMotorDryMassKg(ps, overrideDry)
			dryTotal := dryEach * float64(cnt)
			if dryTotal > 0 && !alreadyHasDry {
				locI := boxInertia(dryTotal, 0.35, 0.12, 0.12)
				mm.Items = append(mm.Items, MassItem{
					ID:       id + "_dry",
					Category: "propulsion",
					MassKg:   dryTotal,
					PosCAD:   pos,
					LocalI:   locI,
					Active:   true,
				})
				raw = append(raw, rawRollupEntry{
					id:     id + "_dry",
					name:   name + " Motor Casing (Dry)",
					group:  "propulsion",
					source: "propulsion",
					massKg: dryTotal,
					cg:     pos,
					localI: locI,
				})
			}
			propTotal := finitePositive(ps.PropMassKg) * float64(cnt)
			if propTotal > 0 {
				ff := 1.0
				if opts.FuelFraction >= 0 && isFinite(opts.FuelFraction) {
					ff = clampFinite(opts.FuelFraction, 0, 1)
				}
				curProp := propTotal * ff
				mm.Tanks = append(mm.Tanks, FuelTank{
					ID:          id + "_propellant",
					CapacityKg:  propTotal,
					CurrentKg:   curProp,
					Priority:    1,
					CGFullCAD:   pos,
					CGEmptyCAD:  pos,
					DimensionsM: math3d.Vec3{X: 0.35, Y: 0.12, Z: 0.12},
				})
				if curProp > 0 {
					locI := boxInertia(curProp, 0.35, 0.12, 0.12)
					raw = append(raw, rawRollupEntry{
						id:     id + "_propellant",
						name:   name + " Propellant",
						group:  "useful_load",
						source: "propulsion",
						massKg: curProp,
						cg:     pos,
						localI: locI,
						isFuel: true,
					})
				}
			}
		} else if overrideDry > 0 && !alreadyHasDry {
			dryTotal := overrideDry * float64(cnt)
			locI := boxInertia(dryTotal, 0.4, 0.25, 0.25)
			mm.Items = append(mm.Items, MassItem{
				ID:       id + "_dry",
				Category: "propulsion",
				MassKg:   dryTotal,
				PosCAD:   pos,
				LocalI:   locI,
				Active:   true,
			})
			raw = append(raw, rawRollupEntry{
				id:     id + "_dry",
				name:   name + " Dry Mass",
				group:  "propulsion",
				source: "propulsion",
				massKg: dryTotal,
				cg:     pos,
				localI: locI,
			})
		}
	}

	if len(mm.Items) == 0 && len(mm.Tanks) == 0 {
		return UnifiedMassRollup{
			MassModel: mm,
			Inertia:   InertiaState{MassKg: 0, CGCAD: m.Ref.MRCCAD},
			OMLParts:  omlParts,
			SAWE:      SAWEBreakdownTable{AircraftName: m.Meta.Name, CGCAD: m.Ref.MRCCAD},
			HasMass:   false,
		}
	}

	st, err := mm.Compute()
	if err != nil || !isFinite(st.MassKg) || st.MassKg <= 0 {
		return UnifiedMassRollup{
			MassModel: mm,
			Inertia:   InertiaState{MassKg: 0, CGCAD: m.Ref.MRCCAD},
			OMLParts:  omlParts,
			SAWE:      SAWEBreakdownTable{AircraftName: m.Meta.Name, CGCAD: m.Ref.MRCCAD},
			HasMass:   false,
		}
	}

	saweTable := buildSAWEBreakdownTable(m.Meta.Name, raw, st)
	steps := opts.EnvelopeSteps
	if steps < 2 {
		steps = 10
	}
	cgEnv := buildCGEnvelopeWithPayload(mm, opts.FwdLimitMAC, opts.AftLimitMAC, steps, st)

	return UnifiedMassRollup{
		MassModel:  mm,
		Inertia:    st,
		OMLParts:   omlParts,
		SAWE:       saweTable,
		CGEnvelope: cgEnv,
		HasMass:    true,
	}
}

func buildSAWEBreakdownTable(aircraftName string, raw []rawRollupEntry, st InertiaState) SAWEBreakdownTable {
	table := SAWEBreakdownTable{
		AircraftName: aircraftName,
		Rows:         make([]SAWERow, 0, len(raw)),
		TotalMassKg:  st.MassKg,
		CGCAD:        st.CGCAD,
		CGPctMAC:     st.CGPctMAC,
		IxxKgM2:      st.I.At(0, 0),
		IyyKgM2:      st.I.At(1, 1),
		IzzKgM2:      st.I.At(2, 2),
		IxzKgM2:      -st.I.At(0, 2),
	}

	var dryMass, fuelMass, payMass float64
	var dryMom math3d.Vec3
	type grpAcc struct {
		row SAWEGroupRow
		mom math3d.Vec3
	}
	grpMap := make(map[string]*grpAcc, 7)

	for _, e := range raw {
		if e.massKg <= 0 || !isFinite(e.massKg) {
			continue
		}
		if e.isFuel {
			fuelMass += e.massKg
		} else {
			dryMass += e.massKg
			dryMom = dryMom.Add(e.cg.Scale(e.massKg))
		}
		if e.isPay {
			payMass += e.massKg
		}

		// Exact parallel-axis inertia contribution of this item about combined CG.
		r := e.cg.Sub(st.CGCAD)
		ixx := e.localI.At(0, 0) + e.massKg*(r.Y*r.Y+r.Z*r.Z)
		iyy := e.localI.At(1, 1) + e.massKg*(r.X*r.X+r.Z*r.Z)
		izz := e.localI.At(2, 2) + e.massKg*(r.X*r.X+r.Y*r.Y)
		ixz := -e.localI.At(0, 2) + e.massKg*(r.X*r.Z)

		pct := 0.0
		if st.MassKg > 0 {
			pct = (e.massKg / st.MassKg) * 100.0
		}
		row := SAWERow{
			ID:      e.id,
			Name:    e.name,
			Group:   e.group,
			Source:  e.source,
			MassKg:  e.massKg,
			PctMTOW: pct,
			CGCAD:   e.cg,
			IxxKgM2: ixx,
			IyyKgM2: iyy,
			IzzKgM2: izz,
			IxzKgM2: ixz,
		}
		table.Rows = append(table.Rows, row)

		ga, ok := grpMap[e.group]
		if !ok {
			ga = &grpAcc{row: SAWEGroupRow{Group: e.group}}
			grpMap[e.group] = ga
		}
		ga.row.MassKg += e.massKg
		ga.row.IxxKgM2 += ixx
		ga.row.IyyKgM2 += iyy
		ga.row.IzzKgM2 += izz
		ga.row.IxzKgM2 += ixz
		ga.mom = ga.mom.Add(e.cg.Scale(e.massKg))
	}

	table.DryMassKg = dryMass
	table.FuelMassKg = fuelMass
	table.PayloadKg = payMass
	if dryMass > 0 {
		table.DryCGCAD = dryMom.Scale(1.0 / dryMass)
	} else {
		table.DryCGCAD = st.CGCAD
	}

	canonicalOrder := []string{
		"wing", "empennage", "fuselage", "alighting_gear", "propulsion", "systems", "useful_load",
	}
	for _, g := range canonicalOrder {
		ga, ok := grpMap[g]
		if !ok || ga.row.MassKg <= 0 {
			continue
		}
		ga.row.CGCAD = ga.mom.Scale(1.0 / ga.row.MassKg)
		if st.MassKg > 0 {
			ga.row.PctMTOW = (ga.row.MassKg / st.MassKg) * 100.0
		}
		table.Groups = append(table.Groups, ga.row)
	}
	return table
}

func buildCGEnvelopeWithPayload(mm *MassModel, fwdLim, aftLim float64, steps int, cur InertiaState) CGEnvelopeReport {
	rep, err := ComputeCGEnvelope(mm, fwdLim, aftLim, steps)
	if err != nil {
		return CGEnvelopeReport{
			Points: []CGEnvelopePoint{{
				Label:    "gross",
				MassKg:   cur.MassKg,
				CGXCAD:   cur.CGCAD.X,
				CGPctMAC: cur.CGPctMAC,
			}},
			FwdLimitMAC:  fwdLim,
			AftLimitMAC:  aftLim,
			MinCGMAC:     cur.CGPctMAC,
			MaxCGMAC:     cur.CGPctMAC,
			WithinLimits: (fwdLim == 0 && aftLim == 0) || (cur.CGPctMAC >= fwdLim && cur.CGPctMAC <= aftLim),
		}
	}
	// Label fuel/propellant burn sweep steps clearly (100% -> 0%).
	n := len(rep.Points)
	for i := range rep.Points {
		if n > 1 {
			pct := int(math.Round(100.0 * float64(n-1-i) / float64(n-1)))
			rep.Points[i].Label = fmt.Sprintf("fuel_%d%%", pct)
		}
	}
	// If payload items exist, also append zero-payload (BOW) loading condition.
	if cur.PayloadKg > 0 {
		bowModel := mm.Clone()
		for i := range bowModel.Tanks {
			bowModel.Tanks[i].CurrentKg = 0
		}
		for i := range bowModel.Items {
			cat := strings.ToLower(strings.TrimSpace(bowModel.Items[i].Category))
			if cat == "payload" || cat == "store" {
				bowModel.Items[i].Active = false
			}
		}
		if bowSt, err := bowModel.Compute(); err == nil && bowSt.MassKg > 0 && isFinite(bowSt.CGPctMAC) {
			rep.Points = append(rep.Points, CGEnvelopePoint{
				Label:    "bow_zero_payload",
				MassKg:   bowSt.MassKg,
				CGXCAD:   bowSt.CGCAD.X,
				CGPctMAC: bowSt.CGPctMAC,
			})
			if bowSt.CGPctMAC < rep.MinCGMAC {
				rep.MinCGMAC = bowSt.CGPctMAC
			}
			if bowSt.CGPctMAC > rep.MaxCGMAC {
				rep.MaxCGMAC = bowSt.CGPctMAC
			}
			rep.WithinLimits = (fwdLim == 0 && aftLim == 0) || (rep.MinCGMAC >= fwdLim && rep.MaxCGMAC <= aftLim)
		}
	}
	return rep
}

func saweGroupFromHardware(cat hardware.Category) (group, massCat string) {
	switch cat {
	case hardware.CategoryEngine, hardware.CategoryInletNozzle:
		return "propulsion", "propulsion"
	case hardware.CategoryGear:
		return "alighting_gear", "structure"
	case hardware.CategoryWeapons:
		return "useful_load", "payload"
	case hardware.CategoryFuel:
		return "systems", "systems"
	default:
		return "systems", "systems"
	}
}

func saweGroupFromCategory(cat string) string {
	switch cat {
	case "wing":
		return "wing"
	case "empennage", "tail":
		return "empennage"
	case "structure", "fuselage", "airframe":
		return "fuselage"
	case "gear", "alighting_gear":
		return "alighting_gear"
	case "propulsion", "engine", "motor":
		return "propulsion"
	case "payload", "store", "fuel", "propellant", "useful_load":
		return "useful_load"
	default:
		return "systems"
	}
}

func boxInertia(massKg, lx, ly, lz float64) math3d.Mat3 {
	if !isFinite(massKg) || massKg <= 0 {
		return math3d.Mat3{}
	}
	lx = math.Max(finitePositive(lx), 0.05)
	ly = math.Max(finitePositive(ly), 0.05)
	lz = math.Max(finitePositive(lz), 0.05)
	return math3d.Mat3{
		massKg * (ly*ly + lz*lz) / 12.0, 0, 0,
		0, massKg * (lx*lx + lz*lz) / 12.0, 0,
		0, 0, massKg * (lx*lx + ly*ly) / 12.0,
	}
}

func mat3IsFiniteNonZero(m math3d.Mat3) bool {
	nonZero := false
	for _, v := range m {
		if !isFinite(v) {
			return false
		}
		if math.Abs(v) > 1e-12 {
			nonZero = true
		}
	}
	return nonZero
}

func maxFuselageX(fuses []model.FuselageSpec) float64 {
	maxX := 0.0
	for _, f := range fuses {
		for _, s := range f.Sections {
			x := f.OriginCAD.X + s.StationX
			if isFinite(x) && x > maxX {
				maxX = x
			}
		}
	}
	return maxX
}
