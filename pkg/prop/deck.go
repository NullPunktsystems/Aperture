package prop

import (
	"context"
	"math"

	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

// AtmoSample is the minimal zero-alloc ambient snapshot required by PropQuery
// (decoupled from pkg/atmo for parallel Wave 1 compilation; 1:1 with pkg/atmo.AtmoState).
type AtmoSample struct {
	T            float64 // Static temperature [K]
	P            float64 // Static pressure [Pa]
	Rho          float64 // Density [kg/m^3]
	SpeedOfSound float64 // [m/s]
}

// PropQuery is passed by pointer on the 6-DOF hot path (zero heap allocations).
type PropQuery struct {
	Mach        float64
	AltGeom     float64
	Atmo        AtmoSample
	PLA         float64     // [0..1] dry or [0..2] with AB
	TVPitchRad  float64     // Commanded 2D/3D pitch vectoring [rad]
	TVYawRad    float64     // Commanded 3D yaw vectoring [rad]
	BleedKgS    float64     // Customer bleed extraction [kg/s]
	ShaftPowerW float64     // Accessory shaft extraction [W]
	CGCAD       math3d.Vec3 // Instantaneous aircraft CG in CAD frame [m]
	OmegaBody   math3d.Vec3 // Body angular rate for gyroscopic torque [rad/s]
	Dt          float64     // Timestep [s] (0 = steady-state)
}

// PropState is populated in-place on the 6-DOF hot path (zero heap allocations).
type PropState struct {
	ForceBody    math3d.Vec3 // Installed net thrust vector in Body FRD [N]
	MomentBody   math3d.Vec3 // Thrust + gyroscopic moment about CG in Body FRD [N*m]
	NetThrustN   float64     // Scalar installed net thrust [N]
	GrossThrustN float64     // Scalar gross thrust [N]
	FuelFlowKgS  float64     // Total fuel burn rate [kg/s]
	TSFC         float64     // [kg/(N*s)]
	PowerW       float64     // Shaft or electrical power [W]
	N1Pct        float64
	N2Pct        float64
	ABActive     bool
	BatterySoC   float64
	Flags        uint32
}

// PropulsionModel is the runtime interface consumed by 6-DOF, trim, and mission solvers.
type PropulsionModel interface {
	Evaluate(in *PropQuery, out *PropState) error
	Reset(steady *PropQuery) error
	Clone() PropulsionModel
}

// DeckGrid specifies the (Mach, Alt, PLA) sampling axes for EngineDeck precomputation.
type DeckGrid struct {
	Machs []float64 `json:"machs"`
	AltsM []float64 `json:"alts_m"`
	PLAs  []float64 `json:"plas"`
}

// EngineDeck is a precomputed, zero-allocation 3D installed thrust & fuel-flow table
// with nonlinear asymmetric spool-lag dynamics and 2D/3D TVC resolution.
type EngineDeck struct {
	Name          string              `json:"name"`
	Nozzle        NozzleSpec          `json:"nozzle"`
	Grid          DeckGrid            `json:"grid"`
	ThrustN       []float64           `json:"thrust_n"`                 // Flat [iM * nA * nP + iA * nP + iP]
	FuelFlow      []float64           `json:"fuel_flow"`                // Flat [kg/s]
	GrossN        []float64           `json:"gross_n"`                  // Flat [N]
	TauAccelS     float64             `json:"tau_accel_s"`              // Sea-level spool-up time constant [s]
	TauDecelS     float64             `json:"tau_decel_s"`              // Sea-level spool-down time constant [s]
	TotalAircraft bool                `json:"total_aircraft,omitempty"` // True when deck already aggregates all engines
	Provenance    model.RunProvenance `json:"provenance"`

	// Runtime spool state (per instance; Clone() copies cleanly for parallel workers).
	plaActual float64
}

// ISAQuick provides a fast internal ISA 1976 T,P lookup for standalone deck generation
// without importing pkg/atmo.
func ISAQuick(altM float64) (t, p, rho float64) {
	if altM < 0 {
		altM = 0
	}
	if altM <= 11000.0 {
		t = 288.15 - 0.0065*altM
		p = 101325.0 * math.Pow(t/288.15, 5.2558797)
	} else if altM <= 20000.0 {
		t = 216.65
		p = 22632.06 * math.Exp(-9.80665*(altM-11000.0)/(287.05287*216.65))
	} else {
		t = 216.65 + 0.001*(altM-20000.0)
		p = 5474.889 * math.Pow(t/216.65, -9.80665/(287.05287*0.001))
	}
	rho = p / (287.05287 * t)
	return t, p, rho
}

// GenerateEngineDeck precomputes a 3D (Mach, Alt, PLA) installed table from a CycleConfig.
func GenerateEngineDeck(ctx context.Context, cfg CycleConfig, grid DeckGrid) (*EngineDeck, error) {
	nM, nA, nP := len(grid.Machs), len(grid.AltsM), len(grid.PLAs)
	if nM < 2 || nA < 2 || nP < 2 {
		return nil, ErrInvalidCycle
	}
	tot := nM * nA * nP
	deck := &EngineDeck{
		Name:          cfg.Name,
		Nozzle:        cfg.Nozzle,
		Grid:          grid,
		ThrustN:       make([]float64, tot),
		FuelFlow:      make([]float64, tot),
		GrossN:        make([]float64, tot),
		TauAccelS:     1.5,
		TauDecelS:     2.2,
		TotalAircraft: cfg.TotalAircraft,
		plaActual:     grid.PLAs[0],
	}
	for iM, m := range grid.Machs {
		for iA, alt := range grid.AltsM {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			default:
			}
			t0, p0, _ := ISAQuick(alt)
			for iP, pla := range grid.PLAs {
				pt, err := SolveBraytonPoint(cfg, m, t0, p0, pla, 0, 0)
				if err != nil {
					return nil, err
				}
				idx := (iM*nA+iA)*nP + iP
				deck.ThrustN[idx] = pt.InstalledN
				deck.FuelFlow[idx] = pt.FuelFlowKgS
				deck.GrossN[idx] = pt.GrossThrustN
			}
		}
	}
	return deck, nil
}

// bracketIndex finds i such that axis[i] <= x <= axis[i+1] and local fraction t in [0, 1] (zero alloc).
func bracketIndex(axis []float64, x float64) (i int, t float64) {
	n := len(axis)
	if x <= axis[0] {
		return 0, 0
	}
	if x >= axis[n-1] {
		return n - 2, 1
	}
	lo, hi := 0, n-1
	for hi-lo > 1 {
		mid := (lo + hi) >> 1
		if axis[mid] <= x {
			lo = mid
		} else {
			hi = mid
		}
	}
	t = (x - axis[lo]) / (axis[hi] - axis[lo])
	return lo, t
}

func trilinear(data []float64, nA, nP, iM, iA, iP int, tM, tA, tP float64) float64 {
	c000 := data[(iM*nA+iA)*nP+iP]
	c001 := data[(iM*nA+iA)*nP+iP+1]
	c010 := data[(iM*nA+iA+1)*nP+iP]
	c011 := data[(iM*nA+iA+1)*nP+iP+1]
	c100 := data[((iM+1)*nA+iA)*nP+iP]
	c101 := data[((iM+1)*nA+iA)*nP+iP+1]
	c110 := data[((iM+1)*nA+iA+1)*nP+iP]
	c111 := data[((iM+1)*nA+iA+1)*nP+iP+1]

	c00 := c000 + tP*(c001-c000)
	c01 := c010 + tP*(c011-c010)
	c10 := c100 + tP*(c101-c100)
	c11 := c110 + tP*(c111-c110)

	c0 := c00 + tA*(c01-c00)
	c1 := c10 + tA*(c11-c10)
	return c0 + tM*(c1-c0)
}

// Reset sets spool state immediately to steady-state for trim / initialization.
func (d *EngineDeck) Reset(steady *PropQuery) error {
	d.plaActual = steady.PLA
	return nil
}

// Clone returns an independent runtime copy sharing immutable table slices.
func (d *EngineDeck) Clone() PropulsionModel {
	cp := *d
	return &cp
}

// Evaluate performs zero-allocation installed thrust lookup, spool-lag update, and 2D/3D TVC resolution.
func (d *EngineDeck) Evaluate(in *PropQuery, out *PropState) error {
	if in.Dt <= 0 {
		d.plaActual = in.PLA
	} else {
		tau := d.TauAccelS
		if in.PLA < d.plaActual {
			tau = d.TauDecelS
		}
		if tau <= 1e-4 {
			d.plaActual = in.PLA
		} else {
			// Altitude-scaled spool lag: tau_alt = tau * sqrt(theta)/delta.
			theta := math.Max(0.5, in.Atmo.T/288.15)
			delta := math.Max(0.05, in.Atmo.P/101325.0)
			tauEff := tau * math.Sqrt(theta) / math.Pow(delta, 0.5)
			alpha := 1.0 - math.Exp(-in.Dt/tauEff)
			d.plaActual += alpha * (in.PLA - d.plaActual)
		}
	}

	iM, tM := bracketIndex(d.Grid.Machs, in.Mach)
	iA, tA := bracketIndex(d.Grid.AltsM, in.AltGeom)
	iP, tP := bracketIndex(d.Grid.PLAs, d.plaActual)
	nA, nP := len(d.Grid.AltsM), len(d.Grid.PLAs)

	netN := trilinear(d.ThrustN, nA, nP, iM, iA, iP, tM, tA, tP)
	fuelKgS := trilinear(d.FuelFlow, nA, nP, iM, iA, iP, tM, tA, tP)
	grossN := trilinear(d.GrossN, nA, nP, iM, iA, iP, tM, tA, tP)

	spoolFrac := 0.55 + 0.45*math.Min(1.0, math.Max(0.0, d.plaActual))
	fBody, mBody := ComputeThrustVectorForceMoment(
		d.Nozzle, netN, in.TVPitchRad, in.TVYawRad, in.CGCAD, in.OmegaBody, spoolFrac,
	)

	out.ForceBody = fBody
	out.MomentBody = mBody
	out.NetThrustN = netN
	out.GrossThrustN = grossN
	out.FuelFlowKgS = fuelKgS
	if netN > 1.0 {
		out.TSFC = fuelKgS / netN
	} else {
		out.TSFC = 0
	}
	out.N1Pct = 100.0 * spoolFrac
	out.N2Pct = 100.0 * (0.60 + 0.40*math.Min(1.0, d.plaActual))
	out.ABActive = d.plaActual > 1.02
	out.Flags = 0
	return nil
}
