package panels

import (
	"image"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/geom/airfoil"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/kinematics"
	"github.com/NullPunktsystems/Aperture/pkg/materials"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/schema"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func newB1TestController(t *testing.T) *app.Controller {
	t.Helper()
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	return ctrl
}

func testB1Gtx(w, h int) layout.Context {
	var ops op.Ops
	return layout.Context{
		Ops:         &ops,
		Constraints: layout.Exact(image.Pt(w, h)),
	}
}

func TestB1SubMeter5mmBoundsAndDedupeSchema(t *testing.T) {
	// EffectivePropBounds lowers wing/fuselage length floors to 5 mm (0.005 m).
	for _, key := range []string{"wing.span", "wing.root_chord", "wing.tip_chord", "fus.length", "fus.max_radius"} {
		lo, hi := EffectivePropBounds(schema.PropRowDef{Key: key, Min: 0.6, Max: 25.0})
		if math.Abs(lo-MinInspectorDimM) > 1e-9 || hi != 25.0 {
			t.Fatalf("EffectivePropBounds(%q) = (%g, %g), want (%g, 25)", key, lo, hi, MinInspectorDimM)
		}
	}

	// Fuselage sub-meter 5 mm length/width/height commit & clamp.
	ctrl := newB1TestController(t)
	if !SetFuselageAxisDimensionSubMeter(ctrl, 0, 0, 0.005) {
		t.Fatalf("SetFuselageAxisDimensionSubMeter(length=0.005) returned false")
	}
	f := ctrl.Store.Snapshot().Geometry.Fuselages[0]
	gotLen := f.Sections[len(f.Sections)-1].StationX - f.Sections[0].StationX
	if math.Abs(gotLen-0.005) > 1e-5 {
		t.Fatalf("fuselage length = %.6f m, want 0.005 m", gotLen)
	}

	// Values below 5 mm clamp strictly to 0.005 m.
	if !SetFuselageAxisDimensionSubMeter(ctrl, 0, 1, 0.001) {
		t.Fatalf("SetFuselageAxisDimensionSubMeter(width=0.001) returned false")
	}
	f = ctrl.Store.Snapshot().Geometry.Fuselages[0]
	maxW := 0.0
	for _, s := range f.Sections {
		if s.Width > maxW {
			maxW = s.Width
		}
	}
	if math.Abs(maxW-MinInspectorDimM) > 1e-5 {
		t.Fatalf("clamped fuselage width = %.6f m, want %.6f m", maxW, MinInspectorDimM)
	}

	// FilterSchemaCategories removes conflicting fus.length & fus.max_radius rows.
	sc, err := schema.LoadDefault()
	if err != nil {
		t.Fatalf("schema.LoadDefault: %v", err)
	}
	filtered := FilterSchemaCategories("fuselage", sc.PropertyGrid.Fuselage)
	for _, cat := range filtered {
		for _, r := range cat.Rows {
			if r.Key == "fus.length" || r.Key == "fus.max_radius" {
				t.Fatalf("duplicate conflicting fuselage row %q survived FilterSchemaCategories", r.Key)
			}
		}
	}
}

func TestB1EmptySelectionAircraftOverviewAndWingRole(t *testing.T) {
	ctrl := newB1TestController(t)
	m := ctrl.Store.Snapshot()
	if len(m.Geometry.Wings) == 0 {
		t.Fatalf("expected c172 to have wings")
	}

	// Empty selection must resolve to "aircraft" and NEVER hijack Wings[0].
	kind, fIdx, wIdx := ResolveInspectorTarget(m, 0, "", ctrl.LiveHardware)
	if kind != "aircraft" || fIdx != -1 || wIdx != -1 {
		t.Fatalf("ResolveInspectorTarget(0) = (%q, %d, %d), want (\"aircraft\", -1, -1)", kind, fIdx, wIdx)
	}

	// Selecting a wing resolves to that wing.
	wingCompID := uint32(len(m.Geometry.Fuselages) + 1)
	kind, _, wIdx = ResolveInspectorTarget(m, wingCompID, "", ctrl.LiveHardware)
	if kind != "wing" || wIdx != 0 {
		t.Fatalf("ResolveInspectorTarget(wing0) = (%q, wIdx=%d), want (\"wing\", 0)", kind, wIdx)
	}

	// SetWingRole updates Wing.Role cleanly with Undo/Redo.
	origRole := m.Geometry.Wings[0].Role
	if !SetWingRole(ctrl, 0, "canard") {
		t.Fatalf("SetWingRole(0, canard) returned false")
	}
	if got := ctrl.Store.Snapshot().Geometry.Wings[0].Role; got != "canard" {
		t.Fatalf("wing role = %q, want \"canard\"", got)
	}
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo SetWingRole: %v", err)
	}
	if got := ctrl.Store.Snapshot().Geometry.Wings[0].Role; got != origRole {
		t.Fatalf("wing role after Undo = %q, want %q", got, origRole)
	}
}

func TestB1AirfoilProtectionAgainstNACA4Clobber(t *testing.T) {
	protected := []model.AirfoilSpec{
		{Type: "selig", Code: "CLARK-Y", FileRef: "CLARK-Y\n1.0 0.0\n0.0 0.0\n1.0 0.0"},
		{Type: "naca5", Code: "23012"},
		{Type: "cst", Code: "CST-01", UpperCST: []float64{0.15, 0.15}, LowerCST: []float64{-0.15, -0.15}},
		{Type: "naca6", Code: "64A204"},
	}
	for _, spec := range protected {
		if IsNACA4Airfoil(spec) {
			t.Fatalf("IsNACA4Airfoil(%s) = true, want false", spec.Type)
		}
		got, changed := ApplyNACA4Params(spec, 2.0, 40.0, 12.0, false)
		if changed || got.Type != spec.Type || got.Code != spec.Code {
			t.Fatalf("ApplyNACA4Params clobbered %s without forceSwitch: got=%+v changed=%v", spec.Type, got, changed)
		}
		switched, changed := ApplyNACA4Params(spec, 2.0, 30.0, 15.0, true)
		if !changed || switched.Type != "naca4" || switched.Code != "2315" {
			t.Fatalf("ApplyNACA4Params(forceSwitch=true) = (%+v, %v), want naca4/2315", switched, changed)
		}
	}

	// Valid NACA 4 and NACA 5 code parsing.
	if s4, err := ParseNACA45Code("NACA 2315"); err != nil || s4.Type != "naca4" || s4.Code != "2315" {
		t.Fatalf("ParseNACA45Code(2315) = (%+v, %v)", s4, err)
	}
	if s5, err := ParseNACA45Code("23012"); err != nil || s5.Type != "naca5" || s5.Code != "23012" {
		t.Fatalf("ParseNACA45Code(23012) = (%+v, %v)", s5, err)
	}
	if _, err := ParseNACA45Code("invalid"); err == nil {
		t.Fatalf("expected error for invalid NACA code")
	}
}

func TestB1NonDestructiveMultiSectionSweepAndDihedral(t *testing.T) {
	deg := math.Pi / 180.0
	ws := model.WingSpec{
		ID: "cranked",
		Sections: []model.WingSection{
			{SpanY: 0.0, Chord: 3.0, SweepRad: 10.0 * deg, Dihedral: 2.0 * deg},
			{SpanY: 2.0, Chord: 2.0, SweepRad: 25.0 * deg, Dihedral: 5.0 * deg},
			{SpanY: 5.0, Chord: 1.0, SweepRad: 35.0 * deg, Dihedral: 12.0 * deg},
		},
	}

	// Shift sweep by +10 deg (root 10 -> 20): mid must become 35, tip must become 45.
	ApplyWingSweepDelta(&ws, 20.0)
	wantSweep := []float64{20.0, 35.0, 45.0}
	for i, want := range wantSweep {
		got := ws.Sections[i].SweepRad / deg
		if math.Abs(got-want) > 1e-6 {
			t.Fatalf("section %d sweep = %.3f deg, want %.3f deg", i, got, want)
		}
	}

	// Shift dihedral by -4 deg (tip 12 -> 8): root must become -2, mid must become +1.
	ApplyWingDihedralDelta(&ws, 8.0)
	wantDih := []float64{-2.0, 1.0, 8.0}
	for i, want := range wantDih {
		got := ws.Sections[i].Dihedral / deg
		if math.Abs(got-want) > 1e-6 {
			t.Fatalf("section %d dihedral = %.3f deg, want %.3f deg", i, got, want)
		}
	}
}

func TestB1ThreadSafeSeligDatImportAndInvert(t *testing.T) {
	// Generate a valid Selig .dat file from NACA 2412 in a temp dir.
	sec2412, err := airfoil.NACA4Code("2412", 33, true)
	if err != nil {
		t.Fatalf("NACA4Code(2412): %v", err)
	}
	var datBuf strings.Builder
	if err := sec2412.WriteSelig(&datBuf); err != nil {
		t.Fatalf("WriteSelig: %v", err)
	}
	tmpDir := t.TempDir()
	datPath := filepath.Join(tmpDir, "naca2412.dat")
	if err := os.WriteFile(datPath, []byte(datBuf.String()), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	// Path traversal must be rejected.
	if _, err := SafeImportSeligDat("../etc/passwd"); err == nil {
		t.Fatalf("expected path traversal rejection")
	}

	// Concurrent imports must be race-free.
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			spec, err := SafeImportSeligDat(datPath)
			if err != nil {
				errs <- err
				return
			}
			if spec.Type != "selig" || !strings.Contains(spec.FileRef, "\n") {
				errs <- os.ErrInvalid
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent SafeImportSeligDat error: %v", err)
	}

	// InvertAirfoilSpec flips camber sign while preserving thickness.
	origSpec := model.AirfoilSpec{Type: "naca4", Code: "4412"}
	origSec, err := airfoil.FromSpec(origSpec, 65)
	if err != nil {
		t.Fatalf("FromSpec(4412): %v", err)
	}
	invSpec, err := InvertAirfoilSpec(origSpec)
	if err != nil {
		t.Fatalf("InvertAirfoilSpec: %v", err)
	}
	invSec, err := airfoil.FromSpec(invSpec, 65)
	if err != nil {
		t.Fatalf("FromSpec(inverted): %v", err)
	}
	if math.Abs(invSec.CamberRatio+origSec.CamberRatio) > 0.004 {
		t.Fatalf("inverted camber = %.4f, want approx %.4f", invSec.CamberRatio, -origSec.CamberRatio)
	}
	if math.Abs(invSec.ThicknessRatio-origSec.ThicknessRatio) > 0.004 {
		t.Fatalf("inverted thickness = %.4f, want approx %.4f", invSec.ThicknessRatio, origSec.ThicknessRatio)
	}
}

func TestB1PerStationAirfoilAssignmentAndSpanwiseBlend(t *testing.T) {
	ctrl := newB1TestController(t)

	// Split wing so we have 3 stations (Root, Mid, Tip).
	ctrl.SplitWingSpan(0)
	if got := len(ctrl.Store.Snapshot().Geometry.Wings[0].Sections); got < 3 {
		t.Fatalf("expected >= 3 stations after SplitWingSpan, got %d", got)
	}

	rootSpec := model.AirfoilSpec{Type: "naca4", Code: "4418"}
	tipSpec := model.AirfoilSpec{Type: "naca4", Code: "0008"}
	lastIdx := len(ctrl.Store.Snapshot().Geometry.Wings[0].Sections) - 1

	if !SetWingStationAirfoil(ctrl, 0, 0, rootSpec) {
		t.Fatalf("SetWingStationAirfoil(root) failed")
	}
	if !SetWingStationAirfoil(ctrl, 0, lastIdx, tipSpec) {
		t.Fatalf("SetWingStationAirfoil(tip) failed")
	}
	// Verify per-station assignment did not overwrite the opposite end.
	secs := ctrl.Store.Snapshot().Geometry.Wings[0].Sections
	if secs[0].Airfoil.Code != "4418" || secs[lastIdx].Airfoil.Code != "0008" {
		t.Fatalf("station airfoils = (%q, %q), want (4418, 0008)", secs[0].Airfoil.Code, secs[lastIdx].Airfoil.Code)
	}

	// Blend intermediate station(s) Root -> Tip.
	if !BlendWingAirfoils(ctrl, 0) {
		t.Fatalf("BlendWingAirfoils returned false")
	}
	midSpec := ctrl.Store.Snapshot().Geometry.Wings[0].Sections[1].Airfoil
	midSec, err := airfoil.FromSpec(midSpec, 65)
	if err != nil {
		t.Fatalf("FromSpec(blended mid): %v", err)
	}
	// Thickness must lie strictly between 8% (tip) and 18% (root).
	if midSec.ThicknessRatio <= 0.09 || midSec.ThicknessRatio >= 0.17 {
		t.Fatalf("blended mid thickness = %.4f, want strictly between 0.09 and 0.17", midSec.ThicknessRatio)
	}
}

func TestB1MaterialsApplyAndPropulsionModePhysKPIs(t *testing.T) {
	ctrl := newB1TestController(t)
	cat := materials.DefaultCatalog()
	ti, ok := cat.ByID("ti_6al_4v")
	if !ok {
		// Fall back to first catalog entry if ID differs
		hits := cat.Search("Ti-6Al-4V", "", 0, 0, 0)
		if len(hits) == 0 {
			t.Fatalf("expected Ti-6Al-4V in catalog")
		}
		ti = hits[0]
	}

	// Apply to Airframe with Undo support.
	origSpec := ctrl.Store.Snapshot().Structure.MaterialSpec
	if !ApplyMaterialToAirframe(ctrl, ti) {
		t.Fatalf("ApplyMaterialToAirframe failed")
	}
	if !strings.Contains(ctrl.Store.Snapshot().Structure.MaterialSpec, ti.Name) {
		t.Fatalf("MaterialSpec = %q, want to contain %q", ctrl.Store.Snapshot().Structure.MaterialSpec, ti.Name)
	}
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo ApplyMaterialToAirframe: %v", err)
	}
	if ctrl.Store.Snapshot().Structure.MaterialSpec != origSpec {
		t.Fatalf("MaterialSpec after Undo = %q, want %q", ctrl.Store.Snapshot().Structure.MaterialSpec, origSpec)
	}

	// Apply to Selected Part (Fuselage).
	ctrl.SelectedComp = 1
	target, ok := ApplyMaterialToSelectedPart(ctrl, ti)
	if !ok || target == "" {
		t.Fatalf("ApplyMaterialToSelectedPart(fuselage) = (%q, %v)", target, ok)
	}
	if ctrl.ActiveLivery == nil || ctrl.ActiveLivery.ComponentMaterials["fuselage"] != ti.ID {
		t.Fatalf("fuselage material = %q, want %q", ctrl.ActiveLivery.ComponentMaterials["fuselage"], ti.ID)
	}

	// Verify Propulsion-mode Phys KPIs hide turbine-only fields on Electric & Rocket.
	hasLabel := func(rows [][2]string, substr string) bool {
		for _, r := range rows {
			if strings.Contains(strings.ToLower(r[0]), strings.ToLower(substr)) {
				return true
			}
		}
		return false
	}

	elecHdr, elecRows := BuildPropulsionPhysicsKPIs(app.LivePropState{
		IsElectric: true, NetThrustKN: 0.08, ShaftPowerKW: 1.5, PropEff: 0.78, BatteryVoltV: 22.2, BatteryCurrA: 65, BatterySoC: 0.85,
	})
	if !strings.Contains(elecHdr, "Electric") || hasLabel(elecRows, "TSFC") || hasLabel(elecRows, "Afterburner") || !hasLabel(elecRows, "Battery") {
		t.Fatalf("Electric Phys KPIs invalid: hdr=%q rows=%v", elecHdr, elecRows)
	}

	rktHdr, rktRows := BuildPropulsionPhysicsKPIs(app.LivePropState{
		IsRocket: true, NetThrustKN: 12.0, RocketIspS: 280, RocketBurnS: 45, FuelFlowKgS: 4.3,
	})
	if !strings.Contains(rktHdr, "Rocket") || hasLabel(rktRows, "TSFC") || hasLabel(rktRows, "Afterburner") || !hasLabel(rktRows, "Specific Impulse") {
		t.Fatalf("Rocket Phys KPIs invalid: hdr=%q rows=%v", rktHdr, rktRows)
	}

	pistHdr, pistRows := BuildPropulsionPhysicsKPIs(app.LivePropState{
		IsPiston: true, NetThrustKN: 2.1, ShaftPowerKW: 134, PropEff: 0.82, FuelFlowKgS: 0.011,
	})
	if !strings.Contains(pistHdr, "Piston") || hasLabel(pistRows, "Afterburner") || !hasLabel(pistRows, "Shaft Power") {
		t.Fatalf("Piston Phys KPIs invalid: hdr=%q rows=%v", pistHdr, pistRows)
	}

	turbHdr, turbRows := BuildPropulsionPhysicsKPIs(app.LivePropState{
		NetThrustKN: 120.0, TSFCgPerKNs: 21.5, FuelFlowKgS: 1.2, ABActive: true,
	})
	if !strings.Contains(turbHdr, "Turbine") || !hasLabel(turbRows, "TSFC") || !hasLabel(turbRows, "Afterburner") {
		t.Fatalf("Turbine Phys KPIs invalid: hdr=%q rows=%v", turbHdr, turbRows)
	}
}

func TestB1UnifiedControlMixerAndPanelSmokeLayout(t *testing.T) {
	ctrl := newB1TestController(t)
	SetControlMixerWeight(ctrl, "ctrl_aileron_1", kinematics.ChannelRoll, -0.75)
	if got := GetControlMixerWeight(ctrl, "ctrl_aileron_1", kinematics.ChannelRoll); math.Abs(got-(-0.75)) > 1e-6 {
		t.Fatalf("GetControlMixerWeight = %.3f, want -0.75", got)
	}
	SetControlMixerWeight(ctrl, "ctrl_aileron_1", kinematics.ChannelRoll, 0.0)
	if got := GetControlMixerWeight(ctrl, "ctrl_aileron_1", kinematics.ChannelRoll); math.Abs(got) > 1e-6 {
		t.Fatalf("GetControlMixerWeight after clear = %.3f, want 0", got)
	}

	// Render IDEPropertyGridPanel across Aircraft Overview, Fuselage (Caps), Wing (Role + Stations),
	// Hardware (1 mm steppers), Airfoil Lab, and Physics tabs without panics or races.
	th := theme.New()
	p := NewIDEPropertyGridPanel(ctrl, nil)
	gtx := testB1Gtx(360, 900)

	// Aircraft overview (SelectedComp == 0)
	ctrl.SelectedComp = 0
	p.Layout(gtx, th)

	// Fuselage (with Nose & Tail Caps)
	ctrl.SelectedComp = 1
	p.Layout(gtx, th)

	// Wing (with PropEnum Role & Wing Stations)
	ctrl.SelectedComp = uint32(len(ctrl.Store.Snapshot().Geometry.Fuselages) + 1)
	p.Layout(gtx, th)

	// Airfoil Lab tab
	p.activeTab = 1
	p.Layout(gtx, th)

	// Physics tab
	p.activeTab = 4
	p.Layout(gtx, th)

	// Hardware inspector with 1 mm editable steppers
	ctrl.SetHardwareLayout(&hardware.HardwareLayout{
		Items: []hardware.HardwareItem{{
			ID: "hw_micro_fc", Name: "Micro FC", Category: hardware.CategoryAvionics,
			PositionCAD: math3d.Vec3{X: 0.125, Y: 0.0, Z: 0.015},
			LengthM:     0.030, WidthM: 0.030, HeightM: 0.008, DryMassKg: 0.012,
		}},
	})
	ctrl.SelectedHardwareID = "hw_micro_fc"
	p.activeTab = 0
	p.Layout(gtx, th)

	// MaterialsLibrarySection with controller bound
	var matSec MaterialsLibrarySection
	matSec.LayoutWithController(testB1Gtx(480, 640), th, ctrl)
}
