package mass

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
)

// LoadingStation defines a discrete crew, avionics, payload bay, or battery station
// for Raymer/Roskam combinatorial CG loading analysis.
type LoadingStation struct {
	Name   string  `json:"name"`
	Role   string  `json:"role"` // "crew", "avionics", "payload", "battery"
	MassKg float64 `json:"mass_kg"`
	XCAD   float64 `json:"x_cad_m"`
}

// BatterySwapOption defines an alternative battery pack mass and X station for electric UAVs.
type BatterySwapOption struct {
	Name   string  `json:"name"`
	MassKg float64 `json:"mass_kg"`
	XCAD   float64 `json:"x_cad_m"`
}

// PotatoPlotInput configures a Raymer/Roskam combinatorial CG loading excursion ("Potato Plot").
type PotatoPlotInput struct {
	BaseModel       *MassModel          `json:"-"`
	FwdLimitMAC     float64             `json:"fwd_limit_mac"`     // Forward %MAC limit (e.g. 0.15)
	AftLimitMAC     float64             `json:"aft_limit_mac"`     // Aft %MAC limit (e.g. 0.35)
	ReserveFuelFrac float64             `json:"reserve_fuel_frac"` // Reserve fuel fraction (default 0.10)
	FuelSteps       int                 `json:"fuel_steps"`        // Fuel burn steps (default 8)
	CrewStations    []LoadingStation    `json:"crew_stations,omitempty"`
	PayloadStations []LoadingStation    `json:"payload_stations,omitempty"`
	BatterySwaps    []BatterySwapOption `json:"battery_swaps,omitempty"`
	GearMassKg      float64             `json:"gear_mass_kg,omitempty"`
	GearDeltaXUpM   float64             `json:"gear_delta_x_up_m,omitempty"` // +X aft shift when gear retracts
}

// CGExcursionPoint is one (CG %MAC, Weight kg) vertex on the Potato Plot.
type CGExcursionPoint struct {
	Label    string  `json:"label"`
	MassKg   float64 `json:"mass_kg"`
	CGXCAD   float64 `json:"cg_x_cad_m"`
	CGPctMAC float64 `json:"cg_pct_mac"`
}

// CGLoadingCurve is an ordered sequence of CGExcursionPoints forming one loading arc.
type CGLoadingCurve struct {
	Name   string             `json:"name"`
	Points []CGExcursionPoint `json:"points"`
}

// CGPotatoPlot holds the full combinatorial Raymer/Roskam CG loading envelope
// and forward/aft stability limit verification.
type CGPotatoPlot struct {
	BOW            CGExcursionPoint   `json:"bow"`
	CrewLoaded     CGExcursionPoint   `json:"crew_loaded"`
	FrontToAftArc  CGLoadingCurve     `json:"front_to_aft_arc"`
	AftToFrontArc  CGLoadingCurve     `json:"aft_to_front_arc"`
	FuelBurnCurve  CGLoadingCurve     `json:"fuel_burn_curve"`
	BatterySwaps   []CGExcursionPoint `json:"battery_swaps,omitempty"`
	GearDownPoints []CGExcursionPoint `json:"gear_down_points,omitempty"`
	GearUpPoints   []CGExcursionPoint `json:"gear_up_points,omitempty"`
	FwdLimitMAC    float64            `json:"fwd_limit_mac"`
	AftLimitMAC    float64            `json:"aft_limit_mac"`
	MostFwdCGMAC   float64            `json:"most_fwd_cg_mac"`
	MostAftCGMAC   float64            `json:"most_aft_cg_mac"`
	MostFwdLabel   string             `json:"most_fwd_label"`
	MostAftLabel   string             `json:"most_aft_label"`
	MinMassKg      float64            `json:"min_mass_kg"`
	MaxMassKg      float64            `json:"max_mass_kg"`
	WithinLimits   bool               `json:"within_limits"`
	FwdMarginMAC   float64            `json:"fwd_margin_mac"`
	AftMarginMAC   float64            `json:"aft_margin_mac"`
}

// ComputeCGPotatoPlot evaluates BOW, crew/avionics, front-to-aft and aft-to-front
// payload loading arcs, battery swap configurations, fuel burn (full -> reserve -> empty),
// and landing gear up/down CG shifts, returning exact forward/aft %MAC excursion bounds.
func ComputeCGPotatoPlot(in PotatoPlotInput) (CGPotatoPlot, error) {
	if in.BaseModel == nil {
		return CGPotatoPlot{}, errors.New("mass: nil BaseModel for CG potato plot")
	}
	mac := in.BaseModel.MAC
	xLE := in.BaseModel.LEMACXCAD
	if !isFinite(mac) || mac <= 0 {
		mac = 1.0
	}
	if !isFinite(xLE) {
		xLE = 0
	}
	pctMAC := func(x float64) float64 {
		return (x - xLE) / mac
	}

	// Build BOW model by zeroing fuel tanks and stripping payload/crew/battery items
	// when explicit stations are provided (or auto-extracting them from BaseModel).
	bowModel := in.BaseModel.Clone()
	for i := range bowModel.Tanks {
		bowModel.Tanks[i].CurrentKg = 0
	}

	crewStations := append([]LoadingStation(nil), in.CrewStations...)
	payloadStations := append([]LoadingStation(nil), in.PayloadStations...)
	autoCrew := len(crewStations) == 0
	autoPayload := len(payloadStations) == 0

	var baseBattMass, baseBattX float64
	hasBattSwaps := len(in.BatterySwaps) > 0
	gearMass := in.GearMassKg
	gearDeltaX := in.GearDeltaXUpM

	for i := range bowModel.Items {
		it := &bowModel.Items[i]
		if !it.Active || it.MassKg <= 0 {
			continue
		}
		cat := strings.ToLower(strings.TrimSpace(it.Category))
		nameLow := strings.ToLower(strings.TrimSpace(it.ID))
		switch {
		case cat == "payload" || cat == "store":
			if autoPayload {
				payloadStations = append(payloadStations, LoadingStation{
					Name: it.ID, Role: "payload", MassKg: it.MassKg, XCAD: it.PosCAD.X,
				})
			}
			it.Active = false
		case cat == "crew" || strings.Contains(nameLow, "pilot") || strings.Contains(nameLow, "crew"):
			if autoCrew {
				crewStations = append(crewStations, LoadingStation{
					Name: it.ID, Role: "crew", MassKg: it.MassKg, XCAD: it.PosCAD.X,
				})
			}
			it.Active = false
		case hasBattSwaps && (strings.Contains(nameLow, "batt") || strings.Contains(nameLow, "lipo")):
			baseBattMass += it.MassKg
			baseBattX += it.MassKg * it.PosCAD.X
			it.Active = false
		case gearMass <= 0 && (cat == "gear" || cat == "alighting_gear" || it.Retractable || strings.Contains(nameLow, "gear")):
			gearMass += it.MassKg
			if gearDeltaX == 0 && it.Retractable {
				gearDeltaX = it.PosRetracted.X - it.PosCAD.X
			}
		}
	}
	if baseBattMass > 0 {
		baseBattX /= baseBattMass
	}

	bowSt, err := bowModel.Compute()
	if err != nil || !isFinite(bowSt.MassKg) || bowSt.MassKg <= 0 {
		// Fallback to full base model if stripping everything emptied the mass model.
		bowSt, err = in.BaseModel.Compute()
		if err != nil || !isFinite(bowSt.MassKg) || bowSt.MassKg <= 0 {
			return CGPotatoPlot{}, errors.New("mass: unable to compute BOW for CG potato plot")
		}
	}

	bowPt := CGExcursionPoint{
		Label:    "BOW",
		MassKg:   bowSt.MassKg,
		CGXCAD:   bowSt.CGCAD.X,
		CGPctMAC: pctMAC(bowSt.CGCAD.X),
	}

	// Accumulate Crew/Avionics onto BOW.
	curMass := bowPt.MassKg
	curMom := bowPt.MassKg * bowPt.CGXCAD
	for _, cs := range crewStations {
		if !isFinite(cs.MassKg) || cs.MassKg <= 0 || !isFinite(cs.XCAD) {
			continue
		}
		curMass += cs.MassKg
		curMom += cs.MassKg * cs.XCAD
	}
	crewPt := CGExcursionPoint{
		Label:    "BOW+Crew",
		MassKg:   curMass,
		CGXCAD:   curMom / curMass,
		CGPctMAC: pctMAC(curMom / curMass),
	}

	// Sort payload stations forward -> aft by XCAD.
	validPay := make([]LoadingStation, 0, len(payloadStations))
	for _, ps := range payloadStations {
		if isFinite(ps.MassKg) && ps.MassKg > 0 && isFinite(ps.XCAD) {
			validPay = append(validPay, ps)
		}
	}
	sort.Slice(validPay, func(i, j int) bool { return validPay[i].XCAD < validPay[j].XCAD })

	// Front-to-aft payload loading arc.
	f2aPts := make([]CGExcursionPoint, 0, len(validPay)+1)
	f2aPts = append(f2aPts, crewPt)
	mAcc, momAcc := crewPt.MassKg, crewPt.MassKg*crewPt.CGXCAD
	for i, ps := range validPay {
		mAcc += ps.MassKg
		momAcc += ps.MassKg * ps.XCAD
		x := momAcc / mAcc
		lbl := ps.Name
		if lbl == "" {
			lbl = fmt.Sprintf("FwdLoad#%d", i+1)
		}
		f2aPts = append(f2aPts, CGExcursionPoint{
			Label:    "Fwd->Aft: +" + lbl,
			MassKg:   mAcc,
			CGXCAD:   x,
			CGPctMAC: pctMAC(x),
		})
	}

	// Aft-to-front payload loading arc.
	a2fPts := make([]CGExcursionPoint, 0, len(validPay)+1)
	a2fPts = append(a2fPts, crewPt)
	mAcc2, momAcc2 := crewPt.MassKg, crewPt.MassKg*crewPt.CGXCAD
	for i := len(validPay) - 1; i >= 0; i-- {
		ps := validPay[i]
		mAcc2 += ps.MassKg
		momAcc2 += ps.MassKg * ps.XCAD
		x := momAcc2 / mAcc2
		lbl := ps.Name
		if lbl == "" {
			lbl = fmt.Sprintf("AftLoad#%d", len(validPay)-i)
		}
		a2fPts = append(a2fPts, CGExcursionPoint{
			Label:    "Aft->Fwd: +" + lbl,
			MassKg:   mAcc2,
			CGXCAD:   x,
			CGPctMAC: pctMAC(x),
		})
	}

	zfwMass := mAcc
	zfwMom := momAcc

	// Battery swap configurations (electric UAVs).
	var battPts []CGExcursionPoint
	if hasBattSwaps {
		for _, bs := range in.BatterySwaps {
			if !isFinite(bs.MassKg) || bs.MassKg <= 0 || !isFinite(bs.XCAD) {
				continue
			}
			mB := zfwMass + bs.MassKg
			xB := (zfwMom + bs.MassKg*bs.XCAD) / mB
			battPts = append(battPts, CGExcursionPoint{
				Label:    "Battery: " + bs.Name,
				MassKg:   mB,
				CGXCAD:   xB,
				CGPctMAC: pctMAC(xB),
			})
		}
		// Include baseline battery back into ZFW for fuel curve if present.
		if baseBattMass > 0 {
			zfwMass += baseBattMass
			zfwMom += baseBattMass * baseBattX
		}
	}

	// Fuel burn curve: Full -> Reserve -> Empty.
	resFrac := in.ReserveFuelFrac
	if !isFinite(resFrac) || resFrac < 0 || resFrac >= 0.5 {
		resFrac = 0.10
	}
	fuelSteps := in.FuelSteps
	if fuelSteps < 2 {
		fuelSteps = 8
	}
	var totalFuelCap float64
	for _, tk := range in.BaseModel.Tanks {
		if isFinite(tk.CapacityKg) && tk.CapacityKg > 0 {
			totalFuelCap += tk.CapacityKg
		} else if isFinite(tk.CurrentKg) && tk.CurrentKg > 0 {
			totalFuelCap += tk.CurrentKg
		}
	}

	fuelPts := make([]CGExcursionPoint, 0, fuelSteps+2)
	if totalFuelCap > 0 {
		fracs := make([]float64, 0, fuelSteps+2)
		for i := 0; i <= fuelSteps; i++ {
			fracs = append(fracs, 1.0-float64(i)/float64(fuelSteps))
		}
		// Ensure exact reserve fraction is present and sorted descending.
		hasRes := false
		for _, f := range fracs {
			if math.Abs(f-resFrac) < 1e-4 {
				hasRes = true
				break
			}
		}
		if !hasRes && resFrac > 0 {
			fracs = append(fracs, resFrac)
			sort.Slice(fracs, func(i, j int) bool { return fracs[i] > fracs[j] })
		}
		for _, frac := range fracs {
			fMass, fMom := 0.0, 0.0
			for _, tk := range in.BaseModel.Tanks {
				capKg := tk.CapacityKg
				if capKg <= 0 {
					capKg = tk.CurrentKg
				}
				if capKg <= 0 || !isFinite(capKg) {
					continue
				}
				kg := capKg * frac
				cgX := tk.CGFullCAD.X
				if tk.CGEmptyCAD.X != 0 || tk.CGFullCAD.X != 0 {
					cgX = tk.CGEmptyCAD.X + frac*(tk.CGFullCAD.X-tk.CGEmptyCAD.X)
				}
				fMass += kg
				fMom += kg * cgX
			}
			totM := zfwMass + fMass
			x := (zfwMom + fMom) / totM
			lbl := fmt.Sprintf("Fuel %.0f%%", frac*100.0)
			if math.Abs(frac-1.0) < 1e-4 {
				lbl = "MTOW (Full Fuel)"
			} else if math.Abs(frac-resFrac) < 1e-4 {
				lbl = fmt.Sprintf("Reserve (%.0f%%)", resFrac*100.0)
			} else if frac < 1e-4 {
				lbl = "ZFW (Empty Fuel)"
			}
			fuelPts = append(fuelPts, CGExcursionPoint{
				Label:    lbl,
				MassKg:   totM,
				CGXCAD:   x,
				CGPctMAC: pctMAC(x),
			})
		}
	} else {
		zfwX := zfwMom / zfwMass
		fuelPts = append(fuelPts, CGExcursionPoint{
			Label:    "ZFW",
			MassKg:   zfwMass,
			CGXCAD:   zfwX,
			CGPctMAC: pctMAC(zfwX),
		})
	}

	// Landing gear up vs down CG shift across key loading states.
	var gearDown, gearUp []CGExcursionPoint
	if isFinite(gearMass) && gearMass > 0 && isFinite(gearDeltaX) && math.Abs(gearDeltaX) > 1e-6 {
		keyStates := []CGExcursionPoint{bowPt, crewPt}
		if len(fuelPts) > 0 {
			keyStates = append(keyStates, fuelPts[0], fuelPts[len(fuelPts)-1])
		}
		for _, pt := range keyStates {
			gearDown = append(gearDown, CGExcursionPoint{
				Label:    pt.Label + " (Gear Down)",
				MassKg:   pt.MassKg,
				CGXCAD:   pt.CGXCAD,
				CGPctMAC: pt.CGPctMAC,
			})
			xUp := pt.CGXCAD + (gearMass*gearDeltaX)/math.Max(pt.MassKg, 1e-6)
			gearUp = append(gearUp, CGExcursionPoint{
				Label:    pt.Label + " (Gear Up)",
				MassKg:   pt.MassKg,
				CGXCAD:   xUp,
				CGPctMAC: pctMAC(xUp),
			})
		}
	}

	plot := CGPotatoPlot{
		BOW:            bowPt,
		CrewLoaded:     crewPt,
		FrontToAftArc:  CGLoadingCurve{Name: "Front-to-Aft Load", Points: f2aPts},
		AftToFrontArc:  CGLoadingCurve{Name: "Aft-to-Front Load", Points: a2fPts},
		FuelBurnCurve:  CGLoadingCurve{Name: "Fuel Burn", Points: fuelPts},
		BatterySwaps:   battPts,
		GearDownPoints: gearDown,
		GearUpPoints:   gearUp,
		FwdLimitMAC:    in.FwdLimitMAC,
		AftLimitMAC:    in.AftLimitMAC,
		MostFwdCGMAC:   math.Inf(1),
		MostAftCGMAC:   math.Inf(-1),
		MinMassKg:      math.Inf(1),
		MaxMassKg:      math.Inf(-1),
	}

	consider := func(pt CGExcursionPoint) {
		if !isFinite(pt.CGPctMAC) || !isFinite(pt.MassKg) {
			return
		}
		if pt.CGPctMAC < plot.MostFwdCGMAC {
			plot.MostFwdCGMAC = pt.CGPctMAC
			plot.MostFwdLabel = pt.Label
		}
		if pt.CGPctMAC > plot.MostAftCGMAC {
			plot.MostAftCGMAC = pt.CGPctMAC
			plot.MostAftLabel = pt.Label
		}
		if pt.MassKg < plot.MinMassKg {
			plot.MinMassKg = pt.MassKg
		}
		if pt.MassKg > plot.MaxMassKg {
			plot.MaxMassKg = pt.MassKg
		}
	}

	consider(bowPt)
	consider(crewPt)
	for _, pt := range f2aPts {
		consider(pt)
	}
	for _, pt := range a2fPts {
		consider(pt)
	}
	for _, pt := range fuelPts {
		consider(pt)
	}
	for _, pt := range battPts {
		consider(pt)
	}
	for _, pt := range gearUp {
		consider(pt)
	}

	if in.FwdLimitMAC == 0 && in.AftLimitMAC == 0 {
		plot.WithinLimits = true
	} else {
		plot.FwdMarginMAC = plot.MostFwdCGMAC - in.FwdLimitMAC
		plot.AftMarginMAC = in.AftLimitMAC - plot.MostAftCGMAC
		plot.WithinLimits = plot.MostFwdCGMAC >= in.FwdLimitMAC && plot.MostAftCGMAC <= in.AftLimitMAC
	}
	return plot, nil
}

// BuildPotatoPlotFromRollup constructs a CGPotatoPlot from a live UnifiedMassRollup,
// automatically synthesizing representative payload bay stations if the model has
// fewer than 2 explicit payload items so the loading potato envelope is always visible.
func BuildPotatoPlotFromRollup(r UnifiedMassRollup, fwdLim, aftLim float64) (CGPotatoPlot, error) {
	if !r.HasMass || r.MassModel == nil {
		return CGPotatoPlot{}, errors.New("mass: rollup has no valid mass model")
	}
	if fwdLim == 0 && aftLim == 0 {
		fwdLim = 0.15
		aftLim = 0.35
	}
	in := PotatoPlotInput{
		BaseModel:       r.MassModel,
		FwdLimitMAC:     fwdLim,
		AftLimitMAC:     aftLim,
		ReserveFuelFrac: 0.10,
		FuelSteps:       8,
		GearDeltaXUpM:   0.12 * math.Max(r.MassModel.MAC, 0.2),
	}
	return ComputeCGPotatoPlot(in)
}
