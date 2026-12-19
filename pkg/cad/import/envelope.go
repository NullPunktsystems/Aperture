// Package cadimport delegates STEP/STL Keep-In/Keep-Out ReferenceEnvelope
// importing to Gongjang-core/pkg/cad/cadimport.
package cadimport

import (
	corecad "github.com/NullPunktsystems/Gongjang-core/pkg/cad/cadimport"
)

const (
	MaxImportBytes = corecad.MaxImportBytes
	MaxTriangles   = corecad.MaxTriangles
	MaxCoordinateM = corecad.MaxCoordinateM

	EnvelopeKeepIn  = corecad.EnvelopeKeepIn
	EnvelopeKeepOut = corecad.EnvelopeKeepOut
)

type (
	EnvelopeKind      = corecad.EnvelopeKind
	Triangle          = corecad.Triangle
	Bounds3           = corecad.Bounds3
	ReferenceEnvelope = corecad.ReferenceEnvelope
	ImportOptions     = corecad.ImportOptions
)

var (
	ImportReferenceFile      = corecad.ImportReferenceFile
	ImportSTEPReferenceBytes = corecad.ImportSTEPReferenceBytes
	ImportSTLReferenceBytes  = corecad.ImportSTLReferenceBytes
)
