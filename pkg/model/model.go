// Package model defines Aperture's immutable Copy-on-Write AircraftModel,
// canonical component specifications, content-addressed RevisionID &
// ProvenanceHash, canonical ControlSlot indices, SolverDiagnostics,
// ProgressEvent, and command-sourced branching undo/redo history.
package model

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/geom/intake"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// Canonical Schema IDs locked across all Aperture packages.
const (
	SchemaProject    = "aperture.project.v1"
	SchemaAircraft   = "aperture.aircraft.v1"
	SchemaAeroDB     = "aperture.aerodb.v1"
	SchemaTelemetry  = "aperture.telemetry.v1"
	SchemaProvenance = "aperture.provenance.v1"
)

// RevisionID uniquely identifies an immutable AircraftModel snapshot.
// Format: "rev:" + lowercase hex SHA-256 of canonical deterministic JSON.
type RevisionID string

// ControlSlot indexes the fixed-size zero-allocation [16]float64 control array
// shared between pkg/geom, pkg/aero, pkg/flight, pkg/fcs, and internal/ui.
type ControlSlot uint8

const (
	SlotElevator     ControlSlot = 0  // + TE down (Cm_de < 0)
	SlotAileron      ControlSlot = 1  // + right TE down / left TE up (Cl_da < 0)
	SlotRudder       ControlSlot = 2  // + TE left (Cn_dr < 0)
	SlotFlap         ControlSlot = 3  // + TE down
	SlotSlat         ControlSlot = 4  // + LE down
	SlotSpeedbrake   ControlSlot = 5  // [0, 1] stowed -> deployed
	SlotCanard       ControlSlot = 6  // + TE down
	SlotLeftElevon   ControlSlot = 7  // + TE down
	SlotRightElevon  ControlSlot = 8  // + TE down
	SlotLeftSpoiler  ControlSlot = 9  // [0, 1]
	SlotRightSpoiler ControlSlot = 10 // [0, 1]
	SlotTVCPitch     ControlSlot = 11 // rad, + nozzle down -> nose up
	SlotTVCYaw       ControlSlot = 12 // rad, + nozzle left -> nose right
	SlotGear         ControlSlot = 13 // [0, 1] retracted -> extended
	SlotAux0         ControlSlot = 14
	SlotAux1         ControlSlot = 15

	NumControlSlots = 16
)

// AircraftMetadata holds descriptive project/aircraft identity fields.
type AircraftMetadata struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Classification string   `json:"classification"` // e.g. "fighter", "airliner", "ga", "uav"
	Author         string   `json:"author,omitempty"`
	Description    string   `json:"description,omitempty"`
	Tags           []string `json:"tags,omitempty"`
}

// ReferenceGeom holds canonical aerodynamic reference quantities in SI units.
type ReferenceGeom struct {
	SRef   float64     `json:"s_ref"`   // Reference wing area (m^2)
	BRef   float64     `json:"b_ref"`   // Reference wingspan (m)
	CRef   float64     `json:"c_ref"`   // Mean aerodynamic chord MAC (m)
	MRCCAD math3d.Vec3 `json:"mrc_cad"` // Moment Reference Center in CAD frame (m)
}

// AirfoilSpec defines a 2D airfoil parametrically or via external Selig .dat reference.
type AirfoilSpec struct {
	Type     string    `json:"type"`               // "naca4", "naca5", "naca6", "cst", "sc2", "biconvex", "diamond", "selig"
	Code     string    `json:"code,omitempty"`     // e.g. "2412", "0012", "SC(2)-0714"
	FileRef  string    `json:"file_ref,omitempty"` // Relative path under airfoils/
	UpperCST []float64 `json:"upper_cst,omitempty"`
	LowerCST []float64 `json:"lower_cst,omitempty"`
	ThickMax float64   `json:"thick_max,omitempty"` // t/c for biconvex/diamond
	TEGap    float64   `json:"te_gap,omitempty"`
}

// WingSection defines one spanwise station of a multi-section WingSpec.
type WingSection struct {
	SpanY     float64     `json:"span_y"`               // Spanwise station (m)
	Chord     float64     `json:"chord"`                // Local chord (m)
	SweepRad  float64     `json:"sweep_rad"`            // Leading-edge or c/4 sweep (rad)
	Dihedral  float64     `json:"dihedral_rad"`         // Dihedral angle (rad)
	TwistRad  float64     `json:"twist_rad"`            // Geometric twist / washout (rad)
	Airfoil   AirfoilSpec `json:"airfoil"`
	SweepFrac float64     `json:"sweep_frac,omitempty"` // Chord fraction for sweep (0.0 = LE, 0.25 = c/4)
	OffsetCAD math3d.Vec3 `json:"offset_cad,omitempty"` // Optional local X/Y/Z kink offset (CAD meters)
}

// WingControlResponses configures Flyout-style leading/trailing-edge control surface response gains.
type WingControlResponses struct {
	LeadingEdge  bool    `json:"leading_edge,omitempty"`
	TrailingEdge bool    `json:"trailing_edge,omitempty"`
	Pitch        float64 `json:"pitch,omitempty"`    // [-1, 1]
	Roll         float64 `json:"roll,omitempty"`     // [-1, 1]
	Yaw          float64 `json:"yaw,omitempty"`      // [-1, 1]
	Flap         float64 `json:"flap,omitempty"`     // [0, 1]
	Airbrake     float64 `json:"airbrake,omitempty"` // [0, 1]
}

// WingSpec defines a lifting surface (main wing, H-tail, V-tail, canard, LERX, winglet).
type WingSpec struct {
	ID               string               `json:"id"`
	Name             string               `json:"name"`
	Role             string               `json:"role"` // "main_wing", "hstab", "vstab", "canard", "vtail", "lerx", "winglet"
	Symmetric        bool                 `json:"symmetric"`
	RadialCount      int                  `json:"radial_count,omitempty"` // N >= 2 equally spaced radial fins around X axis
	OriginCAD        math3d.Vec3          `json:"origin_cad"`             // Root leading-edge origin in CAD frame (m)
	RotationDeg      math3d.Vec3          `json:"rotation_deg,omitempty"`
	Incidence        float64              `json:"incidence_rad"`
	SkinThicknessMM  float64              `json:"skin_thickness_mm,omitempty"` // Structural skin gauge (mm)
	FuelTank         bool                 `json:"fuel_tank,omitempty"`         // Wet wing internal fuel tank
	ControlResponses WingControlResponses `json:"control_responses,omitempty"`
	Sections         []WingSection        `json:"sections"`
}

// SetSkinThicknessMM sets the wing structural skin gauge in millimeters.
func (w *WingSpec) SetSkinThicknessMM(mm float64) {
	if w == nil || math.IsNaN(mm) || math.IsInf(mm, 0) {
		return
	}
	if mm < 0 {
		mm = 0
	}
	w.SkinThicknessMM = mm
}

// EffectiveSkinThicknessMM returns the configured wing skin thickness in mm (0 if unset).
func (w WingSpec) EffectiveSkinThicknessMM() float64 {
	if math.IsNaN(w.SkinThicknessMM) || math.IsInf(w.SkinThicknessMM, 0) || w.SkinThicknessMM <= 0 {
		return 0
	}
	return w.SkinThicknessMM
}

// FuselageSection defines one axial loft station of a FuselageSpec.
type FuselageSection struct {
	StationX        float64      `json:"station_x"`                   // Axial station in CAD frame (m)
	CenterZ         float64      `json:"center_z"`                    // Spine Z camber (m)
	OffsetY         float64      `json:"offset_y,omitempty"`          // Lateral Y offset (m)
	RotateDeg       float64      `json:"rotate_deg,omitempty"`        // Cross-section roll rotation (deg)
	Width           float64      `json:"width"`                       // Full width (m)
	Height          float64      `json:"height"`                      // Full height (m)
	Shape           string       `json:"shape"`                       // "point", "ellipse", "superellipse", "chine", "cst"
	ExpTop          float64      `json:"exp_top,omitempty"`
	ExpBot          float64      `json:"exp_bot,omitempty"`
	ContourYZ       [][2]float64        `json:"contour_yz,omitempty"`        // Optional freeform local (Y, Z) vertices (m)
	SmoothContour   bool                `json:"smooth_contour,omitempty"`    // Smooth cubic Bezier / Catmull-Rom contour mode
	VertexMeta      []ContourVertexMeta `json:"vertex_meta,omitempty"`       // Per-vertex HardCorner & Bezier tangent metadata
	PanelMaterial   string              `json:"panel_material,omitempty"`    // "default", "glass", "hole"
	OpenLoop        bool         `json:"open_loop,omitempty"`         // Optional open-arc/half-shell cross-section
	OpenArcStartDeg float64      `json:"open_arc_start_deg,omitempty"`
	OpenArcEndDeg   float64      `json:"open_arc_end_deg,omitempty"`
}

// FuselageSpec defines a lofted body (fuselage, canopy, cockpit, external pod, intake).
type FuselageSpec struct {
	ID               string            `json:"id"`
	Name             string            `json:"name"`
	Role             string            `json:"role,omitempty"` // "fuselage", "canopy", "cockpit", "pod", "intake", "nosecone", "boom"
	Symmetric        bool              `json:"symmetric,omitempty"`
	NoseconeLaw      string            `json:"nosecone_law,omitempty"` // "conical", "tangent_ogive", "secant_ogive", "von_karman"
	NoseconeLengthM  float64           `json:"nosecone_length_m,omitempty"`
	NoseconeBaseDiaM float64           `json:"nosecone_base_dia_m,omitempty"`
	OriginCAD        math3d.Vec3       `json:"origin_cad"`
	RotationDeg     math3d.Vec3       `json:"rotation_deg,omitempty"`
	Sections        []FuselageSection `json:"sections"`
	OpenLoop        bool              `json:"open_loop,omitempty"`
	OpenArcStartDeg float64           `json:"open_arc_start_deg,omitempty"`
	OpenArcEndDeg   float64           `json:"open_arc_end_deg,omitempty"`
	ShellThicknessM float64           `json:"shell_thickness_m,omitempty"` // Wall thickness for open half-shells (default 0.035m)
	SkinThicknessMM float64           `json:"skin_thickness_mm,omitempty"` // Structural wall/skin gauge (mm), synced with ShellThicknessM
	OpenAft          bool              `json:"open_aft,omitempty"`          // Omit aft cap and loft an inner exhaust shroud tunnel
	OpenNose         bool              `json:"open_nose,omitempty"`         // Omit nose cap and loft an inner intake lip shroud
	FrontCapType     string            `json:"front_cap_type,omitempty"`    // "", "open", "flat", "point", "round", "ogive"
	RearCapType      string            `json:"rear_cap_type,omitempty"`     // "", "open", "flat", "point", "round", "ogive"
	FrontCapLenM     float64           `json:"front_cap_len_m,omitempty"`
	RearCapLenM      float64           `json:"rear_cap_len_m,omitempty"`
}

// SetWallThicknessMM sets both SkinThicknessMM and ShellThicknessM in sync.
func (f *FuselageSpec) SetWallThicknessMM(mm float64) {
	if f == nil || math.IsNaN(mm) || math.IsInf(mm, 0) {
		return
	}
	if mm < 0 {
		mm = 0
	}
	f.SkinThicknessMM = mm
	f.ShellThicknessM = mm / 1000.0
}

// EffectiveWallThicknessMM resolves the fuselage wall/skin thickness in millimeters,
// preferring ShellThicknessM when set and falling back to SkinThicknessMM.
func (f FuselageSpec) EffectiveWallThicknessMM() float64 {
	if !math.IsNaN(f.ShellThicknessM) && !math.IsInf(f.ShellThicknessM, 0) && f.ShellThicknessM > 0 {
		return f.ShellThicknessM * 1000.0
	}
	if !math.IsNaN(f.SkinThicknessMM) && !math.IsInf(f.SkinThicknessMM, 0) && f.SkinThicknessMM > 0 {
		return f.SkinThicknessMM
	}
	return 0
}

// SortSections stably sorts Sections in non-decreasing StationX order and returns
// the updated index of activeIdx (or -1 if activeIdx is out of range).
func (f *FuselageSpec) SortSections(activeIdx int) int {
	if f == nil || len(f.Sections) <= 1 {
		if activeIdx >= 0 && f != nil && activeIdx < len(f.Sections) {
			return activeIdx
		}
		return -1
	}
	type indexed struct {
		sec FuselageSection
		idx int
	}
	items := make([]indexed, len(f.Sections))
	for i, s := range f.Sections {
		items[i] = indexed{sec: s, idx: i}
	}
	sort.SliceStable(items, func(i, j int) bool {
		ax, bx := items[i].sec.StationX, items[j].sec.StationX
		aNaN, bNaN := math.IsNaN(ax), math.IsNaN(bx)
		if aNaN || bNaN {
			return !aNaN && bNaN
		}
		return ax < bx
	})
	newActive := -1
	for i, it := range items {
		f.Sections[i] = it.sec
		if it.idx == activeIdx {
			newActive = i
		}
	}
	return newActive
}

// IsCanopy reports whether this FuselageSpec represents a canopy or cockpit component.
func (f FuselageSpec) IsCanopy() bool {
	role := strings.ToLower(strings.TrimSpace(f.Role))
	if role == "canopy" || role == "cockpit" {
		return true
	}
	id := strings.ToLower(strings.TrimSpace(f.ID))
	name := strings.ToLower(strings.TrimSpace(f.Name))
	return strings.Contains(id, "canopy") || strings.Contains(id, "cockpit") ||
		strings.Contains(name, "canopy") || strings.Contains(name, "cockpit")
}

// EffectiveOpenArc resolves whether a section is open-arc and its [startDeg, endDeg] range.
func (f FuselageSpec) EffectiveOpenArc(sec FuselageSection) (open bool, startDeg, endDeg float64) {
	if sec.OpenLoop {
		startDeg, endDeg = sec.OpenArcStartDeg, sec.OpenArcEndDeg
		open = true
	} else if f.OpenLoop {
		startDeg, endDeg = f.OpenArcStartDeg, f.OpenArcEndDeg
		open = true
	}
	if !open {
		return false, 0, 360
	}
	if math.IsNaN(startDeg) || math.IsInf(startDeg, 0) || math.IsNaN(endDeg) || math.IsInf(endDeg, 0) || (startDeg == 0 && endDeg == 0) {
		// Default open-top cockpit/half-shell arc: bottom half (-180 deg to 0 deg).
		return true, 180.0, 360.0
	}
	if endDeg <= startDeg {
		endDeg = startDeg + 180.0
	}
	return true, startDeg, endDeg
}

// NacelleSpec defines an engine nacelle, inlet, or nozzle geometry.
type NacelleSpec struct {
	ID              string      `json:"id"`
	Name            string      `json:"name"`
	OriginCAD       math3d.Vec3 `json:"origin_cad"`
	RotationDeg     math3d.Vec3 `json:"rotation_deg,omitempty"`
	Length          float64     `json:"length"`
	InletDia        float64     `json:"inlet_dia"`
	MaxDia          float64     `json:"max_dia"`
	ExitDia         float64     `json:"exit_dia"`
	InletType       string      `json:"inlet_type"`  // "pitot", "caret", "ramp", "dsi"
	NozzleType      string      `json:"nozzle_type"` // "convergent", "condi", "tvc_2d"
	Symmetric       bool        `json:"symmetric"`
	ShellThicknessM float64     `json:"shell_thickness_m,omitempty"`
	SkinThicknessMM float64     `json:"skin_thickness_mm,omitempty"`
}

// SetWallThicknessMM sets both SkinThicknessMM and ShellThicknessM in sync.
func (n *NacelleSpec) SetWallThicknessMM(mm float64) {
	if n == nil || math.IsNaN(mm) || math.IsInf(mm, 0) {
		return
	}
	if mm < 0 {
		mm = 0
	}
	n.SkinThicknessMM = mm
	n.ShellThicknessM = mm / 1000.0
}

// EffectiveWallThicknessMM resolves the nacelle wall/skin thickness in millimeters.
func (n NacelleSpec) EffectiveWallThicknessMM() float64 {
	if !math.IsNaN(n.ShellThicknessM) && !math.IsInf(n.ShellThicknessM, 0) && n.ShellThicknessM > 0 {
		return n.ShellThicknessM * 1000.0
	}
	if !math.IsNaN(n.SkinThicknessMM) && !math.IsInf(n.SkinThicknessMM, 0) && n.SkinThicknessMM > 0 {
		return n.SkinThicknessMM
	}
	return 0
}

// ControlSurfaceSpec defines an articulated aerodynamic control surface.
type ControlSurfaceSpec struct {
	ID          string      `json:"id"`
	ParentID    string      `json:"parent_id"` // WingSpec.ID or FuselageSpec.ID
	Type        string      `json:"type"`      // "aileron", "elevator", "rudder", "flap", "slat", "elevon", "spoiler", "speedbrake"
	Slot        ControlSlot `json:"slot"`
	EtaIn       float64     `json:"eta_in"`        // Inboard span fraction [0, 1]
	EtaOut      float64     `json:"eta_out"`       // Outboard span fraction [0, 1]
	HingeFracIn float64     `json:"hinge_frac_in"` // Chordwise hinge fraction
	HingeFracOut float64    `json:"hinge_frac_out"`
	MinDeflRad  float64     `json:"min_defl_rad"`
	MaxDeflRad  float64     `json:"max_defl_rad"`
	Symmetric   bool        `json:"symmetric"`
	AntiSym     bool        `json:"anti_sym"` // True for differential roll surfaces (ailerons)
}

// StoreSpec defines an underwing or fuselage external store / pylon.
type StoreSpec struct {
	ID           string      `json:"id"`
	Name         string      `json:"name"`
	MountCAD     math3d.Vec3 `json:"mount_cad"`
	Length       float64     `json:"length"`
	Diameter     float64     `json:"diameter"`
	MassKg       float64     `json:"mass_kg"`
	Jettisonable bool        `json:"jettisonable"`
	Symmetric    bool        `json:"symmetric"`
}

// GeometryTree holds the complete parametric aircraft geometry definition.
type GeometryTree struct {
	Wings     []WingSpec           `json:"wings,omitempty"`
	Fuselages []FuselageSpec       `json:"fuselages,omitempty"`
	Nacelles  []NacelleSpec        `json:"nacelles,omitempty"`
	Intakes   []intake.IntakeSpec  `json:"intakes,omitempty"`
	SDucts    []intake.SDuctSpec   `json:"s_ducts,omitempty"`
	Nozzles   []intake.NozzleSpec  `json:"nozzles,omitempty"`
	Controls    []ControlSurfaceSpec `json:"controls,omitempty"`
	Stores      []StoreSpec          `json:"stores,omitempty"`
	Fairings    []KarmanFairingSpec  `json:"fairings,omitempty"`
	CSEUnderlay *CSEUnderlaySpec     `json:"cse_underlay,omitempty"`
}

// MassItem defines a lumped or distributed mass entry in CAD coordinates.
type MassItem struct {
	ID          string      `json:"id"`
	Name        string      `json:"name"`
	Category    string      `json:"category"` // "structure", "propulsion", "systems", "fuel", "payload"
	MassKg      float64     `json:"mass_kg"`
	FuelMassKg  float64     `json:"fuel_mass_kg,omitempty"`
	CGCAD       math3d.Vec3 `json:"cg_cad"`
	InertiaKgM2 math3d.Mat3 `json:"inertia_kg_m2,omitempty"` // Local inertia about item CG (Body FRD)
}

// PropulsionSpec defines an engine installation and cycle parameters.
type PropulsionSpec struct {
	ID                string      `json:"id"`
	Name              string      `json:"name"`
	Type              string      `json:"type"` // "piston_prop", "turboprop", "turbojet", "turbofan", "electric", "rocket"
	Count             int         `json:"count"`
	ThrustPointCAD    math3d.Vec3 `json:"thrust_point_cad"`
	MaxThrustN        float64     `json:"max_thrust_n"`
	MaxABThrustN      float64     `json:"max_ab_thrust_n,omitempty"`
	BypassRatio       float64     `json:"bypass_ratio,omitempty"`
	OPR               float64     `json:"opr,omitempty"`
	TITMaxK           float64     `json:"tit_max_k,omitempty"`
	PowerW            float64     `json:"power_w,omitempty"`
	PropDiamM         float64     `json:"prop_diam_m,omitempty"`
	PropPitchM        float64     `json:"prop_pitch_m,omitempty"`
	PropBlades        int         `json:"prop_blades,omitempty"`
	MotorKV           float64     `json:"motor_kv,omitempty"`
	MotorRmOhm        float64     `json:"motor_rm_ohm,omitempty"`
	MotorI0A          float64     `json:"motor_i0_a,omitempty"`
	ESCResistanceOhm  float64     `json:"esc_resistance_ohm,omitempty"`
	BatteryCapacityAh float64     `json:"battery_capacity_ah,omitempty"`
	BatteryCellsS     int         `json:"battery_cells_s,omitempty"`
	BatteryMaxCRate   float64     `json:"battery_max_c_rate,omitempty"`
	IspS              float64     `json:"isp_s,omitempty"`
	BurnTimeS         float64     `json:"burn_time_s,omitempty"`
	PropMassKg        float64     `json:"prop_mass_kg,omitempty"`
	IsSolid           bool        `json:"is_solid,omitempty"`
}

// Validate checks PropulsionSpec numeric fields against NaN, Inf, and negative values.
func (p PropulsionSpec) Validate() error {
	checks := []struct {
		name string
		val  float64
	}{
		{"max_thrust_n", p.MaxThrustN},
		{"max_ab_thrust_n", p.MaxABThrustN},
		{"bypass_ratio", p.BypassRatio},
		{"opr", p.OPR},
		{"tit_max_k", p.TITMaxK},
		{"power_w", p.PowerW},
		{"prop_diam_m", p.PropDiamM},
		{"prop_pitch_m", p.PropPitchM},
		{"motor_kv", p.MotorKV},
		{"motor_rm_ohm", p.MotorRmOhm},
		{"motor_i0_a", p.MotorI0A},
		{"esc_resistance_ohm", p.ESCResistanceOhm},
		{"battery_capacity_ah", p.BatteryCapacityAh},
		{"battery_max_c_rate", p.BatteryMaxCRate},
		{"isp_s", p.IspS},
		{"burn_time_s", p.BurnTimeS},
		{"prop_mass_kg", p.PropMassKg},
	}
	for _, c := range checks {
		if math.IsNaN(c.val) || math.IsInf(c.val, 0) || c.val < 0 {
			return fmt.Errorf("propulsion %q: invalid %s=%v", p.ID, c.name, c.val)
		}
	}
	if p.Count < 0 || p.PropBlades < 0 || p.BatteryCellsS < 0 {
		return fmt.Errorf("propulsion %q: negative integer count/blades/cells", p.ID)
	}
	return nil
}

// StructureSpec defines structural envelope and wingbox sizing parameters.
type StructureSpec struct {
	NLimitPos     float64 `json:"n_limit_pos"`     // Positive limit load factor (g)
	NLimitNeg     float64 `json:"n_limit_neg"`     // Negative limit load factor (g)
	SafetyFactor  float64 `json:"safety_factor"`   // Default 1.5
	FrontSparFrac float64 `json:"front_spar_frac"` // e.g. 0.15
	RearSparFrac  float64 `json:"rear_spar_frac"`  // e.g. 0.65
	MaterialSpec  string  `json:"material_spec"`   // e.g. "AMS-4045 (7075-T6)"
}

// FCSSpec defines flight control law topology & actuator limits.
type FCSSpec struct {
	Architecture string            `json:"architecture"` // "mechanical", "sas", "fbw_cas", "fbw_ndi"
	Gains        map[string]float64 `json:"gains,omitempty"`
}

// ManufacturingSpec holds global drawing/PMI/DFM metadata for pkg/blueprint.
type ManufacturingSpec struct {
	PartNumberPrefix string  `json:"part_number_prefix,omitempty"`
	CageCode         string  `json:"cage_code,omitempty"`
	Standard         string  `json:"standard,omitempty"` // "ASME_Y14_5_2018", "ISO_1101"
	MinTEThicknessM  float64 `json:"min_te_thickness_m,omitempty"`
	DefaultProfileTol float64 `json:"default_profile_tol_m,omitempty"`
}

// AircraftModel is an immutable, thread-safe snapshot of the entire aircraft.
type AircraftModel struct {
	Schema        string            `json:"schema"`
	Revision      RevisionID        `json:"revision"`
	ParentRev     RevisionID        `json:"parent_rev,omitempty"`
	Meta          AircraftMetadata  `json:"meta"`
	Ref           ReferenceGeom     `json:"ref"`
	Geometry      GeometryTree      `json:"geometry"`
	MassItems     []MassItem        `json:"mass_items,omitempty"`
	Propulsion    []PropulsionSpec  `json:"propulsion,omitempty"`
	Structure     StructureSpec     `json:"structure"`
	FCS           FCSSpec           `json:"fcs"`
	Manufacturing ManufacturingSpec `json:"manufacturing,omitempty"`
}

// ComputeRevision computes the canonical content-addressed SHA-256 RevisionID
// excluding transient Revision/ParentRev fields so identical content always yields
// the exact same RevisionID.
func (m *AircraftModel) ComputeRevision() (RevisionID, error) {
	if m == nil {
		return "", errors.New("model: nil AircraftModel")
	}
	cp := *m
	cp.Revision = ""
	cp.ParentRev = ""
	if cp.Schema == "" {
		cp.Schema = SchemaAircraft
	}
	raw, err := CanonicalJSON(cp)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return RevisionID("rev:" + hex.EncodeToString(sum[:])), nil
}

// Finalize computes and stamps Revision (and default Schema) on a newly created snapshot.
func (m *AircraftModel) Finalize() error {
	if m == nil {
		return errors.New("model: nil AircraftModel")
	}
	if m.Schema == "" {
		m.Schema = SchemaAircraft
	}
	rev, err := m.ComputeRevision()
	if err != nil {
		return err
	}
	m.Revision = rev
	return nil
}

// Clone returns a deep copy of AircraftModel suitable for copy-on-write mutation.
func (m *AircraftModel) Clone() (*AircraftModel, error) {
	if m == nil {
		return nil, errors.New("model: nil AircraftModel")
	}
	cp := *m
	if m.Meta.Tags != nil {
		cp.Meta.Tags = make([]string, len(m.Meta.Tags))
		copy(cp.Meta.Tags, m.Meta.Tags)
	}
	if m.Geometry.Wings != nil {
		cp.Geometry.Wings = make([]WingSpec, len(m.Geometry.Wings))
		for i, w := range m.Geometry.Wings {
			cw := w
			if w.Sections != nil {
				cw.Sections = make([]WingSection, len(w.Sections))
				for j, sec := range w.Sections {
					csec := sec
					if sec.Airfoil.UpperCST != nil {
						csec.Airfoil.UpperCST = make([]float64, len(sec.Airfoil.UpperCST))
						copy(csec.Airfoil.UpperCST, sec.Airfoil.UpperCST)
					}
					if sec.Airfoil.LowerCST != nil {
						csec.Airfoil.LowerCST = make([]float64, len(sec.Airfoil.LowerCST))
						copy(csec.Airfoil.LowerCST, sec.Airfoil.LowerCST)
					}
					cw.Sections[j] = csec
				}
			}
			cp.Geometry.Wings[i] = cw
		}
	}
	if m.Geometry.Fuselages != nil {
		cp.Geometry.Fuselages = make([]FuselageSpec, len(m.Geometry.Fuselages))
		for i, f := range m.Geometry.Fuselages {
			cf := f
			if f.Sections != nil {
				cf.Sections = make([]FuselageSection, len(f.Sections))
				for j, sec := range f.Sections {
					csec := sec
					if sec.ContourYZ != nil {
						csec.ContourYZ = make([][2]float64, len(sec.ContourYZ))
						copy(csec.ContourYZ, sec.ContourYZ)
					}
					cf.Sections[j] = csec
				}
			}
			cp.Geometry.Fuselages[i] = cf
		}
	}
	if m.Geometry.Nacelles != nil {
		cp.Geometry.Nacelles = make([]NacelleSpec, len(m.Geometry.Nacelles))
		copy(cp.Geometry.Nacelles, m.Geometry.Nacelles)
	}
	if m.Geometry.Intakes != nil {
		cp.Geometry.Intakes = make([]intake.IntakeSpec, len(m.Geometry.Intakes))
		copy(cp.Geometry.Intakes, m.Geometry.Intakes)
	}
	if m.Geometry.SDucts != nil {
		cp.Geometry.SDucts = make([]intake.SDuctSpec, len(m.Geometry.SDucts))
		copy(cp.Geometry.SDucts, m.Geometry.SDucts)
	}
	if m.Geometry.Nozzles != nil {
		cp.Geometry.Nozzles = make([]intake.NozzleSpec, len(m.Geometry.Nozzles))
		copy(cp.Geometry.Nozzles, m.Geometry.Nozzles)
	}
	if m.Geometry.Controls != nil {
		cp.Geometry.Controls = make([]ControlSurfaceSpec, len(m.Geometry.Controls))
		copy(cp.Geometry.Controls, m.Geometry.Controls)
	}
	if m.Geometry.Stores != nil {
		cp.Geometry.Stores = make([]StoreSpec, len(m.Geometry.Stores))
		copy(cp.Geometry.Stores, m.Geometry.Stores)
	}
	if m.MassItems != nil {
		cp.MassItems = make([]MassItem, len(m.MassItems))
		copy(cp.MassItems, m.MassItems)
	}
	if m.Propulsion != nil {
		cp.Propulsion = make([]PropulsionSpec, len(m.Propulsion))
		copy(cp.Propulsion, m.Propulsion)
	}
	if m.FCS.Gains != nil {
		cp.FCS.Gains = make(map[string]float64, len(m.FCS.Gains))
		for k, v := range m.FCS.Gains {
			cp.FCS.Gains[k] = v
		}
	}
	return &cp, nil
}

// NormalizeFloat canonicalizes -0.0 to +0.0 and rejects NaN/Inf.
func NormalizeFloat(v float64) (float64, error) {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, errors.New("model: non-finite float value")
	}
	if v == 0 {
		return 0, nil
	}
	return v, nil
}
