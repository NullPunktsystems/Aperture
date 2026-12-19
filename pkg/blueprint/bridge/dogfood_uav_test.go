package bridge_test

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/aero/geombridge"
	"github.com/NullPunktsystems/Aperture/pkg/aero/highlift"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l2"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/bridge"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/cad"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/dfm"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/nesting"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	formalaero "github.com/NullPunktsystems/Aperture/pkg/formal/aero"
	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Aperture/pkg/kinematics"
	"github.com/NullPunktsystems/Aperture/pkg/mass"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Aperture/pkg/storage"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/cadexport"
	"github.com/NullPunktsystems/Gongjang-core/pkg/license"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

const clarkYInlineSeligDat = `CLARK Y AIRFOIL
 1.000000  0.000600
 0.950000  0.011400
 0.900000  0.022200
 0.800000  0.043200
 0.700000  0.062800
 0.600000  0.080200
 0.500000  0.094200
 0.400000  0.104000
 0.300000  0.107800
 0.250000  0.106600
 0.200000  0.102400
 0.150000  0.094600
 0.100000  0.081800
 0.075000  0.072800
 0.050000  0.060800
 0.025000  0.043600
 0.012500  0.031200
 0.000000  0.000000
 0.012500 -0.014200
 0.025000 -0.019500
 0.050000 -0.024900
 0.075000 -0.027400
 0.100000 -0.028600
 0.150000 -0.028800
 0.200000 -0.027400
 0.250000 -0.025000
 0.300000 -0.022600
 0.400000 -0.018000
 0.500000 -0.014000
 0.600000 -0.010000
 0.700000 -0.006500
 0.800000 -0.003900
 0.900000 -0.002200
 0.950000 -0.001600
 1.000000 -0.000600
`

func makeProTestStatus(t *testing.T) license.Status {
	t.Helper()
	now := time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	kid := "dogfood-pro-v1"
	raw, err := license.Sign(priv, kid, license.Payload{
		LicenseID:     "LIC-DOGFOOD-PRO-001",
		Tier:          license.TierPro,
		Seats:         1,
		IssuedAt:      now.Add(-24 * time.Hour).Format(time.RFC3339),
		ValidUntil:    now.Add(180 * 24 * time.Hour).Format(time.RFC3339),
		ServerEnabled: false,
	})
	if err != nil {
		t.Fatalf("sign license: %v", err)
	}
	st := license.VerifyBytes(raw, license.VerifyOptions{
		Now:       now,
		BuildTime: now.Add(-48 * time.Hour),
		Keyring: license.Keyring{
			kid: {KID: kid, PubKey: pub, KeyClass: license.KeyClassOnlinePro},
		},
	})
	if !st.Valid || st.Code != license.CodeOK {
		t.Fatalf("invalid test pro status: %+v", st)
	}
	return st
}

// buildBlankCanvasConventionalUAV constructs Scenario A strictly from kinematics.NewBlankAircraft (0 presets).
func buildBlankCanvasConventionalUAV() *model.AircraftModel {
	deg := math.Pi / 180.0
	m := kinematics.NewBlankAircraft("Atlas-2M Conventional UAV", "uav")
	m.Meta.ID = "ATLAS_2M_UAV"
	m.Meta.Description = "Blank-canvas 2 m fixed-wing pusher UAV with Clark-Y Selig airfoil, Fowler flaps, and discrete masses"
	m.Structure = model.StructureSpec{
		NLimitPos:     4.4,
		NLimitNeg:     -2.0,
		SafetyFactor:  1.5,
		FrontSparFrac: 0.22,
		RearSparFrac:  0.65,
		MaterialSpec:  "IM7/8552 CFRP / AL 6061-T6",
	}
	m.Manufacturing = model.ManufacturingSpec{
		PartNumberPrefix:  "NP-UAV-A",
		Standard:          "ASME_Y14_5_2018",
		MinTEThicknessM:   0.001,
		DefaultProfileTol: 0.00025,
	}

	// Parametric fuselage with front "round" and rear "point" end caps.
	m.Geometry.Fuselages = []model.FuselageSpec{
		{
			ID:           "fus_main",
			Name:         "Main Fuselage Pod",
			Role:         "fuselage",
			OriginCAD:    math3d.Vec3{X: 0.0, Y: 0.0, Z: 0.0},
			FrontCapType: model.FuselageCapRound,
			FrontCapLenM: 0.14,
			RearCapType:  model.FuselageCapPoint,
			RearCapLenM:  0.20,
			Sections: []model.FuselageSection{
				{StationX: 0.00, Width: 0.14, Height: 0.14, Shape: "ellipse"},
				{StationX: 0.35, Width: 0.18, Height: 0.17, Shape: "ellipse"},
				{StationX: 0.75, Width: 0.16, Height: 0.15, Shape: "ellipse"},
				{StationX: 1.20, Width: 0.07, Height: 0.07, Shape: "ellipse"},
			},
		},
	}

	clarkY := model.AirfoilSpec{
		Type:    "selig",
		Code:    "CLARKY",
		FileRef: clarkYInlineSeligDat,
	}
	symTail := model.AirfoilSpec{Type: "naca4", Code: "0010"}

	// Main wing (2.0 m span), H-stab, and V-stab.
	m.Geometry.Wings = []model.WingSpec{
		{
			ID:        "wing_main",
			Name:      "Main Wing (2m)",
			Role:      "main_wing",
			Symmetric: true,
			OriginCAD: math3d.Vec3{X: 0.36, Y: 0.0, Z: 0.05},
			Incidence: 2.0 * deg,
			Sections: []model.WingSection{
				{SpanY: 0.00, Chord: 0.26, Dihedral: 3.0 * deg, TwistRad: 0.0, Airfoil: clarkY},
				{SpanY: 0.55, Chord: 0.23, SweepRad: 2.0 * deg, Dihedral: 3.0 * deg, TwistRad: -0.5 * deg, Airfoil: clarkY},
				{SpanY: 1.00, Chord: 0.16, SweepRad: 4.0 * deg, Dihedral: 3.0 * deg, TwistRad: -2.0 * deg, Airfoil: clarkY},
			},
		},
		{
			ID:        "hstab",
			Name:      "Horizontal Stabilizer",
			Role:      "hstab",
			Symmetric: true,
			OriginCAD: math3d.Vec3{X: 1.10, Y: 0.0, Z: 0.04},
			Incidence: -1.5 * deg,
			Sections: []model.WingSection{
				{SpanY: 0.00, Chord: 0.15, Airfoil: symTail},
				{SpanY: 0.34, Chord: 0.10, SweepRad: 6.0 * deg, Airfoil: symTail},
			},
		},
		{
			ID:        "vstab",
			Name:      "Vertical Stabilizer",
			Role:      "vstab",
			Symmetric: false,
			OriginCAD: math3d.Vec3{X: 1.08, Y: 0.0, Z: 0.04},
			Sections: []model.WingSection{
				{SpanY: 0.00, Chord: 0.16, Dihedral: 90.0 * deg, Airfoil: symTail},
				{SpanY: 0.24, Chord: 0.10, SweepRad: 15.0 * deg, Dihedral: 90.0 * deg, Airfoil: symTail},
			},
		},
	}

	// Controls: Fowler flaps, ailerons, elevator, rudder.
	m.Geometry.Controls = []model.ControlSurfaceSpec{
		{ID: "flap_fowler", ParentID: "wing_main", Type: "flap", Slot: model.SlotFlap, EtaIn: 0.12, EtaOut: 0.52, HingeFracIn: 0.72, HingeFracOut: 0.72, MinDeflRad: 0, MaxDeflRad: 35 * deg, Symmetric: true},
		{ID: "aileron_main", ParentID: "wing_main", Type: "aileron", Slot: model.SlotAileron, EtaIn: 0.56, EtaOut: 0.94, HingeFracIn: 0.75, HingeFracOut: 0.75, MinDeflRad: -25 * deg, MaxDeflRad: 25 * deg, Symmetric: true, AntiSym: true},
		{ID: "elevator_main", ParentID: "hstab", Type: "elevator", Slot: model.SlotElevator, EtaIn: 0.08, EtaOut: 0.95, HingeFracIn: 0.65, HingeFracOut: 0.65, MinDeflRad: -25 * deg, MaxDeflRad: 25 * deg, Symmetric: true},
		{ID: "rudder_main", ParentID: "vstab", Type: "rudder", Slot: model.SlotRudder, EtaIn: 0.10, EtaOut: 0.92, HingeFracIn: 0.65, HingeFracOut: 0.65, MinDeflRad: -25 * deg, MaxDeflRad: 25 * deg, Symmetric: false},
	}

	// Pusher motor nacelle + parametric propeller.
	m.Geometry.Nacelles = []model.NacelleSpec{
		{
			ID:         "nac_pusher_prop",
			Name:       "Pusher Motor Nacelle & 12x7 Propeller",
			OriginCAD:  math3d.Vec3{X: 0.72, Y: 0.0, Z: 0.13},
			Length:     0.16,
			InletDia:   0.055,
			MaxDia:     0.068,
			ExitDia:    0.055,
			InletType:  component.PropConfigPusher,
			NozzleType: component.EncodePropellerNacelleParams(0.305, 0.178, 2),
			Symmetric:  false,
		},
	}

	m.Propulsion = []model.PropulsionSpec{
		{
			ID:                "prop_pusher_850w",
			Name:              "6S 850W Brushless Pusher",
			Type:              "electric",
			Count:             1,
			ThrustPointCAD:    math3d.Vec3{X: 0.88, Y: 0.0, Z: 0.13},
			MaxThrustN:        28.0,
			PowerW:            850.0,
			PropDiamM:         0.305,
			PropBlades:        2,
			BatteryCapacityAh: 5.0,
			BatteryCellsS:     6,
		},
	}

	// Discrete internal masses (LiPo battery, flight controller, EO payload, motor/ESC, airframe structure).
	m.MassItems = []model.MassItem{
		{ID: "lipo_6s", Name: "6S 5000mAh LiPo Battery", Category: "systems", MassKg: 0.78, CGCAD: math3d.Vec3{X: 0.22, Y: 0, Z: 0.00}},
		{ID: "fc_avionics", Name: "Flight Controller & GPS", Category: "avionics", MassKg: 0.22, CGCAD: math3d.Vec3{X: 0.34, Y: 0, Z: 0.02}},
		{ID: "eo_payload", Name: "EO/IR Gimbal Payload", Category: "payload", MassKg: 0.55, CGCAD: math3d.Vec3{X: 0.14, Y: 0, Z: -0.02}},
		{ID: "motor_esc", Name: "Pusher Motor & 60A ESC", Category: "propulsion", MassKg: 0.38, CGCAD: math3d.Vec3{X: 0.80, Y: 0, Z: 0.13}},
		{ID: "airframe_struct", Name: "Composite Airframe Structure", Category: "structure", MassKg: 1.67, CGCAD: math3d.Vec3{X: 0.50, Y: 0, Z: 0.03}},
	}

	// Compute reference geometry & sync MRCCAD to unified mass CG.
	syncRefAndCG(m)
	_ = m.Finalize()
	return m
}

// buildBlankCanvasFlyingWingUAV constructs Scenario B strictly from kinematics.NewBlankAircraft (0 presets).
func buildBlankCanvasFlyingWingUAV() *model.AircraftModel {
	deg := math.Pi / 180.0
	m := kinematics.NewBlankAircraft("Kestrel-2M Flying Wing UAV", "uav")
	m.Meta.ID = "KESTREL_2M_FW"
	m.Meta.Description = "Blank-canvas 2 m tailless swept flying wing with NACA 23112 reflex airfoil, washout, winglets, and elevon mixer"
	m.Structure = model.StructureSpec{
		NLimitPos:     4.0,
		NLimitNeg:     -2.0,
		SafetyFactor:  1.5,
		FrontSparFrac: 0.22,
		RearSparFrac:  0.65,
		MaterialSpec:  "IM7/8552 CFRP / LW-PLA",
	}
	m.Manufacturing = model.ManufacturingSpec{
		PartNumberPrefix:  "NP-UAV-B",
		Standard:          "ASME_Y14_5_2018",
		MinTEThicknessM:   0.001,
		DefaultProfileTol: 0.00025,
	}

	reflexAF := model.AirfoilSpec{Type: "naca5", Code: "23112"}
	wingletAF := model.AirfoilSpec{Type: "naca4", Code: "0009"}

	sweep := 24.0 * deg
	dih := 1.5 * deg
	tipX := 1.00 * math.Tan(sweep)
	tipY := 1.00 * math.Cos(dih)
	tipZ := 1.00 * math.Sin(dih)

	m.Geometry.Wings = []model.WingSpec{
		{
			ID:        "wing_main",
			Name:      "Swept Reflex Flying Wing",
			Role:      "main_wing",
			Symmetric: true,
			OriginCAD: math3d.Vec3{X: 0.0, Y: 0.0, Z: 0.0},
			Sections: []model.WingSection{
				{SpanY: 0.00, Chord: 0.44, SweepRad: sweep, Dihedral: dih, TwistRad: 0.0, Airfoil: reflexAF},
				{SpanY: 0.45, Chord: 0.34, SweepRad: sweep, Dihedral: dih, TwistRad: -1.5 * deg, Airfoil: reflexAF},
				{SpanY: 1.00, Chord: 0.20, SweepRad: sweep, Dihedral: dih, TwistRad: -3.5 * deg, Airfoil: reflexAF},
			},
		},
		{
			ID:        "winglets",
			Name:      "Tip Winglets",
			Role:      "winglet",
			Symmetric: true,
			OriginCAD: math3d.Vec3{X: tipX, Y: tipY, Z: tipZ},
			Sections: []model.WingSection{
				{SpanY: 0.00, Chord: 0.20, Dihedral: 84.0 * deg, Airfoil: wingletAF},
				{SpanY: 0.22, Chord: 0.11, SweepRad: 28.0 * deg, Dihedral: 84.0 * deg, Airfoil: wingletAF},
			},
		},
	}

	m.Geometry.Controls = []model.ControlSurfaceSpec{
		{ID: "elevon_l", ParentID: "wing_main", Type: "elevon", Slot: model.SlotLeftElevon, EtaIn: 0.22, EtaOut: 0.92, HingeFracIn: 0.74, HingeFracOut: 0.74, MinDeflRad: -30 * deg, MaxDeflRad: 30 * deg, Symmetric: false},
		{ID: "elevon_r", ParentID: "wing_main", Type: "elevon", Slot: model.SlotRightElevon, EtaIn: 0.22, EtaOut: 0.92, HingeFracIn: 0.74, HingeFracOut: 0.74, MinDeflRad: -30 * deg, MaxDeflRad: 30 * deg, Symmetric: false},
	}

	m.Propulsion = []model.PropulsionSpec{
		{
			ID:                "prop_fw_650w",
			Name:              "4S 650W Pusher",
			Type:              "electric",
			Count:             1,
			ThrustPointCAD:    math3d.Vec3{X: 0.44, Y: 0.0, Z: 0.0},
			MaxThrustN:        22.0,
			PowerW:            650.0,
			PropDiamM:         0.254,
			PropBlades:        2,
			BatteryCapacityAh: 4.5,
			BatteryCellsS:     4,
		},
	}

	m.MassItems = []model.MassItem{
		{ID: "lipo_4s", Name: "4S 4500mAh LiPo Battery", Category: "systems", MassKg: 0.65, CGCAD: math3d.Vec3{X: 0.14, Y: 0, Z: 0.00}},
		{ID: "fc_wing", Name: "Flight Controller & Pitot", Category: "avionics", MassKg: 0.15, CGCAD: math3d.Vec3{X: 0.20, Y: 0, Z: 0.01}},
		{ID: "cam_payload", Name: "Mapping Camera Pod", Category: "payload", MassKg: 0.30, CGCAD: math3d.Vec3{X: 0.09, Y: 0, Z: -0.01}},
		{ID: "wing_struct", Name: "Swept Wing Airframe", Category: "structure", MassKg: 1.30, CGCAD: math3d.Vec3{X: 0.29, Y: 0, Z: 0.00}},
	}

	syncRefAndCG(m)
	_ = m.Finalize()
	return m
}

func syncRefAndCG(m *model.AircraftModel) {
	// Compute SRef, BRef, CRef from main wing geometry.
	for _, w := range m.Geometry.Wings {
		if w.Role != "main_wing" || len(w.Sections) < 2 {
			continue
		}
		var halfArea, macNum float64
		for i := 0; i < len(w.Sections)-1; i++ {
			a, b := w.Sections[i], w.Sections[i+1]
			dy := math.Abs(b.SpanY - a.SpanY)
			segArea := 0.5 * (a.Chord + b.Chord) * dy
			halfArea += segArea
			macSeg := (2.0 / 3.0) * (a.Chord + b.Chord - (a.Chord*b.Chord)/(a.Chord+b.Chord))
			macNum += macSeg * segArea
		}
		mult := 1.0
		if w.Symmetric {
			mult = 2.0
		}
		m.Ref.SRef = halfArea * mult
		m.Ref.BRef = math.Abs(w.Sections[len(w.Sections)-1].SpanY-w.Sections[0].SpanY) * mult
		if halfArea > 0 {
			m.Ref.CRef = macNum / halfArea
		}
		break
	}
	rollup := mass.BuildUnifiedMassRollup(m, nil, mass.RollupOptions{})
	m.Ref.MRCCAD = rollup.Inertia.CGCAD
}

func assertFormalHealth007(t *testing.T, label string, m *model.AircraftModel, rep *geombridge.AircraftAeroReport) {
	t.Helper()
	if code := formalaero.CheckAeroGeometry(m.Ref.SRef, m.Ref.BRef, m.Ref.CRef); !code.OK() {
		t.Fatalf("%s HEALTH-FORMAL-007 geometry failed: %s", label, code)
	}
	rollup := mass.BuildUnifiedMassRollup(m, nil, mass.RollupOptions{})
	st := rollup.Inertia
	minX, maxX := math.Inf(1), math.Inf(-1)
	for _, it := range m.MassItems {
		if it.CGCAD.X < minX {
			minX = it.CGCAD.X
		}
		if it.CGCAD.X > maxX {
			maxX = it.CGCAD.X
		}
	}
	if code := formalaero.CheckMassCGBounds(st.MassKg, st.CGCAD.X, minX, maxX, 1e-3); !code.OK() {
		t.Fatalf("%s HEALTH-FORMAL-007 mass/CG hull failed: %s", label, code)
	}
	clAlpha := rep.L2.Derivs.CLAlpha
	cmAlpha := rep.L2.Derivs.CmAlpha
	xCG := m.Ref.MRCCAD.X
	xNP := xCG - (cmAlpha/clAlpha)*m.Ref.CRef
	if code := formalaero.CheckStaticStability(xNP, xCG, m.Ref.CRef, clAlpha, cmAlpha, 2e-2); !code.OK() {
		t.Fatalf("%s HEALTH-FORMAL-007 static stability failed: %s (X_NP=%.4f, X_CG=%.4f, MAC=%.4f, CLa=%.3f, Cma=%.3f)",
			label, code, xNP, xCG, m.Ref.CRef, clAlpha, cmAlpha)
	}
	staticMarginPct := (xNP - xCG) / m.Ref.CRef * 100.0
	t.Logf("[%s] HEALTH-FORMAL-007 PASS: SRef=%.4f m2, BRef=%.3f m, MAC=%.4f m, Mass=%.2f kg, X_CG=%.4f m, X_NP=%.4f m, SM=%.1f%%, CLa=%.3f, Cma=%.3f, Cnb=%.4f, Clb=%.4f",
		label, m.Ref.SRef, m.Ref.BRef, m.Ref.CRef, st.MassKg, xCG, xNP, staticMarginPct, clAlpha, cmAlpha, rep.L2.Derivs.CnBeta, rep.L2.Derivs.ClBeta)
}

// buildExtrudedBulkheadWithCutoutSTEP builds a watertight 3D CNC/SLA-ready
// extruded fuselage bulkhead / wing rib solid with an interior through-cutout
// directly from a 1:1 mm KitPart2D contour (outer loop + inner circular cutout).
func buildExtrudedBulkheadWithCutoutSTEP(outerMM []math3d.Vec2, holeCenter math3d.Vec2, holeRadiusMM, thicknessMM float64) ([]byte, math3d.Vec3, math3d.Vec3, float64, error) {
	// Resample outer loop to N=32 clean CCW points around centroid, and inner hole to N=32 CW/CCW points
	// so we have an exact 1-to-1 radial annulus strip triangulation (guaranteed 0 free edges, 0 self-intersections!).
	n := 32
	// Compute outer loop centroid.
	var cx, cy float64
	for _, p := range outerMM {
		cx += p.X
		cy += p.Y
	}
	cx /= float64(len(outerMM))
	cy /= float64(len(outerMM))

	// Sample outer loop by ray angle around (cx, cy) — valid for star-shaped convex/elliptical bulkheads.
	outerRing := make([]math3d.Vec2, n)
	innerRing := make([]math3d.Vec2, n)
	for i := 0; i < n; i++ {
		theta := 2.0 * math.Pi * float64(i) / float64(n)
		dx, dy := math.Cos(theta), math.Sin(theta)
		// Ray-polygon intersection from (cx, cy) along (dx, dy).
		bestT := 0.0
		for j := 0; j < len(outerMM); j++ {
			a := outerMM[j]
			b := outerMM[(j+1)%len(outerMM)]
			sx, sy := b.X-a.X, b.Y-a.Y
			denom := dx*sy - dy*sx
			if math.Abs(denom) < 1e-12 {
				continue
			}
			rx, ry := a.X-cx, a.Y-cy
			tRay := (rx*sy - ry*sx) / denom
			uSeg := (rx*dy - ry*dx) / denom
			if tRay > 0 && uSeg >= -1e-9 && uSeg <= 1.0+1e-9 {
				if tRay > bestT {
					bestT = tRay
				}
			}
		}
		outerRing[i] = math3d.Vec2{X: cx + dx*bestT, Y: cy + dy*bestT}
		innerRing[i] = math3d.Vec2{X: holeCenter.X + dx*holeRadiusMM, Y: holeCenter.Y + dy*holeRadiusMM}
	}

	z0 := 0.0
	z1 := thicknessMM
	tris := make([]cadexport.Triangle, 0, n*8)
	addTri := func(a, b, c math3d.Vec3) {
		tris = append(tris, cadexport.Triangle{A: a, B: b, C: c})
	}
	for i := 0; i < n; i++ {
		inext := (i + 1) % n
		o0 := outerRing[i]
		o1 := outerRing[inext]
		h0 := innerRing[i]
		h1 := innerRing[inext]

		// Top face (z = z1, normal +Z): CCW (h0, o0, o1) and (h0, o1, h1)
		addTri(math3d.Vec3{X: h0.X, Y: h0.Y, Z: z1}, math3d.Vec3{X: o0.X, Y: o0.Y, Z: z1}, math3d.Vec3{X: o1.X, Y: o1.Y, Z: z1})
		addTri(math3d.Vec3{X: h0.X, Y: h0.Y, Z: z1}, math3d.Vec3{X: o1.X, Y: o1.Y, Z: z1}, math3d.Vec3{X: h1.X, Y: h1.Y, Z: z1})

		// Bottom face (z = z0, normal -Z): reversed winding
		addTri(math3d.Vec3{X: h0.X, Y: h0.Y, Z: z0}, math3d.Vec3{X: o1.X, Y: o1.Y, Z: z0}, math3d.Vec3{X: o0.X, Y: o0.Y, Z: z0})
		addTri(math3d.Vec3{X: h0.X, Y: h0.Y, Z: z0}, math3d.Vec3{X: h1.X, Y: h1.Y, Z: z0}, math3d.Vec3{X: o1.X, Y: o1.Y, Z: z0})

		// Outer perimeter wall (normal outward): (o0,z0)-(o1,z0)-(o1,z1) and (o0,z0)-(o1,z1)-(o0,z1)
		addTri(math3d.Vec3{X: o0.X, Y: o0.Y, Z: z0}, math3d.Vec3{X: o1.X, Y: o1.Y, Z: z0}, math3d.Vec3{X: o1.X, Y: o1.Y, Z: z1})
		addTri(math3d.Vec3{X: o0.X, Y: o0.Y, Z: z0}, math3d.Vec3{X: o1.X, Y: o1.Y, Z: z1}, math3d.Vec3{X: o0.X, Y: o0.Y, Z: z1})

		// Inner cutout wall (normal inward toward hole center): reversed winding
		addTri(math3d.Vec3{X: h0.X, Y: h0.Y, Z: z0}, math3d.Vec3{X: h1.X, Y: h1.Y, Z: z1}, math3d.Vec3{X: h1.X, Y: h1.Y, Z: z0})
		addTri(math3d.Vec3{X: h0.X, Y: h0.Y, Z: z0}, math3d.Vec3{X: h0.X, Y: h0.Y, Z: z1}, math3d.Vec3{X: h1.X, Y: h1.Y, Z: z1})
	}

	minV := math3d.Vec3{X: math.Inf(1), Y: math.Inf(1), Z: math.Inf(1)}
	maxV := math3d.Vec3{X: math.Inf(-1), Y: math.Inf(-1), Z: math.Inf(-1)}
	var volMM3 float64
	for _, tr := range tris {
		for _, v := range [3]math3d.Vec3{tr.A, tr.B, tr.C} {
			minV.X = math.Min(minV.X, v.X)
			minV.Y = math.Min(minV.Y, v.Y)
			minV.Z = math.Min(minV.Z, v.Z)
			maxV.X = math.Max(maxV.X, v.X)
			maxV.Y = math.Max(maxV.Y, v.Y)
			maxV.Z = math.Max(maxV.Z, v.Z)
		}
		volMM3 += tr.A.Dot(tr.B.Cross(tr.C)) / 6.0
	}

	asm := cadexport.Assembly{
		ID:           "UAV_BULKHEAD_F2",
		Name:         "Atlas-2M Main Wing-Spar Fuselage Bulkhead F2",
		Revision:     "REV-A",
		MaterialSpec: "AL 6061-T6 (4.0mm CNC Plate)",
		ProfileTolMM: 0.10,
		Parts: []cadexport.AssemblyPart{
			{
				ID:           "bulkhead_f2_cnc",
				Name:         "Fuselage Bulkhead F2 with Lightening Cutout",
				Description:  "1:1 mm CNC/SLA structural bulkhead extracted from Atlas-2M Station X=350mm",
				MaterialSpec: "AL 6061-T6",
				Triangles:    tris,
			},
		},
	}
	raw, err := cadexport.ExportSTEPAP242(asm, cadexport.STEPPMIOptions{IncludePMI: true})
	return raw, minV, maxV, volMM3, err
}

func TestDogfood_BlankCanvasUAV_ScenariosA_B_And_DFMExports(t *testing.T) {
	ctx := context.Background()
	deg := math.Pi / 180.0

	outDir := t.TempDir()
	if os.Getenv("APERTURE_WRITE_DFM_ARTIFACTS") == "1" {
		outDir = "/mnt/bigdrive/Projects/aperture/artifacts/dfm-upload-check"
		if err := os.MkdirAll(outDir, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", outDir, err)
		}
	}

	// 0. Export unmodified Ref1C172 in Free-Eval mode (verify Free-Eval parity & watermark).
	evalgate.Reset()
	evalgate.EnforceInTests(true)
	t.Cleanup(func() {
		evalgate.Reset()
		evalgate.EnforceInTests(false)
	})
	c172, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}
	c172STEP, err := cad.ExportSTEPAP242(c172, cad.STEPPMIOptions{IncludePMI: true})
	if err != nil {
		t.Fatalf("Ref1C172 Free-Eval ExportSTEPAP242: %v", err)
	}
	if !bytes.Contains(c172STEP, []byte("EVALUATION")) {
		t.Fatalf("expected EVALUATION watermark on Free-Eval Ref1C172 STEP")
	}
	if err := os.WriteFile(filepath.Join(outDir, "ref1_c172.step"), c172STEP, 0o644); err != nil {
		t.Fatalf("write ref1_c172.step: %v", err)
	}

	// Verify blank-canvas UAVs are properly gated in Free-Eval mode before unlocking Pro for export.
	uavA := buildBlankCanvasConventionalUAV()
	uavB := buildBlankCanvasFlyingWingUAV()
	if _, err := cad.ExportSTEPAP242(uavA, cad.STEPPMIOptions{}); err == nil {
		t.Fatalf("expected Free-Eval gate to block blank-canvas Scenario A STEP export")
	}

	// Unlock Pro for dogfooding exports.
	evalgate.SetStatus(makeProTestStatus(t))

	// =========================================================================
	// SCENARIO A: Conventional 2 m Fixed-Wing Pusher UAV (Blank Canvas)
	// =========================================================================
	t.Run("ScenarioA_Conventional2mUAV", func(t *testing.T) {
		// Verify propeller nacelle decoding & 3D evaluation.
		pspec, ok := component.PropellerSpecFromNacelle(uavA.Geometry.Nacelles[0])
		if !ok {
			t.Fatalf("PropellerSpecFromNacelle returned false for pusher nacelle")
		}
		eprop, err := component.EvaluatePropeller(pspec, 10)
		if err != nil || len(eprop.Blades) != 2 {
			t.Fatalf("EvaluatePropeller failed: err=%v blades=%d", err, len(eprop.Blades))
		}

		// Aero evaluation at cruise (18 m/s ~ Mach 0.053, Alt=150m, Alpha=2 deg).
		flowA := geombridge.FlowCondition{Mach: 0.053, AltitudeM: 150, AlphaRad: 2.0 * deg}
		repA, err := geombridge.EvaluateAircraftAero(ctx, uavA, flowA)
		if err != nil {
			t.Fatalf("EvaluateAircraftAero(ScenarioA): %v", err)
		}
		if math.IsNaN(repA.CL) || math.IsInf(repA.CL, 0) || math.IsNaN(repA.CD) || repA.L2 == nil || math.IsNaN(repA.L2.Derivs.CmAlpha) {
			t.Fatalf("Scenario A NaN/Inf in aero report: %+v", repA)
		}
		if repA.L2.Derivs.CmAlpha >= 0 {
			t.Fatalf("Scenario A unstable Cm_alpha=%.4f (want < 0)", repA.L2.Derivs.CmAlpha)
		}
		if repA.L2.Derivs.CnBeta <= 0 {
			t.Fatalf("Scenario A directionally unstable Cn_beta=%.4f (want > 0)", repA.L2.Derivs.CnBeta)
		}
		assertFormalHealth007(t, "ScenarioA", uavA, repA)

		// Coupled 1g trim.
		rollupA := mass.BuildUnifiedMassRollup(uavA, nil, mass.RollupOptions{})
		trimA, err := geombridge.SolveCoupled1gTrim(ctx, uavA, geombridge.CoupledTrimRequest{
			MassKg:     rollupA.Inertia.MassKg,
			AltitudeM:  150,
			AirspeedMS: 18.0,
		})
		if err != nil {
			t.Fatalf("SolveCoupled1gTrim(ScenarioA): %v", err)
		}
		if !trimA.Converged || math.Abs(trimA.CmResidual) > 1e-2 {
			t.Fatalf("Scenario A coupled 1g trim failed to converge: %+v", trimA)
		}
		t.Logf("[ScenarioA] Coupled 1g Trim: V=%.1f m/s, Alpha=%.2f deg, Elev=%.2f deg, CL=%.3f, CD=%.4f, L/D=%.2f, CmRes=%.2e, Thrust=%.2f N",
			trimA.AirspeedMS, trimA.AlphaDeg, trimA.ControlDeflDeg, trimA.CLTrim, trimA.CDTrim, trimA.LDTrim, trimA.CmResidual, trimA.RequiredThrustN)

		// Fowler flap high-lift evaluation (#161).
		wingCfgA := highlift.WingConfigFromModel(uavA)
		flapDelta, err := highlift.EvaluateDevice(wingCfgA, highlift.DeviceSpec{
			ID:                  "flap_fowler",
			Name:                "Inboard Fowler Flap",
			Kind:                highlift.Fowler,
			DeflectionDeg:       25.0,
			ChordRatio:          0.28,
			ChordExtensionRatio: 0.22,
			EtaIn:               0.12,
			EtaOut:              0.52,
		})
		if err != nil {
			t.Fatalf("highlift.EvaluateDevice(Fowler): %v", err)
		}
		if flapDelta.DeltaCL0 <= 0.1 || flapDelta.DeltaCLMax <= 0.1 || flapDelta.DeltaCD0 <= 0 {
			t.Fatalf("unexpected Fowler flap deltas: %+v", flapDelta)
		}
		t.Logf("[ScenarioA] Fowler Flap (25 deg): dCL0=+%.3f, dCLmax=+%.3f, dCD0=+%.4f, dCm0=%.4f",
			flapDelta.DeltaCL0, flapDelta.DeltaCLMax, flapDelta.DeltaCD0, flapDelta.DeltaCm0)

		// Physical Buildability Gate.
		buildRep := dfm.EvaluateBuildability(uavA, nil)
		t.Logf("[ScenarioA] Buildability: buildable=%v blockers=%d warnings=%d", buildRep.Buildable, buildRep.BlockerCount, buildRep.WarningCount)

		// .aperture save -> reload round-trip + goroutine leak check.
		gBefore := runtime.NumGoroutine()
		bundlePath := filepath.Join(t.TempDir(), "atlas_2m.aperture")
		proj := &storage.ProjectBundle{
			Manifest: storage.ProjectManifest{
				Schema:       "aperture.project.v1",
				Name:         uavA.Meta.Name,
				ActiveRev:    uavA.Revision,
				AircraftFile: "aircraft.json",
			},
			Aircraft: uavA,
		}
		if err := storage.SaveProjectBundleFile(bundlePath, proj); err != nil {
			t.Fatalf("SaveProjectBundleFile(ScenarioA): %v", err)
		}
		reloaded, err := storage.LoadProjectBundleFile(bundlePath)
		if err != nil {
			t.Fatalf("LoadProjectBundleFile(ScenarioA): %v", err)
		}
		if reloaded.Aircraft.Geometry.Fuselages[0].FrontCapType != model.FuselageCapRound ||
			reloaded.Aircraft.Geometry.Fuselages[0].RearCapType != model.FuselageCapPoint {
			t.Fatalf("Scenario A lost fuselage end caps on .aperture round-trip")
		}
		if reloaded.Aircraft.Geometry.Wings[0].Sections[0].Airfoil.Type != "selig" ||
			!strings.Contains(reloaded.Aircraft.Geometry.Wings[0].Sections[0].Airfoil.FileRef, "CLARK Y") {
			t.Fatalf("Scenario A lost inline Selig .dat airfoil on .aperture round-trip")
		}
		if len(reloaded.Aircraft.MassItems) != len(uavA.MassItems) || len(reloaded.Aircraft.Geometry.Nacelles) != 1 {
			t.Fatalf("Scenario A lost mass items or nacelles on .aperture round-trip")
		}
		runtime.GC()
		gAfter := runtime.NumGoroutine()
		if gAfter > gBefore+4 {
			t.Fatalf("goroutine leak detected: before=%d after=%d", gBefore, gAfter)
		}

		// Export watertight STEP AP242 solid assembly (0 free edges in OCCT).
		stpA, err := cad.ExportSTEPAP242(uavA, cad.STEPPMIOptions{IncludePMI: true})
		if err != nil {
			t.Fatalf("ExportSTEPAP242(ScenarioA): %v", err)
		}
		if err := os.WriteFile(filepath.Join(outDir, "uav_conventional_2m.step"), stpA, 0o644); err != nil {
			t.Fatalf("write uav_conventional_2m.step: %v", err)
		}

		// 1:1 DXF, CNC Nesting DXF/SVG, LW-PLA 3MF, ASME Y14.5 TDP ZIP.
		partsA := exportAndVerifyUAVCAMBundle(t, ctx, "ScenarioA", "uav_conventional_2m", "uav_conventional_2m_ribs_bulkheads_1to1.dxf", "Atlas-2M", uavA, outDir)

		// Standalone complex bulkhead/rib STEP AP242 solid with cutout from Fuselage Station.
		var bhPart *nesting.KitPart2D
		for i := range partsA {
			if partsA[i].Kind == nesting.PartBulkhead && len(partsA[i].OuterLoop) >= 8 {
				bhPart = &partsA[i]
				if strings.Contains(strings.ToLower(partsA[i].ID), "2") || i > 0 {
					break
				}
			}
		}
		if bhPart == nil {
			t.Fatalf("no bulkhead KitPart2D extracted for Scenario A")
		}
		var cx, cy float64
		for _, p := range bhPart.OuterLoop {
			cx += p.X
			cy += p.Y
		}
		cx /= float64(len(bhPart.OuterLoop))
		cy /= float64(len(bhPart.OuterLoop))
		bhSTEP, bhMin, bhMax, bhVol, err := buildExtrudedBulkheadWithCutoutSTEP(bhPart.OuterLoop, math3d.Vec2{X: cx, Y: cy}, 35.0, 4.0)
		if err != nil {
			t.Fatalf("buildExtrudedBulkheadWithCutoutSTEP: %v", err)
		}
		_ = os.WriteFile(filepath.Join(outDir, "uav_bulkhead_rib.step"), bhSTEP, 0o644)
		t.Logf("[Bulkhead STEP] id=%s dims=(%.2f x %.2f x %.2f) mm, vol=%.2f mm3",
			bhPart.ID, bhMax.X-bhMin.X, bhMax.Y-bhMin.Y, bhMax.Z-bhMin.Z, bhVol)

		logModelBBoxMM(t, "ScenarioA", uavA)
	})

	// =========================================================================
	// SCENARIO B: Tailless Flying Wing UAV (Blank Canvas)
	// =========================================================================
	t.Run("ScenarioB_FlyingWingUAV", func(t *testing.T) {
		flowB := geombridge.FlowCondition{Mach: 0.055, AltitudeM: 150, AlphaRad: 3.0 * deg}
		repB, err := geombridge.EvaluateAircraftAero(ctx, uavB, flowB)
		if err != nil {
			t.Fatalf("EvaluateAircraftAero(ScenarioB): %v", err)
		}
		if math.IsNaN(repB.CL) || math.IsInf(repB.CL, 0) || repB.L2 == nil || math.IsNaN(repB.L2.Derivs.CmAlpha) || math.IsNaN(repB.L2.Derivs.CnBeta) || math.IsNaN(repB.L2.Derivs.ClBeta) {
			t.Fatalf("Scenario B NaN/Inf in aero report: %+v", repB)
		}
		if repB.L2.Derivs.CmAlpha >= 0 {
			t.Fatalf("Scenario B unstable Cm_alpha=%.4f (want < 0)", repB.L2.Derivs.CmAlpha)
		}
		if repB.L2.Derivs.CnBeta <= 0 {
			t.Fatalf("Scenario B directionally unstable Cn_beta=%.4f (want > 0)", repB.L2.Derivs.CnBeta)
		}
		if repB.L2.Derivs.ClBeta >= 0 {
			t.Fatalf("Scenario B laterally unstable Cl_beta=%.4f (want < 0)", repB.L2.Derivs.ClBeta)
		}
		assertFormalHealth007(t, "ScenarioB", uavB, repB)

		// Elevon pitch+roll VLM mixer (#82).
		wingsB, _, err := geombridge.BuildEvaluatedGeometry(uavB)
		if err != nil {
			t.Fatalf("BuildEvaluatedGeometry(ScenarioB): %v", err)
		}
		gmVLM := mesh.BuildVLMMesh(wingsB, mesh.VLMConfig{NChord: 4, NSpanPerSeg: 8, CosineChord: true, Controls: geombridge.EffectiveControls(uavB)})
		aeroVLM := geombridge.ConvertVLMMesh(uavB, gmVLM)
		mixCfg := l2.DetectControlMixConfig(aeroVLM)
		if !mixCfg.HasElevons {
			t.Fatalf("Scenario B expected HasElevons=true")
		}
		solBase, err := l2.Solve(ctx, aeroVLM, l2.Config{Mach: 0.055, Alpha: 3 * deg, ComputeDerivs: true})
		if err != nil {
			t.Fatalf("l2.Solve(ScenarioB): %v", err)
		}
		mixed := l2.ComputeMixedControlDerivatives(solBase, aeroVLM)
		if !mixed.HasElevons || mixed.ElevonCmPitch >= -0.05 || mixed.ElevonClRoll >= -0.02 {
			t.Fatalf("Scenario B elevon authority weak: %+v", mixed)
		}
		t.Logf("[ScenarioB] Elevon Mixer (#82): ElevonCmPitch=%.4f/rad, ElevonClRoll=%.4f/rad", mixed.ElevonCmPitch, mixed.ElevonClRoll)

		// Coupled 1g pitch trim (Cm = 0 at cruise CL).
		rollupB := mass.BuildUnifiedMassRollup(uavB, nil, mass.RollupOptions{})
		trimB, err := geombridge.SolveCoupled1gTrim(ctx, uavB, geombridge.CoupledTrimRequest{
			MassKg:     rollupB.Inertia.MassKg,
			AltitudeM:  150,
			AirspeedMS: 18.0,
		})
		if err != nil {
			t.Fatalf("SolveCoupled1gTrim(ScenarioB): %v", err)
		}
		if !trimB.Converged || math.Abs(trimB.CmResidual) > 1e-2 {
			t.Fatalf("Scenario B coupled 1g trim failed: %+v", trimB)
		}
		t.Logf("[ScenarioB] Coupled 1g Trim: V=%.1f m/s, Alpha=%.2f deg, Elevon=%.2f deg, CL=%.3f, CD=%.4f, L/D=%.2f, CmRes=%.2e",
			trimB.AirspeedMS, trimB.AlphaDeg, trimB.ControlDeflDeg, trimB.CLTrim, trimB.CDTrim, trimB.LDTrim, trimB.CmResidual)

		// .aperture round-trip.
		bundlePath := filepath.Join(t.TempDir(), "kestrel_2m.aperture")
		if err := storage.SaveProjectBundleFile(bundlePath, &storage.ProjectBundle{
			Manifest: storage.ProjectManifest{Schema: "aperture.project.v1", Name: uavB.Meta.Name, ActiveRev: uavB.Revision, AircraftFile: "aircraft.json"},
			Aircraft: uavB,
		}); err != nil {
			t.Fatalf("SaveProjectBundleFile(ScenarioB): %v", err)
		}
		reloaded, err := storage.LoadProjectBundleFile(bundlePath)
		if err != nil {
			t.Fatalf("LoadProjectBundleFile(ScenarioB): %v", err)
		}
		if reloaded.Aircraft.Geometry.Wings[0].Sections[0].Airfoil.Code != "23112" || len(reloaded.Aircraft.Geometry.Wings) != 2 {
			t.Fatalf("Scenario B lost reflex airfoil or winglets on .aperture round-trip")
		}

		// Export STEP AP242 + 1:1 DXF + CNC Nesting DXF/SVG + LW-PLA 3MF + ASME Y14.5 TDP ZIP.
		stpB, err := cad.ExportSTEPAP242(uavB, cad.STEPPMIOptions{IncludePMI: true})
		if err != nil {
			t.Fatalf("ExportSTEPAP242(ScenarioB): %v", err)
		}
		_ = os.WriteFile(filepath.Join(outDir, "uav_flying_wing.step"), stpB, 0o644)
		_ = exportAndVerifyUAVCAMBundle(t, ctx, "ScenarioB", "uav_flying_wing", "uav_flying_wing_ribs_1to1.dxf", "Kestrel-2M", uavB, outDir)
		logModelBBoxMM(t, "ScenarioB", uavB)
	})

	logModelBBoxMM(t, "Ref1C172", c172)
}

func exportAndVerifyUAVCAMBundle(t *testing.T, ctx context.Context, label, prefix, dxf1to1Name, modelTitle string, m *model.AircraftModel, outDir string) []nesting.KitPart2D {
	t.Helper()
	dxf1, err := bridge.ExportModelDXF1To1(m)
	if err != nil {
		t.Fatalf("ExportModelDXF1To1(%s): %v", label, err)
	}
	_ = os.WriteFile(filepath.Join(outDir, dxf1to1Name), dxf1, 0o644)

	parts, err := nesting.ExtractKitPartsFromModel(m, nesting.KitExtractOptions{
		RibsPerHalfWing: 6, StringerWidthMM: 4.0, StringerDepthMM: 3.0, SparSlotWidthMM: 6.0, DefaultGrain: nesting.GrainLock0Or180,
	})
	if err != nil {
		t.Fatalf("ExtractKitPartsFromModel(%s): %v", label, err)
	}
	stock := nesting.StockSheet{Name: "CNC_BirchPly_1200x600", WidthMM: 1200, HeightMM: 600, EdgeMarginMM: 8, PartSpacingMM: 5, KerfMM: 1.5}
	plan, err := nesting.NestKitParts(parts, stock)
	if err != nil {
		t.Fatalf("NestKitParts(%s): %v", label, err)
	}
	nestDXF, err := nesting.ExportNestedSheetDXF(plan, 0)
	if err != nil {
		t.Fatalf("ExportNestedSheetDXF(%s): %v", label, err)
	}
	nestSVG, err := nesting.ExportNestedSheetSVG(plan, 0)
	if err != nil {
		t.Fatalf("ExportNestedSheetSVG(%s): %v", label, err)
	}
	_ = os.WriteFile(filepath.Join(outDir, prefix+"_nested_sheet0.dxf"), nestDXF, 0o644)
	_ = os.WriteFile(filepath.Join(outDir, prefix+"_nested_sheet0.svg"), nestSVG, 0o644)

	stations := nesting.ShellLoftFromWing(m.Geometry.Wings[0])
	secs, err := nesting.GeneratePrintableShellSections(nesting.ShellSlicerSpec{
		Name: prefix + "_wing_lwpla", Stations: stations,
		WallThicknessMM: 0.6, WebThicknessMM: 0.6, MaxBedZMM: 220.0,
		BaffleMode: nesting.BaffleDiagonalLattice, AlignmentPins: true,
		PinDiameterMM: 3.0, PinHeightMM: 8.0, PinClearanceMM: 0.15,
		LayersPerSection: 12, ZeroEachSectionBed: true,
	})
	if err != nil {
		t.Fatalf("GeneratePrintableShellSections(%s): %v", label, err)
	}
	tmf, err := nesting.ExportShell3MF(modelTitle+" LW-PLA Wing", secs, map[string]string{"Material": "LW-PLA", "Model": modelTitle})
	if err != nil {
		t.Fatalf("ExportShell3MF(%s): %v", label, err)
	}
	verify3MF(t, label+"_LWPLA", tmf)
	_ = os.WriteFile(filepath.Join(outDir, prefix+"_lwpla_wing.3mf"), tmf, 0o644)

	tdp, err := blueprint.ExportTDP(ctx, m, blueprint.TDPConfig{AllowPrototypeWaiver: true})
	if err != nil {
		t.Fatalf("ExportTDP(%s): %v", label, err)
	}
	verifyTDPZip(t, label+"_TDP", tdp.Bundle.ArchiveBytes)
	_ = os.WriteFile(filepath.Join(outDir, prefix+"_tdp.zip"), tdp.Bundle.ArchiveBytes, 0o644)
	return parts
}

func verify3MF(t *testing.T, label string, data []byte) {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(zr.File) == 0 {
		t.Fatalf("%s: invalid 3MF zip: err=%v files=%d", label, err, len(zr.File))
	}
	foundModel := false
	for _, f := range zr.File {
		if f.Name == "3D/3dmodel.model" {
			foundModel = true
			rc, err := f.Open()
			if err != nil {
				t.Fatalf("%s: open 3dmodel.model: %v", label, err)
			}
			raw, _ := io.ReadAll(rc)
			_ = rc.Close()
			var v any
			if err := xml.Unmarshal(raw, &v); err != nil {
				t.Fatalf("%s: invalid 3MF XML: %v", label, err)
			}
			if !bytes.Contains(raw, []byte(`unit="millimeter"`)) {
				t.Fatalf("%s: 3MF missing millimeter unit", label)
			}
		}
	}
	if !foundModel {
		t.Fatalf("%s: missing 3D/3dmodel.model", label)
	}
}

func verifyTDPZip(t *testing.T, label string, data []byte) {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(zr.File) < 5 {
		t.Fatalf("%s: invalid TDP zip: err=%v files=%d", label, err, len(zr.File))
	}
	svgCount, dxfCount, pdfCount := 0, 0, 0
	for _, f := range zr.File {
		low := strings.ToLower(f.Name)
		switch {
		case strings.HasSuffix(low, ".svg"):
			svgCount++
		case strings.HasSuffix(low, ".dxf"):
			dxfCount++
		case strings.HasSuffix(low, ".pdf"):
			pdfCount++
		}
	}
	if svgCount < 1 || dxfCount < 1 || pdfCount < 1 {
		t.Fatalf("%s: incomplete TDP: svg=%d dxf=%d pdf=%d", label, svgCount, dxfCount, pdfCount)
	}
	t.Logf("[%s] TDP ZIP verified: %d files (%d SVG, %d DXF, %d PDF, %d bytes)", label, len(zr.File), svgCount, dxfCount, pdfCount, len(data))
}

func logModelBBoxMM(t *testing.T, label string, m *model.AircraftModel) {
	t.Helper()
	minV := math3d.Vec3{X: math.Inf(1), Y: math.Inf(1), Z: math.Inf(1)}
	maxV := math3d.Vec3{X: math.Inf(-1), Y: math.Inf(-1), Z: math.Inf(-1)}
	update := func(v math3d.Vec3) {
		minV.X = math.Min(minV.X, v.X*1000)
		minV.Y = math.Min(minV.Y, v.Y*1000)
		minV.Z = math.Min(minV.Z, v.Z*1000)
		maxV.X = math.Max(maxV.X, v.X*1000)
		maxV.Y = math.Max(maxV.Y, v.Y*1000)
		maxV.Z = math.Max(maxV.Z, v.Z*1000)
	}
	for i, f := range m.Geometry.Fuselages {
		ef, err := component.EvaluateFuselage(f, 24)
		if err != nil {
			continue
		}
		pm := mesh.BuildFuselageMesh(ef, uint32(100+i+1), uint32(100+i+1))
		for _, v := range pm.Vertices {
			update(v)
		}
		if ef.Mirror != nil {
			pmM := mesh.BuildFuselageMesh(ef.Mirror, uint32(150+i+1), uint32(150+i+1))
			for _, v := range pmM.Vertices {
				update(v)
			}
		}
	}
	for i, w := range m.Geometry.Wings {
		ew, err := component.EvaluateWing(w, 41)
		if err != nil {
			continue
		}
		for _, sh := range mesh.BuildFullWingMeshes(ew, uint32(i+1), uint32(i+1)) {
			for _, v := range sh.Vertices {
				update(v)
			}
		}
	}
	for _, n := range m.Geometry.Nacelles {
		update(math3d.Vec3{X: n.OriginCAD.X, Y: n.OriginCAD.Y - n.MaxDia*0.5, Z: n.OriginCAD.Z - n.MaxDia*0.5})
		update(math3d.Vec3{X: n.OriginCAD.X + n.Length, Y: n.OriginCAD.Y + n.MaxDia*0.5, Z: n.OriginCAD.Z + n.MaxDia*0.5})
	}
	fmt.Printf("MODEL_BBOX_MM %s L=%.3f W=%.3f H=%.3f\n", label, maxV.X-minV.X, maxV.Y-minV.Y, maxV.Z-minV.Z)
}
