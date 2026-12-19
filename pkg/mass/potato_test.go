package mass

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestComputeCGPotatoPlotCombinatorialExcursion(t *testing.T) {
	mm := &MassModel{
		MAC:       2.0,
		LEMACXCAD: 3.5, // 25% MAC = 4.0 m
		Items: []MassItem{
			{ID: "Airframe", Category: "structure", MassKg: 700.0, PosCAD: math3d.Vec3{X: 4.50}, Active: true},
			{ID: "Engine", Category: "propulsion", MassKg: 180.0, PosCAD: math3d.Vec3{X: 2.20}, Active: true},
			{ID: "Avionics", Category: "systems", MassKg: 40.0, PosCAD: math3d.Vec3{X: 3.10}, Active: true},
			{ID: "Main Gear", Category: "gear", MassKg: 50.0, PosCAD: math3d.Vec3{X: 4.60}, Active: true},
		},
		Tanks: []FuelTank{
			{ID: "Wing Tanks", CapacityKg: 220.0, CurrentKg: 220.0, CGFullCAD: math3d.Vec3{X: 4.65}, CGEmptyCAD: math3d.Vec3{X: 4.60}},
		},
	}

	plot, err := ComputeCGPotatoPlot(PotatoPlotInput{
		BaseModel:       mm,
		FwdLimitMAC:     0.05,
		AftLimitMAC:     0.35,
		ReserveFuelFrac: 0.10,
		FuelSteps:       6,
		CrewStations: []LoadingStation{
			{Name: "Pilot", Role: "crew", MassKg: 85.0, XCAD: 3.40},
		},
		PayloadStations: []LoadingStation{
			{Name: "Fwd Bay", Role: "payload", MassKg: 90.0, XCAD: 3.60},
			{Name: "Mid Bay", Role: "payload", MassKg: 90.0, XCAD: 4.50},
			{Name: "Aft Bay", Role: "payload", MassKg: 90.0, XCAD: 5.50},
		},
		GearMassKg:    50.0,
		GearDeltaXUpM: 0.40, // Gear retracts aft by 0.40 m
	})
	if err != nil {
		t.Fatalf("ComputeCGPotatoPlot failed: %v", err)
	}

	// Front-to-aft and aft-to-front arcs must start at CrewLoaded and end at identical ZFW.
	if len(plot.FrontToAftArc.Points) != 4 || len(plot.AftToFrontArc.Points) != 4 {
		t.Fatalf("expected 4 points per payload arc, got f2a=%d a2f=%d",
			len(plot.FrontToAftArc.Points), len(plot.AftToFrontArc.Points))
	}
	f2aEnd := plot.FrontToAftArc.Points[len(plot.FrontToAftArc.Points)-1]
	a2fEnd := plot.AftToFrontArc.Points[len(plot.AftToFrontArc.Points)-1]
	if math.Abs(f2aEnd.MassKg-a2fEnd.MassKg) > 1e-9 || math.Abs(f2aEnd.CGPctMAC-a2fEnd.CGPctMAC) > 1e-9 {
		t.Fatalf("loading arcs must converge at ZFW: f2a=%+v a2f=%+v", f2aEnd, a2fEnd)
	}

	// Mid-loading front-to-aft must be strictly forward of aft-to-front.
	if plot.FrontToAftArc.Points[1].CGPctMAC >= plot.AftToFrontArc.Points[1].CGPctMAC {
		t.Fatalf("expected front-to-aft intermediate CG (%.3f) < aft-to-front (%.3f)",
			plot.FrontToAftArc.Points[1].CGPctMAC, plot.AftToFrontArc.Points[1].CGPctMAC)
	}

	// Gear-up CG must shift aft relative to gear-down.
	if len(plot.GearUpPoints) == 0 || len(plot.GearDownPoints) != len(plot.GearUpPoints) {
		t.Fatalf("expected gear up/down points, got up=%d down=%d", len(plot.GearUpPoints), len(plot.GearDownPoints))
	}
	if plot.GearUpPoints[0].CGPctMAC <= plot.GearDownPoints[0].CGPctMAC {
		t.Fatalf("expected gear-up aft shift: up=%.4f <= down=%.4f",
			plot.GearUpPoints[0].CGPctMAC, plot.GearDownPoints[0].CGPctMAC)
	}

	// Verify excursion bounds envelope all points.
	if plot.MostFwdCGMAC >= plot.MostAftCGMAC {
		t.Fatalf("expected non-zero CG excursion, got fwd=%.4f aft=%.4f", plot.MostFwdCGMAC, plot.MostAftCGMAC)
	}
	if !plot.WithinLimits {
		t.Fatalf("expected within limits [0.05, 0.35], got [%.3f, %.3f] (%s .. %s)",
			plot.MostFwdCGMAC, plot.MostAftCGMAC, plot.MostFwdLabel, plot.MostAftLabel)
	}
}

func TestComputeCGPotatoPlotElectricUAVBatterySwapsAndLimitViolation(t *testing.T) {
	uav := &MassModel{
		MAC:       0.20,
		LEMACXCAD: 0.40,
		Items: []MassItem{
			{ID: "Airframe", Category: "structure", MassKg: 1.10, PosCAD: math3d.Vec3{X: 0.46}, Active: true},
			{ID: "Motor", Category: "propulsion", MassKg: 0.18, PosCAD: math3d.Vec3{X: 0.12}, Active: true},
			{ID: "LiPo 4S", Category: "systems", MassKg: 0.42, PosCAD: math3d.Vec3{X: 0.42}, Active: true},
		},
	}

	plot, err := ComputeCGPotatoPlot(PotatoPlotInput{
		BaseModel:   uav,
		FwdLimitMAC: 0.15,
		AftLimitMAC: 0.35,
		BatterySwaps: []BatterySwapOption{
			{Name: "Light 3S Fwd", MassKg: 0.25, XCAD: 0.30},
			{Name: "Heavy 6S Aft", MassKg: 0.75, XCAD: 0.62},
		},
	})
	if err != nil {
		t.Fatalf("ComputeCGPotatoPlot UAV failed: %v", err)
	}
	if len(plot.BatterySwaps) != 2 {
		t.Fatalf("expected 2 battery swap points, got %d", len(plot.BatterySwaps))
	}
	if plot.WithinLimits {
		t.Fatalf("expected extreme heavy aft battery swap to breach aft limit 0.35, got max=%.3f", plot.MostAftCGMAC)
	}
	if plot.AftMarginMAC >= 0 {
		t.Fatalf("expected negative aft margin on breach, got %.4f", plot.AftMarginMAC)
	}
}
