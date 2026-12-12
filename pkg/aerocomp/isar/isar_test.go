package isar

import (
	"context"
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/radar/rcs"
)

func TestPointScattererExactFocusing(t *testing.T) {
	// Place two distinct point scatterers at known CAD coordinates relative to origin (0,0,0)
	// with nose-on radar look (az=0, el=0 -> k0=(-1,0,0), uDown=(+1,0,0), uCross=(0,+1,0)).
	// Scatterer 1 (brighter): X=+1.20 m (DownRange=+1.20 m), Y=-0.75 m (CrossRange=-0.75 m), RCS=10 m^2 (+10 dBsm)
	// Scatterer 2:            X=-0.80 m (DownRange=-0.80 m), Y=+1.10 m (CrossRange=+1.10 m), RCS=1 m^2 (0 dBsm)
	scatterers := []PointScatterer{
		{PosCAD: math3d.Vec3{X: 1.20, Y: -0.75, Z: 0}, RCSM2: 10.0, ComponentHint: "vertical_tail_root"},
		{PosCAD: math3d.Vec3{X: -0.80, Y: 1.10, Z: 0}, RCSM2: 1.0, ComponentHint: "intake_lip"},
	}

	cfg := DefaultConfig()
	cfg.CenterFreqHz = 10e9
	cfg.BandwidthHz = 1.5e9 // RangeRes = 0.10 m
	cfg.ApertureDeg = 8.0   // CrossRangeRes ~ 0.107 m
	cfg.NFreq = 64
	cfg.NAspect = 64
	cfg.TopK = 4

	img, err := SynthesizeFromScatterers(scatterers, cfg)
	if err != nil {
		t.Fatalf("SynthesizeFromScatterers failed: %v", err)
	}
	if len(img.Hotspots) < 2 {
		t.Fatalf("expected at least 2 hotspots, got %d", len(img.Hotspots))
	}

	// Brightest hotspot must match Scatterer 1 within < 1 resolution cell!
	h0 := img.Hotspots[0]
	if math.Abs(h0.DownRangeM-1.20) >= img.RangeResM {
		t.Errorf("hotspot 0 down-range=%.3f m, want 1.20 m (res=%.3f m)", h0.DownRangeM, img.RangeResM)
	}
	if math.Abs(h0.CrossRangeM-(-0.75)) >= img.CrossRangeResM {
		t.Errorf("hotspot 0 cross-range=%.3f m, want -0.75 m (res=%.3f m)", h0.CrossRangeM, img.CrossRangeResM)
	}
	if math.Abs(h0.IntensityDBSM-10.0) > 1.5 {
		t.Errorf("hotspot 0 calibrated intensity=%.2f dBsm, want ~10.0 dBsm", h0.IntensityDBSM)
	}
	if h0.ComponentHint != "vertical_tail_root" {
		t.Errorf("hotspot 0 hint=%q, want vertical_tail_root", h0.ComponentHint)
	}

	// Second brightest hotspot must match Scatterer 2 within < 1 resolution cell!
	h1 := img.Hotspots[1]
	if math.Abs(h1.DownRangeM-(-0.80)) >= img.RangeResM {
		t.Errorf("hotspot 1 down-range=%.3f m, want -0.80 m (res=%.3f m)", h1.DownRangeM, img.RangeResM)
	}
	if math.Abs(h1.CrossRangeM-1.10) >= img.CrossRangeResM {
		t.Errorf("hotspot 1 cross-range=%.3f m, want 1.10 m (res=%.3f m)", h1.CrossRangeM, img.CrossRangeResM)
	}
	if math.Abs(h1.IntensityDBSM-0.0) > 1.5 {
		t.Errorf("hotspot 1 calibrated intensity=%.2f dBsm, want ~0.0 dBsm", h1.IntensityDBSM)
	}
}

// buildDihedralPanelMesh builds a 90-degree dihedral corner reflector centered at pos
// facing -X (toward nose-on radar at az=0) with plate half-size halfL.
func buildDihedralPanelMesh(pos math3d.Vec3, halfL float64, compID uint32) *mesh.PanelMesh {
	// Two orthogonal plates meeting along a vertical crease at x = pos.X, y = pos.Y:
	// Plate A: angled +45 deg from +Y toward -X, Plate B: angled -45 deg from -Y toward -X.
	// Together they form a retro-reflecting 90-deg corner facing -X!
	d := halfL / math.Sqrt2
	v0 := math3d.Vec3{X: pos.X, Y: pos.Y, Z: pos.Z - halfL}
	v1 := math3d.Vec3{X: pos.X, Y: pos.Y, Z: pos.Z + halfL}
	v2 := math3d.Vec3{X: pos.X - d, Y: pos.Y + d, Z: pos.Z + halfL}
	v3 := math3d.Vec3{X: pos.X - d, Y: pos.Y + d, Z: pos.Z - halfL}

	v4 := math3d.Vec3{X: pos.X - d, Y: pos.Y - d, Z: pos.Z - halfL}
	v5 := math3d.Vec3{X: pos.X - d, Y: pos.Y - d, Z: pos.Z + halfL}

	verts := []math3d.Vec3{v0, v1, v2, v3, v4, v5}
	faces := [][4]uint32{{0, 3, 2, 1}, {0, 1, 5, 4}}
	normals := make([]math3d.Vec3, len(faces))
	for i, f := range faces {
		e1 := verts[f[1]].Sub(verts[f[0]])
		e2 := verts[f[2]].Sub(verts[f[0]])
		normals[i] = e1.Cross(e2).Normalized()
	}
	return &mesh.PanelMesh{
		Vertices:    verts,
		Faces:       faces,
		FaceIsTri:   []bool{false, false},
		Normals:     normals,
		ComponentID: []uint32{compID, compID},
		SurfaceID:   []uint32{1, 2},
	}
}

func TestDihedralReflectorISARFromRCSSolver(t *testing.T) {
	ctx := context.Background()
	targetPos := math3d.Vec3{X: 0.85, Y: -0.60, Z: 0.25}
	pm := buildDihedralPanelMesh(targetPos, 0.18, 42)

	rcsCfg := rcs.DefaultConfig()
	rcsCfg.EnableSBR = true
	rcsCfg.SBRGridN = 24
	rcsCfg.EnablePTD = true
	solver := rcs.NewSolver(pm, rcsCfg)

	origin := math3d.Vec3{X: 0, Y: 0, Z: 0}
	cfg := DefaultConfig()
	cfg.CenterFreqHz = 10e9
	cfg.BandwidthHz = 1.5e9 // RangeRes = 0.10 m
	cfg.ApertureDeg = 8.0   // CrossRangeRes ~ 0.107 m
	cfg.NFreq = 32
	cfg.NAspect = 32
	cfg.TargetCenter = &origin
	cfg.ComponentNames = map[uint32]string{42: "dihedral_intake_cavity"}

	img, err := Synthesize(ctx, solver, cfg)
	if err != nil {
		t.Fatalf("Synthesize(dihedral) failed: %v", err)
	}
	if len(img.Hotspots) == 0 {
		t.Fatalf("expected at least 1 hotspot from dihedral reflector")
	}

	top := img.Hotspots[0]
	// The dihedral corner sits at (X=0.85, Y=-0.60) with plates extending to X=0.72.
	// Peak focus should lie within 1.5 resolution cells of the dihedral vertex/aperture!
	if math.Abs(top.DownRangeM-targetPos.X) > 1.5*img.RangeResM {
		t.Errorf("dihedral down-range=%.3f m, expected near %.3f m (res=%.3f m)", top.DownRangeM, targetPos.X, img.RangeResM)
	}
	if math.Abs(top.CrossRangeM-targetPos.Y) > 1.5*img.CrossRangeResM {
		t.Errorf("dihedral cross-range=%.3f m, expected near %.3f m (res=%.3f m)", top.CrossRangeM, targetPos.Y, img.CrossRangeResM)
	}
	if top.ComponentHint != "dihedral_intake_cavity" {
		t.Errorf("expected ComponentHint=%q, got %q", "dihedral_intake_cavity", top.ComponentHint)
	}
	if top.IntensityDBSM < -15.0 {
		t.Errorf("expected strong dihedral return, got %.2f dBsm", top.IntensityDBSM)
	}
}
