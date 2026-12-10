package livebackend

import (
	"context"
	"fmt"
	"math"
	"strings"

	"github.com/cinderflaer/aperture/pkg/hardware"
	"github.com/cinderflaer/aperture/pkg/math3d"
	"github.com/cinderflaer/aperture/pkg/model"
)

// FuselageStationProfileSample reports the primary fuselage skin envelope at a
// sampled axial percentage station along the body.
type FuselageStationProfileSample struct {
	StationPct  int     `json:"station_pct"`
	XM          float64 `json:"x_m"`
	HalfWidthYM float64 `json:"half_width_y_m"`
	ZMinM       float64 `json:"z_min_m"`
	ZMaxM       float64 `json:"z_max_m"`
	OpenLoop    bool    `json:"open_loop"`
	OpenArcDeg  float64 `json:"open_arc_deg"`
}

// WingStationCoord reports exact 3D CAD coordinates and local section metrics
// for one spanwise station of a lifting surface.
type WingStationCoord struct {
	Label       string     `json:"label"`
	StationIdx  int        `json:"station_index"`
	SpanM       float64    `json:"span_m"`
	LECADM      [3]float64 `json:"le_cad_m"`
	TECADM      [3]float64 `json:"te_cad_m"`
	ChordM      float64    `json:"chord_m"`
	SweepLEDeg  float64    `json:"sweep_le_deg"`
	DihedralDeg float64    `json:"dihedral_deg"`
	ThicknessM  float64    `json:"thickness_m"`
}

// WingStationsReport groups evaluated 3D station coordinates for one wing, canard, or tail.
type WingStationsReport struct {
	WingID    string             `json:"wing_id"`
	Role      string             `json:"role"`
	Symmetric bool               `json:"symmetric"`
	Stations  []WingStationCoord `json:"stations"`
}

// BalanceAndPerformance bundles weight, balance, stability, aero-propulsive,
// and subsystem margins with an actionable flyability verdict.
type BalanceAndPerformance struct {
	CGXM                  float64 `json:"cg_x_m"`
	ACXM                  float64 `json:"ac_x_m"`
	NeutralPointXM        float64 `json:"neutral_point_x_m"`
	StaticMarginPct       float64 `json:"static_margin_pct"`
	WingLoadingKgM2       float64 `json:"wing_loading_kg_m2"`
	TWDry                 float64 `json:"tw_dry"`
	TWAB                  float64 `json:"tw_ab"`
	WettedAreaM2          float64 `json:"wetted_area_m2"`
	FinenessRatio         float64 `json:"fineness_ratio"`
	AspectRatio           float64 `json:"aspect_ratio"`
	InletRecoveryEta      float64 `json:"inlet_recovery_eta"`
	InstalledThrustScale  float64 `json:"installed_thrust_scale"`
	TSFCFactor            float64 `json:"tsfc_factor"`
	PowerMarginKW         float64 `json:"power_margin_kw"`
	ThermalMarginKW       float64 `json:"thermal_margin_kw"`
	FuelBurnCGShiftPctMAC float64 `json:"fuel_burn_cg_shift_pct_mac"`
	FlyableVerdict        string  `json:"flyable_verdict"`
	FixHint               string  `json:"fix_hint"`
}

// HardwareItemClearance reports exact millimeter skin clearance (negative if
// protruding) and nearest-neighbor gap (negative if clashing) for one hardware item.
type HardwareItemClearance struct {
	ID                 string  `json:"id"`
	Name               string  `json:"name"`
	Category           string  `json:"category"`
	Mount              string  `json:"mount"`
	MinSkinClearanceMM float64 `json:"min_skin_clearance_mm"`
	NearestItem        string  `json:"nearest_item"`
	GapMM              float64 `json:"gap_mm"`
}

// ExhaustPlumePath describes a jet engine's direct aft exhaust heatbeam cone.
type ExhaustPlumePath struct {
	EngineID     string     `json:"engine_id"`
	OriginCADM   [3]float64 `json:"origin_cad_m"`
	ExitRadiusM  float64    `json:"exit_radius_m"`
	HalfAngleDeg float64    `json:"half_angle_deg"`
	LengthM      float64    `json:"length_m"`
	PeakTempK    float64    `json:"peak_temp_k"`
	ShroudGapM   float64    `json:"shroud_gap_m"`
}

// PlumbingSummary summarizes engine air tunnels, exhaust exits, thermal plume
// impingement hazards, and fuel pipes.
type PlumbingSummary struct {
	AirTunnelCount       int                           `json:"air_tunnel_count"`
	ConnectedAirTunnels  int                           `json:"connected_air_tunnels"`
	ExhaustExitCount     int                           `json:"exhaust_exit_count"`
	UnobstructedExhausts int                           `json:"unobstructed_exhausts"`
	FuelPipeCount        int                           `json:"fuel_pipe_count"`
	TotalFuelPipeLengthM float64                       `json:"total_fuel_pipe_length_m"`
	InletRecoveryEta     float64                       `json:"inlet_recovery_eta"`
	InstalledThrustScale float64                       `json:"installed_thrust_scale"`
	TSFCFactor           float64                       `json:"tsfc_factor"`
	AirTunnels           []hardware.AirTunnelRoute     `json:"air_tunnels"`
	Exhausts             []hardware.ExhaustRoute       `json:"exhausts"`
	PlumePaths           []ExhaustPlumePath            `json:"plume_path"`
	ExhaustPlumeHazards  []hardware.ExhaustPlumeHazard `json:"exhaust_plume_hazards"`
	FuelPipes            []hardware.FuelPipeRoute      `json:"fuel_pipes"`
	Notes                []string                      `json:"notes"`
}

// RichTelemetry bundles the full geometric, balance, clearance, and plumbing
// telemetry attached to aircraft_inspect and mutation feedback responses.
type RichTelemetry struct {
	FuselageStationProfile []FuselageStationProfileSample `json:"fuselage_station_profile"`
	WingStationCoords      []WingStationsReport           `json:"wing_station_coords"`
	BalanceAndPerformance  BalanceAndPerformance          `json:"balance_and_performance"`
	HardwareClearances     []HardwareItemClearance        `json:"hardware_clearances"`
	PlumbingSummary        PlumbingSummary                `json:"plumbing_summary"`
}

func computeRichTelemetry(m *model.AircraftModel, hw *hardware.HardwareLayout) RichTelemetry {
	profile := computeFuselageStationProfile(m)
	wings := computeWingStationCoords(m)
	plumbing := computePlumbingSummary(m, hw)
	bal := computeBalanceAndPerformance(m, hw, plumbing)
	clearances := computeHardwareClearances(m, hw)
	return RichTelemetry{
		FuselageStationProfile: profile,
		WingStationCoords:      wings,
		BalanceAndPerformance:  bal,
		HardwareClearances:     clearances,
		PlumbingSummary:        plumbing,
	}
}

func attachRichTelemetry(out map[string]any, rt RichTelemetry) {
	if out == nil {
		return
	}
	out["fuselage_station_profile"] = rt.FuselageStationProfile
	out["wing_station_coords"] = rt.WingStationCoords
	out["balance_and_performance"] = rt.BalanceAndPerformance
	out["hardware_clearances"] = rt.HardwareClearances
	out["plumbing_summary"] = rt.PlumbingSummary
}

func computeFuselageStationProfile(m *model.AircraftModel) []FuselageStationProfileSample {
	primary := findPrimaryFuselage(m)
	if primary == nil || len(primary.Sections) < 2 {
		return []FuselageStationProfileSample{}
	}
	minX, maxX := sfFuselageXRange(*primary)
	if !isFiniteNum(minX) || !isFiniteNum(maxX) {
		return []FuselageStationProfileSample{}
	}

	out := make([]FuselageStationProfileSample, 0, 11)
	for i := 0; i <= 10; i++ {
		frac := float64(i) / 10.0
		x := minX + frac*(maxX-minX)
		cZ, rY, rZ, openLoop, openArc := sfFuselageProfileAt(*primary, x)
		out = append(out, FuselageStationProfileSample{
			StationPct:  i * 10,
			XM:          sanitizeFinite(x, 0),
			HalfWidthYM: sanitizeFinite(rY, 0),
			ZMinM:       sanitizeFinite(cZ-rZ, 0),
			ZMaxM:       sanitizeFinite(cZ+rZ, 0),
			OpenLoop:    openLoop,
			OpenArcDeg:  sanitizeFinite(openArc, 0),
		})
	}
	return out
}

func sectionEnvelopeBounds(f model.FuselageSpec, s model.FuselageSection) (cZ, rY, rZ float64) {
	if len(s.ContourYZ) >= 3 {
		minZ, maxZ := math.Inf(1), math.Inf(-1)
		maxAbsY := 0.0
		for _, pt := range s.ContourYZ {
			if !isFiniteNum(pt[0]) || !isFiniteNum(pt[1]) {
				continue
			}
			if math.Abs(pt[0]) > maxAbsY {
				maxAbsY = math.Abs(pt[0])
			}
			z := f.OriginCAD.Z + s.CenterZ + pt[1]
			if z < minZ {
				minZ = z
			}
			if z > maxZ {
				maxZ = z
			}
		}
		if isFiniteNum(minZ) && isFiniteNum(maxZ) && maxZ >= minZ {
			return 0.5 * (minZ + maxZ), maxAbsY, 0.5 * (maxZ - minZ)
		}
	}
	return f.OriginCAD.Z + s.CenterZ, 0.5 * s.Width, 0.5 * s.Height
}

func sectionOpenArc(f model.FuselageSpec, s model.FuselageSection) (bool, float64) {
	if s.OpenLoop {
		start, end := s.OpenArcStartDeg, s.OpenArcEndDeg
		if start == 0 && end == 0 {
			start, end = 180.0, 360.0
		}
		return true, math.Abs(end - start)
	}
	if f.OpenLoop {
		start, end := f.OpenArcStartDeg, f.OpenArcEndDeg
		if start == 0 && end == 0 {
			start, end = 180.0, 360.0
		}
		return true, math.Abs(end - start)
	}
	return false, 0.0
}

func sfFuselageProfileAt(f model.FuselageSpec, x float64) (cZ, rY, rZ float64, openLoop bool, openArcDeg float64) {
	secs := f.Sections
	if len(secs) == 0 {
		return 0, 0, 0, false, 0
	}
	xFirst := f.OriginCAD.X + secs[0].StationX
	if x <= xFirst {
		cZ, rY, rZ = sectionEnvelopeBounds(f, secs[0])
		openLoop, openArcDeg = sectionOpenArc(f, secs[0])
		return
	}
	last := secs[len(secs)-1]
	xLast := f.OriginCAD.X + last.StationX
	if x >= xLast {
		cZ, rY, rZ = sectionEnvelopeBounds(f, last)
		openLoop, openArcDeg = sectionOpenArc(f, last)
		return
	}
	for i := 0; i < len(secs)-1; i++ {
		x0 := f.OriginCAD.X + secs[i].StationX
		x1 := f.OriginCAD.X + secs[i+1].StationX
		if x >= x0-1e-9 && x <= x1+1e-9 {
			t := 0.0
			if x1 > x0 {
				t = (x - x0) / (x1 - x0)
			}
			cZ0, rY0, rZ0 := sectionEnvelopeBounds(f, secs[i])
			cZ1, rY1, rZ1 := sectionEnvelopeBounds(f, secs[i+1])
			cZ = cZ0 + t*(cZ1-cZ0)
			rY = rY0 + t*(rY1-rY0)
			rZ = rZ0 + t*(rZ1-rZ0)
			open0, arc0 := sectionOpenArc(f, secs[i])
			open1, arc1 := sectionOpenArc(f, secs[i+1])
			if open0 || open1 {
				openLoop = true
				if open0 && open1 {
					openArcDeg = arc0 + t*(arc1-arc0)
				} else if t < 0.5 && open0 {
					openArcDeg = arc0
				} else if open1 {
					openArcDeg = arc1
				} else {
					openArcDeg = arc0
				}
			}
			return
		}
	}
	cZ, rY, rZ = sectionEnvelopeBounds(f, last)
	openLoop, openArcDeg = sectionOpenArc(f, last)
	return
}

// sfEffectiveWingDihedrals mirrors pkg/geom/component.effectiveWingDihedrals so
// 3D wing/tail station coordinates match the NURBS loft to the millimeter.
func sfEffectiveWingDihedrals(w model.WingSpec) []float64 {
	dih := make([]float64, len(w.Sections))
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
			return dih
		}
		if role == "vtail" && w.Symmetric {
			for i := range dih {
				dih[i] = math.Pi * 0.25
			}
			return dih
		}
	}
	if len(dih) >= 2 && math.Abs(dih[0]) < 1e-9 && math.Abs(dih[1]) >= 1e-9 {
		dih[0] = dih[1]
	}
	if len(dih) == 2 && math.Abs(dih[1]) < 1e-9 && math.Abs(dih[0]) >= 1e-9 {
		dih[1] = dih[0]
	}
	return dih
}

func sfSafeTanSweep(sweepRad float64) float64 {
	if !isFiniteNum(sweepRad) {
		return 0
	}
	const maxRad = 88.0 * math.Pi / 180.0
	return math.Tan(clampFloat(sweepRad, -maxRad, maxRad))
}

func computeWingStationCoords(m *model.AircraftModel) []WingStationsReport {
	if m == nil || len(m.Geometry.Wings) == 0 {
		return []WingStationsReport{}
	}
	out := make([]WingStationsReport, 0, len(m.Geometry.Wings))
	for _, w := range m.Geometry.Wings {
		if len(w.Sections) == 0 {
			continue
		}
		dihedrals := sfEffectiveWingDihedrals(w)
		stations := make([]WingStationCoord, 0, len(w.Sections))
		curLE := w.OriginCAD
		n := len(w.Sections)
		for i, sec := range w.Sections {
			sinD, cosD := math.Sincos(dihedrals[i])
			if i > 0 {
				prev := w.Sections[i-1]
				ds := sec.SpanY - prev.SpanY
				dxLE := ds*sfSafeTanSweep(sec.SweepRad) + sec.SweepFrac*(prev.Chord-sec.Chord)
				curLE = math3d.Vec3{
					X: curLE.X + dxLE,
					Y: curLE.Y + ds*cosD,
					Z: curLE.Z + ds*sinD,
				}
			} else {
				curLE = math3d.Vec3{
					X: w.OriginCAD.X,
					Y: w.OriginCAD.Y + sec.SpanY*cosD,
					Z: w.OriginCAD.Z + sec.SpanY*sinD,
				}
			}
			stLE := curLE.Add(sec.OffsetCAD)
			twist := w.Incidence + sec.TwistRad
			st, ct := math.Sincos(twist)
			teZr := -sec.Chord * st
			te := math3d.Vec3{
				X: stLE.X + sec.Chord*ct,
				Y: stLE.Y - teZr*sinD,
				Z: stLE.Z + teZr*cosD,
			}

			label := "kink"
			switch {
			case i == 0:
				label = "root"
			case i == n-1:
				label = "tip"
			case n > 3:
				label = fmt.Sprintf("kink_%d", i)
			}

			sweepDeg := sec.SweepRad * 180.0 / math.Pi
			if i == 0 && math.Abs(sweepDeg) < 1e-9 && n > 1 {
				sweepDeg = w.Sections[1].SweepRad * 180.0 / math.Pi
			}

			stations = append(stations, WingStationCoord{
				Label:      label,
				StationIdx: i,
				SpanM:      sanitizeFinite(sec.SpanY, 0),
				LECADM: [3]float64{
					sanitizeFinite(stLE.X, 0),
					sanitizeFinite(stLE.Y, 0),
					sanitizeFinite(stLE.Z, 0),
				},
				TECADM: [3]float64{
					sanitizeFinite(te.X, 0),
					sanitizeFinite(te.Y, 0),
					sanitizeFinite(te.Z, 0),
				},
				ChordM:      sanitizeFinite(sec.Chord, 0),
				SweepLEDeg:  sanitizeFinite(sweepDeg, 0),
				DihedralDeg: sanitizeFinite(dihedrals[i]*180.0/math.Pi, 0),
				ThicknessM:  sanitizeFinite(sfAirfoilThicknessRatio(sec.Airfoil)*sec.Chord, 0),
			})
		}
		out = append(out, WingStationsReport{
			WingID:    w.ID,
			Role:      w.Role,
			Symmetric: w.Symmetric,
			Stations:  stations,
		})
	}
	return out
}

func computePlumbingSummary(m *model.AircraftModel, hw *hardware.HardwareLayout) PlumbingSummary {
	defMach, _ := defaultCruisePoint(m)
	rep := hardware.ComputePropulsionPlumbing(m, hw, defMach)
	connected := 0
	for _, t := range rep.AirTunnels {
		if t.Connected {
			connected++
		}
	}
	unobstructed := 0
	for _, ex := range rep.Exhausts {
		if ex.Unobstructed {
			unobstructed++
		}
	}
	totalPipeLen := 0.0
	for _, fp := range rep.FuelPipes {
		if isFiniteNum(fp.LengthM) && fp.LengthM > 0 {
			totalPipeLen += fp.LengthM
		}
	}
	airTunnels := rep.AirTunnels
	if airTunnels == nil {
		airTunnels = []hardware.AirTunnelRoute{}
	}
	exhausts := rep.Exhausts
	if exhausts == nil {
		exhausts = []hardware.ExhaustRoute{}
	}
	plumePaths := make([]ExhaustPlumePath, 0, len(exhausts))
	for _, ex := range exhausts {
		if !ex.IsJetEngine || ex.PlumeLengthM <= 0 {
			continue
		}
		plumePaths = append(plumePaths, ExhaustPlumePath{
			EngineID: ex.EngineID,
			OriginCADM: [3]float64{
				sanitizeFinite(ex.PlumeOriginCAD.X, 0),
				sanitizeFinite(ex.PlumeOriginCAD.Y, 0),
				sanitizeFinite(ex.PlumeOriginCAD.Z, 0),
			},
			ExitRadiusM:  sanitizeFinite(ex.PlumeExitRadiusM, 0),
			HalfAngleDeg: sanitizeFinite(ex.PlumeHalfAngleDeg, 0),
			LengthM:      sanitizeFinite(ex.PlumeLengthM, 0),
			PeakTempK:    sanitizeFinite(ex.PlumePeakTempK, 0),
			ShroudGapM:   sanitizeFinite(ex.ShroudGapM, 0),
		})
	}
	plumeHazards := rep.PlumeHazards
	if plumeHazards == nil {
		plumeHazards = []hardware.ExhaustPlumeHazard{}
	}
	fuelPipes := rep.FuelPipes
	if fuelPipes == nil {
		fuelPipes = []hardware.FuelPipeRoute{}
	}
	notes := append([]string{}, rep.Summary...)
	if len(plumeHazards) > 0 {
		notes = append(notes, fmt.Sprintf("WARNING: %d exhaust thermal plume hazard(s) detected along aft heatbeam path", len(plumeHazards)))
	}
	return PlumbingSummary{
		AirTunnelCount:       len(airTunnels),
		ConnectedAirTunnels:  connected,
		ExhaustExitCount:     len(exhausts),
		UnobstructedExhausts: unobstructed,
		FuelPipeCount:        len(fuelPipes),
		TotalFuelPipeLengthM: sanitizeFinite(totalPipeLen, 0),
		InletRecoveryEta:     sanitizeFinite(rep.InletRecoveryEta, 1.0),
		InstalledThrustScale: sanitizeFinite(rep.InstalledThrustScale, 1.0),
		TSFCFactor:           sanitizeFinite(rep.TSFCFactor, 1.0),
		AirTunnels:           airTunnels,
		Exhausts:             exhausts,
		PlumePaths:           plumePaths,
		ExhaustPlumeHazards:  plumeHazards,
		FuelPipes:            fuelPipes,
		Notes:                notes,
	}
}

func estimateNeutralPointX(m *model.AircraftModel) float64 {
	if m == nil {
		return 0
	}
	fallback := sanitizeFinite(m.Ref.MRCCAD.X, 0)
	var sumWeight, sumWX float64
	for _, w := range m.Geometry.Wings {
		if len(w.Sections) < 2 {
			continue
		}
		role := strings.ToLower(strings.TrimSpace(w.Role))
		if role == "vstab" || role == "winglet" {
			continue
		}
		dihedrals := sfEffectiveWingDihedrals(w)
		var halfArea, macNum, macXNum float64
		curLE := w.OriginCAD
		prevLE := curLE
		for i, sec := range w.Sections {
			sinD, cosD := math.Sincos(dihedrals[i])
			if i == 0 {
				curLE = math3d.Vec3{
					X: w.OriginCAD.X,
					Y: w.OriginCAD.Y + sec.SpanY*cosD,
					Z: w.OriginCAD.Z + sec.SpanY*sinD,
				}
				prevLE = curLE
				continue
			}
			prev := w.Sections[i-1]
			ds := sec.SpanY - prev.SpanY
			dxLE := ds*sfSafeTanSweep(sec.SweepRad) + sec.SweepFrac*(prev.Chord-sec.Chord)
			curLE = math3d.Vec3{
				X: prevLE.X + dxLE,
				Y: prevLE.Y + ds*cosD,
				Z: prevLE.Z + ds*sinD,
			}
			projHoriz := math.Abs(ds * cosD)
			if projHoriz > 1e-9 && prev.Chord > 1e-9 {
				c0, c1 := prev.Chord, sec.Chord
				segArea := 0.5 * (c0 + c1) * projHoriz
				lam := c1 / c0
				segMAC := (2.0 / 3.0) * c0 * (1.0 + lam + lam*lam) / (1.0 + lam)
				etaMAC := (1.0 + 2.0*lam) / (3.0 * (1.0 + lam))
				leX := prevLE.X + etaMAC*(curLE.X-prevLE.X)
				halfArea += segArea
				macNum += segArea * segMAC
				macXNum += segArea * leX
			}
			prevLE = curLE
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
		sumWeight += eff * area
		sumWX += eff * area * surfACX
	}
	if sumWeight > 1e-9 {
		return sanitizeFinite(sumWX/sumWeight, fallback)
	}
	return fallback
}

func estimateWettedAreaAndFineness(m *model.AircraftModel) (wettedM2, fineness float64) {
	if m == nil {
		return 0, 0
	}
	for fi, f := range m.Geometry.Fuselages {
		if len(f.Sections) < 2 {
			continue
		}
		role := strings.ToLower(strings.TrimSpace(f.Role))
		isSecondary := fi > 0 || (role != "" && role != "fuselage")
		for i := 0; i < len(f.Sections)-1; i++ {
			s0, s1 := f.Sections[i], f.Sections[i+1]
			dx := math.Abs(s1.StationX - s0.StationX)
			p0 := math.Pi * (0.5 * (s0.Width + s0.Height))
			p1 := math.Pi * (0.5 * (s1.Width + s1.Height))
			if isSecondary && fi > 0 {
				frac0 := stationExposedFraction(f, s0, m.Geometry.Fuselages[:fi])
				frac1 := stationExposedFraction(f, s1, m.Geometry.Fuselages[:fi])
				wettedM2 += 0.5 * (p0*frac0 + p1*frac1) * dx * 1.05
			} else {
				wettedM2 += 0.5 * (p0 + p1) * dx
			}
		}
	}
	for _, w := range m.Geometry.Wings {
		if len(w.Sections) < 2 {
			continue
		}
		halfArea := 0.0
		for i := 0; i < len(w.Sections)-1; i++ {
			s0, s1 := w.Sections[i], w.Sections[i+1]
			ds := math.Abs(s1.SpanY - s0.SpanY)
			halfArea += 0.5 * (s0.Chord + s1.Chord) * ds
		}
		mult := 1.0
		if w.Symmetric {
			mult = 2.0
		}
		wettedM2 += 2.04 * halfArea * mult
	}
	if primary := findPrimaryFuselage(m); primary != nil && len(primary.Sections) >= 2 {
		minX, maxX := sfFuselageXRange(*primary)
		length := maxX - minX
		maxEqD := 0.0
		for _, s := range primary.Sections {
			_, rY, rZ := sectionEnvelopeBounds(*primary, s)
			eqD := 2.0 * math.Sqrt(math.Max(0, rY*rZ))
			if eqD > maxEqD {
				maxEqD = eqD
			}
		}
		if length > 1e-6 && maxEqD > 1e-6 {
			fineness = length / maxEqD
		}
	}
	return sanitizeFinite(wettedM2, 0), sanitizeFinite(fineness, 0)
}

func stationExposedFraction(f model.FuselageSpec, s model.FuselageSection, earlier []model.FuselageSpec) float64 {
	if len(earlier) == 0 {
		return 1.0
	}
	const nSamples = 24
	x := f.OriginCAD.X + s.StationX
	cZ, rY, rZ := sectionEnvelopeBounds(f, s)
	if rY <= 1e-6 && rZ <= 1e-6 {
		pt := math3d.Vec3{X: x, Y: f.OriginCAD.Y, Z: cZ}
		for _, prev := range earlier {
			if pointInsideFuselageEnvelope(prev, pt) {
				return 0.0
			}
		}
		return 1.0
	}
	outside := 0
	for j := 0; j < nSamples; j++ {
		theta := 2.0 * math.Pi * float64(j) / float64(nSamples)
		pt := math3d.Vec3{
			X: x,
			Y: f.OriginCAD.Y + rY*math.Cos(theta),
			Z: cZ + rZ*math.Sin(theta),
		}
		buried := false
		for _, prev := range earlier {
			if pointInsideFuselageEnvelope(prev, pt) {
				buried = true
				break
			}
		}
		if !buried {
			outside++
		}
	}
	return float64(outside) / float64(nSamples)
}

func pointInsideFuselageEnvelope(f model.FuselageSpec, pt math3d.Vec3) bool {
	if len(f.Sections) < 2 {
		return false
	}
	minX, maxX := sfFuselageXRange(f)
	if pt.X < minX-1e-6 || pt.X > maxX+1e-6 {
		return false
	}
	cZ, rY, rZ, _, _ := sfFuselageProfileAt(f, pt.X)
	if rY <= 1e-5 || rZ <= 1e-5 {
		return false
	}
	dy := (pt.Y - f.OriginCAD.Y) / rY
	dz := (pt.Z - cZ) / rZ
	return dy*dy+dz*dz <= 1.0+1e-6
}

func computeBalanceAndPerformance(
	m *model.AircraftModel,
	hw *hardware.HardwareLayout,
	plumbing PlumbingSummary,
) BalanceAndPerformance {
	if m == nil {
		return BalanceAndPerformance{FlyableVerdict: "UNDERPOWERED"}
	}

	mm := buildMassModel(m)
	ms, err := mm.Compute()
	massKg := 0.0
	cgX := m.Ref.MRCCAD.X
	if err == nil && isFiniteNum(ms.MassKg) && ms.MassKg > 0 {
		massKg = ms.MassKg
		cgX = ms.CGCAD.X
	}

	wettedM2, fineness := estimateWettedAreaAndFineness(m)
	fuelCGShiftM := 0.0
	powerMarginKW := 0.0
	thermalMarginKW := 0.0

	if hw != nil {
		if len(hw.Items) > 0 {
			hwMass := hardware.ComputeBuiltUpMass(m, hw, "")
			if isFiniteNum(hwMass.TotalMassKg) && hwMass.TotalMassKg > 1.0 {
				massKg = hwMass.TotalMassKg
				cgX = hwMass.CG.X
			}
			if isFiniteNum(hwMass.WettedAreaM2) && hwMass.WettedAreaM2 > 0 {
				wettedM2 = hwMass.WettedAreaM2
			}
			if isFiniteNum(hwMass.CGShiftM) {
				fuelCGShiftM = hwMass.CGShiftM
			}
		}
		packRep := hardware.AuditPackaging(m, hw)
		powerMarginKW = sanitizeFinite(packRep.PowerMarginKW, 0)
		thermalMarginKW = sanitizeFinite(packRep.ThermalMarginKW, 0)
	}

	acX := sanitizeFinite(m.Ref.MRCCAD.X, 0)
	npX := estimateNeutralPointX(m)
	mac := m.Ref.CRef
	staticMarginPct := 0.0
	fuelShiftPctMAC := 0.0
	if mac > 1e-6 && isFiniteNum(npX) && isFiniteNum(cgX) {
		staticMarginPct = ((npX - cgX) / mac) * 100.0
		fuelShiftPctMAC = (fuelCGShiftM / mac) * 100.0
	}

	var dryThrustN, abThrustN float64
	for _, p := range m.Propulsion {
		cnt := float64(max(1, p.Count))
		if p.MaxThrustN > 0 && isFiniteNum(p.MaxThrustN) {
			dryThrustN += p.MaxThrustN * cnt
		}
		ab := p.MaxABThrustN
		if ab <= 0 {
			ab = p.MaxThrustN
		}
		if ab > 0 && isFiniteNum(ab) {
			abThrustN += ab * cnt
		}
	}
	if hw != nil {
		var hwDryN, hwABN float64
		for _, it := range hw.Items {
			if it.Category != hardware.CategoryEngine {
				continue
			}
			cnt := float64(it.InstanceCount())
			dKN := it.ThrustSLkN
			aKN := it.ThrustSLkN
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
			if isFiniteNum(dKN) && dKN > 0 {
				hwDryN += dKN * 1000.0 * cnt
			}
			if isFiniteNum(aKN) && aKN > 0 {
				hwABN += aKN * 1000.0 * cnt
			}
		}
		if hwDryN > dryThrustN {
			dryThrustN = hwDryN
		}
		if hwABN > abThrustN {
			abThrustN = hwABN
		}
	}

	twDry := 0.0
	twAB := 0.0
	if massKg > 1e-3 {
		twDry = dryThrustN / (massKg * stdGravityMPS2)
		twAB = abThrustN / (massKg * stdGravityMPS2)
	}

	wingLoading := 0.0
	aspectRatio := 0.0
	if m.Ref.SRef > 1e-6 {
		wingLoading = massKg / m.Ref.SRef
		aspectRatio = (m.Ref.BRef * m.Ref.BRef) / m.Ref.SRef
	}

	minTW := 0.22
	if isFBWRelaxedAircraft(m) {
		minTW = 0.45
	}
	bestTW := math.Max(twDry, twAB)
	targetDeltaXCm := 0.0
	if mac > 1e-6 {
		targetDeltaXCm = (0.08*mac - (npX - cgX)) * 100.0
	}

	var verdict, fixHint string
	switch {
	case massKg > 0 && bestTW < minTW:
		verdict = "UNDERPOWERED"
		neededKN := math.Max(0, (minTW-bestTW)*massKg*stdGravityMPS2/1000.0)
		fixHint = fmt.Sprintf(
			"T/W=%.2f (AB %.2f) is below %.2f minimum; add %.1f kN thrust or reduce mass (static margin %+.1f%% MAC; shift wing %+.1f cm for +8.0%%)",
			twDry, twAB, minTW, neededKN, staticMarginPct, targetDeltaXCm,
		)
	case staticMarginPct >= 2.0:
		verdict = "STABLE_FLYABLE"
		fixHint = fmt.Sprintf(
			"Static margin %+.1f%% MAC and T/W=%.2f (AB %.2f) are flyable; shift main_wing %+.1f cm (or fuel/CG %+.1f cm) to target +8.0%% MAC",
			staticMarginPct, twDry, twAB, targetDeltaXCm, -targetDeltaXCm,
		)
	case staticMarginPct >= -8.0 && isFBWRelaxedAircraft(m):
		verdict = "FBW_REQUIRED_RELAXED"
		fixHint = fmt.Sprintf(
			"Relaxed stability (%+.1f%% MAC) requires active FBW/SAS; shift main_wing aft %.1f cm (or fuel/CG forward %.1f cm) to hit +8.0%% static margin",
			staticMarginPct, math.Abs(targetDeltaXCm), math.Abs(targetDeltaXCm),
		)
	default:
		verdict = "UNSTABLE_AFT_CG"
		fixHint = fmt.Sprintf(
			"Aft CG instability (%+.1f%% MAC); shift main_wing aft %.1f cm (or shift fuel/hardware forward %.1f cm) to hit +8.0%% static margin",
			staticMarginPct, math.Abs(targetDeltaXCm), math.Abs(targetDeltaXCm),
		)
	}

	return BalanceAndPerformance{
		CGXM:                  sanitizeFinite(cgX, 0),
		ACXM:                  sanitizeFinite(acX, 0),
		NeutralPointXM:        sanitizeFinite(npX, 0),
		StaticMarginPct:       sanitizeFinite(staticMarginPct, 0),
		WingLoadingKgM2:       sanitizeFinite(wingLoading, 0),
		TWDry:                 sanitizeFinite(twDry, 0),
		TWAB:                  sanitizeFinite(twAB, 0),
		WettedAreaM2:          sanitizeFinite(wettedM2, 0),
		FinenessRatio:         sanitizeFinite(fineness, 0),
		AspectRatio:           sanitizeFinite(aspectRatio, 0),
		InletRecoveryEta:      plumbing.InletRecoveryEta,
		InstalledThrustScale:  plumbing.InstalledThrustScale,
		TSFCFactor:            plumbing.TSFCFactor,
		PowerMarginKW:         powerMarginKW,
		ThermalMarginKW:       thermalMarginKW,
		FuelBurnCGShiftPctMAC: sanitizeFinite(fuelShiftPctMAC, 0),
		FlyableVerdict:        verdict,
		FixHint:               fixHint,
	}
}

func computeHardwareClearances(m *model.AircraftModel, hw *hardware.HardwareLayout) []HardwareItemClearance {
	if hw == nil || len(hw.Items) == 0 {
		return []HardwareItemClearance{}
	}
	type itemBoxes struct {
		item  hardware.HardwareItem
		boxes []math3d.BBox3
	}
	placed := make([]itemBoxes, len(hw.Items))
	for i, it := range hw.Items {
		placed[i] = itemBoxes{item: it, boxes: it.InstanceBBoxes()}
	}

	out := make([]HardwareItemClearance, 0, len(placed))
	for i, p := range placed {
		minSkinM := math.Inf(1)
		if m != nil && len(m.Geometry.Fuselages) > 0 {
			for _, bb := range p.boxes {
				for _, corner := range aabbCorners(bb) {
					cM := pointSignedClearanceToAircraftM(m, corner)
					if cM < minSkinM {
						minSkinM = cM
					}
				}
			}
		}
		if math.IsInf(minSkinM, 1) {
			minSkinM = 0
		}

		nearestID := ""
		minGapM := math.Inf(1)
		for j, other := range placed {
			if i == j {
				continue
			}
			for _, ba := range p.boxes {
				for _, bb := range other.boxes {
					g := aabbSignedGapM(ba, bb)
					if g < minGapM {
						minGapM = g
						nearestID = other.item.ID
					}
				}
			}
		}
		if math.IsInf(minGapM, 1) {
			minGapM = 0
		}

		out = append(out, HardwareItemClearance{
			ID:                 p.item.ID,
			Name:               p.item.Name,
			Category:           string(p.item.Category),
			Mount:              string(p.item.Mount),
			MinSkinClearanceMM: sanitizeFinite(minSkinM*1000.0, 0),
			NearestItem:        nearestID,
			GapMM:              sanitizeFinite(minGapM*1000.0, 0),
		})
	}
	return out
}

func aabbCorners(b math3d.BBox3) [8]math3d.Vec3 {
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

func pointSignedClearanceToAircraftM(m *model.AircraftModel, pt math3d.Vec3) float64 {
	best := math.Inf(-1)
	for _, f := range m.Geometry.Fuselages {
		if len(f.Sections) < 2 {
			continue
		}
		minX, maxX := sfFuselageXRange(f)
		axialClear := math.Min(pt.X-minX, maxX-pt.X)
		xClamped := clampFloat(pt.X, minX, maxX)
		cZ, rY, rZ, _, _ := sfFuselageProfileAt(f, xClamped)
		dy := pt.Y - f.OriginCAD.Y
		dz := pt.Z - cZ
		var radClear float64
		if rY > 1e-6 && rZ > 1e-6 {
			rho := math.Hypot(dy/rY, dz/rZ)
			if rho < 1e-9 {
				radClear = math.Min(rY, rZ)
			} else {
				rLocal := math.Hypot(dy, dz) / rho
				radClear = rLocal * (1.0 - rho)
			}
		} else {
			radClear = -math.Hypot(dy, dz)
		}
		cand := math.Min(axialClear, radClear)
		if cand > best {
			best = cand
		}
	}
	if math.IsInf(best, -1) {
		return 0
	}
	return best
}

func aabbSignedGapM(a, b math3d.BBox3) float64 {
	dx := math.Max(0, math.Max(a.Min.X-b.Max.X, b.Min.X-a.Max.X))
	dy := math.Max(0, math.Max(a.Min.Y-b.Max.Y, b.Min.Y-a.Max.Y))
	dz := math.Max(0, math.Max(a.Min.Z-b.Max.Z, b.Min.Z-a.Max.Z))
	if dx > 0 || dy > 0 || dz > 0 {
		return math.Sqrt(dx*dx + dy*dy + dz*dz)
	}
	ovX := math.Min(a.Max.X, b.Max.X) - math.Max(a.Min.X, b.Min.X)
	ovY := math.Min(a.Max.Y, b.Max.Y) - math.Max(a.Min.Y, b.Min.Y)
	ovZ := math.Min(a.Max.Z, b.Max.Z) - math.Max(a.Min.Z, b.Min.Z)
	return -math.Min(ovX, math.Min(ovY, ovZ))
}

func (lb *LiveBackend) handleAircraftInspect(_ context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	detail := strings.ToLower(strings.TrimSpace(stringArg(args, "detail")))
	if detail == "" {
		detail = "summary"
	}

	var filterSet map[string]bool
	if rawIDs, ok := args["component_ids"].([]any); ok && len(rawIDs) > 0 {
		filterSet = make(map[string]bool, len(rawIDs))
		for _, v := range rawIDs {
			if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
				filterSet[strings.TrimSpace(s)] = true
			}
		}
	}

	wings := m.Geometry.Wings
	fuselages := m.Geometry.Fuselages
	controls := m.Geometry.Controls
	propulsion := m.Propulsion
	if len(filterSet) > 0 {
		filteredW := make([]model.WingSpec, 0, len(wings))
		for _, w := range wings {
			if filterSet[w.ID] {
				filteredW = append(filteredW, w)
			}
		}
		wings = filteredW

		filteredF := make([]model.FuselageSpec, 0, len(fuselages))
		for _, f := range fuselages {
			if filterSet[f.ID] {
				filteredF = append(filteredF, f)
			}
		}
		fuselages = filteredF

		filteredC := make([]model.ControlSurfaceSpec, 0, len(controls))
		for _, c := range controls {
			if filterSet[c.ID] || filterSet[c.ParentID] {
				filteredC = append(filteredC, c)
			}
		}
		controls = filteredC

		filteredP := make([]model.PropulsionSpec, 0, len(propulsion))
		for _, p := range propulsion {
			if filterSet[p.ID] {
				filteredP = append(filteredP, p)
			}
		}
		propulsion = filteredP
	}

	lb.mu.RLock()
	var hw *hardware.HardwareLayout
	hwCount := 0
	if lb.activeHardware != nil {
		hw = lb.activeHardware.Clone()
		hwCount = len(hw.Items)
	}
	lb.mu.RUnlock()

	rt := computeRichTelemetry(m, hw)
	buildSummary := evaluateBuildabilitySummary(m, hw)
	pulse := computePhysicsPulse(m, hw)

	out := map[string]any{
		"revision_id":    m.Revision,
		"name":           m.Meta.Name,
		"detail":         detail,
		"hardware_count": hwCount,
		"reference": map[string]any{
			"s_ref_m2":       m.Ref.SRef,
			"b_ref_m":        m.Ref.BRef,
			"mac_m":          m.Ref.CRef,
			"moment_ref_cad": []float64{m.Ref.MRCCAD.X, m.Ref.MRCCAD.Y, m.Ref.MRCCAD.Z},
		},
		"wings":                   wings,
		"fuselages":               fuselages,
		"controls":                controls,
		"propulsion":              propulsion,
		"buildability":            buildSummary,
		"physics_pulse":           pulse,
		"balance_and_performance": rt.BalanceAndPerformance,
		"wing_station_coords":     rt.WingStationCoords,
		"fuselage_station_profile": rt.FuselageStationProfile,
		"plumbing_summary":        rt.PlumbingSummary,
		"hardware_clearances":     rt.HardwareClearances,
	}

	if detail == "full" {
		out["part_bbox_m"] = bboxToPartBBox(sfAircraftBBox(m))
	}
	return out, nil
}
