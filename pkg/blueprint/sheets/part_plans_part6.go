package sheets

import (
	"fmt"
	"github.com/NullPunktsystems/Aperture/pkg/geom/airfoil"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/standards"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/vector"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"math"
	"sort"
	"strings"
)

// drawISOPartSilhouette renders a multi-stage aerospace orthographic silhouette
// inside [x0, x0+lS] x [y0, y0+hS] for engines, inlet/nozzle ducts, weapons/pods,
// AESA radars, and fuel tanks instead of a plain blank rectangle.
func drawISOPartSilhouette(doc *vector.SheetDocument, kind string, x0, y0, lS, hS, tS, tScale float64) {
	cy := y0 + 0.5*hS
	halfH := 0.5 * hS
	flangeW := math.Min(6.0*tScale, lS*0.06)

	switch kind {
	case "engine":
		// Multi-stage turbofan/jet engine: tapered inlet lip, spinner cone, multi-stage fan/LPC/HPC
		// rotor blade rows, annular combustor liner, HPT/LPT stages, afterburner flameholder rings,
		// external accessory gearbox, mounting trunnion bosses & C-D nozzle actuator links + petals.
		rIn := halfH * 0.92
		rFan := halfH
		rCore := halfH * 0.86
		rAB := halfH * 0.92
		rThroat := halfH * 0.74
		rExit := halfH * 0.84
		profile := []math3d.Vec2{
			{X: x0, Y: cy + rIn},
			{X: x0 + lS*0.07, Y: cy + rFan},
			{X: x0 + lS*0.32, Y: cy + rFan},
			{X: x0 + lS*0.38, Y: cy + rCore},
			{X: x0 + lS*0.66, Y: cy + rCore},
			{X: x0 + lS*0.70, Y: cy + rAB},
			{X: x0 + lS*0.84, Y: cy + rAB},
			{X: x0 + lS*0.92, Y: cy + rThroat},
			{X: x0 + lS, Y: cy + rExit},
			{X: x0 + lS, Y: cy - rExit},
			{X: x0 + lS*0.92, Y: cy - rThroat},
			{X: x0 + lS*0.84, Y: cy - rAB},
			{X: x0 + lS*0.70, Y: cy - rAB},
			{X: x0 + lS*0.66, Y: cy - rCore},
			{X: x0 + lS*0.38, Y: cy - rCore},
			{X: x0 + lS*0.32, Y: cy - rFan},
			{X: x0 + lS*0.07, Y: cy - rFan},
			{X: x0, Y: cy - rIn},
		}
		doc.AddPolyline(standards.LayerOMLVisible, profile, true)
		// Forward nose spinner cone & central main shaft inside inlet.
		doc.AddPolyline(standards.LayerIMLVisible, []math3d.Vec2{
			{X: x0 + lS*0.015, Y: cy},
			{X: x0 + lS*0.11, Y: cy + halfH*0.24},
			{X: x0 + lS*0.11, Y: cy - halfH*0.24},
		}, true)
		doc.AddLine(standards.LayerHidden, x0+lS*0.11, cy+halfH*0.14, x0+lS*0.74, cy+halfH*0.14)
		doc.AddLine(standards.LayerHidden, x0+lS*0.11, cy-halfH*0.14, x0+lS*0.74, cy-halfH*0.14)
		// 3-stage Fan / LPC rotor blade rows.
		for _, frac := range []float64{0.13, 0.19, 0.25} {
			sx := x0 + lS*frac
			doc.AddLine(standards.LayerIMLVisible, sx, cy-rFan, sx, cy+rFan)
			doc.AddLine(standards.LayerHidden, sx+lS*0.018, cy-rFan*0.86, sx+lS*0.018, cy+rFan*0.86)
		}
		// 5-stage HPC compressor discs (dashed internal rotor stages).
		for _, frac := range []float64{0.39, 0.43, 0.47, 0.51, 0.55} {
			sx := x0 + lS*frac
			doc.AddLine(standards.LayerHidden, sx, cy-rCore*0.82, sx, cy+rCore*0.82)
		}
		// Annular combustor liner & HPT/LPT turbine stages.
		doc.AddRect(standards.LayerHidden, x0+lS*0.56, cy+halfH*0.28, lS*0.08, halfH*0.42)
		doc.AddRect(standards.LayerHidden, x0+lS*0.56, cy-halfH*0.70, lS*0.08, halfH*0.42)
		for _, frac := range []float64{0.66, 0.70} {
			sx := x0 + lS*frac
			doc.AddLine(standards.LayerIMLVisible, sx, cy-rCore, sx, cy+rCore)
		}
		// Afterburner flameholder V-gutter rings & spray bars.
		doc.AddPolyline(standards.LayerHidden, []math3d.Vec2{
			{X: x0 + lS*0.74, Y: cy + rAB*0.58},
			{X: x0 + lS*0.77, Y: cy + rAB*0.36},
			{X: x0 + lS*0.74, Y: cy},
			{X: x0 + lS*0.77, Y: cy - rAB*0.36},
			{X: x0 + lS*0.74, Y: cy - rAB*0.58},
		}, false)
		// External accessory gearbox housing (ventral) & forward/aft mounting trunnion bosses.
		doc.AddRect(standards.LayerIMLVisible, x0+lS*0.38, cy-rCore-halfH*0.18, lS*0.18, halfH*0.18)
		doc.AddRect(standards.LayerIMLVisible, x0+lS*0.29, cy-rFan-2.2*tScale, flangeW, 2*rFan+4.4*tScale)
		doc.AddRect(standards.LayerIMLVisible, x0+lS*0.75, cy-rAB-2.2*tScale, flangeW, 2*rAB+4.4*tScale)
		// Mounting trunnion lug circles on forward & aft flanges.
		doc.AddCircle(standards.LayerIMLVisible, x0+lS*0.29+0.5*flangeW, cy+rFan+0.5*tScale, math.Max(1.4*tScale, flangeW*0.32))
		doc.AddCircle(standards.LayerIMLVisible, x0+lS*0.75+0.5*flangeW, cy+rAB+0.5*tScale, math.Max(1.4*tScale, flangeW*0.32))
		// Convergent-divergent nozzle actuator links, throat ring & turkey-feather petal striations.
		doc.AddLine(standards.LayerIMLVisible, x0+lS*0.84, cy-rAB, x0+lS*0.84, cy+rAB)
		doc.AddLine(standards.LayerIMLVisible, x0+lS*0.92, cy-rThroat, x0+lS*0.92, cy+rThroat)
		doc.AddLine(standards.LayerIMLVisible, x0+lS*0.80, cy+rAB*0.96, x0+lS*0.92, cy+rThroat*1.04)
		doc.AddLine(standards.LayerIMLVisible, x0+lS*0.80, cy-rAB*0.96, x0+lS*0.92, cy-rThroat*1.04)
		for _, f := range []float64{-0.65, -0.35, 0.0, 0.35, 0.65} {
			doc.AddLine(standards.LayerIMLVisible, x0+lS*0.84, cy+f*rAB, x0+lS, cy+f*rExit)
		}
		// Hidden inner gas-path bore walls.
		doc.AddLine(standards.LayerHidden, x0+lS*0.07, cy+math.Max(rCore-tS, halfH*0.48), x0+lS*0.84, cy+math.Max(rCore-tS, halfH*0.48))
		doc.AddLine(standards.LayerHidden, x0+lS*0.07, cy-math.Max(rCore-tS, halfH*0.48), x0+lS*0.84, cy-math.Max(rCore-tS, halfH*0.48))

	case "inlet_nozzle":
		// Aerodynamic duct / nacelle: beveled inlet lip, stiffening rings, slightly tapered exit.
		rIn := halfH * 0.94
		rMid := halfH
		rOut := halfH * 0.88
		profile := []math3d.Vec2{
			{X: x0, Y: cy + rIn},
			{X: x0 + lS*0.09, Y: cy + rMid},
			{X: x0 + lS*0.82, Y: cy + rMid},
			{X: x0 + lS, Y: cy + rOut},
			{X: x0 + lS, Y: cy - rOut},
			{X: x0 + lS*0.82, Y: cy - rMid},
			{X: x0 + lS*0.09, Y: cy - rMid},
			{X: x0, Y: cy - rIn},
		}
		doc.AddPolyline(standards.LayerOMLVisible, profile, true)
		for _, frac := range []float64{0.25, 0.50, 0.75} {
			sx := x0 + lS*frac
			doc.AddLine(standards.LayerIMLVisible, sx, cy-rMid, sx, cy+rMid)
		}
		doc.AddRect(standards.LayerIMLVisible, x0+lS*0.14, cy-rMid-1.6*tScale, flangeW, 2*rMid+3.2*tScale)
		doc.AddRect(standards.LayerIMLVisible, x0+lS*0.80, cy-rMid-1.6*tScale, flangeW, 2*rMid+3.2*tScale)
		doc.AddLine(standards.LayerHidden, x0+lS*0.06, cy+rMid-tS, x0+lS*0.96, cy+rOut-tS*0.8)
		doc.AddLine(standards.LayerHidden, x0+lS*0.06, cy-rMid+tS, x0+lS*0.96, cy-rOut+tS*0.8)

	case "weapons_bay":
		// Internal weapons bay: structural bay frame, twin piano-hinged doors, launcher rails & sway braces.
		doc.AddRect(standards.LayerOMLVisible, x0, y0, lS, hS)
		doc.AddRect(standards.LayerIMLVisible, x0+tS, y0+tS, lS-2*tS, hS-2*tS)
		// Twin bay door centerline seam + 2 internal launcher rails with sway-brace lugs.
		doc.AddLine(standards.LayerIMLVisible, x0+tS, cy, x0+lS-tS, cy)
		for _, yOff := range []float64{-0.26 * hS, 0.26 * hS} {
			doc.AddLine(standards.LayerHidden, x0+lS*0.12, cy+yOff, x0+lS*0.88, cy+yOff)
			for _, xf := range []float64{0.24, 0.50, 0.76} {
				doc.AddRect(standards.LayerIMLVisible, x0+lS*xf-2.0*tScale, cy+yOff-2.0*tScale, 4.0*tScale, 4.0*tScale)
			}
		}

	case "gun":
		// Rotary cannon / M61A2 Vulcan: 6 parallel rotary barrels, muzzle & mid barrel clamps,
		// cylindrical breech/receiver housing, linkless feed chute, and rear ammunition drum.
		rCluster := halfH * 0.42
		rBreech := halfH * 0.66
		rDrum := halfH * 0.94
		xBreech0 := x0 + lS*0.56
		xBreech1 := x0 + lS*0.76
		xDrum0 := x0 + lS*0.78
		clampW := math.Max(3.2*tScale, lS*0.042)

		// 6 parallel rotary barrels from muzzle (x0) to breech housing (xBreech0).
		barrelFracs := [6]float64{-0.92, -0.55, -0.18, 0.18, 0.55, 0.92}
		barrelHalfT := math.Max(0.8*tScale, rCluster*0.13)
		for _, bf := range barrelFracs {
			by := cy + bf*rCluster
			doc.AddRect(standards.LayerOMLVisible, x0, by-barrelHalfT, xBreech0-x0, 2*barrelHalfT)
		}
		// Muzzle clamp & mid-span barrel cluster clamp rings.
		for _, cf := range []float64{0.035, 0.29} {
			cx := x0 + lS*cf
			doc.AddRect(standards.LayerOMLVisible, cx, cy-rCluster*1.16, clampW, 2.32*rCluster)
			doc.AddLine(standards.LayerIMLVisible, cx+0.5*clampW, cy-rCluster*1.16, cx+0.5*clampW, cy+rCluster*1.16)
		}
		// Cylindrical breech / rotary receiver housing + forward mounting flange + hidden bolt tracks.
		doc.AddRect(standards.LayerOMLVisible, xBreech0, cy-rBreech, xBreech1-xBreech0, 2*rBreech)
		doc.AddRect(standards.LayerIMLVisible, xBreech0-flangeW*0.5, cy-rBreech*1.08, flangeW, 2.16*rBreech)
		doc.AddLine(standards.LayerHidden, xBreech0+lS*0.02, cy+rBreech*0.52, xBreech1-lS*0.02, cy+rBreech*0.52)
		doc.AddLine(standards.LayerHidden, xBreech0+lS*0.02, cy-rBreech*0.52, xBreech1-lS*0.02, cy-rBreech*0.52)
		// Linkless ammunition feed chute bridging breech housing to rear drum.
		doc.AddPolyline(standards.LayerOMLVisible, []math3d.Vec2{
			{X: xBreech0 + lS*0.06, Y: cy - rBreech},
			{X: xDrum0, Y: cy - rDrum*0.82},
			{X: xDrum0, Y: cy - rDrum*0.42},
			{X: xBreech1, Y: cy - rBreech*0.62},
		}, false)
		doc.AddPolyline(standards.LayerIMLVisible, []math3d.Vec2{
			{X: xBreech1, Y: cy + rBreech*0.50},
			{X: xDrum0, Y: cy + rDrum*0.50},
			{X: xDrum0, Y: cy - rDrum*0.50},
			{X: xBreech1, Y: cy - rBreech*0.50},
		}, false)
		// Rear cylindrical ammunition drum with stiffening ribs & internal helical guide lines.
		drumW := (x0 + lS) - xDrum0
		doc.AddRect(standards.LayerOMLVisible, xDrum0, cy-rDrum, drumW, 2*rDrum)
		for _, df := range []float64{0.33, 0.67} {
			rx := xDrum0 + drumW*df
			doc.AddLine(standards.LayerIMLVisible, rx, cy-rDrum, rx, cy+rDrum)
		}
		doc.AddLine(standards.LayerHidden, xDrum0+tS, cy+rDrum-tS, x0+lS-tS, cy+rDrum-tS)
		doc.AddLine(standards.LayerHidden, xDrum0+tS, cy-rDrum+tS, x0+lS-tS, cy-rDrum+tS)

	case "weapon":
		// Missile / external store / pod: ogive nose cone, cylindrical body, mid-body strakes, tail fins.
		rBody := halfH * 0.58
		rTail := halfH * 0.46
		body := []math3d.Vec2{
			{X: x0, Y: cy},
			{X: x0 + lS*0.08, Y: cy + rBody*0.65},
			{X: x0 + lS*0.18, Y: cy + rBody},
			{X: x0 + lS*0.92, Y: cy + rBody},
			{X: x0 + lS, Y: cy + rTail},
			{X: x0 + lS, Y: cy - rTail},
			{X: x0 + lS*0.92, Y: cy - rBody},
			{X: x0 + lS*0.18, Y: cy - rBody},
			{X: x0 + lS*0.08, Y: cy - rBody*0.65},
		}
		doc.AddPolyline(standards.LayerOMLVisible, body, true)
		for _, sign := range []float64{1, -1} {
			doc.AddPolyline(standards.LayerIMLVisible, []math3d.Vec2{
				{X: x0 + lS*0.42, Y: cy + sign*rBody},
				{X: x0 + lS*0.54, Y: cy + sign*halfH},
				{X: x0 + lS*0.62, Y: cy + sign*halfH},
				{X: x0 + lS*0.62, Y: cy + sign*rBody},
			}, false)
			doc.AddPolyline(standards.LayerIMLVisible, []math3d.Vec2{
				{X: x0 + lS*0.80, Y: cy + sign*rBody},
				{X: x0 + lS*0.88, Y: cy + sign*halfH},
				{X: x0 + lS*0.96, Y: cy + sign*halfH},
				{X: x0 + lS*0.96, Y: cy + sign*rTail},
			}, false)
		}
		// Seeker, warhead, and rocket-motor section seams + sway-brace lugs.
		for _, fr := range []float64{0.18, 0.36, 0.68} {
			doc.AddLine(standards.LayerIMLVisible, x0+lS*fr, cy-rBody, x0+lS*fr, cy+rBody)
		}
		doc.AddLine(standards.LayerHidden, x0+lS*0.20, cy+rBody*0.7, x0+lS*0.90, cy+rBody*0.7)
		doc.AddLine(standards.LayerHidden, x0+lS*0.20, cy-rBody*0.7, x0+lS*0.90, cy-rBody*0.7)

	case "radar":
		// AESA radar & radome nose assembly: ogive radome dome, canted planar TRM array, gimbal ring,
		// mounting flange, and liquid-cooling manifold chassis.
		rBody := halfH
		profile := []math3d.Vec2{
			{X: x0, Y: cy},
			{X: x0 + lS*0.12, Y: cy + rBody*0.68},
			{X: x0 + lS*0.28, Y: cy + rBody},
			{X: x0 + lS, Y: cy + rBody},
			{X: x0 + lS, Y: cy - rBody},
			{X: x0 + lS*0.28, Y: cy - rBody},
			{X: x0 + lS*0.12, Y: cy - rBody*0.68},
		}
		doc.AddPolyline(standards.LayerOMLVisible, profile, true)
		// Canted AESA antenna face + T/R module rows + gimbal ring + mounting flange.
		doc.AddLine(standards.LayerIMLVisible, x0+lS*0.30, cy-rBody, x0+lS*0.24, cy+rBody)
		doc.AddLine(standards.LayerIMLVisible, x0+lS*0.35, cy-rBody*0.92, x0+lS*0.29, cy+rBody*0.92)
		doc.AddRect(standards.LayerIMLVisible, x0+lS*0.38, cy-rBody-1.6*tScale, flangeW, 2*rBody+3.2*tScale)
		doc.AddCircle(standards.LayerIMLVisible, x0+lS*0.48, cy, math.Min(lS*0.09, rBody*0.36))
		for _, frac := range []float64{0.62, 0.74, 0.86} {
			sx := x0 + lS*frac
			doc.AddLine(standards.LayerIMLVisible, sx, cy-rBody*0.85, sx, cy+rBody*0.85)
		}
		doc.AddLine(standards.LayerHidden, x0+lS*0.38, cy+rBody-tS, x0+lS, cy+rBody-tS)
		doc.AddLine(standards.LayerHidden, x0+lS*0.38, cy-rBody+tS, x0+lS, cy-rBody+tS)

	case "fuel":
		// Aerospace fuel tank / bladder: chamfered end caps, internal anti-slosh baffles with
		// circular transfer holes, submerged boost pump canister & top gravity fill port boss.
		ch := math.Min(lS*0.08, halfH*0.35)
		profile := []math3d.Vec2{
			{X: x0 + ch, Y: y0 + hS},
			{X: x0 + lS - ch, Y: y0 + hS},
			{X: x0 + lS, Y: y0 + hS - ch},
			{X: x0 + lS, Y: y0 + ch},
			{X: x0 + lS - ch, Y: y0},
			{X: x0 + ch, Y: y0},
			{X: x0, Y: y0 + ch},
			{X: x0, Y: y0 + hS - ch},
		}
		doc.AddPolyline(standards.LayerOMLVisible, profile, true)
		// Top gravity fill port boss + submerged boost pump canister.
		doc.AddRect(standards.LayerIMLVisible, x0+lS*0.32, y0+hS, lS*0.09, math.Max(2.2*tScale, hS*0.10))
		doc.AddRect(standards.LayerHidden, x0+lS*0.56, y0+tS, lS*0.12, hS*0.42)
		// Internal anti-slosh baffles (dashed) with circular fuel transfer holes.
		for _, frac := range []float64{0.25, 0.50, 0.75} {
			sx := x0 + lS*frac
			doc.AddLine(standards.LayerHidden, sx, y0+tS, sx, y0+hS-tS)
			doc.AddCircle(standards.LayerHidden, sx, cy, math.Max(1.6*tScale, halfH*0.18))
		}
		doc.AddRect(standards.LayerIMLVisible, x0+lS*0.18, y0-1.5*tScale, flangeW, hS+3.0*tScale)
		doc.AddRect(standards.LayerIMLVisible, x0+lS*0.78, y0-1.5*tScale, flangeW, hS+3.0*tScale)
		doc.AddLine(standards.LayerHidden, x0+ch, y0+tS, x0+lS-ch, y0+tS)
		doc.AddLine(standards.LayerHidden, x0+ch, y0+hS-tS, x0+lS-ch, y0+hS-tS)

	case "gear":
		// Landing gear assembly: oleo-pneumatic shock strut, telescoping chrome piston,
		// scissor torque link, diagonal drag brace, axle & twin wheels/tires.
		strutX := x0 + lS*0.50
		strutW := math.Max(4.0*tScale, lS*0.14)
		// Upper trunnion & outer oleo cylinder.
		doc.AddRect(standards.LayerOMLVisible, strutX-0.5*strutW, cy, strutW, halfH*0.95)
		// Lower chrome piston rod.
		doc.AddRect(standards.LayerOMLVisible, strutX-0.30*strutW, y0+halfH*0.36, 0.60*strutW, halfH*0.64)
		// Scissor torque link.
		doc.AddPolyline(standards.LayerIMLVisible, []math3d.Vec2{
			{X: strutX + 0.5*strutW, Y: cy + halfH*0.12},
			{X: strutX + strutW*1.25, Y: cy - halfH*0.18},
			{X: strutX + 0.30*strutW, Y: cy - halfH*0.48},
		}, false)
		// Diagonal drag brace.
		doc.AddLine(standards.LayerIMLVisible, strutX-0.5*strutW, cy+halfH*0.25, x0+lS*0.15, y0+hS*0.92)
		// Twin wheel/tire circles & axle at bottom.
		wheelR := math.Min(halfH*0.42, lS*0.22)
		doc.AddCircle(standards.LayerOMLVisible, strutX, y0+wheelR, wheelR)
		doc.AddCircle(standards.LayerIMLVisible, strutX, y0+wheelR, wheelR*0.52)
		doc.AddCircle(standards.LayerIMLVisible, strutX, y0+wheelR, wheelR*0.20)

	case "actuator":
		// EHA flight-control actuator: hydraulic cylinder body, telescoping piston rod,
		// clevis mounting eyes at both ends, servo valve block & hydraulic ports.
		eyeR := math.Min(halfH*0.42, lS*0.09)
		// Left & right clevis eyes with pin bores.
		doc.AddCircle(standards.LayerOMLVisible, x0+eyeR, cy, eyeR)
		doc.AddCircle(standards.LayerIMLVisible, x0+eyeR, cy, eyeR*0.46)
		doc.AddCircle(standards.LayerOMLVisible, x0+lS-eyeR, cy, eyeR)
		doc.AddCircle(standards.LayerIMLVisible, x0+lS-eyeR, cy, eyeR*0.46)
		// Cylinder housing + servo manifold block.
		doc.AddRect(standards.LayerOMLVisible, x0+eyeR*2.0, cy-halfH*0.62, lS*0.52, halfH*1.24)
		doc.AddRect(standards.LayerIMLVisible, x0+eyeR*2.0+lS*0.12, cy+halfH*0.62, lS*0.26, halfH*0.32)
		// Telescoping piston rod.
		doc.AddRect(standards.LayerOMLVisible, x0+eyeR*2.0+lS*0.52, cy-halfH*0.22, lS-eyeR*4.0-lS*0.52, halfH*0.44)
		doc.AddLine(standards.LayerHidden, x0+eyeR*2.0+lS*0.08, cy+halfH*0.44, x0+eyeR*2.0+lS*0.48, cy+halfH*0.44)
		doc.AddLine(standards.LayerHidden, x0+eyeR*2.0+lS*0.08, cy-halfH*0.44, x0+eyeR*2.0+lS*0.48, cy-halfH*0.44)

	default:
		// General rectangular aerospace chassis with mounting flanges, stiffening ribs & hidden inner walls.
		doc.AddRect(standards.LayerOMLVisible, x0, y0, lS, hS)
		doc.AddRect(standards.LayerIMLVisible, x0+lS*0.12, y0-2.0*tScale, flangeW, hS+4.0*tScale)
		doc.AddRect(standards.LayerIMLVisible, x0+lS*0.82, y0-2.0*tScale, flangeW, hS+4.0*tScale)
		doc.AddLine(standards.LayerIMLVisible, x0+lS*0.35, y0, x0+lS*0.35, y0+hS)
		doc.AddLine(standards.LayerIMLVisible, x0+lS*0.65, y0, x0+lS*0.65, y0+hS)
		doc.AddLine(standards.LayerHidden, x0, y0+tS, x0+lS, y0+tS)
		doc.AddLine(standards.LayerHidden, x0, y0+hS-tS, x0+lS, y0+hS-tS)
	}
}

// selectDensePartScale chooses a fine ISO engineering scale so per-part orthographic
// views fill ~90% of their allocated sheet box without huge empty margins.
func selectDensePartScale(dimXMM, dimYMM, availWMM, availHMM float64) float64 {
	scales := []float64{
		2.0, 1.5, 1.0, 0.8, 0.6, 0.5, 0.4, 1.0 / 3.0, 0.25, 0.2,
		1.0 / 6.0, 0.125, 0.1, 1.0 / 12.0, 1.0 / 15.0, 0.05, 0.04,
		1.0 / 30.0, 0.025, 0.02, 1.0 / 60.0, 1.0 / 75.0, 0.01, 0.005,
	}
	req := math.Min(availWMM/math.Max(10.0, dimXMM), availHMM/math.Max(10.0, dimYMM)) * 0.92
	for _, s := range scales {
		if s <= req {
			return s
		}
	}
	return scales[len(scales)-1]
}

func evalBulkheadZAtX(metrics []bulkheadMetrics, xMM float64) (float64, float64) {
	if len(metrics) == 0 {
		return -200, 200
	}
	for i := 0; i < len(metrics)-1; i++ {
		a, b := metrics[i], metrics[i+1]
		if xMM >= a.stationXMM-1e-3 && xMM <= b.stationXMM+1e-3 {
			dx := b.stationXMM - a.stationXMM
			t := 0.0
			if math.Abs(dx) > 1e-6 {
				t = clampFloat((xMM-a.stationXMM)/dx, 0, 1)
			}
			return lerp(a.zMinMM, b.zMinMM, t), lerp(a.zMaxMM, b.zMaxMM, t)
		}
	}
	last := metrics[len(metrics)-1]
	return last.zMinMM, last.zMaxMM
}

func evalBulkheadWAtX(metrics []bulkheadMetrics, xMM float64) float64 {
	if len(metrics) == 0 {
		return 400
	}
	for i := 0; i < len(metrics)-1; i++ {
		a, b := metrics[i], metrics[i+1]
		if xMM >= a.stationXMM-1e-3 && xMM <= b.stationXMM+1e-3 {
			dx := b.stationXMM - a.stationXMM
			t := 0.0
			if math.Abs(dx) > 1e-6 {
				t = clampFloat((xMM-a.stationXMM)/dx, 0, 1)
			}
			return lerp(a.widthMM, b.widthMM, t)
		}
	}
	return metrics[len(metrics)-1].widthMM
}

func sortedFuselageSections(in []model.FuselageSection) []model.FuselageSection {
	out := make([]model.FuselageSection, len(in))
	copy(out, in)
	sort.SliceStable(out, func(i, j int) bool {
		return finiteOr(out[i].StationX, 0) < finiteOr(out[j].StationX, 0)
	})
	return out
}

func sampleFuselageCrossSectionMM(f model.FuselageSpec, s model.FuselageSection, nPts int) ([]math3d.Vec2, bool) {
	if len(s.ContourYZ) >= 3 {
		pts := make([]math3d.Vec2, 0, len(s.ContourYZ))
		for _, p := range s.ContourYZ {
			pts = append(pts, math3d.Vec2{X: finiteOr(p[0], 0) * 1000.0, Y: finiteOr(p[1], 0) * 1000.0})
		}
		open, _, _ := f.EffectiveOpenArc(s)
		return pts, !open
	}

	hw := 0.5 * math.Max(0, finiteOr(s.Width, 0)*1000.0)
	hh := 0.5 * math.Max(0, finiteOr(s.Height, 0)*1000.0)
	if hw <= 1e-3 && hh <= 1e-3 {
		return nil, false
	}
	if nPts < 16 {
		nPts = 32
	}

	expTop := finiteOr(s.ExpTop, 2.0)
	if expTop <= 0.1 {
		expTop = 2.0
	}
	expBot := finiteOr(s.ExpBot, 2.0)
	if expBot <= 0.1 {
		expBot = 2.0
	}

	open, startDeg, endDeg := f.EffectiveOpenArc(s)
	startRad := startDeg * math.Pi / 180.0
	endRad := endDeg * math.Pi / 180.0
	if !open {
		startRad = 0
		endRad = 2.0 * math.Pi
	}

	count := nPts
	if open {
		count = nPts + 1
	}
	pts := make([]math3d.Vec2, 0, count)
	for i := 0; i < count; i++ {
		var theta float64
		if open {
			theta = startRad + (endRad-startRad)*float64(i)/float64(count-1)
		} else {
			theta = startRad + (endRad-startRad)*float64(i)/float64(count)
		}
		ct := math.Cos(theta)
		st := math.Sin(theta)
		nExp := expTop
		if st < 0 {
			nExp = expBot
		}
		p := 2.0 / nExp
		y := hw * math.Copysign(math.Pow(math.Abs(ct), p), ct)
		z := hh * math.Copysign(math.Pow(math.Abs(st), p), st)
		pts = append(pts, math3d.Vec2{X: finiteOr(y, 0), Y: finiteOr(z, 0)})
	}
	return pts, !open
}

func polylinePerimeterAndArea(pts []math3d.Vec2, closed bool) (float64, float64) {
	if len(pts) < 2 {
		return 0, 0
	}
	perim := 0.0
	area2 := 0.0
	for i := 0; i < len(pts)-1; i++ {
		a, b := pts[i], pts[i+1]
		perim += math.Hypot(b.X-a.X, b.Y-a.Y)
		area2 += a.X*b.Y - b.X*a.Y
	}
	if len(pts) >= 3 {
		a, b := pts[len(pts)-1], pts[0]
		if closed {
			perim += math.Hypot(b.X-a.X, b.Y-a.Y)
		}
		area2 += a.X*b.Y - b.X*a.Y
		return perim, 0.5 * math.Abs(area2)
	}
	return perim, 0
}

func evaluateWingStations(w model.WingSpec, frontSparFrac, rearSparFrac float64) []wingStationMetrics {
	if len(w.Sections) == 0 {
		return nil
	}
	out := make([]wingStationMetrics, 0, len(w.Sections))
	xAcc := finiteOr(w.OriginCAD.X, 0)
	for i, sec := range w.Sections {
		chord := math.Max(0.01, finiteOr(sec.Chord, 1.0))
		if i > 0 {
			prev := w.Sections[i-1]
			ds := finiteOr(sec.SpanY, 0) - finiteOr(prev.SpanY, 0)
			sweepFrac := clampFloat(finiteOr(sec.SweepFrac, 0.0), 0.0, 1.0)
			sweepRad := clampFloat(finiteOr(sec.SweepRad, 0), -1.45, 1.45)
			dxRef := ds * math.Tan(sweepRad)
			prevChord := math.Max(0.01, finiteOr(prev.Chord, 1.0))
			xAcc += dxRef + sweepFrac*(prevChord-chord)
		}
		afSec := sampleAirfoilSection(sec.Airfoil)
		tc := finiteOr(afSec.ThicknessRatio, 0.12)
		if tc <= 0.005 {
			tc = 0.12
		}
		fUp, fLo := airfoilThicknessAtX(afSec, frontSparFrac)
		rUp, rLo := airfoilThicknessAtX(afSec, rearSparFrac)
		chordMM := chord * 1000.0
		code := formatAirfoilLabel(sec.Airfoil)

		out = append(out, wingStationMetrics{
			spanYMM:          finiteOr(sec.SpanY, 0) * 1000.0,
			xLEMM:            xAcc * 1000.0,
			xTEMM:            (xAcc + chord) * 1000.0,
			chordMM:          chordMM,
			sweepDeg:         finiteOr(sec.SweepRad, 0) * 180.0 / math.Pi,
			dihedralDeg:      finiteOr(sec.Dihedral, 0) * 180.0 / math.Pi,
			twistDeg:         (finiteOr(sec.TwistRad, 0) + finiteOr(w.Incidence, 0)) * 180.0 / math.Pi,
			airfoilSpec:      sec.Airfoil,
			airfoilCode:      code,
			thickRatio:       tc,
			tMaxMM:           tc * chordMM,
			frontSparDepthMM: math.Max(1.0, (fUp-fLo)*chordMM),
			rearSparDepthMM:  math.Max(1.0, (rUp-rLo)*chordMM),
		})
	}
	return out
}

func interpolateWingStation(stations []wingStationMetrics, eta float64) wingStationMetrics {
	if len(stations) == 0 {
		return wingStationMetrics{
			chordMM:          1000.0,
			airfoilCode:      "NACA 0012",
			thickRatio:       0.12,
			tMaxMM:           120.0,
			frontSparDepthMM: 100.0,
			rearSparDepthMM:  72.0,
		}
	}
	if len(stations) == 1 || eta <= 0 {
		return stations[0]
	}
	if eta >= 1 {
		return stations[len(stations)-1]
	}
	y0 := stations[0].spanYMM
	y1 := stations[len(stations)-1].spanYMM
	targetY := y0 + eta*(y1-y0)
	for i := 0; i < len(stations)-1; i++ {
		a, b := stations[i], stations[i+1]
		if targetY >= a.spanYMM-1e-6 && targetY <= b.spanYMM+1e-6 {
			dy := b.spanYMM - a.spanYMM
			t := 0.0
			if math.Abs(dy) > 1e-6 {
				t = clampFloat((targetY-a.spanYMM)/dy, 0, 1)
			}
			res := a
			if t >= 0.5 {
				res.airfoilSpec = b.airfoilSpec
				res.airfoilCode = b.airfoilCode
			}
			res.spanYMM = lerp(a.spanYMM, b.spanYMM, t)
			res.xLEMM = lerp(a.xLEMM, b.xLEMM, t)
			res.xTEMM = lerp(a.xTEMM, b.xTEMM, t)
			res.chordMM = lerp(a.chordMM, b.chordMM, t)
			res.sweepDeg = lerp(a.sweepDeg, b.sweepDeg, t)
			res.dihedralDeg = lerp(a.dihedralDeg, b.dihedralDeg, t)
			res.twistDeg = lerp(a.twistDeg, b.twistDeg, t)
			res.thickRatio = lerp(a.thickRatio, b.thickRatio, t)
			res.tMaxMM = lerp(a.tMaxMM, b.tMaxMM, t)
			res.frontSparDepthMM = lerp(a.frontSparDepthMM, b.frontSparDepthMM, t)
			res.rearSparDepthMM = lerp(a.rearSparDepthMM, b.rearSparDepthMM, t)
			return res
		}
	}
	return stations[len(stations)-1]
}

func sampleAirfoilSection(spec model.AirfoilSpec) *airfoil.Section {
	if sec, err := airfoil.FromSpec(spec, 33); err == nil && sec != nil && len(sec.Upper) >= 2 && len(sec.Lower) >= 2 {
		return sec
	}
	return airfoil.NACA4(0, 0, 0.12, 33, true)
}

func airfoilThicknessAtX(sec *airfoil.Section, xFrac float64) (float64, float64) {
	if sec == nil || len(sec.Upper) < 2 || len(sec.Lower) < 2 {
		return 0.05, -0.05
	}
	interp := func(pts []math3d.Vec2, x float64) float64 {
		for i := 0; i < len(pts)-1; i++ {
			if (x >= pts[i].X && x <= pts[i+1].X) || (x <= pts[i].X && x >= pts[i+1].X) {
				dx := pts[i+1].X - pts[i].X
				if math.Abs(dx) < 1e-9 {
					return pts[i].Y
				}
				t := (x - pts[i].X) / dx
				return lerp(pts[i].Y, pts[i+1].Y, t)
			}
		}
		return pts[len(pts)-1].Y
	}
	return interp(sec.Upper, xFrac), interp(sec.Lower, xFrac)
}

func formatAirfoilLabel(spec model.AirfoilSpec) string {
	t := strings.ToUpper(strings.TrimSpace(spec.Type))
	c := strings.ToUpper(strings.TrimSpace(spec.Code))
	if t == "" && c == "" {
		return "NACA 0012"
	}
	if t == "" {
		return "NACA " + c
	}
	if c == "" {
		return t
	}
	return t + " " + c
}

func computeRibPitchMM(semiSpanMM float64) float64 {
	switch {
	case semiSpanMM < 1200.0:
		return 150.0
	case semiSpanMM < 3500.0:
		return 300.0
	case semiSpanMM < 8000.0:
		return 450.0
	default:
		return 600.0
	}
}

func buildScheduleEtas(stations []wingStationMetrics, maxRows int) []float64 {
	if maxRows < 3 {
		maxRows = 3
	}
	if len(stations) < 2 {
		return []float64{0.0, 0.5, 1.0}
	}
	y0 := stations[0].spanYMM
	span := math.Max(1.0, stations[len(stations)-1].spanYMM-y0)
	etas := make([]float64, 0, maxRows)
	for _, st := range stations {
		etas = append(etas, clampFloat((st.spanYMM-y0)/span, 0, 1))
	}
	// Ensure at least 7 spanwise rows for shop-floor rib lofting.
	if len(etas) < 7 {
		target := 7
		if target > maxRows {
			target = maxRows
		}
		for i := 1; i < target-1; i++ {
			etas = append(etas, float64(i)/float64(target-1))
		}
	}
	sort.Float64s(etas)
	dedup := make([]float64, 0, len(etas))
	for _, e := range etas {
		if len(dedup) == 0 || math.Abs(e-dedup[len(dedup)-1]) > 0.02 {
			dedup = append(dedup, e)
		}
	}
	if len(dedup) > maxRows {
		idxs := selectEvenlySpacedIndices(len(dedup), maxRows)
		trimmed := make([]float64, len(idxs))
		for i, idx := range idxs {
			trimmed[i] = dedup[idx]
		}
		return trimmed
	}
	return dedup
}

func routeFuelPipes(hw *hardware.HardwareLayout) []fuelPipeRun {
	if hw == nil || len(hw.Items) == 0 {
		return nil
	}
	type node struct {
		id       string
		pos      math3d.Vec3
		thrustKN float64
	}
	tanks := []node{}
	engines := []node{}
	for _, it := range hw.Items {
		centers := it.InstanceCenters()
		for i, c := range centers {
			suffix := ""
			if len(centers) == 2 {
				if i == 0 {
					suffix = "_R"
				} else {
					suffix = "_L"
				}
			}
			n := node{
				id:       it.ID + suffix,
				pos:      math3d.Vec3{X: finiteOr(c.X, 0), Y: finiteOr(c.Y, 0), Z: finiteOr(c.Z, 0)},
				thrustKN: finiteOr(it.ThrustSLkN, 0),
			}
			switch it.Category {
			case hardware.CategoryFuel:
				if isFinite(it.FuelCapacityKg) && it.FuelCapacityKg > 0 {
					tanks = append(tanks, n)
				}
			case hardware.CategoryEngine:
				if !isElectricEngine(it) {
					engines = append(engines, n)
				}
			}
		}
	}
	if len(tanks) == 0 || len(engines) == 0 {
		return nil
	}

	runs := make([]fuelPipeRun, 0, len(tanks)*len(engines))
	pipeIdx := 0
	for _, tank := range tanks {
		for _, eng := range engines {
			pipeIdx++
			// Orthogonal spine-routed plumbing path: tank -> axial spine -> engine Y/Z -> engine.
			wp1 := tank.pos
			wp2 := math3d.Vec3{X: tank.pos.X, Y: 0.5 * (tank.pos.Y + eng.pos.Y), Z: tank.pos.Z}
			wp3 := math3d.Vec3{X: eng.pos.X, Y: wp2.Y, Z: tank.pos.Z}
			wp4 := math3d.Vec3{X: eng.pos.X, Y: eng.pos.Y, Z: eng.pos.Z}
			wps := []math3d.Vec3{wp1, wp2, wp3, wp4}

			lenM := 0.0
			for i := 0; i < len(wps)-1; i++ {
				d := wps[i+1].Sub(wps[i])
				lenM += math.Sqrt(d.X*d.X + d.Y*d.Y + d.Z*d.Z)
			}
			odMM := 12.7
			if eng.thrustKN >= 20.0 {
				odMM = 25.4
			} else if eng.thrustKN >= 5.0 {
				odMM = 19.05
			}
			runs = append(runs, fuelPipeRun{
				id:         fmt.Sprintf("FP-%02d", pipeIdx),
				fromID:     tank.id,
				toID:       eng.id,
				odMM:       odMM,
				cutLenMM:   lenM * 1000.0,
				waypointsM: wps,
			})
		}
	}
	return runs
}

func isElectricEngine(it hardware.HardwareItem) bool {
	s := strings.ToLower(it.ID + " " + it.CatalogID + " " + it.Name)
	if strings.Contains(s, "electric") || strings.Contains(s, "edf") || strings.Contains(s, "brushless") || strings.Contains(s, "e_motor") {
		return true
	}
	if entry, ok := hardware.Lookup(it.CatalogID); ok {
		notes := strings.ToLower(entry.Name + " " + entry.Notes)
		if entry.TSFCDry == 0 && entry.TSFCAB == 0 && strings.Contains(notes, "electric") {
			return true
		}
	}
	return false
}
