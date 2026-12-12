package storage

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/model"
)

// Binary columnar magic identifiers (8 bytes each).
var (
	MagicAeroDB    = [8]byte{'A', 'S', 'D', 'B', '0', '0', '0', '1'}
	MagicTelemetry = [8]byte{'A', 'S', 'T', 'L', '0', '0', '0', '1'}
)

const (
	colStoreHeaderSize = 64
	maxColStoreBytes   = 256 << 20 // 256 MiB read cap to prevent OOM on malformed streams
)

var crc32cTable = crc32.MakeTable(crc32.Castagnoli)

// Column represents one contiguous float64 engineering data column.
type Column struct {
	Name   string    `json:"name"`
	Unit   string    `json:"unit"`
	Values []float64 `json:"-"`
}

type colMeta struct {
	Name   string  `json:"name"`
	Unit   string  `json:"unit"`
	Offset uint64  `json:"offset"`
	Length uint64  `json:"length"`
	Min    float64 `json:"min"`
	Max    float64 `json:"max"`
}

type colStoreFooter struct {
	Schema     string               `json:"schema"`
	Provenance model.ProvenanceHash `json:"provenance"`
	RowCount   int                  `json:"row_count"`
	Columns    []colMeta            `json:"columns"`
	DataSHA256 string               `json:"data_sha256"`
}

// ColumnStore is an in-memory representation of a binary .aerodb or .astel file.
type ColumnStore struct {
	Magic      [8]byte
	Schema     string
	Provenance model.ProvenanceHash
	Columns    []Column
}

// WriteColumnStore serializes cs into a 64-byte header + raw IEEE-754 little-endian
// float64 column chunks + JSON footer with CRC32C header check and SHA-256 payload digest.
func WriteColumnStore(w io.Writer, cs *ColumnStore) error {
	if cs == nil {
		return errors.New("storage: nil ColumnStore")
	}
	var rowCount int
	if len(cs.Columns) > 0 {
		rowCount = len(cs.Columns[0].Values)
	}
	for _, c := range cs.Columns {
		if len(c.Values) != rowCount {
			return fmt.Errorf("storage: column %q has %d rows, want %d", c.Name, len(c.Values), rowCount)
		}
	}

	var dataBuf bytes.Buffer
	metas := make([]colMeta, len(cs.Columns))
	for i, c := range cs.Columns {
		offset := uint64(colStoreHeaderSize + dataBuf.Len())
		minV, maxV := math.Inf(1), math.Inf(-1)
		hasFinite := false
		var raw8 [8]byte
		for _, v := range c.Values {
			if !math.IsNaN(v) && !math.IsInf(v, 0) {
				hasFinite = true
				if v < minV {
					minV = v
				}
				if v > maxV {
					maxV = v
				}
			}
			binary.LittleEndian.PutUint64(raw8[:], math.Float64bits(v))
			dataBuf.Write(raw8[:])
		}
		if !hasFinite {
			minV, maxV = 0, 0
		}
		metas[i] = colMeta{
			Name:   c.Name,
			Unit:   c.Unit,
			Offset: offset,
			Length: uint64(rowCount * 8),
			Min:    minV,
			Max:    maxV,
		}
	}

	dataBytes := dataBuf.Bytes()
	dataHash := sha256.Sum256(dataBytes)
	footer := colStoreFooter{
		Schema:     cs.Schema,
		Provenance: cs.Provenance,
		RowCount:   rowCount,
		Columns:    metas,
		DataSHA256: hex.EncodeToString(dataHash[:]),
	}
	footerBytes, err := json.Marshal(footer)
	if err != nil {
		return err
	}

	var hdr [colStoreHeaderSize]byte
	copy(hdr[0:8], cs.Magic[:])
	binary.LittleEndian.PutUint32(hdr[8:12], 1)                                   // format version
	binary.LittleEndian.PutUint32(hdr[12:16], 0)                                  // flags (uncompressed)
	binary.LittleEndian.PutUint64(hdr[16:24], uint64(colStoreHeaderSize+len(dataBytes))) // footer offset
	binary.LittleEndian.PutUint64(hdr[24:32], uint64(len(footerBytes)))           // footer length
	binary.LittleEndian.PutUint64(hdr[32:40], uint64(rowCount))                   // row count
	binary.LittleEndian.PutUint32(hdr[40:44], uint32(len(cs.Columns)))            // column count
	crc := crc32.Checksum(hdr[0:60], crc32cTable)
	binary.LittleEndian.PutUint32(hdr[60:64], crc)

	if _, err := w.Write(hdr[:]); err != nil {
		return err
	}
	if _, err := w.Write(dataBytes); err != nil {
		return err
	}
	_, err = w.Write(footerBytes)
	return err
}

// ReadColumnStore parses and cryptographically verifies a binary .aerodb or .astel stream.
func ReadColumnStore(r io.Reader) (*ColumnStore, error) {
	all, err := io.ReadAll(io.LimitReader(r, maxColStoreBytes+1))
	if err != nil {
		return nil, err
	}
	if len(all) > maxColStoreBytes {
		return nil, fmt.Errorf("storage: column store exceeds maximum size (%d bytes)", maxColStoreBytes)
	}
	if len(all) < colStoreHeaderSize {
		return nil, errors.New("storage: truncated column store header")
	}
	var hdr [colStoreHeaderSize]byte
	copy(hdr[:], all[:colStoreHeaderSize])

	wantCRC := binary.LittleEndian.Uint32(hdr[60:64])
	gotCRC := crc32.Checksum(hdr[0:60], crc32cTable)
	if wantCRC != gotCRC {
		return nil, errors.New("storage: column store header CRC32C mismatch")
	}

	var magic [8]byte
	copy(magic[:], hdr[0:8])
	if magic != MagicAeroDB && magic != MagicTelemetry {
		return nil, fmt.Errorf("storage: unknown column store magic %q", string(magic[:]))
	}

	footerOff := binary.LittleEndian.Uint64(hdr[16:24])
	footerLen := binary.LittleEndian.Uint64(hdr[24:32])
	totalLen := uint64(len(all))
	if footerOff < colStoreHeaderSize || footerOff > totalLen || footerLen > totalLen-footerOff {
		return nil, errors.New("storage: invalid footer bounds")
	}

	dataBytes := all[colStoreHeaderSize:footerOff]
	footerBytes := all[footerOff : footerOff+footerLen]

	var footer colStoreFooter
	if err := json.Unmarshal(footerBytes, &footer); err != nil {
		return nil, fmt.Errorf("storage: parse footer: %w", err)
	}
	gotHash := sha256.Sum256(dataBytes)
	if hex.EncodeToString(gotHash[:]) != footer.DataSHA256 {
		return nil, errors.New("storage: column store payload SHA-256 mismatch")
	}

	cols := make([]Column, len(footer.Columns))
	for i, cm := range footer.Columns {
		if cm.Offset < colStoreHeaderSize || cm.Offset > footerOff || cm.Length > footerOff-cm.Offset || cm.Length%8 != 0 {
			return nil, fmt.Errorf("storage: invalid column %q bounds", cm.Name)
		}
		n := int(cm.Length / 8)
		vals := make([]float64, n)
		chunk := all[cm.Offset : cm.Offset+cm.Length]
		for j := 0; j < n; j++ {
			vals[j] = math.Float64frombits(binary.LittleEndian.Uint64(chunk[j*8 : j*8+8]))
		}
		cols[i] = Column{Name: cm.Name, Unit: cm.Unit, Values: vals}
	}

	return &ColumnStore{
		Magic:      magic,
		Schema:     footer.Schema,
		Provenance: footer.Provenance,
		Columns:    cols,
	}, nil
}
