//go:build internal_research

package app

import (
	"context"
	"fmt"
	"math"
	"sort"

	"github.com/NullPunktsystems/Aperture/pkg/aerocomp/isar"
	"github.com/NullPunktsystems/Aperture/pkg/evo"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	radarbridge "github.com/NullPunktsystems/Aperture/pkg/radar/bridge"
	"github.com/NullPunktsystems/Aperture/pkg/radar/ram"
	"github.com/NullPunktsystems/Aperture/pkg/radar/rcs"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	gjapp "github.com/NullPunktsystems/Gongjang-core/pkg/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

type researchObservablesState struct {
	RadarBand    ram.Band
	RadarRAMName string
	LiveRadar    *radarbridge.FighterEvalReport
}

type researchISARState struct {
	ISAR    *isar.Image
	ISARRev model.RevisionID
}

func defaultInitialRef() (string, *model.AircraftModel) {
	m, err := refdata.Ref3F16()
	if err != nil {
		m = defaultDemoAircraft()
	}
	return "ref3_f16", m
}

func defaultInitialMach() float64 {
	return 0.85
}

func defaultFallbackRefID() string {
	return "ref3_f16"
}

func defaultFallbackRefModel() (*model.AircraftModel, error) {
	return refdata.Ref3F16()
}

func defaultWorkstationFallbackRefID() string {
	return "5thgen"
}

func registerResearchRefFactories(factories map[string]func() (*model.AircraftModel, error)) {
	factories["ref3_f16"] = refdata.Ref3F16
	factories["5thgen"] = radarbridge.Build5thGenStealthFighter
	factories["arrow-x1"] = refdata.ArrowX1
}

func (c *Controller) initObservablesDefaults() {
	c.RadarBand = ram.BandX
	c.RadarRAMName = "PEC"
}

func (c *Controller) setRadarRAMName(name string) {
	c.RadarRAMName = name
}

func (c *Controller) clearObservablesLocked() {
	c.LiveRadar = nil
}

func (c *Controller) computeObservablesSnapshot(ctx context.Context, m *model.AircraftModel, refID string, deltaRCSdB float64) any {
	c.mu.RLock()
	band := c.RadarBand
	ramName := c.RadarRAMName
	c.mu.RUnlock()
	if band == "" {
		band = ram.BandX
	}
	return computeLiveRadar(ctx, m, refID, band, ramName, deltaRCSdB)
}

func (c *Controller) applyObservablesLocked(res any) {
	if rep, ok := res.(*radarbridge.FighterEvalReport); ok {
		c.LiveRadar = rep
	}
}

func (c *Controller) buildSceneRCSOverlay(meshBuf *scene.MeshBuffer) *scene.AeroOverlay {
	c.mu.RLock()
	rep := c.LiveRadar
	c.mu.RUnlock()
	if rep == nil || rep.RCS == nil || len(rep.RCS.FacetHotspotDBSM) == 0 {
		return nil
	}
	return buildLiveRCSOverlay(meshBuf, rep.RCS.FacetHotspotDBSM)
}

// ObservablesEnabled reports whether low-observable/radar analysis is compiled into this build.
func (c *Controller) ObservablesEnabled() bool { return true }

// RadarFrontalDBSM returns the frontal median RCS when observables analysis is enabled.
func (c *Controller) RadarFrontalDBSM() (float64, bool) {
	if c == nil || c.LiveRadar == nil || c.LiveRadar.RCS == nil {
		return 0, false
	}
	return c.LiveRadar.RCS.Frontal.MedianDBSM, true
}

// RadarBVRDeltaKm returns the first-look range delta when observables analysis is enabled.
func (c *Controller) RadarBVRDeltaKm() (float64, bool) {
	if c == nil || c.LiveRadar == nil || len(c.LiveRadar.Engagements) == 0 {
		return 0, false
	}
	return c.LiveRadar.Engagements[0].FirstLookDeltaKm, true
}

// RadarRAMLabel returns the active coating label when observables analysis is enabled.
func (c *Controller) RadarRAMLabel() string {
	if c == nil {
		return ""
	}
	return c.RadarRAMName
}

func observablesPluginTabs() []gjapp.TabSpec {
	return []gjapp.TabSpec{{ID: "stealth", Label: "Stealth", Kind: gjapp.TabCustom}}
}

func defaultEvoBehaviorAxisOptions() [3]EvoBehaviorAxisOption {
	return [3]EvoBehaviorAxisOption{
		{Label: "L/D vs Stealth RCS", Axes: [2]string{"L_D", "neg_rcs"}},
		{Label: "Range vs Turn Rate", Axes: [2]string{"L_D", "stealth_agility"}},
		{Label: "Mass vs Static Margin", Axes: [2]string{"wing_mass_kg", "static_margin_pct"}},
	}
}

func formatEvoResearchBestMetric(part evo.PartKind, ev evo.GenerationEvent) (string, bool) {
	switch part {
	case evo.PartFullAircraft, evo.PartWingPlanform:
		if ld, ok := ev.BestMetrics["L_D"]; ok {
			if rcsVal, ok2 := ev.BestMetrics["frontal_rcs_dbsm"]; ok2 {
				return fmt.Sprintf("Best L/D %.1f · RCS %.1f dBsm", ld, rcsVal), true
			}
		}
	case evo.PartStealthChineTail:
		if rcsVal, ok := ev.BestMetrics["frontal_rcs_dbsm"]; ok {
			return fmt.Sprintf("Frontal RCS %.1f dBsm", rcsVal), true
		}
	}
	return "", false
}

// SetRadarConfig updates IEEE radar band and RAM coating and re-runs live RCS + BVR evaluation.
func (c *Controller) SetRadarConfig(band ram.Band, ramName string) {
	m := c.Store.Snapshot()
	c.mu.Lock()
	c.RadarBand = band
	c.RadarRAMName = ramName
	refID := c.ActiveRefID
	deltaRCS := c.LiveHWDeltas.DeltaRCSdB
	c.mu.Unlock()

	rep := computeLiveRadar(context.Background(), m, refID, band, ramName, deltaRCS)
	c.mu.Lock()
	c.LiveRadar = rep
	c.mu.Unlock()

	c.RebuildScene()
	c.MarkDirty(DirtyCharts | DirtySceneAero | DirtyLayout)
}

// EnsureISARImage lazily synthesizes a 2D Down-Range x Cross-Range ISAR scatterer image.
func (c *Controller) EnsureISARImage() *isar.Image {
	m := c.Store.Snapshot()
	c.mu.RLock()
	if c.LiveCompete.ISAR != nil && c.LiveCompete.ISARRev == m.Revision {
		img := c.LiveCompete.ISAR
		c.mu.RUnlock()
		return img
	}
	c.mu.RUnlock()

	cfg := isar.DefaultConfig()
	cfg.NFreq = 32
	cfg.NAspect = 32
	cfg.TopK = 6

	var img *isar.Image
	if pm, err := radarbridge.BuildAircraftPanelMesh(m); err == nil && pm != nil {
		solver := rcs.NewSolver(pm, rcs.DefaultConfig())
		img, _ = isar.Synthesize(context.Background(), solver, cfg)
	}
	if img == nil {
		img, _ = isar.SynthesizeFromScatterers([]isar.PointScatterer{
			{PosCAD: math3d.Vec3{X: 1.5, Y: 0, Z: 0}, RCSM2: 1.0, ComponentHint: "Nose Radome"},
			{PosCAD: math3d.Vec3{X: 5.5, Y: 0.9, Z: 0}, RCSM2: 1.8, ComponentHint: "Intake Lip"},
			{PosCAD: math3d.Vec3{X: 12.0, Y: 0, Z: 1.2}, RCSM2: 1.4, ComponentHint: "Vertical Tail Root"},
		}, cfg)
	}

	c.mu.Lock()
	c.LiveCompete.ISAR = img
	c.LiveCompete.ISARRev = m.Revision
	c.mu.Unlock()
	return img
}

func freqForBand(b ram.Band) float64 {
	switch b {
	case ram.BandVHF:
		return 150e6
	case ram.BandL:
		return 1.3e9
	case ram.BandS:
		return 3.0e9
	case ram.BandC:
		return 6.0e9
	case ram.BandKu:
		return 15.0e9
	default:
		return 10.0e9 // X-Band
	}
}

func ramStackForName(name string, freqHz float64) *ram.Stack {
	switch name {
	case "Ferrite":
		return ram.CarbonylIronRAM(0.0022)
	case "Salisbury":
		return ram.SalisburyScreen(freqHz, 4.0)
	case "Jaumann":
		return ram.JaumannAbsorber(freqHz, 3)
	case "Broadband":
		return ram.BroadbandStealthRAM()
	default:
		return nil // PEC
	}
}

func computeLiveRadar(ctx context.Context, m *model.AircraftModel, refID string, band ram.Band, ramName string, deltaRCSdB float64) *radarbridge.FighterEvalReport {
	cfg := radarbridge.Default4thGenEvalConfig()
	if refID == "5thgen" || refID == "ref5_5thgen" {
		cfg = radarbridge.DefaultStealthEvalConfig()
	}
	cfg.FreqHz = freqForBand(band)
	if ramName != "" {
		if ramName == "PEC" {
			cfg.RAMStack = nil
			cfg.EdgeRAMFactor = 1.0
		} else {
			cfg.RAMStack = ramStackForName(ramName, cfg.FreqHz)
			cfg.EdgeRAMFactor = 0.25
		}
	}
	rep, err := radarbridge.EvaluateFighterRadarStealth(ctx, m, cfg)
	if err != nil {
		return nil
	}
	if rep != nil && rep.RCS != nil && deltaRCSdB > 1e-6 {
		linScale := math.Pow(10.0, deltaRCSdB/10.0)
		applySector := func(b *rcs.SectorBudget) {
			b.MedianM2 *= linScale
			b.MedianDBSM += deltaRCSdB
			b.MeanM2 *= linScale
			b.MeanDBSM += deltaRCSdB
			b.PeakM2 *= linScale
			b.PeakDBSM += deltaRCSdB
		}
		applySector(&rep.RCS.Frontal)
		applySector(&rep.RCS.Beam)
		applySector(&rep.RCS.Rear)
		applySector(&rep.RCS.AllAspect)
		for i := range rep.RCS.Samples {
			rep.RCS.Samples[i].TotalM2 *= linScale
			rep.RCS.Samples[i].TotalDBSM += deltaRCSdB
		}
	}
	return rep
}

func buildLiveRCSOverlay(meshBuf *scene.MeshBuffer, hotspotDBSM []float32) *scene.AeroOverlay {
	nTris := meshBuf.TriangleCount()
	vals := make([]float32, nTris)
	if nTris == 0 || len(hotspotDBSM) == 0 {
		return &scene.AeroOverlay{Channel: scene.ChannelVorticity, Values: vals, PerPanel: true, MinVal: -50, MaxVal: 0}
	}
	for i := 0; i < nTris; i++ {
		vals[i] = hotspotDBSM[i%len(hotspotDBSM)]
	}
	sorted := make([]float64, len(hotspotDBSM))
	for i, v := range hotspotDBSM {
		sorted[i] = float64(v)
	}
	sort.Float64s(sorted)
	p10 := sorted[len(sorted)*10/100]
	p99 := sorted[min(len(sorted)-1, len(sorted)*99/100)]
	if p99-p10 < 12.0 {
		mid := 0.5 * (p10 + p99)
		p10 = mid - 6.0
		p99 = mid + 6.0
	}
	return &scene.AeroOverlay{
		Channel:  scene.ChannelVorticity,
		Values:   vals,
		PerPanel: true,
		MinVal:   float32(p10),
		MaxVal:   float32(p99),
	}
}
