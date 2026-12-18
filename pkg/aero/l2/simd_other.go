//go:build !amd64

package l2

const useAVX2 = false

func evalHorseshoeDotRowFast(
	px, py, pz, nx, ny, nz float64,
	p *packedHalfSoA,
	out []float64,
) bool {
	return false
}

func luRank1UpdateAVX2(a *float64, n, k int64, invDiag float64) {}
