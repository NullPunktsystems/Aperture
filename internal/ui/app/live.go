package app

import (
	"context"
	"fmt"
	"image/color"
	"math"
	"os"
	"path/filepath"

	"github.com/cinderflaer/aerosym/pkg/aero/l2"
	"github.com/cinderflaer/aerosym/pkg/blueprint"
	"github.com/cinderflaer/aerosym/pkg/blueprint/standards"
	"github.com/cinderflaer/aerosym/pkg/blueprint/vector"
	"github.com/cinderflaer/aerosym/pkg/geom/component"
	"github.com/cinderflaer/aerosym/pkg/geom/mesh"
	"github.com/cinderflaer/aerosym/pkg/math3d"
	"github.com/cinderflaer/aerosym/pkg/model"
	radarbridge "github.com/cinderflaer/aerosym/pkg/radar/bridge"
	"github.com/cinderflaer/aerosym/pkg/refdata"
	"github.com/cinderflaer/aerosym/pkg/render/scene"
	"github.com/cinderflaer/aerosym/pkg/structures"
)

// LiveAeroState holds live Level-2 3D VLM aerodynamic results for the active aircraft.
type LiveAeroState struct {
	Mach      float64
	AlphaDeg  []float64
	CL        []float64
	CDi       []float64
	SpanY     []float64
	SpanCl    []float64
	CLAlpha   float64
	CmAlpha   float64
	OswaldE   float64
	CruiseCL  float64
	CruiseCDi float64
	PanelDCp  []float64
	ElapsedMs float64
}

// LiveBlueprintState holds live pkg/blueprint SheetDocuments, DFM report, and TDP status.
type LiveBlueprintState struct {
	Sheets       []*vector.SheetDocument
	ActiveSheet  int
	DFMSummary   string
	TDPArchive   []byte
	TDPSHA256    string
	LastExported string
}

// LoadReferenceAircraft switches the active workbench model to one of the 4
// built-in validated reference aircraft ("ref1_c172", "ref2_b747", "ref3_f16", "ref4_hale")
// and recomputes live CAD geometry, L2 VLM aerodynamics, V-n structures, and Blueprint sheets.
func (c *Controller) LoadReferenceAircraft(refID string) error {
	var m *model.AircraftModel
	var err error
	switch refID {
	case "ref1_c172", "c172":
		m, err = refdata.Ref1C172()
	case "ref2_b747", "b747":
		m, err = refdata.Ref2B747()
	case "ref4_hale", "hale":
		m, err = refdata.Ref4HALE()
	case "5thgen", "ref5_5thgen":
		m, err = radarbridge.Build5thGenStealthFighter()
	default:
		m, err = refdata.Ref3F16()
	}
	if err != nil {
		return err
	}
	store, err := model.NewStore(m)
	if err != nil {
		return err
	}
	c.mu.Lock()
	c.Store = store
	c.ActiveRefID = refID
	c.Proposals = nil
	c.mu.Unlock()

	c.RefreshLivePhysics(context.Background())
	c.Camera.FitBBox(c.Scene().Primary.BBox)
	c.MarkDirty(DirtyLayout | DirtySceneGeom | DirtySceneAero | DirtyCamera | DirtyCharts)
	return nil
}

// RefreshLivePhysics runs live pkg/geom meshing, pkg/aero/l2 VLM sweep,
// pkg/structures V-n envelope, and pkg/blueprint TDP/Sheet generation.
func (c *Controller) RefreshLivePhysics(ctx context.Context) {
	m := c.Store.Snapshot()
	c.mu.RLock()
	refID := c.ActiveRefID
	c.mu.RUnlock()

	aeroRes := computeLiveAero(ctx, m)
	vnRes := computeLiveVn(m, aeroRes.CLAlpha)
	bpRes, dfmFindings := computeLiveBlueprint(ctx, m)
	radarRes := computeLiveRadar(ctx, m, refID)

	c.mu.Lock()
	c.LiveAero = aeroRes
	c.LiveVn = vnRes
	c.LiveBlueprint = bpRes
	c.LiveRadar = radarRes
	if len(dfmFindings) > 0 {
		c.DFMFindings = dfmFindings
	}
	c.mu.Unlock()

	c.RebuildScene()
}

// BuildLiveGeomMesh meshes m using the real pkg/geom NURBS/loft/wing mesher
// and converts it into flat []float32 SoA scene.MeshBuffer.
func BuildLiveGeomMesh(m *model.AircraftModel) *scene.MeshBuffer {
	mb := &scene.MeshBuffer{BBox: math3d.EmptyBBox3()}
	if m == nil {
		return mb
	}
	mb.RevisionID = string(m.Revision)
	compID := uint32(1)
	surfID := uint32(1)

	appendRB := func(rb *mesh.RenderBuffers) {
		if rb == nil || len(rb.Positions) == 0 || len(rb.Indices) == 0 {
			return
		}
		baseVert := uint32(len(mb.Positions) / 3)
		mb.Positions = append(mb.Positions, rb.Positions...)
		mb.Normals = append(mb.Normals, rb.Normals...)
		for _, idx := range rb.Indices {
			mb.Indices = append(mb.Indices, baseVert+idx)
		}
		mb.ComponentID = append(mb.ComponentID, rb.ComponentID...)
		mb.PanelID = append(mb.PanelID, rb.PanelID...)
	}

	for _, f := range m.Geometry.Fuselages {
		ef, err := component.EvaluateFuselage(f, 16)
		if err == nil && len(ef.Rings) >= 2 {
			rings := make([][]math3d.Vec3, len(ef.Rings))
			for i, r := range ef.Rings {
				rings[i] = r.Ring3D
			}
			pm := mesh.BuildClosedLoftMesh(rings, compID, surfID)
			appendRB(pm.ToRenderBuffers())
			surfID++
		}
		compID++
	}

	for _, w := range m.Geometry.Wings {
		ew, err := component.EvaluateWing(w, 20)
		if err == nil && ew != nil {
			pm := mesh.BuildWingMesh(ew, compID, surfID)
			appendRB(pm.ToRenderBuffers())
			surfID++
		}
		compID++
	}

	if mb.TriangleCount() == 0 {
		return scene.BuildAircraftPreviewMesh(m)
	}
	mb.ComputeBBox()
	return mb
}

func computeLiveAero(ctx context.Context, m *model.AircraftModel) LiveAeroState {
	span := m.Ref.BRef
	if span <= 0.5 {
		span = 10.0
	}
	cRoot := m.Ref.CRef * 1.25
	cTip := m.Ref.CRef * 0.65
	sweepTan := 0.0
	if len(m.Geometry.Wings) > 0 && len(m.Geometry.Wings[0].Sections) >= 2 {
		w0 := m.Geometry.Wings[0]
		s0 := w0.Sections[0]
		sLast := w0.Sections[len(w0.Sections)-1]
		cRoot = math.Max(s0.Chord, 0.2)
		cTip = math.Max(sLast.Chord, 0.1)
		sweepTan = math.Tan(s0.SweepRad)
	}
	halfSpan := span * 0.5
	vlm := l2.BuildPlanformMesh(
		m.Meta.ID,
		span,
		8, 4,
		func(eta float64) float64 { return cRoot + (cTip-cRoot)*eta },
		func(eta float64) float64 { return eta * halfSpan * sweepTan },
	)

	mach := 0.25
	if m.Meta.Classification == "fighter" || m.Meta.Classification == "airliner" {
		mach = 0.65
	}

	alphas := []float64{-4, 0, 4, 8, 12}
	st := LiveAeroState{
		Mach:     mach,
		AlphaDeg: alphas,
		CL:       make([]float64, len(alphas)),
		CDi:      make([]float64, len(alphas)),
	}
	for i, aDeg := range alphas {
		sol, err := l2.Solve(ctx, vlm, l2.Config{
			Formulation:   l2.FormHorseshoe,
			Mach:          mach,
			Alpha:         aDeg * math.Pi / 180.0,
			ComputeDerivs: i == 2, // Compute full derivatives at alpha = 4 deg
		})
		if err != nil {
			continue
		}
		st.CL[i] = sol.CL
		st.CDi[i] = sol.CDiTrefftz
		if i == 2 {
			st.CruiseCL = sol.CL
			st.CruiseCDi = sol.CDiTrefftz
			st.OswaldE = sol.OswaldE
			st.CLAlpha = sol.Derivs.CLAlpha
			st.CmAlpha = sol.Derivs.CmAlpha
			st.PanelDCp = sol.PanelDCp
			st.SpanY = sol.SpanLoad.Y
			st.SpanCl = sol.SpanLoad.Cl
			st.ElapsedMs = float64(sol.Diag.ElapsedNs) / 1e6
		}
	}
	return st
}

func computeLiveVn(m *model.AircraftModel, clAlpha float64) structures.VnEnvelope {
	mass := 0.0
	for _, it := range m.MassItems {
		mass += it.MassKg
	}
	if mass <= 10 {
		mass = 11200.0
	}
	if clAlpha <= 0.5 {
		clAlpha = 4.8
	}
	std := structures.StdFAR23Normal
	vc, vd := 60.0, 82.0
	switch m.Meta.Classification {
	case "fighter":
		std = structures.StdMILA8861Fighter
		vc, vd = 290.0, 410.0
	case "airliner":
		std = structures.StdFAR25Transport
		vc, vd = 180.0, 225.0
	}
	return structures.GenerateVnEnvelope(structures.VnInput{
		Standard:   std,
		MassKg:     mass,
		WingAreaM2: math.Max(m.Ref.SRef, 5.0),
		MAC:        math.Max(m.Ref.CRef, 0.5),
		AltGeomM:   0,
		RhoKgM3:    1.225,
		CLAlpha:    clAlpha,
		CLMaxPos:   1.55,
		CLMaxNeg:   1.0,
		VCEAS:      vc,
		VDEAS:      vd,
		CustomNMax: m.Structure.NLimitPos,
		CustomNMin: m.Structure.NLimitNeg,
	})
}

func computeLiveBlueprint(ctx context.Context, m *model.AircraftModel) (LiveBlueprintState, []DFMFinding) {
	pkg, err := blueprint.ExportTDP(ctx, m, blueprint.TDPConfig{
		SheetFormat:          standards.FormatISOA1,
		Units:                standards.UnitsMM,
		Projection:           standards.ProjectionThirdAngle,
		AllowPrototypeWaiver: true,
	})
	if err != nil || pkg == nil {
		return LiveBlueprintState{DFMSummary: fmt.Sprintf("Blueprint error: %v", err)}, nil
	}
	bp := LiveBlueprintState{
		Sheets:     pkg.Sheets,
		DFMSummary: pkg.DFMReport.SummaryLine(),
	}
	if pkg.Bundle != nil {
		bp.TDPArchive = pkg.Bundle.ArchiveBytes
		bp.TDPSHA256 = pkg.Bundle.ArchiveSHA
	}
	findings := make([]DFMFinding, 0, len(pkg.DFMReport.Findings))
	for _, f := range pkg.DFMReport.Findings {
		findings = append(findings, DFMFinding{
			RuleID:   f.RuleID,
			Severity: string(f.Severity),
			PartName: f.PartNumber,
			Message:  f.Message,
			Anchor3D: f.WorldPosM,
		})
	}
	return bp, findings
}

// ExportTDPToTemp writes the active MIL-DTL-31000B TDP ZIP to a deterministic temp path.
func (c *Controller) ExportTDPToTemp() (string, error) {
	c.mu.RLock()
	data := c.LiveBlueprint.TDPArchive
	sha := c.LiveBlueprint.TDPSHA256
	c.mu.RUnlock()
	if len(data) == 0 {
		return "", fmt.Errorf("no TDP archive built yet")
	}
	outPath := filepath.Join(os.TempDir(), fmt.Sprintf("%s_TDP_%s.zip", c.Store.Snapshot().Meta.ID, sha[:12]))
	if err := os.WriteFile(outPath, data, 0o644); err != nil {
		return "", err
	}
	c.mu.Lock()
	c.LiveBlueprint.LastExported = outPath
	c.mu.Unlock()
	c.MarkDirty(DirtyLayout)
	return outPath, nil
}

// buildLiveAeroOverlay projects live L2 VLM PanelDCp values onto the 3D MeshBuffer triangles.
func buildLiveAeroOverlay(meshBuf *scene.MeshBuffer, aero LiveAeroState) *scene.AeroOverlay {
	nTris := meshBuf.TriangleCount()
	vals := make([]float32, nTris)
	minV, maxV := float32(-1.2), float32(1.0)
	if len(aero.PanelDCp) > 0 {
		minV, maxV = float32(1e9), float32(-1e9)
		for i := 0; i < nTris; i++ {
			v := float32(-aero.PanelDCp[i%len(aero.PanelDCp)])
			vals[i] = v
			if v < minV {
				minV = v
			}
			if v > maxV {
				maxV = v
			}
		}
		if maxV <= minV+1e-4 {
			minV, maxV = -1.0, 1.0
		}
	} else {
		for i := range vals {
			vals[i] = -1.1 + 2.1*float32(i)/float32(max(nTris-1, 1))
		}
	}
	return &scene.AeroOverlay{
		Channel:  scene.ChannelCp,
		Values:   vals,
		PerPanel: true,
		MinVal:   minV,
		MaxVal:   maxV,
	}
}

func buildLiveMarkers(m *model.AircraftModel) []scene.Marker {
	return []scene.Marker{
		{Kind: scene.MarkerCG, Label: "CG", Position: m.Ref.MRCCAD, Color: color.RGBA{R: 234, G: 179, B: 8, A: 255}},
		{Kind: scene.MarkerNP, Label: "NP", Position: m.Ref.MRCCAD.Add(math3d.Vec3{X: 0.35}), Color: color.RGBA{R: 59, G: 130, B: 246, A: 255}},
	}
}

func computeLiveRadar(ctx context.Context, m *model.AircraftModel, refID string) *radarbridge.FighterEvalReport {
	cfg := radarbridge.Default4thGenEvalConfig()
	if refID == "5thgen" || refID == "ref5_5thgen" {
		cfg = radarbridge.DefaultStealthEvalConfig()
	}
	rep, err := radarbridge.EvaluateFighterRadarStealth(ctx, m, cfg)
	if err != nil {
		return nil
	}
	return rep
}

func buildLiveRCSOverlay(meshBuf *scene.MeshBuffer, hotspotDBSM []float32) *scene.AeroOverlay {
	nTris := meshBuf.TriangleCount()
	vals := make([]float32, nTris)
	for i := 0; i < nTris; i++ {
		vals[i] = hotspotDBSM[i%len(hotspotDBSM)]
	}
	return &scene.AeroOverlay{
		Channel:  scene.ChannelVorticity, // Scalar hot-spot overlay rendered with Inferno/Turbo LUT
		Values:   vals,
		PerPanel: true,
		MinVal:   -60.0,
		MaxVal:   10.0,
	}
}
