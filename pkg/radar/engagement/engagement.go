// Package engagement implements Aperture's BVR First-Look / First-Shot &
// Survivability Analyzer:
//   - Configurable threat library (4th-gen fighter, 5th-gen LO fighter, S-400/Patriot-class SAM, AWACS VHF/S-band)
//   - Aspect-dependent detection-range advantage ratio (R_own / R_threat) and First-Look Delta [km]
//   - Self-screening ECM / jamming Burn-Through Range R_BT.
package engagement

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
	"sync"

	"github.com/NullPunktsystems/Aperture/pkg/radar/aesa"
	"github.com/NullPunktsystems/Aperture/pkg/radar/ir"
	"github.com/NullPunktsystems/Aperture/pkg/radar/rcs"
)

// ThreatSpec defines an adversary air or surface radar + RCS/IR threat profile.
type ThreatSpec struct {
	ID            string         `json:"id"`
	Name          string         `json:"name"`
	Category      string         `json:"category"` // "fighter_4g", "fighter_5g", "sam", "awacs"
	Radar         aesa.RadarSpec `json:"radar"`
	FrontalRCSM2  float64        `json:"frontal_rcs_m2"` // Threat's own frontal RCS [m^2]
	SideRCSM2     float64        `json:"side_rcs_m2"`
	BandScaleRCS  float64        `json:"band_scale_rcs"` // Ownship RCS multiplier at threat radar band (e.g. VHF Rayleigh/resonance > 1)
	HasIRST       bool           `json:"has_irst"`
	IRST          ir.IRSTSpec    `json:"irst"`
	WeaponRangeKm float64        `json:"weapon_range_km"` // Nominal BVR missile / SAM engagement envelope [km]
}

//go:embed data/threats.json
var threatsJSON []byte

var (
	threatsOnce   sync.Once
	cachedThreats []ThreatSpec
)

// DefaultThreatLibrary returns canonical modern military threats from data/threats.json.
func DefaultThreatLibrary() []ThreatSpec {
	threatsOnce.Do(func() {
		if err := json.Unmarshal(threatsJSON, &cachedThreats); err != nil {
			panic(fmt.Sprintf("engagement: invalid data/threats.json: %v", err))
		}
	})
	lib := make([]ThreatSpec, len(cachedThreats))
	copy(lib, cachedThreats)
	return lib
}

// ECMConfig describes ownship self-screening noise jammer parameters for burn-through analysis.
type ECMConfig struct {
	JammerERPWatts float64 `json:"jammer_erp_watts"` // Effective Radiated Power P_j * G_j [W] (e.g. 5000 W)
	JammerBWHz     float64 `json:"jammer_bw_hz"`     // Jamming noise bandwidth B_j [Hz] (e.g. 50 MHz)
	RadarBWHz      float64 `json:"radar_bw_hz"`      // Victim radar matched-filter bandwidth B_r [Hz] (e.g. 1 MHz)
	RequiredJSDB   float64 `json:"required_js_db"`   // Minimum J/S to deny lock (typically 0..3 dB)
}

// DefaultSelfScreenECM returns a typical fighter DRFM self-screening jammer configuration.
func DefaultSelfScreenECM() ECMConfig {
	return ECMConfig{
		JammerERPWatts: 4000.0,
		JammerBWHz:     40e6,
		RadarBWHz:      1e6,
		RequiredJSDB:   3.0,
	}
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

// BurnThroughRangeM computes the self-screening jamming burn-through range R_BT [m]
// where a threat radar's target echo S overcomes ownship jammer noise J:
//
//	R_BT = sqrt( (P_avg * G_t * sigma * B_j) / (4 * pi * ERP_j * B_r * L_radar * (S/J)_req) )
func BurnThroughRangeM(threat aesa.RadarSpec, ownRCSM2 float64, ecm ECMConfig) float64 {
	if !isFinite(ownRCSM2) || ownRCSM2 <= 0 ||
		!isFinite(ecm.JammerERPWatts) || ecm.JammerERPWatts <= 0 ||
		!isFinite(ecm.JammerBWHz) || ecm.JammerBWHz <= 0 ||
		!isFinite(ecm.RadarBWHz) || ecm.RadarBWHz <= 0 {
		return 0
	}
	d := threat.Derive()
	gTx := math.Pow(10.0, d.GainTxDB/10.0)
	sysLossDB := threat.SystemLossDB
	if !isFinite(sysLossDB) {
		sysLossDB = 0
	} else if sysLossDB < -20 {
		sysLossDB = -20
	} else if sysLossDB > 100 {
		sysLossDB = 100
	}
	lSys := math.Pow(10.0, sysLossDB/10.0)
	reqJSDB := ecm.RequiredJSDB
	if !isFinite(reqJSDB) {
		reqJSDB = 0
	} else if reqJSDB < -60 {
		reqJSDB = -60
	} else if reqJSDB > 60 {
		reqJSDB = 60
	}
	sjReq := math.Pow(10.0, -reqJSDB/10.0) // S/J threshold
	if !isFinite(sjReq) || sjReq <= 0 {
		sjReq = 1.0
	}
	num := d.AvgPowerW * gTx * ownRCSM2 * ecm.JammerBWHz
	den := 4.0 * math.Pi * ecm.JammerERPWatts * ecm.RadarBWHz * lSys * sjReq
	if !isFinite(num) || !isFinite(den) || den <= 0 || num <= 0 {
		return 0
	}
	res := math.Sqrt(num / den)
	if !isFinite(res) {
		return 0
	}
	return res
}

// DuelResult summarizes a BVR First-Look / First-Shot engagement against one ThreatSpec.
type DuelResult struct {
	ThreatID            string  `json:"threat_id"`
	ThreatName          string  `json:"threat_name"`
	Category            string  `json:"category"`
	OwnDetectThreatKm   float64 `json:"own_detect_threat_km"` // Range ownship AESA detects threat [km]
	ThreatDetectOwnKm   float64 `json:"threat_detect_own_km"` // Range threat radar detects ownship [km]
	ThreatIRSTOwnKm     float64 `json:"threat_irst_own_km"`   // Range threat IRST detects ownship nose-on [km]
	ThreatEffectiveKm   float64 `json:"threat_effective_km"`  // max(ThreatRadar, ThreatIRST) [km]
	FirstLookDeltaKm    float64 `json:"first_look_delta_km"`  // OwnDetect - ThreatEffective [km] (>0 = ownship first-look!)
	AdvantageRatio      float64 `json:"advantage_ratio"`      // OwnDetect / ThreatEffective
	OwnFirstLook        bool    `json:"own_first_look"`
	OwnFirstShot        bool    `json:"own_first_shot"`         // True if OwnFirstLook && OwnDetect > ThreatEffective + 15 km
	ECMBurnThroughKm    float64 `json:"ecm_burn_through_km"`    // Threat burn-through range under ownship self-screen ECM [km]
	OwnRWRInterceptedKm float64 `json:"own_rwr_intercepted_km"` // Range threat RWR intercepts ownship AESA emissions [km]
}

// EvaluateEngagement runs BVR First-Look / First-Shot & Survivability analysis for
// ownship (AESA + 360-deg RCS sweep + IR report + ECM) against all provided threats.
func EvaluateEngagement(
	ownRadar aesa.RadarSpec,
	ownRCS *rcs.SweepResult,
	ownIR *ir.SignatureReport,
	ecm ECMConfig,
	altM float64,
	threats []ThreatSpec,
) []DuelResult {
	if len(threats) == 0 {
		threats = DefaultThreatLibrary()
	}
	if !isFinite(altM) {
		altM = 0
	}
	ownFrontalRCS := 1.0
	if ownRCS != nil && isFinite(ownRCS.Frontal.MedianM2) && ownRCS.Frontal.MedianM2 > 0 {
		ownFrontalRCS = ownRCS.Frontal.MedianM2
	}

	results := make([]DuelResult, 0, len(threats))
	for _, th := range threats {
		// 1. Ownship AESA detecting threat frontal RCS
		ownDet := ownRadar.DetectionRange(aesa.RangeCondition{
			TargetRCSM2: th.FrontalRCSM2,
			Mode:        aesa.ModeSearch,
			Swerling:    aesa.Swerling1,
			AltM:        altM,
		}).DetectionRangeM * 1e-3

		// 2. Threat radar detecting ownship frontal RCS (scaled for threat band)
		bandScale := th.BandScaleRCS
		if !isFinite(bandScale) || bandScale <= 0 {
			bandScale = 1.0
		}
		effOwnRCS := ownFrontalRCS * bandScale
		thDet := th.Radar.DetectionRange(aesa.RangeCondition{
			TargetRCSM2: effOwnRCS,
			Mode:        aesa.ModeSearch,
			Swerling:    aesa.Swerling1,
			AltM:        altM,
		}).DetectionRangeM * 1e-3

		// 3. Threat passive IRST detecting ownship nose-on
		thIRST := 0.0
		if th.HasIRST && ownIR != nil {
			thIRST = ir.SolveIRSTDetectionRange(ownIR.NoseOn.TotalIntWsr, altM, 0.3, th.IRST) * 1e-3
		}

		thEff := math.Max(thDet, thIRST)
		delta := ownDet - thEff
		ratio := 999.0
		if thEff > 0.01 {
			ratio = ownDet / thEff
		}
		if !isFinite(ratio) {
			ratio = 999.0
		}
		btKm := BurnThroughRangeM(th.Radar, effOwnRCS, ecm) * 1e-3
		rwrKm := ownRadar.RWRInterceptRangeM(-65.0, 0.0) * 1e-3

		results = append(results, DuelResult{
			ThreatID:            th.ID,
			ThreatName:          th.Name,
			Category:            th.Category,
			OwnDetectThreatKm:   ownDet,
			ThreatDetectOwnKm:   thDet,
			ThreatIRSTOwnKm:     thIRST,
			ThreatEffectiveKm:   thEff,
			FirstLookDeltaKm:    delta,
			AdvantageRatio:      ratio,
			OwnFirstLook:        delta > 0,
			OwnFirstShot:        delta > 15.0,
			ECMBurnThroughKm:    btKm,
			OwnRWRInterceptedKm: rwrKm,
		})
	}
	return results
}
