package app

import (
	"context"
	"fmt"
	"github.com/NullPunktsystems/Aperture/internal/ui/manifest"
	"github.com/NullPunktsystems/Aperture/pkg/aero/db"
	"github.com/NullPunktsystems/Aperture/pkg/aero/highspeed"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l0"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l2"
	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	flightbridge "github.com/NullPunktsystems/Aperture/pkg/flight/bridge"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/mass"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/prop"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	structbridge "github.com/NullPunktsystems/Aperture/pkg/structures/bridge"
	"math"
	"strings"
)

// CreateSweepOptProposal creates a real AI/MCP ghost-diff proposal that increases main wing
// sweep by +4 deg to reduce transonic/supersonic wave drag, showing a live translucent violet
// 3D ghost overlay and real computed delta-CD0/CDw readout.
func (c *Controller) CreateSweepOptProposal() (*Proposal, error) {
	cur := c.Store.Snapshot()
	if len(cur.Geometry.Wings) == 0 || len(cur.Geometry.Wings[0].Sections) < 2 {
		return nil, fmt.Errorf("active aircraft has no main wing to optimize")
	}
	oldSweep := cur.Geometry.Wings[0].Sections[0].SweepRad
	newSweep := oldSweep + 4.0*math.Pi/180.0
	if newSweep > 65.0*math.Pi/180.0 {
		newSweep = oldSweep - 4.0*math.Pi/180.0
	}
	c.mu.RLock()
	mach := c.AeroMach
	baseCDw := c.LiveAero.CDWave
	nProps := len(c.Proposals)
	c.mu.RUnlock()

	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("ai-sweep-opt-%d", nProps+1),
		Desc:  fmt.Sprintf("Sweep main wing %.1f -> %.1f deg", oldSweep*180/math.Pi, newSweep*180/math.Pi),
		Paths: []string{"geometry.wings[0].sections[*].sweep_rad"},
		DoFn: func(m *model.AircraftModel) error {
			if len(m.Geometry.Wings) == 0 {
				return nil
			}
			for i := range m.Geometry.Wings[0].Sections {
				m.Geometry.Wings[0].Sections[i].SweepRad = newSweep
			}
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if len(m.Geometry.Wings) == 0 {
				return nil
			}
			for i := range m.Geometry.Wings[0].Sections {
				m.Geometry.Wings[0].Sections[i].SweepRad = oldSweep
			}
			return nil
		},
	}

	// Evaluate real transonic wave drag delta at current Mach
	trNew := highspeed.EvaluateTransonic(math.Max(mach, 0.85), 0.35, 0.06, newSweep, true)
	deltaCDw := trNew.CDWave - baseCDw
	propID := fmt.Sprintf("mcp-sweep-%02d", nProps+1)
	rationale := fmt.Sprintf("Transonic/Supersonic Wave-Drag Sweep Optimization (%.1f deg -> %.1f deg @ M=%.2f)",
		oldSweep*180/math.Pi, newSweep*180/math.Pi, math.Max(mach, 0.85))
	deltaNote := fmt.Sprintf("Delta CDw = %+.4f | Mdd -> %.3f | Reversible Undo Checkpoint", deltaCDw, trNew.Mdd)
	return c.ProposeDiff(propID, rationale, deltaNote, cmd)
}

// BuildLiveGeomMesh meshes m directly via scene.BuildAircraftPreviewMesh
// (64-seg Fritsch-Carlson monotone cubic Class-A fuselages, open-arc cockpit bays,
// open shrouds, 40-pt cosine airfoils, and precomputed 42-deg SmoothNormals).
func BuildLiveGeomMesh(m *model.AircraftModel) *scene.MeshBuffer {
	return scene.BuildAircraftPreviewMesh(m)
}

// effectiveModelWithHardwareMass synthesizes a built-up mass item and MRC from
// installed hardware whenever m has no explicit MassItems (blank/MCP aircraft),
// keeping Inspector mass, static margin, 6-DOF flight, and Blueprints DFM aligned.
func effectiveModelWithHardwareMass(
	m *model.AircraftModel,
	hw *hardware.HardwareLayout,
	hwMass hardware.BuiltUpMassReport,
) (*model.AircraftModel, bool) {
	if m == nil || len(m.MassItems) > 0 || hw == nil || len(hw.Items) == 0 || hwMass.TotalMassKg <= 1.0 {
		return m, false
	}
	mm := flightbridge.BuildMassModelWithHardware(m, hw)
	st, err := mm.Compute()
	if err != nil || st.MassKg <= 1.0 {
		return m, false
	}
	cp, err := m.Clone()
	if err != nil {
		return m, false
	}
	cp.MassItems = []model.MassItem{{
		ID:          "builtup_hardware",
		Name:        "Built-Up Airframe + Hardware",
		Category:    "structure",
		MassKg:      st.MassKg,
		CGCAD:       st.CGCAD,
		InertiaKgM2: st.I,
	}}
	cp.Ref.MRCCAD = st.CGCAD
	return cp, true
}

func computeLiveMass(m *model.AircraftModel, hw *hardware.HardwareLayout) mass.InertiaState {
	mm := flightbridge.BuildMassModelWithHardware(m, hw)
	st, err := mm.Compute()
	if err != nil || st.MassKg <= 0 {
		return mass.InertiaState{MassKg: 11200.0, CGCAD: m.Ref.MRCCAD}
	}
	return st
}

func computeLiveAero(ctx context.Context, m *model.AircraftModel, mach float64, hwDeltas hardware.CoupledAeroPropDeltas, cgShiftX float64) LiveAeroState {
	span := m.Ref.BRef
	if span <= 0.5 {
		span = 10.0
	}
	cRoot := m.Ref.CRef * 1.25
	cTip := m.Ref.CRef * 0.65
	sweepRad := 0.0
	if len(m.Geometry.Wings) > 0 && len(m.Geometry.Wings[0].Sections) >= 2 {
		w0 := m.Geometry.Wings[0]
		s0 := w0.Sections[0]
		sLast := w0.Sections[len(w0.Sections)-1]
		cRoot = math.Max(s0.Chord, 0.2)
		cTip = math.Max(sLast.Chord, 0.1)
		sweepRad = s0.SweepRad
		if sweepRad == 0 && sLast.SweepRad != 0 {
			sweepRad = sLast.SweepRad
		}
	}
	sweepTan := math.Tan(sweepRad)
	halfSpan := span * 0.5
	const nSpan, nChord = 8, 4
	vlm := l2.BuildPlanformMesh(
		m.Meta.ID,
		span,
		nSpan, nChord,
		func(eta float64) float64 { return cRoot + (cTip-cRoot)*eta },
		func(eta float64) float64 { return eta * halfSpan * sweepTan },
	)
	// Align VLM moment reference center with the aircraft's actual CG relative to
	// the main wing root LE so Cm_alpha and Static Margin reflect true CG placement
	// and live hardware/fuel CG shifts (including forward-swept wings where sweepTan < 0
	// and dxCG can be negative relative to wing0.OriginCAD.X).
	if len(m.Geometry.Wings) > 0 {
		dxCG := (m.Ref.MRCCAD.X + cgShiftX) - m.Geometry.Wings[0].OriginCAD.X
		tipLE := halfSpan * sweepTan
		minX := math.Min(0, tipLE)
		maxX := math.Max(cRoot, tipLE+cTip)
		if dxCG >= minX-0.5*cRoot && dxCG <= maxX+0.5*cRoot {
			vlm.Ref.MRCCAD.X = dxCG
		}
	}

	// Level-0 parasite drag buildup at selected Mach
	isa := atmo.DefaultISA()
	atmoSt := isa.Sample(6000.0)
	sRef := math.Max(m.Ref.SRef, 5.0)
	ar := span * span / sRef
	fuseLen := 12.0
	fuseDiam := 1.4
	if len(m.Geometry.Fuselages) > 0 && len(m.Geometry.Fuselages[0].Sections) >= 2 {
		secs := m.Geometry.Fuselages[0].Sections
		fuseLen = math.Max(secs[len(secs)-1].StationX-secs[0].StationX, 2.0)
		for _, s := range secs {
			if s.Width > fuseDiam {
				fuseDiam = s.Width
			}
		}
	}
	absSweep := math.Abs(sweepRad)
	l0Res := l0.Compute(l0.Config{
		SRef:          sRef,
		AspectRatio:   ar,
		SweepQuarterC: absSweep,
		SweepLE:       absSweep * 1.1,
		Components: []l0.ComponentSpec{
			{Name: "MainWing", Kind: l0.CompWing, WetArea: sRef * 2.04, CharLength: math.Max(m.Ref.CRef, 0.5), ThickRatio: 0.08, MaxThickXC: 0.35, SweepMaxThick: absSweep, InterferenceQ: 1.0},
			{Name: "Fuselage", Kind: l0.CompFuselage, WetArea: math.Pi * fuseDiam * fuseLen * 0.78, CharLength: fuseLen, FinenessRatio: fuseLen / math.Max(fuseDiam, 0.2), InterferenceQ: 1.0},
			{Name: "Empennage", Kind: l0.CompTail, WetArea: sRef * 0.45, CharLength: math.Max(m.Ref.CRef*0.5, 0.3), ThickRatio: 0.06, MaxThickXC: 0.30, SweepMaxThick: absSweep, InterferenceQ: 1.04},
		},
		LeakProtFrac: 0.05,
	}, mach, atmoSt)

	// High-speed transonic/supersonic wave drag & Polhamus vortex lift
	tc := 0.09
	supercrit := m.Meta.Classification == "airliner"
	if m.Meta.Classification == "fighter" {
		tc = 0.045
		supercrit = true
	}
	trRes := highspeed.EvaluateTransonic(mach, 0.35, tc, absSweep, supercrit)
	cdWave := trRes.CDWave
	if mach > 1.05 {
		// Supersonic wave drag scaling for slender body + thin wing
		beta := math.Sqrt(mach*mach - 1.0)
		cdWave = math.Max(cdWave, 4.0*tc*tc/math.Max(beta, 0.35)*0.45)
	}
	polh := highspeed.PolhamusVortexLift(12.0*math.Pi/180.0, 2.2, 3.1, math.Max(absSweep, 0.35))

	cd0Total := l0Res.CD0Total + hwDeltas.DeltaCD0
	cdWaveTotal := cdWave + hwDeltas.DeltaCDWave
	ldMax := l0Res.LDMax
	if hwDeltas.DeltaCD0 > 0 && l0Res.CD0Total > 0 && cd0Total > 0 {
		ldMax = l0Res.LDMax * math.Sqrt(l0Res.CD0Total/cd0Total)
	}

	// Prandtl-Glauert VLM Mach is clamped below 0.85 so linear potential panel method stays well-posed
	vlmMach := math.Min(mach, 0.85)
	alphas := []float64{-4, 0, 4, 8, 12}
	st := LiveAeroState{
		Mach:            mach,
		AlphaDeg:        alphas,
		CL:              make([]float64, len(alphas)),
		CDi:             make([]float64, len(alphas)),
		CDTotal:         make([]float64, len(alphas)),
		CD0Total:        cd0Total,
		CD0Comp:         l0Res.CD0Comp,
		CD0Leak:         l0Res.CD0LeakProt,
		LDMax:           ldMax,
		Mdd:             trRes.Mdd,
		CDWave:          cdWaveTotal,
		InBuffet:        trRes.InBuffet,
		PolhamusCLPot:   polh.CLPotential,
		PolhamusCLVort:  polh.CLVortex,
		VortexBreakdown: polh.VortexBreakdown,
		PanelSpanN:      nSpan,
		PanelChordN:     nChord,
	}
	// Fuselage-wing interference & viscous lift-dependent drag factor (Nita & Scholz)
	// converts inviscid wing-alone VLM span efficiency into realistic total aircraft Oswald e.
	dfOverB := math.Min(fuseDiam/math.Max(span, 1.0), 0.35)
	kFuse := 1.0 - 2.0*dfOverB*dfOverB
	kVisc := 0.90
	if m.Meta.Classification == "uav" {
		kVisc = 0.93
	}
	// Compute horizontal tail / V-tail / canard longitudinal stability contribution
	// so total aircraft CL_alpha, Cm_alpha, and Static Margin account for empennage
	// (critical for forward-swept wings, conventional tailed aircraft, and canard layouts).
	empDCLa, empDCma := computeEmpennageLongitudinalDerivs(m, sRef, vlm.Ref.CRef, cgShiftX)

	for i, aDeg := range alphas {
		sol, err := l2.Solve(ctx, vlm, l2.Config{
			Formulation:   l2.FormHorseshoe,
			Mach:          vlmMach,
			Alpha:         aDeg * math.Pi / 180.0,
			ComputeDerivs: i == 2,
		})
		if err != nil {
			continue
		}
		eInv := math.Min(sol.OswaldE, 1.0)
		if eInv <= 0 {
			eInv = l0Res.OswaldE
		}
		eAircraft := math.Max(0.65, math.Min(0.96, eInv*kFuse*kVisc))
		cdiAdj := sol.CDiTrefftz
		if sol.OswaldE > 0 && eAircraft > 0 {
			cdiAdj = sol.CDiTrefftz * (sol.OswaldE / eAircraft)
		}
		st.CL[i] = sol.CL
		st.CDi[i] = cdiAdj
		st.CDTotal[i] = cd0Total + cdWaveTotal + cdiAdj
		if i == 2 {
			st.CruiseCL = sol.CL
			st.CruiseCDi = cdiAdj
			st.OswaldE = eAircraft
			st.CLAlpha = sol.Derivs.CLAlpha + empDCLa
			st.CmAlpha = sol.Derivs.CmAlpha + empDCma
			st.PanelDCp = sol.PanelDCp
			st.SpanY = sol.SpanLoad.Y
			st.SpanCl = sol.SpanLoad.Cl
			st.ElapsedMs = float64(sol.Diag.ElapsedNs) / 1e6
		}
	}
	return st
}

// computeEmpennageLongitudinalDerivs evaluates the horizontal-projection CL_alpha and
// Cm_alpha contributions of secondary lifting surfaces (hstab, vtail, canard) using
// Helmbold finite-wing lift-curve slope and Roskam tail efficiency / downwash factors.
func computeEmpennageLongitudinalDerivs(m *model.AircraftModel, sRef, cMAC, cgShiftX float64) (dCLa, dCma float64) {
	if m == nil || len(m.Geometry.Wings) < 2 || sRef <= 0.1 || cMAC <= 0.1 {
		return 0, 0
	}
	cgX := m.Ref.MRCCAD.X + cgShiftX
	for idx := 1; idx < len(m.Geometry.Wings); idx++ {
		w := m.Geometry.Wings[idx]
		if len(w.Sections) < 2 {
			continue
		}
		role := strings.ToLower(strings.TrimSpace(w.Role))
		if role != "hstab" && role != "vtail" && role != "canard" {
			continue
		}
		s0 := w.Sections[0]
		sLast := w.Sections[len(w.Sections)-1]
		cRoot := math.Max(s0.Chord, 0.1)
		cTip := math.Max(sLast.Chord, 0.05)
		halfSpan := math.Abs(sLast.SpanY - s0.SpanY)
		if halfSpan <= 0.05 {
			continue
		}
		dihedral := s0.Dihedral
		if dihedral == 0 {
			dihedral = sLast.Dihedral
		}
		cosD := math.Cos(dihedral)
		cos2D := cosD * cosD
		if cos2D < 0.05 {
			continue
		}
		sweep := s0.SweepRad
		if sweep == 0 {
			sweep = sLast.SweepRad
		}
		mult := 1.0
		if w.Symmetric {
			mult = 2.0
		}
		area := mult * 0.5 * (cRoot + cTip) * halfSpan
		effArea := area * cos2D
		fullSpan := mult * halfSpan
		ar := (fullSpan * fullSpan) / math.Max(area, 0.1)
		tanSw := math.Tan(sweep)
		clAlphaSurf := (2.0 * math.Pi * ar) / (2.0 + math.Sqrt(4.0+ar*ar*(1.0+tanSw*tanSw)))

		xAC := w.OriginCAD.X + 0.25*cRoot + 0.45*halfSpan*tanSw
		arm := xAC - cgX
		if math.Abs(arm) < 0.05 {
			continue
		}
		// Aft tail sees dynamic pressure loss + wing downwash (~0.85 * 0.56); forward canard sees clean/upwash flow.
		effFactor := 0.48
		if arm < 0 || role == "canard" {
			effFactor = 0.95
		}
		surfCLa := effFactor * (effArea / sRef) * clAlphaSurf
		dCLa += surfCLa
		dCma -= surfCLa * (arm / cMAC)
	}
	return dCLa, dCma
}

func cycleFromPropulsionSpecs(specs []model.PropulsionSpec) (prop.CycleConfig, bool, bool) {
	if len(specs) == 0 {
		return prop.CycleConfig{}, false, false
	}
	primary := specs[0]
	totalCount := 0
	totalDryN := 0.0
	totalABN := 0.0
	for _, s := range specs {
		cnt := s.Count
		if cnt <= 0 {
			cnt = 1
		}
		totalCount += cnt
		if s.MaxThrustN > 0 {
			totalDryN += s.MaxThrustN * float64(cnt)
		}
		if s.MaxABThrustN > 0 {
			totalABN += s.MaxABThrustN * float64(cnt)
		}
	}
	if totalCount <= 0 {
		totalCount = 1
	}

	name := strings.TrimSpace(primary.Name)
	if name == "" {
		name = "Configured Propulsion Cycle"
	}
	if totalCount > 1 && !strings.Contains(strings.ToLower(name), fmt.Sprintf("x%d", totalCount)) {
		name = fmt.Sprintf("%s (x%d)", name, totalCount)
	}

	typ := strings.ToLower(strings.TrimSpace(primary.Type))
	switch {
	case strings.Contains(typ, "piston"):
		return prop.CycleConfig{Name: name}, true, true
	case strings.Contains(typ, "turboprop"):
		opr := primary.OPR
		if opr <= 0 {
			opr = 14.0
		}
		tit := primary.TITMaxK
		if tit <= 0 {
			tit = 1380.0
		}
		mdot := 4.5 * float64(totalCount)
		if totalDryN > 0 {
			mdot = math.Max(totalDryN/550.0, 2.0)
		}
		return prop.CycleConfig{
			Name: name, Arch: prop.ArchTurboprop, Fuel: prop.FuelJetA,
			Inlet:             prop.InletSpec{Type: prop.InletSubsonic, PiDMax: 0.98},
			Nozzle:            prop.NozzleSpec{Type: prop.NozzleConvergent, Cfg: 0.98, PiN: 0.98},
			DesignMassFlowKgS: mdot, OPR: opr, Tt4MaxK: tit, PropEta: 0.82,
		}, false, true
	case strings.Contains(typ, "turbojet"):
		opr := primary.OPR
		if opr <= 0 {
			opr = 16.0
		}
		tit := primary.TITMaxK
		if tit <= 0 {
			tit = 1520.0
		}
		hasAB := totalABN > totalDryN || strings.Contains(typ, "_ab")
		mdot := 45.0 * float64(totalCount)
		if totalDryN > 0 {
			mdot = math.Max(totalDryN/680.0, 5.0)
		}
		return prop.CycleConfig{
			Name: name, Arch: prop.ArchTurbojet, Fuel: prop.FuelJetA,
			Inlet:             prop.InletSpec{Type: prop.InletMIL5008B, PiDMax: 0.97},
			Nozzle:            prop.NozzleSpec{Type: prop.NozzleCD, Cfg: 0.98, PiN: 0.98, AreaRatioMax: 2.2},
			DesignMassFlowKgS: mdot, OPR: opr, Tt4MaxK: tit, Tt7MaxK: 2100.0, HasAfterburner: hasAB,
		}, false, true
	case strings.Contains(typ, "low_bpr") || strings.Contains(typ, "_ab") || totalABN > totalDryN || (primary.BypassRatio > 0 && primary.BypassRatio < 1.2):
		bpr := primary.BypassRatio
		if bpr <= 0 {
			bpr = 0.30
		}
		opr := primary.OPR
		if opr <= 0 {
			opr = 30.0
		}
		tit := primary.TITMaxK
		if tit <= 0 {
			tit = 1780.0
		}
		mdot := 112.0 * float64(totalCount)
		if totalDryN > 0 {
			mdot = math.Max(totalDryN/780.0, 15.0)
		} else if totalABN > 0 {
			mdot = math.Max(totalABN/1200.0, 15.0)
		}
		return prop.CycleConfig{
			Name: name, Arch: prop.ArchMixedTurbofanAB, Fuel: prop.FuelJetA,
			Inlet:             prop.InletSpec{Type: prop.InletMIL5008B, PiDMax: 0.97},
			Nozzle:            prop.NozzleSpec{Type: prop.NozzleCD, Cfg: 0.985, PiN: 0.98, AreaRatioMax: 2.4},
			DesignMassFlowKgS: mdot, BPR: bpr, FPR: 3.8, OPR: opr,
			Tt4MaxK: tit, Tt7MaxK: 2150.0, HasAfterburner: true,
		}, false, true
	default:
		bpr := primary.BypassRatio
		if bpr <= 0 {
			bpr = 3.5
		}
		opr := primary.OPR
		if opr <= 0 {
			opr = 24.0
		}
		tit := primary.TITMaxK
		if tit <= 0 {
			tit = 1550.0
		}
		mdot := 60.0 * float64(totalCount)
		if totalDryN > 0 {
			mdot = math.Max(totalDryN/320.0, 10.0)
		}
		return prop.CycleConfig{
			Name: name, Arch: prop.ArchSeparateTurbofan, Fuel: prop.FuelJetA,
			Inlet:             prop.InletSpec{Type: prop.InletSubsonic, PiDMax: 0.99},
			Nozzle:            prop.NozzleSpec{Type: prop.NozzleConvergent, Cfg: 0.985, PiN: 0.99},
			BypassNozzle:      prop.NozzleSpec{Type: prop.NozzleConvergent, Cfg: 0.985, PiN: 0.99},
			DesignMassFlowKgS: mdot, BPR: bpr, FPR: 1.60, OPR: opr, Tt4MaxK: tit,
		}, false, true
	}
}

func cycleFromHardwareEngines(hw *hardware.HardwareLayout, classification string) (prop.CycleConfig, bool, bool) {
	if hw == nil || len(hw.Items) == 0 {
		return prop.CycleConfig{}, false, false
	}
	var totalThrustKN, bestThrustKN float64
	var engineCount int
	var primaryName, primaryCatID string
	for _, it := range hw.Items {
		if it.Category != hardware.CategoryEngine || it.ThrustSLkN <= 0 {
			continue
		}
		cnt := it.InstanceCount()
		totalThrustKN += it.ThrustSLkN * float64(cnt)
		engineCount += cnt
		if it.ThrustSLkN > bestThrustKN {
			bestThrustKN = it.ThrustSLkN
			primaryName = it.Name
			primaryCatID = strings.ToLower(it.CatalogID)
		}
	}
	if totalThrustKN <= 0 || engineCount == 0 {
		return prop.CycleConfig{}, false, false
	}
	if primaryName == "" {
		primaryName = "Installed Engine"
	}
	if engineCount > 1 {
		primaryName = fmt.Sprintf("%s (x%d)", primaryName, engineCount)
	}
	isPiston := bestThrustKN < 5.0 && (strings.Contains(primaryCatID, "piston") || strings.Contains(primaryCatID, "lycoming") || strings.Contains(primaryCatID, "rotax"))
	if isPiston {
		return prop.CycleConfig{Name: primaryName}, true, true
	}
	isAfterburning := strings.EqualFold(classification, "fighter") ||
		strings.Contains(primaryCatID, "f119") ||
		strings.Contains(primaryCatID, "f100") ||
		strings.Contains(primaryCatID, "f110") ||
		strings.Contains(primaryCatID, "f414") ||
		strings.Contains(primaryCatID, "ej200")
	if isAfterburning {
		mdot := math.Max(totalThrustKN*1000.0/1250.0, 20.0)
		return prop.CycleConfig{
			Name: primaryName, Arch: prop.ArchMixedTurbofanAB, Fuel: prop.FuelJetA,
			Inlet:             prop.InletSpec{Type: prop.InletMIL5008B, PiDMax: 0.97},
			Nozzle:            prop.NozzleSpec{Type: prop.NozzleCD, Cfg: 0.985, PiN: 0.98, AreaRatioMax: 2.5},
			DesignMassFlowKgS: mdot, BPR: 0.25, FPR: 4.1, OPR: 34.0,
			Tt4MaxK: 1850.0, Tt7MaxK: 2200.0, HasAfterburner: true,
		}, false, true
	}
	mdot := math.Max(totalThrustKN*1000.0/320.0, 15.0)
	return prop.CycleConfig{
		Name: primaryName, Arch: prop.ArchSeparateTurbofan, Fuel: prop.FuelJetA,
		Inlet:             prop.InletSpec{Type: prop.InletSubsonic, PiDMax: 0.99},
		Nozzle:            prop.NozzleSpec{Type: prop.NozzleConvergent, Cfg: 0.985, PiN: 0.99},
		BypassNozzle:      prop.NozzleSpec{Type: prop.NozzleConvergent, Cfg: 0.985, PiN: 0.99},
		DesignMassFlowKgS: mdot, BPR: 4.5, FPR: 1.60, OPR: 24.0, Tt4MaxK: 1550.0,
	}, false, true
}

func isStarterPlaceholderPropulsion(specs []model.PropulsionSpec) bool {
	return len(specs) == 1 && specs[0].ID == "starter_engine" && specs[0].Count <= 1 && specs[0].MaxThrustN <= 15000.0 && specs[0].MaxABThrustN == 0
}

func engineCycleForAircraft(m *model.AircraftModel, refID string, hw *hardware.HardwareLayout) (prop.CycleConfig, bool) {
	if m != nil {
		if len(m.Propulsion) > 0 && !isStarterPlaceholderPropulsion(m.Propulsion) {
			if cfg, isPiston, ok := cycleFromPropulsionSpecs(m.Propulsion); ok {
				return cfg, isPiston
			}
		}
		if cfg, isPiston, ok := cycleFromHardwareEngines(hw, m.Meta.Classification); ok {
			return cfg, isPiston
		}
		if len(m.Propulsion) > 0 {
			if cfg, isPiston, ok := cycleFromPropulsionSpecs(m.Propulsion); ok {
				return cfg, isPiston
			}
		}
		switch m.Meta.Classification {
		case "ga":
			return prop.CycleConfig{Name: "Lycoming O-320 + McCauley BEMT Prop"}, true
		case "airliner":
			return prop.CycleConfig{
				Name: "JT9D-7A High-BPR Turbofan (x4)", Arch: prop.ArchSeparateTurbofan, Fuel: prop.FuelJetA,
				Inlet:             prop.InletSpec{Type: prop.InletSubsonic, PiDMax: 0.99},
				Nozzle:            prop.NozzleSpec{Type: prop.NozzleConvergent, Cfg: 0.985, PiN: 0.99},
				BypassNozzle:      prop.NozzleSpec{Type: prop.NozzleConvergent, Cfg: 0.985, PiN: 0.99},
				DesignMassFlowKgS: 680.0, BPR: 5.0, FPR: 1.58, OPR: 24.5, Tt4MaxK: 1580.0,
			}, false
		case "uav":
			return prop.CycleConfig{
				Name: "HALE High-Alt Turboprop", Arch: prop.ArchTurboprop, Fuel: prop.FuelJetA,
				Inlet:             prop.InletSpec{Type: prop.InletSubsonic, PiDMax: 0.98},
				Nozzle:            prop.NozzleSpec{Type: prop.NozzleConvergent, Cfg: 0.98, PiN: 0.98},
				DesignMassFlowKgS: 4.5, OPR: 14.0, Tt4MaxK: 1380.0, PropEta: 0.82,
			}, false
		case "fighter":
			if refID == "5thgen" {
				return prop.CycleConfig{
					Name: "F119-Class Low-BPR Supercruise AB Turbofan", Arch: prop.ArchMixedTurbofanAB, Fuel: prop.FuelJetA,
					Inlet:             prop.InletSpec{Type: prop.InletMIL5008B, PiDMax: 0.97},
					Nozzle:            prop.NozzleSpec{Type: prop.NozzleCD, Cfg: 0.985, PiN: 0.98, AreaRatioMax: 2.5},
					DesignMassFlowKgS: 122.0, BPR: 0.25, FPR: 4.1, OPR: 34.0,
					Tt4MaxK: 1850.0, Tt7MaxK: 2200.0, HasAfterburner: true,
				}, false
			}
			return prop.CycleConfig{
				Name: "F100-PW-229 Low-BPR AB Fighter Turbofan", Arch: prop.ArchMixedTurbofanAB, Fuel: prop.FuelJetA,
				Inlet:             prop.InletSpec{Type: prop.InletMIL5008B, PiDMax: 0.97},
				Nozzle:            prop.NozzleSpec{Type: prop.NozzleCD, Cfg: 0.98, PiN: 0.98, AreaRatioMax: 2.3},
				DesignMassFlowKgS: 112.0, BPR: 0.36, FPR: 3.8, OPR: 30.0,
				Tt4MaxK: 1750.0, Tt7MaxK: 2150.0, HasAfterburner: true,
			}, false
		case "trainer":
			return prop.CycleConfig{
				Name: "FJ44-Class Light Trainer Turbofan", Arch: prop.ArchSeparateTurbofan, Fuel: prop.FuelJetA,
				Inlet:             prop.InletSpec{Type: prop.InletSubsonic, PiDMax: 0.985},
				Nozzle:            prop.NozzleSpec{Type: prop.NozzleConvergent, Cfg: 0.98, PiN: 0.985},
				BypassNozzle:      prop.NozzleSpec{Type: prop.NozzleConvergent, Cfg: 0.98, PiN: 0.985},
				DesignMassFlowKgS: 28.0, BPR: 3.3, FPR: 1.65, OPR: 16.0, Tt4MaxK: 1380.0,
			}, false
		}
	}
	preset, ok := manifest.FindPreset(refID)
	if !ok {
		preset, _ = manifest.FindPreset("ref3_f16")
	}
	return cycleConfigFromPreset(preset.Propulsion)
}

func cycleConfigFromPreset(p manifest.PropulsionPreset) (prop.CycleConfig, bool) {
	if p.IsPistonProp {
		return prop.CycleConfig{Name: p.Name}, true
	}
	archMap := map[string]prop.EngineArch{
		"separate_turbofan": prop.ArchSeparateTurbofan,
		"mixed_turbofan_ab": prop.ArchMixedTurbofanAB,
		"turboprop":         prop.ArchTurboprop,
	}
	inletMap := map[string]prop.InletType{
		"subsonic":  prop.InletSubsonic,
		"mil_5008b": prop.InletMIL5008B,
	}
	nozzleMap := map[string]prop.NozzleType{
		"convergent": prop.NozzleConvergent,
		"cd":         prop.NozzleCD,
	}
	cfg := prop.CycleConfig{
		Name:              p.Name,
		Arch:              archMap[p.Arch],
		Fuel:              prop.FuelJetA,
		Inlet:             prop.InletSpec{Type: inletMap[p.InletType], PiDMax: p.InletPiDMax},
		Nozzle:            prop.NozzleSpec{Type: nozzleMap[p.NozzleType], Cfg: p.NozzleCfg, PiN: p.NozzlePiN, AreaRatioMax: p.NozzleAreaRatio},
		DesignMassFlowKgS: p.DesignMassFlowKgS,
		BPR:               p.BPR,
		FPR:               p.FPR,
		OPR:               p.OPR,
		Tt4MaxK:           p.Tt4MaxK,
		Tt7MaxK:           p.Tt7MaxK,
		HasAfterburner:    p.HasAfterburner,
		PropEta:           p.PropEta,
	}
	if p.BypassNozzleType != "" {
		cfg.BypassNozzle = prop.NozzleSpec{
			Type: nozzleMap[p.BypassNozzleType],
			Cfg:  p.BypassNozzleCfg,
			PiN:  p.BypassNozzlePiN,
		}
	}
	return cfg, false
}

func computeLiveProp(m *model.AircraftModel, refID string, hw *hardware.HardwareLayout, mach, altM, pla float64) LivePropState {
	t0, p0, rho := prop.ISAQuick(altM)
	a0 := math.Sqrt(1.4 * 287.05 * t0)
	v0 := math.Max(mach*a0, 5.0)
	cfg, isPiston := engineCycleForAircraft(m, refID, hw)
	if isPiston {
		piston := prop.PistonSpec{
			RatedPowerW:  119312.0, // 160 hp
			RatedRPM:     2700.0,
			CriticalAltM: 0,
			BSFCKgPerWs:  7.6e-8,
		}
		plaClamped := math.Min(math.Max(pla, 0.15), 1.0)
		pwrW, mdotF := piston.AvailablePower(rho, altM, plaClamped)
		bemt := prop.BEMTPropSpec{
			NumBlades: 2, RadiusM: 0.95, HubRadius: 0.14,
			Stations: []prop.BladeStation{
				{RadiusM: 0.25, ChordM: 0.14, TwistRad: 0.62, ClAlpha: 5.7, Alpha0L: -0.03, Cd0: 0.012, ClMax: 1.4},
				{RadiusM: 0.45, ChordM: 0.16, TwistRad: 0.44, ClAlpha: 5.7, Alpha0L: -0.03, Cd0: 0.011, ClMax: 1.4},
				{RadiusM: 0.65, ChordM: 0.14, TwistRad: 0.33, ClAlpha: 5.7, Alpha0L: -0.03, Cd0: 0.010, ClMax: 1.4},
				{RadiusM: 0.85, ChordM: 0.10, TwistRad: 0.25, ClAlpha: 5.7, Alpha0L: -0.03, Cd0: 0.010, ClMax: 1.4},
			},
		}
		rpm := piston.RatedRPM * (0.55 + 0.45*plaClamped)
		omega := rpm * 2.0 * math.Pi / 60.0
		res := prop.SolveBEMT(bemt, math.Min(v0, 75.0), rho, omega, 0.0)
		thrustN := math.Max(res.ThrustN, pwrW*0.78/math.Max(v0, 20.0))
		tsfc := 0.0
		if thrustN > 1 {
			tsfc = (mdotF / thrustN) * 1e6 // g/(kN*s)
		}
		return LivePropState{
			EngineName:   cfg.Name,
			ArchLabel:    "Naturally Aspirated Piston + Ning BEMT Propeller",
			Mach:         mach,
			AltM:         altM,
			PLA:          plaClamped,
			IsPiston:     true,
			NetThrustKN:  thrustN / 1000.0,
			FuelFlowKgS:  mdotF,
			TSFCgPerKNs:  tsfc,
			ShaftPowerKW: pwrW / 1000.0,
			PropEff:      res.Efficiency,
			Note:         fmt.Sprintf("RPM=%.0f | J=%.2f | Cp=%.3f | Ct=%.3f", rpm, res.AdvanceRatio, res.CP, res.CT),
		}
	}

	effPLA := pla
	if !cfg.HasAfterburner && effPLA > 1.0 {
		effPLA = 1.0
	}
	res, err := prop.SolveBraytonPoint(cfg, mach, t0, p0, effPLA, 0, 0)
	if err != nil || res == nil {
		return LivePropState{
			EngineName: cfg.Name,
			ArchLabel:  string(cfg.Arch),
			Mach:       mach,
			AltM:       altM,
			PLA:        effPLA,
			Note:       fmt.Sprintf("Cycle error: %v", err),
		}
	}
	return LivePropState{
		EngineName:   cfg.Name,
		ArchLabel:    string(cfg.Arch),
		Mach:         mach,
		AltM:         altM,
		PLA:          effPLA,
		Stations:     res.Stations,
		NetThrustKN:  res.InstalledN / 1000.0,
		FuelFlowKgS:  res.FuelFlowKgS,
		TSFCgPerKNs:  res.TSFC * 1e6,
		ShaftPowerKW: res.ShaftPowerW / 1000.0,
		PropEff:      res.PropulsiveEff,
		ABActive:     res.ABActive,
		Note:         fmt.Sprintf("SpThrust=%.1f N*s/kg | ThermalEff=%.1f%%", res.SpecificThrust, res.ThermalEff*100),
	}
}

func computeLiveStructures(ctx context.Context, m *model.AircraftModel, adb *db.AeroDB) *structbridge.AircraftStructuresReport {
	if adb == nil {
		return nil
	}
	rep, err := structbridge.SizeAircraftStructures(ctx, m, adb, structbridge.SizingOptions{AutoSizeMoS: true})
	if err != nil {
		return nil
	}
	return rep
}
