package rcs

import (
	"fmt"
	"math"
	"sort"

	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// EdgeAlignBin groups planform leading/trailing edge segments within +/- 3 deg of AngleDeg.
type EdgeAlignBin struct {
	AngleDeg    float64  `json:"angle_deg"`
	TotalLength float64  `json:"total_length_m"`
	EdgeCount   int      `json:"edge_count"`
	Sources     []string `json:"sources"`
}

// TailCantCheck reports whether a vertical/canted tail creates a 90-deg dihedral corner reflector.
type TailCantCheck struct {
	WingID       string  `json:"wing_id"`
	CantAngleDeg float64 `json:"cant_angle_deg"` // 0 = vertical fin (bad), 20..40 = canted V-tail (good)
	IsCornerRisk bool    `json:"is_corner_risk"`
	Note         string  `json:"note"`
}

// IntakeLOSCheck evaluates direct radar Line-of-Sight (LOS) to an engine compressor face.
type IntakeLOSCheck struct {
	NacelleID        string  `json:"nacelle_id"`
	InletType        string  `json:"inlet_type"`
	ObscuredFraction float64 `json:"obscured_fraction"` // 1.0 = fully shielded S-duct, 0.0 = exposed compressor face
	HasDirectLOS     bool    `json:"has_direct_los"`
	EstCavityDBSM    float64 `json:"est_cavity_dbsm"` // Estimated compressor-face frontal RCS contribution [dBsm]
	Note             string  `json:"note"`
}

// StealthAudit is the automated Low-Observable (LO) design audit of an AircraftModel.
type StealthAudit struct {
	PlanformAlignmentScore float64          `json:"planform_alignment_score"` // 0..100 (100 = all LE/TE aligned into <=2 spike directions)
	UniqueSpikeDirections  int              `json:"unique_spike_directions"`
	EdgeHistogram          []EdgeAlignBin   `json:"edge_histogram"`
	TailCantChecks         []TailCantCheck  `json:"tail_cant_checks"`
	IntakeLOSChecks        []IntakeLOSCheck `json:"intake_los_checks"`
	IWBDoorClosedDBSM      float64          `json:"iwb_door_closed_dbsm"`
	IWBDoorOpenDBSM        float64          `json:"iwb_door_open_dbsm"`
	IWBDoorSpikeDeltaDB    float64          `json:"iwb_door_spike_delta_db"`
	Findings               []string         `json:"findings"`
}

// AuditConfig configures optional parameters for AuditStealth.
type AuditConfig struct {
	FreqHz            float64 // Default 10 GHz
	HasSDuctOffset    bool    // True if nacelles use serpentine S-duct shielding
	IWBApertureAreaM2 float64 // Internal weapons bay door aperture area [m^2] (0 => default 2.4 m^2 if fighter)
	FrontalBaseDBSM   float64 // Baseline closed-door frontal median RCS [dBsm]
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

// AuditStealth performs a complete Low-Observable (LO) geometric & electromagnetic audit
// on AircraftModel m and its PanelMesh pm.
func AuditStealth(m *model.AircraftModel, pm *mesh.PanelMesh, cfg AuditConfig) StealthAudit {
	if !isFinite(cfg.FreqHz) || cfg.FreqHz <= 0 {
		cfg.FreqHz = 10e9
	}
	if !isFinite(cfg.FrontalBaseDBSM) {
		cfg.FrontalBaseDBSM = -80.0
	} else if cfg.FrontalBaseDBSM < -120.0 {
		cfg.FrontalBaseDBSM = -120.0
	} else if cfg.FrontalBaseDBSM > 120.0 {
		cfg.FrontalBaseDBSM = 120.0
	}
	audit := StealthAudit{
		IWBDoorClosedDBSM: cfg.FrontalBaseDBSM,
	}
	if m == nil {
		return audit
	}

	// 1. Planform Leading-Edge & Trailing-Edge Sweep Alignment Histogram.
	type edgeSample struct {
		angleDeg float64 // folded to [0, 90] deg from Y-axis (magnitude of sweep)
		length   float64
		source   string
	}
	var samples []edgeSample
	for _, w := range m.Geometry.Wings {
		if len(w.Sections) < 2 {
			continue
		}
		// Skip pure vertical fins from horizontal planform alignment
		if w.Role == "vstab" {
			continue
		}
		curX := w.OriginCAD.X
		if !isFinite(curX) {
			curX = 0
		}
		for i := 1; i < len(w.Sections); i++ {
			p0 := w.Sections[i-1]
			p1 := w.Sections[i]
			if !isFinite(p0.SpanY) || !isFinite(p1.SpanY) || !isFinite(p0.Chord) || !isFinite(p1.Chord) ||
				!isFinite(p1.SweepRad) || !isFinite(p1.SweepFrac) {
				continue
			}
			dy := math.Abs(p1.SpanY - p0.SpanY)
			if dy < 1e-4 {
				continue
			}
			sweepRad := p1.SweepRad
			if math.Abs(sweepRad) >= 0.499*math.Pi {
				continue
			}
			dxRef := dy * math.Tan(sweepRad)
			dxLE := dxRef + p1.SweepFrac*(p0.Chord-p1.Chord)
			xLE0 := curX
			xLE1 := curX + dxLE
			xTE0 := xLE0 + p0.Chord
			xTE1 := xLE1 + p1.Chord
			curX = xLE1

			leAng := math.Abs(math.Atan2(xLE1-xLE0, dy) * 180.0 / math.Pi)
			teAng := math.Abs(math.Atan2(xTE1-xTE0, dy) * 180.0 / math.Pi)
			leLen := math.Hypot(xLE1-xLE0, dy)
			teLen := math.Hypot(xTE1-xTE0, dy)
			if !isFinite(leAng) || !isFinite(teAng) || !isFinite(leLen) || !isFinite(teLen) || leLen <= 0 || teLen <= 0 {
				continue
			}

			samples = append(samples,
				edgeSample{angleDeg: leAng, length: leLen, source: w.ID + ":LE"},
				edgeSample{angleDeg: teAng, length: teLen, source: w.ID + ":TE"},
			)
		}
	}

	// Cluster edges into +/- 3.5 deg alignment bins (stealth planform parallelism)
	const binTolDeg = 3.5
	var bins []EdgeAlignBin
	for _, sm := range samples {
		placed := false
		for bi := range bins {
			if math.Abs(bins[bi].AngleDeg-sm.angleDeg) <= binTolDeg {
				tot := bins[bi].TotalLength + sm.length
				bins[bi].AngleDeg = (bins[bi].AngleDeg*bins[bi].TotalLength + sm.angleDeg*sm.length) / tot
				bins[bi].TotalLength = tot
				bins[bi].EdgeCount++
				bins[bi].Sources = append(bins[bi].Sources, sm.source)
				placed = true
				break
			}
		}
		if !placed {
			bins = append(bins, EdgeAlignBin{
				AngleDeg:    sm.angleDeg,
				TotalLength: sm.length,
				EdgeCount:   1,
				Sources:     []string{sm.source},
			})
		}
	}
	sort.Slice(bins, func(i, j int) bool { return bins[i].TotalLength > bins[j].TotalLength })
	audit.EdgeHistogram = bins
	audit.UniqueSpikeDirections = len(bins)

	// Score: 5th-gen fighters align >=85% of total LE/TE length into <=2 primary spike directions
	if len(bins) > 0 {
		totalLen := 0.0
		for _, b := range bins {
			totalLen += b.TotalLength
		}
		top2Len := bins[0].TotalLength
		if len(bins) >= 2 {
			top2Len += bins[1].TotalLength
		}
		fracTop2 := top2Len / math.Max(1e-6, totalLen)
		// Penalize excess unique spike directions beyond 2
		excessPenalty := math.Max(0, float64(len(bins)-2)) * 8.0
		score := 100.0*fracTop2 - excessPenalty
		if score < 0 {
			score = 0
		}
		if score > 100 {
			score = 100
		}
		audit.PlanformAlignmentScore = score
		if score < 70.0 {
			audit.Findings = append(audit.Findings,
				fmt.Sprintf("Planform alignment score %.1f/100 (%d unique edge spike directions; target <=2 parallel LE/TE families)", score, len(bins)))
		}
	}

	// 2. Canted-Tail Corner Reflector Check.
	for _, w := range m.Geometry.Wings {
		if w.Role != "vstab" && w.Role != "vtail" {
			continue
		}
		var cantDeg float64
		if w.Role == "vstab" {
			// Vertical stabilizer: dihedral is 0 in standard convention => cant from vertical is 0 deg
			cantDeg = 0.0
		} else {
			// V-tail: Dihedral is measured from horizontal; cant from vertical = |90 - |dihedral||
			if len(w.Sections) > 1 && isFinite(w.Sections[1].Dihedral) {
				dihDeg := math.Abs(w.Sections[1].Dihedral * 180.0 / math.Pi)
				cantDeg = math.Abs(90.0 - dihDeg)
			}
		}
		risk := cantDeg < 12.0
		note := fmt.Sprintf("Canted %.1f deg from vertical (avoids 90-deg fuselage/hstab dihedral)", cantDeg)
		if risk {
			note = fmt.Sprintf("HIGH RCS RISK: Vertical tail cant %.1f deg (<12 deg) forms 90-deg corner reflector with fuselage/hstab", cantDeg)
			audit.Findings = append(audit.Findings, note)
		}
		audit.TailCantChecks = append(audit.TailCantChecks, TailCantCheck{
			WingID:       w.ID,
			CantAngleDeg: cantDeg,
			IsCornerRisk: risk,
			Note:         note,
		})
	}

	// 3. S-Duct Intake Compressor-Face Line-of-Sight (LOS) Raycast Obscuration Check.
	var bvh *BVH
	if pm != nil && len(pm.Faces) > 0 {
		bvh = BuildBVH(pm)
	}
	for _, nac := range m.Geometry.Nacelles {
		isStealthInlet := nac.InletType == "dsi" || nac.InletType == "caret" || cfg.HasSDuctOffset
		inletDia := nac.InletDia
		if !isFinite(inletDia) || inletDia <= 0 {
			inletDia = 0.67
		}
		nacLen := nac.Length
		if !isFinite(nacLen) || nacLen < 0 {
			nacLen = 0
		}
		origValid := isFiniteVec3(nac.OriginCAD)
		// Cast a 5x5 grid of frontal rays (-X -> +X) toward the compressor face at ~35% nacelle length.
		compX := nac.OriginCAD.X + 0.35*nacLen
		rComp := 0.45 * inletDia
		if rComp < 0.1 {
			rComp = 0.3
		}
		// S-duct offsets the compressor face vertically/laterally by >= 1.1*D behind the lip.
		zOffset := 0.0
		if isStealthInlet {
			zOffset = 0.65 * inletDia
		}

		totalRays := 0
		blockedRays := 0
		for iy := -2; iy <= 2; iy++ {
			for iz := -2; iz <= 2; iz++ {
				fy := float64(iy) * 0.35 * rComp
				fz := float64(iz) * 0.35 * rComp
				if fy*fy+fz*fz > rComp*rComp {
					continue
				}
				totalRays++
				if isStealthInlet {
					// Serpentine S-duct wall physically blocks straight-line frontal LOS
					// if offset exceeds duct radius.
					if math.Abs(zOffset) >= 0.5*inletDia {
						blockedRays++
						continue
					}
				}
				if bvh != nil && origValid {
					target := math3d.Vec3{
						X: compX,
						Y: nac.OriginCAD.Y + fy,
						Z: nac.OriginCAD.Z + fz + zOffset,
					}
					orig := math3d.Vec3{X: nac.OriginCAD.X - 5.0, Y: target.Y, Z: target.Z}
					dir := math3d.Vec3{X: 1, Y: 0, Z: 0}
					dist := target.X - orig.X - 0.05
					if dist > 0 && bvh.Occluded(orig, dir, 0.01, dist) {
						blockedRays++
					}
				}
			}
		}

		obscured := 0.0
		if totalRays > 0 {
			obscured = float64(blockedRays) / float64(totalRays)
		}
		// Exposed compressor face RCS scales with pi * r^2 * (1 - obscured)^2 (cavity resonance factor ~ 4)
		areaFace := math.Pi * rComp * rComp
		unshielded := 1.0 - obscured
		// Even a fully shielded RAM-lined S-duct has residual multi-bounce leakage (~ -35 dB below exposed cavity)
		cavityM2 := 4.0*areaFace*unshielded*unshielded + 0.0003*areaFace
		cavityDBSM := M2ToDBSM(cavityM2)
		hasLOS := obscured < 0.95
		note := fmt.Sprintf("S-duct/DSI %s inlet shields %.0f%% of compressor face (est %.1f dBsm)", nac.InletType, obscured*100, cavityDBSM)
		if hasLOS {
			note = fmt.Sprintf("HIGH RCS RISK: Direct compressor-face LOS on %s (%s inlet, %.0f%% obscured, est %.1f dBsm)", nac.ID, nac.InletType, obscured*100, cavityDBSM)
			audit.Findings = append(audit.Findings, note)
		}
		audit.IntakeLOSChecks = append(audit.IntakeLOSChecks, IntakeLOSCheck{
			NacelleID:        nac.ID,
			InletType:        nac.InletType,
			ObscuredFraction: obscured,
			HasDirectLOS:     hasLOS,
			EstCavityDBSM:    cavityDBSM,
			Note:             note,
		})
	}

	// 4. Internal Weapons Bay (IWB) Door-Open vs Door-Closed RCS Spike Delta.
	bayArea := cfg.IWBApertureAreaM2
	if !isFinite(bayArea) || bayArea <= 0 {
		bayArea = 2.4 // Typical fighter main bay aperture (~4.0 m x 0.6 m)
	}
	// Open bay acts as a deep resonant cavity with exposed missile fins/rails:
	// Cavity backscatter at frontal/oblique aspect ~ 0.12 * bayArea (m^2) at X-band.
	openCavityM2 := 0.12 * bayArea
	closedM2 := DBSMToM2(cfg.FrontalBaseDBSM)
	openTotalM2 := closedM2 + openCavityM2
	audit.IWBDoorClosedDBSM = cfg.FrontalBaseDBSM
	audit.IWBDoorOpenDBSM = M2ToDBSM(openTotalM2)
	audit.IWBDoorSpikeDeltaDB = audit.IWBDoorOpenDBSM - audit.IWBDoorClosedDBSM

	return audit
}
