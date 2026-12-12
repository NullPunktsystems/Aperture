package livebackend

import (
	"context"
	"fmt"
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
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

		fitsInside := p.item.Mount == hardware.MountExternal || minSkinM >= -0.005
		out = append(out, HardwareItemClearance{
			ID:                 p.item.ID,
			Name:               p.item.Name,
			Category:           string(p.item.Category),
			Mount:              string(p.item.Mount),
			MinSkinClearanceMM: sanitizeFinite(minSkinM*1000.0, 0),
			OMLClearanceM:      sanitizeFinite(minSkinM, 0),
			FitsInsideOML:      fitsInside,
			NearestItem:        nearestID,
			NearestPartID:      nearestID,
			GapMM:              sanitizeFinite(minGapM*1000.0, 0),
			NearestGapM:        sanitizeFinite(minGapM, 0),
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
	for _, nac := range m.Geometry.Nacelles {
		l := math.Max(0.2, nac.Length)
		ri := 0.5 * math.Max(0.1, nac.InletDia)
		re := 0.5 * math.Max(0.1, nac.ExitDia)
		ys := []float64{nac.OriginCAD.Y}
		if nac.Symmetric && math.Abs(nac.OriginCAD.Y) > 1e-4 {
			ys = append(ys, -nac.OriginCAD.Y)
		}
		for _, oy := range ys {
			minX, maxX := nac.OriginCAD.X, nac.OriginCAD.X+l
			axialClear := math.Min(pt.X-minX, maxX-pt.X)
			t := clampFloat((pt.X-minX)/l, 0, 1)
			r := ri + t*(re-ri)
			radClear := r - math.Hypot(pt.Y-oy, pt.Z-nac.OriginCAD.Z)
			cand := math.Min(axialClear, radClear)
			if cand > best {
				best = cand
			}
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
		"wings":                     wings,
		"fuselages":                 fuselages,
		"controls":                  controls,
		"propulsion":                propulsion,
		"buildability":              buildSummary,
		"physics_pulse":             pulse,
		"component_envelopes":       rt.ComponentEnvelopes,
		"balance_and_performance":   rt.BalanceAndPerformance,
		"wing_station_coords":       rt.WingStationCoords,
		"fuselage_station_profile":  rt.FuselageStationProfile,
		"plumbing_summary":          rt.PlumbingSummary,
		"propulsion_airflow_report": rt.PropulsionAirflowReport,
		"aero_stability_breakdown":  rt.AeroStabilityBreakdown,
		"feasibility_summary":       rt.FeasibilitySummary,
		"hardware_clearances":       rt.HardwareClearances,
	}

	if detail == "full" {
		out["part_bbox_m"] = bboxToPartBBox(sfAircraftBBox(m))
	}
	return out, nil
}

func materialMeltLimitK(spec string) float64 {
	s := strings.ToLower(strings.TrimSpace(spec))
	switch {
	case strings.Contains(s, "inconel"), strings.Contains(s, "718"), strings.Contains(s, "nickel"):
		return 1530.0
	case strings.Contains(s, "ti"), strings.Contains(s, "titanium"):
		return 1875.0
	case strings.Contains(s, "steel"), strings.Contains(s, "cr-mo"):
		return 1650.0
	case strings.Contains(s, "cfrp"), strings.Contains(s, "carbon"), strings.Contains(s, "composite"), strings.Contains(s, "im7"):
		return 520.0
	case strings.Contains(s, "7075"), strings.Contains(s, "2024"), strings.Contains(s, "6061"), strings.Contains(s, "al"):
		return 750.0
	default:
		return 750.0
	}
}

func computeComponentSpatialEnvelopes(m *model.AircraftModel, hw *hardware.HardwareLayout) []ComponentSpatialEnvelope {
	if m == nil {
		return []ComponentSpatialEnvelope{}
	}
	out := make([]ComponentSpatialEnvelope, 0, len(m.Geometry.Fuselages)+len(m.Geometry.Wings)+len(m.Geometry.Nacelles)+8)
	makeEnv := func(id, name, kind, role string, bb math3d.BBox3, shellMM float64, rotDeg [3]float64) ComponentSpatialEnvelope {
		if bb.IsEmpty() {
			return ComponentSpatialEnvelope{
				ID: id, Name: name, Kind: kind, Role: role,
				ShellThicknessMM: sanitizeFinite(shellMM, 0),
				RotationDeg:      rotDeg,
			}
		}
		lenX := math.Max(0, bb.Max.X-bb.Min.X)
		widY := math.Max(0, bb.Max.Y-bb.Min.Y)
		hgtZ := math.Max(0, bb.Max.Z-bb.Min.Z)
		return ComponentSpatialEnvelope{
			ID:   id,
			Name: name,
			Kind: kind,
			Role: role,
			BBoxMin: [3]float64{
				sanitizeFinite(bb.Min.X, 0),
				sanitizeFinite(bb.Min.Y, 0),
				sanitizeFinite(bb.Min.Z, 0),
			},
			BBoxMax: [3]float64{
				sanitizeFinite(bb.Max.X, 0),
				sanitizeFinite(bb.Max.Y, 0),
				sanitizeFinite(bb.Max.Z, 0),
			},
			Centroid: [3]float64{
				sanitizeFinite(0.5*(bb.Min.X+bb.Max.X), 0),
				sanitizeFinite(0.5*(bb.Min.Y+bb.Max.Y), 0),
				sanitizeFinite(0.5*(bb.Min.Z+bb.Max.Z), 0),
			},
			SpanM:            sanitizeFinite(widY, 0),
			LengthM:          sanitizeFinite(lenX, 0),
			MaxWidthM:        sanitizeFinite(widY, 0),
			MaxHeightM:       sanitizeFinite(hgtZ, 0),
			ShellThicknessMM: sanitizeFinite(shellMM, 0),
			RotationDeg:      rotDeg,
		}
	}

	for _, f := range m.Geometry.Fuselages {
		shellMM := f.ShellThicknessM * 1000.0
		if shellMM <= 0 {
			if f.IsCanopy() {
				shellMM = 18.0
			} else {
				shellMM = 2.5
			}
		}
		out = append(out, makeEnv(f.ID, f.Name, "fuselage", f.Role, sfFuselageBBox(f), shellMM, [3]float64{0, 0, 0}))
	}
	for _, w := range m.Geometry.Wings {
		bb := sfWingBBox(w)
		dihDeg := 0.0
		sweepDeg := 0.0
		if len(w.Sections) > 0 {
			dihs := sfEffectiveWingDihedrals(w)
			dihDeg = dihs[len(dihs)-1] * 180.0 / math.Pi
			if len(w.Sections) > 1 {
				sweepDeg = w.Sections[1].SweepRad * 180.0 / math.Pi
			} else {
				sweepDeg = w.Sections[0].SweepRad * 180.0 / math.Pi
			}
		}
		pitchDeg := w.Incidence * 180.0 / math.Pi
		skinMM := 2.0
		if strings.Contains(strings.ToLower(m.Structure.MaterialSpec), "ti") {
			skinMM = 2.5
		}
		out = append(out, makeEnv(w.ID, w.Name, "wing", w.Role, bb, skinMM, [3]float64{
			sanitizeFinite(dihDeg, 0),
			sanitizeFinite(pitchDeg, 0),
			sanitizeFinite(sweepDeg, 0),
		}))
	}
	for _, nac := range m.Geometry.Nacelles {
		r := 0.5 * math.Max(nac.InletDia, nac.ExitDia)
		if r <= 0 {
			r = 0.25
		}
		l := math.Max(0.2, nac.Length)
		bb := math3d.EmptyBBox3()
		ys := []float64{nac.OriginCAD.Y}
		if nac.Symmetric && math.Abs(nac.OriginCAD.Y) > 1e-4 {
			ys = append(ys, -nac.OriginCAD.Y)
		}
		for _, oy := range ys {
			bb.Expand(math3d.Vec3{X: nac.OriginCAD.X, Y: oy - r, Z: nac.OriginCAD.Z - r})
			bb.Expand(math3d.Vec3{X: nac.OriginCAD.X + l, Y: oy + r, Z: nac.OriginCAD.Z + r})
		}
		out = append(out, makeEnv(nac.ID, nac.Name, "nacelle", "nacelle", bb, 3.0, [3]float64{0, 0, 0}))
	}
	if hw != nil {
		for _, it := range hw.Items {
			bb := math3d.EmptyBBox3()
			for _, b := range it.InstanceBBoxes() {
				bb.Expand(b.Min)
				bb.Expand(b.Max)
			}
			out = append(out, makeEnv(it.ID, it.Name, "hardware", string(it.Category), bb, 0, [3]float64{0, 0, 0}))
		}
	}
	return out
}

func computePropulsionAirflowReport(m *model.AircraftModel, hw *hardware.HardwareLayout, plumbing PlumbingSummary) []PropulsionAirflowPath {
	out := make([]PropulsionAirflowPath, 0, max(len(plumbing.Exhausts), len(m.Propulsion)))
	meltLimitK := 750.0
	if m != nil {
		meltLimitK = materialMeltLimitK(m.Structure.MaterialSpec)
	}

	// Build map of air tunnels by engine ID.
	tunnelsByEng := make(map[string]hardware.AirTunnelRoute, len(plumbing.AirTunnels))
	for _, t := range plumbing.AirTunnels {
		tunnelsByEng[t.EngineID] = t
	}

	// Build map of hardware items by ID for name/position lookup.
	hwByID := make(map[string]hardware.HardwareItem)
	if hw != nil {
		for _, it := range hw.Items {
			hwByID[it.ID] = it
		}
	}

	for _, ex := range plumbing.Exhausts {
		tun, hasTun := tunnelsByEng[ex.EngineID]
		engName := ex.EngineID
		compFace := ex.PlumeOriginCAD
		nozzleExit := ex.PlumeOriginCAD
		if it, ok := hwByID[ex.EngineID]; ok {
			engName = it.Name
			compFace = math3d.Vec3{X: it.PositionCAD.X - 0.5*it.LengthM, Y: it.PositionCAD.Y, Z: it.PositionCAD.Z}
			if nozzleExit == (math3d.Vec3{}) {
				nozzleExit = math3d.Vec3{X: it.PositionCAD.X + 0.5*it.LengthM, Y: it.PositionCAD.Y, Z: it.PositionCAD.Z}
			}
		}

		intakeFace := compFace
		ductPath := make([][3]float64, 0, len(tun.Waypoints)+2)
		if hasTun && len(tun.Waypoints) > 0 {
			intakeFace = tun.Waypoints[0]
			for _, wp := range tun.Waypoints {
				ductPath = append(ductPath, [3]float64{sanitizeFinite(wp.X, 0), sanitizeFinite(wp.Y, 0), sanitizeFinite(wp.Z, 0)})
			}
		} else {
			ductPath = append(ductPath,
				[3]float64{sanitizeFinite(intakeFace.X, 0), sanitizeFinite(intakeFace.Y, 0), sanitizeFinite(intakeFace.Z, 0)},
				[3]float64{sanitizeFinite(compFace.X, 0), sanitizeFinite(compFace.Y, 0), sanitizeFinite(compFace.Z, 0)},
			)
		}

		plumeLen := ex.PlumeLengthM
		if plumeLen <= 0 {
			plumeLen = 6.0
		}
		exitVec := [3]float64{1, 0, 0}
		centerline := make([][3]float64, 0, 5)
		for k := 0; k <= 4; k++ {
			frac := float64(k) / 4.0
			centerline = append(centerline, [3]float64{
				sanitizeFinite(nozzleExit.X+frac*plumeLen, 0),
				sanitizeFinite(nozzleExit.Y, 0),
				sanitizeFinite(nozzleExit.Z, 0),
			})
		}

		closestID := "none"
		closestDist := math.Inf(1)
		predTempK := 300.0
		matLimit := meltLimitK
		thermalSafe := true

		// Check explicit plume hazards first (highest fidelity thermal impingement).
		for _, h := range ex.PlumeHazards {
			d := math.Max(0, h.GapM)
			if h.PlumeTempK > predTempK {
				predTempK = h.PlumeTempK
				closestID = h.TargetID
				closestDist = d
				if h.MaterialMeltK > 0 {
					matLimit = h.MaterialMeltK
				}
			}
			if h.MeltsMetal || (h.MaterialLimitK > 0 && h.PlumeTempK > h.MaterialLimitK) {
				thermalSafe = false
			}
		}
		// Also measure geometric proximity from plume centerline to aft wings/tails if no hazard recorded.
		if m != nil && math.IsInf(closestDist, 1) {
			for _, w := range m.Geometry.Wings {
				bb := sfWingBBox(w)
				if bb.Max.X < nozzleExit.X-0.2 {
					continue
				}
				probe := math3d.Vec3{X: math.Max(nozzleExit.X, 0.5*(bb.Min.X+bb.Max.X)), Y: nozzleExit.Y, Z: nozzleExit.Z}
				d := pointToBBoxDistM(probe, bb)
				if d < closestDist {
					closestDist = d
					closestID = w.ID
				}
			}
			if math.IsInf(closestDist, 1) {
				closestDist = plumeLen
			}
			// Estimate radiative skin heating if structure is near plume cone.
			if closestDist < 1.5 && ex.PlumePeakTempK > 300 {
				atten := math.Exp(-closestDist / 0.65)
				predTempK = 300.0 + (ex.PlumePeakTempK-300.0)*0.35*atten
			}
		}
		if predTempK >= matLimit {
			thermalSafe = false
		}

		out = append(out, PropulsionAirflowPath{
			EngineID:                ex.EngineID,
			EngineName:              engName,
			IntakeID:                tun.IntakeID,
			ExhaustID:               ex.ExhaustID,
			IntakeFaceCADM:          [3]float64{sanitizeFinite(intakeFace.X, 0), sanitizeFinite(intakeFace.Y, 0), sanitizeFinite(intakeFace.Z, 0)},
			DuctPathCADM:            ductPath,
			CompressorFaceCADM:      [3]float64{sanitizeFinite(compFace.X, 0), sanitizeFinite(compFace.Y, 0), sanitizeFinite(compFace.Z, 0)},
			NozzleExitCADM:          [3]float64{sanitizeFinite(nozzleExit.X, 0), sanitizeFinite(nozzleExit.Y, 0), sanitizeFinite(nozzleExit.Z, 0)},
			ExhaustExitVector:       exitVec,
			PlumeConeCenterlineCADM: centerline,
			PlumeExitRadiusM:        sanitizeFinite(ex.PlumeExitRadiusM, 0),
			PlumeHalfAngleDeg:       sanitizeFinite(ex.PlumeHalfAngleDeg, 7.5),
			PlumeLengthM:            sanitizeFinite(plumeLen, 0),
			ClosestStructureID:      closestID,
			ClosestStructureDistM:   sanitizeFinite(closestDist, 0),
			PredictedSkinTempK:      sanitizeFinite(predTempK, 300),
			MaterialMeltLimitK:      sanitizeFinite(matLimit, 750),
			ThermalSafe:             thermalSafe,
			AirflowConnected:        !hasTun || tun.Connected,
			ExhaustUnobstructed:     ex.Unobstructed,
		})
	}

	// Fallback to model.Propulsion specs if no hardware engines were placed.
	if len(out) == 0 && m != nil {
		for _, p := range m.Propulsion {
			nozzle := p.ThrustPointCAD
			intake := math3d.Vec3{X: math.Max(0, nozzle.X-3.5), Y: nozzle.Y, Z: nozzle.Z}
			comp := math3d.Vec3{X: math.Max(intake.X, nozzle.X-1.8), Y: nozzle.Y, Z: nozzle.Z}
			plumeLen := 6.0
			centerline := make([][3]float64, 0, 5)
			for k := 0; k <= 4; k++ {
				frac := float64(k) / 4.0
				centerline = append(centerline, [3]float64{
					sanitizeFinite(nozzle.X+frac*plumeLen, 0),
					sanitizeFinite(nozzle.Y, 0),
					sanitizeFinite(nozzle.Z, 0),
				})
			}
			out = append(out, PropulsionAirflowPath{
				EngineID:                p.ID,
				EngineName:              p.Name,
				IntakeFaceCADM:          [3]float64{intake.X, intake.Y, intake.Z},
				DuctPathCADM:            [][3]float64{{intake.X, intake.Y, intake.Z}, {comp.X, comp.Y, comp.Z}},
				CompressorFaceCADM:      [3]float64{comp.X, comp.Y, comp.Z},
				NozzleExitCADM:          [3]float64{nozzle.X, nozzle.Y, nozzle.Z},
				ExhaustExitVector:       [3]float64{1, 0, 0},
				PlumeConeCenterlineCADM: centerline,
				PlumeExitRadiusM:        0.35,
				PlumeHalfAngleDeg:       7.5,
				PlumeLengthM:            plumeLen,
				ClosestStructureID:      "none",
				ClosestStructureDistM:   plumeLen,
				PredictedSkinTempK:      310.0,
				MaterialMeltLimitK:      meltLimitK,
				ThermalSafe:             true,
				AirflowConnected:        true,
				ExhaustUnobstructed:     true,
			})
		}
	}
	return out
}

func pointToBBoxDistM(p math3d.Vec3, b math3d.BBox3) float64 {
	dx := math.Max(0, math.Max(b.Min.X-p.X, p.X-b.Max.X))
	dy := math.Max(0, math.Max(b.Min.Y-p.Y, p.Y-b.Max.Y))
	dz := math.Max(0, math.Max(b.Min.Z-p.Z, p.Z-b.Max.Z))
	return math.Sqrt(dx*dx + dy*dy + dz*dz)
}

func computeAeroStabilityBreakdown(m *model.AircraftModel, bal BalanceAndPerformance) AeroStabilityBreakdown {
	out := AeroStabilityBreakdown{
		Surfaces:         []SurfaceAeroContribution{},
		CGXM:             bal.CGXM,
		NPXM:             bal.NeutralPointXM,
		StaticMarginPct:  bal.StaticMarginPct,
		WingLoadingKgM2:  bal.WingLoadingKgM2,
		TWDry:            bal.TWDry,
		TWAB:             bal.TWAB,
		ControlAuthority: []ControlAuthorityMargin{},
	}
	if m == nil {
		return out
	}
	out.MACM = sanitizeFinite(m.Ref.CRef, 0)

	type rawSurf struct {
		wingID string
		role   string
		area   float64
		mac    float64
		acX    float64
		liftW  float64
		dragW  float64
	}
	var raws []rawSurf
	var totalLiftW, totalDragW float64

	for _, w := range m.Geometry.Wings {
		if len(w.Sections) < 2 {
			continue
		}
		role := strings.ToLower(strings.TrimSpace(w.Role))
		if role == "" {
			role = "main_wing"
		}
		dihedrals := sfEffectiveWingDihedrals(w)
		var halfArea, macNum, macXNum, totalArea float64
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
			c0, c1 := prev.Chord, sec.Chord
			segPlan := 0.5 * (c0 + c1) * math.Abs(ds)
			totalArea += segPlan
			projHoriz := math.Abs(ds * cosD)
			if projHoriz > 1e-9 && c0 > 1e-9 {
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
		mult := 1.0
		if w.Symmetric {
			mult = 2.0
		}
		area := totalArea * mult
		surfMAC := 0.0
		surfACX := w.OriginCAD.X
		if halfArea > 1e-9 {
			surfMAC = macNum / halfArea
			surfACX = (macXNum / halfArea) + 0.25*surfMAC
		}
		liftW := 0.0
		if role != "vstab" && role != "winglet" && halfArea > 1e-9 {
			eff := 1.0
			if role == "hstab" || role == "vtail" {
				eff = 0.85
			}
			liftW = eff * halfArea * mult
		}
		dragW := math.Max(0, area)
		totalLiftW += liftW
		totalDragW += dragW
		raws = append(raws, rawSurf{
			wingID: w.ID, role: role, area: area, mac: surfMAC, acX: surfACX, liftW: liftW, dragW: dragW,
		})
	}

	for _, r := range raws {
		lf := 0.0
		npContrib := 0.0
		if totalLiftW > 1e-9 && r.liftW > 0 {
			lf = r.liftW / totalLiftW
			npContrib = lf * r.acX
		}
		df := 0.0
		if totalDragW > 1e-9 {
			df = r.dragW / totalDragW
		}
		out.Surfaces = append(out.Surfaces, SurfaceAeroContribution{
			WingID:          r.wingID,
			Role:            r.role,
			AreaM2:          sanitizeFinite(r.area, 0),
			MACM:            sanitizeFinite(r.mac, 0),
			ACXM:            sanitizeFinite(r.acX, 0),
			LiftFraction:    sanitizeFinite(lf, 0),
			DragFraction:    sanitizeFinite(df, 0),
			NPContributionM: sanitizeFinite(npContrib, 0),
		})
	}

	// Control surface authority margins.
	for _, cs := range m.Geometry.Controls {
		maxDeg := math.Max(math.Abs(cs.MinDeflRad), math.Abs(cs.MaxDeflRad)) * 180.0 / math.Pi
		if maxDeg <= 0 {
			maxDeg = 25.0
		}
		axis := "pitch"
		estTrim := math.Abs(bal.StaticMarginPct) * 0.28
		switch strings.ToLower(strings.TrimSpace(cs.Type)) {
		case "aileron":
			axis = "roll"
			estTrim = 1.5
		case "rudder":
			axis = "yaw"
			estTrim = 1.0
		case "flap", "slat":
			axis = "high_lift"
			estTrim = 0.0
		case "ruddervator", "elevon":
			axis = "pitch_yaw"
			estTrim = math.Abs(bal.StaticMarginPct)*0.25 + 1.0
		}
		if estTrim > maxDeg {
			estTrim = maxDeg
		}
		margin := math.Max(0, maxDeg-estTrim)
		out.ControlAuthority = append(out.ControlAuthority, ControlAuthorityMargin{
			ControlID:            cs.ID,
			ParentWingID:         cs.ParentID,
			Axis:                 axis,
			MaxDeflectionDeg:     sanitizeFinite(maxDeg, 25),
			EstimatedTrimDeflDeg: sanitizeFinite(estTrim, 0),
			RemainingMarginDeg:   sanitizeFinite(margin, 0),
			AuthorityOK:          margin >= 5.0 || axis == "high_lift",
		})
	}
	return out
}

func computeFeasibilitySummary(
	m *model.AircraftModel,
	build BuildabilitySummary,
	bal BalanceAndPerformance,
	clearances []HardwareItemClearance,
	plumbing PlumbingSummary,
	airflow []PropulsionAirflowPath,
	aero AeroStabilityBreakdown,
) FeasibilitySummary {
	willBuild := build.Buildable && build.BlockerCount == 0
	thermalSafe := len(plumbing.ExhaustPlumeHazards) == 0
	airflowConnected := true
	for _, ap := range airflow {
		if !ap.ThermalSafe {
			thermalSafe = false
		}
		if !ap.AirflowConnected || !ap.ExhaustUnobstructed {
			airflowConnected = false
		}
	}
	if plumbing.AirTunnelCount > 0 && plumbing.ConnectedAirTunnels < plumbing.AirTunnelCount {
		airflowConnected = false
	}
	if plumbing.ExhaustExitCount > 0 && plumbing.UnobstructedExhausts < plumbing.ExhaustExitCount {
		airflowConnected = false
	}

	hasWings := m != nil && len(m.Geometry.Wings) > 0
	flyableVerdict := bal.FlyableVerdict == "STABLE_FLYABLE" || bal.FlyableVerdict == "FBW_REQUIRED_RELAXED"
	willFly := hasWings && willBuild && flyableVerdict && thermalSafe && airflowConnected

	risks := make([]string, 0, 6)
	edits := make([]string, 0, 6)

	for _, b := range build.Blockers {
		risks = append(risks, fmt.Sprintf("DFM %s (%s): %s", b.RuleID, b.ComponentID, b.Message))
		if b.FixHint != "" {
			edits = append(edits, fmt.Sprintf("[%s:%s] %s", b.RuleID, b.ComponentID, b.FixHint))
		}
	}
	if !flyableVerdict && bal.FixHint != "" {
		risks = append(risks, fmt.Sprintf("Flight balance/power (%s): SM %+.1f%% MAC, T/W %.2f (AB %.2f)", bal.FlyableVerdict, bal.StaticMarginPct, bal.TWDry, bal.TWAB))
		edits = append(edits, bal.FixHint)
	}
	for _, h := range plumbing.ExhaustPlumeHazards {
		risks = append(risks, fmt.Sprintf("Thermal plume hazard (%s -> %s): %.0fK vs %.0fK limit", h.EngineID, h.TargetID, h.PlumeTempK, h.MaterialLimitK))
		if h.FixHint != "" {
			edits = append(edits, h.FixHint)
		}
	}
	for _, c := range clearances {
		if !c.FitsInsideOML {
			risks = append(risks, fmt.Sprintf("Hardware OML protrusion (%s): clearance %.3fm", c.ID, c.OMLClearanceM))
			edits = append(edits, fmt.Sprintf("Move hardware %q inward by %.0f mm or widen enclosing fuselage/nacelle", c.ID, math.Abs(c.MinSkinClearanceMM)+10.0))
		}
	}
	for _, ca := range aero.ControlAuthority {
		if !ca.AuthorityOK {
			risks = append(risks, fmt.Sprintf("Low control authority on %s (%s): remaining margin %.1f deg", ca.ControlID, ca.Axis, ca.RemainingMarginDeg))
			edits = append(edits, fmt.Sprintf("Increase deflection limit or chord fraction on control surface %q", ca.ControlID))
		}
	}

	verdict := "FLIGHT_READY"
	if !willBuild {
		verdict = "UNBUILDABLE"
	} else if !willFly {
		verdict = "REVIEW_REQUIRED"
	}

	return FeasibilitySummary{
		WillItFly:            willFly,
		WillItBuild:          willBuild,
		ThermalSafe:          thermalSafe,
		AirflowConnected:     airflowConnected,
		Verdict:              verdict,
		TopRisks:             risks,
		RecommendedNextEdits: edits,
	}
}
