package app

import (
	"context"
	"fmt"
	"hash/fnv"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	bpbridge "github.com/NullPunktsystems/Aperture/pkg/blueprint/bridge"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/standards"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/vector"
)

// BlueprintLayerMask encodes visibility toggles for Blueprint Studio layers.
type BlueprintLayerMask uint8

const (
	BlueprintLayerOML BlueprintLayerMask = 1 << iota
	BlueprintLayerDims
	BlueprintLayerChrome
	BlueprintLayerStruct
	BlueprintLayerAll = BlueprintLayerOML | BlueprintLayerDims | BlueprintLayerChrome | BlueprintLayerStruct
)

// BlueprintLayerVisible reports whether a standards layer belongs to an enabled mask bit.
func BlueprintLayerVisible(mask BlueprintLayerMask, layer standards.LayerID) bool {
	s := strings.ToUpper(string(layer))
	switch {
	case strings.Contains(s, "BORDER"), strings.Contains(s, "TITLE"), strings.Contains(s, "NOTE"):
		return mask&BlueprintLayerChrome != 0
	case strings.Contains(s, "DIM"), strings.Contains(s, "GDT"), strings.Contains(s, "ANNO"), strings.Contains(s, "CALLOUT"):
		return mask&BlueprintLayerDims != 0
	case strings.Contains(s, "CENTER"), strings.Contains(s, "STRUCT"), strings.Contains(s, "SPAR"), strings.Contains(s, "RIB"), strings.Contains(s, "FASTENER"), strings.Contains(s, "SECTION"), strings.Contains(s, "HIDDEN"):
		return mask&BlueprintLayerStruct != 0
	default:
		return mask&BlueprintLayerOML != 0
	}
}

// BlueprintDrawKey uniquely identifies a cached off-thread blueprint sheet draw-list.
type BlueprintDrawKey struct {
	ModelRev   uint64
	SheetID    string
	WidthPx    int
	HeightPx   int
	DarkTheme  bool
	LayerMask  BlueprintLayerMask
	ScaleMilli int
}

// BlueprintTextDrawItem is a pre-filtered horizontal text label in sheet mm coordinates.
type BlueprintTextDrawItem struct {
	Content  string
	PosMM    [2]float64
	HeightMM float64
	Align    vector.TextAlign
}

// BlueprintLayerDrawList holds pre-grouped, pre-tessellated, pre-stroked sheet geometry
// for a single ASME/ISO layer in sheet-mm coordinates so the Gio UI thread only projects
// and submits paths without heavy CPU tessellation or text stroking.
type BlueprintLayerDrawList struct {
	LayerID          standards.LayerID
	Color            color.NRGBA
	WidthMM          float64
	FillPolys        [][][2]float64
	StrokeSegs       [][2][2]float64
	OpenPolys        [][][2]float64
	ClosedPolys      [][][2]float64
	Beziers          [][4][2]float64
	HorizTexts       []BlueprintTextDrawItem
	StrokedTextPolys [][][2]float64
	StrokedTextHMax  float64
}

// BlueprintDrawList is an immutable compiled draw-list for one blueprint sheet.
type BlueprintDrawList struct {
	Key    BlueprintDrawKey
	Layers []BlueprintLayerDrawList
}

// BlueprintAsyncStatus is a thread-safe snapshot of in-flight blueprint sheet/export/DFM jobs.
type BlueprintAsyncStatus struct {
	SheetRendering bool
	ExportRunning  bool
	ExportStatus   string
	DFMRunning     bool
	DFMStatus      string
}

type blueprintAsyncState struct {
	mu sync.Mutex

	// Bounded cache keyed by BlueprintDrawKey (evicted on model revision change or >24 entries).
	cacheRev   uint64
	cache      map[BlueprintDrawKey]*BlueprintDrawList
	cacheOrder []BlueprintDrawKey

	// Cancellable sheet draw-list builder state.
	sheetGen     uint64
	sheetCancel  context.CancelFunc
	sheetPending bool
	sheetKey     BlueprintDrawKey

	// Cancellable export job state (SVG, HTML+SVG ZIP, TDP, STEP, PDF, IGES, STL, 3MF, glTF).
	exportGen     uint64
	exportCancel  context.CancelFunc
	exportRunning bool
	exportStatus  string

	// Cancellable DFM auto-repair job state.
	dfmGen     uint64
	dfmCancel  context.CancelFunc
	dfmRunning bool
	dfmStatus  string
}

func (c *Controller) blueprintAsync() *blueprintAsyncState {
	c.bpAsyncOnce.Do(func() {
		c.bpAsync = &blueprintAsyncState{
			cache: make(map[BlueprintDrawKey]*BlueprintDrawList, 16),
		}
	})
	return c.bpAsync
}

// BlueprintModelRevision returns a monotonic revision key combining model/physics/TDP revisions
// so cached blueprint draw-lists invalidate automatically when the aircraft changes.
func (c *Controller) BlueprintModelRevision() uint64 {
	if c == nil {
		return 0
	}
	h := fnv.New64a()
	var buf [16]byte
	pGen := c.physicsGen.Load()
	sVer := c.sceneVersion.Load()
	for i := 0; i < 8; i++ {
		buf[i] = byte(pGen >> (8 * i))
		buf[8+i] = byte(sVer >> (8 * i))
	}
	_, _ = h.Write(buf[:])
	c.mu.RLock()
	sha := c.LiveBlueprint.TDPSHA256
	nSheets := len(c.LiveBlueprint.Sheets)
	c.mu.RUnlock()
	if sha != "" {
		_, _ = h.Write([]byte(sha))
	}
	_, _ = h.Write([]byte{byte(nSheets), byte(nSheets >> 8)})
	return h.Sum64()
}

// BlueprintSnapshot returns a race-safe shallow copy of LiveBlueprintState.
func (c *Controller) BlueprintSnapshot() LiveBlueprintState {
	if c == nil {
		return LiveBlueprintState{}
	}
	c.mu.RLock()
	bp := c.LiveBlueprint
	c.mu.RUnlock()
	return bp
}

// BlueprintAndDFMSnapshot returns race-safe copies of LiveBlueprintState and DFMFindings.
func (c *Controller) BlueprintAndDFMSnapshot() (LiveBlueprintState, []DFMFinding) {
	if c == nil {
		return LiveBlueprintState{}, nil
	}
	c.mu.RLock()
	bp := c.LiveBlueprint
	findings := make([]DFMFinding, len(c.DFMFindings))
	copy(findings, c.DFMFindings)
	c.mu.RUnlock()
	return bp, findings
}

// SelectBlueprintSheet updates the active blueprint sheet index immediately (<1ms)
// and invalidates the UI so selection feedback appears on the same frame.
func (c *Controller) SelectBlueprintSheet(idx int) bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	n := len(c.LiveBlueprint.Sheets)
	if n == 0 || idx < 0 || idx >= n {
		c.mu.Unlock()
		return false
	}
	changed := c.LiveBlueprint.ActiveSheet != idx
	c.LiveBlueprint.ActiveSheet = idx
	c.mu.Unlock()
	if changed {
		c.MarkDirty(DirtyLayout)
	}
	return changed
}

// BlueprintAsyncState returns a race-safe snapshot of async sheet/export/DFM status.
func (c *Controller) BlueprintAsyncState() BlueprintAsyncStatus {
	if c == nil {
		return BlueprintAsyncStatus{}
	}
	st := c.blueprintAsync()
	st.mu.Lock()
	out := BlueprintAsyncStatus{
		SheetRendering: st.sheetPending,
		ExportRunning:  st.exportRunning,
		ExportStatus:   st.exportStatus,
		DFMRunning:     st.dfmRunning,
		DFMStatus:      st.dfmStatus,
	}
	st.mu.Unlock()
	return out
}

// ClearBlueprintExportStatus clears the inline export status message.
func (c *Controller) ClearBlueprintExportStatus() {
	if c == nil {
		return
	}
	st := c.blueprintAsync()
	st.mu.Lock()
	if !st.exportRunning {
		st.exportStatus = ""
	}
	st.mu.Unlock()
}

// BlueprintDrawListCacheLen reports the number of cached sheet draw-lists (for tests/telemetry).
func (c *Controller) BlueprintDrawListCacheLen() int {
	if c == nil {
		return 0
	}
	st := c.blueprintAsync()
	st.mu.Lock()
	n := len(st.cache)
	st.mu.Unlock()
	return n
}

// RequestBlueprintDrawList looks up a cached compiled draw-list for key.
// On cache hit, returns (dl, false) immediately with zero goroutine spawns.
// On cache miss, cancels any stale in-flight sheet build, starts a cancellable background
// goroutine to compile sheet, and returns (fallbackForSameSheet, true).
func (c *Controller) RequestBlueprintDrawList(
	key BlueprintDrawKey,
	sheet *vector.SheetDocument,
	scale float64,
	defaultInk color.NRGBA,
) (*BlueprintDrawList, bool) {
	if c == nil || sheet == nil {
		return nil, false
	}
	st := c.blueprintAsync()
	st.mu.Lock()

	// Evict cache when model revision changes.
	if st.cacheRev != key.ModelRev {
		st.cacheRev = key.ModelRev
		clear(st.cache)
		st.cacheOrder = st.cacheOrder[:0]
	}

	if dl, ok := st.cache[key]; ok {
		// Exact cache hit: cancel any pending build for another key.
		if st.sheetPending && st.sheetKey != key {
			if st.sheetCancel != nil {
				st.sheetCancel()
				st.sheetCancel = nil
			}
			st.sheetPending = false
		}
		st.mu.Unlock()
		return dl, false
	}

	// Look for a same-sheet fallback (e.g. during zoom/resize) so pan/zoom never blanks.
	var fallback *BlueprintDrawList
	for k, dl := range st.cache {
		if k.ModelRev == key.ModelRev &&
			k.SheetID == key.SheetID &&
			k.DarkTheme == key.DarkTheme &&
			k.LayerMask == key.LayerMask {
			fallback = dl
			break
		}
	}

	// If this exact key is already building in the background, don't restart it.
	if st.sheetPending && st.sheetKey == key {
		st.mu.Unlock()
		return fallback, true
	}

	// Cancel stale in-flight build and spawn a new cancellable worker.
	if st.sheetCancel != nil {
		st.sheetCancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	st.sheetGen++
	gen := st.sheetGen
	st.sheetCancel = cancel
	st.sheetPending = true
	st.sheetKey = key
	st.mu.Unlock()

	go func() {
		defer cancel()
		dl := compileBlueprintDrawList(ctx, key, sheet, scale, defaultInk)
		if ctx.Err() != nil || dl == nil {
			st.mu.Lock()
			if st.sheetGen == gen {
				st.sheetPending = false
				st.sheetCancel = nil
			}
			st.mu.Unlock()
			return
		}
		st.mu.Lock()
		if st.cacheRev == key.ModelRev {
			if _, exists := st.cache[key]; !exists {
				const maxCachedSheets = 24
				if len(st.cacheOrder) >= maxCachedSheets {
					evict := st.cacheOrder[0]
					st.cacheOrder = st.cacheOrder[1:]
					delete(st.cache, evict)
				}
				st.cacheOrder = append(st.cacheOrder, key)
			}
			st.cache[key] = dl
		}
		if st.sheetGen == gen {
			st.sheetPending = false
			st.sheetCancel = nil
		}
		st.mu.Unlock()
		c.MarkDirty(DirtyLayout)
	}()

	return fallback, true
}

// StartExportSheetSVGAsync exports a single SheetDocument to SVG on a background goroutine.
func (c *Controller) StartExportSheetSVGAsync(sheet *vector.SheetDocument) {
	if c == nil || sheet == nil {
		return
	}
	if err := evalgate.CheckASMETDPExport(); err != nil {
		st := c.blueprintAsync()
		st.mu.Lock()
		st.exportStatus = "Offline .nplic license required for ASME/ISO SVG export"
		st.mu.Unlock()
		c.NotifyLicenseRequired("EXPORT", "ASME Y14.5 / ISO 128 SVG blueprint export requires an offline .nplic license.")
		return
	}
	outDir := c.blueprintExportDir()
	sheetID := sheet.SheetID
	c.startBlueprintExportJob("Exporting SVG…", func(ctx context.Context) (string, error) {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		svgBytes, err := vector.ExportSVG(sheet)
		if err != nil {
			return "", fmt.Errorf("SVG error: %w", err)
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		name := fmt.Sprintf("aperture_blueprint_%s.svg", sanitizeBlueprintFileID(sheetID))
		outPath := filepath.Join(outDir, name)
		if err := os.WriteFile(outPath, svgBytes, 0o644); err != nil {
			return "", fmt.Errorf("SVG write failed: %w", err)
		}
		return fmt.Sprintf("Exported %s (%d KB)", outPath, max(1, len(svgBytes)/1024)), nil
	})
}

// StartExportInteractiveZipAsync exports the offline interactive HTML+SVG ZIP off-thread.
func (c *Controller) StartExportInteractiveZipAsync() {
	if c == nil {
		return
	}
	if err := evalgate.CheckASMETDPExport(); err != nil {
		st := c.blueprintAsync()
		st.mu.Lock()
		st.exportStatus = "Offline .nplic license required for ASME/ISO blueprint ZIP export"
		st.mu.Unlock()
		c.NotifyLicenseRequired("EXPORT", "ASME Y14.5 / ISO 128 blueprint ZIP export requires an offline .nplic license.")
		return
	}
	m, hw := c.ModelAndHardwareSnapshot()
	if m == nil {
		st := c.blueprintAsync()
		st.mu.Lock()
		st.exportStatus = "No active aircraft model"
		st.mu.Unlock()
		c.MarkDirty(DirtyLayout)
		return
	}
	outDir := c.blueprintExportDir()
	modelID := m.Meta.ID
	c.startBlueprintExportJob("Exporting HTML+SVG ZIP…", func(ctx context.Context) (string, error) {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		zipBytes, err := bpbridge.ExportInteractiveBlueprintZip(m, hw)
		if err != nil {
			return "", fmt.Errorf("HTML+SVG ZIP error: %w", err)
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		name := fmt.Sprintf("aperture_%s_iso_blueprints.zip", sanitizeBlueprintFileID(modelID))
		outPath := filepath.Join(outDir, name)
		if err := os.WriteFile(outPath, zipBytes, 0o644); err != nil {
			return "", fmt.Errorf("ZIP write failed: %w", err)
		}
		return fmt.Sprintf("Exported %s (%d KB)", outPath, max(1, len(zipBytes)/1024)), nil
	})
}

// StartExportFormatAsync runs TDP/STEP/PDF/IGES/STL/3MF/glTF export off the UI thread.
func (c *Controller) StartExportFormatAsync(formatID string) {
	if c == nil {
		return
	}
	id := strings.ToLower(strings.TrimSpace(formatID))
	var gateErr error
	var notice string
	switch id {
	case "step", "dxf":
		var snap = c.Store.Snapshot()
		gateErr = evalgate.CheckSTEPOrDXFExport(snap)
		notice = "Free Evaluation permits STEP AP242 & 1:1 DXF only on the unmodified Cessna 172 reference model. Activate .nplic to export user models."
	case "", "tdp_zip":
		gateErr = evalgate.CheckASMETDPExport()
		notice = "ASME Y14.5 / ISO 128 TDP export requires an offline .nplic license."
	default:
		gateErr = evalgate.CheckFeature(evalgate.FeatureCADExport)
		notice = fmt.Sprintf("%s CAD export requires an offline .nplic license.", strings.ToUpper(id))
	}
	if gateErr != nil {
		st := c.blueprintAsync()
		st.mu.Lock()
		st.exportStatus = notice
		st.mu.Unlock()
		c.NotifyLicenseRequired("EXPORT", notice)
		return
	}
	label := "Exporting TDP…"
	switch id {
	case "pdf":
		label = "Exporting PDF…"
	case "step":
		label = "Exporting STEP…"
	case "iges":
		label = "Exporting IGES…"
	case "stl":
		label = "Exporting STL…"
	case "3mf":
		label = "Exporting 3MF…"
	case "gltf":
		label = "Exporting glTF…"
	case "", "tdp_zip":
		label = "Exporting TDP…"
	default:
		label = fmt.Sprintf("Exporting %s…", strings.ToUpper(id))
	}
	c.startBlueprintExportJob(label, func(ctx context.Context) (string, error) {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		outPath, err := c.ExportFormatToTemp(id)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("Exported %s", filepath.Base(outPath)), nil
	})
}

func (c *Controller) startBlueprintExportJob(pendingLabel string, fn func(ctx context.Context) (string, error)) {
	st := c.blueprintAsync()
	st.mu.Lock()
	if st.exportCancel != nil {
		st.exportCancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	st.exportGen++
	gen := st.exportGen
	st.exportCancel = cancel
	st.exportRunning = true
	st.exportStatus = pendingLabel
	st.mu.Unlock()
	c.MarkDirty(DirtyLayout)

	go func() {
		defer cancel()
		msg, err := fn(ctx)
		st.mu.Lock()
		if st.exportGen == gen {
			st.exportRunning = false
			st.exportCancel = nil
			if ctx.Err() == nil {
				if err != nil {
					st.exportStatus = err.Error()
				} else {
					st.exportStatus = msg
				}
			}
		}
		st.mu.Unlock()
		c.MarkDirty(DirtyLayout)
	}()
}

// StartAutoRepairDFMAsync runs DFM tolerance auto-repair and live refresh off the UI thread.
func (c *Controller) StartAutoRepairDFMAsync() {
	if c == nil {
		return
	}
	st := c.blueprintAsync()
	st.mu.Lock()
	if st.dfmCancel != nil {
		st.dfmCancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	st.dfmGen++
	gen := st.dfmGen
	st.dfmCancel = cancel
	st.dfmRunning = true
	st.dfmStatus = "Running DFM auto-repair…"
	st.mu.Unlock()
	c.MarkDirty(DirtyLayout)

	go func() {
		defer cancel()
		if ctx.Err() != nil {
			return
		}
		err := c.AutoRepairDFM()
		st.mu.Lock()
		if st.dfmGen == gen {
			st.dfmRunning = false
			st.dfmCancel = nil
			if ctx.Err() == nil {
				if err != nil {
					st.dfmStatus = fmt.Sprintf("DFM repair failed: %v", err)
				} else {
					st.dfmStatus = "DFM auto-repair complete"
				}
			}
		}
		st.mu.Unlock()
		c.MarkDirty(DirtyLayout)
	}()
}

// CancelBlueprintAsync cancels all in-flight blueprint sheet, export, and DFM goroutines.
func (c *Controller) CancelBlueprintAsync() {
	if c == nil {
		return
	}
	st := c.blueprintAsync()
	st.mu.Lock()
	if st.sheetCancel != nil {
		st.sheetCancel()
		st.sheetCancel = nil
	}
	st.sheetPending = false
	if st.exportCancel != nil {
		st.exportCancel()
		st.exportCancel = nil
	}
	st.exportRunning = false
	if st.dfmCancel != nil {
		st.dfmCancel()
		st.dfmCancel = nil
	}
	st.dfmRunning = false
	st.mu.Unlock()
}

func (c *Controller) blueprintExportDir() string {
	outDir := os.TempDir()
	c.mu.RLock()
	projPath := c.ProjectPath
	c.mu.RUnlock()
	if projPath != "" {
		if dir := filepath.Dir(projPath); dir != "" && dir != "." {
			if info, statErr := os.Stat(dir); statErr == nil && info.IsDir() {
				outDir = dir
			}
		}
	}
	return outDir
}

func sanitizeBlueprintFileID(id string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(id) {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	res := strings.Trim(b.String(), "_")
	if res == "" {
		return "sheet"
	}
	return res
}

func compileBlueprintDrawList(
	ctx context.Context,
	key BlueprintDrawKey,
	sh *vector.SheetDocument,
	scale float64,
	defaultInk color.NRGBA,
) *BlueprintDrawList {
	if sh == nil || ctx.Err() != nil {
		return nil
	}
	if scale <= 0 {
		scale = 1.0
	}

	layerSeen := make(map[standards.LayerID]bool, 12)
	layerOrder := make([]standards.LayerID, 0, 12)
	addLayer := func(lid standards.LayerID) {
		if !layerSeen[lid] && BlueprintLayerVisible(key.LayerMask, lid) {
			layerSeen[lid] = true
			layerOrder = append(layerOrder, lid)
		}
	}
	for _, ln := range sh.Lines {
		addLayer(ln.Layer)
	}
	for _, pl := range sh.Polylines {
		addLayer(pl.Layer)
	}
	for _, ci := range sh.Circles {
		addLayer(ci.Layer)
	}
	for _, a := range sh.Arcs {
		addLayer(a.Layer)
	}
	for _, bz := range sh.Beziers {
		addLayer(bz.Layer)
	}
	for _, tx := range sh.Texts {
		addLayer(tx.Layer)
	}

	layers := make([]BlueprintLayerDrawList, 0, len(layerOrder))
	for _, lid := range layerOrder {
		if ctx.Err() != nil {
			return nil
		}
		st := standards.StyleForLayer(lid)
		col := parseBlueprintLayerColor(st, key.DarkTheme, defaultInk)
		widthMM, dashMM := blueprintStrokeSpec(st)

		ld := BlueprintLayerDrawList{
			LayerID: lid,
			Color:   col,
			WidthMM: widthMM,
		}

		// Ensure dash segments remain legible on screen.
		var dashEffMM []float64
		if len(dashMM) > 0 {
			dashEffMM = make([]float64, len(dashMM))
			for i, d := range dashMM {
				minPx := 2.2
				if i%2 == 1 {
					minPx = 1.6
				}
				minMM := minPx / scale
				if d < minMM {
					d = minMM
				}
				dashEffMM[i] = d
			}
		}

		for _, pl := range sh.Polylines {
			if pl.Layer != lid || len(pl.Points) < 2 {
				continue
			}
			if pl.Filled {
				if len(pl.Points) < 3 {
					continue
				}
				poly := make([][2]float64, len(pl.Points))
				for i, pt := range pl.Points {
					poly[i] = [2]float64{pt.X, pt.Y}
				}
				ld.FillPolys = append(ld.FillPolys, poly)
				continue
			}
			if len(dashEffMM) > 0 {
				for i := 0; i < len(pl.Points)-1; i++ {
					appendDashedSegMM(&ld.StrokeSegs, [2]float64{pl.Points[i].X, pl.Points[i].Y}, [2]float64{pl.Points[i+1].X, pl.Points[i+1].Y}, dashEffMM)
				}
				if pl.Closed {
					last := pl.Points[len(pl.Points)-1]
					first := pl.Points[0]
					appendDashedSegMM(&ld.StrokeSegs, [2]float64{last.X, last.Y}, [2]float64{first.X, first.Y}, dashEffMM)
				}
			} else {
				poly := make([][2]float64, len(pl.Points))
				for i, pt := range pl.Points {
					poly[i] = [2]float64{pt.X, pt.Y}
				}
				if pl.Closed {
					ld.ClosedPolys = append(ld.ClosedPolys, poly)
				} else {
					ld.OpenPolys = append(ld.OpenPolys, poly)
				}
			}
		}

		for _, ln := range sh.Lines {
			if ln.Layer != lid {
				continue
			}
			a := [2]float64{ln.A.X, ln.A.Y}
			b := [2]float64{ln.B.X, ln.B.Y}
			if len(dashEffMM) > 0 {
				appendDashedSegMM(&ld.StrokeSegs, a, b, dashEffMM)
			} else {
				ld.StrokeSegs = append(ld.StrokeSegs, [2][2]float64{a, b})
			}
		}

		for _, ci := range sh.Circles {
			if ci.Layer != lid || ci.Radius <= 0 {
				continue
			}
			segs := clampIntApp(int(math.Ceil(math.Max(32, ci.Radius*scale*0.6))), 32, 256)
			poly := make([][2]float64, segs)
			for i := 0; i < segs; i++ {
				ang := float64(i) * 2.0 * math.Pi / float64(segs)
				poly[i] = [2]float64{ci.Center.X + ci.Radius*math.Cos(ang), ci.Center.Y + ci.Radius*math.Sin(ang)}
			}
			ld.ClosedPolys = append(ld.ClosedPolys, poly)
		}

		for _, a := range sh.Arcs {
			if a.Layer != lid || a.Radius <= 0 {
				continue
			}
			sweep := a.EndRad - a.StartRad
			segs := clampIntApp(int(math.Ceil(math.Max(20, math.Abs(sweep)*a.Radius*scale*0.18))), 20, 192)
			poly := make([][2]float64, segs+1)
			for i := 0; i <= segs; i++ {
				ang := a.StartRad + sweep*float64(i)/float64(segs)
				poly[i] = [2]float64{a.Center.X + a.Radius*math.Cos(ang), a.Center.Y + a.Radius*math.Sin(ang)}
			}
			ld.OpenPolys = append(ld.OpenPolys, poly)
		}

		for _, bz := range sh.Beziers {
			if bz.Layer != lid {
				continue
			}
			ld.Beziers = append(ld.Beziers, [4][2]float64{
				{bz.P0.X, bz.P0.Y},
				{bz.P1.X, bz.P1.Y},
				{bz.P2.X, bz.P2.Y},
				{bz.P3.X, bz.P3.Y},
			})
		}

		for _, tx := range sh.Texts {
			if tx.Layer != lid || tx.Content == "" {
				continue
			}
			hPx := tx.HeightMM * scale
			if hPx < 1.5 {
				continue
			}
			if math.Abs(tx.AngleRad) < 1e-4 && hPx >= 5.5 {
				ld.HorizTexts = append(ld.HorizTexts, BlueprintTextDrawItem{
					Content:  tx.Content,
					PosMM:    [2]float64{tx.Pos.X, tx.Pos.Y},
					HeightMM: tx.HeightMM,
					Align:    tx.Align,
				})
				continue
			}
			if tx.HeightMM > ld.StrokedTextHMax {
				ld.StrokedTextHMax = tx.HeightMM
			}
			for _, poly := range vector.StrokeText(tx) {
				if len(poly) < 2 {
					continue
				}
				pts := make([][2]float64, len(poly))
				for i, pt := range poly {
					pts[i] = [2]float64{pt.X, pt.Y}
				}
				ld.StrokedTextPolys = append(ld.StrokedTextPolys, pts)
			}
		}

		layers = append(layers, ld)
	}

	return &BlueprintDrawList{
		Key:    key,
		Layers: layers,
	}
}

func appendDashedSegMM(dst *[][2][2]float64, a, b [2]float64, dashMM []float64) {
	dx := b[0] - a[0]
	dy := b[1] - a[1]
	dist := math.Hypot(dx, dy)
	if dist < 1e-6 {
		return
	}
	ux, uy := dx/dist, dy/dist
	pos := 0.0
	idx := 0
	for pos < dist {
		seg := dashMM[idx%len(dashMM)]
		next := math.Min(dist, pos+seg)
		if idx%2 == 0 {
			*dst = append(*dst, [2][2]float64{
				{a[0] + ux*pos, a[1] + uy*pos},
				{a[0] + ux*next, a[1] + uy*next},
			})
		}
		pos = next
		idx++
	}
}

func blueprintStrokeSpec(st standards.LayerStyle) (float64, []float64) {
	switch st.ID {
	case standards.LayerOMLVisible:
		return 0.70, nil
	case standards.LayerIMLVisible:
		return 0.35, nil
	case standards.LayerHidden:
		return 0.20, []float64{3.0, 1.5}
	case standards.LayerCenterline:
		return 0.18, []float64{10.0, 1.5, 2.0, 1.5}
	case standards.LayerSectionCut:
		return 0.45, []float64{12.0, 2.0, 2.0, 2.0}
	case standards.LayerDimGDT:
		return 0.22, nil
	case standards.LayerHatch:
		return 0.18, nil
	case standards.LayerTitleBlock:
		return 0.35, nil
	default:
		return st.WidthMM, st.DashMM
	}
}

func parseBlueprintLayerColor(st standards.LayerStyle, dark bool, fallback color.NRGBA) color.NRGBA {
	hexStr := st.ScreenHex
	if !dark && st.PrintHex != "" {
		hexStr = st.PrintHex
	}
	hexStr = strings.TrimPrefix(strings.TrimSpace(hexStr), "#")
	if len(hexStr) == 6 {
		if v, err := strconv.ParseUint(hexStr, 16, 32); err == nil {
			return color.NRGBA{
				R: uint8((v >> 16) & 0xFF),
				G: uint8((v >> 8) & 0xFF),
				B: uint8(v & 0xFF),
				A: 0xFF,
			}
		}
	}
	return fallback
}

func clampIntApp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
