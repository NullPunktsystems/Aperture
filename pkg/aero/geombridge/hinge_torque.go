package geombridge

import (
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l2"
	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

const nmPerKgCm = 0.0980665 // 1 kgf*cm = 9.80665 N * 0.01 m

// ServoTorqueEstimate reports VLM aerodynamic hinge moments (Ch0/ChAlpha/ChDelta)
// converted into required actuator/servo torque in N*m and kg*cm at V_NE (#114).
type ServoTorqueEstimate struct {
	Slot            model.ControlSlot `json:"slot"`
	ControlID       string            `json:"control_id"`
	Name            string            `json:"name"`
	AreaM2          float64           `json:"area_m2"`
	MeanChordM      float64           `json:"mean_chord_m"`
	Ch0             float64           `json:"ch_0"`
	ChAlpha         float64           `json:"ch_alpha"`
	ChDelta         float64           `json:"ch_delta"`
	ChTotal         float64           `json:"ch_total"`
	EvalSpeedMS     float64           `json:"eval_speed_ms"`
	AlphaDeg        float64           `json:"alpha_deg"`
	MaxDeflDeg      float64           `json:"max_defl_deg"`
	DynamicPressPa  float64           `json:"dynamic_press_pa"`
	TorqueNm        float64           `json:"torque_nm"`
	TorqueKgCm      float64           `json:"torque_kg_cm"`
	RecommendedKgCm float64           `json:"recommended_kg_cm"`
}

// ControlSlotName returns a human-readable label for a ControlSlot.
func ControlSlotName(s model.ControlSlot) string {
	switch s {
	case model.SlotElevator:
		return "Elevator"
	case model.SlotAileron:
		return "Aileron"
	case model.SlotRudder:
		return "Rudder"
	case model.SlotFlap:
		return "Flap"
	case model.SlotSlat:
		return "Slat"
	case model.SlotSpeedbrake:
		return "Speedbrake"
	case model.SlotCanard:
		return "Canard"
	case model.SlotLeftElevon:
		return "Left Elevon"
	case model.SlotRightElevon:
		return "Right Elevon"
	case model.SlotLeftSpoiler:
		return "Left Split Rudder"
	case model.SlotRightSpoiler:
		return "Right Split Rudder"
	case model.SlotAux0:
		return "Left Ruddervator"
	case model.SlotAux1:
		return "Right Ruddervator"
	default:
		return "Control"
	}
}

// EstimateVNE estimates a reasonable never-exceed airspeed V_NE [m/s] from aircraft classification
// when the caller does not specify an explicit V_NE.
func EstimateVNE(m *model.AircraftModel, altM float64) float64 {
	if m == nil {
		return 80.0
	}
	st := atmo.DefaultISA().Sample(altM)
	switch strings.ToLower(strings.TrimSpace(m.Meta.Classification)) {
	case "uav", "rc", "drone":
		return 45.0
	case "glider", "sailplane":
		return 75.0
	case "ga", "utility", "trainer":
		return 85.0 // ~165 kt (C172 V_NE ~ 158 kt)
	case "airliner", "transport":
		return 0.86 * st.SpeedOfSound
	case "fighter", "supersonic", "interceptor":
		return 1.20 * st.SpeedOfSound
	default:
		if m.Ref.SRef > 0 && m.Ref.SRef < 2.0 {
			return 45.0
		}
		return 95.0
	}
}

// ComputeServoTorques converts VLM hinge-moment derivatives (Ch0, ChAlpha, ChDelta) into
// worst-case actuator hinge torque (N*m and kg*cm) at V_NE (#114).
func ComputeServoTorques(m *model.AircraftModel, aeroVLM *aero.VLMMesh, sol *l2.Solution, altM, vneMS, alphaRad float64) []ServoTorqueEstimate {
	if aeroVLM == nil || sol == nil || len(aeroVLM.Panels) == 0 {
		return nil
	}
	if !finiteFloat(altM) {
		altM = 0
	}
	if !finiteFloat(vneMS) || vneMS <= 0 {
		vneMS = EstimateVNE(m, altM)
	}
	if !finiteFloat(alphaRad) {
		alphaRad = 4.0 * math.Pi / 180.0
	}
	st := atmo.DefaultISA().Sample(altM)
	qNE := 0.5 * st.Rho * vneMS * vneMS

	var area [model.NumControlSlots]float64
	var chordArea [model.NumControlSlots]float64
	for _, p := range aeroVLM.Panels {
		if p.ControlSlot >= 0 && p.ControlSlot < model.NumControlSlots {
			s := p.ControlSlot
			area[s] += p.Area
			chordArea[s] += p.Chord * p.Area
		}
	}

	// Look up max deflection & ID from EffectiveControls if available.
	var ctrlID [model.NumControlSlots]string
	var maxDefl [model.NumControlSlots]float64
	if m != nil {
		for _, c := range EffectiveControls(m) {
			if c.Slot >= 0 && int(c.Slot) < model.NumControlSlots {
				if ctrlID[c.Slot] == "" {
					ctrlID[c.Slot] = c.ID
				}
				d := math.Max(math.Abs(c.MinDeflRad), math.Abs(c.MaxDeflRad))
				if d > maxDefl[c.Slot] {
					maxDefl[c.Slot] = d
				}
			}
		}
	}

	var out []ServoTorqueEstimate
	for s := 0; s < model.NumControlSlots; s++ {
		if area[s] <= 1e-6 {
			continue
		}
		cBar := chordArea[s] / area[s]
		if cBar <= 1e-6 {
			continue
		}
		defl := maxDefl[s]
		if defl <= 1e-4 {
			defl = 25.0 * math.Pi / 180.0
		}
		ch0 := sol.Derivs.Ch0[s]
		chA := sol.Derivs.ChAlpha[s]
		chD := sol.Derivs.ChDelta[s]
		if ch0 == 0 && chA == 0 && chD == 0 {
			ch0 = sol.HingeMoments[s]
		}
		chPos := ch0 + chA*alphaRad + chD*defl
		chNeg := ch0 + chA*alphaRad - chD*defl
		chWorst := chPos
		if math.Abs(chNeg) > math.Abs(chPos) {
			chWorst = chNeg
		}
		torqueNm := math.Abs(qNE * area[s] * cBar * chWorst)
		if !finiteFloat(torqueNm) {
			torqueNm = 0
		}
		torqueKgCm := torqueNm / nmPerKgCm

		id := ctrlID[s]
		if id == "" {
			id = strings.ToLower(strings.ReplaceAll(ControlSlotName(model.ControlSlot(s)), " ", "_"))
		}
		out = append(out, ServoTorqueEstimate{
			Slot:            model.ControlSlot(s),
			ControlID:       id,
			Name:            ControlSlotName(model.ControlSlot(s)),
			AreaM2:          area[s],
			MeanChordM:      cBar,
			Ch0:             ch0,
			ChAlpha:         chA,
			ChDelta:         chD,
			ChTotal:         chWorst,
			EvalSpeedMS:     vneMS,
			AlphaDeg:        alphaRad * 180.0 / math.Pi,
			MaxDeflDeg:      defl * 180.0 / math.Pi,
			DynamicPressPa:  qNE,
			TorqueNm:        torqueNm,
			TorqueKgCm:      torqueKgCm,
			RecommendedKgCm: 1.5 * torqueKgCm,
		})
	}
	return out
}
