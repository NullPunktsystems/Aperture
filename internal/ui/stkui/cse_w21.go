package stkui

import (
	"fmt"
	"image"
	"math"
	"strconv"
	"strings"
	"sync"

	"github.com/NullPunktsystems/santokki/stk"

	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

type cseShapeSidecar struct {
	mu             sync.Mutex
	selectedVert   int
	hoverVert      int
	mirrorY        bool
	mirrorZ        bool
	boundsAnchored bool
	boundsFusIdx   int
	boundsStaIdx   int
	minX           float64
	maxX           float64
	maxDim         float64
	stationX       float64
	stationWidth   float64
	stationHeight  float64

	canvasImg      *image.RGBA
	canvasVer      uint64
	canvasZoom     float64
	lastViewCX     float64
	lastViewCY     float64
	lastViewScale  float64
	lastPhysW      int
	lastPhysH      int
	dragActive           bool
	dragMoved            bool
	dragVert             int
	dragVerts            []int
	dragStartY           float64
	dragStartZ           float64
	dragFusIdx           int
	dragStaIdx           int
	dragOrigFus          model.FuselageSpec
	dragUpdatedFus       model.FuselageSpec
	dragHasUpdated       bool
	selectedVerts        map[int]struct{}
	marqueeActive        bool
	marqueeMoved         bool
	marqueeStartX        float32
	marqueeStartY        float32
	marqueeEndX          float32
	marqueeEndY          float32
	canvasBgImg          *image.RGBA
	canvasBgKey          cseCanvasStaticKey
	canvasBgValid        bool
	canvasCacheKey       cseCanvasCacheKey
	canvasCacheValid     bool
	canvasRasterCount    uint64
	curveBuf             [][2]float64
	superSharpnessActive bool
	sharpnessFusIdx      int
	sharpnessStaIdx      int
}

var (
	cseSidecarMu  sync.Mutex
	cseSidecarMap = make(map[*Shell]*cseShapeSidecar)
)

func (s *Shell) cseState() *cseShapeSidecar {
	if s == nil {
		return nil
	}
	cseSidecarMu.Lock()
	defer cseSidecarMu.Unlock()
	st, ok := cseSidecarMap[s]
	if !ok {
		st = &cseShapeSidecar{
			hoverVert:  -1,
			dragVert:   -1,
			mirrorY:    true,
			canvasZoom: 1.0,
			minX:       -1.0,
			maxX:       2.0,
			maxDim:     1.0,
		}
		cseSidecarMap[s] = st
	}
	return st
}

// cleanupCSEAndShapeState evicts per-*Shell CSE & Shape Mode sidecar state.
func (s *Shell) cleanupCSEAndShapeState() {
	if s == nil {
		return
	}
	cseSidecarMu.Lock()
	delete(cseSidecarMap, s)
	cseSidecarMu.Unlock()
}

func (s *Shell) activeCSEFuselageAndStation() (int, int, *model.FuselageSpec) {
	if s == nil || s.ctrl == nil || s.ctrl.Store == nil {
		return -1, -1, nil
	}
	snap := s.ctrl.Store.Snapshot()
	if snap == nil || len(snap.Geometry.Fuselages) == 0 {
		return -1, -1, nil
	}
	fIdx := s.ctrl.SelectedFuselageIndex()
	if fIdx < 0 || fIdx >= len(snap.Geometry.Fuselages) {
		fIdx = s.ctrl.ActiveFuselageIndex(snap)
	}
	if fIdx < 0 || fIdx >= len(snap.Geometry.Fuselages) {
		fIdx = 0
	}
	fus := snap.Geometry.Fuselages[fIdx]
	if len(fus.Sections) == 0 {
		return fIdx, -1, &fus
	}
	sIdx := s.ctrl.ActiveStation
	if sIdx < 0 {
		sIdx = 0
	} else if sIdx >= len(fus.Sections) {
		sIdx = len(fus.Sections) - 1
	}
	return fIdx, sIdx, &fus
}

func (s *Shell) parseEventCoordPair(ev stk.Event) (float64, float64, bool) {
	switch v := ev.Value.(type) {
	case [2]float64:
		if !math.IsNaN(v[0]) && !math.IsInf(v[0], 0) && !math.IsNaN(v[1]) && !math.IsInf(v[1], 0) {
			return v[0], v[1], true
		}
	case []float64:
		if len(v) >= 2 && !math.IsNaN(v[0]) && !math.IsInf(v[0], 0) && !math.IsNaN(v[1]) && !math.IsInf(v[1], 0) {
			return v[0], v[1], true
		}
	case string:
		parts := strings.Split(v, ",")
		if len(parts) == 2 {
			y, errY := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
			z, errZ := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
			if errY == nil && errZ == nil && !math.IsNaN(y) && !math.IsNaN(z) {
				return y, z, true
			}
		}
	}
	return 0, 0, false
}

func parseEventScalarMeters(ev stk.Event) (float64, bool) {
	if v, ok := eventFloat(ev.Value); ok && !math.IsNaN(v) && !math.IsInf(v, 0) {
		return v, true
	}
	if txt, ok := ev.Value.(string); ok {
		if v, err := strconv.ParseFloat(strings.TrimSpace(txt), 64); err == nil && !math.IsNaN(v) && !math.IsInf(v, 0) {
			return v, true
		}
	}
	return 0, false
}

// registerCSEAndShapeActions registers all Contract C2 2D CSE & 3D Shape Mode actions.
func (s *Shell) registerCSEAndShapeActions(a stk.Actions) {
	if s == nil || a == nil {
		return
	}

	openCSE := func(stk.Event) {
		if s.ctrl == nil {
			return
		}
		s.closePopups()
		if s.vp != nil {
			s.vp.CancelGizmoDrag()
		}
		if s.ctrl.FuselageHandlesVisible() {
			s.ctrl.SetFuselageShapeMode(false)
		}
		if s.ctrl.WingHandlesVisible() {
			s.ctrl.SetWingShapeMode(false)
		}
		if !s.ctrl.ShowLoopEditor {
			s.ctrl.SetLoopEditorOpen(true)
		}
		s.statusHint = "2D Cross-Section Editor open"
		s.syncCSEAndShapeState()
	}
	a["cse_open"] = openCSE
	a["ctx_open_cse"] = openCSE

	a["ctx_edit_shape"] = func(stk.Event) {
		s.closePopups()
		s.enterShapeModeForSelected()
	}

	a["cse_toggle_sym_y"] = func(stk.Event) {
		st := s.cseState()
		st.mu.Lock()
		st.mirrorY = !st.mirrorY
		on := st.mirrorY
		st.mu.Unlock()
		if on {
			s.statusHint = "CSE Y-symmetry enabled"
		} else {
			s.statusHint = "CSE Y-symmetry disabled"
		}
		s.syncCSEAndShapeState()
	}

	a["cse_toggle_sym_z"] = func(stk.Event) {
		st := s.cseState()
		st.mu.Lock()
		st.mirrorZ = !st.mirrorZ
		on := st.mirrorZ
		st.mu.Unlock()
		if on {
			s.statusHint = "CSE Z-symmetry enabled"
		} else {
			s.statusHint = "CSE Z-symmetry disabled"
		}
		s.syncCSEAndShapeState()
	}

	a["cse_slider_sharpness"] = func(ev stk.Event) {
		fIdx, sIdx, _ := s.activeCSEFuselageAndStation()
		if fIdx < 0 || sIdx < 0 {
			return
		}
		norm, ok := eventFloat(ev.Value)
		if !ok {
			return
		}
		t := clampF64(norm/1000.0, 0, 1)
		expVal := 1.0 + t*7.0 // [1.0 .. 8.0]
		if _, ok := s.ctrl.EditFuselageStationTracked(fIdx, sIdx, "Set CSE super-ellipse sharpness", func(sec *model.FuselageSection) {
			sec.Shape = "superellipse"
			sec.ExpTop = expVal
			sec.ExpBot = expVal
			w := math.Max(uiapp.MinFuselageStationDimM, sec.Width)
			h := math.Max(uiapp.MinFuselageStationDimM, sec.Height)
			ry, rz := w*0.5, h*0.5
			nPts := len(sec.ContourYZ)
			if nPts < 12 {
				nPts = 16
			}
			pts := make([][2]float64, nPts)
			invE := 2.0 / expVal
			for i := 0; i < nPts; i++ {
				th := 2.0 * math.Pi * float64(i) / float64(nPts)
				sinT, cosT := math.Sin(th), math.Cos(th)
				pts[i] = [2]float64{
					math.Copysign(math.Pow(math.Abs(sinT), invE), sinT) * ry,
					math.Copysign(math.Pow(math.Abs(cosT), invE), cosT) * rz,
				}
			}
			sec.ContourYZ = pts
		}); ok {
			st := s.cseState()
			st.mu.Lock()
			st.superSharpnessActive = true
			st.sharpnessFusIdx = fIdx
			st.sharpnessStaIdx = sIdx
			st.mu.Unlock()
			s.statusHint = fmt.Sprintf("Super-ellipse sharpness = %.2f", expVal)
			s.syncCSEAndShapeState()
		}
	}

	a["shape_insert_station"] = func(stk.Event) {
		fIdx, sIdx, fus := s.activeCSEFuselageAndStation()
		if fIdx < 0 || fus == nil || len(fus.Sections) < 2 {
			return
		}
		bayIdx := sIdx
		if bayIdx >= len(fus.Sections)-1 {
			bayIdx = len(fus.Sections) - 2
		}
		if s.ctrl.InsertFuselageStationAtBayMidpoint(fIdx, bayIdx) {
			s.statusHint = "Inserted fuselage station"
			s.syncCSEAndShapeState()
		}
	}

	a["shape_delete_station"] = func(stk.Event) {
		fIdx, sIdx, fus := s.activeCSEFuselageAndStation()
		if fIdx < 0 || sIdx < 0 || fus == nil || len(fus.Sections) <= 2 {
			return
		}
		if s.ctrl.DeleteFuselageStation(fIdx, sIdx) {
			s.statusHint = "Deleted fuselage station"
			s.syncCSEAndShapeState()
		}
	}

	a["shape_select_station"] = func(ev stk.Event) {
		if fn, ok := a["cse_select_station"]; ok && fn != nil {
			fn(ev)
		}
	}

	a["cse_close"] = func(stk.Event) {
		if s.ctrl == nil {
			return
		}
		s.ctrl.SetLoopEditorOpen(false)
		s.statusHint = "2D Cross-Section Editor closed"
		s.syncCSEAndShapeState()
	}

	a["cse_select_station"] = func(ev stk.Event) {
		if s.ctrl == nil {
			return
		}
		_, curIdx, fus := s.activeCSEFuselageAndStation()
		if fus == nil || len(fus.Sections) == 0 {
			return
		}
		nextIdx := ev.Index
		if str, ok := ev.Value.(string); ok {
			switch strings.ToLower(strings.TrimSpace(str)) {
			case "prev", "-":
				nextIdx = curIdx - 1
			case "next", "+":
				nextIdx = curIdx + 1
			default:
				if parsed, err := strconv.Atoi(strings.TrimSpace(str)); err == nil {
					nextIdx = parsed
				}
			}
		} else if v, ok := eventFloat(ev.Value); ok {
			nextIdx = int(math.Round(v))
		}
		if nextIdx < 0 {
			nextIdx = 0
		} else if nextIdx >= len(fus.Sections) {
			nextIdx = len(fus.Sections) - 1
		}
		s.ctrl.SetActiveStation(nextIdx)
		s.syncCSEAndShapeState()
	}

	a["cse_station_prev"] = func(stk.Event) {
		if s.ctrl != nil {
			s.ctrl.StepActiveStation(-1)
			s.syncCSEAndShapeState()
		}
	}

	a["cse_station_next"] = func(stk.Event) {
		if s.ctrl != nil {
			s.ctrl.StepActiveStation(+1)
			s.syncCSEAndShapeState()
		}
	}

	a["cse_set_station_x"] = func(ev stk.Event) {
		fIdx, sIdx, _ := s.activeCSEFuselageAndStation()
		if fIdx < 0 || sIdx < 0 {
			return
		}
		newX, ok := parseEventScalarMeters(ev)
		if !ok {
			return
		}
		if newIdx, moved := s.ctrl.MoveFuselageStationX(fIdx, sIdx, newX); moved {
			s.statusHint = fmt.Sprintf("Station %d X = %.3f m", newIdx+1, newX)
			s.syncCSEAndShapeState()
		}
	}

	a["cse_slider_station_x"] = func(ev stk.Event) {
		fIdx, sIdx, fus := s.activeCSEFuselageAndStation()
		if fIdx < 0 || sIdx < 0 || fus == nil {
			return
		}
		norm, ok := eventFloat(ev.Value)
		if !ok {
			return
		}
		t := math.Max(0, math.Min(1, norm/1000.0))
		minX, maxX, _ := s.anchoredCSEBounds(fIdx, sIdx, *fus)
		newX := minX + t*(maxX-minX)
		if newIdx, moved := s.ctrl.MoveFuselageStationX(fIdx, sIdx, newX); moved {
			st := s.cseState()
			st.mu.Lock()
			st.boundsStaIdx = newIdx
			st.mu.Unlock()
			s.statusHint = fmt.Sprintf("Station %d X = %.3f m", newIdx+1, newX)
			s.syncCSEAndShapeState()
		}
	}

	a["cse_set_width"] = func(ev stk.Event) {
		fIdx, sIdx, fus := s.activeCSEFuselageAndStation()
		if fIdx < 0 || sIdx < 0 || fus == nil {
			return
		}
		w, ok := parseEventScalarMeters(ev)
		if !ok {
			return
		}
		if s.ctrl.SetFuselageStationDims(fIdx, sIdx, w, fus.Sections[sIdx].Height) {
			s.statusHint = fmt.Sprintf("Station %d width = %.3f m", sIdx+1, math.Max(uiapp.MinStationDimM, w))
			s.syncCSEAndShapeState()
		}
	}

	a["cse_slider_width"] = func(ev stk.Event) {
		fIdx, sIdx, fus := s.activeCSEFuselageAndStation()
		if fIdx < 0 || sIdx < 0 || fus == nil {
			return
		}
		norm, ok := eventFloat(ev.Value)
		if !ok {
			return
		}
		t := math.Max(0, math.Min(1, norm/1000.0))
		_, _, maxDim := s.anchoredCSEBounds(fIdx, sIdx, *fus)
		w := uiapp.MinStationDimM + t*(maxDim-uiapp.MinStationDimM)
		if s.ctrl.SetFuselageStationDims(fIdx, sIdx, w, fus.Sections[sIdx].Height) {
			s.syncCSEAndShapeState()
		}
	}

	a["cse_set_height"] = func(ev stk.Event) {
		fIdx, sIdx, fus := s.activeCSEFuselageAndStation()
		if fIdx < 0 || sIdx < 0 || fus == nil {
			return
		}
		h, ok := parseEventScalarMeters(ev)
		if !ok {
			return
		}
		if s.ctrl.SetFuselageStationDims(fIdx, sIdx, fus.Sections[sIdx].Width, h) {
			s.statusHint = fmt.Sprintf("Station %d height = %.3f m", sIdx+1, math.Max(uiapp.MinStationDimM, h))
			s.syncCSEAndShapeState()
		}
	}

	a["cse_slider_height"] = func(ev stk.Event) {
		fIdx, sIdx, fus := s.activeCSEFuselageAndStation()
		if fIdx < 0 || sIdx < 0 || fus == nil {
			return
		}
		norm, ok := eventFloat(ev.Value)
		if !ok {
			return
		}
		t := math.Max(0, math.Min(1, norm/1000.0))
		_, _, maxDim := s.anchoredCSEBounds(fIdx, sIdx, *fus)
		h := uiapp.MinStationDimM + t*(maxDim-uiapp.MinStationDimM)
		if s.ctrl.SetFuselageStationDims(fIdx, sIdx, fus.Sections[sIdx].Width, h) {
			s.syncCSEAndShapeState()
		}
	}

	applyPreset := func(preset, label string) func(stk.Event) {
		return func(stk.Event) {
			fIdx, sIdx, _ := s.activeCSEFuselageAndStation()
			if fIdx < 0 || sIdx < 0 {
				return
			}
			st := s.cseState()
			st.mu.Lock()
			st.superSharpnessActive = false
			st.mu.Unlock()
			if s.ctrl.ApplyFuselageStationPreset(fIdx, sIdx, preset) {
				s.statusHint = fmt.Sprintf("Station %d preset: %s", sIdx+1, label)
				s.syncCSEAndShapeState()
			}
		}
	}
	a["cse_preset_ellipse"] = applyPreset("ellipse", "Ellipse")
	a["cse_preset_chine"] = applyPreset("chine", "Chine")
	a["cse_preset_super"] = applyPreset("super", "Superellipse")
	a["cse_preset_square"] = applyPreset("square", "Square")

	a["cse_vertex_prev"] = func(stk.Event) {
		st := s.cseState()
		st.mu.Lock()
		next := st.selectedVert
		if next > 0 {
			next--
		}
		st.setSingleSelectedVertLocked(next)
		st.mu.Unlock()
		s.syncCSEAndShapeState()
	}

	a["cse_vertex_next"] = func(stk.Event) {
		_, sIdx, fus := s.activeCSEFuselageAndStation()
		if fus == nil || sIdx < 0 {
			return
		}
		nVert := len(fus.Sections[sIdx].ContourYZ)
		if nVert < 3 {
			nVert = 16
		}
		st := s.cseState()
		st.mu.Lock()
		st.setSingleSelectedVertLocked((st.selectedVert + 1) % nVert)
		st.mu.Unlock()
		s.syncCSEAndShapeState()
	}

	a["cse_vertex_move"] = func(ev stk.Event) {
		fIdx, sIdx, _ := s.activeCSEFuselageAndStation()
		if fIdx < 0 || sIdx < 0 {
			return
		}
		y, z, ok := s.parseEventCoordPair(ev)
		if !ok {
			return
		}
		st := s.cseState()
		st.mu.Lock()
		vIdx := st.selectedVert
		if ev.Index >= 0 && ev.Index != 0 {
			vIdx = ev.Index
			st.selectedVert = vIdx
		}
		mirrorY := st.mirrorY
		st.mu.Unlock()
		if s.ctrl.MoveFuselageContourVertex(fIdx, sIdx, vIdx, y, z, mirrorY) {
			s.statusHint = fmt.Sprintf("Vertex %d moved to (%.3f, %.3f)", vIdx+1, y, z)
			s.syncCSEAndShapeState()
		}
	}

	a["cse_vertex_insert"] = func(ev stk.Event) {
		fIdx, sIdx, _ := s.activeCSEFuselageAndStation()
		if fIdx < 0 || sIdx < 0 {
			return
		}
		st := s.cseState()
		st.mu.Lock()
		afterIdx := st.selectedVert
		if ev.Index > 0 {
			afterIdx = ev.Index
		}
		st.mu.Unlock()
		if newV, ok := s.ctrl.InsertFuselageContourVertex(fIdx, sIdx, afterIdx); ok {
			st.mu.Lock()
			st.setSingleSelectedVertLocked(newV)
			st.mu.Unlock()
			s.statusHint = fmt.Sprintf("Inserted contour vertex %d", newV+1)
			s.syncCSEAndShapeState()
		}
	}

	a["cse_vertex_delete"] = func(ev stk.Event) {
		fIdx, sIdx, _ := s.activeCSEFuselageAndStation()
		if fIdx < 0 || sIdx < 0 {
			return
		}
		st := s.cseState()
		st.mu.Lock()
		vIdx := st.selectedVert
		if ev.Index > 0 {
			vIdx = ev.Index
		}
		st.mu.Unlock()
		if s.ctrl.DeleteFuselageContourVertex(fIdx, sIdx, vIdx) {
			st.mu.Lock()
			next := st.selectedVert
			if next > 0 {
				next--
			}
			st.setSingleSelectedVertLocked(next)
			st.mu.Unlock()
			s.statusHint = "Deleted contour vertex"
			s.syncCSEAndShapeState()
		}
	}

	a["cse_vertex_mirror"] = func(stk.Event) {
		fIdx, sIdx, _ := s.activeCSEFuselageAndStation()
		if fIdx < 0 || sIdx < 0 {
			return
		}
		if s.ctrl.MirrorFuselageContourY(fIdx, sIdx) {
			s.statusHint = "Mirrored cross-section across Y=0"
			s.syncCSEAndShapeState()
		}
	}

	a["cse_extrude_station"] = func(stk.Event) {
		fIdx, sIdx, _ := s.activeCSEFuselageAndStation()
		if fIdx < 0 || sIdx < 0 {
			return
		}
		if newIdx, ok := s.ctrl.ExtrudeFuselageStation(fIdx, sIdx); ok {
			s.statusHint = fmt.Sprintf("Extruded station %d", newIdx+1)
			s.syncCSEAndShapeState()
		}
	}

	a["shape_toggle_fuselage"] = func(stk.Event) {
		if s.ctrl == nil {
			return
		}
		s.closePopups()
		if s.vp != nil {
			s.vp.CancelGizmoDrag()
		}
		if s.ctrl.ShowLoopEditor {
			s.ctrl.SetLoopEditorOpen(false)
		}
		if s.ctrl.SelectedFuselageIndex() < 0 && s.ctrl.Store != nil {
			if snap := s.ctrl.Store.Snapshot(); snap != nil && len(snap.Geometry.Fuselages) > 0 {
				s.ctrl.SetMultiSelection([]uint32{1}, nil, false, true)
			}
		}
		active := s.ctrl.ToggleFuselageShapeMode()
		if active {
			s.statusHint = "3D Fuselage Shape Mode active (Esc to exit)"
		} else {
			s.statusHint = "3D Fuselage Shape Mode off"
		}
		s.syncCSEAndShapeState()
	}

	a["shape_toggle_wing"] = func(stk.Event) {
		if s.ctrl == nil {
			return
		}
		s.closePopups()
		if s.vp != nil {
			s.vp.CancelGizmoDrag()
		}
		if s.ctrl.ShowLoopEditor {
			s.ctrl.SetLoopEditorOpen(false)
		}
		if s.ctrl.SelectedWingIndex() < 0 && s.ctrl.Store != nil {
			if snap := s.ctrl.Store.Snapshot(); snap != nil && len(snap.Geometry.Wings) > 0 {
				wCompID := uint32(len(snap.Geometry.Fuselages) + 1)
				s.ctrl.SetMultiSelection([]uint32{wCompID}, nil, false, true)
			}
		}
		active := s.ctrl.ToggleWingShapeMode()
		if active {
			s.statusHint = "3D Wing Shape Mode active (Esc to exit)"
		} else {
			s.statusHint = "3D Wing Shape Mode off"
		}
		s.syncCSEAndShapeState()
	}
}

// syncCSEAndShapeState syncs 2D CSE & 3D Shape Mode state into s.app.
func (s *Shell) anchoredCSEBounds(fIdx, sIdx int, fus model.FuselageSpec) (minX, maxX, maxDim float64) {
	st := s.cseState()
	st.mu.Lock()
	defer st.mu.Unlock()
	needAnchor := !st.boundsAnchored || st.boundsFusIdx != fIdx || st.boundsStaIdx != sIdx
	if !needAnchor && sIdx >= 0 && sIdx < len(fus.Sections) {
		sec := fus.Sections[sIdx]
		if sec.StationX < st.minX-1e-6 || sec.StationX > st.maxX+1e-6 ||
			sec.Width > st.maxDim+1e-6 || sec.Height > st.maxDim+1e-6 {
			needAnchor = true
		}
	}
	if needAnchor {
		st.minX, st.maxX, st.maxDim = uiapp.AdaptiveFuselageStationBounds(fus)
		st.boundsFusIdx = fIdx
		st.boundsStaIdx = sIdx
		st.boundsAnchored = true
	}
	return st.minX, st.maxX, st.maxDim
}

func (s *Shell) syncCSEAndShapeState() {
	if s == nil || s.ctrl == nil {
		return
	}
	st := s.cseState()
	showCSE := s.ctrl.ShowLoopEditor
	fusShape := s.ctrl.FuselageHandlesVisible()
	wingShape := s.ctrl.WingHandlesVisible()

	fIdx, sIdx, fus := s.activeCSEFuselageAndStation()
	staCount := 0
	staLabel := "Station 0 / 0"
	xLabel := "0.000 m"
	wLabel := "0.000 m"
	hLabel := "0.000 m"
	boundsLabel := "0.00 - 1.00 m"
	vertLabel := "Vertex 1 / 16"
	xNorm := 500
	wNorm := 500
	hNorm := 500
	sharpNorm := 143
	sharpLabel := "2.00"
	preset := "ellipse"
	st.mu.Lock()
	symY := st.mirrorY
	symZ := st.mirrorZ
	sharpOverride := st.superSharpnessActive && st.sharpnessFusIdx == fIdx && st.sharpnessStaIdx == sIdx
	st.mu.Unlock()
	isSquarePreset := false
	isSuperPreset := false

	if fus != nil && sIdx >= 0 && sIdx < len(fus.Sections) {
		staCount = len(fus.Sections)
		sec := fus.Sections[sIdx]
		minX, maxX, maxDim := s.anchoredCSEBounds(fIdx, sIdx, *fus)
		spanX := math.Max(1e-6, maxX-minX)
		spanD := math.Max(1e-6, maxDim-uiapp.MinStationDimM)

		xNorm = int(math.Round(math.Max(0, math.Min(1, (sec.StationX-minX)/spanX)) * 1000.0))
		wNorm = int(math.Round(math.Max(0, math.Min(1, (sec.Width-uiapp.MinStationDimM)/spanD)) * 1000.0))
		hNorm = int(math.Round(math.Max(0, math.Min(1, (sec.Height-uiapp.MinStationDimM)/spanD)) * 1000.0))
		expVal := sec.ExpTop
		if expVal <= 0 {
			expVal = 2.0
		}
		sharpNorm = int(math.Round(clampF64((expVal-1.0)/7.0, 0, 1) * 1000.0))
		sharpLabel = fmt.Sprintf("%.2f", expVal)

		staLabel = fmt.Sprintf("Station %d / %d (%s)", sIdx+1, staCount, fus.Name)
		xLabel = fmt.Sprintf("%.3f m", sec.StationX)
		wLabel = fmt.Sprintf("%.3f m", sec.Width)
		hLabel = fmt.Sprintf("%.3f m", sec.Height)
		boundsLabel = fmt.Sprintf("X [%.2f..%.2f m] | Max %.2f m", minX, maxX, maxDim)
		preset = strings.ToLower(strings.TrimSpace(sec.Shape))
		if preset == "" {
			preset = "ellipse"
		}
		switch preset {
		case "square":
			isSquarePreset = true
		case "superellipse":
			if !sharpOverride && math.Abs(sec.ExpTop-6.0) < 1e-3 && math.Abs(sec.ExpBot-6.0) < 1e-3 {
				isSquarePreset = true
			} else {
				isSuperPreset = true
			}
		}

		nVert := len(sec.ContourYZ)
		if nVert < 3 {
			nVert = 16
		}
		st.mu.Lock()
		if st.selectedVert < 0 && len(st.selectedVerts) == 0 {
			st.selectedVert = 0
		} else if st.selectedVert >= nVert {
			st.setSingleSelectedVertLocked(nVert - 1)
		}
		vIdx := st.selectedVert
		selCount := st.selectedVertCountLocked()
		st.minX = minX
		st.maxX = maxX
		st.maxDim = maxDim
		st.stationX = sec.StationX
		st.stationWidth = sec.Width
		st.stationHeight = sec.Height
		st.mu.Unlock()
		if selCount > 1 {
			vertLabel = fmt.Sprintf("%d / %d Verts", selCount, nVert)
		} else if vIdx >= 0 {
			vertLabel = fmt.Sprintf("Vertex %d / %d", vIdx+1, nVert)
		} else {
			vertLabel = fmt.Sprintf("0 / %d Verts", nVert)
		}
	}
	_ = fIdx

	if s.proj != nil {
		if dst := s.proj.State(); dst != nil {
			dst["showCSE"] = showCSE
			dst["showExplorer"] = s.ctrl.ShowLeftDock && !showCSE
			dst["fuselageShapeMode"] = fusShape
			dst["wingShapeMode"] = wingShape
			dst["cseStationIdx"] = max(0, sIdx)
			dst["cseStationCount"] = staCount
			dst["cseStationLabel"] = staLabel
			dst["cseStationXNorm"] = xNorm
			dst["cseWidthNorm"] = wNorm
			dst["cseHeightNorm"] = hNorm
			dst["cseStationXLabel"] = xLabel
			dst["cseWidthLabel"] = wLabel
			dst["cseHeightLabel"] = hLabel
			dst["cseBoundsLabel"] = boundsLabel
			dst["cseVertexLabel"] = vertLabel
			dst["cseSymY"] = symY
			dst["cseSymZ"] = symZ
			dst["cseSharpnessNorm"] = sharpNorm
			dst["cseSharpnessLabel"] = sharpLabel
			dst["csePresetEllipse"] = preset == "ellipse"
			dst["csePresetChine"] = preset == "chine"
			dst["csePresetSuper"] = isSuperPreset
			dst["csePresetSquare"] = isSquarePreset
			dst["cseShowSharpness"] = isSuperPreset
		}
	}
}

func (s *Shell) setCSEStatusHint(msg string) {
	if s == nil {
		return
	}
	s.asyncHintMu.Lock()
	s.statusHint = msg
	s.asyncHintMu.Unlock()
}

// handleCSEDeleteVertex deletes the selected 2D CSE contour vertex when CSE is
// open without deleting the 3D fuselage, returning true if consumed.
func (s *Shell) handleCSEDeleteVertex() bool {
	if s == nil || s.ctrl == nil || !s.ctrl.ShowLoopEditor {
		return false
	}
	fIdx, sIdx, _ := s.activeCSEFuselageAndStation()
	if fIdx < 0 || sIdx < 0 {
		return true
	}
	st := s.cseState()
	st.mu.Lock()
	vIdx := st.selectedVert
	st.mu.Unlock()
	if s.ctrl.DeleteFuselageContourVertex(fIdx, sIdx, vIdx) {
		st.mu.Lock()
		next := st.selectedVert
		if next > 0 {
			next--
		}
		st.setSingleSelectedVertLocked(next)
		st.mu.Unlock()
		s.setCSEStatusHint("Deleted contour vertex")
		s.syncCSEAndShapeState()
	}
	return true
}

// handleCSEEscapeStep closes 2D CSE only (keeping selection) and returns true if
// CSE was open.
func (s *Shell) handleCSEEscapeStep() bool {
	if s == nil || s.ctrl == nil || !s.ctrl.ShowLoopEditor {
		return false
	}
	s.cancelCSECanvasDrag()
	s.ctrl.SetLoopEditorOpen(false)
	if s.vp != nil {
		s.vp.cancelShapeHandleDrag()
	}
	s.ctrl.ClearPreview()
	s.setCSEStatusHint("2D Cross-Section Editor closed")
	s.syncCSEAndShapeState()
	return true
}

// handleShapeModeEscapeStep exits 3D Fuselage or Wing Shape Mode only (keeping
// selection) and returns true if either shape mode was active.
func (s *Shell) handleShapeModeEscapeStep() bool {
	if s == nil || s.ctrl == nil {
		return false
	}
	closed := false
	if s.ctrl.FuselageHandlesVisible() {
		s.ctrl.SetFuselageShapeMode(false)
		closed = true
	}
	if s.ctrl.WingHandlesVisible() {
		s.ctrl.SetWingShapeMode(false)
		closed = true
	}
	if closed {
		if s.vp != nil {
			s.vp.cancelShapeHandleDrag()
		}
		s.ctrl.ClearPreview()
		s.setCSEStatusHint("Exited 3D Shape Mode")
		s.syncCSEAndShapeState()
	}
	return closed
}

// enterShapeModeForSelected enters 3D Fuselage or Wing Shape Mode for the
// currently selected fuselage or wing, returning true if entered.
func (s *Shell) enterShapeModeForSelected() bool {
	if s == nil || s.ctrl == nil {
		return false
	}
	if s.ctrl.SelectedFuselageIndex() >= 0 {
		if s.vp != nil {
			s.vp.CancelGizmoDrag()
		}
		if s.ctrl.ShowLoopEditor {
			s.ctrl.SetLoopEditorOpen(false)
		}
		s.ctrl.SetWingShapeMode(false)
		s.ctrl.SetFuselageShapeMode(true)
		s.setCSEStatusHint("3D Fuselage Shape Mode active (Esc to exit)")
		s.syncCSEAndShapeState()
		return true
	}
	if s.ctrl.SelectedWingIndex() >= 0 {
		if s.vp != nil {
			s.vp.CancelGizmoDrag()
		}
		if s.ctrl.ShowLoopEditor {
			s.ctrl.SetLoopEditorOpen(false)
		}
		s.ctrl.SetFuselageShapeMode(false)
		s.ctrl.SetWingShapeMode(true)
		s.setCSEStatusHint("3D Wing Shape Mode active (Esc to exit)")
		s.syncCSEAndShapeState()
		return true
	}
	return false
}

// handleCSEAndShapeEscape closes 2D CSE or 3D Shape Mode cleanly while keeping
// the active fuselage or wing selected, returning true if a mode was closed.
func (s *Shell) handleCSEAndShapeEscape() bool {
	if s.handleCSEEscapeStep() {
		return true
	}
	return s.handleShapeModeEscapeStep()
}
