package storage

import (
	"errors"
	"io"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/storage/colstore"
)

// Binary columnar magic identifiers (8 bytes each).
var (
	MagicAeroDB    = colstore.MagicAeroDB
	MagicTelemetry = colstore.MagicTelemetry
)

// Column represents one contiguous float64 engineering data column.
type Column = colstore.Column

// ColumnStore is an in-memory representation of a binary .aerodb or .astel file.
type ColumnStore struct {
	Magic      [8]byte
	Schema     string
	Provenance model.ProvenanceHash
	Columns    []Column
}

func toCoreColStore(cs *ColumnStore) *colstore.ColumnStore {
	if cs == nil {
		return nil
	}
	return &colstore.ColumnStore{
		Magic:      cs.Magic,
		Schema:     cs.Schema,
		Provenance: string(cs.Provenance),
		Columns:    cs.Columns,
	}
}

// WriteColumnStore serializes cs via Gongjang-core/pkg/storage/colstore.
func WriteColumnStore(w io.Writer, cs *ColumnStore) error {
	if w == nil {
		return errors.New("storage: nil writer")
	}
	if cs == nil {
		return errors.New("storage: nil ColumnStore")
	}
	return colstore.Write(w, toCoreColStore(cs))
}

// ReadColumnStore parses and verifies a binary columnar stream via Gongjang-core/pkg/storage/colstore.
func ReadColumnStore(r io.Reader) (*ColumnStore, error) {
	if r == nil {
		return nil, errors.New("storage: nil reader")
	}
	coreCS, err := colstore.Read(r)
	if err != nil {
		return nil, err
	}
	return &ColumnStore{
		Magic:      coreCS.Magic,
		Schema:     coreCS.Schema,
		Provenance: model.ProvenanceHash(coreCS.Provenance),
		Columns:    coreCS.Columns,
	}, nil
}

// ExportCSV writes a ColumnStore as RFC 4180 CSV via Gongjang-core/pkg/storage/colstore.
func ExportCSV(w io.Writer, cs *ColumnStore) error {
	if err := evalgate.CheckFeature(evalgate.FeatureAeroReport); err != nil {
		return err
	}
	if w == nil {
		return errors.New("storage: nil writer")
	}
	if cs == nil {
		return errors.New("storage: nil ColumnStore")
	}
	return colstore.ExportCSV(w, toCoreColStore(cs))
}

// ExportJSON writes a ColumnStore as structured JSON via Gongjang-core/pkg/storage/colstore.
func ExportJSON(w io.Writer, cs *ColumnStore) error {
	if err := evalgate.CheckFeature(evalgate.FeatureAeroReport); err != nil {
		return err
	}
	if w == nil {
		return errors.New("storage: nil writer")
	}
	if cs == nil {
		return errors.New("storage: nil ColumnStore")
	}
	return colstore.ExportJSON(w, toCoreColStore(cs))
}

// ExportMATLABv5 writes a MATLAB Level-5 (.mat) binary file via Gongjang-core/pkg/storage/colstore.
func ExportMATLABv5(w io.Writer, cs *ColumnStore) error {
	if err := evalgate.CheckFeature(evalgate.FeatureAeroReport); err != nil {
		return err
	}
	if w == nil {
		return errors.New("storage: nil writer")
	}
	if cs == nil {
		return errors.New("storage: nil ColumnStore")
	}
	return colstore.ExportMATLABv5(w, toCoreColStore(cs))
}
