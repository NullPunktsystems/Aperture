package hardware

import (
	"fmt"
	"math"
	"strings"

	"github.com/cinderflaer/aperture/pkg/math3d"
	"github.com/cinderflaer/aperture/pkg/model"
)

const (
	// Choked cruise/max-flow capture mass flux (kg/(s*m^2)) used to size
	// required intake capture area from engine airflow.
	inletMassFluxKgSM2 = 310.0

	// Unobstructed aft exhaust clearance threshold from fuselage xMax (m).
	exhaustClearanceLimitM = 1.2

	// Nominal fuel transfer velocity inside braided Ti-6Al-4V lines (m/s).
	fuelLineFlowVelMS = 3.5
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

// ExhaustRoute describes the exhaust exit path and tailpipe clearance for a
// non-electric engine.
type ExhaustRoute struct {
	EngineID       string        `json:"engine_id"`
	ExhaustID      string        `json:"exhaust_id,omitempty"`
	IsJetEngine    bool          `json:"is_jet_engine"`
	Unobstructed   bool          `json:"unobstructed"`
	ExternalPod    bool          `json:"external_pod,omitempty"`
	ExitClearanceM float64       `json:"exit_clearance_m"`
	Waypoints      []math3d.Vec3 `json:"waypoints,omitempty"`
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
// clearance, 3D fuel pipe routes, and coupled inlet pressure recovery.
type PropulsionPlumbingReport struct {
	Mach                 float64          `json:"mach"`
	EngineCount          int              `json:"engine_count"`
	AirBreathingCount    int              `json:"air_breathing_count"`
	FuelTankCount        int              `json:"fuel_tank_count"`
	TotalFuelCapacityKg  float64          `json:"total_fuel_capacity_kg"`
	AirTunnels           []AirTunnelRoute `json:"air_tunnels"`
	Exhausts             []ExhaustRoute   `json:"exhausts"`
	FuelPipes            []FuelPipeRoute  `json:"fuel_pipes"`
	InletRecoveryEta     float64          `json:"inlet_recovery_eta"`
	InstalledThrustScale float64          `json:"installed_thrust_scale"`
	TSFCFactor           float64          `json:"tsfc_factor"`
	Summary              []string         `json:"summary"`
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

		ex := evaluateExhaustRoute(eng, exhausts, fuseXMax, hasFuse)
		rep.Exhausts = append(rep.Exhausts, ex)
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

	if eng.Mount == MountExternal {
		return ExhaustRoute{
			EngineID:       eng.ID,
			IsJetEngine:    isJet,
			Unobstructed:   true,
			ExternalPod:    true,
			ExitClearanceM: 0,
			Waypoints:      []math3d.Vec3{eng.PositionCAD, engAft},
		}
	}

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
		return ExhaustRoute{
			EngineID:       eng.ID,
			ExhaustID:      best.ID,
			IsJetEngine:    isJet,
			Unobstructed:   true,
			ExitClearanceM: clearance,
			Waypoints:      []math3d.Vec3{engAft, best.PositionCAD, exExit},
		}
	}

	unobstructed := !hasFuse || clearance <= exhaustClearanceLimitM
	return ExhaustRoute{
		EngineID:       eng.ID,
		IsJetEngine:    isJet,
		Unobstructed:   unobstructed,
		ExitClearanceM: clearance,
		Waypoints:      []math3d.Vec3{eng.PositionCAD, engAft},
	}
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
