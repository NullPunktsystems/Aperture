package mcp

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"

	"github.com/NullPunktsystems/Gongjang-core/pkg/controls"
	"github.com/NullPunktsystems/Gongjang-core/pkg/vehiclesim"
)

// vehicleSystemsRuntime owns a thread-safe headless VehiclePlant for the
// vehicle_systems_control MCP tool.
type vehicleSystemsRuntime struct {
	mu          sync.Mutex
	plant       *vehiclesim.VehiclePlant
	lastSnap    *vehiclesim.VehicleSnapshot
	genLOn      bool
	genROn      bool
	crossfeedOn bool
}

func newVehicleSystemsRuntime() *vehicleSystemsRuntime {
	r := &vehicleSystemsRuntime{
		plant:  vehiclesim.DefaultJetSystemsPlant(),
		genLOn: true,
		genROn: true,
	}
	if snap, err := r.plant.Step(0.05, vehiclesim.StandardAmbientEnv(), nil); err == nil {
		r.lastSnap = snap
	}
	return r
}

func (r *vehicleSystemsRuntime) applyAuxLocked() {
	if r.plant == nil {
		return
	}
	if r.plant.Fluid != nil {
		if v, ok := r.plant.Fluid.Valves["valve_crossfeed"]; ok {
			if r.crossfeedOn {
				v.OpenFraction = 1.0
			} else {
				v.OpenFraction = 0.0
			}
		}
	}
	if r.plant.Power != nil {
		if g, ok := r.plant.Power.Generators["gen_l"]; ok && !r.genLOn {
			g.Online = false
		}
		if g, ok := r.plant.Power.Generators["gen_r"]; ok && !r.genROn {
			g.Online = false
		}
	}
}

func (r *vehicleSystemsRuntime) postStepAuxLocked() {
	if r.plant == nil || r.plant.Power == nil {
		return
	}
	if !r.genLOn {
		if g, ok := r.plant.Power.Generators["gen_l"]; ok {
			g.Online = false
			g.Active = false
			g.CurrentA = 0
			g.PowerW = 0
		}
	}
	if !r.genROn {
		if g, ok := r.plant.Power.Generators["gen_r"]; ok {
			g.Online = false
			g.Active = false
			g.CurrentA = 0
			g.PowerW = 0
		}
	}
}

func (r *vehicleSystemsRuntime) stepLocked(dt float64) (*vehiclesim.VehicleSnapshot, error) {
	if r.plant == nil {
		r.plant = vehiclesim.DefaultJetSystemsPlant()
	}
	r.applyAuxLocked()
	snap, err := r.plant.Step(dt, vehiclesim.StandardAmbientEnv(), nil)
	if err != nil {
		return nil, err
	}
	r.postStepAuxLocked()
	r.lastSnap = snap
	return snap, nil
}

func (r *vehicleSystemsRuntime) formatStatusLocked(action, note string) map[string]any {
	snap := r.lastSnap
	if snap == nil {
		snap, _ = r.stepLocked(0.05)
	}

	buses := map[string]any{}
	batteries := map[string]any{}
	breakers := map[string]any{}
	if snap != nil && snap.Power != nil {
		for id, b := range snap.Power.Buses {
			buses[id] = map[string]any{
				"voltage_v":     math.Round(b.VoltageV*100) / 100,
				"energized":     b.Energized,
				"under_voltage": b.UnderVoltage,
			}
		}
		for id, bat := range snap.Power.Batteries {
			batteries[id] = map[string]any{
				"soc_pct": math.Round(bat.SoC*1000) / 10,
				"temp_c":  math.Round(bat.TempC*10) / 10,
			}
		}
		for id, brk := range snap.Power.Breakers {
			breakers[id] = map[string]any{
				"tripped":   brk.Tripped,
				"current_a": math.Round(brk.CurrentA*10) / 10,
			}
		}
	}

	tanks := map[string]any{}
	hydBar := 0.0
	if snap != nil && snap.Fluid != nil {
		hydBar = snap.Fluid.NodePressuresBar["hyd_manifold"]
		for id, tk := range snap.Fluid.Tanks {
			tanks[id] = map[string]any{
				"mass_kg":      math.Round(tk.MassKg()*10) / 10,
				"level_liters": math.Round(tk.LevelLiters*10) / 10,
			}
		}
	}

	engines := make([]map[string]any, 0, len(r.plant.Engines))
	for _, eng := range r.plant.Engines {
		if eng == nil {
			continue
		}
		engines = append(engines, map[string]any{
			"id":        eng.ID,
			"name":      eng.Name,
			"running":   eng.Running,
			"starting":  eng.Starting,
			"flameout":  eng.Flameout,
			"rpm":       math.Round(eng.CurrentRPM),
			"egt_c":     math.Round(eng.EGT_C*10) / 10,
			"thrust_kn": math.Round(eng.ThrustN/100.0) / 10.0,
		})
	}

	joints := map[string]any{}
	if snap != nil && snap.Kinematics != nil {
		for _, j := range snap.Kinematics.Joints {
			joints[j.ID] = map[string]any{
				"angle_deg":      math.Round(j.AngleDeg*100) / 100,
				"spin_phase_deg": math.Round(j.SpinPhaseDeg*10) / 10,
				"active":         j.ActuatorActive,
			}
		}
	}

	annLit := []string{}
	if snap != nil {
		for _, a := range snap.Annunciators {
			if a.Lit && strings.ToUpper(a.ID) == a.ID {
				annLit = append(annLit, a.ID)
			}
		}
		sort.Strings(annLit)
	}

	out := map[string]any{
		"action":              action,
		"note":                note,
		"plant_name":          r.plant.Name,
		"sim_time_sec":        0.0,
		"computer_online":     false,
		"total_thrust_n":      0.0,
		"fluid_mass_kg":       0.0,
		"fluid_cg_m":          [3]float64{},
		"hyd_pressure_bar":    math.Round(hydBar*10) / 10,
		"buses":               buses,
		"batteries":           batteries,
		"breakers":            breakers,
		"tanks":               tanks,
		"engines":             engines,
		"joints":              joints,
		"active_annunciators": annLit,
	}
	if snap != nil {
		out["sim_time_sec"] = math.Round(snap.TimeSec*1000) / 1000
		out["computer_online"] = snap.ComputerOnline
		out["total_thrust_n"] = math.Round(snap.TotalThrustN*10) / 10
		out["fluid_mass_kg"] = math.Round(snap.FluidMassKg*10) / 10
		out["fluid_cg_m"] = [3]float64{
			math.Round(snap.FluidCG_M[0]*1000) / 1000,
			math.Round(snap.FluidCG_M[1]*1000) / 1000,
			math.Round(snap.FluidCG_M[2]*1000) / 1000,
		}
		out["events"] = snap.Events
	}
	return out
}

func (s *Server) handleVehicleSystemsControl(args map[string]any) *CallToolResult {
	s.mu.Lock()
	if s.vehicleSys == nil {
		s.vehicleSys = newVehicleSystemsRuntime()
	}
	rt := s.vehicleSys
	s.mu.Unlock()

	action := strings.ToLower(strings.TrimSpace(strFromArgs(args, "action", "status")))

	rt.mu.Lock()
	defer rt.mu.Unlock()

	note := "Vehicle systems status"
	switch action {
	case "status":
		// Read current snapshot.
	case "cold_and_dark":
		rt.plant = vehiclesim.DefaultJetSystemsPlant()
		rt.genLOn = true
		rt.genROn = true
		rt.crossfeedOn = false
		if _, err := rt.stepLocked(0.05); err != nil {
			return ErrorResult(&DomainError{Code: ErrSolverNonConv, Message: err.Error()})
		}
		note = "Reset plant to Cold & Dark"
	case "quick_start":
		for _, p := range rt.plant.Fluid.Pipes {
			p.Ruptured = false
		}
		for _, cab := range rt.plant.Power.Cables {
			cab.Severed = false
		}
		for _, id := range []string{"valve_fuel_shutoff_l", "valve_fuel_shutoff_r"} {
			if v, ok := rt.plant.Fluid.Valves[id]; ok {
				v.OpenFraction = 1.0
			}
		}
		for _, brk := range rt.plant.Power.Breakers {
			brk.Reset()
		}
		rt.genLOn = true
		rt.genROn = true
		snap, err := rt.plant.QuickStartReadyForTakeoff()
		if err != nil {
			return ErrorResult(&DomainError{Code: ErrSolverNonConv, Message: err.Error()})
		}
		rt.lastSnap = snap
		note = "Quick-Start Ready (28V + 207 bar Hyd + Twin Turbofans online)"
	case "set_switch":
		id := strings.ToLower(strings.TrimSpace(strFromArgs(args, "switch_id", strFromArgs(args, "id", ""))))
		if id == "" {
			return ErrorResult(&DomainError{Code: ErrInvalidParameter, Message: "set_switch requires switch_id"})
		}
		on := true
		if raw, ok := args["on"].(bool); ok {
			on = raw
		}
		switch id {
		case "gen_l":
			rt.genLOn = on
		case "gen_r":
			rt.genROn = on
		case "crossfeed":
			rt.crossfeedOn = on
		default:
			w, ok := rt.plant.Deck.Widget(id)
			if !ok {
				return ErrorResult(&DomainError{Code: ErrInvalidParameter, Message: fmt.Sprintf("unknown cockpit switch %q", id)})
			}
			if w.Guarded || w.Kind == controls.GuardedSwitch {
				_ = rt.plant.Deck.LiftGuard(id, true)
			}
			if err := rt.plant.Deck.SetToggle(id, on); err != nil {
				return ErrorResult(&DomainError{Code: ErrInvalidParameter, Message: err.Error()})
			}
		}
		if _, err := rt.stepLocked(0.05); err != nil {
			return ErrorResult(&DomainError{Code: ErrSolverNonConv, Message: err.Error()})
		}
		note = fmt.Sprintf("Switch %s -> %v", id, on)
	case "set_detent":
		id := strings.ToLower(strings.TrimSpace(strFromArgs(args, "widget_id", strFromArgs(args, "id", "flaps"))))
		idx := intFromArgs(args, "detent_index", 0)
		if err := rt.plant.Deck.SetDetent(id, idx); err != nil {
			return ErrorResult(&DomainError{Code: ErrInvalidParameter, Message: err.Error()})
		}
		if _, err := rt.stepLocked(0.15); err != nil {
			return ErrorResult(&DomainError{Code: ErrSolverNonConv, Message: err.Error()})
		}
		note = fmt.Sprintf("Detent %s -> %d", id, idx)
	case "set_analog":
		id := strings.ToLower(strings.TrimSpace(strFromArgs(args, "axis", strFromArgs(args, "id", ""))))
		if id == "" {
			return ErrorResult(&DomainError{Code: ErrInvalidParameter, Message: "set_analog requires axis"})
		}
		val, ok := floatFromArgs(args, "value")
		if !ok || math.IsNaN(val) || math.IsInf(val, 0) {
			return ErrorResult(&DomainError{Code: ErrInvalidParameter, Message: "set_analog requires finite numeric value"})
		}
		var err error
		switch id {
		case "throttle":
			if err = rt.plant.Deck.SetAnalog("throttle_l", val); err == nil {
				err = rt.plant.Deck.SetAnalog("throttle_r", val)
			}
		case "pitch":
			w, _ := rt.plant.Deck.Widget("stick")
			err = rt.plant.Deck.SetAxis2D("stick", w.Value, val)
		case "roll":
			w, _ := rt.plant.Deck.Widget("stick")
			err = rt.plant.Deck.SetAxis2D("stick", val, w.ValueY)
		case "yaw":
			err = rt.plant.Deck.SetAnalog("rudder", val)
		default:
			err = rt.plant.Deck.SetAnalog(id, val)
		}
		if err != nil {
			return ErrorResult(&DomainError{Code: ErrInvalidParameter, Message: err.Error()})
		}
		if _, err := rt.stepLocked(0.1); err != nil {
			return ErrorResult(&DomainError{Code: ErrSolverNonConv, Message: err.Error()})
		}
		note = fmt.Sprintf("Analog %s -> %.3f", id, val)
	case "pop_breaker", "reset_breaker":
		id := strings.ToUpper(strings.TrimSpace(strFromArgs(args, "breaker_id", strFromArgs(args, "id", ""))))
		brk, ok := rt.plant.Power.Breakers[id]
		if !ok {
			return ErrorResult(&DomainError{Code: ErrInvalidParameter, Message: fmt.Sprintf("unknown breaker %q", id)})
		}
		if action == "pop_breaker" {
			brk.Pop()
			note = fmt.Sprintf("Breaker %s POPPED", id)
		} else {
			brk.Reset()
			note = fmt.Sprintf("Breaker %s RESET", id)
		}
		if _, err := rt.stepLocked(0.05); err != nil {
			return ErrorResult(&DomainError{Code: ErrSolverNonConv, Message: err.Error()})
		}
	case "inject_fault":
		fault := strings.ToLower(strings.TrimSpace(strFromArgs(args, "fault", "")))
		switch fault {
		case "rupture_hyd_pipe", "rupture_hyd":
			if p, ok := rt.plant.Fluid.Pipes["pipe_hyd_main"]; ok {
				p.Ruptured = true
			}
			note = "Injected hydraulic pipe rupture"
		case "sever_main_cable", "sever_cable":
			if c, ok := rt.plant.Power.Cables["cable_batt_main"]; ok {
				c.Severed = true
			}
			note = "Injected main battery cable sever"
		case "fuel_shutoff", "close_fuel_valves":
			if v, ok := rt.plant.Fluid.Valves["valve_fuel_shutoff_l"]; ok {
				v.OpenFraction = 0.0
			}
			if v, ok := rt.plant.Fluid.Valves["valve_fuel_shutoff_r"]; ok {
				v.OpenFraction = 0.0
			}
			note = "Injected fuel shutoff valve closure"
		case "clear_faults", "clear", "repair":
			for _, p := range rt.plant.Fluid.Pipes {
				p.Ruptured = false
			}
			for _, c := range rt.plant.Power.Cables {
				c.Severed = false
			}
			for _, id := range []string{"valve_fuel_shutoff_l", "valve_fuel_shutoff_r"} {
				if v, ok := rt.plant.Fluid.Valves[id]; ok {
					v.OpenFraction = 1.0
				}
			}
			for _, brk := range rt.plant.Power.Breakers {
				brk.Reset()
			}
			note = "Cleared all subsystem faults"
		default:
			return ErrorResult(&DomainError{Code: ErrInvalidParameter, Message: fmt.Sprintf("unknown fault %q", fault)})
		}
		if _, err := rt.stepLocked(0.15); err != nil {
			return ErrorResult(&DomainError{Code: ErrSolverNonConv, Message: err.Error()})
		}
	case "step":
		dt, ok := floatFromArgs(args, "dt_sec")
		if !ok || dt <= 0 {
			dt = 1.0
		}
		if math.IsNaN(dt) || math.IsInf(dt, 0) || dt > 60.0 {
			return ErrorResult(&DomainError{Code: ErrInvalidParameter, Message: "dt_sec must be finite and in (0, 60]"})
		}
		rem := dt
		for rem > 1e-6 {
			sub := math.Min(rem, 0.25)
			if _, err := rt.stepLocked(sub); err != nil {
				return ErrorResult(&DomainError{Code: ErrSolverNonConv, Message: err.Error()})
			}
			rem -= sub
		}
		note = fmt.Sprintf("Stepped vehicle plant by %.2fs", dt)
	default:
		return ErrorResult(&DomainError{Code: ErrInvalidParameter, Message: fmt.Sprintf("unknown action %q", action)})
	}

	res, _ := TextResult(rt.formatStatusLocked(action, note))
	return res
}

func strFromArgs(args map[string]any, key, def string) string {
	if s, ok := args[key].(string); ok && strings.TrimSpace(s) != "" {
		return s
	}
	return def
}

func intFromArgs(args map[string]any, key string, def int) int {
	switch v := args[key].(type) {
	case int:
		return v
	case float64:
		return int(math.Round(v))
	default:
		return def
	}
}

func floatFromArgs(args map[string]any, key string) (float64, bool) {
	switch v := args[key].(type) {
	case float64:
		return v, true
	case int:
		return float64(v), true
	default:
		return 0, false
	}
}
