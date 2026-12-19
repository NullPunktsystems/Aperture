package layout

import (
	"errors"
	"math"
	"sort"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/geom/airfoil"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// StructureLayoutConfig configures parametric internal wing and fuselage
// structure generation (spars, ribs, bulkheads, stringers, and lightening holes).
type StructureLayoutConfig struct {
	FrontSparFrac              float64   `json:"front_spar_frac"`               // Chord fraction [0.08, 0.45], default from model or 0.20
	RearSparFrac               float64   `json:"rear_spar_frac"`                // Chord fraction [0.45, 0.88], default from model or 0.65
	AuxSparFracs               []float64 `json:"aux_spar_fracs,omitempty"`      // Optional intermediate spar chord fractions
	SparWebThicknessMM         float64   `json:"spar_web_thickness_mm"`         // Default 3.0 mm
	RibSpacingM                float64   `json:"rib_spacing_m"`                 // Target spanwise rib pitch (m), default 0.35 m
	MinRibsPerWing             int       `json:"min_ribs_per_wing"`             // Default 4
	MaxRibsPerWing             int       `json:"max_ribs_per_wing"`             // Default 48
	RibThicknessMM             float64   `json:"rib_thickness_mm"`              // Default 2.5 mm
	BulkheadSpacingM           float64   `json:"bulkhead_spacing_m"`            // Target axial bulkhead pitch (m), default 0.50 m
	MinBulkheadsPerBody        int       `json:"min_bulkheads_per_body"`        // Default 4
	MaxBulkheadsPerBody        int       `json:"max_bulkheads_per_body"`        // Default 48
	BulkheadWallThicknessMM    float64   `json:"bulkhead_wall_thickness_mm"`    // Default 25.0 mm frame width
	WingStringerCount          int       `json:"wing_stringer_count"`           // Per skin (upper + lower), default 3
	FuselageStringerCount      int       `json:"fuselage_stringer_count"`       // Around circumference, default 8
	StringerHeightMM           float64   `json:"stringer_height_mm"`            // Default 12.0 mm
	StringerThicknessMM        float64   `json:"stringer_thickness_mm"`         // Default 2.0 mm
	LighteningHoles            bool      `json:"lightening_holes"`              // Generate circular lightening cutouts in ribs & bulkheads
	LighteningHoleEdgeMarginMM float64   `json:"lightening_hole_edge_margin_mm"` // Min material web margin around holes, default 12.0 mm
	LighteningHoleMaxDiaFrac   float64   `json:"lightening_hole_max_dia_frac"`  // Max hole diameter as fraction of local height, default 0.55
	MaterialDensityKgM3        float64   `json:"material_density_kg_m3"`        // Default 2780 kg/m^3 (Al 7075-T6)
}

// DefaultStructureLayoutConfig returns sensible aerospace defaults for
// parametric internal structure layout generation.
func DefaultStructureLayoutConfig() StructureLayoutConfig {
	return StructureLayoutConfig{
		FrontSparFrac:              0.20,
		RearSparFrac:               0.65,
		SparWebThicknessMM:         3.0,
		RibSpacingM:                0.35,
		MinRibsPerWing:             4,
		MaxRibsPerWing:             48,
		RibThicknessMM:             2.5,
		BulkheadSpacingM:           0.50,
		MinBulkheadsPerBody:        4,
		MaxBulkheadsPerBody:        48,
		BulkheadWallThicknessMM:    25.0,
		WingStringerCount:          3,
		FuselageStringerCount:      8,
		StringerHeightMM:           12.0,
		StringerThicknessMM:        2.0,
		LighteningHoles:            true,
		LighteningHoleEdgeMarginMM: 12.0,
		LighteningHoleMaxDiaFrac:   0.55,
		MaterialDensityKgM3:        2780.0,
	}
}

// LighteningHole2D represents a circular weight-reduction cutout in 1:1
// millimeter part-local coordinates.
type LighteningHole2D struct {
	CenterXMM float64 `json:"center_x_mm"`
	CenterYMM float64 `json:"center_y_mm"`
	RadiusMM  float64 `json:"radius_mm"`
}

// SparNotch2D represents a rectangular spar slot cutout in a rib profile (mm).
type SparNotch2D struct {
	SparID    string  `json:"spar_id"`
	ChordFrac float64 `json:"chord_frac"`
	CenterXMM float64 `json:"center_x_mm"`
	WidthMM   float64 `json:"width_mm"`
	DepthMM   float64 `json:"depth_mm"`
}

// SparMember defines a generated wing spar in 3D CAD coordinates (meters) plus
// manufacturing dimensions (millimeters).
type SparMember struct {
	ID             string      `json:"id"`
	WingID         string      `json:"wing_id"`
	Side           string      `json:"side"` // "right" | "left"
	Role           string      `json:"role"` // "front_spar" | "rear_spar" | "aux_spar"
	ChordFrac      float64     `json:"chord_frac"`
	RootCAD        math3d.Vec3 `json:"root_cad"`
	TipCAD         math3d.Vec3 `json:"tip_cad"`
	RootHeightMM   float64     `json:"root_height_mm"`
	TipHeightMM    float64     `json:"tip_height_mm"`
	WebThicknessMM float64     `json:"web_thickness_mm"`
	LengthM        float64     `json:"length_m"`
	Bounds         AABB3       `json:"bounds"`
}

// RibMember defines a generated wing rib at one spanwise station, carrying
// exact 1:1 mm profile points, spar notches, and lightening holes for DXF sync.
type RibMember struct {
	ID              string             `json:"id"`
	WingID          string             `json:"wing_id"`
	Side            string             `json:"side"` // "right" | "left"
	StationIdx      int                `json:"station_idx"`
	Eta             float64            `json:"eta"`
	SpanYM          float64            `json:"span_y_m"`
	ChordM          float64            `json:"chord_m"`
	MaxThicknessM   float64            `json:"max_thickness_m"`
	TwistDeg        float64            `json:"twist_deg"`
	ThicknessMM     float64            `json:"thickness_mm"`
	OriginCAD       math3d.Vec3        `json:"origin_cad"`
	ProfileMM       []math3d.Vec2      `json:"profile_mm"`
	SparNotches     []SparNotch2D      `json:"spar_notches,omitempty"`
	LighteningHoles []LighteningHole2D `json:"lightening_holes,omitempty"`
	Bounds          AABB3              `json:"bounds"`
}

// BulkheadMember defines a generated fuselage bulkhead/frame at one axial
// station, carrying outer & inner 1:1 mm contours and lightening holes.
type BulkheadMember struct {
	ID              string             `json:"id"`
	FuselageID      string             `json:"fuselage_id"`
	StationIdx      int                `json:"station_idx"`
	StationXM       float64            `json:"station_x_m"`
	WidthM          float64            `json:"width_m"`
	HeightM         float64            `json:"height_m"`
	CenterZM        float64            `json:"center_z_m"`
	WallThicknessMM float64            `json:"wall_thickness_mm"`
	OuterProfileMM  []math3d.Vec2      `json:"outer_profile_mm"`
	InnerCutoutMM   []math3d.Vec2      `json:"inner_cutout_mm,omitempty"`
	LighteningHoles []LighteningHole2D `json:"lightening_holes,omitempty"`
	Bounds          AABB3              `json:"bounds"`
}

// StringerMember defines a wing stringer or fuselage longeron in 3D CAD coords.
type StringerMember struct {
	ID          string      `json:"id"`
	ParentID    string      `json:"parent_id"`
	Kind        string      `json:"kind"` // "wing_upper" | "wing_lower" | "fuselage_longeron"
	Side        string      `json:"side"` // "center" | "right" | "left"
	StartCAD    math3d.Vec3 `json:"start_cad"`
	EndCAD      math3d.Vec3 `json:"end_cad"`
	HeightMM    float64     `json:"height_mm"`
	ThicknessMM float64     `json:"thickness_mm"`
	LengthM     float64     `json:"length_m"`
	Bounds      AABB3       `json:"bounds"`
}

// StructureLayoutSummary aggregates key counts and structural sizing metrics.
type StructureLayoutSummary struct {
	SparCount           int     `json:"spar_count"`
	RibCount            int     `json:"rib_count"`
	BulkheadCount       int     `json:"bulkhead_count"`
	StringerCount       int     `json:"stringer_count"`
	LighteningHoleCount int     `json:"lightening_hole_count"`
	MinWingboxDepthMM   float64 `json:"min_wingbox_depth_mm"`
	MaxWingboxDepthMM   float64 `json:"max_wingbox_depth_mm"`
	EstimatedMassKg     float64 `json:"estimated_mass_kg"`
}

// InternalStructureLayout holds the complete parametric internal structure of
// an AircraftModel ready for 3D clearance checks and 1:1 millimeter DXF export.
type InternalStructureLayout struct {
	ModelID    string                 `json:"model_id"`
	Config     StructureLayoutConfig  `json:"config"`
	Spars      []SparMember           `json:"spars,omitempty"`
	Ribs       []RibMember            `json:"ribs,omitempty"`
	Bulkheads  []BulkheadMember       `json:"bulkheads,omitempty"`
	Stringers  []StringerMember       `json:"stringers,omitempty"`
	Summary    StructureLayoutSummary `json:"summary"`
}

// NormalizeConfig clamps and validates a StructureLayoutConfig, falling back to
// model.Structure spar fractions and aerospace defaults for unset/non-finite fields.
func NormalizeConfig(cfg StructureLayoutConfig, m *model.AircraftModel) StructureLayoutConfig {
	def := DefaultStructureLayoutConfig()
	if m != nil {
		if isFinite(m.Structure.FrontSparFrac) && m.Structure.FrontSparFrac >= 0.08 && m.Structure.FrontSparFrac <= 0.45 {
			def.FrontSparFrac = m.Structure.FrontSparFrac
		}
		if isFinite(m.Structure.RearSparFrac) && m.Structure.RearSparFrac >= 0.45 && m.Structure.RearSparFrac <= 0.88 {
			def.RearSparFrac = m.Structure.RearSparFrac
		}
	}
	if !isFinite(cfg.FrontSparFrac) || cfg.FrontSparFrac <= 0 {
		cfg.FrontSparFrac = def.FrontSparFrac
	}
	cfg.FrontSparFrac = clampFloat(cfg.FrontSparFrac, 0.08, 0.45)

	if !isFinite(cfg.RearSparFrac) || cfg.RearSparFrac <= 0 {
		cfg.RearSparFrac = def.RearSparFrac
	}
	cfg.RearSparFrac = clampFloat(cfg.RearSparFrac, math.Max(cfg.FrontSparFrac+0.12, 0.30), 0.88)

	var cleanAux []float64
	for _, f := range cfg.AuxSparFracs {
		if isFinite(f) && f > cfg.FrontSparFrac+0.05 && f < cfg.RearSparFrac-0.05 {
			cleanAux = append(cleanAux, f)
		}
	}
	sort.Float64s(cleanAux)
	cfg.AuxSparFracs = cleanAux

	if !isFinite(cfg.SparWebThicknessMM) || cfg.SparWebThicknessMM <= 0 {
		cfg.SparWebThicknessMM = def.SparWebThicknessMM
	}
	if !isFinite(cfg.RibSpacingM) || cfg.RibSpacingM <= 0.02 {
		cfg.RibSpacingM = def.RibSpacingM
	}
	if cfg.MinRibsPerWing < 2 {
		cfg.MinRibsPerWing = def.MinRibsPerWing
	}
	if cfg.MaxRibsPerWing < cfg.MinRibsPerWing {
		cfg.MaxRibsPerWing = def.MaxRibsPerWing
	}
	if !isFinite(cfg.RibThicknessMM) || cfg.RibThicknessMM <= 0 {
		cfg.RibThicknessMM = def.RibThicknessMM
	}
	if !isFinite(cfg.BulkheadSpacingM) || cfg.BulkheadSpacingM <= 0.05 {
		cfg.BulkheadSpacingM = def.BulkheadSpacingM
	}
	if cfg.MinBulkheadsPerBody < 2 {
		cfg.MinBulkheadsPerBody = def.MinBulkheadsPerBody
	}
	if cfg.MaxBulkheadsPerBody < cfg.MinBulkheadsPerBody {
		cfg.MaxBulkheadsPerBody = def.MaxBulkheadsPerBody
	}
	if !isFinite(cfg.BulkheadWallThicknessMM) || cfg.BulkheadWallThicknessMM <= 0 {
		cfg.BulkheadWallThicknessMM = def.BulkheadWallThicknessMM
	}
	if cfg.WingStringerCount < 0 {
		cfg.WingStringerCount = 0
	}
	if cfg.FuselageStringerCount < 0 {
		cfg.FuselageStringerCount = 0
	}
	if !isFinite(cfg.StringerHeightMM) || cfg.StringerHeightMM <= 0 {
		cfg.StringerHeightMM = def.StringerHeightMM
	}
	if !isFinite(cfg.StringerThicknessMM) || cfg.StringerThicknessMM <= 0 {
		cfg.StringerThicknessMM = def.StringerThicknessMM
	}
	if !isFinite(cfg.LighteningHoleEdgeMarginMM) || cfg.LighteningHoleEdgeMarginMM <= 0 {
		cfg.LighteningHoleEdgeMarginMM = def.LighteningHoleEdgeMarginMM
	}
	if !isFinite(cfg.LighteningHoleMaxDiaFrac) || cfg.LighteningHoleMaxDiaFrac <= 0 {
		cfg.LighteningHoleMaxDiaFrac = def.LighteningHoleMaxDiaFrac
	}
	cfg.LighteningHoleMaxDiaFrac = clampFloat(cfg.LighteningHoleMaxDiaFrac, 0.20, 0.75)
	if !isFinite(cfg.MaterialDensityKgM3) || cfg.MaterialDensityKgM3 <= 0 {
		cfg.MaterialDensityKgM3 = def.MaterialDensityKgM3
	}
	return cfg
}

// GenerateInternalStructure synthesizes deterministic parametric spars, ribs,
// bulkheads, stringers, and lightening holes for all valid wings and fuselages
// in m. Every member carries 3D CAD bounding boxes and 1:1 mm profiles ready
// for clearance checking and DXF export.
func GenerateInternalStructure(m *model.AircraftModel, cfg StructureLayoutConfig) (*InternalStructureLayout, error) {
	if m == nil {
		return nil, errors.New("layout: nil AircraftModel")
	}
	cfg = NormalizeConfig(cfg, m)
	out := &InternalStructureLayout{
		ModelID: strings.TrimSpace(m.Meta.ID),
		Config:  cfg,
	}

	minDepthMM := math.Inf(1)
	maxDepthMM := 0.0
	var totalVolM3 float64

	for wi, w := range m.Geometry.Wings {
		if len(w.Sections) < 2 {
			continue
		}
		wingID := strings.TrimSpace(w.ID)
		if wingID == "" {
			wingID = formatIDInt("wing_", wi+1)
		}
		secCache := buildWingSectionCache(w)
		sides := [2]float64{1.0, -1.0}
		nSides := 1
		if w.Symmetric {
			nSides = 2
		}
		for si := 0; si < nSides; si++ {
			sign := sides[si]
			sideName := "right"
			if sign < 0 {
				sideName = "left"
			}
			spars, ribs, stringers, wMinD, wMaxD, wVol := generateWingStructure(w, wingID, sideName, sign, cfg, secCache)
			out.Spars = append(out.Spars, spars...)
			out.Ribs = append(out.Ribs, ribs...)
			out.Stringers = append(out.Stringers, stringers...)
			if wMinD < minDepthMM {
				minDepthMM = wMinD
			}
			if wMaxD > maxDepthMM {
				maxDepthMM = wMaxD
			}
			totalVolM3 += wVol
		}
	}

	for fi, f := range m.Geometry.Fuselages {
		if len(f.Sections) < 2 {
			continue
		}
		fusID := strings.TrimSpace(f.ID)
		if fusID == "" {
			fusID = formatIDInt("fuselage_", fi+1)
		}
		bhs, strs, fVol := generateFuselageStructure(f, fusID, cfg)
		out.Bulkheads = append(out.Bulkheads, bhs...)
		out.Stringers = append(out.Stringers, strs...)
		totalVolM3 += fVol
	}

	holeCount := 0
	for _, r := range out.Ribs {
		holeCount += len(r.LighteningHoles)
	}
	for _, b := range out.Bulkheads {
		holeCount += len(b.LighteningHoles)
	}
	if math.IsInf(minDepthMM, 1) {
		minDepthMM = 0
	}

	out.Summary = StructureLayoutSummary{
		SparCount:           len(out.Spars),
		RibCount:            len(out.Ribs),
		BulkheadCount:       len(out.Bulkheads),
		StringerCount:       len(out.Stringers),
		LighteningHoleCount: holeCount,
		MinWingboxDepthMM:   minDepthMM,
		MaxWingboxDepthMM:   maxDepthMM,
		EstimatedMassKg:     totalVolM3 * cfg.MaterialDensityKgM3,
	}
	return out, nil
}

type wingStationSample struct {
	eta       float64
	leCAD     math3d.Vec3
	chord     float64
	thickFrac float64
	twistRad  float64
	sec       *airfoil.Section
	entry     *cachedAirfoilEntry
}

func sampleWingStation(w model.WingSpec, eta, sideSign float64, secCache []*cachedAirfoilEntry) wingStationSample {
	eta = clampFloat(eta, 0, 1)
	n := len(w.Sections)
	s0, sLast := w.Sections[0], w.Sections[n-1]
	y0 := finiteOr(s0.SpanY, 0)
	yEnd := finiteOr(sLast.SpanY, y0+1.0)
	spanTotal := math.Max(math.Abs(yEnd-y0), 1e-4)
	targetY := y0 + eta*spanTotal

	// Accumulate LE X and Z across wing segments using exact cos/sin dihedral.
	accX := finiteOr(w.OriginCAD.X, 0)
	accY := finiteOr(w.OriginCAD.Y, 0)
	accZ := finiteOr(w.OriginCAD.Z, 0)
	prevY := y0

	var segIdx int
	var segT float64
	for i := 0; i < n-1; i++ {
		a := w.Sections[i]
		b := w.Sections[i+1]
		ya := finiteOr(a.SpanY, prevY)
		yb := finiteOr(b.SpanY, ya+0.5)
		dy := math.Max(yb-ya, 1e-6)
		if targetY <= yb+1e-7 || i == n-2 {
			segIdx = i
			segT = clampFloat((targetY-ya)/dy, 0, 1)
			ds := dy * segT
			accX += ds * math.Tan(clampFloat(finiteOr(a.SweepRad, 0), -1.35, 1.35))
			dih := finiteOr(a.Dihedral, 0)
			sD, cD := math.Sincos(dih)
			accY += ds * cD
			accZ += ds * sD
			break
		}
		accX += dy * math.Tan(clampFloat(finiteOr(a.SweepRad, 0), -1.35, 1.35))
		dih := finiteOr(a.Dihedral, 0)
		sD, cD := math.Sincos(dih)
		accY += dy * cD
		accZ += dy * sD
		prevY = yb
	}

	a := w.Sections[segIdx]
	b := w.Sections[segIdx+1]
	ca := math.Max(finiteOr(a.Chord, 0.5), 0.02)
	cb := math.Max(finiteOr(b.Chord, 0.3), 0.02)
	chord := ca + segT*(cb-ca)
	twist := finiteOr(w.Incidence, 0) + finiteOr(a.TwistRad, 0) + segT*(finiteOr(b.TwistRad, 0)-finiteOr(a.TwistRad, 0))

	// Adjust sweep reference fraction so SweepFrac=0.25 sweeps quarter-chord while 0.0 sweeps LE.
	sweepFrac := clampFloat(finiteOr(a.SweepFrac, 0), 0, 1)
	if sweepFrac > 0 {
		rootC := math.Max(finiteOr(s0.Chord, chord), 0.02)
		accX += sweepFrac * (rootC - chord)
	}

	var entry *cachedAirfoilEntry
	var sec *airfoil.Section
	if segIdx < len(secCache) && secCache[segIdx] != nil {
		entry = secCache[segIdx]
		sec = entry.sec
	} else {
		sec = resolveAirfoilSection(a.Airfoil)
	}
	thickFrac := 0.12
	if sec != nil && isFinite(sec.ThicknessRatio) && sec.ThicknessRatio > 0.02 {
		thickFrac = sec.ThicknessRatio
	}

	return wingStationSample{
		eta:       eta,
		leCAD:     math3d.Vec3{X: accX, Y: sideSign * accY, Z: accZ},
		chord:     chord,
		thickFrac: thickFrac,
		twistRad:  twist,
		sec:       sec,
		entry:     entry,
	}
}

func resolveAirfoilSection(spec model.AirfoilSpec) *airfoil.Section {
	if strings.TrimSpace(spec.Type) != "" || strings.TrimSpace(spec.Code) != "" {
		if sec, err := airfoil.FromSpec(spec, 28); err == nil && sec != nil && len(sec.Points) >= 6 {
			return sec
		}
	}
	return airfoil.NACA4(0.02, 0.4, 0.12, 28, true)
}

func generateWingStructure(
	w model.WingSpec,
	wingID, sideName string,
	sideSign float64,
	cfg StructureLayoutConfig,
	secCache []*cachedAirfoilEntry,
) ([]SparMember, []RibMember, []StringerMember, float64, float64, float64) {
	rootS := sampleWingStation(w, 0, sideSign, secCache)
	tipS := sampleWingStation(w, 1, sideSign, secCache)
	spanM := tipS.leCAD.Sub(rootS.leCAD).Norm()
	if !isFinite(spanM) || spanM < 0.02 {
		return nil, nil, nil, math.Inf(1), 0, 0
	}

	// 1. Spars (front, optional aux, rear).
	type sparDef struct {
		role string
		frac float64
	}
	sparDefs := make([]sparDef, 0, 2+len(cfg.AuxSparFracs))
	sparDefs = append(sparDefs, sparDef{role: "front_spar", frac: cfg.FrontSparFrac})
	for i, f := range cfg.AuxSparFracs {
		sparDefs = append(sparDefs, sparDef{role: formatIDInt("aux_spar_", i+1), frac: f})
	}
	sparDefs = append(sparDefs, sparDef{role: "rear_spar", frac: cfg.RearSparFrac})

	spars := make([]SparMember, 0, len(sparDefs))
	minDepthMM := math.Inf(1)
	maxDepthMM := 0.0
	var volM3 float64

	webThickM := cfg.SparWebThicknessMM / 1000.0
	for _, sd := range sparDefs {
		rootYC, rootT := rootS.sec.CamberAt(sd.frac)
		tipYC, tipT := tipS.sec.CamberAt(sd.frac)
		rootH := math.Max(rootT*rootS.chord, 0.008)
		tipH := math.Max(tipT*tipS.chord, 0.005)
		rootPt := math3d.Vec3{
			X: rootS.leCAD.X + sd.frac*rootS.chord,
			Y: rootS.leCAD.Y,
			Z: rootS.leCAD.Z + rootYC*rootS.chord,
		}
		tipPt := math3d.Vec3{
			X: tipS.leCAD.X + sd.frac*tipS.chord,
			Y: tipS.leCAD.Y,
			Z: tipS.leCAD.Z + tipYC*tipS.chord,
		}
		halfHR := 0.5 * rootH
		halfHT := 0.5 * tipH
		halfW := 0.5 * webThickM
		bb := aabbFromPoints(
			math3d.Vec3{X: rootPt.X - halfW, Y: rootPt.Y, Z: rootPt.Z - halfHR},
			math3d.Vec3{X: rootPt.X + halfW, Y: rootPt.Y, Z: rootPt.Z + halfHR},
			math3d.Vec3{X: tipPt.X - halfW, Y: tipPt.Y, Z: tipPt.Z - halfHT},
			math3d.Vec3{X: tipPt.X + halfW, Y: tipPt.Y, Z: tipPt.Z + halfHT},
		)
		length := tipPt.Sub(rootPt).Norm()
		rHMM := rootH * 1000.0
		tHMM := tipH * 1000.0
		if tHMM < minDepthMM {
			minDepthMM = tHMM
		}
		if rHMM > maxDepthMM {
			maxDepthMM = rHMM
		}
		volM3 += length * webThickM * 0.5 * (rootH + tipH)

		spars = append(spars, SparMember{
			ID:             wingID + "_" + sideName + "_" + sd.role,
			WingID:         wingID,
			Side:           sideName,
			Role:           sd.role,
			ChordFrac:      sd.frac,
			RootCAD:        rootPt,
			TipCAD:         tipPt,
			RootHeightMM:   rHMM,
			TipHeightMM:    tHMM,
			WebThicknessMM: cfg.SparWebThicknessMM,
			LengthM:        length,
			Bounds:         bb,
		})
	}

	// 2. Ribs along span.
	nRibs := int(math.Ceil(spanM/cfg.RibSpacingM)) + 1
	if nRibs < cfg.MinRibsPerWing {
		nRibs = cfg.MinRibsPerWing
	}
	if nRibs > cfg.MaxRibsPerWing {
		nRibs = cfg.MaxRibsPerWing
	}
	ribs := make([]RibMember, 0, nRibs)
	ribThickM := cfg.RibThicknessMM / 1000.0

	maxPts := 0
	for _, e := range secCache {
		if e != nil && len(e.finitePts) > maxPts {
			maxPts = len(e.finitePts)
		}
	}
	profileSlab := make([]math3d.Vec2, 0, nRibs*maxPts)
	notchSlab := make([]SparNotch2D, 0, nRibs*len(sparDefs))
	var holeSlab []LighteningHole2D
	if cfg.LighteningHoles {
		holeSlab = make([]LighteningHole2D, 0, nRibs*4)
	}

	for ri := 0; ri < nRibs; ri++ {
		eta := float64(ri) / float64(nRibs-1)
		st := sampleWingStation(w, eta, sideSign, secCache)
		chordMM := st.chord * 1000.0
		maxThickM := st.thickFrac * st.chord

		profStart := len(profileSlab)
		if st.entry != nil {
			for _, pt := range st.entry.finitePts {
				profileSlab = append(profileSlab, math3d.Vec2{X: pt.X * chordMM, Y: pt.Y * chordMM})
			}
		} else {
			for _, pt := range st.sec.Points {
				if isFinite(pt.X) && isFinite(pt.Y) {
					profileSlab = append(profileSlab, math3d.Vec2{X: pt.X * chordMM, Y: pt.Y * chordMM})
				}
			}
		}
		profileMM := profileSlab[profStart:len(profileSlab):len(profileSlab)]

		if st.entry != nil && len(st.entry.sparLocalT) != len(sparDefs) {
			st.entry.sparLocalT = make([]float64, len(sparDefs))
			for si, sd := range sparDefs {
				_, st.entry.sparLocalT[si] = st.sec.CamberAt(sd.frac)
			}
		}
		notchStart := len(notchSlab)
		for si, sd := range sparDefs {
			var localT float64
			if st.entry != nil {
				localT = st.entry.sparLocalT[si]
			} else {
				_, localT = st.sec.CamberAt(sd.frac)
			}
			notchSlab = append(notchSlab, SparNotch2D{
				SparID:    spars[si].ID,
				ChordFrac: sd.frac,
				CenterXMM: sd.frac * chordMM,
				WidthMM:   cfg.SparWebThicknessMM,
				DepthMM:   math.Max(localT*chordMM*0.35, 3.0),
			})
		}
		notches := notchSlab[notchStart:len(notchSlab):len(notchSlab)]

		var holes []LighteningHole2D
		if cfg.LighteningHoles {
			holeStart := len(holeSlab)
			holeSlab = appendRibLighteningHoles(holeSlab, st.sec, st.entry, chordMM, cfg.FrontSparFrac, cfg.RearSparFrac, cfg)
			if len(holeSlab) > holeStart {
				holes = holeSlab[holeStart:len(holeSlab):len(holeSlab)]
			}
		}

		halfT := 0.5 * maxThickM
		halfRibW := 0.5 * ribThickM
		bb := aabbFromPoints(
			math3d.Vec3{X: st.leCAD.X, Y: st.leCAD.Y - halfRibW, Z: st.leCAD.Z - halfT},
			math3d.Vec3{X: st.leCAD.X + st.chord, Y: st.leCAD.Y + halfRibW, Z: st.leCAD.Z + halfT},
		)

		ribAreaM2 := 0.68 * st.chord * maxThickM
		for _, h := range holes {
			rM := h.RadiusMM / 1000.0
			ribAreaM2 -= math.Pi * rM * rM
		}
		if ribAreaM2 < 0 {
			ribAreaM2 = 0
		}
		volM3 += ribAreaM2 * ribThickM

		ribs = append(ribs, RibMember{
			ID:              formatID2Digit(wingID, sideName, "rib", ri+1),
			WingID:          wingID,
			Side:            sideName,
			StationIdx:      ri,
			Eta:             eta,
			SpanYM:          st.leCAD.Y,
			ChordM:          st.chord,
			MaxThicknessM:   maxThickM,
			TwistDeg:        st.twistRad * 180.0 / math.Pi,
			ThicknessMM:     cfg.RibThicknessMM,
			OriginCAD:       st.leCAD,
			ProfileMM:       profileMM,
			SparNotches:     notches,
			LighteningHoles: holes,
			Bounds:          bb,
		})
	}

	// 3. Wing stringers between front and rear spars (upper & lower skins).
	stringers := make([]StringerMember, 0, cfg.WingStringerCount*2)
	strAreaM2 := (cfg.StringerHeightMM / 1000.0) * (cfg.StringerThicknessMM / 1000.0)
	strPad := 0.5 * (cfg.StringerHeightMM / 1000.0)
	for si := 0; si < cfg.WingStringerCount; si++ {
		u := float64(si+1) / float64(cfg.WingStringerCount+1)
		cFrac := cfg.FrontSparFrac + u*(cfg.RearSparFrac-cfg.FrontSparFrac)
		rYC, rT := rootS.sec.CamberAt(cFrac)
		tYC, tT := tipS.sec.CamberAt(cFrac)
		for _, surf := range [2]struct {
			kind string
			sign float64
		}{{"wing_upper", 1.0}, {"wing_lower", -1.0}} {
			p0 := math3d.Vec3{
				X: rootS.leCAD.X + cFrac*rootS.chord,
				Y: rootS.leCAD.Y,
				Z: rootS.leCAD.Z + (rYC+surf.sign*0.48*rT)*rootS.chord,
			}
			p1 := math3d.Vec3{
				X: tipS.leCAD.X + cFrac*tipS.chord,
				Y: tipS.leCAD.Y,
				Z: tipS.leCAD.Z + (tYC+surf.sign*0.48*tT)*tipS.chord,
			}
			length := p1.Sub(p0).Norm()
			volM3 += length * strAreaM2
			stringers = append(stringers, StringerMember{
				ID:          formatID2Digit(wingID+"_"+sideName, surf.kind, "str", si+1),
				ParentID:    wingID,
				Kind:        surf.kind,
				Side:        sideName,
				StartCAD:    p0,
				EndCAD:      p1,
				HeightMM:    cfg.StringerHeightMM,
				ThicknessMM: cfg.StringerThicknessMM,
				LengthM:     length,
				Bounds:      expandAABB(aabbFromPoints(p0, p1), strPad),
			})
		}
	}

	return spars, ribs, stringers, minDepthMM, maxDepthMM, volM3
}

func appendRibLighteningHoles(
	dst []LighteningHole2D,
	sec *airfoil.Section,
	entry *cachedAirfoilEntry,
	chordMM, frontFrac, rearFrac float64,
	cfg StructureLayoutConfig,
) []LighteningHole2D {
	boxSpanMM := (rearFrac - frontFrac) * chordMM
	if boxSpanMM < 3.0*cfg.LighteningHoleEdgeMarginMM {
		return dst
	}
	// Try placing 1..4 evenly spaced circular lightening holes inside the wingbox.
	nHoles := int(math.Floor(boxSpanMM / math.Max(cfg.LighteningHoleEdgeMarginMM*4.0, 45.0)))
	if nHoles < 1 {
		nHoles = 1
	}
	if nHoles > 4 {
		nHoles = 4
	}
	if entry != nil && !entry.holeReady[nHoles] {
		for i := 0; i < nHoles; i++ {
			u := (float64(i) + 0.5) / float64(nHoles)
			cf := frontFrac + u*(rearFrac-frontFrac)
			entry.holeYC[nHoles][i], entry.holeT[nHoles][i] = sec.CamberAt(cf)
		}
		entry.holeReady[nHoles] = true
	}
	cellWidthMM := boxSpanMM / float64(nHoles)
	maxRByWidth := 0.5 * (cellWidthMM - 2.0*cfg.LighteningHoleEdgeMarginMM)
	for i := 0; i < nHoles; i++ {
		u := (float64(i) + 0.5) / float64(nHoles)
		cf := frontFrac + u*(rearFrac-frontFrac)
		var yc, t float64
		if entry != nil {
			yc, t = entry.holeYC[nHoles][i], entry.holeT[nHoles][i]
		} else {
			yc, t = sec.CamberAt(cf)
		}
		localHMM := t * chordMM
		maxRByHeight := 0.5 * math.Min(localHMM*cfg.LighteningHoleMaxDiaFrac, localHMM-2.0*cfg.LighteningHoleEdgeMarginMM)
		r := math.Min(maxRByHeight, maxRByWidth)
		if r >= 4.0 {
			dst = append(dst, LighteningHole2D{
				CenterXMM: cf * chordMM,
				CenterYMM: yc * chordMM,
				RadiusMM:  r,
			})
		}
	}
	return dst
}

func generateFuselageStructure(
	f model.FuselageSpec,
	fusID string,
	cfg StructureLayoutConfig,
) ([]BulkheadMember, []StringerMember, float64) {
	secs := make([]model.FuselageSection, len(f.Sections))
	copy(secs, f.Sections)
	sort.SliceStable(secs, func(i, j int) bool {
		return finiteOr(secs[i].StationX, 0) < finiteOr(secs[j].StationX, 0)
	})
	x0 := finiteOr(secs[0].StationX, 0)
	x1 := finiteOr(secs[len(secs)-1].StationX, x0)
	lengthM := x1 - x0
	if !isFinite(lengthM) || lengthM < 0.05 {
		return nil, nil, 0
	}

	nBH := int(math.Ceil(lengthM/cfg.BulkheadSpacingM)) + 1
	if nBH < cfg.MinBulkheadsPerBody {
		nBH = cfg.MinBulkheadsPerBody
	}
	if nBH > cfg.MaxBulkheadsPerBody {
		nBH = cfg.MaxBulkheadsPerBody
	}

	bulkheads := make([]BulkheadMember, 0, nBH)
	ringSlab := make([]math3d.Vec2, 0, nBH*88)
	var bhHoleSlab []LighteningHole2D
	if cfg.LighteningHoles {
		bhHoleSlab = make([]LighteningHole2D, 0, nBH*4)
	}
	var volM3 float64
	bhDepthM := cfg.RibThicknessMM / 1000.0
	wallM := cfg.BulkheadWallThicknessMM / 1000.0

	for i := 0; i < nBH; i++ {
		// Place interior bulkheads from 5% to 95% of fuselage length so nose/tail points stay non-degenerate.
		frac := 0.05 + 0.90*float64(i)/float64(nBH-1)
		localX := x0 + frac*lengthM
		wM, hM, czM, oyM := interpFuselageSection(secs, localX)
		if wM < 0.03 || hM < 0.03 {
			continue
		}
		worldX := finiteOr(f.OriginCAD.X, 0) + localX
		worldY := finiteOr(f.OriginCAD.Y, 0) + oyM
		worldZ := finiteOr(f.OriginCAD.Z, 0) + czM

		outStart := len(ringSlab)
		rxOut, ryOut := 0.5*wM*1000.0, 0.5*hM*1000.0
		for k := 0; k < 48; k++ {
			ringSlab = append(ringSlab, math3d.Vec2{X: rxOut * unitCircle48[k][0], Y: ryOut * unitCircle48[k][1]})
		}
		outerMM := ringSlab[outStart:len(ringSlab):len(ringSlab)]

		var innerMM []math3d.Vec2
		var holes []LighteningHole2D
		inRx := rxOut - cfg.BulkheadWallThicknessMM
		inRy := ryOut - cfg.BulkheadWallThicknessMM
		if inRx >= 10.0 && inRy >= 10.0 {
			inStart := len(ringSlab)
			for k := 0; k < 40; k++ {
				ringSlab = append(ringSlab, math3d.Vec2{X: inRx * unitCircle40[k][0], Y: inRy * unitCircle40[k][1]})
			}
			innerMM = ringSlab[inStart:len(ringSlab):len(ringSlab)]
			if cfg.LighteningHoles {
				// Place up to 4 small lightening holes around the bulkhead frame web if wall is wide enough.
				holeR := math.Min(cfg.BulkheadWallThicknessMM*0.28, 14.0)
				if holeR >= 4.0 && cfg.BulkheadWallThicknessMM >= 2.0*holeR+6.0 {
					midRx := rxOut - 0.5*cfg.BulkheadWallThicknessMM
					midRy := ryOut - 0.5*cfg.BulkheadWallThicknessMM
					hStart := len(bhHoleSlab)
					bhHoleSlab = append(bhHoleSlab,
						LighteningHole2D{CenterXMM: midRx, CenterYMM: 0, RadiusMM: holeR},
						LighteningHole2D{CenterXMM: 0, CenterYMM: midRy, RadiusMM: holeR},
						LighteningHole2D{CenterXMM: -midRx, CenterYMM: 0, RadiusMM: holeR},
						LighteningHole2D{CenterXMM: 0, CenterYMM: -midRy, RadiusMM: holeR},
					)
					holes = bhHoleSlab[hStart:len(bhHoleSlab):len(bhHoleSlab)]
				}
			}
		}

		outerArea := math.Pi * (0.5 * wM) * (0.5 * hM)
		innerArea := 0.0
		if 0.5*wM > wallM && 0.5*hM > wallM {
			innerArea = math.Pi * (0.5*wM - wallM) * (0.5*hM - wallM)
		}
		volM3 += math.Max(outerArea-innerArea, 0) * bhDepthM

		halfT := 0.5 * bhDepthM
		bb := AABB3{
			Min: math3d.Vec3{X: worldX - halfT, Y: worldY - 0.5*wM, Z: worldZ - 0.5*hM},
			Max: math3d.Vec3{X: worldX + halfT, Y: worldY + 0.5*wM, Z: worldZ + 0.5*hM},
		}
		bulkheads = append(bulkheads, BulkheadMember{
			ID:              formatID2Digit(fusID, "", "bh", len(bulkheads)+1),
			FuselageID:      fusID,
			StationIdx:      len(bulkheads),
			StationXM:       worldX,
			WidthM:          wM,
			HeightM:         hM,
			CenterZM:        worldZ,
			WallThicknessMM: cfg.BulkheadWallThicknessMM,
			OuterProfileMM:  outerMM,
			InnerCutoutMM:   innerMM,
			LighteningHoles: holes,
			Bounds:          bb,
		})
	}

	// Fuselage longerons / stringers connecting first to last bulkhead.
	stringers := make([]StringerMember, 0, cfg.FuselageStringerCount)
	if len(bulkheads) >= 2 && cfg.FuselageStringerCount > 0 {
		firstBH := bulkheads[0]
		lastBH := bulkheads[len(bulkheads)-1]
		strAreaM2 := (cfg.StringerHeightMM / 1000.0) * (cfg.StringerThicknessMM / 1000.0)
		strPad := 0.5 * (cfg.StringerHeightMM / 1000.0)
		for si := 0; si < cfg.FuselageStringerCount; si++ {
			ang := 2.0 * math.Pi * float64(si) / float64(cfg.FuselageStringerCount)
			s, c := math.Sincos(ang)
			p0 := math3d.Vec3{
				X: firstBH.StationXM,
				Y: finiteOr(f.OriginCAD.Y, 0) + 0.48*firstBH.WidthM*c,
				Z: firstBH.CenterZM + 0.48*firstBH.HeightM*s,
			}
			p1 := math3d.Vec3{
				X: lastBH.StationXM,
				Y: finiteOr(f.OriginCAD.Y, 0) + 0.48*lastBH.WidthM*c,
				Z: lastBH.CenterZM + 0.48*lastBH.HeightM*s,
			}
			lenM := p1.Sub(p0).Norm()
			volM3 += lenM * strAreaM2
			side := "center"
			if c > 0.1 {
				side = "right"
			} else if c < -0.1 {
				side = "left"
			}
			stringers = append(stringers, StringerMember{
				ID:          formatID2Digit(fusID, "", "longeron", si+1),
				ParentID:    fusID,
				Kind:        "fuselage_longeron",
				Side:        side,
				StartCAD:    p0,
				EndCAD:      p1,
				HeightMM:    cfg.StringerHeightMM,
				ThicknessMM: cfg.StringerThicknessMM,
				LengthM:     lenM,
				Bounds:      expandAABB(aabbFromPoints(p0, p1), strPad),
			})
		}
	}

	return bulkheads, stringers, volM3
}

func interpFuselageSection(secs []model.FuselageSection, x float64) (w, h, cz, oy float64) {
	if len(secs) == 0 {
		return 0, 0, 0, 0
	}
	if x <= finiteOr(secs[0].StationX, 0) {
		s := secs[0]
		return math.Max(finiteOr(s.Width, 0), 0), math.Max(finiteOr(s.Height, 0), 0), finiteOr(s.CenterZ, 0), finiteOr(s.OffsetY, 0)
	}
	last := secs[len(secs)-1]
	if x >= finiteOr(last.StationX, 0) {
		return math.Max(finiteOr(last.Width, 0), 0), math.Max(finiteOr(last.Height, 0), 0), finiteOr(last.CenterZ, 0), finiteOr(last.OffsetY, 0)
	}
	for i := 0; i < len(secs)-1; i++ {
		a, b := secs[i], secs[i+1]
		xa, xb := finiteOr(a.StationX, 0), finiteOr(b.StationX, 0)
		if x >= xa-1e-9 && x <= xb+1e-9 {
			t := 0.0
			if xb > xa+1e-9 {
				t = clampFloat((x-xa)/(xb-xa), 0, 1)
			}
			w = math.Max(finiteOr(a.Width, 0)+t*(finiteOr(b.Width, 0)-finiteOr(a.Width, 0)), 0)
			h = math.Max(finiteOr(a.Height, 0)+t*(finiteOr(b.Height, 0)-finiteOr(a.Height, 0)), 0)
			cz = finiteOr(a.CenterZ, 0) + t*(finiteOr(b.CenterZ, 0)-finiteOr(a.CenterZ, 0))
			oy = finiteOr(a.OffsetY, 0) + t*(finiteOr(b.OffsetY, 0)-finiteOr(a.OffsetY, 0))
			return w, h, cz, oy
		}
	}
	return math.Max(finiteOr(last.Width, 0), 0), math.Max(finiteOr(last.Height, 0), 0), finiteOr(last.CenterZ, 0), finiteOr(last.OffsetY, 0)
}

func buildEllipseRingMM(cx, cy, rx, ry float64, segs int) []math3d.Vec2 {
	if segs < 8 {
		segs = 8
	}
	pts := make([]math3d.Vec2, 0, segs)
	for i := 0; i < segs; i++ {
		ang := 2.0 * math.Pi * float64(i) / float64(segs)
		pts = append(pts, math3d.Vec2{
			X: cx + rx*math.Cos(ang),
			Y: cy + ry*math.Sin(ang),
		})
	}
	return pts
}
