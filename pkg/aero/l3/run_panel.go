package l3

import (
	"context"
	"errors"
	"fmt"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// PanelRunConfig configures a high-level aircraft thick-body L3 Morino panel solve.
type PanelRunConfig struct {
	Mach               float64 // Freestream Mach number [0, 0.85]
	AlphaRad           float64 // Angle of attack [rad]
	BetaRad            float64 // Sideslip angle [rad]
	AltitudeM          float64 // Geometric altitude [m] for ISA atmosphere
	Re                 float64 // Optional Reynolds number override (<=0 computes from ISA + CRef)
	WingPointsPerSide  int     // Airfoil points per side (default 17, clamped [13, 33])
	FuselageRingPoints int     // Circumferential ring points per fuselage station (default 16, clamped [12, 32])
	ExcludeFuselage    bool    // When true, solve wings only without fuselage bodies
	IncludeTails       bool    // When true, include horizontal/vertical stabilizer surfaces
	UseGMRES           bool    // Force restarted GMRES even for N <= 1200
	GMRESTol           float64 // GMRES residual tolerance (default 1e-6)
}

// InterferenceSummary reports 3D thick-body Cp bounds and wing-fuselage lift coupling.
type InterferenceSummary struct {
	WingFaces           int     `json:"wing_faces"`
	FuselageFaces       int     `json:"fuselage_faces"`
	TotalFaces          int     `json:"total_faces"`
	CpMin               float64 `json:"cp_min"`
	CpMax               float64 `json:"cp_max"`
	CpMean              float64 `json:"cp_mean"`
	WingCL              float64 `json:"wing_cl"`
	FuselageCL          float64 `json:"fuselage_cl"`
	WingOnlyCL          float64 `json:"wing_only_cl"`
	InterferenceDeltaCL float64 `json:"interference_delta_cl"`
	Converged           bool    `json:"converged"`
}

// PanelRunResult bundles the L3 Morino panel solution, merged watertight mesh, and interference diagnostics.
type PanelRunResult struct {
	Solution     *Solution           `json:"solution"`
	Mesh         *mesh.PanelMesh     `json:"-"`
	Interference InterferenceSummary `json:"interference"`
}

const (
	compTagWingBase     uint32 = 100
	compTagFuselageBase uint32 = 1000
)

// RunL3Panel builds a watertight 3D thick-body panel mesh from an AircraftModel
// (wings and optional fuselages/tails), executes the Morino Dirichlet source-doublet
// panel solver with Kutta wake shedding, and reports surface Cp and wing-fuselage
// interference diagnostics.
func RunL3Panel(ctx context.Context, m *model.AircraftModel, cfg PanelRunConfig, opts ...aero.SolveOption) (*PanelRunResult, error) {
	if m == nil {
		return nil, errors.New("l3: nil AircraftModel")
	}
	if ctx != nil && ctx.Err() != nil {
		return nil, ctx.Err()
	}
	for _, v := range []float64{cfg.Mach, cfg.AlphaRad, cfg.BetaRad, cfg.AltitudeM, cfg.Re, cfg.GMRESTol} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return nil, errors.New("l3: non-finite PanelRunConfig parameter")
		}
	}
	if cfg.Mach < 0 || cfg.Mach > 0.95 {
		return nil, fmt.Errorf("l3: Mach %.3f outside subsonic panel range [0, 0.95]", cfg.Mach)
	}
	if math.Abs(cfg.AlphaRad) > 1.2 || math.Abs(cfg.BetaRad) > 1.2 {
		return nil, errors.New("l3: alpha/beta magnitude exceeds 1.2 rad")
	}

	wingPts := cfg.WingPointsPerSide
	if wingPts <= 0 {
		wingPts = 17
	}
	if wingPts < 13 {
		wingPts = 13
	} else if wingPts > 33 {
		wingPts = 33
	}

	fusePts := cfg.FuselageRingPoints
	if fusePts <= 0 {
		fusePts = 16
	}
	if fusePts < 12 {
		fusePts = 12
	} else if fusePts > 32 {
		fusePts = 32
	}

	var wingMeshes []*mesh.PanelMesh
	var fuseMeshes []*mesh.PanelMesh
	var evalWings []*component.EvaluatedWing

	for idx, ws := range m.Geometry.Wings {
		if !cfg.IncludeTails && isTailRole(ws.Role) {
			continue
		}
		ew, err := component.EvaluateWing(ws, wingPts)
		if err != nil {
			return nil, fmt.Errorf("l3: evaluate wing %q: %w", ws.ID, err)
		}
		evalWings = append(evalWings, ew)
		cid := compTagWingBase + uint32(idx)
		wingMeshes = append(wingMeshes, mesh.BuildFullWingMeshes(ew, cid, cid)...)
	}
	if len(wingMeshes) == 0 && len(m.Geometry.Wings) > 0 {
		// Fall back to evaluating all wings if none matched primary filter.
		for idx, ws := range m.Geometry.Wings {
			ew, err := component.EvaluateWing(ws, wingPts)
			if err != nil {
				return nil, fmt.Errorf("l3: evaluate wing %q: %w", ws.ID, err)
			}
			evalWings = append(evalWings, ew)
			cid := compTagWingBase + uint32(idx)
			wingMeshes = append(wingMeshes, mesh.BuildFullWingMeshes(ew, cid, cid)...)
		}
	}

	if !cfg.ExcludeFuselage {
		for idx, fs := range m.Geometry.Fuselages {
			ef, err := component.EvaluateFuselage(fs, fusePts)
			if err != nil {
				return nil, fmt.Errorf("l3: evaluate fuselage %q: %w", fs.ID, err)
			}
			cid := compTagFuselageBase + uint32(idx*2)
			if pm := fuselageToPanelMesh(ef, cid); pm != nil && len(pm.Faces) > 0 {
				fuseMeshes = append(fuseMeshes, pm)
			}
			if ef.Mirror != nil {
				if pm := fuselageToPanelMesh(ef.Mirror, cid+1); pm != nil && len(pm.Faces) > 0 {
					fuseMeshes = append(fuseMeshes, pm)
				}
			}
		}
	}

	wingPM := mergePanelMeshes(wingMeshes)
	fusePM := mergePanelMeshes(fuseMeshes)
	combinedPM := mergePanelMeshes([]*mesh.PanelMesh{wingPM, fusePM})
	if combinedPM == nil || len(combinedPM.Faces) == 0 {
		return nil, errors.New("l3: aircraft model produced zero thick-body panels")
	}

	ref := resolvePanelRefGeom(m, evalWings)
	st := atmo.DefaultISA().Sample(cfg.AltitudeM)
	re := cfg.Re
	if re <= 0 {
		vInf := math.Max(10.0, cfg.Mach*st.SpeedOfSound)
		re = st.Rho * vInf * ref.CRef / math.Max(1e-9, st.Mu)
	}
	if !isFiniteF64(re) || re <= 0 {
		re = 5e6
	}

	solveCfg := Config{
		Mach:     cfg.Mach,
		Alpha:    cfg.AlphaRad,
		Beta:     cfg.BetaRad,
		Re:       re,
		Atmo:     st,
		Ref:      ref,
		UseGMRES: cfg.UseGMRES,
		GMRESTol: cfg.GMRESTol,
	}

	sol, err := Solve(ctx, combinedPM, solveCfg, opts...)
	if err != nil {
		return nil, err
	}

	summary := computeInterferenceSummary(combinedPM, sol, solveCfg)
	summary.WingFaces = len(wingPM.Faces)
	summary.FuselageFaces = len(fusePM.Faces)
	summary.TotalFaces = len(combinedPM.Faces)
	summary.Converged = sol.Diag.Converged

	if len(wingPM.Faces) > 0 && len(fusePM.Faces) > 0 {
		wingOnlySol, werr := Solve(ctx, wingPM, solveCfg, opts...)
		if werr == nil && wingOnlySol != nil && isFiniteF64(wingOnlySol.CL) {
			summary.WingOnlyCL = wingOnlySol.CL
			summary.InterferenceDeltaCL = sol.CL - wingOnlySol.CL
		}
	} else if len(wingPM.Faces) > 0 {
		summary.WingOnlyCL = sol.CL
		summary.InterferenceDeltaCL = 0
	}

	return &PanelRunResult{
		Solution:     sol,
		Mesh:         combinedPM,
		Interference: summary,
	}, nil
}

func isTailRole(role string) bool {
	switch role {
	case "hstab", "vstab", "vtail", "tail", "fin":
		return true
	default:
		return false
	}
}

func isFiniteF64(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func fuselageToPanelMesh(ef *component.EvaluatedFuselage, compID uint32) *mesh.PanelMesh {
	if ef == nil || len(ef.Rings) < 2 {
		return nil
	}
	rings := make([][]math3d.Vec3, 0, len(ef.Rings))
	for _, r := range ef.Rings {
		if len(r.Ring3D) >= 3 {
			rings = append(rings, r.Ring3D)
		}
	}
	if len(rings) < 2 {
		return nil
	}
	return mesh.BuildClosedLoftMesh(rings, compID, compID)
}

func mergePanelMeshes(meshes []*mesh.PanelMesh) *mesh.PanelMesh {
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

func resolvePanelRefGeom(m *model.AircraftModel, wings []*component.EvaluatedWing) aero.RefGeometry {
	ref := aero.RefGeometry{
		SRef:   m.Ref.SRef,
		BRef:   m.Ref.BRef,
		CRef:   m.Ref.CRef,
		MRCCAD: m.Ref.MRCCAD,
	}
	if ref.SRef <= 0 && len(wings) > 0 {
		for _, ew := range wings {
			if ew.Metrics.PlanformArea > 0 {
				ref.SRef += ew.Metrics.PlanformArea
				if ew.Metrics.Span > ref.BRef {
					ref.BRef = ew.Metrics.Span
				}
				if ew.Metrics.MAC > ref.CRef {
					ref.CRef = ew.Metrics.MAC
				}
			}
		}
	}
	if ref.SRef <= 0 {
		ref.SRef = 1.0
	}
	if ref.BRef <= 0 {
		ref.BRef = 1.0
	}
	if ref.CRef <= 0 {
		ref.CRef = 1.0
	}
	return ref
}

func computeInterferenceSummary(pm *mesh.PanelMesh, sol *Solution, cfg Config) InterferenceSummary {
	if pm == nil || sol == nil || len(sol.Cp) == 0 {
		return InterferenceSummary{}
	}
	vInf := math3d.Vec3{
		X: math.Cos(cfg.Alpha) * math.Cos(cfg.Beta),
		Y: -math.Sin(cfg.Beta),
		Z: math.Sin(cfg.Alpha) * math.Cos(cfg.Beta),
	}
	eDrag := vInf.Normalized()
	eSide := math3d.Vec3{X: math.Sin(cfg.Beta), Y: math.Cos(cfg.Beta), Z: 0}
	eLift := eSide.Cross(eDrag).Normalized()
	if eLift.Z < 0 {
		eLift = eLift.Neg()
	}
	sRef := math.Max(1e-6, cfg.Ref.SRef)

	cpMin := math.Inf(1)
	cpMax := math.Inf(-1)
	var cpAreaSum, areaSum float64
	var wingForce, fuseForce math3d.Vec3

	for i, cpv := range sol.Cp {
		if !isFiniteF64(cpv) {
			continue
		}
		if cpv < cpMin {
			cpMin = cpv
		}
		if cpv > cpMax {
			cpMax = cpv
		}
		area := pm.Areas[i]
		cpAreaSum += cpv * area
		areaSum += area
		fi := pm.Normals[i].Scale(-cpv * area)
		if i < len(pm.ComponentID) && pm.ComponentID[i] >= compTagFuselageBase {
			fuseForce = fuseForce.Add(fi)
		} else {
			wingForce = wingForce.Add(fi)
		}
	}
	if math.IsInf(cpMin, 0) {
		cpMin = 0
	}
	if math.IsInf(cpMax, 0) {
		cpMax = 0
	}
	cpMean := 0.0
	if areaSum > 0 {
		cpMean = cpAreaSum / areaSum
	}
	return InterferenceSummary{
		CpMin:      cpMin,
		CpMax:      cpMax,
		CpMean:     cpMean,
		WingCL:     wingForce.Dot(eLift) / sRef,
		FuselageCL: fuseForce.Dot(eLift) / sRef,
	}
}
