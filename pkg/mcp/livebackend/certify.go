package livebackend

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

	"github.com/NullPunktsystems/Aperture/pkg/aero/geombridge"
	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	"github.com/NullPunktsystems/Aperture/pkg/flight"
	flightbridge "github.com/NullPunktsystems/Aperture/pkg/flight/bridge"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/mcp"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/fastpng"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
)

const (
	certifySheetWidth  = 1280
	certifySheetHeight = 720
)

// CertifyCheck captures the outcome of a single certification gate.
type CertifyCheck struct {
	ID      string         `json:"id"`
	Passed  bool           `json:"passed"`
	Summary string         `json:"summary"`
	Metrics map[string]any `json:"metrics,omitempty"`
}

// FlyingQualitiesSummary reports 6-DOF linearized dynamic stability modes and
// MIL-STD-1797 flying-qualities compliance at the cruise trim point.
type FlyingQualitiesSummary struct {
	Available             bool               `json:"available"`
	StaticMarginPct       float64            `json:"static_margin_pct"`
	ShortPeriodZeta       float64            `json:"short_period_zeta"`
	ShortPeriodOmegaNRadS float64            `json:"short_period_omega_n_rad_s"`
	ShortPeriodLevel      int                `json:"short_period_level"`
	PhugoidZeta           float64            `json:"phugoid_zeta"`
	PhugoidPeriodS        float64            `json:"phugoid_period_s"`
	PhugoidLevel          int                `json:"phugoid_level"`
	DutchRollZeta         float64            `json:"dutch_roll_zeta"`
	DutchRollOmegaNRadS   float64            `json:"dutch_roll_omega_n_rad_s"`
	CAP                   float64            `json:"cap"`
	OverallLevel          int                `json:"mil1797_overall_level"`
	CooperHarperEst       int                `json:"cooper_harper_est"`
	PassedLevel1          bool               `json:"passed_level1"`
	Modes                 []flight.EigenMode `json:"modes"`
	Note                  string             `json:"note,omitempty"`
}

func (lb *LiveBackend) handleAircraftCertifyBuild(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	rawDir, _ := args["output_dir"].(string)
	outDir, err := resolveCertifyOutputDir(rawDir)
	if err != nil {
		return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: err.Error()}
	}

	defMach, defAlt := defaultCruisePoint(m)
	cruiseMach := floatArg(args, "cruise_mach", defMach)
	cruiseAltM := floatArg(args, "cruise_alt_m", defAlt)
	if !isFiniteNum(cruiseMach) || cruiseMach <= 0.05 || cruiseMach > 5.0 {
		return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: fmt.Sprintf("invalid cruise_mach %.3f (must be in (0.05, 5.0])", cruiseMach)}
	}
	if !isFiniteNum(cruiseAltM) || cruiseAltM < 0 || cruiseAltM > 40000 {
		return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: fmt.Sprintf("invalid cruise_alt_m %.1f (must be in [0, 40000])", cruiseAltM)}
	}

	lb.mu.RLock()
	var hw *hardware.HardwareLayout
	if lb.activeHardware != nil {
		hw = lb.activeHardware.Clone()
	}
	lb.mu.RUnlock()

	// Gate 1: Physical buildability (DFM connectivity, attachment, spar depth, OML packaging, airworthiness).
	buildSummary := evaluateBuildabilitySummary(m, hw)
	pulse := computePhysicsPulse(m, hw)
	rich := computeRichTelemetry(m, hw)

	fixHints := make([]string, 0, len(buildSummary.Blockers))
	for _, b := range buildSummary.Blockers {
		if b.FixHint != "" {
			fixHints = append(fixHints, fmt.Sprintf("[%s:%s] %s", b.RuleID, b.ComponentID, b.FixHint))
		}
	}

	buildCheck := CertifyCheck{
		ID:     "buildability",
		Passed: buildSummary.Buildable && buildSummary.BlockerCount == 0,
		Summary: fmt.Sprintf(
			"status=%s blockers=%d failing_components=%d",
			buildSummary.Status,
			buildSummary.BlockerCount,
			len(buildSummary.FailingComponentIDs),
		),
		Metrics: map[string]any{
			"status":        buildSummary.Status,
			"blocker_count": buildSummary.BlockerCount,
		},
	}

	// Gate 2: Aerodynamic stability (VLM / geombridge) evaluated about true built-up CG.
	aeroCheck, aeroHint := evaluateCertifyAeroStability(ctx, m, hw, cruiseMach, cruiseAltM)
	if aeroHint != "" {
		fixHints = append(fixHints, aeroHint)
	}

	// Gate 3: 6-DOF cruise flight trim convergence & MIL-STD-1797 flying qualities.
	trimCheck, trimHint, fqSummary := lb.evaluateCertifyFlightTrim(m, cruiseMach, cruiseAltM, rich.BalanceAndPerformance.StaticMarginPct)
	if trimHint != "" {
		fixHints = append(fixHints, trimHint)
	}

	checks := []CertifyCheck{buildCheck, aeroCheck, trimCheck}
	passedChecks := 0
	for _, c := range checks {
		if c.Passed {
			passedChecks++
		}
	}
	certifiable := passedChecks == len(checks)

	// Render 1280x720 2x2 4-view visual contact sheet PNG.
	pngBytes, err := lb.renderCertifyContactSheet(m, buildSummary, pulse, certifiable)
	if err != nil {
		return nil, fmt.Errorf("render certify contact sheet: %w", err)
	}

	pngPath := filepath.Join(outDir, "contact_sheet.png")
	pngFile, err := os.OpenFile(pngPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC|syscall.O_NOFOLLOW, 0o644)
	if err != nil {
		if errors.Is(err, syscall.ELOOP) {
			return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: fmt.Sprintf("refusing to overwrite symlink %q", pngPath)}
		}
		return nil, fmt.Errorf("write contact sheet %q: %w", pngPath, err)
	}
	if _, err := pngFile.Write(pngBytes); err != nil {
		_ = pngFile.Close()
		return nil, fmt.Errorf("write contact sheet %q: %w", pngPath, err)
	}
	if err := pngFile.Close(); err != nil {
		return nil, fmt.Errorf("close contact sheet %q: %w", pngPath, err)
	}

	sum := sha256.Sum256(pngBytes)
	payload := map[string]any{
		"revision_id":       m.Revision,
		"certifiable":       certifiable,
		"passed_checks":     passedChecks,
		"total_checks":      len(checks),
		"cruise_mach":       cruiseMach,
		"cruise_alt_m":      cruiseAltM,
		"checks":            checks,
		"buildability":      buildSummary,
		"physics_pulse":     pulse,
		"flying_qualities":  fqSummary,
		"contact_sheet_png": pngPath,
		"png_bytes":         len(pngBytes),
		"png_sha256":        hex.EncodeToString(sum[:]),
		"fix_hints":         fixHints,
	}
	attachRichTelemetry(payload, rich)

	if boolArg(args, "return_inline_base64", false) {
		metaJSON, err := model.CanonicalJSON(payload)
		if err != nil {
			return nil, fmt.Errorf("encode certify metadata: %w", err)
		}
		return &mcp.CallToolResult{
			Content: []mcp.ContentBlock{
				{Type: "text", Text: string(metaJSON)},
				{
					Type:     "image",
					MimeType: "image/png",
					Data:     base64.StdEncoding.EncodeToString(pngBytes),
				},
			},
		}, nil
	}

	return payload, nil
}

func evaluateCertifyAeroStability(ctx context.Context, m *model.AircraftModel, hw *hardware.HardwareLayout, cruiseMach, cruiseAltM float64) (CertifyCheck, string) {
	mm := flightbridge.BuildMassModelWithHardware(m, hw)
	ms, massErr := mm.Compute()
	evalModel := *m
	evalMassKg := 0.0
	evalCGX := evalModel.Ref.MRCCAD.X
	if massErr == nil && isFiniteNum(ms.MassKg) && ms.MassKg > 1.0 &&
		isFiniteNum(ms.CGCAD.X) && isFiniteNum(ms.CGCAD.Y) && isFiniteNum(ms.CGCAD.Z) {
		evalMassKg = ms.MassKg
		if len(m.MassItems) > 0 || (hw != nil && len(hw.Items) > 0) {
			evalModel.Ref.MRCCAD = ms.CGCAD
			evalCGX = ms.CGCAD.X
		}
	}

	vlmMach := math.Min(0.82, cruiseMach)
	rep, err := geombridge.EvaluateAircraftAero(ctx, &evalModel, geombridge.FlowCondition{
		Mach:      vlmMach,
		AltitudeM: cruiseAltM,
		AlphaRad:  2.0 * math.Pi / 180.0,
		BetaRad:   0.0,
	})
	if err != nil || rep == nil || rep.L2 == nil {
		errMsg := "VLM aerodynamic evaluation failed"
		if err != nil {
			errMsg = fmt.Sprintf("VLM aerodynamic evaluation failed: %v", err)
		}
		return CertifyCheck{
			ID:      "aero_stability",
			Passed:  false,
			Summary: errMsg,
		}, "[AERO-STAB] Ensure valid lifting surfaces (main_wing + empennage) with finite positive chord and span"
	}

	d := rep.L2.Derivs
	clAlpha := d.CLAlpha
	cmAlpha := d.CmAlpha
	cnBeta := d.CnBeta
	ld := 0.0
	if isFiniteNum(rep.CL) && isFiniteNum(rep.CD) && rep.CD > 1e-6 {
		ld = rep.CL / rep.CD
	}

	claOK := isFiniteNum(clAlpha) && clAlpha > 0
	fbwRelaxed := isFBWRelaxedAircraft(m)
	pitchOK := isFiniteNum(cmAlpha) && (cmAlpha < 0 || (fbwRelaxed && cmAlpha <= 0.6))
	isTailless := isTaillessAircraft(m)
	yawOK := isFiniteNum(cnBeta) && (cnBeta > 0 || (isTailless && cnBeta >= -0.05))
	ldOK := isFiniteNum(ld) && ld >= 5.0

	passed := claOK && pitchOK && yawOK && ldOK
	var issues []string
	var hints []string
	if !claOK {
		issues = append(issues, fmt.Sprintf("CL_alpha=%.3f <= 0", clAlpha))
		hints = append(hints, "Verify main_wing span/chord and positive lift slope")
	}
	if !pitchOK {
		issues = append(issues, fmt.Sprintf("Cm_alpha=%.3f >= 0 (pitch unstable)", cmAlpha))
		hints = append(hints, "Move CG forward of aerodynamic center or enlarge/shift hstab aft so Cm_alpha < 0")
	}
	if !yawOK {
		issues = append(issues, fmt.Sprintf("Cn_beta=%.4f <= 0 (directionally unstable)", cnBeta))
		hints = append(hints, "Add or enlarge vertical stabilizer (vstab/vtail) aft of CG so Cn_beta > 0")
	}
	if !ldOK {
		issues = append(issues, fmt.Sprintf("L/D=%.2f < 5.0", ld))
		hints = append(hints, "Increase wing aspect ratio, incidence/camber, or reduce wetted-area drag so cruise L/D >= 5.0")
	} else if ld < 8.0 && isFighterOrTransportAircraft(m) {
		hints = append(hints, fmt.Sprintf("Warning: cruise L/D=%.2f < 8.0 for fighter/transport; refine airfoil camber/incidence or reduce parasitic drag", ld))
	}

	pitchMode := "static_stable"
	if cmAlpha >= 0 && pitchOK {
		pitchMode = "fbw_relaxed"
	}
	summary := fmt.Sprintf(
		"CLa=%.3f Cm_a=%.3f (%s) Cn_b=%.4f L/D=%.2f",
		sanitizeFinite(clAlpha, 0),
		sanitizeFinite(cmAlpha, 0),
		pitchMode,
		sanitizeFinite(cnBeta, 0),
		sanitizeFinite(ld, 0),
	)
	if len(issues) > 0 {
		summary += " [" + strings.Join(issues, "; ") + "]"
	}

	hint := ""
	if len(hints) > 0 {
		hint = "[AERO-STAB] " + strings.Join(hints, "; ")
	}
	return CertifyCheck{
		ID:      "aero_stability",
		Passed:  passed,
		Summary: summary,
		Metrics: map[string]any{
			"cl_alpha":       sanitizeFinite(clAlpha, 0),
			"cm_alpha":       sanitizeFinite(cmAlpha, 0),
			"cn_beta":        sanitizeFinite(cnBeta, 0),
			"lift_to_drag":   sanitizeFinite(ld, 0),
			"pitch_mode":     pitchMode,
			"eval_mach":      vlmMach,
			"eval_alpha_deg": 2.0,
			"eval_mass_kg":   sanitizeFinite(evalMassKg, 0),
			"eval_cg_x_m":    sanitizeFinite(evalCGX, 0),
		},
	}, hint
}

func (lb *LiveBackend) evaluateCertifyFlightTrim(
	m *model.AircraftModel,
	cruiseMach, cruiseAltM, staticMarginPct float64,
) (CertifyCheck, string, FlyingQualitiesSummary) {
	fq := FlyingQualitiesSummary{
		StaticMarginPct: sanitizeFinite(staticMarginPct, 0),
		Modes:           []flight.EigenMode{},
	}
	ac := lb.buildAircraft6DOF(m)
	st := (atmo.ISA1976{}).Sample(cruiseAltM)
	tas := atmo.TASFromMach(cruiseMach, st)
	res, err := flight.SolveTrim(ac, flight.TrimRequest{
		Mode: flight.TrimLevelCruise,
		TAS:  tas,
		AltM: cruiseAltM,
	})
	if err != nil {
		fq.Note = fmt.Sprintf("6-DOF trim failed: %v", err)
		return CertifyCheck{
			ID:      "flight_trim",
			Passed:  false,
			Summary: fmt.Sprintf("trim solver error: %v", err),
		}, "[FLIGHT-TRIM] Check mass/thrust/reference geometry so level cruise trim converges", fq
	}

	lm := flight.Linearize12(ac, res.State, res.Input)
	qBar := 0.5 * st.Rho * tas * tas
	nOverAlpha := 8.0
	if ac.MassKg > 1.0 && m.Ref.SRef > 0.1 {
		est := (qBar * m.Ref.SRef * 4.8) / (ac.MassKg * stdGravityMPS2)
		if isFiniteNum(est) && est > 1.0 && est < 200.0 {
			nOverAlpha = est
		}
	}
	if hq, hqErr := flight.EvaluateFlyingQualities(lm, nOverAlpha); hqErr == nil && hq != nil {
		fq.Available = true
		fq.CAP = sanitizeFinite(hq.CAP, 0)
		fq.OverallLevel = hq.OverallLevel
		fq.CooperHarperEst = hq.CooperHarperEst
		fq.PassedLevel1 = hq.PassedLevel1
		if hq.Modes != nil {
			fq.Modes = hq.Modes
		}
		for _, mode := range hq.Modes {
			switch mode.Name {
			case "ShortPeriod":
				fq.ShortPeriodZeta = sanitizeFinite(mode.Zeta, 0)
				fq.ShortPeriodOmegaNRadS = sanitizeFinite(mode.OmegaN, 0)
				fq.ShortPeriodLevel = mode.Level
			case "Phugoid":
				fq.PhugoidZeta = sanitizeFinite(mode.Zeta, 0)
				fq.PhugoidPeriodS = sanitizeFinite(mode.PeriodS, 0)
				fq.PhugoidLevel = mode.Level
			case "DutchRoll":
				fq.DutchRollZeta = sanitizeFinite(mode.Zeta, 0)
				fq.DutchRollOmegaNRadS = sanitizeFinite(mode.OmegaN, 0)
			}
		}
	} else if hqErr != nil {
		fq.Note = fmt.Sprintf("linearized eigenmodes unavailable: %v", hqErr)
	}

	alphaDeg := res.AlphaRad * 180.0 / math.Pi
	betaDeg := res.BetaRad * 180.0 / math.Pi
	elevDeg := res.Input.Controls[model.SlotElevator] * 180.0 / math.Pi
	throttle := res.Input.PLA

	convergedOK := res.Diagnostics.Converged
	betaOK := isFiniteNum(betaDeg) && math.Abs(betaDeg) < 1.0
	throttleOK := isFiniteNum(throttle) && throttle > 0 && throttle <= 1.0
	controlsOK := isFiniteNum(alphaDeg) && isFiniteNum(elevDeg)
	dutchRollOK := !fq.Available || (isFiniteNum(fq.DutchRollZeta) && fq.DutchRollZeta >= 0.0)
	passed := convergedOK && betaOK && throttleOK && controlsOK && dutchRollOK

	var issues []string
	var hints []string
	if !convergedOK {
		issues = append(issues, "did not converge")
		hints = append(hints, "Adjust cruise_mach/cruise_alt_m or increase thrust/wing area for level trim")
	}
	if !betaOK {
		issues = append(issues, fmt.Sprintf("|beta|=%.2f deg >= 1.0 deg", math.Abs(betaDeg)))
		hints = append(hints, "Verify lateral symmetry of wings and propulsion")
	}
	if !throttleOK {
		issues = append(issues, fmt.Sprintf("throttle=%.3f outside (0, 1]", throttle))
		hints = append(hints, "Increase installed engine thrust or reduce aircraft drag/mass so cruise throttle is in (0, 1]")
	}
	if !controlsOK {
		issues = append(issues, "non-finite alpha or elevator deflection")
		hints = append(hints, "Verify finite mass, CG, and aerodynamic reference geometry")
	}
	if !dutchRollOK {
		issues = append(issues, fmt.Sprintf("divergent Dutch Roll zeta=%.3f < 0", fq.DutchRollZeta))
		hints = append(hints, fmt.Sprintf("Divergent Dutch Roll (zeta=%.3f < 0): enlarge vertical tail(s) or move vtail/vstab aft to increase directional damping Cnr/Cn_beta", fq.DutchRollZeta))
	}

	summary := fmt.Sprintf(
		"converged=%v alpha=%.2f deg beta=%.2f deg de=%.2f deg throttle=%.3f",
		convergedOK,
		sanitizeFinite(alphaDeg, 0),
		sanitizeFinite(betaDeg, 0),
		sanitizeFinite(elevDeg, 0),
		sanitizeFinite(throttle, 0),
	)
	if len(issues) > 0 {
		summary += " [" + strings.Join(issues, "; ") + "]"
	}

	hint := ""
	if len(hints) > 0 {
		hint = "[FLIGHT-TRIM] " + strings.Join(hints, "; ")
	}
	return CertifyCheck{
		ID:      "flight_trim",
		Passed:  passed,
		Summary: summary,
		Metrics: map[string]any{
			"converged":             convergedOK,
			"alpha_deg":             sanitizeFinite(alphaDeg, 0),
			"beta_deg":              sanitizeFinite(betaDeg, 0),
			"elevator_deg":          sanitizeFinite(elevDeg, 0),
			"throttle":              sanitizeFinite(throttle, 0),
			"tas_m_s":               sanitizeFinite(tas, 0),
			"short_period_zeta":     fq.ShortPeriodZeta,
			"phugoid_zeta":          fq.PhugoidZeta,
			"dutch_roll_zeta":       fq.DutchRollZeta,
			"mil1797_overall_level": fq.OverallLevel,
		},
	}, hint, fq
}

func (lb *LiveBackend) renderCertifyContactSheet(
	m *model.AircraftModel,
	buildSummary BuildabilitySummary,
	pulse PhysicsPulse,
	certifiable bool,
) ([]byte, error) {
	failingSet := make(map[string]bool, len(buildSummary.FailingComponentIDs))
	for _, id := range buildSummary.FailingComponentIDs {
		failingSet[id] = true
	}

	okModel := *m
	okModel.Geometry.Fuselages = make([]model.FuselageSpec, 0, len(m.Geometry.Fuselages))
	okModel.Geometry.Wings = make([]model.WingSpec, 0, len(m.Geometry.Wings))

	failModel := *m
	failModel.Geometry.Fuselages = nil
	failModel.Geometry.Wings = nil

	for i, f := range m.Geometry.Fuselages {
		fid := strings.TrimSpace(f.ID)
		if fid == "" {
			fid = fmt.Sprintf("fuselage_%d", i)
		}
		if failingSet[fid] {
			failModel.Geometry.Fuselages = append(failModel.Geometry.Fuselages, f)
		} else {
			okModel.Geometry.Fuselages = append(okModel.Geometry.Fuselages, f)
		}
	}
	for i, w := range m.Geometry.Wings {
		wid := strings.TrimSpace(w.ID)
		if wid == "" {
			wid = fmt.Sprintf("wing_%d", i)
		}
		if failingSet[wid] {
			failModel.Geometry.Wings = append(failModel.Geometry.Wings, w)
		} else {
			okModel.Geometry.Wings = append(okModel.Geometry.Wings, w)
		}
	}

	primaryMesh := scene.BuildAircraftPreviewMesh(&okModel)
	fullBBox := primaryMesh.BBox

	var movingParts []scene.MovingPartMesh
	var markers []scene.Marker
	if len(failModel.Geometry.Fuselages) > 0 || len(failModel.Geometry.Wings) > 0 {
		failMesh := scene.BuildAircraftPreviewMesh(&failModel)
		if failMesh.TriangleCount() > 0 {
			movingParts = append(movingParts, scene.MovingPartMesh{
				Mesh:  failMesh,
				Role:  "hw_clash",
				Color: color.RGBA{R: 229, G: 62, B: 62, A: 255},
			})
			if !failMesh.BBox.IsEmpty() {
				if fullBBox.IsEmpty() {
					fullBBox = failMesh.BBox
				} else {
					fullBBox.Expand(failMesh.BBox.Min)
					fullBBox.Expand(failMesh.BBox.Max)
				}
			}
		}
		for _, w := range failModel.Geometry.Wings {
			bb := sfWingBBox(w)
			if !bb.IsEmpty() {
				markers = append(markers, scene.Marker{
					Kind:     scene.MarkerDFMViolation,
					Label:    "FAIL:" + w.ID,
					Position: bb.Min.Add(bb.Max).Scale(0.5),
					Color:    color.RGBA{R: 239, G: 68, B: 68, A: 255},
				})
			}
		}
	}

	// Add CG and AC reference markers.
	cgPos := math3d.Vec3{X: pulse.CGXM, Y: 0, Z: m.Ref.MRCCAD.Z}
	acPos := m.Ref.MRCCAD
	if !fullBBox.IsEmpty() {
		markers = append(markers,
			scene.Marker{
				Kind:     scene.MarkerCG,
				Label:    "CG",
				Position: cgPos,
				Color:    color.RGBA{R: 250, G: 204, B: 21, A: 255},
			},
			scene.Marker{
				Kind:     scene.MarkerAC,
				Label:    "AC",
				Position: acPos,
				Color:    color.RGBA{R: 56, G: 189, B: 248, A: 255},
			},
		)
	}

	sc := &scene.Scene{
		Primary:     primaryMesh,
		MovingParts: movingParts,
		Markers:     markers,
		Livery:      lb.getOrInitLivery(m),
		CompNames:   scene.BuildComponentNames(&okModel),
	}

	out := image.NewRGBA(image.Rect(0, 0, certifySheetWidth, certifySheetHeight))
	hw := certifySheetWidth / 2
	hh := certifySheetHeight / 2

	quads := [4]struct {
		label  string
		preset camera.Preset
		rect   image.Rectangle
	}{
		{"3/4 ISO", camera.PresetIso, image.Rect(0, 0, hw, hh)},
		{"TOP PLANFORM", camera.PresetTop, image.Rect(hw, 0, certifySheetWidth, hh)},
		{"SIDE PROFILE", camera.PresetRight, image.Rect(0, hh, hw, certifySheetHeight)},
		{"FRONT HEAD-ON", camera.PresetFront, image.Rect(hw, hh, certifySheetWidth, certifySheetHeight)},
	}

	for _, q := range quads {
		qw, qh := q.rect.Dx(), q.rect.Dy()
		cam := camera.DefaultIso()
		if !fullBBox.IsEmpty() {
			cam.FitBBox(fullBBox)
		}
		cam.Snap(q.preset)

		fb := swrast.NewFramebuffer(qw, qh)
		swrast.Render(fb, sc, swrast.Options{
			Width:       qw,
			Height:      qh,
			Camera:      cam,
			Shading:     swrast.ShadingMatte,
			ShowMarkers: true,
			ShowTriad:   true,
			DarkTheme:   true,
			FXAA:        true,
		})
		draw.Draw(out, q.rect, fb.Image, image.Point{}, draw.Src)
		drawBadge(
			out,
			q.rect.Min.X+12,
			q.rect.Min.Y+10,
			q.label,
			color.RGBA{R: 15, G: 23, B: 42, A: 225},
			color.RGBA{R: 226, G: 232, B: 240, A: 255},
			color.RGBA{R: 71, G: 85, B: 105, A: 255},
		)
	}

	// Status badge in top-right of the 3/4 ISO panel.
	statusText := "CERTIFIABLE"
	statusBg := color.RGBA{R: 20, G: 83, B: 45, A: 235}
	statusFg := color.RGBA{R: 187, G: 247, B: 208, A: 255}
	statusBorder := color.RGBA{R: 34, G: 197, B: 94, A: 255}
	if !certifiable {
		switch buildSummary.BlockerCount {
		case 0:
			statusText = "CERTIFY FAIL"
		case 1:
			statusText = "FAIL: 1 BLOCKER"
		default:
			statusText = fmt.Sprintf("FAIL: %d BLOCKERS", buildSummary.BlockerCount)
		}
		statusBg = color.RGBA{R: 127, G: 29, B: 29, A: 235}
		statusFg = color.RGBA{R: 254, G: 202, B: 202, A: 255}
		statusBorder = color.RGBA{R: 239, G: 68, B: 68, A: 255}
	}
	badgeW := len(statusText)*12 + 16
	drawBadge(out, hw-badgeW-12, 10, statusText, statusBg, statusFg, statusBorder)

	// Crisp 2px CAD divider crosshairs.
	div := color.RGBA{R: 71, G: 85, B: 105, A: 255}
	for x := 0; x < certifySheetWidth; x++ {
		out.SetRGBA(x, hh-1, div)
		out.SetRGBA(x, hh, div)
	}
	for y := 0; y < certifySheetHeight; y++ {
		out.SetRGBA(hw-1, y, div)
		out.SetRGBA(hw, y, div)
	}

	return fastpng.EncodeFastBytes(out)
}

func defaultCruisePoint(m *model.AircraftModel) (mach, altM float64) {
	if m == nil {
		return 0.25, 1500.0
	}
	cls := strings.ToLower(strings.TrimSpace(m.Meta.Classification + " " + m.Meta.Name + " " + strings.Join(m.Meta.Tags, " ")))
	switch {
	case strings.Contains(cls, "fighter") || strings.Contains(cls, "5thgen") || strings.Contains(cls, "stealth") || strings.Contains(cls, "f16") || strings.Contains(cls, "supersonic"):
		return 0.78, 9000.0
	case strings.Contains(cls, "transport") || strings.Contains(cls, "airliner") || strings.Contains(cls, "b747") || strings.Contains(cls, "crm"):
		return 0.78, 10000.0
	case strings.Contains(cls, "uav") || strings.Contains(cls, "hale"):
		return 0.35, 12000.0
	default:
		return 0.20, 1500.0
	}
}

func isFBWRelaxedAircraft(m *model.AircraftModel) bool {
	if m == nil {
		return false
	}
	arch := strings.ToLower(strings.TrimSpace(m.FCS.Architecture))
	if strings.Contains(arch, "fbw") || strings.Contains(arch, "rss") || strings.Contains(arch, "relaxed") {
		return true
	}
	cls := strings.ToLower(strings.TrimSpace(m.Meta.Classification + " " + m.Meta.Name + " " + strings.Join(m.Meta.Tags, " ")))
	return strings.Contains(cls, "fighter") || strings.Contains(cls, "5thgen") || strings.Contains(cls, "f16") || strings.Contains(cls, "stealth")
}

func isTaillessAircraft(m *model.AircraftModel) bool {
	if m == nil {
		return false
	}
	cls := strings.ToLower(strings.TrimSpace(m.Meta.Classification + " " + strings.Join(m.Meta.Tags, " ")))
	return strings.Contains(cls, "tailless") || strings.Contains(cls, "flying_wing") || strings.Contains(cls, "bwb")
}

func isFighterOrTransportAircraft(m *model.AircraftModel) bool {
	if m == nil {
		return false
	}
	cls := strings.ToLower(strings.TrimSpace(m.Meta.Classification + " " + m.Meta.Name + " " + strings.Join(m.Meta.Tags, " ")))
	return strings.Contains(cls, "fighter") || strings.Contains(cls, "5thgen") || strings.Contains(cls, "stealth") ||
		strings.Contains(cls, "f16") || strings.Contains(cls, "transport") || strings.Contains(cls, "airliner") ||
		strings.Contains(cls, "b747") || strings.Contains(cls, "crm")
}

// resolveCertifyOutputDir validates and creates a temp-contained directory for
// certification artifacts, rejecting path traversal and symlink escapes.
func resolveCertifyOutputDir(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		trimmed = filepath.Join(os.TempDir(), "aperture-certify")
	}
	if certifyHasPathTraversal(trimmed) {
		return "", fmt.Errorf("unsafe output_dir %q: path traversal rejected", raw)
	}
	clean := filepath.Clean(trimmed)
	if !filepath.IsAbs(clean) {
		clean = filepath.Join(os.TempDir(), "aperture-certify", clean)
	}
	safeDir, err := verifyCertifyTempContainedPath(clean)
	if err != nil {
		return "", fmt.Errorf("unsafe output_dir %q: %w", raw, err)
	}
	if err := os.MkdirAll(safeDir, 0o755); err != nil {
		return "", fmt.Errorf("create output_dir %q: %w", safeDir, err)
	}
	fi, err := os.Lstat(safeDir)
	if err != nil || fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
		return "", fmt.Errorf("output_dir %q is not a regular directory", safeDir)
	}
	return safeDir, nil
}

type certifyTempRoot struct {
	raw      string
	resolved string
}

func certifyAllowedTempRoots() ([]certifyTempRoot, error) {
	candidates := []string{os.TempDir()}
	if runtime.GOOS != "windows" && os.TempDir() != "/tmp" {
		candidates = append(candidates, "/tmp")
	}
	roots := make([]certifyTempRoot, 0, len(candidates))
	for _, c := range candidates {
		abs, err := filepath.Abs(c)
		if err != nil {
			continue
		}
		res, err := filepath.EvalSymlinks(abs)
		if err != nil {
			res = filepath.Clean(abs)
		}
		roots = append(roots, certifyTempRoot{raw: filepath.Clean(abs), resolved: filepath.Clean(res)})
	}
	if len(roots) == 0 {
		return nil, fmt.Errorf("no valid temp directory roots available")
	}
	return roots, nil
}

func verifyCertifyTempContainedPath(target string) (string, error) {
	roots, err := certifyAllowedTempRoots()
	if err != nil {
		return "", err
	}
	clean := filepath.Clean(target)
	if !filepath.IsAbs(clean) {
		return "", fmt.Errorf("expected absolute path, got %q", target)
	}

	matchedRoot := ""
	for _, r := range roots {
		if certifyIsWithinRoot(clean, r.resolved) {
			matchedRoot = r.resolved
			break
		}
	}
	if matchedRoot == "" {
		for _, r := range roots {
			if certifyIsWithinRoot(clean, r.raw) {
				rel, relErr := filepath.Rel(r.raw, clean)
				if relErr != nil || certifyHasPathTraversal(rel) {
					return "", fmt.Errorf("path %q escapes allowed temp root %q", target, r.resolved)
				}
				clean = filepath.Join(r.resolved, rel)
				matchedRoot = r.resolved
				break
			}
		}
	}
	if matchedRoot == "" {
		return "", fmt.Errorf("path %q escapes allowed temp root %q", target, roots[0].resolved)
	}

	rel, err := filepath.Rel(matchedRoot, clean)
	if err != nil || certifyHasPathTraversal(rel) {
		return "", fmt.Errorf("path %q escapes allowed temp root %q", target, matchedRoot)
	}
	cur := matchedRoot
	if rel != "." {
		for _, seg := range strings.Split(rel, string(filepath.Separator)) {
			if seg == "" || seg == "." {
				continue
			}
			cur = filepath.Join(cur, seg)
			fi, lErr := os.Lstat(cur)
			if lErr != nil {
				if os.IsNotExist(lErr) {
					break
				}
				return "", fmt.Errorf("stat %q: %w", cur, lErr)
			}
			if fi.Mode()&os.ModeSymlink != 0 {
				return "", fmt.Errorf("symlink component %q rejected", cur)
			}
			resolved, rErr := filepath.EvalSymlinks(cur)
			if rErr != nil || !certifyIsWithinRoot(resolved, matchedRoot) {
				return "", fmt.Errorf("path %q resolves outside temp root %q", cur, matchedRoot)
			}
		}
	}
	return clean, nil
}

func certifyIsWithinRoot(path, root string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	return rel == "." || (!strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel))
}

func certifyHasPathTraversal(p string) bool {
	if strings.Contains(p, "\x00") {
		return true
	}
	for _, seg := range strings.FieldsFunc(p, func(r rune) bool { return r == '/' || r == '\\' }) {
		if seg == ".." {
			return true
		}
	}
	return false
}

// Crisp 5x7 uppercase/digit bitmap font for 2x-scaled contact-sheet labels.
var certifyGlyphs = map[rune][7]uint8{
	'0': {0x0E, 0x11, 0x13, 0x15, 0x19, 0x11, 0x0E},
	'1': {0x04, 0x0C, 0x04, 0x04, 0x04, 0x04, 0x0E},
	'2': {0x0E, 0x11, 0x01, 0x06, 0x08, 0x10, 0x1F},
	'3': {0x1E, 0x01, 0x01, 0x0E, 0x01, 0x01, 0x1E},
	'4': {0x02, 0x06, 0x0A, 0x12, 0x1F, 0x02, 0x02},
	'5': {0x1F, 0x10, 0x1E, 0x01, 0x01, 0x11, 0x0E},
	'6': {0x06, 0x08, 0x10, 0x1E, 0x11, 0x11, 0x0E},
	'7': {0x1F, 0x01, 0x02, 0x04, 0x08, 0x08, 0x08},
	'8': {0x0E, 0x11, 0x11, 0x0E, 0x11, 0x11, 0x0E},
	'9': {0x0E, 0x11, 0x11, 0x0F, 0x01, 0x02, 0x0C},
	'A': {0x0E, 0x11, 0x11, 0x1F, 0x11, 0x11, 0x11},
	'B': {0x1E, 0x11, 0x11, 0x1E, 0x11, 0x11, 0x1E},
	'C': {0x0E, 0x11, 0x10, 0x10, 0x10, 0x11, 0x0E},
	'D': {0x1C, 0x12, 0x11, 0x11, 0x11, 0x12, 0x1C},
	'E': {0x1F, 0x10, 0x10, 0x1E, 0x10, 0x10, 0x1F},
	'F': {0x1F, 0x10, 0x10, 0x1E, 0x10, 0x10, 0x10},
	'H': {0x11, 0x11, 0x11, 0x1F, 0x11, 0x11, 0x11},
	'I': {0x0E, 0x04, 0x04, 0x04, 0x04, 0x04, 0x0E},
	'K': {0x11, 0x12, 0x14, 0x18, 0x14, 0x12, 0x11},
	'L': {0x10, 0x10, 0x10, 0x10, 0x10, 0x10, 0x1F},
	'M': {0x11, 0x1B, 0x15, 0x15, 0x11, 0x11, 0x11},
	'N': {0x11, 0x19, 0x15, 0x13, 0x11, 0x11, 0x11},
	'O': {0x0E, 0x11, 0x11, 0x11, 0x11, 0x11, 0x0E},
	'P': {0x1E, 0x11, 0x11, 0x1E, 0x10, 0x10, 0x10},
	'R': {0x1E, 0x11, 0x11, 0x1E, 0x14, 0x12, 0x11},
	'S': {0x0F, 0x10, 0x10, 0x0E, 0x01, 0x01, 0x1E},
	'T': {0x1F, 0x04, 0x04, 0x04, 0x04, 0x04, 0x04},
	'Y': {0x11, 0x11, 0x0A, 0x04, 0x04, 0x04, 0x04},
	'/': {0x01, 0x02, 0x02, 0x04, 0x08, 0x08, 0x10},
	'-': {0x00, 0x00, 0x00, 0x1F, 0x00, 0x00, 0x00},
	':': {0x00, 0x04, 0x04, 0x00, 0x04, 0x04, 0x00},
	' ': {0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00},
}

func drawBadge(img *image.RGBA, x, y int, text string, bg, fg, border color.RGBA) {
	const scale = 2
	charW := 6 * scale
	charH := 7 * scale
	padX, padY := 8, 5
	bw := len(text)*charW + padX*2 - scale
	bh := charH + padY*2

	b := img.Bounds()
	for py := y; py < y+bh; py++ {
		if py < b.Min.Y || py >= b.Max.Y {
			continue
		}
		for px := x; px < x+bw; px++ {
			if px < b.Min.X || px >= b.Max.X {
				continue
			}
			isBorder := px == x || px == x+bw-1 || py == y || py == y+bh-1
			if isBorder {
				img.SetRGBA(px, py, border)
				continue
			}
			dst := img.RGBAAt(px, py)
			a := float64(bg.A) / 255.0
			inv := 1.0 - a
			img.SetRGBA(px, py, color.RGBA{
				R: uint8(float64(bg.R)*a + float64(dst.R)*inv),
				G: uint8(float64(bg.G)*a + float64(dst.G)*inv),
				B: uint8(float64(bg.B)*a + float64(dst.B)*inv),
				A: 255,
			})
		}
	}

	cx := x + padX
	cy := y + padY
	for _, r := range strings.ToUpper(text) {
		glyph, ok := certifyGlyphs[r]
		if !ok {
			cx += charW
			continue
		}
		for row := 0; row < 7; row++ {
			bits := glyph[row]
			for col := 0; col < 5; col++ {
				if bits&(1<<(4-col)) == 0 {
					continue
				}
				for sy := 0; sy < scale; sy++ {
					for sx := 0; sx < scale; sx++ {
						px := cx + col*scale + sx
						py := cy + row*scale + sy
						if px >= b.Min.X && px < b.Max.X && py >= b.Min.Y && py < b.Max.Y {
							img.SetRGBA(px, py, fg)
						}
					}
				}
			}
		}
		cx += charW
	}
}
