package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"
	"weak"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// TemplateSchemaVersion is the current on-disk JSON schema version for reusable templates.
const TemplateSchemaVersion = 1

// MaxTemplateFileBytes caps template JSON files at 10 MiB to guard against memory exhaustion.
const MaxTemplateFileBytes = 10 << 20

// maxTemplateIDLen bounds sanitized template identifiers so filenames stay portable.
const maxTemplateIDLen = 96

// TemplateKind classifies reusable cross-project component and CSE templates.
type TemplateKind string

const (
	TemplateKindAll          TemplateKind = ""
	TemplateKindFuselage     TemplateKind = "fuselage"
	TemplateKindWingAssembly TemplateKind = "wing_assembly"
	TemplateKindCSEProfile   TemplateKind = "cse_profile"
)

// CSEProfileTemplate stores a reusable 2D fuselage cross-section station profile.
// NormalizedContourYZ stores local (Y, Z) vertices normalized by reference Width and Height
// (typically within [-0.5, +0.5]) so the profile scales cleanly onto any target station.
type CSEProfileTemplate struct {
	Shape               string       `json:"shape"`
	Width               float64      `json:"width"`
	Height              float64      `json:"height"`
	ExpTop              float64      `json:"exp_top,omitempty"`
	ExpBot              float64      `json:"exp_bot,omitempty"`
	RotateDeg           float64      `json:"rotate_deg,omitempty"`
	PanelMaterial       string       `json:"panel_material,omitempty"`
	OpenLoop            bool         `json:"open_loop,omitempty"`
	OpenArcStartDeg     float64      `json:"open_arc_start_deg,omitempty"`
	OpenArcEndDeg       float64      `json:"open_arc_end_deg,omitempty"`
	NormalizedContourYZ [][2]float64 `json:"normalized_contour_yz,omitempty"`
}

// Template is a versioned, cross-project reusable component or CSE profile template.
type Template struct {
	SchemaVersion int                  `json:"schema_version"`
	ID            string               `json:"id"`
	Name          string               `json:"name"`
	Kind          TemplateKind         `json:"kind"`
	Category      string               `json:"category,omitempty"`
	Tags          []string             `json:"tags,omitempty"`
	Description   string               `json:"description,omitempty"`
	CreatedAt     time.Time            `json:"created_at"`
	UpdatedAt     time.Time            `json:"updated_at"`
	Fuselage      *model.FuselageSpec  `json:"fuselage,omitempty"`
	Fuselages     []model.FuselageSpec `json:"fuselages,omitempty"`
	Wings         []model.WingSpec     `json:"wings,omitempty"`
	CSEProfile    *CSEProfileTemplate  `json:"cse_profile,omitempty"`
}

// TemplateMeta is a lightweight summary of a Template for fast UI listing and filtering.
type TemplateMeta struct {
	ID          string
	Name        string
	Kind        TemplateKind
	Category    string
	Tags        []string
	Description string
	PartCount   int
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// Meta extracts a TemplateMeta summary from t.
func (t *Template) Meta() TemplateMeta {
	if t == nil {
		return TemplateMeta{}
	}
	parts := 0
	switch t.Kind {
	case TemplateKindFuselage:
		if t.Fuselage != nil {
			parts = 1
		}
	case TemplateKindWingAssembly:
		parts = len(t.Fuselages) + len(t.Wings)
	case TemplateKindCSEProfile:
		if t.CSEProfile != nil {
			parts = 1
		}
	}
	return TemplateMeta{
		ID:          t.ID,
		Name:        t.Name,
		Kind:        t.Kind,
		Category:    t.Category,
		Tags:        append([]string(nil), t.Tags...),
		Description: t.Description,
		PartCount:   parts,
		CreatedAt:   t.CreatedAt,
		UpdatedAt:   t.UpdatedAt,
	}
}

// TemplateStore persists reusable templates as atomic JSON files in a directory.
type TemplateStore struct {
	mu  sync.RWMutex
	dir string
}

// DefaultTemplatesDir returns the default per-user Aperture template library directory.
func DefaultTemplatesDir() (string, error) {
	cfgDir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("resolve user config dir: %w", err)
	}
	return filepath.Join(cfgDir, "nullpunkt", "aperture", "templates"), nil
}

// NewTemplateStore creates a TemplateStore rooted at dir.
// If dir is empty, DefaultTemplatesDir() is used.
func NewTemplateStore(dir string) (*TemplateStore, error) {
	if strings.TrimSpace(dir) == "" {
		var err error
		dir, err = DefaultTemplatesDir()
		if err != nil {
			return nil, err
		}
	}
	return &TemplateStore{dir: filepath.Clean(dir)}, nil
}

// Dir returns the root directory of the store.
func (s *TemplateStore) Dir() string {
	if s == nil {
		return ""
	}
	return s.dir
}

// Per-Controller sidecar store registry (avoids touching unowned Controller struct fields).
var (
	ctrlTemplateStoresMu sync.Mutex
	ctrlTemplateStores   = make(map[weak.Pointer[Controller]]*TemplateStore)
)

// SetTemplateStore binds a custom TemplateStore (e.g. a t.TempDir() store in tests) to c.
func SetTemplateStore(c *Controller, store *TemplateStore) {
	if c == nil {
		return
	}
	wp := weak.Make(c)
	ctrlTemplateStoresMu.Lock()
	if store == nil {
		delete(ctrlTemplateStores, wp)
		ctrlTemplateStoresMu.Unlock()
		return
	}
	_, existed := ctrlTemplateStores[wp]
	ctrlTemplateStores[wp] = store
	ctrlTemplateStoresMu.Unlock()
	if !existed {
		runtime.AddCleanup(c, func(k weak.Pointer[Controller]) {
			ctrlTemplateStoresMu.Lock()
			delete(ctrlTemplateStores, k)
			ctrlTemplateStoresMu.Unlock()
		}, wp)
	}
}

// TemplateStore returns the TemplateStore bound to c, lazily creating a default
// user-config store if none was explicitly configured via SetTemplateStore.
func (c *Controller) TemplateStore() (*TemplateStore, error) {
	if c != nil {
		wp := weak.Make(c)
		ctrlTemplateStoresMu.Lock()
		st := ctrlTemplateStores[wp]
		ctrlTemplateStoresMu.Unlock()
		if st != nil {
			return st, nil
		}
	}
	st, err := NewTemplateStore("")
	if err != nil {
		return nil, err
	}
	if c != nil {
		SetTemplateStore(c, st)
	}
	return st, nil
}

// ValidateTemplateID checks that id is a safe, single-segment filename stem with no path traversal.
func ValidateTemplateID(id string) error {
	if id == "" {
		return errors.New("template id is empty")
	}
	if len(id) > maxTemplateIDLen {
		return fmt.Errorf("template id exceeds %d characters", maxTemplateIDLen)
	}
	if strings.Contains(id, "..") || strings.ContainsAny(id, "/\\\x00") {
		return fmt.Errorf("invalid template id %q: path separators or traversal forbidden", id)
	}
	if id[0] == '.' || id[0] == '-' {
		return fmt.Errorf("invalid template id %q: must start with alphanumeric or underscore", id)
	}
	for i := 0; i < len(id); i++ {
		ch := id[i]
		ok := (ch >= 'a' && ch <= 'z') ||
			(ch >= 'A' && ch <= 'Z') ||
			(ch >= '0' && ch <= '9') ||
			ch == '_' || ch == '-'
		if !ok {
			return fmt.Errorf("invalid template id %q: unsupported character %q", id, ch)
		}
	}
	return nil
}

// SanitizeTemplateID derives a safe, lowercase slug from an arbitrary display name.
func SanitizeTemplateID(name string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			prevDash = false
		case r == '_' || r == '-' || unicode.IsSpace(r):
			if b.Len() > 0 && !prevDash {
				b.WriteByte('-')
				prevDash = true
			}
		}
		if b.Len() >= maxTemplateIDLen-8 {
			break
		}
	}
	slug := strings.Trim(b.String(), "-_")
	if slug == "" {
		return "template"
	}
	return slug
}

func (s *TemplateStore) templatePath(id string) (string, error) {
	if s == nil || s.dir == "" {
		return "", errors.New("template store is not initialized")
	}
	if err := ValidateTemplateID(id); err != nil {
		return "", err
	}
	cleanDir := filepath.Clean(s.dir)
	full := filepath.Join(cleanDir, id+".json")
	if filepath.Dir(full) != cleanDir {
		return "", fmt.Errorf("template id %q escapes store directory", id)
	}
	return full, nil
}

// Save validates and atomically writes tpl to the store directory.
func (s *TemplateStore) Save(tpl *Template) error {
	if s == nil {
		return errors.New("template store is nil")
	}
	if tpl == nil {
		return errors.New("template is nil")
	}
	cp := cloneTemplate(tpl)
	if cp.SchemaVersion == 0 {
		cp.SchemaVersion = TemplateSchemaVersion
	}
	now := time.Now().UTC()
	if cp.CreatedAt.IsZero() {
		cp.CreatedAt = now
	}
	cp.UpdatedAt = now
	if err := ValidateTemplate(cp); err != nil {
		return err
	}

	data, err := json.MarshalIndent(cp, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal template %q: %w", cp.ID, err)
	}
	if len(data) > MaxTemplateFileBytes {
		return fmt.Errorf("template %q size %d exceeds %d byte limit", cp.ID, len(data), MaxTemplateFileBytes)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	target, err := s.templatePath(cp.ID)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return fmt.Errorf("create template directory: %w", err)
	}
	if err := writeFileAtomic(s.dir, target, data); err != nil {
		return fmt.Errorf("write template %q: %w", cp.ID, err)
	}
	tpl.SchemaVersion = cp.SchemaVersion
	tpl.CreatedAt = cp.CreatedAt
	tpl.UpdatedAt = cp.UpdatedAt
	return nil
}

// Load reads, bounds-checks, and validates the template identified by id.
func (s *TemplateStore) Load(id string) (*Template, error) {
	if s == nil {
		return nil, errors.New("template store is nil")
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.loadLocked(id)
}

func (s *TemplateStore) loadLocked(id string) (*Template, error) {
	path, err := s.templatePath(id)
	if err != nil {
		return nil, err
	}
	return readAndValidateTemplateFile(path, id)
}

// Delete removes the template identified by id from disk.
func (s *TemplateStore) Delete(id string) error {
	if s == nil {
		return errors.New("template store is nil")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	path, err := s.templatePath(id)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil {
		return fmt.Errorf("delete template %q: %w", id, err)
	}
	return nil
}

// List returns metadata for all valid templates in the store, skipping corrupt files.
func (s *TemplateStore) List() ([]TemplateMeta, error) {
	return s.Search("", TemplateKindAll, "")
}

// Search filters valid templates by substring query (matching name, category, tags, description, ID),
// optional kind, and optional exact category (case-insensitive).
func (s *TemplateStore) Search(query string, kind TemplateKind, category string) ([]TemplateMeta, error) {
	if s == nil {
		return nil, errors.New("template store is nil")
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	entries, err := os.ReadDir(s.dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("read template dir: %w", err)
	}

	q := strings.ToLower(strings.TrimSpace(query))
	catFilter := strings.ToLower(strings.TrimSpace(category))
	var out []TemplateMeta
	for _, ent := range entries {
		if ent.IsDir() {
			continue
		}
		name := ent.Name()
		if !strings.HasSuffix(name, ".json") || strings.HasPrefix(name, ".") {
			continue
		}
		id := strings.TrimSuffix(name, ".json")
		if ValidateTemplateID(id) != nil {
			continue
		}
		tpl, err := s.loadLocked(id)
		if err != nil {
			// Resiliently skip corrupt, oversized, or invalid template files.
			continue
		}
		if kind != TemplateKindAll && tpl.Kind != kind {
			continue
		}
		if catFilter != "" && strings.ToLower(strings.TrimSpace(tpl.Category)) != catFilter {
			continue
		}
		if q != "" && !templateMatchesQuery(tpl, q) {
			continue
		}
		out = append(out, tpl.Meta())
	}

	sort.Slice(out, func(i, j int) bool {
		if !out[i].UpdatedAt.Equal(out[j].UpdatedAt) {
			return out[i].UpdatedAt.After(out[j].UpdatedAt)
		}
		if out[i].Name != out[j].Name {
			return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

func templateMatchesQuery(tpl *Template, q string) bool {
	if strings.Contains(strings.ToLower(tpl.Name), q) ||
		strings.Contains(strings.ToLower(tpl.ID), q) ||
		strings.Contains(strings.ToLower(tpl.Category), q) ||
		strings.Contains(strings.ToLower(tpl.Description), q) {
		return true
	}
	for _, tag := range tpl.Tags {
		if strings.Contains(strings.ToLower(tag), q) {
			return true
		}
	}
	return false
}

func writeFileAtomic(dir, target string, data []byte) error {
	tmp, err := os.CreateTemp(dir, ".tpl-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := func() {
		_ = os.Remove(tmpPath)
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return err
	}
	if err := os.Rename(tmpPath, target); err != nil {
		cleanup()
		return err
	}
	return nil
}

func readAndValidateTemplateFile(path, expectedID string) (*Template, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		if errors.Is(err, syscall.ELOOP) {
			return nil, fmt.Errorf("template %q: symlinks are not allowed", expectedID)
		}
		return nil, err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("template %q: not a regular file", expectedID)
	}
	if info.Size() > MaxTemplateFileBytes {
		return nil, fmt.Errorf("template %q exceeds %d byte limit", expectedID, MaxTemplateFileBytes)
	}

	data, err := io.ReadAll(io.LimitReader(f, MaxTemplateFileBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxTemplateFileBytes {
		return nil, fmt.Errorf("template %q exceeds %d byte limit", expectedID, MaxTemplateFileBytes)
	}

	var tpl Template
	if err := json.Unmarshal(data, &tpl); err != nil {
		return nil, fmt.Errorf("parse template %q: %w", expectedID, err)
	}
	if tpl.ID == "" {
		tpl.ID = expectedID
	}
	if err := ValidateTemplate(&tpl); err != nil {
		return nil, err
	}
	return &tpl, nil
}

// ValidateTemplate enforces schema version, ID safety, payload presence, and finite floats.
func ValidateTemplate(tpl *Template) error {
	if tpl == nil {
		return errors.New("template is nil")
	}
	if tpl.SchemaVersion != TemplateSchemaVersion {
		return fmt.Errorf("unsupported template schema_version %d (want %d)", tpl.SchemaVersion, TemplateSchemaVersion)
	}
	if err := ValidateTemplateID(tpl.ID); err != nil {
		return err
	}
	if strings.TrimSpace(tpl.Name) == "" {
		return errors.New("template name is empty")
	}
	switch tpl.Kind {
	case TemplateKindFuselage:
		if tpl.Fuselage == nil {
			return errors.New("fuselage template missing fuselage payload")
		}
		if err := validateFuselageSpecFinite(*tpl.Fuselage); err != nil {
			return err
		}
	case TemplateKindWingAssembly:
		if len(tpl.Wings) == 0 && len(tpl.Fuselages) == 0 {
			return errors.New("wing assembly template contains no wings or booms")
		}
		for i, f := range tpl.Fuselages {
			if err := validateFuselageSpecFinite(f); err != nil {
				return fmt.Errorf("assembly fuselage[%d]: %w", i, err)
			}
		}
		for i, w := range tpl.Wings {
			if err := validateWingSpecFinite(w); err != nil {
				return fmt.Errorf("assembly wing[%d]: %w", i, err)
			}
		}
	case TemplateKindCSEProfile:
		if tpl.CSEProfile == nil {
			return errors.New("cse profile template missing profile payload")
		}
		if err := validateCSEProfileFinite(*tpl.CSEProfile); err != nil {
			return err
		}
	default:
		return fmt.Errorf("unsupported template kind %q", tpl.Kind)
	}
	return nil
}

func allFinite(vals ...float64) bool {
	for _, v := range vals {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return false
		}
	}
	return true
}

func isFiniteVec3(v math3d.Vec3) bool {
	return allFinite(v.X, v.Y, v.Z)
}

func validateFuselageSpecFinite(f model.FuselageSpec) error {
	if !isFiniteVec3(f.OriginCAD) || !isFiniteVec3(f.RotationDeg) ||
		!allFinite(f.NoseconeLengthM, f.NoseconeBaseDiaM, f.OpenArcStartDeg, f.OpenArcEndDeg,
			f.ShellThicknessM, f.SkinThicknessMM, f.FrontCapLenM, f.RearCapLenM) {
		return errors.New("non-finite fuselage parameter")
	}
	if len(f.Sections) < 2 {
		return errors.New("fuselage must have at least 2 sections")
	}
	for i, s := range f.Sections {
		if err := validateFuselageSectionFinite(s); err != nil {
			return fmt.Errorf("section[%d]: %w", i, err)
		}
	}
	return nil
}

func validateFuselageSectionFinite(s model.FuselageSection) error {
	if !allFinite(s.StationX, s.CenterZ, s.OffsetY, s.RotateDeg, s.Width, s.Height,
		s.ExpTop, s.ExpBot, s.OpenArcStartDeg, s.OpenArcEndDeg) {
		return errors.New("non-finite fuselage section scalar")
	}
	if s.Width < 0 || s.Height < 0 {
		return errors.New("negative fuselage section dimensions")
	}
	for j, pt := range s.ContourYZ {
		if !allFinite(pt[0], pt[1]) {
			return fmt.Errorf("non-finite contour vertex[%d]", j)
		}
	}
	return nil
}

func validateWingSpecFinite(w model.WingSpec) error {
	cr := w.ControlResponses
	if !isFiniteVec3(w.OriginCAD) || !isFiniteVec3(w.RotationDeg) ||
		!allFinite(w.Incidence, w.SkinThicknessMM, cr.Pitch, cr.Roll, cr.Yaw, cr.Flap, cr.Airbrake) {
		return errors.New("non-finite wing parameter")
	}
	if len(w.Sections) < 2 {
		return errors.New("wing must have at least 2 sections")
	}
	for i, sec := range w.Sections {
		if !isFiniteVec3(sec.OffsetCAD) ||
			!allFinite(sec.SpanY, sec.Chord, sec.SweepRad, sec.Dihedral, sec.TwistRad,
				sec.SweepFrac, sec.Airfoil.ThickMax, sec.Airfoil.TEGap) ||
			!allFinite(sec.Airfoil.UpperCST...) || !allFinite(sec.Airfoil.LowerCST...) {
			return fmt.Errorf("section[%d]: non-finite wing section parameter", i)
		}
		if sec.Chord <= 0 {
			return fmt.Errorf("section[%d]: chord must be positive", i)
		}
	}
	return nil
}

func validateCSEProfileFinite(p CSEProfileTemplate) error {
	if !allFinite(p.Width, p.Height, p.ExpTop, p.ExpBot, p.RotateDeg, p.OpenArcStartDeg, p.OpenArcEndDeg) {
		return errors.New("non-finite CSE profile scalar")
	}
	if p.Width <= 0 || p.Height <= 0 {
		return errors.New("CSE profile width and height must be positive")
	}
	for i, pt := range p.NormalizedContourYZ {
		if !allFinite(pt[0], pt[1]) {
			return fmt.Errorf("non-finite normalized contour vertex[%d]", i)
		}
	}
	return nil
}

func deepCloneWingSpec(w model.WingSpec) model.WingSpec {
	cp := w
	if len(w.Sections) > 0 {
		cp.Sections = make([]model.WingSection, len(w.Sections))
		for i, s := range w.Sections {
			sc := s
			if len(s.Airfoil.UpperCST) > 0 {
				sc.Airfoil.UpperCST = append([]float64(nil), s.Airfoil.UpperCST...)
			}
			if len(s.Airfoil.LowerCST) > 0 {
				sc.Airfoil.LowerCST = append([]float64(nil), s.Airfoil.LowerCST...)
			}
			cp.Sections[i] = sc
		}
	}
	return cp
}

func cloneCSEProfile(p *CSEProfileTemplate) *CSEProfileTemplate {
	if p == nil {
		return nil
	}
	cp := *p
	if len(p.NormalizedContourYZ) > 0 {
		cp.NormalizedContourYZ = append([][2]float64(nil), p.NormalizedContourYZ...)
	}
	return &cp
}

func cloneTemplate(tpl *Template) *Template {
	if tpl == nil {
		return nil
	}
	cp := *tpl
	if len(tpl.Tags) > 0 {
		cp.Tags = append([]string(nil), tpl.Tags...)
	}
	if tpl.Fuselage != nil {
		f := cloneFuselageSpec(*tpl.Fuselage)
		cp.Fuselage = &f
	}
	if len(tpl.Fuselages) > 0 {
		cp.Fuselages = make([]model.FuselageSpec, len(tpl.Fuselages))
		for i, f := range tpl.Fuselages {
			cp.Fuselages[i] = cloneFuselageSpec(f)
		}
	}
	if len(tpl.Wings) > 0 {
		cp.Wings = make([]model.WingSpec, len(tpl.Wings))
		for i, w := range tpl.Wings {
			cp.Wings[i] = deepCloneWingSpec(w)
		}
	}
	cp.CSEProfile = cloneCSEProfile(tpl.CSEProfile)
	return &cp
}

