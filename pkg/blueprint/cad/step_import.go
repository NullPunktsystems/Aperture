package cad

import (
	"math"

	"github.com/NullPunktsystems/Gongjang-core/pkg/cad/stepimport"
)

// MaxSTEPImportBytes caps raw STEP payload size accepted by Aperture's importer.
const MaxSTEPImportBytes = stepimport.MaxSTEPBytes // 16 MiB

// STEPImportSummary aliases Gongjang-core/pkg/cad/stepimport.ImportSummary.
type STEPImportSummary = stepimport.ImportSummary

func isFiniteFloat(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

// InspectSTEPBytes parses raw ISO-10303-21 STEP AP214/AP242 bytes via
// Gongjang-core/pkg/cad/stepimport and returns a deterministic SI-meter summary.
func InspectSTEPBytes(data []byte) (*STEPImportSummary, error) {
	return stepimport.InspectSTEPBytes(data)
}

// InspectSTEPFile reads and inspects a local .stp/.step/.p21 file with strict
// path traversal, extension, and 16 MiB size caps.
func InspectSTEPFile(path string) (*STEPImportSummary, error) {
	return stepimport.InspectSTEPFile(path)
}
