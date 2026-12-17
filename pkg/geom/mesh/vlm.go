// Package mesh implements Aperture's automated aerodynamic & visualization
// meshing pipelines: camber-surface VLM panelizer, watertight 3D surface
// PanelMesh (V-E+F=2), oblique Mach-plane supersonic area-rule slicer A(x,θ),
// analytical Sears-Haack body generator, flat []float32 SoA render buffers,
// and B-Rep clash detection.
package mesh

import (
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

// VLMSurface describes a logical lifting surface inside a VLMMesh.
type VLMSurface struct {
	ID         uint32
	Name       string
	Role       string
	Symmetric  bool
	PanelStart int
	PanelCount int
}

// VLMPanel is a single camber-surface quadrilateral vortex-lattice panel (CAD frame, m).
type VLMPanel struct {
	ID               uint32
	SurfaceID        uint32
	SpanStripIdx     int // Unique spanwise strip index (collision-free for vertical/canted tails)
	P0, P1, P2, P3   math3d.Vec3 // Corners: LE-in, LE-out, TE-out, TE-in
	BoundA, BoundB   math3d.Vec3 // Quarter-chord bound vortex endpoints
	Collocation      math3d.Vec3 // Three-quarter-chord control point
	Normal           math3d.Vec3 // Unit upward/outward normal
	Area             float64
	Chord            float64
	SpanStation      float64 // Normalized eta in [0, 1]
	AirfoilID        string
	ControlSurfaceID string
	HingeLine        [2]math3d.Vec3
	WakeTEIdx        int32 // >= 0 if trailing-edge panel, -1 otherwise
}

// VLMMesh is the complete multi-surface vortex-lattice mesh consumed by pkg/aero/l2.
type VLMMesh struct {
	Surfaces []VLMSurface
	Panels   []VLMPanel
}

// VLMConfig controls chordwise/spanwise panel counts, spacing, and control surfaces.
type VLMConfig struct {
	NChord      int                        // Chordwise panels per surface (default 8)
	NSpanPerSeg int                        // Spanwise panels per wing segment (default 12)
	CosineChord bool                       // Cosine clustering in chord
	CosineSpan  bool                       // Half-sine clustering toward wingtip
	Controls    []model.ControlSurfaceSpec // Optional control surfaces to tag onto panels
}

// BuildVLMMesh builds a camber-surface VLMMesh from evaluated lifting surfaces.
func BuildVLMMesh(wings []*component.EvaluatedWing, cfg VLMConfig) *VLMMesh {
	if cfg.NChord < 1 {
		cfg.NChord = 8
	}
	if cfg.NSpanPerSeg < 1 {
		cfg.NSpanPerSeg = 12
	}

	totalPanels := 0
	for _, w := range wings {
		if len(w.Stations) < 2 {
			continue
		}
		nCopies := 1
		if w.Spec.RadialCount >= 2 {
			nCopies = w.Spec.RadialCount
		} else if w.Spec.Symmetric {
			nCopies = 2
		}
		totalPanels += nCopies * (len(w.Stations) - 1) * cfg.NSpanPerSeg * cfg.NChord
	}

	out := &VLMMesh{
		Surfaces: make([]VLMSurface, 0, len(wings)),
		Panels:   make([]VLMPanel, 0, totalPanels),
	}
	var nextPanelID uint32
	var nextWakeIdx int32
	nextStripIdx := 1

	chordFracs := make([]float64, cfg.NChord+1)
	for i := 0; i <= cfg.NChord; i++ {
		if cfg.CosineChord {
			chordFracs[i] = 0.5 * (1.0 - math.Cos(math.Pi*float64(i)/float64(cfg.NChord)))
		} else {
			chordFracs[i] = float64(i) / float64(cfg.NChord)
		}
	}
	spanFracs := make([]float64, cfg.NSpanPerSeg+1)
	for j := 0; j <= cfg.NSpanPerSeg; j++ {
		if cfg.CosineSpan {
			spanFracs[j] = math.Sin(0.5 * math.Pi * float64(j) / float64(cfg.NSpanPerSeg))
		} else {
			spanFracs[j] = float64(j) / float64(cfg.NSpanPerSeg)
		}
	}

	for surfIdx, w := range wings {
		surfID := uint32(surfIdx)
		start := len(out.Panels)

		type surfCopy struct {
			sideSign float64
			rotRad   float64
		}
		var copies []surfCopy
		if w.Spec.RadialCount >= 2 {
			for k := 0; k < w.Spec.RadialCount; k++ {
				copies = append(copies, surfCopy{
					sideSign: 1.0,
					rotRad:   2.0 * math.Pi * float64(k) / float64(w.Spec.RadialCount),
				})
			}
		} else {
			copies = []surfCopy{{sideSign: 1.0}}
			if w.Spec.Symmetric {
				copies = append(copies, surfCopy{sideSign: -1.0})
			}
		}
		radialPivot := math3d.Vec3{X: w.Spec.OriginCAD.X, Y: 0, Z: 0}

		totalSpan := w.Metrics.Span
		if w.Spec.RadialCount >= 2 {
			totalSpan /= float64(w.Spec.RadialCount)
		} else if w.Spec.Symmetric {
			totalSpan *= 0.5
		}
		if totalSpan <= 1e-12 {
			totalSpan = 1.0
		}

		// Collect control surfaces attached to this wing.
		var wingControls []model.ControlSurfaceSpec
		for _, c := range cfg.Controls {
			if c.ParentID == w.Spec.ID ||
				(w.Spec.Name != "" && c.ParentID == w.Spec.Name) ||
				(w.Spec.Role != "" && c.ParentID == w.Spec.Role) {
				wingControls = append(wingControls, c)
			}
		}

		// Precompute per-station camber profiles across chord stations once per wing
		// instead of calling Airfoil.CamberAt 4x per (copy, spanStrip, chordPanel).
		nStations := len(w.Stations)
		stationCambers := make([][]float64, nStations)
		if nStations > 0 {
			allCam := make([]float64, nStations*(cfg.NChord+1))
			for si, st := range w.Stations {
				row := allCam[si*(cfg.NChord+1) : (si+1)*(cfg.NChord+1)]
				for ci := 0; ci <= cfg.NChord; ci++ {
					row[ci], _ = st.Airfoil.CamberAt(chordFracs[ci])
				}
				stationCambers[si] = row
			}
		}

		for _, cp := range copies {
			sideSign := cp.sideSign
			for segIdx := 0; segIdx < len(w.Stations)-1; segIdx++ {
				s0, s1 := w.Stations[segIdx], w.Stations[segIdx+1]
				c0Arr := stationCambers[segIdx]
				c1Arr := stationCambers[segIdx+1]
				for j := 0; j < cfg.NSpanPerSeg; j++ {
					stripIdx := nextStripIdx
					nextStripIdx++

					t0 := spanFracs[j]
					t1 := spanFracs[j+1]

					// For mirrored left side, swap inboard/outboard so normal points +Z upward.
					ta, tb := t0, t1
					if sideSign < 0 {
						ta, tb = t1, t0
					}

					leA := s0.LE.Lerp(s1.LE, ta)
					leB := s0.LE.Lerp(s1.LE, tb)
					teA := s0.TE.Lerp(s1.TE, ta)
					teB := s0.TE.Lerp(s1.TE, tb)
					leA.Y *= sideSign
					leB.Y *= sideSign
					teA.Y *= sideSign
					teB.Y *= sideSign
					if cp.rotRad != 0 {
						leA = component.RotatePointAboutXAxis(leA, radialPivot, cp.rotRad)
						leB = component.RotatePointAboutXAxis(leB, radialPivot, cp.rotRad)
						teA = component.RotatePointAboutXAxis(teA, radialPivot, cp.rotRad)
						teB = component.RotatePointAboutXAxis(teB, radialPivot, cp.rotRad)
					}

					// Flat strip unit normal so camber offsets perpendicular to canted/vertical tails.
					stripNorm := teB.Sub(leA).Cross(leB.Sub(teA)).Normalized()
					if stripNorm.NormSq() == 0 {
						stripNorm = math3d.Vec3{Z: 1}
					}

					cA := s0.Chord + (s1.Chord-s0.Chord)*ta
					cB := s0.Chord + (s1.Chord-s0.Chord)*tb
					etaMid := (s0.SpanY + (s1.SpanY-s0.SpanY)*0.5*(t0+t1)) / totalSpan

					for i := 0; i < cfg.NChord; i++ {
						xi0 := chordFracs[i]
						xi1 := chordFracs[i+1]
						xiMid := 0.5 * (xi0 + xi1)

						// Add exact mean camber offset perpendicular to local lifting surface
						yc0A := c0Arr[i]
						yc0B := c1Arr[i]
						yc1A := c0Arr[i+1]
						yc1B := c1Arr[i+1]

						camA0 := (yc0A + (yc0B-yc0A)*ta) * cA
						camB0 := (yc0A + (yc0B-yc0A)*tb) * cB
						camA1 := (yc1A + (yc1B-yc1A)*ta) * cA
						camB1 := (yc1A + (yc1B-yc1A)*tb) * cB

						p0 := leA.Lerp(teA, xi0).Add(stripNorm.Scale(camA0))
						p1 := leB.Lerp(teB, xi0).Add(stripNorm.Scale(camB0))
						p2 := leB.Lerp(teB, xi1).Add(stripNorm.Scale(camB1))
						p3 := leA.Lerp(teA, xi1).Add(stripNorm.Scale(camA1))

						boundA := p0.Lerp(p3, 0.25)
						boundB := p1.Lerp(p2, 0.25)
						midIn := p0.Lerp(p3, 0.75)
						midOut := p1.Lerp(p2, 0.75)
						colloc := midIn.Lerp(midOut, 0.5)

						// Diagonal cross product for quad normal & area: (p2-p0) x (p1-p3) points +Z
						diag1 := p2.Sub(p0)
						diag2 := p1.Sub(p3)
						cross := diag1.Cross(diag2)
						crossLen := cross.Norm()
						area := 0.5 * crossLen
						var normal math3d.Vec3
						if crossLen > 1e-15 {
							normal = cross.Scale(1.0 / crossLen)
						}

						wakeIdx := int32(-1)
						if i == cfg.NChord-1 {
							wakeIdx = nextWakeIdx
							nextWakeIdx++
						}

						var ctrlID string
						var hingeLine [2]math3d.Vec3
						for _, ctrl := range wingControls {
							if ctrl.Slot == model.SlotLeftElevon {
								if sideSign > 0 {
									continue
								}
							} else if ctrl.Slot == model.SlotRightElevon {
								if sideSign < 0 {
									continue
								}
							} else if !ctrl.Symmetric && sideSign < 0 {
								continue
							}
							if etaMid < ctrl.EtaIn-1e-6 || etaMid > ctrl.EtaOut+1e-6 {
								continue
							}
							hIn, hOut := ctrl.HingeFracIn, ctrl.HingeFracOut
							if hIn <= 0 && hOut <= 0 {
								hIn, hOut = 0.75, 0.75
							} else if hOut <= 0 {
								hOut = hIn
							}
							uEta := 0.0
							if ctrl.EtaOut > ctrl.EtaIn+1e-9 {
								uEta = math.Max(0, math.Min(1, (etaMid-ctrl.EtaIn)/(ctrl.EtaOut-ctrl.EtaIn)))
							}
							hingeFrac := hIn + (hOut-hIn)*uEta
							isSlat := ctrl.Type == "slat" || ctrl.Slot == model.SlotSlat
							var matchChord bool
							if isSlat {
								matchChord = xiMid <= hingeFrac+1e-6 || (i == 0 && hingeFrac > 0.01)
							} else {
								matchChord = xiMid >= hingeFrac-1e-6 || (i == cfg.NChord-1 && hingeFrac < 0.99)
							}
							if matchChord {
								ctrlID = ctrl.ID
								hingeLine = [2]math3d.Vec3{
									leA.Lerp(teA, hingeFrac),
									leB.Lerp(teB, hingeFrac),
								}
								break
							}
						}

						out.Panels = append(out.Panels, VLMPanel{
							ID:               nextPanelID,
							SurfaceID:        surfID,
							SpanStripIdx:     stripIdx,
							P0:               p0,
							P1:               p1,
							P2:               p2,
							P3:               p3,
							BoundA:           boundA,
							BoundB:           boundB,
							Collocation:      colloc,
							Normal:           normal,
							Area:             area,
							Chord:            0.5 * (cA + cB) * (xi1 - xi0),
							SpanStation:      etaMid,
							AirfoilID:        s0.Airfoil.ID,
							ControlSurfaceID: ctrlID,
							HingeLine:        hingeLine,
							WakeTEIdx:        wakeIdx,
						})
						nextPanelID++
					}
				}
			}
		}

		out.Surfaces = append(out.Surfaces, VLMSurface{
			ID:         surfID,
			Name:       w.Spec.Name,
			Role:       w.Spec.Role,
			Symmetric:  w.Spec.Symmetric,
			PanelStart: start,
			PanelCount: len(out.Panels) - start,
		})
	}
	return out
}
