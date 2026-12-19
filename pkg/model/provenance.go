package model

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/NullPunktsystems/Gongjang-core/pkg/fastjson"
)

// ProvenanceHash uniquely identifies a deterministic solver execution.
// Format: "prov:" + lowercase hex SHA-256 of canonical JSON over ProvenanceInput.
type ProvenanceHash string

// ProvenanceInput captures all deterministic inputs that govern a solver result.
type ProvenanceInput struct {
	SchemaVersion string         `json:"schema_version"`
	AircraftRev   RevisionID     `json:"aircraft_rev"`
	SolverID      string         `json:"solver_id"`
	SolverVersion string         `json:"solver_version"`
	SolverConfig  map[string]any `json:"solver_config,omitempty"`
	AtmoConfig    map[string]any `json:"atmo_config,omitempty"`
	Seed          uint64         `json:"seed"`
}

// ComputeProvenanceHash computes the deterministic SHA-256 ProvenanceHash.
func ComputeProvenanceHash(in ProvenanceInput) (ProvenanceHash, error) {
	if in.SchemaVersion == "" {
		in.SchemaVersion = SchemaProvenance
	}
	raw, err := CanonicalJSON(in)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return ProvenanceHash("prov:" + hex.EncodeToString(sum[:])), nil
}

// RunProvenance accompanies every solver, simulation, MDAO, and blueprint artifact.
type RunProvenance struct {
	RunID         string         `json:"run_id"`
	CacheKey      ProvenanceHash `json:"cache_key"`
	AircraftRev   RevisionID     `json:"aircraft_rev"`
	SolverID      string         `json:"solver_id"`
	SolverVersion string         `json:"solver_version"`
	Seed          uint64         `json:"seed"`
	ComputedAtUTC string         `json:"computed_at_utc"`
	DurationNs    int64          `json:"duration_ns"`
}

// SolverDiagnostics is the standardized convergence & numerical health report
// required by pkg/vv across all solvers (aero, trim, propulsion, structures).
type SolverDiagnostics struct {
	Converged      bool           `json:"converged"`
	Iterations     int            `json:"iterations"`
	FinalResidual  float64        `json:"final_residual"`
	CondEst        float64        `json:"cond_est,omitempty"`
	ElapsedNs      int64          `json:"elapsed_ns"`
	ProvenanceHash ProvenanceHash `json:"provenance_hash"`
	Warnings       []string       `json:"warnings,omitempty"`
}

// ProgressEvent is streamed via context/callbacks to UI, CLI, and MCP clients.
type ProgressEvent struct {
	RunID        string        `json:"run_id"`
	SolverID     string        `json:"solver_id"`
	Stage        string        `json:"stage"`
	Completed    int           `json:"completed"`
	Total        int           `json:"total"`
	ResidualNorm float64       `json:"residual_norm,omitempty"`
	Elapsed      time.Duration `json:"elapsed"`
}

var canonicalBufPool = sync.Pool{
	New: func() any { return bytes.NewBuffer(make([]byte, 0, 512)) },
}

// CanonicalJSON serializes any Go value to deterministic compact JSON with sorted
// object keys and normalized -0.0 -> 0.0 numbers (RFC 8785 compatible subset).
func CanonicalJSON(v any) ([]byte, error) {
	raw, err := fastjson.Marshal(v)
	if err != nil {
		return nil, err
	}
	var generic any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&generic); err != nil {
		return nil, err
	}
	buf := canonicalBufPool.Get().(*bytes.Buffer)
	buf.Reset()
	if err := writeCanonical(buf, generic); err != nil {
		if buf.Cap() <= 64<<10 {
			canonicalBufPool.Put(buf)
		}
		return nil, err
	}
	out := make([]byte, buf.Len())
	copy(out, buf.Bytes())
	if buf.Cap() <= 64<<10 {
		canonicalBufPool.Put(buf)
	}
	return out, nil
}

func writeCanonicalString(buf *bytes.Buffer, s string) error {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < 0x20 || c >= 0x80 || c == '"' || c == '\\' || c == '<' || c == '>' || c == '&' {
			b, err := json.Marshal(s)
			if err != nil {
				return err
			}
			buf.Write(b)
			return nil
		}
	}
	buf.WriteByte('"')
	buf.WriteString(s)
	buf.WriteByte('"')
	return nil
}

func writeCanonical(buf *bytes.Buffer, v any) error {
	switch x := v.(type) {
	case nil:
		buf.WriteString("null")
	case bool:
		if x {
			buf.WriteString("true")
		} else {
			buf.WriteString("false")
		}
	case string:
		return writeCanonicalString(buf, x)
	case json.Number:
		f, err := x.Float64()
		if err != nil {
			buf.WriteString(x.String())
			return nil
		}
		if f == 0 {
			buf.WriteByte('0')
			return nil
		}
		if math.Trunc(f) == f && math.Abs(f) < 1e15 {
			buf.WriteString(x.String())
			return nil
		}
		var numBuf [32]byte
		if abs := math.Abs(f); abs >= 1e-6 && abs < 1e21 {
			buf.Write(strconv.AppendFloat(numBuf[:0], f, 'f', -1, 64))
		} else {
			b, err := json.Marshal(f)
			if err != nil {
				return err
			}
			buf.Write(b)
		}
	case []any:
		buf.WriteByte('[')
		for i, elem := range x {
			if i > 0 {
				buf.WriteByte(',')
			}
			if err := writeCanonical(buf, elem); err != nil {
				return err
			}
		}
		buf.WriteByte(']')
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		buf.WriteByte('{')
		for i, k := range keys {
			if i > 0 {
				buf.WriteByte(',')
			}
			if err := writeCanonicalString(buf, k); err != nil {
				return err
			}
			buf.WriteByte(':')
			if err := writeCanonical(buf, x[k]); err != nil {
				return err
			}
		}
		buf.WriteByte('}')
	default:
		b, err := fastjson.Marshal(x)
		if err != nil {
			return err
		}
		buf.Write(b)
	}
	return nil
}
