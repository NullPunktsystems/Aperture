// Package bridge couples Aperture's real atmosphere (pkg/atmo), aerodynamic
// database (pkg/aero/db), propulsion decks (pkg/prop), mass properties
// (pkg/mass), 6-DOF flight dynamics (pkg/flight), Fly-By-Wire FCS (pkg/fcs),
// and mission/E-M performance (pkg/mission) into a single runnable aircraft.
package bridge

import (
	"errors"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/aero/db"
	"github.com/NullPunktsystems/Aperture/pkg/aero/geombridge"
	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	"github.com/NullPunktsystems/Aperture/pkg/fcs"
	"github.com/NullPunktsystems/Aperture/pkg/flight"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/mass"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/mission"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/prop"
)

// AtmoAdapter wraps pkg/atmo.Atmosphere + optional SteadyWindShear & Turbulence
// into flight.AtmoProvider with zero heap allocations on the hot path.
type AtmoAdapter struct {
	Atmo  atmo.Atmosphere
	Shear atmo.SteadyWindShear
	Turb  *atmo.Turbulence
	Dt    float64 // Nominal timestep for turbulence stepping
}

// NewAtmoAdapter creates an ISA 1976 AtmoAdapter with optional turbulence.
func NewAtmoAdapter(a atmo.Atmosphere, turb *atmo.Turbulence) *AtmoAdapter {
	if a == nil {
		a = atmo.DefaultISA()
	}
	return &AtmoAdapter{Atmo: a, Turb: turb, Dt: 0.01}
}

func (a *AtmoAdapter) Sample(altGeom float64) flight.AtmoState {
	s := a.Atmo.Sample(altGeom)
	return flight.AtmoState{
		T: s.T, P: s.P, Rho: s.Rho, SpeedOfSound: s.SpeedOfSound,
		Mu: s.Mu, AltGeopot: s.AltGeopot,
	}
}

func (a *AtmoAdapter) Wind(_ float64, altAGL, tas, span float64) flight.WindSample {
	w := a.Shear.Sample(altAGL)
	var g [3]float64
	if a.Turb != nil && a.Dt > 0 && tas > 1.0 {
		ts := a.Turb.Step(a.Dt, tas, altAGL, span)
		w[0] += ts.WindNED[0]
		w[1] += ts.WindNED[1]
		w[2] += ts.WindNED[2]
		g = ts.GustRatesBody
	}
	return flight.WindSample{
		WindNED:       math3d.Vec3{X: w[0], Y: w[1], Z: w[2]},
		GustRatesBody: math3d.Vec3{X: g[0], Y: g[1], Z: g[2]},
	}
}

// AeroDBAdapter wraps *pkg/aero/db.AeroDB into flight.AeroProvider (0 allocs/op).
type AeroDBAdapter struct {
	DB *db.AeroDB
	q  db.AeroQuery
	c  db.AeroCoeffs
}

func NewAeroDBAdapter(adb *db.AeroDB) *AeroDBAdapter {
	return &AeroDBAdapter{DB: adb}
}

func (a *AeroDBAdapter) RefGeom() model.ReferenceGeom {
	if a == nil || a.DB == nil {
		return model.ReferenceGeom{}
	}
	return model.ReferenceGeom{
		SRef:   a.DB.Ref.SRef,
		BRef:   a.DB.Ref.BRef,
		CRef:   a.DB.Ref.CRef,
		MRCCAD: a.DB.Ref.MRCCAD,
	}
}

func (a *AeroDBAdapter) Lookup(in *flight.AeroQuery, out *flight.AeroCoeffs) error {
	if a == nil || a.DB == nil || in == nil || out == nil {
		return errors.New("flight/bridge: nil AeroDBAdapter, query, or output")
	}
	a.q.Mach = in.Mach
	a.q.Alpha = in.Alpha
	a.q.Beta = in.Beta
	a.q.Re = in.Re
	a.q.PHat = in.PHat
	a.q.QHat = in.QHat
	a.q.RHat = in.RHat
	a.q.AlphaDotHat = in.AlphaDotHat
	a.q.BetaDotHat = in.BetaDotHat
	a.q.Controls = in.Controls
	a.q.HeightAGL = in.HeightAGL
	if err := a.DB.Lookup(&a.q, &a.c); err != nil {
		return err
	}
	out.CL, out.CD, out.CY = a.c.CL, a.c.CD, a.c.CY
	out.CX, out.CYBody, out.CZ = a.c.CX, a.c.CYBody, a.c.CZ
	out.Cl, out.Cm, out.Cn = a.c.Cl, a.c.Cm, a.c.Cn
	out.HingeMoments = a.c.HingeMoments
	out.Flags = a.c.Flags
	return nil
}

// CoupledAircraft integrates a full AircraftModel with real AeroDB, PropulsionModel,
// MassModel, 6-DOF kernel, and optional compiled Fly-By-Wire FCS.
type CoupledAircraft struct {
	Model        *model.AircraftModel
	AeroDB       *db.AeroDB
	Atmo         *AtmoAdapter
	Prop         prop.PropulsionModel
	Mass         *mass.MassModel
	Inertia      mass.InertiaState
	Sim          *flight.Aircraft6DOF
	FCS          *fcs.CompiledFCS
	EnvLimits    fcs.EnvelopeLimits
	TrimControls [model.NumControlSlots]float64
}

// SetTrimControls sets the nominal trim control deflections added as bias in StepClosedLoop.
func (c *CoupledAircraft) SetTrimControls(ctrls [model.NumControlSlots]float64) {
	c.TrimControls = ctrls
}

// BuildMassModelFromAircraft converts model.AircraftModel.Mass into a runnable mass.MassModel.
func BuildMassModelFromAircraft(m *model.AircraftModel) *mass.MassModel {
	return BuildMassModelWithHardware(m, nil)
}

// BuildMassModelWithHardware converts an AircraftModel and optional HardwareLayout
// into a runnable mass.MassModel. When m.MassItems is empty and hw has installed
// items with built-up total mass > 1 kg, it uses hardware.ComputeBuiltUpMass for
// real total mass, CG, and inertia instead of the 1000 kg default fallback.
func BuildMassModelWithHardware(m *model.AircraftModel, hw *hardware.HardwareLayout) *mass.MassModel {
	if m == nil {
		return &mass.MassModel{
			MAC: 1.0,
			Items: []mass.MassItem{{
				ID: "default", MassKg: 1000,
				LocalI: math3d.Mat3{1000, 0, 0, 0, 1500, 0, 0, 0, 2200}, Active: true,
			}},
		}
	}
	mm := &mass.MassModel{
		MAC:       m.Ref.CRef,
		LEMACXCAD: m.Ref.MRCCAD.X - 0.25*m.Ref.CRef,
		GearPos:   0,
	}
	for _, it := range m.MassItems {
		totalKg := it.MassKg
		if it.FuelMassKg > 0 {
			totalKg += it.FuelMassKg
		}
		mm.Items = append(mm.Items, mass.MassItem{
			ID:       it.ID,
			Category: it.Category,
			MassKg:   totalKg,
			PosCAD:   it.CGCAD,
			LocalI:   it.InertiaKgM2,
			Active:   true,
		})
	}
	if len(mm.Items) == 0 && hw != nil && len(hw.Items) > 0 {
		rep := hardware.ComputeBuiltUpMass(m, hw, "")
		if !math.IsNaN(rep.TotalMassKg) && !math.IsInf(rep.TotalMassKg, 0) && rep.TotalMassKg > 1.0 &&
			!math.IsNaN(rep.CG.X) && !math.IsInf(rep.CG.X, 0) &&
			!math.IsNaN(rep.CG.Y) && !math.IsInf(rep.CG.Y, 0) &&
			!math.IsNaN(rep.CG.Z) && !math.IsInf(rep.CG.Z, 0) {
			localI := builtUpInertiaTensor(m, rep)
			mm.Items = append(mm.Items, mass.MassItem{
				ID:       "built_up_hardware",
				Category: "built_up",
				MassKg:   rep.TotalMassKg,
				PosCAD:   rep.CG,
				LocalI:   localI,
				Active:   true,
			})
		}
	}
	if len(mm.Items) == 0 {
		// Fallback unit inertia if model has no explicit mass items or installed hardware.
		mm.Items = []mass.MassItem{{
			ID: "default", MassKg: 1000, PosCAD: m.Ref.MRCCAD,
			LocalI: math3d.Mat3{1000, 0, 0, 0, 1500, 0, 0, 0, 2200}, Active: true,
		}}
	}
	return mm
}

func builtUpInertiaTensor(m *model.AircraftModel, rep hardware.BuiltUpMassReport) math3d.Mat3 {
	if !math.IsNaN(rep.Ixx) && !math.IsInf(rep.Ixx, 0) && rep.Ixx > 1.0 &&
		!math.IsNaN(rep.Iyy) && !math.IsInf(rep.Iyy, 0) && rep.Iyy > 1.0 &&
		!math.IsNaN(rep.Izz) && !math.IsInf(rep.Izz, 0) && rep.Izz > 1.0 &&
		!math.IsNaN(rep.Ixz) && !math.IsInf(rep.Ixz, 0) {
		cand := math3d.Mat3{
			rep.Ixx, 0, -rep.Ixz,
			0, rep.Iyy, 0,
			-rep.Ixz, 0, rep.Izz,
		}
		if _, err := cand.Inv(); err == nil {
			return cand
		}
	}
	span := math.Max(4.0, m.Ref.BRef)
	length := math.Max(span, 3.0*math.Max(0.5, m.Ref.CRef))
	for _, f := range m.Geometry.Fuselages {
		if len(f.Sections) >= 2 {
			fLen := math.Abs(f.Sections[len(f.Sections)-1].StationX - f.Sections[0].StationX)
			if fLen > length {
				length = fLen
			}
		}
	}
	ixx := rep.TotalMassKg * math.Pow(0.18*span, 2)
	iyy := rep.TotalMassKg * math.Pow(0.25*length, 2)
	izz := rep.TotalMassKg * math.Pow(0.30*span, 2)
	return math3d.Mat3{
		ixx, 0, 0,
		0, iyy, 0,
		0, 0, izz,
	}
}

// NewCoupledAircraft wires all real Aperture physics engines for m into a CoupledAircraft.
func NewCoupledAircraft(
	m *model.AircraftModel,
	aeroDB *db.AeroDB,
	engineDeck prop.PropulsionModel,
	fcsGraph *fcs.FCSGraph,
) (*CoupledAircraft, error) {
	if m == nil || aeroDB == nil {
		return nil, errors.New("flight/bridge: AircraftModel and AeroDB are required")
	}
	mm := BuildMassModelFromAircraft(m)
	inert, err := mm.Compute()
	if err != nil {
		return nil, err
	}
	atmoAd := NewAtmoAdapter(atmo.DefaultISA(), nil)
	aeroAd := NewAeroDBAdapter(aeroDB)

	var compiled *fcs.CompiledFCS
	if fcsGraph != nil {
		compiled, err = fcs.Compile(fcsGraph)
		if err != nil {
			return nil, err
		}
	}

	ac6 := &flight.Aircraft6DOF{
		Aero:     aeroAd,
		Atmo:     atmoAd,
		Prop:     engineDeck,
		MassKg:   inert.MassKg,
		CGCAD:    inert.CGCAD,
		IBody:    inert.I,
		IInvBody: inert.IInv,
	}
	envLim := fcs.EnvelopeLimits{
		AlphaMaxRad: 25.0 * math.Pi / 180.0,
		AlphaMinRad: -10.0 * math.Pi / 180.0,
		NzMax:       9.0,
		NzMin:       -3.0,
		RollRateMax: 4.0,
		VmoMS:       380.0,
	}
	if m.Meta.Classification == "airliner" || m.Meta.Classification == "ga" {
		envLim.NzMax, envLim.NzMin, envLim.AlphaMaxRad = 3.5, -1.5, 15.0*math.Pi/180.0
	}

	return &CoupledAircraft{
		Model:     m,
		AeroDB:    aeroDB,
		Atmo:      atmoAd,
		Prop:      engineDeck,
		Mass:      mm,
		Inertia:   inert,
		Sim:       ac6,
		FCS:       compiled,
		EnvLimits: envLim,
	}, nil
}

// TrimAndAudit runs coupled 6-DOF trim, 12-state Jacobian linearization, and MIL-STD-1797A HQ evaluation.
func (c *CoupledAircraft) TrimAndAudit(req flight.TrimRequest) (*flight.TrimResult, *flight.LinearModel, *flight.HQReport, error) {
	if c == nil || c.Sim == nil || c.Model == nil || c.AeroDB == nil {
		return nil, nil, nil, errors.New("flight/bridge: incomplete CoupledAircraft")
	}
	tr, err := flight.SolveTrim(c.Sim, req)
	if err != nil {
		return nil, nil, nil, err
	}
	c.TrimControls = tr.Input.Controls
	lm := flight.Linearize12(c.Sim, tr.State, tr.Input)
	var atmoSt flight.AtmoState
	if c.Atmo != nil {
		atmoSt = c.Atmo.Sample(req.AltM)
	} else {
		atmoSt = flight.StandardAtmo{}.Sample(req.AltM)
	}
	qbar := 0.5 * atmoSt.Rho * req.TAS * req.TAS
	// Estimate n/alpha from linearized Z_w ~ -q*S*CLa/(m*V) -> n/alpha = q*S*CLa / W.
	var q1, q2 db.AeroQuery
	var c1, c2 db.AeroCoeffs
	aSound := math.Max(atmoSt.SpeedOfSound, 1.0)
	q1.Mach, q1.Alpha = req.TAS/aSound, tr.AlphaRad-0.01
	q2.Mach, q2.Alpha = q1.Mach, tr.AlphaRad+0.01
	_ = c.AeroDB.Lookup(&q1, &c1)
	_ = c.AeroDB.Lookup(&q2, &c2)
	clAlpha := (c2.CL - c1.CL) / 0.02
	massKg := math.Max(c.Inertia.MassKg, 1.0)
	nOverAlpha := qbar * c.Model.Ref.SRef * math.Max(clAlpha, 1.0) / (massKg * 9.80665)

	hq, err := flight.EvaluateFlyingQualities(lm, nOverAlpha)
	return tr, lm, hq, err
}

func finiteOrZero(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return v
}

func clampFinite(v, lo, hi float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	if lo > hi {
		lo, hi = hi, lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func (c *CoupledAircraft) controlSlotLimits(slot model.ControlSlot) (float64, float64) {
	const defaultLim = 0.55 // ~31.5 deg fallback physical stop
	if c == nil || c.Model == nil {
		return -defaultLim, defaultLim
	}
	var lo, hi float64
	found := false
	for _, cs := range c.Model.Geometry.Controls {
		match := false
		switch slot {
		case model.SlotElevator:
			match = cs.Type == "elevator" || cs.Type == "stabilator" || cs.Type == "canard" || cs.Type == "elevon"
		case model.SlotAileron:
			match = cs.Type == "aileron" || cs.Type == "flaperon" || cs.Type == "elevon"
		case model.SlotRudder:
			match = cs.Type == "rudder"
		}
		if !match || math.IsNaN(cs.MinDeflRad) || math.IsInf(cs.MinDeflRad, 0) ||
			math.IsNaN(cs.MaxDeflRad) || math.IsInf(cs.MaxDeflRad, 0) ||
			math.Abs(cs.MaxDeflRad-cs.MinDeflRad) < 1e-6 {
			continue
		}
		mn, mx := cs.MinDeflRad, cs.MaxDeflRad
		if mn > mx {
			mn, mx = mx, mn
		}
		if !found {
			lo, hi, found = mn, mx, true
		} else {
			lo = math.Min(lo, mn)
			hi = math.Max(hi, mx)
		}
	}
	if !found {
		return -defaultLim, defaultLim
	}
	return lo, hi
}

// StepClosedLoop advances the coupled 6-DOF aircraft by dt with optional compiled FBW FCS active.
func (c *CoupledAircraft) StepClosedLoop(st *flight.State6DOF, stickPitch, stickRoll, pedalYaw, pla, dt float64) {
	if c == nil || st == nil || c.Sim == nil || math.IsNaN(dt) || math.IsInf(dt, 0) || dt <= 0 {
		return
	}
	stickPitch = clampFinite(stickPitch, -1.0, 1.0)
	stickRoll = clampFinite(stickRoll, -1.0, 1.0)
	pedalYaw = clampFinite(pedalYaw, -1.0, 1.0)
	pla = clampFinite(pla, 0.0, 2.0)

	u := flight.ControlInput{
		Controls: c.TrimControls,
		PLA:      pla,
	}
	alpha := math.Atan2(st.VelBody.Z, math.Max(math.Abs(st.VelBody.X), 1.0))
	var atmoSt flight.AtmoState
	if c.Atmo != nil {
		atmoSt = c.Atmo.Sample(st.AltM)
	} else {
		atmoSt = flight.StandardAtmo{}.Sample(st.AltM)
	}
	vCAS := st.VelBody.Norm() * math.Sqrt(math.Max(atmoSt.Rho, 0.01)/1.225)

	nzScale := math.Max(c.EnvLimits.NzMax-1.0, 1.0)
	nzCmd := 1.0 - stickPitch*nzScale
	pMax := c.EnvLimits.RollRateMax
	if pMax <= 0 {
		pMax = 3.5
	}
	pCmd := stickRoll * pMax

	nzSafe, pSafe := fcs.ApplyEnvelopeProtections(c.EnvLimits, alpha, vCAS, nzCmd, pCmd)
	stickPitchSafe := -(nzSafe - 1.0) / nzScale
	stickRollSafe := pSafe / pMax

	if c.FCS != nil {
		c.FCS.SetInput("q", st.OmegaBody.Y)
		c.FCS.SetInput("p", st.OmegaBody.X)
		c.FCS.SetInput("r", st.OmegaBody.Z)
		c.FCS.SetInput("alpha", alpha)
		c.FCS.SetInput("stick_pitch", stickPitchSafe)
		c.FCS.SetInput("stick_roll", stickRollSafe)
		c.FCS.SetInput("pedal_yaw", pedalYaw)
		c.FCS.Step(dt)
		u.Controls[model.SlotElevator] = finiteOrZero(u.Controls[model.SlotElevator]) + finiteOrZero(c.FCS.Output("de_cmd"))
		u.Controls[model.SlotAileron] = finiteOrZero(u.Controls[model.SlotAileron]) + finiteOrZero(c.FCS.Output("da_cmd"))
		u.Controls[model.SlotRudder] = finiteOrZero(u.Controls[model.SlotRudder]) + finiteOrZero(c.FCS.Output("dr_cmd"))
	} else {
		u.Controls[model.SlotElevator] = finiteOrZero(u.Controls[model.SlotElevator]) + stickPitchSafe
		u.Controls[model.SlotAileron] = finiteOrZero(u.Controls[model.SlotAileron]) + stickRollSafe
		u.Controls[model.SlotRudder] = finiteOrZero(u.Controls[model.SlotRudder]) + pedalYaw
	}
	for _, slot := range [...]model.ControlSlot{model.SlotElevator, model.SlotAileron, model.SlotRudder} {
		lo, hi := c.controlSlotLimits(slot)
		u.Controls[slot] = clampFinite(u.Controls[slot], lo, hi)
	}
	c.Sim.StepRK4(st, &u, dt)
}

// BuildPerfModel exposes the real coupled AeroDB + PropulsionModel as a mission.AircraftPerfModel
// for field performance, time-marching missions, payload-range, and fighter E-M diagrams.
func (c *CoupledAircraft) BuildPerfModel() mission.AircraftPerfModel {
	if c == nil || c.Model == nil {
		return mission.AircraftPerfModel{}
	}
	nEng := 0
	for _, p := range c.Model.Propulsion {
		cnt := p.Count
		if cnt < 1 {
			cnt = 1
		}
		nEng += cnt
	}
	if nEng < 1 {
		nEng = 1
	}
	thrustScale := float64(nEng)
	if deck, ok := c.Prop.(*prop.EngineDeck); ok && deck.TotalAircraft {
		thrustScale = 1.0
	}
	return mission.AircraftPerfModel{
		WingAreaM2: c.Model.Ref.SRef,
		CD0: func(m float64) float64 {
			if c.AeroDB == nil {
				return 0.02
			}
			var q db.AeroQuery
			var out db.AeroCoeffs
			q.Mach = m
			_ = c.AeroDB.Lookup(&q, &out)
			return math.Max(out.CD, 0.012)
		},
		KInduced: func(m float64) float64 {
			ar := c.Model.Ref.BRef * c.Model.Ref.BRef / math.Max(c.Model.Ref.SRef, 0.1)
			e := 0.80
			if m > 1.05 {
				e = 0.55
			}
			return 1.0 / (math.Pi * ar * e)
		},
		CLMaxClean: func(m float64) float64 {
			if m > 1.0 {
				return 1.25
			}
			return 1.55
		},
		CLMaxTO:    1.7,
		CLMaxLand:  2.1,
		NMaxStruct: c.EnvLimits.NzMax,
		NumEngines: nEng,
		ThrustTSFC: func(m, altM, pla float64) (float64, float64) {
			if c.Prop == nil {
				return 0, 0
			}
			var atmoSt flight.AtmoState
			if c.Atmo != nil {
				atmoSt = c.Atmo.Sample(altM)
			} else {
				atmoSt = flight.StandardAtmo{}.Sample(altM)
			}
			pq := prop.PropQuery{
				Mach: m, AltGeom: altM, PLA: pla, CGCAD: c.Inertia.CGCAD,
				Atmo: prop.AtmoSample{T: atmoSt.T, P: atmoSt.P, Rho: atmoSt.Rho, SpeedOfSound: atmoSt.SpeedOfSound},
			}
			var ps prop.PropState
			_ = c.Prop.Evaluate(&pq, &ps)
			return ps.NetThrustN * thrustScale, ps.TSFC
		},
	}
}

// BuildAeroDBForModel builds a physically consistent AeroDB for any AircraftModel (e.g., Ref1..4)
// parameterized by its classification, aspect ratio, and reference geometry.
func BuildAeroDBForModel(m *model.AircraftModel) (*db.AeroDB, error) {
	if m == nil {
		return nil, errors.New("flight/bridge: nil AircraftModel")
	}
	ar := m.Ref.BRef * m.Ref.BRef / math.Max(m.Ref.SRef, 0.1)
	clAlpha := (2.0 * math.Pi * ar) / (2.0 + math.Sqrt(4.0+ar*ar))
	cd0Base := 0.024
	cmAlpha := -0.75
	cmDe := -1.10
	switch m.Meta.Classification {
	case "fighter":
		cd0Base = 0.018
		cmAlpha = -0.35 // Mildly stable baseline (RSS tested separately)
		cmDe = -0.95
	case "airliner":
		cd0Base = 0.019
		cmAlpha = -1.25
		cmDe = -1.35
	case "uav":
		cd0Base = 0.016
		cmAlpha = -0.90
	}
	kInd := 1.0 / (math.Pi * ar * 0.82)

	machs := []float64{0.1, 0.4, 0.8, 1.2, 1.8}
	alphas := []float64{-0.20, -0.05, 0.0, 0.05, 0.15, 0.25}
	betas := []float64{-0.20, 0.0, 0.20}
	nM, nA, nB := len(machs), len(alphas), len(betas)
	slab := make([]float64, nM*nA*nB*6)
	for iM, mach := range machs {
		wave := 0.0
		if mach > 0.85 {
			wave = 0.022 * math.Min(1.0, (mach-0.85)/0.35)
		}
		for iA, alpha := range alphas {
			for iB, beta := range betas {
				cl := 0.15 + clAlpha*alpha
				cd := cd0Base + wave + kInd*cl*cl + 0.15*beta*beta
				cy := -0.45 * beta
				cRoll := -0.09 * beta
				cPitch := 0.03 + cmAlpha*alpha
				cYaw := 0.08 * beta
				idx := ((iM*nA+iA)*nB + iB) * 6
				slab[idx+0], slab[idx+1], slab[idx+2] = cl, cd, cy
				slab[idx+3], slab[idx+4], slab[idx+5] = cRoll, cPitch, cYaw
			}
		}
	}
	ref := aero.RefGeometry{SRef: m.Ref.SRef, BRef: m.Ref.BRef, CRef: m.Ref.CRef, MRCCAD: m.Ref.MRCCAD}
	adb, err := db.NewAeroDB(ref, machs, alphas, betas, slab)
	if err != nil {
		return nil, err
	}
	fillM := func(v float64) []float64 {
		s := make([]float64, nM)
		for i := range s {
			s[i] = v
		}
		return s
	}
	adb.Rates = db.RateDerivTable{
		CLq: fillM(3.8), Cmq: fillM(-12.0), Clp: fillM(-0.45),
		Cnp: fillM(-0.03), Clr: fillM(0.08), Cnr: fillM(-0.12),
	}
	effCtrls := geombridge.EffectiveControls(m)
	hasElevon := false
	for _, c := range effCtrls {
		if c.Slot == model.SlotLeftElevon || c.Slot == model.SlotRightElevon {
			hasElevon = true
			break
		}
	}
	if hasElevon {
		adb.Controls.CLDelta[model.SlotLeftElevon] = fillM(0.20)
		adb.Controls.CLDelta[model.SlotRightElevon] = fillM(0.20)
		adb.Controls.CmDelta[model.SlotLeftElevon] = fillM(0.5 * cmDe)
		adb.Controls.CmDelta[model.SlotRightElevon] = fillM(0.5 * cmDe)
		adb.Controls.ClDelta[model.SlotLeftElevon] = fillM(0.08)
		adb.Controls.ClDelta[model.SlotRightElevon] = fillM(-0.08)
	} else {
		adb.Controls.CLDelta[model.SlotElevator] = fillM(0.40)
		adb.Controls.CmDelta[model.SlotElevator] = fillM(cmDe)
		adb.Controls.ClDelta[model.SlotAileron] = fillM(-0.16)
	}
	adb.Controls.CYDelta[model.SlotRudder] = fillM(0.18)
	adb.Controls.CnDelta[model.SlotRudder] = fillM(-0.075)
	return adb, nil
}
