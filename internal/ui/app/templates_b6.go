package app

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/appbase"
)

// CaptureCSEProfileFromSection normalizes a FuselageSection into a reusable CSEProfileTemplate.
func CaptureCSEProfileFromSection(sec model.FuselageSection) CSEProfileTemplate {
	effW, effH := FuselageSectionEffectiveDims(sec)
	if !isFinite(effW) || effW < 1e-3 {
		effW = 1.0
	}
	if !isFinite(effH) || effH < 1e-3 {
		effH = 1.0
	}
	shape := strings.TrimSpace(sec.Shape)
	if shape == "" {
		shape = "ellipse"
	}
	prof := CSEProfileTemplate{
		Shape:           shape,
		Width:           effW,
		Height:          effH,
		ExpTop:          sec.ExpTop,
		ExpBot:          sec.ExpBot,
		RotateDeg:       sec.RotateDeg,
		PanelMaterial:   sec.PanelMaterial,
		OpenLoop:        sec.OpenLoop,
		OpenArcStartDeg: sec.OpenArcStartDeg,
		OpenArcEndDeg:   sec.OpenArcEndDeg,
	}
	if len(sec.ContourYZ) >= 3 {
		prof.NormalizedContourYZ = make([][2]float64, len(sec.ContourYZ))
		for i, pt := range sec.ContourYZ {
			prof.NormalizedContourYZ[i] = [2]float64{pt[0] / effW, pt[1] / effH}
		}
	}
	return prof
}

// ApplyCSEProfileToSection applies prof onto dst while preserving dst's axial StationX, CenterZ, and OffsetY.
func ApplyCSEProfileToSection(dst *model.FuselageSection, prof CSEProfileTemplate) {
	if dst == nil {
		return
	}
	targetW, targetH := FuselageSectionEffectiveDims(*dst)
	if !isFinite(targetW) || targetW < 1e-3 {
		targetW = prof.Width
	}
	if !isFinite(targetH) || targetH < 1e-3 {
		targetH = prof.Height
	}
	dst.Shape = prof.Shape
	dst.Width = targetW
	dst.Height = targetH
	dst.ExpTop = prof.ExpTop
	dst.ExpBot = prof.ExpBot
	dst.RotateDeg = prof.RotateDeg
	dst.PanelMaterial = prof.PanelMaterial
	dst.OpenLoop = prof.OpenLoop
	dst.OpenArcStartDeg = prof.OpenArcStartDeg
	dst.OpenArcEndDeg = prof.OpenArcEndDeg
	if len(prof.NormalizedContourYZ) >= 3 {
		dst.ContourYZ = make([][2]float64, len(prof.NormalizedContourYZ))
		for i, pt := range prof.NormalizedContourYZ {
			dst.ContourYZ[i] = [2]float64{pt[0] * targetW, pt[1] * targetH}
		}
	} else {
		dst.ContourYZ = nil
	}
}

// SaveSelectionAsTemplate captures the currently selected fuselage/pod, wing/tail/boom assembly,
// or active CSE cross-section profile into the Controller's TemplateStore.
func SaveSelectionAsTemplate(c *Controller, name, category string, tags []string) (*Template, error) {
	if c == nil || c.Store == nil {
		return nil, errors.New("controller is not initialized")
	}
	cleanName := strings.TrimSpace(name)
	if cleanName == "" {
		return nil, errors.New("template name is required")
	}
	store, err := c.TemplateStore()
	if err != nil {
		return nil, err
	}

	m := c.Store.Snapshot()
	if m == nil {
		return nil, errors.New("no active aircraft model")
	}

	c.mu.RLock()
	loopOpen := c.ShowLoopEditor
	activeStation := c.ActiveStation
	c.mu.RUnlock()

	comps, _ := c.SelectedSnapshots()
	nFus := len(m.Geometry.Fuselages)
	var selFus []model.FuselageSpec
	var selWings []model.WingSpec
	for _, cid := range comps {
		idx := int(cid)
		if idx >= 1 && idx <= nFus {
			selFus = append(selFus, cloneFuselageSpec(m.Geometry.Fuselages[idx-1]))
		} else if wIdx := idx - nFus - 1; wIdx >= 0 && wIdx < len(m.Geometry.Wings) {
			selWings = append(selWings, deepCloneWingSpec(m.Geometry.Wings[wIdx]))
		}
	}

	tpl := &Template{
		SchemaVersion: TemplateSchemaVersion,
		Name:          cleanName,
		Category:      strings.TrimSpace(category),
		Tags:          normalizeTemplateTags(tags),
	}

	switch {
	case loopOpen && len(selWings) == 0 && len(selFus) <= 1 && nFus > 0:
		fIdx := c.ActiveFuselageIndex(m)
		if fIdx < 0 || fIdx >= nFus || len(m.Geometry.Fuselages[fIdx].Sections) == 0 {
			return nil, errors.New("no active fuselage station available for CSE profile")
		}
		fus := m.Geometry.Fuselages[fIdx]
		sIdx := clampInt(activeStation, 0, len(fus.Sections)-1)
		prof := CaptureCSEProfileFromSection(fus.Sections[sIdx])
		tpl.Kind = TemplateKindCSEProfile
		if tpl.Category == "" {
			tpl.Category = "CSE Profiles"
		}
		tpl.CSEProfile = &prof
	case len(selFus) == 1 && len(selWings) == 0:
		f := selFus[0]
		tpl.Kind = TemplateKindFuselage
		if tpl.Category == "" {
			tpl.Category = "Pods"
		}
		tpl.Fuselage = &f
	case len(selWings) > 0 || len(selFus) > 1:
		tpl.Kind = TemplateKindWingAssembly
		if tpl.Category == "" {
			tpl.Category = "Wings/Tails"
		}
		tpl.Fuselages = selFus
		tpl.Wings = selWings
	default:
		return nil, errors.New("select a fuselage, wing/tail assembly, or open Cross-Section Editor to save a template")
	}

	tpl.ID = nextUniqueTemplateID(store, SanitizeTemplateID(cleanName))
	if err := store.Save(tpl); err != nil {
		return nil, err
	}
	c.LogConsole("Templates", "Saved template %q (%s)", tpl.Name, tpl.Kind)
	c.PushToast(appbase.ToastSuccess, fmt.Sprintf("Saved template %q", tpl.Name), 3*time.Second)
	return tpl, nil
}

// SaveActiveCSEProfileAsTemplate explicitly captures the active fuselage station profile
// as a TemplateKindCSEProfile template regardless of whether the Loop Editor is open.
func SaveActiveCSEProfileAsTemplate(c *Controller, name, category string, tags []string) (*Template, error) {
	if c == nil || c.Store == nil {
		return nil, errors.New("controller is not initialized")
	}
	cleanName := strings.TrimSpace(name)
	if cleanName == "" {
		return nil, errors.New("template name is required")
	}
	store, err := c.TemplateStore()
	if err != nil {
		return nil, err
	}
	m := c.Store.Snapshot()
	if m == nil || len(m.Geometry.Fuselages) == 0 {
		return nil, errors.New("no fuselage in model to capture CSE profile")
	}
	fIdx := c.ActiveFuselageIndex(m)
	if fIdx < 0 || fIdx >= len(m.Geometry.Fuselages) {
		return nil, errors.New("no active fuselage selected")
	}
	fus := m.Geometry.Fuselages[fIdx]
	if len(fus.Sections) == 0 {
		return nil, errors.New("active fuselage has no cross-section stations")
	}
	c.mu.RLock()
	activeStation := c.ActiveStation
	c.mu.RUnlock()
	sIdx := clampInt(activeStation, 0, len(fus.Sections)-1)
	prof := CaptureCSEProfileFromSection(fus.Sections[sIdx])

	cat := strings.TrimSpace(category)
	if cat == "" {
		cat = "CSE Profiles"
	}
	tpl := &Template{
		SchemaVersion: TemplateSchemaVersion,
		ID:            nextUniqueTemplateID(store, SanitizeTemplateID(cleanName)),
		Name:          cleanName,
		Kind:          TemplateKindCSEProfile,
		Category:      cat,
		Tags:          normalizeTemplateTags(tags),
		CSEProfile:    &prof,
	}
	if err := store.Save(tpl); err != nil {
		return nil, err
	}
	c.LogConsole("Templates", "Saved CSE profile %q (station %d)", tpl.Name, sIdx+1)
	c.PushToast(appbase.ToastSuccess, fmt.Sprintf("Saved CSE profile %q", tpl.Name), 3*time.Second)
	return tpl, nil
}

// InsertTemplate loads template id from c's TemplateStore and inserts or applies it
// through Controller's Undo-tracked model commit path with collision-free part IDs/names.
func InsertTemplate(c *Controller, id string) error {
	if c == nil || c.Store == nil {
		return errors.New("controller is not initialized")
	}
	store, err := c.TemplateStore()
	if err != nil {
		return err
	}
	tpl, err := store.Load(id)
	if err != nil {
		return err
	}
	return ApplyTemplate(c, tpl)
}

// ApplyTemplate inserts or applies a validated in-memory Template onto c with full Undo/Redo support.
func ApplyTemplate(c *Controller, tpl *Template) error {
	if c == nil || c.Store == nil {
		return errors.New("controller is not initialized")
	}
	if err := ValidateTemplate(tpl); err != nil {
		return err
	}
	if c.HasPreviewModel() {
		c.ClearPreview()
	}

	switch tpl.Kind {
	case TemplateKindFuselage:
		return insertFuselageTemplate(c, tpl)
	case TemplateKindWingAssembly:
		return insertWingAssemblyTemplate(c, tpl)
	case TemplateKindCSEProfile:
		return applyCSEProfileTemplate(c, tpl)
	default:
		return fmt.Errorf("unsupported template kind %q", tpl.Kind)
	}
}

func insertFuselageTemplate(c *Controller, tpl *Template) error {
	cur := c.Store.Snapshot()
	if cur == nil {
		return errors.New("no active aircraft model")
	}
	usedIDs, usedNames := collectFuselageIdentities(cur)
	newFus := cloneFuselageSpec(*tpl.Fuselage)
	baseID := strings.TrimSpace(newFus.ID)
	if baseID == "" {
		baseID = tpl.ID
	}
	baseName := strings.TrimSpace(newFus.Name)
	if baseName == "" {
		baseName = tpl.Name
	}
	newFus.ID = allocateUniqueString(baseID, usedIDs, "-")
	newFus.Name = allocateUniqueString(baseName, usedNames, " ")

	prevCount := len(cur.Geometry.Fuselages)
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("tpl-insert-fus-%s-%d", tpl.ID, prevCount+1),
		Desc:  "Insert template " + tpl.Name,
		Paths: []string{"geometry.fuselages", "ref"},
		DoFn: func(m *model.AircraftModel) error {
			m.Geometry.Fuselages = append(m.Geometry.Fuselages, cloneFuselageSpec(newFus))
			RecomputeReferenceGeom(m)
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if len(m.Geometry.Fuselages) > prevCount {
				m.Geometry.Fuselages = m.Geometry.Fuselages[:prevCount]
			}
			RecomputeReferenceGeom(m)
			return nil
		},
	}
	if err := c.CommitEditInteractive(cmd); err != nil {
		return err
	}
	m := c.Store.Snapshot()
	c.SetSelection(uint32(len(m.Geometry.Fuselages)), "", false)
	c.mu.Lock()
	c.ActiveStation = 0
	c.mu.Unlock()
	c.RebuildScene()
	c.LogConsole("Templates", "Inserted pod/fuselage template %q as %s", tpl.Name, newFus.Name)
	c.PushToast(appbase.ToastInfo, fmt.Sprintf("Inserted %s", newFus.Name), 2500*time.Millisecond)
	return nil
}

func insertWingAssemblyTemplate(c *Controller, tpl *Template) error {
	cur := c.Store.Snapshot()
	if cur == nil {
		return errors.New("no active aircraft model")
	}
	usedFusIDs, usedFusNames := collectFuselageIdentities(cur)
	usedWingIDs, usedWingNames := collectWingIdentities(cur)

	addFus := make([]model.FuselageSpec, len(tpl.Fuselages))
	for i, f := range tpl.Fuselages {
		cp := cloneFuselageSpec(f)
		baseID := strings.TrimSpace(cp.ID)
		if baseID == "" {
			baseID = fmt.Sprintf("%s-boom-%d", tpl.ID, i+1)
		}
		baseName := strings.TrimSpace(cp.Name)
		if baseName == "" {
			baseName = fmt.Sprintf("%s Boom %d", tpl.Name, i+1)
		}
		cp.ID = allocateUniqueString(baseID, usedFusIDs, "-")
		cp.Name = allocateUniqueString(baseName, usedFusNames, " ")
		addFus[i] = cp
	}

	addWings := make([]model.WingSpec, len(tpl.Wings))
	for i, w := range tpl.Wings {
		cp := deepCloneWingSpec(w)
		baseID := strings.TrimSpace(cp.ID)
		if baseID == "" {
			baseID = fmt.Sprintf("%s-wing-%d", tpl.ID, i+1)
		}
		baseName := strings.TrimSpace(cp.Name)
		if baseName == "" {
			baseName = fmt.Sprintf("%s Wing %d", tpl.Name, i+1)
		}
		cp.ID = allocateUniqueString(baseID, usedWingIDs, "-")
		cp.Name = allocateUniqueString(baseName, usedWingNames, " ")
		addWings[i] = cp
	}

	prevFus := len(cur.Geometry.Fuselages)
	prevWings := len(cur.Geometry.Wings)
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("tpl-insert-asm-%s-%d-%d", tpl.ID, prevFus+len(addFus), prevWings+len(addWings)),
		Desc:  "Insert assembly template " + tpl.Name,
		Paths: []string{"geometry.fuselages", "geometry.wings", "ref"},
		DoFn: func(m *model.AircraftModel) error {
			for _, f := range addFus {
				m.Geometry.Fuselages = append(m.Geometry.Fuselages, cloneFuselageSpec(f))
			}
			for _, w := range addWings {
				m.Geometry.Wings = append(m.Geometry.Wings, deepCloneWingSpec(w))
			}
			RecomputeReferenceGeom(m)
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if len(m.Geometry.Fuselages) > prevFus {
				m.Geometry.Fuselages = m.Geometry.Fuselages[:prevFus]
			}
			if len(m.Geometry.Wings) > prevWings {
				m.Geometry.Wings = m.Geometry.Wings[:prevWings]
			}
			RecomputeReferenceGeom(m)
			return nil
		},
	}
	if err := c.CommitEditInteractive(cmd); err != nil {
		return err
	}

	m := c.Store.Snapshot()
	newFusTotal := len(m.Geometry.Fuselages)
	var newCompIDs []uint32
	for i := prevFus; i < newFusTotal; i++ {
		newCompIDs = append(newCompIDs, uint32(i+1))
	}
	for i := prevWings; i < len(m.Geometry.Wings); i++ {
		newCompIDs = append(newCompIDs, uint32(newFusTotal+i+1))
	}
	if len(newCompIDs) == 1 {
		c.SetSelection(newCompIDs[0], "", false)
	} else if len(newCompIDs) > 1 {
		c.SetMultiSelection(newCompIDs, nil, false, false)
	}
	c.RebuildScene()
	c.LogConsole("Templates", "Inserted assembly template %q (%d fuselage(s), %d wing(s))", tpl.Name, len(addFus), len(addWings))
	c.PushToast(appbase.ToastInfo, fmt.Sprintf("Inserted assembly %s", tpl.Name), 2500*time.Millisecond)
	return nil
}

func applyCSEProfileTemplate(c *Controller, tpl *Template) error {
	cur := c.Store.Snapshot()
	if cur == nil || len(cur.Geometry.Fuselages) == 0 {
		return errors.New("no fuselage in model to apply CSE profile")
	}
	fIdx := c.ActiveFuselageIndex(cur)
	if fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) {
		return errors.New("no active fuselage selected")
	}
	orig := cloneFuselageSpec(cur.Geometry.Fuselages[fIdx])
	if len(orig.Sections) == 0 {
		return errors.New("active fuselage has no stations")
	}
	c.mu.RLock()
	activeStation := c.ActiveStation
	c.mu.RUnlock()
	sIdx := clampInt(activeStation, 0, len(orig.Sections)-1)

	updated := cloneFuselageSpec(orig)
	ApplyCSEProfileToSection(&updated.Sections[sIdx], *tpl.CSEProfile)

	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("tpl-apply-cse-%s-f%d-s%d", tpl.ID, fIdx, sIdx),
		Desc:  fmt.Sprintf("Apply CSE profile %s to station %d", tpl.Name, sIdx+1),
		Paths: []string{"geometry.fuselages", "ref"},
		DoFn: func(m *model.AircraftModel) error {
			if fIdx < len(m.Geometry.Fuselages) {
				m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(updated)
			}
			RecomputeReferenceGeom(m)
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if fIdx < len(m.Geometry.Fuselages) {
				m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(orig)
			}
			RecomputeReferenceGeom(m)
			return nil
		},
	}
	if err := c.CommitEditInteractive(cmd); err != nil {
		return err
	}
	c.RebuildScene()
	c.LogConsole("Templates", "Applied CSE profile %q to %s station %d", tpl.Name, orig.Name, sIdx+1)
	c.PushToast(appbase.ToastInfo, fmt.Sprintf("Applied CSE profile %s", tpl.Name), 2500*time.Millisecond)
	return nil
}

func collectFuselageIdentities(m *model.AircraftModel) (ids, names map[string]struct{}) {
	ids = make(map[string]struct{}, len(m.Geometry.Fuselages))
	names = make(map[string]struct{}, len(m.Geometry.Fuselages))
	for _, f := range m.Geometry.Fuselages {
		ids[f.ID] = struct{}{}
		names[f.Name] = struct{}{}
	}
	return ids, names
}

func collectWingIdentities(m *model.AircraftModel) (ids, names map[string]struct{}) {
	ids = make(map[string]struct{}, len(m.Geometry.Wings))
	names = make(map[string]struct{}, len(m.Geometry.Wings))
	for _, w := range m.Geometry.Wings {
		ids[w.ID] = struct{}{}
		names[w.Name] = struct{}{}
	}
	return ids, names
}

func allocateUniqueString(base string, used map[string]struct{}, sep string) string {
	candidate := base
	if _, exists := used[candidate]; !exists {
		used[candidate] = struct{}{}
		return candidate
	}
	for n := 2; ; n++ {
		candidate = fmt.Sprintf("%s%s%d", base, sep, n)
		if _, exists := used[candidate]; !exists {
			used[candidate] = struct{}{}
			return candidate
		}
	}
}

func nextUniqueTemplateID(store *TemplateStore, base string) string {
	if store == nil {
		return base
	}
	candidate := base
	for n := 2; ; n++ {
		path, err := store.templatePath(candidate)
		if err != nil {
			return fmt.Sprintf("template-%d", time.Now().UnixNano())
		}
		if _, statErr := os.Stat(path); errors.Is(statErr, os.ErrNotExist) {
			return candidate
		}
		candidate = fmt.Sprintf("%s-%d", base, n)
	}
}

func normalizeTemplateTags(tags []string) []string {
	if len(tags) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(tags))
	out := make([]string, 0, len(tags))
	for _, t := range tags {
		clean := strings.TrimSpace(t)
		if clean == "" {
			continue
		}
		key := strings.ToLower(clean)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, clean)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
