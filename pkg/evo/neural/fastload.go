package neural

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"strconv"
	"sync"

	"github.com/NullPunktsystems/Gongjang-core/pkg/fastjson"
	"github.com/klauspost/compress/gzip"
)

const (
	maxCheckpointDecompressedBytes = 64 << 20 // 64 MiB zip-bomb guard
	maxPooledDecompCap             = 20 << 20 // 20 MiB cap for pooled decompression buffers
)

var (
	ckptGzipReaderPool sync.Pool
	ckptDecompBufPool  = sync.Pool{
		New: func() any {
			return bytes.NewBuffer(make([]byte, 0, 256<<10))
		},
	}
)

func getDecompBuf(capHint int) *bytes.Buffer {
	buf := ckptDecompBufPool.Get().(*bytes.Buffer)
	buf.Reset()
	if capHint > buf.Cap() && capHint <= maxCheckpointDecompressedBytes {
		buf.Grow(capHint)
	}
	return buf
}

func putDecompBuf(buf *bytes.Buffer) {
	if buf == nil || buf.Cap() > maxPooledDecompCap {
		return
	}
	buf.Reset()
	ckptDecompBufPool.Put(buf)
}

func borrowGzipReader(r io.Reader) (*gzip.Reader, error) {
	if v := ckptGzipReaderPool.Get(); v != nil {
		gr := v.(*gzip.Reader)
		if err := gr.Reset(r); err != nil {
			ckptGzipReaderPool.Put(gr)
			return nil, err
		}
		return gr, nil
	}
	return gzip.NewReader(r)
}

func releaseGzipReader(gr *gzip.Reader) {
	if gr == nil {
		return
	}
	_ = gr.Close()
	ckptGzipReaderPool.Put(gr)
}

var (
	keyHiddenDim = []byte(`"hidden_dim":`)
	keyNumBlocks = []byte(`"num_blocks":`)
	keyInputProj = []byte(`"input_proj"`)
)

func parseHeaderInt(head, key []byte) int {
	idx := bytes.Index(head, key)
	if idx < 0 {
		return 0
	}
	s := head[idx+len(key):]
	i := 0
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	start := i
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i == start {
		return 0
	}
	v, err := strconv.Atoi(string(s[start:i]))
	if err != nil {
		return 0
	}
	return v
}

// preallocateResNetSlab inspects the checkpoint header and allocates a single
// contiguous float64 weight slab for all member/block weight slices (len=0,
// cap=needed) so fastjson.Unmarshal writes directly into the slab without
// repeated growslice doublings.
func preallocateResNetSlab(data []byte, ckpt *ResNetCheckpoint) {
	head := data
	if len(head) > 2048 {
		head = head[:2048]
	}
	hDim := parseHeaderInt(head, keyHiddenDim)
	nBlocks := parseHeaderInt(head, keyNumBlocks)
	if hDim <= 0 || hDim > 4096 || nBlocks <= 0 || nBlocks > 32 {
		return
	}
	nMembers := bytes.Count(data, keyInputProj)
	if nMembers <= 0 || nMembers > 32 {
		return
	}
	// Reserve generous upper bound for input/output dims (<=32) plus exact trunk size.
	const maxIO = 32
	perBlock := 2*hDim + (hDim*hDim + hDim) + (hDim*hDim + hDim)
	perMember := (maxIO*hDim + hDim) + nBlocks*perBlock + 2*hDim + (2*maxIO*hDim + 2*maxIO)
	slab := make([]float64, nMembers*perMember)
	off := 0
	take := func(capN int) []float64 {
		s := slab[off : off : off+capN]
		off += capN
		return s
	}

	ckpt.Members = make([]ResNetMember, nMembers)
	for mi := 0; mi < nMembers; mi++ {
		mem := &ckpt.Members[mi]
		mem.InputProj.W = take(maxIO * hDim)
		mem.InputProj.B = take(hDim)
		mem.Blocks = make([]ResNetBlock, nBlocks)
		for bi := 0; bi < nBlocks; bi++ {
			blk := &mem.Blocks[bi]
			blk.LN.Gamma = take(hDim)
			blk.LN.Beta = take(hDim)
			blk.FC1.W = take(hDim * hDim)
			blk.FC1.B = take(hDim)
			blk.FC2.W = take(hDim * hDim)
			blk.FC2.B = take(hDim)
		}
		mem.FinalLN.Gamma = take(hDim)
		mem.FinalLN.Beta = take(hDim)
		mem.Head.W = take(2 * maxIO * hDim)
		mem.Head.B = take(2 * maxIO)
	}
}

// loadResNetCheckpointFast parses a raw JSON ResNetCheckpoint using
// Gongjang-core/pkg/fastjson (bytedance/sonic SIMD on amd64/arm64) and
// validates all dimensions identically to Gongjang-core/pkg/neural.LoadResNetCheckpoint.
func loadResNetCheckpointFast(data []byte) (*ResNetEnsemble, error) {
	var ckpt ResNetCheckpoint
	preallocateResNetSlab(data, &ckpt)
	if err := fastjson.Unmarshal(data, &ckpt); err != nil {
		return nil, fmt.Errorf("neural: parse ResNetCheckpoint: %w", err)
	}
	if len(ckpt.Members) == 0 {
		return nil, errors.New("neural: checkpoint has no ensemble members")
	}
	if len(ckpt.InputNames) == 0 || len(ckpt.OutputNames) == 0 {
		return nil, errors.New("neural: checkpoint missing input_names or output_names")
	}
	if len(ckpt.XMean) != len(ckpt.InputNames) || len(ckpt.XStd) != len(ckpt.InputNames) {
		return nil, errors.New("neural: checkpoint x_mean/x_std length mismatch")
	}
	if len(ckpt.YMean) != len(ckpt.OutputNames) || len(ckpt.YStd) != len(ckpt.OutputNames) {
		return nil, errors.New("neural: checkpoint y_mean/y_std length mismatch")
	}
	if ckpt.HiddenDim <= 0 {
		return nil, fmt.Errorf("neural: invalid hidden_dim %d", ckpt.HiddenDim)
	}
	if ckpt.LayerNormEps <= 0 {
		ckpt.LayerNormEps = 1e-5
	}
	inDim := len(ckpt.InputNames)
	outDim := len(ckpt.OutputNames)
	hDim := ckpt.HiddenDim
	checkDense := func(label string, d DenseParams, wantIn, wantOut int) error {
		if d.InDim != wantIn || d.OutDim != wantOut {
			return fmt.Errorf("neural: %s dims (%d,%d) want (%d,%d)", label, d.InDim, d.OutDim, wantIn, wantOut)
		}
		if len(d.W) < wantOut*wantIn || len(d.B) < wantOut {
			return fmt.Errorf("neural: %s weights/bias truncated", label)
		}
		return nil
	}
	for mi := range ckpt.Members {
		mem := &ckpt.Members[mi]
		if err := checkDense(fmt.Sprintf("member %d input_proj", mi), mem.InputProj, inDim, hDim); err != nil {
			return nil, err
		}
		for bi := range mem.Blocks {
			blk := &mem.Blocks[bi]
			if len(blk.LN.Gamma) != hDim || len(blk.LN.Beta) != hDim {
				return nil, fmt.Errorf("neural: member %d block %d ln length mismatch", mi, bi)
			}
			if err := checkDense(fmt.Sprintf("member %d block %d fc1", mi, bi), blk.FC1, hDim, hDim); err != nil {
				return nil, err
			}
			if err := checkDense(fmt.Sprintf("member %d block %d fc2", mi, bi), blk.FC2, hDim, hDim); err != nil {
				return nil, err
			}
		}
		if err := checkDense(fmt.Sprintf("member %d head", mi), mem.Head, hDim, 2*outDim); err != nil {
			return nil, err
		}
		if len(mem.FinalLN.Gamma) == 0 {
			mem.FinalLN.Gamma = make([]float64, hDim)
			mem.FinalLN.Beta = make([]float64, hDim)
			for i := range mem.FinalLN.Gamma {
				mem.FinalLN.Gamma[i] = 1.0
			}
		} else if len(mem.FinalLN.Gamma) != hDim || len(mem.FinalLN.Beta) != hDim {
			return nil, fmt.Errorf("neural: member %d final_ln length mismatch", mi)
		}
	}
	return &ResNetEnsemble{Checkpoint: ckpt}, nil
}

// loadResNetCheckpointGZFast decompresses gzData using a pooled klauspost gzip
// reader and pooled pre-sized buffer, then parses via fastjson (bytedance/sonic).
func loadResNetCheckpointGZFast(gzData []byte) (*ResNetEnsemble, error) {
	gr, err := borrowGzipReader(bytes.NewReader(gzData))
	if err != nil {
		return nil, fmt.Errorf("neural: gzip open: %w", err)
	}
	defer releaseGzipReader(gr)

	capHint := len(gzData) * 3
	if len(gzData) >= 4 {
		isize := int(binary.LittleEndian.Uint32(gzData[len(gzData)-4:]))
		if isize > capHint && isize <= maxCheckpointDecompressedBytes {
			capHint = isize
		}
	}
	if capHint > maxCheckpointDecompressedBytes {
		capHint = maxCheckpointDecompressedBytes
	}

	buf := getDecompBuf(capHint)
	defer putDecompBuf(buf)

	if _, err := buf.ReadFrom(io.LimitReader(gr, maxCheckpointDecompressedBytes+1)); err != nil {
		return nil, fmt.Errorf("neural: gzip read: %w", err)
	}
	if buf.Len() > maxCheckpointDecompressedBytes {
		return nil, fmt.Errorf("neural: gzip checkpoint exceeds %d bytes", maxCheckpointDecompressedBytes)
	}
	return loadResNetCheckpointFast(buf.Bytes())
}

// loadEmbeddedResNetGZ streams directly from embed.FS (avoiding ReadFile's
// ~30 MB compressed heap copy), decompresses via pooled klauspost gzip reader
// + pooled buffer, and parses via fastjson.
func loadEmbeddedResNetGZ(filename string) (*ResNetEnsemble, error) {
	f, err := pretrainedFS.Open(path.Join("weights", filename))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, ErrNotTrained
		}
		return nil, err
	}
	defer f.Close()

	capHint := 512 << 10
	if st, serr := f.Stat(); serr == nil && st.Size() > 0 {
		capHint = int(st.Size()) * 3
		if capHint > maxCheckpointDecompressedBytes {
			capHint = maxCheckpointDecompressedBytes
		}
	}

	gr, err := borrowGzipReader(f)
	if err != nil {
		return nil, fmt.Errorf("neural: gzip open %s: %w", filename, err)
	}
	defer releaseGzipReader(gr)

	buf := getDecompBuf(capHint)
	defer putDecompBuf(buf)

	if _, err := buf.ReadFrom(io.LimitReader(gr, maxCheckpointDecompressedBytes+1)); err != nil {
		return nil, fmt.Errorf("neural: gzip read %s: %w", filename, err)
	}
	if buf.Len() > maxCheckpointDecompressedBytes {
		return nil, fmt.Errorf("neural: gzip checkpoint %s exceeds %d bytes", filename, maxCheckpointDecompressedBytes)
	}
	return loadResNetCheckpointFast(buf.Bytes())
}
