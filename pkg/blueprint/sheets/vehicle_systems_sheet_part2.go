package sheets

import (
	"fmt"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/layout"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/standards"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/vector"
	"github.com/NullPunktsystems/Gongjang-core/pkg/controls"
	"github.com/NullPunktsystems/Gongjang-core/pkg/fluidnet"
	"github.com/NullPunktsystems/Gongjang-core/pkg/kinematics"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/powernet"
	"github.com/NullPunktsystems/Gongjang-core/pkg/vehiclesim"
	"math"
	"sort"
	"strings"
)

func drawEngineManifoldBox(
	doc *vector.SheetDocument,
	occ *layout.OccupancyIndex,
	x, y, w, h float64,
	title string,
	plant *vehiclesim.VehiclePlant,
	idx int,
) {
	doc.AddRect(standards.LayerOMLVisible, x, y, w, h)
	placeNonOverlapText(doc, occ, standards.LayerTitleBlock, x+w*0.5, y+h-5.8, 2.2, vector.AlignCenter, title)
	sub := "TURBOFAN"
	if plant != nil && idx < len(plant.Engines) && plant.Engines[idx] != nil {
		eng := plant.Engines[idx]
		sub = fmt.Sprintf("%.0f RPM %.0fkN", eng.CurrentRPM, eng.ThrustN*1e-3)
	}
	placeNonOverlapText(doc, occ, standards.LayerDimGDT, x+w*0.5, y+3.5, 2.0, vector.AlignCenter, sub)
}

func buildFluidScheduleRows(fld *fluidnet.FluidNetwork) [][]string {
	if fld == nil {
		return nil
	}
	rows := make([][]string, 0, len(fld.Tanks)+len(fld.Pipes)+len(fld.Valves))
	for _, tk := range sortedTanks(fld) {
		rows = append(rows, []string{
			strings.ToUpper(tk.ID),
			"TANK / " + string(tk.Fluid),
			fmt.Sprintf("%.0f / %.0f L", tk.LevelLiters, tk.CapacityLiters),
			fmt.Sprintf("%.0f KG", tk.MassKg()),
			fmt.Sprintf("CG [%.1f, %.1f, %.1f] m", tk.PositionM[0], tk.PositionM[1], tk.PositionM[2]),
		})
	}
	for _, p := range sortedPipes(fld) {
		rows = append(rows, []string{
			strings.ToUpper(p.ID),
			"PIPE / CONDUIT",
			fmt.Sprintf("ID %.0fmm L=%.1fm", p.InnerDiamMM, p.EffectiveLengthM()),
			p.WallMaterial,
			fmt.Sprintf("MAX %.0f BAR | %.1f LPM", p.MaxPressureBar, p.FlowLPM),
		})
	}
	for _, v := range sortedValves(fld) {
		state := "CLOSED"
		if v.OpenFraction > 0.5 || v.Open {
			state = "OPEN"
		}
		rows = append(rows, []string{
			strings.ToUpper(v.ID),
			"VALVE / " + strings.ToUpper(string(v.Kind)),
			fmt.Sprintf("Cv=%.0f (%s)", v.Cv, state),
			"TI-6AL-4V",
			fmt.Sprintf("%s -> %s", truncateASCII(v.FromNode, 11), truncateASCII(v.ToNode, 11)),
		})
	}
	return rows
}

// -----------------------------------------------------------------------------
// Zone C (Bottom-Left): Cockpit Controls & Avionics Bus Binding Table
// -----------------------------------------------------------------------------

func renderZoneCockpitControls(
	doc *vector.SheetDocument,
	occ *layout.OccupancyIndex,
	box vector.BBox2D,
	plant *vehiclesim.VehiclePlant,
) {
	drawPanelFrame(doc, occ, box, "C. COCKPIT CONTROLS, BUS BINDINGS & TRACE FC-H7 HIL LINK")

	contentTop := box.MaxY - 14.0
	contentBot := box.MinY + 3.0
	innerX0 := box.MinX + 4.0
	innerX1 := box.MaxX - 4.0
	innerW := innerX1 - innerX0

	// Reserve bottom 32mm for the Trace FC-H7 HIL & Bus Protocol Specification box.
	hilH := 31.0
	hilTop := contentBot + hilH
	tblBot := hilTop + 3.5

	// Cockpit Controls & Bus Binding Table.
	tblCols := []vsTableCol{
		{Title: "WIDGET ID", Width: innerW * 0.16, Align: vector.AlignLeft},
		{Title: "LABEL", Width: innerW * 0.18, Align: vector.AlignLeft},
		{Title: "GROUP", Width: innerW * 0.15, Align: vector.AlignLeft},
		{Title: "KIND / DETENTS", Width: innerW * 0.20, Align: vector.AlignLeft},
		{Title: "PROTOCOL", Width: innerW * 0.15, Align: vector.AlignLeft},
		{Title: "BUS CHANNEL", Width: innerW * 0.16, Align: vector.AlignLeft},
	}

	var rows [][]string
	if plant != nil && plant.Deck != nil {
		snap := plant.Deck.Snapshot()
		rows = make([][]string, 0, len(snap.Widgets))
		for _, w := range snap.Widgets {
			kindStr := formatControlKind(w)
			protoStr := strings.ToUpper(string(w.BusProtocol))
			chanStr := w.BusChannel
			if w.BusChannelY != "" {
				chanStr = w.BusChannel + "/" + strings.TrimPrefix(w.BusChannelY, "STICK_")
			}
			rows = append(rows, []string{
				strings.ToUpper(w.ID),
				strings.ToUpper(w.Label),
				strings.ToUpper(w.Group),
				kindStr,
				protoStr,
				chanStr,
			})
		}
	}

	drawVSTable(doc, occ, innerX0, tblBot, innerW, contentTop-tblBot, "COCKPIT SWITCHES, DETENTS & ANALOG AXES SCHEDULE", tblCols, rows, 2.2)

	// Bottom Callout Box: Trace FC-H7 HIL & Avionics Bus Protocols Specification.
	doc.AddRect(standards.LayerIMLVisible, innerX0, contentBot, innerW, hilH)
	doc.AddLine(standards.LayerIMLVisible, innerX0, contentBot+hilH-8.5, innerX1, contentBot+hilH-8.5)
	placeNonOverlapText(
		doc, occ, standards.LayerTitleBlock,
		innerX0+3.0, contentBot+hilH-6.2, 2.5, vector.AlignLeft,
		"TRACE FC-H7 HIL LINK & AVIONICS BUS SPECIFICATION (NULLPUNKT APERTURE)",
	)
	placeNonOverlapText(
		doc, occ, standards.LayerIMLVisible,
		innerX0+3.0, contentBot+15.5, 2.3, vector.AlignLeft,
		"BUS PROTOCOLS: DISCRETE_28V (SWITCHES/GEAR) | CAN_FD (5 MBPS ACTUATORS) | ARINC429 (100 KBPS FLAPS/THROTTLE) | MIL_STD_1553B (1 MBPS FCS/START)",
	)
	placeNonOverlapText(
		doc, occ, standards.LayerIMLVisible,
		innerX0+3.0, contentBot+9.5, 2.3, vector.AlignLeft,
		"HIL CONTROLLER: TRACE FC-H7 (STM32H743 480 MHZ)  |  CLOSED-LOOP RATE: 200 HZ  |  FAIL-SAFE: POWER-LOSS ZERO-COMMAND & GUARDED START INTERLOCK",
	)
	placeNonOverlapText(
		doc, occ, standards.LayerDimGDT,
		innerX0+3.0, contentBot+3.5, 2.2, vector.AlignLeft,
		"FLAPS DETENTS: 0 DEG (UP) / 15 DEG (TO) / 30 DEG (LDG)  |  ANALOG AXES: THROTTLE L, THROTTLE R, STICK PITCH/ROLL (2D), RUDDER, WHEEL BRAKE",
	)
}

func formatControlKind(w controls.ControlWidget) string {
	switch w.Kind {
	case controls.RotaryKnob:
		if len(w.Detents) > 0 {
			clean := make([]string, len(w.Detents))
			for i, d := range w.Detents {
				d = strings.ReplaceAll(d, "°", " DEG")
				if d == "UP" {
					d = "0 DEG"
				}
				clean[i] = d
			}
			return "DETENT " + strings.Join(clean, "/")
		}
		return "ROTARY KNOB"
	case controls.GuardedSwitch:
		return "GUARDED SWITCH"
	case controls.ToggleSwitch:
		return "TOGGLE SWITCH"
	case controls.Axis2D:
		return "2D AXIS [-1..+1]"
	case controls.AnalogLever:
		return fmt.Sprintf("ANALOG [%.0f..%.0f]", w.Min, w.Max)
	default:
		return strings.ToUpper(string(w.Kind))
	}
}

// -----------------------------------------------------------------------------
// Zone D (Bottom-Right): Articulated Kinematics & Actuator Schedule
// -----------------------------------------------------------------------------

func renderZoneKinematicsActuators(
	doc *vector.SheetDocument,
	occ *layout.OccupancyIndex,
	box vector.BBox2D,
	plant *vehiclesim.VehiclePlant,
) {
	drawPanelFrame(doc, occ, box, "D. ARTICULATED KINEMATICS & ACTUATOR SCHEDULE")

	contentTop := box.MaxY - 14.0
	contentBot := box.MinY + 3.0
	innerX0 := box.MinX + 4.0
	innerX1 := box.MaxX - 4.0
	innerW := innerX1 - innerX0

	tblCols := []vsTableCol{
		{Title: "JOINT ID", Width: innerW * 0.23, Align: vector.AlignLeft},
		{Title: "KIND", Width: innerW * 0.14, Align: vector.AlignLeft},
		{Title: "DRIVE", Width: innerW * 0.14, Align: vector.AlignLeft},
		{Title: "LIMITS", Width: innerW * 0.17, Align: vector.AlignRight},
		{Title: "MAX RATE", Width: innerW * 0.16, Align: vector.AlignRight},
		{Title: "TORQUE (Nm)", Width: innerW * 0.16, Align: vector.AlignRight},
	}

	rows := buildKinematicsScheduleRows(plant)
	drawVSTable(doc, occ, innerX0, contentBot, innerW, contentTop-contentBot, "ARTICULATED JOINTS, ACTUATOR DRIVES & TORQUE RATINGS", tblCols, rows, 2.1)
}

func buildKinematicsScheduleRows(plant *vehiclesim.VehiclePlant) [][]string {
	if plant == nil || plant.Rig == nil {
		return nil
	}

	// Pull joint IDs from State.Kinematics snapshot (deterministic topological/registration order).
	var jointIDs []string
	if plant.State.Kinematics != nil && len(plant.State.Kinematics.Joints) > 0 {
		jointIDs = make([]string, 0, len(plant.State.Kinematics.Joints))
		for _, js := range plant.State.Kinematics.Joints {
			jointIDs = append(jointIDs, js.ID)
		}
	} else {
		// Fallback: step with dt=0 to obtain read-only snapshot of joint list.
		if snap, err := plant.Rig.Step(0, kinematics.DriveSupply{}); err == nil && snap != nil {
			jointIDs = make([]string, 0, len(snap.Joints))
			for _, js := range snap.Joints {
				jointIDs = append(jointIDs, js.ID)
			}
		}
	}

	rows := make([][]string, 0, len(jointIDs))
	for _, id := range jointIDs {
		j, ok := plant.Rig.Joint(id)
		if !ok {
			continue
		}
		var kindLbl, limStr, rateStr string
		switch j.Kind {
		case kinematics.JointRevolute:
			kindLbl = "REVOLUTE"
			limStr = fmt.Sprintf("%.0f..%.0f deg", j.MinVal, j.MaxVal)
			rateStr = fmt.Sprintf("%.0f deg/s", j.MaxRatePerSec)
		case kinematics.JointPrismatic:
			kindLbl = "PRISMATIC"
			limStr = fmt.Sprintf("%.2f..%.2f m", j.MinVal, j.MaxVal)
			rateStr = fmt.Sprintf("%.1f m/s", j.MaxRatePerSec)
		case kinematics.JointContinuousSpin:
			kindLbl = "CONT SPIN"
			limStr = fmt.Sprintf("%.0f..%.0f RPM", j.MinVal, j.MaxVal)
			rateStr = fmt.Sprintf("%.0f RPM/s", j.MaxRatePerSec)
		default:
			kindLbl = strings.ToUpper(string(j.Kind))
			limStr = fmt.Sprintf("%.0f..%.0f", j.MinVal, j.MaxVal)
			rateStr = fmt.Sprintf("%.0f/s", j.MaxRatePerSec)
		}

		var driveLbl string
		switch j.Drive {
		case kinematics.DriveHydraulic:
			driveLbl = "HYDRAULIC"
		case kinematics.DriveElectricServo:
			driveLbl = "ELECTRIC"
		case kinematics.DriveShaft:
			driveLbl = "SHAFT"
		default:
			driveLbl = strings.ToUpper(string(j.Drive))
		}

		rows = append(rows, []string{
			strings.ToUpper(j.ID),
			kindLbl,
			driveLbl,
			limStr,
			rateStr,
			fmt.Sprintf("%.0f", j.MaxTorqueNm),
		})
	}
	return rows
}

// -----------------------------------------------------------------------------
// Shared Bordered Table & Deterministic Sorting Helpers
// -----------------------------------------------------------------------------

type vsTableCol struct {
	Title string
	Width float64
	Align vector.TextAlign
}

// drawVSTable renders a crisp ISO-bordered engineering schedule table with
// strict cell clipping and guaranteed zero text overlaps.
func drawVSTable(
	doc *vector.SheetDocument,
	occ *layout.OccupancyIndex,
	x0, y0, w, h float64,
	banner string,
	cols []vsTableCol,
	rows [][]string,
	textH float64,
) {
	if w <= 10 || h <= 14 || len(cols) == 0 {
		return
	}
	doc.AddRect(standards.LayerIMLVisible, x0, y0, w, h)

	bannerH := 7.0
	colHdrH := 6.5
	topY := y0 + h
	hdrTopY := topY - bannerH
	dataTopY := hdrTopY - colHdrH

	doc.AddLine(standards.LayerIMLVisible, x0, hdrTopY, x0+w, hdrTopY)
	doc.AddLine(standards.LayerIMLVisible, x0, dataTopY, x0+w, dataTopY)
	placeNonOverlapText(doc, occ, standards.LayerTitleBlock, x0+2.5, hdrTopY+2.0, 2.4, vector.AlignLeft, banner)

	// Column headers & vertical dividers.
	cx := x0
	for i, col := range cols {
		if i > 0 {
			doc.AddLine(standards.LayerDatumGrid, cx, y0, cx, hdrTopY)
		}
		tx := cx + 1.8
		if col.Align == vector.AlignRight {
			tx = cx + col.Width - 1.8
		} else if col.Align == vector.AlignCenter {
			tx = cx + col.Width*0.5
		}
		maxChars := int(math.Max(4, math.Floor((col.Width-3.0)/(textH*0.65))))
		placeTableCellText(doc, occ, standards.LayerTitleBlock, tx, dataTopY+1.8, textH, col.Align, truncateASCII(col.Title, maxChars))
		cx += col.Width
	}

	if len(rows) == 0 {
		return
	}

	availH := dataTopY - y0
	rowH := availH / float64(len(rows))
	effTextH := textH
	if rowH < effTextH+1.6 {
		effTextH = math.Max(1.8, rowH-1.6)
	}

	for rIdx, row := range rows {
		ryBot := dataTopY - float64(rIdx+1)*rowH
		if ryBot < y0-0.1 {
			break
		}
		if rIdx < len(rows)-1 {
			doc.AddLine(standards.LayerDatumGrid, x0, ryBot, x0+w, ryBot)
		}
		textY := ryBot + (rowH-effTextH)*0.42
		cx = x0
		for cIdx, col := range cols {
			if cIdx >= len(row) {
				break
			}
			tx := cx + 1.8
			if col.Align == vector.AlignRight {
				tx = cx + col.Width - 1.8
			} else if col.Align == vector.AlignCenter {
				tx = cx + col.Width*0.5
			}
			maxChars := int(math.Max(3, math.Floor((col.Width-3.0)/(effTextH*0.65))))
			cellStr := truncateASCII(row[cIdx], maxChars)
			placeTableCellText(doc, occ, standards.LayerIMLVisible, tx, textY, effTextH, col.Align, cellStr)
			cx += col.Width
		}
	}
}

// placeTableCellText places a text label strictly inside its table cell if and only
// if its bounding box does not collide with any previously placed text.
func placeTableCellText(
	doc *vector.SheetDocument,
	occ *layout.OccupancyIndex,
	layer standards.LayerID,
	x, y, h float64,
	align vector.TextAlign,
	content string,
) {
	if content == "" {
		return
	}
	t := vector.Text{Layer: layer, Pos: math3d.Vec2{X: x, Y: y}, HeightMM: h, Align: align, Content: content}
	bb := vector.EstimateTextBBox(t)
	pad := vector.BBox2D{MinX: bb.MinX - 0.3, MinY: bb.MinY - 0.2, MaxX: bb.MaxX + 0.3, MaxY: bb.MaxY + 0.2}
	if !occ.Collides(pad) {
		occ.Add(pad)
		doc.AddText(layer, x, y, h, align, content, false)
	}
}

func compactBreakerLabel(id string) string {
	s := strings.ToUpper(id)
	repl := strings.NewReplacer(
		"MASTER_BATT", "MSTR",
		"AVIONICS_FC", "AVIO",
		"FUEL_PUMP_L", "FPL",
		"FUEL_PUMP_R", "FPR",
		"HYD_PUMP", "HYD",
		"STARTER_L", "STRL",
		"STARTER_R", "STRR",
		"FLAP_ACT", "FLAP",
		"GEAR_ACT", "GEAR",
		"CANOPY", "CNPY",
	)
	return truncateASCII(repl.Replace(s), 6)
}

func resolveMainBusVoltage(plant *vehiclesim.VehiclePlant) float64 {
	if plant == nil || plant.Power == nil {
		return 28.0
	}
	if b, ok := plant.Power.Buses[plant.MainBusID]; ok && b != nil && b.VoltageV > 0 {
		return b.VoltageV
	}
	for _, b := range sortedBuses(plant.Power) {
		if b.VoltageV > 0 {
			return b.VoltageV
		}
	}
	return 28.0
}

func resolvePowerTotals(plant *vehiclesim.VehiclePlant) (genW, loadW float64) {
	if plant == nil {
		return 0, 0
	}
	if plant.State.Power != nil {
		return plant.State.Power.TotalGenerationW, plant.State.Power.TotalLoadW
	}
	if plant.Power != nil {
		for _, g := range plant.Power.Generators {
			genW += g.PowerW
		}
		for _, ld := range plant.Power.Loads {
			loadW += ld.PowerW
		}
	}
	return genW, loadW
}

func resolveFluidTotals(plant *vehiclesim.VehiclePlant) (fuelKg, hydBar float64) {
	if plant == nil || plant.Fluid == nil {
		return 0, 210.0
	}
	for _, tk := range plant.Fluid.Tanks {
		if tk.Fluid == fluidnet.JetA1 || tk.Fluid == fluidnet.AvGas || tk.Fluid == fluidnet.Diesel {
			fuelKg += tk.MassKg()
		}
	}
	if plant.State.Fluid != nil && plant.HydManifoldNode != "" {
		if p, ok := plant.State.Fluid.NodePressuresBar[plant.HydManifoldNode]; ok && p > 0 {
			hydBar = p
		}
	}
	if hydBar <= 0 {
		if pump, ok := plant.Fluid.Pumps[plant.HydPumpID]; ok && pump != nil {
			hydBar = finiteOr(pump.OutletBar, pump.MaxHeadBar)
			if hydBar <= 0 {
				hydBar = pump.MaxHeadBar
			}
		}
	}
	if hydBar <= 0 {
		hydBar = 210.0
	}
	return fuelKg, hydBar
}

func countRigJoints(plant *vehiclesim.VehiclePlant) int {
	if plant == nil || plant.Rig == nil {
		return 0
	}
	if plant.State.Kinematics != nil {
		return len(plant.State.Kinematics.Joints)
	}
	if snap, err := plant.Rig.Step(0, kinematics.DriveSupply{}); err == nil && snap != nil {
		return len(snap.Joints)
	}
	return 0
}

func sortedBatteries(pwr *powernet.PowerNetwork) []*powernet.Battery {
	if pwr == nil {
		return nil
	}
	keys := make([]string, 0, len(pwr.Batteries))
	for k := range pwr.Batteries {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]*powernet.Battery, 0, len(keys))
	for _, k := range keys {
		out = append(out, pwr.Batteries[k])
	}
	return out
}

func sortedGenerators(pwr *powernet.PowerNetwork) []*powernet.Generator {
	if pwr == nil {
		return nil
	}
	keys := make([]string, 0, len(pwr.Generators))
	for k := range pwr.Generators {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]*powernet.Generator, 0, len(keys))
	for _, k := range keys {
		out = append(out, pwr.Generators[k])
	}
	return out
}

func sortedBuses(pwr *powernet.PowerNetwork) []*powernet.Bus {
	if pwr == nil {
		return nil
	}
	keys := make([]string, 0, len(pwr.Buses))
	for k := range pwr.Buses {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]*powernet.Bus, 0, len(keys))
	for _, k := range keys {
		out = append(out, pwr.Buses[k])
	}
	return out
}

func sortedBreakers(pwr *powernet.PowerNetwork) []*powernet.Breaker {
	if pwr == nil {
		return nil
	}
	keys := make([]string, 0, len(pwr.Breakers))
	for k := range pwr.Breakers {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]*powernet.Breaker, 0, len(keys))
	for _, k := range keys {
		out = append(out, pwr.Breakers[k])
	}
	return out
}

func sortedTanks(fld *fluidnet.FluidNetwork) []*fluidnet.Tank {
	if fld == nil {
		return nil
	}
	keys := make([]string, 0, len(fld.Tanks))
	for k := range fld.Tanks {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]*fluidnet.Tank, 0, len(keys))
	for _, k := range keys {
		out = append(out, fld.Tanks[k])
	}
	return out
}

func sortedPipes(fld *fluidnet.FluidNetwork) []*fluidnet.Pipe {
	if fld == nil {
		return nil
	}
	keys := make([]string, 0, len(fld.Pipes))
	for k := range fld.Pipes {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]*fluidnet.Pipe, 0, len(keys))
	for _, k := range keys {
		out = append(out, fld.Pipes[k])
	}
	return out
}

func sortedValves(fld *fluidnet.FluidNetwork) []*fluidnet.Valve {
	if fld == nil {
		return nil
	}
	keys := make([]string, 0, len(fld.Valves))
	for k := range fld.Valves {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]*fluidnet.Valve, 0, len(keys))
	for _, k := range keys {
		out = append(out, fld.Valves[k])
	}
	return out
}

// totalLoadEstimateW sums active load watts across the power network.
func totalLoadEstimateW(pwr *powernet.PowerNetwork) float64 {
	if pwr == nil {
		return 0
	}
	var sum float64
	for _, ld := range pwr.Loads {
		if ld != nil {
			sum += ld.PowerW
		}
	}
	return sum
}
