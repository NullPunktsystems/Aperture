// Package hardware delegates Aperture's 3D hardware catalog, internal/external
// packaging layouts, OML/AABB clash auditing, propulsion plumbing, built-up
// mass/CG/inertia, coupled drag/RCS/thrust deltas, turbine cycle sizing, and
// hardware control APIs to Gongjang-core/pkg/hardware via a thin AircraftModel
// <-> Envelope adapter.
package hardware

import (
	"fmt"
	"math"
	"regexp"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	corehw "github.com/NullPunktsystems/Gongjang-core/pkg/hardware"
	"github.com/NullPunktsystems/Gongjang-core/pkg/license"
)

type (
	Category                 = corehw.Category
	MountType                = corehw.MountType
	NozzleStyle              = corehw.NozzleStyle
	CatalogEntry             = corehw.CatalogEntry
	HardwareItem             = corehw.HardwareItem
	HardwareLayout           = corehw.HardwareLayout
	IssueKind                = corehw.IssueKind
	PackagingIssue           = corehw.PackagingIssue
	PackagingReport          = corehw.PackagingReport
	CGEnvelopePoint          = corehw.CGEnvelopePoint
	BuiltUpMassReport        = corehw.BuiltUpMassReport
	CoupledAeroPropDeltas    = corehw.CoupledAeroPropDeltas
	AirTunnelRoute           = corehw.AirTunnelRoute
	ExhaustPlumeHazard       = corehw.ExhaustPlumeHazard
	ExhaustRoute             = corehw.ExhaustRoute
	FuelPipeRoute            = corehw.FuelPipeRoute
	PropulsionPlumbingReport = corehw.PropulsionPlumbingReport
	TurbineCycleParams       = corehw.TurbineCycleParams
	TurbineCycleEstimate     = corehw.TurbineCycleEstimate
)

const (
	CategoryEngine      = corehw.CategoryEngine
	CategoryInletNozzle = corehw.CategoryInletNozzle
	CategoryFuel        = corehw.CategoryFuel
	CategoryAvionics    = corehw.CategoryAvionics
	CategoryCockpit     = corehw.CategoryCockpit
	CategoryWeapons     = corehw.CategoryWeapons
	CategoryGear        = corehw.CategoryGear

	MountInternal = corehw.MountInternal
	MountExternal = corehw.MountExternal

	NozzleTurkeyFeather   = corehw.NozzleTurkeyFeather
	NozzleStealth2D       = corehw.NozzleStealth2D
	NozzleStealthSawtooth = corehw.NozzleStealthSawtooth
	NozzleTVC3D           = corehw.NozzleTVC3D
	NozzleHighBPRCowl     = corehw.NozzleHighBPRCowl
	NozzleVTOL4Nozzle     = corehw.NozzleVTOL4Nozzle
	NozzleTurboprop       = corehw.NozzleTurboprop
	NozzlePistonProp      = corehw.NozzlePistonProp

	IssueProtrusion     = corehw.IssueProtrusion
	IssueClash          = corehw.IssueClash
	IssuePowerDeficit   = corehw.IssuePowerDeficit
	IssueThermalDeficit = corehw.IssueThermalDeficit
	IssueInvalidData    = corehw.IssueInvalidData
)

var (
	ValidNozzleStyle               = corehw.ValidNozzleStyle
	Lookup                         = corehw.Lookup
	ControlAPIForCatalogID         = corehw.ControlAPIForCatalogID
	ControlAPIsForLayout           = corehw.ControlAPIsForLayout
	ExportLayoutFirmwareC99        = corehw.ExportLayoutFirmwareC99
	ControlAPIForEntry             = corehw.ControlAPIForEntry
	EstimateCycleFromTurbineParams = corehw.EstimateCycleFromTurbineParams
)

const evalCatalogSubsetLimit = 12

var commercialForbiddenHWRE = regexp.MustCompile(`(?i)missile|ordnance|weapon|bomb|pylon|tactical|stealth`)

// evalStarterCatalogIDs curates the 12-item Free Evaluation starter subset so civil
// UAV and sounding-rocket builders have essential motors, batteries, FC, sensors, and tanks.
var evalStarterCatalogIDs = []string{
	"np_motor_outrunner_80kv",
	"solid_state_battery_pack",
	"np_board_fc_h7",
	"rotax_915_is",
	"sensor_imu_civil_6dof",
	"sensor_gnss_rtk_dualband",
	"sensor_pitot_aoa_heated",
	"camera_gimbal_stabilized",
	"gear_uav_civil",
	"payload_pod_standard",
	"sensor_fairing_eo",
	"aux_fuel_battery_pod",
}

var civilianReplacementEntries = []CatalogEntry{
	{
		ID: "payload_pod_standard", Name: "Payload Pod", Category: CategoryAvionics,
		Mount: MountExternal, LengthM: 0.90, WidthM: 0.22, HeightM: 0.22,
		DryMassKg: 4.5, PowerDrawKW: 0.15, HeatRejectKW: 0.10, DragAreaM2: 0.038,
		Notes: "Modular civilian instrumentation and telemetry payload pod with editable mass and drag.",
	},
	{
		ID: "sensor_fairing_eo", Name: "Sensor Fairing", Category: CategoryAvionics,
		Mount: MountExternal, LengthM: 0.55, WidthM: 0.18, HeightM: 0.16,
		DryMassKg: 1.8, PowerDrawKW: 0.08, HeatRejectKW: 0.05, DragAreaM2: 0.024,
		Notes: "Low-drag aerodynamic optical/multispectral sensor fairing for survey UAVs.",
	},
	{
		ID: "camera_gimbal_stabilized", Name: "Camera Gimbal", Category: CategoryAvionics,
		Mount: MountExternal, LengthM: 0.24, WidthM: 0.22, HeightM: 0.26,
		DryMassKg: 1.4, PowerDrawKW: 0.06, HeatRejectKW: 0.04, DragAreaM2: 0.032,
		Notes: "2-axis gyro-stabilized civilian mapping and inspection camera gimbal.",
	},
	{
		ID: "aux_fuel_battery_pod", Name: "Auxiliary Fuel/Battery Pod", Category: CategoryFuel,
		Mount: MountExternal, LengthM: 0.95, WidthM: 0.20, HeightM: 0.20,
		DryMassKg: 2.2, FuelCapacityKg: 8.0, DragAreaM2: 0.035,
		Notes: "External range-extender battery or auxiliary fuel pod for endurance missions.",
	},
	{
		ID: "gear_uav_civil", Name: "Civil UAV Landing Gear", Category: CategoryGear,
		Mount: MountExternal, LengthM: 0.45, WidthM: 0.55, HeightM: 0.30,
		DryMassKg: 1.6, DragAreaM2: 0.045,
		Notes: "Lightweight composite tricycle landing gear for civil fixed-wing UAVs.",
	},
	{
		ID: "sensor_imu_civil_6dof", Name: "Industrial 6-DOF IMU", Category: CategoryAvionics,
		Mount: MountInternal, LengthM: 0.06, WidthM: 0.05, HeightM: 0.03,
		DryMassKg: 0.12, PowerDrawKW: 0.005, HeatRejectKW: 0.003,
		Notes: "Temperature-compensated industrial 6-DOF MEMS inertial measurement unit.",
	},
}

func isCommercialCatalogEntrySafe(e CatalogEntry) bool {
	if e.Category == CategoryWeapons {
		return false
	}
	if commercialForbiddenHWRE.MatchString(e.ID) ||
		commercialForbiddenHWRE.MatchString(e.Name) ||
		commercialForbiddenHWRE.MatchString(string(e.Category)) ||
		commercialForbiddenHWRE.MatchString(e.Notes) {
		return false
	}
	return true
}

func sanitizeCommercialCatalog(all []CatalogEntry) []CatalogEntry {
	out := make([]CatalogEntry, 0, len(all)+len(civilianReplacementEntries))
	seen := make(map[string]bool, len(all)+len(civilianReplacementEntries))
	for _, rep := range civilianReplacementEntries {
		out = append(out, rep)
		seen[rep.ID] = true
	}
	for _, e := range all {
		if seen[e.ID] || !isCommercialCatalogEntrySafe(e) {
			continue
		}
		out = append(out, e)
		seen[e.ID] = true
	}
	return out
}

// OEMCatalog returns the full OEM/ATA hardware catalog when the active
// license authorizes FeatureOEMCatalog, or a license.ErrLocked error in
// Public Free Evaluation Mode.
func OEMCatalog() ([]CatalogEntry, error) {
	if err := evalgate.CheckFeature(license.FeatureOEMCatalog); err != nil {
		return nil, err
	}
	return filterCatalogForBuild(corehw.Catalog()), nil
}

// Catalog returns all commercial hardware entries when licensed, or a curated
// 12-item starter evaluation subset in Public Free Evaluation Mode.
func Catalog() []CatalogEntry {
	all := filterCatalogForBuild(corehw.Catalog())
	if evalgate.Allows(license.FeatureOEMCatalog) || len(all) <= evalCatalogSubsetLimit {
		return all
	}
	byID := make(map[string]CatalogEntry, len(all))
	for _, e := range all {
		byID[e.ID] = e
	}
	out := make([]CatalogEntry, 0, evalCatalogSubsetLimit)
	seen := make(map[string]bool, evalCatalogSubsetLimit)
	for _, id := range evalStarterCatalogIDs {
		if e, ok := byID[id]; ok && !seen[id] {
			out = append(out, e)
			seen[id] = true
			if len(out) >= evalCatalogSubsetLimit {
				return out
			}
		}
	}
	for _, e := range all {
		if !seen[e.ID] {
			out = append(out, e)
			seen[e.ID] = true
			if len(out) >= evalCatalogSubsetLimit {
				break
			}
		}
	}
	return out
}

// ByCategory returns hardware entries in cat filtered by active license tier and build profile.
func ByCategory(cat Category) []CatalogEntry {
	sub := Catalog()
	out := make([]CatalogEntry, 0, len(sub))
	for _, e := range sub {
		if e.Category == cat {
			out = append(out, e)
		}
	}
	return out
}

// ByID returns the commercial hardware catalog entry for id, enforcing
// FeatureOEMCatalog for items outside the 12-item Free Evaluation starter subset.
func ByID(id string) (CatalogEntry, error) {
	for _, e := range Catalog() {
		if e.ID == id {
			return e, nil
		}
	}
	if !evalgate.Allows(license.FeatureOEMCatalog) {
		for _, e := range filterCatalogForBuild(corehw.Catalog()) {
			if e.ID == id {
				return CatalogEntry{}, evalgate.CheckFeature(license.FeatureOEMCatalog)
			}
		}
	}
	return CatalogEntry{}, fmt.Errorf("hardware: unknown catalog item %q", id)
}

// AircraftToEnvelope adapts an Aperture AircraftModel to a domain-agnostic
// Gongjang-core hardware Envelope.
func AircraftToEnvelope(m *model.AircraftModel) *corehw.Envelope {
	if m == nil {
		return nil
	}
	var tags []string
	if len(m.Meta.Tags) > 0 {
		tags = make([]string, len(m.Meta.Tags))
		copy(tags, m.Meta.Tags)
	}
	env := &corehw.Envelope{
		ID:             m.Meta.ID,
		Name:           m.Meta.Name,
		Classification: m.Meta.Classification,
		MaterialSpec:   m.Structure.MaterialSpec,
		Tags:           tags,
		SRef:           m.Ref.SRef,
		CRef:           m.Ref.CRef,
		BRef:           m.Ref.BRef,
		MRCCAD:         m.Ref.MRCCAD,
		NLimitPos:      m.Structure.NLimitPos,
		Bodies:         make([]corehw.BodyEnvelope, 0, len(m.Geometry.Fuselages)),
		Wings:          make([]corehw.SurfaceEnvelope, 0, len(m.Geometry.Wings)),
		Nacelles:       make([]corehw.NacelleSpec, 0, len(m.Geometry.Nacelles)),
		MassItems:      make([]corehw.MassItemSpec, 0, len(m.MassItems)),
	}
	for _, rawF := range m.Geometry.Fuselages {
		for _, f := range component.ExpandFuselageSpecs(rawF) {
			rollRad := f.RotationDeg.X * math.Pi / 180.0
			cosR, sinR := math.Abs(math.Cos(rollRad)), math.Abs(math.Sin(rollRad))
			secs := make([]corehw.BodySection, len(f.Sections))
			for i, s := range f.Sections {
				w, h := s.Width, s.Height
				if math.Abs(f.RotationDeg.X) > 1e-6 {
					w = s.Width*cosR + s.Height*sinR
					h = s.Width*sinR + s.Height*cosR
				}
				secs[i] = corehw.BodySection{
					StationX: s.StationX,
					CenterZ:  s.CenterZ,
					Width:    w,
					Height:   h,
					ExpTop:   s.ExpTop,
					ExpBot:   s.ExpBot,
				}
			}
			env.Bodies = append(env.Bodies, corehw.BodyEnvelope{
				ID:              f.ID,
				Name:            f.Name,
				Role:            f.Role,
				OriginCAD:       f.OriginCAD,
				Sections:        secs,
				OpenAft:         f.OpenAft,
				WallThicknessMM: f.EffectiveWallThicknessMM(),
			})
		}
	}
	for _, rawW := range m.Geometry.Wings {
		for _, w := range component.ExpandWingRadialSpecs(rawW) {
			rollRad := w.RotationDeg.X * math.Pi / 180.0
			secs := make([]corehw.SurfaceSection, len(w.Sections))
			for i, s := range w.Sections {
				secs[i] = corehw.SurfaceSection{
					SpanY:       s.SpanY,
					Chord:       s.Chord,
					SweepRad:    s.SweepRad,
					SweepFrac:   s.SweepFrac,
					Dihedral:    s.Dihedral + rollRad,
					ThickMax:    s.Airfoil.ThickMax,
					AirfoilCode: s.Airfoil.Code,
					OffsetCAD:   s.OffsetCAD,
				}
			}
			env.Wings = append(env.Wings, corehw.SurfaceEnvelope{
				ID:              w.ID,
				Name:            w.Name,
				Role:            w.Role,
				Symmetric:       w.Symmetric,
				OriginCAD:       w.OriginCAD,
				Sections:        secs,
				SkinThicknessMM: w.EffectiveSkinThicknessMM(),
			})
		}
	}
	for _, n := range m.Geometry.Nacelles {
		env.Nacelles = append(env.Nacelles, corehw.NacelleSpec{
			ID:        n.ID,
			OriginCAD: n.OriginCAD,
			Length:    n.Length,
			MaxDia:    n.MaxDia,
			Symmetric: n.Symmetric,
		})
	}
	for _, mi := range m.MassItems {
		if !mi.CGCAD.IsFinite() {
			continue
		}
		mKg := 0.0
		if isFinite(mi.MassKg) && mi.MassKg > 0 {
			mKg += mi.MassKg
		}
		if isFinite(mi.FuelMassKg) && mi.FuelMassKg > 0 {
			mKg += mi.FuelMassKg
		}
		if mKg <= 0 {
			continue
		}
		env.MassItems = append(env.MassItems, corehw.MassItemSpec{
			ID:     mi.ID,
			MassKg: mKg,
			CGCAD:  mi.CGCAD,
		})
	}
	return env
}

// DefaultLayoutForModel generates a zero-protrusion, zero-clash default hardware
// layout scaled to the exact fuselage & wing dimensions of m.
func DefaultLayoutForModel(m *model.AircraftModel) *HardwareLayout {
	env := AircraftToEnvelope(m)
	if m != nil && env != nil && len(env.Bodies) > 0 && len(env.Bodies[0].Sections) >= 2 {
		idLower := strings.ToLower(m.Meta.ID + " " + m.Meta.Name + " " + m.Meta.Classification + " " + strings.Join(m.Meta.Tags, " "))
		if strings.Contains(idLower, "arrow-x1") || strings.Contains(idLower, "arrow_x1") || strings.Contains(idLower, "the-arrow") {
			return buildArrowX1Layout(env.Bodies[0])
		}
	}
	return corehw.DefaultLayoutForEnvelope(env)
}

func buildArrowX1Layout(f corehw.BodyEnvelope) *HardwareLayout {
	layout := &HardwareLayout{
		FuelFraction: 1.0,
		Items:        make([]HardwareItem, 0, 17),
	}
	x0 := f.OriginCAD.X + f.Sections[0].StationX
	x1 := f.OriginCAD.X + f.Sections[len(f.Sections)-1].StationX
	fLen := x1 - x0
	if !isFinite(fLen) || fLen <= 1e-4 {
		return layout
	}
	margin := math.Max(0.03, math.Min(0.08, fLen*0.004))
	addFitted := func(catID, instID string, fStart, fEnd, yOff float64, sym bool, zFrac, scale float64) *HardwareItem {
		it, ok := corehw.FitItemInBody(f, catID, instID, x0+fStart*fLen, x0+fEnd*fLen, yOff, sym, zFrac, scale, margin)
		if !ok {
			return nil
		}
		layout.Items = append(layout.Items, it)
		return &layout.Items[len(layout.Items)-1]
	}
	addFitted("aesa_an_apg_77", "nose_aesa_radar", 0.085, 0.145, 0, false, 0.0, 0.90)
	addFitted("eots_irst_turret", "nose_eots", 0.155, 0.195, 0, false, -0.45, 0.90)
	addFitted("aces_ii_cockpit", "pilot_cockpit", 0.205, 0.315, 0, false, 0.20, 0.95)
	addFitted("retractable_nose_gear_bay", "nose_gear_bay", 0.325, 0.385, 0, false, -0.45, 0.90)
	addFitted("np_board_fc_h7", "fc_h7_flight_computer", 0.395, 0.420, 0, false, 0.20, 0.90)
	addFitted("avionics_ecs_rack", "avionics_ecs", 0.425, 0.475, 0, false, 0.10, 0.92)
	addFitted("dsi_s_duct", "s_duct_inlet", 0.485, 0.595, 0.62, true, 0.0, 0.85)
	if tankC := addFitted("fuselage_conformal_tank", "center_fuel_tank", 0.605, 0.665, 0, false, 0.0, 0.95); tankC != nil {
		tankC.FuelCapacityKg = 2200.0
	}
	if tankLR := addFitted("fuselage_conformal_tank", "side_fuel_tanks", 0.672, 0.715, 0.62, true, 0.0, 0.65); tankLR != nil {
		tankLR.FuelCapacityKg = 900.0
	}
	addFitted("fuel_pipe_manifold", "fuel_manifold", 0.720, 0.742, 0, false, -0.10, 0.85)
	addFitted("pump_hyd_axial_piston_5000psi", "hyd_pump_5000psi", 0.748, 0.768, 0, false, -0.20, 0.85)
	addFitted("manifold_block_6port_iso4401", "hyd_manifold_6port", 0.772, 0.790, 0, false, -0.15, 0.85)
	addFitted("actuator_hyd_servo", "fcs_servo_actuators", 0.794, 0.812, 0.50, true, 0.10, 0.80)
	addFitted("retractable_main_gear_bay", "main_gear_bay", 0.816, 0.848, 0.62, true, -0.35, 0.75)
	addFitted("f414_ge_400", "main_engine", 0.855, 0.940, 0.58, true, 0.0, 0.88)
	addFitted("tvc_2d_stealth_nozzle", "tvc_nozzle", 0.946, 0.985, 0.58, true, 0.0, 0.85)
	for i := range layout.Items {
		layout.Items[i].FuelFraction = layout.FuelFraction
	}
	return layout
}

// AuditPackaging audits internal OML containment (0.01 m clearance), pairwise
// 3D AABB clashes, electrical power balance, and thermal cooling balance.
func AuditPackaging(m *model.AircraftModel, layout *HardwareLayout) PackagingReport {
	return corehw.AuditPackaging(AircraftToEnvelope(m), layout)
}

// AuditPackagingWithClearance runs the packaging audit with a custom inward OML clearance.
func AuditPackagingWithClearance(m *model.AircraftModel, layout *HardwareLayout, clearanceM float64) PackagingReport {
	return corehw.AuditPackagingWithClearance(AircraftToEnvelope(m), layout, clearanceM)
}

// ComputeBuiltUpMass computes airframe structural + hardware + fuel built-up mass,
// CG, inertia tensor, and 5-point fuel-burn CG travel envelope.
func ComputeBuiltUpMass(m *model.AircraftModel, layout *HardwareLayout, matID string) BuiltUpMassReport {
	env := AircraftToEnvelope(m)
	if env != nil && len(env.Bodies) > 0 {
		kept := make([]corehw.BodyEnvelope, 0, len(env.Bodies))
		for i, b := range env.Bodies {
			if !bodyIsFinite(b) {
				continue
			}
			role := strings.ToLower(strings.TrimSpace(b.Role))
			isSecondary := i > 0 || (role != "" && role != "fuselage")
			if isSecondary && bodyBuriedInEarlier(b, kept) {
				continue
			}
			kept = append(kept, b)
		}
		env.Bodies = kept
	}
	return corehw.ComputeBuiltUpMass(env, layout, matID)
}

func bodyIsFinite(b corehw.BodyEnvelope) bool {
	if !isFinite(b.OriginCAD.X) || !isFinite(b.OriginCAD.Y) || !isFinite(b.OriginCAD.Z) {
		return false
	}
	for _, s := range b.Sections {
		if !isFinite(s.StationX) || !isFinite(s.CenterZ) || !isFinite(s.Width) || !isFinite(s.Height) {
			return false
		}
	}
	return true
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func bodyBuriedInEarlier(b corehw.BodyEnvelope, earlier []corehw.BodyEnvelope) bool {
	if len(b.Sections) < 2 || len(earlier) == 0 {
		return false
	}
	if !isFinite(b.OriginCAD.X) || !isFinite(b.OriginCAD.Y) || !isFinite(b.OriginCAD.Z) {
		return false
	}
	for _, s := range b.Sections {
		if !isFinite(s.StationX) || !isFinite(s.CenterZ) || !isFinite(s.Width) || !isFinite(s.Height) {
			return false
		}
		x := b.OriginCAD.X + s.StationX
		cz := b.OriginCAD.Z + s.CenterZ
		hw := 0.5 * math.Abs(s.Width)
		hh := 0.5 * math.Abs(s.Height)
		pts := [5][3]float64{
			{x, b.OriginCAD.Y, cz},
			{x, b.OriginCAD.Y + hw, cz},
			{x, b.OriginCAD.Y - hw, cz},
			{x, b.OriginCAD.Y, cz + hh},
			{x, b.OriginCAD.Y, cz - hh},
		}
		for _, pt := range pts {
			insideAny := false
			for _, prev := range earlier {
				if ptInsideBody(prev, pt[0], pt[1], pt[2]) {
					insideAny = true
					break
				}
			}
			if !insideAny {
				return false
			}
		}
	}
	return true
}

func ptInsideBody(b corehw.BodyEnvelope, x, y, z float64) bool {
	if len(b.Sections) < 2 || !isFinite(x) || !isFinite(y) || !isFinite(z) {
		return false
	}
	if !isFinite(b.OriginCAD.X) || !isFinite(b.OriginCAD.Y) || !isFinite(b.OriginCAD.Z) {
		return false
	}
	xl := x - b.OriginCAD.X
	secs := b.Sections
	minX, maxX := secs[0].StationX, secs[0].StationX
	for _, s := range secs {
		if !isFinite(s.StationX) || !isFinite(s.CenterZ) || !isFinite(s.Width) || !isFinite(s.Height) {
			return false
		}
		if s.StationX < minX {
			minX = s.StationX
		}
		if s.StationX > maxX {
			maxX = s.StationX
		}
	}
	if xl < minX-1e-6 || xl > maxX+1e-6 {
		return false
	}
	idx := 0
	for i := 0; i < len(secs)-1; i++ {
		lo, hi := secs[i].StationX, secs[i+1].StationX
		if lo > hi {
			lo, hi = hi, lo
		}
		if xl >= lo-1e-9 && xl <= hi+1e-9 {
			idx = i
			break
		}
	}
	s0, s1 := secs[idx], secs[idx+1]
	t := 0.0
	if dx := s1.StationX - s0.StationX; math.Abs(dx) > 1e-9 {
		t = math.Max(0, math.Min(1, (xl-s0.StationX)/dx))
	}
	hw := 0.5 * math.Abs(s0.Width+t*(s1.Width-s0.Width))
	hh := 0.5 * math.Abs(s0.Height+t*(s1.Height-s0.Height))
	if !isFinite(hw) || !isFinite(hh) || hw <= 1e-4 || hh <= 1e-4 {
		return false
	}
	cz := b.OriginCAD.Z + s0.CenterZ + t*(s1.CenterZ-s0.CenterZ)
	dy := (y - b.OriginCAD.Y) / hw
	dz := (z - cz) / hh
	return isFinite(dy) && isFinite(dz) && dy*dy+dz*dz <= 1.0+1e-6
}

// ComputeCoupledDeltas computes drag, wave drag, RCS, thrust-line moment,
// installed T/W, and nose radome aperture deltas.
func ComputeCoupledDeltas(m *model.AircraftModel, layout *HardwareLayout, mach float64) CoupledAeroPropDeltas {
	return corehw.ComputeCoupledDeltas(AircraftToEnvelope(m), layout, mach)
}

// ComputePropulsionPlumbing evaluates engine intake tunnels, exhaust routes,
// plume hazards, and auto-routed 3D fuel pipes.
func ComputePropulsionPlumbing(m *model.AircraftModel, layout *HardwareLayout, mach float64) PropulsionPlumbingReport {
	return corehw.ComputePropulsionPlumbing(AircraftToEnvelope(m), layout, mach)
}
