package sheets

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/layout"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/standards"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/vector"
	"github.com/NullPunktsystems/Gongjang-core/pkg/controls"
	"github.com/NullPunktsystems/Gongjang-core/pkg/fluidnet"
	"github.com/NullPunktsystems/Gongjang-core/pkg/kinematics"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/powernet"
	"github.com/NullPunktsystems/Gongjang-core/pkg/vehiclesim"
)

// VehicleSystemsSheetID is the canonical SheetID for the Vehicle Systems master blueprint.
const VehicleSystemsSheetID = "SET09-VSYS-001"

// VehicleSystemsOption configures BuildVehicleSystemsSheet.
type VehicleSystemsOption func(*vehicleSystemsBuildOpts)

type vehicleSystemsBuildOpts struct {
	sheetID  string
	sheetNum int
	cfg      Config
	tb       standards.TitleBlockData
}

// WithVehicleSystemsSheetID overrides the output SheetID.
func WithVehicleSystemsSheetID(id string) VehicleSystemsOption {
	return func(o *vehicleSystemsBuildOpts) {
		if strings.TrimSpace(id) != "" {
			o.sheetID = id
		}
	}
}

// WithVehicleSystemsSheetNumber overrides the 1-based sheet number.
func WithVehicleSystemsSheetNumber(num int) VehicleSystemsOption {
	return func(o *vehicleSystemsBuildOpts) {
		if num > 0 {
			o.sheetNum = num
		}
	}
}

// WithVehicleSystemsConfig supplies drawing format, units, release status, and provenance.
func WithVehicleSystemsConfig(cfg Config) VehicleSystemsOption {
	return func(o *vehicleSystemsBuildOpts) {
		o.cfg = cfg
	}
}

// WithVehicleSystemsTitleBlock overrides title block metadata.
func WithVehicleSystemsTitleBlock(tb standards.TitleBlockData) VehicleSystemsOption {
	return func(o *vehicleSystemsBuildOpts) {
		o.tb = tb
	}
}

// BuildVehicleSystemsSheet generates a publication-grade ISO A1 ASME Y14.5 / ISO 128
// 4-zone engineering blueprint documenting the aircraft's live closed-loop vehicle systems:
//
//   - Zone A (Top-Left): 28V Electrical Power Grid & Circuit Breaker Single-Line Schematic + Schedule
//   - Zone B (Top-Right): Fuel & 3000 psi Hydraulic Piping Schematic + Tank/Pipe Schedule
//   - Zone C (Bottom-Left): Cockpit Controls, Bus Binding Table & Trace FC-H7 HIL Link Spec
//   - Zone D (Bottom-Right, above Title Block): Articulated Kinematics & Actuator Schedule
//
// When plant is nil, a fresh DefaultJetSystemsPlant is automatically energized and stepped
// to steady operating state so every exported aircraft receives a real, physics-populated
// systems sheet with deterministic values and zero text overlaps.
func BuildVehicleSystemsSheet(
	m *model.AircraftModel,
	plant *vehiclesim.VehiclePlant,
	opts ...VehicleSystemsOption,
) *vector.SheetDocument {
	bo := vehicleSystemsBuildOpts{
		sheetID:  VehicleSystemsSheetID,
		sheetNum: 9,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&bo)
		}
	}

	if plant == nil {
		plant = buildSteadyDefaultJetPlant()
	}

	cfg := bo.cfg
	if cfg.Format == "" {
		cfg.Format = standards.FormatISOA1
	}
	if cfg.Units == "" {
		cfg.Units = standards.UnitsMM
	}
	if cfg.ReleaseStatus == "" {
		cfg.ReleaseStatus = standards.ReleaseProduction
	}
	if cfg.DFMSummary == "" {
		cfg.DFMSummary = "PASS (0 BLOCKS)"
	}

	tb := bo.tb
	if tb.Organization == "" {
		tb.Organization = "NULLPUNKT APERTURE"
	}
	if tb.DrawingTitle == "" {
		tb.DrawingTitle = "VEHICLE SYSTEMS - 28V POWER, FLUID/HYD, COCKPIT BUS & KINEMATICS"
	}
	if tb.DrawingNumber == "" {
		prefix := "AS-AC"
		if m != nil {
			if m.Manufacturing.PartNumberPrefix != "" {
				prefix = m.Manufacturing.PartNumberPrefix
			} else if m.Meta.ID != "" {
				prefix = "AS-" + sanitizePrefix(m.Meta.ID)
			}
		}
		tb.DrawingNumber = fmt.Sprintf("%s-24-09-001", prefix)
	}
	if tb.PartNumber == "" {
		tb.PartNumber = "AS-VSYS-100"
	}
	if tb.Revision == "" {
		tb.Revision = "C"
	}
	if tb.ScaleLabel == "" {
		tb.ScaleLabel = "NTS"
	}
	if tb.Units == "" {
		tb.Units = cfg.Units
	}
	if tb.ReleaseStatus == "" {
		tb.ReleaseStatus = cfg.ReleaseStatus
	}
	if tb.DFMSummary == "" {
		tb.DFMSummary = cfg.DFMSummary
	}
	if tb.SheetNumber <= 0 {
		tb.SheetNumber = bo.sheetNum
	}
	if tb.TotalSheets <= 0 {
		tb.TotalSheets = tb.SheetNumber
	}
	if tb.MaterialSpec == "" {
		if m != nil && m.Structure.MaterialSpec != "" {
			tb.MaterialSpec = m.Structure.MaterialSpec
		} else {
			tb.MaterialSpec = "ETFE CU / TI-6AL-4V / TI-3AL-2.5V"
		}
	}
	if tb.FinishSpec == "" {
		tb.FinishSpec = "MIL-W-22759 / AS4059 CLASS 6"
	}
	if tb.MassKg <= 0 && m != nil {
		tb.MassKg = computeAircraftTotalMassKg(m, cfg.Hardware)
	}
	if tb.RevisionID == "" && m != nil {
		tb.RevisionID = string(m.Revision)
	}
	if tb.ProvenanceHash == "" {
		tb.ProvenanceHash = cfg.ProvenanceHash
	}

	doc := vector.NewSheetDocument(bo.sheetID, bo.sheetNum, cfg.Format, tb)
	occ := &layout.OccupancyIndex{}

	s := doc.Spec
	minX := s.MarginLeft + 8.0
	maxX := s.WidthMM - s.MarginRight - 8.0
	minY := s.MarginBot + 11.0
	maxY := s.HeightMM - s.MarginTop - 18.0 // Clears top-right revision block (REV A/B/C)
	tbTopY := s.MarginBot + s.TitleBlockH

	// Resolve summary KPIs for the top banner.
	acName := "AIRCRAFT"
	if m != nil {
		acName = strings.ToUpper(nonEmpty(m.Meta.Name, nonEmpty(m.Meta.ID, "AIRCRAFT")))
	}
	mainBusV := resolveMainBusVoltage(plant)
	genW, loadW := resolvePowerTotals(plant)
	fuelKg, hydBar := resolveFluidTotals(plant)
	jointCount := countRigJoints(plant)

	placeNonOverlapText(
		doc, occ, standards.LayerTitleBlock,
		minX, maxY-5.5, 4.2, vector.AlignLeft,
		"VEHICLE SYSTEMS - 28V POWER GRID, FUEL/3000 PSI HYD PIPING, COCKPIT BUS & KINEMATICS",
	)
	placeNonOverlapText(
		doc, occ, standards.LayerIMLVisible,
		minX, maxY-11.2, 2.8, vector.AlignLeft,
		fmt.Sprintf(
			"AIRFRAME: %s  |  MAIN BUS: %.1f V  |  GEN/LOAD: %.0fW / %.0fW  |  FUEL: %.0f KG  |  HYD: %.0f BAR (%.0f PSI)  |  JOINTS: %d  |  HIL: TRACE FC-H7",
			truncateASCII(acName, 22), mainBusV, genW, loadW, fuelKg, hydBar, hydBar*14.5038, jointCount,
		),
	)
	doc.AddLine(standards.LayerIMLVisible, minX, maxY-13.5, maxX, maxY-13.5)

	// 2x2 Quad Layout: Zone D sits cleanly above the bottom-right Title Block & Sign-Off Block.
	gridTopY := maxY - 16.5
	gapX := 14.0
	gapY := 11.0
	colW := (maxX - minX - gapX) * 0.5
	leftX0, leftX1 := minX, minX+colW
	rightX0, rightX1 := leftX1+gapX, maxX

	midY := minY + (gridTopY-minY)*0.50
	topY0, topY1 := midY+gapY*0.5, gridTopY
	botLeftY0, botLeftY1 := minY, midY-gapY*0.5
	botRightY0 := math.Max(botLeftY0, tbTopY+7.0)
	botRightY1 := botLeftY1

	zoneA := vector.BBox2D{MinX: leftX0, MinY: topY0, MaxX: leftX1, MaxY: topY1}
	zoneB := vector.BBox2D{MinX: rightX0, MinY: topY0, MaxX: rightX1, MaxY: topY1}
	zoneC := vector.BBox2D{MinX: leftX0, MinY: botLeftY0, MaxX: leftX1, MaxY: botLeftY1}
	zoneD := vector.BBox2D{MinX: rightX0, MinY: botRightY0, MaxX: rightX1, MaxY: botRightY1}

	renderZonePowerGrid(doc, occ, zoneA, plant)
	renderZoneFluidHydraulic(doc, occ, zoneB, plant)
	renderZoneCockpitControls(doc, occ, zoneC, plant)
	renderZoneKinematicsActuators(doc, occ, zoneD, plant)

	return doc
}

// buildSteadyDefaultJetPlant constructs DefaultJetSystemsPlant and steps it to
// an energized, running twin-turbofan steady state so every electrical, fluid,
// hydraulic, and kinematic telemetry field is populated with real physics values.
func buildSteadyDefaultJetPlant() *vehiclesim.VehiclePlant {
	p := vehiclesim.DefaultJetSystemsPlant()
	if p.Deck != nil {
		_ = p.Deck.SetToggle("master_batt", true)
		_ = p.Deck.SetToggle("avionics", true)
		_ = p.Deck.SetToggle("fuel_pump_l", true)
		_ = p.Deck.SetToggle("fuel_pump_r", true)
		_ = p.Deck.SetToggle("hyd_pump", true)
		_ = p.Deck.LiftGuard("eng_start_l", true)
		_ = p.Deck.LiftGuard("eng_start_r", true)
		_ = p.Deck.SetToggle("eng_start_l", true)
		_ = p.Deck.SetToggle("eng_start_r", true)
		_ = p.Deck.SetAnalog("throttle_l", 0.35)
		_ = p.Deck.SetAnalog("throttle_r", 0.35)
		_ = p.Deck.SetDetent("flaps", 0)
	}
	env := vehiclesim.StandardAmbientEnv()
	for range 32 {
		_, _ = p.Step(0.25, env, nil)
	}
	return p
}

// -----------------------------------------------------------------------------
// Zone A (Top-Left): 28V Electrical Power Grid & Circuit Breaker Schematic
// -----------------------------------------------------------------------------

func renderZonePowerGrid(
	doc *vector.SheetDocument,
	occ *layout.OccupancyIndex,
	box vector.BBox2D,
	plant *vehiclesim.VehiclePlant,
) {
	drawPanelFrame(doc, occ, box, "A. 28V ELECTRICAL POWER GRID & I^2t CIRCUIT BREAKER SCHEMATIC")

	contentTop := box.MaxY - 14.0
	contentBot := box.MinY + 3.0
	innerX0 := box.MinX + 4.0
	innerX1 := box.MaxX - 4.0
	innerW := innerX1 - innerX0

	// Split vertically: top 48% single-line schematic, bottom 52% Load & Breaker Schedule table.
	splitY := contentBot + (contentTop-contentBot)*0.52

	// Collect sorted power components.
	pwr := plant.Power
	batts := sortedBatteries(pwr)
	gens := sortedGenerators(pwr)
	buses := sortedBuses(pwr)
	breakers := sortedBreakers(pwr)

	// --- Top Half: Vector Single-Line Busbar Schematic ---
	schemBot := splitY + 3.0
	schemTop := contentTop - 1.0
	schemH := schemTop - schemBot

	// Source boxes on left (Batteries & Dual IDG Generators).
	srcX0 := innerX0 + 2.0
	srcW := 94.0
	srcRight := srcX0 + srcW

	// Draw Batteries (top-left of schematic).
	for i, b := range batts {
		if i >= 2 {
			break
		}
		cy := schemTop - 13.0 - float64(i)*24.0
		drawBatterySymbol(doc, occ, srcX0, cy-9.0, srcW, 18.0, b)
		// Feeder wire to busbar trunk.
		doc.AddLine(standards.LayerOMLVisible, srcRight, cy, srcRight+20.0, cy)
		// Contactor symbol on feeder.
		drawContactorInline(doc, srcRight+6.0, cy, 8.0)
	}

	// Draw Dual IDG Generators (lower-left of schematic).
	for i, g := range gens {
		if i >= 2 {
			break
		}
		cy := schemBot + 34.0 - float64(i)*24.0
		drawGeneratorSymbol(doc, occ, srcX0, cy-9.0, srcW, 18.0, g)
		doc.AddLine(standards.LayerOMLVisible, srcRight, cy, srcRight+20.0, cy)
	}

	// Vertical collector trunk into Main 28V Busbar.
	trunkX := srcRight + 20.0
	doc.AddLine(standards.LayerOMLVisible, trunkX, schemBot+10.0, trunkX, schemTop-13.0)

	// Horizontal Heavy Busbars (Main 28V, Essential 28V, Avionics 28V).
	busX0 := trunkX + 12.0
	busX1 := innerX1 - 4.0
	busSpan := busX1 - busX0
	doc.AddLine(standards.LayerOMLVisible, trunkX, schemTop-16.0, busX0, schemTop-16.0)

	busOrder := []string{"bus_main", "bus_essential", "bus_avionics"}
	busY := make(map[string]float64, 3)
	for i, bid := range busOrder {
		by := schemTop - 16.0 - float64(i)*(schemH*0.30)
		busY[bid] = by
		// Heavy double-line busbar (OML 0.70mm).
		doc.AddLine(standards.LayerOMLVisible, busX0, by, busX1, by)
		doc.AddLine(standards.LayerOMLVisible, busX0, by-1.2, busX1, by-1.2)

		v := 28.0
		label := strings.ToUpper(strings.ReplaceAll(bid, "_", " "))
		if pwr != nil {
			if bObj, ok := pwr.Buses[bid]; ok && bObj != nil {
				v = finiteOr(bObj.VoltageV, bObj.NominalV)
				if v <= 0 {
					v = bObj.NominalV
				}
			}
		}
		placeNonOverlapText(
			doc, occ, standards.LayerTitleBlock,
			busX0+20.0, by+2.5, 2.7, vector.AlignLeft,
			fmt.Sprintf("%s (%.1fV)", label, v),
		)

		// Vertical bus-tie with contactor between adjacent buses.
		if i > 0 {
			prevY := busY[busOrder[i-1]]
			tieX := busX0 + 8.0
			doc.AddLine(standards.LayerIMLVisible, tieX, prevY-1.2, tieX, by)
			midTieY := 0.5 * (prevY + by)
			doc.AddRect(standards.LayerIMLVisible, tieX-3.0, midTieY-2.2, 6.0, 4.4)
			placeNonOverlapText(doc, occ, standards.LayerDimGDT, tieX+4.2, midTieY-1.1, 2.2, vector.AlignLeft, "TIE")
		}
	}
	_ = buses

	// Branch I^2t Circuit Breaker drops off Main & Essential/Avionics buses.
	// Distribute up to 10 breaker symbols cleanly across the busbar span.
	nBrk := len(breakers)
	if nBrk > 10 {
		nBrk = 10
	}
	topBrkCount := (nBrk + 1) / 2
	botBrkCount := nBrk - topBrkCount
	for i := 0; i < nBrk; i++ {
		brk := breakers[i]
		var bx, by float64
		if i < topBrkCount {
			frac := float64(i+1) / float64(topBrkCount+1)
			bx = busX0 + 28.0 + frac*(busSpan-32.0)
			by = busY["bus_main"] - 1.2
		} else {
			j := i - topBrkCount
			frac := float64(j+1) / float64(botBrkCount+1)
			bx = busX0 + 28.0 + frac*(busSpan-32.0)
			by = busY["bus_essential"] - 1.2
		}
		// Vertical drop line + thermal-magnetic arc symbol + amp rating.
		dropLen := 14.0
		doc.AddLine(standards.LayerIMLVisible, bx, by, bx, by-4.0)
		doc.AddArc(standards.LayerOMLVisible, bx, by-7.0, 3.0, -math.Pi*0.5, math.Pi*0.5)
		doc.AddLine(standards.LayerIMLVisible, bx, by-10.0, bx, by-dropLen)
		doc.AddArrowhead(standards.LayerDimGDT, bx, by-dropLen, 0, 1, 2.2, 0.7)

		shortID := compactBreakerLabel(brk.ID)
		placeNonOverlapText(
			doc, occ, standards.LayerDimGDT,
			bx, by-dropLen-3.6, 2.1, vector.AlignCenter,
			fmt.Sprintf("%s %.0fA", shortID, brk.RatedAmps),
		)
	}

	// --- Bottom Half: Bordered Electrical Load, Breaker & AWG Feeder Schedule ---
	tblCols := []vsTableCol{
		{Title: "BREAKER ID", Width: innerW * 0.21, Align: vector.AlignLeft},
		{Title: "RATE", Width: innerW * 0.09, Align: vector.AlignRight},
		{Title: "BUS", Width: innerW * 0.16, Align: vector.AlignLeft},
		{Title: "CABLE / AWG", Width: innerW * 0.21, Align: vector.AlignLeft},
		{Title: "LEN(m)", Width: innerW * 0.09, Align: vector.AlignRight},
		{Title: "dV(mV)", Width: innerW * 0.11, Align: vector.AlignRight},
		{Title: "LOAD(W)", Width: innerW * 0.13, Align: vector.AlignRight},
	}

	rows := buildPowerScheduleRows(pwr, breakers)
	drawVSTable(doc, occ, innerX0, contentBot, innerW, splitY-contentBot, "ELECTRICAL BREAKER, AWG FEEDER & LOAD SCHEDULE", tblCols, rows, 2.2)
}

func drawBatterySymbol(
	doc *vector.SheetDocument,
	occ *layout.OccupancyIndex,
	x, y, w, h float64,
	b *powernet.Battery,
) {
	doc.AddRect(standards.LayerOMLVisible, x, y, w, h)
	// Standard IEC/ASME battery cell plates on left inside box.
	px := x + 7.0
	cy := y + h*0.5
	doc.AddLine(standards.LayerOMLVisible, px, cy-5.0, px, cy+5.0)
	doc.AddLine(standards.LayerOMLVisible, px+3.5, cy-2.8, px+3.5, cy+2.8)
	doc.AddLine(standards.LayerOMLVisible, px+7.0, cy-5.0, px+7.0, cy+5.0)
	doc.AddLine(standards.LayerOMLVisible, px+10.5, cy-2.8, px+10.5, cy+2.8)

	v := finiteOr(b.TerminalV, b.NominalV)
	if v <= 0 {
		v = b.NominalV
	}
	placeNonOverlapText(
		doc, occ, standards.LayerTitleBlock,
		x+21.0, y+h-6.0, 2.4, vector.AlignLeft,
		fmt.Sprintf("%s (%s)", strings.ToUpper(b.ID), string(b.Chemistry)),
	)
	placeNonOverlapText(
		doc, occ, standards.LayerDimGDT,
		x+21.0, y+3.2, 2.2, vector.AlignLeft,
		fmt.Sprintf("%.1fV  %.0fAh  SoC %.0f%%", v, b.CapacityAh, b.SoC*100.0),
	)
}

func drawGeneratorSymbol(
	doc *vector.SheetDocument,
	occ *layout.OccupancyIndex,
	x, y, w, h float64,
	g *powernet.Generator,
) {
	doc.AddRect(standards.LayerIMLVisible, x, y, w, h)
	cx := x + 10.0
	cy := y + h*0.5
	doc.AddCircle(standards.LayerOMLVisible, cx, cy, 6.2)
	placeNonOverlapText(doc, occ, standards.LayerOMLVisible, cx, cy-1.5, 3.0, vector.AlignCenter, "G")

	v := finiteOr(g.OutputV, g.RatedV)
	if v <= 0 {
		v = g.RatedV
	}
	placeNonOverlapText(
		doc, occ, standards.LayerTitleBlock,
		x+20.0, y+h-6.0, 2.4, vector.AlignLeft,
		fmt.Sprintf("%s (%s)", strings.ToUpper(g.ID), string(g.Kind)),
	)
	placeNonOverlapText(
		doc, occ, standards.LayerDimGDT,
		x+20.0, y+3.2, 2.2, vector.AlignLeft,
		fmt.Sprintf("%.1fV  %.0fA MAX  %.0fW", v, g.MaxCurrentA, g.PowerW),
	)
}

func drawContactorInline(doc *vector.SheetDocument, x, y, w float64) {
	doc.AddCircle(standards.LayerOMLVisible, x, y, 1.0)
	doc.AddCircle(standards.LayerOMLVisible, x+w, y, 1.0)
	doc.AddLine(standards.LayerOMLVisible, x, y+1.0, x+w, y+3.2)
}

func buildPowerScheduleRows(pwr *powernet.PowerNetwork, breakers []*powernet.Breaker) [][]string {
	if pwr == nil {
		return nil
	}
	loadByBrk := make(map[string]*powernet.Load, len(pwr.Loads))
	for _, ld := range pwr.Loads {
		if ld != nil && ld.BreakerID != "" {
			loadByBrk[ld.BreakerID] = ld
		}
	}

	rows := make([][]string, 0, len(breakers))
	for _, brk := range breakers {
		busName := "BUS_MAIN"
		cableLabel := "AWG 2 ETFE"
		lenStr := "2.95"
		dvStr := "0.0"
		loadWStr := "0"

		if ld, ok := loadByBrk[brk.ID]; ok {
			busName = strings.ToUpper(ld.BusID)
			loadWStr = fmt.Sprintf("%.0f", finiteOr(ld.PowerW, ld.NominalWatts))
			if ld.CableID != "" {
				if c, ok := pwr.Cables[ld.CableID]; ok && c != nil {
					cableLabel = fmt.Sprintf("%s AWG%s", truncateASCII(strings.TrimPrefix(c.ID, "cable_"), 10), c.AWG)
					lenM := c.EffectiveLengthM()
					lenStr = fmt.Sprintf("%.2f", lenM)
					dvMV := c.VoltageDropV * 1000.0
					if dvMV <= 0 && c.ResistanceOhm > 0 && ld.CurrentA > 0 {
						dvMV = c.ResistanceOhm * ld.CurrentA * 1000.0
					}
					if dvMV <= 0 {
						if r, err := c.ComputeResistanceOhm(25.0); err == nil && r > 0 {
							iNom := ld.NominalWatts / 28.0
							dvMV = r * iNom * 1000.0
						}
					}
					dvStr = fmt.Sprintf("%.1f", dvMV)
				}
			}
		} else if brk.ID == "MASTER_BATT" {
			if c, ok := pwr.Cables["cable_batt_main"]; ok && c != nil {
				cableLabel = fmt.Sprintf("batt_main AWG%s", c.AWG)
				lenStr = fmt.Sprintf("%.2f", c.EffectiveLengthM())
				dvMV := c.VoltageDropV * 1000.0
				if dvMV <= 0 {
					if r, err := c.ComputeResistanceOhm(25.0); err == nil {
						dvMV = r * math.Max(brk.CurrentA, 40.0) * 1000.0
					}
				}
				dvStr = fmt.Sprintf("%.1f", dvMV)
			}
			loadWStr = fmt.Sprintf("%.0f", totalLoadEstimateW(pwr))
		}

		rows = append(rows, []string{
			brk.ID,
			fmt.Sprintf("%.0fA", brk.RatedAmps),
			strings.TrimPrefix(busName, "BUS_"),
			strings.ToUpper(cableLabel),
			lenStr,
			dvStr,
			loadWStr,
		})
	}
	return rows
}

// -----------------------------------------------------------------------------
// Zone B (Top-Right): Fuel & 3000 psi Hydraulic Piping Schematic
// -----------------------------------------------------------------------------

func renderZoneFluidHydraulic(
	doc *vector.SheetDocument,
	occ *layout.OccupancyIndex,
	box vector.BBox2D,
	plant *vehiclesim.VehiclePlant,
) {
	drawPanelFrame(doc, occ, box, "B. JET-A1 FUEL & 3000 PSI (210 BAR) HYDRAULIC PIPING SCHEMATIC")

	contentTop := box.MaxY - 14.0
	contentBot := box.MinY + 3.0
	innerX0 := box.MinX + 4.0
	innerX1 := box.MaxX - 4.0
	innerW := innerX1 - innerX0

	splitY := contentBot + (contentTop-contentBot)*0.48
	schemBot := splitY + 3.0
	schemTop := contentTop - 1.0

	fld := plant.Fluid
	fuelTanks := make([]*fluidnet.Tank, 0, 3)
	var centerTank *fluidnet.Tank
	var hydTank *fluidnet.Tank
	for _, tk := range sortedTanks(fld) {
		switch {
		case tk.Fluid == fluidnet.HydraulicMIL5606 || tk.Fluid == fluidnet.HydraulicSkydrol || strings.Contains(strings.ToLower(tk.ID), "hyd"):
			hydTank = tk
		case strings.HasSuffix(strings.ToLower(tk.ID), "_c"):
			centerTank = tk
		default:
			fuelTanks = append(fuelTanks, tk)
		}
	}
	if centerTank != nil {
		fuelTanks = append(fuelTanks, centerTank)
	}

	// Dashed divider separating Fuel System (left 65%) and 3000 psi Hydraulic System (right 35%).
	divX := innerX0 + innerW*0.64
	doc.AddLine(standards.LayerHidden, divX, schemBot, divX, schemTop)

	// --- Fuel Circuit (Left 64% of Schematic) ---
	placeNonOverlapText(doc, occ, standards.LayerTitleBlock, innerX0+2.0, schemTop-4.0, 2.6, vector.AlignLeft, "JET-A1 3-TANK FUEL SYSTEM")

	tankX := innerX0 + 3.0
	tankW := 68.0
	tankH := 23.0
	tankYs := []float64{schemTop - 32.0, schemTop - 62.0, schemTop - 92.0}
	for i, tk := range fuelTanks {
		if i >= 3 {
			break
		}
		ty := tankYs[i]
		drawTankSymbol(doc, occ, tankX, ty, tankW, tankH, tk)
	}

	// Electric Fuel Pumps (L & R).
	pumpX := tankX + tankW + 24.0
	pumpYTop := tankYs[0] + tankH*0.5
	pumpYBot := tankYs[1] + tankH*0.5
	if len(fuelTanks) >= 3 {
		// Connect Center tank to L/R feed header.
		cMidY := tankYs[2] + tankH*0.5
		doc.AddLine(standards.LayerIMLVisible, tankX+tankW, cMidY, tankX+tankW+10.0, cMidY)
		doc.AddLine(standards.LayerIMLVisible, tankX+tankW+10.0, cMidY, tankX+tankW+10.0, pumpYTop)
	}
	doc.AddLine(standards.LayerOMLVisible, tankX+tankW, pumpYTop, pumpX-7.0, pumpYTop)
	doc.AddLine(standards.LayerOMLVisible, tankX+tankW, pumpYBot, pumpX-7.0, pumpYBot)
	drawPumpSymbol(doc, occ, pumpX, pumpYTop, 7.0, "PUMP L", "3.6 BAR")
	drawPumpSymbol(doc, occ, pumpX, pumpYBot, 7.0, "PUMP R", "3.6 BAR")

	// Shutoff Valves (L & R).
	valX := pumpX + 34.0
	doc.AddLine(standards.LayerOMLVisible, pumpX+7.0, pumpYTop, valX-6.0, pumpYTop)
	doc.AddLine(standards.LayerOMLVisible, pumpX+7.0, pumpYBot, valX-6.0, pumpYBot)
	drawValveSymbol(doc, occ, valX, pumpYTop, 6.0, "SHUTOFF L")
	drawValveSymbol(doc, occ, valX, pumpYBot, 6.0, "SHUTOFF R")

	// Crossfeed Valve bridge between L and R engine manifolds.
	xfX := valX + 34.0
	engX := xfX + 24.0
	engW := 46.0
	doc.AddLine(standards.LayerOMLVisible, valX+6.0, pumpYTop, engX, pumpYTop)
	doc.AddLine(standards.LayerOMLVisible, valX+6.0, pumpYBot, engX, pumpYBot)
	doc.AddLine(standards.LayerIMLVisible, xfX, pumpYTop, xfX, pumpYBot)
	drawValveSymbol(doc, occ, xfX, 0.5*(pumpYTop+pumpYBot), 5.0, "XFEED")

	// Pipe callouts (22mm Ti-6Al-4V).
	placeNonOverlapText(doc, occ, standards.LayerDimGDT, valX+16.0, pumpYTop+3.0, 2.1, vector.AlignCenter, "22mm Ti-6Al-4V")
	placeNonOverlapText(doc, occ, standards.LayerDimGDT, valX+16.0, pumpYBot+3.0, 2.1, vector.AlignCenter, "22mm Ti-6Al-4V")

	// Dual Turbofan Fuel Manifolds.
	drawEngineManifoldBox(doc, occ, engX, pumpYTop-9.0, engW, 18.0, "ENG L MANIFOLD", plant, 0)
	drawEngineManifoldBox(doc, occ, engX, pumpYBot-9.0, engW, 18.0, "ENG R MANIFOLD", plant, 1)

	// --- 3000 psi Hydraulic Loop (Right 35% of Schematic) ---
	hydX0 := divX + 6.0
	hydW := innerX1 - hydX0 - 2.0
	placeNonOverlapText(doc, occ, standards.LayerTitleBlock, hydX0, schemTop-4.0, 2.6, vector.AlignLeft, "3000 PSI (210 BAR) HYDRAULIC")

	if hydTank != nil {
		drawTankSymbol(doc, occ, hydX0+4.0, schemTop-34.0, hydW-8.0, 22.0, hydTank)
	}
	hydMidX := hydX0 + hydW*0.34
	hydPumpY := schemTop - 55.0
	doc.AddLine(standards.LayerOMLVisible, hydMidX, schemTop-34.0, hydMidX, hydPumpY+7.0)
	drawPumpSymbolSideLabel(doc, occ, hydMidX, hydPumpY, 7.0, "HYD PUMP", "210 BAR / 65 LPM")

	hydManY := schemBot + 8.0
	doc.AddLine(standards.LayerOMLVisible, hydMidX, hydPumpY-7.0, hydMidX, hydManY+18.0)
	placeNonOverlapText(doc, occ, standards.LayerDimGDT, hydMidX+4.0, 0.5*(hydPumpY-7.0+hydManY+18.0)-1.0, 2.1, vector.AlignLeft, "16mm Ti-3Al-2.5V")

	// Hydraulic Actuator Manifold box.
	doc.AddRect(standards.LayerOMLVisible, hydX0+4.0, hydManY, hydW-8.0, 18.0)
	_, hydBar := resolveFluidTotals(plant)
	hydBoxMidX := hydX0 + hydW*0.5
	placeNonOverlapText(doc, occ, standards.LayerTitleBlock, hydBoxMidX, hydManY+11.5, 2.4, vector.AlignCenter, "HYD ACTUATOR MANIFOLD")
	placeNonOverlapText(doc, occ, standards.LayerDimGDT, hydBoxMidX, hydManY+4.5, 2.2, vector.AlignCenter,
		fmt.Sprintf("%.0f BAR (%.0f PSI)  MIN 120 BAR", hydBar, hydBar*14.5038))

	// --- Bottom Half: Bordered Fluid Tanks & Piping Schedule Table ---
	tblCols := []vsTableCol{
		{Title: "COMPONENT ID", Width: innerW * 0.22, Align: vector.AlignLeft},
		{Title: "TYPE / FLUID", Width: innerW * 0.19, Align: vector.AlignLeft},
		{Title: "SPEC / DIA", Width: innerW * 0.16, Align: vector.AlignLeft},
		{Title: "MASS / MATL", Width: innerW * 0.17, Align: vector.AlignLeft},
		{Title: "3D CG / MAX BAR", Width: innerW * 0.26, Align: vector.AlignLeft},
	}
	rows := buildFluidScheduleRows(fld)
	drawVSTable(doc, occ, innerX0, contentBot, innerW, splitY-contentBot, "FLUID TANKS, PUMPS, VALVES & PIPING SCHEDULE", tblCols, rows, 2.2)
}

func drawTankSymbol(
	doc *vector.SheetDocument,
	occ *layout.OccupancyIndex,
	x, y, w, h float64,
	tk *fluidnet.Tank,
) {
	doc.AddRect(standards.LayerOMLVisible, x, y, w, h)
	// Sight-glass fill level bar on the right edge so it never crosses tank text.
	gaugeW := 4.5
	gaugeX := x + w - gaugeW - 2.0
	gaugeY := y + 2.0
	gaugeH := h - 4.0
	doc.AddRect(standards.LayerDatumGrid, gaugeX, gaugeY, gaugeW, gaugeH)
	fillH := gaugeH * tk.FillFraction()
	if fillH > 0.8 {
		doc.AddHatch45Rect(standards.LayerHatch, gaugeX, gaugeY, gaugeW, fillH, 2.2)
		doc.AddLine(standards.LayerIMLVisible, gaugeX, gaugeY+fillH, gaugeX+gaugeW, gaugeY+fillH)
	}
	placeNonOverlapText(
		doc, occ, standards.LayerTitleBlock,
		x+2.5, y+h-5.8, 2.3, vector.AlignLeft,
		fmt.Sprintf("%s  %.0fL", strings.ToUpper(strings.TrimPrefix(tk.ID, "tank_")), tk.CapacityLiters),
	)
	placeNonOverlapText(
		doc, occ, standards.LayerDimGDT,
		x+2.5, y+8.5, 2.1, vector.AlignLeft,
		fmt.Sprintf("%.0f/%.0fL (%.0f KG)", tk.LevelLiters, tk.CapacityLiters, tk.MassKg()),
	)
	placeNonOverlapText(
		doc, occ, standards.LayerDimGDT,
		x+2.5, y+2.5, 2.0, vector.AlignLeft,
		fmt.Sprintf("CG(%.1f,%.1f,%.1f)m", tk.PositionM[0], tk.PositionM[1], tk.PositionM[2]),
	)
}

func drawPumpSymbol(
	doc *vector.SheetDocument,
	occ *layout.OccupancyIndex,
	cx, cy, r float64,
	label, spec string,
) {
	doc.AddCircle(standards.LayerOMLVisible, cx, cy, r)
	// Centrifugal pump impeller triangle pointing right.
	doc.AddFilledPolygon(standards.LayerOMLVisible, []math3d.Vec2{
		{X: cx - r*0.45, Y: cy - r*0.50},
		{X: cx - r*0.45, Y: cy + r*0.50},
		{X: cx + r*0.70, Y: cy},
	})
	placeNonOverlapText(doc, occ, standards.LayerTitleBlock, cx, cy+r+2.2, 2.2, vector.AlignCenter, label)
	placeNonOverlapText(doc, occ, standards.LayerDimGDT, cx, cy-r-4.5, 2.0, vector.AlignCenter, spec)
}

func drawPumpSymbolSideLabel(
	doc *vector.SheetDocument,
	occ *layout.OccupancyIndex,
	cx, cy, r float64,
	label, spec string,
) {
	doc.AddCircle(standards.LayerOMLVisible, cx, cy, r)
	// Vertical-flow hydraulic pump impeller triangle pointing down.
	doc.AddFilledPolygon(standards.LayerOMLVisible, []math3d.Vec2{
		{X: cx - r*0.50, Y: cy + r*0.45},
		{X: cx + r*0.50, Y: cy + r*0.45},
		{X: cx, Y: cy - r*0.70},
	})
	placeNonOverlapText(doc, occ, standards.LayerTitleBlock, cx+r+3.5, cy+1.4, 2.2, vector.AlignLeft, label)
	placeNonOverlapText(doc, occ, standards.LayerDimGDT, cx+r+3.5, cy-3.4, 2.0, vector.AlignLeft, spec)
}

func drawValveSymbol(
	doc *vector.SheetDocument,
	occ *layout.OccupancyIndex,
	cx, cy, s float64,
	label string,
) {
	// Standard ISO bowtie valve symbol.
	doc.AddPolyline(standards.LayerOMLVisible, []math3d.Vec2{
		{X: cx - s, Y: cy - s*0.65},
		{X: cx + s, Y: cy + s*0.65},
		{X: cx + s, Y: cy - s*0.65},
		{X: cx - s, Y: cy + s*0.65},
	}, true)
	placeNonOverlapText(doc, occ, standards.LayerDimGDT, cx, cy-s-3.8, 2.0, vector.AlignCenter, label)
}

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
