// Package materials delegates Aperture's aerospace & engineering material
// catalog, importers, and exporters to github.com/Ingeniumware/gongjang-core/pkg/materials.
package materials

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"

	coremat "github.com/Ingeniumware/gongjang-core/pkg/materials"
)

// MaxImportBytes bounds imported material files (8 MiB).
const MaxImportBytes = coremat.MaxImportBytes

var (
	ErrNotFound        = coremat.ErrNotFound
	ErrInvalidMaterial = coremat.ErrInvalidMaterial
	ErrImportTooLarge  = coremat.ErrImportTooLarge
	ErrUnsafePath      = coremat.ErrUnsafePath
	ErrUnsafeXML       = coremat.ErrUnsafeXML
	ErrUnsupportedInput = coremat.ErrUnsupportedInput
)

type (
	// Category classifies aerospace and engineering materials into standard families.
	Category = coremat.Category
	// TempDeratingPoint defines strength retention at temperature (K).
	TempDeratingPoint = coremat.TempDeratingPoint
	// Material holds verified aerospace engineering mechanical, thermal, and EM properties.
	Material = coremat.EngineeringMaterial
	// ValidationError reports a physical or schema violation on a Material.
	ValidationError = coremat.ValidationError
	// Catalog is a thread-safe, O(1)-indexed aerospace material library.
	Catalog = coremat.EngineeringCatalog
)

const (
	CategoryAluminum         = coremat.CategoryAluminum
	CategoryTitanium         = coremat.CategoryTitanium
	CategorySuperalloy       = coremat.CategorySuperalloy
	CategorySteel            = coremat.CategorySteel
	CategoryComposite        = coremat.CategoryComposite
	CategoryCore             = coremat.CategoryCore
	CategoryCeramicTPS       = coremat.CategoryCeramicTPS
	CategoryRAMStealth       = coremat.CategoryRAMStealth
	CategoryPolymerElastomer = coremat.CategoryPolymerElastomer
	CategoryCopperRefractory = coremat.CategoryCopperRefractory
	CategoryFastenerBearing  = coremat.CategoryFastenerBearing
	CategoryCustom           = coremat.CategoryCustom
)

// AllCategories lists all built-in material categories in deterministic display order.
func AllCategories() []Category { return coremat.AllCategories() }

// ParseCategory normalizes a user or file category string into a known Category.
func ParseCategory(raw string) Category { return coremat.ParseCategory(raw) }

// NewCatalog creates an empty material catalog.
func NewCatalog() *Catalog { return coremat.NewEngineeringCatalog() }

// DefaultCatalog returns the process-wide aerospace material catalog populated
// with 300+ verified materials.
func DefaultCatalog() *Catalog { return coremat.DefaultEngineeringCatalog() }

// Count returns the number of materials in DefaultCatalog.
func Count() int { return coremat.Count() }

// ByID performs an O(1) lookup by material ID in DefaultCatalog.
func ByID(id string) (Material, bool) { return coremat.ByID(id) }

// Search filters DefaultCatalog by query, category, temperature, density, and limit.
func Search(query string, category Category, minTempK float64, maxDensity float64, limit int) []Material {
	return coremat.Search(query, category, minTempK, maxDensity, limit)
}

// ValidateImportPath rejects path traversal, null bytes, and symlinks.
func ValidateImportPath(path string) (string, error) { return coremat.ValidateImportPath(path) }

// ImportFile reads and parses a bounded material file (<= 8 MiB).
func ImportFile(path string, format string) ([]Material, error) {
	key := strings.ToLower(strings.TrimSpace(format))
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(path)))
	if key == "matml" || key == "xml" || ((key == "" || key == "auto") && (ext == ".xml" || ext == ".matml")) {
		clean, err := coremat.ValidateImportPath(path)
		if err != nil {
			return nil, err
		}
		f, err := os.Open(clean)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		return ImportMatML(f)
	}
	return coremat.ImportFile(path, format)
}

// ImportAuto dispatches to MatML, FCMat, CSV, or JSON based on format name or filename.
func ImportAuto(formatOrName string, r io.Reader) ([]Material, error) {
	key := strings.ToLower(strings.TrimSpace(formatOrName))
	ext := strings.ToLower(filepath.Ext(key))
	if key == "matml" || key == "xml" || ext == ".xml" || ext == ".matml" {
		return ImportMatML(r)
	}
	return coremat.ImportAuto(formatOrName, r)
}

// ImportJSON parses a single Material, a JSON array, or {"materials": [...]}.
func ImportJSON(r io.Reader) ([]Material, error) { return coremat.ImportJSON(r) }

// ImportCSV parses header-mapped CSV records into validated Materials.
func ImportCSV(r io.Reader) ([]Material, error) { return coremat.ImportCSV(r) }

// ImportMatML parses a MatML 3.1 XML document with XXE protection.
// Normalizes standard MatML 3.1 <Material> tags for gongjang-core v0.8.0 compatibility.
func ImportMatML(r io.Reader) ([]Material, error) {
	raw, err := io.ReadAll(io.LimitReader(r, MaxImportBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) > MaxImportBytes {
		return nil, ErrImportTooLarge
	}
	normalized := bytes.ReplaceAll(raw, []byte("<Material"), []byte("<EngineeringMaterial"))
	normalized = bytes.ReplaceAll(normalized, []byte("</Material>"), []byte("</EngineeringMaterial>"))
	return coremat.ImportMatML(bytes.NewReader(normalized))
}

// ImportFCMat parses a FreeCAD .FCMat INI card with unit-aware quantity parsing.
func ImportFCMat(r io.Reader) ([]Material, error) { return coremat.ImportFCMat(r) }

// ExportJSON writes materials as formatted JSON for lossless round-trip persistence.
func ExportJSON(w io.Writer, mats []Material) error { return coremat.ExportJSON(w, mats) }

// ExportCSV writes materials as a clean header-mapped CSV table.
func ExportCSV(w io.Writer, mats []Material) error { return coremat.ExportCSV(w, mats) }
