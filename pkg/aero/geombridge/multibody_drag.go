package geombridge

import (
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/aero/highspeed"
	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func ringAreaYZ(pts []math3d.Vec3) float64 {
	if len(pts) < 3 {
		return 0
	}
	var sum float64
	n := len(pts)
	for i := 0; i < n; i++ {
		j := (i + 1) % n
		sum += pts[i].Y*pts[j].Z - pts[j].Y*pts[i].Z
	}
	return 0.5 * math.Abs(sum)
}

func endSectionArea(ef *component.EvaluatedFuselage, isRear bool) float64 {
	if ef == nil {
		return 0
	}
	if len(ef.Rings) > 0 {
		idx := 0
		if isRear {
			idx = len(ef.Rings) - 1
		}
		if a := ringAreaYZ(ef.Rings[idx].Ring3D); a > 1e-6 {
			return a
		}
	}
	if len(ef.Spec.Sections) > 0 {
		idx := 0
		if isRear {
			idx = len(ef.Spec.Sections) - 1
		}
		sec := ef.Spec.Sections[idx]
		if sec.Width > 0 && sec.Height > 0 {
			return 0.25 * math.Pi * sec.Width * sec.Height
		}
	}
	return 0
}

// ComputeCapBaseDrag computes additional base and blunt-face pressure drag referenced to sRef
// for fuselages/booms/pods with Flat or Open front/rear end caps (#101).
func ComputeCapBaseDrag(fuses []*component.EvaluatedFuselage, sRef, mach float64) float64 {
	if len(fuses) == 0 || sRef <= 1e-6 || !finiteFloat(sRef) || !finiteFloat(mach) {
		return 0
	}
	m := math.Max(0.01, mach)
	var cdBaseTotal float64
	for _, ef := range fuses {
		if ef == nil {
			continue
		}
		// Rear cap base drag (Hoerner compressible base drag on flat/open aft faces).
		rearCap := ef.Spec.EffectiveRearCapType()
		if rearCap == model.FuselageCapFlat || rearCap == model.FuselageCapOpen {
			aRear := endSectionArea(ef, true)
			if aRear > 1e-5 {
				var cdLocal float64
				if rearCap == model.FuselageCapFlat {
					if m < 1.0 {
						cdLocal = 0.12 + 0.13*m*m
					} else {
						cdLocal = 0.25 / m
					}
				} else {
					// Open duct / exhaust shroud has lower wake deficit than a solid flat bluff base.
					if m < 1.0 {
						cdLocal = 0.10 + 0.10*m*m
					} else {
						cdLocal = 0.20 / m
					}
				}
				cdBaseTotal += cdLocal * (aRear / sRef)
			}
		}

		// Front cap blunt-nose / open-lip drag.
		frontCap := ef.Spec.EffectiveFrontCapType()
		if frontCap == model.FuselageCapFlat || frontCap == model.FuselageCapOpen {
			aFront := endSectionArea(ef, false)
			if aFront > 1e-5 {
				var cdLocal float64
				if frontCap == model.FuselageCapFlat {
					// Blunt flat nose: ~0.85 subsonic, ~1.20 supersonic.
					u := math.Max(0, math.Min(1, (m-0.70)/0.50))
					cdLocal = 0.85 + 0.35*u*u*(3.0-2.0*u)
				} else {
					// Open intake mouth lip spillage drag.
					cdLocal = 0.05
				}
				cdBaseTotal += cdLocal * (aFront / sRef)
			}
		}
	}
	if !finiteFloat(cdBaseTotal) || cdBaseTotal < 0 {
		return 0
	}
	return cdBaseTotal
}

// ComputeMultiBodyWaveDrag computes Eminton-Lord supersonic area-rule wave drag across
// ALL fuselages, canopies, pods, and mirrored twin booms (#101).
func ComputeMultiBodyWaveDrag(fuses []*component.EvaluatedFuselage, sRef, mach float64) float64 {
	if len(fuses) == 0 || sRef <= 1e-6 || !finiteFloat(sRef) || !finiteFloat(mach) || mach < 1.02 {
		return 0
	}
	meshes := make([]*mesh.PanelMesh, 0, len(fuses))
	xMin := math.Inf(1)
	xMax := math.Inf(-1)
	for _, ef := range fuses {
		if ef == nil || len(ef.Rings) < 2 {
			continue
		}
		rings := make([][]math3d.Vec3, len(ef.Rings))
		for i, r := range ef.Rings {
			rings[i] = r.Ring3D
			for _, pt := range r.Ring3D {
				if pt.X < xMin {
					xMin = pt.X
				}
				if pt.X > xMax {
					xMax = pt.X
				}
			}
		}
		pm := mesh.BuildClosedLoftMesh(rings, 0, 0)
		if pm != nil && len(pm.Faces) > 0 {
			meshes = append(meshes, pm)
		}
	}
	if len(meshes) == 0 || !finiteFloat(xMin) || !finiteFloat(xMax) || xMax-xMin <= 1e-4 {
		return 0
	}
	combinedPM := mergePanelMeshes(meshes)
	const nX = 33
	xs := make([]float64, nX)
	spanX := xMax - xMin
	for i := 0; i < nX; i++ {
		xs[i] = xMin + spanX*float64(i)/float64(nX-1)
	}
	evalMach := math.Max(1.05, mach)
	gDist := mesh.ComputeAreaDistribution(combinedPM, evalMach, []float64{0, math.Pi / 2}, xs)
	aDist := aero.AreaDistribution{
		Mach:       gDist.Mach,
		RollAngles: gDist.RollAngles,
		XStations:  gDist.XStations,
		Areas:      gDist.Areas,
		MaxArea:    gDist.MaxArea,
		Length:     gDist.Length,
		Volume:     gDist.Volume,
	}
	_, cdwSup, err := highspeed.EmintonLordWaveDrag(aDist, sRef)
	if err != nil || !finiteFloat(cdwSup) || cdwSup < 0 {
		return 0
	}
	return cdwSup
}
