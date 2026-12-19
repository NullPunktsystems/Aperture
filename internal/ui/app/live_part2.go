package app

import (
	"context"
	"fmt"
	"github.com/NullPunktsystems/Aperture/internal/ui/manifest"
	"github.com/NullPunktsystems/Aperture/pkg/aero/db"
	"github.com/NullPunktsystems/Aperture/pkg/aero/geombridge"
	"github.com/NullPunktsystems/Aperture/pkg/aero/highspeed"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l2"
	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/mass"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/prop"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	structbridge "github.com/NullPunktsystems/Aperture/pkg/structures/bridge"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"math"
	"strings"
)

// CreateSweepOptProposal creates a real AI/MCP ghost-diff proposal that increases main wing
// sweep by +4 deg to reduce transonic/supersonic wave drag, showing a live translucent violet
// 3D ghost overlay and real computed delta-CD0/CDw readout.
func (c *Controller) CreateSweepOptProposal() (*Proposal, error) {
	if err := evalgate.CheckFeature(evalgate.FeatureOptimize); err != nil {
		c.NotifyLicenseRequired("EVO", "Wing sweep optimization requires an offline .nplic license.")
		return nil, err
	}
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

func computeLiveMass(m *model.AircraftModel, hw *hardware.HardwareLayout) mass.InertiaState {
	if m == nil {
		return mass.InertiaState{}
	}
	rollup := mass.BuildUnifiedMassRollup(m, hw, mass.RollupOptions{
		FuelFraction: -1,
	})
	if !rollup.HasMass {
		return mass.InertiaState{MassKg: 0, CGCAD: m.Ref.MRCCAD}
	}
	return rollup.Inertia
}

func finiteOrZero(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return v
}

func computeLiveAero(ctx context.Context, m *model.AircraftModel, mach, altM float64, hwDeltas hardware.CoupledAeroPropDeltas, cgShiftX float64, liveCG math3d.Vec3, hasLiveCG bool) LiveAeroState {
	mach = math.Max(0.02, math.Min(5.0, mach))
	altM = math.Max(0.0, math.Min(25000.0, altM))
	atmoSt := atmo.DefaultISA().Sample(altM)
	velMS := mach * atmoSt.SpeedOfSound
	alphas := []float64{-4, 0, 4, 8, 12}

	st := LiveAeroState{
		Mach:        mach,
		AltM:        altM,
		VelocityMS:  velMS,
		AlphaDeg:    alphas,
		CL:          make([]float64, len(alphas)),
		CDi:         make([]float64, len(alphas)),
		CDTotal:     make([]float64, len(alphas)),
		PanelChordN: 4,
	}
	if m == nil {
		return st
	}
	if geombridge.IsRocketModel(m) {
		if rRes, ok := geombridge.EvaluateRocketBarrowman(m, mach, altM); ok && rRes != nil {
			st.RocketMode = true
			st.RocketXCP = finiteOrZero(rRes.XCP)
			st.RocketXCGWet = finiteOrZero(rRes.XCGWet)
			st.RocketXCGDry = finiteOrZero(rRes.XCGDry)
			st.RocketCaliberD = finiteOrZero(rRes.CaliberD)
			st.RocketStaticMarginWetCal = finiteOrZero(rRes.StaticMarginWetCal)
			st.RocketStaticMarginDryCal = finiteOrZero(rRes.StaticMarginDryCal)
			st.RocketCDBase = finiteOrZero(rRes.CDBase)
			st.RocketCNAlpha = finiteOrZero(rRes.CNAlphaTotal)
			st.XCG = st.RocketXCGWet
			st.XNP = st.RocketXCP
			st.SRefM2 = finiteOrZero(0.25 * math.Pi * rRes.CaliberD * rRes.CaliberD)
			st.MAC = finiteOrZero(rRes.CaliberD)
			st.Reynolds = finiteOrZero(atmoSt.Rho * velMS * rRes.CaliberD / math.Max(atmoSt.Mu, 1e-9))
			st.CD0Total = finiteOrZero(rRes.CDFriction + rRes.CDBase)
			st.CDWave = finiteOrZero(rRes.CDWave)
			st.CLAlpha = st.RocketCNAlpha
			return st
		}
	}
	if len(m.Geometry.Wings) == 0 {
		st.AlphaDeg = nil
		st.CL = nil
		st.CDi = nil
		st.CDTotal = nil
		return st
	}

	evalM := m
	if hasLiveCG || cgShiftX != 0 || m.Ref.SRef <= 1e-6 || m.Ref.BRef <= 1e-6 || m.Ref.CRef <= 1e-6 {
		if cp, err := m.Clone(); err == nil {
			origMRC := cp.Ref.MRCCAD
			if cp.Ref.SRef <= 1e-6 || cp.Ref.BRef <= 1e-6 || cp.Ref.CRef <= 1e-6 {
				RecomputeReferenceGeom(cp)
				if origMRC.X != 0 || origMRC.Y != 0 || origMRC.Z != 0 {
					cp.Ref.MRCCAD = origMRC
				}
			}
			if hasLiveCG {
				cp.Ref.MRCCAD = liveCG
			}
			cp.Ref.MRCCAD.X += cgShiftX
			evalM = cp
		}
	}
	if evalM.Ref.SRef <= 1e-6 {
		st.AlphaDeg = nil
		st.CL = nil
		st.CDi = nil
		st.CDTotal = nil
		st.SolverError = "VLM aero solve skipped: reference wing area SRef <= 0"
		return st
	}

	st.SRefM2 = finiteOrZero(evalM.Ref.SRef)
	st.MAC = finiteOrZero(evalM.Ref.CRef)
	st.XCG = finiteOrZero(evalM.Ref.MRCCAD.X)
	st.Reynolds = finiteOrZero(atmoSt.Rho * velMS * evalM.Ref.CRef / math.Max(atmoSt.Mu, 1e-9))

	rep, err := geombridge.EvaluateAircraftAero(ctx, evalM, geombridge.FlowCondition{
		Mach:      mach,
		AltitudeM: altM,
		AlphaRad:  4.0 * math.Pi / 180.0,
	})
	if err != nil || rep == nil {
		st.AlphaDeg = nil
		st.CL = nil
		st.CDi = nil
		st.CDTotal = nil
		if err != nil {
			st.SolverError = fmt.Sprintf("VLM aero solve failed: %v", err)
		} else {
			st.SolverError = "VLM aero solve returned empty report"
		}
		return st
	}

	cd0 := finiteOrZero(rep.CD0 + hwDeltas.DeltaCD0)
	cdw := finiteOrZero(rep.CDWave + hwDeltas.DeltaCDWave)
	st.CruiseCL = finiteOrZero(rep.CL)
	st.CruiseCDi = finiteOrZero(rep.CDi)
	st.FieldMesh = rep.FieldMesh
	st.CD0Total = cd0
	st.CD0Comp = finiteOrZero(rep.L0.CD0Comp)
	st.CD0Leak = finiteOrZero(rep.L0.CD0LeakProt)
	st.CDWave = cdw

	// Convert inviscid VLM span efficiency to total aircraft Oswald e via
	// Nita & Scholz fuselage-wing interference + viscous lift-dependent drag factor.
	eInv := math.Min(finiteOrZero(rep.OswaldE), 1.0)
	if eInv <= 0 {
		eInv = finiteOrZero(rep.L0.OswaldE)
	}
	maxFuseDiam := 0.0
	for _, f := range evalM.Geometry.Fuselages {
		for _, s := range f.Sections {
			if s.Width > maxFuseDiam {
				maxFuseDiam = s.Width
			}
		}
	}
	dfOverB := 0.0
	if evalM.Ref.BRef > 1e-6 && maxFuseDiam > 0 {
		dfOverB = math.Min(maxFuseDiam/evalM.Ref.BRef, 0.35)
	}
	kFuse := 1.0 - 2.0*dfOverB*dfOverB
	kVisc := 0.90
	if evalM.Meta.Classification == "uav" {
		kVisc = 0.93
	}
	eAircraft := math.Max(0.65, math.Min(0.96, eInv*kFuse*kVisc))
	st.OswaldE = finiteOrZero(eAircraft)

	ldMax := finiteOrZero(rep.L0.LDMax)
	if hwDeltas.DeltaCD0 > 0 && rep.L0.CD0Total > 0 && cd0 > 0 {
		ldMax = rep.L0.LDMax * math.Sqrt(rep.L0.CD0Total/cd0)
	}
	st.LDMax = finiteOrZero(ldMax)

	if rep.Transonic != nil {
		st.Mdd = finiteOrZero(rep.Transonic.Mdd)
		st.InBuffet = rep.Transonic.InBuffet
	}
	if rep.Polhamus != nil {
		st.PolhamusCLPot = finiteOrZero(rep.Polhamus.CLPotential)
		st.PolhamusCLVort = finiteOrZero(rep.Polhamus.CLVortex)
		st.VortexBreakdown = rep.Polhamus.VortexBreakdown
	}
	if rep.L2 != nil {
		clAlpha := finiteOrZero(rep.L2.Derivs.CLAlpha)
		cmAlpha := finiteOrZero(rep.L2.Derivs.CmAlpha)
		st.CLAlpha = clAlpha
		st.CmAlpha = cmAlpha
		st.CnBeta = finiteOrZero(rep.L2.Derivs.CnBeta)
		st.ClBeta = finiteOrZero(rep.L2.Derivs.ClBeta)
		st.XNP = finiteOrZero(evalM.Ref.MRCCAD.X)
		if math.Abs(clAlpha) > 1e-4 {
			smFrac := -cmAlpha / clAlpha
			st.StaticMarginPct = finiteOrZero(smFrac * 100.0)
			st.XNP = finiteOrZero(evalM.Ref.MRCCAD.X + smFrac*evalM.Ref.CRef)
		}
		st.PanelDCp = rep.L2.PanelDCp
		if len(rep.L2.PanelDCp) > 0 {
			st.PanelSpanN = max(1, len(rep.L2.PanelDCp)/(2*st.PanelChordN))
		}
		st.SpanY = rep.L2.SpanLoad.Y
		st.SpanCl = rep.L2.SpanLoad.Cl
		st.ElapsedMs = float64(rep.L2.Diag.ElapsedNs) / 1e6
	}

	vlmMach := math.Min(0.82, mach)
	validAlpha := make([]float64, 0, len(alphas))
	validCL := make([]float64, 0, len(alphas))
	validCDi := make([]float64, 0, len(alphas))
	validCDTotal := make([]float64, 0, len(alphas))
	var failedAlphas []float64
	var firstPolarErr error
	for i, aDeg := range alphas {
		if i == 2 {
			validAlpha = append(validAlpha, aDeg)
			validCL = append(validCL, st.CruiseCL)
			validCDi = append(validCDi, st.CruiseCDi)
			validCDTotal = append(validCDTotal, cd0+cdw+st.CruiseCDi)
			continue
		}
		if rep.VLMMesh == nil {
			failedAlphas = append(failedAlphas, aDeg)
			if firstPolarErr == nil {
				firstPolarErr = fmt.Errorf("VLM mesh unavailable")
			}
			continue
		}
		aCfg := l2.Config{
			Mach:          vlmMach,
			Alpha:         aDeg * math.Pi / 180.0,
			ComputeDerivs: false,
		}
		var (
			sol *l2.Solution
			err error
		)
		if rep.VLMSolver != nil {
			sol, err = rep.VLMSolver.SolveConfig(aCfg)
		} else {
			sol, err = l2.Solve(ctx, rep.VLMMesh, aCfg)
		}
		if err != nil || sol == nil {
			failedAlphas = append(failedAlphas, aDeg)
			if firstPolarErr == nil {
				if err != nil {
					firstPolarErr = err
				} else {
					firstPolarErr = fmt.Errorf("empty VLM solution")
				}
			}
			continue
		}
		cl := finiteOrZero(sol.CL)
		cdi := finiteOrZero(sol.CDiTrefftz)
		validAlpha = append(validAlpha, aDeg)
		validCL = append(validCL, cl)
		validCDi = append(validCDi, cdi)
		validCDTotal = append(validCDTotal, cd0+cdw+cdi)
		if i == 1 {
			st.Cm0 = finiteOrZero(sol.Cm)
		}
	}
	st.AlphaDeg = validAlpha
	st.CL = validCL
	st.CDi = validCDi
	st.CDTotal = validCDTotal
	if len(failedAlphas) > 0 {
		st.FailedAlphas = failedAlphas
		st.SolverWarning = fmt.Sprintf("VLM polar omitted %d/%d failed alpha point(s): %v", len(failedAlphas), len(alphas), firstPolarErr)
	}

	if rep.VLMMesh != nil {
		if trimRes, err := geombridge.SolveStaticTrimWithSolver(ctx, rep.VLMMesh, rep.VLMSolver, cd0+cdw, geombridge.FlowCondition{
			Mach:      mach,
			AltitudeM: altM,
			AlphaRad:  4.0 * math.Pi / 180.0,
		}); err == nil && trimRes != nil {
			st.TrimAlphaDeg = finiteOrZero(trimRes.AlphaDeg)
			st.TrimDeflDeg = finiteOrZero(trimRes.ControlDeflDeg)
			st.TrimCL = finiteOrZero(trimRes.CLTrim)
			st.TrimCD = finiteOrZero(trimRes.CDTrim)
			st.TrimConverged = trimRes.Converged
			st.TrimSlotName = trimRes.ControlName
		}
	}
	return st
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
		preset, _ = manifest.FindPreset(defaultFallbackRefID())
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

// isUnpoweredModel reports whether m is a blank/scratch or wingless unpowered
// airframe with no configured propulsion specs and no installed engine hardware.
func isUnpoweredModel(m *model.AircraftModel, refID string, hw *hardware.HardwareLayout) bool {
	if m == nil {
		return false
	}
	if len(m.Propulsion) > 0 {
		return false
	}
	if hw != nil {
		for _, it := range hw.Items {
			if it.Category == hardware.CategoryEngine || it.ThrustSLkN > 0 {
				return false
			}
		}
	}
	if strings.EqualFold(strings.TrimSpace(refID), "blank") || strings.EqualFold(strings.TrimSpace(m.Meta.ID), "blank") {
		return true
	}
	for _, tag := range m.Meta.Tags {
		if strings.EqualFold(strings.TrimSpace(tag), "blank-scratch") {
			return true
		}
	}
	if len(m.Geometry.Wings) == 0 && !isBuiltInRefID(refID) {
		return true
	}
	return false
}

func computeLiveProp(m *model.AircraftModel, refID string, hw *hardware.HardwareLayout, mach, altM, pla float64) LivePropState {
	if isUnpoweredModel(m, refID, hw) {
		return LivePropState{
			EngineName:  "Unpowered",
			ArchLabel:   "none",
			Mach:        mach,
			AltM:        altM,
			PLA:         pla,
			NetThrustKN: 0,
		}
	}
	t0, p0, rho := prop.ISAQuick(altM)
	a0 := math.Sqrt(1.4 * 287.05 * t0)
	v0 := math.Max(mach*a0, 5.0)
	if m != nil && len(m.Propulsion) > 0 {
		primary := m.Propulsion[0]
		typ := strings.ToLower(strings.TrimSpace(primary.Type))
		switch {
		case strings.Contains(typ, "electric"):
			return computeElectricLiveProp(primary, mach, altM, pla, t0, rho, v0)
		case strings.Contains(typ, "rocket"):
			return computeRocketLiveProp(primary, mach, altM, pla, p0)
		case strings.Contains(typ, "piston"):
			return computePistonLiveProp(primary, primary.Name, mach, altM, pla, rho, v0)
		}
	}
	cfg, isPiston := engineCycleForAircraft(m, refID, hw)
	if isPiston {
		return computePistonLiveProp(model.PropulsionSpec{Name: cfg.Name, Type: "piston_prop", Count: 1}, cfg.Name, mach, altM, pla, rho, v0)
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
	propType := "turbofan"
	if cfg.Arch == prop.ArchTurboprop {
		propType = "turboprop"
	} else if cfg.Arch == prop.ArchTurbojet {
		propType = "turbojet"
	}
	return LivePropState{
		EngineName:   cfg.Name,
		ArchLabel:    string(cfg.Arch),
		PropType:     propType,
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

func computeLiveStructures(ctx context.Context, m *model.AircraftModel, adb *db.AeroDB, adbErr error) (*structbridge.AircraftStructuresReport, string) {
	if m == nil || len(m.Geometry.Wings) == 0 || geombridge.IsRocketModel(m) {
		return nil, ""
	}
	if adb == nil {
		if adbErr != nil {
			return nil, fmt.Sprintf("Structures solver skipped: AeroDB build failed: %v", adbErr)
		}
		return nil, "Structures solver skipped: AeroDB unavailable"
	}
	rep, err := structbridge.SizeAircraftStructures(ctx, m, adb, structbridge.SizingOptions{AutoSizeMoS: true})
	if err != nil {
		return nil, fmt.Sprintf("Structures sizing failed: %v", err)
	}
	return rep, ""
}
