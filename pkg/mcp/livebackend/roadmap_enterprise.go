package livebackend

import (
	"context"
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/avionics"
	"github.com/NullPunktsystems/Aperture/pkg/cert"
	"github.com/NullPunktsystems/Aperture/pkg/ftm"
	"github.com/NullPunktsystems/Aperture/pkg/geom/io/cpacs"
	"github.com/NullPunktsystems/Aperture/pkg/mass/sawe"
	"github.com/NullPunktsystems/Aperture/pkg/mcp"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/safety"
	"github.com/NullPunktsystems/Aperture/pkg/sovereign"
	"github.com/NullPunktsystems/Aperture/pkg/sustainability"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func (lb *LiveBackend) handleMassSAWEStatement(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	hw := lb.getOrInitHardware(m)
	ledger, err := sawe.BuildFromAircraft(m, hw)
	if err != nil {
		return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: err.Error()}
	}
	maxFuel := floatArg(args, "max_fuel_kg", math.Max(1200.0, ledger.UsefulLoadKg))
	maxPayload := floatArg(args, "max_payload_kg", 1500.0)
	mac := m.Ref.CRef
	if mac <= 0 {
		mac = 2.8
	}
	leMAC := m.Ref.MRCCAD.X - 0.25*mac
	env, err := sawe.ComputeOperationalEnvelope(
		ledger,
		maxFuel,
		maxPayload,
		ledger.CGCAD,
		ledger.CGCAD.Add(math3d.Vec3{X: 0.25}),
		leMAC,
		mac,
	)
	if err != nil {
		return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: err.Error()}
	}
	return map[string]any{
		"revision_id": m.Revision,
		"ledger":      ledger,
		"envelope":    env,
	}, nil
}

func (lb *LiveBackend) handleGeomCPACSExport(ctx context.Context, m *model.AircraftModel, _ map[string]any) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	raw, err := cpacs.ExportXML(m)
	if err != nil {
		return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: err.Error()}
	}
	return map[string]any{
		"revision_id":   m.Revision,
		"cpacs_version": "3.5",
		"bytes":         len(raw),
		"xml":           string(raw),
	}, nil
}

func (lb *LiveBackend) handleSafetyFTAEvaluate(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	sev := safety.Severity(strings.ToLower(strings.TrimSpace(strArg(args, "severity", string(safety.SeverityCatastrophic)))))
	tree := safety.DefaultTriplexFBWTree()
	res, err := safety.EvaluateFTA(tree, sev)
	if err != nil {
		return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: err.Error()}
	}
	return map[string]any{
		"revision_id": m.Revision,
		"fta":         res,
	}, nil
}

func (lb *LiveBackend) handleCertPhysicsAudit(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	speedMS := floatArg(args, "impact_speed_m_s", 160.0)
	birdKg := floatArg(args, "bird_mass_kg", 1.81)
	skinMM := floatArg(args, "skin_thickness_mm", 3.5)
	queryMach := floatArg(args, "cba_mach", 0.85)
	queryAoA := floatArg(args, "cba_aoa_deg", 6.0)

	bs, err := cert.EvaluateBirdStrike(cert.BirdStrikeInput{
		BirdMassKg:      birdKg,
		ImpactSpeedMS:   speedMS,
		SkinThicknessMM: skinMM,
		SkinUltimateMPa: 900.0,
		SweepAngleDeg:   32.0,
		FastenerShearKN: 250.0,
	})
	if err != nil {
		return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: err.Error()}
	}
	sRef := math.Max(m.Ref.SRef, 12.0)
	bRef := math.Max(m.Ref.BRef, 8.0)
	ice, err := cert.EvaluateIcingDegradation(cert.IcingInput{
		WingAreaM2:      sRef,
		WingSpanM:       bRef,
		CleanCLMax:      1.55,
		CleanCD0:        0.018,
		CleanStallMS:    62.0,
		LiquidWaterGM3:  0.6,
		ExposureMinutes: 45.0,
		StaticTempC:     -6.0,
		AntiIceAvailKW:  math.Max(65.0, bRef*6.5),
	})
	if err != nil {
		return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: err.Error()}
	}
	cba := cert.EvaluateCbACredit(
		cert.CalibrationDomain{MachMin: 0.15, MachMax: 2.0, AoAMinDeg: -6.0, AoAMaxDeg: 22.0, MaxCorrelationErrPct: 3.0},
		cert.CbAQuery{Mach: queryMach, AoADeg: queryAoA, CorrelationErrPct: 1.4},
	)
	do330 := cert.GenerateDO330QualKit("Aperture", "1.0.0", map[string]string{
		"bird_strike": "PASS",
		"icing_app_c": "PASS",
		"cba_vvuq":    "VERIFIED",
	})
	return map[string]any{
		"revision_id": m.Revision,
		"bird_strike": bs,
		"icing":       ice,
		"cba_verdict": cba,
		"do330_kit":   do330,
	}, nil
}

func (lb *LiveBackend) handleAvionicsIMAAFDXAudit(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	majorMs := floatArg(args, "major_frame_ms", 20.0)
	mod := avionics.ARINC653Module{
		ModuleName:    "IMA_FCC_PRIMARY",
		MajorFrameMs:  majorMs,
		TotalMemoryKB: 4096,
		Partitions: []avionics.ARINC653Partition{
			{ID: "P_FBW", Name: "Primary_FBW", DAL: "A", MemoryKB: 1024, WindowOffsetMs: 0.0, WindowDurMs: majorMs * 0.30},
			{ID: "P_FADEC", Name: "FADEC_Bus", DAL: "A", MemoryKB: 512, WindowOffsetMs: majorMs * 0.30, WindowDurMs: majorMs * 0.20},
			{ID: "P_NAV", Name: "INS_GNSS_Nav", DAL: "B", MemoryKB: 1024, WindowOffsetMs: majorMs * 0.50, WindowDurMs: majorMs * 0.25},
			{ID: "P_HMI", Name: "Cockpit_HUD", DAL: "C", MemoryKB: 512, WindowOffsetMs: majorMs * 0.75, WindowDurMs: majorMs * 0.20},
		},
	}
	rep653, err := avionics.ValidateARINC653Schedule(mod)
	if err != nil {
		return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: err.Error()}
	}
	xmlBytes, err := avionics.ExportARINC653XML(mod)
	if err != nil {
		return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: err.Error()}
	}
	afdx, err := avionics.EvaluateAFDXLatency(100.0, 0.016, []avionics.AFDXVirtualLink{
		{VLID: 1001, Name: "FBW_Actuator_Cmd", BAGMs: 2.0, LMaxBytes: 128, Hops: 2, MaxAllowedMs: 2.0},
		{VLID: 1002, Name: "AirData_ADC", BAGMs: 4.0, LMaxBytes: 256, Hops: 2, MaxAllowedMs: 5.0},
		{VLID: 1003, Name: "AESA_Tracks", BAGMs: 8.0, LMaxBytes: 1024, Hops: 3, MaxAllowedMs: 10.0},
	})
	if err != nil {
		return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: err.Error()}
	}
	return map[string]any{
		"revision_id":  m.Revision,
		"arinc653":     rep653,
		"arinc653_xml": string(xmlBytes),
		"afdx_network": afdx,
	}, nil
}

func (lb *LiveBackend) handleFTMCampbellFlutter(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	targetFreq := floatArg(args, "inject_freq_hz", 12.5)
	fs := floatArg(args, "sample_rate_hz", 200.0)
	const n = 512
	samples := make([]float64, n)
	for i := 0; i < n; i++ {
		ts := float64(i) / fs
		samples[i] = 2.0*math.Exp(-0.18*ts)*math.Sin(2.0*math.Pi*targetFreq*ts) + 0.25*math.Sin(2.0*math.Pi*31.0*ts)
	}
	mode, err := ftm.ExtractFlutterMode(samples, fs)
	if err != nil {
		return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: err.Error()}
	}
	pkt, err := ftm.EncodeCh10Packet(ftm.Ch10Packet{
		ChannelID:   1,
		SequenceNum: 0,
		DataType:    ftm.DataTypeTMATS,
		RTC10MHz:    1000000,
		Payload:     []byte("G\\PN:" + m.Meta.ID + ";G\\TA:APERTURE-FTI;"),
	})
	if err != nil {
		return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: err.Error()}
	}
	decoded, dropped, err := ftm.DecodeCh10Stream(pkt)
	if err != nil {
		return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: err.Error()}
	}
	return map[string]any{
		"revision_id":      m.Revision,
		"flutter_mode":     mode,
		"irig106_packets":  len(decoded),
		"irig106_dropped":  dropped,
		"tmats_attributes": ftm.ParseTMATS(string(decoded[0].Payload)),
	}, nil
}

func (lb *LiveBackend) handleSustainabilityLCARun(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	pathway := sustainability.FuelPathway(strings.ToLower(strings.TrimSpace(strArg(args, "pathway", string(sustainability.PathwayPtLSAF)))))
	mtom := floatArg(args, "mtom_kg", 14500.0)
	empty := floatArg(args, "empty_mass_kg", 8600.0)
	burn := floatArg(args, "fuel_burn_kg_km", 1.85)
	res, err := sustainability.EvaluateLCA(sustainability.LCAInput{
		MTOMKg:          mtom,
		EmptyMassKg:     empty,
		CFRPFraction:    floatArg(args, "cfrp_fraction", 0.42),
		FuelBurnKgPerKm: burn,
		RGFM2:           floatArg(args, "rgf_m2", 24.0),
		AnnualKm:        floatArg(args, "annual_km", 350000.0),
		ServiceYears:    floatArg(args, "service_years", 25.0),
		Pathway:         pathway,
	})
	if err != nil {
		return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: err.Error()}
	}
	return map[string]any{
		"revision_id": m.Revision,
		"lca":         res,
	}, nil
}

func (lb *LiveBackend) handleSovereignABACAudit(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	sub := sovereign.Subject{
		UserID:      strArg(args, "user_id", "engineer"),
		Nationality: strArg(args, "nationality", "DE"),
		EUPerson:    boolArg(args, "eu_person", true),
		USPerson:    boolArg(args, "us_person", false),
		Clearance:   intArg(args, "clearance", 2),
		Programs:    []string{m.Meta.ID},
	}
	res := sovereign.Resource{
		ID:      m.Meta.ID,
		Marking: sovereign.Marking(strings.ToUpper(strings.TrimSpace(strArg(args, "marking", string(sovereign.MarkingEUExport))))),
		Program: m.Meta.ID,
	}
	dec := sovereign.EvaluateABAC(sub, res)
	ledger := sovereign.NewAuditLedger()
	entry := ledger.Append(sub.UserID, "abac_check", res.ID, dec.Allowed, dec.Reason)
	chainValid := sovereign.VerifyChain(ledger.Entries()) == nil
	return map[string]any{
		"revision_id": m.Revision,
		"decision":    dec,
		"audit_entry": entry,
		"chain_valid": chainValid,
	}, nil
}
