package airframevcs

import (
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/evo/neural"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
)

// BuildCopilotInput derives the canonical 5-model AirframeCopilotInput feature
// vectors directly from an AircraftModel, optional HardwareLayout, and ScanReport.
func BuildCopilotInput(cfg ScanConfig, rep ScanReport) neural.AirframeCopilotInput {
	m := cfg.Model
	if m == nil {
		return neural.AirframeCopilotInput{}
	}

	mainWing := findMainWing(m)
	spanM := m.Ref.BRef
	sRef := m.Ref.SRef
	macM := m.Ref.CRef
	if spanM <= 0 {
		spanM = 12.0
	}
	if sRef <= 0 {
		sRef = 36.0
	}
	if macM <= 0 {
		macM = 3.2
	}
	ar := (spanM * spanM) / sRef

	rootChord := macM
	tipChord := 0.35 * macM
	leSweepDeg := 32.0
	teSweepDeg := 12.0
	tcRoot := 0.06
	sparCapMM := 8.0
	if mainWing != nil {
		if mainWing.EffectiveSkinThicknessMM() > 0 {
			sparCapMM = mainWing.EffectiveSkinThicknessMM()
		}
		if len(mainWing.Sections) > 0 {
			if mainWing.Sections[0].Chord > 0 {
				rootChord = mainWing.Sections[0].Chord
			}
			if mainWing.Sections[0].Airfoil.ThickMax > 0 {
				tcRoot = mainWing.Sections[0].Airfoil.ThickMax
			}
			leSweepDeg = mainWing.Sections[0].SweepRad * 180.0 / math.Pi
			last := mainWing.Sections[len(mainWing.Sections)-1]
			if last.Chord > 0 {
				tipChord = last.Chord
			}
		}
	}
	taper := math.Max(0.15, math.Min(0.85, tipChord/math.Max(0.5, rootChord)))

	// Propulsion totals
	totalThrustN := 0.0
	for _, p := range m.Propulsion {
		cnt := math.Max(1, float64(p.Count))
		th := math.Max(p.MaxThrustN, p.MaxABThrustN)
		totalThrustN += th * cnt
	}
	mtow := math.Max(500.0, rep.TotalMassKg)
	twRatio := totalThrustN / (mtow * 9.80665)
	if twRatio <= 0 {
		twRatio = 0.65
	}
	wingLoading := mtow / sRef

	// Intake-wing clearance estimate
	minIntakeClear := 0.65
	if mainWing != nil && len(m.Geometry.Nacelles) > 0 {
		for _, nac := range m.Geometry.Nacelles {
			inletRad := 0.5 * math.Max(nac.InletDia, nac.MaxDia)
			if inletRad <= 0 {
				inletRad = 0.35
			}
			clr := math.Abs(nac.OriginCAD.Z-mainWing.OriginCAD.Z) - (inletRad + 0.05*rootChord)
			if clr < minIntakeClear {
				minIntakeClear = clr
			}
		}
	}

	// Hardware bay metrics
	bayHeatKW := 12.0
	bayCoolKW := 18.0
	bayPwrDrawKW := 24.0
	bayPwrGenKW := 36.0
	bayClashes := 0.0
	bayProtrusions := 0.0
	bayOverlapFrac := 0.0
	bayItemCount := 8.0
	usedBayVol := 0.68
	if cfg.Layout != nil {
		pkgRep := hardware.AuditPackaging(m, cfg.Layout)
		bayHeatKW = math.Max(1.0, pkgRep.HeatRejectKW)
		bayCoolKW = math.Max(2.0, pkgRep.CoolingCapKW)
		bayPwrDrawKW = math.Max(2.0, pkgRep.PowerDrawKW)
		bayPwrGenKW = math.Max(5.0, pkgRep.PowerGenKW)
		bayClashes = float64(len(pkgRep.Clashes))
		bayProtrusions = float64(len(pkgRep.Protrusions))
		bayItemCount = math.Max(1.0, float64(len(cfg.Layout.Items)))
		totOverlap := 0.0
		for _, cl := range pkgRep.Clashes {
			totOverlap += cl.OverlapVolM3
		}
		bayOverlapFrac = math.Min(0.35, totOverlap/2.0)
		usedBayVol = math.Min(1.1, 0.25+0.04*bayItemCount)
	}
	bayThermalMargin := bayCoolKW - bayHeatKW

	// Structural load factor ratio
	nLimit := m.Structure.NLimitPos
	if nLimit <= 0 {
		nLimit = 6.0
	}
	modulusGPa := 72.0
	matLower := strings.ToLower(m.Structure.MaterialSpec)
	switch {
	case strings.Contains(matLower, "cfrp") || strings.Contains(matLower, "carbon"):
		modulusGPa = 165.0
	case strings.Contains(matLower, "ti") || strings.Contains(matLower, "titanium"):
		modulusGPa = 114.0
	}
	rootMomentNm := 0.5 * mtow * 9.80665 * nLimit * 1.5 * (0.44 * 0.5 * spanM)
	capAreaM2 := math.Max(0.15, 0.45*rootChord) * (sparCapMM * 1e-3)
	stressMPa := (rootMomentNm / math.Max(1e-5, capAreaM2*math.Max(0.06, 0.085*rootChord))) * 1e-6
	allowMPa := 260.0 + 3.6*modulusGPa
	rootLoadFactor := math.Max(0.2, math.Min(1.8, stressMPa/allowMPa))

	cgXMAC := 0.27
	if mainWing != nil {
		cgXMAC = math.Max(0.05, math.Min(0.60, (rep.CGXCAD-mainWing.OriginCAD.X)/macM))
	}
	npXMAC := math.Max(0.20, math.Min(0.55, cgXMAC+rep.StaticMarginPct/100.0))
	cgEnvErr := math.Abs(rep.StaticMarginPct - 10.0)

	openBlockers := 0.0
	if cfg.Comments != nil {
		openBlockers = float64(len(cfg.Comments.OpenBlockers()))
	}

	return neural.AirframeCopilotInput{
		BugDoctor: neural.BugDoctorInput{
			StaticMarginPct:      rep.StaticMarginPct,
			IntakeWingClearanceM: minIntakeClear,
			CGEnvelopeErrPct:     cgEnvErr,
			WingRootLoadFactor:   rootLoadFactor,
			RCSFrontalDBSM:       -16.0,
			BayThermalMarginKW:   bayThermalMargin,
			BayClashCount:        bayClashes,
			FuelFraction:         rep.FuelFraction,
			ThrustToWeight:       twRatio,
			WingLoadingKgM2:      wingLoading,
			AspectRatio:          ar,
			OpenBlockerCount:     openBlockers,
		},
		StabilityTrim: neural.StabilityTrimInput{
			CGXMACFrac:   cgXMAC,
			NPXMACFrac:   npXMAC,
			TailVolumeVh: 0.58,
			WingAR:       ar,
			LESweepDeg:   leSweepDeg,
			Mach:         0.85,
			CLCruise:     0.28,
			Cm0:          -0.02,
			MassKg:       mtow,
			MACM:         macM,
		},
		StealthAdvisor: neural.StealthAdvisorInput{
			LESweepDeg:         math.Max(15, math.Min(65, math.Abs(leSweepDeg))),
			TESweepDeg:         teSweepDeg,
			ChineAngleDeg:      30.0,
			VTailCantDeg:       28.0,
			SDuctOffsetRatio:   0.65,
			RAMAttenuationDB:   12.0,
			WingAreaM2:         sRef,
			FinenessRatio:      9.0,
			BayDoorSerration:   0.8,
			ExternalStoreCount: float64(len(m.Geometry.Stores)),
		},
		FlutterOracle: neural.FlutterOracleInput{
			SpanM:              spanM,
			RootChordM:         rootChord,
			TaperRatio:         taper,
			LESweepDeg:         leSweepDeg,
			TCRoot:             tcRoot,
			SparCapThickMM:     sparCapMM,
			NLimitG:            nLimit,
			MTOWKg:             mtow,
			MaxMach:            1.4,
			MaterialModulusGPa: modulusGPa,
		},
		BayCritic: neural.BayCriticInput{
			UsedBayVolumeFrac: usedBayVol,
			OverlapVolumeFrac: bayOverlapFrac,
			ProtrusionCount:   bayProtrusions,
			HeatRejectKW:      bayHeatKW,
			CoolingCapKW:      bayCoolKW,
			PowerDrawKW:       bayPwrDrawKW,
			PowerGenKW:        bayPwrGenKW,
			BayCGXErrM:        rep.CGXCAD - m.Ref.MRCCAD.X,
			BayCGZErrM:        0.0,
			InternalItemCount: bayItemCount,
		},
	}
}
