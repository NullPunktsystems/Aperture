package layout

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/geom/airfoil"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// ViolationKind categorizes an internal bay packaging or clearance finding.
type ViolationKind string

const (
	ViolationProtrusion       ViolationKind = "oml_protrusion"
	ViolationItemClash        ViolationKind = "item_clash"
	ViolationStructureClash   ViolationKind = "structure_clash"
	ViolationKeepInBreach     ViolationKind = "keep_in_breach"
	ViolationKeepOutIntrusion ViolationKind = "keep_out_intrusion"
	ViolationClearance        ViolationKind = "clearance_margin"
	ViolationInvalidInput     ViolationKind = "invalid_input"
)

// PackagingCheckConfig controls minimum clearance thresholds (meters) and
// scope options for CheckInternalPackaging.
type PackagingCheckConfig struct {
	MinSkinClearanceM      float64 `json:"min_skin_clearance_m"`      // Min gap to OML skin (default 0.010 m = 10 mm)
	MinStructureClearanceM float64 `json:"min_structure_clearance_m"` // Min gap to spars/bulkheads (default 0.008 m = 8 mm)
	MinItemClearanceM      float64 `json:"min_item_clearance_m"`      // Min gap between hardware items (default 0.005 m = 5 mm)
	MinEnvelopeClearanceM  float64 `json:"min_envelope_clearance_m"`  // Min gap to Keep-In/Keep-Out zones (default 0.005 m)
	IncludeRibsAndStringers bool   `json:"include_ribs_and_stringers"`
	CheckExternalItems     bool    `json:"check_external_items"`
}

// DefaultPackagingCheckConfig returns aerospace packaging clearance defaults.
func DefaultPackagingCheckConfig() PackagingCheckConfig {
	return PackagingCheckConfig{
		MinSkinClearanceM:       0.010,
		MinStructureClearanceM:  0.008,
		MinItemClearanceM:       0.005,
		MinEnvelopeClearanceM:   0.005,
		IncludeRibsAndStringers: false,
		CheckExternalItems:      false,
	}
}

// ClearanceFinding records one collision, protrusion, or clearance-margin violation.
type ClearanceFinding struct {
	ID                 string        `json:"id"`
	Severity           Severity      `json:"severity"`
	Kind               ViolationKind `json:"kind"`
	ItemID             string        `json:"item_id"`
	ItemName           string        `json:"item_name"`
	OtherID            string        `json:"other_id"`
	OtherName          string        `json:"other_name"`
	ClearanceM         float64       `json:"clearance_m"`          // <0 = penetration depth, >=0 = gap
	RequiredClearanceM float64       `json:"required_clearance_m"` // Required minimum clearance (m)
	LocationCAD        math3d.Vec3   `json:"location_cad"`
	Message            string        `json:"message"`
}

// PackagingCheckReport summarizes all internal bay packaging checks.
type PackagingCheckReport struct {
	Pass              bool               `json:"pass"`
	CheckedItems      int                `json:"checked_items"`
	CheckedStructures int                `json:"checked_structures"`
	CheckedEnvelopes  int                `json:"checked_envelopes"`
	ErrorCount        int                `json:"error_count"`
	WarningCount      int                `json:"warning_count"`
	MinClearanceM     float64            `json:"min_clearance_m"`
	Findings          []ClearanceFinding `json:"findings,omitempty"`
}

type itemInstance struct {
	id       string
	name     string
	mount    hardware.MountType
	center   math3d.Vec3
	corners  [8]math3d.Vec3
	bounds   AABB3
	valid    bool
}

type structureObstacle struct {
	id     string
	name   string
	bounds AABB3
}

// CheckInternalPackaging audits placed hardware items against the aircraft OML
// skin (fuselages and wings), internal structural members (spars, bulkheads,
// and optionally ribs/stringers), other hardware items, and generic Keep-In /
// Keep-Out ReferenceEnvelope volumes.
func CheckInternalPackaging(
	m *model.AircraftModel,
	hw *hardware.HardwareLayout,
	structure *InternalStructureLayout,
	envelopes []ReferenceEnvelope,
	cfg PackagingCheckConfig,
) (*PackagingCheckReport, error) {
	if m == nil {
		return nil, errors.New("layout: nil AircraftModel")
	}
	cfg = normalizePackagingConfig(cfg)

	report := &PackagingCheckReport{
		Pass:          true,
		MinClearanceM: math.Inf(1),
	}

	var instances []itemInstance
	if hw != nil {
		for idx, it := range hw.Items {
			id := strings.TrimSpace(it.ID)
			if id == "" {
				id = fmt.Sprintf("hw_%d", idx+1)
			}
			name := strings.TrimSpace(it.Name)
			if name == "" {
				name = id
			}
			if !isFiniteVec3(it.PositionCAD) || !isFinite(it.LengthM) || !isFinite(it.WidthM) || !isFinite(it.HeightM) ||
				it.LengthM <= 0 || it.WidthM <= 0 || it.HeightM <= 0 {
				report.addFinding(ClearanceFinding{
					Severity:    SeverityError,
					Kind:        ViolationInvalidInput,
					ItemID:      id,
					ItemName:    name,
					OtherID:     "validation",
					OtherName:   "Geometry Validation",
					ClearanceM:  0,
					LocationCAD: math3d.Vec3{},
					Message:     fmt.Sprintf("%s has non-finite position or non-positive dimensions", name),
				})
				continue
			}
			if it.Mount == hardware.MountExternal && !cfg.CheckExternalItems {
				continue
			}
			centers := it.InstanceCenters()
			obbs := it.InstanceOBBCorners()
			for instIdx := range centers {
				instID := id
				instName := name
				if len(centers) > 1 && instIdx == 1 {
					instID = id + "_port"
					instName = name + " (Port)"
				}
				corners := obbs[instIdx]
				bb := aabbFromPoints(corners[:]...)
				instances = append(instances, itemInstance{
					id:      instID,
					name:    instName,
					mount:   it.Mount,
					center:  centers[instIdx],
					corners: corners,
					bounds:  bb,
					valid:   bb.Valid(),
				})
			}
		}
	}
	report.CheckedItems = len(instances)

	// 1. OML skin containment and clearance check for internal items.
	omlCache := prepareOMLEnvelopeCache(m)
	if len(omlCache.fuselages) > 0 || len(omlCache.wings) > 0 {
		for _, inst := range instances {
			if inst.mount != hardware.MountInternal {
				continue
			}
			minMargin, worstPt := evaluateItemOMLMarginCached(&omlCache, inst)
			report.recordClearance(minMargin)
			if minMargin < 0 {
				report.addFinding(ClearanceFinding{
					Severity:           SeverityError,
					Kind:               ViolationProtrusion,
					ItemID:             inst.id,
					ItemName:           inst.name,
					OtherID:            "oml_skin",
					OtherName:          "OML Skin",
					ClearanceM:         minMargin,
					RequiredClearanceM: cfg.MinSkinClearanceM,
					LocationCAD:        worstPt,
					Message:            fmt.Sprintf("%s protrudes %.1f mm outside OML skin", inst.name, -minMargin*1000.0),
				})
			} else if minMargin < cfg.MinSkinClearanceM {
				report.addFinding(ClearanceFinding{
					Severity:           SeverityWarning,
					Kind:               ViolationClearance,
					ItemID:             inst.id,
					ItemName:           inst.name,
					OtherID:            "oml_skin",
					OtherName:          "OML Skin",
					ClearanceM:         minMargin,
					RequiredClearanceM: cfg.MinSkinClearanceM,
					LocationCAD:        worstPt,
					Message:            fmt.Sprintf("%s has %.1f mm OML skin clearance (min %.1f mm)", inst.name, minMargin*1000.0, cfg.MinSkinClearanceM*1000.0),
				})
			}
		}
	}

	// 2. Internal structural member clash / clearance checks (spars, bulkheads, optional ribs/stringers).
	obstacles := collectStructureObstacles(structure, cfg.IncludeRibsAndStringers)
	report.CheckedStructures = len(obstacles)
	for _, inst := range instances {
		for _, obs := range obstacles {
			dist := SignedDistanceAABB(inst.bounds, obs.bounds)
			report.recordClearance(dist)
			if dist < 0 {
				report.addFinding(ClearanceFinding{
					Severity:           SeverityError,
					Kind:               ViolationStructureClash,
					ItemID:             inst.id,
					ItemName:           inst.name,
					OtherID:            obs.id,
					OtherName:          obs.name,
					ClearanceM:         dist,
					RequiredClearanceM: cfg.MinStructureClearanceM,
					LocationCAD:        inst.center,
					Message:            fmt.Sprintf("%s intersects %s by %.1f mm", inst.name, obs.name, -dist*1000.0),
				})
			} else if dist < cfg.MinStructureClearanceM {
				report.addFinding(ClearanceFinding{
					Severity:           SeverityWarning,
					Kind:               ViolationClearance,
					ItemID:             inst.id,
					ItemName:           inst.name,
					OtherID:            obs.id,
					OtherName:          obs.name,
					ClearanceM:         dist,
					RequiredClearanceM: cfg.MinStructureClearanceM,
					LocationCAD:        inst.center,
					Message:            fmt.Sprintf("%s clears %s by %.1f mm (min %.1f mm)", inst.name, obs.name, dist*1000.0, cfg.MinStructureClearanceM*1000.0),
				})
			}
		}
	}

	// 3. Pairwise hardware-vs-hardware clash and clearance check.
	for i := 0; i < len(instances); i++ {
		for j := i + 1; j < len(instances); j++ {
			a, b := instances[i], instances[j]
			dist := SignedDistanceAABB(a.bounds, b.bounds)
			report.recordClearance(dist)
			mid := a.center.Add(b.center).Scale(0.5)
			if dist < 0 {
				report.addFinding(ClearanceFinding{
					Severity:           SeverityError,
					Kind:               ViolationItemClash,
					ItemID:             a.id,
					ItemName:           a.name,
					OtherID:            b.id,
					OtherName:          b.name,
					ClearanceM:         dist,
					RequiredClearanceM: cfg.MinItemClearanceM,
					LocationCAD:        mid,
					Message:            fmt.Sprintf("%s collides with %s (%.1f mm overlap)", a.name, b.name, -dist*1000.0),
				})
			} else if dist < cfg.MinItemClearanceM {
				report.addFinding(ClearanceFinding{
					Severity:           SeverityWarning,
					Kind:               ViolationClearance,
					ItemID:             a.id,
					ItemName:           a.name,
					OtherID:            b.id,
					OtherName:          b.name,
					ClearanceM:         dist,
					RequiredClearanceM: cfg.MinItemClearanceM,
					LocationCAD:        mid,
					Message:            fmt.Sprintf("%s is %.1f mm from %s (min %.1f mm)", a.name, dist*1000.0, b.name, cfg.MinItemClearanceM*1000.0),
				})
			}
		}
	}

	// 4. Generic Keep-In / Keep-Out ReferenceEnvelope checks.
	var keepIns []ReferenceEnvelope
	var keepOuts []ReferenceEnvelope
	for idx, env := range envelopes {
		bb := AABB3{Min: env.BoundsMin, Max: env.BoundsMax}
		if !bb.Valid() {
			envName := strings.TrimSpace(env.Name)
			if envName == "" {
				envName = fmt.Sprintf("envelope_%d", idx+1)
			}
			report.addFinding(ClearanceFinding{
				Severity:  SeverityError,
				Kind:      ViolationInvalidInput,
				ItemID:    envName,
				ItemName:  envName,
				OtherID:   "envelope",
				OtherName: "Reference Envelope",
				Message:   fmt.Sprintf("Reference envelope %s has invalid or non-finite bounds", envName),
			})
			continue
		}
		switch env.Kind {
		case EnvelopeKeepIn:
			keepIns = append(keepIns, env)
		case EnvelopeKeepOut:
			keepOuts = append(keepOuts, env)
		}
	}
	report.CheckedEnvelopes = len(keepIns) + len(keepOuts)

	for _, inst := range instances {
		for _, ko := range keepOuts {
			koBB := AABB3{Min: ko.BoundsMin, Max: ko.BoundsMax}
			dist := SignedDistanceAABB(inst.bounds, koBB)
			report.recordClearance(dist)
			koName := strings.TrimSpace(ko.Name)
			if koName == "" {
				koName = "Keep-Out Zone"
			}
			if dist < 0 {
				report.addFinding(ClearanceFinding{
					Severity:           SeverityError,
					Kind:               ViolationKeepOutIntrusion,
					ItemID:             inst.id,
					ItemName:           inst.name,
					OtherID:            koName,
					OtherName:          koName,
					ClearanceM:         dist,
					RequiredClearanceM: cfg.MinEnvelopeClearanceM,
					LocationCAD:        inst.center,
					Message:            fmt.Sprintf("%s intrudes %.1f mm into Keep-Out zone %s", inst.name, -dist*1000.0, koName),
				})
			} else if dist < cfg.MinEnvelopeClearanceM {
				report.addFinding(ClearanceFinding{
					Severity:           SeverityWarning,
					Kind:               ViolationClearance,
					ItemID:             inst.id,
					ItemName:           inst.name,
					OtherID:            koName,
					OtherName:          koName,
					ClearanceM:         dist,
					RequiredClearanceM: cfg.MinEnvelopeClearanceM,
					LocationCAD:        inst.center,
					Message:            fmt.Sprintf("%s clears Keep-Out zone %s by %.1f mm (min %.1f mm)", inst.name, koName, dist*1000.0, cfg.MinEnvelopeClearanceM*1000.0),
				})
			}
		}

		if len(keepIns) > 0 && inst.mount == hardware.MountInternal {
			bestMargin := math.Inf(-1)
			bestName := "Keep-In Bay"
			for _, ki := range keepIns {
				kiBB := AABB3{Min: ki.BoundsMin, Max: ki.BoundsMax}
				margin := ContainmentMarginAABB(inst.bounds, kiBB)
				if margin > bestMargin {
					bestMargin = margin
					if strings.TrimSpace(ki.Name) != "" {
						bestName = ki.Name
					}
				}
			}
			report.recordClearance(bestMargin)
			if bestMargin < 0 {
				report.addFinding(ClearanceFinding{
					Severity:           SeverityError,
					Kind:               ViolationKeepInBreach,
					ItemID:             inst.id,
					ItemName:           inst.name,
					OtherID:            bestName,
					OtherName:          bestName,
					ClearanceM:         bestMargin,
					RequiredClearanceM: cfg.MinEnvelopeClearanceM,
					LocationCAD:        inst.center,
					Message:            fmt.Sprintf("%s breaches Keep-In bay %s by %.1f mm", inst.name, bestName, -bestMargin*1000.0),
				})
			} else if bestMargin < cfg.MinEnvelopeClearanceM {
				report.addFinding(ClearanceFinding{
					Severity:           SeverityWarning,
					Kind:               ViolationClearance,
					ItemID:             inst.id,
					ItemName:           inst.name,
					OtherID:            bestName,
					OtherName:          bestName,
					ClearanceM:         bestMargin,
					RequiredClearanceM: cfg.MinEnvelopeClearanceM,
					LocationCAD:        inst.center,
					Message:            fmt.Sprintf("%s has %.1f mm Keep-In wall margin in %s (min %.1f mm)", inst.name, bestMargin*1000.0, bestName, cfg.MinEnvelopeClearanceM*1000.0),
				})
			}
		}
	}

	if math.IsInf(report.MinClearanceM, 1) {
		report.MinClearanceM = 0
	}

	// Deterministic ordering: errors first, then warnings, then ItemID, OtherID.
	sort.SliceStable(report.Findings, func(i, j int) bool {
		a, b := report.Findings[i], report.Findings[j]
		if a.Severity != b.Severity {
			return severityRank(a.Severity) < severityRank(b.Severity)
		}
		if a.ItemID != b.ItemID {
			return a.ItemID < b.ItemID
		}
		if a.OtherID != b.OtherID {
			return a.OtherID < b.OtherID
		}
		return a.Kind < b.Kind
	})
	for i := range report.Findings {
		report.Findings[i].ID = fmt.Sprintf("PKG-%03d", i+1)
	}
	return report, nil
}

func (r *PackagingCheckReport) addFinding(f ClearanceFinding) {
	if f.Severity == SeverityError {
		r.ErrorCount++
		r.Pass = false
	} else if f.Severity == SeverityWarning {
		r.WarningCount++
	}
	r.Findings = append(r.Findings, f)
}

func (r *PackagingCheckReport) recordClearance(c float64) {
	if isFinite(c) && c < r.MinClearanceM {
		r.MinClearanceM = c
	}
}

func severityRank(s Severity) int {
	switch s {
	case SeverityError:
		return 0
	case SeverityWarning:
		return 1
	default:
		return 2
	}
}

func normalizePackagingConfig(cfg PackagingCheckConfig) PackagingCheckConfig {
	def := DefaultPackagingCheckConfig()
	if !isFinite(cfg.MinSkinClearanceM) || cfg.MinSkinClearanceM < 0 {
		cfg.MinSkinClearanceM = def.MinSkinClearanceM
	}
	if !isFinite(cfg.MinStructureClearanceM) || cfg.MinStructureClearanceM < 0 {
		cfg.MinStructureClearanceM = def.MinStructureClearanceM
	}
	if !isFinite(cfg.MinItemClearanceM) || cfg.MinItemClearanceM < 0 {
		cfg.MinItemClearanceM = def.MinItemClearanceM
	}
	if !isFinite(cfg.MinEnvelopeClearanceM) || cfg.MinEnvelopeClearanceM < 0 {
		cfg.MinEnvelopeClearanceM = def.MinEnvelopeClearanceM
	}
	return cfg
}

func collectStructureObstacles(s *InternalStructureLayout, includeRibsAndStringers bool) []structureObstacle {
	if s == nil {
		return nil
	}
	obs := make([]structureObstacle, 0, len(s.Spars)+len(s.Bulkheads))
	for _, sp := range s.Spars {
		if sp.Bounds.Valid() {
			obs = append(obs, structureObstacle{
				id:     sp.ID,
				name:   fmt.Sprintf("Spar %s (%s)", sp.Role, sp.WingID),
				bounds: sp.Bounds,
			})
		}
	}
	for _, bh := range s.Bulkheads {
		if bh.Bounds.Valid() {
			obs = append(obs, structureObstacle{
				id:     bh.ID,
				name:   fmt.Sprintf("Bulkhead X=%.2fm", bh.StationXM),
				bounds: bh.Bounds,
			})
		}
	}
	if includeRibsAndStringers {
		for _, r := range s.Ribs {
			if r.Bounds.Valid() {
				obs = append(obs, structureObstacle{
					id:     r.ID,
					name:   fmt.Sprintf("Rib %.0f%% (%s)", r.Eta*100.0, r.WingID),
					bounds: r.Bounds,
				})
			}
		}
		for _, st := range s.Stringers {
			if st.Bounds.Valid() {
				obs = append(obs, structureObstacle{
					id:     st.ID,
					name:   fmt.Sprintf("Stringer %s", st.ID),
					bounds: st.Bounds,
				})
			}
		}
	}
	return obs
}

type preppedFuselageOML struct {
	secs   []model.FuselageSection
	ox     float64
	oy     float64
	oz     float64
	x0     float64
	x1     float64
	wallM  float64
}

type preppedWingSideOML struct {
	sign  float64
	rootY float64
	yLo   float64
	yHi   float64
	spanY float64
}

type preppedWingOML struct {
	spec     model.WingSpec
	skinM    float64
	sides    [2]preppedWingSideOML
	nSides   int
	airfoils []*airfoil.Section
}

type omlEnvelopeCache struct {
	fuselages []preppedFuselageOML
	wings     []preppedWingOML
}

func prepareOMLEnvelopeCache(m *model.AircraftModel) omlEnvelopeCache {
	var cache omlEnvelopeCache
	if m == nil {
		return cache
	}
	if len(m.Geometry.Fuselages) > 0 {
		cache.fuselages = make([]preppedFuselageOML, 0, len(m.Geometry.Fuselages))
		for _, f := range m.Geometry.Fuselages {
			if len(f.Sections) < 2 {
				continue
			}
			secs := make([]model.FuselageSection, len(f.Sections))
			copy(secs, f.Sections)
			sort.SliceStable(secs, func(i, j int) bool {
				return finiteOr(secs[i].StationX, 0) < finiteOr(secs[j].StationX, 0)
			})
			ox := finiteOr(f.OriginCAD.X, 0)
			oy := finiteOr(f.OriginCAD.Y, 0)
			oz := finiteOr(f.OriginCAD.Z, 0)
			cache.fuselages = append(cache.fuselages, preppedFuselageOML{
				secs:  secs,
				ox:    ox,
				oy:    oy,
				oz:    oz,
				x0:    ox + finiteOr(secs[0].StationX, 0),
				x1:    ox + finiteOr(secs[len(secs)-1].StationX, 0),
				wallM: f.EffectiveWallThicknessMM() / 1000.0,
			})
		}
	}
	if len(m.Geometry.Wings) > 0 {
		cache.wings = make([]preppedWingOML, 0, len(m.Geometry.Wings))
		for _, w := range m.Geometry.Wings {
			if len(w.Sections) < 2 {
				continue
			}
			afs := make([]*airfoil.Section, len(w.Sections))
			for i, s := range w.Sections {
				afs[i] = resolveAirfoilSection(s.Airfoil)
			}
			pw := preppedWingOML{
				spec:     w,
				skinM:    w.EffectiveSkinThicknessMM() / 1000.0,
				nSides:   1,
				airfoils: afs,
			}
			if w.Symmetric {
				pw.nSides = 2
			}
			for si := 0; si < pw.nSides; si++ {
				sign := 1.0
				if si == 1 {
					sign = -1.0
				}
				rootS := sampleWingStationWithAirfoils(w, 0, sign, afs)
				tipS := sampleWingStationWithAirfoils(w, 1, sign, afs)
				yLo := math.Min(rootS.leCAD.Y, tipS.leCAD.Y)
				yHi := math.Max(rootS.leCAD.Y, tipS.leCAD.Y)
				pw.sides[si] = preppedWingSideOML{
					sign:  sign,
					rootY: rootS.leCAD.Y,
					yLo:   yLo,
					yHi:   yHi,
					spanY: math.Max(yHi-yLo, 1e-4),
				}
			}
			cache.wings = append(cache.wings, pw)
		}
	}
	return cache
}

func sampleWingStationWithAirfoils(w model.WingSpec, eta, sideSign float64, afs []*airfoil.Section) wingStationSample {
	eta = clampFloat(eta, 0, 1)
	n := len(w.Sections)
	s0, sLast := w.Sections[0], w.Sections[n-1]
	y0 := finiteOr(s0.SpanY, 0)
	yEnd := finiteOr(sLast.SpanY, y0+1.0)
	spanTotal := math.Max(math.Abs(yEnd-y0), 1e-4)
	targetY := y0 + eta*spanTotal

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
			accY += ds * math.Cos(dih)
			accZ += ds * math.Sin(dih)
			break
		}
		accX += dy * math.Tan(clampFloat(finiteOr(a.SweepRad, 0), -1.35, 1.35))
		dih := finiteOr(a.Dihedral, 0)
		accY += dy * math.Cos(dih)
		accZ += dy * math.Sin(dih)
		prevY = yb
	}

	a := w.Sections[segIdx]
	b := w.Sections[segIdx+1]
	ca := math.Max(finiteOr(a.Chord, 0.5), 0.02)
	cb := math.Max(finiteOr(b.Chord, 0.3), 0.02)
	chord := ca + segT*(cb-ca)
	twist := finiteOr(w.Incidence, 0) + finiteOr(a.TwistRad, 0) + segT*(finiteOr(b.TwistRad, 0)-finiteOr(a.TwistRad, 0))
	sweepFrac := clampFloat(finiteOr(a.SweepFrac, 0), 0, 1)
	if sweepFrac > 0 {
		rootC := math.Max(finiteOr(s0.Chord, chord), 0.02)
		accX += sweepFrac * (rootC - chord)
	}
	var sec *airfoil.Section
	if segIdx < len(afs) {
		sec = afs[segIdx]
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
	}
}

func evaluateItemOMLMarginCached(cache *omlEnvelopeCache, inst itemInstance) (float64, math3d.Vec3) {
	var pts [9]math3d.Vec3
	pts[0] = inst.center
	copy(pts[1:], inst.corners[:])

	worstMargin := math.Inf(1)
	worstPt := inst.center
	for _, pt := range pts {
		bestForPt := math.Inf(-1)
		for i := range cache.fuselages {
			f := &cache.fuselages[i]
			w, h, cz, secOY := interpFuselageSection(f.secs, pt.X-f.ox)
			rx := math.Max(0.5*w-f.wallM, 1e-4)
			ry := math.Max(0.5*h-f.wallM, 1e-4)
			axialMargin := math.Min(pt.X-f.x0, f.x1-pt.X)
			dy := pt.Y - (f.oy + secOY)
			dz := pt.Z - (f.oz + cz)
			normR := math.Sqrt((dy*dy)/(rx*rx) + (dz*dz)/(ry*ry))
			radialMargin := (1.0 - normR) * math.Min(rx, ry)
			var margin float64
			if axialMargin < 0 && radialMargin < 0 {
				margin = -math.Sqrt(axialMargin*axialMargin + radialMargin*radialMargin)
			} else {
				margin = math.Min(axialMargin, radialMargin)
			}
			if margin > bestForPt {
				bestForPt = margin
			}
		}
		for i := range cache.wings {
			pw := &cache.wings[i]
			for si := 0; si < pw.nSides; si++ {
				sd := pw.sides[si]
				spanMargin := math.Min(pt.Y-sd.yLo, sd.yHi-pt.Y)
				eta := clampFloat(math.Abs(pt.Y-sd.rootY)/sd.spanY, 0, 1)
				st := sampleWingStationWithAirfoils(pw.spec, eta, sd.sign, pw.airfoils)
				xMargin := math.Min(pt.X-st.leCAD.X, (st.leCAD.X+st.chord)-pt.X)
				cFrac := clampFloat((pt.X-st.leCAD.X)/math.Max(st.chord, 1e-4), 0, 1)
				yc, t := st.sec.CamberAt(cFrac)
				halfZ := math.Max(0.5*t*st.chord-pw.skinM, 1e-4)
				zCenter := st.leCAD.Z + yc*st.chord
				zMargin := halfZ - math.Abs(pt.Z-zCenter)
				mSide := math.Min(spanMargin, math.Min(xMargin, zMargin))
				if mSide > bestForPt {
					bestForPt = mSide
				}
			}
		}
		if bestForPt < worstMargin {
			worstMargin = bestForPt
			worstPt = pt
		}
	}
	if math.IsInf(worstMargin, 1) || math.IsInf(worstMargin, -1) {
		return 0, inst.center
	}
	return worstMargin, worstPt
}

// evaluateItemOMLMargin evaluates all 8 OBB corners and the center of inst
// against all fuselage and wing OML envelopes, returning the worst (minimum)
// signed wall margin in meters and its 3D CAD location.
func evaluateItemOMLMargin(m *model.AircraftModel, inst itemInstance) (float64, math3d.Vec3) {
	pts := make([]math3d.Vec3, 0, 9)
	pts = append(pts, inst.center)
	pts = append(pts, inst.corners[:]...)

	worstMargin := math.Inf(1)
	worstPt := inst.center
	for _, pt := range pts {
		bestForPt := math.Inf(-1)
		for _, f := range m.Geometry.Fuselages {
			if margin := pointFuselageOMLMargin(f, pt); margin > bestForPt {
				bestForPt = margin
			}
		}
		for _, w := range m.Geometry.Wings {
			if margin := pointWingOMLMargin(w, pt); margin > bestForPt {
				bestForPt = margin
			}
		}
		if bestForPt < worstMargin {
			worstMargin = bestForPt
			worstPt = pt
		}
	}
	if math.IsInf(worstMargin, 1) || math.IsInf(worstMargin, -1) {
		return 0, inst.center
	}
	return worstMargin, worstPt
}

func pointFuselageOMLMargin(f model.FuselageSpec, pt math3d.Vec3) float64 {
	if len(f.Sections) < 2 {
		return math.Inf(-1)
	}
	secs := make([]model.FuselageSection, len(f.Sections))
	copy(secs, f.Sections)
	sort.SliceStable(secs, func(i, j int) bool {
		return finiteOr(secs[i].StationX, 0) < finiteOr(secs[j].StationX, 0)
	})
	ox := finiteOr(f.OriginCAD.X, 0)
	oy := finiteOr(f.OriginCAD.Y, 0)
	oz := finiteOr(f.OriginCAD.Z, 0)
	x0 := ox + finiteOr(secs[0].StationX, 0)
	x1 := ox + finiteOr(secs[len(secs)-1].StationX, 0)

	localX := pt.X - ox
	w, h, cz, secOY := interpFuselageSection(secs, localX)
	// Subtract skin wall thickness if specified.
	wallM := f.EffectiveWallThicknessMM() / 1000.0
	rx := math.Max(0.5*w-wallM, 1e-4)
	ry := math.Max(0.5*h-wallM, 1e-4)

	axialMargin := math.Min(pt.X-x0, x1-pt.X)
	dy := pt.Y - (oy + secOY)
	dz := pt.Z - (oz + cz)

	// Elliptical radial distance margin: positive inside, negative outside.
	normR := math.Sqrt((dy*dy)/(rx*rx) + (dz*dz)/(ry*ry))
	rRef := math.Min(rx, ry)
	radialMargin := (1.0 - normR) * rRef

	if axialMargin < 0 && radialMargin < 0 {
		return -math.Sqrt(axialMargin*axialMargin + radialMargin*radialMargin)
	}
	return math.Min(axialMargin, radialMargin)
}

func pointWingOMLMargin(w model.WingSpec, pt math3d.Vec3) float64 {
	if len(w.Sections) < 2 {
		return math.Inf(-1)
	}
	secCache := buildWingSectionCache(w)
	sides := [2]float64{1.0, -1.0}
	nSides := 1
	if w.Symmetric {
		nSides = 2
	}
	best := math.Inf(-1)
	skinM := w.EffectiveSkinThicknessMM() / 1000.0
	for si := 0; si < nSides; si++ {
		sign := sides[si]
		rootS := sampleWingStation(w, 0, sign, secCache)
		tipS := sampleWingStation(w, 1, sign, secCache)
		yLo := math.Min(rootS.leCAD.Y, tipS.leCAD.Y)
		yHi := math.Max(rootS.leCAD.Y, tipS.leCAD.Y)
		spanY := math.Max(yHi-yLo, 1e-4)
		spanMargin := math.Min(pt.Y-yLo, yHi-pt.Y)
		eta := clampFloat(math.Abs(pt.Y-rootS.leCAD.Y)/spanY, 0, 1)
		st := sampleWingStation(w, eta, sign, secCache)
		xMargin := math.Min(pt.X-st.leCAD.X, (st.leCAD.X+st.chord)-pt.X)
		cFrac := clampFloat((pt.X-st.leCAD.X)/math.Max(st.chord, 1e-4), 0, 1)
		yc, t := st.sec.CamberAt(cFrac)
		halfZ := math.Max(0.5*t*st.chord-skinM, 1e-4)
		zCenter := st.leCAD.Z + yc*st.chord
		zMargin := halfZ - math.Abs(pt.Z-zCenter)
		mSide := math.Min(spanMargin, math.Min(xMargin, zMargin))
		if mSide > best {
			best = mSide
		}
	}
	return best
}
