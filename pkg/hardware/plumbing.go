package hardware

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/NullPunktsystems/Gongjang-core/pkg/materials"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

const (
	// Choked cruise/max-flow capture mass flux (kg/(s*m^2)) used to size
	// required intake capture area from engine airflow.
	inletMassFluxKgSM2 = 310.0

	// Unobstructed aft exhaust clearance threshold from fuselage xMax (m).
	exhaustClearanceLimitM = 1.2

	// Nominal fuel transfer velocity inside braided Ti-6Al-4V lines (m/s).
	fuelLineFlowVelMS = 3.5

	// Exhaust plume thermal impingement constants.
	plumeAmbientTempK      = 300.0
	plumeDryExitTempK      = 1050.0
	plumeABExitTempK       = 1950.0
	plumeHalfAngleDeg      = 7.5
	plumeShroudGapLimitM   = 0.12
	plumeHardwareTempLimK  = 500.0
	plumeHardwareMeltTempK = 750.0
)

// AirTunnelRoute describes the air-breathing intake duct connection and
// MIL-E-5008B pressure recovery for a single non-electric engine.
type AirTunnelRoute struct {
	EngineID         string        `json:"engine_id"`
	IntakeID         string        `json:"intake_id,omitempty"`
	Connected        bool          `json:"connected"`
	ExternalPod      bool          `json:"external_pod,omitempty"`
	CaptureAreaM2    float64       `json:"capture_area_m2"`
	RequiredAreaM2   float64       `json:"required_area_m2"`
	AreaRatio        float64       `json:"area_ratio"`
	DuctBendDeg      float64       `json:"duct_bend_deg"`
	DuctLengthM      float64       `json:"duct_length_m"`
	InletRecoveryEta float64       `json:"inlet_recovery_eta"`
	ThrustScale      float64       `json:"thrust_scale"`
	TSFCFactor       float64       `json:"tsfc_factor"`
	Waypoints        []math3d.Vec3 `json:"waypoints,omitempty"`
}

// ExhaustPlumeHazard describes a thermal impingement or shroud-seal hazard
// along a jet engine's direct aft exhaust heatbeam path.
type ExhaustPlumeHazard struct {
	EngineID       string      `json:"engine_id"`
	Kind           string      `json:"kind"` // "shroud_gap", "airframe_wing", "airframe_body", "hardware_item"
	TargetID       string      `json:"target_id"`
	TargetKind     string      `json:"target_kind"`
	ImpingementX   float64     `json:"impingement_x_m"`
	ImpingementCAD math3d.Vec3 `json:"impingement_cad_m"`
	PlumeTempK     float64     `json:"plume_temp_k"`
	MaterialLimitK float64     `json:"material_limit_k"`
	MaterialMeltK  float64     `json:"material_melt_k"`
	MeltsMetal     bool        `json:"melts_metal"`
	GapM           float64     `json:"gap_m,omitempty"`
	FixHint        string      `json:"fix_hint"`
}

// ExhaustRoute describes the exhaust exit path, tailpipe clearance, and thermal
// plume cone for a non-electric engine.
type ExhaustRoute struct {
	EngineID          string               `json:"engine_id"`
	ExhaustID         string               `json:"exhaust_id,omitempty"`
	IsJetEngine       bool                 `json:"is_jet_engine"`
	Unobstructed      bool                 `json:"unobstructed"`
	ExternalPod       bool                 `json:"external_pod,omitempty"`
	ExitClearanceM    float64              `json:"exit_clearance_m"`
	ShroudGapM        float64              `json:"shroud_gap_m,omitempty"`
	PlumeOriginCAD    math3d.Vec3          `json:"plume_origin_cad_m,omitempty"`
	PlumeExitRadiusM  float64              `json:"plume_exit_radius_m,omitempty"`
	PlumePeakTempK    float64              `json:"plume_peak_temp_k,omitempty"`
	PlumeHalfAngleDeg float64              `json:"plume_half_angle_deg,omitempty"`
	PlumeLengthM      float64              `json:"plume_length_m,omitempty"`
	PlumeHazards      []ExhaustPlumeHazard `json:"plume_hazards,omitempty"`
	Waypoints         []math3d.Vec3        `json:"waypoints,omitempty"`
}

// FuelPipeRoute describes an auto-routed 3D fuel transfer line from a fuel
// tank to an air-breathing engine.
type FuelPipeRoute struct {
	FromID      string        `json:"from_id"`
	ToID        string        `json:"to_id"`
	Waypoints   []math3d.Vec3 `json:"waypoints"`
	LengthM     float64       `json:"length_m"`
	PipeODmm    float64       `json:"pipe_od_mm"`
	MaxFlowLMin float64       `json:"max_flow_l_min"`
}

// PropulsionPlumbingReport summarizes engine air-intake tunnels, exhaust exit
// clearance, thermal plume impingement hazards, 3D fuel pipe routes, and
// coupled inlet pressure recovery.
type PropulsionPlumbingReport struct {
	Mach                 float64              `json:"mach"`
	EngineCount          int                  `json:"engine_count"`
	AirBreathingCount    int                  `json:"air_breathing_count"`
	FuelTankCount        int                  `json:"fuel_tank_count"`
	TotalFuelCapacityKg  float64              `json:"total_fuel_capacity_kg"`
	AirTunnels           []AirTunnelRoute     `json:"air_tunnels"`
	Exhausts             []ExhaustRoute       `json:"exhausts"`
	PlumeHazards         []ExhaustPlumeHazard `json:"plume_hazards"`
	FuelPipes            []FuelPipeRoute      `json:"fuel_pipes"`
	InletRecoveryEta     float64              `json:"inlet_recovery_eta"`
	InstalledThrustScale float64              `json:"installed_thrust_scale"`
	TSFCFactor           float64              `json:"tsfc_factor"`
	Summary              []string             `json:"summary"`
}

// ComputePropulsionPlumbing matches every non-electric engine against installed
// intake tunnels and exhaust shrouds, computes MIL-E-5008B inlet pressure
// recovery with bend and capture-area losses, and auto-routes 3D fuel pipes.
func ComputePropulsionPlumbing(m *model.AircraftModel, layout *HardwareLayout, mach float64) PropulsionPlumbingReport {
	if !isFinite(mach) || mach < 0 {
		mach = 0
	}
	rep := PropulsionPlumbingReport{
		Mach:                 mach,
		AirTunnels:           []AirTunnelRoute{},
		Exhausts:             []ExhaustRoute{},
		PlumeHazards:         []ExhaustPlumeHazard{},
		FuelPipes:            []FuelPipeRoute{},
		InletRecoveryEta:     1.0,
		InstalledThrustScale: 1.0,
		TSFCFactor:           1.0,
		Summary:              []string{},
	}
	if layout == nil || len(layout.Items) == 0 {
		return rep
	}

	_, _, fuseXMax, _, hasFuse := primaryFuselageBounds(m)

	var engines []HardwareItem
	var intakes []HardwareItem
	var exhausts []HardwareItem
	var tanks []HardwareItem
	manifoldODmm := 0.0

	for _, it := range layout.Items {
		switch it.Category {
		case CategoryEngine:
			rep.EngineCount += it.InstanceCount()
			if !isElectricEngine(it) {
				engines = append(engines, it)
				rep.AirBreathingCount += it.InstanceCount()
			}
		case CategoryInletNozzle:
			if isExhaustItem(it) {
				exhausts = append(exhausts, it)
			} else {
				intakes = append(intakes, it)
			}
		case CategoryFuel:
			if isFinite(it.FuelCapacityKg) && it.FuelCapacityKg > 0 {
				tanks = append(tanks, it)
				rep.FuelTankCount += it.InstanceCount()
				rep.TotalFuelCapacityKg += it.FuelCapacityKg * float64(it.InstanceCount())
			}
			if e, ok := Lookup(it.CatalogID); ok && e.PipeODmm > manifoldODmm {
				manifoldODmm = e.PipeODmm
			}
		}
	}

	if len(engines) == 0 {
		return rep
	}

	etaMIL := milE5008BRecovery(mach)

	// Count total internal air-breathing engine instances and total installed intake instances
	// to apportion shared intake area fairly across engines.
	internalEngines := 0
	totalThrustKN := 0.0
	for _, eng := range engines {
		cnt := eng.InstanceCount()
		totalThrustKN += sanitizeNonNeg(eng.ThrustSLkN) * float64(cnt)
		if eng.Mount != MountExternal {
			internalEngines += cnt
		}
	}

	totalIntakeArea := 0.0
	weightedBend := 0.0
	for _, in := range intakes {
		area, bend, _ := intakeDuctSpecs(in)
		cnt := float64(in.InstanceCount())
		totalIntakeArea += area * cnt
		weightedBend += bend * area * cnt
	}
	avgBendDeg := 0.0
	if totalIntakeArea > 1e-9 {
		avgBendDeg = weightedBend / totalIntakeArea
	}

	var sumWeight, sumEta, sumThrustScale, sumTSFC float64

	for _, eng := range engines {
		engCnt := eng.InstanceCount()
		reqArea := requiredEngineCaptureArea(eng)
		weight := math.Max(sanitizeNonNeg(eng.ThrustSLkN), 1.0) * float64(engCnt)

		tunnel := evaluateAirTunnel(
			eng,
			intakes,
			internalEngines,
			totalIntakeArea,
			avgBendDeg,
			reqArea,
			etaMIL,
		)
		rep.AirTunnels = append(rep.AirTunnels, tunnel)

		sumWeight += weight
		sumEta += tunnel.InletRecoveryEta * weight
		sumThrustScale += tunnel.ThrustScale * weight
		sumTSFC += tunnel.TSFCFactor * weight

		ex := evaluateExhaustRoute(m, layout, eng, exhausts, fuseXMax, hasFuse)
		rep.Exhausts = append(rep.Exhausts, ex)
		if len(ex.PlumeHazards) > 0 {
			rep.PlumeHazards = append(rep.PlumeHazards, ex.PlumeHazards...)
		}
	}

	if sumWeight > 0 {
		rep.InletRecoveryEta = sumEta / sumWeight
		rep.InstalledThrustScale = clampFloat(sumThrustScale/sumWeight, 0.55, 1.02)
		rep.TSFCFactor = clampFloat(sumTSFC/sumWeight, 0.98, 1.45)
	}

	pipeOD := resolveFuelPipeODmm(manifoldODmm, totalThrustKN)
	maxFlowLMin := fuelPipeMaxFlowLMin(pipeOD)
	for _, tank := range tanks {
		tankCenters := tank.InstanceCenters()
		for ti, pTank := range tankCenters {
			fromID := instanceLabel(tank.ID, ti, len(tankCenters))
			for _, eng := range engines {
				engCenters := eng.InstanceCenters()
				for ei, pEng := range engCenters {
					toID := instanceLabel(eng.ID, ei, len(engCenters))
					rep.FuelPipes = append(rep.FuelPipes, buildFuelPipeRoute(fromID, toID, pTank, pEng, pipeOD, maxFlowLMin))
				}
			}
		}
	}

	rep.Summary = []string{
		fmt.Sprintf(
			"Inlet Recovery (M=%.2f): eta_R=%.3f, ThrustScale=%.3f, TSFC=%.3fx",
			mach,
			rep.InletRecoveryEta,
			rep.InstalledThrustScale,
			rep.TSFCFactor,
		),
		fmt.Sprintf(
			"Plumbing: %d air-breathing engine(s), %d intake duct(s), %d fuel tank(s) (%.0f kg), %d fuel line(s) (OD %.0f mm)",
			rep.AirBreathingCount,
			len(intakes),
			rep.FuelTankCount,
			rep.TotalFuelCapacityKg,
			len(rep.FuelPipes),
			pipeOD,
		),
	}

	return rep
}

func evaluateAirTunnel(
	eng HardwareItem,
	intakes []HardwareItem,
	internalEngines int,
	totalIntakeArea float64,
	avgBendDeg float64,
	reqArea float64,
	etaMIL float64,
) AirTunnelRoute {
	if eng.Mount == MountExternal {
		eta := clampFloat(etaMIL*0.985, 0.50, 1.0)
		thrustScale := clampFloat(1.0-1.35*(1.0-eta), 0.55, 1.02)
		tsfc := clampFloat(1.0+0.85*(1.0-eta), 0.98, 1.45)
		inletFace := math3d.Vec3{
			X: eng.PositionCAD.X - 0.5*math.Abs(eng.LengthM),
			Y: eng.PositionCAD.Y,
			Z: eng.PositionCAD.Z,
		}
		return AirTunnelRoute{
			EngineID:         eng.ID,
			Connected:        true,
			ExternalPod:      true,
			CaptureAreaM2:    reqArea,
			RequiredAreaM2:   reqArea,
			AreaRatio:        1.0,
			DuctBendDeg:      0.0,
			DuctLengthM:      0.25 * math.Abs(eng.LengthM),
			InletRecoveryEta: eta,
			ThrustScale:      thrustScale,
			TSFCFactor:       tsfc,
			Waypoints:        []math3d.Vec3{inletFace, eng.PositionCAD},
		}
	}

	if len(intakes) == 0 {
		return AirTunnelRoute{
			EngineID:         eng.ID,
			Connected:        false,
			CaptureAreaM2:    0,
			RequiredAreaM2:   reqArea,
			AreaRatio:        0,
			InletRecoveryEta: 0.55,
			ThrustScale:      0.55,
			TSFCFactor:       1.45,
		}
	}

	best := nearestItem(eng.PositionCAD, intakes)
	_, bestBend, bestLen := intakeDuctSpecs(best)

	// Apportion total available intake capture area across internal engines.
	denom := math.Max(float64(internalEngines), 1.0)
	availArea := totalIntakeArea / denom
	bendDeg := bestBend
	if avgBendDeg > 0 && len(intakes) > 1 {
		bendDeg = avgBendDeg
	}

	areaRatio := 1.0
	if reqArea > 1e-6 {
		areaRatio = availArea / reqArea
	}

	bendLoss := clampFloat(1.0-0.0022*bendDeg, 0.65, 1.0)
	areaFactor := 1.0
	if areaRatio < 1.0 {
		areaFactor = 0.55 + 0.45*areaRatio
	}
	eta := clampFloat(etaMIL*bendLoss*areaFactor, 0.50, 1.0)

	ramBonus := 0.0
	if areaRatio > 1.0 && eta > 0.90 {
		ramBonus = math.Min(0.02, 0.02*(areaRatio-1.0))
	}
	thrustScale := clampFloat(1.0-1.35*(1.0-eta)+ramBonus, 0.55, 1.02)
	tsfc := clampFloat(1.0+0.85*(1.0-eta)-0.5*ramBonus, 0.98, 1.45)

	inletEntry := math3d.Vec3{
		X: best.PositionCAD.X - 0.5*math.Abs(best.LengthM),
		Y: best.PositionCAD.Y,
		Z: best.PositionCAD.Z,
	}
	engFace := math3d.Vec3{
		X: eng.PositionCAD.X - 0.5*math.Abs(eng.LengthM),
		Y: eng.PositionCAD.Y,
		Z: eng.PositionCAD.Z,
	}

	return AirTunnelRoute{
		EngineID:         eng.ID,
		IntakeID:         best.ID,
		Connected:        true,
		CaptureAreaM2:    availArea,
		RequiredAreaM2:   reqArea,
		AreaRatio:        areaRatio,
		DuctBendDeg:      bendDeg,
		DuctLengthM:      bestLen,
		InletRecoveryEta: eta,
		ThrustScale:      thrustScale,
		TSFCFactor:       tsfc,
		Waypoints:        []math3d.Vec3{inletEntry, best.PositionCAD, engFace},
	}
}

func evaluateExhaustRoute(
	m *model.AircraftModel,
	layout *HardwareLayout,
	eng HardwareItem,
	exhausts []HardwareItem,
	fuseXMax float64,
	hasFuse bool,
) ExhaustRoute {
	isJet := isJetEngine(eng)
	engAft := math3d.Vec3{
		X: eng.PositionCAD.X + 0.5*math.Abs(eng.LengthM),
		Y: eng.PositionCAD.Y,
		Z: eng.PositionCAD.Z,
	}

	var route ExhaustRoute
	if eng.Mount == MountExternal {
		route = ExhaustRoute{
			EngineID:       eng.ID,
			IsJetEngine:    isJet,
			Unobstructed:   true,
			ExternalPod:    true,
			ExitClearanceM: 0,
			Waypoints:      []math3d.Vec3{eng.PositionCAD, engAft},
		}
	} else {
		clearance := 0.0
		if hasFuse {
			clearance = sanitizeNonNeg(fuseXMax - engAft.X)
		}
		if len(exhausts) > 0 {
			best := nearestItem(engAft, exhausts)
			exExit := math3d.Vec3{
				X: best.PositionCAD.X + 0.5*math.Abs(best.LengthM),
				Y: best.PositionCAD.Y,
				Z: best.PositionCAD.Z,
			}
			route = ExhaustRoute{
				EngineID:       eng.ID,
				ExhaustID:      best.ID,
				IsJetEngine:    isJet,
				Unobstructed:   true,
				ExitClearanceM: clearance,
				Waypoints:      []math3d.Vec3{engAft, best.PositionCAD, exExit},
			}
		} else {
			unobstructed := !hasFuse || clearance <= exhaustClearanceLimitM
			route = ExhaustRoute{
				EngineID:       eng.ID,
				IsJetEngine:    isJet,
				Unobstructed:   unobstructed,
				ExitClearanceM: clearance,
				Waypoints:      []math3d.Vec3{eng.PositionCAD, engAft},
			}
		}
	}

	if isJet {
		evaluateExhaustPlume(m, layout, eng, exhausts, &route)
	}
	return route
}

func isAfterburningEngine(eng HardwareItem) bool {
	if e, ok := Lookup(eng.CatalogID); ok && e.ABThrustKN > e.DryThrustKN+1e-3 {
		return true
	}
	s := strings.ToLower(eng.CatalogID + " " + eng.ID + " " + eng.Name)
	for _, tok := range []string{"afterburn", "_ab", " ab", "m88", "f135", "f110", "f119", "f414", "ej200", "al31", "rd33"} {
		if strings.Contains(s, tok) {
			return true
		}
	}
	return false
}

func resolveAirframeMaterialTemps(m *model.AircraftModel) (serviceK, meltK float64, label string) {
	// Default aerospace alloy: Al-7075.
	serviceK, meltK, label = 475.0, 750.0, "Al-7075"
	if m == nil {
		return serviceK, meltK, label
	}
	raw := strings.TrimSpace(m.Structure.MaterialSpec)
	if raw == "" {
		return serviceK, meltK, label
	}
	low := strings.ToLower(raw)
	switch {
	case strings.Contains(low, "inconel") || strings.Contains(low, "718") || strings.Contains(low, "nickel"):
		return 1050.0, 1533.0, "Inconel-718"
	case strings.Contains(low, "ti-6al-4v") || strings.Contains(low, "ti6al4v") || strings.Contains(low, "titanium") || strings.Contains(low, "4911"):
		return 870.0, 1877.0, "Ti-6Al-4V"
	case strings.Contains(low, "cfrp") || strings.Contains(low, "carbon") || strings.Contains(low, "composite") || strings.Contains(low, "graphite"):
		return 450.0, 610.0, "CFRP"
	case strings.Contains(low, "steel") || strings.Contains(low, "17-4"):
		return 750.0, 1670.0, "Steel"
	case strings.Contains(low, "7075") || strings.Contains(low, "2024") || strings.Contains(low, "6061") || strings.Contains(low, "alum") || strings.Contains(low, "4045"):
		return 475.0, 750.0, "Al-7075"
	}
	if mat, ok := materials.Lookup(low); ok && isFinite(mat.MaxTempK) && mat.MaxTempK > 300 {
		return mat.MaxTempK, mat.MaxTempK * 1.55, mat.Name
	}
	return serviceK, meltK, label
}

func plumeTempAt(exitTempK, diameterM, r0, tanHalf, dx, radialR float64) float64 {
	if dx < 0 || diameterM <= 1e-6 {
		return plumeAmbientTempK
	}
	rCone := r0 + dx*tanHalf
	if rCone <= 1e-6 || radialR > rCone {
		return plumeAmbientTempK
	}
	tCore := plumeAmbientTempK + (exitTempK-plumeAmbientTempK)/(1.0+0.22*dx/diameterM)
	ratio := radialR / rCone
	return plumeAmbientTempK + (tCore-plumeAmbientTempK)*math.Exp(-1.8*ratio*ratio)
}

func evaluateExhaustPlume(
	m *model.AircraftModel,
	layout *HardwareLayout,
	eng HardwareItem,
	exhausts []HardwareItem,
	route *ExhaustRoute,
) {
	w := math.Abs(eng.WidthM)
	h := math.Abs(eng.HeightM)
	diam := math.Max(0.15, math.Min(w, h))
	r0 := 0.42 * diam
	tanHalf := math.Tan(plumeHalfAngleDeg * math.Pi / 180.0)
	plumeLen := math.Max(4.5, 6.5*diam)

	exitTempK := plumeDryExitTempK
	if isAfterburningEngine(eng) {
		exitTempK = plumeABExitTempK
	}
	serviceK, meltK, matLabel := resolveAirframeMaterialTemps(m)

	engBoxes := eng.InstanceBBoxes()
	engCenters := eng.InstanceCenters()
	if len(engBoxes) == 0 {
		return
	}

	route.PlumeOriginCAD = math3d.Vec3{X: engBoxes[0].Max.X, Y: engCenters[0].Y, Z: engCenters[0].Z}
	route.PlumeExitRadiusM = r0
	route.PlumePeakTempK = exitTempK
	route.PlumeHalfAngleDeg = plumeHalfAngleDeg
	route.PlumeLengthM = plumeLen

	for ei, engBB := range engBoxes {
		engC := engCenters[ei]
		engLabel := instanceLabel(eng.ID, ei, len(engBoxes))
		xExit := engBB.Max.X
		y0, z0 := engC.Y, engC.Z
		freePlumeX := xExit

		// 1. Engine-to-shroud seal gap check.
		matchedShroudID, matchedShroudBB, hasShroud := matchEngineShroud(engBB, engC, diam, exhausts)
		if hasShroud {
			gap := matchedShroudBB.Min.X - engBB.Max.X
			if gap > route.ShroudGapM {
				route.ShroudGapM = sanitizeNonNeg(gap)
			}
			if gap > plumeShroudGapLimitM {
				route.PlumeHazards = append(route.PlumeHazards, ExhaustPlumeHazard{
					EngineID:       engLabel,
					Kind:           "shroud_gap",
					TargetID:       matchedShroudID,
					TargetKind:     "shroud",
					ImpingementX:   xExit,
					ImpingementCAD: math3d.Vec3{X: xExit, Y: y0, Z: z0},
					PlumeTempK:     exitTempK,
					MaterialLimitK: serviceK,
					MaterialMeltK:  meltK,
					MeltsMetal:     false,
					GapM:           gap,
					FixHint: fmt.Sprintf(
						"%.0f mm gap between %s nozzle and %s leaks %.0f K gas into bay; mate %s directly into engine (shift forward %.1f cm)",
						gap*1000.0, engLabel, matchedShroudID, exitTempK, matchedShroudID, gap*100.0,
					),
				})
			}
			// Hot gas flows inside the mated nozzle/shroud before expanding into free air.
			if matchedShroudBB.Max.X > freePlumeX {
				freePlumeX = matchedShroudBB.Max.X
			}
		}

		// When an internal engine is enclosed inside its own fuselage/nacelle
		// discharging out the aft end, the exhaust is ducted to the body exit
		// plane before expanding as a free-jet plume.
		if m != nil && eng.Mount != MountExternal {
			for _, fs := range m.Geometry.Fuselages {
				if len(fs.Sections) < 2 || !pointInsideFuselage(fs, engC, -0.05) {
					continue
				}
				fMinX := fs.OriginCAD.X + fs.Sections[0].StationX
				fMaxX := fs.OriginCAD.X + fs.Sections[len(fs.Sections)-1].StationX
				if fMaxX < fMinX {
					fMaxX = fMinX
				}
				if (fs.OpenAft || fMaxX-freePlumeX <= 1.5) && fMaxX > freePlumeX {
					freePlumeX = fMaxX
				}
			}
		}

		// 2a. Downstream airframe wings / tails / stabilators.
		if m != nil {
			for _, ws := range m.Geometry.Wings {
				if h, ok := checkWingPlumeImpingement(ws, engLabel, freePlumeX, y0, z0, diam, r0, tanHalf, plumeLen, exitTempK, serviceK, meltK, matLabel); ok {
					route.PlumeHazards = append(route.PlumeHazards, h)
				}
			}
			// 2b. Downstream fuselages / secondary bodies / tail stings.
			for _, fs := range m.Geometry.Fuselages {
				if h, ok := checkFuselagePlumeImpingement(fs, engLabel, engC, freePlumeX, y0, z0, diam, r0, tanHalf, plumeLen, exitTempK, serviceK, meltK, matLabel); ok {
					route.PlumeHazards = append(route.PlumeHazards, h)
				}
			}
		}

		// 3. Downstream hardware items (weapons, actuators, sensors, tanks).
		if layout != nil {
			for _, other := range layout.Items {
				if other.ID == eng.ID || isExhaustItem(other) {
					continue
				}
				for oi, otherBB := range other.InstanceBBoxes() {
					targetID := instanceLabel(other.ID, oi, other.InstanceCount())
					if h, ok := checkHardwarePlumeImpingement(other, targetID, otherBB, engLabel, freePlumeX, y0, z0, diam, r0, tanHalf, plumeLen, exitTempK); ok {
						route.PlumeHazards = append(route.PlumeHazards, h)
					}
				}
			}
		}
	}
}

func matchEngineShroud(
	engBB math3d.BBox3,
	engC math3d.Vec3,
	diam float64,
	exhausts []HardwareItem,
) (string, math3d.BBox3, bool) {
	if len(exhausts) == 0 {
		return "", math3d.BBox3{}, false
	}
	maxLatTol := math.Max(0.75, diam*0.9)
	bestDist := math.Inf(1)
	var bestID string
	var bestBB math3d.BBox3
	found := false
	for _, ex := range exhausts {
		exBoxes := ex.InstanceBBoxes()
		exCenters := ex.InstanceCenters()
		for i, exBB := range exBoxes {
			exC := exCenters[i]
			if exBB.Max.X <= engC.X {
				continue
			}
			latDist := math.Hypot(exC.Y-engC.Y, exC.Z-engC.Z)
			if latDist > maxLatTol {
				continue
			}
			dx := math.Abs(exBB.Min.X - engBB.Max.X)
			score := dx + latDist
			if score < bestDist {
				bestDist = score
				bestID = instanceLabel(ex.ID, i, len(exBoxes))
				bestBB = exBB
				found = true
			}
		}
	}
	return bestID, bestBB, found
}

type plumeWingStrip struct {
	le0, le1 math3d.Vec3
	c0, c1   float64
	ht0, ht1 float64
	ny, nz   float64
}

func plumeWingStrips(w model.WingSpec) []plumeWingStrip {
	if len(w.Sections) < 2 {
		return nil
	}
	n := len(w.Sections)
	dih := make([]float64, n)
	allZero := true
	for i, sec := range w.Sections {
		dih[i] = sec.Dihedral
		if math.Abs(sec.Dihedral) >= 1e-9 {
			allZero = false
		}
	}
	role := strings.ToLower(strings.TrimSpace(w.Role))
	if allZero {
		if role == "vstab" || (role == "vtail" && !w.Symmetric) {
			for i := range dih {
				dih[i] = math.Pi * 0.5
			}
		} else if role == "vtail" && w.Symmetric {
			for i := range dih {
				dih[i] = math.Pi * 0.25
			}
		}
	} else {
		if n >= 2 && math.Abs(dih[0]) < 1e-9 && math.Abs(dih[1]) >= 1e-9 {
			dih[0] = dih[1]
		}
		if n == 2 && math.Abs(dih[1]) < 1e-9 && math.Abs(dih[0]) >= 1e-9 {
			dih[1] = dih[0]
		}
	}

	les := make([]math3d.Vec3, n)
	hts := make([]float64, n)
	for i, sec := range w.Sections {
		sinD, cosD := math.Sincos(dih[i])
		if i == 0 {
			les[0] = math3d.Vec3{
				X: w.OriginCAD.X,
				Y: w.OriginCAD.Y + sec.SpanY*cosD,
				Z: w.OriginCAD.Z + sec.SpanY*sinD,
			}.Add(sec.OffsetCAD)
		} else {
			prev := w.Sections[i-1]
			ds := sec.SpanY - prev.SpanY
			dxLE := ds*math.Tan(sec.SweepRad) + sec.SweepFrac*(prev.Chord-sec.Chord)
			les[i] = math3d.Vec3{
				X: les[i-1].X + dxLE,
				Y: les[i-1].Y + ds*cosD,
				Z: les[i-1].Z + ds*sinD,
			}.Add(sec.OffsetCAD)
		}
		hts[i] = 0.5 * plumeAirfoilThicknessRatio(sec.Airfoil) * sec.Chord
	}

	capCount := n - 1
	if w.Symmetric {
		capCount *= 2
	}
	strips := make([]plumeWingStrip, 0, capCount)
	for i := 1; i < n; i++ {
		sinD, cosD := math.Sincos(dih[i])
		st := plumeWingStrip{
			le0: les[i-1],
			le1: les[i],
			c0:  w.Sections[i-1].Chord,
			c1:  w.Sections[i].Chord,
			ht0: hts[i-1],
			ht1: hts[i],
			ny:  -sinD,
			nz:  cosD,
		}
		strips = append(strips, st)
		if w.Symmetric {
			mLE0, mLE1 := st.le0, st.le1
			mLE0.Y = -mLE0.Y
			mLE1.Y = -mLE1.Y
			strips = append(strips, plumeWingStrip{
				le0: mLE0,
				le1: mLE1,
				c0:  st.c0,
				c1:  st.c1,
				ht0: st.ht0,
				ht1: st.ht1,
				ny:  sinD,
				nz:  cosD,
			})
		}
	}
	return strips
}

func plumeAirfoilThicknessRatio(af model.AirfoilSpec) float64 {
	if isFinite(af.ThickMax) && af.ThickMax > 0 {
		return af.ThickMax
	}
	code := strings.TrimSpace(af.Code)
	if len(code) >= 2 {
		if n, err := strconv.Atoi(code[len(code)-2:]); err == nil && n > 0 && n <= 40 {
			return float64(n) / 100.0
		}
	}
	return 0.10
}

func checkWingPlumeImpingement(
	ws model.WingSpec,
	engLabel string,
	xExit, y0, z0, diam, r0, tanHalf, plumeLen, exitTempK, serviceK, meltK float64,
	matLabel string,
) (ExhaustPlumeHazard, bool) {
	strips := plumeWingStrips(ws)
	if len(strips) == 0 {
		return ExhaustPlumeHazard{}, false
	}

	bestTemp := 0.0
	var bestPt math3d.Vec3
	bestRCone := 0.0
	bestR := 0.0

	const nSpan = 12
	const nChord = 6
	for _, st := range strips {
		xMin := math.Min(st.le0.X, st.le1.X)
		xMax := math.Max(st.le0.X+st.c0, st.le1.X+st.c1)
		if xMax <= xExit+0.05 || xMin >= xExit+plumeLen {
			continue
		}
		for si := 0; si <= nSpan; si++ {
			uS := float64(si) / float64(nSpan)
			leX := st.le0.X + uS*(st.le1.X-st.le0.X)
			leY := st.le0.Y + uS*(st.le1.Y-st.le0.Y)
			leZ := st.le0.Z + uS*(st.le1.Z-st.le0.Z)
			chord := st.c0 + uS*(st.c1-st.c0)
			ht := st.ht0 + uS*(st.ht1-st.ht0)
			for ci := 0; ci <= nChord; ci++ {
				uC := float64(ci) / float64(nChord)
				px := leX + uC*chord
				dx := px - xExit
				if dx < 0.05 || dx > plumeLen {
					continue
				}
				rCone := r0 + dx*tanHalf
				for _, sign := range [3]float64{0, -1, 1} {
					py := leY + sign*ht*st.ny
					pz := leZ + sign*ht*st.nz
					r := math.Hypot(py-y0, pz-z0)
					if r > rCone {
						continue
					}
					temp := plumeTempAt(exitTempK, diam, r0, tanHalf, dx, r)
					if temp > bestTemp {
						bestTemp = temp
						bestPt = math3d.Vec3{X: px, Y: py, Z: pz}
						bestRCone = rCone
						bestR = r
					}
				}
			}
		}
	}

	if bestTemp <= serviceK {
		return ExhaustPlumeHazard{}, false
	}

	targetID := strings.TrimSpace(ws.ID)
	if targetID == "" {
		targetID = "wing"
	}
	targetKind := strings.TrimSpace(ws.Role)
	if targetKind == "" {
		targetKind = "wing"
	}
	melts := bestTemp >= meltK || bestTemp > 1.35*serviceK
	clearCm := math.Max(10.0, (bestRCone-bestR+0.15)*100.0)
	return ExhaustPlumeHazard{
		EngineID:       engLabel,
		Kind:           "airframe_wing",
		TargetID:       targetID,
		TargetKind:     targetKind,
		ImpingementX:   bestPt.X,
		ImpingementCAD: bestPt,
		PlumeTempK:     bestTemp,
		MaterialLimitK: serviceK,
		MaterialMeltK:  meltK,
		MeltsMetal:     melts,
		FixHint: fmt.Sprintf(
			"Exhaust heatbeam from %s hits %s (%s) at X=%.2f m with %.0f K (> %.0f K %s limit); offset %s or engine laterally/vertically by %.0f cm or move nozzle aft of X=%.2f m",
			engLabel, targetID, targetKind, bestPt.X, bestTemp, serviceK, matLabel, targetID, clearCm, bestPt.X+0.15,
		),
	}, true
}

func checkFuselagePlumeImpingement(
	fs model.FuselageSpec,
	engLabel string,
	engCenter math3d.Vec3,
	xExit, y0, z0, diam, r0, tanHalf, plumeLen, exitTempK, serviceK, meltK float64,
	matLabel string,
) (ExhaustPlumeHazard, bool) {
	if len(fs.Sections) < 2 {
		return ExhaustPlumeHazard{}, false
	}
	fMinX := fs.OriginCAD.X + fs.Sections[0].StationX
	fMaxX := fs.OriginCAD.X + fs.Sections[len(fs.Sections)-1].StationX
	if fMaxX < fMinX {
		fMinX, fMaxX = fMaxX, fMinX
	}

	// Ignore the engine's own enclosing nacelle/fuselage discharging out its aft end.
	isOwnBody := pointInsideFuselage(fs, engCenter, -0.05)
	if isOwnBody && (fs.OpenAft || fMaxX-xExit <= 1.5) {
		return ExhaustPlumeHazard{}, false
	}

	xStart := math.Max(fMinX, xExit+0.15)
	xEnd := math.Min(fMaxX, xExit+plumeLen)
	if xEnd <= xStart {
		return ExhaustPlumeHazard{}, false
	}

	nSteps := int(math.Ceil((xEnd - xStart) / 0.15))
	if nSteps < 8 {
		nSteps = 8
	}

	bestTemp := 0.0
	var bestPt math3d.Vec3
	bestRCone := 0.0
	bestR := 0.0

	for i := 0; i <= nSteps; i++ {
		x := xStart + (xEnd-xStart)*float64(i)/float64(nSteps)
		ev := evalFuselageAt(fs, x)
		if !ev.valid || (ev.halfW <= 1e-4 && ev.halfH <= 1e-4) {
			continue
		}
		dx := x - xExit
		rCone := r0 + dx*tanHalf

		dy := y0 - ev.originY
		dz := z0 - ev.centerZ
		ry := math.Max(ev.halfW, 1e-4)
		rz := math.Max(ev.halfH, 1e-4)
		norm := math.Hypot(dy/ry, dz/rz)
		var r float64
		var hitY, hitZ float64
		if norm <= 1.0 {
			r = 0
			hitY, hitZ = y0, z0
		} else {
			r = math.Hypot(dy, dz) * (1.0 - 1.0/norm)
			hitY = ev.originY + dy/norm
			hitZ = ev.centerZ + dz/norm
		}
		if r > rCone {
			continue
		}
		temp := plumeTempAt(exitTempK, diam, r0, tanHalf, dx, r)
		if temp > bestTemp {
			bestTemp = temp
			bestPt = math3d.Vec3{X: x, Y: hitY, Z: hitZ}
			bestRCone = rCone
			bestR = r
		}
	}

	if bestTemp <= serviceK {
		return ExhaustPlumeHazard{}, false
	}

	targetID := strings.TrimSpace(fs.ID)
	if targetID == "" {
		targetID = "fuselage"
	}
	targetKind := strings.TrimSpace(fs.Role)
	if targetKind == "" {
		targetKind = "fuselage"
	}
	melts := bestTemp >= meltK || bestTemp > 1.35*serviceK
	clearCm := math.Max(10.0, (bestRCone-bestR+0.15)*100.0)
	return ExhaustPlumeHazard{
		EngineID:       engLabel,
		Kind:           "airframe_body",
		TargetID:       targetID,
		TargetKind:     targetKind,
		ImpingementX:   bestPt.X,
		ImpingementCAD: bestPt,
		PlumeTempK:     bestTemp,
		MaterialLimitK: serviceK,
		MaterialMeltK:  meltK,
		MeltsMetal:     melts,
		FixHint: fmt.Sprintf(
			"Exhaust heatbeam from %s impinges on %s (%s) at X=%.2f m with %.0f K (> %.0f K %s limit); offset engine/nozzle by %.0f cm or extend tailpipe aft of X=%.2f m",
			engLabel, targetID, targetKind, bestPt.X, bestTemp, serviceK, matLabel, clearCm, fMaxX,
		),
	}, true
}

func checkHardwarePlumeImpingement(
	other HardwareItem,
	targetID string,
	otherBB math3d.BBox3,
	engLabel string,
	xExit, y0, z0, diam, r0, tanHalf, plumeLen, exitTempK float64,
) (ExhaustPlumeHazard, bool) {
	if otherBB.Max.X <= xExit+0.05 || otherBB.Min.X >= xExit+plumeLen {
		return ExhaustPlumeHazard{}, false
	}
	xStart := math.Max(otherBB.Min.X, xExit+0.05)
	xEnd := math.Min(otherBB.Max.X, xExit+plumeLen)
	if xEnd < xStart {
		return ExhaustPlumeHazard{}, false
	}

	clampedY := clampFloat(y0, otherBB.Min.Y, otherBB.Max.Y)
	clampedZ := clampFloat(z0, otherBB.Min.Z, otherBB.Max.Z)
	r := math.Hypot(clampedY-y0, clampedZ-z0)

	// Because the exhaust cone expands with downstream distance dx, a hardware box
	// can clear the cone at its forward face xStart yet intersect the wider cone
	// before xEnd. Find the entry station xEnter and sample along [xEnter, xEnd]
	// to capture the peak impingement temperature.
	rConeEnd := r0 + (xEnd-xExit)*tanHalf
	if r > rConeEnd {
		return ExhaustPlumeHazard{}, false
	}
	xEnter := xStart
	if r > r0+(xStart-xExit)*tanHalf && tanHalf > 1e-9 {
		xEnter = math.Max(xStart, xExit+(r-r0)/tanHalf)
		if xEnter > xEnd {
			xEnter = xEnd
		}
	}

	const nSamples = 6
	bestTemp := 0.0
	bestX := xEnter
	bestRCone := r0 + (xEnter-xExit)*tanHalf
	for i := 0; i <= nSamples; i++ {
		x := xEnter
		if xEnd > xEnter {
			x = xEnter + (xEnd-xEnter)*float64(i)/float64(nSamples)
		}
		dx := x - xExit
		rc := r0 + dx*tanHalf
		if r > rc+1e-9 {
			continue
		}
		t := plumeTempAt(exitTempK, diam, r0, tanHalf, dx, r)
		if t > bestTemp {
			bestTemp = t
			bestX = x
			bestRCone = rc
		}
	}
	if bestTemp <= plumeHardwareTempLimK {
		return ExhaustPlumeHazard{}, false
	}
	melts := bestTemp >= plumeHardwareMeltTempK || bestTemp > 1.35*plumeHardwareTempLimK
	clearCm := math.Max(10.0, (bestRCone-r+0.15)*100.0)
	return ExhaustPlumeHazard{
		EngineID:       engLabel,
		Kind:           "hardware_item",
		TargetID:       targetID,
		TargetKind:     string(other.Category),
		ImpingementX:   bestX,
		ImpingementCAD: math3d.Vec3{X: bestX, Y: clampedY, Z: clampedZ},
		PlumeTempK:     bestTemp,
		MaterialLimitK: plumeHardwareTempLimK,
		MaterialMeltK:  plumeHardwareMeltTempK,
		MeltsMetal:     melts,
		FixHint: fmt.Sprintf(
			"Exhaust heatbeam from %s hits hardware %s at X=%.2f m with %.0f K (> %.0f K limit); move %s clear of plume by %.0f cm or forward of X=%.2f m",
			engLabel, targetID, bestX, bestTemp, plumeHardwareTempLimK, targetID, clearCm, xExit,
		),
	}, true
}

func instanceLabel(id string, idx, count int) string {
	if count <= 1 {
		return id
	}
	if idx == 0 {
		return id + "_R"
	}
	return id + "_L"
}

func buildFuelPipeRoute(fromID, toID string, p0, p3 math3d.Vec3, pipeODmm, maxFlowLMin float64) FuelPipeRoute {
	dx := p3.X - p0.X
	p1 := math3d.Vec3{X: p0.X + 0.25*dx, Y: p0.Y, Z: p0.Z}
	p2 := math3d.Vec3{X: p0.X + 0.75*dx, Y: p3.Y, Z: p3.Z}
	wps := []math3d.Vec3{p0, p1, p2, p3}

	var length float64
	for i := 0; i < len(wps)-1; i++ {
		length += wps[i].Dist(wps[i+1])
	}

	return FuelPipeRoute{
		FromID:      fromID,
		ToID:        toID,
		Waypoints:   wps,
		LengthM:     sanitizeNonNeg(length),
		PipeODmm:    pipeODmm,
		MaxFlowLMin: maxFlowLMin,
	}
}

// milE5008BRecovery computes standard MIL-E-5008B supersonic inlet total-pressure recovery.
func milE5008BRecovery(mach float64) float64 {
	if mach <= 1.0 {
		return 1.0
	}
	if mach <= 5.0 {
		return clampFloat(1.0-0.075*math.Pow(mach-1.0, 1.35), 0.15, 1.0)
	}
	return clampFloat(800.0/(math.Pow(mach, 4)+935.0), 0.05, 1.0)
}

func isElectricEngine(it HardwareItem) bool {
	id := strings.ToLower(it.CatalogID + " " + it.ID)
	if strings.Contains(id, "emrax") || strings.Contains(id, "electric") {
		return true
	}
	name := strings.ToLower(it.Name)
	return strings.Contains(name, "electric motor") ||
		strings.Contains(name, "brushless") ||
		strings.Contains(name, "evtol")
}

func isJetEngine(it HardwareItem) bool {
	if isElectricEngine(it) {
		return false
	}
	if e, ok := Lookup(it.CatalogID); ok {
		if e.NozzleStyle == NozzleTurboprop || e.NozzleStyle == NozzlePistonProp {
			return false
		}
	}
	s := strings.ToLower(it.CatalogID + " " + it.ID + " " + it.Name)
	if strings.Contains(s, "piston") || strings.Contains(s, "turboprop") || strings.Contains(s, "rotax") || strings.Contains(s, "pt6") {
		return false
	}
	return true
}

func isExhaustItem(it HardwareItem) bool {
	s := strings.ToLower(it.CatalogID + " " + it.ID + " " + it.Name)
	return strings.Contains(s, "nozzle") ||
		strings.Contains(s, "exhaust") ||
		strings.Contains(s, "tailpipe") ||
		strings.Contains(s, "shroud")
}

func intakeDuctSpecs(it HardwareItem) (captureAreaM2, bendDeg, lengthM float64) {
	if isFinite(it.CaptureAreaM2) && it.CaptureAreaM2 > 0 {
		captureAreaM2 = it.CaptureAreaM2
	}
	if isFinite(it.DuctBendDeg) && it.DuctBendDeg > 0 {
		bendDeg = it.DuctBendDeg
	}
	lengthM = sanitizeNonNeg(it.LengthM)

	if e, ok := Lookup(it.CatalogID); ok {
		if captureAreaM2 <= 0 && e.CaptureAreaM2 > 0 {
			captureAreaM2 = e.CaptureAreaM2
		}
		if bendDeg <= 0 && e.DuctBendDeg > 0 {
			bendDeg = e.DuctBendDeg
		}
		if e.DuctLengthM > 0 {
			lengthM = e.DuctLengthM
		}
		// Legacy inlet entries that predate CaptureAreaM2/DuctBendDeg fields.
		if e.CaptureAreaM2 == 0 && e.DuctBendDeg == 0 {
			if captureAreaM2 <= 0 && e.WidthM > 0 && e.HeightM > 0 {
				captureAreaM2 = 0.75 * e.WidthM * e.HeightM
			}
			if bendDeg == 0 {
				switch strings.ToLower(e.ID) {
				case "dsi_s_duct":
					bendDeg = 22.0
				case "caret_inlet":
					bendDeg = 16.0
				case "pitot_inlet":
					bendDeg = 6.0
				default:
					bendDeg = 12.0
				}
			}
		}
	}
	if captureAreaM2 <= 0 {
		w := sanitizeNonNeg(it.WidthM)
		h := sanitizeNonNeg(it.HeightM)
		if w > 0 && h > 0 {
			captureAreaM2 = 0.75 * w * h
		} else {
			captureAreaM2 = 0.30
		}
	}
	if lengthM <= 0 {
		lengthM = 2.0
	}
	return captureAreaM2, bendDeg, lengthM
}

func requiredEngineCaptureArea(eng HardwareItem) float64 {
	if e, ok := Lookup(eng.CatalogID); ok && e.MassFlowKgS > 0 {
		return clampFloat(e.MassFlowKgS/inletMassFluxKgSM2, 0.05, 4.0)
	}
	thrust := sanitizeNonNeg(eng.ThrustSLkN)
	if thrust > 0 {
		return clampFloat(0.0028*thrust, 0.05, 4.0)
	}
	return 0.25
}

func nearestItem(target math3d.Vec3, items []HardwareItem) HardwareItem {
	best := items[0]
	bestDist := target.Dist(best.PositionCAD)
	for _, cand := range items[1:] {
		if d := target.Dist(cand.PositionCAD); d < bestDist {
			bestDist = d
			best = cand
		}
	}
	return best
}

func resolveFuelPipeODmm(manifoldODmm, totalThrustKN float64) float64 {
	if isFinite(manifoldODmm) && manifoldODmm > 0 {
		return manifoldODmm
	}
	switch {
	case totalThrustKN > 300.0:
		return 50.0
	case totalThrustKN < 25.0:
		return 25.0
	default:
		return 38.0
	}
}

func fuelPipeMaxFlowLMin(pipeODmm float64) float64 {
	idM := (0.88 * pipeODmm) / 1000.0
	areaM2 := math.Pi * 0.25 * idM * idM
	return areaM2 * fuelLineFlowVelMS * 1000.0 * 60.0
}

func clampFloat(v, lo, hi float64) float64 {
	if !isFinite(v) {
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
