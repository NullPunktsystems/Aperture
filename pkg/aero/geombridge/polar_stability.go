package geombridge

import (
	"context"
	"errors"
	"math"
	"strings"
	"sync"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/aero/highspeed"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l0"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l1"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l2"
	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

// AeroSweepConfig configures an interactive aerodynamic polar sweep (#95-#98).
type AeroSweepConfig struct {
	Mach            float64                        `json:"mach"`
	AltitudeM       float64                        `json:"altitude_m"`
	AlphasDeg       []float64                      `json:"alphas_deg"`
	BetaDeg         float64                        `json:"beta_deg"`
	HeightAGL       float64                        `json:"height_agl"`
	Controls        [model.NumControlSlots]float64 `json:"controls"`
	MixCommand      *l2.ControlMixCommand          `json:"mix_command,omitempty"`
	IncludeWaveDrag *bool                          `json:"include_wave_drag,omitempty"` // nil = auto (true above M=0.82)
	SolverOverride  string                         `json:"solver_override,omitempty"`   // "", "auto", "vlm", "barrowman"
	ExtraCD0        float64                        `json:"extra_cd0"`
	ExtraCDWave     float64                        `json:"extra_cd_wave"`
	VneMS           float64                        `json:"vne_ms,omitempty"`
}

// AeroPolarPoint holds one angle-of-attack point of a full aerodynamic polar (#95, #97).
type AeroPolarPoint struct {
	AlphaDeg   float64 `json:"alpha_deg"`
	CL         float64 `json:"cl"`
	CD         float64 `json:"cd"`
	CD0        float64 `json:"cd0"`
	CDi        float64 `json:"cdi"`
	CDWave     float64 `json:"cd_wave"`
	Cm         float64 `json:"cm"`
	CY         float64 `json:"cy"`
	Cl         float64 `json:"cl_roll"`
	Cn         float64 `json:"cn_yaw"`
	LD         float64 `json:"ld"`
	OswaldE    float64 `json:"oswald_e"`
	Stalled    bool    `json:"stalled"`
	MaxClRatio float64 `json:"max_cl_ratio"`
	StallSpanY float64 `json:"stall_span_y"`
}

// ControlDerivRow is one row of the AVL-style control derivatives matrix (#96).
type ControlDerivRow struct {
	Slot    model.ControlSlot `json:"slot"`
	Name    string            `json:"name"`
	CLDelta float64           `json:"cl_delta"`
	CmDelta float64           `json:"cm_delta"`
	CYDelta float64           `json:"cy_delta"`
	ClDelta float64           `json:"cl_roll_delta"`
	CnDelta float64           `json:"cn_delta"`
	Ch0     float64           `json:"ch_0"`
	ChAlpha float64           `json:"ch_alpha"`
	ChDelta float64           `json:"ch_delta"`
}

// StabilityMatrix holds an AVL-style Stability & Control Derivatives table (#96).
type StabilityMatrix struct {
	Mach            float64                    `json:"mach"`
	AlphaDeg        float64                    `json:"alpha_deg"`
	BetaDeg         float64                    `json:"beta_deg"`
	StaticMarginPct float64                    `json:"static_margin_pct"`
	XNPM            float64                    `json:"x_np_m"`
	XCGM            float64                    `json:"x_cg_m"`
	CLAlpha         float64                    `json:"cl_alpha"`
	CmAlpha         float64                    `json:"cm_alpha"`
	CYBeta          float64                    `json:"cy_beta"`
	ClBeta          float64                    `json:"cl_beta"`
	CnBeta          float64                    `json:"cn_beta"`
	CLq             float64                    `json:"cl_q"`
	Cmq             float64                    `json:"cm_q"`
	Clp             float64                    `json:"cl_p"`
	Cnp             float64                    `json:"cn_p"`
	Clr             float64                    `json:"cl_r"`
	Cnr             float64                    `json:"cn_r"`
	CLAlphaDot      float64                    `json:"cl_alpha_dot"`
	CmAlphaDot      float64                    `json:"cm_alpha_dot"`
	Controls        []ControlDerivRow          `json:"controls"`
	Mixed           l2.MixedControlDerivatives `json:"mixed"`
}

// StallOnsetEnvelope captures local viscous Cl_max(Re) stall onset across the wing span (#97).
type StallOnsetEnvelope struct {
	AlphaStallDeg float64   `json:"alpha_stall_deg"`
	CLMax         float64   `json:"cl_max"`
	StallSpanY    float64   `json:"stall_span_y"`
	StallEta      float64   `json:"stall_eta"`
	LocalRe       []float64 `json:"local_re"`
	LocalClMax2D  []float64 `json:"local_cl_max_2d"`
	SpanY         []float64 `json:"span_y"`
	CriticalCl    []float64 `json:"critical_cl"`
	RootTipStall  string    `json:"root_tip_stall"` // "root", "mid", "tip"
}

// AeroPolarSweepResult bundles the complete sweep output for UI charts and CSV/JSON/Report exports.
type AeroPolarSweepResult struct {
	Mode         string                `json:"mode"` // "vlm" or "barrowman"
	Mach         float64               `json:"mach"`
	AltitudeM    float64               `json:"altitude_m"`
	BetaDeg      float64               `json:"beta_deg"`
	HeightAGL    float64               `json:"height_agl"`
	Points       []AeroPolarPoint      `json:"points"`
	Stability    StabilityMatrix       `json:"stability"`
	Stall        StallOnsetEnvelope    `json:"stall"`
	HingeTorques []ServoTorqueEstimate `json:"hinge_torques,omitempty"`
	RocketSweep  *RocketPolarSweep     `json:"rocket_sweep,omitempty"`
}

// BuildStabilityMatrix extracts an AVL-style Stability & Control Derivatives matrix
// from a solved L2 VLM solution (#96).
func BuildStabilityMatrix(aeroVLM *aero.VLMMesh, sol *l2.Solution, mach, alphaDeg, betaDeg float64) StabilityMatrix {
	if aeroVLM == nil || sol == nil {
		return StabilityMatrix{}
	}
	d := sol.Derivs
	smPct := 0.0
	xCG := aeroVLM.Ref.MRCCAD.X
	xNP := xCG
	if math.Abs(d.CLAlpha) > 1e-4 {
		smFrac := -d.CmAlpha / d.CLAlpha
		smPct = smFrac * 100.0
		xNP = xCG + smFrac*aeroVLM.Ref.CRef
	}

	var active [model.NumControlSlots]bool
	for _, p := range aeroVLM.Panels {
		if p.ControlSlot >= 0 && p.ControlSlot < model.NumControlSlots {
			active[p.ControlSlot] = true
		}
	}
	var ctrlRows []ControlDerivRow
	for s := 0; s < model.NumControlSlots; s++ {
		if !active[s] {
			continue
		}
		ctrlRows = append(ctrlRows, ControlDerivRow{
			Slot:    model.ControlSlot(s),
			Name:    ControlSlotName(model.ControlSlot(s)),
			CLDelta: d.CLDelta[s],
			CmDelta: d.CmDelta[s],
			CYDelta: d.CYDelta[s],
			ClDelta: d.ClDelta[s],
			CnDelta: d.CnDelta[s],
			Ch0:     d.Ch0[s],
			ChAlpha: d.ChAlpha[s],
			ChDelta: d.ChDelta[s],
		})
	}

	return StabilityMatrix{
		Mach:            mach,
		AlphaDeg:        alphaDeg,
		BetaDeg:         betaDeg,
		StaticMarginPct: smPct,
		XNPM:            xNP,
		XCGM:            xCG,
		CLAlpha:         d.CLAlpha,
		CmAlpha:         d.CmAlpha,
		CYBeta:          d.CYBeta,
		ClBeta:          d.ClBeta,
		CnBeta:          d.CnBeta,
		CLq:             d.CLq,
		Cmq:             d.Cmq,
		Clp:             d.Clp,
		Cnp:             d.Cnp,
		Clr:             d.Clr,
		Cnr:             d.Cnr,
		CLAlphaDot:      d.CLAlphaDot,
		CmAlphaDot:      d.CmAlphaDot,
		Controls:        ctrlRows,
		Mixed:           l2.ComputeMixedControlDerivatives(sol, aeroVLM),
	}
}

// RunAeroPolarSweep executes a full interactive aerodynamic polar sweep with Cm(alpha),
// AVL stability/control derivatives, viscous Cl_max(Re) stall-onset detection, wave/base drag,
// hinge torques, and Rocket Barrowman mode override (#95-#99, #101, #114).
func RunAeroPolarSweep(ctx context.Context, m *model.AircraftModel, cfg AeroSweepConfig) (*AeroPolarSweepResult, error) {
	if m == nil {
		return nil, errors.New("geombridge: nil AircraftModel")
	}
	for _, v := range []float64{cfg.Mach, cfg.AltitudeM, cfg.BetaDeg, cfg.HeightAGL, cfg.ExtraCD0, cfg.ExtraCDWave, cfg.VneMS} {
		if !finiteFloat(v) {
			return nil, errors.New("geombridge: non-finite AeroSweepConfig parameter")
		}
	}
	if cfg.Mach <= 0 {
		cfg.Mach = 0.25
	}
	alphasDeg := cfg.AlphasDeg
	if len(alphasDeg) == 0 {
		alphasDeg = []float64{-4, -2, 0, 2, 4, 6, 8, 10, 12, 14, 16, 18}
	}
	for _, a := range alphasDeg {
		if !finiteFloat(a) {
			return nil, errors.New("geombridge: non-finite sweep alpha")
		}
	}

	override := strings.ToLower(strings.TrimSpace(cfg.SolverOverride))
	useRocket := false
	switch override {
	case "barrowman", "rocket":
		useRocket = true
	case "vlm":
		useRocket = false
	default:
		useRocket = IsRocketModel(m)
	}

	if useRocket {
		rSweep, ok := EvaluateRocketPolarSweep(m, cfg.AltitudeM, alphasDeg, nil)
		if ok && rSweep != nil {
			pts := make([]AeroPolarPoint, len(rSweep.AlphaCurve))
			for i, ap := range rSweep.AlphaCurve {
				ld := 0.0
				if ap.CD > 1e-6 {
					ld = ap.CL / ap.CD
				}
				pts[i] = AeroPolarPoint{
					AlphaDeg: ap.AlphaDeg,
					CL:       ap.CL,
					CD:       ap.CD,
					Cm:       ap.CM,
					LD:       ld,
				}
			}
			return &AeroPolarSweepResult{
				Mode:        "barrowman",
				Mach:        cfg.Mach,
				AltitudeM:   cfg.AltitudeM,
				BetaDeg:     cfg.BetaDeg,
				HeightAGL:   cfg.HeightAGL,
				Points:      pts,
				RocketSweep: rSweep,
			}, nil
		}
	}

	wings, fuses, err := BuildEvaluatedGeometry(m)
	if err != nil {
		return nil, err
	}
	if len(wings) == 0 {
		return &AeroPolarSweepResult{Mode: "vlm", Mach: cfg.Mach, AltitudeM: cfg.AltitudeM}, nil
	}
	st := atmo.DefaultISA().Sample(cfg.AltitudeM)
	l0Cfg := BuildL0Config(m, wings, fuses)
	if l0Cfg.SRef <= 1e-6 {
		return &AeroPolarSweepResult{Mode: "vlm", Mach: cfg.Mach, AltitudeM: cfg.AltitudeM}, nil
	}
	l0Res := l0.Compute(l0Cfg, cfg.Mach, st)
	cdBase := ComputeCapBaseDrag(fuses, l0Cfg.SRef, cfg.Mach)
	cd0 := math.Max(0, l0Res.CD0Total+cdBase+cfg.ExtraCD0)

	gmVLM := mesh.BuildVLMMesh(wings, mesh.VLMConfig{
		NChord:      4,
		NSpanPerSeg: 8,
		CosineChord: true,
		Controls:    EffectiveControls(m),
	})
	aeroVLM := ConvertVLMMesh(m, gmVLM)

	ctrls := cfg.Controls
	crowFrac := 0.0
	if cfg.MixCommand != nil {
		mixCfg := l2.DetectControlMixConfig(aeroVLM)
		ctrls = l2.MixControls(mixCfg, *cfg.MixCommand)
		crowFrac = cfg.MixCommand.CrowFrac
	}
	splitCD, splitCn, splitCL, splitCm := l2.SplitRudderAndCrowDeltas(aeroVLM, ctrls, crowFrac)

	betaRad := cfg.BetaDeg * math.Pi / 180.0
	vlmMach := math.Min(0.82, math.Max(0.02, cfg.Mach))
	refAlphaRad := 4.0 * math.Pi / 180.0

	// Factor AIC + LU once for this (mesh, Mach, HeightAGL) and reuse across
	// reference derivatives + every alpha in the polar sweep.
	refCfg := l2.Config{
		Mach:          vlmMach,
		Alpha:         refAlphaRad,
		Beta:          betaRad,
		Controls:      ctrls,
		HeightAGL:     cfg.HeightAGL,
		ComputeDerivs: true,
	}
	vlmSolver, err := l2.NewSolver(ctx, aeroVLM, refCfg)
	if err != nil {
		return nil, err
	}
	refSol, err := vlmSolver.SolveConfig(refCfg)
	if err != nil {
		return nil, err
	}

	stab := BuildStabilityMatrix(aeroVLM, refSol, cfg.Mach, 4.0, cfg.BetaDeg)
	hingeTorques := ComputeServoTorques(m, aeroVLM, refSol, cfg.AltitudeM, cfg.VneMS, refAlphaRad)

	// Estimate 2D viscous Cl_max(Re) for active wing root & tip via L1 solver (#97).
	velMS := math.Max(1.0, cfg.Mach*st.SpeedOfSound)
	rootClMax, tipClMax := 1.45, 1.35
	rootReRef := math.Max(5e4, st.Rho*velMS*math.Max(0.05, aeroVLM.Ref.CRef)/math.Max(st.Mu, 1e-9))
	if w, ok := selectActiveWing(m, -1); ok && len(w.Sections) > 0 {
		rootChord := math.Max(0.05, w.Sections[0].Chord)
		tipChord := math.Max(0.05, w.Sections[len(w.Sections)-1].Chord)
		rootReRef = math.Max(5e4, st.Rho*velMS*rootChord/math.Max(st.Mu, 1e-9))
		tipReRef := math.Max(3e4, st.Rho*velMS*tipChord/math.Max(st.Mu, 1e-9))
		var wgL1 sync.WaitGroup
		var tipOK bool
		if secT, errT := airfoilSpecToAeroSection(w.Sections[len(w.Sections)-1].Airfoil); errT == nil {
			tipOK = true
			wgL1.Add(1)
			go func() {
				defer wgL1.Done()
				if clm, _, e := l1.EstimateSectionClMax(ctx, secT, vlmMach, tipReRef); e == nil {
					tipClMax = clm
				}
			}()
		}
		if secR, errR := airfoilSpecToAeroSection(w.Sections[0].Airfoil); errR == nil {
			if clm, _, e := l1.EstimateSectionClMax(ctx, secR, vlmMach, rootReRef); e == nil {
				rootClMax = clm
			}
		}
		wgL1.Wait()
		if !tipOK {
			tipClMax = rootClMax
		}
	}

	includeWave := cfg.Mach > 0.82
	if cfg.IncludeWaveDrag != nil {
		includeWave = *cfg.IncludeWaveDrag
	}
	mainTC := mainWingThickRatio(wings)
	isAirliner := m.Meta.Classification == "airliner"
	multiBodyCDw := 0.0
	if includeWave && cfg.Mach >= 1.02 && len(fuses) > 0 {
		multiBodyCDw = ComputeMultiBodyWaveDrag(fuses, l0Cfg.SRef, cfg.Mach)
	}
	clScale := 1.0
	if cfg.Mach > 1.02 {
		clScale = supersonicCLScale(cfg.Mach, l0Cfg.AspectRatio, refSol.Derivs.CLAlpha)
	}

	halfSpan := math.Max(0.5, 0.5*aeroVLM.Ref.BRef)
	points := make([]AeroPolarPoint, len(alphasDeg))
	var stallEnv StallOnsetEnvelope
	stallDetected := false
	var prevAlphaDeg, prevCL, prevMaxRatio float64

	for i, aDeg := range alphasDeg {
		aRad := aDeg * math.Pi / 180.0
		sol, err := vlmSolver.SolveConfig(l2.Config{
			Mach:          vlmMach,
			Alpha:         aRad,
			Beta:          betaRad,
			Controls:      ctrls,
			HeightAGL:     cfg.HeightAGL,
			ComputeDerivs: false,
		})
		if err != nil {
			return nil, err
		}

		cl := sol.CL*clScale + splitCL
		cdi := sol.CDiTrefftz * clScale * clScale
		cm := sol.Cm + splitCm
		cn := sol.Cn + splitCn
		cdw := math.Max(0, cfg.ExtraCDWave)
		if includeWave {
			tr := highspeed.EvaluateTransonic(cfg.Mach, cl, mainTC, l0Cfg.SweepQuarterC, isAirliner)
			cdw += tr.CDWave
			cm += tr.DeltaCmTuck
			if cfg.Mach >= 1.02 && multiBodyCDw > 0 {
				u := math.Max(0.0, math.Min(1.0, (cfg.Mach-1.02)/0.16))
				blend := u * u * (3.0 - 2.0*u)
				cdw = (1.0-blend)*cdw + blend*math.Max(cdw, multiBodyCDw)
			}
		}

		// Local viscous Cl_max(Re_y) stall-onset check across span strips (#97).
		maxRatio := 0.0
		maxRatioY := 0.0
		nStrips := len(sol.SpanLoad.Y)
		if i == 0 && nStrips > 0 {
			stallEnv.SpanY = make([]float64, nStrips)
			stallEnv.LocalRe = make([]float64, nStrips)
			stallEnv.LocalClMax2D = make([]float64, nStrips)
			stallEnv.CriticalCl = make([]float64, nStrips)
		}
		for k := 0; k < nStrips; k++ {
			yk := sol.SpanLoad.Y[k]
			ck := math.Max(0.02, sol.SpanLoad.Chord[k])
			clk := sol.SpanLoad.Cl[k] * clScale
			eta := math.Min(1.0, math.Abs(yk)/halfSpan)
			reLoc := math.Max(2e4, st.Rho*velMS*ck/math.Max(st.Mu, 1e-9))
			reScale := math.Pow(math.Max(0.25, math.Min(4.0, reLoc/rootReRef)), 0.06)
			clMaxLoc := ((1.0-eta)*rootClMax + eta*tipClMax) * reScale
			clMaxLoc = math.Max(0.5, math.Min(2.4, clMaxLoc))
			if i == 0 {
				stallEnv.SpanY[k] = yk
				stallEnv.LocalRe[k] = reLoc
				stallEnv.LocalClMax2D[k] = clMaxLoc
			}
			ratio := clk / clMaxLoc
			if ratio > maxRatio {
				maxRatio = ratio
				maxRatioY = yk
			}
		}

		stalled := maxRatio >= 1.0 && aDeg > 0
		if stalled && !stallDetected {
			stallDetected = true
			if i > 0 && maxRatio > prevMaxRatio+1e-6 {
				frac := math.Max(0, math.Min(1, (1.0-prevMaxRatio)/(maxRatio-prevMaxRatio)))
				stallEnv.AlphaStallDeg = prevAlphaDeg + frac*(aDeg-prevAlphaDeg)
				stallEnv.CLMax = prevCL + frac*(cl-prevCL)
			} else {
				stallEnv.AlphaStallDeg = aDeg
				stallEnv.CLMax = cl
			}
			stallEnv.StallSpanY = maxRatioY
			stallEnv.StallEta = math.Min(1.0, math.Abs(maxRatioY)/halfSpan)
			switch {
			case stallEnv.StallEta < 0.40:
				stallEnv.RootTipStall = "root"
			case stallEnv.StallEta < 0.75:
				stallEnv.RootTipStall = "mid"
			default:
				stallEnv.RootTipStall = "tip"
			}
			if len(stallEnv.CriticalCl) == nStrips {
				for k := 0; k < nStrips; k++ {
					stallEnv.CriticalCl[k] = sol.SpanLoad.Cl[k] * clScale
				}
			}
		}

		cd := cd0 + cdi + cdw + splitCD
		if stalled && stallEnv.AlphaStallDeg > 0 && aDeg > stallEnv.AlphaStallDeg {
			aStallRad := stallEnv.AlphaStallDeg * math.Pi / 180.0
			cdAtStall := cd0 + stallEnv.CLMax*stallEnv.CLMax*l0Res.KInduced + cdw + splitCD
			clPost, cdPost := highspeed.ViternaPostStall(aRad, aStallRad, stallEnv.CLMax, cdAtStall, l0Cfg.AspectRatio)
			cl = clPost
			cd = math.Max(cd, cdPost)
		}
		ld := 0.0
		if cd > 1e-6 {
			ld = cl / cd
		}

		points[i] = AeroPolarPoint{
			AlphaDeg:   aDeg,
			CL:         cl,
			CD:         cd,
			CD0:        cd0,
			CDi:        cdi,
			CDWave:     cdw,
			Cm:         cm,
			CY:         sol.CY,
			Cl:         sol.Cl,
			Cn:         cn,
			LD:         ld,
			OswaldE:    sol.OswaldE,
			Stalled:    stalled,
			MaxClRatio: maxRatio,
			StallSpanY: maxRatioY,
		}
		prevAlphaDeg, prevCL, prevMaxRatio = aDeg, cl, maxRatio
	}

	if !stallDetected && len(points) > 0 {
		// Record peak evaluated CL if sweep stayed below local Cl_max.
		best := points[0]
		for _, p := range points[1:] {
			if p.CL > best.CL {
				best = p
			}
		}
		stallEnv.AlphaStallDeg = best.AlphaDeg
		stallEnv.CLMax = best.CL
		stallEnv.StallSpanY = best.StallSpanY
		stallEnv.StallEta = math.Min(1.0, math.Abs(best.StallSpanY)/halfSpan)
		stallEnv.RootTipStall = "root"
	}

	return &AeroPolarSweepResult{
		Mode:         "vlm",
		Mach:         cfg.Mach,
		AltitudeM:    cfg.AltitudeM,
		BetaDeg:      cfg.BetaDeg,
		HeightAGL:    cfg.HeightAGL,
		Points:       points,
		Stability:    stab,
		Stall:        stallEnv,
		HingeTorques: hingeTorques,
	}, nil
}
