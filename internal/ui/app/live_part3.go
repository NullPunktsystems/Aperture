package app

import (
	"context"
	"fmt"
	"github.com/NullPunktsystems/Aperture/internal/ui/manifest"
	"github.com/NullPunktsystems/Aperture/pkg/aero/db"
	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint"
	bpbridge "github.com/NullPunktsystems/Aperture/pkg/blueprint/bridge"
	"github.com/NullPunktsystems/Aperture/pkg/fcs"
	"github.com/NullPunktsystems/Aperture/pkg/flight"
	flightbridge "github.com/NullPunktsystems/Aperture/pkg/flight/bridge"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/livery"
	"github.com/NullPunktsystems/Aperture/pkg/mass"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/prop"
	radarbridge "github.com/NullPunktsystems/Aperture/pkg/radar/bridge"
	"github.com/NullPunktsystems/Aperture/pkg/radar/ram"
	"github.com/NullPunktsystems/Aperture/pkg/radar/rcs"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Aperture/pkg/structures"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/standards"
	"github.com/NullPunktsystems/Gongjang-core/pkg/materials"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"sort"
)

func computeLiveFlight(ctx context.Context, m *model.AircraftModel, refID string, hw *hardware.HardwareLayout, adb *db.AeroDB) (LiveFlightState, TelemetryFrame) {
	var lf LiveFlightState
	lf.EnvLimits = fcs.EnvelopeLimits{
		AlphaMaxRad: 25.0 * math.Pi / 180.0,
		AlphaMinRad: -10.0 * math.Pi / 180.0,
		NzMax:       math.Max(m.Structure.NLimitPos, 3.8),
		NzMin:       math.Min(m.Structure.NLimitNeg, -1.5),
		RollRateMax: 220.0 * math.Pi / 180.0,
		VmoMS:       410.0,
	}
	if m.Meta.Classification == "ga" {
		lf.EnvLimits.AlphaMaxRad = 15.0 * math.Pi / 180.0
		lf.EnvLimits.RollRateMax = 60.0 * math.Pi / 180.0
		lf.EnvLimits.VmoMS = 82.0
	} else if m.Meta.Classification == "airliner" {
		lf.EnvLimits.AlphaMaxRad = 16.0 * math.Pi / 180.0
		lf.EnvLimits.RollRateMax = 35.0 * math.Pi / 180.0
		lf.EnvLimits.VmoMS = 225.0
	}

	if adb == nil {
		return lf, TelemetryFrame{}
	}

	cfg, isPiston := engineCycleForAircraft(m, refID, hw)
	if isPiston {
		cfg = prop.CycleConfig{
			Name: "GA-Prop-Eq", Arch: prop.ArchTurboprop, Fuel: prop.FuelAvGas,
			Inlet:             prop.InletSpec{Type: prop.InletSubsonic, PiDMax: 0.98},
			Nozzle:            prop.NozzleSpec{Type: prop.NozzleConvergent, Cfg: 0.98, PiN: 0.98},
			DesignMassFlowKgS: 1.8, OPR: 6.5, Tt4MaxK: 1180.0, PropEta: 0.80,
		}
	}
	plas := []float64{0.1, 0.5, 1.0}
	if cfg.HasAfterburner {
		plas = []float64{0.1, 0.5, 1.0, 2.0}
	}
	deck, err := prop.GenerateEngineDeck(ctx, cfg, prop.DeckGrid{
		Machs: []float64{0.0, 0.5, 1.0, 1.8},
		AltsM: []float64{0.0, 6000.0, 12000.0},
		PLAs:  plas,
	})
	if err != nil {
		lf.TrimError = err.Error()
		return lf, TelemetryFrame{}
	}

	fcsGraph := &fcs.FCSGraph{
		Name: "PitchSAS",
		Nodes: []fcs.BlockNode{
			{ID: "q", Type: fcs.BlockInput, Signal: "q"},
			{ID: "stick", Type: fcs.BlockInput, Signal: "stick_pitch"},
			{ID: "kq", Type: fcs.BlockGain, Param0: -0.25},
			{ID: "sum", Type: fcs.BlockSum, Signs: []float64{1, 1}},
			{ID: "de", Type: fcs.BlockOutput, Signal: "de_cmd"},
		},
		Edges: []fcs.SignalEdge{
			{FromID: "q", ToID: "kq"},
			{FromID: "stick", ToID: "sum"},
			{FromID: "kq", ToID: "sum"},
			{FromID: "sum", ToID: "de"},
		},
	}

	coupled, err := flightbridge.NewCoupledAircraft(m, adb, deck, fcsGraph)
	if err != nil {
		lf.TrimError = err.Error()
		return lf, TelemetryFrame{}
	}
	lf.Coupled = coupled

	trimReq := flight.TrimRequest{Mode: flight.TrimLevelCruise, TAS: 240.0, AltM: 6000.0}
	switch m.Meta.Classification {
	case "ga":
		trimReq = flight.TrimRequest{Mode: flight.TrimLevelCruise, TAS: 55.0, AltM: 1500.0}
	case "airliner":
		trimReq = flight.TrimRequest{Mode: flight.TrimLevelCruise, TAS: 235.0, AltM: 10000.0}
	case "uav":
		trimReq = flight.TrimRequest{Mode: flight.TrimLevelCruise, TAS: 120.0, AltM: 12000.0}
	case "trainer", "custom":
		trimReq = flight.TrimRequest{Mode: flight.TrimLevelCruise, TAS: 140.0, AltM: 3000.0}
	}

	trimRes, _, hq, err := coupled.TrimAndAudit(trimReq)
	if err != nil {
		lf.TrimError = err.Error()
	} else {
		lf.TrimRes = trimRes
		lf.HQ = hq
		lf.SimState = trimRes.State
		lf.SimControl = trimRes.Input
		lf.ActiveManeuver = "Trim"
	}

	// Compute live broken-loop Bode Gain/Phase stability margins from pkg/fcs
	wn := 3.2
	zeta := 0.65
	if hq != nil {
		for _, md := range hq.Modes {
			if md.Name == "ShortPeriod" && md.OmegaN > 0.2 {
				wn = md.OmegaN
				zeta = math.Max(md.Zeta, 0.25)
				break
			}
		}
	}
	lf.Margins = fcs.AnalyzeBode(func(s complex128) complex128 {
		// Standard pitch-loop L(s) = K * (s + z) / (s * (s^2 + 2*zeta*wn*s + wn^2)) * act(20/(s+20))
		k := complex(wn*wn*0.85, 0)
		num := k * (s + complex(1.2, 0)) * complex(20.0, 0)
		den := s * (s*s + complex(2*zeta*wn, 0)*s + complex(wn*wn, 0)) * (s + complex(20.0, 0))
		return num / den
	}, 0.1, 100.0, 200)

	tf := stateToTelemetry(lf.SimState, lf.SimControl, coupled)
	return lf, tf
}

// seedTrimTelemetryHistory generates a 2.0 s (21-sample) baseline 6-DOF RK4
// telemetry trace with a subtle 0.2 s pitch check pulse so opening the Flight
// tab immediately shows a live damped engineering response instead of a 1-sample line.
// It runs on a local copy of SimState so the controller remains parked cleanly at trim.
func seedTrimTelemetryHistory(lf *LiveFlightState, base TelemetryFrame) []TelemetryFrame {
	const (
		totalSamples = 21
		sampleDt     = 0.10
		subSteps     = 5 // 0.02 s RK4 substeps
		dt           = sampleDt / subSteps
	)
	frames := make([]TelemetryFrame, 0, totalSamples)
	frames = append(frames, base)
	if lf == nil || lf.Coupled == nil || lf.Coupled.Sim == nil {
		for i := 1; i < totalSamples; i++ {
			f := base
			f.TimeSec = base.TimeSec + float64(i)*sampleDt
			frames = append(frames, f)
		}
		return frames
	}
	st := lf.SimState
	uBase := lf.SimControl
	for s := 1; s < totalSamples; s++ {
		for k := 0; k < subSteps; k++ {
			u := uBase
			tRel := st.TimeS - base.TimeSec
			// Subtle 0.2 s pitch check doublet (0.2s..0.4s) to reveal natural short-period damping
			if tRel >= 0.20 && tRel < 0.30 {
				u.Controls[model.SlotElevator] -= 0.015
			} else if tRel >= 0.30 && tRel < 0.40 {
				u.Controls[model.SlotElevator] += 0.015
			}
			lf.Coupled.Sim.StepRK4(&st, &u, dt)
			if math.IsNaN(st.VelBody.X) || math.IsInf(st.VelBody.X, 0) || st.AltM < 10 {
				// Fallback to clean steady-trim multi-point series
				frames = frames[:1]
				for i := 1; i < totalSamples; i++ {
					f := base
					f.TimeSec = base.TimeSec + float64(i)*sampleDt
					frames = append(frames, f)
				}
				return frames
			}
		}
		frames = append(frames, stateToTelemetry(st, uBase, lf.Coupled))
	}
	return frames
}

func stateToTelemetry(st flight.State6DOF, u flight.ControlInput, coupled *flightbridge.CoupledAircraft) TelemetryFrame {
	tas := math.Sqrt(st.VelBody.X*st.VelBody.X + st.VelBody.Y*st.VelBody.Y + st.VelBody.Z*st.VelBody.Z)
	if tas < 1e-3 {
		tas = 1e-3
	}
	alpha := math.Atan2(st.VelBody.Z, math.Max(math.Abs(st.VelBody.X), 1e-3))
	beta := math.Asin(math.Max(-1, math.Min(1, st.VelBody.Y/tas)))
	isa := atmo.DefaultISA()
	at := isa.Sample(math.Max(st.AltM, 0))
	mach := tas / math.Max(at.SpeedOfSound, 200.0)
	vcas := atmo.CASFromTAS(tas, at)

	nz := 0.0
	massKg := 0.0
	thrustN := 0.0
	if coupled != nil {
		massKg = coupled.Inertia.MassKg
		if coupled.Sim != nil && coupled.AeroDB != nil {
			qbar := 0.5 * at.Rho * tas * tas
			var coeffs db.AeroCoeffs
			q := db.AeroQuery{
				Mach:     mach,
				Alpha:    alpha,
				Beta:     beta,
				Controls: u.Controls,
			}
			_ = coupled.AeroDB.Lookup(&q, &coeffs)
			liftN := qbar * math.Max(coupled.Model.Ref.SRef, 1e-6) * coeffs.CL
			if massKg > 0 {
				nz = liftN / (massKg * 9.80665)
			}
		}
		if coupled.Prop != nil {
			var ps prop.PropState
			pq := prop.PropQuery{
				Mach:    mach,
				AltGeom: math.Max(st.AltM, 0),
				Atmo:    prop.AtmoSample{T: at.T, P: at.P, Rho: at.Rho},
				PLA:     u.PLA,
			}
			if err := coupled.Prop.Evaluate(&pq, &ps); err == nil {
				thrustN = ps.NetThrustN
			}
		}
	}
	return TelemetryFrame{
		TimeSec: st.TimeS,
		Quat:    [4]float64{st.Quat.W, st.Quat.X, st.Quat.Y, st.Quat.Z},
		PosLLA:  [3]float64{st.LatRad, st.LonRad, st.AltM},
		Vtas:    tas,
		Vcas:    vcas,
		Mach:    mach,
		Alpha:   alpha,
		Beta:    beta,
		Nz:      nz,
		P:       st.OmegaBody.X,
		Q:       st.OmegaBody.Y,
		R:       st.OmegaBody.Z,
		Thrust:  thrustN,
		Mass:    massKg,
	}
}

func computeLiveVn(m *model.AircraftModel, clAlpha float64) structures.VnEnvelope {
	massKg := 0.0
	for _, it := range m.MassItems {
		massKg += it.MassKg
	}
	if massKg <= 0 || m.Ref.SRef <= 1e-6 {
		return structures.VnEnvelope{}
	}
	if clAlpha <= 0.1 {
		clAlpha = 4.5
	}
	std := structures.StdFAR23Normal
	vc, vd := 60.0, 82.0
	switch m.Meta.Classification {
	case "fighter":
		std = structures.StdMILA8861Fighter
		vc, vd = 290.0, 410.0
	case "airliner":
		std = structures.StdFAR25Transport
		vc, vd = 180.0, 225.0
	}
	return structures.GenerateVnEnvelope(structures.VnInput{
		Standard:   std,
		MassKg:     massKg,
		WingAreaM2: math.Max(m.Ref.SRef, 1e-4),
		MAC:        math.Max(m.Ref.CRef, 0.05),
		AltGeomM:   0,
		RhoKgM3:    1.225,
		CLAlpha:    clAlpha,
		CLMaxPos:   1.55,
		CLMaxNeg:   1.0,
		VCEAS:      vc,
		VDEAS:      vd,
		CustomNMax: m.Structure.NLimitPos,
		CustomNMin: m.Structure.NLimitNeg,
	})
}

func computeLiveBlueprint(ctx context.Context, m *model.AircraftModel, hw *hardware.HardwareLayout) (LiveBlueprintState, []DFMFinding) {
	// Primary coupled pipeline: pkg/geom + pkg/mass + pkg/structures -> MIL-DTL-31000B TDP
	res, err := bpbridge.ExportModelTDP(ctx, m, bpbridge.ExportOptions{
		SheetFormat:          standards.FormatISOA1,
		Units:                standards.UnitsMM,
		Projection:           standards.ProjectionThirdAngle,
		AllowPrototypeWaiver: true,
		AirfoilPoints:        41,
		FuselageCircPoints:   24,
	})
	var pkg *blueprint.TDPPackage
	if err == nil && res != nil && res.Package != nil {
		pkg = res.Package
	} else {
		pkg, err = blueprint.ExportTDP(ctx, m, blueprint.TDPConfig{
			SheetFormat:          standards.FormatISOA1,
			Units:                standards.UnitsMM,
			Projection:           standards.ProjectionThirdAngle,
			AllowPrototypeWaiver: true,
		})
	}
	if err != nil || pkg == nil {
		return LiveBlueprintState{DFMSummary: fmt.Sprintf("Blueprint error: %v", err)}, nil
	}
	allSheets := pkg.Sheets
	if complete, cErr := bpbridge.BuildCompleteDrawingSet(m, hw); cErr == nil && len(complete) > 0 {
		allSheets = complete
	}
	bp := LiveBlueprintState{
		Sheets:     allSheets,
		DFMSummary: pkg.DFMReport.SummaryLine(),
	}
	if pkg.Bundle != nil {
		bp.TDPArchive = pkg.Bundle.ArchiveBytes
		bp.TDPSHA256 = pkg.Bundle.ArchiveSHA
	}
	findings := make([]DFMFinding, 0, len(pkg.DFMReport.Findings))
	for _, f := range pkg.DFMReport.Findings {
		findings = append(findings, DFMFinding{
			RuleID:   f.RuleID,
			Severity: string(f.Severity),
			PartName: f.PartNumber,
			Message:  f.Message,
			Anchor3D: f.WorldPosM,
		})
	}
	return bp, findings
}

// ExportTDPToTemp writes the active MIL-DTL-31000B TDP ZIP to a deterministic temp path.
func (c *Controller) ExportTDPToTemp() (string, error) {
	c.mu.RLock()
	data := c.LiveBlueprint.TDPArchive
	sha := c.LiveBlueprint.TDPSHA256
	c.mu.RUnlock()
	if len(data) == 0 {
		return "", fmt.Errorf("no TDP archive built yet")
	}
	shaShort := sha
	if len(shaShort) > 12 {
		shaShort = shaShort[:12]
	}
	outPath := filepath.Join(os.TempDir(), fmt.Sprintf("%s_TDP_%s.zip", c.Store.Snapshot().Meta.ID, shaShort))
	if err := os.WriteFile(outPath, data, 0o644); err != nil {
		return "", err
	}
	c.mu.Lock()
	c.LiveBlueprint.LastExported = outPath
	c.mu.Unlock()
	c.MarkDirty(DirtyLayout)
	return outPath, nil
}

// buildLiveAeroOverlay projects live L2 VLM PanelDCp values spatially onto the 3D MeshBuffer
// triangles using each triangle's (X, Y) centroid relative to the main wing planform.
func buildLiveAeroOverlay(meshBuf *scene.MeshBuffer, m *model.AircraftModel, aero LiveAeroState) *scene.AeroOverlay {
	nTris := meshBuf.TriangleCount()
	vals := make([]float32, nTris)
	if nTris == 0 {
		return &scene.AeroOverlay{Channel: scene.ChannelCp, Values: vals, PerPanel: true, MinVal: -1.0, MaxVal: 1.0}
	}

	// Determine main wing spatial extent for (eta, xi) mapping
	wingOrigX := 5.0
	halfSpan := math.Max(m.Ref.BRef*0.5, 1.0)
	cRoot := math.Max(m.Ref.CRef*1.25, 0.5)
	cTip := math.Max(m.Ref.CRef*0.65, 0.2)
	sweepTan := 0.0
	if len(m.Geometry.Wings) > 0 && len(m.Geometry.Wings[0].Sections) >= 2 {
		w0 := m.Geometry.Wings[0]
		wingOrigX = w0.OriginCAD.X
		s0 := w0.Sections[0]
		sLast := w0.Sections[len(w0.Sections)-1]
		cRoot = math.Max(s0.Chord, 0.2)
		cTip = math.Max(sLast.Chord, 0.1)
		sweepTan = math.Tan(s0.SweepRad)
		if sLast.SpanY > 0.2 {
			halfSpan = w0.OriginCAD.Y + sLast.SpanY
		}
	}

	nSpan := aero.PanelSpanN
	nChord := aero.PanelChordN
	if nSpan <= 0 || nChord <= 0 {
		nSpan, nChord = 8, 4
	}
	nFus := uint32(len(m.Geometry.Fuselages))

	minV, maxV := float32(1e9), float32(-1e9)
	hasPanel := len(aero.PanelDCp) > 0
	posLen := len(meshBuf.Positions)
	for i := 0; i < nTris; i++ {
		i0 := int(meshBuf.Indices[3*i]) * 3
		i1 := int(meshBuf.Indices[3*i+1]) * 3
		i2 := int(meshBuf.Indices[3*i+2]) * 3
		if i0 < 0 || i1 < 0 || i2 < 0 || i0+1 >= posLen || i1+1 >= posLen || i2+1 >= posLen {
			continue
		}
		cx := float64(meshBuf.Positions[i0]+meshBuf.Positions[i1]+meshBuf.Positions[i2]) / 3.0
		cy := float64(meshBuf.Positions[i0+1]+meshBuf.Positions[i1+1]+meshBuf.Positions[i2+1]) / 3.0

		var v float32
		if hasPanel {
			eta := math.Abs(cy) / math.Max(halfSpan, 1e-4)
			if eta > 1.0 {
				eta = 1.0
			}
			xLE := wingOrigX + eta*halfSpan*sweepTan
			chord := cRoot + (cTip-cRoot)*eta
			xi := (cx - xLE) / math.Max(chord, 0.1)
			if xi < 0 {
				xi = 0
			} else if xi > 1.0 {
				xi = 1.0
			}
			jSpan := min(nSpan-1, int(eta*float64(nSpan)))
			iChord := min(nChord-1, int(xi*float64(nChord)))
			// BuildPlanformMesh generates 2*nSpan spanwise strips (port + starboard), nChord chordwise
			totalStrips := len(aero.PanelDCp) / max(nChord, 1)
			var panelIdx int
			if totalStrips >= 2*nSpan {
				strip := nSpan + jSpan
				if cy < 0 {
					strip = nSpan - 1 - jSpan
				}
				if strip < 0 {
					strip = 0
				}
				if strip >= totalStrips {
					strip = totalStrips - 1
				}
				panelIdx = strip*nChord + iChord
			} else {
				panelIdx = jSpan*nChord + iChord
			}
			if panelIdx < 0 {
				panelIdx = 0
			}
			if panelIdx >= len(aero.PanelDCp) {
				panelIdx = len(aero.PanelDCp) - 1
			}
			v = float32(-aero.PanelDCp[panelIdx])
			// Attenuate fuselage Cp smoothly so wing suction peak stands out physically
			if i < len(meshBuf.ComponentID) && meshBuf.ComponentID[i] <= nFus {
				v *= 0.25
			}
		} else {
			v = float32(-0.5 * (1.0 - math.Min(1.0, math.Abs(cy)/halfSpan)))
		}
		vals[i] = v
		if v < minV {
			minV = v
		}
		if v > maxV {
			maxV = v
		}
	}
	if maxV <= minV+1e-4 {
		minV, maxV = -1.0, 1.0
	}
	return &scene.AeroOverlay{
		Channel:  scene.ChannelCp,
		Values:   vals,
		PerPanel: true,
		MinVal:   minV,
		MaxVal:   maxV,
	}
}

func buildLiveMarkers(m *model.AircraftModel, massSt mass.InertiaState, hwMass hardware.BuiltUpMassReport, aero LiveAeroState) []scene.Marker {
	cg := m.Ref.MRCCAD
	if hwMass.TotalMassKg > 1.0 && !math.IsNaN(hwMass.CG.X) {
		cg = hwMass.CG
	} else if massSt.MassKg > 1.0 {
		cg = massSt.CGCAD
	}
	// Static Margin SM = -Cm_alpha / CL_alpha; x_NP = x_CG + SM * MAC
	sm := 0.08
	if aero.CLAlpha > 0.2 && !math.IsNaN(aero.CmAlpha) && !math.IsInf(aero.CmAlpha, 0) {
		sm = -aero.CmAlpha / aero.CLAlpha
		if sm < -0.5 || sm > 0.8 {
			sm = 0.08
		}
	}
	np := cg.Add(math3d.Vec3{X: sm * math.Max(m.Ref.CRef, 0.5)})
	return []scene.Marker{
		{Kind: scene.MarkerCG, Label: "CG", Position: cg, Color: color.RGBA{R: 234, G: 179, B: 8, A: 255}},
		{Kind: scene.MarkerNP, Label: "NP", Position: np, Color: color.RGBA{R: 59, G: 130, B: 246, A: 255}},
	}
}

func freqForBand(b ram.Band) float64 {
	switch b {
	case ram.BandVHF:
		return 150e6
	case ram.BandL:
		return 1.3e9
	case ram.BandS:
		return 3.0e9
	case ram.BandC:
		return 6.0e9
	case ram.BandKu:
		return 15.0e9
	default:
		return 10.0e9 // X-Band
	}
}

func ramStackForName(name string, freqHz float64) *ram.Stack {
	switch name {
	case "Ferrite":
		return ram.CarbonylIronRAM(0.0022)
	case "Salisbury":
		return ram.SalisburyScreen(freqHz, 4.0)
	case "Jaumann":
		return ram.JaumannAbsorber(freqHz, 3)
	case "Broadband":
		return ram.BroadbandStealthRAM()
	default:
		return nil // PEC
	}
}

func computeLiveRadar(ctx context.Context, m *model.AircraftModel, refID string, band ram.Band, ramName string, deltaRCSdB float64) *radarbridge.FighterEvalReport {
	cfg := radarbridge.Default4thGenEvalConfig()
	if refID == "5thgen" || refID == "ref5_5thgen" {
		cfg = radarbridge.DefaultStealthEvalConfig()
	}
	cfg.FreqHz = freqForBand(band)
	if ramName != "" {
		if ramName == "PEC" {
			cfg.RAMStack = nil
			cfg.EdgeRAMFactor = 1.0
		} else {
			cfg.RAMStack = ramStackForName(ramName, cfg.FreqHz)
			cfg.EdgeRAMFactor = 0.25
		}
	}
	rep, err := radarbridge.EvaluateFighterRadarStealth(ctx, m, cfg)
	if err != nil {
		return nil
	}
	if rep != nil && rep.RCS != nil && deltaRCSdB > 1e-6 {
		linScale := math.Pow(10.0, deltaRCSdB/10.0)
		applySector := func(b *rcs.SectorBudget) {
			b.MedianM2 *= linScale
			b.MedianDBSM += deltaRCSdB
			b.MeanM2 *= linScale
			b.MeanDBSM += deltaRCSdB
			b.PeakM2 *= linScale
			b.PeakDBSM += deltaRCSdB
		}
		applySector(&rep.RCS.Frontal)
		applySector(&rep.RCS.Beam)
		applySector(&rep.RCS.Rear)
		applySector(&rep.RCS.AllAspect)
		for i := range rep.RCS.Samples {
			rep.RCS.Samples[i].TotalM2 *= linScale
			rep.RCS.Samples[i].TotalDBSM += deltaRCSdB
		}
	}
	return rep
}

func buildLiveRCSOverlay(meshBuf *scene.MeshBuffer, hotspotDBSM []float32) *scene.AeroOverlay {
	nTris := meshBuf.TriangleCount()
	vals := make([]float32, nTris)
	if nTris == 0 || len(hotspotDBSM) == 0 {
		return &scene.AeroOverlay{Channel: scene.ChannelVorticity, Values: vals, PerPanel: true, MinVal: -50, MaxVal: 0}
	}
	for i := 0; i < nTris; i++ {
		vals[i] = hotspotDBSM[i%len(hotspotDBSM)]
	}
	// Auto-scale [MinVal, MaxVal] to [p10, p99] of the active aircraft's actual dBsm distribution
	// so both 4th-gen (+10 dBsm) and 5th-gen stealth (-55 dBsm) hot spots pop cleanly!
	sorted := make([]float64, len(hotspotDBSM))
	for i, v := range hotspotDBSM {
		sorted[i] = float64(v)
	}
	sort.Float64s(sorted)
	p10 := sorted[len(sorted)*10/100]
	p99 := sorted[min(len(sorted)-1, len(sorted)*99/100)]
	if p99-p10 < 12.0 {
		mid := 0.5 * (p10 + p99)
		p10 = mid - 6.0
		p99 = mid + 6.0
	}
	return &scene.AeroOverlay{
		Channel:  scene.ChannelVorticity, // Scalar hot-spot overlay rendered with Turbo LUT
		Values:   vals,
		PerPanel: true,
		MinVal:   float32(p10),
		MaxVal:   float32(p99),
	}
}

func defaultLiveryForRef(refID string, m *model.AircraftModel) *livery.LiverySpec {
	preset, ok := manifest.FindPreset(refID)
	if !ok {
		preset, _ = manifest.FindPreset("blank")
	}
	if preset.LogoAsset == "arrow_fin_logo" {
		liv := livery.ArrowX1Livery(refdata.ArrowFinLogoPNG())
		return &liv
	}
	if !preset.IsBlank && preset.DefaultLiveryID != "" {
		if liv, found := livery.PresetByID(preset.DefaultLiveryID); found {
			cp := liv.Clone()
			// Strip low-res per-vertex decals on default presets so wing/tail/nacelle
			// skins stay crisp; users can still add explicit decals in the Paint tab.
			cp.Decals = nil
			return &cp
		}
	}
	compMats := make(map[string]string, len(preset.DefaultComponentMaterials))
	for k, v := range preset.DefaultComponentMaterials {
		compMats[k] = v
	}
	livID := preset.DefaultLiveryID
	if livID == "" {
		livID = "blank"
	}
	livName := preset.DefaultLiveryName
	if livName == "" {
		livName = "Bare Aerospace Alloy"
	}
	livScheme := preset.DefaultLiveryScheme
	if livScheme == "" {
		livScheme = "bare_metal"
	}
	return &livery.LiverySpec{
		ID:                 livID,
		Name:               livName,
		BaseScheme:         livScheme,
		ComponentMaterials: compMats,
	}
}

// ApplyLiveryPreset switches the active aircraft's exterior PBR material & decal preset live.
func (c *Controller) ApplyLiveryPreset(presetID string) {
	liv, ok := livery.PresetByID(presetID)
	if !ok {
		return
	}
	cp := liv.Clone()
	c.mu.Lock()
	c.ActiveLivery = &cp
	c.mu.Unlock()
	c.RebuildScene()
	c.MarkDirty(DirtySceneGeom | DirtyLayout)
}

// CycleComponentMaterial cycles a component role ("fuselage", "main_wing", "vstab", "hstab")
// through all 12 aerospace materials in pkg/materials.Catalog().
func (c *Controller) CycleComponentMaterial(role string) {
	cat := materials.Catalog()
	if len(cat) == 0 {
		return
	}
	c.mu.Lock()
	if c.ActiveLivery == nil {
		liv := livery.DefaultForAircraft(c.Store.Snapshot())
		c.ActiveLivery = &liv
	}
	if c.ActiveLivery.ComponentMaterials == nil {
		c.ActiveLivery.ComponentMaterials = make(map[string]string)
	}
	curID := c.ActiveLivery.ComponentMaterials[role]
	nextIdx := 0
	for i, mat := range cat {
		if mat.ID == curID {
			nextIdx = (i + 1) % len(cat)
			break
		}
	}
	nextID := cat[nextIdx].ID
	c.ActiveLivery.ComponentMaterials[role] = nextID
	if role == "vstab" {
		c.ActiveLivery.ComponentMaterials["hstab"] = nextID
		c.ActiveLivery.ComponentMaterials["vtail"] = nextID
	}
	c.mu.Unlock()
	c.RebuildScene()
	c.MarkDirty(DirtySceneGeom | DirtyLayout)
}

// AddLiveryDecal projects a procedural marking or custom Aperture PNG logo onto the active aircraft.
func (c *Controller) AddLiveryDecal(kind string) {
	m := c.Store.Snapshot()
	bbox := math3d.EmptyBBox3()
	if sc := c.Scene(); sc != nil && sc.Primary != nil {
		bbox = sc.Primary.BBox
	}
	lenX := math.Max(bbox.Max.X-bbox.Min.X, 10.0)
	midX := bbox.Min.X + 0.48*lenX
	aftX := bbox.Min.X + 0.80*lenX
	halfSpan := math.Max(m.Ref.BRef*0.5, 4.0)

	var d livery.DecalSpec
	switch kind {
	case livery.DecalStarAndBarsLowVis:
		d = livery.DecalSpec{
			ID:        "decal-star-lowvis",
			Kind:      livery.DecalStarAndBarsLowVis,
			Surface:   livery.SurfaceWingUpper,
			AnchorCAD: math3d.Vec3{X: midX + 0.6, Y: halfSpan * 0.55, Z: 0.2},
			SizeM:     [2]float64{1.2, 0.7},
			MirrorLR:  true,
			Tint:      color.RGBA{R: 185, G: 192, B: 200, A: 255},
			Opacity:   0.88,
		}
	case livery.DecalRoundelTactical:
		d = livery.DecalSpec{
			ID:        "decal-roundel",
			Kind:      livery.DecalRoundelTactical,
			Surface:   livery.SurfaceWingUpper,
			AnchorCAD: math3d.Vec3{X: midX + 0.6, Y: halfSpan * 0.55, Z: 0.2},
			SizeM:     [2]float64{1.1, 1.1},
			MirrorLR:  true,
			Tint:      color.RGBA{R: 70, G: 130, B: 220, A: 255},
			Opacity:   0.92,
		}
	case livery.DecalTailChevron:
		d = livery.DecalSpec{
			ID:        "decal-tail-chevron",
			Kind:      livery.DecalTailChevron,
			Surface:   livery.SurfaceTailFin,
			AnchorCAD: math3d.Vec3{X: aftX, Y: 0.0, Z: bbox.Max.Z * 0.55},
			SizeM:     [2]float64{1.4, 0.9},
			MirrorLR:  true,
			Tint:      color.RGBA{R: 245, G: 158, B: 11, A: 255},
			Opacity:   0.95,
		}
	case livery.DecalDangerIntake:
		d = livery.DecalSpec{
			ID:        "decal-danger-intake",
			Kind:      livery.DecalDangerIntake,
			Surface:   livery.SurfaceFuselageSide,
			AnchorCAD: math3d.Vec3{X: bbox.Min.X + 0.30*lenX, Y: 0.7, Z: 0.0},
			SizeM:     [2]float64{0.9, 0.45},
			MirrorLR:  true,
			Tint:      color.RGBA{R: 239, G: 68, B: 68, A: 255},
			Opacity:   0.95,
		}
	case livery.DecalCustomPNGLogo:
		d = livery.DecalSpec{
			ID:        "decal-aperture-logo",
			Kind:      livery.DecalCustomPNGLogo,
			Surface:   livery.SurfaceFuselageSide,
			AnchorCAD: math3d.Vec3{X: bbox.Min.X + 0.24*lenX, Y: 0.7, Z: 0.1},
			SizeM:     [2]float64{1.3, 0.8},
			MirrorLR:  true,
			Tint:      color.RGBA{R: 255, G: 255, B: 255, A: 255},
			Opacity:   0.96,
			CustomPNG: generateApertureLogoPNG(),
		}
	default:
		return
	}

	c.mu.Lock()
	if c.ActiveLivery == nil {
		liv := livery.DefaultForAircraft(m)
		c.ActiveLivery = &liv
	}
	c.ActiveLivery.Decals = append(c.ActiveLivery.Decals, d)
	c.mu.Unlock()
	c.RebuildScene()
	c.MarkDirty(DirtySceneGeom | DirtyLayout)
}
