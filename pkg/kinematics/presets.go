package kinematics

import (
	"math"
	"strings"

	"github.com/cinderflaer/aperture/pkg/geom/component"
	"github.com/cinderflaer/aperture/pkg/math3d"
	"github.com/cinderflaer/aperture/pkg/model"
)

const (
	deg2Rad = math.Pi / 180.0
	rad2Deg = 180.0 / math.Pi
)

// NewBlankAircraft creates a clean, minimal, valid starting airframe from scratch
// (1 smooth starter fuselage + 1 symmetric starter wing + clean defaults) ready for
// user sculpting, moving-part rigging, and optional auto-optimization.
func NewBlankAircraft(name, classification string) *model.AircraftModel {
	if strings.TrimSpace(name) == "" {
		name = "Untitled Aircraft"
	}
	if strings.TrimSpace(classification) == "" {
		classification = "custom"
	}

	id := sanitizeID(name)
	if id == "" {
		id = "blank_aircraft"
	}

	m := &model.AircraftModel{
		Schema: model.SchemaAircraft,
		Meta: model.AircraftMetadata{
			ID:             id,
			Name:           name,
			Classification: classification,
			Author:         "Aperture Blank-Scratch Designer",
			Description:    "Clean minimal starter airframe for parametric sculpting and kinematics.",
			Tags:           []string{"custom", "blank-scratch", strings.ToLower(classification)},
		},
		Ref: model.ReferenceGeom{
			SRef:   16.0,
			BRef:   10.0,
			CRef:   1.65,
			MRCCAD: math3d.Vec3{X: 3.60, Y: 0.0, Z: 0.0},
		},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{
				{
					ID:        "fuselage",
					Name:      "Starter Fuselage",
					OriginCAD: math3d.Vec3{},
					Sections: []model.FuselageSection{
						{StationX: 0.0, CenterZ: 0.0, Width: 0.04, Height: 0.04, Shape: "point"},
						{StationX: 1.6, CenterZ: 0.04, Width: 1.10, Height: 1.15, Shape: "superellipse", ExpTop: 2.1, ExpBot: 2.1},
						{StationX: 4.2, CenterZ: 0.08, Width: 1.30, Height: 1.35, Shape: "superellipse", ExpTop: 2.2, ExpBot: 2.0},
						{StationX: 7.4, CenterZ: 0.06, Width: 0.72, Height: 0.80, Shape: "ellipse"},
						{StationX: 9.6, CenterZ: 0.12, Width: 0.16, Height: 0.30, Shape: "ellipse"},
					},
				},
			},
			Wings: []model.WingSpec{
				{
					ID:        "main_wing",
					Name:      "Starter Main Wing",
					Role:      "main_wing",
					Symmetric: true,
					OriginCAD: math3d.Vec3{X: 2.85, Y: 0.0, Z: -0.05},
					Incidence: 1.5 * deg2Rad,
					Sections: []model.WingSection{
						{
							SpanY:     0.0,
							Chord:     2.00,
							SweepRad:  6.0 * deg2Rad,
							Dihedral:  3.0 * deg2Rad,
							TwistRad:  0.0,
							Airfoil:   model.AirfoilSpec{Type: "naca4", Code: "2412"},
							SweepFrac: 0.25,
						},
						{
							SpanY:     5.0,
							Chord:     1.20,
							SweepRad:  6.0 * deg2Rad,
							Dihedral:  3.0 * deg2Rad,
							TwistRad:  -1.5 * deg2Rad,
							Airfoil:   model.AirfoilSpec{Type: "naca4", Code: "2412"},
							SweepFrac: 0.25,
						},
					},
				},
			},
		},
		MassItems: []model.MassItem{
			{
				ID:          "starter_airframe",
				Name:        "Starter Airframe Mass",
				Category:    "structure",
				MassKg:      1500.0,
				CGCAD:       math3d.Vec3{X: 3.60, Y: 0.0, Z: 0.0},
				InertiaKgM2: math3d.Mat3{1800, 0, 0, 0, 2800, 0, 0, 0, 4200},
			},
		},
		Propulsion: []model.PropulsionSpec{
			{
				ID:             "starter_engine",
				Name:           "Starter Propulsion Unit",
				Type:           "turbofan",
				Count:          1,
				ThrustPointCAD: math3d.Vec3{X: 9.6, Y: 0.0, Z: 0.10},
				MaxThrustN:     12000.0,
			},
		},
		Structure: model.StructureSpec{
			NLimitPos:     4.4,
			NLimitNeg:     -1.76,
			SafetyFactor:  1.5,
			FrontSparFrac: 0.18,
			RearSparFrac:  0.65,
			MaterialSpec:  "AMS-4045 (7075-T6)",
		},
		FCS: model.FCSSpec{
			Architecture: "mechanical",
		},
		Manufacturing: model.ManufacturingSpec{
			PartNumberPrefix: "AS-CUSTOM",
			CageCode:         "AERO0",
			Standard:         "ASME_Y14_5_2018",
			MinTEThicknessM:  0.0012,
			DefaultProfileTol: 0.0005,
		},
	}

	// Recompute exact reference metrics from the starter wing.
	if ew, err := component.EvaluateWing(m.Geometry.Wings[0], 33); err == nil && ew.Metrics.PlanformArea > 0 {
		m.Ref.SRef = ew.Metrics.PlanformArea
		m.Ref.BRef = ew.Metrics.Span
		m.Ref.CRef = ew.Metrics.MAC
		m.Ref.MRCCAD = math3d.Vec3{
			X: ew.Metrics.MACLE.X + 0.25*ew.Metrics.MAC,
			Y: 0,
			Z: ew.Metrics.MACLE.Z,
		}
		m.MassItems[0].CGCAD = m.Ref.MRCCAD
	}

	_ = m.Finalize()
	return m
}

// DefaultRigForModel automatically generates a realistic, properly positioned
// moving-part rig matching m's exact wing, fuselage, nacelle, and propulsion geometry.
func DefaultRigForModel(m *model.AircraftModel) *RigState {
	rig := NewRigState()
	if m == nil {
		return rig
	}

	// Evaluate wings for exact hinge geometry.
	wingMap := make(map[string]*component.EvaluatedWing, len(m.Geometry.Wings))
	for _, ws := range m.Geometry.Wings {
		if ew, err := component.EvaluateWing(ws, 25); err == nil {
			wingMap[ws.ID] = ew
		}
	}

	// Measure fuselage envelope for gear, canopy, bay doors, speedbrake, and nozzle placement.
	fInfo := analyzeFuselage(m)
	halfSpan := 0.5 * m.Ref.BRef
	if halfSpan <= 0 {
		for _, ew := range wingMap {
			if ew.Spec.Role == "main_wing" {
				halfSpan = 0.5 * ew.Metrics.Span
			}
		}
	}
	if halfSpan <= 0 {
		halfSpan = 5.0
	}

	fighter := isFighterModel(m)

	// 1. Control surfaces: use explicit Controls if present; otherwise synthesize from Wings.
	addedParent := make(map[string]bool)
	for _, cs := range m.Geometry.Controls {
		ew := wingMap[cs.ParentID]
		if ew == nil {
			continue
		}
		part := movingPartFromControlSpec(cs, ew)
		rig.AddPart(part)
		addedParent[cs.ParentID+":"+string(part.Kind)] = true
	}

	for _, ws := range m.Geometry.Wings {
		ew := wingMap[ws.ID]
		if ew == nil {
			continue
		}
		switch ws.Role {
		case "main_wing":
			if !hasAnyKindOnParent(rig, ws.ID, KindAileron, KindFlaperon, KindElevon) {
				kind := KindAileron
				name := "Ailerons"
				if fighter {
					kind = KindFlaperon
					name = "Flaperons"
				}
				rig.AddPart(makeWingSurfacePart(
					ws.ID+"_aileron", name, kind, ew,
					0.58, 0.94, 0.25, -22, 22, 0, 60, ws.Symmetric, true,
				))
			}
			if !hasAnyKindOnParent(rig, ws.ID, KindFlap) {
				rig.AddPart(makeWingSurfacePart(
					ws.ID+"_flap", "Trailing-Edge Flaps", KindFlap, ew,
					0.16, 0.54, 0.28, 0, 40, 0, 15, ws.Symmetric, false,
				))
			}
			if fighter && !hasAnyKindOnParent(rig, ws.ID, KindSlat) {
				rig.AddPart(makeWingSurfacePart(
					ws.ID+"_slat", "Leading-Edge Flaps / Slats", KindSlat, ew,
					0.24, 0.94, 0.18, 0, 25, 0, 30, ws.Symmetric, false,
				))
			}
		case "hstab":
			if !hasAnyKindOnParent(rig, ws.ID, KindElevator, KindElevon) {
				rig.AddPart(makeWingSurfacePart(
					ws.ID+"_elevator", "Elevators / Stabilators", KindElevator, ew,
					0.08, 0.95, 0.35, -25, 25, 0, 60, ws.Symmetric, false,
				))
			}
		case "vstab":
			if !hasAnyKindOnParent(rig, ws.ID, KindRudder) {
				rig.AddPart(makeWingSurfacePart(
					ws.ID+"_rudder", "Rudder", KindRudder, ew,
					0.08, 0.94, 0.35, -28, 28, 0, 55, ws.Symmetric, false,
				))
			}
		case "vtail":
			if !hasAnyKindOnParent(rig, ws.ID, KindRudder, KindElevator) {
				rig.AddPart(makeWingSurfacePart(
					ws.ID+"_ruddervator", "V-Tail Ruddervators", KindRudder, ew,
					0.10, 0.92, 0.32, -25, 25, 0, 55, ws.Symmetric, false,
				))
			}
		}
	}

	// 2. Tricycle Landing Gear (nose gear + symmetric main gear).
	strutLen := clampRange(0.085*fInfo.length, 0.55, 3.2)
	noseWheelR := clampRange(0.22*strutLen, 0.14, 0.65)
	mainWheelR := clampRange(0.27*strutLen, 0.18, 0.80)
	noseTireW := clampRange(0.65*noseWheelR, 0.08, 0.45)
	mainTireW := clampRange(0.75*mainWheelR, 0.10, 0.55)

	noseX := fInfo.xMin + 0.17*fInfo.length
	noseBellyZ := fInfo.bellyZAt(noseX)
	rig.AddPart(MovingPart{
		ID:            "nose_gear",
		Name:          "Nose Landing Gear",
		Kind:          KindLandingGear,
		ParentCompID:  fInfo.id,
		HingeOrigin:   math3d.Vec3{X: noseX, Y: 0, Z: noseBellyZ + 0.04},
		HingeAxis:     math3d.Vec3{X: 0, Y: 1, Z: 0}, // Retracts aft/forward in X-Z plane
		MinAngleDeg:   0,
		MaxAngleDeg:   90,
		DefaultDeg:    0, // 0 deg = deployed down, 90 deg = retracted flush
		RateDegPerSec: 18,
		Symmetric:     false,
		Dimensions:    [3]float64{strutLen, noseWheelR, noseTireW},
	})

	mainX := fInfo.xMin + 0.57*fInfo.length
	if m.Ref.MRCCAD.X > fInfo.xMin+0.25*fInfo.length && m.Ref.MRCCAD.X < fInfo.xMax-0.15*fInfo.length {
		mainX = m.Ref.MRCCAD.X + 0.06*fInfo.length
	}
	mainY := math.Max(0.55*fInfo.maxWidth, 0.14*halfSpan)
	mainBellyZ := fInfo.bellyZAt(mainX)
	// Match wheel ground clearance with nose gear.
	mainStrutLen := math.Max(0.45, (mainBellyZ+0.04)-(noseBellyZ+0.04-strutLen-noseWheelR)-mainWheelR)
	rig.AddPart(MovingPart{
		ID:            "main_gear",
		Name:          "Main Landing Gear",
		Kind:          KindLandingGear,
		ParentCompID:  fInfo.id,
		HingeOrigin:   math3d.Vec3{X: mainX, Y: mainY, Z: mainBellyZ + 0.04},
		HingeAxis:     math3d.Vec3{X: 1, Y: 0, Z: 0}, // Retracts inward toward fuselage
		MinAngleDeg:   0,
		MaxAngleDeg:   90,
		DefaultDeg:    0,
		RateDegPerSec: 15,
		Symmetric:     true,
		Dimensions:    [3]float64{mainStrutLen, mainWheelR, mainTireW},
	})

	// 3. Canopy (hinged atop forward fuselage).
	canopyX := fInfo.xMin + 0.21*fInfo.length
	canopyLen := clampRange(0.18*fInfo.length, 1.4, 4.2)
	canopyW := clampRange(0.62*fInfo.widthAt(canopyX+0.4*canopyLen), 0.70, 2.2)
	canopyH := clampRange(0.48*canopyW, 0.35, 1.1)
	canopyBaseZ := fInfo.spineZAt(canopyX + 0.5*canopyLen)
	rig.AddPart(MovingPart{
		ID:            "canopy",
		Name:          "Cockpit Canopy",
		Kind:          KindCanopy,
		ParentCompID:  fInfo.id,
		HingeOrigin:   math3d.Vec3{X: canopyX + canopyLen, Y: 0, Z: canopyBaseZ - 0.02},
		HingeAxis:     math3d.Vec3{X: 0, Y: 1, Z: 0},
		MinAngleDeg:   0,
		MaxAngleDeg:   48,
		DefaultDeg:    0,
		RateDegPerSec: 16,
		Symmetric:     false,
		Dimensions:    [3]float64{canopyLen, canopyW, canopyH},
	})

	// 4. Fighter / Stealth specific mechanisms: weapons bay doors, TVC nozzle, speedbrake, swing-wing.
	if fighter {
		// Twin sawtooth stealth weapons bay doors cleanly between nose gear and main gear.
		bayStartX := fInfo.xMin + 0.31*fInfo.length
		bayLen := clampRange(0.19*fInfo.length, 1.8, 4.4)
		bayW := clampRange(0.24*fInfo.widthAt(bayStartX+0.5*bayLen), 0.35, 0.95)
		bayT := clampRange(0.03*bayW, 0.02, 0.06)
		bayZ := fInfo.bellyZAt(bayStartX + 0.5*bayLen)
		rig.AddPart(MovingPart{
			ID:            "weapons_bay_doors",
			Name:          "Internal Weapons Bay Doors",
			Kind:          KindWeaponsBayDoor,
			ParentCompID:  fInfo.id,
			HingeOrigin:   math3d.Vec3{X: bayStartX, Y: bayW + 0.04, Z: bayZ - 0.01},
			HingeAxis:     math3d.Vec3{X: 1, Y: 0, Z: 0},
			MinAngleDeg:   0,
			MaxAngleDeg:   95,
			DefaultDeg:    0,
			RateDegPerSec: 90,
			Symmetric:     true,
			Dimensions:    [3]float64{bayLen, bayW, bayT},
		})

		// 2D/3D TVC Nozzle petals at engine exit.
		nozzleX := fInfo.xMax
		nozzleY := 0.0
		nozzleZ := fInfo.centerZAt(fInfo.xMax)
		nozzleW := clampRange(0.55*fInfo.widthAt(fInfo.xMax), 0.55, 1.25)
		nozzleSym := false
		for _, nac := range m.Geometry.Nacelles {
			if nac.NozzleType == "tvc_2d" || nac.NozzleType == "condi" || nac.Symmetric {
				nozzleX = nac.OriginCAD.X + nac.Length
				nozzleY = nac.OriginCAD.Y
				nozzleZ = nac.OriginCAD.Z
				if nac.ExitDia > 0 {
					nozzleW = nac.ExitDia
				}
				nozzleSym = nac.Symmetric && math.Abs(nozzleY) > 0.05
				break
			}
		}
		petalLen := clampRange(0.95*nozzleW, 0.65, 1.35)
		rig.AddPart(MovingPart{
			ID:            "tvc_nozzle",
			Name:          "2D/3D TVC Nozzle Petals",
			Kind:          KindTVCNozzle,
			ParentCompID:  fInfo.id,
			HingeOrigin:   math3d.Vec3{X: nozzleX, Y: nozzleY, Z: nozzleZ},
			HingeAxis:     math3d.Vec3{X: 0, Y: 1, Z: 0},
			MinAngleDeg:   -20,
			MaxAngleDeg:   20,
			DefaultDeg:    0,
			RateDegPerSec: 60,
			Symmetric:     nozzleSym,
			Dimensions:    [3]float64{petalLen, nozzleW, 0.06},
		})

		// Dorsal spine speedbrake aft of canopy.
		sbX := fInfo.xMin + 0.68*fInfo.length
		sbLen := clampRange(0.11*fInfo.length, 0.9, 2.2)
		sbW := clampRange(0.40*fInfo.widthAt(sbX), 0.45, 1.3)
		sbZ := fInfo.spineZAt(sbX)
		rig.AddPart(MovingPart{
			ID:            "speedbrake",
			Name:          "Dorsal Speedbrake",
			Kind:          KindSpeedbrake,
			ParentCompID:  fInfo.id,
			HingeOrigin:   math3d.Vec3{X: sbX, Y: 0, Z: sbZ + 0.01},
			HingeAxis:     math3d.Vec3{X: 0, Y: 1, Z: 0},
			MinAngleDeg:   0,
			MaxAngleDeg:   55,
			DefaultDeg:    0,
			RateDegPerSec: 45,
			Symmetric:     false,
			Dimensions:    [3]float64{sbLen, sbW, 0.05},
		})

		// Optional variable-sweep swing-wing pivot (at 0 deg by default).
		for _, ws := range m.Geometry.Wings {
			if ws.Role == "main_wing" {
				if ew := wingMap[ws.ID]; ew != nil && len(ew.Stations) >= 2 {
					pivotSt := interpolateWingStation(ew, 0.25)
					rig.AddPart(MovingPart{
						ID:            "swing_wing",
						Name:          "Variable-Sweep Wing Pivot",
						Kind:          KindSwingWing,
						ParentCompID:  ws.ID,
						HingeOrigin:   pivotSt.LE.Lerp(pivotSt.TE, 0.30),
						HingeAxis:     math3d.Vec3{X: 0, Y: 0, Z: 1},
						SpanStartFrac: 0.25,
						SpanEndFrac:   0.98,
						ChordFrac:     1.0,
						MinAngleDeg:   0,
						MaxAngleDeg:   45,
						DefaultDeg:    0,
						RateDegPerSec: 8,
						Symmetric:     ws.Symmetric,
						Dimensions:    [3]float64{0.73 * 0.5 * ew.Metrics.Span, pivotSt.Chord, 0.06 * pivotSt.Chord},
					})
				}
				break
			}
		}
	}

	// 5. Propeller / Rotor for piston/turboprop/electric-prop aircraft.
	if propOrigin, hasProp := detectPropeller(m, fInfo); hasProp {
		propR := clampRange(0.11*fInfo.length, 0.65, 2.1)
		rig.AddPart(MovingPart{
			ID:            "prop_rotor",
			Name:          "Propeller / Rotor",
			Kind:          KindPropRotor,
			ParentCompID:  fInfo.id,
			HingeOrigin:   propOrigin,
			HingeAxis:     math3d.Vec3{X: 1, Y: 0, Z: 0},
			MinAngleDeg:   0,
			MaxAngleDeg:   360,
			DefaultDeg:    0,
			RateDegPerSec: 1800,
			Symmetric:     false,
			Dimensions:    [3]float64{propR, 0.14 * propR, 3}, // [radius, chord, blades]
		})
	}

	return rig
}

func movingPartFromControlSpec(cs model.ControlSurfaceSpec, ew *component.EvaluatedWing) MovingPart {
	kind := mapControlTypeToKind(cs.Type)
	minDeg := cs.MinDeflRad * rad2Deg
	maxDeg := cs.MaxDeflRad * rad2Deg
	if math.Abs(maxDeg-minDeg) < 1e-6 {
		minDeg, maxDeg = -25, 25
	}
	chordFrac := 1.0 - 0.5*(cs.HingeFracIn+cs.HingeFracOut)
	if kind == KindSlat {
		chordFrac = 0.5 * (cs.HingeFracIn + cs.HingeFracOut)
	}
	chordFrac = clampRange(chordFrac, 0.12, 0.60)
	name := titleCase(strings.ReplaceAll(cs.ID, "_", " "))
	return makeWingSurfacePart(
		cs.ID, name, kind, ew,
		cs.EtaIn, cs.EtaOut, chordFrac,
		minDeg, maxDeg, 0, 50,
		cs.Symmetric, cs.AntiSym,
	)
}

func makeWingSurfacePart(
	id, name string,
	kind PartKind,
	ew *component.EvaluatedWing,
	etaIn, etaOut, chordFrac float64,
	minDeg, maxDeg, defDeg, rate float64,
	sym, antiSym bool,
) MovingPart {
	etaIn = clamp01(etaIn)
	etaOut = clamp01(etaOut)
	if etaOut <= etaIn+0.02 {
		etaIn, etaOut = 0.15, 0.85
	}
	stIn := interpolateWingStation(ew, etaIn)
	stOut := interpolateWingStation(ew, etaOut)

	hingeFrac := 1.0 - chordFrac
	if kind == KindSlat {
		hingeFrac = chordFrac
	}
	hIn := stIn.LE.Lerp(stIn.TE, hingeFrac)
	hOut := stOut.LE.Lerp(stOut.TE, hingeFrac)
	axis := hOut.Sub(hIn).Normalized()
	if axis.NormSq() == 0 {
		axis = math3d.Vec3{Y: 1}
	}

	return MovingPart{
		ID:            id,
		Name:          name,
		Kind:          kind,
		ParentCompID:  ew.Spec.ID,
		HingeOrigin:   hIn,
		HingeAxis:     axis,
		SpanStartFrac: etaIn,
		SpanEndFrac:   etaOut,
		ChordFrac:     chordFrac,
		MinAngleDeg:   minDeg,
		MaxAngleDeg:   maxDeg,
		DefaultDeg:    defDeg,
		RateDegPerSec: rate,
		Symmetric:     sym,
		AntiSym:       antiSym,
		Dimensions:    [3]float64{hIn.Dist(hOut), chordFrac * 0.5 * (stIn.Chord + stOut.Chord), 0.04},
	}
}

func mapControlTypeToKind(t string) PartKind {
	switch strings.ToLower(strings.TrimSpace(t)) {
	case "aileron":
		return KindAileron
	case "elevator":
		return KindElevator
	case "elevon":
		return KindElevon
	case "flaperon":
		return KindFlaperon
	case "rudder":
		return KindRudder
	case "flap":
		return KindFlap
	case "slat":
		return KindSlat
	case "speedbrake", "spoiler":
		return KindSpeedbrake
	default:
		return KindAileron
	}
}

func hasAnyKindOnParent(rig *RigState, parentID string, kinds ...PartKind) bool {
	for _, p := range rig.Parts {
		if p.ParentCompID != parentID {
			continue
		}
		for _, k := range kinds {
			if p.Kind == k {
				return true
			}
		}
	}
	return false
}

func isFighterModel(m *model.AircraftModel) bool {
	cls := strings.ToLower(m.Meta.Classification)
	if strings.Contains(cls, "fighter") || strings.Contains(cls, "stealth") {
		return true
	}
	for _, tag := range m.Meta.Tags {
		t := strings.ToLower(tag)
		if t == "fighter" || t == "stealth" || t == "5th-gen" {
			return true
		}
	}
	return false
}

func detectPropeller(m *model.AircraftModel, fInfo fuselageEnvelope) (math3d.Vec3, bool) {
	for _, pr := range m.Propulsion {
		t := strings.ToLower(pr.Type)
		if strings.Contains(t, "prop") || t == "piston_prop" || t == "turboprop" {
			origin := pr.ThrustPointCAD
			// Place spinner just ahead of nose if thrust point is near the nose.
			if origin.X <= fInfo.xMin+0.5 {
				origin.X = fInfo.xMin - 0.08
			}
			return origin, true
		}
	}
	return math3d.Vec3{}, false
}

type fuselageEnvelope struct {
	id       string
	xMin     float64
	xMax     float64
	length   float64
	maxWidth float64
	sections []model.FuselageSection
	origin   math3d.Vec3
}

func analyzeFuselage(m *model.AircraftModel) fuselageEnvelope {
	env := fuselageEnvelope{
		id:       "fuselage",
		xMin:     0,
		xMax:     10.0,
		length:   10.0,
		maxWidth: 1.4,
	}
	if len(m.Geometry.Fuselages) == 0 {
		return env
	}
	fs := m.Geometry.Fuselages[0]
	env.id = fs.ID
	env.origin = fs.OriginCAD
	env.sections = fs.Sections
	if len(fs.Sections) == 0 {
		return env
	}
	xMin, xMax, maxW := math.Inf(1), math.Inf(-1), 0.0
	for _, sec := range fs.Sections {
		x := fs.OriginCAD.X + sec.StationX
		if x < xMin {
			xMin = x
		}
		if x > xMax {
			xMax = x
		}
		if sec.Width > maxW {
			maxW = sec.Width
		}
	}
	env.xMin = xMin
	env.xMax = xMax
	env.length = math.Max(1.0, xMax-xMin)
	env.maxWidth = math.Max(0.4, maxW)
	return env
}

func (f fuselageEnvelope) sampleAt(x float64) (centerZ, width, height float64) {
	if len(f.sections) == 0 {
		return 0, f.maxWidth, f.maxWidth
	}
	localX := x - f.origin.X
	if localX <= f.sections[0].StationX {
		s := f.sections[0]
		return f.origin.Z + s.CenterZ, s.Width, s.Height
	}
	last := f.sections[len(f.sections)-1]
	if localX >= last.StationX {
		return f.origin.Z + last.CenterZ, last.Width, last.Height
	}
	for i := 0; i < len(f.sections)-1; i++ {
		s0, s1 := f.sections[i], f.sections[i+1]
		if localX >= s0.StationX && localX <= s1.StationX {
			dx := s1.StationX - s0.StationX
			t := 0.0
			if dx > 1e-12 {
				t = (localX - s0.StationX) / dx
			}
			cz := f.origin.Z + s0.CenterZ + t*(s1.CenterZ-s0.CenterZ)
			w := s0.Width + t*(s1.Width-s0.Width)
			h := s0.Height + t*(s1.Height-s0.Height)
			return cz, w, h
		}
	}
	return f.origin.Z + last.CenterZ, last.Width, last.Height
}

func (f fuselageEnvelope) bellyZAt(x float64) float64 {
	cz, _, h := f.sampleAt(x)
	return cz - 0.5*h
}

func (f fuselageEnvelope) spineZAt(x float64) float64 {
	cz, _, h := f.sampleAt(x)
	return cz + 0.5*h
}

func (f fuselageEnvelope) centerZAt(x float64) float64 {
	cz, _, _ := f.sampleAt(x)
	return cz
}

func (f fuselageEnvelope) widthAt(x float64) float64 {
	_, w, _ := f.sampleAt(x)
	return math.Max(0.3, w)
}

func clampRange(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func sanitizeID(s string) string {
	var b strings.Builder
	prevUnderscore := false
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			prevUnderscore = false
		} else if !prevUnderscore {
			b.WriteByte('_')
			prevUnderscore = true
		}
	}
	return strings.Trim(b.String(), "_")
}

func titleCase(s string) string {
	words := strings.Fields(s)
	for i, w := range words {
		if len(w) > 0 {
			words[i] = strings.ToUpper(w[:1]) + strings.ToLower(w[1:])
		}
	}
	return strings.Join(words, " ")
}
