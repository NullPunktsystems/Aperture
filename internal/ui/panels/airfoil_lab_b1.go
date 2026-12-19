package panels

import (
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/santokki/widget"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/geom/airfoil"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/filedialog"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

const maxSeligDatBytes = 2 << 20 // 2 MiB hard cap for imported .dat airfoil files

// IsNACA4Airfoil reports whether spec is a parametric NACA 4-digit airfoil.
// Non-NACA4 specs (.dat/selig, naca5, naca6, cst, sc2, biconvex, diamond) return false
// so NACA4 sliders cannot silently clobber them.
func IsNACA4Airfoil(spec model.AirfoilSpec) bool {
	t := strings.ToLower(strings.TrimSpace(spec.Type))
	return t == "" || t == "naca4"
}

// FormatNACA4CodeWithPos formats a 4-digit NACA code from camber (%), camber position (%),
// and thickness (%) — e.g. (2, 40, 12) -> "2412", (0, 40, 12) -> "0012".
func FormatNACA4CodeWithPos(camberPct, camberPosPct, thickPct float64) string {
	camber := int(math.Round(clampF64(camberPct, 0.0, 9.0)))
	pos := int(math.Round(clampF64(camberPosPct, 10.0, 90.0) / 10.0))
	if pos < 1 {
		pos = 1
	}
	if pos > 9 {
		pos = 9
	}
	thick := int(math.Round(clampF64(thickPct, 3.0, 30.0)))
	if camber <= 0 {
		return fmt.Sprintf("00%02d", thick)
	}
	return fmt.Sprintf("%d%d%02d", camber, pos, thick)
}

// ParseNACA4ParamsFull extracts (thickness %, max camber %, max camber position %)
// from an AirfoilSpec.
func ParseNACA4ParamsFull(af model.AirfoilSpec) (thickPct, camberPct, camberPosPct float64) {
	thickPct = 12.0
	camberPct = 0.0
	camberPosPct = 40.0
	if af.ThickMax > 0 {
		thickPct = clampF64(af.ThickMax*100.0, 3.0, 30.0)
	}
	code := strings.TrimSpace(af.Code)
	if len(code) == 4 &&
		code[0] >= '0' && code[0] <= '9' &&
		code[1] >= '0' && code[1] <= '9' &&
		code[2] >= '0' && code[2] <= '9' &&
		code[3] >= '0' && code[3] <= '9' {
		camberPct = clampF64(float64(code[0]-'0'), 0.0, 9.0)
		if p := int(code[1] - '0'); p >= 1 && p <= 9 {
			camberPosPct = float64(p * 10)
		}
		thickPct = clampF64(float64((code[2]-'0')*10+(code[3]-'0')), 3.0, 30.0)
		return thickPct, camberPct, camberPosPct
	}
	if len(code) >= 2 {
		d1, d2 := code[len(code)-2], code[len(code)-1]
		if d1 >= '0' && d1 <= '9' && d2 >= '0' && d2 <= '9' {
			thickPct = clampF64(float64((d1-'0')*10+(d2-'0')), 3.0, 30.0)
		}
	}
	return thickPct, camberPct, camberPosPct
}

// ApplyNACA4Params updates a NACA4 AirfoilSpec from slider values.
// If current is non-NACA4 (.dat/selig, naca5, cst, etc.) and forceSwitch is false,
// it refuses to overwrite and returns (current, false).
func ApplyNACA4Params(current model.AirfoilSpec, camberPct, camberPosPct, thickPct float64, forceSwitch bool) (model.AirfoilSpec, bool) {
	if !IsNACA4Airfoil(current) && !forceSwitch {
		return current, false
	}
	code := FormatNACA4CodeWithPos(camberPct, camberPosPct, thickPct)
	return model.AirfoilSpec{
		Type:     "naca4",
		Code:     code,
		ThickMax: clampF64(thickPct, 3.0, 30.0) / 100.0,
	}, true
}

// ParseNACA45Code validates and converts a 4-digit or 5-digit NACA string
// (with optional "NACA" prefix) into a canonical model.AirfoilSpec.
func ParseNACA45Code(raw string) (model.AirfoilSpec, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return model.AirfoilSpec{}, errors.New("enter a 4- or 5-digit NACA code (e.g. 2412 or 23012)")
	}
	up := strings.ToUpper(s)
	up = strings.TrimPrefix(up, "NACA")
	code := strings.TrimSpace(up)
	for i := 0; i < len(code); i++ {
		if code[i] < '0' || code[i] > '9' {
			return model.AirfoilSpec{}, fmt.Errorf("invalid NACA code %q: digits only", raw)
		}
	}
	switch len(code) {
	case 4:
		sec, err := airfoil.NACA4Code(code, 49, true)
		if err != nil {
			return model.AirfoilSpec{}, err
		}
		return model.AirfoilSpec{Type: "naca4", Code: code, ThickMax: sec.ThicknessRatio}, nil
	case 5:
		sec, err := airfoil.NACA5Code(code, 49, true)
		if err != nil {
			return model.AirfoilSpec{}, err
		}
		return model.AirfoilSpec{Type: "naca5", Code: code, ThickMax: sec.ThicknessRatio}, nil
	default:
		return model.AirfoilSpec{}, fmt.Errorf("expected 4 or 5 digits, got %q", raw)
	}
}

// SafeImportSeligDat validates path safety and file size (<= 2 MiB), parses the Selig .dat
// file, and returns a portable AirfoilSpec with inline FileRef content.
func SafeImportSeligDat(path string) (model.AirfoilSpec, error) {
	clean := strings.TrimSpace(path)
	if clean == "" {
		return model.AirfoilSpec{}, errors.New("airfoil path is empty")
	}
	if strings.ContainsRune(clean, 0) {
		return model.AirfoilSpec{}, errors.New("airfoil path contains NUL byte")
	}
	for _, seg := range strings.Split(filepath.ToSlash(clean), "/") {
		if seg == ".." {
			return model.AirfoilSpec{}, errors.New("path traversal ('..') is not permitted")
		}
	}
	info, err := os.Stat(clean)
	if err != nil {
		return model.AirfoilSpec{}, fmt.Errorf("stat %q: %w", clean, err)
	}
	if info.IsDir() || !info.Mode().IsRegular() {
		return model.AirfoilSpec{}, fmt.Errorf("%q is not a regular file", clean)
	}
	if info.Size() > maxSeligDatBytes {
		return model.AirfoilSpec{}, fmt.Errorf("selig .dat exceeds %d MiB limit", maxSeligDatBytes>>20)
	}
	f, err := os.Open(clean)
	if err != nil {
		return model.AirfoilSpec{}, fmt.Errorf("open %q: %w", clean, err)
	}
	defer f.Close()

	rawBytes, err := io.ReadAll(io.LimitReader(f, maxSeligDatBytes+1))
	if err != nil {
		return model.AirfoilSpec{}, fmt.Errorf("read %q: %w", clean, err)
	}
	if len(rawBytes) > maxSeligDatBytes {
		return model.AirfoilSpec{}, fmt.Errorf("selig .dat exceeds %d MiB limit", maxSeligDatBytes>>20)
	}
	rawText := strings.TrimSpace(string(rawBytes))
	if rawText == "" {
		return model.AirfoilSpec{}, fmt.Errorf("selig .dat %q is empty", clean)
	}
	sec, err := airfoil.ParseSelig(strings.NewReader(rawText))
	if err != nil {
		return model.AirfoilSpec{}, fmt.Errorf("parse selig .dat %q: %w", clean, err)
	}
	code := strings.TrimSpace(sec.ID)
	if code == "" {
		code = strings.TrimSuffix(filepath.Base(clean), filepath.Ext(clean))
	}
	return model.AirfoilSpec{
		Type:     "selig",
		Code:     code,
		FileRef:  rawText,
		ThickMax: sec.ThicknessRatio,
	}, nil
}

func serializeSeligInline(name string, upper, lower []math3d.Vec2) string {
	var b strings.Builder
	b.WriteString(strings.TrimSpace(name))
	b.WriteByte('\n')
	for i := len(upper) - 1; i >= 0; i-- {
		fmt.Fprintf(&b, " %10.6f %10.6f\n", upper[i].X, upper[i].Y)
	}
	for i := 1; i < len(lower); i++ {
		fmt.Fprintf(&b, " %10.6f %10.6f\n", lower[i].X, lower[i].Y)
	}
	return strings.TrimSpace(b.String())
}

// InvertAirfoilSpec flips an airfoil vertically (y -> -y, swapping upper/lower surfaces)
// and returns a portable inline Selig AirfoilSpec.
func InvertAirfoilSpec(spec model.AirfoilSpec) (model.AirfoilSpec, error) {
	sec, err := airfoil.FromSpec(spec, 65)
	if err != nil || sec == nil || len(sec.Upper) < 2 || len(sec.Lower) < 2 {
		if err == nil {
			err = errors.New("airfoil evaluation produced insufficient points")
		}
		return model.AirfoilSpec{}, err
	}
	invUpper := make([]math3d.Vec2, len(sec.Lower))
	for i, pt := range sec.Lower {
		invUpper[i] = math3d.Vec2{X: pt.X, Y: -pt.Y}
	}
	invLower := make([]math3d.Vec2, len(sec.Upper))
	for i, pt := range sec.Upper {
		invLower[i] = math3d.Vec2{X: pt.X, Y: -pt.Y}
	}
	baseCode := strings.TrimSpace(spec.Code)
	if baseCode == "" {
		baseCode = "0012"
	}
	var newCode string
	if strings.HasSuffix(baseCode, " (Inv)") {
		newCode = strings.TrimSuffix(baseCode, " (Inv)")
	} else {
		newCode = baseCode + " (Inv)"
	}
	inline := serializeSeligInline(newCode, invUpper, invLower)
	parsed, err := airfoil.ParseSelig(strings.NewReader(inline))
	if err != nil {
		return model.AirfoilSpec{}, fmt.Errorf("invert airfoil serialize: %w", err)
	}
	return model.AirfoilSpec{
		Type:     "selig",
		Code:     newCode,
		FileRef:  inline,
		ThickMax: parsed.ThicknessRatio,
	}, nil
}

// BlendAirfoilSpecs linearly interpolates between rootSpec (t=0) and tipSpec (t=1)
// on a common cosine-spaced chord grid, returning a portable inline Selig AirfoilSpec.
func BlendAirfoilSpecs(rootSpec, tipSpec model.AirfoilSpec, t float64, nPerSide int) (model.AirfoilSpec, error) {
	t = clampF64(t, 0.0, 1.0)
	if t <= 1e-6 {
		return rootSpec, nil
	}
	if t >= 1.0-1e-6 {
		return tipSpec, nil
	}
	if nPerSide < 33 {
		nPerSide = 65
	}
	sRoot, err := airfoil.FromSpec(rootSpec, nPerSide)
	if err != nil {
		return model.AirfoilSpec{}, fmt.Errorf("root airfoil: %w", err)
	}
	sTip, err := airfoil.FromSpec(tipSpec, nPerSide)
	if err != nil {
		return model.AirfoilSpec{}, fmt.Errorf("tip airfoil: %w", err)
	}
	xs := airfoil.CosineSpacing(nPerSide)
	upper := make([]math3d.Vec2, len(xs))
	lower := make([]math3d.Vec2, len(xs))
	for i, x := range xs {
		yc0, th0 := sRoot.CamberAt(x)
		yc1, th1 := sTip.CamberAt(x)
		yc := (1.0-t)*yc0 + t*yc1
		th := (1.0-t)*th0 + t*th1
		upper[i] = math3d.Vec2{X: x, Y: yc + 0.5*th}
		lower[i] = math3d.Vec2{X: x, Y: yc - 0.5*th}
	}
	rCode := strings.TrimSpace(rootSpec.Code)
	if rCode == "" {
		rCode = "root"
	}
	tCode := strings.TrimSpace(tipSpec.Code)
	if tCode == "" {
		tCode = "tip"
	}
	code := fmt.Sprintf("Blend(%s->%s %.0f%%)", rCode, tCode, t*100.0)
	inline := serializeSeligInline(code, upper, lower)
	parsed, err := airfoil.ParseSelig(strings.NewReader(inline))
	if err != nil {
		return model.AirfoilSpec{}, fmt.Errorf("blend airfoil serialize: %w", err)
	}
	return model.AirfoilSpec{
		Type:     "selig",
		Code:     code,
		FileRef:  inline,
		ThickMax: parsed.ThicknessRatio,
	}, nil
}

// SetWingStationAirfoil assigns spec to stationIdx (or all stations when stationIdx < 0)
// on wing wIdx with single Undo/Redo support.
func SetWingStationAirfoil(ctrl *app.Controller, wIdx, stationIdx int, spec model.AirfoilSpec) bool {
	if ctrl == nil || ctrl.Store == nil {
		return false
	}
	cur := ctrl.Store.Snapshot()
	if cur == nil || wIdx < 0 || wIdx >= len(cur.Geometry.Wings) {
		return false
	}
	orig := cloneWingSpec(cur.Geometry.Wings[wIdx])
	if len(orig.Sections) == 0 {
		return false
	}
	next := cloneWingSpec(orig)
	desc := fmt.Sprintf("Set %s airfoil to %s", orig.Name, spec.Code)
	if stationIdx < 0 {
		for i := range next.Sections {
			next.Sections[i].Airfoil = spec
		}
	} else if stationIdx < len(next.Sections) {
		next.Sections[stationIdx].Airfoil = spec
		desc = fmt.Sprintf("Set %s station %d airfoil to %s", orig.Name, stationIdx+1, spec.Code)
	} else {
		return false
	}
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("wing-af-%d-%d", wIdx, stationIdx),
		Desc:  desc,
		Paths: []string{"geometry.wings"},
		DoFn: func(m *model.AircraftModel) error {
			if wIdx < len(m.Geometry.Wings) {
				m.Geometry.Wings[wIdx] = cloneWingSpec(next)
			}
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if wIdx < len(m.Geometry.Wings) {
				m.Geometry.Wings[wIdx] = cloneWingSpec(orig)
			}
			return nil
		},
	}
	if err := ctrl.CommitEditInteractive(cmd); err != nil {
		return false
	}
	ctrl.RebuildScene()
	ctrl.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
	return true
}

// BlendWingAirfoils interpolates intermediate wing stations spanwise from the root
// station airfoil (station 0) to the tip station airfoil (station N-1).
// If the wing has only 2 stations, it inserts a midpoint station with the 50% blended airfoil.
func BlendWingAirfoils(ctrl *app.Controller, wIdx int) bool {
	if ctrl == nil || ctrl.Store == nil {
		return false
	}
	cur := ctrl.Store.Snapshot()
	if cur == nil || wIdx < 0 || wIdx >= len(cur.Geometry.Wings) {
		return false
	}
	orig := cloneWingSpec(cur.Geometry.Wings[wIdx])
	if len(orig.Sections) < 2 {
		return false
	}
	next := cloneWingSpec(orig)
	rootSpec := next.Sections[0].Airfoil
	tipSpec := next.Sections[len(next.Sections)-1].Airfoil
	if len(next.Sections) == 2 {
		blended, err := BlendAirfoilSpecs(rootSpec, tipSpec, 0.5, 65)
		if err != nil {
			return false
		}
		a, b := next.Sections[0], next.Sections[1]
		mid := a
		mid.SpanY = 0.5 * (a.SpanY + b.SpanY)
		mid.Chord = 0.5 * (a.Chord + b.Chord)
		mid.SweepRad = 0.5 * (a.SweepRad + b.SweepRad)
		mid.Dihedral = 0.5 * (a.Dihedral + b.Dihedral)
		mid.TwistRad = 0.5 * (a.TwistRad + b.TwistRad)
		mid.SweepFrac = 0.5 * (a.SweepFrac + b.SweepFrac)
		mid.OffsetCAD = math3d.Vec3{
			X: 0.5 * (a.OffsetCAD.X + b.OffsetCAD.X),
			Y: 0.5 * (a.OffsetCAD.Y + b.OffsetCAD.Y),
			Z: 0.5 * (a.OffsetCAD.Z + b.OffsetCAD.Z),
		}
		mid.Airfoil = blended
		next.Sections = []model.WingSection{a, mid, b}
	} else {
		y0 := next.Sections[0].SpanY
		ySpan := math.Max(next.Sections[len(next.Sections)-1].SpanY-y0, 1e-6)
		for i := 1; i < len(next.Sections)-1; i++ {
			t := clampF64((next.Sections[i].SpanY-y0)/ySpan, 0.0, 1.0)
			blended, err := BlendAirfoilSpecs(rootSpec, tipSpec, t, 65)
			if err != nil {
				return false
			}
			next.Sections[i].Airfoil = blended
		}
	}
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("wing-af-blend-%d", wIdx),
		Desc:  fmt.Sprintf("Blend %s root-to-tip airfoils", orig.Name),
		Paths: []string{"geometry.wings"},
		DoFn: func(m *model.AircraftModel) error {
			if wIdx < len(m.Geometry.Wings) {
				m.Geometry.Wings[wIdx] = cloneWingSpec(next)
			}
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if wIdx < len(m.Geometry.Wings) {
				m.Geometry.Wings[wIdx] = cloneWingSpec(orig)
			}
			return nil
		},
	}
	if err := ctrl.CommitEditInteractive(cmd); err != nil {
		return false
	}
	ctrl.RebuildScene()
	ctrl.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
	return true
}

func (p *IDEPropertyGridPanel) drainPendingAirfoilImport() {
	p.afImportMu.Lock()
	spec := p.afPendingSpec
	wingIdx := p.afPendingWing
	staIdx := p.afPendingStation
	errMsg := p.afPendingErr
	p.afPendingSpec = nil
	p.afPendingErr = ""
	p.afImportMu.Unlock()

	if errMsg != "" {
		p.afStatus = errMsg
		p.ctrl.LogConsole("AIRFOIL", "%s", errMsg)
	}
	if spec != nil {
		if SetWingStationAirfoil(p.ctrl, wingIdx, staIdx, *spec) {
			p.afStatus = fmt.Sprintf("Imported %s (t/c=%.1f%%)", spec.Code, spec.ThickMax*100.0)
			p.ctrl.LogConsole("AIRFOIL", "Imported Selig .dat %s (t/c=%.1f%%, embedded inline)", spec.Code, spec.ThickMax*100.0)
		}
	}
}

func (p *IDEPropertyGridPanel) layoutAirfoilLab(gtx layout.Context, th *theme.Theme, m *model.AircraftModel) layout.Dimensions {
	p.drainPendingAirfoilImport()

	if len(m.Geometry.Wings) == 0 {
		return components.PropRowText(gtx, th, "Airfoil Lab", "No lifting surfaces in model", false)
	}
	wIdx := 0
	nFus := len(m.Geometry.Fuselages)
	if sel := int(p.ctrl.SelectedComp); sel > nFus && sel-nFus-1 < len(m.Geometry.Wings) {
		wIdx = sel - nFus - 1
	}
	w := m.Geometry.Wings[wIdx]
	nSta := len(w.Sections)
	if nSta == 0 {
		return components.PropRowText(gtx, th, "Airfoil Lab", "Selected wing has no stations", false)
	}

	// Target station scope: -1 = All Stations, 0..nSta-1 = specific station
	if p.afTargetStation >= nSta {
		p.afTargetStation = -1
	}
	inspectSta := 0
	if p.afTargetStation >= 0 {
		inspectSta = p.afTargetStation
	}
	activeSpec := w.Sections[inspectSta].Airfoil
	activeCode := activeSpec.Code
	if activeCode == "" {
		activeCode = "0012"
	}
	isNACA4 := IsNACA4Airfoil(activeSpec)

	syncKey := fmt.Sprintf("%d|%d|%s|%s|%s", wIdx, inspectSta, activeSpec.Type, activeSpec.Code, activeSpec.FileRef)
	if p.afSyncKey != syncKey {
		p.afSyncKey = syncKey
		p.afThickPct, p.afCamberPct, p.afCamberPosPct = ParseNACA4ParamsFull(activeSpec)
		p.afCodeEd.SingleLine = true
		p.afCodeEd.Submit = true
		p.afCodeEd.SetText(activeCode)
	}
	if p.afCamberPosPct < 10.0 || p.afCamberPosPct > 90.0 {
		p.afCamberPosPct = 40.0
	}

	staOpts := make([]string, 0, nSta+1)
	staOpts = append(staOpts, "All Stations")
	for i := 0; i < nSta; i++ {
		tag := fmt.Sprintf("Station %d", i+1)
		if i == 0 {
			tag += " (Root)"
		} else if i == nSta-1 {
			tag += " (Tip)"
		}
		staOpts = append(staOpts, tag)
	}
	curStaLabel := staOpts[0]
	if p.afTargetStation >= 0 && p.afTargetStation+1 < len(staOpts) {
		curStaLabel = staOpts[p.afTargetStation+1]
	}

	applyAirfoilTarget := func(spec model.AirfoilSpec) {
		SetWingStationAirfoil(p.ctrl, wIdx, p.afTargetStation, spec)
	}
	previewAirfoilTarget := func(spec model.AirfoilSpec) {
		p.previewModelEdit(func(pm *model.AircraftModel) {
			if wIdx >= len(pm.Geometry.Wings) {
				return
			}
			ws := &pm.Geometry.Wings[wIdx]
			if p.afTargetStation < 0 {
				for i := range ws.Sections {
					ws.Sections[i].Airfoil = spec
				}
			} else if p.afTargetStation < len(ws.Sections) {
				ws.Sections[p.afTargetStation].Airfoil = spec
			}
		})
	}
	applyNACA4Input := func() {
		spec, err := ParseNACA45Code(p.afCodeEd.Text())
		if err != nil {
			p.afStatus = err.Error()
			p.ctrl.MarkDirty(app.DirtyLayout)
			return
		}
		p.afStatus = fmt.Sprintf("Applied NACA %s", spec.Code)
		applyAirfoilTarget(spec)
	}

	for {
		ev, ok := p.afCodeEd.Update(gtx)
		if !ok {
			break
		}
		if _, isSub := ev.(widget.SubmitEvent); isSub {
			applyNACA4Input()
		}
	}

	profileType := strings.ToUpper(strings.TrimSpace(activeSpec.Type))
	if profileType == "" {
		profileType = "NACA4"
	}

	rows := []func(gtx layout.Context) layout.Dimensions{
		func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6), Top: unit.Dp(6), Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				h := gtx.Dp(unit.Dp(108))
				gtx.Constraints.Min.Y = h
				gtx.Constraints.Max.Y = h
				return drawAirfoilSpecCanvas(gtx, th, activeSpec, p.afThickPct/100.0, p.afCamberPct/100.0)
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Active Profile", fmt.Sprintf("%s (%s)", activeCode, profileType), false)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropEnum(gtx, th, p.enumState("af_target_sta"), "Target Station", curStaLabel, staOpts, true, func(sel string) {
				p.afTargetStation = -1
				for i := 1; i < len(staOpts); i++ {
					if staOpts[i] == sel {
						p.afTargetStation = i - 1
						break
					}
				}
				p.afSyncKey = ""
				p.ctrl.MarkDirty(app.DirtyLayout)
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			return layoutActionRowInset(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return layoutMaterialInput(gtx, th, &p.afCodeEd, "NACA 4/5 (e.g. 2412, 23012)", 24)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Left: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return components.Button(gtx, th, p.click("af_apply_code"), "Apply NACA", components.ButtonSecondary, components.ButtonCompact, false, applyNACA4Input)
						})
					}),
				)
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			return layoutActionRowInset(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							gtx.Constraints.Min.X = gtx.Constraints.Max.X
							return components.Button(gtx, th, p.click("af_import_dat"), "Import .dat...", components.ButtonSecondary, components.ButtonCompact, false, func() {
								wingIdx := wIdx
								staIdx := p.afTargetStation
								go func() {
									path, err := pickSeligDatFile()
									if err != nil {
										if errors.Is(err, filedialog.ErrCanceled) {
											return
										}
										p.afImportMu.Lock()
										p.afPendingErr = fmt.Sprintf("Import picker failed: %v", err)
										p.afImportMu.Unlock()
										p.ctrl.MarkDirty(app.DirtyLayout)
										return
									}
									if strings.TrimSpace(path) == "" {
										return
									}
									spec, err := SafeImportSeligDat(path)
									p.afImportMu.Lock()
									if err != nil {
										p.afPendingErr = fmt.Sprintf("Selig .dat import failed: %v", err)
									} else {
										cp := spec
										p.afPendingSpec = &cp
										p.afPendingWing = wingIdx
										p.afPendingStation = staIdx
									}
									p.afImportMu.Unlock()
									p.ctrl.MarkDirty(app.DirtyLayout)
								}()
							})
						})
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Left: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							gtx.Constraints.Min.X = gtx.Constraints.Max.X
							return components.Button(gtx, th, p.click("af_flip_inv"), "Flip / Invert Airfoil", components.ButtonSecondary, components.ButtonCompact, false, func() {
								inv, err := InvertAirfoilSpec(activeSpec)
								if err != nil {
									p.afStatus = fmt.Sprintf("Invert failed: %v", err)
									return
								}
								p.afStatus = "Inverted airfoil -> " + inv.Code
								applyAirfoilTarget(inv)
							})
						})
					}),
				)
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			return layoutActionRowInset(gtx, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return components.Button(gtx, th, p.click("af_blend_rt"), "Blend Root -> Tip Stations", components.ButtonSecondary, components.ButtonCompact, false, func() {
					if BlendWingAirfoils(p.ctrl, wIdx) {
						p.afStatus = "Blended intermediate stations Root -> Tip"
					} else {
						p.afStatus = "Blend requires at least 2 valid wing stations"
					}
				})
			})
		},
	}

	if p.afStatus != "" {
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Status", p.afStatus, false)
		})
	}

	if isNACA4 {
		onNACA4Preview := func() {
			if next, ok := ApplyNACA4Params(activeSpec, p.afCamberPct, p.afCamberPosPct, p.afThickPct, false); ok {
				p.afSyncKey = fmt.Sprintf("%d|%d|naca4|%s|", wIdx, inspectSta, next.Code)
				previewAirfoilTarget(next)
			}
		}
		onNACA4Commit := func() {
			if next, ok := ApplyNACA4Params(activeSpec, p.afCamberPct, p.afCamberPosPct, p.afThickPct, false); ok {
				p.afSyncKey = fmt.Sprintf("%d|%d|naca4|%s|", wIdx, inspectSta, next.Code)
				applyAirfoilTarget(next)
			}
		}
		rows = append(rows,
			p.flyoutSliderRowPreview(th, "af_thick", "Thickness (t/c)", fmt.Sprintf("%.1f%%", p.afThickPct), p.afThickPct, 3.0, 30.0,
				func(v float64) { p.afThickPct = v; onNACA4Preview() },
				func(v float64) { p.afThickPct = v; onNACA4Commit() },
			),
			p.flyoutSliderRowPreview(th, "af_camber", "Max Camber", fmt.Sprintf("%.1f%%", p.afCamberPct), p.afCamberPct, 0.0, 9.0,
				func(v float64) { p.afCamberPct = v; onNACA4Preview() },
				func(v float64) { p.afCamberPct = v; onNACA4Commit() },
			),
			p.flyoutSliderRowPreview(th, "af_cpos", "Max Camber Pos", fmt.Sprintf("%.0f%% c", p.afCamberPosPct), p.afCamberPosPct, 10.0, 90.0,
				func(v float64) { p.afCamberPosPct = v; onNACA4Preview() },
				func(v float64) { p.afCamberPosPct = v; onNACA4Commit() },
			),
		)
	} else {
		rows = append(rows,
			func(gtx layout.Context) layout.Dimensions {
				return components.PropRowText(gtx, th, "NACA 4 Sliders", "Locked ("+profileType+" protected)", true)
			},
			func(gtx layout.Context) layout.Dimensions {
				return layoutActionRowInset(gtx, func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					return components.Button(gtx, th, p.click("af_switch_naca4"), "Switch to NACA 4-Digit", components.ButtonSecondary, components.ButtonCompact, false, func() {
						next, _ := ApplyNACA4Params(activeSpec, p.afCamberPct, p.afCamberPosPct, p.afThickPct, true)
						p.afStatus = "Switched to NACA " + next.Code
						applyAirfoilTarget(next)
					})
				})
			},
		)
	}

	rows = append(rows, func(gtx layout.Context) layout.Dimensions {
		return components.PropCategoryHeader(gtx, th, nil, "Airfoil Presets", true, nil)
	})
	for i, pr := range airfoilPresets {
		preset := pr
		idx := i
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			return components.TreeRow(gtx, th, p.click(fmt.Sprintf("af_%d", idx)), 0, false, false, activeCode == preset.spec.Code, "AF", preset.label, fmt.Sprintf("%.0f%%", preset.thick), func() {
				p.afThickPct = preset.thick
				p.afCamberPct = preset.camber
				p.afCamberPosPct = 40.0
				applyAirfoilTarget(preset.spec)
			})
		})
	}

	dims := p.list.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
		return layout.Inset{Right: unit.Dp(6)}.Layout(gtx, rows[i])
	})
	drawThinScrollbar(gtx, th, &p.list, len(rows), dims)
	return dims
}
