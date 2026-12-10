package neural

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand"
)

// LayerNormParams holds affine LayerNorm parameters matching PyTorch nn.LayerNorm(H, eps=1e-5).
type LayerNormParams struct {
	Gamma []float64 `json:"gamma"`
	Beta  []float64 `json:"beta"`
}

// DenseParams holds row-major weights W[out*in] and bias B[out] matching PyTorch nn.Linear(in, out).
type DenseParams struct {
	InDim  int       `json:"in_dim"`
	OutDim int       `json:"out_dim"`
	W      []float64 `json:"w"`
	B      []float64 `json:"b"`
}

// ResNetBlock is one pre-norm residual block matching PyTorch bit-for-bit:
//   r = LayerNorm(h) -> FC1 -> SiLU -> FC2
//   h = h + r
type ResNetBlock struct {
	LN  LayerNormParams `json:"ln"`
	FC1 DenseParams     `json:"fc1"`
	FC2 DenseParams     `json:"fc2"`
}

// ResNetMember is one member of a 5-member Pre-Norm ResNet-MLP Deep Ensemble:
//   h_0 = InputProj(x_norm)
//   h_{k+1} = h_k + Block_k(h_k)
//   [mu_norm, logvar_norm] = Head(FinalLN(h_K))
type ResNetMember struct {
	InputProj DenseParams     `json:"input_proj"`
	Blocks    []ResNetBlock   `json:"blocks"`
	FinalLN   LayerNormParams `json:"final_ln"`
	Head      DenseParams     `json:"head"` // OutDim == 2 * len(OutputNames): [mu..., logvar...]
}

// ResNetCheckpoint is the versioned JSON / JSON.GZ schema exchanged between
// scripts/train_surrogates_colab.py (PyTorch on Colab L4 GPU) and Aperture's
// pure-Go forward inference & online fine-tuning engine.
type ResNetCheckpoint struct {
	Name            string         `json:"name"`
	Version         string         `json:"version"`
	Architecture    string         `json:"architecture"` // "prenorm_resnet_mlp_ensemble_v1"
	TrainedOnGPU    string         `json:"trained_on_gpu,omitempty"`
	NumSamples      int            `json:"num_samples,omitempty"`
	InputNames      []string       `json:"input_names"`
	OutputNames     []string       `json:"output_names"`
	HiddenDim       int            `json:"hidden_dim"`
	NumBlocks       int            `json:"num_blocks"`
	LayerNormEps    float64        `json:"layer_norm_eps"`
	XMean           []float64      `json:"x_mean"`
	XStd            []float64      `json:"x_std"`
	YMean           []float64      `json:"y_mean"`
	YStd            []float64      `json:"y_std"`
	ValR2PerOutput  []float64      `json:"val_r2_per_output,omitempty"`
	ValMAEPerOutput []float64      `json:"val_mae_per_output,omitempty"`
	ValR2           float64        `json:"val_r2"`
	ValMAE          float64        `json:"val_mae"`
	Coverage95      float64        `json:"coverage_95"`
	Members         []ResNetMember `json:"members"`
}

// SurrogateCheckpoint aliases ResNetCheckpoint for backwards compatibility.
type SurrogateCheckpoint = ResNetCheckpoint

// ResNetPrediction holds denormalized ensemble predictions and decomposed uncertainty.
type ResNetPrediction struct {
	Mean         []float64 `json:"mean"`
	EpistemicStd []float64 `json:"epistemic_std"`
	AleatoricStd []float64 `json:"aleatoric_std"`
	TotalStd     []float64 `json:"total_std"`
}

// ResNetConfig configures a new Pre-Norm ResNet-MLP Deep Ensemble.
type ResNetConfig struct {
	Name         string
	Version      string
	InputNames   []string
	OutputNames  []string
	HiddenDim    int
	NumBlocks    int
	EnsembleSize int
	LayerNormEps float64
	Seed         int64
}

// ResNetEnsemble runs fast pure-Go Pre-Norm ResNet-MLP deep ensemble forward
// inference and supports online Adam fine-tuning on new exact physics evaluations.
type ResNetEnsemble struct {
	Checkpoint ResNetCheckpoint

	// Online Adam state for head fine-tuning
	headMW [][]float64
	headVW [][]float64
	headMB [][]float64
	headVB [][]float64
	step   int
}

// NewResNetEnsemble creates a deterministically initialized Pre-Norm ResNet-MLP ensemble.
func NewResNetEnsemble(cfg ResNetConfig) *ResNetEnsemble {
	inDim := len(cfg.InputNames)
	if inDim < 1 {
		inDim = 1
		cfg.InputNames = []string{"x0"}
	}
	outDim := len(cfg.OutputNames)
	if outDim < 1 {
		outDim = 1
		cfg.OutputNames = []string{"y0"}
	}
	if cfg.HiddenDim < 4 {
		cfg.HiddenDim = 64
	}
	if cfg.NumBlocks < 1 {
		cfg.NumBlocks = 2
	}
	if cfg.EnsembleSize < 1 {
		cfg.EnsembleSize = 5
	}
	if cfg.LayerNormEps <= 0 {
		cfg.LayerNormEps = 1e-5
	}
	if cfg.Name == "" {
		cfg.Name = "ApertureSurrogate"
	}
	if cfg.Version == "" {
		cfg.Version = "1.0.0"
	}
	if cfg.Seed == 0 {
		cfg.Seed = 42
	}

	ones := func(n int) []float64 {
		v := make([]float64, n)
		for i := range v {
			v[i] = 1.0
		}
		return v
	}

	members := make([]ResNetMember, cfg.EnsembleSize)
	for m := 0; m < cfg.EnsembleSize; m++ {
		rng := rand.New(rand.NewSource(cfg.Seed + int64(m+1)*9973))
		blocks := make([]ResNetBlock, cfg.NumBlocks)
		for b := 0; b < cfg.NumBlocks; b++ {
			blocks[b] = ResNetBlock{
				LN:  LayerNormParams{Gamma: ones(cfg.HiddenDim), Beta: make([]float64, cfg.HiddenDim)},
				FC1: initDense(cfg.HiddenDim, cfg.HiddenDim, rng, 1.0),
				FC2: initDense(cfg.HiddenDim, cfg.HiddenDim, rng, 0.5/math.Sqrt(float64(cfg.NumBlocks))),
			}
		}
		head := initDense(cfg.HiddenDim, 2*outDim, rng, 0.25)
		for d := outDim; d < 2*outDim; d++ {
			head.B[d] = -1.5
		}
		members[m] = ResNetMember{
			InputProj: initDense(inDim, cfg.HiddenDim, rng, 1.0),
			Blocks:    blocks,
			FinalLN:   LayerNormParams{Gamma: ones(cfg.HiddenDim), Beta: make([]float64, cfg.HiddenDim)},
			Head:      head,
		}
	}

	ens := &ResNetEnsemble{
		Checkpoint: ResNetCheckpoint{
			Name:         cfg.Name,
			Version:      cfg.Version,
			Architecture: "prenorm_resnet_mlp_ensemble_v1",
			InputNames:   append([]string(nil), cfg.InputNames...),
			OutputNames:  append([]string(nil), cfg.OutputNames...),
			HiddenDim:    cfg.HiddenDim,
			NumBlocks:    cfg.NumBlocks,
			LayerNormEps: cfg.LayerNormEps,
			XMean:        make([]float64, inDim),
			XStd:         ones(inDim),
			YMean:        make([]float64, outDim),
			YStd:         ones(outDim),
			Members:      members,
		},
	}
	ens.initAdamState()
	return ens
}

func initDense(inDim, outDim int, rng *rand.Rand, gain float64) DenseParams {
	scale := gain * math.Sqrt(2.0/float64(inDim+outDim))
	w := make([]float64, outDim*inDim)
	for i := range w {
		w[i] = rng.NormFloat64() * scale
	}
	return DenseParams{
		InDim:  inDim,
		OutDim: outDim,
		W:      w,
		B:      make([]float64, outDim),
	}
}

func (e *ResNetEnsemble) initAdamState() {
	mCount := len(e.Checkpoint.Members)
	e.headMW = make([][]float64, mCount)
	e.headVW = make([][]float64, mCount)
	e.headMB = make([][]float64, mCount)
	e.headVB = make([][]float64, mCount)
	for i, m := range e.Checkpoint.Members {
		e.headMW[i] = make([]float64, len(m.Head.W))
		e.headVW[i] = make([]float64, len(m.Head.W))
		e.headMB[i] = make([]float64, len(m.Head.B))
		e.headVB[i] = make([]float64, len(m.Head.B))
	}
}

// SaveResNetCheckpoint serializes the ResNet-MLP ensemble to JSON.
func (e *ResNetEnsemble) SaveResNetCheckpoint() ([]byte, error) {
	return json.Marshal(e.Checkpoint)
}

// SaveCheckpoint aliases SaveResNetCheckpoint.
func (e *ResNetEnsemble) SaveCheckpoint() ([]byte, error) {
	return e.SaveResNetCheckpoint()
}

// SaveResNetCheckpointGZ serializes the ResNet-MLP ensemble to gzip-compressed JSON.
func (e *ResNetEnsemble) SaveResNetCheckpointGZ() ([]byte, error) {
	raw, err := e.SaveResNetCheckpoint()
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	gz, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		return nil, err
	}
	if _, err := gz.Write(raw); err != nil {
		_ = gz.Close()
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// LoadResNetCheckpoint loads and validates a JSON ResNetCheckpoint.
func LoadResNetCheckpoint(data []byte) (*ResNetEnsemble, error) {
	var ckpt ResNetCheckpoint
	if err := json.Unmarshal(data, &ckpt); err != nil {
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
	if ckpt.LayerNormEps <= 0 {
		ckpt.LayerNormEps = 1e-5
	}
	outDim := len(ckpt.OutputNames)
	for mi := range ckpt.Members {
		mem := &ckpt.Members[mi]
		if mem.Head.OutDim != 2*outDim {
			return nil, fmt.Errorf("neural: member %d head out_dim=%d want %d (2*outputs)", mi, mem.Head.OutDim, 2*outDim)
		}
		if len(mem.FinalLN.Gamma) == 0 {
			mem.FinalLN.Gamma = make([]float64, ckpt.HiddenDim)
			mem.FinalLN.Beta = make([]float64, ckpt.HiddenDim)
			for i := range mem.FinalLN.Gamma {
				mem.FinalLN.Gamma[i] = 1.0
			}
		}
	}
	ens := &ResNetEnsemble{Checkpoint: ckpt}
	ens.initAdamState()
	return ens, nil
}

// LoadCheckpoint aliases LoadResNetCheckpoint.
func LoadCheckpoint(data []byte) (*ResNetEnsemble, error) {
	return LoadResNetCheckpoint(data)
}

// LoadResNetCheckpointGZ loads a gzip-compressed `.json.gz` ResNetCheckpoint.
func LoadResNetCheckpointGZ(gzData []byte) (*ResNetEnsemble, error) {
	zr, err := gzip.NewReader(bytes.NewReader(gzData))
	if err != nil {
		return nil, fmt.Errorf("neural: gzip open: %w", err)
	}
	defer zr.Close()
	raw, err := io.ReadAll(zr)
	if err != nil {
		return nil, fmt.Errorf("neural: gzip read: %w", err)
	}
	return LoadResNetCheckpoint(raw)
}

func silu(z float64) float64 {
	if z < -30 {
		return 0
	}
	if z > 30 {
		return z
	}
	return z / (1.0 + math.Exp(-z))
}

func linearInto(d *DenseParams, in, out []float64) {
	for o := 0; o < d.OutDim; o++ {
		sum := d.B[o]
		row := d.W[o*d.InDim : (o+1)*d.InDim]
		for i := 0; i < d.InDim; i++ {
			sum += row[i] * in[i]
		}
		out[o] = sum
	}
}

func layerNormInto(ln *LayerNormParams, in, out []float64, eps float64) {
	n := len(in)
	mean := 0.0
	for i := 0; i < n; i++ {
		mean += in[i]
	}
	mean /= float64(n)
	varSum := 0.0
	for i := 0; i < n; i++ {
		diff := in[i] - mean
		varSum += diff * diff
	}
	invStd := 1.0 / math.Sqrt(varSum/float64(n)+eps)
	for i := 0; i < n; i++ {
		out[i] = ((in[i]-mean)*invStd)*ln.Gamma[i] + ln.Beta[i]
	}
}

// forwardFeatures matches PyTorch bit-for-bit:
//   h = InputProj(x_norm)
//   for blk in Blocks: h = h + FC2(SiLU(FC1(LayerNorm(h))))
//   out = FinalLN(h)
func (m *ResNetMember) forwardFeatures(xNorm []float64, eps float64, h, tmp1, tmp2, out []float64) {
	linearInto(&m.InputProj, xNorm, h)
	for bi := range m.Blocks {
		blk := &m.Blocks[bi]
		layerNormInto(&blk.LN, h, tmp1, eps)
		linearInto(&blk.FC1, tmp1, tmp2)
		for i := range tmp2 {
			tmp2[i] = silu(tmp2[i])
		}
		linearInto(&blk.FC2, tmp2, tmp1)
		for i := range h {
			h[i] += tmp1[i]
		}
	}
	layerNormInto(&m.FinalLN, h, out, eps)
}

// Predict executes pure-Go Pre-Norm ResNet-MLP deep ensemble forward inference
// with exact Lakshminarayanan mixture variance decomposition:
//   mu_ens = mean(mu_k)
//   var_total = mean(exp(logvar_k) + mu_k^2) - mu_ens^2
// and denormalizes back to physical SI/dBsm units via YMean, YStd.
func (e *ResNetEnsemble) Predict(x []float64) ResNetPrediction {
	ck := &e.Checkpoint
	inDim := len(ck.InputNames)
	outDim := len(ck.OutputNames)
	hDim := ck.HiddenDim
	mCount := len(ck.Members)

	xNorm := make([]float64, inDim)
	for i := 0; i < inDim && i < len(x); i++ {
		std := ck.XStd[i]
		if std < 1e-8 {
			std = 1.0
		}
		xNorm[i] = (x[i] - ck.XMean[i]) / std
	}

	h := make([]float64, hDim)
	tmp1 := make([]float64, hDim)
	tmp2 := make([]float64, hDim)
	feat := make([]float64, hDim)
	headOut := make([]float64, 2*outDim)

	muNormMean := make([]float64, outDim)
	muNormSqMean := make([]float64, outDim)
	aleaNormVar := make([]float64, outDim)

	for mi := range ck.Members {
		mem := &ck.Members[mi]
		mem.forwardFeatures(xNorm, ck.LayerNormEps, h, tmp1, tmp2, feat)
		linearInto(&mem.Head, feat, headOut)

		for d := 0; d < outDim; d++ {
			mu := headOut[d]
			lv := headOut[outDim+d]
			if lv < -10.0 {
				lv = -10.0
			} else if lv > 4.0 {
				lv = 4.0
			}
			muNormMean[d] += mu
			muNormSqMean[d] += mu * mu
			aleaNormVar[d] += math.Exp(lv)
		}
	}

	invM := 1.0 / float64(mCount)
	mean := make([]float64, outDim)
	epiStd := make([]float64, outDim)
	aleaStd := make([]float64, outDim)
	totStd := make([]float64, outDim)

	for d := 0; d < outDim; d++ {
		muEns := muNormMean[d] * invM
		eVarNorm := math.Max(0.0, muNormSqMean[d]*invM-muEns*muEns)
		aVarNorm := aleaNormVar[d] * invM
		totVarNorm := math.Max(0.0, eVarNorm+aVarNorm)

		ys := ck.YStd[d]
		if ys < 1e-8 {
			ys = 1.0
		}
		mean[d] = muEns*ys + ck.YMean[d]
		epiStd[d] = math.Sqrt(eVarNorm) * ys
		aleaStd[d] = math.Sqrt(aVarNorm) * ys
		totStd[d] = math.Sqrt(totVarNorm) * ys
	}

	return ResNetPrediction{
		Mean:         mean,
		EpistemicStd: epiStd,
		AleatoricStd: aleaStd,
		TotalStd:     totStd,
	}
}

// FineTune performs fast online Adam adaptation of the heteroscedastic output heads
// (Gaussian NLL loss) on newly collected exact physics evaluations.
func (e *ResNetEnsemble) FineTune(xs, ys [][]float64, epochs int, lr float64) (valR2, valMAE, cov95 float64, err error) {
	n := len(xs)
	if n == 0 || len(ys) != n {
		return 0, 0, 0, errors.New("neural: empty or mismatched fine-tune dataset")
	}
	if epochs < 1 {
		epochs = 25
	}
	if lr <= 0 {
		lr = 0.015
	}
	if len(e.headMW) != len(e.Checkpoint.Members) {
		e.initAdamState()
	}

	ck := &e.Checkpoint
	inDim := len(ck.InputNames)
	outDim := len(ck.OutputNames)
	hDim := ck.HiddenDim

	if ck.NumSamples == 0 {
		ck.XMean = make([]float64, inDim)
		ck.XStd = make([]float64, inDim)
		ck.YMean = make([]float64, outDim)
		ck.YStd = make([]float64, outDim)
		for i := 0; i < n; i++ {
			for d := 0; d < inDim; d++ {
				ck.XMean[d] += xs[i][d]
			}
			for d := 0; d < outDim; d++ {
				ck.YMean[d] += ys[i][d]
			}
		}
		invN := 1.0 / float64(n)
		for d := range ck.XMean {
			ck.XMean[d] *= invN
		}
		for d := range ck.YMean {
			ck.YMean[d] *= invN
		}
		for i := 0; i < n; i++ {
			for d := 0; d < inDim; d++ {
				diff := xs[i][d] - ck.XMean[d]
				ck.XStd[d] += diff * diff
			}
			for d := 0; d < outDim; d++ {
				diff := ys[i][d] - ck.YMean[d]
				ck.YStd[d] += diff * diff
			}
		}
		for d := range ck.XStd {
			ck.XStd[d] = math.Sqrt(ck.XStd[d] * invN)
			if ck.XStd[d] < 1e-6 {
				ck.XStd[d] = 1.0
			}
		}
		for d := range ck.YStd {
			ck.YStd[d] = math.Sqrt(ck.YStd[d] * invN)
			if ck.YStd[d] < 1e-6 {
				ck.YStd[d] = 1.0
			}
		}
	}

	xNorm := make([][]float64, n)
	yNorm := make([][]float64, n)
	for i := 0; i < n; i++ {
		xn := make([]float64, inDim)
		for d := 0; d < inDim; d++ {
			xn[d] = (xs[i][d] - ck.XMean[d]) / ck.XStd[d]
		}
		yn := make([]float64, outDim)
		for d := 0; d < outDim; d++ {
			yn[d] = (ys[i][d] - ck.YMean[d]) / ck.YStd[d]
		}
		xNorm[i] = xn
		yNorm[i] = yn
	}

	const (
		beta1 = 0.9
		beta2 = 0.999
		eps   = 1e-8
	)
	invN := 1.0 / float64(n)
	hBuf := make([]float64, hDim)
	tmp1 := make([]float64, hDim)
	tmp2 := make([]float64, hDim)

	for mi := range ck.Members {
		mem := &ck.Members[mi]
		feats := make([][]float64, n)
		for i := 0; i < n; i++ {
			fOut := make([]float64, hDim)
			mem.forwardFeatures(xNorm[i], ck.LayerNormEps, hBuf, tmp1, tmp2, fOut)
			feats[i] = fOut
		}

		headOut := make([]float64, 2*outDim)
		gW := make([]float64, len(mem.Head.W))
		gB := make([]float64, len(mem.Head.B))

		for ep := 0; ep < epochs; ep++ {
			for k := range gW {
				gW[k] = 0
			}
			for k := range gB {
				gB[k] = 0
			}
			for i := 0; i < n; i++ {
				fVec := feats[i]
				linearInto(&mem.Head, fVec, headOut)
				for d := 0; d < outDim; d++ {
					mu := headOut[d]
					lv := headOut[outDim+d]
					if lv < -10.0 {
						lv = -10.0
					} else if lv > 4.0 {
						lv = 4.0
					}
					invVar := math.Exp(-lv)
					diff := mu - yNorm[i][d]
					dMu := invN * invVar * diff
					dLv := invN * 0.5 * (1.0 - invVar*diff*diff)

					gB[d] += dMu
					gB[outDim+d] += dLv
					offMu := d * hDim
					offLv := (outDim + d) * hDim
					for j := 0; j < hDim; j++ {
						gW[offMu+j] += dMu * fVec[j]
						gW[offLv+j] += dLv * fVec[j]
					}
				}
			}

			step := e.step + ep + 1
			bc1 := 1.0 - math.Pow(beta1, float64(step))
			bc2 := 1.0 - math.Pow(beta2, float64(step))
			for k := range mem.Head.W {
				g := gW[k] + 1e-4*mem.Head.W[k]
				e.headMW[mi][k] = beta1*e.headMW[mi][k] + (1.0-beta1)*g
				e.headVW[mi][k] = beta2*e.headVW[mi][k] + (1.0-beta2)*g*g
				mem.Head.W[k] -= lr * (e.headMW[mi][k] / bc1) / (math.Sqrt(e.headVW[mi][k]/bc2) + eps)
			}
			for k := range mem.Head.B {
				g := gB[k]
				e.headMB[mi][k] = beta1*e.headMB[mi][k] + (1.0-beta1)*g
				e.headVB[mi][k] = beta2*e.headVB[mi][k] + (1.0-beta2)*g*g
				mem.Head.B[k] -= lr * (e.headMB[mi][k] / bc1) / (math.Sqrt(e.headVB[mi][k]/bc2) + eps)
			}
		}
	}
	e.step += epochs

	ssRes, ssTot, absErr := 0.0, 0.0, 0.0
	perRes := make([]float64, outDim)
	perTot := make([]float64, outDim)
	perMAE := make([]float64, outDim)
	covered := 0
	for i := 0; i < n; i++ {
		pred := e.Predict(xs[i])
		for d := 0; d < outDim; d++ {
			diff := ys[i][d] - pred.Mean[d]
			ssRes += diff * diff
			absErr += math.Abs(diff)
			tot := ys[i][d] - ck.YMean[d]
			ssTot += tot * tot
			perRes[d] += diff * diff
			perTot[d] += tot * tot
			perMAE[d] += math.Abs(diff)
			if math.Abs(diff) <= 1.96*math.Max(1e-6, pred.TotalStd[d]) {
				covered++
			}
		}
	}
	valR2 = 1.0
	if ssTot > 1e-12 {
		valR2 = 1.0 - ssRes/ssTot
	}
	valMAE = absErr / float64(n*outDim)
	cov95 = float64(covered) / float64(n*outDim)

	r2Per := make([]float64, outDim)
	maePer := make([]float64, outDim)
	for d := 0; d < outDim; d++ {
		if perTot[d] > 1e-12 {
			r2Per[d] = 1.0 - perRes[d]/perTot[d]
		} else {
			r2Per[d] = 1.0
		}
		maePer[d] = perMAE[d] / float64(n)
	}
	ck.ValR2 = valR2
	ck.ValMAE = valMAE
	ck.ValR2PerOutput = r2Per
	ck.ValMAEPerOutput = maePer
	ck.Coverage95 = cov95
	ck.NumSamples += n
	return valR2, valMAE, cov95, nil
}
