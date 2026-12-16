package l2

import (
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

// ControlMixCommand specifies pilot/autopilot axis commands for VLM control mixing (#82).
type ControlMixCommand struct {
	PitchRad       float64 // + TE down (elevator / elevon pitch / ruddervator pitch)
	RollRad        float64 // + right TE down, left TE up (aileron / elevon roll)
	YawRad         float64 // + TE left (rudder / ruddervator yaw / split drag-rudder)
	FlapRad        float64 // + TE down
	SlatRad        float64 // + LE down
	CanardRad      float64 // + TE down
	CrowFrac       float64 // [0, 1] butterfly: flaps down + outboard ailerons symmetrically up
	SplitRudderRad float64 // >= 0 symmetric split drag-rudder / speedbrake bias [rad]
	MaxDeflRad     float64 // Optional deflection clamp [rad] (default 30 deg if <= 0)
}

// ControlMixConfig records which aerodynamic control surfaces exist on a VLMMesh.
type ControlMixConfig struct {
	HasElevator     bool
	HasAileron      bool
	HasRudder       bool
	HasFlap         bool
	HasSlat         bool
	HasCanard       bool
	HasElevons      bool // SlotLeftElevon / SlotRightElevon
	HasRuddervators bool // SlotAux0 (left V-tail) / SlotAux1 (right V-tail)
	HasSplitRudder  bool // SlotLeftSpoiler / SlotRightSpoiler
}

// MixedControlDerivatives reports virtual pitch/roll/yaw control authority for mixed surfaces (#82).
type MixedControlDerivatives struct {
	HasElevons         bool    `json:"has_elevons"`
	ElevonCLPitch      float64 `json:"elevon_cl_pitch"`
	ElevonCmPitch      float64 `json:"elevon_cm_pitch"`
	ElevonClRoll       float64 `json:"elevon_cl_roll"`
	ElevonCnRoll       float64 `json:"elevon_cn_roll"`
	HasRuddervators    bool    `json:"has_ruddervators"`
	RuddervatorCLPitch float64 `json:"ruddervator_cl_pitch"`
	RuddervatorCmPitch float64 `json:"ruddervator_cm_pitch"`
	RuddervatorCYYaw   float64 `json:"ruddervator_cy_yaw"`
	RuddervatorCnYaw   float64 `json:"ruddervator_cn_yaw"`
	HasSplitRudder     bool    `json:"has_split_rudder"`
	SplitRudderCDDelta float64 `json:"split_rudder_cd_delta"` // Per-radian max-deflection drag increment
	SplitRudderCnYaw   float64 `json:"split_rudder_cn_yaw"`   // Effective yaw authority per rad (Cn_dr < 0)
	HasCrow            bool    `json:"has_crow"`
	CrowCDDelta        float64 `json:"crow_cd_delta"` // Full crow (1.0) drag increment
	CrowCLDelta        float64 `json:"crow_cl_delta"` // Full crow (1.0) lift delta
	CrowCmDelta        float64 `json:"crow_cm_delta"` // Full crow (1.0) pitch moment delta
}

// DetectControlMixConfig inspects a VLMMesh to determine which control slots are active.
func DetectControlMixConfig(mesh *aero.VLMMesh) ControlMixConfig {
	var cfg ControlMixConfig
	if mesh == nil {
		return cfg
	}
	for _, p := range mesh.Panels {
		switch model.ControlSlot(p.ControlSlot) {
		case model.SlotElevator:
			cfg.HasElevator = true
		case model.SlotAileron:
			cfg.HasAileron = true
		case model.SlotRudder:
			cfg.HasRudder = true
		case model.SlotFlap:
			cfg.HasFlap = true
		case model.SlotSlat:
			cfg.HasSlat = true
		case model.SlotCanard:
			cfg.HasCanard = true
		case model.SlotLeftElevon, model.SlotRightElevon:
			cfg.HasElevons = true
		case model.SlotAux0, model.SlotAux1:
			cfg.HasRuddervators = true
		case model.SlotLeftSpoiler, model.SlotRightSpoiler:
			cfg.HasSplitRudder = true
		}
	}
	return cfg
}

func finiteClamp(v, lo, hi float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// MixControls maps pilot axis commands into per-slot VLM control deflections,
// supporting Elevons (pitch + roll), Ruddervators (pitch + yaw), Split Drag-Rudders, and Crow.
func MixControls(cfg ControlMixConfig, cmd ControlMixCommand) [model.NumControlSlots]float64 {
	var out [model.NumControlSlots]float64
	maxDefl := cmd.MaxDeflRad
	if math.IsNaN(maxDefl) || math.IsInf(maxDefl, 0) || maxDefl <= 0 {
		maxDefl = 30.0 * math.Pi / 180.0
	}
	pitch := finiteClamp(cmd.PitchRad, -maxDefl, maxDefl)
	roll := finiteClamp(cmd.RollRad, -maxDefl, maxDefl)
	yaw := finiteClamp(cmd.YawRad, -maxDefl, maxDefl)
	flap := finiteClamp(cmd.FlapRad, -maxDefl, maxDefl)
	slat := finiteClamp(cmd.SlatRad, 0, maxDefl)
	canard := finiteClamp(cmd.CanardRad, -maxDefl, maxDefl)
	crow := finiteClamp(cmd.CrowFrac, 0, 1)
	splitBase := finiteClamp(cmd.SplitRudderRad, 0, maxDefl)

	if cfg.HasElevator {
		out[model.SlotElevator] = pitch
	}
	if cfg.HasAileron {
		out[model.SlotAileron] = roll
	}
	if cfg.HasRudder {
		out[model.SlotRudder] = yaw
	}
	if cfg.HasCanard {
		out[model.SlotCanard] = canard
	}
	if cfg.HasFlap {
		out[model.SlotFlap] = finiteClamp(flap+crow*(30.0*math.Pi/180.0), -maxDefl, 45.0*math.Pi/180.0)
	}
	if cfg.HasSlat {
		out[model.SlotSlat] = slat
	}
	if cfg.HasElevons {
		// +Pitch = both TE down; +Roll = right TE down / left TE up (Cl_da < 0).
		out[model.SlotLeftElevon] = finiteClamp(pitch-roll, -maxDefl, maxDefl)
		out[model.SlotRightElevon] = finiteClamp(pitch+roll, -maxDefl, maxDefl)
	}
	if cfg.HasRuddervators {
		// V-tail: +Pitch = both TE down; +Yaw = left TE down / right TE up -> tail +Y -> nose left (Cn_dr < 0).
		out[model.SlotAux0] = finiteClamp(pitch+yaw, -maxDefl, maxDefl)
		out[model.SlotAux1] = finiteClamp(pitch-yaw, -maxDefl, maxDefl)
	}
	if cfg.HasSplitRudder {
		// +Yaw = nose left -> deploy left split drag-rudder; -Yaw = deploy right split drag-rudder.
		left := splitBase
		right := splitBase
		if yaw > 0 {
			left += yaw
		} else if yaw < 0 {
			right += -yaw
		}
		out[model.SlotLeftSpoiler] = finiteClamp(left, 0, maxDefl)
		out[model.SlotRightSpoiler] = finiteClamp(right, 0, maxDefl)
	}
	return out
}

// SplitRudderAndCrowDeltas computes non-potential aerodynamic deltas (drag, yaw, lift, pitch)
// from split drag-rudders (SlotLeftSpoiler / SlotRightSpoiler) and crow braking (butterfly).
func SplitRudderAndCrowDeltas(mesh *aero.VLMMesh, ctrls [model.NumControlSlots]float64, crowFrac float64) (deltaCD, deltaCn, deltaCL, deltaCm float64) {
	if mesh == nil || mesh.Ref.SRef <= 1e-6 {
		return 0, 0, 0, 0
	}
	sRef := mesh.Ref.SRef
	bRef := math.Max(1e-3, mesh.Ref.BRef)
	cRef := math.Max(1e-3, mesh.Ref.CRef)
	mrcX := mesh.Ref.MRCCAD.X

	var areaL, yL, areaR, yR float64
	var areaAil, xAil, areaFlap float64
	for _, p := range mesh.Panels {
		yMid := 0.5 * (p.BoundA.Y + p.BoundB.Y)
		xMid := 0.5 * (p.BoundA.X + p.BoundB.X)
		switch model.ControlSlot(p.ControlSlot) {
		case model.SlotLeftSpoiler:
			areaL += p.Area
			yL += math.Abs(yMid) * p.Area
		case model.SlotRightSpoiler:
			areaR += p.Area
			yR += math.Abs(yMid) * p.Area
		case model.SlotAileron:
			areaAil += p.Area
			xAil += (xMid - mrcX) * p.Area
		case model.SlotFlap:
			areaFlap += p.Area
		}
	}

	// Split drag-rudder: Hoerner flat-plate clam-shell drag delta Cd_local ~= 1.15 * sin^2(delta).
	dL := finiteClamp(ctrls[model.SlotLeftSpoiler], 0, 1.2)
	dR := finiteClamp(ctrls[model.SlotRightSpoiler], 0, 1.2)
	if areaL > 1e-6 && dL > 1e-6 {
		s := math.Sin(dL)
		cdL := 1.15 * (areaL / sRef) * s * s
		deltaCD += cdL
		armL := yL / areaL
		deltaCn -= cdL * armL / bRef // Left drag pulls nose left (Cn < 0)
	}
	if areaR > 1e-6 && dR > 1e-6 {
		s := math.Sin(dR)
		cdR := 1.15 * (areaR / sRef) * s * s
		deltaCD += cdR
		armR := yR / areaR
		deltaCn += cdR * armR / bRef // Right drag pulls nose right (Cn > 0)
	}

	// Crow (butterfly): flaps down + outboard ailerons symmetrically up.
	crow := finiteClamp(crowFrac, 0, 1)
	if crow > 1e-6 && (areaAil > 1e-6 || areaFlap > 1e-6) {
		effArea := areaAil + areaFlap
		deltaCD += 0.35 * crow * crow * (effArea / sRef)
		if areaAil > 1e-6 {
			// Outboard ailerons reflexed upward reduce tip lift and add pitch compensation.
			dCLAil := -0.85 * crow * (areaAil / sRef)
			deltaCL += dCLAil
			armX := xAil / areaAil
			deltaCm -= dCLAil * armX / cRef
		}
	}
	return deltaCD, deltaCn, deltaCL, deltaCm
}

// ComputeMixedControlDerivatives synthesizes combined pitch, roll, yaw, and crow
// derivatives from a solved VLM solution's per-slot derivatives.
func ComputeMixedControlDerivatives(sol *Solution, mesh *aero.VLMMesh) MixedControlDerivatives {
	var out MixedControlDerivatives
	if sol == nil || mesh == nil {
		return out
	}
	cfg := DetectControlMixConfig(mesh)
	d := sol.Derivs

	if cfg.HasElevons {
		out.HasElevons = true
		out.ElevonCLPitch = d.CLDelta[model.SlotLeftElevon] + d.CLDelta[model.SlotRightElevon]
		out.ElevonCmPitch = d.CmDelta[model.SlotLeftElevon] + d.CmDelta[model.SlotRightElevon]
		out.ElevonClRoll = d.ClDelta[model.SlotRightElevon] - d.ClDelta[model.SlotLeftElevon]
		out.ElevonCnRoll = d.CnDelta[model.SlotRightElevon] - d.CnDelta[model.SlotLeftElevon]
	}
	if cfg.HasRuddervators {
		out.HasRuddervators = true
		out.RuddervatorCLPitch = d.CLDelta[model.SlotAux0] + d.CLDelta[model.SlotAux1]
		out.RuddervatorCmPitch = d.CmDelta[model.SlotAux0] + d.CmDelta[model.SlotAux1]
		out.RuddervatorCYYaw = d.CYDelta[model.SlotAux0] - d.CYDelta[model.SlotAux1]
		out.RuddervatorCnYaw = d.CnDelta[model.SlotAux0] - d.CnDelta[model.SlotAux1]
	}
	if cfg.HasSplitRudder {
		out.HasSplitRudder = true
		const refDefl = 0.5 // 0.5 rad (~28.6 deg) secant authority
		var cYaw [model.NumControlSlots]float64
		cYaw[model.SlotLeftSpoiler] = refDefl
		dCD, dCn, _, _ := SplitRudderAndCrowDeltas(mesh, cYaw, 0)
		out.SplitRudderCDDelta = dCD / refDefl
		out.SplitRudderCnYaw = dCn / refDefl
	}
	if cfg.HasFlap && cfg.HasAileron {
		out.HasCrow = true
		var zeroCtrls [model.NumControlSlots]float64
		out.CrowCDDelta, _, out.CrowCLDelta, out.CrowCmDelta = SplitRudderAndCrowDeltas(mesh, zeroCtrls, 1.0)
	}
	return out
}
