// Package geombridge connects Aperture's parametric CAD kernel (pkg/geom) and
// immutable model (pkg/model) directly to the multi-fidelity aerodynamics
// solvers (L0, L1, L2, L3, High-Speed) and AeroDB builder.
package geombridge

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/aero/db"
	"github.com/NullPunktsystems/Aperture/pkg/aero/highspeed"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l0"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l2"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l3"
	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

// FlowCondition specifies a single aerodynamic evaluation point.
type FlowCondition struct {
	Mach       float64
	AltitudeM  float64
	AlphaRad   float64
	BetaRad    float64
	Controls   [model.NumControlSlots]float64
	HeightAGL  float64
	RunL3Panel bool // Optional L3 thick-body Cp solve
}

// AircraftAeroReport bundles multi-fidelity aero results and visualization buffers.
type AircraftAeroReport struct {
	CL, CD, CD0, CDBase, CDi, CDWave, CY float64
	Cl, Cm, Cn                           float64
	OswaldE                      float64
	L0                           l0.Result
	L2                           *l2.Solution
	L3                           *l3.Solution
	Transonic                    *highspeed.TransonicResult
	Polhamus                     *highspeed.PolhamusResult
	FieldMesh                    *aero.AeroFieldMesh
	SpanLoad                     aero.SpanLoad
	VLMMesh                      *aero.VLMMesh
	VLMSolver                    *l2.Solver `json:"-"`
}

// BuildEvaluatedGeometry evaluates all wings and fuselages of an AircraftModel.
func BuildEvaluatedGeometry(m *model.AircraftModel) ([]*component.EvaluatedWing, []*component.EvaluatedFuselage, error) {
	if m == nil {
		return nil, nil, errors.New("geombridge: nil AircraftModel")
	}
	wings := make([]*component.EvaluatedWing, 0, len(m.Geometry.Wings))
	for _, ws := range m.Geometry.Wings {
		ew, err := component.EvaluateWing(ws, 33)
		if err != nil {
			return nil, nil, fmt.Errorf("wing %q: %w", ws.ID, err)
		}
		wings = append(wings, ew)
	}
	fuses := make([]*component.EvaluatedFuselage, 0, len(m.Geometry.Fuselages))
	for _, fs := range m.Geometry.Fuselages {
		ef, err := component.EvaluateFuselage(fs, 24)
		if err != nil {
			return nil, nil, fmt.Errorf("fuselage %q: %w", fs.ID, err)
		}
		fuses = append(fuses, ef)
		if ef.Mirror != nil {
			fuses = append(fuses, ef.Mirror)
		}
	}
	return wings, fuses, nil
}

// BuildL0Config translates evaluated aircraft geometry into a Level-0 drag buildup config.
func BuildL0Config(m *model.AircraftModel, wings []*component.EvaluatedWing, fuses []*component.EvaluatedFuselage) l0.Config {
	sRef := m.Ref.SRef
	if sRef <= 0 {
		for _, ew := range wings {
			if ew.Spec.Role == "main_wing" || ew.Spec.Role == "wing" {
				sRef += ew.Metrics.PlanformArea
			}
		}
		if sRef <= 0 {
			for _, ew := range wings {
				sRef += ew.Metrics.PlanformArea
			}
		}
	}
	cfg := l0.Config{
		SRef:             sRef,
		AspectRatio:      6.0,
		ExposedAreaRatio: 0.88,
		AirfoilClMax2D:   1.5,
		LeakProtFrac:     0.06,
	}
	netWetByID := compgeomNetWetAreas(m)
	for _, ew := range wings {
		kind := l0.CompTail
		q := 1.04
		surfSweep := 0.0
		if len(ew.Spec.Sections) > 1 {
			surfSweep = ew.Spec.Sections[1].SweepRad
		}
		if ew.Spec.Role == "main_wing" || ew.Spec.Role == "wing" {
			kind = l0.CompWing
			q = 1.0
			if ew.Metrics.AspectRatio > 0 {
				cfg.AspectRatio = ew.Metrics.AspectRatio
			}
			if len(ew.Spec.Sections) > 1 {
				cfg.SweepQuarterC = surfSweep
				cfg.SweepLE = surfSweep
			}
		}
		tc := 0.12
		if len(ew.Stations) > 0 && ew.Stations[0].Airfoil != nil && ew.Stations[0].Airfoil.ThicknessRatio > 0 {
			tc = ew.Stations[0].Airfoil.ThicknessRatio
		}
		wingWet := ew.Metrics.WetArea
		if netW, ok := netWetByID[ew.Spec.ID]; ok && netW >= 0 {
			wingWet = netW
		}
		cfg.Components = append(cfg.Components, l0.ComponentSpec{
			Name:          ew.Spec.ID,
			Kind:          kind,
			WetArea:       wingWet,
			CharLength:    math.Max(0.05, ew.Metrics.MAC),
			ThickRatio:    tc,
			MaxThickXC:    0.30,
			SweepMaxThick: surfSweep,
			LaminarFrac:   0.15,
			InterferenceQ: q,
		})
	}
	for i, ef := range fuses {
		dEq := math.Sqrt(4.0 * math.Max(1e-3, ef.MaxArea) / math.Pi)
		fineness := ef.Length / math.Max(0.1, dEq)
		cfg.FuseMaxArea = math.Max(cfg.FuseMaxArea, ef.MaxArea)
		if m.Ref.BRef > 0 {
			cfg.FuseDiamToSpan = math.Max(cfg.FuseDiamToSpan, dEq/m.Ref.BRef)
		}
		name := ef.Spec.ID
		if name == "" {
			name = ef.Spec.Name
		}
		if name == "" {
			name = "fuselage"
		}
		wetArea := ef.WetArea
		if netF, ok := netWetByID[ef.Spec.ID]; ok && netF >= 0 {
			if ef.Spec.Symmetric && math.Abs(ef.Spec.OriginCAD.Y) > 1e-4 {
				wetArea = netF * 0.5
			} else {
				wetArea = netF
			}
		}
		interferenceQ := 1.0
		role := strings.ToLower(strings.TrimSpace(ef.Spec.Role))
		isSecondary := i > 0 || (role != "" && role != "fuselage")
		if isSecondary && i > 0 {
			wetArea = math.Min(wetArea, exposedFuselageWetArea(ef, fuses[:i]))
			interferenceQ = 1.05
		}
		cfg.Components = append(cfg.Components, l0.ComponentSpec{
			Name:          name,
			Kind:          l0.CompFuselage,
			WetArea:       wetArea,
			CharLength:    math.Max(0.05, ef.Length),
			FinenessRatio: fineness,
			InterferenceQ: interferenceQ,
		})
	}
	return cfg
}

// exposedFuselageWetArea integrates only the portion of ef's surface quads whose
// centroids lie outside all earlier fuselage envelopes, preventing multi-body
// overlap double/triple-counting of buried skin.
func exposedFuselageWetArea(ef *component.EvaluatedFuselage, earlier []*component.EvaluatedFuselage) float64 {
	if ef == nil || len(ef.Rings) < 2 {
		return 0
	}
	if len(earlier) == 0 {
		return ef.WetArea
	}
	var exposed float64
	for i := 1; i < len(ef.Rings); i++ {
		r0, r1 := ef.Rings[i-1], ef.Rings[i]
		nSeg := len(r0.Ring3D) - 1
		if nSeg <= 0 || len(r1.Ring3D) != len(r0.Ring3D) {
			continue
		}
		for j := 0; j < nSeg; j++ {
			p00, p01 := r0.Ring3D[j], r0.Ring3D[j+1]
			p10, p11 := r1.Ring3D[j], r1.Ring3D[j+1]
			c := math3d.Vec3{
				X: 0.25 * (p00.X + p01.X + p10.X + p11.X),
				Y: 0.25 * (p00.Y + p01.Y + p10.Y + p11.Y),
				Z: 0.25 * (p00.Z + p01.Z + p10.Z + p11.Z),
			}
			buried := false
			for _, prev := range earlier {
				if pointInsideEvaluatedFuselage(prev, c) {
					buried = true
					break
				}
			}
			if !buried {
				e1 := p10.Sub(p00)
				e2 := p01.Sub(p00)
				e3 := p11.Sub(p10)
				e4 := p01.Sub(p11)
				exposed += 0.5*e1.Cross(e2).Norm() + 0.5*e3.Cross(e4).Norm()
			}
		}
	}
	return exposed
}

func pointInsideEvaluatedFuselage(prev *component.EvaluatedFuselage, pt math3d.Vec3) bool {
	if prev == nil || len(prev.Rings) < 2 {
		return false
	}
	ox := prev.Spec.OriginCAD.X
	xMin := ox + prev.Rings[0].StationX
	xMax := ox + prev.Rings[len(prev.Rings)-1].StationX
	if pt.X < xMin-1e-6 || pt.X > xMax+1e-6 {
		return false
	}
	idx := 0
	for k := 0; k < len(prev.Rings)-1; k++ {
		x0 := ox + prev.Rings[k].StationX
		x1 := ox + prev.Rings[k+1].StationX
		if pt.X >= x0-1e-9 && pt.X <= x1+1e-9 {
			idx = k
			break
		}
	}
	r0, r1 := prev.Rings[idx], prev.Rings[idx+1]
	if len(r0.Ring3D) < 3 || len(r0.Ring3D) != len(r1.Ring3D) {
		return false
	}
	dx := r1.StationX - r0.StationX
	t := 0.0
	if math.Abs(dx) > 1e-9 {
		t = (pt.X - (ox + r0.StationX)) / dx
		if t < 0 {
			t = 0
		} else if t > 1 {
			t = 1
		}
	}
	n := len(r0.Ring3D)
	inside := false
	for j := 0; j < n; j++ {
		k := (j + 1) % n
		y0 := r0.Ring3D[j].Y + t*(r1.Ring3D[j].Y-r0.Ring3D[j].Y)
		z0 := r0.Ring3D[j].Z + t*(r1.Ring3D[j].Z-r0.Ring3D[j].Z)
		y1 := r0.Ring3D[k].Y + t*(r1.Ring3D[k].Y-r0.Ring3D[k].Y)
		z1 := r0.Ring3D[k].Z + t*(r1.Ring3D[k].Z-r0.Ring3D[k].Z)
		if (z0 > pt.Z) != (z1 > pt.Z) {
			yCross := y0 + (pt.Z-z0)*(y1-y0)/(z1-z0)
			if pt.Y < yCross {
				inside = !inside
			}
		}
	}
	return inside
}

func mainWingThickRatio(wings []*component.EvaluatedWing) float64 {
	for _, ew := range wings {
		if ew.Spec.Role == "main_wing" || ew.Spec.Role == "wing" {
			if len(ew.Stations) > 0 && ew.Stations[0].Airfoil != nil && ew.Stations[0].Airfoil.ThicknessRatio > 0 {
				return ew.Stations[0].Airfoil.ThicknessRatio
			}
		}
	}
	return 0.09
}

// EffectiveControls returns m.Geometry.Controls augmented with synthesized
// ControlSurfaceSpec entries for any wing that enables ControlResponses
// (TrailingEdge or LeadingEdge) without explicit Geometry.Controls covering it.
func EffectiveControls(m *model.AircraftModel) []model.ControlSurfaceSpec {
	if m == nil {
		return nil
	}
	out := make([]model.ControlSurfaceSpec, 0, len(m.Geometry.Controls)+len(m.Geometry.Wings)*2)
	out = append(out, m.Geometry.Controls...)
	hasExplicit := make(map[string]bool, len(m.Geometry.Controls))
	for _, c := range m.Geometry.Controls {
		hasExplicit[c.ParentID] = true
	}
	const eps = 1e-4
	for idx, w := range m.Geometry.Wings {
		parentID := w.ID
		if parentID == "" {
			parentID = w.Name
		}
		if parentID == "" {
			parentID = fmt.Sprintf("wing_%d", idx)
		}
		if hasExplicit[w.ID] || (w.Name != "" && hasExplicit[w.Name]) || (w.Role != "" && hasExplicit[w.Role]) {
			continue
		}
		r := w.ControlResponses
		if r.TrailingEdge {
			hasPitch := math.Abs(r.Pitch) > eps
			hasRoll := math.Abs(r.Roll) > eps
			hasYaw := math.Abs(r.Yaw) > eps
			hasFlap := r.Flap > eps
			switch {
			case hasPitch && hasRoll && w.Symmetric:
				out = append(out,
					model.ControlSurfaceSpec{
						ID: parentID + "_elevon_l", ParentID: parentID, Type: "elevon",
						Slot: model.SlotLeftElevon, EtaIn: 0.20, EtaOut: 0.92,
						HingeFracIn: 0.72, HingeFracOut: 0.72,
						MinDeflRad: -0.52, MaxDeflRad: 0.52, Symmetric: false, AntiSym: false,
					},
					model.ControlSurfaceSpec{
						ID: parentID + "_elevon_r", ParentID: parentID, Type: "elevon",
						Slot: model.SlotRightElevon, EtaIn: 0.20, EtaOut: 0.92,
						HingeFracIn: 0.72, HingeFracOut: 0.72,
						MinDeflRad: -0.52, MaxDeflRad: 0.52, Symmetric: false, AntiSym: false,
					},
				)
			case hasPitch && hasYaw && w.Symmetric:
				out = append(out, model.ControlSurfaceSpec{
					ID: parentID + "_ruddervator", ParentID: parentID, Type: "ruddervator",
					Slot: model.SlotAux0, EtaIn: 0.08, EtaOut: 0.95,
					HingeFracIn: 0.70, HingeFracOut: 0.70,
					MinDeflRad: -0.52, MaxDeflRad: 0.52, Symmetric: true, AntiSym: false,
				})
			case hasPitch:
				slot := model.SlotElevator
				typ := "elevator"
				if strings.EqualFold(w.Role, "canard") {
					slot = model.SlotCanard
					typ = "canard"
				}
				out = append(out, model.ControlSurfaceSpec{
					ID: parentID + "_" + typ, ParentID: parentID, Type: typ,
					Slot: slot, EtaIn: 0.08, EtaOut: 0.95,
					HingeFracIn: 0.72, HingeFracOut: 0.72,
					MinDeflRad: -0.52, MaxDeflRad: 0.52, Symmetric: w.Symmetric,
				})
			case hasRoll:
				out = append(out, model.ControlSurfaceSpec{
					ID: parentID + "_aileron", ParentID: parentID, Type: "aileron",
					Slot: model.SlotAileron, EtaIn: 0.50, EtaOut: 0.95,
					HingeFracIn: 0.74, HingeFracOut: 0.74,
					MinDeflRad: -0.45, MaxDeflRad: 0.45, Symmetric: w.Symmetric, AntiSym: true,
				})
			case hasYaw:
				out = append(out, model.ControlSurfaceSpec{
					ID: parentID + "_rudder", ParentID: parentID, Type: "rudder",
					Slot: model.SlotRudder, EtaIn: 0.08, EtaOut: 0.95,
					HingeFracIn: 0.70, HingeFracOut: 0.70,
					MinDeflRad: -0.52, MaxDeflRad: 0.52, Symmetric: w.Symmetric,
				})
			case hasFlap:
				out = append(out, model.ControlSurfaceSpec{
					ID: parentID + "_flap", ParentID: parentID, Type: "flap",
					Slot: model.SlotFlap, EtaIn: 0.08, EtaOut: 0.55,
					HingeFracIn: 0.75, HingeFracOut: 0.75,
					MinDeflRad: 0.0, MaxDeflRad: 0.70, Symmetric: w.Symmetric,
				})
			}
		}
		if r.LeadingEdge {
			out = append(out, model.ControlSurfaceSpec{
				ID: parentID + "_slat", ParentID: parentID, Type: "slat",
				Slot: model.SlotSlat, EtaIn: 0.12, EtaOut: 0.92,
				HingeFracIn: 0.18, HingeFracOut: 0.18,
				MinDeflRad: 0.0, MaxDeflRad: 0.45, Symmetric: w.Symmetric,
			})
		}
	}
	return out
}

// ConvertVLMMesh converts pkg/geom/mesh.VLMMesh into pkg/aero.VLMMesh with ControlSlot tagging.
func ConvertVLMMesh(m *model.AircraftModel, gm *mesh.VLMMesh) *aero.VLMMesh {
	if m == nil || gm == nil {
		return &aero.VLMMesh{}
	}
	out := &aero.VLMMesh{
		Name:   m.Meta.Name,
		Ref:    m.Ref,
		Panels: make([]aero.VLMPanel, len(gm.Panels)),
	}
	effCtrls := EffectiveControls(m)
	// Map ControlSurfaceID -> ControlSurfaceSpec
	ctrlByID := make(map[string]model.ControlSurfaceSpec, len(effCtrls))
	for _, c := range effCtrls {
		ctrlByID[c.ID] = c
	}

	// Track unique spanwise strips (collision-free for vertical/canted tails at constant Y).
	stripIDs := make(map[[3]int]int)
	nextStrip := 0
	for i, p := range gm.Panels {
		yMid := 0.5 * (p.BoundA.Y + p.BoundB.Y)
		var key [3]int
		if p.SpanStripIdx > 0 {
			key = [3]int{int(p.SurfaceID), p.SpanStripIdx, 0}
		} else {
			zMid := 0.5 * (p.BoundA.Z + p.BoundB.Z)
			key = [3]int{int(p.SurfaceID), int(math.Round(yMid * 100.0)), int(math.Round(zMid * 100.0))}
		}
		sIdx, ok := stripIDs[key]
		if !ok {
			sIdx = nextStrip
			stripIDs[key] = sIdx
			nextStrip++
		}
		slot := -1
		gain := 1.0
		if ctrl, ok := ctrlByID[p.ControlSurfaceID]; ok {
			slot = int(ctrl.Slot)
			ctrlType := strings.ToLower(strings.TrimSpace(ctrl.Type))
			switch {
			case ctrlType == "elevon":
				if yMid < 0 {
					slot = int(model.SlotLeftElevon)
				} else {
					slot = int(model.SlotRightElevon)
				}
				gain = 1.0
			case ctrlType == "ruddervator":
				if yMid < 0 {
					slot = int(model.SlotAux0)
				} else {
					slot = int(model.SlotAux1)
				}
				gain = 1.0
			case ctrlType == "split_rudder" || ctrlType == "drag_rudder" || ctrlType == "split_drag_rudder":
				if yMid < 0 {
					slot = int(model.SlotLeftSpoiler)
				} else {
					slot = int(model.SlotRightSpoiler)
				}
				gain = 1.0
			case ctrl.Slot == model.SlotRudder:
				// +delta_r = TE left (Cn_dr < 0): right/centerline fin uses -1, left V-tail fin uses +1.
				if yMid < -1e-3 {
					gain = 1.0
				} else {
					gain = -1.0
				}
			case ctrl.AntiSym || ctrl.Slot == model.SlotAileron:
				// +delta_a = right TE down / left TE up (Cl_da < 0).
				if yMid < 0 {
					gain = -1.0
				}
			}
		}
		hAxis := p.HingeLine[1].Sub(p.HingeLine[0]).Normalized()
		if hAxis.NormSq() == 0 {
			hAxis = math3d.Vec3{X: 0, Y: 1, Z: 0}
		}
		out.Panels[i] = aero.VLMPanel{
			SurfaceID:      int(p.SurfaceID),
			SpanIdx:        sIdx,
			P0:             p.P0,
			P1:             p.P1,
			P2:             p.P2,
			P3:             p.P3,
			BoundA:         p.BoundA,
			BoundB:         p.BoundB,
			Collocation:    p.Collocation,
			Normal:         p.Normal,
			Area:           p.Area,
			Chord:          p.Chord,
			Span:           p.BoundB.Sub(p.BoundA).Norm(),
			ControlSlot:    slot,
			ControlGain:    gain,
			HingePoint:     p.HingeLine[0],
			HingeAxis:      hAxis,
			IsTrailingEdge: p.WakeTEIdx >= 0,
		}
	}
	out.NumStrips = nextStrip
	return out
}

// EvaluateAircraftAero runs the full multi-fidelity pipeline (geom -> L0 + L2 + HighSpeed + optional L3)
// on an AircraftModel and returns combined coefficients, derivatives, and 3D visualization buffers.
func EvaluateAircraftAero(ctx context.Context, m *model.AircraftModel, flow FlowCondition) (*AircraftAeroReport, error) {
	for _, v := range []float64{flow.Mach, flow.AltitudeM, flow.AlphaRad, flow.BetaRad, flow.HeightAGL} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return nil, errors.New("geombridge: non-finite FlowCondition input")
		}
	}
	wings, fuses, err := BuildEvaluatedGeometry(m)
	if err != nil {
		return nil, err
	}
	st := atmo.DefaultISA().Sample(flow.AltitudeM)
	l0Cfg := BuildL0Config(m, wings, fuses)
	if len(wings) == 0 || l0Cfg.SRef <= 1e-6 {
		return &AircraftAeroReport{}, nil
	}
	l0Res := l0.Compute(l0Cfg, flow.Mach, st)

	// Build & solve L2 VLM on all lifting surfaces (main wing, hstab, vstab/vtail) with controls
	gmVLM := mesh.BuildVLMMesh(wings, mesh.VLMConfig{
		NChord:      4,
		NSpanPerSeg: 8,
		CosineChord: true,
		Controls:    EffectiveControls(m),
	})
	aeroVLM := ConvertVLMMesh(m, gmVLM)
	l2Cfg := l2.Config{
		Mach:          math.Min(0.82, flow.Mach),
		Alpha:         flow.AlphaRad,
		Beta:          flow.BetaRad,
		Controls:      flow.Controls,
		HeightAGL:     flow.HeightAGL,
		ComputeDerivs: true,
	}
	l2Solver, err := l2.NewSolver(ctx, aeroVLM, l2Cfg)
	if err != nil {
		return nil, err
	}
	l2Sol, err := l2Solver.SolveConfig(l2Cfg)
	if err != nil {
		return nil, err
	}

	cl := l2Sol.CL
	cdi := l2Sol.CDiTrefftz
	cdWave := 0.0
	cm := l2Sol.Cm

	// Smooth supersonic lift-slope scaling above M > 1.02 using linear supersonic theory
	// (4/beta_sup with finite-aspect-ratio tip correction) blended via C1 smoothstep.
	if flow.Mach > 1.02 {
		scale := supersonicCLScale(flow.Mach, l0Cfg.AspectRatio, l2Sol.Derivs.CLAlpha)
		cl *= scale
		cdi *= scale * scale
	}

	// High-speed transonic / supersonic augmentation (evaluated continuously across Mcr)
	mainTC := mainWingThickRatio(wings)
	tr := highspeed.EvaluateTransonic(flow.Mach, cl, mainTC, l0Cfg.SweepQuarterC, m.Meta.Classification == "airliner")
	var trPtr *highspeed.TransonicResult
	if flow.Mach >= 0.65 || tr.CDWave > 0 || tr.DeltaXacFrac > 0 {
		trPtr = &tr
		cdWave = tr.CDWave
		cm += tr.DeltaCmTuck
	}
	if flow.Mach >= 1.02 && len(fuses) > 0 {
		// Multi-body Eminton-Lord Area Rule wave drag across all fuselages/booms (#101),
		// smoothly blended from transonic Lock wave drag across M in [1.02, 1.18].
		if cdwSup := ComputeMultiBodyWaveDrag(fuses, m.Ref.SRef, flow.Mach); cdwSup > 0 {
			u := math.Max(0.0, math.Min(1.0, (flow.Mach-1.02)/0.16))
			blend := u * u * (3.0 - 2.0*u)
			cdWave = (1.0-blend)*cdWave + blend*math.Max(cdWave, cdwSup)
		}
	}

	// Fighter high-AoA Polhamus vortex lift augmentation when swept & high alpha
	var polPtr *highspeed.PolhamusResult
	if l0Cfg.SweepLE > 35.0*math.Pi/180.0 && math.Abs(flow.AlphaRad) > 10.0*math.Pi/180.0 {
		pol := highspeed.PolhamusVortexLift(flow.AlphaRad, math.Max(1.5, l2Sol.Derivs.CLAlpha), 2.8, l0Cfg.SweepLE)
		polPtr = &pol
		cl = pol.CLTotal
		cdi = pol.CDi
	}

	// Build 3D AeroFieldMesh (from L3 if requested, else from VLM panels)
	var l3Sol *l3.Solution
	var fieldMesh *aero.AeroFieldMesh
	if flow.RunL3Panel && len(wings) > 0 {
		wingPM := mergePanelMeshes(mesh.BuildFullWingMeshes(wings[0], 0, 0))
		sol3, err3 := l3.Solve(ctx, wingPM, l3.Config{
			Mach:  math.Min(0.82, flow.Mach),
			Alpha: flow.AlphaRad,
			Beta:  flow.BetaRad,
			Atmo:  st,
			Ref:   m.Ref,
		})
		if err3 == nil {
			l3Sol = sol3
			fieldMesh = sol3.FieldMesh
		}
	}
	if fieldMesh == nil {
		fieldMesh = vlmToAeroFieldMesh(aeroVLM, l2Sol)
	}

	cdBase := ComputeCapBaseDrag(fuses, l0Cfg.SRef, flow.Mach)
	return &AircraftAeroReport{
		CL:        cl,
		CD:        l0Res.CD0Total + cdBase + cdi + cdWave,
		CD0:       l0Res.CD0Total + cdBase,
		CDBase:    cdBase,
		CDi:       cdi,
		CDWave:    cdWave,
		CY:        l2Sol.CY,
		Cl:        l2Sol.Cl,
		Cm:        cm,
		Cn:        l2Sol.Cn,
		OswaldE:   l2Sol.OswaldE,
		L0:        l0Res,
		L2:        l2Sol,
		L3:        l3Sol,
		Transonic: trPtr,
		Polhamus:  polPtr,
		FieldMesh: fieldMesh,
		SpanLoad:  l2Sol.SpanLoad,
		VLMMesh:   aeroVLM,
		VLMSolver: l2Solver,
	}, nil
}

func hasNonFiniteAxis(s []float64) bool {
	for _, v := range s {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return true
		}
	}
	return false
}

// BuildAircraftAeroDB sweeps (machs, alphas, betas) for an AircraftModel and
// returns a zero-allocation real-time *db.AeroDB ready for 6-DOF flight simulation.
func BuildAircraftAeroDB(ctx context.Context, m *model.AircraftModel, altitudeM float64, machs, alphas, betas []float64) (*db.AeroDB, error) {
	if math.IsNaN(altitudeM) || math.IsInf(altitudeM, 0) {
		return nil, errors.New("geombridge: non-finite altitude")
	}
	if len(machs) == 0 || len(alphas) == 0 || len(betas) == 0 {
		return nil, errors.New("geombridge: AeroDB axes must be non-empty")
	}
	if hasNonFiniteAxis(machs) || hasNonFiniteAxis(alphas) || hasNonFiniteAxis(betas) {
		return nil, errors.New("geombridge: non-finite AeroDB axis breakpoint")
	}
	wings, fuses, err := BuildEvaluatedGeometry(m)
	if err != nil {
		return nil, err
	}
	st := atmo.DefaultISA().Sample(altitudeM)
	l0Cfg := BuildL0Config(m, wings, fuses)
	gmVLM := mesh.BuildVLMMesh(wings, mesh.VLMConfig{
		NChord:      3,
		NSpanPerSeg: 6,
		CosineChord: true,
		Controls:    EffectiveControls(m),
	})
	aeroVLM := ConvertVLMMesh(m, gmVLM)

	nM, nA, nB := len(machs), len(alphas), len(betas)
	slab := make([]float64, nM*nA*nB*6)

	rates := db.RateDerivTable{
		CLq: make([]float64, nM), Cmq: make([]float64, nM),
		Clp: make([]float64, nM), Cnp: make([]float64, nM),
		Clr: make([]float64, nM), Cnr: make([]float64, nM),
		CLAlphaDot: make([]float64, nM), CmAlphaDot: make([]float64, nM),
	}
	var ctrls db.ControlDerivTable
	for s := 0; s < model.NumControlSlots; s++ {
		ctrls.CLDelta[s] = make([]float64, nM)
		ctrls.CDDelta[s] = make([]float64, nM)
		ctrls.CmDelta[s] = make([]float64, nM)
		ctrls.CYDelta[s] = make([]float64, nM)
		ctrls.ClDelta[s] = make([]float64, nM)
		ctrls.CnDelta[s] = make([]float64, nM)
		ctrls.ChDelta[s] = make([]float64, nM)
	}

	for iM, mach := range machs {
		l0Res := l0.Compute(l0Cfg, mach, st)
		// Solve VLM once at this Mach with full derivatives
		baseSol, err := l2.Solve(ctx, aeroVLM, l2.Config{
			Mach:          math.Min(0.82, mach),
			Alpha:         0,
			Beta:          0,
			ComputeDerivs: true,
		})
		if err != nil {
			return nil, err
		}
		d := baseSol.Derivs
		rates.CLq[iM], rates.Cmq[iM] = d.CLq, d.Cmq
		rates.Clp[iM], rates.Cnp[iM] = d.Clp, d.Cnp
		rates.Clr[iM], rates.Cnr[iM] = d.Clr, d.Cnr
		rates.CLAlphaDot[iM], rates.CmAlphaDot[iM] = d.CLAlphaDot, d.CmAlphaDot
		for s := 0; s < model.NumControlSlots; s++ {
			ctrls.CLDelta[s][iM] = d.CLDelta[s]
			ctrls.CmDelta[s][iM] = d.CmDelta[s]
			ctrls.CYDelta[s][iM] = d.CYDelta[s]
			ctrls.ClDelta[s][iM] = d.ClDelta[s]
			ctrls.CnDelta[s][iM] = d.CnDelta[s]
			ctrls.ChDelta[s][iM] = d.ChDelta[s]
		}

		mainTC := mainWingThickRatio(wings)
		w56 := computeWave56AeroCoupling(ctx, m, aeroVLM, mach, d.CLAlpha, l0Cfg.AspectRatio, l0Res.CD0Total, mainTC, st)
		// Couple high-lift flap/spoiler increments and landing-gear drag into AeroDB control slots.
		if math.Abs(ctrls.CLDelta[model.SlotFlap][iM]) < 1e-6 && w56.flapCLPerRad != 0 {
			ctrls.CLDelta[model.SlotFlap][iM] = w56.flapCLPerRad
			ctrls.CmDelta[model.SlotFlap][iM] = w56.flapCmPerRad
		}
		ctrls.CDDelta[model.SlotFlap][iM] = math.Max(ctrls.CDDelta[model.SlotFlap][iM], w56.flapCDPerRad)
		if math.Abs(ctrls.CLDelta[model.SlotSpeedbrake][iM]) < 1e-6 && w56.spoilerCLPerRad != 0 {
			ctrls.CLDelta[model.SlotSpeedbrake][iM] = w56.spoilerCLPerRad
			ctrls.CmDelta[model.SlotSpeedbrake][iM] = w56.spoilerCmPerRad
		}
		ctrls.CDDelta[model.SlotSpeedbrake][iM] = math.Max(ctrls.CDDelta[model.SlotSpeedbrake][iM], w56.spoilerCDPerRad)
		ctrls.CDDelta[model.SlotGear][iM] = w56.gearCD0

		cd0Eff := l0Res.CD0Total + w56.propInstallCD0
		clScale := 1.0
		if mach > 1.02 {
			clScale = supersonicCLScale(mach, l0Cfg.AspectRatio, d.CLAlpha)
		}
		isAirliner := m.Meta.Classification == "airliner"
		aStall := w56.aStallRad
		if aStall < 0.14 || aStall > 0.45 {
			aStall = 15.0 * math.Pi / 180.0
		}
		clPosStall := (baseSol.CL + d.CLAlpha*aStall) * clScale
		trPosStall := highspeed.EvaluateTransonic(mach, clPosStall, mainTC, l0Cfg.SweepQuarterC, isAirliner)
		cdPosStall := cd0Eff + clPosStall*clPosStall*l0Res.KInduced + trPosStall.CDWave

		clNegStall := (baseSol.CL - d.CLAlpha*aStall) * clScale
		trNegStall := highspeed.EvaluateTransonic(mach, clNegStall, mainTC, l0Cfg.SweepQuarterC, isAirliner)
		cdNegStall := cd0Eff + clNegStall*clNegStall*l0Res.KInduced + trNegStall.CDWave

		for iA, a := range alphas {
			cl := (baseSol.CL+d.CLAlpha*a)*clScale + w56.slipDeltaCL
			cdi := cl * cl * l0Res.KInduced
			tr := highspeed.EvaluateTransonic(mach, cl, mainTC, l0Cfg.SweepQuarterC, isAirliner)
			cd := cd0Eff + cdi + tr.CDWave + w56.slipDeltaCD
			cm := baseSol.Cm + d.CmAlpha*a + tr.DeltaCmTuck + w56.slipDeltaCm
			if mach <= 0.85 && w56.stripPolar != nil && math.Abs(a) > 0.72*aStall {
				smp := w56.stripPolar.Eval(a, 2.0e6)
				if math.Abs(a) > aStall {
					cl = smp.Cl + w56.slipDeltaCL*math.Max(0, 1.0-smp.SeparationFrac)
					cd = math.Max(cd, cd0Eff+smp.Cd+cl*cl*l0Res.KInduced)
					cm += smp.Cm
				} else {
					// Smooth C1 transition shoulder from linear VLM into strip stall peak.
					blend := math.Max(0, math.Min(1, (math.Abs(a)-0.72*aStall)/(0.28*aStall)))
					cl = (1.0-blend)*cl + blend*(smp.Cl+w56.slipDeltaCL)
					cd = math.Max(cd, (1.0-blend)*cd+blend*(cd0Eff+smp.Cd+cl*cl*l0Res.KInduced))
				}
			} else if a > aStall {
				cl, cd = highspeed.ViternaPostStall(a, aStall, clPosStall, cdPosStall, l0Cfg.AspectRatio)
			} else if a < -aStall {
				// ViternaPostStall returns sign(a)*clStall at a = -aStall, so pass -clNegStall for exact C0 continuity.
				cl, cd = highspeed.ViternaPostStall(a, aStall, -clNegStall, cdNegStall, l0Cfg.AspectRatio)
			}
			for iB, b := range betas {
				idx := ((iM*nA+iA)*nB + iB) * 6
				slab[idx+0] = cl
				slab[idx+1] = cd
				slab[idx+2] = d.CYBeta * b
				slab[idx+3] = d.ClBeta * b
				slab[idx+4] = cm
				slab[idx+5] = d.CnBeta * b
			}
		}
	}

	adb, err := db.NewAeroDB(m.Ref, machs, alphas, betas, slab)
	if err != nil {
		return nil, err
	}
	adb.Rates = rates
	adb.Controls = ctrls
	return adb, nil
}

func mergePanelMeshes(meshes []*mesh.PanelMesh) *mesh.PanelMesh {
	if len(meshes) == 1 {
		return meshes[0]
	}
	out := &mesh.PanelMesh{}
	for _, sub := range meshes {
		if sub == nil || len(sub.Faces) == 0 {
			continue
		}
		vOff := uint32(len(out.Vertices))
		fOff := uint32(len(out.Faces))
		out.Vertices = append(out.Vertices, sub.Vertices...)
		for i, f := range sub.Faces {
			out.Faces = append(out.Faces, [4]uint32{f[0] + vOff, f[1] + vOff, f[2] + vOff, f[3] + vOff})
			out.FaceIsTri = append(out.FaceIsTri, sub.FaceIsTri[i])
			out.Normals = append(out.Normals, sub.Normals[i])
			out.Areas = append(out.Areas, sub.Areas[i])
			out.ComponentID = append(out.ComponentID, sub.ComponentID[i])
			out.SurfaceID = append(out.SurfaceID, sub.SurfaceID[i])
		}
		for _, te := range sub.TEEdges {
			out.TEEdges = append(out.TEEdges, mesh.Edge{
				V0:         te.V0 + vOff,
				V1:         te.V1 + vOff,
				FaceUpper:  te.FaceUpper + fOff,
				FaceLower:  te.FaceLower + fOff,
				WakeBisect: te.WakeBisect,
			})
		}
	}
	return out
}

func vlmToAeroFieldMesh(vlm *aero.VLMMesh, sol *l2.Solution) *aero.AeroFieldMesh {
	n := len(vlm.Panels)
	fm := &aero.AeroFieldMesh{
		Positions: make([]float32, 0, n*4*3),
		Normals:   make([]float32, 0, n*4*3),
		Indices:   make([]uint32, 0, n*6),
		PanelID:   make([]uint32, 0, n*2),
		Cp:        make([]float32, 0, n*4),
		Gamma:     make([]float32, 0, n*4),
	}
	for i, p := range vlm.Panels {
		base := uint32(i * 4)
		pts := [4]math3d.Vec3{p.P0, p.P1, p.P2, p.P3}
		cpVal := float32(-sol.PanelDCp[i])
		gVal := float32(sol.Gamma[i])
		for _, pt := range pts {
			fm.Positions = append(fm.Positions, float32(pt.X), float32(pt.Y), float32(pt.Z))
			fm.Normals = append(fm.Normals, float32(p.Normal.X), float32(p.Normal.Y), float32(p.Normal.Z))
			fm.Cp = append(fm.Cp, cpVal)
			fm.Gamma = append(fm.Gamma, gVal)
		}
		fm.Indices = append(fm.Indices, base, base+1, base+2, base, base+2, base+3)
		fm.PanelID = append(fm.PanelID, uint32(i), uint32(i))
	}
	return fm
}

// supersonicCLScale returns a C1-smooth lift-slope scale factor above M > 1.02
// transitioning from the subsonic M=0.82 VLM slope to linear supersonic lifting-surface
// theory (CL_alpha_sup = (4/beta) * (1 - 1/(2*AR*beta))).
func supersonicCLScale(mach, ar, clAlphaSub float64) float64 {
	if mach <= 1.02 {
		return 1.0
	}
	if ar < 1.0 {
		ar = 1.0
	}
	if clAlphaSub < 1.0 {
		clAlphaSub = 2.0 * math.Pi * ar / (2.0 + math.Sqrt(4.0+ar*ar*0.3276))
	}
	betaSup := math.Sqrt(math.Max(0.20, mach*mach-1.0))
	var clAlphaSup float64
	if ar*betaSup >= 1.0 {
		clAlphaSup = (4.0 / betaSup) * (1.0 - 1.0/(2.0*ar*betaSup))
	} else {
		clAlphaSup = 0.5 * math.Pi * ar
	}
	rSup := math.Max(0.25, math.Min(1.35, clAlphaSup/clAlphaSub))
	u := math.Max(0.0, math.Min(1.0, (mach-1.02)/0.23))
	s := u * u * (3.0 - 2.0*u)
	return (1.0 - s) + s*rSup
}
