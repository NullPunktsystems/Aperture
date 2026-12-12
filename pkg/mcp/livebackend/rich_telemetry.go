package livebackend

import (
	"fmt"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"math"
	"strings"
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

// ComponentSpatialEnvelope reports exact 3D CAD bounding box, centroid,
// dimensions, wall thickness, and orientation for one airframe or hardware part.
type ComponentSpatialEnvelope struct {
	ID               string     `json:"id"`
	Name             string     `json:"name"`
	Kind             string     `json:"kind"` // "wing", "fuselage", "nacelle", "hardware"
	Role             string     `json:"role,omitempty"`
	BBoxMin          [3]float64 `json:"bbox_min"`
	BBoxMax          [3]float64 `json:"bbox_max"`
	Centroid         [3]float64 `json:"centroid"`
	SpanM            float64    `json:"span_m"`
	LengthM          float64    `json:"length_m"`
	MaxWidthM        float64    `json:"max_width_m"`
	MaxHeightM       float64    `json:"max_height_m"`
	ShellThicknessMM float64    `json:"shell_thickness_mm"`
	RotationDeg      [3]float64 `json:"rotation_deg"`
}

// HardwareItemClearance reports exact skin clearance (positive inside OML,
// negative if protruding) and nearest-neighbor gap (negative if clashing).
type HardwareItemClearance struct {
	ID                 string  `json:"id"`
	Name               string  `json:"name"`
	Category           string  `json:"category"`
	Mount              string  `json:"mount"`
	MinSkinClearanceMM float64 `json:"min_skin_clearance_mm"`
	OMLClearanceM      float64 `json:"oml_clearance_m"`
	FitsInsideOML      bool    `json:"fits_inside_oml"`
	NearestItem        string  `json:"nearest_item"`
	NearestPartID      string  `json:"nearest_part_id"`
	GapMM              float64 `json:"gap_mm"`
	NearestGapM        float64 `json:"nearest_gap_m"`
}

// PropulsionAirflowPath describes the end-to-end airflow and thermal plume path
// for one engine: intake face -> duct path -> compressor -> nozzle -> plume cone.
type PropulsionAirflowPath struct {
	EngineID                string       `json:"engine_id"`
	EngineName              string       `json:"engine_name"`
	IntakeID                string       `json:"intake_id,omitempty"`
	ExhaustID               string       `json:"exhaust_id,omitempty"`
	IntakeFaceCADM          [3]float64   `json:"intake_face_cad_m"`
	DuctPathCADM            [][3]float64 `json:"duct_path_cad_m"`
	CompressorFaceCADM      [3]float64   `json:"compressor_face_cad_m"`
	NozzleExitCADM          [3]float64   `json:"nozzle_exit_cad_m"`
	ExhaustExitVector       [3]float64   `json:"exhaust_exit_vector"`
	PlumeConeCenterlineCADM [][3]float64 `json:"plume_cone_centerline_cad_m"`
	PlumeExitRadiusM        float64      `json:"plume_exit_radius_m"`
	PlumeHalfAngleDeg       float64      `json:"plume_half_angle_deg"`
	PlumeLengthM            float64      `json:"plume_length_m"`
	ClosestStructureID      string       `json:"closest_structure_id"`
	ClosestStructureDistM   float64      `json:"closest_structure_dist_m"`
	PredictedSkinTempK      float64      `json:"predicted_skin_temp_k"`
	MaterialMeltLimitK      float64      `json:"material_melt_limit_k"`
	ThermalSafe             bool         `json:"thermal_safe"`
	AirflowConnected        bool         `json:"airflow_connected"`
	ExhaustUnobstructed     bool         `json:"exhaust_unobstructed"`
}

// SurfaceAeroContribution breaks down lift, drag, and neutral-point contribution
// for one lifting or stabilizing surface.
type SurfaceAeroContribution struct {
	WingID          string  `json:"wing_id"`
	Role            string  `json:"role"`
	AreaM2          float64 `json:"area_m2"`
	MACM            float64 `json:"mac_m"`
	ACXM            float64 `json:"ac_x_m"`
	LiftFraction    float64 `json:"lift_fraction"`
	DragFraction    float64 `json:"drag_fraction"`
	NPContributionM float64 `json:"np_contribution_x_m"`
}

// ControlAuthorityMargin summarizes control surface deflection capacity vs
// estimated trim demand.
type ControlAuthorityMargin struct {
	ControlID            string  `json:"control_id"`
	ParentWingID         string  `json:"parent_wing_id"`
	Axis                 string  `json:"axis"`
	MaxDeflectionDeg     float64 `json:"max_deflection_deg"`
	EstimatedTrimDeflDeg float64 `json:"estimated_trim_deflection_deg"`
	RemainingMarginDeg   float64 `json:"remaining_margin_deg"`
	AuthorityOK          bool    `json:"authority_ok"`
}

// AeroStabilityBreakdown bundles per-surface aerodynamic/NP contributions,
// longitudinal balance metrics, and control authority margins.
type AeroStabilityBreakdown struct {
	Surfaces         []SurfaceAeroContribution `json:"surfaces"`
	CGXM             float64                   `json:"cg_x_m"`
	NPXM             float64                   `json:"np_x_m"`
	MACM             float64                   `json:"mac_m"`
	StaticMarginPct  float64                   `json:"static_margin_pct"`
	WingLoadingKgM2  float64                   `json:"wing_loading_kg_m2"`
	TWDry            float64                   `json:"tw_dry"`
	TWAB             float64                   `json:"tw_ab"`
	ControlAuthority []ControlAuthorityMargin  `json:"control_authority"`
}

// FeasibilitySummary provides a one-shot go/no-go verdict for AI builders and engineers.
type FeasibilitySummary struct {
	WillItFly            bool     `json:"will_it_fly"`
	WillItBuild          bool     `json:"will_it_build"`
	ThermalSafe          bool     `json:"thermal_safe"`
	AirflowConnected     bool     `json:"airflow_connected"`
	Verdict              string   `json:"verdict"`
	TopRisks             []string `json:"top_risks"`
	RecommendedNextEdits []string `json:"recommended_next_edits"`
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

// RichTelemetry bundles the full geometric, balance, clearance, propulsion,
// aero/stability, and feasibility telemetry attached to MCP responses.
type RichTelemetry struct {
	ComponentEnvelopes      []ComponentSpatialEnvelope     `json:"component_envelopes"`
	FuselageStationProfile  []FuselageStationProfileSample `json:"fuselage_station_profile"`
	WingStationCoords       []WingStationsReport           `json:"wing_station_coords"`
	BalanceAndPerformance   BalanceAndPerformance          `json:"balance_and_performance"`
	HardwareClearances      []HardwareItemClearance        `json:"hardware_clearances"`
	PlumbingSummary         PlumbingSummary                `json:"plumbing_summary"`
	PropulsionAirflowReport []PropulsionAirflowPath        `json:"propulsion_airflow_report"`
	AeroStabilityBreakdown  AeroStabilityBreakdown         `json:"aero_stability_breakdown"`
	FeasibilitySummary      FeasibilitySummary             `json:"feasibility_summary"`
}

func computeRichTelemetry(m *model.AircraftModel, hw *hardware.HardwareLayout) RichTelemetry {
	envelopes := computeComponentSpatialEnvelopes(m, hw)
	profile := computeFuselageStationProfile(m)
	wings := computeWingStationCoords(m)
	plumbing := computePlumbingSummary(m, hw)
	bal := computeBalanceAndPerformance(m, hw, plumbing)
	clearances := computeHardwareClearances(m, hw)
	airflow := computePropulsionAirflowReport(m, hw, plumbing)
	aeroBreakdown := computeAeroStabilityBreakdown(m, bal)
	buildSummary := evaluateBuildabilitySummary(m, hw)
	feas := computeFeasibilitySummary(m, buildSummary, bal, clearances, plumbing, airflow, aeroBreakdown)
	return RichTelemetry{
		ComponentEnvelopes:      envelopes,
		FuselageStationProfile:  profile,
		WingStationCoords:       wings,
		BalanceAndPerformance:   bal,
		HardwareClearances:      clearances,
		PlumbingSummary:         plumbing,
		PropulsionAirflowReport: airflow,
		AeroStabilityBreakdown:  aeroBreakdown,
		FeasibilitySummary:      feas,
	}
}

func attachRichTelemetry(out map[string]any, rt RichTelemetry) {
	if out == nil {
		return
	}
	out["component_envelopes"] = rt.ComponentEnvelopes
	out["fuselage_station_profile"] = rt.FuselageStationProfile
	out["wing_station_coords"] = rt.WingStationCoords
	out["balance_and_performance"] = rt.BalanceAndPerformance
	out["hardware_clearances"] = rt.HardwareClearances
	out["plumbing_summary"] = rt.PlumbingSummary
	out["propulsion_airflow_report"] = rt.PropulsionAirflowReport
	out["aero_stability_breakdown"] = rt.AeroStabilityBreakdown
	out["feasibility_summary"] = rt.FeasibilitySummary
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
